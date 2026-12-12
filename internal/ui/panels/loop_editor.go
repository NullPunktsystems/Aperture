package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"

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
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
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

	// Shape selector, open half-shell & sliders
	shapeClicks [3]widget.Clickable
	btnOpenLoop widget.Clickable
	slWidth     widget.Float
	slHeight    widget.Float
	slStationX  widget.Float
	slOffsetY   widget.Float
	slCenterZ   widget.Float
	slRotateDeg widget.Float
	slExpTop    widget.Float
	slExpBot    widget.Float
	slArcStart  widget.Float
	slArcEnd    widget.Float

	// Flyout CSE Vertex & Material tools
	selectedVerts  map[int]bool
	marqueeActive  bool
	marqueeStart   f32.Point
	marqueeCurrent f32.Point
	btnStraighten  widget.Clickable
	btnMergeVerts  widget.Clickable
	btnClearSel    widget.Clickable
	btnNudgeYM     widget.Clickable
	btnNudgeYP     widget.Clickable
	btnNudgeZM     widget.Clickable
	btnNudgeZP     widget.Clickable
	blendTargetIdx int // 0=Circle, 1=Square, 2=Chine, 3=Super, 4=Clipboard
	blendClicks    [5]widget.Clickable
	slBlend        widget.Float
	btnApplyBlend  widget.Clickable
	matClicks      [3]widget.Clickable // Default | Glass | Hole

	// Interactive 2D canvas pointer state
	canvasTag       int
	dragVert        int // -1 when idle
	hoverVert       int // -1 when none
	dragMirrorXIdx  int // -1 when none or on centerline
	dragMirrorYIdx  int // -1 when none or on centerline
	dragMirrorXYIdx int // -1 when none
	dragIsCenterY   bool
	dragIsCenterZ   bool
	cursorValid     bool
	cursorYM        float64
	cursorZM        float64
	dragPxPerM      float64
	dragOrigFus     model.FuselageSpec
	dragCurSec      model.FuselageSection
	dragOrigPending *model.FuselageSection
	dragFusIdx      int
	dragStaIdx      int
	dragDirty       bool
	dragHasPreview  bool

	// Interactive slider scrub preview state (coalesces slider drags into 1 Undo commit)
	sliderActive  *widget.Float
	sliderField   string
	sliderFusIdx  int
	sliderStaIdx  int
	sliderOrigFus model.FuselageSpec
	sliderCurSec  model.FuselageSection
	sliderDirty   bool
}

// NewLoopEditorPanel constructs an interactive 2D Cross-Section Loop Editor panel.
func NewLoopEditorPanel(ctrl *app.Controller) *LoopEditorPanel {
	return &LoopEditorPanel{
		ctrl:            ctrl,
		autoApply:       true,
		xMirror:         true,
		yMirror:         false,
		dragVert:        -1,
		hoverVert:       -1,
		dragMirrorXIdx:  -1,
		dragMirrorYIdx:  -1,
		dragMirrorXYIdx: -1,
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
			if p.dragVert >= 0 && p.dragDirty && fIdx == p.dragFusIdx && sIdx == p.dragStaIdx {
				sec = p.dragCurSec
			} else if p.sliderActive != nil && p.sliderDirty && fIdx == p.sliderFusIdx && sIdx == p.sliderStaIdx {
				sec = p.sliderCurSec
			} else if p.pendingSec != nil && !p.autoApply {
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
						return p.layoutInteractiveCanvas(cgtx, th, f, fIdx, sIdx, sec)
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
				// 4. Flyout Vertex Tools (Straighten, Merge (M), Blend, Vertex Coords) & Panel Material
				func(gtx layout.Context) layout.Dimensions {
					return p.layoutVertexAndMaterialTools(gtx, th, f, fIdx, sIdx, sec)
				},
				// 5. Shape selector (Ellipse | Chine | Super)
				func(gtx layout.Context) layout.Dimensions {
					return p.layoutShapeSelector(gtx, th, fIdx, sIdx, sec)
				},
				// 6. Scale / Offset / Rotate / Corner Flyout sliders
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
						col := th.Pal.StatusCritical
						if p.btnClose.Hovered() {
							col.A = 0xDD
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
								src := m.Geometry.Fuselages[fIdx].Sections[sIdx]
								if p.pendingSec != nil && !p.autoApply {
									src = *p.pendingSec
								}
								p.copiedSec = cloneFuselageSection(src)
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
							cp := cloneFuselageSection(p.copiedSec)
							p.mutateStation(fIdx, sIdx, "Paste Cross-Section", func(s *model.FuselageSection) {
								s.Width = cp.Width
								s.Height = cp.Height
								s.CenterZ = cp.CenterZ
								s.Shape = cp.Shape
								s.ExpTop = cp.ExpTop
								s.ExpBot = cp.ExpBot
								s.OpenLoop = cp.OpenLoop
								s.OpenArcStartDeg = cp.OpenArcStartDeg
								s.OpenArcEndDeg = cp.OpenArcEndDeg
								if len(cp.ContourYZ) > 0 {
									s.ContourYZ = append([][2]float64(nil), cp.ContourYZ...)
								} else {
									s.ContourYZ = nil
								}
							})
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, &p.btnApply, "Apply", false, th.Pal.AccentPrimary, func() {
							if p.pendingSec != nil && fIdx >= 0 {
								p.applyPending(fIdx)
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
							p.applyPending(fIdx)
						}
					})
				}),
			)
		})
	})
}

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

