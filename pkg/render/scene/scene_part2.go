package scene

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

func newMonoCubicSpline(x, y []float64) monoCubicSpline {
	n := len(x)
	if n < 2 || len(y) != n {
		return monoCubicSpline{x: x, y: y}
	}
	m := make([]float64, n)
	if n == 2 {
		h := x[1] - x[0]
		if h > 1e-9 {
			slope := (y[1] - y[0]) / h
			m[0], m[1] = slope, slope
		}
		return monoCubicSpline{x: x, y: y, m: m}
	}

	h := make([]float64, n-1)
	delta := make([]float64, n-1)
	for i := 0; i < n-1; i++ {
		h[i] = x[i+1] - x[i]
		if h[i] > 1e-9 {
			delta[i] = (y[i+1] - y[i]) / h[i]
		}
	}

	// Interior tangents via weighted harmonic mean (Brodlie / Fritsch-Butland).
	for i := 1; i < n-1; i++ {
		if h[i-1] <= 1e-9 || h[i] <= 1e-9 || delta[i-1]*delta[i] <= 0 {
			m[i] = 0
			continue
		}
		w1 := 2*h[i] + h[i-1]
		w2 := h[i] + 2*h[i-1]
		m[i] = (w1 + w2) / (w1/delta[i-1] + w2/delta[i])
	}

	// One-sided non-overshooting endpoint tangents (clamped at poles and shoulders).
	if h[0] > 1e-9 && h[1] > 1e-9 {
		m0 := ((2*h[0]+h[1])*delta[0] - h[0]*delta[1]) / (h[0] + h[1])
		if m0*delta[0] <= 0 {
			m0 = 0
		} else if math.Abs(m0) > 2.5*math.Abs(delta[0]) {
			m0 = math.Copysign(2.5*math.Abs(delta[0]), delta[0])
		}
		m[0] = m0
	} else if h[0] > 1e-9 {
		m[0] = delta[0]
	}

	last := n - 1
	if h[last-1] > 1e-9 && h[last-2] > 1e-9 {
		mn := ((2*h[last-1]+h[last-2])*delta[last-1] - h[last-1]*delta[last-2]) / (h[last-1] + h[last-2])
		if mn*delta[last-1] <= 0 {
			mn = 0
		} else if math.Abs(mn) > 2.5*math.Abs(delta[last-1]) {
			mn = math.Copysign(2.5*math.Abs(delta[last-1]), delta[last-1])
		}
		m[last] = mn
	} else if h[last-1] > 1e-9 {
		m[last] = delta[last-1]
	}

	// Fritsch-Carlson monotonicity clamp + shoulder tangent guard on every bay.
	for i := 0; i < n-1; i++ {
		if h[i] <= 1e-9 || math.Abs(delta[i]) < 1e-12 {
			m[i] = 0
			m[i+1] = 0
			continue
		}
		alpha := m[i] / delta[i]
		beta := m[i+1] / delta[i]
		if alpha < 0 {
			alpha = 0
			m[i] = 0
		}
		if beta < 0 {
			beta = 0
			m[i+1] = 0
		}
		if alpha == 0 && beta > 2.0 {
			beta = 2.0
			m[i+1] = beta * delta[i]
		} else if beta == 0 && alpha > 2.0 {
			alpha = 2.0
			m[i] = alpha * delta[i]
		}
		if s2 := alpha*alpha + beta*beta; s2 > 9.0 {
			tau := 3.0 / math.Sqrt(s2)
			m[i] = tau * alpha * delta[i]
			m[i+1] = tau * beta * delta[i]
		}
	}

	return monoCubicSpline{x: x, y: y, m: m}
}

func (s monoCubicSpline) evalBay(i int, t float64) float64 {
	if t <= 0 {
		return s.y[i]
	}
	if t >= 1 {
		return s.y[i+1]
	}
	h := s.x[i+1] - s.x[i]
	if h <= 1e-9 {
		return s.y[i] + t*(s.y[i+1]-s.y[i])
	}
	t2 := t * t
	t3 := t2 * t
	h00 := 2*t3 - 3*t2 + 1
	h10 := t3 - 2*t2 + t
	h01 := -2*t3 + 3*t2
	h11 := t3 - t2
	return h00*s.y[i] + h10*h*s.m[i] + h01*s.y[i+1] + h11*h*s.m[i+1]
}

func baySubdivisions(f model.FuselageSpec, s0, s1 model.FuselageSection, globalBayIdx int) int {
	if math.Abs(s1.StationX-s0.StationX) <= 1e-4 {
		return 1
	}
	maxW := math.Max(s0.Width, s1.Width)
	maxH := math.Max(s0.Height, s1.Height)
	rapidTaper := (maxW > 1e-4 && math.Abs(s1.Width-s0.Width)/maxW > 0.35) ||
		(maxH > 1e-4 && math.Abs(s1.Height-s0.Height)/maxH > 0.35)
	if f.IsCanopy() || globalBayIdx <= 2 || rapidTaper {
		return 10
	}
	return 7
}

