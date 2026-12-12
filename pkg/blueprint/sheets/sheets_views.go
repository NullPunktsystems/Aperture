package sheets

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type gaSheetCtx struct {
	m   *model.AircraftModel
	doc *vector.SheetDocument
	occ *layout.OccupancyIndex

	tScale, dimH, titleH, lblH float64
	y0, y1, drawH              float64
	leftX0, leftX1             float64
	rightX0, rightX1, rightW   float64
	topZoneY0                  float64
	sideZoneY0, sideZoneY1     float64
	frontZoneY0, frontZoneY1   float64
	viewLeftX                  float64
	topCenterY, sideCenterY    float64
	mmPerM, frontMMPerM        float64

	minX, maxX, minY, maxY, minZ, maxZ float64
	lengthM, spanM, heightM, midZ      float64
	fusMinX, fusMaxX                   float64
	fFrac, rFrac                       float64
	prefix                             string

	fusSamples      [][]gaFusSample
	wingSides       [][]gaWingSide
	primaryFusIdx   int
	primSamps       []gaFusSample
	mainWing        *model.WingSpec
	mainWingIdx     int
	hasCanard       bool
	hasVTail        bool
	hasForwardSweep bool
	canardPtTop     math3d.Vec2
	vtailPtTop      math3d.Vec2
	tailSpanM       float64
	tailXMid        float64
	cutStationsM    []float64
	dimLenY         float64
	minCutLabelY    float64
	clB, wlA, cgPt  math3d.Vec2
	cgX, npX        float64
	feasMetrics     sheetFeasibilityMetrics

	mapTop    func(xM, yM float64) math3d.Vec2
	mapSide   func(xM, zM float64) math3d.Vec2
	mapFront  func(yM, zM float64) math3d.Vec2
	mapAft    func(yM, zM float64) math3d.Vec2
	recordHit func(partID, partName, partNum, category, sheetID string, pts []math3d.Vec2)
}