func (p *LoopEditorPanel) mergeSelectedVertices(fus model.FuselageSpec, fIdx, sIdx int, sel []int) {
	if len(sel) < 2 {
		return
	}
	p.mutateStation(fIdx, sIdx, "Merge Vertices", func(s *model.FuselageSection) {
		p.ensureContour(s, fus)
		if len(s.ContourYZ) < 3 {
			return
		}
		anchor := s.ContourYZ[sel[0]]
		for _, idx := range sel[1:] {
			if idx >= 0 && idx < len(s.ContourYZ) {
				s.ContourYZ[idx] = anchor
			}
		}
	})
}

func (p *LoopEditorPanel) nudgeSelectedVertices(fus model.FuselageSpec, fIdx, sIdx int, sel []int, dy, dz float64) {
	if len(sel) == 0 {
		return
	}
	p.mutateStation(fIdx, sIdx, "Nudge Vertices", func(s *model.FuselageSection) {
		p.ensureContour(s, fus)
		for _, idx := range sel {
			if idx >= 0 && idx < len(s.ContourYZ) {
				s.ContourYZ[idx][0] += dy
				s.ContourYZ[idx][1] += dz
			}
		}
	})
}

func (p *LoopEditorPanel) applyBlendToStation(fus model.FuselageSpec, fIdx, sIdx int, alpha float64) {
	if alpha <= 0 {
		return
	}
	if alpha > 1 {
		alpha = 1
	}
	p.mutateStation(fIdx, sIdx, "Blend Cross-Section", func(s *model.FuselageSection) {
		p.ensureContour(s, fus)
		n := len(s.ContourYZ)
		if n < 3 {
			return
		}
		targetSec := *s
		targetSec.ContourYZ = nil
		switch p.blendTargetIdx {
		case 0: // Circle
			targetSec.Shape = "ellipse"
			targetSec.ExpTop, targetSec.ExpBot = 2.0, 2.0
		case 1: // Square
			targetSec.Shape = "superellipse"
			targetSec.ExpTop, targetSec.ExpBot = 4.5, 4.5
		case 2: // Chine
			targetSec.Shape = "chine"
			targetSec.ExpTop, targetSec.ExpBot = 2.2, 1.6
		case 3: // Superellipse
			targetSec.Shape = "superellipse"
			targetSec.ExpTop, targetSec.ExpBot = 3.0, 2.6
		case 4: // Clipboard
			if p.hasCopied {
				targetSec = cloneFuselageSection(p.copiedSec)
			}
		}
		for i := 0; i < n; i++ {
			th := math.Pi*0.5 + 2.0*math.Pi*float64(i)/float64(n)
			ty, tz := scene.EvaluateFuselageSectionPoint(targetSec, th)
			s.ContourYZ[i][0] = s.ContourYZ[i][0]*(1-alpha) + ty*alpha
			s.ContourYZ[i][1] = s.ContourYZ[i][1]*(1-alpha) + tz*alpha
		}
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
					p.mutateStation(fIdx, sIdx, "Station Shape", func(s *model.FuselageSection) {
						s.Shape = chosen
						s.ContourYZ = nil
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
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return compactCheckbox(gtx, th, &p.btnOpenLoop, "Open Half-Shell (Cockpit / Cutaway)", sec.OpenLoop, func() {
					p.mutateStation(fIdx, sIdx, "Open Half-Shell", func(s *model.FuselageSection) {
						s.OpenLoop = !s.OpenLoop
						if s.OpenLoop && s.OpenArcStartDeg == 0 && s.OpenArcEndDeg == 0 {
							s.OpenArcStartDeg = 180.0
							s.OpenArcEndDeg = 360.0
						}
						s.ContourYZ = nil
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
	arcStart := sec.OpenArcStartDeg
	arcEnd := sec.OpenArcEndDeg
	if sec.OpenLoop && arcStart == 0 && arcEnd == 0 {
		arcStart, arcEnd = 180.0, 360.0
	}
	if arcEnd <= arcStart {
		arcEnd = arcStart + 180.0
	}

	components.SetSliderNorm(&p.slWidth, sec.Width, 0.05, 5.0)
	components.SetSliderNorm(&p.slHeight, sec.Height, 0.05, 4.5)
	components.SetSliderNorm(&p.slStationX, sec.StationX, -2.0, 25.0)
	components.SetSliderNorm(&p.slOffsetY, sec.OffsetY, -2.0, 2.0)
	components.SetSliderNorm(&p.slCenterZ, sec.CenterZ, -1.5, 1.5)
	components.SetSliderNorm(&p.slRotateDeg, sec.RotateDeg, -180.0, 180.0)
	components.SetSliderNorm(&p.slExpTop, expTop, 0.6, 5.0)
	components.SetSliderNorm(&p.slExpBot, expBot, 0.6, 5.0)
	components.SetSliderNorm(&p.slArcStart, arcStart, 0.0, 360.0)
	components.SetSliderNorm(&p.slArcEnd, arcEnd, 15.0, 540.0)

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Scale X (Width)", th.FormatLength(sec.Width), &p.slWidth)
			if ch {
				v := components.SliderValue(&p.slWidth, 0.05, 5.0)
				p.handleSliderChange(&p.slWidth, fIdx, sIdx, sec, "Station Width", func(s *model.FuselageSection) {
					if len(s.ContourYZ) >= 3 && s.Width > 1e-4 {
						scaleY := v / s.Width
						for i := range s.ContourYZ {
							s.ContourYZ[i][0] *= scaleY
						}
					}
					s.Width = v
				})
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Scale Y (Height)", th.FormatLength(sec.Height), &p.slHeight)
			if ch {
				v := components.SliderValue(&p.slHeight, 0.05, 4.5)
				p.handleSliderChange(&p.slHeight, fIdx, sIdx, sec, "Station Height", func(s *model.FuselageSection) {
					if len(s.ContourYZ) >= 3 && s.Height > 1e-4 {
						scaleZ := v / s.Height
						for i := range s.ContourYZ {
							s.ContourYZ[i][1] *= scaleZ
						}
					}
					s.Height = v
				})
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset X (Station)", th.FormatLength(sec.StationX), &p.slStationX)
			if ch {
				v := components.SliderValue(&p.slStationX, -2.0, 25.0)
				p.handleSliderChange(&p.slStationX, fIdx, sIdx, sec, "Station X", func(s *model.FuselageSection) { s.StationX = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset Y (Lateral)", th.FormatLength(sec.OffsetY), &p.slOffsetY)
			if ch {
				v := components.SliderValue(&p.slOffsetY, -2.0, 2.0)
				p.handleSliderChange(&p.slOffsetY, fIdx, sIdx, sec, "Offset Y", func(s *model.FuselageSection) { s.OffsetY = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset Z (Vertical)", th.FormatLength(sec.CenterZ), &p.slCenterZ)
			if ch {
				v := components.SliderValue(&p.slCenterZ, -1.5, 1.5)
				p.handleSliderChange(&p.slCenterZ, fIdx, sIdx, sec, "Station Z", func(s *model.FuselageSection) { s.CenterZ = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Rotate (deg)", fmt.Sprintf("%.0f deg", sec.RotateDeg), &p.slRotateDeg)
			if ch {
				v := components.SliderValue(&p.slRotateDeg, -180.0, 180.0)
				p.handleSliderChange(&p.slRotateDeg, fIdx, sIdx, sec, "Rotate", func(s *model.FuselageSection) { s.RotateDeg = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Upper Chine / Exp", fmt.Sprintf("%.2f", expTop), &p.slExpTop)
			if ch {
				v := components.SliderValue(&p.slExpTop, 0.6, 5.0)
				p.handleSliderChange(&p.slExpTop, fIdx, sIdx, sec, "Upper Exponent", func(s *model.FuselageSection) {
					if s.Shape == "" || s.Shape == "ellipse" {
						s.Shape = "superellipse"
					}
					s.ContourYZ = nil
					s.ExpTop = v
				})
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Lower Chine / Exp", fmt.Sprintf("%.2f", expBot), &p.slExpBot)
			if ch {
				v := components.SliderValue(&p.slExpBot, 0.6, 5.0)
				p.handleSliderChange(&p.slExpBot, fIdx, sIdx, sec, "Lower Exponent", func(s *model.FuselageSection) {
					if s.Shape == "" || s.Shape == "ellipse" {
						s.Shape = "superellipse"
					}
					s.ContourYZ = nil
					s.ExpBot = v
				})
			}
			return d
		}),
	}
	if sec.OpenLoop {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d, ch := components.FlyoutSliderRow(gtx, th, "Arc Start (deg)", fmt.Sprintf("%.0f deg", arcStart), &p.slArcStart)
				if ch {
					v := components.SliderValue(&p.slArcStart, 0.0, 360.0)
					p.handleSliderChange(&p.slArcStart, fIdx, sIdx, sec, "Open Arc Start", func(s *model.FuselageSection) {
						s.OpenArcStartDeg = v
						if s.OpenArcEndDeg <= v+15.0 {
							s.OpenArcEndDeg = math.Min(540.0, v+15.0)
						}
						s.ContourYZ = nil
					})
				}
				return d
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d, ch := components.FlyoutSliderRow(gtx, th, "Arc End (deg)", fmt.Sprintf("%.0f deg", arcEnd), &p.slArcEnd)
				if ch {
					v := components.SliderValue(&p.slArcEnd, 15.0, 540.0)
					p.handleSliderChange(&p.slArcEnd, fIdx, sIdx, sec, "Open Arc End", func(s *model.FuselageSection) {
						if v <= s.OpenArcStartDeg+15.0 {
							v = s.OpenArcStartDeg + 15.0
						}
						s.OpenArcEndDeg = v
						s.ContourYZ = nil
					})
				}
				return d
			}),
		)
	}
	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	if p.sliderActive != nil && !p.sliderActive.Dragging() {
		p.finishSliderDrag()
	}
	return dims
}

// mutateStation routes all station edits through pendingSec when !autoApply
// and commits immediately (with monotonic StationX sorting) when autoApply is on.
func (p *LoopEditorPanel) mutateStation(fIdx, sIdx int, field string, mut func(*model.FuselageSection)) {
	if !p.autoApply {
		if p.pendingSec == nil {
			cur := p.ctrl.Store.Snapshot()
			if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || sIdx < 0 || sIdx >= len(cur.Geometry.Fuselages[fIdx].Sections) {
				return
			}
			cp := cloneFuselageSection(cur.Geometry.Fuselages[fIdx].Sections[sIdx])
			p.pendingSec = &cp
		}
		mut(p.pendingSec)
		p.ctrl.MarkDirty(app.DirtyLayout)
		return
	}
	p.pendingSec = nil
	editFuselageStationSorted(p.ctrl, fIdx, sIdx, field, mut)
}

func (p *LoopEditorPanel) applyPending(fIdx int) {
	if p.pendingSec == nil || fIdx < 0 {
		return
	}
	cp := cloneFuselageSection(*p.pendingSec)
	editFuselageStationSorted(p.ctrl, fIdx, p.ctrl.ActiveStation, "Apply Cross-Section", func(s *model.FuselageSection) {
		*s = cloneFuselageSection(cp)
	})
	p.pendingSec = nil
}

func (p *LoopEditorPanel) handleSliderChange(sl *widget.Float, fIdx, sIdx int, sec model.FuselageSection, field string, mut func(*model.FuselageSection)) {
	if !p.autoApply {
		p.mutateStation(fIdx, sIdx, field, mut)
		return
	}
	if sl != nil && sl.Dragging() {
		if p.sliderActive != sl {
			if p.sliderActive != nil {
				p.finishSliderDrag()
			}
			snap := p.ctrl.Store.Snapshot()
			if snap == nil || fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) || sIdx < 0 || sIdx >= len(snap.Geometry.Fuselages[fIdx].Sections) {
				return
			}
			p.sliderActive = sl
			p.sliderField = field
			p.sliderFusIdx = fIdx
			p.sliderStaIdx = sIdx
			p.sliderOrigFus = cloneFuselageSpec(snap.Geometry.Fuselages[fIdx])
			p.sliderCurSec = cloneFuselageSection(sec)
			p.sliderDirty = false
		}
		mut(&p.sliderCurSec)
		p.sliderDirty = true
		p.previewStationSection(p.sliderFusIdx, p.sliderStaIdx, p.sliderCurSec)
		return
	}
	if p.sliderActive == sl {
		mut(&p.sliderCurSec)
		p.sliderDirty = true
		p.finishSliderDrag()
		return
	}
	p.mutateStation(fIdx, sIdx, field, mut)
}

func (p *LoopEditorPanel) finishSliderDrag() {
	if p.sliderActive == nil {
		return
	}
	fIdx := p.sliderFusIdx
	sIdx := p.sliderStaIdx
	field := p.sliderField
	orig := cloneFuselageSpec(p.sliderOrigFus)
	finalSec := cloneFuselageSection(p.sliderCurSec)
	dirty := p.sliderDirty

	p.sliderActive = nil
	p.sliderDirty = false
	p.dragHasPreview = false
	p.ctrl.SetPreviewModel(nil)

	if !dirty || sIdx < 0 || sIdx >= len(orig.Sections) {
		return
	}
	nextFus := cloneFuselageSpec(orig)
	nextFus.Sections[sIdx] = finalSec
	newActive := nextFus.SortSections(sIdx)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-sta-%d-%d-%s", fIdx, sIdx, field),
		Desc:  fmt.Sprintf("Edit %s station %d %s", orig.Name, sIdx+1, field),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(nextFus)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	if err := p.ctrl.CommitEditInteractive(cmd); err == nil && newActive >= 0 {
		p.ctrl.ActiveStation = newActive
	}
}

func (p *LoopEditorPanel) previewStationSection(fIdx, sIdx int, updated model.FuselageSection) {
	snap := p.ctrl.Store.Snapshot()
	if snap == nil || fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		return
	}
	if sIdx < 0 || sIdx >= len(snap.Geometry.Fuselages[fIdx].Sections) {
		return
	}
	preview, err := snap.Clone()
	if err != nil {
		return
	}
	preview.Geometry.Fuselages[fIdx].Sections[sIdx] = cloneFuselageSection(updated)
	p.dragHasPreview = true
	p.ctrl.SetPreviewModel(preview)
}

func (p *LoopEditorPanel) finishDraggedStation(commit bool) {
	hadPreview := p.dragHasPreview
	fIdx := p.dragFusIdx
	sIdx := p.dragStaIdx
	orig := cloneFuselageSpec(p.dragOrigFus)
	finalSec := cloneFuselageSection(p.dragCurSec)
	p.dragHasPreview = false

	if hadPreview {
		p.ctrl.SetPreviewModel(nil)
	}
	if commit && sIdx >= 0 && sIdx < len(orig.Sections) {
		nextFus := cloneFuselageSpec(orig)
		nextFus.Sections[sIdx] = finalSec
		newActive := nextFus.SortSections(sIdx)
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("sculpt-sta-%d-%d", fIdx, sIdx),
			Desc:  fmt.Sprintf("Sculpt %s station %d", orig.Name, sIdx+1),
			Paths: []string{"geometry.fuselages"},
			DoFn: func(m *model.AircraftModel) error {
				if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(nextFus)
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
				}
				return nil
			},
		}
		if err := p.ctrl.CommitEditInteractive(cmd); err == nil && newActive >= 0 {
			p.ctrl.ActiveStation = newActive
		}
	}
}

func editFuselageStationSorted(ctrl *app.Controller, fIdx, sIdx int, field string, mut func(*model.FuselageSection)) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || sIdx < 0 || sIdx >= len(cur.Geometry.Fuselages[fIdx].Sections) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	mut(&updated.Sections[sIdx])
	newActive := updated.SortSections(sIdx)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-sta-%d-%d-%s", fIdx, sIdx, field),
		Desc:  fmt.Sprintf("Edit %s station %d %s", orig.Name, sIdx+1, field),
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
	if err := ctrl.CommitEditInteractive(cmd); err == nil && newActive >= 0 {
		ctrl.ActiveStation = newActive
	}
}

func cloneFuselageSection(s model.FuselageSection) model.FuselageSection {
	cp := s
	if len(s.ContourYZ) > 0 {
		cp.ContourYZ = append([][2]float64(nil), s.ContourYZ...)
	}
	return cp
}

func loopEditorContourPoints(sec model.FuselageSection, open bool, startDeg, endDeg float64) [][2]float64 {
	if len(sec.ContourYZ) >= 3 {
		return sec.ContourYZ
	}
	pts := make([][2]float64, loopEditorVertexCount)
	if open {
		startRad := startDeg * math.Pi / 180.0
		endRad := endDeg * math.Pi / 180.0
		for i := 0; i < loopEditorVertexCount; i++ {
			frac := float64(i) / float64(loopEditorVertexCount-1)
			th := startRad + frac*(endRad-startRad)
			y, z := scene.EvaluateFuselageSectionPoint(sec, th)
			pts[i] = [2]float64{y, z}
		}
		return pts
	}
	for i := 0; i < loopEditorVertexCount; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(loopEditorVertexCount)
		y, z := scene.EvaluateFuselageSectionPoint(sec, th)
		pts[i] = [2]float64{y, z}
	}
	return pts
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

type contourMirrorPartners struct {
	xIdx      int
	yIdx      int
	xyIdx     int
	isCenterY bool
	isCenterZ bool
}

func stationEndLabel(sIdx, nSta int) string {
	if nSta <= 1 || sIdx <= 0 {
		return "NOSE"
	}
	if sIdx >= nSta-1 {
		return "AFT"
	}
	return "MID"
}

func captureContourMirrorPartners(pts [][2]float64, idx int) contourMirrorPartners {
	p := contourMirrorPartners{xIdx: -1, yIdx: -1, xyIdx: -1}
	if idx < 0 || idx >= len(pts) {
		return p
	}
	maxHalf := 0.08
	for _, pt := range pts {
		maxHalf = math.Max(maxHalf, math.Max(math.Abs(pt[0]), math.Abs(pt[1])))
	}
	tol := math.Max(0.15, 0.25*maxHalf)
	origY, origZ := pts[idx][0], pts[idx][1]
	p.isCenterY = math.Abs(origY) <= 1e-3
	p.isCenterZ = math.Abs(origZ) <= 1e-3
	if !p.isCenterY {
		p.xIdx = findMirrorContourIdxTol(pts, idx, -origY, origZ, tol)
	}
	if !p.isCenterZ {
		p.yIdx = findMirrorContourIdxTol(pts, idx, origY, -origZ, tol)
	}
	if !p.isCenterY && !p.isCenterZ {
		xy := findMirrorContourIdxTol(pts, idx, -origY, -origZ, tol)
		if xy >= 0 && xy != p.xIdx && xy != p.yIdx {
			p.xyIdx = xy
		}
	}
	return p
}

// applyFreeformVertexDrag materializes sec.ContourYZ if needed, moves vertex idx
// (and its geometrically matched X/Y mirrored counterparts when enabled), and updates Width/Height bounds.
func applyFreeformVertexDrag(sec model.FuselageSection, open bool, startDeg, endDeg float64, idx int, yM, zM float64, xMirror, yMirror bool) model.FuselageSection {
	return applyFreeformVertexDragWithPartners(sec, open, startDeg, endDeg, idx, yM, zM, xMirror, yMirror, nil)
}

func applyFreeformVertexDragWithPartners(sec model.FuselageSection, open bool, startDeg, endDeg float64, idx int, yM, zM float64, xMirror, yMirror bool, partners *contourMirrorPartners) model.FuselageSection {
	out := cloneFuselageSection(sec)
	if len(out.ContourYZ) < 3 {
		out.ContourYZ = loopEditorContourPoints(sec, open, startDeg, endDeg)
	}
	n := len(out.ContourYZ)
	if idx < 0 || idx >= n {
		return out
	}

	var mp contourMirrorPartners
	if partners != nil {
		mp = *partners
	} else {
		mp = captureContourMirrorPartners(out.ContourYZ, idx)
	}

	yM = clampF64(yM, -2.5, 2.5)
	zM = clampF64(zM, -2.25, 2.25)

	// Keep centerline vertices locked to the symmetry plane only when mirrored.
	if xMirror && mp.isCenterY {
		yM = 0
	}
	if yMirror && mp.isCenterZ {
		zM = 0
	}

	out.ContourYZ[idx] = [2]float64{yM, zM}
	if xMirror && mp.xIdx >= 0 && mp.xIdx < n && mp.xIdx != idx {
		out.ContourYZ[mp.xIdx] = [2]float64{-yM, zM}
	}
	if yMirror && mp.yIdx >= 0 && mp.yIdx < n && mp.yIdx != idx {
		out.ContourYZ[mp.yIdx] = [2]float64{yM, -zM}
	}
	if xMirror && yMirror && mp.xyIdx >= 0 && mp.xyIdx < n && mp.xyIdx != idx && mp.xyIdx != mp.xIdx && mp.xyIdx != mp.yIdx {
		out.ContourYZ[mp.xyIdx] = [2]float64{-yM, -zM}
	}

	minY, maxY := out.ContourYZ[0][0], out.ContourYZ[0][0]
	minZ, maxZ := out.ContourYZ[0][1], out.ContourYZ[0][1]
	for _, pt := range out.ContourYZ[1:] {
		minY = math.Min(minY, pt[0])
		maxY = math.Max(maxY, pt[0])
		minZ = math.Min(minZ, pt[1])
		maxZ = math.Max(maxZ, pt[1])
	}
	out.Width = clampF64(maxY-minY, 0.08, 5.0)
	out.Height = clampF64(maxZ-minZ, 0.08, 4.5)
	return out
}

func findMirrorContourIdx(pts [][2]float64, skipIdx int, targetY, targetZ float64) int {
	return findMirrorContourIdxTol(pts, skipIdx, targetY, targetZ, 0.25)
}

func findMirrorContourIdxTol(pts [][2]float64, skipIdx int, targetY, targetZ, tol float64) int {
	best := -1
	bestD := tol
	for i, pt := range pts {
		if i == skipIdx {
			continue
		}
		d := math.Hypot(pt[0]-targetY, pt[1]-targetZ)
		if d < bestD {
			bestD = d
			best = i
		}
	}
	return best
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
		gap := orig.Sections[sIdx+1].StationX - sec.StationX
		if gap < 0.005 {
			return
		}
		dx = math.Min(dx, gap*0.45)
	}
	dup := cloneFuselageSection(sec)
	dup.StationX = sec.StationX + dx
	updated.Sections = append(updated.Sections[:sIdx+1], append([]model.FuselageSection{dup}, updated.Sections[sIdx+1:]...)...)
	newActive := updated.SortSections(sIdx + 1)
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
	if err := ctrl.CommitEditInteractive(cmd); err == nil && newActive >= 0 {
		ctrl.ActiveStation = newActive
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
		ext := cloneFuselageSection(nose)
		ext.StationX = nose.StationX - 0.75
		ext.Width = math.Max(0.12, nose.Width*0.75)
		ext.Height = math.Max(0.12, nose.Height*0.75)
		for i := range ext.ContourYZ {
			ext.ContourYZ[i][0] *= 0.75
			ext.ContourYZ[i][1] *= 0.75
		}
		updated.Sections = append([]model.FuselageSection{ext}, updated.Sections...)
	} else {
		tail := updated.Sections[len(updated.Sections)-1]
		ext := cloneFuselageSection(tail)
		ext.StationX = tail.StationX + 0.85
		ext.Width = math.Max(0.18, tail.Width*0.92)
		ext.Height = math.Max(0.18, tail.Height*0.92)
		for i := range ext.ContourYZ {
			ext.ContourYZ[i][0] *= 0.92
			ext.ContourYZ[i][1] *= 0.92
		}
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
