package sheets

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

func interpGAWingStation(sts []gaWingStation3D, eta float64) (math3d.Vec3, math3d.Vec3) {
	if len(sts) == 0 {
		return math3d.Vec3{}, math3d.Vec3{}
	}
	if len(sts) == 1 || eta <= 0 {
		return sts[0].le, sts[0].te
	}
	if eta >= 1 {
		last := sts[len(sts)-1]
		return last.le, last.te
	}
	y0 := sts[0].spanY
	y1 := sts[len(sts)-1].spanY
	target := y0 + eta*(y1-y0)
	for i := 0; i < len(sts)-1; i++ {
		a, b := sts[i], sts[i+1]
		if target >= a.spanY-1e-6 && target <= b.spanY+1e-6 {
			dy := b.spanY - a.spanY
			t := 0.0
			if math.Abs(dy) > 1e-6 {
				t = clampFloat((target-a.spanY)/dy, 0, 1)
			}
			return a.le.Lerp(b.le, t), a.te.Lerp(b.te, t)
		}
	}
	last := sts[len(sts)-1]
	return last.le, last.te
}

func drawGAWingControlTopClipped(
	doc *vector.SheetDocument,
	sts []gaWingStation3D,
	cs model.ControlSurfaceSpec,
	mapTop func(float64, float64) math3d.Vec2,
	blockers [][]math3d.Vec2,
) {
	etaIn := clampFloat(finiteOr(cs.EtaIn, 0.2), 0.02, 0.96)
	etaOut := clampFloat(finiteOr(cs.EtaOut, 0.85), etaIn+0.02, 0.98)
	hIn := clampFloat(finiteOr(cs.HingeFracIn, 0.74), 0.08, 0.90)
	hOut := clampFloat(finiteOr(cs.HingeFracOut, hIn), 0.08, 0.90)
	leIn, teIn := interpGAWingStation(sts, etaIn)
	leOut, teOut := interpGAWingStation(sts, etaOut)
	hingeIn := leIn.Lerp(teIn, hIn)
	hingeOut := leOut.Lerp(teOut, hOut)
	pHIn := mapTop(hingeIn.X, hingeIn.Y)
	pHOut := mapTop(hingeOut.X, hingeOut.Y)
	addHLRClippedLine(doc, pHIn, pHOut, blockers, standards.LayerIMLVisible, standards.LayerHidden)
	if hIn < 0.5 {
		pLEIn := mapTop(leIn.X, leIn.Y)
		pLEOut := mapTop(leOut.X, leOut.Y)
		addHLRClippedLine(doc, pLEIn, pHIn, blockers, standards.LayerIMLVisible, "")
		addHLRClippedLine(doc, pLEOut, pHOut, blockers, standards.LayerIMLVisible, "")
	} else {
		pTEIn := mapTop(teIn.X, teIn.Y)
		pTEOut := mapTop(teOut.X, teOut.Y)
		addHLRClippedLine(doc, pHIn, pTEIn, blockers, standards.LayerIMLVisible, "")
		addHLRClippedLine(doc, pHOut, pTEOut, blockers, standards.LayerIMLVisible, "")
	}
}

func pointInPolygon2D(pt math3d.Vec2, poly []math3d.Vec2) bool {
	n := len(poly)
	if n < 3 {
		return false
	}
	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		pi, pj := poly[i], poly[j]
		if (pi.Y > pt.Y) != (pj.Y > pt.Y) {
			xInt := pi.X + (pt.Y-pi.Y)*(pj.X-pi.X)/(pj.Y-pi.Y)
			if pt.X < xInt {
				inside = !inside
			}
		}
		j = i
	}
	return inside
}

func pointInAnyPoly2D(pt math3d.Vec2, polys [][]math3d.Vec2) bool {
	for _, p := range polys {
		if pointInPolygon2D(pt, p) {
			return true
		}
	}
	return false
}

