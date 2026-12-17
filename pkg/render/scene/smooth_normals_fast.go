package scene

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

const defaultSmoothCreaseAngleDeg = 28.0

type fastSmoothVertKey struct {
	comp uint32
	x    int32
	y    int32
	z    int32
}

type fastSmoothSlot struct {
	key     fastSmoothVertKey
	idPlus1 uint32
	gen     uint32
}

type fastTriNormalData struct {
	ux, uy, uz float64
	wx, wy, wz float64
	degen      bool
}

type fastQuantizedTriKeys struct {
	k0, k1, k2 fastSmoothVertKey
	h0, h1, h2 uint32
	valid      bool
}

type smoothNormalsScratch struct {
	tris      []fastTriNormalData
	qkeys     []fastQuantizedTriKeys
	cornerVID []uint32
	next      []int32
	head      []int32
	slots     []fastSmoothSlot
	seenVert  []bool
	gen       uint32
}

var smoothNormalsPool = sync.Pool{
	New: func() any {
		return &smoothNormalsScratch{}
	},
}

func hashFastSmoothKey(k fastSmoothVertKey) uint32 {
	h := k.comp * 0x9e3779b1
	h ^= uint32(k.x) * 0x85ebca6b
	h = (h << 13) | (h >> 19)
	h ^= uint32(k.y) * 0xc2b2ae35
	h = (h << 15) | (h >> 17)
	h ^= uint32(k.z) * 0x27d4eb2f
	h ^= h >> 16
	return h
}

