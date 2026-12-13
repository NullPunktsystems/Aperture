package scene

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func signedPolygonArea2YZ(pts [][2]float64) float64 {
	n := len(pts)
	if n < 3 {
		return 0
	}
	var area2 float64
	for i := 0; i < n; i++ {
		p0 := pts[i]
		p1 := pts[(i+1)%n]
		area2 += p0[0]*p1[1] - p1[0]*p0[1]
	}
	return area2
}

func segmentsProperlyIntersect2D(a, b, c, d [2]float64) bool {
	cross := func(o, u, v [2]float64) float64 {
		return (u[0]-o[0])*(v[1]-o[1]) - (u[1]-o[1])*(v[0]-o[0])
	}
	if math.Max(a[0], b[0]) < math.Min(c[0], d[0])-1e-9 ||
		math.Max(c[0], d[0]) < math.Min(a[0], b[0])-1e-9 ||
		math.Max(a[1], b[1]) < math.Min(c[1], d[1])-1e-9 ||
		math.Max(c[1], d[1]) < math.Min(a[1], b[1])-1e-9 {
		return false
	}
	d1 := cross(a, b, c)
	d2 := cross(a, b, d)
	d3 := cross(c, d, a)
	d4 := cross(c, d, b)
	return ((d1 > 1e-12 && d2 < -1e-12) || (d1 < -1e-12 && d2 > 1e-12)) &&
		((d3 > 1e-12 && d4 < -1e-12) || (d3 < -1e-12 && d4 > 1e-12))
}

