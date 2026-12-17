package panels

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
)

// Wave56SceneHooks exposes optional Stage 2 seam callbacks so sibling Wave 8
// panels (W8-2 Karman fairing & L3 Cp, W8-4 Revision Diff 3D Ghost, W8-5
// Gear/Intake/Tanks/Envelopes, W8-6 FOV cones) connect cleanly into ViewportPanel's
// 3D Vulkan scene composition without editing shared Stage 2 files in Stage 1.
type Wave56SceneHooks struct {
	KarmanFairingMesh func() *scene.MeshBuffer
	KarmanPanelMesh   func() *coremesh.PanelMesh
	L3CpOverlay       func(primary *scene.MeshBuffer) *scene.AeroOverlay
	L3CpUpdatedAt     func() int64
	DiffGhostMesh     func() *scene.MeshBuffer
	DiffGhostModel    func() *model.AircraftModel
	ShowControlMesh   func() bool
	ShowKinematics    func() bool
	ShowFOVCones      func() bool
	ShowLandingGear   func() bool
	ShowIntakes       func() bool
	ShowWingboxTanks  func() bool
	ShowEnvelopes     func() bool
	ShowKarmanFairing func() bool
	ShowL3CpOverlay   func() bool
	ShowDiffGhost     func() bool
}

type ctrlWave56State struct {
	rev     atomic.Uint64
	active  atomic.Bool
	mu      sync.RWMutex
	toggles scene.Wave56OverlayToggles
}

var ctrlWave56Store sync.Map // map[*app.Controller]*ctrlWave56State

func getCtrlWave56State(c *app.Controller) *ctrlWave56State {
	if c == nil {
		return nil
	}
	if v, ok := ctrlWave56Store.Load(c); ok {
		return v.(*ctrlWave56State)
	}
	st := &ctrlWave56State{}
	actual, _ := ctrlWave56Store.LoadOrStore(c, st)
	return actual.(*ctrlWave56State)
}

// NotifyViewportWave56Dirty bumps the controller's Wave 5-6 overlay revision
// and triggers RebuildScene() + DirtyScene invalidation. Wave 6 panels and
// Stage 2 OnSceneDirty callbacks call this whenever phase/geometry edits occur.
func NotifyViewportWave56Dirty(c *app.Controller) {
	if c == nil {
		return
	}
	if st := getCtrlWave56State(c); st != nil {
		st.rev.Add(1)
	}
	c.RebuildScene()
	c.MarkDirty(app.DirtySceneGeom | app.DirtySceneAero)
}

// Wave56DirtyRevision returns the current monotonic Wave 5-6 dirty counter for c.
func Wave56DirtyRevision(c *app.Controller) uint64 {
	if st := getCtrlWave56State(c); st != nil {
		return st.rev.Load()
	}
	return 0
}

// SetControllerWave56Toggles updates controller-scoped Wave 5-6 overlay toggles
// and triggers RebuildScene() so the 3D viewport refreshes immediately.
func SetControllerWave56Toggles(c *app.Controller, toggles scene.Wave56OverlayToggles) {
	if c == nil {
		return
	}
	st := getCtrlWave56State(c)
	st.mu.Lock()
	changed := st.toggles != toggles
	st.toggles = toggles
	st.active.Store(toggles.AnyActive())
	st.mu.Unlock()
	if changed {
		NotifyViewportWave56Dirty(c)
	}
}

// ControllerWave56Toggles returns the current controller-scoped Wave 5-6 toggles.
func ControllerWave56Toggles(c *app.Controller) scene.Wave56OverlayToggles {
	st := getCtrlWave56State(c)
	if st == nil {
		return scene.Wave56OverlayToggles{}
	}
	st.mu.RLock()
	out := st.toggles
	st.mu.RUnlock()
	return out
}

type wave56OverlayCacheKey struct {
	baseScene    *scene.Scene
	sceneVersion uint64
	ctrlRev      uint64
	panelRev     uint64
	w5UpdatedNs  int64
	l3UpdatedNs  int64
	toggles      scene.Wave56OverlayToggles
}

const (
	w56FlagPanelToggles uint32 = 1 << iota
	w56FlagHasHooks
	w56FlagHadOverlay
	w56FlagHasL3Cp
)

func (h *Wave56SceneHooks) hasAnyToggleHook() bool {
	return h.ShowControlMesh != nil || h.ShowKinematics != nil || h.ShowFOVCones != nil ||
		h.ShowLandingGear != nil || h.ShowIntakes != nil || h.ShowWingboxTanks != nil ||
		h.ShowEnvelopes != nil || h.ShowKarmanFairing != nil || h.ShowL3CpOverlay != nil ||
		h.ShowDiffGhost != nil
}

