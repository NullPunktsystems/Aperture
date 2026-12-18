package l2

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
)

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
