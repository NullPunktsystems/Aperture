package panels

import (
	"fmt"
	"image"
	"strings"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/airframevcs"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type copilotRowKind uint8

const (
	rowKindHeader copilotRowKind = iota
	rowKindMetric
	rowKindEmpty
	rowKindBug
	rowKindComment
)

type copilotRow struct {
	kind    copilotRowKind
	even    bool
	label   string
	value   string
	nominal bool
	bug     airframevcs.AirframeBug
	comment airframevcs.SpatialComment
}

// CopilotBugsCard renders Aperture's Always-On 5-Model Airframe AI Copilot,
// Unified Airframe Bug-Finder with 1-Click Auto-Fix, and Spatial 3D Part Comments.
type CopilotBugsCard struct {
	ctrl     *app.Controller
	comments *airframevcs.CommentStore

	lastRev      model.RevisionID
	lastScan     airframevcs.ScanReport
	lastCop      neural.AirframeCopilotReport
	lastUnlocked bool
	hasCached    bool

	rowList            widget.List
	btnRefresh         widget.Clickable
	btnAddNote         widget.Clickable
	btnActivateLicense widget.Clickable
	fixClicks          map[string]*widget.Clickable
	focusClicks        map[string]*widget.Clickable
	resolveClicks      map[string]*widget.Clickable
}

// NewCopilotBugsCard creates a retained-state AI Copilot & Spatial Bug-Finder card.
func NewCopilotBugsCard(ctrl *app.Controller) *CopilotBugsCard {
	var cmts *airframevcs.CommentStore
	if ctrl != nil {
		cmts = ctrl.CommentStore()
	}
	if cmts == nil {
		cmts = airframevcs.NewCommentStore()
	}
	return &CopilotBugsCard{
		ctrl:          ctrl,
		comments:      cmts,
		fixClicks:     make(map[string]*widget.Clickable),
		focusClicks:   make(map[string]*widget.Clickable),
		resolveClicks: make(map[string]*widget.Clickable),
	}
}

func (c *CopilotBugsCard) clickFor(m map[string]*widget.Clickable, key string) *widget.Clickable {
	if clk, ok := m[key]; ok {
		return clk
	}
	clk := new(widget.Clickable)
	m[key] = clk
	return clk
}

// RefreshNow re-evaluates ScanAirframeBugs and EvaluateAirframeCopilot for the current model.
func (c *CopilotBugsCard) RefreshNow() {
	if c.ctrl == nil || c.ctrl.Store == nil {
		return
	}
	cur, hw := c.ctrl.ModelAndHardwareSnapshot()
	if cur == nil {
		return
	}
	cfg := airframevcs.ScanConfig{
		Model:    cur,
		Layout:   hw,
		Comments: c.comments,
	}
	c.lastScan = airframevcs.ScanAirframeBugs(cfg)
	unlocked := evalgate.Allows(license.FeatureNeural)
	if unlocked {
		copIn := airframevcs.BuildCopilotInput(cfg, c.lastScan)
		c.lastCop = neural.EvaluateAirframeCopilot(copIn)
	} else {
		c.lastCop = neural.AirframeCopilotReport{}
	}
	c.lastRev = cur.Revision
	c.lastUnlocked = unlocked
	c.hasCached = true
}

func (c *CopilotBugsCard) ensureFresh() {
	if c.ctrl == nil || c.ctrl.Store == nil {
		return
	}
	cur := c.ctrl.Store.Snapshot()
	if cur == nil {
		return
	}
	unlocked := evalgate.Allows(license.FeatureNeural)
	if !c.hasCached || cur.Revision != c.lastRev || unlocked != c.lastUnlocked {
		c.RefreshNow()
	}
}

// BugCount returns the cached count of detected airframe bugs and blockers.
func (c *CopilotBugsCard) BugCount() int {
	c.ensureFresh()
	return len(c.lastScan.Bugs)
}

func (c *CopilotBugsCard) buildRows() []copilotRow {
	cmts := c.comments.List()
	rows := make([]copilotRow, 0, 8+len(c.lastScan.Bugs)+len(cmts))

	if evalgate.Allows(license.FeatureNeural) {
		rows = append(rows,
			copilotRow{kind: rowKindHeader, label: "ALWAYS-ON 5-MODEL AIRFRAME COPILOT"},
			copilotRow{
				kind:  rowKindMetric,
				even:  false,
				label: "Stability & Trim Advisor",
				value: fmt.Sprintf("SM %.1f%% MAC | Trim %.1f deg | Zeta %.2f | CG Shift %+.2f m",
					c.lastCop.StabilityTrim.StaticMarginPct,
					c.lastCop.StabilityTrim.TrimAoADeg,
					c.lastCop.StabilityTrim.LongitudinalDampingRatio,
					c.lastCop.StabilityTrim.RecCGShiftM),
			},
		)
		rows = appendCopilotObservablesRow(rows, c.lastCop)
		rows = append(rows,
			copilotRow{
				kind:  rowKindMetric,
				even:  false,
				label: "Structural Flutter Oracle",
				value: fmt.Sprintf("Flutter Margin %.2fx | Root Stress %.0f%% | Spar Delta %+.1f mm",
					c.lastCop.FlutterOracle.FlutterSpeedMargin,
					c.lastCop.FlutterOracle.WingRootVonMisesRatio*100.0,
					c.lastCop.FlutterOracle.OptSparCapDeltaMM),
			},
			copilotRow{
				kind:  rowKindMetric,
				even:  true,
				label: "Bay Packaging Critic",
				value: fmt.Sprintf("Packing %.0f/100 | Thermal/CG %.0f/100 | Nudge (%+.2f, %+.2f) m",
					c.lastCop.BayCritic.PackingEfficiencyScore,
					c.lastCop.BayCritic.ThermalCGBalanceScore,
					c.lastCop.BayCritic.OptBayNudgeXM,
					c.lastCop.BayCritic.OptBayNudgeZM),
			},
		)
	}
	rows = append(rows,
		copilotRow{kind: rowKindHeader, label: fmt.Sprintf("AIRFRAME BUG-FINDER (%d)", len(c.lastScan.Bugs))},
	)

	if len(c.lastScan.Bugs) == 0 {
		rows = append(rows, copilotRow{
			kind:    rowKindEmpty,
			label:   "No stability, clearance, structural, bay, or blocker defects detected.",
			nominal: true,
		})
	} else {
		for _, b := range c.lastScan.Bugs {
			rows = append(rows, copilotRow{kind: rowKindBug, bug: b})
		}
	}

	rows = append(rows, copilotRow{kind: rowKindHeader, label: fmt.Sprintf("SPATIAL 3D PART COMMENTS (%d)", len(cmts))})
	if len(cmts) == 0 {
		rows = append(rows, copilotRow{
			kind:  rowKindEmpty,
			label: "No 3D part comments pinned yet. Use + Pin Note to anchor a review thread to the active part.",
		})
	} else {
		for _, item := range cmts {
			rows = append(rows, copilotRow{kind: rowKindComment, comment: item})
		}
	}
	return rows
}

// Layout draws the Always-On AI Copilot strip and a virtualized list of
// ranked AirframeBug cards (with 1-Click Auto-Fix & Focus 3D) and Spatial Comments.
func (c *CopilotBugsCard) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	c.ensureFresh()
	c.rowList.Axis = layout.Vertical
	rows := c.buildRows()

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutCopilotBanner(gtx, th)
		}),
	}
	if !evalgate.Allows(license.FeatureNeural) {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutLicenseNoticeStrip(
				gtx, th,
				"Free Evaluation: 5-Model AI Copilot & 22 local AI surrogates require an offline .nplic license.",
				&c.btnActivateLicense,
				func() { c.ctrl.RequestLicenseModal() },
			)
		}))
	}
	children = append(children,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return c.rowList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				row := rows[i]
				switch row.kind {
				case rowKindHeader:
					return components.PropCategoryHeader(gtx, th, nil, row.label, true, nil)
				case rowKindMetric:
					return components.PropRowText(gtx, th, row.label, row.value, row.even)
				case rowKindEmpty:
					return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(8), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, row.label)
						lbl.TextSize = unit.Sp(12)
						if row.nominal {
							lbl.Color = th.Pal.TextPrimary
						} else {
							lbl.Color = th.Pal.TextSecondary
						}
						return lbl.Layout(gtx)
					})
				case rowKindBug:
					return c.layoutSingleBugRow(gtx, th, row.bug)
				case rowKindComment:
					return c.layoutSingleCommentRow(gtx, th, row.comment)
				default:
					return layout.Dimensions{}
				}
			})
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *CopilotBugsCard) layoutCopilotBanner(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	h := gtx.Dp(unit.Dp(32))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	statusText := fmt.Sprintf("AI Fleet %d/%d", c.lastCop.TrainedModelsLoaded, c.lastCop.TotalModels)
	tone := components.ToneNeutral
	if c.lastCop.UsingFallback {
		tone = components.ToneCaution
		statusText = fmt.Sprintf("AI Fleet %d/%d (Fallback)", c.lastCop.TrainedModelsLoaded, c.lastCop.TotalModels)
	}

	riskTone := components.ToneNeutral
	if c.lastCop.BugDoctor.DesignRiskScore >= 60 {
		riskTone = components.ToneCritical
	} else if c.lastCop.BugDoctor.DesignRiskScore >= 30 {
		riskTone = components.ToneCaution
	}

	bgtx := gtx
	bgtx.Constraints = layout.Exact(image.Pt(w, h))
	return layout.W.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(w, 0)
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Badge(gtx, th, statusText, tone)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Badge(gtx, th, fmt.Sprintf("Risk %.0f/100", c.lastCop.BugDoctor.DesignRiskScore), riskTone)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, fmt.Sprintf("Inference %.0f us  |  %d finding(s)", c.lastCop.LatencyMicros, len(c.lastScan.Bugs)))
				lbl.TextSize = unit.Sp(12)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &c.btnAddNote, "+ Pin Note", false, func() {
						c.addQuickPartNote()
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &c.btnRefresh, "Rescan", false, func() {
						c.RefreshNow()
					})
				})
			}),
		)
	})
}

