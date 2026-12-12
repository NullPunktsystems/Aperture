package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

func renderPanelFlightEnvelope(doc *vector.SheetDocument, occ *layout.OccupancyIndex, box vector.BBox2D, m *model.AircraftModel, massKg, sRef, nPos, nNeg, sf float64) {
	drawPanelFrame(doc, occ, box, "C. FLIGHT ENVELOPE (V-n DIAGRAM) & TRANSONIC BUFFET BOUNDARY")

	data := computeFlightEnvelopeData(m, massKg, sRef, nPos, nNeg, sf)

	// KPI strip & legend directly beneath header.
	kpiY := box.MaxY - 22.0
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, box.MinX+6.0, kpiY, 3.0, vector.AlignLeft,
		fmt.Sprintf("VA=%.0f KT | VC=%.0f KT | VD=%.0f KT | Mcr=%.2f | Mdd=%.2f",
			data.vaKt, data.vcKt, data.vdKt, data.mcr, data.mdd))

	legX := box.MaxX - 108.0
	doc.AddLine(standards.LayerOMLVisible, legX, kpiY+1.5, legX+9.0, kpiY+1.5)
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, legX+11.0, kpiY, 3.0, vector.AlignLeft, "LIMIT")
	legX2 := box.MaxX - 66.0
	doc.AddLine(standards.LayerHidden, legX2, kpiY+1.5, legX2+9.0, kpiY+1.5)
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, legX2+11.0, kpiY, 3.0, vector.AlignLeft, "ULT 1.5X")

	plot := vector.BBox2D{
		MinX: box.MinX + 32.0,
		MinY: box.MinY + 22.0,
		MaxX: box.MaxX - 10.0,
		MaxY: box.MaxY - 32.0,
	}
	yMin := math.Floor((data.nUltNeg-1.0)/2.0) * 2.0
	yMax := math.Ceil((data.nUltPos+1.5)/2.0) * 2.0

	drawPlotAxesAndGrid(doc, occ, plot, 0, data.vMaxKt, yMin, yMax, 4, 4,
		"EQUIVALENT AIRSPEED VEAS [KT]", "LOAD FACTOR n [G]", "%.0f", "%+.0f")

	mapX := func(vKt float64) float64 {
		return plot.MinX + (clampFloat(vKt, 0, data.vMaxKt)/math.Max(1e-6, data.vMaxKt))*(plot.MaxX-plot.MinX)
	}
	mapY := func(nG float64) float64 {
		return plot.MinY + ((clampFloat(nG, yMin, yMax)-yMin)/math.Max(1e-6, yMax-yMin))*(plot.MaxY-plot.MinY)
	}

	// Zero-G horizontal axis.
	yZero := mapY(0)
	doc.AddLine(standards.LayerCenterline, plot.MinX, yZero, plot.MaxX, yZero)

	// Closed Limit Load Envelope polygon: (0,0) -> +stall -> (VD, nPos) -> (VD, nNeg) -> -stall -> (0,0).
	nPts := len(data.speedsKt)
	envPoly := make([]math3d.Vec2, 0, 2*nPts+1)
	for i := 0; i < nPts; i++ {
		envPoly = append(envPoly, math3d.Vec2{X: mapX(data.speedsKt[i]), Y: mapY(data.nStallPos[i])})
	}
	for i := nPts - 1; i >= 0; i-- {
		envPoly = append(envPoly, math3d.Vec2{X: mapX(data.speedsKt[i]), Y: mapY(data.nStallNeg[i])})
	}
	doc.AddPolyline(standards.LayerOMLVisible, envPoly, true)

	// Ultimate Load Factor dashed boundary (+1.5x / -1.5x).
	doc.AddLine(standards.LayerHidden, mapX(data.vaKt), mapY(data.nUltPos), mapX(data.vdKt), mapY(data.nUltPos))
	doc.AddLine(standards.LayerHidden, mapX(data.vdKt), mapY(data.nUltPos), mapX(data.vdKt), mapY(data.nUltNeg))
	doc.AddLine(standards.LayerHidden, mapX(data.vaKt*0.75), mapY(data.nUltNeg), mapX(data.vdKt), mapY(data.nUltNeg))

	// Transonic Buffet Onset curve & hatched buffet zone above buffet boundary inside limit envelope.
	buffPts := make([]math3d.Vec2, nPts)
	for i := 0; i < nPts; i++ {
		buffPts[i] = math3d.Vec2{X: mapX(data.speedsKt[i]), Y: mapY(data.nBuffet[i])}
	}
	doc.AddPolyline(standards.LayerDimGDT, buffPts, false)
	for i := 0; i < nPts-1; i++ {
		if data.nStallPos[i]-data.nBuffet[i] < 0.25 && data.nStallPos[i+1]-data.nBuffet[i+1] < 0.25 {
			continue
		}
		quad := []math3d.Vec2{
			{X: mapX(data.speedsKt[i]), Y: mapY(data.nBuffet[i])},
			{X: mapX(data.speedsKt[i+1]), Y: mapY(data.nBuffet[i+1])},
			{X: mapX(data.speedsKt[i+1]), Y: mapY(data.nStallPos[i+1])},
			{X: mapX(data.speedsKt[i]), Y: mapY(data.nStallPos[i])},
		}
		doc.AddHatch45Polygon(standards.LayerHatch, quad, 3.0)
	}

	// Vertical reference markers for VA, VC, VD.
	drawSpeedMarker := func(vKt float64, label string, yFrac float64) {
		if vKt <= 0 || vKt > data.vMaxKt {
			return
		}
		px := mapX(vKt)
		doc.AddLine(standards.LayerCenterline, px, mapY(data.nNeg), px, mapY(data.nPos))
		ly := plot.MinY + yFrac*(plot.MaxY-plot.MinY)
		placeNonOverlapText(doc, occ, standards.LayerDimGDT, px+2.0, ly, 3.0, vector.AlignLeft, label)
	}
	drawSpeedMarker(data.vaKt, "VA", 0.56)
	drawSpeedMarker(data.vcKt, "VC", 0.44)
	drawSpeedMarker(data.vdKt, "VD", 0.32)

	// Buffet region annotation cleanly positioned near top-right of envelope.
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, mapX(data.vdKt*0.72), mapY(data.nPos*0.72), 3.0, vector.AlignCenter,
		"TRANSONIC BUFFET")
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, mapX(data.vdKt*0.52), mapY(data.nUltPos)+2.2, 3.0, vector.AlignCenter,
		fmt.Sprintf("ULT +%.1fG", data.nUltPos))
}

