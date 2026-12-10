package dfm

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
)

// BuildabilityStatus summarizes physical buildability & structural feasibility.
type BuildabilityStatus string

const (
	StatusBuildable   BuildabilityStatus = "BUILDABLE"
	StatusWarnings    BuildabilityStatus = "WARNINGS"
	StatusUnbuildable BuildabilityStatus = "UNBUILDABLE"
)

const (
	structuralAttachTolM = 0.05  // 50 mm structural attachment tolerance
	pylonVerticalTolM    = 1.80  // max underwing/overwing nacelle pylon clearance
	minRootThicknessRatio = 0.025 // minimum buildable airfoil t/c
	minRootThicknessM    = 0.025 // 25 mm minimum physical root spar depth
	maxBuildableAR       = 45.0  // extreme unbuildable aspect ratio limit
)

// BuildabilityReport summarizes the physical buildability & structural feasibility gate.
type BuildabilityReport struct {
	Buildable           bool               `json:"buildable"`
	Status              BuildabilityStatus `json:"status"`
	BlockerCount        int                `json:"blocker_count"`
	WarningCount        int                `json:"warning_count"`
	FailingComponentIDs []string           `json:"failing_component_ids,omitempty"`
	Findings            []Finding          `json:"findings,omitempty"`
}

// EvaluateBuildability runs physical buildability, structural connectivity,
// spar/geometry sanity, hardware packaging, and airworthiness feasibility checks.
func EvaluateBuildability(m *model.AircraftModel, hw *hardware.HardwareLayout) BuildabilityReport {
	var findings []Finding
	failingSet := make(map[string]struct{})

	add := func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string) {
		if !isFinite(meas) {
			meas = 0
		}
		if !isFinite(lim) {
			lim = 0
		}
		findings = append(findings, Finding{
			RuleID:          ruleID,
			Category:        category,
			Severity:        sev,
			PartNumber:      compID,
			MeasuredValue:   meas,
			LimitValue:      lim,
			Units:           unit,
			Message:         msg,
			RemediationHint: hint,
		})
		if sev == SeverityBlock && compID != "" {
			failingSet[compID] = struct{}{}
		}
	}

	if m == nil {
		add("BUILD-AERO-001", "AIRWORTHINESS", SeverityBlock, "aircraft", 0, 1, "count",
			"Nil AircraftModel cannot be built", "Provide a valid AircraftModel")
		return finalizeBuildability(findings, failingSet)
	}

	// Rule 4a: Basic structural presence (fuselage + main wing).
	if len(m.Geometry.Fuselages) == 0 {
		add("BUILD-AERO-001", "AIRWORTHINESS", SeverityBlock, "fuselage", 0, 1, "count",
			"Missing primary fuselage structure", "Add at least one lofted fuselage body")
	}
	hasMainWing := false
	hasPitchSurface := false
	hasYawSurface := false
	for _, w := range m.Geometry.Wings {
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role == "main_wing" {
			hasMainWing = true
		}
		switch role {
		case "hstab", "canard", "vtail":
			hasPitchSurface = true
		}
		switch role {
		case "vstab", "vtail":
			hasYawSurface = true
		}
	}
	if !hasMainWing {
		add("BUILD-AERO-001", "AIRWORTHINESS", SeverityBlock, "main_wing", 0, 1, "count",
			"Missing primary lifting wing (role=main_wing)", "Add a main_wing lifting surface")
	}

	isTailless := hasAnyTag(m.Meta, "tailless", "flying_wing", "bwb")
	if !isTailless && !hasPitchSurface {
		add("BUILD-AERO-002", "AIRWORTHINESS", SeverityBlock, "empennage_pitch", 0, 1, "count",
			"Missing pitch stability/control surface (hstab, canard, or vtail)",
			"Add a horizontal stabilizer, canard, or V-tail")
	}
	if !isTailless && !hasYawSurface {
		add("BUILD-AERO-002", "AIRWORTHINESS", SeverityBlock, "empennage_yaw", 0, 1, "count",
			"Missing directional stability surface (vstab or vtail)",
			"Add a vertical stabilizer or V-tail")
	}

	// Rule 4b: Propulsion check (unless glider/sailplane).
	isGlider := hasAnyTag(m.Meta, "glider", "sailplane")
	if !isGlider {
		validProp := false
		for _, p := range m.Propulsion {
			if p.Count > 0 && isFinite(p.MaxThrustN) && p.MaxThrustN > 0 {
				validProp = true
				break
			}
		}
		if !validProp && hw != nil && hw.TotalThrustN() > 0 {
			validProp = true
		}
		if !validProp {
			add("BUILD-AERO-002", "AIRWORTHINESS", SeverityBlock, "propulsion", 0, 1, "count",
				"Missing valid propulsion/engine installation (positive thrust required unless glider)",
				"Add a propulsion unit with positive thrust or classify aircraft as a glider")
		}
	}

	// Validate fuselage geometry & identify primary fuselage envelope.
	primaryIdx := -1
	primaryLen := -1.0
	for i, f := range m.Geometry.Fuselages {
		fid := componentLabel(f.ID, fmt.Sprintf("fuselage_%d", i))
		if !vec3Finite(f.OriginCAD) || len(f.Sections) < 2 {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, fid, float64(len(f.Sections)), 2, "sections",
				fmt.Sprintf("Fuselage %s has non-finite origin or fewer than 2 loft sections", fid),
				"Define at least 2 finite fuselage loft stations")
			continue
		}
		fusValid := true
		minX, maxX := math.Inf(1), math.Inf(-1)
		for _, sec := range f.Sections {
			if !isFinite(sec.StationX) || !isFinite(sec.CenterZ) || !isFinite(sec.Width) || !isFinite(sec.Height) ||
				sec.Width < 0 || sec.Height < 0 {
				fusValid = false
				break
			}
			x := f.OriginCAD.X + sec.StationX
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
		}
		if !fusValid || maxX <= minX {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, fid, 0, 1, "m",
				fmt.Sprintf("Fuselage %s has invalid, negative, or non-finite section dimensions", fid),
				"Ensure all fuselage stations have finite StationX, CenterZ, and non-negative Width/Height")
			continue
		}
		if length := maxX - minX; length > primaryLen {
			primaryLen = length
			primaryIdx = i
		}
	}

	var primaryFus *model.FuselageSpec
	var primaryMinX, primaryMaxX float64
	if primaryIdx >= 0 {
		primaryFus = &m.Geometry.Fuselages[primaryIdx]
		primaryMinX, primaryMaxX = fuselageXRange(*primaryFus)
	}

	// Rule 1 & Rule 2 on secondary fuselages / canopies.
	for i, f := range m.Geometry.Fuselages {
		if i == primaryIdx || len(f.Sections) < 2 || !vec3Finite(f.OriginCAD) {
			continue
		}
		fid := componentLabel(f.ID, fmt.Sprintf("fuselage_%d", i))
		isCanopy := strings.Contains(strings.ToLower(f.ID+" "+f.Name), "canopy")

		if primaryFus != nil {
			fMinX, fMaxX := fuselageXRange(f)
			if isCanopy && (fMinX < primaryMinX-0.01 || fMaxX > primaryMaxX+0.01) {
				add("BUILD-GEOM-003", "GEOMETRY", SeverityBlock, fid, fMinX, primaryMinX, "m",
					fmt.Sprintf("Canopy %s overhangs primary fuselage nose/tailcone envelope [%.2f, %.2f] m", fid, primaryMinX, primaryMaxX),
					"Position canopy stations within the primary fuselage length")
			}
			gap, cov := secondaryFuselageAttachment(f, *primaryFus, m.Geometry.Wings)
			if gap > structuralAttachTolM {
				add("BUILD-CONN-001", "CONNECTIVITY", SeverityBlock, fid, gap*1000.0, structuralAttachTolM*1000.0, "mm",
					fmt.Sprintf("Detached/unconnected component %s: gap %.0f mm from fuselage structure", fid, gap*1000.0),
					"Move component to overlap primary fuselage or wing structure within 50 mm")
			} else if cov < 0.40 {
				add("BUILD-CONN-001", "CONNECTIVITY", SeverityBlock, fid, cov*100.0, 40.0, "%",
					fmt.Sprintf("Insufficient structural root attachment (%s: only %.0f%% of root chord supported by fuselage)", fid, cov*100.0),
					"Shift or shorten component so at least 40% of its base length contacts the fuselage structure")
			}
		}
	}

	// Rule 1 & Rule 2 on every wing / tail / stabilizer / canard / winglet.
	for i, w := range m.Geometry.Wings {
		wid := componentLabel(w.ID, fmt.Sprintf("wing_%d", i))
		if !validateWingGeometry(w, wid, add) {
			continue
		}

		// Rule 1: Structural connectivity & root-chord attachment coverage.
		if len(m.Geometry.Fuselages) > 0 {
			gap, cov := wingAttachmentMetrics(w, i, m.Geometry.Fuselages, m.Geometry.Wings)
			if gap > structuralAttachTolM {
				add("BUILD-CONN-001", "CONNECTIVITY", SeverityBlock, wid, gap*1000.0, structuralAttachTolM*1000.0, "mm",
					fmt.Sprintf("Detached/unconnected component %s: gap %.0f mm from fuselage structure", wid, gap*1000.0),
					"Shift wing/tail OriginCAD so the root spar box intersects the fuselage or parent wing")
			} else if cov < 0.40 {
				add("BUILD-CONN-001", "CONNECTIVITY", SeverityBlock, wid, cov*100.0, 40.0, "%",
					fmt.Sprintf("Insufficient structural root attachment (%s: only %.0f%% of root chord supported by fuselage)", wid, cov*100.0),
					"Adjust wing/tail root X/Y/Z so at least 40% of the root chord embeds into the fuselage structure")
			}
		}
	}

	// Rule 1 & Rule 2 on nacelles.
	for i, n := range m.Geometry.Nacelles {
		nid := componentLabel(n.ID, fmt.Sprintf("nacelle_%d", i))
		if !vec3Finite(n.OriginCAD) || !isFinite(n.Length) || !isFinite(n.MaxDia) ||
			!isFinite(n.InletDia) || !isFinite(n.ExitDia) || n.Length <= 0 || n.MaxDia <= 0 {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, nid, n.Length, 0.01, "m",
				fmt.Sprintf("Nacelle %s has non-finite or non-positive geometry", nid),
				"Set finite positive Length and MaxDia on nacelle")
			continue
		}
		if len(m.Geometry.Fuselages) > 0 || len(m.Geometry.Wings) > 0 {
			gap, attachedViaPylon := nacelleAttachmentGap(n, m.Geometry.Fuselages, m.Geometry.Wings)
			if !attachedViaPylon && gap > structuralAttachTolM {
				add("BUILD-CONN-001", "CONNECTIVITY", SeverityBlock, nid, gap*1000.0, structuralAttachTolM*1000.0, "mm",
					fmt.Sprintf("Detached/unconnected component %s: gap %.0f mm from fuselage structure", nid, gap*1000.0),
					"Mount nacelle onto fuselage or within wing pylon envelope")
			}
		}
	}

	// Rule 3: Hardware packaging & load-path (OML protrusions, clashes, power/thermal).
	if hw != nil {
		pkgRep := hardware.AuditPackaging(m, hw)
		for _, iss := range pkgRep.Issues {
			switch iss.Kind {
			case hardware.IssueProtrusion:
				add("BUILD-HW-001", "HARDWARE", SeverityBlock, iss.ItemID, 1, 0, "bool",
					iss.Message, "Move internal hardware inside OML skin or mark as external mount")
			case hardware.IssueClash:
				add("BUILD-HW-002", "HARDWARE", SeverityBlock, iss.ItemID, iss.OverlapVolM3, 0, "m^3",
					iss.Message, "Separate clashing hardware items in 3D")
				if iss.OtherItemID != "" {
					failingSet[iss.OtherItemID] = struct{}{}
				}
			case hardware.IssuePowerDeficit, hardware.IssueThermalDeficit:
				add("BUILD-SYS-001", "SYSTEMS", SeverityBlock, iss.ItemID, -iss.DeficitKW, 0, "kW",
					iss.Message, "Increase generator/ECS capacity or reduce subsystem power/heat load")
			case hardware.IssueInvalidData:
				add("BUILD-HW-001", "HARDWARE", SeverityBlock, iss.ItemID, 0, 1, "bool",
					iss.Message, "Fix non-finite or non-positive hardware dimensions/mass")
			}
		}
	}

	// Rule 4c: Reference geometry, CG & mass sanity.
	if !isFinite(m.Ref.SRef) || !isFinite(m.Ref.BRef) || !isFinite(m.Ref.CRef) ||
		m.Ref.SRef <= 0 || m.Ref.BRef <= 0 || m.Ref.CRef <= 0 || !vec3Finite(m.Ref.MRCCAD) {
		add("BUILD-AERO-003", "AIRWORTHINESS", SeverityBlock, "ref_geom", 0, 1, "m",
			"Reference geometry (SRef, BRef, CRef, or MRCCAD) is non-finite or non-positive",
			"Recompute valid positive reference wing area, span, MAC, and MRC")
	}
	var totalMass, weightedX float64
	massInvalid := false
	for _, item := range m.MassItems {
		if !isFinite(item.MassKg) || item.MassKg < 0 || !vec3Finite(item.CGCAD) {
			massInvalid = true
			add("BUILD-AERO-003", "AIRWORTHINESS", SeverityBlock, componentLabel(item.ID, "mass_item"), 0, 1, "kg",
				fmt.Sprintf("Mass item %q has non-finite or negative mass/CG", item.ID),
				"Ensure all mass items have finite non-negative mass and finite CG coordinates")
			continue
		}
		totalMass += item.MassKg
		weightedX += item.MassKg * item.CGCAD.X
	}
	if !massInvalid && totalMass > 0 && primaryFus != nil {
		cgX := weightedX / totalMass
		if !isFinite(cgX) || cgX < primaryMinX-0.5 || cgX > primaryMaxX+0.5 {
			add("BUILD-AERO-003", "AIRWORTHINESS", SeverityBlock, "cg_envelope", cgX, primaryMinX, "m",
				fmt.Sprintf("Aggregate CG X=%.2f m lies outside fuselage envelope [%.2f, %.2f] m", cgX, primaryMinX, primaryMaxX),
				"Rebalance internal mass items so CG sits inside the airframe")
		}
	}

	return finalizeBuildability(findings, failingSet)
}