// clipSegmentOutsidePolys splits segment A->B against closed 2D blocker polygons,
// returning exact sub-segments outside all blockers (visible) and inside any blocker (hidden).
func clipSegmentOutsidePolys(a, b math3d.Vec2, blockers [][]math3d.Vec2) (visible, hidden [][2]math3d.Vec2) {
	dx, dy := b.X-a.X, b.Y-a.Y
	if math.Hypot(dx, dy) < 1e-6 {
		return nil, nil
	}
	if len(blockers) == 0 {
		return [][2]math3d.Vec2{{a, b}}, nil
	}
	ts := []float64{0.0, 1.0}
	for _, poly := range blockers {
		n := len(poly)
		if n < 3 {
			continue
		}
		for i := 0; i < n; i++ {
			c := poly[i]
			d := poly[(i+1)%n]
			ex, ey := d.X-c.X, d.Y-c.Y
			denom := dx*ey - dy*ex
			if math.Abs(denom) < 1e-9 {
				continue
			}
			cx, cy := c.X-a.X, c.Y-a.Y
			t := (cx*ey - cy*ex) / denom
			u := (cx*dy - cy*dx) / denom
			if t > 1e-6 && t < 1.0-1e-6 && u >= -1e-6 && u <= 1.0+1e-6 {
				ts = append(ts, t)
			}
		}
	}
	// Insertion sort small parameter slice.
	for i := 1; i < len(ts); i++ {
		v := ts[i]
		j := i - 1
		for j >= 0 && ts[j] > v {
			ts[j+1] = ts[j]
			j--
		}
		ts[j+1] = v
	}
	for i := 0; i < len(ts)-1; i++ {
		t0, t1 := ts[i], ts[i+1]
		if t1-t0 < 1e-5 {
			continue
		}
		tm := 0.5 * (t0 + t1)
		mid := math3d.Vec2{X: a.X + tm*dx, Y: a.Y + tm*dy}
		p0 := math3d.Vec2{X: a.X + t0*dx, Y: a.Y + t0*dy}
		p1 := math3d.Vec2{X: a.X + t1*dx, Y: a.Y + t1*dy}
		if pointInAnyPoly2D(mid, blockers) {
			hidden = append(hidden, [2]math3d.Vec2{p0, p1})
		} else {
			visible = append(visible, [2]math3d.Vec2{p0, p1})
		}
	}
	return visible, hidden
}

func addHLRClippedLine(doc *vector.SheetDocument, a, b math3d.Vec2, blockers [][]math3d.Vec2, visLayer, hidLayer standards.LayerID) {
	vis, hid := clipSegmentOutsidePolys(a, b, blockers)
	if visLayer != "" {
		for _, seg := range vis {
			doc.AddLine(visLayer, seg[0].X, seg[0].Y, seg[1].X, seg[1].Y)
		}
	}
	if hidLayer != "" {
		for _, seg := range hid {
			doc.AddLine(hidLayer, seg[0].X, seg[0].Y, seg[1].X, seg[1].Y)
		}
	}
}

func addHLRClippedPolyline(doc *vector.SheetDocument, pts []math3d.Vec2, closed bool, blockers [][]math3d.Vec2, visLayer, hidLayer standards.LayerID) {
	if len(pts) < 2 {
		return
	}
	for i := 0; i < len(pts)-1; i++ {
		addHLRClippedLine(doc, pts[i], pts[i+1], blockers, visLayer, hidLayer)
	}
	if closed && len(pts) >= 3 {
		addHLRClippedLine(doc, pts[len(pts)-1], pts[0], blockers, visLayer, hidLayer)
	}
}

