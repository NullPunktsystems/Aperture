package dfm

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BuildabilityStatus summarizes physical buildability & structural feasibility.
type BuildabilityStatus string

const (
	StatusBuildable   BuildabilityStatus = "BUILDABLE"
	StatusWarnings    BuildabilityStatus = "WARNINGS"
	StatusUnbuildable BuildabilityStatus = "UNBUILDABLE"
)

//go:embed data/rules.json
var buildabilityThresholdsJSON []byte

type buildabilityThresholds struct {
	StructuralAttachTolM    float64 `json:"structural_attach_tol_m"`
	PylonVerticalTolM       float64 `json:"pylon_vertical_tol_m"`
	MinRootThicknessRatio   float64 `json:"min_root_thickness_ratio"`
	MaxRootThicknessFloorM  float64 `json:"max_root_thickness_floor_m"`
	MinRootThicknessFloorM  float64 `json:"min_root_thickness_floor_m"`
	MaxBuildableAR          float64 `json:"max_buildable_ar"`
	MaxWingSweepDeg         float64 `json:"max_wing_sweep_deg"`
	MinOpenLoopGapDeg       float64 `json:"min_open_loop_gap_deg"`
	CanopyWidthCoverRatio   float64 `json:"canopy_width_cover_ratio"`
	CanopyWidthCoverTolM    float64 `json:"canopy_width_cover_tol_m"`
	CanopySillDropTolM      float64 `json:"canopy_sill_drop_tol_m"`
	CanopySeatingMinOffsetM float64 `json:"canopy_seating_min_offset_m"`
	CanopySeatingMaxOffsetM float64 `json:"canopy_seating_max_offset_m"`
	MinInteriorStationDimM  float64 `json:"min_interior_station_dim_m"`
	CanopyAxialCoverTolM    float64 `json:"canopy_axial_cover_tol_m"`
	CanopyLateralAlignTolM  float64 `json:"canopy_lateral_align_tol_m"`
	FloatingStoreMaxGapM    float64 `json:"floating_store_max_gap_m"`
	PylonSupportProximityM  float64 `json:"pylon_support_proximity_m"`
	OpenApertureAxialMargin float64 `json:"open_aperture_axial_margin_m"`
	OpenApertureDiscFrac    float64 `json:"open_aperture_disc_frac"`
	OpenApertureOuterRoot   float64 `json:"open_aperture_outer_root_frac"`
	OpenApertureMinRadiusM  float64 `json:"open_aperture_min_radius_m"`
}

var thresholds = func() buildabilityThresholds {
	var r buildabilityThresholds
	if err := json.Unmarshal(buildabilityThresholdsJSON, &r); err != nil {
		panic(fmt.Sprintf("dfm: invalid data/rules.json: %v", err))
	}
	return r
}()

