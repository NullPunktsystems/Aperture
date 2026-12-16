package bridge

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func makeDeckForClass(t *testing.T, class string) prop.PropulsionModel {
	t.Helper()
	var cfg prop.CycleConfig
	switch class {
	case "fighter":
		cfg = prop.CycleConfig{
			Name: "F100-PW-229", Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.3},
			DesignMassFlowKgS: 112.0, BPR: 0.36, FPR: 3.8, OPR: 30.0,
			Tt4MaxK: 1750.0, Tt7MaxK: 2150.0, HasAfterburner: true,
		}
	case "airliner":
		cfg = prop.CycleConfig{
			Name: "4xJT9D-747", Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
			DesignMassFlowKgS: 2720.0, BPR: 5.0, FPR: 1.6, OPR: 28.0, Tt4MaxK: 1600.0,
			TotalAircraft: true,
		}
	default:
		cfg = prop.CycleConfig{
			Name: "GA-Prop-Eq", Arch: prop.ArchTurboprop, Fuel: prop.FuelAvGas,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
			DesignMassFlowKgS: 1.8, OPR: 6.5, Tt4MaxK: 1180.0, PropEta: 0.80,
		}
	}
	plas := []float64{0.1, 0.5, 1.0}
	if cfg.HasAfterburner {
		plas = []float64{0.1, 0.5, 1.0, 2.0}
	}
	deck, err := prop.GenerateEngineDeck(context.Background(), cfg, prop.DeckGrid{
		Machs: []float64{0.0, 0.5, 1.0, 1.8},
		AltsM: []float64{0.0, 6000.0, 12000.0},
		PLAs:  plas,
	})
	if err != nil {
		t.Fatalf("GenerateEngineDeck(%s): %v", class, err)
	}
	return deck
}

func makePitchDamperGraph() *fcs.FCSGraph {
	return &fcs.FCSGraph{
		Name: "PitchSAS",
		Nodes: []fcs.BlockNode{
			{ID: "q", Type: fcs.BlockInput, Signal: "q"},
			{ID: "stick", Type: fcs.BlockInput, Signal: "stick_pitch"},
			{ID: "kq", Type: fcs.BlockGain, Param0: 0.25},
			{ID: "sum", Type: fcs.BlockSum, Signs: []float64{1, 1}},
			{ID: "de", Type: fcs.BlockOutput, Signal: "de_cmd"},
		},
		Edges: []fcs.SignalEdge{
			{FromID: "q", ToID: "kq"},
			{FromID: "stick", ToID: "sum"},
			{FromID: "kq", ToID: "sum"},
			{FromID: "sum", ToID: "de"},
		},
	}
}

