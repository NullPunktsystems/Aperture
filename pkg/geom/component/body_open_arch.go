package component

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// sampleContourYZ resamples a freeform 2D (Y, Z) contour by cumulative arc length.
// When closed is false, u in [0, 1] maps strictly from pts[0] to pts[n-1] without
// bridging a closing chord across the open arch endpoints.
func sampleContourYZ(pts [][2]float64, u float64, closed bool) (y, z float64) {
	n := len(pts)
	if n == 0 {
		return 0, 0
	}
	if n == 1 {
		return pts[0][0], pts[0][1]
	}

	nSegs := n - 1
	if closed {
		nSegs = n
	}
	cum := make([]float64, nSegs+1)
	for i := 0; i < nSegs; i++ {
		p0 := pts[i]
		p1 := pts[(i+1)%n]
		cum[i+1] = cum[i] + math.Hypot(p1[0]-p0[0], p1[1]-p0[1])
	}
	total := cum[nSegs]
	if total <= 1e-12 {
		return pts[0][0], pts[0][1]
	}

	if closed {
		u = math.Mod(u, 1.0)
		if u < 0 {
			u += 1.0
		}
	} else {
		if u <= 0 {
			return pts[0][0], pts[0][1]
		}
		if u >= 1 {
			return pts[n-1][0], pts[n-1][1]
		}
	}

	target := u * total
	for i := 0; i < nSegs; i++ {
		if target <= cum[i+1] || i == nSegs-1 {
			segLen := cum[i+1] - cum[i]
			p0 := pts[i]
			p1 := pts[(i+1)%n]
			if segLen <= 1e-12 {
				return p0[0], p0[1]
			}
			t := (target - cum[i]) / segLen
			return p0[0] + t*(p1[0]-p0[0]), p0[1] + t*(p1[1]-p0[1])
		}
	}
	return pts[0][0], pts[0][1]
}

// buildOpenArcShellRing constructs a watertight thin-walled double-sided cross-section
// ring (outer arch + rim + offset inner arch + rim) spanning [startDeg, endDeg] or an
// open ContourYZ polyline without closing a flat bottom wall across the arch.
// Pure and stateless for race-free parallel evaluation.
func buildOpenArcShellRing(
	spec model.FuselageSpec,
	sec model.FuselageSection,
	x, cz float64,
	nArc int,
	startDeg, endDeg float64,
) []math3d.Vec3 {
	if endDeg-startDeg >= 356.0 {
		// Prevent a pinched non-manifold seam where outer[0] == outer[nArc] on
		// closed stations of a fuselage that also contains open-loop cockpit bays.
		endDeg = startDeg + 356.0
	}
	startRad := startDeg * math.Pi / 180.0
	endRad := endDeg * math.Pi / 180.0

	isOpenContour := len(sec.ContourYZ) >= 3 && (sec.OpenLoop || spec.OpenLoop)
	outer := make([][2]float64, nArc+1)
	var sumY, sumZ float64
	for k := 0; k <= nArc; k++ {
		frac := float64(k) / float64(nArc)
		var y, z float64
		if isOpenContour {
			y, z = sampleContourYZ(sec.ContourYZ, frac, false)
			y, z = applySectionTransformYZBody(sec, y, z)
		} else {
			theta := startRad + frac*(endRad-startRad)
			y, z = evalFuselageCrossSectionPoint(sec, theta)
		}
		outer[k] = [2]float64{y, z}
		sumY += y
		sumZ += z
	}
	cY := sumY / float64(nArc+1)
	cZ := sumZ / float64(nArc+1)

	maxR := 0.0
	for _, p := range outer {
		if d := math.Hypot(p[0]-cY, p[1]-cZ); d > maxR {
			maxR = d
		}
	}

	thick := spec.ShellThicknessM
	if thick <= 0 {
		thick = 0.035
	}
	tEff := thick
	if maxR > 1e-9 {
		tEff = math.Min(thick, math.Max(1e-4, 0.35*maxR))
	} else {
		tEff = 1e-4
	}

	// Compute smooth 2D unit normals along the arch and orient consistently inward toward centroid.
	normals := make([][2]float64, nArc+1)
	inwardScore := 0.0
	for k := 0; k <= nArc; k++ {
		var ty, tz float64
		switch k {
		case 0:
			ty = outer[1][0] - outer[0][0]
			tz = outer[1][1] - outer[0][1]
		case nArc:
			ty = outer[nArc][0] - outer[nArc-1][0]
			tz = outer[nArc][1] - outer[nArc-1][1]
		default:
			ty = outer[k+1][0] - outer[k-1][0]
			tz = outer[k+1][1] - outer[k-1][1]
		}
		tLen := math.Hypot(ty, tz)
		if tLen > 1e-12 {
			ny, nz := -tz/tLen, ty/tLen
			normals[k] = [2]float64{ny, nz}
			inwardScore += (cY-outer[k][0])*ny + (cZ-outer[k][1])*nz
		}
	}
	sign := 1.0
	if inwardScore < 0 {
		sign = -1.0
	}

	inner := make([][2]float64, nArc+1)
	// Prefer uniform normal-offset shell thickness on open canopy arches (< 240 deg)
	// including custom open ContourYZ arches so the lower sill rims stay flush without
	// pulling upward toward the arch centroid. Fall back to radial shrink on near-closed
	// arcs or if normal offset self-intersects.
	useRadialShrink := endDeg-startDeg >= 240.0 && !isOpenContour
	if !useRadialShrink {
		for k := 0; k <= nArc; k++ {
			inner[k] = [2]float64{
				outer[k][0] + sign*tEff*normals[k][0],
				outer[k][1] + sign*tEff*normals[k][1],
			}
		}
		if polylineSelfIntersects2D(inner) || polylinesIntersect2D(outer, inner) {
			useRadialShrink = true
		}
	}
	if useRadialShrink {
		scale := 0.90
		if maxR > 1e-9 {
			scale = 1.0 - tEff/maxR
		}
		if scale < 0.55 {
			scale = 0.55
		} else if scale > 0.90 {
			scale = 0.90
		}
		for k := 0; k <= nArc; k++ {
			inner[k] = [2]float64{
				cY + scale*(outer[k][0]-cY),
				cZ + scale*(outer[k][1]-cZ),
			}
		}
	}

	pts := make([]math3d.Vec3, 0, 2*(nArc+1)+1)
	for k := 0; k <= nArc; k++ {
		pts = append(pts, math3d.Vec3{
			X: x,
			Y: spec.OriginCAD.Y + outer[k][0],
			Z: cz + outer[k][1],
		})
	}
	for k := nArc; k >= 0; k-- {
		pts = append(pts, math3d.Vec3{
			X: x,
			Y: spec.OriginCAD.Y + inner[k][0],
			Z: cz + inner[k][1],
		})
	}
	pts = append(pts, pts[0])
	return pts
}