func lerpExp(e0, e1, t float64) float64 {
	if e0 <= 0 {
		e0 = 2.0
	}
	if e1 <= 0 {
		e1 = 2.0
	}
	return e0 + t*(e1-e0)
}

type fuselageRunSplines struct {
	secs       []model.FuselageSection
	xs         []float64
	wSpline    monoCubicSpline
	hSpline    monoCubicSpline
	czSpline   monoCubicSpline
	frontPole  sceneParametricPoleBay
	rearPole   sceneParametricPoleBay
	anyContour bool
	ySplines   []monoCubicSpline
	zSplines   []monoCubicSpline
}

func newClosedRunSplines(secs []model.FuselageSection, nSeg int) fuselageRunSplines {
	n := len(secs)
	xs := make([]float64, n)
	ws := make([]float64, n)
	hs := make([]float64, n)
	czs := make([]float64, n)
	anyContour := false
	for i, s := range secs {
		xs[i] = s.StationX
		if (i == 0 || i == n-1) && isSceneFuselagePoleSection(s) {
			ws[i] = 0
			hs[i] = 0
		} else {
			ws[i] = math.Max(0, s.Width)
			hs[i] = math.Max(0, s.Height)
		}
		czs[i] = s.CenterZ
		if len(s.ContourYZ) >= 3 {
			anyContour = true
		}
	}
	wSpline := newMonoCubicSpline(xs, ws)
	hSpline := newMonoCubicSpline(xs, hs)
	czSpline := newMonoCubicSpline(xs, czs)
	rs := fuselageRunSplines{
		secs:       secs,
		xs:         xs,
		wSpline:    wSpline,
		hSpline:    hSpline,
		czSpline:   czSpline,
		frontPole:  buildSceneParametricPoleBay(secs, xs, ws, hs, wSpline.m, hSpline.m, false),
		rearPole:   buildSceneParametricPoleBay(secs, xs, ws, hs, wSpline.m, hSpline.m, true),
		anyContour: anyContour,
	}
	if anyContour {
		secRings := make([][][2]float64, n)
		for i, s := range secs {
			if (i == 0 || i == n-1) && isSceneFuselagePoleSection(s) {
				py, pz := model.FuselageSectionLocalCenterYZ(s)
				ring := make([][2]float64, nSeg)
				for k := range ring {
					ring[k] = [2]float64{py, pz}
				}
				secRings[i] = ring
			} else {
				secRings[i] = evalClosedSectionYZ(s, nSeg, true)
			}
		}
		rs.ySplines = make([]monoCubicSpline, nSeg)
		rs.zSplines = make([]monoCubicSpline, nSeg)
		ys := make([]float64, n)
		zs := make([]float64, n)
		for k := 0; k < nSeg; k++ {
			for i := range secs {
				ys[i] = secRings[i][k][0]
				zs[i] = secRings[i][k][1]
			}
			yCopy := append([]float64(nil), ys...)
			zCopy := append([]float64(nil), zs...)
			rs.ySplines[k] = newMonoCubicSpline(xs, yCopy)
			rs.zSplines[k] = newMonoCubicSpline(xs, zCopy)
		}
	}
	return rs
}

func (rs *fuselageRunSplines) evalClosedRing(origin math3d.Vec3, bay int, t float64, nSeg int) []math3d.Vec3 {
	pts := make([]math3d.Vec3, nSeg)
	rs.evalClosedRingInto(origin, bay, t, nSeg, pts)
	return pts
}

func (rs *fuselageRunSplines) poleBayParams(f model.FuselageSpec, bay, globalBayIdx int) []float64 {
	useFront := bay == 0 && rs.frontPole.active
	useRear := bay == len(rs.secs)-2 && rs.rearPole.active && !useFront
	if useFront || useRear {
		rounded := (useFront && rs.frontPole.rounded) || (useRear && rs.rearPole.rounded)
		subs := 12
		if !rounded {
			subs = baySubdivisions(f, rs.secs[bay], rs.secs[bay+1], globalBayIdx)
		}
		us := make([]float64, subs)
		for sub := 1; sub <= subs; sub++ {
			if sub == subs {
				us[sub-1] = 1.0
			} else {
				us[sub-1] = float64(sub) / float64(subs)
			}
		}
		return us
	}
	return closedBayParamsForSections(f, rs.secs[bay], rs.secs[bay+1], globalBayIdx)
}

