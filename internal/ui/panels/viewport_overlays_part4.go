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
		off := op.Offset(image.Pt(gtx.Dp(unit.Dp(10)), gtx.Dp(unit.Dp(10)))).Push(gtx.Ops)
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
// of fuselage f, matching the exact vertex ordering of LoopEditorPanel.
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
			w = pivot.Add(rotateVec3EulerDeg(w.Sub(pivot), f.RotationDeg))
		}
		out[i] = w
	}
	return out, open
}

// drawFuselageStationRingsOverlay renders all fuselage station rings in 3D when a
// fuselage is selected, highlighting the active station in Signal Orange with
// TOP / L (-Y) / R (+Y) / STA end tags and the active/hovered 2D CSE vertex dot.
func (p *ViewportPanel) drawFuselageStationRingsOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || p.ctrl.SelectedComp == 0 {
		return
	}
	sel := int(p.ctrl.SelectedComp)
	if sel < 1 || sel > len(cur.Geometry.Fuselages) {
		return
	}
	f := cur.Geometry.Fuselages[sel-1]
	nSta := len(f.Sections)
	if nSta == 0 {
		return
	}
	activeSta := clampInt(p.ctrl.ActiveStation, 0, nSta-1)

	inactiveCol := color.NRGBA{R: 0xD8, G: 0xE2, B: 0xEE, A: 0x58}
	if !th.Dark {
		inactiveCol = color.NRGBA{R: 0x2F, G: 0x39, B: 0x48, A: 0x58}
	}
	activeCol := pal.signalOrange
	haloCol := color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xB8}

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

	// Draw faint wireframe loops for all non-active stations first.
	for sIdx := 0; sIdx < nSta; sIdx++ {
		if sIdx == activeSta {
			continue
		}
		pts, open := fuselageStationWorldPoints(f, sIdx)
		if len(pts) >= 2 {
			strokeRing(pts, open, inactiveCol, 1.2)
		}
		if mirFus != nil {
			if mPts, mOpen := fuselageStationWorldPoints(*mirFus, sIdx); len(mPts) >= 2 {
				strokeRing(mPts, mOpen, inactiveCol, 1.2)
			}
		}
	}

	// Draw the active station ring in bold Signal Orange (and symmetric mirror if applicable).
	if mirFus != nil {
		if mPts, mOpen := fuselageStationWorldPoints(*mirFus, activeSta); len(mPts) >= 2 {
			strokeRing(mPts, mOpen, haloCol, 4.0)
			strokeRing(mPts, mOpen, activeCol, 2.4)
		}
	}
	activePts, activeOpen := fuselageStationWorldPoints(f, activeSta)
	if len(activePts) < 2 {
		return
	}
	strokeRing(activePts, activeOpen, haloCol, 5.0)
	activeScreen := strokeRing(activePts, activeOpen, activeCol, 3.2)

	// Find TOP (+Z), L (-Y), R (+Y) anchor vertices on the active ring.
	topIdx, leftIdx, rightIdx := 0, 0, 0
	sec := f.Sections[activeSta]
	open, startDeg, endDeg := f.EffectiveOpenArc(sec)
	pts2D := loopEditorContourPoints(sec, open, startDeg, endDeg)
	for i, pt := range pts2D {
		if pt[1] > pts2D[topIdx][1] {
			topIdx = i
		}
		if pt[0] < pts2D[leftIdx][0] {
			leftIdx = i
		}
		if pt[0] > pts2D[rightIdx][0] {
			rightIdx = i
		}
	}

	if topIdx < len(activePts) {
		if tp, ok := projectWorldToScreen(cam, activePts[topIdx], physW, physH); ok {
			staLbl := fmt.Sprintf("STA %d/%d · %s", activeSta+1, nSta, stationEndLabel(activeSta, nSta))
			drawCanvasTag(gtx, th, pal, staLbl, int(tp.X)-42, int(tp.Y)-44, activeCol, physW, physH)
			drawCanvasTag(gtx, th, pal, "TOP", int(tp.X)-18, int(tp.Y)-22, pal.steelBlue, physW, physH)
		}
	}
	if leftIdx < len(activePts) && leftIdx != topIdx {
		if lp, ok := projectWorldToScreen(cam, activePts[leftIdx], physW, physH); ok {
			drawCanvasTag(gtx, th, pal, "L (-Y)", int(lp.X)-52, int(lp.Y)-10, pal.amber, physW, physH)
		}
	}
	if rightIdx < len(activePts) && rightIdx != topIdx && rightIdx != leftIdx {
		if rp, ok := projectWorldToScreen(cam, activePts[rightIdx], physW, physH); ok {
			drawCanvasTag(gtx, th, pal, "R (+Y)", int(rp.X)+8, int(rp.Y)-10, pal.amber, physW, physH)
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
	cur := p.ctrl.Store.Snapshot()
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
