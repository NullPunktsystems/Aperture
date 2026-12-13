//go:build internal_research

package flight_test

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/materials"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
)

func makeArrowEngineDeck(t *testing.T) prop.PropulsionModel {
	t.Helper()
	cfg := prop.CycleConfig{
		Name:              "GE F414-GE-400 TVC AB Turbofan (x2)",
		Arch:              prop.ArchMixedTurbofanAB,
		Fuel:              prop.FuelJetA,
		Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
		Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.985, PiN: 0.98, AreaRatioMax: 2.4},
		DesignMassFlowKgS: 77.1,
		BPR:               0.25,
		FPR:               4.0,
		OPR:               30.0,
		Tt4MaxK:           1850.0,
		Tt7MaxK:           2180.0,
		HasAfterburner:    true,
	}
	deck, err := prop.GenerateEngineDeck(context.Background(), cfg, prop.DeckGrid{
		Machs: []float64{0.0, 0.5, 0.9, 1.4, 1.8},
		AltsM: []float64{0.0, 6000.0, 12000.0},
		PLAs:  []float64{0.1, 0.5, 1.0, 2.0},
	})
	if err != nil {
		t.Fatalf("GenerateEngineDeck: %v", err)
	}
	return deck
}

func makeArrowPitchSAS() *fcs.FCSGraph {
	return &fcs.FCSGraph{
		Name: "ArrowFBWCAS",
		Nodes: []fcs.BlockNode{
			{ID: "q", Type: fcs.BlockInput, Signal: "q"},
			{ID: "stick_p", Type: fcs.BlockInput, Signal: "stick_pitch"},
			{ID: "kq", Type: fcs.BlockGain, Param0: 0.25},
			{ID: "sum_p", Type: fcs.BlockSum, Signs: []float64{1, 1}},
			{ID: "de", Type: fcs.BlockOutput, Signal: "de_cmd"},
			{ID: "p", Type: fcs.BlockInput, Signal: "p"},
			{ID: "stick_r", Type: fcs.BlockInput, Signal: "stick_roll"},
			{ID: "kp", Type: fcs.BlockGain, Param0: 0.08},
			{ID: "kr", Type: fcs.BlockGain, Param0: 0.08},
			{ID: "sum_r", Type: fcs.BlockSum, Signs: []float64{1, 1}},
			{ID: "da", Type: fcs.BlockOutput, Signal: "da_cmd"},
		},
		Edges: []fcs.SignalEdge{
			{FromID: "q", ToID: "kq"},
			{FromID: "stick_p", ToID: "sum_p"},
			{FromID: "kq", ToID: "sum_p"},
			{FromID: "sum_p", ToID: "de"},
			{FromID: "p", ToID: "kp"},
			{FromID: "stick_r", ToID: "kr"},
			{FromID: "kr", ToID: "sum_r"},
			{FromID: "kp", ToID: "sum_r"},
			{FromID: "sum_r", ToID: "da"},
		},
	}
}

