package panels

import (
	"math"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero/propulsion_drag"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

var (
	gearArrLabels = []string{"Tricycle", "Taildragger", "Quadricycle", "Skid"}
	gearArrKinds  = []gear.Arrangement{
		gear.ArrangementTricycle,
		gear.ArrangementTaildragger,
		gear.ArrangementQuadricycle,
		gear.ArrangementSkid,
	}

	intakeKindLabels = []string{"Pitot", "NACA Flush", "Chin", "Side"}
	intakeKinds      = []intake.IntakeKind{
		intake.PitotIntake,
		intake.NACAFlushIntake,
		intake.ChinIntake,
		intake.SideMountedIntake,
	}

	sductDiffLabels = []string{"Linear", "Stratford", "Gerlach"}
	sductDiffKinds  = []intake.DiffusionScheduleKind{
		intake.DiffusionLinear,
		intake.DiffusionCubicStratford,
		intake.DiffusionGerlach,
	}

	nozzleKindLabels = []string{"Convergent", "Conv-Div"}
	nozzleKinds      = []intake.NozzleKind{
		intake.ConvergentNozzle,
		intake.ConvergentDivergentNozzle,
	}

	coolingKindLabels = []string{"Liquid Rad", "Air Piston", "Off"}
)

// GearIntakeEvalSnapshot holds a thread-safe snapshot of evaluated #171 landing
// gear kinematics/stowage/ground-handling, #172 intake/S-duct/nozzle lofts, and
// #173 propulsion installation drag breakdowns.
type GearIntakeEvalSnapshot struct {
	ModelRevision    model.RevisionID
	GearConfig       gear.GearSystemConfig
	GearDeployFrac   float64
	GearMeshPanels   int
	BayStowage       *gear.BayStowageReport
	MassShift        *gear.RetractionMassShift
	GroundHandling   *gear.GearGroundHandlingReport
	Wave6GearGround  *app.Wave6GearGroundSummary
	IntakeSpec       intake.IntakeSpec
	SDuctSpec        intake.SDuctSpec
	SDuctEnabled     bool
	NozzleSpec       intake.NozzleSpec
	EvaluatedIntake  *intake.EvaluatedIntake
	EvaluatedSDuct   *intake.EvaluatedSDuct
	EvaluatedNozzle  *intake.EvaluatedNozzle
	InstallDrag      *propulsion_drag.InstallationDragSummary
	FlightMach       float64
	MassFlowRatio    float64
	JetPressureRatio float64
	SRefM2           float64
	Busy             bool
	LastError        string
}

// GearIntakePanel provides interactive parametric controls and live readouts for
// Wave 6 Blob F4: #171 3D landing gear & ground handling, #172 air intakes,
// S-ducts & nozzles, and #173 propulsion installation drag.
type GearIntakePanel struct {
	ctrl *app.Controller

	// Stage 2 viewport invalidation hook (wired to ViewportPanel.RebuildScene).
	OnSceneDirty func()

	scrollList    widget.List
	dragTableList widget.List
	btnReset         widget.Clickable
	btnRetract       widget.Clickable
	btnSDuctTog      widget.Clickable
	togShowGear3D    widget.Clickable
	togShowIntakes3D widget.Clickable

	arrIdx     int
	arrClicks  [4]widget.Clickable
	inKindIdx  int
	inClicks   [4]widget.Clickable
	diffIdx    int
	diffClicks [3]widget.Clickable
	nozIdx     int
	nozClicks  [2]widget.Clickable
	coolIdx    int
	coolClicks [3]widget.Clickable

	slDeployFrac widget.Float
	slStrutLen   widget.Float
	slOleoStroke widget.Float
	slTireDiam   widget.Float
	slBayMargin  widget.Float

	slCaptureW  widget.Float
	slCaptureH  widget.Float
	slIntakeLen widget.Float
	slLipRadMM  widget.Float
	slSDuctLen  widget.Float
	slSDuctOffZ widget.Float
	slNozThroat widget.Float
	slNozExit   widget.Float

	slMach     widget.Float
	slMFR      widget.Float
	slNPR      widget.Float
	slHeatKW   widget.Float
	slCowlFlap widget.Float

	mu            sync.RWMutex
	gearCfg       gear.GearSystemConfig
	deployFrac    float64
	strutLenM     float64
	oleoStrokeM   float64
	tireDiamM     float64
	bayMarginMM   float64
	intakeSpec    intake.IntakeSpec
	sductSpec     intake.SDuctSpec
	sductEnabled  bool
	nozzleSpec    intake.NozzleSpec
	flightMach    float64
	massFlowRatio float64
	jetNPR        float64
	coolHeatKW    float64
	cowlFlapDeg   float64
	lastModelRev  model.RevisionID
	snap          GearIntakeEvalSnapshot

	evalGen       atomic.Uint64
	busy          atomic.Bool
	showGear3D    atomic.Bool
	showIntakes3D atomic.Bool
	initialized   bool
}

// NewGearIntakePanel constructs a ready-to-render GearIntakePanel bound to ctrl
// (ctrl may be nil for standalone headless testing).
func NewGearIntakePanel(ctrl *app.Controller) *GearIntakePanel {
	p := &GearIntakePanel{ctrl: ctrl}
	p.ensureInit()
	return p
}

// ID implements dock.Panel.
func (p *GearIntakePanel) ID() dock.PanelID { return "gear_intake" }

// Title implements dock.Panel.
func (p *GearIntakePanel) Title() string { return "Gear, Intakes & Drag" }

// SetOnSceneDirty registers the Stage 2 viewport scene-rebuild callback.
func (p *GearIntakePanel) SetOnSceneDirty(fn func()) {
	p.mu.Lock()
	p.OnSceneDirty = fn
	p.mu.Unlock()
}

// ShowLandingGear reports whether the 3D landing gear overlay (#171) is active.
func (p *GearIntakePanel) ShowLandingGear() bool {
	return p != nil && p.showGear3D.Load()
}

// SetShowLandingGear toggles the 3D landing gear overlay (#171) and notifies OnSceneDirty.
func (p *GearIntakePanel) SetShowLandingGear(on bool) {
	if p == nil {
		return
	}
	p.showGear3D.Store(on)
	p.notifySceneDirty()
}

// ShowIntakes reports whether the 3D intake/S-duct/nozzle loft overlay (#172) is active.
func (p *GearIntakePanel) ShowIntakes() bool {
	return p != nil && p.showIntakes3D.Load()
}

// SetShowIntakes toggles the 3D intake/S-duct/nozzle loft overlay (#172) and notifies OnSceneDirty.
func (p *GearIntakePanel) SetShowIntakes(on bool) {
	if p == nil {
		return
	}
	p.showIntakes3D.Store(on)
	p.notifySceneDirty()
}

func (p *GearIntakePanel) notifySceneDirty() {
	p.mu.RLock()
	fn := p.OnSceneDirty
	p.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

func (p *GearIntakePanel) ensureInit() {
	if p.initialized {
		return
	}
	p.initialized = true
	p.scrollList.Axis = layout.Vertical
	p.dragTableList.Axis = layout.Vertical
	p.mu.Lock()
	p.resetDefaultsLocked()
	p.loadPersistedFromControllerLocked()
	p.mu.Unlock()
	p.Recompute()
}

func (p *GearIntakePanel) resetDefaultsLocked() {
	p.arrIdx = 0
	p.gearCfg = gear.DefaultTricycleConfig()
	p.deployFrac = 1.0
	p.extractGearDimsLocked()

	p.inKindIdx = 0
	p.intakeSpec = intake.DefaultPitotIntake()
	p.sductEnabled = true
	p.sductSpec = intake.DefaultSDuctSpec()
	p.diffIdx = 1
	p.sductSpec.DiffusionSchedule = intake.DiffusionCubicStratford
	p.nozIdx = 0
	p.nozzleSpec = intake.DefaultConvergentNozzle()

	p.coolIdx = 0
	p.flightMach = 0.42
	p.massFlowRatio = 0.88
	p.jetNPR = 1.85
	p.coolHeatKW = 45.0
	p.cowlFlapDeg = 6.0
}

func (p *GearIntakePanel) loadPersistedFromControllerLocked() {
	if p.ctrl == nil {
		return
	}
	if storedGear := p.ctrl.Wave6LandingGearConfig(); storedGear != nil && len(storedGear.Assemblies) > 0 {
		p.gearCfg = cloneGearConfig(*storedGear)
		for i, k := range gearArrKinds {
			if k == p.gearCfg.Arrangement {
				p.arrIdx = i
				break
			}
		}
		p.extractGearDimsLocked()
	}
	inBundle := p.ctrl.Wave6IntakesConfig()
	if len(inBundle.Intakes) > 0 {
		p.intakeSpec = inBundle.Intakes[0]
		for i, k := range intakeKinds {
			if k == p.intakeSpec.Kind {
				p.inKindIdx = i
				break
			}
		}
	}
	if len(inBundle.SDucts) > 0 {
		p.sductSpec = inBundle.SDucts[0]
		p.sductEnabled = true
		for i, k := range sductDiffKinds {
			if k == p.sductSpec.DiffusionSchedule {
				p.diffIdx = i
				break
			}
		}
	}
	if len(inBundle.Nozzles) > 0 {
		p.nozzleSpec = inBundle.Nozzles[0]
		for i, k := range nozzleKinds {
			if k == p.nozzleSpec.Kind {
				p.nozIdx = i
				break
			}
		}
	}
}

func (p *GearIntakePanel) extractGearDimsLocked() {
	if len(p.gearCfg.Assemblies) == 0 {
		p.strutLenM, p.oleoStrokeM, p.tireDiamM, p.bayMarginMM = 0.85, 0.14, 0.42, 25.0
		return
	}
	a := p.gearCfg.Assemblies[0]
	for _, cand := range p.gearCfg.Assemblies {
		if cand.Role == gear.RoleLeftMain || cand.Role == gear.RoleRightMain {
			a = cand
			break
		}
	}
	p.strutLenM = clampPanelFloat(a.UncompressedLengthM, 0.20, 3.00)
	p.oleoStrokeM = clampPanelFloat(a.StaticStrokeM, 0.02, 0.60)
	if a.Wheel.TireDiameterM > 0.05 {
		p.tireDiamM = clampPanelFloat(a.Wheel.TireDiameterM, 0.12, 1.50)
	} else {
		p.tireDiamM = 0.42
	}
	if a.Bay != nil && a.Bay.MinWallClearanceM > 0 {
		p.bayMarginMM = clampPanelFloat(a.Bay.MinWallClearanceM*1000.0, 5.0, 120.0)
	} else {
		p.bayMarginMM = 25.0
	}
}

func (p *GearIntakePanel) applyGearDimsLocked() {
	for i := range p.gearCfg.Assemblies {
		a := &p.gearCfg.Assemblies[i]
		scale := 1.0
		if a.Role == gear.RoleTail {
			scale = 0.48
		} else if a.Role == gear.RoleNose {
			scale = 0.92
		}
		a.UncompressedLengthM = math.Max(0.12, p.strutLenM*scale)
		staticStroke := math.Min(p.oleoStrokeM*scale, 0.45*a.UncompressedLengthM)
		a.StaticStrokeM = math.Max(0.01, staticStroke)
		a.MaxStrokeM = math.Min(0.65*a.UncompressedLengthM, math.Max(a.StaticStrokeM*1.45, a.StaticStrokeM+0.02))
		if p.gearCfg.Arrangement != gear.ArrangementSkid {
			td := math.Max(0.10, p.tireDiamM*scale)
			a.Wheel.TireDiameterM = td
			a.Wheel.TireWidthM = math.Max(0.04, 0.34*td)
			a.Wheel.RimDiameterM = 0.52 * td
		}
		if a.Bay != nil {
			a.Bay.MinWallClearanceM = p.bayMarginMM * 1e-3
		}
	}
}

// Snapshot returns a race-free copy of the latest evaluated gear, intake, and drag state.
func (p *GearIntakePanel) Snapshot() GearIntakeEvalSnapshot {
	p.mu.RLock()
	out := p.snap
	p.mu.RUnlock()
	out.Busy = p.busy.Load()
	return out
}

// GearConfig returns a deep copy of the active 3D landing gear configuration for Stage 2 scene rendering.
func (p *GearIntakePanel) GearConfig() gear.GearSystemConfig {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return cloneGearConfig(p.gearCfg)
}

func cloneGearConfig(cfg gear.GearSystemConfig) gear.GearSystemConfig {
	cp := cfg
	if len(cfg.Assemblies) > 0 {
		cp.Assemblies = make([]gear.AssemblyConfig, len(cfg.Assemblies))
		for i, a := range cfg.Assemblies {
			if a.Bay != nil {
				b := *a.Bay
				a.Bay = &b
			}
			if a.Skid != nil {
				s := *a.Skid
				a.Skid = &s
			}
			if a.Wheel.WheelPant != nil {
				wp := *a.Wheel.WheelPant
				a.Wheel.WheelPant = &wp
			}
			cp.Assemblies[i] = a
		}
	}
	return cp
}

// GearDeployFrac returns the current landing gear deployment fraction in [0, 1].
func (p *GearIntakePanel) GearDeployFrac() float64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.deployFrac
}

// IntakesBundle returns the current intake, S-duct, and nozzle specs for Stage 2 scene rendering.
func (p *GearIntakePanel) IntakesBundle() app.Wave6IntakesBundle {
	p.mu.RLock()
	defer p.mu.RUnlock()
	b := app.Wave6IntakesBundle{
		Intakes: []intake.IntakeSpec{p.intakeSpec},
		Nozzles: []intake.NozzleSpec{p.nozzleSpec},
	}
	if p.sductEnabled {
		b.SDucts = []intake.SDuctSpec{p.sductSpec}
	}
	return b
}

// SetArrangement switches the landing gear topology and triggers an async recompute.
func (p *GearIntakePanel) SetArrangement(arr gear.Arrangement) {
	p.ensureInit()
	p.mu.Lock()
	switch arr {
	case gear.ArrangementTricycle:
		p.arrIdx, p.gearCfg = 0, gear.DefaultTricycleConfig()
	case gear.ArrangementTaildragger:
		p.arrIdx, p.gearCfg = 1, gear.DefaultTaildraggerConfig(false)
	case gear.ArrangementQuadricycle:
		p.arrIdx, p.gearCfg = 2, gear.DefaultQuadricycleConfig()
	case gear.ArrangementSkid:
		p.arrIdx, p.gearCfg = 3, gear.DefaultSkidConfig()
	default:
		p.mu.Unlock()
		return
	}
	p.extractGearDimsLocked()
	p.mu.Unlock()
	p.syncToControllerAndNotify()
	p.RecomputeAsync()
}

// SetGearDimensions updates strut length, static oleo stroke, tire diameter, and bay margin (mm).
func (p *GearIntakePanel) SetGearDimensions(strutLenM, oleoStrokeM, tireDiamM, bayMarginMM float64) {
	p.ensureInit()
	if !isFinitePanelVal(strutLenM) || !isFinitePanelVal(oleoStrokeM) ||
		!isFinitePanelVal(tireDiamM) || !isFinitePanelVal(bayMarginMM) {
		return
	}
	p.mu.Lock()
	p.strutLenM = clampPanelFloat(strutLenM, 0.20, 3.00)
	p.oleoStrokeM = clampPanelFloat(oleoStrokeM, 0.02, 0.60)
	p.tireDiamM = clampPanelFloat(tireDiamM, 0.12, 1.50)
	p.bayMarginMM = clampPanelFloat(bayMarginMM, 5.0, 120.0)
	p.applyGearDimsLocked()
	p.mu.Unlock()
	p.syncToControllerAndNotify()
	p.RecomputeAsync()
}

// SetGearDeployFrac sets landing gear deployment in [0, 1] (0=retracted, 1=deployed).
func (p *GearIntakePanel) SetGearDeployFrac(deployFrac float64) {
	p.ensureInit()
	if !isFinitePanelVal(deployFrac) {
		return
	}
	p.mu.Lock()
	p.deployFrac = clampPanelFloat(deployFrac, 0.0, 1.0)
	p.mu.Unlock()
	p.notifySceneDirty()
	p.RecomputeAsync()
}

// SetIntakeKind selects Pitot, NACA Flush, Chin, or Side-Mounted intake defaults.
func (p *GearIntakePanel) SetIntakeKind(kind intake.IntakeKind) {
	p.ensureInit()
	p.mu.Lock()
	switch kind {
	case intake.PitotIntake:
		p.inKindIdx, p.intakeSpec = 0, intake.DefaultPitotIntake()
	case intake.NACAFlushIntake:
		p.inKindIdx, p.intakeSpec = 1, intake.DefaultNACAFlushIntake()
	case intake.ChinIntake:
		p.inKindIdx, p.intakeSpec = 2, intake.DefaultChinIntake()
	case intake.SideMountedIntake:
		p.inKindIdx, p.intakeSpec = 3, intake.DefaultSideMountedIntake()
	default:
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.syncToControllerAndNotify()
	p.RecomputeAsync()
}

// SetNozzleKind selects Convergent or Convergent-Divergent exhaust nozzle defaults.
func (p *GearIntakePanel) SetNozzleKind(kind intake.NozzleKind) {
	p.ensureInit()
	p.mu.Lock()
	switch kind {
	case intake.ConvergentNozzle:
		p.nozIdx, p.nozzleSpec = 0, intake.DefaultConvergentNozzle()
	case intake.ConvergentDivergentNozzle:
		p.nozIdx, p.nozzleSpec = 1, intake.DefaultConvergentDivergentNozzle()
	default:
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.syncToControllerAndNotify()
	p.RecomputeAsync()
}

// SetFlightCondition updates Mach, intake mass-flow ratio, and nozzle pressure ratio.
func (p *GearIntakePanel) SetFlightCondition(mach, mfr, npr float64) {
	p.ensureInit()
	if !isFinitePanelVal(mach) || !isFinitePanelVal(mfr) || !isFinitePanelVal(npr) {
		return
	}
	p.mu.Lock()
	p.flightMach = clampPanelFloat(mach, 0.06, 2.20)
	p.massFlowRatio = clampPanelFloat(mfr, 0.40, 1.05)
	p.jetNPR = clampPanelFloat(npr, 1.05, 6.50)
	p.mu.Unlock()
	p.RecomputeAsync()
}

func (p *GearIntakePanel) syncToControllerAndNotify() {
	if p.ctrl != nil {
		cfg := p.GearConfig()
		p.ctrl.SetWave6LandingGearConfig(&cfg)
		p.ctrl.SetWave6IntakesConfig(p.IntakesBundle())
		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	}
	p.notifySceneDirty()
}

// RecomputeAsync runs full gear, intake/S-duct/nozzle, and installation drag
// evaluation off the Gio UI thread with generation coalescing.
func (p *GearIntakePanel) RecomputeAsync() {
	gen := p.evalGen.Add(1)
	p.busy.Store(true)
	go func() {
		snap := p.computeSnapshot()
		if p.evalGen.Load() == gen {
			p.mu.Lock()
			p.snap = snap
			p.mu.Unlock()
			p.busy.Store(false)
			if p.ctrl != nil {
				p.ctrl.MarkDirty(app.DirtyLayout)
			}
		}
	}()
}

// Recompute synchronously evaluates all F4 solvers and updates the cached snapshot.
func (p *GearIntakePanel) Recompute() GearIntakeEvalSnapshot {
	gen := p.evalGen.Add(1)
	snap := p.computeSnapshot()
	if p.evalGen.Load() == gen {
		p.mu.Lock()
		p.snap = snap
		p.mu.Unlock()
		p.busy.Store(false)
	}
	return snap
}

func (p *GearIntakePanel) computeSnapshot() GearIntakeEvalSnapshot {
	p.mu.RLock()
	cfg := cloneGearConfig(p.gearCfg)
	deploy := p.deployFrac
	inSpec := p.intakeSpec
	sdSpec := p.sductSpec
	sdOn := p.sductEnabled
	nozSpec := p.nozzleSpec
	mach := p.flightMach
	mfr := p.massFlowRatio
	npr := p.jetNPR
	coolIdx := p.coolIdx
	heatKW := p.coolHeatKW
	cowlFlap := p.cowlFlapDeg
	p.mu.RUnlock()

	var (
		w6Gear *app.Wave6GearGroundSummary
		rev    model.RevisionID
	)
	sRef := 12.0
	airMassKg := 946.0
	airCG := math3d.Vec3{X: 3.6, Y: 0, Z: 0.05}
	propArc := gear.PropellerArcSpec{
		HubCAD:            math3d.Vec3{X: 1.7, Y: 0, Z: 0.10},
		RadiusM:           0.85,
		MinPropClearanceM: 0.18,
	}
	if p.ctrl != nil {
		m, hw := p.ctrl.ModelAndHardwareSnapshot()
		w6Gear = p.ctrl.Wave6Snapshot().GearGround
		if m != nil {
			rev = m.Revision
			if m.Ref.SRef > 0.05 {
				sRef = m.Ref.SRef
			}
			rollup := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
				OML:          mass.OMLMassOptions{IncludeDefaultAutoShell: true},
				FuelFraction: 1.0,
			})
			if rollup.SAWE.TotalMassKg > 0.5 {
				airMassKg = rollup.SAWE.TotalMassKg
				airCG = rollup.SAWE.CGCAD
			}
			if len(m.Propulsion) > 0 {
				ps := m.Propulsion[0]
				if ps.PropDiamM > 0.08 {
					propArc.HubCAD = ps.ThrustPointCAD
					propArc.RadiusM = 0.5 * ps.PropDiamM
				}
				if heatKW <= 0 && ps.MaxThrustN > 0 {
					heatKW = math.Max(15.0, 0.0025*ps.MaxThrustN)
				}
			}
		}
	}

	var errs []string
	var meshPanels int
	if gm, err := gear.BuildGearMesh(cfg, deploy); err == nil && gm != nil {
		meshPanels = len(gm.Faces)
	} else if err != nil {
		errs = append(errs, err.Error())
	}

	stowRep, err := gear.EvaluateBayStowage(cfg)
	if err != nil {
		errs = append(errs, err.Error())
	}

	baseI := math3d.Mat3{
		math.Max(15.0, 0.8*airMassKg), 0, 0,
		0, math.Max(20.0, 1.2*airMassKg), 0,
		0, 0, math.Max(25.0, 1.5*airMassKg),
	}
	massShift, err := gear.ComputeRetractionMassShift(cfg, airMassKg, airCG, baseI)
	if err != nil {
		errs = append(errs, err.Error())
	}

	ghRep, err := gear.EvaluateGearGroundHandling(cfg, gear.AirframeGroundState{
		AirframeDryMassKg:    airMassKg,
		AirframeCGCAD:        airCG,
		CoupleGearMassIntoCG: true,
		TailStrikePointCAD:   math3d.Vec3{X: airCG.X + 4.0, Y: 0, Z: airCG.Z - 0.25},
		HasTailStrikePoint:   true,
	}, propArc)
	if err != nil {
		errs = append(errs, err.Error())
	}

	evIn, err := intake.EvaluateIntake(inSpec)
	if err != nil {
		errs = append(errs, err.Error())
	}

	var evSD *intake.EvaluatedSDuct
	var sdPtr *intake.SDuctSpec
	if sdOn {
		sdPtr = &sdSpec
		evSD, err = intake.SDuctLoft(sdSpec)
		if err != nil {
			errs = append(errs, err.Error())
		}
	}

	evNoz, err := intake.EvaluateNozzle(nozSpec)
	if err != nil {
		errs = append(errs, err.Error())
	}

	var coolIn *propulsion_drag.CoolingDragInput
	if coolIdx == 0 || coolIdx == 1 {
		kind, kLoss := propulsion_drag.CoolingLiquidRadiator, 6.0
		if coolIdx == 1 {
			kind, kLoss = propulsion_drag.CoolingAirCooledPiston, 12.5
		}
		coolIn = &propulsion_drag.CoolingDragInput{
			Kind:             kind,
			Mach:             mach,
			SRefM2:           sRef,
			CoreAreaM2:       math.Max(0.03, 0.007*sRef),
			CoreLossCoeffK:   kLoss,
			CowlFlapAngleDeg: cowlFlap,
			HeatRejectedW:    heatKW * 1000.0,
		}
	}

	instDrag, err := propulsion_drag.EvaluateInstallationDrag(propulsion_drag.InstallationDragInput{
		Mach:             mach,
		SRefM2:           sRef,
		Gear:             &cfg,
		GearDeployFrac:   deploy,
		Intake:           &inSpec,
		SDuct:            sdPtr,
		MassFlowRatio:    mfr,
		Nozzle:           &nozSpec,
		JetPressureRatio: npr,
		Cooling:          coolIn,
	})
	if err != nil {
		errs = append(errs, err.Error())
	}

	return GearIntakeEvalSnapshot{
		ModelRevision:    rev,
		GearConfig:       cfg,
		GearDeployFrac:   deploy,
		GearMeshPanels:   meshPanels,
		BayStowage:       stowRep,
		MassShift:        massShift,
		GroundHandling:   ghRep,
		Wave6GearGround:  w6Gear,
		IntakeSpec:       inSpec,
		SDuctSpec:        sdSpec,
		SDuctEnabled:     sdOn,
		NozzleSpec:       nozSpec,
		EvaluatedIntake:  evIn,
		EvaluatedSDuct:   evSD,
		EvaluatedNozzle:  evNoz,
		InstallDrag:      instDrag,
		FlightMach:       mach,
		MassFlowRatio:    mfr,
		JetPressureRatio: npr,
		SRefM2:           sRef,
		LastError:        strings.Join(errs, "; "),
	}
}

func isFinitePanelVal(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
