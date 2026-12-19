package mission

import (
	"math"
	"testing"
)

func TestComputeFieldPerformanceNonISACS23AndNoCLFloors(t *testing.T) {
	// Light CS-23 / UAV-class aircraft with CLMaxTO = 1.10 (< old 1.4 floor) and CLMaxLand = 1.25 (< old 1.8 floor).
	ga := AircraftPerfModel{
		WingAreaM2: 14.0,
		CD0:        func(float64) float64 { return 0.028 },
		KInduced:   func(float64) float64 { return 0.055 },
		CLMaxClean: func(float64) float64 { return 1.05 },
		CLMaxTO:    1.10,
		CLMaxLand:  1.25,
		NMaxStruct: 3.8,
		NumEngines: 1,
		ThrustTSFC: func(m, altM, pla float64) (float64, float64) {
			return 2800.0 * pla * math.Exp(-altM/9000.0), 1.8e-5
		},
	}

	isaSL := ComputeFieldPerformanceWithOptions(ga, 1000.0, 0, 0.025, 0.45, FieldPerfOptions{
		ObstacleHeightM: 15.0,
	})

	// 1. Verify CLMaxTO=1.10 is honored directly (no forced 1.4 floor!).
	wantVs := math.Sqrt(2.0 * 1000.0 * 9.80665 / (1.225 * 14.0 * 1.10))
	if math.Abs(isaSL.VStallTO-wantVs) > 0.15 {
		t.Fatalf("VStallTO=%.2f m/s, expected %.2f m/s for CLMaxTO=1.10 (no 1.4 floor)", isaSL.VStallTO, wantVs)
	}

	// 2. Hot day (ISA + 20 K) increases density altitude and strictly lengthens takeoff distance.
	hotDay := ComputeFieldPerformanceWithOptions(ga, 1000.0, 0, 0.025, 0.45, FieldPerfOptions{
		DeltaISAK:       20.0,
		ObstacleHeightM: 15.0,
	})
	if hotDay.DensityAltM <= 500.0 || hotDay.TakeoffDistM <= isaSL.TakeoffDistM {
		t.Fatalf("ISA+20K should raise density alt & takeoff dist: ISA=%.1f m vs Hot=%.1f m (DA=%.0f m)",
			isaSL.TakeoffDistM, hotDay.TakeoffDistM, hotDay.DensityAltM)
	}

	// 3. Headwind reduces both takeoff and landing distances.
	headwind := ComputeFieldPerformanceWithOptions(ga, 1000.0, 0, 0.025, 0.45, FieldPerfOptions{
		HeadwindMPS:     8.0,
		ObstacleHeightM: 15.0,
	})
	if headwind.TakeoffDistM >= isaSL.TakeoffDistM || headwind.LandingDistM >= isaSL.LandingDistM {
		t.Fatalf("headwind should shorten takeoff & landing: ISA=(%.1f, %.1f) HW=(%.1f, %.1f)",
			isaSL.TakeoffDistM, isaSL.LandingDistM, headwind.TakeoffDistM, headwind.LandingDistM)
	}

	// 4. Uphill slope (+2%) lengthens takeoff ground roll and shortens landing rollout.
	uphill := ComputeFieldPerformanceWithOptions(ga, 1000.0, 0, 0.025, 0.45, FieldPerfOptions{
		RunwaySlope:     0.02,
		ObstacleHeightM: 15.0,
	})
	if uphill.GroundRollM <= isaSL.GroundRollM {
		t.Fatalf("uphill slope should increase ground roll: flat=%.1f uphill=%.1f", isaSL.GroundRollM, uphill.GroundRollM)
	}
	if uphill.LandingDistM >= isaSL.LandingDistM {
		t.Fatalf("uphill slope should shorten landing distance: flat=%.1f uphill=%.1f", isaSL.LandingDistM, uphill.LandingDistM)
	}

	// 5. Spoiler lift unloading improves braking normal force (N = W - L) and shortens landing distance.
	spoilers := ComputeFieldPerformanceWithOptions(ga, 1000.0, 0, 0.025, 0.45, FieldPerfOptions{
		SpoilerLiftDump: 1.0,
		ObstacleHeightM: 15.0,
	})
	if spoilers.LandingDistM >= isaSL.LandingDistM {
		t.Fatalf("spoiler lift-dump should shorten landing distance: noSpoiler=%.1f spoiler=%.1f",
			isaSL.LandingDistM, spoilers.LandingDistM)
	}

	// 6. Selectable 15.0 m (CS-23) obstacle screen height > 10.7 m (FAR 25) takeoff distance.
	far25 := ComputeFieldPerformanceWithOptions(ga, 1000.0, 0, 0.025, 0.45, FieldPerfOptions{
		ObstacleHeightM: 10.7,
	})
	if isaSL.TakeoffDistM <= far25.TakeoffDistM {
		t.Fatalf("15.0 m CS-23 obstacle takeoff (%.1f m) must exceed 10.7 m FAR 25 (%.1f m)",
			isaSL.TakeoffDistM, far25.TakeoffDistM)
	}
}