func TestCoupledRef1Ref2Ref3TrimEigenmodesMissionEM(t *testing.T) {
	cases := []struct {
		name    string
		builder func() (*flight.TrimRequest, func() (*CoupledAircraft, error))
		checkEM bool
	}{
		{
			name: "Ref1C172",
			builder: func() (*flight.TrimRequest, func() (*CoupledAircraft, error)) {
				return &flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 55.0, AltM: 1500.0},
					func() (*CoupledAircraft, error) {
						m, err := refdata.Ref1C172()
						if err != nil {
							return nil, err
						}
						adb, err := BuildAeroDBForModel(m)
						if err != nil {
							return nil, err
						}
						return NewCoupledAircraft(m, adb, makeDeckForClass(t, "ga"), makePitchDamperGraph())
					}
			},
		},
		{
			name: "Ref2B747",
			builder: func() (*flight.TrimRequest, func() (*CoupledAircraft, error)) {
				return &flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 236.0, AltM: 10668.0},
					func() (*CoupledAircraft, error) {
						m, err := refdata.Ref2B747()
						if err != nil {
							return nil, err
						}
						adb, err := BuildAeroDBForModel(m)
						if err != nil {
							return nil, err
						}
						return NewCoupledAircraft(m, adb, makeDeckForClass(t, "airliner"), makePitchDamperGraph())
					}
			},
		},
		{
			name:    "Ref3F16",
			checkEM: true,
			builder: func() (*flight.TrimRequest, func() (*CoupledAircraft, error)) {
				return &flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 245.0, AltM: 6096.0},
					func() (*CoupledAircraft, error) {
						m, err := refdata.Ref3F16()
						if err != nil {
							return nil, err
						}
						adb, err := BuildAeroDBForModel(m)
						if err != nil {
							return nil, err
						}
						return NewCoupledAircraft(m, adb, makeDeckForClass(t, "fighter"), makePitchDamperGraph())
					}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, build := tc.builder()
			ca, err := build()
			if err != nil {
				if strings.Contains(err.Error(), "commercial build") {
					t.Skipf("preset unavailable in commercial build: %v", err)
				}
				t.Fatalf("NewCoupledAircraft: %v", err)
			}
			ca.Sim.Flags.FlatEarth = true
			ca.Sim.Flags.DisableEarthRotation = true

			tr, lm, hq, err := ca.TrimAndAudit(*req)
			if err != nil {
				t.Fatalf("TrimAndAudit: %v", err)
			}
			if !tr.Diagnostics.Converged || lm.A.Rows != 12 || len(hq.Modes) < 4 {
				t.Fatalf("unexpected trim/HQ: converged=%v res=%.2e modes=%d",
					tr.Diagnostics.Converged, tr.Diagnostics.FinalResidual, len(hq.Modes))
			}

			// Closed-loop 6-DOF integration with real ISA + Dryden turbulence + compiled FCS.
			ca.Atmo.Turb = atmo.NewTurbulence(atmo.TurbulenceConfig{Model: atmo.TurbDryden, Severity: 0, Seed: 77})
			st := tr.State
			for i := 0; i < 50; i++ {
				ca.StepClosedLoop(&st, 0, 0, 0, tr.Input.PLA, 0.01)
			}
			if math.IsNaN(st.AltM) || math.Abs(st.Quat.Norm()-1.0) > 1e-12 {
				t.Fatalf("closed-loop state diverged: alt=%.2f qNorm=%.14f", st.AltM, st.Quat.Norm())
			}

			// Coupled mission profile using real AeroDB + EngineDeck.
			pm := ca.BuildPerfModel()
			mr := mission.RunTimeMarchingMission(pm, ca.Inertia.MassKg, []mission.MissionSegment{
				{Name: "cruise", AltM: req.AltM, Mach: req.TAS / ca.Atmo.Sample(req.AltM).SpeedOfSound, RangeM: 200000, PLA: 0.85},
			})
			if mr.FuelBurnedKg <= 0 || mr.TotalRangeM < 199000 {
				t.Fatalf("unexpected coupled mission result: %+v", mr)
			}

			if tc.checkEM {
				machs := []float64{0.4, 0.6, 0.8, 1.0, 1.2, 1.5}
				em := mission.ComputeEMDiagram(pm, ca.Inertia.MassKg, 4572.0, 2.0, machs)
				if em.CornerMach <= 0 || em.MaxInstTurnRadS <= 0.15 {
					t.Fatalf("unexpected coupled F-16 E-M diagram: %+v", em)
				}
			}
		})
	}
}

func TestCoupledHotPathZeroAlloc(t *testing.T) {
	m, _ := refdata.Ref1C172()
	adb, _ := BuildAeroDBForModel(m)
	ca, err := NewCoupledAircraft(m, adb, makeDeckForClass(t, "ga"), nil)
	if err != nil {
		t.Fatalf("NewCoupledAircraft: %v", err)
	}
	st := flight.State6DOF{AltM: 1500, VelBody: math3d.Vec3{X: 55}, Quat: math3d.IdentityQuat()}
	u := flight.ControlInput{PLA: 0.6}
	allocs := testing.AllocsPerRun(200, func() {
		ca.Sim.StepRK4(&st, &u, 0.01)
	})
	if allocs > 0 {
		t.Fatalf("Coupled 6-DOF StepRK4 (real ISA + real AeroDB + real EngineDeck) allocated %.1f times/op, want 0", allocs)
	}
}

func makeDeckForUAV(t *testing.T) prop.PropulsionModel {
	t.Helper()
	cfg := prop.CycleConfig{
		Name: "HALE-Turbofan", Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
		Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
		Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
		DesignMassFlowKgS: 95.0, BPR: 4.2, FPR: 1.55, OPR: 22.0, Tt4MaxK: 1480.0,
	}
	deck, err := prop.GenerateEngineDeck(context.Background(), cfg, prop.DeckGrid{
		Machs: []float64{0.0, 0.3, 0.6, 0.9},
		AltsM: []float64{0.0, 6000.0, 12000.0, 18000.0},
		PLAs:  []float64{0.1, 0.5, 1.0},
	})
	if err != nil {
		t.Fatalf("GenerateEngineDeck(uav): %v", err)
	}
	return deck
}

