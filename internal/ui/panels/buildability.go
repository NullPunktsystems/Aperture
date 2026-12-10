package panels

import (
	"fmt"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/dock"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/blueprint/dfm"
)

// BuildabilityBadgeTone maps a BuildabilitySummary status to an industrial semantic tone.
func BuildabilityBadgeTone(s app.BuildabilitySummary) components.Tone {
	switch s.Status {
	case dfm.StatusUnbuildable:
		return components.ToneCritical
	case dfm.StatusWarnings:
		return components.ToneCaution
	default:
		return components.ToneNominal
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
