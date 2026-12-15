package evo

import (
	"context"
	"math"
	"math/rand"
	randv2 "math/rand/v2"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/evo/topology"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/optim"
)

func TestEdgeCases_NaNInfFitnessAndNSGA2Operators(t *testing.T) {
	nan := math.NaN()
	posInf := math.Inf(1)
	negInf := math.Inf(-1)

	// Empty archive / population sampling must never panic.
	if c := bestCandidate(nil); c.ID != "" {
		t.Fatalf("expected empty candidate for nil slice, got %+v", c)
	}
	if c := bestCandidate([]Candidate{}); c.ID != "" {
		t.Fatalf("expected empty candidate for empty slice, got %+v", c)
	}
	rng := rand.New(rand.NewSource(7))
	if c := tournamentSelect(nil, rng); c.ID != "" {
		t.Fatalf("expected empty candidate for tournamentSelect(nil), got %+v", c)
	}
	if c := tournamentSelect([]Candidate{}, rng); c.ID != "" {
		t.Fatalf("expected empty candidate for tournamentSelect(empty), got %+v", c)
	}

	// bestCandidate must skip leading NaN/Inf and pick the highest finite score.
	pop := []Candidate{
		{ID: "nan-first", ScalarScore: nan, Objectives: []float64{nan, 1.0}, ConstraintViol: nan},
		{ID: "inf-second", ScalarScore: posInf, Objectives: []float64{posInf, 2.0}, ConstraintViol: 0},
		{ID: "valid-low", ScalarScore: 10.0, Objectives: []float64{-10.0, 0.5}, ConstraintViol: 0},
		{ID: "valid-high", ScalarScore: 42.5, Objectives: []float64{-42.5, 0.1}, ConstraintViol: 0},
	}
	best := bestCandidate(pop)
	if best.ID != "valid-high" {
		t.Fatalf("bestCandidate picked %q (score=%v), want valid-high", best.ID, best.ScalarScore)
	}
	if got := tournamentSelect(pop, nil); got.ID != "nan-first" {
		t.Fatalf("tournamentSelect with nil rng should return pop[0], got %q", got.ID)
	}

	// Dominance must treat valid candidates as strictly better than NaN/Inf candidates.
	validCand := Candidate{ID: "valid", ScalarScore: 5, Objectives: []float64{1, 2}, ConstraintViol: 0}
	nanObjCand := Candidate{ID: "nan-obj", ScalarScore: 5, Objectives: []float64{nan, 0}, ConstraintViol: 0}
	nanViolCand := Candidate{ID: "nan-viol", ScalarScore: 5, Objectives: []float64{0, 0}, ConstraintViol: nan}
	if dominates(nanObjCand, validCand) {
		t.Fatalf("candidate with NaN objective must not dominate valid candidate")
	}
	if dominates(nanViolCand, validCand) {
		t.Fatalf("candidate with NaN ConstraintViol must not dominate valid candidate")
	}
	if !dominates(validCand, nanObjCand) {
		t.Fatalf("valid candidate must dominate candidate with NaN objective")
	}
	if dominates(nanObjCand, nanViolCand) {
		t.Fatalf("two invalid candidates must not dominate each other")
	}

	// assignNSGA2Ranks with empty, mismatched objective lengths, and NaN/Inf values.
	assignNSGA2Ranks(nil)
	mixed := []Candidate{
		{ID: "a", ScalarScore: nan, Objectives: []float64{nan, negInf}, ConstraintViol: nan},
		{ID: "b", ScalarScore: 1.0, Objectives: []float64{1.0}, ConstraintViol: 0},
		{ID: "c", ScalarScore: 2.0, Objectives: []float64{2.0, 3.0}, ConstraintViol: 0},
		{ID: "d", ScalarScore: 3.0, Objectives: []float64{posInf, 1.0}, ConstraintViol: 0},
	}
	assignNSGA2Ranks(mixed)
	for _, c := range mixed {
		if math.IsNaN(c.CrowdingDist) {
			t.Fatalf("candidate %q got NaN CrowdingDist", c.ID)
		}
	}

	// clamp and clampGenome edge cases (NaN, Inf, reversed bounds, mismatched lengths).
	if v := clamp(nan, 1.0, 5.0); v != 1.0 {
		t.Fatalf("clamp(NaN, 1, 5) = %v, want 1.0", v)
	}
	if v := clamp(posInf, 1.0, 5.0); v != 5.0 {
		t.Fatalf("clamp(+Inf, 1, 5) = %v, want 5.0", v)
	}
	if v := clamp(negInf, 1.0, 5.0); v != 1.0 {
		t.Fatalf("clamp(-Inf, 1, 5) = %v, want 1.0", v)
	}
	if v := clamp(3.0, 5.0, 1.0); v != 3.0 {
		t.Fatalf("clamp(3, 5, 1) = %v, want 3.0", v)
	}
	clamped := clampGenome([]float64{nan, posInf, 2.5}, []float64{0.0, 0.0}, []float64{1.0, 1.0})
	if len(clamped) != 3 || !allFiniteF64(clamped) {
		t.Fatalf("clampGenome produced non-finite output: %v", clamped)
	}

	// sbxCrossover and polyMutateScaled with NaN genes, mismatched bounds, invalid eta/sigma, nil rng.
	c1, c2 := sbxCrossover([]float64{nan, 0.5, 1.0}, []float64{0.2, posInf}, []float64{0, 0}, []float64{1, 1}, 1.0, nan, rng)
	if !isFiniteF64(c1[0]) || !isFiniteF64(c1[1]) || !isFiniteF64(c2[0]) || !isFiniteF64(c2[1]) {
		t.Fatalf("sbxCrossover leaked non-finite genes: c1=%v c2=%v", c1, c2)
	}
	gMut := []float64{0.5, 0.5, 0.5}
	polyMutateScaled(gMut, []float64{0, 0}, []float64{1, 1}, 1.0, nan, nan, rng)
	polyMutateScaled(gMut, []float64{0, 0}, []float64{1, 1}, 1.0, -5, -1, nil)
	if !allFiniteF64(gMut) {
		t.Fatalf("polyMutateScaled produced non-finite genes: %v", gMut)
	}

	// sanitizeCandidate must scrub NaN/Inf scores, objectives, and metrics.
	san := sanitizeCandidate(Candidate{
		ID:             "bad",
		Part:           PartSDuctNozzle,
		Genome:         []float64{1, 2, 3},
		Objectives:     []float64{nan, 1.0, 2.0},
		ConstraintViol: 0,
		ScalarScore:    posInf,
		Metrics:        map[string]float64{"m": nan},
	})
	if !isFiniteF64(san.ScalarScore) || !isFiniteF64(san.ConstraintViol) || !allFiniteF64(san.Objectives) {
		t.Fatalf("sanitizeCandidate left non-finite fields: %+v", san)
	}

	// pretrainedLCB with short TotalStd and NaN Mean must not panic or return NaN.
	lcb := pretrainedLCB(PartAirfoilCST, neural.ResNetPrediction{
		Mean:     []float64{1, 2, 3, nan},
		TotalStd: []float64{0.1},
	}, nan)
	if !isFiniteF64(lcb) {
		t.Fatalf("pretrainedLCB returned non-finite value: %v", lcb)
	}
}

