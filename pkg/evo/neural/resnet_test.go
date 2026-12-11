package neural

import (
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"os"
	"testing"
	"time"
)

func TestResNetEnsembleCheckpointGZParityAndPretrainedLoader(t *testing.T) {
	ens := NewResNetEnsemble(ResNetConfig{
		Name:         "AirfoilSurrogate-v1",
		Version:      "1.0.0",
		InputNames:   []string{"x0", "x1", "x2"},
		OutputNames:  []string{"y0", "y1"},
		HiddenDim:    24,
		NumBlocks:    2,
		EnsembleSize: 5,
		Seed:         77,
	})

	rng := rand.New(rand.NewSource(99))
	const n = 100
	xs := make([][]float64, n)
	ys := make([][]float64, n)
	for i := 0; i < n; i++ {
		x := []float64{rng.Float64()*2 - 1, rng.Float64()*2 - 1, rng.Float64()*2 - 1}
		xs[i] = x
		ys[i] = []float64{
			2.0*x[0] - 1.2*x[1] + 0.5*x[2] + 0.3*x[0]*x[1],
			-0.8*x[0] + 1.5*x[2] + 0.25*x[1]*x[1],
		}
	}

	valR2, valMAE, cov95, err := ens.FineTune(xs, ys, 80, 0.02)
	if err != nil {
		t.Fatalf("FineTune failed: %v", err)
	}
	t.Logf("Pre-Norm ResNet-MLP Ensemble: ValR2=%.4f ValMAE=%.4f Coverage95=%.2f%%",
		valR2, valMAE, cov95*100.0)
	if valR2 < 0.85 {
		t.Fatalf("expected ValR2 >= 0.85 after fine-tuning, got %.4f", valR2)
	}

	// Verify SaveResNetCheckpointGZ / LoadResNetCheckpointGZ exact numerical parity (<1e-12)
	gzRaw, err := ens.SaveResNetCheckpointGZ()
	if err != nil {
		t.Fatalf("SaveResNetCheckpointGZ failed: %v", err)
	}
	loaded, err := LoadResNetCheckpointGZ(gzRaw)
	if err != nil {
		t.Fatalf("LoadResNetCheckpointGZ failed: %v", err)
	}

	probe := []float64{0.35, -0.42, 0.18}
	p1 := ens.Predict(probe)
	p2 := loaded.Predict(probe)
	for d := range p1.Mean {
		if math.Abs(p1.Mean[d]-p2.Mean[d]) > 1e-12 || math.Abs(p1.TotalStd[d]-p2.TotalStd[d]) > 1e-12 {
			t.Fatalf("gzip checkpoint prediction mismatch at dim %d: %+v vs %+v", d, p1, p2)
		}
	}

	// Verify LoadPretrained* gracefully returns ErrNotTrained or a valid ensemble
	if _, err := LoadPretrainedAirfoil(); err != nil && !errors.Is(err, ErrNotTrained) {
		t.Fatalf("unexpected LoadPretrainedAirfoil error: %v", err)
	}
	if _, err := LoadPretrainedFighterWing(); err != nil && !errors.Is(err, ErrNotTrained) {
		t.Fatalf("unexpected LoadPretrainedFighterWing error: %v", err)
	}

	t0 := time.Now()
	const nBench = 200
	for i := 0; i < nBench; i++ {
		_ = loaded.Predict(probe)
	}
	t.Logf("Pre-Norm ResNet-MLP 5-member inference: %v / candidate (under -race)", time.Since(t0)/nBench)
}

type parityFixture struct {
	Name    string `json:"name"`
	Samples []struct {
		X        []float64 `json:"x"`
		Mean     []float64 `json:"mean"`
		TotalStd []float64 `json:"total_std"`
	} `json:"samples"`
}

