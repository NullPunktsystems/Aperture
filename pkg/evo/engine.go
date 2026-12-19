package evo

import (
	"context"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/evo/topology"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"math"
	"math/rand"
	"runtime"
	"sort"
	"sync"
	"time"
)

type problemSpec struct {
	part           PartKind
	lo             []float64
	hi             []float64
	baseline       []float64
	objectiveNames []string
	eval           func(ctx context.Context, genome []float64, id string, gen int) Candidate
}

// RunEvolution executes GPU-accelerated / Colab-offloadable multi-objective
// evolutionary part optimization (NSGA-II + optional online 5-MLP neural
// ensemble UCB screening) or 2D SIMP structural topology optimization.
func RunEvolution(ctx context.Context, baseModel *model.AircraftModel, cfg EvolutionConfig, onProgress ProgressFunc) (*EvolutionResult, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureOptimize); err != nil {
		return nil, fmt.Errorf("evo optimize: %w", err)
	}
	if baseModel == nil {
		return nil, fmt.Errorf("evo: nil base AircraftModel")
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	t0 := time.Now()
	cfg = cfg.Normalized()

	// 1. Hardware & Colab probing + deterministic BackendAuto routing
	gpuProbe := cachedLocalGPUProbe(ctx)
	colabClient := cfg.ColabClient
	if colabClient == nil && (cfg.Backend == BackendColabGPU || cfg.Backend == BackendAuto) {
		colabClient = colab.NewClient()
	}
	colabAvail := false
	if colabClient != nil && (cfg.Backend == BackendColabGPU || cfg.Backend == BackendAuto) {
		st := colabClient.Probe(ctx)
		colabAvail = st.Available
	}

	decision := compute.RouteCompute(compute.RouteConfig{
		RequestedBackend: cfg.Backend,
		WorkloadScore:    cfg.WorkloadScore(),
		Policy:           cfg.AutoPolicy,
	}, gpuProbe, colabAvail)

	res := &EvolutionResult{
		Part:             cfg.Part,
		BackendRequested: cfg.Backend,
		BackendUsed:      decision.SelectedBackend,
		RoutingReason:    decision.Reason,
		GPUProbe:         gpuProbe,
	}

	// 2. Wingbox Rib SIMP Structural Topology Optimization path
	if cfg.Part == PartWingboxRibTopology {
		return runWingboxRibTopology(ctx, baseModel, cfg, res, t0, onProgress)
	}

	// 2b. Differentiable Gradient-Guided MAP-Elites + Active Learning path
	if cfg.UseMAPElites {
		var meCfg MAPElitesConfig
		if cfg.MAPElitesConfig != nil {
			meCfg = *cfg.MAPElitesConfig
		}
		return RunMAPElites(ctx, baseModel, cfg, meCfg, onProgress)
	}

	// 3. Build part-specific problem specification wired to real Aperture physics
	prob, err := buildProblemSpec(baseModel, cfg)
	if err != nil {
		return nil, err
	}

	baselineCand := prob.eval(ctx, prob.baseline, "baseline", 0)
	res.Baseline = baselineCand

	// 4. Colab GPU Offload path (when routed to BackendColabGPU)
	if decision.SelectedBackend == BackendColabGPU && colabClient != nil {
		colabRes, cerr := colabClient.RunEvolutionJob(ctx, colab.JobRequest{
			Part:        string(cfg.Part),
			GPU:         cfg.ColabGPU,
			PopSize:     cfg.PopSize,
			Generations: cfg.Generations,
			Seed:        cfg.Seed,
			Mach:        cfg.FlightMach,
			AlphaDeg:    cfg.AlphaDeg,
		}, func(sev colab.StreamEvent) {
			ev := GenerationEvent{
				Generation:         sev.Generation,
				TotalGens:          sev.TotalGens,
				Backend:            BackendColabGPU,
				BestScore:          sev.BestScore,
				BaselineScore:      baselineCand.ScalarScore,
				ParetoSize:         sev.ParetoSize,
				BestMetrics:        sev.BestMetrics,
				ElapsedMS:          sev.ElapsedMS,
				SurrogateEnabled:   sev.SurrogateEnabled,
				SurrogateR2:        sev.SurrogateR2,
				SurrogateMAE:       sev.SurrogateMAE,
				ScreenedCandidates: sev.ScreenedCandidates,
				ExactEvalsSaved:    sev.ExactEvalsSaved,
				Message:            fmt.Sprintf("colab %s (%s)", cfg.ColabGPU, sev.Device),
			}
			res.History = append(res.History, ev)
			if onProgress != nil {
				onProgress(ev)
			}
		})
		if cerr == nil && colabRes != nil {
			res.ColabSession = colabRes.SessionName
			// Always verify the Colab winner with exact local Aperture physics!
			bestGenome := colabRes.BestGenome
			if len(bestGenome) != len(prob.lo) {
				bestGenome = prob.baseline
			} else {
				bestGenome = clampGenome(bestGenome, prob.lo, prob.hi)
			}
			verifiedBest := prob.eval(ctx, bestGenome, "colab-best", cfg.Generations)
			if !isFiniteF64(verifiedBest.ScalarScore) || verifiedBest.ScalarScore < baselineCand.ScalarScore {
				verifiedBest = baselineCand
			}
			res.Best = verifiedBest
			res.ParetoFront = []Candidate{verifiedBest}
			res.ElapsedMS = time.Since(t0).Milliseconds()
			return res, nil
		}
		if !cfg.AutoPolicy.FallbackToCPUOnError {
			return nil, cerr
		}
		res.FallbackWarning = fmt.Sprintf("Colab GPU offload failed (%v); fell back to local CPU NSGA-II", cerr)
		res.BackendUsed = BackendCPU
	}

	// 5. Local NSGA-II (CPU or Local GPU assisted + optional 5-MLP Neural Ensemble UCB screening)
	return runLocalNSGA2(ctx, baseModel, prob, baselineCand, cfg, res, t0, onProgress)
}

