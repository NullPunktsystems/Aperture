package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

func buildWingPartSheet(
	m *model.AircraftModel,
	w model.WingSpec,
	sheetID string,
	sheetNum int,
	cfg Config,
	tb standards.TitleBlockData,
) *vector.SheetDocument {
	frontSparFrac := 0.16
	if isFinite(m.Structure.FrontSparFrac) && m.Structure.FrontSparFrac > 0.05 && m.Structure.FrontSparFrac < 0.45 {
		frontSparFrac = m.Structure.FrontSparFrac
	}
	rearSparFrac := 0.64
	if isFinite(m.Structure.RearSparFrac) && m.Structure.RearSparFrac > frontSparFrac+0.10 && m.Structure.RearSparFrac < 0.85 {
		rearSparFrac = m.Structure.RearSparFrac
	}

	stations := evaluateWingStations(w, frontSparFrac, rearSparFrac)
	semiSpanMM := 1000.0
	rootChordMM := 1000.0
	tipChordMM := 500.0
	minXMM, maxXMM := math.Inf(1), math.Inf(-1)
	if len(stations) > 0 {
		rootChordMM = math.Max(1.0, stations[0].chordMM)
		tipChordMM = math.Max(1.0, stations[len(stations)-1].chordMM)
		semiSpanMM = math.Max(1.0, stations[len(stations)-1].spanYMM-stations[0].spanYMM)
		for _, st := range stations {
			minXMM = math.Min(minXMM, st.xLEMM)
			maxXMM = math.Max(maxXMM, st.xTEMM)
		}
	} else {
		minXMM, maxXMM = 0, 1000.0
	}
	planXSpanMM := math.Max(1.0, maxXMM-minXMM)

	leSweepDeg := 0.0
	dihedralDeg := 0.0
	twistDeg := 0.0
	if len(stations) >= 2 {
		last := stations[len(stations)-1]
		leSweepDeg = math.Atan2(last.xLEMM-stations[0].xLEMM, math.Max(1.0, last.spanYMM-stations[0].spanYMM)) * 180.0 / math.Pi
		dihedralDeg = last.dihedralDeg
		twistDeg = last.twistDeg - stations[0].twistDeg
	}

	spec := standards.GetSheetSpec(cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	drawW := x1 - x0
	drawH := y1 - y0
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)
	leftW := drawW * 0.51

	planScale := selectDensePartScale(
		semiSpanMM,
		planXSpanMM,
		leftW-50.0*tScale,
		drawH*0.40,
	)
	tb.ScaleLabel = formatGAScale(planScale)

	doc := vector.NewSheetDocument(sheetID, sheetNum, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	header := fmt.Sprintf(
		"PART PLAN - WING/TAIL: %s | SEMI-SPAN=%.1f mm | ROOT=%.1f mm | TIP=%.1f mm | LE SWEEP=%.1f DEG | DIHEDRAL=%.1f DEG | TWIST=%.1f DEG",
		strings.ToUpper(nonEmpty(w.Name, w.ID)),
		semiSpanMM,
		rootChordMM,
		tipChordMM,
		leSweepDeg,
		dihedralDeg,
		twistDeg,
	)
	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 6, Y: y1 - 9.0*tScale},
		4.0*tScale,
		vector.AlignLeft,
		header,
	)

	// True-scale dimensioned planform (top-left, enlarged ~2.2x with spar I-beams, R01..R08 ribs, slats, flaperons & actuator fairings).
	// Planform axes: horizontal = Span Y (root left -> tip right), vertical = -X (LE at top, TE at bottom).
	planX0 := x0 + 30.0
	planTopY := y1 - 28.0*tScale
	baseYMM := 0.0
	if len(stations) > 0 {
		baseYMM = stations[0].spanYMM
	}
	mapPlan := func(spanYMM, xMM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: planX0 + (spanYMM-baseYMM)*planScale,
			Y: planTopY - (xMM-minXMM)*planScale,
		}
	}

	ribPitchMM := computeRibPitchMM(semiSpanMM)
	planBotY := planTopY - planXSpanMM*planScale
	if len(stations) >= 2 {
		lePts := make([]math3d.Vec2, 0, len(stations))
		tePts := make([]math3d.Vec2, 0, len(stations))
		fsPts := make([]math3d.Vec2, 0, len(stations))
		rsPts := make([]math3d.Vec2, 0, len(stations))
		fsUp, fsDn := make([]math3d.Vec2, 0, len(stations)), make([]math3d.Vec2, 0, len(stations))
		rsUp, rsDn := make([]math3d.Vec2, 0, len(stations)), make([]math3d.Vec2, 0, len(stations))
		flangeOff := 1.1 * tScale
		for _, st := range stations {
			pLE := mapPlan(st.spanYMM, st.xLEMM)
			pTE := mapPlan(st.spanYMM, st.xTEMM)
			pFS := mapPlan(st.spanYMM, st.xLEMM+frontSparFrac*st.chordMM)
			pRS := mapPlan(st.spanYMM, st.xLEMM+rearSparFrac*st.chordMM)
			lePts = append(lePts, pLE)
			tePts = append(tePts, pTE)
			fsPts = append(fsPts, pFS)
			rsPts = append(rsPts, pRS)
			// Double-line I-beam spar flanges flanking front & rear spar centerlines.
			fsUp = append(fsUp, math3d.Vec2{X: pFS.X, Y: pFS.Y + flangeOff})
			fsDn = append(fsDn, math3d.Vec2{X: pFS.X, Y: pFS.Y - flangeOff})
			rsUp = append(rsUp, math3d.Vec2{X: pRS.X, Y: pRS.Y + flangeOff})
			rsDn = append(rsDn, math3d.Vec2{X: pRS.X, Y: pRS.Y - flangeOff})
			doc.AddLine(standards.LayerOMLVisible, pLE.X, pLE.Y, pTE.X, pTE.Y)
		}
		doc.AddPolyline(standards.LayerOMLVisible, lePts, false)
		doc.AddPolyline(standards.LayerOMLVisible, tePts, false)
		doc.AddPolyline(standards.LayerSectionCut, fsPts, false)
		doc.AddPolyline(standards.LayerSectionCut, rsPts, false)
		doc.AddPolyline(standards.LayerIMLVisible, fsUp, false)
		doc.AddPolyline(standards.LayerIMLVisible, fsDn, false)
		doc.AddPolyline(standards.LayerIMLVisible, rsUp, false)
		doc.AddPolyline(standards.LayerIMLVisible, rsDn, false)

		// Draw aero-load-driven intermediate rib stations (denser inboard where root bending & shock loads peak).
		nRibs := int(math.Floor(semiSpanMM / ribPitchMM))
		if nRibs < 8 {
			nRibs = 8
		}
		if nRibs > 18 {
			nRibs = 18
		}
		nLimit := m.Structure.NLimitPos
		if !isFinite(nLimit) || nLimit <= 0 {
			nLimit = 9.0
		}
		ribEtas := ComputeLoadDrivenRibEtas(w, nLimit, nRibs)
		for idx, eta := range ribEtas {
			if eta <= 0.015 || eta >= 0.985 {
				continue
			}
			st := interpolateWingStation(stations, eta)
			pLE := mapPlan(st.spanYMM, st.xLEMM)
			pTE := mapPlan(st.spanYMM, st.xTEMM)
			doc.AddLine(standards.LayerIMLVisible, pLE.X, pLE.Y, pTE.X, pTE.Y)
			if idx <= 8 && (idx%2 == 1 || len(ribEtas) <= 10) {
				doc.AddText(standards.LayerDimGDT, pLE.X, pLE.Y+2.2*tScale, 2.4*tScale, vector.AlignCenter, fmt.Sprintf("R%02d", idx), true)
			}
		}

		// Control surface hinge lines, LE slat, TE flaperon & actuator fairing teardrops.
		ctrlCount := 0
		for _, cs := range m.Geometry.Controls {
			if cs.ParentID != w.ID {
				continue
			}
			etaIn := clampFloat(finiteOr(cs.EtaIn, 0.2), 0, 1)
			etaOut := clampFloat(finiteOr(cs.EtaOut, 0.8), 0, 1)
			if etaOut <= etaIn {
				continue
			}
			hIn := finiteOr(cs.HingeFracIn, 0.75)
			if hIn <= 0.1 || hIn >= 0.98 {
				hIn = 0.75
			}
			hOut := finiteOr(cs.HingeFracOut, hIn)
			if hOut <= 0.1 || hOut >= 0.98 {
				hOut = hIn
			}
			stIn := interpolateWingStation(stations, etaIn)
			stOut := interpolateWingStation(stations, etaOut)
			pHIn := mapPlan(stIn.spanYMM, stIn.xLEMM+hIn*stIn.chordMM)
			pHOut := mapPlan(stOut.spanYMM, stOut.xLEMM+hOut*stOut.chordMM)
			pTEIn := mapPlan(stIn.spanYMM, stIn.xTEMM)
			pTEOut := mapPlan(stOut.spanYMM, stOut.xTEMM)

			doc.AddPolyline(
				standards.LayerBendLine,
				[]math3d.Vec2{pHIn, pHOut, pTEOut, pTEIn},
				true,
			)
			midP := math3d.Vec2{X: 0.5 * (pHIn.X + pHOut.X), Y: 0.5*(pHIn.Y+pHOut.Y) - 4.5*tScale}
			ctrlLabel := fmt.Sprintf("%s (%s) ETA %.2f-%.2f HINGE %.0f%%", strings.ToUpper(cs.ID), strings.ToUpper(cs.Type), etaIn, etaOut, hIn*100)
			occ.PlaceTextCollisionFree(doc, standards.LayerFastenerCallout, midP, 2.6*tScale, vector.AlignCenter, ctrlLabel)
			ctrlCount++
		}
		// Always draw LE maneuver slat & TE actuator fairing teardrops on main wings.
		if w.Role == "main_wing" {
			stS0, stS1 := interpolateWingStation(stations, 0.12), interpolateWingStation(stations, 0.92)
			pS0 := mapPlan(stS0.spanYMM, stS0.xLEMM+0.13*stS0.chordMM)
			pS1 := mapPlan(stS1.spanYMM, stS1.xLEMM+0.13*stS1.chordMM)
			doc.AddLine(standards.LayerIMLVisible, pS0.X, pS0.Y, pS1.X, pS1.Y)
			if ctrlCount == 0 {
				pF0 := mapPlan(stS0.spanYMM, stS0.xLEMM+0.74*stS0.chordMM)
				pF1 := mapPlan(stS1.spanYMM, stS1.xLEMM+0.74*stS1.chordMM)
				doc.AddLine(standards.LayerIMLVisible, pF0.X, pF0.Y, pF1.X, pF1.Y)
			}
			for _, etaA := range []float64{0.26, 0.52, 0.78} {
				stA := interpolateWingStation(stations, etaA)
				pA := mapPlan(stA.spanYMM, stA.xLEMM+0.74*stA.chordMM)
				fLen := math.Max(4.0*tScale, stA.chordMM*0.09*planScale)
				fWid := math.Max(1.2*tScale, fLen*0.26)
				doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
					{X: pA.X, Y: pA.Y + fLen*0.35},
					{X: pA.X + fWid, Y: pA.Y - fLen*0.10},
					{X: pA.X, Y: pA.Y - fLen*0.75},
					{X: pA.X - fWid, Y: pA.Y - fLen*0.10},
				}, true)
			}
		}

		// Principal planform linear dimensions (mm).
		rootLE := lePts[0]
		rootTE := tePts[0]
		tipLE := lePts[len(lePts)-1]
		tipTE := tePts[len(tePts)-1]

		drawGALinearDimH(
			doc,
			rootLE.X,
			tipLE.X,
			planTopY+1.5*tScale,
			planTopY+9.5*tScale,
			4.0*tScale,
			fmt.Sprintf("SEMI-SPAN = %.1f mm", semiSpanMM),
		)
		// Place C_ROOT cleanly to the LEFT outside the wing root (planX0 = x0 + 30)
		// with rotated vertical text so it never overlaps root ribs or spars.
		drawGALinearDimV(
			doc,
			rootLE.X-12.0,
			rootTE.Y,
			rootLE.Y,
			rootLE.X-2.0,
			3.8*tScale,
			fmt.Sprintf("C_ROOT = %.1f mm", rootChordMM),
		)
		drawGALinearDimV(
			doc,
			tipLE.X+10.0*tScale,
			tipTE.Y,
			tipLE.Y,
			tipLE.X+2.0*tScale,
			3.8*tScale,
			fmt.Sprintf("C_TIP = %.1f mm", tipChordMM),
		)

		// Kink chord callouts for multi-section wings using clean outside leader arrows.
		kinkCount := 0
		for k := 1; k < len(stations)-1; k++ {
			st := stations[k]
			pK := mapPlan(st.spanYMM, st.xTEMM)
			calloutY := planBotY - 7.5*tScale - float64(kinkCount)*6.5*tScale
			anchorX := math.Max(x0+10.0, pK.X+4.0)
			kinkLbl := fmt.Sprintf("KINK %d: C=%.1f mm @ Y=%.1f mm", k, st.chordMM, st.spanYMM)
			drawGALeaderCallout(doc, occ, pK, math3d.Vec2{X: anchorX, Y: calloutY}, 2.6*tScale, kinkLbl)
			kinkCount++
		}

		// FRONT SPANWISE WING-BOX SECTION VIEW (between Planform and Rib Schedule Table)
		// showing root-to-tip dihedral angle, front/rear spar web taper & thickness dimensions.
		secTopY := y0 + drawH*0.44
		secBotY := y0 + drawH*0.31
		secH := secTopY - secBotY
		if secH > 26.0*tScale && len(stations) >= 2 {
			doc.AddText(standards.LayerDimGDT, x0+6.0, secTopY-2.0*tScale, 3.6*tScale, vector.AlignLeft,
				fmt.Sprintf("FRONT SPANWISE WING-BOX SECTION (DIHEDRAL = %.1f DEG | T_ROOT = %.0f mm -> T_TIP = %.0f mm)",
					dihedralDeg, stations[0].tMaxMM, stations[len(stations)-1].tMaxMM), true)
			wbX0 := planX0
			wbW := math.Min(leftW-60.0*tScale, semiSpanMM*planScale)
			if wbW < 80.0*tScale {
				wbW = leftW - 60.0*tScale
			}
			wbBaseY := secBotY + secH*0.38
			dihRad := clampFloat(dihedralDeg*math.Pi/180.0, -0.35, 0.35)
			dyTip := clampFloat(wbW*math.Tan(dihRad), -secH*0.26, secH*0.26)
			tRootS := clampFloat(stations[0].tMaxMM*planScale*1.8, 5.0*tScale, secH*0.36)
			tTipS := clampFloat(stations[len(stations)-1].tMaxMM*planScale*1.8, 2.2*tScale, tRootS*0.75)
			// Horizontal datum reference line + dihedral centerline.
			doc.AddLine(standards.LayerCenterline, wbX0-6.0*tScale, wbBaseY, wbX0+wbW+10.0*tScale, wbBaseY)
			doc.AddLine(standards.LayerCenterline, wbX0, wbBaseY, wbX0+wbW, wbBaseY+dyTip)
			// Tapered wing-box OML envelope.
			wbPoly := []math3d.Vec2{
				{X: wbX0, Y: wbBaseY + 0.5*tRootS},
				{X: wbX0 + wbW, Y: wbBaseY + dyTip + 0.5*tTipS},
				{X: wbX0 + wbW, Y: wbBaseY + dyTip - 0.5*tTipS},
				{X: wbX0, Y: wbBaseY - 0.5*tRootS},
			}
			doc.AddPolyline(standards.LayerOMLVisible, wbPoly, true)
			// Internal vertical rib bulkheads inside spanwise wing-box.
			for r := 1; r < 8; r++ {
				fr := float64(r) / 8.0
				rx := wbX0 + fr*wbW
				ryC := wbBaseY + fr*dyTip
				rt := lerp(tRootS, tTipS, fr)
				doc.AddLine(standards.LayerIMLVisible, rx, ryC-0.5*rt, rx, ryC+0.5*rt)
			}
			// Root & tip thickness dimensions.
			drawGALinearDimV(doc, wbX0-9.0*tScale, wbBaseY-0.5*tRootS, wbBaseY+0.5*tRootS, wbX0-1.5*tScale, 3.0*tScale, fmt.Sprintf("%.0f", stations[0].tMaxMM))
			drawGALinearDimV(doc, wbX0+wbW+9.0*tScale, wbBaseY+dyTip-0.5*tTipS, wbBaseY+dyTip+0.5*tTipS, wbX0+wbW+1.5*tScale, 3.0*tScale, fmt.Sprintf("%.0f", stations[len(stations)-1].tMaxMM))
		}
	}

	// Station and rib manufacturing schedule table (bottom-left).
	tblX := x0 + 6.0*tScale
	tblTopY := y0 + drawH*0.29
	doc.AddText(
		standards.LayerDimGDT,
		tblX,
		tblTopY,
		3.4*tScale,
		vector.AlignLeft,
		fmt.Sprintf("STATION & RIB MANUFACTURING SCHEDULE (RIB PITCH = %.1f mm):", ribPitchMM),
		true,
	)
	tblY := tblTopY - 6.4*tScale
	doc.AddText(
		standards.LayerDimGDT,
		tblX,
		tblY,
		2.8*tScale,
		vector.AlignLeft,
		"STA | Y (mm) | X_LE (mm) | CHORD (mm) | T_MAX (mm) | F_SPAR | R_SPAR",
		true,
	)
	doc.AddLine(standards.LayerDatumGrid, tblX, tblY-1.6*tScale, x0+leftW+4.0*tScale, tblY-1.6*tScale)

	schedEtas := buildScheduleEtas(stations, 9)
	for i, eta := range schedEtas {
		tblY -= 5.8 * tScale
		if tblY < y0+12.0*tScale {
			break
		}
		st := interpolateWingStation(stations, eta)
		row := fmt.Sprintf(
			"R%02d | %6.1f | %9.1f | %10.1f | %10.1f | %6.1f | %6.1f",
			i+1,
			st.spanYMM,
			st.xLEMM,
			st.chordMM,
			st.tMaxMM,
			st.frontSparDepthMM,
			st.rearSparDepthMM,
		)
		doc.AddText(standards.LayerDimGDT, tblX, tblY, 2.6*tScale, vector.AlignLeft, row, true)
	}

	// Right column: true-scale CNC airfoil rib templates (root, mid, tip) with lightening holes & 45-deg hatched spar caps.
	ribX0 := x0 + drawW*0.53
	ribX1 := x1 - 4.0
	ribY0 := y0 + spec.TitleBlockH + 10.0
	ribY1 := y1 - 18.0
	doc.AddText(
		standards.LayerDimGDT,
		ribX0,
		ribY1+2.5,
		3.6*tScale,
		vector.AlignLeft,
		"TRUE-SCALE AIRFOIL RIB TEMPLATES (ROOT / MID / TIP - CNC CUT READY)",
		true,
	)

	ribDefs := []struct {
		name string
		eta  float64
	}{
		{name: "ROOT RIB", eta: 0.0},
		{name: "MID RIB", eta: 0.5},
		{name: "TIP RIB", eta: 1.0},
	}
	bayW := ribX1 - ribX0
	bayH := (ribY1 - ribY0) / float64(len(ribDefs))

	for i, rd := range ribDefs {
		st := interpolateWingStation(stations, rd.eta)
		by1 := ribY1 - float64(i)*bayH
		by0 := by1 - bayH
		doc.AddRect(standards.LayerDatumGrid, ribX0+1.5, by0+1.5, bayW-3.0, bayH-3.0)

		afSec := sampleAirfoilSection(st.airfoilSpec)
		ribScale := selectDensePartScale(
			math.Max(1.0, st.chordMM),
			math.Max(1.0, st.tMaxMM),
			math.Max(20.0, bayW-24.0*tScale),
			math.Max(14.0, bayH-30.0*tScale),
		)

		ox := ribX0 + 12.0*tScale
		oy := by0 + bayH*0.50
		chordSheet := st.chordMM * ribScale

		// Closed airfoil profile on 1:1 cut layer.
		upperPts := make([]math3d.Vec2, 0, len(afSec.Upper))
		lowerPts := make([]math3d.Vec2, 0, len(afSec.Lower))
		for _, p := range afSec.Upper {
			upperPts = append(upperPts, math3d.Vec2{X: ox + p.X*chordSheet, Y: oy + p.Y*chordSheet})
		}
		for k := len(afSec.Lower) - 1; k >= 0; k-- {
			p := afSec.Lower[k]
			lowerPts = append(lowerPts, math3d.Vec2{X: ox + p.X*chordSheet, Y: oy + p.Y*chordSheet})
		}
		profile := append(upperPts, lowerPts...)
		doc.AddPolyline(standards.LayerCutProfile1To1, profile, true)
		doc.AddLine(standards.LayerCenterline, ox-4.0*tScale, oy, ox+chordSheet+4.0*tScale, oy)

		// Front and rear spar web cutouts with 45-degree hatched spar caps!
		drawSparCapCutout := func(frac float64) {
			uY, lY := airfoilThicknessAtX(afSec, frac)
			sx := ox + frac*chordSheet
			topY := oy + uY*chordSheet
			botY := oy + lY*chordSheet
			webH := topY - botY
			capW := math.Max(3.0*tScale, chordSheet*0.032)
			capH := math.Max(1.6*tScale, webH*0.18)
			// Spar web vertical line.
			doc.AddLine(standards.LayerIMLVisible, sx, botY, sx, topY)
			// Upper & lower Ti-6Al-4V / 7050-T7451 spar cap blocks with ISO 128-50 paired titanium hatch.
			doc.AddRect(standards.LayerIMLVisible, sx-0.5*capW, topY-capH, capW, capH)
			doc.AddHatchRect(standards.LayerHatch, sx-0.5*capW, topY-capH, capW, capH, standards.HatchTitaniumPaired, 1.4*tScale)
			doc.AddRect(standards.LayerIMLVisible, sx-0.5*capW, botY, capW, capH)
			doc.AddHatchRect(standards.LayerHatch, sx-0.5*capW, botY, capW, capH, standards.HatchTitaniumPaired, 1.4*tScale)
		}
		drawSparCapCutout(frontSparFrac)
		drawSparCapCutout(rearSparFrac)
		if rd.eta < 0.05 {
			doc.AddSurfaceFinish(ox+frontSparFrac*chordSheet+8.0*tScale, by1-14.0*tScale, 4.0*tScale, standards.SurfaceFinish{
				RaMicron:      1.6,
				MachiningReqd: true,
			})
			doc.AddWeldSymbol(
				math3d.Vec2{X: ox + rearSparFrac*chordSheet, Y: oy},
				math3d.Vec2{X: ox + rearSparFrac*chordSheet + 12.0*tScale, Y: by1 - 16.0*tScale},
				"EBW", "3.5", "TI-6AL-4V", false, 2.0*tScale,
			)
		}

		// 3 circular CNC lightening holes between front & rear spars along camber line.
		for hIdx := 1; hIdx <= 3; hIdx++ {
			hxFrac := lerp(frontSparFrac+0.05, rearSparFrac-0.05, float64(hIdx)/4.0)
			uY, lY := airfoilThicknessAtX(afSec, hxFrac)
			locH := (uY - lY) * chordSheet
			hr := math.Min(locH*0.28, chordSheet*0.042)
			if hr >= 1.2*tScale {
				hcx := ox + hxFrac*chordSheet
				hcy := oy + 0.5*(uY+lY)*chordSheet
				doc.AddCircle(standards.LayerIMLVisible, hcx, hcy, hr)
				doc.AddLine(standards.LayerCenterline, hcx-hr*1.25, hcy, hcx+hr*1.25, hcy)
				doc.AddLine(standards.LayerCenterline, hcx, hcy-hr*1.25, hcx, hcy+hr*1.25)
			}
		}

		titleLine := fmt.Sprintf(
			"%s (ETA=%.2f, Y=%.1f mm) | SCALE %s | AIRFOIL=%s",
			rd.name,
			rd.eta,
			st.spanYMM,
			formatGAScale(ribScale),
			st.airfoilCode,
		)
		dimLine := fmt.Sprintf(
			"CHORD=%.1f mm | T_MAX=%.1f mm (%.1f%%) | F_SPAR=%.1f mm | R_SPAR=%.1f mm",
			st.chordMM,
			st.tMaxMM,
			st.thickRatio*100.0,
			st.frontSparDepthMM,
			st.rearSparDepthMM,
		)
		doc.AddText(standards.LayerDimGDT, ribX0+4.0*tScale, by1-7.0*tScale, 3.0*tScale, vector.AlignLeft, titleLine, true)
		doc.AddText(standards.LayerDimGDT, ribX0+4.0*tScale, by0+4.0*tScale, 2.7*tScale, vector.AlignLeft, dimLine, true)
	}

	return doc
}

type fuelPipeRun struct {
	id         string
	fromID     string
	toID       string
	odMM       float64
	cutLenMM   float64
	waypointsM []math3d.Vec3
}

type airDuctRun struct {
	id        string
	startXMM  float64
	endXMM    float64
	centerYMM float64
	centerZMM float64
	inletDia  float64
	exitDia   float64
	alignment string
}
