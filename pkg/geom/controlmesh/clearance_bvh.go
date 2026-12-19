package controlmesh

import (
	"sync"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const bvhLeafSize = 8

type triBVHNode struct {
	bbox  math3d.BBox3
	left  int32
	right int32
	start int32
	count int32
}

type triBVH struct {
	nodes []triBVHNode
	order []int32
}

var triBVHPool = sync.Pool{
	New: func() any {
		return &triBVH{
			nodes: make([]triBVHNode, 0, 128),
			order: make([]int32, 0, 512),
		}
	},
}

func acquireTriBVH(tris []tri3) *triBVH {
	b := triBVHPool.Get().(*triBVH)
	b.build(tris)
	return b
}

func releaseTriBVH(b *triBVH) {
	if b == nil {
		return
	}
	if cap(b.order) <= 65536 && cap(b.nodes) <= 32768 {
		b.nodes = b.nodes[:0]
		b.order = b.order[:0]
		triBVHPool.Put(b)
	}
}

func (b *triBVH) build(tris []tri3) {
	n := len(tris)
	b.nodes = b.nodes[:0]
	if cap(b.order) < n {
		b.order = make([]int32, n)
	} else {
		b.order = b.order[:n]
	}
	for i := 0; i < n; i++ {
		b.order[i] = int32(i)
	}
	if n == 0 {
		return
	}
	b.buildNode(tris, 0, n)
}

func (b *triBVH) buildNode(tris []tri3, start, end int) int32 {
	idx := int32(len(b.nodes))
	b.nodes = append(b.nodes, triBVHNode{})

	bb := math3d.EmptyBBox3()
	cMin := math3d.Vec3{X: 1e300, Y: 1e300, Z: 1e300}
	cMax := math3d.Vec3{X: -1e300, Y: -1e300, Z: -1e300}
	for i := start; i < end; i++ {
		tb := tris[b.order[i]].bbox
		bb.Expand(tb.Min)
		bb.Expand(tb.Max)
		cx := 0.5 * (tb.Min.X + tb.Max.X)
		cy := 0.5 * (tb.Min.Y + tb.Max.Y)
		cz := 0.5 * (tb.Min.Z + tb.Max.Z)
		if cx < cMin.X {
			cMin.X = cx
		}
		if cx > cMax.X {
			cMax.X = cx
		}
		if cy < cMin.Y {
			cMin.Y = cy
		}
		if cy > cMax.Y {
			cMax.Y = cy
		}
		if cz < cMin.Z {
			cMin.Z = cz
		}
		if cz > cMax.Z {
			cMax.Z = cz
		}
	}

	count := end - start
	if count <= bvhLeafSize {
		b.nodes[idx] = triBVHNode{
			bbox:  bb,
			left:  -1,
			right: -1,
			start: int32(start),
			count: int32(count),
		}
		return idx
	}

	ex := cMax.X - cMin.X
	ey := cMax.Y - cMin.Y
	ez := cMax.Z - cMin.Z
	axis := 0
	maxExt := ex
	if ey > maxExt {
		axis = 1
		maxExt = ey
	}
	if ez > maxExt {
		axis = 2
		maxExt = ez
	}
	if maxExt < 1e-12 {
		mid := start + count/2
		left := b.buildNode(tris, start, mid)
		right := b.buildNode(tris, mid, end)
		b.nodes[idx] = triBVHNode{bbox: bb, left: left, right: right}
		return idx
	}

	var splitVal float64
	switch axis {
	case 0:
		splitVal = 0.5 * (cMin.X + cMax.X)
	case 1:
		splitVal = 0.5 * (cMin.Y + cMax.Y)
	default:
		splitVal = 0.5 * (cMin.Z + cMax.Z)
	}

	mid := start
	for i := start; i < end; i++ {
		tb := tris[b.order[i]].bbox
		var c float64
		switch axis {
		case 0:
			c = 0.5 * (tb.Min.X + tb.Max.X)
		case 1:
			c = 0.5 * (tb.Min.Y + tb.Max.Y)
		default:
			c = 0.5 * (tb.Min.Z + tb.Max.Z)
		}
		if c < splitVal {
			b.order[i], b.order[mid] = b.order[mid], b.order[i]
			mid++
		}
	}
	if mid == start || mid == end {
		mid = start + count/2
	}

	left := b.buildNode(tris, start, mid)
	right := b.buildNode(tris, mid, end)
	b.nodes[idx] = triBVHNode{bbox: bb, left: left, right: right}
	return idx
}

func bboxExtentSq(bb math3d.BBox3) float64 {
	dx := bb.Max.X - bb.Min.X
	dy := bb.Max.Y - bb.Min.Y
	dz := bb.Max.Z - bb.Min.Z
	return dx*dx + dy*dy + dz*dz
}

// triTriPlaneSeparates returns true if a separating plane (either triangle's
// face plane) proves the squared Euclidean distance between t1 and t2 is >= limitSq.
func triTriPlaneSeparates(t1, t2 tri3, limitSq float64) bool {
	// Check t1 vertices against t2's plane (t2.normal is unit-length).
	d0 := t2.normal.Dot(t1.a.Sub(t2.a))
	d1 := t2.normal.Dot(t1.b.Sub(t2.a))
	d2 := t2.normal.Dot(t1.c.Sub(t2.a))
	if d0 > 0 && d1 > 0 && d2 > 0 {
		m := d0
		if d1 < m {
			m = d1
		}
		if d2 < m {
			m = d2
		}
		if m*m >= limitSq {
			return true
		}
	} else if d0 < 0 && d1 < 0 && d2 < 0 {
		m := d0
		if d1 > m {
			m = d1
		}
		if d2 > m {
			m = d2
		}
		if m*m >= limitSq {
			return true
		}
	}

	// Check t2 vertices against t1's plane (t1.normal is unit-length).
	e0 := t1.normal.Dot(t2.a.Sub(t1.a))
	e1 := t1.normal.Dot(t2.b.Sub(t1.a))
	e2 := t1.normal.Dot(t2.c.Sub(t1.a))
	if e0 > 0 && e1 > 0 && e2 > 0 {
		m := e0
		if e1 < m {
			m = e1
		}
		if e2 < m {
			m = e2
		}
		if m*m >= limitSq {
			return true
		}
	} else if e0 < 0 && e1 < 0 && e2 < 0 {
		m := e0
		if e1 > m {
			m = e1
		}
		if e2 > m {
			m = e2
		}
		if m*m >= limitSq {
			return true
		}
	}
	return false
}

func bvhMinDistTraversal(
	bvhA *triBVH, trisA []tri3, idxA int32,
	bvhB *triBVH, trisB []tri3, idxB int32,
	bestDistSq *float64, bestPA, bestPB *math3d.Vec3,
) {
	na := bvhA.nodes[idxA]
	nb := bvhB.nodes[idxB]
	if aabbMinDistSqLowerBound(na.bbox, nb.bbox) >= *bestDistSq {
		return
	}

	leafA := na.count > 0
	leafB := nb.count > 0
	if leafA && leafB {
		endA := na.start + na.count
		endB := nb.start + nb.count
		for i := na.start; i < endA; i++ {
			ta := trisA[bvhA.order[i]]
			if aabbMinDistSqLowerBound(ta.bbox, nb.bbox) >= *bestDistSq {
				continue
			}
			for j := nb.start; j < endB; j++ {
				tb := trisB[bvhB.order[j]]
				if aabbMinDistSqLowerBound(ta.bbox, tb.bbox) >= *bestDistSq {
					continue
				}
				if triTriPlaneSeparates(ta, tb, *bestDistSq) {
					continue
				}
				pa, pb, dSq := closestPointsTriTri(ta, tb)
				if dSq < *bestDistSq {
					*bestDistSq = dSq
					*bestPA = pa
					*bestPB = pb
				}
			}
		}
		return
	}

	descendA := !leafA && (leafB || bboxExtentSq(na.bbox) >= bboxExtentSq(nb.bbox))
	if descendA {
		dL := aabbMinDistSqLowerBound(bvhA.nodes[na.left].bbox, nb.bbox)
		dR := aabbMinDistSqLowerBound(bvhA.nodes[na.right].bbox, nb.bbox)
		if dL <= dR {
			if dL < *bestDistSq {
				bvhMinDistTraversal(bvhA, trisA, na.left, bvhB, trisB, idxB, bestDistSq, bestPA, bestPB)
			}
			if dR < *bestDistSq {
				bvhMinDistTraversal(bvhA, trisA, na.right, bvhB, trisB, idxB, bestDistSq, bestPA, bestPB)
			}
		} else {
			if dR < *bestDistSq {
				bvhMinDistTraversal(bvhA, trisA, na.right, bvhB, trisB, idxB, bestDistSq, bestPA, bestPB)
			}
			if dL < *bestDistSq {
				bvhMinDistTraversal(bvhA, trisA, na.left, bvhB, trisB, idxB, bestDistSq, bestPA, bestPB)
			}
		}
	} else {
		dL := aabbMinDistSqLowerBound(na.bbox, bvhB.nodes[nb.left].bbox)
		dR := aabbMinDistSqLowerBound(na.bbox, bvhB.nodes[nb.right].bbox)
		if dL <= dR {
			if dL < *bestDistSq {
				bvhMinDistTraversal(bvhA, trisA, idxA, bvhB, trisB, nb.left, bestDistSq, bestPA, bestPB)
			}
			if dR < *bestDistSq {
				bvhMinDistTraversal(bvhA, trisA, idxA, bvhB, trisB, nb.right, bestDistSq, bestPA, bestPB)
			}
		} else {
			if dR < *bestDistSq {
				bvhMinDistTraversal(bvhA, trisA, idxA, bvhB, trisB, nb.right, bestDistSq, bestPA, bestPB)
			}
			if dL < *bestDistSq {
				bvhMinDistTraversal(bvhA, trisA, idxA, bvhB, trisB, nb.left, bestDistSq, bestPA, bestPB)
			}
		}
	}
}

type bvhOverlapState struct {
	res            *PairClearance
	bestDistSq     *float64
	bestPA, bestPB *math3d.Vec3
	hitTriA        map[int]bool
	hitTriB        map[int]bool
	maxTriChordPen float64
}

func bvhOverlapTraversal(
	bvhA *triBVH, trisA []tri3, idxA int32,
	bvhB *triBVH, trisB []tri3, idxB int32,
	st *bvhOverlapState,
) {
	na := bvhA.nodes[idxA]
	nb := bvhB.nodes[idxB]
	if st.res.Colliding {
		if !na.bbox.Intersects(nb.bbox) {
			return
		}
	} else if aabbMinDistSqLowerBound(na.bbox, nb.bbox) > *st.bestDistSq {
		return
	}

	leafA := na.count > 0
	leafB := nb.count > 0
	if leafA && leafB {
		endA := na.start + na.count
		endB := nb.start + nb.count
		for i := na.start; i < endA; i++ {
			ia := int(bvhA.order[i])
			ta := trisA[ia]
			if st.res.Colliding {
				if !ta.bbox.Intersects(nb.bbox) {
					continue
				}
			} else if aabbMinDistSqLowerBound(ta.bbox, nb.bbox) > *st.bestDistSq {
				continue
			}
			for j := nb.start; j < endB; j++ {
				ib := int(bvhB.order[j])
				tb := trisB[ib]
				if ta.bbox.Intersects(tb.bbox) {
					if hit, seg, pen := triTriIntersection(ta, tb); hit {
						st.res.Colliding = true
						*st.bestDistSq = 0
						if seg[0].Dist(seg[1]) > 1e-7 {
							st.res.HighlightSegments = append(st.res.HighlightSegments, seg)
							*st.bestPA = seg[0]
							*st.bestPB = seg[1]
						} else {
							*st.bestPA = seg[0]
							*st.bestPB = seg[0]
						}
						if pen > st.maxTriChordPen {
							st.maxTriChordPen = pen
						}
						if st.hitTriA == nil {
							st.hitTriA = make(map[int]bool)
							st.hitTriB = make(map[int]bool)
						}
						if !st.hitTriA[ia] {
							st.hitTriA[ia] = true
							st.res.HighlightTriangles = append(st.res.HighlightTriangles, [3]math3d.Vec3{ta.a, ta.b, ta.c})
						}
						if !st.hitTriB[ib] {
							st.hitTriB[ib] = true
							st.res.HighlightTriangles = append(st.res.HighlightTriangles, [3]math3d.Vec3{tb.a, tb.b, tb.c})
						}
						continue
					}
				}
				if st.res.Colliding {
					continue
				}
				if aabbMinDistSqLowerBound(ta.bbox, tb.bbox) >= *st.bestDistSq {
					continue
				}
				if triTriPlaneSeparates(ta, tb, *st.bestDistSq) {
					continue
				}
				pa, pb, dSq := closestPointsTriTri(ta, tb)
				if dSq < *st.bestDistSq {
					*st.bestDistSq = dSq
					*st.bestPA = pa
					*st.bestPB = pb
				}
			}
		}
		return
	}

	descendA := !leafA && (leafB || bboxExtentSq(na.bbox) >= bboxExtentSq(nb.bbox))
	if descendA {
		dL := aabbMinDistSqLowerBound(bvhA.nodes[na.left].bbox, nb.bbox)
		dR := aabbMinDistSqLowerBound(bvhA.nodes[na.right].bbox, nb.bbox)
		if dL <= dR {
			bvhOverlapTraversal(bvhA, trisA, na.left, bvhB, trisB, idxB, st)
			bvhOverlapTraversal(bvhA, trisA, na.right, bvhB, trisB, idxB, st)
		} else {
			bvhOverlapTraversal(bvhA, trisA, na.right, bvhB, trisB, idxB, st)
			bvhOverlapTraversal(bvhA, trisA, na.left, bvhB, trisB, idxB, st)
		}
	} else {
		dL := aabbMinDistSqLowerBound(na.bbox, bvhB.nodes[nb.left].bbox)
		dR := aabbMinDistSqLowerBound(na.bbox, bvhB.nodes[nb.right].bbox)
		if dL <= dR {
			bvhOverlapTraversal(bvhA, trisA, idxA, bvhB, trisB, nb.left, st)
			bvhOverlapTraversal(bvhA, trisA, idxA, bvhB, trisB, nb.right, st)
		} else {
			bvhOverlapTraversal(bvhA, trisA, idxA, bvhB, trisB, nb.right, st)
			bvhOverlapTraversal(bvhA, trisA, idxA, bvhB, trisB, nb.left, st)
		}
	}
}
