package controlmesh

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// OBB3 is a 3D oriented bounding box aligned with a control surface's local
// hinge, chord, and thickness axes.
type OBB3 struct {
	Center      math3d.Vec3
	Axes        [3]math3d.Vec3 // Orthonormal right-handed basis
	HalfExtents math3d.Vec3    // Non-negative half-lengths along Axes[0..2] [m]
}

// ComputeMeshOBB fits a tight 3D oriented bounding box around pm using
// primaryAxis (e.g. hinge axis) and secondaryAxis (e.g. chord direction).
func ComputeMeshOBB(pm *mesh.PanelMesh, primaryAxis, secondaryAxis math3d.Vec3) OBB3 {
	u0 := primaryAxis.Normalized()
	if u0.NormSq() == 0 {
		u0 = math3d.Vec3{Y: 1}
	}
	sec := secondaryAxis.Sub(u0.Scale(secondaryAxis.Dot(u0)))
	u1 := sec.Normalized()
	if u1.NormSq() == 0 {
		ref := math3d.Vec3{X: 1}
		if math.Abs(u0.X) > 0.9 {
			ref = math3d.Vec3{Z: 1}
		}
		u1 = u0.Cross(ref).Normalized()
	}
	u2 := u0.Cross(u1).Normalized()
	axes := [3]math3d.Vec3{u0, u1, u2}

	if pm == nil || len(pm.Vertices) == 0 {
		return OBB3{Axes: axes}
	}

	minP := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	maxP := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, v := range pm.Vertices {
		for a := 0; a < 3; a++ {
			proj := v.Dot(axes[a])
			if proj < minP[a] {
				minP[a] = proj
			}
			if proj > maxP[a] {
				maxP[a] = proj
			}
		}
	}
	var center math3d.Vec3
	var half [3]float64
	for a := 0; a < 3; a++ {
		mid := 0.5 * (minP[a] + maxP[a])
		half[a] = math.Max(1e-6, 0.5*(maxP[a]-minP[a]))
		center = center.Add(axes[a].Scale(mid))
	}
	return OBB3{
		Center:      center,
		Axes:        axes,
		HalfExtents: math3d.Vec3{X: half[0], Y: half[1], Z: half[2]},
	}
}

// OBBIntersects tests two OBBs (each inflated by margin >= 0) using the exact
// 15-axis 3D Separating Axis Theorem.
func OBBIntersects(a, b OBB3, margin float64) bool {
	if margin < 0 {
		margin = 0
	}
	ea := [3]float64{a.HalfExtents.X + margin, a.HalfExtents.Y + margin, a.HalfExtents.Z + margin}
	eb := [3]float64{b.HalfExtents.X + margin, b.HalfExtents.Y + margin, b.HalfExtents.Z + margin}

	var r, absR [3][3]float64
	const eps = 1e-9
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			r[i][j] = a.Axes[i].Dot(b.Axes[j])
			absR[i][j] = math.Abs(r[i][j]) + eps
		}
	}
	tVec := b.Center.Sub(a.Center)
	t := [3]float64{tVec.Dot(a.Axes[0]), tVec.Dot(a.Axes[1]), tVec.Dot(a.Axes[2])}

	// Test A's 3 face axes.
	for i := 0; i < 3; i++ {
		ra := ea[i]
		rb := eb[0]*absR[i][0] + eb[1]*absR[i][1] + eb[2]*absR[i][2]
		if math.Abs(t[i]) > ra+rb {
			return false
		}
	}
	// Test B's 3 face axes.
	for j := 0; j < 3; j++ {
		ra := ea[0]*absR[0][j] + ea[1]*absR[1][j] + ea[2]*absR[2][j]
		rb := eb[j]
		proj := math.Abs(t[0]*r[0][j] + t[1]*r[1][j] + t[2]*r[2][j])
		if proj > ra+rb {
			return false
		}
	}
	// Test 9 cross-product axes A_i x B_j.
	for i := 0; i < 3; i++ {
		i1, i2 := (i+1)%3, (i+2)%3
		for j := 0; j < 3; j++ {
			j1, j2 := (j+1)%3, (j+2)%3
			ra := ea[i1]*absR[i2][j] + ea[i2]*absR[i1][j]
			rb := eb[j1]*absR[i][j2] + eb[j2]*absR[i][j1]
			proj := math.Abs(t[i2]*r[i1][j] - t[i1]*r[i2][j])
			if proj > ra+rb {
				return false
			}
		}
	}
	return true
}

