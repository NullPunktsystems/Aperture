package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/acoustics"
	"github.com/NullPunktsystems/Aperture/pkg/aero/groundeffect"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/propulsion_drag"
	bpcomp "github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightexport "github.com/NullPunktsystems/Aperture/pkg/flight/export"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight/oei"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/geom/controlmesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/prop/ducted"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	asyncTaskW6PhaseCoupled = "wave6_phase_coupled_systems"
	asyncTaskW6HighLift     = "wave6_highlift_clearance"
	asyncTaskW6GearIntake   = "wave6_gear_ground_intake"
	asyncTaskW6TanksCLT     = "wave6_tanks_composites"
	asyncTaskW6SafetyAcoust = "wave6_ige_oei_fov_acoustics"
)

// Wave6PhaseCoupledSummary captures the end-to-end coupling from an F3 flight
// phase schedule + dynamic control mixer into F1 high-lift/spoilers/clearance,
// F2 3D kinematics/tilt/ducted thrust, F4 gear retraction/drag, F6 Mirror-VLM
// ground effect, and Wave 5 M1 60 Hz 6-DOF simulation.
type Wave6PhaseCoupledSummary struct {
	Phase            flightfcs.PhaseSchedule
	MixerOut         flightfcs.MixerOutput
	HighLift         highlift.ConfigResult
	Spoiler          highlift.SpoilerResult
	Spoileron        highlift.SpoileronMixResult
	Clearance        controlmesh.ClearanceReport
	Mechanism        geomkin.MechanismState
	TiltWrench       geomkin.PropulsorWrench
	Ducted           ducted.DuctedFanResult
	Coaxial          ducted.CoaxialResult
	GearDeployFrac   float64
	GearMassShift    *gear.RetractionMassShift
	InstallDrag      *propulsion_drag.InstallationDragSummary
	GroundEffect     *groundeffect.Comparison
	CoupledCL0       float64
	CoupledCD0       float64
	CoupledCm0       float64
	CoupledMassKg    float64
	CoupledCGCAD     math3d.Vec3
	CoupledInertia   math3d.Mat3
	Sim6DOFConfig    sim6dof.Config
	Sim6DOFTelemetry sim6dof.TelemetrySnapshot
}

// Wave6GearGroundSummary bundles F4 3D landing gear mesh/stowage, propulsion
// installation drag, and #135 layout.EvaluateGroundHandling coupled with F5 fuel CG.
type Wave6GearGroundSummary struct {
	FuelFraction   float64
	GearConfig     gear.GearSystemConfig
	MeshPanelCount int
	BayStowage     *gear.BayStowageReport
	GroundHandling *gear.GearGroundHandlingReport
	InstallDrag    *propulsion_drag.InstallationDragSummary
}

// Wave6CompositesTanksSummary bundles F5 CLT laminate sizing, #77 OML areal-mass
// rollup sync, #110 volumetric slosh fuel-burn CG migration, and TDP ply-book data.
type Wave6CompositesTanksSummary struct {
	Laminate       composites.Laminate
	CLT            composites.CLTProperties
	Strength       composites.StrengthAnalysis
	Buckling       composites.SandwichStabilityResult
	SyncedMassOpts mass.OMLMassOptions
	MassRollup     mass.UnifiedMassRollup
	BurnCurve      tanks.BurnCurveResult
	TankCount      int
	PlyBook        bpcomp.PlyBook
	CutTable       composites.CutPatternTable
}

// Wave6PlyBookExport holds serialized ASME Y14.5 / ISO 128 composite TDP ply-book bytes.
type Wave6PlyBookExport struct {
	PlyBook   bpcomp.PlyBook            `json:"ply_book"`
	CutTable  composites.CutPatternTable `json:"cut_table"`
	JSONBytes []byte                    `json:"-"`
}

// Wave6SafetyAcousticsSummary bundles F6 Mirror-VLM ground effect, FAR 23/CS-25
// OEI V_MC, SAE AS580B cockpit/sensor 3D FOV raycast occlusion, and rotor acoustics.
type Wave6SafetyAcousticsSummary struct {
	GroundEffect *groundeffect.Comparison
	HeightSweep  []groundeffect.Comparison
	OEIVMC       *oei.VMCResult
	OEICritical  *oei.CriticalEngineReport
	CockpitVis   *fov.CockpitVisibilityResult
	SensorFOV    *fov.FOVOcclusionResult
	Observer     *acoustics.ObserverResult
	NoiseGrid    *acoustics.NoiseContourGrid
}

