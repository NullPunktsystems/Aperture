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
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
)

func drawProjected3DRing(
	ops *op.Ops,
	cam camera.State,
	center, u, v math3d.Vec3,
	radius float64,
	col color.NRGBA,
	width float32,
	physW, physH int,
) {
	const segs = 40
	var path clip.Path
	path.Begin(ops)
	started := false
	for i := 0; i <= segs; i++ {
		ang := float64(i) * 2.0 * math.Pi / segs
		pt3 := center.Add(u.Scale(radius * math.Cos(ang))).Add(v.Scale(radius * math.Sin(ang)))
		spt, ok := projectWorldToScreen(cam, pt3, physW, physH)
		if !ok {
			started = false
			continue
		}
		if !started {
			path.MoveTo(spt)
			started = true
		} else {
			path.LineTo(spt)
		}
	}
	paint.FillShape(ops, col, clip.Stroke{Path: path.End(), Width: width}.Op())
}

func (p *ViewportPanel) gizmoPrecisionBtn(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	clk *widget.Clickable,
	label string,
	active bool,
	onClick func(),
) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(20))
			macro := op.Record(gtx.Ops)
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = pal.inkSecondary
			if active {
				lbl.Color = pal.signalOrange
			}
			lbl.MaxLines = 1
			td := layout.Inset{Left: unit.Dp(5), Right: unit.Dp(5)}.Layout(gtx, lbl.Layout)
			tCall := macro.Stop()
			w := max(td.Size.X, gtx.Dp(unit.Dp(42)))
			rect := image.Rect(0, 0, w, h)
			bg := th.Pal.BgElevated
			if active {
				bg = th.Pal.BgSelection
			} else if clk.Hovered() {
				bg = th.Pal.BgHover
			}
			paint.FillShape(gtx.Ops, bg, clip.Rect(rect).Op())
			border := pal.plateBorder
			if active {
				border = pal.signalOrange
			}
			paint.FillShape(gtx.Ops, border, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
			off := op.Offset(image.Pt((w-td.Size.X)/2, max(0, (h-td.Size.Y)/2))).Push(gtx.Ops)
			tCall.Add(gtx.Ops)
			off.Pop()
			return layout.Dimensions{Size: image.Pt(w, h)}
		})
	})
}

type wingNodeHandle struct {
	wingIdx int
	secIdx  int
	kind    string // "le", "te", "thick"
	label   string
	pos3D   math3d.Vec3
}

func (p *ViewportPanel) selectedWingNodeHandles() []wingNodeHandle {
	m := p.ctrl.Store.Snapshot()
	if m == nil || p.ctrl.SelectedComp == 0 {
		return nil
	}
	nFus := len(m.Geometry.Fuselages)
	wIdx := int(p.ctrl.SelectedComp) - nFus - 1
	if wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
		return nil
	}
	w := m.Geometry.Wings[wIdx]
	if len(w.Sections) < 2 {
		return nil
	}
	handles := make([]wingNodeHandle, 0, len(w.Sections)*2+1)
	curX, curY, curZ := w.OriginCAD.X, w.OriginCAD.Y, w.OriginCAD.Z
	for i, sec := range w.Sections {
		if i > 0 {
			prev := w.Sections[i-1]
			dy := sec.SpanY - prev.SpanY
			curX += math.Tan(prev.SweepRad)*dy + sec.OffsetCAD.X
			curY = w.OriginCAD.Y + sec.SpanY + sec.OffsetCAD.Y
			curZ += math.Tan(prev.Dihedral)*dy + sec.OffsetCAD.Z
		}
		le := math3d.Vec3{X: curX, Y: curY, Z: curZ}
		te := math3d.Vec3{X: curX + sec.Chord, Y: curY, Z: curZ}
		tag := fmt.Sprintf("S%d", i+1)
		if i == 0 {
			tag = "ROOT"
		} else if i == len(w.Sections)-1 {
			tag = "TIP"
		}
		handles = append(handles,
			wingNodeHandle{wingIdx: wIdx, secIdx: i, kind: "le", label: tag + " LE", pos3D: le},
			wingNodeHandle{wingIdx: wIdx, secIdx: i, kind: "te", label: tag + " TE", pos3D: te},
		)
		if i == len(w.Sections)-1 {
			thick := sec.Airfoil.ThickMax
			if thick <= 0 {
				thick = 0.08
			}
			thPt := math3d.Vec3{X: curX + sec.Chord*0.30, Y: curY, Z: curZ + sec.Chord*thick*0.65 + 0.14}
			handles = append(handles, wingNodeHandle{wingIdx: wIdx, secIdx: i, kind: "thick", label: "THICK", pos3D: thPt})
		}
	}
	return handles
}

