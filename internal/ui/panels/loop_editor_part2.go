package panels

import (
	"fmt"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
	"sort"
)

func (p *LoopEditorPanel) layoutInteractiveCanvas(gtx layout.Context, th *theme.Theme, fus model.FuselageSpec, fIdx, sIdx int, sec model.FuselageSection) layout.Dimensions {
	sz := gtx.Constraints.Max
	if sz.X < 60 || sz.Y < 60 {
		return layout.Dimensions{Size: sz}
	}

	cx := float32(sz.X) * 0.5
	cy := float32(sz.Y) * 0.48
	maxHalf := math.Max(math.Max(sec.Width, sec.Height)*0.5, 0.08)
	for _, pt := range sec.ContourYZ {
		maxHalf = math.Max(maxHalf, math.Max(math.Abs(pt[0]), math.Abs(pt[1])))
	}
	maxHalf *= 1.46
	pxPerM := float64(min(sz.X, sz.Y)) * 0.38 / maxHalf
	if p.dragVert >= 0 && p.dragPxPerM > 0 {
		pxPerM = p.dragPxPerM
	}

	toScreen := func(yM, zM float64) f32.Point {
		return f32.Pt(cx+float32(yM*pxPerM), cy-float32(zM*pxPerM))
	}
	toModel := func(pt f32.Point) (float64, float64) {
		return float64(pt.X-cx) / pxPerM, float64(cy-pt.Y) / pxPerM
	}

	open, startDeg, endDeg := fus.EffectiveOpenArc(sec)
	contourPts := loopEditorContourPoints(sec, open, startDeg, endDeg)
	verts := make([]f32.Point, len(contourPts))
	for i, pt := range contourPts {
		verts[i] = toScreen(pt[0], pt[1])
	}

	// Handle pointer events inside the 2D canvas, coalescing drag moves so preview
	// rebuilds execute at most once per frame after the event loop drains.
	area := clip.Rect{Max: sz}.Push(gtx.Ops)
	event.Op(gtx.Ops, &p.canvasTag)
	dragMoved := false
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: &p.canvasTag,
			Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Move,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		yM, zM := toModel(pe.Position)
		p.cursorYM, p.cursorZM, p.cursorValid = yM, zM, true

		switch pe.Kind {
		case pointer.Move:
			hv := nearestLoopVertex(verts, pe.Position, 16)
			p.hoverVert = hv
			if p.ctrl != nil && p.ctrl.HoverCSEVert != hv {
				p.ctrl.HoverCSEVert = hv
				p.ctrl.MarkDirty(app.DirtyCamera)
			}
		case pointer.Press:
			hit := nearestLoopVertex(verts, pe.Position, 18)
			p.dragVert = hit
			p.hoverVert = hit
			if p.ctrl != nil {
				p.ctrl.ActiveCSEVert = hit
				p.ctrl.HoverCSEVert = hit
				p.ctrl.MarkDirty(app.DirtyCamera)
			}
			if p.selectedVerts == nil {
				p.selectedVerts = make(map[int]bool)
			}
			if hit >= 0 {
				partners := captureContourMirrorPartners(contourPts, hit)
				p.dragMirrorXIdx = partners.xIdx
				p.dragMirrorYIdx = partners.yIdx
				p.dragMirrorXYIdx = partners.xyIdx
				p.dragIsCenterY = partners.isCenterY
				p.dragIsCenterZ = partners.isCenterZ
				if pe.Modifiers.Contain(key.ModShift) {
					if p.selectedVerts[hit] {
						delete(p.selectedVerts, hit)
					} else {
						p.selectedVerts[hit] = true
					}
				} else if !p.selectedVerts[hit] {
					clear(p.selectedVerts)
					p.selectedVerts[hit] = true
				}
				p.marqueeActive = false
				p.dragPxPerM = pxPerM
				snap := p.ctrl.Store.Snapshot()
				if fIdx >= 0 && fIdx < len(snap.Geometry.Fuselages) {
					p.dragOrigFus = cloneFuselageSpec(snap.Geometry.Fuselages[fIdx])
					p.dragFusIdx = fIdx
					p.dragStaIdx = sIdx
					p.dragCurSec = cloneFuselageSection(sec)
					p.dragDirty = false
					p.dragHasPreview = false
					if p.pendingSec != nil {
						cp := cloneFuselageSection(*p.pendingSec)
						p.dragOrigPending = &cp
					} else {
						p.dragOrigPending = nil
					}
				}
			} else {
				p.dragMirrorXIdx = -1
				p.dragMirrorYIdx = -1
				p.dragMirrorXYIdx = -1
				p.dragIsCenterY = false
				p.dragIsCenterZ = false
				// Begin marquee drag-box multi-select on empty canvas space.
				if !pe.Modifiers.Contain(key.ModShift) {
					clear(p.selectedVerts)
				}
				p.marqueeActive = true
				p.marqueeStart = pe.Position
				p.marqueeCurrent = pe.Position
			}
		case pointer.Drag:
			if p.dragVert >= 0 {
				altHeld := pe.Modifiers.Contain(key.ModAlt)
				partners := contourMirrorPartners{
					xIdx:      p.dragMirrorXIdx,
					yIdx:      p.dragMirrorYIdx,
					xyIdx:     p.dragMirrorXYIdx,
					isCenterY: p.dragIsCenterY,
					isCenterZ: p.dragIsCenterZ,
				}
				updated := applyFreeformVertexDragWithPartners(sec, open, startDeg, endDeg, p.dragVert, yM, zM, p.xMirror && !altHeld, p.yMirror && !altHeld, &partners)
				sec = updated
				p.dragCurSec = cloneFuselageSection(updated)
				p.dragDirty = true
				dragMoved = true
			} else if p.marqueeActive {
				p.marqueeCurrent = pe.Position
			}
		case pointer.Release:
			if p.marqueeActive {
				minX := min(p.marqueeStart.X, p.marqueeCurrent.X)
				maxX := max(p.marqueeStart.X, p.marqueeCurrent.X)
				minY := min(p.marqueeStart.Y, p.marqueeCurrent.Y)
				maxY := max(p.marqueeStart.Y, p.marqueeCurrent.Y)
				if maxX-minX > 4 || maxY-minY > 4 {
					if p.selectedVerts == nil {
						p.selectedVerts = make(map[int]bool)
					}
					for i, pt := range verts {
						if pt.X >= minX && pt.X <= maxX && pt.Y >= minY && pt.Y <= maxY {
							p.selectedVerts[i] = true
						}
					}
				}
				p.marqueeActive = false
			}
			if p.dragVert >= 0 {
				dragMoved = false
				if p.autoApply {
					p.finishDraggedStation(p.dragDirty)
				} else if p.dragDirty {
					cp := cloneFuselageSection(p.dragCurSec)
					p.pendingSec = &cp
					p.ctrl.MarkDirty(app.DirtyLayout)
				}
			}
			p.dragVert = -1
			p.dragMirrorXIdx = -1
			p.dragMirrorYIdx = -1
			p.dragMirrorXYIdx = -1
			p.dragIsCenterY = false
			p.dragIsCenterZ = false
			p.dragDirty = false
			p.dragPxPerM = 0
			p.dragOrigPending = nil
		case pointer.Cancel:
			p.marqueeActive = false
			if p.dragVert >= 0 {
				dragMoved = false
				if p.autoApply {
					p.finishDraggedStation(false)
				} else {
					p.pendingSec = p.dragOrigPending
					p.ctrl.MarkDirty(app.DirtyLayout)
				}
			}
			p.dragVert = -1
			p.dragMirrorXIdx = -1
			p.dragMirrorYIdx = -1
			p.dragMirrorXYIdx = -1
			p.dragIsCenterY = false
			p.dragIsCenterZ = false
			p.dragDirty = false
			p.dragPxPerM = 0
			p.dragOrigPending = nil
		}
	}
	if dragMoved && p.dragVert >= 0 {
		if p.autoApply {
			p.previewStationSection(p.dragFusIdx, p.dragStaIdx, p.dragCurSec)
		} else {
			cp := cloneFuselageSection(p.dragCurSec)
			p.pendingSec = &cp
			p.ctrl.MarkDirty(app.DirtyLayout)
		}
	}

	// Background & crisp 1px border
	bgCol := color.NRGBA{R: 0x1E, G: 0x20, B: 0x25, A: 0xFF}
	gridCol := color.NRGBA{R: 0x2D, G: 0x31, B: 0x39, A: 0xFF}
	axisGreen := color.NRGBA{R: 0x2E, G: 0xA0, B: 0x43, A: 0xFF}
	axisRed := color.NRGBA{R: 0xD9, G: 0x3B, B: 0x3B, A: 0xFF}
	contourCol := color.NRGBA{R: 0xEB, G: 0xF0, B: 0xF6, A: 0xFF}
	if !th.Dark {
		bgCol = th.Pal.BgCanvas
		gridCol = th.Pal.BorderSubtle
		contourCol = th.Pal.TextPrimary
	}

	rect := image.Rect(0, 0, sz.X, sz.Y)
	paint.FillShape(gtx.Ops, bgCol, clip.Rect(rect).Op())

	// Engineering gridlines
	gridStepPx := float32(math.Max(18, pxPerM*0.25))
	var grid clip.Path
	grid.Begin(gtx.Ops)
	for x := cx; x < float32(sz.X); x += gridStepPx {
		grid.MoveTo(f32.Pt(x, 0))
		grid.LineTo(f32.Pt(x, float32(sz.Y)))
	}
	for x := cx - gridStepPx; x > 0; x -= gridStepPx {
		grid.MoveTo(f32.Pt(x, 0))
		grid.LineTo(f32.Pt(x, float32(sz.Y)))
	}
	for y := cy; y < float32(sz.Y); y += gridStepPx {
		grid.MoveTo(f32.Pt(0, y))
		grid.LineTo(f32.Pt(float32(sz.X), y))
	}
	for y := cy - gridStepPx; y > 0; y -= gridStepPx {
		grid.MoveTo(f32.Pt(0, y))
		grid.LineTo(f32.Pt(float32(sz.X), y))
	}
	paint.FillShape(gtx.Ops, gridCol, clip.Stroke{Path: grid.End(), Width: 1}.Op())

	// Green vertical centerline (Y=0) & Red horizontal centerline (Z=0)
	var vAxis clip.Path
	vAxis.Begin(gtx.Ops)
	vAxis.MoveTo(f32.Pt(cx, 0))
	vAxis.LineTo(f32.Pt(cx, float32(sz.Y)))
	paint.FillShape(gtx.Ops, axisGreen, clip.Stroke{Path: vAxis.End(), Width: 1.25}.Op())

	var hAxis clip.Path
	hAxis.Begin(gtx.Ops)
	hAxis.MoveTo(f32.Pt(0, cy))
	hAxis.LineTo(f32.Pt(float32(sz.X), cy))
	paint.FillShape(gtx.Ops, axisRed, clip.Stroke{Path: hAxis.End(), Width: 1.25}.Op())

	// Subtle 2D canvas orientation axis tags: TOP (+Z), BTM (-Z), L (-Y), R (+Y)
	axisLabelCol := th.Pal.TextMuted
	drawCanvasAxisTag := func(txt string, px, py int) {
		m := op.Record(gtx.Ops)
		agtx := gtx
		agtx.Constraints.Min = image.Point{}
		agtx.Constraints.Max = image.Pt(sz.X-8, gtx.Dp(unit.Dp(18)))
		d := layout.Inset{Left: unit.Dp(3), Right: unit.Dp(3)}.Layout(agtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, txt)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = axisLabelCol
			lbl.MaxLines = 1
			return lbl.Layout(gtx)
		})
		c := m.Stop()
		lx := clampInt(px, 4, max(4, sz.X-d.Size.X-4))
		ly := clampInt(py, 4, max(4, sz.Y-d.Size.Y-4))
		st := op.Offset(image.Pt(lx, ly)).Push(gtx.Ops)
		paint.FillShape(gtx.Ops, bgCol, clip.UniformRRect(image.Rect(0, 0, d.Size.X, d.Size.Y), gtx.Dp(unit.Dp(2))).Op(gtx.Ops))
		c.Add(gtx.Ops)
		st.Pop()
	}
	drawCanvasAxisTag("TOP (+Z)", int(cx)+6, 4)
	drawCanvasAxisTag("BTM (-Z)", int(cx)+6, sz.Y-gtx.Dp(unit.Dp(22)))
	drawCanvasAxisTag("L (-Y)", 6, int(cy)-gtx.Dp(unit.Dp(18)))
	drawCanvasAxisTag("R (+Y)", sz.X-gtx.Dp(unit.Dp(52)), int(cy)-gtx.Dp(unit.Dp(18)))

	// Concentric origin reticle
	for _, rad := range []int{6, 12} {
		rBox := image.Rect(int(cx)-rad, int(cy)-rad, int(cx)+rad, int(cy)+rad)
		rr := clip.UniformRRect(rBox, rad)
		paint.FillShape(gtx.Ops, th.Pal.TextMuted, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	}

	// Recompute contour points if drag mutated sec
	open, startDeg, endDeg = fus.EffectiveOpenArc(sec)
	contourPts = loopEditorContourPoints(sec, open, startDeg, endDeg)
	verts = make([]f32.Point, len(contourPts))
	for i, pt := range contourPts {
		verts[i] = toScreen(pt[0], pt[1])
	}

	// Cross-section contour polyline (open arc when OpenLoop is enabled)
	var ring clip.Path
	ring.Begin(gtx.Ops)
	if len(sec.ContourYZ) >= 3 {
		for i, pt := range verts {
			if i == 0 {
				ring.MoveTo(pt)
			} else {
				ring.LineTo(pt)
			}
		}
		if !open {
			ring.Close()
		}
	} else {
		const smoothN = 64
		startRad := startDeg * math.Pi / 180.0
		endRad := endDeg * math.Pi / 180.0
		for i := 0; i <= smoothN; i++ {
			var thAng float64
			if open {
				thAng = startRad + (endRad-startRad)*float64(i)/smoothN
			} else {
				thAng = 2.0 * math.Pi * float64(i) / smoothN
			}
			y, z := scene.EvaluateFuselageSectionPoint(sec, thAng)
			pt := toScreen(y, z)
			if i == 0 {
				ring.MoveTo(pt)
			} else {
				ring.LineTo(pt)
			}
		}
		if !open {
			ring.Close()
		}
	}
	paint.FillShape(gtx.Ops, contourCol, clip.Stroke{Path: ring.End(), Width: 1.8}.Op())

	// Draw numbered draggable vertices
	magenta := th.Pal.AccentPrimary
	amber := color.NRGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF}
	labelStride := 1
	if len(verts) > 20 {
		labelStride = 2
	}
	for i, pt := range verts {
		r := 3
		dotCol := contourCol
		if open && (i == 0 || i == len(verts)-1) {
			r = 4
			dotCol = amber
		}
		if i == p.dragVert {
			r = 5
			dotCol = magenta
		} else if p.selectedVerts[i] || (p.ctrl != nil && p.ctrl.ActiveCSEVert == i) {
			r = 5
			dotCol = magenta
		} else if i == p.hoverVert {
			r = 4
			dotCol = magenta
		}
		dot := image.Rect(int(pt.X)-r, int(pt.Y)-r, int(pt.X)+r, int(pt.Y)+r)
		paint.FillShape(gtx.Ops, dotCol, clip.UniformRRect(dot, r).Op(gtx.Ops))

		if i%labelStride != 0 && i != p.dragVert && i != p.hoverVert && !(open && i == len(verts)-1) {
			continue
		}

		// Draw crisp vertex index radially outward with bgCol backing so axes never strike through digits
		dx := pt.X - cx
		dy := pt.Y - cy
		dist := float32(math.Hypot(float64(dx), float64(dy)))
		if dist < 1 {
			dist = 1
		}
		radOff := float32(gtx.Dp(unit.Dp(18)))
		numMacro := op.Record(gtx.Ops)
		lgtx := gtx
		lgtx.Constraints.Min = image.Point{}
		lgtx.Constraints.Max = image.Pt(gtx.Dp(unit.Dp(26)), gtx.Dp(unit.Dp(18)))
		numDims := layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2), Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
			numLbl := material.Body2(th.Mat, fmt.Sprintf("%d", i))
			numLbl.TextSize = unit.Sp(12)
			numLbl.Color = th.Pal.TextSecondary
			if i == p.dragVert || i == p.hoverVert {
				numLbl.Color = magenta
				numLbl.Font.Weight = font.Bold
			}
			return numLbl.Layout(gtx)
		})
		numCall := numMacro.Stop()
		lx := int(pt.X+dx/dist*radOff) - numDims.Size.X/2
		ly := int(pt.Y+dy/dist*radOff) - numDims.Size.Y/2
		lx = clampInt(lx, 4, max(4, sz.X-numDims.Size.X-4))
		ly = clampInt(ly, 4, max(4, sz.Y-numDims.Size.Y-gtx.Dp(unit.Dp(26))))
		off := op.Offset(image.Pt(lx, ly)).Push(gtx.Ops)
		paint.FillShape(gtx.Ops, bgCol, clip.UniformRRect(image.Rect(0, 0, numDims.Size.X, numDims.Size.Y), gtx.Dp(unit.Dp(2))).Op(gtx.Ops))
		numCall.Add(gtx.Ops)
		off.Pop()
	}

	// Bottom-left coordinate readout with subtle backing pill so the Y-axis never strikes through it
	coordTxt := fmt.Sprintf("W: %.2fm  H: %.2fm  X: %.2fm", sec.Width, sec.Height, sec.StationX)
	if p.cursorValid {
		coordTxt = fmt.Sprintf("Y: %+.2f  Z: %+.2f", p.cursorYM, p.cursorZM)
	}
	cMacro := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	cgtx.Constraints.Max = image.Pt(sz.X-16, gtx.Dp(unit.Dp(22)))
	cDims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
		cLbl := material.Body2(th.Mat, coordTxt)
		cLbl.TextSize = unit.Sp(12)
		cLbl.Color = th.Pal.TextSecondary
		return cLbl.Layout(gtx)
	})
	cCall := cMacro.Stop()
	off := op.Offset(image.Pt(6, sz.Y-cDims.Size.Y-4)).Push(gtx.Ops)
	cRect := image.Rect(0, 0, cDims.Size.X, cDims.Size.Y)
	paint.FillShape(gtx.Ops, bgCol, clip.UniformRRect(cRect, gtx.Dp(unit.Dp(2))).Op(gtx.Ops))
	cCall.Add(gtx.Ops)
	off.Pop()

	// Draw marquee drag-box selection rectangle if active
	if p.marqueeActive {
		x0 := int(min(p.marqueeStart.X, p.marqueeCurrent.X))
		y0 := int(min(p.marqueeStart.Y, p.marqueeCurrent.Y))
		x1 := int(max(p.marqueeStart.X, p.marqueeCurrent.X))
		y1 := int(max(p.marqueeStart.Y, p.marqueeCurrent.Y))
		if x1 > x0+2 && y1 > y0+2 {
			mRect := image.Rect(x0, y0, x1, y1)
			fill := th.Pal.AccentPrimary
			fill.A = 0x28
			paint.FillShape(gtx.Ops, fill, clip.Rect(mRect).Op())
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: clip.Rect(mRect).Path(), Width: 1.2}.Op())
		}
	}

	// Outer 1px border
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
	area.Pop()

	return layout.Dimensions{Size: sz}
}

