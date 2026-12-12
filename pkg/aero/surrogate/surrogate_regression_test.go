package surrogate

import (
	"math"
	"testing"
)

func TestSurrogateValidationAndBoundsSafety(t *testing.T) {
	t.Parallel()

	// Zero-dimension sample rows must be rejected without panic.
	if _, err := FitPolyharmonicRBF([][]float64{{}, {}}, []float64{1, 2}); err == nil {
		t.Fatal("expected error for 0-dim RBF samples")
	}
	if _, err := FitKriging([][]float64{{}, {}}, []float64{1, 2}, nil); err == nil {
		t.Fatal("expected error for 0-dim Kriging samples")
	}

	// Ragged sample rows must return an error instead of panicking OOB.
	raggedX := [][]float64{{0, 0}, {1}, {0, 1}}
	if _, err := FitPolyharmonicRBF(raggedX, []float64{1, 2, 3}); err == nil {
		t.Fatal("expected error for ragged RBF samples")
	}
	if _, err := FitKriging(raggedX, []float64{1, 2, 3}, nil); err == nil {
		t.Fatal("expected error for ragged Kriging samples")
	}

	// Non-finite X or Y must be rejected before LU solve.
	validX := [][]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}}
	if _, err := FitPolyharmonicRBF(validX, []float64{1, math.NaN(), 3, 4}); err == nil {
		t.Fatal("expected error for NaN target in FitPolyharmonicRBF")
	}
	if _, err := FitKriging(validX, []float64{1, math.Inf(1), 3, 4}, nil); err == nil {
		t.Fatal("expected error for Inf target in FitKriging")
	}
	nanX := [][]float64{{0, 0}, {1, math.NaN()}, {0, 1}, {1, 1}}
	if _, err := FitPolyharmonicRBF(nanX, []float64{1, 2, 3, 4}); err == nil {
		t.Fatal("expected error for NaN coordinate in FitPolyharmonicRBF")
	}
	if _, err := FitKriging(nanX, []float64{1, 2, 3, 4}, nil); err == nil {
		t.Fatal("expected error for NaN coordinate in FitKriging")
	}

	// Nil receiver and wrong query dimensions must not panic.
	var nilRBF *PolyharmonicRBF
	if got := nilRBF.Predict([]float64{0.5, 0.5}); got != 0 {
		t.Fatalf("nil RBF Predict = %v, want 0", got)
	}
	var nilKrig *Kriging
	if m, v := nilKrig.Predict([]float64{0.5, 0.5}); m != 0 || v != 0 {
		t.Fatalf("nil Kriging Predict = (%v, %v), want (0, 0)", m, v)
	}

	rbf, err := FitPolyharmonicRBF(validX, []float64{0, 1, 1, 2})
	if err != nil {
		t.Fatalf("FitPolyharmonicRBF valid: %v", err)
	}
	krig, err := FitKriging(validX, []float64{0, 1, 1, 2}, nil)
	if err != nil {
		t.Fatalf("FitKriging valid: %v", err)
	}
	for _, badQ := range [][]float64{nil, {0.5}, {0.5, 0.5, 0.5}} {
		if got := rbf.Predict(badQ); got != 0 {
			t.Fatalf("rbf.Predict(len=%d) = %v, want 0", len(badQ), got)
		}
		if m, v := krig.Predict(badQ); m != 0 || v != 0 {
			t.Fatalf("krig.Predict(len=%d) = (%v, %v), want (0, 0)", len(badQ), m, v)
		}
	}
}
