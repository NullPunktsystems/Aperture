package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/charts"
	"github.com/cinderflaer/aerosym/internal/ui/components"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/aerocomp/isar"
	"github.com/cinderflaer/aerosym/pkg/blueprint/standards"
	"github.com/cinderflaer/aerosym/pkg/blueprint/vector"
	"github.com/cinderflaer/aerosym/pkg/plot"
	"github.com/cinderflaer/aerosym/pkg/radar/ram"
)

// BlueprintSheetPanel renders Mode 5 Blueprint Studio live pkg/blueprint/vector.SheetDocument
// including Lines, Polylines, Circles, Arcs, and Texts color-coded by ASME/ISO layer.
type BlueprintSheetPanel struct {
	ctrl       *app.Controller
	btnPrev    widget.Clickable
	btnNext    widget.Clickable
	btnZoomOut widget.Clickable
	btnZoomFit widget.Clickable
	btnZoomIn  widget.Clickable
	btnOML     widget.Clickable
	btnDims    widget.Clickable
	btnChrome  widget.Clickable
	btnStruct  widget.Clickable

	zoom       float64
	showOML    bool
	showDims   bool
	showChrome bool
	showStruct bool
}

func (p *BlueprintSheetPanel) ID() dock.PanelID { return "blueprint_sheet" }
func (p *BlueprintSheetPanel) Title() string    { return "Blueprint Studio (Live ASME Y14.5 Sheet)" }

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
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					toolBtn(gtx, th, &p.btnPrev, "< Prev", func() {
						if bp.ActiveSheet > 0 {
							bp.ActiveSheet--
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
					}),
					toolBtn(gtx, th, &p.btnNext, "Next >", func() {
						if bp.ActiveSheet+1 < len(bp.Sheets) {
							bp.ActiveSheet++
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
					}),
					toolBtn(gtx, th, &p.btnZoomOut, "Zoom -", func() {
						p.zoom = math.Max(0.5, p.zoom*0.8)
						p.ctrl.MarkDirty(app.DirtyLayout)
					}),
					toolBtn(gtx, th, &p.btnZoomFit, "Fit", func() {
						p.zoom = 1.0
						p.ctrl.MarkDirty(app.DirtyLayout)
					}),
					toolBtn(gtx, th, &p.btnZoomIn, "Zoom +", func() {
						p.zoom = math.Min(4.0, p.zoom*1.25)
						p.ctrl.MarkDirty(app.DirtyLayout)
					}),
					toggleBtn(gtx, th, &p.btnOML, "OML", p.showOML, func() { p.showOML = !p.showOML; p.ctrl.MarkDirty(app.DirtyLayout) }),
					toggleBtn(gtx, th, &p.btnDims, "Dims", p.showDims, func() { p.showDims = !p.showDims; p.ctrl.MarkDirty(app.DirtyLayout) }),
					toggleBtn(gtx, th, &p.btnChrome, "Title", p.showChrome, func() { p.showChrome = !p.showChrome; p.ctrl.MarkDirty(app.DirtyLayout) }),
					toggleBtn(gtx, th, &p.btnStruct, "Struct", p.showStruct, func() { p.showStruct = !p.showStruct; p.ctrl.MarkDirty(app.DirtyLayout) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						title := "No sheets"
						if len(bp.Sheets) > 0 && bp.ActiveSheet < len(bp.Sheets) {
							sh := bp.Sheets[bp.ActiveSheet]
							title = fmt.Sprintf("Sheet %d/%d: %s (%.0f%%)", bp.ActiveSheet+1, len(bp.Sheets), sh.SheetID, p.zoom*100)
						}
						lbl := material.Body2(th.Mat, title)
						lbl.TextSize = unit.Sp(10)
						lbl.Color = th.Pal.TextPrimary
						return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, lbl.Layout)
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
			if len(bp.Sheets) == 0 || bp.ActiveSheet >= len(bp.Sheets) || sz.X < 40 || sz.Y < 40 {
				return layout.Dimensions{Size: sz}
			}
			sh := bp.Sheets[bp.ActiveSheet]
			sw := math.Max(sh.Spec.WidthMM, 100.0)
			shH := math.Max(sh.Spec.HeightMM, 100.0)
			pad := 10.0
			baseScale := math.Min((float64(sz.X)-2*pad)/sw, (float64(sz.Y)-2*pad)/shH)
			scale := baseScale * p.zoom
			ox := (float64(sz.X) - sw*scale) * 0.5
			oy := (float64(sz.Y) - shH*scale) * 0.5
			toPt := func(xMM, yMM float64) f32.Point {
				return f32.Pt(float32(ox+xMM*scale), float32(oy+(shH-yMM)*scale))
			}

			viewClip := clip.Rect{Max: sz}.Push(gtx.Ops)

			// Draw sheet paper background rectangle
			p0 := toPt(0, shH)
			p1 := toPt(sw, 0)
			paperRect := image.Rect(int(p0.X), int(p0.Y), int(p1.X), int(p1.Y))
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect(paperRect).Op())

			// Collect unique visible layers first, then stroke one clip.Path per layer sequentially
			// (Gio forbids interleaving multiple open clip.Path objects on the same op.Ops).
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
			for _, tx := range sh.Texts {
				addLayer(tx.Layer)
			}

			for _, lid := range layerOrder {
				var cp clip.Path
				cp.Begin(gtx.Ops)
				hasSeg := false
				for _, ln := range sh.Lines {
					if ln.Layer != lid {
						continue
					}
					cp.MoveTo(toPt(ln.A.X, ln.A.Y))
					cp.LineTo(toPt(ln.B.X, ln.B.Y))
					hasSeg = true
				}
				for _, pl := range sh.Polylines {
					if pl.Layer != lid || len(pl.Points) < 2 {
						continue
					}
					cp.MoveTo(toPt(pl.Points[0].X, pl.Points[0].Y))
					for _, pt := range pl.Points[1:] {
						cp.LineTo(toPt(pt.X, pt.Y))
					}
					if pl.Closed {
						cp.Close()
					}
					hasSeg = true
				}
				for _, c := range sh.Circles {
					if c.Layer != lid || c.Radius <= 0 {
						continue
					}
					const segs = 28
					for i := 0; i <= segs; i++ {
						ang := float64(i) * 2.0 * math.Pi / segs
						pt := toPt(c.Center.X+c.Radius*math.Cos(ang), c.Center.Y+c.Radius*math.Sin(ang))
						if i == 0 {
							cp.MoveTo(pt)
						} else {
							cp.LineTo(pt)
						}
					}
					hasSeg = true
				}
				for _, a := range sh.Arcs {
					if a.Layer != lid || a.Radius <= 0 {
						continue
					}
					const segs = 18
					sweep := a.EndRad - a.StartRad
					for i := 0; i <= segs; i++ {
						ang := a.StartRad + sweep*float64(i)/segs
						pt := toPt(a.Center.X+a.Radius*math.Cos(ang), a.Center.Y+a.Radius*math.Sin(ang))
						if i == 0 {
							cp.MoveTo(pt)
						} else {
							cp.LineTo(pt)
						}
					}
					hasSeg = true
				}
				// Render sheet Texts via exact ISO-3098-B CAD vector strokes (zero cell overflow!)
				for _, tx := range sh.Texts {
					if tx.Layer != lid || tx.Content == "" {
						continue
					}
					for _, poly := range vector.StrokeText(tx) {
						if len(poly) < 2 {
							continue
						}
						cp.MoveTo(toPt(poly[0].X, poly[0].Y))
						for _, pt := range poly[1:] {
							cp.LineTo(toPt(pt.X, pt.Y))
						}
						hasSeg = true
					}
				}
				if hasSeg {
					st := standards.StyleForLayer(lid)
					col := layerColor(st, th)
					wPx := float32(math.Max(0.85, math.Min(2.2, st.WidthMM*2.0)))
					paint.FillShape(gtx.Ops, col, clip.Stroke{Path: cp.End(), Width: wPx}.Op())
				} else {
					_ = cp.End()
				}
			}

			viewClip.Pop()
			return layout.Dimensions{Size: sz}
		}),
	)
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

