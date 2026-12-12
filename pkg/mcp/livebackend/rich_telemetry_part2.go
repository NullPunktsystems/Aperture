package livebackend

import (
	"context"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

func pointInsideFuselageEnvelope(f model.FuselageSpec, pt math3d.Vec3) bool {
	if len(f.Sections) < 2 {
		return false
	}
	minX, maxX := sfFuselageXRange(f)
	if pt.X < minX-1e-6 || pt.X > maxX+1e-6 {
		return false
	}
	cZ, rY, rZ, _, _ := sfFuselageProfileAt(f, pt.X)
	if rY <= 1e-5 || rZ <= 1e-5 {
		return false
	}
	dy := (pt.Y - f.OriginCAD.Y) / rY
	dz := (pt.Z - cZ) / rZ
	return dy*dy+dz*dz <= 1.0+1e-6
}

func computeBalanceAndPerformance(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	plumbing PlumbingSummary,
) BalanceAndPerformance {
	if m == nil {
		return BalanceAndPerformance{FlyableVerdict: "UNDERPOWERED"}
	}

	mm := buildMassModel(m)
	ms, err := mm.Compute()
	massKg := 0.0
	cgX := m.Ref.MRCCAD.X
	if err == nil && isFiniteNum(ms.MassKg) && ms.MassKg > 0 {
		massKg = ms.MassKg
		cgX = ms.CGCAD.X
	}

	wettedM2, fineness := estimateWettedAreaAndFineness(m)
	fuelCGShiftM := 0.0
	powerMarginKW := 0.0
	thermalMarginKW := 0.0

	if hw != nil {
		if len(hw.Items) > 0 {
			hwMass := hardware.ComputeBuiltUpMass(m, hw, "")
			if isFiniteNum(hwMass.TotalMassKg) && hwMass.TotalMassKg > 1.0 {
				massKg = hwMass.TotalMassKg
				cgX = hwMass.CG.X
			}
			if isFiniteNum(hwMass.WettedAreaM2) && hwMass.WettedAreaM2 > 0 {
				wettedM2 = hwMass.WettedAreaM2
			}
			if isFiniteNum(hwMass.CGShiftM) {
				fuelCGShiftM = hwMass.CGShiftM
			}
		}
		packRep := hardware.AuditPackaging(m, hw)
		powerMarginKW = sanitizeFinite(packRep.PowerMarginKW, 0)
		thermalMarginKW = sanitizeFinite(packRep.ThermalMarginKW, 0)
	}

	acX := sanitizeFinite(m.Ref.MRCCAD.X, 0)
	npX := estimateNeutralPointX(m)
	mac := m.Ref.CRef
	staticMarginPct := 0.0
	fuelShiftPctMAC := 0.0
	if mac > 1e-6 && isFiniteNum(npX) && isFiniteNum(cgX) {
		staticMarginPct = ((npX - cgX) / mac) * 100.0
		fuelShiftPctMAC = (fuelCGShiftM / mac) * 100.0
	}

	var dryThrustN, abThrustN float64
	for _, p := range m.Propulsion {
		cnt := float64(max(1, p.Count))
		if p.MaxThrustN > 0 && isFiniteNum(p.MaxThrustN) {
			dryThrustN += p.MaxThrustN * cnt
		}
		ab := p.MaxABThrustN
		if ab <= 0 {
			ab = p.MaxThrustN
		}
		if ab > 0 && isFiniteNum(ab) {
			abThrustN += ab * cnt
		}
	}
	if hw != nil {
		var hwDryN, hwABN float64
		for _, it := range hw.Items {
			if it.Category != hardware.CategoryEngine {
				continue
			}
			cnt := float64(it.InstanceCount())
			dKN := it.ThrustSLkN
			aKN := it.ThrustSLkN
			if entry, ok := hardware.Lookup(it.CatalogID); ok {
				if entry.DryThrustKN > 0 {
					dKN = entry.DryThrustKN
				}
				if entry.ABThrustKN > 0 {
					aKN = entry.ABThrustKN
				}
			}
			if aKN < dKN {
				aKN = dKN
			}
			if isFiniteNum(dKN) && dKN > 0 {
				hwDryN += dKN * 1000.0 * cnt
			}
			if isFiniteNum(aKN) && aKN > 0 {
				hwABN += aKN * 1000.0 * cnt
			}
		}
		if hwDryN > dryThrustN {
			dryThrustN = hwDryN
		}
		if hwABN > abThrustN {
			abThrustN = hwABN
		}
	}

	twDry := 0.0
	twAB := 0.0
	if massKg > 1e-3 {
		twDry = dryThrustN / (massKg * stdGravityMPS2)
		twAB = abThrustN / (massKg * stdGravityMPS2)
	}

	wingLoading := 0.0
	aspectRatio := 0.0
	if m.Ref.SRef > 1e-6 {
		wingLoading = massKg / m.Ref.SRef
		aspectRatio = (m.Ref.BRef * m.Ref.BRef) / m.Ref.SRef
	}

	minTW := 0.22
	if isFBWRelaxedAircraft(m) {
		minTW = 0.45
	}
	bestTW := math.Max(twDry, twAB)
	targetDeltaXCm := 0.0
	if mac > 1e-6 {
		targetDeltaXCm = (0.08*mac - (npX - cgX)) * 100.0
	}

	var verdict, fixHint string
	switch {
	case massKg > 0 && bestTW < minTW:
		verdict = "UNDERPOWERED"
		neededKN := math.Max(0, (minTW-bestTW)*massKg*stdGravityMPS2/1000.0)
		fixHint = fmt.Sprintf(
			"T/W=%.2f (AB %.2f) is below %.2f minimum; add %.1f kN thrust or reduce mass (static margin %+.1f%% MAC; shift wing %+.1f cm for +8.0%%)",
			twDry, twAB, minTW, neededKN, staticMarginPct, targetDeltaXCm,
		)
	case staticMarginPct >= 2.0:
		verdict = "STABLE_FLYABLE"
		fixHint = fmt.Sprintf(
			"Static margin %+.1f%% MAC and T/W=%.2f (AB %.2f) are flyable; shift main_wing %+.1f cm (or fuel/CG %+.1f cm) to target +8.0%% MAC",
			staticMarginPct, twDry, twAB, targetDeltaXCm, -targetDeltaXCm,
		)
	case staticMarginPct >= -8.0 && isFBWRelaxedAircraft(m):
		verdict = "FBW_REQUIRED_RELAXED"
		fixHint = fmt.Sprintf(
			"Relaxed stability (%+.1f%% MAC) requires active FBW/SAS; shift main_wing aft %.1f cm (or fuel/CG forward %.1f cm) to hit +8.0%% static margin",
			staticMarginPct, math.Abs(targetDeltaXCm), math.Abs(targetDeltaXCm),
		)
	default:
		verdict = "UNSTABLE_AFT_CG"
		fixHint = fmt.Sprintf(
			"Aft CG instability (%+.1f%% MAC); shift main_wing aft %.1f cm (or shift fuel/hardware forward %.1f cm) to hit +8.0%% static margin",
			staticMarginPct, math.Abs(targetDeltaXCm), math.Abs(targetDeltaXCm),
		)
	}

	return BalanceAndPerformance{
		CGXM:                  sanitizeFinite(cgX, 0),
		ACXM:                  sanitizeFinite(acX, 0),
		NeutralPointXM:        sanitizeFinite(npX, 0),
		StaticMarginPct:       sanitizeFinite(staticMarginPct, 0),
		WingLoadingKgM2:       sanitizeFinite(wingLoading, 0),
		TWDry:                 sanitizeFinite(twDry, 0),
		TWAB:                  sanitizeFinite(twAB, 0),
		WettedAreaM2:          sanitizeFinite(wettedM2, 0),
		FinenessRatio:         sanitizeFinite(fineness, 0),
		AspectRatio:           sanitizeFinite(aspectRatio, 0),
		InletRecoveryEta:      plumbing.InletRecoveryEta,
		InstalledThrustScale:  plumbing.InstalledThrustScale,
		TSFCFactor:            plumbing.TSFCFactor,
		PowerMarginKW:         powerMarginKW,
		ThermalMarginKW:       thermalMarginKW,
		FuelBurnCGShiftPctMAC: sanitizeFinite(fuelShiftPctMAC, 0),
		FlyableVerdict:        verdict,
		FixHint:               fixHint,
	}
}

func computeHardwareClearances(m *model.AircraftModel, hw *hardware.HardwareLayout) []HardwareItemClearance {
	if hw == nil || len(hw.Items) == 0 {
		return []HardwareItemClearance{}
	}
	type itemBoxes struct {
		item  hardware.HardwareItem
		boxes []math3d.BBox3
	}
	placed := make([]itemBoxes, len(hw.Items))
	for i, it := range hw.Items {
		placed[i] = itemBoxes{item: it, boxes: it.InstanceBBoxes()}
	}

	out := make([]HardwareItemClearance, 0, len(placed))
	for i, p := range placed {
		minSkinM := math.Inf(1)
		if m != nil && len(m.Geometry.Fuselages) > 0 {
			for _, bb := range p.boxes {
				for _, corner := range aabbCorners(bb) {
					cM := pointSignedClearanceToAircraftM(m, corner)
					if cM < minSkinM {
						minSkinM = cM
					}
				}
			}
		}
		if math.IsInf(minSkinM, 1) {
			minSkinM = 0
		}

		nearestID := ""
		minGapM := math.Inf(1)
		for j, other := range placed {
			if i == j {
				continue
			}
			for _, ba := range p.boxes {
				for _, bb := range other.boxes {
					g := aabbSignedGapM(ba, bb)
					if g < minGapM {
						minGapM = g
						nearestID = other.item.ID
					}
				}
			}
		}
		if math.IsInf(minGapM, 1) {
			minGapM = 0
		}

		fitsInside := p.item.Mount == hardware.MountExternal || minSkinM >= -0.005
		out = append(out, HardwareItemClearance{
			ID:                 p.item.ID,
			Name:               p.item.Name,
			Category:           string(p.item.Category),
			Mount:              string(p.item.Mount),
			MinSkinClearanceMM: sanitizeFinite(minSkinM*1000.0, 0),
			OMLClearanceM:      sanitizeFinite(minSkinM, 0),
			FitsInsideOML:      fitsInside,
			NearestItem:        nearestID,
			NearestPartID:      nearestID,
			GapMM:              sanitizeFinite(minGapM*1000.0, 0),
			NearestGapM:        sanitizeFinite(minGapM, 0),
		})
	}
	return out
}

func aabbCorners(b math3d.BBox3) [8]math3d.Vec3 {
	return [8]math3d.Vec3{
		{X: b.Min.X, Y: b.Min.Y, Z: b.Min.Z},
		{X: b.Max.X, Y: b.Min.Y, Z: b.Min.Z},
		{X: b.Min.X, Y: b.Max.Y, Z: b.Min.Z},
		{X: b.Max.X, Y: b.Max.Y, Z: b.Min.Z},
		{X: b.Min.X, Y: b.Min.Y, Z: b.Max.Z},
		{X: b.Max.X, Y: b.Min.Y, Z: b.Max.Z},
		{X: b.Min.X, Y: b.Max.Y, Z: b.Max.Z},
		{X: b.Max.X, Y: b.Max.Y, Z: b.Max.Z},
	}
}

func pointSignedClearanceToAircraftM(m *model.AircraftModel, pt math3d.Vec3) float64 {
	best := math.Inf(-1)
	for _, f := range m.Geometry.Fuselages {
		if len(f.Sections) < 2 {
			continue
		}
		minX, maxX := sfFuselageXRange(f)
		axialClear := math.Min(pt.X-minX, maxX-pt.X)
		xClamped := clampFloat(pt.X, minX, maxX)
		cZ, rY, rZ, _, _ := sfFuselageProfileAt(f, xClamped)
		dy := pt.Y - f.OriginCAD.Y
		dz := pt.Z - cZ
		var radClear float64
		if rY > 1e-6 && rZ > 1e-6 {
			rho := math.Hypot(dy/rY, dz/rZ)
			if rho < 1e-9 {
				radClear = math.Min(rY, rZ)
			} else {
				rLocal := math.Hypot(dy, dz) / rho
				radClear = rLocal * (1.0 - rho)
			}
		} else {
			radClear = -math.Hypot(dy, dz)
		}
		cand := math.Min(axialClear, radClear)
		if cand > best {
			best = cand
		}
	}
	for _, nac := range m.Geometry.Nacelles {
		l := math.Max(0.2, nac.Length)
		ri := 0.5 * math.Max(0.1, nac.InletDia)
		re := 0.5 * math.Max(0.1, nac.ExitDia)
		ys := []float64{nac.OriginCAD.Y}
		if nac.Symmetric && math.Abs(nac.OriginCAD.Y) > 1e-4 {
			ys = append(ys, -nac.OriginCAD.Y)
		}
		for _, oy := range ys {
			minX, maxX := nac.OriginCAD.X, nac.OriginCAD.X+l
			axialClear := math.Min(pt.X-minX, maxX-pt.X)
			t := clampFloat((pt.X-minX)/l, 0, 1)
			r := ri + t*(re-ri)
			radClear := r - math.Hypot(pt.Y-oy, pt.Z-nac.OriginCAD.Z)
			cand := math.Min(axialClear, radClear)
			if cand > best {
				best = cand
			}
		}
	}
	if math.IsInf(best, -1) {
		return 0
	}
	return best
}

func aabbSignedGapM(a, b math3d.BBox3) float64 {
	dx := math.Max(0, math.Max(a.Min.X-b.Max.X, b.Min.X-a.Max.X))
	dy := math.Max(0, math.Max(a.Min.Y-b.Max.Y, b.Min.Y-a.Max.Y))
	dz := math.Max(0, math.Max(a.Min.Z-b.Max.Z, b.Min.Z-a.Max.Z))
	if dx > 0 || dy > 0 || dz > 0 {
		return math.Sqrt(dx*dx + dy*dy + dz*dz)
	}
	ovX := math.Min(a.Max.X, b.Max.X) - math.Max(a.Min.X, b.Min.X)
	ovY := math.Min(a.Max.Y, b.Max.Y) - math.Max(a.Min.Y, b.Min.Y)
	ovZ := math.Min(a.Max.Z, b.Max.Z) - math.Max(a.Min.Z, b.Min.Z)
	return -math.Min(ovX, math.Min(ovY, ovZ))
}

func (lb *LiveBackend) handleAircraftInspect(_ context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	detail := strings.ToLower(strings.TrimSpace(stringArg(args, "detail")))
	if detail == "" {
		detail = "summary"
	}

	var filterSet map[string]bool
	if rawIDs, ok := args["component_ids"].([]any); ok && len(rawIDs) > 0 {
		filterSet = make(map[string]bool, len(rawIDs))
		for _, v := range rawIDs {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				filterSet[strings.TrimSpace(s)] = true
			}
		}
	}

	wings := m.Geometry.Wings
	fuselages := m.Geometry.Fuselages
	controls := m.Geometry.Controls
	propulsion := m.Propulsion
	if len(filterSet) > 0 {
		filteredW := make([]model.WingSpec, 0, len(wings))
		for _, w := range wings {
			if filterSet[w.ID] {
				filteredW = append(filteredW, w)
			}
		}
		wings = filteredW

		filteredF := make([]model.FuselageSpec, 0, len(fuselages))
		for _, f := range fuselages {
			if filterSet[f.ID] {
				filteredF = append(filteredF, f)
			}
		}
		fuselages = filteredF

		filteredC := make([]model.ControlSurfaceSpec, 0, len(controls))
		for _, c := range controls {
			if filterSet[c.ID] || filterSet[c.ParentID] {
				filteredC = append(filteredC, c)
			}
		}
		controls = filteredC

		filteredP := make([]model.PropulsionSpec, 0, len(propulsion))
		for _, p := range propulsion {
			if filterSet[p.ID] {
				filteredP = append(filteredP, p)
			}
		}
		propulsion = filteredP
	}

	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	hwCount := 0
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
		hwCount = len(hw.Items)
	}
	lb.mu.RUnlock()

	rt := computeRichTelemetry(m, hw)
	buildSummary := evaluateBuildabilitySummary(m, hw)
	pulse := computePhysicsPulse(m, hw)

	out := map[string]any{
		"revision_id":    m.Revision,
		"name":           m.Meta.Name,
		"detail":         detail,
		"hardware_count": hwCount,
		"reference": map[string]any{
			"s_ref_m2":       m.Ref.SRef,
			"b_ref_m":        m.Ref.BRef,
			"mac_m":          m.Ref.CRef,
			"moment_ref_cad": []float64{m.Ref.MRCCAD.X, m.Ref.MRCCAD.Y, m.Ref.MRCCAD.Z},
		},
		"wings":                     wings,
		"fuselages":                 fuselages,
		"controls":                  controls,
		"propulsion":                propulsion,
		"buildability":              buildSummary,
		"physics_pulse":             pulse,
		"component_envelopes":       rt.ComponentEnvelopes,
		"balance_and_performance":   rt.BalanceAndPerformance,
		"wing_station_coords":       rt.WingStationCoords,
		"fuselage_station_profile":  rt.FuselageStationProfile,
		"plumbing_summary":          rt.PlumbingSummary,
		"propulsion_airflow_report": rt.PropulsionAirflowReport,
		"aero_stability_breakdown":  rt.AeroStabilityBreakdown,
		"feasibility_summary":       rt.FeasibilitySummary,
		"hardware_clearances":       rt.HardwareClearances,
	}

	if detail == "full" {
		out["part_bbox_m"] = bboxToPartBBox(sfAircraftBBox(m))
	}
	return out, nil
}