func (rs *fuselageRunSplines) evalClosedRingInto(origin math3d.Vec3, bay int, t float64, nSeg int, pts []math3d.Vec3) {
	s0, s1 := rs.secs[bay], rs.secs[bay+1]
	hBay := rs.xs[bay+1] - rs.xs[bay]
	useFrontPole := bay == 0 && rs.frontPole.active
	useRearPole := bay == len(rs.secs)-2 && rs.rearPole.active && !useFrontPole

	var x, cz, xFrac float64
	switch {
	case useFrontPole:
		xFrac = rs.frontPole.evalXFrac(t)
		x = rs.xs[0] + hBay*xFrac
		cz = rs.frontPole.evalCenter(t, rs.czSpline.y[0], rs.czSpline.y[1], rs.czSpline.m[1], hBay, false)
	case useRearPole:
		v := 1.0 - t
		xFrac = 1.0 - rs.rearPole.evalXFrac(v)
		x = rs.xs[bay+1] - hBay*rs.rearPole.evalXFrac(v)
		cz = rs.rearPole.evalCenter(v, rs.czSpline.y[bay+1], rs.czSpline.y[bay], rs.czSpline.m[bay], hBay, true)
	default:
		xFrac = t
		x = rs.xs[bay] + t*hBay
		cz = rs.czSpline.evalBay(bay, t)
	}

	if (t <= 1e-9 && isSceneFuselagePoleSection(s0)) || (t >= 1.0-1e-9 && isSceneFuselagePoleSection(s1)) {
		sec := s0
		if t >= 1.0-1e-9 {
			sec = s1
		}
		poleY, poleZ := model.FuselageSectionLocalCenterYZ(sec)
		pole := math3d.Vec3{
			X: origin.X + x,
			Y: origin.Y + poleY,
			Z: origin.Z + cz + poleZ,
		}
		for k := 0; k < nSeg; k++ {
			pts[k] = pole
		}
		return
	}

	if rs.anyContour {
		for k := 0; k < nSeg; k++ {
			var y, z float64
			switch {
			case useFrontPole:
				y = rs.frontPole.evalContourCoord(t, rs.ySplines[k].y[0], rs.ySplines[k].y[1], rs.ySplines[k].m[1], hBay, false)
				z = rs.frontPole.evalContourCoord(t, rs.zSplines[k].y[0], rs.zSplines[k].y[1], rs.zSplines[k].m[1], hBay, false)
			case useRearPole:
				v := 1.0 - t
				y = rs.rearPole.evalContourCoord(v, rs.ySplines[k].y[bay+1], rs.ySplines[k].y[bay], rs.ySplines[k].m[bay], hBay, true)
				z = rs.rearPole.evalContourCoord(v, rs.zSplines[k].y[bay+1], rs.zSplines[k].y[bay], rs.zSplines[k].m[bay], hBay, true)
			default:
				y = rs.ySplines[k].evalBay(bay, t)
				z = rs.zSplines[k].evalBay(bay, t)
			}
			pts[k] = math3d.Vec3{
				X: origin.X + x,
				Y: origin.Y + y,
				Z: origin.Z + cz + z,
			}
		}
		return
	}

	var w, h float64
	switch {
	case useFrontPole:
		w = math.Max(0, rs.wSpline.y[1]*rs.frontPole.evalScale(t, rs.frontPole.kW))
		h = math.Max(0, rs.hSpline.y[1]*rs.frontPole.evalScale(t, rs.frontPole.kH))
	case useRearPole:
		v := 1.0 - t
		w = math.Max(0, rs.wSpline.y[bay]*rs.rearPole.evalScale(v, rs.rearPole.kW))
		h = math.Max(0, rs.hSpline.y[bay]*rs.rearPole.evalScale(v, rs.rearPole.kH))
	default:
		w = math.Max(0, rs.wSpline.evalBay(bay, t))
		h = math.Max(0, rs.hSpline.evalBay(bay, t))
	}
	expTop := lerpExp(s0.ExpTop, s1.ExpTop, xFrac)
	expBot := lerpExp(s0.ExpBot, s1.ExpBot, xFrac)
	sec0 := model.FuselageSection{
		StationX: x,
		CenterZ:  cz,
		Width:    w,
		Height:   h,
		Shape:    s0.Shape,
		ExpTop:   expTop,
		ExpBot:   expBot,
	}
	blendShape := s0.Shape != s1.Shape && xFrac > 0 && xFrac < 1
	var sec1 model.FuselageSection
	if blendShape {
		sec1 = sec0
		sec1.Shape = s1.Shape
	} else if xFrac >= 1 {
		sec0.Shape = s1.Shape
	}

	for k := 0; k < nSeg; k++ {
		th := math.Pi*0.5 + 2.0*math.Pi*float64(k)/float64(nSeg)
		y, z := EvaluateFuselageSectionPoint(sec0, th)
		if blendShape {
			y1, z1 := EvaluateFuselageSectionPoint(sec1, th)
			y += xFrac * (y1 - y)
			z += xFrac * (z1 - z)
		}
		pts[k] = math3d.Vec3{
			X: origin.X + x,
			Y: origin.Y + y,
			Z: origin.Z + cz + z,
		}
	}
}

