package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plm"
)

// PLMRequirementsPanel renders the Export -> Requirements & PLM verification matrix
// and Engineering Change Notice (ECN) governance view backed directly by pkg/plm.
type PLMRequirementsPanel struct {
	ctrl      *app.Controller
	btnVerify widget.Clickable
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
			tone = components.ToneNeutral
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

	ecns := p.ecnStore.List()
	ecnRows := make([][]components.TableCell, 0, len(ecns))
	for _, ecn := range ecns {
		ecnRows = append(ecnRows, []components.TableCell{
			{Text: ecn.ID},
			{Text: ecn.Title},
			{Text: string(ecn.Status), IsBadge: true, Tone: components.ToneAccent},
			{Text: ecn.Author},
		})
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Compliance", fmt.Sprintf("%.0f%% (%d/%d PASS)", math.Round(rep.CompliancePct), rep.PassedCount, rep.TotalCount), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Wingbox MoS", fmt.Sprintf("%+.2f (MMPDS)", minMoS), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "BVR Delta", fmt.Sprintf("%+.0f km (X-Band)", bvrDelta), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Active ECNs", fmt.Sprintf("%d (Rev %.8s)", len(ecns), string(m.Revision)), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Requirements Verification Matrix — "+m.Meta.Name, true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"ID", "Requirement", "Target", "Measured", "Status"},
				[]float32{1.45, 1.85, 0.95, 0.95, 0.7},
				tableRows,
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Engineering Change Notices (%d)", len(ecns)), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(ecnRows) == 0 {
				return textLinesPanel(gtx, th, []string{"No ECNs filed yet. Click [New ECN] in the header to snapshot this revision for review."})
			}
			return components.DenseGridTable(gtx, th,
				[]string{"ECN", "Title", "Status", "Author"},
				[]float32{0.8, 2.0, 0.75, 0.85},
				ecnRows,
			)
		},
	}

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Requirements & PLM Governance", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnVerify, "Verify All", false, func() {
								p.ctrl.MarkDirty(app.DirtyLayout)
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnAddECN, "New ECN", true, func() {
							_, _ = p.ecnStore.Create(plm.CreateECNInput{
								Title:        fmt.Sprintf("Design release (%d/%d reqs PASS)", rep.PassedCount, rep.TotalCount),
								Rationale:    "Verified in Aperture PLM & Requirements matrix",
								FromRevision: string(m.Revision),
								ToRevision:   string(m.Revision),
								Author:       "chief-engineer",
							})
							p.ctrl.MarkDirty(app.DirtyLayout)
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
