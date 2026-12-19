package livebackend

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const stdGravityMPS2 = 9.80665

// PartBBox is the exact CAD-frame axis-aligned bounding box [X, Y, Z] in meters.
type PartBBox struct {
	Min [3]float64 `json:"min"`
	Max [3]float64 `json:"max"`
}

// FuselageEnvelopeSample reports the primary fuselage cross-section envelope at an axial X station.
type FuselageEnvelopeSample struct {
	Station      string  `json:"station"`
	XM           float64 `json:"x_m"`
	HalfWidthYM  float64 `json:"half_width_y_m"`
	TopZM        float64 `json:"top_z_m"`
	BottomZM     float64 `json:"bottom_z_m"`
	InsideXRange bool    `json:"inside_x_range"`
}

// BuildabilityBlocker is a single actionable buildability gate failure with numeric coordinate guidance.
type BuildabilityBlocker struct {
	RuleID      string `json:"rule_id"`
	ComponentID string `json:"component_id"`
	Message     string `json:"message"`
	FixHint     string `json:"fix_hint"`
}

// BuildabilitySummary summarizes the DFM physical buildability status for MCP agents.
type BuildabilitySummary struct {
	Status              string                `json:"status"`
	Buildable           bool                  `json:"buildable"`
	BlockerCount        int                   `json:"blocker_count"`
	FailingComponentIDs []string              `json:"failing_component_ids"`
	Blockers            []BuildabilityBlocker `json:"blockers"`
}

// PhysicsPulse provides an instant lightweight mass, balance, thrust, and packaging summary.
type PhysicsPulse struct {
	MassKg          float64 `json:"mass_kg"`
	CGXM            float64 `json:"cg_x_m"`
	StaticMarginPct float64 `json:"static_margin_pct"`
	TWRatio         float64 `json:"tw_ratio"`
	HardwareClashes int     `json:"hardware_clashes"`
}

// SpatialFeedback bundles component bounds, fuselage skin envelope samples,
// physical buildability blockers with concrete fix hints, a physics pulse,
// and full geometric/balance/clearance/plumbing telemetry.
type SpatialFeedback struct {
	PartBBoxM               PartBBox                       `json:"part_bbox_m"`
	FuselageEnvelopeAtX     []FuselageEnvelopeSample       `json:"fuselage_envelope_at_x"`
	Buildability            BuildabilitySummary            `json:"buildability"`
	PhysicsPulse            PhysicsPulse                   `json:"physics_pulse"`
	ComponentEnvelopes      []ComponentSpatialEnvelope     `json:"component_envelopes"`
	FuselageStationProfile  []FuselageStationProfileSample `json:"fuselage_station_profile"`
	WingStationCoords       []WingStationsReport           `json:"wing_station_coords"`
	BalanceAndPerformance   BalanceAndPerformance          `json:"balance_and_performance"`
	HardwareClearances      []HardwareItemClearance        `json:"hardware_clearances"`
	PlumbingSummary         PlumbingSummary                `json:"plumbing_summary"`
	PropulsionAirflowReport []PropulsionAirflowPath        `json:"propulsion_airflow_report"`
	AeroStabilityBreakdown  AeroStabilityBreakdown         `json:"aero_stability_breakdown"`
	FeasibilitySummary      FeasibilitySummary             `json:"feasibility_summary"`
}

// AttachSpatialFeedback computes SpatialFeedback for targetCompID and attaches
// its fields to out. It also satisfies the optional feedback interface checked
// by pkg/mcp.Server for built-in geometry mutations like wing_upsert.
func (lb *LiveBackend) AttachSpatialFeedback(out map[string]any, m *model.AircraftModel, targetCompID string) {
	if out == nil || m == nil {
		return
	}
	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()

	fb := buildSpatialFeedback(m, hw, targetCompID)
	attachSpatialFeedback(out, fb)
}