func newOpenRunSplines(
	secs []model.FuselageSection,
	startDegs, endDegs []float64,
	nArc int,
) fuselageRunSplines {
	n := len(secs)
	xs := make([]float64, n)
	ws := make([]float64, n)
	hs := make([]float64, n)
	czs := make([]float64, n)
	anyContour := false
	for i, s := range secs {
		xs[i] = s.StationX
		ws[i] = math.Max(0, s.Width)
		hs[i] = math.Max(0, s.Height)
		czs[i] = s.CenterZ
		if len(s.ContourYZ) >= 3 {
			anyContour = true
		}
	}
	rs := fuselageRunSplines{
		secs:       secs,
		xs:         xs,
		wSpline:    newMonoCubicSpline(xs, ws),
		hSpline:    newMonoCubicSpline(xs, hs),
		czSpline:   newMonoCubicSpline(xs, czs),
		anyContour: anyContour,
	}
	if anyContour {
		nPts := nArc + 1
		rs.ySplines = make([]monoCubicSpline, nPts)
		rs.zSplines = make([]monoCubicSpline, nPts)
		tables := make([]contourArcTable, n)
		hasTable := make([]bool, n)
		for i, s := range secs {
			if len(s.ContourYZ) >= 3 {
				tables[i] = newContourArcTable(s.ContourYZ, false)
				hasTable[i] = true
			}
		}
		ys := make([]float64, n)
		zs := make([]float64, n)
		for k := 0; k <= nArc; k++ {
			frac := float64(k) / float64(nArc)
			for i, s := range secs {
				if hasTable[i] {
					y, z := tables[i].sample(frac)
					ys[i], zs[i] = applySectionTransformYZ(s, y, z)
				} else {
					stRad := startDegs[i] * math.Pi / 180.0
					enRad := endDegs[i] * math.Pi / 180.0
					ys[i], zs[i] = evaluateSectionArcPoint(s, frac, stRad, enRad, true)
				}
			}
			yCopy := append([]float64(nil), ys...)
			zCopy := append([]float64(nil), zs...)
			rs.ySplines[k] = newMonoCubicSpline(xs, yCopy)
			rs.zSplines[k] = newMonoCubicSpline(xs, zCopy)
		}
	}
	return rs
}

func (rs *fuselageRunSplines) evalOpenArcPair(
	origin math3d.Vec3,
	bay int,
	t float64,
	startDeg, endDeg, thickness float64,
	nArc int,
) (outer, inner []math3d.Vec3) {
	s0, s1 := rs.secs[bay], rs.secs[bay+1]
	x := rs.xs[bay] + t*(rs.xs[bay+1]-rs.xs[bay])
	cz := rs.czSpline.evalBay(bay, t)

	outer = make([]math3d.Vec3, nArc+1)
	inner = make([]math3d.Vec3, nArc+1)

	var sec0, sec1 model.FuselageSection
	var blendShape bool
	startRad := startDeg * math.Pi / 180.0
	endRad := endDeg * math.Pi / 180.0
	if !rs.anyContour {
		w := math.Max(0, rs.wSpline.evalBay(bay, t))
		h := math.Max(0, rs.hSpline.evalBay(bay, t))
		sec0 = model.FuselageSection{
			StationX: x,
			CenterZ:  cz,
			Width:    w,
			Height:   h,
			Shape:    s0.Shape,
			ExpTop:   lerpExp(s0.ExpTop, s1.ExpTop, t),
			ExpBot:   lerpExp(s0.ExpBot, s1.ExpBot, t),
		}
		blendShape = s0.Shape != s1.Shape && t > 0 && t < 1
		if blendShape {
			sec1 = sec0
			sec1.Shape = s1.Shape
		} else if t >= 1 {
			sec0.Shape = s1.Shape
		}
	}

	outerYZ := make([][2]float64, nArc+1)
	for k := 0; k <= nArc; k++ {
		var y, z float64
		if rs.anyContour {
			y = rs.ySplines[k].evalBay(bay, t)
			z = rs.zSplines[k].evalBay(bay, t)
		} else {
			frac := float64(k) / float64(nArc)
			y, z = evaluateSectionArcPoint(sec0, frac, startRad, endRad, true)
			if blendShape {
				y1, z1 := evaluateSectionArcPoint(sec1, frac, startRad, endRad, true)
				y += t * (y1 - y)
				z += t * (z1 - z)
			}
		}
		outerYZ[k] = [2]float64{y, z}
		outer[k] = math3d.Vec3{
			X: origin.X + x,
			Y: origin.Y + y,
			Z: origin.Z + cz + z,
		}
	}
	innerYZ := insetOpenArcYZ(outerYZ, thickness)
	for k := 0; k <= nArc; k++ {
		inner[k] = math3d.Vec3{
			X: origin.X + x,
			Y: origin.Y + innerYZ[k][0],
			Z: origin.Z + cz + innerYZ[k][1],
		}
	}
	return outer, inner
}