// ColliderBody wraps either a deflected control surface or a static airframe
// OML mesh (such as a fuselage, wing fairing, or nacelle) for clearance checks.
type ColliderBody struct {
	ID               string
	Name             string
	IsControlSurface bool
	IgnoreIDs        []string
	Mesh             *mesh.PanelMesh
	OBB              OBB3
}

// ColliderFromSurface wraps a DeflectedSurface as a moving ColliderBody.
func ColliderFromSurface(ds *DeflectedSurface) ColliderBody {
	if ds == nil {
		return ColliderBody{IsControlSurface: true}
	}
	return ColliderBody{
		ID:               ds.ID,
		Name:             ds.Name,
		IsControlSurface: true,
		Mesh:             ds.DeflectedMesh,
		OBB:              ds.OBB,
	}
}

// ColliderFromOMLMesh wraps a static fuselage or fairing OML mesh as an obstacle ColliderBody.
func ColliderFromOMLMesh(id, name string, pm *mesh.PanelMesh) ColliderBody {
	return ColliderBody{
		ID:               id,
		Name:             name,
		IsControlSurface: false,
		Mesh:             pm,
		OBB:              ComputeMeshOBB(pm, math3d.Vec3{X: 1}, math3d.Vec3{Y: 1}),
	}
}

// ClearanceOptions configures clearance warning thresholds for DetectClearanceCollisions.
type ClearanceOptions struct {
	MinSafeClearanceM float64 // Warning threshold [m] (defaults to 0.005 m = 5 mm when 0)
}

// PairClearance details the exact 3D clearance or collision between two ColliderBodies.
type PairClearance struct {
	IDA                string
	IDB                string
	NameA              string
	NameB              string
	ClearanceM         float64          // > 0 Euclidean gap; <= 0 signed penetration (-PenetrationDepthM)
	SurfaceDistanceM   float64          // >= 0 Euclidean distance between surface triangles (0 when colliding)
	PenetrationDepthM  float64          // >= 0 estimated overlap depth when Colliding is true
	ClosestA           math3d.Vec3      // Witness point on body A [m]
	ClosestB           math3d.Vec3      // Witness point on body B [m]
	Colliding          bool             // True if meshes physically intersect or one encloses the other
	MarginWarning      bool             // True if !Colliding && ClearanceM < MinSafeClearanceM
	HighlightSegments  [][2]math3d.Vec3 // Intersection segments or minimum-gap callout line
	HighlightTriangles [][3]math3d.Vec3 // Interfering mesh triangles for 3D viewport highlighting
}

// ClearanceReport aggregates minimum clearance, clashing pair IDs, and 3D
// highlight geometry across all control-surface / neighbor / fuselage pairs.
type ClearanceReport struct {
	CheckedPairs       int
	MinClearanceM      float64
	MinPair            [2]string
	HasCollision       bool
	CollisionCount     int
	WarningCount       int
	CollidingPairIDs   [][2]string
	InterferingPairIDs [][2]string
	Pairs              []PairClearance
	HighlightSegments  [][2]math3d.Vec3
	HighlightTriangles [][3]math3d.Vec3
}

type tri3 struct {
	a, b, c math3d.Vec3
	normal  math3d.Vec3
	bbox    math3d.BBox3
}

var tri3SlicePool = sync.Pool{
	New: func() any {
		s := make([]tri3, 0, 512)
		return &s
	},
}

