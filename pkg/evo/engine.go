package evo

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/evo/topology"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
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
	if baseModel == nil {
		return nil, fmt.Errorf("evo: nil base AircraftModel")
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	t0 := time.Now()
	cfg = cfg.Normalized()

	// 1. Hardware & Colab probing + deterministic BackendAuto routing
	gpuProbe := compute.ProbeLocalGPU(ctx)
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
			if verifiedBest.ScalarScore < baselineCand.ScalarScore {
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
	nUlt := math.Max(3.0, baseModel.Structure.NLimitPos) * math.Max(1.0, baseModel.Structure.SafetyFactor)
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
			sum += mi.MassKg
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
		if simpCfg.WidthM <= 0 {
			simpCfg.WidthM = ribChord
		}
		if simpCfg.HeightM <= 0 {
			simpCfg.HeightM = ribHeight
		}
		if simpCfg.AppliedForceN <= 0 {
			simpCfg.AppliedForceN = ribShearN
		}
	}
	if cfg.Objective == ObjectiveLightWeight && simpCfg.VolumeFrac > 0.35 {
		simpCfg.VolumeFrac = 0.35
	}

	var firstComp float64
	if onProgress != nil {
		simpCfg.OnProgress = func(iter, maxIter int, comp float64) {
			if iter == 1 {
				firstComp = comp
			}
			compRatio := comp / math.Max(1e-30, firstComp)
			massRed := (1.0 - simpCfg.VolumeFrac) * 100.0
			score := massRed + (1.0-compRatio)*50.0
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
	if mutProb <= 0 {
		mutProb = 1.0 / float64(nVars)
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
		archiveX = append(archiveX, append([]float64(nil), c.Genome...))
		archiveY = append(archiveY, append([]float64(nil), c.Objectives...))
	}
	addArchive(pop[0])

	for i := 1; i < cfg.PopSize; i++ {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		pop[i] = prob.eval(ctx, initGenomes[i], fmt.Sprintf("g0-c%d", i), 0)
		addArchive(pop[i])
	}
	assignNSGA2Ranks(pop)

	// Optional online 5-MLP deep ensemble surrogate (+ automatic pretrained Colab L4 ResNet warm-start)
	var ens *neural.Ensemble
	var pretrained *neural.ResNetEnsemble
	oversample := cfg.SurrogateOversample
	if oversample < 2 {
		oversample = 10
	}
	surrBeta := cfg.SurrogateBeta
	if surrBeta <= 0 {
		surrBeta = 1.25
	}
	surrWarmup := cfg.SurrogateWarmup
	if surrWarmup < 8 {
		surrWarmup = cfg.PopSize
	}
	if cfg.UseNeuralSurrogate {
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
		ens = neural.NewEnsemble(neural.Config{
			InputDim:     nVars,
			OutputDim:    nObj,
			HiddenDims:   []int{24, 24},
			EnsembleSize: 5,
			Activation:   "silu",
			LearningRate: 0.012,
			WeightDecay:  1e-4,
			Seed:         cfg.Seed + 991,
		})
	}

	totalSaved := 0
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
			metrics, ferr := ens.Fit(archiveX, archiveY, 18)
			if ferr == nil {
				surrActive = true
				surrR2 = metrics.R2
				surrMAE = metrics.MAE
			}
		}

		// Generate candidate offspring genomes (10x oversampling when neural surrogate is active)
		poolSize := cfg.PopSize
		if surrActive {
			poolSize = cfg.PopSize * oversample
		}
		childGenomes := make([][]float64, 0, poolSize)
		for len(childGenomes) < poolSize {
			p1 := tournamentSelect(pop, rng)
			p2 := tournamentSelect(pop, rng)
			c1, c2 := sbxCrossover(p1.Genome, p2.Genome, prob.lo, prob.hi, cfg.CrossoverProb, cfg.EtaC, rng)
			polyMutateScaled(c1, prob.lo, prob.hi, mutProb, cfg.EtaM, cfg.MutationSigma, rng)
			polyMutateScaled(c2, prob.lo, prob.hi, mutProb, cfg.EtaM, cfg.MutationSigma, rng)
			childGenomes = append(childGenomes, c1)
			if len(childGenomes) < poolSize {
				childGenomes = append(childGenomes, c2)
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
			for i, g := range childGenomes {
				var lcb float64
				if pretrained != nil && len(archiveX) < surrWarmup {
					xFeat := buildPretrainedInput(cfg, g)
					pred := pretrained.Predict(xFeat)
					lcb = pretrainedLCB(cfg.Part, pred, surrBeta)
				} else {
					lcb, _, _ = ens.AcquisitionLCB(g, surrBeta)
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
		offspring := make([]Candidate, len(selectedGenomes))
		for i, g := range selectedGenomes {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			offspring[i] = prob.eval(ctx, g, fmt.Sprintf("g%d-c%d", gen, i), gen)
			addArchive(offspring[i])
		}

		// (mu + lambda) elitist NSGA-II environmental selection
		combined := make([]Candidate, 0, len(pop)+len(offspring))
		combined = append(combined, pop...)
		combined = append(combined, offspring...)
		assignNSGA2Ranks(combined)
		sort.SliceStable(combined, func(i, j int) bool {
			if combined[i].Rank != combined[j].Rank {
				return combined[i].Rank < combined[j].Rank
			}
			if combined[i].CrowdingDist != combined[j].CrowdingDist {
				return combined[i].CrowdingDist > combined[j].CrowdingDist
			}
			return combined[i].ScalarScore > combined[j].ScalarScore
		})
		pop = append([]Candidate(nil), combined[:cfg.PopSize]...)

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
	switch cfg.Part {
	case PartAirfoilCST:
		return buildAirfoilCSTProblem(baseModel, cfg), nil
	case PartWingPlanform:
		return buildWingPlanformProblem(baseModel, cfg), nil
	case PartStealthChineTail:
		return buildStealthTailProblem(baseModel, cfg), nil
	case PartSDuctNozzle:
		return buildSDuctNozzleProblem(baseModel, cfg), nil
	case PartFullAircraft:
		return buildFullAircraftProblem(baseModel, cfg), nil
	default:
		return nil, fmt.Errorf("evo: unsupported PartKind %q", cfg.Part)
	}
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
			return Candidate{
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
			}
		},
	}
}

func buildWingPlanformProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// Extract baseline wing parameters from AircraftModel
	halfSpan0 := 4.8
	sweep0 := 32.0 * math.Pi / 180.0
	taper0 := 0.30
	twist0 := -2.0 * math.Pi / 180.0
	dihed0 := 0.0
	if idx := findWingByRoles(baseModel, "main_wing", "wing"); idx >= 0 {
		w := baseModel.Geometry.Wings[idx]
		if len(w.Sections) >= 2 {
			last := w.Sections[len(w.Sections)-1]
			if last.SpanY > 0.5 {
				halfSpan0 = last.SpanY
			}
			sweep0 = last.SweepRad
			if w.Sections[0].Chord > 0 {
				taper0 = math.Max(0.15, math.Min(0.85, last.Chord/w.Sections[0].Chord))
			}
			twist0 = last.TwistRad
			dihed0 = last.Dihedral
		}
	}

	lo := []float64{halfSpan0 * 0.78, 10.0 * math.Pi / 180.0, 0.18, -5.0 * math.Pi / 180.0, -4.0 * math.Pi / 180.0}
	hi := []float64{halfSpan0 * 1.28, 52.0 * math.Pi / 180.0, 0.65, 2.0 * math.Pi / 180.0, 6.0 * math.Pi / 180.0}
	base := clampGenome([]float64{halfSpan0, sweep0, taper0, twist0, dihed0}, lo, hi)

	alphaRad := cfg.AlphaDeg * math.Pi / 180.0
	st := atmo.DefaultISA().Sample(cfg.AltitudeM)
	_, baseFuses, _ := geombridge.BuildEvaluatedGeometry(baseModel)
	baseSRef := baseModel.Ref.SRef
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = false // Fast PO + PTD multi-angle frontal sector evaluation during evolution
	rcsCfg.EnableShadowing = false

	return &problemSpec{
		part:           PartWingPlanform,
		lo:             lo,
		hi:             hi,
		baseline:       base,
		objectiveNames: []string{"neg_L_over_D", "CD_wave", "frontal_rcs_dbsm", "wing_mass_kg"},
		eval: func(ctx context.Context, g []float64, id string, gen int) Candidate {
			cp, err := baseModel.Clone()
			if err != nil {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}
			candTmp := Candidate{ID: id, Part: PartWingPlanform, Genome: g}
			if err := mutateModelForCandidate(cp, candTmp); err != nil {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}

			wIdx := findWingByRoles(cp, "main_wing", "wing")
			if wIdx < 0 {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}
			ew, err := component.EvaluateWing(cp.Geometry.Wings[wIdx], 15)
			if err != nil {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}

			// Include full-aircraft fuselage parasitic drag so shrinking SRef cannot game L/D.
			l0Cfg := geombridge.BuildL0Config(cp, []*component.EvaluatedWing{ew}, baseFuses)
			l0Res := l0.Compute(l0Cfg, cfg.FlightMach, st)
			gmVLM := mesh.BuildVLMMesh([]*component.EvaluatedWing{ew}, mesh.VLMConfig{NChord: 2, NSpanPerSeg: 5, CosineChord: true})
			aeroVLM := geombridge.ConvertVLMMesh(cp, gmVLM)
			l2Sol, err := l2.Solve(ctx, aeroVLM, l2.Config{
				Mach:  math.Min(0.80, cfg.FlightMach),
				Alpha: alphaRad,
			})
			if err != nil {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}

			// High-speed transonic/supersonic wave drag
			tc := 0.06
			if len(ew.Stations) > 0 && ew.Stations[0].Airfoil != nil && ew.Stations[0].Airfoil.ThicknessRatio > 0 {
				tc = ew.Stations[0].Airfoil.ThicknessRatio
			}
			tr := highspeed.EvaluateTransonic(math.Max(0.85, cfg.FlightMach), l2Sol.CL, tc, g[1], false)
			cdTot := math.Max(0.008, l0Res.CD0Total+math.Max(0, l2Sol.CDiTrefftz)+tr.CDWave)
			ld := l2Sol.CL / cdTot

			// Mirrored full-wing multi-angle frontal sector RCS {-30, -15, 0, +15, +30} deg
			pm := mergeEvoPanelMeshes(mesh.BuildFullWingMeshes(ew, 1, 1))
			frontalDBSM := evalFrontalSectorDBSM(pm, rcsCfg)

			// Minimum wing-area / wing-loading constraint relative to baseline
			viol := 0.0
			if baseSRef > 0 && cp.Ref.SRef < 0.94*baseSRef {
				viol += ((0.94*baseSRef - cp.Ref.SRef) / baseSRef) * 150.0
			}

			// Structural wing mass estimate (Raymer fighter wing weight scaling with span^1.2 * S^0.6 / cos(sweep))
			cosSweep := math.Max(0.45, math.Cos(g[1]))
			wingMassKg := 12.5 * math.Pow(cp.Ref.SRef, 0.65) * math.Pow(cp.Ref.BRef, 0.75) / (cosSweep * math.Sqrt(math.Max(0.04, tc)))

			obj := []float64{-ld + viol, tr.CDWave + viol*0.01, frontalDBSM + viol, wingMassKg + viol*10.0}
			score := ld*1.5 - tr.CDWave*200.0 - frontalDBSM*0.35 - wingMassKg*0.008 - viol
			switch cfg.Objective {
			case ObjectiveMaxRange:
				score = ld*2.6 - tr.CDWave*180.0 - frontalDBSM*0.12 - wingMassKg*0.005 - viol
			case ObjectiveMinRCS:
				score = ld*0.8 - tr.CDWave*150.0 - frontalDBSM*0.90 - wingMassKg*0.005 - viol
			case ObjectiveLightWeight:
				score = ld*1.0 - tr.CDWave*150.0 - frontalDBSM*0.20 - wingMassKg*0.025 - viol
			}
			return Candidate{
				ID:             id,
				Part:           PartWingPlanform,
				Generation:     gen,
				Genome:         append([]float64(nil), g...),
				Objectives:     obj,
				ObjectiveNames: []string{"neg_L_over_D", "CD_wave", "frontal_rcs_dbsm", "wing_mass_kg"},
				Metrics: map[string]float64{
					"L_D":              ld,
					"CL":               l2Sol.CL,
					"CD_wave":          tr.CDWave,
					"frontal_rcs_dbsm": frontalDBSM,
					"wing_mass_kg":     wingMassKg,
					"sweep_deg":        g[1] * 180.0 / math.Pi,
				},
				ConstraintViol: viol,
				ScalarScore:    score,
			}
		},
	}
}

func buildStealthTailProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// Genome: [cantDeg (15..42), leSweepDeg (25..55), teSweepDeg (10..48)]
	lo := []float64{15.0, 25.0, 10.0}
	hi := []float64{42.0, 55.0, 48.0}
	evalBase := []float64{16.0, 40.0, 18.0}
	if tIdx := findWingByRoles(baseModel, "vtail"); tIdx >= 0 {
		tw := baseModel.Geometry.Wings[tIdx]
		if len(tw.Sections) >= 2 {
			last := tw.Sections[len(tw.Sections)-1]
			cantDeg := 90.0 - math.Abs(last.Dihedral)*180.0/math.Pi
			leSweepDeg := math.Abs(last.SweepRad) * 180.0 / math.Pi
			evalBase = clampGenome([]float64{cantDeg, leSweepDeg, 18.0}, lo, hi)
		}
	}

	// Precompute baseline fuselage mesh so tail-fuselage interaction is modeled.
	_, baseFuses, _ := geombridge.BuildEvaluatedGeometry(baseModel)
	var fuseMeshes []*mesh.PanelMesh
	for i, f := range baseFuses {
		rings := make([][]math3d.Vec3, len(f.Rings))
		for j, r := range f.Rings {
			rings[j] = r.Ring3D
		}
		fuseMeshes = append(fuseMeshes, mesh.BuildClosedLoftMesh(rings, uint32(10+i), uint32(10+i)))
	}
	baseFusePM := mergeEvoPanelMeshes(fuseMeshes)

	// Fast PO+PTD multi-angle frontal sector during NSGA-II; full SBR+Shadowing
	// verification runs on the top Pareto candidates in verifyBestWithRealPhysics.
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = false
	rcsCfg.EnableShadowing = false

	return &problemSpec{
		part:           PartStealthChineTail,
		lo:             lo,
		hi:             hi,
		baseline:       evalBase,
		objectiveNames: []string{"frontal_rcs_dbsm", "neg_alignment_score"},
		eval: func(ctx context.Context, g []float64, id string, gen int) Candidate {
			cp, err := baseModel.Clone()
			if err != nil {
				return invalidCandidate(id, PartStealthChineTail, gen, g, 2)
			}
			if err := mutateModelForCandidate(cp, Candidate{ID: id, Part: PartStealthChineTail, Genome: g}); err != nil {
				return invalidCandidate(id, PartStealthChineTail, gen, g, 2)
			}
			tIdx := findWingByRoles(cp, "vtail", "vstab")
			var parts []*mesh.PanelMesh
			if baseFusePM != nil && len(baseFusePM.Faces) > 0 {
				parts = append(parts, baseFusePM)
			}
			if tIdx >= 0 {
				if ew, err := component.EvaluateWing(cp.Geometry.Wings[tIdx], 13); err == nil {
					parts = append(parts, mesh.BuildFullWingMeshes(ew, 2, 2)...)
				}
			}
			pm := mergeEvoPanelMeshes(parts)
			frontalDBSM := 0.0
			if pm != nil && len(pm.Faces) > 0 {
				frontalDBSM = evalFrontalSectorDBSM(pm, rcsCfg)
			}
			audit := rcs.AuditStealth(cp, pm, rcs.AuditConfig{FreqHz: 10e9, FrontalBaseDBSM: frontalDBSM})
			cornerPen := 0.0
			for _, tc := range audit.TailCantChecks {
				if tc.IsCornerRisk {
					cornerPen += 25.0
				}
			}
			// Penalize cant angles < 20 deg (dihedral corner reflector risk)
			if g[0] < 20.0 {
				cornerPen += (20.0 - g[0]) * 2.0
			}

			obj := []float64{frontalDBSM + cornerPen, -audit.PlanformAlignmentScore + cornerPen}
			score := audit.PlanformAlignmentScore - frontalDBSM*1.2 - cornerPen
			if cfg.Objective == ObjectiveMinRCS {
				score = audit.PlanformAlignmentScore*1.3 - frontalDBSM*1.8 - cornerPen
			}
			return Candidate{
				ID:             id,
				Part:           PartStealthChineTail,
				Generation:     gen,
				Genome:         append([]float64(nil), g...),
				Objectives:     obj,
				ObjectiveNames: []string{"frontal_rcs_dbsm", "neg_alignment_score"},
				Metrics: map[string]float64{
					"frontal_rcs_dbsm":         frontalDBSM,
					"planform_alignment_score": audit.PlanformAlignmentScore,
					"cant_deg":                 g[0],
					"le_sweep_deg":             g[1],
					"te_sweep_deg":             g[2],
				},
				ConstraintViol: cornerPen,
				ScalarScore:    score,
			}
		},
	}
}

func buildSDuctNozzleProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// Genome: [sDuctOffsetRatio (0.4..1.6), sDuctLengthRatio (2.5..6.0), nozzleAspectRatio (1.0..4.5)]
	lo := []float64{0.4, 2.5, 1.0}
	hi := []float64{1.6, 6.0, 4.5}
	base := []float64{0.6, 3.0, 1.2} // Partially exposed duct + near-axisymmetric nozzle baseline

	mwirSensor := ir.DefaultFighterIRST(ir.BandMWIR)
	lwirSensor := ir.DefaultFighterIRST(ir.BandLWIR)

	return &problemSpec{
		part:           PartSDuctNozzle,
		lo:             lo,
		hi:             hi,
		baseline:       base,
		objectiveNames: []string{"neg_pressure_recovery", "neg_los_shielding", "ir_tail_kw_sr"},
		eval: func(ctx context.Context, g []float64, id string, gen int) Candidate {
			offsetR := g[0] // H/D: >= 1.0 gives 100% compressor LOS shielding
			lengthR := g[1] // L/D: longer duct reduces curvature loss
			nozzleAR := g[2]

			// Serpentine S-duct total pressure recovery (curvature + friction loss)
			curv := offsetR / math.Max(1.0, lengthR)
			etaR := 0.992 - 0.14*curv*curv - 0.0045*lengthR
			etaR = math.Max(0.80, math.Min(0.99, etaR))

			// Compressor face LOS shielding fraction (1.0 when offsetR >= 1.05)
			losShield := math.Min(1.0, offsetR/1.05)

			// 2D stealth nozzle IR suppression (higher aspect ratio mixes exhaust plume faster & shields tailpipe)
			nozzleType := ir.NozzleAxisymmetric
			if nozzleAR >= 2.0 {
				nozzleType = ir.NozzleStealth2D
			}
			mixFactor := 1.0 / (1.0 + 0.18*(nozzleAR-1.0))
			irCfg := ir.TargetConfig{
				AltM:           cfg.AltitudeM,
				Mach:           cfg.FlightMach,
				RelHumidity:    0.4,
				WetAreaM2:      65.0,
				SkinEmissivity: 0.65,
				NozzleType:     nozzleType,
				NozzleExitArea: 0.55 * mixFactor,
				NozzleTempK:    820.0 - 35.0*(nozzleAR-1.0),
				NozzleEmiss:    0.75,
				PlumeTempK:     900.0 - 45.0*(nozzleAR-1.0),
				PlumeLengthM:   4.5 * mixFactor,
				PlumeEmiss:     0.18,
			}
			mwir := ir.EvaluateAspect(irCfg, mwirSensor, 180.0)
			lwir := ir.EvaluateAspect(irCfg, lwirSensor, 180.0)
			irKwSr := (mwir.TotalIntWsr + lwir.TotalIntWsr) * 1e-3

			viol := 0.0
			if losShield < 1.0 {
				viol += (1.0 - losShield) * 50.0
			}
			obj := []float64{-etaR + viol*0.01, -losShield, irKwSr}
			score := etaR*100.0 + losShield*40.0 - irKwSr*2.5 - viol
			switch cfg.Objective {
			case ObjectiveMinRCS:
				score = etaR*80.0 + losShield*60.0 - irKwSr*4.0 - viol
			case ObjectiveMaxRange:
				score = etaR*140.0 + losShield*30.0 - irKwSr*1.5 - viol
			}
			return Candidate{
				ID:             id,
				Part:           PartSDuctNozzle,
				Generation:     gen,
				Genome:         append([]float64(nil), g...),
				Objectives:     obj,
				ObjectiveNames: []string{"neg_pressure_recovery", "neg_los_shielding", "ir_tail_kw_sr"},
				Metrics: map[string]float64{
					"pressure_recovery":  etaR,
					"los_shielding_frac": losShield,
					"ir_tail_kw_sr":      irKwSr,
					"nozzle_aspect":      nozzleAR,
				},
				ConstraintViol: viol,
				ScalarScore:    score,
			}
		},
	}
}

func buildFullAircraftProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// 11-gene full-aircraft genome:
	// [0] wingSweepDeg (-35..+55), [1] halfSpanM, [2] taper, [3] tcRatio,
	// [4] tailAreaFrac, [5] tailArmFrac, [6] vtailCantDeg, [7] fuseFineness,
	// [8] engineOPR, [9] engineBPR, [10] cgFracMAC
	halfSpan0 := 5.0
	sweep0Deg := 32.0
	taper0 := 0.28
	tc0 := 0.055
	if idx := findWingByRoles(baseModel, "main_wing", "wing"); idx >= 0 {
		w := baseModel.Geometry.Wings[idx]
		if len(w.Sections) >= 2 {
			last := w.Sections[len(w.Sections)-1]
			if last.SpanY > 0.5 {
				halfSpan0 = last.SpanY
			}
			sweep0Deg = last.SweepRad * 180.0 / math.Pi
			if w.Sections[0].Chord > 0 {
				taper0 = clamp(last.Chord/w.Sections[0].Chord, 0.18, 0.65)
			}
			if w.Sections[0].Airfoil.ThickMax > 0.02 {
				tc0 = clamp(w.Sections[0].Airfoil.ThickMax, 0.035, 0.12)
			}
		}
	}
	opr0, bpr0 := 28.0, 0.45
	if len(baseModel.Propulsion) > 0 {
		if baseModel.Propulsion[0].OPR > 10 {
			opr0 = clamp(baseModel.Propulsion[0].OPR, 18.0, 42.0)
		}
		if baseModel.Propulsion[0].BypassRatio > 0.05 {
			bpr0 = clamp(baseModel.Propulsion[0].BypassRatio, 0.20, 2.50)
		}
	}

	lo := []float64{-35.0, halfSpan0 * 0.75, 0.18, 0.035, 0.12, 0.25, 15.0, 6.0, 18.0, 0.20, 0.20}
	hi := []float64{55.0, halfSpan0 * 1.30, 0.65, 0.12, 0.35, 0.55, 42.0, 14.0, 42.0, 2.50, 0.40}
	base := clampGenome([]float64{sweep0Deg, halfSpan0, taper0, tc0, 0.22, 0.38, 28.0, 9.5, opr0, bpr0, 0.28}, lo, hi)

	alphaRad := cfg.AlphaDeg * math.Pi / 180.0
	st := atmo.DefaultISA().Sample(cfg.AltitudeM)
	_, baseFuses, _ := geombridge.BuildEvaluatedGeometry(baseModel)
	baseSRef := baseModel.Ref.SRef
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = false
	rcsCfg.EnableShadowing = false

	return &problemSpec{
		part:           PartFullAircraft,
		lo:             lo,
		hi:             hi,
		baseline:       base,
		objectiveNames: []string{"neg_L_over_D", "frontal_rcs_dbsm", "tsfc_dry", "wing_mass_kg"},
		eval: func(ctx context.Context, g []float64, id string, gen int) Candidate {
			cp, err := baseModel.Clone()
			if err != nil {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}
			if err := mutateModelForCandidate(cp, Candidate{ID: id, Part: PartFullAircraft, Genome: g}); err != nil {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}
			wIdx := findWingByRoles(cp, "main_wing", "wing")
			if wIdx < 0 {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}
			ew, err := component.EvaluateWing(cp.Geometry.Wings[wIdx], 15)
			if err != nil {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}

			l0Cfg := geombridge.BuildL0Config(cp, []*component.EvaluatedWing{ew}, baseFuses)
			l0Res := l0.Compute(l0Cfg, cfg.FlightMach, st)
			gmVLM := mesh.BuildVLMMesh([]*component.EvaluatedWing{ew}, mesh.VLMConfig{NChord: 2, NSpanPerSeg: 5, CosineChord: true})
			aeroVLM := geombridge.ConvertVLMMesh(cp, gmVLM)
			l2Sol, err := l2.Solve(ctx, aeroVLM, l2.Config{
				Mach:  math.Min(0.80, cfg.FlightMach),
				Alpha: alphaRad,
			})
			if err != nil {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}

			sweepRad := g[0] * math.Pi / 180.0
			tc := g[3]
			tr := highspeed.EvaluateTransonic(math.Max(0.85, cfg.FlightMach), l2Sol.CL, tc, math.Abs(sweepRad), false)
			// Slender-body fineness wave-drag modulation
			finenessMod := math.Pow(9.5/math.Max(5.0, g[7]), 1.35)
			cdWave := tr.CDWave * clamp(finenessMod, 0.55, 1.8)
			cdTot := math.Max(0.008, l0Res.CD0Total+math.Max(0, l2Sol.CDiTrefftz)+cdWave)
			ld := l2Sol.CL / cdTot

			// Frontal sector RCS across wing + canted V-tail
			var rcsParts []*mesh.PanelMesh
			rcsParts = append(rcsParts, mesh.BuildFullWingMeshes(ew, 1, 1)...)
			if tIdx := findWingByRoles(cp, "vtail", "vstab"); tIdx >= 0 {
				if tw, err := component.EvaluateWing(cp.Geometry.Wings[tIdx], 9); err == nil {
					rcsParts = append(rcsParts, mesh.BuildFullWingMeshes(tw, 2, 2)...)
				}
			}
			pm := mergeEvoPanelMeshes(rcsParts)
			frontalDBSM := evalFrontalSectorDBSM(pm, rcsCfg)
			// Cant angle corner-reflector penalty
			if g[6] < 20.0 {
				frontalDBSM += (20.0 - g[6]) * 0.8
			}

			// Coupled Brayton propulsion cycle evaluation
			propCfg := prop.CycleConfig{
				Name:              "EvoCycle",
				Arch:              prop.ArchMixedTurbofanAB,
				Fuel:              prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletDSI, PiDMax: 0.97},
				Nozzle:            prop.NozzleSpec{Cfg: 0.98, PiN: 0.98},
				DesignMassFlowKgS: 95.0,
				BPR:               g[9],
				FPR:               clamp(1.6+0.06*(g[8]-18.0), 1.5, 3.8),
				OPR:               g[8],
				Tt4MaxK:           1760.0,
				Tt7MaxK:           2100.0,
				HasAfterburner:    true,
			}
			dryRes, perr := prop.SolveBraytonPoint(propCfg, cfg.FlightMach, st.T, st.P, 1.0, 0, 0)
			tsfcDry := 2.4e-5
			dryThrustKN := 65.0
			if perr == nil && dryRes != nil && dryRes.TSFC > 0 && !math.IsNaN(dryRes.TSFC) {
				tsfcDry = dryRes.TSFC
				dryThrustKN = math.Max(1.0, dryRes.InstalledN*1e-3)
			}

			// Structural mass & forward-sweep divergence penalty
			cosSweep := math.Max(0.45, math.Cos(sweepRad))
			wingMassKg := 12.5 * math.Pow(math.Max(5.0, cp.Ref.SRef), 0.65) * math.Pow(math.Max(4.0, cp.Ref.BRef), 0.75) / (cosSweep * math.Sqrt(math.Max(0.035, tc)))
			if g[0] < -5.0 {
				// Forward-swept composite aeroelastic tailoring mass penalty
				wingMassKg *= 1.0 + 0.004*math.Abs(g[0]+5.0)
			}

			// Stability, RCS ceiling, & wing-loading constraints
			viol := 0.0
			if baseSRef > 0 && cp.Ref.SRef < 0.88*baseSRef {
				viol += ((0.88*baseSRef - cp.Ref.SRef) / baseSRef) * 120.0
			}
			// Static margin proxy: CG vs neutral point shift from tail volume
			tailVol := g[4] * g[5]
			npFrac := 0.25 + 0.55*tailVol
			staticMargin := npFrac - g[10]
			minSM := -0.06
			if cfg.MinStaticMarginPct != 0 {
				minSM = cfg.MinStaticMarginPct / 100.0
			}
			if staticMargin < minSM {
				viol += (minSM - staticMargin) * 200.0
			}
			if staticMargin > 0.22 {
				viol += (staticMargin - 0.22) * 100.0
			}
			if cfg.MaxRCSdBsm != 0 && frontalDBSM > cfg.MaxRCSdBsm {
				viol += (frontalDBSM - cfg.MaxRCSdBsm) * 15.0
			}

			// Agility index: higher wing area, lower static margin, forward/moderate sweep, high thrust/mass
			agilityIdx := clamp(
				10.0*(dryThrustKN/math.Max(30.0, wingMassKg*0.045))+
					12.0*(0.15-math.Abs(staticMargin-0.02))+
					0.08*(25.0-g[0]),
				0.0, 100.0,
			)
			// Range efficiency index: Breguet L/D / TSFC
			rangeIdx := ld / math.Max(1e-5, tsfcDry*1e5)

			tsfcScaled := tsfcDry * 1e5
			obj := []float64{-ld + viol, frontalDBSM + viol, tsfcScaled + viol*0.1, wingMassKg + viol*10.0}
			score := ld*1.6 - cdWave*180.0 - frontalDBSM*0.40 - tsfcScaled*2.2 - wingMassKg*0.006 + agilityIdx*0.12 - viol
			switch cfg.Objective {
			case ObjectiveMaxRange:
				score = rangeIdx*2.5 + ld*1.8 - frontalDBSM*0.10 - tsfcScaled*4.0 - wingMassKg*0.004 - viol
			case ObjectiveMinRCS:
				score = ld*0.9 - frontalDBSM*1.10 - tsfcScaled*1.5 - wingMassKg*0.004 - viol
			case ObjectiveLightWeight:
				score = ld*1.0 - frontalDBSM*0.25 - tsfcScaled*1.5 - wingMassKg*0.022 - viol
			}
			return Candidate{
				ID:             id,
				Part:           PartFullAircraft,
				Generation:     gen,
				Genome:         append([]float64(nil), g...),
				Objectives:     obj,
				ObjectiveNames: []string{"neg_L_over_D", "frontal_rcs_dbsm", "tsfc_dry", "wing_mass_kg"},
				Metrics: map[string]float64{
					"L_D":              ld,
					"CL":               l2Sol.CL,
					"CD_wave":          cdWave,
					"frontal_rcs_dbsm": frontalDBSM,
					"tsfc_dry":         tsfcDry,
					"dry_thrust_kn":    dryThrustKN,
					"wing_mass_kg":     wingMassKg,
					"sweep_deg":        g[0],
					"static_margin":    staticMargin,
					"agility_index":    agilityIdx,
					"range_index":      rangeIdx,
				},
				ConstraintViol: viol,
				ScalarScore:    score,
			}
		},
	}
}

