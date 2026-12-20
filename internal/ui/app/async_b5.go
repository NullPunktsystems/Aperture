package app

import (
	"context"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
)

const (
	// Async worker lane identifiers (#88).
	AsyncLanePhysicsRebuild = "b5-physics-rebuild"
	AsyncLaneProjectLoad    = "b5-project-load"
	AsyncLanePropulsion     = "b5-propulsion"
	AsyncLaneSimSubTab      = "b5-sim-subtab"
)

func (c *Controller) startLaneWorker(lane string, fn func(ctx context.Context, gen uint64)) uint64 {
	st := c.ensureB5State()
	st.workersMu.Lock()
	if prevCancel := st.workerCancel[lane]; prevCancel != nil {
		prevCancel()
	}
	gen := st.workerGen[lane] + 1
	st.workerGen[lane] = gen
	ctx, cancel := context.WithCancel(context.Background())
	st.workerCancel[lane] = cancel
	st.workerWG.Add(1)
	st.workersMu.Unlock()

	go func() {
		defer st.workerWG.Done()
		defer func() {
			cancel()
			st.workersMu.Lock()
			if st.workerGen[lane] == gen {
				delete(st.workerCancel, lane)
			}
			st.workersMu.Unlock()
		}()
		fn(ctx, gen)
	}()
	return gen
}

func (c *Controller) isLatestLaneGen(lane string, gen uint64) bool {
	st := c.ensureB5State()
	st.workersMu.Lock()
	cur := st.workerGen[lane]
	st.workersMu.Unlock()
	return cur == gen
}

// CancelAllAsyncWorkers cancels every in-flight B5 background worker lane.
func (c *Controller) CancelAllAsyncWorkers() {
	if c == nil {
		return
	}
	st := c.ensureB5State()
	st.workersMu.Lock()
	for lane, cancel := range st.workerCancel {
		if cancel != nil {
			cancel()
		}
		delete(st.workerCancel, lane)
		st.workerGen[lane]++
	}
	st.workersMu.Unlock()
}

// WaitAsyncWorkers blocks until all spawned B5 background worker goroutines exit.
func (c *Controller) WaitAsyncWorkers() {
	if c == nil {
		return
	}
	c.ensureB5State().workerWG.Wait()
}

// IsAsyncLaneRunning reports whether a B5 background worker is currently active in lane.
func (c *Controller) IsAsyncLaneRunning(lane string) bool {
	if c == nil {
		return false
	}
	st := c.ensureB5State()
	st.workersMu.Lock()
	_, running := st.workerCancel[lane]
	st.workersMu.Unlock()
	return running
}

// TriggerFullPhysicsRebuildAsync runs an F5 full physics rebuild on a cancellable
// background worker without blocking the UI thread (#88).
func (c *Controller) TriggerFullPhysicsRebuildAsync(onDone func(error)) uint64 {
	if c == nil {
		return 0
	}
	c.bgComputing.Store(true)
	c.MarkDirty(DirtyLayout)
	return c.startLaneWorker(AsyncLanePhysicsRebuild, func(ctx context.Context, gen uint64) {
		if ctx.Err() != nil || !c.isLatestLaneGen(AsyncLanePhysicsRebuild, gen) {
			if onDone != nil {
				onDone(context.Canceled)
			}
			return
		}
		c.InitEvoDefaults()
		c.RefreshLivePhysics(ctx)
		stale := ctx.Err() != nil || !c.isLatestLaneGen(AsyncLanePhysicsRebuild, gen)
		if !stale {
			c.bgComputing.Store(false)
			c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCharts)
		}
		if onDone != nil {
			if stale {
				onDone(context.Canceled)
			} else {
				onDone(nil)
			}
		}
	})
}

// NewProjectAsync creates a fresh scratch project from templateID (default "blank")
// on a cancellable background worker for Ctrl+N without blocking the UI thread (#88).
func (c *Controller) NewProjectAsync(templateID string, onDone func(error)) uint64 {
	if strings.TrimSpace(templateID) == "" {
		templateID = "blank"
	}
	return c.loadPresetOrTemplateAsync(templateID, true, onDone)
}

