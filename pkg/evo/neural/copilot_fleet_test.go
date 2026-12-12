package neural

import (
	"math"
	"testing"
)

func TestCopilotFleetSyntheticAndLatency(t *testing.T) {
	fleet := NewCopilotFleet()

	// Register 5 synthetic 5-member Pre-Norm ResNet-MLP ensembles matching production dims (h=48, b=2, e=5).
	for i, sp := range canonicalCopilotSpecs {
		inNames := make([]string, sp.InputDim)
		for j := range inNames {
			inNames[j] = "x"
		}
		outNames := make([]string, sp.OutputDim)
		for j := range outNames {
			outNames[j] = "y"
		}
		ens := NewResNetEnsemble(ResNetConfig{
			Name:         string(sp.ID),
			Version:      "1.0.0",
			InputNames:   inNames,
			OutputNames:  outNames,
			HiddenDim:    48,
			NumBlocks:    2,
			EnsembleSize: 5,
			Seed:         int64(100 + i),
		})
		if err := fleet.Register(CopilotModelID(sp.ID), ens); err != nil {
			t.Fatalf("Register(%s) failed: %v", sp.ID, err)
		}
	}

	in := AirframeCopilotInput{
		BugDoctor: BugDoctorInput{
			StaticMarginPct:      8.5,
			IntakeWingClearanceM: 0.35,
			CGEnvelopeErrPct:     2.1,
			WingRootLoadFactor:   0.72,
			RCSFrontalDBSM:       -24.0,
			BayThermalMarginKW:   12.0,
			BayClashCount:        0,
			FuelFraction:         0.26,
			ThrustToWeight:       0.95,
			WingLoadingKgM2:      340.0,
			AspectRatio:          3.8,
			OpenBlockerCount:     0,
		},
		StabilityTrim: StabilityTrimInput{
			CGXMACFrac:   0.26,
			NPXMACFrac:   0.36,
			TailVolumeVh: 0.62,
			WingAR:       3.8,
			LESweepDeg:   40.0,
			Mach:         0.9,
			CLCruise:     0.28,
			Cm0:          -0.02,
			MassKg:       16500,
			MACM:         3.9,
		},
		StealthAdvisor: StealthAdvisorInput{
			LESweepDeg:         42,
			TESweepDeg:         -42,
			ChineAngleDeg:      32,
			VTailCantDeg:       30,
			SDuctOffsetRatio:   0.85,
			RAMAttenuationDB:   16,
			WingAreaM2:         48,
			FinenessRatio:      9.5,
			BayDoorSerration:   1.0,
			ExternalStoreCount: 0,
		},
		FlutterOracle: FlutterOracleInput{
			SpanM:              13.5,
			RootChordM:         5.2,
			TaperRatio:         0.28,
			LESweepDeg:         42,
			TCRoot:             0.055,
			SparCapThickMM:     12.0,
			NLimitG:            9.0,
			MTOWKg:             18500,
			MaxMach:            1.8,
			MaterialModulusGPa: 155,
		},
		BayCritic: BayCriticInput{
			UsedBayVolumeFrac: 0.76,
			OverlapVolumeFrac: 0.0,
			ProtrusionCount:   0,
			HeatRejectKW:      18,
			CoolingCapKW:      26,
			PowerDrawKW:       32,
			PowerGenKW:        48,
			BayCGXErrM:        0.08,
			BayCGZErrM:        -0.02,
			InternalItemCount: 14,
		},
	}

	rep := fleet.Evaluate(in)
	if rep.TrainedModelsLoaded != 5 || rep.UsingFallback {
		t.Fatalf("expected 5 loaded models and UsingFallback=false, got loaded=%d fallback=%v", rep.TrainedModelsLoaded, rep.UsingFallback)
	}
	if math.IsNaN(rep.BugDoctor.DesignRiskScore) || math.IsNaN(rep.StabilityTrim.StaticMarginPct) ||
		math.IsNaN(rep.StealthAdvisor.FrontalXBandRCSDBSM) || math.IsNaN(rep.FlutterOracle.FlutterSpeedMargin) ||
		math.IsNaN(rep.BayCritic.PackingEfficiencyScore) {
		t.Fatalf("unexpected NaN in copilot report: %+v", rep)
	}

	// Verify status lists all 5 copilot models.
	statuses := fleet.Status()
	if len(statuses) != 5 {
		t.Fatalf("expected 5 copilot statuses, got %d", len(statuses))
	}
	for _, st := range statuses {
		if !st.Loaded {
			t.Fatalf("expected copilot %s to be loaded", st.ID)
		}
	}
}

