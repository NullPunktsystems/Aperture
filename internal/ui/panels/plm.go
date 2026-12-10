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
	"github.com/cinderflaer/aerosym/pkg/plm"
)

// PLMRequirementsPanel renders the Export -> Requirements & PLM verification matrix
// and Engineering Change Notice (ECN) governance view backed directly by pkg/plm.
type PLMRequirementsPanel struct {
	ctrl      *app.Controller
	btnAddECN widget.Clickable
	ecnStore  *plm.ECNStore
	list      widget.List
}

func (p *PLMRequirementsPanel) ID() dock.PanelID { return "plm_requirements" }
func (p *PLMRequirementsPanel) Title() string    { return "Requirements & PLM" }

// evaluateLivePLM computes the real pkg/plm VerificationReport for the active aircraft.
func evaluateLivePLM(ctrl *app.Controller) plm.VerificationReport {
	m := ctrl.Store.Snapshot()
	a := ctrl.LiveAero
	st := ctrl.LiveStruct
	rad := ctrl.LiveRadar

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
	for _, f := range ctrl.DFMFindings {
		if f.Severity == "BLOCK" || f.Severity == "HARD_BLOCK" {
			hardBlocks++
		}
	}
	wingLoadingPa := 0.0
	if m.Ref.SRef > 0.1 {
		wingLoadingPa = ctrl.LiveMass.MassKg * 9.80665 / m.Ref.SRef
	}

	actuals := map[string]float64{
		"mach_cruise":       a.Mach,
		"frontal_rcs_dbsm":  frontalRCS,
		"bvr_first_look_km": bvrDelta,
		"wingbox_min_mos":   minMoS,
		"static_margin_pct": smPct,
		"dfm_hard_blocks":   float64(hardBlocks),
		"wing_loading_pa":   wingLoadingPa,
		"ld_max":            a.LDMax,
	}

	reqs := plm.DefaultRequirementsForClass(m.Meta.Classification)
	return plm.VerifyRequirements(reqs, actuals)
}

func (p *PLMRequirementsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.ecnStore == nil {
		p.ecnStore = plm.NewECNStore()
	}
	m := p.ctrl.Store.Snapshot()
	rep := evaluateLivePLM(p.ctrl)

	minMoS := 1.25
	if p.ctrl.LiveStruct != nil {
		minMoS = p.ctrl.LiveStruct.Sizing.MinOverallMoS
	}
	bvrDelta := 0.0
	if p.ctrl.LiveRadar != nil && len(p.ctrl.LiveRadar.Engagements) > 0 {
		bvrDelta = p.ctrl.LiveRadar.Engagements[0].FirstLookDeltaKm
	}

	tableRows := make([][]components.TableCell, 0, len(rep.Results))
	for _, r := range rep.Results {
		tone := components.ToneCritical
		if r.Status == plm.StatusPass {
			tone = components.ToneNominal
		}
		targetStr := fmt.Sprintf("%s %.2f %s", r.Requirement.Op, r.Requirement.Target, r.Requirement.Unit)
		actualStr := fmt.Sprintf("%.2f %s", r.Actual, r.Requirement.Unit)
		if !r.HasActual {
			actualStr = "N/A"
		}
		tableRows = append(tableRows, []components.TableCell{
			{Text: r.Requirement.ID},
			{Text: r.Requirement.Title},
			{Text: targetStr},
			{Text: actualStr},
			{Text: r.Status, IsBadge: true, Tone: tone},
		})
	}

	compTone := components.ToneNominal
	if !rep.AllPassed {
		compTone = components.ToneCaution
	}
	ecns := p.ecnStore.List()

	p.list.Axis = layout.Vertical
	items := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 4, []components.KPI{
				{Label: "Compliance", Value: fmt.Sprintf("%.0f%%", math.Round(rep.CompliancePct)), Badge: fmt.Sprintf("%d/%d", rep.PassedCount, rep.TotalCount), Tone: compTone},
				{Label: "Wingbox MoS", Value: fmt.Sprintf("%+.2f", minMoS), Badge: "MMPDS", Tone: components.ToneNominal},
				{Label: "BVR Delta", Value: fmt.Sprintf("%+.0f km", bvrDelta), Badge: "X-BAND", Tone: components.ToneAccent},
				{Label: "Active ECNs", Value: fmt.Sprintf("%d", len(ecns)), Badge: "PLM", Tone: components.ToneNeutral},
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Requirements Verification Matrix — "+m.Meta.Name, func(gtx layout.Context) layout.Dimensions {
				return components.DataTable(gtx, th,
					[]string{"ID", "Requirement", "Target", "Actual", "Status"},
					[]float32{0.95, 2.0, 0.95, 0.9, 0.7},
					tableRows,
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Engineering Change Notices (ECN)", func(gtx layout.Context) layout.Dimensions {
				ecnRows := make([][]components.TableCell, 0, len(ecns))
				for _, ecn := range ecns {
					ecnRows = append(ecnRows, []components.TableCell{
						{Text: ecn.ID},
						{Text: ecn.Title},
						{Text: fmt.Sprintf("%.8s", ecn.ToRevision)},
						{Text: string(ecn.Status), IsBadge: true, Tone: components.ToneAccent},
					})
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								accentBtn(gtx, th, &p.btnAddECN, "+ Create ECN for Current Revision", th.Pal.AccentPrimary, func() {
									_, _ = p.ecnStore.Create(plm.CreateECNInput{
										Title:        fmt.Sprintf("Design release (%d/%d reqs PASS)", rep.PassedCount, rep.TotalCount),
										Rationale:    "Verified in AeroSym PLM & Requirements matrix",
										FromRevision: string(m.Revision),
										ToRevision:   string(m.Revision),
										Author:       "chief-engineer",
									})
									p.ctrl.MarkDirty(app.DirtyLayout)
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(ecnRows) == 0 {
							return textLinesPanel(gtx, th, []string{"No ECNs filed yet. Click [+ Create ECN] to snapshot this revision for review."})
						}
						return components.DataTable(gtx, th, []string{"ECN", "Title", "Rev", "State"}, []float32{0.8, 2.0, 0.7, 0.7}, ecnRows)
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