func appendOpenShellLoft(
	mb *MeshBuffer,
	f model.FuselageSpec,
	nSeg int,
	defaultStartDeg, defaultEndDeg float64,
	compID uint32,
	panelID *uint32,
) {
	if len(f.Sections) < 2 {
		return
	}
	thickness := f.ShellThicknessM
	if thickness <= 0 {
		thickness = 0.035
	}

	n := len(f.Sections)
	startDegs := make([]float64, n)
	endDegs := make([]float64, n)
	for i, s := range f.Sections {
		open, st, en := f.EffectiveOpenArc(s)
		if !open {
			st, en = defaultStartDeg, defaultEndDeg
		}
		startDegs[i], endDegs[i] = st, en
	}
	rs := newOpenRunSplines(f.Sections, startDegs, endDegs, nSeg)

	prevOut, prevIn := rs.evalOpenArcPair(f.OriginCAD, 0, 0.0, startDegs[0], endDegs[0], thickness, nSeg)
	// Front end-cap rim
	for k := 0; k < nSeg; k++ {
		appendQuad(mb, prevIn[k], prevIn[k+1], prevOut[k+1], prevOut[k], compID, panelID)
	}
	for i := 0; i < n-1; i++ {
		subs := baySubdivisions(f, f.Sections[i], f.Sections[i+1], i)
		for sub := 1; sub <= subs; sub++ {
			t := float64(sub) / float64(subs)
			stDeg := startDegs[i] + t*(startDegs[i+1]-startDegs[i])
			enDeg := endDegs[i] + t*(endDegs[i+1]-endDegs[i])
			curOut, curIn := rs.evalOpenArcPair(f.OriginCAD, i, t, stDeg, enDeg, thickness, nSeg)
			for k := 0; k < nSeg; k++ {
				// Outer skin (outward CCW)
				appendQuad(mb, prevOut[k], prevOut[k+1], curOut[k+1], curOut[k], compID, panelID)
				// Inner shell (inward CCW)
				appendQuad(mb, prevIn[k+1], prevIn[k], curIn[k], curIn[k+1], compID, panelID)
			}
			// Longitudinal rim caps along the two open edges
			appendQuad(mb, prevIn[0], prevOut[0], curOut[0], curIn[0], compID, panelID)
			appendQuad(mb, prevOut[nSeg], prevIn[nSeg], curIn[nSeg], curOut[nSeg], compID, panelID)
			prevOut, prevIn = curOut, curIn
		}
	}
	// Aft end-cap rim
	for k := 0; k < nSeg; k++ {
		appendQuad(mb, prevOut[k], prevOut[k+1], prevIn[k+1], prevIn[k], compID, panelID)
	}
}

func appendCanopyBox(mb *MeshBuffer, center, size math3d.Vec3, compID uint32, panelID *uint32) {
	hx, hy, hz := size.X*0.5, size.Y*0.5, size.Z*0.5
	v000 := math3d.Vec3{X: center.X - hx, Y: center.Y - hy, Z: center.Z - hz}
	v100 := math3d.Vec3{X: center.X + hx, Y: center.Y - hy, Z: center.Z - hz}
	v110 := math3d.Vec3{X: center.X + hx, Y: center.Y + hy, Z: center.Z - hz}
	v010 := math3d.Vec3{X: center.X - hx, Y: center.Y + hy, Z: center.Z - hz}
	v001 := math3d.Vec3{X: center.X - hx, Y: center.Y - hy, Z: center.Z + hz}
	v101 := math3d.Vec3{X: center.X + hx, Y: center.Y - hy, Z: center.Z + hz}
	v111 := math3d.Vec3{X: center.X + hx, Y: center.Y + hy, Z: center.Z + hz}
	v011 := math3d.Vec3{X: center.X - hx, Y: center.Y + hy, Z: center.Z + hz}

	appendQuad(mb, v001, v101, v111, v011, compID, panelID) // +Z top
	appendQuad(mb, v000, v010, v110, v100, compID, panelID) // -Z bottom
	appendQuad(mb, v100, v110, v111, v101, compID, panelID) // +X aft
	appendQuad(mb, v010, v000, v001, v011, compID, panelID) // -X front
	appendQuad(mb, v010, v011, v111, v110, compID, panelID) // +Y right
	appendQuad(mb, v000, v100, v101, v001, compID, panelID) // -Y left
}

