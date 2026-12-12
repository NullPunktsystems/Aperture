package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/hlr"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"sort"
	"strings"
)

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
