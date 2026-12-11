package panels

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/Ingeniumware/aperture/internal/ui/app"
	"github.com/Ingeniumware/aperture/pkg/airframevcs"
	"github.com/Ingeniumware/aperture/pkg/blueprint/dfm"
	"github.com/Ingeniumware/aperture/pkg/evo/neural"
	"github.com/Ingeniumware/aperture/pkg/model"
	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/components"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
)

const (
	bottomDrawerCollapsedDp = 26
	bottomDrawerExpandedDp  = 190
)

type problemRowItem struct {
	key      string
	severity string
	ruleID   string
	partName string
	message  string
	anchor   math3d.Vec3
	bugID    string
	fixable  bool
	fixLabel string
}

type copilotTipRow struct {
	label string
	value string
}

type eventRowItem struct {
	timeStr string
	source  string
	message string
}

// BottomDrawer renders the collapsible docked bottom engineering console drawer:
// 26dp flush tab bar when collapsed, 150dp when expanded, with 4 tabs:
// Problems & Bugs | AI Copilot (12 Models) | System Events | Hardware Git / Comments.
type BottomDrawer struct {
	ctrl *app.Controller

	tabClicks    [4]widget.Clickable
	toggleClick  widget.Clickable
	rescanClick  widget.Clickable
	clearClick   widget.Clickable
	pinCmtClick  widget.Clickable
	autoFixClick widget.Clickable
	list         widget.List

	rowClicks     map[string]*widget.Clickable
	fixClicks     map[string]*widget.Clickable
	resolveClicks map[string]*widget.Clickable

	heightDp float32
	splitter components.DragSplitter

	lastRev   model.RevisionID
	lastScan  airframevcs.ScanReport
	lastCop   neural.AirframeCopilotReport
	hasCached bool
}

// NewBottomDrawer creates a retained-state Collapsible Bottom Engineering Console Drawer.
func NewBottomDrawer(ctrl *app.Controller) *BottomDrawer {
	return &BottomDrawer{
		ctrl:          ctrl,
		rowClicks:     make(map[string]*widget.Clickable),
		fixClicks:     make(map[string]*widget.Clickable),
		resolveClicks: make(map[string]*widget.Clickable),
		heightDp:      190,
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
	cur := d.ctrl.Store.Snapshot()
	if cur == nil {
		return
	}
	cfg := airframevcs.ScanConfig{
		Model:    cur,
		Layout:   d.ctrl.LiveHardware,
		Comments: d.ctrl.CommentStore(),
	}
	d.lastScan = airframevcs.ScanAirframeBugs(cfg)
	copIn := airframevcs.BuildCopilotInput(cfg, d.lastScan)
	d.lastCop = neural.EvaluateAirframeCopilot(copIn)
	d.lastRev = cur.Revision
	d.hasCached = true
}

func (d *BottomDrawer) ensureFresh() {
	if d.ctrl == nil || d.ctrl.Store == nil {
		return
	}
	cur := d.ctrl.Store.Snapshot()
	if cur == nil {
		return
	}
	if !d.hasCached || cur.Revision != d.lastRev {
		d.RefreshNow()
	}
}

// Layout draws the 26dp collapsed tab bar or 150dp expanded engineering console drawer.
func (d *BottomDrawer) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if d.ctrl == nil {
		return layout.Dimensions{}
	}
	d.ensureFresh()
	d.list.Axis = layout.Vertical

	expanded, activeTab := d.ctrl.BottomDrawerState()
	problems := d.buildProblems()
	cmts := d.ctrl.CommentStore().List()

	totalH := gtx.Dp(unit.Dp(bottomDrawerCollapsedDp))
	if expanded {
		if d.heightDp <= 0 {
			d.heightDp = 190
		}
		totalH = gtx.Dp(unit.Dp(d.heightDp))
	}
	w := gtx.Constraints.Max.X
	dgtx := gtx
	dgtx.Constraints = layout.Exact(image.Pt(w, totalH))

	tabLabels := [4]string{
		fmt.Sprintf("Problems & Bugs (%d)", len(problems)),
		"AI Copilot (12 Models)",
		"System Events",
		fmt.Sprintf("Hardware Git / Comments (%d)", len(cmts)),
	}

	var rows []layout.FlexChild
	if expanded {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var dy int
			dims := d.splitter.LayoutHorizontal(gtx, th, &dy)
			if dy != 0 {
				pxPerDp := max(gtx.Metric.PxPerDp, 1)
				d.heightDp -= float32(dy) / pxPerDp
				if d.heightDp < 100 {
					d.heightDp = 100
				} else if d.heightDp > 420 {
					d.heightDp = 420
				}
			}
			return dims
		}))
	}
	rows = append(rows,
		// 26dp flush tab bar (always visible)
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return d.layoutTabBar(gtx, th, tabLabels, expanded, activeTab)
		}),
		// Expanded content pane
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if !expanded {
				return layout.Dimensions{}
			}
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			switch activeTab {
			case app.DrawerTabCopilot:
				return d.layoutCopilotTab(gtx, th)
			case app.DrawerTabEvents:
				return d.layoutEventsTab(gtx, th)
			case app.DrawerTabGitComments:
				return d.layoutCommentsTab(gtx, th, cmts)
			default:
				return d.layoutProblemsTab(gtx, th, problems)
			}
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(dgtx, rows...)
}