func (p *LoopEditorPanel) layoutStepperAndMirrorRow(gtx layout.Context, th *theme.Theme, sIdx, nSta int) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.CompactActionButton(gtx, th, &p.btnPrevSta, "<", false, color.NRGBA{}, func() {
					if p.ctrl.ActiveStation > 0 {
						p.ctrl.ActiveStation--
						p.pendingSec = nil
						p.ctrl.RebuildScene()
					}
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				boxW := gtx.Dp(unit.Dp(86))
				boxH := gtx.Dp(unit.Dp(30))
				return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					rect := image.Rect(0, 0, boxW, boxH)
					paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(rect).Op())
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
					cgtx := gtx
					cgtx.Constraints = layout.Exact(rect.Max)
					layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, fmt.Sprintf("%d/%d · %s", sIdx+1, nSta, stationEndLabel(sIdx, nSta)))
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.Bold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					})
					return layout.Dimensions{Size: rect.Max}
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.CompactActionButton(gtx, th, &p.btnNextSta, ">", false, color.NRGBA{}, func() {
					if p.ctrl.ActiveStation+1 < nSta {
						p.ctrl.ActiveStation++
						p.pendingSec = nil
						p.ctrl.RebuildScene()
					}
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return compactCheckbox(gtx, th, &p.btnXMirror, "X MIRROR", p.xMirror, func() {
						p.xMirror = !p.xMirror
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return compactCheckbox(gtx, th, &p.btnYMirror, "Y MIRROR", p.yMirror, func() {
					p.yMirror = !p.yMirror
				})
			}),
		)
	})
}