// BlueprintDFMPanel lists live DFM findings with 2D<->3D camera focus sync, Auto-Repair & 1-click TDP export.
type BlueprintDFMPanel struct {
	ctrl      *app.Controller
	btnExport widget.Clickable
	btnRepair widget.Clickable
	clicks    []widget.Clickable
	list      widget.List
}

func (p *BlueprintDFMPanel) ID() dock.PanelID { return "blueprint_dfm" }
func (p *BlueprintDFMPanel) Title() string    { return "DFM Gate & TDP Export" }

func (p *BlueprintDFMPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if len(p.clicks) != len(p.ctrl.DFMFindings) {
		p.clicks = make([]widget.Clickable, len(p.ctrl.DFMFindings))
	}
	bp := p.ctrl.LiveBlueprint
	hardBlocks, warns := 0, 0
	for _, f := range p.ctrl.DFMFindings {
		if f.Severity == "BLOCK" || f.Severity == "HARD_BLOCK" {
			hardBlocks++
		} else {
			warns++
		}
	}
	gateVal, gateTone := "READY", components.ToneNominal
	if hardBlocks > 0 {
		gateVal, gateTone = "BLOCKED", components.ToneCritical
	} else if warns > 0 {
		gateVal, gateTone = "WARN", components.ToneCaution
	}

	p.list.Axis = layout.Vertical
	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.KPIGrid(gtx, th, 2, []components.KPI{
						{Label: "DFM Gate", Value: gateVal, Badge: fmt.Sprintf("%d blk · %d warn", hardBlocks, warns), Tone: gateTone},
						{Label: "TDP Package", Value: fmt.Sprintf("%d KB", len(bp.TDPArchive)/1024), Badge: "MIL-31000B", Tone: components.ToneNeutral},
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						accentBtn(gtx, th, &p.btnExport, "Export TDP .zip", th.Pal.AccentPrimary, func() {
							_, _ = p.ctrl.ExportTDPToTemp()
						}),
						toolBtn(gtx, th, &p.btnRepair, "Auto-Repair DFM", func() {
							_ = p.ctrl.AutoRepairDFM()
						}),
					)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return components.Card(gtx, th, "Manufacturing Findings (Click to Focus 3D)", func(gtx layout.Context) layout.Dimensions {
					if len(p.ctrl.DFMFindings) == 0 {
						return textLinesPanel(gtx, th, []string{"Zero manufacturing blockers — ready for MIL-DTL-31000B TDP release."})
					}
					return p.list.Layout(gtx, len(p.ctrl.DFMFindings), func(gtx layout.Context, i int) layout.Dimensions {
						finding := p.ctrl.DFMFindings[i]
						for p.clicks[i].Clicked(gtx) {
							p.ctrl.FocusPoint(finding.Anchor3D)
						}
						tone := components.ToneCaution
						if finding.Severity == "BLOCK" || finding.Severity == "HARD_BLOCK" {
							tone = components.ToneCritical
						}
						return p.clicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return components.Badge(gtx, th, finding.Severity, tone)
										})
									}),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body2(th.Mat, fmt.Sprintf("%s (%s): %s", finding.RuleID, finding.PartName, finding.Message))
										lbl.TextSize = unit.Sp(10)
										lbl.Color = th.Pal.TextPrimary
										return lbl.Layout(gtx)
									}),
								)
							})
						})
					})
				})
			}),
		)
	})
}

