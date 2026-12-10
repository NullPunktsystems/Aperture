package bridge

import (
	"context"
	"math"
	"testing"

	"github.com/cinderflaer/aperture/pkg/atmo"
	"github.com/cinderflaer/aperture/pkg/fcs"
	"github.com/cinderflaer/aperture/pkg/flight"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/mission"
	"github.com/cinderflaer/aperture/pkg/prop"
	"github.com/cinderflaer/aperture/pkg/refdata"
)

func makeDeckForClass(t *testing.T, class string) prop.PropulsionModel {
	t.Helper()
	var cfg prop.CycleConfig
	switch class {
	case "fighter":
		cfg = prop.CycleConfig{
			Name: "F100-PW-229", Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
			Inlet: prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle: prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.3},
			DesignMassFlowKgS: 112.0, BPR: 0.36, FPR: 3.8, OPR: 30.0,
			Tt4MaxK: 1750.0, Tt7MaxK: 2150.0, HasAfterburner: true,
		}
	case "airliner":
		cfg = prop.CycleConfig{
			Name: "4xJT9D-747", Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
			Inlet: prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
			Nozzle: prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
			DesignMassFlowKgS: 2720.0, BPR: 5.0, FPR: 1.6, OPR: 28.0, Tt4MaxK: 1600.0,
		}
	default:
		cfg = prop.CycleConfig{
			Name: "GA-Prop-Eq", Arch: prop.ArchTurboprop, Fuel: prop.FuelAvGas,
			Inlet: prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
			Nozzle: prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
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
			{ID: "kq", Type: fcs.BlockGain, Param0: -0.25},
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
		name      string
		builder   func() (*flight.TrimRequest, func() (*CoupledAircraft, error))
		checkEM   bool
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
			name: "Ref3F16",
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
				ca.StepClosedLoop(&st, tr.Input.Controls[0], 0, 0, tr.Input.PLA, 0.01)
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
