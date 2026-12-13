package panels

import (
	"fmt"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
	"strings"
)

// ShouldDrawCSERingsOverlay reports whether 3D Cross-Section Loop station rings
// and orientation badges (STA/FWD/TOP/L/R) should be drawn in the 3D viewport.
// They are shown ONLY while the Cross-Section Loop 2D editor is open so they
// never collide with the standard Translate/Rotate/Scale RGB transform gizmo.
func ShouldDrawCSERingsOverlay(ctrl *app.Controller, flightHUDActive bool) bool {
	return ctrl != nil && ctrl.ShowLoopEditor && !flightHUDActive
}

// ShouldDrawFuselageCenterlineHandles reports whether the fuselage centerline
// station nodes, midpoint '+' split handles, Front/Rear rounding end-handles,
// and active-station +Y/+Z perimeter handles should be rendered and hit-tested.
// Hidden in normal Move/Scale/Rotate mode so they never fight the transform gizmo.
func ShouldDrawFuselageCenterlineHandles(ctrl *app.Controller, flightHUDActive bool) bool {
	if ctrl == nil || flightHUDActive || ctrl.HasMultiSelection() {
		return false
	}
	if ctrl.ShowLoopEditor {
		cur := ctrl.ActiveModelSnapshot()
		return cur != nil && len(cur.Geometry.Fuselages) > 0
	}
	return ctrl.FuselageHandlesVisible()
}

func fuselageLocalAxes(rotDeg math3d.Vec3) (xAxis, yAxis, zAxis math3d.Vec3) {
	xAxis = math3d.Vec3{X: 1}
	yAxis = math3d.Vec3{Y: 1}
	zAxis = math3d.Vec3{Z: 1}
	if rotDeg.X != 0 || rotDeg.Y != 0 || rotDeg.Z != 0 {
		zero := math3d.Vec3{}
		xAxis = model.RotatePointAboutEulerDeg(xAxis, zero, rotDeg).Normalized()
		yAxis = model.RotatePointAboutEulerDeg(yAxis, zero, rotDeg).Normalized()
		zAxis = model.RotatePointAboutEulerDeg(zAxis, zero, rotDeg).Normalized()
	}
	return xAxis, yAxis, zAxis
}

func fuselageEndHandleOffsetM(f model.FuselageSpec, endIdx int) float64 {
	n := len(f.Sections)
	if n == 0 {
		return 0.2
	}
	fuseLen := math.Abs(f.Sections[n-1].StationX - f.Sections[0].StationX)
	endR := model.FuselageSectionMaxRadius(f.Sections[endIdx])
	return clampF64(math.Max(endR*0.45, fuseLen*0.05), 0.12, 0.55)
}

func fuselageEndHandleWorldPositions(f model.FuselageSpec, moveDelta math3d.Vec3) (frontW, rearW math3d.Vec3, ok bool) {
	n := len(f.Sections)
	if n == 0 {
		return math3d.Vec3{}, math3d.Vec3{}, false
	}
	axisX, _, _ := fuselageLocalAxes(f.RotationDeg)
	noseW := app.FuselageStationCenterWorld(f, 0).Add(moveDelta)
	tailW := app.FuselageStationCenterWorld(f, n-1).Add(moveDelta)
	frontOff := fuselageEndHandleOffsetM(f, 0)
	rearOff := fuselageEndHandleOffsetM(f, n-1)
	return noseW.Sub(axisX.Scale(frontOff)), tailW.Add(axisX.Scale(rearOff)), true
}

const minPerimeterHandleOffM = 0.14

func fuselageStationPerimeterHandleWorldPositions(f model.FuselageSpec, sIdx int, moveDelta math3d.Vec3) (posY, posZ math3d.Vec3, ok bool) {
	if sIdx < 0 || sIdx >= len(f.Sections) {
		return math3d.Vec3{}, math3d.Vec3{}, false
	}
	center := app.FuselageStationCenterWorld(f, sIdx).Add(moveDelta)
	_, axisY, axisZ := fuselageLocalAxes(f.RotationDeg)
	w, h := app.FuselageSectionEffectiveDims(f.Sections[sIdx])
	offY := math.Max(0.5*w, minPerimeterHandleOffM)
	offZ := math.Max(0.5*h, minPerimeterHandleOffM)
	return center.Add(axisY.Scale(offY)), center.Add(axisZ.Scale(offZ)), true
}

