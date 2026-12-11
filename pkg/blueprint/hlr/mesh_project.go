package hlr

import (
	"math"
	"sort"

	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/math3d"
)

// MeshHLROptions controls feature-edge extraction, spatial-grid HLR occlusion,
// segment coalescing, and micro-segment pruning for 3D CAD meshes.
type MeshHLROptions struct {
	// CreaseDeg is the minimum dihedral angle (degrees) between adjacent faces
	// to emit a sharp crease edge. Defaults to 24.0 when <= 0.
	CreaseDeg float64
	// StrongCreaseDeg promotes sharper creases to LayerOMLVisible instead of
	// LayerIMLVisible. Defaults to 45.0 when <= 0.
	StrongCreaseDeg float64
	// IncludeHidden emits occluded edges on LayerHidden (true for orthographic
	// views, false for Isometric 3D views per ISO 128).
	IncludeHidden bool
	// SubSamples is the baseline number of occlusion test intervals per edge.
	// Long edges automatically subdivide further for accurate partial occlusion.
	// Defaults to 4 when <= 0.
	SubSamples int
	// MinPaperMM drops projected micro-segments shorter than this paper length
	// (mm). Defaults to 0.35 when <= 0.
	MinPaperMM float64
	// PaperScale is paper millimeters per model meter (1000 * viewScale).
	// Used with MinPaperMM when MinEdgeLenM <= 0.
	PaperScale float64
	// MinEdgeLenM optionally overrides the minimum projected segment length in
	// model meters directly.
	MinEdgeLenM float64
}

type quantPt3 struct {
	x, y, z int64
}

func quantize3(p math3d.Vec3) quantPt3 {
	return quantPt3{
		x: int64(math.Round(p.X * 1e4)),
		y: int64(math.Round(p.Y * 1e4)),
		z: int64(math.Round(p.Z * 1e4)),
	}
}

func lessQuantPt3(a, b quantPt3) bool {
	if a.x != b.x {
		return a.x < b.x
	}
	if a.y != b.y {
		return a.y < b.y
	}
	return a.z < b.z
}

type edgeKey3 struct {
	a, b quantPt3
}

func makeEdgeKey3(p0, p1 math3d.Vec3) edgeKey3 {
	q0, q1 := quantize3(p0), quantize3(p1)
	if lessQuantPt3(q1, q0) {
		return edgeKey3{a: q1, b: q0}
	}
	return edgeKey3{a: q0, b: q1}
}

type adjFace struct {
	normal math3d.Vec3
	facing float64
}

type topoEdge struct {
	a, b  math3d.Vec3
	faces []adjFace
}

// ExtractFeatureEdges extracts boundary, silhouette, and sharp-crease 3D edges
// from a triangle mesh for the given camera. Vertices are topologically welded
// at 1e-4 m (0.1 mm). Edges are classified onto LayerOMLVisible (silhouettes,
// boundaries, and creases >= 45 deg) or LayerIMLVisible (secondary creases
// between creaseDeg and 45 deg).
func ExtractFeatureEdges(tris []Tri3D, cam Camera, creaseDeg float64) []Edge3D {
	return extractFeatureEdgesWithThresholds(tris, cam, creaseDeg, 45.0)
}