func extractTrianglesInto(pm *mesh.PanelMesh, dst []tri3) ([]tri3, error) {
	if pm == nil || len(pm.Faces) == 0 || len(pm.Vertices) == 0 {
		return nil, errors.New("controlmesh: empty or nil PanelMesh")
	}
	for idx, v := range pm.Vertices {
		if !v.IsFinite() {
			return nil, fmt.Errorf("controlmesh: non-finite vertex at index %d", idx)
		}
	}
	nv := uint32(len(pm.Vertices))
	need := len(pm.Faces) * 2
	out := dst[:0]
	if cap(out) < need {
		out = make([]tri3, 0, need)
	}
	for fi, f := range pm.Faces {
		i0, i1, i2 := f[0], f[1], f[2]
		if i0 < nv && i1 < nv && i2 < nv {
			a, b, c := pm.Vertices[i0], pm.Vertices[i1], pm.Vertices[i2]
			n := b.Sub(a).Cross(c.Sub(a))
			if nSq := n.NormSq(); nSq >= 1e-20 {
				inv := 1.0 / math.Sqrt(nSq)
				bb := math3d.BBox3{Min: a, Max: a}
				bb.Expand(b)
				bb.Expand(c)
				out = append(out, tri3{
					a: a, b: b, c: c,
					normal: math3d.Vec3{X: n.X * inv, Y: n.Y * inv, Z: n.Z * inv},
					bbox:   bb,
				})
			}
		}
		if fi < len(pm.FaceIsTri) && !pm.FaceIsTri[fi] {
			i0, i1, i2 := f[0], f[2], f[3]
			if i0 < nv && i1 < nv && i2 < nv {
				a, b, c := pm.Vertices[i0], pm.Vertices[i1], pm.Vertices[i2]
				n := b.Sub(a).Cross(c.Sub(a))
				if nSq := n.NormSq(); nSq >= 1e-20 {
					inv := 1.0 / math.Sqrt(nSq)
					bb := math3d.BBox3{Min: a, Max: a}
					bb.Expand(b)
					bb.Expand(c)
					out = append(out, tri3{
						a: a, b: b, c: c,
						normal: math3d.Vec3{X: n.X * inv, Y: n.Y * inv, Z: n.Z * inv},
						bbox:   bb,
					})
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("controlmesh: mesh contains zero non-degenerate triangles")
	}
	return out, nil
}

// DetectClearanceCollisions evaluates exact 3D clearance and triangle-mesh
// collisions across deflected control surfaces and static airframe OML meshes.
func DetectClearanceCollisions(bodies []ColliderBody, opts ClearanceOptions) (ClearanceReport, error) {
	if !isFinite(opts.MinSafeClearanceM) || opts.MinSafeClearanceM < 0 {
		return ClearanceReport{}, fmt.Errorf("controlmesh: invalid MinSafeClearanceM %g", opts.MinSafeClearanceM)
	}
	minSafe := opts.MinSafeClearanceM
	if minSafe == 0 {
		minSafe = 0.005 // 5 mm default engineering clearance threshold
	}

	if len(bodies) < 2 {
		return ClearanceReport{}, nil
	}

	type preppedBody struct {
		body ColliderBody
		tris []tri3
		pool *[]tri3
		bvh  *triBVH
		aabb math3d.BBox3
		obb  OBB3
		ign  map[string]bool
	}
	prepped := make([]preppedBody, len(bodies))
	defer func() {
		for i := range prepped {
			if prepped[i].bvh != nil {
				releaseTriBVH(prepped[i].bvh)
			}
			if p := prepped[i].pool; p != nil {
				if cap(prepped[i].tris) <= 65536 {
					*p = prepped[i].tris[:0]
					tri3SlicePool.Put(p)
				}
			}
		}
	}()
	for i, b := range bodies {
		if b.ID == "" {
			return ClearanceReport{}, fmt.Errorf("controlmesh: body at index %d has empty ID", i)
		}
		bufPtr := tri3SlicePool.Get().(*[]tri3)
		tris, err := extractTrianglesInto(b.Mesh, *bufPtr)
		if err != nil {
			*bufPtr = (*bufPtr)[:0]
			tri3SlicePool.Put(bufPtr)
			return ClearanceReport{}, fmt.Errorf("body %q: %w", b.ID, err)
		}
		obb := b.OBB
		if obb.HalfExtents.NormSq() == 0 {
			obb = ComputeMeshOBB(b.Mesh, math3d.Vec3{X: 1}, math3d.Vec3{Y: 1})
		}
		var ign map[string]bool
		if len(b.IgnoreIDs) > 0 {
			ign = make(map[string]bool, len(b.IgnoreIDs))
			for _, id := range b.IgnoreIDs {
				ign[id] = true
			}
		}
		prepped[i] = preppedBody{
			body: b,
			tris: tris,
			pool: bufPtr,
			aabb: b.Mesh.ComputeBBox(),
			obb:  obb,
			ign:  ign,
		}
	}

	rep := ClearanceReport{
		MinClearanceM: math.Inf(1),
	}

	for i := 0; i < len(prepped); i++ {
		for j := i + 1; j < len(prepped); j++ {
			ba, bb := prepped[i], prepped[j]
			// Skip static-vs-static pairs (e.g. fuselage vs wing root OML).
			if !ba.body.IsControlSurface && !bb.body.IsControlSurface {
				continue
			}
			if ba.ign[bb.body.ID] || bb.ign[ba.body.ID] {
				continue
			}
			rep.CheckedPairs++

			var bvhA, bvhB *triBVH
			if len(ba.tris) >= 64 && len(bb.tris) >= 64 {
				if prepped[i].bvh == nil {
					prepped[i].bvh = acquireTriBVH(ba.tris)
				}
				if prepped[j].bvh == nil {
					prepped[j].bvh = acquireTriBVH(bb.tris)
				}
				bvhA = prepped[i].bvh
				bvhB = prepped[j].bvh
			}
			pairRes := evaluatePairClearance(ba.body, ba.tris, bvhA, ba.aabb, ba.obb, bb.body, bb.tris, bvhB, bb.aabb, bb.obb, minSafe)
			rep.Pairs = append(rep.Pairs, pairRes)
			if pairRes.ClearanceM < rep.MinClearanceM {
				rep.MinClearanceM = pairRes.ClearanceM
				rep.MinPair = [2]string{pairRes.IDA, pairRes.IDB}
			}
			pairID := [2]string{pairRes.IDA, pairRes.IDB}
			if pairID[0] > pairID[1] {
				pairID[0], pairID[1] = pairID[1], pairID[0]
			}
			if pairRes.Colliding {
				rep.HasCollision = true
				rep.CollisionCount++
				rep.CollidingPairIDs = append(rep.CollidingPairIDs, pairID)
				rep.InterferingPairIDs = append(rep.InterferingPairIDs, pairID)
			} else if pairRes.MarginWarning {
				rep.WarningCount++
				rep.InterferingPairIDs = append(rep.InterferingPairIDs, pairID)
			}
			rep.HighlightSegments = append(rep.HighlightSegments, pairRes.HighlightSegments...)
			rep.HighlightTriangles = append(rep.HighlightTriangles, pairRes.HighlightTriangles...)
		}
	}

	if rep.CheckedPairs == 0 || math.IsInf(rep.MinClearanceM, 1) {
		rep.MinClearanceM = 0
	}
	sortPairs(rep.CollidingPairIDs)
	sortPairs(rep.InterferingPairIDs)
	return rep, nil
}

func sortPairs(pairs [][2]string) {
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i][0] != pairs[j][0] {
			return pairs[i][0] < pairs[j][0]
		}
		return pairs[i][1] < pairs[j][1]
	})
}

