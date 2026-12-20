package app

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
	tracebridge "github.com/NullPunktsystems/Aperture/pkg/bridge/trace"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func newWave72TestController(t *testing.T) *Controller {
	t.Helper()
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(ref1_c172): %v", err)
	}
	t.Cleanup(func() {
		ctrl.CancelAllAsyncWorkers()
		ctrl.clearWave46Stores()
	})
	return ctrl
}

// TestWave46ProjectBundleRoundTripAll16 verifies full .aperture Save -> Clear -> Load
// persistence across all 16 Wave 4-6 sidecar state structs.
func TestWave46ProjectBundleRoundTripAll16(t *testing.T) {
	ctrl := newWave72TestController(t)

	// 1. Parenting
	ctrl.SetWave4ParentingSpecs([]parenting.AttachmentSpec{
		{
			ChildID:   "main_wing",
			ParentID:  "fuselage_main",
			Mode:      parenting.AttachRelative,
			OffsetCAD: math3d.Vec3{X: 0.25, Y: 0.0, Z: 0.15},
		},
	})

	// 2. Fairings
	ctrl.SetWave4Fairings([]compgeom.FairingSpec{
		{
			ID:                "wing_root_fairing",
			WingID:            "main_wing",
			FuselageID:        "fuselage_main",
			FilletRadiusM:     0.12,
			ForwardExtensionM: 0.28,
			AftExtensionM:     0.36,
		},
	})

	// 3. KeepIn/KeepOut Reference Envelopes
	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{
		ID:     "env_avionics_keepout",
		Name:   "Avionics Bay Keep-Out",
		Kind:   cadimport.EnvelopeKeepOut,
		Bounds: cadimport.Bounds3{Min: math3d.Vec3{X: 0.4, Y: -0.2, Z: -0.1}, Max: math3d.Vec3{X: 1.1, Y: 0.2, Z: 0.25}},
	})

	// 4. Equations
	if err := ctrl.SetWave5EquationVariable("wing_span_m", 11.4); err != nil {
		t.Fatalf("SetWave5EquationVariable: %v", err)
	}
	if err := ctrl.SetWave5EquationExpr("half_span_m", "wing_span_m * 0.5"); err != nil {
		t.Fatalf("SetWave5EquationExpr: %v", err)
	}
	if err := ctrl.BindWave5Equation("wing_span_m", "ref.b_ref"); err != nil {
		t.Fatalf("BindWave5Equation: %v", err)
	}

	// 5. HighLift
	spOn := highlift.DefaultSpoileronConfig()
	ctrl.SetWave6HighLiftConfig(Wave6HighLiftBundle{
		Devices: []highlift.DeviceSpec{
			{ID: "flap_inb", Name: "Inboard Fowler", Kind: highlift.Fowler, EtaIn: 0.12, EtaOut: 0.55, ChordRatio: 0.27, DeflectionDeg: 28.0},
		},
		Spoilers: []highlift.SpoilerSpec{
			{ID: "sp_1", Name: "Lift Dump", Kind: highlift.FlightSpoiler, EtaIn: 0.35, EtaOut: 0.68, ChordRatio: 0.15, DeflectionDeg: 20.0},
		},
		Spoileron: &spOn,
	})

	// 6. Kinematics
	ctrl.SetWave6KinematicsConfig(Wave6KinematicsBundle{
		VariableSweep: &geomkin.VariableSweepConfig{
			Enabled:       true,
			Symmetric:     true,
			SweepMinDeg:   15.0,
			SweepMaxDeg:   62.0,
			RestSweepDeg:  20.0,
			PivotRightCAD: math3d.Vec3{X: 2.1, Y: 0.5, Z: 0.0},
		},
		WingFold: &geomkin.WingFoldConfig{
			Enabled:             true,
			Symmetric:           true,
			FoldSpanEta:         0.55,
			MaxFoldAngleDeg:     110.0,
			HingeOriginRightCAD: math3d.Vec3{X: 2.2, Y: 2.4, Z: 0.1},
		},
		FoldingProp: &geomkin.FoldingPropConfig{
			ID:             "fold_prop_1",
			HubOriginCAD:   math3d.Vec3{X: -0.2, Y: 0, Z: 0},
			NumBlades:      2,
			BladeLengthM:   0.45,
			FoldedAngleDeg: 85.0,
		},
		Propulsors: []geomkin.VectoringPropulsor{
			{ID: "tilt_l", PivotCAD: math3d.Vec3{X: 1.8, Y: -2.2, Z: 0.1}, MaxTiltDeg: 95.0},
		},
	})

	// 7. FlightPhases & MixerConfig
	customPhase := flightfcs.PhaseSchedule{
		ID:                 flightfcs.PhaseID("short_field"),
		Name:               "Short Field Approach",
		FlapDeflectDeg:     35.0,
		SlatDeflectDeg:     18.0,
		ChordExtensionFrac: 0.22,
		SpoilerArmed:       true,
		Gear:               flightfcs.GearDeployed,
		GearDeployFrac:     1.0,
		RefSpeedMS:         31.5,
		RefAltitudeM:       150.0,
	}
	if err := ctrl.SetWave6FlightPhaseSchedule(customPhase); err != nil {
		t.Fatalf("SetWave6FlightPhaseSchedule: %v", err)
	}
	st6 := ctrl.wave6State()
	st6.mu.Lock()
	if err := st6.phases.SwitchTo(customPhase.ID, 0); err != nil {
		st6.mu.Unlock()
		t.Fatalf("SwitchTo customPhase: %v", err)
	}
	st6.snap.ActivePhaseID = customPhase.ID
	st6.mu.Unlock()

	customMix := flightfcs.DefaultMixerConfig()
	customMix.AileronDifferential = 0.42
	customMix.QFeel.QCornerPa = 3250.0
	if err := ctrl.SetWave6MixerConfig(customMix); err != nil {
		t.Fatalf("SetWave6MixerConfig: %v", err)
	}

	// 8. LandingGear
	gearCfg := gear.DefaultTricycleConfig()
	gearCfg.Assemblies[0].UncompressedLengthM = 0.72
	ctrl.SetWave6LandingGearConfig(&gearCfg)

	// 9. Intakes
	ctrl.SetWave6IntakesConfig(Wave6IntakesBundle{
		Intakes: []intake.IntakeSpec{intake.DefaultPitotIntake()},
		SDucts:  []intake.SDuctSpec{intake.DefaultSDuctSpec()},
		Nozzles: []intake.NozzleSpec{intake.DefaultConvergentNozzle()},
	})

	// 10. Tanks
	ctrl.SetWave6TanksConfig(Wave6TanksBundle{
		Wingbox: []tanks.WingboxTankSpec{
			{ID: "wb_tank_l", Name: "Left Wet Wing", EtaIn: 0.15, EtaOut: 0.72, FrontSparFrac: 0.18, RearSparFrac: 0.65},
		},
		Fuselage: []tanks.FuselageTankSpec{
			{ID: "fus_aux", Name: "Aux Fuselage Tank", XStart: 2.0, XEnd: 3.1, FloorZ: -0.3, CeilingZ: 0.2},
		},
		BurnOpts: &tanks.BurnSequenceOptions{
			Steps:     12,
			DryMassKg: 740.0,
		},
	})

	// 11. Composites
	customLam := composites.NewQuasiIsotropicLaminate("lam_custom_spar", "CFK_T700_UD",
		&composites.SandwichCoreLayer{MaterialID: "CORE_NOMEX_HRH10_48", ThicknessMM: 8.5})
	ctrl.SetWave6Laminate("main_wing", customLam)

	// 12. FOV
	ctrl.SetWave6FOVConfig(Wave6FOVBundle{
		Cockpit: &fov.CockpitConfig{
			DesignEyePointCAD: math3d.Vec3{X: 1.6, Y: 0.0, Z: 0.45},
			ApproachAlphaDeg:  6.5,
		},
		Sensors: []fov.SensorFOVConfig{
			{ID: "eo_gimbal", OriginCAD: math3d.Vec3{X: 0.9, Y: 0.0, Z: -0.35}, HFOVDeg: 45.0, VFOVDeg: 32.0},
		},
	})

	// 13. Mission
	ctrl.SetWave5MissionConfig(Wave5MissionBundle{
		Segments: []mission.MissionSegment{
			{Name: "cruise", AltM: 2500.0, Mach: 0.18, RangeM: 185000.0},
		},
		PerfInput: &mission.MissionPerfInput{
			CruiseAltM: 2500.0,
			MTOWKg:     1120.0,
		},
		RocketAscent: &mission.RocketAscentConfig{
			LaunchAngleDeg: 86.0,
			RailLengthM:    5.5,
		},
	})

	// 14. Staging
	stageCfg := staging.RocketConfig{
		Name:              "Test-2Stage",
		RefCaliberDiaM:    0.14,
		PayloadMassKg:     1.8,
		LaunchAngleDeg:    87.5,
		LaunchRailLengthM: 6.5,
		Stages: []staging.StageSpec{
			{ID: "s1", Name: "Booster", LengthM: 1.1, OuterDiaM: 0.14, DryMassKg: 2.5, PropellantMassKg: 3.1, IspS: 230, BurnTimeS: 2.8, AverageThrustN: 2200},
		},
	}
	ctrl.SetWave5StagingConfig(&stageCfg)

	// 15. Simulation
	ctrl.SetWave5SimulationConfig(Wave5SimulationBundle{
		RocketPadEnabled:    true,
		ShowWakeStreamlines: true,
		RocketPad:           &sim6dof.RocketPadConfig{Enabled: true, RailLengthM: 7.5, ElevationDeg: 88.0},
		MouseYoke:           &sim6dof.MouseYokeConfig{Sensitivity: 1.25, Deadband: 0.04},
	})

	// 16. TraceBridge
	ctrl.SetWave5TraceBridgeConfig(Wave5TraceBridgeBundle{
		Mount:       &tracebridge.MountSpec{BayID: "fwd_avionics", PositionCAD: math3d.Vec3{X: 1.1, Y: 0, Z: 0.05}},
		BayEnvelope: &tracebridge.BayCoolingAndEnvelope{BayID: "fwd_avionics", BayCoolingLimitW: 95.0},
		ImportOpts:  &tracebridge.ImportOptions{Mount: tracebridge.MountSpec{BayID: "fwd_avionics"}},
	})

	// Save to .aperture file on disk.
	bundlePath := filepath.Join(t.TempDir(), "wave46-roundtrip.aperture")
	bundle := ctrl.BuildProjectBundle()
	if err := storage.SaveProjectBundleFile(bundlePath, bundle); err != nil {
		t.Fatalf("SaveProjectBundleFile: %v", err)
	}

	// Clear all Wave 4-6 stores completely before loading into a fresh controller.
	ctrl.clearWave46Stores()
	loaded := newWave72TestController(t)
	if err := loaded.OpenLocalProject(bundlePath, ""); err != nil {
		t.Fatalf("OpenLocalProject: %v", err)
	}

	// Verify all 16 structs survived intact.
	if got := loaded.Wave4ParentingSpecs(); len(got) != 1 || got[0].ChildID != "main_wing" || got[0].OffsetCAD.X != 0.25 {
		t.Fatalf("1. Parenting mismatch: %+v", got)
	}
	if got := loaded.Wave4Fairings(); len(got) != 1 || got[0].ID != "wing_root_fairing" || got[0].FilletRadiusM != 0.12 {
		t.Fatalf("2. Fairings mismatch: %+v", got)
	}
	if got := loaded.ReferenceEnvelopesSnapshot(); len(got) != 1 || got[0].ID != "env_avionics_keepout" {
		t.Fatalf("3. KeepIn/KeepOut mismatch: %+v", got)
	}
	if eq := loaded.Wave5EquationsSnapshot(); eq.Variables["wing_span_m"] != 11.4 || eq.Equations["half_span_m"] != "wing_span_m * 0.5" || len(eq.Bindings) != 1 {
		t.Fatalf("4. Equations mismatch: %+v", eq)
	}
	if v, ok := loaded.EquationGraph().Value("half_span_m"); !ok || v != 5.7 {
		t.Fatalf("4. Equations graph evaluation mismatch: val=%v ok=%v", v, ok)
	}
	if hl := loaded.Wave6HighLiftConfig(); len(hl.Devices) != 1 || hl.Devices[0].ID != "flap_inb" || len(hl.Spoilers) != 1 || hl.Spoileron == nil {
		t.Fatalf("5. HighLift mismatch: %+v", hl)
	}
	if kin := loaded.Wave6KinematicsConfig(); kin.VariableSweep == nil || kin.VariableSweep.SweepMaxDeg != 62.0 || kin.WingFold == nil || kin.FoldingProp == nil || len(kin.Propulsors) != 1 {
		t.Fatalf("6. Kinematics mismatch: %+v", kin)
	}
	pb := loaded.Wave6PhaseBook()
	if pb.ActivePhaseID() != customPhase.ID {
		t.Fatalf("7a. FlightPhases active phase mismatch: got %q want %q", pb.ActivePhaseID(), customPhase.ID)
	}
	if sched, ok := pb.Phase(customPhase.ID); !ok || sched.FlapDeflectDeg != 35.0 {
		t.Fatalf("7a. FlightPhases custom schedule mismatch: ok=%v sched=%+v", ok, sched)
	}
	if mix := loaded.Wave6MixerConfig(); mix.AileronDifferential != 0.42 || mix.QFeel.QCornerPa != 3250.0 {
		t.Fatalf("7b. MixerConfig mismatch: %+v", mix)
	}
	if g := loaded.Wave6LandingGearConfig(); g == nil || len(g.Assemblies) == 0 || g.Assemblies[0].UncompressedLengthM != 0.72 {
		t.Fatalf("8. LandingGear mismatch: %+v", g)
	}
	if in := loaded.Wave6IntakesConfig(); len(in.Intakes) != 1 || len(in.SDucts) != 1 || len(in.Nozzles) != 1 {
		t.Fatalf("9. Intakes mismatch: %+v", in)
	}
	if tk := loaded.Wave6TanksConfig(); len(tk.Wingbox) != 1 || len(tk.Fuselage) != 1 || tk.BurnOpts == nil || tk.BurnOpts.Steps != 12 {
		t.Fatalf("10. Tanks mismatch: %+v", tk)
	}
	if lam, ok := loaded.Wave6Laminate("main_wing"); !ok || lam.ID != "lam_custom_spar" || lam.Core == nil || lam.Core.ThicknessMM != 8.5 {
		t.Fatalf("11. Composites mismatch: ok=%v lam=%+v", ok, lam)
	}
	if fv := loaded.Wave6FOVConfig(); fv.Cockpit == nil || fv.Cockpit.ApproachAlphaDeg != 6.5 || len(fv.Sensors) != 1 || fv.Sensors[0].ID != "eo_gimbal" {
		t.Fatalf("12. FOV mismatch: %+v", fv)
	}
	if ms := loaded.Wave5MissionConfig(); len(ms.Segments) != 1 || ms.PerfInput == nil || ms.PerfInput.MTOWKg != 1120.0 || ms.RocketAscent == nil {
		t.Fatalf("13. Mission mismatch: %+v", ms)
	}
	if sc := loaded.Wave5StagingConfig(); sc == nil || sc.Name != "Test-2Stage" || len(sc.Stages) != 1 {
		t.Fatalf("14. Staging mismatch: %+v", sc)
	}
	if sim := loaded.Wave5SimulationConfig(); !sim.RocketPadEnabled || !sim.ShowWakeStreamlines || sim.RocketPad == nil || sim.RocketPad.RailLengthM != 7.5 || sim.MouseYoke == nil {
		t.Fatalf("15. Simulation mismatch: %+v", sim)
	}
	if tb := loaded.Wave5TraceBridgeConfig(); tb.Mount == nil || tb.Mount.BayID != "fwd_avionics" || tb.BayEnvelope == nil || tb.BayEnvelope.BayCoolingLimitW != 95.0 || tb.ImportOpts == nil {
		t.Fatalf("16. TraceBridge mismatch: %+v", tb)
	}
}

