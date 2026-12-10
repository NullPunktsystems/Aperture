package surrogate

import (
	"math"
	"testing"
)

func TestPolyharmonicRBFAndKriging(t *testing.T) {
	// Smooth 2D test function f(x, y) = sin(x) + 0.5*cos(y)
	var xs [][]float64
	var ys []float64
	for i := 0; i < 5; i++ {
		for j := 0; j < 5; j++ {
			x := float64(i) * 0.4
			y := float64(j) * 0.4
			xs = append(xs, []float64{x, y})
			ys = append(ys, math.Sin(x)+0.5*math.Cos(y))
		}
	}
	rbf, err := FitPolyharmonicRBF(xs, ys)
	if err != nil {
		t.Fatalf("FitPolyharmonicRBF: %v", err)
	}
	krig, err := FitKriging(xs, ys, nil)
	if err != nil {
		t.Fatalf("FitKriging: %v", err)
	}

	q := []float64{0.6, 1.0}
	want := math.Sin(0.6) + 0.5*math.Cos(1.0)
	if errRBF := math.Abs(rbf.Predict(q) - want); errRBF > 0.01 {
		t.Errorf("RBF error too large: %.5f", errRBF)
	}
	mean, variance := krig.Predict(q)
	if math.Abs(mean-want) > 0.02 || variance <= 0 {
		t.Errorf("Kriging unexpected: mean=%.5f (want %.5f) var=%.5e", mean, want, variance)
	}
	// At a training point, Kriging variance must be near zero
	_, varTrain := krig.Predict(xs[0])
	if varTrain > 1e-6 {
		t.Errorf("Kriging variance at training point too large: %.3e", varTrain)
	}
}
