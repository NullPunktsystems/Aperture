package mdao

import (
	"context"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	coremdao "github.com/NullPunktsystems/Gongjang-core/pkg/mdao"
)

type (
	Direction        = coremdao.Direction
	Objective        = coremdao.Objective
	ConstraintOp     = coremdao.ConstraintOp
	Constraint       = coremdao.Constraint
	EvalResult       = coremdao.EvalResult
	OptResult        = coremdao.OptResult
	NelderMeadConfig = coremdao.NelderMeadConfig
	PowellConfig     = coremdao.PowellConfig
	DEConfig         = coremdao.DEConfig
	NSGA2Config      = coremdao.NSGA2Config
	EGOConfig        = coremdao.EGOConfig
	SensitivityEntry = coremdao.SensitivityEntry
	RBFKernel        = coremdao.RBFKernel
	RBFSurrogate     = coremdao.RBFSurrogate
	KrigingKernel    = coremdao.KrigingKernel
	KrigingSurrogate = coremdao.KrigingSurrogate
)

const (
	Minimize = coremdao.Minimize
	Maximize = coremdao.Maximize

	OpLE = coremdao.OpLE
	OpGE = coremdao.OpGE
	OpEQ = coremdao.OpEQ

	RBFCubic        = coremdao.RBFCubic
	RBFThinPlate    = coremdao.RBFThinPlate
	RBFMultiquadric = coremdao.RBFMultiquadric

	KernelMatern52 = coremdao.KernelMatern52
	KernelGaussian = coremdao.KernelGaussian
)

var (
	LatinHypercube = coremdao.LatinHypercube
	SobolSequence  = coremdao.SobolSequence
	FitRBF         = coremdao.FitRBF
	FitKriging     = coremdao.FitKriging
	KneePoint      = coremdao.KneePoint
)

// EvalFunc evaluates a physical design vector x (and optional mutated AircraftModel)
// and returns named scalar engineering metrics.
type EvalFunc func(ctx context.Context, x []float64, m *model.AircraftModel) (map[string]float64, error)

// Problem bundles the DesignSpace, objectives, constraints, and evaluator with
// thread-safe deterministic memoization and parallel batch execution, delegating
// core execution and optimization to Gongjang-core/pkg/mdao.
type Problem struct {
	Space       *DesignSpace
	BaseModel   *model.AircraftModel // Optional; if non-nil, lenses apply x to BaseModel
	Objectives  []Objective
	Constraints []Constraint
	EvalFn      EvalFunc
	Workers     int
	ProgressFn  func(model.ProgressEvent)

	mu   sync.Mutex
	core *coremdao.Problem
}

func (p *Problem) coreProblem() *coremdao.Problem {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.core != nil {
		return p.core
	}
	cp := &coremdao.Problem{
		Space:       p.Space.toCore(),
		Objectives:  p.Objectives,
		Constraints: p.Constraints,
		Workers:     p.Workers,
		EvalFn: func(ctx context.Context, x []float64) (map[string]float64, error) {
			var candidate *model.AircraftModel
			if p.BaseModel != nil && p.Space != nil {
				var err error
				candidate, err = p.Space.ApplyToModel(p.BaseModel, x)
				if err != nil {
					return nil, err
				}
			}
			return p.EvalFn(ctx, x, candidate)
		},
	}
	if p.ProgressFn != nil {
		cp.ProgressFn = func(ev coremdao.ProgressEvent) {
			p.ProgressFn(model.ProgressEvent{
				SolverID:     ev.SolverID,
				Stage:        ev.Stage,
				Completed:    ev.Completed,
				Total:        ev.Total,
				ResidualNorm: ev.ResidualNorm,
				Elapsed:      ev.Elapsed,
			})
		}
	}
	p.core = cp
	return cp
}

// Evaluate computes one candidate u in [0,1]^D with deterministic memoization.
func (p *Problem) Evaluate(ctx context.Context, u []float64) (EvalResult, error) {
	return p.coreProblem().Evaluate(ctx, u)
}

// EvaluateBatch evaluates a slice of candidates in parallel while preserving exact
// input ordering and deterministic caching.
func (p *Problem) EvaluateBatch(ctx context.Context, us [][]float64) ([]EvalResult, error) {
	return p.coreProblem().EvaluateBatch(ctx, us)
}

// EvalCount returns the number of uncached evaluations performed so far.
func (p *Problem) EvalCount() int {
	return p.coreProblem().EvalCount()
}

// OptimizeNelderMead runs Gao-Han (2012) dimension-adaptive Nelder-Mead simplex optimization.
func OptimizeNelderMead(ctx context.Context, p *Problem, u0 []float64, cfg NelderMeadConfig) (OptResult, error) {
	return coremdao.OptimizeNelderMead(ctx, p.coreProblem(), u0, cfg)
}

// OptimizePowell runs Powell's conjugate direction method with Brent 1D line search.
func OptimizePowell(ctx context.Context, p *Problem, u0 []float64, cfg PowellConfig) (OptResult, error) {
	return coremdao.OptimizePowell(ctx, p.coreProblem(), u0, cfg)
}

// OptimizeDE runs Differential Evolution (DE/rand/1/bin or JADE).
func OptimizeDE(ctx context.Context, p *Problem, cfg DEConfig) (OptResult, error) {
	return coremdao.OptimizeDE(ctx, p.coreProblem(), cfg)
}

// OptimizeNSGA2 runs NSGA-II multi-objective optimization.
func OptimizeNSGA2(ctx context.Context, p *Problem, cfg NSGA2Config) (OptResult, error) {
	return coremdao.OptimizeNSGA2(ctx, p.coreProblem(), cfg)
}

// OptimizeEGO runs Kriging-based Efficient Global Optimization with Constrained EI.
func OptimizeEGO(ctx context.Context, p *Problem, cfg EGOConfig) (OptResult, error) {
	return coremdao.OptimizeEGO(ctx, p.coreProblem(), cfg)
}

// LocalSensitivity computes central-difference partial derivatives and elasticities.
func LocalSensitivity(ctx context.Context, p *Problem, u0 []float64, metric string, stepRel float64) ([]SensitivityEntry, error) {
	return coremdao.LocalSensitivity(ctx, p.coreProblem(), u0, metric, stepRel)
}

// SobolSensitivity computes global variance-based Sobol' S1 and ST indices.
func SobolSensitivity(ctx context.Context, p *Problem, baseN int, metric string) ([]SensitivityEntry, error) {
	return coremdao.SobolSensitivity(ctx, p.coreProblem(), baseN, metric)
}