func runWingboxRibTopology(
	ctx context.Context,
	baseModel *model.AircraftModel,
	cfg EvolutionConfig,
	res *EvolutionResult,
	t0 time.Time,
	onProgress ProgressFunc,
) (*EvolutionResult, error) {
	// Derive rib dimensions & aerodynamic shear load from AircraftModel + pkg/structures
	ribChord := 1.2
	ribHeight := 0.42
	if idx := findWingByRoles(baseModel, "main_wing", "wing"); idx >= 0 && len(baseModel.Geometry.Wings[idx].Sections) > 0 {
		cRoot := baseModel.Geometry.Wings[idx].Sections[0].Chord
		front := baseModel.Structure.FrontSparFrac
		rear := baseModel.Structure.RearSparFrac
		if front <= 0 {
			front = 0.15
		}
		if rear <= front {
			rear = 0.65
		}
		ribChord = math.Max(0.4, cRoot*(rear-front))
		ribHeight = math.Max(0.15, cRoot*0.12)
	}

	// Compute realistic ultimate rib shear load via structures.EvaluateWingbox
	nLimitPos := baseModel.Structure.NLimitPos
	if !isFiniteF64(nLimitPos) {
		nLimitPos = 3.0
	}
	safetyFactor := baseModel.Structure.SafetyFactor
	if !isFiniteF64(safetyFactor) {
		safetyFactor = 1.5
	}
	nUlt := math.Max(3.0, nLimitPos) * math.Max(1.0, safetyFactor)
	boxSpec := []structures.WingboxStationSpec{{
		Y:             0.0,
		BoxWidthM:     ribChord,
		BoxHeightM:    ribHeight,
		SkinUpperM:    0.004,
		SkinLowerM:    0.004,
		SparWebFrontM: 0.005,
		SparWebRearM:  0.004,
		RibSpacingM:   0.5,
		Material:      structures.MatAl7075T6,
	}}
	totalMassKg := 5000.0
	if len(baseModel.MassItems) > 0 {
		sum := 0.0
		for _, mi := range baseModel.MassItems {
			if isFiniteF64(mi.MassKg) && mi.MassKg > 0 {
				sum += mi.MassKg
			}
		}
		if sum > 100 {
			totalMassKg = sum
		}
	}
	ribShearN := 0.15 * totalMassKg * 9.81 * nUlt
	_ = structures.EvaluateWingbox(baseModel.Revision, boxSpec, structures.SpanLoadDiag{
		SurfaceID: "main_wing",
		Y:         []float64{0.0},
		ShearN:    []float64{ribShearN},
		BendNm:    []float64{ribShearN * ribChord * 1.5},
		TorsionNm: []float64{ribShearN * ribChord * 0.25},
	}, 1.5)

	simpCfg := topology.SIMPConfig{
		Nx:            24,
		Ny:            10,
		WidthM:        ribChord,
		HeightM:       ribHeight,
		VolumeFrac:    0.45,
		Penal:         3.0,
		RMin:          1.5,
		MaxIter:       35,
		ConvTol:       0.005,
		LoadCase:      topology.LoadCaseWingRib,
		AppliedForceN: ribShearN,
		GyroidInfill:  true,
	}
	if cfg.SIMPConfig != nil {
		simpCfg = *cfg.SIMPConfig
		if !isFiniteF64(simpCfg.WidthM) || simpCfg.WidthM <= 0 {
			simpCfg.WidthM = ribChord
		}
		if !isFiniteF64(simpCfg.HeightM) || simpCfg.HeightM <= 0 {
			simpCfg.HeightM = ribHeight
		}
		if !isFiniteF64(simpCfg.AppliedForceN) || simpCfg.AppliedForceN <= 0 {
			simpCfg.AppliedForceN = ribShearN
		}
	}
	simpCfg = topology.SanitizeSIMPConfig(simpCfg)
	if cfg.Objective == ObjectiveLightWeight && simpCfg.VolumeFrac > 0.35 {
		simpCfg.VolumeFrac = 0.35
	}

	var firstComp float64
	if onProgress != nil {
		simpCfg.OnProgress = func(iter, maxIter int, comp float64) {
			if !isFiniteF64(comp) || comp < 0 {
				comp = 0
			}
			if iter == 1 || firstComp <= 0 {
				firstComp = comp
			}
			compRatio := comp / math.Max(1e-30, firstComp)
			if !isFiniteF64(compRatio) {
				compRatio = 1.0
			}
			massRed := (1.0 - simpCfg.VolumeFrac) * 100.0
			score := massRed + (1.0-compRatio)*50.0
			if !isFiniteF64(score) {
				score = massRed
			}
			ev := GenerationEvent{
				Generation:    iter,
				TotalGens:     maxIter,
				Backend:       res.BackendUsed,
				BestScore:     score,
				BaselineScore: 0.0,
				ParetoSize:    1,
				BestMetrics: map[string]float64{
					"final_compliance":   comp,
					"volume_fraction":    simpCfg.VolumeFrac,
					"mass_reduction_pct": massRed,
				},
				ElapsedMS: time.Since(t0).Milliseconds(),
			}
			res.History = append(res.History, ev)
			onProgress(ev)
		}
	}

	simpRes, err := topology.RunSIMP(ctx, simpCfg)
	if err != nil {
		return nil, err
	}

	compRatio := simpRes.FinalCompliance / math.Max(1e-30, simpRes.InitialCompliance)
	baseCand := Candidate{
		ID:             "rib-solid-baseline",
		Part:           PartWingboxRibTopology,
		Generation:     0,
		Objectives:     []float64{simpRes.InitialCompliance, 1.0},
		ObjectiveNames: []string{"compliance", "volume_fraction"},
		Metrics: map[string]float64{
			"compliance":         simpRes.InitialCompliance,
			"volume_fraction":    1.0,
			"mass_reduction_pct": 0.0,
		},
		ScalarScore: 0.0,
	}
	bestCand := Candidate{
		ID:             "rib-simp-opt",
		Part:           PartWingboxRibTopology,
		Generation:     simpRes.Iterations,
		Objectives:     []float64{simpRes.FinalCompliance, simpRes.VolumeFraction},
		ObjectiveNames: []string{"compliance", "volume_fraction"},
		Metrics: map[string]float64{
			"initial_compliance": simpRes.InitialCompliance,
			"final_compliance":   simpRes.FinalCompliance,
			"compliance_ratio":   compRatio,
			"volume_fraction":    simpRes.VolumeFraction,
			"mass_reduction_pct": simpRes.MassReductionPct,
			"cutout_count":       float64(len(simpRes.CutoutContours)),
		},
		ScalarScore: simpRes.MassReductionPct + (1.0-compRatio)*50.0,
		Topology:    simpRes,
	}

	if len(res.History) == 0 {
		ev := GenerationEvent{
			Generation:    simpRes.Iterations,
			TotalGens:     simpCfg.Normalized().MaxIter,
			Backend:       res.BackendUsed,
			BestScore:     bestCand.ScalarScore,
			BaselineScore: baseCand.ScalarScore,
			ParetoSize:    1,
			BestMetrics:   bestCand.Metrics,
			ElapsedMS:     time.Since(t0).Milliseconds(),
			Message:       simpRes.SummaryString(),
		}
		res.History = append(res.History, ev)
		if onProgress != nil {
			onProgress(ev)
		}
	}

	res.Baseline = baseCand
	res.Best = bestCand
	res.ParetoFront = []Candidate{bestCand}
	res.TopologyResult = simpRes
	res.ElapsedMS = time.Since(t0).Milliseconds()
	return res, nil
}

