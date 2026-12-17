package staging_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
)

func sampleTwoStageRocket(interstage staging.InterstageSpec) staging.RocketConfig {
	return staging.RocketConfig{
		Name:           "Nullpunkt Research Sounding Vehicle 2S",
		RefCaliberDiaM: 0.10,
		Nose: staging.NoseSpec{
			Law:     "von_karman",
			LengthM: 0.45,
			MassKg:  0.85,
		},
		PayloadMassKg:      1.40,
		PayloadCGFromNoseM: 0.32,
		LaunchAngleDeg:     88.0,
		LaunchRailLengthM:  6.0,
		WindSpeedMS:        4.5,
		TimeStepS:          0.01,
		Stages: []staging.StageSpec{
			{
				ID:               "S1_BOOSTER",
				Name:             "Stage 1 Booster",
				LengthM:          1.15,
				OuterDiaM:        0.12,
				DryMassKg:        3.80,
				PropellantMassKg: 5.50,
				IspS:             225.0,
				BurnTimeS:        3.2,
				Interstage:       interstage,
				Fins: []staging.StageFinSetSpec{
					{
						Count:                  4,
						RootChordM:             0.26,
						TipChordM:              0.12,
						SemiSpanM:              0.16,
						SweepDistM:             0.11,
						XRootLEFromStageFrontM: 0.86,
					},
				},
			},
			{
				ID:               "S2_SUSTAINER",
				Name:             "Stage 2 Sustainer",
				LengthM:          1.05,
				OuterDiaM:        0.10,
				DryMassKg:        2.40,
				PropellantMassKg: 3.60,
				IspS:             230.0,
				BurnTimeS:        3.8,
				Fins: []staging.StageFinSetSpec{
					{
						Count:                  4,
						RootChordM:             0.20,
						TipChordM:              0.09,
						SemiSpanM:              0.12,
						SweepDistM:             0.09,
						XRootLEFromStageFrontM: 0.82,
					},
				},
			},
		},
		Recovery: &staging.DualDeploySpec{
			MainDeployAltAGLM:     240.0,
			TargetDrogueDescentMS: 21.0,
			TargetMainDescentMS:   5.0,
			SpillHoleRatio:        0.10,
			WindSpeedMS:           4.5,
		},
	}
}

func TestTwoStageVsSingleStageApogeeAndStabilityCalibers(t *testing.T) {
	t.Parallel()

	twoStageCfg := sampleTwoStageRocket(staging.InterstageSpec{
		Kind:                  "conical",
		LengthM:               0.18,
		ForwardDiaM:           0.10,
		AftDiaM:               0.12,
		MassKg:                0.45,
		SeparationCoastDelayS: 0.8,
		IgnitionDelayS:        1.2,
	})
	twoRes, err := staging.SimulateStaging(twoStageCfg)
	if err != nil {
		t.Fatalf("SimulateStaging(2-stage): %v", err)
	}

	// Single-stage comparison carrying the exact same total dry structure (booster + interstage + sustainer)
	// and exact same total propellant mass (5.5 + 3.6 = 9.1 kg) without staging separation mass drop-off.
	singleStageCfg := staging.RocketConfig{
		Name:              "Nullpunkt Single-Stage Equivalent Mass Vehicle",
		RefCaliberDiaM:    0.12,
		Nose:              twoStageCfg.Nose,
		PayloadMassKg:     twoStageCfg.PayloadMassKg,
		LaunchAngleDeg:    twoStageCfg.LaunchAngleDeg,
		LaunchRailLengthM: twoStageCfg.LaunchRailLengthM,
		WindSpeedMS:       twoStageCfg.WindSpeedMS,
		TimeStepS:         twoStageCfg.TimeStepS,
		Stages: []staging.StageSpec{
			{
				ID:               "S1_MONOLITH",
				Name:             "Single Stage Monolith",
				LengthM:          2.38,
				OuterDiaM:        0.12,
				DryMassKg:        3.80 + 0.45 + 2.40,
				PropellantMassKg: 5.50 + 3.60,
				IspS:             227.0,
				BurnTimeS:        7.0,
				Fins: []staging.StageFinSetSpec{
					{
						Count:                  4,
						RootChordM:             0.26,
						TipChordM:              0.12,
						SemiSpanM:              0.16,
						SweepDistM:             0.11,
						XRootLEFromStageFrontM: 2.08,
					},
				},
			},
		},
	}
	singleRes, err := staging.SimulateStaging(singleStageCfg)
	if err != nil {
		t.Fatalf("SimulateStaging(1-stage): %v", err)
	}

	if twoRes.ApogeeAltAGLM <= singleRes.ApogeeAltAGLM*1.12 {
		t.Fatalf("expected 2-stage mass-shedding apogee (%.1f m) to exceed single-stage equivalent (%.1f m) by >12%%",
			twoRes.ApogeeAltAGLM, singleRes.ApogeeAltAGLM)
	}
	if twoRes.MaxVelocityMS <= singleRes.MaxVelocityMS {
		t.Fatalf("expected 2-stage burnout velocity (%.1f m/s) > single-stage (%.1f m/s)",
			twoRes.MaxVelocityMS, singleRes.MaxVelocityMS)
	}

	// Verify staging separation event mass/inertia shedding, coast drag jump, and
	// positive static stability caliber margin pre- and post-staging.
	if len(twoRes.StagingEvents) != 1 {
		t.Fatalf("staging event count = %d, want 1", len(twoRes.StagingEvents))
	}
	ev := twoRes.StagingEvents[0]
	if ev.PostSepMassKg >= ev.PreSepMassKg-3.5 {
		t.Fatalf("expected booster dry+interstage mass drop at separation: pre=%.2f post=%.2f", ev.PreSepMassKg, ev.PostSepMassKg)
	}
	if ev.PostSepInertiaKgM2 >= ev.PreSepInertiaKgM2 {
		t.Fatalf("expected pitch inertia reduction on stage drop: pre=%.3f post=%.3f", ev.PreSepInertiaKgM2, ev.PostSepInertiaKgM2)
	}
	if ev.PreSepCalibers < 1.0 || ev.PostSepCalibers < 1.0 {
		t.Fatalf("expected positive >= 1.0 cal stability pre & post staging, got pre=%.2f cal, post=%.2f cal",
			ev.PreSepCalibers, ev.PostSepCalibers)
	}
	if ev.CoastSepDragJumpCD <= 0 {
		t.Fatalf("expected positive coast-phase separation drag jump, got %.4f", ev.CoastSepDragJumpCD)
	}
	if twoRes.Safety.MinStabilityViolated || twoRes.Safety.MinStabilityCalibers < 1.0 {
		t.Fatalf("expected positive stability margin throughout flight, got min=%.2f cal", twoRes.Safety.MinStabilityCalibers)
	}
}