// TestWave1To3LegacyBundleBackwardsCompat verifies that Wave 1-3 .aperture files
// without any w46.* keys load cleanly with zero errors and sensible defaults.
func TestWave1To3LegacyBundleBackwardsCompat(t *testing.T) {
	ctrl := newWave72TestController(t)
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	legacy := &storage.ProjectBundle{
		Schema: storage.SchemaProjectBundle,
		Manifest: storage.ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         "Legacy Wave 2 Project",
			AircraftFile: "aircraft.json",
		},
		Aircraft: m,
		Settings: nil,
	}
	if err := ctrl.ApplyProjectBundle(legacy, "", "", 0, false, nil); err != nil {
		t.Fatalf("ApplyProjectBundle(legacy): %v", err)
	}

	if len(ctrl.Wave4ParentingSpecs()) != 0 {
		t.Fatalf("expected empty parenting specs on legacy load")
	}
	if len(ctrl.Wave4Fairings()) != 0 {
		t.Fatalf("expected empty fairings on legacy load")
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 0 {
		t.Fatalf("expected empty envelopes on legacy load")
	}
	if ctrl.Wave6PhaseBook().ActivePhaseID() != flightfcs.PhaseCruise {
		t.Fatalf("expected default PhaseCruise on legacy load, got %q", ctrl.Wave6PhaseBook().ActivePhaseID())
	}
	if defMix := flightfcs.DefaultMixerConfig(); ctrl.Wave6MixerConfig().AileronDifferential != defMix.AileronDifferential {
		t.Fatalf("expected default mixer config on legacy load")
	}
	if lam, ok := ctrl.Wave6Laminate("main_wing"); !ok || len(lam.Plies) == 0 {
		t.Fatalf("expected default main_wing laminate on legacy load")
	}
	if ctrl.Dirty() {
		t.Fatalf("expected clean state immediately after legacy ApplyProjectBundle")
	}
}

