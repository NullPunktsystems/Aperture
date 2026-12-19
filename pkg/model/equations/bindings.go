package equations

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// ValidateBindingTarget checks whether targetPath has a supported AircraftModel
// parameter path structure.
func ValidateBindingTarget(targetPath string) error {
	t := strings.TrimSpace(targetPath)
	if t == "" {
		return fmt.Errorf("%w: empty target path", ErrInvalidBinding)
	}
	switch t {
	case "ref.s_ref", "ref.b_ref", "ref.c_ref",
		"ref.mrc_cad.x", "ref.mrc_cad.y", "ref.mrc_cad.z",
		"structure.n_limit_pos", "structure.n_limit_neg",
		"structure.safety_factor", "structure.front_spar_frac", "structure.rear_spar_frac":
		return nil
	}
	parts := strings.Split(t, ".")
	if len(parts) < 3 {
		return fmt.Errorf("%w: unsupported target %q", ErrInvalidBinding, targetPath)
	}
	switch parts[0] {
	case "fcs":
		if len(parts) == 3 && parts[1] == "gains" && parts[2] != "" {
			return nil
		}
	case "wings":
		return validateWingTarget(parts[2:], targetPath)
	case "fuselages":
		return validateFuselageTarget(parts[2:], targetPath)
	case "mass_items":
		return validateMassTarget(parts[2:], targetPath)
	case "propulsion":
		return validatePropulsionTarget(parts[2:], targetPath)
	}
	return fmt.Errorf("%w: unsupported target %q", ErrInvalidBinding, targetPath)
}

func validateWingTarget(rest []string, full string) error {
	if len(rest) == 1 {
		switch rest[0] {
		case "incidence_rad", "incidence_deg", "skin_thickness_mm",
			"span", "span_m", "area", "area_m2",
			"sweep_deg", "sweep_rad", "taper":
			return nil
		}
	}
	if len(rest) == 2 && rest[0] == "origin_cad" {
		switch rest[1] {
		case "x", "y", "z":
			return nil
		}
	}
	if len(rest) == 3 && rest[0] == "sections" {
		if _, err := strconv.Atoi(rest[1]); err != nil {
			return fmt.Errorf("%w: bad section index in %q", ErrInvalidBinding, full)
		}
		switch rest[2] {
		case "span_y", "chord", "sweep_rad", "sweep_deg",
			"dihedral_rad", "dihedral_deg", "twist_rad", "twist_deg":
			return nil
		}
	}
	return fmt.Errorf("%w: unsupported wing target %q", ErrInvalidBinding, full)
}

func validateFuselageTarget(rest []string, full string) error {
	if len(rest) == 1 {
		switch rest[0] {
		case "skin_thickness_mm", "nosecone_length_m", "nosecone_base_dia_m", "length_m":
			return nil
		}
	}
	if len(rest) == 2 && rest[0] == "origin_cad" {
		switch rest[1] {
		case "x", "y", "z":
			return nil
		}
	}
	if len(rest) == 3 && rest[0] == "sections" {
		if _, err := strconv.Atoi(rest[1]); err != nil {
			return fmt.Errorf("%w: bad section index in %q", ErrInvalidBinding, full)
		}
		switch rest[2] {
		case "station_x", "center_z", "offset_y", "width", "height":
			return nil
		}
	}
	return fmt.Errorf("%w: unsupported fuselage target %q", ErrInvalidBinding, full)
}

func validateMassTarget(rest []string, full string) error {
	if len(rest) == 1 && (rest[0] == "mass_kg" || rest[0] == "fuel_mass_kg") {
		return nil
	}
	if len(rest) == 2 && rest[0] == "cg_cad" && (rest[1] == "x" || rest[1] == "y" || rest[1] == "z") {
		return nil
	}
	return fmt.Errorf("%w: unsupported mass_items target %q", ErrInvalidBinding, full)
}

