package app

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	formalaero "github.com/NullPunktsystems/Aperture/pkg/formal/aero"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const asyncTaskModelHealth = "aperture.model.health"

type modelHealthEntry struct {
	report    ModelHealthReport
	hasReport bool
}

var (
	modelHealthMu    sync.RWMutex
	modelHealthStore = make(map[*Controller]*modelHealthEntry)
)

// HealthSeverity classifies a Pre-Flight / Pre-Export Model Health Checklist item.
type HealthSeverity string

const (
	HealthPass HealthSeverity = "PASS"
	HealthWarn HealthSeverity = "WARN"
	HealthFail HealthSeverity = "FAIL"
)

// ModelHealthItem is a single diagnostic check in the Pre-Flight / Pre-Export checklist.
type ModelHealthItem struct {
	ID          string         `json:"id"`
	Category    string         `json:"category"`
	Severity    HealthSeverity `json:"severity"`
	Title       string         `json:"title"`
	Detail      string         `json:"detail"`
	PartName    string         `json:"part_name,omitempty"`
	Remediation string         `json:"remediation,omitempty"`
}

// ModelHealthReport summarizes all Pre-Flight / Pre-Export engineering sanity checks.
type ModelHealthReport struct {
	Ready     bool              `json:"ready"`
	PassCount int               `json:"pass_count"`
	WarnCount int               `json:"warn_count"`
	FailCount int               `json:"fail_count"`
	Items     []ModelHealthItem `json:"items"`
	Summary   string            `json:"summary"`
}

// EvaluateModelHealth audits an active (suppress-filtered) aircraft for common
// pre-flight and pre-export engineering hazards:
//   - HEALTH-MASS-001: Unmassed model (zero mass items and zero hardware mass)
//   - HEALTH-CG-002:   CG aft of Neutral Point (negative static margin)
//   - HEALTH-SYM-003:  Asymmetric main wing without opposing partner
//   - HEALTH-FIN-004:  Buried fin or wing roots inside fuselage OML
//   - HEALTH-OVERLAP-005: Overlapping hardware or lifting-surface volumes
//   - HEALTH-STRUCT-006: Wingbox MoS, static divergence, or flutter margin deficits
func EvaluateModelHealth(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	massSt mass.InertiaState,
	aero LiveAeroState,
	st *structbridge.AircraftStructuresReport,
) ModelHealthReport {
	var rep ModelHealthReport
	if m == nil {
		rep.Items = []ModelHealthItem{{
			ID:       "HEALTH-MODEL-000",
			Category: "Geometry",
			Severity: HealthFail,
			Title:    "No active aircraft model",
			Detail:   "Load or create an aircraft model before running health checks.",
		}}
		finalizeHealthReport(&rep)
		return rep
	}

	rep.Items = append(rep.Items, checkHealthMass(m, hw, massSt))
	rep.Items = append(rep.Items, checkHealthStaticMargin(aero))
	rep.Items = append(rep.Items, checkHealthWingSymmetry(m))
	rep.Items = append(rep.Items, checkHealthBuriedRoots(m))
	rep.Items = append(rep.Items, checkHealthOverlaps(m, hw))
	rep.Items = append(rep.Items, checkHealthStructures(st))
	rep.Items = append(rep.Items, checkHealthFormalInvariants(m, hw, massSt, aero))

	finalizeHealthReport(&rep)
	return rep
}

// EvaluateModelHealth runs the Pre-Flight / Pre-Export Model Health Checklist
// on the controller's active (suppress-filtered) aircraft and live physics state.
func (c *Controller) EvaluateModelHealth() ModelHealthReport {
	if c == nil || c.Store == nil {
		return EvaluateModelHealth(nil, nil, mass.InertiaState{}, LiveAeroState{}, nil)
	}
	activeM, activeHW := c.ActiveAircraftForPhysics()
	c.mu.RLock()
	massSt := c.LiveMass
	aero := c.LiveAero
	st := c.LiveStruct
	c.mu.RUnlock()
	rep := EvaluateModelHealth(activeM, activeHW, massSt, aero, st)
	modelHealthMu.Lock()
	ent, ok := modelHealthStore[c]
	if !ok {
		ent = &modelHealthEntry{}
		modelHealthStore[c] = ent
	}
	ent.report = cloneModelHealthReport(rep)
	ent.hasReport = true
	modelHealthMu.Unlock()
	return rep
}

