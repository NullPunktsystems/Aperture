// Package layout provides parametric internal airframe structure generation
// (spars, ribs, bulkheads, stringers, lightening holes) synchronized to 1:1
// millimeter DXF cutting plans, internal bay packaging and clearance checking
// (hardware vs OML skin, structural members, other items, and Keep-In/Keep-Out
// reference envelopes), and tricycle/taildragger ground-handling geometry checks.
package layout

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// Severity classifies a packaging, structural, or ground-handling check outcome.
type Severity string

const (
	SeverityPass    Severity = "pass"
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

// EnvelopeKind specifies whether a ReferenceEnvelope is a Keep-In boundary
// (items must remain inside) or a Keep-Out exclusion zone (items must stay clear).
type EnvelopeKind string

const (
	EnvelopeKeepIn  EnvelopeKind = "keep_in"
	EnvelopeKeepOut EnvelopeKind = "keep_out"
)

// ReferenceEnvelope represents a generic 3D Keep-In or Keep-Out volume (such as
// an imported PCB, payload bay, gimbal sweep, or wiring corridor) compatible
// with CAD interop imports.
type ReferenceEnvelope struct {
	Name      string          `json:"name"`
	Kind      EnvelopeKind    `json:"kind"`
	BoundsMin math3d.Vec3     `json:"bounds_min"`
	BoundsMax math3d.Vec3     `json:"bounds_max"`
	Triangles [][3]math3d.Vec3 `json:"triangles,omitempty"`
}

// AABB3 is an axis-aligned 3D bounding box in CAD coordinates (meters).
type AABB3 struct {
	Min math3d.Vec3 `json:"min"`
	Max math3d.Vec3 `json:"max"`
}

// Valid reports whether all coordinates of b are finite and Min <= Max on all axes.
func (b AABB3) Valid() bool {
	return isFiniteVec3(b.Min) && isFiniteVec3(b.Max) &&
		b.Min.X <= b.Max.X && b.Min.Y <= b.Max.Y && b.Min.Z <= b.Max.Z
}

// Center returns the midpoint of b.
func (b AABB3) Center() math3d.Vec3 {
	return math3d.Vec3{
		X: 0.5 * (b.Min.X + b.Max.X),
		Y: 0.5 * (b.Min.Y + b.Max.Y),
		Z: 0.5 * (b.Min.Z + b.Max.Z),
	}
}

// Size returns the extents (Max - Min) of b.
func (b AABB3) Size() math3d.Vec3 {
	return b.Max.Sub(b.Min)
}

// SignedDistanceAABB returns the signed separation distance in meters between
// two axis-aligned bounding boxes.
//   - Positive value: minimum Euclidean gap between disjoint boxes.
//   - Zero: boxes touch on a face, edge, or vertex.
//   - Negative value: negative minimum penetration depth along the shallowest overlapping axis.
func SignedDistanceAABB(a, b AABB3) float64 {
	dx := axisGap(a.Min.X, a.Max.X, b.Min.X, b.Max.X)
	dy := axisGap(a.Min.Y, a.Max.Y, b.Min.Y, b.Max.Y)
	dz := axisGap(a.Min.Z, a.Max.Z, b.Min.Z, b.Max.Z)
	if dx > 0 || dy > 0 || dz > 0 {
		px := math.Max(dx, 0)
		py := math.Max(dy, 0)
		pz := math.Max(dz, 0)
		return math.Sqrt(px*px + py*py + pz*pz)
	}
	// Boxes overlap on all three axes; shallowest penetration is the largest (least negative) gap.
	return math.Max(dx, math.Max(dy, dz))
}

// ContainmentMarginAABB returns the minimum signed margin (meters) by which
// inner lies inside outer. Positive means inner is strictly inside outer with
// that minimum wall margin; negative means inner protrudes outside outer by
// that maximum depth.
func ContainmentMarginAABB(inner, outer AABB3) float64 {
	margins := [6]float64{
		inner.Min.X - outer.Min.X,
		outer.Max.X - inner.Max.X,
		inner.Min.Y - outer.Min.Y,
		outer.Max.Y - inner.Max.Y,
		inner.Min.Z - outer.Min.Z,
		outer.Max.Z - inner.Max.Z,
	}
	minM := margins[0]
	for _, m := range margins[1:] {
		if m < minM {
			minM = m
		}
	}
	return minM
}

func axisGap(aMin, aMax, bMin, bMax float64) float64 {
	if aMax < bMin {
		return bMin - aMax
	}
	if bMax < aMin {
		return aMin - bMax
	}
	// Overlapping: negative overlap depth.
	overlap := math.Min(aMax, bMax) - math.Max(aMin, bMin)
	return -overlap
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec3(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

func finiteOr(v, fallback float64) float64 {
	if !isFinite(v) {
		return fallback
	}
	return v
}

//syubil:no_nan
func clampFloat(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func aabbFromPoints(pts ...math3d.Vec3) AABB3 {
	if len(pts) == 0 {
		return AABB3{}
	}
	b := AABB3{Min: pts[0], Max: pts[0]}
	for _, p := range pts[1:] {
		if !isFiniteVec3(p) {
			continue
		}
		if p.X < b.Min.X {
			b.Min.X = p.X
		}
		if p.Y < b.Min.Y {
			b.Min.Y = p.Y
		}
		if p.Z < b.Min.Z {
			b.Min.Z = p.Z
		}
		if p.X > b.Max.X {
			b.Max.X = p.X
		}
		if p.Y > b.Max.Y {
			b.Max.Y = p.Y
		}
		if p.Z > b.Max.Z {
			b.Max.Z = p.Z
		}
	}
	return b
}

func expandAABB(b AABB3, pad float64) AABB3 {
	return AABB3{
		Min: math3d.Vec3{X: b.Min.X - pad, Y: b.Min.Y - pad, Z: b.Min.Z - pad},
		Max: math3d.Vec3{X: b.Max.X + pad, Y: b.Max.Y + pad, Z: b.Max.Z + pad},
	}
}
