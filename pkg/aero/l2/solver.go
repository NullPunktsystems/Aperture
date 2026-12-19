package l2

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// symPlan describes an exact Y-plane mirror decomposition of a VLMMesh into
// m left/right mirrored panel pairs plus k purely antisymmetric centerline
// panels (such as a vertical tail at Y=0).
type symPlan struct {
	leftIdx   []int
	rightIdx  []int
	centerIdx []int
}

// panelForceCache holds invariant per-panel geometry for force/moment/RHS loops.
type panelForceCache struct {
	n                         int
	midX, midY, midZ          []float64
	lx, ly, lz                []float64
	rRelX, rRelY, rRelZ       []float64
	colRelX, colRelY, colRelZ []float64
	area, chord               []float64
	ctrlSlot                  []int
	ctrlGain                  []float64
	hasAnyControl             bool
	activeSlots               [model.NumControlSlots]bool
}

// Solver holds a pre-assembled, pre-factored Level-2 VLM system for a fixed
// (mesh, Mach, HeightAGL, CoreRadiusFrac) configuration so multi-alpha polar
// sweeps, trim loops, and derivative evaluations reuse the LU factorization
// via fast O(N^2) back-substitution with zero numerical drift.
type Solver struct {
	mesh       *aero.VLMMesh
	mach       float64
	beta       float64
	coreFrac   float64
	heightAGL  float64
	hasGround  bool
	zGround    float64
	maxWorkers int

	soa      horseshoeSoA
	plan     trefftzPlan
	fcache   panelForceCache
	isPlanar bool

	sym    *symPlan
	luSym  *denseLUFast
	luAnti *denseLUFast
	luFull *denseLUFast

	antiMu sync.Mutex
}

// NewSolver builds and factorizes a reusable Level-2 VLM solver for the geometry,
// Mach number, ground height, and core regularization specified in cfg.
func NewSolver(ctx context.Context, mesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*Solver, error) {
	return newSolverInternal(ctx, mesh, cfg, true, opts...)
}

func needsAntisym(cfg Config) bool {
	if cfg.ComputeDerivs || cfg.Beta != 0 || cfg.PHat != 0 || cfg.RHat != 0 {
		return true
	}
	for _, c := range cfg.Controls {
		if c != 0 {
			return true
		}
	}
	return false
}

func validateMeshAndConfig(mesh *aero.VLMMesh, cfg Config) error {
	if mesh == nil || len(mesh.Panels) == 0 {
		return errors.New("l2: empty VLM mesh")
	}
	if cfg.Formulation != FormHorseshoe {
		return errors.New("l2: FormVortexRing formulation is not implemented; use FormHorseshoe")
	}
	for _, v := range [8]float64{cfg.Mach, cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.HeightAGL, cfg.CoreRadiusFrac} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return errors.New("l2: non-finite aerodynamic input parameter")
		}
	}
	for _, c := range cfg.Controls {
		if math.IsNaN(c) || math.IsInf(c, 0) {
			return errors.New("l2: non-finite control surface deflection")
		}
	}
	return nil
}

func newSolverInternal(ctx context.Context, mesh *aero.VLMMesh, cfg Config, buildAnti bool, opts ...aero.SolveOption) (*Solver, error) {
	s, _, err := newSolverCore(ctx, mesh, cfg, buildAnti, false, opts...)
	return s, err
}

func newSolverPooled(ctx context.Context, mesh *aero.VLMMesh, cfg Config, buildAnti bool, opts ...aero.SolveOption) (*Solver, func(), error) {
	return newSolverCore(ctx, mesh, cfg, buildAnti, true, opts...)
}

