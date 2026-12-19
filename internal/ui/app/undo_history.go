package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

const (
	// MaxUndoSteps is the hard cap on Controller.undoStack length (#73).
	MaxUndoSteps = 128
	// FuelCoalesceWindow merges rapid consecutive fuel-slider drags into one undo step (#71).
	FuelCoalesceWindow = 600 * time.Millisecond
)

type featureFlagDelta struct {
	key    string
	before bool
	after  bool
}

// BatchFeatureTarget identifies a feature key/label pair for atomic batch
// visibility or suppression Undo/Redo operations.
type BatchFeatureTarget struct {
	Key   string
	Label string
}

type b5EditPayload struct {
	category string // "livery" | "mixer" | "hide" | "suppress" | "batch_hide" | "batch_suppress" | "proposal_reject" | "board_sync"

	liveryBefore *livery.LiverySpec
	liveryAfter  *livery.LiverySpec

	mixerBeforeJSON []byte
	mixerAfterJSON  []byte

	featureKey   string
	featureLabel string
	flagBefore   bool
	flagAfter    bool
	batchFlags   []featureFlagDelta

	proposalID     string
	proposalBefore ProposalStatus
	proposalAfter  ProposalStatus

	boardBefore boardSyncSnapshot
	boardAfter  boardSyncSnapshot

	undoFn func()
	redoFn func()
}

type boardSyncSnapshot struct {
	board     mechatronics.MountedBoard
	standoffs []mechatronics.FastenerInstance
	source    string
	summary   string
	massG     float64
	powerW    float64
}

type b5State struct {
	mu sync.RWMutex

	// Undo sidecar payloads keyed by editRecord.afterRev.
	edits          map[uint64]*b5EditPayload
	proposalAccept map[uint64]string
	lastFuelRev    uint64
	lastFuelAt     time.Time

	// #87 ProjectBundle extra assets (meshes & 3-view overlays).
	customMeshes []CustomMeshAsset
	threeView    ThreeViewOverlayBundle

	// #72 Autosave & crash recovery state.
	autosaveDir     string
	autosaveCancel  context.CancelFunc
	autosaveWG      sync.WaitGroup
	autosaveRunning bool
	lastAutosaveRev uint64
	recoveryPath    string
	preAutosaveHook func()

	// #88 Cancellable background worker lanes.
	workersMu        sync.Mutex
	workerCancel     map[string]context.CancelFunc
	workerGen        map[string]uint64
	workerWG         sync.WaitGroup
	pendingCameraFit atomic.Bool
}

func (c *Controller) ensureB5State() *b5State {
	c.b5Once.Do(func() {
		c.b5 = &b5State{
			edits:          make(map[uint64]*b5EditPayload),
			proposalAccept: make(map[uint64]string),
			workerCancel:   make(map[string]context.CancelFunc),
			workerGen:      make(map[string]uint64),
		}
	})
	return c.b5
}

func (c *Controller) trimUndoStackLocked() {
	if len(c.undoStack) <= MaxUndoSteps {
		return
	}
	drop := len(c.undoStack) - MaxUndoSteps
	st := c.ensureB5State()
	st.mu.Lock()
	for i := 0; i < drop; i++ {
		rev := c.undoStack[i].afterRev
		delete(st.edits, rev)
		delete(st.proposalAccept, rev)
		if st.lastFuelRev == rev {
			st.lastFuelRev = 0
		}
	}
	st.mu.Unlock()
	kept := make([]editRecord, MaxUndoSteps)
	copy(kept, c.undoStack[drop:])
	c.undoStack = kept
}

func (c *Controller) clearRedoStackLocked() {
	if len(c.redoStack) == 0 {
		return
	}
	if c.b5 != nil {
		st := c.b5
		st.mu.Lock()
		for i := range c.redoStack {
			rev := c.redoStack[i].afterRev
			delete(st.edits, rev)
			delete(st.proposalAccept, rev)
			if st.lastFuelRev == rev {
				st.lastFuelRev = 0
			}
		}
		st.mu.Unlock()
	}
	clear(c.redoStack)
	c.redoStack = c.redoStack[:0]
}

