package mesh

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type (
	Edge             = coremesh.Edge
	PanelMesh        = coremesh.PanelMesh
	RenderBuffers    = coremesh.RenderBuffers
	AreaDistribution = coremesh.AreaDistribution
)

var (
	BuildClosedLoftMesh     = coremesh.BuildClosedLoftMesh
	BuildSphereMesh         = coremesh.BuildSphereMesh
	SearsHaackMesh          = coremesh.SearsHaackMesh
	ComputeAreaDistribution = coremesh.ComputeAreaDistribution
	DetectClashes           = coremesh.DetectClashes
)

func projectRing2DFast(ring []math3d.Vec3) ([][2]float64, float64, bool) {
	n := len(ring)
	if n < 3 {
		return nil, 0, false
	}
	var c math3d.Vec3
	for _, p := range ring {
		c = c.Add(p)
	}
	c = c.Scale(1.0 / float64(n))

	// Newell polygon normal for robust non-convex ring projection plane.
	var normal math3d.Vec3
	for i := 0; i < n; i++ {
		j := i + 1
		if j == n {
			j = 0
		}
		a, b := ring[i], ring[j]
		normal.X += (a.Y - b.Y) * (a.Z + b.Z)
		normal.Y += (a.Z - b.Z) * (a.X + b.X)
		normal.Z += (a.X - b.X) * (a.Y + b.Y)
	}
	nLen := normal.Norm()
	if nLen <= 1e-12 {
		return nil, 0, false
	}
	normal = normal.Scale(1.0 / nLen)

	ref := math3d.Vec3{X: 1}
	if math.Abs(normal.X) > 0.9 {
		ref = math3d.Vec3{Y: 1}
	}
	uAxis := normal.Cross(ref).Normalized()
	vAxis := normal.Cross(uAxis)

	pts2D := make([][2]float64, n)
	for i, p := range ring {
		d := p.Sub(c)
		pts2D[i] = [2]float64{d.Dot(uAxis), d.Dot(vAxis)}
	}
	var area2 float64
	for i := 0; i < n; i++ {
		j := i + 1
		if j == n {
			j = 0
		}
		area2 += pts2D[i][0]*pts2D[j][1] - pts2D[j][0]*pts2D[i][1]
	}
	if math.Abs(area2) <= 1e-12 {
		return nil, 0, false
	}
	return pts2D, area2, true
}

func isRingStrictlyStarShaped2DFast(pts [][2]float64, area2 float64) bool {
	n := len(pts)
	if n < 3 {
		return false
	}
	sign := 1.0
	if area2 < 0 {
		sign = -1.0
	}
	eps := math.Abs(area2) * 1e-9
	for i := 0; i < n; i++ {
		j := i + 1
		if j == n {
			j = 0
		}
		// Centroid is at (0,0) in projected coordinates.
		cr := (pts[i][0]*pts[j][1] - pts[j][0]*pts[i][1]) * sign
		if cr <= eps {
			return false
		}
	}
	return true
}

func orient2DFast(a, b, c [2]float64) float64 {
	return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
}

func distSq2DFast(a, b [2]float64) float64 {
	dx := a[0] - b[0]
	dy := a[1] - b[1]
	return dx*dx + dy*dy
}

