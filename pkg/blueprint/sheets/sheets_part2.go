package sheets

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/hlr"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildSet1GA(m *model.AircraftModel, _ hlr.Scene3D, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	spec := standards.GetSheetSpec(cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	drawW := x1 - x0
	drawH := y1 - y0
	// Scale typography proportionally to ISO A1 (841mm wide); on A1 primary dims are >= 5.0 mm.
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)
	dimH := 5.0 * tScale
	titleH := 5.6 * tScale
	lblH := 3.6 * tScale

	// 1. Sample full airframe geometry and exact 3D bounding box.
	fusSamples := make([][]gaFusSample, len(m.Geometry.Fuselages))
	wingSides := make([][]gaWingSide, len(m.Geometry.Wings))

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

	for i, f := range m.Geometry.Fuselages {
		samps := sampleGAFuselage(f)
		fusSamples[i] = samps
		for _, sp := range samps {
			expand(sp.x, sp.yMin, sp.zMin)
			expand(sp.x, sp.yMax, sp.zMax)
		}
	}
	for i, w := range m.Geometry.Wings {
		sides := evalGAWingSides(w)
		wingSides[i] = sides
		for _, sd := range sides {
			for _, st := range sd.stations {
				expand(st.le.X, st.le.Y, st.le.Z)
				expand(st.te.X, st.te.Y, st.te.Z)
			}
		}
	}
	for _, nac := range m.Geometry.Nacelles {
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		r := 0.5 * math.Max(finiteOr(nac.MaxDia, 0.5), math.Max(finiteOr(nac.InletDia, 0.4), finiteOr(nac.ExitDia, 0.4)))
		for _, y := range ys {
			expand(nac.OriginCAD.X, y-r, nac.OriginCAD.Z-r)
			expand(nac.OriginCAD.X+math.Max(0.2, finiteOr(nac.Length, 1.0)), y+r, nac.OriginCAD.Z+r)
		}
	}
	for _, st := range m.Geometry.Stores {
		ys := []float64{finiteOr(st.MountCAD.Y, 0)}
		if st.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		r := 0.5 * math.Max(0.05, finiteOr(st.Diameter, 0.2))
		for _, y := range ys {
			expand(st.MountCAD.X, y-r, st.MountCAD.Z-r)
			expand(st.MountCAD.X+math.Max(0.2, finiteOr(st.Length, 1.0)), y+r, st.MountCAD.Z+r)
		}
	}
	if math.IsInf(minX, 1) {
		minX, maxX, minY, maxY, minZ, maxZ = 0, 14, -5, 5, -1.5, 3.0
	}

	lengthM := math.Max(0.5, maxX-minX)
	spanM := math.Max(0.5, maxY-minY)
	heightM := math.Max(0.3, maxZ-minZ)
	midY := 0.5 * (minY + maxY)
	midZ := 0.5 * (minZ + maxZ)

	// 2. Partition ISO A1 sheet into rich non-overlapping zones (~72% active drawing coverage).
	// Left column: Top Planform (upper), Port Side Elevation (lower, X-aligned), Graphic Scale Bar (bottom).
	// Right column: Front View (upper), Fuselage Cross-Sections 1-1..6-6 & Wing Airfoils A-A..C-C (mid), Spec Table (above Title Block).
	leftX0 := x0 + 22.0*tScale
	leftX1 := x0 + drawW*0.585
	rightX0 := x0 + drawW*0.605
	rightX1 := x1 - 6.0*tScale

	topZoneY0 := y0 + drawH*0.43
	topZoneY1 := y1 - 24.0*tScale
	sideZoneY0 := y0 + 44.0*tScale
	sideZoneY1 := y0 + drawH*0.40

	availW := (leftX1 - leftX0) - 48.0*tScale
	availTopH := (topZoneY1 - topZoneY0) - 34.0*tScale
	availSideH := (sideZoneY1 - sideZoneY0) - 34.0*tScale

	scale := selectGAScale(lengthM, spanM, heightM, availW, availTopH, availSideH)
	mmPerM := 1000.0 * scale
	tb.ScaleLabel = formatGAScale(scale)

	doc := vector.NewSheetDocument("SET01-GA-001", 1, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	// Light zone divider hairline separating orthographic main views (left) from front/sections/specs (right).
	doc.AddLine(standards.LayerHatch, x0+drawW*0.595, y0+70.0*tScale, x0+drawW*0.595, y1-18.0*tScale)

	// Exact aligned origins for Top and Side views (same X so nose & tail line up vertically).
	viewLeftX := leftX0 + 26.0*tScale + 0.5*(availW-lengthM*mmPerM)
	topCenterY := 0.5*(topZoneY0+topZoneY1) - 2.0*tScale
	sideCenterY := 0.5*(sideZoneY0+sideZoneY1) - 1.0*tScale

	mapTop := func(xM, yM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: viewLeftX + (xM-minX)*mmPerM,
			Y: topCenterY - (yM-midY)*mmPerM,
		}
	}
	mapSide := func(xM, zM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: viewLeftX + (xM-minX)*mmPerM,
			Y: sideCenterY + (zM-midZ)*mmPerM,
		}
	}

	// Front View & Aft View origins (top-right zone split cleanly into Front + Aft side-by-side).
	frontZoneY0 := y0 + drawH*0.64
	frontZoneY1 := y1 - 24.0*tScale
	rightW := rightX1 - rightX0
	faBoxW := rightW*0.48 - 10.0*tScale
	frontAvailH := (frontZoneY1 - frontZoneY0) - 28.0*tScale
	frontScale := selectGAScale(spanM, spanM, heightM, faBoxW, faBoxW, frontAvailH)
	frontMMPerM := 1000.0 * frontScale
	frontCX := rightX0 + rightW*0.24
	aftCX := rightX0 + rightW*0.76
	frontCY := 0.5*(frontZoneY0+frontZoneY1) - 2.0*tScale
	mapFront := func(yM, zM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: frontCX - (yM-midY)*frontMMPerM,
			Y: frontCY + (zM-midZ)*frontMMPerM,
		}
	}
	mapAft := func(yM, zM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: aftCX + (yM-midY)*frontMMPerM,
			Y: frontCY + (zM-midZ)*frontMMPerM,
		}
	}

	// Helper to register clickable hit regions with a small padding margin for easy clicking.
	prefix := m.Manufacturing.PartNumberPrefix
	if prefix == "" {
		prefix = "AS-" + sanitizePrefix(m.Meta.ID)
	}
	recordHit := func(partID, partName, partNum, category, sheetID string, pts []math3d.Vec2) {
		if len(pts) == 0 {
			return
		}
		bb := vector.BBox2D{MinX: math.Inf(1), MinY: math.Inf(1), MaxX: math.Inf(-1), MaxY: math.Inf(-1)}
		for _, p := range pts {
			bb.MinX = math.Min(bb.MinX, p.X)
			bb.MinY = math.Min(bb.MinY, p.Y)
			bb.MaxX = math.Max(bb.MaxX, p.X)
			bb.MaxY = math.Max(bb.MaxY, p.Y)
		}
		pad := 2.0 * tScale
		bb.MinX -= pad
		bb.MinY -= pad
		bb.MaxX += pad
		bb.MaxY += pad
		doc.AddPartHitRegion(vector.PartHitRegion{
			PartID:        partID,
			PartName:      partName,
			PartNumber:    partNum,
			Category:      category,
			TargetSheetID: sheetID,
			BoundsMM:      bb,
		})
	}

	// =========================================================================
	// VIEW 1: TOP PLANFORM VIEW (FS / BL)
	// =========================================================================
	// Longitudinal centerline CL (dash-dot).
	clA := mapTop(minX-0.06*lengthM, 0)
	clB := mapTop(maxX+0.06*lengthM, 0)
	doc.AddLine(standards.LayerCenterline, clA.X, clA.Y, clB.X, clB.Y)
	doc.AddText(standards.LayerCenterline, clA.X-2.0*tScale, clA.Y-1.5*tScale, 3.6*tScale, vector.AlignRight, "CL", true)

	// Draw wings in Top Planform (bold 0.70mm OML + dashed spars/ribs + 0.35mm control surfaces).
	fFrac := m.Structure.FrontSparFrac
	rFrac := m.Structure.RearSparFrac
	if fFrac <= 0 || fFrac >= 0.5 {
		fFrac = 0.18
	}
	if rFrac <= fFrac || rFrac >= 0.9 {
		rFrac = 0.65
	}

	// Pre-build fuselage & nacelle 2D blocker polygons in Top Planform for true Hidden-Line Removal (HLR)
	// at wing/canard/tail roots so OML wing edges clip cleanly at the fuselage-wing junction instead of
	// running solid through the fuselage centerline.
	primaryFusIdx := 0
	primaryFusLen := -1.0
	var topBlockerPolys [][]math3d.Vec2
	var canopyFusIdx = -1
	for fi, f := range m.Geometry.Fuselages {
		samps := fusSamples[fi]
		if len(samps) < 2 {
			continue
		}
		if f.IsCanopy() {
			if canopyFusIdx < 0 {
				canopyFusIdx = fi
			}
			continue
		}
		fLen := samps[len(samps)-1].x - samps[0].x
		if fLen > primaryFusLen {
			primaryFusLen = fLen
			primaryFusIdx = fi
		}
		poly := make([]math3d.Vec2, 0, len(samps)*2)
		for _, sp := range samps {
			poly = append(poly, mapTop(sp.x, sp.yMax))
		}
		for j := len(samps) - 1; j >= 0; j-- {
			poly = append(poly, mapTop(samps[j].x, samps[j].yMin))
		}
		if len(poly) >= 3 {
			topBlockerPolys = append(topBlockerPolys, poly)
		}
	}
	for _, nac := range m.Geometry.Nacelles {
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		l := math.Max(0.2, finiteOr(nac.Length, 1.0))
		ri := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5))
		re := 0.5 * math.Max(0.1, finiteOr(nac.ExitDia, 0.45))
		for _, y := range ys {
			topBlockerPolys = append(topBlockerPolys, []math3d.Vec2{
				mapTop(nac.OriginCAD.X, y+ri),
				mapTop(nac.OriginCAD.X+l, y+re),
				mapTop(nac.OriginCAD.X+l, y-re),
				mapTop(nac.OriginCAD.X, y-ri),
			})
		}
	}

	var mainWing *model.WingSpec
	var mainWingIdx = -1
	var hasCanard, hasVTail, hasForwardSweep bool
	var canardPtTop, vtailPtTop math3d.Vec2
	var tailSpanM float64
	var tailXMid float64
	for wi, w := range m.Geometry.Wings {
		if (w.Role == "main_wing" || mainWing == nil) && len(w.Sections) >= 2 {
			wCopy := w
			mainWing = &wCopy
			mainWingIdx = wi
			if len(w.Sections) >= 2 && w.Sections[1].SweepRad < -0.05 {
				hasForwardSweep = true
			}
		}
		sides := wingSides[wi]
		sheetID := WingPartSheetID(wi, w)
		partNum := fmt.Sprintf("%s-WNG%02d", prefix, wi+1)
		cat := "wing"
		if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
			cat = "tail"
		}
		for sideIdx, sd := range sides {
			if len(sd.stations) < 2 {
				continue
			}
			// Skip pure 90-deg vertical fin in top planform (only draw spine line).
			if math.Abs(math.Cos(sd.stations[len(sd.stations)-1].dihedral)) < 0.08 {
				a := mapTop(sd.stations[0].le.X, sd.stations[0].le.Y)
				b := mapTop(sd.stations[0].te.X, sd.stations[0].te.Y)
				doc.AddLine(standards.LayerOMLVisible, a.X, a.Y, b.X, b.Y)
				continue
			}

			// Track canard & V-tail/hstab locations for dimensioning & callouts.
			if sideIdx == 0 && w.Role == "canard" {
				hasCanard = true
				cLE, cTE := interpGAWingStation(sd.stations, 0.55)
				canardPtTop = mapTop(0.5*(cLE.X+cTE.X), 0.5*(cLE.Y+cTE.Y))
			}
			if w.Role == "hstab" || w.Role == "vtail" {
				tipY := math.Abs(sd.stations[len(sd.stations)-1].le.Y)
				if 2.0*tipY > tailSpanM {
					tailSpanM = 2.0 * tipY
					tailXMid = 0.5 * (sd.stations[len(sd.stations)-1].le.X + sd.stations[len(sd.stations)-1].te.X)
				}
				if sideIdx == 0 && (w.Role == "vtail" || math.Abs(sd.stations[len(sd.stations)-1].dihedral) > 0.25) {
					hasVTail = true
					tLE, tTE := interpGAWingStation(sd.stations, 0.55)
					vtailPtTop = mapTop(0.5*(tLE.X+tTE.X), 0.5*(tLE.Y+tTE.Y))
				}
			}

			// Outer closed OML contour: LE root->tip, TE tip->root, with true HLR clipping
			// against fuselage & nacelle blockers (buried roots suppressed on clean external GA).
			poly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				poly = append(poly, mapTop(st.le.X, st.le.Y))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				poly = append(poly, mapTop(sd.stations[j].te.X, sd.stations[j].te.Y))
			}
			addHLRClippedPolyline(doc, poly, true, topBlockerPolys, standards.LayerOMLVisible, "")
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, poly)

			// Wing-body root splice fairing & wingtip nav-light / ECM fairing pods.
			tipSt := sd.stations[len(sd.stations)-1]
			if w.Role == "main_wing" {
				// Wingtip ECM/nav-light fairing rail parallel to tip chord.
				tipDir := sd.sign
				ecmRail := []math3d.Vec2{
					mapTop(tipSt.le.X-0.08*tipSt.chord, tipSt.le.Y+tipDir*0.03),
					mapTop(tipSt.le.X+0.12*tipSt.chord, tipSt.le.Y+tipDir*0.09),
					mapTop(tipSt.te.X+0.10*tipSt.chord, tipSt.te.Y+tipDir*0.09),
					mapTop(tipSt.te.X+0.18*tipSt.chord, tipSt.te.Y+tipDir*0.03),
				}
				doc.AddPolyline(standards.LayerIMLVisible, ecmRail, false)
				// Root splice fillet seam parallel to fuselage junction.
				rLE, rTE := interpGAWingStation(sd.stations, 0.06)
				addHLRClippedLine(doc, mapTop(rLE.X, rLE.Y), mapTop(rTE.X, rTE.Y), topBlockerPolys, standards.LayerIMLVisible, "")
			}

			// Control surface outlines, hinge lines, and actuator fairing teardrops (0.35mm medium solid).
			drewCtrl := false
			for _, cs := range m.Geometry.Controls {
				if cs.ParentID != w.ID {
					continue
				}
				drewCtrl = true
				drawGAWingControlTopClipped(doc, sd.stations, cs, mapTop, topBlockerPolys)
			}
			// If main wing or hstab/vtail has no explicit controls, draw realistic trailing-edge flaperon/ruddervator hinge line.
			if !drewCtrl && (w.Role == "main_wing" || w.Role == "hstab" || w.Role == "vtail") {
				drawGAWingControlTopClipped(doc, sd.stations, model.ControlSurfaceSpec{
					EtaIn: 0.14, EtaOut: 0.90, HingeFracIn: 0.74, HingeFracOut: 0.74,
				}, mapTop, topBlockerPolys)
			}
			// Leading-edge maneuver flap/slat hinge line + chordwise break on fighter main wings.
			if w.Role == "main_wing" && isMilitaryFighterModel(m) {
				drawGAWingControlTopClipped(doc, sd.stations, model.ControlSurfaceSpec{
					EtaIn: 0.12, EtaOut: 0.92, HingeFracIn: 0.14, HingeFracOut: 0.14,
				}, mapTop, topBlockerPolys)
				// Mid-span slat/flaperon panel split seams & 3 actuator fairing teardrops along TE hinge.
				for _, etaAct := range []float64{0.28, 0.54, 0.78} {
					aLE, aTE := interpGAWingStation(sd.stations, etaAct)
					hPt := aLE.Lerp(aTE, 0.74)
					cLen := math.Hypot(aTE.X-aLE.X, aTE.Y-aLE.Y)
					pH := mapTop(hPt.X, hPt.Y)
					if !pointInAnyPoly2D(pH, topBlockerPolys) {
						fLen := math.Max(2.2*tScale, cLen*0.09*mmPerM)
						fWid := math.Max(0.75*tScale, fLen*0.24)
						doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
							{X: pH.X - fLen*0.35, Y: pH.Y},
							{X: pH.X + fLen*0.10, Y: pH.Y + fWid},
							{X: pH.X + fLen*0.75, Y: pH.Y},
							{X: pH.X + fLen*0.10, Y: pH.Y - fWid},
						}, true)
					}
				}
			}
		}
	}

	// Draw fuselages & canopies in Top Planform (smooth multi-point OML + dense skin panel seams,
	// radome hinge, pitot probe, dorsal access hatches, NACA cooling louvres, cockpit interior & nozzle petals).
	for fi, f := range m.Geometry.Fuselages {
		samps := fusSamples[fi]
		if len(samps) < 2 {
			continue
		}
		poly := make([]math3d.Vec2, 0, len(samps)*2)
		for _, sp := range samps {
			poly = append(poly, mapTop(sp.x, sp.yMax))
		}
		for j := len(samps) - 1; j >= 0; j-- {
			poly = append(poly, mapTop(samps[j].x, samps[j].yMin))
		}
		layer := standards.LayerOMLVisible
		cat := "fuselage"
		if f.IsCanopy() {
			layer = standards.LayerIMLVisible
			cat = "canopy"
		}
		doc.AddPolyline(layer, poly, true)
		partNum := fmt.Sprintf("%s-FUS%02d", prefix, fi+1)
		recordHit(nonEmpty(f.ID, fmt.Sprintf("FUS_%d", fi+1)), nonEmpty(f.Name, f.ID), partNum, cat, FuselagePartSheetID(fi, f), poly)

		if f.IsCanopy() {
			// Canopy windshield arch bow, sill latch line, ACES II headrest & HUD combiner in Top Planform.
			drawGACanopyInteriorTop(doc, samps, mapTop)
			continue
		}

		// Dense structural station frame seams every ~1.35 m along primary fuselage & radome hinge seam.
		drawGAFuselageSkinDetailTop(doc, samps, fi == primaryFusIdx, isMilitaryFighterModel(m), mapTop, tScale)
	}
	// If no separate canopy fuselage exists on a fighter, draw crisp cockpit sill + ACES II + HUD on primary fuselage.
	if canopyFusIdx < 0 && isMilitaryFighterModel(m) && primaryFusIdx < len(fusSamples) && len(fusSamples[primaryFusIdx]) >= 2 {
		drawGAFallbackCockpitTop(doc, fusSamples[primaryFusIdx], mapTop)
	}

	// Draw nacelles & external stores in Top Planform (with Caret/DSI splitter plates & nozzle petals).
	for ni, nac := range m.Geometry.Nacelles {
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		l := math.Max(0.2, finiteOr(nac.Length, 1.0))
		ri := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5))
		re := 0.5 * math.Max(0.1, finiteOr(nac.ExitDia, 0.45))
		partNum := fmt.Sprintf("%s-NAC%02d", prefix, ni+1)
		sheetID := NacellePartSheetID(ni, nac)
		for _, y := range ys {
			poly := []math3d.Vec2{
				mapTop(nac.OriginCAD.X, y+ri),
				mapTop(nac.OriginCAD.X+l, y+re),
				mapTop(nac.OriginCAD.X+l, y-re),
				mapTop(nac.OriginCAD.X, y-ri),
			}
			// Exterior nacelles draw OML/IML with intake splitter & exhaust petals;
			// buried internal ducts are suppressed on Sheet 1 GA (shown in SEC 1-1..6-6 & Sheet 32).
			nacCenter := mapTop(nac.OriginCAD.X+0.5*l, y)
			insidePrimary := len(topBlockerPolys) > 0 && pointInPolygon2D(nacCenter, topBlockerPolys[0])
			if !insidePrimary {
				doc.AddPolyline(standards.LayerOMLVisible, poly, true)
				// Caret/DSI boundary-layer splitter lip.
				pLipA := mapTop(nac.OriginCAD.X-0.06*l, y+ri*0.92)
				pLipB := mapTop(nac.OriginCAD.X+0.08*l, y-ri*0.92)
				doc.AddLine(standards.LayerIMLVisible, pLipA.X, pLipA.Y, pLipB.X, pLipB.Y)
				// Aft turkey-feather nozzle petals on nacelle.
				for k := 1; k <= 4; k++ {
					fr := float64(k) / 5.0
					y0n := lerp(y-lerp(ri, re, 0.86), y+lerp(ri, re, 0.86), fr)
					y1n := lerp(y-re, y+re, fr)
					a := mapTop(nac.OriginCAD.X+0.86*l, y0n)
					b := mapTop(nac.OriginCAD.X+l, y1n)
					doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
				}
			}
			recordHit(nonEmpty(nac.ID, fmt.Sprintf("NAC_%d", ni+1)), nonEmpty(nac.Name, nac.ID), partNum, "nacelle", sheetID, poly)
		}
	}
	for _, st := range m.Geometry.Stores {
		ys := []float64{finiteOr(st.MountCAD.Y, 0)}
		if st.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		l := math.Max(0.2, finiteOr(st.Length, 1.0))
		r := 0.5 * math.Max(0.05, finiteOr(st.Diameter, 0.2))
		for _, y := range ys {
			poly := []math3d.Vec2{
				mapTop(st.MountCAD.X, y),
				mapTop(st.MountCAD.X+0.15*l, y+r),
				mapTop(st.MountCAD.X+l, y+r*0.85),
				mapTop(st.MountCAD.X+l, y-r*0.85),
				mapTop(st.MountCAD.X+0.15*l, y-r),
			}
			doc.AddPolyline(standards.LayerIMLVisible, poly, true)
		}
	}

	// Register clickable PartHitRegions for installed hardware items (interactive drill-down to
	// per-part ISO sheets) WITHOUT cluttering Sheet 1 GA with internal wireframe bleed-through.
	if cfg.Hardware != nil && len(cfg.Hardware.Items) > 0 {
		for hi, it := range cfg.Hardware.Items {
			sheetID := HardwarePartSheetID(hi, it)
			partNum := fmt.Sprintf("%s-HW%02d", prefix, hi+1)
			for _, bb := range it.InstanceBBoxes() {
				topPts := []math3d.Vec2{
					mapTop(bb.Min.X, bb.Min.Y),
					mapTop(bb.Max.X, bb.Min.Y),
					mapTop(bb.Max.X, bb.Max.Y),
					mapTop(bb.Min.X, bb.Max.Y),
				}
				recordHit(nonEmpty(it.ID, fmt.Sprintf("HW_%d", hi+1)), nonEmpty(it.Name, it.ID), partNum, "hardware", sheetID, topPts)

				sidePts := []math3d.Vec2{
					mapSide(bb.Min.X, bb.Min.Z),
					mapSide(bb.Max.X, bb.Min.Z),
					mapSide(bb.Max.X, bb.Max.Z),
					mapSide(bb.Min.X, bb.Max.Z),
				}
				recordHit(nonEmpty(it.ID, fmt.Sprintf("HW_%d", hi+1)), nonEmpty(it.Name, it.ID), partNum, "hardware", sheetID, sidePts)
			}
		}
	}

	// Compute 6 Fuselage Station Cut Coordinates (1-1 .. 6-6); per ISO 128 these vertical
	// bulkhead cuts are drawn strictly vertically on PORT SIDE ELEVATION (below), NOT Top Planform.
	cutFracs := []float64{0.12, 0.26, 0.42, 0.58, 0.74, 0.88}
	cutStationsM := make([]float64, 0, 6)
	primSamps := []gaFusSample(nil)
	if len(fusSamples) > primaryFusIdx {
		primSamps = fusSamples[primaryFusIdx]
	}
	fusMinX, fusMaxX := minX, maxX
	if len(primSamps) >= 2 {
		fusMinX = primSamps[0].x
		fusMaxX = primSamps[len(primSamps)-1].x
	}
	for _, frac := range cutFracs {
		cutStationsM = append(cutStationsM, fusMinX+frac*(fusMaxX-fusMinX))
	}
	dimLenY := topCenterY + 0.5*spanM*mmPerM + 14.0*tScale
	if dimLenY > topZoneY1-10.0*tScale {
		dimLenY = topZoneY1 - 10.0*tScale
	}

	// Streamwise airfoil cutting-plane lines (A-A, B-B, C-C) on Top Planform,
	// drawn strictly parallel to the FS (X) axis across the starboard main wing at root/mid/tip.
	if mainWing != nil && mainWingIdx >= 0 && len(wingSides[mainWingIdx]) > 0 {
		sd := wingSides[mainWingIdx][0]
		wingLabels := []string{"A", "B", "C"}
		wingEtas := []float64{0.00, 0.50, 1.00}
		for k, eta := range wingEtas {
			le, te := interpGAWingStation(sd.stations, eta)
			yCut := 0.5 * (le.Y + te.Y)
			pLE := mapTop(le.X, yCut)
			pTE := mapTop(te.X, yCut)
			doc.AddCuttingPlaneLine(
				math3d.Vec2{X: pLE.X - 4.0*tScale, Y: pLE.Y},
				math3d.Vec2{X: pTE.X + 4.0*tScale, Y: pLE.Y},
				math3d.Vec2{X: 0, Y: 1}, // look inboard toward CL
				wingLabels[k], 4.0*tScale,
			)
		}
	}

	// =========================================================================
	// VIEW 2: PORT SIDE ELEVATION VIEW (FS / WL) — X-ALIGNED BELOW TOP VIEW
	// =========================================================================
	wlA := mapSide(minX-0.06*lengthM, 0)
	wlB := mapSide(maxX+0.06*lengthM, 0)
	doc.AddLine(standards.LayerCenterline, wlA.X, wlA.Y, wlB.X, wlB.Y)
	doc.AddText(standards.LayerCenterline, wlA.X-2.0*tScale, wlA.Y-1.5*tScale, 3.4*tScale, vector.AlignRight, "WL 0", true)

	// Draw fuselages & canopies in Side Elevation with rich aerospace skin, cockpit, and mechanical detail.
	for fi, f := range m.Geometry.Fuselages {
		samps := fusSamples[fi]
		if len(samps) < 2 {
			continue
		}
		poly := make([]math3d.Vec2, 0, len(samps)*2)
		for _, sp := range samps {
			poly = append(poly, mapSide(sp.x, sp.zMax))
		}
		for j := len(samps) - 1; j >= 0; j-- {
			poly = append(poly, mapSide(samps[j].x, samps[j].zMin))
		}
		doc.AddPolyline(standards.LayerOMLVisible, poly, true)
		partNum := fmt.Sprintf("%s-FUS%02d", prefix, fi+1)
		cat := "fuselage"
		if f.IsCanopy() {
			cat = "canopy"
		}
		recordHit(nonEmpty(f.ID, fmt.Sprintf("FUS_%d", fi+1)), nonEmpty(f.Name, f.ID), partNum, cat, FuselagePartSheetID(fi, f), poly)

		if f.IsCanopy() {
			drawGACanopyInteriorSide(doc, samps, mapSide)
			continue
		}
		drawGAFuselageSkinDetailSide(doc, samps, fi == primaryFusIdx, isMilitaryFighterModel(m), mapSide, tScale)
	}
	if canopyFusIdx < 0 && isMilitaryFighterModel(m) && primaryFusIdx < len(fusSamples) && len(fusSamples[primaryFusIdx]) >= 2 {
		drawGAFallbackCockpitSide(doc, fusSamples[primaryFusIdx], mapSide)
	}

	// ISO 128 Vertical Fuselage Section-Cut Planes (1-1 .. 6-6) strictly vertical on Port Side Elevation.
	sideCutMaxTop := sideZoneY1 - 10.0*tScale
	sideCutMinBot := sideZoneY0 + 13.0*tScale
	minCutLabelY := sideCutMinBot - 5.0*tScale
	for idx, xM := range cutStationsM {
		_, _, zLo, zHi, ok := evalGAFusBoundsAtX(primSamps, xM)
		if !ok {
			zLo, zHi = minZ, maxZ
		}
		// Account for canopy / vertical tail height near xM so arrows clear OML cleanly.
		for fi, f := range m.Geometry.Fuselages {
			if fi == primaryFusIdx {
				continue
			}
			if _, _, cLo, cHi, okC := evalGAFusBoundsAtX(fusSamples[fi], xM); okC && f.IsCanopy() {
				zHi = math.Max(zHi, cHi)
				zLo = math.Min(zLo, cLo)
			}
		}
		cx := viewLeftX + (xM-minX)*mmPerM
		yTop := math.Min(sideCutMaxTop, mapSide(xM, zHi).Y+9.0*tScale)
		yBot := math.Max(sideCutMinBot, mapSide(xM, zLo).Y-9.0*tScale)
		if lblY := yBot - 5.0*tScale; lblY < minCutLabelY {
			minCutLabelY = lblY
		}
		doc.AddCuttingPlaneLine(
			math3d.Vec2{X: cx, Y: yBot},
			math3d.Vec2{X: cx, Y: yTop},
			math3d.Vec2{X: 1, Y: 0}, // look aft (+X)
			fmt.Sprintf("%d", idx+1), 4.0*tScale,
		)
	}

	// Draw wings & tails in Side Elevation.
	for wi, w := range m.Geometry.Wings {
		sides := wingSides[wi]
		if len(sides) == 0 || len(sides[0].stations) < 2 {
			continue
		}
		sd := sides[0]
		sheetID := WingPartSheetID(wi, w)
		partNum := fmt.Sprintf("%s-WNG%02d", prefix, wi+1)
		cat := "wing"
		if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
			cat = "tail"
		}
		tipDih := math.Abs(sd.stations[len(sd.stations)-1].dihedral)
		if tipDih > 0.25 {
			// Vertical fin or canted V-tail: full side elevation profile + rudder hinge line + rib lines.
			poly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				poly = append(poly, mapSide(st.le.X, st.le.Z))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				poly = append(poly, mapSide(sd.stations[j].te.X, sd.stations[j].te.Z))
			}
			doc.AddPolyline(standards.LayerOMLVisible, poly, true)
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, poly)
			// Rudder / ruddervator hinge line at 70% chord (exterior functional seam only).
			r0 := sd.stations[0].le.Lerp(sd.stations[0].te, 0.70)
			r1 := sd.stations[len(sd.stations)-1].le.Lerp(sd.stations[len(sd.stations)-1].te, 0.70)
			p0, p1 := mapSide(r0.X, r0.Z), mapSide(r1.X, r1.Z)
			doc.AddLine(standards.LayerIMLVisible, p0.X, p0.Y, p1.X, p1.Y)
		} else {
			// Horizontal wing / stabilator: exact root airfoil contour in side elevation.
			root := sd.stations[0]
			af := sampleAirfoilSection(root.airfoil)
			afPoly := make([]math3d.Vec2, 0, len(af.Upper)+len(af.Lower))
			for _, pt := range af.Upper {
				afPoly = append(afPoly, mapSide(root.le.X+pt.X*root.chord, root.le.Z+pt.Y*root.chord))
			}
			for j := len(af.Lower) - 1; j >= 0; j-- {
				pt := af.Lower[j]
				afPoly = append(afPoly, mapSide(root.le.X+pt.X*root.chord, root.le.Z+pt.Y*root.chord))
			}
			doc.AddPolyline(standards.LayerOMLVisible, afPoly, true)
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, afPoly)
		}
	}

	// Draw nacelles & stores in Side Elevation (internal ducts dashed; exterior nacelles medium IML with splitter & petals).
	for _, nac := range m.Geometry.Nacelles {
		l := math.Max(0.2, finiteOr(nac.Length, 1.0))
		ri := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5))
		re := 0.5 * math.Max(0.1, finiteOr(nac.ExitDia, 0.45))
		poly := []math3d.Vec2{
			mapSide(nac.OriginCAD.X, nac.OriginCAD.Z+ri),
			mapSide(nac.OriginCAD.X+l, nac.OriginCAD.Z+re),
			mapSide(nac.OriginCAD.X+l, nac.OriginCAD.Z-re),
			mapSide(nac.OriginCAD.X, nac.OriginCAD.Z-ri),
		}
		_, _, zLo, zHi, okZ := evalGAFusBoundsAtX(primSamps, nac.OriginCAD.X+0.5*l)
		insideFus := okZ && nac.OriginCAD.Z > zLo+0.15 && nac.OriginCAD.Z < zHi-0.15 && math.Abs(nac.OriginCAD.Y) < 0.35
		if !insideFus {
			doc.AddPolyline(standards.LayerOMLVisible, poly, true)
			// Intake boundary-layer splitter ramp.
			sA := mapSide(nac.OriginCAD.X-0.05*l, nac.OriginCAD.Z+ri*0.92)
			sB := mapSide(nac.OriginCAD.X+0.09*l, nac.OriginCAD.Z-ri*0.92)
			doc.AddLine(standards.LayerIMLVisible, sA.X, sA.Y, sB.X, sB.Y)
			for k := 1; k <= 3; k++ {
				fr := float64(k) / 4.0
				z0n := lerp(nac.OriginCAD.Z-lerp(ri, re, 0.85), nac.OriginCAD.Z+lerp(ri, re, 0.85), fr)
				z1n := lerp(nac.OriginCAD.Z-re, nac.OriginCAD.Z+re, fr)
				a := mapSide(nac.OriginCAD.X+0.85*l, z0n)
				b := mapSide(nac.OriginCAD.X+l, z1n)
				doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
			}
		}
	}
	for _, st := range m.Geometry.Stores {
		l := math.Max(0.2, finiteOr(st.Length, 1.0))
		r := 0.5 * math.Max(0.05, finiteOr(st.Diameter, 0.2))
		doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
			mapSide(st.MountCAD.X, st.MountCAD.Z),
			mapSide(st.MountCAD.X+0.15*l, st.MountCAD.Z+r),
			mapSide(st.MountCAD.X+l, st.MountCAD.Z+r*0.85),
			mapSide(st.MountCAD.X+l, st.MountCAD.Z-r*0.85),
			mapSide(st.MountCAD.X+0.15*l, st.MountCAD.Z-r),
		}, true)
	}

	// Aerospace CG / MRC quadrant target symbol AND Aerodynamic Neutral Point (NP) triangle marker on Side Elevation.
	feasMetrics := computeSheetFeasibilityMetrics(m, cfg.Hardware, tb.MassKg)
	cgX := feasMetrics.cgXM
	cgZ := finiteOr(m.Ref.MRCCAD.Z, midZ)
	cgPt := mapSide(cgX, cgZ)
	drawCGTargetSymbol(doc, cgPt.X, cgPt.Y, 3.6*tScale)

	npX := feasMetrics.npXM
	npPt := mapSide(npX, cgZ)
	drawNPMarkerSymbol(doc, npPt.X, npPt.Y, 3.6*tScale, tScale)

	gctx := &gaSheetCtx{
		m:               m,
		doc:             doc,
		occ:             occ,
		tScale:          tScale,
		dimH:            dimH,
		titleH:          titleH,
		lblH:            lblH,
		y0:              y0,
		y1:              y1,
		drawH:           drawH,
		leftX0:          leftX0,
		leftX1:          leftX1,
		rightX0:         rightX0,
		rightX1:         rightX1,
		rightW:          rightW,
		topZoneY0:       topZoneY0,
		sideZoneY0:      sideZoneY0,
		sideZoneY1:      sideZoneY1,
		frontZoneY0:     frontZoneY0,
		frontZoneY1:     frontZoneY1,
		viewLeftX:       viewLeftX,
		topCenterY:      topCenterY,
		sideCenterY:     sideCenterY,
		mmPerM:          mmPerM,
		frontMMPerM:     frontMMPerM,
		minX:            minX,
		maxX:            maxX,
		minY:            minY,
		maxY:            maxY,
		minZ:            minZ,
		maxZ:            maxZ,
		lengthM:         lengthM,
		spanM:           spanM,
		heightM:         heightM,
		midZ:            midZ,
		fusMinX:         fusMinX,
		fusMaxX:         fusMaxX,
		fFrac:           fFrac,
		rFrac:           rFrac,
		prefix:          prefix,
		fusSamples:      fusSamples,
		wingSides:       wingSides,
		primaryFusIdx:   primaryFusIdx,
		primSamps:       primSamps,
		mainWing:        mainWing,
		mainWingIdx:     mainWingIdx,
		hasCanard:       hasCanard,
		hasVTail:        hasVTail,
		hasForwardSweep: hasForwardSweep,
		canardPtTop:     canardPtTop,
		vtailPtTop:      vtailPtTop,
		tailSpanM:       tailSpanM,
		tailXMid:        tailXMid,
		cutStationsM:    cutStationsM,
		dimLenY:         dimLenY,
		minCutLabelY:    minCutLabelY,
		clB:             clB,
		wlA:             wlA,
		cgPt:            cgPt,
		cgX:             cgX,
		npX:             npX,
		feasMetrics:     feasMetrics,
		mapTop:          mapTop,
		mapSide:         mapSide,
		mapFront:        mapFront,
		mapAft:          mapAft,
		recordHit:       recordHit,
	}
	drawGAFrontAndAftViews(gctx)
	drawGACrossSectionsAndAirfoils(gctx)
	drawGADimensionsAndCallouts(gctx)

	// =========================================================================
	// ALTERNATING GRAPHIC SCALE BAR (0 - 1 - 2 - ... - 10 m)
	// =========================================================================
	drawGAGraphicScaleBar(doc, leftX0+6.0*tScale, y0+15.0*tScale, scale, tScale, leftX1-leftX0-24.0*tScale)

	// =========================================================================
	// PRINCIPAL SPECIFICATIONS & MANUFACTURING NOTES (RIGHT COLUMN ABOVE BOM)
	// =========================================================================
	drawGASpecTable(doc, m, lengthM, spanM, heightM, tb.MassKg, rightX0, y0+136.0*tScale, rightX1-rightX0, 54.0*tScale, tScale)

	// =========================================================================
	// BILL OF MATERIALS — TOP-LEVEL ASSEMBLIES (DIRECTLY ABOVE TITLE BLOCK)
	// =========================================================================
	drawGABillOfMaterials(doc, m, cfg.Hardware, prefix, rightX0, y0+70.0*tScale, rightX1-rightX0, 62.0*tScale, tScale)

	return doc
}
