package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/hlr"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"sort"
	"strings"
)

func buildSystemsPlumbingSheet(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	sheetID string,
	sheetNum int,
	cfg Config,
	tb standards.TitleBlockData,
) *vector.SheetDocument {
	spec := standards.GetSheetSpec(cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	drawW := x1 - x0
	drawH := y1 - y0
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)
	leftW := drawW * 0.56

	minXM, maxXM, minYM, maxYM, minZM, maxZM := airframeBoundsM(m, hw)
	lenM := math.Max(1.0, maxXM-minXM)
	spanM := math.Max(1.0, maxYM-minYM)
	heightM := math.Max(0.5, maxZM-minZM)

	// Dense ISO scale filling the full 56% left/center drawing zone (~420mm wide on A1).
	scaleSide := selectDensePartScale(lenM*1000.0, heightM*1000.0, leftW-32.0*tScale, drawH*0.26)
	scaleTop := selectDensePartScale(lenM*1000.0, spanM*1000.0, leftW-32.0*tScale, drawH*0.42)
	viewScale := math.Min(scaleSide, scaleTop)
	tb.ScaleLabel = formatGAScale(viewScale)

	doc := vector.NewSheetDocument(sheetID, sheetNum, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	// Vertical divider between left/center orthographic views (56%) and right tables (40%).
	divX := x0 + drawW*0.57
	doc.AddLine(standards.LayerHatch, divX, y0+12.0*tScale, divX, y1-18.0*tScale)

	itemCount := 0
	if hw != nil {
		itemCount = len(hw.Items)
	}
	header := fmt.Sprintf(
		"SYSTEMS, AIR TUNNELS & FUEL PLUMBING PLAN | SUBSYSTEMS=%d | L=%.0f mm | B=%.0f mm",
		itemCount,
		lenM*1000.0,
		spanM*1000.0,
	)
	if len(header) > 84 {
		header = header[:84]
	}
	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 8.0*tScale, Y: y1 - 11.0*tScale},
		4.2*tScale,
		vector.AlignLeft,
		header,
	)

	// Compute auto-routed fuel pipes and air intake/exhaust ducts.
	pipes := routeFuelPipes(hw)
	ducts := collectAirDucts(m, hw)

	// Side elevation internal layout (FS / WL, top-left).
	mmPerM := 1000.0 * viewScale
	airframeDrawW := lenM * mmPerM
	baseX := x0 + 18.0*tScale + math.Max(0, 0.5*((leftW-28.0*tScale)-airframeDrawW))
	sideMidY := y0 + drawH*0.76
	midZM := 0.5 * (minZM + maxZM)
	mapSide := func(xM, zM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: baseX + (xM-minXM)*mmPerM,
			Y: sideMidY + (zM-midZM)*mmPerM,
		}
	}

	// Top planform internal layout (FS / BL, bottom-left, X-aligned with Side).
	topMidY := y0 + drawH*0.30
	midYM := 0.5 * (minYM + maxYM)
	mapTop := func(xM, yM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: baseX + (xM-minXM)*mmPerM,
			Y: topMidY + (yM-midYM)*mmPerM,
		}
	}

	// 1. Draw FULL airframe OML: all fuselages, canopies, nacelles, wings, canards & tails.
	for _, f := range m.Geometry.Fuselages {
		secs := sortedFuselageSections(f.Sections)
		if len(secs) < 2 {
			continue
		}
		var sTop, sBot, tPort, tStbd []math3d.Vec2
		for _, s := range secs {
			xM := finiteOr(f.OriginCAD.X, 0) + finiteOr(s.StationX, 0)
			yM := finiteOr(f.OriginCAD.Y, 0)
			zM := finiteOr(f.OriginCAD.Z, 0) + finiteOr(s.CenterZ, 0)
			hwM := 0.5 * math.Max(0, finiteOr(s.Width, 0))
			hhM := 0.5 * math.Max(0, finiteOr(s.Height, 0))
			sTop = append(sTop, mapSide(xM, zM+hhM))
			sBot = append(sBot, mapSide(xM, zM-hhM))
			tPort = append(tPort, mapTop(xM, yM+hwM))
			tStbd = append(tStbd, mapTop(xM, yM-hwM))
		}
		doc.AddPolyline(standards.LayerOMLVisible, sTop, false)
		doc.AddPolyline(standards.LayerOMLVisible, sBot, false)
		doc.AddPolyline(standards.LayerOMLVisible, tPort, false)
		doc.AddPolyline(standards.LayerOMLVisible, tStbd, false)
		last := len(sTop) - 1
		doc.AddLine(standards.LayerOMLVisible, sTop[0].X, sTop[0].Y, sBot[0].X, sBot[0].Y)
		doc.AddLine(standards.LayerOMLVisible, sTop[last].X, sTop[last].Y, sBot[last].X, sBot[last].Y)
		doc.AddLine(standards.LayerOMLVisible, tPort[0].X, tPort[0].Y, tStbd[0].X, tStbd[0].Y)
		doc.AddLine(standards.LayerOMLVisible, tPort[last].X, tPort[last].Y, tStbd[last].X, tStbd[last].Y)
	}

	// Nacelles (including symmetric twins) in Side & Top views.
	for _, nac := range m.Geometry.Nacelles {
		nx0 := finiteOr(nac.OriginCAD.X, 0)
		nx1 := nx0 + math.Max(0.2, finiteOr(nac.Length, 1.5))
		rMax := 0.5 * math.Max(0.15, math.Max(finiteOr(nac.MaxDia, 0.6), finiteOr(nac.InletDia, 0.5)))
		nz := finiteOr(nac.OriginCAD.Z, 0)
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		pS0 := mapSide(nx0, nz-rMax)
		pS1 := mapSide(nx1, nz+rMax)
		doc.AddRect(standards.LayerOMLVisible, pS0.X, pS0.Y, pS1.X-pS0.X, pS1.Y-pS0.Y)
		for _, ny := range ys {
			pT0 := mapTop(nx0, ny-rMax)
			pT1 := mapTop(nx1, ny+rMax)
			doc.AddRect(standards.LayerOMLVisible, pT0.X, pT0.Y, pT1.X-pT0.X, pT1.Y-pT0.Y)
		}
	}

	// Wings, canards, horizontal tails, vertical fins & V-tails in Top & Side views.
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		curX := finiteOr(w.OriginCAD.X, 0)
		curY := finiteOr(w.OriginCAD.Y, 0)
		curZ := finiteOr(w.OriginCAD.Z, 0)
		lePts := make([]math3d.Vec3, 0, len(w.Sections))
		tePts := make([]math3d.Vec3, 0, len(w.Sections))
		for i, sec := range w.Sections {
			if i > 0 {
				prev := w.Sections[i-1]
				ds := finiteOr(sec.SpanY, 0) - finiteOr(prev.SpanY, 0)
				sw := clampFloat(finiteOr(sec.SweepRad, 0), -1.45, 1.45)
				dih := finiteOr(sec.Dihedral, 0)
				if strings.EqualFold(w.Role, "vstab") && math.Abs(dih) < 1e-4 {
					dih = math.Pi * 0.5
				}
				curX += ds*math.Tan(sw) + finiteOr(sec.SweepFrac, 0)*(prev.Chord-sec.Chord)
				curY += ds * math.Cos(dih)
				curZ += ds * math.Sin(dih)
			}
			ch := math.Max(0.05, finiteOr(sec.Chord, 0.5))
			lePts = append(lePts, math3d.Vec3{X: curX, Y: curY, Z: curZ})
			tePts = append(tePts, math3d.Vec3{X: curX + ch, Y: curY, Z: curZ})
		}

		// Side profile polygon (projected X, Z).
		sidePoly := make([]math3d.Vec2, 0, len(lePts)*2)
		for _, p := range lePts {
			sidePoly = append(sidePoly, mapSide(p.X, p.Z))
		}
		for i := len(tePts) - 1; i >= 0; i-- {
			sidePoly = append(sidePoly, mapSide(tePts[i].X, tePts[i].Z))
		}
		doc.AddPolyline(standards.LayerOMLVisible, sidePoly, true)

		// Top planform polygon(s) (projected X, Y) — skip pure vertical fins in top view.
		if !strings.EqualFold(w.Role, "vstab") {
			signs := []float64{1.0}
			if w.Symmetric {
				signs = append(signs, -1.0)
			}
			for _, sgn := range signs {
				topPoly := make([]math3d.Vec2, 0, len(lePts)*2)
				for _, p := range lePts {
					topPoly = append(topPoly, mapTop(p.X, sgn*p.Y))
				}
				for i := len(tePts) - 1; i >= 0; i-- {
					topPoly = append(topPoly, mapTop(tePts[i].X, sgn*tePts[i].Y))
				}
				doc.AddPolyline(standards.LayerOMLVisible, topPoly, true)
			}
		}
	}

	// Centerlines for side and top views.
	endX := baseX + airframeDrawW
	doc.AddLine(standards.LayerCenterline, baseX-6.0*tScale, sideMidY, endX+6.0*tScale, sideMidY)
	doc.AddLine(standards.LayerCenterline, baseX-6.0*tScale, topMidY, endX+6.0*tScale, topMidY)

	sideTopEdge := sideMidY + heightM*0.5*mmPerM
	sideBotEdge := sideMidY - heightM*0.5*mmPerM
	topTopEdge := topMidY + spanM*0.5*mmPerM
	topBotEdge := topMidY - spanM*0.5*mmPerM

	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 8.0*tScale, Y: math.Min(y1-22.0*tScale, sideTopEdge+22.0*tScale)},
		4.0*tScale,
		vector.AlignLeft,
		fmt.Sprintf("SIDE ELEVATION - INTERNAL PACKAGING & PLUMBING (SCALE %s)", tb.ScaleLabel),
	)
	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 8.0*tScale, Y: math.Min(sideBotEdge-14.0*tScale, topTopEdge+10.0*tScale)},
		4.0*tScale,
		vector.AlignLeft,
		"TOP PLANFORM - FUEL LINES, AIR TUNNELS & THERMAL PLUMES",
	)

	// 2. Draw installed hardware outlines + numbered exterior callout balloons [1]..[N] (ZERO text inside fuselage!).
	totalDryKg := 0.0
	totalFuelKg := 0.0
	type balloonAnchor struct {
		num    int
		target math3d.Vec2
	}
	var topBalloons, botBalloons []balloonAnchor

	if hw != nil {
		for itemIdx, it := range hw.Items {
			count := float64(it.InstanceCount())
			totalDryKg += math.Max(0, finiteOr(it.DryMassKg, 0)) * count
			fuelFrac := clampFloat(finiteOr(it.FuelFraction, 1.0), 0, 1)
			totalFuelKg += math.Max(0, finiteOr(it.FuelCapacityKg, 0)) * fuelFrac * count

			bboxes := it.InstanceBBoxes()
			centers := it.InstanceCenters()
			for idx, bb := range bboxes {
				c := centers[idx]
				pMinS := mapSide(bb.Min.X, bb.Min.Z)
				pMaxS := mapSide(bb.Max.X, bb.Max.Z)
				doc.AddRect(standards.LayerIMLVisible, pMinS.X, pMinS.Y, pMaxS.X-pMinS.X, pMaxS.Y-pMinS.Y)

				pMinT := mapTop(bb.Min.X, bb.Min.Y)
				pMaxT := mapTop(bb.Max.X, bb.Max.Y)
				doc.AddRect(standards.LayerIMLVisible, pMinT.X, pMinT.Y, pMaxT.X-pMinT.X, pMaxT.Y-pMinT.Y)

				// Exhaust thermal plume cone aft of jet engines.
				if it.Category == hardware.CategoryEngine && !strings.Contains(strings.ToLower(it.CatalogID), "electric") {
					plumeLenM := math.Max(1.2, it.LengthM*0.65)
					rExit := 0.42 * math.Max(it.HeightM, it.WidthM)
					rPlume := rExit * 1.45
					exS := mapSide(bb.Max.X, c.Z)
					exS1 := mapSide(bb.Max.X+plumeLenM, c.Z+rPlume)
					exS2 := mapSide(bb.Max.X+plumeLenM, c.Z-rPlume)
					doc.AddLine(standards.LayerHidden, exS.X, exS.Y+rExit*mmPerM, exS1.X, exS1.Y)
					doc.AddLine(standards.LayerHidden, exS.X, exS.Y-rExit*mmPerM, exS2.X, exS2.Y)

					exT := mapTop(bb.Max.X, c.Y)
					exT1 := mapTop(bb.Max.X+plumeLenM, c.Y+rPlume)
					exT2 := mapTop(bb.Max.X+plumeLenM, c.Y-rPlume)
					doc.AddLine(standards.LayerHidden, exT.X, exT.Y+rExit*mmPerM, exT1.X, exT1.Y)
					doc.AddLine(standards.LayerHidden, exT.X, exT.Y-rExit*mmPerM, exT2.X, exT2.Y)
				}

				if idx == 0 {
					cS := mapSide(c.X, c.Z)
					if itemIdx%2 == 0 {
						topBalloons = append(topBalloons, balloonAnchor{num: itemIdx + 1, target: cS})
					} else {
						botBalloons = append(botBalloons, balloonAnchor{num: itemIdx + 1, target: cS})
					}
				}
			}
		}
	}

	// Render crisp numbered callout balloons [1]..[N] in clean horizontal rows above & below Side Elevation.
	drawBalloonRow := func(anchors []balloonAnchor, rowY float64) {
		if len(anchors) == 0 {
			return
		}
		sort.Slice(anchors, func(i, j int) bool {
			if anchors[i].target.X != anchors[j].target.X {
				return anchors[i].target.X < anchors[j].target.X
			}
			return anchors[i].num < anchors[j].num
		})
		minStep := 12.0 * tScale
		xs := make([]float64, len(anchors))
		for i, a := range anchors {
			x := clampFloat(a.target.X, baseX, endX)
			if i > 0 && x-xs[i-1] < minStep {
				x = xs[i-1] + minStep
			}
			xs[i] = x
		}
		if len(xs) > 0 && xs[len(xs)-1] > divX-12.0*tScale {
			avail := (divX - 14.0*tScale) - baseX
			step := avail / math.Max(1.0, float64(len(xs)-1))
			for i := range xs {
				xs[i] = baseX + float64(i)*step
			}
		}
		rBal := 3.6 * tScale
		for i, a := range anchors {
			bx, by := xs[i], rowY
			doc.AddLine(standards.LayerDimGDT, a.target.X, a.target.Y, bx, by)
			doc.AddCircle(standards.LayerDimGDT, bx, by, rBal)
			doc.AddText(standards.LayerDimGDT, bx, by-1.2*tScale, 2.6*tScale, vector.AlignCenter, fmt.Sprintf("%d", a.num), true)
		}
	}
	drawBalloonRow(topBalloons, math.Min(y1-28.0*tScale, sideTopEdge+10.0*tScale))
	drawBalloonRow(botBalloons, math.Max(topTopEdge+20.0*tScale, sideBotEdge-10.0*tScale))

	// 3. Draw auto-routed fuel pipe centerlines (LayerBendLine) in both views.
	totalPipeLenMM := 0.0
	for _, pipe := range pipes {
		totalPipeLenMM += pipe.cutLenMM
		sPts := make([]math3d.Vec2, len(pipe.waypointsM))
		tPts := make([]math3d.Vec2, len(pipe.waypointsM))
		for i, wp := range pipe.waypointsM {
			sPts[i] = mapSide(wp.X, wp.Z)
			tPts[i] = mapTop(wp.X, wp.Y)
		}
		doc.AddPolyline(standards.LayerBendLine, sPts, false)
		doc.AddPolyline(standards.LayerBendLine, tPts, false)
	}

	// 4. Draw air intake tunnel & exhaust duct alignment axes (LayerSectionCut).
	for _, d := range ducts {
		pStartS := mapSide(d.startXMM/1000.0, d.centerZMM/1000.0)
		pEndS := mapSide(d.endXMM/1000.0, d.centerZMM/1000.0)
		doc.AddLine(standards.LayerSectionCut, pStartS.X, pStartS.Y, pEndS.X, pEndS.Y)

		pStartT := mapTop(d.startXMM/1000.0, d.centerYMM/1000.0)
		pEndT := mapTop(d.endXMM/1000.0, d.centerYMM/1000.0)
		doc.AddLine(standards.LayerSectionCut, pStartT.X, pStartT.Y, pEndT.X, pEndT.Y)
	}

	// Overall airframe length dimension cleanly below the entire Top Planform (including wings).
	drawGALinearDimH(doc, baseX, endX, math.Max(y0+26.0*tScale, topBotEdge-2.0*tScale), y0+14.0*tScale, 3.8*tScale,
		fmt.Sprintf("OVERALL X = %.1f mm", lenM*1000.0))

	// 5. Right column (40% width, above Title Block): 3 crisp bordered ISO 128 tables (>= 2.6-3.2 mm fonts!).
	colX := x0 + drawW*0.585
	tblW := (x1 - 5.0*tScale) - colX
	minTableY := y0 + spec.TitleBlockH + 8.0*tScale
	curTopY := y1 - 18.0*tScale

	// Helper to draw a crisp bordered ISO 128 schedule table.
	drawBorderedTable := func(title string, headers string, rows []string, topY, bottomLimit float64) float64 {
		hdrH := 8.5 * tScale
		colHdrH := 6.5 * tScale
		rowH := 5.6 * tScale
		maxRows := int((topY - bottomLimit - hdrH - colHdrH - 2.0*tScale) / rowH)
		if maxRows < 1 {
			return topY
		}
		if len(rows) > maxRows {
			rows = rows[:maxRows]
		}
		boxH := hdrH + colHdrH + float64(len(rows))*rowH + 2.0*tScale
		botY := topY - boxH
		doc.AddRect(standards.LayerTitleBlock, colX, botY, tblW, boxH)
		doc.AddLine(standards.LayerTitleBlock, colX, topY-hdrH, colX+tblW, topY-hdrH)
		doc.AddLine(standards.LayerTitleBlock, colX, topY-hdrH-colHdrH, colX+tblW, topY-hdrH-colHdrH)
		doc.AddText(standards.LayerTitleBlock, colX+2.5*tScale, topY-hdrH+2.2*tScale, 3.1*tScale, vector.AlignLeft, title, true)
		doc.AddText(standards.LayerTitleBlock, colX+2.5*tScale, topY-hdrH-colHdrH+1.8*tScale, 2.7*tScale, vector.AlignLeft, headers, true)
		for i, r := range rows {
			ry := topY - hdrH - colHdrH - float64(i+1)*rowH
			if i < len(rows)-1 {
				doc.AddLine(standards.LayerHatch, colX, ry, colX+tblW, ry)
			}
			doc.AddText(standards.LayerTitleBlock, colX+2.5*tScale, ry+1.5*tScale, 2.6*tScale, vector.AlignLeft, r, true)
		}
		return botY - 5.0*tScale
	}

	// Table (a): SUBSYSTEM PACKAGING & MASS SCHEDULE (or Airframe Datum Summary if hw == nil).
	if hw != nil && len(hw.Items) > 0 {
		packRep := hardware.AuditPackaging(m, hw)
		protruding := make(map[string]bool)
		for _, iss := range packRep.Issues {
			if iss.Kind == hardware.IssueProtrusion {
				protruding[iss.ItemID] = true
			}
		}
		rows := make([]string, 0, len(hw.Items))
		for i, it := range hw.Items {
			qty := it.InstanceCount()
			massKg := (math.Max(0, finiteOr(it.DryMassKg, 0)) + math.Max(0, finiteOr(it.FuelCapacityKg, 0))*clampFloat(finiteOr(it.FuelFraction, 1.0), 0, 1)) * float64(qty)
			fit := "OK"
			if it.Mount != hardware.MountExternal && protruding[it.ID] {
				fit = "CLASH"
			}
			rows = append(rows, fmt.Sprintf(
				"[%2d] %-16s | %5.0f/%4.0f/%4.0f | %6.1f | %s",
				i+1,
				truncateASCII(strings.ToUpper(nonEmpty(it.ID, it.Name)), 16),
				finiteOr(it.PositionCAD.X, 0)*1000.0,
				finiteOr(it.PositionCAD.Y, 0)*1000.0,
				finiteOr(it.PositionCAD.Z, 0)*1000.0,
				massKg,
				fit,
			))
		}
		curTopY = drawBorderedTable(
			"SUBSYSTEM PACKAGING & MASS SCHEDULE (mm / kg)",
			"#    SUBSYSTEM        | FS/BL/WL (mm)    | MASS   | FIT",
			rows,
			curTopY,
			minTableY+130.0*tScale,
		)
	} else {
		rows := []string{
			fmt.Sprintf("MRC DATUM: X=%.1f Y=%.1f Z=%.1f mm", finiteOr(m.Ref.MRCCAD.X, 0)*1000, finiteOr(m.Ref.MRCCAD.Y, 0)*1000, finiteOr(m.Ref.MRCCAD.Z, 0)*1000),
			fmt.Sprintf("S_REF=%.2f m2 | B_REF=%.1f mm | C_REF=%.1f mm", finiteOr(m.Ref.SRef, 0), finiteOr(m.Ref.BRef, 0)*1000, finiteOr(m.Ref.CRef, 0)*1000),
		}
		for _, p := range m.Propulsion {
			rows = append(rows, fmt.Sprintf("PROP %-10s | %-8s | %.1f kN", truncateASCII(strings.ToUpper(p.ID), 10), truncateASCII(strings.ToUpper(p.Type), 8), finiteOr(p.MaxThrustN, 0)/1000))
		}
		curTopY = drawBorderedTable(
			"AIRFRAME DATUM SUMMARY (NO INTERNAL HARDWARE)",
			"PARAMETER / PROPULSION REFERENCE",
			rows,
			curTopY,
			minTableY+130.0*tScale,
		)
	}

	// Table (b): AIR TUNNEL, EXHAUST & THERMAL PLUME VERIFICATION.
	ductRows := make([]string, 0, len(ducts))
	if len(ducts) == 0 {
		ductRows = append(ductRows, "NONE (NO INTAKE/EXHAUST DUCTS DEFINED)")
	} else {
		for _, d := range ducts {
			ductRows = append(ductRows, fmt.Sprintf(
				"%-16s | %5.0f..%5.0f | %3.0f/%3.0f | %s",
				truncateASCII(strings.ToUpper(d.id), 16),
				d.startXMM,
				d.endXMM,
				d.inletDia,
				d.exitDia,
				truncateASCII(d.alignment, 10),
			))
		}
	}
	curTopY = drawBorderedTable(
		"AIR TUNNEL, EXHAUST & THERMAL PLUME VERIFICATION",
		"DUCT / TUNNEL    | X STA (mm)   | DIA mm  | STATUS",
		ductRows,
		curTopY,
		minTableY+68.0*tScale,
	)

	// Table (c): FUEL PLUMBING ROUTING SCHEDULE.
	pipeRows := make([]string, 0, len(pipes)+1)
	if len(pipes) == 0 {
		pipeRows = append(pipeRows, "NONE (NO FUEL TANK + ENGINE PAIR IN LAYOUT)")
	} else {
		for _, pipe := range pipes {
			pipeRows = append(pipeRows, fmt.Sprintf(
				"%-5s | %-11s -> %-11s | OD%.0f L=%.0f",
				pipe.id,
				truncateASCII(strings.ToUpper(pipe.fromID), 11),
				truncateASCII(strings.ToUpper(pipe.toID), 11),
				pipe.odMM,
				pipe.cutLenMM,
			))
		}
	}
	pipeRows = append(pipeRows, fmt.Sprintf("TOTALS: DRY=%.0f kg | FUEL=%.0f kg | PIPE=%.0f mm", totalDryKg, totalFuelKg, totalPipeLenMM))
	_ = drawBorderedTable(
		"FUEL PLUMBING ROUTING SCHEDULE (TANK -> ENGINE)",
		"PIPE  | SOURCE      -> DEST        | OD / CUT mm",
		pipeRows,
		curTopY,
		minTableY,
	)

	return doc
}