func evalGAFusBoundsAtX(samps []gaFusSample, xM float64) (yMin, yMax, zMin, zMax float64, ok bool) {
	if len(samps) < 2 {
		return 0, 0, 0, 0, false
	}
	if xM < samps[0].x-1e-4 || xM > samps[len(samps)-1].x+1e-4 {
		return 0, 0, 0, 0, false
	}
	for i := 0; i < len(samps)-1; i++ {
		a, b := samps[i], samps[i+1]
		if xM >= a.x-1e-5 && xM <= b.x+1e-5 {
			dx := b.x - a.x
			t := 0.0
			if math.Abs(dx) > 1e-6 {
				t = clampFloat((xM-a.x)/dx, 0, 1)
			}
			return lerp(a.yMin, b.yMin, t), lerp(a.yMax, b.yMax, t), lerp(a.zMin, b.zMin, t), lerp(a.zMax, b.zMax, t), true
		}
	}
	last := samps[len(samps)-1]
	return last.yMin, last.yMax, last.zMin, last.zMax, true
}

func drawChamferedHatch(doc *vector.SheetDocument, layer standards.LayerID, x0, y0, w, h, ch float64) {
	if w <= 0.6 || h <= 0.6 {
		return
	}
	ch = math.Min(ch, math.Min(w, h)*0.28)
	doc.AddPolyline(layer, []math3d.Vec2{
		{X: x0 + ch, Y: y0},
		{X: x0 + w - ch, Y: y0},
		{X: x0 + w, Y: y0 + ch},
		{X: x0 + w, Y: y0 + h - ch},
		{X: x0 + w - ch, Y: y0 + h},
		{X: x0 + ch, Y: y0 + h},
		{X: x0, Y: y0 + h - ch},
		{X: x0, Y: y0 + ch},
	}, true)
}

func drawGAFuselageSkinDetailTop(
	doc *vector.SheetDocument,
	samps []gaFusSample,
	isPrimary bool,
	isFighter bool,
	mapTop func(float64, float64) math3d.Vec2,
	tScale float64,
) {
	if len(samps) < 2 {
		return
	}
	xStart := samps[0].x
	xEnd := samps[len(samps)-1].x
	fLen := xEnd - xStart
	if fLen < 0.5 {
		return
	}
	// 1. Nose pitot / air-data probe extending forward of primary fuselage nose.
	if isPrimary {
		pNose := mapTop(xStart, 0.5*(samps[0].yMin+samps[0].yMax))
		pTip := mapTop(xStart-math.Min(0.75, 0.045*fLen), 0.5*(samps[0].yMin+samps[0].yMax))
		doc.AddLine(standards.LayerIMLVisible, pNose.X, pNose.Y, pTip.X, pTip.Y)
		// Dielectric radome hinge seam at ~13% fuselage length.
		if yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, xStart+0.13*fLen); ok && yHi-yLo > 0.08 {
			a, b := mapTop(xStart+0.13*fLen, yLo), mapTop(xStart+0.13*fLen, yHi)
			doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
		}
	}

	// 2. Circumferential structural station frame seams every ~1.35 m along fuselage.
	frameStep := clampFloat(fLen/12.0, 1.15, 1.50)
	for xM := xStart + frameStep; xM < xEnd-0.35*frameStep; xM += frameStep {
		yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, xM)
		if !ok || yHi-yLo < 0.08 {
			continue
		}
		a, b := mapTop(xM, yLo), mapTop(xM, yHi)
		doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
	}

	// 3. Dorsal spine longitudinal fairing lines, chamfered service hatches, NACA cooling louvres,
	// and engine bay maintenance door seams on primary fuselage.
	if isPrimary {
		// Dorsal spine access hatches at 44%, 56%, 68% length.
		for _, frac := range []float64{0.44, 0.56, 0.68} {
			x0M := xStart + frac*fLen
			x1M := x0M + 0.055*fLen
			yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, 0.5*(x0M+x1M))
			if !ok || yHi-yLo < 0.35 {
				continue
			}
			halfW := 0.20 * (yHi - yLo)
			p0 := mapTop(x0M, halfW)
			p1 := mapTop(x1M, -halfW)
			drawChamferedHatch(doc, standards.LayerIMLVisible,
				math.Min(p0.X, p1.X), math.Min(p0.Y, p1.Y),
				math.Abs(p1.X-p0.X), math.Abs(p1.Y-p0.Y), 0.7*tScale)
		}
		// Aft engine bay maintenance doors (port & starboard) + NACA flush cooling louvres.
		if isFighter {
			xBay0 := xStart + 0.72*fLen
			xBay1 := xStart + 0.88*fLen
			if yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, 0.5*(xBay0+xBay1)); ok && yHi-yLo > 0.45 {
				hw := 0.42 * (yHi - yLo)
				for _, sign := range []float64{1.0, -1.0} {
					pA := mapTop(xBay0, sign*hw*0.22)
					pB := mapTop(xBay1, sign*hw*0.86)
					drawChamferedHatch(doc, standards.LayerIMLVisible,
						math.Min(pA.X, pB.X), math.Min(pA.Y, pB.Y),
						math.Abs(pB.X-pA.X), math.Abs(pB.Y-pA.Y), 0.8*tScale)
					// 3 NACA cooling louvre slats forward of engine bay.
					for k := 0; k < 3; k++ {
						xl := xBay0 - (0.045-float64(k)*0.011)*fLen
						la := mapTop(xl, sign*hw*0.38)
						lb := mapTop(xl+0.008*fLen, sign*hw*0.64)
						doc.AddLine(standards.LayerIMLVisible, la.X, la.Y, lb.X, lb.Y)
					}
				}
			}
		}
		// Convergent-divergent exhaust nozzle turkey-feather radial petals at aft end.
		aft := samps[len(samps)-1]
		nozLen := math.Min(0.95, 0.065*fLen)
		if nozLen > 0.08 && aft.yMax-aft.yMin > 0.15 {
			nA, nB := mapTop(aft.x-nozLen, aft.yMin), mapTop(aft.x-nozLen, aft.yMax)
			doc.AddLine(standards.LayerIMLVisible, nA.X, nA.Y, nB.X, nB.Y)
			for k := 1; k <= 7; k++ {
				frac := float64(k) / 8.0
				y0 := lerp(aft.yMin, aft.yMax, frac)
				y1 := lerp(aft.yMin*0.92, aft.yMax*0.92, frac)
				p0 := mapTop(aft.x-nozLen, y0)
				p1 := mapTop(aft.x, y1)
				doc.AddLine(standards.LayerIMLVisible, p0.X, p0.Y, p1.X, p1.Y)
			}
		}
	}
}