func aabbMinDistSqLowerBound(a, b math3d.BBox3) float64 {
	var dx, dy, dz float64
	if a.Max.X < b.Min.X {
		dx = b.Min.X - a.Max.X
	} else if b.Max.X < a.Min.X {
		dx = a.Min.X - b.Max.X
	}
	if a.Max.Y < b.Min.Y {
		dy = b.Min.Y - a.Max.Y
	} else if b.Max.Y < a.Min.Y {
		dy = a.Min.Y - b.Max.Y
	}
	if a.Max.Z < b.Min.Z {
		dz = b.Min.Z - a.Max.Z
	} else if b.Max.Z < a.Min.Z {
		dz = a.Min.Z - b.Max.Z
	}
	return dx*dx + dy*dy + dz*dz
}

func evaluatePairClearance(
	bodyA ColliderBody, trisA []tri3, bvhA *triBVH, aabbA math3d.BBox3, obbA OBB3,
	bodyB ColliderBody, trisB []tri3, bvhB *triBVH, aabbB math3d.BBox3, obbB OBB3,
	minSafe float64,
) PairClearance {
	res := PairClearance{
		IDA:   bodyA.ID,
		IDB:   bodyB.ID,
		NameA: bodyA.Name,
		NameB: bodyB.Name,
	}

	mayOverlapOBB := OBBIntersects(obbA, obbB, 1e-4)
	bestDistSq := math.Inf(1)
	var bestPA, bestPB math3d.Vec3

	// Pre-seed bestDistSq with the triangles closest to the opposing AABB so
	// subsequent BVH branch-and-bound pruning discards 95%+ of non-facing subtrees
	// with zero numerical drift.
	if len(trisA) > 0 && len(trisB) > 0 {
		seedA, minA := 0, aabbMinDistSqLowerBound(trisA[0].bbox, aabbB)
		for ia := 1; ia < len(trisA); ia++ {
			if d := aabbMinDistSqLowerBound(trisA[ia].bbox, aabbB); d < minA {
				minA = d
				seedA = ia
			}
		}
		seedB, minB := 0, aabbMinDistSqLowerBound(trisB[0].bbox, aabbA)
		for ib := 1; ib < len(trisB); ib++ {
			if d := aabbMinDistSqLowerBound(trisB[ib].bbox, aabbA); d < minB {
				minB = d
				seedB = ib
			}
		}
		bestPA, bestPB, bestDistSq = closestPointsTriTri(trisA[seedA], trisB[seedB])
	}

	if !mayOverlapOBB {
		if bvhA != nil && bvhB != nil && len(bvhA.nodes) > 0 && len(bvhB.nodes) > 0 {
			bvhMinDistTraversal(bvhA, trisA, 0, bvhB, trisB, 0, &bestDistSq, &bestPA, &bestPB)
		} else {
			candB := make([]int, 0, 32)
			for ib := range trisB {
				if aabbMinDistSqLowerBound(trisB[ib].bbox, aabbA) < bestDistSq {
					candB = append(candB, ib)
				}
			}
			for ia := range trisA {
				ta := trisA[ia]
				if aabbMinDistSqLowerBound(ta.bbox, aabbB) >= bestDistSq {
					continue
				}
				for _, ib := range candB {
					tb := trisB[ib]
					if aabbMinDistSqLowerBound(ta.bbox, tb.bbox) >= bestDistSq {
						continue
					}
					if triTriPlaneSeparates(ta, tb, bestDistSq) {
						continue
					}
					pa, pb, dSq := closestPointsTriTri(ta, tb)
					if dSq < bestDistSq {
						bestDistSq = dSq
						bestPA = pa
						bestPB = pb
					}
				}
			}
		}
	} else {
		var maxTriChordPen float64
		if bvhA != nil && bvhB != nil && len(bvhA.nodes) > 0 && len(bvhB.nodes) > 0 {
			st := bvhOverlapState{
				res:        &res,
				bestDistSq: &bestDistSq,
				bestPA:     &bestPA,
				bestPB:     &bestPB,
			}
			bvhOverlapTraversal(bvhA, trisA, 0, bvhB, trisB, 0, &st)
			maxTriChordPen = st.maxTriChordPen
		} else {
			var hitTriA map[int]bool
			var hitTriB map[int]bool
			candB := make([]int, 0, 32)
			for ib := range trisB {
				if aabbMinDistSqLowerBound(trisB[ib].bbox, aabbA) <= bestDistSq {
					candB = append(candB, ib)
				}
			}
			for ia := range trisA {
				ta := trisA[ia]
				if !res.Colliding && isFinite(bestDistSq) {
					if aabbMinDistSqLowerBound(ta.bbox, aabbB) > bestDistSq {
						continue
					}
				} else if res.Colliding && !ta.bbox.Intersects(aabbB) {
					continue
				}
				for _, ib := range candB {
					tb := trisB[ib]
					if ta.bbox.Intersects(tb.bbox) {
						if hit, seg, pen := triTriIntersection(ta, tb); hit {
							res.Colliding = true
							bestDistSq = 0
							if seg[0].Dist(seg[1]) > 1e-7 {
								res.HighlightSegments = append(res.HighlightSegments, seg)
								bestPA = seg[0]
								bestPB = seg[1]
							} else {
								bestPA = seg[0]
								bestPB = seg[0]
							}
							if pen > maxTriChordPen {
								maxTriChordPen = pen
							}
							if hitTriA == nil {
								hitTriA = make(map[int]bool)
								hitTriB = make(map[int]bool)
							}
							if !hitTriA[ia] {
								hitTriA[ia] = true
								res.HighlightTriangles = append(res.HighlightTriangles, [3]math3d.Vec3{ta.a, ta.b, ta.c})
							}
							if !hitTriB[ib] {
								hitTriB[ib] = true
								res.HighlightTriangles = append(res.HighlightTriangles, [3]math3d.Vec3{tb.a, tb.b, tb.c})
							}
							continue
						}
					}
					if res.Colliding {
						continue
					}
					if aabbMinDistSqLowerBound(ta.bbox, tb.bbox) >= bestDistSq {
						continue
					}
					if triTriPlaneSeparates(ta, tb, bestDistSq) {
						continue
					}
					pa, pb, dSq := closestPointsTriTri(ta, tb)
					if dSq < bestDistSq {
						bestDistSq = dSq
						bestPA = pa
						bestPB = pb
					}
				}
			}
		}

		// Check complete containment (one closed mesh wholly inside the other) and
		// measure signed vertex penetration depth when colliding.
		if !res.Colliding {
			if pointInsideClosedMesh(bodyA.Mesh.Vertices[0], trisB) || pointInsideClosedMesh(bodyB.Mesh.Vertices[0], trisA) {
				res.Colliding = true
			}
		}

		if res.Colliding {
			pen := maxVertexPenetrationDepth(bodyA.Mesh.Vertices, trisB)
			if penB := maxVertexPenetrationDepth(bodyB.Mesh.Vertices, trisA); penB > pen {
				pen = penB
			}
			if maxTriChordPen > pen {
				pen = maxTriChordPen
			}
			if pen < 1e-6 {
				pen = 1e-6
			}
			res.SurfaceDistanceM = 0
			res.PenetrationDepthM = pen
			res.ClearanceM = -pen
			res.ClosestA = bestPA
			res.ClosestB = bestPB
			return res
		}
	}

	dist := math.Sqrt(math.Max(0, bestDistSq))
	res.SurfaceDistanceM = dist
	res.ClearanceM = dist
	res.ClosestA = bestPA
	res.ClosestB = bestPB
	if dist < minSafe {
		res.MarginWarning = true
		res.HighlightSegments = append(res.HighlightSegments, [2]math3d.Vec3{bestPA, bestPB})
	}
	return res
}

