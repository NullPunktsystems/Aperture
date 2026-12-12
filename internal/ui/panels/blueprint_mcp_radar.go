package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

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
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/isar"
	bpbridge "github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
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
func (p *BlueprintSheetPanel) Title() string    { return "Blueprint Studio (Live ASME Y14.5 Sheet)" }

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

func (p *BlueprintSheetPanel) layoutBlueprintCanvas(gtx layout.Context, th *theme.Theme, bp *app.LiveBlueprintState, activeSheet *vector.SheetDocument) layout.Dimensions {
	sz := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
	if activeSheet == nil || sz.X < 40 || sz.Y < 40 {
		return layout.Dimensions{Size: sz}
	}
	sh := activeSheet
	sw := math.Max(sh.Spec.WidthMM, 100.0)
	shH := math.Max(sh.Spec.HeightMM, 100.0)
	pad := 6.0
	baseScale := math.Min((float64(sz.X)-2*pad)/sw, (float64(sz.Y)-2*pad)/shH)

	scale := baseScale * p.zoom
	ox := (float64(sz.X)-sw*scale)*0.5 + p.panX
	oy := (float64(sz.Y)-shH*scale)*0.5 + p.panY

	findHitAt := func(pos f32.Point) int {
		if len(sh.PartHitRegions) == 0 || scale <= 0 {
			return -1
		}
		xMM := (float64(pos.X) - ox) / scale
		yMM := shH - (float64(pos.Y)-oy)/scale
		bestIdx := -1
		bestArea := math.Inf(1)
		for i, hr := range sh.PartHitRegions {
			b := hr.BoundsMM
			if xMM >= b.MinX && xMM <= b.MaxX && yMM >= b.MinY && yMM <= b.MaxY {
				area := (b.MaxX - b.MinX) * (b.MaxY - b.MinY)
				if area < bestArea {
					bestArea = area
					bestIdx = i
				}
			}
		}
		return bestIdx
	}

	viewClip := clip.Rect{Max: sz}.Push(gtx.Ops)
	event.Op(gtx.Ops, &p.canvasTag)
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  &p.canvasTag,
			Kinds:   pointer.Press | pointer.Move | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll,
			ScrollX: pointer.ScrollRange{Min: -10000, Max: 10000},
			ScrollY: pointer.ScrollRange{Min: -10000, Max: 10000},
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Move:
			idx := findHitAt(pe.Position)
			wantHover := idx >= 0
			if wantHover != p.hasHover || (wantHover && idx != p.hoverHitIdx) {
				p.hasHover = wantHover
				p.hoverHitIdx = idx
				p.ctrl.MarkDirty(app.DirtyLayout)
			}
		case pointer.Press:
			if pe.Buttons.Contain(pointer.ButtonPrimary) || pe.Buttons.Contain(pointer.ButtonTertiary) {
				p.panning = true
				p.pressPos = pe.Position
				p.lastPos = pe.Position
				p.dragMoved = false
			}
		case pointer.Drag:
			if p.panning {
				dx := float64(pe.Position.X - p.lastPos.X)
				dy := float64(pe.Position.Y - p.lastPos.Y)
				p.panX += dx
				p.panY += dy
				p.lastPos = pe.Position
				if math.Hypot(float64(pe.Position.X-p.pressPos.X), float64(pe.Position.Y-p.pressPos.Y)) > 5.0 {
					p.dragMoved = true
				}
				p.ctrl.MarkDirty(app.DirtyLayout)
			}
		case pointer.Release:
			if p.panning && !p.dragMoved {
				if hitIdx := findHitAt(pe.Position); hitIdx >= 0 && hitIdx < len(sh.PartHitRegions) {
					targetID := sh.PartHitRegions[hitIdx].TargetSheetID
					for si, cand := range bp.Sheets {
						if cand != nil && cand.SheetID == targetID {
							bp.ActiveSheet = si
							p.zoom = 1.0
							p.panX = 0
							p.panY = 0
							p.hasHover = false
							p.exportStatus = ""
							p.ctrl.MarkDirty(app.DirtyLayout)
							break
						}
					}
				}
			}
			p.panning = false
		case pointer.Cancel:
			p.panning = false
		case pointer.Scroll:
			dy := float64(pe.Scroll.Y)
			if dy != 0 {
				oldZoom := p.zoom
				newZoom := clampF64(oldZoom*math.Exp(-dy*0.0025), 0.25, 16.0)
				if newZoom != oldZoom {
					oldScale := baseScale * oldZoom
					newScale := baseScale * newZoom
					oldOx := (float64(sz.X)-sw*oldScale)*0.5 + p.panX
					oldOy := (float64(sz.Y)-shH*oldScale)*0.5 + p.panY
					uMM := (float64(pe.Position.X) - oldOx) / oldScale
					vMM := (float64(pe.Position.Y) - oldOy) / oldScale
					p.zoom = newZoom
					p.panX = float64(pe.Position.X) - uMM*newScale - (float64(sz.X)-sw*newScale)*0.5
					p.panY = float64(pe.Position.Y) - vMM*newScale - (float64(sz.Y)-shH*newScale)*0.5
					p.ctrl.MarkDirty(app.DirtyLayout)
				}
			}
		}
	}

	scale = baseScale * p.zoom
	ox = (float64(sz.X)-sw*scale)*0.5 + p.panX
	oy = (float64(sz.Y)-shH*scale)*0.5 + p.panY
	toPt := func(xMM, yMM float64) f32.Point {
		return f32.Pt(float32(ox+xMM*scale), float32(oy+(shH-yMM)*scale))
	}

	// Draw sheet paper background rectangle (crisp white in Light theme, deep drafting slate in Dark theme).
	p0 := toPt(0, shH)
	p1 := toPt(sw, 0)
	paperRect := image.Rect(int(p0.X), int(p0.Y), int(p1.X), int(p1.Y))
	paperCol := th.Pal.BgPanel
	if !th.Dark {
		paperCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	}
	paint.FillShape(gtx.Ops, paperCol, clip.Rect(paperRect).Op())

	// Highlight hovered clickable part region on Sheet 1.
	if p.hasHover && p.hoverHitIdx >= 0 && p.hoverHitIdx < len(sh.PartHitRegions) {
		b := sh.PartHitRegions[p.hoverHitIdx].BoundsMM
		hp0 := toPt(b.MinX, b.MaxY)
		hp1 := toPt(b.MaxX, b.MinY)
		hrRect := image.Rect(int(hp0.X), int(hp0.Y), int(hp1.X), int(hp1.Y))
		hoverFill := th.Pal.AccentPrimary
		hoverFill.A = 0x28
		hoverStroke := th.Pal.AccentPrimary
		hoverStroke.A = 0xE0
		paint.FillShape(gtx.Ops, hoverFill, clip.Rect(hrRect).Op())
		var hcp clip.Path
		hcp.Begin(gtx.Ops)
		hcp.MoveTo(f32.Pt(hp0.X, hp0.Y))
		hcp.LineTo(f32.Pt(hp1.X, hp0.Y))
		hcp.LineTo(f32.Pt(hp1.X, hp1.Y))
		hcp.LineTo(f32.Pt(hp0.X, hp1.Y))
		hcp.Close()
		paint.FillShape(gtx.Ops, hoverStroke, clip.Stroke{Path: hcp.End(), Width: 1.5}.Op())
	}

	// Collect unique visible layers first, then stroke/fill per layer sequentially.
	layerSeen := make(map[standards.LayerID]bool)
	layerOrder := make([]standards.LayerID, 0, 12)
	addLayer := func(lid standards.LayerID) {
		if !layerSeen[lid] && p.layerVisible(lid) {
			layerSeen[lid] = true
			layerOrder = append(layerOrder, lid)
		}
	}
	for _, ln := range sh.Lines {
		addLayer(ln.Layer)
	}
	for _, pl := range sh.Polylines {
		addLayer(pl.Layer)
	}
	for _, c := range sh.Circles {
		addLayer(c.Layer)
	}
	for _, a := range sh.Arcs {
		addLayer(a.Layer)
	}
	for _, bz := range sh.Beziers {
		addLayer(bz.Layer)
	}
	for _, tx := range sh.Texts {
		addLayer(tx.Layer)
	}

	for _, lid := range layerOrder {
		st := standards.StyleForLayer(lid)
		col := layerColor(st, th)
		widthMM, dashMM := blueprintLayerStrokeSpec(st)
		var dashPx []float32
		if len(dashMM) > 0 {
			dashPx = make([]float32, len(dashMM))
			for i, d := range dashMM {
				px := float32(d * scale)
				minPx := float32(2.2)
				if i%2 == 1 {
					minPx = 1.6
				}
				if px < minPx {
					px = minPx
				}
				dashPx[i] = px
			}
		}

		// 1. Render filled polygons first (arrowheads, CG target quadrants, graphic scale bar blocks).
		var fillPath clip.Path
		fillPath.Begin(gtx.Ops)
		hasFill := false
		for _, pl := range sh.Polylines {
			if pl.Layer != lid || !pl.Filled || len(pl.Points) < 3 {
				continue
			}
			fillPath.MoveTo(toPt(pl.Points[0].X, pl.Points[0].Y))
			for _, pt := range pl.Points[1:] {
				fillPath.LineTo(toPt(pt.X, pt.Y))
			}
			fillPath.Close()
			hasFill = true
		}
		if hasFill {
			paint.FillShape(gtx.Ops, col, clip.Outline{Path: fillPath.End()}.Op())
		} else {
			_ = fillPath.End()
		}

		// 2. Render stroked geometry (with real dashed / dash-dot patterns when configured).
		var cp clip.Path
		cp.Begin(gtx.Ops)
		hasSeg := false
		for _, ln := range sh.Lines {
			if ln.Layer != lid {
				continue
			}
			addStyledSegment(&cp, toPt(ln.A.X, ln.A.Y), toPt(ln.B.X, ln.B.Y), dashPx)
			hasSeg = true
		}
		for _, pl := range sh.Polylines {
			if pl.Layer != lid || pl.Filled || len(pl.Points) < 2 {
				continue
			}
			if len(dashPx) > 0 {
				for i := 0; i < len(pl.Points)-1; i++ {
					addStyledSegment(&cp, toPt(pl.Points[i].X, pl.Points[i].Y), toPt(pl.Points[i+1].X, pl.Points[i+1].Y), dashPx)
				}
				if pl.Closed {
					addStyledSegment(&cp, toPt(pl.Points[len(pl.Points)-1].X, pl.Points[len(pl.Points)-1].Y), toPt(pl.Points[0].X, pl.Points[0].Y), dashPx)
				}
			} else {
				cp.MoveTo(toPt(pl.Points[0].X, pl.Points[0].Y))
				for _, pt := range pl.Points[1:] {
					cp.LineTo(toPt(pt.X, pt.Y))
				}
				if pl.Closed {
					cp.Close()
				}
			}
			hasSeg = true
		}
		for _, c := range sh.Circles {
			if c.Layer != lid || c.Radius <= 0 {
				continue
			}
			segs := clampInt(int(math.Ceil(math.Max(32, c.Radius*scale*0.6))), 32, 256)
			for i := 0; i <= segs; i++ {
				ang := float64(i) * 2.0 * math.Pi / float64(segs)
				pt := toPt(c.Center.X+c.Radius*math.Cos(ang), c.Center.Y+c.Radius*math.Sin(ang))
				if i == 0 {
					cp.MoveTo(pt)
				} else {
					cp.LineTo(pt)
				}
			}
			cp.Close()
			hasSeg = true
		}
		for _, a := range sh.Arcs {
			if a.Layer != lid || a.Radius <= 0 {
				continue
			}
			sweep := a.EndRad - a.StartRad
			segs := clampInt(int(math.Ceil(math.Max(20, math.Abs(sweep)*a.Radius*scale*0.18))), 20, 192)
			for i := 0; i <= segs; i++ {
				ang := a.StartRad + sweep*float64(i)/float64(segs)
				pt := toPt(a.Center.X+a.Radius*math.Cos(ang), a.Center.Y+a.Radius*math.Sin(ang))
				if i == 0 {
					cp.MoveTo(pt)
				} else {
					cp.LineTo(pt)
				}
			}
			hasSeg = true
		}
		for _, bz := range sh.Beziers {
			if bz.Layer != lid {
				continue
			}
			cp.MoveTo(toPt(bz.P0.X, bz.P0.Y))
			cp.CubeTo(toPt(bz.P1.X, bz.P1.Y), toPt(bz.P2.X, bz.P2.Y), toPt(bz.P3.X, bz.P3.Y))
			hasSeg = true
		}
		if hasSeg {
			wPx := float32(clampF64(widthMM*scale*1.55, 0.80, 4.8))
			if lid == standards.LayerOMLVisible {
				wPx = float32(clampF64(widthMM*scale*1.90, 1.75, 5.2))
			} else if lid == standards.LayerIMLVisible || lid == standards.LayerTitleBlock {
				wPx = float32(clampF64(widthMM*scale*1.45, 1.05, 3.2))
			}
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: cp.End(), Width: wPx}.Op())
		} else {
			_ = cp.End()
		}

		// 3. Render sheet Texts crisply: use native antialiased Gio typography for horizontal
		// legible labels (>= 5.5 px) and a dedicated proportional thin-stroke pass for rotated
		// or tiny annotations so text never blurs or blobs at Fit (100%) or zoomed (200-800%).
		for _, tx := range sh.Texts {
			if tx.Layer != lid || tx.Content == "" {
				continue
			}
			hPx := tx.HeightMM * scale
			if hPx < 1.5 {
				continue
			}
			if math.Abs(tx.AngleRad) < 1e-4 && hPx >= 5.5 && th != nil && th.Mat != nil && th.Mat.Shaper != nil {
				pt := toPt(tx.Pos.X, tx.Pos.Y)
				pxPerSp := float64(gtx.Metric.PxPerSp)
				if pxPerSp <= 0 {
					pxPerSp = 1.0
				}
				spSize := float32(clampF64((hPx*1.16)/pxPerSp, 4.5, 96.0))
				macro := op.Record(gtx.Ops)
				tgtx := gtx
				tgtx.Constraints.Min = image.Pt(0, 0)
				tgtx.Constraints.Max = image.Pt(10000, int(math.Ceil(hPx*2.4))+6)
				lbl := material.Body2(th.Mat, tx.Content)
				lbl.Font.Typeface = "monospace"
				lbl.Font.Weight = font.Medium
				lbl.TextSize = unit.Sp(spSize)
				lbl.MaxLines = 1
				lbl.Color = col
				dims := lbl.Layout(tgtx)
				call := macro.Stop()

				drawX := pt.X
				switch tx.Align {
				case vector.AlignCenter:
					drawX -= float32(dims.Size.X) * 0.5
				case vector.AlignRight:
					drawX -= float32(dims.Size.X)
				}
				drawY := pt.Y - float32(dims.Size.Y-dims.Baseline)
				if drawX+float32(dims.Size.X) < -8 || drawX > float32(sz.X)+8 ||
					drawY+float32(dims.Size.Y) < -8 || drawY > float32(sz.Y)+8 {
					continue
				}
				off := op.Offset(image.Pt(int(math.Round(float64(drawX))), int(math.Round(float64(drawY))))).Push(gtx.Ops)
				call.Add(gtx.Ops)
				off.Pop()
				continue
			}

			// Dedicated crisp thin vector-stroke pass for rotated dimensions & tiny text.
			var tp clip.Path
			tp.Begin(gtx.Ops)
			hasTxtSeg := false
			for _, poly := range vector.StrokeText(tx) {
				if len(poly) < 2 {
					continue
				}
				tp.MoveTo(toPt(poly[0].X, poly[0].Y))
				for _, pt := range poly[1:] {
					tp.LineTo(toPt(pt.X, pt.Y))
				}
				hasTxtSeg = true
			}
			if hasTxtSeg {
				twPx := float32(clampF64(hPx*0.11, 0.72, 2.1))
				paint.FillShape(gtx.Ops, col, clip.Stroke{Path: tp.End(), Width: twPx}.Op())
			} else {
				_ = tp.End()
			}
		}
	}

	viewClip.Pop()
	return layout.Dimensions{Size: sz}
}