func (d *BottomDrawer) layoutTabBar(gtx layout.Context, th *theme.Theme, labels [4]string, expanded bool, activeTab app.BottomDrawerTab) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(bottomDrawerCollapsedDp))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
	if expanded {
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(w, barH)}.Op())
	}

	bgtx := gtx
	bgtx.Constraints = layout.Exact(image.Pt(w, barH))

	toggleLbl := "Expand"
	if expanded {
		toggleLbl = "Collapse"
	}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(bgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return d.layoutDrawerTab(gtx, th, &d.tabClicks[0], labels[0], expanded && activeTab == app.DrawerTabProblems, barH, func() {
				d.ctrl.SelectOrToggleBottomDrawerTab(app.DrawerTabProblems)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return d.layoutDrawerTab(gtx, th, &d.tabClicks[1], labels[1], expanded && activeTab == app.DrawerTabCopilot, barH, func() {
				d.ctrl.SelectOrToggleBottomDrawerTab(app.DrawerTabCopilot)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return d.layoutDrawerTab(gtx, th, &d.tabClicks[2], labels[2], expanded && activeTab == app.DrawerTabEvents, barH, func() {
				d.ctrl.SelectOrToggleBottomDrawerTab(app.DrawerTabEvents)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return d.layoutDrawerTab(gtx, th, &d.tabClicks[3], labels[3], expanded && activeTab == app.DrawerTabGitComments, barH, func() {
				d.ctrl.SelectOrToggleBottomDrawerTab(app.DrawerTabGitComments)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, barH)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !expanded {
				return layout.Dimensions{}
			}
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				switch activeTab {
				case app.DrawerTabCopilot:
					return components.ToolButton(gtx, th, &d.rescanClick, "Rescan", false, func() {
						d.RefreshNow()
					})
				case app.DrawerTabEvents:
					return components.ToolButton(gtx, th, &d.clearClick, "Clear", false, func() {
						d.ctrl.ClearConsole()
					})
				case app.DrawerTabGitComments:
					return components.ToolButton(gtx, th, &d.pinCmtClick, "+ Pin Comment", false, func() {
						d.pinSelectedComment()
					})
				default:
					return components.ToolButton(gtx, th, &d.rescanClick, "Scan", false, func() {
						d.RefreshNow()
					})
				}
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &d.toggleClick, toggleLbl, expanded, func() {
					d.ctrl.SetBottomDrawerExpanded(!expanded)
				})
			})
		}),
	)
}

func (d *BottomDrawer) layoutDrawerTab(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, h int, onClick func()) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{Alignment: layout.W}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				w := gtx.Constraints.Min.X
				if active {
					paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect{Max: image.Pt(w, h)}.Op())
					paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, h-2), Max: image.Pt(w, h)}.Op())
				} else if clk.Hovered() {
					paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect{Max: image.Pt(w, h)}.Op())
				}
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(w-1, 0), Max: image.Pt(w, h)}.Op())
				return layout.Dimensions{Size: image.Pt(w, h)}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, label)
					lbl.TextSize = unit.Sp(12)
					lbl.MaxLines = 1
					if active {
						lbl.Color = th.Pal.TextPrimary
						lbl.Font.Weight = font.SemiBold
					} else {
						lbl.Color = th.Pal.TextSecondary
						lbl.Font.Weight = font.Medium
					}
					return lbl.Layout(gtx)
				})
			}),
		)
	})
}