type viewportWave56State struct {
	fastFlags     atomic.Uint32
	ctrlState     atomic.Pointer[ctrlWave56State]
	mu            sync.RWMutex
	toggles       scene.Wave56OverlayToggles
	hooks         Wave56SceneHooks
	hasToggleHook bool
	rev           uint64
	cacheValid    bool
	cacheKey      wave56OverlayCacheKey
	cachedScene   *scene.Scene
	hadOverlay    bool
	hasL3Cp       bool
	summaryKey    scene.Wave56OverlayToggles
	summaryStr    string
}

func (st *viewportWave56State) syncFastFlagsLocked() {
	var flags uint32
	if st.toggles.AnyActive() {
		flags |= w56FlagPanelToggles
	}
	if st.hasToggleHook {
		flags |= w56FlagHasHooks
	}
	if st.hadOverlay || st.hasL3Cp {
		flags |= w56FlagHadOverlay
	}
	if st.hasL3Cp {
		flags |= w56FlagHasL3Cp
	}
	st.fastFlags.Store(flags)
}

func getViewportWave56State(p *ViewportPanel) *viewportWave56State {
	if p == nil {
		return nil
	}
	return &p.wave56
}

func (p *ViewportPanel) getCtrlWave56() *ctrlWave56State {
	if p == nil || p.ctrl == nil {
		return nil
	}
	if cst := p.wave56.ctrlState.Load(); cst != nil {
		return cst
	}
	cst := getCtrlWave56State(p.ctrl)
	p.wave56.ctrlState.Store(cst)
	return cst
}

// Wave56Toggles returns the viewport's current Wave 5-6 overlay toggle flags.
func (p *ViewportPanel) Wave56Toggles() scene.Wave56OverlayToggles {
	st := getViewportWave56State(p)
	if st == nil {
		return scene.Wave56OverlayToggles{}
	}
	st.mu.RLock()
	t := st.toggles
	st.mu.RUnlock()
	return t
}

// SetWave56Toggles sets the viewport's Wave 5-6 overlay toggle flags,
// invalidates the render cache, and triggers RebuildScene() when changed.
func (p *ViewportPanel) SetWave56Toggles(toggles scene.Wave56OverlayToggles) {
	st := getViewportWave56State(p)
	if st == nil {
		return
	}
	st.mu.Lock()
	changed := st.toggles != toggles
	st.toggles = toggles
	if changed {
		st.rev++
		st.cacheValid = false
		st.syncFastFlagsLocked()
	}
	st.mu.Unlock()
	if changed {
		p.NotifyWave56SceneDirty()
	}
}

// RegisterWave56Hooks installs Stage 2 seam callbacks on the ViewportPanel and
// invalidates the Wave 5-6 overlay cache.
func (p *ViewportPanel) RegisterWave56Hooks(hooks Wave56SceneHooks) {
	st := getViewportWave56State(p)
	if st == nil {
		return
	}
	st.mu.Lock()
	st.hooks = hooks
	st.hasToggleHook = hooks.hasAnyToggleHook()
	st.rev++
	st.cacheValid = false
	st.syncFastFlagsLocked()
	st.mu.Unlock()
	p.invalidateWave56RenderCache()
}

// NotifyWave56SceneDirty invalidates cached Wave 5-6 Vulkan buffers and
// triggers Controller.RebuildScene() so edits from Wave 5-6 panels reflect
// immediately in the 3D viewport.
func (p *ViewportPanel) NotifyWave56SceneDirty() {
	if p == nil {
		return
	}
	if st := getViewportWave56State(p); st != nil {
		st.mu.Lock()
		st.rev++
		st.cacheValid = false
		st.mu.Unlock()
	}
	p.invalidateWave56RenderCache()
	if p.ctrl != nil {
		NotifyViewportWave56Dirty(p.ctrl)
	}
}

func (p *ViewportPanel) invalidateWave56RenderCache() {
	if p == nil {
		return
	}
	p.renderMu.Lock()
	p.cacheValid = false
	p.renderMu.Unlock()
}