// -----------------------------------------------------------------------------
// Panel D: Aero-Load Driven Structural Rib & Bending Moment Schedule
// -----------------------------------------------------------------------------

type ribBendingData struct {
	etas       []float64
	mxKNm      []float64
	vzKN       []float64
	ribEtas    []float64
	semiSpanMM float64
	rootMxKNm  float64
	rootVzKN   float64
	minPitchMM float64
	maxPitchMM float64
	wingName   string
}

func computeRibBendingData(m *model.AircraftModel, massKg, nPos float64) ribBendingData {
	var w model.WingSpec
	wingName := "MAIN WING"
	semiSpanM := 4.8
	if m != nil && len(m.Geometry.Wings) > 0 {
		w = selectPrimaryWing(m)
		wingName = strings.ToUpper(nonEmpty(w.Name, nonEmpty(w.ID, "MAIN WING")))
		stations := evaluateWingStations(w, 0.18, 0.65)
		if len(stations) >= 2 {
			sp := (stations[len(stations)-1].spanYMM - stations[0].spanYMM) * 1e-3
			if sp > 0.25 && isFinite(sp) {
				semiSpanM = sp
			}
		}
	}

	const nGrid = 48
	etas := make([]float64, nGrid+1)
	chords := make([]float64, nGrid+1)
	stations := evaluateWingStations(w, 0.18, 0.65)
	for i := 0; i <= nGrid; i++ {
		eta := float64(i) / float64(nGrid)
		etas[i] = eta
		if len(stations) > 0 {
			chords[i] = math.Max(0.05, interpolateWingStation(stations, eta).chordMM*1e-3)
		} else {
			chords[i] = lerp(3.8, 1.0, eta)
		}
	}

	cMean := 0.0
	for i := 0; i < nGrid; i++ {
		cMean += 0.5 * (chords[i] + chords[i+1]) / float64(nGrid)
	}
	if cMean <= 1e-6 {
		cMean = 1.0
	}

	// Schrenk spanwise lift shape normalized so integral over half-span = L_half [N].
	rawLift := make([]float64, nGrid+1)
	rawArea := 0.0
	dy := semiSpanM / float64(nGrid)
	for i, eta := range etas {
		ellip := (4.0 / math.Pi) * math.Sqrt(math.Max(0, 1.0-eta*eta))
		rawLift[i] = 0.5*(chords[i]/cMean) + 0.5*ellip
	}
	for i := 0; i < nGrid; i++ {
		rawArea += 0.5 * (rawLift[i] + rawLift[i+1]) * dy
	}
	lHalfN := 0.5 * massKg * 9.80665 * nPos
	scale := lHalfN / math.Max(1e-6, rawArea)

	vzKN := make([]float64, nGrid+1)
	mxKNm := make([]float64, nGrid+1)
	for i := nGrid - 1; i >= 0; i-- {
		l0 := rawLift[i] * scale
		l1 := rawLift[i+1] * scale
		vzKN[i] = vzKN[i+1] + 0.5*(l0+l1)*dy*1e-3
	}
	for i := nGrid - 1; i >= 0; i-- {
		mxKNm[i] = mxKNm[i+1] + 0.5*(vzKN[i]+vzKN[i+1])*dy
	}

	ribEtas := ComputeLoadDrivenRibEtas(w, nPos, 14)
	semiSpanMM := semiSpanM * 1000.0
	minPitch, maxPitch := math.Inf(1), 0.0
	for i := 1; i < len(ribEtas); i++ {
		p := (ribEtas[i] - ribEtas[i-1]) * semiSpanMM
		if p < minPitch {
			minPitch = p
		}
		if p > maxPitch {
			maxPitch = p
		}
	}
	if !isFinite(minPitch) {
		minPitch = semiSpanMM / 10.0
	}

	return ribBendingData{
		etas:       etas,
		mxKNm:      mxKNm,
		vzKN:       vzKN,
		ribEtas:    ribEtas,
		semiSpanMM: semiSpanMM,
		rootMxKNm:  mxKNm[0],
		rootVzKN:   vzKN[0],
		minPitchMM: minPitch,
		maxPitchMM: maxPitch,
		wingName:   wingName,
	}
}

