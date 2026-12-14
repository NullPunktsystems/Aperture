package evo

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// Named aircraft archetype champions surfaced from the 2D MAP-Elites behavioral archive.
const (
	ArchetypeStealthInterceptor = "Stealth Interceptor"
	ArchetypeSupercruiser       = "Supercruiser"
	ArchetypeHighGDogfighter    = "High-G Dogfighter"
	ArchetypeLongRangeStrike    = "Long-Range Strike"
	ArchetypeMultiRoleBalanced  = "Multi-Role Balanced"
)

// MAPElitesConfig configures Hybrid Differentiable MAP-Elites + Active Learning.
type MAPElitesConfig struct {
	GridRows           int       `json:"grid_rows"`                       // Default 6 (alias of ArchiveBinsX)
	GridCols           int       `json:"grid_cols"`                       // Default 6 (alias of ArchiveBinsY)
	ArchiveBinsX       int       `json:"archive_bins_x,omitempty"`        // X-axis archive bins (2..24, default 6)
	ArchiveBinsY       int       `json:"archive_bins_y,omitempty"`        // Y-axis archive bins (2..24, default 6)
	InitialSamples     int       `json:"initial_samples"`                 // Exact-physics LHS warmup samples (default 20)
	Iterations         int       `json:"iterations"`                      // Active-learning outer loops (5..500; inherits cfg.Generations if 0)
	SurrogateBatchSize int       `json:"surrogate_batch_size"`            // Fast neural surrogate proposals per iter (default 256)
	GradSteps          int       `json:"grad_steps"`                      // Analytical gradient ascent steps per elite (default 6)
	GradientSteps      int       `json:"gradient_steps,omitempty"`        // UI alias for GradSteps
	GradStepSize       float64   `json:"grad_step_size"`                  // Normalized step size along grad_x Score (default 0.06)
	MutationSigma      float64   `json:"mutation_sigma,omitempty"`        // Mutation perturbation scale (default 0.25)
	ExactVerifyPerIter int       `json:"exact_verify_per_iter"`           // High-sigma + top surrogate candidates verified per iter (default 6)
	UncertaintyWeight  float64   `json:"uncertainty_weight"`              // Epistemic sigma weight for active-learning acquisition (default 0.35)
	BehaviorAxes       [2]string `json:"behavior_axes,omitempty"`         // Optional [XAxis, YAxis] metric keys (e.g. ["L_D", "neg_rcs"])
}

// Normalized fills zero fields with fast, deterministic aerospace defaults.
func (c MAPElitesConfig) Normalized() MAPElitesConfig {
	if c.ArchiveBinsX > 0 && c.GridRows <= 0 {
		c.GridRows = c.ArchiveBinsX
	}
	if c.ArchiveBinsY > 0 && c.GridCols <= 0 {
		c.GridCols = c.ArchiveBinsY
	}
	if c.GridRows < 2 {
		c.GridRows = 6
	} else if c.GridRows > 24 {
		c.GridRows = 24
	}
	if c.GridCols < 2 {
		c.GridCols = 6
	} else if c.GridCols > 24 {
		c.GridCols = 24
	}
	c.ArchiveBinsX = c.GridRows
	c.ArchiveBinsY = c.GridCols

	if c.InitialSamples < 6 {
		c.InitialSamples = 20
	}
	if c.Iterations < 1 {
		c.Iterations = 10
	} else if c.Iterations > 500 {
		c.Iterations = 500
	}
	if c.SurrogateBatchSize < 16 {
		c.SurrogateBatchSize = 256
	}
	if c.GradientSteps > 0 && c.GradSteps <= 0 {
		c.GradSteps = c.GradientSteps
	}
	if c.GradSteps < 1 {
		c.GradSteps = 6
	}
	c.GradientSteps = c.GradSteps
	if !isFiniteF64(c.GradStepSize) || c.GradStepSize <= 0 || c.GradStepSize > 1.0 {
		c.GradStepSize = 0.06
	}
	if !isFiniteF64(c.MutationSigma) || c.MutationSigma <= 0 || c.MutationSigma > 1.0 {
		c.MutationSigma = 0.25
	}
	if c.ExactVerifyPerIter < 2 {
		c.ExactVerifyPerIter = 6
	}
	if !isFiniteF64(c.UncertaintyWeight) || c.UncertaintyWeight <= 0 {
		c.UncertaintyWeight = 0.35
	}
	return c
}