func attachSpatialFeedback(out map[string]any, fb SpatialFeedback) {
	if out == nil {
		return
	}
	out["part_bbox_m"] = fb.PartBBoxM
	out["fuselage_envelope_at_x"] = fb.FuselageEnvelopeAtX
	out["buildability"] = fb.Buildability
	out["physics_pulse"] = fb.PhysicsPulse
	out["component_envelopes"] = fb.ComponentEnvelopes
	out["fuselage_station_profile"] = fb.FuselageStationProfile
	out["wing_station_coords"] = fb.WingStationCoords
	out["balance_and_performance"] = fb.BalanceAndPerformance
	out["hardware_clearances"] = fb.HardwareClearances
	out["plumbing_summary"] = fb.PlumbingSummary
	out["propulsion_airflow_report"] = fb.PropulsionAirflowReport
	out["aero_stability_breakdown"] = fb.AeroStabilityBreakdown
	out["feasibility_summary"] = fb.FeasibilitySummary
}

// buildSpatialFeedback evaluates exact component bounds, fuselage attachment
// envelope samples, physical buildability blockers with numeric fix hints,
// an instant physics pulse, and rich geometric/balance/clearance telemetry.
func buildSpatialFeedback(m *model.AircraftModel, hw *hardware.HardwareLayout, targetCompID string) SpatialFeedback {
	bb := computeTargetBBox(m, hw, targetCompID)
	envSamples := sampleFuselageEnvelopeForTarget(m, hw, targetCompID)
	buildSummary := evaluateBuildabilitySummary(m, hw)
	pulse := computePhysicsPulse(m, hw)
	rt := computeRichTelemetry(m, hw)

	return SpatialFeedback{
		PartBBoxM:               bboxToPartBBox(bb),
		FuselageEnvelopeAtX:     envSamples,
		Buildability:            buildSummary,
		PhysicsPulse:            pulse,
		ComponentEnvelopes:      rt.ComponentEnvelopes,
		FuselageStationProfile:  rt.FuselageStationProfile,
		WingStationCoords:       rt.WingStationCoords,
		BalanceAndPerformance:   rt.BalanceAndPerformance,
		HardwareClearances:      rt.HardwareClearances,
		PlumbingSummary:         rt.PlumbingSummary,
		PropulsionAirflowReport: rt.PropulsionAirflowReport,
		AeroStabilityBreakdown:  rt.AeroStabilityBreakdown,
		FeasibilitySummary:      rt.FeasibilitySummary,
	}
}

func evaluateBuildabilitySummary(m *model.AircraftModel, hw *hardware.HardwareLayout) BuildabilitySummary {
	rep := dfm.EvaluateBuildability(m, hw)
	failing := make([]string, 0, len(rep.FailingComponentIDs))
	failing = append(failing, rep.FailingComponentIDs...)

	blockers := make([]BuildabilityBlocker, 0, rep.BlockerCount)
	for _, f := range rep.Findings {
		if f.Severity != dfm.SeverityBlock {
			continue
		}
		blockers = append(blockers, BuildabilityBlocker{
			RuleID:      f.RuleID,
			ComponentID: f.PartNumber,
			Message:     f.Message,
			FixHint:     enrichBuildabilityFixHint(m, hw, f),
		})
	}

	return BuildabilitySummary{
		Status:              string(rep.Status),
		Buildable:           rep.Buildable,
		BlockerCount:        rep.BlockerCount,
		FailingComponentIDs: failing,
		Blockers:            blockers,
	}
}

