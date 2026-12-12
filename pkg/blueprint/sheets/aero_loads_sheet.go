package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

// ComputeLoadDrivenRibEtas returns strictly increasing non-uniform span stations
// eta in [0, 1] with denser rib spacing where root bending moment, shear force,
// and supersonic shock-expansion pressure gradient peak.
func ComputeLoadDrivenRibEtas(w model.WingSpec, nLimitPos float64, maxRibs int) []float64 {
	return highspeed.ComputeLoadDrivenRibEtas(w, nLimitPos, maxRibs)
}

// BuildAeroLoadsSheet generates an ISO A1 MIL-DTL-31000B / ASME Y14.5 aerodynamic
// loads and structural envelope engineering sheet driven directly by pkg/aero/highspeed:
//
//   - Panel A (Top-Left): Supersonic Area Rule A(x) vs FS Station (Sears-Haack & Eminton-Lord)
//   - Panel B (Top-Right): Supersonic Shock-Expansion Cp(x/c) Distribution (M=2.0, alpha=+5 deg)
//   - Panel C (Bottom-Left): Flight Envelope (V-n Diagram) & Transonic Buffet Boundary
//   - Panel D (Bottom-Right, above Title Block): Aero-Load Driven Structural Rib & Bending Moment Schedule
func BuildAeroLoadsSheet(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	sheetID string,
	sheetNum int,
	cfg Config,
	tb standards.TitleBlockData,
) *vector.SheetDocument {
	if cfg.Format == "" {
		cfg.Format = standards.FormatISOA1
	}
	if cfg.Units == "" {
		cfg.Units = standards.UnitsMM
	}
	if cfg.ReleaseStatus == "" {
		cfg.ReleaseStatus = standards.ReleaseProduction
	}
	if tb.DrawingTitle == "" {
		tb.DrawingTitle = "AERODYNAMIC LOADS, AREA RULE & STRUCTURAL ENVELOPE"
	}
	if tb.ScaleLabel == "" {
		tb.ScaleLabel = "NTS"
	}
	if tb.Units == "" {
		tb.Units = cfg.Units
	}
	if tb.ReleaseStatus == "" {
		tb.ReleaseStatus = cfg.ReleaseStatus
	}

	doc := vector.NewSheetDocument(sheetID, sheetNum, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	s := doc.Spec
	minX := s.MarginLeft + 8.0
	maxX := s.WidthMM - s.MarginRight - 8.0
	minY := s.MarginBot + 10.0
	maxY := s.HeightMM - s.MarginTop - 18.0 // Clears top-right revision block (14mm high)
	tbTopY := s.MarginBot + s.TitleBlockH

	// Resolve core aircraft physical parameters with finite defaults.
	acName := "AIRCRAFT"
	if m != nil {
		acName = strings.ToUpper(nonEmpty(m.Meta.Name, nonEmpty(m.Meta.ID, "AIRCRAFT")))
	}
	massKg := computeAircraftTotalMassKg(m, hw)
	sRef := computeAircraftSRefM2(m)
	nPos, nNeg, sf := resolveLoadLimits(m)
	ws := (massKg * 9.80665) / sRef

	// Sheet header banner (clears revision block on top-right).
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, minX, maxY-5.5, 4.4, vector.AlignLeft,
		"AERODYNAMIC LOADS, SUPERSONIC AREA RULE & STRUCTURAL ENVELOPE")
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, minX, maxY-11.5, 3.0, vector.AlignLeft,
		fmt.Sprintf("CONFIG: %s  |  MASS: %.0f KG  |  S_REF: %.2f m^2  |  W/S: %.0f N/m^2  |  LIMITS: +%.1fG / %.1fG (ULT %.1fX)",
			truncateASCII(acName, 26), massKg, sRef, ws, nPos, nNeg, sf))
	doc.AddLine(standards.LayerIMLVisible, minX, maxY-14.0, maxX, maxY-14.0)

	// 2x2 Panel Geometry (Panel D sits cleanly above bottom-right Title Block).
	gridTopY := maxY - 17.5
	gapX := 16.0
	gapY := 14.0
	colW := (maxX - minX - gapX) * 0.5
	leftX0, leftX1 := minX, minX+colW
	rightX0, rightX1 := leftX1+gapX, maxX

	midY := minY + (gridTopY-minY)*0.50
	topY0, topY1 := midY+gapY*0.5, gridTopY
	botLeftY0, botLeftY1 := minY+4.0, midY-gapY*0.5
	botRightY0 := math.Max(botLeftY0, tbTopY+9.0)
	botRightY1 := botLeftY1

	panelA := vector.BBox2D{MinX: leftX0, MinY: topY0, MaxX: leftX1, MaxY: topY1}
	panelB := vector.BBox2D{MinX: rightX0, MinY: topY0, MaxX: rightX1, MaxY: topY1}
	panelC := vector.BBox2D{MinX: leftX0, MinY: botLeftY0, MaxX: leftX1, MaxY: botLeftY1}
	panelD := vector.BBox2D{MinX: rightX0, MinY: botRightY0, MaxX: rightX1, MaxY: botRightY1}

	renderPanelAreaRule(doc, occ, panelA, m, sRef)
	renderPanelShockExpansionCp(doc, occ, panelB, m)
	renderPanelFlightEnvelope(doc, occ, panelC, m, massKg, sRef, nPos, nNeg, sf)
	renderPanelRibBendingSchedule(doc, occ, panelD, m, massKg, nPos)

	return doc
}

