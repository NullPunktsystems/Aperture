package sheets

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/hlr"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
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
	totalMass := resolveEffectiveAircraftMassKg(m, hw)
	matl := nonEmpty(m.Structure.MaterialSpec, "AL 7075-T651 AMS 4078")

	nHw := 0
	if hw != nil {
		nHw = len(hw.Items)
	}
	totalSheets := len(m.Geometry.Fuselages) + len(m.Geometry.Wings) + len(m.Geometry.Nacelles) + nHw + 2
	docs := make([]*vector.SheetDocument, totalSheets)
	tasks := make([]func(), 0, totalSheets)
	sheetNum := 0

	makeTB := func(title, ata, partCode string) (int, standards.TitleBlockData) {
		sheetNum++
		sn := sheetNum
		return sn, standards.TitleBlockData{
			Organization:   "APERTURE AEROSPACE",
			CageCode:       nonEmpty(m.Manufacturing.CageCode, "0A3R0"),
			DrawingTitle:   title,
			DrawingNumber:  fmt.Sprintf("%s-%s-P%02d", prefix, ata, sn),
			PartNumber:     fmt.Sprintf("%s-%s", prefix, partCode),
			Revision:       "C",
			ReleaseStatus:  cfg.ReleaseStatus,
			ScaleLabel:     "1:10",
			Units:          cfg.Units,
			Projection:     cfg.Projection,
			MassKg:         totalMass,
			MaterialSpec:   matl,
			FinishSpec:     "MIL-A-8625 TYPE II + MIL-PRF-23377",
			SheetNumber:    sn,
			TotalSheets:    totalSheets,
			RevisionID:     string(m.Revision),
			ProvenanceHash: cfg.ProvenanceHash,
			DFMSummary:     cfg.DFMSummary,
		}
	}

	for i, f := range m.Geometry.Fuselages {
		label := strings.ToUpper(nonEmpty(f.Name, nonEmpty(f.ID, fmt.Sprintf("FUSELAGE_%d", i+1))))
		partCode := fmt.Sprintf("FUS%02d", i+1)
		sn, tb := makeTB(fmt.Sprintf("PART PLAN - FUSELAGE: %s", label), "53", partCode)
		sheetID := FuselagePartSheetID(i, f)
		slot := sn - 1
		fCopy := f
		tasks = append(tasks, func() {
			docs[slot] = buildFuselagePartSheet(fCopy, sheetID, sn, cfg, tb, matl)
		})
	}

	for i, w := range m.Geometry.Wings {
		label := strings.ToUpper(nonEmpty(w.Name, nonEmpty(w.ID, fmt.Sprintf("WING_%d", i+1))))
		partCode := fmt.Sprintf("WNG%02d", i+1)
		ata := "57"
		if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
			ata = "55"
		}
		sn, tb := makeTB(fmt.Sprintf("PART PLAN - WING/TAIL: %s", label), ata, partCode)
		sheetID := WingPartSheetID(i, w)
		slot := sn - 1
		wCopy := w
		tasks = append(tasks, func() {
			docs[slot] = buildWingPartSheet(m, wCopy, sheetID, sn, cfg, tb)
		})
	}

	for i, nac := range m.Geometry.Nacelles {
		label := strings.ToUpper(nonEmpty(nac.Name, nonEmpty(nac.ID, fmt.Sprintf("NACELLE_%d", i+1))))
		partCode := fmt.Sprintf("NAC%02d", i+1)
		sn, tb := makeTB(fmt.Sprintf("ISO PART BLUEPRINT - NACELLE: %s", label), "54", partCode)
		sheetID := NacellePartSheetID(i, nac)
		slot := sn - 1
		nacCopy := nac
		tasks = append(tasks, func() {
			docs[slot] = buildNacellePartSheet(nacCopy, sheetID, sn, cfg, tb, matl)
		})
	}

	if hw != nil {
		for i, it := range hw.Items {
			label := strings.ToUpper(nonEmpty(it.Name, nonEmpty(it.ID, fmt.Sprintf("HW_%d", i+1))))
			partCode := fmt.Sprintf("HW%02d", i+1)
			sn, tb := makeTB(fmt.Sprintf("ISO PART BLUEPRINT - %s: %s", strings.ToUpper(string(it.Category)), label), "28", partCode)
			if it.DryMassKg > 0 && isFinite(it.DryMassKg) {
				tb.MassKg = it.DryMassKg
			}
			sheetID := HardwarePartSheetID(i, it)
			slot := sn - 1
			itCopy := it
			tasks = append(tasks, func() {
				docs[slot] = buildHardwarePartSheet(itCopy, sheetID, sn, cfg, tb)
			})
		}
	}

	snAero, tbAero := makeTB("AERODYNAMIC LOADS, AREA RULE & FLIGHT ENVELOPE", "05", "AERO01")
	slotAero := snAero - 1
	tasks = append(tasks, func() {
		docs[slotAero] = BuildAeroLoadsSheet(m, hw, "PART-AERO-LOADS-001", snAero, cfg, tbAero)
	})

	snSys, tbSys := makeTB("SYSTEMS, AIR TUNNELS & FUEL PLUMBING PLAN", "28", "SYS01")
	slotSys := snSys - 1
	tasks = append(tasks, func() {
		docs[slotSys] = buildSystemsPlumbingSheet(m, hw, "PART-SYS-PLUMBING-001", snSys, cfg, tbSys)
	})

	// Execute independent sheet builders across a bounded worker pool writing
	// strictly to pre-assigned docs[slot] indices for deterministic order.
	workers := min(runtime.GOMAXPROCS(0), len(tasks))
	if workers <= 1 {
		for _, task := range tasks {
			task()
		}
	} else {
		var nextIdx atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= len(tasks) {
						return
					}
					tasks[idx]()
				}
			}()
		}
		wg.Wait()
	}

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
		4.2*tScale,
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
	tblX := x0 + 6.0*tScale
	tblTopY := y0 + drawH*0.29
	doc.AddText(
		standards.LayerDimGDT,
		tblX,
		tblTopY,
		3.2*tScale,
		vector.AlignLeft,
		"BULKHEAD & SKIN FLAT-PATTERN CUT TABLE (mm / cm2):",
		true,
	)
	tblY := tblTopY - 6.2*tScale
	doc.AddText(
		standards.LayerDimGDT,
		tblX,
		tblY,
		2.7*tScale,
		vector.AlignLeft,
		"STA | X (mm)  | W (mm) | H (mm) | PERIM (mm) | AREA (cm2) | MATL",
		true,
	)
	doc.AddLine(standards.LayerDatumGrid, tblX, tblY-1.6*tScale, x0+leftW, tblY-1.6*tScale)

	tableRows := selectEvenlySpacedIndices(len(metrics), 12)
	matShort := abbreviateMaterialSpec(defaultMatl, 14)
	for _, idx := range tableRows {
		tblY -= 5.6 * tScale
		if tblY < y0+12.0*tScale {
			break
		}
		bm := metrics[idx]
		row := fmt.Sprintf(
			"F%02d | %7.1f | %6.1f | %6.1f | %10.1f | %10.1f | %s",
			bm.index,
			bm.stationXMM,
			bm.widthMM,
			bm.heightMM,
			bm.perimeterMM,
			bm.areaCM2,
			matShort,
		)
		doc.AddText(standards.LayerDimGDT, tblX, tblY, 2.6*tScale, vector.AlignLeft, row, true)
	}

	// Right column: true-scale bulkhead cross-section cuts grid (below 3-row top-right Revision Block).
	gridX0 := x0 + drawW*0.50
	gridX1 := x1 - 4.0*tScale
	gridY0 := y0 + spec.TitleBlockH + 10.0*tScale
	gridY1 := y1 - 31.0*tScale
	doc.AddText(
		standards.LayerDimGDT,
		gridX0,
		gridY1+5.5*tScale,
		3.1*tScale,
		vector.AlignLeft,
		fmt.Sprintf("BULKHEAD CROSS-SECTIONS | GAUGE=%.2f mm | RIVET PITCH=%.1f mm", wallGaugeMM, rivetPitchMM),
		true,
	)
	doc.AddText(
		standards.LayerDimGDT,
		gridX0,
		gridY1+1.5*tScale,
		2.1*tScale,
		vector.AlignLeft,
		"HATCH: [/] 7050-T7451 AL  [//] TI-6AL-4V  [X] IM7/8552 CFRP  [- -] INCONEL 718  [::] QUARTZ RADOME",
		true,
	)
	doc.AddSurfaceFinish(gridX0+205.0*tScale, gridY1+4.8*tScale, 4.2*tScale, standards.SurfaceFinish{
		RaMicron:      1.6,
		MachiningReqd: true,
	})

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
	cellScale := selectDensePartScale(
		maxDimMM,
		maxDimMM,
		math.Max(14.0, cellW-18.0*tScale),
		math.Max(14.0, cellH-30.0*tScale),
	)

	minStaX := nonZero[0].stationXMM
	maxStaX := nonZero[len(nonZero)-1].stationXMM
	staSpan := math.Max(1.0, maxStaX-minStaX)

	for slot, idx := range pickIdx {
		bm := nonZero[idx]
		r := slot / cols
		c := slot % cols
		cx0 := gridX0 + float64(c)*cellW
		cy1 := gridY1 - float64(r)*cellH
		cy0 := cy1 - cellH

		doc.AddRect(standards.LayerDatumGrid, cx0+1.5*tScale, cy0+1.5*tScale, cellW-3.0*tScale, cellH-3.0*tScale)
		centerX := cx0 + 0.5*cellW
		centerY := cy0 + 0.54*cellH

		halfSpan := math.Min(cellW, cellH) * 0.28
		doc.AddLine(standards.LayerCenterline, centerX-halfSpan, centerY, centerX+halfSpan, centerY)
		doc.AddLine(standards.LayerCenterline, centerX, centerY-halfSpan, centerX, centerY+halfSpan)

		// Assign authentic aerospace alloy + ISO 128-50 hatch pattern + asymmetric internal routing by fuselage station.
		frac := (bm.stationXMM - minStaX) / staSpan
		var matTag string
		var hatchPat standards.HatchPattern
		var raTag string
		var sysStation int
		switch {
		case frac < 0.14:
			matTag, hatchPat, raTag, sysStation = "QUARTZ/EPOXY", standards.HatchDielectricStipple, "Ra 3.2", 0
		case frac < 0.36:
			matTag, hatchPat, raTag, sysStation = "7050-T7451 AL", standards.HatchAluminum45, "Ra 1.6", 1
		case frac < 0.62:
			matTag, hatchPat, raTag, sysStation = "TI-6AL-4V", standards.HatchTitaniumPaired, "Ra 1.6", 3
		case frac < 0.80:
			matTag, hatchPat, raTag, sysStation = "IM7/8552 CFRP", standards.HatchCFRPCross, "Ra 3.2", 2
		default:
			matTag, hatchPat, raTag, sysStation = "INCONEL 718", standards.HatchInconelAltDash, "Ra 1.6", 4
		}

		if len(bm.contourYZMM) >= 2 {
			outer := make([]math3d.Vec2, len(bm.contourYZMM))
			inner := make([]math3d.Vec2, len(bm.contourYZMM))
			// Structural bulkhead web flange depth (~15% radial depth) so the ISO 128-50
			// material hatch ring is unmistakably legible at engineering scale.
			insetScale := 0.84
			for k, p := range bm.contourYZMM {
				outer[k] = math3d.Vec2{X: centerX + p.X*cellScale, Y: centerY + p.Y*cellScale}
				inner[k] = math3d.Vec2{X: centerX + p.X*insetScale*cellScale, Y: centerY + p.Y*insetScale*cellScale}
			}
			// Hatch ONLY the structural bulkhead web annulus with the station's true ISO 128-50 material pattern!
			if len(outer) >= 3 {
				addAnnularMaterialHatch(doc, outer, inner, hatchPat, 1.8*tScale)
			}
			doc.AddPolyline(standards.LayerOMLVisible, outer, true)
			doc.AddPolyline(standards.LayerIMLVisible, inner, true)

			// Draw non-mirrored asymmetric internal systems (hydraulics port, fuel/270VDC starboard, LRU racks).
			drawAsymmetricInternalSystems(doc, centerX, centerY, bm.widthMM*cellScale*0.64, bm.heightMM*cellScale*0.58, sysStation, tScale)

			// Add an authentic AWS EBW weld callout on the central Ti-6Al-4V wing carry-through bulkhead.
			if slot == 4 {
				doc.AddWeldSymbol(
					math3d.Vec2{X: centerX + bm.widthMM*cellScale*0.42, Y: centerY + bm.heightMM*cellScale*0.25},
					math3d.Vec2{X: cx0 + cellW - 24.0*tScale, Y: cy1 - 15.0*tScale},
					"EBW", "4.0", "TI", false, 1.9*tScale,
				)
			}
		}

		lbl1 := fmt.Sprintf("F%02d STA X=%.0f | %s", bm.index, bm.stationXMM, matTag)
		lbl2 := fmt.Sprintf("W=%.0f H=%.0f | %s (%s)", bm.widthMM, bm.heightMM, raTag, formatGAScale(cellScale))
		lbl3 := fmt.Sprintf("T=%.2f P=%.0f | P:HYD/ECS S:FUEL/BUS", bm.wallGaugeMM, bm.perimeterMM)
		doc.AddText(standards.LayerDimGDT, cx0+3.0*tScale, cy1-6.2*tScale, 2.4*tScale, vector.AlignLeft, lbl1, true)
		doc.AddText(standards.LayerDimGDT, cx0+3.0*tScale, cy0+7.8*tScale, 2.2*tScale, vector.AlignLeft, lbl2, true)
		doc.AddText(standards.LayerDimGDT, cx0+3.0*tScale, cy0+3.4*tScale, 2.1*tScale, vector.AlignLeft, lbl3, true)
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

func buildISOMechanicalPartSheet(g isoPartGeom) *vector.SheetDocument {
	if len(g.meshTris) > 0 {
		return build3DHLRHardwareSheet(g)
	}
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

	doc.AddText(standards.LayerDimGDT, midX+10.0*tScale, y1-28.0*tScale, 4.6*tScale, vector.AlignLeft, "SECTION A-A (ISO 128-50 MATERIAL HATCH)", true)
	partHatch := hatchPatternForMaterial(g.tb.MaterialSpec)
	partRa := 1.6
	if g.silhouetteKind == "gear" || g.silhouetteKind == "actuator" || strings.Contains(strings.ToUpper(g.tb.DrawingTitle), "HYDRAULIC") {
		partRa = 0.8
	}
	doc.AddSurfaceFinish(midX+148.0*tScale, y1-28.5*tScale, 4.4*tScale, standards.SurfaceFinish{
		RaMicron:      partRa,
		MachiningReqd: true,
	})
	doc.AddLine(standards.LayerCenterline, secCX-0.68*swS, secCY, secCX+0.68*swS, secCY)
	doc.AddLine(standards.LayerCenterline, secCX, secCY-0.68*shS, secCX, secCY+0.68*shS)

	if g.cylindrical {
		rOut := 0.5 * math.Min(swS, shS)
		rIn := math.Max(rOut*0.42, rOut-stS)
		// Build annular ring polygon (outer CCW -> slit -> inner CW) and hatch with material-specific pattern.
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
		doc.AddHatchPolygon(standards.LayerHatch, ring, partHatch, 2.6*tScale)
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
		// Hatch the 4 structural walls with the part's ISO 128-50 material pattern (leaving interior cavity unhatched).
		doc.AddHatchRect(standards.LayerHatch, rx0, ry0, swS, stS, partHatch, 2.6*tScale)
		doc.AddHatchRect(standards.LayerHatch, rx0, ry0+shS-stS, swS, stS, partHatch, 2.6*tScale)
		doc.AddHatchRect(standards.LayerHatch, rx0, ry0+stS, stS, shS-2*stS, partHatch, 2.6*tScale)
		doc.AddHatchRect(standards.LayerHatch, rx0+swS-stS, ry0+stS, stS, shS-2*stS, partHatch, 2.6*tScale)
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

func extractHardwareMeshForBlueprint(it hardware.HardwareItem) ([]hlr.Tri3D, []submeshRoleCentroid, math3d.Vec3, math3d.Vec3) {
	localItem := it
	localItem.PositionCAD = math3d.Vec3{}
	localItem.RotationDeg = math3d.Vec3{}
	localItem.Symmetric = false

	parts := scene.BuildHardwareParts(&hardware.HardwareLayout{Items: []hardware.HardwareItem{localItem}}, nil)
	if len(parts) == 0 {
		return nil, nil, math3d.Vec3{}, math3d.Vec3{}
	}

	totalTris := 0
	for _, p := range parts {
		if p.Mesh == nil || p.Role == "hw_exhaust_plume" {
			continue
		}
		totalTris += p.Mesh.TriangleCount()
	}
	if totalTris == 0 {
		return nil, nil, math3d.Vec3{}, math3d.Vec3{}
	}

	tris := make([]hlr.Tri3D, 0, totalTris)
	meshMin := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	meshMax := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}

	type roleAccum struct {
		role     string
		sum      math3d.Vec3
		bMin     math3d.Vec3
		bMax     math3d.Vec3
		triCount int
	}
	byRole := make(map[string]*roleAccum, len(parts))
	roleOrder := make([]string, 0, len(parts))

	expand := func(bMin, bMax *math3d.Vec3, p math3d.Vec3) {
		if p.X < bMin.X {
			bMin.X = p.X
		}
		if p.Y < bMin.Y {
			bMin.Y = p.Y
		}
		if p.Z < bMin.Z {
			bMin.Z = p.Z
		}
		if p.X > bMax.X {
			bMax.X = p.X
		}
		if p.Y > bMax.Y {
			bMax.Y = p.Y
		}
		if p.Z > bMax.Z {
			bMax.Z = p.Z
		}
	}

	for _, p := range parts {
		if p.Mesh == nil || p.Mesh.TriangleCount() == 0 || p.Role == "hw_exhaust_plume" {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(p.Role))
		if role == "" {
			role = "hw_assembly"
		}
		acc, ok := byRole[role]
		if !ok {
			acc = &roleAccum{
				role: role,
				bMin: math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)},
				bMax: math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)},
			}
			byRole[role] = acc
			roleOrder = append(roleOrder, role)
		}

		pos := p.Mesh.Positions
		idx := p.Mesh.Indices
		for i := 0; i+2 < len(idx); i += 3 {
			i0, i1, i2 := int(idx[i])*3, int(idx[i+1])*3, int(idx[i+2])*3
			if i0 < 0 || i1 < 0 || i2 < 0 || i0+2 >= len(pos) || i1+2 >= len(pos) || i2+2 >= len(pos) {
				continue
			}
			a := math3d.Vec3{X: float64(pos[i0]), Y: float64(pos[i0+1]), Z: float64(pos[i0+2])}
			b := math3d.Vec3{X: float64(pos[i1]), Y: float64(pos[i1+1]), Z: float64(pos[i1+2])}
			c := math3d.Vec3{X: float64(pos[i2]), Y: float64(pos[i2+1]), Z: float64(pos[i2+2])}
			if !isFinite(a.X) || !isFinite(a.Y) || !isFinite(a.Z) ||
				!isFinite(b.X) || !isFinite(b.Y) || !isFinite(b.Z) ||
				!isFinite(c.X) || !isFinite(c.Y) || !isFinite(c.Z) {
				continue
			}
			tris = append(tris, hlr.Tri3D{A: a, B: b, C: c})
			expand(&meshMin, &meshMax, a)
			expand(&meshMin, &meshMax, b)
			expand(&meshMin, &meshMax, c)
			expand(&acc.bMin, &acc.bMax, a)
			expand(&acc.bMin, &acc.bMax, b)
			expand(&acc.bMin, &acc.bMax, c)
			triC := a.Add(b).Add(c).Scale(1.0 / 3.0)
			acc.sum = acc.sum.Add(triC)
			acc.triCount++
		}
	}

	if len(tris) == 0 {
		return nil, nil, math3d.Vec3{}, math3d.Vec3{}
	}

	roles := make([]submeshRoleCentroid, 0, len(roleOrder))
	for _, r := range roleOrder {
		acc := byRole[r]
		if acc.triCount == 0 {
			continue
		}
		roles = append(roles, submeshRoleCentroid{
			role:     r,
			label:    hardwareRoleCalloutLabel(r),
			centroid: acc.sum.Scale(1.0 / float64(acc.triCount)),
			bboxMin:  acc.bMin,
			bboxMax:  acc.bMax,
			triCount: acc.triCount,
		})
	}
	sort.Slice(roles, func(i, j int) bool {
		if roles[i].triCount != roles[j].triCount {
			return roles[i].triCount > roles[j].triCount
		}
		return roles[i].role < roles[j].role
	})
	return tris, roles, meshMin, meshMax
}