func enrichBuildabilityFixHint(m *model.AircraftModel, hw *hardware.HardwareLayout, f dfm.Finding) string {
	if m == nil {
		return f.RemediationHint
	}
	primary := findPrimaryFuselage(m)
	if primary == nil {
		return f.RemediationHint
	}
	fusMinX, fusMaxX := sfFuselageXRange(*primary)

	if f.RuleID == "BUILD-CONN-001" {
		if w := findWingByID(m, f.PartNumber); w != nil && len(w.Sections) > 0 {
			rootChord := w.Sections[0].Chord
			xMid := w.OriginCAD.X + 0.5*rootChord
			xClamped := clampFloat(xMid, fusMinX, fusMaxX)
			cZ, rY, rZ, dx := sfFuselageEnvelopeAt(*primary, xMid)
			if dx > 0 {
				cZ, rY, rZ, _ = sfFuselageEnvelopeAt(*primary, xClamped)
			}
			topZ := cZ + rZ
			botZ := cZ - rZ
			marginY := math.Min(0.02, 0.1*rY)
			marginZ := math.Min(0.02, 0.1*rZ)
			safeY := math.Max(0, rY-marginY)
			safeZLow := botZ + marginZ
			safeZHigh := topZ - marginZ
			if safeZLow > safeZHigh {
				safeZLow, safeZHigh = cZ, cZ
			}

			if strings.EqualFold(w.Role, "vstab") {
				if dx > 0 {
					targetX := clampFloat(fusMaxX-rootChord, fusMinX, fusMaxX)
					return fmt.Sprintf(
						"Wing root X=%.2fm lies outside fuselage [%.2f, %.2f]m; at X=%.2fm fuselage half-width is %.2fm (Z in [%.2f, %.2f]); set origin_cad_m[0] near %.2fm, origin_cad_m[1]=0.00m, and Z within [%.2f, %.2f] for >=40%% root-chord attachment",
						xMid, fusMinX, fusMaxX, xClamped, rY, botZ, topZ, targetX, safeZLow, safeZHigh,
					)
				}
				return fmt.Sprintf(
					"At X=%.2fm fuselage half-width is %.2fm (Z in [%.2f, %.2f]); set origin_cad_m[1]=0.00m (centerline) and Z within [%.2f, %.2f] for >=40%% root-chord attachment",
					xMid, rY, botZ, topZ, safeZLow, safeZHigh,
				)
			}

			if dx > 0 {
				targetX := clampFloat(0.5*(fusMinX+fusMaxX)-0.5*rootChord, fusMinX, math.Max(fusMinX, fusMaxX-rootChord))
				return fmt.Sprintf(
					"Wing root X=%.2fm lies outside fuselage [%.2f, %.2f]m; at X=%.2fm fuselage half-width is %.2fm (Z in [%.2f, %.2f]); set origin_cad_m[0] near %.2fm, origin_cad_m[1] <= %.2fm, and Z within [%.2f, %.2f] for >=40%% root-chord attachment",
					xMid, fusMinX, fusMaxX, xClamped, rY, botZ, topZ, targetX, safeY, safeZLow, safeZHigh,
				)
			}
			return fmt.Sprintf(
				"At X=%.2fm fuselage half-width is %.2fm (Z in [%.2f, %.2f]); set origin_cad_m[1] <= %.2fm and Z within [%.2f, %.2f] for >=40%% root-chord attachment",
				xMid, rY, botZ, topZ, safeY, safeZLow, safeZHigh,
			)
		}

		if secFus := findFuselageByID(m, f.PartNumber); secFus != nil && len(secFus.Sections) >= 2 {
			sMinX, sMaxX := sfFuselageXRange(*secFus)
			xMid := clampFloat(0.5*(sMinX+sMaxX), fusMinX, fusMaxX)
			cZ, rY, rZ, _ := sfFuselageEnvelopeAt(*primary, xMid)
			return fmt.Sprintf(
				"At X=%.2fm primary fuselage half-width is %.2fm (Z in [%.2f, %.2f]); shift %s origin_cad_m within |Y| <= %.2fm and Z in [%.2f, %.2f] for >=40%% attachment",
				xMid, rY, cZ-rZ, cZ+rZ, f.PartNumber, math.Max(0, rY-0.02), cZ-rZ, cZ+rZ,
			)
		}
	}

	if f.RuleID == "BUILD-HW-001" && hw != nil {
		if it := hw.Find(f.PartNumber); it != nil {
			xClamped := clampFloat(it.PositionCAD.X, fusMinX, fusMaxX)
			cZ, rY, rZ, _ := sfFuselageEnvelopeAt(*primary, xClamped)
			return fmt.Sprintf(
				"At X=%.2fm fuselage envelope is |Y| <= %.2fm, Z in [%.2f, %.2f] (fuselage X in [%.2f, %.2f]m); move hardware %s inside OML or mark external",
				xClamped, rY, cZ-rZ, cZ+rZ, fusMinX, fusMaxX, f.PartNumber,
			)
		}
	}

	return f.RemediationHint
}

