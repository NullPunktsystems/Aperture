package livebackend

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/equations"
	"github.com/NullPunktsystems/Aperture/pkg/script"
)

func (lb *LiveBackend) equationGraph() *equations.Graph {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	if lb.eqGraph == nil {
		lb.eqGraph = equations.NewGraph()
	}
	return lb.eqGraph
}

func (lb *LiveBackend) handleTradeStudyRun(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	xParam := evo.TradeAxisParam(strArg(args, "axis_x_param", string(evo.TradeParamSpan)))
	xDefMin, xDefMax := evo.DefaultTradeAxisBounds(m, "", xParam)
	xMin := floatArg(args, "axis_x_min", xDefMin)
	xMax := floatArg(args, "axis_x_max", xDefMax)
	xSteps := intArg(args, "axis_x_steps", 3)
	if xSteps < 2 || xSteps > 15 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "axis_x_steps must be in [2, 15]"}
	}

	cfg := evo.TradeStudyConfig{
		AxisX: evo.TradeAxisSpec{
			Param: xParam,
			Min:   xMin,
			Max:   xMax,
			Steps: xSteps,
		},
		TargetWingID:       strArg(args, "target_wing_id", ""),
		FlightMach:         floatArg(args, "flight_mach", 0.20),
		AltitudeM:          floatArg(args, "altitude_m", 1500.0),
		AlphaDeg:           floatArg(args, "alpha_deg", 4.0),
		MaxStallSpeedMS:    floatArg(args, "max_stall_speed_ms", 0),
		MinStaticMarginPct: floatArg(args, "min_static_margin_pct", 0),
	}

	yParamStr := strings.TrimSpace(strArg(args, "axis_y_param", ""))
	if yParamStr != "" {
		yParam := evo.TradeAxisParam(yParamStr)
		yDefMin, yDefMax := evo.DefaultTradeAxisBounds(m, "", yParam)
		ySteps := intArg(args, "axis_y_steps", xSteps)
		if ySteps < 2 || ySteps > 15 {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "axis_y_steps must be in [2, 15]"}
		}
		cfg.AxisY = &evo.TradeAxisSpec{
			Param: yParam,
			Min:   floatArg(args, "axis_y_min", yDefMin),
			Max:   floatArg(args, "axis_y_max", yDefMax),
			Steps: ySteps,
		}
	}

	res, err := evo.RunTradeStudy(ctx, m, cfg)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"is_2d":                res.Is2D,
		"rows":                 res.Rows,
		"cols":                 res.Cols,
		"x_values":             res.XValues,
		"y_values":             res.YValues,
		"points":               res.Points,
		"best_ld_idx":          res.BestLDIdx,
		"min_stall_idx":        res.MinStallIdx,
		"sensitivity_ld_per_x": res.SensitivityLDPerX,
		"sensitivity_ld_per_y": res.SensitivityLDPerY,
		"elapsed_ms":           res.ElapsedMS,
	}
	if strings.EqualFold(strArg(args, "format", "json"), "csv") {
		csvBytes, cerr := evo.FormatTradeStudyCSV(res)
		if cerr != nil {
			return nil, cerr
		}
		out["csv"] = string(csvBytes)
	}
	return out, nil
}

func (lb *LiveBackend) handleEquationsList(_ context.Context, m *model.AircraftModel, _ map[string]any) (any, error) {
	g := lb.equationGraph()
	vals, evalErr := g.Evaluate()
	topo, _ := g.TopologicalOrder()
	bindings := g.Bindings()
	res := map[string]any{
		"values":          vals,
		"topo_order":      topo,
		"bindings":        bindings,
		"default_targets": equations.DefaultBindingTargets(m),
	}
	if evalErr != nil {
		res["eval_error"] = evalErr.Error()
	}
	return res, nil
}

func (lb *LiveBackend) handleEquationsSet(_ context.Context, _ *model.AircraftModel, args map[string]any) (any, error) {
	g := lb.equationGraph()
	name := strings.TrimSpace(strArg(args, "name", ""))
	if name == "" {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "equations_set: name is required"}
	}
	exprStr := strings.TrimSpace(strArg(args, "expr", ""))
	hasVal := false
	var numVal float64
	if raw, ok := args["value"]; ok && raw != nil {
		switch v := raw.(type) {
		case float64:
			numVal = v
			hasVal = true
		case int:
			numVal = float64(v)
			hasVal = true
		}
	}
	if exprStr != "" {
		if err := g.SetEquation(name, exprStr); err != nil {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
		}
	} else if hasVal {
		if err := g.SetVariable(name, numVal); err != nil {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
		}
	} else {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "equations_set: either value or expr is required"}
	}

	if target := strings.TrimSpace(strArg(args, "bind_target", "")); target != "" {
		if err := g.Bind(name, target); err != nil {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
		}
	}

	vals, evalErr := g.Evaluate()
	topo, _ := g.TopologicalOrder()
	out := map[string]any{
		"name":       name,
		"values":     vals,
		"topo_order": topo,
		"bindings":   g.Bindings(),
	}
	if evalErr != nil {
		out["eval_error"] = evalErr.Error()
	}
	return out, nil
}

