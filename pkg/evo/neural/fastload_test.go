package neural

import (
	"math"
	"path"
	"sync"
	"testing"

	gjneural "github.com/NullPunktsystems/Gongjang-core/pkg/neural"
)

func TestFastLoadExactParityWithCore(t *testing.T) {
	allSpecs := []string{
		"airfoil_surrogate_v1.json.gz",
		"fighter_wing_surrogate_v1.json.gz",
		"stealth_rcs_v1.json.gz",
		"propulsion_cycle_v1.json.gz",
		"fbw_autotuner_v1.json.gz",
		"structures_flutter_v1.json.gz",
		"inverse_designer_v1.json.gz",
		"airframe_bug_doctor_v1.json.gz",
		"stability_trim_advisor_v1.json.gz",
		"stealth_rcs_advisor_v1.json.gz",
		"structural_flutter_oracle_v1.json.gz",
		"bay_packaging_critic_v1.json.gz",
	}

	for _, fname := range allSpecs {
		t.Run(fname, func(t *testing.T) {
			rawGZ, err := pretrainedFS.ReadFile(path.Join("weights", fname))
			if err != nil {
				t.Fatalf("read embedded %s: %v", fname, err)
			}
			refEns, err := gjneural.LoadResNetCheckpointGZ(rawGZ)
			if err != nil {
				t.Fatalf("core LoadResNetCheckpointGZ(%s): %v", fname, err)
			}
			fastEns, err := loadEmbeddedResNetGZ(fname)
			if err != nil {
				t.Fatalf("loadEmbeddedResNetGZ(%s): %v", fname, err)
			}

			x := make([]float64, len(refEns.Checkpoint.InputNames))
			copy(x, refEns.Checkpoint.XMean)
			for i := range x {
				x[i] += 0.25 * refEns.Checkpoint.XStd[i]
			}

			var refPred, fastPred ResNetPrediction
			refEns.PredictInto(x, &refPred)
			fastEns.PredictInto(x, &fastPred)

			if len(refPred.Mean) != len(fastPred.Mean) {
				t.Fatalf("outDim mismatch: got %d, want %d", len(fastPred.Mean), len(refPred.Mean))
			}
			for d := range refPred.Mean {
				if diff := math.Abs(refPred.Mean[d] - fastPred.Mean[d]); diff > 1e-12 {
					t.Fatalf("mean[%d] drift = %e (ref=%v fast=%v)", d, diff, refPred.Mean[d], fastPred.Mean[d])
				}
				if diff := math.Abs(refPred.TotalStd[d] - fastPred.TotalStd[d]); diff > 1e-12 {
					t.Fatalf("total_std[%d] drift = %e", d, diff)
				}
			}
		})
	}
}

func TestFastLoadConcurrentRace(t *testing.T) {
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ens, err := loadEmbeddedResNetGZ("airframe_bug_doctor_v1.json.gz")
			if err != nil {
				t.Errorf("loadEmbeddedResNetGZ: %v", err)
				return
			}
			var pred ResNetPrediction
			x := make([]float64, len(ens.Checkpoint.InputNames))
			ens.PredictInto(x, &pred)
			if len(pred.Mean) == 0 {
				t.Errorf("empty prediction")
			}
		}()
	}
	wg.Wait()
}

func BenchmarkResNetPredictIntoAirfoil(b *testing.B) {
	ens, err := LoadPretrainedAirfoil()
	if err != nil {
		b.Fatalf("LoadPretrainedAirfoil: %v", err)
	}
	x := make([]float64, len(ens.Checkpoint.InputNames))
	copy(x, ens.Checkpoint.XMean)
	var pred ResNetPrediction
	ens.PredictInto(x, &pred)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ens.PredictInto(x, &pred)
	}
}

func BenchmarkSuitePredictStealthRCS(b *testing.B) {
	s := NewSuite()
	in := StealthRCSInput{
		ChineAngleDeg: 30, Fineness: 9, LESweepDeg: 40, TESweepDeg: -10,
		VTailCantDeg: 34, SDuctOffset: 0.4, WingAreaM2: 60, SpanM: 14, AspectRatio: 3.5,
	}
	if _, err := s.PredictStealthRCS(in); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := s.PredictStealthRCS(in); err != nil {
			b.Fatal(err)
		}
	}
}
