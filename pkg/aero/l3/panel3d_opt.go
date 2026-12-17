package l3

import (
	"context"
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// panelSoA packs invariant per-panel geometry and precomputed near-field Gauss
// quadrature points in contiguous slices so the O(N^2) influence assembly loop
// performs zero vertex lookups or per-pair vector allocations.
type panelSoA struct {
	n         int
	cx, cy, cz []float64
	nx, ny, nz []float64
	area      []float64
	areaInv4Pi []float64
	nearR2    []float64 // (3.5 * diam)^2 threshold for near-field quadrature
	bii       []float64 // self-panel source influence -0.5*sqrt(A/pi)
	qCount    []uint8   // 3 for tri, 4 for quad
	qWeight   []float64 // inv4Pi * area / qCount
	qx, qy, qz []float64 // length 4*n, stride 4 per panel
}

type wakeEdgePrecomp struct {
	v0, v1, p2, p3       math3d.Vec3
	faceUpper, faceLower int
}

type l3SymPlan struct {
	leftIdx  []int
	rightIdx []int
}

type csrAdjacency struct {
	off  []int
	data []int
}

func buildPanelSoA(pm *mesh.PanelMesh, vInf math3d.Vec3) (panelSoA, []float64) {
	const (
		inv4Pi = 1.0 / (4.0 * math.Pi)
		g      = 0.5773502691896257
		wQuad0 = 0.25 * (1.0 - g) * (1.0 - g)
		wQuad1 = 0.25 * (1.0 + g) * (1.0 - g)
		wQuad2 = 0.25 * (1.0 + g) * (1.0 + g)
		wQuad3 = 0.25 * (1.0 - g) * (1.0 + g)
	)
	n := len(pm.Faces)
	slab := make([]float64, 23*n)
	s := panelSoA{
		n:          n,
		cx:         slab[0*n : 1*n],
		cy:         slab[1*n : 2*n],
		cz:         slab[2*n : 3*n],
		nx:         slab[3*n : 4*n],
		ny:         slab[4*n : 5*n],
		nz:         slab[5*n : 6*n],
		area:       slab[6*n : 7*n],
		areaInv4Pi: slab[7*n : 8*n],
		nearR2:     slab[8*n : 9*n],
		bii:        slab[9*n : 10*n],
		qWeight:    slab[10*n : 11*n],
		qx:         slab[11*n : 15*n],
		qy:         slab[15*n : 19*n],
		qz:         slab[19*n : 23*n],
		qCount:     make([]uint8, n),
	}
	sigma := make([]float64, n)
	verts := pm.Vertices
	faces := pm.Faces
	isTri := pm.FaceIsTri
	normals := pm.Normals
	areas := pm.Areas

	for i := 0; i < n; i++ {
		f := faces[i]
		nj := normals[i]
		aj := areas[i]
		s.nx[i], s.ny[i], s.nz[i] = nj.X, nj.Y, nj.Z
		s.area[i] = aj
		s.areaInv4Pi[i] = inv4Pi * aj
		diam2 := aj
		if diam2 < 1e-12 {
			diam2 = 1e-12
		}
		s.nearR2[i] = 12.25 * diam2 // (3.5 * sqrt(diam2))^2
		if aj >= 1e-14 {
			s.bii[i] = -0.5 * math.Sqrt(aj/math.Pi)
		}
		sigma[i] = -(vInf.X*nj.X + vInf.Y*nj.Y + vInf.Z*nj.Z)

		base := 4 * i
		if isTri[i] {
			v0, v1, v2 := verts[f[0]], verts[f[1]], verts[f[2]]
			const inv3 = 1.0 / 3.0
			const twoThirds = 2.0 / 3.0
			const oneSixth = 1.0 / 6.0
			s.cx[i] = (v0.X + v1.X + v2.X) * inv3
			s.cy[i] = (v0.Y + v1.Y + v2.Y) * inv3
			s.cz[i] = (v0.Z + v1.Z + v2.Z) * inv3
			s.qCount[i] = 3
			s.qWeight[i] = inv4Pi * (aj * inv3)
			s.qx[base+0] = v0.X*twoThirds + v1.X*oneSixth + v2.X*oneSixth
			s.qy[base+0] = v0.Y*twoThirds + v1.Y*oneSixth + v2.Y*oneSixth
			s.qz[base+0] = v0.Z*twoThirds + v1.Z*oneSixth + v2.Z*oneSixth
			s.qx[base+1] = v0.X*oneSixth + v1.X*twoThirds + v2.X*oneSixth
			s.qy[base+1] = v0.Y*oneSixth + v1.Y*twoThirds + v2.Y*oneSixth
			s.qz[base+1] = v0.Z*oneSixth + v1.Z*twoThirds + v2.Z*oneSixth
			s.qx[base+2] = v0.X*oneSixth + v1.X*oneSixth + v2.X*twoThirds
			s.qy[base+2] = v0.Y*oneSixth + v1.Y*oneSixth + v2.Y*twoThirds
			s.qz[base+2] = v0.Z*oneSixth + v1.Z*oneSixth + v2.Z*twoThirds
		} else {
			v0, v1, v2, v3 := verts[f[0]], verts[f[1]], verts[f[2]], verts[f[3]]
			s.cx[i] = 0.25 * (v0.X + v1.X + v2.X + v3.X)
			s.cy[i] = 0.25 * (v0.Y + v1.Y + v2.Y + v3.Y)
			s.cz[i] = 0.25 * (v0.Z + v1.Z + v2.Z + v3.Z)
			s.qCount[i] = 4
			s.qWeight[i] = inv4Pi * (0.25 * aj)
			// (-g,-g), (g,-g), (g,g), (-g,g)
			s.qx[base+0] = v0.X*wQuad2 + v1.X*wQuad1 + v2.X*wQuad0 + v3.X*wQuad3
			s.qy[base+0] = v0.Y*wQuad2 + v1.Y*wQuad1 + v2.Y*wQuad0 + v3.Y*wQuad3
			s.qz[base+0] = v0.Z*wQuad2 + v1.Z*wQuad1 + v2.Z*wQuad0 + v3.Z*wQuad3

			s.qx[base+1] = v0.X*wQuad1 + v1.X*wQuad2 + v2.X*wQuad3 + v3.X*wQuad0
			s.qy[base+1] = v0.Y*wQuad1 + v1.Y*wQuad2 + v2.Y*wQuad3 + v3.Y*wQuad0
			s.qz[base+1] = v0.Z*wQuad1 + v1.Z*wQuad2 + v2.Z*wQuad3 + v3.Z*wQuad0

			s.qx[base+2] = v0.X*wQuad0 + v1.X*wQuad3 + v2.X*wQuad2 + v3.X*wQuad1
			s.qy[base+2] = v0.Y*wQuad0 + v1.Y*wQuad3 + v2.Y*wQuad2 + v3.Y*wQuad1
			s.qz[base+2] = v0.Z*wQuad0 + v1.Z*wQuad3 + v2.Z*wQuad2 + v3.Z*wQuad1

			s.qx[base+3] = v0.X*wQuad3 + v1.X*wQuad0 + v2.X*wQuad1 + v3.X*wQuad2
			s.qy[base+3] = v0.Y*wQuad3 + v1.Y*wQuad0 + v2.Y*wQuad1 + v3.Y*wQuad2
			s.qz[base+3] = v0.Z*wQuad3 + v1.Z*wQuad0 + v2.Z*wQuad1 + v3.Z*wQuad2
		}
	}
	return s, sigma
}

func precomputeWakeEdges(pm *mesh.PanelMesh, vInf math3d.Vec3) []wakeEdgePrecomp {
	n := len(pm.Faces)
	nv := uint32(len(pm.Vertices))
	if len(pm.TEEdges) == 0 {
		return nil
	}
	vDir := vInf.Normalized()
	out := make([]wakeEdgePrecomp, 0, len(pm.TEEdges))
	for _, te := range pm.TEEdges {
		if int(te.FaceUpper) >= n || int(te.FaceLower) >= n || te.FaceUpper == te.FaceLower || te.V0 >= nv || te.V1 >= nv {
			continue
		}
		v0, v1 := pm.Vertices[te.V0], pm.Vertices[te.V1]
		edge := v1.Sub(v0)
		wn := edge.Cross(vInf)
		if wn.NormSq() < 1e-24 {
			continue
		}
		upDir := pm.Normals[te.FaceUpper].Sub(pm.Normals[te.FaceLower])
		if upDir.NormSq() > 0 && wn.Dot(upDir) < 0 {
			v0, v1 = v1, v0
		}
		wakeLen := math.Max(100.0, 50.0*edge.Norm())
		dWake := vDir.Scale(wakeLen)
		out = append(out, wakeEdgePrecomp{
			v0:        v0,
			v1:        v1,
			p2:        v1.Add(dWake),
			p3:        v0.Add(dWake),
			faceUpper: int(te.FaceUpper),
			faceLower: int(te.FaceLower),
		})
	}
	return out
}

func panelPairInfluence(px, py, pz float64, soa *panelSoA, i, j int) (cij, bij float64) {
	if i == j {
		return -0.5, soa.bii[j]
	}
	if soa.area[j] < 1e-14 {
		return 0, 0
	}
	rx := px - soa.cx[j]
	ry := py - soa.cy[j]
	rz := pz - soa.cz[j]
	r2 := rx*rx + ry*ry + rz*rz
	if r2 < 1e-24 {
		return 0, 0
	}
	if r2 > soa.nearR2[j] {
		invR := 1.0 / math.Sqrt(r2)
		a4p := soa.areaInv4Pi[j]
		rdotn := rx*soa.nx[j] + ry*soa.ny[j] + rz*soa.nz[j]
		return a4p * rdotn * invR / r2, -a4p * invR
	}
	// Near-field precomputed 3-point (tri) or 4-point (quad) Gauss quadrature.
	njx, njy, njz := soa.nx[j], soa.ny[j], soa.nz[j]
	w := soa.qWeight[j]
	base := 4 * j
	qc := int(soa.qCount[j])
	for q := 0; q < qc; q++ {
		dx := px - soa.qx[base+q]
		dy := py - soa.qy[base+q]
		dz := pz - soa.qz[base+q]
		d2 := dx*dx + dy*dy + dz*dz + 1e-10
		invR := 1.0 / math.Sqrt(d2)
		cij += w * (dx*njx + dy*njy + dz*njz) * invR / d2
		bij -= w * invR
	}
	return cij, bij
}

func wakeEdgeInfluence(pi math3d.Vec3, we *wakeEdgePrecomp) float64 {
	const negInv4Pi = -1.0 / (4.0 * math.Pi)
	omega := triSolidAngle(pi, we.v0, we.v1, we.p2) + triSolidAngle(pi, we.v0, we.p2, we.p3)
	return omega * negInv4Pi
}

// detectL3YSymmetry checks if pm has exact Y-mirror symmetry with zero centerline
// faces and Y-symmetric TE wake edges (when beta == 0).
func detectL3YSymmetry(pm *mesh.PanelMesh, soa *panelSoA, wakes []wakeEdgePrecomp) *l3SymPlan {
	n := soa.n
	if n < 16 || n%2 != 0 {
		return nil
	}
	var maxSpan float64
	for i := 0; i < n; i++ {
		if ay := math.Abs(soa.cy[i]); ay > maxSpan {
			maxSpan = ay
		}
	}
	scale := math.Max(1.0, maxSpan)
	tol := 1e-5 * scale
	invQ := 1.0 / (1e-3 * scale)

	leftCand := make([]int, 0, n/2)
	rightCand := make([]int, 0, n/2)
	for i := 0; i < n; i++ {
		y := soa.cy[i]
		if math.Abs(y) <= tol {
			return nil
		}
		if y < 0 {
			leftCand = append(leftCand, i)
		} else {
			rightCand = append(rightCand, i)
		}
	}
	m := len(leftCand)
	if m != len(rightCand) {
		return nil
	}

	type bKey struct {
		isTri      uint8
		qx, qy, qz int64
	}
	head := make(map[bKey]int, m)
	next := make([]int, m)
	for pos, ri := range rightCand {
		k := bKey{
			isTri: soa.qCount[ri],
			qx:    int64(math.Round(soa.cx[ri] * invQ)),
			qy:    int64(math.Round(soa.cy[ri] * invQ)),
			qz:    int64(math.Round(soa.cz[ri] * invQ)),
		}
		if prev, ok := head[k]; ok {
			next[pos] = prev
		} else {
			next[pos] = -1
		}
		head[k] = pos
	}

	used := make([]bool, m)
	rightMatched := make([]int, m)
	mirrorOf := make([]int, n)
	for idx, li := range leftCand {
		k := bKey{
			isTri: soa.qCount[li],
			qx:    int64(math.Round(soa.cx[li] * invQ)),
			qy:    int64(math.Round(-soa.cy[li] * invQ)),
			qz:    int64(math.Round(soa.cz[li] * invQ)),
		}
		found := -1
		if h, ok := head[k]; ok {
			for pos := h; pos >= 0; pos = next[pos] {
				if used[pos] {
					continue
				}
				ri := rightCand[pos]
				if math.Abs(soa.cx[li]-soa.cx[ri]) <= tol &&
					math.Abs(soa.cy[li]+soa.cy[ri]) <= tol &&
					math.Abs(soa.cz[li]-soa.cz[ri]) <= tol &&
					math.Abs(soa.nx[li]-soa.nx[ri]) <= 1e-4 &&
					math.Abs(soa.ny[li]+soa.ny[ri]) <= 1e-4 &&
					math.Abs(soa.nz[li]-soa.nz[ri]) <= 1e-4 &&
					math.Abs(soa.area[li]-soa.area[ri]) <= 1e-4*math.Max(1.0, soa.area[li]) {
					found = pos
					break
				}
			}
		}
		if found < 0 {
			return nil
		}
		used[found] = true
		ri := rightCand[found]
		rightMatched[idx] = ri
		mirrorOf[li] = ri
		mirrorOf[ri] = li
	}

	// Verify TE wake edges also pair symmetrically across Y=0.
	if len(wakes) > 0 {
		if len(wakes)%2 != 0 {
			return nil
		}
		type tePair struct{ u, l int }
		teCount := make(map[tePair]int, len(wakes))
		for _, we := range wakes {
			teCount[tePair{we.faceUpper, we.faceLower}]++
		}
		for _, we := range wakes {
			mp := tePair{mirrorOf[we.faceUpper], mirrorOf[we.faceLower]}
			if teCount[mp] == 0 {
				return nil
			}
		}
	}

	return &l3SymPlan{leftIdx: leftCand, rightIdx: rightMatched}
}

func solveL3Sym(ctx context.Context, soa *panelSoA, sigma []float64, wakes []wakeEdgePrecomp, sym *l3SymPlan, isPureSym bool, maxWorkers int) (mu []float64, condEst float64, err error) {
	m := len(sym.leftIdx)
	n := soa.n
	leftIdx := sym.leftIdx
	rightIdx := sym.rightIdx

	// Map original face index -> (side: 0=left, 1=right; local index in [0, m)).
	localIdx := make([]int, n)
	isRight := make([]bool, n)
	for ii := 0; ii < m; ii++ {
		localIdx[leftIdx[ii]] = ii
		localIdx[rightIdx[ii]] = ii
		isRight[rightIdx[ii]] = true
	}

	cSym := make([]float64, m*m)
	rhsSym := make([]float64, m)
	var cAnti, rhsAnti []float64
	if !isPureSym {
		cAnti = make([]float64, m*m)
		rhsAnti = make([]float64, m)
	}

	linalg.ParallelFor(ctx, 0, m, maxWorkers, func(iStart, iEnd int) {
		for ii := iStart; ii < iEnd; ii++ {
			i := leftIdx[ii]
			px, py, pz := soa.cx[i], soa.cy[i], soa.cz[i]
			pi := math3d.Vec3{X: px, Y: py, Z: pz}
			symRow := cSym[ii*m : (ii+1)*m]
			var antiRow []float64
			if !isPureSym {
				antiRow = cAnti[ii*m : (ii+1)*m]
			}
			var biSigmaL, biSigmaR float64
			for jj := 0; jj < m; jj++ {
				lj := leftIdx[jj]
				rj := rightIdx[jj]
				cLL, bLL := panelPairInfluence(px, py, pz, soa, i, lj)
				cLR, bLR := panelPairInfluence(px, py, pz, soa, i, rj)
				symRow[jj] = cLL + cLR
				if isPureSym {
					biSigmaL += (bLL + bLR) * sigma[lj]
				} else {
					antiRow[jj] = cLL - cLR
					biSigmaL += bLL*sigma[lj] + bLR*sigma[rj]
					biSigmaR += bLR*sigma[lj] + bLL*sigma[rj]
				}
			}
			for w := range wakes {
				we := &wakes[w]
				wInf := wakeEdgeInfluence(pi, we)
				uLoc := localIdx[we.faceUpper]
				lLoc := localIdx[we.faceLower]
				symRow[uLoc] += wInf
				symRow[lLoc] -= wInf
				if !isPureSym {
					if isRight[we.faceUpper] {
						antiRow[uLoc] -= wInf
					} else {
						antiRow[uLoc] += wInf
					}
					if isRight[we.faceLower] {
						antiRow[lLoc] += wInf
					} else {
						antiRow[lLoc] -= wInf
					}
				}
			}
			if isPureSym {
				rhsSym[ii] = -biSigmaL
			} else {
				rhsSym[ii] = -0.5 * (biSigmaL + biSigmaR)
				rhsAnti[ii] = -0.5 * (biSigmaL - biSigmaR)
			}
		}
	})
	if ctx != nil && ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}

	mu = make([]float64, n)
	if isPureSym {
		luS, ferr := linalg.FactorLUInPlace(m, cSym)
		if ferr != nil {
			return nil, 0, ferr
		}
		muSym := make([]float64, m)
		luS.SolveInto(rhsSym, muSym)
		for ii := 0; ii < m; ii++ {
			v := muSym[ii]
			mu[leftIdx[ii]] = v
			mu[rightIdx[ii]] = v
		}
		return mu, luS.CondEst, nil
	}

	var luS, luA *linalg.DenseLU
	var errS, errA error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		luA, errA = linalg.FactorLUInPlace(m, cAnti)
	}()
	luS, errS = linalg.FactorLUInPlace(m, cSym)
	wg.Wait()
	if errS != nil {
		return nil, 0, errS
	}
	if errA != nil {
		return nil, 0, errA
	}
	muSym := make([]float64, m)
	muAnti := make([]float64, m)
	luS.SolveInto(rhsSym, muSym)
	luA.SolveInto(rhsAnti, muAnti)
	for ii := 0; ii < m; ii++ {
		mu[leftIdx[ii]] = muSym[ii] + muAnti[ii]
		mu[rightIdx[ii]] = muSym[ii] - muAnti[ii]
	}
	return mu, math.Max(luS.CondEst, luA.CondEst), nil
}