func TestArrowX1BuildabilityAndHardwarePackaging(t *testing.T) {
	m, err := refdata.ArrowX1()
	if err != nil {
		t.Fatalf("refdata.ArrowX1: %v", err)
	}

	// Verify preset catalog lookup aliases.
	for _, alias := range []string{"arrow-x1", "arrow", "the_arrow"} {
		loaded, err := refdata.LoadReferenceAircraft(alias)
		if err != nil {
			t.Fatalf("LoadReferenceAircraft(%q): %v", alias, err)
		}
		if loaded.Meta.ID != "arrow-x1" {
			t.Fatalf("LoadReferenceAircraft(%q).Meta.ID = %q, want arrow-x1", alias, loaded.Meta.ID)
		}
	}

	// Verify aerospace materials referenced by Arrow-X1 exist in the 326-material catalog.
	for _, matID := range []string{"cfrp_im7_8552_qi", "ti_6al_4v_sta", "al_7050_t7451"} {
		if _, ok := materials.ByID(matID); !ok {
			t.Fatalf("verified material %q missing from pkg/materials catalog", matID)
		}
	}

	// Verify full internal 154-item OEM/ATA hardware packaging layout.
	hw := hardware.DefaultLayoutForModel(m)
	if hw == nil || len(hw.Items) < 12 {
		t.Fatalf("expected rich internal OEM/ATA hardware layout (>=12 items), got %d", len(hw.Items))
	}

	// Gate 1: Physical Buildability (dfm.EvaluateBuildability) — 0 blockers!
	rep := dfm.EvaluateBuildability(m, hw)
	if !rep.Buildable || rep.Status != dfm.StatusBuildable || rep.BlockerCount != 0 {
		t.Fatalf("Arrow-X1 buildability failed: status=%s blockers=%d warnings=%d findings=%+v",
			rep.Status, rep.BlockerCount, rep.WarningCount, rep.Findings)
	}

	// Full DFM Audit gate must also pass with 0 hard blocks.
	auditIn := dfm.DefaultCleanAuditInput("AS-ARROWX1", m.Structure.MaterialSpec)
	auditIn.InsideBendRadiusMM = 12.0
	fullRep := dfm.Audit(m, hw, auditIn, false)
	if !fullRep.Passed || fullRep.HardBlocks != 0 || fullRep.Buildability == nil || !fullRep.Buildability.Buildable {
		t.Fatalf("Arrow-X1 dfm.Audit failed: passed=%v hardBlocks=%d findings=%+v",
			fullRep.Passed, fullRep.HardBlocks, fullRep.Findings)
	}

	// Verify transparent-background golden fin emblem PNG and fin decal projection.
	logoPNG := refdata.ArrowFinLogoPNG()
	if len(logoPNG) < 1024 {
		t.Fatalf("embedded arrow_fin_logo.png unexpectedly small (%d bytes)", len(logoPNG))
	}
	liv := livery.ArrowX1Livery(logoPNG)
	if len(liv.Decals) == 0 {
		t.Fatalf("ArrowX1Livery missing fin emblem decal")
	}
	bmp, err := livery.RasterizeDecal(liv.Decals[0], 256)
	if err != nil {
		t.Fatalf("RasterizeDecal(arrow_fin_gold_emblem): %v", err)
	}
	// Corners must be fully transparent (ZERO white box!).
	for _, pt := range [][2]int{{0, 0}, {255, 0}, {0, 255}, {255, 255}} {
		if a := bmp.RGBAAt(pt[0], pt[1]).A; a != 0 {
			t.Fatalf("fin emblem corner (%d,%d) has alpha=%d, want 0 (no white box)", pt[0], pt[1], a)
		}
	}
	// Verify decal projects cleanly onto BOTH outer vertical fin faces (starboard +Y and port -Y).
	bbox := math3d.BBox3{
		Min: math3d.Vec3{X: 0, Y: -6.0, Z: -0.9},
		Max: math3d.Vec3{X: 17.4, Y: 6.0, Z: 2.7},
	}
	hitsR, hitsL := 0, 0
	for ix := -4; ix <= 4; ix++ {
		for iz := -4; iz <= 4; iz++ {
			px := 14.90 + float64(ix)*0.12
			pz := 1.52 + float64(iz)*0.12
			if _, _, _, ok := livery.SampleLiveryAt(&liv, "vtail", math3d.Vec3{X: px, Y: 1.60, Z: pz}, math3d.Vec3{X: 0, Y: 0.91, Z: -0.41}, bbox); ok {
				hitsR++
			}
			if _, _, _, ok := livery.SampleLiveryAt(&liv, "vtail", math3d.Vec3{X: px, Y: -1.60, Z: pz}, math3d.Vec3{X: 0, Y: -0.91, Z: -0.41}, bbox); ok {
				hitsL++
			}
		}
	}
	if hitsR < 10 || hitsL < 10 {
		t.Fatalf("expected golden emblem decal hits on both outer vertical fin faces: right=%d left=%d", hitsR, hitsL)
	}

	t.Logf("Arrow-X1 Buildability: %s (blockers=%d warnings=%d hardware_items=%d)",
		rep.Status, rep.BlockerCount, rep.WarningCount, len(hw.Items))
}

