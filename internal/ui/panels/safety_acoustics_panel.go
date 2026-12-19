package panels

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/aero/acoustics"
	"github.com/NullPunktsystems/Aperture/pkg/aero/groundeffect"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/flight/oei"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// SafetyAcousticsTab identifies the active sub-tab inside SafetyAcousticsPanel.
const (
	SafetyTabGroundEffect = 0
	SafetyTabOEIVMC       = 1
	SafetyTabFOV          = 2
	SafetyTabAcoustics    = 3
	SafetyTabHQ1797A      = 4
)

var (
	safetyTabLabels      = []string{"IGE/OGE", "OEI V_MC", "FOV", "Acoustics", "HQ 1797A"}
	oeiFailureModeLabels = []string{"Feathered", "Windmilling", "Stopped Rotor"}
	oeiBankModeLabels    = []string{"5 deg Into Live", "Zero Sideslip", "Wings Level"}
	fovShapeLabels       = []string{"Rectangular", "Circular"}
)

// SafetyAcousticsParams holds the user-editable interactive parameters across
// all 4 F6 safety, visibility, and acoustics solvers (#178-#181).
type SafetyAcousticsParams struct {
	// #178 Mirror-VLM Ground Effect
	HeightAGLM float64
	AlphaDeg   float64
	Mach       float64

	// #179 One-Engine-Inoperative & V_MC
	FailedEngineIdx int
	FailureMode     oei.InopMode
	BankMode        oei.BankMode
	MaxRudderDeg    float64

	// #180 Cockpit & Sensor/Gimbal FOV
	ShowFOVCones bool
	Cockpit      fov.CockpitConfig
	Sensor       fov.SensorFOVConfig

	// #181 Propeller & Rotor Acoustics
	ObserverDistM  float64
	RotorRPM       float64
	NumBlades      int
	FlightSpeedMPS float64

	// MIL-STD-1797A / CS-23 Flying Qualities
	HQClass flight.HQAircraftClass
	HQPhase flight.HQFlightPhase
}

// SafetyAcousticsSnapshot provides a race-free view of the active F6 solver
// results and status metadata.
type SafetyAcousticsSnapshot struct {
	ModelRevision     model.RevisionID
	Busy              bool
	LastError         string
	UpdatedAt         time.Time
	EngineIDs         []string
	SyntheticTwinNote string
	OccluderCount     int
	PropDiskCount     int
	PropDiamM         float64

	GroundEffect *groundeffect.Comparison
	HeightSweep  []groundeffect.Comparison
	OEIVMC       *oei.VMCResult
	OEICritical  *oei.CriticalEngineReport
	CockpitVis   *fov.CockpitVisibilityResult
	SensorFOV    *fov.FOVOcclusionResult
	Observer     *acoustics.ObserverResult
	NoiseGrid    *acoustics.NoiseContourGrid
	HQReport     *flight.HQReport
	LiveOEIDeriv oei.LateralDerivatives
}

// SafetyAcousticsPanel provides the dedicated Wave 6 Blob F6 workbench panel
// binding live aircraft geometry and propulsion into:
//   - #178 Mirror-VLM Ground Effect (IGE vs. OGE)
//   - #179 Multi-Engine OEI & V_MC Equilibrium
//   - #180 Cockpit SAE AS580B & 3D Sensor/Gimbal FOV Occlusion
//   - #181 Propeller & Rotor Aeroacoustics (dBA & Flyover Contours)
type SafetyAcousticsPanel struct {
	ctrl *app.Controller

	// Stage 2 scene-invalidation hook invoked when FOV visibility or pose changes.
	OnSceneDirty func()

	mu            sync.RWMutex
	activeTab     int
	params        SafetyAcousticsParams
	snap          SafetyAcousticsSnapshot
	lastModelRev  model.RevisionID
	seededFromW6  bool
	reqSeq        uint64
	cancelCurrent context.CancelFunc
	inFlight      int
	idleCh        chan struct{}

	// Retained Gio widget state (UI thread only).
	scrollList    widget.List
	tabClicks     [5]widget.Clickable
	btnRefresh    widget.Clickable
	btnReset      widget.Clickable
	hqClassClicks [4]widget.Clickable
	hqPhaseClicks [3]widget.Clickable

	// #178 IGE/OGE controls & charts
	slHeightAGL widget.Float
	slAlphaDeg  widget.Float
	slMach      widget.Float
	igeCLChart  charts.State
	igeCDChart  charts.State

	// #179 OEI controls
	enumFailedEng  components.PropEnumState
	enumFailMode   components.PropEnumState
	enumBankMode   components.PropEnumState
	slMaxRudderDeg widget.Float

	// #180 FOV controls
	togShowFOV       widget.Clickable
	enumFOVShape     components.PropEnumState
	slEyeX           widget.Float
	slEyeZ           widget.Float
	slApproachAlpha  widget.Float
	slGlidepathDeg   widget.Float
	slSensorX        widget.Float
	slSensorZ        widget.Float
	slSensorPan      widget.Float
	slSensorTilt     widget.Float
	slSensorHFOV     widget.Float
	slSensorVFOV     widget.Float

	// #181 Acoustics controls & charts
	slObsDistM     widget.Float
	slRotorRPM     widget.Float
	slNumBlades    widget.Float
	slFlightSpeed  widget.Float
	acoustSpecCh   charts.State
	acoustContCh   charts.State
}

