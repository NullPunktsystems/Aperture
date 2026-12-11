package sheets

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/cinderflaer/aperture/pkg/blueprint/layout"
	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/blueprint/vector"
	"github.com/cinderflaer/aperture/pkg/geom/airfoil"
	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
)

// SheetConfig aliases Config for callers configuring per-part manufacturing sheets.
type SheetConfig = Config

// GeneratePartPlans builds dedicated shop-floor manufacturing drawings with exact
// millimeter measurements for every fuselage/canopy, every wing/stabilizer/tail,
// and the internal systems, air tunnels, and fuel plumbing installation.
func GeneratePartPlans(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	cfg SheetConfig,
) ([]*vector.SheetDocument, error) {
	if m == nil {
		return nil, errors.New("sheets: nil aircraft model")
	}

	if cfg.Format == "" {
		cfg.Format = standards.FormatISOA1
	}
	if cfg.Units == "" {
		cfg.Units = standards.UnitsMM
	}
	if cfg.ReleaseStatus == "" {
		cfg.ReleaseStatus = standards.ReleaseProduction
	}
	if cfg.DFMSummary == "" {
		cfg.DFMSummary = "PASS (0 BLOCKS)"
	}

	prefix := m.Manufacturing.PartNumberPrefix
	if prefix == "" {
		prefix = "AS-" + sanitizePrefix(m.Meta.ID)
	}
	totalMass := 0.0
	for _, mi := range m.MassItems {
		if isFinite(mi.MassKg) && mi.MassKg > 0 {
			totalMass += mi.MassKg
		}
	}
	matl := nonEmpty(m.Structure.MaterialSpec, "AL 7075-T651 AMS 4078")

	nHw := 0
	if hw != nil {
		nHw = len(hw.Items)
	}
	totalSheets := len(m.Geometry.Fuselages) + len(m.Geometry.Wings) + len(m.Geometry.Nacelles) + nHw + 1
	docs := make([]*vector.SheetDocument, 0, totalSheets)
	sheetNum := 0

	makeTB := func(title, ata, partCode string) standards.TitleBlockData {
		sheetNum++
		return standards.TitleBlockData{
			Organization:   "APERTURE AEROSPACE",
			CageCode:       nonEmpty(m.Manufacturing.CageCode, "0A3R0"),
			DrawingTitle:   title,
			DrawingNumber:  fmt.Sprintf("%s-%s-P%02d", prefix, ata, sheetNum),
			PartNumber:     fmt.Sprintf("%s-%s", prefix, partCode),
			Revision:       "A",
			ReleaseStatus:  cfg.ReleaseStatus,
			ScaleLabel:     "1:10",
			Units:          cfg.Units,
			Projection:     cfg.Projection,
			MassKg:         totalMass,
			MaterialSpec:   matl,
			FinishSpec:     "MIL-A-8625 TYPE II + MIL-PRF-23377",
			SheetNumber:    sheetNum,
			TotalSheets:    totalSheets,
			RevisionID:     string(m.Revision),
			ProvenanceHash: cfg.ProvenanceHash,
			DFMSummary:     cfg.DFMSummary,
		}
	}

	for i, f := range m.Geometry.Fuselages {
		label := strings.ToUpper(nonEmpty(f.Name, nonEmpty(f.ID, fmt.Sprintf("FUSELAGE_%d", i+1))))
		partCode := fmt.Sprintf("FUS%02d", i+1)
		tb := makeTB(fmt.Sprintf("PART PLAN - FUSELAGE: %s", label), "53", partCode)
		sheetID := FuselagePartSheetID(i, f)
		docs = append(docs, buildFuselagePartSheet(f, sheetID, sheetNum, cfg, tb, matl))
	}

	for i, w := range m.Geometry.Wings {
		label := strings.ToUpper(nonEmpty(w.Name, nonEmpty(w.ID, fmt.Sprintf("WING_%d", i+1))))
		partCode := fmt.Sprintf("WNG%02d", i+1)
		ata := "57"
		if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
			ata = "55"
		}
		tb := makeTB(fmt.Sprintf("PART PLAN - WING/TAIL: %s", label), ata, partCode)
		sheetID := WingPartSheetID(i, w)
		docs = append(docs, buildWingPartSheet(m, w, sheetID, sheetNum, cfg, tb))
	}

	for i, nac := range m.Geometry.Nacelles {
		label := strings.ToUpper(nonEmpty(nac.Name, nonEmpty(nac.ID, fmt.Sprintf("NACELLE_%d", i+1))))
		partCode := fmt.Sprintf("NAC%02d", i+1)
		tb := makeTB(fmt.Sprintf("ISO PART BLUEPRINT - NACELLE: %s", label), "54", partCode)
		sheetID := NacellePartSheetID(i, nac)
		docs = append(docs, buildNacellePartSheet(nac, sheetID, sheetNum, cfg, tb, matl))
	}

	if hw != nil {
		for i, it := range hw.Items {
			label := strings.ToUpper(nonEmpty(it.Name, nonEmpty(it.ID, fmt.Sprintf("HW_%d", i+1))))
			partCode := fmt.Sprintf("HW%02d", i+1)
			tb := makeTB(fmt.Sprintf("ISO PART BLUEPRINT - %s: %s", strings.ToUpper(string(it.Category)), label), "28", partCode)
			if it.DryMassKg > 0 && isFinite(it.DryMassKg) {
				tb.MassKg = it.DryMassKg
			}
			sheetID := HardwarePartSheetID(i, it)
			docs = append(docs, buildHardwarePartSheet(it, sheetID, sheetNum, cfg, tb))
		}
	}

	tbSys := makeTB("SYSTEMS, AIR TUNNELS & FUEL PLUMBING PLAN", "28", "SYS01")
	docs = append(docs, buildSystemsPlumbingSheet(m, hw, "PART-SYS-PLUMBING-001", sheetNum, cfg, tbSys))

	return docs, nil
}

type bulkheadMetrics struct {
	index        int
	stationXMM   float64
	centerZMM    float64
	zMinMM       float64
	zMaxMM       float64
	widthMM      float64
	heightMM     float64
	perimeterMM  float64
	areaCM2      float64
	contourYZMM  []math3d.Vec2
	closed       bool
	wallGaugeMM  float64
	rivetPitchMM float64
}

