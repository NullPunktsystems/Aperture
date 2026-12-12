// Package surrogate provides pure-Go Polyharmonic RBF and Ordinary Kriging
// (anisotropic Matern-5/2 Gaussian Process) surrogates for aerodynamic design
// sweeps, MDAO acceleration, and multi-fidelity CFD-to-AeroDB fusion.
package surrogate

import (
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
)

// PolyharmonicRBF interpolates scattered N-D samples using a cubic radial basis
// function phi(r) = r^3 augmented with a linear polynomial tail.
type PolyharmonicRBF struct {
	Dim     int
	Centers [][]float64
	Weights []float64 // len = N + Dim + 1
}

// FitPolyharmonicRBF fits an exact cubic RBF surrogate to (X, y).
func FitPolyharmonicRBF(x [][]float64, y []float64) (*PolyharmonicRBF, error) {
	n := len(x)
	if n == 0 || len(y) != n {
		return nil, errors.New("surrogate: invalid sample set")
	}
	dim := len(x[0])
	if dim == 0 {
		return nil, errors.New("surrogate: zero sample dimension")
	}
	if n < dim+1 {
		return nil, errors.New("surrogate: need at least dim+1 samples for polynomial tail")
	}
	if err := validateSamples(x, y, dim); err != nil {
		return nil, err
	}
	m := n + dim + 1
	A := make([]float64, m*m)
	rhs := make([]float64, m)

	for i := 0; i < n; i++ {
		rhs[i] = y[i]
		A[i*m+i] = 1e-10 // Tiny regularization nugget
		for j := i + 1; j < n; j++ {
			r := euclidDist(x[i], x[j])
			v := r * r * r
			A[i*m+j] = v
			A[j*m+i] = v
		}
		// Linear polynomial block P = [1, x_0, ..., x_{dim-1}]
		A[i*m+n] = 1.0
		A[n*m+i] = 1.0
		for d := 0; d < dim; d++ {
			A[i*m+(n+1+d)] = x[i][d]
			A[(n+1+d)*m+i] = x[i][d]
		}
	}

	lu, err := linalg.FactorLU(m, A)
	if err != nil {
		return nil, err
	}
	w, err := lu.Solve(rhs)
	if err != nil {
		return nil, err
	}
	centers := make([][]float64, n)
	for i := range x {
		centers[i] = append([]float64(nil), x[i]...)
	}
	return &PolyharmonicRBF{Dim: dim, Centers: centers, Weights: w}, nil
}

// Predict evaluates the RBF surrogate at query point q.
func (r *PolyharmonicRBF) Predict(q []float64) float64 {
	if r == nil || len(q) != r.Dim {
		return 0
	}
	n := len(r.Centers)
	if len(r.Weights) < n+r.Dim+1 {
		return 0
	}
	var sum float64
	for i := 0; i < n; i++ {
		d := euclidDist(q, r.Centers[i])
		sum += r.Weights[i] * d * d * d
	}
	sum += r.Weights[n]
	for d := 0; d < r.Dim; d++ {
		sum += r.Weights[n+1+d] * q[d]
	}
	return sum
}

// Kriging implements an Ordinary Kriging (Gaussian Process) surrogate using an
// anisotropic Matern-5/2 correlation kernel, returning both posterior mean and variance.
type Kriging struct {
	Dim        int
	Centers    [][]float64
	LengthSc   []float64
	Mu         float64 // Estimated constant trend
	Sigma2     float64 // Process variance
	Alpha      []float64 // R^{-1} (y - mu*1)
	RInvOne    []float64 // R^{-1} 1
	OneRInvOne float64
	LU         *linalg.DenseLU
}