// LoadPresetAsync loads a built-in reference preset on a cancellable background worker,
// cancelling any superseded load and discarding stale results (#88).
func (c *Controller) LoadPresetAsync(refID string, onDone func(error)) uint64 {
	return c.loadPresetOrTemplateAsync(refID, true, onDone)
}

func (c *Controller) loadPresetOrTemplateAsync(refID string, clearProjectPath bool, onDone func(error)) uint64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	c.resetUndoAndDirtyLocked()
	c.mu.Unlock()
	c.bgComputing.Store(true)
	c.MarkDirty(DirtyLayout)
	return c.startLaneWorker(AsyncLaneProjectLoad, func(ctx context.Context, gen uint64) {
		if ctx.Err() != nil || !c.isLatestLaneGen(AsyncLaneProjectLoad, gen) {
			if onDone != nil {
				onDone(context.Canceled)
			}
			return
		}

		preset, ok := manifest.FindPreset(refID)
		if !ok {
			preset, _ = manifest.FindPreset(defaultFallbackRefID())
		}
		canonicalID := preset.ID
		if canonicalID == "" {
			canonicalID = defaultFallbackRefID()
		}
		factory, ok := refModelFactories[canonicalID]
		if !ok {
			factory = defaultFallbackRefModel
		}
		m, err := factory()
		if err != nil {
			if c.isLatestLaneGen(AsyncLaneProjectLoad, gen) {
				c.bgComputing.Store(false)
			}
			if onDone != nil {
				onDone(err)
			}
			return
		}
		defaultMach := preset.DefaultMach
		if defaultMach <= 0 {
			defaultMach = defaultInitialMach()
		}
		defaultRAM := preset.DefaultRAM
		if defaultRAM == "" {
			defaultRAM = "PEC"
		}

		liv := defaultLiveryForRef(canonicalID, m)
		rig := kinematics.DefaultRigForModel(m)
		mixer := kinematics.DefaultMixerForModel(m)
		deltas := kinematics.ComputePhysicsDeltas(m, rig)
		hw := hardware.DefaultLayoutForModel(m)
		if canonicalID == "blank" {
			hw = &hardware.HardwareLayout{FuelFraction: 1.0}
		}

		if ctx.Err() != nil || !c.isLatestLaneGen(AsyncLaneProjectLoad, gen) {
			if onDone != nil {
				onDone(context.Canceled)
			}
			return
		}

		c.mu.Lock()
		if !c.isLatestLaneGen(AsyncLaneProjectLoad, gen) {
			c.mu.Unlock()
			if onDone != nil {
				onDone(context.Canceled)
			}
			return
		}
		if err := c.Store.Reset(m); err != nil {
			c.bgComputing.Store(false)
			c.mu.Unlock()
			if onDone != nil {
				onDone(err)
			}
			return
		}
		c.ActiveRefID = canonicalID
		if clearProjectPath {
			c.ProjectPath = ""
			c.ProjectName = m.Meta.Name
			c.RemoteVaultID = ""
			c.RemoteVaultRev = 0
			c.projectEncrypted.Store(false)
			c.replaceVaultSecretLocked(nil)
		}
		c.AeroMach = defaultMach
		c.setRadarRAMName(defaultRAM)
		c.ActiveLivery = liv
		c.LiveRig = rig
		c.ControlMixer = mixer
		c.LiveKinDeltas = deltas
		c.LiveClashes = nil
		c.LiveHardware = hw
		c.setHardwareAutoDefault(canonicalID != "blank")
		c.FuelFraction = 1.0
		c.SelectedHardwareID = ""
		c.baseHWCGValid = false
		c.GearDeploy01 = 0
		c.FlapDeg = 0
		c.AileronDeg = 0
		c.ElevatorDeg = 0
		c.RudderDeg = 0
		c.BayDoorDeg = 0
		c.CanopyDeg = 0
		c.TVCPitchDeg = 0
		c.SelectedComp = 0
		c.clearMultiSelectionLocked()
		c.resetUndoAndDirtyLocked()
		c.Proposals = nil
		c.physicsGen.Add(1)
		c.mu.Unlock()

		c.clearWave46Stores()
		c.RefreshLivePhysics(ctx)
		if ctx.Err() != nil || !c.isLatestLaneGen(AsyncLaneProjectLoad, gen) {
			if onDone != nil {
				onDone(context.Canceled)
			}
			return
		}
		c.ensureB5State().pendingCameraFit.Store(true)
		c.bgComputing.Store(false)
		c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCamera | DirtyCharts)
		if onDone != nil {
			onDone(nil)
		}
	})
}