// layoutPartInspectHUD renders the machined Hover / Selected Part HUD badge top-left
// showing: Part Name · Material · Mass kg · Station X.
func (p *ViewportPanel) layoutPartInspectHUD(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	physW, physH int,
) {
	info := p.ctrl.ResolvePartInspectInfo()
	if !info.Valid {
		return
	}
	tag := "SELECTED"
	if info.IsHover {
		tag = "HOVER"
	}
	summary := fmt.Sprintf("%s  ·  %s  ·  %.1f kg  ·  STA X=%.2f m",
		info.Name,
		info.Material,
		info.MassKg,
		info.StationX,
	)

	maxW := max(200, physW-gtx.Dp(unit.Dp(186)))
	macro := op.Record(gtx.Ops)
	hgtx := gtx
	hgtx.Constraints.Min = image.Point{}
	hgtx.Constraints.Max = image.Pt(maxW, gtx.Dp(unit.Dp(36)))
	dims := layoutIndustrialHUDPlate(hgtx, th, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := max(2, gtx.Dp(unit.Dp(2)))
					h := gtx.Dp(unit.Dp(16))
					paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(w, h)}.Op())
					return layout.Dimensions{Size: image.Pt(w, h)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, tag)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.Bold
						lbl.Color = pal.signalOrange
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, summary)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.Medium
					lbl.Color = pal.inkPrimary
					lbl.MaxLines = 1
					return lbl.Layout(gtx)
				}),
			)
		})
	})
	call := macro.Stop()
	if dims.Size.X > 0 {
		pillRows := 0
		if p.ctrl.ShowLoopEditor {
			if cur := p.ctrl.Store.Snapshot(); cur != nil {
				if fIdx := p.ctrl.ActiveFuselageIndex(cur); fIdx >= 0 && len(cur.Geometry.Fuselages[fIdx].Sections) > 0 {
					pillRows++
				}
			}
		}
		if focusSnap := p.ctrl.FocusSnapshot(); focusSnap.Active && !focusSnap.Exiting {
			pillRows++
		}
		if p.ctrl.Viewport.RulerActive || p.ctrl.ActiveTool == "measure" {
			pillRows++
		}
		topY := gtx.Dp(unit.Dp(10))
		if pillRows > 0 {
			topY = gtx.Dp(unit.Dp(12 + pillRows*42))
		}
		topY = min(topY, max(gtx.Dp(unit.Dp(10)), physH-dims.Size.Y-gtx.Dp(unit.Dp(10))))
		off := op.Offset(image.Pt(gtx.Dp(unit.Dp(10)), topY)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
	}
}

func drawBoldGizmoArrow(
	ops *op.Ops,
	p0, p1 f32.Point,
	col, haloCol color.NRGBA,
	strokeW, haloW float32,
	cubeCap, highlighted bool,
) {
	dx := p1.X - p0.X
	dy := p1.Y - p0.Y
	dist := float32(math.Hypot(float64(dx), float64(dy)))
	if dist < 4 {
		return
	}
	nx, ny := dx/dist, dy/dist
	px, py := -ny, nx

	headLen := float32(18.0)
	headHalfW := float32(6.0)
	if highlighted {
		headLen = 20.0
		headHalfW = 7.0
	}

	// End shaft slightly inside the arrowhead base so the stroke never pokes through the tip.
	shaftEnd := p1
	if !cubeCap && dist > headLen {
		shaftEnd = f32.Pt(p1.X-nx*(headLen-2), p1.Y-ny*(headLen-2))
	}

	// Dark contrast halo underneath shaft.
	var halo clip.Path
	halo.Begin(ops)
	halo.MoveTo(p0)
	halo.LineTo(shaftEnd)
	paint.FillShape(ops, haloCol, clip.Stroke{Path: halo.End(), Width: haloW}.Op())

	// Bold colored shaft.
	var shaft clip.Path
	shaft.Begin(ops)
	shaft.MoveTo(p0)
	shaft.LineTo(shaftEnd)
	paint.FillShape(ops, col, clip.Stroke{Path: shaft.End(), Width: strokeW}.Op())

	if cubeCap {
		s := 6
		if highlighted {
			s = 7
		}
		outer := image.Rect(int(p1.X)-s-1, int(p1.Y)-s-1, int(p1.X)+s+1, int(p1.Y)+s+1)
		inner := image.Rect(int(p1.X)-s, int(p1.Y)-s, int(p1.X)+s, int(p1.Y)+s)
		paint.FillShape(ops, haloCol, clip.Rect(outer).Op())
		paint.FillShape(ops, col, clip.Rect(inner).Op())
		return
	}

	baseX := p1.X - nx*headLen
	baseY := p1.Y - ny*headLen
	pL := f32.Pt(baseX+px*headHalfW, baseY+py*headHalfW)
	pR := f32.Pt(baseX-px*headHalfW, baseY-py*headHalfW)

	// 1px dark contrast outline around arrowhead cone.
	var headOutline clip.Path
	headOutline.Begin(ops)
	headOutline.MoveTo(p1)
	headOutline.LineTo(pL)
	headOutline.LineTo(pR)
	headOutline.Close()
	paint.FillShape(ops, haloCol, clip.Stroke{Path: headOutline.End(), Width: 2.0}.Op())

	// Solid vector cone fill.
	var head clip.Path
	head.Begin(ops)
	head.MoveTo(p1)
	head.LineTo(pL)
	head.LineTo(pR)
	head.Close()
	paint.FillShape(ops, col, clip.Outline{Path: head.End()}.Op())
}