func validateWingGeometry(
	w model.WingSpec,
	wid string,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) bool {
	if !vec3Finite(w.OriginCAD) || !isFinite(w.Incidence) || len(w.Sections) < 2 {
		add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, wid, float64(len(w.Sections)), 2, "sections",
			fmt.Sprintf("Wing/tail %s has non-finite origin/incidence or fewer than 2 sections", wid),
			"Define at least 2 spanwise sections with finite CAD coordinates")
		return false
	}

	var spanArea float64
	for idx, sec := range w.Sections {
		if !isFinite(sec.SpanY) || !isFinite(sec.Chord) || !isFinite(sec.SweepRad) ||
			!isFinite(sec.Dihedral) || !isFinite(sec.TwistRad) || !isFinite(sec.SweepFrac) ||
			!isFinite(sec.Airfoil.ThickMax) || sec.Chord <= 0 || sec.SpanY < -1e-6 {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, wid, sec.Chord, 0.01, "m",
				fmt.Sprintf("Wing/tail %s section %d has zero, negative, or non-finite chord/span/angle", wid, idx),
				"Ensure all wing sections have positive finite chord and non-negative finite span")
			return false
		}
		if idx > 0 {
			ds := sec.SpanY - w.Sections[idx-1].SpanY
			if ds <= 1e-6 {
				add("BUILD-GEOM-004", "GEOMETRY", SeverityBlock, wid, ds, 0.01, "m",
					fmt.Sprintf("Wing/tail %s has non-increasing spanwise station at section %d", wid, idx),
					"Ensure section SpanY values strictly increase from root to tip")
				return false
			}
			spanArea += 0.5 * (w.Sections[idx-1].Chord + sec.Chord) * ds
		}
	}

	// Check symmetric mirror self-intersection / degenerate crossing.
	if w.Symmetric {
		if w.OriginCAD.Y < -0.01 {
			add("BUILD-GEOM-004", "GEOMETRY", SeverityBlock, wid, w.OriginCAD.Y, 0, "m",
				fmt.Sprintf("Mirrored surface %s has negative OriginCAD.Y=%.3f m causing left/right collision", wid, w.OriginCAD.Y),
				"Set OriginCAD.Y >= 0 for symmetric lifting surfaces")
		}
		// Check canted tails whose mirrored tips collide across Y=0.
		if math.Abs(w.OriginCAD.Y) <= 0.01 {
			for _, sec := range w.Sections[1:] {
				if sec.Dihedral < -math.Pi/2+0.05 || sec.Dihedral > math.Pi/2-0.05 {
					add("BUILD-GEOM-004", "GEOMETRY", SeverityBlock, wid, sec.Dihedral*180/math.Pi, 85, "deg",
						fmt.Sprintf("Mirrored surface %s has degenerate dihedral %.1f deg colliding at symmetry plane", wid, sec.Dihedral*180/math.Pi),
						"Keep symmetric surface dihedral within (-85, +85) degrees")
					break
				}
			}
		}
	}

	// Rule 2: Root spar depth & thickness-to-chord sanity.
	rootSec := w.Sections[0]
	tc := wingAirfoilThicknessRatio(rootSec.Airfoil)
	rootThickM := tc * rootSec.Chord
	if !isFinite(tc) || tc < minRootThicknessRatio || rootThickM < minRootThicknessM {
		add("BUILD-GEOM-002", "STRUCTURES", SeverityBlock, wid, rootThickM*1000.0, minRootThicknessM*1000.0, "mm",
			fmt.Sprintf("Impossibly thin root spar on %s: t/c=%.3f, root thickness=%.1f mm (min %.1f mm)", wid, tc, rootThickM*1000.0, minRootThicknessM*1000.0),
			"Increase airfoil thickness ratio (>= 2.5%) and root chord so spar depth >= 25 mm")
	}

	// Rule 2: Extreme unbuildable aspect ratio.
	semiSpan := w.Sections[len(w.Sections)-1].SpanY - w.Sections[0].SpanY
	fullSpan := semiSpan
	fullArea := spanArea
	if w.Symmetric {
		fullSpan = 2.0 * semiSpan
		fullArea = 2.0 * spanArea
	}
	if fullArea > 1e-6 {
		ar := (fullSpan * fullSpan) / fullArea
		if !isFinite(ar) || ar > maxBuildableAR {
			add("BUILD-GEOM-003", "STRUCTURES", SeverityBlock, wid, ar, maxBuildableAR, "AR",
				fmt.Sprintf("Extreme unbuildable aspect ratio on %s: AR=%.1f > %.0f", wid, ar, maxBuildableAR),
				"Reduce span or increase chord to bring aspect ratio within structural limits")
		}
	}
	return true
}