func TestEdgeCases_ConfigNormalizationAndZeroNegativeGenerations(t *testing.T) {
	nan := math.NaN()
	posInf := math.Inf(1)
	negInf := math.Inf(-1)

	raw := EvolutionConfig{
		PopSize:            -10,
		Generations:        -5,
		CrossoverProb:      nan,
		MutationProb:       posInf,
		MutationSigma:      nan,
		EtaC:               nan,
		EtaM:               negInf,
		FlightMach:         nan,
		TargetMach:         posInf,
		AltitudeM:          nan,
		AlphaDeg:           nan,
		MinThickness:       0.20,
		MaxThickness:       0.05,
		MinStaticMarginPct: nan,
		MaxRCSdBsm:         posInf,
		SurrogateBeta:      nan,
	}
	if ws := raw.WorkloadScore(); ws < 0 {
		t.Fatalf("WorkloadScore must be non-negative for negative PopSize/Generations, got %d", ws)
	}
	cfg := raw.Normalized()
	if cfg.PopSize < 4 || cfg.Generations < 1 {
		t.Fatalf("expected positive PopSize/Generations after Normalized, got pop=%d gen=%d", cfg.PopSize, cfg.Generations)
	}
	if cfg.MinThickness > cfg.MaxThickness {
		t.Fatalf("expected MinThickness <= MaxThickness, got %v > %v", cfg.MinThickness, cfg.MaxThickness)
	}
	for name, v := range map[string]float64{
		"CrossoverProb":      cfg.CrossoverProb,
		"MutationProb":       cfg.MutationProb,
		"MutationSigma":      cfg.MutationSigma,
		"EtaC":               cfg.EtaC,
		"EtaM":               cfg.EtaM,
		"FlightMach":         cfg.FlightMach,
		"TargetMach":         cfg.TargetMach,
		"AltitudeM":          cfg.AltitudeM,
		"AlphaDeg":           cfg.AlphaDeg,
		"MinThickness":       cfg.MinThickness,
		"MaxThickness":       cfg.MaxThickness,
		"MinStaticMarginPct": cfg.MinStaticMarginPct,
		"MaxRCSdBsm":         cfg.MaxRCSdBsm,
		"SurrogateBeta":      cfg.SurrogateBeta,
	} {
		if !isFiniteF64(v) {
			t.Fatalf("EvolutionConfig.Normalized left %s non-finite: %v", name, v)
		}
	}

	me := MAPElitesConfig{
		GridRows:          -3,
		GridCols:          0,
		InitialSamples:    -1,
		Iterations:        0,
		GradSteps:         -4,
		GradStepSize:      nan,
		MutationSigma:     posInf,
		UncertaintyWeight: nan,
	}.Normalized()
	if me.GridRows < 2 || me.GridCols < 2 || me.Iterations < 1 || !isFiniteF64(me.GradStepSize) || !isFiniteF64(me.MutationSigma) || !isFiniteF64(me.UncertaintyWeight) {
		t.Fatalf("MAPElitesConfig.Normalized produced invalid config: %+v", me)
	}

	// optim.LatinHypercube edge cases.
	rng2 := randv2.New(randv2.NewPCG(1, 2))
	if got := optim.LatinHypercube(0, []float64{0}, []float64{1}, rng2); got != nil {
		t.Fatalf("expected nil LHS for n=0, got %v", got)
	}
	if got := optim.LatinHypercube(4, nil, nil, rng2); got != nil {
		t.Fatalf("expected nil LHS for empty bounds, got %v", got)
	}
}

