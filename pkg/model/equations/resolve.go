package equations

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// ApplyTarget applies a single canonical parameter path mutation to m.
func ApplyTarget(m *model.AircraftModel, targetPath string, val float64) error {
	if m == nil {
		return fmt.Errorf("%w: nil AircraftModel", ErrInvalidBinding)
	}
	return applySingleBinding(m, strings.TrimSpace(targetPath), val)
}

// ResolveTarget reads the current scalar value of targetPath from m using the
// unified Aperture parameter path schema (wings.<id|alias>.<field>,
// fuselages.<id|alias>.<field>, ref.*, structure.*, mass_items.*, propulsion.*, fcs.gains.*).
func ResolveTarget(m *model.AircraftModel, targetPath string) (float64, error) {
	if m == nil {
		return 0, fmt.Errorf("%w: nil AircraftModel", ErrInvalidBinding)
	}
	t := strings.TrimSpace(targetPath)
	switch t {
	case "ref.s_ref":
		return m.Ref.SRef, nil
	case "ref.b_ref":
		return m.Ref.BRef, nil
	case "ref.c_ref":
		return m.Ref.CRef, nil
	case "ref.mrc_cad.x", "ref.mrc_x":
		return m.Ref.MRCCAD.X, nil
	case "ref.mrc_cad.y", "ref.mrc_y":
		return m.Ref.MRCCAD.Y, nil
	case "ref.mrc_cad.z", "ref.mrc_z":
		return m.Ref.MRCCAD.Z, nil
	case "structure.n_limit_pos":
		return m.Structure.NLimitPos, nil
	case "structure.n_limit_neg":
		return m.Structure.NLimitNeg, nil
	case "structure.safety_factor":
		return m.Structure.SafetyFactor, nil
	case "structure.front_spar_frac":
		return m.Structure.FrontSparFrac, nil
	case "structure.rear_spar_frac":
		return m.Structure.RearSparFrac, nil
	}
	parts := strings.Split(t, ".")
	if len(parts) < 3 {
		return 0, fmt.Errorf("%w: unsupported target %q", ErrInvalidBinding, targetPath)
	}
	switch parts[0] {
	case "fcs":
		if len(parts) == 3 && parts[1] == "gains" && m.FCS.Gains != nil {
			if v, ok := m.FCS.Gains[parts[2]]; ok {
				return v, nil
			}
		}
	case "wings":
		w, err := lookupWing(m.Geometry.Wings, parts[1])
		if err != nil {
			return 0, err
		}
		return resolveWingField(w, parts[2:], targetPath)
	case "fuselages":
		f, err := lookupFuselage(m.Geometry.Fuselages, parts[1])
		if err != nil {
			return 0, err
		}
		return resolveFuselageField(f, parts[2:], targetPath)
	case "mass_items":
		mi, err := lookupMassItem(m.MassItems, parts[1])
		if err != nil {
			return 0, err
		}
		return resolveMassField(mi, parts[2:], targetPath)
	case "propulsion":
		pr, err := lookupPropulsion(m.Propulsion, parts[1])
		if err != nil {
			return 0, err
		}
		return resolvePropulsionField(pr, parts[2:], targetPath)
	}
	return 0, fmt.Errorf("%w: unsupported target %q", ErrInvalidBinding, targetPath)
}

// DefaultBindingTargets returns 4 dynamic canonical binding target paths derived
// from the active aircraft's actual wing and fuselage IDs.
func DefaultBindingTargets(m *model.AircraftModel) [4]struct{ Label, Target string } {
	wingID := "main"
	fuseID := "main"
	if m != nil {
		if w, err := lookupWing(m.Geometry.Wings, "main"); err == nil && w.ID != "" {
			wingID = w.ID
		}
		if f, err := lookupFuselage(m.Geometry.Fuselages, "main"); err == nil && f.ID != "" {
			fuseID = f.ID
		}
	}
	return [4]struct{ Label, Target string }{
		{Label: "Wing Span", Target: "wings." + wingID + ".span_m"},
		{Label: "Wing Area", Target: "wings." + wingID + ".area_m2"},
		{Label: "Fuselage Length", Target: "fuselages." + fuseID + ".length_m"},
		{Label: "Safety Factor", Target: "structure.safety_factor"},
	}
}

func scaleFuselageLength(f *model.FuselageSpec, targetLenM float64, full string) error {
	if targetLenM <= 0 || len(f.Sections) < 2 {
		return fmt.Errorf("%w: invalid fuselage length %g for %q", ErrInvalidBinding, targetLenM, full)
	}
	x0 := f.Sections[0].StationX
	x1 := f.Sections[len(f.Sections)-1].StationX
	curLen := math.Abs(x1 - x0)
	if curLen <= 1e-9 {
		return fmt.Errorf("%w: degenerate baseline fuselage length for %q", ErrInvalidBinding, full)
	}
	scale := targetLenM / curLen
	for i := range f.Sections {
		f.Sections[i].StationX = x0 + (f.Sections[i].StationX-x0)*scale
	}
	return nil
}

