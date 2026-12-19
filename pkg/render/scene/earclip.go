package scene

import coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"

func polygonSignedAreaYZ(pts [][2]float64) float64 {
	return coremesh.PolygonSignedArea2D(pts)
}

func earCross2D(a, b, c [2]float64) float64 {
	return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
}

func triangulatePolygonYZ(pts [][2]float64) [][3]int {
	return coremesh.EarClip2D(pts)
}
