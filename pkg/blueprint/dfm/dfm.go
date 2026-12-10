// Package dfm implements Aperture's 24-rule Design for Manufacturability (DFM)
// Release Gate validator (DFM-001 through DFM-024). Any HARD_BLOCK violation
// prevents PRODUCTION_RELEASE until resolved or explicitly waived to PROTOTYPE_WAIVER.
package dfm

import (
	"fmt"

	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/math3d"
)

// Severity classifies DFM findings as release-blocking or advisory.
type Severity string

const (
	SeverityHardBlock Severity = "HARD_BLOCK"
	SeverityWarning   Severity = "WARNING"
)

// Finding records a single DFM violation with 2D sheet & 3D CAD anchors.
type Finding struct {
	RuleID          string      `json:"rule_id"`
	Category        string      `json:"category"`
	Severity        Severity    `json:"severity"`
	PartNumber      string      `json:"part_number"`
	SheetID         string      `json:"sheet_id,omitempty"`
	SheetPosMM      math3d.Vec2 `json:"sheet_pos_mm,omitempty"`
	WorldPosM       math3d.Vec3 `json:"world_pos_m,omitempty"`
	MeasuredValue   float64     `json:"measured_value"`
	LimitValue      float64     `json:"limit_value"`
	Units           string      `json:"units"`
	Message         string      `json:"message"`
	RemediationHint string      `json:"remediation_hint"`
}

// AuditInput aggregates all manufacturing metrics checked by DFM-001..024.
type AuditInput struct {
	PartNumber            string
	MaterialSpec          string
	ThicknessMM           float64
	InsideBendRadiusMM    float64
	FlangeLengthMM        float64
	HasBendRelief         bool
	HoleToBendDistMM      float64
	FastenerDiaMM         float64
	FastenerEdgeDistMM    float64
	FastenerPitchMM       float64
	ToolAccessClear       bool
	CountersinkDepthMM    float64
	SkinThicknessMM       float64
	IsCompositeFastener   bool
	PocketCornerRadiusMM  float64
	MinCutterRadiusMM     float64
	PocketDepthRatio      float64
	MinWallThicknessMM    float64
	HasImpossibleUndercut bool
	PlyDropOffRatio       float64 // dt/ds (must be <= 0.05 for 1:20)
	MinPlyAreaMM2         float64
	DrapingShearDeg       float64
	CoreChamferDeg        float64
	TrailingEdgeThickMM   float64
	IsCompositeTE         bool
	MaxBRepGapM           float64
	StaticClashMM         float64
	KinematicClashMM      float64
	MinStructuralMoS      float64
	TubeBendRatioRD       float64
	FuelElecSepMM         float64
	PitotCleanRadiusMM    float64
	Has321ToolingHoles    bool
	SheetTextOverlaps     int
	MaxBuyToFlyRatio      float64
}

// DefaultCleanAuditInput returns a fully compliant production-ready AuditInput
// (zero violations across all 24 DFM rules).
func DefaultCleanAuditInput(partNumber, materialSpec string) AuditInput {
	if materialSpec == "" {
		materialSpec = "AL 7075-T6"
	}
	return AuditInput{
		PartNumber:           partNumber,
		MaterialSpec:         materialSpec,
		ThicknessMM:          2.0,
		InsideBendRadiusMM:   8.5, // >= 4.0*2.0
		FlangeLengthMM:       20.0,
		HasBendRelief:        true,
		HoleToBendDistMM:     14.0,
		FastenerDiaMM:        4.7625,
		FastenerEdgeDistMM:   10.5, // >= 2.0D
		FastenerPitchMM:      24.0, // 5.0D in [4D, 8D]
		ToolAccessClear:      true,
		CountersinkDepthMM:   1.0,
		SkinThicknessMM:      2.0, // 1.0 <= 0.70*2.0
		PocketCornerRadiusMM: 4.0,
		MinCutterRadiusMM:    3.0,
		PocketDepthRatio:     3.5,
		MinWallThicknessMM:   1.5,
		PlyDropOffRatio:      0.04, // 1:25 <= 1:20
		MinPlyAreaMM2:        2500.0,
		DrapingShearDeg:      8.0,
		CoreChamferDeg:       25.0,
		TrailingEdgeThickMM:  1.0,
		MaxBRepGapM:          1e-7,
		StaticClashMM:        0.0,
		KinematicClashMM:     0.0,
		MinStructuralMoS:     0.25,
		TubeBendRatioRD:      3.5,
		FuelElecSepMM:        65.0,
		PitotCleanRadiusMM:   180.0,
		Has321ToolingHoles:   true,
		SheetTextOverlaps:    0,
		MaxBuyToFlyRatio:     6.5,
	}
}