func resolveWingField(w *model.WingSpec, rest []string, full string) (float64, error) {
	if len(rest) == 1 {
		switch rest[0] {
		case "incidence_rad":
			return w.Incidence, nil
		case "incidence_deg":
			return w.Incidence * (180.0 / math.Pi), nil
		case "skin_thickness_mm":
			return w.EffectiveSkinThicknessMM(), nil
		case "span", "span_m":
			if len(w.Sections) < 2 {
				return 0, fmt.Errorf("%w: wing has <2 sections in %q", ErrInvalidBinding, full)
			}
			semi := w.Sections[len(w.Sections)-1].SpanY - w.Sections[0].SpanY
			if w.Symmetric {
				return 2.0 * semi, nil
			}
			return semi, nil
		case "area", "area_m2":
			if len(w.Sections) < 2 {
				return 0, fmt.Errorf("%w: wing has <2 sections in %q", ErrInvalidBinding, full)
			}
			var halfArea float64
			for i := 0; i < len(w.Sections)-1; i++ {
				dy := math.Abs(w.Sections[i+1].SpanY - w.Sections[i].SpanY)
				halfArea += 0.5 * (w.Sections[i].Chord + w.Sections[i+1].Chord) * dy
			}
			if w.Symmetric {
				return 2.0 * halfArea, nil
			}
			return halfArea, nil
		case "sweep_rad":
			if len(w.Sections) > 0 {
				return w.Sections[len(w.Sections)-1].SweepRad, nil
			}
		case "sweep_deg":
			if len(w.Sections) > 0 {
				return w.Sections[len(w.Sections)-1].SweepRad * (180.0 / math.Pi), nil
			}
		case "taper":
			if len(w.Sections) >= 2 && w.Sections[0].Chord > 0 {
				return w.Sections[len(w.Sections)-1].Chord / w.Sections[0].Chord, nil
			}
		}
	}
	if len(rest) == 2 && rest[0] == "origin_cad" {
		switch rest[1] {
		case "x":
			return w.OriginCAD.X, nil
		case "y":
			return w.OriginCAD.Y, nil
		case "z":
			return w.OriginCAD.Z, nil
		}
	}
	if len(rest) == 3 && rest[0] == "sections" {
		idx, err := strconv.Atoi(rest[1])
		if err != nil || idx < 0 || idx >= len(w.Sections) {
			return 0, fmt.Errorf("%w: wing section index out of range in %q", ErrInvalidBinding, full)
		}
		sec := w.Sections[idx]
		switch rest[2] {
		case "span_y":
			return sec.SpanY, nil
		case "chord":
			return sec.Chord, nil
		case "sweep_rad":
			return sec.SweepRad, nil
		case "sweep_deg":
			return sec.SweepRad * (180.0 / math.Pi), nil
		case "dihedral_rad":
			return sec.Dihedral, nil
		case "dihedral_deg":
			return sec.Dihedral * (180.0 / math.Pi), nil
		case "twist_rad":
			return sec.TwistRad, nil
		case "twist_deg":
			return sec.TwistRad * (180.0 / math.Pi), nil
		}
	}
	return 0, fmt.Errorf("%w: unsupported wing target %q", ErrInvalidBinding, full)
}

func resolveFuselageField(f *model.FuselageSpec, rest []string, full string) (float64, error) {
	if len(rest) == 1 {
		switch rest[0] {
		case "skin_thickness_mm":
			return f.EffectiveWallThicknessMM(), nil
		case "nosecone_length_m":
			return f.NoseconeLengthM, nil
		case "nosecone_base_dia_m":
			return f.NoseconeBaseDiaM, nil
		case "length_m":
			if len(f.Sections) < 2 {
				return 0, fmt.Errorf("%w: fuselage has <2 sections in %q", ErrInvalidBinding, full)
			}
			return math.Abs(f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX), nil
		}
	}
	if len(rest) == 2 && rest[0] == "origin_cad" {
		switch rest[1] {
		case "x":
			return f.OriginCAD.X, nil
		case "y":
			return f.OriginCAD.Y, nil
		case "z":
			return f.OriginCAD.Z, nil
		}
	}
	if len(rest) == 3 && rest[0] == "sections" {
		idx, err := strconv.Atoi(rest[1])
		if err != nil || idx < 0 || idx >= len(f.Sections) {
			return 0, fmt.Errorf("%w: fuselage section index out of range in %q", ErrInvalidBinding, full)
		}
		sec := f.Sections[idx]
		switch rest[2] {
		case "station_x":
			return sec.StationX, nil
		case "center_z":
			return sec.CenterZ, nil
		case "offset_y":
			return sec.OffsetY, nil
		case "width":
			return sec.Width, nil
		case "height":
			return sec.Height, nil
		}
	}
	return 0, fmt.Errorf("%w: unsupported fuselage target %q", ErrInvalidBinding, full)
}

func resolveMassField(mi *model.MassItem, rest []string, full string) (float64, error) {
	if len(rest) == 1 {
		switch rest[0] {
		case "mass_kg":
			return mi.MassKg, nil
		case "fuel_mass_kg":
			return mi.FuelMassKg, nil
		}
	}
	if len(rest) == 2 && rest[0] == "cg_cad" {
		switch rest[1] {
		case "x":
			return mi.CGCAD.X, nil
		case "y":
			return mi.CGCAD.Y, nil
		case "z":
			return mi.CGCAD.Z, nil
		}
	}
	return 0, fmt.Errorf("%w: unsupported mass target %q", ErrInvalidBinding, full)
}

func resolvePropulsionField(pr *model.PropulsionSpec, rest []string, full string) (float64, error) {
	if len(rest) == 1 {
		switch rest[0] {
		case "max_thrust_n":
			return pr.MaxThrustN, nil
		case "isp_s":
			return pr.IspS, nil
		case "burn_time_s":
			return pr.BurnTimeS, nil
		case "prop_mass_kg":
			return pr.PropMassKg, nil
		}
	}
	if len(rest) == 2 && rest[0] == "thrust_point_cad" {
		switch rest[1] {
		case "x":
			return pr.ThrustPointCAD.X, nil
		case "y":
			return pr.ThrustPointCAD.Y, nil
		case "z":
			return pr.ThrustPointCAD.Z, nil
		}
	}
	return 0, fmt.Errorf("%w: unsupported propulsion target %q", ErrInvalidBinding, full)
}
