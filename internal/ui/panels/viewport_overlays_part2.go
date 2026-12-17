package panels

import (
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
)

func (p *ViewportPanel) selectedGizmoOrigin() (math3d.Vec3, bool) {
	if p == nil || p.ctrl == nil {
		return math3d.Vec3{}, false
	}
	sc := p.ctrl.Scene()
	var meshBuf *scene.MeshBuffer
	if sc != nil {
		meshBuf = sc.Primary
	}
	cur := p.ctrl.ActiveModelSnapshot()
	hw := p.ctrl.ActiveHardwareSnapshot()
	if p.ctrl.HasMultiSelection() {
		if cen, ok := p.ctrl.SelectionCentroid(cur, hw, meshBuf); ok {
			return cen, true
		}
	}
	if p.ctrl.SelectedHardwareID != "" && hw != nil {
		if it := hw.Find(p.ctrl.SelectedHardwareID); it != nil {
			return it.PositionCAD, true
		}
	}
	if p.ctrl.SelectedComp > 0 && cur != nil {
		sel := int(p.ctrl.SelectedComp)
		nFus := len(cur.Geometry.Fuselages)
		worldBasis := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
		if sel <= nFus {
			f := cur.Geometry.Fuselages[sel-1]
			if p.ctrl.ShowLoopEditor && len(f.Sections) > 0 {
				sIdx := clampInt(p.ctrl.ActiveStation, 0, len(f.Sections)-1)
				return app.FuselageStationCenterWorld(f, sIdx), true
			}
			filterSideY := 0.0
			if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
				filterSideY = f.OriginCAD.Y
			}
			if center, _, ok := app.ComponentOrientedBounds(meshBuf, p.ctrl.SelectedComp, worldBasis, filterSideY); ok {
				return center, true
			}
			return app.FuselageRotationPivot(f), true
		}
		if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
			if center, _, ok := app.ComponentOrientedBounds(meshBuf, p.ctrl.SelectedComp, worldBasis, 0); ok {
				return center, true
			}
			return cur.Geometry.Wings[wIdx].OriginCAD, true
		}
	}
	if info := p.ctrl.ResolvePartInspectInfo(); info.Valid && !info.IsHover {
		return info.Pivot, true
	}
	return math3d.Vec3{}, false
}

