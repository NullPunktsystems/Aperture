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
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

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
							p.selectSheet(si)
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

	// Request cached off-thread compiled draw-list keyed by (modelRev, sheetID, size, theme, layers, scaleBucket).
	scaleBucket := int(math.Round(scale*20.0)) * 50
	if scaleBucket < 50 {
		scaleBucket = 50
	}
	drawKey := app.BlueprintDrawKey{
		ModelRev:   p.ctrl.BlueprintModelRevision(),
		SheetID:    sh.SheetID,
		WidthPx:    sz.X,
		HeightPx:   sz.Y,
		DarkTheme:  th.Dark,
		LayerMask:  p.layerMask(),
		ScaleMilli: scaleBucket,
	}
	dl, pending := p.ctrl.RequestBlueprintDrawList(drawKey, sh, scale, th.Pal.TextPrimary)

	if dl != nil {
		p.paintBlueprintDrawList(gtx, th, dl, sz, scale, toPt)
	} else if pending {
		// Quiet monochrome inline status while background sheet build completes.
		cgtx := gtx
		cgtx.Constraints = layout.Exact(sz)
		layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, "Rendering sheet…")
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextMuted
			return lbl.Layout(gtx)
		})
	}

	viewClip.Pop()
	return layout.Dimensions{Size: sz}
}

func (p *BlueprintSheetPanel) paintBlueprintDrawList(
	gtx layout.Context,
	th *theme.Theme,
	dl *app.BlueprintDrawList,
	sz image.Point,
	scale float64,
	toPt func(xMM, yMM float64) f32.Point,
) {
	pxPerSp := float64(gtx.Metric.PxPerSp)
	if pxPerSp <= 0 {
		pxPerSp = 1.0
	}

	for i := range dl.Layers {
		ld := &dl.Layers[i]
		col := ld.Color

		if len(ld.FillPolys) > 0 {
			var fillPath clip.Path
			fillPath.Begin(gtx.Ops)
			for _, poly := range ld.FillPolys {
				fillPath.MoveTo(toPt(poly[0][0], poly[0][1]))
				for _, pt := range poly[1:] {
					fillPath.LineTo(toPt(pt[0], pt[1]))
				}
				fillPath.Close()
			}
			paint.FillShape(gtx.Ops, col, clip.Outline{Path: fillPath.End()}.Op())
		}

		if len(ld.StrokeSegs) > 0 || len(ld.OpenPolys) > 0 || len(ld.ClosedPolys) > 0 || len(ld.Beziers) > 0 {
			var cp clip.Path
			cp.Begin(gtx.Ops)
			for _, seg := range ld.StrokeSegs {
				cp.MoveTo(toPt(seg[0][0], seg[0][1]))
				cp.LineTo(toPt(seg[1][0], seg[1][1]))
			}
			for _, poly := range ld.OpenPolys {
				cp.MoveTo(toPt(poly[0][0], poly[0][1]))
				for _, pt := range poly[1:] {
					cp.LineTo(toPt(pt[0], pt[1]))
				}
			}
			for _, poly := range ld.ClosedPolys {
				cp.MoveTo(toPt(poly[0][0], poly[0][1]))
				for _, pt := range poly[1:] {
					cp.LineTo(toPt(pt[0], pt[1]))
				}
				cp.Close()
			}
			for _, bz := range ld.Beziers {
				cp.MoveTo(toPt(bz[0][0], bz[0][1]))
				cp.CubeTo(toPt(bz[1][0], bz[1][1]), toPt(bz[2][0], bz[2][1]), toPt(bz[3][0], bz[3][1]))
			}

			wPx := float32(clampF64(ld.WidthMM*scale*1.55, 0.80, 4.8))
			if ld.LayerID == standards.LayerOMLVisible {
				wPx = float32(clampF64(ld.WidthMM*scale*1.90, 1.75, 5.2))
			} else if ld.LayerID == standards.LayerIMLVisible || ld.LayerID == standards.LayerTitleBlock {
				wPx = float32(clampF64(ld.WidthMM*scale*1.45, 1.05, 3.2))
			}
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: cp.End(), Width: wPx}.Op())
		}

		if len(ld.HorizTexts) > 0 && th != nil && th.Mat != nil && th.Mat.Shaper != nil {
			for _, tx := range ld.HorizTexts {
				hPx := tx.HeightMM * scale
				if hPx < 1.5 {
					continue
				}
				pt := toPt(tx.PosMM[0], tx.PosMM[1])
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
			}
		}

		if len(ld.StrokedTextPolys) > 0 {
			var tp clip.Path
			tp.Begin(gtx.Ops)
			for _, poly := range ld.StrokedTextPolys {
				tp.MoveTo(toPt(poly[0][0], poly[0][1]))
				for _, pt := range poly[1:] {
					tp.LineTo(toPt(pt[0], pt[1]))
				}
			}
			twPx := float32(clampF64(ld.StrokedTextHMax*scale*0.11, 0.72, 2.1))
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: tp.End(), Width: twPx}.Op())
		}
	}
}