func (p *ViewportPanel) effectiveWave56Toggles(w5ShowWake bool) (scene.Wave56OverlayToggles, Wave56SceneHooks, uint64) {
	st := getViewportWave56State(p)
	var t scene.Wave56OverlayToggles
	var hooks Wave56SceneHooks
	var rev uint64
	if st != nil {
		st.mu.RLock()
		t = st.toggles
		hooks = st.hooks
		rev = st.rev
		st.mu.RUnlock()
	}
	ct := ControllerWave56Toggles(p.ctrl)
	t = mergeWave56Toggles(t, ct)
	if w5ShowWake {
		t.ShowWakeStreamlines = true
	}
	if hooks.ShowControlMesh != nil && hooks.ShowControlMesh() {
		t.ShowControlMesh = true
	}
	if hooks.ShowKinematics != nil && hooks.ShowKinematics() {
		t.ShowKinematics = true
	}
	if hooks.ShowFOVCones != nil && hooks.ShowFOVCones() {
		t.ShowFOVCones = true
	}
	if hooks.ShowLandingGear != nil && hooks.ShowLandingGear() {
		t.ShowLandingGear = true
	}
	if hooks.ShowIntakes != nil && hooks.ShowIntakes() {
		t.ShowIntakes = true
	}
	if hooks.ShowWingboxTanks != nil && hooks.ShowWingboxTanks() {
		t.ShowWingboxTanks = true
	}
	if hooks.ShowEnvelopes != nil && hooks.ShowEnvelopes() {
		t.ShowEnvelopes = true
	}
	if hooks.ShowKarmanFairing != nil && hooks.ShowKarmanFairing() {
		t.ShowKarmanFairing = true
	}
	if hooks.ShowL3CpOverlay != nil && hooks.ShowL3CpOverlay() {
		t.ShowL3CpOverlay = true
	}
	if hooks.ShowDiffGhost != nil && hooks.ShowDiffGhost() {
		t.ShowDiffGhost = true
	}
	return t, hooks, rev
}

func mergeWave56Toggles(a, b scene.Wave56OverlayToggles) scene.Wave56OverlayToggles {
	return scene.Wave56OverlayToggles{
		ShowWakeStreamlines: a.ShowWakeStreamlines || b.ShowWakeStreamlines,
		ShowControlMesh:     a.ShowControlMesh || b.ShowControlMesh,
		ShowKinematics:      a.ShowKinematics || b.ShowKinematics,
		ShowLandingGear:     a.ShowLandingGear || b.ShowLandingGear,
		ShowIntakes:         a.ShowIntakes || b.ShowIntakes,
		ShowWingboxTanks:    a.ShowWingboxTanks || b.ShowWingboxTanks,
		ShowFOVCones:        a.ShowFOVCones || b.ShowFOVCones,
		ShowEnvelopes:       a.ShowEnvelopes || b.ShowEnvelopes,
		ShowKarmanFairing:   a.ShowKarmanFairing || b.ShowKarmanFairing,
		ShowL3CpOverlay:     a.ShowL3CpOverlay || b.ShowL3CpOverlay,
		ShowDiffGhost:       a.ShowDiffGhost || b.ShowDiffGhost,
	}
}

