package scene

import (
	gjmesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// insetClosedRingYZ offsets a closed 2D (Y, Z) contour inward by wall thickness
// using Gongjang-core's clamped-miter & self-intersection-safe offsetter.
func insetClosedRingYZ(pts [][2]float64, thick float64) [][2]float64 {
	return gjmesh.InsetClosedRing2D(pts, thick)
}

// insetOpenArcYZ offsets an open 2D (Y, Z) arc inward using Gongjang-core's
// clamped-miter offsetter while keeping open endpoints flush on their radial rims.
func insetOpenArcYZ(pts [][2]float64, thick float64) [][2]float64 {
	return gjmesh.InsetOpenArc2D(pts, thick)
}

func insetClosedRing(outer []math3d.Vec3, centerY, centerZ, thick float64) []math3d.Vec3 {
	return gjmesh.InsetClosedRingYZ(outer, centerY, centerZ, thick)
}
