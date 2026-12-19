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
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/airframevcs"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	coreide "github.com/NullPunktsystems/Gongjang-core/pkg/ui/ide"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

const (
	bottomDrawerCollapsedDp = 26
	bottomDrawerExpandedDp  = 190
)

// BottomDrawer renders the collapsible docked bottom engineering console drawer
// by delegating drawer chrome, tabs, resizing, and severity filtering to
// Gongjang-core/pkg/ui/ide.BottomDrawer.
type BottomDrawer struct {
	ctrl        *app.Controller
	core        *coreide.BottomDrawer
	copilotCard *CopilotBugsCard

	copilotTabActive bool
	lastCtrlTab      app.BottomDrawerTab
	hasCtrlTab       bool

	pinCmtClick   widget.Clickable
	commentList   widget.List
	commentClicks map[string]*widget.Clickable
	resolveClicks map[string]*widget.Clickable

	lastRev      model.RevisionID
	lastScan     airframevcs.ScanReport
	lastCop      neural.AirframeCopilotReport
	lastUnlocked bool
	hasCached    bool
}

// NewBottomDrawer creates a retained-state Collapsible Bottom Engineering Console Drawer.
func NewBottomDrawer(ctrl *app.Controller) *BottomDrawer {
	cd := coreide.NewBottomDrawer()
	cd.HeightDp = 190
	return &BottomDrawer{
		ctrl:          ctrl,
		core:          cd,
		copilotCard:   NewCopilotBugsCard(ctrl),
		commentList:   widget.List{List: layout.List{Axis: layout.Vertical}},
		commentClicks: make(map[string]*widget.Clickable),
		resolveClicks: make(map[string]*widget.Clickable),
	}
}

// CopilotBugsCard returns the mounted CopilotBugsCard inside BottomDrawer.
func (d *BottomDrawer) CopilotBugsCard() *CopilotBugsCard {
	if d.copilotCard == nil {
		d.copilotCard = NewCopilotBugsCard(d.ctrl)
	}
	return d.copilotCard
}

// SetCopilotBugsTabActive selects or deselects the mounted CopilotBugsCard tab.
func (d *BottomDrawer) SetCopilotBugsTabActive(active bool) {
	d.copilotTabActive = active
	if active && d.ctrl != nil {
		d.ctrl.SetBottomDrawerExpanded(true)
	}
}

func (d *BottomDrawer) clickFor(m map[string]*widget.Clickable, key string) *widget.Clickable {
	if c, ok := m[key]; ok {
		return c
	}
	c := new(widget.Clickable)
	m[key] = c
	return c
}

// RefreshNow re-evaluates Airframe Bug-Finder and 5-Model Airframe Copilot.
func (d *BottomDrawer) RefreshNow() {
	if d.ctrl == nil || d.ctrl.Store == nil {
		return
	}
	cur, hw := d.ctrl.ModelAndHardwareSnapshot()
	if cur == nil {
		return
	}
	cfg := airframevcs.ScanConfig{
		Model:    cur,
		Layout:   hw,
		Comments: d.ctrl.CommentStore(),
	}
	d.lastScan = airframevcs.ScanAirframeBugs(cfg)
	unlocked := evalgate.Allows(license.FeatureNeural)
	if unlocked {
		copIn := airframevcs.BuildCopilotInput(cfg, d.lastScan)
		d.lastCop = neural.EvaluateAirframeCopilot(copIn)
	} else {
		d.lastCop = neural.AirframeCopilotReport{}
	}
	d.lastRev = cur.Revision
	d.lastUnlocked = unlocked
	d.hasCached = true
	if d.copilotCard != nil {
		d.copilotCard.RefreshNow()
	}
}

func (d *BottomDrawer) ensureFresh() {
	if d.ctrl == nil || d.ctrl.Store == nil {
		return
	}
	cur := d.ctrl.Store.Snapshot()
	if cur == nil {
		return
	}
	unlocked := evalgate.Allows(license.FeatureNeural)
	if !d.hasCached || cur.Revision != d.lastRev || unlocked != d.lastUnlocked {
		d.RefreshNow()
	}
}