func finalizeBuildability(findings []Finding, failingSet map[string]struct{}) BuildabilityReport {
	blockers, warnings := 0, 0
	for _, f := range findings {
		if f.Severity == SeverityBlock {
			blockers++
		} else {
			warnings++
		}
	}
	failingIDs := make([]string, 0, len(failingSet))
	for id := range failingSet {
		failingIDs = append(failingIDs, id)
	}
	sort.Strings(failingIDs)

	status := StatusBuildable
	if blockers > 0 {
		status = StatusUnbuildable
	} else if warnings > 0 {
		status = StatusWarnings
	}
	return BuildabilityReport{
		Buildable:           blockers == 0,
		Status:              status,
		BlockerCount:        blockers,
		WarningCount:        warnings,
		FailingComponentIDs: failingIDs,
		Findings:            findings,
	}
}

func fuselageXRange(f model.FuselageSpec) (float64, float64) {
	minX, maxX := math.Inf(1), math.Inf(-1)
	for _, s := range f.Sections {
		x := f.OriginCAD.X + s.StationX
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
	}
	return minX, maxX
}

// fuselageEnvelopeAt interpolates the fuselage cross-section (centerZ, rY, rZ) at axial station x.
func fuselageEnvelopeAt(f model.FuselageSpec, x float64) (cZ, rY, rZ, dx float64) {
	secs := f.Sections
	if len(secs) == 0 {
		return 0, 0, 0, math.Inf(1)
	}
	xFirst := f.OriginCAD.X + secs[0].StationX
	xLast := f.OriginCAD.X + secs[len(secs)-1].StationX
	if x < xFirst {
		dx = xFirst - x
		return f.OriginCAD.Z + secs[0].CenterZ, 0.5 * secs[0].Width, 0.5 * secs[0].Height, dx
	}
	if x > xLast {
		dx = x - xLast
		last := secs[len(secs)-1]
		return f.OriginCAD.Z + last.CenterZ, 0.5 * last.Width, 0.5 * last.Height, dx
	}
	for i := 0; i < len(secs)-1; i++ {
		x0 := f.OriginCAD.X + secs[i].StationX
		x1 := f.OriginCAD.X + secs[i+1].StationX
		if x >= x0-1e-9 && x <= x1+1e-9 {
			t := 0.0
			if x1 > x0 {
				t = (x - x0) / (x1 - x0)
			}
			s0, s1 := secs[i], secs[i+1]
			cZ = f.OriginCAD.Z + s0.CenterZ + t*(s1.CenterZ-s0.CenterZ)
			rY = 0.5 * (s0.Width + t*(s1.Width-s0.Width))
			rZ = 0.5 * (s0.Height + t*(s1.Height-s0.Height))
			return cZ, rY, rZ, 0
		}
	}
	last := secs[len(secs)-1]
	return f.OriginCAD.Z + last.CenterZ, 0.5 * last.Width, 0.5 * last.Height, 0
}