func (c *Controller) pushB5EditLocked(desc string, payload *b5EditPayload) uint64 {
	beforeRev, afterRev := c.advanceRevLocked()
	c.undoStack = append(c.undoStack, editRecord{
		kind:      editKindB5,
		desc:      desc,
		beforeRev: beforeRev,
		afterRev:  afterRev,
	})
	st := c.ensureB5State()
	st.mu.Lock()
	st.edits[afterRev] = payload
	st.lastFuelRev = 0
	st.mu.Unlock()
	c.trimUndoStackLocked()
	c.clearRedoStackLocked()
	return afterRev
}

func (c *Controller) setFuelFractionCoalesced(frac float64, now time.Time) {
	cur := c.Store.Snapshot()
	st := c.ensureB5State()

	c.mu.Lock()
	if c.LiveHardware == nil {
		c.LiveHardware = hardware.DefaultLayoutForModel(cur)
	}
	c.FuelFraction = frac

	st.mu.Lock()
	canCoalesce := st.lastFuelRev != 0 &&
		now.Sub(st.lastFuelAt) <= FuelCoalesceWindow &&
		len(c.undoStack) > 0 &&
		c.undoStack[len(c.undoStack)-1].kind == editKindHardware &&
		c.undoStack[len(c.undoStack)-1].afterRev == st.lastFuelRev
	st.mu.Unlock()

	if canCoalesce {
		c.LiveHardware.FuelFraction = frac
		for i := range c.LiveHardware.Items {
			c.LiveHardware.Items[i].FuelFraction = frac
		}
		c.setHardwareAutoDefault(false)
		top := &c.undoStack[len(c.undoStack)-1]
		top.hwAfter = c.LiveHardware.Clone()
		top.desc = fmt.Sprintf("Set fuel level %.0f%%", frac*100.0)
		c.clearRedoStackLocked()
		st.mu.Lock()
		st.lastFuelAt = now
		st.mu.Unlock()
		c.mu.Unlock()
		c.refreshHardwareCoupling(cur)
		return
	}

	before := c.LiveHardware.Clone()
	selBefore := c.SelectedHardwareID
	c.LiveHardware.FuelFraction = frac
	for i := range c.LiveHardware.Items {
		c.LiveHardware.Items[i].FuelFraction = frac
	}
	c.setHardwareAutoDefault(false)
	beforeRev, afterRev := c.advanceRevLocked()
	desc := fmt.Sprintf("Set fuel level %.0f%%", frac*100.0)
	c.undoStack = append(c.undoStack, editRecord{
		kind:      editKindHardware,
		desc:      desc,
		hwBefore:  before,
		hwAfter:   c.LiveHardware.Clone(),
		selBefore: selBefore,
		selAfter:  selBefore,
		beforeRev: beforeRev,
		afterRev:  afterRev,
	})
	c.trimUndoStackLocked()
	c.clearRedoStackLocked()
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    now,
		Source:  "HW",
		Message: desc,
	})
	st.mu.Lock()
	st.lastFuelRev = afterRev
	st.lastFuelAt = now
	st.mu.Unlock()
	c.mu.Unlock()

	c.refreshHardwareCoupling(cur)
}

func cloneLiveryPtr(l *livery.LiverySpec) *livery.LiverySpec {
	if l == nil {
		return nil
	}
	cp := l.Clone()
	return &cp
}