// buildNacellePartSheet generates a full ISO 128 / ASME Y14.5 part blueprint for a nacelle,
// inlet duct, or exhaust shroud with Front + Side + Top views, a 45-degree cross-hatched
// longitudinal section cut A-A, and millimeter tolerance dimensions.
func buildNacellePartSheet(
	nac model.NacelleSpec,
	sheetID string,
	sheetNum int,
	cfg Config,
	tb standards.TitleBlockData,
	matl string,
) *vector.SheetDocument {
	lenMM := math.Max(100.0, finiteOr(nac.Length, 1.5)*1000.0)
	inletMM := math.Max(60.0, finiteOr(nac.InletDia, 0.55)*1000.0)
	maxMM := math.Max(inletMM, finiteOr(nac.MaxDia, 0.65)*1000.0)
	exitMM := math.Max(60.0, finiteOr(nac.ExitDia, 0.48)*1000.0)
	wallMM := math.Max(3.0, math.Min(18.0, maxMM*0.035))

	tb.MaterialSpec = nonEmpty(matl, "TI-6AL-4V AMS 4911 / INCONEL 718")
	return buildISOMechanicalPartSheet(isoPartGeom{
		sheetID:        sheetID,
		sheetNum:       sheetNum,
		cfg:            cfg,
		tb:             tb,
		partTitle:      strings.ToUpper(nonEmpty(nac.Name, nac.ID)),
		category:       "NACELLE / DUCT",
		silhouetteKind: "inlet_nozzle",
		lengthMM:       lenMM,
		widthMM:        maxMM,
		heightMM:       maxMM,
		inletDiaMM:     inletMM,
		exitDiaMM:      exitMM,
		wallThickMM:    wallMM,
		cylindrical:    true,
		datumCAD:       nac.OriginCAD,
		specs: [][2]string{
			{"INLET TYPE", strings.ToUpper(nonEmpty(nac.InletType, "PITOT"))},
			{"NOZZLE TYPE", strings.ToUpper(nonEmpty(nac.NozzleType, "CONVERGENT"))},
			{"INLET / EXIT DIA", fmt.Sprintf("%.1f mm / %.1f mm (+/-0.25)", inletMM, exitMM)},
			{"WALL THICKNESS", fmt.Sprintf("%.2f mm (+/-0.10 mm)", wallMM)},
			{"SYMMETRY", fmt.Sprintf("%v", nac.Symmetric)},
		},
	})
}

