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

func (p *ViewportPanel) isMultiGizmoDrag() bool {
	return len(p.gizmoMultiComps)+len(p.gizmoMultiHWIDs) > 1
}

func (p *ViewportPanel) previewMultiGizmoMove(delta math3d.Vec3) {
	if p.ctrl.TranslatePreviewMultiInPlace(p.gizmoMultiComps, p.gizmoMultiHWIDs, delta) {
		return
	}
	if len(p.gizmoOrigFuses) > 0 || len(p.gizmoOrigWings) > 0 {
		if cur := p.ctrl.Store.Snapshot(); cur != nil {
			if clone, err := cur.Clone(); err == nil {
				for fIdx, orig := range p.gizmoOrigFuses {
					if fIdx < len(clone.Geometry.Fuselages) {
						if next, ok := applyFuselageGizmoTranslateVec(orig, delta); ok {
							clone.Geometry.Fuselages[fIdx] = next
						} else {
							clone.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
						}
					}
				}
				for wIdx, orig := range p.gizmoOrigWings {
					if wIdx < len(clone.Geometry.Wings) {
						if next, ok := applyWingGizmoTranslateVec(orig, delta); ok {
							clone.Geometry.Wings[wIdx] = next
						} else {
							clone.Geometry.Wings[wIdx] = cloneWingSpec(orig)
						}
					}
				}
				p.ctrl.SetPreviewModel(clone)
			}
		}
	}
	if len(p.gizmoOrigHWs) > 0 && p.ctrl.LiveHardware != nil {
		hwClone := p.ctrl.LiveHardware.Clone()
		for id, orig := range p.gizmoOrigHWs {
			if it := hwClone.Find(id); it != nil {
				if next, ok := applyHardwareGizmoTranslateVec(orig, delta); ok {
					*it = next
				} else {
					*it = orig
				}
			}
		}
		p.ctrl.SetPreviewHardware(hwClone)
	}
}

