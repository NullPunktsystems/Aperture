package panels

import (
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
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
		{{Text: "blueprint.*"}, {Text: "ASME Sheets, DFM, TDP"}, {Text: "14"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNeutral}},
	}
	if p.ctrl.ObservablesEnabled() {
		nsRows = append(nsRows, []components.TableCell{{Text: "observables.*"}, {Text: "RF & Optical Analysis"}, {Text: "12"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNeutral}})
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
							return components.ToolButton(gtx, th, &p.btnPreviewOpt, "Preview Sweep-Opt", pending == nil, func() {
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