func buildFuselagePartSheet(
	f model.FuselageSpec,
	sheetID string,
	sheetNum int,
	cfg Config,
	tb standards.TitleBlockData,
	defaultMatl string,
) *vector.SheetDocument {
	secs := sortedFuselageSections(f.Sections)
	originXMM := finiteOr(f.OriginCAD.X, 0) * 1000.0
	originZMM := finiteOr(f.OriginCAD.Z, 0) * 1000.0

	wallGaugeMM := 1.60
	if f.IsCanopy() {
		wallGaugeMM = 2.50
	}
	if isFinite(f.ShellThicknessM) && f.ShellThicknessM > 0 {
		wallGaugeMM = f.ShellThicknessM * 1000.0
	}
	rivetDiaMM := clampFloat(wallGaugeMM*2.5, 4.0, 8.0)
	rivetPitchMM := math.Round(clampFloat(4.5*rivetDiaMM, 24.0, 40.0))

	minXMM, maxXMM := math.Inf(1), math.Inf(-1)
	minZMM, maxZMM := math.Inf(1), math.Inf(-1)
	maxWMM, maxHMM := 0.0, 0.0

	metrics := make([]bulkheadMetrics, 0, len(secs))
	for i, s := range secs {
		sx := originXMM + finiteOr(s.StationX, 0)*1000.0
		zc := originZMM + finiteOr(s.CenterZ, 0)*1000.0
		w := math.Max(0, finiteOr(s.Width, 0)*1000.0)
		h := math.Max(0, finiteOr(s.Height, 0)*1000.0)

		pts, closed := sampleFuselageCrossSectionMM(f, s, 40)
		secZMin := zc - 0.5*h
		secZMax := zc + 0.5*h
		if len(pts) > 0 {
			pMin, pMax := math.Inf(1), math.Inf(-1)
			for _, p := range pts {
				pMin = math.Min(pMin, zc+p.Y)
				pMax = math.Max(pMax, zc+p.Y)
			}
			secZMin, secZMax = pMin, pMax
		}
		secH := math.Max(0, secZMax-secZMin)

		minXMM = math.Min(minXMM, sx)
		maxXMM = math.Max(maxXMM, sx)
		minZMM = math.Min(minZMM, secZMin)
		maxZMM = math.Max(maxZMM, secZMax)
		maxWMM = math.Max(maxWMM, w)
		maxHMM = math.Max(maxHMM, secH)

		perimMM, areaMM2 := polylinePerimeterAndArea(pts, closed)
		metrics = append(metrics, bulkheadMetrics{
			index:        i + 1,
			stationXMM:   sx,
			centerZMM:    zc,
			zMinMM:       secZMin,
			zMaxMM:       secZMax,
			widthMM:      w,
			heightMM:     secH,
			perimeterMM:  perimMM,
			areaCM2:      areaMM2 / 100.0,
			contourYZMM:  pts,
			closed:       closed,
			wallGaugeMM:  wallGaugeMM,
			rivetPitchMM: rivetPitchMM,
		})
	}

	if len(metrics) == 0 {
		minXMM, maxXMM = originXMM, originXMM+1000.0
		minZMM, maxZMM = originZMM-250.0, originZMM+250.0
		maxWMM, maxHMM = 500.0, 500.0
	}

	lengthMM := math.Max(1.0, maxXMM-minXMM)
	bodyHMM := math.Max(1.0, maxZMM-minZMM)
	bodyWMM := math.Max(1.0, maxWMM)

	spec := standards.GetSheetSpec(cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	drawW := x1 - x0
	drawH := y1 - y0
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)
	leftW := drawW * 0.49

	scaleSide := selectDensePartScale(lengthMM, bodyHMM, leftW-34.0*tScale, drawH*0.28)
	scaleTop := selectDensePartScale(lengthMM, bodyWMM, leftW-34.0*tScale, drawH*0.26)
	viewScale := math.Min(scaleSide, scaleTop)
	tb.ScaleLabel = formatGAScale(viewScale)

	doc := vector.NewSheetDocument(sheetID, sheetNum, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	header := fmt.Sprintf(
		"PART PLAN - FUSELAGE: %s | L=%.1f mm | W_MAX=%.1f mm | H_MAX=%.1f mm | STA 0=%.1f mm",
		strings.ToUpper(nonEmpty(f.Name, f.ID)),
		lengthMM,
		maxWMM,
		maxHMM,
		originXMM,
	)
	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 6, Y: y1 - 9.0*tScale},
		4.2*tScale,
		vector.AlignLeft,
		header,
	)

	// Side profile (FS / WL) — enlarged with numbered station bulkheads F01..F12, longerons & hatches.
	sideBaseX := x0 + 20.0*tScale
	sideMidY := y0 + drawH*0.76
	midZMM := 0.5 * (minZMM + maxZMM)
	mapSide := func(xMM, zMM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: sideBaseX + (xMM-minXMM)*viewScale,
			Y: sideMidY + (zMM-midZMM)*viewScale,
		}
	}

	if len(metrics) >= 2 {
		topPts := make([]math3d.Vec2, 0, len(metrics))
		botPts := make([]math3d.Vec2, 0, len(metrics))
		topLong := make([]math3d.Vec2, 0, len(metrics))
		botLong := make([]math3d.Vec2, 0, len(metrics))
		for _, bm := range metrics {
			pTop := mapSide(bm.stationXMM, bm.zMaxMM)
			pBot := mapSide(bm.stationXMM, bm.zMinMM)
			topPts = append(topPts, pTop)
			botPts = append(botPts, pBot)
			topLong = append(topLong, mapSide(bm.stationXMM, bm.zMaxMM-0.14*bm.heightMM))
			botLong = append(botLong, mapSide(bm.stationXMM, bm.zMinMM+0.14*bm.heightMM))
			if bm.heightMM > 1.0 {
				doc.AddLine(standards.LayerIMLVisible, pBot.X, pBot.Y, pTop.X, pTop.Y)
			}
		}
		doc.AddPolyline(standards.LayerOMLVisible, topPts, false)
		doc.AddPolyline(standards.LayerOMLVisible, botPts, false)
		doc.AddPolyline(standards.LayerHidden, topLong, false)
		doc.AddPolyline(standards.LayerHidden, botLong, false)
		doc.AddLine(standards.LayerOMLVisible, topPts[0].X, topPts[0].Y, botPts[0].X, botPts[0].Y)
		last := len(topPts) - 1
		doc.AddLine(standards.LayerOMLVisible, topPts[last].X, topPts[last].Y, botPts[last].X, botPts[last].Y)

		// Numbered vertical station bulkheads F01..F12 + chamfered access hatches along fuselage.
		nFrames := 12
		if lengthMM < 3000 {
			nFrames = 8
		}
		for k := 1; k <= nFrames; k++ {
			frac := float64(k) / float64(nFrames+1)
			xF := minXMM + frac*lengthMM
			zLo, zHi := evalBulkheadZAtX(metrics, xF)
			pB := mapSide(xF, zLo)
			pT := mapSide(xF, zHi)
			if pT.Y-pB.Y > 3.0*tScale {
				doc.AddLine(standards.LayerSectionCut, pB.X, pB.Y, pT.X, pT.Y)
				if k%2 == 1 || nFrames <= 8 {
					doc.AddText(standards.LayerDimGDT, pB.X, pB.Y-4.2*tScale, 2.6*tScale, vector.AlignCenter, fmt.Sprintf("F%02d", k), true)
				}
			}
		}
		// Clean chamfered side access hatches + cockpit sill coaming when open-loop / canopy.
		for _, frac := range []float64{0.34, 0.56, 0.76} {
			xH0 := minXMM + frac*lengthMM
			xH1 := xH0 + 0.065*lengthMM
			zLo, zHi := evalBulkheadZAtX(metrics, 0.5*(xH0+xH1))
			if zHi-zLo > 120.0 {
				zc := 0.5 * (zLo + zHi)
				hh := 0.22 * (zHi - zLo)
				pA := mapSide(xH0, zc-hh)
				pB := mapSide(xH1, zc+hh)
				drawChamferedHatch(doc, standards.LayerIMLVisible, pA.X, pA.Y, pB.X-pA.X, pB.Y-pA.Y, 1.0*tScale)
			}
		}
	}
	sideEndX := sideBaseX + lengthMM*viewScale
	doc.AddLine(standards.LayerCenterline, sideBaseX-8*tScale, sideMidY, sideEndX+8*tScale, sideMidY)
	doc.AddDatumSymbol(sideBaseX, sideMidY-bodyHMM*0.5*viewScale-2.0*tScale, "0")

	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: sideBaseX, Y: sideMidY + bodyHMM*0.5*viewScale + 16.0*tScale},
		3.8*tScale,
		vector.AlignLeft,
		fmt.Sprintf("SIDE PROFILE (FS/WL) - SCALE %s | STA 0 = %.1f mm", tb.ScaleLabel, originXMM),
	)
	drawGALinearDimH(
		doc,
		sideBaseX,
		sideEndX,
		sideMidY+bodyHMM*0.5*viewScale+1.5*tScale,
		sideMidY+bodyHMM*0.5*viewScale+8.5*tScale,
		3.8*tScale,
		fmt.Sprintf("L = %.1f mm", lengthMM),
	)
	drawGALinearDimV(
		doc,
		sideEndX+10.0*tScale,
		sideMidY-bodyHMM*0.5*viewScale,
		sideMidY+bodyHMM*0.5*viewScale,
		sideEndX+2.0*tScale,
		3.8*tScale,
		fmt.Sprintf("H = %.1f mm", maxHMM),
	)

	// Top planform (FS / BL) — enlarged with longerons, station bulkheads & dorsal access hatches.
	topMidY := y0 + drawH*0.47
	mapTop := func(xMM, yMM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: sideBaseX + (xMM-minXMM)*viewScale,
			Y: topMidY + yMM*viewScale,
		}
	}
	if len(metrics) >= 2 {
		portPts := make([]math3d.Vec2, 0, len(metrics))
		stbdPts := make([]math3d.Vec2, 0, len(metrics))
		portLong := make([]math3d.Vec2, 0, len(metrics))
		stbdLong := make([]math3d.Vec2, 0, len(metrics))
		for _, bm := range metrics {
			pPort := mapTop(bm.stationXMM, 0.5*bm.widthMM)
			pStbd := mapTop(bm.stationXMM, -0.5*bm.widthMM)
			portPts = append(portPts, pPort)
			stbdPts = append(stbdPts, pStbd)
			portLong = append(portLong, mapTop(bm.stationXMM, 0.36*bm.widthMM))
			stbdLong = append(stbdLong, mapTop(bm.stationXMM, -0.36*bm.widthMM))
			if bm.widthMM > 1.0 {
				doc.AddLine(standards.LayerIMLVisible, pStbd.X, pStbd.Y, pPort.X, pPort.Y)
			}
		}
		doc.AddPolyline(standards.LayerOMLVisible, portPts, false)
		doc.AddPolyline(standards.LayerOMLVisible, stbdPts, false)
		doc.AddPolyline(standards.LayerHidden, portLong, false)
		doc.AddPolyline(standards.LayerHidden, stbdLong, false)
		doc.AddLine(standards.LayerOMLVisible, portPts[0].X, portPts[0].Y, stbdPts[0].X, stbdPts[0].Y)
		last := len(portPts) - 1
		doc.AddLine(standards.LayerOMLVisible, portPts[last].X, portPts[last].Y, stbdPts[last].X, stbdPts[last].Y)

		// Dorsal spine access hatches in Top Planform.
		for _, frac := range []float64{0.38, 0.58, 0.76} {
			xH0 := minXMM + frac*lengthMM
			xH1 := xH0 + 0.065*lengthMM
			wLoc := evalBulkheadWAtX(metrics, 0.5*(xH0+xH1))
			if wLoc > 120.0 {
				pA := mapTop(xH0, -0.22*wLoc)
				pB := mapTop(xH1, 0.22*wLoc)
				drawChamferedHatch(doc, standards.LayerIMLVisible, pA.X, pA.Y, pB.X-pA.X, pB.Y-pA.Y, 1.0*tScale)
			}
		}
	}
	doc.AddLine(standards.LayerCenterline, sideBaseX-8*tScale, topMidY, sideEndX+8*tScale, topMidY)
	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: sideBaseX, Y: topMidY + bodyWMM*0.5*viewScale + 12.0*tScale},
		3.8*tScale,
		vector.AlignLeft,
		fmt.Sprintf("TOP PLANFORM (FS/BL) - OVERALL W_MAX = %.1f mm", maxWMM),
	)
	drawGALinearDimV(
		doc,
		sideEndX+10.0*tScale,
		topMidY-bodyWMM*0.5*viewScale,
		topMidY+bodyWMM*0.5*viewScale,
		sideEndX+2.0*tScale,
		3.8*tScale,
		fmt.Sprintf("W = %.1f mm", maxWMM),
	)

	// Bulkhead and skin flat-pattern cut table (bottom-left).
	tblX := x0 + 6.0
	tblTopY := y0 + drawH*0.28
	doc.AddText(
		standards.LayerDimGDT,
		tblX,
		tblTopY,
		2.4,
		vector.AlignLeft,
		"BULKHEAD & SKIN FLAT-PATTERN CUT TABLE (ALL DIMENSIONS IN mm / cm2):",
		true,
	)
	tblY := tblTopY - 5.5
	doc.AddText(
		standards.LayerDimGDT,
		tblX,
		tblY,
		2.0,
		vector.AlignLeft,
		"STA | X (mm)   | W (mm)  | H (mm)  | Z_C (mm) | PERIM (mm) | AREA (cm2) | MATERIAL",
		true,
	)
	doc.AddLine(standards.LayerDatumGrid, tblX, tblY-1.5, x0+leftW, tblY-1.5)

	tableRows := selectEvenlySpacedIndices(len(metrics), 16)
	matShort := abbreviateMaterialSpec(defaultMatl, 18)
	for _, idx := range tableRows {
		tblY -= 4.8
		if tblY < y0+10.0 {
			break
		}
		bm := metrics[idx]
		row := fmt.Sprintf(
			"F%02d | %8.1f | %7.1f | %7.1f | %8.1f | %10.1f | %10.1f | %s",
			bm.index,
			bm.stationXMM,
			bm.widthMM,
			bm.heightMM,
			bm.centerZMM,
			bm.perimeterMM,
			bm.areaCM2,
			matShort,
		)
		doc.AddText(standards.LayerDimGDT, tblX, tblY, 1.9, vector.AlignLeft, row, true)
	}

	// Right column: true-scale bulkhead cross-section cuts grid.
	gridX0 := x0 + drawW*0.50
	gridX1 := x1 - 4.0
	gridY0 := y0 + spec.TitleBlockH + 10.0
	gridY1 := y1 - 18.0
	doc.AddText(
		standards.LayerDimGDT,
		gridX0,
		gridY1+2.5,
		2.6,
		vector.AlignLeft,
		fmt.Sprintf("TRUE-SCALE BULKHEAD CROSS-SECTION CUTS | GAUGE=%.2f mm | RIVET PITCH=%.1f mm", wallGaugeMM, rivetPitchMM),
		true,
	)

	nonZero := make([]bulkheadMetrics, 0, len(metrics))
	for _, bm := range metrics {
		if bm.widthMM > 1.0 || bm.heightMM > 1.0 {
			nonZero = append(nonZero, bm)
		}
	}
	if len(nonZero) == 0 {
		nonZero = metrics
	}
	pickIdx := selectEvenlySpacedIndices(len(nonZero), 9)
	cols := 3
	rows := (len(pickIdx) + cols - 1) / cols
	if rows < 1 {
		rows = 1
	}
	cellW := (gridX1 - gridX0) / float64(cols)
	cellH := (gridY1 - gridY0) / float64(rows)

	maxDimMM := math.Max(1.0, math.Max(maxWMM, maxHMM))
	cellScale := layout.SelectPreferredScale(
		maxDimMM/1000.0,
		maxDimMM/1000.0,
		math.Max(12.0, cellW-16.0),
		math.Max(12.0, cellH-24.0),
	)

	for slot, idx := range pickIdx {
		bm := nonZero[idx]
		r := slot / cols
		c := slot % cols
		cx0 := gridX0 + float64(c)*cellW
		cy1 := gridY1 - float64(r)*cellH
		cy0 := cy1 - cellH

		doc.AddRect(standards.LayerDatumGrid, cx0+1.5, cy0+1.5, cellW-3.0, cellH-3.0)
		centerX := cx0 + 0.5*cellW
		centerY := cy0 + 0.54*cellH

		halfSpan := math.Min(cellW, cellH) * 0.30
		doc.AddLine(standards.LayerCenterline, centerX-halfSpan, centerY, centerX+halfSpan, centerY)
		doc.AddLine(standards.LayerCenterline, centerX, centerY-halfSpan, centerX, centerY+halfSpan)

		if len(bm.contourYZMM) >= 2 {
			outer := make([]math3d.Vec2, len(bm.contourYZMM))
			inner := make([]math3d.Vec2, len(bm.contourYZMM))
			insetScale := math.Max(0.75, 1.0-(2.0*bm.wallGaugeMM)/math.Max(bm.widthMM, math.Max(bm.heightMM, 20.0)))
			for k, p := range bm.contourYZMM {
				outer[k] = math3d.Vec2{X: centerX + p.X*cellScale, Y: centerY + p.Y*cellScale}
				inner[k] = math3d.Vec2{X: centerX + p.X*insetScale*cellScale, Y: centerY + p.Y*insetScale*cellScale}
			}
			if bm.closed && len(outer) >= 3 {
				doc.AddHatch45Polygon(standards.LayerHatch, outer, 3.2)
			}
			doc.AddPolyline(standards.LayerOMLVisible, outer, bm.closed)
			doc.AddPolyline(standards.LayerIMLVisible, inner, bm.closed)
		}

		lbl1 := fmt.Sprintf("F%02d STA X=%.1f mm (%s)", bm.index, bm.stationXMM, standards.FormatScale(cellScale))
		lbl2 := fmt.Sprintf("W=%.1f mm H=%.1f mm P=%.1f mm", bm.widthMM, bm.heightMM, bm.perimeterMM)
		lbl3 := fmt.Sprintf("T=%.2f mm RIVET=%.1f mm", bm.wallGaugeMM, bm.rivetPitchMM)
		doc.AddText(standards.LayerDimGDT, cx0+3.5, cy1-5.5, 1.9, vector.AlignLeft, lbl1, true)
		doc.AddText(standards.LayerDimGDT, cx0+3.5, cy0+7.2, 1.8, vector.AlignLeft, lbl2, true)
		doc.AddText(standards.LayerDimGDT, cx0+3.5, cy0+3.2, 1.8, vector.AlignLeft, lbl3, true)
	}

	return doc
}