func extractFeatureEdgesWithThresholds(tris []Tri3D, cam Camera, creaseDeg, strongCreaseDeg float64) []Edge3D {
	if len(tris) == 0 {
		return nil
	}
	if creaseDeg <= 0 {
		creaseDeg = 30.0
	}
	if strongCreaseDeg <= 0 {
		strongCreaseDeg = 45.0
	}
	cosCrease := math.Cos(creaseDeg * math.Pi / 180.0)
	cosStrong := math.Cos(strongCreaseDeg * math.Pi / 180.0)

	edgeMap := make(map[edgeKey3]int, len(tris)*2)
	edges := make([]topoEdge, 0, len(tris)*2)

	addEdge := func(p0, p1 math3d.Vec3, f adjFace) {
		k := makeEdgeKey3(p0, p1)
		if k.a == k.b {
			return
		}
		if idx, ok := edgeMap[k]; ok {
			edges[idx].faces = append(edges[idx].faces, f)
			return
		}
		edgeMap[k] = len(edges)
		edges = append(edges, topoEdge{
			a:     p0,
			b:     p1,
			faces: []adjFace{f},
		})
	}

	for _, tr := range tris {
		e1 := tr.B.Sub(tr.A)
		e2 := tr.C.Sub(tr.A)
		n := e1.Cross(e2)
		nLen := math.Sqrt(n.Dot(n))
		if nLen < 1e-12 || math.IsNaN(nLen) || math.IsInf(nLen, 0) {
			continue
		}
		n = n.Scale(1.0 / nLen)
		f := adjFace{normal: n, facing: n.Dot(cam.N)}
		addEdge(tr.A, tr.B, f)
		addEdge(tr.B, tr.C, f)
		addEdge(tr.C, tr.A, f)
	}

	out := make([]Edge3D, 0, len(edges)/3)
	for _, te := range edges {
		nf := len(te.faces)
		if nf == 0 {
			continue
		}
		if nf == 1 {
			// Open boundary edge.
			out = append(out, Edge3D{A: te.a, B: te.b, Layer: standards.LayerOMLVisible})
			continue
		}

		isSilhouette := false
		minDot := 1.0
		for i := 0; i < nf; i++ {
			for j := i + 1; j < nf; j++ {
				f1, f2 := te.faces[i], te.faces[j]
				if (f1.facing > 1e-6 && f2.facing <= 1e-6) || (f2.facing > 1e-6 && f1.facing <= 1e-6) {
					isSilhouette = true
				}
				d := f1.normal.Dot(f2.normal)
				if d < minDot {
					minDot = d
				}
			}
		}

		switch {
		case isSilhouette || minDot <= cosStrong:
			out = append(out, Edge3D{A: te.a, B: te.b, Layer: standards.LayerOMLVisible})
		case minDot <= cosCrease:
			out = append(out, Edge3D{A: te.a, B: te.b, Layer: standards.LayerIMLVisible})
		}
	}
	return out
}

const hlrGridSize = 32

type occTri struct {
	a        math3d.Vec3
	e1, e2   math3d.Vec3
	h        math3d.Vec3
	invDet   float64
	minU     float64
	maxU     float64
	minV     float64
	maxV     float64
	maxDepth float64
}

type screenGrid struct {
	tris             []occTri
	cells            [hlrGridSize * hlrGridSize][]int
	minU, minV       float64
	invCellW         float64
	invCellH         float64
	diag2D           float64
	depthBias        float64
}

func buildScreenGrid(tris []Tri3D, cam Camera) screenGrid {
	g := screenGrid{
		tris: make([]occTri, 0, len(tris)),
		minU: math.Inf(1),
		minV: math.Inf(1),
	}
	maxU, maxV := math.Inf(-1), math.Inf(-1)
	minD, maxD := math.Inf(1), math.Inf(-1)

	for _, tr := range tris {
		e1 := tr.B.Sub(tr.A)
		e2 := tr.C.Sub(tr.A)
		h := cam.N.Cross(e2)
		det := e1.Dot(h)
		if math.Abs(det) < 1e-10 || math.IsNaN(det) || math.IsInf(det, 0) {
			continue
		}
		qa, da := cam.Project(tr.A)
		qb, db := cam.Project(tr.B)
		qc, dc := cam.Project(tr.C)

		tMinU := math.Min(qa.X, math.Min(qb.X, qc.X))
		tMaxU := math.Max(qa.X, math.Max(qb.X, qc.X))
		tMinV := math.Min(qa.Y, math.Min(qb.Y, qc.Y))
		tMaxV := math.Max(qa.Y, math.Max(qb.Y, qc.Y))
		tMaxD := math.Max(da, math.Max(db, dc))
		tMinD := math.Min(da, math.Min(db, dc))

		if tMinU < g.minU {
			g.minU = tMinU
		}
		if tMaxU > maxU {
			maxU = tMaxU
		}
		if tMinV < g.minV {
			g.minV = tMinV
		}
		if tMaxV > maxV {
			maxV = tMaxV
		}
		if tMinD < minD {
			minD = tMinD
		}
		if tMaxD > maxD {
			maxD = tMaxD
		}

		g.tris = append(g.tris, occTri{
			a:        tr.A,
			e1:       e1,
			e2:       e2,
			h:        h,
			invDet:   1.0 / det,
			minU:     tMinU,
			maxU:     tMaxU,
			minV:     tMinV,
			maxV:     tMaxV,
			maxDepth: tMaxD,
		})
	}

	if len(g.tris) == 0 {
		return g
	}

	spanU := math.Max(maxU-g.minU, 1e-6)
	spanV := math.Max(maxV-g.minV, 1e-6)
	spanD := math.Max(maxD-minD, 1e-6)
	g.diag2D = math.Hypot(spanU, spanV)
	g.depthBias = math.Max(1e-4, spanD*3.5e-4)
	g.invCellW = float64(hlrGridSize) / spanU
	g.invCellH = float64(hlrGridSize) / spanV

	for idx, ot := range g.tris {
		cx0 := clampCell(int((ot.minU - g.minU) * g.invCellW))
		cx1 := clampCell(int((ot.maxU - g.minU) * g.invCellW))
		cy0 := clampCell(int((ot.minV - g.minV) * g.invCellH))
		cy1 := clampCell(int((ot.maxV - g.minV) * g.invCellH))
		for cy := cy0; cy <= cy1; cy++ {
			row := cy * hlrGridSize
			for cx := cx0; cx <= cx1; cx++ {
				g.cells[row+cx] = append(g.cells[row+cx], idx)
			}
		}
	}
	return g
}