func segProperIntersect2D(a, b, c, d [2]float64) bool {
	cross := func(p, q, r [2]float64) float64 {
		return (q[0]-p[0])*(r[1]-p[1]) - (q[1]-p[1])*(r[0]-p[0])
	}
	const eps = 1e-12
	d1 := cross(a, b, c)
	d2 := cross(a, b, d)
	d3 := cross(c, d, a)
	d4 := cross(c, d, b)
	return ((d1 > eps && d2 < -eps) || (d1 < -eps && d2 > eps)) &&
		((d3 > eps && d4 < -eps) || (d3 < -eps && d4 > eps))
}

func polylineSelfIntersects2D(pts [][2]float64) bool {
	n := len(pts) - 1
	for i := 0; i < n; i++ {
		for j := i + 2; j < n; j++ {
			if segProperIntersect2D(pts[i], pts[i+1], pts[j], pts[j+1]) {
				return true
			}
		}
	}
	return false
}

func polylinesIntersect2D(a, b [][2]float64) bool {
	for i := 0; i+1 < len(a); i++ {
		for j := 0; j+1 < len(b); j++ {
			if segProperIntersect2D(a[i], a[i+1], b[j], b[j+1]) {
				return true
			}
		}
	}
	return false
}

func sampleSectionContourForBlend(sec model.FuselageSection, m int, forceOpen bool) [][2]float64 {
	out := make([][2]float64, m)
	isOpen := forceOpen || sec.OpenLoop
	if len(sec.ContourYZ) >= 3 {
		closed := !isOpen
		for k := 0; k < m; k++ {
			var u float64
			if closed {
				u = float64(k) / float64(m)
			} else {
				u = float64(k) / float64(m-1)
			}
			y, z := sampleContourYZ(sec.ContourYZ, u, closed)
			out[k] = [2]float64{y, z}
		}
		return out
	}
	if isOpen {
		startDeg, endDeg := sec.OpenArcStartDeg, sec.OpenArcEndDeg
		if endDeg <= startDeg+1.0 {
			startDeg, endDeg = 180.0, 360.0
		}
		startRad := startDeg * math.Pi / 180.0
		endRad := endDeg * math.Pi / 180.0
		for k := 0; k < m; k++ {
			theta := startRad + (float64(k)/float64(m-1))*(endRad-startRad)
			y, z := evalFuselageCrossSectionPoint(sec, theta)
			out[k] = [2]float64{y, z}
		}
		return out
	}
	for k := 0; k < m; k++ {
		theta := 2.0 * math.Pi * float64(k) / float64(m)
		y, z := evalFuselageCrossSectionPoint(sec, theta)
		out[k] = [2]float64{y, z}
	}
	return out
}
