package panels

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	coremeasure "github.com/NullPunktsystems/Gongjang-core/pkg/cad/measure"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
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

func toCoreUnitSystem(sys units.UnitSystem) coremeasure.UnitSystem {
	switch sys {
	case units.SystemAviation:
		return coremeasure.UnitAviation
	case units.SystemImperial:
		return coremeasure.UnitImperial
	default:
		return coremeasure.UnitSI
	}
}

func vec3IsFinite(v math3d.Vec3) bool {
	_, err := coremeasure.ComputeDelta([3]float64{v.X, v.Y, v.Z}, [3]float64{})
	return err == nil
}

// ComputeMeasureDelta delegates 3D delta and Euclidean distance calculation to
// Gongjang-core/pkg/cad/measure, rejecting non-finite (NaN/Inf) coordinates.
func ComputeMeasureDelta(a, b math3d.Vec3, labelA, labelB string) MeasureReadout {
	d, err := coremeasure.ComputeDelta([3]float64{a.X, a.Y, a.Z}, [3]float64{b.X, b.Y, b.Z})
	if err != nil || math.IsNaN(d.Euclidean) || math.IsInf(d.Euclidean, 0) {
		return MeasureReadout{}
	}
	return MeasureReadout{
		Valid:  true,
		LabelA: strings.TrimSpace(labelA),
		LabelB: strings.TrimSpace(labelB),
		PointA: a,
		PointB: b,
		DX:     d.DX,
		DY:     d.DY,
		DZ:     d.DZ,
		DistM:  d.Euclidean,
	}
}

// FormatMeasureLength delegates length formatting to Gongjang-core/pkg/cad/measure.
func FormatMeasureLength(meters float64, sys units.UnitSystem) string {
	return coremeasure.FormatLength(meters, toCoreUnitSystem(sys))
}

// FormatMeasureDelta formats a signed axis delta via Gongjang-core/pkg/cad/measure.
func FormatMeasureDelta(meters float64, sys units.UnitSystem) string {
	s := coremeasure.FormatLength(math.Abs(meters), toCoreUnitSystem(sys))
	if s == "—" {
		return s
	}
	if meters < 0 {
		return "-" + s
	}
	return "+" + s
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