// StartModelHealthCheckAsync evaluates EvaluateModelHealth on the background
// async runner so packaging/overlap checks never stall the Gio UI thread (#109).
func (c *Controller) StartModelHealthCheckAsync() {
	if c == nil {
		return
	}
	c.asyncRunner().Submit(async.TaskSpec{
		ID:       asyncTaskModelHealth,
		Label:    "Model Health Checklist",
		Debounce: 40 * time.Millisecond,
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			if ctx != nil && ctx.Err() != nil {
				return ctx.Err()
			}
			_ = c.EvaluateModelHealth()
			return nil
		},
		OnDone: func(_ async.TaskProgress, _ error) {
			c.MarkDirty(DirtyLayout | DirtyCharts)
		},
	})
}

// LastModelHealthSnapshot returns a race-free copy of the latest cached
// ModelHealthReport along with whether a report has been computed yet (#109).
func (c *Controller) LastModelHealthSnapshot() (ModelHealthReport, bool) {
	if c == nil {
		return ModelHealthReport{}, false
	}
	modelHealthMu.RLock()
	defer modelHealthMu.RUnlock()
	ent, ok := modelHealthStore[c]
	if !ok || !ent.hasReport {
		return ModelHealthReport{}, false
	}
	return cloneModelHealthReport(ent.report), true
}

// IsModelHealthRunning reports whether an asynchronous model health audit is active.
func (c *Controller) IsModelHealthRunning() bool {
	if c == nil {
		return false
	}
	return c.asyncRunner().IsRunning(asyncTaskModelHealth)
}

func cloneModelHealthReport(r ModelHealthReport) ModelHealthReport {
	cp := r
	if len(r.Items) > 0 {
		cp.Items = append([]ModelHealthItem(nil), r.Items...)
	}
	return cp
}

func finalizeHealthReport(rep *ModelHealthReport) {
	for _, it := range rep.Items {
		switch it.Severity {
		case HealthPass:
			rep.PassCount++
		case HealthWarn:
			rep.WarnCount++
		case HealthFail:
			rep.FailCount++
		}
	}
	rep.Ready = rep.FailCount == 0
	if rep.Ready && rep.WarnCount == 0 {
		rep.Summary = fmt.Sprintf("READY (%d/%d checks passed)", rep.PassCount, len(rep.Items))
	} else if rep.Ready {
		rep.Summary = fmt.Sprintf("READY WITH WARNINGS (%d pass, %d warn)", rep.PassCount, rep.WarnCount)
	} else {
		rep.Summary = fmt.Sprintf("NOT READY (%d fail, %d warn, %d pass)", rep.FailCount, rep.WarnCount, rep.PassCount)
	}
}

func checkHealthMass(m *model.AircraftModel, hw *hardware.HardwareLayout, massSt mass.InertiaState) ModelHealthItem {
	itemMass := 0.0
	for _, it := range m.MassItems {
		if !math.IsNaN(it.MassKg) && !math.IsInf(it.MassKg, 0) && it.MassKg > 0 {
			itemMass += it.MassKg
		}
		if !math.IsNaN(it.FuelMassKg) && !math.IsInf(it.FuelMassKg, 0) && it.FuelMassKg > 0 {
			itemMass += it.FuelMassKg
		}
	}
	hwCount := 0
	if hw != nil {
		hwCount = len(hw.Items)
	}
	totalKg := massSt.MassKg
	if math.IsNaN(totalKg) || math.IsInf(totalKg, 0) || totalKg <= 0 {
		totalKg = itemMass
	}
	if (len(m.MassItems) == 0 && hwCount == 0) || totalKg <= 1e-6 {
		return ModelHealthItem{
			ID:          "HEALTH-MASS-001",
			Category:    "Mass",
			Severity:    HealthFail,
			Title:       "Unmassed model",
			Detail:      "No mass items or installed hardware mass defined; CG, trim, and load factors are invalid.",
			Remediation: "Add discrete MassItems or install hardware components before flight or export.",
		}
	}
	return ModelHealthItem{
		ID:       "HEALTH-MASS-001",
		Category: "Mass",
		Severity: HealthPass,
		Title:    "Mass model defined",
		Detail:   fmt.Sprintf("Total mass %.1f kg (%d mass items, %d hardware items).", totalKg, len(m.MassItems), hwCount),
	}
}