func blueprintLayerStrokeSpec(st standards.LayerStyle) (float64, []float64) {
	switch st.ID {
	case standards.LayerOMLVisible:
		return 0.70, nil
	case standards.LayerIMLVisible:
		return 0.35, nil
	case standards.LayerHidden:
		return 0.20, []float64{3.0, 1.5}
	case standards.LayerCenterline:
		return 0.18, []float64{10.0, 1.5, 2.0, 1.5}
	case standards.LayerSectionCut:
		return 0.45, []float64{12.0, 2.0, 2.0, 2.0}
	case standards.LayerDimGDT:
		return 0.22, nil
	case standards.LayerHatch:
		return 0.18, nil
	case standards.LayerTitleBlock:
		return 0.35, nil
	default:
		return st.WidthMM, st.DashMM
	}
}

func addStyledSegment(cp *clip.Path, a, b f32.Point, dashPx []float32) {
	if len(dashPx) == 0 {
		cp.MoveTo(a)
		cp.LineTo(b)
		return
	}
	dx := float64(b.X - a.X)
	dy := float64(b.Y - a.Y)
	dist := math.Hypot(dx, dy)
	if dist < 0.5 {
		return
	}
	ux, uy := dx/dist, dy/dist
	pos := 0.0
	idx := 0
	for pos < dist {
		seg := float64(dashPx[idx%len(dashPx)])
		next := math.Min(dist, pos+seg)
		if idx%2 == 0 {
			cp.MoveTo(f32.Pt(a.X+float32(ux*pos), a.Y+float32(uy*pos)))
			cp.LineTo(f32.Pt(a.X+float32(ux*next), a.Y+float32(uy*next)))
		}
		pos = next
		idx++
	}
}