func TestColabL4PretrainedGoVsPyTorchParity(t *testing.T) {
	cases := []struct {
		name        string
		loadFn      func() (*ResNetEnsemble, error)
		fixturePath string
		minValR2    float64
	}{
		{
			name:        "AirfoilSurrogate-v1",
			loadFn:      LoadPretrainedAirfoil,
			fixturePath: "testdata/airfoil_surrogate_v1_parity.json",
			minValR2:    0.95,
		},
		{
			name:        "FighterWingStealthSurrogate-v1",
			loadFn:      LoadPretrainedFighterWing,
			fixturePath: "testdata/fighter_wing_surrogate_v1_parity.json",
			minValR2:    0.80,
		},
		{
			name:        "StealthRCS-v1",
			loadFn:      func() (*ResNetEnsemble, error) { return DefaultSuite().Model(ModelStealthRCS) },
			fixturePath: "testdata/stealth_rcs_v1_parity.json",
			minValR2:    0.88,
		},
		{
			name:        "PropulsionCycle-v1",
			loadFn:      func() (*ResNetEnsemble, error) { return DefaultSuite().Model(ModelPropulsionCycle) },
			fixturePath: "testdata/propulsion_cycle_v1_parity.json",
			minValR2:    0.80,
		},
		{
			name:        "FBWAutotuner-v1",
			loadFn:      func() (*ResNetEnsemble, error) { return DefaultSuite().Model(ModelFBWAutotuner) },
			fixturePath: "testdata/fbw_autotuner_v1_parity.json",
			minValR2:    0.90,
		},
		{
			name:        "StructuresFlutter-v1",
			loadFn:      func() (*ResNetEnsemble, error) { return DefaultSuite().Model(ModelStructuresFlutter) },
			fixturePath: "testdata/structures_flutter_v1_parity.json",
			minValR2:    0.95,
		},
		{
			name:        "InverseDesigner-v1",
			loadFn:      func() (*ResNetEnsemble, error) { return DefaultSuite().Model(ModelInverseDesigner) },
			fixturePath: "testdata/inverse_designer_v1_parity.json",
			minValR2:    0.98,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ens, err := tc.loadFn()
			if err != nil {
				t.Fatalf("load pretrained %s failed: %v", tc.name, err)
			}
			if ens.Checkpoint.ValR2 < tc.minValR2 {
				t.Fatalf("expected ValR2 >= %.2f, got %.4f", tc.minValR2, ens.Checkpoint.ValR2)
			}

			raw, err := os.ReadFile(tc.fixturePath)
			if err != nil {
				t.Fatalf("read parity fixture %s: %v", tc.fixturePath, err)
			}
			var fix parityFixture
			if err := json.Unmarshal(raw, &fix); err != nil {
				t.Fatalf("parse parity fixture: %v", err)
			}
			if len(fix.Samples) != 10 {
				t.Fatalf("expected 10 parity samples, got %d", len(fix.Samples))
			}

			maxMeanErr := 0.0
			maxStdErr := 0.0
			for si, s := range fix.Samples {
				pred := ens.Predict(s.X)
				if len(pred.Mean) != len(s.Mean) || len(pred.TotalStd) != len(s.TotalStd) {
					t.Fatalf("sample %d output dim mismatch: got %d, want %d", si, len(pred.Mean), len(s.Mean))
				}
				for d := range s.Mean {
					mAbs := math.Abs(pred.Mean[d] - s.Mean[d])
					mRel := mAbs / math.Max(1.0, math.Abs(s.Mean[d]))
					if mRel > maxMeanErr {
						maxMeanErr = mRel
					}
					if mRel > 2e-4 {
						t.Fatalf("sample %d dim %d mean parity mismatch: go=%.8g pytorch=%.8g (rel=%.3e)",
							si, d, pred.Mean[d], s.Mean[d], mRel)
					}

					sAbs := math.Abs(pred.TotalStd[d] - s.TotalStd[d])
					sRel := sAbs / math.Max(1.0, math.Abs(s.TotalStd[d]))
					if sRel > maxStdErr {
						maxStdErr = sRel
					}
					// Note: NVIDIA L4 CUDA uses TF32/FP32 matmuls while Go uses FP64, so
					// mixture variance sqrt(mean(exp(lv)+mu^2)-mu_ens^2) has ~2e-3 TF32 rounding.
					if sRel > 5e-3 {
						t.Fatalf("sample %d dim %d std parity mismatch: go=%.8g pytorch=%.8g (rel=%.3e)",
							si, d, pred.TotalStd[d], s.TotalStd[d], sRel)
					}
				}
			}
			t.Logf("%s (GPU=%s, N=%d, ValR2=%.4f, Cov95=%.1f%%): 10/10 Go-vs-PyTorch parity PASS (maxMeanRel=%.3e, maxStdRel=%.3e)",
				tc.name, ens.Checkpoint.TrainedOnGPU, ens.Checkpoint.NumSamples,
				ens.Checkpoint.ValR2, ens.Checkpoint.Coverage95*100.0, maxMeanErr, maxStdErr)
		})
	}
}