func drawGAFrontAndAftViews(c *gaSheetCtx) {
	m := c.m
	doc := c.doc
	tScale := c.tScale
	frontMMPerM := c.frontMMPerM

	// =========================================================================
	// VIEW 3: FRONT VIEW (BL / WL) & VIEW 4: AFT VIEW (NOZZLES / BL-WL)
	// WITH TRUE DEPTH-ORDERED 2D POLYGON OCCLUSION (ZERO BLEED-THROUGH NOZZLES)
	// =========================================================================
	// Vertical separator hairline between Front View and Aft View.
	doc.AddLine(standards.LayerHatch, c.rightX0+c.rightW*0.50, c.frontZoneY0+4.0*tScale, c.rightX0+c.rightW*0.50, c.frontZoneY1-4.0*tScale)

	// Shared crosshairs for Front View & Aft View.
	fCL0 := c.mapFront(0, c.minZ-0.12*c.heightM)
	fCL1 := c.mapFront(0, c.maxZ+0.12*c.heightM)
	doc.AddLine(standards.LayerCenterline, fCL0.X, fCL0.Y, fCL1.X, fCL1.Y)
	fWL0 := c.mapFront(c.minY-0.06*c.spanM, 0)
	fWL1 := c.mapFront(c.maxY+0.06*c.spanM, 0)
	doc.AddLine(standards.LayerCenterline, fWL0.X, fWL0.Y, fWL1.X, fWL1.Y)

	aCL0 := c.mapAft(0, c.minZ-0.12*c.heightM)
	aCL1 := c.mapAft(0, c.maxZ+0.12*c.heightM)
	doc.AddLine(standards.LayerCenterline, aCL0.X, aCL0.Y, aCL1.X, aCL1.Y)
	aWL0 := c.mapAft(c.minY-0.06*c.spanM, 0)
	aWL1 := c.mapAft(c.maxY+0.06*c.spanM, 0)
	doc.AddLine(standards.LayerCenterline, aWL0.X, aWL0.Y, aWL1.X, aWL1.Y)

	// Build primary fuselage & canopy 2D occlusion polygons in Front View & Aft View.
	var frontFusBlockers [][]math3d.Vec2
	var aftFusBlockers [][]math3d.Vec2
	var primFrontMaxSample gaFusSample
	var primFrontMaxFound bool
	var primOriginY float64
	for fi, f := range m.Geometry.Fuselages {
		samps := c.fusSamples[fi]
		if len(samps) == 0 {
			continue
		}
		best := samps[0]
		bestArea := -1.0
		for _, sp := range samps {
			a := (sp.yMax - sp.yMin) * (sp.zMax - sp.zMin)
			if a > bestArea {
				bestArea = a
				best = sp
			}
		}
		if len(best.pts) < 3 {
			continue
		}
		oy := finiteOr(f.OriginCAD.Y, 0)
		fPoly := make([]math3d.Vec2, len(best.pts))
		aPoly := make([]math3d.Vec2, len(best.pts))
		for i, p := range best.pts {
			fPoly[i] = c.mapFront(oy+p.X, best.zc+p.Y)
			aPoly[i] = c.mapAft(oy+p.X, best.zc+p.Y)
		}
		if !f.IsCanopy() {
			frontFusBlockers = append(frontFusBlockers, fPoly)
			aftFusBlockers = append(aftFusBlockers, aPoly)
			if fi == c.primaryFusIdx {
				primFrontMaxSample = best
				primFrontMaxFound = true
				primOriginY = oy
			}
		}
	}

	// Front & Aft View wings, canards, and tails — clipped against cumulative fuselage occlusion polygons!
	for wi, w := range m.Geometry.Wings {
		sheetID := WingPartSheetID(wi, w)
		partNum := fmt.Sprintf("%s-WNG%02d", c.prefix, wi+1)
		cat := "wing"
		if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
			cat = "tail"
		}
		for _, sd := range c.wingSides[wi] {
			if len(sd.stations) < 2 {
				continue
			}
			fPoly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			aPoly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				halfT := 0.5 * st.thickRatio * st.chord
				nx := -sd.sign * math.Sin(st.dihedral)
				nz := math.Cos(st.dihedral)
				fPoly = append(fPoly, c.mapFront(st.le.Y+nx*halfT, st.le.Z+nz*halfT))
				aPoly = append(aPoly, c.mapAft(st.le.Y+nx*halfT, st.le.Z+nz*halfT))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				st := sd.stations[j]
				halfT := 0.5 * st.thickRatio * st.chord
				nx := -sd.sign * math.Sin(st.dihedral)
				nz := math.Cos(st.dihedral)
				fPoly = append(fPoly, c.mapFront(st.le.Y-nx*halfT, st.le.Z-nz*halfT))
				aPoly = append(aPoly, c.mapAft(st.le.Y-nx*halfT, st.le.Z-nz*halfT))
			}
			addHLRClippedPolyline(doc, fPoly, true, frontFusBlockers, standards.LayerOMLVisible, "")
			addHLRClippedPolyline(doc, aPoly, true, aftFusBlockers, standards.LayerOMLVisible, "")
			c.recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, fPoly)
		}
	}

	// Draw Front & Aft fuselage + canopy OML silhouettes (canopy clipped outside fuselage body).
	for fi, f := range m.Geometry.Fuselages {
		samps := c.fusSamples[fi]
		if len(samps) == 0 {
			continue
		}
		best := samps[0]
		bestArea := -1.0
		for _, sp := range samps {
			a := (sp.yMax - sp.yMin) * (sp.zMax - sp.zMin)
			if a > bestArea {
				bestArea = a
				best = sp
			}
		}
		if len(best.pts) < 3 {
			continue
		}
		oy := finiteOr(f.OriginCAD.Y, 0)
		fPoly := make([]math3d.Vec2, len(best.pts))
		aPoly := make([]math3d.Vec2, len(best.pts))
		for i, p := range best.pts {
			fPoly[i] = c.mapFront(oy+p.X, best.zc+p.Y)
			aPoly[i] = c.mapAft(oy+p.X, best.zc+p.Y)
		}
		if f.IsCanopy() {
			addHLRClippedPolyline(doc, fPoly, !best.open, frontFusBlockers, standards.LayerOMLVisible, "")
			addHLRClippedPolyline(doc, aPoly, !best.open, aftFusBlockers, standards.LayerOMLVisible, "")
			// Canopy windshield arch bow + HUD glass combiner inside Front View canopy.
			cCenter := c.mapFront(oy, best.zc)
			cH := (best.zMax - best.zc) * frontMMPerM
			cW := 0.5 * (best.yMax - best.yMin) * frontMMPerM
			if cH > 2.0*tScale && cW > 2.0*tScale {
				doc.AddArc(standards.LayerIMLVisible, cCenter.X, cCenter.Y, math.Min(cW, cH)*0.72, 0.25*math.Pi, 0.75*math.Pi)
				// HUD combiner trapezoid.
				doc.AddRect(standards.LayerIMLVisible, cCenter.X-cW*0.26, cCenter.Y+cH*0.18, cW*0.52, cH*0.36)
			}
		} else {
			doc.AddPolyline(standards.LayerOMLVisible, fPoly, !best.open)
			doc.AddPolyline(standards.LayerOMLVisible, aPoly, !best.open)
		}
		partNum := fmt.Sprintf("%s-FUS%02d", c.prefix, fi+1)
		cat := "fuselage"
		if f.IsCanopy() {
			cat = "canopy"
		}
		c.recordHit(nonEmpty(f.ID, fmt.Sprintf("FUS_%d", fi+1)), nonEmpty(f.Name, f.ID), partNum, cat, FuselagePartSheetID(fi, f), fPoly)
	}

	// Front View forward fuselage details (nose radome seam, EOTS chin window, ventral IWB & gear doors,
	// and forward intake openings with concentric fan/compressor spinner rings — NEVER aft nozzles!).
	if primFrontMaxFound {
		fw := (primFrontMaxSample.yMax - primFrontMaxSample.yMin) * frontMMPerM
		fh := (primFrontMaxSample.zMax - primFrontMaxSample.zMin) * frontMMPerM
		fc := c.mapFront(primOriginY, primFrontMaxSample.zc)
		// Forward nose radome concentric contour (solid forward bulkhead).
		radR := math.Min(fw, fh) * 0.24
		if radR > 1.8*tScale {
			doc.AddCircle(standards.LayerIMLVisible, fc.X, fc.Y, radR)
			doc.AddCircle(standards.LayerIMLVisible, fc.X, fc.Y, radR*0.25)
		}
		if isMilitaryFighterModel(m) {
			// EOTS chin sensor diamond bezel & ventral weapons bay / gear door seams.
			eotsY := fc.Y - fh*0.36
			eotsW := math.Max(1.8*tScale, fw*0.12)
			eotsH := math.Max(1.4*tScale, fh*0.09)
			doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
				{X: fc.X, Y: eotsY + eotsH},
				{X: fc.X + eotsW, Y: eotsY},
				{X: fc.X, Y: eotsY - eotsH},
				{X: fc.X - eotsW, Y: eotsY},
			}, true)
			// Ventral weapons bay / main gear door seam lines.
			doc.AddLine(standards.LayerIMLVisible, fc.X-fw*0.24, fc.Y-fh*0.46, fc.X-fw*0.24, fc.Y-fh*0.26)
			doc.AddLine(standards.LayerIMLVisible, fc.X+fw*0.24, fc.Y-fh*0.46, fc.X+fw*0.24, fc.Y-fh*0.26)
			doc.AddLine(standards.LayerIMLVisible, fc.X-fw*0.24, fc.Y-fh*0.34, fc.X+fw*0.24, fc.Y-fh*0.34)
		}
	}

	// Front-view forward nacelle intake openings (clipped so only exterior/forward mouths render;
	// concentric compressor spinner rings + radial fan blades inside open intakes).
	for _, nac := range m.Geometry.Nacelles {
		// Skip pure aft exhaust shrouds in Front View (depth occlusion behind fuselage).
		if nac.OriginCAD.X > c.minX+0.68*c.lengthM && math.Abs(nac.OriginCAD.Y) < 0.35*c.spanM {
			continue
		}
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		r := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5)) * frontMMPerM
		for _, y := range ys {
			pt := c.mapFront(y, nac.OriginCAD.Z)
			// If intake is strictly inside the solid fuselage nose centerline, skip to prevent bleed-through.
			if math.Abs(y) < 0.12 && pointInAnyPoly2D(pt, frontFusBlockers) {
				continue
			}
			doc.AddCircle(standards.LayerOMLVisible, pt.X, pt.Y, r)
			doc.AddCircle(standards.LayerIMLVisible, pt.X, pt.Y, r*0.80)
			doc.AddCircle(standards.LayerIMLVisible, pt.X, pt.Y, r*0.28)
			// Radial fan/IGV blades inside open intake mouth.
			for k := 0; k < 8; k++ {
				ang := float64(k) * math.Pi / 4.0
				doc.AddLine(standards.LayerIMLVisible,
					pt.X+r*0.28*math.Cos(ang), pt.Y+r*0.28*math.Sin(ang),
					pt.X+r*0.80*math.Cos(ang), pt.Y+r*0.80*math.Sin(ang))
			}
		}
	}
	for _, st := range m.Geometry.Stores {
		ys := []float64{finiteOr(st.MountCAD.Y, 0)}
		if st.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		r := 0.5 * math.Max(0.05, finiteOr(st.Diameter, 0.2)) * frontMMPerM
		for _, y := range ys {
			pt := c.mapFront(y, st.MountCAD.Z)
			doc.AddCircle(standards.LayerIMLVisible, pt.X, pt.Y, r)
		}
	}

	// Aft View exhaust nozzles (twin or single concentric afterburner flameholder rings + radial petals).
	// Determined from Propulsion count / Hardware engines / Nacelles, placed strictly on the aft face.
	drewAftNozzle := false
	for _, pr := range m.Propulsion {
		nozR := math.Min(0.42, 0.042*c.lengthM) * frontMMPerM
		if nozR < 3.0*tScale {
			nozR = 3.0 * tScale
		}
		cnt := pr.Count
		if cnt <= 0 {
			cnt = 1
		}
		ys := []float64{finiteOr(pr.ThrustPointCAD.Y, 0)}
		if cnt >= 2 && math.Abs(ys[0]) < 0.05 {
			sepM := math.Max(0.44, 0.046*c.lengthM)
			ys = []float64{-sepM, sepM}
		} else if cnt >= 2 && math.Abs(ys[0]) >= 0.05 {
			ys = []float64{ys[0], -ys[0]}
		}
		zNoz := finiteOr(pr.ThrustPointCAD.Z, c.midZ)
		for _, y := range ys {
			pt := c.mapAft(y, zNoz)
			drawAftNozzleRings(doc, pt.X, pt.Y, nozR)
			drewAftNozzle = true
		}
	}
	if !drewAftNozzle && primFrontMaxFound {
		aftSamp := c.primSamps[len(c.primSamps)-1]
		nozR := math.Max(3.0*tScale, 0.28*(aftSamp.yMax-aftSamp.yMin)*frontMMPerM)
		pt := c.mapAft(primOriginY, aftSamp.zc)
		drawAftNozzleRings(doc, pt.X, pt.Y, nozR)
	}
}

