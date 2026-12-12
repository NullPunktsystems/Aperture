package airframevcs

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/hwvcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BugCategory groups detected airframe issues by aerospace engineering discipline.
type BugCategory string

const (
	CatStability  BugCategory = "STABILITY"
	CatIntake     BugCategory = "INTAKE_CLEARANCE"
	CatStructure  BugCategory = "STRUCTURE"
	CatPackaging  BugCategory = "BAY_PACKAGING"
	CatMassFuel   BugCategory = "MASS_FUEL"
	CatBlockerCmt BugCategory = "BLOCKER_COMMENT"
)

// AirframeBug represents a single ranked, plain-English diagnostic card with
// optional 1-click auto-fix and 3D camera jump-to-part target.
type AirframeBug struct {
	ID             string      `json:"id"`
	Category       BugCategory `json:"category"`
	Severity       Severity    `json:"severity"`
	ImpactScore    float64     `json:"impact_score"` // 0..100 for ranking
	PartID         string      `json:"part_id"`
	AnchorCAD      math3d.Vec3 `json:"anchor_cad"`
	Title          string      `json:"title"`
	Summary        string      `json:"summary"`
	Recommendation string      `json:"recommendation"`
	MeasuredValue  string      `json:"measured_value,omitempty"`
	TargetRange    string      `json:"target_range,omitempty"`
	Fixable        bool        `json:"fixable"`
	AutoFixLabel   string      `json:"auto_fix_label,omitempty"`
	CommentID      string      `json:"comment_id,omitempty"`
}

// FocusTarget returns the 3D camera focus target for jumping to this bug's part.
func (b AirframeBug) FocusTarget() FocusTarget {
	return FocusTarget{
		PartID:       b.PartID,
		AnchorCAD:    b.AnchorCAD,
		CameraRadius: 2.5,
		Label:        b.Title,
	}
}

// ScanConfig supplies the aircraft snapshot and optional subsystems to ScanAirframeBugs.
type ScanConfig struct {
	Model           *model.AircraftModel
	Layout          *hardware.HardwareLayout
	Comments        *CommentStore
	StaticMarginPct *float64 // Optional solver-computed static margin override (% MAC)
	MinClearanceM   float64  // Minimum intake-wing clearance in meters (default 0.12 m)
}

// ScanReport is the unified result returned by ScanAirframeBugs.
type ScanReport struct {
	Pass            bool          `json:"pass"`
	BlockerCount    int           `json:"blocker_count"`
	BugCount        int           `json:"bug_count"`
	WarnCount       int           `json:"warn_count"`
	StaticMarginPct float64       `json:"static_margin_pct"`
	CGXCAD          float64       `json:"cg_x_cad_m"`
	TotalMassKg     float64       `json:"total_mass_kg"`
	FuelFraction    float64       `json:"fuel_fraction"`
	Bugs            []AirframeBug `json:"bugs"`
}

// AutoFixResult reports the mutation performed by ApplyAirframeAutoFix.
type AutoFixResult = hwvcs.AutoFixResult

// Sentinel errors for auto-fix operations.
var (
	ErrNilScanConfig  = errors.New("airframevcs: nil scan config or aircraft model")
	ErrBugNotFound    = errors.New("airframevcs: bug id not found in current scan")
	ErrNotAutoFixable = hwvcs.ErrBugNotFixable
)

type airframeScanCtx struct {
	cfg       *ScanConfig
	mainWing  *model.WingSpec
	totalMass float64
	fuelMass  float64
	cgCAD     math3d.Vec3
	smPct     float64
	minClearM float64
}

var airframeBugRegistry = newAirframeBugRegistry()

