package scene

import "math"

// polygonSignedAreaYZ returns twice the signed area of a 2D polygon in the (Y, Z) plane.
// Positive area indicates counter-clockwise winding when viewed from +X.
func polygonSignedAreaYZ(pts [][2]float64) float64 {
	n := len(pts)
	if n < 3 {
		return 0
	}
	var sum float64
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		sum += pts[i][0]*pts[j][1] - pts[j][0]*pts[i][1]
	}
	return sum
}

func cross2DYZ(a, b, c [2]float64) float64 {
	return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
}

func distSq2DYZ(a, b [2]float64) float64 {
	dy := a[0] - b[0]
	dz := a[1] - b[1]
	return dy*dy + dz*dz
}

// pointInTriCCW returns true if p lies inside or on the boundary of CCW triangle (a, b, c).
func pointInTriCCW(p, a, b, c [2]float64, eps float64) bool {
	return cross2DYZ(a, b, p) >= -eps &&
		cross2DYZ(b, c, p) >= -eps &&
		cross2DYZ(c, a, p) >= -eps
}

// triangulatePolygonYZ triangulates an arbitrary simple (convex or concave) 2D polygon
// in the (Y, Z) plane using deterministic ear-clipping. Every returned triangle [a, b, c]
// references indices into pts and is guaranteed CCW in (Y, Z) (positive cross product,
// corresponding to +X outward normal in 3D).
func triangulatePolygonYZ(pts [][2]float64) [][3]int {
	n := len(pts)
	if n < 3 {
		return nil
	}

	// Build working index ring, skipping consecutive near-duplicate vertices.
	const dupEpsSq = 1e-16
	idx := make([]int, 0, n)
	for i := 0; i < n; i++ {
		if len(idx) > 0 && distSq2DYZ(pts[i], pts[idx[len(idx)-1]]) <= dupEpsSq {
			continue
		}
		idx = append(idx, i)
	}
	for len(idx) > 2 && distSq2DYZ(pts[idx[0]], pts[idx[len(idx)-1]]) <= dupEpsSq {
		idx = idx[:len(idx)-1]
	}
	if len(idx) < 3 {
		return nil
	}

	// Compute signed area on the deduplicated ring and normalize to CCW.
	var area2 float64
	for i := 0; i < len(idx); i++ {
		a := pts[idx[i]]
		b := pts[idx[(i+1)%len(idx)]]
		area2 += a[0]*b[1] - b[0]*a[1]
	}
	if math.Abs(area2) <= 1e-14 {
		return nil
	}
	if area2 < 0 {
		for l, r := 0, len(idx)-1; l < r; l, r = l+1, r-1 {
			idx[l], idx[r] = idx[r], idx[l]
		}
	}

	// Scale tolerance proportionally to polygon area so tiny/large sections behave uniformly.
	const relEps = 1e-12
	areaEps := math.Abs(area2) * relEps

	tris := make([][3]int, 0, len(idx)-2)

	isEar := func(pos int, allowCollinear bool) (bool, float64) {
		m := len(idx)
		prevIdx := idx[(pos-1+m)%m]
		currIdx := idx[pos]
		nextIdx := idx[(pos+1)%m]
		a, b, c := pts[prevIdx], pts[currIdx], pts[nextIdx]
		cr := cross2DYZ(a, b, c)
		if allowCollinear {
			if cr < -areaEps {
				return false, 0
			}
		} else {
			if cr <= areaEps {
				return false, 0
			}
		}
		for k := 0; k < m; k++ {
			vIdx := idx[k]
			if vIdx == prevIdx || vIdx == currIdx || vIdx == nextIdx {
				continue
			}
			p := pts[vIdx]
			if distSq2DYZ(p, a) <= dupEpsSq || distSq2DYZ(p, b) <= dupEpsSq || distSq2DYZ(p, c) <= dupEpsSq {
				continue
			}
			if pointInTriCCW(p, a, b, c, areaEps) {
				return false, 0
			}
		}
		// Prefer compact ears (shorter diagonal) for well-conditioned CAD triangles.
		diagSq := distSq2DYZ(a, c)
		return true, diagSq
	}

	for len(idx) > 3 {
		bestPos := -1
		bestDiag := math.Inf(1)

		// Pass 1: strictly convex empty ear with shortest closing diagonal.
		for i := 0; i < len(idx); i++ {
			if ok, diagSq := isEar(i, false); ok && diagSq < bestDiag {
				bestDiag = diagSq
				bestPos = i
			}
		}

		// Pass 2: allow collinear ears (flat fuselage sides / straight edges).
		if bestPos < 0 {
			for i := 0; i < len(idx); i++ {
				if ok, diagSq := isEar(i, true); ok && diagSq < bestDiag {
					bestDiag = diagSq
					bestPos = i
				}
			}
		}

		// Pass 3: defensive fallback for near-degenerate/self-touching contours.
		if bestPos < 0 {
			bestCross := -math.Inf(1)
			m := len(idx)
			for i := 0; i < m; i++ {
				a := pts[idx[(i-1+m)%m]]
				b := pts[idx[i]]
				c := pts[idx[(i+1)%m]]
				if cr := cross2DYZ(a, b, c); cr > bestCross {
					bestCross = cr
					bestPos = i
				}
			}
		}
		if bestPos < 0 {
			break
		}

		m := len(idx)
		prevIdx := idx[(bestPos-1+m)%m]
		currIdx := idx[bestPos]
		nextIdx := idx[(bestPos+1)%m]
		if cross2DYZ(pts[prevIdx], pts[currIdx], pts[nextIdx]) > 1e-14 {
			tris = append(tris, [3]int{prevIdx, currIdx, nextIdx})
		}
		idx = append(idx[:bestPos], idx[bestPos+1:]...)
	}

	if len(idx) == 3 {
		if cross2DYZ(pts[idx[0]], pts[idx[1]], pts[idx[2]]) > 1e-14 {
			tris = append(tris, [3]int{idx[0], idx[1], idx[2]})
		}
	}
	return tris
}