func newSolverCore(ctx context.Context, mesh *aero.VLMMesh, cfg Config, buildAnti, pooled bool, opts ...aero.SolveOption) (*Solver, func(), error) {
	if err := validateMeshAndConfig(mesh, cfg); err != nil {
		return nil, nil, err
	}
	o := aero.ApplyOptions(opts)
	mach := cfg.Mach
	if mach < 0 {
		mach = 0
	}
	if mach > 0.85 {
		mach = 0.85
	}
	beta := math.Sqrt(1.0 - mach*mach)
	coreFrac := cfg.CoreRadiusFrac
	if coreFrac <= 0 {
		coreFrac = 1e-3
	}
	hasGround := cfg.HeightAGL > 0 && cfg.HeightAGL < 2.0*math.Max(1.0, mesh.Ref.BRef)
	zGround := -cfg.HeightAGL

	soa, soaBuf := packSoAWithBuf(mesh, beta, coreFrac, pooled)
	plan := buildTrefftzPlan(mesh)
	fcache, fcBuf := buildPanelForceCacheWithBuf(mesh, pooled)
	isPlanar := !hasGround && isPlanarMesh(mesh, math.Max(1e-6, mesh.Ref.BRef))

	s := &Solver{
		mesh:       mesh,
		mach:       mach,
		beta:       beta,
		coreFrac:   coreFrac,
		heightAGL:  cfg.HeightAGL,
		hasGround:  hasGround,
		zGround:    zGround,
		maxWorkers: o.MaxWorkers,
		soa:        soa,
		plan:       plan,
		fcache:     fcache,
		isPlanar:   isPlanar,
		sym:        detectYSymmetry(mesh),
	}

	var matSlabs [][]float64
	if s.sym != nil {
		var err error
		matSlabs, err = s.assembleAndFactorSymInternal(ctx, buildAnti, pooled)
		if err != nil {
			if pooled {
				putFloatSlab(soaBuf)
				putFloatSlab(fcBuf)
				for _, sl := range matSlabs {
					putFloatSlab(sl)
				}
			}
			return nil, nil, err
		}
	} else {
		var err error
		matSlabs, err = s.assembleAndFactorFullInternal(ctx, pooled)
		if err != nil {
			if pooled {
				putFloatSlab(soaBuf)
				putFloatSlab(fcBuf)
				for _, sl := range matSlabs {
					putFloatSlab(sl)
				}
			}
			return nil, nil, err
		}
	}
	release := func() {
		if !pooled {
			return
		}
		putFloatSlab(soaBuf)
		putFloatSlab(fcBuf)
		for _, sl := range matSlabs {
			putFloatSlab(sl)
		}
	}
	return s, release, nil
}

func buildPanelForceCache(mesh *aero.VLMMesh) panelForceCache {
	fc, _ := buildPanelForceCacheWithBuf(mesh, false)
	return fc
}

func buildPanelForceCacheWithBuf(mesh *aero.VLMMesh, pooled bool) (panelForceCache, []float64) {
	n := len(mesh.Panels)
	var buf []float64
	if pooled {
		buf = getFloatSlab(15 * n)
	} else {
		buf = make([]float64, 15*n)
	}
	fc := panelForceCache{
		n:        n,
		midX:     buf[0*n : 1*n],
		midY:     buf[1*n : 2*n],
		midZ:     buf[2*n : 3*n],
		lx:       buf[3*n : 4*n],
		ly:       buf[4*n : 5*n],
		lz:       buf[5*n : 6*n],
		rRelX:    buf[6*n : 7*n],
		rRelY:    buf[7*n : 8*n],
		rRelZ:    buf[8*n : 9*n],
		colRelX:  buf[9*n : 10*n],
		colRelY:  buf[10*n : 11*n],
		colRelZ:  buf[11*n : 12*n],
		area:     buf[12*n : 13*n],
		chord:    buf[13*n : 14*n],
		ctrlGain: buf[14*n : 15*n],
		ctrlSlot: make([]int, n),
	}
	mrc := mesh.Ref.MRCCAD
	for i, p := range mesh.Panels {
		mx := 0.5 * (p.BoundA.X + p.BoundB.X)
		my := 0.5 * (p.BoundA.Y + p.BoundB.Y)
		mz := 0.5 * (p.BoundA.Z + p.BoundB.Z)
		fc.midX[i], fc.midY[i], fc.midZ[i] = mx, my, mz
		fc.lx[i], fc.ly[i], fc.lz[i] = p.BoundB.X-p.BoundA.X, p.BoundB.Y-p.BoundA.Y, p.BoundB.Z-p.BoundA.Z
		fc.rRelX[i], fc.rRelY[i], fc.rRelZ[i] = mx-mrc.X, my-mrc.Y, mz-mrc.Z
		fc.colRelX[i], fc.colRelY[i], fc.colRelZ[i] = p.Collocation.X-mrc.X, p.Collocation.Y-mrc.Y, p.Collocation.Z-mrc.Z
		fc.area[i] = p.Area
		fc.chord[i] = p.Chord
		fc.ctrlSlot[i] = p.ControlSlot
		fc.ctrlGain[i] = p.ControlGain
		if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
			fc.hasAnyControl = true
			fc.activeSlots[p.ControlSlot] = true
		}
	}
	return fc, buf
}