func newAirframeBugRegistry() *hwvcs.BugRegistry[airframeScanCtx] {
	reg := hwvcs.NewBugRegistry[airframeScanCtx]()
	_ = reg.Register(hwvcs.BugRule[airframeScanCtx]{
		ID:       string(CatStability),
		Source:   "AIRFRAME",
		Category: string(CatStability),
		Check: func(sc airframeScanCtx) []hwvcs.BugFinding {
			var rep ScanReport
			checkStaticMargin(&rep, sc.cfg.Model, sc.mainWing, sc.cgCAD, sc.smPct)
			return toCoreFindings(rep.Bugs, string(CatStability))
		},
		Fix: func(sc *airframeScanCtx, _ hwvcs.BugFinding) (hwvcs.AutoFixResult, error) {
			return autoFixStaticMargin(sc.cfg, sc.smPct)
		},
	})
	_ = reg.Register(hwvcs.BugRule[airframeScanCtx]{
		ID:       string(CatIntake),
		Source:   "AIRFRAME",
		Category: string(CatIntake),
		Check: func(sc airframeScanCtx) []hwvcs.BugFinding {
			var rep ScanReport
			checkIntakeWingClearance(&rep, sc.cfg.Model, sc.mainWing, sc.minClearM)
			return toCoreFindings(rep.Bugs, string(CatIntake))
		},
		Fix: func(sc *airframeScanCtx, bug hwvcs.BugFinding) (hwvcs.AutoFixResult, error) {
			return autoFixIntakeClearance(sc.cfg, bug.TargetRef)
		},
	})
	_ = reg.Register(hwvcs.BugRule[airframeScanCtx]{
		ID:       string(CatStructure),
		Source:   "AIRFRAME",
		Category: string(CatStructure),
		Check: func(sc airframeScanCtx) []hwvcs.BugFinding {
			var rep ScanReport
			checkWingRootStructure(&rep, sc.cfg.Model, sc.mainWing, sc.totalMass)
			return toCoreFindings(rep.Bugs, string(CatStructure))
		},
		Fix: func(sc *airframeScanCtx, _ hwvcs.BugFinding) (hwvcs.AutoFixResult, error) {
			return autoFixWingRootStructure(sc.cfg)
		},
	})
	_ = reg.Register(hwvcs.BugRule[airframeScanCtx]{
		ID:       string(CatPackaging),
		Source:   "AIRFRAME",
		Category: string(CatPackaging),
		Check: func(sc airframeScanCtx) []hwvcs.BugFinding {
			var rep ScanReport
			checkHardwareBayAndCG(&rep, sc.cfg.Model, sc.cfg.Layout, sc.mainWing, sc.cgCAD)
			return toCoreFindings(rep.Bugs, string(CatPackaging))
		},
		Fix: func(sc *airframeScanCtx, bug hwvcs.BugFinding) (hwvcs.AutoFixResult, error) {
			if bug.ID == "bug-bay-thermal-deficit" {
				return autoFixBayThermal(sc.cfg)
			}
			return autoFixBayPackagingItem(sc.cfg, bug.TargetRef, bug.ID)
		},
	})
	_ = reg.Register(hwvcs.BugRule[airframeScanCtx]{
		ID:       string(CatMassFuel),
		Source:   "AIRFRAME",
		Category: string(CatMassFuel),
		Check: func(sc airframeScanCtx) []hwvcs.BugFinding {
			var rep ScanReport
			checkFuelAndMTOW(&rep, sc.cfg.Model, sc.totalMass, sc.fuelMass, sc.cgCAD)
			return toCoreFindings(rep.Bugs, string(CatMassFuel))
		},
		Fix: func(sc *airframeScanCtx, _ hwvcs.BugFinding) (hwvcs.AutoFixResult, error) {
			return autoFixFuelFraction(sc.cfg, sc.totalMass)
		},
	})
	return reg
}

func buildAirframeScanCtx(cfg *ScanConfig) airframeScanCtx {
	minClearM := cfg.MinClearanceM
	if minClearM <= 0 || math.IsNaN(minClearM) || math.IsInf(minClearM, 0) {
		minClearM = 0.12
	}
	mainWing := findMainWing(cfg.Model)
	totalMass, fuelMass, cgCAD := computeMassAndCG(cfg.Model, cfg.Layout)
	smPct := estimateStaticMarginPct(cfg.Model, mainWing, cgCAD)
	if cfg.StaticMarginPct != nil && !math.IsNaN(*cfg.StaticMarginPct) && !math.IsInf(*cfg.StaticMarginPct, 0) {
		smPct = *cfg.StaticMarginPct
	}
	return airframeScanCtx{
		cfg:       cfg,
		mainWing:  mainWing,
		totalMass: totalMass,
		fuelMass:  fuelMass,
		cgCAD:     cgCAD,
		smPct:     smPct,
		minClearM: minClearM,
	}
}

func toCoreFindings(bugs []AirframeBug, ruleCode string) []hwvcs.BugFinding {
	out := make([]hwvcs.BugFinding, len(bugs))
	for i, b := range bugs {
		out[i] = hwvcs.BugFinding{
			ID:             b.ID,
			Source:         "AIRFRAME",
			Category:       string(b.Category),
			RuleCode:       ruleCode,
			Severity:       b.Severity,
			TargetRef:      b.PartID,
			Anchor:         hwvcs.Vec3{X: b.AnchorCAD.X, Y: b.AnchorCAD.Y, Z: b.AnchorCAD.Z},
			Title:          b.Title,
			Summary:        b.Summary,
			Recommendation: b.Recommendation,
			MeasuredValue:  b.MeasuredValue,
			TargetRange:    b.TargetRange,
			Fixable:        b.Fixable,
			AutoFixLabel:   b.AutoFixLabel,
			ImpactScore:    b.ImpactScore,
			CommentID:      b.CommentID,
		}
	}
	return out
}

func fromCoreFinding(f hwvcs.BugFinding) AirframeBug {
	id := f.ID
	if f.Source == "COMMENT" && f.CommentID != "" {
		id = "bug-blocker-comment-" + sanitizeID(f.CommentID)
	}
	return AirframeBug{
		ID:             id,
		Category:       BugCategory(f.Category),
		Severity:       f.Severity,
		ImpactScore:    f.ImpactScore,
		PartID:         f.TargetRef,
		AnchorCAD:      math3d.Vec3{X: f.Anchor.X, Y: f.Anchor.Y, Z: f.Anchor.Z},
		Title:          f.Title,
		Summary:        f.Summary,
		Recommendation: f.Recommendation,
		MeasuredValue:  f.MeasuredValue,
		TargetRange:    f.TargetRange,
		Fixable:        f.Fixable,
		AutoFixLabel:   f.AutoFixLabel,
		CommentID:      f.CommentID,
	}
}

