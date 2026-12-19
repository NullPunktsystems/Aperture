package script

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/equations"
)

func (vm *engineState) evalExpr(e expr, line int) (float64, error) {
	switch n := e.(type) {
	case *numExpr:
		if math.IsNaN(n.Val) || math.IsInf(n.Val, 0) {
			return 0, fmt.Errorf("script line %d: non-finite literal", line)
		}
		return n.Val, nil

	case *identExpr:
		v, ok := vm.lookupValue(n.Name)
		if !ok {
			return 0, fmt.Errorf("script line %d: unknown parameter or metric %q", line, n.Name)
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, fmt.Errorf("script line %d: non-finite value for %q", line, n.Name)
		}
		return v, nil

	case *unaryExpr:
		sub, err := vm.evalExpr(n.Sub, line)
		if err != nil {
			return 0, err
		}
		if n.Op == "-" {
			return -sub, nil
		}
		return sub, nil

	case *binaryExpr:
		l, err := vm.evalExpr(n.Left, line)
		if err != nil {
			return 0, err
		}
		r, err := vm.evalExpr(n.Right, line)
		if err != nil {
			return 0, err
		}
		var out float64
		switch n.Op {
		case "+":
			out = l + r
		case "-":
			out = l - r
		case "*":
			out = l * r
		case "/":
			if math.Abs(r) < 1e-15 {
				return 0, fmt.Errorf("script line %d: division by zero", line)
			}
			out = l / r
		}
		if math.IsNaN(out) || math.IsInf(out, 0) {
			return 0, fmt.Errorf("script line %d: arithmetic overflow or NaN", line)
		}
		return out, nil

	case *callExpr:
		vals := make([]float64, len(n.Args))
		for i, a := range n.Args {
			v, err := vm.evalExpr(a, line)
			if err != nil {
				return 0, err
			}
			vals[i] = v
		}
		return evalBuiltinFunc(n.Fn, vals, line)

	default:
		return 0, fmt.Errorf("script line %d: unsupported expression", line)
	}
}

func evalBuiltinFunc(fn string, args []float64, line int) (float64, error) {
	req1 := func() error {
		if len(args) != 1 {
			return fmt.Errorf("script line %d: %s() expects 1 argument, got %d", line, fn, len(args))
		}
		return nil
	}
	req2 := func() error {
		if len(args) != 2 {
			return fmt.Errorf("script line %d: %s() expects 2 arguments, got %d", line, fn, len(args))
		}
		return nil
	}
	var out float64
	switch fn {
	case "sin":
		if err := req1(); err != nil {
			return 0, err
		}
		out = math.Sin(args[0])
	case "cos":
		if err := req1(); err != nil {
			return 0, err
		}
		out = math.Cos(args[0])
	case "tan":
		if err := req1(); err != nil {
			return 0, err
		}
		out = math.Tan(args[0])
	case "sqrt":
		if err := req1(); err != nil {
			return 0, err
		}
		if args[0] < 0 {
			return 0, fmt.Errorf("script line %d: sqrt of negative value %g", line, args[0])
		}
		out = math.Sqrt(args[0])
	case "abs":
		if err := req1(); err != nil {
			return 0, err
		}
		out = math.Abs(args[0])
	case "deg2rad":
		if err := req1(); err != nil {
			return 0, err
		}
		out = args[0] * math.Pi / 180.0
	case "rad2deg":
		if err := req1(); err != nil {
			return 0, err
		}
		out = args[0] * 180.0 / math.Pi
	case "min":
		if err := req2(); err != nil {
			return 0, err
		}
		out = math.Min(args[0], args[1])
	case "max":
		if err := req2(); err != nil {
			return 0, err
		}
		out = math.Max(args[0], args[1])
	default:
		return 0, fmt.Errorf("script line %d: unknown function %q", line, fn)
	}
	if math.IsNaN(out) || math.IsInf(out, 0) {
		return 0, fmt.Errorf("script line %d: non-finite result from %s()", line, fn)
	}
	return out, nil
}

