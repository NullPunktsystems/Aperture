package dfm

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"sort"
	"strings"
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