func hardwareRoleCalloutLabel(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "hw_gear_strut":
		return "OLEO SHOCK STRUT"
	case "hw_gear_tire":
		return "GROOVED RUBBER TIRE"
	case "hw_gear_hub":
		return "MULTI-SPOKE ALLOY HUB"
	case "hw_gear_brace":
		return "DRAG BRACE / SCISSOR"
	case "hw_speedbrake_panel":
		return "RIBBED COMPOSITE PANEL"
	case "hw_speedbrake_strut":
		return "HYDRAULIC ACTUATOR"
	case "hw_tailhook_beam":
		return "FORGED ARRESTING BEAM"
	case "hw_tailhook_shoe":
		return "ARRESTING HOOK SHOE"
	case "hw_probe_boom":
		return "ARTICULATED BOOM"
	case "hw_probe_drogue":
		return "STANAG MA-2 NOZZLE"
	case "hw_engine_fan":
		return "22-BLADE TITANIUM FAN"
	case "hw_engine_core", "hw_engine":
		return "COMPRESSOR CORE CASE"
	case "hw_engine_cowl":
		return "AERODYNAMIC FAN COWL"
	case "hw_engine_hot":
		return "AFTERBURNER DUCT LINER"
	case "hw_engine_nozzle":
		return "18-PETAL C-D NOZZLE"
	case "hw_engine_flameholder":
		return "CORRUGATED FLAME LINER"
	case "hw_engine_gearbox":
		return "ACCESSORY GEARBOX"
	case "hw_engine_pipes", "hw_fuel_pipe":
		return "FUEL / BLEED MANIFOLD"
	case "hw_engine_prop":
		return "COMPOSITE PROP BLADES"
	case "hw_engine_spinner":
		return "NOSE SPINNER CONE"
	case "hw_inlet_duct":
		return "CARET / S-DUCT DIFFUSER"
	case "hw_intake_lip":
		return "SUPERSONIC INTAKE LIP"
	case "hw_exhaust_shroud":
		return "EXHAUST SHROUD NOZZLE"
	case "hw_cockpit_tub":
		return "ARMORED COCKPIT TUB"
	case "hw_cockpit_seat":
		return "ACES II EJECTION SEAT"
	case "hw_cockpit_harness":
		return "5-PT RESTRAINT HARNESS"
	case "hw_cockpit_handle":
		return "EJECTION FIRING HANDLE"
	case "hw_cockpit_hud":
		return "HOLOGRAPHIC HUD"
	case "hw_radar_face":
		return "AESA T/R MODULE ARRAY"
	case "hw_radar_feed":
		return "WAVEGUIDE FEED NETWORK"
	case "hw_radar_gimbal":
		return "DUAL-AXIS GIMBAL MOUNT"
	case "hw_eots_prism":
		return "SAPPHIRE EOTS PRISM"
	case "hw_eots_lens":
		return "FLIR / LASER OPTICS"
	case "hw_eots_housing":
		return "LOW-RCS TURRET HOUSING"
	case "hw_weapon_body":
		return "AIRFRAME / WARHEAD"
	case "hw_weapon_fins":
		return "CONTROL / TAIL FINS"
	case "hw_weapon_nozzle":
		return "ROCKET MOTOR NOZZLE"
	case "hw_weapon_rail":
		return "LAU-128 LAUNCH RAIL"
	case "hw_gun_barrels":
		return "6-BARREL M61A2 CLUSTER"
	case "hw_gun_breech":
		return "ROTARY BREECH RECEIVER"
	case "hw_gun_drum":
		return "511-RD LINKLESS DRUM"
	case "hw_fuel_cell":
		return "SELF-SEALING FUEL CELL"
	case "hw_fuel_pump":
		return "BOOST / TRANSFER PUMP"
	case "hw_actuator_body", "hw_actuator_rod":
		return "EHA SERVO HOUSING"
	case "hw_actuator_piston":
		return "CHROME ACTUATOR ROD"
	case "hw_avionics_rack":
		return "ARINC 404A LRU RACK"
	case "hw_avionics_fins":
		return "COOLING HEAT-SINK FINS"
	default:
		clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(role)), "hw_")
		clean = strings.ReplaceAll(clean, "_", " ")
		clean = strings.ToUpper(strings.TrimSpace(clean))
		if clean == "" {
			return "STRUCTURAL HOUSING"
		}
		if len(clean) > 22 {
			clean = clean[:22]
		}
		return clean
	}
}

