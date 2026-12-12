package livebackend

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

func computeAeroStabilityBreakdown(m *model.AircraftModel, bal BalanceAndPerformance) AeroStabilityBreakdown {
	out := AeroStabilityBreakdown{
		Surfaces:         []SurfaceAeroContribution{},
		CGXM:             bal.CGXM,
		NPXM:             bal.NeutralPointXM,
		StaticMarginPct:  bal.StaticMarginPct,
		WingLoadingKgM2:  bal.WingLoadingKgM2,
		TWDry:            bal.TWDry,
		TWAB:             bal.TWAB,
		ControlAuthority: []ControlAuthorityMargin{},
	}
	if m == nil {
		return out
	}
	out.MACM = sanitizeFinite(m.Ref.CRef, 0)

	type rawSurf struct {
		wingID string
		role   string
		area   float64
		mac    float64
		acX    float64
		liftW  float64
		dragW  float64
	}
	var raws []rawSurf
	var totalLiftW, totalDragW float64

	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role == "" {
			role = "main_wing"
		}
		dihedrals := sfEffectiveWingDihedrals(w)
		var halfArea, macNum, macXNum, totalArea float64
		curLE := w.OriginCAD
		prevLE := curLE
		for i, sec := range w.Sections {
			sinD, cosD := math.Sincos(dihedrals[i])
			if i == 0 {
				curLE = math3d.Vec3{
					X: w.OriginCAD.X,
					Y: w.OriginCAD.Y + sec.SpanY*cosD,
					Z: w.OriginCAD.Z + sec.SpanY*sinD,
				}
				prevLE = curLE
				continue
			}
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			dxLE := ds*sfSafeTanSweep(sec.SweepRad) + sec.SweepFrac*(prev.Chord-sec.Chord)
			curLE = math3d.Vec3{
				X: prevLE.X + dxLE,
				Y: prevLE.Y + ds*cosD,
				Z: prevLE.Z + ds*sinD,
			}
			c0, c1 := prev.Chord, sec.Chord
			segPlan := 0.5 * (c0 + c1) * math.Abs(ds)
			totalArea += segPlan
			projHoriz := math.Abs(ds * cosD)
			if projHoriz > 1e-9 && c0 > 1e-9 {
				segArea := 0.5 * (c0 + c1) * projHoriz
				lam := c1 / c0
				segMAC := (2.0 / 3.0) * c0 * (1.0 + lam + lam*lam) / (1.0 + lam)
				etaMAC := (1.0 + 2.0*lam) / (3.0 * (1.0 + lam))
				leX := prevLE.X + etaMAC*(curLE.X-prevLE.X)
				halfArea += segArea
				macNum += segArea * segMAC
				macXNum += segArea * leX
			}
			prevLE = curLE
		}
		mult := 1.0
		if w.Symmetric {
			mult = 2.0
		}
		area := totalArea * mult
		surfMAC := 0.0
		surfACX := w.OriginCAD.X
		if halfArea > 1e-9 {
			surfMAC = macNum / halfArea
			surfACX = (macXNum / halfArea) + 0.25*surfMAC
		}
		liftW := 0.0
		if role != "vstab" && role != "winglet" && halfArea > 1e-9 {
			eff := 1.0
			if role == "hstab" || role == "vtail" {
				eff = 0.85
			}
			liftW = eff * halfArea * mult
		}
		dragW := math.Max(0, area)
		totalLiftW += liftW
		totalDragW += dragW
		raws = append(raws, rawSurf{
			wingID: w.ID, role: role, area: area, mac: surfMAC, acX: surfACX, liftW: liftW, dragW: dragW,
		})
	}

	for _, r := range raws {
		lf := 0.0
		npContrib := 0.0
		if totalLiftW > 1e-9 && r.liftW > 0 {
			lf = r.liftW / totalLiftW
			npContrib = lf * r.acX
		}
		df := 0.0
		if totalDragW > 1e-9 {
			df = r.dragW / totalDragW
		}
		out.Surfaces = append(out.Surfaces, SurfaceAeroContribution{
			WingID:          r.wingID,
			Role:            r.role,
			AreaM2:          sanitizeFinite(r.area, 0),
			MACM:            sanitizeFinite(r.mac, 0),
			ACXM:            sanitizeFinite(r.acX, 0),
			LiftFraction:    sanitizeFinite(lf, 0),
			DragFraction:    sanitizeFinite(df, 0),
			NPContributionM: sanitizeFinite(npContrib, 0),
		})
	}

	// Control surface authority margins.
	for _, cs := range m.Geometry.Controls {
		maxDeg := math.Max(math.Abs(cs.MinDeflRad), math.Abs(cs.MaxDeflRad)) * 180.0 / math.Pi
		if maxDeg <= 0 {
			maxDeg = 25.0
		}
		axis := "pitch"
		estTrim := math.Abs(bal.StaticMarginPct) * 0.28
		switch strings.ToLower(strings.TrimSpace(cs.Type)) {
		case "aileron":
			axis = "roll"
			estTrim = 1.5
		case "rudder":
			axis = "yaw"
			estTrim = 1.0
		case "flap", "slat":
			axis = "high_lift"
			estTrim = 0.0
		case "ruddervator", "elevon":
			axis = "pitch_yaw"
			estTrim = math.Abs(bal.StaticMarginPct)*0.25 + 1.0
		}
		if estTrim > maxDeg {
			estTrim = maxDeg
		}
		margin := math.Max(0, maxDeg-estTrim)
		out.ControlAuthority = append(out.ControlAuthority, ControlAuthorityMargin{
			ControlID:            cs.ID,
			ParentWingID:         cs.ParentID,
			Axis:                 axis,
			MaxDeflectionDeg:     sanitizeFinite(maxDeg, 25),
			EstimatedTrimDeflDeg: sanitizeFinite(estTrim, 0),
			RemainingMarginDeg:   sanitizeFinite(margin, 0),
			AuthorityOK:          margin >= 5.0 || axis == "high_lift",
		})
	}
	return out
}

