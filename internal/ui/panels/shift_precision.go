package panels

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

// Shared Contract #1: Unified Shift Fine-Precision Mode constants & helpers.
const (
	FineDragScale     = 0.2
	FinePrecisionStep = 0.001 // 1 mm in meters
)

func isShiftFineDrag(mods key.Modifiers) bool {
	return mods.Contain(key.ModShift)
}

func applyFineDelta(delta float64, fine bool) float64 {
	if fine {
		return delta * FineDragScale
	}
	return delta
}

// applySnapOrFine bypasses grid/angle snap when fine is true (quantizing to
// FinePrecisionStep = 1 mm), and applies normal step snapping when !fine && snapEnabled.
func applySnapOrFine(val, step float64, snapEnabled, fine bool) float64 {
	if fine {
		return math.Round(val/FinePrecisionStep) * FinePrecisionStep
	}
	if snapEnabled && step > 0 {
		return math.Round(val/step) * step
	}
	return val
}

func fineModeTag(fine bool) string {
	if fine {
		return "FINE"
	}
	return ""
}

func (p *ViewportPanel) isGizmoFineActive() bool {
	if p == nil {
		return false
	}
	return p.gizmoFineDrag || p.gizmoFreeRotate || p.gizmoShiftKeyHeld
}

func (p *ViewportPanel) setGizmoFineDrag(mods key.Modifiers) bool {
	if p == nil {
		return false
	}
	fine := p.gizmoShiftKeyHeld || isShiftFineDrag(mods)
	p.gizmoFineDrag = fine
	if p.gizmoMode == "rotate" {
		p.gizmoFreeRotate = fine
	}
	return fine
}

func (p *ViewportPanel) isAnyHandleDragActive() bool {
	if p == nil {
		return false
	}
	return p.gizmoAxis >= 0 || p.wingNodeDragIdx >= 0 || p.fusNodeDragKind != ""
}

func (p *ViewportPanel) previewWingNodeDragWithMods(pos f32.Point, physW, physH int, mods key.Modifiers) {
	if p == nil {
		return
	}
	p.wingNodeFineDrag = p.gizmoShiftKeyHeld || isShiftFineDrag(mods)
	p.previewWingNodeDrag(pos, physW, physH)
}

func (p *ViewportPanel) finishWingNodeDragWithMods(pos f32.Point, physW, physH int, commit bool, mods key.Modifiers) {
	if p == nil {
		return
	}
	p.wingNodeFineDrag = p.gizmoShiftKeyHeld || isShiftFineDrag(mods)
	p.finishWingNodeDrag(pos, physW, physH, commit)
}

func (p *ViewportPanel) gizmoReadoutLabel(origin math3d.Vec3) string {
	if p != nil && p.gizmoAxis >= 0 {
		fine := p.isGizmoFineActive()
		if p.gizmoMode == "rotate" {
			qVal := QuantizeGizmoDelta(p.gizmoAccumM, "rotate", p.effectiveGizmoSnap("rotate"), p.ctrl.EffectiveAngleSnapDeg())
			axisName := gizmoAxisLabel(p.gizmoAxis)
			if fine {
				return fmt.Sprintf("ROT %s %+.1f° FREE · %s", axisName, qVal, fineModeTag(true))
			}
			return fmt.Sprintf("ROT %s %+.1f°", axisName, qVal)
		}
		if p.gizmoAxis >= gizmoHitPlaneXY && p.gizmoAxis <= gizmoHitPlaneYZ {
			plane := viewport.GizmoPlaneName(p.gizmoAxis)
			snap := p.effectiveGizmoSnap("move")
			qVec := math3d.Vec3{
				X: applySnapOrFine(p.gizmoAccumVec.X, 0.05, snap, fine),
				Y: applySnapOrFine(p.gizmoAccumVec.Y, 0.05, snap, fine),
				Z: applySnapOrFine(p.gizmoAccumVec.Z, 0.05, snap, fine),
			}
			if fine {
				return fmt.Sprintf("MOVE %s (%+.3f, %+.3f, %+.3f) m %s", plane, qVec.X, qVec.Y, qVec.Z, fineModeTag(true))
			}
			return fmt.Sprintf("MOVE %s (%+.2f, %+.2f, %+.2f) m", plane, qVec.X, qVec.Y, qVec.Z)
		}
		qVal := applySnapOrFine(p.gizmoAccumM, 0.05, p.effectiveGizmoSnap(p.gizmoMode), fine)
		axisName := gizmoAxisLabel(p.gizmoAxis)
		prefix := "MOVE"
		if p.gizmoMode == "scale" {
			prefix = "SCALE"
		}
		if fine {
			return fmt.Sprintf("%s %s %+.3f m %s", prefix, axisName, qVal, fineModeTag(true))
		}
		return fmt.Sprintf("%s %s %+.2f m", prefix, axisName, qVal)
	}
	return fmt.Sprintf("PIVOT %.2f, %.2f, %.2f m", origin.X, origin.Y, origin.Z)
}

func (p *ViewportPanel) gizmoSnapLabel() string {
	if p != nil && p.gizmoAxis >= 0 && p.isGizmoFineActive() {
		if p.gizmoMode == "rotate" {
			return "FREE"
		}
		return fineModeTag(true)
	}
	if p == nil || p.ctrl == nil {
		return "SNAP 5°"
	}
	return fmt.Sprintf("SNAP %.0f°", p.ctrl.EffectiveAngleSnapDeg())
}