// detectYSymmetry checks whether mesh has exact Y-mirror symmetry:
// off-center panels pair into exact Y-reflected (left, right) partners with equal
// SurfaceID, and any centerline panels (|Y| <= tol) are purely antisymmetric vertical
// surfaces (|Normal.X| <= tol, |Normal.Z| <= tol).
func detectYSymmetry(mesh *aero.VLMMesh) *symPlan {
	n := len(mesh.Panels)
	if n < 8 {
		return nil
	}
	scale := math.Max(1.0, mesh.Ref.BRef)
	tol := 1e-6 * scale
	qStep := 1e-3 * scale
	invQ := 1.0 / qStep

	var leftCand, rightCand, center []int
	leftCand = make([]int, 0, n/2)
	rightCand = make([]int, 0, n/2)
	for i, p := range mesh.Panels {
		y := p.Collocation.Y
		if math.Abs(y) <= tol {
			if math.Abs(p.BoundA.Y) > tol || math.Abs(p.BoundB.Y) > tol ||
				math.Abs(p.Normal.X) > 1e-6 || math.Abs(p.Normal.Z) > 1e-6 || math.Abs(p.Normal.Y) < 0.5 {
				return nil
			}
			center = append(center, i)
		} else if y < 0 {
			leftCand = append(leftCand, i)
		} else {
			rightCand = append(rightCand, i)
		}
	}
	m := len(leftCand)
	if m == 0 || m != len(rightCand) {
		return nil
	}

	panelsMirrorMatch := func(pL, pR *aero.VLMPanel) bool {
		return pL.SurfaceID == pR.SurfaceID &&
			math.Abs(pL.Collocation.X-pR.Collocation.X) <= tol &&
			math.Abs(pL.Collocation.Y+pR.Collocation.Y) <= tol &&
			math.Abs(pL.Collocation.Z-pR.Collocation.Z) <= tol &&
			math.Abs(pL.BoundA.X-pR.BoundB.X) <= tol &&
			math.Abs(pL.BoundA.Y+pR.BoundB.Y) <= tol &&
			math.Abs(pL.BoundA.Z-pR.BoundB.Z) <= tol &&
			math.Abs(pL.BoundB.X-pR.BoundA.X) <= tol &&
			math.Abs(pL.BoundB.Y+pR.BoundA.Y) <= tol &&
			math.Abs(pL.BoundB.Z-pR.BoundA.Z) <= tol &&
			math.Abs(pL.Normal.X-pR.Normal.X) <= 1e-6 &&
			math.Abs(pL.Normal.Y+pR.Normal.Y) <= 1e-6 &&
			math.Abs(pL.Normal.Z-pR.Normal.Z) <= 1e-6 &&
			math.Abs(pL.Span-pR.Span) <= tol
	}

	// Fast O(M) zero-map path: standard VLM mesh builders emit mirrored left/right
	// panels in either direct (idx -> idx) or reversed (idx -> m-1-idx) order.
	directOK := true
	for idx := 0; idx < m; idx++ {
		if !panelsMirrorMatch(&mesh.Panels[leftCand[idx]], &mesh.Panels[rightCand[idx]]) {
			directOK = false
			break
		}
	}
	if directOK {
		return &symPlan{
			leftIdx:   leftCand,
			rightIdx:  rightCand,
			centerIdx: center,
		}
	}

	revOK := true
	for idx := 0; idx < m; idx++ {
		if !panelsMirrorMatch(&mesh.Panels[leftCand[idx]], &mesh.Panels[rightCand[m-1-idx]]) {
			revOK = false
			break
		}
	}
	if revOK {
		rightMatched := make([]int, m)
		for idx := 0; idx < m; idx++ {
			rightMatched[idx] = rightCand[m-1-idx]
		}
		return &symPlan{
			leftIdx:   leftCand,
			rightIdx:  rightMatched,
			centerIdx: center,
		}
	}

	type bucketKey struct {
		surf       int
		qx, qy, qz int64
	}
	// Flat intrusive bucket list avoids O(M) per-bucket slice allocations.
	bucketHead := make(map[bucketKey]int, m)
	bucketNext := make([]int, m)
	for idx, ri := range rightCand {
		p := mesh.Panels[ri]
		k := bucketKey{
			surf: p.SurfaceID,
			qx:   int64(math.Round(p.Collocation.X * invQ)),
			qy:   int64(math.Round(p.Collocation.Y * invQ)),
			qz:   int64(math.Round(p.Collocation.Z * invQ)),
		}
		if prev, ok := bucketHead[k]; ok {
			bucketNext[idx] = prev
		} else {
			bucketNext[idx] = -1
		}
		bucketHead[k] = idx
	}

	used := make([]bool, m)
	rightMatched := make([]int, m)
	for idx, li := range leftCand {
		pL := &mesh.Panels[li]
		k := bucketKey{
			surf: pL.SurfaceID,
			qx:   int64(math.Round(pL.Collocation.X * invQ)),
			qy:   int64(math.Round(-pL.Collocation.Y * invQ)),
			qz:   int64(math.Round(pL.Collocation.Z * invQ)),
		}
		found := -1
		if head, ok := bucketHead[k]; ok {
			for rPos := head; rPos >= 0; rPos = bucketNext[rPos] {
				if used[rPos] {
					continue
				}
				ri := rightCand[rPos]
				if panelsMirrorMatch(pL, &mesh.Panels[ri]) {
					found = rPos
					break
				}
			}
		}
		if found < 0 {
			return nil
		}
		used[found] = true
		rightMatched[idx] = rightCand[found]
	}

	return &symPlan{
		leftIdx:   leftCand,
		rightIdx:  rightMatched,
		centerIdx: center,
	}
}

