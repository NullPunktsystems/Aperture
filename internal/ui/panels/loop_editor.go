package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/dock"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/render/scene"
)

const loopEditorVertexCount = 16

// LoopEditorPanel implements Aperture's Flyout-inspired interactive 2D
// Cross-Section Loop Editor docked on the left of the 3D viewport.
// Editing any vertex or slider updates the fuselage station live and keeps
// the glowing magenta 3D station ring synchronized in the viewport.
type LoopEditorPanel struct {
	ctrl *app.Controller
	list widget.List

	// Top action controls
	btnClose   widget.Clickable
	btnCopy    widget.Clickable
	btnPaste   widget.Clickable
	btnApply   widget.Clickable
	btnAuto    widget.Clickable
	autoApply  bool
	copiedSec  model.FuselageSection
	hasCopied  bool
	pendingSec *model.FuselageSection

	// Station stepper & mirror toggles
	btnPrevSta widget.Clickable
	btnNextSta widget.Clickable
	btnXMirror widget.Clickable
	btnYMirror widget.Clickable
	xMirror    bool
	yMirror    bool

	// Topology action buttons
	btnDelSeg  widget.Clickable
	btnSplit   widget.Clickable
	btnExtrude widget.Clickable
	btnAddLoop widget.Clickable

	// Shape selector & sliders
	shapeClicks [3]widget.Clickable
	slWidth     widget.Float
	slHeight    widget.Float
	slStationX  widget.Float
	slCenterZ   widget.Float
	slExpTop    widget.Float
	slExpBot    widget.Float

	// Interactive 2D canvas pointer state
	canvasTag   int
	dragVert    int // -1 when idle
	hoverVert   int // -1 when none
	cursorValid bool
	cursorYM    float64
	cursorZM    float64
	dragOrigFus model.FuselageSpec
	dragFusIdx  int
	dragStaIdx  int
	dragDirty   bool
}

// NewLoopEditorPanel constructs an interactive 2D Cross-Section Loop Editor panel.
func NewLoopEditorPanel(ctrl *app.Controller) *LoopEditorPanel {
	return &LoopEditorPanel{
		ctrl:      ctrl,
		autoApply: true,
		xMirror:   true,
		yMirror:   false,
		dragVert:  -1,
		hoverVert: -1,
	}
}

func (p *LoopEditorPanel) ID() dock.PanelID { return "loop_editor" }
func (p *LoopEditorPanel) Title() string    { return "Cross-section Editor" }

// Layout renders the full left-docked 2D Cross-Section Loop Editor.
func (p *LoopEditorPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.list.Axis = layout.Vertical
	m := p.ctrl.Store.Snapshot()
	fIdx := p.ctrl.ActiveFuselageIndex(m)

	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// Title bar: "Cross-section Editor" + crimson close button
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutHeader(gtx, th)
		}),
		// Top utility bar: Copy | Paste | Apply | Auto
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutUtilityBar(gtx, th, m, fIdx)
		}),
		// Scrollable editor body
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if fIdx < 0 || len(m.Geometry.Fuselages[fIdx].Sections) == 0 {
				return layout.Inset{Top: unit.Dp(16), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "No fuselage in model. Use + Add Part -> Fuselage / Body to sculpt cross-section loops.")
					lbl.TextSize = unit.Sp(13)
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				})
			}
			f := m.Geometry.Fuselages[fIdx]
			nSta := len(f.Sections)
			if p.ctrl.ActiveStation < 0 || p.ctrl.ActiveStation >= nSta {
				p.ctrl.ActiveStation = nSta / 2
			}
			sIdx := p.ctrl.ActiveStation
			sec := f.Sections[sIdx]
			if p.pendingSec != nil && !p.autoApply {
				sec = *p.pendingSec
			}

			rows := []func(gtx layout.Context) layout.Dimensions{
				// 1. Interactive 2D Polar/Cartesian Cross-Section Canvas
				func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						h := gtx.Dp(unit.Dp(290))
						cgtx := gtx
						cgtx.Constraints.Min.Y = h
						cgtx.Constraints.Max.Y = h
						return p.layoutInteractiveCanvas(cgtx, th, fIdx, sIdx, sec)
					})
				},
				// 2. Station Stepper + X/Y Mirror checkboxes
				func(gtx layout.Context) layout.Dimensions {
					return p.layoutStepperAndMirrorRow(gtx, th, sIdx, nSta)
				},
				// 3. 2x2 Topology Action Buttons
				func(gtx layout.Context) layout.Dimensions {
					return p.layoutTopologyActions(gtx, th, fIdx, sIdx)
				},
				// 4. Shape selector (Ellipse | Chine | Super)
				func(gtx layout.Context) layout.Dimensions {
					return p.layoutShapeSelector(gtx, th, fIdx, sIdx, sec)
				},
				// 5. Scale / Offset / Corner Flyout sliders
				func(gtx layout.Context) layout.Dimensions {
					return p.layoutStationSliders(gtx, th, fIdx, sIdx, sec)
				},
			}
			dims := p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
			drawThinScrollbar(gtx, th, &p.list, len(rows), dims)
			return dims
		}),
	)
}