func checkHealthStaticMargin(aero LiveAeroState) ModelHealthItem {
	if math.IsNaN(aero.CLAlpha) || math.IsInf(aero.CLAlpha, 0) || aero.CLAlpha <= 0.2 ||
		math.IsNaN(aero.CmAlpha) || math.IsInf(aero.CmAlpha, 0) {
		return ModelHealthItem{
			ID:          "HEALTH-CG-002",
			Category:    "Stability",
			Severity:    HealthWarn,
			Title:       "Longitudinal stability unverified",
			Detail:      "Live VLM CL_alpha/Cm_alpha derivatives are not yet available.",
			Remediation: "Run Aero refresh with at least one active lifting surface.",
		}
	}
	sm := -aero.CmAlpha / aero.CLAlpha
	if sm < 0 {
		return ModelHealthItem{
			ID:          "HEALTH-CG-002",
			Category:    "Stability",
			Severity:    HealthFail,
			Title:       "CG aft of Neutral Point",
			Detail:      fmt.Sprintf("Static margin is %.1f%% MAC (Cm_alpha=%.3f, CL_alpha=%.2f); airframe is pitch-unstable.", sm*100, aero.CmAlpha, aero.CLAlpha),
			Remediation: "Shift CG forward or move main wing / horizontal tail aft to restore positive static margin.",
		}
	}
	if sm < 0.03 {
		return ModelHealthItem{
			ID:          "HEALTH-CG-002",
			Category:    "Stability",
			Severity:    HealthWarn,
			Title:       "Marginal static margin",
			Detail:      fmt.Sprintf("Static margin is %.1f%% MAC (< 3%% recommended minimum without FBW augmentation).", sm*100),
			Remediation: "Shift CG slightly forward or verify closed-loop FBW stability margins.",
		}
	}
	return ModelHealthItem{
		ID:       "HEALTH-CG-002",
		Category: "Stability",
		Severity: HealthPass,
		Title:    "CG forward of Neutral Point",
		Detail:   fmt.Sprintf("Static margin is +%.1f%% MAC.", sm*100),
	}
}

func checkHealthWingSymmetry(m *model.AircraftModel) ModelHealthItem {
	if len(m.Geometry.Wings) == 0 {
		return ModelHealthItem{
			ID:          "HEALTH-SYM-003",
			Category:    "Geometry",
			Severity:    HealthWarn,
			Title:       "No lifting surfaces",
			Detail:      "Model has zero active wings or fins.",
			Remediation: "Add a main wing or aerodynamic fins.",
		}
	}
	for i, w := range m.Geometry.Wings {
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role != "main_wing" && role != "wing" {
			continue
		}
		if w.Symmetric {
			continue
		}
		// Check if another non-symmetric wing genuinely mirrors this one on the opposite side of Y=0.
		wTipY := wingSignedTipY(w)
		hasPartner := false
		for j, other := range m.Geometry.Wings {
			if i == j || other.Symmetric {
				continue
			}
			otherRole := strings.ToLower(strings.TrimSpace(other.Role))
			oTipY := wingSignedTipY(other)
			if otherRole == role && wTipY*oTipY < -1e-4 &&
				math.Abs(w.OriginCAD.Y+other.OriginCAD.Y) < 0.25 {
				hasPartner = true
				break
			}
		}
		if !hasPartner {
			name := w.Name
			if name == "" {
				name = w.ID
			}
			return ModelHealthItem{
				ID:          "HEALTH-SYM-003",
				Category:    "Geometry",
				Severity:    HealthFail,
				Title:       "Asymmetric main wing",
				Detail:      fmt.Sprintf("Wing %q has Symmetric=false without a matching opposite-side wing.", name),
				PartName:    name,
				Remediation: "Enable Symmetric on the main wing or add a mirrored counterpart wing.",
			}
		}
	}
	return ModelHealthItem{
		ID:       "HEALTH-SYM-003",
		Category: "Geometry",
		Severity: HealthPass,
		Title:    "Wing symmetry verified",
		Detail:   fmt.Sprintf("All %d active lifting surfaces are balanced.", len(m.Geometry.Wings)),
	}
}

