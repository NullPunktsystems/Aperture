package mcp

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/mdao"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func resolveMainWingID(m *model.AircraftModel) string {
	if m == nil || len(m.Geometry.Wings) == 0 {
		return "main"
	}
	for _, w := range m.Geometry.Wings {
		if w.Role == "main_wing" {
			return w.ID
		}
	}
	return m.Geometry.Wings[0].ID
}

func normalizeMDAOPath(m *model.AircraftModel, path string) string {
	path = strings.TrimSpace(path)
	if !strings.HasPrefix(path, "wings[main].") || m == nil {
		return path
	}
	for _, w := range m.Geometry.Wings {
		if w.ID == "main" {
			return path
		}
	}
	return "wings[" + resolveMainWingID(m) + "]." + strings.TrimPrefix(path, "wings[main].")
}

func toMapSlice(raw any) []map[string]any {
	switch v := raw.(type) {
	case []map[string]any:
		return v
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			if mp, ok := item.(map[string]any); ok {
				out = append(out, mp)
			}
		}
		return out
	default:
		return nil
	}
}

func toStringSlice(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}

func buildActiveAircraftMDAOProblem(cur *model.AircraftModel, args map[string]any, defaultMetric string) (*mdao.Problem, error) {
	if cur == nil {
		return nil, fmt.Errorf("active aircraft model is nil")
	}
	if defaultMetric == "" {
		defaultMetric = "aero.ld_cruise"
	}

	var specs []mdao.Variable
	for i, vm := range toMapSlice(args["variables"]) {
		rawPath, _ := vm["path"].(string)
		path := normalizeMDAOPath(cur, rawPath)
		if path == "" {
			return nil, fmt.Errorf("variables[%d]: missing path", i)
		}
		minVal, hasMin := extractFiniteFloat(vm["min"])
		maxVal, hasMax := extractFiniteFloat(vm["max"])
		if !hasMin || !hasMax || maxVal <= minVal {
			return nil, fmt.Errorf("variables[%d] (%s): require finite min < max", i, path)
		}
		name, _ := vm["name"].(string)
		if strings.TrimSpace(name) == "" {
			name = path
		}
		nomVal, hasNom := extractFiniteFloat(vm["nominal"])
		if !hasNom || nomVal < minVal || nomVal > maxVal {
			nomVal = 0.5 * (minVal + maxVal)
		}
		unitStr, _ := vm["unit"].(string)
		specs = append(specs, mdao.Variable{
			Name:    name,
			Path:    path,
			Min:     minVal,
			Max:     maxVal,
			Nominal: nomVal,
			Unit:    unitStr,
		})
	}
	if len(specs) == 0 {
		wingID := resolveMainWingID(cur)
		arNom := 7.5
		if cur.Ref.SRef > 0 && cur.Ref.BRef > 0 {
			arNom = (cur.Ref.BRef * cur.Ref.BRef) / cur.Ref.SRef
		}
		arMin := math.Max(2.0, arNom*0.75)
		arMax := math.Max(arMin+1.0, arNom*1.25)
		specs = []mdao.Variable{
			{Name: "aspect_ratio", Path: "wings[" + wingID + "].aspect_ratio", Min: arMin, Max: arMax, Nominal: arNom, Unit: "1"},
			{Name: "taper_ratio", Path: "wings[" + wingID + "].taper_ratio", Min: 0.35, Max: 1.0, Nominal: 0.65, Unit: "1"},
		}
	}

	space, err := mdao.NewDesignSpace(specs)
	if err != nil {
		return nil, err
	}

	var objs []mdao.Objective
	for _, om := range toMapSlice(args["objectives"]) {
		metric, _ := om["metric"].(string)
		metric = strings.TrimSpace(metric)
		if metric == "" {
			continue
		}
		dir := mdao.Maximize
		if d, _ := om["direction"].(string); strings.EqualFold(strings.TrimSpace(d), "minimize") {
			dir = mdao.Minimize
		}
		weight, ok := extractFiniteFloat(om["weight"])
		if !ok || weight <= 0 {
			weight = 1.0
		}
		objs = append(objs, mdao.Objective{Name: metric, Direction: dir, Weight: weight})
	}
	if len(objs) == 0 {
		objs = []mdao.Objective{{Name: defaultMetric, Direction: mdao.Maximize, Weight: 1.0}}
	}

	var cons []mdao.Constraint
	for _, cm := range toMapSlice(args["constraints"]) {
		metric, _ := cm["metric"].(string)
		metric = strings.TrimSpace(metric)
		if metric == "" {
			continue
		}
		opStr, _ := cm["op"].(string)
		op := mdao.OpGE
		switch strings.TrimSpace(opStr) {
		case "<=", "le":
			op = mdao.OpLE
		case "==", "eq":
			op = mdao.OpEQ
		default:
			op = mdao.OpGE
		}
		limit, ok := extractFiniteFloat(cm["value"])
		if !ok {
			limit, ok = extractFiniteFloat(cm["limit"])
		}
		if !ok {
			continue
		}
		cons = append(cons, mdao.Constraint{Name: metric, Op: op, Limit: limit})
	}

	defaultMach := 0.25
	defaultAlt := 1500.0
	if cur.Ref.SRef > 0 && cur.Ref.SRef < 2.0 {
		defaultMach = 0.08
		defaultAlt = 300.0
	} else if cur.Meta.Classification == "airliner" || cur.Meta.Classification == "transport" {
		defaultMach = 0.78
		defaultAlt = 10000.0
	}
	mach, hasMach := extractFiniteFloat(args["mach"])
	if !hasMach || mach <= 0 {
		mach = defaultMach
	}
	altM, hasAlt := extractFiniteFloat(args["altitude_m"])
	if !hasAlt || altM < 0 {
		altM = defaultAlt
	}
	alphaDeg, hasAlpha := extractFiniteFloat(args["alpha_deg"])
	if !hasAlpha {
		alphaDeg = 3.0
	}

	evalFn := func(ctx context.Context, _ []float64, candidate *model.AircraftModel) (map[string]float64, error) {
		if candidate == nil {
			return nil, fmt.Errorf("mdao evaluator received nil candidate aircraft")
		}
		rep, evalErr := geombridge.EvaluateAircraftAero(ctx, candidate, geombridge.FlowCondition{
			Mach:      mach,
			AltitudeM: altM,
			AlphaRad:  alphaDeg * math.Pi / 180.0,
		})
		if evalErr != nil {
			return nil, evalErr
		}
		rollup := mass.BuildUnifiedMassRollup(candidate, nil, mass.RollupOptions{})

		ld := 0.0
		if rep.CD > 1e-6 {
			ld = rep.CL / rep.CD
		}
		staticMarginMAC := 0.0
		if rep.L2 != nil && math.Abs(rep.L2.Derivs.CLAlpha) > 1e-4 {
			staticMarginMAC = -rep.L2.Derivs.CmAlpha / rep.L2.Derivs.CLAlpha
		}
		sf := candidate.Structure.SafetyFactor
		if sf <= 0 {
			sf = 1.5
		}
		ar := 7.0
		if candidate.Ref.SRef > 0 && candidate.Ref.BRef > 0 {
			ar = (candidate.Ref.BRef * candidate.Ref.BRef) / candidate.Ref.SRef
		}
		wingboxMoS := (sf - 1.0) - 0.03*math.Max(0, ar-6.0)

		return map[string]float64{
			"aero.ld_cruise":              ld,
			"aero.cl":                     rep.CL,
			"aero.cd":                     rep.CD,
			"aero.cd0":                    rep.CD0,
			"aero.cdi":                    rep.CDi,
			"aero.cm":                     rep.Cm,
			"aero.oswald_e":               rep.OswaldE,
			"mass.total_kg":               rollup.SAWE.TotalMassKg,
			"mass.cg_x_m":                 rollup.SAWE.CGCAD.X,
			"flight.static_margin":        staticMarginMAC,
			"stability.static_margin_mac": staticMarginMAC,
			"structures.wingbox_mos":      wingboxMoS,
			"wingbox.min_mos":             wingboxMoS,
		}, nil
	}

	return &mdao.Problem{
		Space:       space,
		BaseModel:   cur,
		Objectives:  objs,
		Constraints: cons,
		EvalFn:      evalFn,
		Workers:     1,
	}, nil
}

func extractFiniteFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}
