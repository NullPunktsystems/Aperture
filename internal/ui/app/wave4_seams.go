package app

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l3"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
)

const (
	asyncTaskWave4CompGeom = "wave4_compgeom"
	asyncTaskWave4L3Panel  = "wave4_l3_panel"
)

// L3PanelStateSnapshot is a race-free snapshot of async L3 3D Morino panel solver state.
type L3PanelStateSnapshot struct {
	Running   bool
	Result    *l3.PanelRunResult
	Err       string
	UpdatedAt time.Time
}

type wave4AppState struct {
	mu             sync.RWMutex
	compGeom       *compgeom.CompGeomResult
	compGeomRev    model.RevisionID
	l3Seq          uint64
	l3Snap         L3PanelStateSnapshot
	envListener    func([]*cadimport.ReferenceEnvelope)
	parentingSpecs []parenting.AttachmentSpec
	fairings       []compgeom.FairingSpec
}

var wave4AppStore sync.Map // map[*Controller]*wave4AppState

func (c *Controller) wave4State() *wave4AppState {
	if v, ok := wave4AppStore.Load(c); ok {
		return v.(*wave4AppState)
	}
	st := &wave4AppState{}
	actual, _ := wave4AppStore.LoadOrStore(c, st)
	return actual.(*wave4AppState)
}

// CompGeomSnapshot returns the latest buried-root-subtracted CompGeom result for
// aero, mass, and mission consumers.
func (c *Controller) CompGeomSnapshot() *compgeom.CompGeomResult {
	if c == nil {
		return nil
	}
	v, ok := wave4AppStore.Load(c)
	if !ok || v == nil {
		return nil
	}
	st := v.(*wave4AppState)
	st.mu.RLock()
	res := st.compGeom
	st.mu.RUnlock()
	return res
}

// HonestWettedAreaM2 returns the CompGeom buried-root-subtracted total wetted area (m^2),
// or 0 if not yet computed.
func (c *Controller) HonestWettedAreaM2() float64 {
	res := c.CompGeomSnapshot()
	if res == nil || math.IsNaN(res.TotalNetWetAreaM2) || math.IsInf(res.TotalNetWetAreaM2, 0) || res.TotalNetWetAreaM2 < 0 {
		return 0
	}
	return res.TotalNetWetAreaM2
}

// HonestInternalVolumeM3 returns the CompGeom net internal volume (m^3), or 0 if unavailable.
func (c *Controller) HonestInternalVolumeM3() float64 {
	res := c.CompGeomSnapshot()
	if res == nil || math.IsNaN(res.TotalNetVolumeM3) || math.IsInf(res.TotalNetVolumeM3, 0) || res.TotalNetVolumeM3 < 0 {
		return 0
	}
	return res.TotalNetVolumeM3
}

// RefreshCompGeom runs deterministic CompGeom intersection accounting (and parenting
// resolution when attachments are present) on m and caches the result on c.
func (c *Controller) RefreshCompGeom(m *model.AircraftModel) (*compgeom.CompGeomResult, error) {
	if c == nil {
		return nil, errors.New("compgeom: nil controller")
	}
	if m == nil {
		m = c.Store.Snapshot()
	}
	if m == nil {
		return nil, errors.New("compgeom: nil aircraft model")
	}
	// Resolve any parent-child attachment metadata non-destructively on a working copy.
	work := m
	if res, err := compgeom.AnalyzeModel(work, compgeom.DefaultOptions()); err == nil {
		st := c.wave4State()
		st.mu.Lock()
		st.compGeom = res
		st.compGeomRev = m.Revision
		st.mu.Unlock()
		return res, nil
	} else {
		return nil, err
	}
}