func checkHealthBuriedRoots(m *model.AircraftModel) ModelHealthItem {
	if len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Wings) == 0 {
		return ModelHealthItem{
			ID:       "HEALTH-FIN-004",
			Category: "Geometry",
			Severity: HealthPass,
			Title:    "Fin and wing root clearance",
			Detail:   "No fuselage/wing root burial detected.",
		}
	}
	fus := m.Geometry.Fuselages[0]
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		xRoot := w.OriginCAD.X + 0.5*w.Sections[0].Chord
		bodyHalfW, bodyHalfH := fuselageHalfDimsAtX(fus, xRoot)
		bodyRad := math.Max(bodyHalfW, bodyHalfH)
		if bodyRad <= 0.02 {
			continue
		}
		rootSpan := math.Abs(w.OriginCAD.Y) + math.Abs(w.Sections[0].SpanY)
		tipSpan := math.Abs(w.OriginCAD.Y) + math.Abs(w.Sections[len(w.Sections)-1].SpanY)
		name := w.Name
		if name == "" {
			name = w.ID
		}
		// Entire surface buried inside fuselage cross-section.
		if tipSpan <= bodyRad*0.98 && w.RadialCount <= 0 {
			role := strings.ToLower(strings.TrimSpace(w.Role))
			if role != "vstab" && role != "vtail" {
				return ModelHealthItem{
					ID:          "HEALTH-FIN-004",
					Category:    "Geometry",
					Severity:    HealthFail,
					Title:       "Buried lifting surface",
					Detail:      fmt.Sprintf("Surface %q tip span (%.2fm) does not clear fuselage radius (%.2fm at X=%.2fm).", name, tipSpan, bodyRad, xRoot),
					PartName:    name,
					Remediation: "Increase span or move root origin outside the fuselage OML.",
				}
			}
		}
		// Radial rocket fins whose root starts deep inside the body tube without radial offset.
		if w.RadialCount > 1 && rootSpan < bodyRad*0.75 {
			return ModelHealthItem{
				ID:          "HEALTH-FIN-004",
				Category:    "Geometry",
				Severity:    HealthFail,
				Title:       "Buried radial fin root",
				Detail:      fmt.Sprintf("Radial fin %q root starts at %.2fm inside fuselage radius %.2fm.", name, rootSpan, bodyRad),
				PartName:    name,
				Remediation: fmt.Sprintf("Set fin root Y/SpanY >= %.2fm to seat cleanly on the body tube OML.", bodyRad),
			}
		}
	}
	return ModelHealthItem{
		ID:       "HEALTH-FIN-004",
		Category: "Geometry",
		Severity: HealthPass,
		Title:    "Fin and wing roots clear OML",
		Detail:   "All active wings and fins extend cleanly outside the fuselage body.",
	}
}

func checkHealthOverlaps(m *model.AircraftModel, hw *hardware.HardwareLayout) ModelHealthItem {
	// 1. Hardware AABB clashes via pkg/hardware.AuditPackaging.
	if hw != nil && len(hw.Items) > 1 {
		pack := hardware.AuditPackaging(m, hw)
		if len(pack.Clashes) > 0 {
			c0 := pack.Clashes[0]
			return ModelHealthItem{
				ID:          "HEALTH-OVERLAP-005",
				Category:    "Clearance",
				Severity:    HealthFail,
				Title:       "Overlapping hardware parts",
				Detail:      fmt.Sprintf("%d hardware clash(es) detected (e.g. %s overlaps %s).", len(pack.Clashes), c0.ItemID, c0.OtherItemID),
				PartName:    c0.ItemID,
				Remediation: "Reposition clashing hardware items in the Hardware Packaging panel.",
			}
		}
	}

	// 2. Lifting-surface pairwise heavy AABB overlap check.
	nWings := len(m.Geometry.Wings)
	if nWings > 1 {
		boxes := make([]math3d.BBox3, nWings)
		for i, w := range m.Geometry.Wings {
			boxes[i] = approxWingBBox(w)
		}
		for i := 0; i < nWings; i++ {
			for j := i + 1; j < nWings; j++ {
				frac := bboxOverlapFraction(boxes[i], boxes[j])
				if frac > 0.35 {
					nameA := m.Geometry.Wings[i].Name
					if nameA == "" {
						nameA = m.Geometry.Wings[i].ID
					}
					nameB := m.Geometry.Wings[j].Name
					if nameB == "" {
						nameB = m.Geometry.Wings[j].ID
					}
					return ModelHealthItem{
						ID:          "HEALTH-OVERLAP-005",
						Category:    "Clearance",
						Severity:    HealthFail,
						Title:       "Overlapping airframe surfaces",
						Detail:      fmt.Sprintf("%q and %q overlap by %.0f%% of bounding volume.", nameA, nameB, frac*100),
						PartName:    nameA,
						Remediation: "Separate overlapping wing/tail stations along X, Y, or Z.",
					}
				}
			}
		}
	}

	return ModelHealthItem{
		ID:       "HEALTH-OVERLAP-005",
		Category: "Clearance",
		Severity: HealthPass,
		Title:    "No overlapping parts",
		Detail:   "Hardware and aerodynamic surfaces show no blocking volume overlaps.",
	}
}

