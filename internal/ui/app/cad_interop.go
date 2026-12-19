package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	geomio "github.com/NullPunktsystems/Aperture/pkg/geom/io"
	"github.com/NullPunktsystems/Aperture/pkg/geom/io/cpacs"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
)

// CADInteropStatus reports the latest non-blocking CAD import/export job state
// for File -> Import / Export menu feedback.
type CADInteropStatus struct {
	Busy          bool   `json:"busy"`
	LastOp        string `json:"last_op"`
	LastPath      string `json:"last_path"`
	LastError     string `json:"last_error,omitempty"`
	EnvelopeCount int    `json:"envelope_count"`
}

type cadInteropState struct {
	mu             sync.RWMutex
	busy           bool
	lastOp         string
	lastPath       string
	lastError      string
	stepExportMode cad.STEPExportMode
	envelopes      []*cadimport.ReferenceEnvelope
}

var cadInteropStore sync.Map // map[*Controller]*cadInteropState

// ClearCadInteropStore removes the controller's cached CAD interop status and
// imported reference envelopes from the process-wide store.
func ClearCadInteropStore(c *Controller) {
	if c == nil {
		return
	}
	cadInteropStore.Delete(c)
}

func (c *Controller) interopState() *cadInteropState {
	if v, ok := cadInteropStore.Load(c); ok {
		return v.(*cadInteropState)
	}
	st := &cadInteropState{}
	actual, _ := cadInteropStore.LoadOrStore(c, st)
	return actual.(*cadInteropState)
}