func clampCell(c int) int {
	if c < 0 {
		return 0
	}
	if c >= hlrGridSize {
		return hlrGridSize - 1
	}
	return c
}

func (g *screenGrid) isOccluded(p math3d.Vec3, cam Camera) bool {
	if len(g.tris) == 0 {
		return false
	}
	q, depth := cam.Project(p)
	cx := clampCell(int((q.X - g.minU) * g.invCellW))
	cy := clampCell(int((q.Y - g.minV) * g.invCellH))
	bucket := g.cells[cy*hlrGridSize+cx]
	if len(bucket) == 0 {
		return false
	}

	const uvEps = 1e-6
	bias := g.depthBias
	for _, idx := range bucket {
		tr := &g.tris[idx]
		if tr.maxDepth <= depth+bias {
			continue
		}
		if q.X < tr.minU-uvEps || q.X > tr.maxU+uvEps || q.Y < tr.minV-uvEps || q.Y > tr.maxV+uvEps {
			continue
		}
		s := p.Sub(tr.a)
		u := tr.invDet * s.Dot(tr.h)
		if u < -uvEps || u > 1.0+uvEps {
			continue
		}
		qv := s.Cross(tr.e1)
		v := tr.invDet * cam.N.Dot(qv)
		if v < -uvEps || u+v > 1.0+uvEps {
			continue
		}
		t := tr.invDet * tr.e2.Dot(qv)
		if t > bias {
			return true
		}
	}
	return false
}