func (c *CopilotBugsCard) layoutSingleBugRow(gtx layout.Context, th *theme.Theme, b airframevcs.AirframeBug) layout.Dimensions {
	tone := severityTone(b.Severity)
	focusClk := c.clickFor(c.focusClicks, "bug:"+b.ID)
	fixClk := c.clickFor(c.fixClicks, b.ID)

	return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Badge(gtx, th, string(b.Severity), tone)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						title := fmt.Sprintf("[%s] %s", b.PartID, b.Title)
						lbl := panelLabel(th, title)
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, b.Summary)
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 2
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, focusClk, "Focus", false, func() {
						if c.ctrl != nil {
							c.ctrl.FocusPoint(b.FocusTarget().AnchorCAD)
						}
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !b.Fixable {
					return layout.Dimensions{}
				}
				label := b.AutoFixLabel
				if label == "" {
					label = "Auto-Fix"
				}
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, fixClk, label, true, func() {
						c.applyAutoFix(b.ID)
					})
				})
			}),
		)
	})
}

func (c *CopilotBugsCard) layoutSingleCommentRow(gtx layout.Context, th *theme.Theme, item airframevcs.SpatialComment) layout.Dimensions {
	tone := severityTone(item.Severity)
	if item.Status == airframevcs.StatusResolved {
		tone = components.ToneNeutral
	}
	focusClk := c.clickFor(c.focusClicks, "cmt:"+item.ID)
	resClk := c.clickFor(c.resolveClicks, item.ID)

	toggleLabel := "Resolve"
	if item.Status == airframevcs.StatusResolved {
		toggleLabel = "Reopen"
	}

	return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Badge(gtx, th, string(item.Severity), tone)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				coordStr := fmt.Sprintf("%s (%.1f, %.1f, %.1f m) — %s",
					item.PartID, item.AnchorCAD.X, item.AnchorCAD.Y, item.AnchorCAD.Z, item.Title)
				lbl := panelLabel(th, coordStr)
				lbl.TextSize = unit.Sp(12)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, focusClk, "Focus", false, func() {
						if c.ctrl != nil {
							c.ctrl.FocusPoint(item.FocusTarget().AnchorCAD)
						}
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, resClk, toggleLabel, false, func() {
						if item.Status == airframevcs.StatusResolved {
							_ = c.comments.Reopen(item.ID)
						} else {
							_ = c.comments.Resolve(item.ID, "engineer")
						}
						c.RefreshNow()
					})
				})
			}),
		)
	})
}