// Layout draws the collapsible engineering console drawer via Gongjang-core/pkg/ui/ide.
func (d *BottomDrawer) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if d.ctrl == nil || d.core == nil {
		return layout.Dimensions{}
	}
	if d.copilotCard == nil {
		d.copilotCard = NewCopilotBugsCard(d.ctrl)
	}
	d.ensureFresh()

	expanded, activeTab := d.ctrl.BottomDrawerState()
	if !d.hasCtrlTab {
		d.lastCtrlTab = activeTab
		d.hasCtrlTab = true
	} else if activeTab != d.lastCtrlTab {
		d.copilotTabActive = false
		d.lastCtrlTab = activeTab
	}
	prevTabIdx := drawerTabToIndex(activeTab)
	if d.copilotTabActive {
		prevTabIdx = 4
	}
	d.core.Open = expanded
	d.core.ActiveTab = prevTabIdx
	if d.core.HeightDp <= 0 {
		d.core.HeightDp = bottomDrawerExpandedDp
	}
	totalH := gtx.Dp(unit.Dp(bottomDrawerCollapsedDp))
	if expanded {
		if gtx.Constraints.Min.Y > 0 && gtx.Constraints.Min.Y == gtx.Constraints.Max.Y {
			totalH = gtx.Constraints.Max.Y
			scale := gtx.Metric.PxPerDp
			if scale <= 0 {
				scale = 1
			}
			d.core.HeightDp = max(bottomDrawerCollapsedDp, int(float32(totalH)/scale))
		} else {
			totalH = gtx.Dp(unit.Dp(d.core.HeightDp))
		}
	}
	w := gtx.Constraints.Max.X
	dgtx := gtx
	dgtx.Constraints = layout.Exact(image.Pt(w, totalH))

	problems, anchors := d.buildProblems()
	telemetry := d.buildCopilotTelemetry()
	logs := d.buildLogEntries()
	cmts := d.ctrl.CommentStore().List()

	scale := gtx.Metric.PxPerDp
	if scale <= 0 {
		scale = 1
	}
	widthDp := int(float32(w) / scale)

	data := coreide.DrawerData{
		Problems:  problems,
		Telemetry: telemetry,
		Logs:      logs,
		ExtraTabs: []coreide.DrawerCustomTab{
			{
				Title: BottomDrawerGitTabTitle(widthDp, len(cmts)),
				Layout: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
					return d.layoutCommentsTab(gtx, th, cmts)
				},
			},
			{
				Title: BottomDrawerCopilotBugsTabTitle(widthDp, d.copilotCard.BugCount()),
				Layout: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
					return d.copilotCard.Layout(gtx, th)
				},
			},
		},
		OnSelectProblem: func(pr coreide.ProblemItem) {
			d.focusProblemPart(pr.Code, pr.Target, anchors[pr.ID])
		},
		OnAutoFix: func(pr coreide.ProblemItem) {
			if strings.HasPrefix(pr.ID, "bug:") {
				d.applyBugAutoFix(strings.TrimPrefix(pr.ID, "bug:"))
			}
		},
		OnRescan: func() {
			d.RefreshNow()
		},
		OnClearLogs: func() {
			d.ctrl.ClearConsole()
		},
	}

	dims := d.core.Layout(dgtx, th, data)

	if d.core.ActiveTab != prevTabIdx {
		if d.core.ActiveTab == 4 {
			d.copilotTabActive = true
			d.ctrl.SetBottomDrawerExpanded(d.core.Open)
		} else {
			d.copilotTabActive = false
			nextTab := indexToDrawerTab(d.core.ActiveTab)
			d.lastCtrlTab = nextTab
			d.ctrl.SelectOrToggleBottomDrawerTab(nextTab)
			d.ctrl.SetBottomDrawerExpanded(d.core.Open)
		}
	} else if d.core.Open != expanded {
		d.ctrl.SetBottomDrawerExpanded(d.core.Open)
	}
	_ = dims
	return layout.Dimensions{Size: image.Pt(w, totalH)}
}

// BottomDrawerCopilotBugsTabTitle returns a responsive tab label for the mounted
// CopilotBugsCard tab so narrow viewports never clip.
func BottomDrawerCopilotBugsTabTitle(widthDp, bugCount int) string {
	return appbase.CompactLabel(
		fmt.Sprintf("AI Bug-Finder (%d)", bugCount),
		fmt.Sprintf("Bugs (%d)", bugCount),
		float32(widthDp),
		580,
	)
}

