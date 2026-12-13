package panels

import (
	"fmt"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image/color"
	"math"
	"strings"
)

func (p *ViewportPanel) previewGizmoDrag() {
	// Planar move drag (XY=3, XZ=4, YZ=5).
	if p.gizmoAxis >= gizmoHitPlaneXY && p.gizmoAxis <= gizmoHitPlaneYZ {
		qVec := math3d.Vec3{
			X: QuantizeGizmoDelta(p.gizmoAccumVec.X, "move", p.ctrl.SnapMode),
			Y: QuantizeGizmoDelta(p.gizmoAccumVec.Y, "move", p.ctrl.SnapMode),
			Z: QuantizeGizmoDelta(p.gizmoAccumVec.Z, "move", p.ctrl.SnapMode),
		}
		if p.gizmoHasLastQVec && qVec == p.gizmoLastQVec {
			return
		}
		p.gizmoHasLastQVec = true
		p.gizmoLastQVec = qVec
		p.gizmoPreviewDelta = qVec
		if p.ctrl.TranslatePreviewComponentInPlace(p.gizmoComp, p.gizmoHWID, qVec) {
			return
		}
		if p.gizmoHasOrigHW && p.gizmoHWID != "" && p.ctrl.LiveHardware != nil {
			hwClone := p.ctrl.LiveHardware.Clone()
			if it := hwClone.Find(p.gizmoHWID); it != nil {
				if next, ok := applyHardwareGizmoTranslateVec(p.gizmoOrigHW, qVec); ok {
					*it = next
				} else {
					*it = p.gizmoOrigHW
				}
				p.ctrl.SetPreviewHardware(hwClone)
			}
			return
		}
		cur := p.ctrl.Store.Snapshot()
		if cur == nil || p.gizmoComp == 0 {
			return
		}
		sel := int(p.gizmoComp)
		nFus := len(cur.Geometry.Fuselages)
		if p.gizmoHasOrigFus && sel <= nFus {
			fIdx := sel - 1
			if clone, err := cur.Clone(); err == nil {
				if next, ok := applyFuselageGizmoTranslateVec(p.gizmoOrigFus, qVec); ok {
					clone.Geometry.Fuselages[fIdx] = next
				} else {
					clone.Geometry.Fuselages[fIdx] = cloneFuselageSpec(p.gizmoOrigFus)
				}
				p.ctrl.SetPreviewModel(clone)
			}
			return
		}
		if p.gizmoHasOrigWng {
			if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
				if clone, err := cur.Clone(); err == nil {
					if next, ok := applyWingGizmoTranslateVec(p.gizmoOrigWing, qVec); ok {
						clone.Geometry.Wings[wIdx] = next
					} else {
						clone.Geometry.Wings[wIdx] = cloneWingSpec(p.gizmoOrigWing)
					}
					p.ctrl.SetPreviewModel(clone)
				}
			}
		}
		return
	}

	qVal := QuantizeGizmoDelta(p.gizmoAccumM, p.gizmoMode, p.ctrl.SnapMode)
	if p.gizmoHasLastQVal && qVal == p.gizmoLastQVal {
		return
	}
	p.gizmoHasLastQVal = true
	p.gizmoLastQVal = qVal

	// Sub-millisecond 120+ FPS fast path for GizmoMove drags: translates only the
	// dragged component's vertices in-place without NURBS/BVH/DFM re-tessellation.
	if p.gizmoMode == "move" && p.gizmoAxis >= 0 && p.gizmoAxis <= 2 {
		var delta math3d.Vec3
		switch p.gizmoAxis {
		case 0:
			delta.X = qVal
		case 1:
			delta.Y = qVal
		case 2:
			delta.Z = qVal
		}
		p.gizmoPreviewDelta = delta
		if p.ctrl.TranslatePreviewComponentInPlace(p.gizmoComp, p.gizmoHWID, delta) {
			return
		}
	}

	if p.gizmoHasOrigHW && p.gizmoHWID != "" && p.ctrl.LiveHardware != nil {
		hwClone := p.ctrl.LiveHardware.Clone()
		if it := hwClone.Find(p.gizmoHWID); it != nil {
			next, ok := applyHardwareGizmoTransform(p.gizmoOrigHW, p.gizmoMode, p.gizmoAxis, qVal)
			if ok {
				*it = next
			} else {
				*it = p.gizmoOrigHW
			}
			p.ctrl.SetPreviewHardware(hwClone)
		}
		return
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || p.gizmoComp == 0 {
		return
	}
	sel := int(p.gizmoComp)
	nFus := len(cur.Geometry.Fuselages)
	if p.gizmoHasOrigFus && sel <= nFus {
		fIdx := sel - 1
		clone, err := cur.Clone()
		if err != nil {
			return
		}
		next, ok := applyFuselageGizmoTransformOpts(p.gizmoOrigFus, fIdx, p.gizmoMode, p.gizmoAxis, qVal, p.gizmoAltSymmetric)
		if ok {
			clone.Geometry.Fuselages[fIdx] = next
		} else {
			clone.Geometry.Fuselages[fIdx] = cloneFuselageSpec(p.gizmoOrigFus)
		}
		p.ctrl.SetPreviewModel(clone)
		return
	}
	if p.gizmoHasOrigWng {
		if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
			clone, err := cur.Clone()
			if err != nil {
				return
			}
			next, ok := applyWingGizmoTransform(p.gizmoOrigWing, p.gizmoMode, p.gizmoAxis, qVal)
			if ok {
				clone.Geometry.Wings[wIdx] = next
			} else {
				clone.Geometry.Wings[wIdx] = cloneWingSpec(p.gizmoOrigWing)
			}
			p.ctrl.SetPreviewModel(clone)
		}
	}
}