func drawGACrossSectionsAndAirfoils(c *gaSheetCtx) {
	m := c.m
	doc := c.doc
	tScale := c.tScale

	// =========================================================================
	// TRUE MULTI-BODY CROSS-SECTIONS (1-1 .. 6-6) & WING AIRFOILS (A-A .. C-C)
	// =========================================================================
	secZoneY1 := c.y0 + c.drawH*0.615
	secZoneY0 := c.y0 + 193.0*tScale
	secZoneW := c.rightX1 - c.rightX0
	secZoneH := math.Max(96.0*tScale, secZoneY1-secZoneY0)

	// Slice ALL bodies (primary fuselage, bubble canopy, twin nacelles, dorsal spines,
	// and wing/canard/V-tail root stubs) at the exact 6 station cuts.
	slices := make([]gaMultiBodySlice, len(c.cutStationsM))
	maxHalfYM := 0.25
	maxHeightZM := 0.25
	zCenterSum, zCenterCnt := 0.0, 0.0
	for idx, xM := range c.cutStationsM {
		sl := sliceAllBodiesAtStationX(m, c.fusSamples, c.wingSides, xM)
		slices[idx] = sl
		if sl.hasBody {
			maxHalfYM = math.Max(maxHalfYM, math.Max(math.Abs(sl.minY), math.Abs(sl.maxY)))
			maxHeightZM = math.Max(maxHeightZM, sl.maxZ-sl.minZ)
			zCenterSum += 0.5 * (sl.minZ + sl.maxZ)
			zCenterCnt++
		}
	}
	sharedMidZ := c.midZ
	if zCenterCnt > 0 {
		sharedMidZ = zCenterSum / zCenterCnt
	}

	fusGridTop := secZoneY1 - 6.5*tScale
	fusGridH := secZoneH * 0.52
	cellW := secZoneW / 3.0
	cellH := fusGridH / 2.0

	// Select ONE shared clean engineering scale across all 6 stations so section sizes
	// correspond 1:1 to true aircraft proportions (including twin nacelles and canopy).
	availCellW := cellW - 10.0*tScale
	availCellH := cellH - 15.0*tScale
	reqCS := math.Min(availCellW/(2.0*(maxHalfYM+0.35)*1000.0), availCellH/((maxHeightZM+0.20)*1000.0))
	csScales := []float64{
		0.1, 1.0 / 15.0, 0.05, 0.04, 1.0 / 30.0, 1.0 / 35.0, 0.025, 1.0 / 45.0,
		0.02, 1.0 / 60.0, 1.0 / 75.0, 0.01, 1.0 / 125.0, 1.0 / 150.0, 0.005,
	}
	csScale := csScales[len(csScales)-1]
	for _, sc := range csScales {
		if sc <= reqCS {
			csScale = sc
			break
		}
	}
	csMMPerM := csScale * 1000.0

	doc.AddText(standards.LayerDimGDT, c.rightX0, secZoneY1-1.0*tScale, 3.8*tScale, vector.AlignLeft,
		fmt.Sprintf("FUSELAGE & NACELLE CROSS-SECTIONS (1-1 .. 6-6)  [SCALE %s]", formatGAScale(csScale)), true)
	doc.AddText(standards.LayerDimGDT, c.rightX0, secZoneY1-4.8*tScale, 2.2*tScale, vector.AlignLeft,
		"HATCH KEY:  [/] 7050-T7451 AL   [//] TI-6AL-4V   [X] IM7/8552 CFRP   [- -] INCONEL 718   [::] QUARTZ RADOME", true)

	secMaterials := []struct {
		pattern standards.HatchPattern
		tag     string
		sysNote string
	}{
		{standards.HatchDielectricStipple, "QUARTZ/EPOXY", "P:PAO COOL | S:1553B"},
		{standards.HatchAluminum45, "7050-T7451 AL", "P:ECS Ø64 | S:OBOGS"},
		{standards.HatchCFRPCross, "IM7/8552 CFRP", "P:HYD A 5K | S:FUEL+270V"},
		{standards.HatchTitaniumPaired, "TI-6AL-4V", "P:EHA/HYD | S:XFER+BUS"},
		{standards.HatchInconelAltDash, "INCONEL 718", "P:BLEED/FIRE | S:BOOST"},
		{standards.HatchTitaniumPaired, "TI-6AL-4V", "P:APU DUCT | S:TAIL EHA"},
	}

	for idx, sl := range slices {
		row := idx / 3
		col := idx % 3
		cx := c.rightX0 + (float64(col)+0.5)*cellW
		cellBot := fusGridTop - float64(row+1)*cellH
		cy := cellBot + 11.5*tScale + (cellH-13.5*tScale)*0.5

		// Crosshairs (BL 0 vertical, WL 0 horizontal).
		halfCrossX := math.Min(cellW*0.44, (maxHalfYM+0.35)*csMMPerM+3.0*tScale)
		halfCrossY := math.Min((cellH-14.0*tScale)*0.48, 0.5*maxHeightZM*csMMPerM+3.0*tScale)
		wl0Y := cy + (0.0-sharedMidZ)*csMMPerM
		if wl0Y < cellBot+10.5*tScale || wl0Y > fusGridTop-float64(row)*cellH-2.0*tScale {
			wl0Y = cy
		}
		doc.AddLine(standards.LayerCenterline, cx-halfCrossX, wl0Y, cx+halfCrossX, wl0Y)
		doc.AddLine(standards.LayerCenterline, cx, cy-halfCrossY, cx, cy+halfCrossY)

		sm := secMaterials[idx%len(secMaterials)]
		for cIdx, ct := range sl.contours {
			if len(ct.ptsM) < 2 {
				continue
			}
			pts := make([]math3d.Vec2, len(ct.ptsM))
			for k, p := range ct.ptsM {
				pts[k] = math3d.Vec2{
					X: cx + p.X*csMMPerM,
					Y: cy + (p.Y-sharedMidZ)*csMMPerM,
				}
			}
			var inPts []math3d.Vec2
			if len(ct.innerPtsM) >= 3 {
				inPts = make([]math3d.Vec2, len(ct.innerPtsM))
				for k, p := range ct.innerPtsM {
					inPts[k] = math3d.Vec2{
						X: cx + p.X*csMMPerM,
						Y: cy + (p.Y-sharedMidZ)*csMMPerM,
					}
				}
				if ct.closed && len(pts) >= 3 {
					pat := sm.pattern
					if cIdx > 0 {
						pat = standards.HatchTitaniumPaired
					}
					addAnnularMaterialHatch(doc, pts, inPts, pat, 1.8*tScale)
				}
			}
			doc.AddPolyline(standards.LayerOMLVisible, pts, ct.closed)
			if len(inPts) >= 3 {
				doc.AddPolyline(standards.LayerIMLVisible, inPts, ct.closed)
			}
		}

		// Draw realistic asymmetric internal systems routing (hydraulics, fuel lines,
		// 270VDC/1553B wire bundles, avionics racks, ECS ducts) inside the primary cavity.
		if sl.hasBody {
			bodyW := (sl.maxY - sl.minY) * csMMPerM
			bodyH := (sl.maxZ - sl.minZ) * csMMPerM
			bodyMidX := cx + 0.5*(sl.minY+sl.maxY)*csMMPerM
			bodyMidY := cy + (0.5*(sl.minZ+sl.maxZ)-sharedMidZ)*csMMPerM
			drawAsymmetricInternalSystems(doc, bodyMidX, bodyMidY, bodyW*0.62, bodyH*0.56, idx, tScale)
		}

		// Two-line crisp section caption: Station + material + asymmetric routing tag.
		secLine1 := fmt.Sprintf("SEC %d-%d  FS %.0f  [%s]", idx+1, idx+1, sl.xM*1000.0, sm.tag)
		doc.AddText(standards.LayerDimGDT, cx, cellBot+5.4*tScale, 2.5*tScale, vector.AlignCenter, secLine1, true)
		if sl.hasBody {
			envW := (sl.maxY - sl.minY) * 1000.0
			envH := (sl.maxZ - sl.minZ) * 1000.0
			secLine2 := fmt.Sprintf("%.0fx%.0f mm | %s", envW, envH, sm.sysNote)
			doc.AddText(standards.LayerDimGDT, cx, cellBot+1.6*tScale, 2.2*tScale, vector.AlignCenter, secLine2, true)
		}
	}

	// Wing Airfoil Sections Row (A-A, B-B, C-C) at exact Top Planform cut stations with true t/c,
	// chord line, mean camber line, incidence reference, 22%/68% spars, GD&T Profile FCF & Ra 1.6 finish.
	afRowTop := fusGridTop - fusGridH - 13.5*tScale
	doc.AddText(standards.LayerDimGDT, c.rightX0, afRowTop, 4.0*tScale, vector.AlignLeft, "WING AIRFOIL SECTIONS (A-A .. C-C)", true)
	doc.AddFeatureControlFrame(c.rightX0+118.0*tScale, afRowTop-0.8*tScale, 5.4*tScale, standards.FeatureControlFrame{
		Symbol:      standards.GDTProfileLine,
		ToleranceMM: 0.20,
		Datums:      []standards.DatumRef{{Label: "A"}},
	})
	doc.AddSurfaceFinish(c.rightX0+168.0*tScale, afRowTop-0.4*tScale, 4.6*tScale, standards.SurfaceFinish{
		RaMicron:      1.6,
		MachiningReqd: true,
	})
	afCellH := math.Max(22.0*tScale, afRowTop-secZoneY0-5.0*tScale)
	afLabels := []string{"A-A ROOT", "B-B MID", "C-C TIP"}
	afEtas := []float64{0.00, 0.50, 1.00}
	var wingStations []wingStationMetrics
	if c.mainWing != nil {
		wingStations = evaluateWingStations(*c.mainWing, c.fFrac, c.rFrac)
	}
	for k := 0; k < 3; k++ {
		cx0 := c.rightX0 + float64(k)*cellW + 6.0*tScale
		afW := cellW - 12.0*tScale
		cy := secZoneY0 + 10.5*tScale + (afCellH-12.0*tScale)*0.52
		st := interpolateWingStation(wingStations, afEtas[k])
		afSec := sampleAirfoilSection(st.airfoilSpec)
		ptsU := make([]math3d.Vec2, len(afSec.Upper))
		ptsL := make([]math3d.Vec2, len(afSec.Lower))
		for i, p := range afSec.Upper {
			ptsU[i] = math3d.Vec2{X: cx0 + p.X*afW, Y: cy + p.Y*afW}
		}
		for i, p := range afSec.Lower {
			ptsL[i] = math3d.Vec2{X: cx0 + p.X*afW, Y: cy + p.Y*afW}
		}
		// Thin chain-dot chord line extending past LE and TE.
		doc.AddLine(standards.LayerCenterline, cx0-3.0*tScale, cy, cx0+afW+3.0*tScale, cy)
		// Thin dashed mean camber line (0.5 * (z_up + z_lo)) across chord.
		camberPts := make([]math3d.Vec2, 0, 21)
		for sIdx := 0; sIdx <= 20; sIdx++ {
			xc := float64(sIdx) / 20.0
			zu, zl := airfoilThicknessAtX(afSec, xc)
			camberPts = append(camberPts, math3d.Vec2{X: cx0 + xc*afW, Y: cy + 0.5*(zu+zl)*afW})
		}
		doc.AddPolyline(standards.LayerHidden, camberPts, false)
		// Thick OML airfoil profile.
		doc.AddPolyline(standards.LayerOMLVisible, ptsU, false)
		doc.AddPolyline(standards.LayerOMLVisible, ptsL, false)
		// Vertical front-spar (22%c) and rear-spar (68%c) web lines in LayerIMLVisible.
		const afFrontSpar, afRearSpar = 0.22, 0.68
		fu, fl := airfoilThicknessAtX(afSec, afFrontSpar)
		ru, rl := airfoilThicknessAtX(afSec, afRearSpar)
		doc.AddLine(standards.LayerIMLVisible, cx0+afFrontSpar*afW, cy+fl*afW, cx0+afFrontSpar*afW, cy+fu*afW)
		doc.AddLine(standards.LayerIMLVisible, cx0+afRearSpar*afW, cy+rl*afW, cx0+afRearSpar*afW, cy+ru*afW)

		blMM := st.spanYMM
		incDeg := st.twistDeg
		if c.mainWing != nil && c.mainWingIdx >= 0 && len(c.wingSides[c.mainWingIdx]) > 0 {
			le, te := interpGAWingStation(c.wingSides[c.mainWingIdx][0].stations, afEtas[k])
			blMM = math.Abs(0.5*(le.Y+te.Y)) * 1000.0
			incDeg = c.mainWing.Incidence*180.0/math.Pi + st.twistDeg
		}
		// Incidence / AoA reference tag above TE.
		doc.AddText(standards.LayerDimGDT, cx0+afW+1.5*tScale, cy+2.2*tScale, 2.3*tScale, vector.AlignRight,
			fmt.Sprintf("INC %+.1f°", incDeg), true)

		afName := strings.ToUpper(strings.TrimSpace(nonEmpty(st.airfoilCode, nonEmpty(st.airfoilSpec.Code, nonEmpty(st.airfoilSpec.Type, "NACA")))))
		if len(afName) > 12 {
			afName = afName[:12]
		}
		thickMM := st.chordMM * afSec.ThicknessRatio
		line1 := fmt.Sprintf("%s (%.0f mm)", afLabels[k], st.chordMM)
		line2 := fmt.Sprintf("BL %.0f | %s | t=%.0f (%.1f%%)", blMM, afName, thickMM, afSec.ThicknessRatio*100.0)
		l2H := 2.7 * tScale
		if maxW := cellW - 4.0*tScale; float64(len(line2))*l2H*0.65 > maxW {
			l2H = math.Max(2.2*tScale, maxW/(float64(len(line2))*0.65))
		}
		doc.AddText(standards.LayerDimGDT, cx0+0.5*afW, secZoneY0+5.2*tScale, 2.9*tScale, vector.AlignCenter, line1, true)
		doc.AddText(standards.LayerDimGDT, cx0+0.5*afW, secZoneY0+1.4*tScale, l2H, vector.AlignCenter, line2, true)
	}
}