// ProjectMeshHLR extracts silhouette, boundary, and sharp-crease edges from a
// 3D triangle mesh, runs 32x32 screen-space grid accelerated Möller-Trumbore
// hidden-line removal, coalesces collinear adjacent segments, and prunes
// sub-threshold micro-segments.
func ProjectMeshHLR(tris []Tri3D, cam Camera, opts MeshHLROptions) []ProjectedSegment {
	if len(tris) == 0 {
		return nil
	}
	creaseDeg := opts.CreaseDeg
	if creaseDeg <= 0 {
		creaseDeg = 30.0
	}
	strongDeg := opts.StrongCreaseDeg
	if strongDeg <= 0 {
		strongDeg = 45.0
	}
	baseSamples := opts.SubSamples
	if baseSamples <= 0 {
		baseSamples = 4
	}
	minPaperMM := opts.MinPaperMM
	if minPaperMM <= 0 {
		minPaperMM = 0.35
	}

	edges := extractFeatureEdgesWithThresholds(tris, cam, creaseDeg, strongDeg)
	if len(edges) == 0 {
		return nil
	}
	grid := buildScreenGrid(tris, cam)

	minLenM := opts.MinEdgeLenM
	if minLenM <= 0 {
		if opts.PaperScale > 0 {
			minLenM = minPaperMM / opts.PaperScale
		} else {
			minLenM = math.Max(1e-5, grid.diag2D*0.002)
		}
	}

	raw := make([]ProjectedSegment, 0, len(edges)*2)
	for _, e := range edges {
		q0, _ := cam.Project(e.A)
		q1, _ := cam.Project(e.B)
		segLen := q0.Dist(q1)
		if segLen < 1e-7 {
			continue
		}

		// Adaptive sampling: short edges need 1-2 tests; long edges get finer visibility splits.
		nSub := baseSamples
		if grid.diag2D > 1e-6 {
			rel := segLen / grid.diag2D
			switch {
			case rel < 0.015:
				nSub = 1
			case rel < 0.04:
				nSub = 2
			case rel > 0.18:
				nSub = int(math.Ceil(rel / 0.04))
				if nSub > 12 {
					nSub = 12
				}
			}
		}

		var cur ProjectedSegment
		hasCur := false
		for i := 0; i < nSub; i++ {
			t0 := float64(i) / float64(nSub)
			t1 := float64(i+1) / float64(nSub)
			mid := e.A.Lerp(e.B, 0.5*(t0+t1))
			hidden := grid.isOccluded(mid, cam)
			if hidden && !opts.IncludeHidden {
				if hasCur {
					raw = append(raw, cur)
					hasCur = false
				}
				continue
			}
			layer := e.Layer
			if hidden {
				layer = standards.LayerHidden
			}
			p0 := math3d.Vec2{X: q0.X + t0*(q1.X-q0.X), Y: q0.Y + t0*(q1.Y-q0.Y)}
			p1 := math3d.Vec2{X: q0.X + t1*(q1.X-q0.X), Y: q0.Y + t1*(q1.Y-q0.Y)}
			if hasCur && cur.Layer == layer && cur.Hidden == hidden && cur.B.Dist(p0) < 1e-7 {
				cur.B = p1
			} else {
				if hasCur {
					raw = append(raw, cur)
				}
				cur = ProjectedSegment{A: p0, B: p1, Layer: layer, Hidden: hidden}
				hasCur = true
			}
		}
		if hasCur {
			raw = append(raw, cur)
		}
	}

	return coalesceAndPruneSegments(raw, minLenM)
}

type lineBucketKey struct {
	layer  standards.LayerID
	hidden bool
	angleQ int64 // quantized angle in [0, pi) at 0.25 deg resolution
	distQ  int64 // quantized signed perpendicular distance from origin
}

type interval1D struct {
	s0, s1 float64
	a, b   math3d.Vec2
}