func (p *ViewportPanel) drawWingNodeHandlesOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	handles := p.selectedWingNodeHandles()
	if len(handles) == 0 {
		return
	}
	// Draw crisp wireframe connecting LE/TE nodes
	for i := 0; i+1 < len(handles); i += 2 {
		if handles[i].kind != "le" || handles[i+1].kind != "te" {
			break
		}
		a, okA := projectWorldToScreen(cam, handles[i].pos3D, physW, physH)
		b, okB := projectWorldToScreen(cam, handles[i+1].pos3D, physW, physH)
		if okA && okB {
			drawDashedLine(gtx.Ops, a, b, pal.signalOrange, 1.4, 5, 3)
		}
	}
	for i, h := range handles {
		pt, ok := projectWorldToScreen(cam, h.pos3D, physW, physH)
		if !ok {
			continue
		}
		r := 5
		fill := pal.signalOrange
		if h.kind == "thick" {
			fill = pal.steelBlue
		}
		if p.wingNodeDragIdx == i {
			r = 7
			fill = color.NRGBA{R: 0xFF, G: 0xB0, B: 0x67, A: 0xFF}
		}
		box := image.Rect(int(pt.X)-r, int(pt.Y)-r, int(pt.X)+r, int(pt.Y)+r)
		paint.FillShape(gtx.Ops, fill, clip.Rect(box).Op())
		paint.FillShape(gtx.Ops, color.NRGBA{R: 0x10, G: 0x12, B: 0x15, A: 0xFF}, clip.Stroke{Path: clip.Rect(box).Path(), Width: 1.5}.Op())
		drawCanvasTag(gtx, th, pal, h.label, int(pt.X)+8, int(pt.Y)-10, fill, physW, physH)
	}
}

func (p *ViewportPanel) drawRuler3DOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	vp := &p.ctrl.Viewport
	if !vp.RulerHasP0 {
		drawCanvasTag(gtx, th, pal, "3D RULER · Click 2 points in viewport to measure", gtx.Dp(unit.Dp(12)), gtx.Dp(unit.Dp(48)), pal.signalOrange, physW, physH)
		return
	}
	s0, ok0 := projectWorldToScreen(cam, vp.RulerP0, physW, physH)
	if ok0 {
		drawFilledCircle(gtx.Ops, s0, 5.0, pal.signalOrange)
		drawCircleStroke(gtx.Ops, s0, 8.0, pal.inkPrimary, 1.5)
	}
	if !vp.RulerHasP1 {
		drawCanvasTag(gtx, th, pal, fmt.Sprintf("P0 (%.2f, %.2f, %.2f m) · Click P1", vp.RulerP0.X, vp.RulerP0.Y, vp.RulerP0.Z), gtx.Dp(unit.Dp(12)), gtx.Dp(unit.Dp(48)), pal.signalOrange, physW, physH)
		return
	}
	s1, ok1 := projectWorldToScreen(cam, vp.RulerP1, physW, physH)
	if ok1 {
		drawFilledCircle(gtx.Ops, s1, 5.0, pal.signalOrange)
		drawCircleStroke(gtx.Ops, s1, 8.0, pal.inkPrimary, 1.5)
	}
	if ok0 && ok1 {
		drawDashedLine(gtx.Ops, s0, s1, pal.signalOrange, 2.2, 6, 4)
		d := vp.RulerP1.Sub(vp.RulerP0)
		dist := d.Norm()
		horiz := math.Hypot(d.X, d.Y)
		elevDeg := math.Atan2(d.Z, math.Max(horiz, 1e-6)) * 180.0 / math.Pi
		azDeg := math.Atan2(d.Y, d.X) * 180.0 / math.Pi
		midX := int((s0.X + s1.X) * 0.5)
		midY := int((s0.Y + s1.Y) * 0.5)
		txt := fmt.Sprintf("%.3f m  |  Δ(%.2f, %.2f, %.2f)  |  EL %.1f° AZ %.1f°", dist, d.X, d.Y, d.Z, elevDeg, azDeg)
		drawCanvasTag(gtx, th, pal, txt, midX+10, midY-14, pal.signalOrange, physW, physH)
	}
}