func (p *LoopEditorPanel) layoutHeader(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	h := gtx.Dp(unit.Dp(32))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	hgtx := gtx
	hgtx.Constraints = layout.Exact(image.Pt(w, h))
	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(hgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "Cross-section Editor")
					lbl.TextSize = unit.Sp(13.5)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					for p.btnClose.Clicked(gtx) {
						p.ctrl.SetLoopEditorOpen(false)
					}
					return p.btnClose.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						sz := gtx.Dp(unit.Dp(22))
						rect := image.Rect(0, 0, sz, sz)
						col := color.NRGBA{R: 0xDC, G: 0x38, B: 0x38, A: 0xFF}
						if p.btnClose.Hovered() {
							col = color.NRGBA{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF}
						}
						paint.FillShape(gtx.Ops, col, clip.UniformRRect(rect, gtx.Dp(unit.Dp(2))).Op(gtx.Ops))
						cgtx := gtx
						cgtx.Constraints = layout.Exact(rect.Max)
						layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
							xLbl := material.Body2(th.Mat, "x")
							xLbl.TextSize = unit.Sp(12)
							xLbl.Font.Weight = font.Bold
							xLbl.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
							return xLbl.Layout(gtx)
						})
						return layout.Dimensions{Size: rect.Max}
					})
				}),
			)
		})
	})
}

func (p *LoopEditorPanel) layoutUtilityBar(gtx layout.Context, th *theme.Theme, m *model.AircraftModel, fIdx int) layout.Dimensions {
	w := gtx.Constraints.Max.X
	h := gtx.Dp(unit.Dp(38))
	paint.FillShape(gtx.Ops, th.Pal.BgCategory, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	bgtx := gtx
	bgtx.Constraints = layout.Exact(image.Pt(w, h))
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, &p.btnCopy, "Copy", false, color.NRGBA{}, func() {
							if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
								sIdx := clampInt(p.ctrl.ActiveStation, 0, len(m.Geometry.Fuselages[fIdx].Sections)-1)
								p.copiedSec = m.Geometry.Fuselages[fIdx].Sections[sIdx]
								p.hasCopied = true
							}
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, &p.btnPaste, "Paste", p.hasCopied, color.NRGBA{}, func() {
							if !p.hasCopied || fIdx < 0 {
								return
							}
							sIdx := p.ctrl.ActiveStation
							cp := p.copiedSec
							editFuselageStation(p.ctrl, fIdx, sIdx, "Paste Cross-Section", func(s *model.FuselageSection) {
								s.Width = cp.Width
								s.Height = cp.Height
								s.CenterZ = cp.CenterZ
								s.Shape = cp.Shape
								s.ExpTop = cp.ExpTop
								s.ExpBot = cp.ExpBot
							})
							p.pendingSec = nil
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						green := color.NRGBA{R: 0x2E, G: 0x7D, B: 0x32, A: 0xFF}
						return components.CompactActionButton(gtx, th, &p.btnApply, "Apply", false, green, func() {
							if p.pendingSec != nil && fIdx >= 0 {
								cp := *p.pendingSec
								editFuselageStation(p.ctrl, fIdx, p.ctrl.ActiveStation, "Apply Cross-Section", func(s *model.FuselageSection) {
									*s = cp
								})
								p.pendingSec = nil
							} else {
								p.ctrl.RebuildScene()
							}
						})
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return compactCheckbox(gtx, th, &p.btnAuto, "Auto", p.autoApply, func() {
						p.autoApply = !p.autoApply
						if p.autoApply && p.pendingSec != nil && fIdx >= 0 {
							cp := *p.pendingSec
							editFuselageStation(p.ctrl, fIdx, p.ctrl.ActiveStation, "Apply Cross-Section", func(s *model.FuselageSection) {
								*s = cp
							})
							p.pendingSec = nil
						}
					})
				}),
			)
		})
	})
}