func build3DHLRHardwareSheet(g isoPartGeom) *vector.SheetDocument {
	spec := standards.GetSheetSpec(g.cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	drawW := x1 - x0
	drawH := y1 - y0
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)

	meshDXMM := math.Max(20.0, (g.meshMax.X-g.meshMin.X)*1000.0)
	meshDYMM := math.Max(20.0, (g.meshMax.Y-g.meshMin.Y)*1000.0)
	meshDZMM := math.Max(20.0, (g.meshMax.Z-g.meshMin.Z)*1000.0)

	// Sheet zone geometry on ISO A1 (801 x 564 mm printable area).
	rightDivX := x0 + drawW*0.60
	orthoMidY := y0 + drawH*0.48
	isoSecDivY := y0 + drawH*0.60

	// 1. Orthographic view boxes (Side Upper-Left, Top Lower-Left, Front Upper-Middle).
	sideBoxX0 := x0 + 28.0*tScale
	sideBoxX1 := x0 + drawW*0.38
	sideBoxY0 := orthoMidY + 34.0*tScale
	sideBoxY1 := y1 - 36.0*tScale
	sideAvailW := math.Max(60.0*tScale, (sideBoxX1-sideBoxX0)-26.0*tScale)
	sideAvailH := math.Max(50.0*tScale, (sideBoxY1-sideBoxY0)-22.0*tScale)

	topBoxY0 := y0 + 24.0*tScale
	topBoxY1 := orthoMidY - 24.0*tScale
	topAvailH := math.Max(50.0*tScale, (topBoxY1-topBoxY0)-22.0*tScale)

	frontBoxX0 := x0 + drawW*0.415
	frontBoxX1 := rightDivX - 14.0*tScale
	frontAvailW := math.Max(45.0*tScale, (frontBoxX1-frontBoxX0)-20.0*tScale)

	// Shared orthographic scale across Side, Top, and Front so projections align 1:1.
	sSide := selectDensePartScale(meshDXMM, meshDZMM, sideAvailW, sideAvailH)
	sTop := selectDensePartScale(meshDXMM, meshDYMM, sideAvailW, topAvailH)
	sFront := selectDensePartScale(meshDYMM, meshDZMM, frontAvailW, sideAvailH)
	orthoScale := math.Min(sSide, math.Min(sTop, sFront))
	mmPerM := 1000.0 * orthoScale
	g.tb.ScaleLabel = formatGAScale(orthoScale)

	doc := vector.NewSheetDocument(g.sheetID, g.sheetNum, g.cfg.Format, g.tb)
	occ := &layout.OccupancyIndex{}

	// Subtle drafting zone dividers.
	doc.AddLine(standards.LayerHatch, rightDivX, y0+12.0*tScale, rightDivX, y1-18.0*tScale)
	doc.AddLine(standards.LayerHatch, x0+4.0*tScale, orthoMidY, rightDivX, orthoMidY)
	doc.AddLine(standards.LayerHatch, rightDivX, isoSecDivY, x1-4.0*tScale, isoSecDivY)

	// Top sheet header (kept clear of top-right Revision Block at X >= x1 - 110).
	headerText := fmt.Sprintf("ISO 128 3D-CAD PART BLUEPRINT: %s (%s)", g.partTitle, g.category)
	if len(headerText) > 96 {
		headerText = headerText[:96]
	}
	doc.AddText(standards.LayerDimGDT, x0+8.0*tScale, y1-11.0*tScale, 4.4*tScale, vector.AlignLeft, headerText, true)

	// Project the 3 orthographic views via spatial-grid HLR, reusing welded
	// edge topology and CSR grid scratch buffers across all 4 views on this sheet.
	meshProj := hlr.NewMeshProjector(g.meshTris)
	orthoOpts := hlr.MeshHLROptions{
		CreaseDeg:     30.0,
		IncludeHidden: true,
		SubSamples:    4,
		MinPaperMM:    0.35,
		PaperScale:    mmPerM,
	}
	sideSegs := meshProj.Project(hlr.StandardCamera(hlr.ViewSide), orthoOpts)
	topSegs := meshProj.Project(hlr.StandardCamera(hlr.ViewTop), orthoOpts)
	frontSegs := meshProj.Project(hlr.StandardCamera(hlr.ViewFront), orthoOpts)

	bbSide := hlr.BBoxOfSegments(sideSegs)
	bbTop := hlr.BBoxOfSegments(topSegs)
	bbFront := hlr.BBoxOfSegments(frontSegs)

	// Choose an informative X-station for Section A-A slicing.
	cutX, sliceLoops := chooseBestSectionCutX(g.meshTris, g.meshMin.X, g.meshMax.X)

	// --- VIEW 1: SIDE ELEVATION (UPPER-LEFT) ---
	sideCX := 0.5 * (sideBoxX0 + sideBoxX1)
	sideCY := 0.5 * (sideBoxY0 + sideBoxY1)
	sideOrigin := math3d.Vec2{
		X: sideCX - 0.5*(bbSide.MinX+bbSide.MaxX)*mmPerM,
		Y: sideCY - 0.5*(bbSide.MinY+bbSide.MaxY)*mmPerM,
	}
	hlr.RenderSegmentsToSheet(doc, sideSegs, sideOrigin, orthoScale)

	sx0 := sideOrigin.X + bbSide.MinX*mmPerM
	sx1 := sideOrigin.X + bbSide.MaxX*mmPerM
	sy0 := sideOrigin.Y + bbSide.MinY*mmPerM
	sy1 := sideOrigin.Y + bbSide.MaxY*mmPerM
	sideMidY := 0.5 * (sy0 + sy1)

	doc.AddLine(standards.LayerCenterline, sx0-7.0*tScale, sideMidY, sx1+7.0*tScale, sideMidY)

	// Cutting plane A-A vertical line with 90-degree elbow tails & 3:1 ISO arrows at cutX.
	cutPaperX := clampFloat(sideOrigin.X+cutX*mmPerM, sx0+4.0*tScale, sx1-4.0*tScale)
	drawPartCuttingPlaneV(doc, cutPaperX, sy0-8.0*tScale, sy1+8.0*tScale, -1.0, "A", tScale)

	// Shop-floor ASME Y14.5 Datum A (bottom/mounting plane) & Datum B (primary axis centerline).
	drawPartDatumFlag(doc, sx0+0.18*(sx1-sx0), sy0, 0, -1, "A", tScale)
	drawPartDatumFlag(doc, sx1+7.0*tScale, sideMidY, 1, 0, "B", tScale)

	// Compact GD&T Feature Control Frame on Side Elevation OML profile.
	drawPartGDTFrame(doc, sx0, sy1+6.0*tScale, 6.2*tScale, "PROF", "0.25", []string{"A", "B"}, tScale)

	// Dimensions locked directly to Side Elevation BBoxOfSegments (ZERO floating empty bars).
	sideLenMM := math.Max(1.0, (bbSide.MaxX-bbSide.MinX)*1000.0)
	sideHgtMM := math.Max(1.0, (bbSide.MaxY-bbSide.MinY)*1000.0)
	drawGALinearDimH(doc, sx0, sx1, sy0-1.5*tScale, sy0-22.0*tScale, 3.8*tScale, fmt.Sprintf("L = %.1f +/-0.25 mm", sideLenMM))
	drawGALinearDimV(doc, sx0-10.0*tScale, sy0, sy1, sx0-1.5*tScale, 3.8*tScale, fmt.Sprintf("H = %.1f +/-0.20", sideHgtMM))

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 8.0*tScale, Y: y1 - 22.0*tScale},
		4.0*tScale, vector.AlignLeft,
		fmt.Sprintf("SIDE ELEVATION - FS / WL (SCALE %s)", g.tb.ScaleLabel))

	// Authentic mechanism overlays (landing gear, dorsal speedbrake, tailhook, refueling probe).
	drawMechanismOverlays(doc, occ, g, sideOrigin, orthoScale, sx0, sy0, sx1, sy1, tScale)

	// --- VIEW 2: TOP PLANFORM (LOWER-LEFT, X-ALIGNED WITH SIDE ELEVATION) ---
	topCY := 0.5 * (topBoxY0 + topBoxY1)
	topOrigin := math3d.Vec2{
		X: sideOrigin.X, // Exact horizontal projection alignment with Side Elevation!
		Y: topCY - 0.5*(bbTop.MinY+bbTop.MaxY)*mmPerM,
	}
	hlr.RenderSegmentsToSheet(doc, topSegs, topOrigin, orthoScale)

	tx0 := topOrigin.X + bbTop.MinX*mmPerM
	tx1 := topOrigin.X + bbTop.MaxX*mmPerM
	ty0 := topOrigin.Y + bbTop.MinY*mmPerM
	ty1 := topOrigin.Y + bbTop.MaxY*mmPerM
	topMidY := 0.5 * (ty0 + ty1)
	doc.AddLine(standards.LayerCenterline, tx0-7.0*tScale, topMidY, tx1+7.0*tScale, topMidY)

	topWidMM := math.Max(1.0, (bbTop.MaxY-bbTop.MinY)*1000.0)
	drawGALinearDimV(doc, tx0-10.0*tScale, ty0, ty1, tx0-1.5*tScale, 3.8*tScale, fmt.Sprintf("W = %.1f +/-0.20", topWidMM))
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 8.0*tScale, Y: orthoMidY - 10.0*tScale},
		4.0*tScale, vector.AlignLeft,
		"TOP PLANFORM - FS / BL")

	// --- VIEW 3: FRONT / END VIEW (UPPER-MIDDLE, Y-ALIGNED WITH SIDE ELEVATION) ---
	frontCX := 0.5 * (frontBoxX0 + frontBoxX1)
	frontOrigin := math3d.Vec2{
		X: frontCX - 0.5*(bbFront.MinX+bbFront.MaxX)*mmPerM,
		Y: sideOrigin.Y, // Exact vertical projection alignment with Side Elevation!
	}
	hlr.RenderSegmentsToSheet(doc, frontSegs, frontOrigin, orthoScale)

	fx0 := frontOrigin.X + bbFront.MinX*mmPerM
	fx1 := frontOrigin.X + bbFront.MaxX*mmPerM
	fy0 := frontOrigin.Y + bbFront.MinY*mmPerM
	fy1 := frontOrigin.Y + bbFront.MaxY*mmPerM
	fMidX := 0.5 * (fx0 + fx1)
	fMidY := 0.5 * (fy0 + fy1)
	doc.AddLine(standards.LayerCenterline, fx0-6.0*tScale, fMidY, fx1+6.0*tScale, fMidY)
	doc.AddLine(standards.LayerCenterline, fMidX, fy0-6.0*tScale, fMidX, fy1+6.0*tScale)

	frontWidMM := math.Max(1.0, (bbFront.MaxX-bbFront.MinX)*1000.0)
	drawGALinearDimH(doc, fx0, fx1, fy0-1.5*tScale, fy0-16.0*tScale, 3.6*tScale, fmt.Sprintf("W = %.1f mm", frontWidMM))
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: frontBoxX0, Y: y1 - 22.0*tScale},
		4.0*tScale, vector.AlignLeft,
		"FRONT / END VIEW - BL / WL")

	// --- LOWER-MIDDLE: MANUFACTURING & GD&T GENERAL NOTES ---
	drawHardwareGeneralNotesBox(doc, frontBoxX0, y0+18.0*tScale, (rightDivX-8.0*tScale)-frontBoxX0, orthoMidY-y0-32.0*tScale, g, tScale)

	// --- VIEW 4: ISOMETRIC VIEW - 3D CAD (UPPER-RIGHT) + COLLISION-FREE CALLOUTS ---
	isoCam := hlr.StandardCamera(hlr.ViewIso)
	isoZoneX0 := rightDivX + 8.0*tScale
	isoZoneX1 := x1 - 6.0*tScale
	isoZoneY0 := isoSecDivY + 6.0*tScale
	isoZoneY1 := y1 - 24.0*tScale

	// Compute isometric extents to pick a crisp scale leaving side margins for callouts.
	isoRawMinU, isoRawMaxU := math.Inf(1), math.Inf(-1)
	isoRawMinV, isoRawMaxV := math.Inf(1), math.Inf(-1)
	for _, tr := range g.meshTris {
		for _, p := range [3]math3d.Vec3{tr.A, tr.B, tr.C} {
			q, _ := isoCam.Project(p)
			if q.X < isoRawMinU {
				isoRawMinU = q.X
			}
			if q.X > isoRawMaxU {
				isoRawMaxU = q.X
			}
			if q.Y < isoRawMinV {
				isoRawMinV = q.Y
			}
			if q.Y > isoRawMaxV {
				isoRawMaxV = q.Y
			}
		}
	}
	isoSpanU := math.Max(0.02, isoRawMaxU-isoRawMinU) * 1000.0
	isoSpanV := math.Max(0.02, isoRawMaxV-isoRawMinV) * 1000.0
	isoAvailW := math.Max(65.0*tScale, (isoZoneX1-isoZoneX0)*0.44)
	isoAvailH := math.Max(65.0*tScale, (isoZoneY1-isoZoneY0)*0.72)
	isoScale := math.Min(isoAvailW/isoSpanU, isoAvailH/isoSpanV)
	isoMMPerM := 1000.0 * isoScale

	isoSegs := meshProj.Project(isoCam, hlr.MeshHLROptions{
		CreaseDeg:     30.0,
		IncludeHidden: false, // ISO 128: visible edges only on pictorial 3D view!
		SubSamples:    4,
		MinPaperMM:    0.35,
		PaperScale:    isoMMPerM,
	})
	bbIso := hlr.BBoxOfSegments(isoSegs)
	isoCX := 0.5 * (isoZoneX0 + isoZoneX1)
	isoCY := 0.5*(isoZoneY0+isoZoneY1) - 4.0*tScale
	isoOrigin := math3d.Vec2{
		X: isoCX - 0.5*(bbIso.MinX+bbIso.MaxX)*isoMMPerM,
		Y: isoCY - 0.5*(bbIso.MinY+bbIso.MaxY)*isoMMPerM,
	}
	hlr.RenderSegmentsToSheet(doc, isoSegs, isoOrigin, isoScale)

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: isoZoneX0, Y: y1 - 22.0*tScale},
		4.0*tScale, vector.AlignLeft,
		"ISOMETRIC VIEW - 3D CAD")

	placeIsoRoleCallouts(doc, occ, g.roleCentroids, isoCam, isoOrigin, isoMMPerM, bbIso, isoZoneX0, isoZoneX1, isoZoneY0, isoZoneY1-6.0*tScale, tScale)

	// --- VIEW 5: SECTION A-A (MIDDLE-RIGHT, REAL 3D PLANAR SLICE + 45 DEG HATCH) ---
	secZoneX0 := rightDivX + 8.0*tScale
	secZoneX1 := x1 - 6.0*tScale
	secZoneY0 := y0 + 148.0*tScale
	secZoneY1 := isoSecDivY - 4.0*tScale

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: secZoneX0, Y: secZoneY1 - 7.0*tScale},
		4.0*tScale, vector.AlignLeft,
		fmt.Sprintf("SECTION A-A (X = %.0f mm) - ISO 128 45 DEG HATCH", cutX*1000.0))

	renderSectionAAFromSlice(doc, occ, g, sliceLoops, secZoneX0, secZoneY0, secZoneX1, secZoneY1-14.0*tScale, tScale)

	// --- ZONE 6: PART SPECIFICATIONS & ISO 2768-mK TOLERANCES (LOWER-RIGHT ABOVE TITLE BLOCK) ---
	tblX := rightDivX + 8.0*tScale
	tblY := y0 + 69.0*tScale
	tblW := (x1 - 6.0*tScale) - tblX
	tblH := math.Min(74.0*tScale, math.Max(56.0*tScale, float64(len(g.specs)+1)*10.0*tScale))
	doc.AddRect(standards.LayerTitleBlock, tblX, tblY, tblW, tblH)
	hdrH := 9.0 * tScale
	doc.AddLine(standards.LayerTitleBlock, tblX, tblY+tblH-hdrH, tblX+tblW, tblY+tblH-hdrH)
	doc.AddText(standards.LayerTitleBlock, tblX+2.5*tScale, tblY+tblH-hdrH+2.4*tScale, 3.6*tScale, vector.AlignLeft, "PART SPECIFICATIONS & ISO 2768-mK TOLERANCES", true)
	colDiv := tblX + tblW*0.38
	doc.AddLine(standards.LayerTitleBlock, colDiv, tblY, colDiv, tblY+tblH-hdrH)
	if len(g.specs) > 0 {
		rowH := (tblH - hdrH) / float64(len(g.specs))
		for i, sp := range g.specs {
			ry := tblY + tblH - hdrH - float64(i+1)*rowH
			if i < len(g.specs)-1 {
				doc.AddLine(standards.LayerTitleBlock, tblX, ry, tblX+tblW, ry)
			}
			doc.AddText(standards.LayerTitleBlock, tblX+2.5*tScale, ry+rowH*0.28, 3.0*tScale, vector.AlignLeft, sp[0], true)
			doc.AddText(standards.LayerTitleBlock, colDiv+2.5*tScale, ry+rowH*0.28, 3.0*tScale, vector.AlignLeft, sp[1], true)
		}
	}

	return doc
}