// applyWave56SceneOverlays composes active Wave 5-6 Vulkan geometry/overlay
// buffers onto base with a cached fast-path that performs zero allocations on
// idle frames. Returns the composed scene and whether overlay state changed
// since the previous frame.
func (p *ViewportPanel) applyWave56SceneOverlays(base *scene.Scene) (*scene.Scene, bool) {
	if p == nil || p.ctrl == nil || base == nil {
		return base, false
	}
	st := &p.wave56
	cst := p.getCtrlWave56()

	// O(1) lock-free fast path when no panel/controller/hook overlays are active
	// and no prior overlay needs cleanup.
	if st.fastFlags.Load() == 0 && (cst == nil || !cst.active.Load()) {
		if !p.ctrl.Wave5Snapshot().ShowWakeStreamlines {
			return base, false
		}
	}

	w5 := p.ctrl.Wave5Snapshot()
	var ctrlRev uint64
	var ct scene.Wave56OverlayToggles
	if cst != nil {
		ctrlRev = cst.rev.Load()
		if cst.active.Load() {
			cst.mu.RLock()
			ct = cst.toggles
			cst.mu.RUnlock()
		}
	}

	st.mu.RLock()
	toggles := mergeWave56Toggles(st.toggles, ct)
	if w5.ShowWakeStreamlines {
		toggles.ShowWakeStreamlines = true
	}
	if st.hasToggleHook {
		h := &st.hooks
		if h.ShowControlMesh != nil && h.ShowControlMesh() {
			toggles.ShowControlMesh = true
		}
		if h.ShowKinematics != nil && h.ShowKinematics() {
			toggles.ShowKinematics = true
		}
		if h.ShowFOVCones != nil && h.ShowFOVCones() {
			toggles.ShowFOVCones = true
		}
		if h.ShowLandingGear != nil && h.ShowLandingGear() {
			toggles.ShowLandingGear = true
		}
		if h.ShowIntakes != nil && h.ShowIntakes() {
			toggles.ShowIntakes = true
		}
		if h.ShowWingboxTanks != nil && h.ShowWingboxTanks() {
			toggles.ShowWingboxTanks = true
		}
		if h.ShowEnvelopes != nil && h.ShowEnvelopes() {
			toggles.ShowEnvelopes = true
		}
		if h.ShowKarmanFairing != nil && h.ShowKarmanFairing() {
			toggles.ShowKarmanFairing = true
		}
		if h.ShowL3CpOverlay != nil && h.ShowL3CpOverlay() {
			toggles.ShowL3CpOverlay = true
		}
		if h.ShowDiffGhost != nil && h.ShowDiffGhost() {
			toggles.ShowDiffGhost = true
		}
	}

	if !toggles.AnyActive() {
		hadAny := st.hadOverlay || st.hasL3Cp
		st.mu.RUnlock()
		if !hadAny {
			return base, false
		}
		st.mu.Lock()
		changed := st.hadOverlay || st.hasL3Cp
		st.hadOverlay = false
		st.hasL3Cp = false
		st.cacheValid = false
		st.cachedScene = nil
		st.syncFastFlagsLocked()
		st.mu.Unlock()
		return base, changed
	}

	var l3UpdatedNs int64
	if toggles.ShowL3CpOverlay && st.hooks.L3CpUpdatedAt != nil {
		l3UpdatedNs = st.hooks.L3CpUpdatedAt()
	}

	key := wave56OverlayCacheKey{
		baseScene:    base,
		sceneVersion: p.ctrl.SceneVersion(),
		ctrlRev:      ctrlRev,
		panelRev:     st.rev,
		w5UpdatedNs:  w5.UpdatedAt.UnixNano(),
		l3UpdatedNs:  l3UpdatedNs,
		toggles:      toggles,
	}

	if st.cacheValid && st.cacheKey == key && st.cachedScene != nil {
		cached := st.cachedScene
		st.mu.RUnlock()
		return cached, false
	}
	hooks := st.hooks
	st.mu.RUnlock()

	in := p.collectWave56OverlayInput(base, toggles, hooks, w5)
	ov := scene.BuildWave56SceneOverlays(in)
	composed := scene.ApplyWave56Overlays(base, ov)

	st.mu.Lock()
	st.cacheKey = key
	st.cachedScene = composed
	st.cacheValid = true
	st.hadOverlay = !ov.IsEmpty()
	st.hasL3Cp = toggles.ShowL3CpOverlay && ov.Aero != nil
	st.syncFastFlagsLocked()
	st.mu.Unlock()

	return composed, true
}

// hasActiveWave56L3Cp reports whether the currently composed viewport scene
// carries an active L3 surface Cp contour overlay (#124), with zero allocations.
func (p *ViewportPanel) hasActiveWave56L3Cp() bool {
	if p == nil {
		return false
	}
	return p.wave56.fastFlags.Load()&w56FlagHasL3Cp != 0
}