// MAPElitesCell represents one occupied niche in the 2D behavioral archive.
type MAPElitesCell struct {
	Row              int       `json:"row"`
	Col              int       `json:"col"`
	BehaviorX        float64   `json:"behavior_x"`
	BehaviorY        float64   `json:"behavior_y"`
	NormX            float64   `json:"norm_x"`
	NormY            float64   `json:"norm_y"`
	Archetype        string    `json:"archetype"`
	Candidate        Candidate `json:"candidate"`
	UncertaintySigma float64   `json:"uncertainty_sigma"`
	VerifiedExact    bool      `json:"verified_exact"`
	GradRefined      bool      `json:"grad_refined"`
}

// MAPElitesArchive holds the 2D quality-diversity grid and named archetype champions.
type MAPElitesArchive struct {
	Rows               int                  `json:"rows"`
	Cols               int                  `json:"cols"`
	AxisXLabel         string               `json:"axis_x_label"`
	AxisYLabel         string               `json:"axis_y_label"`
	AxisXMin           float64              `json:"axis_x_min"`
	AxisXMax           float64              `json:"axis_x_max"`
	AxisYMin           float64              `json:"axis_y_min"`
	AxisYMax           float64              `json:"axis_y_max"`
	Cells              []MAPElitesCell      `json:"cells"`
	ArchetypeChampions map[string]Candidate `json:"archetype_champions"`
	CoveragePct        float64              `json:"coverage_pct"`
	QDScore            float64              `json:"qd_score"`
	SurrogateEvals     int                  `json:"surrogate_evals"`
	ExactEvals         int                  `json:"exact_evals"`
	GradRefinements    int                  `json:"grad_refinements"`
	SurrogateR2        float64              `json:"surrogate_r2"`
}