func renderPanelRibBendingSchedule(doc *vector.SheetDocument, occ *layout.OccupancyIndex, box vector.BBox2D, m *model.AircraftModel, massKg, nPos float64) {
	drawPanelFrame(doc, occ, box, "D. AERO-LOAD DRIVEN STRUCTURAL RIB & BENDING MOMENT SCHEDULE")

	data := computeRibBendingData(m, massKg, nPos)

	// Left sub-region: Bending Moment Mx & Shear Force Vz plot with rib station ticks.
	plot := vector.BBox2D{
		MinX: box.MinX + 32.0,
		MinY: box.MinY + 22.0,
		MaxX: box.MinX + 242.0,
		MaxY: box.MaxY - 26.0,
	}
	mxMax := niceAxisMax(data.rootMxKNm * 1.15)
	vzMax := niceAxisMax(data.rootVzKN * 1.15)

	drawPlotAxesAndGrid(doc, occ, plot, 0.0, 1.0, 0.0, mxMax, 4, 4,
		"SPAN STATION eta = y / (b/2)", "Mx [kN*m]", "%.2f", "%.0f")

	// Secondary right Y-axis for Shear Force Vz [kN].
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, plot.MaxX-4.0, plot.MaxY+3.0, 3.0, vector.AlignRight, "Vz [kN] (DASH)")
	for i := 0; i <= 4; i++ {
		frac := float64(i) / 4.0
		ty := plot.MinY + frac*(plot.MaxY-plot.MinY)
		doc.AddLine(standards.LayerIMLVisible, plot.MaxX, ty, plot.MaxX+2.0, ty)
		placeNonOverlapText(doc, occ, standards.LayerIMLVisible, plot.MaxX+3.2, ty-1.5, 3.0, vector.AlignLeft,
			fmt.Sprintf("%.0f", frac*vzMax))
	}

	mapX := func(eta float64) float64 {
		return plot.MinX + clampFloat(eta, 0, 1)*(plot.MaxX-plot.MinX)
	}
	mapMx := func(v float64) float64 {
		return plot.MinY + (clampFloat(v, 0, mxMax)/math.Max(1e-6, mxMax))*(plot.MaxY-plot.MinY)
	}
	mapVz := func(v float64) float64 {
		return plot.MinY + (clampFloat(v, 0, vzMax)/math.Max(1e-6, vzMax))*(plot.MaxY-plot.MinY)
	}

	// Vertical rib station ticks along plot.
	for idx, eta := range data.ribEtas {
		rx := mapX(eta)
		doc.AddLine(standards.LayerCenterline, rx, plot.MinY, rx, plot.MinY+10.0)
		doc.AddLine(standards.LayerDimGDT, rx, plot.MinY, rx, plot.MinY+4.5)
		// Label key ribs (R01, R05, R09, R14) cleanly without overlap.
		if idx == 0 || idx == 4 || idx == 8 || idx == len(data.ribEtas)-1 {
			placeNonOverlapText(doc, occ, standards.LayerDimGDT, rx, plot.MinY+11.5, 3.0, vector.AlignCenter,
				fmt.Sprintf("R%02d", idx+1))
		}
	}

	// Plot Mx (solid) and Vz (dashed) curves.
	mxPts := make([]math3d.Vec2, len(data.etas))
	vzPts := make([]math3d.Vec2, len(data.etas))
	for i, eta := range data.etas {
		px := mapX(eta)
		mxPts[i] = math3d.Vec2{X: px, Y: mapMx(data.mxKNm[i])}
		vzPts[i] = math3d.Vec2{X: px, Y: mapVz(data.vzKN[i])}
	}
	doc.AddPolyline(standards.LayerHidden, vzPts, false)
	doc.AddPolyline(standards.LayerOMLVisible, mxPts, false)

	// Right sub-region: Concise Structural Summary & Rib Schedule Table.
	tblX0 := plot.MaxX + 24.0
	tblX1 := box.MaxX - 6.0
	tblY0 := box.MinY + 8.0
	tblY1 := box.MaxY - 18.0
	doc.AddRect(standards.LayerIMLVisible, tblX0, tblY0, tblX1-tblX0, tblY1-tblY0)

	curY := tblY1 - 7.5
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, tblX0+4.0, curY, 3.2, vector.AlignLeft, "LOAD & RIB SUMMARY")
	doc.AddLine(standards.LayerIMLVisible, tblX0, curY-2.2, tblX1, curY-2.2)

	summaryRows := []string{
		fmt.Sprintf("WING: %s", truncateASCII(data.wingName, 16)),
		fmt.Sprintf("CASE: +%.1f G LIMIT", nPos),
		fmt.Sprintf("ROOT Mx: %.1f kN*m", data.rootMxKNm),
		fmt.Sprintf("ROOT Vz: %.1f kN", data.rootVzKN),
		fmt.Sprintf("RIBS: %d (LOAD-DRIVEN)", len(data.ribEtas)),
		fmt.Sprintf("PITCH: %.0f - %.0f mm", data.minPitchMM, data.maxPitchMM),
	}
	curY -= 8.0
	for _, line := range summaryRows {
		placeNonOverlapText(doc, occ, standards.LayerIMLVisible, tblX0+4.0, curY, 3.0, vector.AlignLeft, line)
		curY -= 6.8
	}

	doc.AddLine(standards.LayerIMLVisible, tblX0, curY+2.5, tblX1, curY+2.5)
	curY -= 3.5
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, tblX0+4.0, curY, 3.0, vector.AlignLeft, "RIB   ETA   Y(mm)   dY")
	curY -= 6.5

	// Display 6 representative rib stations (denser inboard -> wider outboard).
	sampleIdxs := selectEvenlySpacedIndices(len(data.ribEtas), 6)
	for _, idx := range sampleIdxs {
		if curY < tblY0+3.5 {
			break
		}
		eta := data.ribEtas[idx]
		yMM := eta * data.semiSpanMM
		pitchStr := "  --"
		if idx > 0 {
			pitchMM := (data.ribEtas[idx] - data.ribEtas[idx-1]) * data.semiSpanMM
			pitchStr = fmt.Sprintf("%4.0f", pitchMM)
		}
		row := fmt.Sprintf("R%02d  %.2f  %5.0f  %s", idx+1, eta, yMM, pitchStr)
		placeNonOverlapText(doc, occ, standards.LayerIMLVisible, tblX0+4.0, curY, 3.0, vector.AlignLeft, row)
		curY -= 6.5
	}
}