func (p *ViewportPanel) drawBlueprintPlaneOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	bp := &p.ctrl.Viewport.BlueprintPlane
	if !bp.Active || bp.Image == nil {
		return
	}
	halfL := bp.ScaleM * 0.5
	aspect := float64(bp.Image.Bounds().Dy()) / float64(max(1, bp.Image.Bounds().Dx()))
	halfW := halfL * aspect
	corners3D := [4]math3d.Vec3{
		bp.Origin.Add(math3d.Vec3{X: -halfL, Y: -halfW, Z: 0}),
		bp.Origin.Add(math3d.Vec3{X: +halfL, Y: -halfW, Z: 0}),
		bp.Origin.Add(math3d.Vec3{X: +halfL, Y: +halfW, Z: 0}),
		bp.Origin.Add(math3d.Vec3{X: -halfL, Y: +halfW, Z: 0}),
	}
	var pts [4]f32.Point
	minX, minY := float32(physW), float32(physH)
	maxX, maxY := float32(0), float32(0)
	for i, c3 := range corners3D {
		sp, ok := projectWorldToScreen(cam, c3, physW, physH)
		if !ok {
			return
		}
		pts[i] = sp
		if sp.X < minX {
			minX = sp.X
		}
		if sp.Y < minY {
			minY = sp.Y
		}
		if sp.X > maxX {
			maxX = sp.X
		}
		if sp.Y > maxY {
			maxY = sp.Y
		}
	}
	w := int(maxX - minX)
	h := int(maxY - minY)
	if w < 16 || h < 16 {
		return
	}
	if p.ov.bpCachedImg != bp.Image {
		p.ov.bpCachedImg = bp.Image
		p.ov.bpImageOp = paint.NewImageOp(bp.Image)
	}
	// Draw translucent PNG inside projected bounding quad with 1px grid-aligned frame
	off := op.Offset(image.Pt(int(minX), int(minY))).Push(gtx.Ops)
	scaleX := float32(w) / float32(max(1, bp.Image.Bounds().Dx()))
	scaleY := float32(h) / float32(max(1, bp.Image.Bounds().Dy()))
	aff := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(scaleX, scaleY))).Push(gtx.Ops)
	p.ov.bpImageOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	aff.Pop()
	off.Pop()

	var frame clip.Path
	frame.Begin(gtx.Ops)
	frame.MoveTo(pts[0])
	frame.LineTo(pts[1])
	frame.LineTo(pts[2])
	frame.LineTo(pts[3])
	frame.Close()
	paint.FillShape(gtx.Ops, pal.signalOrange, clip.Stroke{Path: frame.End(), Width: 1.5}.Op())
}

func (p *ViewportPanel) gizmoNudgeBtn(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	clk *widget.Clickable,
	label string,
	axisCol color.NRGBA,
	axis int,
	deltaM float64,
) layout.Dimensions {
	if clk.Clicked(gtx) {
		p.ctrl.ActiveGizmoAxis = axis
		p.SimulateGizmoDrag(axis, deltaM, true)
	}
	return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(20))
			macro := op.Record(gtx.Ops)
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = axisCol
			lbl.MaxLines = 1
			td := layout.Inset{Left: unit.Dp(5), Right: unit.Dp(5)}.Layout(gtx, lbl.Layout)
			tCall := macro.Stop()
			w := max(td.Size.X, gtx.Dp(unit.Dp(26)))
			rect := image.Rect(0, 0, w, h)
			bg := th.Pal.BgElevated
			if clk.Hovered() {
				bg = th.Pal.BgHover
			}
			paint.FillShape(gtx.Ops, bg, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, pal.plateBorder, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
			off := op.Offset(image.Pt((w-td.Size.X)/2, max(0, (h-td.Size.Y)/2))).Push(gtx.Ops)
			tCall.Add(gtx.Ops)
			off.Pop()
			return layout.Dimensions{Size: image.Pt(w, h)}
		})
	})
}

