package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// NearestProjectedSnapNode projects all 3D NODES snap points of m into viewport
// pixel space and returns the closest snap node within maxRadiusPx of screenPos,
// skipping nodes belonging to excludeCompID.
func NearestProjectedSnapNode(
	cam camera.State,
	m *model.AircraftModel,
	excludeCompID string,
	screenPos f32.Point,
	physW, physH int,
	maxRadiusPx float32,
) (parenting.SnapNode, bool) {
	if m == nil || physW < 2 || physH < 2 || maxRadiusPx <= 0 {
		return parenting.SnapNode{}, false
	}
	nodes := parenting.GenerateSnapNodes(m)
	bestDist := float64(maxRadiusPx) + 1.0
	bestIdx := -1
	for i, n := range nodes {
		if excludeCompID != "" && n.ComponentID == excludeCompID {
			continue
		}
		pt, ok := projectWorldToScreen(cam, n.PositionCAD, physW, physH)
		if !ok {
			continue
		}
		d := math.Hypot(float64(pt.X-screenPos.X), float64(pt.Y-screenPos.Y))
		if d <= float64(maxRadiusPx) && d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return parenting.SnapNode{}, false
	}
	return nodes[bestIdx], true
}

func (p *ViewportPanel) selectedComponentIDForSnap(m *model.AircraftModel) string {
	if p == nil || p.ctrl == nil || m == nil || p.ctrl.SelectedComp == 0 {
		return ""
	}
	sel := int(p.ctrl.SelectedComp)
	nFus := len(m.Geometry.Fuselages)
	if sel >= 1 && sel <= nFus {
		return m.Geometry.Fuselages[sel-1].ID
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		return m.Geometry.Wings[wIdx].ID
	}
	return ""
}

// drawAttachSnapNodesOverlay renders live 3D NODES attachment snap markers
// whenever the user enables the NODES toggle in the viewport bottom-left bar.
func (p *ViewportPanel) drawAttachSnapNodesOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	if p == nil || p.ctrl == nil || !p.ctrl.Viewport.AttachSnapNodes || p.ctrl.LiveFlyActive || p.ctrl.Viewport.ShowFlightHUD {
		return
	}
	if physW < 2 || physH < 2 {
		return
	}
	cur := p.ctrl.ActiveModelSnapshot()
	if cur == nil {
		return
	}
	nodes := parenting.GenerateSnapNodes(cur)
	if len(nodes) == 0 {
		return
	}

	excludeID := p.selectedComponentIDForSnap(cur)
	var nearestID string
	if p.ov.gizmoPivotValid {
		if target, _, ok := parenting.FindNearestSnapNode(nodes, p.ov.gizmoPivotOrigin, excludeID, 1.5); ok {
			nearestID = target.ID
		}
	}

	haloCol := th.Pal.BgCanvas
	haloCol.A = 0xD8
	mutedCol := th.Pal.TextMuted
	mutedCol.A = 0x88

	var activeNode parenting.SnapNode
	var activePt f32.Point
	hasActive := false

	for _, n := range nodes {
		pt, ok := projectWorldToScreen(cam, n.PositionCAD, physW, physH)
		if !ok {
			continue
		}
		if pt.X < 6 || pt.X > float32(physW-6) || pt.Y < 6 || pt.Y > float32(physH-6) {
			continue
		}
		isSelf := excludeID != "" && n.ComponentID == excludeID
		isTarget := n.ID == nearestID && nearestID != ""

		fillCol := pal.steelBlue
		radius := float32(4.2)
		if n.Kind == parenting.NodeWingTip || n.Kind == parenting.NodeNose || n.Kind == parenting.NodeTail {
			fillCol = pal.signalOrange
			radius = 5.0
		}
		if isSelf {
			fillCol = mutedCol
			radius = 3.2
		}
		if isTarget {
			fillCol = pal.signalOrange
			radius = 6.2
			activeNode = n
			activePt = pt
			hasActive = true
		}

		drawSnapNodeDiamond(gtx.Ops, pt, radius+1.5, haloCol)
		drawSnapNodeDiamond(gtx.Ops, pt, radius, fillCol)
		if isTarget {
			drawCircleStroke(gtx.Ops, pt, radius+4.2, pal.signalOrange, 1.8)
		}
	}

	if hasActive {
		tag := fmt.Sprintf("%s  U:%.2f W:%.2f", activeNode.Label, activeNode.U, activeNode.W)
		if activeNode.AttachMode == parenting.AttachTip {
			tag = fmt.Sprintf("%s  [TIP]", activeNode.Label)
		}
		macro := op.Record(gtx.Ops)
		ngtx := gtx
		ngtx.Constraints.Min = image.Point{}
		ngtx.Constraints.Max = image.Pt(gtx.Dp(unit.Dp(260)), gtx.Dp(unit.Dp(26)))
		dims := layoutIndustrialHUDPlate(ngtx, th, func(gtx layout.Context) layout.Dimensions {
			lbl := components.Label(th, tag)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = th.Pal.TextPrimary
			lbl.MaxLines = 1
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return lbl.Layout(gtx, th)
			})
		})
		call := macro.Stop()

		lx := int(activePt.X) + 12
		ly := int(activePt.Y) - dims.Size.Y/2
		if lx+dims.Size.X > physW-8 {
			lx = int(activePt.X) - dims.Size.X - 12
		}
		if lx < 8 {
			lx = 8
		}
		if ly < 8 {
			ly = 8
		}
		if ly+dims.Size.Y > physH-8 {
			ly = physH - dims.Size.Y - 8
		}
		off := op.Offset(image.Pt(lx, ly)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
	}
}

func drawSnapNodeDiamond(ops *op.Ops, center f32.Point, radius float32, col color.NRGBA) {
	var path clip.Path
	path.Begin(ops)
	path.MoveTo(f32.Pt(center.X, center.Y-radius))
	path.LineTo(f32.Pt(center.X+radius, center.Y))
	path.LineTo(f32.Pt(center.X, center.Y+radius))
	path.LineTo(f32.Pt(center.X-radius, center.Y))
	path.Close()
	paint.FillShape(ops, col, clip.Outline{Path: path.End()}.Op())
}