func (lb *LiveBackend) handleEquationsEval(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	g := lb.equationGraph()
	if boolArg(args, "seed_from_model", false) && m != nil {
		if err := g.SeedFromModel(m); err != nil {
			return nil, err
		}
	}
	vals, err := g.Evaluate()
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	topo, _ := g.TopologicalOrder()
	applied := false
	rev := m.Revision
	if boolArg(args, "apply", false) && len(g.Bindings()) > 0 {
		next, aerr := g.ApplyToModel(m)
		if aerr != nil {
			return nil, aerr
		}
		prevSnap, cerr := m.Clone()
		if cerr != nil {
			return nil, cerr
		}
		nextSnap, cerr := next.Clone()
		if cerr != nil {
			return nil, cerr
		}
		cmd := &model.FuncCommand{
			CmdID: "mcp.equations_eval",
			Desc:  "Apply parametric equations",
			Paths: []string{"geometry", "ref"},
			DoFn: func(dst *model.AircraftModel) error {
				cp, err := nextSnap.Clone()
				if err != nil {
					return err
				}
				*dst = *cp
				return nil
			},
			UndoFn: func(dst *model.AircraftModel) error {
				cp, err := prevSnap.Clone()
				if err != nil {
					return err
				}
				*dst = *cp
				return nil
			},
		}
		committed, _, cerr := lb.CommitCommand(ctx, cmd, "equations_eval apply")
		if cerr != nil {
			return nil, cerr
		}
		lb.recordRevisionModel(committed)
		applied = true
		rev = committed.Revision
	}
	return map[string]any{
		"values":      vals,
		"topo_order":  topo,
		"bindings":    g.Bindings(),
		"applied":     applied,
		"revision_id": string(rev),
	}, nil
}

func (lb *LiveBackend) handleScriptExecute(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src := strings.TrimSpace(strArg(args, "source", ""))
	if src == "" {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "script_execute: source is required"}
	}
	res, err := script.Execute(ctx, src, m, script.Options{})
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"columns":               res.Columns,
		"rows":                  res.Rows,
		"assertions":            res.Assertions,
		"all_assertions_passed": res.AllAssertionsPassed,
		"steps_executed":        res.StepsExecuted,
		"sweep_iterations":      res.SweepIterations,
	}
	if strings.EqualFold(strArg(args, "format", "json"), "csv") {
		if csvData, cerr := res.FormatCSV(); cerr == nil {
			out["csv"] = csvData
		}
	}
	return out, nil
}

func (lb *LiveBackend) handleMonteCarloRun(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nSamples := intArg(args, "num_samples", 32)
	if nSamples < 4 || nSamples > 512 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "montecarlo_run: num_samples must be in [4, 512]"}
	}
	seed := uint64(intArg(args, "seed", 42))
	if seed == 0 {
		seed = 42
	}
	cruiseAlt := floatArg(args, "cruise_alt_m", 300.0)
	cruiseTAS := floatArg(args, "cruise_tas_ms", 35.0)
	flightTime := floatArg(args, "flight_time_s", 60.0)

	lb.mu.RLock()
	activeHW := lb.activeHardware
	if activeHW != nil {
		activeHW = activeHW.Clone()
	}
	lb.mu.RUnlock()

	evalFn, err := montecarlo.NewAircraftDispersionEvaluator(ctx, m, montecarlo.AircraftEvalConfig{
		CruiseAltM:  cruiseAlt,
		CruiseTAS:   cruiseTAS,
		FlightTimeS: flightTime,
		Hardware:    activeHW,
	})
	if err != nil {
		return nil, err
	}
	rep, err := montecarlo.Run(ctx, montecarlo.Config{
		Seed:       seed,
		NumSamples: nSamples,
		Workers:    4,
		Distributions: []montecarlo.ParamDist{
			{Name: "mass_scale", Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 1.0, Sigma: 0.03},
			{Name: "cg_shift_m", Kind: montecarlo.DistUniform, Min: -0.015, Max: 0.015},
			{Name: "headwind_mps", Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 2.0},
		},
	}, evalFn)
	if err != nil {
		return nil, err
	}
	return rep, nil
}