// BlueprintDFMPanel renders a unified ExportFormatBar driven by exports.json,
// Auto-Repair action, hairline summary rows, and a DenseGridTable of DFM findings.
type BlueprintDFMPanel struct {
	ctrl               *app.Controller
	exportClicks       []widget.Clickable
	btnExport          widget.Clickable
	btnRepair          widget.Clickable
	btnActivateLicense widget.Clickable
	list               widget.List
}

func (p *BlueprintDFMPanel) ID() dock.PanelID { return "blueprint_dfm" }

func (p *BlueprintDFMPanel) Title() string { return "DFM Gate & TDP Export" }

func (p *BlueprintDFMPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	bp, findings := p.ctrl.BlueprintAndDFMSnapshot()
	asyncSt := p.ctrl.BlueprintAsyncState()

	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
	narrow := panelW < 280

	hardBlocks, warns := 0, 0
	dfmRows := make([][]components.TableCell, 0, len(findings))
	for _, f := range findings {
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

	inlineStatus := ""
	if asyncSt.DFMRunning && asyncSt.DFMStatus != "" {
		inlineStatus = asyncSt.DFMStatus
	} else if asyncSt.ExportRunning && asyncSt.ExportStatus != "" {
		inlineStatus = asyncSt.ExportStatus
	} else if asyncSt.DFMStatus != "" {
		inlineStatus = asyncSt.DFMStatus
	} else if asyncSt.ExportStatus != "" {
		inlineStatus = asyncSt.ExportStatus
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
	}
	if inlineStatus != "" {
		stCopy := inlineStatus
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Status", stCopy, true)
		})
	}
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("DFM Findings (%d)", len(dfmRows)), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(dfmRows) == 0 {
				return textLinesPanel(gtx, th, []string{"Zero manufacturing blockers: ready for ASME Y14.5 / ISO 128 TDP release."})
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
	)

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

	exportWidget := func(gtx layout.Context) layout.Dimensions {
		if len(formats) == 0 {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnExport, exportLbl, true, func() {
					p.ctrl.StartExportFormatAsync("tdp_zip")
				})
			})
		}
		return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.ExportFormatBar(
				gtx, th, formats, selectedExport, p.exportClicks, &p.btnExport,
				func(id string) {
					if p.ctrl != nil && p.ctrl.Runtime != nil {
						p.ctrl.Runtime.SelectedExportID = id
						p.ctrl.MarkDirty(app.DirtyLayout)
					}
				},
				func(f schema.ExportFormatDef) {
					p.ctrl.StartExportFormatAsync(f.ID)
				},
			)
		})
	}
	repairLbl := "Auto-Repair"
	if asyncSt.DFMRunning {
		repairLbl = "Repairing…"
	}
	repairWidget := func(gtx layout.Context) layout.Dimensions {
		return components.ToolButton(gtx, th, &p.btnRepair, repairLbl, false, func() {
			if !asyncSt.DFMRunning {
				p.ctrl.StartAutoRepairDFMAsync()
			}
		})
	}

	p.list.Axis = layout.Vertical
	dfmChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if panelW < 460 {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return flatToolbar(gtx, th, 32, layout.Rigid(exportWidget))
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return flatToolbar(gtx, th, 30, layout.Rigid(repairWidget))
					}),
				)
			}
			return flatToolbar(gtx, th, 36,
				layout.Rigid(exportWidget),
				layout.Rigid(repairWidget),
			)
		}),
	}
	if !evalgate.Allows(evalgate.FeatureCADExport) {
		dfmChildren = append(dfmChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutLicenseNoticeStrip(
				gtx, th,
				"Free Evaluation: STEP/DXF unlocked on unmodified Cessna 172; .nplic unlocks user CAD & ASME TDP.",
				&p.btnActivateLicense,
				func() { p.ctrl.RequestLicenseModal() },
			)
		}))
	}
	dfmChildren = append(dfmChildren, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, dfmChildren...)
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

func (p *MCPReviewPanel) Title() string { return "AI / MCP Co-Engineer Review" }