func TestEdgeCases_NilCallbacksEmptyArchiveAndMutateModel(t *testing.T) {
	base, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747 failed: %v", err)
	}

	if _, err := RunEvolution(context.Background(), nil, EvolutionConfig{}, nil); err == nil {
		t.Fatalf("expected error for nil AircraftModel in RunEvolution")
	}
	if _, err := RunMAPElites(context.Background(), nil, EvolutionConfig{}, MAPElitesConfig{}, nil); err == nil {
		t.Fatalf("expected error for nil AircraftModel in RunMAPElites")
	}

	// Nil model in ApplyCandidateToModel must not panic and DoFn must return error.
	nilCmd := ApplyCandidateToModel(nil, Candidate{Part: PartSDuctNozzle})
	if _, _, err := nilCmd.Apply(nil); err == nil {
		t.Fatalf("expected error applying candidate to nil model")
	}

	// mutateModelForCandidate must reject NaN/Inf genes.
	cp, err := base.Clone()
	if err != nil {
		t.Fatalf("Clone failed: %v", err)
	}
	if err := mutateModelForCandidate(cp, Candidate{
		ID:     "nan-gene",
		Part:   PartSDuctNozzle,
		Genome: []float64{math.NaN(), 3.0, 2.0},
	}); err == nil {
		t.Fatalf("expected error for NaN gene in mutateModelForCandidate")
	}

	// RunEvolution with negative Generations, zero PopSize, and nil onProgress callback.
	res, err := RunEvolution(context.Background(), base, EvolutionConfig{
		Part:        PartSDuctNozzle,
		Backend:     BackendCPU,
		PopSize:     0,
		Generations: -3,
		Seed:        99,
	}, nil)
	if err != nil {
		t.Fatalf("RunEvolution with negative Generations & nil callback failed: %v", err)
	}
	if !isFiniteF64(res.Best.ScalarScore) || !isFiniteF64(res.Baseline.ScalarScore) || len(res.ParetoFront) == 0 {
		t.Fatalf("unexpected RunEvolution result: best=%v baseline=%v pareto=%d", res.Best.ScalarScore, res.Baseline.ScalarScore, len(res.ParetoFront))
	}

	// RunMAPElites with nil onProgress and unknown custom BehaviorAxes.
	meRes, err := RunMAPElites(context.Background(), base, EvolutionConfig{
		Part:        PartSDuctNozzle,
		Backend:     BackendCPU,
		Generations: 0,
		Seed:        101,
	}, MAPElitesConfig{
		GridRows:           4,
		GridCols:           4,
		InitialSamples:     6,
		Iterations:         1,
		SurrogateBatchSize: 16,
		GradSteps:          2,
		ExactVerifyPerIter: 2,
		BehaviorAxes:       [2]string{"nonexistent_axis_x", "nonexistent_axis_y"},
	}, nil)
	if err != nil {
		t.Fatalf("RunMAPElites with nil callback failed: %v", err)
	}
	if meRes.MAPElites == nil {
		t.Fatalf("expected non-nil MAPElites archive")
	}
	arch := meRes.MAPElites
	if !isFiniteF64(arch.AxisXMin) || !isFiniteF64(arch.AxisXMax) || !isFiniteF64(arch.AxisYMin) || !isFiniteF64(arch.AxisYMax) {
		t.Fatalf("non-finite archive bounds: X=[%v,%v] Y=[%v,%v]", arch.AxisXMin, arch.AxisXMax, arch.AxisYMin, arch.AxisYMax)
	}
	if !isFiniteF64(arch.QDScore) || !isFiniteF64(arch.CoveragePct) || !isFiniteF64(meRes.Best.ScalarScore) {
		t.Fatalf("non-finite MAP-Elites metrics: qd=%v cov=%v best=%v", arch.QDScore, arch.CoveragePct, meRes.Best.ScalarScore)
	}
}