// TestWave46ZeroLeakProjectAToProjectB verifies that switching from Project A
// to Project B via ApplyProjectBundle and SetModel completely clears wave4AppStore,
// wave5AppStore, and wave6AppStore with zero cross-project state leakage.
func TestWave46ZeroLeakProjectAToProjectB(t *testing.T) {
	ctrl := newWave72TestController(t)

	// Populate Project A across all three sync.Map stores.
	ctrl.SetWave4Fairings([]compgeom.FairingSpec{{ID: "projA_fairing", FilletRadiusM: 0.25}})
	prevW4, _ := wave4AppStore.Load(ctrl)
	_ = ctrl.SetWave5EquationVariable("projA_var", 42.0)
	ctrl.SetWave5StagingConfig(&staging.RocketConfig{Name: "ProjectA-Rocket"})
	customLam := composites.NewQuasiIsotropicLaminate("projA_lam", "CFK_T700_UD", nil)
	ctrl.SetWave6Laminate("main_wing", customLam)
	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{ID: "projA_env", Name: "Project A Env", Kind: cadimport.EnvelopeKeepIn})

	// 1. Transition to Project B via ApplyProjectBundle (empty settings).
	mB, err := refdata.Ref4HALE()
	if err != nil {
		t.Fatalf("Ref4HALE: %v", err)
	}
	bundleB := &storage.ProjectBundle{
		Schema:   storage.SchemaProjectBundle,
		Manifest: storage.ProjectManifest{Schema: model.SchemaProject, Name: "Project B"},
		Aircraft: mB,
	}
	if err := ctrl.ApplyProjectBundle(bundleB, "", "", 0, false, nil); err != nil {
		t.Fatalf("ApplyProjectBundle(Project B): %v", err)
	}

	if curW4, ok := wave4AppStore.Load(ctrl); ok && curW4 == prevW4 {
		t.Fatalf("wave4AppStore Project A pointer leaked across ApplyProjectBundle")
	}
	if _, ok := wave5AppStore.Load(ctrl); ok {
		t.Fatalf("wave5AppStore entry leaked across ApplyProjectBundle")
	}
	if _, ok := wave6AppStore.Load(ctrl); ok {
		t.Fatalf("wave6AppStore entry leaked across ApplyProjectBundle")
	}
	if len(ctrl.Wave4Fairings()) != 0 {
		t.Fatalf("Project A fairings leaked into Project B")
	}
	if _, ok := ctrl.EquationGraph().Value("projA_var"); ok {
		t.Fatalf("Project A equation variable leaked into Project B")
	}
	if ctrl.Wave5StagingConfig() != nil {
		t.Fatalf("Project A staging config leaked into Project B")
	}
	if lam, _ := ctrl.Wave6Laminate("main_wing"); lam.ID == "projA_lam" {
		t.Fatalf("Project A laminate leaked into Project B")
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 0 {
		t.Fatalf("Project A reference envelopes leaked into Project B")
	}

	// 2. Repopulate and transition via SetModel.
	ctrl.SetWave4Fairings([]compgeom.FairingSpec{{ID: "projB_fairing", FilletRadiusM: 0.15}})
	prevW4B, _ := wave4AppStore.Load(ctrl)
	_ = ctrl.SetWave5EquationVariable("projB_var", 99.0)
	ctrl.SetWave6Laminate("main_wing", composites.NewQuasiIsotropicLaminate("projB_lam", "CFK_T700_UD", nil))

	mC, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	if err := ctrl.SetModel(mC); err != nil {
		t.Fatalf("SetModel(Project C): %v", err)
	}
	if curW4, ok := wave4AppStore.Load(ctrl); ok && curW4 == prevW4B {
		t.Fatalf("wave4AppStore Project B pointer leaked across SetModel")
	}
	if _, ok := wave5AppStore.Load(ctrl); ok {
		t.Fatalf("wave5AppStore entry leaked across SetModel")
	}
	if _, ok := wave6AppStore.Load(ctrl); ok {
		t.Fatalf("wave6AppStore entry leaked across SetModel")
	}
	if len(ctrl.Wave4Fairings()) != 0 || ctrl.Wave5StagingConfig() != nil {
		t.Fatalf("Project B Wave 4/5 state leaked across SetModel")
	}
	if lam, _ := ctrl.Wave6Laminate("main_wing"); lam.ID == "projB_lam" {
		t.Fatalf("Project B Wave 6 laminate leaked across SetModel")
	}
}