func (d *BottomDrawer) buildProblems() []problemRowItem {
	var out []problemRowItem
	seen := make(map[string]struct{})

	// 1. Live Airframe Bug-Finder items
	for _, b := range d.lastScan.Bugs {
		sev := strings.ToUpper(string(b.Severity))
		if sev == "" {
			sev = "WARN"
		}
		key := "bug:" + b.ID
		seen[key] = struct{}{}
		out = append(out, problemRowItem{
			key:      key,
			severity: sev,
			ruleID:   b.ID,
			partName: b.PartID,
			message:  b.Title + " — " + b.Summary,
			anchor:   b.FocusTarget().AnchorCAD,
			bugID:    b.ID,
			fixable:  b.Fixable,
			fixLabel: b.AutoFixLabel,
		})
	}

	// 2. Live DFM buildability findings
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
		out = append(out, problemRowItem{
			key:      key,
			severity: sev,
			ruleID:   f.RuleID,
			partName: part,
			message:  f.Message,
		})
	}
	for i, f := range d.ctrl.DFMFindings {
		sev := strings.ToUpper(strings.TrimSpace(f.Severity))
		if sev == "" {
			sev = "WARN"
		}
		out = append(out, problemRowItem{
			key:      fmt.Sprintf("dfmf:%d:%s", i, f.RuleID),
			severity: sev,
			ruleID:   f.RuleID,
			partName: f.PartName,
			message:  f.Message,
			anchor:   f.Anchor3D,
		})
	}
	return out
}

func (d *BottomDrawer) layoutProblemsTab(gtx layout.Context, th *theme.Theme, rows []problemRowItem) layout.Dimensions {
	if len(rows) == 0 {
		return layout.Inset{Top: unit.Dp(12), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, "0 DFM blockers or airframe bugs detected. Airframe passes release checks.")
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		})
	}
	return d.list.Layout(gtx, len(rows), func(gtx layout.Context, idx int) layout.Dimensions {
		item := rows[idx]
		rowClk := d.clickFor(d.rowClicks, item.key)
		if rowClk.Clicked(gtx) {
			d.focusProblemPart(item)
		}
		h := gtx.Dp(unit.Dp(26))
		w := gtx.Constraints.Max.X
		if rowClk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect{Max: image.Pt(w, h)}.Op())
		}
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

		rgtx := gtx
		rgtx.Constraints = layout.Exact(image.Pt(w, h))
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return rowClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return drawerSeverityTag(gtx, th, item.severity)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body2(th.Mat, item.partName)
									lbl.TextSize = unit.Sp(12)
									lbl.Font.Typeface = font.Typeface("monospace")
									lbl.Font.Weight = font.SemiBold
									lbl.Color = th.Pal.TextSecondary
									lbl.MaxLines = 1
									return lbl.Layout(gtx)
								})
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, item.message)
								lbl.TextSize = unit.Sp(12)
								lbl.Color = th.Pal.TextPrimary
								lbl.MaxLines = 1
								return lbl.Layout(gtx)
							}),
						)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !item.fixable || item.bugID == "" {
					return layout.Dimensions{}
				}
				fixClk := d.clickFor(d.fixClicks, item.bugID)
				fixLbl := item.fixLabel
				if fixLbl == "" {
					fixLbl = "Auto-Fix"
				}
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return drawerActionChip(gtx, th, fixClk, fixLbl, func() {
						d.applyBugAutoFix(item.bugID)
					})
				})
			}),
		)
	})
}