// layoutSectionCutBar renders the toggleable flush bottom Section Cut X-Station slider bar
// (`X = 0..L m`) directly above the docked bottom viewport tool strip.
func (p *ViewportPanel) layoutSectionCutBar(gtx layout.Context, th *theme.Theme, physW, barY int) int {
	if p.ctrl == nil || (!p.ctrl.Viewport.ShowSectionBar && !p.ctrl.SliceActive) {
		return 0
	}
	pal := makeCADOverlayPalette(th)
	barH := gtx.Dp(unit.Dp(28))
	minX, maxX := p.ctrl.AirframeXBounds()
	spanX := maxX - minX
	if spanX < 0.5 {
		spanX = 16.0
		maxX = minX + spanX
	}
	curX := clampF64(float64(p.ctrl.SliceX), minX, maxX)
	norm := float32((curX - minX) / spanX)
	if !p.ov.secSlider.Dragging() {
		p.ov.secSlider.Value = norm
	}

	off := op.Offset(image.Pt(0, max(0, barY-barH))).Push(gtx.Ops)
	defer off.Pop()

	rect := image.Rect(0, 0, physW, barH)
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect(rect).Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Max: image.Pt(physW, 1)}.Op())
	paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(3, barH)}.Op())

	components.HRow(gtx, barH, unit.Dp(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, "SECTION CUT X")
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = pal.signalOrange
			lbl.MaxLines = 1
			return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CenteredLabel(gtx, barH, layout.W, lbl)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.ov.secDec, "-0.25m", false, barH-4, func() {
				next := clampF64(float64(p.ctrl.SliceX)-0.25, minX, maxX)
				p.ctrl.SliceActive = true
				p.ctrl.SliceX = float32(next)
				p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				dims, changed := layoutMachinedSectionSlider(gtx, th, pal, &p.ov.secSlider)
				if changed {
					p.ctrl.SliceActive = true
					p.ctrl.SliceX = float32(minX + float64(p.ov.secSlider.Value)*spanX)
					p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
				}
				return dims
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.ov.secInc, "+0.25m", false, barH-4, func() {
				next := clampF64(float64(p.ctrl.SliceX)+0.25, minX, maxX)
				p.ctrl.SliceActive = true
				p.ctrl.SliceX = float32(next)
				p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			txt := fmt.Sprintf("X = %5.2f / %.2f m", curX, maxX)
			lbl := material.Body2(th.Mat, txt)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = pal.inkPrimary
			lbl.MaxLines = 1
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CenteredLabel(gtx, barH, layout.E, lbl)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.ov.secOff, "OFF", false, barH-4, func() {
				p.ctrl.SliceActive = false
				p.ctrl.Viewport.ShowSectionBar = false
				p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
			})
		}),
	)
	return barH
}

func layoutMachinedSectionSlider(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	fl *widget.Float,
) (layout.Dimensions, bool) {
	h := gtx.Dp(unit.Dp(20))
	w := max(gtx.Dp(unit.Dp(80)), gtx.Constraints.Max.X)
	trackH := gtx.Dp(unit.Dp(4))
	thumbW := gtx.Dp(unit.Dp(8))
	thumbH := gtx.Dp(unit.Dp(14))

	changed := fl.Update(gtx)
	val := fl.Value
	if val < 0 {
		val = 0
	} else if val > 1 {
		val = 1
	}

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(w, h))
	cy := h / 2
	trackY0 := cy - trackH/2
	trackY1 := trackY0 + trackH
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, trackY0), Max: image.Pt(w, trackY1)}.Op())
	fillW := int(float32(w) * val)
	if fillW > 0 {
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Min: image.Pt(0, trackY0), Max: image.Pt(fillW, trackY1)}.Op())
	}
	tx := clampInt(fillW-thumbW/2, 0, max(0, w-thumbW))
	ty := (h - thumbH) / 2
	thumbRect := image.Rect(tx, ty, tx+thumbW, ty+thumbH)
	paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect(thumbRect).Op())
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Stroke{Path: clip.Rect(thumbRect).Path(), Width: 1}.Op())
	fl.Layout(sgtx, layout.Horizontal, unit.Dp(thumbW))
	return layout.Dimensions{Size: image.Pt(w, h)}, changed
}