func (s *Solver) aicEntry(i, j int, px, py, pz, nx, ny, nz float64, surfI int, twoZG float64) float64 {
	soa := &s.soa
	ax, ay, az := soa.ax[j], soa.ay[j], soa.az[j]
	bx, by, bz := soa.bx[j], soa.by[j], soa.bz[j]
	r0x, r0y, r0z := soa.r0x[j], soa.r0y[j], soa.r0z[j]
	rc2, rc2r02 := soa.rc2[j], soa.rc2r02[j]
	if !soa.singleSurface && soa.surfID[j] != surfI {
		rc2 = soa.rcCross2[j]
		rc2r02 = soa.rcCross2r02[j]
	}
	vx, vy, vz := horseshoeVelocityFused(px, py, pz, ax, ay, az, bx, by, bz, r0x, r0y, r0z, rc2, rc2r02)
	if s.hasGround {
		azImg := twoZG - az
		bzImg := twoZG - bz
		ivx, ivy, ivz := horseshoeVelocityFused(px, py, pz, ax, ay, azImg, bx, by, bzImg, r0x, r0y, -r0z, rc2, rc2r02)
		vx -= ivx
		vy -= ivy
		vz -= ivz
	}
	return vx*nx + vy*ny + vz*nz
}

func (s *Solver) assembleAndFactorFull(ctx context.Context) error {
	_, err := s.assembleAndFactorFullInternal(ctx, false)
	return err
}

func (s *Solver) assembleAndFactorFullInternal(ctx context.Context, pooled bool) ([][]float64, error) {
	n := s.soa.n
	var aic []float64
	if pooled {
		aic = getFloatSlab(n * n)
	} else {
		aic = make([]float64, n*n)
	}
	slabs := [][]float64{aic}
	soa := &s.soa
	twoZG := 2.0 * s.zGround
	hasGround := s.hasGround
	singleSurf := soa.singleSurface

	linalg.ParallelFor(ctx, 0, n, s.maxWorkers, func(iStart, iEnd int) {
		for i := iStart; i < iEnd; i++ {
			surfI := soa.surfID[i]
			px, py, pz := soa.cx[i], soa.cy[i], soa.cz[i]
			nx, ny, nz := soa.nx[i], soa.ny[i], soa.nz[i]
			row := aic[i*n : (i+1)*n]
			for j := 0; j < n; j++ {
				ax, ay, az := soa.ax[j], soa.ay[j], soa.az[j]
				bx, by, bz := soa.bx[j], soa.by[j], soa.bz[j]
				r0x, r0y, r0z := soa.r0x[j], soa.r0y[j], soa.r0z[j]
				rc2, rc2r02 := soa.rc2[j], soa.rc2r02[j]
				if !singleSurf && soa.surfID[j] != surfI {
					rc2 = soa.rcCross2[j]
					rc2r02 = soa.rcCross2r02[j]
				}
				vx, vy, vz := horseshoeVelocityFused(px, py, pz, ax, ay, az, bx, by, bz, r0x, r0y, r0z, rc2, rc2r02)
				if hasGround {
					azImg := twoZG - az
					bzImg := twoZG - bz
					ivx, ivy, ivz := horseshoeVelocityFused(px, py, pz, ax, ay, azImg, bx, by, bzImg, r0x, r0y, -r0z, rc2, rc2r02)
					vx -= ivx
					vy -= ivy
					vz -= ivz
				}
				row[j] = vx*nx + vy*ny + vz*nz
			}
		}
	})
	if ctx != nil && ctx.Err() != nil {
		return slabs, ctx.Err()
	}
	lu, err := factorLUFast(n, aic)
	if err != nil {
		return slabs, err
	}
	s.luFull = lu
	return slabs, nil
}

type packedHalfSoA struct {
	n      int
	n4     int
	padded int
	ax     []float64
	ay     []float64
	az     []float64
	bx     []float64
	by     []float64
	bz     []float64
	r0x    []float64
	r0y    []float64
	r0z    []float64
	rc2    []float64
	rc2r02 []float64
}

var l2FloatSlabPool = sync.Pool{}

func getFloatSlab(n int) []float64 {
	if v := l2FloatSlabPool.Get(); v != nil {
		s := v.([]float64)
		if cap(s) >= n {
			return s[:n]
		}
	}
	return make([]float64, n)
}

func putFloatSlab(s []float64) {
	if cap(s) > 0 && cap(s) <= 262144 {
		l2FloatSlabPool.Put(s[:0])
	}
}