// ScanAirframeBugs audits an airframe configuration via Gongjang-core/pkg/hwvcs.BugRegistry
// across aerodynamic static margin, intake-wing clearance, structural wing-root load margin,
// internal hardware bay packaging/CG bounds, fuel-weight/MTOW sanity, and unresolved BLOCKER comments.
func ScanAirframeBugs(cfg ScanConfig) ScanReport {
	rep := ScanReport{
		Pass: true,
		Bugs: []AirframeBug{},
	}
	if cfg.Model == nil {
		return rep
	}

	sc := buildAirframeScanCtx(&cfg)
	rep.TotalMassKg = sc.totalMass
	rep.CGXCAD = sc.cgCAD.X
	if sc.totalMass > 0 {
		rep.FuelFraction = sc.fuelMass / sc.totalMass
	}
	rep.StaticMarginPct = sc.smPct

	var coreComments *hwvcs.CommentStore
	if cfg.Comments != nil {
		coreComments = &cfg.Comments.core
	}
	coreRep := airframeBugRegistry.Scan(cfg.Model.Meta.ID, sc, coreComments)
	rep.Pass = coreRep.Pass
	rep.BlockerCount = coreRep.BlockerCount
	rep.BugCount = coreRep.BugCount
	rep.WarnCount = coreRep.WarnCount
	rep.Bugs = make([]AirframeBug, len(coreRep.Findings))
	for i, f := range coreRep.Findings {
		rep.Bugs[i] = fromCoreFinding(f)
	}
	return rep
}

// ApplyAirframeAutoFix executes a deterministic 1-click auto-fix for the given
// bugID on cfg.Model / cfg.Layout via Gongjang-core/pkg/hwvcs.BugRegistry.
func ApplyAirframeAutoFix(cfg *ScanConfig, bugID string) (AutoFixResult, error) {
	if cfg == nil || cfg.Model == nil {
		return AutoFixResult{}, ErrNilScanConfig
	}

	sc := buildAirframeScanCtx(cfg)
	var coreComments *hwvcs.CommentStore
	if cfg.Comments != nil {
		coreComments = &cfg.Comments.core
	}
	coreRep := airframeBugRegistry.Scan(cfg.Model.Meta.ID, sc, coreComments)
	for _, f := range coreRep.Findings {
		ab := fromCoreFinding(f)
		if ab.ID != bugID {
			continue
		}
		if !f.Fixable {
			return AutoFixResult{}, fmt.Errorf("%w: %q", ErrNotAutoFixable, bugID)
		}
		return airframeBugRegistry.ApplyFix(&sc, f)
	}
	return AutoFixResult{}, fmt.Errorf("%w: %q", ErrBugNotFound, bugID)
}

func checkStaticMargin(
	rep *ScanReport,
	m *model.AircraftModel,
	mainWing *model.WingSpec,
	cgCAD math3d.Vec3,
	smPct float64,
) {
	partID := "wing_main"
	anchor := cgCAD
	if mainWing != nil {
		if mainWing.ID != "" {
			partID = mainWing.ID
		}
		if anchor == (math3d.Vec3{}) {
			anchor = mainWing.OriginCAD
		}
	}

	switch {
	case smPct < 2.0:
		sev := SeverityBug
		impact := 82.0 + math.Min(15.0, (2.0-smPct)*2.0)
		if smPct < 0.0 {
			sev = SeverityBlocker
			impact = 96.0
		}
		rep.Bugs = append(rep.Bugs, AirframeBug{
			ID:             "bug-static-margin-low",
			Category:       CatStability,
			Severity:       sev,
			ImpactScore:    impact,
			PartID:         partID,
			AnchorCAD:      anchor,
			Title:          "Static margin below 2% MAC (pitch instability risk)",
			Summary:        fmt.Sprintf("Estimated longitudinal static margin is %.1f%% MAC, below the 2%% minimum for stable pitch response.", smPct),
			Recommendation: "Shift CG forward toward 10% MAC or increase horizontal tail volume.",
			MeasuredValue:  fmt.Sprintf("%.1f%% MAC", smPct),
			TargetRange:    "2.0% .. 25.0% MAC",
			Fixable:        true,
			AutoFixLabel:   "Shift CG to 10% MAC",
		})
	case smPct > 25.0:
		rep.Bugs = append(rep.Bugs, AirframeBug{
			ID:             "bug-static-margin-high",
			Category:       CatStability,
			Severity:       SeverityWarn,
			ImpactScore:    62.0 + math.Min(20.0, (smPct-25.0)*1.5),
			PartID:         partID,
			AnchorCAD:      anchor,
			Title:          "Static margin above 25% MAC (excessive trim drag)",
			Summary:        fmt.Sprintf("Estimated longitudinal static margin is %.1f%% MAC, making the airframe nose-heavy with high trim drag.", smPct),
			Recommendation: "Shift CG aft toward 12% MAC to restore agility and reduce elevator trim load.",
			MeasuredValue:  fmt.Sprintf("%.1f%% MAC", smPct),
			TargetRange:    "2.0% .. 25.0% MAC",
			Fixable:        true,
			AutoFixLabel:   "Shift CG to 12% MAC",
		})
	}
}