func (p *BlueprintSheetPanel) exportInteractiveBlueprintZip() {
	if p.ctrl == nil {
		p.exportStatus = "No active aircraft model"
		return
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	if m == nil {
		p.exportStatus = "No active aircraft model"
		return
	}
	zipBytes, err := bpbridge.ExportInteractiveBlueprintZip(m, hw)
	if err != nil {
		p.exportStatus = fmt.Sprintf("HTML+SVG ZIP error: %v", err)
		return
	}
	outDir := os.TempDir()
	if p.ctrl.ProjectPath != "" {
		if dir := filepath.Dir(p.ctrl.ProjectPath); dir != "" && dir != "." {
			if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
				outDir = dir
			}
		}
	}
	name := fmt.Sprintf("aperture_%s_iso_blueprints.zip", sanitizeBlueprintSheetID(m.Meta.ID))
	outPath := filepath.Join(outDir, name)
	if err := os.WriteFile(outPath, zipBytes, 0o644); err != nil {
		p.exportStatus = fmt.Sprintf("ZIP write failed: %v", err)
		return
	}
	p.exportStatus = fmt.Sprintf("Exported %s (%d KB)", outPath, max(1, len(zipBytes)/1024))
}

func (p *BlueprintSheetPanel) exportActiveSheetSVG(sh *vector.SheetDocument) {
	svgBytes, err := vector.ExportSVG(sh)
	if err != nil {
		p.exportStatus = fmt.Sprintf("SVG error: %v", err)
		return
	}
	outDir := os.TempDir()
	if p.ctrl != nil && p.ctrl.ProjectPath != "" {
		if dir := filepath.Dir(p.ctrl.ProjectPath); dir != "" && dir != "." {
			if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
				outDir = dir
			}
		}
	}
	name := fmt.Sprintf("aperture_blueprint_%s.svg", sanitizeBlueprintSheetID(sh.SheetID))
	outPath := filepath.Join(outDir, name)
	if err := os.WriteFile(outPath, svgBytes, 0o644); err != nil {
		p.exportStatus = fmt.Sprintf("SVG write failed: %v", err)
		return
	}
	p.exportStatus = fmt.Sprintf("Exported %s (%d KB)", outPath, max(1, len(svgBytes)/1024))
}