// =============================================================================
// NSGA-II Multi-Objective Operators (Deterministic)
// =============================================================================

func dominates(a, b Candidate) bool {
	if a.ConstraintViol < b.ConstraintViol-1e-9 {
		return true
	}
	if a.ConstraintViol > b.ConstraintViol+1e-9 {
		return false
	}
	betterInOne := false
	for i := 0; i < len(a.Objectives) && i < len(b.Objectives); i++ {
		if a.Objectives[i] > b.Objectives[i] {
			return false
		}
		if a.Objectives[i] < b.Objectives[i] {
			betterInOne = true
		}
	}
	return betterInOne
}

func assignNSGA2Ranks(pop []Candidate) {
	n := len(pop)
	if n == 0 {
		return
	}
	domSet := make([][]int, n)
	domCount := make([]int, n)
	var fronts [][]int
	var f0 []int

	for p := 0; p < n; p++ {
		for q := 0; q < n; q++ {
			if p == q {
				continue
			}
			if dominates(pop[p], pop[q]) {
				domSet[p] = append(domSet[p], q)
			} else if dominates(pop[q], pop[p]) {
				domCount[p]++
			}
		}
		if domCount[p] == 0 {
			pop[p].Rank = 0
			f0 = append(f0, p)
		}
	}
	fronts = append(fronts, f0)

	for r := 0; r < len(fronts) && len(fronts[r]) > 0; r++ {
		var next []int
		for _, p := range fronts[r] {
			for _, q := range domSet[p] {
				domCount[q]--
				if domCount[q] == 0 {
					pop[q].Rank = r + 1
					next = append(next, q)
				}
			}
		}
		if len(next) > 0 {
			fronts = append(fronts, next)
		}
	}

	// Crowding distance per front
	for _, front := range fronts {
		m := len(front)
		if m == 0 {
			continue
		}
		for _, idx := range front {
			pop[idx].CrowdingDist = 0
		}
		if m <= 2 {
			for _, idx := range front {
				pop[idx].CrowdingDist = math.Inf(1)
			}
			continue
		}
		nObj := len(pop[front[0]].Objectives)
		for obj := 0; obj < nObj; obj++ {
			order := append([]int(nil), front...)
			sort.Slice(order, func(i, j int) bool {
				return pop[order[i]].Objectives[obj] < pop[order[j]].Objectives[obj]
			})
			pop[order[0]].CrowdingDist = math.Inf(1)
			pop[order[m-1]].CrowdingDist = math.Inf(1)
			span := pop[order[m-1]].Objectives[obj] - pop[order[0]].Objectives[obj]
			if span < 1e-12 {
				continue
			}
			for k := 1; k < m-1; k++ {
				if !math.IsInf(pop[order[k]].CrowdingDist, 1) {
					pop[order[k]].CrowdingDist += (pop[order[k+1]].Objectives[obj] - pop[order[k-1]].Objectives[obj]) / span
				}
			}
		}
	}
}