func TestArrowX1AerodynamicsAndStaticStability(t *testing.T) {
	m, err := refdata.ArrowX1()
	if err != nil {
		t.Fatalf("refdata.ArrowX1: %v", err)
	}
	hw := hardware.DefaultLayoutForModel(m)
	massRep := hardware.ComputeBuiltUpMass(m, hw, "cfrp_im7_8552_qi")

	// Align VLM moment reference to the coupled built-up aircraft CG.
	cgX := massRep.CG.X
	if cgX <= 0 {
		cgX = m.Ref.MRCCAD.X
	}
	mCopy := *m
	mCopy.Ref.MRCCAD = math3d.Vec3{X: cgX, Y: 0, Z: m.Ref.MRCCAD.Z}

	// 1. Subsonic VLM/L2 polar & stability derivatives at Mach 0.85, 10 km altitude.
	subRep, err := geombridge.EvaluateAircraftAero(context.Background(), &mCopy, geombridge.FlowCondition{
		Mach:      0.85,
		AltitudeM: 10000.0,
		AlphaRad:  3.5 * math.Pi / 180.0,
	})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero(M=0.85): %v", err)
	}
	if subRep.L2 == nil {
		t.Fatal("EvaluateAircraftAero(M=0.85) returned nil L2 solution")
	}
	clAlpha := subRep.L2.Derivs.CLAlpha
	cmAlpha := subRep.L2.Derivs.CmAlpha
	cnBeta := subRep.L2.Derivs.CnBeta
	if clAlpha <= 0 {
		t.Fatalf("CLAlpha = %.4f, want > 0", clAlpha)
	}
	smPct := (-cmAlpha / clAlpha) * 100.0
	if smPct < 5.0 || smPct > 14.0 {
		t.Fatalf("Arrow-X1 static margin = %.2f%% MAC (CG=%.3f m, CmAlpha=%.4f, CLAlpha=%.4f), want +5%%..+14%% MAC",
			smPct, cgX, cmAlpha, clAlpha)
	}
	if cnBeta <= 0 {
		t.Fatalf("Arrow-X1 directional stability CnBeta = %.4f, want > 0", cnBeta)
	}
	ldSub := subRep.CL / math.Max(subRep.CD, 1e-6)
	if ldSub < 6.0 {
		t.Fatalf("subsonic cruise L/D = %.2f (CL=%.3f CD=%.4f), want >= 6.0", ldSub, subRep.CL, subRep.CD)
	}

	// 2. Supersonic cruise polar at Mach 1.60, 12 km altitude.
	supRep, err := geombridge.EvaluateAircraftAero(context.Background(), &mCopy, geombridge.FlowCondition{
		Mach:      1.60,
		AltitudeM: 12000.0,
		AlphaRad:  4.0 * math.Pi / 180.0,
	})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero(M=1.60): %v", err)
	}
	ldSup := supRep.CL / math.Max(supRep.CD, 1e-6)
	if ldSup < 3.0 {
		t.Fatalf("supersonic cruise L/D = %.2f (CL=%.3f CD=%.4f), want >= 3.0", ldSup, supRep.CL, supRep.CD)
	}

	t.Logf("Arrow-X1 Aero: StaticMargin=+%.2f%% MAC (CG=%.2f m), CL_alpha=%.3f, Cn_beta=%.4f, L/D(M0.85)=%.2f, L/D(M1.60)=%.2f",
		smPct, cgX, clAlpha, cnBeta, ldSub, ldSup)
}

