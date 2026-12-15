package panels

import (
	"math"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

// fuselageScenePivot returns the exact world-space rotation pivot used by
// scene.go when rotating a FuselageSpec by RotationDeg.
func fuselageScenePivot(f model.FuselageSpec) math3d.Vec3 {
	pivot := f.OriginCAD
	if len(f.Sections) >= 2 {
		cx := 0.5 * (f.Sections[0].StationX + f.Sections[len(f.Sections)-1].StationX)
		cz := 0.5 * (f.Sections[0].CenterZ + f.Sections[len(f.Sections)-1].CenterZ)
		pivot = math3d.Vec3{X: f.OriginCAD.X + cx, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + cz}
	}
	return pivot
}

// compensateRotatedFuselagePivot shifts out.OriginCAD so that when a rotated
// fuselage is scaled one-sidedly, its anchored face remains fixed in world space.
func compensateRotatedFuselagePivot(orig model.FuselageSpec, out *model.FuselageSpec) {
	if out == nil || (orig.RotationDeg.X == 0 && orig.RotationDeg.Y == 0 && orig.RotationDeg.Z == 0) {
		return
	}
	pOrig := fuselageScenePivot(orig)
	pNew := fuselageScenePivot(*out)
	dP := pNew.Sub(pOrig)
	if dP.Norm() < 1e-12 {
		return
	}
	rotDP := model.RotatePointEulerDeg(dP, orig.RotationDeg)
	shift := rotDP.Sub(dP)
	out.OriginCAD = out.OriginCAD.Add(shift)
}

func applyFuselageGizmoRotateAxis(orig model.FuselageSpec, axisDir math3d.Vec3, deltaDeg float64, groupPivot *math3d.Vec3) (model.FuselageSpec, bool) {
	if math.Abs(deltaDeg) < 1e-9 || axisDir.Norm() < 1e-12 {
		return orig, false
	}
	out := cloneFuselageSpec(orig)
	out.RotationDeg = viewport.ComposeRotationEulerDeg(orig.RotationDeg, axisDir, deltaDeg)
	if groupPivot != nil {
		origPivot := fuselageScenePivot(orig)
		newPivot := viewport.RotatePointAroundAxisDeg(origPivot, *groupPivot, axisDir, deltaDeg)
		out.OriginCAD = out.OriginCAD.Add(newPivot.Sub(origPivot))
	}
	return out, true
}

func applyWingGizmoRotateAxis(orig model.WingSpec, axisDir math3d.Vec3, deltaDeg float64, groupPivot *math3d.Vec3) (model.WingSpec, bool) {
	if math.Abs(deltaDeg) < 1e-9 || axisDir.Norm() < 1e-12 {
		return orig, false
	}
	out := cloneWingSpec(orig)
	out.RotationDeg = viewport.ComposeRotationEulerDeg(orig.RotationDeg, axisDir, deltaDeg)
	if groupPivot != nil {
		out.OriginCAD = viewport.RotatePointAroundAxisDeg(orig.OriginCAD, *groupPivot, axisDir, deltaDeg)
	}
	return out, true
}

func applyHardwareGizmoRotateAxis(orig hardware.HardwareItem, axisDir math3d.Vec3, deltaDeg float64, groupPivot *math3d.Vec3) (hardware.HardwareItem, bool) {
	if math.Abs(deltaDeg) < 1e-9 || axisDir.Norm() < 1e-12 {
		return orig, false
	}
	out := orig
	out.RotationDeg = viewport.ComposeRotationEulerDeg(orig.RotationDeg, axisDir, deltaDeg)
	if groupPivot != nil {
		out.PositionCAD = viewport.RotatePointAroundAxisDeg(orig.PositionCAD, *groupPivot, axisDir, deltaDeg)
	}
	return out, true
}

func applyFuselageGroupScale(orig model.FuselageSpec, centroid math3d.Vec3, axis int, factor float64) (model.FuselageSpec, bool) {
	if math.IsNaN(factor) || math.IsInf(factor, 0) {
		return orig, false
	}
	factor = math.Max(app.MinScaleFactor, factor)
	if math.Abs(factor-1.0) < 1e-9 || len(orig.Sections) == 0 {
		return orig, false
	}
	out := cloneFuselageSpec(orig)
	origPivot := fuselageScenePivot(orig)
	newPivot := viewport.ScaleVecAroundCentroidAxis(origPivot, centroid, axis, factor)
	switch axis % 3 {
	case 0:
		minX, maxX := fuselageBoundsX(orig)
		cx := 0.5 * (minX + maxX)
		for i := range out.Sections {
			out.Sections[i].StationX = cx + (orig.Sections[i].StationX-cx)*factor
		}
		app.EnsureMonotonicFuselageStations(&out, 0)
	case 1:
		for i := range out.Sections {
			newW := math.Max(0.08, orig.Sections[i].Width*factor)
			secFactor := factor
			if orig.Sections[i].Width > 1e-4 {
				secFactor = math.Max(app.MinScaleFactor, newW/orig.Sections[i].Width)
			}
			out.Sections[i].Width = newW
			for k := range out.Sections[i].ContourYZ {
				out.Sections[i].ContourYZ[k][0] = orig.Sections[i].ContourYZ[k][0] * secFactor
			}
		}
	case 2:
		for i := range out.Sections {
			newH := math.Max(0.08, orig.Sections[i].Height*factor)
			secFactor := factor
			if orig.Sections[i].Height > 1e-4 {
				secFactor = math.Max(app.MinScaleFactor, newH/orig.Sections[i].Height)
			}
			out.Sections[i].Height = newH
			for k := range out.Sections[i].ContourYZ {
				out.Sections[i].ContourYZ[k][1] = orig.Sections[i].ContourYZ[k][1] * secFactor
			}
		}
	}
	out.OriginCAD = out.OriginCAD.Add(newPivot.Sub(origPivot))
	return out, true
}

func applyWingGroupScale(orig model.WingSpec, centroid math3d.Vec3, axis int, factor float64) (model.WingSpec, bool) {
	if math.IsNaN(factor) || math.IsInf(factor, 0) {
		return orig, false
	}
	factor = math.Max(app.MinScaleFactor, factor)
	if math.Abs(factor-1.0) < 1e-9 || len(orig.Sections) == 0 {
		return orig, false
	}
	out := cloneWingSpec(orig)
	out.OriginCAD = viewport.ScaleVecAroundCentroidAxis(orig.OriginCAD, centroid, axis, factor)
	switch axis % 3 {
	case 0:
		for i := range out.Sections {
			out.Sections[i].Chord = math.Max(0.05, orig.Sections[i].Chord*factor)
		}
	case 1:
		for i := range out.Sections {
			if i == 0 && orig.Sections[i].SpanY == 0 {
				continue
			}
			out.Sections[i].SpanY = math.Max(0.05, orig.Sections[i].SpanY*factor)
			if i > 0 && out.Sections[i].SpanY <= out.Sections[i-1].SpanY+0.02 {
				out.Sections[i].SpanY = out.Sections[i-1].SpanY + 0.02
			}
		}
	case 2:
		for i := range out.Sections {
			out.Sections[i].Airfoil = scaleAirfoilThickMax(orig.Sections[i].Airfoil, factor-1.0)
		}
	}
	return out, true
}

func applyHardwareGroupScale(orig hardware.HardwareItem, centroid math3d.Vec3, axis int, factor float64) (hardware.HardwareItem, bool) {
	if math.IsNaN(factor) || math.IsInf(factor, 0) {
		return orig, false
	}
	factor = math.Max(app.MinScaleFactor, factor)
	if math.Abs(factor-1.0) < 1e-9 {
		return orig, false
	}
	out := orig
	out.PositionCAD = viewport.ScaleVecAroundCentroidAxis(orig.PositionCAD, centroid, axis, factor)
	switch axis % 3 {
	case 0:
		out.LengthM = math.Max(math.Max(0.05, orig.LengthM*app.MinScaleFactor), orig.LengthM*factor)
	case 1:
		out.WidthM = math.Max(math.Max(0.05, orig.WidthM*app.MinScaleFactor), orig.WidthM*factor)
	case 2:
		out.HeightM = math.Max(math.Max(0.05, orig.HeightM*app.MinScaleFactor), orig.HeightM*factor)
	}
	return out, true
}