func (c *CopilotBugsCard) addQuickPartNote() {
	if c.ctrl == nil || c.ctrl.Store == nil {
		return
	}
	cur := c.ctrl.Store.Snapshot()
	partID := strings.TrimSpace(c.ctrl.SelectedComponentLabel())
	if partID == "" {
		partID = "wing_main"
	}
	anchor := cur.Ref.MRCCAD
	_, err := c.comments.AddComment(airframevcs.SpatialComment{
		PartID:    partID,
		AnchorCAD: anchor,
		Author:    "designer",
		Title:     "Design review check on " + partID,
		Body:      "Pinned from Diagnostics AI Copilot panel",
		Severity:  airframevcs.SeverityWarn,
	})
	if err == nil {
		c.ctrl.LogConsole("Comments", "Pinned 3D spatial note to %s", partID)
		c.RefreshNow()
	}
}

func (c *CopilotBugsCard) applyAutoFix(bugID string) {
	if c.ctrl == nil || c.ctrl.Store == nil {
		return
	}
	cmd := &airframeAutoFixCmd{
		bugID:    bugID,
		layout:   c.ctrl.LiveHardware,
		comments: c.comments,
	}
	if err := c.ctrl.CommitEdit(cmd); err != nil {
		c.ctrl.LogConsole("AI Copilot", "Auto-Fix %s failed: %v", bugID, err)
		return
	}
	c.ctrl.LogConsole("AI Copilot", "Applied 1-Click Auto-Fix: %s", cmd.actionDesc)
	c.RefreshNow()
}