// ConsumePendingCameraFit atomically consumes a deferred UI-thread camera FitBBox
// request produced by background preset/project loads (#88).
func (c *Controller) ConsumePendingCameraFit() bool {
	if c == nil {
		return false
	}
	return c.ensureB5State().pendingCameraFit.Swap(false)
}

// AeroFieldMesh returns the latest live VLM/L3 AeroFieldMesh computed by RefreshLivePhysics (#85).
func (c *Controller) AeroFieldMesh() *aero.AeroFieldMesh {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	fm := c.LiveAero.FieldMesh
	c.mu.RUnlock()
	return fm
}

// SetPropConditionAsync updates PropPLA and PropAltM immediately on the UI thread
// and evaluates computeLiveProp on a cancellable background worker, discarding stale
// results via generation counters (#88).
func (c *Controller) SetPropConditionAsync(pla, altM float64, onDone func(error)) uint64 {
	if c == nil || c.Store == nil {
		return 0
	}
	if math.IsNaN(pla) || math.IsInf(pla, 0) {
		pla = 1.0
	}
	if math.IsNaN(altM) || math.IsInf(altM, 0) {
		altM = 0.0
	}
	pla = math.Max(0.0, math.Min(1.5, pla))
	altM = math.Max(0.0, math.Min(25000.0, altM))

	m := c.Store.Snapshot()
	c.mu.Lock()
	c.PropPLA = pla
	c.PropAltM = altM
	refID := c.ActiveRefID
	mach := c.AeroMach
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)

	return c.startLaneWorker(AsyncLanePropulsion, func(ctx context.Context, gen uint64) {
		if ctx.Err() != nil || !c.isLatestLaneGen(AsyncLanePropulsion, gen) {
			if onDone != nil {
				onDone(context.Canceled)
			}
			return
		}
		propRes := computeLiveProp(m, refID, hwSnap, mach, altM, pla)
		if ctx.Err() != nil || !c.isLatestLaneGen(AsyncLanePropulsion, gen) {
			if onDone != nil {
				onDone(context.Canceled)
			}
			return
		}
		c.mu.Lock()
		if !c.isLatestLaneGen(AsyncLanePropulsion, gen) {
			c.mu.Unlock()
			if onDone != nil {
				onDone(context.Canceled)
			}
			return
		}
		c.LiveProp = propRes
		c.mu.Unlock()
		c.MarkDirty(DirtyLayout | DirtyCharts)
		if onDone != nil {
			onDone(nil)
		}
	})
}

// SelectSimulateSubTabAsync immediately switches the Analyze/Simulate sub-tab on the UI
// thread and lazily refreshes the tab's heavy solver off the UI thread (#88).
func (c *Controller) SelectSimulateSubTabAsync(tab int, onDone func(error)) uint64 {
	if c == nil {
		return 0
	}
	if tab < 0 || tab > 3 {
		tab = 0
	}
	c.mu.Lock()
	c.AnalyzeSubTab = tab
	switch tab {
	case 0:
		c.Mode = ModeAero
	case 1, 2:
		c.Mode = ModeStructProp
	case 3:
		c.Mode = ModeStealthRadar
	}
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)

	return c.startLaneWorker(AsyncLaneSimSubTab, func(ctx context.Context, gen uint64) {
		if ctx.Err() != nil || !c.isLatestLaneGen(AsyncLaneSimSubTab, gen) {
			if onDone != nil {
				onDone(context.Canceled)
			}
			return
		}
		c.RefreshLivePhysics(ctx)
		stale := ctx.Err() != nil || !c.isLatestLaneGen(AsyncLaneSimSubTab, gen)
		if !stale {
			c.MarkDirty(DirtyLayout | DirtySceneAero | DirtyCharts)
		}
		if onDone != nil {
			if stale {
				onDone(context.Canceled)
			} else {
				onDone(nil)
			}
		}
	})
}
