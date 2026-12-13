package panels

import (
	"math"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// mat3 stores a 3x3 rotation matrix in row-major order.
type mat3 [9]float64

func eulerDegToMat3(deg math3d.Vec3) mat3 {
	rx := deg.X * math.Pi / 180.0
	ry := deg.Y * math.Pi / 180.0
	rz := deg.Z * math.Pi / 180.0
	sx, cx := math.Sincos(rx)
	sy, cy := math.Sincos(ry)
	sz, cz := math.Sincos(rz)
	// R = Rz(rz) * Ry(ry) * Rx(rx), matching model.RotatePointAboutEulerDeg.
	return mat3{
		cz * cy, cz*sy*sx - sz*cx, cz*sy*cx + sz*sx,
		sz * cy, sz*sy*sx + cz*cx, sz*sy*cx - cz*sx,
		-sy, cy * sx, cy * cx,
	}
}

func axisAngleDegToMat3(axis math3d.Vec3, deg float64) mat3 {
	n := axis.Norm()
	if n < 1e-12 || math.Abs(deg) < 1e-12 {
		return mat3{1, 0, 0, 0, 1, 0, 0, 0, 1}
	}
	ux, uy, uz := axis.X/n, axis.Y/n, axis.Z/n
	s, c := math.Sincos(deg * math.Pi / 180.0)
	t := 1.0 - c
	return mat3{
		t*ux*ux + c, t*ux*uy - s*uz, t*ux*uz + s*uy,
		t*ux*uy + s*uz, t*uy*uy + c, t*uy*uz - s*ux,
		t*ux*uz - s*uy, t*uy*uz + s*ux, t*uz*uz + c,
	}
}

func mulMat3(a, b mat3) mat3 {
	var out mat3
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			out[r*3+c] = a[r*3+0]*b[0*3+c] + a[r*3+1]*b[1*3+c] + a[r*3+2]*b[2*3+c]
		}
	}
	return out
}

func mat3MulVec(m mat3, v math3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{
		X: m[0]*v.X + m[1]*v.Y + m[2]*v.Z,
		Y: m[3]*v.X + m[4]*v.Y + m[5]*v.Z,
		Z: m[6]*v.X + m[7]*v.Y + m[8]*v.Z,
	}
}

func mat3ToEulerDeg(m mat3) math3d.Vec3 {
	sinY := clampF64(-m[6], -1.0, 1.0)
	y := math.Asin(sinY)
	var x, z float64
	if math.Abs(sinY) < 0.999999 {
		x = math.Atan2(m[7], m[8])
		z = math.Atan2(m[3], m[0])
	} else {
		// Gimbal-lock pole (|pitch| == 90 deg): fix roll = 0 and solve yaw cleanly.
		x = 0
		z = math.Atan2(-m[1], m[4])
	}
	const radToDeg = 180.0 / math.Pi
	return math3d.Vec3{
		X: model.NormalizeAngleDeg(x * radToDeg),
		Y: model.NormalizeAngleDeg(y * radToDeg),
		Z: model.NormalizeAngleDeg(z * radToDeg),
	}
}

// composeRotationEulerDeg composes a rotation of deltaDeg around axisDir onto
// origDeg using 3x3 rotation matrices (R_new = R_delta * R_orig), eliminating
// Euler gimbal lock on 90-degree-rotated parts.
func composeRotationEulerDeg(origDeg, axisDir math3d.Vec3, deltaDeg float64) math3d.Vec3 {
	if math.Abs(deltaDeg) < 1e-9 || axisDir.Norm() < 1e-12 {
		return origDeg
	}
	rOrig := eulerDegToMat3(origDeg)
	rDelta := axisAngleDegToMat3(axisDir, deltaDeg)
	return mat3ToEulerDeg(mulMat3(rDelta, rOrig))
}

func rotatePointAroundAxisDeg(pt, pivot, axisDir math3d.Vec3, deltaDeg float64) math3d.Vec3 {
	rDelta := axisAngleDegToMat3(axisDir, deltaDeg)
	return pivot.Add(mat3MulVec(rDelta, pt.Sub(pivot)))
}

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
	out.RotationDeg = composeRotationEulerDeg(orig.RotationDeg, axisDir, deltaDeg)
	if groupPivot != nil {
		origPivot := fuselageScenePivot(orig)
		newPivot := rotatePointAroundAxisDeg(origPivot, *groupPivot, axisDir, deltaDeg)
		delta := newPivot.Sub(origPivot)
		out.OriginCAD = out.OriginCAD.Add(delta)
	}
	return out, true
}

func applyWingGizmoRotateAxis(orig model.WingSpec, axisDir math3d.Vec3, deltaDeg float64, groupPivot *math3d.Vec3) (model.WingSpec, bool) {
	if math.Abs(deltaDeg) < 1e-9 || axisDir.Norm() < 1e-12 {
		return orig, false
	}
	out := cloneWingSpec(orig)
	out.RotationDeg = composeRotationEulerDeg(orig.RotationDeg, axisDir, deltaDeg)
	if groupPivot != nil {
		out.OriginCAD = rotatePointAroundAxisDeg(orig.OriginCAD, *groupPivot, axisDir, deltaDeg)
	}
	return out, true
}

func applyHardwareGizmoRotateAxis(orig hardware.HardwareItem, axisDir math3d.Vec3, deltaDeg float64, groupPivot *math3d.Vec3) (hardware.HardwareItem, bool) {
	if math.Abs(deltaDeg) < 1e-9 || axisDir.Norm() < 1e-12 {
		return orig, false
	}
	out := orig
	out.RotationDeg = composeRotationEulerDeg(orig.RotationDeg, axisDir, deltaDeg)
	if groupPivot != nil {
		out.PositionCAD = rotatePointAroundAxisDeg(orig.PositionCAD, *groupPivot, axisDir, deltaDeg)
	}
	return out, true
}

func scaleVecAroundCentroidAxis(pt, centroid math3d.Vec3, axis int, factor float64) math3d.Vec3 {
	off := pt.Sub(centroid)
	switch axis % 3 {
	case 0:
		off.X *= factor
	case 1:
		off.Y *= factor
	case 2:
		off.Z *= factor
	}
	return centroid.Add(off)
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
	newPivot := scaleVecAroundCentroidAxis(origPivot, centroid, axis, factor)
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
	out.OriginCAD = scaleVecAroundCentroidAxis(orig.OriginCAD, centroid, axis, factor)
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
	out.PositionCAD = scaleVecAroundCentroidAxis(orig.PositionCAD, centroid, axis, factor)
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