// resolveActiveGizmoGeometry is the single shared geometry resolver used by BOTH
// drawTransformGizmoOverlay and 2D pointer hit-testing/hover (works in Select,
// Move, Scale, and Rotate tools even when sc.Gizmo == nil or !sc.Gizmo.Visible).
func (p *ViewportPanel) resolveActiveGizmoGeometry(cam camera.State, physW, physH int) activeGizmoGeometry {
	if p == nil || p.ctrl == nil || physW < 2 || physH < 2 {
		return activeGizmoGeometry{}
	}
	if !p.ctrl.GizmoOverlayVisible() {
		return activeGizmoGeometry{}
	}
	hasSel := p.ctrl.SelectionCount() > 0
	if !hasSel {
		return activeGizmoGeometry{}
	}

	sc := p.ctrl.Scene()
	var origin math3d.Vec3
	axisLen := clampF64(cam.Distance*0.13, 0.75, 2.6)
	fromLiveMesh := false
	if sc != nil && sc.Gizmo != nil && sc.Gizmo.Scale > 0 {
		axisLen = sc.Gizmo.Scale
	}
	if pivot, ok := p.selectedGizmoOrigin(); ok {
		origin = pivot
		fromLiveMesh = true
	} else if sc != nil && sc.Gizmo != nil && sc.Gizmo.Visible {
		origin = sc.Gizmo.Origin
	} else if info := p.ctrl.ResolvePartInspectInfo(); info.Valid {
		origin = info.Pivot
	} else {
		return activeGizmoGeometry{}
	}

	if !fromLiveMesh && (sc == nil || sc.Gizmo == nil || !sc.Gizmo.Visible) && p.gizmoAxis >= 0 && p.gizmoMode == "move" {
		origin = origin.Add(p.gizmoPreviewDelta)
	}

	mode := p.activeGizmoMode()
	basis := [3]math3d.Vec3{
		{X: 1},
		{Y: 1},
		{Z: 1},
	}
	// Scale handles on a single part ALWAYS align to the part's local axes so
	// Red +-X stretches length, Green +-Y width, and Blue +-Z height even when rotated.
	if (p.ctrl.Viewport.LocalFrame || mode == "scale") && !p.ctrl.HasMultiSelection() {
		rot := p.selectedRotationDeg()
		if rot.X != 0 || rot.Y != 0 || rot.Z != 0 {
			for i := 0; i < 3; i++ {
				basis[i] = rotateVec3EulerDeg(basis[i], rot)
			}
		}
	}

	var scaleBoxCenter math3d.Vec3
	var scaleHalf [3]float64
	var okScaleBounds bool
	if mode == "scale" {
		scaleBoxCenter, scaleHalf, okScaleBounds = p.selectedPartBoundsForScale(basis)
		if okScaleBounds {
			origin = scaleBoxCenter
		} else {
			scaleBoxCenter = origin
			scaleHalf = [3]float64{axisLen * 0.25, axisLen * 0.25, axisLen * 0.25}
		}
	}

	oPt, ok := projectWorldToScreen(cam, origin, physW, physH)
	if !ok {
		return activeGizmoGeometry{}
	}
	g := activeGizmoGeometry{
		valid:    true,
		origin:   origin,
		originPt: oPt,
		axisLen:  axisLen,
		basis:    basis,
		isScale:  mode == "scale",
		isRotate: mode == "rotate",
		mode:     mode,
	}

	for i := 0; i < 3; i++ {
		tipWorld := origin.Add(basis[i].Scale(axisLen))
		tPt, ok := projectWorldToScreen(cam, tipWorld, physW, physH)
		if !ok {
			continue
		}
		g.tipPts[i] = tPt
		g.tipOK[i] = true
		dx := tPt.X - oPt.X
		dy := tPt.Y - oPt.Y
		d := float32(math.Hypot(float64(dx), float64(dy)))
		if d > 10 {
			nx, ny := dx/d, dy/d
			g.badgePts[i] = f32.Pt(tPt.X+nx*16, tPt.Y+ny*16)
			g.badgeOK[i] = true
		}
	}

	if g.isScale {
		boxCenter := scaleBoxCenter
		half := scaleHalf
		handleLen := clampF64(axisLen*0.58, 0.35, 1.35)
		for k := 0; k < 6; k++ {
			ax := k % 3
			sign := 1.0
			if k >= 3 {
				sign = -1.0
			}
			dir := basis[ax].Scale(sign)
			baseWorld := boxCenter.Add(dir.Scale(half[ax]))
			tipWorld := baseWorld.Add(dir.Scale(handleLen))
			bPt, bOK := projectWorldToScreen(cam, baseWorld, physW, physH)
			tPt, tOK := projectWorldToScreen(cam, tipWorld, physW, physH)
			if !bOK || !tOK {
				continue
			}
			g.scaleBasePts[k] = bPt
			g.scaleBaseOK[k] = true
			g.scaleTipPts[k] = tPt
			g.scaleTipOK[k] = true
			dx := tPt.X - bPt.X
			dy := tPt.Y - bPt.Y
			d := float32(math.Hypot(float64(dx), float64(dy)))
			if d > 4 {
				nx, ny := dx/d, dy/d
				g.scaleBadgePts[k] = f32.Pt(tPt.X+nx*16, tPt.Y+ny*16)
				g.scaleBadgeOK[k] = true
			} else {
				g.scaleBadgePts[k] = tPt
				g.scaleBadgeOK[k] = true
			}
		}
	}
	return g
}