// Buildability thresholds, loaded from data/rules.json.
var (
	structuralAttachTolM      = thresholds.StructuralAttachTolM
	pylonVerticalTolM         = thresholds.PylonVerticalTolM
	minRootThicknessRatio     = thresholds.MinRootThicknessRatio
	maxRootThicknessFloor     = thresholds.MaxRootThicknessFloorM
	minRootThicknessFloor     = thresholds.MinRootThicknessFloorM
	maxBuildableAR            = thresholds.MaxBuildableAR
	maxWingSweepRad           = thresholds.MaxWingSweepDeg * math.Pi / 180.0
	minOpenLoopGapDeg         = thresholds.MinOpenLoopGapDeg
	canopyWidthCoverRatio     = thresholds.CanopyWidthCoverRatio
	canopyWidthCoverTolM      = thresholds.CanopyWidthCoverTolM
	canopySillDropTolM        = thresholds.CanopySillDropTolM
	canopySeatingMinOffsetM   = thresholds.CanopySeatingMinOffsetM
	canopySeatingMaxOffsetM   = thresholds.CanopySeatingMaxOffsetM
	minInteriorStationDimM    = thresholds.MinInteriorStationDimM
	canopyAxialCoverTolM      = thresholds.CanopyAxialCoverTolM
	canopyLateralAlignTolM    = thresholds.CanopyLateralAlignTolM
	floatingStoreMaxGapM      = thresholds.FloatingStoreMaxGapM
	pylonSupportProximityM    = thresholds.PylonSupportProximityM
	openApertureAxialMarginM  = thresholds.OpenApertureAxialMargin
	openApertureDiscFrac      = thresholds.OpenApertureDiscFrac
	openApertureOuterRootFrac = thresholds.OpenApertureOuterRoot
	openApertureMinRadiusM    = thresholds.OpenApertureMinRadiusM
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
		if !vec3Finite(f.OriginCAD) || !vec3Finite(f.RotationDeg) || len(f.Sections) < 2 {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, fid, float64(len(f.Sections)), 2, "sections",
				fmt.Sprintf("Fuselage %s has non-finite origin/rotation or fewer than 2 loft sections", fid),
				"Define at least 2 finite fuselage loft stations and finite rotation")
			continue
		}
		if !isFinite(f.ShellThicknessM) || !isFinite(f.SkinThicknessMM) || f.ShellThicknessM < 0 || f.SkinThicknessMM < 0 {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, fid, f.EffectiveWallThicknessMM(), 1.0, "mm",
				fmt.Sprintf("Fuselage %s has non-finite or negative wall/skin thickness", fid),
				"Set a finite positive wall/skin thickness in millimeters (>= 1.0 mm)")
		} else if wallMM := f.EffectiveWallThicknessMM(); wallMM > 0 {
			if wallMM < 1.0 {
				add("BUILD-STRUCT-001", "STRUCTURES", SeverityBlock, fid, wallMM, 1.0, "mm",
					fmt.Sprintf("Fuselage %s wall/skin thickness %.2f mm is below 1.0 mm minimum structural aerospace gauge", fid, wallMM),
					"Increase wall/skin thickness to at least 1.0 mm (typical 1.5–45.0 mm)")
			} else if wallMM > 120.0 {
				add("BUILD-STRUCT-002", "STRUCTURES", SeverityWarning, fid, wallMM, 120.0, "mm",
					fmt.Sprintf("Fuselage %s wall/skin thickness %.1f mm exceeds 120 mm — severe structural weight penalty", fid, wallMM),
					"Reduce wall/skin thickness to a realistic aerospace gauge (1.5–80.0 mm)")
			}
		}
		fusValid := true
		stationOrderErr := false
		badSecIdx := -1
		minX, maxX := math.Inf(1), math.Inf(-1)
		for k, sec := range f.Sections {
			if !isFinite(sec.StationX) || !isFinite(sec.CenterZ) || !isFinite(sec.Width) || !isFinite(sec.Height) ||
				sec.Width < 0 || sec.Height < 0 {
				fusValid = false
				break
			}
			if k > 0 && sec.StationX < f.Sections[k-1].StationX {
				fusValid = false
				stationOrderErr = true
				badSecIdx = k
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
		if stationOrderErr {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, fid,
				f.Sections[badSecIdx].StationX, f.Sections[badSecIdx-1].StationX, "m",
				fmt.Sprintf("Fuselage %s has out-of-order StationX at section %d (%.3f m < %.3f m)",
					fid, badSecIdx, f.Sections[badSecIdx].StationX, f.Sections[badSecIdx-1].StationX),
				"Ensure fuselage section StationX values are non-decreasing from nose to tail")
			continue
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
		isCanopy := f.IsCanopy()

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

	// Rule 2a: Unsealed fuselage cutout, canopy seating gap, and interior pinch checks (BUILD-GEOM-005).
	evaluateFuselageSeamIntegrity(m, primaryIdx, primaryFus, add)

	// Rule 1 & Rule 2 on every wing / tail / stabilizer / canard / winglet.
	validWings := make([]bool, len(m.Geometry.Wings))
	for i, w := range m.Geometry.Wings {
		wid := componentLabel(w.ID, fmt.Sprintf("wing_%d", i))
		if !vec3Finite(w.RotationDeg) {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, wid, 0, 0, "deg",
				fmt.Sprintf("Wing %s has non-finite RotationDeg", wid),
				"Set finite Roll/Pitch/Yaw angles in degrees")
			continue
		}
		if !isFinite(w.SkinThicknessMM) || w.SkinThicknessMM < 0 {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, wid, w.SkinThicknessMM, 1.0, "mm",
				fmt.Sprintf("Wing %s has non-finite or negative skin thickness", wid),
				"Set a finite positive wing skin thickness in millimeters (>= 1.0 mm)")
		} else if skinMM := w.EffectiveSkinThicknessMM(); skinMM > 0 {
			if skinMM < 1.0 {
				add("BUILD-STRUCT-001", "STRUCTURES", SeverityBlock, wid, skinMM, 1.0, "mm",
					fmt.Sprintf("Wing %s skin thickness %.2f mm is below 1.0 mm minimum structural aerospace gauge", wid, skinMM),
					"Increase wing skin thickness to at least 1.0 mm (typical 1.5–25.0 mm)")
			} else if skinMM > 120.0 {
				add("BUILD-STRUCT-002", "STRUCTURES", SeverityWarning, wid, skinMM, 120.0, "mm",
					fmt.Sprintf("Wing %s skin thickness %.1f mm exceeds 120 mm — severe structural weight penalty", wid, skinMM),
					"Reduce wing skin thickness to a realistic aerospace gauge (1.5–80.0 mm)")
			}
		}
		if !validateWingGeometry(w, wid, add) {
			continue
		}
		validWings[i] = true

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

	// Rule 2b: Pairwise wing overlap detection (excluding valid parent-child attachments).
	for i := 0; i < len(m.Geometry.Wings); i++ {
		if !validWings[i] {
			continue
		}
		for j := i + 1; j < len(m.Geometry.Wings); j++ {
			if !validWings[j] {
				continue
			}
			wi, wj := m.Geometry.Wings[i], m.Geometry.Wings[j]
			if wingsOverlap(wi, wj) {
				widI := componentLabel(wi.ID, fmt.Sprintf("wing_%d", i))
				widJ := componentLabel(wj.ID, fmt.Sprintf("wing_%d", j))
				add("BUILD-GEOM-004", "GEOMETRY", SeverityBlock, widJ, 1, 0, "overlap",
					fmt.Sprintf("Duplicate/overlapping lifting surfaces %s and %s intersect in 3D", widI, widJ),
					"Separate overlapping wings/tails or remove duplicate lifting surfaces")
				failingSet[widI] = struct{}{}
			}
		}
	}

	// Rule 2c: Wing/canard/tail slicing through OpenNose intake or OpenAft exhaust apertures (BUILD-GEOM-006).
	evaluateOpenApertureWingClearance(m, validWings, add)

	// Rule 1 & Rule 2 on nacelles.
	for i, n := range m.Geometry.Nacelles {
		nid := componentLabel(n.ID, fmt.Sprintf("nacelle_%d", i))
		if !vec3Finite(n.OriginCAD) || !vec3Finite(n.RotationDeg) || !isFinite(n.Length) || !isFinite(n.MaxDia) ||
			!isFinite(n.InletDia) || !isFinite(n.ExitDia) || n.Length <= 0 || n.MaxDia <= 0 {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, nid, n.Length, 0.01, "m",
				fmt.Sprintf("Nacelle %s has non-finite or non-positive geometry", nid),
				"Set finite positive Length and MaxDia on nacelle")
			continue
		}
		if !isFinite(n.ShellThicknessM) || !isFinite(n.SkinThicknessMM) || n.ShellThicknessM < 0 || n.SkinThicknessMM < 0 {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, nid, n.EffectiveWallThicknessMM(), 1.0, "mm",
				fmt.Sprintf("Nacelle %s has non-finite or negative wall/skin thickness", nid),
				"Set a finite positive nacelle wall thickness in millimeters (>= 1.0 mm)")
		} else if wallMM := n.EffectiveWallThicknessMM(); wallMM > 0 {
			if wallMM < 1.0 {
				add("BUILD-STRUCT-001", "STRUCTURES", SeverityBlock, nid, wallMM, 1.0, "mm",
					fmt.Sprintf("Nacelle %s wall thickness %.2f mm is below 1.0 mm minimum structural aerospace gauge", nid, wallMM),
					"Increase nacelle wall thickness to at least 1.0 mm (typical 1.5–45.0 mm)")
			} else if wallMM > 120.0 {
				add("BUILD-STRUCT-002", "STRUCTURES", SeverityWarning, nid, wallMM, 120.0, "mm",
					fmt.Sprintf("Nacelle %s wall thickness %.1f mm exceeds 120 mm — severe structural weight penalty", nid, wallMM),
					"Reduce nacelle wall thickness to a realistic aerospace gauge (1.5–80.0 mm)")
			}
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
		if len(hw.Items) > 0 {
			evaluateHardwarePlumbingRules(m, hw, add)
			evaluateFloatingExternalStores(m, hw, add)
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
	hwMass := hardwareLayoutMassKg(hw)
	combinedMass := totalMass + hwMass
	if !massInvalid && (!isFinite(combinedMass) || combinedMass <= 0) {
		add("BUILD-AERO-003", "AIRWORTHINESS", SeverityBlock, "mass_budget", combinedMass, 0.1, "kg",
			"Aircraft has zero or non-finite total mass (no positive mass items or hardware)",
			"Define at least one positive mass item or installed hardware item")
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
		if sec.SweepFrac < 0 || sec.SweepFrac > 1 {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, wid, sec.SweepFrac, 1.0, "frac",
				fmt.Sprintf("Wing/tail %s section %d has SweepFrac=%.3f outside [0, 1]", wid, idx, sec.SweepFrac),
				"Set section SweepFrac within [0, 1] (0.0 = LE, 0.25 = c/4)")
			return false
		}
		if math.Abs(sec.SweepRad) >= maxWingSweepRad {
			add("BUILD-GEOM-001", "GEOMETRY", SeverityBlock, wid, math.Abs(sec.SweepRad)*180.0/math.Pi, 85.0, "deg",
				fmt.Sprintf("Wing/tail %s section %d has extreme sweep %.1f deg (must be < 85 deg)", wid, idx, sec.SweepRad*180.0/math.Pi),
				"Keep wing section sweep angle strictly below 85 degrees")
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

	// Compute full span & area for span-scaled spar depth and aspect ratio checks.
	semiSpan := w.Sections[len(w.Sections)-1].SpanY - w.Sections[0].SpanY
	fullSpan := semiSpan
	fullArea := spanArea
	if w.Symmetric {
		fullSpan = 2.0 * semiSpan
		fullArea = 2.0 * spanArea
	}

	// Rule 2: Root spar depth & thickness-to-chord sanity (span-scaled minimum spar depth).
	rootSec := w.Sections[0]
	tc := wingAirfoilThicknessRatio(rootSec.Airfoil)
	rootThickM := tc * rootSec.Chord
	minThickM := math.Min(maxRootThicknessFloor, math.Max(minRootThicknessFloor, 0.004*fullSpan))
	if !isFinite(tc) || tc < minRootThicknessRatio || rootThickM < minThickM {
		add("BUILD-GEOM-002", "STRUCTURES", SeverityBlock, wid, rootThickM*1000.0, minThickM*1000.0, "mm",
			fmt.Sprintf("Impossibly thin root spar on %s: t/c=%.3f, root thickness=%.1f mm (min %.1f mm)", wid, tc, rootThickM*1000.0, minThickM*1000.0),
			fmt.Sprintf("Increase airfoil thickness ratio (>= 2.5%%) and root chord so spar depth >= %.1f mm", minThickM*1000.0))
	}

	// Rule 2: Extreme unbuildable aspect ratio.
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

type wingStrip struct {
	le0, le1 math3d.Vec3
	c0, c1   float64
	ht0, ht1 float64
	ny, nz   float64 // unit thickness normal perpendicular to spanwise axis in YZ
}

func effectiveWingDihedrals(spec model.WingSpec) []float64 {
	dih := make([]float64, len(spec.Sections))
	allZero := true
	for i, sec := range spec.Sections {
		dih[i] = sec.Dihedral
		if math.Abs(sec.Dihedral) >= 1e-9 {
			allZero = false
		}
	}
	role := strings.ToLower(strings.TrimSpace(spec.Role))
	if allZero {
		if role == "vstab" || (role == "vtail" && !spec.Symmetric) {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
			return dih
		}
		if role == "vtail" && spec.Symmetric {
			for i := range dih {
				dih[i] = math.Pi * 0.25
			}
			return dih
		}
	}
	if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}
	if len(dih) == 2 && math.Abs(dih[1]) < 1e-9 && math.Abs(dih[0]) >= 1e-9 {
		dih[1] = dih[0]
	}
	return dih
}

func wingStrips(w model.WingSpec) []wingStrip {
	if len(w.Sections) < 2 {
		return nil
	}
	dihedrals := effectiveWingDihedrals(w)
	n := len(w.Sections)
	les := make([]math3d.Vec3, n)
	hts := make([]float64, n)
	for i, sec := range w.Sections {
		sinD, cosD := math.Sincos(dihedrals[i])
		if i == 0 {
			les[0] = math3d.Vec3{
				X: w.OriginCAD.X,
				Y: w.OriginCAD.Y + sec.SpanY*cosD,
				Z: w.OriginCAD.Z + sec.SpanY*sinD,
			}
		} else {
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			dxLE := ds*math.Tan(sec.SweepRad) + sec.SweepFrac*(prev.Chord-sec.Chord)
			les[i] = math3d.Vec3{
				X: les[i-1].X + dxLE,
				Y: les[i-1].Y + ds*cosD,
				Z: les[i-1].Z + ds*sinD,
			}
		}
		hts[i] = 0.5 * wingAirfoilThicknessRatio(sec.Airfoil) * sec.Chord
	}

	capCount := n - 1
	if w.Symmetric {
		capCount *= 2
	}
	strips := make([]wingStrip, 0, capCount)
	for i := 1; i < n; i++ {
		sinD, cosD := math.Sincos(dihedrals[i])
		st := wingStrip{
			le0: les[i-1],
			le1: les[i],
			c0:  w.Sections[i-1].Chord,
			c1:  w.Sections[i].Chord,
			ht0: hts[i-1],
			ht1: hts[i],
			ny:  -sinD,
			nz:  cosD,
		}
		strips = append(strips, st)
		if w.Symmetric {
			mLE0 := st.le0
			mLE0.Y = -mLE0.Y
			mLE1 := st.le1
			mLE1.Y = -mLE1.Y
			strips = append(strips, wingStrip{
				le0: mLE0,
				le1: mLE1,
				c0:  st.c0,
				c1:  st.c1,
				ht0: st.ht0,
				ht1: st.ht1,
				ny:  sinD,
				nz:  cosD,
			})
		}
	}
	return strips
}

func pointToWingStripGap(st wingStrip, pt math3d.Vec3) float64 {
	dY := st.le1.Y - st.le0.Y
	dZ := st.le1.Z - st.le0.Z
	len2 := dY*dY + dZ*dZ
	t := 0.0
	if len2 > 1e-12 {
		t = ((pt.Y-st.le0.Y)*dY + (pt.Z-st.le0.Z)*dZ) / len2
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
	}
	xLE := st.le0.X + t*(st.le1.X-st.le0.X)
	yC := st.le0.Y + t*(st.le1.Y-st.le0.Y)
	zC := st.le0.Z + t*(st.le1.Z-st.le0.Z)
	chord := st.c0 + t*(st.c1-st.c0)
	halfT := st.ht0 + t*(st.ht1-st.ht0)

	var dx float64
	if pt.X < xLE {
		dx = xLE - pt.X
	} else if pt.X > xLE+chord {
		dx = pt.X - (xLE + chord)
	}

	ry := pt.Y - yC
	rz := pt.Z - zC
	dn := math.Abs(ry*st.ny + rz*st.nz)
	dnExcess := math.Max(0, dn-halfT)
	ds := math.Abs(ry*st.nz - rz*st.ny)
	return math.Sqrt(dx*dx + dnExcess*dnExcess + ds*ds)
}

func pointToWingGap(w model.WingSpec, pt math3d.Vec3) float64 {
	minGap := math.Inf(1)
	for _, st := range wingStrips(w) {
		if g := pointToWingStripGap(st, pt); g < minGap {
			minGap = g
		}
	}
	return minGap
}

func wingsOverlap(a, b model.WingSpec) bool {
	roleA := strings.ToLower(strings.TrimSpace(a.Role))
	roleB := strings.ToLower(strings.TrimSpace(b.Role))
	// Exclude valid parent-child attachments (winglet/lerx) and orthogonal fin/tail intersections.
	if roleA == "winglet" || roleB == "winglet" || roleA == "lerx" || roleB == "lerx" {
		return false
	}
	if (roleA == "vstab") != (roleB == "vstab") {
		return false
	}

	bbA, bbB := wingBBox(a), wingBBox(b)
	if bbA.Max.X < bbB.Min.X || bbB.Max.X < bbA.Min.X ||
		bbA.Max.Y < bbB.Min.Y || bbB.Max.Y < bbA.Min.Y ||
		bbA.Max.Z < bbB.Min.Z || bbB.Max.Z < bbA.Min.Z {
		return false
	}

	stripsA := wingStrips(a)
	stripsB := wingStrips(b)
	for _, sa := range stripsA {
		for _, sb := range stripsB {
			if wingStripsOverlap(sa, sb) {
				return true
			}
		}
	}
	return false
}

func wingStripsOverlap(a, b wingStrip) bool {
	// Require approximately co-planar / parallel strip orientation (|nA . nB| > 0.7).
	if math.Abs(a.ny*b.ny+a.nz*b.nz) < 0.7 {
		return false
	}
	// Project along the dominant spanwise axis (Y for horizontal/dihedral wings, Z for vertical fins).
	useZ := math.Abs(a.le1.Z-a.le0.Z) > math.Abs(a.le1.Y-a.le0.Y)
	var a0, a1, b0, b1 float64
	if useZ {
		a0, a1 = a.le0.Z, a.le1.Z
		b0, b1 = b.le0.Z, b.le1.Z
	} else {
		a0, a1 = a.le0.Y, a.le1.Y
		b0, b1 = b.le0.Y, b.le1.Y
	}
	aMin, aMax := math.Min(a0, a1), math.Max(a0, a1)
	bMin, bMax := math.Min(b0, b1), math.Max(b0, b1)
	spanOverlap := math.Min(aMax, bMax) - math.Max(aMin, bMin)
	minSpan := math.Min(aMax-aMin, bMax-bMin)
	if spanOverlap <= 0.05 || (minSpan > 1e-6 && spanOverlap < 0.10*minSpan) {
		return false
	}

	midS := 0.5 * (math.Max(aMin, bMin) + math.Min(aMax, bMax))
	ta := 0.0
	if math.Abs(a1-a0) > 1e-9 {
		ta = math.Max(0, math.Min(1, (midS-a0)/(a1-a0)))
	}
	tb := 0.0
	if math.Abs(b1-b0) > 1e-9 {
		tb = math.Max(0, math.Min(1, (midS-b0)/(b1-b0)))
	}

	axLE := a.le0.X + ta*(a.le1.X-a.le0.X)
	ac := a.c0 + ta*(a.c1-a.c0)
	bxLE := b.le0.X + tb*(b.le1.X-b.le0.X)
	bc := b.c0 + tb*(b.c1-b.c0)
	chordOverlap := math.Min(axLE+ac, bxLE+bc) - math.Max(axLE, bxLE)
	minChord := math.Min(ac, bc)
	if chordOverlap <= 0.02 || (minChord > 1e-6 && chordOverlap < 0.10*minChord) {
		return false
	}

	ay := a.le0.Y + ta*(a.le1.Y-a.le0.Y)
	az := a.le0.Z + ta*(a.le1.Z-a.le0.Z)
	by := b.le0.Y + tb*(b.le1.Y-b.le0.Y)
	bz := b.le0.Z + tb*(b.le1.Z-b.le0.Z)
	aHT := a.ht0 + ta*(a.ht1-a.ht0)
	bHT := b.ht0 + tb*(b.ht1-b.ht0)
	normDist := math.Abs((by-ay)*a.ny + (bz-az)*a.nz)
	return normDist <= aHT+bHT+0.01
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

	for _, st := range wingStrips(w) {
		dy0, dz0 := st.ht0*st.ny, st.ht0*st.nz
		dy1, dz1 := st.ht1*st.ny, st.ht1*st.nz
		expand(st.le0.X, st.le0.Y-dy0, st.le0.Z-dz0)
		expand(st.le0.X+st.c0, st.le0.Y+dy0, st.le0.Z+dz0)
		expand(st.le0.X, st.le0.Y+dy0, st.le0.Z+dz0)
		expand(st.le0.X+st.c0, st.le0.Y-dy0, st.le0.Z-dz0)
		expand(st.le1.X, st.le1.Y-dy1, st.le1.Z-dz1)
		expand(st.le1.X+st.c1, st.le1.Y+dy1, st.le1.Z+dz1)
		expand(st.le1.X, st.le1.Y+dy1, st.le1.Z+dz1)
		expand(st.le1.X+st.c1, st.le1.Y-dy1, st.le1.Z-dz1)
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
	role := strings.ToLower(strings.TrimSpace(w.Role))
	allowWingParent := role == "winglet" || role == "lerx" || role == "hstab" || role == "vstab" || role == "vtail"

	dihedrals := effectiveWingDihedrals(w)
	sinD, cosD := math.Sincos(dihedrals[0])
	rootY := w.OriginCAD.Y + root.SpanY*cosD
	rootZ := w.OriginCAD.Z + root.SpanY*sinD
	ny, nz := -sinD, cosD

	const nStations = 9
	minGap = math.Inf(1)
	attached := 0
	for s := 0; s < nStations; s++ {
		u := float64(s) / float64(nStations-1)
		x := w.OriginCAD.X + u*root.Chord
		pts := [3]math3d.Vec3{
			{X: x, Y: rootY, Z: rootZ},
			{X: x, Y: rootY - halfT*ny, Z: rootZ - halfT*nz},
			{X: x, Y: rootY + halfT*ny, Z: rootZ + halfT*nz},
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
				for _, pt := range pts {
					if g := pointToWingGap(other, pt); g < stationGap {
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
				if g := pointToWingGap(w, pt); g < stationGap {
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
	afType := strings.ToLower(strings.TrimSpace(af.Type))
	code := strings.TrimSpace(af.Code)
	codeLower := strings.ToLower(code)
	recognized := false
	switch afType {
	case "naca4", "naca5", "naca6", "sc2", "biconvex", "diamond":
		recognized = true
	case "":
		for _, prefix := range []string{"naca", "sc(2)", "sc2", "biconvex", "diamond"} {
			if strings.HasPrefix(codeLower, prefix) {
				recognized = true
				break
			}
		}
	}
	if recognized && len(code) >= 2 {
		tail := code[len(code)-2:]
		if n, err := strconv.Atoi(tail); err == nil && n > 0 && n <= 40 {
			return float64(n) / 100.0
		}
	}
	return 0.12
}

func normalizeTagToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")
	return s
}

func hasAnyTag(meta model.AircraftMetadata, needles ...string) bool {
	cls := normalizeTagToken(meta.Classification)
	for _, needle := range needles {
		n := normalizeTagToken(needle)
		if strings.Contains(cls, n) {
			return true
		}
		for _, tag := range meta.Tags {
			if normalizeTagToken(tag) == n {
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

func evaluateHardwarePlumbingRules(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	plumb := hardware.ComputePropulsionPlumbing(m, hw, 0.85)

	// BUILD-PROP-001: Internal non-electric engine without connected air intake tunnel.
	// BUILD-PROP-004: Restricted intake capture area (<85%) or excessive duct bend (>45 deg).
	for _, t := range plumb.AirTunnels {
		if t.ExternalPod {
			continue
		}
		if !t.Connected {
			add(
				"BUILD-PROP-001",
				"PROPULSION",
				SeverityBlock,
				t.EngineID,
				0,
				1,
				"count",
				fmt.Sprintf("%s: Engine cannot breathe: add an air intake tunnel (e.g. intake_duct_cheek, intake_duct_pitot, or s_duct_dsi_inlet)", t.EngineID),
				"Install an internal air intake tunnel (intake_duct_cheek, intake_duct_pitot, or dsi_s_duct) feeding this engine",
			)
			continue
		}
		if t.AreaRatio < 0.85 || t.DuctBendDeg > 45.0 {
			thrustPenaltyPct := math.Max(0, (1.0-t.ThrustScale)*100.0)
			tsfcIncPct := math.Max(0, (t.TSFCFactor-1.0)*100.0)
			add(
				"BUILD-PROP-004",
				"PROPULSION",
				SeverityWarning,
				t.EngineID,
				t.AreaRatio*100.0,
				85.0,
				"%",
				fmt.Sprintf(
					"Inlet breathing restriction on %s (capture %.0f%% of required, bend %.0f deg): %.1f%% thrust penalty, +%.1f%% TSFC",
					t.EngineID,
					t.AreaRatio*100.0,
					t.DuctBendDeg,
					thrustPenaltyPct,
					tsfcIncPct,
				),
				"Increase intake capture area (>= 85% required) or reduce duct bend angle (<= 45 deg)",
			)
		}
	}

	// BUILD-PROP-002: Internal jet engine exit buried >1.5m forward of fuselage tail with no exhaust duct/shroud.
	for _, ex := range plumb.Exhausts {
		if ex.ExternalPod || ex.Unobstructed || !ex.IsJetEngine {
			continue
		}
		if ex.ExitClearanceM > 1.5 {
			add(
				"BUILD-PROP-002",
				"PROPULSION",
				SeverityBlock,
				ex.EngineID,
				ex.ExitClearanceM,
				1.5,
				"m",
				fmt.Sprintf("%s (%.2f m forward of tail): Engine exhaust trapped inside fuselage: extend engine to tailpipe, add exhaust_tailpipe_shroud, or open aft tailcone", ex.EngineID, ex.ExitClearanceM),
				"Move engine aft within 1.5 m of tailcone or install exhaust_tailpipe_shroud",
			)
		}
	}

	// BUILD-PROP-005: Exhaust heatbeam thermal impingement on downstream structure or hardware.
	// BUILD-PROP-006: Engine-to-exhaust-shroud seal gap > 120 mm leaking hot gas into bay.
	for _, h := range plumb.PlumeHazards {
		if h.Kind == "shroud_gap" {
			add(
				"BUILD-PROP-006",
				"PROPULSION",
				SeverityWarning,
				componentLabel(h.EngineID, "engine"),
				h.GapM*1000.0,
				120.0,
				"mm",
				fmt.Sprintf(
					"%.0f mm gap between %s nozzle and exhaust shroud %s leaks %.0f K gas into bay; mate engine directly into shroud",
					h.GapM*1000.0,
					h.EngineID,
					h.TargetID,
					h.PlumeTempK,
				),
				h.FixHint,
			)
			continue
		}

		sev := SeverityWarning
		impactLabel := "thermal wash"
		if h.MeltsMetal || h.PlumeTempK > h.MaterialLimitK*1.25 {
			sev = SeverityBlock
			impactLabel = "MELTS METAL / structural failure"
		}
		compID := componentLabel(h.TargetID, componentLabel(h.EngineID, "propulsion"))
		add(
			"BUILD-PROP-005",
			"PROPULSION",
			sev,
			compID,
			h.PlumeTempK,
			h.MaterialLimitK,
			"K",
			fmt.Sprintf(
				"Exhaust heatbeam from %s impinges on %s (%s) at impingement_x_m=%.2f m: plume_temp_k=%.0f K > material_limit_k=%.0f K (%s)",
				h.EngineID,
				h.TargetID,
				h.TargetKind,
				h.ImpingementX,
				h.PlumeTempK,
				h.MaterialLimitK,
				impactLabel,
			),
			h.FixHint,
		)
	}

	// BUILD-PROP-003: Non-electric engine installed with zero fuel capacity.
	if plumb.AirBreathingCount > 0 && plumb.TotalFuelCapacityKg <= 0 {
		add(
			"BUILD-PROP-003",
			"PROPULSION",
			SeverityBlock,
			"fuel_system",
			0,
			1,
			"kg",
			"Fuel starvation: install an internal fuselage or wingbox fuel tank",
			"Install fuselage_conformal_tank or wingbox_integral_tank with positive fuel capacity",
		)
	}

	// BUILD-FUEL-001: Fuel burn CG travel exceeds 8% MAC.
	if plumb.TotalFuelCapacityKg > 0 && isFinite(m.Ref.CRef) && m.Ref.CRef > 0.1 {
		massRep := hardware.ComputeBuiltUpMass(m, hw, "")
		cgShiftMACPct := (massRep.CGShiftM / m.Ref.CRef) * 100.0
		if isFinite(cgShiftMACPct) && cgShiftMACPct > 8.0 {
			add(
				"BUILD-FUEL-001",
				"STABILITY",
				SeverityWarning,
				"cg_envelope",
				cgShiftMACPct,
				8.0,
				"%MAC",
				fmt.Sprintf("Fuel burn CG travel %.1f%% MAC (%.2f m) exceeds 8%% MAC stability limit", cgShiftMACPct, massRep.CGShiftM),
				"Move fuel tanks closer to aircraft CG / wingbox to keep fuel-burn CG travel <= 8% MAC",
			)
		}
	}

	// BUILD-SYS-002: Primary control surfaces defined with zero flight-control actuators installed.
	if len(m.Geometry.Controls) > 0 && !hasFlightControlActuator(hw) {
		add(
			"BUILD-SYS-002",
			"SYSTEMS",
			SeverityWarning,
			"flight_controls",
			0,
			1,
			"count",
			fmt.Sprintf("%d aerodynamic control surfaces defined with zero flight-control actuators installed", len(m.Geometry.Controls)),
			"Install ATA 27 flight-control actuators (e.g. actuator_eha_moog, actuator_hyd_servo, or actuator_volz_da30)",
		)
	}
}

func hasFlightControlActuator(hw *hardware.HardwareLayout) bool {
	if hw == nil {
		return false
	}
	for _, it := range hw.Items {
		if e, ok := hardware.Lookup(it.CatalogID); ok && e.StoreType == "flight_control_actuator" {
			return true
		}
		s := strings.ToLower(it.CatalogID + " " + it.ID + " " + it.Name)
		if strings.Contains(s, "actuator") {
			return true
		}
	}
	return false
}

func evaluateFloatingExternalStores(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	if m == nil || hw == nil || (len(m.Geometry.Wings) == 0 && len(m.Geometry.Fuselages) == 0) {
		return
	}

	pylonBoxes := make([]math3d.BBox3, 0)
	for _, it := range hw.Items {
		if !isPylonOrRailHardware(it) {
			continue
		}
		pylonBoxes = append(pylonBoxes, it.RotatedAABB()...)
	}

	for _, it := range hw.Items {
		if it.Mount != hardware.MountExternal || isPylonOrRailHardware(it) || !isExternalSuspendedStore(it) {
			continue
		}
		centers := it.InstanceCenters()
		boxes := it.RotatedAABB()
		for bi, bb := range boxes {
			c := centers[bi]
			topPt := math3d.Vec3{X: c.X, Y: c.Y, Z: bb.Max.Z}

			minOMLGap := math.Inf(1)
			for _, w := range m.Geometry.Wings {
				if g := pointToWingGap(w, topPt); g < minOMLGap {
					minOMLGap = g
				}
			}
			for _, f := range m.Geometry.Fuselages {
				if g := pointToFuselageGap(f, topPt); g < minOMLGap {
					minOMLGap = g
				}
			}
			if !isFinite(minOMLGap) || minOMLGap <= floatingStoreMaxGapM {
				continue
			}

			supported := false
			for _, pbb := range pylonBoxes {
				if bboxToBBoxGap(bb, pbb) <= pylonSupportProximityM {
					supported = true
					break
				}
			}
			if supported {
				continue
			}

			compID := componentLabel(it.ID, it.CatalogID)
			add(
				"BUILD-HW-004",
				"HARDWARE",
				SeverityWarning,
				compID,
				minOMLGap*1000.0,
				floatingStoreMaxGapM*1000.0,
				"mm",
				fmt.Sprintf(
					"External store %s floats %.0f mm below nearest wing/fuselage OML with no pylon/rail/rack within %.0f mm",
					compID,
					minOMLGap*1000.0,
					pylonSupportProximityM*1000.0,
				),
				"Mount a wing_pylon_launcher or lau128_rail above the store to structurally attach it to the wing or fuselage",
			)
			break
		}
	}
}

func isPylonOrRailHardware(it hardware.HardwareItem) bool {
	if e, ok := hardware.Lookup(it.CatalogID); ok {
		st := strings.ToLower(e.StoreType)
		if st == "pylon" || st == "missile_rail" || st == "rack" || st == "bomb_rack" {
			return true
		}
	}
	s := strings.ToLower(it.CatalogID + " " + it.ID + " " + it.Name)
	return strings.Contains(s, "pylon") || strings.Contains(s, "rail") ||
		strings.Contains(s, "lau128") || strings.Contains(s, "lau129") ||
		strings.Contains(s, "bru61") || strings.Contains(s, "rack")
}

func isExternalSuspendedStore(it hardware.HardwareItem) bool {
	switch it.Category {
	case hardware.CategoryWeapons, hardware.CategoryFuel, hardware.CategoryAvionics:
		return true
	default:
		return false
	}
}

func hardwareInstanceBBox(it hardware.HardwareItem, c math3d.Vec3) math3d.BBox3 {
	half := math3d.Vec3{
		X: 0.5 * math.Max(it.LengthM, 0),
		Y: 0.5 * math.Max(it.WidthM, 0),
		Z: 0.5 * math.Max(it.HeightM, 0),
	}
	return model.RotatedBBoxEulerDeg(c, half, it.RotationDeg)
}

func bboxToBBoxGap(a, b math3d.BBox3) float64 {
	dx := math.Max(0, math.Max(a.Min.X-b.Max.X, b.Min.X-a.Max.X))
	dy := math.Max(0, math.Max(a.Min.Y-b.Max.Y, b.Min.Y-a.Max.Y))
	dz := math.Max(0, math.Max(a.Min.Z-b.Max.Z, b.Min.Z-a.Max.Z))
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func hardwareLayoutMassKg(hw *hardware.HardwareLayout) float64 {
	if hw == nil {
		return 0
	}
	fuelFrac := hw.FuelFraction
	if !isFinite(fuelFrac) || fuelFrac < 0 {
		fuelFrac = 0
	} else if fuelFrac > 1 {
		fuelFrac = 1
	}
	var total float64
	for _, it := range hw.Items {
		mult := float64(it.InstanceCount())
		if isFinite(it.DryMassKg) && it.DryMassKg > 0 {
			total += it.DryMassKg * mult
		}
		if isFinite(it.FuelCapacityKg) && it.FuelCapacityKg > 0 {
			total += it.FuelCapacityKg * fuelFrac * mult
		}
	}
	return total
}

func vec3Finite(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

func evaluateFuselageSeamIntegrity(
	m *model.AircraftModel,
	primaryIdx int,
	primaryFus *model.FuselageSpec,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	canopies := make([]model.FuselageSpec, 0)
	for _, f := range m.Geometry.Fuselages {
		if f.IsCanopy() && vec3Finite(f.OriginCAD) && len(f.Sections) >= 2 {
			canopies = append(canopies, f)
		}
	}

	for i, f := range m.Geometry.Fuselages {
		if !vec3Finite(f.OriginCAD) || len(f.Sections) < 2 {
			continue
		}
		fid := componentLabel(f.ID, fmt.Sprintf("fuselage_%d", i))

		checkFuselageInteriorPinch(f, fid, add)

		if f.IsCanopy() {
			if i != primaryIdx && primaryFus != nil {
				checkCanopySeatingGap(f, fid, *primaryFus, add)
			}
			continue
		}

		checkOpenLoopCutoutCoverage(f, fid, canopies, add)
	}
}

func checkFuselageInteriorPinch(
	f model.FuselageSpec,
	fid string,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	for k := 1; k < len(f.Sections)-1; k++ {
		sec := f.Sections[k]
		if !isFinite(sec.StationX) || !isFinite(sec.Width) || !isFinite(sec.Height) {
			continue
		}
		w, h := effectiveSectionDims(sec)
		if w <= minInteriorStationDimM || h <= minInteriorStationDimM {
			minDimMM := math.Min(w, h) * 1000.0
			add(
				"BUILD-GEOM-005",
				"GEOMETRY",
				SeverityBlock,
				fid,
				minDimMM,
				minInteriorStationDimM*1000.0,
				"mm",
				fmt.Sprintf(
					"Fuselage %s interior station %d (X=%.2f m) is pinched/collapsed (W=%.1f mm, H=%.1f mm <= 5.0 mm)",
					fid,
					k,
					f.OriginCAD.X+sec.StationX,
					w*1000.0,
					h*1000.0,
				),
				fmt.Sprintf(
					"Increase interior station %d Width and Height above 0.005 m (5 mm) or remove collapsed station",
					k,
				),
			)
			return
		}
	}
}

func checkCanopySeatingGap(
	canopy model.FuselageSpec,
	fid string,
	primary model.FuselageSpec,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	cMinX, cMaxX := fuselageXRange(canopy)
	midX := 0.5 * (cMinX + cMaxX)
	canopyBaseZ, _, _, _ := fuselageEnvelopeAt(canopy, midX)
	pCZ, _, pRZ, _ := fuselageEnvelopeAt(primary, midX)
	primarySpineZ := pCZ + pRZ
	seatingOffset := canopyBaseZ - primarySpineZ
	if !isFinite(seatingOffset) {
		return
	}
	if seatingOffset > canopySeatingMaxOffsetM {
		add(
			"BUILD-GEOM-005",
			"GEOMETRY",
			SeverityBlock,
			fid,
			seatingOffset*1000.0,
			canopySeatingMaxOffsetM*1000.0,
			"mm",
			fmt.Sprintf(
				"Floating canopy %s base sill (Z=%.3f m) sits %.0f mm above primary fuselage spine (Z=%.3f m) at X=%.2f m",
				fid,
				canopyBaseZ,
				seatingOffset*1000.0,
				primarySpineZ,
				midX,
			),
			fmt.Sprintf(
				"Lower canopy %s OriginCAD.Z/CenterZ by %.3f m so base sill sits within [-0.35, +0.10] m of primary spine (Z=%.3f m)",
				fid,
				seatingOffset,
				primarySpineZ,
			),
		)
		return
	}
	if seatingOffset < canopySeatingMinOffsetM {
		add(
			"BUILD-GEOM-005",
			"GEOMETRY",
			SeverityBlock,
			fid,
			seatingOffset*1000.0,
			canopySeatingMinOffsetM*1000.0,
			"mm",
			fmt.Sprintf(
				"Canopy %s base sill (Z=%.3f m) is sunk %.0f mm below primary fuselage spine (Z=%.3f m) at X=%.2f m",
				fid,
				canopyBaseZ,
				-seatingOffset*1000.0,
				primarySpineZ,
				midX,
			),
			fmt.Sprintf(
				"Raise canopy %s OriginCAD.Z/CenterZ by %.3f m so base sill sits within [-0.35, +0.10] m of primary spine (Z=%.3f m)",
				fid,
				-seatingOffset-0.10,
				primarySpineZ,
			),
		)
	}
}

func checkOpenLoopCutoutCoverage(
	f model.FuselageSpec,
	fid string,
	canopies []model.FuselageSpec,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	for k, sec := range f.Sections {
		open, startDeg, endDeg := f.EffectiveOpenArc(sec)
		if !open {
			continue
		}
		if !isFinite(startDeg) || !isFinite(endDeg) {
			add(
				"BUILD-GEOM-005",
				"GEOMETRY",
				SeverityBlock,
				fid,
				0,
				1,
				"deg",
				fmt.Sprintf("Fuselage %s station %d has non-finite open_arc_start_deg/end_deg", fid, k),
				"Set finite open_arc_start_deg and open_arc_end_deg values",
			)
			return
		}
		effW, effH := effectiveSectionDims(sec)
		if sec.Shape == "point" || effW <= minInteriorStationDimM || effH <= minInteriorStationDimM {
			continue
		}
		gapDeg := 360.0 - (endDeg - startDeg)
		if !isFinite(gapDeg) {
			add(
				"BUILD-GEOM-005",
				"GEOMETRY",
				SeverityBlock,
				fid,
				0,
				1,
				"deg",
				fmt.Sprintf("Fuselage %s station %d has invalid open-loop angular gap", fid, k),
				"Set valid open_arc_start_deg and open_arc_end_deg values",
			)
			return
		}
		if gapDeg <= minOpenLoopGapDeg {
			continue
		}

		xWorld := f.OriginCAD.X + sec.StationX
		yStart, zStart, yEnd, zEnd := fuselageOpenRimPoints(sec, startDeg, endDeg)
		zRimStart := f.OriginCAD.Z + sec.CenterZ + zStart
		zRimEnd := f.OriginCAD.Z + sec.CenterZ + zEnd
		zRimMin := math.Min(zRimStart, zRimEnd)
		yRimAbs := math.Max(math.Abs(yStart), math.Abs(yEnd))
		openingW := math.Max(math.Abs(yEnd-yStart), 2.0*yRimAbs)

		sealed := false
		hasCanopyAtX := false
		bestCanopyW := 0.0
		bestSillDrop := math.Inf(1)

		for _, c := range canopies {
			cMinX, cMaxX := fuselageXRange(c)
			if xWorld < cMinX-canopyAxialCoverTolM || xWorld > cMaxX+canopyAxialCoverTolM {
				continue
			}
			if math.Abs(c.OriginCAD.Y-f.OriginCAD.Y) > canopyLateralAlignTolM {
				continue
			}
			canopyBaseZ, cRY, _, _ := fuselageEnvelopeAt(c, xWorld)
			if !isFinite(canopyBaseZ) || !isFinite(cRY) {
				continue
			}
			hasCanopyAtX = true
			canopyW := 2.0 * cRY
			sillDrop := canopyBaseZ - zRimMin
			widthCovered := canopyW >= canopyWidthCoverRatio*openingW || (openingW-canopyW) <= canopyWidthCoverTolM
			sillCovered := sillDrop <= canopySillDropTolM
			if widthCovered && sillCovered {
				sealed = true
				break
			}
			if sillDrop < bestSillDrop {
				bestSillDrop = sillDrop
				bestCanopyW = canopyW
			}
		}

		if sealed {
			continue
		}

		if !hasCanopyAtX {
			add(
				"BUILD-GEOM-005",
				"GEOMETRY",
				SeverityBlock,
				fid,
				gapDeg,
				minOpenLoopGapDeg,
				"deg",
				fmt.Sprintf(
					"Unsealed open-loop cutout on fuselage %s station %d (X=%.2f m, gap=%.0f deg, openingW=%.2f m) has no canopy covering it",
					fid,
					k,
					xWorld,
					gapDeg,
					openingW,
				),
				fmt.Sprintf(
					"Add a canopy/cockpit fairing covering X=%.2f m (width >= %.2f m) or disable open_loop on station %d",
					xWorld,
					canopyWidthCoverRatio*openingW,
					k,
				),
			)
			return
		}

		var measMM, limMM float64
		var msg string
		if bestSillDrop > canopySillDropTolM {
			measMM = bestSillDrop * 1000.0
			limMM = canopySillDropTolM * 1000.0
			msg = fmt.Sprintf(
				"Unsealed open-loop cheek/sill cutout on fuselage %s station %d (X=%.2f m, arc %.0f..%.0f deg): openingW=%.2f m vs canopyW=%.2f m, rim drops %.0f mm below canopy sill",
				fid,
				k,
				xWorld,
				startDeg,
				endDeg,
				openingW,
				bestCanopyW,
				measMM,
			)
		} else {
			widthShortfallM := math.Max(0, openingW-bestCanopyW)
			maxAllowedShortfallM := math.Max(canopyWidthCoverTolM, (1.0-canopyWidthCoverRatio)*openingW)
			measMM = widthShortfallM * 1000.0
			limMM = maxAllowedShortfallM * 1000.0
			msg = fmt.Sprintf(
				"Unsealed open-loop cutout on fuselage %s station %d (X=%.2f m, arc %.0f..%.0f deg): openingW=%.2f m exceeds canopyW=%.2f m by %.0f mm (max %.0f mm)",
				fid,
				k,
				xWorld,
				startDeg,
				endDeg,
				openingW,
				bestCanopyW,
				measMM,
				limMM,
			)
		}
		add(
			"BUILD-GEOM-005",
			"GEOMETRY",
			SeverityBlock,
			fid,
			measMM,
			limMM,
			"mm",
			msg,
			"Narrow open_arc_start_deg/end_deg to stay inside canopy sill (e.g. 128..412 deg) or widen/lower canopy",
		)
		return
	}
}

func effectiveSectionDims(sec model.FuselageSection) (width, height float64) {
	width, height = sec.Width, sec.Height
	if len(sec.ContourYZ) >= 3 && (width <= 0 || height <= 0) {
		minY, maxY := math.Inf(1), math.Inf(-1)
		minZ, maxZ := math.Inf(1), math.Inf(-1)
		for _, pt := range sec.ContourYZ {
			if !isFinite(pt[0]) || !isFinite(pt[1]) {
				continue
			}
			if pt[0] < minY {
				minY = pt[0]
			}
			if pt[0] > maxY {
				maxY = pt[0]
			}
			if pt[1] < minZ {
				minZ = pt[1]
			}
			if pt[1] > maxZ {
				maxZ = pt[1]
			}
		}
		if width <= 0 && isFinite(maxY-minY) {
			width = maxY - minY
		}
		if height <= 0 && isFinite(maxZ-minZ) {
			height = maxZ - minZ
		}
	}
	return width, height
}

func fuselageOpenRimPoints(sec model.FuselageSection, startDeg, endDeg float64) (yStart, zStart, yEnd, zEnd float64) {
	if len(sec.ContourYZ) >= 3 {
		p0 := sec.ContourYZ[0]
		pN := sec.ContourYZ[len(sec.ContourYZ)-1]
		return p0[0], p0[1], pN[0], pN[1]
	}
	yStart, zStart = fuselageSectionRimPoint(sec, startDeg)
	yEnd, zEnd = fuselageSectionRimPoint(sec, endDeg)
	return yStart, zStart, yEnd, zEnd
}

func fuselageSectionRimPoint(sec model.FuselageSection, deg float64) (y, z float64) {
	a := 0.5 * sec.Width
	b := 0.5 * sec.Height
	if sec.Shape == "point" || a <= 1e-12 || b <= 1e-12 {
		return 0, 0
	}
	rad := deg * math.Pi / 180.0
	ct, st := math.Cos(rad), math.Sin(rad)
	if sec.Shape == "chine" {
		k := sec.ExpTop
		if st < 0 {
			k = sec.ExpBot
		}
		if k <= 0 {
			k = 2.0
		}
		k = math.Max(1.0, k)
		mag := math.Max(0, 1.0-math.Pow(math.Abs(ct), k))
		if st < 0 {
			return a * ct, -b * mag
		}
		return a * ct, b * mag
	}
	exp := sec.ExpTop
	if st < 0 {
		exp = sec.ExpBot
	}
	if exp <= 0 {
		exp = 2.0
	}
	inv := 2.0 / exp
	return a * signPow(ct, inv), b * signPow(st, inv)
}

func evaluateOpenApertureWingClearance(
	m *model.AircraftModel,
	validWings []bool,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	type openMouth struct {
		label string
		sec   model.FuselageSection
	}

	for fi, f := range m.Geometry.Fuselages {
		if (!f.OpenNose && !f.OpenAft) || !vec3Finite(f.OriginCAD) || len(f.Sections) < 2 {
			continue
		}
		fid := componentLabel(f.ID, fmt.Sprintf("fuselage_%d", fi))
		var mouths []openMouth
		if f.OpenNose {
			mouths = append(mouths, openMouth{label: "open intake mouth (OpenNose)", sec: f.Sections[0]})
		}
		if f.OpenAft {
			mouths = append(mouths, openMouth{label: "open exhaust mouth (OpenAft)", sec: f.Sections[len(f.Sections)-1]})
		}

		for _, mouth := range mouths {
			effW, effH := effectiveSectionDims(mouth.sec)
			halfW := 0.5 * effW
			halfH := 0.5 * effH
			if !isFinite(halfW) || !isFinite(halfH) || halfW <= openApertureMinRadiusM || halfH <= openApertureMinRadiusM {
				continue
			}
			xLip := f.OriginCAD.X + mouth.sec.StationX
			yC := f.OriginCAD.Y
			zC := f.OriginCAD.Z + mouth.sec.CenterZ
			if !isFinite(xLip) || !isFinite(yC) || !isFinite(zC) {
				continue
			}

			for wi, w := range m.Geometry.Wings {
				if wi >= len(validWings) || !validWings[wi] {
					continue
				}
				bb := wingBBox(w)
				if bb.Max.X < xLip-openApertureAxialMarginM || bb.Min.X > xLip+openApertureAxialMarginM ||
					bb.Max.Y < yC-openApertureDiscFrac*halfW || bb.Min.Y > yC+openApertureDiscFrac*halfW ||
					bb.Max.Z < zC-openApertureDiscFrac*halfH || bb.Min.Z > zC+openApertureDiscFrac*halfH {
					continue
				}

				minRNorm := math.Inf(1)
				for _, st := range wingStrips(w) {
					dRootY := math.Abs(st.le0.Y - yC)
					dTipY := math.Abs(st.le1.Y - yC)
					if dRootY >= openApertureOuterRootFrac*halfW && dTipY >= dRootY-1e-6 &&
						(st.le0.Y-yC)*(st.le1.Y-yC) >= 0 {
						continue
					}

					const nSamples = 25
					for s := 0; s < nSamples; s++ {
						t := float64(s) / float64(nSamples-1)
						xLE := st.le0.X + t*(st.le1.X-st.le0.X)
						chord := st.c0 + t*(st.c1-st.c0)
						if xLE+chord < xLip-openApertureAxialMarginM || xLE > xLip+openApertureAxialMarginM {
							continue
						}
						sy := st.le0.Y + t*(st.le1.Y-st.le0.Y)
						sz := st.le0.Z + t*(st.le1.Z-st.le0.Z)
						ht := st.ht0 + t*(st.ht1-st.ht0)
						pts := [3][2]float64{
							{sy, sz},
							{sy + ht*st.ny, sz + ht*st.nz},
							{sy - ht*st.ny, sz - ht*st.nz},
						}
						for _, pt := range pts {
							rNorm := math.Hypot((pt[0]-yC)/halfW, (pt[1]-zC)/halfH)
							if rNorm < minRNorm {
								minRNorm = rNorm
							}
						}
					}
				}

				if minRNorm <= openApertureDiscFrac {
					wid := componentLabel(w.ID, fmt.Sprintf("wing_%d", wi))
					add(
						"BUILD-GEOM-006",
						"GEOMETRY",
						SeverityBlock,
						wid,
						minRNorm*100.0,
						openApertureDiscFrac*100.0,
						"%radius",
						fmt.Sprintf(
							"Lifting surface %s slices through %s of %s at X=%.2f m (penetrates to %.0f%% of aperture radius <= %.0f%%)",
							wid,
							mouth.label,
							fid,
							xLip,
							minRNorm*100.0,
							openApertureDiscFrac*100.0,
						),
						fmt.Sprintf(
							"Shift %s axially clear of X=%.2f m (+/-%.2f m) or start its root outside nacelle radius >= %.2f m",
							wid,
							xLip,
							openApertureAxialMarginM,
							openApertureOuterRootFrac*halfW,
						),
					)
				}
			}
		}
	}
}

func signPow(v, exp float64) float64 {
	if v == 0 {
		return 0
	}
	p := math.Pow(math.Abs(v), exp)
	if v < 0 {
		return -p
	}
	return p
}