func (p *BlueprintSheetPanel) exportAllSheetsSVG(sheets []*vector.SheetDocument) {
	if len(sheets) == 0 {
		p.exportStatus = "No sheets to export"
		return
	}
	baseDir := os.TempDir()
	if p.ctrl != nil && p.ctrl.ProjectPath != "" {
		if dir := filepath.Dir(p.ctrl.ProjectPath); dir != "" && dir != "." {
			if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
				baseDir = dir
			}
		}
	}
	targetDir := filepath.Join(baseDir, "aperture_blueprints_svg")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		p.exportStatus = fmt.Sprintf("SVG dir failed: %v", err)
		return
	}
	// Prune stale *.svg files before exporting fresh per-part plans.
	if entries, err := os.ReadDir(targetDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".svg") {
				_ = os.Remove(filepath.Join(targetDir, entry.Name()))
			}
		}
	}
	if p.ctrl != nil {
		if m, hw := p.ctrl.ModelAndHardwareSnapshot(); m != nil {
			written, err := bpbridge.ExportPartPlanSVGs(targetDir, m, hw)
			if err != nil {
				p.exportStatus = fmt.Sprintf("Part-plan SVG error: %v", err)
				return
			}
			p.exportStatus = fmt.Sprintf("Exported %d part-plan SVGs -> %s", len(written), targetDir)
			return
		}
	}
	exported := 0
	for i, sh := range sheets {
		if sh == nil {
			continue
		}
		svgBytes, err := vector.ExportSVG(sh)
		if err != nil {
			p.exportStatus = fmt.Sprintf("SVG error (sheet %d): %v", i+1, err)
			return
		}
		name := fmt.Sprintf("%02d_%s.svg", i+1, sanitizeBlueprintSheetID(sh.SheetID))
		if err := os.WriteFile(filepath.Join(targetDir, name), svgBytes, 0o644); err != nil {
			p.exportStatus = fmt.Sprintf("SVG write failed: %v", err)
			return
		}
		exported++
	}
	p.exportStatus = fmt.Sprintf("Exported %d SVGs -> %s", exported, targetDir)
}

func sanitizeBlueprintSheetID(id string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(id) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), "_")
	if res == "" {
		return "sheet"
	}
	return res
}

