package gpuvk

import (
	"math"

	"github.com/cinderflaer/aperture/pkg/render/scene"
)

// ViewportShadingMode selects the CAD viewport surface and edge display style.
type ViewportShadingMode uint8

const (
	// ShadingPBR renders smooth studio PBR with procedural normal-mapped panel seams.
	ShadingPBR ViewportShadingMode = iota
	// ShadingPBRWithEdges renders studio PBR overlaid with crisp CAD hard edges and silhouettes.
	ShadingPBRWithEdges
	// ShadingWireframe renders clean depth-buffered technical CAD hard-edge wireframe.
	ShadingWireframe
)

// String returns the compact industrial toolbar label for the shading mode.
func (m ViewportShadingMode) String() string {
	switch m {
	case ShadingPBRWithEdges:
		return "EDGES"
	case ShadingWireframe:
		return "WIRE"
	default:
		return "SHADED"
	}
}

// DefaultCADCreaseAngleDeg is the default dihedral angle threshold (degrees)
// above which an edge between two adjacent faces is emitted as a CAD hard edge.
const DefaultCADCreaseAngleDeg = 28.0

const (
	cadEdgeWeldScale  = 10000.0 // 1e-4 m (0.1 mm) vertex welding precision
	cadEdgeOffsetM    = 0.0022  // 2.2 mm outward bisector lift for zero z-fighting
	cadEdgeMinNormLen = 1e-6
)

// CADTriangle holds three 3D triangle vertices and an optional component ID for
// topological hard-edge extraction.
type CADTriangle struct {
	V0, V1, V2  [3]float32
	ComponentID uint32
}

// CADEdge represents an extracted topological crease, open boundary, or part-seam edge.
type CADEdge struct {
	A, B         [3]float32
	OffsetNormal [3]float32
	IsBoundary   bool
	IsCrease     bool
}

type weldPosKey [3]int64

type cadEdgeKey struct {
	a, b weldPosKey
}

type cadEdgeAccum struct {
	p0, p1    [3]float32
	n0        [3]float32
	nSum      [3]float32
	centroid  [3]float32
	comp0     uint32
	count     int
	isCrease  bool
	partBound bool
}

func quantizeCADPos(p [3]float32) weldPosKey {
	return weldPosKey{
		int64(math.Round(float64(p[0]) * cadEdgeWeldScale)),
		int64(math.Round(float64(p[1]) * cadEdgeWeldScale)),
		int64(math.Round(float64(p[2]) * cadEdgeWeldScale)),
	}
}

func lessWeldKey(a, b weldPosKey) bool {
	if a[0] != b[0] {
		return a[0] < b[0]
	}
	if a[1] != b[1] {
		return a[1] < b[1]
	}
	return a[2] < b[2]
}

func triFaceNormal(v0, v1, v2 [3]float32) ([3]float32, bool) {
	e1x, e1y, e1z := v1[0]-v0[0], v1[1]-v0[1], v1[2]-v0[2]
	e2x, e2y, e2z := v2[0]-v0[0], v2[1]-v0[1], v2[2]-v0[2]
	nx := e1y*e2z - e1z*e2y
	ny := e1z*e2x - e1x*e2z
	nz := e1x*e2y - e1y*e2x
	l := float32(math.Sqrt(float64(nx*nx + ny*ny + nz*nz)))
	if l <= cadEdgeMinNormLen {
		return [3]float32{}, false
	}
	return [3]float32{nx / l, ny / l, nz / l}, true
}