// Report summarizes the outcome of the 24-rule DFM Release Gate.
type Report struct {
	Passed        bool                    `json:"passed"`
	ReleaseStatus standards.ReleaseStatus `json:"release_status"`
	HardBlocks    int                     `json:"hard_blocks"`
	Warnings      int                     `json:"warnings"`
	RulesChecked  int                     `json:"rules_checked"`
	Findings      []Finding               `json:"findings,omitempty"`
}

// Validate evaluates all 24 DFM rules (DFM-001 through DFM-024) deterministically.
func Validate(in AuditInput, allowPrototypeWaiver bool) Report {
	alloy := standards.LookupAlloy(in.MaterialSpec)
	var findings []Finding
	add := func(id, cat string, sev Severity, meas, lim float64, unit, msg, hint string) {
		findings = append(findings, Finding{
			RuleID: id, Category: cat, Severity: sev, PartNumber: in.PartNumber,
			MeasuredValue: meas, LimitValue: lim, Units: unit, Message: msg, RemediationHint: hint,
		})
	}

	// DFM-001: Minimum inside bend radius.
	minR := alloy.MinBendRatio * in.ThicknessMM
	if in.InsideBendRadiusMM < minR-1e-6 {
		add("DFM-001", "SHEET_METAL", SeverityHardBlock, in.InsideBendRadiusMM, minR, "mm",
			fmt.Sprintf("Bend radius %.2fmm < min %.2fmm for %s", in.InsideBendRadiusMM, minR, alloy.Alloy),
			"Increase inside bend radius or switch to a more formable temper")
	}
	// DFM-002: Minimum flange length >= 4t + R_in.
	minFlange := 4.0*in.ThicknessMM + in.InsideBendRadiusMM
	if in.FlangeLengthMM < minFlange-1e-6 {
		add("DFM-002", "SHEET_METAL", SeverityHardBlock, in.FlangeLengthMM, minFlange, "mm",
			"Flange length below press-brake minimum 4t + R_in", "Extend flange length")
	}
	// DFM-003: Bend relief notch.
	if !in.HasBendRelief {
		add("DFM-003", "SHEET_METAL", SeverityHardBlock, 0, 1, "bool",
			"Missing bend relief notch at flange intersection", "Add rectangular/obround relief (w>=t, d>=R+t)")
	}
	// DFM-004: Hole-to-bend distance >= 2t + R_in.
	minH2B := 2.0*in.ThicknessMM + in.InsideBendRadiusMM
	if in.HoleToBendDistMM < minH2B-1e-6 {
		add("DFM-004", "SHEET_METAL", SeverityHardBlock, in.HoleToBendDistMM, minH2B, "mm",
			"Hole too close to bend tangent (distortion risk)", "Shift hole away from bend line")
	}
	// DFM-005: Fastener edge distance (>= 2.0D metal / >= 3.0D composite).
	edgeMult := 2.0
	if in.IsCompositeFastener {
		edgeMult = 3.0
	}
	minEdge := edgeMult * in.FastenerDiaMM
	if in.FastenerEdgeDistMM < minEdge-1e-6 {
		add("DFM-005", "FASTENERS", SeverityHardBlock, in.FastenerEdgeDistMM, minEdge, "mm",
			fmt.Sprintf("Fastener edge distance %.2fmm < %.1fD (%.2fmm)", in.FastenerEdgeDistMM, edgeMult, minEdge),
			"Increase flange width or reduce fastener diameter")
	}
	// DFM-006: Fastener pitch in [4.0D, 8.0D].
	if in.FastenerPitchMM < 4.0*in.FastenerDiaMM-1e-6 || in.FastenerPitchMM > 8.0*in.FastenerDiaMM+1e-6 {
		add("DFM-006", "FASTENERS", SeverityHardBlock, in.FastenerPitchMM, 4.0*in.FastenerDiaMM, "mm",
			"Fastener pitch outside aerospace [4.0D, 8.0D] envelope", "Adjust fastener spacing")
	}
	// DFM-007: Tool-access clearance.
	if !in.ToolAccessClear {
		add("DFM-007", "FASTENERS", SeverityHardBlock, 0, 1, "bool",
			"Wrench / bucking-bar tool-access clash detected", "Relocate fastener or switch to CherryMAX blind fastener")
	}
	// DFM-008: Countersink depth <= 0.70*t_skin.
	maxCSK := 0.70 * in.SkinThicknessMM
	if in.CountersinkDepthMM > maxCSK+1e-6 {
		add("DFM-008", "FASTENERS", SeverityHardBlock, in.CountersinkDepthMM, maxCSK, "mm",
			"Countersink knife-edge exceeds 70% of skin gauge", "Thicken skin, dimple, or use reduced-head flush fastener")
	}
	// DFM-009: CNC pocket corner radius & aspect ratio.
	if in.PocketCornerRadiusMM < in.MinCutterRadiusMM-1e-6 || in.PocketDepthRatio > 6.0+1e-6 {
		add("DFM-009", "CNC", SeverityHardBlock, in.PocketCornerRadiusMM, in.MinCutterRadiusMM, "mm",
			"Pocket corner radius < cutter radius or depth/diameter > 6.0", "Increase internal fillet or reduce pocket depth")
	}
	// DFM-010: Minimum machined wall thickness (>= 0.8mm Al / 1.0mm Ti/Steel).
	minWall := 0.80
	if alloy.DensityKgM3 > 4000 {
		minWall = 1.00
	}
	if in.MinWallThicknessMM < minWall-1e-6 {
		add("DFM-010", "CNC", SeverityHardBlock, in.MinWallThicknessMM, minWall, "mm",
			"Machined web/wall below chatter-free minimum thickness", "Increase web gauge")
	}
	// DFM-011: Impossible undercut.
	if in.HasImpossibleUndercut {
		add("DFM-011", "CNC", SeverityHardBlock, 1, 0, "bool",
			"Impossible CNC undercut / 5-axis shank collision", "Split part or remove undercut")
	}
	// DFM-012: Composite ply drop-off ratio <= 1:20 (0.05).
	if in.PlyDropOffRatio > 0.05+1e-6 {
		add("DFM-012", "COMPOSITE", SeverityHardBlock, in.PlyDropOffRatio, 0.05, "ratio",
			"Composite ply drop-off steeper than 1:20 delamination limit", "Stagger ply terminations")
	}
	// DFM-013: Minimum ply area & draping shear.
	if in.MinPlyAreaMM2 < 400.0 || in.DrapingShearDeg > 15.0 {
		add("DFM-013", "COMPOSITE", SeverityWarning, in.DrapingShearDeg, 15.0, "deg",
			"Small ply patch (<400mm2) or draping shear > 15 deg", "Insert ply dart or merge ply boundary")
	}
	// DFM-014: Core chamfer angle <= 30 deg.
	if in.CoreChamferDeg > 30.0+1e-6 {
		add("DFM-014", "COMPOSITE", SeverityHardBlock, in.CoreChamferDeg, 30.0, "deg",
			"Sandwich core chamfer angle > 30 deg (crushing/bridging risk)", "Reduce core ramp angle to 20-30 deg")
	}
	// DFM-015: Machinable trailing-edge thickness.
	minTE := 0.80
	if in.IsCompositeTE {
		minTE = 0.50
	}
	if in.TrailingEdgeThickMM < minTE-1e-6 {
		add("DFM-015", "OML", SeverityHardBlock, in.TrailingEdgeThickMM, minTE, "mm",
			"Trailing-edge thickness below machinable/molded minimum", "Blunt TE to >= 0.50mm (CFRP) or 0.80mm (Al)")
	}
	// DFM-016: B-Rep watertight edge gap <= 1e-5 m.
	if in.MaxBRepGapM > 1e-5 {
		add("DFM-016", "OML", SeverityHardBlock, in.MaxBRepGapM, 1e-5, "m",
			"B-Rep surface seam gap exceeds 0.01mm watertight tolerance", "Re-stitch trimmed NURBS edges")
	}
	// DFM-017: Static 3D solid-solid clash (> 0.05mm).
	if in.StaticClashMM > 0.05 {
		add("DFM-017", "CLASH", SeverityHardBlock, in.StaticClashMM, 0.05, "mm",
			"Unresolved static 3D interference/clash between internal parts", "Trim conflicting rib/spar/system geometry")
	}
	// DFM-018: Dynamic kinematic swept clash (> 0.05mm).
	if in.KinematicClashMM > 0.05 {
		add("DFM-018", "KINEMATICS", SeverityHardBlock, in.KinematicClashMM, 0.05, "mm",
			"Control surface or landing gear clash across deflection + flexure envelope", "Increase cove/wheel-well clearance")
	}
	// DFM-019: Structural Margin of Safety >= 0.0.
	if in.MinStructuralMoS < 0.0 {
		add("DFM-019", "STRUCTURES", SeverityHardBlock, in.MinStructuralMoS, 0.0, "MoS",
			fmt.Sprintf("Negative structural Margin of Safety (MoS = %.3f < 0)", in.MinStructuralMoS),
			"Increase spar cap/web/skin gauge in pkg/mass sizing")
	}
	// DFM-020: Systems routing bend radius >= 3D & fuel/elec separation >= 50mm.
	if in.TubeBendRatioRD < 3.0-1e-6 || in.FuelElecSepMM < 50.0-1e-6 {
		add("DFM-020", "SYSTEMS", SeverityHardBlock, in.FuelElecSepMM, 50.0, "mm",
			"Plumbing bend radius < 3D or fuel-to-power separation < 50mm", "Reroute harness/tubing")
	}
	// DFM-021: Pitot-static smooth zone >= 150mm.
	if in.PitotCleanRadiusMM < 150.0 {
		add("DFM-021", "SYSTEMS", SeverityWarning, in.PitotCleanRadiusMM, 150.0, "mm",
			"Fastener or step within 150mm of static port", "Clear static port flush zone")
	}
	// DFM-022: 3-2-1 datum tooling pin bores.
	if !in.Has321ToolingHoles {
		add("DFM-022", "TOOLING", SeverityWarning, 0, 1, "bool",
			"Missing 3-2-1 jig alignment tooling pin bores", "Enable AddToolingHoles on fabricated ribs/bulkheads")
	}
	// DFM-023: Zero overlapping text/dimensions on sheets.
	if in.SheetTextOverlaps > 0 {
		add("DFM-023", "DRAWINGS", SeverityHardBlock, float64(in.SheetTextOverlaps), 0, "count",
			"Overlapping text/dimension bounding boxes detected on sheet", "Re-run collision-free layout pagination")
	}
	// DFM-024: Excessive buy-to-fly ratio (> 15.0).
	if in.MaxBuyToFlyRatio > 15.0 {
		add("DFM-024", "COST", SeverityWarning, in.MaxBuyToFlyRatio, 15.0, "ratio",
			"Buy-to-fly ratio exceeds 15:1 hog-out threshold", "Consider near-net forging or built-up assembly")
	}

	hardBlocks, warnings := 0, 0
	for _, f := range findings {
		if f.Severity == SeverityHardBlock {
			hardBlocks++
		} else {
			warnings++
		}
	}

	status := standards.ReleaseProduction
	passed := true
	if hardBlocks > 0 {
		passed = false
		if allowPrototypeWaiver {
			status = standards.ReleasePrototypeWaiver
		} else {
			status = standards.ReleasePreliminary
		}
	}
	return Report{
		Passed:        passed,
		ReleaseStatus: status,
		HardBlocks:    hardBlocks,
		Warnings:      warnings,
		RulesChecked:  24,
		Findings:      findings,
	}
}

// SummaryLine returns a compact string suitable for the drawing title block.
func (r Report) SummaryLine() string {
	if r.HardBlocks == 0 {
		return fmt.Sprintf("PASS (0 BLOCKS, %d WARN)", r.Warnings)
	}
	return fmt.Sprintf("BLOCKED (%d BLOCKS, %d WARN)", r.HardBlocks, r.Warnings)
}