// triangulateRingEarClip2DFast triangulates a simple 2D ring using reflex-tracked
// shortest-diagonal ear-clipping (O(N*R) instead of O(N^3)), returning CCW triangles
// oriented consistently with area2.
func triangulateRingEarClip2DFast(pts [][2]float64, area2 float64) [][3]int {
	n := len(pts)
	if n < 3 {
		return nil
	}
	idx := make([]int, n)
	if area2 < 0 {
		for i := 0; i < n; i++ {
			idx[i] = n - 1 - i
		}
	} else {
		for i := 0; i < n; i++ {
			idx[i] = i
		}
	}

	areaEps := math.Abs(area2) * 1e-12
	tris := make([][3]int, 0, n-2)
	reflex := make([]int, 0, n)

	for len(idx) > 3 {
		m := len(idx)
		reflex = reflex[:0]
		for i := 0; i < m; i++ {
			prev := idx[(i+m-1)%m]
			curr := idx[i]
			next := idx[(i+1)%m]
			if orient2DFast(pts[prev], pts[curr], pts[next]) <= areaEps {
				reflex = append(reflex, curr)
			}
		}

		bestPos := -1
		bestDiag := math.Inf(1)
		for pass := 0; pass < 2 && bestPos < 0; pass++ {
			allowCollinear := pass == 1
			for i := 0; i < m; i++ {
				prevIdx := idx[(i+m-1)%m]
				currIdx := idx[i]
				nextIdx := idx[(i+1)%m]
				a, b, c := pts[prevIdx], pts[currIdx], pts[nextIdx]
				diagSq := distSq2DFast(a, c)
				if diagSq >= bestDiag {
					continue
				}
				cr := orient2DFast(a, b, c)
				if allowCollinear {
					if cr < -areaEps {
						continue
					}
				} else if cr <= areaEps {
					continue
				}
				if len(reflex) > 0 {
					minX, maxX := a[0], a[0]
					if b[0] < minX {
						minX = b[0]
					} else if b[0] > maxX {
						maxX = b[0]
					}
					if c[0] < minX {
						minX = c[0]
					} else if c[0] > maxX {
						maxX = c[0]
					}
					minY, maxY := a[1], a[1]
					if b[1] < minY {
						minY = b[1]
					} else if b[1] > maxY {
						maxY = b[1]
					}
					if c[1] < minY {
						minY = c[1]
					} else if c[1] > maxY {
						maxY = c[1]
					}
					blocked := false
					for _, vIdx := range reflex {
						if vIdx == prevIdx || vIdx == currIdx || vIdx == nextIdx {
							continue
						}
						p := pts[vIdx]
						if p[0] < minX-1e-9 || p[0] > maxX+1e-9 || p[1] < minY-1e-9 || p[1] > maxY+1e-9 {
							continue
						}
						if orient2DFast(a, b, p) >= -areaEps &&
							orient2DFast(b, c, p) >= -areaEps &&
							orient2DFast(c, a, p) >= -areaEps {
							blocked = true
							break
						}
					}
					if blocked {
						continue
					}
				}
				bestDiag = diagSq
				bestPos = i
			}
		}

		if bestPos < 0 {
			bestCross := -math.Inf(1)
			for i := 0; i < m; i++ {
				cr := orient2DFast(pts[idx[(i+m-1)%m]], pts[idx[i]], pts[idx[(i+1)%m]])
				if cr > bestCross {
					bestCross = cr
					bestPos = i
				}
			}
		}
		if bestPos < 0 {
			break
		}

		prevIdx := idx[(bestPos+m-1)%m]
		currIdx := idx[bestPos]
		nextIdx := idx[(bestPos+1)%m]
		if area2 < 0 {
			tris = append(tris, [3]int{nextIdx, currIdx, prevIdx})
		} else {
			tris = append(tris, [3]int{prevIdx, currIdx, nextIdx})
		}
		idx = append(idx[:bestPos], idx[bestPos+1:]...)
	}

	if len(idx) == 3 {
		if area2 < 0 {
			tris = append(tris, [3]int{idx[2], idx[1], idx[0]})
		} else {
			tris = append(tris, [3]int{idx[0], idx[1], idx[2]})
		}
	}
	return tris
}

func buildFastClosedLoftMesh(rings [][]math3d.Vec3, compID, surfID uint32) *PanelMesh {
	nRings := len(rings)
	if nRings < 2 || len(rings[0]) < 3 {
		return &PanelMesh{}
	}
	nLoop := len(rings[0])
	for _, r := range rings {
		if len(r) != nLoop {
			return &PanelMesh{}
		}
	}

	start2D, startArea2, startOK := projectRing2DFast(rings[0])
	startStar := !startOK || isRingStrictlyStarShaped2DFast(start2D, startArea2)
	end2D, endArea2, endOK := projectRing2DFast(rings[nRings-1])
	endStar := !endOK || isRingStrictlyStarShaped2DFast(end2D, endArea2)

	capVerts := 0
	if startStar {
		capVerts++
	}
	if endStar {
		capVerts++
	}
	totalFaces := (nRings-1)*nLoop + 2*nLoop
	m := &PanelMesh{
		Vertices:    make([]math3d.Vec3, 0, nRings*nLoop+capVerts),
		Faces:       make([][4]uint32, 0, totalFaces),
		FaceIsTri:   make([]bool, 0, totalFaces),
		Normals:     make([]math3d.Vec3, 0, totalFaces),
		Areas:       make([]float64, 0, totalFaces),
		ComponentID: make([]uint32, 0, totalFaces),
		SurfaceID:   make([]uint32, 0, totalFaces),
	}

	ringBase := make([]uint32, nRings)
	for r := 0; r < nRings; r++ {
		ringBase[r] = uint32(len(m.Vertices))
		m.Vertices = append(m.Vertices, rings[r]...)
	}

	var vStartCap, vEndCap uint32
	if startStar {
		vStartCap = uint32(len(m.Vertices))
		m.Vertices = append(m.Vertices, ringCentroid(rings[0]))
	}
	if endStar {
		vEndCap = uint32(len(m.Vertices))
		m.Vertices = append(m.Vertices, ringCentroid(rings[nRings-1]))
	}

	for r := 0; r < nRings-1; r++ {
		b0, b1 := ringBase[r], ringBase[r+1]
		for j := 0; j < nLoop; j++ {
			jn := j + 1
			if jn == nLoop {
				jn = 0
			}
			appendPanelQuad(m, b0+uint32(j), b0+uint32(jn), b1+uint32(jn), b1+uint32(j), compID, surfID)
		}
	}

	if startStar {
		for j := 0; j < nLoop; j++ {
			jn := j + 1
			if jn == nLoop {
				jn = 0
			}
			appendPanelTri(m, vStartCap, ringBase[0]+uint32(jn), ringBase[0]+uint32(j), compID, surfID)
		}
	} else {
		for _, t := range triangulateRingEarClip2DFast(start2D, startArea2) {
			appendPanelTri(m, ringBase[0]+uint32(t[2]), ringBase[0]+uint32(t[1]), ringBase[0]+uint32(t[0]), compID, surfID)
		}
	}

	lastBase := ringBase[nRings-1]
	if endStar {
		for j := 0; j < nLoop; j++ {
			jn := j + 1
			if jn == nLoop {
				jn = 0
			}
			appendPanelTri(m, vEndCap, lastBase+uint32(j), lastBase+uint32(jn), compID, surfID)
		}
	} else {
		for _, t := range triangulateRingEarClip2DFast(end2D, endArea2) {
			appendPanelTri(m, lastBase+uint32(t[0]), lastBase+uint32(t[1]), lastBase+uint32(t[2]), compID, surfID)
		}
	}

	if m.Volume() < 0 {
		for i := range m.Faces {
			f := m.Faces[i]
			if m.FaceIsTri[i] {
				m.Faces[i] = [4]uint32{f[0], f[2], f[1], f[1]}
			} else {
				m.Faces[i] = [4]uint32{f[0], f[3], f[2], f[1]}
			}
			m.Normals[i] = m.Normals[i].Neg()
		}
	}
	return m
}