// Wave6StateSnapshot provides a race-free view of all Wave 6 subsystem outputs.
type Wave6StateSnapshot struct {
	ActivePhaseID   flightfcs.PhaseID
	BlendProgress   float64
	PhaseCoupled    *Wave6PhaseCoupledSummary
	GearGround      *Wave6GearGroundSummary
	CompositesTanks *Wave6CompositesTanksSummary
	PlyBookExport   *Wave6PlyBookExport
	SafetyAcoustics *Wave6SafetyAcousticsSummary
	LastAutopilot   map[string][]byte
	LastError       string
	UpdatedAt       time.Time
}

type wave6AppState struct {
	mu          sync.RWMutex
	phases      *flightfcs.PhaseBook
	mixer       flightfcs.MixerConfig
	laminates   map[string]composites.Laminate
	highLift    Wave6HighLiftBundle
	kinematics  Wave6KinematicsBundle
	landingGear *gear.GearSystemConfig
	intakes     Wave6IntakesBundle
	tanks       Wave6TanksBundle
	fov         Wave6FOVBundle
	snap        Wave6StateSnapshot
}

var wave6AppStore sync.Map // map[*Controller]*wave6AppState

func (c *Controller) wave6State() *wave6AppState {
	if v, ok := wave6AppStore.Load(c); ok {
		return v.(*wave6AppState)
	}
	pb := flightfcs.DefaultPhaseBook()
	core := &composites.SandwichCoreLayer{MaterialID: "CORE_NOMEX_HRH10_48", ThicknessMM: 6.0}
	wingLam := composites.NewQuasiIsotropicLaminate("lam_main_wing_skin", "CFK_IM7_8552_UD", core)
	fusLam := composites.NewQuasiIsotropicLaminate("lam_fuselage_skin", "CFK_T700_UD", nil)
	st := &wave6AppState{
		phases: pb,
		mixer:  flightfcs.DefaultMixerConfig(),
		laminates: map[string]composites.Laminate{
			"main_wing":     wingLam,
			"wing":          wingLam,
			"fuselage_main": fusLam,
			"fuselage":      fusLam,
		},
		snap: Wave6StateSnapshot{
			ActivePhaseID: flightfcs.PhaseCruise,
			BlendProgress: 1.0,
			LastAutopilot: make(map[string][]byte),
		},
	}
	actual, _ := wave6AppStore.LoadOrStore(c, st)
	return actual.(*wave6AppState)
}

// Wave6Snapshot returns a thread-safe snapshot of all Wave 6 subsystem outputs.
func (c *Controller) Wave6Snapshot() Wave6StateSnapshot {
	if c == nil {
		return Wave6StateSnapshot{}
	}
	st := c.wave6State()
	st.mu.RLock()
	out := st.snap
	if st.snap.LastAutopilot != nil {
		cpMap := make(map[string][]byte, len(st.snap.LastAutopilot))
		for k, v := range st.snap.LastAutopilot {
			cpMap[k] = append([]byte(nil), v...)
		}
		out.LastAutopilot = cpMap
	}
	st.mu.RUnlock()
	return out
}

// Wave6PhaseBook returns a thread-safe clone of the controller's flight-phase schedule book.
func (c *Controller) Wave6PhaseBook() *flightfcs.PhaseBook {
	if c == nil {
		return flightfcs.DefaultPhaseBook()
	}
	st := c.wave6State()
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.phases.Clone()
}

// Wave6Laminate returns a copy of the stored composite laminate for componentKey (defaulting to "main_wing").
func (c *Controller) Wave6Laminate(componentKey string) (composites.Laminate, bool) {
	if c == nil {
		return composites.Laminate{}, false
	}
	if componentKey == "" {
		componentKey = "main_wing"
	}
	st := c.wave6State()
	st.mu.RLock()
	defer st.mu.RUnlock()
	lam, ok := st.laminates[componentKey]
	return cloneWave6Laminate(lam), ok
}

