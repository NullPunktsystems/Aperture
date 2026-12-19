package script

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// Options configures execution limits, timeout, assertion policy, and baseline
// hardware layout for deterministic batch macro execution.
type Options struct {
	MaxSteps           int                      `json:"max_steps,omitempty"`
	MaxSweepPoints     int                      `json:"max_sweep_points,omitempty"`
	MaxNestingDepth    int                      `json:"max_nesting_depth,omitempty"`
	Timeout            time.Duration            `json:"timeout,omitempty"`
	FailFastAssertions bool                     `json:"fail_fast_assertions,omitempty"`
	Hardware           *hardware.HardwareLayout `json:"-"`
}

// AssertionResult records one evaluated assert statement during script execution.
type AssertionResult struct {
	Line        int                `json:"line"`
	Expression  string             `json:"expression"`
	Actual      float64            `json:"actual"`
	Operator    string             `json:"operator"`
	Bound       float64            `json:"bound"`
	Passed      bool               `json:"passed"`
	SweepCoords map[string]float64 `json:"sweep_coords,omitempty"`
}

// SweepRow captures one deterministic row emitted by a record statement.
type SweepRow struct {
	Index            int                `json:"index"`
	Values           map[string]float64 `json:"values"`
	AssertionsPassed bool               `json:"assertions_passed"`
}

// ExecutionResult bundles all recorded sweep rows, assertion outcomes, execution
// step counts, and deterministic CSV/JSON serializers.
type ExecutionResult struct {
	Columns             []string             `json:"columns"`
	Rows                []SweepRow           `json:"rows"`
	Assertions          []AssertionResult    `json:"assertions"`
	AllAssertionsPassed bool                 `json:"all_assertions_passed"`
	StepsExecuted       int                  `json:"steps_executed"`
	SweepIterations     int                  `json:"sweep_iterations"`
	FinalAircraft       *model.AircraftModel `json:"-"`
}