// MCPReviewPanel renders Mode 6 AI/MCP live IPC status, sweep-opt ghost preview generator,
// ghost-diff Accept/Reject checkpoints, and proposal/activity history.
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
	if sockDisplay == "" {
		sockDisplay = "(IPC socket inactive)"
	}

	autoLbl := "Auto-Approve: OFF"
	if p.ctrl.AutoApproveMCP {
		autoLbl = "Auto-Approve: ON"
	}

	historyLines := make([]string, 0, len(p.ctrl.Proposals)+len(p.ctrl.Activity)+4)
	historyLines = append(historyLines, fmt.Sprintf("Proposals (%d total):", len(p.ctrl.Proposals)))
	for i := len(p.ctrl.Proposals) - 1; i >= 0; i-- {
		pr := p.ctrl.Proposals[i]
		historyLines = append(historyLines, fmt.Sprintf("  [%s] %s: %s (%s)",
			strings.ToUpper(string(pr.Status)), pr.ID, pr.Rationale, pr.DeltaNote))
	}
	if len(p.ctrl.Activity) > 0 {
		historyLines = append(historyLines, "Recent IDE / MCP Activity:")
		start := max(0, len(p.ctrl.Activity)-10)
		for i := len(p.ctrl.Activity) - 1; i >= start; i-- {
			a := p.ctrl.Activity[i]
			historyLines = append(historyLines, fmt.Sprintf("  %s [%s] %s", a.Time.Format("15:04:05"), a.Source, a.Message))
		}
	}

	p.list.Axis = layout.Vertical
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.KPIGrid(gtx, th, 2, []components.KPI{
					{Label: "MCP Tools", Value: "84 Tools", Badge: "JSON-RPC 2.0", Tone: components.ToneNominal},
					{Label: "IPC Socket", Value: sockDisplay},
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						accentBtn(gtx, th, &p.btnPreviewOpt, "Preview AI Sweep-Opt Proposal", th.Pal.AIGhostAccent, func() {
							_, _ = p.ctrl.CreateSweepOptProposal()
						}),
						toggleBtn(gtx, th, &p.btnAutoApprove, autoLbl, p.ctrl.AutoApproveMCP, func() {
							p.ctrl.AutoApproveMCP = !p.ctrl.AutoApproveMCP
							p.ctrl.MarkDirty(app.DirtyMCP)
						}),
					)
				})
			}),
		}

		if pending != nil {
			children = append(children,
				sectionHeader(gtx, th, "PENDING 3D GHOST-DIFF PROPOSAL"),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return textLinesPanel(gtx, th, []string{
						"ID:        " + pending.ID,
						"Rationale: " + pending.Rationale,
						"Delta:     " + pending.DeltaNote,
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							accentBtn(gtx, th, &p.btnAccept, "Accept Checkpoint", th.Pal.StatusNominal, func() {
								_ = p.ctrl.DecideProposal(pending.ID, true)
							}),
							accentBtn(gtx, th, &p.btnReject, "Reject", th.Pal.StatusCritical, func() {
								_ = p.ctrl.DecideProposal(pending.ID, false)
							}),
						)
					})
				}),
			)
		}

		children = append(children,
			sectionHeader(gtx, th, "PROPOSAL & ACTIVITY LOG"),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return p.list.Layout(gtx, len(historyLines), func(gtx layout.Context, i int) layout.Dimensions {
					return textLinesPanel(gtx, th, []string{historyLines[i]})
				})
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

// RadarRCSPolarPanel renders Mode 7 interactive Band/RAM controls, live 360-deg RCS chart, & 2D ISAR scatterer imaging.
type RadarRCSPolarPanel struct {
	ctrl          *app.Controller
	bandClicks    [6]widget.Clickable
	ramClicks     [4]widget.Clickable
	btnViewRCS    widget.Clickable
	btnViewISAR   widget.Clickable
	showISAR      bool
	cachedISARPtr *isar.Image
	cachedISAROp  paint.ImageOp
}

func (p *RadarRCSPolarPanel) ID() dock.PanelID { return "radar_rcs_polar" }
func (p *RadarRCSPolarPanel) Title() string    { return "360 deg Azimuth RCS & 2D ISAR" }

func (p *RadarRCSPolarPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	bands := [6]ram.Band{ram.BandVHF, ram.BandL, ram.BandS, ram.BandC, ram.BandX, ram.BandKu}
	rams := [4]string{"PEC", "Ferrite", "Salisbury", "Jaumann"}
	curBand := p.ctrl.RadarBand
	curRAM := p.ctrl.RadarRAMName

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				children := make([]layout.FlexChild, 0, 12)
				children = append(children,
					toggleBtn(gtx, th, &p.btnViewRCS, "360 RCS", !p.showISAR, func() { p.showISAR = false; p.ctrl.MarkDirty(app.DirtyCharts) }),
					toggleBtn(gtx, th, &p.btnViewISAR, "2D ISAR", p.showISAR, func() { p.showISAR = true; p.ctrl.MarkDirty(app.DirtyCharts) }),
				)
				for i, b := range bands {
					idx, bnd := i, b
					children = append(children, toggleBtn(gtx, th, &p.bandClicks[idx], string(bnd), curBand == bnd, func() {
						p.ctrl.SetRadarConfig(bnd, curRAM)
					}))
				}
				for i, rn := range rams {
					idx, name := i, rn
					children = append(children, toggleBtn(gtx, th, &p.ramClicks[idx], name, curRAM == name, func() {
						p.ctrl.SetRadarConfig(curBand, name)
					}))
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
			})
		}),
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
			return charts.Layout(gtx, th, plot.PlotSpec{
				Kind: plot.KindLine,
				Title: fmt.Sprintf("%s %s-Band [%s] | Frontal: %.1f | Beam: %.1f | Rear: %.1f dBsm",
					rep.AircraftName, string(curBand), curRAM,
					rep.RCS.Frontal.MedianDBSM, rep.RCS.Beam.MedianDBSM, rep.RCS.Rear.MedianDBSM),
				XAxis: plot.AxisSpec{Label: "Azimuth", Unit: "deg"},
				YAxis: plot.AxisSpec{Label: "RCS", Unit: "dBsm"},
				Series: []plot.SeriesData{
					{Name: "Total RCS (PO+SBR+PTD)", X: az, Y: dbsm},
				},
			})
		}),
	)
}

