package panels

import (
	"fmt"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/isar"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"strings"
)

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

func (p *RadarRCSPolarPanel) Title() string { return "360 deg Azimuth RCS & 2D ISAR" }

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

func (p *RadarBVRAuditPanel) Title() string { return "Observables Audit, AESA & IR" }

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
	iwbVal := fmt.Sprintf("%.1f→%.1f dBsm", rep.StealthAudit.IWBDoorClosedDBSM, rep.StealthAudit.IWBDoorOpenDBSM)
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
		return components.PropCategoryHeader(gtx, th, nil, "Observables Audit, AESA & IR", true, nil)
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