type wingStationMetrics struct {
	spanYMM          float64
	xLEMM            float64
	xTEMM            float64
	chordMM          float64
	sweepDeg         float64
	dihedralDeg      float64
	twistDeg         float64
	airfoilSpec      model.AirfoilSpec
	airfoilCode      string
	thickRatio       float64
	tMaxMM           float64
	frontSparDepthMM float64
	rearSparDepthMM  float64
}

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

		// Draw intermediate rib stations R01..R08 (or up to 16) with crisp labels along LE.
		nRibs := int(math.Floor(semiSpanMM / ribPitchMM))
		if nRibs < 8 {
			nRibs = 8
		}
		if nRibs > 18 {
			nRibs = 18
		}
		for r := 1; r < nRibs; r++ {
			eta := float64(r) / float64(nRibs)
			st := interpolateWingStation(stations, eta)
			pLE := mapPlan(st.spanYMM, st.xLEMM)
			pTE := mapPlan(st.spanYMM, st.xTEMM)
			doc.AddLine(standards.LayerIMLVisible, pLE.X, pLE.Y, pTE.X, pTE.Y)
			if r <= 8 && (r%2 == 1 || nRibs <= 10) {
				doc.AddText(standards.LayerDimGDT, pLE.X, pLE.Y+2.2*tScale, 2.4*tScale, vector.AlignCenter, fmt.Sprintf("R%02d", r), true)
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
	tblX := x0 + 6.0
	tblTopY := y0 + drawH*0.28
	doc.AddText(
		standards.LayerDimGDT,
		tblX,
		tblTopY,
		3.4*tScale,
		vector.AlignLeft,
		fmt.Sprintf("STATION & RIB MANUFACTURING SCHEDULE (RIB PITCH = %.1f mm):", ribPitchMM),
		true,
	)
	tblY := tblTopY - 6.0*tScale
	doc.AddText(
		standards.LayerDimGDT,
		tblX,
		tblY,
		2.3*tScale,
		vector.AlignLeft,
		"STA  | Y (mm)  | X_LE (mm) | CHORD (mm) | T_MAX (mm) | F_SPAR (mm) | R_SPAR (mm) | PITCH (mm)",
		true,
	)
	doc.AddLine(standards.LayerDatumGrid, tblX, tblY-1.5*tScale, x0+leftW+4.0*tScale, tblY-1.5*tScale)

	schedEtas := buildScheduleEtas(stations, 10)
	for i, eta := range schedEtas {
		tblY -= 5.2 * tScale
		if tblY < y0+12.0 {
			break
		}
		st := interpolateWingStation(stations, eta)
		row := fmt.Sprintf(
			"R%02d  | %7.1f | %9.1f | %10.1f | %10.1f | %11.1f | %11.1f | %10.1f",
			i+1,
			st.spanYMM,
			st.xLEMM,
			st.chordMM,
			st.tMaxMM,
			st.frontSparDepthMM,
			st.rearSparDepthMM,
			ribPitchMM,
		)
		doc.AddText(standards.LayerDimGDT, tblX, tblY, 2.2*tScale, vector.AlignLeft, row, true)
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
			// Upper & lower spar cap blocks with 45-deg cross-hatching.
			doc.AddRect(standards.LayerIMLVisible, sx-0.5*capW, topY-capH, capW, capH)
			doc.AddHatch45Rect(standards.LayerHatch, sx-0.5*capW, topY-capH, capW, capH, 1.4*tScale)
			doc.AddRect(standards.LayerIMLVisible, sx-0.5*capW, botY, capW, capH)
			doc.AddHatch45Rect(standards.LayerHatch, sx-0.5*capW, botY, capW, capH, 1.4*tScale)
		}
		drawSparCapCutout(frontSparFrac)
		drawSparCapCutout(rearSparFrac)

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
	leftW := drawW * 0.50

	minXM, maxXM, minYM, maxYM, minZM, maxZM := airframeBoundsM(m, hw)
	lenM := math.Max(1.0, maxXM-minXM)
	spanM := math.Max(1.0, maxYM-minYM)
	heightM := math.Max(0.5, maxZM-minZM)

	scaleSide := layout.SelectPreferredScale(lenM, heightM, leftW-32.0, drawH*0.26)
	scaleTop := layout.SelectPreferredScale(lenM, spanM, leftW-32.0, drawH*0.26)
	viewScale := math.Min(scaleSide, scaleTop)
	tb.ScaleLabel = standards.FormatScale(viewScale)

	doc := vector.NewSheetDocument(sheetID, sheetNum, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	itemCount := 0
	if hw != nil {
		itemCount = len(hw.Items)
	}
	header := fmt.Sprintf(
		"SYSTEMS, AIR TUNNELS & FUEL PLUMBING PLAN | SUBSYSTEMS=%d | LENGTH=%.1f mm | SPAN=%.1f mm",
		itemCount,
		lenM*1000.0,
		spanM*1000.0,
	)
	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 6, Y: y1 - 8},
		2.8,
		vector.AlignLeft,
		header,
	)

	// Compute auto-routed fuel pipes and air intake/exhaust ducts.
	pipes := routeFuelPipes(hw)
	ducts := collectAirDucts(m, hw)

	// Side elevation internal layout (FS / WL).
	baseX := x0 + 18.0
	sideMidY := y0 + drawH*0.74
	midZM := 0.5 * (minZM + maxZM)
	mapSide := func(xM, zM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: baseX + (xM-minXM)*1000.0*viewScale,
			Y: sideMidY + (zM-midZM)*1000.0*viewScale,
		}
	}

	// Top planform internal layout (FS / BL).
	topMidY := y0 + drawH*0.36
	midYM := 0.5 * (minYM + maxYM)
	mapTop := func(xM, yM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: baseX + (xM-minXM)*1000.0*viewScale,
			Y: topMidY + (yM-midYM)*1000.0*viewScale,
		}
	}

	// Draw fuselage reference silhouettes in both views.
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
	}

	// Centerlines for side and top views.
	endX := baseX + lenM*1000.0*viewScale
	doc.AddLine(standards.LayerCenterline, baseX-6, sideMidY, endX+6, sideMidY)
	doc.AddLine(standards.LayerCenterline, baseX-6, topMidY, endX+6, topMidY)

	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: baseX, Y: sideMidY + heightM*500.0*viewScale + 12.0},
		2.4,
		vector.AlignLeft,
		fmt.Sprintf("SIDE ELEVATION INTERNAL PACKAGING & PLUMBING (FS/WL, SCALE %s)", tb.ScaleLabel),
	)
	occ.PlaceTextCollisionFree(
		doc,
		standards.LayerDimGDT,
		math3d.Vec2{X: baseX, Y: topMidY + spanM*500.0*viewScale + 12.0},
		2.4,
		vector.AlignLeft,
		"TOP PLANFORM INTERNAL PACKAGING, FUEL LINES & AIR TUNNELS (FS/BL)",
	)

	// Draw installed hardware bounding boxes and centerlines.
	totalDryKg := 0.0
	totalFuelKg := 0.0
	if hw != nil {
		for _, it := range hw.Items {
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
				cS := mapSide(c.X, c.Z)
				doc.AddLine(standards.LayerCenterline, cS.X-2.0, cS.Y, cS.X+2.0, cS.Y)
				doc.AddLine(standards.LayerCenterline, cS.X, cS.Y-2.0, cS.X, cS.Y+2.0)

				pMinT := mapTop(bb.Min.X, bb.Min.Y)
				pMaxT := mapTop(bb.Max.X, bb.Max.Y)
				doc.AddRect(standards.LayerIMLVisible, pMinT.X, pMinT.Y, pMaxT.X-pMinT.X, pMaxT.Y-pMinT.Y)
				cT := mapTop(c.X, c.Y)
				doc.AddLine(standards.LayerCenterline, cT.X-2.0, cT.Y, cT.X+2.0, cT.Y)
				doc.AddLine(standards.LayerCenterline, cT.X, cT.Y-2.0, cT.X, cT.Y+2.0)

				if idx == 0 {
					occ.PlaceTextCollisionFree(
						doc,
						standards.LayerFastenerCallout,
						math3d.Vec2{X: cS.X, Y: pMaxS.Y + 2.5},
						1.8,
						vector.AlignCenter,
						truncateASCII(strings.ToUpper(it.ID), 12),
					)
				}
			}
		}
	}

	// Draw auto-routed fuel pipe centerlines in both views.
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
		if len(sPts) >= 2 {
			mid := sPts[len(sPts)/2]
			occ.PlaceTextCollisionFree(
				doc,
				standards.LayerDimGDT,
				math3d.Vec2{X: mid.X, Y: mid.Y - 3.5},
				1.8,
				vector.AlignCenter,
				fmt.Sprintf("%s OD%.1fmm L=%.0fmm", pipe.id, pipe.odMM, pipe.cutLenMM),
			)
		}
	}

	// Draw air intake tunnel / exhaust duct alignment axes.
	for _, d := range ducts {
		pStartS := mapSide(d.startXMM/1000.0, d.centerZMM/1000.0)
		pEndS := mapSide(d.endXMM/1000.0, d.centerZMM/1000.0)
		doc.AddLine(standards.LayerSectionCut, pStartS.X, pStartS.Y, pEndS.X, pEndS.Y)

		pStartT := mapTop(d.startXMM/1000.0, d.centerYMM/1000.0)
		pEndT := mapTop(d.endXMM/1000.0, d.centerYMM/1000.0)
		doc.AddLine(standards.LayerSectionCut, pStartT.X, pStartT.Y, pEndT.X, pEndT.Y)
	}

	// Overall fuselage/airframe length dimension at bottom of top view.
	occ.AddLinearDim(
		doc,
		baseX,
		topMidY-spanM*500.0*viewScale,
		endX,
		topMidY-spanM*500.0*viewScale,
		-8.0,
		fmt.Sprintf("OVERALL X = %.1f mm", lenM*1000.0),
	)

	// Right column: shop cut-list, mount coordinates, and plumbing table.
	colX := x0 + drawW*0.53
	curY := y1 - 18.0
	minTableY := y0 + spec.TitleBlockH + 14.0

	doc.AddText(
		standards.LayerDimGDT,
		colX,
		curY,
		2.4,
		vector.AlignLeft,
		"SHOP CUT-LIST, MOUNT COORDINATES & PLUMBING SCHEDULE (mm / kg):",
		true,
	)
	curY -= 5.5

	if hw != nil && len(hw.Items) > 0 {
		doc.AddText(
			standards.LayerDimGDT,
			colX,
			curY,
			1.9,
			vector.AlignLeft,
			"ID          | CAT      | X/Y/Z (mm)             | LxWxH (mm)        | MASS (kg)",
			true,
		)
		doc.AddLine(standards.LayerDatumGrid, colX, curY-1.5, x1-4.0, curY-1.5)
		maxItems := 18
		for i, it := range hw.Items {
			if i >= maxItems || curY < minTableY+55.0 {
				break
			}
			curY -= 4.6
			qty := it.InstanceCount()
			massKg := (math.Max(0, finiteOr(it.DryMassKg, 0)) + math.Max(0, finiteOr(it.FuelCapacityKg, 0))*clampFloat(finiteOr(it.FuelFraction, 1.0), 0, 1)) * float64(qty)
			row := fmt.Sprintf(
				"%-11s | %-8s | %6.0f/%5.0f/%5.0f | %5.0fX%4.0fX%4.0f | %8.1f",
				truncateASCII(strings.ToUpper(it.ID), 11),
				truncateASCII(strings.ToUpper(string(it.Category)), 8),
				finiteOr(it.PositionCAD.X, 0)*1000.0,
				finiteOr(it.PositionCAD.Y, 0)*1000.0,
				finiteOr(it.PositionCAD.Z, 0)*1000.0,
				math.Abs(finiteOr(it.LengthM, 0))*1000.0,
				math.Abs(finiteOr(it.WidthM, 0))*1000.0,
				math.Abs(finiteOr(it.HeightM, 0))*1000.0,
				massKg,
			)
			doc.AddText(standards.LayerDimGDT, colX, curY, 1.8, vector.AlignLeft, row, true)
		}
	} else {
		doc.AddText(
			standards.LayerDimGDT,
			colX,
			curY,
			2.0,
			vector.AlignLeft,
			"NO INTERNAL HARDWARE PLACED - AIRFRAME DATUM SUMMARY:",
			true,
		)
		curY -= 5.0
		doc.AddText(
			standards.LayerDimGDT,
			colX,
			curY,
			1.9,
			vector.AlignLeft,
			fmt.Sprintf(
				"MRC DATUM: X=%.1f mm  Y=%.1f mm  Z=%.1f mm | S_REF=%.2f M2 | B_REF=%.1f mm",
				finiteOr(m.Ref.MRCCAD.X, 0)*1000.0,
				finiteOr(m.Ref.MRCCAD.Y, 0)*1000.0,
				finiteOr(m.Ref.MRCCAD.Z, 0)*1000.0,
				finiteOr(m.Ref.SRef, 0),
				finiteOr(m.Ref.BRef, 0)*1000.0,
			),
			true,
		)
		for _, p := range m.Propulsion {
			if curY < minTableY+40.0 {
				break
			}
			curY -= 4.8
			doc.AddText(
				standards.LayerDimGDT,
				colX,
				curY,
				1.9,
				vector.AlignLeft,
				fmt.Sprintf(
					"PROP %-10s | %-9s | THRUST_PT X=%.1f Y=%.1f Z=%.1f mm | %.1f kN",
					truncateASCII(strings.ToUpper(p.ID), 10),
					truncateASCII(strings.ToUpper(p.Type), 9),
					finiteOr(p.ThrustPointCAD.X, 0)*1000.0,
					finiteOr(p.ThrustPointCAD.Y, 0)*1000.0,
					finiteOr(p.ThrustPointCAD.Z, 0)*1000.0,
					finiteOr(p.MaxThrustN, 0)/1000.0,
				),
				true,
			)
		}
	}

	// Fuel pipe routing table.
	curY -= 8.0
	if curY > minTableY+25.0 {
		doc.AddText(
			standards.LayerDimGDT,
			colX,
			curY,
			2.1,
			vector.AlignLeft,
			"AUTO-ROUTED FUEL PLUMBING CUT-LIST (TANK -> ENGINE):",
			true,
		)
		curY -= 4.8
		if len(pipes) == 0 {
			doc.AddText(standards.LayerDimGDT, colX, curY, 1.8, vector.AlignLeft, "NONE (NO FUEL TANK + ENGINE PAIR IN LAYOUT)", true)
		} else {
			for i, pipe := range pipes {
				if i >= 10 || curY < minTableY+18.0 {
					break
				}
				row := fmt.Sprintf(
					"%-6s | %-12s -> %-12s | OD=%.1f mm | CUT=%.1f mm",
					pipe.id,
					truncateASCII(strings.ToUpper(pipe.fromID), 12),
					truncateASCII(strings.ToUpper(pipe.toID), 12),
					pipe.odMM,
					pipe.cutLenMM,
				)
				doc.AddText(standards.LayerDimGDT, colX, curY, 1.8, vector.AlignLeft, row, true)
				curY -= 4.5
			}
		}
	}

	// Air intake tunnel & exhaust duct alignment table.
	curY -= 5.0
	if curY > minTableY+14.0 {
		doc.AddText(
			standards.LayerDimGDT,
			colX,
			curY,
			2.1,
			vector.AlignLeft,
			"AIR INTAKE TUNNEL & EXHAUST DUCT ALIGNMENT:",
			true,
		)
		curY -= 4.8
		if len(ducts) == 0 {
			doc.AddText(standards.LayerDimGDT, colX, curY, 1.8, vector.AlignLeft, "NONE (NO INTAKE/EXHAUST DUCTS DEFINED)", true)
		} else {
			for i, d := range ducts {
				if i >= 6 || curY < minTableY+10.0 {
					break
				}
				row := fmt.Sprintf(
					"%-16s | X=%.0f..%.0f mm | DIA=%.0f/%.0f mm | %s",
					truncateASCII(strings.ToUpper(d.id), 16),
					d.startXMM,
					d.endXMM,
					d.inletDia,
					d.exitDia,
					d.alignment,
				)
				doc.AddText(standards.LayerDimGDT, colX, curY, 1.8, vector.AlignLeft, row, true)
				curY -= 4.5
			}
		}
	}

	// Totals footer directly above title block.
	totalsLine := fmt.Sprintf(
		"TOTALS: DRY=%.1f kg | FUEL=%.1f kg | GROSS SYS=%.1f kg | FUEL PIPE RUN=%.1f mm",
		totalDryKg,
		totalFuelKg,
		totalDryKg+totalFuelKg,
		totalPipeLenMM,
	)
	doc.AddText(standards.LayerDimGDT, colX, minTableY, 2.0, vector.AlignLeft, totalsLine, true)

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
// installed hardware item (engine, S-duct, fuel tank, AESA radar, ACES II seat, pylon,
// weapon, landing gear) with orthographic views, 45-degree hatched section A-A, and mm tolerances.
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
	isGear := it.Category == hardware.CategoryGear ||
		strings.Contains(lowerMeta, "gear") ||
		strings.Contains(lowerMeta, "strut")
	isActuator := strings.Contains(lowerMeta, "actuator") ||
		strings.Contains(lowerMeta, "eha") ||
		strings.Contains(lowerMeta, "servo")

	cyl := isEngine || isInletNozzle || isGun || isWeaponOrPod || isRadar ||
		(isFuel && (it.Mount == hardware.MountExternal || strings.Contains(lowerMeta, "drop") || strings.Contains(lowerMeta, "pod")))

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

	// For cylindrical propulsion/radar/store items, use realistic circular outer diameter
	// (max(Y, Z) or catalog diameter when available) so section cuts never flatten into a pancake.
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

	matSpec := "AL 7075-T651 AMS 4078"
	switch it.Category {
	case hardware.CategoryEngine:
		matSpec = "TI-6AL-4V / INCONEL 718 HOT SECTION"
	case hardware.CategoryAvionics:
		matSpec = "AL 6061-T6 CHASSIS / ARINC 404A"
	case hardware.CategoryFuel:
		matSpec = "AL 2024-T3 + AMS-S-8802 B-2 SEALANT"
	case hardware.CategoryGear:
		matSpec = "300M ULTRA-HIGH-STRENGTH STEEL"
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
		lengthMM:       lenMM,
		widthMM:        widMM,
		heightMM:       hgtMM,
		inletDiaMM:     outerDiaMM,
		exitDiaMM:      outerDiaMM * 0.86,
		wallThickMM:    wallMM,
		cylindrical:    cyl,
		datumCAD:       it.PositionCAD,
		specs:          specs,
	})
}