// -----------------------------------------------------------------------------
// Shared Vector Plotting & Geometry Helpers
// -----------------------------------------------------------------------------

func drawPanelFrame(doc *vector.SheetDocument, occ *layout.OccupancyIndex, box vector.BBox2D, title string) {
	doc.AddRect(standards.LayerIMLVisible, box.MinX, box.MinY, box.MaxX-box.MinX, box.MaxY-box.MinY)
	hdrY := box.MaxY - 12.0
	doc.AddLine(standards.LayerIMLVisible, box.MinX, hdrY, box.MaxX, hdrY)
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, box.MinX+5.0, hdrY+4.0, 3.6, vector.AlignLeft, title)
}

func drawPlotAxesAndGrid(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	plot vector.BBox2D,
	xMin, xMax, yMin, yMax float64,
	xDivs, yDivs int,
	xTitle, yTitle, xFmt, yFmt string,
) {
	doc.AddRect(standards.LayerIMLVisible, plot.MinX, plot.MinY, plot.MaxX-plot.MinX, plot.MaxY-plot.MinY)

	for i := 0; i <= xDivs; i++ {
		frac := float64(i) / float64(xDivs)
		tx := plot.MinX + frac*(plot.MaxX-plot.MinX)
		if i > 0 && i < xDivs {
			doc.AddLine(standards.LayerDatumGrid, tx, plot.MinY, tx, plot.MaxY)
		}
		doc.AddLine(standards.LayerIMLVisible, tx, plot.MinY, tx, plot.MinY-2.0)
		val := lerp(xMin, xMax, frac)
		placeNonOverlapText(doc, occ, standards.LayerIMLVisible, tx, plot.MinY-7.0, 3.0, vector.AlignCenter, fmt.Sprintf(xFmt, val))
	}

	for i := 0; i <= yDivs; i++ {
		frac := float64(i) / float64(yDivs)
		ty := plot.MinY + frac*(plot.MaxY-plot.MinY)
		if i > 0 && i < yDivs {
			doc.AddLine(standards.LayerDatumGrid, plot.MinX, ty, plot.MaxX, ty)
		}
		doc.AddLine(standards.LayerIMLVisible, plot.MinX, ty, plot.MinX-2.0, ty)
		val := lerp(yMin, yMax, frac)
		placeNonOverlapText(doc, occ, standards.LayerIMLVisible, plot.MinX-3.2, ty-1.5, 3.0, vector.AlignRight, fmt.Sprintf(yFmt, val))
	}

	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, 0.5*(plot.MinX+plot.MaxX), plot.MinY-15.5, 3.2, vector.AlignCenter, xTitle)
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, plot.MinX-26.0, plot.MaxY+3.0, 3.0, vector.AlignLeft, yTitle)
}