func drawGACanopyInteriorTop(doc *vector.SheetDocument, samps []gaFusSample, mapTop func(float64, float64) math3d.Vec2) {
	if len(samps) < 2 {
		return
	}
	x0, x1 := samps[0].x, samps[len(samps)-1].x
	cLen := x1 - x0
	if cLen < 0.3 {
		return
	}
	// Windshield arch bow at 24% & aft canopy latch frame at 76%.
	for _, fr := range []float64{0.24, 0.76} {
		if yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, x0+fr*cLen); ok && yHi-yLo > 0.08 {
			a, b := mapTop(x0+fr*cLen, yLo), mapTop(x0+fr*cLen, yHi)
			doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
		}
	}
	// Instrument glare shield + HUD combiner glass + ACES II ejection seat headrest & back.
	yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, x0+0.48*cLen)
	if !ok || yHi-yLo < 0.15 {
		return
	}
	yc := 0.5 * (yLo + yHi)
	hw := 0.5 * (yHi - yLo)
	// HUD combiner rectangle.
	hA, hB := mapTop(x0+0.18*cLen, yc-hw*0.26), mapTop(x0+0.28*cLen, yc+hw*0.26)
	doc.AddRect(standards.LayerIMLVisible, math.Min(hA.X, hB.X), math.Min(hA.Y, hB.Y), math.Abs(hB.X-hA.X), math.Abs(hB.Y-hA.Y))
	// ACES II seat headrest & shoulder bolster.
	sA, sB := mapTop(x0+0.44*cLen, yc-hw*0.42), mapTop(x0+0.64*cLen, yc+hw*0.42)
	doc.AddRect(standards.LayerIMLVisible, math.Min(sA.X, sB.X), math.Min(sA.Y, sB.Y), math.Abs(sB.X-sA.X), math.Abs(sB.Y-sA.Y))
	hrA, hrB := mapTop(x0+0.55*cLen, yc-hw*0.24), mapTop(x0+0.63*cLen, yc+hw*0.24)
	doc.AddRect(standards.LayerIMLVisible, math.Min(hrA.X, hrB.X), math.Min(hrA.Y, hrB.Y), math.Abs(hrB.X-hrA.X), math.Abs(hrB.Y-hrA.Y))
}