func (p *ViewportPanel) selectedPartBoundsForScale(basis [3]math3d.Vec3) (math3d.Vec3, [3]float64, bool) {
	if p == nil || p.ctrl == nil {
		return math3d.Vec3{}, [3]float64{}, false
	}
	sc := p.ctrl.Scene()
	hw := p.ctrl.ActiveHardwareSnapshot()
	if p.ctrl.SelectedHardwareID != "" && hw != nil {
		if it := hw.Find(p.ctrl.SelectedHardwareID); it != nil {
			if sc != nil && len(sc.HardwareParts) > 0 {
				cid := p.ctrl.ResolveCompIDByHardwareID(it.ID)
				filterSideY := 0.0
				if it.Symmetric && math.Abs(it.PositionCAD.Y) > 1e-4 {
					filterSideY = it.PositionCAD.Y
				}
				if center, half, ok := app.HardwareOrientedBounds(sc.HardwareParts, cid, it.ID, basis, filterSideY); ok {
					return center, half, true
				}
			}
			return it.PositionCAD, [3]float64{
				math.Max(it.LengthM*0.5, 0.04),
				math.Max(it.WidthM*0.5, 0.04),
				math.Max(it.HeightM*0.5, 0.04),
			}, true
		}
	}
	cur := p.ctrl.ActiveModelSnapshot()
	if cur != nil && p.ctrl.SelectedComp > 0 {
		sel := int(p.ctrl.SelectedComp)
		nFus := len(cur.Geometry.Fuselages)
		if sel <= nFus {
			f := cur.Geometry.Fuselages[sel-1]
			filterSideY := 0.0
			if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
				filterSideY = f.OriginCAD.Y
			}
			if sc != nil && sc.Primary != nil {
				if center, half, ok := app.ComponentOrientedBounds(sc.Primary, p.ctrl.SelectedComp, basis, filterSideY); ok {
					return center, half, true
				}
			}
			if len(f.Sections) > 0 {
				minX, maxX := fuselageBoundsX(f)
				minY, maxY := fuselageBoundsY(f)
				minZ, maxZ := fuselageBoundsZ(f)
				center := math3d.Vec3{
					X: f.OriginCAD.X + 0.5*(minX+maxX),
					Y: 0.5 * (minY + maxY),
					Z: 0.5 * (minZ + maxZ),
				}
				if f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0 {
					pivot := app.FuselageRotationPivot(f)
					center = pivot.Add(rotateVec3EulerDeg(center.Sub(pivot), f.RotationDeg))
				}
				half := [3]float64{
					math.Max(0.5*(maxX-minX), 0.05),
					math.Max(0.5*(maxY-minY), 0.05),
					math.Max(0.5*(maxZ-minZ), 0.05),
				}
				return center, half, true
			}
		} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
			w := cur.Geometry.Wings[wIdx]
			if sc != nil && sc.Primary != nil {
				if center, half, ok := app.ComponentOrientedBounds(sc.Primary, p.ctrl.SelectedComp, basis, 0); ok {
					return center, half, true
				}
			}
			if len(w.Sections) > 0 {
				maxChord := 0.2
				maxSpan := 0.2
				for _, s := range w.Sections {
					if s.Chord > maxChord {
						maxChord = s.Chord
					}
					if s.SpanY > maxSpan {
						maxSpan = s.SpanY
					}
				}
				center := math3d.Vec3{
					X: w.OriginCAD.X + maxChord*0.5,
					Y: w.OriginCAD.Y,
					Z: w.OriginCAD.Z,
				}
				halfY := maxSpan
				if !w.Symmetric {
					center.Y = w.OriginCAD.Y + maxSpan*0.5
					halfY = maxSpan * 0.5
				}
				if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
					center = w.OriginCAD.Add(rotateVec3EulerDeg(center.Sub(w.OriginCAD), w.RotationDeg))
				}
				return center, [3]float64{maxChord * 0.5, math.Max(halfY, 0.05), math.Max(maxChord*0.08, 0.05)}, true
			}
		}
	}
	return math3d.Vec3{}, [3]float64{}, false
}

func (g activeGizmoGeometry) planeQuads(cam camera.State, physW, physH int) [3]gizmoPlaneQuad {
	var quads [3]gizmoPlaneQuad
	if !g.valid || g.isScale || g.isRotate {
		return quads
	}
	specs := [3]struct {
		hitID int
		a, b  int
	}{
		{gizmoHitPlaneXY, 0, 1},
		{gizmoHitPlaneXZ, 0, 2},
		{gizmoHitPlaneYZ, 1, 2},
	}
	p0 := g.axisLen * 0.14
	p1 := g.axisLen * 0.40
	for idx, sp := range specs {
		da := g.basis[sp.a]
		db := g.basis[sp.b]
		w0 := g.origin.Add(da.Scale(p0)).Add(db.Scale(p0))
		w1 := g.origin.Add(da.Scale(p1)).Add(db.Scale(p0))
		w2 := g.origin.Add(da.Scale(p1)).Add(db.Scale(p1))
		w3 := g.origin.Add(da.Scale(p0)).Add(db.Scale(p1))
		q0, ok0 := projectWorldToScreen(cam, w0, physW, physH)
		q1, ok1 := projectWorldToScreen(cam, w1, physW, physH)
		q2, ok2 := projectWorldToScreen(cam, w2, physW, physH)
		q3, ok3 := projectWorldToScreen(cam, w3, physW, physH)
		quads[idx] = gizmoPlaneQuad{
			hitID: sp.hitID,
			a:     sp.a,
			b:     sp.b,
			pts:   [4]f32.Point{q0, q1, q2, q3},
			ok:    ok0 && ok1 && ok2 && ok3,
		}
	}
	return quads
}