func checkIntakeWingClearance(
	rep *ScanReport,
	m *model.AircraftModel,
	mainWing *model.WingSpec,
	minClearM float64,
) {
	if mainWing == nil || len(mainWing.Sections) == 0 {
		return
	}
	wingRootX := mainWing.OriginCAD.X
	wingRootZ := mainWing.OriginCAD.Z
	rootChord := mainWing.Sections[0].Chord
	if rootChord <= 0 {
		rootChord = math.Max(1.0, m.Ref.CRef)
	}
	wingHalfThick := 0.05 * rootChord

	for _, nac := range m.Geometry.Nacelles {
		inletRad := 0.5 * math.Max(nac.InletDia, nac.MaxDia)
		if inletRad <= 0 {
			inletRad = 0.35
		}
		nacStartX := nac.OriginCAD.X
		nacEndX := nac.OriginCAD.X + math.Max(nac.Length, 1.0)
		xOverlaps := nacEndX >= wingRootX-minClearM && nacStartX <= wingRootX+rootChord+minClearM
		if !xOverlaps {
			continue
		}
		dz := math.Abs(nac.OriginCAD.Z - wingRootZ)
		clearance := dz - (inletRad + wingHalfThick)
		if clearance < minClearM {
			partID := nac.ID
			if partID == "" {
				partID = "engine_intake"
			}
			sev := SeverityWarn
			impact := 70.0
			if clearance < 0 {
				sev = SeverityBug
				impact = 88.0
			}
			rep.Bugs = append(rep.Bugs, AirframeBug{
				ID:             "bug-intake-clearance-" + sanitizeID(partID),
				Category:       CatIntake,
				Severity:       sev,
				ImpactScore:    impact,
				PartID:         partID,
				AnchorCAD:      nac.OriginCAD,
				Title:          fmt.Sprintf("Intake-wing clearance too tight on %s", partID),
				Summary:        fmt.Sprintf("Nacelle/intake %q clears the main wing root by %.3f m (minimum %.2f m), risking boundary-layer ingestion or geometric clash.", partID, clearance, minClearM),
				Recommendation: "Offset nacelle Z downward/upward or shift intake station forward of wing root leading edge.",
				MeasuredValue:  fmt.Sprintf("%.3f m", clearance),
				TargetRange:    fmt.Sprintf(">= %.2f m", minClearM),
				Fixable:        true,
				AutoFixLabel:   "Nudge Intake Clear of Wing",
			})
		}
	}
}

func checkWingRootStructure(
	rep *ScanReport,
	m *model.AircraftModel,
	mainWing *model.WingSpec,
	totalMassKg float64,
) {
	if mainWing == nil || len(mainWing.Sections) == 0 || totalMassKg <= 0 {
		return
	}
	nLimit := m.Structure.NLimitPos
	if nLimit <= 0 {
		nLimit = 3.8
	}
	sf := m.Structure.SafetyFactor
	if sf <= 0 {
		sf = 1.5
	}
	spanM := m.Ref.BRef
	if spanM <= 0 {
		spanM = 2.0 * mainWing.Sections[len(mainWing.Sections)-1].SpanY
	}
	if spanM <= 0 {
		spanM = 10.0
	}
	rootChord := mainWing.Sections[0].Chord
	if rootChord <= 0 {
		rootChord = math.Max(1.0, m.Ref.CRef)
	}
	skinMM := mainWing.EffectiveSkinThicknessMM()
	if skinMM <= 0 {
		skinMM = 4.0
	}

	// Simplified box-beam wing-root bending stress check (Al/Ti/CFRP nominal 480 MPa allowable).
	halfSpan := 0.5 * spanM
	rootMomentNm := 0.5 * totalMassKg * 9.80665 * nLimit * sf * (0.44 * halfSpan)
	boxHeightM := math.Max(0.06, 0.085*rootChord)
	boxWidthM := math.Max(0.15, 0.45*rootChord)
	capAreaM2 := boxWidthM * (skinMM * 1e-3)
	stressMPa := (rootMomentNm / math.Max(1e-5, capAreaM2*boxHeightM)) * 1e-6

	allowMPa := 480.0
	matLower := strings.ToLower(m.Structure.MaterialSpec)
	switch {
	case strings.Contains(matLower, "cfrp") || strings.Contains(matLower, "carbon"):
		allowMPa = 850.0
	case strings.Contains(matLower, "ti") || strings.Contains(matLower, "titanium"):
		allowMPa = 760.0
	}

	loadRatio := stressMPa / allowMPa
	if loadRatio > 1.0 {
		partID := mainWing.ID
		if partID == "" {
			partID = "wing_main"
		}
		sev := SeverityBug
		impact := 84.0
		if loadRatio > 1.35 {
			sev = SeverityBlocker
			impact = 94.0
		}
		rep.Bugs = append(rep.Bugs, AirframeBug{
			ID:             "bug-wing-root-load",
			Category:       CatStructure,
			Severity:       sev,
			ImpactScore:    impact,
			PartID:         partID,
			AnchorCAD:      mainWing.OriginCAD,
			Title:          "Wing-root spar overstressed at ultimate load",
			Summary:        fmt.Sprintf("Root bending stress reaches %.0f MPa (%.0f%% of %.0f MPa allowable) at %.1fg ultimate.", stressMPa, loadRatio*100.0, allowMPa, nLimit*sf),
			Recommendation: "Increase wing structural skin/spar gauge or upgrade wingbox material.",
			MeasuredValue:  fmt.Sprintf("%.0f%% allowable", loadRatio*100.0),
			TargetRange:    "<= 100% allowable",
			Fixable:        true,
			AutoFixLabel:   "Reinforce Wing Root Gauge",
		})
	}
}