func drawCenteredGizmoBadgeText(gtx layout.Context, th *theme.Theme, label string, center f32.Point, col color.NRGBA) {
	macro := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max = image.Pt(32, 24)
	lbl := material.Body2(th.Mat, label)
	lbl.TextSize = unit.Sp(12)
	lbl.Font.Weight = font.Bold
	lbl.Color = col
	lbl.MaxLines = 1
	dims := lbl.Layout(mgtx)
	call := macro.Stop()

	lx := int(math.Round(float64(center.X))) - dims.Size.X/2
	ly := int(math.Round(float64(center.Y))) - (dims.Size.Y-dims.Baseline)/2 - 1
	off := op.Offset(image.Pt(lx, ly)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
}

func drawProjectedArrow(ops *op.Ops, p0, p1 f32.Point, col color.NRGBA, strokeW float32, cubeCap bool) {
	dx := p1.X - p0.X
	dy := p1.Y - p0.Y
	dist := float32(math.Hypot(float64(dx), float64(dy)))
	if dist < 4 {
		return
	}
	nx, ny := dx/dist, dy/dist
	px, py := -ny, nx

	var shaft clip.Path
	shaft.Begin(ops)
	shaft.MoveTo(p0)
	shaft.LineTo(p1)
	paint.FillShape(ops, col, clip.Stroke{Path: shaft.End(), Width: strokeW}.Op())

	if cubeCap {
		const s = 4
		paint.FillShape(ops, col, clip.Rect{
			Min: image.Pt(int(p1.X)-s, int(p1.Y)-s),
			Max: image.Pt(int(p1.X)+s, int(p1.Y)+s),
		}.Op())
		return
	}

	const headLen = float32(10.0)
	const headHalfW = float32(4.5)
	baseX := p1.X - nx*headLen
	baseY := p1.Y - ny*headLen
	var head clip.Path
	head.Begin(ops)
	head.MoveTo(p1)
	head.LineTo(f32.Pt(baseX+px*headHalfW, baseY+py*headHalfW))
	head.LineTo(f32.Pt(baseX-px*headHalfW, baseY-py*headHalfW))
	head.Close()
	paint.FillShape(ops, col, clip.Outline{Path: head.End()}.Op())
}

func drawCircleStroke(ops *op.Ops, center f32.Point, radius float32, col color.NRGBA, width float32) {
	const segs = 20
	var p clip.Path
	p.Begin(ops)
	for i := 0; i <= segs; i++ {
		ang := float64(i) * 2.0 * math.Pi / segs
		pt := f32.Pt(center.X+radius*float32(math.Cos(ang)), center.Y+radius*float32(math.Sin(ang)))
		if i == 0 {
			p.MoveTo(pt)
		} else {
			p.LineTo(pt)
		}
	}
	paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: width}.Op())
}

func drawDashedLine(ops *op.Ops, p0, p1 f32.Point, col color.NRGBA, width, dashLen, gapLen float32) {
	dx := p1.X - p0.X
	dy := p1.Y - p0.Y
	total := float32(math.Hypot(float64(dx), float64(dy)))
	if total < 2 {
		return
	}
	nx, ny := dx/total, dy/total
	var p clip.Path
	p.Begin(ops)
	step := dashLen + gapLen
	for d := float32(0); d < total; d += step {
		dEnd := d + dashLen
		if dEnd > total {
			dEnd = total
		}
		p.MoveTo(f32.Pt(p0.X+nx*d, p0.Y+ny*d))
		p.LineTo(f32.Pt(p0.X+nx*dEnd, p0.Y+ny*dEnd))
	}
	paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: width}.Op())
}