// RunMAPElites executes Hybrid Differentiable Gradient-Guided MAP-Elites with
// epistemic uncertainty (sigma) active learning.
//
// Every candidate placed in the returned MAPElitesArchive is verified by the exact
// Aperture physics solver so zero neural hallucinations survive.
func RunMAPElites(
	ctx context.Context,
	baseModel *model.AircraftModel,
	cfg EvolutionConfig,
	meCfg MAPElitesConfig,
	onProgress ProgressFunc,
) (*EvolutionResult, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureOptimize); err != nil {
		return nil, fmt.Errorf("evo map-elites: %w", err)
	}
	if baseModel == nil {
		return nil, fmt.Errorf("evo: nil base AircraftModel")
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	t0 := time.Now()
	cfg = cfg.Normalized()
	if meCfg.Iterations <= 0 && cfg.Generations > 0 {
		meCfg.Iterations = cfg.Generations
	}
	if (!isFiniteF64(meCfg.MutationSigma) || meCfg.MutationSigma <= 0) && cfg.MutationSigma > 0 {
		meCfg.MutationSigma = cfg.MutationSigma
	}
	meCfg = meCfg.Normalized()

	prob, err := buildProblemSpec(baseModel, cfg)
	if err != nil {
		return nil, err
	}

	rng := rand.New(rand.NewSource(cfg.Seed + 2026))
	nVars := len(prob.lo)
	gpuProbe := compute.ProbeLocalGPU(ctx)

	// Behavioral descriptors: (bx = Speed/Efficiency, by = Stealth/Agility) or custom BehaviorAxes
	axisXLabel, axisYLabel, bxMin, bxMax, byMin, byMax := behaviorAxesForPart(cfg.Part, meCfg.BehaviorAxes)

	// 1. Seed exact-physics archive with baseline + Latin Hypercube samples
	exactCands := make([]Candidate, 0, meCfg.InitialSamples+meCfg.Iterations*meCfg.ExactVerifyPerIter)
	baseline := prob.eval(ctx, prob.baseline, "map-baseline", 0)
	exactCands = append(exactCands, baseline)

	lhs := mapElitesLHS(meCfg.InitialSamples-1, prob.lo, prob.hi, rng)
	for i, g := range lhs {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c := prob.eval(ctx, g, fmt.Sprintf("map-init-%d", i+1), 0)
		exactCands = append(exactCands, c)
	}

	// Track dynamic bounds from initial exact evaluations so grid covers observed physics cleanly
	for _, c := range exactCands {
		bx, by := extractBehavior(cfg.Part, c, meCfg.BehaviorAxes)
		if isFiniteF64(bx) {
			if bx < bxMin {
				bxMin = bx
			}
			if bx > bxMax {
				bxMax = bx
			}
		}
		if isFiniteF64(by) {
			if by < byMin {
				byMin = by
			}
			if by > byMax {
				byMax = by
			}
		}
	}
	if !isFiniteF64(bxMin) || !isFiniteF64(bxMax) || bxMin > bxMax {
		bxMin, bxMax = 0.0, 1.0
	} else if bxMax-bxMin < 1e-6 {
		bxMax = bxMin + 1.0
	}
	if !isFiniteF64(byMin) || !isFiniteF64(byMax) || byMin > byMax {
		byMin, byMax = 0.0, 1.0
	} else if byMax-byMin < 1e-6 {
		byMax = byMin + 1.0
	}

	// 2D Archive grid: cells[r][c]
	grid := make([][]*MAPElitesCell, meCfg.GridRows)
	for r := range grid {
		grid[r] = make([]*MAPElitesCell, meCfg.GridCols)
	}

	insertArchive := func(c Candidate, sigma float64, gradRefined bool) {
		if !isFiniteF64(c.ConstraintViol) || c.ConstraintViol > 1e5 || !isFiniteF64(c.ScalarScore) {
			return
		}
		bx, by := extractBehavior(cfg.Part, c, meCfg.BehaviorAxes)
		if !isFiniteF64(bx) || !isFiniteF64(by) {
			return
		}
		if !isFiniteF64(sigma) || sigma < 0 {
			sigma = 0
		}
		nx := clamp((bx-bxMin)/(bxMax-bxMin), 0.0, 0.999999)
		ny := clamp((by-byMin)/(byMax-byMin), 0.0, 0.999999)
		row := int(nx * float64(meCfg.GridRows))
		col := int(ny * float64(meCfg.GridCols))
		if row < 0 {
			row = 0
		} else if row >= meCfg.GridRows {
			row = meCfg.GridRows - 1
		}
		if col < 0 {
			col = 0
		} else if col >= meCfg.GridCols {
			col = meCfg.GridCols - 1
		}
		cur := grid[row][col]
		if cur == nil || c.ScalarScore > cur.Candidate.ScalarScore {
			grid[row][col] = &MAPElitesCell{
				Row:              row,
				Col:              col,
				BehaviorX:        bx,
				BehaviorY:        by,
				NormX:            nx,
				NormY:            ny,
				Archetype:        classifyArchetype(row, col, meCfg.GridRows, meCfg.GridCols),
				Candidate:        c,
				UncertaintySigma: sigma,
				VerifiedExact:    true,
				GradRefined:      gradRefined,
			}
		}
	}

	for _, c := range exactCands {
		insertArchive(c, 0.0, false)
	}

	// 2. Online differentiable 5-MLP deep ensemble predicting [ScalarScore, BehaviorX, BehaviorY]
	ens := neural.NewEnsemble(neural.Config{
		InputDim:     nVars,
		OutputDim:    3,
		HiddenDims:   []int{32, 32},
		EnsembleSize: 5,
		Activation:   "silu",
		LearningRate: 0.012,
		WeightDecay:  1e-4,
		Seed:         cfg.Seed + 4099,
	})

	trainX := make([][]float64, 0, len(exactCands)+meCfg.Iterations*meCfg.ExactVerifyPerIter)
	trainY := make([][]float64, 0, len(exactCands)+meCfg.Iterations*meCfg.ExactVerifyPerIter)
	appendTrain := func(c Candidate) {
		if !isFiniteF64(c.ConstraintViol) || c.ConstraintViol > 1e5 || !isFiniteF64(c.ScalarScore) {
			return
		}
		if len(c.Genome) != nVars || !allFiniteF64(c.Genome) {
			return
		}
		bx, by := extractBehavior(cfg.Part, c, meCfg.BehaviorAxes)
		if !isFiniteF64(bx) || !isFiniteF64(by) {
			return
		}
		trainX = append(trainX, append([]float64(nil), c.Genome...))
		trainY = append(trainY, []float64{c.ScalarScore, bx, by})
	}
	for _, c := range exactCands {
		appendTrain(c)
	}

	surrEvals := 0
	gradRefinements := 0
	surrR2 := 0.0
	var history []GenerationEvent

	// 3. Hybrid Differentiable MAP-Elites + Active Learning loop
	for iter := 1; iter <= meCfg.Iterations; iter++ {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}

		// Refit neural surrogate on all exact-verified evaluations so far
		if len(trainX) >= 6 {
			if m, ferr := ens.Fit(trainX, trainY, 24); ferr == nil && isFiniteF64(m.R2) {
				surrR2 = m.R2
			}
		}

		// Collect current archive elites as parents
		elites := collectGridCandidates(grid)
		if len(elites) == 0 {
			elites = []Candidate{baseline}
		}

		type proposal struct {
			genome      []float64
			predScore   float64
			predBX      float64
			predBY      float64
			sigma       float64
			acq         float64
			gradRefined bool
		}
		proposals := make([]proposal, 0, meCfg.SurrogateBatchSize)

		// 3a. Fast neural surrogate screening of mutated & crossed-over elites
		mutProb := 0.1
		if nVars > 0 {
			mutProb = 1.0 / float64(nVars)
		}
		for i := 0; i < meCfg.SurrogateBatchSize; i++ {
			p1 := elites[rng.Intn(len(elites))]
			p2 := elites[rng.Intn(len(elites))]
			c1, _ := sbxCrossover(p1.Genome, p2.Genome, prob.lo, prob.hi, cfg.CrossoverProb, cfg.EtaC, rng)
			polyMutateScaled(c1, prob.lo, prob.hi, mutProb, cfg.EtaM, meCfg.MutationSigma, rng)

			mean, std := ens.Predict(c1)
			surrEvals++
			var predScore, predBX, predBY, sigma float64
			if len(mean) >= 3 {
				predScore, predBX, predBY = mean[0], mean[1], mean[2]
			}
			if len(std) >= 1 && isFiniteF64(std[0]) && std[0] >= 0 {
				sigma = std[0]
			}
			if !isFiniteF64(predScore) {
				predScore = -1e18
			}
			if !isFiniteF64(predBX) {
				predBX = 0
			}
			if !isFiniteF64(predBY) {
				predBY = 0
			}
			acq := predScore + meCfg.UncertaintyWeight*sigma
			if !isFiniteF64(acq) {
				acq = -1e18
			}
			proposals = append(proposals, proposal{
				genome:    c1,
				predScore: predScore,
				predBX:    predBX,
				predBY:    predBY,
				sigma:     sigma,
				acq:       acq,
			})
		}

		// 3b. Analytical gradient-guided local refinement: x <- clip(x + lr * grad_x Score)
		// Refine top-K proposals using exact ScalarGrad from pkg/evo/neural!
		sort.Slice(proposals, func(i, j int) bool { return proposals[i].acq > proposals[j].acq })
		nRefine := meCfg.ExactVerifyPerIter
		if nRefine > len(proposals) {
			nRefine = len(proposals)
		}
		dScoreOnly := []float64{1.0, 0.0, 0.0}
		for i := 0; i < nRefine; i++ {
			g := append([]float64(nil), proposals[i].genome...)
			for step := 0; step < meCfg.GradSteps; step++ {
				mean, std, gradX := ens.ScalarGrad(g, dScoreOnly)
				surrEvals++
				if len(gradX) < nVars || len(mean) < 3 || len(std) < 1 {
					break
				}
				gradNorm := 0.0
				validGrad := true
				for d := 0; d < nVars; d++ {
					if !isFiniteF64(gradX[d]) {
						validGrad = false
						break
					}
					span := prob.hi[d] - prob.lo[d]
					scaled := gradX[d] * span
					gradNorm += scaled * scaled
				}
				if !validGrad {
					break
				}
				gradNorm = math.Sqrt(gradNorm)
				if gradNorm < 1e-12 || !isFiniteF64(gradNorm) {
					break
				}
				lr := meCfg.GradStepSize / (1.0 + 0.25*float64(step))
				for d := 0; d < nVars; d++ {
					span := prob.hi[d] - prob.lo[d]
					dir := (gradX[d] * span) / gradNorm
					g[d] = clamp(g[d]+lr*dir*span, prob.lo[d], prob.hi[d])
				}
				if isFiniteF64(mean[0]) {
					proposals[i].predScore = mean[0]
				}
				if isFiniteF64(mean[1]) {
					proposals[i].predBX = mean[1]
				}
				if isFiniteF64(mean[2]) {
					proposals[i].predBY = mean[2]
				}
				if isFiniteF64(std[0]) && std[0] >= 0 {
					proposals[i].sigma = std[0]
				}
			}
			proposals[i].genome = g
			proposals[i].gradRefined = true
			gradRefinements++
		}

		// 3c. Active-learning selection: pick half highest-refined-score, half highest-epistemic-sigma
		nTop := meCfg.ExactVerifyPerIter / 2
		if nTop < 1 {
			nTop = 1
		}
		nUnc := meCfg.ExactVerifyPerIter - nTop

		selected := make([]proposal, 0, meCfg.ExactVerifyPerIter)
		for i := 0; i < nTop && i < len(proposals); i++ {
			selected = append(selected, proposals[i])
		}
		if nUnc > 0 && len(proposals) > nTop {
			rem := append([]proposal(nil), proposals[nTop:]...)
			sort.Slice(rem, func(i, j int) bool { return rem[i].sigma > rem[j].sigma })
			for i := 0; i < nUnc && i < len(rem); i++ {
				selected = append(selected, rem[i])
			}
		}

		// 3d. Exact physics verification of selected candidates (zero hallucinations!)
		for si, prop := range selected {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			cand := prob.eval(ctx, prop.genome, fmt.Sprintf("map-i%d-c%d", iter, si), iter)
			exactCands = append(exactCands, cand)
			appendTrain(cand)
			insertArchive(cand, prop.sigma, prop.gradRefined)
		}

		// Stream progress event
		allElites := collectGridCandidates(grid)
		best := baseline
		if len(allElites) > 0 {
			best = bestCandidate(allElites)
		}
		saved := surrEvals - len(exactCands)
		if saved < 0 {
			saved = 0
		}
		ev := GenerationEvent{
			Generation:         iter,
			TotalGens:          meCfg.Iterations,
			Backend:            BackendCPU,
			BestScore:          best.ScalarScore,
			BaselineScore:      baseline.ScalarScore,
			ParetoSize:         len(allElites),
			BestMetrics:        copyMetrics(best.Metrics),
			ElapsedMS:          time.Since(t0).Milliseconds(),
			SurrogateEnabled:   true,
			SurrogateR2:        surrR2,
			ScreenedCandidates: meCfg.SurrogateBatchSize,
			ExactEvalsSaved:    saved,
			Message:            fmt.Sprintf("MAP-Elites %dx%d: %d cells filled", meCfg.GridRows, meCfg.GridCols, len(allElites)),
		}
		history = append(history, ev)
		if onProgress != nil {
			onProgress(ev)
		}
	}

	// 4. Assemble final MAPElitesArchive and named ArchetypeChampions
	cells := make([]MAPElitesCell, 0, meCfg.GridRows*meCfg.GridCols)
	champions := make(map[string]Candidate)
	qdScore := 0.0
	for r := 0; r < meCfg.GridRows; r++ {
		for c := 0; c < meCfg.GridCols; c++ {
			cell := grid[r][c]
			if cell == nil {
				continue
			}
			cells = append(cells, *cell)
			qdScore += cell.Candidate.ScalarScore
			if prev, ok := champions[cell.Archetype]; !ok || cell.Candidate.ScalarScore > prev.ScalarScore {
				champions[cell.Archetype] = cell.Candidate
			}
		}
	}

	allElites := collectGridCandidates(grid)
	if len(allElites) == 0 {
		allElites = []Candidate{baseline}
	}
	assignNSGA2Ranks(allElites)
	var pareto []Candidate
	for _, c := range allElites {
		if c.Rank == 0 {
			pareto = append(pareto, c)
		}
	}
	if len(pareto) == 0 {
		pareto = []Candidate{bestCandidate(allElites)}
	}

	archive := &MAPElitesArchive{
		Rows:               meCfg.GridRows,
		Cols:               meCfg.GridCols,
		AxisXLabel:         axisXLabel,
		AxisYLabel:         axisYLabel,
		AxisXMin:           bxMin,
		AxisXMax:           bxMax,
		AxisYMin:           byMin,
		AxisYMax:           byMax,
		Cells:              cells,
		ArchetypeChampions: champions,
		CoveragePct:        100.0 * float64(len(cells)) / float64(meCfg.GridRows*meCfg.GridCols),
		QDScore:            qdScore,
		SurrogateEvals:     surrEvals,
		ExactEvals:         len(exactCands),
		GradRefinements:    gradRefinements,
		SurrogateR2:        surrR2,
	}

	return &EvolutionResult{
		Part:             cfg.Part,
		BackendRequested: cfg.Backend,
		BackendUsed:      BackendCPU,
		RoutingReason:    "hybrid differentiable MAP-Elites + active-learning neural surrogate",
		GPUProbe:         gpuProbe,
		Baseline:         baseline,
		Best:             bestCandidate(allElites),
		ParetoFront:      pareto,
		History:          history,
		MAPElites:        archive,
		ElapsedMS:        time.Since(t0).Milliseconds(),
	}, nil
}

