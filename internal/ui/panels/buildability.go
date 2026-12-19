package panels

import (
	"fmt"

	"github.com/NullPunktsystems/santokki/layout"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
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
