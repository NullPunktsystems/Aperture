package panels

import (
	"fmt"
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
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
	"strings"
)

func (p *ViewportPanel) layoutFloatingHUD(gtx layout.Context, th *theme.Theme, physW, physH int) int {
	c := p.ctrl

	// 1. Top-Center station indicator when 2D Cross-Section Loop Editor is active
	if c.ShowLoopEditor {
		cur := c.Store.Snapshot()
		if fIdx := c.ActiveFuselageIndex(cur); fIdx >= 0 && len(cur.Geometry.Fuselages[fIdx].Sections) > 0 {
			f := cur.Geometry.Fuselages[fIdx]
			sIdx := clampInt(c.ActiveStation, 0, len(f.Sections)-1)
			sec := f.Sections[sIdx]
			msg := fmt.Sprintf("Editing station: %d / %d (X=%.2fm · %s) · ↑/↓ step", sIdx+1, len(f.Sections), sec.StationX, stationEndLabel(sIdx, len(f.Sections)))
			macro := op.Record(gtx.Ops)
			tgtx := gtx
			tgtx.Constraints.Min = image.Point{}
			tgtx.Constraints.Max = image.Pt(physW-32, gtx.Dp(unit.Dp(32)))
			dims := layoutIndustrialHUDPlate(tgtx, th, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, msg)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				})
			})
			call := macro.Stop()
			off := op.Offset(image.Pt((physW-dims.Size.X)/2, gtx.Dp(unit.Dp(10)))).Push(gtx.Ops)
			call.Add(gtx.Ops)
			off.Pop()
		}
	}

	// 2. Flush Edge-to-Edge Docked 24dp Industrial CAD Tool Strip anchored at viewport bottom edge:
	// Left Tool Rail owns Select/Move/Scale/Rotate/Measure/Section; this single 24dp strip holds
	// mesh/add actions on the left and view shading toggles on the right (zero duplicate tools).
	stripH := gtx.Dp(unit.Dp(24))
	isNarrow := physW < gtx.Dp(unit.Dp(760))
	lblAddPart, lblAddHW := "+ Part", "+ Hardware"
	if isNarrow {
		lblAddPart, lblAddHW = "+Part", "+HW"
	}

	leftMacro := op.Record(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints.Min = image.Point{}
	lgtx.Constraints.Max = image.Pt(max(120, physW-8), stripH)
	leftDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(lgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudAddPart, lblAddPart, p.addMenuOpen, stripH, func() {
				p.SetAddMenuOpen(!p.addMenuOpen)
				c.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudAddHardware, lblAddHW, p.hwMenuOpen, stripH, func() {
				p.SetHardwareMenuOpen(!p.hwMenuOpen)
				c.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudMirror, "Mirror", p.mirrorMenuOpen, stripH, func() {
				p.SetMirrorMenuOpen(!p.mirrorMenuOpen)
				c.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolSep(gtx, th, stripH)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudUndo, "Undo", false, stripH, func() {
				if err := c.Undo(); err == nil {
					c.LogConsole("EDIT", "Undo applied")
				}
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudRedo, "Redo", false, stripH, func() {
				if err := c.Redo(); err == nil {
					c.LogConsole("EDIT", "Redo applied")
				}
			})
		}),
	)
	leftCall := leftMacro.Stop()

	rightMacro := op.Record(gtx.Ops)
	rgtx := gtx
	rgtx.Constraints.Min = image.Point{}
	rgtx.Constraints.Max = image.Pt(max(120, physW-8), stripH)
	isEdges := c.Shading == swrast.ShadingMatte && c.ViewportShading == gpuvk.ShadingCADWithEdges
	isShaded := c.Shading == swrast.ShadingMatte && c.ViewportShading == gpuvk.ShadingCAD
	isWire := c.Shading == swrast.ShadingWireframeHLR || (c.Shading == swrast.ShadingMatte && c.ViewportShading == gpuvk.ShadingWireframe)
	isXRay := c.Shading == swrast.ShadingXRay
	rightChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedShadingSegmented(gtx, th, stripH,
				[3]*widget.Clickable{&p.hudEdges, &p.hudShaded, &p.hudWire},
				[3]string{"EDGES", "SHADED", "WIRE"},
				[3]bool{isEdges, isShaded, isWire},
				func(idx int) {
					c.ShowRCSOverlay = false
					switch idx {
					case 0:
						c.ViewportShading = gpuvk.ShadingCADWithEdges
						c.Shading = swrast.ShadingMatte
					case 1:
						c.ViewportShading = gpuvk.ShadingCAD
						c.Shading = swrast.ShadingMatte
					case 2:
						c.ViewportShading = gpuvk.ShadingWireframe
						c.Shading = swrast.ShadingWireframeHLR
					}
					c.RebuildScene()
				},
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolSep(gtx, th, stripH)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudXRay, "X-Ray", isXRay, stripH, func() {
				c.ShowRCSOverlay = false
				if isXRay {
					c.Shading = swrast.ShadingMatte
				} else {
					c.Shading = swrast.ShadingXRay
				}
				c.RebuildScene()
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudFit, "Fit", false, stripH, func() {
				if c.IsFocusActive() {
					c.UnfocusPart()
					return
				}
				if sc := c.Scene(); sc != nil && sc.Primary != nil {
					c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
					c.MarkDirty(app.DirtyCamera)
				}
			})
		}),
	}
	rightDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx, rightChildren...)
	rightCall := rightMacro.Stop()

	padX := gtx.Dp(unit.Dp(4))
	singleRow := leftDims.Size.X+rightDims.Size.X+2*padX+gtx.Dp(unit.Dp(8)) <= physW
	var centerX, centerY int
	if singleRow {
		barY := max(0, physH-stripH)
		paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Min: image.Pt(0, barY), Max: image.Pt(physW, physH)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barY), Max: image.Pt(physW, barY+1)}.Op())

		lOff := op.Offset(image.Pt(padX, barY)).Push(gtx.Ops)
		leftCall.Add(gtx.Ops)
		lOff.Pop()

		rOff := op.Offset(image.Pt(max(padX, physW-rightDims.Size.X-padX), barY)).Push(gtx.Ops)
		rightCall.Add(gtx.Ops)
		rOff.Pop()

		centerX = padX
		centerY = barY
	} else {
		row1Y := max(0, physH-2*stripH)
		row2Y := max(0, physH-stripH)
		paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Min: image.Pt(0, row1Y), Max: image.Pt(physW, physH)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, row1Y), Max: image.Pt(physW, row1Y+1)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, row2Y), Max: image.Pt(physW, row2Y+1)}.Op())

		rOff := op.Offset(image.Pt(padX, row1Y)).Push(gtx.Ops)
		rightCall.Add(gtx.Ops)
		rOff.Pop()

		lOff := op.Offset(image.Pt(padX, row2Y)).Push(gtx.Ops)
		leftCall.Add(gtx.Ops)
		lOff.Pop()

		centerX = padX
		centerY = row1Y
	}

	// 3b. Upward-opening CAD Mirror Tool Popover above docked bottom strip
	if p.mirrorMenuOpen {
		items := []components.MenuItem{
			{Label: "MIRROR SELECTED", IsHeader: true},
			{
				Label:    "Mirror Y (Left <-> Right)",
				Shortcut: "M",
				Click:    &p.mirrorClicks[0],
				OnClick: func() {
					c.MirrorSelected("Y")
					p.SetMirrorMenuOpen(false)
				},
			},
			{
				Label: "Mirror X (Fore <-> Aft)",
				Click: &p.mirrorClicks[1],
				OnClick: func() {
					c.MirrorSelected("X")
					p.SetMirrorMenuOpen(false)
				},
			},
			{
				Label: "Mirror Z (Top <-> Bottom)",
				Click: &p.mirrorClicks[2],
				OnClick: func() {
					c.MirrorSelected("Z")
					p.SetMirrorMenuOpen(false)
				},
			},
			{Divider: true},
			{
				Label: "Toggle Live Symmetry",
				Click: &p.mirrorClicks[3],
				OnClick: func() {
					c.ToggleMirrorSelected()
					p.SetMirrorMenuOpen(false)
				},
			},
		}
		popW := gtx.Dp(unit.Dp(230))
		estH := gtx.Dp(unit.Dp(172))
		popX := clampInt(centerX+gtx.Dp(unit.Dp(120)), 8, max(8, physW-popW-8))
		popY := max(8, centerY-estH-gtx.Dp(unit.Dp(6)))
		mOff := op.Offset(image.Pt(popX, popY)).Push(gtx.Ops)
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		mgtx.Constraints.Max = image.Pt(popW, max(120, centerY-8))
		components.MenuDropdown(mgtx, th, popW, items)
		mOff.Pop()
	}

	// 4. Upward-opening "+ Add Part" Airframe Geometry Popover above Bottom-Center pill
	if p.addMenuOpen {
		fitIfFirst := func(wasEmpty bool) {
			if !wasEmpty {
				return
			}
			if sc := c.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
				c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				c.MarkDirty(app.DirtyCamera)
			}
		}
		isEmptyModel := func() bool {
			snap := c.Store.Snapshot()
			return snap == nil || (len(snap.Geometry.Fuselages) == 0 && len(snap.Geometry.Wings) == 0)
		}
		items := []components.MenuItem{
			{Label: "AIRFRAME PRIMITIVES", IsHeader: true},
			{
				Label:    "Fuselage Ring (32v Open)",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[0],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddFuselageRingPrimitive(32, true)
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Fuselage Ring (16v)",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[1],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddFuselageRingPrimitive(16, true)
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Fuselage Ring (64v)",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[2],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddFuselageRingPrimitive(64, true)
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Closed Cylinder",
				Shortcut: "CSE · FUEL",
				Click:    &p.addPartClicks[3],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddFuselageRingPrimitive(32, false)
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Nose Cone",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[4],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddNoseConePrimitive()
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Cockpit Canopy",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[5],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddCanopyPrimitive()
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Wing Panel",
				Shortcut: "FUEL · PAINT",
				Click:    &p.addPartClicks[6],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddWingPrimitive("main_wing", "Wing Panel", 4.2, 2.4, 1.0, 0.35, 0.05, c.MirrorMode, math3d.Vec3{})
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Horizontal Tail",
				Shortcut: "PAINT",
				Click:    &p.addPartClicks[7],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddWingPrimitive("hstab", "Horizontal Tail", 2.2, 1.4, 0.6, 0.35, 0.0, true, math3d.Vec3{})
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Vertical Fin",
				Shortcut: "PAINT",
				Click:    &p.addPartClicks[8],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddWingPrimitive("vstab", "Vertical Fin", 2.2, 1.8, 0.65, 0.52, math.Pi/2, false, math3d.Vec3{})
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Intake Duct",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[9],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddIntakeDuctPrimitive()
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Drop Tank",
				Shortcut: "FUEL · PAINT",
				Click:    &p.addPartClicks[10],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddDropTankPrimitive()
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
		}
		popMacro := op.Record(gtx.Ops)
		pgtx := gtx
		pgtx.Constraints.Min = image.Point{}
		pgtx.Constraints.Max = image.Pt(physW, physH)
		popDims := components.MenuDropdown(pgtx, th, 268, items)
		popCall := popMacro.Stop()
		popX := clampInt(centerX+gtx.Dp(unit.Dp(180)), 8, max(8, physW-popDims.Size.X-8))
		popY := max(8, centerY-popDims.Size.Y-gtx.Dp(unit.Dp(6)))
		pOff := op.Offset(image.Pt(popX, popY)).Push(gtx.Ops)
		popCall.Add(gtx.Ops)
		pOff.Pop()
	}

	// 5. Upward-opening "+ Hardware" Dedicated 97-Item OEM/ATA Hardware & Systems Picker
	if p.hwMenuOpen {
		p.layoutHardwarePickerPopover(gtx, th, physW, physH, centerX, centerY)
	}
	return centerY
}