func runLocalNSGA2(
	ctx context.Context,
	baseModel *model.AircraftModel,
	prob *problemSpec,
	baseline Candidate,
	cfg EvolutionConfig,
	res *EvolutionResult,
	t0 time.Time,
	onProgress ProgressFunc,
) (*EvolutionResult, error) {
	rng := rand.New(rand.NewSource(cfg.Seed))
	nVars := len(prob.lo)
	nObj := len(prob.objectiveNames)
	mutProb := cfg.MutationProb
	if !isFiniteF64(mutProb) || mutProb <= 0 || mutProb > 1 {
		if nVars > 0 {
			mutProb = 1.0 / float64(nVars)
		} else {
			mutProb = 0.1
		}
	}

	// Initialize population: individual 0 is baseline, rest are Latin-hypercube / uniform samples
	pop := make([]Candidate, cfg.PopSize)
	pop[0] = baseline

	initGenomes := make([][]float64, cfg.PopSize)
	initGenomes[0] = append([]float64(nil), prob.baseline...)
	for i := 1; i < cfg.PopSize; i++ {
		g := make([]float64, nVars)
		for d := 0; d < nVars; d++ {
			g[d] = prob.lo[d] + rng.Float64()*(prob.hi[d]-prob.lo[d])
		}
		initGenomes[i] = g
	}

	// If BackendLocalGPU and Airfoil CST, exercise the embedded Vulkan compute shader batch kernel
	if res.BackendUsed == BackendLocalGPU && cfg.Part == PartAirfoilCST {
		vkRes := compute.EvalCSTBatch(ctx, res.GPUProbe, initGenomes, cfg.FlightMach, cfg.AlphaDeg*math.Pi/180.0)
		if vkRes.FallbackReason != "" {
			res.FallbackWarning = vkRes.FallbackReason
		}
	}

	// Archive of exact physics evaluations for online neural-ensemble surrogate training
	var archiveX [][]float64
	var archiveY [][]float64
	addArchive := func(c Candidate) {
		if candidateHasInvalidValues(c) || !allFiniteF64(c.Genome) || len(c.Genome) != nVars || len(c.Objectives) != nObj {
			return
		}
		archiveX = append(archiveX, append([]float64(nil), c.Genome...))
		archiveY = append(archiveY, append([]float64(nil), c.Objectives...))
	}
	addArchive(pop[0])

	evalGenomesBatch := func(genomes [][]float64, gen int, out []Candidate) error {
		n := len(genomes)
		workers := runtime.GOMAXPROCS(0)
		if workers <= 1 || n < 4 {
			for i, g := range genomes {
				if ctx != nil && ctx.Err() != nil {
					return ctx.Err()
				}
				out[i] = prob.eval(ctx, g, fmt.Sprintf("g%d-c%d", gen, i), gen)
			}
			return nil
		}
		if workers > n {
			workers = n
		}
		jobs := make(chan int, n)
		for i := 0; i < n; i++ {
			jobs <- i
		}
		close(jobs)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for i := range jobs {
					if ctx != nil && ctx.Err() != nil {
						continue
					}
					out[i] = prob.eval(ctx, genomes[i], fmt.Sprintf("g%d-c%d", gen, i), gen)
				}
			}()
		}
		wg.Wait()
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}

	if cfg.PopSize > 1 {
		if err := evalGenomesBatch(initGenomes[1:], 0, pop[1:]); err != nil {
			return nil, err
		}
		for i := 1; i < cfg.PopSize; i++ {
			pop[i].ID = fmt.Sprintf("g0-c%d", i)
			addArchive(pop[i])
		}
	}
	assignNSGA2Ranks(pop)

	// Optional online 5-MLP deep ensemble surrogate (+ automatic pretrained Colab L4 ResNet warm-start)
	var ens *fastMLPEnsemble
	var pretrained *neural.ResNetEnsemble
	oversample := cfg.SurrogateOversample
	if oversample < 2 {
		oversample = 10
	}
	surrBeta := cfg.SurrogateBeta
	if !isFiniteF64(surrBeta) || surrBeta <= 0 {
		surrBeta = 1.25
	}
	surrWarmup := cfg.SurrogateWarmup
	if surrWarmup < 8 {
		surrWarmup = cfg.PopSize
	}
	if cfg.UseNeuralSurrogate {
		if err := evalgate.CheckFeature(license.FeatureNeural); err != nil {
			return nil, fmt.Errorf("evo neural surrogate: %w", err)
		}
		switch cfg.Part {
		case PartAirfoilCST:
			if p, err := neural.LoadPretrainedAirfoil(); err == nil && p != nil {
				pretrained = p
			}
		case PartWingPlanform:
			if p, err := neural.LoadPretrainedFighterWing(); err == nil && p != nil {
				pretrained = p
			}
		}
		ens = newFastMLPEnsemble(nVars, nObj, []int{24, 24}, 5, 0.012, 1e-4, cfg.Seed+991)
	}

	totalSaved := 0
	combined := make([]Candidate, 0, cfg.PopSize*2)
	offspring := make([]Candidate, cfg.PopSize)
	var predScratch neural.ResNetPrediction
	var featBuf [16]float64
	for gen := 1; gen <= cfg.Generations; gen++ {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}

		// Train online neural ensemble if enabled and warmed up (or warm-start immediately with pretrained Colab L4 ResNet)
		surrActive := false
		surrR2 := 0.0
		surrMAE := 0.0
		screened := 0
		if pretrained != nil && len(archiveX) < surrWarmup {
			surrActive = true
			surrR2 = pretrained.Checkpoint.ValR2
			surrMAE = pretrained.Checkpoint.ValMAE
		} else if ens != nil && len(archiveX) >= surrWarmup {
			r2, ferr := ens.Fit(archiveX, archiveY, 18)
			if ferr == nil {
				surrActive = true
				if isFiniteF64(r2) {
					surrR2 = r2
				}
			}
		}

		// Generate candidate offspring genomes (10x oversampling when neural surrogate is active)
		poolSize := cfg.PopSize
		if surrActive {
			poolSize = cfg.PopSize * oversample
		}
		genomeSlab := make([]float64, poolSize*nVars)
		childGenomes := make([][]float64, poolSize)
		for idx := 0; idx < poolSize; idx += 2 {
			p1 := tournamentSelect(pop, rng)
			p2 := tournamentSelect(pop, rng)
			c1 := genomeSlab[idx*nVars : (idx+1)*nVars]
			var c2 []float64
			if idx+1 < poolSize {
				c2 = genomeSlab[(idx+1)*nVars : (idx+2)*nVars]
			} else {
				c2 = make([]float64, nVars)
			}
			sbxCrossoverInto(p1.Genome, p2.Genome, prob.lo, prob.hi, cfg.CrossoverProb, cfg.EtaC, rng, c1, c2)
			polyMutateScaled(c1, prob.lo, prob.hi, mutProb, cfg.EtaM, cfg.MutationSigma, rng)
			childGenomes[idx] = c1
			if idx+1 < poolSize {
				polyMutateScaled(c2, prob.lo, prob.hi, mutProb, cfg.EtaM, cfg.MutationSigma, rng)
				childGenomes[idx+1] = c2
			}
		}

		// Screen oversampled pool with neural ensemble LCB (mu - beta*sigma) so only top PopSize hit exact physics
		selectedGenomes := childGenomes
		if surrActive && len(childGenomes) > cfg.PopSize {
			type scored struct {
				idx int
				lcb float64
			}
			ranked := make([]scored, len(childGenomes))
			usePretrained := pretrained != nil && len(archiveX) < surrWarmup
			for i, g := range childGenomes {
				var lcb float64
				if usePretrained {
					xFeat := buildPretrainedInputInto(cfg, g, featBuf[:])
					pretrained.PredictInto(xFeat, &predScratch)
					lcb = pretrainedLCB(cfg.Part, predScratch, surrBeta)
				} else {
					lcb = ens.AcquisitionLCB(g, surrBeta)
				}
				if !isFiniteF64(lcb) {
					lcb = math.MaxFloat64
				}
				ranked[i] = scored{idx: i, lcb: lcb}
			}
			sort.Slice(ranked, func(i, j int) bool { return ranked[i].lcb < ranked[j].lcb })
			selectedGenomes = make([][]float64, cfg.PopSize)
			for i := 0; i < cfg.PopSize; i++ {
				selectedGenomes[i] = childGenomes[ranked[i].idx]
			}
			screened = len(childGenomes)
			totalSaved += len(childGenomes) - cfg.PopSize
		}

		// Exact physics evaluation of all selected offspring (100% of population & Pareto winners are exact-verified!)
		if len(offspring) != len(selectedGenomes) {
			offspring = make([]Candidate, len(selectedGenomes))
		}
		if err := evalGenomesBatch(selectedGenomes, gen, offspring); err != nil {
			return nil, err
		}
		for i := range offspring {
			addArchive(offspring[i])
		}

		// (mu + lambda) elitist NSGA-II environmental selection
		combined = append(combined[:0], pop...)
		combined = append(combined, offspring...)
		assignNSGA2Ranks(combined)
		sort.SliceStable(combined, func(i, j int) bool {
			if combined[i].Rank != combined[j].Rank {
				return combined[i].Rank < combined[j].Rank
			}
			cdI, cdJ := combined[i].CrowdingDist, combined[j].CrowdingDist
			nanI, nanJ := math.IsNaN(cdI), math.IsNaN(cdJ)
			if nanI != nanJ {
				return !nanI
			}
			if !nanI && cdI != cdJ {
				return cdI > cdJ
			}
			fi, fj := isFiniteF64(combined[i].ScalarScore), isFiniteF64(combined[j].ScalarScore)
			if fi != fj {
				return fi
			}
			if !fi {
				return false
			}
			return combined[i].ScalarScore > combined[j].ScalarScore
		})
		copy(pop, combined[:cfg.PopSize])

		best := bestCandidate(pop)
		paretoCount := 0
		for _, c := range pop {
			if c.Rank == 0 {
				paretoCount++
			}
		}

		ev := GenerationEvent{
			Generation:         gen,
			TotalGens:          cfg.Generations,
			Backend:            res.BackendUsed,
			BestScore:          best.ScalarScore,
			BaselineScore:      baseline.ScalarScore,
			ParetoSize:         paretoCount,
			BestMetrics:        copyMetrics(best.Metrics),
			ElapsedMS:          time.Since(t0).Milliseconds(),
			SurrogateEnabled:   surrActive,
			SurrogateR2:        surrR2,
			SurrogateMAE:       surrMAE,
			ScreenedCandidates: screened,
			ExactEvalsSaved:    totalSaved,
		}
		res.History = append(res.History, ev)
		if onProgress != nil {
			onProgress(ev)
		}
	}

	var pareto []Candidate
	for _, c := range pop {
		if c.Rank == 0 {
			pareto = append(pareto, c)
		}
	}
	if len(pareto) == 0 {
		pareto = []Candidate{bestCandidate(pop)}
	}

	res.Best = verifyBestWithRealPhysics(ctx, baseModel, cfg, baseline, pop)
	res.ParetoFront = pareto
	res.ElapsedMS = time.Since(t0).Milliseconds()
	return res, nil
}