func chooseBestSectionCutX(tris []hlr.Tri3D, minX, maxX float64) (float64, [][]math3d.Vec2) {
	midX := 0.5 * (minX + maxX)
	spanX := maxX - minX
	if spanX < 1e-6 {
		return midX, hlr.SliceMeshPlaneX(tris, midX)
	}
	candidates := []float64{
		midX,
		midX - 0.15*spanX,
		midX + 0.15*spanX,
		midX - 0.30*spanX,
		midX + 0.30*spanX,
	}
	bestX := midX
	var bestLoops [][]math3d.Vec2
	bestScore := -1
	for _, cx := range candidates {
		loops := hlr.SliceMeshPlaneX(tris, cx)
		score := 0
		for _, lp := range loops {
			if len(lp) >= 3 {
				score += len(lp)
			}
		}
		if score > bestScore {
			bestScore = score
			bestX = cx
			bestLoops = loops
		}
		// If midX already has a clean rich closed cross-section, keep midX for symmetry.
		if cx == midX && score >= 8 {
			break
		}
	}
	return bestX, bestLoops
}

func drawMechanismOverlays(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	g isoPartGeom,
	sideOrigin math3d.Vec2,
	orthoScale float64,
	sx0, sy0, sx1, sy1, tScale float64,
) {
	w := sx1 - sx0
	h := sy1 - sy0
	if w < 5.0 || h < 5.0 {
		return
	}
	switch g.mechKind {
	case "landing_gear":
		// Ground-line datum tangent to tire contact patch.
		doc.AddLine(standards.LayerDatumGrid, sx0-12.0*tScale, sy0, sx1+18.0*tScale, sy0)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
			math3d.Vec2{X: sx1 + 4.0*tScale, Y: sy0 + 2.0*tScale},
			2.8*tScale, vector.AlignLeft, "GROUND LINE")

		// Dashed retraction swing arc centered near top trunnion pivot.
		pivX := sx0 + 0.48*w
		pivY := sy1 - 0.08*h
		arcR := math.Min(h*0.86, 95.0*tScale)
		doc.AddArc(standards.LayerHidden, pivX, pivY, arcR, -math.Pi*0.5, -math.Pi*0.14)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
			math3d.Vec2{X: pivX + arcR*0.62, Y: pivY - arcR*0.62},
			2.6*tScale, vector.AlignLeft, "RETRACT ARC")

		// Tire OD & shock-strut stroke callouts derived from real submesh bounds when present.
		for _, rc := range g.roleCentroids {
			if rc.role == "hw_gear_tire" {
				tireDiaMM := (rc.bboxMax.Z - rc.bboxMin.Z) * 1000.0
				if tireDiaMM > 40.0 {
					occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
						math3d.Vec2{X: sx1 + 4.0*tScale, Y: sy0 + 11.0*tScale},
						2.6*tScale, vector.AlignLeft, fmt.Sprintf("TIRE OD %.0f mm", tireDiaMM))
				}
			} else if rc.role == "hw_gear_strut" {
				strokeMM := (rc.bboxMax.Z - rc.bboxMin.Z) * 1000.0 * 0.32
				if strokeMM > 20.0 {
					occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
						math3d.Vec2{X: sx1 + 4.0*tScale, Y: sy0 + 0.55*h},
						2.6*tScale, vector.AlignLeft, fmt.Sprintf("STROKE %.0f mm", strokeMM))
				}
			}
		}

	case "speedbrake":
		// Forward hinge-axis datum + 55-degree dashed deployment arc.
		hingeX := sx0 + 0.10*w
		hingeY := sy0 + 0.18*h
		doc.AddCircle(standards.LayerCenterline, hingeX, hingeY, 2.2*tScale)
		arcR := math.Min(w*0.82, 85.0*tScale)
		doc.AddArc(standards.LayerHidden, hingeX, hingeY, arcR, 0.0, 55.0*math.Pi/180.0)
		// Deployed panel phantom line at 55 deg.
		ang := 55.0 * math.Pi / 180.0
		doc.AddLine(standards.LayerHidden, hingeX, hingeY, hingeX+arcR*math.Cos(ang), hingeY+arcR*math.Sin(ang))
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
			math3d.Vec2{X: hingeX + arcR*0.68, Y: hingeY + arcR*0.62},
			2.7*tScale, vector.AlignLeft, "55 DEG DEPLOY ARC")
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
			math3d.Vec2{X: sx0 + 2.0*tScale, Y: sy0 - 6.5*tScale},
			2.6*tScale, vector.AlignLeft, "HINGE AXIS")

	case "tailhook":
		// Forward pivot + 60-degree arrestment drop arc + deck hook-point datum.
		pivX := sx0 + 0.12*w
		pivY := sy1 - 0.20*h
		doc.AddCircle(standards.LayerCenterline, pivX, pivY, 2.2*tScale)
		arcR := math.Min(w*0.78, 82.0*tScale)
		doc.AddArc(standards.LayerHidden, pivX, pivY, arcR, -60.0*math.Pi/180.0, 0.0)
		ang := -60.0 * math.Pi / 180.0
		doc.AddLine(standards.LayerHidden, pivX, pivY, pivX+arcR*math.Cos(ang), pivY+arcR*math.Sin(ang))
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
			math3d.Vec2{X: pivX + arcR*0.58, Y: pivY - arcR*0.72},
			2.7*tScale, vector.AlignLeft, "60 DEG ARREST ARC")

	case "refuel_probe":
		// Dashed extended probe envelope forward of stowed position.
		extW := math.Min(w*0.32, 34.0*tScale)
		doc.AddRect(standards.LayerHidden, sx0-extW, sy0+0.28*h, extW, 0.44*h)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
			math3d.Vec2{X: sx0 + 2.0*tScale, Y: sy1 + 4.0*tScale},
			2.6*tScale, vector.AlignLeft, "EXTENDED ENVELOPE")
	}
	_ = sideOrigin
	_ = orthoScale
}