// dockedShadingSegmented renders a flush 0dp-radius industrial CAD 3-way segmented
// toggle (SHADED | EDGES | WIRE) at full stripH (28dp) with 1px internal hairlines.
func dockedShadingSegmented(
	gtx layout.Context,
	th *theme.Theme,
	stripH int,
	clicks [3]*widget.Clickable,
	labels [3]string,
	active [3]bool,
	onSelect func(idx int),
) layout.Dimensions {
	segH := stripH

	activeFill := th.Pal.BgSelection
	activeAccent := th.Pal.AccentPrimary
	activeText := th.Pal.TextPrimary

	macro := op.Record(gtx.Ops)
	rowDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSegCell(gtx, th, clicks[0], labels[0], active[0], segH, activeFill, activeAccent, activeText, func() { onSelect(0) })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, segH)}.Op())
			return layout.Dimensions{Size: image.Pt(1, segH)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSegCell(gtx, th, clicks[1], labels[1], active[1], segH, activeFill, activeAccent, activeText, func() { onSelect(1) })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, segH)}.Op())
			return layout.Dimensions{Size: image.Pt(1, segH)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSegCell(gtx, th, clicks[2], labels[2], active[2], segH, activeFill, activeAccent, activeText, func() { onSelect(2) })
		}),
	)
	rowCall := macro.Stop()

	w := rowDims.Size.X
	rowCall.Add(gtx.Ops)
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{
		Path:  clip.UniformRRect(image.Rect(0, 0, w, segH), 0).Path(gtx.Ops),
		Width: 1,
	}.Op())
	return layout.Dimensions{Size: image.Pt(w, stripH)}
}

