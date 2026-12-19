package main

import (
	"image"
	"math"
	"strings"
	"sync"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

const (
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
				dims := sp.LayoutHorizontal(gtx, s.th, &dy)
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
			dims := sp.LayoutVertical(gtx, s.th, &dx)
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