func behaviorAxesForPart(part PartKind, custom [2]string) (xLabel, yLabel string, xMin, xMax, yMin, yMax float64) {
	switch part {
	case PartFullAircraft:
		xLabel, yLabel, xMin, xMax, yMin, yMax = "Speed / Aero Efficiency (L/D)", "Stealth / Agility (-RCS & Agility)", 4.0, 18.0, -10.0, 40.0
	case PartWingPlanform:
		xLabel, yLabel, xMin, xMax, yMin, yMax = "Aero Efficiency (L/D)", "Stealth (-Frontal RCS dBsm)", 4.0, 18.0, -25.0, 15.0
	case PartStealthChineTail:
		xLabel, yLabel, xMin, xMax, yMin, yMax = "Planform Alignment (%)", "Stealth (-Frontal RCS dBsm)", 40.0, 100.0, -20.0, 20.0
	case PartSDuctNozzle:
		xLabel, yLabel, xMin, xMax, yMin, yMax = "Pressure Recovery", "IR Suppression (-kW/sr)", 0.85, 0.99, -20.0, 0.0
	default:
		xLabel, yLabel, xMin, xMax, yMin, yMax = "Aero Efficiency (L/D)", "Pitch Stability (-|Cm0|)", 10.0, 90.0, -0.25, 0.0
	}
	if custom[0] != "" {
		xLabel = custom[0]
		xMin, xMax = math.Inf(1), math.Inf(-1)
	}
	if custom[1] != "" {
		yLabel = custom[1]
		yMin, yMax = math.Inf(1), math.Inf(-1)
	}
	return xLabel, yLabel, xMin, xMax, yMin, yMax
}