func packHalfSoA(soa *horseshoeSoA, indices []int) (packedHalfSoA, []float64) {
	n := len(indices)
	if n == 0 {
		return packedHalfSoA{}, nil
	}
	n4 := (n + 3) / 4
	padded := n4 * 4
	slab := getFloatSlab(11 * padded)
	p := packedHalfSoA{
		n:      n,
		n4:     n4,
		padded: padded,
		ax:     slab[0*padded : 1*padded],
		ay:     slab[1*padded : 2*padded],
		az:     slab[2*padded : 3*padded],
		bx:     slab[3*padded : 4*padded],
		by:     slab[4*padded : 5*padded],
		bz:     slab[5*padded : 6*padded],
		r0x:    slab[6*padded : 7*padded],
		r0y:    slab[7*padded : 8*padded],
		r0z:    slab[8*padded : 9*padded],
		rc2:    slab[9*padded : 10*padded],
		rc2r02: slab[10*padded : 11*padded],
	}
	for k, idx := range indices {
		p.ax[k] = soa.ax[idx]
		p.ay[k] = soa.ay[idx]
		p.az[k] = soa.az[idx]
		p.bx[k] = soa.bx[idx]
		p.by[k] = soa.by[idx]
		p.bz[k] = soa.bz[idx]
		p.r0x[k] = soa.r0x[idx]
		p.r0y[k] = soa.r0y[idx]
		p.r0z[k] = soa.r0z[idx]
		p.rc2[k] = soa.rc2[idx]
		p.rc2r02[k] = soa.rc2r02[idx]
	}
	// Pad trailing lanes with safe non-degenerate coordinates so SIMD never hits r1sq < 1e-24.
	for k := n; k < padded; k++ {
		p.ax[k] = 1e6
		p.ay[k] = 1e6
		p.az[k] = 1e6
		p.bx[k] = 1e6 + 1.0
		p.by[k] = 1e6
		p.bz[k] = 1e6
		p.r0x[k] = 1.0
		p.r0y[k] = 0
		p.r0z[k] = 0
		p.rc2[k] = 1.0
		p.rc2r02[k] = 1.0
	}
	return p, slab
}

func (s *Solver) assembleAndFactorSymInternal(ctx context.Context, buildAnti, pooled bool) ([][]float64, error) {
	sym := s.sym
	m := len(sym.leftIdx)
	k := len(sym.centerIdx)
	mAnti := m + k

	var aSym, aAnti []float64
	if pooled {
		aSym = getFloatSlab(m * m)
	} else {
		aSym = make([]float64, m*m)
	}
	slabs := [][]float64{aSym}
	if buildAnti {
		if pooled {
			aAnti = getFloatSlab(mAnti * mAnti)
		} else {
			aAnti = make([]float64, mAnti*mAnti)
		}
		slabs = append(slabs, aAnti)
	}

	soa := &s.soa
	twoZG := 2.0 * s.zGround
	leftIdx := sym.leftIdx
	rightIdx := sym.rightIdx
	centerIdx := sym.centerIdx

	useSIMD := useAVX2 && soa.singleSurface && !s.hasGround && m >= 4
	var leftPacked, rightPacked packedHalfSoA
	var leftSlab, rightSlab []float64
	if useSIMD {
		leftPacked, leftSlab = packHalfSoA(soa, leftIdx)
		rightPacked, rightSlab = packHalfSoA(soa, rightIdx)
		defer putFloatSlab(leftSlab)
		defer putFloatSlab(rightSlab)
	}

	// Assemble top m rows: (A+B) in aSym, and (A-B | D) in aAnti when requested.
	linalg.ParallelFor(ctx, 0, m, s.maxWorkers, func(iStart, iEnd int) {
		var stackBuf [256]float64
		var tmpA, tmpB []float64
		if useSIMD {
			pad := leftPacked.padded
			if 2*pad <= len(stackBuf) {
				tmpA = stackBuf[:pad]
				tmpB = stackBuf[pad : 2*pad]
			} else {
				tmpA = make([]float64, pad)
				tmpB = make([]float64, pad)
			}
		}
		for ii := iStart; ii < iEnd; ii++ {
			i := leftIdx[ii]
			surfI := soa.surfID[i]
			px, py, pz := soa.cx[i], soa.cy[i], soa.cz[i]
			nx, ny, nz := soa.nx[i], soa.ny[i], soa.nz[i]
			symRow := aSym[ii*m : (ii+1)*m]
			var antiRow []float64
			if buildAnti {
				antiRow = aAnti[ii*mAnti : (ii+1)*mAnti]
			}
			if useSIMD &&
				evalHorseshoeDotRowFast(px, py, pz, nx, ny, nz, &leftPacked, tmpA) &&
				evalHorseshoeDotRowFast(px, py, pz, nx, ny, nz, &rightPacked, tmpB) {
				if buildAnti {
					for jj := 0; jj < m; jj++ {
						a, b := tmpA[jj], tmpB[jj]
						symRow[jj] = a + b
						antiRow[jj] = a - b
					}
				} else {
					for jj := 0; jj < m; jj++ {
						symRow[jj] = tmpA[jj] + tmpB[jj]
					}
				}
			} else {
				for jj := 0; jj < m; jj++ {
					a := s.aicEntry(i, leftIdx[jj], px, py, pz, nx, ny, nz, surfI, twoZG)
					b := s.aicEntry(i, rightIdx[jj], px, py, pz, nx, ny, nz, surfI, twoZG)
					symRow[jj] = a + b
					if buildAnti {
						antiRow[jj] = a - b
					}
				}
			}
			if buildAnti && k > 0 {
				for cc := 0; cc < k; cc++ {
					antiRow[m+cc] = s.aicEntry(i, centerIdx[cc], px, py, pz, nx, ny, nz, surfI, twoZG)
				}
			}
		}
	})
	if buildAnti && k > 0 {
		// Assemble bottom k rows of antisymmetric block: (2*E | F).
		linalg.ParallelFor(ctx, 0, k, s.maxWorkers, func(cStart, cEnd int) {
			for cc := cStart; cc < cEnd; cc++ {
				i := centerIdx[cc]
				surfI := soa.surfID[i]
				px, py, pz := soa.cx[i], soa.cy[i], soa.cz[i]
				nx, ny, nz := soa.nx[i], soa.ny[i], soa.nz[i]
				antiRow := aAnti[(m+cc)*mAnti : (m+cc+1)*mAnti]
				for jj := 0; jj < m; jj++ {
					antiRow[jj] = 2.0 * s.aicEntry(i, leftIdx[jj], px, py, pz, nx, ny, nz, surfI, twoZG)
				}
				for dd := 0; dd < k; dd++ {
					antiRow[m+dd] = s.aicEntry(i, centerIdx[dd], px, py, pz, nx, ny, nz, surfI, twoZG)
				}
			}
		})
	}
	if ctx != nil && ctx.Err() != nil {
		return slabs, ctx.Err()
	}

	if !buildAnti {
		luS, err := factorLUFast(m, aSym)
		if err != nil {
			return slabs, err
		}
		s.luSym = luS
		return slabs, nil
	}

	// Factor symmetric and antisymmetric blocks concurrently.
	var luS, luA *denseLUFast
	var errS, errA error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		luA, errA = factorLUFast(mAnti, aAnti)
	}()
	luS, errS = factorLUFast(m, aSym)
	wg.Wait()
	if errS != nil {
		return slabs, errS
	}
	if errA != nil {
		return slabs, errA
	}
	s.luSym = luS
	s.luAnti = luA
	return slabs, nil
}