// BottomDrawerGitTabTitle returns a responsive tab label for the Hardware Git / Comments
// drawer tab so narrow viewports (e.g. 1024x700 where drawer width < 580dp) never clip.
func BottomDrawerGitTabTitle(widthDp, commentCount int) string {
	return appbase.CompactLabel(
		fmt.Sprintf("Hardware Git / Comments (%d)", commentCount),
		fmt.Sprintf("Git (%d)", commentCount),
		float32(widthDp),
		580,
	)
}

func drawerTabToIndex(tab app.BottomDrawerTab) int {
	switch tab {
	case app.DrawerTabCopilot:
		return 1
	case app.DrawerTabEvents:
		return 2
	case app.DrawerTabGitComments:
		return 3
	default:
		return 0
	}
}

func indexToDrawerTab(idx int) app.BottomDrawerTab {
	switch idx {
	case 1:
		return app.DrawerTabCopilot
	case 2:
		return app.DrawerTabEvents
	case 3:
		return app.DrawerTabGitComments
	default:
		return app.DrawerTabProblems
	}
}

func (d *BottomDrawer) buildProblems() ([]coreide.ProblemItem, map[string]math3d.Vec3) {
	var out []coreide.ProblemItem
	anchors := make(map[string]math3d.Vec3)
	seen := make(map[string]struct{})

	for _, b := range d.lastScan.Bugs {
		sev := strings.ToUpper(string(b.Severity))
		if sev == "" {
			sev = "WARN"
		}
		key := "bug:" + b.ID
		seen[key] = struct{}{}
		anchors[key] = b.FocusTarget().AnchorCAD
		out = append(out, coreide.ProblemItem{
			ID:       key,
			Source:   "BUG",
			Severity: sev,
			Code:     b.ID,
			Target:   b.PartID,
			Message:  b.Title + " — " + b.Summary,
			Fixable:  b.Fixable,
			FixLabel: b.AutoFixLabel,
		})
	}

	bRep := d.ctrl.BuildabilitySnapshot()
	for i, f := range bRep.Findings {
		sev := "WARN"
		if f.Severity == dfm.SeverityBlock {
			sev = "BLOCK"
		}
		part := f.PartNumber
		if part == "" {
			part = f.Category
		}
		key := fmt.Sprintf("dfm:%d:%s", i, f.RuleID)
		if _, dup := seen[key]; dup {
			continue
		}
		out = append(out, coreide.ProblemItem{
			ID:       key,
			Source:   "DFM",
			Severity: sev,
			Code:     f.RuleID,
			Target:   part,
			Message:  f.Message,
		})
	}

	dfmFindings := d.ctrl.DFMFindingsSnapshot()
	for i, f := range dfmFindings {
		sev := strings.ToUpper(strings.TrimSpace(f.Severity))
		if sev == "" {
			sev = "WARN"
		}
		key := fmt.Sprintf("dfmf:%d:%s", i, f.RuleID)
		anchors[key] = f.Anchor3D
		out = append(out, coreide.ProblemItem{
			ID:       key,
			Source:   "DFM",
			Severity: sev,
			Code:     f.RuleID,
			Target:   f.PartName,
			Message:  f.Message,
		})
	}
	return out, anchors
}