// -----------------------------------------------------------------------------
// Panel A: Supersonic Area Rule A(x) vs FS Station (Sears-Haack / Eminton-Lord)
// -----------------------------------------------------------------------------

type areaRuleData struct {
	xStationsM []float64
	actualArea []float64
	searsHaack []float64
	aMax       float64
	xAtMaxM    float64
	dwOverQ    float64
	cdWave     float64
	volumeM3   float64
}

func computeAreaRuleData(m *model.AircraftModel, sRef float64) areaRuleData {
	const nStations = 48
	xMin, xMax := computeLongitudinalBoundsM(m)
	length := xMax - xMin
	if length < 0.5 || !isFinite(length) {
		xMin, xMax, length = 0.0, 15.0, 15.0
	}

	xs := make([]float64, nStations)
	actual := make([]float64, nStations)
	for i := 0; i < nStations; i++ {
		u := float64(i) / float64(nStations-1)
		xs[i] = xMin + u*length
	}

	if m != nil {
		// 1. Fuselages & Canopies
		for _, f := range m.Geometry.Fuselages {
			secs := sortedFuselageSections(f.Sections)
			if len(secs) < 2 {
				continue
			}
			secX := make([]float64, len(secs))
			secA := make([]float64, len(secs))
			for j, s := range secs {
				secX[j] = finiteOr(f.OriginCAD.X, 0) + finiteOr(s.StationX, 0)
				pts, closed := sampleFuselageCrossSectionMM(f, s, 32)
				_, areaMM2 := polylinePerimeterAndArea(pts, closed)
				areaM2 := areaMM2 * 1e-6
				if areaM2 <= 0 {
					w := math.Max(0, finiteOr(s.Width, 0))
					h := math.Max(0, finiteOr(s.Height, 0))
					areaM2 = 0.25 * math.Pi * w * h
				}
				secA[j] = areaM2
			}
			for i, x := range xs {
				if x < secX[0] || x > secX[len(secX)-1] {
					continue
				}
				actual[i] += interpPiecewiseLinear(secX, secA, x)
			}
		}

		// 2. Nacelles
		for _, nac := range m.Geometry.Nacelles {
			nLen := finiteOr(nac.Length, 0)
			if nLen <= 1e-3 {
				continue
			}
			x0 := finiteOr(nac.OriginCAD.X, 0)
			dIn := math.Max(0, finiteOr(nac.InletDia, 0))
			dMax := math.Max(dIn, finiteOr(nac.MaxDia, dIn))
			dOut := math.Max(0, finiteOr(nac.ExitDia, dIn))
			mult := 1.0
			if nac.Symmetric {
				mult = 2.0
			}
			for i, x := range xs {
				if x < x0 || x > x0+nLen {
					continue
				}
				u := (x - x0) / nLen
				var d float64
				if u <= 0.45 {
					d = lerp(dIn, dMax, u/0.45)
				} else {
					d = lerp(dMax, dOut, (u-0.45)/0.55)
				}
				actual[i] += mult * 0.25 * math.Pi * d * d
			}
		}

		// 3. Wings, Canards, and Tails (24 spanwise thickness slices per surface)
		fSpar := finiteOr(m.Structure.FrontSparFrac, 0.18)
		rSpar := finiteOr(m.Structure.RearSparFrac, 0.65)
		for _, w := range m.Geometry.Wings {
			stations := evaluateWingStations(w, fSpar, rSpar)
			if len(stations) < 2 {
				continue
			}
			semiSpanM := (stations[len(stations)-1].spanYMM - stations[0].spanYMM) * 1e-3
			if semiSpanM <= 1e-3 {
				continue
			}
			mult := 1.0
			if w.Symmetric {
				mult = 2.0
			}
			const nStrips = 24
			dSpan := semiSpanM / float64(nStrips)
			for sIdx := 0; sIdx < nStrips; sIdx++ {
				eta := (float64(sIdx) + 0.5) / float64(nStrips)
				st := interpolateWingStation(stations, eta)
				xLE := st.xLEMM * 1e-3
				xTE := st.xTEMM * 1e-3
				chord := xTE - xLE
				if chord <= 1e-4 {
					continue
				}
				af := sampleAirfoilSection(st.airfoilSpec)
				for i, x := range xs {
					if x <= xLE || x >= xTE {
						continue
					}
					xc := (x - xLE) / chord
					yUp, yLo := airfoilThicknessAtX(af, xc)
					thick := math.Max(0, (yUp-yLo)*chord)
					actual[i] += mult * thick * dSpan
				}
			}
		}
	}

	// Ensure non-degenerate baseline curve if model has no geometry.
	aMax := 0.0
	xAtMax := xMin + 0.5*length
	for i, a := range actual {
		if a > aMax {
			aMax = a
			xAtMax = xs[i]
		}
	}
	if aMax <= 1e-4 {
		aMax = 1.6
		for i := 0; i < nStations; i++ {
			u := float64(i) / float64(nStations-1)
			actual[i] = aMax * math.Pow(4.0*u*(1.0-u), 1.5)
		}
		xAtMax = xMin + 0.5*length
	}

	vol := 0.0
	for i := 0; i < nStations-1; i++ {
		vol += 0.5 * (actual[i] + actual[i+1]) * (xs[i+1] - xs[i])
	}

	// Sears-Haack minimum-wave-drag optimum curve matching peak area & length:
	// S_SH(u) = A_max * [4*u*(1-u)]^(3/2)
	sh := make([]float64, nStations)
	for i := 0; i < nStations; i++ {
		u := float64(i) / float64(nStations-1)
		sh[i] = aMax * math.Pow(math.Max(0, 4.0*u*(1.0-u)), 1.5)
	}

	dist := aero.AreaDistribution{
		Mach:       2.0,
		RollAngles: []float64{0},
		XStations:  xs,
		Areas:      [][]float64{actual},
		MaxArea:    aMax,
		Length:     length,
		Volume:     vol,
	}
	dwQ, cdWave, err := highspeed.EmintonLordWaveDrag(dist, sRef)
	if err != nil || !isFinite(dwQ) || !isFinite(cdWave) {
		dwQ = (9.0 * math.Pi / 2.0) * (aMax * aMax) / (length * length)
		cdWave = dwQ / math.Max(1.0, sRef)
	}

	return areaRuleData{
		xStationsM: xs,
		actualArea: actual,
		searsHaack: sh,
		aMax:       aMax,
		xAtMaxM:    xAtMax,
		dwOverQ:    dwQ,
		cdWave:     cdWave,
		volumeM3:   vol,
	}
}