// FormatCSV serializes the recorded sweep table into deterministic sorted CSV.
func (r *ExecutionResult) FormatCSV() (string, error) {
	if r == nil {
		return "", errors.New("script: nil ExecutionResult")
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := make([]string, 0, len(r.Columns)+2)
	header = append(header, "row_index")
	header = append(header, r.Columns...)
	header = append(header, "assertions_passed")
	if err := w.Write(header); err != nil {
		return "", err
	}
	for _, row := range r.Rows {
		rec := make([]string, 0, len(header))
		rec = append(rec, strconv.Itoa(row.Index))
		for _, col := range r.Columns {
			if v, ok := row.Values[col]; ok {
				rec = append(rec, formatDeterministicFloat(v))
			} else {
				rec = append(rec, "")
			}
		}
		if row.AssertionsPassed {
			rec = append(rec, "true")
		} else {
			rec = append(rec, "false")
		}
		if err := w.Write(rec); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

type jsonTablePayload struct {
	Schema              string            `json:"schema"`
	Columns             []string          `json:"columns"`
	Rows                []map[string]any  `json:"rows"`
	Assertions          []AssertionResult `json:"assertions"`
	AllAssertionsPassed bool              `json:"all_assertions_passed"`
	StepsExecuted       int               `json:"steps_executed"`
	SweepIterations     int               `json:"sweep_iterations"`
}

// FormatJSON serializes the recorded sweep table and assertions into deterministic JSON.
func (r *ExecutionResult) FormatJSON() ([]byte, error) {
	if r == nil {
		return nil, errors.New("script: nil ExecutionResult")
	}
	rowsOut := make([]map[string]any, len(r.Rows))
	for i, row := range r.Rows {
		m := make(map[string]any, len(r.Columns)+2)
		m["row_index"] = row.Index
		m["assertions_passed"] = row.AssertionsPassed
		for _, col := range r.Columns {
			if v, ok := row.Values[col]; ok {
				m[col] = normalizeZero(v)
			}
		}
		rowsOut[i] = m
	}
	payload := jsonTablePayload{
		Schema:              "aperture.script_sweep.v1",
		Columns:             r.Columns,
		Rows:                rowsOut,
		Assertions:          r.Assertions,
		AllAssertionsPassed: r.AllAssertionsPassed,
		StepsExecuted:       r.StepsExecuted,
		SweepIterations:     r.SweepIterations,
	}
	return json.MarshalIndent(payload, "", "  ")
}

func formatDeterministicFloat(v float64) string {
	v = normalizeZero(v)
	return strconv.FormatFloat(v, 'f', 6, 64)
}

func normalizeZero(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}

// Execute parses and executes a sandboxed batch macro script against a Copy-on-Write
// clone of baseline aircraft model m.
func Execute(ctx context.Context, src string, m *model.AircraftModel, opts Options) (*ExecutionResult, error) {
	prog, err := Parse(src)
	if err != nil {
		return nil, err
	}
	return ExecuteProgram(ctx, prog, m, opts)
}

// ExecuteProgram executes a pre-parsed Program against a Copy-on-Write clone of m.
func ExecuteProgram(ctx context.Context, prog *Program, m *model.AircraftModel, opts Options) (*ExecutionResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if prog == nil {
		return nil, errors.New("script: nil Program")
	}
	if m == nil {
		return nil, errors.New("script: nil AircraftModel")
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	maxSteps := opts.MaxSteps
	if maxSteps <= 0 {
		maxSteps = MaxDefaultSteps
	}
	maxSweepPts := opts.MaxSweepPoints
	if maxSweepPts <= 0 {
		maxSweepPts = MaxDefaultSweepPoints
	}
	maxDepth := opts.MaxNestingDepth
	if maxDepth <= 0 {
		maxDepth = MaxDefaultNestingDepth
	}

	ac, err := m.Clone()
	if err != nil {
		return nil, err
	}

	vm := &engineState{
		ctx:            ctx,
		ac:             ac,
		hw:             opts.Hardware,
		maxSteps:       maxSteps,
		maxSweepPoints: maxSweepPts,
		maxDepth:       maxDepth,
		failFast:       opts.FailFastAssertions,
		vars:           make(map[string]float64),
		metrics:        make(map[string]float64),
		sweepVars:      make(map[string]float64),
		colSet:         make(map[string]bool),
		allAssertPass:  true,
		rowAssertPass:  true,
	}

	if err := vm.execBlock(prog.Stmts, 0); err != nil {
		return nil, err
	}

	cols := make([]string, 0, len(vm.colSet))
	for k := range vm.colSet {
		cols = append(cols, k)
	}
	sort.Strings(cols)

	return &ExecutionResult{
		Columns:             cols,
		Rows:                vm.rows,
		Assertions:          vm.assertions,
		AllAssertionsPassed: vm.allAssertPass,
		StepsExecuted:       vm.steps,
		SweepIterations:     vm.sweepIters,
		FinalAircraft:       vm.ac,
	}, nil
}

type engineState struct {
	ctx            context.Context
	ac             *model.AircraftModel
	hw             *hardware.HardwareLayout
	maxSteps       int
	maxSweepPoints int
	maxDepth       int
	failFast       bool

	steps         int
	sweepIters    int
	vars          map[string]float64
	metrics       map[string]float64
	sweepVars     map[string]float64
	colSet        map[string]bool
	rows          []SweepRow
	assertions    []AssertionResult
	allAssertPass bool
	rowAssertPass bool
}

func (vm *engineState) consumeStep(line int) error {
	if err := vm.ctx.Err(); err != nil {
		return err
	}
	vm.steps++
	if vm.steps > vm.maxSteps {
		return fmt.Errorf("line %d: %w (%d > %d)", line, ErrStepBudgetExceeded, vm.steps, vm.maxSteps)
	}
	return nil
}

func (vm *engineState) execBlock(stmts []stmt, depth int) error {
	if depth > vm.maxDepth {
		return ErrNestingDepth
	}
	for _, st := range stmts {
		if err := vm.consumeStep(st.StmtLine()); err != nil {
			return err
		}
		switch s := st.(type) {
		case *setStmt:
			v, err := vm.evalExpr(s.Val, s.Line)
			if err != nil {
				return err
			}
			if err := vm.applyParam(s.Param, v, s.Line); err != nil {
				return err
			}
			vm.colSet[s.Param] = true

		case *sweepStmt:
			if err := vm.execSweep(s, depth); err != nil {
				return err
			}

		case *runStmt:
			if err := vm.execRun(s); err != nil {
				return err
			}

		case *assertStmt:
			if err := vm.execAssert(s); err != nil {
				return err
			}

		case *recordStmt:
			if err := vm.execRecord(s); err != nil {
				return err
			}
		}
	}
	return nil
}

func (vm *engineState) execSweep(s *sweepStmt, depth int) error {
	startV, err := vm.evalExpr(s.Start, s.Line)
	if err != nil {
		return err
	}
	endV, err := vm.evalExpr(s.End, s.Line)
	if err != nil {
		return err
	}
	stepV, err := vm.evalExpr(s.Step, s.Line)
	if err != nil {
		return err
	}
	if stepV == 0 {
		return fmt.Errorf("script line %d: sweep step cannot be zero", s.Line)
	}
	if (endV > startV && stepV < 0) || (endV < startV && stepV > 0) {
		return fmt.Errorf("script line %d: sweep step %g has opposite sign to range [%g, %g]", s.Line, stepV, startV, endV)
	}

	rawCount := (endV-startV)/stepV + 1.0
	if math.IsNaN(rawCount) || math.IsInf(rawCount, 0) || rawCount > float64(vm.maxSweepPoints)+2 {
		return fmt.Errorf("line %d: %w", s.Line, ErrSweepBudgetExceeded)
	}
	nPts := int(math.Floor(rawCount + 1e-9))
	if nPts < 1 {
		nPts = 1
	}

	savedAC, err := vm.ac.Clone()
	if err != nil {
		return err
	}
	prevVar, hadVar := vm.vars[s.Param]
	prevSweep, hadSweep := vm.sweepVars[s.Param]
	vm.colSet[s.Param] = true

	defer func() {
		vm.ac = savedAC
		if hadVar {
			vm.vars[s.Param] = prevVar
		} else {
			delete(vm.vars, s.Param)
		}
		if hadSweep {
			vm.sweepVars[s.Param] = prevSweep
		} else {
			delete(vm.sweepVars, s.Param)
		}
	}()

	tol := 1e-9 * math.Abs(stepV)
	for k := 0; k < nPts; k++ {
		if err := vm.ctx.Err(); err != nil {
			return err
		}
		val := startV + float64(k)*stepV
		if (stepV > 0 && val > endV+tol) || (stepV < 0 && val < endV-tol) {
			break
		}
		if (stepV > 0 && val > endV) || (stepV < 0 && val < endV) {
			val = endV
		}

		vm.sweepIters++
		if vm.sweepIters > vm.maxSweepPoints {
			return fmt.Errorf("line %d: %w (%d > %d)", s.Line, ErrSweepBudgetExceeded, vm.sweepIters, vm.maxSweepPoints)
		}

		iterAC, err := savedAC.Clone()
		if err != nil {
			return err
		}
		vm.ac = iterAC
		if err := vm.applyParam(s.Param, val, s.Line); err != nil {
			return err
		}
		vm.sweepVars[s.Param] = val
		vm.rowAssertPass = true

		if err := vm.execBlock(s.Body, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (vm *engineState) execRun(s *runStmt) error {
	args := make(map[string]float64, len(s.Args))
	for _, a := range s.Args {
		v, err := vm.evalExpr(a.Val, s.Line)
		if err != nil {
			return err
		}
		args[a.Name] = v
	}

	switch s.Solver {
	case "aero":
		mach, ok := args["mach"]
		if !ok {
			mach = 0.50
		}
		if mach <= 0 || mach > 25 {
			return fmt.Errorf("script line %d: aero mach must be in (0, 25], got %g", s.Line, mach)
		}
		var alphaRad float64
		if ar, hasRad := args["alpha_rad"]; hasRad {
			alphaRad = ar
		} else if ad, hasDeg := args["alpha_deg"]; hasDeg {
			alphaRad = ad * math.Pi / 180.0
		} else if a, hasA := args["alpha"]; hasA {
			alphaRad = a * math.Pi / 180.0
		}
		altM := args["alt"]
		if v, ok := args["alt_m"]; ok {
			altM = v
		}
		betaDeg := args["beta"]
		if v, ok := args["beta_deg"]; ok {
			betaDeg = v
		}

		rep, err := geombridge.EvaluateAircraftAero(vm.ctx, vm.ac, geombridge.FlowCondition{
			Mach:      mach,
			AltitudeM: altM,
			AlphaRad:  alphaRad,
			BetaRad:   betaDeg * math.Pi / 180.0,
		})
		if err != nil {
			return fmt.Errorf("script line %d: run aero: %w", s.Line, err)
		}
		ld := 0.0
		if rep.CD > 1e-9 {
			ld = rep.CL / rep.CD
		}
		rollup := mass.BuildUnifiedMassRollup(vm.ac, vm.hw, mass.RollupOptions{
			OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
		})
		xCG := vm.ac.Ref.MRCCAD.X
		if rollup.HasMass && rollup.SAWE.TotalMassKg > 0 {
			xCG = rollup.SAWE.CGCAD.X
		}
		cRef := vm.ac.Ref.CRef
		if cRef <= 0 {
			cRef = 1.0
		}
		smFrac := 0.0
		if rep.L2 != nil && math.Abs(rep.L2.Derivs.CLAlpha) > 1e-4 {
			xNP := vm.ac.Ref.MRCCAD.X + (-rep.L2.Derivs.CmAlpha/rep.L2.Derivs.CLAlpha)*cRef
			smFrac = (xNP - xCG) / cRef
		}

		vm.setMetric("aero.mach", mach)
		vm.setMetric("aero.alpha_deg", alphaRad*180.0/math.Pi)
		vm.setMetric("aero.alt_m", altM)
		vm.setMetric("aero.cl", rep.CL)
		vm.setMetric("aero.cd", rep.CD)
		vm.setMetric("aero.cd0", rep.CD0)
		vm.setMetric("aero.cdi", rep.CDi)
		vm.setMetric("aero.cm", rep.Cm)
		vm.setMetric("aero.ld", ld)
		vm.setMetric("aero.sm_frac", smFrac)
		vm.setMetric("aero.sm_pct", smFrac*100.0)
		return nil

	case "mass":
		fuelFrac := -1.0
		if v, ok := args["fuel_frac"]; ok {
			fuelFrac = v
		}
		rollup := mass.BuildUnifiedMassRollup(vm.ac, vm.hw, mass.RollupOptions{
			OML:          mass.OMLMassOptions{IncludeDefaultAutoShell: true},
			FuelFraction: fuelFrac,
		})
		vm.setMetric("mass.total_kg", rollup.SAWE.TotalMassKg)
		vm.setMetric("mass.dry_kg", rollup.SAWE.DryMassKg)
		vm.setMetric("mass.fuel_kg", rollup.SAWE.FuelMassKg)
		vm.setMetric("mass.payload_kg", rollup.SAWE.PayloadKg)
		vm.setMetric("mass.x_cg_m", rollup.SAWE.CGCAD.X)
		vm.setMetric("mass.y_cg_m", rollup.SAWE.CGCAD.Y)
		vm.setMetric("mass.z_cg_m", rollup.SAWE.CGCAD.Z)
		vm.setMetric("mass.cg_pct_mac", rollup.SAWE.CGPctMAC)
		return nil

	case "trim":
		altM := args["alt"]
		if v, ok := args["alt_m"]; ok {
			altM = v
		}
		eas, hasEAS := args["eas"]
		tas, hasTAS := args["tas"]
		isa := atmo.DefaultISA()
		st0 := isa.Sample(0)
		stH := isa.Sample(altM)
		if stH.Rho <= 1e-9 || stH.SpeedOfSound <= 1.0 {
			return fmt.Errorf("script line %d: invalid atmospheric state at alt=%g m", s.Line, altM)
		}
		if hasEAS {
			if eas <= 1.0 {
				return fmt.Errorf("script line %d: trim eas must be > 1.0 m/s, got %g", s.Line, eas)
			}
			tas = eas * math.Sqrt(st0.Rho/stH.Rho)
		} else if hasTAS {
			if tas <= 1.0 {
				return fmt.Errorf("script line %d: trim tas must be > 1.0 m/s, got %g", s.Line, tas)
			}
			eas = tas * math.Sqrt(stH.Rho/st0.Rho)
		} else {
			return fmt.Errorf("script line %d: run trim requires eas=... or tas=...", s.Line)
		}

		if err := vm.solveLongitudinalTrim(altM, eas, tas, stH); err != nil {
			return fmt.Errorf("script line %d: run trim: %w", s.Line, err)
		}
		return nil

	default:
		return fmt.Errorf("script line %d: unsupported solver %q (expected aero, mass, or trim)", s.Line, s.Solver)
	}
}

func (vm *engineState) solveLongitudinalTrim(altM, eas, tas float64, stH atmo.AtmoState) error {
	mach := tas / stH.SpeedOfSound
	qDyn := 0.5 * stH.Rho * tas * tas

	rollup := mass.BuildUnifiedMassRollup(vm.ac, vm.hw, mass.RollupOptions{
		OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
	})
	massKg := rollup.SAWE.TotalMassKg
	if massKg <= 0 {
		massKg = 10.0
	}

	wings, fuses, err := geombridge.BuildEvaluatedGeometry(vm.ac)
	if err != nil {
		return err
	}
	l0Cfg := geombridge.BuildL0Config(vm.ac, wings, fuses)
	sRef := l0Cfg.SRef
	if sRef <= 1e-6 {
		return errors.New("trim requires positive reference wing area")
	}
	clReq := (massKg * 9.80665) / (qDyn * sRef)
	l0Res := l0.Compute(l0Cfg, mach, stH)

	// Center VLM moment reference on actual CG so Cm = 0 is true CG pitch equilibrium.
	acTrim, err := vm.ac.Clone()
	if err != nil {
		return err
	}
	if rollup.HasMass && rollup.SAWE.TotalMassKg > 0 {
		acTrim.Ref.MRCCAD = rollup.SAWE.CGCAD
	}

	gmVLM := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      4,
		NSpanPerSeg: 8,
		CosineChord: true,
		Controls:    geombridge.EffectiveControls(acTrim),
	})
	aeroVLM := geombridge.ConvertVLMMesh(acTrim, gmVLM)
	vlmMach := math.Min(0.82, math.Max(0.02, mach))

	// Solve baseline at alpha=0 and alpha=4 deg to find CL_alpha and CL_0, then call SolveStaticTrimWithMesh.
	sol0, err := l2.Solve(vm.ctx, aeroVLM, l2.Config{Mach: vlmMach, Alpha: 0, ComputeDerivs: true})
	if err != nil {
		return err
	}
	clAlpha := sol0.Derivs.CLAlpha
	if math.Abs(clAlpha) < 0.2 {
		clAlpha = 4.0
	}
	alphaEst := (clReq - sol0.CL) / clAlpha
	alphaEst = math.Max(-15.0*math.Pi/180.0, math.Min(22.0*math.Pi/180.0, alphaEst))

	var trimRes *geombridge.StaticTrimResult
	for iter := 0; iter < 3; iter++ {
		tr, err := geombridge.SolveStaticTrimWithMesh(vm.ctx, aeroVLM, l0Res.CD0Total, geombridge.FlowCondition{
			Mach:      mach,
			AltitudeM: altM,
			AlphaRad:  alphaEst,
		})
		if err != nil {
			return err
		}
		trimRes = tr
		clErr := clReq - tr.CLTrim
		if math.Abs(clErr) < 1e-3 {
			break
		}
		alphaEst = math.Max(-15.0*math.Pi/180.0, math.Min(22.0*math.Pi/180.0, alphaEst+clErr/clAlpha))
	}

	ld := 0.0
	if trimRes.CDTrim > 1e-9 {
		ld = trimRes.CLTrim / trimRes.CDTrim
	}
	convVal := 0.0
	if trimRes.Converged && math.Abs(trimRes.CLTrim-clReq) < 0.05 {
		convVal = 1.0
	}

	vm.setMetric("trim.alt_m", altM)
	vm.setMetric("trim.eas_mps", eas)
	vm.setMetric("trim.tas_mps", tas)
	vm.setMetric("trim.mach", mach)
	vm.setMetric("trim.cl_req", clReq)
	vm.setMetric("trim.alpha_deg", trimRes.AlphaDeg)
	vm.setMetric("trim.defl_deg", trimRes.ControlDeflDeg)
	vm.setMetric("trim.cl", trimRes.CLTrim)
	vm.setMetric("trim.cd", trimRes.CDTrim)
	vm.setMetric("trim.ld", ld)
	vm.setMetric("trim.cm_residual", trimRes.CmResidual)
	vm.setMetric("trim.converged", convVal)
	return nil
}

func (vm *engineState) setMetric(name string, v float64) {
	vm.metrics[name] = v
	vm.colSet[name] = true
}

func (vm *engineState) execAssert(s *assertStmt) error {
	leftV, err := vm.evalExpr(s.Left, s.Line)
	if err != nil {
		return err
	}
	rightV, err := vm.evalExpr(s.Right, s.Line)
	if err != nil {
		return err
	}
	passed := false
	switch s.Op {
	case "<":
		passed = leftV < rightV
	case "<=":
		passed = leftV <= rightV
	case ">":
		passed = leftV > rightV
	case ">=":
		passed = leftV >= rightV
	case "==":
		passed = math.Abs(leftV-rightV) <= 1e-9
	case "!=":
		passed = math.Abs(leftV-rightV) > 1e-9
	}

	coords := make(map[string]float64, len(vm.sweepVars))
	for k, v := range vm.sweepVars {
		coords[k] = v
	}
	vm.assertions = append(vm.assertions, AssertionResult{
		Line:        s.Line,
		Expression:  s.Raw,
		Actual:      leftV,
		Operator:    s.Op,
		Bound:       rightV,
		Passed:      passed,
		SweepCoords: coords,
	})
	if !passed {
		vm.allAssertPass = false
		vm.rowAssertPass = false
		if vm.failFast {
			return fmt.Errorf("line %d: %w: %s (actual=%g, bound=%g)", s.Line, ErrAssertionFailed, s.Raw, leftV, rightV)
		}
	}
	return nil
}

func (vm *engineState) execRecord(s *recordStmt) error {
	if len(vm.rows)+1 > vm.maxSweepPoints {
		return fmt.Errorf("line %d: %w", s.Line, ErrSweepBudgetExceeded)
	}
	vals := make(map[string]float64, len(vm.vars)+len(vm.metrics)+len(vm.sweepVars))
	for k, v := range vm.vars {
		vals[k] = v
	}
	for k, v := range vm.sweepVars {
		vals[k] = v
	}
	for k, v := range vm.metrics {
		vals[k] = v
	}
	vm.rows = append(vm.rows, SweepRow{
		Index:            len(vm.rows),
		Values:           vals,
		AssertionsPassed: vm.rowAssertPass,
	})
	return nil
}