func checkHardwareBayAndCG(
	rep *ScanReport,
	m *model.AircraftModel,
	layout *hardware.HardwareLayout,
	mainWing *model.WingSpec,
	cgCAD math3d.Vec3,
) {
	if layout != nil {
		pkgRep := hardware.AuditPackaging(m, layout)
		itemPos := make(map[string]math3d.Vec3, len(layout.Items))
		for _, it := range layout.Items {
			itemPos[it.ID] = it.PositionCAD
		}

		for _, cl := range pkgRep.Clashes {
			anchor := itemPos[cl.ItemID]
			rep.Bugs = append(rep.Bugs, AirframeBug{
				ID:             "bug-bay-clash-" + sanitizeID(cl.ItemID),
				Category:       CatPackaging,
				Severity:       SeverityBug,
				ImpactScore:    80.0,
				PartID:         cl.ItemID,
				AnchorCAD:      anchor,
				Title:          fmt.Sprintf("Internal bay collision: %s vs %s", cl.ItemID, cl.OtherItemID),
				Summary:        cl.Message,
				Recommendation: "Separate overlapping bay components along X or Z to restore assembly clearance.",
				MeasuredValue:  fmt.Sprintf("%.4f m³ overlap", cl.OverlapVolM3),
				TargetRange:    "0.000 m³ overlap",
				Fixable:        true,
				AutoFixLabel:   "Separate Clashing Bay Part",
			})
		}

		for _, pr := range pkgRep.Protrusions {
			anchor := itemPos[pr.ItemID]
			rep.Bugs = append(rep.Bugs, AirframeBug{
				ID:             "bug-bay-protrusion-" + sanitizeID(pr.ItemID),
				Category:       CatPackaging,
				Severity:       SeverityBug,
				ImpactScore:    78.0,
				PartID:         pr.ItemID,
				AnchorCAD:      anchor,
				Title:          fmt.Sprintf("Internal component %s protrudes outside OML", pr.ItemID),
				Summary:        pr.Message,
				Recommendation: "Pull internal subsystem inward toward fuselage centerline.",
				Fixable:        true,
				AutoFixLabel:   "Pull Component Inside OML",
			})
		}

		if pkgRep.ThermalMarginKW < 0 {
			rep.Bugs = append(rep.Bugs, AirframeBug{
				ID:             "bug-bay-thermal-deficit",
				Category:       CatPackaging,
				Severity:       SeverityBug,
				ImpactScore:    76.0,
				PartID:         "bay_avionics",
				AnchorCAD:      cgCAD,
				Title:          "Avionics/bay ECS cooling deficit (overheat risk)",
				Summary:        fmt.Sprintf("Heat rejection (%.1f kW) exceeds ECS cooling capacity (%.1f kW) by %.1f kW.", pkgRep.HeatRejectKW, pkgRep.CoolingCapKW, -pkgRep.ThermalMarginKW),
				Recommendation: "Increase ECS cooling capacity or reduce avionics bay continuous heat load.",
				MeasuredValue:  fmt.Sprintf("%.1f kW margin", pkgRep.ThermalMarginKW),
				TargetRange:    ">= 0.0 kW margin",
				Fixable:        true,
				AutoFixLabel:   "Boost Bay ECS Cooling",
			})
		}
	}

	// Check CG lateral asymmetry (should stay near Y=0 centerline).
	if math.Abs(cgCAD.Y) > 0.15 {
		rep.Bugs = append(rep.Bugs, AirframeBug{
			ID:             "bug-cg-lateral-asymmetry",
			Category:       CatPackaging,
			Severity:       SeverityWarn,
			ImpactScore:    58.0,
			PartID:         "cg_envelope",
			AnchorCAD:      cgCAD,
			Title:          "Lateral CG offset exceeds 0.15 m",
			Summary:        fmt.Sprintf("Aircraft lateral CG is %.2f m off centerline, inducing continuous roll trim drag.", cgCAD.Y),
			Recommendation: "Rebalance asymmetric internal bay items or external stores across +/-Y.",
			MeasuredValue:  fmt.Sprintf("Y = %.2f m", cgCAD.Y),
			TargetRange:    "|Y| <= 0.15 m",
			Fixable:        false,
		})
	}
}