func renderPanelAreaRule(doc *vector.SheetDocument, occ *layout.OccupancyIndex, box vector.BBox2D, m *model.AircraftModel, sRef float64) {
	drawPanelFrame(doc, occ, box, "A. SUPERSONIC AREA RULE - A(x) vs FS STATION (SEARS-HAACK / EMINTON-LORD)")

	data := computeAreaRuleData(m, sRef)

	// KPI strip & legend directly beneath header.
	kpiY := box.MaxY - 22.0
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, box.MinX+6.0, kpiY, 3.0, vector.AlignLeft,
		fmt.Sprintf("A_MAX=%.2f m^2 @ FS %.0f mm | CD_WAVE=%.4f | Dw/q=%.3f m^2",
			data.aMax, data.xAtMaxM*1000.0, data.cdWave, data.dwOverQ))

	// Legend swatches on right of KPI row.
	legX := box.MaxX - 118.0
	doc.AddLine(standards.LayerOMLVisible, legX, kpiY+1.5, legX+10.0, kpiY+1.5)
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, legX+12.0, kpiY, 3.0, vector.AlignLeft, "ACTUAL A(x)")
	legX2 := box.MaxX - 58.0
	doc.AddLine(standards.LayerHidden, legX2, kpiY+1.5, legX2+10.0, kpiY+1.5)
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, legX2+12.0, kpiY, 3.0, vector.AlignLeft, "SEARS-HAACK")

	plot := vector.BBox2D{
		MinX: box.MinX + 32.0,
		MinY: box.MinY + 22.0,
		MaxX: box.MaxX - 10.0,
		MaxY: box.MaxY - 32.0,
	}
	xMinMM := data.xStationsM[0] * 1000.0
	xMaxMM := data.xStationsM[len(data.xStationsM)-1] * 1000.0
	yMax := niceAxisMax(data.aMax * 1.18)

	drawPlotAxesAndGrid(doc, occ, plot, xMinMM, xMaxMM, 0, yMax, 4, 4,
		"FUSELAGE STATION FS [mm]", "AREA A(x) [m^2]", "%.0f", "%.2f")

	mapX := func(xMM float64) float64 {
		return plot.MinX + ((xMM-xMinMM)/math.Max(1e-6, xMaxMM-xMinMM))*(plot.MaxX-plot.MinX)
	}
	mapY := func(a float64) float64 {
		return plot.MinY + (clampFloat(a, 0, yMax)/math.Max(1e-6, yMax))*(plot.MaxY-plot.MinY)
	}

	n := len(data.xStationsM)
	actualPts := make([]math3d.Vec2, n)
	shPts := make([]math3d.Vec2, n)
	for i := 0; i < n; i++ {
		px := mapX(data.xStationsM[i] * 1000.0)
		actualPts[i] = math3d.Vec2{X: px, Y: mapY(data.actualArea[i])}
		shPts[i] = math3d.Vec2{X: px, Y: mapY(data.searsHaack[i])}
	}

	// Hatch delta zones between actual A(x) and Sears-Haack optimum.
	for i := 0; i < n-1; i++ {
		d0 := math.Abs(data.actualArea[i] - data.searsHaack[i])
		d1 := math.Abs(data.actualArea[i+1] - data.searsHaack[i+1])
		if d0+d1 < 0.03*data.aMax {
			continue
		}
		quad := []math3d.Vec2{actualPts[i], actualPts[i+1], shPts[i+1], shPts[i]}
		doc.AddHatch45Polygon(standards.LayerHatch, quad, 3.2)
	}

	// Plot curves: Sears-Haack dashed, Actual CAD solid thick.
	doc.AddPolyline(standards.LayerHidden, shPts, false)
	doc.AddPolyline(standards.LayerOMLVisible, actualPts, false)

	// Mark peak A_max station.
	peakX := mapX(data.xAtMaxM * 1000.0)
	peakY := mapY(data.aMax)
	doc.AddLine(standards.LayerCenterline, peakX, plot.MinY, peakX, peakY)
	doc.AddCircle(standards.LayerDimGDT, peakX, peakY, 2.0)
}