// NewSafetyAcousticsPanel constructs a ready-to-use SafetyAcousticsPanel bound
// to ctrl (ctrl may be nil for standalone headless tests).
func NewSafetyAcousticsPanel(ctrl *app.Controller) *SafetyAcousticsPanel {
	p := &SafetyAcousticsPanel{
		ctrl: ctrl,
	}
	p.scrollList.Axis = layout.Vertical
	p.resetDefaultsLocked(p.snapshotModel())
	p.seedFromControllerSnapshot()
	return p
}

// ID implements dock.Panel.
func (p *SafetyAcousticsPanel) ID() dock.PanelID { return "safety_acoustics" }

// Title implements dock.Panel.
func (p *SafetyAcousticsPanel) Title() string { return "Safety, FOV & Acoustics" }

// ActiveTab returns the currently selected tab index [0..3].
func (p *SafetyAcousticsPanel) ActiveTab() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.activeTab
}

// SetActiveTab selects one of SafetyTabGroundEffect..SafetyTabHQ1797A.
func (p *SafetyAcousticsPanel) SetActiveTab(tab int) {
	if tab < SafetyTabGroundEffect || tab > SafetyTabHQ1797A {
		return
	}
	p.mu.Lock()
	p.activeTab = tab
	p.mu.Unlock()
}

// Params returns a thread-safe copy of the current interactive solver inputs.
func (p *SafetyAcousticsPanel) Params() SafetyAcousticsParams {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.params
}

// Snapshot returns a thread-safe copy of the latest solver outputs.
func (p *SafetyAcousticsPanel) Snapshot() SafetyAcousticsSnapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := p.snap
	if len(p.snap.EngineIDs) > 0 {
		out.EngineIDs = append([]string(nil), p.snap.EngineIDs...)
	}
	if len(p.snap.HeightSweep) > 0 {
		out.HeightSweep = append([]groundeffect.Comparison(nil), p.snap.HeightSweep...)
	}
	return out
}

// ShowFOVCones reports whether 3D FOV cones are enabled for viewport overlay (Stage 2 hook).
func (p *SafetyAcousticsPanel) ShowFOVCones() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.params.ShowFOVCones
}

// SetShowFOVCones toggles 3D FOV cone overlay visibility and notifies OnSceneDirty.
func (p *SafetyAcousticsPanel) SetShowFOVCones(show bool) {
	p.mu.Lock()
	changed := p.params.ShowFOVCones != show
	p.params.ShowFOVCones = show
	cb := p.OnSceneDirty
	p.mu.Unlock()
	if changed && cb != nil {
		cb()
	}
}

// FOVOverlayState exposes the active 3D FOV overlay toggle, cockpit/sensor configs,
// and latest occlusion frustum mesh for Stage 2 viewport scene wiring.
func (p *SafetyAcousticsPanel) FOVOverlayState() (bool, fov.CockpitConfig, fov.SensorFOVConfig, *fov.FOVOcclusionResult) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.params.ShowFOVCones, p.params.Cockpit, p.params.Sensor, p.snap.SensorFOV
}

// SetGroundEffectParams updates #178 Mirror-VLM inputs and schedules an async solve.
func (p *SafetyAcousticsPanel) SetGroundEffectParams(heightAGLM, alphaDeg, mach float64) {
	if !isFiniteF64(heightAGLM) || !isFiniteF64(alphaDeg) || !isFiniteF64(mach) {
		return
	}
	p.mu.Lock()
	p.params.HeightAGLM = clampPanelFloat(heightAGLM, 0.5, 40.0)
	p.params.AlphaDeg = clampPanelFloat(alphaDeg, -4.0, 18.0)
	p.params.Mach = clampPanelFloat(mach, 0.05, 0.75)
	p.mu.Unlock()
	p.TriggerRecomputeAsync()
}