func layerColor(st standards.LayerStyle, th *theme.Theme) color.NRGBA {
	hexStr := st.ScreenHex
	if !th.Dark && st.PrintHex != "" {
		hexStr = st.PrintHex
	}
	hexStr = strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(hexStr) == 6 {
		if v, err := strconv.ParseUint(hexStr, 16, 32); err == nil {
			return color.NRGBA{
				R: uint8((v >> 16) & 0xFF),
				G: uint8((v >> 8) & 0xFF),
				B: uint8(v & 0xFF),
				A: 0xFF,
			}
		}
	}
	return th.Pal.TextPrimary
}

// BlueprintDFMPanel renders a unified ExportFormatBar driven by exports.json,
// Auto-Repair action, hairline summary rows, and a DenseGridTable of DFM findings.
type BlueprintDFMPanel struct {
	ctrl         *app.Controller
	exportClicks []widget.Clickable
	btnExport    widget.Clickable
	btnRepair    widget.Clickable
	list         widget.List
}

func (p *BlueprintDFMPanel) ID() dock.PanelID { return "blueprint_dfm" }
func (p *BlueprintDFMPanel) Title() string    { return "DFM Gate & TDP Export" }

func (p *BlueprintDFMPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	bp := p.ctrl.LiveBlueprint
	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
	narrow := panelW < 280

	hardBlocks, warns := 0, 0
	dfmRows := make([][]components.TableCell, 0, len(p.ctrl.DFMFindings))
	for _, f := range p.ctrl.DFMFindings {
		tone := components.ToneCaution
		sevLabel := "WARN"
		if f.Severity == "BLOCK" || f.Severity == "HARD_BLOCK" || f.Severity == "HARD_FAIL" {
			hardBlocks++
			tone = components.ToneCritical
			sevLabel = "BLOCK"
		} else {
			warns++
		}
		if narrow {
			dfmRows = append(dfmRows, []components.TableCell{
				{Text: sevLabel, IsBadge: true, Tone: tone},
				{Text: fmt.Sprintf("%s: %s", f.RuleID, f.Message)},
			})
		} else {
			dfmRows = append(dfmRows, []components.TableCell{
				{Text: sevLabel, IsBadge: true, Tone: tone},
				{Text: f.RuleID},
				{Text: fmt.Sprintf("%s: %s", f.PartName, f.Message)},
			})
		}
	}

	gateSummary := fmt.Sprintf("READY (%dB/%dW)", hardBlocks, warns)
	if hardBlocks > 0 {
		gateSummary = fmt.Sprintf("BLOCKED (%dB/%dW)", hardBlocks, warns)
	} else if warns > 0 {
		gateSummary = fmt.Sprintf("WARN (%dB/%dW)", hardBlocks, warns)
	}

	stdStr := "ASME Y14.5-2018"
	if m := p.ctrl.Store.Snapshot(); m.Manufacturing.Standard != "" {
		stdStr = m.Manufacturing.Standard
	}
	if !narrow {
		stdStr = "MIL-31000B / " + stdStr
	}

	exportLbl := "Export TDP .zip"
	if narrow {
		exportLbl = "Export TDP"
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "DFM Gate", gateSummary, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "TDP Size", fmt.Sprintf("%d KB (%d sh)", len(bp.TDPArchive)/1024, len(bp.Sheets)), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Standard", stdStr, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("DFM Findings (%d)", len(dfmRows)), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(dfmRows) == 0 {
				return textLinesPanel(gtx, th, []string{"Zero manufacturing blockers — ready for MIL-DTL-31000B TDP release."})
			}
			if narrow {
				return components.DenseGridTable(gtx, th,
					[]string{"Sev", "Finding"},
					[]float32{0.65, 2.35},
					dfmRows,
				)
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Sev", "Rule", "Finding"},
				[]float32{0.8, 1.0, 3.2},
				dfmRows,
			)
		},
	}

	var formats []schema.ExportFormatDef
	selectedExport := "tdp_zip"
	if p.ctrl != nil && p.ctrl.Runtime != nil {
		if p.ctrl.Runtime.Manifest != nil {
			formats = p.ctrl.Runtime.Manifest.Exports
		}
		if p.ctrl.Runtime.SelectedExportID != "" {
			selectedExport = p.ctrl.Runtime.SelectedExportID
		}
	}
	if len(p.exportClicks) < len(formats) {
		p.exportClicks = make([]widget.Clickable, len(formats))
	}

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return flatToolbar(gtx, th, 36,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if len(formats) == 0 {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnExport, exportLbl, true, func() {
								_, _ = p.ctrl.ExportTDPToTemp()
							})
						})
					}
					return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ExportFormatBar(
							gtx, th, formats, selectedExport, p.exportClicks, &p.btnExport,
							func(id string) {
								if p.ctrl != nil && p.ctrl.Runtime != nil {
									p.ctrl.Runtime.SelectedExportID = id
									p.ctrl.MarkDirty(app.DirtyLayout)
								}
							},
							func(f schema.ExportFormatDef) {
								if p.ctrl != nil && p.ctrl.Runtime != nil && p.ctrl.Runtime.Commands != nil && p.ctrl.Runtime.Commands.Dispatch(f.CommandID) {
									return
								}
								_, _ = p.ctrl.ExportFormatToTemp(f.ID)
							},
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnRepair, "Auto-Repair", false, func() {
						_ = p.ctrl.AutoRepairDFM()
					})
				}),
			)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
	)
}

// MCPReviewPanel renders Mode 6 AI/MCP live IPC status, tool namespaces diagnostics,
// sweep-opt ghost preview generator, and proposal/activity tables.
type MCPReviewPanel struct {
	ctrl           *app.Controller
	btnPreviewOpt  widget.Clickable
	btnAutoApprove widget.Clickable
	btnAccept      widget.Clickable
	btnReject      widget.Clickable
	list           widget.List
}