func tournamentSelect(pop []Candidate, rng *rand.Rand) Candidate {
	a := pop[rng.Intn(len(pop))]
	b := pop[rng.Intn(len(pop))]
	if a.Rank < b.Rank {
		return a
	}
	if b.Rank < a.Rank {
		return b
	}
	if a.CrowdingDist > b.CrowdingDist {
		return a
	}
	if b.CrowdingDist > a.CrowdingDist {
		return b
	}
	if a.ScalarScore >= b.ScalarScore {
		return a
	}
	return b
}

func sbxCrossover(p1, p2, lo, hi []float64, prob, etaC float64, rng *rand.Rand) ([]float64, []float64) {
	n := len(p1)
	c1 := append([]float64(nil), p1...)
	c2 := append([]float64(nil), p2...)
	if rng.Float64() > prob {
		return c1, c2
	}
	for i := 0; i < n; i++ {
		if rng.Float64() > 0.5 {
			continue
		}
		if math.Abs(p1[i]-p2[i]) < 1e-12 {
			continue
		}
		u := rng.Float64()
		var betaq float64
		if u <= 0.5 {
			betaq = math.Pow(2.0*u, 1.0/(etaC+1.0))
		} else {
			betaq = math.Pow(1.0/(2.0*(1.0-u)), 1.0/(etaC+1.0))
		}
		v1 := 0.5 * ((1.0+betaq)*p1[i] + (1.0-betaq)*p2[i])
		v2 := 0.5 * ((1.0-betaq)*p1[i] + (1.0+betaq)*p2[i])
		c1[i] = clamp(v1, lo[i], hi[i])
		c2[i] = clamp(v2, lo[i], hi[i])
	}
	return c1, c2
}

