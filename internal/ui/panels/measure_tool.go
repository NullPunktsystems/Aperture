package panels

import (
	"fmt"
	"image"
	"math"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

// MeasureReadout holds the computed 3D caliper deltas and Euclidean distance
// between two airframe parts or world points (all internal values in SI meters).
type MeasureReadout struct {
	Valid  bool
	LabelA string
	LabelB string
	PointA math3d.Vec3
	PointB math3d.Vec3
	DX     float64
	DY     float64
	DZ     float64
	DistM  float64
}

func vec3IsFinite(v math3d.Vec3) bool {
	return !math.IsNaN(v.X) && !math.IsInf(v.X, 0) &&
		!math.IsNaN(v.Y) && !math.IsInf(v.Y, 0) &&
		!math.IsNaN(v.Z) && !math.IsInf(v.Z, 0)
}

// ComputeMeasureDelta computes ΔX, ΔY, ΔZ, and Euclidean |Δ| between two 3D
// points in meters, rejecting non-finite (NaN/Inf) coordinates.
func ComputeMeasureDelta(a, b math3d.Vec3, labelA, labelB string) MeasureReadout {
	if !vec3IsFinite(a) || !vec3IsFinite(b) {
		return MeasureReadout{}
	}
	dx := b.X - a.X
	dy := b.Y - a.Y
	dz := b.Z - a.Z
	dist := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if math.IsNaN(dist) || math.IsInf(dist, 0) {
		return MeasureReadout{}
	}
	return MeasureReadout{
		Valid:  true,
		LabelA: strings.TrimSpace(labelA),
		LabelB: strings.TrimSpace(labelB),
		PointA: a,
		PointB: b,
		DX:     dx,
		DY:     dy,
		DZ:     dz,
		DistM:  dist,
	}
}

// FormatMeasureLength formats a non-negative length in meters using the active
// unit system (mm for sub-meter SI, m for SI >= 1m, ft for Aviation/Imperial).
func FormatMeasureLength(meters float64, sys units.UnitSystem) string {
	if math.IsNaN(meters) || math.IsInf(meters, 0) {
		return "—"
	}
	switch sys {
	case units.SystemAviation, units.SystemImperial:
		return fmt.Sprintf("%.3f ft", units.MetersToFeet(meters))
	default:
		if math.Abs(meters) < 1.0 && meters != 0 {
			return fmt.Sprintf("%.1f mm", units.MetersToMillimeters(meters))
		}
		return fmt.Sprintf("%.3f m", meters)
	}
}

// FormatMeasureDelta formats a signed axis delta in meters using the active unit system.
func FormatMeasureDelta(meters float64, sys units.UnitSystem) string {
	if math.IsNaN(meters) || math.IsInf(meters, 0) {
		return "—"
	}
	switch sys {
	case units.SystemAviation, units.SystemImperial:
		return fmt.Sprintf("%+.3f ft", units.MetersToFeet(meters))
	default:
		if math.Abs(meters) < 1.0 && meters != 0 {
			return fmt.Sprintf("%+.1f mm", units.MetersToMillimeters(meters))
		}
		return fmt.Sprintf("%+.3f m", meters)
	}
}

// FormatMeasureSummary formats a crisp single-line Industrial CAD caliper readout.
func FormatMeasureSummary(r MeasureReadout, sys units.UnitSystem) string {
	if !r.Valid {
		return "CALIPER: —"
	}
	prefix := "CALIPER"
	if r.LabelA != "" && r.LabelB != "" {
		prefix = fmt.Sprintf("CALIPER %s -> %s", r.LabelA, r.LabelB)
	}
	return fmt.Sprintf(
		"%s | |Δ| %s · ΔX %s · ΔY %s · ΔZ %s",
		prefix,
		FormatMeasureLength(r.DistM, sys),
		FormatMeasureDelta(r.DX, sys),
		FormatMeasureDelta(r.DY, sys),
		FormatMeasureDelta(r.DZ, sys),
	)
}

// MeasurePickPart resolves a picked airframe component or hardware item's 3D
// pivot and records it as the next caliper endpoint. Missing or non-finite parts
// are safely ignored without mutating existing measurement state.
func MeasurePickPart(ctrl *app.Controller, compID uint32, hwID string, sys units.UnitSystem) (MeasureReadout, bool) {
	if ctrl == nil || (compID == 0 && strings.TrimSpace(hwID) == "") {
		return MeasureReadout{}, false
	}
	info := ctrl.InspectPartByID(compID, hwID)
	if !info.Valid || !vec3IsFinite(info.Pivot) {
		return MeasureReadout{}, false
	}
	return MeasurePickPoint(ctrl, info.Pivot, info.Name, sys)
}

// MeasurePickPoint records a 3D world point as Point A or Point B on ctrl's
// caliper state, logging the formatted measurement to the console once complete.
func MeasurePickPoint(ctrl *app.Controller, pt math3d.Vec3, label string, sys units.UnitSystem) (MeasureReadout, bool) {
	if ctrl == nil || !vec3IsFinite(pt) {
		return MeasureReadout{}, false
	}
	vp := &ctrl.Viewport
	vp.RulerActive = true
	lbl := strings.TrimSpace(label)
	if !vp.RulerHasP0 || vp.RulerHasP1 {
		vp.RulerP0 = pt
		vp.RulerLabelA = lbl
		vp.RulerHasP0 = true
		vp.RulerHasP1 = false
		vp.RulerLabelB = ""
		if lbl != "" {
			ctrl.LogConsole("CALIPER", "Point A: %s (%.3f, %.3f, %.3f m)", lbl, pt.X, pt.Y, pt.Z)
		} else {
			ctrl.LogConsole("CALIPER", "Point A: (%.3f, %.3f, %.3f m)", pt.X, pt.Y, pt.Z)
		}
		ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
		return MeasureReadout{}, true
	}

	vp.RulerP1 = pt
	vp.RulerLabelB = lbl
	vp.RulerHasP1 = true
	readout := ComputeMeasureDelta(vp.RulerP0, vp.RulerP1, vp.RulerLabelA, vp.RulerLabelB)
	if readout.Valid {
		ctrl.LogConsole("CALIPER", "%s", FormatMeasureSummary(readout, sys))
	}
	ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
	return readout, true
}

// ClearMeasure resets the caliper endpoints on ctrl.
func ClearMeasure(ctrl *app.Controller) {
	if ctrl == nil {
		return
	}
	ctrl.ClearMeasureTool()
}

func (p *ViewportPanel) layoutMeasureOverlayStrip(gtx layout.Context, th *theme.Theme, physW, physH int) {
	if p == nil || p.ctrl == nil || th == nil {
		return
	}
	vp := &p.ctrl.Viewport
	if !vp.RulerActive && p.ctrl.ActiveTool != "measure" {
		return
	}

	var readoutText string
	switch {
	case vp.RulerHasP0 && vp.RulerHasP1:
		r := ComputeMeasureDelta(vp.RulerP0, vp.RulerP1, vp.RulerLabelA, vp.RulerLabelB)
		readoutText = FormatMeasureSummary(r, th.Units)
	case vp.RulerHasP0:
		if vp.RulerLabelA != "" {
			readoutText = fmt.Sprintf("CALIPER A: %s -> Select 2nd part or point", vp.RulerLabelA)
		} else {
			readoutText = fmt.Sprintf("CALIPER A: (%.2f, %.2f, %.2f m) -> Select 2nd part or point", vp.RulerP0.X, vp.RulerP0.Y, vp.RulerP0.Z)
		}
	default:
		readoutText = "CALIPER: Select 2 parts or 3D points (M / Esc to exit)"
	}

	macro := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max = image.Pt(max(220, physW-32), gtx.Dp(unit.Dp(36)))
	dims := layoutIndustrialHUDPlate(mgtx, th, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, readoutText)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Typeface = font.Typeface("monospace")
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return neutralToggleButton(gtx, th, &p.measureClear, "Clear", false, func() {
							ClearMeasure(p.ctrl)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return neutralToggleButton(gtx, th, &p.measureClose, "Done", false, func() {
						if p.ctrl.Viewport.RulerActive || p.ctrl.ActiveTool == "measure" {
							p.ctrl.ToggleMeasureTool()
						}
					})
				}),
			)
		})
	})
	call := macro.Stop()

	topY := gtx.Dp(unit.Dp(12))
	if p.ctrl.ShowLoopEditor {
		topY = gtx.Dp(unit.Dp(50))
	}
	if p.ctrl.IsFocusActive() {
		topY += gtx.Dp(unit.Dp(42))
	}
	x := max(8, (physW-dims.Size.X)/2)
	y := min(topY, max(8, physH-dims.Size.Y-8))
	off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
}