func (p *MCPReviewPanel) ID() dock.PanelID { return "mcp_review" }
func (p *MCPReviewPanel) Title() string    { return "AI / MCP Co-Engineer Review" }

func (p *MCPReviewPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	var pending *app.Proposal
	for i := len(p.ctrl.Proposals) - 1; i >= 0; i-- {
		if p.ctrl.Proposals[i].Status == app.ProposalPending {
			pending = p.ctrl.Proposals[i]
			break
		}
	}

	sockDisplay := p.ctrl.IPCSocketPath
	serverStatus := "ONLINE (JSON-RPC 2.0)"
	if sockDisplay == "" {
		sockDisplay = "(IPC socket inactive)"
		serverStatus = "STANDBY (Local Only)"
	}

	nsRows := [][]components.TableCell{
		{{Text: "geometry.*"}, {Text: "Parametric CAD & Airfoils"}, {Text: "18"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNeutral}},
		{{Text: "aero.*"}, {Text: "L0/L2 VLM & Polars"}, {Text: "14"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNeutral}},
		{{Text: "struct.*"}, {Text: "Wingbox, V-n, FSI, Thermal"}, {Text: "12"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNeutral}},
		{{Text: "flight.*"}, {Text: "6-DOF RK4, FBW, Eigenmodes"}, {Text: "14"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNeutral}},
		{{Text: "radar.*"}, {Text: "PO/SBR RCS, ISAR, BVR"}, {Text: "12"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNeutral}},
		{{Text: "blueprint.*"}, {Text: "ASME Sheets, DFM, TDP"}, {Text: "14"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNeutral}},
	}

	actRows := make([][]components.TableCell, 0, len(p.ctrl.Proposals)+10)
	for i := len(p.ctrl.Proposals) - 1; i >= 0; i-- {
		pr := p.ctrl.Proposals[i]
		tone := components.ToneNeutral
		if pr.Status == app.ProposalPending {
			tone = components.ToneCaution
		} else if pr.Status == app.ProposalAccepted {
			tone = components.ToneNeutral
		}
		actRows = append(actRows, []components.TableCell{
			{Text: pr.ID},
			{Text: pr.Rationale + " (" + pr.DeltaNote + ")"},
			{Text: strings.ToUpper(string(pr.Status)), IsBadge: true, Tone: tone},
		})
	}
	start := max(0, len(p.ctrl.Activity)-8)
	for i := len(p.ctrl.Activity) - 1; i >= start; i-- {
		a := p.ctrl.Activity[i]
		actRows = append(actRows, []components.TableCell{
			{Text: a.Time.Format("15:04:05")},
			{Text: a.Message},
			{Text: a.Source, IsBadge: true, Tone: components.ToneNeutral},
		})
	}

	var rows []layout.Widget
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Server", serverStatus, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Tools Live", "84 Tools (6 Namespaces)", true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "IPC Socket", sockDisplay, false)
		},
	)

	if pending != nil {
		pend := pending
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return components.DockHeader(gtx, th, "Pending 3D Ghost-Diff Proposal", func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &p.btnAccept, "Accept", true, func() {
									_ = p.ctrl.DecideProposal(pend.ID, true)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnReject, "Reject", false, func() {
								_ = p.ctrl.DecideProposal(pend.ID, false)
							})
						}),
					)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Proposal ID", pend.ID, false)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Rationale", pend.Rationale, true)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Delta", pend.DeltaNote, false)
			},
		)
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Live Tool Namespaces & Diagnostics", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Namespace", "Capability", "Tools", "State"},
				[]float32{0.95, 1.65, 0.5, 0.6},
				nsRows,
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Proposals & Activity Log", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(actRows) == 0 {
				return textLinesPanel(gtx, th, []string{"No MCP proposals or activity recorded yet."})
			}
			return components.DenseGridTable(gtx, th,
				[]string{"ID / Time", "Detail", "State"},
				[]float32{0.85, 2.2, 0.75},
				actRows,
			)
		},
	)

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "AI / MCP Co-Engineer Review", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnPreviewOpt, "Preview Sweep-Opt", true, func() {
								_, _ = p.ctrl.CreateSweepOptProposal()
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnAutoApprove, "Auto-Approve", p.ctrl.AutoApproveMCP, func() {
							p.ctrl.AutoApproveMCP = !p.ctrl.AutoApproveMCP
							p.ctrl.MarkDirty(app.DirtyMCP)
						})
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
	)
}

// RadarRCSPolarPanel renders Mode 7 flat 26dp Band/RAM toolbar directly above the live 360-deg RCS chart or 2D ISAR image.
type RadarRCSPolarPanel struct {
	ctrl            *app.Controller
	bandClicks      [6]widget.Clickable
	ramClicks       [4]widget.Clickable
	btnViewRCS      widget.Clickable
	btnViewISAR     widget.Clickable
	showISAR        bool
	cachedISARPtr   *isar.Image
	cachedISARScale int
	cachedISAROp    paint.ImageOp
	chartRCS        charts.State
}

func (p *RadarRCSPolarPanel) ID() dock.PanelID { return "radar_rcs_polar" }
func (p *RadarRCSPolarPanel) Title() string    { return "360 deg Azimuth RCS & 2D ISAR" }