// triTriIntersection tests whether 3D triangles t1 and t2 intersect and returns
// the 3D intersection segment plus a local penetration depth estimate.
func triTriIntersection(t1, t2 tri3) (bool, [2]math3d.Vec3, float64) {
	const planeEps = 1e-9
	d1a := t2.normal.Dot(t1.a.Sub(t2.a))
	d1b := t2.normal.Dot(t1.b.Sub(t2.a))
	d1c := t2.normal.Dot(t1.c.Sub(t2.a))
	if (d1a > planeEps && d1b > planeEps && d1c > planeEps) ||
		(d1a < -planeEps && d1b < -planeEps && d1c < -planeEps) {
		return false, [2]math3d.Vec3{}, 0
	}

	d2a := t1.normal.Dot(t2.a.Sub(t1.a))
	d2b := t1.normal.Dot(t2.b.Sub(t1.a))
	d2c := t1.normal.Dot(t2.c.Sub(t1.a))
	if (d2a > planeEps && d2b > planeEps && d2c > planeEps) ||
		(d2a < -planeEps && d2b < -planeEps && d2c < -planeEps) {
		return false, [2]math3d.Vec3{}, 0
	}

	var pts []math3d.Vec3
	var maxPen float64
	addPt := func(p math3d.Vec3, pen float64) {
		if pen > maxPen {
			maxPen = pen
		}
		for _, q := range pts {
			if p.Sub(q).NormSq() < 1e-14 {
				return
			}
		}
		pts = append(pts, p)
	}

	edges1 := [3][2]math3d.Vec3{{t1.a, t1.b}, {t1.b, t1.c}, {t1.c, t1.a}}
	for _, e := range edges1 {
		if hit, p, pen := segPierceTri(e[0], e[1], t2); hit {
			addPt(p, pen)
		}
	}
	edges2 := [3][2]math3d.Vec3{{t2.a, t2.b}, {t2.b, t2.c}, {t2.c, t2.a}}
	for _, e := range edges2 {
		if hit, p, pen := segPierceTri(e[0], e[1], t1); hit {
			addPt(p, pen)
		}
	}

	if len(pts) >= 2 {
		// Pick the two farthest pierce points along the intersection segment.
		bestI, bestJ := 0, 1
		bestD2 := -1.0
		for i := 0; i < len(pts); i++ {
			for j := i + 1; j < len(pts); j++ {
				if d2 := pts[i].Sub(pts[j]).NormSq(); d2 > bestD2 {
					bestD2 = d2
					bestI, bestJ = i, j
				}
			}
		}
		return true, [2]math3d.Vec3{pts[bestI], pts[bestJ]}, maxPen
	}
	if len(pts) == 1 {
		return true, [2]math3d.Vec3{pts[0], pts[0]}, maxPen
	}

	// Coplanar overlap fallback: check whether minimum triangle-triangle distance is ~0.
	if math.Abs(d1a) <= planeEps && math.Abs(d1b) <= planeEps && math.Abs(d1c) <= planeEps {
		pa, pb, dSq := closestPointsTriTri(t1, t2)
		if dSq <= 1e-14 {
			return true, [2]math3d.Vec3{pa, pb}, 1e-5
		}
	}
	return false, [2]math3d.Vec3{}, 0
}

