package neural

import (
	"errors"
	"math"
	"sync"
	"testing"
)

func isFiniteVal(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func assertAllFiniteSlice(t *testing.T, label string, xs []float64) {
	t.Helper()
	for i, v := range xs {
		if !isFiniteVal(v) {
			t.Fatalf("%s[%d] is non-finite: %v", label, i, v)
		}
	}
}

func assertAllFiniteCopilotReport(t *testing.T, label string, rep AirframeCopilotReport) {
	t.Helper()
	vals := []float64{
		rep.BugDoctor.DesignRiskScore,
		rep.BugDoctor.ProbStaticMarginInstab,
		rep.BugDoctor.ProbWingIntakeInterference,
		rep.BugDoctor.ProbCGTrimOutOfEnvelope,
		rep.BugDoctor.ProbSparOverstress,
		rep.BugDoctor.ProbRCSHotspot,
		rep.BugDoctor.ProbThermalBayOverheat,
		rep.BugDoctor.FixPriorityScore,
		rep.StabilityTrim.StaticMarginPct,
		rep.StabilityTrim.TrimAoADeg,
		rep.StabilityTrim.LongitudinalDampingRatio,
		rep.StabilityTrim.RecCGShiftM,
		rep.StabilityTrim.RecTailVolumeDelta,
		rep.StealthAdvisor.FrontalXBandRCSDBSM,
		rep.StealthAdvisor.BroadsideXBandRCSDBSM,
		rep.StealthAdvisor.DorsalXBandRCSDBSM,
		rep.StealthAdvisor.OptEdgeSweepDeltaDeg,
		rep.StealthAdvisor.OptChineAngleDeltaDeg,
		rep.FlutterOracle.FlutterSpeedMargin,
		rep.FlutterOracle.WingRootVonMisesRatio,
		rep.FlutterOracle.OptSparCapDeltaMM,
		rep.BayCritic.PackingEfficiencyScore,
		rep.BayCritic.ThermalCGBalanceScore,
		rep.BayCritic.OptBayNudgeXM,
		rep.BayCritic.OptBayNudgeZM,
		rep.LatencyMicros,
	}
	assertAllFiniteSlice(t, label, vals)
}

func TestEdgeCases_NilReceiversSuiteAndCopilotFleet(t *testing.T) {
	var nilSuite *Suite
	nilSuite.WarmSuite()
	if st := nilSuite.LoadedSuiteStatus(); st != nil {
		t.Fatalf("expected nil status for nil Suite, got %+v", st)
	}
	if _, err := nilSuite.Model(ModelStealthRCS); !errors.Is(err, ErrNotTrained) {
		t.Fatalf("expected ErrNotTrained for nil Suite.Model, got %v", err)
	}
	if err := nilSuite.Register(ModelStealthRCS, nil); !errors.Is(err, ErrNotTrained) {
		t.Fatalf("expected ErrNotTrained for nil Suite.Register, got %v", err)
	}
	if _, _, _, err := nilSuite.ForwardWithGrad(ModelStealthRCS, nil, nil); !errors.Is(err, ErrNotTrained) {
		t.Fatalf("expected ErrNotTrained for nil Suite.ForwardWithGrad, got %v", err)
	}
	if _, err := nilSuite.PredictStealthRCS(StealthRCSInput{}); !errors.Is(err, ErrNotTrained) {
		t.Fatalf("expected ErrNotTrained for nil Suite.PredictStealthRCS, got %v", err)
	}

	var nilFleet *CopilotFleet
	nilFleet.Warm()
	if st := nilFleet.Status(); st != nil {
		t.Fatalf("expected nil status for nil CopilotFleet, got %+v", st)
	}
	if _, err := nilFleet.Model(CopilotBugDoctor); !errors.Is(err, ErrNotTrained) {
		t.Fatalf("expected ErrNotTrained for nil CopilotFleet.Model, got %v", err)
	}
	if err := nilFleet.Register(CopilotBugDoctor, nil); !errors.Is(err, ErrNotTrained) {
		t.Fatalf("expected ErrNotTrained for nil CopilotFleet.Register, got %v", err)
	}
	rep := nilFleet.Evaluate(AirframeCopilotInput{})
	if !rep.UsingFallback || rep.TrainedModelsLoaded != 0 {
		t.Fatalf("expected fallback report from nil CopilotFleet, got %+v", rep)
	}
	assertAllFiniteCopilotReport(t, "nilFleet", rep)
}

func TestEdgeCases_SuiteNaNInfInputs(t *testing.T) {
	s := NewSuite()
	nan := math.NaN()
	posInf := math.Inf(1)
	negInf := math.Inf(-1)

	rcsIn := StealthRCSInput{
		ChineAngleDeg: nan, Fineness: posInf, LESweepDeg: negInf, TESweepDeg: nan,
		VTailCantDeg: posInf, SDuctOffset: negInf, WingAreaM2: nan, SpanM: posInf,
		FreqBandIdx: nan, RAMClassIdx: negInf, BayDoorState: posInf, AspectRatio: nan,
	}
	rcsOut, err := s.PredictStealthRCS(rcsIn)
	if err != nil {
		t.Fatalf("PredictStealthRCS failed: %v", err)
	}
	assertAllFiniteSlice(t, "rcsOut", []float64{
		rcsOut.FrontalRCSDBSM, rcsOut.BeamRCSDBSM, rcsOut.RearRCSDBSM,
		rcsOut.PlanformScore, rcsOut.Mean360DBSM,
	})
	assertAllFiniteSlice(t, "rcsOut.EpistemicStd", rcsOut.EpistemicStd[:])
	assertAllFiniteSlice(t, "rcsOut.TotalStd", rcsOut.TotalStd[:])

	rcsOutG, jac, gradX, err := s.PredictStealthRCSWithGrad(rcsIn, []float64{nan, posInf, negInf, 1.0, 0.0})
	if err != nil {
		t.Fatalf("PredictStealthRCSWithGrad failed: %v", err)
	}
	if !isFiniteVal(rcsOutG.FrontalRCSDBSM) {
		t.Fatalf("non-finite rcsOutG.FrontalRCSDBSM: %v", rcsOutG.FrontalRCSDBSM)
	}
	assertAllFiniteSlice(t, "gradX", gradX)
	for i, row := range jac {
		assertAllFiniteSlice(t, "jac", row)
		_ = i
	}

	propOut, err := s.PredictPropulsionCycle(PropulsionCycleInput{
		Mach: nan, AltKm: posInf, OPR: negInf, BPR: nan, TITK: posInf,
		ABFAR: nan, NozzleEff: negInf, IntakeRec: nan, MassFlow: posInf, Throttle: nan,
	})
	if err != nil {
		t.Fatalf("PredictPropulsionCycle failed: %v", err)
	}
	assertAllFiniteSlice(t, "propOut", []float64{
		propOut.DryThrustKN, propOut.ABThrustKN, propOut.TSFCDry,
		propOut.TSFCAB, propOut.MWIRWSr, propOut.LWIRWSr,
	})

	fbwOut, err := s.SynthesizeFBWGains(FBWAutotunerInput{
		MassKg: nan, SpanM: posInf, MACM: negInf, SRefM2: nan, CGPctMAC: posInf,
		LESweepDeg: nan, CLAlpha: negInf, CmAlpha: nan, CnBeta: posInf,
		VTailArmM: nan, Ixx: posInf, Iyy: negInf, Izz: nan, Mach: posInf,
	})
	if err != nil {
		t.Fatalf("SynthesizeFBWGains failed: %v", err)
	}
	assertAllFiniteSlice(t, "fbwOut", []float64{
		fbwOut.SPZeta, fbwOut.SPWn, fbwOut.DRZeta, fbwOut.DRWn, fbwOut.PhugoidZeta,
		fbwOut.OptKpPitch, fbwOut.OptKdPitch, fbwOut.OptYawDamperKr, fbwOut.OptRollKp, fbwOut.OptAoALimitDeg,
	})

	structOut, err := s.PredictStructuresFlutter(StructuresFlutterInput{
		SpanM: nan, RootChordM: posInf, TipChordM: negInf, LESweepDeg: nan,
		TCRoot: posInf, TCTip: negInf, FrontSpar: nan, RearSpar: posInf,
		NLimitPos: negInf, MaterialIdx: nan, MassKg: posInf, Mach: nan,
	})
	if err != nil {
		t.Fatalf("PredictStructuresFlutter failed: %v", err)
	}
	assertAllFiniteSlice(t, "structOut", []float64{
		structOut.WingboxMassKg, structOut.RootMarginSF, structOut.TipDeflectionM,
		structOut.FlutterQKPa, structOut.DivergenceQKPa,
	})

	invOut, err := s.GenerateInverseAirframe(InverseDesignerInput{
		CruiseMach: nan, RangeKm: posInf, TargetFrontalRCSDBSM: negInf, MaxG: nan,
		PayloadKg: posInf, RunwayM: negInf, ConfigTypeID: nan, ServiceCeilingKm: posInf,
	})
	if err != nil {
		t.Fatalf("GenerateInverseAirframe failed: %v", err)
	}
	assertAllFiniteSlice(t, "invOut", []float64{
		invOut.LengthM, invOut.SpanM, invOut.SRefM2, invOut.LESweepDeg,
		invOut.Taper, invOut.TCRoot, invOut.VTailCantDeg, invOut.CanardFrac,
		invOut.Fineness, invOut.ThrustTotalKN, invOut.BPR, invOut.CGPctMAC,
	})
}

func TestEdgeCases_CopilotFleetNaNInfAndExtremeInputs(t *testing.T) {
	nan := math.NaN()
	posInf := math.Inf(1)
	negInf := math.Inf(-1)

	extremeInputs := []struct {
		name string
		in   AirframeCopilotInput
	}{
		{
			name: "AllNaN",
			in: AirframeCopilotInput{
				BugDoctor: BugDoctorInput{
					StaticMarginPct: nan, IntakeWingClearanceM: nan, CGEnvelopeErrPct: nan,
					WingRootLoadFactor: nan, RCSFrontalDBSM: nan, BayThermalMarginKW: nan,
					BayClashCount: nan, FuelFraction: nan, ThrustToWeight: nan,
					WingLoadingKgM2: nan, AspectRatio: nan, OpenBlockerCount: nan,
				},
				StabilityTrim: StabilityTrimInput{
					CGXMACFrac: nan, NPXMACFrac: nan, TailVolumeVh: nan, WingAR: nan,
					LESweepDeg: nan, Mach: nan, CLCruise: nan, Cm0: nan, MassKg: nan, MACM: nan,
				},
				StealthAdvisor: StealthAdvisorInput{
					LESweepDeg: nan, TESweepDeg: nan, ChineAngleDeg: nan, VTailCantDeg: nan,
					SDuctOffsetRatio: nan, RAMAttenuationDB: nan, WingAreaM2: nan,
					FinenessRatio: nan, BayDoorSerration: nan, ExternalStoreCount: nan,
				},
				FlutterOracle: FlutterOracleInput{
					SpanM: nan, RootChordM: nan, TaperRatio: nan, LESweepDeg: nan, TCRoot: nan,
					SparCapThickMM: nan, NLimitG: nan, MTOWKg: nan, MaxMach: nan, MaterialModulusGPa: nan,
				},
				BayCritic: BayCriticInput{
					UsedBayVolumeFrac: nan, OverlapVolumeFrac: nan, ProtrusionCount: nan,
					HeatRejectKW: nan, CoolingCapKW: nan, PowerDrawKW: nan, PowerGenKW: nan,
					BayCGXErrM: nan, BayCGZErrM: nan, InternalItemCount: nan,
				},
			},
		},
		{
			name: "InfAndSingularFallbacks",
			in: AirframeCopilotInput{
				BugDoctor:      BugDoctorInput{StaticMarginPct: posInf, OpenBlockerCount: negInf},
				StabilityTrim:  StabilityTrimInput{CGXMACFrac: negInf, NPXMACFrac: posInf, TailVolumeVh: posInf},
				StealthAdvisor: StealthAdvisorInput{ExternalStoreCount: -5.0, LESweepDeg: posInf},
				FlutterOracle:  FlutterOracleInput{MaxMach: -1.5, RootChordM: 0, SparCapThickMM: 0, MTOWKg: posInf},
				BayCritic:      BayCriticInput{HeatRejectKW: 0, CoolingCapKW: posInf, BayCGXErrM: negInf},
			},
		},
	}

	trainedFleet := NewCopilotFleet()
	fallbackFleet := &CopilotFleet{}

	for _, tc := range extremeInputs {
		t.Run("Trained_"+tc.name, func(t *testing.T) {
			rep := trainedFleet.Evaluate(tc.in)
			assertAllFiniteCopilotReport(t, "trained_"+tc.name, rep)
		})
		t.Run("Fallback_"+tc.name, func(t *testing.T) {
			rep := fallbackFleet.Evaluate(tc.in)
			if !rep.UsingFallback {
				t.Fatalf("expected fallback fleet to set UsingFallback=true")
			}
			assertAllFiniteCopilotReport(t, "fallback_"+tc.name, rep)
		})
	}
}

func TestEdgeCases_ConcurrentSuiteAndCopilotRegisterReadRace(t *testing.T) {
	// Exercise lazy fleet initialization via concurrent Register + read calls on empty &Suite{} and &CopilotFleet{}.
	s := &Suite{}
	dummyRCS := makeDummySuiteModel("EdgeRCS", 12, 5, 77)

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		idx := g
		wg.Add(1)
		go func() {
			defer wg.Done()
			for iter := 0; iter < 5; iter++ {
				if (idx+iter)%3 == 0 {
					_ = s.Register(ModelStealthRCS, dummyRCS)
				} else {
					_, _ = s.Model(ModelStealthRCS)
					_, _ = s.PredictStealthRCS(StealthRCSInput{ChineAngleDeg: 30, SpanM: 12})
					_ = s.LoadedSuiteStatus()
				}
			}
		}()
	}
	wg.Wait()

	cf := &CopilotFleet{}
	dummyBug := makeDummySuiteModel("EdgeBug", 12, 8, 88)
	for g := 0; g < 8; g++ {
		idx := g
		wg.Add(1)
		go func() {
			defer wg.Done()
			for iter := 0; iter < 5; iter++ {
				if (idx+iter)%3 == 0 {
					_ = cf.Register(CopilotBugDoctor, dummyBug)
				} else {
					_, _ = cf.Model(CopilotBugDoctor)
					rep := cf.Evaluate(AirframeCopilotInput{})
					if math.IsNaN(rep.BugDoctor.DesignRiskScore) {
						t.Errorf("NaN BugDoctor.DesignRiskScore under concurrency")
					}
					_ = cf.Status()
				}
			}
		}()
	}
	wg.Wait()
}
