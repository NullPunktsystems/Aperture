package panels

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	corevp "github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

type MeasureReadout = corevp.MeasureReadout

var (
	ComputeMeasureDelta     = corevp.ComputeMeasureDelta
	FormatMeasureLength     = corevp.FormatMeasureLength
	FormatMeasureDelta      = corevp.FormatMeasureDelta
	FormatMeasureSummary    = corevp.FormatMeasureSummary
	SnapMeasurePointToScene = corevp.SnapMeasurePointToScene
)

func vec3IsFinite(v math3d.Vec3) bool {
	return !math.IsNaN(v.X) && !math.IsInf(v.X, 0) &&
		!math.IsNaN(v.Y) && !math.IsInf(v.Y, 0) &&
		!math.IsNaN(v.Z) && !math.IsInf(v.Z, 0)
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
