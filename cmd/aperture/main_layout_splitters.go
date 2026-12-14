package main

import (
	"image"
	"math"
	"strings"
	"sync"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

const (
	minRightDockWidthDp  = 280
	maxRightDockWidthDp  = 520
	minCenterViewportDp  = 360
	dockSplitterHitDp    = 6
	minSplitPaneWidthDp  = 220
	minSplitPaneHeightDp = 140
)

var dockNodeSplitters sync.Map // map[*dock.Node]*components.DragSplitter

func getDockNodeSplitter(n *dock.Node) *components.DragSplitter {
	if v, ok := dockNodeSplitters.Load(n); ok {
		return v.(*components.DragSplitter)
	}
	sp := &components.DragSplitter{}
	actual, _ := dockNodeSplitters.LoadOrStore(n, sp)
	return actual.(*components.DragSplitter)
}

func clampRightDockWidthDp(widthDp, winWidthDp, leftUsedDp float32) float32 {
	if widthDp < minRightDockWidthDp {
		widthDp = minRightDockWidthDp
	}
	maxW := float32(maxRightDockWidthDp)
	if winWidthDp > 0 {
		avail := winWidthDp - leftUsedDp - minCenterViewportDp
		if avail < minRightDockWidthDp {
			avail = minRightDockWidthDp
		}
		if avail < maxW {
			maxW = avail
		}
	}
	if widthDp > maxW {
		widthDp = maxW
	}
	return widthDp
}

func clampDockSplitRatio(ratio float32, totalPx, minFirstPx, minSecondPx int) float32 {
	if ratio < 0.15 {
		ratio = 0.15
	}
	if ratio > 0.85 {
		ratio = 0.85
	}
	if totalPx <= 0 {
		return ratio
	}
	lo := float32(0.15)
	hi := float32(0.85)
	if minFirstPx > 0 && minSecondPx > 0 && totalPx > minFirstPx+minSecondPx {
		lo = max(lo, float32(minFirstPx)/float32(totalPx))
		hi = min(hi, 1.0-float32(minSecondPx)/float32(totalPx))
	}
	if lo > hi {
		return 0.5
	}
	if ratio < lo {
		return lo
	}
	if ratio > hi {
		return hi
	}
	return ratio
}

func truncateMenuLabel(s string, maxRunes int) string {
	if maxRunes <= 1 {
		return s
	}
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes-1]) + "…"
}

type headerTier struct {
	searchLbl   string
	presetRunes int
	shortDocks  bool
	hideSearch  bool
}

// buildMenuBarRightCluster measures the right-aligned header cluster with progressive
// compression so Explorer | Loop 2D | Console | Inspector | Light never clips off-screen.
func (s *ideShell) buildMenuBarRightCluster(gtx layout.Context, totalW, barH, availRightW int) (op.CallOp, layout.Dimensions, int) {
	themeLbl := "Light"
	if !s.th.Dark {
		themeLbl = "Dark"
	}
	rawAircraftName := s.ctrl.ActiveAircraftShortName()
	tiers := []headerTier{
		{searchLbl: "Search commands & parts (Ctrl+K)", presetRunes: 22, shortDocks: false},
		{searchLbl: "Ctrl+K", presetRunes: 18, shortDocks: false},
		{searchLbl: "Ctrl+K", presetRunes: 12, shortDocks: true},
		{searchLbl: "", presetRunes: 10, shortDocks: true, hideSearch: true},
	}
	startTier := 0
	if totalW < gtx.Dp(unit.Dp(1560)) {
		startTier = 1
	}

	build := func(tier headerTier) (op.CallOp, layout.Dimensions, int) {
		dockButtons := []struct {
			id     string
			label  string
			active bool
			cmd    string
		}{
			{"dock_exp", "Explorer", s.ctrl.ShowLeftDock, "toggle_left_dock"},
			{"dock_loop", "Loop 2D", s.ctrl.ShowLoopEditor, "toggle_loop_editor"},
			{"dock_dfm", "Console", s.ctrl.ShowBottomDock, "toggle_bottom_dock"},
			{"dock_insp", "Inspector", s.ctrl.ShowRightDock, "toggle_right_dock"},
		}
		if tier.shortDocks {
			dockButtons[0].label = "Exp"
			dockButtons[1].label = "Loop"
			dockButtons[2].label = "Log"
			dockButtons[3].label = "Insp"
		}
		presetLbl := truncateMenuLabel(rawAircraftName, tier.presetRunes) + " ▾"

		macro := op.Record(gtx.Ops)
		rgtx := gtx
		rgtx.Constraints.Min = image.Point{}
		rgtx.Constraints.Max = image.Pt(totalW, barH)
		pickerRelX := 0
		rightChildren := make([]layout.FlexChild, 0, 7+len(dockButtons))
		if s.ctrl != nil && isFreeEvalLicenseStatus(s.ctrl.LicenseStatus()) {
			rightChildren = append(rightChildren,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := s.layoutFreeEvalPill(gtx, barH)
					pickerRelX += d.Size.X
					return d
				}),
			)
		}
		if !tier.hideSearch {
			rightChildren = append(rightChildren,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := components.Button(gtx, s.th, s.getClick("tb_cmd_palette"), tier.searchLbl, components.ButtonGhost, components.ButtonCompact, s.ctrl.IsCmdPaletteOpen(), func() {
						s.cmdPalette.Open()
					})
					pickerRelX += d.Size.X
					return d
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := components.ToolSep(gtx, s.th)
					pickerRelX += d.Size.X
					return d
				}),
			)
		}
		rightChildren = append(rightChildren,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, s.th, s.getClick("tb_aircraft_picker"), presetLbl, components.ButtonGhost, components.ButtonCompact, s.aircraftPickerOpen, func() {
					s.dispatchCommand("open_aircraft_picker")
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolSep(gtx, s.th)
			}),
		)
		for i := 0; i < len(dockButtons); i++ {
			b := dockButtons[i]
			rightChildren = append(rightChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(1), Right: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, s.th, s.getClick(b.id), b.label, components.ButtonGhost, components.ButtonCompact, b.active, func() {
						s.dispatchCommand(b.cmd)
					})
				})
			}))
		}
		rightChildren = append(rightChildren,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolSep(gtx, s.th)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, s.th, s.getClick("tb_theme_toggle"), themeLbl, components.ButtonGhost, components.ButtonCompact, false, func() {
						s.dispatchCommand("toggle_theme")
					})
				})
			}),
		)
		dims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx, rightChildren...)
		call := macro.Stop()
		return call, dims, pickerRelX
	}

	var rightCall op.CallOp
	var rightDims layout.Dimensions
	var pickerRelX int
	for ti := startTier; ti < len(tiers); ti++ {
		rightCall, rightDims, pickerRelX = build(tiers[ti])
		if rightDims.Size.X <= availRightW || ti == len(tiers)-1 {
			break
		}
	}
	return rightCall, rightDims, pickerRelX
}