func checkHealthStructures(st *structbridge.AircraftStructuresReport) ModelHealthItem {
	if st == nil {
		return ModelHealthItem{
			ID:          "HEALTH-STRUCT-006",
			Category:    "Structures",
			Severity:    HealthWarn,
			Title:       "Structural sizing not yet run",
			Detail:      "Wingbox MoS, divergence, and flutter margins have not been evaluated.",
			Remediation: "Run Simulate -> Structures to size the wingbox and check aeroelastic margins.",
		}
	}
	if math.IsNaN(st.Sizing.MinOverallMoS) || st.Sizing.MinOverallMoS < 0 {
		return ModelHealthItem{
			ID:          "HEALTH-STRUCT-006",
			Category:    "Structures",
			Severity:    HealthFail,
			Title:       "Negative wingbox Margin of Safety",
			Detail:      fmt.Sprintf("Minimum wingbox MoS is %.2f (< 0.00).", st.Sizing.MinOverallMoS),
			Remediation: "Increase spar/skin thickness, adjust spar box fraction, or select higher-strength material.",
		}
	}
	if st.Flutter.FoundFlutter && st.Flutter.MarginPct < 15.0 {
		return ModelHealthItem{
			ID:          "HEALTH-STRUCT-006",
			Category:    "Structures",
			Severity:    HealthFail,
			Title:       "Insufficient flutter margin",
			Detail:      fmt.Sprintf("Flutter margin is %.1f%% (V_f=%.1f m/s vs V_D=%.1f m/s; requires >= 15%%).", st.Flutter.MarginPct, st.Flutter.FlutterSpeedMS, st.Vn.VD),
			Remediation: "Increase torsional stiffness (GJ) or reduce dive speed V_D.",
		}
	}
	return ModelHealthItem{
		ID:       "HEALTH-STRUCT-006",
		Category: "Structures",
		Severity: HealthPass,
		Title:    "Structural margins verified",
		Detail:   fmt.Sprintf("Min MoS=%.2f, Flutter margin=%.1f%%, V_div=%.0f m/s.", st.Sizing.MinOverallMoS, st.Flutter.MarginPct, st.StaticAero.VDivergenceMS),
	}
}