// -----------------------------------------------------------------------------
// Panel B: Supersonic Shock-Expansion Cp(x/c) Distribution (Mach 2.0, +5 deg)
// -----------------------------------------------------------------------------

type cpPanelData struct {
	prof         highspeed.CpProfile2D
	sectionLabel string
	mach         float64
	alphaDeg     float64
}

func computeShockExpansionPanelData(m *model.AircraftModel) cpPanelData {
	const mach = 2.0
	const alphaDeg = 5.0
	alphaRad := alphaDeg * math.Pi / 180.0

	var spec model.AirfoilSpec
	hasWing := false
	if m != nil && len(m.Geometry.Wings) > 0 {
		w := selectPrimaryWing(m)
		if len(w.Sections) > 0 {
			spec = w.Sections[0].Airfoil
			hasWing = true
		}
	}

	// Try direct airfoil from wing if it has a sharp supersonic LE that remains attached at M=2.0.
	if hasWing {
		if sec, err := airfoil.FromSpec(spec, 41); err == nil && sec != nil && len(sec.Points) >= 8 {
			if isSharpSupersonicLE(sec) {
				aeroSec := &aero.AirfoilSection{
					ID:             sec.ID,
					Points:         sec.Points,
					Chord:          1.0,
					ThicknessRatio: sec.ThicknessRatio,
					MaxThickXC:     sec.MaxThickX,
					CamberRatio:    sec.CamberRatio,
				}
				if prof, err := highspeed.ShockExpansion2DProfile(aeroSec, mach, alphaRad); err == nil && len(prof.UpperX) > 2 {
					return cpPanelData{
						prof:         prof,
						sectionLabel: fmt.Sprintf("%s (EXACT)", formatAirfoilLabel(spec)),
						mach:         mach,
						alphaDeg:     alphaDeg,
					}
				}
			}
			// Blunt subsonic LE detaches at M=2.0 -> use exact sharp-LE biconvex equivalent with same t/c.
			tc := clampFloat(finiteOr(sec.ThicknessRatio, 0.04), 0.03, 0.08)
			camber := clampFloat(finiteOr(sec.CamberRatio, 0.0), -0.02, 0.02)
			if eqSec, err := airfoil.Biconvex(tc, camber, 41); err == nil && eqSec != nil && len(eqSec.Points) >= 8 {
				aeroSec := &aero.AirfoilSection{
					ID:             fmt.Sprintf("Biconvex-%.1fpct", tc*100.0),
					Points:         eqSec.Points,
					Chord:          1.0,
					ThicknessRatio: tc,
					CamberRatio:    camber,
				}
				if prof, err := highspeed.ShockExpansion2DProfile(aeroSec, mach, alphaRad); err == nil && len(prof.UpperX) > 2 {
					return cpPanelData{
						prof:         prof,
						sectionLabel: fmt.Sprintf("BICONVEX %.1f%% (SHARP-LE EQUIV OF %s)", tc*100.0, formatAirfoilLabel(spec)),
						mach:         mach,
						alphaDeg:     alphaDeg,
					}
				}
			}
		}
	}

	// Fallback: canonical 4% biconvex supersonic airfoil.
	fb, _ := airfoil.Biconvex(0.04, 0.0, 41)
	if fb == nil {
		fb = airfoil.NACA4(0, 0, 0.04, 41, true)
	}
	aeroSec := &aero.AirfoilSection{ID: "Biconvex-4pct", Points: fb.Points, Chord: 1.0, ThicknessRatio: 0.04}
	prof, _ := highspeed.ShockExpansion2DProfile(aeroSec, mach, alphaRad)
	return cpPanelData{
		prof:         prof,
		sectionLabel: "BICONVEX 4.0% (SUPERSONIC REF)",
		mach:         mach,
		alphaDeg:     alphaDeg,
	}
}