// SetOEIParams updates #179 OEI V_MC inputs and schedules an async solve.
func (p *SafetyAcousticsPanel) SetOEIParams(failedIdx int, failMode oei.InopMode, bankMode oei.BankMode, maxRudderDeg float64) {
	if !isFiniteF64(maxRudderDeg) {
		return
	}
	p.mu.Lock()
	if failedIdx < 0 {
		failedIdx = 0
	}
	p.params.FailedEngineIdx = failedIdx
	p.params.FailureMode = failMode
	p.params.BankMode = bankMode
	p.params.MaxRudderDeg = clampPanelFloat(maxRudderDeg, 12.0, 38.0)
	p.mu.Unlock()
	p.TriggerRecomputeAsync()
}

// SetFOVParams updates #180 cockpit and sensor FOV inputs, persists into Wave6FOVConfig,
// triggers scene invalidation, and schedules an async raycast solve.
func (p *SafetyAcousticsPanel) SetFOVParams(cockpit fov.CockpitConfig, sensor fov.SensorFOVConfig) {
	p.mu.Lock()
	p.params.Cockpit = cockpit
	p.params.Sensor = sensor
	cb := p.OnSceneDirty
	p.mu.Unlock()
	p.persistFOVBundle(cockpit, sensor)
	if cb != nil {
		cb()
	}
	p.TriggerRecomputeAsync()
}

// SetAcousticsParams updates #181 observer/rotor inputs and schedules an async solve.
func (p *SafetyAcousticsPanel) SetAcousticsParams(obsDistM, rpm float64, numBlades int, flightSpeedMPS float64) {
	if !isFiniteF64(obsDistM) || !isFiniteF64(rpm) || !isFiniteF64(flightSpeedMPS) {
		return
	}
	if numBlades < 2 {
		numBlades = 2
	}
	if numBlades > 6 {
		numBlades = 6
	}
	p.mu.Lock()
	p.params.ObserverDistM = clampPanelFloat(obsDistM, 20.0, 500.0)
	p.params.RotorRPM = clampPanelFloat(rpm, 600.0, 9000.0)
	p.params.NumBlades = numBlades
	p.params.FlightSpeedMPS = clampPanelFloat(flightSpeedMPS, 0.0, 120.0)
	p.mu.Unlock()
	p.TriggerRecomputeAsync()
}

func (p *SafetyAcousticsPanel) snapshotModel() *model.AircraftModel {
	if p.ctrl == nil || p.ctrl.Store == nil {
		return nil
	}
	return p.ctrl.Store.Snapshot()
}

func (p *SafetyAcousticsPanel) resetDefaultsLocked(m *model.AircraftModel) {
	bRef := 11.0
	if m != nil && m.Ref.BRef > 0.2 {
		bRef = m.Ref.BRef
	}
	propDiam, propBlades := derivePropSpecFromModel(m, bRef)
	tipSpeed := 190.0
	defaultRPM := clampPanelFloat((tipSpeed*60.0)/(math.Pi*propDiam), 900.0, 8500.0)

	cockpit := fov.CockpitConfig{
		DesignEyePointCAD: math3d.Vec3{X: 1.65, Y: 0, Z: 0.85},
		ApproachAlphaDeg:  6.0,
		GlidepathDeg:      3.0,
		AzimuthStepDeg:    15.0,
	}
	sensor := fov.SensorFOVConfig{
		ID:               "chin_eo_gimbal",
		OriginCAD:        math3d.Vec3{X: 1.10, Y: 0, Z: -0.82},
		Shape:            fov.FOVRectangular,
		PanDeg:           0.0,
		TiltDeg:          -20.0,
		HFOVDeg:          60.0,
		VFOVDeg:          45.0,
		MaxRangeM:        120.0,
		AzimuthSamples:   20,
		ElevationSamples: 14,
	}
	if p.ctrl != nil {
		if saved := p.ctrl.Wave6FOVConfig(); saved.Cockpit != nil || len(saved.Sensors) > 0 {
			if saved.Cockpit != nil {
				cockpit = *saved.Cockpit
			}
			if len(saved.Sensors) > 0 {
				sensor = saved.Sensors[0]
			}
		}
	}

	p.params = SafetyAcousticsParams{
		HeightAGLM:      math.Max(1.6, 0.18*bRef),
		AlphaDeg:        6.0,
		Mach:            0.16,
		FailedEngineIdx: 0,
		FailureMode:     oei.InopWindmilling,
		BankMode:        oei.BankMaxTowardLive,
		MaxRudderDeg:    26.0,
		ShowFOVCones:    false,
		Cockpit:         cockpit,
		Sensor:          sensor,
		ObserverDistM:   120.0,
		RotorRPM:        defaultRPM,
		NumBlades:       propBlades,
		FlightSpeedMPS:  58.0,
		HQClass:         flight.ClassI,
		HQPhase:         flight.PhaseCatB,
	}
}