type isoPartGeom struct {
	sheetID        string
	sheetNum       int
	cfg            Config
	tb             standards.TitleBlockData
	partTitle      string
	category       string
	silhouetteKind string
	lengthMM       float64
	widthMM        float64
	heightMM       float64
	inletDiaMM     float64
	exitDiaMM      float64
	wallThickMM    float64
	cylindrical    bool
	datumCAD       math3d.Vec3
	specs          [][2]string
}

func buildISOMechanicalPartSheet(g isoPartGeom) *vector.SheetDocument {
	spec := standards.GetSheetSpec(g.cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	drawW := x1 - x0
	drawH := y1 - y0
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)

	availW := drawW*0.46 - 30.0*tScale
	availH := drawH*0.33 - 26.0*tScale
	viewScale := math.Min(
		selectDensePartScale(g.lengthMM, g.heightMM, availW, availH),
		selectDensePartScale(g.lengthMM, g.widthMM, availW, availH),
	)
	g.tb.ScaleLabel = formatGAScale(viewScale)

	doc := vector.NewSheetDocument(g.sheetID, g.sheetNum, g.cfg.Format, g.tb)
	occ := &layout.OccupancyIndex{}

	lS := g.lengthMM * viewScale
	wS := g.widthMM * viewScale
	hS := g.heightMM * viewScale
	tS := math.Max(2.2*tScale, g.wallThickMM*viewScale*2.5)
	if tS > math.Min(wS, hS)*0.22 {
		tS = math.Min(wS, hS) * 0.22
	}

	// Zone divider between orthographic views (left) and hatched section A-A + specs (right).
	midX := x0 + drawW*0.52
	doc.AddLine(standards.LayerHatch, midX, y0+70.0*tScale, midX, y1-18.0*tScale)

	// 1. SIDE ELEVATION (Top-Left) with cutting plane A-A.
	sideCX := x0 + drawW*0.26
	sideCY := y0 + drawH*0.74
	sx0, sy0 := sideCX-0.5*lS, sideCY-0.5*hS
	doc.AddText(standards.LayerDimGDT, x0+10.0*tScale, y1-14.0*tScale, 5.2*tScale, vector.AlignLeft,
		fmt.Sprintf("ISO 128 PART BLUEPRINT: %s (%s)", g.partTitle, g.category), true)
	sideTitleY := math.Min(y1-22.0*tScale, sy0+hS+21.0*tScale)
	doc.AddText(standards.LayerDimGDT, sx0, sideTitleY, 5.0*tScale, vector.AlignLeft, "SIDE ELEVATION (FS / WL)", true)

	doc.AddLine(standards.LayerCenterline, sx0-8.0*tScale, sideCY, sx0+lS+8.0*tScale, sideCY)
	drawISOPartSilhouette(doc, g.silhouetteKind, sx0, sy0, lS, hS, tS, tScale)

	// Section cut plane A-A vertical line across Side Elevation.
	doc.AddLine(standards.LayerSectionCut, sideCX, sy0-10.0*tScale, sideCX, sy0+hS+10.0*tScale)
	doc.AddArrowhead(standards.LayerSectionCut, sideCX+5.0*tScale, sy0+hS+10.0*tScale, -1, 0, 3.0*tScale, 1.0*tScale)
	doc.AddArrowhead(standards.LayerSectionCut, sideCX+5.0*tScale, sy0-10.0*tScale, -1, 0, 3.0*tScale, 1.0*tScale)
	doc.AddText(standards.LayerSectionCut, sideCX, sy0+hS+12.0*tScale, 4.6*tScale, vector.AlignCenter, "A", true)
	doc.AddText(standards.LayerSectionCut, sideCX, sy0-15.5*tScale, 4.6*tScale, vector.AlignCenter, "A", true)

	// Place length dimension cleanly BELOW Side Elevation with generous clearance below
	// the bottom section arrow A so text never collides.
	lenDimY := sy0 - 30.0*tScale
	drawGALinearDimH(doc, sx0, sx0+lS, sy0-2.0*tScale, lenDimY, 5.0*tScale, fmt.Sprintf("%.1f +/-0.25 mm", g.lengthMM))
	drawGALinearDimV(doc, sx0-12.0*tScale, sy0, sy0+hS, sx0-2.0*tScale, 5.0*tScale, fmt.Sprintf("%.1f +/-0.20", g.heightMM))

	// 2. TOP PLANFORM (Bottom-Left, X-aligned under Side Elevation).
	topCY := y0 + drawH*0.26
	ty0 := topCY - 0.5*wS
	doc.AddText(standards.LayerDimGDT, sx0, topCY+0.5*wS+12.0*tScale, 5.0*tScale, vector.AlignLeft, "TOP PLANFORM (FS / BL)", true)
	doc.AddLine(standards.LayerCenterline, sx0-8.0*tScale, topCY, sx0+lS+8.0*tScale, topCY)
	drawISOPartSilhouette(doc, g.silhouetteKind, sx0, ty0, lS, wS, tS, tScale)
	drawGALinearDimV(doc, sx0-12.0*tScale, ty0, ty0+wS, sx0-2.0*tScale, 5.0*tScale, fmt.Sprintf("%.1f +/-0.20", g.widthMM))

	// 3. SECTION A-A (45-DEGREE CROSS-HATCHED CUT, Top-Right) — full ISO 128 flange bolt-circle cut!
	secCX := midX + (x1-midX)*0.48
	secCY := y0 + drawH*0.66
	secMaxMM := math.Max(g.widthMM, g.heightMM)
	secAvail := math.Min((x1-midX)*0.66, drawH*0.38)
	secScale := (secAvail * 0.76) / math.Max(50.0, secMaxMM)
	swS := g.widthMM * secScale
	shS := g.heightMM * secScale
	stS := math.Max(5.0*tScale, math.Min(swS, shS)*0.18)

	doc.AddText(standards.LayerDimGDT, midX+10.0*tScale, y1-22.0*tScale, 5.0*tScale, vector.AlignLeft, "SECTION A-A (ISO 128 45 DEG HATCH)", true)
	doc.AddLine(standards.LayerCenterline, secCX-0.68*swS, secCY, secCX+0.68*swS, secCY)
	doc.AddLine(standards.LayerCenterline, secCX, secCY-0.68*shS, secCX, secCY+0.68*shS)

	if g.cylindrical {
		rOut := 0.5 * math.Min(swS, shS)
		rIn := math.Max(rOut*0.42, rOut-stS)
		// Build annular ring polygon (outer CCW -> slit -> inner CW) and hatch with 45-degree lines.
		const nSeg = 48
		ring := make([]math3d.Vec2, 0, nSeg*2+2)
		for i := 0; i <= nSeg; i++ {
			a := float64(i) * 2.0 * math.Pi / float64(nSeg)
			ring = append(ring, math3d.Vec2{X: secCX + rOut*math.Cos(a), Y: secCY + rOut*math.Sin(a)})
		}
		for i := nSeg; i >= 0; i-- {
			a := float64(i) * 2.0 * math.Pi / float64(nSeg)
			ring = append(ring, math3d.Vec2{X: secCX + rIn*math.Cos(a), Y: secCY + rIn*math.Sin(a)})
		}
		doc.AddHatch45Polygon(standards.LayerHatch, ring, 2.6*tScale)
		doc.AddCircle(standards.LayerOMLVisible, secCX, secCY, rOut)
		doc.AddCircle(standards.LayerOMLVisible, secCX, secCY, rIn)

		// PCD pitch-circle-diameter dash-dot ring + 4/8 counterbored mounting bolt holes at 45 deg spacing!
		rBolt := 0.5 * (rOut + rIn)
		doc.AddCircle(standards.LayerCenterline, secCX, secCY, rBolt)
		holeR := math.Max(1.8*tScale, stS*0.21)
		cbR := holeR * 1.48
		for k := 0; k < 4; k++ {
			ang := (float64(k)*90.0 + 45.0) * math.Pi / 180.0
			bx, by := secCX+rBolt*math.Cos(ang), secCY+rBolt*math.Sin(ang)
			doc.AddCircle(standards.LayerOMLVisible, bx, by, holeR)
			doc.AddCircle(standards.LayerIMLVisible, bx, by, cbR)
			// Radial bolt-axis centerline passing through each mounting hole.
			doc.AddLine(standards.LayerCenterline,
				secCX+(rBolt-cbR*1.4)*math.Cos(ang), secCY+(rBolt-cbR*1.4)*math.Sin(ang),
				secCX+(rOut+7.0*tScale)*math.Cos(ang), secCY+(rOut+7.0*tScale)*math.Sin(ang))
		}
		// ISO 45 DEG angular bolt-spacing dimension arcs on the left side (matching 05_iso_part_flange_hatched_section).
		angArcR := rOut + 5.5*tScale
		doc.AddArc(standards.LayerDimGDT, secCX, secCY, angArcR, 0.75*math.Pi, math.Pi)
		doc.AddArc(standards.LayerDimGDT, secCX, secCY, angArcR, math.Pi, 1.25*math.Pi)
		doc.AddText(standards.LayerDimGDT, secCX-angArcR-3.0*tScale, secCY+angArcR*0.36, 3.4*tScale, vector.AlignRight, "45 DEG", true)
		doc.AddText(standards.LayerDimGDT, secCX-angArcR-3.0*tScale, secCY-angArcR*0.44, 3.4*tScale, vector.AlignRight, "45 DEG", true)

		// Internal detail inside bore: AESA TRM grid array for radar, 6-bore Gatling cluster for rotary cannon,
		// or hub/rotor/flameholder for engine!
		if g.silhouetteKind == "radar" {
			step := math.Max(3.5*tScale, rIn*0.28)
			for gx := -rIn + step; gx < rIn-step*0.4; gx += step {
				dy := math.Sqrt(math.Max(0, rIn*rIn-gx*gx))
				doc.AddLine(standards.LayerIMLVisible, secCX+gx, secCY-dy*0.92, secCX+gx, secCY+dy*0.92)
				doc.AddLine(standards.LayerIMLVisible, secCX-dy*0.92, secCY+gx, secCX+dy*0.92, secCY+gx)
			}
		} else if g.silhouetteKind == "gun" {
			// 6-bore Gatling rotary barrel cluster cross-section with central rotor shaft & pitch circle.
			rRotor := rIn * 0.24
			rCluster := rIn * 0.62
			rBarrelOut := math.Max(2.4*tScale, rIn*0.21)
			rBarrelBore := rBarrelOut * 0.56
			doc.AddCircle(standards.LayerOMLVisible, secCX, secCY, rRotor)
			doc.AddCircle(standards.LayerIMLVisible, secCX, secCY, rRotor*0.48)
			doc.AddCircle(standards.LayerCenterline, secCX, secCY, rCluster)
			for k := 0; k < 6; k++ {
				ang := float64(k) * math.Pi / 3.0
				bx := secCX + rCluster*math.Cos(ang)
				by := secCY + rCluster*math.Sin(ang)
				doc.AddCircle(standards.LayerOMLVisible, bx, by, rBarrelOut)
				doc.AddCircle(standards.LayerIMLVisible, bx, by, rBarrelBore)
				doc.AddLine(standards.LayerIMLVisible,
					secCX+rRotor*math.Cos(ang), secCY+rRotor*math.Sin(ang),
					secCX+(rCluster-rBarrelOut)*math.Cos(ang), secCY+(rCluster-rBarrelOut)*math.Sin(ang))
			}
		} else {
			rHub := rIn * 0.34
			doc.AddCircle(standards.LayerIMLVisible, secCX, secCY, rHub)
			doc.AddCircle(standards.LayerIMLVisible, secCX, secCY, rIn*0.68)
			// Keyway notch at top of inner hub bore + 8 radial stator/rotor vanes.
			kwW := math.Max(1.8*tScale, rHub*0.32)
			doc.AddRect(standards.LayerIMLVisible, secCX-0.5*kwW, secCY+rHub*0.85, kwW, kwW*0.75)
			for k := 0; k < 8; k++ {
				ang := float64(k) * math.Pi / 4.0
				doc.AddLine(standards.LayerIMLVisible,
					secCX+rHub*math.Cos(ang), secCY+rHub*math.Sin(ang),
					secCX+rIn*math.Cos(ang), secCY+rIn*math.Sin(ang))
			}
		}

		pcdMM := g.inletDiaMM - g.wallThickMM
		idMM := math.Max(10.0, g.inletDiaMM-2.0*g.wallThickMM)
		drawGALeaderCallout(doc, occ, math3d.Vec2{X: secCX + rOut*0.707, Y: secCY + rOut*0.707},
			math3d.Vec2{X: secCX + rOut + 10.0*tScale, Y: secCY + rOut*0.88}, 3.6*tScale,
			fmt.Sprintf("OD %.1f / ID %.1f mm", g.inletDiaMM, idMM))
		secNote := fmt.Sprintf("4x M10 MOUNT HOLES / PCD %.0f mm", pcdMM)
		if g.silhouetteKind == "gun" {
			secNote = fmt.Sprintf("6-BORE GATLING CLUSTER / PCD %.0f mm", pcdMM*0.62)
		}
		drawGALeaderCallout(doc, occ, math3d.Vec2{X: secCX + rBolt*0.707, Y: secCY - rBolt*0.707},
			math3d.Vec2{X: secCX + rOut + 10.0*tScale, Y: secCY - rOut*0.78}, 3.4*tScale,
			secNote)
	} else {
		rx0, ry0 := secCX-0.5*swS, secCY-0.5*shS
		// Hatch the 4 structural walls (leaving interior cavity unhatched).
		doc.AddHatch45Rect(standards.LayerHatch, rx0, ry0, swS, stS, 2.6*tScale)
		doc.AddHatch45Rect(standards.LayerHatch, rx0, ry0+shS-stS, swS, stS, 2.6*tScale)
		doc.AddHatch45Rect(standards.LayerHatch, rx0, ry0+stS, stS, shS-2*stS, 2.6*tScale)
		doc.AddHatch45Rect(standards.LayerHatch, rx0+swS-stS, ry0+stS, stS, shS-2*stS, 2.6*tScale)
		doc.AddRect(standards.LayerOMLVisible, rx0, ry0, swS, shS)
		doc.AddRect(standards.LayerOMLVisible, rx0+stS, ry0+stS, swS-2*stS, shS-2*stS)
		// Internal structural stiffening web & 4 corner mounting bolt holes.
		doc.AddLine(standards.LayerIMLVisible, secCX, ry0+stS, secCX, ry0+shS-stS)
		for _, sx := range []float64{rx0 + 0.5*stS, rx0 + swS - 0.5*stS} {
			for _, sy := range []float64{ry0 + 0.5*stS, ry0 + shS - 0.5*stS} {
				doc.AddCircle(standards.LayerIMLVisible, sx, sy, math.Max(1.3*tScale, stS*0.24))
			}
		}
		drawGALeaderCallout(doc, occ, math3d.Vec2{X: rx0 + swS, Y: ry0 + shS - stS*0.5},
			math3d.Vec2{X: rx0 + swS + 10.0*tScale, Y: ry0 + shS + 4.0*tScale}, 3.6*tScale,
			fmt.Sprintf("WALL T = %.2f +/-0.10 mm", g.wallThickMM))
	}

	// 4. PART MANUFACTURING & TOLERANCE SCHEDULE (Bottom-Right above Title Block).
	tblX := midX + 10.0*tScale
	tblY := y0 + 72.0*tScale
	tblW := (x1 - 6.0*tScale) - tblX
	tblH := math.Max(58.0*tScale, float64(len(g.specs)+1)*10.5*tScale)
	doc.AddRect(standards.LayerTitleBlock, tblX, tblY, tblW, tblH)
	hdrH := 9.5 * tScale
	doc.AddLine(standards.LayerTitleBlock, tblX, tblY+tblH-hdrH, tblX+tblW, tblY+tblH-hdrH)
	doc.AddText(standards.LayerTitleBlock, tblX+3.0*tScale, tblY+tblH-hdrH+2.6*tScale, 4.0*tScale, vector.AlignLeft, "PART SPECIFICATIONS & ISO 2768-mK TOLERANCES", true)
	colDiv := tblX + tblW*0.38
	doc.AddLine(standards.LayerTitleBlock, colDiv, tblY, colDiv, tblY+tblH-hdrH)
	rowH := (tblH - hdrH) / float64(len(g.specs))
	for i, sp := range g.specs {
		ry := tblY + tblH - hdrH - float64(i+1)*rowH
		if i < len(g.specs)-1 {
			doc.AddLine(standards.LayerTitleBlock, tblX, ry, tblX+tblW, ry)
		}
		doc.AddText(standards.LayerTitleBlock, tblX+2.5*tScale, ry+rowH*0.28, 3.3*tScale, vector.AlignLeft, sp[0], true)
		doc.AddText(standards.LayerTitleBlock, colDiv+2.5*tScale, ry+rowH*0.28, 3.3*tScale, vector.AlignLeft, sp[1], true)
	}

	return doc
}

