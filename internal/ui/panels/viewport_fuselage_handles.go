package panels

import (
	"fmt"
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
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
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
	capReshape := false
	capIsRear := false
	origCapLen := 0.0
	origCapDroopZ := 0.0
	initSharpness := app.DefaultFuselageCapSharpness
	switch kind {
	case "station":
		if staIdx < 0 || staIdx >= len(orig.Sections) {
			return false
		}
		anchor = app.FuselageStationCenterWorld(orig, staIdx)
		p.ctrl.SetActiveStation(staIdx)
		if staIdx == 0 || staIdx == len(orig.Sections)-1 {
			isRear := staIdx == len(orig.Sections)-1
			if _, capCount, cLen, cDroop, estSharp, hasCap := app.DetectFuselageEndCapRange(orig, isRear); hasCap && capCount >= 2 {
				capReshape = true
				capIsRear = isRear
				origCapLen = cLen
				origCapDroopZ = cDroop
				initSharpness = estSharp
			}
		}
	case "cap_front":
		frontW, _, ok := fuselageEndHandleWorldPositions(orig, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = frontW
		staIdx = 0
		capIsRear = false
		if _, capCount, cLen, cDroop, estSharp, hasCap := app.DetectFuselageEndCapRange(orig, false); hasCap && capCount >= 1 {
			capReshape = true
			origCapLen = cLen
			origCapDroopZ = cDroop
			initSharpness = estSharp
		}
	case "cap_rear":
		_, rearW, ok := fuselageEndHandleWorldPositions(orig, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = rearW
		staIdx = len(orig.Sections) - 1
		capIsRear = true
		if _, capCount, cLen, cDroop, estSharp, hasCap := app.DetectFuselageEndCapRange(orig, true); hasCap && capCount >= 1 {
			capReshape = true
			origCapLen = cLen
			origCapDroopZ = cDroop
			initSharpness = estSharp
		}
	case "ring_y":
		if staIdx < 0 || staIdx >= len(orig.Sections) {
			return false
		}
		posY, _, ok := fuselageStationPerimeterHandleWorldPositions(orig, staIdx, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = posY
		p.ctrl.SetActiveStation(staIdx)
	case "ring_z":
		if staIdx < 0 || staIdx >= len(orig.Sections) {
			return false
		}
		_, posZ, ok := fuselageStationPerimeterHandleWorldPositions(orig, staIdx, math3d.Vec3{})
		if !ok {
			return false
		}
		anchor = posZ
		p.ctrl.SetActiveStation(staIdx)
	default:
		return false
	}
	p.fusNodeDragKind = kind
	p.fusNodeDragFusIdx = fIdx
	p.fusNodeDragStaIdx = staIdx
	p.fusNodeDragStart = pos
	p.fusNodeDragLastPos = pos
	p.fusNodeDragAnchor = anchor
	p.fusNodeDragOrigFus = orig
	p.fusNodeDragMoved = false
	p.fusNodeDragCapReshape = capReshape
	p.fusNodeDragCapIsRear = capIsRear
	p.fusNodeDragOrigCapLen = origCapLen
	p.fusNodeDragOrigDroopZ = origCapDroopZ
	p.fusNodeDragSharpness = initSharpness
	p.fusNodeDragSharpEdited = false
	p.fusNodeDragSharpModHeld = false
	p.fusNodeDragPullLen = origCapLen
	p.fusNodeDragDroopZ = origCapDroopZ
	p.fusNodeDragDimVal = 0
	return true
}

func (p *ViewportPanel) isFuselageCapTipDrag() bool {
	if p == nil {
		return false
	}
	return p.fusNodeDragKind == "cap_front" || p.fusNodeDragKind == "cap_rear" ||
		(p.fusNodeDragKind == "station" && p.fusNodeDragCapReshape)
}

func (p *ViewportPanel) adjustFuselageCapDragSharpness(scrollY float32, physW, physH int) bool {
	if !p.isFuselageCapTipDrag() || scrollY == 0 {
		return false
	}
	step := -float64(scrollY) / 120.0 * 0.05
	if math.Abs(step) < 0.05 {
		if scrollY < 0 {
			step = 0.05
		} else {
			step = -0.05
		}
	} else if step > 0.12 {
		step = 0.12
	} else if step < -0.12 {
		step = -0.12
	}
	nextS := app.ClampFuselageCapSharpness(p.fusNodeDragSharpness + step)
	if math.Abs(nextS-p.fusNodeDragSharpness) < 1e-6 && p.fusNodeDragSharpEdited {
		return true
	}
	p.fusNodeDragSharpness = nextS
	p.fusNodeDragSharpEdited = true
	p.fusNodeDragMoved = true
	w, h := physW, physH
	if w <= 0 {
		w = p.fusNodeDragLastPhysW
	}
	if h <= 0 {
		h = p.fusNodeDragLastPhysH
	}
	if w > 0 && h > 0 {
		p.previewFuselageNodeDragWithMods(p.fusNodeDragLastPos, w, h, 0)
	}
	p.ctrl.MarkDirty(app.DirtyCamera | app.DirtySceneGeom)
	return true
}

func (p *ViewportPanel) fuselageRingResizeTargetDims(pos f32.Point, physW, physH int) (targetW, targetH float64, ok bool) {
	if p.fusNodeDragStaIdx < 0 || p.fusNodeDragStaIdx >= len(p.fusNodeDragOrigFus.Sections) {
		return 0, 0, false
	}
	dxPx := float64(pos.X - p.fusNodeDragStart.X)
	dyPx := float64(pos.Y - p.fusNodeDragStart.Y)
	_, axisY, axisZ := fuselageLocalAxes(p.fusNodeDragOrigFus.RotationDeg)
	origW, origH := app.FuselageSectionEffectiveDims(p.fusNodeDragOrigFus.Sections[p.fusNodeDragStaIdx])
	switch p.fusNodeDragKind {
	case "ring_y":
		dY := projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisY, dxPx, dyPx, physW, physH, false)
		return math.Max(app.MinFuselageStationDimM, origW+2.0*dY), origH, true
	case "ring_z":
		dZ := projectGizmoDirDelta(p.ctrl.Camera, p.fusNodeDragAnchor, axisZ, dxPx, dyPx, physW, physH, false)
		return origW, math.Max(app.MinFuselageStationDimM, origH+2.0*dZ), true
	default:
		return origW, origH, false
	}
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

func (p *ViewportPanel) previewFuselageNodeDragWithMods(pos f32.Point, physW, physH int, mods key.Modifiers) {
	if p == nil || p.ctrl == nil || p.fusNodeDragKind == "" {
		return
	}
	prevPos := p.fusNodeDragLastPos
	p.fusNodeDragLastPos = pos
	p.fusNodeDragLastPhysW = physW
	p.fusNodeDragLastPhysH = physH

	sharpMod := p.isFuselageCapTipDrag() && (mods.Contain(key.ModAlt) || mods.Contain(key.ModCtrl))
	if sharpMod {
		dx := pos.X - prevPos.X
		dy := pos.Y - prevPos.Y
		// Freeze length/droop anchor while Alt/Ctrl is held so vertical movement scrubs sharpness cleanly.
		p.fusNodeDragStart.X += dx
		p.fusNodeDragStart.Y += dy
		if math.Abs(float64(dy)) > 0.25 {
			p.fusNodeDragSharpness = app.ClampFuselageCapSharpness(p.fusNodeDragSharpness - float64(dy)/280.0)
			p.fusNodeDragSharpEdited = true
			p.fusNodeDragMoved = true
		}
		p.fusNodeDragSharpModHeld = true
	} else {
		p.fusNodeDragSharpModHeld = false
	}

	if !p.fusNodeDragMoved && !p.fusNodeDragSharpEdited {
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

	if p.fusNodeDragCapReshape && p.isFuselageCapTipDrag() {
		lenDelta := dX
		if !p.fusNodeDragCapIsRear {
			lenDelta = -dX
		}
		targetLen := p.fusNodeDragOrigCapLen + lenDelta
		targetDroop := p.fusNodeDragOrigDroopZ + dZ
		next, _, ok := app.ReshapeFuselageCapSpec(
			p.fusNodeDragOrigFus,
			p.fusNodeDragCapIsRear,
			targetLen,
			targetDroop,
			p.fusNodeDragSharpness,
			p.fusNodeDragSharpEdited,
		)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		if _, _, effLen, effDroop, _, okDet := app.DetectFuselageEndCapRange(next, p.fusNodeDragCapIsRear); okDet {
			p.fusNodeDragPullLen = effLen
			p.fusNodeDragDroopZ = effDroop
		} else {
			p.fusNodeDragPullLen = math.Max(0, targetLen)
			p.fusNodeDragDroopZ = targetDroop
		}
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
		return
	}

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
		if pullLen < 0.02 && p.fusNodeDragSharpEdited {
			endIdx := 0
			if isRear {
				endIdx = len(p.fusNodeDragOrigFus.Sections) - 1
			}
			pullLen = app.DefaultFuselageCapLength(p.fusNodeDragOrigFus.Sections[endIdx])
		}
		p.fusNodeDragPullLen = math.Max(0, pullLen)
		p.fusNodeDragDroopZ = dZ
		if pullLen < 0.02 {
			p.ctrl.ClearPreview()
			return
		}
		next, _, ok := app.BuildExtrudedFuselageCapSpecWithSharpness(
			p.fusNodeDragOrigFus,
			isRear,
			pullLen,
			dZ,
			p.fusNodeDragSharpness,
		)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[p.fusNodeDragFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "ring_y", "ring_z":
		targetW, targetH, okDims := p.fuselageRingResizeTargetDims(pos, physW, physH)
		if !okDims {
			p.ctrl.ClearPreview()
			return
		}
		if p.fusNodeDragKind == "ring_y" {
			p.fusNodeDragDimVal = targetW
		} else {
			p.fusNodeDragDimVal = targetH
		}
		next, ok := app.ResizeFuselageStationSpec(p.fusNodeDragOrigFus, p.fusNodeDragStaIdx, targetW, targetH)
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
	capReshape := p.fusNodeDragCapReshape
	capIsRear := p.fusNodeDragCapIsRear
	origCapLen := p.fusNodeDragOrigCapLen
	origDroopZ := p.fusNodeDragOrigDroopZ
	sharpness := p.fusNodeDragSharpness
	sharpEdited := p.fusNodeDragSharpEdited
	if !moved && math.Hypot(float64(pos.X-p.fusNodeDragStart.X), float64(pos.Y-p.fusNodeDragStart.Y)) >= 4.0 {
		moved = true
	}
	var dX, dZ float64
	var targetW, targetH float64
	var hasRingDims bool
	if commit && (moved || sharpEdited) {
		if kind == "ring_y" || kind == "ring_z" {
			targetW, targetH, hasRingDims = p.fuselageRingResizeTargetDims(pos, physW, physH)
		} else {
			dX, dZ = p.fuselageNodeDragDeltas(pos, physW, physH)
		}
	}

	p.ctrl.ClearPreview()
	p.fusNodeDragKind = ""
	p.fusNodeDragFusIdx = -1
	p.fusNodeDragStaIdx = -1
	p.fusNodeDragMoved = false
	p.fusNodeDragCapReshape = false
	p.fusNodeDragCapIsRear = false
	p.fusNodeDragOrigCapLen = 0
	p.fusNodeDragOrigDroopZ = 0
	p.fusNodeDragSharpness = app.DefaultFuselageCapSharpness
	p.fusNodeDragSharpEdited = false
	p.fusNodeDragSharpModHeld = false
	p.fusNodeDragPullLen = 0
	p.fusNodeDragDroopZ = 0
	p.fusNodeDragDimVal = 0

	if !commit {
		return
	}
	if capReshape && (kind == "cap_front" || kind == "cap_rear" || kind == "station") {
		if !moved && !sharpEdited {
			p.ctrl.SetActiveStation(staIdx)
			return
		}
		lenDelta := dX
		if !capIsRear {
			lenDelta = -dX
		}
		p.ctrl.ReshapeFuselageCap(fIdx, capIsRear, origCapLen+lenDelta, origDroopZ+dZ, sharpness, sharpEdited)
		return
	}
	switch kind {
	case "station":
		if moved {
			p.ctrl.MoveFuselageStation(fIdx, staIdx, dX, dZ)
		}
	case "cap_front", "cap_rear":
		isRear := kind == "cap_rear"
		if !moved && !sharpEdited {
			p.ctrl.ExtrudeFuselageCapWithSharpness(fIdx, isRear, 0, 0, sharpness)
			return
		}
		pullLen := dX
		if !isRear {
			pullLen = -dX
		}
		if pullLen < 0.02 && sharpEdited {
			pullLen = 0 // use default length with adjusted sharpness
		}
		if pullLen >= 0.02 || sharpEdited {
			p.ctrl.ExtrudeFuselageCapWithSharpness(fIdx, isRear, pullLen, dZ, sharpness)
		}
	case "ring_y", "ring_z":
		if moved && hasRingDims {
			p.ctrl.ResizeFuselageStation(fIdx, staIdx, targetW, targetH)
		}
	}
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
	fIdx := p.ctrl.SelectedFuselageIndex()
	if fIdx < 0 || p.ctrl.HasMultiSelection() {
		return
	}
	m := p.ctrl.ActiveModelSnapshot()
	if m == nil || fIdx >= len(m.Geometry.Fuselages) {
		return
	}
	nSta := len(m.Geometry.Fuselages[fIdx].Sections)
	if nSta == 0 {
		return
	}
	activeIdx := clampInt(p.ctrl.ActiveStation, 0, nSta-1)
	shapeOn := p.ctrl.FuselageHandlesVisible()

	macro := op.Record(gtx.Ops)
	pgtx := gtx
	pgtx.Constraints.Min = image.Point{}
	pgtx.Constraints.Max = image.Pt(max(180, physW-24), gtx.Dp(unit.Dp(40)))
	dims := layoutIndustrialHUDPlate(pgtx, th, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if !shapeOn {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.ov.fuselageShapeToggle, "Edit Shape", components.ButtonSecondary, components.ButtonCompact, false, func() {
							p.ctrl.SetFuselageShapeMode(true)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "Double-click fuselage")
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.TextSecondary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						})
					}),
				)
			}
			title := fmt.Sprintf("FUSELAGE SHAPE · STA %d/%d", activeIdx+1, nSta)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := max(2, gtx.Dp(unit.Dp(2)))
					h := gtx.Dp(unit.Dp(14))
					paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(w, h)}.Op())
					return layout.Dimensions{Size: image.Pt(w, h)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(7), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, title)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.TextPrimary
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if physW < 640 {
						return layout.Dimensions{}
					}
					return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, "Drag nodes · W/H ring handles · + Split")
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
		})
	})
	call := macro.Stop()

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