func checkHealthFormalInvariants(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	massSt mass.InertiaState,
	aero LiveAeroState,
) ModelHealthItem {
	// 1. Reference geometry positivity & finiteness (when lifting surfaces exist).
	if len(m.Geometry.Wings) > 0 && (m.Ref.SRef != 0 || m.Ref.BRef != 0 || m.Ref.CRef != 0) {
		if code := formalaero.CheckAeroGeometry(m.Ref.SRef, m.Ref.BRef, m.Ref.CRef); !code.OK() {
			return ModelHealthItem{
				ID:          "HEALTH-FORMAL-007",
				Category:    "Formal",
				Severity:    HealthFail,
				Title:       "Formal geometry invariant violated",
				Detail:      fmt.Sprintf("Reference geometry failed Lean-4 guard: %s (S=%.4g, b=%.4g, MAC=%.4g).", code, m.Ref.SRef, m.Ref.BRef, m.Ref.CRef),
				Remediation: "Recompute reference geometry from active lifting surfaces.",
			}
		}
	}

	// 2. Finite & non-negative mass and CG convex-hull guard.
	if math.IsNaN(massSt.MassKg) || math.IsInf(massSt.MassKg, 0) || massSt.MassKg < 0 ||
		math.IsNaN(massSt.CGCAD.X) || math.IsInf(massSt.CGCAD.X, 0) {
		return ModelHealthItem{
			ID:          "HEALTH-FORMAL-007",
			Category:    "Formal",
			Severity:    HealthFail,
			Title:       "Formal mass/CG invariant violated",
			Detail:      fmt.Sprintf("Mass state failed Lean-4 guard: mass=%.4g kg, X_CG=%.4g m.", massSt.MassKg, massSt.CGCAD.X),
			Remediation: "Verify all mass items have finite non-negative mass and finite coordinates.",
		}
	}
	for _, it := range m.MassItems {
		if math.IsNaN(it.MassKg) || math.IsInf(it.MassKg, 0) || it.MassKg < 0 ||
			math.IsNaN(it.FuelMassKg) || math.IsInf(it.FuelMassKg, 0) || it.FuelMassKg < 0 ||
			math.IsNaN(it.CGCAD.X) || math.IsInf(it.CGCAD.X, 0) {
			return ModelHealthItem{
				ID:          "HEALTH-FORMAL-007",
				Category:    "Formal",
				Severity:    HealthFail,
				Title:       "Formal mass item invariant violated",
				Detail:      fmt.Sprintf("Mass item %q has non-finite or negative mass/station.", it.Name),
				PartName:    it.Name,
				Remediation: "Set finite non-negative mass and coordinates on every mass item.",
			}
		}
	}
	if massSt.MassKg > 0 && massSt.CGCAD != (math3d.Vec3{}) && len(m.MassItems) > 0 && (hw == nil || len(hw.Items) == 0) {
		minX, maxX := math.Inf(1), math.Inf(-1)
		for _, it := range m.MassItems {
			if it.MassKg+it.FuelMassKg > 0 {
				if it.CGCAD.X < minX {
					minX = it.CGCAD.X
				}
				if it.CGCAD.X > maxX {
					maxX = it.CGCAD.X
				}
			}
		}
		if minX <= maxX {
			if code := formalaero.CheckMassCGBounds(massSt.MassKg, massSt.CGCAD.X, minX, maxX, 1e-3); !code.OK() {
				return ModelHealthItem{
					ID:          "HEALTH-FORMAL-007",
					Category:    "Formal",
					Severity:    HealthFail,
					Title:       "CG outside component convex hull",
					Detail:      fmt.Sprintf("Formal guard: %s (X_CG=%.3f m vs [%.3f, %.3f] m).", code, massSt.CGCAD.X, minX, maxX),
					Remediation: "Recompute mass rollup so X_CG stays within the component bounding envelope.",
				}
			}
		}
	}

	// 3. Longitudinal static stability sign theorem guard when aero state is populated.
	if math.IsNaN(aero.CLAlpha) || math.IsInf(aero.CLAlpha, 0) ||
		math.IsNaN(aero.CmAlpha) || math.IsInf(aero.CmAlpha, 0) ||
		math.IsNaN(aero.XNP) || math.IsInf(aero.XNP, 0) ||
		math.IsNaN(aero.XCG) || math.IsInf(aero.XCG, 0) {
		return ModelHealthItem{
			ID:          "HEALTH-FORMAL-007",
			Category:    "Formal",
			Severity:    HealthFail,
			Title:       "Non-finite aerodynamic stability derivative",
			Detail:      "Live aero state contains NaN/Inf in CL_alpha, Cm_alpha, X_NP, or X_CG.",
			Remediation: "Inspect lifting surface geometry and re-run VLM aero evaluation.",
		}
	}
	if aero.MAC > 0 && aero.CLAlpha > 0.2 && (aero.XNP != 0 || aero.XCG != 0) {
		if code := formalaero.CheckStaticStability(aero.XNP, aero.XCG, aero.MAC, aero.CLAlpha, aero.CmAlpha, 2e-2); !code.OK() {
			return ModelHealthItem{
				ID:          "HEALTH-FORMAL-007",
				Category:    "Formal",
				Severity:    HealthFail,
				Title:       "Static stability sign inconsistency",
				Detail:      fmt.Sprintf("Formal guard: %s (X_NP=%.3f, X_CG=%.3f, MAC=%.3f, CL_a=%.2f, Cm_a=%.3f).", code, aero.XNP, aero.XCG, aero.MAC, aero.CLAlpha, aero.CmAlpha),
				Remediation: "Re-synchronize VLM moment reference (MRCCAD) with live aircraft CG.",
			}
		}
	}

	return ModelHealthItem{
		ID:       "HEALTH-FORMAL-007",
		Category: "Formal",
		Severity: HealthPass,
		Title:    "Formal physics invariants verified",
		Detail:   fmt.Sprintf("Lean-4 spec %s guards satisfied (mass, CG hull, geometry, stability sign).", formalaero.SpecSHA256[:12]),
	}
}