// segPierceTri checks whether segment [p0, p1] intersects triangle tr, returning
// the intersection point and perpendicular penetration depth of the shallower endpoint.
func segPierceTri(p0, p1 math3d.Vec3, tr tri3) (bool, math3d.Vec3, float64) {
	d0 := tr.normal.Dot(p0.Sub(tr.a))
	d1 := tr.normal.Dot(p1.Sub(tr.a))
	const eps = 1e-10
	if (d0 > eps && d1 > eps) || (d0 < -eps && d1 < -eps) {
		return false, math3d.Vec3{}, 0
	}
	denom := d0 - d1
	if math.Abs(denom) < 1e-14 {
		return false, math3d.Vec3{}, 0
	}
	t := d0 / denom
	if t < -1e-9 || t > 1.0+1e-9 {
		return false, math3d.Vec3{}, 0
	}
	t = clamp(t, 0, 1)
	p := p0.Lerp(p1, t)
	if pointInTri3D(p, tr, 1e-8) {
		pen := math.Min(math.Abs(d0), math.Abs(d1))
		return true, p, pen
	}
	return false, math3d.Vec3{}, 0
}

func pointInTri3D(p math3d.Vec3, tr tri3, tol float64) bool {
	cp := closestPointOnTri(p, tr.a, tr.b, tr.c)
	return p.Sub(cp).NormSq() <= tol*tol
}

