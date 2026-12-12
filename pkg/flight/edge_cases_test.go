package flight

import (
	"context"
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertStateFinite(t *testing.T, label string, s State6DOF) {
	t.Helper()
	vals := []float64{
		s.TimeS, s.LatRad, s.LonRad, s.AltM,
		s.VelBody.X, s.VelBody.Y, s.VelBody.Z,
		s.OmegaBody.X, s.OmegaBody.Y, s.OmegaBody.Z,
		s.Quat.W, s.Quat.X, s.Quat.Y, s.Quat.Z,
	}
	for i, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("%s: non-finite state field[%d]=%v in %+v", label, i, v, s)
		}
	}
	if drift := math.Abs(s.Quat.Norm() - 1.0); drift > 1e-12 {
		t.Fatalf("%s: quaternion norm drift = %.3e (> 1e-12), quat=%+v", label, drift, s.Quat)
	}
}

func TestEdgeCases_TrimLowAirspeedAndAftCG(t *testing.T) {
	// 1. Low airspeed (near/below stall): trim must remain finite, bounded, and unit-norm.
	for _, tas := range []float64{5.0, 12.0, 20.0, 30.0} {
		ac := makeTestAircraft()
		ac.Flags.FlatEarth = true
		ac.Flags.DisableEarthRotation = true
		tr, err := SolveTrim(ac, TrimRequest{Mode: TrimLevelCruise, TAS: tas, AltM: 1000.0})
		if err != nil {
			t.Fatalf("SolveTrim(TAS=%.1f) unexpected error: %v", tas, err)
		}
		if math.IsNaN(tr.Diagnostics.FinalResidual) || math.IsInf(tr.Diagnostics.FinalResidual, 0) {
			t.Fatalf("SolveTrim(TAS=%.1f) non-finite FinalResidual: %v", tas, tr.Diagnostics.FinalResidual)
		}
		assertStateFinite(t, "low-tas", tr.State)
		for slot, v := range tr.Input.Controls {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("SolveTrim(TAS=%.1f) control[%d]=%v", tas, slot, v)
			}
		}
		if math.IsNaN(tr.Input.PLA) || math.IsInf(tr.Input.PLA, 0) || tr.Input.PLA < 0 || tr.Input.PLA > 2.0 {
			t.Fatalf("SolveTrim(TAS=%.1f) out-of-bounds PLA=%v", tas, tr.Input.PLA)
		}
	}

	// 2. Aft CG (relaxed static stability: CG shifted aft of MRC so Cm_alpha shifts positive).
	acAft := makeTestAircraft()
	acAft.Flags.FlatEarth = true
	acAft.Flags.DisableEarthRotation = true
	// Shift CG 0.35 m aft of MRC (+X is aft in CAD) to create an aft-CG destabilizing moment arm.
	acAft.CGCAD = math3d.Vec3{X: 3.35}
	trAft, err := SolveTrim(acAft, TrimRequest{Mode: TrimLevelCruise, TAS: 58.0, AltM: 1500.0})
	if err != nil {
		t.Fatalf("SolveTrim(aft CG) error: %v", err)
	}
	assertStateFinite(t, "aft-cg", trAft.State)
	if !trAft.Diagnostics.Converged || trAft.Diagnostics.FinalResidual > 1e-5 {
		t.Fatalf("SolveTrim(aft CG) failed to converge: %+v", trAft.Diagnostics)
	}
	if math.Abs(trAft.Input.Controls[model.SlotElevator]) > 0.5+1e-9 {
		t.Fatalf("aft CG elevator exceeded bounds: %.4f", trAft.Input.Controls[model.SlotElevator])
	}

	// 3. Standard 3-deg approach descent converges cleanly, and steeper-than-glide dive stays finite with PLA=0.
	acDesc := makeTestAircraft()
	acDesc.Flags.FlatEarth = true
	acDesc.Flags.DisableEarthRotation = true
	trDesc, err := SolveTrim(acDesc, TrimRequest{Mode: TrimClimbDescent, TAS: 55.0, AltM: 2000.0, GammaRad: -0.05})
	if err != nil {
		t.Fatalf("SolveTrim(descent) error: %v", err)
	}
	assertStateFinite(t, "descent", trDesc.State)
	if !trDesc.Diagnostics.Converged {
		t.Fatalf("SolveTrim(descent) did not converge: %+v", trDesc.Diagnostics)
	}
	trSteep, err := SolveTrim(acDesc, TrimRequest{Mode: TrimClimbDescent, TAS: 55.0, AltM: 2000.0, GammaRad: -0.15})
	if err != nil {
		t.Fatalf("SolveTrim(steep descent) error: %v", err)
	}
	assertStateFinite(t, "steep-descent", trSteep.State)
	if trSteep.Input.PLA < 0 || trSteep.Input.PLA > 1e-6 {
		t.Fatalf("expected idle PLA=0 in steep dive, got %.4f", trSteep.Input.PLA)
	}

	// 4. Nil aircraft and singular/extreme bank, gamma, beta requests must return clean errors.
	if _, err := SolveTrim(nil, TrimRequest{Mode: TrimLevelCruise, TAS: 60.0}); err == nil {
		t.Fatal("expected error for nil Aircraft6DOF")
	}
	badReqs := []TrimRequest{
		{Mode: TrimSteadyTurn, TAS: 60.0, BankPhiRad: math.Pi / 2},
		{Mode: TrimSteadyTurn, TAS: 60.0, BankPhiRad: -1.5},
		{Mode: TrimClimbDescent, TAS: 60.0, GammaRad: math.Pi / 2},
		{Mode: TrimSteadySideslip, TAS: 60.0, BetaRad: 1.4},
		{Mode: TrimLevelCruise, TAS: 60.0, AltM: math.NaN()},
	}
	ac := makeTestAircraft()
	for i, req := range badReqs {
		if _, err := SolveTrim(ac, req); err == nil {
			t.Errorf("badReqs[%d] (%+v) succeeded, expected error", i, req)
		}
	}
}