func computePhysicsPulse(m *model.AircraftModel, hw *hardware.HardwareLayout) PhysicsPulse {
	if m == nil {
		return PhysicsPulse{}
	}
	mm := buildMassModel(m)
	ms, err := mm.Compute()
	massKg := 0.0
	cgX := m.Ref.MRCCAD.X
	if err == nil && isFiniteNum(ms.MassKg) && ms.MassKg > 0 {
		massKg = ms.MassKg
		cgX = ms.CGCAD.X
	}

	clashes := 0
	if hw != nil {
		if len(hw.Items) > 0 {
			hwMass := hardware.ComputeBuiltUpMass(m, hw, "")
			if isFiniteNum(hwMass.TotalMassKg) && hwMass.TotalMassKg > 1.0 {
				massKg = hwMass.TotalMassKg
				cgX = hwMass.CG.X
			}
		}
		packRep := hardware.AuditPackaging(m, hw)
		for _, iss := range packRep.Issues {
			if iss.Kind == hardware.IssueClash {
				clashes++
			}
		}
	}

	totalThrustN := 0.0
	for _, p := range m.Propulsion {
		if p.MaxThrustN > 0 && isFiniteNum(p.MaxThrustN) {
			totalThrustN += p.MaxThrustN * float64(max(1, p.Count))
		}
	}
	if hw != nil {
		if hwT := hw.TotalThrustN(); isFiniteNum(hwT) && hwT > totalThrustN {
			totalThrustN = hwT
		}
	}

	twRatio := 0.0
	if massKg > 1e-3 && totalThrustN > 0 {
		twRatio = totalThrustN / (massKg * stdGravityMPS2)
	}

	staticMarginPct := 0.0
	if m.Ref.CRef > 1e-6 && isFiniteNum(m.Ref.MRCCAD.X) && isFiniteNum(cgX) {
		staticMarginPct = ((m.Ref.MRCCAD.X - cgX) / m.Ref.CRef) * 100.0
	}

	return PhysicsPulse{
		MassKg:          sanitizeFinite(massKg, 0),
		CGXM:            sanitizeFinite(cgX, 0),
		StaticMarginPct: sanitizeFinite(staticMarginPct, 0),
		TWRatio:         sanitizeFinite(twRatio, 0),
		HardwareClashes: clashes,
	}
}