func gizmoPlaneNormal(hitID int, basis [3]math3d.Vec3) math3d.Vec3 {
	switch hitID {
	case gizmoHitPlaneXY:
		return basis[2]
	case gizmoHitPlaneXZ:
		return basis[1]
	case gizmoHitPlaneYZ:
		return basis[0]
	default:
		return math3d.Vec3{Z: 1}
	}
}

func pointToSegDist2D(px, py, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	segLen2 := vx*vx + vy*vy
	if segLen2 < 1e-4 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*vx + (py-ay)*vy) / segLen2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(ax+t*vx), py-(ay+t*vy))
}

func pointInConvexQuad2D(p f32.Point, q [4]f32.Point) bool {
	var pos, neg int
	for i := 0; i < 4; i++ {
		a := q[i]
		b := q[(i+1)%4]
		cross := (b.X-a.X)*(p.Y-a.Y) - (b.Y-a.Y)*(p.X-a.X)
		if cross > 1e-3 {
			pos++
		} else if cross < -1e-3 {
			neg++
		}
	}
	return (pos == 4 || neg == 4) || (pos > 0 && neg == 0) || (neg > 0 && pos == 0)
}

// hitTestActiveGizmo tests the active 3D transform gizmo in screen space against
// projected shafts + circular X/Y/Z tip badges (20px radius), XY/XZ/YZ planar
// squares, and 3D rotation rings (14px radius in Rotate mode).
func (p *ViewportPanel) hitTestActiveGizmo(cam camera.State, pos f32.Point, physW, physH int) (int, bool) {
	g := p.resolveActiveGizmoGeometry(cam, physW, physH)
	if !g.valid {
		return gizmoHitNone, false
	}
	px, py := float64(pos.X), float64(pos.Y)

	if g.isRotate {
		const ringHitRadiusPx = 14.0
		const segs = 40
		radius := g.axisLen * 0.88
		bestHit := gizmoHitNone
		bestDist := ringHitRadiusPx + 1.0
		for i := 0; i < 3; i++ {
			u := g.basis[(i+1)%3]
			v := g.basis[(i+2)%3]
			var prev f32.Point
			hasPrev := false
			for s := 0; s <= segs; s++ {
				ang := float64(s) * 2.0 * math.Pi / segs
				pt3 := g.origin.Add(u.Scale(radius * math.Cos(ang))).Add(v.Scale(radius * math.Sin(ang)))
				cur, ok := projectWorldToScreen(cam, pt3, physW, physH)
				if !ok {
					hasPrev = false
					continue
				}
				if hasPrev {
					d := pointToSegDist2D(px, py, float64(prev.X), float64(prev.Y), float64(cur.X), float64(cur.Y))
					if d <= ringHitRadiusPx && (bestHit < 0 || d < bestDist) {
						bestHit = i
						bestDist = d
					}
				}
				prev = cur
				hasPrev = true
			}
		}
		return bestHit, bestHit >= 0
	}

	if g.isScale {
		const scaleHitRadiusPx = 22.0
		bestBadge := gizmoHitNone
		bestBadgeDist := scaleHitRadiusPx + 1.0
		for k := 0; k < 6; k++ {
			if !g.scaleBadgeOK[k] {
				continue
			}
			d := math.Hypot(px-float64(g.scaleBadgePts[k].X), py-float64(g.scaleBadgePts[k].Y))
			if d <= scaleHitRadiusPx && (bestBadge < 0 || d < bestBadgeDist) {
				bestBadge = scaleHandleHitID(k)
				bestBadgeDist = d
			}
		}
		if bestBadge >= 0 {
			return bestBadge, true
		}
		bestAxis := gizmoHitNone
		bestDist := scaleHitRadiusPx + 1.0
		for k := 0; k < 6; k++ {
			if !g.scaleBaseOK[k] || !g.scaleTipOK[k] {
				continue
			}
			endPt := g.scaleTipPts[k]
			if g.scaleBadgeOK[k] {
				dx := g.scaleBadgePts[k].X - g.scaleBasePts[k].X
				dy := g.scaleBadgePts[k].Y - g.scaleBasePts[k].Y
				if L := float32(math.Hypot(float64(dx), float64(dy))); L > 1e-3 {
					endPt = f32.Pt(g.scaleBadgePts[k].X+(dx/L)*12, g.scaleBadgePts[k].Y+(dy/L)*12)
				} else {
					endPt = g.scaleBadgePts[k]
				}
			}
			d := pointToSegDist2D(px, py, float64(g.scaleBasePts[k].X), float64(g.scaleBasePts[k].Y), float64(endPt.X), float64(endPt.Y))
			if d <= scaleHitRadiusPx && (bestAxis < 0 || d < bestDist) {
				bestAxis = scaleHandleHitID(k)
				bestDist = d
			}
		}
		return bestAxis, bestAxis >= 0
	}

	// 1. Check circular X/Y/Z tip badges first so grabbing a badge always wins.
	const axisHitRadiusPx = 20.0
	bestBadge := gizmoHitNone
	bestBadgeDist := axisHitRadiusPx + 1.0
	for i := 0; i < 3; i++ {
		if !g.badgeOK[i] {
			continue
		}
		d := math.Hypot(px-float64(g.badgePts[i].X), py-float64(g.badgePts[i].Y))
		if d <= axisHitRadiusPx && (bestBadge < 0 || d < bestBadgeDist) {
			bestBadge = i
			bestBadgeDist = d
		}
	}
	if bestBadge >= 0 {
		return bestBadge, true
	}

	// 2. Check XY/XZ/YZ planar squares in Move/Select mode (offset cleanly from shafts).
	if !g.isScale {
		quads := g.planeQuads(cam, physW, physH)
		for _, q := range quads {
			if !q.ok {
				continue
			}
			// Reject degenerate edge-on quads (< 16 px^2 projected area).
			area := math.Abs(float64((q.pts[1].X-q.pts[0].X)*(q.pts[2].Y-q.pts[0].Y)-(q.pts[2].X-q.pts[0].X)*(q.pts[1].Y-q.pts[0].Y))) +
				math.Abs(float64((q.pts[2].X-q.pts[0].X)*(q.pts[3].Y-q.pts[0].Y)-(q.pts[3].X-q.pts[0].X)*(q.pts[2].Y-q.pts[0].Y)))
			if area < 32.0 {
				continue
			}
			if pointInConvexQuad2D(pos, q.pts) {
				return q.hitID, true
			}
		}
	}

	// 3. Check axis shafts all the way from origin through the tip badge (+12px).
	bestAxis := gizmoHitNone
	bestDist := axisHitRadiusPx + 1.0
	for i := 0; i < 3; i++ {
		if !g.tipOK[i] {
			continue
		}
		endPt := g.tipPts[i]
		if g.badgeOK[i] {
			dx := g.badgePts[i].X - g.originPt.X
			dy := g.badgePts[i].Y - g.originPt.Y
			if L := float32(math.Hypot(float64(dx), float64(dy))); L > 1e-3 {
				endPt = f32.Pt(g.badgePts[i].X+(dx/L)*12, g.badgePts[i].Y+(dy/L)*12)
			} else {
				endPt = g.badgePts[i]
			}
		}
		d := pointToSegDist2D(px, py, float64(g.originPt.X), float64(g.originPt.Y), float64(endPt.X), float64(endPt.Y))
		if d <= axisHitRadiusPx && (bestAxis < 0 || d < bestDist) {
			bestAxis = i
			bestDist = d
		}
	}
	return bestAxis, bestAxis >= 0
}