// ApplyLiveryWithUndo mutates ActiveLivery in a single Undo/Redo step (#71).
func (c *Controller) ApplyLiveryWithUndo(desc string, mut func(*livery.LiverySpec)) {
	if c == nil || mut == nil {
		return
	}
	if desc == "" {
		desc = "Edit livery"
	}
	c.mu.Lock()
	before := cloneLiveryPtr(c.ActiveLivery)
	var working livery.LiverySpec
	if c.ActiveLivery != nil {
		working = c.ActiveLivery.Clone()
	}
	if working.ComponentMaterials == nil {
		working.ComponentMaterials = make(map[string]string)
	}
	mut(&working)
	c.ActiveLivery = &working
	after := cloneLiveryPtr(c.ActiveLivery)
	c.pushB5EditLocked(desc, &b5EditPayload{
		category:     "livery",
		liveryBefore: before,
		liveryAfter:  after,
	})
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "PAINT",
		Message: desc,
	})
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// SetLiveryWithUndo replaces ActiveLivery with next in a single Undo/Redo step (#71).
func (c *Controller) SetLiveryWithUndo(desc string, next *livery.LiverySpec) {
	c.ApplyLiveryWithUndo(desc, func(dst *livery.LiverySpec) {
		if next != nil {
			*dst = next.Clone()
		}
	})
}

// UpdateControlMixerWithUndo mutates ControlMixer in a single Undo/Redo step (#71).
func (c *Controller) UpdateControlMixerWithUndo(desc string, mut func(*kinematics.ControlMixer)) {
	if c == nil || mut == nil {
		return
	}
	if desc == "" {
		desc = "Update control mixer"
	}
	cur := c.Store.Snapshot()
	c.mu.Lock()
	if c.ControlMixer == nil {
		c.ControlMixer = kinematics.DefaultMixerForModel(cur)
	}
	beforeJSON, _ := json.Marshal(c.ControlMixer)
	mut(c.ControlMixer)
	afterJSON, _ := json.Marshal(c.ControlMixer)
	c.pushB5EditLocked(desc, &b5EditPayload{
		category:        "mixer",
		mixerBeforeJSON: beforeJSON,
		mixerAfterJSON:  afterJSON,
	})
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "MIXER",
		Message: desc,
	})
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// ToggleFeatureHiddenWithUndo flips feature visibility with full Undo/Redo support (#71).
func (c *Controller) ToggleFeatureHiddenWithUndo(key, label string) bool {
	if c == nil || key == "" {
		return false
	}
	if label == "" {
		label = key
	}
	c.mu.Lock()
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	before := ws.HiddenFeatures[key]
	next := !before
	if next {
		ws.HiddenFeatures[key] = true
	} else {
		delete(ws.HiddenFeatures, key)
	}
	c.workstationMu.Unlock()

	desc := fmt.Sprintf("Show %s", label)
	if next {
		desc = fmt.Sprintf("Hide %s", label)
	}
	c.pushB5EditLocked(desc, &b5EditPayload{
		category:     "hide",
		featureKey:   key,
		featureLabel: label,
		flagBefore:   before,
		flagAfter:    next,
	})
	c.mu.Unlock()

	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return next
}

// SetBatchFeatureHiddenWithUndo sets hidden state on all targets in a single atomic Undo/Redo step.
func (c *Controller) SetBatchFeatureHiddenWithUndo(targets []BatchFeatureTarget, hidden bool) int {
	if c == nil || len(targets) == 0 {
		return 0
	}
	c.mu.Lock()
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	deltas := make([]featureFlagDelta, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		if t.Key == "" {
			continue
		}
		if _, dup := seen[t.Key]; dup {
			continue
		}
		seen[t.Key] = struct{}{}
		before := ws.HiddenFeatures[t.Key]
		if before == hidden {
			continue
		}
		if hidden {
			ws.HiddenFeatures[t.Key] = true
		} else {
			delete(ws.HiddenFeatures, t.Key)
		}
		deltas = append(deltas, featureFlagDelta{key: t.Key, before: before, after: hidden})
	}
	c.workstationMu.Unlock()

	if len(deltas) == 0 {
		c.mu.Unlock()
		return 0
	}
	verb := "Show"
	if hidden {
		verb = "Hide"
	}
	c.pushB5EditLocked(fmt.Sprintf("%s %d item(s)", verb, len(deltas)), &b5EditPayload{
		category:   "batch_hide",
		batchFlags: deltas,
	})
	c.mu.Unlock()

	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return len(deltas)
}