func (p *ViewportPanel) finishGizmoDrag(commit bool) {
	axis := p.gizmoAxis
	comp := p.gizmoComp
	hwID := p.gizmoHWID
	mode := p.gizmoMode
	qVal := QuantizeGizmoDelta(p.gizmoAccumM, mode, p.ctrl.SnapMode)
	qVec := math3d.Vec3{
		X: QuantizeGizmoDelta(p.gizmoAccumVec.X, "move", p.ctrl.SnapMode),
		Y: QuantizeGizmoDelta(p.gizmoAccumVec.Y, "move", p.ctrl.SnapMode),
		Z: QuantizeGizmoDelta(p.gizmoAccumVec.Z, "move", p.ctrl.SnapMode),
	}
	origFus, hasFus := p.gizmoOrigFus, p.gizmoHasOrigFus
	origWing, hasWing := p.gizmoOrigWing, p.gizmoHasOrigWng
	origHW, hasHW := p.gizmoOrigHW, p.gizmoHasOrigHW

	// Always restore the in-place preview before either reverting (Cancel)
	// or committing ONE coalesced Undo command (Release). Never wipes Redo on Cancel!
	p.restoreGizmoPreviewToOrig()

	altSym := p.gizmoAltSymmetric
	p.gizmoAxis = -1
	p.gizmoAltSymmetric = false
	p.gizmoComp = 0
	p.gizmoHWID = ""
	p.gizmoAccumM = 0
	p.gizmoAccumVec = math3d.Vec3{}
	p.gizmoHasLastQVal = false
	p.gizmoLastQVal = 0
	p.gizmoHasLastQVec = false
	p.gizmoLastQVec = math3d.Vec3{}
	p.gizmoPreviewDelta = math3d.Vec3{}
	p.gizmoPlaneHasHit = false
	p.gizmoPlaneStart = math3d.Vec3{}
	p.gizmoHasOrigFus = false
	p.gizmoHasOrigWng = false
	p.gizmoHasOrigHW = false
	p.ctrl.SetActiveGizmoAxis(-1)

	if commit && axis >= gizmoHitPlaneXY && axis <= gizmoHitPlaneYZ {
		planeName := gizmoPlaneName(axis)
		if hasHW && hwID != "" {
			if next, ok := applyHardwareGizmoTranslateVec(origHW, qVec); ok {
				p.ctrl.UpdateHardwareItem(hwID, func(it *hardware.HardwareItem) {
					*it = next
				})
				return
			}
		} else if hasFus && comp > 0 {
			fIdx := int(comp) - 1
			if next, ok := applyFuselageGizmoTranslateVec(origFus, qVec); ok {
				cmd := &model.FuncCommand{
					CmdID: fmt.Sprintf("gizmo-move-fus-%d-%s", fIdx, planeName),
					Desc:  fmt.Sprintf("Move %s on %s plane", origFus.Name, planeName),
					Paths: []string{"geometry.fuselages", "ref"},
					DoFn: func(m *model.AircraftModel) error {
						if fIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(next)
						}
						app.RecomputeReferenceGeom(m)
						return nil
					},
					UndoFn: func(m *model.AircraftModel) error {
						if fIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(origFus)
						}
						app.RecomputeReferenceGeom(m)
						return nil
					},
				}
				_ = p.ctrl.CommitEditInteractive(cmd)
				return
			}
		} else if hasWing && comp > 0 {
			cur := p.ctrl.Store.Snapshot()
			wIdx := int(comp) - len(cur.Geometry.Fuselages) - 1
			if wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
				if next, ok := applyWingGizmoTranslateVec(origWing, qVec); ok {
					cmd := &model.FuncCommand{
						CmdID: fmt.Sprintf("gizmo-move-wing-%d-%s", wIdx, planeName),
						Desc:  fmt.Sprintf("Move %s on %s plane", origWing.Name, planeName),
						Paths: []string{"geometry.wings", "ref"},
						DoFn: func(m *model.AircraftModel) error {
							if wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = cloneWingSpec(next)
							}
							app.RecomputeReferenceGeom(m)
							return nil
						},
						UndoFn: func(m *model.AircraftModel) error {
							if wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = cloneWingSpec(origWing)
							}
							app.RecomputeReferenceGeom(m)
							return nil
						},
					}
					_ = p.ctrl.CommitEditInteractive(cmd)
					return
				}
			}
		}
	} else if commit && isGizmoAxisHit(axis) {
		axisName := gizmoAxisLabel(axis)
		if hasHW && hwID != "" {
			if next, ok := applyHardwareGizmoTransform(origHW, mode, axis, qVal); ok {
				p.ctrl.UpdateHardwareItem(hwID, func(it *hardware.HardwareItem) {
					*it = next
				})
				return
			}
		} else if hasFus && comp > 0 {
			fIdx := int(comp) - 1
			if next, ok := applyFuselageGizmoTransformOpts(origFus, fIdx, mode, axis, qVal, altSym); ok {
				cmd := &model.FuncCommand{
					CmdID: fmt.Sprintf("gizmo-%s-fus-%d-%s", mode, fIdx, axisName),
					Desc:  fmt.Sprintf("%s %s along %s", strings.ToUpper(mode[:1])+mode[1:], origFus.Name, axisName),
					Paths: []string{"geometry.fuselages", "ref"},
					DoFn: func(m *model.AircraftModel) error {
						if fIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(next)
						}
						app.RecomputeReferenceGeom(m)
						return nil
					},
					UndoFn: func(m *model.AircraftModel) error {
						if fIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(origFus)
						}
						app.RecomputeReferenceGeom(m)
						return nil
					},
				}
				_ = p.ctrl.CommitEditInteractive(cmd)
				return
			}
		} else if hasWing && comp > 0 {
			cur := p.ctrl.Store.Snapshot()
			wIdx := int(comp) - len(cur.Geometry.Fuselages) - 1
			if wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
				if next, ok := applyWingGizmoTransform(origWing, mode, axis, qVal); ok {
					cmd := &model.FuncCommand{
						CmdID: fmt.Sprintf("gizmo-%s-wing-%d-%s", mode, wIdx, axisName),
						Desc:  fmt.Sprintf("%s %s along %s", strings.ToUpper(mode[:1])+mode[1:], origWing.Name, axisName),
						Paths: []string{"geometry.wings", "ref"},
						DoFn: func(m *model.AircraftModel) error {
							if wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = cloneWingSpec(next)
							}
							app.RecomputeReferenceGeom(m)
							return nil
						},
						UndoFn: func(m *model.AircraftModel) error {
							if wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = cloneWingSpec(origWing)
							}
							app.RecomputeReferenceGeom(m)
							return nil
						},
					}
					_ = p.ctrl.CommitEditInteractive(cmd)
					return
				}
			}
		}
	}
	p.ctrl.RebuildScene()
	p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
}