func checkFuelAndMTOW(
	rep *ScanReport,
	m *model.AircraftModel,
	totalMassKg float64,
	fuelMassKg float64,
	cgCAD math3d.Vec3,
) {
	if totalMassKg <= 0 {
		rep.Bugs = append(rep.Bugs, AirframeBug{
			ID:             "bug-mtow-missing",
			Category:       CatMassFuel,
			Severity:       SeverityBlocker,
			ImpactScore:    92.0,
			PartID:         "mass_budget",
			AnchorCAD:      m.Ref.MRCCAD,
			Title:          "Total aircraft mass (MTOW) is zero",
			Summary:        "No mass items or hardware masses are defined; flight dynamics and structural load calculations are invalid.",
			Recommendation: "Populate structure, propulsion, and fuel mass items before running flight analysis.",
			Fixable:        false,
		})
		return
	}

	fuelFrac := fuelMassKg / totalMassKg
	switch {
	case fuelFrac < 0.05:
		rep.Bugs = append(rep.Bugs, AirframeBug{
			ID:             "bug-fuel-fraction-low",
			Category:       CatMassFuel,
			Severity:       SeverityWarn,
			ImpactScore:    55.0,
			PartID:         "fuel_tank",
			AnchorCAD:      cgCAD,
			Title:          "Fuel mass fraction below 5% of MTOW",
			Summary:        fmt.Sprintf("Fuel accounts for only %.1f%% of %.0f kg MTOW, severely limiting mission endurance.", fuelFrac*100.0, totalMassKg),
			Recommendation: "Increase internal fuel load to 18%-32% of MTOW.",
			MeasuredValue:  fmt.Sprintf("%.1f%% MTOW", fuelFrac*100.0),
			TargetRange:    "5.0% .. 55.0% MTOW",
			Fixable:        true,
			AutoFixLabel:   "Set Fuel to 22% MTOW",
		})
	case fuelFrac > 0.55:
		rep.Bugs = append(rep.Bugs, AirframeBug{
			ID:             "bug-fuel-fraction-high",
			Category:       CatMassFuel,
			Severity:       SeverityBug,
			ImpactScore:    74.0,
			PartID:         "fuel_tank",
			AnchorCAD:      cgCAD,
			Title:          "Fuel mass fraction exceeds 55% of MTOW",
			Summary:        fmt.Sprintf("Fuel accounts for %.1f%% of %.0f kg MTOW, leaving unrealistic empty structural/payload fraction.", fuelFrac*100.0, totalMassKg),
			Recommendation: "Trim fuel capacity or audit empty structural mass entries.",
			MeasuredValue:  fmt.Sprintf("%.1f%% MTOW", fuelFrac*100.0),
			TargetRange:    "5.0% .. 55.0% MTOW",
			Fixable:        true,
			AutoFixLabel:   "Cap Fuel to 38% MTOW",
		})
	}
}

func autoFixStaticMargin(cfg *ScanConfig, currentSM float64) (AutoFixResult, error) {
	mainWing := findMainWing(cfg.Model)
	mac := cfg.Model.Ref.CRef
	if mac <= 0 {
		mac = 2.5
	}
	targetSM := 10.0
	if currentSM > 25.0 {
		targetSM = 12.0
	}
	// Increasing SM requires shifting CG forward (-X in CAD where +X is aft).
	deltaX := -((targetSM - currentSM) / 100.0) * mac
	if len(cfg.Model.MassItems) == 0 {
		cfg.Model.MassItems = append(cfg.Model.MassItems, model.MassItem{
			ID:       "ballast_trim",
			Name:     "CG Trim Ballast",
			Category: "systems",
			MassKg:   150.0,
			CGCAD:    math3d.Vec3{X: cfg.Model.Ref.MRCCAD.X + deltaX},
		})
	} else {
		for i := range cfg.Model.MassItems {
			cfg.Model.MassItems[i].CGCAD.X += deltaX
		}
	}
	if cfg.Layout != nil {
		for i := range cfg.Layout.Items {
			cfg.Layout.Items[i].PositionCAD.X += deltaX
		}
	}
	if cfg.StaticMarginPct != nil {
		v := targetSM
		cfg.StaticMarginPct = &v
	}
	_ = mainWing
	return AutoFixResult{
		BugID:      chooseSMBugID(currentSM),
		Applied:    true,
		ActionDesc: fmt.Sprintf("Shifted airframe CG by %+.3f m to target %.0f%% MAC static margin", deltaX, targetSM),
	}, nil
}

func chooseSMBugID(sm float64) string {
	if sm < 2.0 {
		return "bug-static-margin-low"
	}
	return "bug-static-margin-high"
}