func (p *RadarRCSPolarPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	bands := [6]ram.Band{ram.BandVHF, ram.BandL, ram.BandS, ram.BandC, ram.BandX, ram.BandKu}
	rams := [4]string{"PEC", "Ferrite", "Salisbury", "Jaumann"}
	curBand := p.ctrl.RadarBand
	curRAM := p.ctrl.RadarRAMName
	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)

	makeViewBtns := func() []layout.FlexChild {
		return []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnViewRCS, "360 RCS", !p.showISAR, func() {
						p.showISAR = false
						p.ctrl.MarkDirty(app.DirtyCharts)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnViewISAR, "2D ISAR", p.showISAR, func() {
					p.showISAR = true
					p.ctrl.MarkDirty(app.DirtyCharts)
				})
			}),
		}
	}
	makeBandBtns := func() layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return (&layout.List{Axis: layout.Horizontal}).Layout(gtx, len(bands), func(gtx layout.Context, idx int) layout.Dimensions {
				bnd := bands[idx]
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.bandClicks[idx], string(bnd), curBand == bnd, func() {
						p.ctrl.SetRadarConfig(bnd, curRAM)
					})
				})
			})
		})
	}
	makeRAMBtns := func() layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return (&layout.List{Axis: layout.Horizontal}).Layout(gtx, len(rams), func(gtx layout.Context, idx int) layout.Dimensions {
				name := rams[idx]
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.ramClicks[idx], name, curRAM == name, func() {
						p.ctrl.SetRadarConfig(curBand, name)
					})
				})
			})
		})
	}

	var topBars []layout.FlexChild
	if panelW < 560 {
		row1 := append(makeViewBtns(),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
			makeBandBtns(),
		)
		row2 := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return toolbarLabel(gtx, th, "RAM") }),
			makeRAMBtns(),
		}
		topBars = append(topBars,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 25, row1...) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 25, row2...) }),
		)
	} else {
		row := append(makeViewBtns(),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
			makeBandBtns(),
		)
		row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }), makeRAMBtns())
		topBars = append(topBars, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 26, row...) }))
	}

	topBars = append(topBars,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if p.showISAR {
				return p.layoutISAR(gtx, th)
			}
			rep := p.ctrl.LiveRadar
			if rep == nil || rep.RCS == nil || len(rep.RCS.Samples) == 0 {
				return textLinesPanel(gtx, th, []string{"No RCS sweep data available."})
			}
			az := make([]float64, len(rep.RCS.Samples))
			dbsm := make([]float64, len(rep.RCS.Samples))
			for i, s := range rep.RCS.Samples {
				az[i] = s.AzDeg
				dbsm[i] = s.TotalDBSM
			}
			title := fmt.Sprintf("%s-Band [%s] · Fr %.1f | Bm %.1f | Rr %.1f dBsm",
				string(curBand), curRAM,
				rep.RCS.Frontal.MedianDBSM, rep.RCS.Beam.MedianDBSM, rep.RCS.Rear.MedianDBSM)
			if panelW < 360 {
				title = fmt.Sprintf("%s-Band [%s] · Fr %.1f dBsm", string(curBand), curRAM, rep.RCS.Frontal.MedianDBSM)
			}
			return charts.LayoutInteractive(gtx, th, &p.chartRCS, plot.PlotSpec{
				Kind:  plot.KindLine,
				Title: title,
				XAxis: plot.AxisSpec{Label: "Azimuth", Unit: "deg"},
				YAxis: plot.AxisSpec{Label: "RCS", Unit: "dBsm"},
				Series: []plot.SeriesData{
					{Name: "RCS (PO+SBR)", X: az, Y: dbsm},
				},
			})
		}),
	)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, topBars...)
}

func (p *RadarRCSPolarPanel) layoutISAR(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	imgData := p.ctrl.EnsureISARImage()
	if imgData == nil || len(imgData.ImageDBSM) == 0 || len(imgData.ImageDBSM[0]) == 0 {
		return textLinesPanel(gtx, th, []string{"Synthesizing 2D Range-Doppler ISAR scatterer image..."})
	}
	ny := len(imgData.ImageDBSM)
	nx := len(imgData.ImageDBSM[0])

	hsRows := make([][]components.TableCell, 0, min(len(imgData.Hotspots), 6))
	for i, hs := range imgData.Hotspots {
		if i >= 6 {
			break
		}
		hsRows = append(hsRows, []components.TableCell{
			{Text: fmt.Sprintf("#%d", i+1)},
			{Text: hs.ComponentHint},
			{Text: fmt.Sprintf("%.1f dBsm", hs.IntensityDBSM)},
			{Text: fmt.Sprintf("(%.1f, %.1f, %.1f)", hs.XCAD, hs.YCAD, hs.ZCAD)},
		})
	}

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Flexed(0.55, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			if sz.X < 32 || sz.Y < 32 {
				return layout.Dimensions{Size: sz}
			}
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
			scale := max(3, min(sz.X/nx, sz.Y/ny))
			if p.cachedISARPtr != imgData || p.cachedISARScale != scale {
				rgba := image.NewRGBA(image.Rect(0, 0, nx*scale, ny*scale))
				minDB := imgData.PeakDBSM - 40.0
				for iy := 0; iy < ny; iy++ {
					for ix := 0; ix < nx; ix++ {
						t := (imgData.ImageDBSM[iy][ix] - minDB) / 40.0
						col := turboColor(t)
						py0 := (ny - 1 - iy) * scale
						px0 := ix * scale
						for dy := 0; dy < scale; dy++ {
							for dx := 0; dx < scale; dx++ {
								rgba.SetRGBA(px0+dx, py0+dy, col)
							}
						}
					}
				}
				p.cachedISAROp = paint.NewImageOp(rgba)
				p.cachedISARPtr = imgData
				p.cachedISARScale = scale
			}
			area := clip.Rect{Max: sz}.Push(gtx.Ops)
			p.cachedISAROp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			area.Pop()
			drawBoxOutline(gtx.Ops, image.Rect(0, 0, sz.X, sz.Y), th.Pal.BorderSubtle)
			return layout.Dimensions{Size: sz}
		}),
		layout.Flexed(0.45, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil,
						fmt.Sprintf("2D ISAR Scatterers (%.1f GHz · Peak %.1f dBsm)", imgData.CenterFreqHz/1e9, imgData.PeakDBSM), true, nil)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Resolution (dR / dCR)", fmt.Sprintf("%.2f m / %.2f m (BW %.1f GHz)", imgData.RangeResM, imgData.CrossRangeResM, imgData.BandwidthHz/1e9), false)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.DenseGridTable(gtx, th,
						[]string{"#", "Scatterer", "Peak", "CAD (m)"},
						[]float32{0.35, 1.2, 0.85, 1.2},
						hsRows,
					)
				}),
			)
		}),
	)
}