func extractBehavior(part PartKind, c Candidate, custom [2]string) (bx, by float64) {
	switch part {
	case PartFullAircraft:
		bx = c.Metrics["L_D"]
		by = -c.Metrics["frontal_rcs_dbsm"] + 0.25*c.Metrics["agility_index"]
	case PartWingPlanform:
		bx = c.Metrics["L_D"]
		by = -c.Metrics["frontal_rcs_dbsm"]
	case PartStealthChineTail:
		bx = c.Metrics["planform_alignment_score"]
		by = -c.Metrics["frontal_rcs_dbsm"]
	case PartSDuctNozzle:
		bx = c.Metrics["pressure_recovery"]
		by = -c.Metrics["ir_tail_kw_sr"]
	default:
		bx = c.Metrics["L_D"]
		by = -c.Metrics["abs_Cm0"]
	}
	if custom[0] != "" {
		if v, ok := lookupBehaviorMetric(c, custom[0]); ok {
			bx = v
		}
	}
	if custom[1] != "" {
		if v, ok := lookupBehaviorMetric(c, custom[1]); ok {
			by = v
		}
	}
	return bx, by
}

func lookupBehaviorMetric(c Candidate, key string) (float64, bool) {
	if v, ok := c.Metrics[key]; ok {
		return v, true
	}
	switch key {
	case "neg_rcs":
		if v, ok := c.Metrics["frontal_rcs_dbsm"]; ok {
			return -v, true
		}
	case "stealth_agility":
		return -c.Metrics["frontal_rcs_dbsm"] + 0.25*c.Metrics["agility_index"], true
	}
	return 0, false
}