func drawCanvasTag(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	text string,
	x, y int,
	accent color.NRGBA,
	physW, physH int,
) {
	if strings.TrimSpace(text) == "" {
		return
	}
	macro := op.Record(gtx.Ops)
	tgtx := gtx
	tgtx.Constraints.Min = image.Point{}
	tgtx.Constraints.Max = image.Pt(max(80, physW-16), gtx.Dp(unit.Dp(24)))
	lbl := material.Body2(th.Mat, text)
	lbl.TextSize = unit.Sp(12)
	lbl.Font.Weight = font.SemiBold
	lbl.Color = pal.inkPrimary
	lbl.MaxLines = 1
	td := layout.Inset{Left: unit.Dp(7), Right: unit.Dp(6), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(tgtx, lbl.Layout)
	call := macro.Stop()

	w := td.Size.X
	h := max(td.Size.Y, gtx.Dp(unit.Dp(20)))
	px := clampInt(x, 6, max(6, physW-w-6))
	py := clampInt(y, 6, max(6, physH-h-6))
	off := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
	rect := image.Rect(0, 0, w, h)
	paint.FillShape(gtx.Ops, pal.plateBg, clip.Rect(rect).Op())
	paint.FillShape(gtx.Ops, accent, clip.Rect{Max: image.Pt(2, h)}.Op())
	paint.FillShape(gtx.Ops, pal.plateBorder, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
	call.Add(gtx.Ops)
	off.Pop()
}

// fuselageStationWorldPoints returns the 3D world-space contour points for station sIdx
// of fuselage f, matching the exact vertex ordering of LoopEditorPanel and the exact
// OriginCAD + RotationDeg transform of pkg/render/scene.
func fuselageStationWorldPoints(f model.FuselageSpec, sIdx int) ([]math3d.Vec3, bool) {
	if sIdx < 0 || sIdx >= len(f.Sections) {
		return nil, false
	}
	sec := f.Sections[sIdx]
	open, startDeg, endDeg := f.EffectiveOpenArc(sec)
	pts2D := loopEditorContourPoints(sec, open, startDeg, endDeg)
	if len(pts2D) < 2 {
		return nil, false
	}
	hasRot := f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0
	var pivot math3d.Vec3
	if hasRot {
		pivot = app.FuselageRotationPivot(f)
	}
	hasContour := len(sec.ContourYZ) >= 3
	out := make([]math3d.Vec3, len(pts2D))
	for i, pt := range pts2D {
		y, z := pt[0], pt[1]
		if hasContour {
			if sec.RotateDeg != 0 {
				rad := sec.RotateDeg * math.Pi / 180.0
				cr, sr := math.Cos(rad), math.Sin(rad)
				y, z = y*cr-z*sr, y*sr+z*cr
			}
			y += sec.OffsetY
		}
		w := math3d.Vec3{
			X: f.OriginCAD.X + sec.StationX,
			Y: f.OriginCAD.Y + y,
			Z: f.OriginCAD.Z + sec.CenterZ + z,
		}
		if hasRot {
			w = model.RotatePointAboutEulerDeg(w, pivot, f.RotationDeg)
		}
		out[i] = w
	}
	return out, open
}

func (p *ViewportPanel) activeFuselageForStationOverlay() (model.FuselageSpec, int, math3d.Vec3, bool) {
	if p == nil || p.ctrl == nil {
		return model.FuselageSpec{}, -1, math3d.Vec3{}, false
	}
	cur := p.ctrl.ActiveModelSnapshot()
	if cur == nil || len(cur.Geometry.Fuselages) == 0 {
		return model.FuselageSpec{}, -1, math3d.Vec3{}, false
	}
	fIdx := p.ctrl.ActiveFuselageIndex(cur)
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return model.FuselageSpec{}, -1, math3d.Vec3{}, false
	}
	f := cur.Geometry.Fuselages[fIdx]
	if len(f.Sections) == 0 {
		return model.FuselageSpec{}, -1, math3d.Vec3{}, false
	}
	var moveDelta math3d.Vec3
	if p.gizmoAxis >= 0 && p.gizmoMode == "move" && !p.ctrl.HasPreviewModel() {
		moveDelta = p.gizmoPreviewDelta
	} else if p.gizmoAxis >= 0 && p.gizmoMode == "move" {
		// During TranslatePreviewComponentInPlace, previewModel is nil while previewBaseScene is set.
		if p.ctrl.ActiveModelSnapshot() == p.ctrl.Store.Snapshot() {
			moveDelta = p.gizmoPreviewDelta
		}
	}
	return f, fIdx, moveDelta, true
}

// hitTestFuselageStationNodes tests clickable/draggable 3D Front/Rear rounding
// end-handles, centerline station nodes, and midpoint '+' split handles on the
// active fuselage.
func (p *ViewportPanel) hitTestFuselageStationNodes(cam camera.State, pos f32.Point, physW, physH int) (kind string, idx int, fIdx int, ok bool) {
	if p == nil || p.ctrl == nil || physW < 2 || physH < 2 {
		return "", -1, -1, false
	}
	f, fi, moveDelta, valid := p.activeFuselageForStationOverlay()
	if !valid {
		return "", -1, -1, false
	}
	px, py := float64(pos.X), float64(pos.Y)
	nSta := len(f.Sections)
	activeSta := clampInt(p.ctrl.ActiveStation, 0, nSta-1)

	// 1. Active station +Y Width / +Z Height outer-perimeter handles (highest priority).
	if posY, posZ, hasPerim := fuselageStationPerimeterHandleWorldPositions(f, activeSta, moveDelta); hasPerim {
		const ringHitR = 15.0
		bestKind := ""
		bestDist := ringHitR + 1.0
		if yp, okY := projectWorldToScreen(cam, posY, physW, physH); okY {
			if d := math.Hypot(px-float64(yp.X), py-float64(yp.Y)); d <= ringHitR && d < bestDist {
				bestKind = "ring_y"
				bestDist = d
			}
		}
		if zp, okZ := projectWorldToScreen(cam, posZ, physW, physH); okZ {
			if d := math.Hypot(px-float64(zp.X), py-float64(zp.Y)); d <= ringHitR && d < bestDist {
				bestKind = "ring_z"
				bestDist = d
			}
		}
		if bestKind != "" {
			return bestKind, activeSta, fi, true
		}
	}

	// 2. Front & Rear rounding end-handles on nose/tail centerline.
	if frontW, rearW, hasEnds := fuselageEndHandleWorldPositions(f, moveDelta); hasEnds {
		const endHitR = 15.0
		bestKind := ""
		bestIdx := -1
		bestDist := endHitR + 1.0
		if fp, okF := projectWorldToScreen(cam, frontW, physW, physH); okF {
			if d := math.Hypot(px-float64(fp.X), py-float64(fp.Y)); d <= endHitR && d < bestDist {
				bestKind = "cap_front"
				bestIdx = 0
				bestDist = d
			}
		}
		if rp, okR := projectWorldToScreen(cam, rearW, physW, physH); okR {
			if d := math.Hypot(px-float64(rp.X), py-float64(rp.Y)); d <= endHitR && d < bestDist {
				bestKind = "cap_rear"
				bestIdx = nSta - 1
				bestDist = d
			}
		}
		if bestKind != "" {
			return bestKind, bestIdx, fi, true
		}
	}

	centers := make([]math3d.Vec3, nSta)
	screenPts := make([]f32.Point, nSta)
	screenOK := make([]bool, nSta)
	for i := 0; i < nSta; i++ {
		centers[i] = app.FuselageStationCenterWorld(f, i).Add(moveDelta)
		screenPts[i], screenOK[i] = projectWorldToScreen(cam, centers[i], physW, physH)
	}

	const stationHitR = 15.0
	bestKind := ""
	bestIdx := -1
	bestDist := stationHitR + 1.0
	for i := 0; i < nSta; i++ {
		if !screenOK[i] {
			continue
		}
		d := math.Hypot(px-float64(screenPts[i].X), py-float64(screenPts[i].Y))
		if d <= stationHitR && d < bestDist {
			bestKind = "station"
			bestIdx = i
			bestDist = d
		}
	}
	if bestKind != "" {
		return bestKind, bestIdx, fi, true
	}

	const splitHitR = 11.0
	bestDist = splitHitR + 1.0
	for i := 0; i < nSta-1; i++ {
		if !screenOK[i] || !screenOK[i+1] {
			continue
		}
		segPx := math.Hypot(float64(screenPts[i+1].X-screenPts[i].X), float64(screenPts[i+1].Y-screenPts[i].Y))
		if segPx < 28.0 {
			continue
		}
		midW := centers[i].Add(centers[i+1]).Scale(0.5)
		mp, mOK := projectWorldToScreen(cam, midW, physW, physH)
		if !mOK {
			continue
		}
		d := math.Hypot(px-float64(mp.X), py-float64(mp.Y))
		if d <= splitHitR && d < bestDist {
			bestKind = "split"
			bestIdx = i
			bestDist = d
		}
	}
	if bestKind != "" {
		return bestKind, bestIdx, fi, true
	}
	return "", -1, -1, false
}

func (p *ViewportPanel) drawFuselageCenterlineHandlesOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) ([]f32.Point, []bool) {
	f, _, moveDelta, valid := p.activeFuselageForStationOverlay()
	if !valid {
		return nil, nil
	}
	nSta := len(f.Sections)
	activeSta := clampInt(p.ctrl.ActiveStation, 0, nSta-1)

	inactiveCol := color.NRGBA{R: 0xD8, G: 0xE2, B: 0xEE, A: 0x88}
	if !th.Dark {
		inactiveCol = color.NRGBA{R: 0x2F, G: 0x39, B: 0x48, A: 0x88}
	}
	activeCol := pal.signalOrange
	haloCol := color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xB8}

	centers := make([]math3d.Vec3, nSta)
	centerScr := make([]f32.Point, nSta)
	centerOK := make([]bool, nSta)
	for i := 0; i < nSta; i++ {
		centers[i] = app.FuselageStationCenterWorld(f, i).Add(moveDelta)
		centerScr[i], centerOK[i] = projectWorldToScreen(cam, centers[i], physW, physH)
	}

	for i := 0; i < nSta-1; i++ {
		if !centerOK[i] || !centerOK[i+1] {
			continue
		}
		drawDashedLine(gtx.Ops, centerScr[i], centerScr[i+1], inactiveCol, 1.4, 5, 4)
		segPx := math.Hypot(float64(centerScr[i+1].X-centerScr[i].X), float64(centerScr[i+1].Y-centerScr[i].Y))
		if segPx >= 28.0 {
			midW := centers[i].Add(centers[i+1]).Scale(0.5)
			if mp, ok := projectWorldToScreen(cam, midW, physW, physH); ok {
				hovered := p.stationNodeHoverKind == "split" && p.stationNodeHoverIdx == i
				r := float32(6.0)
				fillCol := pal.plateBg
				strokeCol := pal.steelBlue
				if hovered {
					r = 7.5
					fillCol = pal.steelBlue
					strokeCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
				}
				drawFilledCircle(gtx.Ops, mp, r+1.4, haloCol)
				drawFilledCircle(gtx.Ops, mp, r, fillCol)
				drawCircleStroke(gtx.Ops, mp, r, strokeCol, 1.5)
				var plus clip.Path
				plus.Begin(gtx.Ops)
				plus.MoveTo(f32.Pt(mp.X-3, mp.Y))
				plus.LineTo(f32.Pt(mp.X+3, mp.Y))
				plus.MoveTo(f32.Pt(mp.X, mp.Y-3))
				plus.LineTo(f32.Pt(mp.X, mp.Y+3))
				paint.FillShape(gtx.Ops, strokeCol, clip.Stroke{Path: plus.End(), Width: 1.5}.Op())
			}
		}
	}

	// Front & Rear rounding end-handles ahead of Sections[0] and behind Sections[last].
	if frontW, rearW, hasEnds := fuselageEndHandleWorldPositions(f, moveDelta); hasEnds {
		drawEndHandle := func(kind string, anchorIdx int, handleW math3d.Vec3, tag string) {
			hp, okH := projectWorldToScreen(cam, handleW, physW, physH)
			if !okH {
				return
			}
			if centerOK[anchorIdx] {
				drawDashedLine(gtx.Ops, centerScr[anchorIdx], hp, pal.steelBlue, 1.4, 4, 3)
			}
			isDrag := p.fusNodeDragKind == kind
			isHov := p.stationNodeHoverKind == kind
			r := float32(8.6)
			fillCol := pal.plateBg
			strokeCol := pal.steelBlue
			if isDrag {
				r = 10.2
				fillCol = activeCol
				strokeCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
			} else if isHov {
				r = 9.8
				fillCol = pal.steelBlue
				strokeCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
			}
			drawFilledCircle(gtx.Ops, hp, r+2.0, haloCol)
			drawFilledCircle(gtx.Ops, hp, r, fillCol)
			drawCircleStroke(gtx.Ops, hp, r, strokeCol, 2.0)
			var plus clip.Path
			plus.Begin(gtx.Ops)
			plus.MoveTo(f32.Pt(hp.X-3.8, hp.Y))
			plus.LineTo(f32.Pt(hp.X+3.8, hp.Y))
			plus.MoveTo(f32.Pt(hp.X, hp.Y-3.8))
			plus.LineTo(f32.Pt(hp.X, hp.Y+3.8))
			paint.FillShape(gtx.Ops, strokeCol, clip.Stroke{Path: plus.End(), Width: 1.8}.Op())

			if isDrag {
				sharpLbl := app.FuselageCapSharpnessLabel(p.fusNodeDragSharpness)
				lbl := fmt.Sprintf("%s L=%.2fm ΔZ=%+.2fm · %s · Wheel/Alt", tag, p.fusNodeDragPullLen, p.fusNodeDragDroopZ, sharpLbl)
				drawCanvasTag(gtx, th, pal, lbl, int(hp.X)+14, int(hp.Y)-11, activeCol, physW, physH)
			} else if isHov {
				isRear := kind == "cap_rear"
				if _, capCount, _, _, _, hasCap := app.DetectFuselageEndCapRange(f, isRear); hasCap && capCount >= 1 {
					drawCanvasTag(gtx, th, pal, tag+" TIP (Drag: Scale Cap · Wheel/Alt: Sharpness)", int(hp.X)+14, int(hp.Y)-11, pal.steelBlue, physW, physH)
				} else {
					drawCanvasTag(gtx, th, pal, tag+" CAP (Click/Drag · Wheel/Alt: Sharpness)", int(hp.X)+14, int(hp.Y)-11, pal.steelBlue, physW, physH)
				}
			}
		}
		drawEndHandle("cap_front", 0, frontW, "FRONT")
		drawEndHandle("cap_rear", nSta-1, rearW, "REAR")
	}

	for i := 0; i < nSta; i++ {
		if !centerOK[i] {
			continue
		}
		cp := centerScr[i]
		isAct := i == activeSta
		isDrag := p.fusNodeDragKind == "station" && p.fusNodeDragStaIdx == i
		isHov := p.stationNodeHoverKind == "station" && p.stationNodeHoverIdx == i
		switch {
		case isDrag || isAct:
			drawFilledCircle(gtx.Ops, cp, 9.8, haloCol)
			drawFilledCircle(gtx.Ops, cp, 7.2, activeCol)
			drawFilledCircle(gtx.Ops, cp, 2.8, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF})
		case isHov:
			drawFilledCircle(gtx.Ops, cp, 9.2, haloCol)
			drawFilledCircle(gtx.Ops, cp, 6.8, pal.amber)
			drawFilledCircle(gtx.Ops, cp, 2.4, color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xFF})
		default:
			drawFilledCircle(gtx.Ops, cp, 7.8, haloCol)
			drawFilledCircle(gtx.Ops, cp, 5.8, pal.plateBg)
			drawCircleStroke(gtx.Ops, cp, 5.8, pal.inkPrimary, 1.8)
		}
		if isDrag {
			if p.fusNodeDragCapReshape {
				tag := "FRONT"
				if p.fusNodeDragCapIsRear {
					tag = "REAR"
				}
				sharpLbl := app.FuselageCapSharpnessLabel(p.fusNodeDragSharpness)
				lbl := fmt.Sprintf("%s L=%.2fm ΔZ=%+.2fm · %s · Wheel/Alt", tag, p.fusNodeDragPullLen, p.fusNodeDragDroopZ, sharpLbl)
				drawCanvasTag(gtx, th, pal, lbl, int(cp.X)+14, int(cp.Y)-11, activeCol, physW, physH)
			} else {
				sec := f.Sections[i]
				lbl := fmt.Sprintf("STA %d X=%.2fm Z=%+.2fm", i+1, sec.StationX, sec.CenterZ)
				drawCanvasTag(gtx, th, pal, lbl, int(cp.X)+14, int(cp.Y)-11, activeCol, physW, physH)
			}
		} else if isHov {
			drawCanvasTag(gtx, th, pal, fmt.Sprintf("STA %d (Drag X/Z)", i+1), int(cp.X)+14, int(cp.Y)-11, pal.amber, physW, physH)
		}
	}
	return centerScr, centerOK
}