func TestStepClosedLoop30sTrimStability(t *testing.T) {
	cases := []struct {
		name  string
		build func() (*model.AircraftModel, error)
		deck  func(*testing.T) prop.PropulsionModel
		req   flight.TrimRequest
	}{
		{
			name:  "f16",
			build: refdata.Ref3F16,
			deck:  func(t *testing.T) prop.PropulsionModel { return makeDeckForClass(t, "fighter") },
			req:   flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 245.0, AltM: 6096.0},
		},
		{
			name:  "5thgen",
			build: radarbridge.Build5thGenStealthFighter,
			deck:  func(t *testing.T) prop.PropulsionModel { return makeDeckForClass(t, "fighter") },
			req:   flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 250.0, AltM: 9000.0},
		},
		{
			name:  "b747",
			build: refdata.Ref2B747,
			deck:  func(t *testing.T) prop.PropulsionModel { return makeDeckForClass(t, "airliner") },
			req:   flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 236.0, AltM: 10668.0},
		},
		{
			name:  "hale",
			build: refdata.Ref4HALE,
			deck:  makeDeckForUAV,
			req:   flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 110.0, AltM: 12000.0},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := tc.build()
			if err != nil {
				if strings.Contains(err.Error(), "commercial build") {
					t.Skipf("preset unavailable in commercial build: %v", err)
				}
				t.Fatalf("build %s: %v", tc.name, err)
			}
			adb, err := BuildAeroDBForModel(m)
			if err != nil {
				t.Fatalf("BuildAeroDBForModel: %v", err)
			}
			ca, err := NewCoupledAircraft(m, adb, tc.deck(t), makePitchDamperGraph())
			if err != nil {
				t.Fatalf("NewCoupledAircraft: %v", err)
			}
			ca.Sim.Flags.FlatEarth = true
			ca.Sim.Flags.DisableEarthRotation = true

			tr, _, _, err := ca.TrimAndAudit(tc.req)
			if err != nil {
				t.Fatalf("TrimAndAudit: %v", err)
			}
			if !tr.Diagnostics.Converged {
				t.Fatalf("trim did not converge: resid=%.2e", tr.Diagnostics.FinalResidual)
			}

			st := tr.State
			initAlt := st.AltM
			initTAS := st.VelBody.Norm()
			var maxAbsAlphaDeg, maxAltDrift, maxTASDrift float64

			const dt = 0.01
			for i := 0; i < 3000; i++ {
				ca.StepClosedLoop(&st, 0, 0, 0, tr.Input.PLA, dt)
				alphaDeg := math.Abs(math.Atan2(st.VelBody.Z, math.Max(math.Abs(st.VelBody.X), 1.0))) * 180.0 / math.Pi
				if alphaDeg > maxAbsAlphaDeg {
					maxAbsAlphaDeg = alphaDeg
				}
				if d := math.Abs(st.AltM - initAlt); d > maxAltDrift {
					maxAltDrift = d
				}
				if d := math.Abs(st.VelBody.Norm() - initTAS); d > maxTASDrift {
					maxTASDrift = d
				}
			}

			t.Logf("%s 30s closed-loop: max|alpha|=%.2f deg, max|dAlt|=%.2f m, max|dV|=%.2f m/s",
				tc.name, maxAbsAlphaDeg, maxAltDrift, maxTASDrift)

			if math.IsNaN(st.AltM) || math.Abs(st.Quat.Norm()-1.0) > 1e-9 {
				t.Fatalf("%s diverged: alt=%.2f qNorm=%.12f", tc.name, st.AltM, st.Quat.Norm())
			}
			if maxAbsAlphaDeg > 15.0 {
				t.Errorf("%s max|alpha| = %.2f deg > 15 deg", tc.name, maxAbsAlphaDeg)
			}
			if maxAltDrift > 50.0 {
				t.Errorf("%s max|dAlt| = %.2f m > 50 m", tc.name, maxAltDrift)
			}
			if maxTASDrift > 10.0 {
				t.Errorf("%s max|dV| = %.2f m/s > 10 m/s", tc.name, maxTASDrift)
			}
		})
	}
}