// opticalCenterY computes the vertical offset that centers text by its cap-height/ascent
// rather than full line-box height (which includes descender space and looks top-heavy).
func opticalCenterY(containerH int, dims layout.Dimensions) int {
	ascent := dims.Size.Y - dims.Baseline
	if ascent <= 0 || ascent > dims.Size.Y {
		ascent = dims.Size.Y
	}
	return max(0, (containerH-ascent)/2)
}

func layoutSegCell(
	gtx layout.Context,
	th *theme.Theme,
	clk *widget.Clickable,
	label string,
	isActive bool,
	segH int,
	activeFill, activeAccent, activeText color.NRGBA,
	onClick func(),
) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		lbl := material.Body2(th.Mat, label)
		lbl.TextSize = unit.Sp(12)
		lbl.MaxLines = 1
		if isActive {
			lbl.Color = activeText
			lbl.Font.Weight = font.SemiBold
		} else {
			lbl.Color = th.Pal.TextSecondary
			lbl.Font.Weight = font.Medium
		}
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		textDims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(mgtx, lbl.Layout)
		textCall := macro.Stop()

		w := textDims.Size.X
		rect := image.Rect(0, 0, w, segH)
		if isActive {
			paint.FillShape(gtx.Ops, activeFill, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, activeAccent, clip.Rect{Min: image.Pt(0, segH-2), Max: image.Pt(w, segH)}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}
		yOff := opticalCenterY(segH, textDims)
		off := op.Offset(image.Pt(0, yOff)).Push(gtx.Ops)
		textCall.Add(gtx.Ops)
		off.Pop()
		return layout.Dimensions{Size: image.Pt(w, segH)}
	})
}

