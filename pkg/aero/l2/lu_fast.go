package l2

import (
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
)

type floatSlab struct {
	buf []float64
}

var l2FloatSlabPool = sync.Pool{}

func getFloatSlab(n int) *floatSlab {
	if v := l2FloatSlabPool.Get(); v != nil {
		s := v.(*floatSlab)
		if cap(s.buf) >= n {
			s.buf = s.buf[:n]
			return s
		}
	}
	return &floatSlab{buf: make([]float64, n)}
}

func putFloatSlab(s *floatSlab) {
	if s != nil && cap(s.buf) > 0 && cap(s.buf) <= 262144 {
		s.buf = s.buf[:0]
		l2FloatSlabPool.Put(s)
	}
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

func packHalfSoA(soa *horseshoeSoA, indices []int) (packedHalfSoA, *floatSlab) {
	n := len(indices)
	if n == 0 {
		return packedHalfSoA{}, nil
	}
	n4 := (n + 3) / 4
	padded := n4 * 4
	slabObj := getFloatSlab(11 * padded)
	slab := slabObj.buf[:11*padded]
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
	return p, slabObj
}

type denseLUFast struct {
	n       int
	lu      []float64
	piv     []int
	core    *linalg.DenseLU
	CondEst float64
}

func factorLUFast(n int, a []float64) (*denseLUFast, error) {
	if n <= 0 || len(a) < n*n {
		return nil, linalg.ErrDimMismatch
	}
	if !useAVX2 {
		coreLU, err := linalg.FactorLUInPlace(n, a)
		if err != nil {
			return nil, err
		}
		return &denseLUFast{n: n, core: coreLU, CondEst: coreLU.CondEst}, nil
	}

	piv := make([]int, n)
	for i := 0; i < n; i++ {
		piv[i] = i
	}
	maxDiag := 0.0
	minDiag := math.Inf(1)
	aPtr := &a[0]
	n64 := int64(n)

	for k := 0; k < n; k++ {
		pivRow := k
		pivAbs := math.Abs(a[k*n+k])
		for i := k + 1; i < n; i++ {
			v := math.Abs(a[i*n+k])
			if v > pivAbs {
				pivAbs = v
				pivRow = i
			}
		}
		if pivAbs < 1e-15 || math.IsNaN(pivAbs) || math.IsInf(pivAbs, 0) {
			return nil, linalg.ErrSingularMatrix
		}
		if pivRow != k {
			piv[k], piv[pivRow] = piv[pivRow], piv[k]
			r1 := a[k*n : (k+1)*n]
			r2 := a[pivRow*n : (pivRow+1)*n]
			for j := 0; j < n; j++ {
				r1[j], r2[j] = r2[j], r1[j]
			}
		}
		diag := a[k*n+k]
		if pivAbs > maxDiag {
			maxDiag = pivAbs
		}
		if pivAbs < minDiag {
			minDiag = pivAbs
		}
		if k+1 < n {
			luRank1UpdateAVX2(aPtr, n64, int64(k), 1.0/diag)
		}
	}

	condEst := 1.0
	if minDiag > 0 && !math.IsInf(minDiag, 0) {
		condEst = maxDiag / minDiag
	}
	return &denseLUFast{
		n:       n,
		lu:      a,
		piv:     piv,
		CondEst: condEst,
	}, nil
}

func (f *denseLUFast) SolveInto(rhs, dst []float64) {
	if f.core != nil {
		f.core.SolveInto(rhs, dst)
		return
	}
	n := f.n
	lu := f.lu
	piv := f.piv
	for i := 0; i < n; i++ {
		dst[i] = rhs[piv[i]]
	}
	for i := 1; i < n; i++ {
		row := lu[i*n : i*n+i]
		s := dst[i]
		for j := 0; j < i; j++ {
			s -= row[j] * dst[j]
		}
		dst[i] = s
	}
	for i := n - 1; i >= 0; i-- {
		row := lu[i*n : (i+1)*n]
		s := dst[i]
		for j := i + 1; j < n; j++ {
			s -= row[j] * dst[j]
		}
		dst[i] = s / row[i]
	}
}