// coalesceAndPruneSegments merges overlapping/adjacent collinear segments on the
// same layer, drops hidden duplicates that are covered by visible lines, and
// removes micro-segments shorter than minLenM.
func coalesceAndPruneSegments(segs []ProjectedSegment, minLenM float64) []ProjectedSegment {
	if len(segs) == 0 {
		return nil
	}
	// Quantize perpendicular offset at ~0.5 mm (or finer for tiny parts).
	distStep := math.Max(1e-4, minLenM*0.25)
	gapTol := math.Max(2e-4, minLenM*0.6)

	buckets := make(map[lineBucketKey][]interval1D, len(segs)/2)
	keys := make([]lineBucketKey, 0, len(segs)/2)

	for _, s := range segs {
		dx := s.B.X - s.A.X
		dy := s.B.Y - s.A.Y
		l := math.Hypot(dx, dy)
		if l < 1e-7 {
			continue
		}
		ux, uy := dx/l, dy/l
		// Canonicalize direction to upper half-plane (uy > 0, or uy == 0 && ux > 0).
		if uy < -1e-9 || (math.Abs(uy) <= 1e-9 && ux < 0) {
			ux, uy = -ux, -uy
		}
		ang := math.Atan2(uy, ux)
		if ang < 0 {
			ang += math.Pi
		}
		if ang >= math.Pi-1e-9 {
			ang = 0
		}
		angQ := int64(math.Round(ang * 180.0 / math.Pi * 4.0)) // 0.25 deg bins
		// Signed perpendicular distance from origin along normal (-uy, ux).
		nx, ny := -uy, ux
		perpDist := s.A.X*nx + s.A.Y*ny
		distQ := int64(math.Round(perpDist / distStep))

		sA := s.A.X*ux + s.A.Y*uy
		sB := s.B.X*ux + s.B.Y*uy
		iv := interval1D{s0: sA, s1: sB, a: s.A, b: s.B}
		if sB < sA {
			iv = interval1D{s0: sB, s1: sA, a: s.B, b: s.A}
		}

		k := lineBucketKey{
			layer:  s.Layer,
			hidden: s.Hidden,
			angleQ: angQ,
			distQ:  distQ,
		}
		if _, exists := buckets[k]; !exists {
			keys = append(keys, k)
		}
		buckets[k] = append(buckets[k], iv)
	}

	// Deterministic sort of bucket keys: LayerHidden first, then LayerIMLVisible, then LayerOMLVisible
	// so visible OML lines always draw on top in SVG order.
	layerRank := func(l standards.LayerID) int {
		switch l {
		case standards.LayerHidden:
			return 0
		case standards.LayerIMLVisible:
			return 1
		default:
			return 2
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		ri, rj := layerRank(keys[i].layer), layerRank(keys[j].layer)
		if ri != rj {
			return ri < rj
		}
		if keys[i].angleQ != keys[j].angleQ {
			return keys[i].angleQ < keys[j].angleQ
		}
		if keys[i].distQ != keys[j].distQ {
			return keys[i].distQ < keys[j].distQ
		}
		return !keys[i].hidden && keys[j].hidden
	})

	out := make([]ProjectedSegment, 0, len(segs))
	for _, k := range keys {
		ivs := buckets[k]
		sort.Slice(ivs, func(i, j int) bool {
			if ivs[i].s0 != ivs[j].s0 {
				return ivs[i].s0 < ivs[j].s0
			}
			return ivs[i].s1 < ivs[j].s1
		})

		cur := ivs[0]
		for i := 1; i < len(ivs); i++ {
			next := ivs[i]
			if next.s0 <= cur.s1+gapTol {
				if next.s1 > cur.s1 {
					cur.s1 = next.s1
					cur.b = next.b
				}
			} else {
				thresh := minLenM
				if k.layer == standards.LayerOMLVisible {
					thresh *= 0.65
				}
				if cur.a.Dist(cur.b) >= thresh {
					out = append(out, ProjectedSegment{A: cur.a, B: cur.b, Layer: k.layer, Hidden: k.hidden})
				}
				cur = next
			}
		}
		thresh := minLenM
		if k.layer == standards.LayerOMLVisible {
			thresh *= 0.65
		}
		if cur.a.Dist(cur.b) >= thresh {
			out = append(out, ProjectedSegment{A: cur.a, B: cur.b, Layer: k.layer, Hidden: k.hidden})
		}
	}
	return out
}

type quantPt2 struct {
	x, y int64
}

func quantize2(p math3d.Vec2) quantPt2 {
	return quantPt2{
		x: int64(math.Round(p.X * 1e4)),
		y: int64(math.Round(p.Y * 1e4)),
	}
}

type sliceSeg2D struct {
	a, b   math3d.Vec2
	qa, qb quantPt2
	used   bool
}