// SimulateGizmoDrag runs a full begin -> preview -> finish(commit) gizmo drag
// sequence on the currently selected component or hardware item (used by tests).
func (p *ViewportPanel) SimulateGizmoDrag(axis int, deltaM float64, commit bool) {
	p.beginGizmoDrag(axis)
	p.gizmoAccumM = deltaM
	p.previewGizmoDrag()
	p.finishGizmoDrag(commit)
}

func (p *ViewportPanel) applyGizmoDrag(axis int, deltaM float64) {
	p.SimulateGizmoDrag(axis, deltaM, true)
}

func toolBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, fn func()) layout.FlexChild {
	return toggleBtn(gtx, th, clk, label, false, fn)
}

func toggleBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, fn func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.ActionButton(gtx, th, clk, label, active, color.NRGBA{}, fn)
		})
	})
}

func accentBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, bg color.NRGBA, fn func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.ActionButton(gtx, th, clk, label, true, bg, fn)
		})
	})
}

func stepperRow(gtx layout.Context, th *theme.Theme, label, value string, decClk, incClk *widget.Clickable, onDec, onInc func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, label+": "+value)
					lbl.TextSize = unit.Sp(12.5)
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				toolBtn(gtx, th, decClk, "-", onDec),
				toolBtn(gtx, th, incClk, "+", onInc),
			)
		})
	})
}