// drawTransformGizmoOverlay draws a bold, high-contrast RGB 3D CAD gizmo
// (5.0px/6.5px shafts with dark outline halos, 18x12px solid arrowheads,
// translucent XY/XZ/YZ planar move squares, 11px circular X/Y/Z tip badges,
// orthogonal 3D rotation rings in Rotate mode, hover highlight, and pivot ring).
func (p *ViewportPanel) drawTransformGizmoOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH, bottomReservedPx int,
) {
	p.drawAttachSnapNodesOverlay(gtx, th, cam, pal, physW, physH)
	g := p.resolveActiveGizmoGeometry(cam, physW, physH)
	if !g.valid {
		return
	}
	origin := g.origin
	oPt := g.originPt
	axisLen := g.axisLen

	activeAxis := p.gizmoAxis
	if activeAxis < 0 {
		activeAxis = p.ctrl.GetActiveGizmoAxis()
	}
	hoverAxis := p.gizmoHoverAxis
	isHighlighted := func(hitID int) bool {
		return activeAxis == hitID || (activeAxis < 0 && hoverAxis == hitID)
	}

	// Bold RGB CAD axis colors + brightened hover/active colors + dark contrast halo.
	colX := color.NRGBA{R: 0xE5, G: 0x48, B: 0x4D, A: 0xFF}
	colY := color.NRGBA{R: 0x3D, G: 0xC2, B: 0x67, A: 0xFF}
	colZ := color.NRGBA{R: 0x42, G: 0x90, B: 0xF5, A: 0xFF}
	brightX := color.NRGBA{R: 0xFF, G: 0x7A, B: 0x7A, A: 0xFF}
	brightY := color.NRGBA{R: 0x72, G: 0xEE, B: 0x98, A: 0xFF}
	brightZ := color.NRGBA{R: 0x7C, G: 0xBC, B: 0xFF, A: 0xFF}
	haloCol := color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xBF}

	axes := [3]struct {
		dir    math3d.Vec3
		col    color.NRGBA
		bright color.NRGBA
		label  string
	}{
		{g.basis[0], colX, brightX, "X"},
		{g.basis[1], colY, brightY, "Y"},
		{g.basis[2], colZ, brightZ, "Z"},
	}

	if g.isRotate {
		for i, ax := range axes {
			u := axes[(i+1)%3].dir
			v := axes[(i+2)%3].dir
			col := ax.col
			wStroke := float32(4.2)
			haloW := float32(6.4)
			if isHighlighted(i) {
				col = ax.bright
				wStroke = 5.8
				haloW = 8.0
			}
			drawProjected3DRing(gtx.Ops, cam, origin, u, v, axisLen*0.88, haloCol, haloW, physW, physH)
			drawProjected3DRing(gtx.Ops, cam, origin, u, v, axisLen*0.88, col, wStroke, physW, physH)
		}
	} else {
		if !g.isScale {
			planeCols := [3]struct {
				col    color.NRGBA
				bright color.NRGBA
			}{
				{colZ, brightZ}, // XY plane (normal Z)
				{colY, brightY}, // XZ plane (normal Y)
				{colX, brightX}, // YZ plane (normal X)
			}
			quads := g.planeQuads(cam, physW, physH)
			for idx, q := range quads {
				if !q.ok {
					continue
				}
				hi := isHighlighted(q.hitID)
				baseCol := planeCols[idx].col
				if hi {
					baseCol = planeCols[idx].bright
				}
				var qp clip.Path
				qp.Begin(gtx.Ops)
				qp.MoveTo(q.pts[0])
				qp.LineTo(q.pts[1])
				qp.LineTo(q.pts[2])
				qp.LineTo(q.pts[3])
				qp.Close()
				fill := baseCol
				if hi {
					fill.A = 0x8C
				} else {
					fill.A = 0x48
				}
				paint.FillShape(gtx.Ops, fill, clip.Outline{Path: qp.End()}.Op())

				var ep clip.Path
				ep.Begin(gtx.Ops)
				ep.MoveTo(q.pts[0])
				ep.LineTo(q.pts[1])
				ep.LineTo(q.pts[2])
				ep.LineTo(q.pts[3])
				ep.Close()
				edge := baseCol
				edgeW := float32(1.6)
				if hi {
					edge.A = 0xFF
					edgeW = 2.6
				} else {
					edge.A = 0xCC
				}
				paint.FillShape(gtx.Ops, edge, clip.Stroke{Path: ep.End(), Width: edgeW}.Op())
			}
		}

		if g.isScale {
			if hoverAxis != gizmoHitNone {
				pointer.CursorGrab.Add(gtx.Ops)
			}
			for k := 0; k < 6; k++ {
				if !g.scaleBaseOK[k] || !g.scaleTipOK[k] {
					continue
				}
				hitID := scaleHandleHitID(k)
				ax := axes[k%3]
				hi := isHighlighted(hitID)
				col := ax.col
				strokeW := float32(4.5)
				haloW := float32(6.5)
				if hi {
					col = ax.bright
					strokeW = 6.0
					haloW = 8.0
				}
				drawBoldGizmoArrow(gtx.Ops, g.scaleBasePts[k], g.scaleTipPts[k], col, haloCol, strokeW, haloW, true, hi)
				if g.scaleBadgeOK[k] {
					bc := g.scaleBadgePts[k]
					badgeR := float32(12.0)
					if hi {
						badgeR = 13.5
					}
					drawFilledCircle(gtx.Ops, bc, badgeR+1.4, haloCol)
					drawFilledCircle(gtx.Ops, bc, badgeR, col)
					drawCenteredGizmoBadgeText(gtx, th, gizmoAxisLabel(hitID), bc, color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xFF})
				}
			}
		} else {
			// Bold 5.0px (6.5px hovered/active) RGB shafts with 7.0px dark outline halo,
			// sharp 18x12px solid vector cones, and 11px circular X/Y/Z tip handles.
			for i, ax := range axes {
				if !g.tipOK[i] {
					continue
				}
				tPt := g.tipPts[i]
				hi := isHighlighted(i)
				col := ax.col
				strokeW := float32(5.0)
				haloW := float32(7.0)
				if hi {
					col = ax.bright
					strokeW = 6.5
					haloW = 8.5
				}
				drawBoldGizmoArrow(gtx.Ops, oPt, tPt, col, haloCol, strokeW, haloW, false, hi)
				if g.badgeOK[i] {
					bc := g.badgePts[i]
					badgeR := float32(11.0)
					if hi {
						badgeR = 12.5
					}
					drawFilledCircle(gtx.Ops, bc, badgeR+1.4, haloCol)
					drawFilledCircle(gtx.Ops, bc, badgeR, col)
					drawCenteredGizmoBadgeText(gtx, th, ax.label, bc, color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xFF})
				}
			}
		}
	}

	// Crisp white/Signal Orange central pivot ring with dark contrast halo.
	drawFilledCircle(gtx.Ops, oPt, 8.6, haloCol)
	drawFilledCircle(gtx.Ops, oPt, 5.4, color.NRGBA{R: 0xF5, G: 0xF7, B: 0xFA, A: 0xFF})
	drawCircleStroke(gtx.Ops, oPt, 7.2, pal.signalOrange, 2.2)

	p.ov.gizmoPivotValid = true
	p.ov.gizmoPivotOrigin = origin

	// Compact direct-nudge & precision frame/snap bar docked bottom-left above the tool strip
	// (when FloatingOverlay is active, workbench.Frame.BottomLeftSlot hosts this capsule).
	if !p.floatingShell && physW >= 480 && physH >= 260 {
		barH := gtx.Dp(unit.Dp(26))
		yPos := max(44, physH-bottomReservedPx-barH-gtx.Dp(unit.Dp(8)))
		xPos := gtx.Dp(unit.Dp(10))
		frameLbl := "GLOBAL"
		if p.ctrl.Viewport.LocalFrame {
			frameLbl = "LOCAL"
		}
		snapLbl := p.gizmoSnapLabel()
		fineActive := p.gizmoAxis >= 0 && p.isGizmoFineActive()
		nodesLbl := "NODES"
		if p.ctrl.Viewport.AttachSnapNodes {
			nodesLbl = "NODES ON"
		}
		macro := op.Record(gtx.Ops)
		ngtx := gtx
		ngtx.Constraints.Min = image.Point{}
		ngtx.Constraints.Max = image.Pt(physW-20, barH)
		dims := layoutIndustrialHUDPlate(ngtx, th, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, p.gizmoReadoutLabel(origin))
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.Color = pal.inkPrimary
					lbl.MaxLines = 1
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(6)}.Layout(gtx, lbl.Layout)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoPrecisionBtn(gtx, th, pal, &p.ov.frameClick, frameLbl, p.ctrl.Viewport.LocalFrame, func() {
						p.ctrl.Viewport.LocalFrame = !p.ctrl.Viewport.LocalFrame
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoPrecisionBtn(gtx, th, pal, &p.ov.angleSnapClick, snapLbl, fineActive, func() {
						p.ctrl.CycleAngleSnapDeg()
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoPrecisionBtn(gtx, th, pal, &p.ov.attachSnapClick, nodesLbl, p.ctrl.Viewport.AttachSnapNodes, func() {
						p.ctrl.Viewport.AttachSnapNodes = !p.ctrl.Viewport.AttachSnapNodes
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
					})
				}),
			)
		})
		call := macro.Stop()
		if dims.Size.X+xPos < physW-8 {
			nOff := op.Offset(image.Pt(xPos, yPos)).Push(gtx.Ops)
			call.Add(gtx.Ops)
			nOff.Pop()
		}
	}
}