func drawGAFallbackCockpitTop(doc *vector.SheetDocument, samps []gaFusSample, mapTop func(float64, float64) math3d.Vec2) {
	xStart, xEnd := samps[0].x, samps[len(samps)-1].x
	fLen := xEnd - xStart
	x0, x1 := xStart+0.17*fLen, xStart+0.36*fLen
	yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, 0.5*(x0+x1))
	if !ok || yHi-yLo < 0.3 {
		return
	}
	yc := 0.5 * (yLo + yHi)
	hw := 0.28 * (yHi - yLo)
	poly := []math3d.Vec2{
		mapTop(x0, yc),
		mapTop(x0+0.25*(x1-x0), yc+hw),
		mapTop(x0+0.78*(x1-x0), yc+hw*0.85),
		mapTop(x1, yc),
		mapTop(x0+0.78*(x1-x0), yc-hw*0.85),
		mapTop(x0+0.25*(x1-x0), yc-hw),
	}
	doc.AddPolyline(standards.LayerIMLVisible, poly, true)
	a, b := mapTop(x0+0.25*(x1-x0), yc-hw), mapTop(x0+0.25*(x1-x0), yc+hw)
	doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
}

func drawGAFuselageSkinDetailSide(
	doc *vector.SheetDocument,
	samps []gaFusSample,
	isPrimary bool,
	isFighter bool,
	mapSide func(float64, float64) math3d.Vec2,
	tScale float64,
) {
	if len(samps) < 2 {
		return
	}
	xStart, xEnd := samps[0].x, samps[len(samps)-1].x
	fLen := xEnd - xStart
	if fLen < 0.5 {
		return
	}
	// Longitudinal chine / spine crease line.
	chinePts := make([]math3d.Vec2, 0, len(samps))
	for _, sp := range samps {
		chinePts = append(chinePts, mapSide(sp.x, sp.zc))
	}
	doc.AddPolyline(standards.LayerIMLVisible, chinePts, false)

	// Nose pitot probe & radome hinge seam.
	if isPrimary {
		pNose := mapSide(xStart, samps[0].zc)
		pTip := mapSide(xStart-math.Min(0.75, 0.045*fLen), samps[0].zc)
		doc.AddLine(standards.LayerIMLVisible, pNose.X, pNose.Y, pTip.X, pTip.Y)
		if _, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, xStart+0.13*fLen); ok && zHi-zLo > 0.08 {
			a, b := mapSide(xStart+0.13*fLen, zLo), mapSide(xStart+0.13*fLen, zHi)
			doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
		}
	}

	// Circumferential structural station frame seams every ~1.35 m.
	frameStep := clampFloat(fLen/12.0, 1.15, 1.50)
	for xM := xStart + frameStep; xM < xEnd-0.35*frameStep; xM += frameStep {
		_, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, xM)
		if !ok || zHi-zLo < 0.08 {
			continue
		}
		a, b := mapSide(xM, zLo), mapSide(xM, zHi)
		doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
	}

	if isPrimary && isFighter {
		// EOTS chin sensor window under forward fuselage (~18-22% length).
		xE0, xE1 := xStart+0.17*fLen, xStart+0.22*fLen
		if _, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, 0.5*(xE0+xE1)); ok && zHi-zLo > 0.25 {
			drop := math.Min(0.18, 0.14*(zHi-zLo))
			doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
				mapSide(xE0, zLo),
				mapSide(xE0+0.25*(xE1-xE0), zLo-drop),
				mapSide(xE1-0.20*(xE1-xE0), zLo-drop),
				mapSide(xE1, zLo),
			}, false)
		}
		// Side avionics / gun / engine-bay maintenance hatches & NACA cooling louvres.
		for _, frac := range []float64{0.38, 0.54, 0.74} {
			hx0 := xStart + frac*fLen
			hx1 := hx0 + 0.07*fLen
			_, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, 0.5*(hx0+hx1))
			if !ok || zHi-zLo < 0.35 {
				continue
			}
			zc := 0.5 * (zLo + zHi)
			hh := 0.22 * (zHi - zLo)
			pA, pB := mapSide(hx0, zc-hh), mapSide(hx1, zc+hh)
			drawChamferedHatch(doc, standards.LayerIMLVisible,
				math.Min(pA.X, pB.X), math.Min(pA.Y, pB.Y),
				math.Abs(pB.X-pA.X), math.Abs(pB.Y-pA.Y), 0.7*tScale)
		}
		// Convergent-divergent exhaust nozzle petals at aft fuselage.
		aft := samps[len(samps)-1]
		nozLen := math.Min(0.95, 0.065*fLen)
		if nozLen > 0.08 && aft.zMax-aft.zMin > 0.15 {
			nA, nB := mapSide(aft.x-nozLen, aft.zMin), mapSide(aft.x-nozLen, aft.zMax)
			doc.AddLine(standards.LayerIMLVisible, nA.X, nA.Y, nB.X, nB.Y)
			for k := 1; k <= 5; k++ {
				fr := float64(k) / 6.0
				z0 := lerp(aft.zMin, aft.zMax, fr)
				z1 := lerp(aft.zMin+0.08*(aft.zMax-aft.zMin), aft.zMax-0.08*(aft.zMax-aft.zMin), fr)
				p0, p1 := mapSide(aft.x-nozLen, z0), mapSide(aft.x, z1)
				doc.AddLine(standards.LayerIMLVisible, p0.X, p0.Y, p1.X, p1.Y)
			}
		}
	}
}