func validatePropulsionTarget(rest []string, full string) error {
	if len(rest) == 1 {
		switch rest[0] {
		case "max_thrust_n", "isp_s", "burn_time_s", "prop_mass_kg":
			return nil
		}
	}
	if len(rest) == 2 && rest[0] == "thrust_point_cad" && (rest[1] == "x" || rest[1] == "y" || rest[1] == "z") {
		return nil
	}
	return fmt.Errorf("%w: unsupported propulsion target %q", ErrInvalidBinding, full)
}

// SeedFromModel imports baseline reference parameters (wing_area, wing_span,
// wing_mac) from m as independent design variables when present and finite.
func (g *Graph) SeedFromModel(m *model.AircraftModel) error {
	if m == nil {
		return fmt.Errorf("%w: nil AircraftModel", ErrInvalidBinding)
	}
	pairs := [3]struct {
		name string
		val  float64
	}{
		{"wing_area", m.Ref.SRef},
		{"wing_span", m.Ref.BRef},
		{"wing_mac", m.Ref.CRef},
	}
	for _, p := range pairs {
		if !math.IsNaN(p.val) && !math.IsInf(p.val, 0) && p.val > 0 {
			if err := g.SetVariable(p.name, p.val); err != nil {
				return err
			}
		}
	}
	return nil
}

// ApplyToModel evaluates the graph, clones m via Copy-on-Write, applies all
// registered parameter bindings, stamps the updated content-addressed
// RevisionID, and returns the updated immutable AircraftModel snapshot.
func (g *Graph) ApplyToModel(m *model.AircraftModel) (*model.AircraftModel, error) {
	if m == nil {
		return nil, fmt.Errorf("%w: nil AircraftModel", ErrInvalidBinding)
	}
	vals, err := g.Evaluate()
	if err != nil {
		return nil, err
	}
	bindings := g.Bindings()
	cp, err := m.Clone()
	if err != nil {
		return nil, err
	}
	cp.ParentRev = m.Revision

	for _, b := range bindings {
		val, ok := vals[b.Variable]
		if !ok {
			return nil, fmt.Errorf("binding %q -> %q: %w: %q", b.Variable, b.Target, ErrUndefinedVariable, b.Variable)
		}
		if err := applySingleBinding(cp, b.Target, val); err != nil {
			return nil, err
		}
	}
	if err := cp.Finalize(); err != nil {
		return nil, err
	}
	return cp, nil
}

func applySingleBinding(m *model.AircraftModel, target string, val float64) error {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return fmt.Errorf("binding %q: %w", target, ErrNonFinite)
	}
	switch target {
	case "ref.s_ref":
		if val <= 0 {
			return fmt.Errorf("%w: ref.s_ref must be > 0 (got %g)", ErrInvalidBinding, val)
		}
		m.Ref.SRef = val
		return nil
	case "ref.b_ref":
		if val <= 0 {
			return fmt.Errorf("%w: ref.b_ref must be > 0 (got %g)", ErrInvalidBinding, val)
		}
		m.Ref.BRef = val
		return nil
	case "ref.c_ref":
		if val <= 0 {
			return fmt.Errorf("%w: ref.c_ref must be > 0 (got %g)", ErrInvalidBinding, val)
		}
		m.Ref.CRef = val
		return nil
	case "ref.mrc_cad.x":
		m.Ref.MRCCAD.X = val
		return nil
	case "ref.mrc_cad.y":
		m.Ref.MRCCAD.Y = val
		return nil
	case "ref.mrc_cad.z":
		m.Ref.MRCCAD.Z = val
		return nil
	case "structure.n_limit_pos":
		m.Structure.NLimitPos = val
		return nil
	case "structure.n_limit_neg":
		m.Structure.NLimitNeg = val
		return nil
	case "structure.safety_factor":
		m.Structure.SafetyFactor = val
		return nil
	case "structure.front_spar_frac":
		m.Structure.FrontSparFrac = val
		return nil
	case "structure.rear_spar_frac":
		m.Structure.RearSparFrac = val
		return nil
	}

	parts := strings.Split(target, ".")
	switch parts[0] {
	case "fcs":
		if len(parts) == 3 && parts[1] == "gains" {
			if m.FCS.Gains == nil {
				m.FCS.Gains = make(map[string]float64)
			}
			m.FCS.Gains[parts[2]] = val
			return nil
		}
	case "wings":
		w, err := lookupWing(m.Geometry.Wings, parts[1])
		if err != nil {
			return err
		}
		return applyWingField(w, parts[2:], val, target)
	case "fuselages":
		f, err := lookupFuselage(m.Geometry.Fuselages, parts[1])
		if err != nil {
			return err
		}
		return applyFuselageField(f, parts[2:], val, target)
	case "mass_items":
		mi, err := lookupMassItem(m.MassItems, parts[1])
		if err != nil {
			return err
		}
		return applyMassField(mi, parts[2:], val, target)
	case "propulsion":
		pr, err := lookupPropulsion(m.Propulsion, parts[1])
		if err != nil {
			return err
		}
		return applyPropulsionField(pr, parts[2:], val, target)
	}
	return fmt.Errorf("%w: unsupported target %q", ErrInvalidBinding, target)
}