// SetWave6Laminate updates the active composite laminate for componentKey (mirroring "main_wing"/"wing")
// so OML mass rollups and ASME Y14.5 TDP ply-book exports reflect live UI layup edits.
// Recorded on undoStack and marks the project dirty.
func (c *Controller) SetWave6Laminate(componentKey string, lam composites.Laminate) {
	if c == nil || len(lam.Plies) == 0 {
		return
	}
	if componentKey == "" {
		componentKey = "main_wing"
	}
	cp := cloneWave6Laminate(lam)
	isWingAlias := componentKey == "main_wing" || componentKey == "wing"

	st := c.wave6State()
	st.mu.Lock()
	if st.laminates == nil {
		st.laminates = make(map[string]composites.Laminate, 4)
	}
	prevVal, hadPrev := st.laminates[componentKey]
	prevMain, hadMain := st.laminates["main_wing"]
	prevWing, hadWing := st.laminates["wing"]
	prevVal = cloneWave6Laminate(prevVal)
	prevMain = cloneWave6Laminate(prevMain)
	prevWing = cloneWave6Laminate(prevWing)

	st.laminates[componentKey] = cp
	if isWingAlias {
		st.laminates["main_wing"] = cp
		st.laminates["wing"] = cp
	}
	st.mu.Unlock()

	c.mu.Lock()
	c.pushB5EditLocked("Set composite laminate "+componentKey, &b5EditPayload{
		category: "custom",
		undoFn: func() {
			s := c.wave6State()
			s.mu.Lock()
			if s.laminates == nil {
				s.laminates = make(map[string]composites.Laminate, 4)
			}
			if isWingAlias {
				if hadMain {
					s.laminates["main_wing"] = cloneWave6Laminate(prevMain)
				} else {
					delete(s.laminates, "main_wing")
				}
				if hadWing {
					s.laminates["wing"] = cloneWave6Laminate(prevWing)
				} else {
					delete(s.laminates, "wing")
				}
			} else if hadPrev {
				s.laminates[componentKey] = cloneWave6Laminate(prevVal)
			} else {
				delete(s.laminates, componentKey)
			}
			s.mu.Unlock()
			c.MarkDirty(DirtyLayout)
		},
		redoFn: func() {
			s := c.wave6State()
			s.mu.Lock()
			if s.laminates == nil {
				s.laminates = make(map[string]composites.Laminate, 4)
			}
			redoCP := cloneWave6Laminate(cp)
			s.laminates[componentKey] = redoCP
			if isWingAlias {
				s.laminates["main_wing"] = redoCP
				s.laminates["wing"] = redoCP
			}
			s.mu.Unlock()
			c.MarkDirty(DirtyLayout)
		},
	})
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

func cloneWave6Laminate(lam composites.Laminate) composites.Laminate {
	cp := lam
	if len(lam.Plies) > 0 {
		cp.Plies = make([]composites.PlyLayer, len(lam.Plies))
		copy(cp.Plies, lam.Plies)
	}
	if lam.Core != nil {
		coreCopy := *lam.Core
		cp.Core = &coreCopy
	}
	return cp
}

// Wave6MixerConfig returns a copy of the controller's active dynamic control mixer.
func (c *Controller) Wave6MixerConfig() flightfcs.MixerConfig {
	if c == nil {
		return flightfcs.DefaultMixerConfig()
	}
	st := c.wave6State()
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.mixer
}

// SetWave6MixerConfig updates the controller's active dynamic control mixer after validation.
// Recorded on undoStack and marks the project dirty.
func (c *Controller) SetWave6MixerConfig(cfg flightfcs.MixerConfig) error {
	if c == nil {
		return errors.New("wave6: nil Controller")
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	st := c.wave6State()
	st.mu.Lock()
	prev := st.mixer
	st.mixer = cfg
	st.mu.Unlock()

	c.mu.Lock()
	c.pushB5EditLocked("Update flight control mixer", &b5EditPayload{
		category: "custom",
		undoFn: func() {
			s := c.wave6State()
			s.mu.Lock()
			s.mixer = prev
			s.mu.Unlock()
			c.MarkDirty(DirtyLayout)
		},
		redoFn: func() {
			s := c.wave6State()
			s.mu.Lock()
			s.mixer = cfg
			s.mu.Unlock()
			c.MarkDirty(DirtyLayout)
		},
	})
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
	return nil
}

func (c *Controller) recordWave6Outcome(err error, mutate func(*Wave6StateSnapshot)) {
	if c == nil {
		return
	}
	st := c.wave6State()
	st.mu.Lock()
	st.snap.UpdatedAt = time.Now()
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			st.snap.LastError = err.Error()
		}
	} else {
		st.snap.LastError = ""
		if mutate != nil {
			mutate(&st.snap)
		}
	}
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout | DirtyCharts)
}