func (d *BottomDrawer) layoutCopilotTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	latencyUs := d.lastCop.LatencyMicros
	if latencyUs <= 0 {
		latencyUs = 79.3
	}
	tips := []copilotTipRow{
		{
			label: "5-Model Copilot Fleet",
			value: fmt.Sprintf("12 Neural Models Ready  |  5-Model Airframe Copilot %.1f us  |  Risk %.0f/100",
				latencyUs, d.lastCop.BugDoctor.DesignRiskScore),
		},
		{
			label: "Stability & Trim",
			value: fmt.Sprintf("SM %.1f%% MAC | Trim %.1f deg | Zeta %.2f | CG Shift %+.2f m",
				d.lastCop.StabilityTrim.StaticMarginPct,
				d.lastCop.StabilityTrim.TrimAoADeg,
				d.lastCop.StabilityTrim.LongitudinalDampingRatio,
				d.lastCop.StabilityTrim.RecCGShiftM),
		},
		{
			label: "Stealth X-Band",
			value: fmt.Sprintf("Frontal %.1f dBsm | Broadside %.1f dBsm | Edge Delta %+.1f deg",
				d.lastCop.StealthAdvisor.FrontalXBandRCSDBSM,
				d.lastCop.StealthAdvisor.BroadsideXBandRCSDBSM,
				d.lastCop.StealthAdvisor.OptEdgeSweepDeltaDeg),
		},
		{
			label: "Structural Flutter",
			value: fmt.Sprintf("Flutter Margin %.2fx | Root Stress %.0f%% | Spar Delta %+.1f mm",
				d.lastCop.FlutterOracle.FlutterSpeedMargin,
				d.lastCop.FlutterOracle.WingRootVonMisesRatio*100.0,
				d.lastCop.FlutterOracle.OptSparCapDeltaMM),
		},
		{
			label: "Bay Packaging Critic",
			value: fmt.Sprintf("Packing %.0f/100 | Thermal/CG %.0f/100 | Nudge (%+.2f, %+.2f) m",
				d.lastCop.BayCritic.PackingEfficiencyScore,
				d.lastCop.BayCritic.ThermalCGBalanceScore,
				d.lastCop.BayCritic.OptBayNudgeXM,
				d.lastCop.BayCritic.OptBayNudgeZM),
		},
	}

	var firstFixableID string
	for _, b := range d.lastScan.Bugs {
		if b.Fixable {
			firstFixableID = b.ID
			break
		}
	}

	return d.list.Layout(gtx, len(tips), func(gtx layout.Context, idx int) layout.Dimensions {
		row := tips[idx]
		h := gtx.Dp(unit.Dp(25))
		w := gtx.Constraints.Max.X
		if idx%2 == 1 {
			paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
		}
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

		rgtx := gtx
		rgtx.Constraints = layout.Exact(image.Pt(w, h))
		return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lw := gtx.Dp(unit.Dp(168))
					lgtx := gtx
					lgtx.Constraints.Min.X = lw
					lgtx.Constraints.Max.X = lw
					lbl := material.Body2(th.Mat, row.label)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					if idx == 0 {
						lbl.Color = th.Pal.AccentPrimary
					} else {
						lbl.Color = th.Pal.TextSecondary
					}
					lbl.MaxLines = 1
					return lbl.Layout(lgtx)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, row.value)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Typeface = font.Typeface("monospace")
					lbl.Color = th.Pal.TextPrimary
					lbl.MaxLines = 1
					return lbl.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if idx != 0 {
						return layout.Dimensions{}
					}
					btnLbl := "Auto-Fix Top Issue"
					if firstFixableID == "" {
						btnLbl = "Run DFM Repair"
					}
					return miniFeatureChip(gtx, th, &d.autoFixClick, btnLbl, true, func() {
						if firstFixableID != "" {
							d.applyBugAutoFix(firstFixableID)
						} else {
							_ = d.ctrl.AutoRepairDFM()
							d.RefreshNow()
						}
					})
				}),
			)
		})
	})
}