func sampleFuselageEnvelopeForTarget(m *model.AircraftModel, hw *hardware.HardwareLayout, targetCompID string) []FuselageEnvelopeSample {
	out := []FuselageEnvelopeSample{}
	primary := findPrimaryFuselage(m)
	if primary == nil {
		return out
	}

	type sampleReq struct {
		label string
		x     float64
	}
	var reqs []sampleReq

	if w := findWingByID(m, targetCompID); w != nil && len(w.Sections) > 0 {
		c := w.Sections[0].Chord
		reqs = []sampleReq{
			{label: "root_le", x: w.OriginCAD.X},
			{label: "mid_chord", x: w.OriginCAD.X + 0.5*c},
			{label: "root_te", x: w.OriginCAD.X + c},
		}
	} else if cs := findControlByID(m, targetCompID); cs != nil {
		if pw := findWingByID(m, cs.ParentID); pw != nil && len(pw.Sections) > 0 {
			c := pw.Sections[0].Chord
			reqs = []sampleReq{
				{label: "root_le", x: pw.OriginCAD.X},
				{label: "mid_chord", x: pw.OriginCAD.X + 0.5*c},
				{label: "root_te", x: pw.OriginCAD.X + c},
			}
		}
	} else if f := findFuselageByID(m, targetCompID); f != nil && len(f.Sections) >= 2 {
		minX, maxX := sfFuselageXRange(*f)
		reqs = []sampleReq{
			{label: "root_le", x: minX},
			{label: "mid_chord", x: 0.5 * (minX + maxX)},
			{label: "root_te", x: maxX},
		}
	} else if hw != nil && targetCompID != "" {
		if it := hw.Find(targetCompID); it != nil {
			halfL := 0.5 * it.LengthM
			reqs = []sampleReq{
				{label: "root_le", x: it.PositionCAD.X - halfL},
				{label: "mid_chord", x: it.PositionCAD.X},
				{label: "root_te", x: it.PositionCAD.X + halfL},
			}
		}
	} else if p := findPropulsionByID(m, targetCompID); p != nil {
		reqs = []sampleReq{
			{label: "engine_station", x: p.ThrustPointCAD.X},
		}
	}

	if len(reqs) == 0 {
		minX, maxX := sfFuselageXRange(*primary)
		reqs = []sampleReq{
			{label: "fwd_25pct", x: minX + 0.25*(maxX-minX)},
			{label: "mid_50pct", x: minX + 0.50*(maxX-minX)},
			{label: "aft_75pct", x: minX + 0.75*(maxX-minX)},
		}
	}

	out = make([]FuselageEnvelopeSample, 0, len(reqs))
	for _, r := range reqs {
		cZ, rY, rZ, dx := sfFuselageEnvelopeAt(*primary, r.x)
		out = append(out, FuselageEnvelopeSample{
			Station:      r.label,
			XM:           sanitizeFinite(r.x, 0),
			HalfWidthYM:  sanitizeFinite(rY, 0),
			TopZM:        sanitizeFinite(cZ+rZ, 0),
			BottomZM:     sanitizeFinite(cZ-rZ, 0),
			InsideXRange: dx == 0,
		})
	}
	return out
}

func computeTargetBBox(m *model.AircraftModel, hw *hardware.HardwareLayout, targetCompID string) math3d.BBox3 {
	if m == nil {
		return math3d.BBox3{}
	}
	if w := findWingByID(m, targetCompID); w != nil && len(w.Sections) > 0 {
		return sfWingBBox(*w)
	}
	if f := findFuselageByID(m, targetCompID); f != nil && len(f.Sections) > 0 {
		return sfFuselageBBox(*f)
	}
	if cs := findControlByID(m, targetCompID); cs != nil {
		if pw := findWingByID(m, cs.ParentID); pw != nil && len(pw.Sections) > 0 {
			return sfWingBBox(*pw)
		}
	}
	if hw != nil && targetCompID != "" {
		if it := hw.Find(targetCompID); it != nil {
			half := math3d.Vec3{X: 0.5 * it.LengthM, Y: 0.5 * it.WidthM, Z: 0.5 * it.HeightM}
			bb := math3d.EmptyBBox3()
			bb.Expand(it.PositionCAD.Sub(half))
			bb.Expand(it.PositionCAD.Add(half))
			if it.Symmetric && math.Abs(it.PositionCAD.Y) > 1e-6 {
				mir := math3d.Vec3{X: it.PositionCAD.X, Y: -it.PositionCAD.Y, Z: it.PositionCAD.Z}
				bb.Expand(mir.Sub(half))
				bb.Expand(mir.Add(half))
			}
			return bb
		}
	}
	if p := findPropulsionByID(m, targetCompID); p != nil {
		bb := math3d.EmptyBBox3()
		bb.Expand(p.ThrustPointCAD)
		return bb
	}
	return sfAircraftBBox(m)
}