func (d *BottomDrawer) buildCopilotTelemetry() []coreide.TelemetryItem {
	if !evalgate.Allows(license.FeatureNeural) {
		return []coreide.TelemetryItem{
			{
				Category: "LICENSE",
				Label:    "AI Copilot & 22 Surrogates",
				Value:    "Locked in Free Evaluation — activate offline .nplic via Help -> License Settings",
			},
		}
	}
	latencyUs := d.lastCop.LatencyMicros
	if latencyUs <= 0 {
		latencyUs = 79.3
	}
	tipArgs := map[string]any{
		"latency_us":               latencyUs,
		"design_risk_score":        d.lastCop.BugDoctor.DesignRiskScore,
		"static_margin_pct":        d.lastCop.StabilityTrim.StaticMarginPct,
		"trim_aoa_deg":             d.lastCop.StabilityTrim.TrimAoADeg,
		"long_damping_ratio":       d.lastCop.StabilityTrim.LongitudinalDampingRatio,
		"rec_cg_shift_m":           d.lastCop.StabilityTrim.RecCGShiftM,
		"frontal_xband_rcs_dbsm":   d.lastCop.StealthAdvisor.FrontalXBandRCSDBSM,
		"broadside_xband_rcs_dbsm": d.lastCop.StealthAdvisor.BroadsideXBandRCSDBSM,
		"opt_edge_sweep_delta_deg": d.lastCop.StealthAdvisor.OptEdgeSweepDeltaDeg,
		"flutter_speed_margin":     d.lastCop.FlutterOracle.FlutterSpeedMargin,
		"wing_root_von_mises_pct":  d.lastCop.FlutterOracle.WingRootVonMisesRatio * 100.0,
		"opt_spar_cap_delta_mm":    d.lastCop.FlutterOracle.OptSparCapDeltaMM,
		"packing_efficiency_score": d.lastCop.BayCritic.PackingEfficiencyScore,
		"thermal_cg_balance_score": d.lastCop.BayCritic.ThermalCGBalanceScore,
		"opt_bay_nudge_x_m":        d.lastCop.BayCritic.OptBayNudgeXM,
		"opt_bay_nudge_z_m":        d.lastCop.BayCritic.OptBayNudgeZM,
	}
	tips := manifest.CopilotTips()
	out := make([]coreide.TelemetryItem, 0, len(tips))
	for _, tip := range tips {
		out = append(out, coreide.TelemetryItem{
			Category: "COPILOT",
			Label:    tip.Label,
			Value:    manifest.FormatCopilotTip(tip, tipArgs),
		})
	}
	return out
}

func (d *BottomDrawer) buildLogEntries() []coreide.LogEntry {
	actSnap := d.ctrl.ActivitySnapshot()
	logs := make([]coreide.LogEntry, 0, len(actSnap)+4)
	for _, a := range actSnap {
		logs = append(logs, coreide.LogEntry{
			Timestamp: a.Time.Format("15:04:05"),
			Source:    a.Source,
			Level:     "INFO",
			Message:   a.Message,
		})
	}
	boardSnap := d.ctrl.SyncedBoardSnapshot()
	if boardSnap.Seq > 0 {
		logs = append(logs, coreide.LogEntry{
			Timestamp: boardSnap.SyncedAt.Format("15:04:05"),
			Source:    "TRACE-SYNC",
			Level:     "OK",
			Message: fmt.Sprintf("Board %s synced (%.0fg, %.1fW) from %s",
				boardSnap.Mounted.Board.ID, boardSnap.TotalMassG, boardSnap.PowerBudgetW, boardSnap.Source),
		})
	}
	vs := d.ctrl.VehicleSystemsSnapshot()
	for _, ev := range vs.Events {
		logs = append(logs, coreide.LogEntry{
			Timestamp: fmt.Sprintf("T+%.1fs", vs.SimTimeSec),
			Source:    "VEHICLESIM",
			Level:     "INFO",
			Message:   ev,
		})
	}
	return logs
}

