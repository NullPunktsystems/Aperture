package mission

import (
	"math"
	"testing"
)

func TestFieldPerformanceMissionAndFighterEM(t *testing.T) {
	// F-16-class supersonic fighter model.
	f16 := AircraftPerfModel{
		WingAreaM2: 27.87,
		CD0: func(m float64) float64 {
			if m < 0.85 {
				return 0.018
			}
			if m < 1.15 {
				return 0.018 + 0.028*(m-0.85)/0.30
			}
			return 0.042
		},
		KInduced: func(m float64) float64 {
			if m < 1.0 {
				return 0.12
			}
			return 0.22
		},
		CLMaxClean: func(m float64) float64 { return 1.55 },
		CLMaxTO:    1.6,
		CLMaxLand:  1.8,
		NMaxStruct: 9.0,
		NumEngines: 1,
		ThrustTSFC: func(m, altM, pla float64) (float64, float64) {
			sigma := math.Exp(-altM / 8500.0)
			if pla > 1.0 {
				return 129000.0 * sigma * (1.0 + 0.35*m), 5.5e-5
			}
			return 79000.0 * sigma * (1.0 + 0.15*m), 2.1e-5
		},
	}

	// Field performance.
	fp := ComputeFieldPerformance(f16, 12000.0, 0, 0.025, 0.45)
	if fp.TakeoffDistM < 250 || fp.TakeoffDistM > 1800 || fp.LandingDistM < 300 || fp.BFLM <= 0 {
		t.Fatalf("unexpected F-16 field performance: %+v", fp)
	}

	// Time-marching mission & Payload-Range.
	mr := RunTimeMarchingMission(f16, 12000.0, []MissionSegment{
		{Name: "cruise", AltM: 11000, Mach: 0.85, RangeM: 800000, PLA: 0.85},
		{Name: "loiter", AltM: 6000, Mach: 0.65, DurationS: 1200, PLA: 0.70},
	})
	if mr.FuelBurnedKg <= 500 || mr.TotalRangeM < 800000 || mr.CruiseLD < 5.0 {
		t.Fatalf("unexpected mission result: %+v", mr)
	}
	pr := ComputePayloadRange(f16, 8500, 16000, 4500, 3200, 0.85, 11000)
	if pr[2].RangeM <= pr[0].RangeM {
		t.Fatalf("expected Ferry range (%.0f m) > MaxPayload range (%.0f m)", pr[2].RangeM, pr[0].RangeM)
	}

	// Fighter E-M Ps & Turn-Rate Doghouse at 4,572 m (15,000 ft), combat weight 9,800 kg, Max AB.
	machs := make([]float64, 31)
	for i := range machs {
		machs[i] = 0.3 + 1.5*float64(i)/30.0
	}
	em := ComputeEMDiagram(f16, 9800.0, 4572.0, 2.0, machs)
	if em.CornerMach < 0.5 || em.CornerMach > 1.1 || em.MaxInstTurnRadS < 0.25 || em.MaxSustTurnRadS < 0.15 {
		t.Fatalf("unexpected fighter E-M doghouse: cornerM=%.2f inst=%.3f sust=%.3f rad/s",
			em.CornerMach, em.MaxInstTurnRadS, em.MaxSustTurnRadS)
	}
	if em.Accel08to16S <= 5.0 || em.Accel08to16S > 120.0 {
		t.Fatalf("unexpected M0.8->M1.6 accel time: %.1f s", em.Accel08to16S)
	}
}

func TestRunTimeMarchingMissionInfeasibleThrust(t *testing.T) {
	underpowered := AircraftPerfModel{
		WingAreaM2: 27.87,
		CD0:        func(float64) float64 { return 0.020 },
		KInduced:   func(float64) float64 { return 0.12 },
		CLMaxClean: func(float64) float64 { return 1.5 },
		NumEngines: 1,
		ThrustTSFC: func(m, altM, pla float64) (float64, float64) {
			return 100.0, 2.0e-5 // Far below cruise drag
		},
	}

	mr := RunTimeMarchingMission(underpowered, 12000.0, []MissionSegment{
		{Name: "cruise", AltM: 10000.0, Mach: 0.80, RangeM: 500000.0, PLA: 1.0},
	})
	if !mr.Infeasible {
		t.Fatalf("expected infeasible mission when thrust < drag, got %+v", mr)
	}
	if len(mr.InfeasibleSegs) != 1 || mr.InfeasibleSegs[0] != "cruise" {
		t.Fatalf("unexpected InfeasibleSegs: %v", mr.InfeasibleSegs)
	}
	if mr.FuelBurnedKg != 0 {
		t.Fatalf("expected 0 fuel burned on infeasible segment, got %.2f kg", mr.FuelBurnedKg)
	}
}