// EvaluateWave6PhaseCoupled synchronously evaluates the complete F3 -> F1 + F2 + F4 + F6 + M1 6-DOF
// cross-blob physics chain for targetPhaseID at transition progress blendFrac in [0, 1].
func (c *Controller) EvaluateWave6PhaseCoupled(
	ctx context.Context,
	targetPhaseID flightfcs.PhaseID,
	blendFrac float64,
	cmd flightfcs.CommandVector,
	qOverridePa float64,
) (*Wave6PhaseCoupledSummary, error) {
	if c == nil {
		return nil, errors.New("wave6: nil Controller")
	}
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		return nil, errors.New("wave6: nil AircraftModel")
	}

	st := c.wave6State()
	st.mu.Lock()
	fromID := st.snap.ActivePhaseID
	if fromID == "" {
		fromID = flightfcs.PhaseCruise
	}
	if blendFrac >= 1.0 {
		if err := st.phases.SwitchTo(targetPhaseID, 0); err != nil {
			st.mu.Unlock()
			return nil, err
		}
	} else {
		if err := st.phases.SetTransitionProgress(fromID, targetPhaseID, blendFrac); err != nil {
			st.mu.Unlock()
			return nil, err
		}
	}
	sched, err := st.phases.CurrentBlended()
	if err != nil {
		st.mu.Unlock()
		return nil, err
	}
	mixCfg := st.mixer
	lams := make(map[string]composites.Laminate, len(st.laminates))
	for k, v := range st.laminates {
		lams[k] = v
	}
	st.snap.ActivePhaseID = targetPhaseID
	st.snap.BlendProgress = math.Max(0, math.Min(1, blendFrac))
	st.mu.Unlock()

	qPa := sched.EffectiveDynamicPressurePa()
	if qOverridePa > 0 {
		qPa = qOverridePa
	}
	cond := flightfcs.FlightCondition{
		AirspeedMS:        sched.RefSpeedMS,
		AltitudeM:         sched.RefAltitudeM,
		DynamicPressurePa: qPa,
		AlphaDeg:          sched.Trim.AlphaTrimDeg,
	}
	mixOut, err := flightfcs.EvaluateMixer(mixCfg, cmd, cond, &sched)
	if err != nil {
		return nil, err
	}

	// 1. Blob F1: Parametric High-Lift Flaps/Slats + Spoilers/Spoilerons + 3D Hinge Clearance.
	wingCfg := highlift.WingConfigFromModel(m)
	flapAngle := math.Max(sched.FlapDeflectDeg, 0.5*(mixOut.LeftFlapDeg+mixOut.RightFlapDeg))
	var devices []highlift.DeviceSpec
	if flapAngle > 0.05 || sched.ChordExtensionFrac > 0.005 {
		devices = append(devices, highlift.DeviceSpec{
			ID:                  "main_fowler_flap",
			Name:                "Main Fowler Flap",
			Kind:                highlift.Fowler,
			EtaIn:               0.14,
			EtaOut:              0.66,
			ChordRatio:          0.28,
			ChordExtensionRatio: math.Min(0.45, math.Max(0, sched.ChordExtensionFrac)),
			DeflectionDeg:       math.Min(50.0, math.Max(0, flapAngle)),
			HingeSweepDeg:       wingCfg.SweepQuarterChordDeg,
		})
	}
	if sched.SlatDeflectDeg > 0.05 {
		devices = append(devices, highlift.DeviceSpec{
			ID:            "le_slat",
			Name:          "Leading-Edge Slat",
			Kind:          highlift.LeadingEdgeSlat,
			EtaIn:         0.18,
			EtaOut:        0.92,
			ChordRatio:    0.16,
			DeflectionDeg: math.Min(35.0, sched.SlatDeflectDeg),
			HingeSweepDeg: wingCfg.SweepQuarterChordDeg,
		})
	}
	hlCfg, err := highlift.EvaluateConfiguration(wingCfg, devices)
	if err != nil {
		return nil, err
	}
	symDump := math.Max(0, math.Min(1, cmd.Airbrake))
	if sched.SpoilerArmed && sched.ID == flightfcs.PhaseLanding && symDump < 0.15 {
		symDump = 0.25
	}
	spOnCfg := highlift.DefaultSpoileronConfig()
	spOnCfg.Wing = wingCfg
	aileronEffDeg := 0.5 * (mixOut.LeftAileronDeg - mixOut.RightAileronDeg)
	spMix, err := highlift.ComputeSpoileronMixWithConfig(spOnCfg, aileronEffDeg, symDump)
	if err != nil {
		return nil, err
	}
	spRes, err := highlift.EvaluateSpoiler(wingCfg, highlift.SpoilerSpec{
		ID:            "flight_spoiler",
		Name:          "Flight Spoiler",
		Kind:          highlift.FlightSpoiler,
		EtaIn:         0.35,
		EtaOut:        0.72,
		ChordRatio:    0.18,
		DeflectionDeg: symDump * 45.0,
	})
	if err != nil {
		return nil, err
	}
	hlCombined := highlift.ApplySpoilersToConfig(hlCfg, spRes)
	clearanceRep, err := evaluateWave6ControlClearance(m, flapAngle, sched.ChordExtensionFrac, mixOut)
	if err != nil {
		return nil, err
	}

	// 2. Blob F5 & F2: Composite OML Mass Rollup + Scaled 3D Kinematics (Variable-Sweep, Wing-Fold, Tilt/TVC) + Ducted/Coaxial.
	omlOpts := composites.ApplyToOMLMassOptions(mass.OMLMassOptions{IncludeDefaultAutoShell: true}, lams)
	rollup := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
		OML:          omlOpts,
		FuelFraction: 1.0,
	})
	baseMassKg := rollup.SAWE.TotalMassKg
	if baseMassKg <= 0 {
		for _, mi := range m.MassItems {
			baseMassKg += mi.MassKg + mi.FuelMassKg
		}
	}
	if baseMassKg <= 0 {
		baseMassKg = 946.0
	}
	mechState, mechRestState, tiltWrench, edfRes, coaxRes, err := evaluateWave6KinematicsAndDucted(m, sched, cmd, baseMassKg)
	if err != nil {
		return nil, err
	}

	// 3. Blob F4: Gear Retraction Mass/CG/Inertia Shift + Propulsion Installation Drag.
	baseCG := rollup.SAWE.CGCAD
	if baseCG.NormSq() < 1e-9 {
		baseCG = mechState.TotalCGCAD
	}
	gearCfg := buildWave6GearConfigForModel(m, baseCG, baseMassKg)
	deployFrac := sched.EffectiveGearFrac()
	ixx := rollup.SAWE.IxxKgM2
	if ixx <= 0 {
		ixx = math.Max(1e-3, mechRestState.TotalInertia[0])
	}
	iyy := rollup.SAWE.IyyKgM2
	if iyy <= 0 {
		iyy = math.Max(1e-3, mechRestState.TotalInertia[4])
	}
	izz := rollup.SAWE.IzzKgM2
	if izz <= 0 {
		izz = math.Max(1e-3, mechRestState.TotalInertia[8])
	}
	baseInertia := math3d.Mat3{
		ixx, 0, rollup.SAWE.IxzKgM2,
		0, iyy, 0,
		rollup.SAWE.IxzKgM2, 0, izz,
	}
	gearShift, err := gear.ComputeRetractionMassShift(gearCfg, math.Max(baseMassKg, 0.1), baseCG, baseInertia)
	if err != nil {
		return nil, err
	}

	sRef := wingCfg.SRef
	if sRef <= 0 {
		sRef = 1.0
	}
	bRef := wingCfg.Span
	if bRef <= 0 {
		bRef = 2.0
	}
	cRef := m.Ref.CRef
	if cRef <= 0 {
		cRef = sRef / bRef
	}
	rho := flightfcs.ISADensityKgM3(sched.RefAltitudeM)
	aSound := 340.29 * math.Sqrt(math.Max(0.6, rho/1.225))
	mach := math.Max(0.06, math.Min(0.82, math.Max(sched.RefSpeedMS, 20.0)/aSound))
	pitotSpec := intake.DefaultPitotIntake()
	sductSpec := intake.DefaultSDuctSpec()
	nozSpec := intake.DefaultConvergentNozzle()
	coolIn := propulsion_drag.CoolingDragInput{
		Kind:           propulsion_drag.CoolingLiquidRadiator,
		CoreAreaM2:     0.08,
		CoreLossCoeffK: 6.5,
		HeatRejectedW:  45000.0,
	}
	instDrag, err := propulsion_drag.EvaluateInstallationDrag(propulsion_drag.InstallationDragInput{
		Mach:             mach,
		SRefM2:           sRef,
		Gear:             &gearCfg,
		GearDeployFrac:   deployFrac,
		Intake:           &pitotSpec,
		SDuct:            &sductSpec,
		MassFlowRatio:    0.88,
		Nozzle:           &nozSpec,
		JetPressureRatio: 1.8,
		Cooling:          &coolIn,
	})
	if err != nil {
		return nil, err
	}

	// 4. Blob F6: Mirror-VLM Ground Effect at phase reference height AGL.
	var igeComp *groundeffect.Comparison
	if vlm, vErr := buildWave6VLMMesh(m); vErr == nil && vlm != nil {
		hAGL := 8.0 * bRef // Cruise OGE
		switch sched.ID {
		case flightfcs.PhaseTakeoff:
			hAGL = math.Max(1.8, 0.22*bRef)
		case flightfcs.PhaseLanding:
			hAGL = math.Max(1.5, 0.18*bRef)
		case flightfcs.PhaseTransition:
			hAGL = math.Max(3.5, 0.55*bRef)
		}
		alphaRad := sched.Trim.AlphaTrimDeg * math.Pi / 180.0
		if alphaRad < 2.0*math.Pi/180.0 && (sched.ID == flightfcs.PhaseLanding || sched.ID == flightfcs.PhaseTakeoff) {
			alphaRad = 5.0 * math.Pi / 180.0
		}
		hAGL = safeWave6GroundHeight(vlm, alphaRad, hAGL)
		comp, gErr := groundeffect.CompareIGE(ctx, vlm, groundeffect.Config{
			HeightAGL: hAGL,
			Alpha:     alphaRad,
			Mach:      math.Min(0.75, mach),
			Controls:  mixOut.ControlSlots,
		})
		if gErr == nil {
			igeComp = comp
		}
	}

	// 5. Couple aero increments + inertia + tilted thrust + mixer controls into Wave 5 M1 Sim6DOF.
	var igeDeltaCL, igeDeltaCDi, igeDeltaCm float64
	if igeComp != nil {
		igeDeltaCL = igeComp.DeltaCL
		igeDeltaCDi = math.Min(0, igeComp.DeltaCDi)
		igeDeltaCm = igeComp.DeltaCm
	}
	coupledCL0 := wingCfg.CleanCL0 + hlCombined.DeltaCL0 + igeDeltaCL
	coupledCD0 := math.Max(0.008, wingCfg.CleanCD0+hlCombined.DeltaCD0+instDrag.TotalDeltaCD0+math.Max(-0.004, igeDeltaCDi))
	coupledCm0 := wingCfg.CleanCm0 + hlCombined.DeltaCm0 + igeDeltaCm
	alphaStallDeg := math.Max(8.0, wingCfg.CleanAlphaStallDeg+hlCombined.DeltaAlphaStallDeg)

	coupledMass := gearShift.CoupledTotalMassKg
	coupledCG := gearShift.RetractedCoupledCGCAD.Add(
		gearShift.DeployedCoupledCGCAD.Sub(gearShift.RetractedCoupledCGCAD).Scale(deployFrac),
	)
	coupledI := gearShift.DeployedInertiaCG.Add(
		gearShift.InertiaDeltaCG.Scale(1.0 - deployFrac),
	)
	// Add scaled variable-sweep/fold inertia delta mech(sweepNorm) - mech(0) onto coupledI.
	deltaSweepI := mechState.TotalInertia.Add(mechRestState.TotalInertia.Scale(-1.0))
	coupledI = coupledI.Add(deltaSweepI)
	minDiag := math.Max(1e-3, 1e-4*coupledMass)
	coupledI[0] = math.Max(minDiag, coupledI[0])
	coupledI[4] = math.Max(minDiag, coupledI[4])
	coupledI[8] = math.Max(minDiag, coupledI[8])

	cla := wingCfg.CleanCLAlphaPerRad
	if cla <= 0 {
		ar := (bRef * bRef) / sRef
		cla = (2.0 * math.Pi * ar) / (2.0 + math.Sqrt(4.0+ar*ar))
	}
	aeroDB, err := sim6dof.BuildParametricAeroDB(sim6dof.ParametricAeroSpec{
		Ref: aero.RefGeometry{
			SRef:   sRef,
			BRef:   bRef,
			CRef:   cRef,
			MRCCAD: coupledCG,
		},
		CL0:           coupledCL0,
		CLAlpha:       cla,
		CD0:           coupledCD0,
		OswaldE:       math.Max(0.35, math.Min(0.98, wingCfg.OswaldE/(1.0+math.Max(0, hlCombined.DeltaK)*math.Pi*wingCfg.AspectRatio))),
		Cm0:           coupledCm0,
		CmAlpha:       -0.65,
		CnBeta:        0.095,
		ClBeta:        -0.085,
		AlphaStallRad: alphaStallDeg * math.Pi / 180.0,
	})
	if err != nil {
		return nil, err
	}

	maxThrust := math.Max(edfRes.NetThrustN*2.0, coupledMass*9.80665*0.38)
	for _, ps := range m.Propulsion {
		n := max(1, ps.Count)
		if float64(n)*ps.MaxThrustN > maxThrust {
			maxThrust = float64(n) * ps.MaxThrustN
		}
	}
	thrustDirBody := tiltWrench.ThrustUnitBody
	if thrustDirBody.NormSq() < 1e-9 {
		thrustDirBody = math3d.Vec3{X: 1, Y: 0, Z: 0}
	}
	fuelKg := math.Max(10.0, rollup.SAWE.FuelMassKg)
	dryKg := math.Max(20.0, coupledMass-fuelKg)

	simCfg := sim6dof.Config{
		Mode:   sim6dof.ModeAircraft,
		AeroDB: aeroDB,
		Mass: sim6dof.MassInertia{
			DryMassKg:  dryKg,
			FuelMassKg: fuelKg,
			Ixx:        math.Max(10.0, coupledI[0]),
			Iyy:        math.Max(10.0, coupledI[4]),
			Izz:        math.Max(15.0, coupledI[8]),
			Ixz:        coupledI[2],
			CGWetCAD:   coupledCG,
			CGDryCAD:   rollup.SAWE.DryCGCAD,
		}.Sanitize(),
		Propulsion: sim6dof.PropulsionConfig{
			MaxThrustSLN:   maxThrust,
			TauSpoolS:      0.25,
			ThrustAxisBody: thrustDirBody,
			AvailScale:     1.0,
		}.Sanitize(),
	}
	sim, err := sim6dof.NewSimulator(simCfg)
	if err != nil {
		return nil, err
	}
	sim.ResetState(sim6dof.State{
		PosNED:  math3d.Vec3{X: 0, Y: 0, Z: -math.Max(5.0, sched.RefAltitudeM)},
		VelBody: math3d.Vec3{X: math.Max(18.0, sched.RefSpeedMS), Y: 0, Z: 0},
		Quat:    sim6dof.EulerToQuatFRD(0, sched.Trim.AlphaTrimDeg*math.Pi/180.0, 0),
	})
	simCmd := sim6dof.ControlCommand{
		Pitch:    clampWave6(-mixOut.ElevatorDeg/25.0, -1, 1),
		Roll:     clampWave6(0.5*(mixOut.LeftAileronDeg-mixOut.RightAileronDeg)/25.0, -1, 1),
		Yaw:      clampWave6(mixOut.RudderDeg/25.0, -1, 1),
		Throttle: clampWave6(mixOut.ThrottleOutput, 0, 1),
		Flaps:    clampWave6(flapAngle/40.0, 0, 1),
		Airbrake: symDump,
		Gear:     deployFrac,
	}.Sanitize()
	telem := sim.Step60Hz(simCmd)

	summary := &Wave6PhaseCoupledSummary{
		Phase:            sched,
		MixerOut:         mixOut,
		HighLift:         hlCombined,
		Spoiler:          spRes,
		Spoileron:        spMix,
		Clearance:        clearanceRep,
		Mechanism:        mechState,
		TiltWrench:       tiltWrench,
		Ducted:           edfRes,
		Coaxial:          coaxRes,
		GearDeployFrac:   deployFrac,
		GearMassShift:    gearShift,
		InstallDrag:      instDrag,
		GroundEffect:     igeComp,
		CoupledCL0:       coupledCL0,
		CoupledCD0:       coupledCD0,
		CoupledCm0:       coupledCm0,
		CoupledMassKg:    coupledMass,
		CoupledCGCAD:     coupledCG,
		CoupledInertia:   coupledI,
		Sim6DOFConfig:    simCfg,
		Sim6DOFTelemetry: telem,
	}
	c.recordWave6Outcome(nil, func(s *Wave6StateSnapshot) {
		s.PhaseCoupled = summary
	})
	return summary, nil
}