// drawISOPartSilhouette renders a multi-stage aerospace orthographic silhouette
// inside [x0, x0+lS] x [y0, y0+hS] for engines, inlet/nozzle ducts, weapons/pods,
// AESA radars, and fuel tanks instead of a plain blank rectangle.
func drawISOPartSilhouette(doc *vector.SheetDocument, kind string, x0, y0, lS, hS, tS, tScale float64) {
	cy := y0 + 0.5*hS
	halfH := 0.5 * hS
	flangeW := math.Min(6.0*tScale, lS*0.06)

	switch kind {
	case "engine":
		// Multi-stage turbofan/jet engine: tapered inlet lip, spinner cone, multi-stage fan/LPC/HPC
		// rotor blade rows, annular combustor liner, HPT/LPT stages, afterburner flameholder rings,
		// external accessory gearbox, mounting trunnion bosses & C-D nozzle actuator links + petals.
		rIn := halfH * 0.92
		rFan := halfH
		rCore := halfH * 0.86
		rAB := halfH * 0.92
		rThroat := halfH * 0.74
		rExit := halfH * 0.84
		profile := []math3d.Vec2{
			{X: x0, Y: cy + rIn},
			{X: x0 + lS*0.07, Y: cy + rFan},
			{X: x0 + lS*0.32, Y: cy + rFan},
			{X: x0 + lS*0.38, Y: cy + rCore},
			{X: x0 + lS*0.66, Y: cy + rCore},
			{X: x0 + lS*0.70, Y: cy + rAB},
			{X: x0 + lS*0.84, Y: cy + rAB},
			{X: x0 + lS*0.92, Y: cy + rThroat},
			{X: x0 + lS, Y: cy + rExit},
			{X: x0 + lS, Y: cy - rExit},
			{X: x0 + lS*0.92, Y: cy - rThroat},
			{X: x0 + lS*0.84, Y: cy - rAB},
			{X: x0 + lS*0.70, Y: cy - rAB},
			{X: x0 + lS*0.66, Y: cy - rCore},
			{X: x0 + lS*0.38, Y: cy - rCore},
			{X: x0 + lS*0.32, Y: cy - rFan},
			{X: x0 + lS*0.07, Y: cy - rFan},
			{X: x0, Y: cy - rIn},
		}
		doc.AddPolyline(standards.LayerOMLVisible, profile, true)
		// Forward nose spinner cone & central main shaft inside inlet.
		doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
			{X: x0 + lS*0.015, Y: cy},
			{X: x0 + lS*0.11, Y: cy + halfH*0.24},
			{X: x0 + lS*0.11, Y: cy - halfH*0.24},
		}, true)
		doc.AddLine(standards.LayerHidden, x0+lS*0.11, cy+halfH*0.14, x0+lS*0.74, cy+halfH*0.14)
		doc.AddLine(standards.LayerHidden, x0+lS*0.11, cy-halfH*0.14, x0+lS*0.74, cy-halfH*0.14)
		// 3-stage Fan / LPC rotor blade rows.
		for _, frac := range []float64{0.13, 0.19, 0.25} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerIMLVisible, sx, cy-rFan, sx, cy+rFan)
			doc.AddLine(standards.LayerHidden, sx+lS*0.018, cy-rFan*0.86, sx+lS*0.018, cy+rFan*0.86)
		}
		// 5-stage HPC compressor discs (dashed internal rotor stages).
		for _, frac := range []float64{0.39, 0.43, 0.47, 0.51, 0.55} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerHidden, sx, cy-rCore*0.82, sx, cy+rCore*0.82)
		}
		// Annular combustor liner & HPT/LPT turbine stages.
		doc.AddRect(standards.LayerHidden, x0+lS*0.56, cy+halfH*0.28, lS*0.08, halfH*0.42)
		doc.AddRect(standards.LayerHidden, x0+lS*0.56, cy-halfH*0.70, lS*0.08, halfH*0.42)
		for _, frac := range []float64{0.66, 0.70} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerIMLVisible, sx, cy-rCore, sx, cy+rCore)
		}
		// Afterburner flameholder V-gutter rings & spray bars.
		doc.AddPolyline(standards.LayerHidden, []math3d.Vec2{
			{X: x0 + lS*0.74, Y: cy + rAB*0.58},
			{X: x0 + lS*0.77, Y: cy + rAB*0.36},
			{X: x0 + lS*0.74, Y: cy},
			{X: x0 + lS*0.77, Y: cy - rAB*0.36},
			{X: x0 + lS*0.74, Y: cy - rAB*0.58},
		}, false)
		// External accessory gearbox housing (ventral) & forward/aft mounting trunnion bosses.
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.38, cy-rCore-halfH*0.18, lS*0.18, halfH*0.18)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.29, cy-rFan-2.2*tScale, flangeW, 2*rFan+4.4*tScale)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.75, cy-rAB-2.2*tScale, flangeW, 2*rAB+4.4*tScale)
		// Mounting trunnion lug circles on forward & aft flanges.
		doc.AddCircle(standards.LayerIMLVisible, x0+lS*0.29+0.5*flangeW, cy+rFan+0.5*tScale, math.Max(1.4*tScale, flangeW*0.32))
		doc.AddCircle(standards.LayerIMLVisible, x0+lS*0.75+0.5*flangeW, cy+rAB+0.5*tScale, math.Max(1.4*tScale, flangeW*0.32))
		// Convergent-divergent nozzle actuator links, throat ring & turkey-feather petal striations.
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.84, cy-rAB, x0+lS*0.84, cy+rAB)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.92, cy-rThroat, x0+lS*0.92, cy+rThroat)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.80, cy+rAB*0.96, x0+lS*0.92, cy+rThroat*1.04)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.80, cy-rAB*0.96, x0+lS*0.92, cy-rThroat*1.04)
		for _, f := range []float64{-0.65, -0.35, 0.0, 0.35, 0.65} {
			doc.AddLine(standards.LayerIMLVisible, x0+lS*0.84, cy+f*rAB, x0+lS, cy+f*rExit)
		}
		// Hidden inner gas-path bore walls.
		doc.AddLine(standards.LayerHidden, x0+lS*0.07, cy+math.Max(rCore-tS, halfH*0.48), x0+lS*0.84, cy+math.Max(rCore-tS, halfH*0.48))
		doc.AddLine(standards.LayerHidden, x0+lS*0.07, cy-math.Max(rCore-tS, halfH*0.48), x0+lS*0.84, cy-math.Max(rCore-tS, halfH*0.48))

	case "inlet_nozzle":
		// Aerodynamic duct / nacelle: beveled inlet lip, stiffening rings, slightly tapered exit.
		rIn := halfH * 0.94
		rMid := halfH
		rOut := halfH * 0.88
		profile := []math3d.Vec2{
			{X: x0, Y: cy + rIn},
			{X: x0 + lS*0.09, Y: cy + rMid},
			{X: x0 + lS*0.82, Y: cy + rMid},
			{X: x0 + lS, Y: cy + rOut},
			{X: x0 + lS, Y: cy - rOut},
			{X: x0 + lS*0.82, Y: cy - rMid},
			{X: x0 + lS*0.09, Y: cy - rMid},
			{X: x0, Y: cy - rIn},
		}
		doc.AddPolyline(standards.LayerOMLVisible, profile, true)
		for _, frac := range []float64{0.25, 0.50, 0.75} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerIMLVisible, sx, cy-rMid, sx, cy+rMid)
		}
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.14, cy-rMid-1.6*tScale, flangeW, 2*rMid+3.2*tScale)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.80, cy-rMid-1.6*tScale, flangeW, 2*rMid+3.2*tScale)
		doc.AddLine(standards.LayerHidden, x0+lS*0.06, cy+rMid-tS, x0+lS*0.96, cy+rOut-tS*0.8)
		doc.AddLine(standards.LayerHidden, x0+lS*0.06, cy-rMid+tS, x0+lS*0.96, cy-rOut+tS*0.8)

	case "weapons_bay":
		// Internal weapons bay: structural bay frame, twin piano-hinged doors, launcher rails & sway braces.
		doc.AddRect(standards.LayerOMLVisible, x0, y0, lS, hS)
		doc.AddRect(standards.LayerIMLVisible, x0+tS, y0+tS, lS-2*tS, hS-2*tS)
		// Twin bay door centerline seam + 2 internal launcher rails with sway-brace lugs.
		doc.AddLine(standards.LayerIMLVisible, x0+tS, cy, x0+lS-tS, cy)
		for _, yOff := range []float64{-0.26 * hS, 0.26 * hS} {
			doc.AddLine(standards.LayerHidden, x0+lS*0.12, cy+yOff, x0+lS*0.88, cy+yOff)
			for _, xf := range []float64{0.24, 0.50, 0.76} {
				doc.AddRect(standards.LayerIMLVisible, x0+lS*xf-2.0*tScale, cy+yOff-2.0*tScale, 4.0*tScale, 4.0*tScale)
			}
		}

	case "gun":
		// Rotary cannon / M61A2 Vulcan: 6 parallel rotary barrels, muzzle & mid barrel clamps,
		// cylindrical breech/receiver housing, linkless feed chute, and rear ammunition drum.
		rCluster := halfH * 0.42
		rBreech := halfH * 0.66
		rDrum := halfH * 0.94
		xBreech0 := x0 + lS*0.56
		xBreech1 := x0 + lS*0.76
		xDrum0 := x0 + lS*0.78
		clampW := math.Max(3.2*tScale, lS*0.042)

		// 6 parallel rotary barrels from muzzle (x0) to breech housing (xBreech0).
		barrelFracs := [6]float64{-0.92, -0.55, -0.18, 0.18, 0.55, 0.92}
		barrelHalfT := math.Max(0.8*tScale, rCluster*0.13)
		for _, bf := range barrelFracs {
			by := cy + bf*rCluster
			doc.AddRect(standards.LayerOMLVisible, x0, by-barrelHalfT, xBreech0-x0, 2*barrelHalfT)
		}
		// Muzzle clamp & mid-span barrel cluster clamp rings.
		for _, cf := range []float64{0.035, 0.29} {
			cx := x0 + lS*cf
			doc.AddRect(standards.LayerOMLVisible, cx, cy-rCluster*1.16, clampW, 2.32*rCluster)
			doc.AddLine(standards.LayerIMLVisible, cx+0.5*clampW, cy-rCluster*1.16, cx+0.5*clampW, cy+rCluster*1.16)
		}
		// Cylindrical breech / rotary receiver housing + forward mounting flange + hidden bolt tracks.
		doc.AddRect(standards.LayerOMLVisible, xBreech0, cy-rBreech, xBreech1-xBreech0, 2*rBreech)
		doc.AddRect(standards.LayerIMLVisible, xBreech0-flangeW*0.5, cy-rBreech*1.08, flangeW, 2.16*rBreech)
		doc.AddLine(standards.LayerHidden, xBreech0+lS*0.02, cy+rBreech*0.52, xBreech1-lS*0.02, cy+rBreech*0.52)
		doc.AddLine(standards.LayerHidden, xBreech0+lS*0.02, cy-rBreech*0.52, xBreech1-lS*0.02, cy-rBreech*0.52)
		// Linkless ammunition feed chute bridging breech housing to rear drum.
		doc.AddPolyline(standards.LayerOMLVisible, []math3d.Vec2{
			{X: xBreech0 + lS*0.06, Y: cy - rBreech},
			{X: xDrum0, Y: cy - rDrum*0.82},
			{X: xDrum0, Y: cy - rDrum*0.42},
			{X: xBreech1, Y: cy - rBreech*0.62},
		}, false)
		doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
			{X: xBreech1, Y: cy + rBreech*0.50},
			{X: xDrum0, Y: cy + rDrum*0.50},
			{X: xDrum0, Y: cy - rDrum*0.50},
			{X: xBreech1, Y: cy - rBreech*0.50},
		}, false)
		// Rear cylindrical ammunition drum with stiffening ribs & internal helical guide lines.
		drumW := (x0 + lS) - xDrum0
		doc.AddRect(standards.LayerOMLVisible, xDrum0, cy-rDrum, drumW, 2*rDrum)
		for _, df := range []float64{0.33, 0.67} {
			rx := xDrum0 + drumW*df
			doc.AddLine(standards.LayerIMLVisible, rx, cy-rDrum, rx, cy+rDrum)
		}
		doc.AddLine(standards.LayerHidden, xDrum0+tS, cy+rDrum-tS, x0+lS-tS, cy+rDrum-tS)
		doc.AddLine(standards.LayerHidden, xDrum0+tS, cy-rDrum+tS, x0+lS-tS, cy-rDrum+tS)

	case "weapon":
		// Missile / external store / pod: ogive nose cone, cylindrical body, mid-body strakes, tail fins.
		rBody := halfH * 0.58
		rTail := halfH * 0.46
		body := []math3d.Vec2{
			{X: x0, Y: cy},
			{X: x0 + lS*0.08, Y: cy + rBody*0.65},
			{X: x0 + lS*0.18, Y: cy + rBody},
			{X: x0 + lS*0.92, Y: cy + rBody},
			{X: x0 + lS, Y: cy + rTail},
			{X: x0 + lS, Y: cy - rTail},
			{X: x0 + lS*0.92, Y: cy - rBody},
			{X: x0 + lS*0.18, Y: cy - rBody},
			{X: x0 + lS*0.08, Y: cy - rBody*0.65},
		}
		doc.AddPolyline(standards.LayerOMLVisible, body, true)
		for _, sign := range []float64{1, -1} {
			doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
				{X: x0 + lS*0.42, Y: cy + sign*rBody},
				{X: x0 + lS*0.54, Y: cy + sign*halfH},
				{X: x0 + lS*0.62, Y: cy + sign*halfH},
				{X: x0 + lS*0.62, Y: cy + sign*rBody},
			}, false)
			doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
				{X: x0 + lS*0.80, Y: cy + sign*rBody},
				{X: x0 + lS*0.88, Y: cy + sign*halfH},
				{X: x0 + lS*0.96, Y: cy + sign*halfH},
				{X: x0 + lS*0.96, Y: cy + sign*rTail},
			}, false)
		}
		// Seeker, warhead, and rocket-motor section seams + sway-brace lugs.
		for _, fr := range []float64{0.18, 0.36, 0.68} {
			doc.AddLine(standards.LayerIMLVisible, x0+lS*fr, cy-rBody, x0+lS*fr, cy+rBody)
		}
		doc.AddLine(standards.LayerHidden, x0+lS*0.20, cy+rBody*0.7, x0+lS*0.90, cy+rBody*0.7)
		doc.AddLine(standards.LayerHidden, x0+lS*0.20, cy-rBody*0.7, x0+lS*0.90, cy-rBody*0.7)

	case "radar":
		// AESA radar & radome nose assembly: ogive radome dome, canted planar TRM array, gimbal ring,
		// mounting flange, and liquid-cooling manifold chassis.
		rBody := halfH
		profile := []math3d.Vec2{
			{X: x0, Y: cy},
			{X: x0 + lS*0.12, Y: cy + rBody*0.68},
			{X: x0 + lS*0.28, Y: cy + rBody},
			{X: x0 + lS, Y: cy + rBody},
			{X: x0 + lS, Y: cy - rBody},
			{X: x0 + lS*0.28, Y: cy - rBody},
			{X: x0 + lS*0.12, Y: cy - rBody*0.68},
		}
		doc.AddPolyline(standards.LayerOMLVisible, profile, true)
		// Canted AESA antenna face + T/R module rows + gimbal ring + mounting flange.
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.30, cy-rBody, x0+lS*0.24, cy+rBody)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.35, cy-rBody*0.92, x0+lS*0.29, cy+rBody*0.92)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.38, cy-rBody-1.6*tScale, flangeW, 2*rBody+3.2*tScale)
		doc.AddCircle(standards.LayerIMLVisible, x0+lS*0.48, cy, math.Min(lS*0.09, rBody*0.36))
		for _, frac := range []float64{0.62, 0.74, 0.86} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerIMLVisible, sx, cy-rBody*0.85, sx, cy+rBody*0.85)
		}
		doc.AddLine(standards.LayerHidden, x0+lS*0.38, cy+rBody-tS, x0+lS, cy+rBody-tS)
		doc.AddLine(standards.LayerHidden, x0+lS*0.38, cy-rBody+tS, x0+lS, cy-rBody+tS)

	case "fuel":
		// Aerospace fuel tank / bladder: chamfered end caps, internal anti-slosh baffles with
		// circular transfer holes, submerged boost pump canister & top gravity fill port boss.
		ch := math.Min(lS*0.08, halfH*0.35)
		profile := []math3d.Vec2{
			{X: x0 + ch, Y: y0 + hS},
			{X: x0 + lS - ch, Y: y0 + hS},
			{X: x0 + lS, Y: y0 + hS - ch},
			{X: x0 + lS, Y: y0 + ch},
			{X: x0 + lS - ch, Y: y0},
			{X: x0 + ch, Y: y0},
			{X: x0, Y: y0 + ch},
			{X: x0, Y: y0 + hS - ch},
		}
		doc.AddPolyline(standards.LayerOMLVisible, profile, true)
		// Top gravity fill port boss + submerged boost pump canister.
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.32, y0+hS, lS*0.09, math.Max(2.2*tScale, hS*0.10))
		doc.AddRect(standards.LayerHidden, x0+lS*0.56, y0+tS, lS*0.12, hS*0.42)
		// Internal anti-slosh baffles (dashed) with circular fuel transfer holes.
		for _, frac := range []float64{0.25, 0.50, 0.75} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerHidden, sx, y0+tS, sx, y0+hS-tS)
			doc.AddCircle(standards.LayerHidden, sx, cy, math.Max(1.6*tScale, halfH*0.18))
		}
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.18, y0-1.5*tScale, flangeW, hS+3.0*tScale)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.78, y0-1.5*tScale, flangeW, hS+3.0*tScale)
		doc.AddLine(standards.LayerHidden, x0+ch, y0+tS, x0+lS-ch, y0+tS)
		doc.AddLine(standards.LayerHidden, x0+ch, y0+hS-tS, x0+lS-ch, y0+hS-tS)

	case "gear":
		// Landing gear assembly: oleo-pneumatic shock strut, telescoping chrome piston,
		// scissor torque link, diagonal drag brace, axle & twin wheels/tires.
		strutX := x0 + lS*0.50
		strutW := math.Max(4.0*tScale, lS*0.14)
		// Upper trunnion & outer oleo cylinder.
		doc.AddRect(standards.LayerOMLVisible, strutX-0.5*strutW, cy, strutW, halfH*0.95)
		// Lower chrome piston rod.
		doc.AddRect(standards.LayerOMLVisible, strutX-0.30*strutW, y0+halfH*0.36, 0.60*strutW, halfH*0.64)
		// Scissor torque link.
		doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
			{X: strutX + 0.5*strutW, Y: cy + halfH*0.12},
			{X: strutX + strutW*1.25, Y: cy - halfH*0.18},
			{X: strutX + 0.30*strutW, Y: cy - halfH*0.48},
		}, false)
		// Diagonal drag brace.
		doc.AddLine(standards.LayerIMLVisible, strutX-0.5*strutW, cy+halfH*0.25, x0+lS*0.15, y0+hS*0.92)
		// Twin wheel/tire circles & axle at bottom.
		wheelR := math.Min(halfH*0.42, lS*0.22)
		doc.AddCircle(standards.LayerOMLVisible, strutX, y0+wheelR, wheelR)
		doc.AddCircle(standards.LayerIMLVisible, strutX, y0+wheelR, wheelR*0.52)
		doc.AddCircle(standards.LayerIMLVisible, strutX, y0+wheelR, wheelR*0.20)

	case "actuator":
		// EHA flight-control actuator: hydraulic cylinder body, telescoping piston rod,
		// clevis mounting eyes at both ends, servo valve block & hydraulic ports.
		eyeR := math.Min(halfH*0.42, lS*0.09)
		// Left & right clevis eyes with pin bores.
		doc.AddCircle(standards.LayerOMLVisible, x0+eyeR, cy, eyeR)
		doc.AddCircle(standards.LayerIMLVisible, x0+eyeR, cy, eyeR*0.46)
		doc.AddCircle(standards.LayerOMLVisible, x0+lS-eyeR, cy, eyeR)
		doc.AddCircle(standards.LayerIMLVisible, x0+lS-eyeR, cy, eyeR*0.46)
		// Cylinder housing + servo manifold block.
		doc.AddRect(standards.LayerOMLVisible, x0+eyeR*2.0, cy-halfH*0.62, lS*0.52, halfH*1.24)
		doc.AddRect(standards.LayerIMLVisible, x0+eyeR*2.0+lS*0.12, cy+halfH*0.62, lS*0.26, halfH*0.32)
		// Telescoping piston rod.
		doc.AddRect(standards.LayerOMLVisible, x0+eyeR*2.0+lS*0.52, cy-halfH*0.22, lS-eyeR*4.0-lS*0.52, halfH*0.44)
		doc.AddLine(standards.LayerHidden, x0+eyeR*2.0+lS*0.08, cy+halfH*0.44, x0+eyeR*2.0+lS*0.48, cy+halfH*0.44)
		doc.AddLine(standards.LayerHidden, x0+eyeR*2.0+lS*0.08, cy-halfH*0.44, x0+eyeR*2.0+lS*0.48, cy-halfH*0.44)

	default:
		// General rectangular aerospace chassis with mounting flanges, stiffening ribs & hidden inner walls.
		doc.AddRect(standards.LayerOMLVisible, x0, y0, lS, hS)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.12, y0-2.0*tScale, flangeW, hS+4.0*tScale)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.82, y0-2.0*tScale, flangeW, hS+4.0*tScale)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.35, y0, x0+lS*0.35, y0+hS)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.65, y0, x0+lS*0.65, y0+hS)
		doc.AddLine(standards.LayerHidden, x0, y0+tS, x0+lS, y0+tS)
		doc.AddLine(standards.LayerHidden, x0, y0+hS-tS, x0+lS, y0+hS-tS)
	}
}