// pointToFuselageGap returns the 3D Euclidean gap from pt to the fuselage's lofted envelope (0 if inside).
func pointToFuselageGap(f model.FuselageSpec, pt math3d.Vec3) float64 {
	if len(f.Sections) < 2 {
		return math.Inf(1)
	}
	cZ, rY, rZ, dx := fuselageEnvelopeAt(f, pt.X)
	dy := math.Abs(pt.Y - f.OriginCAD.Y)
	dz := math.Abs(pt.Z - cZ)

	var dyz float64
	if rY <= 1e-6 && rZ <= 1e-6 {
		dyz = math.Hypot(dy, dz)
	} else {
		ry := math.Max(rY, 1e-4)
		rz := math.Max(rZ, 1e-4)
		norm := math.Hypot(dy/ry, dz/rz)
		if norm > 1.0 {
			dyz = math.Hypot(dy, dz) * (1.0 - 1.0/norm)
		}
	}
	return math.Hypot(dx, dyz)
}

func wingBBox(w model.WingSpec) math3d.BBox3 {
	minV := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	maxV := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}
	expand := func(x, y, z float64) {
		if x < minV.X {
			minV.X = x
		}
		if x > maxV.X {
			maxV.X = x
		}
		if y < minV.Y {
			minV.Y = y
		}
		if y > maxV.Y {
			maxV.Y = y
		}
		if z < minV.Z {
			minV.Z = z
		}
		if z > maxV.Z {
			maxV.Z = z
		}
	}

	isVStab := strings.EqualFold(w.Role, "vstab")
	xLE := w.OriginCAD.X
	yLE := w.OriginCAD.Y + w.Sections[0].SpanY
	zLE := w.OriginCAD.Z
	for i, sec := range w.Sections {
		if i > 0 {
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			sf := sec.SweepFrac
			xLE += ds*math.Tan(sec.SweepRad) + sf*(prev.Chord-sec.Chord)
			if isVStab {
				zLE += ds
			} else {
				yLE += ds * math.Cos(sec.Dihedral)
				zLE += ds * math.Sin(sec.Dihedral)
			}
		}
		halfT := 0.5 * wingAirfoilThicknessRatio(sec.Airfoil) * sec.Chord
		if isVStab {
			expand(xLE, w.OriginCAD.Y-halfT, zLE)
			expand(xLE+sec.Chord, w.OriginCAD.Y+halfT, zLE)
		} else {
			expand(xLE, yLE, zLE-halfT)
			expand(xLE+sec.Chord, yLE, zLE+halfT)
			if w.Symmetric {
				expand(xLE, -yLE, zLE-halfT)
				expand(xLE+sec.Chord, -yLE, zLE+halfT)
			}
		}
	}
	return math3d.BBox3{Min: minV, Max: maxV}
}