func (p *SafetyAcousticsPanel) seedFromControllerSnapshot() {
	if p.ctrl == nil {
		return
	}
	w6 := p.ctrl.Wave6Snapshot()
	if w6.SafetyAcoustics == nil {
		return
	}
	sa := w6.SafetyAcoustics
	p.mu.Lock()
	p.seededFromW6 = true
	p.snap.GroundEffect = sa.GroundEffect
	p.snap.HeightSweep = append([]groundeffect.Comparison(nil), sa.HeightSweep...)
	p.snap.OEIVMC = sa.OEIVMC
	p.snap.OEICritical = sa.OEICritical
	p.snap.CockpitVis = sa.CockpitVis
	p.snap.SensorFOV = sa.SensorFOV
	p.snap.Observer = sa.Observer
	p.snap.NoiseGrid = sa.NoiseGrid
	p.snap.UpdatedAt = w6.UpdatedAt
	p.mu.Unlock()
}

func (p *SafetyAcousticsPanel) persistFOVBundle(ck fov.CockpitConfig, sn fov.SensorFOVConfig) {
	if p.ctrl == nil {
		return
	}
	ckCopy := ck
	p.ctrl.SetWave6FOVConfig(app.Wave6FOVBundle{
		Cockpit: &ckCopy,
		Sensors: []fov.SensorFOVConfig{sn},
	})
}

// TriggerRecomputeAsync launches an off-UI-thread evaluation of all 4 F6 solvers,
// cancelling any older in-flight solve so rapid slider drags stay non-blocking.
func (p *SafetyAcousticsPanel) TriggerRecomputeAsync() {
	p.mu.Lock()
	if p.cancelCurrent != nil {
		p.cancelCurrent()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.reqSeq++
	seq := p.reqSeq
	p.cancelCurrent = cancel
	p.inFlight++
	if p.idleCh == nil {
		p.idleCh = make(chan struct{})
	}
	p.snap.Busy = true
	params := p.params
	p.mu.Unlock()

	go func() {
		defer cancel()
		snap := p.evaluateAll(ctx, params)

		p.mu.Lock()
		if seq == p.reqSeq && ctx.Err() == nil {
			p.snap = snap
			p.lastModelRev = snap.ModelRevision
		}
		p.inFlight--
		if p.inFlight <= 0 {
			p.inFlight = 0
			p.snap.Busy = false
			if p.idleCh != nil {
				close(p.idleCh)
				p.idleCh = nil
			}
		}
		p.mu.Unlock()

		if p.ctrl != nil {
			p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCharts)
		}
	}()
}

// RecomputeSync runs all 4 F6 solvers synchronously and commits the result.
// Intended for deterministic unit testing and explicit blocking evaluation.
func (p *SafetyAcousticsPanel) RecomputeSync(ctx context.Context) SafetyAcousticsSnapshot {
	if ctx == nil {
		ctx = context.Background()
	}
	p.mu.RLock()
	params := p.params
	p.mu.RUnlock()

	snap := p.evaluateAll(ctx, params)

	p.mu.Lock()
	p.reqSeq++
	p.snap = snap
	p.lastModelRev = snap.ModelRevision
	p.mu.Unlock()
	return snap
}