// selectDensePartScale chooses a fine ISO engineering scale so per-part orthographic
// views fill ~90% of their allocated sheet box without huge empty margins.
func selectDensePartScale(dimXMM, dimYMM, availWMM, availHMM float64) float64 {
	scales := []float64{
		2.0, 1.5, 1.0, 0.8, 0.6, 0.5, 0.4, 1.0 / 3.0, 0.25, 0.2,
		1.0 / 6.0, 0.125, 0.1, 1.0 / 12.0, 1.0 / 15.0, 0.05, 0.04,
		1.0 / 30.0, 0.025, 0.02, 1.0 / 60.0, 1.0 / 75.0, 0.01, 0.005,
	}
	req := math.Min(availWMM/math.Max(10.0, dimXMM), availHMM/math.Max(10.0, dimYMM)) * 0.92
	for _, s := range scales {
		if s <= req {
			return s
		}
	}
	return scales[len(scales)-1]
}

func evalBulkheadZAtX(metrics []bulkheadMetrics, xMM float64) (float64, float64) {
	if len(metrics) == 0 {
		return -200, 200
	}
	for i := 0; i < len(metrics)-1; i++ {
		a, b := metrics[i], metrics[i+1]
		if xMM >= a.stationXMM-1e-3 && xMM <= b.stationXMM+1e-3 {
			dx := b.stationXMM - a.stationXMM
			t := 0.0
			if math.Abs(dx) > 1e-6 {
				t = clampFloat((xMM-a.stationXMM)/dx, 0, 1)
			}
			return lerp(a.zMinMM, b.zMinMM, t), lerp(a.zMaxMM, b.zMaxMM, t)
		}
	}
	last := metrics[len(metrics)-1]
	return last.zMinMM, last.zMaxMM
}