func (s *Solver) ensureAntiFactored() error {
	s.antiMu.Lock()
	defer s.antiMu.Unlock()
	if s.luAnti != nil || s.sym == nil {
		return nil
	}
	sym := s.sym
	m := len(sym.leftIdx)
	k := len(sym.centerIdx)
	mAnti := m + k
	aAnti := make([]float64, mAnti*mAnti)
	soa := &s.soa
	twoZG := 2.0 * s.zGround
	leftIdx := sym.leftIdx
	rightIdx := sym.rightIdx
	centerIdx := sym.centerIdx

	linalg.ParallelFor(context.Background(), 0, m, s.maxWorkers, func(iStart, iEnd int) {
		for ii := iStart; ii < iEnd; ii++ {
			i := leftIdx[ii]
			surfI := soa.surfID[i]
			px, py, pz := soa.cx[i], soa.cy[i], soa.cz[i]
			nx, ny, nz := soa.nx[i], soa.ny[i], soa.nz[i]
			antiRow := aAnti[ii*mAnti : (ii+1)*mAnti]
			for jj := 0; jj < m; jj++ {
				a := s.aicEntry(i, leftIdx[jj], px, py, pz, nx, ny, nz, surfI, twoZG)
				b := s.aicEntry(i, rightIdx[jj], px, py, pz, nx, ny, nz, surfI, twoZG)
				antiRow[jj] = a - b
			}
			for cc := 0; cc < k; cc++ {
				antiRow[m+cc] = s.aicEntry(i, centerIdx[cc], px, py, pz, nx, ny, nz, surfI, twoZG)
			}
		}
	})
	if k > 0 {
		linalg.ParallelFor(context.Background(), 0, k, s.maxWorkers, func(cStart, cEnd int) {
			for cc := cStart; cc < cEnd; cc++ {
				i := centerIdx[cc]
				surfI := soa.surfID[i]
				px, py, pz := soa.cx[i], soa.cy[i], soa.cz[i]
				nx, ny, nz := soa.nx[i], soa.ny[i], soa.nz[i]
				antiRow := aAnti[(m+cc)*mAnti : (m+cc+1)*mAnti]
				for jj := 0; jj < m; jj++ {
					antiRow[jj] = 2.0 * s.aicEntry(i, leftIdx[jj], px, py, pz, nx, ny, nz, surfI, twoZG)
				}
				for dd := 0; dd < k; dd++ {
					antiRow[m+dd] = s.aicEntry(i, centerIdx[dd], px, py, pz, nx, ny, nz, surfI, twoZG)
				}
			}
		})
	}
	luA, err := factorLUFast(mAnti, aAnti)
	if err != nil {
		return err
	}
	s.luAnti = luA
	return nil
}

type solveScratch struct {
	rhs    []float64
	gamma  []float64
	rSym   []float64
	gSym   []float64
	rAnti  []float64
	gAnti  []float64
	stripG []float64
}