func (p *LoopEditorPanel) layoutTopologyActions(gtx layout.Context, th *theme.Theme, fIdx, sIdx int) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(2), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return components.CompactActionButton(gtx, th, &p.btnDelSeg, "Delete Segment", false, color.NRGBA{}, func() {
									p.pendingSec = nil
									deleteFuselageStation(p.ctrl, fIdx, sIdx)
								})
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return components.CompactActionButton(gtx, th, &p.btnSplit, "Split Fuselage", false, color.NRGBA{}, func() {
									p.pendingSec = nil
									splitFuselageAtStation(p.ctrl, fIdx, sIdx)
								})
							})
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, &p.btnExtrude, "Extrude Fuselage", false, color.NRGBA{}, func() {
								p.pendingSec = nil
								extrudeFuselageStation(p.ctrl, fIdx, sIdx)
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, &p.btnAddLoop, "Add Loop", false, color.NRGBA{}, func() {
								p.pendingSec = nil
								addFuselageStation(p.ctrl, fIdx, sIdx)
							})
						})
					}),
				)
			}),
		)
	})
}

func (p *LoopEditorPanel) sortedSelectedVerts(n int) []int {
	if len(p.selectedVerts) == 0 {
		return nil
	}
	out := make([]int, 0, len(p.selectedVerts))
	for idx := range p.selectedVerts {
		if idx >= 0 && idx < n {
			out = append(out, idx)
		}
	}
	sort.Ints(out)
	return out
}

