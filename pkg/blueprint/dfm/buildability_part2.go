package dfm

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strconv"
	"strings"
)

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
