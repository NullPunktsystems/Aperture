package model

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const degToRad = math.Pi / 180.0

// NormalizeAngleDeg clamps or wraps an Euler angle into [-180, +180] degrees.
// Non-finite values return 0.
func NormalizeAngleDeg(deg float64) float64 {
	if math.IsNaN(deg) || math.IsInf(deg, 0) {
		return 0
	}
	deg = math.Mod(deg, 360.0)
	if deg > 180.0 {
		deg -= 360.0
	} else if deg < -180.0 {
		deg += 360.0
	}
	if deg == 0 {
		return 0
	}
	return deg
}

// RotatePointEulerDeg rotates point p by Euler XYZ angles (Roll X, Pitch Y, Yaw Z)
// in degrees using R = Rz(yaw) * Ry(pitch) * Rx(roll).
func RotatePointEulerDeg(p, rotDeg math3d.Vec3) math3d.Vec3 {
	if (rotDeg.X == 0 && rotDeg.Y == 0 && rotDeg.Z == 0) ||
		math.IsNaN(rotDeg.X) || math.IsNaN(rotDeg.Y) || math.IsNaN(rotDeg.Z) ||
		math.IsInf(rotDeg.X, 0) || math.IsInf(rotDeg.Y, 0) || math.IsInf(rotDeg.Z, 0) {
		return p
	}
	sx, cx := math.Sincos(rotDeg.X * degToRad)
	sy, cy := math.Sincos(rotDeg.Y * degToRad)
	sz, cz := math.Sincos(rotDeg.Z * degToRad)

	// Rx(roll)
	y1 := p.Y*cx - p.Z*sx
	z1 := p.Y*sx + p.Z*cx
	x1 := p.X

	// Ry(pitch)
	x2 := x1*cy + z1*sy
	y2 := y1
	z2 := -x1*sy + z1*cy

	// Rz(yaw)
	return math3d.Vec3{
		X: x2*cz - y2*sz,
		Y: x2*sz + y2*cz,
		Z: z2,
	}
}

// RotatePointAboutEulerDeg rotates point p about pivot by Euler XYZ angles (degrees).
func RotatePointAboutEulerDeg(p, pivot, rotDeg math3d.Vec3) math3d.Vec3 {
	if rotDeg.X == 0 && rotDeg.Y == 0 && rotDeg.Z == 0 {
		return p
	}
	return RotatePointEulerDeg(p.Sub(pivot), rotDeg).Add(pivot)
}

// RotatedBoxCornersEulerDeg returns the 8 world-space corners of a box centered at
// center with half-extents halfExtents rotated by Euler XYZ angles rotDeg (degrees).
func RotatedBoxCornersEulerDeg(center, halfExtents, rotDeg math3d.Vec3) [8]math3d.Vec3 {
	hx := math.Abs(halfExtents.X)
	hy := math.Abs(halfExtents.Y)
	hz := math.Abs(halfExtents.Z)
	local := [8]math3d.Vec3{
		{X: -hx, Y: -hy, Z: -hz},
		{X: hx, Y: -hy, Z: -hz},
		{X: -hx, Y: hy, Z: -hz},
		{X: hx, Y: hy, Z: -hz},
		{X: -hx, Y: -hy, Z: hz},
		{X: hx, Y: -hy, Z: hz},
		{X: -hx, Y: hy, Z: hz},
		{X: hx, Y: hy, Z: hz},
	}
	var out [8]math3d.Vec3
	for i, c := range local {
		out[i] = RotatePointEulerDeg(c, rotDeg).Add(center)
	}
	return out
}

// RotatedBBoxEulerDeg returns the tight world-space AABB enclosing a box centered at
// center with half-extents halfExtents rotated by Euler XYZ angles rotDeg (degrees).
func RotatedBBoxEulerDeg(center, halfExtents, rotDeg math3d.Vec3) math3d.BBox3 {
	corners := RotatedBoxCornersEulerDeg(center, halfExtents, rotDeg)
	bb := math3d.BBox3{Min: corners[0], Max: corners[0]}
	for _, c := range corners[1:] {
		if c.X < bb.Min.X {
			bb.Min.X = c.X
		}
		if c.Y < bb.Min.Y {
			bb.Min.Y = c.Y
		}
		if c.Z < bb.Min.Z {
			bb.Min.Z = c.Z
		}
		if c.X > bb.Max.X {
			bb.Max.X = c.X
		}
		if c.Y > bb.Max.Y {
			bb.Max.Y = c.Y
		}
		if c.Z > bb.Max.Z {
			bb.Max.Z = c.Z
		}
	}
	return bb
}