func TestInterstageDragPenaltyMonotonicity(t *testing.T) {
	t.Parallel()

	// Increasing conical interstage flare/extra form drag penalty must monotonically
	// increase CD_interstage and monotonically decrease achieved apogee altitude.
	penalties := []struct {
		aftDia  float64
		lenM    float64
		extraCD float64
	}{
		{aftDia: 0.10, lenM: 0.10, extraCD: 0.00},
		{aftDia: 0.13, lenM: 0.22, extraCD: 0.08},
		{aftDia: 0.16, lenM: 0.34, extraCD: 0.22},
	}

	var prevCD, prevApogee float64
	for i, p := range penalties {
		cfg := sampleTwoStageRocket(staging.InterstageSpec{
			Kind:                  "conical",
			LengthM:               p.lenM,
			ForwardDiaM:           0.10,
			AftDiaM:               p.aftDia,
			MassKg:                0.40,
			ExtraDragCD:           p.extraCD,
			SeparationCoastDelayS: 0.6,
			IgnitionDelayS:        0.5,
		})
		cfg.Stages[0].OuterDiaM = p.aftDia

		snap, err := staging.EvaluateStackState(cfg, 0, 0.5, true, false, 0.8, 1000.0)
		if err != nil {
			t.Fatalf("EvaluateStackState[%d]: %v", i, err)
		}
		res, err := staging.SimulateStaging(cfg)
		if err != nil {
			t.Fatalf("SimulateStaging[%d]: %v", i, err)
		}
		if i > 0 {
			if snap.CDInterstage <= prevCD {
				t.Fatalf("CDInterstage[%d]=%.5f not strictly greater than %.5f", i, snap.CDInterstage, prevCD)
			}
			if res.ApogeeAltAGLM >= prevApogee {
				t.Fatalf("Apogee[%d]=%.2f m did not decrease monotonically from %.2f m", i, res.ApogeeAltAGLM, prevApogee)
			}
		}
		prevCD = snap.CDInterstage
		prevApogee = res.ApogeeAltAGLM
	}
}