func materialMeltLimitK(spec string) float64 {
	s := strings.ToLower(strings.TrimSpace(spec))
	switch {
	case strings.Contains(s, "inconel"), strings.Contains(s, "718"), strings.Contains(s, "nickel"):
		return 1530.0
	case strings.Contains(s, "ti"), strings.Contains(s, "titanium"):
		return 1875.0
	case strings.Contains(s, "steel"), strings.Contains(s, "cr-mo"):
		return 1650.0
	case strings.Contains(s, "cfrp"), strings.Contains(s, "carbon"), strings.Contains(s, "composite"), strings.Contains(s, "im7"):
		return 520.0
	case strings.Contains(s, "7075"), strings.Contains(s, "2024"), strings.Contains(s, "6061"), strings.Contains(s, "al"):
		return 750.0
	default:
		return 750.0
	}
}

func computeComponentSpatialEnvelopes(m *model.AircraftModel, hw *hardware.HardwareLayout) []ComponentSpatialEnvelope {
	if m == nil {
		return []ComponentSpatialEnvelope{}
	}
	out := make([]ComponentSpatialEnvelope, 0, len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+len(m.Geometry.Nacelles)+8)
	makeEnv := func(id, name, kind, role string, bb math3d.BBox3, shellMM float64, rotDeg [3]float64) ComponentSpatialEnvelope {
		if bb.IsEmpty() {
			return ComponentSpatialEnvelope{
				ID: id, Name: name, Kind: kind, Role: role,
				ShellThicknessMM: sanitizeFinite(shellMM, 0),
				RotationDeg:      rotDeg,
			}
		}
		lenX := math.Max(0, bb.Max.X-bb.Min.X)
		widY := math.Max(0, bb.Max.Y-bb.Min.Y)
		hgtZ := math.Max(0, bb.Max.Z-bb.Min.Z)
		return ComponentSpatialEnvelope{
			ID:   id,
			Name: name,
			Kind: kind,
			Role: role,
			BBoxMin: [3]float64{
				sanitizeFinite(bb.Min.X, 0),
				sanitizeFinite(bb.Min.Y, 0),
				sanitizeFinite(bb.Min.Z, 0),
			},
			BBoxMax: [3]float64{
				sanitizeFinite(bb.Max.X, 0),
				sanitizeFinite(bb.Max.Y, 0),
				sanitizeFinite(bb.Max.Z, 0),
			},
			Centroid: [3]float64{
				sanitizeFinite(0.5*(bb.Min.X+bb.Max.X), 0),
				sanitizeFinite(0.5*(bb.Min.Y+bb.Max.Y), 0),
				sanitizeFinite(0.5*(bb.Min.Z+bb.Max.Z), 0),
			},
			SpanM:            sanitizeFinite(widY, 0),
			LengthM:          sanitizeFinite(lenX, 0),
			MaxWidthM:        sanitizeFinite(widY, 0),
			MaxHeightM:       sanitizeFinite(hgtZ, 0),
			ShellThicknessMM: sanitizeFinite(shellMM, 0),
			RotationDeg:      rotDeg,
		}
	}

	for _, f := range m.Geometry.Fuselages {
		shellMM := f.ShellThicknessM * 1000.0
		if shellMM <= 0 {
			if f.IsCanopy() {
				shellMM = 18.0
			} else {
				shellMM = 2.5
			}
		}
		out = append(out, makeEnv(f.ID, f.Name, "fuselage", f.Role, sfFuselageBBox(f), shellMM, [3]float64{0, 0, 0}))
	}
	for _, w := range m.Geometry.Wings {
		bb := sfWingBBox(w)
		dihDeg := 0.0
		sweepDeg := 0.0
		if len(w.Sections) > 0 {
			dihs := sfEffectiveWingDihedrals(w)
			dihDeg = dihs[len(dihs)-1] * 180.0 / math.Pi
			if len(w.Sections) > 1 {
				sweepDeg = w.Sections[1].SweepRad * 180.0 / math.Pi
			} else {
				sweepDeg = w.Sections[0].SweepRad * 180.0 / math.Pi
			}
		}
		pitchDeg := w.Incidence * 180.0 / math.Pi
		skinMM := 2.0
		if strings.Contains(strings.ToLower(m.Structure.MaterialSpec), "ti") {
			skinMM = 2.5
		}
		out = append(out, makeEnv(w.ID, w.Name, "wing", w.Role, bb, skinMM, [3]float64{
			sanitizeFinite(dihDeg, 0),
			sanitizeFinite(pitchDeg, 0),
			sanitizeFinite(sweepDeg, 0),
		}))
	}
	for _, nac := range m.Geometry.Nacelles {
		r := 0.5 * math.Max(nac.InletDia, nac.ExitDia)
		if r <= 0 {
			r = 0.25
		}
		l := math.Max(0.2, nac.Length)
		bb := math3d.EmptyBBox3()
		ys := []float64{nac.OriginCAD.Y}
		if nac.Symmetric && math.Abs(nac.OriginCAD.Y) > 1e-4 {
			ys = append(ys, -nac.OriginCAD.Y)
		}
		for _, oy := range ys {
			bb.Expand(math3d.Vec3{X: nac.OriginCAD.X, Y: oy - r, Z: nac.OriginCAD.Z - r})
			bb.Expand(math3d.Vec3{X: nac.OriginCAD.X + l, Y: oy + r, Z: nac.OriginCAD.Z + r})
		}
		out = append(out, makeEnv(nac.ID, nac.Name, "nacelle", "nacelle", bb, 3.0, [3]float64{0, 0, 0}))
	}
	if hw != nil {
		for _, it := range hw.Items {
			bb := math3d.EmptyBBox3()
			for _, b := range it.InstanceBBoxes() {
				bb.Expand(b.Min)
				bb.Expand(b.Max)
			}
			out = append(out, makeEnv(it.ID, it.Name, "hardware", string(it.Category), bb, 0, [3]float64{0, 0, 0}))
		}
	}
	return out
}

