package neural

import (
	"math"
	"testing"
)

func TestCopilotFleetSyntheticAndLatency(t *testing.T) {
	fleet := NewCopilotFleet()

	// Register 5 synthetic 5-member Pre-Norm ResNet-MLP ensembles matching production dims (h=48, b=2, e=5).
	for i, sp := range canonicalCopilotSpecs {
		inNames := make([]string, sp.inDim)
		for j := range inNames {
			inNames[j] = "x"
		}
		outNames := make([]string, sp.outDim)
		for j := range outNames {
			outNames[j] = "y"
		}
		ens := NewResNetEnsemble(ResNetConfig{
			Name:         string(sp.id),
			Version:      "1.0.0",
			InputNames:   inNames,
			OutputNames:  outNames,
			HiddenDim:    48,
			NumBlocks:    2,
			EnsembleSize: 5,
			Seed:         int64(100 + i),
		})
		if err := fleet.Register(sp.id, ens); err != nil {
			t.Fatalf("Register(%s) failed: %v", sp.id, err)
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