func appendCanopyFuselage(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	// Pure hollow open-bottom optical glass arch shell (0..180 deg top arch, 48 segments).
	// Real cockpit interior geometry (ACES II ejection seat, consoles, HUD, dark tub)
	// comes from the recessed OpenLoop fuselage bay and installed cockpit hardware
	// so there are no duplicate translucent boxes or oversized hardcoded bows clipping the glass.
	canopyShell := f
	if canopyShell.ShellThicknessM <= 0 {
		canopyShell.ShellThicknessM = 0.022
	}
	appendOpenShellLoft(mb, canopyShell, fuselageOpenSegs, 0.0, 180.0, compID, panelID)
}

// poleFanRecord tracks a single-shared-apex fuselage pole triangle fan so
// analytical axial or per-wedge cone slope normals can be applied cleanly after
// ComputeSmoothNormals without radial normal pinching streaks.
type poleFanRecord struct {
	startTri    int
	triCount    int
	poleVertIdx uint32
	poleCorner  int
	axialDir    math3d.Vec3
	sharpCone   bool
}

func isSharpConePoleFan(pole math3d.Vec3, ring []math3d.Vec3, isAft bool) bool {
	n := len(ring)
	if n < 3 {
		return false
	}
	axial := math3d.Vec3{X: -1}
	if isAft {
		axial = math3d.Vec3{X: 1}
	}
	var sumDot float64
	valid := 0
	for k := 0; k < n; k++ {
		kn := (k + 1) % n
		var p0, p1, p2 math3d.Vec3
		if isAft {
			p0, p1, p2 = ring[k], ring[kn], pole
		} else {
			p0, p1, p2 = pole, ring[kn], ring[k]
		}
		cr := p1.Sub(p0).Cross(p2.Sub(p0))
		if l := cr.Norm(); l > 1e-12 {
			sumDot += cr.Scale(1.0 / l).Dot(axial)
			valid++
		}
	}
	if valid == 0 {
		return false
	}
	return (sumDot / float64(valid)) < 0.72
}

// appendPoleFan emits a watertight single-shared-apex triangle fan connecting
// ring to pole (zero duplicate apex vertices, outward CCW winding).
func appendPoleFan(
	mb *MeshBuffer,
	pole math3d.Vec3,
	ring []math3d.Vec3,
	isAft bool,
	compID, panelID uint32,
	forceSharp, forceRounded bool,
	poleRecs *[]poleFanRecord,
) {
	nSeg := len(ring)
	if nSeg < 3 {
		return
	}
	axial := math3d.Vec3{X: -1}
	poleCorner := 0
	if isAft {
		axial = math3d.Vec3{X: 1}
		poleCorner = 2
	}
	sharpCone := false
	switch {
	case forceSharp:
		sharpCone = true
	case forceRounded:
		sharpCone = false
	default:
		sharpCone = isSharpConePoleFan(pole, ring, isAft)
	}

	startTri := mb.TriangleCount()
	poleVertIdx := uint32(len(mb.Positions) / 3)
	mb.Positions = append(mb.Positions, float32(pole.X), float32(pole.Y), float32(pole.Z))
	mb.Normals = append(mb.Normals, float32(axial.X), float32(axial.Y), float32(axial.Z))

	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		var p0, p1, p2 math3d.Vec3
		if isAft {
			p0, p1, p2 = ring[k], ring[kn], pole
		} else {
			p0, p1, p2 = pole, ring[kn], ring[k]
		}
		e1x, e1y, e1z := p1.X-p0.X, p1.Y-p0.Y, p1.Z-p0.Z
		e2x, e2y, e2z := p2.X-p0.X, p2.Y-p0.Y, p2.Z-p0.Z
		nx := e1y*e2z - e1z*e2y
		ny := e1z*e2x - e1x*e2z
		nz := e1x*e2y - e1y*e2x
		var fnx, fny, fnz float32
		if l := math.Sqrt(nx*nx + ny*ny + nz*nz); l > 1e-12 {
			invL := 1.0 / l
			fnx, fny, fnz = float32(nx*invL), float32(ny*invL), float32(nz*invL)
		} else {
			fnx, fny, fnz = float32(axial.X), float32(axial.Y), float32(axial.Z)
		}

		vBase := uint32(len(mb.Positions) / 3)
		if isAft {
			mb.Positions = append(mb.Positions,
				float32(p0.X), float32(p0.Y), float32(p0.Z),
				float32(p1.X), float32(p1.Y), float32(p1.Z),
			)
			mb.Normals = append(mb.Normals, fnx, fny, fnz, fnx, fny, fnz)
			mb.Indices = append(mb.Indices, vBase, vBase+1, poleVertIdx)
		} else {
			mb.Positions = append(mb.Positions,
				float32(p1.X), float32(p1.Y), float32(p1.Z),
				float32(p2.X), float32(p2.Y), float32(p2.Z),
			)
			mb.Normals = append(mb.Normals, fnx, fny, fnz, fnx, fny, fnz)
			mb.Indices = append(mb.Indices, poleVertIdx, vBase, vBase+1)
		}
		mb.ComponentID = append(mb.ComponentID, compID)
		mb.PanelID = append(mb.PanelID, panelID)
	}
	if poleRecs != nil {
		*poleRecs = append(*poleRecs, poleFanRecord{
			startTri:    startTri,
			triCount:    nSeg,
			poleVertIdx: poleVertIdx,
			poleCorner:  poleCorner,
			axialDir:    axial,
			sharpCone:   sharpCone,
		})
	}
}

