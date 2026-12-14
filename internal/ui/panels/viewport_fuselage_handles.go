package panels

import (
	"image"
	"math"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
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
	p.fusNodeDragOrigCapType = origCapType
	p.fusNodeDragOrigCapLen = origCapLen
	p.fusNodeDragCapType = origCapType
	p.fusNodeDragPullLen = origCapLen
	p.fusNodeDragDimVal = 0
	return true
}

func (p *ViewportPanel) fuselageRingWidthTarget(pos f32.Point, physW, physH int) (targetW, origH float64, ok bool) {
	if p.fusNodeDragStaIdx < 0 || p.fusNodeDragStaIdx >= len(p.fusNodeDragOrigFus.Sections) {
		return 0, 0, false
	}
	dxPx := float64(pos.X - p.fusNodeDragStart.X)
	dyPx := float64(pos.Y - p.fusNodeDragStart.Y)
	_, axisY, _ := fuselageLocalAxes(p.fusNodeDragOrigFus.RotationDeg)
	origW, origH := app.FuselageSectionEffectiveDims(p.fusNodeDragOrigFus.Sections[p.fusNodeDragStaIdx])
	dY := projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisY, dxPx, dyPx, physW, physH, false)
	return math.Max(app.MinFuselageStationDimM, origW+2.0*dY), origH, true
}

func (p *ViewportPanel) fuselageRingVerticalDelta(pos f32.Point, physW, physH int) float64 {
	dxPx := float64(pos.X - p.fusNodeDragStart.X)
	dyPx := float64(pos.Y - p.fusNodeDragStart.Y)
	_, _, axisZ := fuselageLocalAxes(p.fusNodeDragOrigFus.RotationDeg)
	return projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisZ, dxPx, dyPx, physW, physH, false)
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
	p.previewFuselageNodeDragWithMods(pos, physW, physH, 0)
}

func (p *ViewportPanel) previewFuselageNodeDragWithMods(pos f32.Point, physW, physH int, _ key.Modifiers) {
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

	switch p.fusNodeDragKind {
	case "station":
		dX, dZ := p.fuselageNodeDragDeltas(pos, physW, physH)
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
		dX, _ := p.fuselageNodeDragDeltas(pos, physW, physH)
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
		targetW, origH, okDims := p.fuselageRingWidthTarget(pos, physW, physH)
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
		dZ := p.fuselageRingVerticalDelta(pos, physW, physH)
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
		dZ := p.fuselageRingVerticalDelta(pos, physW, physH)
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
	if !moved && math.Hypot(float64(pos.X-p.fusNodeDragStart.X), float64(pos.Y-p.fusNodeDragStart.Y)) >= 4.0 {
		moved = true
	}

	var dX, dZ float64
	var targetW, origH float64
	var hasRingW bool
	var ringDZ float64
	if commit && moved {
		switch kind {
		case "ring_y":
			targetW, origH, hasRingW = p.fuselageRingWidthTarget(pos, physW, physH)
		case "ring_z_top", "ring_z_bot":
			ringDZ = p.fuselageRingVerticalDelta(pos, physW, physH)
		default:
			dX, dZ = p.fuselageNodeDragDeltas(pos, physW, physH)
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
				lbl := material.Body2(th.Mat, "Drag X/Z · W/T/B")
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
	dims := p.layoutFuselageShapeModeBarPlate(pgtx, th, pal, maxW)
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
