package evo

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// VariableConstraint controls per-gene lock state and optional [Min, Max] bounds
// for constraint-aware optimization in Optimize Studio (#132).
type VariableConstraint struct {
	Name   string  `json:"name"`
	Locked bool    `json:"locked"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	HasMin bool    `json:"has_min,omitempty"`
	HasMax bool    `json:"has_max,omitempty"`
	Unit   string  `json:"unit,omitempty"`
}

// VariableNamesForPart returns canonical human-readable variable names and units for part.
func VariableNamesForPart(part PartKind) []VariableConstraint {
	switch part {
	case PartAirfoilCST:
		return []VariableConstraint{
			{Name: "Upper CST 0", Unit: ""},
			{Name: "Upper CST 1", Unit: ""},
			{Name: "Upper CST 2", Unit: ""},
			{Name: "Upper CST 3", Unit: ""},
			{Name: "Lower CST 0", Unit: ""},
			{Name: "Lower CST 1", Unit: ""},
			{Name: "Lower CST 2", Unit: ""},
			{Name: "Lower CST 3", Unit: ""},
		}
	case PartWingPlanform:
		return []VariableConstraint{
			{Name: "Half-Span", Unit: "m"},
			{Name: "Sweep", Unit: "rad"},
			{Name: "Taper Ratio", Unit: ""},
			{Name: "Tip Twist", Unit: "rad"},
			{Name: "Dihedral", Unit: "rad"},
		}
	case PartFullAircraft:
		return []VariableConstraint{
			{Name: "Wing Sweep", Unit: "deg"},
			{Name: "Half-Span", Unit: "m"},
			{Name: "Taper Ratio", Unit: ""},
			{Name: "Thickness t/c", Unit: ""},
			{Name: "Tail Area Frac", Unit: ""},
			{Name: "Tail Arm Frac", Unit: ""},
			{Name: "Tail Cant", Unit: "deg"},
			{Name: "Fuselage Fineness", Unit: ""},
			{Name: "Engine OPR", Unit: ""},
			{Name: "Engine BPR", Unit: ""},
			{Name: "CG Frac MAC", Unit: ""},
		}
	default:
		return nil
	}
}

// DefaultVariableConstraints returns the problem variable descriptors populated with
// their default [Min, Max] bounds derived from baseModel and cfg.
func DefaultVariableConstraints(baseModel *model.AircraftModel, cfg EvolutionConfig) ([]VariableConstraint, error) {
	if baseModel == nil {
		return nil, fmt.Errorf("evo: nil base AircraftModel")
	}
	cfgNorm := cfg.Normalized()
	cfgNorm.VariableConstraints = nil
	prob, err := buildProblemSpec(baseModel, cfgNorm)
	if err != nil {
		return nil, err
	}
	meta := VariableNamesForPart(cfgNorm.Part)
	out := make([]VariableConstraint, len(prob.lo))
	for i := range prob.lo {
		name := fmt.Sprintf("Var %d", i)
		unitStr := ""
		if i < len(meta) {
			name = meta[i].Name
			unitStr = meta[i].Unit
		}
		out[i] = VariableConstraint{
			Name:   name,
			Unit:   unitStr,
			Min:    prob.lo[i],
			Max:    prob.hi[i],
			HasMin: true,
			HasMax: true,
		}
	}
	return out, nil
}

// applyVariableConstraints enforces per-variable locks and custom [Min, Max] bounds
// directly on prob.lo, prob.hi, and prob.baseline so both NSGA-II and MAP-Elites
// respect them identically.
func applyVariableConstraints(prob *problemSpec, constraints []VariableConstraint) {
	if prob == nil || len(constraints) == 0 {
		return
	}
	n := len(prob.lo)
	for i := 0; i < n && i < len(constraints); i++ {
		vc := constraints[i]
		if vc.Locked {
			val := prob.baseline[i]
			prob.lo[i] = val
			prob.hi[i] = val
			continue
		}
		lo := prob.lo[i]
		hi := prob.hi[i]
		if vc.HasMin && isFiniteF64(vc.Min) {
			lo = vc.Min
		}
		if vc.HasMax && isFiniteF64(vc.Max) {
			hi = vc.Max
		}
		if lo > hi {
			lo, hi = hi, lo
		}
		prob.lo[i] = lo
		prob.hi[i] = hi
		if prob.baseline[i] < lo {
			prob.baseline[i] = lo
		} else if prob.baseline[i] > hi {
			prob.baseline[i] = hi
		}
	}
}

// findTargetWingIndex resolves cfg.TargetWingID first, falling back to role matching.
func findTargetWingIndex(m *model.AircraftModel, targetWingID string, roles ...string) int {
	if m == nil {
		return -1
	}
	id := strings.TrimSpace(targetWingID)
	if id != "" {
		for i, w := range m.Geometry.Wings {
			if w.ID == id {
				return i
			}
		}
	}
	return findWingByRoles(m, roles...)
}

// shouldPreserveSubsonicAirfoil reports whether FullAircraft mutation should keep
// the existing subsonic airfoil family instead of switching to a supersonic biconvex section.
func shouldPreserveSubsonicAirfoil(existing model.AirfoilSpec, cfg EvolutionConfig) bool {
	if cfg.PreserveSubsonicAirfoil {
		return true
	}
	if cfg.FlightMach > 0 && cfg.FlightMach < 0.85 {
		t := strings.ToLower(strings.TrimSpace(existing.Type))
		if t == "" || t == "naca4" || t == "naca5" || t == "naca6" || t == "cst" || t == "selig" || t == "sc2" {
			return true
		}
	}
	return false
}

// updatePreservedAirfoilThickness updates thickness-to-chord on an existing subsonic
// airfoil spec without replacing its airfoil family.
func updatePreservedAirfoilThickness(spec model.AirfoilSpec, tc float64) model.AirfoilSpec {
	if !isFiniteF64(tc) || tc <= 0.02 {
		return spec
	}
	out := spec
	out.ThickMax = tc
	t := strings.ToLower(strings.TrimSpace(out.Type))
	if (t == "" || t == "naca4") && len(strings.TrimSpace(out.Code)) == 4 {
		code := strings.TrimSpace(out.Code)
		tcPct := int(math.Round(clamp(tc*100.0, 4.0, 24.0)))
		out.Code = fmt.Sprintf("%s%02d", code[:2], tcPct)
	}
	return out
}

// estimateAircraftMassKg returns total positive mass from MassItems or an SRef-scaled fallback.
func estimateAircraftMassKg(m *model.AircraftModel) float64 {
	if m != nil && len(m.MassItems) > 0 {
		var sum float64
		for _, item := range m.MassItems {
			if isFiniteF64(item.MassKg) && item.MassKg > 0 {
				sum += item.MassKg
			}
		}
		if sum > 0.5 {
			return sum
		}
	}
	sRef := 16.0
	if m != nil && isFiniteF64(m.Ref.SRef) && m.Ref.SRef > 0.1 {
		sRef = m.Ref.SRef
	}
	return 65.0 * sRef
}

// estimateStallSpeedMS computes sea-level stall speed [m/s] from aircraft mass, SRef, and airfoil t/c.
func estimateStallSpeedMS(m *model.AircraftModel, sRef, tc float64) float64 {
	if !isFiniteF64(sRef) || sRef <= 1e-4 {
		return 0
	}
	massKg := estimateAircraftMassKg(m)
	clMax := 1.45
	if tc < 0.07 {
		clMax = 1.15
	}
	const rho0 = 1.225
	const g0 = 9.80665
	v2 := (2.0 * massKg * g0) / (rho0 * sRef * clMax)
	if !isFiniteF64(v2) || v2 <= 0 {
		return 0
	}
	return math.Sqrt(v2)
}

// estimateWingVolumeM3 estimates usable internal wingbox volume [m^3] from SRef, CRef, and t/c.
func estimateWingVolumeM3(sRef, cRef, tc float64) float64 {
	if !isFiniteF64(sRef) || !isFiniteF64(cRef) || !isFiniteF64(tc) || sRef <= 0 || cRef <= 0 || tc <= 0 {
		return 0
	}
	return 0.52 * sRef * cRef * tc
}

// ApplyCandidateWithConfig returns an atomic, reversible model.Command that applies
// an evolved Candidate using cfg (TargetWingID and subsonic airfoil preservation).
func ApplyCandidateWithConfig(m *model.AircraftModel, cand Candidate, cfg EvolutionConfig) model.Command {
	if m == nil {
		return ApplyCandidateToModel(nil, cand)
	}
	origSnapshot, _ := m.Clone()
	return &model.FuncCommand{
		CmdID: fmt.Sprintf("evo:apply:%s:%s", cand.Part, cand.ID),
		Desc:  fmt.Sprintf("Apply evolved %s candidate %s (score=%.4f)", cand.Part, cand.ID, cand.ScalarScore),
		Paths: changedPathsForPart(cand.Part),
		DoFn: func(target *model.AircraftModel) error {
			return mutateModelForCandidateWithConfig(target, cand, cfg)
		},
		UndoFn: func(target *model.AircraftModel) error {
			if origSnapshot == nil {
				return fmt.Errorf("evo: missing undo snapshot")
			}
			restored, err := origSnapshot.Clone()
			if err != nil {
				return err
			}
			*target = *restored
			return nil
		},
	}
}