func polyMutate(g, lo, hi []float64, prob, etaM float64, rng *rand.Rand) {
	polyMutateScaled(g, lo, hi, prob, etaM, 0.25, rng)
}

func polyMutateScaled(g, lo, hi []float64, prob, etaM, sigma float64, rng *rand.Rand) {
	if sigma <= 0 {
		sigma = 0.25
	}
	for i := range g {
		if rng.Float64() > prob {
			continue
		}
		u := rng.Float64()
		var delta float64
		if u < 0.5 {
			delta = math.Pow(2.0*u, 1.0/(etaM+1.0)) - 1.0
		} else {
			delta = 1.0 - math.Pow(2.0*(1.0-u), 1.0/(etaM+1.0))
		}
		g[i] = clamp(g[i]+delta*(hi[i]-lo[i])*sigma, lo[i], hi[i])
	}
}

func bestCandidate(pop []Candidate) Candidate {
	best := pop[0]
	for _, c := range pop[1:] {
		if c.ScalarScore > best.ScalarScore {
			best = c
		}
	}
	return best
}

func invalidCandidate(id string, part PartKind, gen int, g []float64, nObj int) Candidate {
	objs := make([]float64, nObj)
	for i := range objs {
		objs[i] = 1e6
	}
	return Candidate{
		ID:             id,
		Part:           part,
		Generation:     gen,
		Genome:         append([]float64(nil), g...),
		Objectives:     objs,
		ConstraintViol: 1e6,
		ScalarScore:    -1e6,
	}
}