func (lb *LiveBackend) handleReportExport(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		return nil, err
	}
	format := strings.ToLower(strings.TrimSpace(strArg(args, "format", "markdown")))
	if format != "markdown" && format != "json" && format != "csv" {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("report_export: unsupported format %q (expected markdown|json|csv)", format)}
	}
	mach := floatArg(args, "mach", 0.20)
	altM := floatArg(args, "altitude_m", 1500.0)
	alphaDeg := floatArg(args, "alpha_deg", 4.0)

	evalWings, evalFuses, _ := geombridge.BuildEvaluatedGeometry(m)
	st := atmo.DefaultISA().Sample(altM)
	l0Cfg := geombridge.BuildL0Config(m, evalWings, evalFuses)
	l0Res := l0.Compute(l0Cfg, mach, st)

	cl, cdi, cm := 0.0, 0.0, 0.0
	if len(evalWings) > 0 {
		gmVLM := mesh.BuildVLMMesh(evalWings, mesh.VLMConfig{NChord: 2, NSpanPerSeg: 5, CosineChord: true})
		aeroVLM := geombridge.ConvertVLMMesh(m, gmVLM)
		if sol, err := l2.Solve(ctx, aeroVLM, l2.Config{Mach: math.Min(0.80, mach), Alpha: alphaDeg * math.Pi / 180.0}); err == nil && sol != nil {
			cl, cdi, cm = sol.CL, math.Max(0, sol.CDiTrefftz), sol.Cm
		}
	}
	cdTot := math.Max(0.008, l0Res.CD0Total+cdi)
	ld := cl / cdTot

	summary := map[string]any{
		"aircraft_name": m.Meta.Name,
		"revision_id":   string(m.Revision),
		"s_ref_m2":      m.Ref.SRef,
		"b_ref_m":       m.Ref.BRef,
		"c_ref_m":       m.Ref.CRef,
		"mach":          mach,
		"altitude_m":    altM,
		"alpha_deg":     alphaDeg,
		"cl":            cl,
		"cd0":           l0Res.CD0Total,
		"cdi":           cdi,
		"cd_total":      cdTot,
		"l_over_d":      ld,
		"cm":            cm,
		"wings_count":   len(m.Geometry.Wings),
		"fuse_count":    len(m.Geometry.Fuselages),
	}

	var content string
	switch format {
	case "json":
		raw, err := json.MarshalIndent(summary, "", "  ")
		if err != nil {
			return nil, err
		}
		content = string(raw)
	case "csv":
		keys := make([]string, 0, len(summary))
		for k := range summary {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteString("metric,value\n")
		for _, k := range keys {
			b.WriteString(fmt.Sprintf("%s,%v\n", k, summary[k]))
		}
		content = b.String()
	default:
		content = fmt.Sprintf("# Aperture Engineering Report: %s\n\n"+
			"- Revision: `%s`\n"+
			"- Reference Geometry: S_ref = %.3f m^2, b_ref = %.3f m, c_ref = %.3f m\n"+
			"- Flight Condition: Mach %.3f, Altitude %.1f m, Alpha %.2f deg\n"+
			"- Aerodynamics: CL = %.4f, CD0 = %.5f, CDi = %.5f, CD_total = %.5f, L/D = %.2f, Cm = %+.4f\n",
			m.Meta.Name, m.Revision, m.Ref.SRef, m.Ref.BRef, m.Ref.CRef,
			mach, altM, alphaDeg, cl, l0Res.CD0Total, cdi, cdTot, ld, cm)
	}

	outPath := strings.TrimSpace(strArg(args, "output_path", ""))
	if outPath != "" {
		safeOut, err := resolveSafeExportPath(outPath)
		if err != nil {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "report_export: " + err.Error()}
		}
		if err := os.MkdirAll(filepath.Dir(safeOut), 0o750); err != nil {
			return nil, err
		}
		if err := os.WriteFile(safeOut, []byte(content), 0o600); err != nil {
			return nil, err
		}
		outPath = safeOut
	}

	return map[string]any{
		"format":      format,
		"output_path": outPath,
		"bytes":       len(content),
		"summary":     summary,
		"content":     content,
	}, nil
}