func computePropulsionAirflowReport(m *model.AircraftModel, hw *hardware.HardwareLayout, plumbing PlumbingSummary) []PropulsionAirflowPath {
	out := make([]PropulsionAirflowPath, 0, max(len(plumbing.Exhausts), len(m.Propulsion)))
	meltLimitK := 750.0
	if m != nil {
		meltLimitK = materialMeltLimitK(m.Structure.MaterialSpec)
	}

	// Build map of air tunnels by engine ID.
	tunnelsByEng := make(map[string]hardware.AirTunnelRoute, len(plumbing.AirTunnels))
	for _, t := range plumbing.AirTunnels {
		tunnelsByEng[t.EngineID] = t
	}

	// Build map of hardware items by ID for name/position lookup.
	hwByID := make(map[string]hardware.HardwareItem)
	if hw != nil {
		for _, it := range hw.Items {
			hwByID[it.ID] = it
		}
	}

	for _, ex := range plumbing.Exhausts {
		tun, hasTun := tunnelsByEng[ex.EngineID]
		engName := ex.EngineID
		compFace := ex.PlumeOriginCAD
		nozzleExit := ex.PlumeOriginCAD
		if it, ok := hwByID[ex.EngineID]; ok {
			engName = it.Name
			compFace = math3d.Vec3{X: it.PositionCAD.X - 0.5*it.LengthM, Y: it.PositionCAD.Y, Z: it.PositionCAD.Z}
			if nozzleExit == (math3d.Vec3{}) {
				nozzleExit = math3d.Vec3{X: it.PositionCAD.X + 0.5*it.LengthM, Y: it.PositionCAD.Y, Z: it.PositionCAD.Z}
			}
		}

		intakeFace := compFace
		ductPath := make([][3]float64, 0, len(tun.Waypoints)+2)
		if hasTun && len(tun.Waypoints) > 0 {
			intakeFace = tun.Waypoints[0]
			for _, wp := range tun.Waypoints {
				ductPath = append(ductPath, [3]float64{sanitizeFinite(wp.X, 0), sanitizeFinite(wp.Y, 0), sanitizeFinite(wp.Z, 0)})
			}
		} else {
			ductPath = append(ductPath,
				[3]float64{sanitizeFinite(intakeFace.X, 0), sanitizeFinite(intakeFace.Y, 0), sanitizeFinite(intakeFace.Z, 0)},
				[3]float64{sanitizeFinite(compFace.X, 0), sanitizeFinite(compFace.Y, 0), sanitizeFinite(compFace.Z, 0)},
			)
		}

		plumeLen := ex.PlumeLengthM
		if plumeLen <= 0 {
			plumeLen = 6.0
		}
		exitVec := [3]float64{1, 0, 0}
		centerline := make([][3]float64, 0, 5)
		for k := 0; k <= 4; k++ {
			frac := float64(k) / 4.0
			centerline = append(centerline, [3]float64{
				sanitizeFinite(nozzleExit.X+frac*plumeLen, 0),
				sanitizeFinite(nozzleExit.Y, 0),
				sanitizeFinite(nozzleExit.Z, 0),
			})
		}

		closestID := "none"
		closestDist := math.Inf(1)
		predTempK := 300.0
		matLimit := meltLimitK
		thermalSafe := true

		// Check explicit plume hazards first (highest fidelity thermal impingement).
		for _, h := range ex.PlumeHazards {
			d := math.Max(0, h.GapM)
			if h.PlumeTempK > predTempK {
				predTempK = h.PlumeTempK
				closestID = h.TargetID
				closestDist = d
				if h.MaterialMeltK > 0 {
					matLimit = h.MaterialMeltK
				}
			}
			if h.MeltsMetal || (h.MaterialLimitK > 0 && h.PlumeTempK > h.MaterialLimitK) {
				thermalSafe = false
			}
		}
		// Also measure geometric proximity from plume centerline to aft wings/tails if no hazard recorded.
		if m != nil && math.IsInf(closestDist, 1) {
			for _, w := range m.Geometry.Wings {
				bb := sfWingBBox(w)
				if bb.Max.X < nozzleExit.X-0.2 {
					continue
				}
				probe := math3d.Vec3{X: math.Max(nozzleExit.X, 0.5*(bb.Min.X+bb.Max.X)), Y: nozzleExit.Y, Z: nozzleExit.Z}
				d := pointToBBoxDistM(probe, bb)
				if d < closestDist {
					closestDist = d
					closestID = w.ID
				}
			}
			if math.IsInf(closestDist, 1) {
				closestDist = plumeLen
			}
			// Estimate radiative skin heating if structure is near plume cone.
			if closestDist < 1.5 && ex.PlumePeakTempK > 300 {
				atten := math.Exp(-closestDist / 0.65)
				predTempK = 300.0 + (ex.PlumePeakTempK-300.0)*0.35*atten
			}
		}
		if predTempK >= matLimit {
			thermalSafe = false
		}

		out = append(out, PropulsionAirflowPath{
			EngineID:                ex.EngineID,
			EngineName:              engName,
			IntakeID:                tun.IntakeID,
			ExhaustID:               ex.ExhaustID,
			IntakeFaceCADM:          [3]float64{sanitizeFinite(intakeFace.X, 0), sanitizeFinite(intakeFace.Y, 0), sanitizeFinite(intakeFace.Z, 0)},
			DuctPathCADM:            ductPath,
			CompressorFaceCADM:      [3]float64{sanitizeFinite(compFace.X, 0), sanitizeFinite(compFace.Y, 0), sanitizeFinite(compFace.Z, 0)},
			NozzleExitCADM:          [3]float64{sanitizeFinite(nozzleExit.X, 0), sanitizeFinite(nozzleExit.Y, 0), sanitizeFinite(nozzleExit.Z, 0)},
			ExhaustExitVector:       exitVec,
			PlumeConeCenterlineCADM: centerline,
			PlumeExitRadiusM:        sanitizeFinite(ex.PlumeExitRadiusM, 0),
			PlumeHalfAngleDeg:       sanitizeFinite(ex.PlumeHalfAngleDeg, 7.5),
			PlumeLengthM:            sanitizeFinite(plumeLen, 0),
			ClosestStructureID:      closestID,
			ClosestStructureDistM:   sanitizeFinite(closestDist, 0),
			PredictedSkinTempK:      sanitizeFinite(predTempK, 300),
			MaterialMeltLimitK:      sanitizeFinite(matLimit, 750),
			ThermalSafe:             thermalSafe,
			AirflowConnected:        !hasTun || tun.Connected,
			ExhaustUnobstructed:     ex.Unobstructed,
		})
	}

	// Fallback to model.Propulsion specs if no hardware engines were placed.
	if len(out) == 0 && m != nil {
		for _, p := range m.Propulsion {
			nozzle := p.ThrustPointCAD
			intake := math3d.Vec3{X: math.Max(0, nozzle.X-3.5), Y: nozzle.Y, Z: nozzle.Z}
			comp := math3d.Vec3{X: math.Max(intake.X, nozzle.X-1.8), Y: nozzle.Y, Z: nozzle.Z}
			plumeLen := 6.0
			centerline := make([][3]float64, 0, 5)
			for k := 0; k <= 4; k++ {
				frac := float64(k) / 4.0
				centerline = append(centerline, [3]float64{
					sanitizeFinite(nozzle.X+frac*plumeLen, 0),
					sanitizeFinite(nozzle.Y, 0),
					sanitizeFinite(nozzle.Z, 0),
				})
			}
			out = append(out, PropulsionAirflowPath{
				EngineID:                p.ID,
				EngineName:              p.Name,
				IntakeFaceCADM:          [3]float64{intake.X, intake.Y, intake.Z},
				DuctPathCADM:            [][3]float64{{intake.X, intake.Y, intake.Z}, {comp.X, comp.Y, comp.Z}},
				CompressorFaceCADM:      [3]float64{comp.X, comp.Y, comp.Z},
				NozzleExitCADM:          [3]float64{nozzle.X, nozzle.Y, nozzle.Z},
				ExhaustExitVector:       [3]float64{1, 0, 0},
				PlumeConeCenterlineCADM: centerline,
				PlumeExitRadiusM:        0.35,
				PlumeHalfAngleDeg:       7.5,
				PlumeLengthM:            plumeLen,
				ClosestStructureID:      "none",
				ClosestStructureDistM:   plumeLen,
				PredictedSkinTempK:      310.0,
				MaterialMeltLimitK:      meltLimitK,
				ThermalSafe:             true,
				AirflowConnected:        true,
				ExhaustUnobstructed:     true,
			})
		}
	}
	return out
}

func pointToBBoxDistM(p math3d.Vec3, b math3d.BBox3) float64 {
	dx := math.Max(0, math.Max(b.Min.X-p.X, p.X-b.Max.X))
	dy := math.Max(0, math.Max(b.Min.Y-p.Y, p.Y-b.Max.Y))
	dz := math.Max(0, math.Max(b.Min.Z-p.Z, p.Z-b.Max.Z))
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}