func lookupWing(wings []model.WingSpec, key string) (*model.WingSpec, error) {
	if len(wings) == 0 {
		return nil, fmt.Errorf("%w: wing %q not found (model has no wings)", ErrInvalidBinding, key)
	}
	for i := range wings {
		if wings[i].ID == key || wings[i].Role == key {
			return &wings[i], nil
		}
	}
	if idx, err := strconv.Atoi(key); err == nil && idx >= 0 && idx < len(wings) {
		return &wings[idx], nil
	}
	low := strings.ToLower(strings.TrimSpace(key))
	switch low {
	case "main", "main_wing", "wing", "primary":
		for i := range wings {
			if wings[i].Role == "main_wing" || wings[i].Role == "wing" {
				return &wings[i], nil
			}
		}
		return &wings[0], nil
	case "hstab", "htail", "tail", "horizontal_tail":
		for i := range wings {
			r := strings.ToLower(wings[i].Role)
			if r == "hstab" || r == "htail" || r == "horizontal_tail" {
				return &wings[i], nil
			}
		}
	case "vstab", "vtail", "vertical_tail":
		for i := range wings {
			r := strings.ToLower(wings[i].Role)
			if r == "vstab" || r == "vtail" || r == "vertical_tail" {
				return &wings[i], nil
			}
		}
	case "canard":
		for i := range wings {
			if strings.EqualFold(wings[i].Role, "canard") {
				return &wings[i], nil
			}
		}
	}
	return nil, fmt.Errorf("%w: wing %q not found", ErrInvalidBinding, key)
}

func lookupFuselage(fuselages []model.FuselageSpec, key string) (*model.FuselageSpec, error) {
	if len(fuselages) == 0 {
		return nil, fmt.Errorf("%w: fuselage %q not found (model has no fuselages)", ErrInvalidBinding, key)
	}
	for i := range fuselages {
		if fuselages[i].ID == key || fuselages[i].Role == key {
			return &fuselages[i], nil
		}
	}
	if idx, err := strconv.Atoi(key); err == nil && idx >= 0 && idx < len(fuselages) {
		return &fuselages[idx], nil
	}
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "main", "fuselage", "primary", "body":
		return &fuselages[0], nil
	}
	return nil, fmt.Errorf("%w: fuselage %q not found", ErrInvalidBinding, key)
}

func lookupMassItem(items []model.MassItem, key string) (*model.MassItem, error) {
	for i := range items {
		if items[i].ID == key {
			return &items[i], nil
		}
	}
	if idx, err := strconv.Atoi(key); err == nil && idx >= 0 && idx < len(items) {
		return &items[idx], nil
	}
	return nil, fmt.Errorf("%w: mass item %q not found", ErrInvalidBinding, key)
}

func lookupPropulsion(items []model.PropulsionSpec, key string) (*model.PropulsionSpec, error) {
	for i := range items {
		if items[i].ID == key {
			return &items[i], nil
		}
	}
	if idx, err := strconv.Atoi(key); err == nil && idx >= 0 && idx < len(items) {
		return &items[idx], nil
	}
	return nil, fmt.Errorf("%w: propulsion %q not found", ErrInvalidBinding, key)
}