func TestEdgeCases_SIMPTopologyZeroVolumeAndExtremeDensity(t *testing.T) {
	cases := []struct {
		name string
		cfg  topology.SIMPConfig
	}{
		{
			name: "ZeroVolumeAndNilCtx",
			cfg: topology.SIMPConfig{
				Nx: 8, Ny: 4, WidthM: 0, HeightM: -1, VolumeFrac: 0.0,
				Penal: 0, RMin: -2, MaxIter: 4, ConvTol: 0, AppliedForceN: 0,
			},
		},
		{
			name: "NegativeVolume",
			cfg: topology.SIMPConfig{
				Nx: 8, Ny: 4, WidthM: 1.0, HeightM: 0.4, VolumeFrac: -0.5,
				Penal: 3.0, RMin: 1.5, MaxIter: 4, LoadCase: topology.LoadCaseWingRib,
			},
		},
		{
			name: "ExtremeHighDensity",
			cfg: topology.SIMPConfig{
				Nx: 8, Ny: 4, WidthM: 1.0, HeightM: 0.4, VolumeFrac: 1.5,
				Penal: 25.0, RMin: 1.5, MaxIter: 4, LoadCase: topology.LoadCaseWingRib,
			},
		},
		{
			name: "NaNAndInfInputs",
			cfg: topology.SIMPConfig{
				Nx: 8, Ny: 4, WidthM: math.NaN(), HeightM: math.Inf(1), VolumeFrac: math.NaN(),
				Penal: math.Inf(1), RMin: math.NaN(), MaxIter: 4, ConvTol: math.NaN(),
				AppliedForceN: math.NaN(), GyroidInfill: true, GyroidFreq: math.NaN(),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := topology.RunSIMP(nil, tc.cfg)
			if err != nil {
				t.Fatalf("RunSIMP(%s) failed: %v", tc.name, err)
			}
			if !isFiniteF64(res.InitialCompliance) || !isFiniteF64(res.FinalCompliance) ||
				!isFiniteF64(res.VolumeFraction) || !isFiniteF64(res.MassReductionPct) {
				t.Fatalf("RunSIMP(%s) returned non-finite summary fields: %+v", tc.name, res)
			}
			for i, d := range res.Densities {
				if !isFiniteF64(d) || d < 0 || d > 1 {
					t.Fatalf("RunSIMP(%s) invalid density[%d]=%v", tc.name, i, d)
				}
			}
		})
	}

	// End-to-end RunEvolution(PartWingboxRibTopology) with extreme SIMPConfig & nil callback.
	base, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747 failed: %v", err)
	}
	res, err := RunEvolution(context.Background(), base, EvolutionConfig{
		Part:    PartWingboxRibTopology,
		Backend: BackendCPU,
		SIMPConfig: &topology.SIMPConfig{
			Nx: 8, Ny: 4, VolumeFrac: 0.0, Penal: math.NaN(), MaxIter: 4,
		},
	}, nil)
	if err != nil {
		t.Fatalf("RunEvolution(PartWingboxRibTopology) failed: %v", err)
	}
	if !isFiniteF64(res.Best.ScalarScore) || res.TopologyResult == nil {
		t.Fatalf("invalid wingbox topology result: score=%v topo=%v", res.Best.ScalarScore, res.TopologyResult)
	}
}