func (p *ViewportPanel) drawSectionCutCanvasPlane(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	sc := p.ctrl.Scene()
	var zMin, zMax float64 = -1.8, 2.2
	if sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
		zMin = sc.Primary.BBox.Min.Z - 0.4
		zMax = sc.Primary.BBox.Max.Z + 0.4
	}
	sx := float64(p.ctrl.SliceX)
	pBot, ok0 := projectWorldToScreen(cam, math3d.Vec3{X: sx, Y: 0, Z: zMin}, physW, physH)
	pTop, ok1 := projectWorldToScreen(cam, math3d.Vec3{X: sx, Y: 0, Z: zMax}, physW, physH)
	if !ok0 || !ok1 {
		return
	}
	lineCol := pal.signalOrange
	lineCol.A = 0xB0
	drawDashedLine(gtx.Ops, pBot, pTop, lineCol, 1.4, 6, 4)
	drawCanvasTag(gtx, th, pal, fmt.Sprintf("SEC X=%.2fm", sx), int(pTop.X)+6, int(pTop.Y)-10, pal.signalOrange, physW, physH)
}

// drawCGNPOverlay draws projected 3D CG (Signal Orange reticle) and Neutral Point (NP)
// markers connected by a dashed static-margin line.
func (p *ViewportPanel) drawCGNPOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	cg, np, massKg, smPct := p.resolveCGAndNP()
	cgPt, okCG := projectWorldToScreen(cam, cg, physW, physH)
	npPt, okNP := projectWorldToScreen(cam, np, physW, physH)
	if okCG && okNP {
		connCol := pal.inkSecondary
		connCol.A = 0xAA
		drawDashedLine(gtx.Ops, cgPt, npPt, connCol, 1.4, 5, 4)
	}
	if okCG {
		// Signal Orange CG reticle (circle + crosshair + center square).
		drawCircleStroke(gtx.Ops, cgPt, 9.0, pal.signalOrange, 2.0)
		var cross clip.Path
		cross.Begin(gtx.Ops)
		cross.MoveTo(f32.Pt(cgPt.X-14, cgPt.Y))
		cross.LineTo(f32.Pt(cgPt.X+14, cgPt.Y))
		cross.MoveTo(f32.Pt(cgPt.X, cgPt.Y-14))
		cross.LineTo(f32.Pt(cgPt.X, cgPt.Y+14))
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.Stroke{Path: cross.End(), Width: 1.6}.Op())
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{
			Min: image.Pt(int(cgPt.X)-3, int(cgPt.Y)-3),
			Max: image.Pt(int(cgPt.X)+3, int(cgPt.Y)+3),
		}.Op())
		tagX := int(cgPt.X) - 188
		tagY := int(cgPt.Y) + 46
		// Keep CG readout badge clear of the active transform gizmo Z-axis arrow.
		if p.ctrl.GizmoOverlayVisible() {
			if info := p.ctrl.ResolvePartInspectInfo(); info.Valid {
				if gPt, okG := projectWorldToScreen(cam, info.Pivot, physW, physH); okG {
					dx := float64(tagX+80) - float64(gPt.X)
					dy := float64(tagY) - float64(gPt.Y)
					if math.Abs(dx) < 120 && math.Abs(dy) < 100 {
						tagY = int(cgPt.Y) + 74
						tagX = int(cgPt.X) - 210
					}
				}
			}
		}
		drawCanvasTag(
			gtx, th, pal,
			fmt.Sprintf("CG  X=%.2fm · %.0f kg", cg.X, massKg),
			tagX, tagY,
			pal.signalOrange, physW, physH,
		)
	}
	if okNP {
		// Steel-blue NP diamond reticle.
		const r = float32(8.0)
		var dia clip.Path
		dia.Begin(gtx.Ops)
		dia.MoveTo(f32.Pt(npPt.X, npPt.Y-r))
		dia.LineTo(f32.Pt(npPt.X+r, npPt.Y))
		dia.LineTo(f32.Pt(npPt.X, npPt.Y+r))
		dia.LineTo(f32.Pt(npPt.X-r, npPt.Y))
		dia.Close()
		paint.FillShape(gtx.Ops, pal.steelBlue, clip.Stroke{Path: dia.End(), Width: 2.0}.Op())
		drawCanvasTag(
			gtx, th, pal,
			fmt.Sprintf("NP  X=%.2fm · SM %+.1f%%", np.X, smPct),
			int(npPt.X)+18, int(npPt.Y)+16,
			pal.steelBlue, physW, physH,
		)
	}
}