func (p *LoopEditorPanel) layoutInteractiveCanvas(gtx layout.Context, th *theme.Theme, fIdx, sIdx int, sec model.FuselageSection) layout.Dimensions {
	sz := gtx.Constraints.Max
	if sz.X < 60 || sz.Y < 60 {
		return layout.Dimensions{Size: sz}
	}

	cx := float32(sz.X) * 0.5
	cy := float32(sz.Y) * 0.48
	maxHalf := math.Max(math.Max(sec.Width, sec.Height)*0.5, 0.08) * 1.46
	pxPerM := float64(min(sz.X, sz.Y)) * 0.38 / maxHalf

	toScreen := func(yM, zM float64) f32.Point {
		return f32.Pt(cx+float32(yM*pxPerM), cy-float32(zM*pxPerM))
	}
	toModel := func(pt f32.Point) (float64, float64) {
		return float64(pt.X-cx) / pxPerM, float64(cy-pt.Y) / pxPerM
	}

	// Precompute 16 numbered contour vertices (index 0 at top +Z, clockwise)
	var verts [loopEditorVertexCount]f32.Point
	var vertAngles [loopEditorVertexCount]float64
	for i := 0; i < loopEditorVertexCount; i++ {
		theta := math.Pi*0.5 - 2.0*math.Pi*float64(i)/float64(loopEditorVertexCount)
		vertAngles[i] = theta
		y, z := scene.EvaluateFuselageSectionPoint(sec, theta)
		verts[i] = toScreen(y, z)
	}

	// Handle pointer events inside the 2D canvas
	area := clip.Rect{Max: sz}.Push(gtx.Ops)
	event.Op(gtx.Ops, &p.canvasTag)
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
			p.hoverVert = nearestLoopVertex(verts[:], pe.Position, 16)
		case pointer.Press:
			hit := nearestLoopVertex(verts[:], pe.Position, 18)
			p.dragVert = hit
			p.hoverVert = hit
			if hit >= 0 {
				snap := p.ctrl.Store.Snapshot()
				if fIdx >= 0 && fIdx < len(snap.Geometry.Fuselages) {
					p.dragOrigFus = cloneFuselageSpec(snap.Geometry.Fuselages[fIdx])
					p.dragFusIdx = fIdx
					p.dragStaIdx = sIdx
					p.dragDirty = false
				}
			}
		case pointer.Drag:
			if p.dragVert >= 0 {
				updated := applyVertexDragToSection(sec, vertAngles[p.dragVert], yM, zM, p.xMirror, p.yMirror)
				sec = updated
				if p.autoApply {
					p.previewStationSection(fIdx, sIdx, updated)
					p.dragDirty = true
				} else {
					cp := updated
					p.pendingSec = &cp
				}
				p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
			}
		case pointer.Release:
			if p.dragVert >= 0 && p.dragDirty {
				p.commitDraggedStation()
			}
			p.dragVert = -1
			p.dragDirty = false
		case pointer.Cancel:
			p.dragVert = -1
			p.dragDirty = false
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

	// Concentric origin reticle
	for _, rad := range []int{6, 12} {
		rBox := image.Rect(int(cx)-rad, int(cy)-rad, int(cx)+rad, int(cy)+rad)
		rr := clip.UniformRRect(rBox, rad)
		paint.FillShape(gtx.Ops, th.Pal.TextMuted, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	}

	// Smooth high-res cross-section contour polyline
	var ring clip.Path
	ring.Begin(gtx.Ops)
	const smoothN = 64
	for i := 0; i <= smoothN; i++ {
		thAng := math.Pi*0.5 - 2.0*math.Pi*float64(i)/smoothN
		y, z := scene.EvaluateFuselageSectionPoint(sec, thAng)
		pt := toScreen(y, z)
		if i == 0 {
			ring.MoveTo(pt)
		} else {
			ring.LineTo(pt)
		}
	}
	ring.Close()
	paint.FillShape(gtx.Ops, contourCol, clip.Stroke{Path: ring.End(), Width: 1.8}.Op())

	// Recompute vertex screen positions if drag mutated sec
	for i := 0; i < loopEditorVertexCount; i++ {
		y, z := scene.EvaluateFuselageSectionPoint(sec, vertAngles[i])
		verts[i] = toScreen(y, z)
	}

	// Draw numbered draggable vertices
	magenta := color.NRGBA{R: 0xE8, G: 0x79, B: 0xF9, A: 0xFF}
	for i := 0; i < loopEditorVertexCount; i++ {
		pt := verts[i]
		r := 3
		dotCol := contourCol
		if i == p.dragVert {
			r = 5
			dotCol = magenta
		} else if i == p.hoverVert {
			r = 4
			dotCol = magenta
		}
		dot := image.Rect(int(pt.X)-r, int(pt.Y)-r, int(pt.X)+r, int(pt.Y)+r)
		paint.FillShape(gtx.Ops, dotCol, clip.UniformRRect(dot, r).Op(gtx.Ops))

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
				boxW := gtx.Dp(unit.Dp(52))
				boxH := gtx.Dp(unit.Dp(30))
				return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					rect := image.Rect(0, 0, boxW, boxH)
					paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(rect).Op())
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
					cgtx := gtx
					cgtx.Constraints = layout.Exact(rect.Max)
					layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, fmt.Sprintf("%d/%d", sIdx+1, nSta))
						lbl.TextSize = unit.Sp(12.5)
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
									deleteFuselageStation(p.ctrl, fIdx, sIdx)
								})
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return components.CompactActionButton(gtx, th, &p.btnSplit, "Split Fuselage", false, color.NRGBA{}, func() {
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
								extrudeFuselageStation(p.ctrl, fIdx, sIdx)
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, &p.btnAddLoop, "Add Loop", false, color.NRGBA{}, func() {
								addFuselageStation(p.ctrl, fIdx, sIdx)
							})
						})
					}),
				)
			}),
		)
	})
}