// insetClosedRingYZ offsets a closed 2D (Y, Z) contour inward by wall thickness
// using clamped corner miters (<= 1.5x thickness) plus local edge-length and
// self-intersection relaxation so sharp concave/convex corners never fold over,
// self-intersect, or flip inner-wall triangle winding.
func insetClosedRingYZ(pts [][2]float64, thick float64) [][2]float64 {
	n := len(pts)
	out := make([][2]float64, n)
	copy(out, pts)
	if n < 3 || thick <= 1e-9 {
		return out
	}

	area2 := signedPolygonArea2YZ(pts)
	if math.Abs(area2) <= 1e-12 {
		return out
	}
	inwardSign := 1.0
	if area2 < 0 {
		inwardSign = -1.0
	}

	var cy, cz float64
	for _, p := range pts {
		cy += p[0]
		cz += p[1]
	}
	cy /= float64(n)
	cz /= float64(n)

	edgeLen := make([]float64, n)
	edgeNX := make([]float64, n)
	edgeNZ := make([]float64, n)
	for k := 0; k < n; k++ {
		kn := (k + 1) % n
		ey := pts[kn][0] - pts[k][0]
		ez := pts[kn][1] - pts[k][1]
		l := math.Hypot(ey, ez)
		edgeLen[k] = l
		if l > 1e-12 {
			edgeNX[k] = -inwardSign * ez / l
			edgeNZ[k] = inwardSign * ey / l
		}
	}

	bisY := make([]float64, n)
	bisZ := make([]float64, n)
	dist := make([]float64, n)
	const maxMiterRatio = 1.5
	const smoothCosHalf = 0.9659258262890683 // cos(15 deg) -> exterior turn < 30 deg
	allSmooth := true
	maxCurvRatio := 0.0
	minY, maxY := pts[0][0], pts[0][0]
	minZ, maxZ := pts[0][1], pts[0][1]
	for k := 0; k < n; k++ {
		if pts[k][0] < minY {
			minY = pts[k][0]
		}
		if pts[k][0] > maxY {
			maxY = pts[k][0]
		}
		if pts[k][1] < minZ {
			minZ = pts[k][1]
		}
		if pts[k][1] > maxZ {
			maxZ = pts[k][1]
		}
		prev := (k + n - 1) % n
		by := edgeNX[prev] + edgeNX[k]
		bz := edgeNZ[prev] + edgeNZ[k]
		bLen := math.Hypot(by, bz)
		miter := 1.0
		denom := 1.0
		if bLen > 1e-9 {
			by /= bLen
			bz /= bLen
			denom = by*edgeNX[k] + bz*edgeNZ[k]
			if denom < 1.0/maxMiterRatio {
				miter = maxMiterRatio
			} else {
				miter = 1.0 / denom
			}
		} else {
			by, bz = edgeNX[k], edgeNZ[k]
		}
		bisY[k], bisZ[k] = by, bz
		if denom <= smoothCosHalf {
			allSmooth = false
		}

		d := thick * miter
		// Clamp against local edge lengths at sharp corners so adjacent edges cannot collapse.
		sinHalf := math.Sqrt(math.Max(0.0, 1.0-denom*denom))
		if sinHalf > 1e-4 {
			minEdge := math.Min(edgeLen[prev], edgeLen[k])
			if minEdge > 1e-9 {
				kn := (k + 1) % n
				e0y, e0z := pts[k][0]-pts[prev][0], pts[k][1]-pts[prev][1]
				e1y, e1z := pts[kn][0]-pts[k][0], pts[kn][1]-pts[k][1]
				if inwardSign*(e0y*e1z-e0z*e1y) > 0 {
					rCurv := minEdge / (2.0 * sinHalf)
					if ratio := d / rCurv; ratio > maxCurvRatio {
						maxCurvRatio = ratio
					}
				}
				if sinHalf > 0.05 {
					if maxCorner := (minEdge * 0.42) / sinHalf; d > maxCorner {
						d = maxCorner
					}
				}
			}
		}
		// Clamp against radial distance to centroid to keep bore open on narrow cross-sections.
		rad := math.Hypot(pts[k][0]-cy, pts[k][1]-cz)
		if rad > 1e-6 && d > rad*0.35 {
			d = rad * 0.35
		}
		if d < 0 {
			d = 0
		}
		dist[k] = d
	}

	// On smooth high-aspect-ratio closed rings (e.g. W=2.0, H=0.4 ellipse where
	// R_curv < thick), parallel normal offset crosses the evolute and collapses
	// tip edges into sharp creases. Smoothly blend the ring toward an axis-aligned
	// affine inset (preserving full wall thickness along both principal axes) so
	// the inner wall stays convex, C1-smooth, and free of stray axial creases.
	halfW := 0.5 * (maxY - minY)
	halfH := 0.5 * (maxZ - minZ)
	if allSmooth && maxCurvRatio > 0.45 && halfW > 1e-4 && halfH > 1e-4 {
		alpha := math.Min(1.0, (maxCurvRatio-0.45)/0.55)
		scaleY := 1.0 - math.Min(thick/halfW, 0.35)
		scaleZ := 1.0 - math.Min(thick/halfH, 0.35)
		aff := make([][2]float64, n)
		for k := 0; k < n; k++ {
			aff[k] = [2]float64{
				cy + (pts[k][0]-cy)*scaleY,
				cz + (pts[k][1]-cz)*scaleZ,
			}
		}
		if alpha >= 1.0-1e-6 {
			return aff
		}
		// Compute parallel offset for the remaining (1-alpha) weight, then blend smoothly.
		par := make([][2]float64, n)
		for k := 0; k < n; k++ {
			par[k] = [2]float64{
				pts[k][0] + bisY[k]*dist[k],
				pts[k][1] + bisZ[k]*dist[k],
			}
		}
		for k := 0; k < n; k++ {
			out[k] = [2]float64{
				(1.0-alpha)*par[k][0] + alpha*aff[k][0],
				(1.0-alpha)*par[k][1] + alpha*aff[k][1],
			}
		}
		if signedPolygonArea2YZ(out)*area2 > 0 {
			return out
		}
	}

	for iter := 0; iter < 12; iter++ {
		for k := 0; k < n; k++ {
			out[k] = [2]float64{
				pts[k][0] + bisY[k]*dist[k],
				pts[k][1] + bisZ[k]*dist[k],
			}
		}
		changed := false
		// 1. Preserve every edge's forward orientation (no inverted/collapsed edges).
		for k := 0; k < n; k++ {
			kn := (k + 1) % n
			l := edgeLen[k]
			if l <= 1e-12 {
				continue
			}
			ey := pts[kn][0] - pts[k][0]
			ez := pts[kn][1] - pts[k][1]
			iy := out[kn][0] - out[k][0]
			iz := out[kn][1] - out[k][1]
			if iy*ey+iz*ez <= 0.15*l*l {
				dist[k] *= 0.5
				dist[kn] *= 0.5
				changed = true
			}
		}
		// 2. Eliminate any non-adjacent edge self-intersections on tight concave/convex loops.
		for i := 0; i < n; i++ {
			in := (i + 1) % n
			for j := i + 2; j < n; j++ {
				if i == 0 && j == n-1 {
					continue
				}
				jn := (j + 1) % n
				if segmentsProperlyIntersect2D(out[i], out[in], out[j], out[jn]) {
					dist[i] *= 0.5
					dist[in] *= 0.5
					dist[j] *= 0.5
					dist[jn] *= 0.5
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}

	// Final guarantee: inner polygon must preserve original signed winding.
	innerArea2 := signedPolygonArea2YZ(out)
	if innerArea2*area2 <= 0 {
		for k := 0; k < n; k++ {
			out[k] = [2]float64{
				pts[k][0] + (cy-pts[k][0])*0.15,
				pts[k][1] + (cz-pts[k][1])*0.15,
			}
		}
	}
	return out
}

// insetOpenArcYZ offsets an open 2D (Y, Z) arc inward using clamped corner miters
// and edge-inversion / self-intersection relaxation while keeping the two open
// arc endpoints flush on their radial rim rays (e.g. Z = 0 cockpit coaming sill).
func insetOpenArcYZ(pts [][2]float64, thick float64) [][2]float64 {
	n := len(pts)
	out := make([][2]float64, n)
	copy(out, pts)
	if n < 2 || thick <= 1e-9 {
		return out
	}

	nSeg := n - 1
	edgeLen := make([]float64, nSeg)
	edgeNX := make([]float64, nSeg)
	edgeNZ := make([]float64, nSeg)
	var signCheck float64
	for k := 0; k < nSeg; k++ {
		ey := pts[k+1][0] - pts[k][0]
		ez := pts[k+1][1] - pts[k][1]
		l := math.Hypot(ey, ez)
		edgeLen[k] = l
		if l > 1e-12 {
			nx := -ez / l
			nz := ey / l
			edgeNX[k] = nx
			edgeNZ[k] = nz
			my := 0.5 * (pts[k][0] + pts[k+1][0])
			mz := 0.5 * (pts[k][1] + pts[k+1][1])
			signCheck += -(my*nx + mz*nz) * l
		}
	}
	if signCheck < 0 {
		for k := 0; k < nSeg; k++ {
			edgeNX[k] = -edgeNX[k]
			edgeNZ[k] = -edgeNZ[k]
		}
	}

	bisY := make([]float64, n)
	bisZ := make([]float64, n)
	capDist := make([]float64, n)
	dist := make([]float64, n)
	isSmooth := make([]bool, n)
	const maxMiterRatio = 1.5
	const smoothCosHalf = 0.9659258262890683
	for k := 0; k < n; k++ {
		var by, bz float64
		miter := 1.0
		denom := 1.0
		rad := math.Hypot(pts[k][0], pts[k][1])
		switch {
		case k == 0 || k == n-1:
			// Keep open shell rims flush along their start/end radial rays (e.g. Z=0 sill).
			if rad > 1e-6 {
				by, bz = -pts[k][0]/rad, -pts[k][1]/rad
			} else if k == 0 {
				by, bz = edgeNX[0], edgeNZ[0]
			} else {
				by, bz = edgeNX[nSeg-1], edgeNZ[nSeg-1]
			}
		default:
			by = edgeNX[k-1] + edgeNX[k]
			bz = edgeNZ[k-1] + edgeNZ[k]
			if bLen := math.Hypot(by, bz); bLen > 1e-9 {
				by /= bLen
				bz /= bLen
				denom = by*edgeNX[k] + bz*edgeNZ[k]
				if denom < 1.0/maxMiterRatio {
					miter = maxMiterRatio
				} else {
					miter = 1.0 / denom
				}
			} else {
				by, bz = edgeNX[k], edgeNZ[k]
			}
			isSmooth[k] = denom > smoothCosHalf
		}
		bisY[k], bisZ[k] = by, bz
		d := thick * miter
		if k > 0 && k < n-1 {
			sinHalf := math.Sqrt(math.Max(0.0, 1.0-denom*denom))
			if sinHalf > 1e-4 {
				minEdge := math.Min(edgeLen[k-1], edgeLen[k])
				if minEdge > 1e-9 {
					if maxCorner := (minEdge * 0.30) / sinHalf; d > maxCorner {
						d = maxCorner
					}
				}
			}
		}
		if rad > 1e-6 && d > rad*0.45 {
			d = rad * 0.45
		}
		capDist[k] = d
		dist[k] = d
	}

	tmpDist := make([]float64, n)
	smoothOpenDist := func(passes int) {
		for p := 0; p < passes; p++ {
			copy(tmpDist, dist)
			for k := 1; k < n-1; k++ {
				if !isSmooth[k] {
					continue
				}
				v := 0.25*dist[k-1] + 0.5*dist[k] + 0.25*dist[k+1]
				if v > capDist[k] {
					v = capDist[k]
				}
				tmpDist[k] = v
			}
			copy(dist, tmpDist)
		}
	}
	smoothOpenDist(24)

	for iter := 0; iter < 10; iter++ {
		for k := 0; k < n; k++ {
			out[k] = [2]float64{
				pts[k][0] + bisY[k]*dist[k],
				pts[k][1] + bisZ[k]*dist[k],
			}
		}
		// Keep interior open-shell wall vertices strictly inside the half-plane
		// bounded by the open mouth chord (pts[0] -> pts[n-1]) so an open cockpit
		// trough never protrudes above its sill line (or a canopy below its base).
		chordY := pts[n-1][0] - pts[0][0]
		chordZ := pts[n-1][1] - pts[0][1]
		if chordLen := math.Hypot(chordY, chordZ); chordLen > 1e-6 {
			cnY, cnZ := -chordZ/chordLen, chordY/chordLen
			var outerSign float64
			allSameSide := true
			for k := 1; k < n-1; k++ {
				side := (pts[k][0]-pts[0][0])*cnY + (pts[k][1]-pts[0][1])*cnZ
				if math.Abs(side) > 1e-6 {
					if outerSign == 0 {
						outerSign = side
					} else if outerSign*side < 0 {
						allSameSide = false
						break
					}
				}
			}
			if allSameSide && outerSign != 0 {
				if outerSign < 0 {
					cnY, cnZ = -cnY, -cnZ
				}
				for k := 1; k < n-1; k++ {
					side := (out[k][0]-pts[0][0])*cnY + (out[k][1]-pts[0][1])*cnZ
					if side < 0 {
						out[k][0] -= side * cnY
						out[k][1] -= side * cnZ
					}
				}
			}
		}
		changed := false
		for k := 0; k < nSeg; k++ {
			l := edgeLen[k]
			if l <= 1e-12 {
				continue
			}
			ey := pts[k+1][0] - pts[k][0]
			ez := pts[k+1][1] - pts[k][1]
			iy := out[k+1][0] - out[k][0]
			iz := out[k+1][1] - out[k][1]
			if iy*ey+iz*ez <= 0.15*l*l {
				dist[k] *= 0.65
				dist[k+1] *= 0.65
				capDist[k] = math.Min(capDist[k], dist[k])
				capDist[k+1] = math.Min(capDist[k+1], dist[k+1])
				changed = true
			}
		}
		for i := 0; i < nSeg; i++ {
			for j := i + 2; j < nSeg; j++ {
				if segmentsProperlyIntersect2D(out[i], out[i+1], out[j], out[j+1]) {
					dist[i] *= 0.65
					dist[i+1] *= 0.65
					dist[j] *= 0.65
					dist[j+1] *= 0.65
					capDist[i] = math.Min(capDist[i], dist[i])
					capDist[i+1] = math.Min(capDist[i+1], dist[i+1])
					capDist[j] = math.Min(capDist[j], dist[j])
					capDist[j+1] = math.Min(capDist[j+1], dist[j+1])
					changed = true
				}
			}
		}
		if !changed {
			break
		}
		smoothOpenDist(6)
	}
	return out
}

func insetClosedRing(outer []math3d.Vec3, centerY, centerZ, thick float64) []math3d.Vec3 {
	n := len(outer)
	if n == 0 {
		return nil
	}
	yz := make([][2]float64, n)
	for k, p := range outer {
		yz[k] = [2]float64{p.Y - centerY, p.Z - centerZ}
	}
	inYZ := insetClosedRingYZ(yz, thick)
	inner := make([]math3d.Vec3, n)
	for k, p := range outer {
		inner[k] = math3d.Vec3{
			X: p.X,
			Y: centerY + inYZ[k][0],
			Z: centerZ + inYZ[k][1],
		}
	}
	return inner
}