func TestEdgeCases_QuaternionUnitNorm1000Steps(t *testing.T) {
	t.Run("trimmed_cruise_1000_steps", func(t *testing.T) {
		ac := makeTestAircraft()
		ac.Flags.FlatEarth = true
		ac.Flags.DisableEarthRotation = true
		tr, err := SolveTrim(ac, TrimRequest{Mode: TrimLevelCruise, TAS: 58.0, AltM: 1500.0})
		if err != nil {
			t.Fatalf("SolveTrim: %v", err)
		}
		st := tr.State
		for i := 0; i < 1000; i++ {
			ac.StepRK4(&st, &tr.Input, 0.01)
			assertStateFinite(t, "cruise", st)
		}
	})

	t.Run("high_rate_tumbling_wgs84_1000_steps", func(t *testing.T) {
		iMat := math3d.Mat3{120, 0, -15, 0, 260, 0, -15, 0, 390}
		iInv, _ := iMat.Inv()
		ac := &Aircraft6DOF{
			MassKg: 450, IBody: iMat, IInvBody: iInv,
			Flags: SimIsolationFlags{DisableAero: true, DisablePropulsion: true},
		}
		st := State6DOF{
			LatRad:    0.65,
			LonRad:    -1.2,
			AltM:      10000.0,
			VelBody:   math3d.Vec3{X: 120, Y: -15, Z: 25},
			OmegaBody: math3d.Vec3{X: 3.5, Y: -2.2, Z: 4.1},
			Quat:      math3d.IdentityQuat(),
		}
		var u ControlInput
		for i := 0; i < 1000; i++ {
			ac.StepRK4(&st, &u, 0.01)
			assertStateFinite(t, "tumble-wgs84", st)
		}
	})

	t.Run("zero_and_nan_initial_quat_recovery_1000_steps", func(t *testing.T) {
		for _, initQ := range []math3d.Quat{
			{},
			{W: math.NaN(), X: 0, Y: 0, Z: 0},
			{W: math.Inf(1), X: 1, Y: 0, Z: 0},
		} {
			ac := makeTestAircraft()
			ac.Flags.DisableAero = true
			ac.Flags.DisablePropulsion = true
			ac.Flags.FlatEarth = true
			st := State6DOF{
				AltM:      1000.0,
				VelBody:   math3d.Vec3{X: 50},
				OmegaBody: math3d.Vec3{X: 0.5, Y: 0.2, Z: -0.3},
				Quat:      initQ,
			}
			var u ControlInput
			ac.StepRK4(&st, &u, 0.01)
			assertStateFinite(t, "quat-recovery-step1", st)
			// Verify no 180-degree flip occurred on step 1 from zero/NaN quat: W should remain near 1.
			if math.Abs(st.Quat.W) < 0.99 {
				t.Fatalf("step 1 from %+v flipped quaternion unexpectedly: %+v", initQ, st.Quat)
			}
			for i := 1; i < 1000; i++ {
				ac.StepRK4(&st, &u, 0.01)
				assertStateFinite(t, "quat-recovery", st)
			}
		}
	})
}