// ToggleFeatureSuppressedWithUndo flips parametric suppression with full Undo/Redo support (#71).
func (c *Controller) ToggleFeatureSuppressedWithUndo(key, label string) bool {
	if c == nil || key == "" {
		return false
	}
	if label == "" {
		label = key
	}
	c.mu.Lock()
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	before := ws.SuppressedFeatures[key]
	next := !before
	if next {
		ws.SuppressedFeatures[key] = true
	} else {
		delete(ws.SuppressedFeatures, key)
	}
	c.workstationMu.Unlock()

	desc := fmt.Sprintf("Unsuppress %s", label)
	if next {
		desc = fmt.Sprintf("Suppress %s", label)
	}
	c.pushB5EditLocked(desc, &b5EditPayload{
		category:     "suppress",
		featureKey:   key,
		featureLabel: label,
		flagBefore:   before,
		flagAfter:    next,
	})
	c.mu.Unlock()

	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	c.ScheduleBackgroundRefresh(120 * time.Millisecond)
	return next
}

// SetBatchFeatureSuppressedWithUndo sets suppression on all targets in a single atomic Undo/Redo step.
func (c *Controller) SetBatchFeatureSuppressedWithUndo(targets []BatchFeatureTarget, suppressed bool) int {
	if c == nil || len(targets) == 0 {
		return 0
	}
	c.mu.Lock()
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	deltas := make([]featureFlagDelta, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		if t.Key == "" {
			continue
		}
		if _, dup := seen[t.Key]; dup {
			continue
		}
		seen[t.Key] = struct{}{}
		before := ws.SuppressedFeatures[t.Key]
		if before == suppressed {
			continue
		}
		if suppressed {
			ws.SuppressedFeatures[t.Key] = true
		} else {
			delete(ws.SuppressedFeatures, t.Key)
		}
		deltas = append(deltas, featureFlagDelta{key: t.Key, before: before, after: suppressed})
	}
	c.workstationMu.Unlock()

	if len(deltas) == 0 {
		c.mu.Unlock()
		return 0
	}
	verb := "Unsuppress"
	if suppressed {
		verb = "Suppress"
	}
	c.pushB5EditLocked(fmt.Sprintf("%s %d item(s)", verb, len(deltas)), &b5EditPayload{
		category:   "batch_suppress",
		batchFlags: deltas,
	})
	c.mu.Unlock()

	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	c.ScheduleBackgroundRefresh(120 * time.Millisecond)
	return len(deltas)
}

// DecideProposalWithUndo accepts or rejects a pending AI/MCP proposal with full Undo/Redo support (#71).
func (c *Controller) DecideProposalWithUndo(id string, accept bool) error {
	if c == nil {
		return errors.New("app: nil controller")
	}
	if accept {
		if err := c.DecideProposal(id, true); err != nil {
			return err
		}
		c.mu.Lock()
		c.trimUndoStackLocked()
		if n := len(c.undoStack); n > 0 {
			afterRev := c.undoStack[n-1].afterRev
			st := c.ensureB5State()
			st.mu.Lock()
			st.proposalAccept[afterRev] = id
			st.mu.Unlock()
		}
		c.mu.Unlock()
		return nil
	}

	c.mu.Lock()
	var target *Proposal
	for _, p := range c.Proposals {
		if p.ID == id && p.Status == ProposalPending {
			target = p
			break
		}
	}
	if target == nil {
		c.mu.Unlock()
		return fmt.Errorf("proposal %q not found or already decided", id)
	}
	target.Status = ProposalRejected
	c.pushB5EditLocked(fmt.Sprintf("Reject proposal %s", id), &b5EditPayload{
		category:       "proposal_reject",
		proposalID:     id,
		proposalBefore: ProposalPending,
		proposalAfter:  ProposalRejected,
	})
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "USER",
		Message: fmt.Sprintf("Rejected %s", id),
	})
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyMCP | DirtySceneGeom | DirtyCharts)
	return nil
}