func autoFixIntakeClearance(cfg *ScanConfig, partID string) (AutoFixResult, error) {
	mainWing := findMainWing(cfg.Model)
	minClear := cfg.MinClearanceM
	if minClear <= 0 || math.IsNaN(minClear) || math.IsInf(minClear, 0) {
		minClear = 0.12
	}
	wingZ := 0.0
	wingHalfThick := 0.12
	if mainWing != nil {
		wingZ = mainWing.OriginCAD.Z
		if len(mainWing.Sections) > 0 && mainWing.Sections[0].Chord > 0 {
			wingHalfThick = 0.05 * mainWing.Sections[0].Chord
		}
	}
	for i := range cfg.Model.Geometry.Nacelles {
		nac := &cfg.Model.Geometry.Nacelles[i]
		id := nac.ID
		if id == "" {
			id = "engine_intake"
		}
		if id != partID {
			continue
		}
		inletRad := 0.5 * math.Max(nac.InletDia, nac.MaxDia)
		if inletRad <= 0 {
			inletRad = 0.35
		}
		reqDZ := inletRad + wingHalfThick + minClear + 0.04
		if nac.OriginCAD.Z >= wingZ {
			nac.OriginCAD.Z = wingZ + reqDZ
		} else {
			nac.OriginCAD.Z = wingZ - reqDZ
		}
		return AutoFixResult{
			BugID:      "bug-intake-clearance-" + sanitizeID(partID),
			Applied:    true,
			ActionDesc: fmt.Sprintf("Offset nacelle %q to Z=%.3f m for >=%.2f m wing clearance", partID, nac.OriginCAD.Z, minClear),
		}, nil
	}
	return AutoFixResult{}, fmt.Errorf("%w: nacelle %q not found", ErrBugNotFound, partID)
}

func autoFixWingRootStructure(cfg *ScanConfig) (AutoFixResult, error) {
	mainWing := findMainWing(cfg.Model)
	if mainWing == nil {
		return AutoFixResult{}, fmt.Errorf("%w: main wing not found", ErrBugNotFound)
	}
	cur := mainWing.EffectiveSkinThicknessMM()
	if cur <= 0 {
		cur = 4.0
	}
	next := math.Min(32.0, math.Max(cur*1.45, cur+4.0))
	mainWing.SetSkinThicknessMM(next)
	return AutoFixResult{
		BugID:      "bug-wing-root-load",
		Applied:    true,
		ActionDesc: fmt.Sprintf("Reinforced %s wing-root structural gauge from %.1f mm to %.1f mm", mainWing.ID, cur, next),
	}, nil
}

func autoFixBayPackagingItem(cfg *ScanConfig, partID, bugID string) (AutoFixResult, error) {
	if cfg.Layout == nil {
		return AutoFixResult{}, fmt.Errorf("%w: no hardware layout attached", ErrNotAutoFixable)
	}
	for i := range cfg.Layout.Items {
		it := &cfg.Layout.Items[i]
		if it.ID != partID {
			continue
		}
		if strings.HasPrefix(bugID, "bug-bay-protrusion-") {
			it.PositionCAD.Y *= 0.5
			it.PositionCAD.Z *= 0.5
			return AutoFixResult{
				BugID:      bugID,
				Applied:    true,
				ActionDesc: fmt.Sprintf("Pulled %q inward toward fuselage centerline (Y=%.2f m, Z=%.2f m)", partID, it.PositionCAD.Y, it.PositionCAD.Z),
			}, nil
		}
		// Clash fix: nudge aft by item length + 0.05m clearance.
		shift := math.Max(0.15, it.LengthM+0.05)
		it.PositionCAD.X += shift
		return AutoFixResult{
			BugID:      bugID,
			Applied:    true,
			ActionDesc: fmt.Sprintf("Shifted bay component %q aft by +%.2f m to clear overlap", partID, shift),
		}, nil
	}
	return AutoFixResult{}, fmt.Errorf("%w: bay item %q not found", ErrBugNotFound, partID)
}

func autoFixBayThermal(cfg *ScanConfig) (AutoFixResult, error) {
	if cfg.Layout == nil {
		return AutoFixResult{}, fmt.Errorf("%w: no hardware layout attached", ErrNotAutoFixable)
	}
	pkgRep := hardware.AuditPackaging(cfg.Model, cfg.Layout)
	deficit := math.Max(0, -pkgRep.ThermalMarginKW)
	boost := deficit + 5.0
	for i := range cfg.Layout.Items {
		if cfg.Layout.Items[i].CoolingCapKW > 0 {
			cfg.Layout.Items[i].CoolingCapKW += boost
			return AutoFixResult{
				BugID:      "bug-bay-thermal-deficit",
				Applied:    true,
				ActionDesc: fmt.Sprintf("Boosted ECS cooling capacity on %q by +%.1f kW", cfg.Layout.Items[i].ID, boost),
			}, nil
		}
	}
	cfg.Layout.Items = append(cfg.Layout.Items, hardware.HardwareItem{
		ID:           "ecs_aux_cooler",
		Name:         "Auxiliary Bay ECS Cooler",
		Category:     hardware.CategoryAvionics,
		Mount:        hardware.MountInternal,
		PositionCAD:  cfg.Model.Ref.MRCCAD,
		LengthM:      0.35,
		WidthM:       0.25,
		HeightM:      0.20,
		DryMassKg:    12.0,
		CoolingCapKW: boost,
	})
	return AutoFixResult{
		BugID:      "bug-bay-thermal-deficit",
		Applied:    true,
		ActionDesc: fmt.Sprintf("Added auxiliary bay ECS cooler (+%.1f kW capacity)", boost),
	}, nil
}