// drawFuselageStationRingsOverlay renders all fuselage station rings in 3D when the
// Cross-Section Editor is active, highlighting the active station in Signal Orange with
// a clean non-overlapping center station pill, optional zoomed-in TOP marker, clickable
// centerline station nodes for all stations, and midpoint '+' split handles.
func (p *ViewportPanel) drawFuselageStationRingsOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	f, _, moveDelta, valid := p.activeFuselageForStationOverlay()
	if !valid {
		return
	}
	nSta := len(f.Sections)
	activeSta := clampInt(p.ctrl.ActiveStation, 0, nSta-1)

	inactiveCol := color.NRGBA{R: 0xD8, G: 0xE2, B: 0xEE, A: 0x8C}
	if !th.Dark {
		inactiveCol = color.NRGBA{R: 0x2F, G: 0x39, B: 0x48, A: 0x8C}
	}
	activeCol := pal.signalOrange
	haloCol := color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xD8}

	offsetPts := func(pts []math3d.Vec3) []math3d.Vec3 {
		if moveDelta.X == 0 && moveDelta.Y == 0 && moveDelta.Z == 0 {
			return pts
		}
		out := make([]math3d.Vec3, len(pts))
		for i, pt := range pts {
			out[i] = pt.Add(moveDelta)
		}
		return out
	}

	strokeRing := func(pts []math3d.Vec3, open bool, col color.NRGBA, width float32) []f32.Point {
		screenPts := make([]f32.Point, len(pts))
		okPts := make([]bool, len(pts))
		for i, w := range pts {
			screenPts[i], okPts[i] = projectWorldToScreen(cam, w, physW, physH)
		}
		var path clip.Path
		path.Begin(gtx.Ops)
		hasSeg := false
		for i := 0; i < len(pts); i++ {
			next := i + 1
			if next >= len(pts) {
				if open {
					break
				}
				next = 0
			}
			if !okPts[i] || !okPts[next] {
				continue
			}
			path.MoveTo(screenPts[i])
			path.LineTo(screenPts[next])
			hasSeg = true
		}
		if hasSeg {
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: path.End(), Width: width}.Op())
		}
		return screenPts
	}

	var mirFus *model.FuselageSpec
	if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
		mCopy := f
		mCopy.Symmetric = false
		mCopy.OriginCAD = math3d.Vec3{X: f.OriginCAD.X, Y: -f.OriginCAD.Y, Z: f.OriginCAD.Z}
		mCopy.RotationDeg = math3d.Vec3{X: -f.RotationDeg.X, Y: f.RotationDeg.Y, Z: -f.RotationDeg.Z}
		mirFus = &mCopy
	}

	// Draw crisp wireframe loops for all non-active stations first.
	for sIdx := 0; sIdx < nSta; sIdx++ {
		if sIdx == activeSta {
			continue
		}
		pts, open := fuselageStationWorldPoints(f, sIdx)
		if len(pts) >= 2 {
			strokeRing(offsetPts(pts), open, inactiveCol, 1.5)
		}
		if mirFus != nil {
			if mPts, mOpen := fuselageStationWorldPoints(*mirFus, sIdx); len(mPts) >= 2 {
				strokeRing(offsetPts(mPts), mOpen, inactiveCol, 1.5)
			}
		}
	}

	// Draw the active station ring in bold Signal Orange (and symmetric mirror if applicable).
	if mirFus != nil {
		if mPts, mOpen := fuselageStationWorldPoints(*mirFus, activeSta); len(mPts) >= 2 {
			shifted := offsetPts(mPts)
			strokeRing(shifted, mOpen, haloCol, 4.4)
			strokeRing(shifted, mOpen, activeCol, 2.6)
		}
	}
	activePts, activeOpen := fuselageStationWorldPoints(f, activeSta)
	if len(activePts) < 2 {
		return
	}
	activePts = offsetPts(activePts)
	strokeRing(activePts, activeOpen, haloCol, 5.4)
	activeScreen := strokeRing(activePts, activeOpen, activeCol, 3.2)

	// Draw fuselage centerline spine, station nodes, midpoint '+' split nodes, and Front/Rear end-handles.
	centerScr, centerOK := p.drawFuselageCenterlineHandlesOverlay(gtx, th, cam, pal, physW, physH)

	// Draw +Y Width and +Z Height outer-perimeter resize handles on the active station.
	if posY, posZ, hasPerim := fuselageStationPerimeterHandleWorldPositions(f, activeSta, moveDelta); hasPerim {
		drawPerimHandle := func(kind, axisTag, dimPrefix string, handleW math3d.Vec3) {
			hp, okH := projectWorldToScreen(cam, handleW, physW, physH)
			if !okH {
				return
			}
			if activeSta < len(centerOK) && centerOK[activeSta] {
				drawDashedLine(gtx.Ops, centerScr[activeSta], hp, pal.slate, 1.3, 4, 3)
			}
			isDrag := p.fusNodeDragKind == kind
			isHov := p.stationNodeHoverKind == kind
			r := float32(8.2)
			fillCol := pal.plateBg
			strokeCol := pal.inkPrimary
			textCol := pal.inkPrimary
			if isDrag {
				r = 10.0
				fillCol = activeCol
				strokeCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
				textCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
			} else if isHov {
				r = 9.5
				fillCol = pal.amber
				strokeCol = color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xFF}
				textCol = color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xFF}
			}
			drawFilledCircle(gtx.Ops, hp, r+2.0, haloCol)
			drawFilledCircle(gtx.Ops, hp, r, fillCol)
			drawCircleStroke(gtx.Ops, hp, r, strokeCol, 2.0)
			drawCenteredGizmoBadgeText(gtx, th, dimPrefix, hp, textCol)

			if isDrag {
				lbl := fmt.Sprintf("%s %s=%.3fm", axisTag, dimPrefix, p.fusNodeDragDimVal)
				drawCanvasTag(gtx, th, pal, lbl, int(hp.X)+14, int(hp.Y)-11, activeCol, physW, physH)
			} else if isHov {
				drawCanvasTag(gtx, th, pal, axisTag+" (Drag)", int(hp.X)+14, int(hp.Y)-11, pal.amber, physW, physH)
			}
		}
		drawPerimHandle("ring_y", "+Y WIDTH", "W", posY)
		drawPerimHandle("ring_z", "+Z HEIGHT", "H", posZ)
	}

	// Render ONE clean compact station pill at the active ring center (zero L/R clutter).
	var centerPt f32.Point
	hasCenter := activeSta < len(centerOK) && centerOK[activeSta]
	if hasCenter {
		centerPt = centerScr[activeSta]
		staLbl := fmt.Sprintf("STA %d/%d · %s", activeSta+1, nSta, stationEndLabel(activeSta, nSta))
		drawCanvasTag(gtx, th, pal, staLbl, int(centerPt.X)+12, int(centerPt.Y)-11, activeCol, physW, physH)
	}

	// Show a subtle non-overlapping TOP marker ONLY when zoomed in (clear >= 42 px from center pill).
	topIdx := 0
	sec := f.Sections[activeSta]
	open, startDeg, endDeg := f.EffectiveOpenArc(sec)
	pts2D := loopEditorContourPoints(sec, open, startDeg, endDeg)
	for i, pt := range pts2D {
		if pt[1] > pts2D[topIdx][1] {
			topIdx = i
		}
	}
	if topIdx < len(activePts) {
		if tp, ok := projectWorldToScreen(cam, activePts[topIdx], physW, physH); ok {
			showTop := !hasCenter
			if hasCenter {
				distPx := math.Hypot(float64(tp.X-centerPt.X), float64(tp.Y-centerPt.Y))
				showTop = distPx >= 42.0
			}
			if showTop {
				drawFilledCircle(gtx.Ops, tp, 3.6, pal.steelBlue)
				drawCanvasTag(gtx, th, pal, "TOP", int(tp.X)-18, int(tp.Y)-24, pal.steelBlue, physW, physH)
			}
		}
	}

	// Highlight hovered / active 2D CSE vertex directly on the 3D active station ring.
	drawVertMarker := func(vIdx int, isActive bool) {
		if vIdx < 0 || vIdx >= len(activePts) || vIdx >= len(activeScreen) {
			return
		}
		if pt, ok := projectWorldToScreen(cam, activePts[vIdx], physW, physH); ok {
			if isActive {
				drawFilledCircle(gtx.Ops, pt, 8.0, color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0x70})
				drawFilledCircle(gtx.Ops, pt, 5.2, activeCol)
				drawFilledCircle(gtx.Ops, pt, 2.6, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF})
			} else {
				drawFilledCircle(gtx.Ops, pt, 6.5, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x60})
				drawCircleStroke(gtx.Ops, pt, 5.0, activeCol, 2.0)
			}
		}
	}
	if p.ctrl.HoverCSEVert >= 0 && p.ctrl.HoverCSEVert != p.ctrl.ActiveCSEVert {
		drawVertMarker(p.ctrl.HoverCSEVert, false)
	}
	if p.ctrl.ActiveCSEVert >= 0 {
		drawVertMarker(p.ctrl.ActiveCSEVert, true)
	}
}

