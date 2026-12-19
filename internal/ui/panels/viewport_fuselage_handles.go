package panels

import (
	"fmt"
	"image"
	"math"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var fuselageQuickCapLabels = []string{"Flat", "Round", "Ogive", "Point"}
var fuselageQuickCapTypes = []string{
	model.FuselageCapFlat,
	model.FuselageCapRound,
	model.FuselageCapOgive,
	model.FuselageCapPoint,
}

func fuselageCapDragTarget(origCapType string, origCapLen, lenDelta float64) (capType string, capLen float64) {
	targetLen := origCapLen + lenDelta
	if targetLen <= 0.01 {
		return model.FuselageCapFlat, 0
	}
	if model.FuselageCapHasLength(origCapType) {
		return origCapType, targetLen
	}
	return model.FuselageCapRound, targetLen
}

func (p *ViewportPanel) applyFuselageQuickCapType(fIdx int, isRear bool, capType string) bool {
	if p == nil || p.ctrl == nil || p.ctrl.Store == nil {
		return false
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	f := cur.Geometry.Fuselages[fIdx]
	if len(f.Sections) == 0 {
		return false
	}
	capLen := 0.0
	if model.FuselageCapHasLength(capType) {
		if isRear {
			capLen = f.RearCapLenM
		} else {
			capLen = f.FrontCapLenM
		}
		if capLen <= 0.01 {
			endIdx := 0
			if isRear {
				endIdx = len(f.Sections) - 1
			}
			capLen = app.DefaultFuselageCapLength(f.Sections[endIdx])
		}
	}
	return p.ctrl.SetFuselageEndCap(fIdx, isRear, capType, capLen)
}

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
	origCapType := ""
	origCapLen := 0.0
	switch kind {
	case "station":
		if staIdx < 0 || staIdx >= len(orig.Sections) {
			return false
		}
		anchor = app.FuselageStationCenterWorld(orig, staIdx)
		p.ctrl.SetActiveStation(staIdx)
		if staIdx == 0 {
			p.fusCapTargetRear = false
		} else if staIdx == len(orig.Sections)-1 {
			p.fusCapTargetRear = true
		}
	case "cap_front":
		frontW, _, ok := fuselageEndHandleWorldPositions(orig, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = frontW
		staIdx = 0
		p.fusCapTargetRear = false
		origCapType = orig.EffectiveFrontCapType()
		if model.FuselageCapHasLength(origCapType) {
			origCapLen = orig.EffectiveFrontCapLenM()
		}
	case "cap_rear":
		_, rearW, ok := fuselageEndHandleWorldPositions(orig, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = rearW
		staIdx = len(orig.Sections) - 1
		p.fusCapTargetRear = true
		origCapType = orig.EffectiveRearCapType()
		if model.FuselageCapHasLength(origCapType) {
			origCapLen = orig.EffectiveRearCapLenM()
		}
	case "ring_y":
		if staIdx < 0 || staIdx >= len(orig.Sections) {
			return false
		}
		posY, _, _, ok := fuselageStationPerimeterHandleWorldPositions(orig, staIdx, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = posY
		p.ctrl.SetActiveStation(staIdx)
	case "ring_z_top":
		if staIdx < 0 || staIdx >= len(orig.Sections) {
			return false
		}
		_, posTop, _, ok := fuselageStationPerimeterHandleWorldPositions(orig, staIdx, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = posTop
		p.ctrl.SetActiveStation(staIdx)
	case "ring_z_bot":
		if staIdx < 0 || staIdx >= len(orig.Sections) {
			return false
		}
		_, _, posBot, ok := fuselageStationPerimeterHandleWorldPositions(orig, staIdx, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = posBot
		p.ctrl.SetActiveStation(staIdx)
	case "loop_move_x", "loop_move_y", "loop_move_z", "loop_scale_y", "loop_scale_z", "loop_rotate":
		if staIdx < 0 || staIdx >= len(orig.Sections) {
			return false
		}
		anchor = app.FuselageStationCenterWorld(orig, staIdx)
		p.ctrl.SetActiveStation(staIdx)
	default:
		return false
	}
	st := p.sculptState()
	st.dragFine = false
	st.dragReadout = ""
	st.dragDeltaX, st.dragDeltaY, st.dragDeltaZ = 0, 0, 0
	st.dragScaleY, st.dragScaleZ = 1.0, 1.0
	st.dragRotDeg = 0
	p.fusNodeDragKind = kind
	p.fusNodeDragFusIdx = fIdx
	p.fusNodeDragStaIdx = staIdx
	p.fusNodeDragStart = pos
	p.fusNodeDragAnchor = anchor
	p.fusNodeDragOrigFus = orig
	p.fusNodeDragMoved = false
	p.fusNodeDragOrigCapType = origCapType
	p.fusNodeDragOrigCapLen = origCapLen
	p.fusNodeDragCapType = origCapType
	p.fusNodeDragPullLen = origCapLen
	p.fusNodeDragDimVal = 0
	return true
}

func (p *ViewportPanel) fuselageRingWidthTarget(pos f32.Point, physW, physH int, fine bool) (targetW, origH float64, ok bool) {
	if p.fusNodeDragStaIdx < 0 || p.fusNodeDragStaIdx >= len(p.fusNodeDragOrigFus.Sections) {
		return 0, 0, false
	}
	dxPx := float64(pos.X - p.fusNodeDragStart.X)
	dyPx := float64(pos.Y - p.fusNodeDragStart.Y)
	_, axisY, _ := fuselageLocalAxes(p.fusNodeDragOrigFus.RotationDeg)
	origW, origH := app.FuselageSectionEffectiveDims(p.fusNodeDragOrigFus.Sections[p.fusNodeDragStaIdx])
	dY := applyFineDelta(projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisY, dxPx, dyPx, physW, physH, false), fine)
	dY = applySnapOrFine(dY, fuselageLinearSnapStepM, p.ctrl.SnapMode, fine)
	return math.Max(app.MinFuselageStationDimM, origW+2.0*dY), origH, true
}

func (p *ViewportPanel) fuselageRingVerticalDelta(pos f32.Point, physW, physH int, fine bool) float64 {
	dxPx := float64(pos.X - p.fusNodeDragStart.X)
	dyPx := float64(pos.Y - p.fusNodeDragStart.Y)
	_, _, axisZ := fuselageLocalAxes(p.fusNodeDragOrigFus.RotationDeg)
	dZ := applyFineDelta(projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisZ, dxPx, dyPx, physW, physH, false), fine)
	return applySnapOrFine(dZ, fuselageLinearSnapStepM, p.ctrl.SnapMode, fine)
}

func (p *ViewportPanel) fuselageNodeDragDeltas(pos f32.Point, physW, physH int, fine bool) (dX, dZ float64) {
	dxPx := float64(pos.X - p.fusNodeDragStart.X)
	dyPx := float64(pos.Y - p.fusNodeDragStart.Y)
	axisX, _, axisZ := fuselageLocalAxes(p.fusNodeDragOrigFus.RotationDeg)
	dX = applyFineDelta(projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisX, dxPx, dyPx, physW, physH, false), fine)
	dZ = applyFineDelta(projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisZ, dxPx, dyPx, physW, physH, false), fine)
	dX = applySnapOrFine(dX, fuselageLinearSnapStepM, p.ctrl.SnapMode, fine)
	dZ = applySnapOrFine(dZ, fuselageLinearSnapStepM, p.ctrl.SnapMode, fine)
	return dX, dZ
}

func (p *ViewportPanel) fuselageLoopAxisDelta(pos f32.Point, physW, physH int, axisDir math3d.Vec3, fine bool) float64 {
	dxPx := float64(pos.X - p.fusNodeDragStart.X)
	dyPx := float64(pos.Y - p.fusNodeDragStart.Y)
	raw := applyFineDelta(projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisDir, dxPx, dyPx, physW, physH, false), fine)
	return applySnapOrFine(raw, fuselageLinearSnapStepM, p.ctrl.SnapMode, fine)
}

func (p *ViewportPanel) previewFuselageNodeDrag(pos f32.Point, physW, physH int) {
	p.previewFuselageNodeDragWithMods(pos, physW, physH, 0)
}

func (p *ViewportPanel) previewFuselageNodeDragWithMods(pos f32.Point, physW, physH int, mods key.Modifiers) {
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
	fine := p.gizmoShiftKeyHeld || isShiftFineDrag(mods)
	st := p.sculptState()
	st.dragFine = fine
	fineSuffix := ""
	if tag := fineModeTag(fine); tag != "" {
		fineSuffix = " [" + tag + "]"
	}

	switch p.fusNodeDragKind {
	case "station":
		dX, dZ := p.fuselageNodeDragDeltas(pos, physW, physH, fine)
		st.dragDeltaX, st.dragDeltaY, st.dragDeltaZ = dX, 0, dZ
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
		dX, _ := p.fuselageNodeDragDeltas(pos, physW, physH, fine)
		st.dragDeltaX = dX
		lenDelta := dX
		if !isRear {
			lenDelta = -dX
		}
		nextType, nextLen := fuselageCapDragTarget(p.fusNodeDragOrigCapType, p.fusNodeDragOrigCapLen, lenDelta)
		p.fusNodeDragCapType = nextType
		p.fusNodeDragPullLen = nextLen
		next, ok := app.SetFuselageEndCapSpec(p.fusNodeDragOrigFus, isRear, nextType, nextLen)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "ring_y":
		targetW, origH, okDims := p.fuselageRingWidthTarget(pos, physW, physH, fine)
		if !okDims {
			p.ctrl.ClearPreview()
			return
		}
		p.fusNodeDragDimVal = targetW
		next, ok := app.ResizeFuselageStationSpec(p.fusNodeDragOrigFus, p.fusNodeDragStaIdx, targetW, origH)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "ring_z_top":
		dZ := p.fuselageRingVerticalDelta(pos, physW, physH, fine)
		st.dragDeltaZ = dZ
		next, ok := app.ResizeFuselageStationTopSpec(p.fusNodeDragOrigFus, p.fusNodeDragStaIdx, dZ)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		p.fusNodeDragDimVal = next.Sections[p.fusNodeDragStaIdx].Height
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "ring_z_bot":
		dZ := p.fuselageRingVerticalDelta(pos, physW, physH, fine)
		st.dragDeltaZ = dZ
		next, ok := app.ResizeFuselageStationBottomSpec(p.fusNodeDragOrigFus, p.fusNodeDragStaIdx, dZ)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		p.fusNodeDragDimVal = next.Sections[p.fusNodeDragStaIdx].Height
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "loop_move_x", "loop_move_y", "loop_move_z":
		axisX, axisY, axisZ := fuselageLocalAxes(p.fusNodeDragOrigFus.RotationDeg)
		var dX, dY, dZ float64
		switch p.fusNodeDragKind {
		case "loop_move_x":
			dX = p.fuselageLoopAxisDelta(pos, physW, physH, axisX, fine)
		case "loop_move_y":
			dY = p.fuselageLoopAxisDelta(pos, physW, physH, axisY, fine)
		case "loop_move_z":
			dZ = p.fuselageLoopAxisDelta(pos, physW, physH, axisZ, fine)
		}
		st.dragDeltaX, st.dragDeltaY, st.dragDeltaZ = dX, dY, dZ
		next, ok := app.MoveFuselageStationXYZSpec(p.fusNodeDragOrigFus, p.fusNodeDragStaIdx, dX, dY, dZ)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		sec := next.Sections[p.fusNodeDragStaIdx]
		st.dragReadout = fmt.Sprintf("STA %d X=%.3fm Y=%+.3fm Z=%+.3fm%s", p.fusNodeDragStaIdx, sec.StationX, sec.OffsetY, sec.CenterZ, fineSuffix)
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "loop_scale_y", "loop_scale_z":
		_, axisY, axisZ := fuselageLocalAxes(p.fusNodeDragOrigFus.RotationDeg)
		origW, origH := app.FuselageSectionEffectiveDims(p.fusNodeDragOrigFus.Sections[p.fusNodeDragStaIdx])
		sY, sZ := 1.0, 1.0
		if p.fusNodeDragKind == "loop_scale_y" {
			dY := p.fuselageLoopAxisDelta(pos, physW, physH, axisY, fine)
			if origW > 1e-4 {
				sY = math.Max(0.05, (origW+2.0*dY)/origW)
			}
		} else {
			dZ := p.fuselageLoopAxisDelta(pos, physW, physH, axisZ, fine)
			if origH > 1e-4 {
				sZ = math.Max(0.05, (origH+2.0*dZ)/origH)
			}
		}
		st.dragScaleY, st.dragScaleZ = sY, sZ
		next, ok := app.ScaleFuselageStationSpec(p.fusNodeDragOrigFus, p.fusNodeDragStaIdx, sY, sZ)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		sec := next.Sections[p.fusNodeDragStaIdx]
		st.dragReadout = fmt.Sprintf("SCALE STA %d W=%.3fm H=%.3fm%s", p.fusNodeDragStaIdx, sec.Width, sec.Height, fineSuffix)
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "loop_rotate":
		dxPx := float64(pos.X - p.fusNodeDragStart.X)
		dDeg := applyFineDelta(dxPx*0.45, fine)
		if !fine && p.ctrl.SnapMode {
			dDeg = math.Round(dDeg/fuselageLoopRotSnapDeg) * fuselageLoopRotSnapDeg
		} else if fine {
			dDeg = math.Round(dDeg*10.0) / 10.0
		}
		st.dragRotDeg = dDeg
		next, ok := app.RotateFuselageStationSpec(p.fusNodeDragOrigFus, p.fusNodeDragStaIdx, dDeg)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		sec := next.Sections[p.fusNodeDragStaIdx]
		st.dragReadout = fmt.Sprintf("ROT STA %d %.1f deg%s", p.fusNodeDragStaIdx, sec.RotateDeg, fineSuffix)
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
	origCapType := p.fusNodeDragOrigCapType
	origCapLen := p.fusNodeDragOrigCapLen
	origFus := p.fusNodeDragOrigFus
	st := p.sculptState()
	fine := st.dragFine
	if !moved && math.Hypot(float64(pos.X-p.fusNodeDragStart.X), float64(pos.Y-p.fusNodeDragStart.Y)) >= 4.0 {
		moved = true
	}

	var dX, dY, dZ float64
	var targetW, origH float64
	var hasRingW bool
	var ringDZ float64
	scaleY, scaleZ := st.dragScaleY, st.dragScaleZ
	rotDeg := st.dragRotDeg
	if commit && moved {
		switch kind {
		case "ring_y":
			targetW, origH, hasRingW = p.fuselageRingWidthTarget(pos, physW, physH, fine)
		case "ring_z_top", "ring_z_bot":
			ringDZ = p.fuselageRingVerticalDelta(pos, physW, physH, fine)
		case "loop_move_x", "loop_move_y", "loop_move_z":
			axisX, axisY, axisZ := fuselageLocalAxes(origFus.RotationDeg)
			switch kind {
			case "loop_move_x":
				dX = p.fuselageLoopAxisDelta(pos, physW, physH, axisX, fine)
			case "loop_move_y":
				dY = p.fuselageLoopAxisDelta(pos, physW, physH, axisY, fine)
			case "loop_move_z":
				dZ = p.fuselageLoopAxisDelta(pos, physW, physH, axisZ, fine)
			}
		case "loop_scale_y", "loop_scale_z":
			_, axisY, axisZ := fuselageLocalAxes(origFus.RotationDeg)
			ow, oh := app.FuselageSectionEffectiveDims(origFus.Sections[staIdx])
			scaleY, scaleZ = 1.0, 1.0
			if kind == "loop_scale_y" && ow > 1e-4 {
				scaleY = math.Max(0.05, (ow+2.0*p.fuselageLoopAxisDelta(pos, physW, physH, axisY, fine))/ow)
			} else if kind == "loop_scale_z" && oh > 1e-4 {
				scaleZ = math.Max(0.05, (oh+2.0*p.fuselageLoopAxisDelta(pos, physW, physH, axisZ, fine))/oh)
			}
		case "loop_rotate":
			dxPx := float64(pos.X - p.fusNodeDragStart.X)
			rotDeg = applyFineDelta(dxPx*0.45, fine)
			if !fine && p.ctrl.SnapMode {
				rotDeg = math.Round(rotDeg/fuselageLoopRotSnapDeg) * fuselageLoopRotSnapDeg
			} else if fine {
				rotDeg = math.Round(rotDeg*10.0) / 10.0
			}
		default:
			dX, dZ = p.fuselageNodeDragDeltas(pos, physW, physH, fine)
		}
	}

	p.ctrl.ClearPreview()
	p.fusNodeDragKind = ""
	p.fusNodeDragFusIdx = -1
	p.fusNodeDragStaIdx = -1
	p.fusNodeDragMoved = false
	p.fusNodeDragOrigCapType = ""
	p.fusNodeDragOrigCapLen = 0
	p.fusNodeDragCapType = ""
	p.fusNodeDragPullLen = 0
	p.fusNodeDragDimVal = 0
	st.dragFine = false
	st.dragReadout = ""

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
			if !model.FuselageCapHasLength(origCapType) && len(origFus.Sections) > 0 {
				endIdx := 0
				if isRear {
					endIdx = len(origFus.Sections) - 1
				}
				p.ctrl.SetFuselageEndCap(fIdx, isRear, model.FuselageCapRound, app.DefaultFuselageCapLength(origFus.Sections[endIdx]))
			}
			return
		}
		lenDelta := dX
		if !isRear {
			lenDelta = -dX
		}
		nextType, nextLen := fuselageCapDragTarget(origCapType, origCapLen, lenDelta)
		p.ctrl.SetFuselageEndCap(fIdx, isRear, nextType, nextLen)
	case "ring_y":
		if moved && hasRingW {
			p.ctrl.ResizeFuselageStation(fIdx, staIdx, targetW, origH)
		}
	case "ring_z_top":
		if moved {
			p.ctrl.ResizeFuselageStationTop(fIdx, staIdx, ringDZ)
		}
	case "ring_z_bot":
		if moved {
			p.ctrl.ResizeFuselageStationBottom(fIdx, staIdx, ringDZ)
		}
	case "loop_move_x", "loop_move_y", "loop_move_z":
		if moved {
			p.ctrl.MoveFuselageStationXYZ(fIdx, staIdx, dX, dY, dZ)
		}
	case "loop_scale_y", "loop_scale_z":
		if moved {
			p.ctrl.ScaleFuselageStation(fIdx, staIdx, scaleY, scaleZ)
		}
	case "loop_rotate":
		if moved {
			p.ctrl.RotateFuselageStation(fIdx, staIdx, rotDeg)
		}
	}
}