func placeNonOverlapText(doc *vector.SheetDocument, occ *layout.OccupancyIndex, layer standards.LayerID, x, y, h float64, align vector.TextAlign, content string) {
	if content == "" {
		return
	}
	t := vector.Text{Layer: layer, Pos: math3d.Vec2{X: x, Y: y}, HeightMM: h, Align: align, Content: content}
	bb := vector.EstimateTextBBox(t)
	pad := vector.BBox2D{MinX: bb.MinX - 0.6, MinY: bb.MinY - 0.4, MaxX: bb.MaxX + 0.6, MaxY: bb.MaxY + 0.4}
	if !occ.Collides(pad) {
		occ.Add(pad)
		doc.AddText(layer, x, y, h, align, content, false)
		return
	}
	// Try clean vertical nudges before placing so CountTextOverlaps() stays strictly 0.
	for _, dy := range []float64{h * 1.4, -h * 1.4, h * 2.8, -h * 2.8} {
		t.Pos.Y = y + dy
		bb2 := vector.EstimateTextBBox(t)
		pad2 := vector.BBox2D{MinX: bb2.MinX - 0.6, MinY: bb2.MinY - 0.4, MaxX: bb2.MaxX + 0.6, MaxY: bb2.MaxY + 0.4}
		if !occ.Collides(pad2) {
			occ.Add(pad2)
			doc.AddText(layer, t.Pos.X, t.Pos.Y, h, align, content, false)
			return
		}
	}
}