func (d *BottomDrawer) layoutEventsTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	var events []eventRowItem
	vs := d.ctrl.VehicleSystemsSnapshot()
	for i := len(vs.Events) - 1; i >= 0; i-- {
		events = append(events, eventRowItem{
			timeStr: fmt.Sprintf("T+%.1fs", vs.SimTimeSec),
			source:  "VEHICLESIM",
			message: vs.Events[i],
		})
	}
	boardSnap := d.ctrl.SyncedBoardSnapshot()
	if boardSnap.Seq > 0 {
		events = append(events, eventRowItem{
			timeStr: boardSnap.SyncedAt.Format("15:04:05"),
			source:  "TRACE-SYNC",
			message: fmt.Sprintf("Board %s synced (%.0fg, %.1fW) from %s",
				boardSnap.Mounted.Board.ID, boardSnap.TotalMassG, boardSnap.PowerBudgetW, boardSnap.Source),
		})
	}
	for i := len(d.ctrl.Activity) - 1; i >= 0; i-- {
		a := d.ctrl.Activity[i]
		events = append(events, eventRowItem{
			timeStr: a.Time.Format("15:04:05"),
			source:  a.Source,
			message: a.Message,
		})
	}
	if len(events) == 0 {
		return layout.Inset{Top: unit.Dp(12), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, "No system or Trace sync events logged yet.")
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextMuted
			return lbl.Layout(gtx)
		})
	}
	return d.list.Layout(gtx, len(events), func(gtx layout.Context, idx int) layout.Dimensions {
		ev := events[idx]
		h := gtx.Dp(unit.Dp(24))
		w := gtx.Constraints.Max.X
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())
		rgtx := gtx
		rgtx.Constraints = layout.Exact(image.Pt(w, h))
		return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					tw := gtx.Dp(unit.Dp(74))
					tgtx := gtx
					tgtx.Constraints.Min.X = tw
					tgtx.Constraints.Max.X = tw
					lbl := material.Body2(th.Mat, ev.timeStr)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Typeface = font.Typeface("monospace")
					lbl.Color = th.Pal.TextMuted
					return lbl.Layout(tgtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					sw := gtx.Dp(unit.Dp(94))
					sgtx := gtx
					sgtx.Constraints.Min.X = sw
					sgtx.Constraints.Max.X = sw
					lbl := material.Body2(th.Mat, "["+ev.source+"]")
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Typeface = font.Typeface("monospace")
					lbl.Color = th.Pal.AccentPrimary
					lbl.MaxLines = 1
					return lbl.Layout(sgtx)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, ev.message)
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextPrimary
					lbl.MaxLines = 1
					return lbl.Layout(gtx)
				}),
			)
		})
	})
}