func (vm *engineState) lookupValue(name string) (float64, bool) {
	if v, ok := vm.sweepVars[name]; ok {
		return v, true
	}
	if v, ok := vm.metrics[name]; ok {
		return v, true
	}
	if v, ok := vm.vars[name]; ok {
		return v, true
	}
	return readModelParam(vm.ac, name)
}

func (vm *engineState) applyParam(name string, val float64, line int) error {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return fmt.Errorf("script line %d: non-finite value for %q", line, name)
	}
	if strings.HasPrefix(name, "aero.") || strings.HasPrefix(name, "trim.") {
		return fmt.Errorf("script line %d: cannot directly assign read-only solver output %q", line, name)
	}
	handled, err := writeModelParam(vm.ac, name, val)
	if err != nil {
		return fmt.Errorf("script line %d: set %s: %w", line, name, err)
	}
	vm.vars[name] = val
	_ = handled
	return nil
}

func resolveWingIndex(ac *model.AircraftModel, key string) int {
	if idx, err := strconv.Atoi(key); err == nil {
		if idx >= 0 && idx < len(ac.Geometry.Wings) {
			return idx
		}
		return -1
	}
	for i, w := range ac.Geometry.Wings {
		if w.ID == key || w.Role == key {
			return i
		}
	}
	return -1
}

func readModelParam(ac *model.AircraftModel, name string) (float64, bool) {
	switch name {
	case "ref.s_ref":
		return ac.Ref.SRef, true
	case "ref.b_ref":
		return ac.Ref.BRef, true
	case "ref.c_ref":
		return ac.Ref.CRef, true
	case "ref.mrc_x":
		return ac.Ref.MRCCAD.X, true
	case "ref.mrc_y":
		return ac.Ref.MRCCAD.Y, true
	case "ref.mrc_z":
		return ac.Ref.MRCCAD.Z, true
	case "structure.n_limit_pos":
		return ac.Structure.NLimitPos, true
	case "structure.safety_factor":
		return ac.Structure.SafetyFactor, true
	}
	parts := strings.Split(name, ".")
	if len(parts) >= 2 && parts[0] == "wing" {
		if len(parts) == 2 && len(ac.Geometry.Wings) > 0 {
			return readWingField(&ac.Geometry.Wings[0], parts[1])
		}
		idx := resolveWingIndex(ac, parts[1])
		if idx >= 0 {
			if len(parts) == 3 {
				return readWingField(&ac.Geometry.Wings[idx], parts[2])
			}
			if len(parts) == 5 && parts[2] == "section" {
				sIdx, err := strconv.Atoi(parts[3])
				if err == nil && sIdx >= 0 && sIdx < len(ac.Geometry.Wings[idx].Sections) {
					return readWingSectionField(&ac.Geometry.Wings[idx].Sections[sIdx], parts[4])
				}
			}
		}
	}
	if len(parts) == 3 && parts[0] == "mass" {
		for _, mi := range ac.MassItems {
			if mi.ID == parts[1] {
				switch parts[2] {
				case "mass_kg":
					return mi.MassKg, true
				case "cg_x":
					return mi.CGCAD.X, true
				}
			}
		}
	}
	if len(parts) >= 2 {
		switch parts[0] {
		case "wings", "fuselages", "mass_items", "propulsion", "fcs", "ref", "structure":
			if v, err := equations.ResolveTarget(ac, name); err == nil {
				return v, true
			}
		}
	}
	return 0, false
}

func readWingField(w *model.WingSpec, field string) (float64, bool) {
	switch field {
	case "incidence_deg":
		return w.Incidence * 180.0 / math.Pi, true
	case "incidence_rad":
		return w.Incidence, true
	case "skin_thickness_mm":
		return w.EffectiveSkinThicknessMM(), true
	case "origin_x":
		return w.OriginCAD.X, true
	case "semi_span_m":
		if len(w.Sections) > 0 {
			return w.Sections[len(w.Sections)-1].SpanY, true
		}
	case "sweep_deg":
		if len(w.Sections) > 1 {
			return w.Sections[1].SweepRad * 180.0 / math.Pi, true
		}
	case "root_chord":
		if len(w.Sections) > 0 {
			return w.Sections[0].Chord, true
		}
	case "tip_chord":
		if len(w.Sections) > 0 {
			return w.Sections[len(w.Sections)-1].Chord, true
		}
	}
	return 0, false
}