// TestApplyParentingAttachmentsPreservesUndoStack verifies that ApplyParentingAttachments
// commits via a reversible model.Command instead of calling SetModel, so prior Undo
// entries survive and can be undone cleanly.
func TestApplyParentingAttachmentsPreservesUndoStack(t *testing.T) {
	ctrl := newWave72TestController(t)
	origName := ctrl.Store.Snapshot().Meta.Name

	// Push a prior edit onto undoStack.
	err := ctrl.CommitEditInteractive(&model.FuncCommand{
		CmdID: "test.rename",
		Desc:  "Rename aircraft before parenting",
		DoFn: func(m *model.AircraftModel) error {
			m.Meta.Name = "Pre-Parenting Name"
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Meta.Name = origName
			return nil
		},
	})
	if err != nil {
		t.Fatalf("CommitEditInteractive(prior): %v", err)
	}
	if ctrl.UndoDepth() != 1 {
		t.Fatalf("expected UndoDepth=1 before parenting, got %d", ctrl.UndoDepth())
	}

	snap := ctrl.Store.Snapshot()
	if len(snap.Geometry.Wings) == 0 || len(snap.Geometry.Fuselages) == 0 {
		t.Fatalf("expected Ref1C172 to have wings and fuselages")
	}
	wingID := snap.Geometry.Wings[0].ID
	fusID := snap.Geometry.Fuselages[0].ID
	origWingOrigin := snap.Geometry.Wings[0].OriginCAD

	resolved, err := ctrl.ApplyParentingAttachments([]parenting.AttachmentSpec{
		{
			ChildID:   wingID,
			ParentID:  fusID,
			Mode:      parenting.AttachRelative,
			OffsetCAD: math3d.Vec3{X: 0.75, Y: 0.0, Z: 0.35},
		},
	})
	if err != nil {
		t.Fatalf("ApplyParentingAttachments: %v", err)
	}
	if resolved == nil {
		t.Fatalf("expected non-nil ResolvedHierarchy")
	}

	// Prior undo entry MUST survive!
	if ctrl.UndoDepth() != 2 {
		t.Fatalf("ApplyParentingAttachments wiped undoStack: got UndoDepth=%d want 2", ctrl.UndoDepth())
	}
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after ApplyParentingAttachments")
	}

	// Undo parenting -> wing returns to origWingOrigin, prior rename remains.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(parenting): %v", err)
	}
	afterUndo1 := ctrl.Store.Snapshot()
	if afterUndo1.Meta.Name != "Pre-Parenting Name" {
		t.Fatalf("expected prior edit to remain after undoing parenting, got %q", afterUndo1.Meta.Name)
	}
	if afterUndo1.Geometry.Wings[0].OriginCAD != origWingOrigin {
		t.Fatalf("expected wing origin restored to %+v, got %+v", origWingOrigin, afterUndo1.Geometry.Wings[0].OriginCAD)
	}

	// Undo prior rename -> original name restored.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(prior): %v", err)
	}
	if got := ctrl.Store.Snapshot().Meta.Name; got != origName {
		t.Fatalf("expected original name %q after second undo, got %q", origName, got)
	}
}