func TestCopilotFleetEmbeddedGPUWeightsAndLatency(t *testing.T) {
	fleet := DefaultCopilotFleet()
	statuses := fleet.Status()
	if len(statuses) != 5 {
		t.Fatalf("expected 5 copilot statuses, got %d", len(statuses))
	}
	for _, st := range statuses {
		if !st.Loaded {
			t.Fatalf("expected embedded GPU checkpoint %s (%s) to load", st.ID, st.Filename)
		}
		if st.ValR2 < 0.99 {
			t.Fatalf("expected embedded GPU checkpoint %s ValR2 >= 0.99, got %.5f", st.ID, st.ValR2)
		}
		t.Logf("Loaded %s (GPU=%s, N=%d, ValR2=%.5f, Cov95=%.1f%%)",
			st.Name, st.TrainedOnGPU, st.NumSamples, st.ValR2, st.Coverage95*100.0)
	}

	in := AirframeCopilotInput{
		BugDoctor: BugDoctorInput{
			StaticMarginPct:      8.5,
			IntakeWingClearanceM: 0.35,
			CGEnvelopeErrPct:     2.1,
			WingRootLoadFactor:   0.72,
			RCSFrontalDBSM:       -24.0,
			BayThermalMarginKW:   12.0,
			BayClashCount:        0,
			FuelFraction:         0.26,
			ThrustToWeight:       0.95,
			WingLoadingKgM2:      340.0,
			AspectRatio:          3.8,
			OpenBlockerCount:     0,
		},
		StabilityTrim: StabilityTrimInput{
			CGXMACFrac:   0.26,
			NPXMACFrac:   0.36,
			TailVolumeVh: 0.62,
			WingAR:       3.8,
			LESweepDeg:   40.0,
			Mach:         0.9,
			CLCruise:     0.28,
			Cm0:          -0.02,
			MassKg:       16500,
			MACM:         3.9,
		},
		StealthAdvisor: StealthAdvisorInput{
			LESweepDeg:         42,
			TESweepDeg:         -42,
			ChineAngleDeg:      32,
			VTailCantDeg:       30,
			SDuctOffsetRatio:   0.85,
			RAMAttenuationDB:   16,
			WingAreaM2:         48,
			FinenessRatio:      9.5,
			BayDoorSerration:   1.0,
			ExternalStoreCount: 0,
		},
		FlutterOracle: FlutterOracleInput{
			SpanM:              13.5,
			RootChordM:         5.2,
			TaperRatio:         0.28,
			LESweepDeg:         42,
			TCRoot:             0.055,
			SparCapThickMM:     12.0,
			NLimitG:            9.0,
			MTOWKg:             18500,
			MaxMach:            1.8,
			MaterialModulusGPa: 155,
		},
		BayCritic: BayCriticInput{
			UsedBayVolumeFrac: 0.76,
			OverlapVolumeFrac: 0.0,
			ProtrusionCount:   0,
			HeatRejectKW:      18,
			CoolingCapKW:      26,
			PowerDrawKW:       32,
			PowerGenKW:        48,
			BayCGXErrM:        0.08,
			BayCGZErrM:        -0.02,
			InternalItemCount: 14,
		},
	}

	rep := EvaluateAirframeCopilot(in)
	if rep.TrainedModelsLoaded != 5 || rep.UsingFallback {
		t.Fatalf("expected 5 embedded GPU models loaded (UsingFallback=false), got %d (fallback=%v)",
			rep.TrainedModelsLoaded, rep.UsingFallback)
	}
	if rep.BugDoctor.DesignRiskScore < 0 || rep.BugDoctor.DesignRiskScore > 100 {
		t.Fatalf("out-of-range DesignRiskScore: %.2f", rep.BugDoctor.DesignRiskScore)
	}
	t.Logf("EvaluateAirframeCopilot (5 embedded models): risk=%.1f/100 SM=%.1f%% RCS=%.1f dBsm flutter=%.2fx bay=%.1f/100 latency=%.1f us",
		rep.BugDoctor.DesignRiskScore, rep.StabilityTrim.StaticMarginPct, rep.StealthAdvisor.FrontalXBandRCSDBSM,
		rep.FlutterOracle.FlutterSpeedMargin, rep.BayCritic.PackingEfficiencyScore, rep.LatencyMicros)
}

func BenchmarkEvaluateAirframeCopilot(b *testing.B) {
	fleet := DefaultCopilotFleet()
	fleet.Warm()
	in := AirframeCopilotInput{
		BugDoctor:      BugDoctorInput{StaticMarginPct: 8.5, IntakeWingClearanceM: 0.35, WingRootLoadFactor: 0.7, FuelFraction: 0.25, ThrustToWeight: 0.9, WingLoadingKgM2: 340, AspectRatio: 3.8},
		StabilityTrim:  StabilityTrimInput{CGXMACFrac: 0.26, NPXMACFrac: 0.36, TailVolumeVh: 0.6, WingAR: 3.8, LESweepDeg: 40, Mach: 0.9, CLCruise: 0.28, MassKg: 16500, MACM: 3.9},
		StealthAdvisor: StealthAdvisorInput{LESweepDeg: 42, TESweepDeg: -42, ChineAngleDeg: 32, VTailCantDeg: 30, SDuctOffsetRatio: 0.8, RAMAttenuationDB: 16, WingAreaM2: 48, FinenessRatio: 9.5},
		FlutterOracle:  FlutterOracleInput{SpanM: 13.5, RootChordM: 5.2, TaperRatio: 0.28, LESweepDeg: 42, TCRoot: 0.055, SparCapThickMM: 12, NLimitG: 9, MTOWKg: 18500, MaxMach: 1.8, MaterialModulusGPa: 155},
		BayCritic:      BayCriticInput{UsedBayVolumeFrac: 0.75, HeatRejectKW: 18, CoolingCapKW: 26, PowerDrawKW: 32, PowerGenKW: 48, InternalItemCount: 14},
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = fleet.Evaluate(in)
	}
}