func TestStepClosedLoopEnvelopeProtection(t *testing.T) {
	m, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	adb, err := BuildAeroDBForModel(m)
	if err != nil {
		t.Fatalf("BuildAeroDBForModel: %v", err)
	}
	ca, err := NewCoupledAircraft(m, adb, makeDeckForClass(t, "fighter"), makePitchDamperGraph())
	if err != nil {
		t.Fatalf("NewCoupledAircraft: %v", err)
	}
	ca.Sim.Flags.FlatEarth = true
	ca.Sim.Flags.DisableEarthRotation = true

	// State already at AlphaMaxRad: full pull-back stickPitch=-1.0 must be clamped to 0 by envelope protection.
	alphaMax := ca.EnvLimits.AlphaMaxRad
	st := flight.State6DOF{
		AltM:    3000.0,
		VelBody: math3d.Vec3{X: 200.0 * math.Cos(alphaMax), Z: 200.0 * math.Sin(alphaMax)},
		Quat:    math3d.IdentityQuat(),
	}
	ca.StepClosedLoop(&st, -1.0, 0, 0, 0.8, 0.01)
	if deCmd := ca.FCS.Output("de_cmd"); math.Abs(deCmd) > 1e-6 {
		t.Fatalf("expected alpha limiter to clamp pitch-up stick at AlphaMax, got de_cmd=%.4f", deCmd)
	}
}

func TestBuildPerfModelMultiEngineAndNilProp(t *testing.T) {
	b747, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	adb, err := BuildAeroDBForModel(b747)
	if err != nil {
		t.Fatalf("BuildAeroDBForModel: %v", err)
	}

	// 1. Total-aircraft 4xJT9D deck must NOT be multiplied by NumEngines=4.
	totalDeck := makeDeckForClass(t, "airliner").(*prop.EngineDeck)
	caTotal, err := NewCoupledAircraft(b747, adb, totalDeck, nil)
	if err != nil {
		t.Fatalf("NewCoupledAircraft(total): %v", err)
	}
	pmTotal := caTotal.BuildPerfModel()
	if pmTotal.NumEngines != 4 {
		t.Fatalf("b747 NumEngines = %d, want 4", pmTotal.NumEngines)
	}
	tTotal, _ := pmTotal.ThrustTSFC(0.80, 10668.0, 0.85)

	// Query raw deck thrust at the same point.
	atmoSt := caTotal.Atmo.Sample(10668.0)
	var rawPS prop.PropState
	_ = totalDeck.Evaluate(&prop.PropQuery{
		Mach: 0.80, AltGeom: 10668.0, PLA: 0.85,
		Atmo: prop.AtmoSample{T: atmoSt.T, P: atmoSt.P, Rho: atmoSt.Rho, SpeedOfSound: atmoSt.SpeedOfSound},
	}, &rawPS)
	if math.Abs(tTotal-rawPS.NetThrustN) > 1e-3 {
		t.Fatalf("total-aircraft deck double-counted: ThrustTSFC=%.1f N, raw deck=%.1f N", tTotal, rawPS.NetThrustN)
	}

	// 2. Per-engine deck (TotalAircraft=false) MUST scale by NumEngines=4.
	perEngDeck := totalDeck.Clone().(*prop.EngineDeck)
	perEngDeck.TotalAircraft = false
	caPerEng, err := NewCoupledAircraft(b747, adb, perEngDeck, nil)
	if err != nil {
		t.Fatalf("NewCoupledAircraft(per-engine): %v", err)
	}
	tPerEng, _ := caPerEng.BuildPerfModel().ThrustTSFC(0.80, 10668.0, 0.85)
	if math.Abs(tPerEng-4.0*rawPS.NetThrustN) > 1e-2 {
		t.Fatalf("per-engine deck scaling mismatch: got %.1f N, want %.1f N", tPerEng, 4.0*rawPS.NetThrustN)
	}

	// 3. Nil propulsion must yield zero thrust, infeasible mission, and zero fuel burn.
	caNil, err := NewCoupledAircraft(b747, adb, nil, nil)
	if err != nil {
		t.Fatalf("NewCoupledAircraft(nil prop): %v", err)
	}
	pmNil := caNil.BuildPerfModel()
	tNil, tsfcNil := pmNil.ThrustTSFC(0.80, 10668.0, 0.85)
	if tNil != 0 || tsfcNil != 0 {
		t.Fatalf("nil prop ThrustTSFC = (%.2f, %.2e), want (0, 0)", tNil, tsfcNil)
	}
	mrNil := mission.RunTimeMarchingMission(pmNil, caNil.Inertia.MassKg, []mission.MissionSegment{
		{Name: "cruise", AltM: 10668.0, Mach: 0.80, RangeM: 200000.0, PLA: 0.85},
	})
	if !mrNil.Infeasible {
		t.Fatalf("expected nil-prop mission to be flagged infeasible, got %+v", mrNil)
	}
	if mrNil.FuelBurnedKg != 0 || mrNil.TotalRangeM != 0 {
		t.Fatalf("expected 0 fuel burn and 0 range on infeasible nil-prop mission, got fuel=%.2f range=%.1f",
			mrNil.FuelBurnedKg, mrNil.TotalRangeM)
	}
}