func resolveEdgeOffsetNormal(acc *cadEdgeAccum) [3]float32 {
	bx, by, bz := acc.nSum[0], acc.nSum[1], acc.nSum[2]
	bl := float32(math.Sqrt(float64(bx*bx + by*by + bz*bz)))
	if bl > 1e-4 {
		return [3]float32{bx / bl, by / bl, bz / bl}
	}
	// Knife-edge fallback (e.g. 180 deg trailing edge): offset outward away from triangle centroid.
	mx := 0.5 * (acc.p0[0] + acc.p1[0])
	my := 0.5 * (acc.p0[1] + acc.p1[1])
	mz := 0.5 * (acc.p0[2] + acc.p1[2])
	ox, oy, oz := mx-acc.centroid[0], my-acc.centroid[1], mz-acc.centroid[2]
	ol := float32(math.Sqrt(float64(ox*ox + oy*oy + oz*oz)))
	if ol > 1e-5 {
		return [3]float32{ox / ol, oy / ol, oz / ol}
	}
	return acc.n0
}

func recordTriangleEdges(
	edges map[cadEdgeKey]*cadEdgeAccum,
	order *[]cadEdgeKey,
	v0, v1, v2 [3]float32,
	compID uint32,
	cosThresh float32,
) {
	fn, ok := triFaceNormal(v0, v1, v2)
	if !ok {
		return
	}
	pts := [3][3]float32{v0, v1, v2}
	keys := [3]weldPosKey{
		quantizeCADPos(v0),
		quantizeCADPos(v1),
		quantizeCADPos(v2),
	}
	cent := [3]float32{
		(v0[0] + v1[0] + v2[0]) / 3.0,
		(v0[1] + v1[1] + v2[1]) / 3.0,
		(v0[2] + v1[2] + v2[2]) / 3.0,
	}

	for e := range 3 {
		i0, i1 := e, (e+1)%3
		ka, kb := keys[i0], keys[i1]
		if ka == kb {
			continue
		}
		pa, pb := pts[i0], pts[i1]
		if lessWeldKey(kb, ka) {
			ka, kb = kb, ka
			pa, pb = pb, pa
		}
		ek := cadEdgeKey{a: ka, b: kb}
		acc, exists := edges[ek]
		if !exists {
			edges[ek] = &cadEdgeAccum{
				p0:       pa,
				p1:       pb,
				n0:       fn,
				nSum:     fn,
				centroid: cent,
				comp0:    compID,
				count:    1,
			}
			*order = append(*order, ek)
			continue
		}
		acc.count++
		acc.nSum[0] += fn[0]
		acc.nSum[1] += fn[1]
		acc.nSum[2] += fn[2]
		if compID != 0 && acc.comp0 != 0 && compID != acc.comp0 {
			acc.partBound = true
		}
		dot := acc.n0[0]*fn[0] + acc.n0[1]*fn[1] + acc.n0[2]*fn[2]
		if dot <= cosThresh {
			acc.isCrease = true
		}
	}
}

func collectHardEdges(edges map[cadEdgeKey]*cadEdgeAccum, order []cadEdgeKey) []CADEdge {
	out := make([]CADEdge, 0, len(order)/4)
	for _, ek := range order {
		acc := edges[ek]
		isBoundary := acc.count == 1
		isCrease := acc.isCrease || acc.count >= 3 || acc.partBound
		if !isBoundary && !isCrease {
			continue
		}
		out = append(out, CADEdge{
			A:            acc.p0,
			B:            acc.p1,
			OffsetNormal: resolveEdgeOffsetNormal(acc),
			IsBoundary:   isBoundary,
			IsCrease:     isCrease,
		})
	}
	return out
}

// ExtractCADHardEdges welds vertices at 1e-4 m precision and returns only
// topological hard/crease edges (dihedral angle >= creaseAngleDeg), non-manifold
// junctions, component seams, and open boundary edges (count == 1).
// Smooth curved tessellation edges and coplanar quad diagonals are suppressed.
func ExtractCADHardEdges(tris []CADTriangle, creaseAngleDeg float64) []CADEdge {
	if len(tris) == 0 {
		return []CADEdge{}
	}
	if creaseAngleDeg <= 0 {
		creaseAngleDeg = DefaultCADCreaseAngleDeg
	}
	cosThresh := float32(math.Cos(creaseAngleDeg * math.Pi / 180.0))
	edges := make(map[cadEdgeKey]*cadEdgeAccum, len(tris))
	order := make([]cadEdgeKey, 0, len(tris))
	for _, tri := range tris {
		recordTriangleEdges(edges, &order, tri.V0, tri.V1, tri.V2, tri.ComponentID, cosThresh)
	}
	return collectHardEdges(edges, order)
}