func pointToBBoxGap(bb math3d.BBox3, pt math3d.Vec3) float64 {
	var dx, dy, dz float64
	if pt.X < bb.Min.X {
		dx = bb.Min.X - pt.X
	} else if pt.X > bb.Max.X {
		dx = pt.X - bb.Max.X
	}
	if pt.Y < bb.Min.Y {
		dy = bb.Min.Y - pt.Y
	} else if pt.Y > bb.Max.Y {
		dy = pt.Y - bb.Max.Y
	}
	if pt.Z < bb.Min.Z {
		dz = bb.Min.Z - pt.Z
	} else if pt.Z > bb.Max.Z {
		dz = pt.Z - bb.Max.Z
	}
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func wingAttachmentMetrics(w model.WingSpec, selfIdx int, fuselages []model.FuselageSpec, wings []model.WingSpec) (minGap float64, coverage float64) {
	root := w.Sections[0]
	halfT := 0.5 * wingAirfoilThicknessRatio(root.Airfoil) * root.Chord
	isVStab := strings.EqualFold(w.Role, "vstab")
	role := strings.ToLower(strings.TrimSpace(w.Role))
	allowWingParent := role == "winglet" || role == "lerx" || role == "hstab" || role == "vstab"

	rootY := w.OriginCAD.Y + root.SpanY
	if isVStab {
		rootY = w.OriginCAD.Y
	}

	const nStations = 9
	minGap = math.Inf(1)
	attached := 0
	for s := 0; s < nStations; s++ {
		u := float64(s) / float64(nStations-1)
		x := w.OriginCAD.X + u*root.Chord
		var pts [3]math3d.Vec3
		pts[0] = math3d.Vec3{X: x, Y: rootY, Z: w.OriginCAD.Z}
		if isVStab {
			pts[1] = math3d.Vec3{X: x, Y: rootY - halfT, Z: w.OriginCAD.Z}
			pts[2] = math3d.Vec3{X: x, Y: rootY + halfT, Z: w.OriginCAD.Z}
		} else {
			pts[1] = math3d.Vec3{X: x, Y: rootY, Z: w.OriginCAD.Z - halfT}
			pts[2] = math3d.Vec3{X: x, Y: rootY, Z: w.OriginCAD.Z + halfT}
		}

		stationGap := math.Inf(1)
		stationTol := structuralAttachTolM
		for _, f := range fuselages {
			if len(f.Sections) < 2 {
				continue
			}
			_, rY, rZ, dx := fuselageEnvelopeAt(f, x)
			for _, pt := range pts {
				if g := pointToFuselageGap(f, pt); g < stationGap {
					stationGap = g
					if dx == 0 {
						// Allow proportional dorsal/wing-root fairing allowance on large fuselages
						// (e.g. widebody dorsal fin fairing), while keeping strict 50 mm minimum.
						fairingTol := math.Min(0.35, 0.12*math.Max(rY, rZ))
						if fairingTol > stationTol {
							stationTol = fairingTol
						}
					}
				}
			}
		}
		if stationGap > structuralAttachTolM && allowWingParent {
			for j, other := range wings {
				if j == selfIdx || len(other.Sections) < 2 {
					continue
				}
				bb := wingBBox(other)
				for _, pt := range pts {
					if g := pointToBBoxGap(bb, pt); g < stationGap {
						stationGap = g
					}
				}
			}
		}
		if stationGap < minGap {
			minGap = stationGap
		}
		if stationGap <= stationTol {
			attached++
		}
	}
	return minGap, float64(attached) / float64(nStations)
}

func secondaryFuselageAttachment(f model.FuselageSpec, primary model.FuselageSpec, wings []model.WingSpec) (minGap float64, coverage float64) {
	fMinX, fMaxX := fuselageXRange(f)
	const nStations = 9
	minGap = math.Inf(1)
	attached := 0
	for s := 0; s < nStations; s++ {
		u := float64(s) / float64(nStations-1)
		x := fMinX + u*(fMaxX-fMinX)
		cZ, rY, rZ, _ := fuselageEnvelopeAt(f, x)
		y := f.OriginCAD.Y
		samples := [5]math3d.Vec3{
			{X: x, Y: y, Z: cZ},
			{X: x, Y: y, Z: cZ - rZ},
			{X: x, Y: y, Z: cZ + rZ},
			{X: x, Y: y - rY, Z: cZ},
			{X: x, Y: y + rY, Z: cZ},
		}
		stationGap := math.Inf(1)
		for _, pt := range samples {
			if g := pointToFuselageGap(primary, pt); g < stationGap {
				stationGap = g
			}
			for _, w := range wings {
				if len(w.Sections) < 2 {
					continue
				}
				if g := pointToBBoxGap(wingBBox(w), pt); g < stationGap {
					stationGap = g
				}
			}
		}
		if stationGap < minGap {
			minGap = stationGap
		}
		if stationGap <= structuralAttachTolM {
			attached++
		}
	}
	return minGap, float64(attached) / float64(nStations)
}

func nacelleAttachmentGap(n model.NacelleSpec, fuselages []model.FuselageSpec, wings []model.WingSpec) (float64, bool) {
	r := 0.5 * n.MaxDia
	var pts []math3d.Vec3
	for _, u := range []float64{0.0, 0.25, 0.5, 0.75, 1.0} {
		x := n.OriginCAD.X + u*n.Length
		pts = append(pts,
			math3d.Vec3{X: x, Y: n.OriginCAD.Y, Z: n.OriginCAD.Z},
			math3d.Vec3{X: x, Y: n.OriginCAD.Y, Z: n.OriginCAD.Z + r},
			math3d.Vec3{X: x, Y: n.OriginCAD.Y, Z: n.OriginCAD.Z - r},
			math3d.Vec3{X: x, Y: n.OriginCAD.Y - r, Z: n.OriginCAD.Z},
			math3d.Vec3{X: x, Y: n.OriginCAD.Y + r, Z: n.OriginCAD.Z},
		)
	}
	minGap := math.Inf(1)
	for _, f := range fuselages {
		if len(f.Sections) < 2 {
			continue
		}
		for _, pt := range pts {
			if g := pointToFuselageGap(f, pt); g < minGap {
				minGap = g
			}
		}
	}
	if minGap <= structuralAttachTolM {
		return minGap, false
	}

	// Check wing pylon attachment (underwing / overwing nacelles like B747).
	for _, w := range wings {
		if len(w.Sections) < 2 || strings.EqualFold(w.Role, "vstab") {
			continue
		}
		bb := wingBBox(w)
		for _, pt := range pts {
			if g := pointToBBoxGap(bb, pt); g < minGap {
				minGap = g
			}
		}
		// Check if nacelle overlaps wing planform (X, Y) within pylon vertical clearance.
		nacMinX := n.OriginCAD.X
		nacMaxX := n.OriginCAD.X + n.Length
		nacMinY := n.OriginCAD.Y - r
		nacMaxY := n.OriginCAD.Y + r
		xOverlap := nacMaxX >= bb.Min.X-0.5*n.Length && nacMinX <= bb.Max.X+0.5*n.Length
		yOverlap := nacMaxY >= bb.Min.Y && nacMinY <= bb.Max.Y
		if xOverlap && yOverlap {
			var dz float64
			if n.OriginCAD.Z+r < bb.Min.Z {
				dz = bb.Min.Z - (n.OriginCAD.Z + r)
			} else if n.OriginCAD.Z-r > bb.Max.Z {
				dz = (n.OriginCAD.Z - r) - bb.Max.Z
			}
			if dz <= pylonVerticalTolM {
				return dz, true
			}
		}
	}
	return minGap, false
}

func wingAirfoilThicknessRatio(af model.AirfoilSpec) float64 {
	if af.ThickMax > 0 {
		return af.ThickMax
	}
	code := strings.TrimSpace(af.Code)
	if len(code) >= 2 {
		tail := code[len(code)-2:]
		if n, err := strconv.Atoi(tail); err == nil && n > 0 && n <= 40 {
			return float64(n) / 100.0
		}
	}
	return 0.12
}

func hasAnyTag(meta model.AircraftMetadata, needles ...string) bool {
	cls := strings.ToLower(strings.TrimSpace(meta.Classification))
	for _, needle := range needles {
		if strings.Contains(cls, needle) {
			return true
		}
		for _, tag := range meta.Tags {
			if strings.EqualFold(strings.TrimSpace(tag), needle) {
				return true
			}
		}
	}
	return false
}

func componentLabel(id, fallback string) string {
	if s := strings.TrimSpace(id); s != "" {
		return s
	}
	return fallback
}

func vec3Finite(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}