// ApplyBoardSyncWithUndo applies a synced .np-board payload with full Undo/Redo support (#71).
func (c *Controller) ApplyBoardSyncWithUndo(
	desc string,
	board mechatronics.MountedBoard,
	standoffs []mechatronics.FastenerInstance,
	source string,
) {
	if c == nil {
		return
	}
	if desc == "" {
		desc = "Sync .np-board"
	}
	c.mu.Lock()
	before := boardSyncSnapshot{
		board:     c.SyncedBoard,
		standoffs: append([]mechatronics.FastenerInstance(nil), c.SyncedStandoffs...),
		source:    c.BoardSyncSource,
		summary:   c.LastBoardSyncSummary,
		massG:     c.SyncedBoardMassG,
		powerW:    c.SyncedBoardPowerW,
	}
	c.SyncedBoard = board
	c.SyncedStandoffs = append([]mechatronics.FastenerInstance(nil), standoffs...)
	c.BoardSyncSource = source
	c.BoardSyncSeq++
	c.BoardSyncAt = time.Now()
	c.SyncedBoardMassG = board.Board.MassG
	var powerW float64
	for _, r := range board.Board.PowerRails {
		powerW += r.NominalVoltV * r.MaxCurrentA
	}
	c.SyncedBoardPowerW = powerW
	c.LastBoardSyncSummary = fmt.Sprintf("%s (%s, %.1fg)", board.Board.Name, source, board.Board.MassG)
	after := boardSyncSnapshot{
		board:     c.SyncedBoard,
		standoffs: append([]mechatronics.FastenerInstance(nil), c.SyncedStandoffs...),
		source:    c.BoardSyncSource,
		summary:   c.LastBoardSyncSummary,
		massG:     c.SyncedBoardMassG,
		powerW:    c.SyncedBoardPowerW,
	}
	c.pushB5EditLocked(desc, &b5EditPayload{
		category:    "board_sync",
		boardBefore: before,
		boardAfter:  after,
	})
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

func (c *Controller) applyB5Payload(p *b5EditPayload, isUndo bool) {
	if p == nil {
		return
	}
	switch p.category {
	case "livery":
		c.mu.Lock()
		if isUndo {
			c.ActiveLivery = cloneLiveryPtr(p.liveryBefore)
		} else {
			c.ActiveLivery = cloneLiveryPtr(p.liveryAfter)
		}
		c.mu.Unlock()
		c.RebuildScene()
		c.MarkDirty(DirtyLayout | DirtySceneGeom)
	case "mixer":
		raw := p.mixerAfterJSON
		if isUndo {
			raw = p.mixerBeforeJSON
		}
		if len(raw) > 0 {
			var mx kinematics.ControlMixer
			if err := json.Unmarshal(raw, &mx); err == nil {
				c.mu.Lock()
				c.ControlMixer = &mx
				c.mu.Unlock()
			}
		}
		c.MarkDirty(DirtyLayout | DirtySceneGeom)
	case "hide":
		val := p.flagAfter
		if isUndo {
			val = p.flagBefore
		}
		c.workstationMu.Lock()
		ws := c.workstationStateLocked()
		if val {
			ws.HiddenFeatures[p.featureKey] = true
		} else {
			delete(ws.HiddenFeatures, p.featureKey)
		}
		c.workstationMu.Unlock()
		c.RebuildScene()
		c.MarkDirty(DirtyLayout | DirtySceneGeom)
	case "suppress":
		val := p.flagAfter
		if isUndo {
			val = p.flagBefore
		}
		c.workstationMu.Lock()
		ws := c.workstationStateLocked()
		if val {
			ws.SuppressedFeatures[p.featureKey] = true
		} else {
			delete(ws.SuppressedFeatures, p.featureKey)
		}
		c.workstationMu.Unlock()
		c.RebuildScene()
		c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
		c.ScheduleBackgroundRefresh(120 * time.Millisecond)
	case "batch_hide":
		c.workstationMu.Lock()
		ws := c.workstationStateLocked()
		for _, d := range p.batchFlags {
			val := d.after
			if isUndo {
				val = d.before
			}
			if val {
				ws.HiddenFeatures[d.key] = true
			} else {
				delete(ws.HiddenFeatures, d.key)
			}
		}
		c.workstationMu.Unlock()
		c.RebuildScene()
		c.MarkDirty(DirtyLayout | DirtySceneGeom)
	case "batch_suppress":
		c.workstationMu.Lock()
		ws := c.workstationStateLocked()
		for _, d := range p.batchFlags {
			val := d.after
			if isUndo {
				val = d.before
			}
			if val {
				ws.SuppressedFeatures[d.key] = true
			} else {
				delete(ws.SuppressedFeatures, d.key)
			}
		}
		c.workstationMu.Unlock()
		c.RebuildScene()
		c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
		c.ScheduleBackgroundRefresh(120 * time.Millisecond)
	case "proposal_reject":
		status := p.proposalAfter
		if isUndo {
			status = p.proposalBefore
		}
		c.mu.Lock()
		for _, prop := range c.Proposals {
			if prop.ID == p.proposalID {
				prop.Status = status
				break
			}
		}
		c.mu.Unlock()
		c.RebuildScene()
		c.MarkDirty(DirtyMCP | DirtySceneGeom | DirtyCharts)
	case "board_sync":
		snap := p.boardAfter
		if isUndo {
			snap = p.boardBefore
		}
		c.mu.Lock()
		c.SyncedBoard = snap.board
		c.SyncedStandoffs = append([]mechatronics.FastenerInstance(nil), snap.standoffs...)
		c.BoardSyncSource = snap.source
		c.LastBoardSyncSummary = snap.summary
		c.SyncedBoardMassG = snap.massG
		c.SyncedBoardPowerW = snap.powerW
		c.BoardSyncSeq++
		c.mu.Unlock()
		c.RebuildScene()
		c.MarkDirty(DirtyLayout | DirtySceneGeom)
	case "custom":
		if isUndo {
			if p.undoFn != nil {
				p.undoFn()
			}
		} else if p.redoFn != nil {
			p.redoFn()
		}
	}
}

// UndoAny reverts the top edit across all Wave 3 B5 domains (model, hardware,
// combined, livery, mixer, hide/suppress, proposals, and .np-board sync).
func (c *Controller) UndoAny() error {
	if c == nil {
		return errors.New("app: nil controller")
	}
	popped, isB5, err := c.undoInternal(true)
	if err != nil {
		return err
	}
	if isB5 {
		st := c.ensureB5State()
		st.mu.RLock()
		payload := st.edits[popped.afterRev]
		st.mu.RUnlock()
		c.applyB5Payload(payload, true)
		return nil
	}
	// Sync FuelFraction for hardware edits and proposal status for accepted proposals.
	if popped.kind == editKindHardware && popped.hwBefore != nil {
		c.mu.Lock()
		c.FuelFraction = popped.hwBefore.FuelFraction
		c.mu.Unlock()
	}
	st := c.ensureB5State()
	st.mu.RLock()
	propID := st.proposalAccept[popped.afterRev]
	st.mu.RUnlock()
	if propID != "" {
		c.mu.Lock()
		for _, prop := range c.Proposals {
			if prop.ID == propID {
				prop.Status = ProposalPending
				break
			}
		}
		c.mu.Unlock()
		c.MarkDirty(DirtyMCP | DirtyLayout)
	}
	return nil
}

// RedoAny reapplies the most recently undone edit across all Wave 3 B5 domains.
func (c *Controller) RedoAny() error {
	if c == nil {
		return errors.New("app: nil controller")
	}
	popped, isB5, err := c.redoInternal(true)
	if err != nil {
		return err
	}
	if isB5 {
		st := c.ensureB5State()
		st.mu.RLock()
		payload := st.edits[popped.afterRev]
		st.mu.RUnlock()
		c.applyB5Payload(payload, false)
		return nil
	}
	if popped.kind == editKindHardware && popped.hwAfter != nil {
		c.mu.Lock()
		c.FuelFraction = popped.hwAfter.FuelFraction
		c.mu.Unlock()
	}
	st := c.ensureB5State()
	st.mu.RLock()
	propID := st.proposalAccept[popped.afterRev]
	st.mu.RUnlock()
	if propID != "" {
		c.mu.Lock()
		for _, prop := range c.Proposals {
			if prop.ID == propID {
				prop.Status = ProposalAccepted
				break
			}
		}
		c.mu.Unlock()
		c.MarkDirty(DirtyMCP | DirtyLayout)
	}
	return nil
}

// UndoHistoryEntry represents one inspectable step in the Undo/Redo timeline (#73).
type UndoHistoryEntry struct {
	Index       int
	Description string
	IsCurrent   bool
	IsRedo      bool
	Kind        string
}

func editKindLabel(k editKind) string {
	switch k {
	case editKindHardware:
		return "HW"
	case editKindCombined:
		return "CAD+HW"
	case editKindB5:
		return "STATE"
	default:
		return "CAD"
	}
}

// UndoHistoryEntries returns the ordered timeline: index 0 is initial state,
// 1..len(undoStack) are applied edits, and remaining entries are redoable future edits.
func (c *Controller) UndoHistoryEntries() []UndoHistoryEntry {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	uLen := len(c.undoStack)
	rLen := len(c.redoStack)
	entries := make([]UndoHistoryEntry, 0, 1+uLen+rLen)
	entries = append(entries, UndoHistoryEntry{
		Index:       0,
		Description: "Initial State",
		IsCurrent:   uLen == 0,
		Kind:        "BASE",
	})
	for i, rec := range c.undoStack {
		desc := rec.desc
		if desc == "" {
			desc = "Edit"
		}
		entries = append(entries, UndoHistoryEntry{
			Index:       i + 1,
			Description: desc,
			IsCurrent:   i == uLen-1,
			Kind:        editKindLabel(rec.kind),
		})
	}
	for i := rLen - 1; i >= 0; i-- {
		rec := c.redoStack[i]
		desc := rec.desc
		if desc == "" {
			desc = "Edit"
		}
		entries = append(entries, UndoHistoryEntry{
			Index:       uLen + (rLen - i),
			Description: desc,
			IsRedo:      true,
			Kind:        editKindLabel(rec.kind),
		})
	}
	c.mu.RUnlock()
	return entries
}

// UndoDepth returns the current number of undoable steps.
func (c *Controller) UndoDepth() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	n := len(c.undoStack)
	c.mu.RUnlock()
	return n
}

// RedoDepth returns the current number of redoable steps.
func (c *Controller) RedoDepth() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	n := len(c.redoStack)
	c.mu.RUnlock()
	return n
}

// JumpToUndoStep moves the active timeline directly to targetIdx (from UndoHistoryEntries).
func (c *Controller) JumpToUndoStep(targetIdx int) error {
	if c == nil {
		return errors.New("app: nil controller")
	}
	c.mu.RLock()
	curIdx := len(c.undoStack)
	maxIdx := curIdx + len(c.redoStack)
	c.mu.RUnlock()

	if targetIdx < 0 || targetIdx > maxIdx {
		return fmt.Errorf("app: undo step %d out of range [0..%d]", targetIdx, maxIdx)
	}
	for curIdx > targetIdx {
		if err := c.UndoAny(); err != nil {
			return err
		}
		curIdx--
	}
	for curIdx < targetIdx {
		if err := c.RedoAny(); err != nil {
			return err
		}
		curIdx++
	}
	return nil
}
