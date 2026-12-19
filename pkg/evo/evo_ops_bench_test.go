package evo

import (
	"context"
	"math"
	"math/rand"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func makeBenchCandidates(n, nVars, nObj int, seed int64) []Candidate {
	rng := rand.New(rand.NewSource(seed))
	out := make([]Candidate, n)
	for i := 0; i < n; i++ {
		g := make([]float64, nVars)
		for d := 0; d < nVars; d++ {
			g[d] = rng.Float64()
		}
		objs := make([]float64, nObj)
		for o := 0; o < nObj; o++ {
			objs[o] = rng.Float64() * 100.0
		}
		viol := 0.0
		if i%9 == 0 {
			viol = rng.Float64() * 5.0
		}
		out[i] = Candidate{
			ID:             "cand",
			Part:           PartFullAircraft,
			Genome:         g,
			Objectives:     objs,
			ConstraintViol: viol,
			ScalarScore:    -objs[0] - viol,
		}
	}
	return out
}

func BenchmarkAssignNSGA2Ranks_128(b *testing.B) {
	base := makeBenchCandidates(128, 11, 4, 42)
	work := make([]Candidate, len(base))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		copy(work, base)
		assignNSGA2Ranks(work)
	}
}

func BenchmarkSBXCrossoverAndPolyMutate(b *testing.B) {
	const nVars = 11
	lo := []float64{-35, 3.5, 0.18, 0.035, 0.12, 0.25, 15, 6, 18, 0.2, 0.2}
	hi := []float64{55, 6.5, 0.65, 0.12, 0.35, 0.55, 42, 14, 42, 2.5, 0.4}
	p1 := []float64{25, 4.8, 0.30, 0.06, 0.22, 0.38, 28, 9.5, 28, 0.6, 0.28}
	p2 := []float64{38, 5.4, 0.24, 0.05, 0.19, 0.44, 32, 11.0, 34, 1.1, 0.31}
	rng := rand.New(rand.NewSource(7))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c1, c2 := sbxCrossover(p1, p2, lo, hi, 0.9, 15.0, rng)
		polyMutateScaled(c1, lo, hi, 1.0/float64(nVars), 20.0, 0.25, rng)
		polyMutateScaled(c2, lo, hi, 1.0/float64(nVars), 20.0, 0.25, rng)
	}
}

func BenchmarkSurrogateEnsembleFitPredictGrad(b *testing.B) {
	rng := rand.New(rand.NewSource(99))
	const (
		nSamples = 24
		inDim    = 11
		outDim   = 3
		nBatch   = 256
	)
	xs := make([][]float64, nSamples)
	ys := make([][]float64, nSamples)
	for i := 0; i < nSamples; i++ {
		xs[i] = make([]float64, inDim)
		ys[i] = make([]float64, outDim)
		for d := 0; d < inDim; d++ {
			xs[i][d] = rng.Float64()*2 - 1
		}
		ys[i][0] = xs[i][0]*2.0 - xs[i][1]*xs[i][2] + 0.5*xs[i][3]
		ys[i][1] = xs[i][4] + 0.3*xs[i][5]
		ys[i][2] = -xs[i][6] + xs[i][7]*xs[i][8]
	}
	batch := make([][]float64, nBatch)
	for i := 0; i < nBatch; i++ {
		batch[i] = make([]float64, inDim)
		for d := 0; d < inDim; d++ {
			batch[i][d] = rng.Float64()*2 - 1
		}
	}
	weights := []float64{1.0, 0.2, 0.2}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		surr := newMAPElitesSurrogate(inDim, outDim, 42)
		if _, err := surr.Fit(xs, ys, 24); err != nil {
			b.Fatal(err)
		}
		for j := 0; j < nBatch; j++ {
			surr.Predict(batch[j])
		}
		for j := 0; j < 16; j++ {
			surr.ScalarGrad(batch[j], weights)
		}
	}
}

func newMAPElitesSurrogate(inDim, outDim int, seed int64) ensembleSurrogate {
	return ensembleSurrogate{
		ens: newFastMLPEnsemble(inDim, outDim, []int{32, 32}, 5, 0.012, 1e-4, seed+4099),
	}
}