func (p *LoopEditorPanel) layoutShapeSelector(gtx layout.Context, th *theme.Theme, fIdx, sIdx int, sec model.FuselageSection) layout.Dimensions {
	activeShape := 0
	switch sec.Shape {
	case "chine":
		activeShape = 1
	case "superellipse":
		activeShape = 2
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Cross-Section Shape & Transform", true, nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControlFull(gtx, th, []string{"Ellipse", "Chine", "Super"}, activeShape, p.shapeClicks[:], func(idx int) {
					shapes := []string{"ellipse", "chine", "superellipse"}
					chosen := shapes[idx]
					editFuselageStation(p.ctrl, fIdx, sIdx, "Station Shape", func(s *model.FuselageSection) {
						s.Shape = chosen
						if chosen == "ellipse" {
							s.ExpTop = 2.0
							s.ExpBot = 2.0
						} else if chosen == "chine" && s.ExpTop < 1.2 {
							s.ExpTop = 2.2
							s.ExpBot = 1.6
						}
					})
				})
			})
		}),
	)
}

func (p *LoopEditorPanel) layoutStationSliders(gtx layout.Context, th *theme.Theme, fIdx, sIdx int, sec model.FuselageSection) layout.Dimensions {
	expTop := sec.ExpTop
	if expTop <= 0 {
		expTop = 2.0
	}
	expBot := sec.ExpBot
	if expBot <= 0 {
		expBot = 2.0
	}
	components.SetSliderNorm(&p.slWidth, sec.Width, 0.05, 5.0)
	components.SetSliderNorm(&p.slHeight, sec.Height, 0.05, 4.5)
	components.SetSliderNorm(&p.slStationX, sec.StationX, -2.0, 25.0)
	components.SetSliderNorm(&p.slCenterZ, sec.CenterZ, -1.5, 1.5)
	components.SetSliderNorm(&p.slExpTop, expTop, 0.6, 5.0)
	components.SetSliderNorm(&p.slExpBot, expBot, 0.6, 5.0)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Scale X (Width)", th.FormatLength(sec.Width), &p.slWidth)
			if ch {
				v := components.SliderValue(&p.slWidth, 0.05, 5.0)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Station Width", func(s *model.FuselageSection) { s.Width = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Scale Y (Height)", th.FormatLength(sec.Height), &p.slHeight)
			if ch {
				v := components.SliderValue(&p.slHeight, 0.05, 4.5)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Station Height", func(s *model.FuselageSection) { s.Height = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset X (Station)", th.FormatLength(sec.StationX), &p.slStationX)
			if ch {
				v := components.SliderValue(&p.slStationX, -2.0, 25.0)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Station X", func(s *model.FuselageSection) { s.StationX = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset Z (Vertical)", th.FormatLength(sec.CenterZ), &p.slCenterZ)
			if ch {
				v := components.SliderValue(&p.slCenterZ, -1.5, 1.5)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Station Z", func(s *model.FuselageSection) { s.CenterZ = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Upper Chine / Exp", fmt.Sprintf("%.2f", expTop), &p.slExpTop)
			if ch {
				v := components.SliderValue(&p.slExpTop, 0.6, 5.0)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Upper Exponent", func(s *model.FuselageSection) {
					if s.Shape == "" || s.Shape == "ellipse" {
						s.Shape = "superellipse"
					}
					s.ExpTop = v
				})
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Lower Chine / Exp", fmt.Sprintf("%.2f", expBot), &p.slExpBot)
			if ch {
				v := components.SliderValue(&p.slExpBot, 0.6, 5.0)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Lower Exponent", func(s *model.FuselageSection) {
					if s.Shape == "" || s.Shape == "ellipse" {
						s.Shape = "superellipse"
					}
					s.ExpBot = v
				})
			}
			return d
		}),
	)
}