func buildFastMirroredLoftMeshes(stationRings [][]math3d.Vec3, symmetric bool, compID, surfID uint32) []*PanelMesh {
	if len(stationRings) < 2 {
		return nil
	}
	rings := make([][]math3d.Vec3, len(stationRings))
	bluntTE := false
	for i, raw := range stationRings {
		n := len(raw)
		if n < 3 {
			return nil
		}
		if n > 3 && raw[0].Dist(raw[n-1]) < 1e-9 {
			n--
		} else if i == 0 && n > 3 {
			bluntTE = true
		}
		rings[i] = raw[:n]
	}

	right := buildFastClosedLoftMesh(rings, compID, surfID)
	coremesh.TagTrailingEdges(right, len(rings), len(rings[0]), bluntTE, false)
	if !symmetric {
		return []*PanelMesh{right}
	}

	nLoop := len(rings[0])
	mirSlab := make([]math3d.Vec3, len(rings)*nLoop)
	mirRings := make([][]math3d.Vec3, len(rings))
	for i, ring := range rings {
		base := i * nLoop
		mir := mirSlab[base : base+nLoop : base+nLoop]
		for j, p := range ring {
			mir[j] = math3d.Vec3{X: p.X, Y: -p.Y, Z: p.Z}
		}
		mirRings[i] = mir
	}
	left := buildFastClosedLoftMesh(mirRings, compID, surfID)
	coremesh.TagTrailingEdges(left, len(mirRings), nLoop, bluntTE, true)
	return []*PanelMesh{right, left}
}

// BuildWingMesh generates a watertight 3D PanelMesh for an EvaluatedWing (right side closed shell)
// with Kutta trailing-edge edges tagged in TEEdges.
func BuildWingMesh(w *component.EvaluatedWing, compID, surfID uint32) *PanelMesh {
	if w == nil || len(w.Stations) < 2 {
		return &PanelMesh{}
	}
	rings := make([][]math3d.Vec3, len(w.Stations))
	for i, st := range w.Stations {
		rings[i] = st.Ring3D
	}
	meshes := buildFastMirroredLoftMeshes(rings, false, compID, surfID)
	if len(meshes) == 0 {
		return &PanelMesh{}
	}
	return meshes[0]
}

// BuildFullWingMeshes returns all watertight 3D PanelMesh shells for an EvaluatedWing:
// N rotated shells when w.Spec.RadialCount >= 2, [rightMesh, leftMesh] when Symmetric, else [rightMesh].
func BuildFullWingMeshes(w *component.EvaluatedWing, compID, surfID uint32) []*PanelMesh {
	if w == nil || len(w.Stations) < 2 {
		return nil
	}
	rings := make([][]math3d.Vec3, len(w.Stations))
	for i, st := range w.Stations {
		rings[i] = st.Ring3D
	}
	if w.Spec.RadialCount >= 2 {
		pivot := math3d.Vec3{X: w.Spec.OriginCAD.X, Y: 0, Z: 0}
		out := make([]*PanelMesh, 0, w.Spec.RadialCount)
		for k := 0; k < w.Spec.RadialCount; k++ {
			ang := 2.0 * math.Pi * float64(k) / float64(w.Spec.RadialCount)
			rotRings := make([][]math3d.Vec3, len(rings))
			for i, ring := range rings {
				rr := make([]math3d.Vec3, len(ring))
				for j, p := range ring {
					rr[j] = component.RotatePointAboutXAxis(p, pivot, ang)
				}
				rotRings[i] = rr
			}
			out = append(out, buildFastClosedLoftMesh(rotRings, compID, surfID+uint32(k)))
		}
		return out
	}
	return buildFastMirroredLoftMeshes(rings, w.Spec.Symmetric, compID, surfID)
}