func sectionHeader(gtx layout.Context, th *theme.Theme, title string) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, title)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		})
	})
}

func textLinesPanel(gtx layout.Context, th *theme.Theme, lines []string) layout.Dimensions {
	lbl := material.Body2(th.Mat, strings.Join(lines, "\n"))
	lbl.TextSize = unit.Sp(12.5)
	lbl.Color = th.Pal.TextPrimary
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
}

func unprojectScreenToPlaneZ(cam camera.State, pos f32.Point, w, h int, planeZ float64) (math3d.Vec3, bool) {
	if w <= 0 || h <= 0 {
		return math3d.Vec3{}, false
	}
	eye := cam.Eye()
	fwd, right, up := cam.Basis()
	ndcX := (float64(pos.X)/float64(w))*2.0 - 1.0
	ndcY := 1.0 - (float64(pos.Y)/float64(h))*2.0
	aspect := float64(w) / float64(h)

	var rayOrigin, rayDir math3d.Vec3
	if cam.Proj == camera.Orthographic {
		halfH := cam.OrthoHalfH
		if halfH <= 0.1 {
			halfH = 6.0
		}
		halfW := halfH * aspect
		rayOrigin = eye.Add(right.Scale(ndcX * halfW)).Add(up.Scale(ndcY * halfH))
		rayDir = fwd
	} else {
		fovRad := cam.FOVDeg * math.Pi / 180.0
		if fovRad <= 0.05 {
			fovRad = 40.0 * math.Pi / 180.0
		}
		tanHalf := math.Tan(fovRad * 0.5)
		rayOrigin = eye
		rawDir := fwd.Add(right.Scale(ndcX * aspect * tanHalf)).Add(up.Scale(ndcY * tanHalf))
		rayDir = rawDir.Scale(1.0 / math.Max(rawDir.Norm(), 1e-9))
	}
	if math.Abs(rayDir.Z) < 1e-5 {
		return cam.Target, true
	}
	t := (planeZ - rayOrigin.Z) / rayDir.Z
	if t <= 0 {
		return cam.Target, false
	}
	return rayOrigin.Add(rayDir.Scale(t)), true
}