func TestBuildMassModelWithHardware(t *testing.T) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "blank_fighter", Classification: "fighter"},
		Ref:  model.ReferenceGeom{SRef: 32.0, BRef: 11.0, CRef: 3.4, MRCCAD: math3d.Vec3{X: 0, Y: 0, Z: 0}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fuselage",
					Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.1, Height: 0.1, Shape: "point"},
						{StationX: 5.0, Width: 1.8, Height: 1.4, Shape: "ellipse"},
						{StationX: 14.0, Width: 1.4, Height: 1.2, Shape: "ellipse"},
					},
				},
			},
		},
	}

	// Zero 1,000 kg fallback: unmassed model with nil hardware and no wall thickness
	// must NOT fabricate a 1,000 kg dummy item.
	emptyMM := BuildMassModelFromAircraft(m)
	if len(emptyMM.Items) != 0 || len(emptyMM.Tanks) != 0 {
		t.Fatalf("expected 0 mass items on unmassed model (zero 1000 kg fallback), got %d items / %d tanks",
			len(emptyMM.Items), len(emptyMM.Tanks))
	}
	if _, err := emptyMM.Compute(); err == nil {
		t.Fatalf("expected error computing inertia on zero-mass model")
	}

	// With installed hardware on a blank plane (empty MassItems), BuildMassModelWithHardware
	// must return real built-up mass, CG, and invertible inertia tensor.
	hw := &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{
			{
				ID:          "engine_1",
				Name:        "F119-PW-100",
				Category:    hardware.CategoryEngine,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 11.0, Y: 0, Z: 0},
				LengthM:     4.5, WidthM: 1.1, HeightM: 1.1,
				DryMassKg: 1800.0,
			},
			{
				ID:             "main_fuel",
				Name:           "Fuselage Fuel Tank",
				Category:       hardware.CategoryFuel,
				Mount:          hardware.MountInternal,
				PositionCAD:    math3d.Vec3{X: 7.0, Y: 0, Z: 0},
				LengthM:        3.0, WidthM: 1.2, HeightM: 0.9,
				DryMassKg:      120.0,
				FuelCapacityKg: 2400.0,
				FuelFraction:   1.0,
			},
		},
	}
	hwMM := BuildMassModelWithHardware(m, hw)
	hwSt, err := hwMM.Compute()
	if err != nil {
		t.Fatalf("BuildMassModelWithHardware.Compute: %v", err)
	}
	if hwSt.MassKg < 4000.0 {
		t.Fatalf("built-up hardware mass = %.1f kg, want > 4000 kg", hwSt.MassKg)
	}
	if hwSt.CGCAD.X < 5.0 || hwSt.CGCAD.X > 11.5 {
		t.Fatalf("built-up hardware CG.X = %.2f m, want in [5.0, 11.5]", hwSt.CGCAD.X)
	}
	if hwSt.I.At(0, 0) <= 100.0 || hwSt.I.At(1, 1) <= 100.0 || hwSt.I.At(2, 2) <= 100.0 {
		t.Fatalf("expected realistic inertia tensor, got Ixx=%.1f Iyy=%.1f Izz=%.1f",
			hwSt.I.At(0, 0), hwSt.I.At(1, 1), hwSt.I.At(2, 2))
	}
}