// LayoutFloatingBottomLeft renders the borderless inner content for the
// workbench's floating BottomLeftSlot capsule (PIVOT + GLOBAL/LOCAL + SNAP + NODES)
// when a part is selected with an active transform gizmo.
func (p *ViewportPanel) LayoutFloatingBottomLeft(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p == nil || p.ctrl == nil || !p.ov.gizmoPivotValid || p.ctrl.LiveFlyActive || p.ctrl.Viewport.ShowFlightHUD {
		return layout.Dimensions{}
	}
	origin := p.ov.gizmoPivotOrigin
	frameLbl := "GLOBAL"
	if p.ctrl.Viewport.LocalFrame {
		frameLbl = "LOCAL"
	}
	snapLbl := p.gizmoSnapLabel()
	fineActive := p.gizmoAxis >= 0 && p.isGizmoFineActive()
	nodesLbl := "NODES"
	if p.ctrl.Viewport.AttachSnapNodes {
		nodesLbl = "NODES ON"
	}
	rowH := gtx.Dp(unit.Dp(26))
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := components.Label(th, p.gizmoReadoutLabel(origin))
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = th.Pal.TextPrimary
			lbl.MaxLines = 1
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				cgtx := gtx
				cgtx.Constraints.Min.Y = rowH
				cgtx.Constraints.Max.Y = rowH
				return layout.W.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
					return lbl.Layout(gtx, th)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.ov.frameClick, frameLbl, components.ButtonGhost, components.ButtonCompact, p.ctrl.Viewport.LocalFrame, func() {
				p.ctrl.Viewport.LocalFrame = !p.ctrl.Viewport.LocalFrame
				p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.ov.angleSnapClick, snapLbl, components.ButtonGhost, components.ButtonCompact, fineActive, func() {
				p.ctrl.CycleAngleSnapDeg()
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.ov.attachSnapClick, nodesLbl, components.ButtonGhost, components.ButtonCompact, p.ctrl.Viewport.AttachSnapNodes, func() {
				p.ctrl.Viewport.AttachSnapNodes = !p.ctrl.Viewport.AttachSnapNodes
				p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
			}, components.ButtonOpts{AccentTint: true})
		}),
	)
}