func (p *RadarRCSPolarPanel) layoutISAR(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	imgData := p.ctrl.EnsureISARImage()
	if imgData == nil || len(imgData.ImageDBSM) == 0 || len(imgData.ImageDBSM[0]) == 0 {
		return textLinesPanel(gtx, th, []string{"Synthesizing 2D Range-Doppler ISAR scatterer image..."})
	}
	ny := len(imgData.ImageDBSM)
	nx := len(imgData.ImageDBSM[0])

	var hsLines []string
	hsLines = append(hsLines, fmt.Sprintf("2D ISAR (%.1f GHz, BW %.1f GHz, Peak %.1f dBsm, dR=%.2fm dCR=%.2fm)",
		imgData.CenterFreqHz/1e9, imgData.BandwidthHz/1e9, imgData.PeakDBSM, imgData.RangeResM, imgData.CrossRangeResM))
	for i, hs := range imgData.Hotspots {
		if i >= 4 {
			break
		}
		hsLines = append(hsLines, fmt.Sprintf("  #%d %-14s | %.1f dBsm | CAD (%.1f, %.1f, %.1f) m",
			i+1, hs.ComponentHint, hs.IntensityDBSM, hs.XCAD, hs.YCAD, hs.ZCAD))
	}

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Flexed(0.55, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			if sz.X < 32 || sz.Y < 32 {
				return layout.Dimensions{Size: sz}
			}
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
			if p.cachedISARPtr != imgData {
				scale := max(3, min(sz.X/nx, sz.Y/ny))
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
			}
			area := clip.Rect{Max: sz}.Push(gtx.Ops)
			p.cachedISAROp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			area.Pop()
			return layout.Dimensions{Size: sz}
		}),
		layout.Flexed(0.45, func(gtx layout.Context) layout.Dimensions {
			return textLinesPanel(gtx, th, hsLines)
		}),
	)
}

