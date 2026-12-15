package scene

import gjmesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"

// polygonSignedAreaYZ returns twice the signed area of a 2D polygon in the (Y, Z) plane.
// Positive area indicates counter-clockwise winding when viewed from +X.
func polygonSignedAreaYZ(pts [][2]float64) float64 {
	return gjmesh.PolygonSignedArea2D(pts)
}

// triangulatePolygonYZ triangulates an arbitrary simple (convex or concave) 2D polygon
// in the (Y, Z) plane using deterministic ear-clipping. Every returned triangle [a, b, c]
// references indices into pts and is guaranteed CCW in (Y, Z).
func triangulatePolygonYZ(pts [][2]float64) [][3]int {
	return gjmesh.EarClip2D(pts)
}