// WaitIdle blocks until all in-flight async solves complete or timeout elapses.
func (p *SafetyAcousticsPanel) WaitIdle(timeout time.Duration) bool {
	p.mu.RLock()
	ch := p.idleCh
	busy := p.inFlight > 0
	p.mu.RUnlock()
	if !busy || ch == nil {
		return true
	}
	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (p *SafetyAcousticsPanel) evaluateAll(ctx context.Context, params SafetyAcousticsParams) SafetyAcousticsSnapshot {
	var (
		m  *model.AircraftModel
		hw *hardware.HardwareLayout
	)
	if p.ctrl != nil {
		m, hw = p.ctrl.ModelAndHardwareSnapshot()
	}

	var rev model.RevisionID
	if m != nil {
		rev = m.Revision
	}

	massKg, sRef, bRef := deriveAircraftScalars(m, hw)
	propDiam, _ := derivePropSpecFromModel(m, bRef)

	out := SafetyAcousticsSnapshot{
		ModelRevision: rev,
		UpdatedAt:     time.Now(),
		PropDiamM:     propDiam,
	}
	var errs []string

	// 1. Mirror-VLM Ground Effect (#178) & live VLM derivatives
	vlm, vlmErr := buildSafetyVLMMesh(m)
	if vlmErr == nil && vlm != nil {
		alphaRad := params.AlphaDeg * math.Pi / 180.0
		hSafe := safeGroundHeightForVLM(vlm, alphaRad, params.HeightAGLM)
		cfg := groundeffect.Config{
			HeightAGL: hSafe,
			Alpha:     alphaRad,
			Mach:      clampPanelFloat(params.Mach, 0.05, 0.75),
		}
		if comp, cErr := groundeffect.CompareIGE(ctx, vlm, cfg); cErr == nil {
			out.GroundEffect = comp
		} else if ctx.Err() == nil {
			errs = append(errs, "IGE: "+cErr.Error())
		}
		ratios := []float64{0.15, 0.25, 0.40, 0.75, 1.50, 4.00}
		heights := make([]float64, 0, len(ratios))
		for _, r := range ratios {
			heights = append(heights, safeGroundHeightForVLM(vlm, alphaRad, r*bRef))
		}
		if sw, sErr := groundeffect.SweepHeight(ctx, vlm, cfg, heights); sErr == nil {
			out.HeightSweep = sw
		}
	} else if vlmErr != nil {
		errs = append(errs, "VLM: "+vlmErr.Error())
	}

	// 2. One-Engine-Inoperative V_MC (#179) bound to live m.Propulsion & live VLM derivatives
	liveDerivs, vlmSol := deriveLiveVLMLateralDerivs(ctx, m, vlm, p.ctrl, clampPanelFloat(params.Mach, 0.05, 0.75))
	out.LiveOEIDeriv = liveDerivs
	engines, synthNote := buildOEIEnginesFromModel(m, massKg, bRef, propDiam)
	out.SyntheticTwinNote = synthNote
	out.EngineIDs = make([]string, len(engines))
	for i, eng := range engines {
		out.EngineIDs[i] = eng.ID
	}
	failIdx := params.FailedEngineIdx
	if failIdx < 0 || failIdx >= len(engines) {
		failIdx = 0
	}
	oeiCfg := oei.Config{
		MassKg:            massKg,
		SRefM2:            sRef,
		BRefM:             bRef,
		AirDensityKgM3:    1.225,
		Engines:           engines,
		FailedEngineIndex: failIdx,
		FailureMode:       params.FailureMode,
		Derivs:            liveDerivs,
		Polar:             oei.PolarParams{CD0: 0.032, OswaldE: 0.80, CLMax: 1.65},
		MaxRudderRad:      clampPanelFloat(params.MaxRudderDeg, 12.0, 38.0) * math.Pi / 180.0,
		MaxAileronRad:     24.0 * math.Pi / 180.0,
		BankMode:          params.BankMode,
		MaxBankRad:        5.0 * math.Pi / 180.0,
	}
	out.HQReport = evaluateLiveHQReport(m, vlmSol, massKg, sRef, bRef, params)
	if params.BankMode == oei.BankFixed {
		oeiCfg.FixedBankRad = 0.0
	}
	if vmcRes, vErr := oei.SolveVMC(oeiCfg); vErr == nil {
		out.OEIVMC = vmcRes
	} else {
		errs = append(errs, "OEI: "+vErr.Error())
	}
	if critRep, cErr := oei.AnalyzeCriticalEngine(oeiCfg); cErr == nil {
		out.OEICritical = critRep
	}

	// 3. Cockpit & 3D Sensor/Gimbal FOV Occlusion (#180)
	occluders, propDisks := buildFOVOccludersFromModel(p.ctrl, m)
	out.OccluderCount = len(occluders)
	out.PropDiskCount = len(propDisks)
	ckCfg := params.Cockpit
	if ckCfg.AzimuthStepDeg <= 0 {
		ckCfg.AzimuthStepDeg = 15.0
	}
	if ckVis, cErr := fov.EvaluateCockpitVisibility(ckCfg, occluders, propDisks); cErr == nil {
		out.CockpitVis = ckVis
	} else {
		errs = append(errs, "Cockpit FOV: "+cErr.Error())
	}
	snCfg := params.Sensor
	if snCfg.AzimuthSamples <= 0 {
		snCfg.AzimuthSamples = 20
	}
	if snCfg.ElevationSamples <= 0 {
		snCfg.ElevationSamples = 14
	}
	if snCfg.MaxRangeM <= 0 {
		snCfg.MaxRangeM = 120.0
	}
	if snRes, sErr := fov.ComputeFOVOcclusion(snCfg, occluders, propDisks); sErr == nil {
		out.SensorFOV = snRes
	} else {
		errs = append(errs, "Sensor FOV: "+sErr.Error())
	}

	// 4. Propeller & Rotor Acoustics (#181) bound to active prop/rotor
	rotorCfg := buildRotorConfigFromModel(m, params, massKg, propDiam)
	distM := clampPanelFloat(params.ObserverDistM, 20.0, 500.0)
	obsPos := math3d.Vec3{
		X: rotorCfg.HubCAD.X,
		Y: rotorCfg.HubCAD.Y + 0.35*distM,
		Z: rotorCfg.HubCAD.Z - 0.94*distM,
	}
	if obsRes, oErr := acoustics.EvaluateObserver(rotorCfg, obsPos, 3.0); oErr == nil {
		out.Observer = obsRes
	} else {
		errs = append(errs, "Acoustics: "+oErr.Error())
	}
	if gridRes, gErr := acoustics.ComputeNoiseContourGrid(acoustics.ContourGridConfig{
		Rotor:              rotorCfg,
		FlyoverAltitudeM:   distM,
		XMinM:              -2.5 * distM,
		XMaxM:              2.5 * distM,
		YMinM:              -2.5 * distM,
		YMaxM:              2.5 * distM,
		NX:                 11,
		NY:                 11,
		GroundReflectionDB: 3.0,
		ThresholdsDBA:      []float64{55.0, 65.0, 75.0},
	}); gErr == nil {
		out.NoiseGrid = gridRes
	}

	if len(errs) > 0 {
		out.LastError = strings.Join(errs, " | ")
	}
	return out
}

// Layout renders the Safety, FOV & Acoustics panel. Never blocks the Gio UI thread.
func (p *SafetyAcousticsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	// Detect model revision changes or first-frame lazy evaluation off the UI thread.
	if cur := p.snapshotModel(); cur != nil {
		p.mu.RLock()
		needRun := cur.Revision != p.lastModelRev && p.inFlight == 0
		p.mu.RUnlock()
		if needRun {
			p.TriggerRecomputeAsync()
		}
	} else {
		p.mu.RLock()
		needInit := p.snap.UpdatedAt.IsZero() && p.inFlight == 0
		p.mu.RUnlock()
		if needInit {
			p.TriggerRecomputeAsync()
		}
	}

	snap := p.Snapshot()
	params := p.Params()
	tab := p.ActiveTab()

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutHeader(gtx, th, snap)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(
					gtx, th,
					safetyTabLabels,
					tab,
					p.tabClicks[:],
					components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(26)},
					func(idx int) {
						p.SetActiveTab(idx)
					},
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			var rows []layout.Widget
			switch tab {
			case SafetyTabGroundEffect:
				rows = p.buildGroundEffectRows(th, params, snap)
			case SafetyTabOEIVMC:
				rows = p.buildOEIRows(th, params, snap)
			case SafetyTabFOV:
				rows = p.buildFOVRows(th, params, snap)
			case SafetyTabAcoustics:
				rows = p.buildAcousticsRows(th, params, snap)
			default:
				rows = p.buildHQRows(th, params, snap)
			}
			p.scrollList.Axis = layout.Vertical
			return panelScrollList(gtx, th, &p.scrollList, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
	)
}

func (p *SafetyAcousticsPanel) layoutHeader(gtx layout.Context, th *theme.Theme, snap SafetyAcousticsSnapshot) layout.Dimensions {
	badgeTxt := "READY"
	badgeTone := components.ToneNominal
	if snap.Busy {
		badgeTxt = "SOLVING..."
		badgeTone = components.ToneAccent
	} else if snap.LastError != "" {
		badgeTxt = "WARN"
		badgeTone = components.ToneCaution
	}

	return components.DockHeader(gtx, th, "Safety, FOV & Acoustics", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Badge(gtx, th, badgeTxt, badgeTone)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.btnRefresh, "Solve", components.ButtonSecondary, components.ButtonCompact, snap.Busy, func() {
						p.TriggerRecomputeAsync()
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.btnReset, "Reset", components.ButtonSecondary, components.ButtonCompact, false, func() {
						p.mu.Lock()
						p.resetDefaultsLocked(p.snapshotModel())
						cb := p.OnSceneDirty
						p.mu.Unlock()
						if cb != nil {
							cb()
						}
						p.TriggerRecomputeAsync()
					})
				})
			}),
		)
	})
}