// ApplyParentingAttachments resolves and applies a set of hierarchical component
// attachments onto a cloned model via a reversible model.Command so prior Undo
// entries are preserved, rejecting parent cycles cleanly.
func (c *Controller) ApplyParentingAttachments(specs []parenting.AttachmentSpec) (*parenting.ResolvedHierarchy, error) {
	if c == nil || len(specs) == 0 {
		return nil, nil
	}
	cur := c.Store.Snapshot()
	if cur == nil {
		return nil, errors.New("parenting: nil aircraft model")
	}
	next, resolved, err := parenting.ApplyToModel(cur, specs)
	if err != nil {
		return nil, err
	}
	prevSnap, err := cur.Clone()
	if err != nil {
		return nil, err
	}
	nextSnap, err := next.Clone()
	if err != nil {
		return nil, err
	}
	cmd := &model.FuncCommand{
		CmdID: "wave4.apply_parenting",
		Desc:  "Apply component parenting attachments",
		Paths: []string{"geometry"},
		DoFn: func(m *model.AircraftModel) error {
			cp, err := nextSnap.Clone()
			if err != nil {
				return err
			}
			*m = *cp
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			cp, err := prevSnap.Clone()
			if err != nil {
				return err
			}
			*m = *cp
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return nil, err
	}
	c.setWave4ParentingSpecsRaw(specs)
	c.RefreshCompGeomAsync()
	return resolved, nil
}

// RefreshCompGeomAsync computes CompGeom OML wetted-area and internal-volume accounting
// off the Gio UI thread via the controller's async runner.
func (c *Controller) RefreshCompGeomAsync() {
	if c == nil {
		return
	}
	m := c.Store.Snapshot()
	if m == nil {
		return
	}
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskWave4CompGeom,
		Label: "CompGeom Wetted-Area Analysis",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			_, err := c.RefreshCompGeom(m)
			return err
		},
		OnDone: func(_ async.TaskProgress, _ error) {
			c.MarkDirty(DirtyLayout)
		},
	})
}

// SetReferenceEnvelopeListener registers a callback invoked whenever imported
// Keep-In/Keep-Out reference envelopes are synchronized.
func (c *Controller) SetReferenceEnvelopeListener(fn func([]*cadimport.ReferenceEnvelope)) {
	if c == nil {
		return
	}
	st := c.wave4State()
	st.mu.Lock()
	st.envListener = fn
	st.mu.Unlock()
}

// NotifyReferenceEnvelopesChanged notifies the registered listener (e.g. PackagingCheckPanel)
// with the current ReferenceEnvelopesSnapshot.
func (c *Controller) NotifyReferenceEnvelopesChanged() {
	if c == nil {
		return
	}
	v, ok := wave4AppStore.Load(c)
	if !ok || v == nil {
		return
	}
	st := v.(*wave4AppState)
	st.mu.RLock()
	fn := st.envListener
	st.mu.RUnlock()
	if fn != nil {
		fn(c.ReferenceEnvelopesSnapshot())
	}
}

// L3PanelSnapshot returns a concurrency-safe snapshot of the L3 3D Morino panel solver state.
func (c *Controller) L3PanelSnapshot() L3PanelStateSnapshot {
	if c == nil {
		return L3PanelStateSnapshot{}
	}
	st := c.wave4State()
	st.mu.RLock()
	snap := st.l3Snap
	st.mu.RUnlock()
	return snap
}

// StartL3PanelAnalysis launches the L3 3D thick-body Morino panel solver asynchronously,
// cancelling any prior in-flight L3 panel run.
func (c *Controller) StartL3PanelAnalysis(cfg l3.PanelRunConfig) {
	if c == nil {
		return
	}
	m := c.Store.Snapshot()
	if m == nil {
		return
	}
	st := c.wave4State()
	st.mu.Lock()
	st.l3Seq++
	seq := st.l3Seq
	st.l3Snap.Running = true
	st.l3Snap.Err = ""
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout)

	var res *l3.PanelRunResult
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskWave4L3Panel,
		Label: "L3 3D Panel Solver",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			r, err := l3.RunL3Panel(ctx, m, cfg)
			if err != nil {
				return err
			}
			res = r
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			st.mu.Lock()
			if st.l3Seq != seq {
				st.mu.Unlock()
				return
			}
			st.l3Snap.Running = false
			st.l3Snap.UpdatedAt = time.Now()
			if err != nil {
				if errors.Is(err, context.Canceled) {
					st.l3Snap.Err = ""
				} else {
					st.l3Snap.Err = err.Error()
				}
			} else {
				st.l3Snap.Result = res
				st.l3Snap.Err = ""
			}
			st.mu.Unlock()
			c.MarkDirty(DirtyLayout)
		},
	})
}

// LivePropSnapshot returns a mutex-protected copy of Controller.LiveProp for
// background panels and solver triggers.
func (c *Controller) LivePropSnapshot() LivePropState {
	if c == nil {
		return LivePropState{}
	}
	c.mu.RLock()
	snap := c.LiveProp
	c.mu.RUnlock()
	return snap
}

// CancelL3PanelAnalysis cancels any in-flight L3 3D panel solver job.
func (c *Controller) CancelL3PanelAnalysis() {
	if c == nil {
		return
	}
	c.asyncRunner().Cancel(asyncTaskWave4L3Panel)
	st := c.wave4State()
	st.mu.Lock()
	st.l3Seq++
	st.l3Snap.Running = false
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}