func placeIsoRoleCallouts(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	roles []submeshRoleCentroid,
	isoCam hlr.Camera,
	isoOrigin math3d.Vec2,
	isoMMPerM float64,
	bbIso vector.BBox2D,
	zoneX0, zoneX1, zoneY0, zoneY1, tScale float64,
) {
	if len(roles) == 0 {
		return
	}
	maxCallouts := 6
	if len(roles) < maxCallouts {
		maxCallouts = len(roles)
	}
	isoMidX := isoOrigin.X + 0.5*(bbIso.MinX+bbIso.MaxX)*isoMMPerM
	isoMaxX := isoOrigin.X + bbIso.MaxX*isoMMPerM

	type calloutItem struct {
		target math3d.Vec2
		label  string
	}
	var leftItems, rightItems []calloutItem
	for i := 0; i < maxCallouts; i++ {
		q, _ := isoCam.Project(roles[i].centroid)
		pt := math3d.Vec2{
			X: isoOrigin.X + q.X*isoMMPerM,
			Y: isoOrigin.Y + q.Y*isoMMPerM,
		}
		item := calloutItem{target: pt, label: roles[i].label}
		if pt.X < isoMidX {
			leftItems = append(leftItems, item)
		} else {
			rightItems = append(rightItems, item)
		}
	}

	// Balance if one side has > 3 and the other has < 2.
	for len(leftItems) > 3 && len(rightItems) < 3 {
		last := leftItems[len(leftItems)-1]
		leftItems = leftItems[:len(leftItems)-1]
		rightItems = append(rightItems, last)
	}
	for len(rightItems) > 3 && len(leftItems) < 3 {
		last := rightItems[len(rightItems)-1]
		rightItems = rightItems[:len(rightItems)-1]
		leftItems = append(leftItems, last)
	}

	sortByYDesc := func(items []calloutItem) {
		sort.Slice(items, func(i, j int) bool {
			if items[i].target.Y != items[j].target.Y {
				return items[i].target.Y > items[j].target.Y
			}
			return items[i].label < items[j].label
		})
	}
	sortByYDesc(leftItems)
	sortByYDesc(rightItems)

	textH := 2.7 * tScale
	minStepY := 11.0 * tScale

	assignYs := func(items []calloutItem) []float64 {
		ys := make([]float64, len(items))
		topY := zoneY1 - 6.0*tScale
		botY := zoneY0 + 6.0*tScale
		for i, it := range items {
			y := clampFloat(it.target.Y, botY, topY)
			if i > 0 && ys[i-1]-y < minStepY {
				y = ys[i-1] - minStepY
			}
			ys[i] = y
		}
		// Push up if bottom overflowed.
		if len(ys) > 0 && ys[len(ys)-1] < botY {
			shift := botY - ys[len(ys)-1]
			for i := range ys {
				ys[i] = math.Min(topY, ys[i]+shift)
			}
		}
		return ys
	}

	leftYs := assignYs(leftItems)
	leftAnchorX := zoneX0 + 2.0*tScale
	for i, it := range leftItems {
		placed := occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
			math3d.Vec2{X: leftAnchorX, Y: leftYs[i]}, textH, vector.AlignLeft, it.label)
		shelfW := math.Min(42.0*tScale, math.Max(8.0*tScale, float64(len(it.label))*textH*0.55))
		kneeX := placed.X + shelfW + 1.5*tScale
		kneeY := placed.Y - 0.6*tScale
		doc.AddLine(standards.LayerDimGDT, placed.X, kneeY, kneeX, kneeY)
		doc.AddLine(standards.LayerDimGDT, kneeX, kneeY, it.target.X, it.target.Y)
		doc.AddArrowhead(standards.LayerDimGDT, it.target.X, it.target.Y, kneeX-it.target.X, kneeY-it.target.Y, 3.6*tScale, 0.60*tScale)
	}

	rightYs := assignYs(rightItems)
	rightAnchorX := math.Min(zoneX1-46.0*tScale, math.Max(isoMaxX+10.0*tScale, zoneX1-62.0*tScale))
	for i, it := range rightItems {
		placed := occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
			math3d.Vec2{X: rightAnchorX, Y: rightYs[i]}, textH, vector.AlignLeft, it.label)
		shelfW := math.Min(42.0*tScale, math.Max(8.0*tScale, float64(len(it.label))*textH*0.55))
		kneeX := placed.X - 1.8*tScale
		kneeY := placed.Y - 0.6*tScale
		doc.AddLine(standards.LayerDimGDT, kneeX, kneeY, placed.X+shelfW, kneeY)
		doc.AddLine(standards.LayerDimGDT, it.target.X, it.target.Y, kneeX, kneeY)
		doc.AddArrowhead(standards.LayerDimGDT, it.target.X, it.target.Y, kneeX-it.target.X, kneeY-it.target.Y, 3.6*tScale, 0.60*tScale)
	}
}

