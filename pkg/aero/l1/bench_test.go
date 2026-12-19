package l1

import (
	"context"
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
)

var (
	benchL1PolarSink *PolarResult
	benchL1ClMaxSink float64
)

func BenchmarkL1SolvePolar(b *testing.B) {
	sec := aero.GenerateNACA4(0.02, 0.4, 0.12, 80)
	alphas := make([]float64, 9)
	for i := range alphas {
		alphas[i] = float64(-4+2*i) * math.Pi / 180.0
	}
	ctx := context.Background()
	cfg := DefaultConfig()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := SolvePolar(ctx, sec, 0.25, 2e6, alphas, cfg)
		if err != nil {
			b.Fatalf("SolvePolar: %v", err)
		}
		benchL1PolarSink = res
	}
}

func BenchmarkL1EstimateClMax(b *testing.B) {
	sec := aero.GenerateNACA4(0.02, 0.4, 0.12, 80)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		clm, _, err := EstimateSectionClMax(ctx, sec, 0.20, 1.5e6)
		if err != nil {
			b.Fatalf("EstimateSectionClMax: %v", err)
		}
		benchL1ClMaxSink = clm
	}
}

// TestL1ParallelAndCacheEquivalence verifies that the cached inviscid panel and
// parallel SolvePolar path match single-worker execution identically under -race.
func TestL1ParallelAndCacheEquivalence(t *testing.T) {
	sec := aero.GenerateNACA4(0.02, 0.4, 0.12, 80)
	alphas := []float64{-2 * math.Pi / 180, 0, 4 * math.Pi / 180, 8 * math.Pi / 180, 12 * math.Pi / 180}
	ctx := context.Background()
	cfg := DefaultConfig()

	seq, err := SolvePolar(ctx, sec, 0.25, 2e6, alphas, cfg, aero.WithWorkers(1))
	if err != nil {
		t.Fatalf("sequential SolvePolar: %v", err)
	}
	par, err := SolvePolar(ctx, sec, 0.25, 2e6, alphas, cfg)
	if err != nil {
		t.Fatalf("parallel SolvePolar: %v", err)
	}
	if len(seq.Points) != len(par.Points) {
		t.Fatalf("len mismatch: %d vs %d", len(seq.Points), len(par.Points))
	}
	for i := range seq.Points {
		if math.Abs(seq.Points[i].Cl-par.Points[i].Cl) > 1e-12 ||
			math.Abs(seq.Points[i].Cd-par.Points[i].Cd) > 1e-12 ||
			math.Abs(seq.Points[i].CmC4-par.Points[i].CmC4) > 1e-12 {
			t.Fatalf("point %d mismatch: seq=%+v par=%+v", i, seq.Points[i], par.Points[i])
		}
	}

	// Concurrent stress test for inviscidPanelCache and l1WorkPool under -race.
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, rerr := SolvePolar(ctx, sec, 0.25, 2e6, alphas, cfg)
			if rerr != nil || len(res.Points) != len(alphas) {
				t.Errorf("concurrent SolvePolar failed: %v", rerr)
			}
		}()
	}
	wg.Wait()
}