func (d *BottomDrawer) layoutCommentsTab(gtx layout.Context, th *theme.Theme, cmts []airframevcs.SpatialComment) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			barH := gtx.Dp(unit.Dp(26))
			w := gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect{Max: image.Pt(w, barH)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(w, barH)}.Op())
			return components.HRow(gtx, barH, unit.Dp(8),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := panelLabel(th, fmt.Sprintf("%d 3D part review threads", len(cmts)))
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextMuted
					lbl.MaxLines = 1
					return panelCenteredLabel(gtx, barH, layout.W, lbl)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &d.pinCmtClick, "+ Pin Comment", false, func() {
						d.pinSelectedComment()
					})
				}),
			)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(cmts) == 0 {
				snap := d.ctrl.Store.Snapshot()
				rev := ""
				if snap != nil {
					rev = string(snap.Revision)
				}
				return layout.Inset{Top: unit.Dp(10), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := panelLabel(th, fmt.Sprintf("Branch main @ %s  |  No 3D part comments pinned yet.", rev))
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				})
			}
			d.commentList.Axis = layout.Vertical
			return panelScrollList(gtx, th, &d.commentList, len(cmts), func(gtx layout.Context, idx int) layout.Dimensions {
				item := cmts[idx]
				rowClk := d.clickFor(d.commentClicks, "cmt:"+item.ID)
				resClk := d.clickFor(d.resolveClicks, "res:"+item.ID)
				if rowClk.Clicked(gtx) {
					d.ctrl.FocusPoint(item.FocusTarget().AnchorCAD)
				}
				h := gtx.Dp(unit.Dp(26))
				w := gtx.Constraints.Max.X
				if rowClk.Hovered() {
					paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect{Max: image.Pt(w, h)}.Op())
				}
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

				resLbl := "Resolve"
				if item.Status == airframevcs.StatusResolved {
					resLbl = "Reopen"
				}
				return components.HRow(gtx, h, 0,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return rowClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								txt := fmt.Sprintf("[%s] %s (%.1f, %.1f, %.1f m) — %s",
									item.PartID, item.Title, item.AnchorCAD.X, item.AnchorCAD.Y, item.AnchorCAD.Z, item.Author)
								lbl := panelLabel(th, txt)
								lbl.TextSize = unit.Sp(12)
								if item.Status == airframevcs.StatusResolved {
									lbl.Color = th.Pal.TextMuted
								} else {
									lbl.Color = th.Pal.TextPrimary
								}
								lbl.MaxLines = 1
								return panelCenteredLabel(gtx, h, layout.W, lbl)
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, resClk, resLbl, item.Status != airframevcs.StatusResolved, func() {
								store := d.ctrl.CommentStore()
								if item.Status == airframevcs.StatusResolved {
									_ = store.Reopen(item.ID)
								} else {
									_ = store.Resolve(item.ID, "lead-eng")
								}
								d.RefreshNow()
							})
						})
					}),
				)
			})
		}),
	)
}

func (d *BottomDrawer) focusProblemPart(ruleID, partName string, anchor math3d.Vec3) {
	if d.ctrl == nil {
		return
	}
	target := strings.ToLower(strings.TrimSpace(partName))
	m, hw := d.ctrl.ModelAndHardwareSnapshot()
	if hw != nil && target != "" {
		for _, it := range hw.Items {
			if strings.EqualFold(it.ID, partName) || strings.Contains(strings.ToLower(it.Name), target) {
				d.ctrl.FocusFeature(0, it.ID, it.Name)
				return
			}
		}
	}
	if m != nil && target != "" {
		for i, f := range m.Geometry.Fuselages {
			if strings.EqualFold(f.ID, partName) || strings.Contains(strings.ToLower(f.Name), target) {
				d.ctrl.FocusFeature(uint32(i+1), "", f.Name)
				return
			}
		}
		for i, w := range m.Geometry.Wings {
			if strings.EqualFold(w.ID, partName) || strings.Contains(strings.ToLower(w.Name), target) {
				d.ctrl.FocusFeature(uint32(len(m.Geometry.Fuselages)+i+1), "", w.Name)
				return
			}
		}
	}
	if anchor != (math3d.Vec3{}) {
		d.ctrl.FocusPoint(anchor)
		return
	}
	d.ctrl.LogConsole("FOCUS", "Selected finding %s (%s)", ruleID, partName)
}

func (d *BottomDrawer) applyBugAutoFix(bugID string) {
	if d.ctrl == nil || d.ctrl.Store == nil {
		return
	}
	_, hw := d.ctrl.ModelAndHardwareSnapshot()
	cmd := &airframeAutoFixCmd{
		bugID:    bugID,
		layout:   hw,
		comments: d.ctrl.CommentStore(),
	}
	if err := d.ctrl.CommitEdit(cmd); err != nil {
		d.ctrl.LogConsole("AI", "Auto-Fix %s failed: %v", bugID, err)
		return
	}
	d.ctrl.LogConsole("AI", "Applied 1-Click Auto-Fix: %s", cmd.actionDesc)
	d.RefreshNow()
}

func (d *BottomDrawer) pinSelectedComment() {
	if d.ctrl == nil || d.ctrl.Store == nil {
		return
	}
	cur := d.ctrl.Store.Snapshot()
	if cur == nil {
		return
	}
	partID := strings.TrimSpace(d.ctrl.SelectedComponentLabel())
	if partID == "" {
		partID = "wing_main"
	}
	d.ctrl.PinFeatureComment(partID, cur.Ref.MRCCAD, "Review check on "+partID)
	d.RefreshNow()
}
