package flight

import (
	"math"
	"testing"
)

func TestSolveAllTrimModes(t *testing.T) {
	ac := makeTestAircraft()
	suite, err := SolveAllTrimModes(ac, 55.0, 1500.0, 3.0*math.Pi/180.0, 25.0*math.Pi/180.0, 6.0)
	if err != nil {
		t.Fatalf("SolveAllTrimModes: %v", err)
	}
	if !suite.Level.Trim.Diagnostics.Converged {
		t.Fatalf("level trim did not converge: res=%g", suite.Level.Trim.Diagnostics.FinalResidual)
	}
	if !suite.Climb.Trim.Diagnostics.Converged {
		t.Fatalf("climb trim did not converge: res=%g", suite.Climb.Trim.Diagnostics.FinalResidual)
	}
	if suite.Climb.ClimbRateMS <= 2.0 {
		t.Fatalf("expected positive climb rate > 2 m/s, got %.2f", suite.Climb.ClimbRateMS)
	}
	if suite.Climb.Trim.Input.PLA <= suite.Level.Trim.Input.PLA {
		t.Fatalf("expected climb PLA (%.3f) > level PLA (%.3f)", suite.Climb.Trim.Input.PLA, suite.Level.Trim.Input.PLA)
	}
	if !suite.Turn.Trim.Diagnostics.Converged {
		t.Fatalf("turn trim did not converge: res=%g", suite.Turn.Trim.Diagnostics.FinalResidual)
	}
	if suite.Turn.LoadFactorNz <= 1.05 {
		t.Fatalf("expected banked turn Nz > 1.05, got %.3f", suite.Turn.LoadFactorNz)
	}
	if suite.Turn.TurnRateRadS <= 0 {
		t.Fatalf("expected positive turn rate, got %.4f", suite.Turn.TurnRateRadS)
	}
	if !suite.Crosswind.Trim.Diagnostics.Converged {
		t.Fatalf("crosswind trim did not converge: res=%g", suite.Crosswind.Trim.Diagnostics.FinalResidual)
	}
	if math.Abs(suite.Crosswind.CrabAngleRad) < 0.05 {
		t.Fatalf("expected non-zero crosswind crab angle, got %.4f", suite.Crosswind.CrabAngleRad)
	}
}

func TestDrydenAnd3211ResponseSimulation(t *testing.T) {
	// Verify canonical 3-2-1-1 waveform transitions
	if got := Eval3211(0.1, 0.5, 0.2, 0.05); got != 0 {
		t.Fatalf("pre-start 3211 = %v, want 0", got)
	}
	if got := Eval3211(0.6, 0.5, 0.2, 0.05); got != 0.05 {
		t.Fatalf("3-unit pulse = %v, want +0.05", got)
	}
	if got := Eval3211(1.2, 0.5, 0.2, 0.05); got != -0.05 {
		t.Fatalf("2-unit pulse = %v, want -0.05", got)
	}
	if got := Eval3211(1.55, 0.5, 0.2, 0.05); got != 0.05 {
		t.Fatalf("first 1-unit pulse = %v, want +0.05", got)
	}
	if got := Eval3211(1.75, 0.5, 0.2, 0.05); got != -0.05 {
		t.Fatalf("second 1-unit pulse = %v, want -0.05", got)
	}
	if got := Eval3211(2.0, 0.5, 0.2, 0.05); got != 0 {
		t.Fatalf("post-3211 = %v, want 0", got)
	}

	ac := makeTestAircraft()
	trim, err := SolveTrim(ac, TrimRequest{Mode: TrimLevelCruise, TAS: 55.0, AltM: 1500.0})
	if err != nil {
		t.Fatalf("SolveTrim: %v", err)
	}

	// Simulate 3-2-1-1 + Dryden Moderate turbulence
	trace, err := SimulateResponse(ac, trim, ResponseSimConfig{
		Excitation:   Excitation3211WithDryden,
		Axis:         "pitch",
		AmplitudeRad: 0.035,
		UnitStepS:    0.30,
		StartTimeS:   0.40,
		DurationS:    4.0,
		DtS:          0.02,
		Dryden: &DrydenConfig{
			Severity:  DrydenModerate,
			AltAGLM:   500.0,
			TAS:       55.0,
			WingspanM: 11.0,
			Seed:      99,
		},
	})
	if err != nil {
		t.Fatalf("SimulateResponse: %v", err)
	}
	if len(trace.TimeS) < 150 {
		t.Fatalf("expected >= 150 samples, got %d", len(trace.TimeS))
	}
	var maxGust float64
	for i := range trace.TimeS {
		if math.IsNaN(trace.AlphaDeg[i]) || math.IsInf(trace.AlphaDeg[i], 0) {
			t.Fatalf("non-finite AlphaDeg[%d]", i)
		}
		if math.IsNaN(trace.Nz[i]) || math.IsInf(trace.Nz[i], 0) {
			t.Fatalf("non-finite Nz[%d]", i)
		}
		if math.Abs(trace.GustWMS[i]) > maxGust {
			maxGust = math.Abs(trace.GustWMS[i])
		}
	}
	if maxGust <= 0.05 {
		t.Fatalf("expected non-trivial Dryden vertical gust, got max=%.4f m/s", maxGust)
	}
	if trace.RMSPitchRateDegS <= 0.1 {
		t.Fatalf("expected non-zero pitch rate response under 3-2-1-1, got %.4f deg/s", trace.RMSPitchRateDegS)
	}
}