// buildFaceAdjacencyCSR builds 1-ring face adjacency in 4 flat slices (CSR)
// instead of O(N + V) per-face heap slices.
func buildFaceAdjacencyCSR(pm *mesh.PanelMesh) csrAdjacency {
	n := len(pm.Faces)
	nv := len(pm.Vertices)
	vDeg := make([]int, nv+1)
	for i, f := range pm.Faces {
		lim := 4
		if pm.FaceIsTri[i] {
			lim = 3
		}
		for k := 0; k < lim; k++ {
			vDeg[f[k]+1]++
		}
	}
	for v := 1; v <= nv; v++ {
		vDeg[v] += vDeg[v-1]
	}
	vFaces := make([]int, vDeg[nv])
	vCursor := make([]int, nv)
	copy(vCursor, vDeg[:nv])
	for i, f := range pm.Faces {
		lim := 4
		if pm.FaceIsTri[i] {
			lim = 3
		}
		for k := 0; k < lim; k++ {
			v := f[k]
			vFaces[vCursor[v]] = i
			vCursor[v]++
		}
	}

	adjOff := make([]int, n+1)
	adjData := make([]int, 0, n*8)
	seen := make([]int, n)
	for i := range seen {
		seen[i] = -1
	}
	for i, f := range pm.Faces {
		adjOff[i] = len(adjData)
		seen[i] = i
		lim := 4
		if pm.FaceIsTri[i] {
			lim = 3
		}
		for k := 0; k < lim; k++ {
			v := f[k]
			for idx := vDeg[v]; idx < vDeg[v+1]; idx++ {
				nb := vFaces[idx]
				if seen[nb] != i {
					seen[nb] = i
					adjData = append(adjData, nb)
				}
			}
		}
	}
	adjOff[n] = len(adjData)
	return csrAdjacency{off: adjOff, data: adjData}
}