func TestFourStageConfiguratorAndDualDeployTerminalVelocityAccuracy(t *testing.T) {
	t.Parallel()

	// 1. Verify Dual-Deploy Recovery Sizer hits target drogue & main terminal descent
	// velocities within < 1% across spill-hole and wind-drift scenarios.
	rec, err := staging.SizeDualDeployRecovery(staging.DualDeploySpec{
		RecoveryMassKg:        8.5,
		ApogeeAltAGLM:         4200.0,
		LaunchAltMSLM:         150.0,
		MainDeployAltAGLM:     250.0,
		TargetDrogueDescentMS: 22.0,
		TargetMainDescentMS:   5.2,
		DrogueCD:              1.50,
		MainCD:                1.75,
		SpillHoleRatio:        0.12,
		WindSpeedMS:           6.0,
		WindShearTopDeltaMS:   4.0,
	})
	if err != nil {
		t.Fatalf("SizeDualDeployRecovery: %v", err)
	}

	drogueRelErr := math.Abs(rec.DrogueTerminalVelMS-22.0) / 22.0
	mainRelErr := math.Abs(rec.MainLandingVelMS-5.2) / 5.2
	if drogueRelErr >= 0.01 {
		t.Fatalf("drogue terminal descent %.4f m/s missed 22.0 m/s target by %.3f%% (>= 1%%)",
			rec.DrogueTerminalVelMS, drogueRelErr*100.0)
	}
	if mainRelErr >= 0.01 {
		t.Fatalf("main terminal landing descent %.4f m/s missed 5.2 m/s target by %.3f%% (>= 1%%)",
			rec.MainLandingVelMS, mainRelErr*100.0)
	}
	if rec.MainDiameterM <= rec.DrogueDiameterM {
		t.Fatalf("expected D_main (%.3f m) > D_drogue (%.3f m)", rec.MainDiameterM, rec.DrogueDiameterM)
	}
	if rec.DrogueSpillHoleDiaM <= 0 || rec.MainSpillHoleDiaM <= 0 {
		t.Fatal("expected positive spill-hole diameters")
	}
	if rec.DrogueOpeningForceN <= 0 || rec.MainOpeningForceN <= 0 || rec.TotalLateralWindDriftM <= 100.0 {
		t.Fatalf("unexpected shock-cord force or wind drift metrics: %+v", rec)
	}

	// 2. Also verify kinetic-energy-targeted main parachute sizing (< 1% KE accuracy)
	// and 4-stage sounding rocket configurator support.
	recKE, err := staging.SizeDualDeployRecovery(staging.DualDeploySpec{
		RecoveryMassKg:              6.0,
		ApogeeAltAGLM:               2500.0,
		MainDeployAltAGLM:           220.0,
		TargetDrogueDescentMS:       20.0,
		TargetLandingKineticEnergyJ: 75.0, // v = sqrt(2*75/6) = 5.0 m/s
		SpillHoleRatio:              0.10,
	})
	if err != nil {
		t.Fatalf("SizeDualDeployRecovery(KE): %v", err)
	}
	if math.Abs(recKE.LandingKineticEnergyJ-75.0)/75.0 >= 0.01 {
		t.Fatalf("landing KE = %.3f J, want 75.0 J (<1%% error)", recKE.LandingKineticEnergyJ)
	}

	// 3. Verify full 4-stage sounding rocket configurator with tabulated ThrustCurve
	// and safety-limit flags.
	makeStage := func(id string, dia, dry, prop float64, finSpan float64) staging.StageSpec {
		return staging.StageSpec{
			ID:               id,
			Name:             id,
			LengthM:          0.75,
			OuterDiaM:        dia,
			DryMassKg:        dry,
			PropellantMassKg: prop,
			IspS:             220.0,
			ThrustCurve: []staging.ThrustSample{
				{TimeS: 0.0, ThrustN: 1600.0},
				{TimeS: 0.5, ThrustN: 2100.0},
				{TimeS: 2.0, ThrustN: 1500.0},
				{TimeS: 2.5, ThrustN: 0.0},
			},
			Interstage: staging.InterstageSpec{
				Kind:                  "cylindrical",
				LengthM:               0.10,
				MassKg:                0.20,
				SeparationCoastDelayS: 0.3,
				IgnitionDelayS:        0.4,
			},
			Fins: []staging.StageFinSetSpec{
				{Count: 4, RootChordM: 0.22, TipChordM: 0.10, SemiSpanM: finSpan, SweepDistM: 0.08},
			},
		}
	}
	cfg4 := staging.RocketConfig{
		Name:           "Nullpunkt 4-Stage Sounding Probe",
		RefCaliberDiaM: 0.09,
		Nose:           staging.NoseSpec{Law: "tangent_ogive", LengthM: 0.40, MassKg: 0.6},
		PayloadMassKg:  0.9,
		Stages: []staging.StageSpec{
			makeStage("S1", 0.12, 3.2, 4.0, 0.20),
			makeStage("S2", 0.11, 2.4, 3.0, 0.17),
			makeStage("S3", 0.10, 1.8, 2.2, 0.14),
			makeStage("S4", 0.09, 1.2, 1.5, 0.11),
		},
	}
	res4, err := staging.SimulateStaging(cfg4)
	if err != nil {
		t.Fatalf("SimulateStaging(4-stage): %v", err)
	}
	if len(res4.StagingEvents) != 3 {
		t.Fatalf("4-stage staging events = %d, want 3", len(res4.StagingEvents))
	}
	for i, ev := range res4.StagingEvents {
		if ev.PreSepCalibers <= 0 || ev.PostSepCalibers <= 0 {
			t.Fatalf("4-stage event %d non-positive stability calibers: pre=%.2f post=%.2f",
				i, ev.PreSepCalibers, ev.PostSepCalibers)
		}
	}
}