func (s *Solver) newScratch() (solveScratch, []float64) {
	n := s.soa.n
	ns := len(s.plan.strips)
	total := 2*n + ns
	var m, mAnti int
	if s.sym != nil {
		m = len(s.sym.leftIdx)
		mAnti = m + len(s.sym.centerIdx)
		total += 2*m + 2*mAnti
	}
	slab := getFloatSlab(total)
	off := 0
	sc := solveScratch{
		rhs:    slab[off : off+n],
		gamma:  slab[off+n : off+2*n],
		stripG: slab[off+2*n : off+2*n+ns],
	}
	off += 2*n + ns
	if s.sym != nil {
		sc.rSym = slab[off : off+m]
		sc.gSym = slab[off+m : off+2*m]
		sc.rAnti = slab[off+2*m : off+2*m+mAnti]
		sc.gAnti = slab[off+2*m+mAnti : off+2*m+2*mAnti]
	}
	return sc, slab
}

func (s *Solver) solveLinear(rhs, dst []float64, sc *solveScratch) error {
	if s.sym == nil {
		s.luFull.SolveInto(rhs, dst)
		return nil
	}
	sym := s.sym
	m := len(sym.leftIdx)
	k := len(sym.centerIdx)
	leftIdx := sym.leftIdx
	rightIdx := sym.rightIdx
	centerIdx := sym.centerIdx

	hasAnti := false
	for ii := 0; ii < m; ii++ {
		rL := rhs[leftIdx[ii]]
		rR := rhs[rightIdx[ii]]
		sc.rSym[ii] = 0.5 * (rL + rR)
		diff := 0.5 * (rL - rR)
		sc.rAnti[ii] = diff
		if math.Abs(diff) > 1e-15 {
			hasAnti = true
		}
	}
	for cc := 0; cc < k; cc++ {
		rc := rhs[centerIdx[cc]]
		sc.rAnti[m+cc] = rc
		if math.Abs(rc) > 1e-15 {
			hasAnti = true
		}
	}

	s.luSym.SolveInto(sc.rSym, sc.gSym)
	if hasAnti {
		if s.luAnti == nil {
			if err := s.ensureAntiFactored(); err != nil {
				return err
			}
		}
		s.luAnti.SolveInto(sc.rAnti, sc.gAnti)
		for ii := 0; ii < m; ii++ {
			gp := sc.gSym[ii]
			gm := sc.gAnti[ii]
			dst[leftIdx[ii]] = gp + gm
			dst[rightIdx[ii]] = gp - gm
		}
		for cc := 0; cc < k; cc++ {
			dst[centerIdx[cc]] = sc.gAnti[m+cc]
		}
	} else {
		for ii := 0; ii < m; ii++ {
			gp := sc.gSym[ii]
			dst[leftIdx[ii]] = gp
			dst[rightIdx[ii]] = gp
		}
		for cc := 0; cc < k; cc++ {
			dst[centerIdx[cc]] = 0
		}
	}
	return nil
}