func (p *ViewportPanel) resolveCGAndNP() (cg, np math3d.Vec3, massKg, smPct float64) {
	c := p.ctrl
	minX, maxX := c.AirframeXBounds()
	midX := minX + 0.52*(maxX-minX)

	cg = c.LiveMass.CGCAD
	massKg = c.LiveMass.MassKg
	if massKg <= 0 {
		cg = c.LiveHWMass.CG
		massKg = c.LiveHWMass.TotalMassKg
	}
	if massKg <= 0 {
		massKg = 14800
		cg = math3d.Vec3{X: midX, Y: 0, Z: 0.05}
	}

	mac := 3.4
	if m := c.Store.Snapshot(); m != nil && len(m.Geometry.Wings) > 0 {
		w := m.Geometry.Wings[0]
		if len(w.Sections) >= 2 && w.Sections[0].Chord > 0.2 {
			cr := w.Sections[0].Chord
			ct := w.Sections[len(w.Sections)-1].Chord
			taper := ct / cr
			mac = 0.67 * cr * (1 + taper + taper*taper) / math.Max(0.2, 1+taper)
		}
	}
	smFrac := 0.065
	if c.LiveAero.CLAlpha > 0.2 && c.LiveAero.CmAlpha != 0 {
		smFrac = clampF64(-c.LiveAero.CmAlpha/c.LiveAero.CLAlpha, -0.15, 0.35)
	}
	np = math3d.Vec3{X: cg.X + smFrac*mac, Y: cg.Y, Z: cg.Z}
	smPct = smFrac * 100.0
	return cg, np, massKg, smPct
}

// drawPhysicsVectorsOverlay draws live scaled Lift, Drag, Thrust, and Weight 3D force arrows.
func (p *ViewportPanel) drawPhysicsVectorsOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	cg, _, massKg, _ := p.resolveCGAndNP()
	weightKN := massKg * 9.80665 / 1000.0
	liftKN := weightKN
	if p.ctrl.LiveFlyActive && p.ctrl.LiveFly.Telemetry.GLoad != 0 {
		liftKN = weightKN * math.Max(0.2, p.ctrl.LiveFly.Telemetry.GLoad)
	}
	ld := p.ctrl.LiveAero.LDMax
	if ld < 2.0 {
		ld = 9.2
	}
	dragKN := liftKN / ld
	thrustKN := p.ctrl.LiveProp.NetThrustKN
	if p.ctrl.LiveFlyActive && p.ctrl.LiveFly.Telemetry.ThrustKN > 0 {
		thrustKN = p.ctrl.LiveFly.Telemetry.ThrustKN
	}
	if thrustKN <= 0.1 {
		thrustKN = math.Max(dragKN*1.15, 85.0)
	}

	minX, maxX := p.ctrl.AirframeXBounds()
	noseOrigin := math3d.Vec3{X: minX + 1.2, Y: 0, Z: cg.Z}
	tailOrigin := math3d.Vec3{X: maxX - 0.3, Y: 0, Z: cg.Z}

	scaleLen := func(kn float64) float64 {
		return clampF64(1.6+kn/95.0, 1.6, 3.6)
	}

	type forceVec struct {
		origin math3d.Vec3
		dir    math3d.Vec3
		length float64
		col    color.NRGBA
		label  string
		offX   int
		offY   int
	}
	forces := []forceVec{
		{cg, math3d.Vec3{Z: 1}, scaleLen(liftKN), pal.steelBlue, fmt.Sprintf("LIFT  %.1f kN", liftKN), 10, -14},
		{cg, math3d.Vec3{Z: -1}, scaleLen(weightKN) * 0.9, pal.slate, fmt.Sprintf("WEIGHT  %.1f kN", weightKN), 10, -4},
		{tailOrigin, math3d.Vec3{X: 1}, scaleLen(dragKN) * 1.15, pal.amber, fmt.Sprintf("DRAG  %.1f kN", dragKN), 10, -10},
		{noseOrigin, math3d.Vec3{X: -1}, scaleLen(thrustKN), pal.signalOrange, fmt.Sprintf("THRUST  %.1f kN", thrustKN), -120, -24},
	}

	for _, fv := range forces {
		p0, ok0 := projectWorldToScreen(cam, fv.origin, physW, physH)
		p1, ok1 := projectWorldToScreen(cam, fv.origin.Add(fv.dir.Scale(fv.length)), physW, physH)
		if !ok0 || !ok1 {
			continue
		}
		drawProjectedArrow(gtx.Ops, p0, p1, fv.col, 2.8, false)
		drawCanvasTag(gtx, th, pal, fv.label, int(p1.X)+fv.offX, int(p1.Y)+fv.offY, fv.col, physW, physH)
	}
}

