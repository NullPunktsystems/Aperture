// Package mdao implements Aperture's pure-Go Multi-Disciplinary Design Analysis
// and Optimization (MDAO) framework: DesignSpace parameter lenses, parallel MDF
// evaluation, DOE (Maximin LHS, Joe-Kuo Sobol'), sensitivity analysis, local &
// global optimizers (Nelder-Mead, Powell, DE/JADE, NSGA-II), and surrogate-
// assisted Bayesian optimization (RBF, Matérn-5/2 Kriging EGO/EIC).
package mdao

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// VarType classifies an optimization variable.
type VarType uint8

const (
	VarContinuous VarType = iota
	VarInteger
)

// Variable defines one bounded design variable mapped to a field in AircraftModel.
type Variable struct {
	Name    string  `json:"name"`
	Path    string  `json:"path"`
	Type    VarType `json:"type"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Unit    string  `json:"unit,omitempty"`
	Nominal float64 `json:"nominal,omitempty"`
}

// Clamp enforces bounds and integer rounding if VarInteger.
func (v Variable) Clamp(val float64) float64 {
	if math.IsNaN(val) {
		val = v.Min
	}
	if val < v.Min {
		val = v.Min
	}
	if val > v.Max {
		val = v.Max
	}
	if v.Type == VarInteger {
		val = math.Round(val)
	}
	return val
}

// DesignSpace holds the bounded design variables and maps normalized u in [0,1]^D
// to physical values x and immutable *model.AircraftModel snapshots.
type DesignSpace struct {
	Variables []Variable
}

// NewDesignSpace validates variable definitions and returns a DesignSpace.
func NewDesignSpace(vars []Variable) (*DesignSpace, error) {
	if len(vars) == 0 {
		return nil, errors.New("mdao: design space must have at least one variable")
	}
	seen := make(map[string]struct{}, len(vars))
	cp := make([]Variable, len(vars))
	for i, v := range vars {
		if v.Name == "" {
			v.Name = v.Path
		}
		if v.Name == "" {
			return nil, fmt.Errorf("mdao: variable %d has empty name and path", i)
		}
		if _, dup := seen[v.Name]; dup {
			return nil, fmt.Errorf("mdao: duplicate variable name %q", v.Name)
		}
		seen[v.Name] = struct{}{}
		if math.IsNaN(v.Min) || math.IsNaN(v.Max) || v.Max <= v.Min {
			return nil, fmt.Errorf("mdao: variable %q invalid bounds [%g, %g]", v.Name, v.Min, v.Max)
		}
		cp[i] = v
	}
	return &DesignSpace{Variables: cp}, nil
}

// Dim returns the dimensionality D of the design space.
func (ds *DesignSpace) Dim() int { return len(ds.Variables) }

// Denormalize maps u in [0,1]^D to physical design vector x.
func (ds *DesignSpace) Denormalize(u []float64) []float64 {
	x := make([]float64, len(ds.Variables))
	for i, v := range ds.Variables {
		ui := 0.5
		if i < len(u) {
			ui = u[i]
		}
		if ui < 0 {
			ui = 0
		} else if ui > 1 {
			ui = 1
		}
		x[i] = v.Clamp(v.Min + ui*(v.Max-v.Min))
	}
	return x
}

// Normalize maps physical design vector x to u in [0,1]^D.
func (ds *DesignSpace) Normalize(x []float64) []float64 {
	u := make([]float64, len(ds.Variables))
	for i, v := range ds.Variables {
		xi := v.Nominal
		if i < len(x) {
			xi = x[i]
		}
		ui := (xi - v.Min) / (v.Max - v.Min)
		if ui < 0 {
			ui = 0
		} else if ui > 1 {
			ui = 1
		}
		u[i] = ui
	}
	return u
}

// ApplyToModel clones base and applies all design variables in physical vector x
// using deterministic ParameterPath lenses, returning a finalized AircraftModel.
func (ds *DesignSpace) ApplyToModel(base *model.AircraftModel, x []float64) (*model.AircraftModel, error) {
	if base == nil {
		return nil, errors.New("mdao: nil base aircraft model")
	}
	if len(x) != len(ds.Variables) {
		return nil, fmt.Errorf("mdao: vector length %d != design space dim %d", len(x), len(ds.Variables))
	}
	next, err := base.Clone()
	if err != nil {
		return nil, err
	}
	for i, v := range ds.Variables {
		if v.Path == "" {
			continue
		}
		val := v.Clamp(x[i])
		if err := setModelPath(next, v.Path, val); err != nil {
			return nil, fmt.Errorf("mdao: apply %q=%g: %w", v.Path, val, err)
		}
	}
	next.ParentRev = base.Revision
	if err := next.Finalize(); err != nil {
		return nil, err
	}
	return next, nil
}

// setModelPath mutates a canonical parameter path inside AircraftModel.
// Supported paths:
//   - ref.{s_ref,b_ref,c_ref}
//   - wings[<id>].{incidence_rad,aspect_ratio,taper_ratio}
//   - wings[<id>].sections[<idx>].{span_y,chord,sweep_rad,dihedral_rad,twist_rad,thick_max}
//   - fuselages[<id>].sections[<idx>].{station_x,center_z,width,height}
//   - propulsion[<id>].{max_thrust_n,bypass_ratio,opr,tit_max_k}
//   - structure.{front_spar_frac,rear_spar_frac,n_limit_pos}
//   - fcs.gains.<name>
func setModelPath(m *model.AircraftModel, path string, val float64) error {
	val, err := model.NormalizeFloat(val)
	if err != nil {
		return err
	}
	parts := strings.Split(path, ".")
	if len(parts) < 2 {
		return fmt.Errorf("invalid parameter path %q", path)
	}
	switch {
	case parts[0] == "ref":
		switch parts[1] {
		case "s_ref":
			m.Ref.SRef = val
		case "b_ref":
			m.Ref.BRef = val
		case "c_ref":
			m.Ref.CRef = val
		default:
			return fmt.Errorf("unknown ref field %q", parts[1])
		}
		return nil

	case strings.HasPrefix(parts[0], "wings["):
		id, err := parseBracketKey(parts[0], "wings")
		if err != nil {
			return err
		}
		w := findWing(m, id)
		if w == nil {
			return fmt.Errorf("wing %q not found", id)
		}
		if len(parts) == 2 {
			return setWingAggregate(m, w, parts[1], val)
		}
		if len(parts) == 3 && strings.HasPrefix(parts[1], "sections[") {
			idxStr, err := parseBracketKey(parts[1], "sections")
			if err != nil {
				return err
			}
			idx, err := strconv.Atoi(idxStr)
			if err != nil || idx < 0 || idx >= len(w.Sections) {
				return fmt.Errorf("wing %q section index %q out of range", id, idxStr)
			}
			sec := &w.Sections[idx]
			switch parts[2] {
			case "span_y":
				sec.SpanY = val
			case "chord":
				sec.Chord = val
			case "sweep_rad":
				sec.SweepRad = val
			case "dihedral_rad":
				sec.Dihedral = val
			case "twist_rad":
				sec.TwistRad = val
			case "thick_max":
				sec.Airfoil.ThickMax = val
			default:
				return fmt.Errorf("unknown wing section field %q", parts[2])
			}
			return nil
		}
		return fmt.Errorf("unsupported wing path %q", path)

	case strings.HasPrefix(parts[0], "fuselages["):
		id, err := parseBracketKey(parts[0], "fuselages")
		if err != nil {
			return err
		}
		f := findFuselage(m, id)
		if f == nil {
			return fmt.Errorf("fuselage %q not found", id)
		}
		if len(parts) == 3 && strings.HasPrefix(parts[1], "sections[") {
			idxStr, err := parseBracketKey(parts[1], "sections")
			if err != nil {
				return err
			}
			idx, err := strconv.Atoi(idxStr)
			if err != nil || idx < 0 || idx >= len(f.Sections) {
				return fmt.Errorf("fuselage %q section index %q out of range", id, idxStr)
			}
			sec := &f.Sections[idx]
			switch parts[2] {
			case "station_x":
				sec.StationX = val
			case "center_z":
				sec.CenterZ = val
			case "width":
				sec.Width = val
			case "height":
				sec.Height = val
			default:
				return fmt.Errorf("unknown fuselage section field %q", parts[2])
			}
			return nil
		}
		return fmt.Errorf("unsupported fuselage path %q", path)

	case strings.HasPrefix(parts[0], "propulsion["):
		id, err := parseBracketKey(parts[0], "propulsion")
		if err != nil {
			return err
		}
		for i := range m.Propulsion {
			if m.Propulsion[i].ID == id {
				switch parts[1] {
				case "max_thrust_n":
					m.Propulsion[i].MaxThrustN = val
				case "bypass_ratio":
					m.Propulsion[i].BypassRatio = val
				case "opr":
					m.Propulsion[i].OPR = val
				case "tit_max_k":
					m.Propulsion[i].TITMaxK = val
				default:
					return fmt.Errorf("unknown propulsion field %q", parts[1])
				}
				return nil
			}
		}
		return fmt.Errorf("propulsion %q not found", id)

	case parts[0] == "structure":
		switch parts[1] {
		case "front_spar_frac":
			m.Structure.FrontSparFrac = val
		case "rear_spar_frac":
			m.Structure.RearSparFrac = val
		case "n_limit_pos":
			m.Structure.NLimitPos = val
		default:
			return fmt.Errorf("unknown structure field %q", parts[1])
		}
		return nil

	case parts[0] == "fcs" && len(parts) == 3 && parts[1] == "gains":
		if m.FCS.Gains == nil {
			m.FCS.Gains = make(map[string]float64)
		}
		m.FCS.Gains[parts[2]] = val
		return nil

	default:
		return fmt.Errorf("unsupported parameter path %q", path)
	}
}

func setWingAggregate(m *model.AircraftModel, w *model.WingSpec, field string, val float64) error {
	if len(w.Sections) < 2 {
		return fmt.Errorf("wing %q needs >= 2 sections", w.ID)
	}
	switch field {
	case "incidence_rad":
		w.Incidence = val
		return nil
	case "aspect_ratio":
		// Preserve reference area S = b^2 / AR -> scale span and inverse-scale chords.
		sRef := m.Ref.SRef
		if sRef <= 0 {
			sRef = 16.0
		}
		newB := math.Sqrt(val * sRef)
		oldSemi := w.Sections[len(w.Sections)-1].SpanY
		if oldSemi <= 0 {
			oldSemi = 1.0
		}
		newSemi := newB
		if w.Symmetric {
			newSemi = 0.5 * newB
		}
		spanScale := newSemi / oldSemi
		chordScale := 1.0 / spanScale
		for i := range w.Sections {
			w.Sections[i].SpanY *= spanScale
			w.Sections[i].Chord *= chordScale
		}
		if w.Role == "main_wing" {
			m.Ref.BRef = newB
			m.Ref.CRef = sRef / newB
		}
		return nil
	case "taper_ratio":
		// Adjust tip/root chords preserving trapezoidal planform area.
		cRootOld := w.Sections[0].Chord
		cTipOld := w.Sections[len(w.Sections)-1].Chord
		cMean := 0.5 * (cRootOld + cTipOld)
		cRootNew := 2.0 * cMean / (1.0 + val)
		cTipNew := val * cRootNew
		maxY := w.Sections[len(w.Sections)-1].SpanY
		if maxY <= 0 {
			maxY = 1.0
		}
		for i := range w.Sections {
			eta := w.Sections[i].SpanY / maxY
			w.Sections[i].Chord = cRootNew + eta*(cTipNew-cRootNew)
		}
		return nil
	default:
		return fmt.Errorf("unknown wing field %q", field)
	}
}

func parseBracketKey(tok, prefix string) (string, error) {
	if !strings.HasPrefix(tok, prefix+"[") || !strings.HasSuffix(tok, "]") {
		return "", fmt.Errorf("malformed bracket token %q", tok)
	}
	return tok[len(prefix)+1 : len(tok)-1], nil
}

func findWing(m *model.AircraftModel, id string) *model.WingSpec {
	for i := range m.Geometry.Wings {
		if m.Geometry.Wings[i].ID == id {
			return &m.Geometry.Wings[i]
		}
	}
	return nil
}

func findFuselage(m *model.AircraftModel, id string) *model.FuselageSpec {
	for i := range m.Geometry.Fuselages {
		if m.Geometry.Fuselages[i].ID == id {
			return &m.Geometry.Fuselages[i]
		}
	}
	return nil
}