func (p *ViewportPanel) selectedRotationDeg() math3d.Vec3 {
	if p == nil || p.ctrl == nil {
		return math3d.Vec3{}
	}
	if p.ctrl.SelectedHardwareID != "" {
		if hw := p.ctrl.ActiveHardwareSnapshot(); hw != nil {
			if it := hw.Find(p.ctrl.SelectedHardwareID); it != nil {
				return it.RotationDeg
			}
		}
	}
	m := p.ctrl.ActiveModelSnapshot()
	if m == nil || p.ctrl.SelectedComp == 0 {
		return math3d.Vec3{}
	}
	sel := int(p.ctrl.SelectedComp)
	nFus := len(m.Geometry.Fuselages)
	if sel >= 1 && sel <= nFus {
		return m.Geometry.Fuselages[sel-1].RotationDeg
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		return m.Geometry.Wings[wIdx].RotationDeg
	}
	return math3d.Vec3{}
}

func rotateVec3EulerDeg(v, rotDeg math3d.Vec3) math3d.Vec3 {
	rx := rotDeg.X * math.Pi / 180.0
	ry := rotDeg.Y * math.Pi / 180.0
	rz := rotDeg.Z * math.Pi / 180.0
	// Roll X
	cy, sy := math.Cos(rx), math.Sin(rx)
	v = math3d.Vec3{X: v.X, Y: v.Y*cy - v.Z*sy, Z: v.Y*sy + v.Z*cy}
	// Pitch Y
	cp, sp := math.Cos(ry), math.Sin(ry)
	v = math3d.Vec3{X: v.X*cp + v.Z*sp, Y: v.Y, Z: -v.X*sp + v.Z*cp}
	// Yaw Z
	cz, sz := math.Cos(rz), math.Sin(rz)
	return math3d.Vec3{X: v.X*cz - v.Y*sz, Y: v.X*sz + v.Y*cz, Z: v.Z}
}

func drawFilledCircle(ops *op.Ops, center f32.Point, radius float32, col color.NRGBA) {
	const segs = 18
	var p clip.Path
	p.Begin(ops)
	for i := 0; i < segs; i++ {
		ang := float64(i) * 2.0 * math.Pi / segs
		pt := f32.Pt(center.X+radius*float32(math.Cos(ang)), center.Y+radius*float32(math.Sin(ang)))
		if i == 0 {
			p.MoveTo(pt)
		} else {
			p.LineTo(pt)
		}
	}
	p.Close()
	paint.FillShape(ops, col, clip.Outline{Path: p.End()}.Op())
}