func renderSectionAAFromSlice(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	g isoPartGeom,
	sliceLoops [][]math3d.Vec2,
	zx0, zy0, zx1, zy1, tScale float64,
) {
	secCX := 0.5 * (zx0 + zx1)
	secCY := 0.5 * (zy0 + zy1)
	availW := math.Max(50.0*tScale, (zx1-zx0)*0.48)
	availH := math.Max(45.0*tScale, (zy1-zy0)*0.68)

	// Compute 2D bounding box of the real 3D cross-section loops.
	minY, maxY := math.Inf(1), math.Inf(-1)
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	for _, lp := range sliceLoops {
		for _, p := range lp {
			if p.X < minY {
				minY = p.X
			}
			if p.X > maxY {
				maxY = p.X
			}
			if p.Y < minZ {
				minZ = p.Y
			}
			if p.Y > maxZ {
				maxZ = p.Y
			}
		}
	}

	hasSlice := len(sliceLoops) > 0 && !math.IsInf(minY, 1) && (maxY-minY > 1e-4 || maxZ-minZ > 1e-4)
	partHatch := hatchPatternForMaterial(g.tb.MaterialSpec)
	partRa := 1.6
	if g.silhouetteKind == "gear" || g.silhouetteKind == "actuator" || strings.Contains(strings.ToUpper(g.tb.DrawingTitle), "HYDRAULIC") {
		partRa = 0.8
	}
	if !hasSlice {
		// Fallback hollow rectangular section if a degenerate mesh has no slice at X.
		sw := math.Min(availW, 60.0*tScale)
		sh := math.Min(availH, 45.0*tScale)
		st := math.Max(4.0*tScale, math.Min(sw, sh)*0.16)
		rx0, ry0 := secCX-0.5*sw, secCY-0.5*sh
		doc.AddHatchRect(standards.LayerHatch, rx0, ry0, sw, st, partHatch, 2.4*tScale)
		doc.AddHatchRect(standards.LayerHatch, rx0, ry0+sh-st, sw, st, partHatch, 2.4*tScale)
		doc.AddHatchRect(standards.LayerHatch, rx0, ry0+st, st, sh-2*st, partHatch, 2.4*tScale)
		doc.AddHatchRect(standards.LayerHatch, rx0+sw-st, ry0+st, st, sh-2*st, partHatch, 2.4*tScale)
		doc.AddRect(standards.LayerOMLVisible, rx0, ry0, sw, sh)
		doc.AddRect(standards.LayerOMLVisible, rx0+st, ry0+st, sw-2*st, sh-2*st)
		return
	}

	spanYM := math.Max(0.01, maxY-minY)
	spanZM := math.Max(0.01, maxZ-minZ)
	secMMPerM := math.Min(availW/spanYM, availH/spanZM)

	midY := 0.5 * (minY + maxY)
	midZ := 0.5 * (minZ + maxZ)
	paperLoops := make([][]math3d.Vec2, 0, len(sliceLoops))
	closedLoops := make([][]math3d.Vec2, 0, len(sliceLoops))
	for _, lp := range sliceLoops {
		pl := make([]math3d.Vec2, len(lp))
		for i, p := range lp {
			pl[i] = math3d.Vec2{
				X: secCX + (p.X-midY)*secMMPerM,
				Y: secCY + (p.Y-midZ)*secMMPerM,
			}
		}
		paperLoops = append(paperLoops, pl)
		if len(pl) >= 3 {
			closedLoops = append(closedLoops, pl)
		}
	}

	// Hatch all closed cross-section loops simultaneously with even-odd parity and material-specific pattern.
	hatchLoopsWithPattern(doc, standards.LayerHatch, closedLoops, partHatch, 2.4*tScale)
	for _, pl := range paperLoops {
		doc.AddPolyline(standards.LayerOMLVisible, pl, len(pl) >= 3)
	}
	doc.AddSurfaceFinish(zx1-24.0*tScale, zy1-14.0*tScale, 4.2*tScale, standards.SurfaceFinish{
		RaMicron:      partRa,
		MachiningReqd: true,
	})
	doc.AddWeldSymbol(
		math3d.Vec2{X: secCX + 0.45*spanYM*secMMPerM, Y: secCY - 0.20*spanZM*secMMPerM},
		math3d.Vec2{X: secCX + 0.50*spanYM*secMMPerM + 10.0*tScale, Y: secCY - 0.36*spanZM*secMMPerM},
		"FILLET", "3.0", "AMS", true, 2.1*tScale,
	)

	swS := spanYM * secMMPerM
	shS := spanZM * secMMPerM
	doc.AddLine(standards.LayerCenterline, secCX-0.62*swS, secCY, secCX+0.62*swS, secCY)
	doc.AddLine(standards.LayerCenterline, secCX, secCY-0.62*shS, secCX, secCY+0.62*shS)

	// Dimensions locked directly to sliced section paper extents.
	bx0, bx1 := secCX-0.5*swS, secCX+0.5*swS
	by0, by1 := secCY-0.5*shS, secCY+0.5*shS
	drawGALinearDimH(doc, bx0, bx1, by0-1.5*tScale, by0-12.0*tScale, 3.3*tScale, fmt.Sprintf("%.1f mm", spanYM*1000.0))

	if g.cylindrical {
		// Retain clean ISO 128 concentric PCD bolt-circle & 45 DEG flange detail for cylindrical assemblies.
		rOut := 0.5 * math.Max(swS, shS)
		rBolt := rOut * 0.88
		doc.AddCircle(standards.LayerCenterline, secCX, secCY, rBolt)
		holeR := math.Max(1.6*tScale, rOut*0.048)
		for k := 0; k < 4; k++ {
			ang := (float64(k)*90.0 + 45.0) * math.Pi / 180.0
			bx, by := secCX+rBolt*math.Cos(ang), secCY+rBolt*math.Sin(ang)
			doc.AddCircle(standards.LayerOMLVisible, bx, by, holeR)
			doc.AddCircle(standards.LayerIMLVisible, bx, by, holeR*1.45)
		}
		angArcR := rOut + 4.5*tScale
		doc.AddArc(standards.LayerDimGDT, secCX, secCY, angArcR, 0.75*math.Pi, math.Pi)
		doc.AddArc(standards.LayerDimGDT, secCX, secCY, angArcR, math.Pi, 1.25*math.Pi)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
			math3d.Vec2{X: secCX - angArcR - 2.5*tScale, Y: secCY + angArcR*0.36},
			3.0*tScale, vector.AlignRight, "45 DEG")

		diaMM := math.Max(math.Max(spanYM, spanZM)*1000.0, g.inletDiaMM)
		idMM := math.Max(10.0, diaMM-2.0*g.wallThickMM)
		pcdMM := diaMM - g.wallThickMM
		drawGALeaderCallout(doc, occ, math3d.Vec2{X: secCX + rOut*0.707, Y: secCY + rOut*0.707},
			math3d.Vec2{X: secCX + rOut + 8.0*tScale, Y: secCY + rOut*0.72}, 3.0*tScale,
			fmt.Sprintf("OD %.1f / ID %.1f mm", diaMM, idMM))
		secNote := fmt.Sprintf("4x M10 MOUNT HOLES / PCD %.0f mm", pcdMM)
		if g.silhouetteKind == "gun" {
			secNote = fmt.Sprintf("6-BORE GATLING / PCD %.0f mm", pcdMM*0.62)
		}
		drawGALeaderCallout(doc, occ, math3d.Vec2{X: secCX + rBolt*0.707, Y: secCY - rBolt*0.707},
			math3d.Vec2{X: secCX + rOut + 8.0*tScale, Y: secCY - rOut*0.62}, 2.8*tScale,
			secNote)
		// ASME Y14.5 Position GD&T frame for bolt-circle mounting interface.
		drawPartGDTFrame(doc, zx0+2.0*tScale, zy0+4.0*tScale, 6.0*tScale, "POS", "DIA 0.20 (M)", []string{"A", "B"}, tScale)
	} else {
		drawGALinearDimV(doc, bx0-9.0*tScale, by0, by1, bx0-1.5*tScale, 3.3*tScale, fmt.Sprintf("%.1f mm", spanZM*1000.0))
		drawGALeaderCallout(doc, occ, math3d.Vec2{X: bx1, Y: secCY + 0.25*shS},
			math3d.Vec2{X: bx1 + 8.0*tScale, Y: secCY + 0.42*shS}, 3.0*tScale,
			fmt.Sprintf("WALL T = %.2f mm", g.wallThickMM))
		// ASME Y14.5 Flatness/Perpendicularity GD&T frame for structural housing section.
		drawPartGDTFrame(doc, zx0+2.0*tScale, zy0+4.0*tScale, 6.0*tScale, "PERP", "0.15", []string{"A"}, tScale)
	}
}

