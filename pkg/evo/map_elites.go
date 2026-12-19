package evo

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"github.com/NullPunktsystems/Gongjang-core/pkg/optim"
)

// Named commercial aerospace archetype champions surfaced from the 2D MAP-Elites behavioral archive.
const (
	ArchetypeUAV             = "UAV"
	ArchetypeGlider          = "Glider"
	ArchetypeGeneralAviation = "General Aviation"
	ArchetypeRegional        = "Regional"
	ArchetypeSoundingRocket  = "Sounding Rocket"

	// Commercial-safe compatibility aliases for existing callers.
	ArchetypeStealthInterceptor = ArchetypeUAV
	ArchetypeSupercruiser       = ArchetypeGlider
	ArchetypeHighGDogfighter    = ArchetypeSoundingRocket
	ArchetypeLongRangeStrike    = ArchetypeRegional
	ArchetypeMultiRoleBalanced  = ArchetypeGeneralAviation
)

// MAPElitesConfig configures Hybrid Differentiable MAP-Elites + Active Learning.
type MAPElitesConfig struct {
	GridRows           int       `json:"grid_rows"`                // Default 6 (alias of ArchiveBinsX)
	GridCols           int       `json:"grid_cols"`                // Default 6 (alias of ArchiveBinsY)
	ArchiveBinsX       int       `json:"archive_bins_x,omitempty"` // X-axis archive bins (2..24, default 6)
	ArchiveBinsY       int       `json:"archive_bins_y,omitempty"` // Y-axis archive bins (2..24, default 6)
	InitialSamples     int       `json:"initial_samples"`          // Exact-physics LHS warmup samples (default 20)
	Iterations         int       `json:"iterations"`               // Active-learning outer loops (5..500; inherits cfg.Generations if 0)
	SurrogateBatchSize int       `json:"surrogate_batch_size"`     // Fast neural surrogate proposals per iter (default 256)
	GradSteps          int       `json:"grad_steps"`               // Analytical gradient ascent steps per elite (default 6)
	GradientSteps      int       `json:"gradient_steps,omitempty"` // UI alias for GradSteps
	GradStepSize       float64   `json:"grad_step_size"`           // Normalized step size along grad_x Score (default 0.06)
	MutationSigma      float64   `json:"mutation_sigma,omitempty"` // Mutation perturbation scale (default 0.25)
	ExactVerifyPerIter int       `json:"exact_verify_per_iter"`    // High-sigma + top surrogate candidates verified per iter (default 6)
	UncertaintyWeight  float64   `json:"uncertainty_weight"`       // Epistemic sigma weight for active-learning acquisition (default 0.35)
	BehaviorAxes       [2]string `json:"behavior_axes,omitempty"`  // Optional [XAxis, YAxis] metric keys (e.g. ["L_D", "neg_rcs"])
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

var (
	localGPUProbeOnce sync.Once
	localGPUProbeVal  compute.GPUProbe
)

func cachedLocalGPUProbe(ctx context.Context) compute.GPUProbe {
	localGPUProbeOnce.Do(func() {
		localGPUProbeVal = compute.ProbeLocalGPU(ctx)
	})
	return localGPUProbeVal
}

type ensembleSurrogate struct {
	ens *neural.Ensemble
}

func (e ensembleSurrogate) Fit(x, y [][]float64, epochs int) (float64, error) {
	m, err := e.ens.Fit(x, y, epochs)
	if err != nil {
		return 0, err
	}
	return m.R2, nil
}

func (e ensembleSurrogate) Predict(x []float64) (mean, std []float64) {
	return e.ens.Predict(x)
}

func (e ensembleSurrogate) ScalarGrad(x, weights []float64) (mean, std, gradX []float64) {
	return e.ens.ScalarGrad(x, weights)
}

func toOptimCandidate(c Candidate) optim.Candidate[Candidate] {
	return optim.Candidate[Candidate]{
		ID:             c.ID,
		Generation:     c.Generation,
		Genome:         c.Genome,
		Objectives:     c.Objectives,
		ScalarScore:    c.ScalarScore,
		ConstraintViol: c.ConstraintViol,
		Metrics:        c.Metrics,
		Payload:        c,
		Rank:           c.Rank,
		CrowdingDist:   c.CrowdingDist,
	}
}

// RunMAPElites executes Hybrid Differentiable Gradient-Guided MAP-Elites with
// epistemic uncertainty (sigma) active learning via Gongjang-core/pkg/optim.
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

	nVars := len(prob.lo)
	gpuProbe := cachedLocalGPUProbe(ctx)
	axisXLabel, axisYLabel, bxMin, bxMax, byMin, byMax := behaviorAxesForPart(cfg.Part, meCfg.BehaviorAxes)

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

	coreCfg := optim.HybridMAPElitesConfig{
		MAPElitesConfig: optim.MAPElitesConfig{
			GridRows:       meCfg.GridRows,
			GridCols:       meCfg.GridCols,
			AxisXLabel:     axisXLabel,
			AxisYLabel:     axisYLabel,
			AxisXMin:       bxMin,
			AxisXMax:       bxMax,
			AxisYMin:       byMin,
			AxisYMax:       byMax,
			AutoBounds:     meCfg.BehaviorAxes[0] != "" || meCfg.BehaviorAxes[1] != "",
			InitialSamples: meCfg.InitialSamples,
			Iterations:     meCfg.Iterations,
			CrossoverProb:  cfg.CrossoverProb,
			EtaC:           cfg.EtaC,
			EtaM:           cfg.EtaM,
			MutationSigma:  meCfg.MutationSigma,
			Seed:           uint64(cfg.Seed),
			ClassifyNiche:  classifyArchetype,
		},
		SurrogateBatchSize: meCfg.SurrogateBatchSize,
		GradSteps:          meCfg.GradSteps,
		GradStepSize:       meCfg.GradStepSize,
		ExactVerifyPerIter: meCfg.ExactVerifyPerIter,
		UncertaintyWeight:  meCfg.UncertaintyWeight,
		FitEpochs:          24,
	}

	var baselineScore float64
	var history []GenerationEvent
	evalFn := func(ectx context.Context, genome []float64, id string, gen int) (optim.Candidate[Candidate], float64, float64, error) {
		c := prob.eval(ectx, genome, id, gen)
		if id == "map-baseline" {
			baselineScore = c.ScalarScore
		}
		bx, by := extractBehavior(cfg.Part, c, meCfg.BehaviorAxes)
		return toOptimCandidate(c), bx, by, nil
	}

	onIter := func(iev optim.HybridMAPElitesIterEvent[Candidate]) {
		saved := iev.SurrogateEvals - iev.ExactEvals
		if saved < 0 {
			saved = 0
		}
		ev := GenerationEvent{
			Generation:         iev.Iteration,
			TotalGens:          iev.TotalIters,
			Backend:            BackendCPU,
			BestScore:          iev.Best.ScalarScore,
			BaselineScore:      baselineScore,
			ParetoSize:         iev.FilledCells,
			BestMetrics:        copyMetrics(iev.Best.Metrics),
			ElapsedMS:          time.Since(t0).Milliseconds(),
			SurrogateEnabled:   true,
			SurrogateR2:        iev.SurrogateR2,
			ScreenedCandidates: meCfg.SurrogateBatchSize,
			ExactEvalsSaved:    saved,
			Message:            fmt.Sprintf("MAP-Elites %dx%d: %d cells filled", meCfg.GridRows, meCfg.GridCols, iev.FilledCells),
		}
		history = append(history, ev)
		if onProgress != nil {
			onProgress(ev)
		}
	}

	res, err := optim.RunHybridMAPElites[Candidate](ctx, prob.lo, prob.hi, prob.baseline, coreCfg, evalFn, ensembleSurrogate{ens: ens}, onIter)
	if err != nil {
		return nil, err
	}

	cells := make([]MAPElitesCell, 0, len(res.Archive.Cells))
	champions := make(map[string]Candidate, len(res.Archive.ArchetypeChampions))
	for _, cell := range res.Archive.Cells {
		cells = append(cells, MAPElitesCell{
			Row:              cell.Row,
			Col:              cell.Col,
			BehaviorX:        cell.BehaviorX,
			BehaviorY:        cell.BehaviorY,
			NormX:            cell.NormX,
			NormY:            cell.NormY,
			Archetype:        cell.Archetype,
			Candidate:        cell.Candidate.Payload,
			UncertaintySigma: cell.UncertaintySigma,
			VerifiedExact:    cell.VerifiedExact,
			GradRefined:      cell.GradRefined,
		})
	}
	for k, v := range res.Archive.ArchetypeChampions {
		champions[k] = v.Payload
	}

	pareto := make([]Candidate, 0, len(res.ParetoFront))
	for _, p := range res.ParetoFront {
		c := p.Payload
		c.Rank = p.Rank
		c.CrowdingDist = p.CrowdingDist
		pareto = append(pareto, c)
	}

	archive := &MAPElitesArchive{
		Rows:               res.Archive.Rows,
		Cols:               res.Archive.Cols,
		AxisXLabel:         res.Archive.AxisXLabel,
		AxisYLabel:         res.Archive.AxisYLabel,
		AxisXMin:           res.Archive.AxisXMin,
		AxisXMax:           res.Archive.AxisXMax,
		AxisYMin:           res.Archive.AxisYMin,
		AxisYMax:           res.Archive.AxisYMax,
		Cells:              cells,
		ArchetypeChampions: champions,
		CoveragePct:        res.Archive.CoveragePct,
		QDScore:            res.Archive.QDScore,
		SurrogateEvals:     res.SurrogateEvals,
		ExactEvals:         res.ExactEvals,
		GradRefinements:    res.GradRefinements,
		SurrogateR2:        res.SurrogateR2,
	}

	return &EvolutionResult{
		Part:             cfg.Part,
		BackendRequested: cfg.Backend,
		BackendUsed:      BackendCPU,
		RoutingReason:    "hybrid differentiable MAP-Elites + active-learning neural surrogate",
		GPUProbe:         gpuProbe,
		Baseline:         res.Baseline.Payload,
		Best:             res.Best.Payload,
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
		return ArchetypeUAV
	case highX && !highY:
		if row >= (rows*2)/3 {
			return ArchetypeGlider
		}
		return ArchetypeRegional
	case !highX && highY:
		return ArchetypeSoundingRocket
	default:
		return ArchetypeGeneralAviation
	}
}

func isFiniteF64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