func fuselageHalfDimsAtX(f model.FuselageSpec, x float64) (float64, float64) {
	if len(f.Sections) == 0 {
		return 0, 0
	}
	relX := x - f.OriginCAD.X
	best := f.Sections[0]
	bestD := math.Abs(best.StationX - relX)
	for _, s := range f.Sections[1:] {
		if d := math.Abs(s.StationX - relX); d < bestD {
			bestD = d
			best = s
		}
	}
	return 0.5 * math.Max(best.Width, 0), 0.5 * math.Max(best.Height, 0)
}

func approxWingBBox(w model.WingSpec) math3d.BBox3 {
	bb := math3d.EmptyBBox3()
	xLE := w.OriginCAD.X
	for i, s := range w.Sections {
		if i > 0 {
			ds := math.Abs(s.SpanY - w.Sections[i-1].SpanY)
			sw := math.Max(-1.4, math.Min(1.4, s.SweepRad))
			xLE += ds * math.Tan(sw)
		}
		c := math.Max(s.Chord, 0.05)
		t := math.Max(0.02, c*math.Max(s.Airfoil.ThickMax, 0.06))
		y := w.OriginCAD.Y + s.SpanY
		z := w.OriginCAD.Z + s.SpanY*math.Sin(s.Dihedral)
		bb.Expand(math3d.Vec3{X: xLE, Y: y, Z: z - 0.5*t})
		bb.Expand(math3d.Vec3{X: xLE + c, Y: y, Z: z + 0.5*t})
		if w.Symmetric {
			bb.Expand(math3d.Vec3{X: xLE, Y: -y, Z: z - 0.5*t})
			bb.Expand(math3d.Vec3{X: xLE + c, Y: -y, Z: z + 0.5*t})
		}
	}
	return bb
}

func bboxOverlapFraction(a, b math3d.BBox3) float64 {
	dx := math.Min(a.Max.X, b.Max.X) - math.Max(a.Min.X, b.Min.X)
	dy := math.Min(a.Max.Y, b.Max.Y) - math.Max(a.Min.Y, b.Min.Y)
	dz := math.Min(a.Max.Z, b.Max.Z) - math.Max(a.Min.Z, b.Min.Z)
	if dx <= 0 || dy <= 0 || dz <= 0 {
		return 0
	}
	interVol := dx * dy * dz
	volA := math.Max(a.Max.X-a.Min.X, 1e-4) * math.Max(a.Max.Y-a.Min.Y, 1e-4) * math.Max(a.Max.Z-a.Min.Z, 1e-4)
	volB := math.Max(b.Max.X-b.Min.X, 1e-4) * math.Max(b.Max.Y-b.Min.Y, 1e-4) * math.Max(b.Max.Z-b.Min.Z, 1e-4)
	minVol := math.Min(volA, volB)
	if minVol <= 1e-9 {
		return 0
	}
	return interVol / minVol
}

func wingSignedTipY(w model.WingSpec) float64 {
	tipY := w.OriginCAD.Y
	if len(w.Sections) > 0 {
		tipY += w.Sections[len(w.Sections)-1].SpanY
	}
	return tipY
}