func TestResNetEnsembleForwardWithGradFiniteDiffParity(t *testing.T) {
	activations := []string{"silu", "gelu", "relu", "tanh"}
	const eps = 1e-6

	for _, act := range activations {
		t.Run(act, func(t *testing.T) {
			ens := NewResNetEnsemble(ResNetConfig{
				Name:         "GradCheck-" + act,
				InputNames:   []string{"x0", "x1", "x2", "x3"},
				OutputNames:  []string{"y0", "y1", "y2"},
				HiddenDim:    16,
				NumBlocks:    3,
				Activation:   act,
				EnsembleSize: 3,
				Seed:         101,
			})
			// Non-trivial z-score statistics and affine LayerNorm parameters.
			ens.Checkpoint.XMean = []float64{1.2, -0.5, 10.0, 0.04}
			ens.Checkpoint.XStd = []float64{2.5, 0.8, 4.0, 0.02}
			ens.Checkpoint.YMean = []float64{-3.0, 50.0, 0.7}
			ens.Checkpoint.YStd = []float64{4.2, 12.5, 0.3}
			for mi := range ens.Checkpoint.Members {
				for bi := range ens.Checkpoint.Members[mi].Blocks {
					for j := range ens.Checkpoint.Members[mi].Blocks[bi].LN.Gamma {
						ens.Checkpoint.Members[mi].Blocks[bi].LN.Gamma[j] = 0.7 + 0.05*float64(j)
						ens.Checkpoint.Members[mi].Blocks[bi].LN.Beta[j] = -0.1 + 0.02*float64(j)
					}
				}
				for j := range ens.Checkpoint.Members[mi].FinalLN.Gamma {
					ens.Checkpoint.Members[mi].FinalLN.Gamma[j] = 1.2 - 0.03*float64(j)
					ens.Checkpoint.Members[mi].FinalLN.Beta[j] = 0.05 * float64(j)
				}
			}

			x := []float64{1.75, -0.22, 8.6, 0.051}
			w := []float64{1.5, -0.75, 2.25}

			pred, jac, gradX := ens.ForwardWithGrad(x, w)
			predS, gradXS := ens.ScalarGrad(x, w)
			predRef := ens.Predict(x)

			for d := range predRef.Mean {
				if math.Abs(pred.Mean[d]-predRef.Mean[d]) > 1e-12 {
					t.Fatalf("ForwardWithGrad mean[%d] mismatch: got %.12g want %.12g", d, pred.Mean[d], predRef.Mean[d])
				}
				if math.Abs(predS.Mean[d]-predRef.Mean[d]) > 1e-12 {
					t.Fatalf("ScalarGrad mean[%d] mismatch: got %.12g want %.12g", d, predS.Mean[d], predRef.Mean[d])
				}
			}

			maxJacErr := 0.0
			for i := range x {
				xp := append([]float64(nil), x...)
				xm := append([]float64(nil), x...)
				xp[i] += eps
				xm[i] -= eps
				pp := ens.Predict(xp)
				pm := ens.Predict(xm)

				fdScalar := 0.0
				for d := range pp.Mean {
					fd := (pp.Mean[d] - pm.Mean[d]) / (2.0 * eps)
					err := math.Abs(jac[d][i] - fd)
					if err > maxJacErr {
						maxJacErr = err
					}
					if err > 1e-4 {
						t.Fatalf("act=%s J[%d][%d] analytic=%.10g fd=%.10g (|err|=%.3e)", act, d, i, jac[d][i], fd, err)
					}
					fdScalar += w[d] * fd
				}
				if math.Abs(gradX[i]-fdScalar) > 1e-4 {
					t.Fatalf("act=%s gradX[%d] analytic=%.10g fd=%.10g", act, i, gradX[i], fdScalar)
				}
				if math.Abs(gradXS[i]-gradX[i]) > 1e-11 {
					t.Fatalf("act=%s ScalarGrad[%d]=%.12g != ForwardWithGrad gradX[%d]=%.12g", act, i, gradXS[i], i, gradX[i])
				}
			}
			t.Logf("ResNetEnsemble(%s) max Jacobian |analytic - fd| = %.3e", act, maxJacErr)
		})
	}
}

func BenchmarkResNetPredictAirfoil(b *testing.B) {
	ens, err := LoadPretrainedAirfoil()
	if err != nil {
		b.Fatalf("LoadPretrainedAirfoil: %v", err)
	}
	x := make([]float64, len(ens.Checkpoint.InputNames))
	copy(x, ens.Checkpoint.XMean)
	b.ReportAllocs()
	b.ResetTimer()
	var sink ResNetPrediction
	for i := 0; i < b.N; i++ {
		sink = ens.Predict(x)
	}
	_ = sink
}

func BenchmarkResNetPredictStealthRCS(b *testing.B) {
	ens, err := DefaultSuite().Model(ModelStealthRCS)
	if err != nil {
		b.Fatalf("ModelStealthRCS: %v", err)
	}
	x := make([]float64, len(ens.Checkpoint.InputNames))
	copy(x, ens.Checkpoint.XMean)
	b.ReportAllocs()
	b.ResetTimer()
	var sink ResNetPrediction
	for i := 0; i < b.N; i++ {
		sink = ens.Predict(x)
	}
	_ = sink
}

func BenchmarkNewSuiteColdLoadAll7(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s := NewSuite()
		st := s.LoadedSuiteStatus()
		if len(st) != 7 {
			b.Fatalf("expected 7 models, got %d", len(st))
		}
	}
}