func (p *LoopEditorPanel) previewStationSection(fIdx, sIdx int, updated model.FuselageSection) {
	editFuselageStation(p.ctrl, fIdx, sIdx, "Sculpt Cross-Section", func(s *model.FuselageSection) {
		*s = updated
	})
}

func (p *LoopEditorPanel) commitDraggedStation() {
	// Live edits already committed via CommitEditInteractive; trigger full refresh on release.
	p.ctrl.RebuildScene()
	p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom | app.DirtyCharts)
}

func nearestLoopVertex(verts []f32.Point, pos f32.Point, maxDistPx float64) int {
	best := -1
	bestD := maxDistPx
	for i, pt := range verts {
		d := math.Hypot(float64(pt.X-pos.X), float64(pt.Y-pos.Y))
		if d <= bestD {
			bestD = d
			best = i
		}
	}
	return best
}

// applyVertexDragToSection maps a 2D canvas vertex drag (yM, zM) at polar angle theta
// back onto fuselage station width, height, centerZ, and chine/superellipse exponents.
func applyVertexDragToSection(sec model.FuselageSection, theta, yM, zM float64, xMirror, yMirror bool) model.FuselageSection {
	out := sec
	ct := math.Abs(math.Cos(theta))
	st := math.Sin(theta)
	ast := math.Abs(st)

	if ct >= 0.65 {
		// Lateral handle: primarily adjusts width
		scale := 2.0
		if !xMirror {
			scale = 1.5
		}
		out.Width = clampF64(math.Abs(yM)*scale, 0.08, 5.0)
	} else if ast >= 0.65 {
		// Top / bottom handle: adjusts height (and centerZ if Y mirror is off)
		if yMirror {
			out.Height = clampF64(math.Abs(zM)*2.0, 0.08, 4.5)
		} else {
			halfH := math.Max(out.Height*0.5, 0.04)
			if st > 0 {
				top := math.Max(zM, -halfH+0.08)
				bot := -halfH
				out.Height = clampF64(top-bot, 0.08, 4.5)
				out.CenterZ = clampF64(out.CenterZ+(top+bot)*0.15, -1.5, 1.5)
			} else {
				top := halfH
				bot := math.Min(zM, halfH-0.08)
				out.Height = clampF64(top-bot, 0.08, 4.5)
				out.CenterZ = clampF64(out.CenterZ+(top+bot)*0.15, -1.5, 1.5)
			}
		}
	} else {
		// Diagonal shoulder / chine handle: adjusts width, height, and fullness exponent
		rx := math.Max(out.Width*0.5, 0.05)
		rz := math.Max(out.Height*0.5, 0.05)
		normR := math.Hypot(yM/rx, zM/rz)
		exp := clampF64(1.0+normR*1.4, 0.7, 5.0)
		if out.Shape == "" || out.Shape == "ellipse" {
			out.Shape = "superellipse"
		}
		if st >= 0 {
			out.ExpTop = exp
			if yMirror {
				out.ExpBot = exp
			}
		} else {
			out.ExpBot = exp
			if yMirror {
				out.ExpTop = exp
			}
		}
		out.Width = clampF64(math.Max(out.Width, math.Abs(yM)*2.1), 0.08, 5.0)
		out.Height = clampF64(math.Max(out.Height, math.Abs(zM)*2.1), 0.08, 4.5)
	}
	return out
}