func applyWingField(w *model.WingSpec, rest []string, val float64, full string) error {
	if len(rest) == 1 {
		switch rest[0] {
		case "incidence_rad":
			w.Incidence = val
			return nil
		case "incidence_deg":
			w.Incidence = val * (math.Pi / 180.0)
			return nil
		case "skin_thickness_mm":
			w.SetSkinThicknessMM(val)
			return nil
		case "span", "span_m":
			return scaleWingSpan(w, val, full)
		case "area", "area_m2":
			return scaleWingArea(w, val, full)
		case "sweep_rad":
			for i := range w.Sections {
				w.Sections[i].SweepRad = val
			}
			return nil
		case "sweep_deg":
			rad := val * (math.Pi / 180.0)
			for i := range w.Sections {
				w.Sections[i].SweepRad = rad
			}
			return nil
		case "taper":
			if val <= 0 || len(w.Sections) < 2 {
				return fmt.Errorf("%w: invalid wing taper %g for %q", ErrInvalidBinding, val, full)
			}
			rootC := w.Sections[0].Chord
			tipC := rootC * val
			last := len(w.Sections) - 1
			for i := 1; i <= last; i++ {
				eta := float64(i) / float64(last)
				w.Sections[i].Chord = rootC + (tipC-rootC)*eta
			}
			return nil
		}
	}
	if len(rest) == 2 && rest[0] == "origin_cad" {
		switch rest[1] {
		case "x":
			w.OriginCAD.X = val
			return nil
		case "y":
			w.OriginCAD.Y = val
			return nil
		case "z":
			w.OriginCAD.Z = val
			return nil
		}
	}
	if len(rest) == 3 && rest[0] == "sections" {
		idx, err := strconv.Atoi(rest[1])
		if err != nil || idx < 0 || idx >= len(w.Sections) {
			return fmt.Errorf("%w: wing section index out of range in %q", ErrInvalidBinding, full)
		}
		sec := &w.Sections[idx]
		switch rest[2] {
		case "span_y":
			sec.SpanY = val
			return nil
		case "chord":
			if val <= 0 {
				return fmt.Errorf("%w: chord must be > 0 in %q", ErrInvalidBinding, full)
			}
			sec.Chord = val
			return nil
		case "sweep_rad":
			sec.SweepRad = val
			return nil
		case "sweep_deg":
			sec.SweepRad = val * (math.Pi / 180.0)
			return nil
		case "dihedral_rad":
			sec.Dihedral = val
			return nil
		case "dihedral_deg":
			sec.Dihedral = val * (math.Pi / 180.0)
			return nil
		case "twist_rad":
			sec.TwistRad = val
			return nil
		case "twist_deg":
			sec.TwistRad = val * (math.Pi / 180.0)
			return nil
		}
	}
	return fmt.Errorf("%w: unsupported wing target %q", ErrInvalidBinding, full)
}

func scaleWingSpan(w *model.WingSpec, targetSpanM float64, full string) error {
	if targetSpanM <= 0 || len(w.Sections) < 2 {
		return fmt.Errorf("%w: invalid wing span %g for %q", ErrInvalidBinding, targetSpanM, full)
	}
	s0 := w.Sections[0].SpanY
	semi := w.Sections[len(w.Sections)-1].SpanY - s0
	if semi <= 1e-9 {
		return fmt.Errorf("%w: degenerate baseline wing span for %q", ErrInvalidBinding, full)
	}
	curTotal := semi
	if w.Symmetric {
		curTotal = 2.0 * semi
	}
	scale := targetSpanM / curTotal
	for i := range w.Sections {
		w.Sections[i].SpanY = s0 + (w.Sections[i].SpanY-s0)*scale
	}
	return nil
}