func computeFeasibilitySummary(
	m *model.AircraftModel,
	build BuildabilitySummary,
	bal BalanceAndPerformance,
	clearances []HardwareItemClearance,
	plumbing PlumbingSummary,
	airflow []PropulsionAirflowPath,
	aero AeroStabilityBreakdown,
) FeasibilitySummary {
	willBuild := build.Buildable && build.BlockerCount == 0
	thermalSafe := len(plumbing.ExhaustPlumeHazards) == 0
	airflowConnected := true
	for _, ap := range airflow {
		if !ap.ThermalSafe {
			thermalSafe = false
		}
		if !ap.AirflowConnected || !ap.ExhaustUnobstructed {
			airflowConnected = false
		}
	}
	if plumbing.AirTunnelCount > 0 && plumbing.ConnectedAirTunnels < plumbing.AirTunnelCount {
		airflowConnected = false
	}
	if plumbing.ExhaustExitCount > 0 && plumbing.UnobstructedExhausts < plumbing.ExhaustExitCount {
		airflowConnected = false
	}

	hasWings := m != nil && len(m.Geometry.Wings) > 0
	flyableVerdict := bal.FlyableVerdict == "STABLE_FLYABLE" || bal.FlyableVerdict == "FBW_REQUIRED_RELAXED"
	willFly := hasWings && willBuild && flyableVerdict && thermalSafe && airflowConnected

	risks := make([]string, 0, 6)
	edits := make([]string, 0, 6)

	for _, b := range build.Blockers {
		risks = append(risks, fmt.Sprintf("DFM %s (%s): %s", b.RuleID, b.ComponentID, b.Message))
		if b.FixHint != "" {
			edits = append(edits, fmt.Sprintf("[%s:%s] %s", b.RuleID, b.ComponentID, b.FixHint))
		}
	}
	if !flyableVerdict && bal.FixHint != "" {
		risks = append(risks, fmt.Sprintf("Flight balance/power (%s): SM %+.1f%% MAC, T/W %.2f (AB %.2f)", bal.FlyableVerdict, bal.StaticMarginPct, bal.TWDry, bal.TWAB))
		edits = append(edits, bal.FixHint)
	}
	for _, h := range plumbing.ExhaustPlumeHazards {
		risks = append(risks, fmt.Sprintf("Thermal plume hazard (%s -> %s): %.0fK vs %.0fK limit", h.EngineID, h.TargetID, h.PlumeTempK, h.MaterialLimitK))
		if h.FixHint != "" {
			edits = append(edits, h.FixHint)
		}
	}
	for _, c := range clearances {
		if !c.FitsInsideOML {
			risks = append(risks, fmt.Sprintf("Hardware OML protrusion (%s): clearance %.3fm", c.ID, c.OMLClearanceM))
			edits = append(edits, fmt.Sprintf("Move hardware %q inward by %.0f mm or widen enclosing fuselage/nacelle", c.ID, math.Abs(c.MinSkinClearanceMM)+10.0))
		}
	}
	for _, ca := range aero.ControlAuthority {
		if !ca.AuthorityOK {
			risks = append(risks, fmt.Sprintf("Low control authority on %s (%s): remaining margin %.1f deg", ca.ControlID, ca.Axis, ca.RemainingMarginDeg))
			edits = append(edits, fmt.Sprintf("Increase deflection limit or chord fraction on control surface %q", ca.ControlID))
		}
	}

	verdict := "FLIGHT_READY"
	if !willBuild {
		verdict = "UNBUILDABLE"
	} else if !willFly {
		verdict = "REVIEW_REQUIRED"
	}

	return FeasibilitySummary{
		WillItFly:            willFly,
		WillItBuild:          willBuild,
		ThermalSafe:          thermalSafe,
		AirflowConnected:     airflowConnected,
		Verdict:              verdict,
		TopRisks:             risks,
		RecommendedNextEdits: edits,
	}
}