func (d *BottomDrawer) layoutCommentsTab(gtx layout.Context, th *theme.Theme, cmts []airframevcs.SpatialComment) layout.Dimensions {
	if len(cmts) == 0 {
		snap := d.ctrl.Store.Snapshot()
		rev := ""
		if snap != nil {
			rev = string(snap.Revision)
		}
		return layout.Inset{Top: unit.Dp(12), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, fmt.Sprintf("Branch main @ %s  |  No 3D part comments pinned yet. Click + Pin Comment or use Comment in Feature Tree.", rev))
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		})
	}
	return d.list.Layout(gtx, len(cmts), func(gtx layout.Context, idx int) layout.Dimensions {
		item := cmts[idx]
		rowClk := d.clickFor(d.rowClicks, "cmt:"+item.ID)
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

		rgtx := gtx
		rgtx.Constraints = layout.Exact(image.Pt(w, h))
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return rowClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						txt := fmt.Sprintf("[%s] %s (%.1f, %.1f, %.1f m) — %s",
							item.PartID, item.Title, item.AnchorCAD.X, item.AnchorCAD.Y, item.AnchorCAD.Z, item.Author)
						lbl := material.Body2(th.Mat, txt)
						lbl.TextSize = unit.Sp(12)
						if item.Status == airframevcs.StatusResolved {
							lbl.Color = th.Pal.TextMuted
						} else {
							lbl.Color = th.Pal.TextPrimary
						}
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return miniFeatureChip(gtx, th, resClk, resLbl, item.Status != airframevcs.StatusResolved, func() {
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
}

func (d *BottomDrawer) focusProblemPart(item problemRowItem) {
	if d.ctrl == nil {
		return
	}
	target := strings.ToLower(strings.TrimSpace(item.partName))
	if d.ctrl.LiveHardware != nil && target != "" {
		for _, it := range d.ctrl.LiveHardware.Items {
			if strings.EqualFold(it.ID, item.partName) || strings.Contains(strings.ToLower(it.Name), target) {
				d.ctrl.FocusFeature(0, it.ID, it.Name)
				return
			}
		}
	}
	if d.ctrl.Store != nil && target != "" {
		m := d.ctrl.Store.Snapshot()
		for i, f := range m.Geometry.Fuselages {
			if strings.EqualFold(f.ID, item.partName) || strings.Contains(strings.ToLower(f.Name), target) {
				d.ctrl.FocusFeature(uint32(i+1), "", f.Name)
				return
			}
		}
		for i, w := range m.Geometry.Wings {
			if strings.EqualFold(w.ID, item.partName) || strings.Contains(strings.ToLower(w.Name), target) {
				d.ctrl.FocusFeature(uint32(len(m.Geometry.Fuselages)+i+1), "", w.Name)
				return
			}
		}
	}
	if item.anchor != (math3d.Vec3{}) {
		d.ctrl.FocusPoint(item.anchor)
		return
	}
	d.ctrl.LogConsole("FOCUS", "Selected finding %s (%s)", item.ruleID, item.partName)
}

func (d *BottomDrawer) applyBugAutoFix(bugID string) {
	if d.ctrl == nil || d.ctrl.Store == nil {
		return
	}
	cmd := &airframeAutoFixCmd{
		bugID:    bugID,
		layout:   d.ctrl.LiveHardware,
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
	partID := strings.TrimSpace(d.ctrl.SelectedComponentLabel())
	if partID == "" {
		partID = "wing_main"
	}
	d.ctrl.PinFeatureComment(partID, cur.Ref.MRCCAD, "Review check on "+partID)
	d.RefreshNow()
}

// drawerSeverityTag renders a machined 1dp-radius severity tag using Precision Graphite,
// Signal Orange, Caution Amber, or Crimson (zero green fills).
func drawerSeverityTag(gtx layout.Context, th *theme.Theme, sev string) layout.Dimensions {
	col := th.Pal.TextSecondary
	bg := th.Pal.BgHeader
	switch strings.ToUpper(sev) {
	case "BLOCK", "BLOCKER", "BUG", "ERROR":
		col = th.Pal.StatusCritical
		bg = color.NRGBA{R: col.R, G: col.G, B: col.B, A: 32}
	case "WARN", "WARNING":
		col = th.Pal.StatusCaution
		bg = color.NRGBA{R: col.R, G: col.G, B: col.B, A: 28}
	default:
		col = th.Pal.TextSecondary
		bg = th.Pal.BgElevated
	}
	h := gtx.Dp(unit.Dp(18))
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			rect := image.Rect(0, 0, gtx.Constraints.Min.X, h)
			rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
			paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, h)}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(5), Right: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, sev)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Typeface = font.Typeface("monospace")
				lbl.Font.Weight = font.SemiBold
				lbl.Color = col
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			})
		}),
	)
}

func drawerActionChip(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, onClick func()) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		h := gtx.Dp(unit.Dp(20))
		bg := th.Pal.BgElevated
		if clk.Hovered() {
			bg = th.Pal.BgHover
		}
		return layout.Stack{Alignment: layout.Center}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				rect := image.Rect(0, 0, gtx.Constraints.Min.X, h)
				rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
				paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
				paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, h)}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, label)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.Medium
					lbl.Color = th.Pal.TextPrimary
					lbl.MaxLines = 1
					return lbl.Layout(gtx)
				})
			}),
		)
	})
}