// buildHardwarePartSheet generates a full ISO 128 / ASME Y14.5 part blueprint for any
// installed hardware item by projecting its true 3D CAD mesh from pkg/render/scene
// through spatial-grid HLR (Side, Top, Front, Isometric 3D + role callouts) and
// slicing a genuine 45-degree hatched Section A-A cross-section.
func buildHardwarePartSheet(
	it hardware.HardwareItem,
	sheetID string,
	sheetNum int,
	cfg Config,
	tb standards.TitleBlockData,
) *vector.SheetDocument {
	lenMM := math.Max(80.0, math.Abs(finiteOr(it.LengthM, 0.8))*1000.0)
	widMM := math.Max(60.0, math.Abs(finiteOr(it.WidthM, 0.4))*1000.0)
	hgtMM := math.Max(60.0, math.Abs(finiteOr(it.HeightM, 0.4))*1000.0)

	lowerMeta := strings.ToLower(string(it.Category) + " " + it.Name + " " + it.ID + " " + it.CatalogID)
	isEngine := it.Category == hardware.CategoryEngine
	isInletNozzle := it.Category == hardware.CategoryInletNozzle
	isWeaponsBay := strings.Contains(lowerMeta, "bay") || strings.Contains(lowerMeta, "iwb")
	isGun := strings.Contains(lowerMeta, "gun") ||
		strings.Contains(lowerMeta, "vulcan") ||
		strings.Contains(lowerMeta, "cannon")
	isWeaponOrPod := !isWeaponsBay && !isGun && (it.Category == hardware.CategoryWeapons ||
		strings.Contains(lowerMeta, "pod") ||
		strings.Contains(lowerMeta, "missile") ||
		strings.Contains(lowerMeta, "bomb"))
	isRadar := strings.Contains(lowerMeta, "radar") ||
		strings.Contains(lowerMeta, "aesa") ||
		strings.Contains(lowerMeta, "radome")
	isFuel := it.Category == hardware.CategoryFuel
	isSpeedbrake := strings.Contains(lowerMeta, "speedbrake") ||
		strings.Contains(lowerMeta, "airbrake") ||
		strings.Contains(lowerMeta, "air_brake")
	isTailhook := strings.Contains(lowerMeta, "tailhook") ||
		strings.Contains(lowerMeta, "arrest")
	isRefuelProbe := strings.Contains(lowerMeta, "refuel") ||
		strings.Contains(lowerMeta, "probe")
	isGear := !isSpeedbrake && !isTailhook && !isRefuelProbe && (it.Category == hardware.CategoryGear ||
		strings.Contains(lowerMeta, "gear"))
	isActuator := !isSpeedbrake && !isTailhook && !isRefuelProbe && (strings.Contains(lowerMeta, "actuator") ||
		strings.Contains(lowerMeta, "eha") ||
		strings.Contains(lowerMeta, "servo"))

	mechKind := ""
	switch {
	case isSpeedbrake:
		mechKind = "speedbrake"
	case isTailhook:
		mechKind = "tailhook"
	case isRefuelProbe:
		mechKind = "refuel_probe"
	case isGear:
		mechKind = "landing_gear"
	}

	cyl := !isSpeedbrake && !isTailhook && !isRefuelProbe && !isGear &&
		(isEngine || isInletNozzle || isGun || isWeaponOrPod || isRadar ||
			(isFuel && (it.Mount == hardware.MountExternal || strings.Contains(lowerMeta, "drop") || strings.Contains(lowerMeta, "pod"))))

	silhouette := ""
	switch {
	case isEngine:
		silhouette = "engine"
	case isInletNozzle:
		silhouette = "inlet_nozzle"
	case isWeaponsBay:
		silhouette = "weapons_bay"
	case isGun:
		silhouette = "gun"
	case isWeaponOrPod:
		silhouette = "weapon"
	case isRadar:
		silhouette = "radar"
	case isFuel:
		silhouette = "fuel"
	case isGear:
		silhouette = "gear"
	case isActuator:
		silhouette = "actuator"
	}

	outerDiaMM := math.Max(widMM, hgtMM)
	if cyl {
		if entry, ok := hardware.Lookup(it.CatalogID); ok {
			catDiaMM := math.Max(entry.WidthM, entry.HeightM) * 1000.0
			if catDiaMM > 0 && math.Min(widMM, hgtMM) < 0.65*catDiaMM {
				outerDiaMM = math.Max(outerDiaMM, catDiaMM)
			}
		}
		widMM = outerDiaMM
		hgtMM = outerDiaMM
	}
	wallMM := math.Max(2.5, math.Min(22.0, math.Min(widMM, hgtMM)*0.06))

	// Build the centered 1-item 3D CAD mesh directly from pkg/render/scene.
	meshItem := it
	if cyl {
		meshItem.WidthM = outerDiaMM / 1000.0
		meshItem.HeightM = outerDiaMM / 1000.0
	}
	meshTris, roleCentroids, meshMin, meshMax := extractHardwareMeshForBlueprint(meshItem)

	matSpec := "AL 7075-T651 AMS 4078"
	switch {
	case isEngine:
		matSpec = "TI-6AL-4V / INCONEL 718 HOT SECTION"
	case isSpeedbrake:
		matSpec = "IM7/8552 CFRP + TI-6AL-4V HINGE"
	case isTailhook:
		matSpec = "300M FORGED STEEL + 17-4PH SHOE"
	case isGear:
		matSpec = "300M ULTRA-HIGH-STRENGTH STEEL"
	case it.Category == hardware.CategoryAvionics:
		matSpec = "AL 6061-T6 CHASSIS / ARINC 404A"
	case it.Category == hardware.CategoryFuel:
		matSpec = "AL 2024-T3 + AMS-S-8802 B-2 SEALANT"
	}
	tb.MaterialSpec = matSpec

	specs := [][2]string{
		{"CATEGORY / MOUNT", fmt.Sprintf("%s / %s", strings.ToUpper(string(it.Category)), strings.ToUpper(string(it.Mount)))},
		{"ENVELOPE (L x W x H)", fmt.Sprintf("%.1f x %.1f x %.1f mm (+/-0.25)", lenMM, widMM, hgtMM)},
		{"DRY / FUEL MASS", fmt.Sprintf("%.1f kg DRY / %.1f kg FUEL", finiteOr(it.DryMassKg, 0), finiteOr(it.FuelCapacityKg, 0))},
		{"WALL / SHELL GAUGE", fmt.Sprintf("%.2f mm (+/-0.10 mm)", wallMM)},
		{"CAD DATUM (FS/BL/WL)", fmt.Sprintf("%.0f / %.0f / %.0f mm", it.PositionCAD.X*1000, it.PositionCAD.Y*1000, it.PositionCAD.Z*1000)},
	}
	if it.ThrustSLkN > 0 {
		specs = append(specs, [2]string{"RATED THRUST (SL)", fmt.Sprintf("%.1f kN", it.ThrustSLkN)})
	}
	return buildISOMechanicalPartSheet(isoPartGeom{
		sheetID:        sheetID,
		sheetNum:       sheetNum,
		cfg:            cfg,
		tb:             tb,
		partTitle:      strings.ToUpper(nonEmpty(it.Name, it.ID)),
		category:       strings.ToUpper(string(it.Category)),
		silhouetteKind: silhouette,
		mechKind:       mechKind,
		lengthMM:       lenMM,
		widthMM:        widMM,
		heightMM:       hgtMM,
		inletDiaMM:     outerDiaMM,
		exitDiaMM:      outerDiaMM * 0.86,
		wallThickMM:    wallMM,
		cylindrical:    cyl,
		datumCAD:       it.PositionCAD,
		specs:          specs,
		meshTris:       meshTris,
		roleCentroids:  roleCentroids,
		meshMin:        meshMin,
		meshMax:        meshMax,
	})
}

type submeshRoleCentroid struct {
	role     string
	label    string
	centroid math3d.Vec3
	bboxMin  math3d.Vec3
	bboxMax  math3d.Vec3
	triCount int
}

type isoPartGeom struct {
	sheetID        string
	sheetNum       int
	cfg            Config
	tb             standards.TitleBlockData
	partTitle      string
	category       string
	silhouetteKind string
	mechKind       string
	lengthMM       float64
	widthMM        float64
	heightMM       float64
	inletDiaMM     float64
	exitDiaMM      float64
	wallThickMM    float64
	cylindrical    bool
	datumCAD       math3d.Vec3
	specs          [][2]string
	meshTris       []hlr.Tri3D
	roleCentroids  []submeshRoleCentroid
	meshMin        math3d.Vec3
	meshMax        math3d.Vec3
}