// ExportWave6AutopilotConfig generates PX4, ArduPilot (.param), or JSBSim v2.0 (.xml)
// exports for the active aircraft, phase book, and dynamic mixer while enforcing evalgate.
func (c *Controller) ExportWave6AutopilotConfig(target string) ([]byte, string, error) {
	if c == nil {
		return nil, "", errors.New("wave6: nil Controller")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		c.recordWave6Outcome(err, nil)
		return nil, "", err
	}
	m, _ := c.ModelAndHardwareSnapshot()
	if m == nil {
		return nil, "", errors.New("wave6: nil AircraftModel")
	}
	mix := c.Wave6MixerConfig()
	pb := c.Wave6PhaseBook()
	in, err := flightexport.BuildExportInputFromModel(m, &mix, pb)
	if err != nil {
		return nil, "", err
	}
	var (
		raw      []byte
		filename string
	)
	switch target {
	case "px4":
		raw, err = flightexport.ExportPX4(in)
		filename = "1001_aperture_px4_fw"
	case "ardupilot":
		raw, err = flightexport.ExportArduPilot(in)
		filename = "aperture_arduplane.param"
	case "jsbsim":
		raw, err = flightexport.ExportJSBSim(in)
		filename = "aperture_jsbsim_fdm.xml"
	default:
		return nil, "", fmt.Errorf("wave6: unsupported autopilot export target %q", target)
	}
	if err != nil {
		c.recordWave6Outcome(err, nil)
		return nil, "", err
	}
	c.recordWave6Outcome(nil, func(s *Wave6StateSnapshot) {
		if s.LastAutopilot == nil {
			s.LastAutopilot = make(map[string][]byte)
		}
		s.LastAutopilot[target] = append([]byte(nil), raw...)
	})
	return raw, filename, nil
}

