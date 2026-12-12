package panels

import (
	"fmt"
	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"math"
	"strings"
)

// BlueprintSheetPanel renders Mode 5 Blueprint Studio live pkg/blueprint/vector.SheetDocument
// with a flat CAD drafting toolbar over an edge-to-edge GPU-vector ASME drawing canvas.
type BlueprintSheetPanel struct {
	ctrl             *app.Controller
	btnBack          widget.Clickable
	btnPrev          widget.Clickable
	btnNext          widget.Clickable
	btnZoomFit       widget.Clickable
	btnZoom100       widget.Clickable
	btnZoomOut       widget.Clickable
	btnZoomIn        widget.Clickable
	btnOML           widget.Clickable
	btnDims          widget.Clickable
	btnChrome        widget.Clickable
	btnStruct        widget.Clickable
	btnExportSVG     widget.Clickable
	btnExportHTMLZip widget.Clickable

	zoom         float64
	panX         float64
	panY         float64
	canvasTag    int
	panning      bool
	pressPos     f32.Point
	lastPos      f32.Point
	dragMoved    bool
	hasHover     bool
	hoverHitIdx  int
	exportStatus string

	partList   widget.List
	partClicks []widget.Clickable

	showOML    bool
	showDims   bool
	showChrome bool
	showStruct bool
}

func (p *BlueprintSheetPanel) ID() dock.PanelID { return "blueprint_sheet" }

func (p *BlueprintSheetPanel) Title() string { return "Blueprint Studio (Live ASME Y14.5 Sheet)" }

// SetZoom sets the blueprint viewport zoom factor clamped to [0.25, 16.0].
func (p *BlueprintSheetPanel) SetZoom(z float64) {
	p.zoom = clampF64(z, 0.25, 16.0)
}

func (p *BlueprintSheetPanel) layerVisible(layer standards.LayerID) bool {
	s := strings.ToUpper(string(layer))
	switch {
	case strings.Contains(s, "BORDER"), strings.Contains(s, "TITLE"), strings.Contains(s, "NOTE"):
		return p.showChrome
	case strings.Contains(s, "DIM"), strings.Contains(s, "GDT"), strings.Contains(s, "ANNO"), strings.Contains(s, "CALLOUT"):
		return p.showDims
	case strings.Contains(s, "CENTER"), strings.Contains(s, "STRUCT"), strings.Contains(s, "SPAR"), strings.Contains(s, "RIB"), strings.Contains(s, "FASTENER"), strings.Contains(s, "SECTION"), strings.Contains(s, "HIDDEN"):
		return p.showStruct
	default:
		return p.showOML
	}
}