func drawGACanopyInteriorSide(doc *vector.SheetDocument, samps []gaFusSample, mapSide func(float64, float64) math3d.Vec2) {
	if len(samps) < 2 {
		return
	}
	x0, x1 := samps[0].x, samps[len(samps)-1].x
	cLen := x1 - x0
	if cLen < 0.3 {
		return
	}
	// Canopy sill latch line along lower rim.
	sillPts := make([]math3d.Vec2, 0, len(samps))
	for _, sp := range samps {
		sillPts = append(sillPts, mapSide(sp.x, sp.zMin+0.08*(sp.zMax-sp.zMin)))
	}
	doc.AddPolyline(standards.LayerIMLVisible, sillPts, false)
	// Windshield arch bow (24%) & aft frame (78%).
	for _, fr := range []float64{0.24, 0.78} {
		if _, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, x0+fr*cLen); ok && zHi-zLo > 0.08 {
			a, b := mapSide(x0+fr*cLen, zLo), mapSide(x0+(fr+0.04)*cLen, zHi)
			doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
		}
	}
	// Instrument glare shield, HUD glass combiner (angled 45 deg), and inclined ACES II ejection seat.
	_, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, x0+0.48*cLen)
	if !ok || zHi-zLo < 0.15 {
		return
	}
	h := zHi - zLo
	// Instrument glare shield & angled HUD combiner glass.
	gA := mapSide(x0+0.12*cLen, zLo+0.12*h)
	gB := mapSide(x0+0.27*cLen, zLo+0.34*h)
	doc.AddLine(standards.LayerIMLVisible, gA.X, gA.Y, gB.X, gB.Y)
	hudA := mapSide(x0+0.20*cLen, zLo+0.32*h)
	hudB := mapSide(x0+0.28*cLen, zLo+0.64*h)
	doc.AddLine(standards.LayerIMLVisible, hudA.X, hudA.Y, hudB.X, hudB.Y)
	// ACES II ejection seat inclined seat back + headrest box.
	seatBot := mapSide(x0+0.46*cLen, zLo+0.10*h)
	seatTop := mapSide(x0+0.58*cLen, zLo+0.80*h)
	seatHead := mapSide(x0+0.64*cLen, zLo+0.78*h)
	seatBack := mapSide(x0+0.54*cLen, zLo+0.10*h)
	doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{seatBot, seatTop, seatHead, seatBack}, true)
}