func (p *ViewportPanel) previewMultiGizmoAxis(axis int, mode string, qVal float64) {
	if mode == "move" && axis >= 0 && axis <= 2 {
		delta := gizmoAxisDir(axis, p.gizmoDragBasis).Scale(qVal)
		p.gizmoPreviewDelta = delta
		p.previewMultiGizmoMove(delta)
		return
	}
	centroid := p.gizmoDragOrigin
	axisDir := gizmoAxisDir(axis, p.gizmoDragBasis)
	scaleFactor := math.Max(app.MinScaleFactor, 1.0+qVal*0.25)

	if len(p.gizmoOrigFuses) > 0 || len(p.gizmoOrigWings) > 0 {
		if cur := p.ctrl.Store.Snapshot(); cur != nil {
			if clone, err := cur.Clone(); err == nil {
				for fIdx, orig := range p.gizmoOrigFuses {
					if fIdx >= len(clone.Geometry.Fuselages) {
						continue
					}
					var next model.FuselageSpec
					var ok bool
					if mode == "rotate" {
						next, ok = applyFuselageGizmoRotateAxis(orig, axisDir, qVal, &centroid)
					} else {
						next, ok = applyFuselageGroupScale(orig, centroid, axis, scaleFactor)
					}
					if ok {
						clone.Geometry.Fuselages[fIdx] = next
					} else {
						clone.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
					}
				}
				for wIdx, orig := range p.gizmoOrigWings {
					if wIdx >= len(clone.Geometry.Wings) {
						continue
					}
					var next model.WingSpec
					var ok bool
					if mode == "rotate" {
						next, ok = applyWingGizmoRotateAxis(orig, axisDir, qVal, &centroid)
					} else {
						next, ok = applyWingGroupScale(orig, centroid, axis, scaleFactor)
					}
					if ok {
						clone.Geometry.Wings[wIdx] = next
					} else {
						clone.Geometry.Wings[wIdx] = cloneWingSpec(orig)
					}
				}
				p.ctrl.SetPreviewModel(clone)
			}
		}
	}
	if len(p.gizmoOrigHWs) > 0 && p.ctrl.LiveHardware != nil {
		hwClone := p.ctrl.LiveHardware.Clone()
		for id, orig := range p.gizmoOrigHWs {
			if it := hwClone.Find(id); it != nil {
				var next hardware.HardwareItem
				var ok bool
				if mode == "rotate" {
					next, ok = applyHardwareGizmoRotateAxis(orig, axisDir, qVal, &centroid)
				} else {
					next, ok = applyHardwareGroupScale(orig, centroid, axis, scaleFactor)
				}
				if ok {
					*it = next
				} else {
					*it = orig
				}
			}
		}
		p.ctrl.SetPreviewHardware(hwClone)
	}
}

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
		if p.isMultiGizmoDrag() {
			p.previewMultiGizmoMove(qVec)
			return
		}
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

	qVal := QuantizeGizmoDelta(p.gizmoAccumM, p.gizmoMode, p.ctrl.SnapMode, p.ctrl.EffectiveAngleSnapDeg())
	if p.gizmoHasLastQVal && qVal == p.gizmoLastQVal {
		return
	}
	p.gizmoHasLastQVal = true
	p.gizmoLastQVal = qVal

	if p.isMultiGizmoDrag() {
		p.previewMultiGizmoAxis(p.gizmoAxis, p.gizmoMode, qVal)
		return
	}

	// Sub-millisecond 120+ FPS fast path for GizmoMove drags: translates only the
	// dragged component's vertices in-place without NURBS/BVH/DFM re-tessellation.
	// Uses gizmoAxisDir(axis, gizmoDragBasis) so Local-Frame moves follow the rotated arrow!
	if p.gizmoMode == "move" && p.gizmoAxis >= 0 && p.gizmoAxis <= 2 {
		delta := gizmoAxisDir(p.gizmoAxis, p.gizmoDragBasis).Scale(qVal)
		p.gizmoPreviewDelta = delta
		if p.ctrl.TranslatePreviewComponentInPlace(p.gizmoComp, p.gizmoHWID, delta) {
			return
		}
	}

	axisDir := gizmoAxisDir(p.gizmoAxis, p.gizmoDragBasis)
	if p.gizmoHasOrigHW && p.gizmoHWID != "" && p.ctrl.LiveHardware != nil {
		hwClone := p.ctrl.LiveHardware.Clone()
		if it := hwClone.Find(p.gizmoHWID); it != nil {
			var next hardware.HardwareItem
			var ok bool
			switch p.gizmoMode {
			case "rotate":
				next, ok = applyHardwareGizmoRotateAxis(p.gizmoOrigHW, axisDir, qVal, nil)
			case "move":
				next, ok = applyHardwareGizmoTranslateVec(p.gizmoOrigHW, axisDir.Scale(qVal))
			default:
				next, ok = applyHardwareGizmoTransform(p.gizmoOrigHW, p.gizmoMode, p.gizmoAxis, qVal)
			}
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
		var next model.FuselageSpec
		var ok bool
		switch p.gizmoMode {
		case "rotate":
			next, ok = applyFuselageGizmoRotateAxis(p.gizmoOrigFus, axisDir, qVal, nil)
		case "move":
			next, ok = applyFuselageGizmoTranslateVec(p.gizmoOrigFus, axisDir.Scale(qVal))
		default:
			next, ok = applyFuselageGizmoTransformOpts(p.gizmoOrigFus, fIdx, p.gizmoMode, p.gizmoAxis, qVal, p.gizmoAltSymmetric)
		}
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
			var next model.WingSpec
			var ok bool
			switch p.gizmoMode {
			case "rotate":
				next, ok = applyWingGizmoRotateAxis(p.gizmoOrigWing, axisDir, qVal, nil)
			case "move":
				next, ok = applyWingGizmoTranslateVec(p.gizmoOrigWing, axisDir.Scale(qVal))
			default:
				next, ok = applyWingGizmoTransform(p.gizmoOrigWing, p.gizmoMode, p.gizmoAxis, qVal)
			}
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
	qVal := QuantizeGizmoDelta(p.gizmoAccumM, mode, p.ctrl.SnapMode, p.ctrl.EffectiveAngleSnapDeg())
	qVec := math3d.Vec3{
		X: QuantizeGizmoDelta(p.gizmoAccumVec.X, "move", p.ctrl.SnapMode),
		Y: QuantizeGizmoDelta(p.gizmoAccumVec.Y, "move", p.ctrl.SnapMode),
		Z: QuantizeGizmoDelta(p.gizmoAccumVec.Z, "move", p.ctrl.SnapMode),
	}
	origFus, hasFus := p.gizmoOrigFus, p.gizmoHasOrigFus
	origWing, hasWing := p.gizmoOrigWing, p.gizmoHasOrigWng
	origHW, hasHW := p.gizmoOrigHW, p.gizmoHasOrigHW
	dragBasis := p.gizmoDragBasis
	dragOrigin := p.gizmoDragOrigin
	multiComps := p.gizmoMultiComps
	multiHWs := p.gizmoMultiHWIDs
	origFuses := p.gizmoOrigFuses
	origWings := p.gizmoOrigWings
	origHWs := p.gizmoOrigHWs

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
	p.gizmoMultiComps = nil
	p.gizmoMultiHWIDs = nil
	p.gizmoOrigFuses = nil
	p.gizmoOrigWings = nil
	p.gizmoOrigHWs = nil
	p.ctrl.SetActiveGizmoAxis(-1)

	if commit && len(multiComps)+len(multiHWs) > 1 {
		p.commitMultiGizmoDrag(axis, mode, qVal, qVec, dragOrigin, dragBasis, origFuses, origWings, origHWs)
		return
	}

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
		axisDir := gizmoAxisDir(axis, dragBasis)
		if hasHW && hwID != "" {
			var next hardware.HardwareItem
			var ok bool
			switch mode {
			case "rotate":
				next, ok = applyHardwareGizmoRotateAxis(origHW, axisDir, qVal, nil)
			case "move":
				next, ok = applyHardwareGizmoTranslateVec(origHW, axisDir.Scale(qVal))
			default:
				next, ok = applyHardwareGizmoTransform(origHW, mode, axis, qVal)
			}
			if ok {
				p.ctrl.UpdateHardwareItem(hwID, func(it *hardware.HardwareItem) {
					*it = next
				})
				return
			}
		} else if hasFus && comp > 0 {
			fIdx := int(comp) - 1
			var next model.FuselageSpec
			var ok bool
			switch mode {
			case "rotate":
				next, ok = applyFuselageGizmoRotateAxis(origFus, axisDir, qVal, nil)
			case "move":
				next, ok = applyFuselageGizmoTranslateVec(origFus, axisDir.Scale(qVal))
			default:
				next, ok = applyFuselageGizmoTransformOpts(origFus, fIdx, mode, axis, qVal, altSym)
			}
			if ok {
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
				var next model.WingSpec
				var ok bool
				switch mode {
				case "rotate":
					next, ok = applyWingGizmoRotateAxis(origWing, axisDir, qVal, nil)
				case "move":
					next, ok = applyWingGizmoTranslateVec(origWing, axisDir.Scale(qVal))
				default:
					next, ok = applyWingGizmoTransform(origWing, mode, axis, qVal)
				}
				if ok {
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

func (p *ViewportPanel) commitMultiGizmoDrag(
	axis int,
	mode string,
	qVal float64,
	qVec math3d.Vec3,
	centroid math3d.Vec3,
	basis [3]math3d.Vec3,
	origFuses map[int]model.FuselageSpec,
	origWings map[int]model.WingSpec,
	origHWs map[string]hardware.HardwareItem,
) {
	isPlanar := axis >= gizmoHitPlaneXY && axis <= gizmoHitPlaneYZ
	axisDir := gizmoAxisDir(axis, basis)
	scaleFactor := math.Max(app.MinScaleFactor, 1.0+qVal*0.25)

	nextFuses := make(map[int]model.FuselageSpec, len(origFuses))
	for fIdx, orig := range origFuses {
		var next model.FuselageSpec
		var ok bool
		switch {
		case isPlanar:
			next, ok = applyFuselageGizmoTranslateVec(orig, qVec)
		case mode == "move":
			next, ok = applyFuselageGizmoTranslateVec(orig, axisDir.Scale(qVal))
		case mode == "rotate":
			next, ok = applyFuselageGizmoRotateAxis(orig, axisDir, qVal, &centroid)
		default:
			next, ok = applyFuselageGroupScale(orig, centroid, axis, scaleFactor)
		}
		if ok {
			nextFuses[fIdx] = next
		}
	}

	nextWings := make(map[int]model.WingSpec, len(origWings))
	for wIdx, orig := range origWings {
		var next model.WingSpec
		var ok bool
		switch {
		case isPlanar:
			next, ok = applyWingGizmoTranslateVec(orig, qVec)
		case mode == "move":
			next, ok = applyWingGizmoTranslateVec(orig, axisDir.Scale(qVal))
		case mode == "rotate":
			next, ok = applyWingGizmoRotateAxis(orig, axisDir, qVal, &centroid)
		default:
			next, ok = applyWingGroupScale(orig, centroid, axis, scaleFactor)
		}
		if ok {
			nextWings[wIdx] = next
		}
	}

	nextHWs := make(map[string]hardware.HardwareItem, len(origHWs))
	for id, orig := range origHWs {
		var next hardware.HardwareItem
		var ok bool
		switch {
		case isPlanar:
			next, ok = applyHardwareGizmoTranslateVec(orig, qVec)
		case mode == "move":
			next, ok = applyHardwareGizmoTranslateVec(orig, axisDir.Scale(qVal))
		case mode == "rotate":
			next, ok = applyHardwareGizmoRotateAxis(orig, axisDir, qVal, &centroid)
		default:
			next, ok = applyHardwareGroupScale(orig, centroid, axis, scaleFactor)
		}
		if ok {
			nextHWs[id] = next
		}
	}

	if len(nextFuses) == 0 && len(nextWings) == 0 && len(nextHWs) == 0 {
		p.ctrl.RebuildScene()
		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
		return
	}

	totalChanged := len(nextFuses) + len(nextWings) + len(nextHWs)
	desc := fmt.Sprintf("%s %d parts", strings.ToUpper(mode[:1])+mode[1:], totalChanged)

	var cmd model.Command
	if len(nextFuses) > 0 || len(nextWings) > 0 {
		cmd = &model.FuncCommand{
			CmdID: fmt.Sprintf("gizmo-multi-%s-%d", mode, totalChanged),
			Desc:  desc,
			Paths: []string{"geometry.fuselages", "geometry.wings", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				for fIdx, nf := range nextFuses {
					if fIdx < len(m.Geometry.Fuselages) {
						m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(nf)
					}
				}
				for wIdx, nw := range nextWings {
					if wIdx < len(m.Geometry.Wings) {
						m.Geometry.Wings[wIdx] = cloneWingSpec(nw)
					}
				}
				app.RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				for fIdx := range nextFuses {
					if orig, ok := origFuses[fIdx]; ok && fIdx < len(m.Geometry.Fuselages) {
						m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
					}
				}
				for wIdx := range nextWings {
					if orig, ok := origWings[wIdx]; ok && wIdx < len(m.Geometry.Wings) {
						m.Geometry.Wings[wIdx] = cloneWingSpec(orig)
					}
				}
				app.RecomputeReferenceGeom(m)
				return nil
			},
		}
	}

	var hwMut func(*hardware.HardwareLayout) bool
	if len(nextHWs) > 0 {
		hwMut = func(layout *hardware.HardwareLayout) bool {
			changed := false
			for id, nh := range nextHWs {
				if it := layout.Find(id); it != nil {
					*it = nh
					changed = true
				}
			}
			return changed
		}
	}

	_ = p.ctrl.CommitCombinedEditInteractive(cmd, desc, hwMut)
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
	right, up, fwd := cam.Basis()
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