func (c *Controller) setInteropStatus(busy bool, op, path string, err error) {
	st := c.interopState()
	st.mu.Lock()
	st.busy = busy
	if op != "" {
		st.lastOp = op
	}
	if path != "" {
		st.lastPath = path
	}
	if err != nil {
		st.lastError = err.Error()
	} else if !busy {
		st.lastError = ""
	}
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// CADInteropStatusSnapshot returns a thread-safe snapshot of CAD interop state.
func (c *Controller) CADInteropStatusSnapshot() CADInteropStatus {
	st := c.interopState()
	st.mu.RLock()
	defer st.mu.RUnlock()
	return CADInteropStatus{
		Busy:          st.busy,
		LastOp:        st.lastOp,
		LastPath:      st.lastPath,
		LastError:     st.lastError,
		EnvelopeCount: len(st.envelopes),
	}
}

// ReferenceEnvelopesSnapshot returns a shallow copy of imported Keep-In /
// Keep-Out STEP/STL reference envelopes attached to this controller.
func (c *Controller) ReferenceEnvelopesSnapshot() []*cadimport.ReferenceEnvelope {
	st := c.interopState()
	st.mu.RLock()
	defer st.mu.RUnlock()
	out := make([]*cadimport.ReferenceEnvelope, len(st.envelopes))
	copy(out, st.envelopes)
	return out
}

func (c *Controller) setReferenceEnvelopesRaw(envs []*cadimport.ReferenceEnvelope) {
	st := c.interopState()
	st.mu.Lock()
	var cleaned []*cadimport.ReferenceEnvelope
	for _, env := range envs {
		if env != nil {
			cleaned = append(cleaned, env)
		}
	}
	st.envelopes = cleaned
	st.mu.Unlock()
	c.NotifyReferenceEnvelopesChanged()
	c.MarkDirty(DirtyLayout)
}

// AddReferenceEnvelope appends or replaces a Keep-In/Keep-Out reference envelope,
// recording an Undo/Redo entry on undoStack and marking the project dirty.
func (c *Controller) AddReferenceEnvelope(env *cadimport.ReferenceEnvelope) {
	if env == nil {
		return
	}
	st := c.interopState()
	st.mu.Lock()
	before := make([]*cadimport.ReferenceEnvelope, len(st.envelopes))
	copy(before, st.envelopes)
	replaced := false
	for i, existing := range st.envelopes {
		if existing != nil && existing.ID == env.ID {
			st.envelopes[i] = env
			replaced = true
			break
		}
	}
	if !replaced {
		st.envelopes = append(st.envelopes, env)
	}
	after := make([]*cadimport.ReferenceEnvelope, len(st.envelopes))
	copy(after, st.envelopes)
	st.mu.Unlock()
	c.RecordReferenceEnvelopeUndo("Add reference envelope "+env.ID, before, after)
	c.NotifyReferenceEnvelopesChanged()
}

// RemoveReferenceEnvelope deletes an imported reference envelope by ID,
// recording an Undo/Redo entry on undoStack and marking the project dirty.
func (c *Controller) RemoveReferenceEnvelope(id string) bool {
	st := c.interopState()
	st.mu.Lock()
	before := make([]*cadimport.ReferenceEnvelope, len(st.envelopes))
	copy(before, st.envelopes)
	removed := false
	for i, existing := range st.envelopes {
		if existing != nil && existing.ID == id {
			st.envelopes = append(st.envelopes[:i], st.envelopes[i+1:]...)
			removed = true
			break
		}
	}
	var after []*cadimport.ReferenceEnvelope
	if removed {
		after = make([]*cadimport.ReferenceEnvelope, len(st.envelopes))
		copy(after, st.envelopes)
	}
	st.mu.Unlock()
	if removed {
		c.RecordReferenceEnvelopeUndo("Remove reference envelope "+id, before, after)
		c.NotifyReferenceEnvelopesChanged()
	}
	return removed
}

// ClearReferenceEnvelopes removes all imported STEP/STL reference envelopes.
func (c *Controller) ClearReferenceEnvelopes() {
	st := c.interopState()
	st.mu.Lock()
	st.envelopes = nil
	st.mu.Unlock()
	c.NotifyReferenceEnvelopesChanged()
	c.MarkDirty(DirtyLayout)
}

func writeValidatedFile(path string, data []byte) error {
	if err := safeio.ValidateSafePath(path); err != nil {
		return fmt.Errorf("cad_interop: invalid path: %w", err)
	}
	clean := filepath.Clean(strings.TrimSpace(path))
	if err := safeio.RejectSymlinkAncestors(clean); err != nil {
		return fmt.Errorf("cad_interop: symlink ancestor rejected: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(clean), 0o750); err != nil {
		return fmt.Errorf("cad_interop: mkdir: %w", err)
	}
	return os.WriteFile(clean, data, 0o600)
}

// STEPExportMode returns the currently selected STEP AP242 export mode
// (SolidBRepDFM default vs NURBSPatches).
func (c *Controller) STEPExportMode() cad.STEPExportMode {
	st := c.interopState()
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.stepExportMode
}

// SetSTEPExportMode updates the active STEP AP242 export mode selector.
func (c *Controller) SetSTEPExportMode(mode cad.STEPExportMode) {
	st := c.interopState()
	st.mu.Lock()
	st.stepExportMode = mode
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// ImportOpenVSP3File imports an OpenVSP v3 (.vsp3) XML file and replaces the active aircraft model.
func (c *Controller) ImportOpenVSP3File(path string) (*model.AircraftModel, error) {
	m, err := geomio.ImportOpenVSP3File(path)
	if err != nil {
		return nil, err
	}
	if err := c.SetModel(m); err != nil {
		return nil, err
	}
	c.LogConsole("CAD", "Imported OpenVSP .vsp3 aircraft %q from %s", m.Meta.Name, filepath.Base(path))
	return m, nil
}

// ImportOpenVSP3Async imports an OpenVSP .vsp3 file off the UI thread with cancellation.
func (c *Controller) ImportOpenVSP3Async(ctx context.Context, path string, onDone func(*model.AircraftModel, error)) {
	c.setInteropStatus(true, "import_vsp3", path, nil)
	go func() {
		if ctx != nil && ctx.Err() != nil {
			c.setInteropStatus(false, "import_vsp3", path, ctx.Err())
			if onDone != nil {
				onDone(nil, ctx.Err())
			}
			return
		}
		m, err := c.ImportOpenVSP3File(path)
		c.setInteropStatus(false, "import_vsp3", path, err)
		if onDone != nil {
			onDone(m, err)
		}
	}()
}

// ExportOpenVSP3File exports the active aircraft model to an OpenVSP .vsp3 file.
func (c *Controller) ExportOpenVSP3File(path string) error {
	m, _ := c.ModelAndHardwareSnapshot()
	if m == nil {
		return errors.New("cad_interop: no active aircraft model")
	}
	raw, err := cad.ExportOpenVSP3(m)
	if err != nil {
		return err
	}
	if err := writeValidatedFile(path, raw); err != nil {
		return err
	}
	c.LogConsole("CAD", "Exported OpenVSP .vsp3 -> %s (%d bytes)", filepath.Base(path), len(raw))
	return nil
}

// ExportOpenVSP3Async runs OpenVSP .vsp3 export off the UI thread with cancellation.
func (c *Controller) ExportOpenVSP3Async(ctx context.Context, path string, onDone func(error)) {
	c.setInteropStatus(true, "export_vsp3", path, nil)
	go func() {
		if ctx != nil && ctx.Err() != nil {
			c.setInteropStatus(false, "export_vsp3", path, ctx.Err())
			if onDone != nil {
				onDone(ctx.Err())
			}
			return
		}
		err := c.ExportOpenVSP3File(path)
		c.setInteropStatus(false, "export_vsp3", path, err)
		if onDone != nil {
			onDone(err)
		}
	}()
}

// ExportCPACSFile exports the active aircraft model to a DLR CPACS v3.5 XML file.
func (c *Controller) ExportCPACSFile(path string) error {
	m, _ := c.ModelAndHardwareSnapshot()
	if m == nil {
		return errors.New("cad_interop: no active aircraft model")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return err
	}
	if err := cpacs.ExportFile(path, m); err != nil {
		return err
	}
	c.LogConsole("CAD", "Exported CPACS v3.5 XML -> %s", filepath.Base(path))
	return nil
}

// ExportCPACSAsync runs CPACS XML export off the UI thread with cancellation.
func (c *Controller) ExportCPACSAsync(ctx context.Context, path string, onDone func(error)) {
	c.setInteropStatus(true, "export_cpacs", path, nil)
	go func() {
		if ctx != nil && ctx.Err() != nil {
			c.setInteropStatus(false, "export_cpacs", path, ctx.Err())
			if onDone != nil {
				onDone(ctx.Err())
			}
			return
		}
		err := c.ExportCPACSFile(path)
		c.setInteropStatus(false, "export_cpacs", path, err)
		if onDone != nil {
			onDone(err)
		}
	}()
}

// ImportCPACSFile imports a DLR CPACS v3.5 XML file and replaces the active aircraft model.
func (c *Controller) ImportCPACSFile(path string) (*model.AircraftModel, error) {
	m, err := cpacs.ImportFile(path)
	if err != nil {
		return nil, err
	}
	if err := c.SetModel(m); err != nil {
		return nil, err
	}
	c.LogConsole("CAD", "Imported CPACS v3.5 aircraft %q from %s", m.Meta.Name, filepath.Base(path))
	return m, nil
}

// ImportCPACSAsync imports a CPACS XML file off the UI thread with cancellation.
func (c *Controller) ImportCPACSAsync(ctx context.Context, path string, onDone func(*model.AircraftModel, error)) {
	c.setInteropStatus(true, "import_cpacs", path, nil)
	go func() {
		if ctx != nil && ctx.Err() != nil {
			c.setInteropStatus(false, "import_cpacs", path, ctx.Err())
			if onDone != nil {
				onDone(nil, ctx.Err())
			}
			return
		}
		m, err := c.ImportCPACSFile(path)
		c.setInteropStatus(false, "import_cpacs", path, err)
		if onDone != nil {
			onDone(m, err)
		}
	}()
}

// ExportSTEPExtendedFile exports the active aircraft model (plus LiveHardware
// solids when opts.Hardware is nil and includeLiveHardware is true) to STEP AP242.
func (c *Controller) ExportSTEPExtendedFile(path string, opts cad.STEPExportOptions, includeLiveHardware bool) error {
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		return errors.New("cad_interop: no active aircraft model")
	}
	if includeLiveHardware && opts.Hardware == nil {
		opts.Hardware = hw
	}
	if opts.Livery == nil {
		c.mu.RLock()
		opts.Livery = c.ActiveLivery
		c.mu.RUnlock()
	}
	raw, err := cad.ExportSTEPAP242Extended(m, opts)
	if err != nil {
		return err
	}
	if err := writeValidatedFile(path, raw); err != nil {
		return err
	}
	c.LogConsole("CAD", "Exported STEP AP242 -> %s (%d bytes)", filepath.Base(path), len(raw))
	return nil
}

// ExportSTEPExtendedAsync runs extended STEP AP242 export off the UI thread.
func (c *Controller) ExportSTEPExtendedAsync(ctx context.Context, path string, opts cad.STEPExportOptions, includeLiveHardware bool, onDone func(error)) {
	c.setInteropStatus(true, "export_step", path, nil)
	go func() {
		if ctx != nil && ctx.Err() != nil {
			c.setInteropStatus(false, "export_step", path, ctx.Err())
			if onDone != nil {
				onDone(ctx.Err())
			}
			return
		}
		err := c.ExportSTEPExtendedFile(path, opts, includeLiveHardware)
		c.setInteropStatus(false, "export_step", path, err)
		if onDone != nil {
			onDone(err)
		}
	}()
}

// ImportReferenceEnvelopeFile imports a STEP or STL Keep-In / Keep-Out reference
// envelope (for example KiCad PCBs, camera gimbals, or payload bays) and attaches
// it to the controller.
func (c *Controller) ImportReferenceEnvelopeFile(path string, opts cadimport.ImportOptions) (*cadimport.ReferenceEnvelope, error) {
	env, err := cadimport.ImportReferenceFile(path, opts)
	if err != nil {
		return nil, err
	}
	c.AddReferenceEnvelope(env)
	c.LogConsole("CAD", "Imported %s reference envelope %q (%d tris) from %s", env.Kind, env.Name, env.TriangleCnt, filepath.Base(path))
	return env, nil
}

// ImportReferenceEnvelopeAsync runs STEP/STL reference import off the UI thread.
func (c *Controller) ImportReferenceEnvelopeAsync(ctx context.Context, path string, opts cadimport.ImportOptions, onDone func(*cadimport.ReferenceEnvelope, error)) {
	c.setInteropStatus(true, "import_ref_envelope", path, nil)
	go func() {
		if ctx != nil && ctx.Err() != nil {
			c.setInteropStatus(false, "import_ref_envelope", path, ctx.Err())
			if onDone != nil {
				onDone(nil, ctx.Err())
			}
			return
		}
		env, err := c.ImportReferenceEnvelopeFile(path, opts)
		c.setInteropStatus(false, "import_ref_envelope", path, err)
		if onDone != nil {
			onDone(env, err)
		}
	}()
}
