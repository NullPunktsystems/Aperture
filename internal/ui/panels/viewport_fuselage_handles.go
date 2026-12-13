package panels

import (
	"math"

	"gioui.org/f32"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (p *ViewportPanel) beginFuselageNodeDrag(kind string, fIdx, staIdx int, pos f32.Point) bool {
	if p == nil || p.ctrl == nil || p.ctrl.Store == nil {
		return false
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) == 0 {
		return false
	}
	var anchor math3d.Vec3
	switch kind {
	case "station":
		if staIdx < 0 || staIdx >= len(orig.Sections) {
			return false
		}
		anchor = app.FuselageStationCenterWorld(orig, staIdx)
		p.ctrl.SetActiveStation(staIdx)
	case "cap_front":
		frontW, _, ok := fuselageEndHandleWorldPositions(orig, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = frontW
		staIdx = 0
	case "cap_rear":
		_, rearW, ok := fuselageEndHandleWorldPositions(orig, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = rearW
		staIdx = len(orig.Sections) - 1
	default:
		return false
	}
	p.fusNodeDragKind = kind
	p.fusNodeDragFusIdx = fIdx
	p.fusNodeDragStaIdx = staIdx
	p.fusNodeDragStart = pos
	p.fusNodeDragAnchor = anchor
	p.fusNodeDragOrigFus = orig
	p.fusNodeDragMoved = false
	p.fusNodeDragPullLen = 0
	p.fusNodeDragDroopZ = 0
	return true
}

func (p *ViewportPanel) fuselageNodeDragDeltas(pos f32.Point, physW, physH int) (dX, dZ float64) {
	dxPx := float64(pos.X - p.fusNodeDragStart.X)
	dyPx := float64(pos.Y - p.fusNodeDragStart.Y)
	axisX, _, axisZ := fuselageLocalAxes(p.fusNodeDragOrigFus.RotationDeg)
	dX = projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisX, dxPx, dyPx, physW, physH, false)
	dZ = projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisZ, dxPx, dyPx, physW, physH, false)
	return dX, dZ
}

func (p *ViewportPanel) previewFuselageNodeDrag(pos f32.Point, physW, physH int) {
	if p == nil || p.ctrl == nil || p.fusNodeDragKind == "" {
		return
	}
	if !p.fusNodeDragMoved {
		if math.Hypot(float64(pos.X-p.fusNodeDragStart.X), float64(pos.Y-p.fusNodeDragStart.Y)) < 4.0 {
			return
		}
		p.fusNodeDragMoved = true
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || p.fusNodeDragFusIdx < 0 || p.fusNodeDragFusIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	dX, dZ := p.fuselageNodeDragDeltas(pos, physW, physH)
	switch p.fusNodeDragKind {
	case "station":
		next, ok := app.MoveFuselageStationSpec(p.fusNodeDragOrigFus, p.fusNodeDragStaIdx, dX, dZ)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "cap_front", "cap_rear":
		isRear := p.fusNodeDragKind == "cap_rear"
		pullLen := dX
		if !isRear {
			pullLen = -dX
		}
		p.fusNodeDragPullLen = math.Max(0, pullLen)
		p.fusNodeDragDroopZ = dZ
		if pullLen < 0.02 {
			p.ctrl.ClearPreview()
			return
		}
		next, _, ok := app.BuildExtrudedFuselageCapSpec(p.fusNodeDragOrigFus, isRear, pullLen, dZ)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	}
}

func (p *ViewportPanel) finishFuselageNodeDrag(pos f32.Point, physW, physH int, commit bool) {
	if p == nil || p.ctrl == nil || p.fusNodeDragKind == "" {
		return
	}
	kind := p.fusNodeDragKind
	fIdx := p.fusNodeDragFusIdx
	staIdx := p.fusNodeDragStaIdx
	moved := p.fusNodeDragMoved
	if !moved && math.Hypot(float64(pos.X-p.fusNodeDragStart.X), float64(pos.Y-p.fusNodeDragStart.Y)) >= 4.0 {
		moved = true
	}
	var dX, dZ float64
	if commit && moved {
		dX, dZ = p.fuselageNodeDragDeltas(pos, physW, physH)
	}

	p.ctrl.ClearPreview()
	p.fusNodeDragKind = ""
	p.fusNodeDragFusIdx = -1
	p.fusNodeDragStaIdx = -1
	p.fusNodeDragMoved = false
	p.fusNodeDragPullLen = 0
	p.fusNodeDragDroopZ = 0

	if !commit {
		return
	}
	switch kind {
	case "station":
		if moved {
			p.ctrl.MoveFuselageStation(fIdx, staIdx, dX, dZ)
		}
	case "cap_front", "cap_rear":
		isRear := kind == "cap_rear"
		if !moved {
			p.ctrl.ExtrudeFuselageCap(fIdx, isRear, 0, 0)
			return
		}
		pullLen := dX
		if !isRear {
			pullLen = -dX
		}
		if pullLen >= 0.02 {
			p.ctrl.ExtrudeFuselageCap(fIdx, isRear, pullLen, dZ)
		}
	}
}