func TestEdgeCases_ConcurrentEvolutionRaceSafety(t *testing.T) {
	base, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747 failed: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 4)

	for i := 0; i < 2; i++ {
		seed := int64(200 + i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, rerr := RunEvolution(context.Background(), base, EvolutionConfig{
				Part:        PartSDuctNozzle,
				Backend:     BackendCPU,
				PopSize:     4,
				Generations: 2,
				Seed:        seed,
			}, nil)
			if rerr != nil {
				errCh <- rerr
				return
			}
			if !isFiniteF64(res.Best.ScalarScore) {
				errCh <- context.DeadlineExceeded
			}
		}()
	}

	for i := 0; i < 2; i++ {
		seed := int64(300 + i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, rerr := RunMAPElites(context.Background(), base, EvolutionConfig{
				Part:    PartSDuctNozzle,
				Backend: BackendCPU,
				Seed:    seed,
			}, MAPElitesConfig{
				GridRows:           3,
				GridCols:           3,
				InitialSamples:     6,
				Iterations:         1,
				SurrogateBatchSize: 16,
				GradSteps:          2,
				ExactVerifyPerIter: 2,
			}, nil)
			if rerr != nil {
				errCh <- rerr
				return
			}
			if !isFiniteF64(res.Best.ScalarScore) {
				errCh <- context.DeadlineExceeded
			}
		}()
	}

	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent evolution error: %v", e)
	}
}