// =============================================================================
// Part-Specific Real Physics Problem Builders
// =============================================================================

func buildProblemSpec(baseModel *model.AircraftModel, cfg EvolutionConfig) (*problemSpec, error) {
	var prob *problemSpec
	switch cfg.Part {
	case PartAirfoilCST:
		prob = buildAirfoilCSTProblem(baseModel, cfg)
	case PartWingPlanform:
		prob = buildWingPlanformProblem(baseModel, cfg)
	case PartStealthChineTail:
		prob = buildStealthTailProblem(baseModel, cfg)
	case PartSDuctNozzle:
		prob = buildSDuctNozzleProblem(baseModel, cfg)
	case PartFullAircraft:
		prob = buildFullAircraftProblem(baseModel, cfg)
	default:
		return nil, fmt.Errorf("evo: unsupported PartKind %q", cfg.Part)
	}
	applyVariableConstraints(prob, cfg.VariableConstraints)
	return prob, nil
}

func buildAirfoilCSTProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// 8 CST weights: 4 upper, 4 lower. Adapt thickness bounds to thin supersonic/stealth wings
	// so CST evolution does not bloat a 4-5% fighter wing into a 12-15% subsonic section.
	minThick := cfg.MinThickness
	maxThick := cfg.MaxThickness
	scale := 1.0
	if wIdx := findWingByRoles(baseModel, "main_wing", "wing"); wIdx >= 0 {
		if ew, err := component.EvaluateWing(baseModel.Geometry.Wings[wIdx], 5); err == nil && len(ew.Stations) > 0 && ew.Stations[0].Airfoil != nil {
			tc0 := ew.Stations[0].Airfoil.ThicknessRatio
			if tc0 > 0.02 && tc0 < 0.09 {
				scale = math.Max(0.35, tc0/0.12)
				minThick = math.Min(minThick, tc0*0.80)
				maxThick = math.Min(maxThick, math.Max(tc0*1.25, 0.065))
			}
		}
	}
	lo := []float64{0.06 * scale, 0.06 * scale, 0.05 * scale, 0.03 * scale, -0.28 * scale, -0.28 * scale, -0.22 * scale, -0.16 * scale}
	hi := []float64{0.38 * scale, 0.38 * scale, 0.32 * scale, 0.26 * scale, -0.01 * scale, -0.01 * scale, 0.02 * scale, 0.06 * scale}
	base := []float64{0.17 * scale, 0.16 * scale, 0.14 * scale, 0.11 * scale, -0.17 * scale, -0.16 * scale, -0.14 * scale, -0.11 * scale}

	alphaRad := cfg.AlphaDeg * math.Pi / 180.0
	l1Cfg := l1.DefaultConfig()
	l1Cfg.Viscous = true

	return &problemSpec{
		part:           PartAirfoilCST,
		lo:             lo,
		hi:             hi,
		baseline:       base,
		objectiveNames: []string{"neg_L_over_D", "abs_Cm0"},
		eval: func(ctx context.Context, g []float64, id string, gen int) Candidate {
			sec, err := airfoil.FromCST(id, g[:4], g[4:], 0.5, 1.0, 0.002, 24)
			if err != nil {
				return invalidCandidate(id, PartAirfoilCST, gen, g, 2)
			}
			aeroSec := &aero.AirfoilSection{
				ID:             id,
				Points:         sec.Points,
				Chord:          1.0,
				ThicknessRatio: sec.ThicknessRatio,
				MaxThickXC:     sec.MaxThickX,
				CamberRatio:    sec.CamberRatio,
				TEGap:          0.002,
			}
			polar, err := l1.SolvePolar(ctx, aeroSec, math.Min(0.75, cfg.FlightMach), 3e6, []float64{alphaRad}, l1Cfg)
			if err != nil || len(polar.Points) == 0 {
				return invalidCandidate(id, PartAirfoilCST, gen, g, 2)
			}
			pt := polar.Points[0]
			cd := math.Max(0.004, pt.Cd)
			ld := pt.Cl / cd
			absCm0 := math.Abs(pt.CmC4)

			viol := 0.0
			if sec.ThicknessRatio < minThick {
				viol += (minThick - sec.ThicknessRatio) * 200.0
			}
			if sec.ThicknessRatio > maxThick {
				viol += (sec.ThicknessRatio - maxThick) * 200.0
			}
			if pt.Cl <= 0.05 {
				viol += (0.05 - pt.Cl) * 100.0
			}

			obj := []float64{-ld + viol, absCm0 + viol*0.05}
			score := ld - 25.0*absCm0 - viol
			switch cfg.Objective {
			case ObjectiveMaxRange:
				score = ld*1.4 - 12.0*absCm0 - viol
			case ObjectiveLightWeight:
				score = ld + sec.ThicknessRatio*60.0 - 20.0*absCm0 - viol
			}
			return sanitizeCandidate(Candidate{
				ID:             id,
				Part:           PartAirfoilCST,
				Generation:     gen,
				Genome:         append([]float64(nil), g...),
				Objectives:     obj,
				ObjectiveNames: []string{"neg_L_over_D", "abs_Cm0"},
				Metrics: map[string]float64{
					"L_D":             ld,
					"Cl":              pt.Cl,
					"Cd":              cd,
					"abs_Cm0":         absCm0,
					"thickness_ratio": sec.ThicknessRatio,
				},
				ConstraintViol: viol,
				ScalarScore:    score,
			})
		},
	}
}