// FitKriging fits an Ordinary Kriging surrogate with Matern-5/2 correlation.
// If lengthScales is nil, isotropic heuristic scales are computed from sample spread.
func FitKriging(x [][]float64, y []float64, lengthScales []float64) (*Kriging, error) {
	n := len(x)
	if n < 2 || len(y) != n {
		return nil, errors.New("surrogate: Kriging requires at least 2 samples")
	}
	dim := len(x[0])
	if dim == 0 {
		return nil, errors.New("surrogate: zero sample dimension")
	}
	if err := validateSamples(x, y, dim); err != nil {
		return nil, err
	}
	ls := make([]float64, dim)
	if len(lengthScales) == dim {
		for d := 0; d < dim; d++ {
			v := lengthScales[d]
			if math.IsNaN(v) || math.IsInf(v, 0) || v <= 1e-12 {
				v = 1.0
			}
			ls[d] = v
		}
	} else {
		for d := 0; d < dim; d++ {
			lo, hi := x[0][d], x[0][d]
			for i := 1; i < n; i++ {
				if x[i][d] < lo {
					lo = x[i][d]
				}
				if x[i][d] > hi {
					hi = x[i][d]
				}
			}
			span := hi - lo
			if span < 1e-6 {
				span = 1.0
			}
			ls[d] = 0.5 * span
		}
	}

	R := make([]float64, n*n)
	for i := 0; i < n; i++ {
		R[i*n+i] = 1.0 + 1e-8 // Nugget for numerical stability
		for j := i + 1; j < n; j++ {
			v := matern52(x[i], x[j], ls)
			R[i*n+j] = v
			R[j*n+i] = v
		}
	}
	lu, err := linalg.FactorLU(n, R)
	if err != nil {
		return nil, err
	}
	ones := make([]float64, n)
	for i := range ones {
		ones[i] = 1.0
	}
	rInvOne, err := lu.Solve(ones)
	if err != nil {
		return nil, err
	}
	rInvY, err := lu.Solve(y)
	if err != nil {
		return nil, err
	}
	var oneRInvOne, oneRInvY float64
	for i := 0; i < n; i++ {
		oneRInvOne += rInvOne[i]
		oneRInvY += rInvY[i]
	}
	if math.Abs(oneRInvOne) < 1e-15 {
		return nil, errors.New("surrogate: degenerate Kriging correlation matrix")
	}
	mu := oneRInvY / oneRInvOne

	diff := make([]float64, n)
	for i := 0; i < n; i++ {
		diff[i] = y[i] - mu
	}
	alpha, err := lu.Solve(diff)
	if err != nil {
		return nil, err
	}
	var s2 float64
	for i := 0; i < n; i++ {
		s2 += diff[i] * alpha[i]
	}
	s2 = math.Max(1e-12, s2/float64(n))

	centers := make([][]float64, n)
	for i := range x {
		centers[i] = append([]float64(nil), x[i]...)
	}
	return &Kriging{
		Dim:        dim,
		Centers:    centers,
		LengthSc:   ls,
		Mu:         mu,
		Sigma2:     s2,
		Alpha:      alpha,
		RInvOne:    rInvOne,
		OneRInvOne: oneRInvOne,
		LU:         lu,
	}, nil
}

// Predict returns the posterior mean and variance at query point q.
func (k *Kriging) Predict(q []float64) (mean, variance float64) {
	if k == nil || k.LU == nil || len(q) != k.Dim || len(k.LengthSc) != k.Dim {
		return 0, 0
	}
	n := len(k.Centers)
	if len(k.Alpha) != n {
		return 0, 0
	}
	r := make([]float64, n)
	mean = k.Mu
	for i := 0; i < n; i++ {
		ri := matern52(q, k.Centers[i], k.LengthSc)
		r[i] = ri
		mean += ri * k.Alpha[i]
	}
	rInvR, err := k.LU.Solve(r)
	if err != nil {
		return mean, k.Sigma2
	}
	var rTRInvR, oneRInvR float64
	for i := 0; i < n; i++ {
		rTRInvR += r[i] * rInvR[i]
		oneRInvR += rInvR[i]
	}
	u := 1.0 - oneRInvR
	v := k.Sigma2 * (1.0 - rTRInvR + (u*u)/k.OneRInvOne)
	if v < 0 {
		v = 0
	}
	return mean, v
}

func validateSamples(x [][]float64, y []float64, dim int) error {
	for i, row := range x {
		if len(row) != dim {
			return errors.New("surrogate: inconsistent sample dimension")
		}
		if math.IsNaN(y[i]) || math.IsInf(y[i], 0) {
			return errors.New("surrogate: non-finite target value")
		}
		for _, v := range row {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return errors.New("surrogate: non-finite sample coordinate")
			}
		}
	}
	return nil
}

func euclidDist(a, b []float64) float64 {
	var s float64
	for i := range a {
		d := a[i] - b[i]
		s += d * d
	}
	return math.Sqrt(s)
}

func matern52(a, b, ls []float64) float64 {
	const sqrt5 = 2.23606797749979
	var r2 float64
	for i := range a {
		d := (a[i] - b[i]) / ls[i]
		r2 += d * d
	}
	r := math.Sqrt(r2)
	s5 := sqrt5 * r
	return (1.0 + s5 + (5.0/3.0)*r2) * math.Exp(-s5)
}