// closestPointsTriTri computes the exact closest pair of points (pa on t1, pb on t2)
// and squared Euclidean distance between two non-intersecting 3D triangles.
func closestPointsTriTri(t1, t2 tri3) (pa, pb math3d.Vec3, distSq float64) {
	distSq = math.Inf(1)
	update := func(a, b math3d.Vec3) {
		d2 := a.Sub(b).NormSq()
		if d2 < distSq {
			distSq = d2
			pa = a
			pb = b
		}
	}

	// 1. 9 edge-to-edge closest point pairs.
	e1 := [3][2]math3d.Vec3{{t1.a, t1.b}, {t1.b, t1.c}, {t1.c, t1.a}}
	e2 := [3][2]math3d.Vec3{{t2.a, t2.b}, {t2.b, t2.c}, {t2.c, t2.a}}
	for _, s1 := range e1 {
		for _, s2 := range e2 {
			c1, c2 := closestPointsSegSeg(s1[0], s1[1], s2[0], s2[1])
			update(c1, c2)
		}
	}

	// 2. Vertices of t1 projected onto t2.
	for _, v := range [3]math3d.Vec3{t1.a, t1.b, t1.c} {
		update(v, closestPointOnTri(v, t2.a, t2.b, t2.c))
	}

	// 3. Vertices of t2 projected onto t1.
	for _, v := range [3]math3d.Vec3{t2.a, t2.b, t2.c} {
		update(closestPointOnTri(v, t1.a, t1.b, t1.c), v)
	}
	return pa, pb, distSq
}

