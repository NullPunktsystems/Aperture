package flight

import (
	"math"
	"testing"
)

func TestDynamicModeAnimatorAllModes(t *testing.T) {
	ac := makeTestAircraft()
	trim, err := SolveTrim(ac, TrimRequest{Mode: TrimLevelCruise, TAS: 55.0, AltM: 1500.0})
	if err != nil {
		t.Fatalf("SolveTrim: %v", err)
	}
	lm := Linearize12(ac, trim.State, trim.Input)
	hq, err := EvaluateFlyingQualities(lm, 12.0)
	if err != nil {
		t.Fatalf("EvaluateFlyingQualities: %v", err)
	}

	anim, err := NewDynamicModeAnimator(lm, hq, 55.0)
	if err != nil {
		t.Fatalf("NewDynamicModeAnimator: %v", err)
	}
	modes := anim.Modes()
	if len(modes) < 4 {
		t.Fatalf("expected >= 4 dynamic modes, got %d", len(modes))
	}

	expectedKinds := []DynamicModeKind{ModeShortPeriod, ModePhugoid, ModeDutchRoll, ModeSpiral}
	for _, kind := range expectedKinds {
		if !anim.SetActiveMode(kind) {
			t.Fatalf("mode %q not found in animator", kind)
		}
		if anim.ActiveMode() != kind {
			t.Fatalf("ActiveMode() = %q, want %q", anim.ActiveMode(), kind)
		}
		anim.SetExaggeration(1.5)
		anim.SetTimeScale(1.0)
		anim.SetPlaying(true)

		var maxMotion float64
		for step := 0; step < 30; step++ {
			fr := anim.Step(0.1)
			if fr.Kind != kind {
				t.Fatalf("frame kind = %q, want %q", fr.Kind, kind)
			}
			for _, v := range []float64{
				fr.DeltaPosCAD.X, fr.DeltaPosCAD.Y, fr.DeltaPosCAD.Z,
				fr.DeltaEulerRad.X, fr.DeltaEulerRad.Y, fr.DeltaEulerRad.Z,
				fr.Quat.W, fr.Quat.X, fr.Quat.Y, fr.Quat.Z,
				fr.Envelope,
			} {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					t.Fatalf("non-finite animation output in mode %q", kind)
				}
			}
			qNorm := fr.Quat.Norm()
			if math.Abs(qNorm-1.0) > 1e-4 {
				t.Fatalf("mode %q produced non-unit quaternion norm=%.6f", kind, qNorm)
			}
			motion := fr.DeltaPosCAD.Norm() + fr.DeltaEulerRad.Norm()
			if motion > maxMotion {
				maxMotion = motion
			}
		}
		if maxMotion < 1e-3 {
			t.Fatalf("mode %q produced near-zero animation motion (max=%.6f)", kind, maxMotion)
		}
	}

	// Deterministic SampleAt check
	anim.SetActiveMode(ModeDutchRoll)
	f1 := anim.SampleAt(1.25)
	f2 := anim.SampleAt(1.25)
	if f1 != f2 {
		t.Fatalf("SampleAt(1.25) is non-deterministic: %+v vs %+v", f1, f2)
	}
}

func TestDynamicModeAnimatorValidation(t *testing.T) {
	if _, err := NewDynamicModeAnimator(nil, nil, 50.0); err == nil {
		t.Fatalf("expected error for nil linear model")
	}
}