func (p *ViewportPanel) layoutFuselageShapeActiveRow(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	f model.FuselageSpec,
	fIdx, activeIdx, nSta int,
	title string,
	showHints bool,
) layout.Dimensions {
	if activeIdx != p.fusCapLastActiveSta {
		p.fusCapLastActiveSta = activeIdx
		if activeIdx == 0 {
			p.fusCapTargetRear = false
		} else if activeIdx == nSta-1 {
			p.fusCapTargetRear = true
		}
	}
	isRear := p.fusCapTargetRear
	endLbl := "Nose"
	activeCapType := f.EffectiveFrontCapType()
	if isRear {
		endLbl = "Tail"
		activeCapType = f.EffectiveRearCapType()
	}
	capSelIdx := 0
	switch activeCapType {
	case model.FuselageCapRound:
		capSelIdx = 1
	case model.FuselageCapOgive:
		capSelIdx = 2
	case model.FuselageCapPoint:
		capSelIdx = 3
	case model.FuselageCapOpen:
		capSelIdx = -1
	default:
		capSelIdx = 0
	}

	st := p.sculptState()
	gizmoModeIdx := 0
	switch p.LoopGizmoMode() {
	case "scale":
		gizmoModeIdx = 1
	case "rotate":
		gizmoModeIdx = 2
	}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := max(2, gtx.Dp(unit.Dp(2)))
			h := gtx.Dp(unit.Dp(14))
			paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(w, h)}.Op())
			return layout.Dimensions{Size: image.Pt(w, h)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(7), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, title)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = th.Pal.TextPrimary
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(
					gtx,
					th,
					[]string{"Move", "Scale", "Rot"},
					gizmoModeIdx,
					st.gizmoModeClicks[:],
					components.SegmentedOpts{HeightDp: unit.Dp(22)},
					func(idx int) {
						modes := []string{"move", "scale", "rotate"}
						if idx >= 0 && idx < len(modes) {
							p.SetLoopGizmoMode(modes[idx])
						}
					},
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &st.btnSplit, "Split", components.ButtonSecondary, components.ButtonCompact, false, func() {
					p.ctrl.SplitFuselageAtStation(fIdx, activeIdx)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &st.btnExtrude, "Extrude (E)", components.ButtonSecondary, components.ButtonCompact, false, func() {
					p.ctrl.ExtrudeFuselageStation(fIdx, activeIdx)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.ov.fusCapEndToggle, endLbl, components.ButtonSecondary, components.ButtonCompact, false, func() {
					p.fusCapTargetRear = !p.fusCapTargetRear
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(
					gtx,
					th,
					fuselageQuickCapLabels,
					capSelIdx,
					p.ov.fusCapTypeClicks[:],
					components.SegmentedOpts{HeightDp: unit.Dp(22)},
					func(idx int) {
						if idx >= 0 && idx < len(fuselageQuickCapTypes) {
							p.applyFuselageQuickCapType(fIdx, isRear, fuselageQuickCapTypes[idx])
						}
					},
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !showHints {
				return layout.Dimensions{}
			}
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "E Extrude · S Scale · R Rot · M Merge")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.ov.fuselageShapeToggle, "Done (Esc)", components.ButtonPrimary, components.ButtonCompact, false, func() {
				p.ctrl.SetFuselageShapeMode(false)
			})
		}),
	)
}

func (p *ViewportPanel) layoutFuselageShapeModeBar(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	physW, physH int,
) {
	if p == nil || p.ctrl == nil || physW < 300 || physH < 180 {
		return
	}
	macro := op.Record(gtx.Ops)
	pgtx := gtx
	pgtx.Constraints.Min = image.Point{}
	maxW := max(180, physW-24)
	pgtx.Constraints.Max = image.Pt(maxW, gtx.Dp(unit.Dp(40)))
	dims := p.layoutFuselageShapeModeBarPlate(pgtx, th, pal, maxW, image.Point{})
	call := macro.Stop()
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		return
	}

	topY := gtx.Dp(unit.Dp(12))
	if p.ctrl.ShowLoopEditor {
		topY = gtx.Dp(unit.Dp(54))
	}
	if p.ctrl.IsFocusActive() {
		topY += gtx.Dp(unit.Dp(40))
	}
	barX := max(8, (physW-dims.Size.X)/2)
	barY := min(topY, max(8, physH-dims.Size.Y-8))
	off := op.Offset(image.Pt(barX, barY)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
}