func bboxToPartBBox(bb math3d.BBox3) PartBBox {
	if bb.IsEmpty() {
		return PartBBox{}
	}
	return PartBBox{
		Min: [3]float64{
			sanitizeFinite(bb.Min.X, 0),
			sanitizeFinite(bb.Min.Y, 0),
			sanitizeFinite(bb.Min.Z, 0),
		},
		Max: [3]float64{
			sanitizeFinite(bb.Max.X, 0),
			sanitizeFinite(bb.Max.Y, 0),
			sanitizeFinite(bb.Max.Z, 0),
		},
	}
}

func findPrimaryFuselage(m *model.AircraftModel) *model.FuselageSpec {
	if m == nil {
		return nil
	}
	bestIdx := -1
	bestLen := -1.0
	for i := range m.Geometry.Fuselages {
		f := &m.Geometry.Fuselages[i]
		if len(f.Sections) < 2 {
			continue
		}
		minX, maxX := sfFuselageXRange(*f)
		if length := maxX - minX; isFiniteNum(length) && length > bestLen {
			bestLen = length
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return nil
	}
	return &m.Geometry.Fuselages[bestIdx]
}

func findWingByID(m *model.AircraftModel, id string) *model.WingSpec {
	if m == nil || id == "" {
		return nil
	}
	for i := range m.Geometry.Wings {
		if m.Geometry.Wings[i].ID == id {
			return &m.Geometry.Wings[i]
		}
	}
	return nil
}

func findFuselageByID(m *model.AircraftModel, id string) *model.FuselageSpec {
	if m == nil || id == "" {
		return nil
	}
	for i := range m.Geometry.Fuselages {
		if m.Geometry.Fuselages[i].ID == id {
			return &m.Geometry.Fuselages[i]
		}
	}
	return nil
}

func findControlByID(m *model.AircraftModel, id string) *model.ControlSurfaceSpec {
	if m == nil || id == "" {
		return nil
	}
	for i := range m.Geometry.Controls {
		if m.Geometry.Controls[i].ID == id {
			return &m.Geometry.Controls[i]
		}
	}
	return nil
}

func findPropulsionByID(m *model.AircraftModel, id string) *model.PropulsionSpec {
	if m == nil || id == "" {
		return nil
	}
	for i := range m.Propulsion {
		if m.Propulsion[i].ID == id {
			return &m.Propulsion[i]
		}
	}
	return nil
}

func sfFuselageXRange(f model.FuselageSpec) (float64, float64) {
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

func sfFuselageEnvelopeAt(f model.FuselageSpec, x float64) (cZ, rY, rZ, dx float64) {
	secs := f.Sections
	if len(secs) == 0 {
		return 0, 0, 0, math.Inf(1)
	}
	xFirst := f.OriginCAD.X + secs[0].StationX
	xLast := f.OriginCAD.X + secs[len(secs)-1].StationX
	if x < xFirst {
		return f.OriginCAD.Z + secs[0].CenterZ, 0.5 * secs[0].Width, 0.5 * secs[0].Height, xFirst - x
	}
	if x > xLast {
		last := secs[len(secs)-1]
		return f.OriginCAD.Z + last.CenterZ, 0.5 * last.Width, 0.5 * last.Height, x - xLast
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

func sfFuselageBBox(f model.FuselageSpec) math3d.BBox3 {
	bb := math3d.EmptyBBox3()
	for _, s := range f.Sections {
		x := f.OriginCAD.X + s.StationX
		rY := 0.5 * s.Width
		rZ := 0.5 * s.Height
		cZ := f.OriginCAD.Z + s.CenterZ
		bb.Expand(math3d.Vec3{X: x, Y: f.OriginCAD.Y - rY, Z: cZ - rZ})
		bb.Expand(math3d.Vec3{X: x, Y: f.OriginCAD.Y + rY, Z: cZ + rZ})
	}
	return bb
}

func sfWingBBox(w model.WingSpec) math3d.BBox3 {
	bb := math3d.EmptyBBox3()
	if len(w.Sections) == 0 {
		return bb
	}
	dihedrals := sfEffectiveWingDihedrals(w)
	curLE := w.OriginCAD
	for i, sec := range w.Sections {
		sinD, cosD := math.Sincos(dihedrals[i])
		if i > 0 {
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			dxLE := ds*sfSafeTanSweep(sec.SweepRad) + sec.SweepFrac*(prev.Chord-sec.Chord)
			curLE = math3d.Vec3{
				X: curLE.X + dxLE,
				Y: curLE.Y + ds*cosD,
				Z: curLE.Z + ds*sinD,
			}
		} else {
			curLE = math3d.Vec3{
				X: w.OriginCAD.X,
				Y: w.OriginCAD.Y + sec.SpanY*cosD,
				Z: w.OriginCAD.Z + sec.SpanY*sinD,
			}
		}
		stLE := curLE.Add(sec.OffsetCAD)
		halfT := 0.5 * sfAirfoilThicknessRatio(sec.Airfoil) * sec.Chord
		offY := halfT * math.Abs(sinD)
		offZ := halfT * math.Abs(cosD)
		bb.Expand(math3d.Vec3{X: stLE.X, Y: stLE.Y - offY, Z: stLE.Z - offZ})
		bb.Expand(math3d.Vec3{X: stLE.X + sec.Chord, Y: stLE.Y + offY, Z: stLE.Z + offZ})
		if w.Symmetric {
			bb.Expand(math3d.Vec3{X: stLE.X, Y: -stLE.Y - offY, Z: stLE.Z - offZ})
			bb.Expand(math3d.Vec3{X: stLE.X + sec.Chord, Y: -stLE.Y + offY, Z: stLE.Z + offZ})
		}
	}
	return bb
}

func sfAircraftBBox(m *model.AircraftModel) math3d.BBox3 {
	bb := math3d.EmptyBBox3()
	if m == nil {
		return bb
	}
	for _, f := range m.Geometry.Fuselages {
		fbb := sfFuselageBBox(f)
		if !fbb.IsEmpty() {
			bb.Expand(fbb.Min)
			bb.Expand(fbb.Max)
		}
	}
	for _, w := range m.Geometry.Wings {
		wbb := sfWingBBox(w)
		if !wbb.IsEmpty() {
			bb.Expand(wbb.Min)
			bb.Expand(wbb.Max)
		}
	}
	return bb
}

func sfAirfoilThicknessRatio(af model.AirfoilSpec) float64 {
	if af.ThickMax > 0 && isFiniteNum(af.ThickMax) {
		return af.ThickMax
	}
	afType := strings.ToLower(strings.TrimSpace(af.Type))
	code := strings.ToLower(strings.TrimSpace(af.Code))
	recognized := afType == "naca4" || afType == "naca5" || afType == "naca6" ||
		afType == "sc2" || afType == "biconvex" || afType == "diamond" ||
		strings.HasPrefix(code, "naca") || strings.HasPrefix(code, "sc(2)") ||
		strings.HasPrefix(code, "sc2") || strings.HasPrefix(code, "biconvex") ||
		strings.HasPrefix(code, "diamond")
	if !recognized && len(code) >= 4 && len(code) <= 5 {
		allDigits := true
		for i := 0; i < len(code); i++ {
			if code[i] < '0' || code[i] > '9' {
				allDigits = false
				break
			}
		}
		recognized = allDigits
	}
	if recognized && len(code) >= 2 {
		tail := code[len(code)-2:]
		if n, err := strconv.Atoi(tail); err == nil && n > 0 && n <= 40 {
			return float64(n) / 100.0
		}
	}
	return 0.12
}

//syubil:no_nan
func clampFloat(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func isFiniteNum(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
