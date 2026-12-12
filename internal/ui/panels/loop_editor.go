package panels

import (
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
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

func (p *LoopEditorPanel) Title() string { return "Cross-section Editor" }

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