func quantizeCoordFast(v float32) int32 {
	f := float64(v)
	if f > -2e5 && f < 2e5 {
		x := f * 1e4
		if x >= 0 {
			return int32(x + 0.5)
		}
		return int32(x - 0.5)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	if f >= 2e5 {
		return math.MaxInt32
	}
	return math.MinInt32
}

func fallbackTriNormalFast(normals []float32, vIdx uint32) (float64, float64, float64) {
	base := int(vIdx) * 3
	if base >= 0 && base+2 < len(normals) {
		nx, ny, nz := float64(normals[base]), float64(normals[base+1]), float64(normals[base+2])
		l := math.Sqrt(nx*nx + ny*ny + nz*nz)
		if l > 1e-12 && !math.IsNaN(l) && !math.IsInf(l, 0) {
			inv := 1.0 / l
			return nx * inv, ny * inv, nz * inv
		}
	}
	return 0, 0, 1
}

func (s *smoothNormalsScratch) resetTable(estVerts int) {
	size := 64
	need := estVerts * 2
	for size < need {
		size <<= 1
	}
	if cap(s.slots) < size {
		s.slots = make([]fastSmoothSlot, size)
		s.gen = 1
	} else {
		s.slots = s.slots[:size]
		s.gen++
		if s.gen == 0 {
			clear(s.slots)
			s.gen = 1
		}
	}
	if cap(s.head) < estVerts {
		s.head = make([]int32, 0, estVerts)
	} else {
		s.head = s.head[:0]
	}
}

func (s *smoothNormalsScratch) growTable() {
	old := s.slots
	gen := s.gen
	newSlots := make([]fastSmoothSlot, len(old)*2)
	mask := uint32(len(newSlots) - 1)
	for i := range old {
		if old[i].gen != gen {
			continue
		}
		p := hashFastSmoothKey(old[i].key) & mask
		for newSlots[p].gen == gen {
			p = (p + 1) & mask
		}
		newSlots[p] = old[i]
	}
	s.slots = newSlots
}

func (s *smoothNormalsScratch) internHashed(k fastSmoothVertKey, h uint32) uint32 {
	slots := s.slots
	gen := s.gen
	mask := uint32(len(slots) - 1)
	p := h & mask
	for {
		slot := &slots[p]
		if slot.gen != gen {
			id := uint32(len(s.head))
			slot.key = k
			slot.idPlus1 = id + 1
			slot.gen = gen
			s.head = append(s.head, 0)
			if len(s.head)*10 >= len(slots)*7 {
				s.growTable()
			}
			return id
		}
		if slot.key == k {
			return slot.idPlus1 - 1
		}
		p = (p + 1) & mask
	}
}

func (s *smoothNormalsScratch) intern(k fastSmoothVertKey) uint32 {
	return s.internHashed(k, hashFastSmoothKey(k))
}

// recalcSmoothNormalsFast computes area-weighted auto-smooth vertex normals
// bit-identically to gjscene.RecalcSmoothNormals while pooling scratch tables
// and parallelizing the per-corner accumulation pass for large meshes.
func recalcSmoothNormalsFast(m *MeshBuffer, creaseAngleDeg float64) {
	if m == nil {
		return
	}
	if creaseAngleDeg <= 0 {
		creaseAngleDeg = defaultSmoothCreaseAngleDeg
	}
	computeSmoothNormalsFast(m, creaseAngleDeg)
}

func computeSmoothNormalsFast(m *MeshBuffer, creaseAngleDeg float64) {
	if m == nil {
		return
	}
	triCount := m.TriangleCount()
	if triCount == 0 {
		m.SmoothNormals = nil
		return
	}

	if math.IsNaN(creaseAngleDeg) || creaseAngleDeg < 0 {
		creaseAngleDeg = 0
	} else if creaseAngleDeg > 180 {
		creaseAngleDeg = 180
	}
	cosCrease := math.Cos(creaseAngleDeg * math.Pi / 180.0)

	pos := m.Positions
	indices := m.Indices
	compIDs := m.ComponentID
	normals := m.Normals
	nPos := len(pos)
	nVerts := nPos / 3
	nCorners := triCount * 3

	sc := smoothNormalsPool.Get().(*smoothNormalsScratch)
	defer func() {
		// Avoid retaining huge buffers indefinitely (>4M slots).
		if cap(sc.slots) <= 4<<20 {
			smoothNormalsPool.Put(sc)
		}
	}()

	if cap(sc.tris) < triCount {
		sc.tris = make([]fastTriNormalData, triCount)
	} else {
		sc.tris = sc.tris[:triCount]
	}
	if cap(sc.cornerVID) < nCorners {
		sc.cornerVID = make([]uint32, nCorners)
	} else {
		sc.cornerVID = sc.cornerVID[:nCorners]
	}
	if cap(sc.next) < nCorners {
		sc.next = make([]int32, nCorners)
	} else {
		sc.next = sc.next[:nCorners]
	}

	estVerts := triCount
	if estVerts < 16 {
		estVerts = 16
	}
	sc.resetTable(estVerts)

	// Fast path: most scene meshes have sequential unique indices (0, 1, 2, ...).
	// Only allocate/touch seenVert if an index deviates from identity order.
	canUpdateFlat := len(normals) == nPos && nVerts > 0
	identityIndices := canUpdateFlat && nVerts >= nCorners
	var seenVert []bool

	tris := sc.tris
	cornerVID := sc.cornerVID
	next := sc.next
	nComp := len(compIDs)

	// Parallelize per-triangle face normal computation and vertex-key quantization
	// for large meshes; table interning remains deterministic and sequential.
	type quantizedTriKeys struct {
		k0, k1, k2 fastSmoothVertKey
		valid      bool
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}

	if triCount >= 4096 && workers > 1 && identityIndices {
		// Verify identity indices and compute face normals + quantized keys in parallel.
		if cap(sc.qkeys) < triCount {
			sc.qkeys = make([]fastQuantizedTriKeys, triCount)
		} else {
			sc.qkeys = sc.qkeys[:triCount]
		}
		qkeys := sc.qkeys
		var nonIdentity int32
		chunk := (triCount + workers - 1) / workers
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			lo := w * chunk
			if lo >= triCount {
				break
			}
			hi := lo + chunk
			if hi > triCount {
				hi = triCount
			}
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				localNonID := false
				for t := a; t < b; t++ {
					t3 := t * 3
					i0, i1, i2 := indices[t3], indices[t3+1], indices[t3+2]
					if i0 != uint32(t3) || i1 != uint32(t3+1) || i2 != uint32(t3+2) {
						localNonID = true
					}
					b0, b1, b2 := int(i0)*3, int(i1)*3, int(i2)*3
					if b0+2 >= nPos || b1+2 >= nPos || b2+2 >= nPos {
						ux, uy, uz := fallbackTriNormalFast(normals, i0)
						tris[t] = fastTriNormalData{ux: ux, uy: uy, uz: uz, degen: true}
						qkeys[t].valid = false
						continue
					}
					p0x, p0y, p0z := float64(pos[b0]), float64(pos[b0+1]), float64(pos[b0+2])
					p1x, p1y, p1z := float64(pos[b1]), float64(pos[b1+1]), float64(pos[b1+2])
					p2x, p2y, p2z := float64(pos[b2]), float64(pos[b2+1]), float64(pos[b2+2])
					e1x, e1y, e1z := p1x-p0x, p1y-p0y, p1z-p0z
					e2x, e2y, e2z := p2x-p0x, p2y-p0y, p2z-p0z
					cx := e1y*e2z - e1z*e2y
					cy := e1z*e2x - e1x*e2z
					cz := e1x*e2y - e1y*e2x
					cLen := math.Sqrt(cx*cx + cy*cy + cz*cz)
					if cLen > 1e-12 && !math.IsInf(cLen, 0) {
						invLen := 1.0 / cLen
						tris[t] = fastTriNormalData{
							ux: cx * invLen, uy: cy * invLen, uz: cz * invLen,
							wx: cx, wy: cy, wz: cz,
						}
					} else {
						ux, uy, uz := fallbackTriNormalFast(normals, i0)
						tris[t] = fastTriNormalData{ux: ux, uy: uy, uz: uz, degen: true}
					}
					var comp uint32
					if t < nComp {
						comp = compIDs[t]
					}
					k0 := fastSmoothVertKey{comp: comp, x: quantizeCoordFast(pos[b0]), y: quantizeCoordFast(pos[b0+1]), z: quantizeCoordFast(pos[b0+2])}
					k1 := fastSmoothVertKey{comp: comp, x: quantizeCoordFast(pos[b1]), y: quantizeCoordFast(pos[b1+1]), z: quantizeCoordFast(pos[b1+2])}
					k2 := fastSmoothVertKey{comp: comp, x: quantizeCoordFast(pos[b2]), y: quantizeCoordFast(pos[b2+1]), z: quantizeCoordFast(pos[b2+2])}
					qkeys[t] = fastQuantizedTriKeys{
						k0: k0, k1: k1, k2: k2,
						h0: hashFastSmoothKey(k0), h1: hashFastSmoothKey(k1), h2: hashFastSmoothKey(k2),
						valid: true,
					}
				}
				if localNonID {
					atomic.StoreInt32(&nonIdentity, 1)
				}
			}(lo, hi)
		}
		wg.Wait()

		if nonIdentity != 0 {
			identityIndices = false
			if cap(sc.seenVert) < nVerts {
				sc.seenVert = make([]bool, nVerts)
			} else {
				sc.seenVert = sc.seenVert[:nVerts]
				clear(sc.seenVert)
			}
			seenVert = sc.seenVert
			for c := 0; c < nCorners; c++ {
				vi := indices[c]
				if int(vi) >= nVerts || seenVert[vi] {
					canUpdateFlat = false
					break
				}
				seenVert[vi] = true
			}
		}

		for t := 0; t < triCount; t++ {
			qk := &qkeys[t]
			if !qk.valid {
				continue
			}
			t3 := t * 3
			vid0 := sc.internHashed(qk.k0, qk.h0)
			cornerVID[t3] = vid0
			next[t3] = sc.head[vid0]
			sc.head[vid0] = int32(t3 + 1)

			vid1 := sc.internHashed(qk.k1, qk.h1)
			cornerVID[t3+1] = vid1
			next[t3+1] = sc.head[vid1]
			sc.head[vid1] = int32(t3 + 2)

			vid2 := sc.internHashed(qk.k2, qk.h2)
			cornerVID[t3+2] = vid2
			next[t3+2] = sc.head[vid2]
			sc.head[vid2] = int32(t3 + 3)
		}
		_ = quantizedTriKeys{}
	} else {
		for t := 0; t < triCount; t++ {
			t3 := t * 3
			i0, i1, i2 := indices[t3], indices[t3+1], indices[t3+2]
			var comp uint32
			if t < nComp {
				comp = compIDs[t]
			}

			if canUpdateFlat {
				if identityIndices {
					if i0 != uint32(t3) || i1 != uint32(t3+1) || i2 != uint32(t3+2) {
						identityIndices = false
						if cap(sc.seenVert) < nVerts {
							sc.seenVert = make([]bool, nVerts)
						} else {
							sc.seenVert = sc.seenVert[:nVerts]
							clear(sc.seenVert)
						}
						seenVert = sc.seenVert
						for prev := 0; prev < t3; prev++ {
							seenVert[prev] = true
						}
					}
				}
				if !identityIndices {
					if seenVert == nil {
						if cap(sc.seenVert) < nVerts {
							sc.seenVert = make([]bool, nVerts)
						} else {
							sc.seenVert = sc.seenVert[:nVerts]
							clear(sc.seenVert)
						}
						seenVert = sc.seenVert
					}
					if int(i0) >= nVerts || seenVert[i0] {
						canUpdateFlat = false
					} else {
						seenVert[i0] = true
						if int(i1) >= nVerts || seenVert[i1] {
							canUpdateFlat = false
						} else {
							seenVert[i1] = true
							if int(i2) >= nVerts || seenVert[i2] {
								canUpdateFlat = false
							} else {
								seenVert[i2] = true
							}
						}
					}
				}
			}

			b0, b1, b2 := int(i0)*3, int(i1)*3, int(i2)*3
			if b0+2 >= nPos || b1+2 >= nPos || b2+2 >= nPos {
				ux, uy, uz := fallbackTriNormalFast(normals, i0)
				tris[t] = fastTriNormalData{ux: ux, uy: uy, uz: uz, degen: true}
				continue
			}

			p0x, p0y, p0z := float64(pos[b0]), float64(pos[b0+1]), float64(pos[b0+2])
			e1x, e1y, e1z := float64(pos[b1])-p0x, float64(pos[b1+1])-p0y, float64(pos[b1+2])-p0z
			e2x, e2y, e2z := float64(pos[b2])-p0x, float64(pos[b2+1])-p0y, float64(pos[b2+2])-p0z

			cx := e1y*e2z - e1z*e2y
			cy := e1z*e2x - e1x*e2z
			cz := e1x*e2y - e1y*e2x
			cLen := math.Sqrt(cx*cx + cy*cy + cz*cz)
			if cLen > 1e-12 && !math.IsInf(cLen, 0) {
				invLen := 1.0 / cLen
				tris[t] = fastTriNormalData{
					ux: cx * invLen, uy: cy * invLen, uz: cz * invLen,
					wx: cx, wy: cy, wz: cz,
				}
			} else {
				ux, uy, uz := fallbackTriNormalFast(normals, i0)
				tris[t] = fastTriNormalData{ux: ux, uy: uy, uz: uz, degen: true}
			}

			vid0 := sc.intern(fastSmoothVertKey{
				comp: comp,
				x:    quantizeCoordFast(pos[b0]),
				y:    quantizeCoordFast(pos[b0+1]),
				z:    quantizeCoordFast(pos[b0+2]),
			})
			cornerVID[t3] = vid0
			next[t3] = sc.head[vid0]
			sc.head[vid0] = int32(t3 + 1)

			vid1 := sc.intern(fastSmoothVertKey{
				comp: comp,
				x:    quantizeCoordFast(pos[b1]),
				y:    quantizeCoordFast(pos[b1+1]),
				z:    quantizeCoordFast(pos[b1+2]),
			})
			cornerVID[t3+1] = vid1
			next[t3+1] = sc.head[vid1]
			sc.head[vid1] = int32(t3 + 2)

			vid2 := sc.intern(fastSmoothVertKey{
				comp: comp,
				x:    quantizeCoordFast(pos[b2]),
				y:    quantizeCoordFast(pos[b2+1]),
				z:    quantizeCoordFast(pos[b2+2]),
			})
			cornerVID[t3+2] = vid2
			next[t3+2] = sc.head[vid2]
			sc.head[vid2] = int32(t3 + 3)
		}
	}

	if cap(m.SmoothNormals) >= nCorners {
		m.SmoothNormals = m.SmoothNormals[:nCorners]
	} else {
		m.SmoothNormals = make([][3]float32, nCorners)
	}
	smoothNormals := m.SmoothNormals
	head := sc.head

	processRange := func(lo, hi int) {
		for t := lo; t < hi; t++ {
			td := tris[t]
			ux, uy, uz := td.ux, td.uy, td.uz
			tDegen := td.degen
			t3 := t * 3
			for k := 0; k < 3; k++ {
				cIdx := t3 + k
				var accX, accY, accZ float64
				for e := head[cornerVID[cIdx]]; e != 0; e = next[e-1] {
					nt := (e - 1) / 3
					ntd := tris[nt]
					if ntd.degen {
						continue
					}
					dot := ux*ntd.ux + uy*ntd.uy + uz*ntd.uz
					if (tDegen && dot >= 0) || (!tDegen && dot >= cosCrease) {
						accX += ntd.wx
						accY += ntd.wy
						accZ += ntd.wz
					}
				}

				accLen := math.Sqrt(accX*accX + accY*accY + accZ*accZ)
				var out [3]float32
				if accLen > 1e-12 && !math.IsInf(accLen, 0) {
					invAcc := 1.0 / accLen
					out = [3]float32{float32(accX * invAcc), float32(accY * invAcc), float32(accZ * invAcc)}
				} else {
					out = [3]float32{float32(ux), float32(uy), float32(uz)}
				}
				smoothNormals[cIdx] = out
				if canUpdateFlat {
					vb := indices[cIdx] * 3
					normals[vb] = out[0]
					normals[vb+1] = out[1]
					normals[vb+2] = out[2]
				}
			}
		}
	}

	if triCount >= 4096 && workers > 1 {
		chunk := (triCount + workers - 1) / workers
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			lo := w * chunk
			if lo >= triCount {
				break
			}
			hi := lo + chunk
			if hi > triCount {
				hi = triCount
			}
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				processRange(a, b)
			}(lo, hi)
		}
		wg.Wait()
	} else {
		processRange(0, triCount)
	}
}