func splitFuselageAtStation(ctrl *app.Controller, fIdx, sIdx int) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) < 2 {
		return
	}
	sIdx = clampInt(sIdx, 0, len(orig.Sections)-1)
	sec := orig.Sections[sIdx]
	updated := cloneFuselageSpec(orig)
	dx := 0.15
	if sIdx+1 < len(orig.Sections) {
		dx = math.Min(dx, math.Max(0.04, (orig.Sections[sIdx+1].StationX-sec.StationX)*0.25))
	}
	dup := sec
	dup.StationX = sec.StationX + dx
	updated.Sections = append(updated.Sections[:sIdx+1], append([]model.FuselageSection{dup}, updated.Sections[sIdx+1:]...)...)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("split-fus-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Split fuselage %s at station %d", orig.Name, sIdx+1),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err == nil {
		ctrl.ActiveStation = sIdx + 1
	}
}

func extrudeFuselageStation(ctrl *app.Controller, fIdx, sIdx int) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) == 0 {
		return
	}
	updated := cloneFuselageSpec(orig)
	if sIdx == 0 {
		nose := updated.Sections[0]
		ext := nose
		ext.StationX = nose.StationX - 0.75
		ext.Width = math.Max(0.12, nose.Width*0.75)
		ext.Height = math.Max(0.12, nose.Height*0.75)
		updated.Sections = append([]model.FuselageSection{ext}, updated.Sections...)
	} else {
		tail := updated.Sections[len(updated.Sections)-1]
		ext := tail
		ext.StationX = tail.StationX + 0.85
		ext.Width = math.Max(0.18, tail.Width*0.92)
		ext.Height = math.Max(0.18, tail.Height*0.92)
		updated.Sections = append(updated.Sections, ext)
	}
	nextIdx := len(updated.Sections) - 1
	if sIdx == 0 {
		nextIdx = 0
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("extrude-fus-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Extrude fuselage %s", orig.Name),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err == nil {
		ctrl.ActiveStation = nextIdx
	}
}

func compactCheckbox(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, checked bool, onToggle func()) layout.Dimensions {
	if clk != nil {
		for clk.Clicked(gtx) {
			if onToggle != nil {
				onToggle()
			}
		}
	}
	boxSz := gtx.Dp(unit.Dp(15))
	h := gtx.Dp(unit.Dp(26))
	draw := func(gtx layout.Context) layout.Dimensions {
		cgtx := gtx
		cgtx.Constraints.Min.Y = h
		return layout.W.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					rect := image.Rect(0, 0, boxSz, boxSz)
					if checked {
						paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect(rect).Op())
						paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
						var ck clip.Path
						ck.Begin(gtx.Ops)
						s := float32(boxSz)
						ck.MoveTo(f32.Pt(s*0.18, s*0.52))
						ck.LineTo(f32.Pt(s*0.42, s*0.76))
						ck.LineTo(f32.Pt(s*0.84, s*0.26))
						paint.FillShape(gtx.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, clip.Stroke{Path: ck.End(), Width: 1.8}.Op())
					} else {
						paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(rect).Op())
						paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
					}
					return layout.Dimensions{Size: rect.Max}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, label)
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						if checked {
							lbl.Color = th.Pal.TextPrimary
						}
						return lbl.Layout(gtx)
					})
				}),
			)
		})
	}
	if clk == nil {
		return draw(gtx)
	}
	return clk.Layout(gtx, draw)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