// SolveConfig evaluates the aerodynamic state and optional stability/control
// derivatives for cfg using the pre-factored LU system. Safe for concurrent use.
func (s *Solver) SolveConfig(cfg Config) (*Solution, error) {
	t0 := time.Now()
	if err := validateMeshAndConfig(s.mesh, cfg); err != nil {
		return nil, err
	}
	n := s.soa.n
	sc, scSlab := s.newScratch()
	defer putFloatSlab(scSlab)

	baseGamma := make([]float64, n)
	baseDCp := make([]float64, n)
	buildRHSFast(s.mesh, &s.soa, &s.fcache, sc.rhs, cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
	if err := s.solveLinear(sc.rhs, baseGamma, &sc); err != nil {
		return nil, err
	}
	cl, cdiT, cdiNF, cy, cRoll, cPitch, cYaw, oswald, hinge := integrateForcesFast(
		s.mesh, &s.fcache, baseGamma, cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat,
		s.hasGround, s.zGround, baseDCp, &s.plan, sc.stripG, s.isPlanar, true,
	)

	sol := &Solution{
		CL:           cl,
		CDiTrefftz:   cdiT,
		CDiNearField: cdiNF,
		CY:           cy,
		Cl:           cRoll,
		Cm:           cPitch,
		Cn:           cYaw,
		OswaldE:      oswald,
		HingeMoments: hinge,
		Gamma:        baseGamma,
		PanelDCp:     baseDCp,
		SpanLoad:     extractSpanLoadFromPlan(s.mesh, &s.plan, baseGamma),
	}

	if cfg.ComputeDerivs {
		if s.sym != nil && s.luAnti == nil {
			if err := s.ensureAntiFactored(); err != nil {
				return nil, err
			}
		}
		evalDeriv := func(alpha, betaAng, pHat, qHat, rHat float64, ctrls [model.NumControlSlots]float64) (cl, cy, cRoll, cPitch, cYaw float64, h [model.NumControlSlots]float64) {
			buildRHSFast(s.mesh, &s.soa, &s.fcache, sc.rhs, alpha, betaAng, pHat, qHat, rHat, ctrls)
			_ = s.solveLinear(sc.rhs, sc.gamma, &sc)
			cl, _, _, cy, cRoll, cPitch, cYaw, _, h = integrateForcesFast(
				s.mesh, &s.fcache, sc.gamma, alpha, betaAng, pHat, qHat, rHat,
				s.hasGround, s.zGround, nil, &s.plan, sc.stripG, s.isPlanar, false,
			)
			return
		}

		const eps = 1e-3
		const inv2Eps = 1.0 / (2.0 * eps)
		clP, _, _, cmP, _, hP := evalDeriv(cfg.Alpha+eps, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		clM, _, _, cmM, _, hM := evalDeriv(cfg.Alpha-eps, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		sol.Derivs.CLAlpha = (clP - clM) * inv2Eps
		sol.Derivs.CmAlpha = (cmP - cmM) * inv2Eps
		for k := 0; k < model.NumControlSlots; k++ {
			sol.Derivs.Ch0[k] = hinge[k]
			sol.Derivs.ChAlpha[k] = (hP[k] - hM[k]) * inv2Eps
		}

		_, cyBP, clBP, _, cnBP, _ := evalDeriv(cfg.Alpha, cfg.Beta+eps, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		_, cyBM, clBM, _, cnBM, _ := evalDeriv(cfg.Alpha, cfg.Beta-eps, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		sol.Derivs.CYBeta = (cyBP - cyBM) * inv2Eps
		sol.Derivs.ClBeta = (clBP - clBM) * inv2Eps
		sol.Derivs.CnBeta = (cnBP - cnBM) * inv2Eps

		clQP, _, _, cmQP, _, _ := evalDeriv(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat+eps, cfg.RHat, cfg.Controls)
		clQM, _, _, cmQM, _, _ := evalDeriv(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat-eps, cfg.RHat, cfg.Controls)
		sol.Derivs.CLq = (clQP - clQM) * inv2Eps
		sol.Derivs.Cmq = (cmQP - cmQM) * inv2Eps

		_, _, clPP, _, cnPP, _ := evalDeriv(cfg.Alpha, cfg.Beta, cfg.PHat+eps, cfg.QHat, cfg.RHat, cfg.Controls)
		_, _, clPM, _, cnPM, _ := evalDeriv(cfg.Alpha, cfg.Beta, cfg.PHat-eps, cfg.QHat, cfg.RHat, cfg.Controls)
		sol.Derivs.Clp = (clPP - clPM) * inv2Eps
		sol.Derivs.Cnp = (cnPP - cnPM) * inv2Eps

		_, _, clRP, _, cnRP, _ := evalDeriv(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat+eps, cfg.Controls)
		_, _, clRM, _, cnRM, _ := evalDeriv(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat-eps, cfg.Controls)
		sol.Derivs.Clr = (clRP - clRM) * inv2Eps
		sol.Derivs.Cnr = (cnRP - cnRM) * inv2Eps

		sol.Derivs.CLAlphaDot = 0.35 * sol.Derivs.CLq
		sol.Derivs.CmAlphaDot = 0.35 * sol.Derivs.Cmq

		if s.fcache.hasAnyControl {
			for slot := 0; slot < model.NumControlSlots; slot++ {
				if !s.fcache.activeSlots[slot] {
					continue
				}
				cPlus := cfg.Controls
				cMinus := cfg.Controls
				cPlus[slot] += eps
				cMinus[slot] -= eps
				clDP, cyDP, cRollDP, cmDP, cnDP, hDP := evalDeriv(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cPlus)
				clDM, cyDM, cRollDM, cmDM, cnDM, hDM := evalDeriv(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cMinus)
				sol.Derivs.CLDelta[slot] = (clDP - clDM) * inv2Eps
				sol.Derivs.CmDelta[slot] = (cmDP - cmDM) * inv2Eps
				sol.Derivs.CYDelta[slot] = (cyDP - cyDM) * inv2Eps
				sol.Derivs.ClDelta[slot] = (cRollDP - cRollDM) * inv2Eps
				sol.Derivs.CnDelta[slot] = (cnDP - cnDM) * inv2Eps
				sol.Derivs.ChDelta[slot] = (hDP[slot] - hDM[slot]) * inv2Eps
			}
		}
	}

	condEst := 1.0
	if s.luFull != nil {
		condEst = s.luFull.CondEst
	} else if s.luSym != nil {
		condEst = s.luSym.CondEst
		if s.luAnti != nil && s.luAnti.CondEst > condEst {
			condEst = s.luAnti.CondEst
		}
	}
	sol.Diag = model.SolverDiagnostics{
		Converged:  true,
		Iterations: 1,
		CondEst:    condEst,
		ElapsedNs:  time.Since(t0).Nanoseconds(),
	}
	return sol, nil
}
