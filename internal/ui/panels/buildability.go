package panels

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
)

// BuildabilityBadgeTone maps a BuildabilitySummary status to an industrial semantic tone.
func BuildabilityBadgeTone(s app.BuildabilitySummary) components.Tone {
	switch s.Status {
	case dfm.StatusUnbuildable:
		return components.ToneCritical
	case dfm.StatusWarnings:
		return components.ToneCaution
	default:
		return components.ToneNeutral
	}
}

// LayoutBuildabilityBadge renders a compact industrial status badge suitable for
// toolbars, status bars, and DFM dock headers.
func LayoutBuildabilityBadge(gtx layout.Context, th *theme.Theme, s app.BuildabilitySummary) layout.Dimensions {
	label := s.Headline
	if label == "" {
		label = string(s.Status)
	}
	return components.Badge(gtx, th, label, BuildabilityBadgeTone(s))
}

// LayoutBuildabilityBanner renders a compact hairline buildability gate banner at
// the top of the DFM dock, showing the live buildability badge, failing component
// summary, and a 3D crimson failing-part highlight checkbox.
func LayoutBuildabilityBanner(
	gtx layout.Context,
	th *theme.Theme,
	ctrl *app.Controller,
	highlightClk *widget.Clickable,
) layout.Dimensions {
	sum := ctrl.BuildabilitySummary()
	highlightOn := ctrl != nil && ctrl.ShowBuildabilityHighlight.Load()
	if highlightClk != nil {
		for highlightClk.Clicked(gtx) {
			if ctrl != nil {
				ctrl.SetShowBuildabilityHighlight(!highlightOn)
				highlightOn = !highlightOn
			}
		}
	}

	barH := gtx.Dp(unit.Dp(34))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(totalW, barH)}.Op())

	detail := "Connectivity, spar depth, packaging & airworthiness verified"
	detailCol := th.Pal.TextSecondary
	if len(sum.FailingComponentIDs) > 0 {
		detail = "Failing parts: " + strings.Join(sum.FailingComponentIDs, ", ")
		detailCol = th.Pal.StatusCritical
	} else if sum.Status == dfm.StatusWarnings {
		detail = fmt.Sprintf("%d physical buildability advisory warning(s)", sum.WarningCount)
		detailCol = th.Pal.StatusCaution
	}

	bgtx := gtx
	bgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

	return layout.W.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(totalW, 0)
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return LayoutBuildabilityBadge(gtx, th, sum)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, detail)
				lbl.TextSize = unit.Sp(12.5)
				lbl.MaxLines = 1
				lbl.Color = detailCol
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				drawToggle := func(gtx layout.Context) layout.Dimensions {
					boxSz := gtx.Dp(unit.Dp(15))
					return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								rect := image.Rect(0, 0, boxSz, boxSz)
								if highlightOn {
									paint.FillShape(gtx.Ops, th.Pal.StatusCritical, clip.Rect(rect).Op())
									paint.FillShape(gtx.Ops, th.Pal.StatusCritical, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
									inner := image.Rect(3, 3, max(boxSz-3, 4), max(boxSz-3, 4))
									paint.FillShape(gtx.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, clip.Rect(inner).Op())
								} else {
									paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(rect).Op())
									paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
								}
								return layout.Dimensions{Size: rect.Max}
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body2(th.Mat, "Highlight Failing Parts in 3D")
									lbl.TextSize = unit.Sp(12.5)
									lbl.MaxLines = 1
									lbl.Color = th.Pal.TextPrimary
									return lbl.Layout(gtx)
								})
							}),
						)
					})
				}
				if highlightClk == nil {
					return drawToggle(gtx)
				}
				return highlightClk.Layout(gtx, drawToggle)
			}),
		)
	})
}

// LayoutBuildabilityTable renders a hairline DenseGridTable of buildability findings.
func LayoutBuildabilityTable(gtx layout.Context, th *theme.Theme, s app.BuildabilitySummary, narrow bool) layout.Dimensions {
	if len(s.Findings) == 0 {
		return textLinesPanel(gtx, th, []string{"All physical connectivity, spar depth, packaging, and airworthiness checks pass."})
	}
	rows := make([][]components.TableCell, 0, len(s.Findings))
	for _, f := range s.Findings {
		tone := components.ToneCaution
		sevLabel := "WARN"
		if f.Severity == dfm.SeverityBlock {
			tone = components.ToneCritical
			sevLabel = "BLOCK"
		}
		part := f.PartNumber
		if part == "" {
			part = f.Category
		}
		if narrow {
			rows = append(rows, []components.TableCell{
				{Text: sevLabel, IsBadge: true, Tone: tone},
				{Text: fmt.Sprintf("%s: %s", f.RuleID, f.Message)},
			})
		} else {
			rows = append(rows, []components.TableCell{
				{Text: sevLabel, IsBadge: true, Tone: tone},
				{Text: f.RuleID},
				{Text: part},
				{Text: f.Message},
			})
		}
	}
	if narrow {
		return components.DenseGridTable(gtx, th,
			[]string{"Sev", "Finding"},
			[]float32{0.65, 2.35},
			rows,
		)
	}
	return components.DenseGridTable(gtx, th,
		[]string{"Sev", "Rule", "Component", "Finding"},
		[]float32{0.65, 1.15, 1.0, 2.7},
		rows,
	)
}

// BuildabilityPanel renders the standalone physical buildability & structural
// feasibility gate dock panel.
type BuildabilityPanel struct {
	ctrl *app.Controller
	list widget.List
}

// NewBuildabilityPanel constructs a BuildabilityPanel wired to ctrl.
func NewBuildabilityPanel(ctrl *app.Controller) *BuildabilityPanel {
	return &BuildabilityPanel{ctrl: ctrl}
}

func (p *BuildabilityPanel) ID() dock.PanelID { return "buildability_gate" }
func (p *BuildabilityPanel) Title() string    { return "Buildability Gate" }

func (p *BuildabilityPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	sum := p.ctrl.BuildabilitySummary()
	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
	narrow := panelW < 300

	failingStr := "None"
	if len(sum.FailingComponentIDs) > 0 {
		failingStr = strings.Join(sum.FailingComponentIDs, ", ")
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Status", sum.Headline, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Failing Parts", failingStr, true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Physical Checks (%d)", len(sum.Findings)), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return LayoutBuildabilityTable(gtx, th, sum, narrow)
		},
	}

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, p.Title(), func(gtx layout.Context) layout.Dimensions {
				return LayoutBuildabilityBadge(gtx, th, sum)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
	)
}