// dockedToolButton renders a flat 0dp-radius machined industrial CAD toolbar button
// inside the flush 28dp bottom viewport tool strip.
func dockedToolButton(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, stripH int, onClick func()) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		lbl := material.Body2(th.Mat, label)
		lbl.TextSize = unit.Sp(12)
		lbl.MaxLines = 1
		if active {
			lbl.Color = th.Pal.TextPrimary
			lbl.Font.Weight = font.SemiBold
		} else {
			lbl.Color = th.Pal.TextSecondary
			lbl.Font.Weight = font.Medium
		}
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		textDims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(mgtx, lbl.Layout)
		textCall := macro.Stop()

		w := textDims.Size.X
		h := stripH
		rect := image.Rect(0, 0, w, h)
		if active {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, h-2), Max: image.Pt(w, h)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.UniformRRect(rect, 0).Path(gtx.Ops), Width: 1}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}
		yOff := opticalCenterY(h, textDims)
		off := op.Offset(image.Pt(0, yOff)).Push(gtx.Ops)
		textCall.Add(gtx.Ops)
		off.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

// dockedToolSep draws a crisp 1px vertical separator inside the flush 28dp tool strip.
func dockedToolSep(gtx layout.Context, th *theme.Theme, stripH int) layout.Dimensions {
	pad := gtx.Dp(unit.Dp(4))
	w := 1 + 2*pad
	y0 := gtx.Dp(unit.Dp(5))
	y1 := max(y0+2, stripH-y0)
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(pad, y0), Max: image.Pt(pad+1, y1)}.Op())
	return layout.Dimensions{Size: image.Pt(w, stripH)}
}

// layoutIndustrialHUDPlate renders a crisp 1dp-radius machined industrial CAD bar
// with a flat dark graphite surface and 1px steel border (zero rounded SaaS pills).
func layoutIndustrialHUDPlate(gtx layout.Context, th *theme.Theme, content layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, content)
	call := macro.Stop()

	bg := th.Pal.BgHeader
	bg.A = 0xF2
	border := th.Pal.BorderStrong
	rad := gtx.Dp(unit.Dp(1))
	rr := clip.UniformRRect(image.Rectangle{Max: dims.Size}, rad)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return dims
}

func (p *ViewportPanel) layoutFocusPill(gtx layout.Context, th *theme.Theme, physW, physH int) {
	c := p.ctrl
	snap := c.FocusSnapshot()
	if !snap.Active || snap.Exiting {
		return
	}
	partName := strings.TrimSpace(snap.Label)
	if partName == "" {
		partName = "Selected Part"
	}
	msg := "FOCUSED: " + partName
	accent := th.Pal.AccentPrimary

	macro := op.Record(gtx.Ops)
	pgtx := gtx
	pgtx.Constraints.Min = image.Point{}
	pgtx.Constraints.Max = image.Pt(max(160, physW-32), gtx.Dp(unit.Dp(40)))
	dims := layoutIndustrialHUDPlate(pgtx, th, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := max(2, gtx.Dp(unit.Dp(2)))
					h := gtx.Dp(unit.Dp(14))
					paint.FillShape(gtx.Ops, accent, clip.Rect{Max: image.Pt(w, h)}.Op())
					return layout.Dimensions{Size: image.Pt(w, h)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(7), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, msg)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.focusUnfocus, "Unfocus (Esc)", false, func() {
						c.UnfocusPart()
					})
				}),
			)
		})
	})
	call := macro.Stop()

	topY := gtx.Dp(unit.Dp(12))
	if c.ShowLoopEditor {
		topY = gtx.Dp(unit.Dp(54))
	}
	pillX := max(8, (physW-dims.Size.X)/2)
	pillY := min(topY, max(8, physH-dims.Size.Y-8))
	off := op.Offset(image.Pt(pillX, pillY)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
}