func severityTone(sev airframevcs.Severity) components.Tone {
	switch sev {
	case airframevcs.SeverityBlocker, airframevcs.SeverityBug:
		return components.ToneCritical
	case airframevcs.SeverityWarn:
		return components.ToneCaution
	default:
		return components.ToneNeutral
	}
}

type airframeAutoFixCmd struct {
	bugID      string
	layout     *hardware.HardwareLayout
	comments   *airframevcs.CommentStore
	prevSnap   *model.AircraftModel
	actionDesc string
}

func (a *airframeAutoFixCmd) ID() string { return "autofix:" + a.bugID }
func (a *airframeAutoFixCmd) Description() string {
	if a.actionDesc != "" {
		return a.actionDesc
	}
	return "AI Auto-Fix " + a.bugID
}

func (a *airframeAutoFixCmd) Apply(prev *model.AircraftModel) (*model.AircraftModel, model.DiffSummary, error) {
	a.prevSnap = prev
	next, err := prev.Clone()
	if err != nil {
		return nil, model.DiffSummary{}, err
	}
	cfg := airframevcs.ScanConfig{
		Model:    next,
		Layout:   a.layout,
		Comments: a.comments,
	}
	res, err := airframevcs.ApplyAirframeAutoFix(&cfg, a.bugID)
	if err != nil {
		return nil, model.DiffSummary{}, err
	}
	a.actionDesc = res.ActionDesc
	next.ParentRev = prev.Revision
	if err := next.Finalize(); err != nil {
		return nil, model.DiffSummary{}, err
	}
	return next, model.DiffSummary{
		ChangedPaths: []string{"airframe_autofix", a.bugID},
		HumanSummary: res.ActionDesc,
	}, nil
}

func (a *airframeAutoFixCmd) Inverse() model.Command {
	return &restoreSnapshotCmd{snap: a.prevSnap, label: "Undo " + a.Description()}
}

type restoreSnapshotCmd struct {
	snap  *model.AircraftModel
	label string
}

func (r *restoreSnapshotCmd) ID() string          { return "undo-autofix" }
func (r *restoreSnapshotCmd) Description() string { return r.label }
func (r *restoreSnapshotCmd) Apply(prev *model.AircraftModel) (*model.AircraftModel, model.DiffSummary, error) {
	if r.snap == nil {
		return prev, model.DiffSummary{}, nil
	}
	cp, err := r.snap.Clone()
	if err != nil {
		return nil, model.DiffSummary{}, err
	}
	return cp, model.DiffSummary{HumanSummary: r.label}, nil
}
func (r *restoreSnapshotCmd) Inverse() model.Command { return r }