func (p *SafetyAcousticsPanel) buildGroundEffectRows(
	th *theme.Theme,
	params SafetyAcousticsParams,
	snap SafetyAcousticsSnapshot,
) []layout.Widget {
	components.SetSliderNorm(&p.slHeightAGL, params.HeightAGLM, 0.5, 40.0)
	components.SetSliderNorm(&p.slAlphaDeg, params.AlphaDeg, -4.0, 18.0)
	components.SetSliderNorm(&p.slMach, params.Mach, 0.05, 0.75)

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		var kpis []components.KPI
		if snap.GroundEffect != nil && snap.GroundEffect.IGE != nil && snap.GroundEffect.OGE != nil {
			g := snap.GroundEffect
			clTone := components.ToneNominal
			if g.DeltaCL < 0 {
				clTone = components.ToneCaution
			}
			kpis = []components.KPI{
				{Label: "CL_IGE / OGE", Value: fmt.Sprintf("%.3f (%.2fx)", g.IGE.CL, g.CLRatio), Tone: clTone},
				{Label: "CDi Factor", Value: fmt.Sprintf("%.2fx (%+.4f)", g.CDiRatio, g.DeltaCDi), Tone: components.ToneNominal},
				{Label: "Delta Cm", Value: fmt.Sprintf("%+.4f", g.DeltaCm), Tone: components.ToneNeutral},
			}
		} else {
			kpis = []components.KPI{
				{Label: "CL_IGE / OGE", Value: "--", Tone: components.ToneNeutral},
				{Label: "CDi Factor", Value: "--", Tone: components.ToneNeutral},
				{Label: "Delta Cm", Value: "--", Tone: components.ToneNeutral},
			}
		}
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 3, kpis)
		})
	})

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.UnitSliderRow(gtx, th, "Height AGL", components.QuantityAltitude, 1, &p.slHeightAGL, params.HeightAGLM, 0.5, 40.0)
			if ev.Changed || ev.DragEnd {
				p.SetGroundEffectParams(ev.Value, params.AlphaDeg, params.Mach)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Angle of Attack", fmt.Sprintf("%.1f deg", params.AlphaDeg), &p.slAlphaDeg, params.AlphaDeg, -4.0, 18.0)
			if ev.Changed || ev.DragEnd {
				p.SetGroundEffectParams(params.HeightAGLM, ev.Value, params.Mach)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Subsonic Mach", fmt.Sprintf("M %.2f", params.Mach), &p.slMach, params.Mach, 0.05, 0.75)
			if ev.Changed || ev.DragEnd {
				p.SetGroundEffectParams(params.HeightAGLM, params.AlphaDeg, ev.Value)
			}
			return dims
		},
	)

	if snap.GroundEffect != nil && snap.GroundEffect.IGE != nil {
		g := snap.GroundEffect
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			summary := fmt.Sprintf("h/b = %.2f | Min Ground Clearance = %.2f m | CL_OGE = %.3f | CDi_OGE = %.4f",
				g.HeightOverSpan, g.IGE.MinGroundClearanceM, g.OGE.CL, g.OGE.CDi)
			return layoutSafetyInfoLine(gtx, th, summary)
		})
	}

	clSpec, cdSpec := buildIGEComparisonCharts(snap.HeightSweep)
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return layoutSafetyChartCard(gtx, th, &p.igeCLChart, clSpec, 190)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layoutSafetyChartCard(gtx, th, &p.igeCDChart, cdSpec, 190)
		},
	)
	return rows
}

