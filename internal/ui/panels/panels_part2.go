package panels

import (
	"fmt"
	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
	"image"
	"math"
	"os"
	"time"
)

const rightClickPanDeadzonePx = 5.0

func (p *ViewportPanel) layoutSingle3DCanvas(gtx layout.Context, th *theme.Theme, physW, physH int) {
	p.renderMu.Lock()
	p.lastW, p.lastH = physW, physH
	p.renderMu.Unlock()
	aspect := float64(physW) / float64(physH)
	if p.lastAspect == 0 {
		if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
			p.ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, aspect)
		}
	}
	p.lastAspect = aspect

	area := clip.Rect{Max: image.Pt(physW, physH)}.Push(gtx.Ops)
	event.Op(gtx.Ops, p)
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	focusGliding := p.ctrl.StepCameraGlide(now)
	viewCubeGliding := p.ctrl.StepViewportCameraGlide(now)
	liveFlying := p.ctrl.LiveFlyActive
	if liveFlying {
		dt := 1.0 / 60.0
		if !p.lastFlyTime.IsZero() {
			dt = now.Sub(p.lastFlyTime).Seconds()
			if dt < 0.004 {
				dt = 0.004
			} else if dt > 0.05 {
				dt = 0.05
			}
		}
		p.lastFlyTime = now
		p.ctrl.StepLiveFlight(dt)
	} else {
		p.lastFlyTime = time.Time{}
	}

	// Global F (Focus Isolation) and Escape (popup/focus/selection dismissal) are
	// handled authoritatively by cmd/aperture/main_commands.go so they fire once
	// in strict priority order.
	event.Op(gtx.Ops, &p.focusTag)
	gizmoDragDirty := false
	for {
		ev, ok := gtx.Event(ViewportPointerFilter(p))
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok {
			switch pe.Kind {
			case pointer.Press:
				st := p.sculptState()
				st.lastCursorPos = pe.Position
				st.hasCursorPos = true
				if st.modalKind != "" {
					p.finishFuselageModalOp(!pe.Buttons.Contain(pointer.ButtonSecondary))
					gtx.Execute(op.InvalidateCmd{})
					continue
				}
				p.clearHoverPickPending()
				p.ctrl.SetCSEFocused(false)
				gtx.Execute(key.FocusCmd{Tag: &p.focusTag})
				clickPt := image.Pt(int(pe.Position.X), int(pe.Position.Y))
				isSecondary := pe.Buttons.Contain(pointer.ButtonSecondary)
				if isSecondary && (p.gizmoAxis >= 0 || p.isPointHandleDragActive() || p.wingNodeDragIdx >= 0 || p.fusNodeDragKind != "") {
					p.CancelActiveGizmoDrag()
					gizmoDragDirty = false
					gtx.Execute(op.InvalidateCmd{})
					continue
				}
				b2 := getPanelB2(p)
				if !isSecondary {
					dismissed := false
					if p.ctxMenuOpen && !clickPt.In(p.ctxMenuRect) {
						p.ctxMenuOpen = false
						dismissed = true
					}
					if p.addMenuOpen || p.hwMenuOpen || p.mirrorMenuOpen || b2.alignMenuOpen {
						p.addMenuOpen = false
						p.mirrorMenuOpen = false
						b2.alignMenuOpen = false
						p.SetHardwareMenuOpen(false)
						dismissed = true
					}
					if dismissed {
						p.ctrl.MarkDirty(app.DirtyLayout)
						gtx.Execute(op.InvalidateCmd{})
					}
				}
				p.dragging = true
				p.gizmoAxis = -1
				p.gizmoAltSymmetric = false
				p.gizmoFineDrag = false
				p.gizmoFreeRotate = false
				p.gizmoShiftKeyHeld = false
				p.wingNodeFineDrag = false
				p.gizmoAccumM = 0
				p.pressOnEmpty = false
				p.dragMovedPx = 0
				p.pressPos = pe.Position
				p.pressTime = now
				p.marqueeActive = false
				p.rightButtonDown = isSecondary
				p.rightPanStarted = false
				p.panMode = p.rightButtonDown || pe.Buttons.Contain(pointer.ButtonTertiary)
				p.lastPos = pe.Position
				if !p.panMode {
					if isShiftFineDrag(pe.Modifiers) {
						if !p.ctrl.Viewport.RulerActive && p.ctrl.ActiveTool != "measure" && p.ctrl.WingHandlesVisible() && !(liveFlying || p.ctrl.Viewport.ShowFlightHUD) && p.tryBeginWingNodeDrag(pe.Position, physW, physH) {
							p.wingNodeFineDrag = true
						} else if !p.ctrl.Viewport.RulerActive && p.ctrl.ActiveTool != "measure" && ShouldDrawFuselageCenterlineHandles(p.ctrl, liveFlying || p.ctrl.Viewport.ShowFlightHUD) {
							if nKind, nIdx, fIdx, hitNode := p.hitTestFuselageStationNodes(p.ctrl.Camera, pe.Position, physW, physH); hitNode && nKind != "split" {
								p.dragging = false
								if p.beginFuselageNodeDrag(nKind, fIdx, nIdx, pe.Position) {
									p.sculptState().dragFine = true
								}
							} else {
								p.marqueeActive = true
								p.marqueeStart = pe.Position
								p.marqueeEnd = pe.Position
							}
						} else if !p.ctrl.Viewport.RulerActive && p.ctrl.ActiveTool != "measure" {
							if hit, ok := p.hitTestActiveGizmo(p.ctrl.Camera, pe.Position, physW, physH); ok {
								p.beginGizmoDragHit(hit, pe.Position, physW, physH)
								p.setGizmoFineDrag(pe.Modifiers)
							} else {
								p.marqueeActive = true
								p.marqueeStart = pe.Position
								p.marqueeEnd = pe.Position
							}
						} else {
							p.marqueeActive = true
							p.marqueeStart = pe.Position
							p.marqueeEnd = pe.Position
						}
					} else if p.ctrl.Viewport.RulerActive || p.ctrl.ActiveTool == "measure" {
						if snapPt, snapKind, okSnap := SnapMeasurePointToScene(p.ctrl.Camera, pe.Position, physW, physH, p.ctrl.Scene(), 12.0); okSnap {
							MeasurePickPoint(p.ctrl, snapPt, snapKind, th.Units)
						} else {
							compID, _ := p.pickAt(int(pe.Position.X), int(pe.Position.Y))
							if _, isGizmo := pick.IsGizmoComp(compID); isGizmo {
								compID = 0
							}
							if compID != 0 {
								hwID := p.ctrl.ResolveHardwareIDByCompID(compID)
								MeasurePickPart(p.ctrl, compID, hwID, th.Units)
							} else if pt3, ok := viewport.UnprojectScreenToPlaneZ(p.ctrl.Camera, pe.Position, physW, physH, p.ctrl.Camera.Target.Z); ok {
								MeasurePickPoint(p.ctrl, pt3, "", th.Units)
							}
						}
					} else if p.ctrl.WingHandlesVisible() && !(liveFlying || p.ctrl.Viewport.ShowFlightHUD) && p.tryBeginWingNodeDrag(pe.Position, physW, physH) {
						// Wing 3D node drag or bay split handled
					} else if hit, ok := p.hitTestActiveGizmo(p.ctrl.Camera, pe.Position, physW, physH); ok {
						p.beginGizmoDragHit(hit, pe.Position, physW, physH)
					} else if hitH, okH := p.hitTestViewportPointHandles(p.ctrl.Camera, pe.Position, physW, physH); okH && !(liveFlying || p.ctrl.Viewport.ShowFlightHUD) {
						p.beginPointHandleDrag(hitH, pe.Position, physW, physH)
					} else if ShouldDrawFuselageCenterlineHandles(p.ctrl, liveFlying || p.ctrl.Viewport.ShowFlightHUD) {
						if nKind, nIdx, fIdx, hitNode := p.hitTestFuselageStationNodes(p.ctrl.Camera, pe.Position, physW, physH); hitNode {
							p.dragging = false
							if nKind == "split" {
								p.ctrl.InsertFuselageStationAtBayMidpoint(fIdx, nIdx)
							} else {
								p.beginFuselageNodeDrag(nKind, fIdx, nIdx, pe.Position)
							}
						} else {
							compID, _ := p.pickAt(int(pe.Position.X), int(pe.Position.Y))
							hasSel := p.ctrl.SelectionCount() > 0
							if axis, isGizmo := pick.IsGizmoComp(compID); isGizmo && hasSel && p.ctrl.GizmoOverlayVisible() {
								p.beginGizmoDragAt(axis, pe.Position, physW, physH)
							} else if compID != 0 {
								p.handlePickedComponentPress(compID, pe.Position, now, physW, physH)
							} else {
								p.pressOnEmpty = true
							}
						}
					} else {
						compID, _ := p.pickAt(int(pe.Position.X), int(pe.Position.Y))
						hasSel := p.ctrl.SelectionCount() > 0
						if axis, isGizmo := pick.IsGizmoComp(compID); isGizmo && hasSel && p.ctrl.GizmoOverlayVisible() {
							p.beginGizmoDragAt(axis, pe.Position, physW, physH)
						} else if compID != 0 {
							p.handlePickedComponentPress(compID, pe.Position, now, physW, physH)
						} else {
							p.pressOnEmpty = true
						}
					}
				}
			case pointer.Drag:
				st := p.sculptState()
				st.lastCursorPos = pe.Position
				st.hasCursorPos = true
				if pe.Buttons.Contain(pointer.ButtonSecondary) && (p.gizmoAxis >= 0 || p.isPointHandleDragActive() || p.wingNodeDragIdx >= 0 || p.fusNodeDragKind != "") {
					p.CancelActiveGizmoDrag()
					gizmoDragDirty = false
					gtx.Execute(op.InvalidateCmd{})
					continue
				}
				dxPx := float64(pe.Position.X - p.lastPos.X)
				dyPx := float64(pe.Position.Y - p.lastPos.Y)
				p.dragMovedPx += math.Hypot(dxPx, dyPx)
				if p.marqueeActive {
					p.marqueeEnd = pe.Position
					p.lastPos = pe.Position
					p.ctrl.MarkDirty(app.DirtyCamera)
				} else if p.isPointHandleDragActive() {
					p.lastPos = pe.Position
					p.previewPointHandleDrag(pe.Position, physW, physH, isShiftFineDrag(pe.Modifiers))
				} else if p.wingNodeDragIdx >= 0 {
					p.lastPos = pe.Position
					p.previewWingNodeDragWithMods(pe.Position, physW, physH, pe.Modifiers)
				} else if p.fusNodeDragKind != "" {
					p.lastPos = pe.Position
					p.previewFuselageNodeDragWithMods(pe.Position, physW, physH, pe.Modifiers)
				} else if p.gizmoAxis >= gizmoHitPlaneXY && p.gizmoAxis <= gizmoHitPlaneYZ {
					fine := p.setGizmoFineDrag(pe.Modifiers)
					normal := gizmoPlaneNormal(p.gizmoAxis, p.gizmoDragBasis)
					if hitPt, ok := viewport.IntersectScreenRayWithPlane(p.ctrl.Camera, pe.Position, physW, physH, p.gizmoDragOrigin, normal); ok {
						if !p.gizmoPlaneHasHit {
							p.gizmoPlaneStart = hitPt
							p.gizmoPlaneHasHit = true
						}
						delta := hitPt.Sub(p.gizmoPlaneStart)
						delta = delta.Sub(normal.Scale(delta.Dot(normal)))
						if fine {
							delta = delta.Scale(FineDragScale)
						}
						p.gizmoAccumVec = delta
					} else {
						axA, axB := viewport.GizmoPlaneAxes(p.gizmoAxis)
						dA := projectGizmoDirDelta(p.ctrl.Camera, p.gizmoDragOrigin, p.gizmoDragBasis[axA], dxPx, dyPx, physW, physH, fine)
						dB := projectGizmoDirDelta(p.ctrl.Camera, p.gizmoDragOrigin, p.gizmoDragBasis[axB], dxPx, dyPx, physW, physH, fine)
						p.gizmoAccumVec = p.gizmoAccumVec.Add(p.gizmoDragBasis[axA].Scale(dA)).Add(p.gizmoDragBasis[axB].Scale(dB))
					}
					p.lastPos = pe.Position
					gizmoDragDirty = true
				} else if p.gizmoAxis == gizmoHitScaleUniform {
					fine := p.setGizmoFineDrag(pe.Modifiers)
					p.gizmoAltSymmetric = true
					scaleSens := 0.012
					if fine {
						scaleSens *= FineDragScale
					}
					p.gizmoAccumM += (dxPx - dyPx) * scaleSens
					p.lastPos = pe.Position
					gizmoDragDirty = true
				} else if isGizmoAxisHit(p.gizmoAxis) {
					fine := p.setGizmoFineDrag(pe.Modifiers)
					p.gizmoAltSymmetric = pe.Modifiers.Contain(key.ModAlt)
					origin := p.gizmoDragOrigin
					dir := gizmoAxisDir(p.gizmoAxis, p.gizmoDragBasis)
					if p.gizmoMode == "rotate" {
						dDeg := viewport.ComputeGizmoRingRotateDeg(p.ctrl.Camera, origin, dir, p.lastPos, pe.Position, physW, physH, false)
						p.gizmoAccumM += dDeg / 25.0
					} else {
						deltaM := projectGizmoDirDelta(
							p.ctrl.Camera,
							origin,
							dir,
							dxPx, dyPx,
							physW, physH,
							fine,
						)
						p.gizmoAccumM += deltaM
					}
					p.lastPos = pe.Position
					gizmoDragDirty = true
				} else if p.dragging {
					if p.panMode {
						if p.rightButtonDown && !p.rightPanStarted {
							disp := math.Hypot(float64(pe.Position.X-p.pressPos.X), float64(pe.Position.Y-p.pressPos.Y))
							if disp <= rightClickPanDeadzonePx && p.dragMovedPx <= rightClickPanDeadzonePx {
								p.lastPos = pe.Position
								continue
							}
							p.rightPanStarted = true
							p.lastPos = pe.Position
							continue
						}
						p.ctrl.StopCameraGlide()
						p.ctrl.StopViewportCameraGlide()
						focusGliding = false
						viewCubeGliding = false
						wpp := p.ctrl.Camera.WorldPerPixel(physH, p.ctrl.Camera.Distance)
						p.ctrl.Camera.PanWorld(dxPx*wpp, dyPx*wpp)
					} else {
						p.ctrl.StopCameraGlide()
						p.ctrl.StopViewportCameraGlide()
						focusGliding = false
						viewCubeGliding = false
						if p.ctrl.Camera.Proj == camera.Orthographic {
							p.ctrl.Camera.Proj = camera.Perspective
						}
						const orbitRadPerPx = 0.0042
						p.ctrl.Camera.Orbit(-dxPx*orbitRadPerPx, dyPx*orbitRadPerPx)
					}
					p.lastPos = pe.Position
					p.ctrl.MarkDirty(app.DirtyCamera)
				}
			case pointer.Release:
				dispFromPress := math.Hypot(float64(pe.Position.X-p.pressPos.X), float64(pe.Position.Y-p.pressPos.Y))
				isQuickRightClick := !p.pressTime.IsZero() && now.Sub(p.pressTime) < 280*time.Millisecond
				if p.rightButtonDown && !p.rightPanStarted && dispFromPress <= rightClickPanDeadzonePx && (p.dragMovedPx <= rightClickPanDeadzonePx || isQuickRightClick) {
					cb := p.canvasCallbacks(physW, physH)
					if cb.OnSecondaryClick != nil {
						cb.OnSecondaryClick(pe.Position, pe.Modifiers, now)
					}
					gtx.Execute(op.InvalidateCmd{})
				} else if p.marqueeActive {
					p.marqueeEnd = pe.Position
					p.marqueeActive = false
					if math.Abs(float64(p.marqueeEnd.X-p.marqueeStart.X)) > 4 || math.Abs(float64(p.marqueeEnd.Y-p.marqueeStart.Y)) > 4 {
						p.SelectInBox(p.marqueeStart, p.marqueeEnd, physW, physH)
					} else {
						compID, _ := p.pickAt(int(pe.Position.X), int(pe.Position.Y))
						if _, isGizmo := pick.IsGizmoComp(compID); isGizmo {
							compID = 0
						}
						if compID != 0 {
							p.TogglePickedComponent(compID)
						}
					}
				} else if p.isPointHandleDragActive() {
					p.finishPointHandleDrag(true)
				} else if p.wingNodeDragIdx >= 0 {
					p.finishWingNodeDragWithMods(pe.Position, physW, physH, true, pe.Modifiers)
				} else if p.fusNodeDragKind != "" {
					p.finishFuselageNodeDrag(pe.Position, physW, physH, true)
				} else if p.gizmoAxis == gizmoHitScaleUniform {
					p.setGizmoFineDrag(pe.Modifiers)
					gizmoDragDirty = false
					p.finishUniformScaleDrag(true)
				} else if p.gizmoAxis >= 0 {
					p.setGizmoFineDrag(pe.Modifiers)
					gizmoDragDirty = false
					p.finishGizmoDrag(true)
				} else if p.pressOnEmpty && p.dragMovedPx <= 4.0 {
					p.ov.wingLastClickComp = 0
					p.ov.wingLastClickTime = time.Time{}
					p.ov.fuselageLastClickComp = 0
					p.ov.fuselageLastClickTime = time.Time{}
					if p.ctrl.Viewport.EditWingNodes {
						p.ctrl.SetWingShapeMode(false)
					}
					if p.ctrl.Viewport.EditFuselageNodes {
						p.ctrl.SetFuselageShapeMode(false)
					}
					if p.ctrl.SelectionCount() > 0 {
						p.ctrl.SetSelection(0, "", true)
					}
				}
				p.dragging = false
				p.panMode = false
				p.rightButtonDown = false
				p.rightPanStarted = false
				p.pressOnEmpty = false
				p.ctrl.MarkDirty(app.DirtyCamera)
			case pointer.Cancel:
				p.clearHoverPickPending()
				if p.HasActiveFuselageModal() {
					p.finishFuselageModalOp(false)
				}
				if p.wingNodeDragIdx >= 0 {
					p.finishWingNodeDrag(pe.Position, physW, physH, false)
				}
				if p.fusNodeDragKind != "" {
					p.finishFuselageNodeDrag(pe.Position, physW, physH, false)
				}
				if p.isPointHandleDragActive() {
					p.finishPointHandleDrag(false)
				}
				if p.gizmoAxis == gizmoHitScaleUniform {
					gizmoDragDirty = false
					p.finishUniformScaleDrag(false)
				} else if p.gizmoAxis >= 0 {
					gizmoDragDirty = false
					p.finishGizmoDrag(false)
				}
				p.dragging = false
				p.panMode = false
				p.rightButtonDown = false
				p.rightPanStarted = false
				p.pressOnEmpty = false
				p.marqueeActive = false
				p.gizmoHoverAxis = gizmoHitNone
				p.wingNodeHoverIdx = -1
				p.stationNodeHoverKind = ""
				p.stationNodeHoverIdx = -1
				p.ctrl.MarkDirty(app.DirtyCamera)
			case pointer.Leave:
				p.clearHoverPickPending()
				p.ctrl.Viewport.HoverCompID = 0
				p.ctrl.Viewport.HoverHardwareID = ""
				if p.gizmoHoverAxis != gizmoHitNone || p.wingNodeHoverIdx >= 0 || p.stationNodeHoverKind != "" {
					p.gizmoHoverAxis = gizmoHitNone
					p.wingNodeHoverIdx = -1
					p.stationNodeHoverKind = ""
					p.stationNodeHoverIdx = -1
					p.ctrl.MarkDirty(app.DirtyCamera)
				}
			case pointer.Move:
				st := p.sculptState()
				st.lastCursorPos = pe.Position
				st.hasCursorPos = true
				if st.modalKind != "" {
					p.previewFuselageModalOp(pe.Position, physW, physH, pe.Modifiers)
					p.ctrl.MarkDirty(app.DirtyCamera)
					break
				}
				if !p.dragging && !p.panMode && !p.marqueeActive && p.gizmoAxis < 0 && p.wingNodeDragIdx < 0 && p.fusNodeDragKind == "" {
					if p.ctrl.WingHandlesVisible() && !(liveFlying || p.ctrl.Viewport.ShowFlightHUD) {
						if idx, _, hitWing := p.hitTestWingNodeHandle(pe.Position, physW, physH); hitWing {
							if p.wingNodeHoverIdx != idx || p.gizmoHoverAxis != gizmoHitNone || p.stationNodeHoverKind != "" {
								p.wingNodeHoverIdx = idx
								p.gizmoHoverAxis = gizmoHitNone
								p.stationNodeHoverKind = ""
								p.stationNodeHoverIdx = -1
								p.ctrl.MarkDirty(app.DirtyCamera)
							}
							p.clearHoverPickPending()
							p.ctrl.Viewport.HoverCompID = 0
							p.ctrl.Viewport.HoverHardwareID = ""
							break
						}
					}
					if p.wingNodeHoverIdx >= 0 {
						p.wingNodeHoverIdx = -1
						p.ctrl.MarkDirty(app.DirtyCamera)
					}
					if hit, ok := p.hitTestActiveGizmo(p.ctrl.Camera, pe.Position, physW, physH); ok {
						if p.gizmoHoverAxis != hit || p.stationNodeHoverKind != "" {
							p.gizmoHoverAxis = hit
							p.stationNodeHoverKind = ""
							p.stationNodeHoverIdx = -1
							p.ctrl.MarkDirty(app.DirtyCamera)
						}
						p.clearHoverPickPending()
						p.ctrl.Viewport.HoverCompID = 0
						p.ctrl.Viewport.HoverHardwareID = ""
					} else if ShouldDrawFuselageCenterlineHandles(p.ctrl, liveFlying || p.ctrl.Viewport.ShowFlightHUD) {
						if nKind, nIdx, _, hitNode := p.hitTestFuselageStationNodes(p.ctrl.Camera, pe.Position, physW, physH); hitNode {
							if p.gizmoHoverAxis != gizmoHitNone || p.stationNodeHoverKind != nKind || p.stationNodeHoverIdx != nIdx {
								p.gizmoHoverAxis = gizmoHitNone
								p.stationNodeHoverKind = nKind
								p.stationNodeHoverIdx = nIdx
								p.ctrl.MarkDirty(app.DirtyCamera)
							}
							p.clearHoverPickPending()
						} else {
							if p.gizmoHoverAxis != gizmoHitNone || p.stationNodeHoverKind != "" {
								p.gizmoHoverAxis = gizmoHitNone
								p.stationNodeHoverKind = ""
								p.stationNodeHoverIdx = -1
								p.ctrl.MarkDirty(app.DirtyCamera)
							}
							p.hoverPickPending = true
							p.hoverPickPendingPos = pe.Position
							p.hoverPickLastMove = now
							movedPx := math.Hypot(float64(pe.Position.X-p.hoverPickPos.X), float64(pe.Position.Y-p.hoverPickPos.Y))
							if movedPx >= 6.0 && (p.hoverPickTime.IsZero() || now.Sub(p.hoverPickTime) >= 50*time.Millisecond) {
								p.runHoverPick(pe.Position, now)
							} else if !p.hoverPickWakeScheduled {
								p.hoverPickWakeScheduled = true
								gtx.Execute(op.InvalidateCmd{At: now.Add(50 * time.Millisecond)})
							}
						}
					} else {
						if p.gizmoHoverAxis != gizmoHitNone || p.stationNodeHoverKind != "" {
							p.gizmoHoverAxis = gizmoHitNone
							p.stationNodeHoverKind = ""
							p.stationNodeHoverIdx = -1
							p.ctrl.MarkDirty(app.DirtyCamera)
						}
						p.hoverPickPending = true
						p.hoverPickPendingPos = pe.Position
						p.hoverPickLastMove = now
						movedPx := math.Hypot(float64(pe.Position.X-p.hoverPickPos.X), float64(pe.Position.Y-p.hoverPickPos.Y))
						if movedPx >= 6.0 && (p.hoverPickTime.IsZero() || now.Sub(p.hoverPickTime) >= 50*time.Millisecond) {
							p.runHoverPick(pe.Position, now)
						} else if !p.hoverPickWakeScheduled {
							p.hoverPickWakeScheduled = true
							gtx.Execute(op.InvalidateCmd{At: now.Add(50 * time.Millisecond)})
						}
					}
				}
			case pointer.Scroll:
				if pe.Scroll.Y != 0 {
					p.ctrl.StopCameraGlide()
					p.ctrl.StopViewportCameraGlide()
					focusGliding = false
					viewCubeGliding = false
					p.lastScrollTime = now
					gtx.Execute(op.InvalidateCmd{At: now.Add(200 * time.Millisecond)})
					p.zoomCameraAtCursor(pe.Position, pe.Scroll.Y, physW, physH)
					p.ctrl.MarkDirty(app.DirtyCamera)
				}
			}
		}
	}
	if p.isAnyHandleDragActive() || p.isPointHandleDragActive() {
		_, _ = gtx.Event(key.FocusFilter{Target: &p.focusTag})
		const optMods = key.ModShift | key.ModCtrl | key.ModAlt | key.ModSuper
		for {
			ev, ok := gtx.Event(
				key.Filter{Focus: &p.focusTag, Name: key.NameShift, Optional: optMods},
				key.Filter{Focus: &p.focusTag, Name: key.NameEscape, Optional: optMods},
			)
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok {
				if ke.Name == key.NameEscape && ke.State == key.Press {
					p.CancelActiveGizmoDrag()
					gizmoDragDirty = false
					gtx.Execute(op.InvalidateCmd{})
					continue
				}
				nextFine := ke.State == key.Press
				p.gizmoShiftKeyHeld = nextFine
				if p.gizmoAxis >= 0 {
					p.gizmoFineDrag = nextFine
					if p.gizmoMode == "rotate" {
						p.gizmoFreeRotate = nextFine
					}
					gizmoDragDirty = true
				}
				if p.wingNodeDragIdx >= 0 {
					p.wingNodeFineDrag = nextFine
				}
				if p.fusNodeDragKind != "" {
					p.sculptState().dragFine = nextFine
				}
				p.ctrl.MarkDirty(app.DirtyCamera)
			}
		}
	}
	p.handleFuselageShapeHotkeys(gtx, physW, physH)

	if p.hoverPickPending && !p.dragging && !p.panMode && !p.marqueeActive && p.gizmoAxis < 0 && p.fusNodeDragKind == "" {
		if now.Sub(p.hoverPickLastMove) >= 50*time.Millisecond {
			p.runHoverPick(p.hoverPickPendingPos, now)
		} else {
			p.hoverPickWakeScheduled = true
			gtx.Execute(op.InvalidateCmd{At: p.hoverPickLastMove.Add(50 * time.Millisecond)})
		}
	}
	if gizmoDragDirty && p.gizmoAxis >= 0 {
		if p.gizmoAxis == gizmoHitScaleUniform {
			p.previewUniformScaleDrag()
		} else {
			p.previewGizmoDrag()
		}
	}

	p.renderMu.Lock()
	scrollActive := !p.lastScrollTime.IsZero() && now.Sub(p.lastScrollTime) < 200*time.Millisecond
	interactive := p.dragging || p.panMode || scrollActive || p.gizmoAxis >= 0 || p.wingNodeDragIdx >= 0 || p.fusNodeDragKind != "" || p.HasActiveFuselageModal() || p.marqueeActive || p.ctrl.Animating || p.ctrl.HasPreviewModel() || focusGliding || viewCubeGliding || liveFlying
	isPathTrace := p.ctrl.Shading == swrast.ShadingPathTrace
	effectiveShading := p.ctrl.Shading
	backend := p.activeBackendLocked()
	if isPathTrace && interactive {
		effectiveShading = swrast.ShadingMatte
		if backend != nil {
			backend.ResetPathTraceAccum()
		}
	}
	renderCam := p.ctrl.Camera
	if liveFlying {
		renderCam = p.ctrl.ChaseCamera(p.ctrl.Camera)
	}
	isCPUFallback := backend == nil || isBackendFallback(backend)
	useSSAA := isCPUFallback && !interactive
	useFXAA := isCPUFallback && interactive
	renderScene := p.ctrl.SceneWithFocus(p.ctrl.Scene())
	var hideGizmo, hideLoops bool
	if renderScene != nil {
		hideGizmo = renderScene.Gizmo != nil && !p.ctrl.GizmoOverlayVisible()
		hideLoops = (len(renderScene.StationLoops) > 0 || len(renderScene.ActiveLoop) > 0) &&
			(p.ctrl.FuselageHandlesVisible() || p.ctrl.ShowLoopEditor)
		if hideGizmo || hideLoops {
			scCopy := *renderScene
			if hideGizmo {
				scCopy.Gizmo = nil
			}
			if hideLoops {
				scCopy.StationLoops = nil
				scCopy.ActiveLoop = nil
			}
			renderScene = &scCopy
		}
	}
	var w56Changed bool
	renderScene, w56Changed = p.applyWave56SceneOverlays(renderScene)
	w56HasL3Cp := p.hasActiveWave56L3Cp() && renderScene != nil && renderScene.Aero != nil
	if w56HasL3Cp {
		effectiveShading = swrast.ShadingColormap
	}
	var fComp, fSym uint32
	fDimQ := uint16(1000)
	if renderScene != nil && (renderScene.FocusCompID != 0 || renderScene.FocusHardwareID != "") && renderScene.FocusDimAlpha > 0 && renderScene.FocusDimAlpha < 0.99 {
		fComp = renderScene.FocusCompID
		fSym = renderScene.FocusSymCompID
		q := int(math.Round(float64(renderScene.FocusDimAlpha) * 1000.0))
		if q < 0 {
			q = 0
		} else if q > 1000 {
			q = 1000
		}
		fDimQ = uint16(q)
	}
	key := viewportCacheKey{
		sceneVersion:    p.ctrl.SceneVersion(),
		camera:          renderCam,
		shading:         effectiveShading,
		viewportShading: p.ctrl.ViewportShading,
		colormap:        p.ctrl.Colormap,
		showMachCone:    p.ctrl.ShowMachCone,
		showRCSOverlay:  p.ctrl.ShowRCSOverlay,
		showMarkers:     p.ctrl.CGNPOverlayVisible(),
		showTriad:       liveFlying,
		hideGizmo:       hideGizmo,
		hideLoops:       hideLoops,
		sliceActive:     p.ctrl.SliceActive,
		sliceX:          p.ctrl.SliceX,
		focusCompID:     fComp,
		focusSymCompID:  fSym,
		focusDimQuant:   fDimQ,
		physW:           physW,
		physH:           physH,
		darkTheme:       th.Dark,
		ssaa2x:          useSSAA,
		fxaa:            useFXAA,
	}

	if effectiveShading == swrast.ShadingColormap && renderScene != nil && !w56HasL3Cp {
		fm := GetActiveAeroFieldMesh(p.ctrl)
		if fm == nil {
			fm = p.ctrl.AeroFieldMesh()
		}
		if fm != nil {
			if ov := BuildAeroFieldMeshCpOverlay(renderScene.Primary, fm); ov != nil {
				scCopy := *renderScene
				scCopy.Aero = ov
				renderScene = &scCopy
			}
		} else if aeroSt, _ := p.ctrl.LiveAeroMassSnapshot(); len(aeroSt.PanelDCp) == 0 && renderScene.Aero != nil {
			scCopy := *renderScene
			scCopy.Aero = nil
			renderScene = &scCopy
		}
	}
	slicePtr, sliceAxis, slicePos := ComputeSectionSlicePlane(p.ctrl)
	b2Slice := getPanelB2(p)
	panelB2Mu.Lock()
	sliceChanged := b2Slice.lastSliceAxis != sliceAxis || b2Slice.lastSlicePos != slicePos
	panelB2Mu.Unlock()

	usePathTracePass := effectiveShading == swrast.ShadingPathTrace
	cyclesModalOpen := p.ctrl.IsCyclesOverlayOpen()
	if usePathTracePass && backend != nil && (!p.cacheValid || p.cacheKey.shading != swrast.ShadingPathTrace) {
		backend.ResetPathTraceAccum()
	}
	ptSamples := 0
	if usePathTracePass && backend != nil {
		ptSamples = backend.PathTraceSampleCount()
	}
	needPTAccum := usePathTracePass && backend != nil && !cyclesModalOpen && ptSamples < LiveRTMaxSamples
	needRender := !p.cacheValid || p.cacheKey != key || sliceChanged || w56Changed || needPTAccum || (backend == nil && p.fb == nil) || (backend != nil && p.vkImg == nil)
	if needRender {
		panelB2Mu.Lock()
		b2Slice.lastSliceAxis = sliceAxis
		b2Slice.lastSlicePos = slicePos
		panelB2Mu.Unlock()
		opts := swrast.Options{
			Width:        physW,
			Height:       physH,
			Camera:       renderCam,
			Shading:      effectiveShading,
			ColormapName: p.ctrl.Colormap,
			ShowColorbar: effectiveShading == swrast.ShadingColormap,
			ShowMarkers:  p.ctrl.CGNPOverlayVisible(),
			ShowTriad:    liveFlying,
			SlicePlane:   slicePtr,
			DarkTheme:    th.Dark,
			HalfRes:      false,
			SSAA2x:       useSSAA,
			FXAA:         useFXAA,
		}
		var outImg *image.RGBA
		usedZeroCopyOrbit := false
		if backend != nil {
			backend.SetViewportShadingMode(p.ctrl.ViewportShading)
			// 200+ FPS zero-copy DMABUF fast path during interactive orbit/pan/zoom on Wayland:
			// renders directly into the Vulkan DMABUF resolve image with 0 CPU readback,
			// 0 memcpy, 0 glTexImage2D uploads, and 0 per-frame ImageOp allocations.
			if interactive && !usePathTracePass && p.vk != nil && p.vkImg != nil &&
				p.vkImg.Bounds().Dx() == physW && p.vkImg.Bounds().Dy() == physH &&
				os.Getenv("WAYLAND_DISPLAY") != "" {
				if _, gErr := p.vk.RenderGPU(renderScene, opts, p.ctrl.GeomVersion()); gErr == nil {
					if dm, ok := p.vk.ExportDMABUF(); ok && dm.Valid() {
						if p.zeroCopy == nil {
							p.zeroCopy = viewport.NewZeroCopyBridge(nil, 0, nil)
						}
						if _, dmErr := p.zeroCopy.UpdateFromDMABUF(dm, p.vkImg); dmErr == nil {
							outImg = p.vkImg
							usedZeroCopyOrbit = true
						}
					}
				}
			}
			if !usedZeroCopyOrbit {
				if img, err := backend.Render(p.vkImg, renderScene, opts, p.ctrl.GeomVersion()); err == nil {
					p.vkImg = img
					outImg = img
					if usePathTracePass {
						ptSamples = backend.PathTraceSampleCount()
					}
				} else {
					// Graceful runtime fallback to software rasterizer
					fmt.Fprintf(os.Stderr, "[aperture/render] runtime fallback to CPU swrast: %v\n", err)
					_ = p.closeBackendLocked()
					backend = nil
					ptSamples = 0
					p.ctrl.RenderBackendLabel = defaultSWRastLabel
				}
			}
		}
		if outImg == nil {
			if p.fb == nil || p.fb.Width != physW || p.fb.Height != physH {
				p.fb = swrast.NewFramebuffer(physW, physH)
			}
			swrast.Render(p.fb, renderScene, opts)
			outImg = p.fb.Image
		}
		if !usedZeroCopyOrbit {
			if p.zeroCopy == nil {
				p.zeroCopy = viewport.NewZeroCopyBridge(nil, 0, nil)
			}
			usedZC := false
			if backend != nil {
				usedZC, _, _ = p.zeroCopy.UpdateFromBackend(backend, outImg)
			} else {
				_ = p.zeroCopy.UpdateFallback(outImg)
			}
			if !usedZC {
				p.cachedOp = paint.NewImageOp(outImg)
			}
			p.blurSeq++
			p.cachedSharpImg = outImg
			p.cachedBlurSize = image.Pt(physW, physH)
		}
		p.cacheKey = key
		p.cacheValid = true
	}
	cachedOp := p.cachedOp
	zc := p.zeroCopy
	sharpBackdrop := p.cachedSharpImg
	blurVer := p.blurSeq
	liveRTHasGPU := backend != nil && !isBackendFallback(backend)
	p.renderMu.Unlock()

	if liveFlying || focusGliding || viewCubeGliding || (usePathTracePass && liveRTHasGPU && !cyclesModalOpen && ptSamples > 0 && ptSamples < LiveRTMaxSamples) {
		gtx.Execute(op.InvalidateCmd{})
	}

	if zc == nil {
		cachedOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
	} else if _, ok := zc.Present(gtx.Ops); !ok {
		cachedOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
	}
	if sharpBackdrop != nil {
		components.SetFrameBackdropVersion(sharpBackdrop, image.Rect(0, 0, physW, physH), blurVer)
	}

	// Draw translucent 2D marquee selection box while Shift+Dragging
	if p.marqueeActive {
		viewport.DrawMarqueeOverlay(gtx, th, viewport.MarqueeState{
			Active:  true,
			Start:   p.marqueeStart,
			Current: p.marqueeEnd,
		})
	}

	if p.gizmoAxis >= 0 || p.wingNodeDragIdx >= 0 || p.fusNodeDragKind != "" {
		pointer.CursorGrabbing.Add(gtx.Ops)
	} else if p.gizmoHoverAxis >= 0 || p.stationNodeHoverKind == "cap_front" || p.stationNodeHoverKind == "cap_rear" ||
		p.stationNodeHoverKind == "station" || p.stationNodeHoverKind == "ring_y" ||
		p.stationNodeHoverKind == "ring_z_top" || p.stationNodeHoverKind == "ring_z_bot" ||
		p.stationNodeHoverKind == "loop_move_x" || p.stationNodeHoverKind == "loop_move_y" ||
		p.stationNodeHoverKind == "loop_move_z" || p.stationNodeHoverKind == "loop_scale_y" ||
		p.stationNodeHoverKind == "loop_scale_z" || p.stationNodeHoverKind == "loop_rotate" {
		pointer.CursorGrab.Add(gtx.Ops)
	} else if p.wingNodeHoverIdx >= 0 || p.stationNodeHoverKind != "" {
		pointer.CursorPointer.Add(gtx.Ops)
	}

	area.Pop()

	if isPathTrace {
		p.ctrl.SetLiveRTProgress(ptSamples, liveRTHasGPU)
	} else {
		p.ctrl.SetLiveRTProgress(0, false)
	}
	flightHUDActive := liveFlying || p.ctrl.Viewport.ShowFlightHUD
	bottomReserved := 0
	if !liveFlying && p.ctrl.ActiveWorkspace() == app.WorkspaceModel && physW >= 420 && physH >= 240 {
		bottomReserved = gtx.Dp(unit.Dp(48))
	}
	if p.ctrl.Viewport.ShowSectionBar || p.ctrl.SliceActive {
		bottomReserved += gtx.Dp(unit.Dp(40))
	}

	// Draw on-canvas 3D workstation overlays (ViewCube, Transform Gizmo, CG/NP, Vectors, Pipes, Hover HUD).
	if !flightHUDActive {
		palB2 := makeCADOverlayPalette(th)
		p.drawThreeViewPlanesOverlay(gtx, renderCam, palB2, physW, physH)
		p.drawMassAndPointHandlesOverlay(gtx, th, renderCam, palB2, physW, physH)
		p.drawWave56ActiveOverlaysBadge(gtx, th, palB2, physW, physH, bottomReserved)
	}
	p.layoutViewportCanvasOverlays(gtx, th, renderCam, physW, physH, bottomReserved, flightHUDActive)

	// Overlay Fighter Test-Flight HUD when Live Fly or Flight HUD toggle is active.
	if flightHUDActive {
		LayoutFlyViewportOverlay(gtx, th, p.ctrl)
	}
	if !liveFlying {
		toolTopY := physH
		if p.ctrl.ActiveWorkspace() == app.WorkspaceModel && physW >= 420 && physH >= 240 {
			if p.floatingShell {
				toolTopY = max(0, physH-gtx.Dp(unit.Dp(58)))
				popX := max(gtx.Dp(unit.Dp(12))+p.leftInsetPx, (physW+p.leftInsetPx-p.rightInsetPx-gtx.Dp(unit.Dp(420)))/2)
				p.layoutFloatingHUDPopovers(gtx, th, physW, physH, popX, toolTopY)
			} else {
				toolTopY = p.layoutFloatingHUD(gtx, th, physW, physH)
			}
		}
		if p.ctrl.Viewport.ShowSectionBar || p.ctrl.SliceActive {
			p.layoutSectionCutBar(gtx, th, physW, toolTopY)
		}
	}
	if cyclesModalOpen && physW >= 360 && physH >= 240 {
		p.layoutCyclesOverlay(gtx, th, physW, physH)
	}
	if p.ctxMenuOpen {
		p.layoutContextMenu(gtx, th, physW, physH)
	}
}