func TestEdgeCases_LinearizeVerticalPitchAndNilHQ(t *testing.T) {
	ac := makeTestAircraft()
	ac.Flags.FlatEarth = true
	ac.Flags.DisableEarthRotation = true

	// Vertical pitch (theta = +pi/2) must not produce NaN/Inf in Linearize12.
	st := State6DOF{
		AltM:      2000.0,
		VelBody:   math3d.Vec3{X: 60.0},
		OmegaBody: math3d.Vec3{X: 0.1, Y: 0.2, Z: 0.3},
		Quat:      math3d.FromEulerZYX(0, math.Pi/2, 0),
	}
	u := ControlInput{PLA: 0.5}
	lm := Linearize12(ac, st, u)
	for r := 0; r < lm.A.Rows; r++ {
		for c := 0; c < lm.A.Cols; c++ {
			v := lm.A.At(r, c)
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("Linearize12 A[%d,%d] = %v at vertical pitch", r, c, v)
			}
		}
	}
	for r := 0; r < lm.B.Rows; r++ {
		for c := 0; c < lm.B.Cols; c++ {
			v := lm.B.At(r, c)
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("Linearize12 B[%d,%d] = %v at vertical pitch", r, c, v)
			}
		}
	}

	if _, err := EvaluateFlyingQualities(nil, 8.0); err == nil {
		t.Fatal("EvaluateFlyingQualities(nil) succeeded, expected error")
	}
	hq, err := EvaluateFlyingQualities(lm, math.NaN())
	if err != nil {
		t.Fatalf("EvaluateFlyingQualities(NaN nOverAlpha) error: %v", err)
	}
	if math.IsNaN(hq.CAP) || math.IsInf(hq.CAP, 0) {
		t.Fatalf("EvaluateFlyingQualities CAP non-finite: %v", hq.CAP)
	}
}

func TestEdgeCases_TelemetryRingAndMonteCarloSafety(t *testing.T) {
	var nilRing *TelemetryRing
	if nilRing.Push(TelemetryFrame{}) {
		t.Fatal("nil TelemetryRing.Push returned true")
	}
	if _, ok := nilRing.Pop(); ok {
		t.Fatal("nil TelemetryRing.Pop returned true")
	}

	// Stress SPSC ring wrap-around under -race.
	ring := NewTelemetryRing(16)
	const total = 2000
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			for !ring.Push(TelemetryFrame{TimeS: float64(i)}) {
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			for {
				if f, ok := ring.Pop(); ok {
					if f.TimeS != float64(i) {
						t.Errorf("ring order mismatch: got %.0f want %d", f.TimeS, i)
						return
					}
					break
				}
			}
		}
	}()
	wg.Wait()

	// Non-finite maneuver inputs must yield 0.
	if v := EvalManeuverInput(ManeuverStep, math.NaN(), 0, 1, 1); v != 0 {
		t.Fatalf("EvalManeuverInput(NaN t) = %v, want 0", v)
	}
	if v := EvalManeuverInput(ManeuverDoublet, 0.5, 0, 1, math.Inf(1)); v != 0 {
		t.Fatalf("EvalManeuverInput(Inf amp) = %v, want 0", v)
	}

	// RunMonteCarlo degenerate inputs must not panic.
	if res, err := RunMonteCarlo(context.Background(), 0, 1, 2, func(int, uint64, func() float64) MonteCarloTrialResult {
		return MonteCarloTrialResult{}
	}); err != nil || len(res) != 0 {
		t.Fatalf("RunMonteCarlo(0) = (%v, %v), want empty nil error", res, err)
	}
	if res, err := RunMonteCarlo(context.Background(), -5, 1, 2, func(int, uint64, func() float64) MonteCarloTrialResult {
		return MonteCarloTrialResult{}
	}); err != nil || len(res) != 0 {
		t.Fatalf("RunMonteCarlo(-5) = (%v, %v), want empty nil error", res, err)
	}
	if _, err := RunMonteCarlo(context.Background(), 4, 1, 2, nil); err == nil {
		t.Fatal("RunMonteCarlo(nil trialFn) succeeded, expected error")
	}

	// StandardAtmo with NaN/Inf altitude must remain finite.
	for _, alt := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -5000, 100000} {
		as := StandardAtmo{}.Sample(alt)
		if math.IsNaN(as.T) || math.IsNaN(as.P) || math.IsNaN(as.Rho) || math.IsNaN(as.SpeedOfSound) || math.IsNaN(as.Mu) {
			t.Fatalf("StandardAtmo.Sample(%v) produced NaN: %+v", alt, as)
		}
	}
}