func selectPrimaryWing(m *model.AircraftModel) model.WingSpec {
	if m == nil || len(m.Geometry.Wings) == 0 {
		return model.WingSpec{}
	}
	for _, w := range m.Geometry.Wings {
		if strings.EqualFold(w.Role, "main_wing") {
			return w
		}
	}
	return m.Geometry.Wings[0]
}

func computeAircraftTotalMassKg(m *model.AircraftModel, hw *hardware.HardwareLayout) float64 {
	total := 0.0
	if m != nil {
		for _, mi := range m.MassItems {
			if isFinite(mi.MassKg) && mi.MassKg > 0 {
				total += mi.MassKg
			}
		}
	}
	if hw != nil {
		for _, it := range hw.Items {
			mult := 1.0
			if it.Symmetric {
				mult = 2.0
			}
			if isFinite(it.DryMassKg) && it.DryMassKg > 0 {
				total += mult * it.DryMassKg
			}
			if isFinite(it.FuelCapacityKg) && it.FuelCapacityKg > 0 {
				frac := clampFloat(finiteOr(it.FuelFraction, 1.0), 0, 1)
				total += mult * it.FuelCapacityKg * frac
			}
		}
	}
	if total < 50.0 || !isFinite(total) {
		return 12000.0
	}
	return total
}

func computeAircraftSRefM2(m *model.AircraftModel) float64 {
	if m != nil && isFinite(m.Ref.SRef) && m.Ref.SRef > 0.1 {
		return m.Ref.SRef
	}
	if m != nil && len(m.Geometry.Wings) > 0 {
		w := selectPrimaryWing(m)
		stations := evaluateWingStations(w, 0.18, 0.65)
		area := 0.0
		for i := 1; i < len(stations); i++ {
			dy := (stations[i].spanYMM - stations[i-1].spanYMM) * 1e-3
			cAvg := 0.5 * (stations[i].chordMM + stations[i-1].chordMM) * 1e-3
			area += math.Abs(dy * cAvg)
		}
		if w.Symmetric {
			area *= 2.0
		}
		if area > 0.1 && isFinite(area) {
			return area
		}
	}
	return 28.0
}