func isSharpSupersonicLE(sec *airfoil.Section) bool {
	if sec == nil || len(sec.Upper) < 3 || len(sec.Lower) < 3 {
		return false
	}
	if sec.LERadius > 0.002 {
		return false
	}
	// Check leading-edge slope against weak-shock attachment margin (< 18 deg at M=2.0).
	const maxLESlopeRad = 18.0 * math.Pi / 180.0
	dux := sec.Upper[1].X - sec.Upper[0].X
	duy := sec.Upper[1].Y - sec.Upper[0].Y
	dlx := sec.Lower[1].X - sec.Lower[0].X
	dly := sec.Lower[1].Y - sec.Lower[0].Y
	if dux <= 1e-7 || dlx <= 1e-7 {
		return false
	}
	if math.Abs(math.Atan2(duy, dux)) > maxLESlopeRad || math.Abs(math.Atan2(dly, dlx)) > maxLESlopeRad {
		return false
	}
	return true
}

func renderPanelShockExpansionCp(doc *vector.SheetDocument, occ *layout.OccupancyIndex, box vector.BBox2D, m *model.AircraftModel) {
	drawPanelFrame(doc, occ, box, "B. SUPERSONIC SHOCK-EXPANSION Cp(x/c) DISTRIBUTION (M=2.0, ALPHA=+5.0 DEG)")

	data := computeShockExpansionPanelData(m)
	prof := data.prof

	// KPI metrics & legend directly beneath header.
	kpiY := box.MaxY - 22.0
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, box.MinX+6.0, kpiY, 3.0, vector.AlignLeft,
		fmt.Sprintf("M=%.2f | ALPHA=+%.1f DEG | Cl=%.3f | Cd_w=%.4f | Cm=%.3f",
			data.mach, data.alphaDeg, prof.Cl, prof.Cdw, prof.CmC2))

	legX := box.MaxX - 114.0
	doc.AddLine(standards.LayerOMLVisible, legX, kpiY+1.5, legX+10.0, kpiY+1.5)
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, legX+12.0, kpiY, 3.0, vector.AlignLeft, "UPPER Cp")
	legX2 := box.MaxX - 54.0
	doc.AddLine(standards.LayerHidden, legX2, kpiY+1.5, legX2+10.0, kpiY+1.5)
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, legX2+12.0, kpiY, 3.0, vector.AlignLeft, "LOWER Cp")

	plot := vector.BBox2D{
		MinX: box.MinX + 32.0,
		MinY: box.MinY + 22.0,
		MaxX: box.MaxX - 10.0,
		MaxY: box.MaxY - 32.0,
	}

	// Inverted aerospace convention: plot yVal = -Cp so suction (-Cp > 0) is UP.
	minNegCp, maxNegCp := math.Inf(1), math.Inf(-1)
	for _, c := range prof.UpperCp {
		v := -c
		if v < minNegCp {
			minNegCp = v
		}
		if v > maxNegCp {
			maxNegCp = v
		}
	}
	for _, c := range prof.LowerCp {
		v := -c
		if v < minNegCp {
			minNegCp = v
		}
		if v > maxNegCp {
			maxNegCp = v
		}
	}
	if !isFinite(minNegCp) || !isFinite(maxNegCp) || maxNegCp-minNegCp < 0.05 {
		minNegCp, maxNegCp = -0.35, 0.35
	}
	span := maxNegCp - minNegCp
	yMin := math.Floor((minNegCp-0.15*span)*20.0) / 20.0
	yMax := math.Ceil((maxNegCp+0.18*span)*20.0) / 20.0

	drawPlotAxesAndGrid(doc, occ, plot, 0.0, 1.0, yMin, yMax, 4, 4,
		"CHORD FRACTION x/c", "-Cp (SUCTION UP)", "%.2f", "%.2f")

	mapX := func(xc float64) float64 {
		return plot.MinX + clampFloat(xc, 0, 1)*(plot.MaxX-plot.MinX)
	}
	mapY := func(negCp float64) float64 {
		return plot.MinY + ((clampFloat(negCp, yMin, yMax)-yMin)/math.Max(1e-6, yMax-yMin))*(plot.MaxY-plot.MinY)
	}

	// Zero Cp centerline.
	if yMin < 0 && yMax > 0 {
		yZero := mapY(0)
		doc.AddLine(standards.LayerCenterline, plot.MinX, yZero, plot.MaxX, yZero)
	}

	upperPts := make([]math3d.Vec2, len(prof.UpperX))
	for i := range prof.UpperX {
		upperPts[i] = math3d.Vec2{X: mapX(prof.UpperX[i]), Y: mapY(-prof.UpperCp[i])}
	}
	lowerPts := make([]math3d.Vec2, len(prof.LowerX))
	for i := range prof.LowerX {
		lowerPts[i] = math3d.Vec2{X: mapX(prof.LowerX[i]), Y: mapY(-prof.LowerCp[i])}
	}

	doc.AddPolyline(standards.LayerOMLVisible, upperPts, false)
	doc.AddPolyline(standards.LayerHidden, lowerPts, false)

	// Mark LE oblique-shock compression peak on lower surface.
	if len(lowerPts) > 0 {
		pk := lowerPts[0]
		doc.AddCircle(standards.LayerDimGDT, pk.X, pk.Y, 2.0)
		labelX := math.Min(plot.MaxX-96.0, pk.X+12.0)
		labelY := math.Max(plot.MinY+6.0, pk.Y-1.5)
		doc.AddLine(standards.LayerDimGDT, pk.X+2.2, pk.Y, labelX-2.0, labelY+1.5)
		placeNonOverlapText(doc, occ, standards.LayerDimGDT, labelX, labelY, 3.0, vector.AlignLeft,
			fmt.Sprintf("LE SHOCK PEAK Cp=+%.3f", prof.LowerCp[0]))
	}

	// Mark Prandtl-Meyer expansion gradient arrow along upper surface mid-chord.
	if len(upperPts) > 6 {
		p1 := upperPts[len(upperPts)/3]
		p2 := upperPts[(2*len(upperPts))/3]
		doc.AddLine(standards.LayerDimGDT, p1.X, p1.Y+7.0, p2.X, p2.Y+7.0)
		doc.AddArrowhead(standards.LayerDimGDT, p2.X, p2.Y+7.0, p1.X-p2.X, p1.Y-p2.Y, 3.0, 1.0)
		placeNonOverlapText(doc, occ, standards.LayerIMLVisible, p1.X, math.Min(plot.MaxY-7.0, p1.Y+10.5), 3.0, vector.AlignLeft,
			"PRANDTL-MEYER EXPANSION")
	}

	// Section label cleanly placed at top-left inside plot area.
	placeNonOverlapText(doc, occ, standards.LayerIMLVisible, plot.MaxX-4.0, plot.MinY+5.0, 3.0, vector.AlignRight,
		truncateASCII("SECTION: "+data.sectionLabel, 46))
}