func (p *ViewportPanel) collectWave56OverlayInput(
	base *scene.Scene,
	toggles scene.Wave56OverlayToggles,
	hooks Wave56SceneHooks,
	w5 app.Wave5StateSnapshot,
) scene.Wave56OverlayInput {
	in := scene.Wave56OverlayInput{
		Toggles: toggles,
	}
	if toggles.ShowControlMesh || toggles.ShowWingboxTanks {
		if p.ctrl.Store != nil {
			in.Aircraft = p.ctrl.Store.Snapshot()
		}
	}
	if toggles.ShowWakeStreamlines && w5.CoupledAero != nil {
		wb := w5.CoupledAero.WakeBuffers
		in.WakeBuffers = &wb
		in.VortexSheet = w5.CoupledAero.VortexSheet
	}

	needW6Snap := toggles.ShowKinematics || toggles.ShowLandingGear
	var w6 app.Wave6StateSnapshot
	if needW6Snap {
		w6 = p.ctrl.Wave6Snapshot()
	}

	if toggles.ShowControlMesh {
		hl := p.ctrl.Wave6HighLiftConfig()
		in.HighLiftDevices = hl.Devices
	}
	if toggles.ShowKinematics {
		kinCfg := p.ctrl.Wave6KinematicsConfig()
		in.TiltPropulsors = kinCfg.Propulsors
		if w6.PhaseCoupled != nil {
			mech := w6.PhaseCoupled.Mechanism
			in.Mechanism = &mech
			tw := w6.PhaseCoupled.TiltWrench
			if tw.ThrustUnitCAD.Norm() > 1e-6 {
				in.TiltWrench = &tw
			}
		}
	}
	if toggles.ShowLandingGear {
		if cfg := p.ctrl.Wave6LandingGearConfig(); cfg != nil {
			in.GearConfig = cfg
		} else if w6.GearGround != nil {
			cfg := w6.GearGround.GearConfig
			in.GearConfig = &cfg
		}
		if w6.PhaseCoupled != nil {
			in.GearDeployFrac = w6.PhaseCoupled.GearDeployFrac
			in.GearDeploySet = true
		}
	}
	if toggles.ShowIntakes {
		ic := p.ctrl.Wave6IntakesConfig()
		in.Intakes = ic.Intakes
		in.SDucts = ic.SDucts
		in.Nozzles = ic.Nozzles
	}
	if toggles.ShowWingboxTanks {
		tc := p.ctrl.Wave6TanksConfig()
		in.WingboxTanks = tc.Wingbox
		in.FuselageTanks = tc.Fuselage
	}
	if toggles.ShowFOVCones {
		fc := p.ctrl.Wave6FOVConfig()
		in.CockpitFOV = fc.Cockpit
		in.SensorFOVs = fc.Sensors
	}
	if toggles.ShowEnvelopes {
		in.Envelopes = p.ctrl.ReferenceEnvelopesSnapshot()
	}
	if toggles.ShowKarmanFairing {
		if hooks.KarmanFairingMesh != nil {
			in.KarmanFairingMesh = hooks.KarmanFairingMesh()
		}
		if hooks.KarmanPanelMesh != nil {
			in.KarmanPanelMesh = hooks.KarmanPanelMesh()
		}
	}
	if toggles.ShowL3CpOverlay && hooks.L3CpOverlay != nil {
		in.L3CpOverlay = hooks.L3CpOverlay(base.Primary)
	}
	if toggles.ShowDiffGhost {
		if hooks.DiffGhostMesh != nil {
			in.DiffGhostMesh = hooks.DiffGhostMesh()
		}
		if hooks.DiffGhostModel != nil {
			in.DiffGhostModel = hooks.DiffGhostModel()
		}
	}
	return in
}

// activeWave56OverlaySummary builds a concise monochrome label of active Wave 5-6
// overlays for viewport_overlays_part3.go. Returns "" when no overlay is active.
func (p *ViewportPanel) activeWave56OverlaySummary() string {
	if p == nil || p.ctrl == nil {
		return ""
	}
	st := &p.wave56
	cst := p.getCtrlWave56()
	if st.fastFlags.Load() == 0 && (cst == nil || !cst.active.Load()) {
		if !p.ctrl.Wave5Snapshot().ShowWakeStreamlines {
			return ""
		}
	}
	w5 := p.ctrl.Wave5Snapshot()
	t, _, _ := p.effectiveWave56Toggles(w5.ShowWakeStreamlines)
	if !t.AnyActive() {
		return ""
	}
	st.mu.RLock()
	if st.summaryKey == t && st.summaryStr != "" {
		s := st.summaryStr
		st.mu.RUnlock()
		return s
	}
	st.mu.RUnlock()

	tags := make([]string, 0, 8)
	if t.ShowWakeStreamlines {
		tags = append(tags, "WAKE")
	}
	if t.ShowControlMesh {
		tags = append(tags, "CTRL")
	}
	if t.ShowKinematics {
		tags = append(tags, "KIN")
	}
	if t.ShowLandingGear {
		tags = append(tags, "GEAR")
	}
	if t.ShowIntakes {
		tags = append(tags, "INTAKE")
	}
	if t.ShowWingboxTanks {
		tags = append(tags, "TANKS")
	}
	if t.ShowFOVCones {
		tags = append(tags, "FOV")
	}
	if t.ShowEnvelopes {
		tags = append(tags, "ENV")
	}
	if t.ShowKarmanFairing {
		tags = append(tags, "FAIRING")
	}
	if t.ShowL3CpOverlay {
		tags = append(tags, "L3 Cp")
	}
	if t.ShowDiffGhost {
		tags = append(tags, "GHOST")
	}
	s := "3D OVERLAYS · " + strings.Join(tags, " · ")
	st.mu.Lock()
	st.summaryKey = t
	st.summaryStr = s
	st.mu.Unlock()
	return s
}