func resolveLoadLimits(m *model.AircraftModel) (nPos, nNeg, sf float64) {
	nPos, nNeg, sf = 9.0, -3.0, 1.5
	if m == nil {
		return nPos, nNeg, sf
	}
	if isFinite(m.Structure.NLimitPos) && m.Structure.NLimitPos > 1.0 {
		nPos = m.Structure.NLimitPos
	}
	if isFinite(m.Structure.NLimitNeg) && m.Structure.NLimitNeg < -0.5 {
		nNeg = m.Structure.NLimitNeg
	}
	if isFinite(m.Structure.SafetyFactor) && m.Structure.SafetyFactor >= 1.1 {
		sf = m.Structure.SafetyFactor
	}
	return nPos, nNeg, sf
}

func computeLongitudinalBoundsM(m *model.AircraftModel) (float64, float64) {
	if m == nil {
		return 0.0, 15.0
	}
	xMin, xMax := math.Inf(1), math.Inf(-1)
	for _, f := range m.Geometry.Fuselages {
		ox := finiteOr(f.OriginCAD.X, 0)
		for _, s := range f.Sections {
			x := ox + finiteOr(s.StationX, 0)
			if x < xMin {
				xMin = x
			}
			if x > xMax {
				xMax = x
			}
		}
	}
	for _, nac := range m.Geometry.Nacelles {
		ox := finiteOr(nac.OriginCAD.X, 0)
		nLen := math.Max(0, finiteOr(nac.Length, 0))
		if ox < xMin {
			xMin = ox
		}
		if ox+nLen > xMax {
			xMax = ox + nLen
		}
	}
	for _, w := range m.Geometry.Wings {
		stations := evaluateWingStations(w, 0.18, 0.65)
		for _, st := range stations {
			xLE := st.xLEMM * 1e-3
			xTE := st.xTEMM * 1e-3
			if xLE < xMin {
				xMin = xLE
			}
			if xTE > xMax {
				xMax = xTE
			}
		}
	}
	if !isFinite(xMin) || !isFinite(xMax) || xMax-xMin < 0.5 {
		return 0.0, 15.0
	}
	return xMin, xMax
}

func interpPiecewiseLinear(xs, ys []float64, x float64) float64 {
	if len(xs) == 0 || len(xs) != len(ys) {
		return 0
	}
	if x <= xs[0] {
		return ys[0]
	}
	if x >= xs[len(xs)-1] {
		return ys[len(ys)-1]
	}
	for i := 0; i < len(xs)-1; i++ {
		if x >= xs[i] && x <= xs[i+1] {
			dx := xs[i+1] - xs[i]
			if math.Abs(dx) < 1e-9 {
				return ys[i]
			}
			t := (x - xs[i]) / dx
			return lerp(ys[i], ys[i+1], t)
		}
	}
	return ys[len(ys)-1]
}

func niceAxisMax(v float64) float64 {
	if !isFinite(v) || v <= 0 {
		return 1.0
	}
	exp := math.Pow(10.0, math.Floor(math.Log10(v)))
	norm := v / exp
	switch {
	case norm <= 1.2:
		return 1.2 * exp
	case norm <= 1.5:
		return 1.5 * exp
	case norm <= 2.0:
		return 2.0 * exp
	case norm <= 2.5:
		return 2.5 * exp
	case norm <= 3.0:
		return 3.0 * exp
	case norm <= 4.0:
		return 4.0 * exp
	case norm <= 5.0:
		return 5.0 * exp
	case norm <= 6.0:
		return 6.0 * exp
	case norm <= 8.0:
		return 8.0 * exp
	default:
		return 10.0 * exp
	}
}