// RadarBVRAuditPanel renders Mode 7 AESA, BVR First-Look, Planform/S-duct LO audit, IR/IRST & IWB.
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

	frontalRCS := 0.0
	if rep.RCS != nil {
		frontalRCS = rep.RCS.Frontal.MedianDBSM
	}
	rcsBadge, rcsTone := "CONV", components.ToneNeutral
	if frontalRCS < -20 {
		rcsBadge, rcsTone = "STEALTH", components.ToneNominal
	} else if frontalRCS < 0 {
		rcsBadge, rcsTone = "LO", components.ToneAccent
	}
	alignTone := components.ToneNominal
	if rep.StealthAudit.PlanformAlignmentScore < 70 {
		alignTone = components.ToneCaution
	}

	bestBVR := 0.0
	bvrBadge, bvrTone := "NEUTRAL", components.ToneNeutral
	bvrRows := make([][]components.TableCell, 0, len(rep.Engagements))
	for i, d := range rep.Engagements {
		if i == 0 || d.FirstLookDeltaKm > bestBVR {
			bestBVR = d.FirstLookDeltaKm
		}
		tag, tone := "DISADV", components.ToneCritical
		if d.OwnFirstShot {
			tag, tone = "1ST-SHOT", components.ToneNominal
			if i == 0 {
				bvrBadge, bvrTone = "1ST-SHOT", components.ToneNominal
			}
		} else if d.OwnFirstLook {
			tag, tone = "1ST-LOOK", components.ToneAccent
			if i == 0 {
				bvrBadge, bvrTone = "1ST-LOOK", components.ToneAccent
			}
		}
		bvrRows = append(bvrRows, []components.TableCell{
			{Text: d.ThreatName},
			{Text: fmt.Sprintf("%.0f km", d.OwnDetectThreatKm)},
			{Text: fmt.Sprintf("%.0f km", d.ThreatEffectiveKm)},
			{Text: fmt.Sprintf("%+.0f km", d.FirstLookDeltaKm)},
			{Text: tag, IsBadge: true, Tone: tone},
		})
	}

	items := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 2, []components.KPI{
				{Label: "Frontal RCS", Value: fmt.Sprintf("%.1f dBsm", frontalRCS), Badge: rcsBadge, Tone: rcsTone},
				{Label: "Planform Align", Value: fmt.Sprintf("%.0f / 100", rep.StealthAudit.PlanformAlignmentScore), Badge: fmt.Sprintf("%d spikes", rep.StealthAudit.UniqueSpikeDirections), Tone: alignTone},
				{Label: "BVR Advantage", Value: fmt.Sprintf("%+.0f km", bestBVR), Badge: bvrBadge, Tone: bvrTone},
				{Label: "AESA Radar", Value: fmt.Sprintf("%.1f dBi", rep.RadarMetrics.GainTxDB), Badge: fmt.Sprintf("%d TRM", rep.RadarMetrics.NumTRModules), Tone: components.ToneNeutral},
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "BVR First-Look Engagements", func(gtx layout.Context) layout.Dimensions {
				return components.DataTable(gtx, th,
					[]string{"Threat", "Own Det", "Threat Det", "Delta", "Outcome"},
					[]float32{1.4, 0.75, 0.8, 0.75, 0.85},
					bvrRows,
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Signatures & Weapons Bay", func(gtx layout.Context) layout.Dimensions {
				sigRows := [][]components.TableCell{
					{{Text: "IWB Door Spike"}, {Text: fmt.Sprintf("%.1f -> %.1f dBsm", rep.StealthAudit.IWBDoorClosedDBSM, rep.StealthAudit.IWBDoorOpenDBSM)}, {Text: fmt.Sprintf("+%.1f dB", rep.StealthAudit.IWBDoorSpikeDeltaDB), IsBadge: true, Tone: components.ToneCaution}},
					{{Text: "MWIR Nose / Tail"}, {Text: fmt.Sprintf("%.1f / %.1f W/sr", rep.IRMWIR.NoseOn.TotalIntWsr, rep.IRMWIR.TailOn.TotalIntWsr)}, {Text: fmt.Sprintf("IRST %.0fkm", rep.IRMWIR.NoseOn.IRSTDetectRangeM/1000.0), IsBadge: true, Tone: components.ToneNeutral}},
					{{Text: "LWIR Nose / Tail"}, {Text: fmt.Sprintf("%.1f / %.1f W/sr", rep.IRLWIR.NoseOn.TotalIntWsr, rep.IRLWIR.TailOn.TotalIntWsr)}, {Text: fmt.Sprintf("IRST %.0fkm", rep.IRLWIR.NoseOn.IRSTDetectRangeM/1000.0), IsBadge: true, Tone: components.ToneNeutral}},
				}
				return components.DataTable(gtx, th, []string{"Signature", "Value", "Metric"}, []float32{1.2, 1.3, 0.9}, sigRows)
			})
		}),
	}

	p.list.Axis = layout.Vertical
	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return p.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items[i])
			})
		})
	})
}