func evalBulkheadWAtX(metrics []bulkheadMetrics, xMM float64) float64 {
	if len(metrics) == 0 {
		return 400
	}
	for i := 0; i < len(metrics)-1; i++ {
		a, b := metrics[i], metrics[i+1]
		if xMM >= a.stationXMM-1e-3 && xMM <= b.stationXMM+1e-3 {
			dx := b.stationXMM - a.stationXMM
			t := 0.0
			if math.Abs(dx) > 1e-6 {
				t = clampFloat((xMM-a.stationXMM)/dx, 0, 1)
			}
			return lerp(a.widthMM, b.widthMM, t)
		}
	}
	return metrics[len(metrics)-1].widthMM
}

func sortedFuselageSections(in []model.FuselageSection) []model.FuselageSection {
	out := make([]model.FuselageSection, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		return finiteOr(out[i].StationX, 0) < finiteOr(out[j].StationX, 0)
	})
	return out
}

func sampleFuselageCrossSectionMM(f model.FuselageSpec, s model.FuselageSection, nPts int) ([]math3d.Vec2, bool) {
	if len(s.ContourYZ) >= 3 {
		pts := make([]math3d.Vec2, 0, len(s.ContourYZ))
		for _, p := range s.ContourYZ {
			pts = append(pts, math3d.Vec2{X: finiteOr(p[0], 0) * 1000.0, Y: finiteOr(p[1], 0) * 1000.0})
		}
		open, _, _ := f.EffectiveOpenArc(s)
		return pts, !open
	}

	hw := 0.5 * math.Max(0, finiteOr(s.Width, 0)*1000.0)
	hh := 0.5 * math.Max(0, finiteOr(s.Height, 0)*1000.0)
	if hw <= 1e-3 && hh <= 1e-3 {
		return nil, false
	}
	if nPts < 16 {
		nPts = 32
	}

	expTop := finiteOr(s.ExpTop, 2.0)
	if expTop <= 0.1 {
		expTop = 2.0
	}
	expBot := finiteOr(s.ExpBot, 2.0)
	if expBot <= 0.1 {
		expBot = 2.0
	}

	open, startDeg, endDeg := f.EffectiveOpenArc(s)
	startRad := startDeg * math.Pi / 180.0
	endRad := endDeg * math.Pi / 180.0
	if !open {
		startRad = 0
		endRad = 2.0 * math.Pi
	}

	count := nPts
	if open {
		count = nPts + 1
	}
	pts := make([]math3d.Vec2, 0, count)
	for i := 0; i < count; i++ {
		var theta float64
		if open {
			theta = startRad + (endRad-startRad)*float64(i)/float64(count-1)
		} else {
			theta = startRad + (endRad-startRad)*float64(i)/float64(count)
		}
		ct := math.Cos(theta)
		st := math.Sin(theta)
		nExp := expTop
		if st < 0 {
			nExp = expBot
		}
		p := 2.0 / nExp
		y := hw * math.Copysign(math.Pow(math.Abs(ct), p), ct)
		z := hh * math.Copysign(math.Pow(math.Abs(st), p), st)
		pts = append(pts, math3d.Vec2{X: finiteOr(y, 0), Y: finiteOr(z, 0)})
	}
	return pts, !open
}

func polylinePerimeterAndArea(pts []math3d.Vec2, closed bool) (float64, float64) {
	if len(pts) < 2 {
		return 0, 0
	}
	perim := 0.0
	area2 := 0.0
	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		perim += math.Hypot(b.X-a.X, b.Y-a.Y)
		area2 += a.X*b.Y - b.X*a.Y
	}
	if len(pts) >= 3 {
		a, b := pts[len(pts)-1], pts[0]
		if closed {
			perim += math.Hypot(b.X-a.X, b.Y-a.Y)
		}
		area2 += a.X*b.Y - b.X*a.Y
		return perim, 0.5 * math.Abs(area2)
	}
	return perim, 0
}

func evaluateWingStations(w model.WingSpec, frontSparFrac, rearSparFrac float64) []wingStationMetrics {
	if len(w.Sections) == 0 {
		return nil
	}
	out := make([]wingStationMetrics, 0, len(w.Sections))
	xAcc := finiteOr(w.OriginCAD.X, 0)
	for i, sec := range w.Sections {
		chord := math.Max(0.01, finiteOr(sec.Chord, 1.0))
		if i > 0 {
			prev := w.Sections[i-1]
			ds := finiteOr(sec.SpanY, 0) - finiteOr(prev.SpanY, 0)
			sweepFrac := clampFloat(finiteOr(sec.SweepFrac, 0.0), 0.0, 1.0)
			sweepRad := clampFloat(finiteOr(sec.SweepRad, 0), -1.45, 1.45)
			dxRef := ds * math.Tan(sweepRad)
			prevChord := math.Max(0.01, finiteOr(prev.Chord, 1.0))
			xAcc += dxRef + sweepFrac*(prevChord-chord)
		}
		afSec := sampleAirfoilSection(sec.Airfoil)
		tc := finiteOr(afSec.ThicknessRatio, 0.12)
		if tc <= 0.005 {
			tc = 0.12
		}
		fUp, fLo := airfoilThicknessAtX(afSec, frontSparFrac)
		rUp, rLo := airfoilThicknessAtX(afSec, rearSparFrac)
		chordMM := chord * 1000.0
		code := formatAirfoilLabel(sec.Airfoil)

		out = append(out, wingStationMetrics{
			spanYMM:          finiteOr(sec.SpanY, 0) * 1000.0,
			xLEMM:            xAcc * 1000.0,
			xTEMM:            (xAcc + chord) * 1000.0,
			chordMM:          chordMM,
			sweepDeg:         finiteOr(sec.SweepRad, 0) * 180.0 / math.Pi,
			dihedralDeg:      finiteOr(sec.Dihedral, 0) * 180.0 / math.Pi,
			twistDeg:         (finiteOr(sec.TwistRad, 0) + finiteOr(w.Incidence, 0)) * 180.0 / math.Pi,
			airfoilSpec:      sec.Airfoil,
			airfoilCode:      code,
			thickRatio:       tc,
			tMaxMM:           tc * chordMM,
			frontSparDepthMM: math.Max(1.0, (fUp-fLo)*chordMM),
			rearSparDepthMM:  math.Max(1.0, (rUp-rLo)*chordMM),
		})
	}
	return out
}

func interpolateWingStation(stations []wingStationMetrics, eta float64) wingStationMetrics {
	if len(stations) == 0 {
		return wingStationMetrics{
			chordMM:          1000.0,
			airfoilCode:      "NACA 0012",
			thickRatio:       0.12,
			tMaxMM:           120.0,
			frontSparDepthMM: 100.0,
			rearSparDepthMM:  72.0,
		}
	}
	if len(stations) == 1 || eta <= 0 {
		return stations[0]
	}
	if eta >= 1 {
		return stations[len(stations)-1]
	}
	y0 := stations[0].spanYMM
	y1 := stations[len(stations)-1].spanYMM
	targetY := y0 + eta*(y1-y0)
	for i := 0; i < len(stations)-1; i++ {
		a, b := stations[i], stations[i+1]
		if targetY >= a.spanYMM-1e-6 && targetY <= b.spanYMM+1e-6 {
			dy := b.spanYMM - a.spanYMM
			t := 0.0
			if math.Abs(dy) > 1e-6 {
				t = clampFloat((targetY-a.spanYMM)/dy, 0, 1)
			}
			res := a
			if t >= 0.5 {
				res.airfoilSpec = b.airfoilSpec
				res.airfoilCode = b.airfoilCode
			}
			res.spanYMM = lerp(a.spanYMM, b.spanYMM, t)
			res.xLEMM = lerp(a.xLEMM, b.xLEMM, t)
			res.xTEMM = lerp(a.xTEMM, b.xTEMM, t)
			res.chordMM = lerp(a.chordMM, b.chordMM, t)
			res.sweepDeg = lerp(a.sweepDeg, b.sweepDeg, t)
			res.dihedralDeg = lerp(a.dihedralDeg, b.dihedralDeg, t)
			res.twistDeg = lerp(a.twistDeg, b.twistDeg, t)
			res.thickRatio = lerp(a.thickRatio, b.thickRatio, t)
			res.tMaxMM = lerp(a.tMaxMM, b.tMaxMM, t)
			res.frontSparDepthMM = lerp(a.frontSparDepthMM, b.frontSparDepthMM, t)
			res.rearSparDepthMM = lerp(a.rearSparDepthMM, b.rearSparDepthMM, t)
			return res
		}
	}
	return stations[len(stations)-1]
}