func scaleWingArea(w *model.WingSpec, targetAreaM2 float64, full string) error {
	if targetAreaM2 <= 0 || len(w.Sections) < 2 {
		return fmt.Errorf("%w: invalid wing area %g for %q", ErrInvalidBinding, targetAreaM2, full)
	}
	var halfArea float64
	for i := 0; i < len(w.Sections)-1; i++ {
		dy := math.Abs(w.Sections[i+1].SpanY - w.Sections[i].SpanY)
		halfArea += 0.5 * (w.Sections[i].Chord + w.Sections[i+1].Chord) * dy
	}
	curArea := halfArea
	if w.Symmetric {
		curArea = 2.0 * halfArea
	}
	if curArea <= 1e-9 {
		return fmt.Errorf("%w: degenerate baseline wing area for %q", ErrInvalidBinding, full)
	}
	scale := targetAreaM2 / curArea
	for i := range w.Sections {
		w.Sections[i].Chord *= scale
	}
	return nil
}

func applyFuselageField(f *model.FuselageSpec, rest []string, val float64, full string) error {
	if len(rest) == 1 {
		switch rest[0] {
		case "skin_thickness_mm":
			f.SetWallThicknessMM(val)
			return nil
		case "nosecone_length_m":
			f.NoseconeLengthM = val
			return nil
		case "nosecone_base_dia_m":
			f.NoseconeBaseDiaM = val
			return nil
		case "length_m":
			return scaleFuselageLength(f, val, full)
		}
	}
	if len(rest) == 2 && rest[0] == "origin_cad" {
		switch rest[1] {
		case "x":
			f.OriginCAD.X = val
			return nil
		case "y":
			f.OriginCAD.Y = val
			return nil
		case "z":
			f.OriginCAD.Z = val
			return nil
		}
	}
	if len(rest) == 3 && rest[0] == "sections" {
		idx, err := strconv.Atoi(rest[1])
		if err != nil || idx < 0 || idx >= len(f.Sections) {
			return fmt.Errorf("%w: fuselage section index out of range in %q", ErrInvalidBinding, full)
		}
		sec := &f.Sections[idx]
		switch rest[2] {
		case "station_x":
			sec.StationX = val
			return nil
		case "center_z":
			sec.CenterZ = val
			return nil
		case "offset_y":
			sec.OffsetY = val
			return nil
		case "width":
			sec.Width = val
			return nil
		case "height":
			sec.Height = val
			return nil
		}
	}
	return fmt.Errorf("%w: unsupported fuselage target %q", ErrInvalidBinding, full)
}

func applyMassField(mi *model.MassItem, rest []string, val float64, full string) error {
	if len(rest) == 1 {
		switch rest[0] {
		case "mass_kg":
			mi.MassKg = val
			return nil
		case "fuel_mass_kg":
			mi.FuelMassKg = val
			return nil
		}
	}
	if len(rest) == 2 && rest[0] == "cg_cad" {
		switch rest[1] {
		case "x":
			mi.CGCAD.X = val
			return nil
		case "y":
			mi.CGCAD.Y = val
			return nil
		case "z":
			mi.CGCAD.Z = val
			return nil
		}
	}
	return fmt.Errorf("%w: unsupported mass target %q", ErrInvalidBinding, full)
}

func applyPropulsionField(pr *model.PropulsionSpec, rest []string, val float64, full string) error {
	if len(rest) == 1 {
		switch rest[0] {
		case "max_thrust_n":
			pr.MaxThrustN = val
			return nil
		case "isp_s":
			pr.IspS = val
			return nil
		case "burn_time_s":
			pr.BurnTimeS = val
			return nil
		case "prop_mass_kg":
			pr.PropMassKg = val
			return nil
		}
	}
	if len(rest) == 2 && rest[0] == "thrust_point_cad" {
		switch rest[1] {
		case "x":
			pr.ThrustPointCAD.X = val
			return nil
		case "y":
			pr.ThrustPointCAD.Y = val
			return nil
		case "z":
			pr.ThrustPointCAD.Z = val
			return nil
		}
	}
	return fmt.Errorf("%w: unsupported propulsion target %q", ErrInvalidBinding, full)
}
