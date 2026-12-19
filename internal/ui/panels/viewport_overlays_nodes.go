package panels

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type viewportSnapNodeCache struct {
	valid    bool
	sceneVer uint64
	modelPtr *model.AircraftModel
	nodes    []parenting.SnapNode

	projValid bool
	projCam   camera.State
	projW     int
	projH     int
	projPts   []f32.Point
	projOK    []bool

	tagValid bool
	tagID    string
	tagDrag  bool
	tagDistQ int
	tagStr   string
}

func (p *ViewportPanel) cachedSnapNodes(cur *model.AircraftModel) []parenting.SnapNode {
	if cur == nil {
		return nil
	}
	sceneVer := uint64(0)
	if p.ctrl != nil {
		sceneVer = p.ctrl.SceneVersion()
	}
	sc := &p.ov.snapCache
	if sc.valid && sc.sceneVer == sceneVer && sc.modelPtr == cur {
		return sc.nodes
	}
	sc.nodes = parenting.GenerateSnapNodes(cur)
	sc.sceneVer = sceneVer
	sc.modelPtr = cur
	sc.valid = true
	sc.projValid = false
	sc.tagValid = false
	return sc.nodes
}

func (p *ViewportPanel) cachedProjectedSnapNodes(
	cam camera.State,
	cur *model.AircraftModel,
	physW, physH int,
) ([]parenting.SnapNode, []f32.Point, []bool) {
	nodes := p.cachedSnapNodes(cur)
	if len(nodes) == 0 {
		return nil, nil, nil
	}
	sc := &p.ov.snapCache
	if sc.projValid && sc.projCam == cam && sc.projW == physW && sc.projH == physH && len(sc.projPts) == len(nodes) {
		return nodes, sc.projPts, sc.projOK
	}
	if cap(sc.projPts) < len(nodes) {
		sc.projPts = make([]f32.Point, len(nodes))
		sc.projOK = make([]bool, len(nodes))
	} else {
		sc.projPts = sc.projPts[:len(nodes)]
		sc.projOK = sc.projOK[:len(nodes)]
	}
	for i, n := range nodes {
		sc.projPts[i], sc.projOK[i] = projectWorldToScreen(cam, n.PositionCAD, physW, physH)
	}
	sc.projCam = cam
	sc.projW = physW
	sc.projH = physH
	sc.projValid = true
	return nodes, sc.projPts, sc.projOK
}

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
	if nIdx, ok := p.ctrl.ResolveNacelleIndex(p.ctrl.SelectedComp); ok && nIdx >= 0 && nIdx < len(m.Geometry.Nacelles) {
		return m.Geometry.Nacelles[nIdx].ID
	}
	return ""
}

// ResolveGizmoDragSnap finds the active 3D NODES snap candidate for live gizmo
// drag or hover feedback. During an active move drag it prioritizes screen-space
// NearestProjectedSnapNode around cursorPos, then falls back to 3D proximity to
// gizmoPivot so off-cursor axis drags still lock onto adjacent anchor nodes.
func ResolveGizmoDragSnap(
	cam camera.State,
	m *model.AircraftModel,
	excludeCompID string,
	cursorPos f32.Point,
	gizmoPivot math3d.Vec3,
	gizmoPivotValid bool,
	draggingMove bool,
	physW, physH int,
) (parenting.SnapNode, float64, bool) {
	if m == nil || physW < 2 || physH < 2 {
		return parenting.SnapNode{}, 0, false
	}
	if draggingMove {
		if target, ok := NearestProjectedSnapNode(cam, m, excludeCompID, cursorPos, physW, physH, 48.0); ok {
			distM := 0.0
			if gizmoPivotValid {
				distM = target.PositionCAD.Sub(gizmoPivot).Norm()
			}
			return target, distM, true
		}
	}
	if cursorPos.X > 0 || cursorPos.Y > 0 {
		if target, ok := NearestProjectedSnapNode(cam, m, excludeCompID, cursorPos, physW, physH, 28.0); ok {
			distM := 0.0
			if gizmoPivotValid {
				distM = target.PositionCAD.Sub(gizmoPivot).Norm()
			}
			return target, distM, true
		}
	}
	if gizmoPivotValid {
		nodes := parenting.GenerateSnapNodes(m)
		if target, distM, ok := parenting.FindNearestSnapNode(nodes, gizmoPivot, excludeCompID, 1.5); ok {
			return target, distM, true
		}
	}
	return parenting.SnapNode{}, 0, false
}