// TestWave6LaminateMixerAndEnvelopeUndoRedoDirty verifies Undo/Redo and Dirty() == true
// for SetWave6Laminate, SetWave6MixerConfig, and the exported ReferenceEnvelope undo helpers.
func TestWave6LaminateMixerAndEnvelopeUndoRedoDirty(t *testing.T) {
	ctrl := newWave72TestController(t)
	ctrl.MarkSaved()
	if ctrl.Dirty() {
		t.Fatalf("expected clean state after MarkSaved")
	}

	// 1. SetWave6Laminate
	origLam, ok := ctrl.Wave6Laminate("main_wing")
	if !ok {
		t.Fatalf("expected default main_wing laminate")
	}
	customLam := composites.NewQuasiIsotropicLaminate("lam_undo_test", "CFK_T700_UD", nil)
	ctrl.SetWave6Laminate("main_wing", customLam)
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after SetWave6Laminate")
	}
	if ctrl.UndoDepth() != 1 {
		t.Fatalf("expected UndoDepth=1 after SetWave6Laminate, got %d", ctrl.UndoDepth())
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(laminate): %v", err)
	}
	if got, _ := ctrl.Wave6Laminate("main_wing"); got.ID != origLam.ID {
		t.Fatalf("UndoAny did not restore laminate: got %q want %q", got.ID, origLam.ID)
	}
	if ctrl.Dirty() {
		t.Fatalf("expected Dirty() == false after undoing back to savedRev")
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("RedoAny(laminate): %v", err)
	}
	if got, _ := ctrl.Wave6Laminate("main_wing"); got.ID != "lam_undo_test" {
		t.Fatalf("RedoAny did not reapply laminate: got %q", got.ID)
	}
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after RedoAny(laminate)")
	}

	// 2. SetWave6MixerConfig
	ctrl.MarkSaved()
	origMix := ctrl.Wave6MixerConfig()
	nextMix := origMix
	nextMix.AileronDifferential = 0.48
	if err := ctrl.SetWave6MixerConfig(nextMix); err != nil {
		t.Fatalf("SetWave6MixerConfig: %v", err)
	}
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after SetWave6MixerConfig")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(mixer): %v", err)
	}
	if got := ctrl.Wave6MixerConfig(); got.AileronDifferential != origMix.AileronDifferential {
		t.Fatalf("UndoAny did not restore mixer: got %v want %v", got.AileronDifferential, origMix.AileronDifferential)
	}
	if ctrl.Dirty() {
		t.Fatalf("expected Dirty() == false after undoing mixer edit")
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("RedoAny(mixer): %v", err)
	}
	if got := ctrl.Wave6MixerConfig(); got.AileronDifferential != 0.48 {
		t.Fatalf("RedoAny did not reapply mixer: got %v", got.AileronDifferential)
	}
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after RedoAny(mixer)")
	}

	// 3. ReferenceEnvelope undo helpers
	ctrl.MarkSaved()
	env := &cadimport.ReferenceEnvelope{
		ID:   "env_undo_1",
		Name: "Battery Keep-In",
		Kind: cadimport.EnvelopeKeepIn,
	}
	ctrl.AddReferenceEnvelopeUndoable(env)
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after AddReferenceEnvelopeUndoable")
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 1 {
		t.Fatalf("expected 1 envelope after AddReferenceEnvelopeUndoable")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(add envelope): %v", err)
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 0 {
		t.Fatalf("expected 0 envelopes after UndoAny(add envelope)")
	}
	if ctrl.Dirty() {
		t.Fatalf("expected Dirty() == false after undoing envelope add")
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("RedoAny(add envelope): %v", err)
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 1 {
		t.Fatalf("expected 1 envelope after RedoAny(add envelope)")
	}

	if !ctrl.RemoveReferenceEnvelopeUndoable("env_undo_1") {
		t.Fatalf("expected RemoveReferenceEnvelopeUndoable to return true")
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 0 {
		t.Fatalf("expected 0 envelopes after RemoveReferenceEnvelopeUndoable")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(remove envelope): %v", err)
	}
	if envs := ctrl.ReferenceEnvelopesSnapshot(); len(envs) != 1 || envs[0].ID != "env_undo_1" {
		t.Fatalf("expected envelope restored after UndoAny(remove envelope), got %+v", envs)
	}

	// 4. Concurrent -race check across Wave 4-6 accessors and bundle serialization.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = ctrl.BuildProjectBundle()
			_ = ctrl.Wave4Fairings()
			_ = ctrl.Wave5EquationsSnapshot()
			_ = ctrl.Wave6MixerConfig()
			_, _ = ctrl.Wave6Laminate("main_wing")
		}()
	}
	wg.Wait()
}