func drawGADimensionsAndCallouts(c *gaSheetCtx) {
	m := c.m
	doc := c.doc
	occ := c.occ
	tScale := c.tScale
	dimH := c.dimH
	lblH := c.lblH

	// =========================================================================
	// REAL FEATURE-TIED DIMENSION CHAINS (3:1 ARROWHEADS + DATUM A/B/C + GD&T)
	// =========================================================================
	// 1. Overall Length above Top Planform (Datum A = FS 0 nose -> tail).
	noseTop := c.mapTop(c.minX, c.minY)
	tailTop := c.mapTop(c.maxX, c.minY)
	drawGALinearDimH(doc, noseTop.X, tailTop.X, math.Min(noseTop.Y, c.dimLenY-4.0*tScale), c.dimLenY, dimH, fmt.Sprintf("L = %.0f mm", c.lengthM*1000.0))

	// 1b. Feature-tied Datum A baseline dimension chain: FS 0 -> Cockpit/Canopy, FS 0 -> Wing Root LE, FS 0 -> Overall L.
	if c.mainWing != nil && c.mainWingIdx >= 0 && len(c.wingSides[c.mainWingIdx]) > 0 {
		wRootLE := c.wingSides[c.mainWingIdx][0].stations[0].le
		wRootPt := c.mapTop(wRootLE.X, wRootLE.Y)
		wingDimY := c.dimLenY - 8.5*tScale
		if wRootPt.X-noseTop.X > 18.0*tScale {
			drawGALinearDimH(doc, noseTop.X, wRootPt.X, math.Min(wRootPt.Y, wingDimY-3.0*tScale), wingDimY, 3.6*tScale,
				fmt.Sprintf("FS 0 - WING LE = %.0f mm", (wRootLE.X-c.minX)*1000.0))
		}
		// Attach a crisp GD&T Position Feature Control Frame leader directly to the Wing Root Datum,
		// placed cleanly to the left of the swept wing tip so it never touches upper callouts.
		fcfX := wRootPt.X - 58.0*tScale
		fcfY := c.dimLenY - 12.5*tScale
		if fcfX > c.leftX0+4.0*tScale && fcfY > c.topCenterY+10.0*tScale {
			doc.AddLine(standards.LayerDimGDT, wRootPt.X, wRootPt.Y, fcfX+46.0*tScale, fcfY+2.5*tScale)
			doc.AddArrowhead(standards.LayerDimGDT, wRootPt.X, wRootPt.Y, (fcfX+46.0*tScale)-wRootPt.X, (fcfY+2.5*tScale)-wRootPt.Y, 3.2, 0.52)
			doc.AddFeatureControlFrame(fcfX, fcfY, 4.8*tScale, standards.FeatureControlFrame{
				Symbol:       standards.GDTPosition,
				DiameterZone: true,
				ToleranceMM:  0.25,
				Modifier:     standards.ModMMC,
				Datums:       []standards.DatumRef{{Label: "A"}, {Label: "B"}, {Label: "C"}},
			})
		}
	}
	// Baseline sub-dimension from Datum A (FS 0) to Canopy / Cockpit Station when canopy exists.
	for _, f := range m.Geometry.Fuselages {
		if f.IsCanopy() && len(f.Sections) > 0 {
			canX := finiteOr(f.OriginCAD.X, 0) + finiteOr(f.Sections[0].StationX, 0)
			canPt := c.mapTop(canX, 0)
			canDimY := c.dimLenY - 16.0*tScale
			if canPt.X-noseTop.X > 20.0*tScale {
				drawGALinearDimH(doc, noseTop.X, canPt.X, math.Min(canPt.Y, canDimY-3.0*tScale), canDimY, 3.4*tScale,
					fmt.Sprintf("FS 0 - CANOPY = %.0f mm", (canX-c.minX)*1000.0))
			}
			break
		}
	}

	// Real ASME Y14.5 Datum Symbols: Datum A (FS 0 nose), Datum B (BL 0 CL), Datum C (WL 0).
	doc.AddDatumSymbolDirected(noseTop.X, c.dimLenY+2.0*tScale, 0, 1, 5.8*tScale, "A")
	doc.AddDatumSymbolDirected(c.clB.X, c.clB.Y, 1, 0, 5.8*tScale, "B")
	doc.AddDatumSymbolDirected(c.wlA.X, c.wlA.Y, 0, -1, 5.8*tScale, "C")

	// ASME Y14.5 GD&T Feature Control Frames on Sheet 1 GA.
	// OML Surface Profile tolerance on Top Planform upper right.
	doc.AddFeatureControlFrame(c.leftX1-62.0*tScale, c.y1-14.5*tScale, 5.8*tScale, standards.FeatureControlFrame{
		Symbol:      standards.GDTProfileSurface,
		ToleranceMM: 0.50,
		Datums:      []standards.DatumRef{{Label: "A"}, {Label: "B"}, {Label: "C"}},
	})
	// Wing/Engine Datum Position tolerance & Canopy Sill Flatness on Side Elevation header bar.
	doc.AddFeatureControlFrame(c.leftX1-96.0*tScale, c.sideZoneY1-5.0*tScale, 5.4*tScale, standards.FeatureControlFrame{
		Symbol:       standards.GDTPosition,
		DiameterZone: true,
		ToleranceMM:  0.25,
		Modifier:     standards.ModMMC,
		Datums:       []standards.DatumRef{{Label: "A"}, {Label: "B"}, {Label: "C"}},
	})
	doc.AddFeatureControlFrame(c.leftX1-30.0*tScale, c.sideZoneY1-5.0*tScale, 5.4*tScale, standards.FeatureControlFrame{
		Symbol:      standards.GDTFlatness,
		ToleranceMM: 0.15,
	})

	// 2. Overall Wingspan left of Top Planform.
	portTip := c.mapTop(c.minX, c.minY)
	stbdTip := c.mapTop(c.minX, c.maxY)
	dimSpanX := c.viewLeftX - 13.0*tScale
	drawGALinearDimV(doc, dimSpanX, stbdTip.Y, portTip.Y, c.viewLeftX-3.0*tScale, dimH, fmt.Sprintf("B = %.0f mm", c.spanM*1000.0))

	// 3. Tail Span right of Top Planform (when hstab/vtail exists).
	if c.tailSpanM > 0.2 {
		tPort := c.mapTop(c.tailXMid, -0.5*c.tailSpanM)
		tStbd := c.mapTop(c.tailXMid, 0.5*c.tailSpanM)
		dimTailX := c.viewLeftX + c.lengthM*c.mmPerM + 12.0*tScale
		if dimTailX < c.leftX1-8.0*tScale {
			drawGALinearDimV(doc, dimTailX, tStbd.Y, tPort.Y, c.viewLeftX+c.lengthM*c.mmPerM+3.0*tScale, dimH, fmt.Sprintf("B_T = %.0f mm", c.tailSpanM*1000.0))
		}
	}

	// 4. Overall Height right of Side Elevation.
	sideBot := c.mapSide(c.maxX, c.minZ)
	sideTop := c.mapSide(c.maxX, c.maxZ)
	dimHtX := c.viewLeftX + c.lengthM*c.mmPerM + 12.0*tScale
	drawGALinearDimV(doc, dimHtX, sideBot.Y, sideTop.Y, c.viewLeftX+c.lengthM*c.mmPerM+3.0*tScale, dimH, fmt.Sprintf("H = %.0f mm", c.heightM*1000.0))

	// 5. CG & NP Axial Station dimension below Side Elevation (shifted 10-12 mm lower
	//    so it clears the vertical section-cut arrow labels 2 & 3 with zero stem crossings).
	cgDimY := c.sideCenterY - 0.5*c.heightM*c.mmPerM - 22.0*tScale
	if maxBelowCuts := c.minCutLabelY - dimH - 4.0*tScale; cgDimY > maxBelowCuts {
		cgDimY = maxBelowCuts
	}
	if maxBelowCallouts := c.sideZoneY0 - 9.0*tScale; cgDimY > maxBelowCallouts {
		cgDimY = maxBelowCallouts
	}
	if cgDimY < c.y0+30.0*tScale {
		cgDimY = c.y0 + 30.0*tScale
	}
	drawGALinearDimH(doc, c.viewLeftX, c.cgPt.X, sideBot.Y-2.0*tScale, cgDimY, dimH,
		fmt.Sprintf("CG FS %.0f | NP FS %.0f (SM %+.1f%%)", c.cgX*1000.0, c.npX*1000.0, c.feasMetrics.staticMarginPct))

	// =========================================================================
	// EXACT FEATURE-ANCHORED CALLOUT LEADERS, SURFACE FINISH & WELD SYMBOLS
	// =========================================================================
	radomeLbl := "RADOME BULKHEAD · QUARTZ/EPOXY"
	if !isMilitaryFighterModel(m) {
		radomeLbl = "NOSE RADOME · QUARTZ/EPOXY"
	}
	// Top Planform upper-margin callouts placed cleanly below the FS 0 -> Wing LE dimension line.
	topRowY := c.dimLenY - 18.0*tScale
	botRowY := c.topZoneY0 + 8.0*tScale
	viewWMM := c.lengthM * c.mmPerM

	// Compute exact fuselage upper/lower OML boundary edges at each callout X so every
	// leader arrow lands precisely on the true structural edge/centerline (zero chaotic float).
	edgeTopAt := func(xM float64, upper bool) math3d.Vec2 {
		yMinE, yMaxE, _, _, ok := evalGAFusBoundsAtX(c.primSamps, xM)
		if !ok {
			return c.mapTop(xM, 0)
		}
		if upper {
			return c.mapTop(xM, yMinE)
		}
		return c.mapTop(xM, yMaxE)
	}

	canopyAnchorX := c.fusMinX + 0.26*c.lengthM
	for _, f := range m.Geometry.Fuselages {
		if f.IsCanopy() && len(f.Sections) > 0 {
			cFirst := finiteOr(f.OriginCAD.X, 0) + finiteOr(f.Sections[0].StationX, 0)
			cLast := finiteOr(f.OriginCAD.X, 0) + finiteOr(f.Sections[len(f.Sections)-1].StationX, 0)
			canopyAnchorX = 0.5 * (cFirst + cLast)
			break
		}
	}

	// Top Planform upper-margin callouts (left -> right, strictly ordered outside wing silhouette).
	drawGALeaderCallout(doc, occ, c.mapTop(c.minX, 0), math3d.Vec2{X: c.leftX0 + 2.0*tScale, Y: topRowY}, lblH, "PITOT & AOA PROBE · TI-6AL-4V")
	drawGALeaderCallout(doc, occ, edgeTopAt(c.fusMinX+0.12*c.lengthM, true), math3d.Vec2{X: c.leftX0 + 2.0*tScale, Y: topRowY - 14.0*tScale}, lblH, radomeLbl)
	drawGALeaderCallout(doc, occ, edgeTopAt(canopyAnchorX, true), math3d.Vec2{X: c.viewLeftX + 0.14*viewWMM, Y: topRowY - 22.0*tScale}, lblH, "CANOPY SILL · TI-6AL-4V · Ra 1.6")
	drawGALeaderCallout(doc, occ, edgeTopAt(c.fusMinX+0.50*c.lengthM, true), math3d.Vec2{X: c.viewLeftX + 0.36*viewWMM, Y: topRowY - 28.0*tScale}, lblH, "WING BOX · 7050-T7451 AL")
	drawGALeaderCallout(doc, occ, edgeTopAt(c.fusMinX+0.82*c.lengthM, true), math3d.Vec2{X: c.viewLeftX + 0.86*viewWMM, Y: topRowY - 6.0*tScale}, lblH, "ENGINE BAY · INCONEL 718")

	// Engineering grit: AWS A2.4 Electron-Beam Weld symbol on wing-root Ti carry-through splice
	// + ISO 1302 Ra 1.6 surface finish symbol on the machined fuselage-wing interface.
	weldRootPt := edgeTopAt(c.fusMinX+0.44*c.lengthM, true)
	doc.AddWeldSymbol(weldRootPt, math3d.Vec2{X: weldRootPt.X + 10.0*tScale, Y: weldRootPt.Y + 14.0*tScale}, "EBW", "4.0", "TI-6AL-4V", false, 2.3*tScale)

	// Top Planform lower-margin callouts (left -> right, anchored to exact component edges).
	if c.hasCanard {
		drawGALeaderCallout(doc, occ, c.canardPtTop, math3d.Vec2{X: c.viewLeftX + 0.02*viewWMM, Y: botRowY}, lblH, "CANARD · IM7/8552 CFRP")
	} else {
		drawGALeaderCallout(doc, occ, edgeTopAt(c.fusMinX+0.34*c.lengthM, false), math3d.Vec2{X: c.viewLeftX + 0.02*viewWMM, Y: botRowY}, lblH, "DSI INTAKE LIP · TI-6AL-4V")
	}
	if c.mainWing != nil && len(c.wingSides[c.mainWingIdx]) > 0 {
		sd := c.wingSides[c.mainWingIdx][0]
		midLE, midTE := interpGAWingStation(sd.stations, 0.54)
		leEdgePt := c.mapTop(midLE.X, midLE.Y)
		wingLbl := "MAIN WING · IM7/8552 CFRP"
		if c.hasForwardSweep {
			wingLbl = "FWD-SWEPT WING · IM7/8552 CFRP"
		}
		drawGALeaderCallout(doc, occ, leEdgePt, math3d.Vec2{X: c.viewLeftX + 0.28*viewWMM, Y: botRowY}, lblH, wingLbl)
		teEdgePt := c.mapTop(midTE.X, midTE.Y)
		drawGALeaderCallout(doc, occ, teEdgePt, math3d.Vec2{X: c.viewLeftX + 0.55*viewWMM, Y: botRowY + 7.5*tScale}, lblH, "FLAPERON HINGE · 7050-T7451 · Ra 1.6")
	}
	if c.hasVTail {
		drawGALeaderCallout(doc, occ, c.vtailPtTop, math3d.Vec2{X: c.viewLeftX + 0.76*viewWMM, Y: botRowY}, lblH, "V-TAIL FIN · TI-6AL-4V")
	} else {
		drawGALeaderCallout(doc, occ, edgeTopAt(c.fusMaxX-0.12*c.lengthM, false), math3d.Vec2{X: c.viewLeftX + 0.76*viewWMM, Y: botRowY}, lblH, "EMPENNAGE · TI-6AL-4V")
	}

	// Side Elevation callouts anchored precisely to ventral/aft OML contour + Ra 0.8 finish & fillet weld.
	_, _, zLoFwd, _, okFwd := evalGAFusBoundsAtX(c.primSamps, c.fusMinX+0.19*c.lengthM)
	if !okFwd {
		zLoFwd = c.minZ
	}
	drawGALeaderCallout(doc, occ, c.mapSide(c.fusMinX+0.19*c.lengthM, zLoFwd), math3d.Vec2{X: c.leftX0 + 2.0*tScale, Y: c.sideZoneY0 + 3.0*tScale}, lblH, "EOTS CHIN WINDOW · SAPPHIRE")
	_, _, zLoMid, _, okMid := evalGAFusBoundsAtX(c.primSamps, c.fusMinX+0.55*c.lengthM)
	if !okMid {
		zLoMid = c.minZ
	}
	iwbPt := c.mapSide(c.fusMinX+0.55*c.lengthM, zLoMid)
	drawGALeaderCallout(doc, occ, iwbPt, math3d.Vec2{X: c.viewLeftX + 0.46*viewWMM, Y: c.sideZoneY0 + 3.0*tScale}, lblH, "VENTRAL IWB DOOR · 7050-T7451")
	doc.AddSurfaceFinish(iwbPt.X-16.0*tScale, c.sideZoneY0+10.5*tScale, 4.4*tScale, standards.SurfaceFinish{
		RaMicron:      0.8,
		MachiningReqd: true,
	})
	nozPt := c.mapSide(c.maxX-0.02*c.lengthM, c.midZ)
	drawGALeaderCallout(doc, occ, nozPt, math3d.Vec2{X: c.viewLeftX + 0.68*viewWMM, Y: c.sideZoneY1 - 12.0*tScale}, lblH, "2D/PETAL NOZZLE · INCONEL 718")
	doc.AddWeldSymbol(c.mapSide(c.maxX-0.07*c.lengthM, c.midZ+0.12*c.heightM), math3d.Vec2{X: c.viewLeftX + 0.78*viewWMM, Y: c.sideZoneY1 - 22.0*tScale}, "FILLET", "3.0", "INCONEL 718", true, 2.2*tScale)

	// View Titles (crisp >= 5.0 mm on A1; Front/Aft titles placed cleanly below 3-row top-right Revision Block).
	doc.AddText(standards.LayerDimGDT, c.leftX0, c.y1-14.0*tScale, c.titleH, vector.AlignLeft, "TOP PLANFORM VIEW (FS / BL)", true)
	doc.AddText(standards.LayerDimGDT, c.leftX0, c.sideZoneY1-4.0*tScale, c.titleH, vector.AlignLeft, "PORT SIDE ELEVATION (FS / WL)", true)
	doc.AddText(standards.LayerDimGDT, c.rightX0, c.y1-29.0*tScale, 5.0*tScale, vector.AlignLeft, "FRONT VIEW (BL / WL)", true)
	doc.AddText(standards.LayerDimGDT, c.rightX0+c.rightW*0.52, c.y1-29.0*tScale, 5.0*tScale, vector.AlignLeft, "AFT VIEW (NOZZLES / BL-WL)", true)
}