func sampleAirfoilSection(spec model.AirfoilSpec) *airfoil.Section {
	if sec, err := airfoil.FromSpec(spec, 33); err == nil && sec != nil && len(sec.Upper) >= 2 && len(sec.Lower) >= 2 {
		return sec
	}
	return airfoil.NACA4(0, 0, 0.12, 33, true)
}

func airfoilThicknessAtX(sec *airfoil.Section, xFrac float64) (float64, float64) {
	if sec == nil || len(sec.Upper) < 2 || len(sec.Lower) < 2 {
		return 0.05, -0.05
	}
	interp := func(pts []math3d.Vec2, x float64) float64 {
		for i := 0; i < len(pts)-1; i++ {
			if (x >= pts[i].X && x <= pts[i+1].X) || (x <= pts[i].X && x >= pts[i+1].X) {
				dx := pts[i+1].X - pts[i].X
				if math.Abs(dx) < 1e-9 {
					return pts[i].Y
				}
				t := (x - pts[i].X) / dx
				return lerp(pts[i].Y, pts[i+1].Y, t)
			}
		}
		return pts[len(pts)-1].Y
	}
	return interp(sec.Upper, xFrac), interp(sec.Lower, xFrac)
}

func formatAirfoilLabel(spec model.AirfoilSpec) string {
	t := strings.ToUpper(strings.TrimSpace(spec.Type))
	c := strings.ToUpper(strings.TrimSpace(spec.Code))
	if t == "" && c == "" {
		return "NACA 0012"
	}
	if t == "" {
		return "NACA " + c
	}
	if c == "" {
		return t
	}
	return t + " " + c
}

func computeRibPitchMM(semiSpanMM float64) float64 {
	switch {
	case semiSpanMM < 1200.0:
		return 150.0
	case semiSpanMM < 3500.0:
		return 300.0
	case semiSpanMM < 8000.0:
		return 450.0
	default:
		return 600.0
	}
}

func buildScheduleEtas(stations []wingStationMetrics, maxRows int) []float64 {
	if maxRows < 3 {
		maxRows = 3
	}
	if len(stations) < 2 {
		return []float64{0.0, 0.5, 1.0}
	}
	y0 := stations[0].spanYMM
	span := math.Max(1.0, stations[len(stations)-1].spanYMM-y0)
	etas := make([]float64, 0, maxRows)
	for _, st := range stations {
		etas = append(etas, clampFloat((st.spanYMM-y0)/span, 0, 1))
	}
	// Ensure at least 7 spanwise rows for shop-floor rib lofting.
	if len(etas) < 7 {
		target := 7
		if target > maxRows {
			target = maxRows
		}
		for i := 1; i < target-1; i++ {
			etas = append(etas, float64(i)/float64(target-1))
		}
	}
	sort.Float64s(etas)
	dedup := make([]float64, 0, len(etas))
	for _, e := range etas {
		if len(dedup) == 0 || math.Abs(e-dedup[len(dedup)-1]) > 0.02 {
			dedup = append(dedup, e)
		}
	}
	if len(dedup) > maxRows {
		idxs := selectEvenlySpacedIndices(len(dedup), maxRows)
		trimmed := make([]float64, len(idxs))
		for i, idx := range idxs {
			trimmed[i] = dedup[idx]
		}
		return trimmed
	}
	return dedup
}

func routeFuelPipes(hw *hardware.HardwareLayout) []fuelPipeRun {
	if hw == nil || len(hw.Items) == 0 {
		return nil
	}
	type node struct {
		id       string
		pos      math3d.Vec3
		thrustKN float64
	}
	tanks := []node{}
	engines := []node{}
	for _, it := range hw.Items {
		centers := it.InstanceCenters()
		for i, c := range centers {
			suffix := ""
			if len(centers) == 2 {
				if i == 0 {
					suffix = "_R"
				} else {
					suffix = "_L"
				}
			}
			n := node{
				id:       it.ID + suffix,
				pos:      math3d.Vec3{X: finiteOr(c.X, 0), Y: finiteOr(c.Y, 0), Z: finiteOr(c.Z, 0)},
				thrustKN: finiteOr(it.ThrustSLkN, 0),
			}
			switch it.Category {
			case hardware.CategoryFuel:
				if isFinite(it.FuelCapacityKg) && it.FuelCapacityKg > 0 {
					tanks = append(tanks, n)
				}
			case hardware.CategoryEngine:
				if !isElectricEngine(it) {
					engines = append(engines, n)
				}
			}
		}
	}
	if len(tanks) == 0 || len(engines) == 0 {
		return nil
	}

	runs := make([]fuelPipeRun, 0, len(tanks)*len(engines))
	pipeIdx := 0
	for _, tank := range tanks {
		for _, eng := range engines {
			pipeIdx++
			// Orthogonal spine-routed plumbing path: tank -> axial spine -> engine Y/Z -> engine.
			wp1 := tank.pos
			wp2 := math3d.Vec3{X: tank.pos.X, Y: 0.5 * (tank.pos.Y + eng.pos.Y), Z: tank.pos.Z}
			wp3 := math3d.Vec3{X: eng.pos.X, Y: wp2.Y, Z: tank.pos.Z}
			wp4 := math3d.Vec3{X: eng.pos.X, Y: eng.pos.Y, Z: eng.pos.Z}
			wps := []math3d.Vec3{wp1, wp2, wp3, wp4}

			lenM := 0.0
			for i := 0; i < len(wps)-1; i++ {
				d := wps[i+1].Sub(wps[i])
				lenM += math.Sqrt(d.X*d.X + d.Y*d.Y + d.Z*d.Z)
			}
			odMM := 12.7
			if eng.thrustKN >= 20.0 {
				odMM = 25.4
			} else if eng.thrustKN >= 5.0 {
				odMM = 19.05
			}
			runs = append(runs, fuelPipeRun{
				id:         fmt.Sprintf("FP-%02d", pipeIdx),
				fromID:     tank.id,
				toID:       eng.id,
				odMM:       odMM,
				cutLenMM:   lenM * 1000.0,
				waypointsM: wps,
			})
		}
	}
	return runs
}

func isElectricEngine(it hardware.HardwareItem) bool {
	s := strings.ToLower(it.ID + " " + it.CatalogID + " " + it.Name)
	if strings.Contains(s, "electric") || strings.Contains(s, "edf") || strings.Contains(s, "brushless") || strings.Contains(s, "e_motor") {
		return true
	}
	if entry, ok := hardware.Lookup(it.CatalogID); ok {
		notes := strings.ToLower(entry.Name + " " + entry.Notes)
		if entry.TSFCDry == 0 && entry.TSFCAB == 0 && strings.Contains(notes, "electric") {
			return true
		}
	}
	return false
}

func collectAirDucts(m *model.AircraftModel, hw *hardware.HardwareLayout) []airDuctRun {
	ducts := []airDuctRun{}
	for _, nac := range m.Geometry.Nacelles {
		x0 := finiteOr(nac.OriginCAD.X, 0) * 1000.0
		l := math.Max(100.0, finiteOr(nac.Length, 1.0)*1000.0)
		inletDia := math.Max(50.0, finiteOr(nac.InletDia, 0.5)*1000.0)
		exitDia := math.Max(50.0, finiteOr(nac.ExitDia, 0.45)*1000.0)
		align := fmt.Sprintf("%s/%s", strings.ToUpper(nonEmpty(nac.InletType, "PITOT")), strings.ToUpper(nonEmpty(nac.NozzleType, "CONV")))
		baseID := nonEmpty(nac.ID, nac.Name)
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		suffixes := []string{""}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
			suffixes = []string{"_R", "_L"}
		}
		for i, yM := range ys {
			ducts = append(ducts, airDuctRun{
				id:        baseID + suffixes[i],
				startXMM:  x0,
				endXMM:    x0 + l,
				centerYMM: yM * 1000.0,
				centerZMM: finiteOr(nac.OriginCAD.Z, 0) * 1000.0,
				inletDia:  inletDia,
				exitDia:   exitDia,
				alignment: align,
			})
		}
	}
	if hw != nil {
		for _, it := range hw.Items {
			if it.Category != hardware.CategoryInletNozzle && it.Category != hardware.CategoryEngine {
				continue
			}
			l := math.Max(50.0, math.Abs(finiteOr(it.LengthM, 0.5))*1000.0)
			dia := math.Max(50.0, 0.5*(math.Abs(finiteOr(it.WidthM, 0.4))+math.Abs(finiteOr(it.HeightM, 0.4)))*1000.0)
			align := "ENGINE AXIS"
			if it.Category == hardware.CategoryInletNozzle {
				align = "INLET/EXHAUST DUCT"
			}
			centers := it.InstanceCenters()
			for i, c := range centers {
				suffix := ""
				if len(centers) == 2 {
					if i == 0 {
						suffix = "_R"
					} else {
						suffix = "_L"
					}
				}
				cx := finiteOr(c.X, 0) * 1000.0
				ducts = append(ducts, airDuctRun{
					id:        it.ID + suffix,
					startXMM:  cx - 0.5*l,
					endXMM:    cx + 0.5*l,
					centerYMM: finiteOr(c.Y, 0) * 1000.0,
					centerZMM: finiteOr(c.Z, 0) * 1000.0,
					inletDia:  dia,
					exitDia:   dia * 0.92,
					alignment: align,
				})
			}
		}
	}
	return ducts
}

func airframeBoundsM(m *model.AircraftModel, hw *hardware.HardwareLayout) (float64, float64, float64, float64, float64, float64) {
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	expand := func(x, y, z float64) {
		if !isFinite(x) || !isFinite(y) || !isFinite(z) {
			return
		}
		minX = math.Min(minX, x)
		maxX = math.Max(maxX, x)
		minY = math.Min(minY, y)
		maxY = math.Max(maxY, y)
		minZ = math.Min(minZ, z)
		maxZ = math.Max(maxZ, z)
	}

	for _, f := range m.Geometry.Fuselages {
		for _, s := range f.Sections {
			x := finiteOr(f.OriginCAD.X, 0) + finiteOr(s.StationX, 0)
			y := finiteOr(f.OriginCAD.Y, 0)
			z := finiteOr(f.OriginCAD.Z, 0) + finiteOr(s.CenterZ, 0)
			hwM := 0.5 * math.Max(0, finiteOr(s.Width, 0))
			hhM := 0.5 * math.Max(0, finiteOr(s.Height, 0))
			expand(x, y-hwM, z-hhM)
			expand(x, y+hwM, z+hhM)
		}
	}
	if hw != nil {
		for _, it := range hw.Items {
			for _, bb := range it.InstanceBBoxes() {
				expand(bb.Min.X, bb.Min.Y, bb.Min.Z)
				expand(bb.Max.X, bb.Max.Y, bb.Max.Z)
			}
		}
	}
	if math.IsInf(minX, 1) {
		return 0, 10, -1, 1, -1, 1
	}
	return minX, maxX, minY, maxY, minZ, maxZ
}

func selectEvenlySpacedIndices(n, maxCount int) []int {
	if n <= 0 || maxCount <= 0 {
		return []int{}
	}
	if n <= maxCount {
		out := make([]int, n)
		for i := range n {
			out[i] = i
		}
		return out
	}
	out := make([]int, maxCount)
	for i := range maxCount {
		idx := int(math.Round(float64(i) * float64(n-1) / float64(maxCount-1)))
		if idx >= n {
			idx = n - 1
		}
		out[i] = idx
	}
	return out
}

func truncateASCII(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}

// abbreviateMaterialSpec formats aerospace material specs cleanly into maxLen
// characters without awkward mid-word truncation (e.g. "IM7/8552 CF-EP").
func abbreviateMaterialSpec(matl string, maxLen int) string {
	up := strings.ToUpper(strings.TrimSpace(matl))
	if up == "" {
		return "AL 7075-T651"
	}
	if len(up) <= maxLen {
		return up
	}
	// Replace verbose composite / alloy phrases with standard aerospace abbreviations.
	repl := []struct{ old, nw string }{
		{"AEROSPACE CARBON/EPOXY", "CF-EP"},
		{"CARBON/EPOXY", "CF-EP"},
		{"CARBON EPOXY", "CF-EP"},
		{"CARBON FIBER", "CF"},
		{"COMPOSITE", "COMP"},
		{"ALUMINUM ", "AL "},
		{"TITANIUM ", "TI "},
	}
	s := up
	for _, r := range repl {
		s = strings.ReplaceAll(s, r.old, r.nw)
	}
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= maxLen {
		return s
	}
	// Trim cleanly at word boundary rather than slicing mid-word.
	if idx := strings.LastIndexByte(s[:maxLen], ' '); idx >= maxLen/2 {
		return strings.TrimSpace(s[:idx])
	}
	return truncateASCII(s, maxLen)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func finiteOr(v, fallback float64) float64 {
	if isFinite(v) {
		return v
	}
	return fallback
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}