// ApplySnapNodeParenting merges a new child->target attachment into the
// controller's Wave 4 parenting list and commits it via ApplyParentingAttachments
// so Undo/Redo history is preserved via CommitEditInteractive.
func ApplySnapNodeParenting(ctrl *app.Controller, childID string, target parenting.SnapNode) (*parenting.ResolvedHierarchy, error) {
	if ctrl == nil {
		return nil, errors.New("parenting: nil controller")
	}
	if childID == "" || target.ComponentID == "" {
		return nil, errors.New("parenting: child and target component IDs are required")
	}
	if childID == target.ComponentID {
		return nil, errors.New("parenting: cannot attach a component to itself")
	}
	existing := ctrl.Wave4ParentingSpecs()
	merged := make([]parenting.AttachmentSpec, 0, len(existing)+1)
	for _, sp := range existing {
		if sp.ChildID == childID {
			continue
		}
		merged = append(merged, sp)
	}
	merged = append(merged, target.AttachmentForChild(childID))
	return ctrl.ApplyParentingAttachments(merged)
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
	nodes, projPts, projOK := p.cachedProjectedSnapNodes(cam, cur, physW, physH)
	if len(nodes) == 0 {
		return
	}

	excludeID := p.selectedComponentIDForSnap(cur)
	draggingMove := p.gizmoAxis >= 0 && p.gizmoMode == "move"
	var nearestIdx = -1
	var nearestDistM float64

	// Find nearest snap node using the already-projected 2D points (zero NURBS/airfoil re-eval).
	cursorPos := p.lastPos
	searchProjected := func(maxR float64) int {
		bestDistSq := maxR * maxR
		best := -1
		for i, n := range nodes {
			if !projOK[i] || (excludeID != "" && n.ComponentID == excludeID) {
				continue
			}
			dx := float64(projPts[i].X - cursorPos.X)
			dy := float64(projPts[i].Y - cursorPos.Y)
			dSq := dx*dx + dy*dy
			if dSq <= bestDistSq {
				bestDistSq = dSq
				best = i
			}
		}
		return best
	}

	if draggingMove {
		if idx := searchProjected(48.0); idx >= 0 {
			nearestIdx = idx
			if p.ov.gizmoPivotValid {
				nearestDistM = nodes[idx].PositionCAD.Sub(p.ov.gizmoPivotOrigin).Norm()
			}
		}
	}
	if nearestIdx < 0 && (cursorPos.X > 0 || cursorPos.Y > 0) {
		if idx := searchProjected(28.0); idx >= 0 {
			nearestIdx = idx
			if p.ov.gizmoPivotValid {
				nearestDistM = nodes[idx].PositionCAD.Sub(p.ov.gizmoPivotOrigin).Norm()
			}
		}
	}
	if nearestIdx < 0 && p.ov.gizmoPivotValid {
		if target, distM, ok := parenting.FindNearestSnapNode(nodes, p.ov.gizmoPivotOrigin, excludeID, 1.5); ok {
			for i := range nodes {
				if nodes[i].ID == target.ID {
					nearestIdx = i
					nearestDistM = distM
					break
				}
			}
		}
	}

	haloCol := th.Pal.BgCanvas
	haloCol.A = 0xD8
	mutedCol := th.Pal.TextMuted
	mutedCol.A = 0x88

	var activeNode parenting.SnapNode
	var activePt f32.Point
	hasActive := false

	for i, n := range nodes {
		if !projOK[i] {
			continue
		}
		pt := projPts[i]
		if pt.X < 6 || pt.X > float32(physW-6) || pt.Y < 6 || pt.Y > float32(physH-6) {
			continue
		}
		isSelf := excludeID != "" && n.ComponentID == excludeID
		isTarget := i == nearestIdx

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
		if draggingMove && p.ov.gizmoPivotValid {
			if pivotPt, ok := projectWorldToScreen(cam, p.ov.gizmoPivotOrigin, physW, physH); ok {
				var tether clip.Path
				tether.Begin(gtx.Ops)
				tether.MoveTo(pivotPt)
				tether.LineTo(activePt)
				paint.FillShape(gtx.Ops, pal.signalOrange, clip.Stroke{Path: tether.End(), Width: 1.6}.Op())
			}
		}

		sc := &p.ov.snapCache
		distQ := int(math.Round(nearestDistM * 100.0))
		var tag string
		if sc.tagValid && sc.tagID == activeNode.ID && sc.tagDrag == draggingMove && (!draggingMove || sc.tagDistQ == distQ) {
			tag = sc.tagStr
		} else {
			tag = fmt.Sprintf("%s  U:%.2f W:%.2f", activeNode.Label, activeNode.U, activeNode.W)
			if activeNode.AttachMode == parenting.AttachTip {
				tag = fmt.Sprintf("%s  [TIP]", activeNode.Label)
			}
			if draggingMove {
				tag = fmt.Sprintf("SNAP -> %s (%.2fm)", activeNode.Label, nearestDistM)
			}
			sc.tagValid = true
			sc.tagID = activeNode.ID
			sc.tagDrag = draggingMove
			sc.tagDistQ = distQ
			sc.tagStr = tag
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