func autoFixFuelFraction(cfg *ScanConfig, totalMassKg float64) (AutoFixResult, error) {
	if totalMassKg <= 0 {
		return AutoFixResult{}, ErrNotAutoFixable
	}
	nonFuelMass := 0.0
	fuelIdx := -1
	for i, it := range cfg.Model.MassItems {
		if strings.EqualFold(it.Category, "fuel") {
			if fuelIdx < 0 {
				fuelIdx = i
			}
			continue
		}
		nonFuelMass += math.Max(0, it.MassKg)
	}
	if nonFuelMass <= 0 {
		nonFuelMass = 0.78 * totalMassKg
	}
	targetFrac := 0.22
	bugID := "bug-fuel-fraction-low"
	if (totalMassKg-nonFuelMass)/totalMassKg > 0.55 {
		targetFrac = 0.38
		bugID = "bug-fuel-fraction-high"
	}
	newFuelKg := nonFuelMass * (targetFrac / (1.0 - targetFrac))
	if fuelIdx >= 0 {
		cfg.Model.MassItems[fuelIdx].MassKg = newFuelKg
	} else {
		cfg.Model.MassItems = append(cfg.Model.MassItems, model.MassItem{
			ID:       "fuel_internal",
			Name:     "Internal Fuel",
			Category: "fuel",
			MassKg:   newFuelKg,
			CGCAD:    cfg.Model.Ref.MRCCAD,
		})
	}
	return AutoFixResult{
		BugID:      bugID,
		Applied:    true,
		ActionDesc: fmt.Sprintf("Adjusted internal fuel mass to %.0f kg (%.0f%% MTOW)", newFuelKg, targetFrac*100.0),
	}, nil
}

func findMainWing(m *model.AircraftModel) *model.WingSpec {
	if m == nil {
		return nil
	}
	for i := range m.Geometry.Wings {
		if strings.EqualFold(m.Geometry.Wings[i].Role, "main_wing") {
			return &m.Geometry.Wings[i]
		}
	}
	if len(m.Geometry.Wings) > 0 {
		return &m.Geometry.Wings[0]
	}
	return nil
}

func computeMassAndCG(m *model.AircraftModel, layout *hardware.HardwareLayout) (totalMass, fuelMass float64, cg math3d.Vec3) {
	var sumPos math3d.Vec3
	for _, it := range m.MassItems {
		if it.MassKg <= 0 || math.IsNaN(it.MassKg) || math.IsInf(it.MassKg, 0) {
			continue
		}
		totalMass += it.MassKg
		if strings.EqualFold(it.Category, "fuel") {
			fuelMass += it.MassKg
		}
		sumPos.X += it.CGCAD.X * it.MassKg
		sumPos.Y += it.CGCAD.Y * it.MassKg
		sumPos.Z += it.CGCAD.Z * it.MassKg
	}
	if layout != nil {
		for _, it := range layout.Items {
			cnt := float64(it.InstanceCount())
			dry := math.Max(0, it.DryMassKg) * cnt
			fuel := math.Max(0, it.FuelCapacityKg*it.FuelFraction) * cnt
			itemMass := dry + fuel
			if itemMass <= 0 || math.IsNaN(itemMass) || math.IsInf(itemMass, 0) {
				continue
			}
			totalMass += itemMass
			fuelMass += fuel
			sumPos.X += it.PositionCAD.X * itemMass
			if cnt == 1 {
				sumPos.Y += it.PositionCAD.Y * itemMass
			}
			sumPos.Z += it.PositionCAD.Z * itemMass
		}
	}
	if totalMass > 0 {
		cg = math3d.Vec3{
			X: sumPos.X / totalMass,
			Y: sumPos.Y / totalMass,
			Z: sumPos.Z / totalMass,
		}
	} else {
		cg = m.Ref.MRCCAD
	}
	return totalMass, fuelMass, cg
}

func estimateStaticMarginPct(m *model.AircraftModel, mainWing *model.WingSpec, cg math3d.Vec3) float64 {
	mac := m.Ref.CRef
	if mac <= 0 {
		if mainWing != nil && len(mainWing.Sections) > 0 && mainWing.Sections[0].Chord > 0 {
			mac = mainWing.Sections[0].Chord
		} else {
			mac = 2.5
		}
	}
	// Neutral point estimate: wing aerodynamic center (~25% MAC) + tail contribution (~12% MAC).
	npX := m.Ref.MRCCAD.X + 0.12*mac
	if mainWing != nil {
		npX = mainWing.OriginCAD.X + 0.37*mac
	}
	return ((npX - cg.X) / mac) * 100.0
}

func sanitizeID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "part"
	}
	return b.String()
}