// ExportWave6CompositePlyBook enforces evalgate.CheckASMETDPExport() and builds
// an ASME Y14.5 / ISO 128 composite TDP ply-book + 2D cut-pattern BOM table.
func (c *Controller) ExportWave6CompositePlyBook(
	partID string,
	lam *composites.Laminate,
	panelAreaM2 float64,
) (*Wave6PlyBookExport, error) {
	if err := evalgate.CheckASMETDPExport(); err != nil {
		c.recordWave6Outcome(err, nil)
		return nil, err
	}
	useLam := composites.NewQuasiIsotropicLaminate("lam_main_wing_skin", "CFK_IM7_8552_UD",
		&composites.SandwichCoreLayer{MaterialID: "CORE_NOMEX_HRH10_48", ThicknessMM: 6.0})
	if lam != nil {
		useLam = *lam
	} else if stored, ok := c.Wave6Laminate("main_wing"); ok && len(stored.Plies) > 0 {
		useLam = stored
	}
	if partID == "" {
		partID = "main_wing_upper_skin"
	}
	if panelAreaM2 <= 0 {
		panelAreaM2 = 8.2
		if c != nil {
			if m, _ := c.ModelAndHardwareSnapshot(); m != nil && m.Ref.SRef > 0 {
				panelAreaM2 = 0.5 * m.Ref.SRef
			}
		}
	}
	pb, cut := composites.BuildTDPPlyBook(partID, useLam, panelAreaM2)
	payload := struct {
		Standard string                     `json:"standard"`
		PlyBook  bpcomp.PlyBook             `json:"ply_book"`
		CutTable composites.CutPatternTable `json:"cut_table"`
	}{
		Standard: "ASME Y14.5 / ISO 128",
		PlyBook:  pb,
		CutTable: cut,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, err
	}
	res := &Wave6PlyBookExport{
		PlyBook:   pb,
		CutTable:  cut,
		JSONBytes: raw,
	}
	if c != nil {
		c.recordWave6Outcome(nil, func(s *Wave6StateSnapshot) {
			s.PlyBookExport = res
		})
	}
	return res, nil
}

// RunWave6PhaseCoupledAsync runs EvaluateWave6PhaseCoupled off the Gio UI thread.
func (c *Controller) RunWave6PhaseCoupledAsync(
	phaseID flightfcs.PhaseID,
	blendFrac float64,
	cmd flightfcs.CommandVector,
	onDone func(*Wave6PhaseCoupledSummary, error),
) {
	if c == nil {
		return
	}
	var out *Wave6PhaseCoupledSummary
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW6PhaseCoupled,
		Label: "Flight Phase & Multi-System Coupling",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			res, err := c.EvaluateWave6PhaseCoupled(ctx, phaseID, blendFrac, cmd, 0)
			if err != nil {
				return err
			}
			out = res
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			if err != nil {
				c.recordWave6Outcome(err, nil)
			}
			if onDone != nil {
				onDone(out, err)
			}
		},
	})
}