// ExtractMeshCADHardEdges extracts CAD hard/boundary edges directly from a
// scene.MeshBuffer without allocating an intermediate triangle slice.
func ExtractMeshCADHardEdges(m *scene.MeshBuffer, creaseAngleDeg float64) []CADEdge {
	if m == nil || m.TriangleCount() == 0 {
		return []CADEdge{}
	}
	if creaseAngleDeg <= 0 {
		creaseAngleDeg = DefaultCADCreaseAngleDeg
	}
	cosThresh := float32(math.Cos(creaseAngleDeg * math.Pi / 180.0))
	nTris := m.TriangleCount()
	edges := make(map[cadEdgeKey]*cadEdgeAccum, nTris)
	order := make([]cadEdgeKey, 0, nTris)
	for t := range nTris {
		vi0 := m.Indices[t*3]
		vi1 := m.Indices[t*3+1]
		vi2 := m.Indices[t*3+2]
		v0 := [3]float32{m.Positions[vi0*3], m.Positions[vi0*3+1], m.Positions[vi0*3+2]}
		v1 := [3]float32{m.Positions[vi1*3], m.Positions[vi1*3+1], m.Positions[vi1*3+2]}
		v2 := [3]float32{m.Positions[vi2*3], m.Positions[vi2*3+1], m.Positions[vi2*3+2]}
		var compID uint32
		if t < len(m.ComponentID) {
			compID = m.ComponentID[t]
		}
		recordTriangleEdges(edges, &order, v0, v1, v2, compID, cosThresh)
	}
	return collectHardEdges(edges, order)
}

// cadHardEdgeColor returns the crisp SolidWorks/CATIA ink color for the active
// viewport shading mode and UI theme.
func cadHardEdgeColor(mode ViewportShadingMode, darkTheme bool) [4]float32 {
	if mode == ShadingWireframe {
		if darkTheme {
			return [4]float32{210.0 / 255.0, 224.0 / 255.0, 240.0 / 255.0, 0.94}
		}
		return [4]float32{17.0 / 255.0, 21.0 / 255.0, 28.0 / 255.0, 0.95}
	}
	// ShadingPBRWithEdges: crisp dark charcoal/black ink (#0B0E13 dark, #11151C light).
	if darkTheme {
		return [4]float32{11.0 / 255.0, 14.0 / 255.0, 19.0 / 255.0, 0.94}
	}
	return [4]float32{17.0 / 255.0, 21.0 / 255.0, 28.0 / 255.0, 0.96}
}

func appendCADHardEdgeLines(
	dst []lineVertex,
	m *scene.MeshBuffer,
	creaseAngleDeg float64,
	col [4]float32,
	offsetM float32,
) []lineVertex {
	edges := ExtractMeshCADHardEdges(m, creaseAngleDeg)
	if len(edges) == 0 {
		return dst
	}
	r, g, b, a := col[0], col[1], col[2], col[3]
	for _, e := range edges {
		ox := e.OffsetNormal[0] * offsetM
		oy := e.OffsetNormal[1] * offsetM
		oz := e.OffsetNormal[2] * offsetM
		dst = append(dst,
			lineVertex{
				px: e.A[0] + ox, py: e.A[1] + oy, pz: e.A[2] + oz,
				r: r, g: g, b: b, a: a,
			},
			lineVertex{
				px: e.B[0] + ox, py: e.B[1] + oy, pz: e.B[2] + oz,
				r: r, g: g, b: b, a: a,
			},
		)
	}
	return dst
}