func drawGAFallbackCockpitSide(doc *vector.SheetDocument, samps []gaFusSample, mapSide func(float64, float64) math3d.Vec2) {
	xStart, xEnd := samps[0].x, samps[len(samps)-1].x
	fLen := xEnd - xStart
	x0, x1 := xStart+0.17*fLen, xStart+0.36*fLen
	_, _, _, zHi, ok := evalGAFusBoundsAtX(samps, 0.5*(x0+x1))
	if !ok {
		return
	}
	// Draw crisp windshield bow + HUD + headrest inside upper forward fuselage.
	hudA := mapSide(x0+0.22*(x1-x0), zHi-0.18)
	hudB := mapSide(x0+0.30*(x1-x0), zHi-0.04)
	doc.AddLine(standards.LayerIMLVisible, hudA.X, hudA.Y, hudB.X, hudB.Y)
	seatA := mapSide(x0+0.52*(x1-x0), zHi-0.22)
	seatB := mapSide(x0+0.62*(x1-x0), zHi-0.03)
	doc.AddLine(standards.LayerIMLVisible, seatA.X, seatA.Y, seatB.X, seatB.Y)
}

func drawAftNozzleRings(doc *vector.SheetDocument, cx, cy, r float64) {
	if r <= 0.8 {
		return
	}
	// Outer turkey-feather shroud, nozzle throat ring, afterburner flameholder ring, & center cone.
	doc.AddCircle(standards.LayerOMLVisible, cx, cy, r)
	doc.AddCircle(standards.LayerIMLVisible, cx, cy, r*0.80)
	doc.AddCircle(standards.LayerIMLVisible, cx, cy, r*0.52)
	doc.AddCircle(standards.LayerIMLVisible, cx, cy, r*0.22)
	// 18 radial convergent-divergent nozzle petals + 6 flameholder radial spokes.
	for k := 0; k < 18; k++ {
		ang := float64(k) * 2.0 * math.Pi / 18.0
		doc.AddLine(standards.LayerIMLVisible,
			cx+r*0.80*math.Cos(ang), cy+r*0.80*math.Sin(ang),
			cx+r*math.Cos(ang), cy+r*math.Sin(ang))
		if k%3 == 0 {
			doc.AddLine(standards.LayerIMLVisible,
				cx+r*0.22*math.Cos(ang), cy+r*0.22*math.Sin(ang),
				cx+r*0.52*math.Cos(ang), cy+r*0.52*math.Sin(ang))
		}
	}
}

func drawCGTargetSymbol(doc *vector.SheetDocument, cx, cy, r float64) {
	doc.AddCircle(standards.LayerDimGDT, cx, cy, r)
	doc.AddLine(standards.LayerDimGDT, cx-r*1.5, cy, cx+r*1.5, cy)
	doc.AddLine(standards.LayerDimGDT, cx, cy-r*1.5, cx, cy+r*1.5)
	// Fill top-right (0..90 deg) and bottom-left (180..270 deg) quadrants.
	for _, startDeg := range []float64{0, 180} {
		pts := make([]math3d.Vec2, 0, 10)
		pts = append(pts, math3d.Vec2{X: cx, Y: cy})
		for i := 0; i <= 8; i++ {
			ang := (startDeg + float64(i)*90.0/8.0) * math.Pi / 180.0
			pts = append(pts, math3d.Vec2{X: cx + r*math.Cos(ang), Y: cy + r*math.Sin(ang)})
		}
		doc.AddFilledPolygon(standards.LayerDimGDT, pts)
	}
}

