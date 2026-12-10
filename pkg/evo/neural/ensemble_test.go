package neural

import (
	"math"
	"math/rand"
	"testing"
)

func TestNeuralEnsembleNonlinearFitDeterminismAndOODUncertainty(t *testing.T) {
	// Nonlinear 2-input -> 2-output test function (aero-like smooth manifold)
	targetFn := func(x []float64) []float64 {
		y0 := math.Sin(2.0*x[0]) + 0.5*x[1]*x[1] - 0.3*x[0]*x[1]
		y1 := math.Cos(1.5*x[1]) + 0.4*x[0]*x[0]
		return []float64{y0, y1}
	}

	rng := rand.New(rand.NewSource(1234))
	const nTrain = 120
	xs := make([][]float64, nTrain)
	ys := make([][]float64, nTrain)
	for i := 0; i < nTrain; i++ {
		x := []float64{rng.Float64()*2.0 - 1.0, rng.Float64()*2.0 - 1.0} // in-distribution [-1, 1]^2
		xs[i] = x
		ys[i] = targetFn(x)
	}

	cfg := Config{
		InputDim:     2,
		OutputDim:    2,
		HiddenDims:   []int{24, 24},
		EnsembleSize: 5,
		Activation:   "silu",
		LearningRate: 0.015,
		WeightDecay:  1e-4,
		Seed:         42,
	}

	ens1 := NewEnsemble(cfg)
	m1, err := ens1.Fit(xs, ys, 90)
	if err != nil {
		t.Fatalf("Fit failed: %v", err)
	}
	t.Logf("Ensemble (%d params): R2=%.4f MAE=%.4f RMSE=%.4f", ens1.ParameterCount(), m1.R2, m1.MAE, m1.RMSE)
	if m1.R2 <= 0.90 {
		t.Fatalf("expected nonlinear ensemble fit R2 > 0.90, got %.4f", m1.R2)
	}

	// Verify determinism across identical seeds
	ens2 := NewEnsemble(cfg)
	m2, err := ens2.Fit(xs, ys, 90)
	if err != nil {
		t.Fatalf("second Fit failed: %v", err)
	}
	if m1.R2 != m2.R2 || m1.MAE != m2.MAE {
		t.Fatalf("non-deterministic training: R2 %.12g vs %.12g", m1.R2, m2.R2)
	}

	// Verify calibrated epistemic uncertainty: sigma(OOD) > sigma(ID)
	inDistPts := [][]float64{{0.1, -0.2}, {-0.5, 0.4}, {0.3, 0.3}, {-0.2, -0.6}}
	oodPts := [][]float64{{3.5, -3.5}, {-4.0, 4.0}, {3.8, 3.2}, {-3.2, -3.8}}

	avgSigma := func(pts [][]float64) float64 {
		sum := 0.0
		for _, p := range pts {
			_, s := ens1.Predict(p)
			sum += s[0] + s[1]
		}
		return sum / float64(len(pts)*2)
	}
	sigID := avgSigma(inDistPts)
	sigOOD := avgSigma(oodPts)
	t.Logf("Epistemic uncertainty: in-dist sigma=%.4f, OOD sigma=%.4f", sigID, sigOOD)
	if sigOOD <= sigID*1.5 {
		t.Fatalf("expected OOD epistemic sigma (%.4f) significantly > in-distribution sigma (%.4f)", sigOOD, sigID)
	}

	// Verify JSON checkpoint save/load exact prediction parity
	raw, err := ens1.SaveJSON()
	if err != nil {
		t.Fatalf("SaveJSON failed: %v", err)
	}
	restored, err := LoadJSON(raw)
	if err != nil {
		t.Fatalf("LoadJSON failed: %v", err)
	}
	mu1, s1 := ens1.Predict([]float64{0.25, -0.45})
	mu2, s2 := restored.Predict([]float64{0.25, -0.45})
	for d := range mu1 {
		if math.Abs(mu1[d]-mu2[d]) > 1e-12 || math.Abs(s1[d]-s2[d]) > 1e-12 {
			t.Fatalf("checkpoint mismatch at dim %d: (%g,%g) vs (%g,%g)", d, mu1[d], s1[d], mu2[d], s2[d])
		}
	}
}