// AppendFuselageMesh appends a single fuselage (closed, open-shell, mixed closed +
// open-arc cockpit bay, open aft exhaust shroud, or open nose intake shroud) to mb.
func AppendFuselageMesh(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	appendFuselageWithPoleRecs(mb, f, compID, panelID, nil)
}

func appendFuselage(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	appendFuselageWithPoleRecs(mb, f, compID, panelID, nil)
}

func appendFuselageWithPoleRecs(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32, poleRecs *[]poleFanRecord) {
	if len(f.Sections) < 2 {
		return
	}
	if f.IsCanopy() {
		appendCanopyFuselage(mb, f, compID, panelID)
		return
	}

	if f.OpenLoop {
		appendOpenShellLoft(mb, f, fuselageOpenSegs, 180.0, 360.0, compID, panelID)
		return
	}

	anySectionOpen := false
	for _, s := range f.Sections {
		if s.OpenLoop {
			anySectionOpen = true
			break
		}
	}

	const nSeg = fuselageClosedSegs
	if !anySectionOpen {
		rs := newClosedRunSplines(f.Sections, nSeg)
		prev := make([]math3d.Vec3, nSeg)
		cur := make([]math3d.Vec3, nSeg)
		rs.evalClosedRingInto(f.OriginCAD, 0, 0.0, nSeg, prev)
		for i := 0; i < len(f.Sections)-1; i++ {
			isHole := strings.EqualFold(f.Sections[i].PanelMaterial, "hole")
			endIsPole := isSceneFuselagePoleSection(f.Sections[i+1])
			var endPole math3d.Vec3
			if endIsPole {
				rs.evalClosedRingInto(f.OriginCAD, i, 1.0, nSeg, cur)
				endPole, _ = ringCenterAndMaxRadius3D(cur)
			}
			ts := rs.poleBayParams(f, i, i)
			for _, t := range ts {
				rs.evalClosedRingInto(f.OriginCAD, i, t, nSeg, cur)
				if !isHole {
					prevPole := isCollapsedRing3D(prev) || isPoleRing3D(prev)
					curPole := isCollapsedRing3D(cur) || isPoleRing3D(cur)
					if prevPole && !curPole && t < 1.0 {
						pole, _ := ringCenterAndMaxRadius3D(prev)
						if !poleFanWellConditioned(pole, cur) {
							continue
						}
					}
					if endIsPole && !curPole && t < 1.0 && !poleFanWellConditioned(endPole, cur) {
						continue
					}
					switch {
					case prevPole && curPole:
					case prevPole:
						pole, _ := ringCenterAndMaxRadius3D(prev)
						pid := *panelID
						forceSharp := i == 0 && rs.frontPole.active && !rs.frontPole.rounded
						forceRounded := i == 0 && rs.frontPole.active && rs.frontPole.rounded
						appendPoleFan(mb, pole, cur, false, compID, pid, forceSharp, forceRounded, poleRecs)
						*panelID++
					case curPole:
						pole, _ := ringCenterAndMaxRadius3D(cur)
						pid := *panelID
						forceSharp := i == len(f.Sections)-2 && rs.rearPole.active && !rs.rearPole.rounded
						forceRounded := i == len(f.Sections)-2 && rs.rearPole.active && rs.rearPole.rounded
						appendPoleFan(mb, pole, prev, true, compID, pid, forceSharp, forceRounded, poleRecs)
						*panelID++
					default:
						for k := 0; k < nSeg; k++ {
							kn := (k + 1) % nSeg
							appendQuad(mb, prev[k], prev[kn], cur[kn], cur[k], compID, panelID)
						}
					}
				}
				prev, cur = cur, prev
			}
		}
		frontCap := f.EffectiveFrontCapType()
		rearCap := f.EffectiveRearCapType()
		if frontCap == model.FuselageCapOpen && rearCap == model.FuselageCapOpen {
			appendOpenThroughTubeShrouds(mb, f, &rs, nSeg, compID, panelID)
		} else {
			appendFuselageEndCapWithPoleRecs(mb, f, f.Sections[0], nSeg, false, frontCap, compID, panelID, poleRecs)
			appendFuselageEndCapWithPoleRecs(mb, f, f.Sections[len(f.Sections)-1], nSeg, true, rearCap, compID, panelID, poleRecs)
		}
		return
	}

	appendMixedOpenClosedFuselage(mb, f, nSeg, compID, panelID, poleRecs)
}