// SliceMeshPlaneX intersects a 3D triangle mesh with the plane X = cutX and
// stitches the resulting intersection segments into closed (Y, Z) polygon loops
// (plus any open polylines for open-shell meshes), sorted deterministically by
// descending enclosed area.
func SliceMeshPlaneX(tris []Tri3D, cutX float64) [][]math3d.Vec2 {
	if len(tris) == 0 || math.IsNaN(cutX) || math.IsInf(cutX, 0) {
		return nil
	}

	segs := make([]sliceSeg2D, 0, len(tris)/8)
	adj := make(map[quantPt2][]int, len(tris)/4)

	signedX := func(x float64) float64 {
		d := x - cutX
		if d == 0 {
			// Simulation-of-simplicity: break exact on-plane ties consistently.
			return 1e-12
		}
		return d
	}

	interpYZ := func(p0, p1 math3d.Vec3, d0, d1 float64) math3d.Vec2 {
		t := d0 / (d0 - d1)
		return math3d.Vec2{
			X: p0.Y + t*(p1.Y-p0.Y),
			Y: p0.Z + t*(p1.Z-p0.Z),
		}
	}

	for _, tr := range tris {
		pts := [3]math3d.Vec3{tr.A, tr.B, tr.C}
		ds := [3]float64{signedX(tr.A.X), signedX(tr.B.X), signedX(tr.C.X)}
		var hits [2]math3d.Vec2
		nHit := 0
		for i := 0; i < 3; i++ {
			j := (i + 1) % 3
			if (ds[i] < 0 && ds[j] > 0) || (ds[i] > 0 && ds[j] < 0) {
				if nHit < 2 {
					hits[nHit] = interpYZ(pts[i], pts[j], ds[i], ds[j])
					nHit++
				}
			}
		}
		if nHit != 2 {
			continue
		}
		if hits[0].Dist(hits[1]) < 1e-6 {
			continue
		}
		qa, qb := quantize2(hits[0]), quantize2(hits[1])
		if qa == qb {
			continue
		}
		idx := len(segs)
		segs = append(segs, sliceSeg2D{a: hits[0], b: hits[1], qa: qa, qb: qb})
		adj[qa] = append(adj[qa], idx)
		adj[qb] = append(adj[qb], idx)
	}

	if len(segs) == 0 {
		return nil
	}

	var loops [][]math3d.Vec2
	for startIdx := range segs {
		if segs[startIdx].used {
			continue
		}
		segs[startIdx].used = true
		chain := []math3d.Vec2{segs[startIdx].a, segs[startIdx].b}
		startQ := segs[startIdx].qa
		curQ := segs[startIdx].qb

		// Extend forward.
		for {
			if curQ == startQ && len(chain) >= 3 {
				break
			}
			nextIdx := -1
			for _, cand := range adj[curQ] {
				if !segs[cand].used {
					nextIdx = cand
					break
				}
			}
			if nextIdx < 0 {
				break
			}
			segs[nextIdx].used = true
			if segs[nextIdx].qa == curQ {
				chain = append(chain, segs[nextIdx].b)
				curQ = segs[nextIdx].qb
			} else {
				chain = append(chain, segs[nextIdx].a)
				curQ = segs[nextIdx].qa
			}
		}

		// If open, also extend backward from startQ.
		if curQ != startQ {
			var prefix []math3d.Vec2
			backQ := startQ
			for {
				nextIdx := -1
				for _, cand := range adj[backQ] {
					if !segs[cand].used {
						nextIdx = cand
						break
					}
				}
				if nextIdx < 0 {
					break
				}
				segs[nextIdx].used = true
				if segs[nextIdx].qa == backQ {
					prefix = append(prefix, segs[nextIdx].b)
					backQ = segs[nextIdx].qb
				} else {
					prefix = append(prefix, segs[nextIdx].a)
					backQ = segs[nextIdx].qa
				}
			}
			if len(prefix) > 0 {
				rev := make([]math3d.Vec2, 0, len(prefix)+len(chain))
				for i := len(prefix) - 1; i >= 0; i-- {
					rev = append(rev, prefix[i])
				}
				chain = append(rev, chain...)
			}
		}

		// Drop duplicate closing point if closed loop.
		if len(chain) > 2 && chain[0].Dist(chain[len(chain)-1]) < 1e-4 {
			chain = chain[:len(chain)-1]
		}
		if len(chain) >= 2 {
			loops = append(loops, chain)
		}
	}

	sort.Slice(loops, func(i, j int) bool {
		ai := math.Abs(polygonSignedArea2D(loops[i]))
		aj := math.Abs(polygonSignedArea2D(loops[j]))
		if math.Abs(ai-aj) > 1e-9 {
			return ai > aj
		}
		if len(loops[i]) != len(loops[j]) {
			return len(loops[i]) > len(loops[j])
		}
		if len(loops[i]) > 0 {
			if loops[i][0].X != loops[j][0].X {
				return loops[i][0].X < loops[j][0].X
			}
			return loops[i][0].Y < loops[j][0].Y
		}
		return false
	})
	return loops
}

func polygonSignedArea2D(poly []math3d.Vec2) float64 {
	if len(poly) < 3 {
		return 0
	}
	sum := 0.0
	for i := 0; i < len(poly); i++ {
		a := poly[i]
		b := poly[(i+1)%len(poly)]
		sum += a.X*b.Y - b.X*a.Y
	}
	return 0.5 * sum
}