// zoomCameraAtCursor converts Gio pixel coordinates in [0, physW] x [0, physH]
// into OpenGL/CAD NDC [-1, 1] (y up) and invokes Gongjang-core Camera.ZoomAtCursor
// so both Perspective and Orthographic zoom stay anchored under the cursor (#50).
func (p *ViewportPanel) zoomCameraAtCursor(pos f32.Point, scrollY float32, physW, physH int) {
	if p == nil || p.ctrl == nil || scrollY == 0 {
		return
	}
	w := float64(max(1, physW))
	h := float64(max(1, physH))
	ndcX := math.Max(-1.0, math.Min(1.0, (2.0*float64(pos.X)/w)-1.0))
	ndcY := math.Max(-1.0, math.Min(1.0, 1.0-(2.0*float64(pos.Y)/h)))
	aspect := w / h
	p.ctrl.Camera.ZoomAtCursor(ndcX, ndcY, ViewportScrollZoomFactor(scrollY), aspect)
}

func (p *ViewportPanel) handlePickedComponentPress(compID uint32, pos f32.Point, now time.Time, physW, physH int) {
	alreadySelected := p.ctrl.SelectedComp == compID
	isHW := p.ctrl.ResolveHardwareIDByCompID(compID) != ""
	cur := p.ctrl.Store.Snapshot()
	isWing := false
	isFuselage := false
	if !isHW && cur != nil {
		fIdx := int(compID) - 1
		if fIdx >= 0 && fIdx < len(cur.Geometry.Fuselages) {
			isFuselage = true
		} else {
			wIdx := int(compID) - len(cur.Geometry.Fuselages) - 1
			isWing = wIdx >= 0 && wIdx < len(cur.Geometry.Wings)
		}
	}

	p.SelectPickedComponent(compID)

	if isWing {
		p.ov.fuselageLastClickComp = 0
		p.ov.fuselageLastClickTime = time.Time{}
		if p.ctrl.Viewport.EditFuselageNodes {
			p.ctrl.SetFuselageShapeMode(false)
		}
		dx := float64(pos.X - p.ov.wingLastClickPos.X)
		dy := float64(pos.Y - p.ov.wingLastClickPos.Y)
		if alreadySelected && p.ov.wingLastClickComp == compID && !p.ov.wingLastClickTime.IsZero() &&
			now.Sub(p.ov.wingLastClickTime) <= 450*time.Millisecond && math.Hypot(dx, dy) <= 8.0 {
			p.ctrl.SetWingShapeMode(true)
			p.ov.wingLastClickComp = 0
			p.ov.wingLastClickTime = time.Time{}
			p.dragging = false
			return
		}
		p.ov.wingLastClickComp = compID
		p.ov.wingLastClickTime = now
		p.ov.wingLastClickPos = pos
		return
	}

	p.ov.wingLastClickComp = 0
	p.ov.wingLastClickTime = time.Time{}
	if p.ctrl.Viewport.EditWingNodes {
		p.ctrl.SetWingShapeMode(false)
	}

	if isFuselage {
		dx := float64(pos.X - p.ov.fuselageLastClickPos.X)
		dy := float64(pos.Y - p.ov.fuselageLastClickPos.Y)
		if alreadySelected && p.ov.fuselageLastClickComp == compID && !p.ov.fuselageLastClickTime.IsZero() &&
			now.Sub(p.ov.fuselageLastClickTime) <= 450*time.Millisecond && math.Hypot(dx, dy) <= 8.0 {
			p.ctrl.SetFuselageShapeMode(true)
			p.ov.fuselageLastClickComp = 0
			p.ov.fuselageLastClickTime = time.Time{}
			p.dragging = false
			return
		}
		p.ov.fuselageLastClickComp = compID
		p.ov.fuselageLastClickTime = now
		p.ov.fuselageLastClickPos = pos
		if alreadySelected || p.ctrl.ShowLoopEditor || p.ctrl.FuselageHandlesVisible() {
			p.selectNearestFuselageStationAndVert(int(compID)-1, pos, physW, physH)
		}
		return
	}

	p.ov.fuselageLastClickComp = 0
	p.ov.fuselageLastClickTime = time.Time{}
	if p.ctrl.Viewport.EditFuselageNodes {
		p.ctrl.SetFuselageShapeMode(false)
	}
}

func (p *ViewportPanel) clearHoverPickPending() {
	p.hoverPickPending = false
	p.hoverPickWakeScheduled = false
}

func (p *ViewportPanel) runHoverPick(pos f32.Point, now time.Time) {
	p.clearHoverPickPending()
	p.hoverPickPos = pos
	p.hoverPickTime = now
	compID, _ := p.pickAt(int(pos.X), int(pos.Y))
	if _, isGizmo := pick.IsGizmoComp(compID); isGizmo {
		compID = 0
	}
	if compID != 0 {
		if hwID := p.ctrl.ResolveHardwareIDByCompID(compID); hwID != "" {
			p.ctrl.Viewport.HoverHardwareID = hwID
			p.ctrl.Viewport.HoverCompID = 0
		} else {
			p.ctrl.Viewport.HoverCompID = compID
			p.ctrl.Viewport.HoverHardwareID = ""
		}
	} else {
		p.ctrl.Viewport.HoverCompID = 0
		p.ctrl.Viewport.HoverHardwareID = ""
	}
}