func ringCenterAndMaxRadius3D(ring []math3d.Vec3) (math3d.Vec3, float64) {
	if len(ring) == 0 {
		return math3d.Vec3{}, 0
	}
	var sum math3d.Vec3
	for _, p := range ring {
		sum = sum.Add(p)
	}
	center := sum.Scale(1.0 / float64(len(ring)))
	maxR := 0.0
	for _, p := range ring {
		if d := p.Dist(center); d > maxR {
			maxR = d
		}
	}
	return center, maxR
}

func isPoleRing3D(ring []math3d.Vec3) bool {
	if len(ring) == 0 {
		return false
	}
	_, maxR := ringCenterAndMaxRadius3D(ring)
	return maxR <= 0.5*sceneFuselagePoleMaxDimM
}

// poleFanWellConditioned reports whether a triangle fan connecting pole to ring
// has all circumferential edges well above the 0.1 mm CAD hard-edge weld tolerance
// and all triangle cross-product lengths safely above cadEdgeMinNormLen (1e-6),
// preventing false open-boundary/non-manifold wireframe starbursts in EDGES mode.
func poleFanWellConditioned(pole math3d.Vec3, ring []math3d.Vec3) bool {
	n := len(ring)
	if n < 3 {
		return false
	}
	const (
		minRingChordM   = 2.5e-4
		minTriCrossNorm = 2e-6
	)
	for k := 0; k < n; k++ {
		kn := (k + 1) % n
		if ring[k].Dist(ring[kn]) < minRingChordM {
			return false
		}
		e1 := ring[k].Sub(pole)
		e2 := ring[kn].Sub(pole)
		if e1.Cross(e2).Norm() < minTriCrossNorm {
			return false
		}
	}
	return true
}

func applyPoleNormalsAndSyncFlat(mb *MeshBuffer, poleRecs []poleFanRecord) {
	if mb == nil || len(mb.SmoothNormals) != mb.TriangleCount()*3 {
		return
	}
	nVerts := len(mb.Positions) / 3
	if len(mb.Normals) == len(mb.Positions) && nVerts > 0 {
		useCount := make([]uint16, nVerts)
		for _, vi := range mb.Indices {
			if int(vi) < nVerts && useCount[vi] < 2 {
				useCount[vi]++
			}
		}
		for cIdx, vi := range mb.Indices {
			if int(vi) < nVerts && useCount[vi] == 1 {
				sn := mb.SmoothNormals[cIdx]
				b := int(vi) * 3
				mb.Normals[b] = sn[0]
				mb.Normals[b+1] = sn[1]
				mb.Normals[b+2] = sn[2]
			}
		}
	}
	for _, rec := range poleRecs {
		ax := [3]float32{
			float32(rec.axialDir.X),
			float32(rec.axialDir.Y),
			float32(rec.axialDir.Z),
		}
		if b := int(rec.poleVertIdx) * 3; b+2 < len(mb.Normals) {
			mb.Normals[b] = ax[0]
			mb.Normals[b+1] = ax[1]
			mb.Normals[b+2] = ax[2]
		}
		for t := rec.startTri; t < rec.startTri+rec.triCount && t < mb.TriangleCount(); t++ {
			cIdx := t*3 + rec.poleCorner
			if cIdx >= len(mb.SmoothNormals) {
				continue
			}
			if !rec.sharpCone {
				mb.SmoothNormals[cIdx] = ax
				continue
			}
			i0 := int(mb.Indices[t*3]) * 3
			i1 := int(mb.Indices[t*3+1]) * 3
			i2 := int(mb.Indices[t*3+2]) * 3
			if i0+2 >= len(mb.Positions) || i1+2 >= len(mb.Positions) || i2+2 >= len(mb.Positions) {
				mb.SmoothNormals[cIdx] = ax
				continue
			}
			e1x := float64(mb.Positions[i1] - mb.Positions[i0])
			e1y := float64(mb.Positions[i1+1] - mb.Positions[i0+1])
			e1z := float64(mb.Positions[i1+2] - mb.Positions[i0+2])
			e2x := float64(mb.Positions[i2] - mb.Positions[i0])
			e2y := float64(mb.Positions[i2+1] - mb.Positions[i0+1])
			e2z := float64(mb.Positions[i2+2] - mb.Positions[i0+2])
			nx := e1y*e2z - e1z*e2y
			ny := e1z*e2x - e1x*e2z
			nz := e1x*e2y - e1y*e2x
			if l := math.Sqrt(nx*nx + ny*ny + nz*nz); l > 1e-12 {
				invL := 1.0 / l
				mb.SmoothNormals[cIdx] = [3]float32{float32(nx * invL), float32(ny * invL), float32(nz * invL)}
			} else {
				mb.SmoothNormals[cIdx] = ax
			}
		}
	}
}