func (p *ViewportPanel) tryBeginWingNodeDrag(pos f32.Point, physW, physH int) bool {
	handles := p.selectedWingNodeHandles()
	bestIdx := -1
	bestDist := float32(18.0)
	for i, h := range handles {
		sp, ok := projectWorldToScreen(p.ctrl.Camera, h.pos3D, physW, physH)
		if !ok {
			continue
		}
		d := float32(math.Hypot(float64(sp.X-pos.X), float64(sp.Y-pos.Y)))
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return false
	}
	m := p.ctrl.Store.Snapshot()
	if m == nil || handles[bestIdx].wingIdx < 0 || handles[bestIdx].wingIdx >= len(m.Geometry.Wings) {
		return false
	}
	p.wingNodeDragIdx = bestIdx
	p.wingNodeWingIdx = handles[bestIdx].wingIdx
	p.wingNodeCur = handles[bestIdx]
	p.wingNodeOrigWing = cloneWingSpec(m.Geometry.Wings[p.wingNodeWingIdx])
	p.wingNodeStartPos = pos
	return true
}

func (p *ViewportPanel) computeWingFromNodeDrag(pos f32.Point, physW, physH int) model.WingSpec {
	next := cloneWingSpec(p.wingNodeOrigWing)
	sIdx := p.wingNodeCur.secIdx
	if sIdx < 0 || sIdx >= len(next.Sections) {
		return next
	}
	dxPx := float64(pos.X - p.wingNodeStartPos.X)
	dyPx := float64(pos.Y - p.wingNodeStartPos.Y)
	dX := ProjectGizmoAxisDelta(p.ctrl.Camera, p.wingNodeCur.pos3D, 0, dxPx, dyPx, physW, physH, false)
	dY := ProjectGizmoAxisDelta(p.ctrl.Camera, p.wingNodeCur.pos3D, 1, dxPx, dyPx, physW, physH, false)
	dZ := ProjectGizmoAxisDelta(p.ctrl.Camera, p.wingNodeCur.pos3D, 2, dxPx, dyPx, physW, physH, false)

	switch p.wingNodeCur.kind {
	case "te":
		next.Sections[sIdx].Chord = math.Max(0.25, next.Sections[sIdx].Chord+dX)
	case "le":
		if sIdx == 0 {
			next.OriginCAD.X += dX
			next.OriginCAD.Z += dZ
		} else {
			prev := next.Sections[sIdx-1]
			newSpan := math.Max(prev.SpanY+0.25, next.Sections[sIdx].SpanY+dY)
			next.Sections[sIdx].SpanY = newSpan
			spanDelta := math.Max(0.25, newSpan-prev.SpanY)
			baseX := math.Tan(prev.SweepRad) * math.Max(0.25, p.wingNodeOrigWing.Sections[sIdx].SpanY-prev.SpanY)
			next.Sections[sIdx-1].SweepRad = clampF64(math.Atan2(baseX+dX, spanDelta), -1.1, 1.35)
		}
	case "thick":
		baseT := next.Sections[sIdx].Airfoil.ThickMax
		if baseT <= 0 {
			baseT = 0.08
		}
		next.Sections[sIdx].Airfoil.ThickMax = clampF64(baseT+dZ*0.15, 0.03, 0.22)
	}
	return next
}

func (p *ViewportPanel) previewWingNodeDrag(pos f32.Point, physW, physH int) {
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || p.wingNodeWingIdx < 0 || p.wingNodeWingIdx >= len(cur.Geometry.Wings) {
		return
	}
	clone, err := cur.Clone()
	if err != nil {
		return
	}
	clone.Geometry.Wings[p.wingNodeWingIdx] = p.computeWingFromNodeDrag(pos, physW, physH)
	p.ctrl.SetPreviewModel(clone)
}

func (p *ViewportPanel) finishWingNodeDrag(pos f32.Point, physW, physH int, commit bool) {
	wIdx := p.wingNodeWingIdx
	orig := cloneWingSpec(p.wingNodeOrigWing)
	var updated model.WingSpec
	if commit {
		updated = p.computeWingFromNodeDrag(pos, physW, physH)
	}
	p.ctrl.ClearPreview()
	p.wingNodeDragIdx = -1
	if !commit {
		return
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-node-%d-%s", wIdx, p.wingNodeCur.label),
		Desc:  fmt.Sprintf("Edit %s %s", orig.Name, p.wingNodeCur.label),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(updated)
				app.RecomputeReferenceGeom(am)
			}
			return nil
		},
		UndoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(orig)
				app.RecomputeReferenceGeom(am)
			}
			return nil
		},
	}
	_ = p.ctrl.CommitEditInteractive(cmd)
}