func TestFastMLPEnsembleGradParityAndConcurrency(t *testing.T) {
	rng := rand.New(rand.NewSource(123))
	const (
		nSamples = 32
		inDim    = 6
		outDim   = 3
	)
	xs := make([][]float64, nSamples)
	ys := make([][]float64, nSamples)
	for i := 0; i < nSamples; i++ {
		xs[i] = make([]float64, inDim)
		ys[i] = make([]float64, outDim)
		for d := 0; d < inDim; d++ {
			xs[i][d] = rng.Float64()*2 - 1
		}
		ys[i][0] = 2.0*xs[i][0] - xs[i][1]*xs[i][2] + 0.5*xs[i][3]
		ys[i][1] = xs[i][4] + 0.3*xs[i][5]
		ys[i][2] = -xs[i][0] + 0.7*xs[i][2]
	}
	ens := newFastMLPEnsemble(inDim, outDim, []int{16, 16}, 5, 0.015, 1e-4, 77)
	r2, err := ens.Fit(xs, ys, 40)
	if err != nil {
		t.Fatalf("Fit failed: %v", err)
	}
	if !isFiniteF64(r2) || r2 < 0.70 {
		t.Fatalf("expected high training R2, got %.4f", r2)
	}

	// Verify exact analytical ScalarGrad against central finite differences.
	x := []float64{0.25, -0.4, 0.7, 0.1, -0.8, 0.5}
	w := []float64{1.0, -0.5, 0.3}
	mean, std, grad := ens.ScalarGrad(x, w)
	if len(mean) != outDim || len(std) != outDim || len(grad) != inDim {
		t.Fatalf("unexpected dims: mean=%d std=%d grad=%d", len(mean), len(std), len(grad))
	}
	const eps = 1e-6
	var diffSq, refSq float64
	for d := 0; d < inDim; d++ {
		xp := append([]float64(nil), x...)
		xm := append([]float64(nil), x...)
		xp[d] += eps
		xm[d] -= eps
		mp, _ := ens.Predict(xp)
		mm, _ := ens.Predict(xm)
		var lp, lm float64
		for o := 0; o < outDim; o++ {
			lp += w[o] * mp[o]
			lm += w[o] * mm[o]
		}
		fd := (lp - lm) / (2.0 * eps)
		diffSq += (grad[d] - fd) * (grad[d] - fd)
		refSq += fd * fd
	}
	relErr := math.Sqrt(diffSq / math.Max(1e-18, refSq))
	if relErr > 1e-6 {
		t.Fatalf("ScalarGrad finite-difference rel L2 err = %.3e > 1e-6", relErr)
	}

	// Concurrent Predict/ScalarGrad/AcquisitionLCB stress test under -race.
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 64; i++ {
				m, s := ens.Predict(x)
				if !isFiniteF64(m[0]) || !isFiniteF64(s[0]) {
					t.Errorf("non-finite predict: %v %v", m, s)
				}
				if lcb := ens.AcquisitionLCB(x, 1.25); !isFiniteF64(lcb) {
					t.Errorf("non-finite lcb: %v", lcb)
				}
				_, _, gx := ens.ScalarGrad(x, w)
				if !isFiniteF64(gx[0]) {
					t.Errorf("non-finite grad: %v", gx)
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestAssignNSGA2RanksExactEquivalence(t *testing.T) {
	pop := makeBenchCandidates(64, 5, 4, 314)
	// Inject NaN/Inf and duplicate objective edge cases.
	pop[7].Objectives[1] = math.NaN()
	pop[13].ConstraintViol = math.Inf(1)
	pop[21].Objectives = append([]float64(nil), pop[20].Objectives...)
	pop[21].ConstraintViol = pop[20].ConstraintViol

	got := append([]Candidate(nil), pop...)
	assignNSGA2Ranks(got)

	// Reference naive O(N^2) rank calculation.
	ref := append([]Candidate(nil), pop...)
	n := len(ref)
	domSet := make([][]int, n)
	domCount := make([]int, n)
	for p := 0; p < n; p++ {
		for q := 0; q < n; q++ {
			if p == q {
				continue
			}
			if dominates(ref[p], ref[q]) {
				domSet[p] = append(domSet[p], q)
			} else if dominates(ref[q], ref[p]) {
				domCount[p]++
			}
		}
	}
	var cur []int
	for p := 0; p < n; p++ {
		if domCount[p] == 0 {
			ref[p].Rank = 0
			cur = append(cur, p)
		}
	}
	for r := 0; len(cur) > 0; r++ {
		var next []int
		for _, p := range cur {
			for _, q := range domSet[p] {
				domCount[q]--
				if domCount[q] == 0 {
					ref[q].Rank = r + 1
					next = append(next, q)
				}
			}
		}
		cur = next
	}
	for i := 0; i < n; i++ {
		if got[i].Rank != ref[i].Rank {
			t.Fatalf("candidate %d rank mismatch: got %d want %d", i, got[i].Rank, ref[i].Rank)
		}
		if math.IsNaN(got[i].CrowdingDist) {
			t.Fatalf("candidate %d produced NaN CrowdingDist", i)
		}
	}
}

func BenchmarkRunNSGA2_SDuctNozzle(b *testing.B) {
	base, err := refdata.Ref2B747()
	if err != nil {
		b.Fatal(err)
	}
	cfg := EvolutionConfig{
		Part:                PartSDuctNozzle,
		Objective:           ObjectiveBalanced,
		Backend:             BackendCPU,
		PopSize:             24,
		Generations:         8,
		FlightMach:          0.85,
		AltitudeM:           9000,
		Seed:                42,
		UseNeuralSurrogate:  true,
		SurrogateOversample: 8,
		SurrogateWarmup:     16,
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := RunEvolution(ctx, base, cfg, nil)
		if err != nil || len(res.ParetoFront) == 0 {
			b.Fatalf("RunEvolution failed: %v", err)
		}
	}
}

func BenchmarkRunTradeStudy_2D(b *testing.B) {
	base, err := refdata.Ref2B747()
	if err != nil {
		b.Fatal(err)
	}
	cfg := TradeStudyConfig{
		AxisX:      TradeAxisSpec{Param: TradeParamSweepDeg, Min: 20, Max: 40, Steps: 4},
		AxisY:      &TradeAxisSpec{Param: TradeParamTaper, Min: 0.22, Max: 0.42, Steps: 3},
		FlightMach: 0.78,
		AltitudeM:  9000,
		AlphaDeg:   3.0,
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := RunTradeStudy(ctx, base, cfg)
		if err != nil || len(res.Points) != 12 {
			b.Fatalf("RunTradeStudy failed: %v", err)
		}
	}
}