// -----------------------------------------------------------------------------
// Panel C: Flight Envelope (V-n Diagram) & Transonic Buffet Boundary
// -----------------------------------------------------------------------------

type vnEnvelopeData struct {
	vMaxKt    float64
	vaKt      float64
	vcKt      float64
	vdKt      float64
	mcr       float64
	mdd       float64
	vMcrKt    float64
	vMddKt    float64
	nPos      float64
	nNeg      float64
	nUltPos   float64
	nUltNeg   float64
	ws        float64
	speedsKt  []float64
	nStallPos []float64
	nStallNeg []float64
	nBuffet   []float64
}

func computeFlightEnvelopeData(m *model.AircraftModel, massKg, sRef, nPos, nNeg, sf float64) vnEnvelopeData {
	const ktToMS = 0.514444
	if !isFinite(massKg) || massKg < 50.0 {
		massKg = 12000.0
	}
	if !isFinite(sRef) || sRef < 0.1 {
		sRef = 28.0
	}
	if !isFinite(nPos) || nPos <= 0.5 {
		nPos = 9.0
	}
	if !isFinite(nNeg) || nNeg >= -0.1 {
		nNeg = -3.0
	}
	if !isFinite(sf) || sf < 1.0 {
		sf = 1.5
	}
	isa0 := atmo.DefaultISA().Sample(0.0)
	rho0 := isa0.Rho
	a0 := isa0.SpeedOfSound
	ws := (massKg * 9.80665) / math.Max(1.0, sRef)

	tc := 0.06
	sweepQC := 32.0 * math.Pi / 180.0
	if m != nil && len(m.Geometry.Wings) > 0 {
		w := selectPrimaryWing(m)
		stations := evaluateWingStations(w, 0.18, 0.65)
		if len(stations) > 0 {
			tc = clampFloat(stations[0].thickRatio, 0.03, 0.18)
		}
		if len(stations) > 1 {
			sweepQC = clampFloat(math.Abs(stations[1].sweepDeg)*math.Pi/180.0, 0.0, 1.15)
		}
	}

	const clMaxPos = 1.45
	const clMaxNeg = -0.95

	vaMS := math.Sqrt((2.0 * nPos * ws) / (rho0 * clMaxPos))
	vaKt := vaMS / ktToMS
	vdKt := math.Max(760.0, math.Min(900.0, math.Ceil((vaKt*1.65)/50.0)*50.0))
	vcKt := 0.80 * vdKt

	// Evaluate baseline transonic Mcr / Mdd at design cruise CL.
	trRef := highspeed.EvaluateTransonic(0.85, 0.25, tc, sweepQC, true)
	mcr := clampFloat(trRef.Mcr, 0.60, 0.96)
	mdd := clampFloat(trRef.Mdd, mcr+0.05, 1.05)
	vMcrKt := (mcr * a0) / ktToMS
	vMddKt := (mdd * a0) / ktToMS

	const nPts = 64
	speeds := make([]float64, nPts)
	nPosCurve := make([]float64, nPts)
	nNegCurve := make([]float64, nPts)
	nBuffCurve := make([]float64, nPts)

	for i := 0; i < nPts; i++ {
		vKt := vdKt * float64(i) / float64(nPts-1)
		vMS := vKt * ktToMS
		q := 0.5 * rho0 * vMS * vMS
		speeds[i] = vKt

		nsPos := math.Min(nPos, (q*clMaxPos)/ws)
		nsNeg := math.Max(nNeg, (q*clMaxNeg)/ws)
		nPosCurve[i] = nsPos
		nNegCurve[i] = nsNeg

		mach := vMS / a0
		clEst := 0.0
		if q > 10.0 {
			clEst = clampFloat(ws/q, 0.05, clMaxPos)
		}
		tr := highspeed.EvaluateTransonic(mach, clEst, tc, sweepQC, true)
		nb := math.Min(nPos, (q*tr.CLBuffet)/ws)
		nBuffCurve[i] = math.Min(nb, nsPos)
	}

	return vnEnvelopeData{
		vMaxKt:    vdKt * 1.08,
		vaKt:      vaKt,
		vcKt:      vcKt,
		vdKt:      vdKt,
		mcr:       mcr,
		mdd:       mdd,
		vMcrKt:    vMcrKt,
		vMddKt:    vMddKt,
		nPos:      nPos,
		nNeg:      nNeg,
		nUltPos:   nPos * sf,
		nUltNeg:   nNeg * sf,
		ws:        ws,
		speedsKt:  speeds,
		nStallPos: nPosCurve,
		nStallNeg: nNegCurve,
		nBuffet:   nBuffCurve,
	}
}