func (p *SafetyAcousticsPanel) buildOEIRows(
	th *theme.Theme,
	params SafetyAcousticsParams,
	snap SafetyAcousticsSnapshot,
) []layout.Widget {
	components.SetSliderNorm(&p.slMaxRudderDeg, params.MaxRudderDeg, 12.0, 38.0)

	engineOpts := snap.EngineIDs
	if len(engineOpts) == 0 {
		engineOpts = []string{"eng_left", "eng_right"}
	}
	selIdx := params.FailedEngineIdx
	if selIdx < 0 || selIdx >= len(engineOpts) {
		selIdx = 0
	}
	failModeIdx := int(params.FailureMode)
	if failModeIdx < 0 || failModeIdx >= len(oeiFailureModeLabels) {
		failModeIdx = 1
	}
	bankModeIdx := int(params.BankMode)
	if bankModeIdx < 0 || bankModeIdx >= len(oeiBankModeLabels) {
		bankModeIdx = 0
	}

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		var kpis []components.KPI
		if snap.OEIVMC != nil {
			v := snap.OEIVMC
			eq := v.EquilibriumAtVMC
			vmcTone := components.ToneNominal
			if v.VMCOverVS1 > 1.20 {
				vmcTone = components.ToneCaution
			}
			climbTone := components.ToneNominal
			if !eq.MeetsSecondSegment {
				climbTone = components.ToneCritical
			}
			kpis = []components.KPI{
				{Label: "V_MC (EAS)", Value: fmt.Sprintf("%.1f kt (%.2fx VS1)", v.VMCKnotsEAS, v.VMCOverVS1), Tone: vmcTone},
				{Label: "Rudder / Beta", Value: fmt.Sprintf("%.1f deg / %.1f deg", eq.RudderRad*180.0/math.Pi, eq.SideslipBetaRad*180.0/math.Pi), Tone: components.ToneNeutral},
				{Label: "OEI Climb Grad", Value: fmt.Sprintf("%.2f%%", eq.ClimbGradientOEI*100.0), Tone: climbTone},
			}
		} else {
			kpis = []components.KPI{
				{Label: "V_MC (EAS)", Value: "--", Tone: components.ToneNeutral},
				{Label: "Rudder / Beta", Value: "--", Tone: components.ToneNeutral},
				{Label: "OEI Climb Grad", Value: "--", Tone: components.ToneNeutral},
			}
		}
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 3, kpis)
		})
	})

	if snap.SyntheticTwinNote != "" {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layoutSafetyInfoLine(gtx, th, snap.SyntheticTwinNote)
		})
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowEnum(gtx, th, &p.enumFailedEng, "Failed Engine", engineOpts[selIdx], engineOpts, false, func(sel string) {
				for i, id := range engineOpts {
					if id == sel {
						p.SetOEIParams(i, params.FailureMode, params.BankMode, params.MaxRudderDeg)
						return
					}
				}
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowEnum(gtx, th, &p.enumFailMode, "Inop Prop State", oeiFailureModeLabels[failModeIdx], oeiFailureModeLabels, false, func(sel string) {
				for i, lbl := range oeiFailureModeLabels {
					if lbl == sel {
						p.SetOEIParams(params.FailedEngineIdx, oei.InopMode(i), params.BankMode, params.MaxRudderDeg)
						return
					}
				}
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowEnum(gtx, th, &p.enumBankMode, "Bank Rule", oeiBankModeLabels[bankModeIdx], oeiBankModeLabels, false, func(sel string) {
				for i, lbl := range oeiBankModeLabels {
					if lbl == sel {
						p.SetOEIParams(params.FailedEngineIdx, params.FailureMode, oei.BankMode(i), params.MaxRudderDeg)
						return
					}
				}
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Rudder Travel", fmt.Sprintf("%.1f deg", params.MaxRudderDeg), &p.slMaxRudderDeg, params.MaxRudderDeg, 12.0, 38.0)
			if ev.Changed || ev.DragEnd {
				p.SetOEIParams(params.FailedEngineIdx, params.FailureMode, params.BankMode, ev.Value)
			}
			return dims
		},
	)

	if snap.OEIVMC != nil {
		v := snap.OEIVMC
		eq := v.EquilibriumAtVMC
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			critID := v.FailedEngineID
			if snap.OEICritical != nil && snap.OEICritical.CriticalEngineID != "" {
				critID = snap.OEICritical.CriticalEngineID
			}
			segStatus := "PASS"
			if !eq.MeetsSecondSegment {
				segStatus = "FAIL"
			}
			line := fmt.Sprintf("Limiting: %s (%.0f%% sat) | Bank %.1f deg | Critical Eng: %s | 2nd-Seg FAR/CS: %s",
				v.LimitingControl, eq.RudderSaturationFrac*100.0, eq.BankAngleRad*180.0/math.Pi, critID, segStatus)
			return layoutSafetyInfoLine(gtx, th, line)
		})
	}
	return rows
}