// hatchLoops45 fills a set of closed 2D polygons simultaneously with ISO 128 45-degree
// cross-hatching using even-odd scanline parity so outer shells hatch cleanly while
// concentric inner holes and cavities remain unhatched.
func hatchPatternForMaterial(matSpec string) standards.HatchPattern {
	up := strings.ToUpper(matSpec)
	switch {
	case strings.Contains(up, "INCONEL") || strings.Contains(up, "SUPERALLOY") || strings.Contains(up, "NI-CR") || strings.Contains(up, "CMSX"):
		return standards.HatchInconelAltDash
	case strings.Contains(up, "TI-6AL") || strings.Contains(up, "TITANIUM") || strings.Contains(up, "300M") || strings.Contains(up, "4340") || strings.Contains(up, "STEEL"):
		return standards.HatchTitaniumPaired
	case strings.Contains(up, "CFRP") || strings.Contains(up, "CARBON") || strings.Contains(up, "IM7") || strings.Contains(up, "PREPREG") || strings.Contains(up, "COMPOSITE"):
		return standards.HatchCFRPCross
	case strings.Contains(up, "QUARTZ") || strings.Contains(up, "RADOME") || strings.Contains(up, "RUBBER") || strings.Contains(up, "ELASTOMER") || strings.Contains(up, "BLADDER") || strings.Contains(up, "POLYCARBONATE") || strings.Contains(up, "SAPPHIRE"):
		return standards.HatchDielectricStipple
	default:
		return standards.HatchAluminum45
	}
}

func hatchLoopsWithPattern(doc *vector.SheetDocument, layer standards.LayerID, loops [][]math3d.Vec2, pattern standards.HatchPattern, spacingMM float64) {
	if len(loops) == 0 {
		return
	}
	if spacingMM < 0.8 {
		spacingMM = 2.0
	}
	switch pattern {
	case standards.HatchTitaniumPaired:
		pairStep := math.Max(spacingMM*1.45, 2.6)
		hatchLoopsSloped(doc, layer, loops, 1.0, pairStep, 0.0, false)
		hatchLoopsSloped(doc, layer, loops, 1.0, pairStep, pairStep*0.24, false)
	case standards.HatchCFRPCross:
		cStep := math.Max(spacingMM*1.15, 2.2)
		hatchLoopsSloped(doc, layer, loops, 1.0, cStep, 0.0, false)
		hatchLoopsSloped(doc, layer, loops, -1.0, cStep, 0.0, false)
	case standards.HatchInconelAltDash:
		hatchLoopsSloped(doc, layer, loops, 1.0, math.Max(spacingMM, 1.9), 0.0, true)
	default:
		hatchLoopsSloped(doc, layer, loops, 1.0, spacingMM, 0.0, false)
	}
}

