package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/components"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
)

// PLMRequirementsPanel renders the Export -> Requirements & PLM verification matrix
// and Engineering Change Notice (ECN) governance view using KPI tiles and aligned DataTables.
type PLMRequirementsPanel struct {
	ctrl      *app.Controller
	btnAddECN widget.Clickable
	ecns      []string
	list      widget.List
}

func (p *PLMRequirementsPanel) ID() dock.PanelID { return "plm_requirements" }
func (p *PLMRequirementsPanel) Title() string    { return "Requirements & PLM" }

func (p *PLMRequirementsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	m := p.ctrl.Store.Snapshot()
	a := p.ctrl.LiveAero
	st := p.ctrl.LiveStruct
	rad := p.ctrl.LiveRadar
	lf := p.ctrl.LiveFlight

	minMoS := 1.25
	if st != nil {
		minMoS = st.Sizing.MinOverallMoS
	}
	frontalRCS := -10.0
	bvrDelta := 0.0
	if rad != nil && rad.RCS != nil {
		frontalRCS = rad.RCS.Frontal.MedianDBSM
		if len(rad.Engagements) > 0 {
			bvrDelta = rad.Engagements[0].FirstLookDeltaKm
		}
	}
	smPct := 8.0
	if a.CLAlpha > 0.2 {
		smPct = -a.CmAlpha / a.CLAlpha * 100.0
	}
	hardBlocks := 0
	for _, f := range p.ctrl.DFMFindings {
		if f.Severity == "BLOCK" || f.Severity == "HARD_BLOCK" {
			hardBlocks++
		}
	}
	pmDeg := lf.Margins.PhaseMarginDeg

	type reqRow struct {
		id, title, target, actual string
		pass                      bool
	}
	reqs := []reqRow{
		{"REQ-PERF-001", "Cruise Subsonic (L/D)_max", ">= 8.0", fmt.Sprintf("%.1f", a.LDMax), a.LDMax >= 8.0},
		{"REQ-STR-001", "Wingbox Min Margin of Safety", ">= 0.00", fmt.Sprintf("%+.2f", minMoS), minMoS >= 0.0},
		{"REQ-STAB-001", "Static Margin Envelope", "[-5%, +25%]", fmt.Sprintf("%+.1f%%", smPct), smPct >= -5.0 && smPct <= 25.0},
		{"REQ-FCS-001", "MIL-9490 Phase Margin", ">= 45 deg", fmt.Sprintf("%.1f deg", pmDeg), pmDeg >= 45.0 || pmDeg == 0},
		{"REQ-LO-001", "Frontal X-Band Median RCS", "<= 0.0 dBsm", fmt.Sprintf("%.1f dBsm", frontalRCS), frontalRCS <= 0.0},
		{"REQ-MFG-001", "DFM Release Hard Blocks", "== 0", fmt.Sprintf("%d", hardBlocks), hardBlocks == 0},
	}

	passed := 0
	tableRows := make([][]components.TableCell, 0, len(reqs))
	for _, r := range reqs {
		status := "FAIL"
		tone := components.ToneCritical
		if r.pass {
			passed++
			status = "PASS"
			tone = components.ToneNominal
		}
		tableRows = append(tableRows, []components.TableCell{
			{Text: r.id},
			{Text: r.title},
			{Text: r.target},
			{Text: r.actual},
			{Text: status, IsBadge: true, Tone: tone},
		})
	}
	compPct := 100.0 * float64(passed) / math.Max(1, float64(len(reqs)))
	compTone := components.ToneNominal
	if passed < len(reqs) {
		compTone = components.ToneCaution
	}

	p.list.Axis = layout.Vertical
	items := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 4, []components.KPI{
				{Label: "Compliance", Value: fmt.Sprintf("%.0f%%", compPct), Badge: fmt.Sprintf("%d/%d", passed, len(reqs)), Tone: compTone},
				{Label: "Wingbox MoS", Value: fmt.Sprintf("%+.2f", minMoS), Badge: "MMPDS", Tone: components.ToneNominal},
				{Label: "BVR Delta", Value: fmt.Sprintf("%+.0f km", bvrDelta), Badge: "X-BAND", Tone: components.ToneAccent},
				{Label: "Active ECNs", Value: fmt.Sprintf("%d", len(p.ecns)), Badge: "REV", Tone: components.ToneNeutral},
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Requirements Verification Matrix — "+m.Meta.Name, func(gtx layout.Context) layout.Dimensions {
				return components.DataTable(gtx, th,
					[]string{"ID", "Requirement", "Target", "Actual", "Status"},
					[]float32{0.95, 2.0, 0.9, 0.9, 0.75},
					tableRows,
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Engineering Change Notices (ECN)", func(gtx layout.Context) layout.Dimensions {
				ecnRows := make([][]components.TableCell, 0, len(p.ecns))
				for i, note := range p.ecns {
					ecnRows = append(ecnRows, []components.TableCell{
						{Text: fmt.Sprintf("ECN-%04d", i+1)},
						{Text: note},
						{Text: "DRAFT", IsBadge: true, Tone: components.ToneAccent},
					})
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								accentBtn(gtx, th, &p.btnAddECN, "+ Create ECN for Current Revision", th.Pal.AccentPrimary, func() {
									rev := string(m.Revision)
									if len(rev) > 10 {
										rev = rev[:10]
									}
									p.ecns = append(p.ecns, fmt.Sprintf("Baseline release snapshot (%s | %d/%d reqs PASS)", rev, passed, len(reqs)))
									p.ctrl.MarkDirty(app.DirtyLayout)
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(ecnRows) == 0 {
							return textLinesPanel(gtx, th, []string{"No ECNs filed yet. Click [+ Create ECN] to snapshot this revision for review."})
						}
						return components.DataTable(gtx, th, []string{"ECN", "Summary", "State"}, []float32{0.8, 2.4, 0.7}, ecnRows)
					}),
				)
			})
		}),
	}

	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return p.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items[i])
			})
		})
	})
}