// drawPipesHarnessOverlay draws projected internal fuel, hydraulic, and 28V avionics harness
// routing lines between installed hardware subsystems.
func (p *ViewportPanel) drawPipesHarnessOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH, bottomReservedPx int,
) {
	minX, maxX := p.ctrl.AirframeXBounds()
	spanX := maxX - minX
	if spanX < 1.0 {
		spanX = 15.0
	}

	// Build deterministic 3D spine bus points from hardware or canonical fuselage stations.
	fuelPts := []math3d.Vec3{
		{X: minX + 0.38*spanX, Y: 0, Z: 0.15},
		{X: minX + 0.56*spanX, Y: 0.35, Z: 0.05},
		{X: minX + 0.84*spanX, Y: 0.42, Z: 0.0},
	}
	hydPts := []math3d.Vec3{
		{X: minX + 0.45*spanX, Y: -0.25, Z: -0.15},
		{X: minX + 0.62*spanX, Y: -1.65, Z: -0.05},
		{X: minX + 0.88*spanX, Y: -0.55, Z: 0.10},
	}
	busPts := []math3d.Vec3{
		{X: minX + 0.12*spanX, Y: 0, Z: 0.05},
		{X: minX + 0.28*spanX, Y: 0, Z: 0.35},
		{X: minX + 0.52*spanX, Y: 0, Z: 0.22},
		{X: minX + 0.78*spanX, Y: 0, Z: 0.18},
	}

	drawRoute := func(pts []math3d.Vec3, col color.NRGBA) {
		var path clip.Path
		path.Begin(gtx.Ops)
		started := false
		for _, wpt := range pts {
			spt, ok := projectWorldToScreen(cam, wpt, physW, physH)
			if !ok {
				continue
			}
			if !started {
				path.MoveTo(spt)
				started = true
			} else {
				path.LineTo(spt)
			}
			paint.FillShape(gtx.Ops, col, clip.Rect{
				Min: image.Pt(int(spt.X)-3, int(spt.Y)-3),
				Max: image.Pt(int(spt.X)+3, int(spt.Y)+3),
			}.Op())
		}
		if started {
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: path.End(), Width: 2.0}.Op())
		}
	}

	drawRoute(fuelPts, pal.steelBlue)
	drawRoute(hydPts, pal.amber)
	drawRoute(busPts, pal.signalOrange)

	// Compact bottom-right legend plate (zero green).
	legY := max(60, physH-bottomReservedPx-gtx.Dp(unit.Dp(34)))
	legX := max(12, physW-gtx.Dp(unit.Dp(268)))
	drawCanvasTag(gtx, th, pal, "ROUTING · 28V BUS · HYD · FUEL", legX, legY, pal.signalOrange, physW, physH)
}