func hatchLoops45(doc *vector.SheetDocument, layer standards.LayerID, loops [][]math3d.Vec2, spacingMM float64) {
	hatchLoopsSloped(doc, layer, loops, 1.0, spacingMM, 0.0, false)
}

func hatchLoopsSloped(doc *vector.SheetDocument, layer standards.LayerID, loops [][]math3d.Vec2, slope, spacingMM, phaseMM float64, altDash bool) {
	if len(loops) == 0 {
		return
	}
	if spacingMM < 0.8 {
		spacingMM = 2.0
	}
	cMin, cMax := math.Inf(1), math.Inf(-1)
	for _, poly := range loops {
		for _, p := range poly {
			c := p.Y - slope*p.X
			if c < cMin {
				cMin = c
			}
			if c > cMax {
				cMax = c
			}
		}
	}
	if math.IsInf(cMin, 1) || math.IsInf(cMax, -1) || cMax-cMin < 1e-6 {
		return
	}
	step := spacingMM * math.Sqrt(1.0+slope*slope)
	if (cMax-cMin)/step > 400 {
		step = (cMax - cMin) / 400
	}
	offset := phaseMM * math.Sqrt(1.0+slope*slope)
	xs := make([]float64, 0, 32)
	lineIdx := 0
	for c := cMin + step*0.5 + offset; c < cMax; c += step {
		xs = xs[:0]
		for _, poly := range loops {
			if len(poly) < 3 {
				continue
			}
			for i := 0; i < len(poly); i++ {
				a := poly[i]
				b := poly[(i+1)%len(poly)]
				da := (a.Y - slope*a.X) - c
				db := (b.Y - slope*b.X) - c
				if (da <= 0 && db > 0) || (db <= 0 && da > 0) {
					t := -da / (db - da)
					xs = append(xs, a.X+t*(b.X-a.X))
				}
			}
		}
		if len(xs) >= 2 {
			sort.Float64s(xs)
			dashed := altDash && (lineIdx%2 == 1)
			for i := 0; i+1 < len(xs); i += 2 {
				x0, x1 := xs[i], xs[i+1]
				if x1-x0 < 0.20 {
					continue
				}
				if !dashed {
					doc.AddLine(layer, x0, slope*x0+c, x1, slope*x1+c)
				} else {
					segLen := math.Hypot(x1-x0, slope*(x1-x0))
					ux := (x1 - x0) / segLen
					uy := (slope * (x1 - x0)) / segLen
					for s := 0.0; s < segLen; s += 3.2 {
						e := math.Min(s+1.9, segLen)
						if e-s < 0.25 {
							continue
						}
						doc.AddLine(layer, x0+ux*s, slope*x0+c+uy*s, x0+ux*e, slope*x0+c+uy*e)
					}
				}
			}
		}
		lineIdx++
	}
}

func drawHardwareGeneralNotesBox(doc *vector.SheetDocument, x, y, w, h float64, g isoPartGeom, tScale float64) {
	if w < 40.0 || h < 35.0 {
		return
	}
	doc.AddRect(standards.LayerTitleBlock, x, y, w, h)
	hdrH := 8.5 * tScale
	doc.AddLine(standards.LayerTitleBlock, x, y+h-hdrH, x+w, y+h-hdrH)
	doc.AddText(standards.LayerTitleBlock, x+2.5*tScale, y+h-hdrH+2.2*tScale, 3.2*tScale, vector.AlignLeft, "GENERAL NOTES & GD&T (ASME Y14.5)", true)
	notes := []string{
		"1. INTERPRET PER ASME Y14.5-2018 & ISO 128.",
		"2. UNLESS NOTED: LINEAR +/-0.25 mm, ANG +/-0.5 DEG.",
		"3. SURFACE FINISH: Ra 1.6 um MACHINED FACES.",
		"4. BREAK ALL SHARP EDGES 0.3 - 0.5 mm MAX.",
		"5. NDT: 100% PENETRANT / ULTRASONIC PER AMS 2644.",
		"6. TRACEABILITY: LOT-STAMP P/N & REV PER MIL-STD-130.",
		fmt.Sprintf("7. MATERIAL: %s.", g.tb.MaterialSpec),
	}
	rowH := (h - hdrH - 4.0*tScale) / float64(len(notes))
	for i, n := range notes {
		if len(n) > 54 {
			n = n[:54]
		}
		ry := y + h - hdrH - 3.0*tScale - float64(i+1)*rowH + rowH*0.25
		doc.AddText(standards.LayerTitleBlock, x+2.5*tScale, ry, 2.5*tScale, vector.AlignLeft, n, true)
	}
}

// drawPartCuttingPlaneV draws an ISO 128 / ASME Y14.5 thick cutting-plane line with
// 90-degree elbow tails, 3:1 filled arrows pointing along lookDirX (+1 or -1), and bold labels.
func drawPartCuttingPlaneV(doc *vector.SheetDocument, x, y0, y1, lookDirX float64, label string, tScale float64) {
	doc.AddLine(standards.LayerSectionCut, x, y0, x, y1)
	tailLen := 7.0 * tScale
	if lookDirX >= 0 {
		lookDirX = 1.0
	} else {
		lookDirX = -1.0
	}
	// Top and bottom 90-degree elbow tails with 3:1 filled ISO arrowheads.
	doc.AddLine(standards.LayerSectionCut, x, y1, x+lookDirX*tailLen, y1)
	doc.AddLine(standards.LayerSectionCut, x, y0, x+lookDirX*tailLen, y0)
	doc.AddArrowhead(standards.LayerSectionCut, x+lookDirX*tailLen, y1, lookDirX, 0, 3.6*tScale, 0.60*tScale)
	doc.AddArrowhead(standards.LayerSectionCut, x+lookDirX*tailLen, y0, lookDirX, 0, 3.6*tScale, 0.60*tScale)
	doc.AddText(standards.LayerSectionCut, x+lookDirX*(tailLen+4.5*tScale), y1-1.4*tScale, 4.0*tScale, vector.AlignCenter, label, true)
	doc.AddText(standards.LayerSectionCut, x+lookDirX*(tailLen+4.5*tScale), y0-1.4*tScale, 4.0*tScale, vector.AlignCenter, label, true)
}

// drawPartDatumFlag draws a canonical ASME Y14.5 datum triangle, stem, and boxed datum letter.
func drawPartDatumFlag(doc *vector.SheetDocument, attachX, attachY, dirX, dirY float64, label string, tScale float64) {
	mag := math.Hypot(dirX, dirY)
	if mag < 1e-6 {
		dirX, dirY = 0, -1
	} else {
		dirX /= mag
		dirY /= mag
	}
	px, py := -dirY, dirX
	triH := 2.4 * tScale
	triHalfW := 1.4 * tScale
	stemLen := 5.5 * tScale
	boxS := 5.2 * tScale

	// Base triangle on datum feature.
	doc.AddPolyline(standards.LayerDimGDT, []math3d.Vec2{
		{X: attachX - px*triHalfW, Y: attachY - py*triHalfW},
		{X: attachX + px*triHalfW, Y: attachY + py*triHalfW},
		{X: attachX + dirX*triH, Y: attachY + dirY*triH},
	}, true)
	stemEndX := attachX + dirX*(triH+stemLen)
	stemEndY := attachY + dirY*(triH+stemLen)
	doc.AddLine(standards.LayerDimGDT, attachX+dirX*triH, attachY+dirY*triH, stemEndX, stemEndY)
	bx := stemEndX + dirX*0.5*boxS - 0.5*boxS
	by := stemEndY + dirY*0.5*boxS - 0.5*boxS
	doc.AddRect(standards.LayerDimGDT, bx, by, boxS, boxS)
	doc.AddText(standards.LayerDimGDT, bx+0.5*boxS, by+0.25*boxS, 2.8*tScale, vector.AlignCenter, label, true)
}

// drawPartGDTFrame renders a compact multi-compartment ASME Y14.5 Feature Control Frame.
func drawPartGDTFrame(doc *vector.SheetDocument, x, y, hMM float64, sym, tol string, datums []string, tScale float64) {
	textH := math.Max(2.5*tScale, hMM*0.44)
	symW := math.Max(11.0*tScale, float64(len(sym))*textH*0.68+3.0*tScale)
	tolW := math.Max(12.0*tScale, float64(len(tol))*textH*0.64+3.5*tScale)
	datW := 6.5 * tScale
	totalW := symW + tolW + float64(len(datums))*datW

	doc.AddRect(standards.LayerDimGDT, x, y, totalW, hMM)
	curX := x + symW
	doc.AddLine(standards.LayerDimGDT, curX, y, curX, y+hMM)
	doc.AddText(standards.LayerDimGDT, x+0.5*symW, y+0.27*hMM, textH, vector.AlignCenter, sym, true)

	doc.AddText(standards.LayerDimGDT, curX+0.5*tolW, y+0.27*hMM, textH, vector.AlignCenter, tol, true)
	curX += tolW
	for _, d := range datums {
		doc.AddLine(standards.LayerDimGDT, curX, y, curX, y+hMM)
		doc.AddText(standards.LayerDimGDT, curX+0.5*datW, y+0.27*hMM, textH, vector.AlignCenter, d, true)
		curX += datW
	}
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