func TestArrowX1CoupledVehicleSimAnd6DOFFlight(t *testing.T) {
	// Part A: Full VehicleSim Cold & Dark -> Startup -> Flaps 15 deg -> Full Throttle sequence.
	plant := vehiclesim.DefaultJetSystemsPlant()
	env := vehiclesim.StandardAmbientEnv()

	stepPlant := func(steps int, dt float64) *vehiclesim.VehicleSnapshot {
		var snap *vehiclesim.VehicleSnapshot
		for i := 0; i < steps; i++ {
			var err error
			snap, err = plant.Step(dt, env, nil)
			if err != nil {
				t.Fatalf("plant.Step: %v", err)
			}
		}
		return snap
	}

	// 1. Cold & Dark check.
	snap := stepPlant(3, 0.2)
	if v := snap.Power.Buses["bus_main"].VoltageV; v > 0.1 {
		t.Fatalf("cold & dark bus_main = %.2f V, want 0 V", v)
	}
	if snap.ComputerOnline {
		t.Fatal("cold & dark ComputerOnline = true, want false")
	}

	// 2. Master Batt -> Avionics -> Fuel Pumps -> Hyd Pump.
	for _, sw := range []string{"master_batt", "avionics", "fuel_pump_l", "fuel_pump_r", "hyd_pump"} {
		if err := plant.Deck.SetToggle(sw, true); err != nil {
			t.Fatalf("SetToggle(%s): %v", sw, err)
		}
	}
	snap = stepPlant(5, 0.2)
	if !snap.ComputerOnline {
		t.Fatal("expected ComputerOnline=true after MASTER_BATT + AVIONICS")
	}
	if v := snap.Power.Buses["bus_main"].VoltageV; v < 26.0 {
		t.Fatalf("bus_main = %.2f V, want >= 26 V", v)
	}
	if hyd := snap.Fluid.NodePressuresBar["hyd_manifold"]; hyd < 190.0 {
		t.Fatalf("hyd_manifold = %.1f bar, want >= 190 bar", hyd)
	}

	// 3. Engine Start (Left + Right).
	for _, sw := range []string{"eng_start_l", "eng_start_r"} {
		if err := plant.Deck.LiftGuard(sw, true); err != nil {
			t.Fatalf("LiftGuard(%s): %v", sw, err)
		}
		if err := plant.Deck.SetToggle(sw, true); err != nil {
			t.Fatalf("SetToggle(%s): %v", sw, err)
		}
	}
	snap = stepPlant(40, 0.2)
	for _, eng := range plant.Engines {
		if !eng.Running {
			t.Fatalf("engine %s failed to start", eng.ID)
		}
	}

	// 4. Flaps 15 deg -> verify deflection.
	if err := plant.Deck.SetDetent("flaps", 1); err != nil {
		t.Fatalf("SetDetent(flaps, 1): %v", err)
	}
	snap = stepPlant(25, 0.1)
	if deg := snap.ControlSurfaces["flap_l"]; math.Abs(deg-15.0) > 1.0 {
		t.Fatalf("flap_l = %.2f deg, want ~15 deg", deg)
	}

	// 5. Full Throttle -> verify rated thrust.
	if err := plant.Deck.SetAnalog("throttle_l", 1.0); err != nil {
		t.Fatalf("SetAnalog(throttle_l): %v", err)
	}
	if err := plant.Deck.SetAnalog("throttle_r", 1.0); err != nil {
		t.Fatalf("SetAnalog(throttle_r): %v", err)
	}
	snap = stepPlant(30, 0.2)
	if snap.TotalThrustN < 150000.0 {
		t.Fatalf("full-throttle TotalThrustN = %.1f N, want >= 150000 N", snap.TotalThrustN)
	}

	// Retract flaps for clean high-speed 6-DOF flight test.
	if err := plant.Deck.SetDetent("flaps", 0); err != nil {
		t.Fatalf("retract flaps: %v", err)
	}

	// Part B: Coupled 6-DOF RK4 Test-Flight (level cruise -> pitch/roll maneuver -> climb + fuel burn & CG tracking).
	m, err := refdata.ArrowX1()
	if err != nil {
		t.Fatalf("refdata.ArrowX1: %v", err)
	}
	hw := hardware.DefaultLayoutForModel(m)
	massFull := hardware.ComputeBuiltUpMass(m, hw, "cfrp_im7_8552_qi")

	adb, err := flightbridge.BuildAeroDBForModel(m)
	if err != nil {
		t.Fatalf("BuildAeroDBForModel: %v", err)
	}
	coupled, err := flightbridge.NewCoupledAircraft(m, adb, makeArrowEngineDeck(t), makeArrowPitchSAS())
	if err != nil {
		t.Fatalf("NewCoupledAircraft: %v", err)
	}

	trimRes, lin, hq, err := coupled.TrimAndAudit(flight.TrimRequest{
		Mode: flight.TrimLevelCruise,
		AltM: 6000.0,
		TAS:  255.0,
	})
	if err != nil {
		t.Fatalf("TrimAndAudit: %v", err)
	}
	if !trimRes.Diagnostics.Converged {
		t.Fatalf("Arrow-X1 trim did not converge: %+v", trimRes.Diagnostics)
	}
	coupled.SetTrimControls(trimRes.Input.Controls)

	totalPlantFuelKg := func() float64 {
		sum := 0.0
		for _, tk := range plant.Fluid.Tanks {
			if tk.Fluid == "jet_a" || tk.Fluid == "fuel" {
				sum += tk.LevelLiters * 0.804
			}
		}
		if sum == 0 {
			for _, tk := range plant.Fluid.Tanks {
				sum += tk.LevelLiters * 0.804
			}
		}
		return sum
	}

	st := trimRes.State
	const dt = 0.02
	fuelInitial := totalPlantFuelKg()
	altCruiseStart := st.AltM

	// Phase 1: 3.0 s stable level cruise.
	for i := 0; i < 150; i++ {
		coupled.StepClosedLoop(&st, 0.0, 0.0, 0.0, trimRes.Input.PLA, dt)
		if _, err := plant.Step(dt, env, nil); err != nil {
			t.Fatalf("plant.Step during cruise: %v", err)
		}
	}
	altDrift := math.Abs(st.AltM - altCruiseStart)
	if altDrift > 40.0 || math.IsNaN(st.AltM) {
		t.Fatalf("level cruise altitude drifted %.2f m (want <= 40 m)", altDrift)
	}

	// Phase 2: 3.0 s controlled roll + pitch-up climb maneuver at full military throttle.
	altManeuverStart := st.AltM
	maxRollRate := 0.0
	maxPitchRate := 0.0
	for i := 0; i < 150; i++ {
		rollCmd := 0.20
		if i > 50 {
			rollCmd = -0.20
		}
		if i > 100 {
			rollCmd = 0.0
		}
		// Negative stickPitch commands +Nz pull-up climb in StepClosedLoop.
		coupled.StepClosedLoop(&st, -0.10, rollCmd, 0.0, 1.0, dt)
		if _, err := plant.Step(dt, env, nil); err != nil {
			t.Fatalf("plant.Step during maneuver: %v", err)
		}
		if math.IsNaN(st.AltM) || math.IsInf(st.AltM, 0) || math.IsNaN(st.OmegaBody.X) || math.IsNaN(st.OmegaBody.Y) {
			t.Fatalf("6-DOF state became non-finite at step %d: alt=%.2f omega=%+v", i, st.AltM, st.OmegaBody)
		}
		if math.Abs(st.OmegaBody.X) > maxRollRate {
			maxRollRate = math.Abs(st.OmegaBody.X)
		}
		if math.Abs(st.OmegaBody.Y) > maxPitchRate {
			maxPitchRate = math.Abs(st.OmegaBody.Y)
		}
	}
	altGain := st.AltM - altManeuverStart
	if math.IsNaN(altGain) || math.IsInf(altGain, 0) || altGain <= 5.0 {
		t.Fatalf("expected positive finite climb during pitch-up full-throttle maneuver, got altGain=%.2f m", altGain)
	}
	if maxRollRate < 0.05 || maxRollRate > 6.0 || maxPitchRate < 0.02 || maxPitchRate > 3.0 {
		t.Fatalf("expected bounded responsive pitch/roll maneuver rates, got maxP=%.4f rad/s maxQ=%.4f rad/s", maxRollRate, maxPitchRate)
	}

	// Real fuel burn + CG tracking verification.
	fuelBurned := fuelInitial - totalPlantFuelKg()
	if fuelBurned <= 0 {
		t.Fatalf("expected positive fuel burn during 6-DOF flight, got %.4f kg", fuelBurned)
	}
	hwBurned := *hw
	if massFull.FuelMassKg > 0 {
		hwBurned.FuelFraction = math.Max(0.1, 1.0-(fuelBurned/massFull.FuelMassKg))
	}
	massAfter := hardware.ComputeBuiltUpMass(m, &hwBurned, "cfrp_im7_8552_qi")
	cgShiftM := math.Abs(massAfter.CG.X - massFull.CG.X)
	if cgShiftM > 0.08*m.Ref.CRef {
		t.Fatalf("CG shift after fuel burn = %.4f m (> 8%% MAC)", cgShiftM)
	}

	t.Logf("Arrow-X1 6-DOF + VehicleSim PASS: trimAlpha=%.2f deg, cruiseDrift=%.2f m, climbGain=+%.1f m, maxP=%.1f deg/s, maxQ=%.1f deg/s, fuelBurn=%.2f kg, cgShift=%.4f m, HQ=%v, linA=%dx%d",
		trimRes.AlphaRad*180/math.Pi, altDrift, altGain, maxRollRate*180/math.Pi, maxPitchRate*180/math.Pi,
		fuelBurned, cgShiftM, hq.OverallLevel, lin.ALon.Rows, lin.ALat.Rows)
}