// RadarBVRAuditPanel renders Mode 7 Stealth, AESA, IR/IRST & BVR First-Look audit
// using hairline property rows and a dense BVR engagement table.
type RadarBVRAuditPanel struct {
	ctrl *app.Controller
	list widget.List
}

func (p *RadarBVRAuditPanel) ID() dock.PanelID { return "radar_bvr_audit" }
func (p *RadarBVRAuditPanel) Title() string    { return "Stealth Audit, AESA, IR & BVR" }

func (p *RadarBVRAuditPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	rep := p.ctrl.LiveRadar
	if rep == nil {
		return textLinesPanel(gtx, th, []string{"Evaluating radar/stealth suite..."})
	}
	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
	narrow := panelW < 360

	frontalRCS := 0.0
	if rep.RCS != nil {
		frontalRCS = rep.RCS.Frontal.MedianDBSM
	}
	rcsClass := "CONV"
	if frontalRCS < -20 {
		rcsClass = "LO/VLO"
	} else if frontalRCS < 0 {
		rcsClass = "LO"
	}

	bestBVR := 0.0
	bvrTag := "NEUTRAL"
	bvrRows := make([][]components.TableCell, 0, len(rep.Engagements))
	for i, d := range rep.Engagements {
		if i == 0 || d.FirstLookDeltaKm > bestBVR {
			bestBVR = d.FirstLookDeltaKm
		}
		tag, tone := "DISADV", components.ToneCritical
		if d.OwnFirstShot {
			tag, tone = "1ST-SHOT", components.ToneNeutral
			if i == 0 {
				bvrTag = "1ST-SHOT"
			}
		} else if d.OwnFirstLook {
			tag, tone = "1ST-LOOK", components.ToneAccent
			if i == 0 {
				bvrTag = "1ST-LOOK"
			}
		}
		if narrow {
			bvrRows = append(bvrRows, []components.TableCell{
				{Text: d.ThreatName},
				{Text: fmt.Sprintf("%+.0f km", d.FirstLookDeltaKm)},
				{Text: tag, IsBadge: true, Tone: tone},
			})
		} else {
			bvrRows = append(bvrRows, []components.TableCell{
				{Text: d.ThreatName},
				{Text: fmt.Sprintf("%.0f km", d.OwnDetectThreatKm)},
				{Text: fmt.Sprintf("%.0f km", d.ThreatEffectiveKm)},
				{Text: fmt.Sprintf("%+.0f km", d.FirstLookDeltaKm)},
				{Text: tag, IsBadge: true, Tone: tone},
			})
		}
	}

	frontalVal := fmt.Sprintf("%.1f dBsm (%s)", frontalRCS, rcsClass)
	bvrVal := fmt.Sprintf("%+.0f km (%s)", bestBVR, bvrTag)
	iwbVal := fmt.Sprintf("%.1f->%.1f dBsm", rep.StealthAudit.IWBDoorClosedDBSM, rep.StealthAudit.IWBDoorOpenDBSM)
	if narrow {
		frontalVal = fmt.Sprintf("%.1f dBsm", frontalRCS)
		bvrVal = fmt.Sprintf("%+.0f km", bestBVR)
		iwbVal = fmt.Sprintf("+%.1f dB", rep.StealthAudit.IWBDoorSpikeDeltaDB)
	}

	auditProps := [][2]string{
		{"Frontal RCS", frontalVal},
		{"Planform Align", fmt.Sprintf("%.0f/100 (%d spk)", rep.StealthAudit.PlanformAlignmentScore, rep.StealthAudit.UniqueSpikeDirections)},
		{"BVR Advantage", bvrVal},
		{"AESA Gain / TRM", fmt.Sprintf("%.1f dBi · %d", rep.RadarMetrics.GainTxDB, rep.RadarMetrics.NumTRModules)},
		{"IWB Door Spike", iwbVal},
		{"MWIR (N/T)", fmt.Sprintf("%.0f/%.0f W/sr · %.0fkm", rep.IRMWIR.NoseOn.TotalIntWsr, rep.IRMWIR.TailOn.TotalIntWsr, rep.IRMWIR.NoseOn.IRSTDetectRangeM/1000.0)},
		{"LWIR (N/T)", fmt.Sprintf("%.0f/%.0f W/sr · %.0fkm", rep.IRLWIR.NoseOn.TotalIntWsr, rep.IRLWIR.TailOn.TotalIntWsr, rep.IRLWIR.NoseOn.IRSTDetectRangeM/1000.0)},
	}

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, nil, "Stealth, AESA & IR Audit", true, nil)
	})
	for idx, kv := range auditProps {
		k, v, even := kv[0], kv[1], idx%2 == 1
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, k, v, even)
		})
	}
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "BVR First-Look Engagements", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if narrow {
				return components.DenseGridTable(gtx, th,
					[]string{"Threat", "Delta", "Outcome"},
					[]float32{1.3, 0.85, 1.15},
					bvrRows,
				)
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Threat", "Own", "Enemy", "Delta", "Result"},
				[]float32{2.2, 0.9, 0.9, 1.0, 1.3},
				bvrRows,
			)
		},
	)

	p.list.Axis = layout.Vertical
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}