// selectNearestFuselageStationAndVert projects all station rings of fuselage fIdx
// to screen space, finds the nearest station and vertex to clickPos, and syncs
// ActiveStation + ActiveCSEVert.
func (p *ViewportPanel) selectNearestFuselageStationAndVert(fIdx int, clickPos f32.Point, physW, physH int) bool {
	if p == nil || p.ctrl == nil || physW < 2 || physH < 2 {
		return false
	}
	cur := p.ctrl.ActiveModelSnapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	f := cur.Geometry.Fuselages[fIdx]
	if len(f.Sections) == 0 {
		return false
	}
	bestSta := -1
	bestVert := -1
	bestDist := math.MaxFloat64
	px, py := float64(clickPos.X), float64(clickPos.Y)
	for sIdx := range f.Sections {
		pts, _ := fuselageStationWorldPoints(f, sIdx)
		for vIdx, w := range pts {
			sp, ok := projectWorldToScreen(p.ctrl.Camera, w, physW, physH)
			if !ok {
				continue
			}
			d := math.Hypot(float64(sp.X)-px, float64(sp.Y)-py)
			if d < bestDist {
				bestDist = d
				bestSta = sIdx
				bestVert = vIdx
			}
		}
	}
	if bestSta < 0 {
		return false
	}
	p.ctrl.ActiveStation = bestSta
	p.ctrl.ActiveCSEVert = bestVert
	p.ctrl.RebuildScene()
	p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
	return true
}