func layoutVerticalSplitter6dp(gtx layout.Context, s *ideShell, sp *components.DragSplitter, deltaPx *int) layout.Dimensions {
	return sp.LayoutVertical(gtx, s.th, deltaPx)
}

func layoutHorizontalSplitter6dp(gtx layout.Context, s *ideShell, sp *components.DragSplitter, deltaPx *int) layout.Dimensions {
	return sp.LayoutHorizontal(gtx, s.th, deltaPx)
}

// layoutDockNode recursively renders a dock.Node split tree with draggable 6dp resize
// splitters and clamped min/max pane sizes (used by Simulate, Flight, and Release splits).
func (s *ideShell) layoutDockNode(gtx layout.Context, n *dock.Node) layout.Dimensions {
	if n == nil {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	if !n.IsSplit || n.First == nil || n.Second == nil || n.FixedFirstDp > 0 || n.FixedSecondDp > 0 {
		return n.Layout(gtx, s.th, s.registry)
	}
	sp := getDockNodeSplitter(n)
	if n.Axis == dock.AxisVertical {
		totalH := gtx.Constraints.Max.Y
		splitH := max(dockSplitterHitDp, gtx.Dp(unit.Dp(dockSplitterHitDp)))
		avail := max(2, totalH-splitH)
		minPane := gtx.Dp(unit.Dp(minSplitPaneHeightDp))
		n.Ratio = clampDockSplitRatio(n.Ratio, avail, minPane, minPane)
		firstH := int(math.Round(float64(avail) * float64(n.Ratio)))
		secondH := max(1, avail-firstH)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				fgtx := gtx
				fgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, firstH))
				return s.layoutDockNode(fgtx, n.First)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var dy int
				dims := layoutHorizontalSplitter6dp(gtx, s, sp, &dy)
				if dy != 0 && avail > 0 {
					n.Ratio = clampDockSplitRatio(n.Ratio+float32(dy)/float32(avail), avail, minPane, minPane)
				}
				return dims
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				sgtx := gtx
				sgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, secondH))
				return s.layoutDockNode(sgtx, n.Second)
			}),
		)
	}
	totalW := gtx.Constraints.Max.X
	splitW := max(dockSplitterHitDp, gtx.Dp(unit.Dp(dockSplitterHitDp)))
	avail := max(2, totalW-splitW)
	minPane := gtx.Dp(unit.Dp(minSplitPaneWidthDp))
	n.Ratio = clampDockSplitRatio(n.Ratio, avail, minPane, minPane)
	firstW := int(math.Round(float64(avail) * float64(n.Ratio)))
	secondW := max(1, avail-firstW)
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			fgtx := gtx
			fgtx.Constraints = layout.Exact(image.Pt(firstW, gtx.Constraints.Max.Y))
			return s.layoutDockNode(fgtx, n.First)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var dx int
			dims := layoutVerticalSplitter6dp(gtx, s, sp, &dx)
			if dx != 0 && avail > 0 {
				n.Ratio = clampDockSplitRatio(n.Ratio+float32(dx)/float32(avail), avail, minPane, minPane)
			}
			return dims
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sgtx := gtx
			sgtx.Constraints = layout.Exact(image.Pt(secondW, gtx.Constraints.Max.Y))
			return s.layoutDockNode(sgtx, n.Second)
		}),
	)
}