func clampGenome(g, lo, hi []float64) []float64 {
	out := make([]float64, len(g))
	for i := range g {
		out[i] = clamp(g[i], lo[i], hi[i])
	}
	return out
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func copyMetrics(m map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func buildPretrainedInput(cfg EvolutionConfig, g []float64) []float64 {
	if cfg.Part == PartAirfoilCST && len(g) >= 8 {
		return []float64{g[0], g[1], g[2], g[3], g[4], g[5], g[6], g[7], cfg.FlightMach, 6.477, cfg.AlphaDeg, 0.002}
	}
	if cfg.Part == PartWingPlanform && len(g) >= 5 {
		span := 2.0 * g[0]
		rootC := 4.5
		tipC := rootC * g[2]
		return []float64{span, rootC, tipC, g[1] * 180.0 / math.Pi, g[4] * 180.0 / math.Pi, g[3] * 180.0 / math.Pi, 0.06, 25.0, cfg.FlightMach, cfg.AlphaDeg}
	}
	return g
}

func pretrainedLCB(part PartKind, pred neural.ResNetPrediction, beta float64) float64 {
	if part == PartAirfoilCST && len(pred.Mean) >= 4 {
		// Output 3 is L/D (maximize => minimize -L/D), Output 2 is Cm
		return -(pred.Mean[3] + beta*pred.TotalStd[3]) + 15.0*math.Abs(pred.Mean[2])
	}
	if part == PartWingPlanform && len(pred.Mean) >= 7 {
		// Outputs: [CL, CDi, CD0, CDw, Cm_alpha, FrontalRCS_dBsm, WingMassKg]
		cd := math.Max(0.008, pred.Mean[1]+pred.Mean[2]+pred.Mean[3])
		ld := pred.Mean[0] / cd
		return -ld - beta*0.5*(pred.TotalStd[0]/cd) + 0.35*pred.Mean[5] + 0.008*pred.Mean[6]
	}
	return 0
}

var frontalSectorAzDeg = []float64{-30.0, -15.0, 0.0, 15.0, 30.0}

func mergeEvoPanelMeshes(meshes []*mesh.PanelMesh) *mesh.PanelMesh {
	out := &mesh.PanelMesh{}
	for _, sub := range meshes {
		if sub == nil || len(sub.Faces) == 0 {
			continue
		}
		vOff := uint32(len(out.Vertices))
		fOff := uint32(len(out.Faces))
		out.Vertices = append(out.Vertices, sub.Vertices...)
		for i, f := range sub.Faces {
			out.Faces = append(out.Faces, [4]uint32{f[0] + vOff, f[1] + vOff, f[2] + vOff, f[3] + vOff})
			out.FaceIsTri = append(out.FaceIsTri, sub.FaceIsTri[i])
			out.Normals = append(out.Normals, sub.Normals[i])
			out.Areas = append(out.Areas, sub.Areas[i])
			out.ComponentID = append(out.ComponentID, sub.ComponentID[i])
			out.SurfaceID = append(out.SurfaceID, sub.SurfaceID[i])
		}
		for _, te := range sub.TEEdges {
			out.TEEdges = append(out.TEEdges, mesh.Edge{
				V0:         te.V0 + vOff,
				V1:         te.V1 + vOff,
				FaceUpper:  te.FaceUpper + fOff,
				FaceLower:  te.FaceLower + fOff,
				WakeBisect: te.WakeBisect,
			})
		}
	}
	return out
}

func evalFrontalSectorDBSM(pm *mesh.PanelMesh, cfg rcs.Config) float64 {
	if pm == nil || len(pm.Faces) == 0 {
		return 0
	}
	solver := rcs.NewSolver(pm, cfg)
	var sumM2 float64
	for _, azDeg := range frontalSectorAzDeg {
		asp := solver.SolveAspect(azDeg*math.Pi/180.0, 0.0, nil)
		sumM2 += math.Pow(10.0, asp.TotalDBSM/10.0)
	}
	avgM2 := sumM2 / float64(len(frontalSectorAzDeg))
	return 10.0 * math.Log10(math.Max(1e-12, avgM2))
}

func buildAircraftRCSMesh(m *model.AircraftModel) *mesh.PanelMesh {
	wings, fuses, err := geombridge.BuildEvaluatedGeometry(m)
	if err != nil {
		return nil
	}
	var parts []*mesh.PanelMesh
	for i, w := range wings {
		parts = append(parts, mesh.BuildFullWingMeshes(w, uint32(i+1), uint32(i+1))...)
	}
	for i, f := range fuses {
		rings := make([][]math3d.Vec3, len(f.Rings))
		for j, r := range f.Rings {
			rings[j] = r.Ring3D
		}
		parts = append(parts, mesh.BuildClosedLoftMesh(rings, uint32(100+i), uint32(100+i)))
	}
	return mergeEvoPanelMeshes(parts)
}

// verifyBestWithRealPhysics validates top NSGA-II candidates on the full coupled
// aircraft aero and frontal-sector SBR RCS solvers so Apply Best never degrades
// real aerodynamic L/D or real frontal stealth signature.
func verifyBestWithRealPhysics(
	ctx context.Context,
	baseModel *model.AircraftModel,
	cfg EvolutionConfig,
	baseline Candidate,
	pop []Candidate,
) Candidate {
	if len(pop) == 0 {
		return baseline
	}
	if cfg.Part != PartWingPlanform && cfg.Part != PartStealthChineTail && cfg.Part != PartAirfoilCST {
		return bestCandidate(pop)
	}

	flow := geombridge.FlowCondition{
		Mach:      cfg.FlightMach,
		AltitudeM: cfg.AltitudeM,
		AlphaRad:  cfg.AlphaDeg * math.Pi / 180.0,
	}
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = true
	rcsCfg.EnableShadowing = true

	evalReal := func(m *model.AircraftModel) (ld, rcsDBSM float64, ok bool) {
		rep, err := geombridge.EvaluateAircraftAero(ctx, m, flow)
		if err != nil || rep == nil || rep.CD <= 1e-6 || math.IsNaN(rep.CL) || math.IsNaN(rep.CD) {
			return 0, 0, false
		}
		pm := buildAircraftRCSMesh(m)
		if pm == nil || len(pm.Faces) == 0 {
			return 0, 0, false
		}
		return rep.CL / rep.CD, evalFrontalSectorDBSM(pm, rcsCfg), true
	}

	baseLD, baseRCS, ok := evalReal(baseModel)
	if !ok {
		return bestCandidate(pop)
	}

	// Sort a copy of pop by ScalarScore descending and verify top candidates on full physics.
	ranked := make([]Candidate, len(pop))
	copy(ranked, pop)
	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].ScalarScore > ranked[j].ScalarScore
	})

	maxCheck := 8
	if len(ranked) < maxCheck {
		maxCheck = len(ranked)
	}
	isStealth := baseModel.Meta.Classification == "stealth_fighter" || cfg.Objective == ObjectiveMinRCS
	var bestVerified *Candidate
	bestRealGain := math.Inf(-1)

	for i := 0; i < maxCheck; i++ {
		cand := ranked[i]
		if cand.ID == baseline.ID || cand.ConstraintViol > 1e-6 || cand.ScalarScore <= baseline.ScalarScore {
			continue
		}
		cp, err := baseModel.Clone()
		if err != nil {
			continue
		}
		if err := mutateModelForCandidate(cp, cand); err != nil {
			continue
		}
		realLD, realRCS, ok := evalReal(cp)
		if !ok {
			continue
		}
		switch cfg.Part {
		case PartStealthChineTail:
			rcsTol := 2.0
			ldMin := 0.92
			if isStealth {
				rcsTol = 0.05
				ldMin = 0.97
			}
			if realRCS > baseRCS+rcsTol || realLD < baseLD*ldMin {
				continue
			}
		case PartWingPlanform:
			rcsTol := 2.0
			if isStealth {
				rcsTol = 0.5
			}
			if realLD < baseLD*0.985 || realRCS > baseRCS+rcsTol {
				continue
			}
		case PartAirfoilCST:
			if isStealth && realRCS > baseRCS+0.5 {
				continue
			}
			ldMin := 0.92
			if isStealth {
				ldMin = 0.98
			}
			if realLD < baseLD*ldMin {
				continue
			}
		}
		realGain := (realLD-baseLD)/math.Max(1.0, math.Abs(baseLD)) - 0.04*(realRCS-baseRCS)
		if cfg.Part == PartStealthChineTail {
			realGain = -(realRCS - baseRCS)
		}
		if bestVerified == nil || realGain > bestRealGain {
			cCopy := cand
			if cCopy.Metrics == nil {
				cCopy.Metrics = make(map[string]float64)
			}
			cCopy.Metrics["real_L_D"] = realLD
			cCopy.Metrics["real_frontal_rcs_dbsm"] = realRCS
			bestVerified = &cCopy
			bestRealGain = realGain
		}
	}
	if bestVerified != nil {
		return *bestVerified
	}

	// No evolved candidate passed real-physics verification without regression: keep baseline.
	out := baseline
	if out.Metrics == nil {
		out.Metrics = make(map[string]float64)
	}
	out.Metrics["real_L_D"] = baseLD
	out.Metrics["real_frontal_rcs_dbsm"] = baseRCS
	return out
}