func (p *BlueprintSheetPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.zoom <= 0 {
		p.zoom = 1.0
	}
	bp := &p.ctrl.LiveBlueprint
	sheetCounter := "0/0"
	sheetTitleText := ""
	var activeSheet *vector.SheetDocument
	if len(bp.Sheets) > 0 && bp.ActiveSheet < len(bp.Sheets) {
		activeSheet = bp.Sheets[bp.ActiveSheet]
		sheetCounter = fmt.Sprintf("Sheet %d/%d", bp.ActiveSheet+1, len(bp.Sheets))
		title := strings.TrimSpace(activeSheet.TitleBlock.DrawingTitle)
		if title == "" {
			title = strings.TrimSpace(activeSheet.SheetID)
		}
		sheetTitleText = title
	}

	// Global Escape key returns immediately from any per-part ISO blueprint to Sheet 1 (General Arrangement).
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press && bp.ActiveSheet != 0 && len(bp.Sheets) > 0 {
			bp.ActiveSheet = 0
			p.zoom = 1.0
			p.panX = 0
			p.panY = 0
			p.hasHover = false
			p.exportStatus = ""
			p.ctrl.MarkDirty(app.DirtyLayout)
		}
	}

	statusTxt := sheetTitleText
	if p.hasHover && activeSheet != nil && p.hoverHitIdx >= 0 && p.hoverHitIdx < len(activeSheet.PartHitRegions) {
		hr := activeSheet.PartHitRegions[p.hoverHitIdx]
		statusTxt = fmt.Sprintf("Click -> ISO Blueprint: %s (%s)", hr.PartName, hr.PartNumber)
	} else if p.exportStatus != "" {
		statusTxt = p.exportStatus
	}

	toolbarChildren := make([]layout.FlexChild, 0, 22)
	if bp.ActiveSheet > 0 {
		toolbarChildren = append(toolbarChildren,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnBack, "<- Back (Esc)", true, func() {
						bp.ActiveSheet = 0
						p.zoom = 1.0
						p.panX = 0
						p.panY = 0
						p.hasHover = false
						p.exportStatus = ""
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			}),
		)
	}
	toolbarChildren = append(toolbarChildren,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.ToolButton(gtx, th, &p.btnPrev, "<", false, func() {
				if bp.ActiveSheet > 0 {
					bp.ActiveSheet--
					p.hasHover = false
					p.exportStatus = ""
					p.ctrl.MarkDirty(app.DirtyLayout)
				}
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(24))
			cgtx := gtx
			cgtx.Constraints.Min = image.Pt(gtx.Dp(unit.Dp(74)), h)
			cgtx.Constraints.Max.Y = h
			return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, sheetCounter)
					lbl.TextSize = unit.Sp(12)
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.ToolButton(gtx, th, &p.btnNext, ">", false, func() {
				if bp.ActiveSheet+1 < len(bp.Sheets) {
					bp.ActiveSheet++
					p.hasHover = false
					p.exportStatus = ""
					p.ctrl.MarkDirty(app.DirtyLayout)
				}
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnZoomFit, "Fit", false, func() {
					p.zoom = 1.0
					p.panX = 0
					p.panY = 0
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnZoom100, "100%", math.Abs(p.zoom-1.0) < 0.01 && p.panX == 0 && p.panY == 0, func() {
					p.zoom = 1.0
					p.panX = 0
					p.panY = 0
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnZoomOut, "-", false, func() {
					p.zoom = clampF64(p.zoom*0.8, 0.25, 16.0)
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(24))
			cgtx := gtx
			cgtx.Constraints.Min = image.Pt(gtx.Dp(unit.Dp(44)), h)
			cgtx.Constraints.Max.Y = h
			return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, fmt.Sprintf("%.0f%%", p.zoom*100))
					lbl.TextSize = unit.Sp(12)
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.ToolButton(gtx, th, &p.btnZoomIn, "+", false, func() {
				p.zoom = clampF64(p.zoom*1.25, 0.25, 16.0)
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnOML, "OML", p.showOML, func() {
					p.showOML = !p.showOML
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnDims, "Dims", p.showDims, func() {
					p.showDims = !p.showDims
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnChrome, "Title", p.showChrome, func() {
					p.showChrome = !p.showChrome
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.ToolButton(gtx, th, &p.btnStruct, "Struct", p.showStruct, func() {
				p.showStruct = !p.showStruct
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnExportSVG, "SVG", false, func() {
					if activeSheet != nil {
						p.exportActiveSheetSVG(activeSheet)
						p.ctrl.MarkDirty(app.DirtyLayout)
					}
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.ToolButton(gtx, th, &p.btnExportHTMLZip, "HTML+SVG ZIP", false, func() {
				p.exportInteractiveBlueprintZip()
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if statusTxt == "" {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				h := gtx.Dp(unit.Dp(24))
				cgtx := gtx
				cgtx.Constraints.Min = image.Pt(0, h)
				cgtx.Constraints.Max.Y = h
				return layout.W.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, statusTxt)
					lbl.TextSize = unit.Sp(12)
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextMuted
					return lbl.Layout(gtx)
				})
			})
		}),
	)

	showIndex := len(bp.Sheets) > 1 && gtx.Constraints.Max.X >= gtx.Dp(unit.Dp(740))

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return flatToolbar(gtx, th, 30, toolbarChildren...)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if !showIndex {
				return p.layoutBlueprintCanvas(gtx, th, bp, activeSheet)
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return p.layoutBlueprintCanvas(gtx, th, bp, activeSheet)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := gtx.Dp(unit.Dp(1))
					if w < 1 {
						w = 1
					}
					sz := image.Pt(w, gtx.Constraints.Max.Y)
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
					return layout.Dimensions{Size: sz}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					idxW := gtx.Dp(unit.Dp(224))
					cgtx := gtx
					cgtx.Constraints.Min = image.Pt(idxW, gtx.Constraints.Max.Y)
					cgtx.Constraints.Max = image.Pt(idxW, gtx.Constraints.Max.Y)
					return p.layoutPartIndexSidebar(cgtx, th, bp)
				}),
			)
		}),
	)
}

func (p *BlueprintSheetPanel) layoutPartIndexSidebar(gtx layout.Context, th *theme.Theme, bp *app.LiveBlueprintState) layout.Dimensions {
	sz := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: sz}.Op())

	if len(p.partClicks) < len(bp.Sheets) {
		p.partClicks = make([]widget.Clickable, len(bp.Sheets))
	}
	p.partList.Axis = layout.Vertical

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, fmt.Sprintf("ISO Blueprints (%d)", len(bp.Sheets)), nil)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.partList.Layout(gtx, len(bp.Sheets), func(gtx layout.Context, i int) layout.Dimensions {
				sh := bp.Sheets[i]
				if sh == nil {
					return layout.Dimensions{}
				}
				active := bp.ActiveSheet == i
				click := &p.partClicks[i]
				for click.Clicked(gtx) {
					bp.ActiveSheet = i
					p.zoom = 1.0
					p.panX = 0
					p.panY = 0
					p.hasHover = false
					p.exportStatus = ""
					p.ctrl.MarkDirty(app.DirtyLayout)
				}
				return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					rowH := gtx.Dp(unit.Dp(36))
					cgtx := gtx
					cgtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, rowH)
					cgtx.Constraints.Max = image.Pt(gtx.Constraints.Max.X, rowH)
					if active {
						paint.FillShape(cgtx.Ops, th.Pal.BgSelection, clip.Rect{Max: cgtx.Constraints.Max}.Op())
						paint.FillShape(cgtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(gtx.Dp(unit.Dp(2)), rowH)}.Op())
					}
					// Bottom 1px hairline separator.
					paint.FillShape(cgtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, rowH-1), Max: image.Pt(cgtx.Constraints.Max.X, rowH)}.Op())

					title := strings.TrimSpace(sh.TitleBlock.DrawingTitle)
					title = strings.TrimPrefix(title, "PART PLAN - ")
					title = strings.TrimPrefix(title, "ISO PART BLUEPRINT - ")
					if title == "" {
						title = sh.SheetID
					}
					sub := fmt.Sprintf("%02d · %s · %s", i+1, sh.TitleBlock.PartNumber, sh.TitleBlock.ScaleLabel)

					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, title)
								lbl.TextSize = unit.Sp(11.5)
								lbl.MaxLines = 1
								lbl.Color = th.Pal.TextPrimary
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, sub)
								lbl.TextSize = unit.Sp(10)
								lbl.MaxLines = 1
								lbl.Color = th.Pal.TextMuted
								return lbl.Layout(gtx)
							}),
						)
					})
				})
			})
		}),
	)
}