// closestPointOnTri computes the exact closest point on triangle (a, b, c) to p
// via Voronoi feature-region barycentric projection.
func closestPointOnTri(p, a, b, c math3d.Vec3) math3d.Vec3 {
	ab := b.Sub(a)
	ac := c.Sub(a)
	ap := p.Sub(a)
	d1 := ab.Dot(ap)
	d2 := ac.Dot(ap)
	if d1 <= 0 && d2 <= 0 {
		return a
	}

	bp := p.Sub(b)
	d3 := ab.Dot(bp)
	d4 := ac.Dot(bp)
	if d3 >= 0 && d4 <= d3 {
		return b
	}

	vc := d1*d4 - d3*d2
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		v := d1 / (d1 - d3)
		return a.Add(ab.Scale(v))
	}

	cp := p.Sub(c)
	d5 := ab.Dot(cp)
	d6 := ac.Dot(cp)
	if d6 >= 0 && d5 <= d6 {
		return c
	}

	vb := d5*d2 - d1*d6
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		w := d2 / (d2 - d6)
		return a.Add(ac.Scale(w))
	}

	va := d3*d6 - d5*d4
	if va <= 0 && (d4-d3) >= 0 && (d5-d6) >= 0 {
		w := (d4 - d3) / ((d4 - d3) + (d5 - d6))
		return b.Add(c.Sub(b).Scale(w))
	}

	denom := va + vb + vc
	if math.Abs(denom) < 1e-20 {
		return a
	}
	inv := 1.0 / denom
	v := vb * inv
	w := vc * inv
	return a.Add(ab.Scale(v)).Add(ac.Scale(w))
}

// closestPointsSegSeg returns the closest points (c1 on [p1,q1], c2 on [p2,q2]).
func closestPointsSegSeg(p1, q1, p2, q2 math3d.Vec3) (math3d.Vec3, math3d.Vec3) {
	const eps = 1e-14
	d1 := q1.Sub(p1)
	d2 := q2.Sub(p2)
	r := p1.Sub(p2)
	a := d1.NormSq()
	e := d2.NormSq()
	f := d2.Dot(r)

	if a <= eps && e <= eps {
		return p1, p2
	}
	var s, t float64
	if a <= eps {
		s = 0
		t = clamp(f/e, 0, 1)
	} else {
		c := d1.Dot(r)
		if e <= eps {
			t = 0
			s = clamp(-c/a, 0, 1)
		} else {
			b := d1.Dot(d2)
			denom := a*e - b*b
			if denom > eps {
				s = clamp((b*f-c*e)/denom, 0, 1)
			} else {
				s = 0
			}
			t = (b*s + f) / e
			if t < 0 {
				t = 0
				s = clamp(-c/a, 0, 1)
			} else if t > 1 {
				t = 1
				s = clamp((b-c)/a, 0, 1)
			}
		}
	}
	return p1.Add(d1.Scale(s)), p2.Add(d2.Scale(t))
}

// pointInsideClosedMesh evaluates the 3D solid-angle generalized winding number
// (Van Oosterom & Strackee formula) of closed surface tris around query point p.
// Any point strictly inside an outward-CCW closed mesh has winding number ~ 1.0.
func pointInsideClosedMesh(p math3d.Vec3, tris []tri3) bool {
	var omega float64
	for _, tr := range tris {
		ra := tr.a.Sub(p)
		rb := tr.b.Sub(p)
		rc := tr.c.Sub(p)
		la := ra.Norm()
		lb := rb.Norm()
		lc := rc.Norm()
		if la < 1e-9 || lb < 1e-9 || lc < 1e-9 {
			return false
		}
		num := ra.Dot(rb.Cross(rc))
		den := la*lb*lc + ra.Dot(rb)*lc + rb.Dot(rc)*la + rc.Dot(ra)*lb
		omega += 2.0 * math.Atan2(num, den)
	}
	winding := math.Abs(omega) / (4.0 * math.Pi)
	return winding > 0.5
}

func maxVertexPenetrationDepth(verts []math3d.Vec3, otherTris []tri3) float64 {
	var maxDepth float64
	for _, v := range verts {
		if !pointInsideClosedMesh(v, otherTris) {
			continue
		}
		minDistSq := math.Inf(1)
		for _, tr := range otherTris {
			cp := closestPointOnTri(v, tr.a, tr.b, tr.c)
			if d2 := v.Sub(cp).NormSq(); d2 < minDistSq {
				minDistSq = d2
			}
		}
		if d := math.Sqrt(minDistSq); d > maxDepth {
			maxDepth = d
		}
	}
	return maxDepth
}