func (p *LoopEditorPanel) ensureContour(s *model.FuselageSection, fus model.FuselageSpec) {
	if len(s.ContourYZ) >= 3 {
		return
	}
	open, startDeg, endDeg := fus.EffectiveOpenArc(*s)
	s.ContourYZ = loopEditorContourPoints(*s, open, startDeg, endDeg)
}

func (p *LoopEditorPanel) layoutVertexAndMaterialTools(
	gtx layout.Context,
	th *theme.Theme,
	fus model.FuselageSpec,
	fIdx, sIdx int,
	sec model.FuselageSection,
) layout.Dimensions {
	open, startDeg, endDeg := fus.EffectiveOpenArc(sec)
	pts := loopEditorContourPoints(sec, open, startDeg, endDeg)
	sel := p.sortedSelectedVerts(len(pts))

	// Check keyboard 'M' shortcut for Merge when 2+ vertices are selected.
	if len(sel) >= 2 {
		for {
			ev, ok := gtx.Event(key.Filter{Name: "M"})
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok && ke.State == key.Press && ke.Modifiers == 0 {
				p.mergeSelectedVertices(fus, fIdx, sIdx, sel)
			}
		}
	}

	matIdx := 0
	switch sec.PanelMaterial {
	case "glass":
		matIdx = 1
	case "hole":
		matIdx = 2
	}

	blendFactor := float64(p.slBlend.Value)
	if blendFactor <= 0 {
		blendFactor = 0.5
		p.slBlend.Value = 0.5
	}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Vertex Tools & Panel Material", true, nil)
		}),
		// Straighten | Merge (M) | Clear Sel
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, &p.btnStraighten, "Straighten", len(sel) >= 3, color.NRGBA{}, func() {
								if len(sel) < 3 {
									return
								}
								p.mutateStation(fIdx, sIdx, "Straighten Vertices", func(s *model.FuselageSection) {
									p.ensureContour(s, fus)
									if len(s.ContourYZ) < 3 {
										return
									}
									first := s.ContourYZ[sel[0]]
									last := s.ContourYZ[sel[len(sel)-1]]
									denom := float64(len(sel) - 1)
									for i, idx := range sel {
										t := float64(i) / denom
										s.ContourYZ[idx][0] = first[0] + t*(last[0]-first[0])
										s.ContourYZ[idx][1] = first[1] + t*(last[1]-first[1])
									}
								})
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, &p.btnMergeVerts, "Merge (M)", len(sel) >= 2, color.NRGBA{}, func() {
								p.mergeSelectedVertices(fus, fIdx, sIdx, sel)
							})
						})
					}),
					layout.Flexed(0.7, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, &p.btnClearSel, "Clear", false, color.NRGBA{}, func() {
								clear(p.selectedVerts)
							})
						})
					}),
				)
			})
		}),
	}

	// Exact selected vertex coordinate readout + ±0.02m precision nudge
	if len(sel) >= 1 {
		vIdx := sel[0]
		pt := pts[vIdx]
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, fmt.Sprintf("V%d (%d sel)  X:%+.2f  Y:%+.2f", vIdx, len(sel), pt[0], pt[1]))
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Typeface = font.Typeface("monospace")
						lbl.Color = th.Pal.TextPrimary
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, &p.btnNudgeYM, "-X", false, color.NRGBA{}, func() {
							p.nudgeSelectedVertices(fus, fIdx, sIdx, sel, -0.02, 0)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, &p.btnNudgeYP, "+X", false, color.NRGBA{}, func() {
							p.nudgeSelectedVertices(fus, fIdx, sIdx, sel, +0.02, 0)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, &p.btnNudgeZM, "-Y", false, color.NRGBA{}, func() {
							p.nudgeSelectedVertices(fus, fIdx, sIdx, sel, 0, -0.02)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, &p.btnNudgeZP, "+Y", false, color.NRGBA{}, func() {
							p.nudgeSelectedVertices(fus, fIdx, sIdx, sel, 0, +0.02)
						})
					}),
				)
			})
		}))
	}

	// Blend toward Circle | Square | Chine | Super | Clip
	children = append(children,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControlFull(gtx, th, []string{"Circle", "Square", "Chine", "Super", "Clip"}, p.blendTargetIdx, p.blendClicks[:], func(idx int) {
					p.blendTargetIdx = idx
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						d, _ := components.FlyoutSliderRow(gtx, th, "Blend", fmt.Sprintf("%.0f%%", blendFactor*100), &p.slBlend)
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.CompactActionButton(gtx, th, &p.btnApplyBlend, "Blend", false, color.NRGBA{}, func() {
								p.applyBlendToStation(fus, fIdx, sIdx, float64(p.slBlend.Value))
							})
						})
					}),
				)
			})
		}),
		// Panel Material selector: Default | Glass | Hole
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "Panel")
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControlFull(gtx, th, []string{"Default", "Glass", "Hole"}, matIdx, p.matClicks[:], func(idx int) {
							mats := []string{"default", "glass", "hole"}
							chosen := mats[idx]
							p.mutateStation(fIdx, sIdx, "Panel Material", func(s *model.FuselageSection) {
								s.PanelMaterial = chosen
							})
						})
					}),
				)
			})
		}),
	)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