// TestStage2CrossBlobCadInteropZeroLeakAndEquationsUndo verifies Stage-2 Seam A
// (ClearCadInteropStore in clearWave46Stores) and Seam B (ApplyParametricEquations
// Undo preservation + direct Add/RemoveReferenceEnvelope Undo/Redo + Dirty).
func TestStage2CrossBlobCadInteropZeroLeakAndEquationsUndo(t *testing.T) {
	ctrl := newWave72TestController(t)

	// Seam A: Populate cadInteropStore via AddReferenceEnvelope, then switch projects.
	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{
		ID:   "stage2_env_a",
		Name: "Project A CAD Envelope",
		Kind: cadimport.EnvelopeKeepOut,
	})
	if _, ok := cadInteropStore.Load(ctrl); !ok {
		t.Fatalf("expected cadInteropStore entry after AddReferenceEnvelope")
	}

	mB, err := refdata.Ref4HALE()
	if err != nil {
		t.Fatalf("Ref4HALE: %v", err)
	}
	if err := ctrl.SetModel(mB); err != nil {
		t.Fatalf("SetModel(mB): %v", err)
	}
	if _, ok := cadInteropStore.Load(ctrl); ok {
		t.Fatalf("cadInteropStore leaked across SetModel")
	}

	// Seam B1: Direct AddReferenceEnvelope & RemoveReferenceEnvelope Undo/Redo + Dirty.
	ctrl.MarkSaved()
	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{
		ID:   "stage2_env_b",
		Name: "Direct Undo Envelope",
		Kind: cadimport.EnvelopeKeepIn,
	})
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after direct AddReferenceEnvelope")
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 1 {
		t.Fatalf("expected 1 envelope after direct AddReferenceEnvelope")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(direct AddReferenceEnvelope): %v", err)
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 0 {
		t.Fatalf("expected 0 envelopes after UndoAny")
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("RedoAny(direct AddReferenceEnvelope): %v", err)
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 1 {
		t.Fatalf("expected 1 envelope after RedoAny")
	}
	if !ctrl.RemoveReferenceEnvelope("stage2_env_b") {
		t.Fatalf("expected direct RemoveReferenceEnvelope to return true")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(direct RemoveReferenceEnvelope): %v", err)
	}
	if envs := ctrl.ReferenceEnvelopesSnapshot(); len(envs) != 1 || envs[0].ID != "stage2_env_b" {
		t.Fatalf("expected stage2_env_b restored after UndoAny, got %+v", envs)
	}

	// Seam B2: ApplyParametricEquations preserves prior Undo entries.
	origName := ctrl.Store.Snapshot().Meta.Name
	if err := ctrl.CommitEditInteractive(&model.FuncCommand{
		CmdID: "stage2.pre_eq_rename",
		Desc:  "Rename before equations",
		DoFn: func(m *model.AircraftModel) error {
			m.Meta.Name = "Pre-Equation Name"
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Meta.Name = origName
			return nil
		},
	}); err != nil {
		t.Fatalf("CommitEditInteractive(prior): %v", err)
	}
	if err := ctrl.SetWave5EquationVariable("target_sref", 24.5); err != nil {
		t.Fatalf("SetWave5EquationVariable: %v", err)
	}
	if err := ctrl.BindWave5Equation("target_sref", "ref.s_ref"); err != nil {
		t.Fatalf("BindWave5Equation: %v", err)
	}
	depthBefore := ctrl.UndoDepth()
	if _, err := ctrl.ApplyParametricEquations(nil); err != nil {
		t.Fatalf("ApplyParametricEquations: %v", err)
	}
	if ctrl.UndoDepth() != depthBefore+1 {
		t.Fatalf("ApplyParametricEquations wiped undoStack: got %d want %d", ctrl.UndoDepth(), depthBefore+1)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(ApplyParametricEquations): %v", err)
	}
	if got := ctrl.Store.Snapshot().Meta.Name; got != "Pre-Equation Name" {
		t.Fatalf("expected prior edit preserved after undoing equations, got %q", got)
	}
	// Undo BindWave5Equation + SetWave5EquationVariable + prior rename.
	for _, step := range []string{"BindWave5Equation", "SetWave5EquationVariable", "prior rename"} {
		if err := ctrl.UndoAny(); err != nil {
			t.Fatalf("UndoAny(%s): %v", step, err)
		}
	}
	if got := ctrl.Store.Snapshot().Meta.Name; got != origName {
		t.Fatalf("expected origName %q restored after second undo, got %q", origName, got)
	}
}