// drawNPMarkerSymbol draws a crisp aerospace Aerodynamic Neutral Point (NP)
// triangle datum symbol with vertical reference crosshair and "NP" tag.
func drawNPMarkerSymbol(doc *vector.SheetDocument, cx, cy, r, tScale float64) {
	tri := []math3d.Vec2{
		{X: cx, Y: cy + r*1.15},
		{X: cx - r*0.95, Y: cy - r*0.85},
		{X: cx + r*0.95, Y: cy - r*0.85},
	}
	doc.AddPolyline(standards.LayerDimGDT, tri, true)
	doc.AddLine(standards.LayerDimGDT, cx, cy-r*1.55, cx, cy+r*1.55)
	doc.AddLine(standards.LayerDimGDT, cx-r*1.3, cy, cx+r*1.3, cy)
	doc.AddText(standards.LayerDimGDT, cx, cy+r*1.85, 3.2*tScale, vector.AlignCenter, "NP", true)
}

type sheetFeasibilityMetrics struct {
	dfmBuildable    bool
	dfmBlockers     int
	cgXM            float64
	npXM            float64
	staticMarginPct float64
	twDry           float64
	twAB            float64
	airflowOK       bool
	airflowSummary  string
	ldMaxEst        float64
	wingLoadingKgM2 float64
	verdict         string
}

func estimateSheetNeutralPointX(m *model.AircraftModel) float64 {
	if m == nil {
		return 0
	}
	fallback := finiteOr(m.Ref.MRCCAD.X, 0)
	var sumW, sumWX float64
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role == "vstab" || role == "winglet" {
			continue
		}
		var halfArea, macNum, macXNum float64
		curX := w.OriginCAD.X
		for i := 1; i < len(w.Sections); i++ {
			prev := w.Sections[i-1]
			sec := w.Sections[i]
			ds := sec.SpanY - prev.SpanY
			cosD := math.Cos(sec.Dihedral)
			if role == "vtail" && math.Abs(sec.Dihedral) < 1e-6 {
				cosD = math.Cos(math.Pi * 0.25)
			}
			tanSw := math.Tan(clampFloat(sec.SweepRad, -1.5, 1.5))
			nextX := curX + ds*tanSw + sec.SweepFrac*(prev.Chord-sec.Chord)
			projH := math.Abs(ds * cosD)
			if projH > 1e-9 && prev.Chord > 1e-9 {
				c0, c1 := prev.Chord, sec.Chord
				segArea := 0.5 * (c0 + c1) * projH
				lam := c1 / c0
				segMAC := (2.0 / 3.0) * c0 * (1.0 + lam + lam*lam) / (1.0 + lam)
				etaMAC := (1.0 + 2.0*lam) / (3.0 * (1.0 + lam))
				leX := curX + etaMAC*(nextX-curX)
				halfArea += segArea
				macNum += segArea * segMAC
				macXNum += segArea * leX
			}
			curX = nextX
		}
		if halfArea <= 1e-9 {
			continue
		}
		area := halfArea
		if w.Symmetric {
			area *= 2.0
		}
		surfMAC := macNum / halfArea
		surfACX := (macXNum / halfArea) + 0.25*surfMAC
		eff := 1.0
		if role == "hstab" || role == "vtail" {
			eff = 0.85
		}
		sumW += eff * area
		sumWX += eff * area * surfACX
	}
	if sumW > 1e-9 {
		return finiteOr(sumWX/sumW, fallback)
	}
	return fallback
}