func classifyArchetype(row, col, rows, cols int) string {
	highX := row >= rows/2
	highY := col >= cols/2
	switch {
	case highX && highY:
		return ArchetypeStealthInterceptor
	case highX && !highY:
		if row >= (rows*2)/3 {
			return ArchetypeSupercruiser
		}
		return ArchetypeLongRangeStrike
	case !highX && highY:
		return ArchetypeHighGDogfighter
	default:
		return ArchetypeMultiRoleBalanced
	}
}

func collectGridCandidates(grid [][]*MAPElitesCell) []Candidate {
	var out []Candidate
	for r := range grid {
		for c := range grid[r] {
			if grid[r][c] != nil {
				out = append(out, grid[r][c].Candidate)
			}
		}
	}
	return out
}

func mapElitesLHS(n int, lo, hi []float64, rng *rand.Rand) [][]float64 {
	d := len(lo)
	if len(hi) < d {
		d = len(hi)
	}
	if n <= 0 || d == 0 || rng == nil {
		return nil
	}
	out := make([][]float64, n)
	for i := range out {
		out[i] = make([]float64, d)
	}
	for dim := 0; dim < d; dim++ {
		perm := rng.Perm(n)
		span := hi[dim] - lo[dim]
		for i := 0; i < n; i++ {
			u := (float64(perm[i]) + rng.Float64()) / float64(n)
			out[i][dim] = lo[dim] + u*span
		}
	}
	return out
}

func isFiniteF64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