func readWingSectionField(sec *model.WingSection, field string) (float64, bool) {
	switch field {
	case "span_y":
		return sec.SpanY, true
	case "chord":
		return sec.Chord, true
	case "sweep_deg":
		return sec.SweepRad * 180.0 / math.Pi, true
	case "sweep_rad":
		return sec.SweepRad, true
	case "dihedral_deg":
		return sec.Dihedral * 180.0 / math.Pi, true
	case "twist_deg":
		return sec.TwistRad * 180.0 / math.Pi, true
	case "thick_max":
		return sec.Airfoil.ThickMax, true
	}
	return 0, false
}

func writeModelParam(ac *model.AircraftModel, name string, val float64) (bool, error) {
	switch name {
	case "ref.s_ref":
		if val <= 0 {
			return true, errors.New("ref.s_ref must be > 0")
		}
		ac.Ref.SRef = val
		return true, nil
	case "ref.b_ref":
		if val <= 0 {
			return true, errors.New("ref.b_ref must be > 0")
		}
		ac.Ref.BRef = val
		return true, nil
	case "ref.c_ref":
		if val <= 0 {
			return true, errors.New("ref.c_ref must be > 0")
		}
		ac.Ref.CRef = val
		return true, nil
	case "ref.mrc_x":
		ac.Ref.MRCCAD.X = val
		return true, nil
	case "ref.mrc_y":
		ac.Ref.MRCCAD.Y = val
		return true, nil
	case "ref.mrc_z":
		ac.Ref.MRCCAD.Z = val
		return true, nil
	case "structure.n_limit_pos":
		if val <= 0 {
			return true, errors.New("structure.n_limit_pos must be > 0")
		}
		ac.Structure.NLimitPos = val
		return true, nil
	case "structure.safety_factor":
		if val <= 0 {
			return true, errors.New("structure.safety_factor must be > 0")
		}
		ac.Structure.SafetyFactor = val
		return true, nil
	}

	parts := strings.Split(name, ".")
	if len(parts) >= 3 {
		switch parts[0] {
		case "wings", "fuselages", "mass_items", "propulsion", "fcs":
			if err := equations.ApplyTarget(ac, name, val); err != nil {
				return true, err
			}
			return true, nil
		}
	}
	if len(parts) >= 2 && parts[0] == "wing" {
		if len(parts) == 2 && len(ac.Geometry.Wings) > 0 {
			return writeWingField(ac, &ac.Geometry.Wings[0], parts[1], val)
		}
		idx := resolveWingIndex(ac, parts[1])
		if idx >= 0 {
			if len(parts) == 3 {
				return writeWingField(ac, &ac.Geometry.Wings[idx], parts[2], val)
			}
			if len(parts) == 5 && parts[2] == "section" {
				sIdx, err := strconv.Atoi(parts[3])
				if err != nil || sIdx < 0 || sIdx >= len(ac.Geometry.Wings[idx].Sections) {
					return true, fmt.Errorf("wing section index %q out of range", parts[3])
				}
				return writeWingSectionField(&ac.Geometry.Wings[idx].Sections[sIdx], parts[4], val)
			}
		}
	}

	if len(parts) == 3 && parts[0] == "mass" {
		for i := range ac.MassItems {
			idxMatch, err := strconv.Atoi(parts[1])
			if ac.MassItems[i].ID == parts[1] || (err == nil && idxMatch == i) {
				switch parts[2] {
				case "mass_kg":
					if val < 0 {
						return true, errors.New("mass_kg must be >= 0")
					}
					ac.MassItems[i].MassKg = val
					return true, nil
				case "fuel_mass_kg":
					if val < 0 {
						return true, errors.New("fuel_mass_kg must be >= 0")
					}
					ac.MassItems[i].FuelMassKg = val
					return true, nil
				case "cg_x":
					ac.MassItems[i].CGCAD.X = val
					return true, nil
				case "cg_y":
					ac.MassItems[i].CGCAD.Y = val
					return true, nil
				case "cg_z":
					ac.MassItems[i].CGCAD.Z = val
					return true, nil
				}
			}
		}
	}

	if len(parts) == 3 && parts[0] == "prop" {
		for i := range ac.Propulsion {
			idxMatch, err := strconv.Atoi(parts[1])
			if ac.Propulsion[i].ID == parts[1] || (err == nil && idxMatch == i) {
				switch parts[2] {
				case "max_thrust_n":
					if val < 0 {
						return true, errors.New("max_thrust_n must be >= 0")
					}
					ac.Propulsion[i].MaxThrustN = val
					return true, nil
				case "power_w":
					if val < 0 {
						return true, errors.New("power_w must be >= 0")
					}
					ac.Propulsion[i].PowerW = val
					return true, nil
				case "isp_s":
					if val < 0 {
						return true, errors.New("isp_s must be >= 0")
					}
					ac.Propulsion[i].IspS = val
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func writeWingField(ac *model.AircraftModel, w *model.WingSpec, field string, val float64) (bool, error) {
	switch field {
	case "incidence_deg":
		w.Incidence = val * math.Pi / 180.0
		return true, nil
	case "incidence_rad":
		w.Incidence = val
		return true, nil
	case "skin_thickness_mm":
		if val < 0 {
			return true, errors.New("skin_thickness_mm must be >= 0")
		}
		w.SetSkinThicknessMM(val)
		return true, nil
	case "origin_x":
		w.OriginCAD.X = val
		return true, nil
	case "origin_y":
		w.OriginCAD.Y = val
		return true, nil
	case "origin_z":
		w.OriginCAD.Z = val
		return true, nil
	case "semi_span_m":
		if val <= 0 || len(w.Sections) < 2 {
			return true, errors.New("semi_span_m must be > 0 on multi-section wing")
		}
		oldTip := w.Sections[len(w.Sections)-1].SpanY
		if oldTip > 1e-6 {
			scale := val / oldTip
			for i := 1; i < len(w.Sections); i++ {
				w.Sections[i].SpanY *= scale
			}
			if w.Role == "main_wing" || w.Role == "wing" {
				if w.Symmetric {
					ac.Ref.BRef = 2.0 * val
				} else {
					ac.Ref.BRef = val
				}
				ac.Ref.SRef *= scale
			}
		} else {
			w.Sections[len(w.Sections)-1].SpanY = val
		}
		return true, nil
	case "sweep_deg":
		for i := 1; i < len(w.Sections); i++ {
			w.Sections[i].SweepRad = val * math.Pi / 180.0
		}
		return true, nil
	case "twist_deg":
		if len(w.Sections) > 1 {
			w.Sections[len(w.Sections)-1].TwistRad = val * math.Pi / 180.0
		}
		return true, nil
	case "root_chord":
		if val <= 0 || len(w.Sections) == 0 {
			return true, errors.New("root_chord must be > 0")
		}
		w.Sections[0].Chord = val
		return true, nil
	case "tip_chord":
		if val <= 0 || len(w.Sections) == 0 {
			return true, errors.New("tip_chord must be > 0")
		}
		w.Sections[len(w.Sections)-1].Chord = val
		return true, nil
	}
	return false, nil
}

func writeWingSectionField(sec *model.WingSection, field string, val float64) (bool, error) {
	switch field {
	case "span_y":
		if val < 0 {
			return true, errors.New("span_y must be >= 0")
		}
		sec.SpanY = val
		return true, nil
	case "chord":
		if val <= 0 {
			return true, errors.New("chord must be > 0")
		}
		sec.Chord = val
		return true, nil
	case "sweep_deg":
		sec.SweepRad = val * math.Pi / 180.0
		return true, nil
	case "sweep_rad":
		sec.SweepRad = val
		return true, nil
	case "dihedral_deg":
		sec.Dihedral = val * math.Pi / 180.0
		return true, nil
	case "twist_deg":
		sec.TwistRad = val * math.Pi / 180.0
		return true, nil
	case "thick_max":
		if val <= 0 || val >= 1.0 {
			return true, errors.New("thick_max must be in (0, 1)")
		}
		sec.Airfoil.ThickMax = val
		return true, nil
	}
	return false, nil
}
