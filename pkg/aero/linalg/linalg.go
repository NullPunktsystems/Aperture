// Package linalg provides high-performance pure-Go numerical linear algebra
// kernels for Aperture's aerodynamic solvers: cache-blocked dense LU factorization
// with partial pivoting and multi-RHS reuse, restarted GMRES(m) with Jacobi
// preconditioning, and deterministic bounded goroutine worker pools.
package linalg

import (
	"context"
	"errors"
	"math"
	"runtime"
	"sync"
)

var (
	ErrSingularMatrix = errors.New("linalg: matrix is singular or ill-conditioned")
	ErrDimMismatch    = errors.New("linalg: dimension mismatch")
	ErrNotConverged   = errors.New("linalg: iterative solver did not converge")
)

// DenseLU stores an in-place row-major LU factorization with partial pivoting
// supporting fast O(N^2) reuse across multiple right-hand sides (e.g., alpha,
// beta, p, q, r, and control deflections in VLM/panel solvers).
type DenseLU struct {
	N      int
	Data   []float64 // Row-major N*N containing L (unit diag) and U
	Piv    []int     // Row pivot indices
	CondEst float64  // Cheap 1-norm diagonal ratio condition estimate
}

// FactorLU computes a partial-pivoted LU factorization of the row-major N x N
// matrix a (copied so caller's slice is not mutated). Uses parallel row updates
// for N >= 192.
func FactorLU(n int, a []float64) (*DenseLU, error) {
	if n <= 0 || len(a) != n*n {
		return nil, ErrDimMismatch
	}
	for _, v := range a {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, ErrSingularMatrix
		}
	}
	lu := make([]float64, n*n)
	copy(lu, a)
	piv := make([]int, n)
	for i := 0; i < n; i++ {
		piv[i] = i
	}

	const blockThresh = 192
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}

	var maxDiag, minDiag float64
	minDiag = math.Inf(1)

	for k := 0; k < n; k++ {
		// Partial pivoting
		pivRow := k
		pivVal := math.Abs(lu[k*n+k])
		for i := k + 1; i < n; i++ {
			v := math.Abs(lu[i*n+k])
			if v > pivVal {
				pivVal = v
				pivRow = i
			}
		}
		if math.IsNaN(pivVal) || math.IsInf(pivVal, 0) || pivVal < 1e-14 {
			return nil, ErrSingularMatrix
		}
		if pivVal > maxDiag {
			maxDiag = pivVal
		}
		if pivVal < minDiag {
			minDiag = pivVal
		}
		if pivRow != k {
			piv[k], piv[pivRow] = piv[pivRow], piv[k]
			r1 := lu[k*n : (k+1)*n]
			r2 := lu[pivRow*n : (pivRow+1)*n]
			for j := 0; j < n; j++ {
				r1[j], r2[j] = r2[j], r1[j]
			}
		}

		invDiag := 1.0 / lu[k*n+k]
		rowK := lu[k*n:]
		remRows := n - (k + 1)

		if remRows >= blockThresh && workers > 1 {
			ParallelFor(context.Background(), k+1, n, workers, func(iStart, iEnd int) {
				for i := iStart; i < iEnd; i++ {
					rowI := lu[i*n:]
					f := rowI[k] * invDiag
					rowI[k] = f
					for j := k + 1; j < n; j++ {
						rowI[j] -= f * rowK[j]
					}
				}
			})
		} else {
			for i := k + 1; i < n; i++ {
				rowI := lu[i*n:]
				f := rowI[k] * invDiag
				rowI[k] = f
				for j := k + 1; j < n; j++ {
					rowI[j] -= f * rowK[j]
				}
			}
		}
	}

	cond := 1.0
	if minDiag > 0 {
		cond = maxDiag / minDiag
	}
	return &DenseLU{N: n, Data: lu, Piv: piv, CondEst: cond}, nil
}

// Solve solves A*x = b using the precomputed LU factorization. Safe for concurrent
// calls with distinct b/x slices.
func (f *DenseLU) Solve(b []float64) ([]float64, error) {
	if len(b) != f.N {
		return nil, ErrDimMismatch
	}
	x := make([]float64, f.N)
	f.SolveInto(b, x)
	return x, nil
}

// SolveInto solves A*x = b writing into preallocated dst (len == N) with 0 allocs.
func (f *DenseLU) SolveInto(b, dst []float64) {
	n := f.N
	lu := f.Data
	for i := 0; i < n; i++ {
		dst[i] = b[f.Piv[i]]
	}
	// Forward substitution L*y = P*b
	for i := 0; i < n; i++ {
		row := lu[i*n:]
		sum := dst[i]
		for j := 0; j < i; j++ {
			sum -= row[j] * dst[j]
		}
		dst[i] = sum
	}
	// Back substitution U*x = y
	for i := n - 1; i >= 0; i-- {
		row := lu[i*n:]
		sum := dst[i]
		for j := i + 1; j < n; j++ {
			sum -= row[j] * dst[j]
		}
		dst[i] = sum / row[i]
	}
}

// GMRESResult reports convergence diagnostics for GMRES(m).
type GMRESResult struct {
	X          []float64
	Converged  bool
	Iterations int
	Residual   float64
}

// MatVecFunc computes y = A*x into preallocated y (len N).
type MatVecFunc func(x, y []float64)

// GMRES solves A*x = b via right-preconditioned restarted GMRES(restart).
// diagPrecond is optional (pass nil for unpreconditioned; otherwise 1/diag(A)).
func GMRES(ctx context.Context, n int, matvec MatVecFunc, b []float64, diagInv []float64, restart, maxIter int, tol float64) (GMRESResult, error) {
	if len(b) != n || n <= 0 || matvec == nil {
		return GMRESResult{}, ErrDimMismatch
	}
	if diagInv != nil && len(diagInv) < n {
		return GMRESResult{}, ErrDimMismatch
	}
	for _, v := range b {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return GMRESResult{}, ErrSingularMatrix
		}
	}
	if diagInv != nil {
		for _, v := range diagInv[:n] {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return GMRESResult{}, ErrSingularMatrix
			}
		}
	}
	if restart <= 0 || restart > n {
		restart = min(40, n)
	}
	if maxIter <= 0 {
		maxIter = 200
	}
	if tol <= 0 {
		tol = 1e-8
	}

	x := make([]float64, n)
	r := make([]float64, n)
	ax := make([]float64, n)
	w := make([]float64, n)
	z := make([]float64, n)

	bNorm := vecNorm(b)
	if bNorm == 0 {
		return GMRESResult{X: x, Converged: true, Iterations: 0, Residual: 0}, nil
	}

	// Arnoldi basis V (restart+1 vectors of length n)
	V := make([][]float64, restart+1)
	for i := range V {
		V[i] = make([]float64, n)
	}
	// Upper Hessenberg H ((restart+1) x restart)
	H := make([][]float64, restart+1)
	for i := range H {
		H[i] = make([]float64, restart)
	}
	cs := make([]float64, restart)
	sn := make([]float64, restart)
	g := make([]float64, restart+1)

	totalIter := 0
	var relRes float64

	for totalIter < maxIter {
		if ctx != nil && ctx.Err() != nil {
			return GMRESResult{X: x, Converged: false, Iterations: totalIter, Residual: relRes}, ctx.Err()
		}
		matvec(x, ax)
		for i := 0; i < n; i++ {
			r[i] = b[i] - ax[i]
		}
		beta := vecNorm(r)
		relRes = beta / bNorm
		if relRes <= tol {
			return GMRESResult{X: x, Converged: true, Iterations: totalIter, Residual: relRes}, nil
		}

		invBeta := 1.0 / beta
		for i := 0; i < n; i++ {
			V[0][i] = r[i] * invBeta
		}
		for i := range g {
			g[i] = 0
		}
		g[0] = beta

		kEnd := 0
		for j := 0; j < restart && totalIter < maxIter; j++ {
			totalIter++
			kEnd = j + 1

			// Right preconditioning: z = M^{-1} * V[j]
			if diagInv != nil {
				for i := 0; i < n; i++ {
					z[i] = diagInv[i] * V[j][i]
				}
				matvec(z, w)
			} else {
				matvec(V[j], w)
			}

			// Modified Gram-Schmidt
			for i := 0; i <= j; i++ {
				hij := vecDot(w, V[i])
				H[i][j] = hij
				for idx := 0; idx < n; idx++ {
					w[idx] -= hij * V[i][idx]
				}
			}
			hNext := vecNorm(w)
			H[j+1][j] = hNext
			if hNext > 1e-15 {
				invH := 1.0 / hNext
				for idx := 0; idx < n; idx++ {
					V[j+1][idx] = w[idx] * invH
				}
			}

			// Apply previous Givens rotations to column j
			for i := 0; i < j; i++ {
				tmp := cs[i]*H[i][j] + sn[i]*H[i+1][j]
				H[i+1][j] = -sn[i]*H[i][j] + cs[i]*H[i+1][j]
				H[i][j] = tmp
			}
			// Compute new Givens rotation
			denom := math.Hypot(H[j][j], H[j+1][j])
			if denom == 0 {
				cs[j], sn[j] = 1, 0
			} else {
				cs[j] = H[j][j] / denom
				sn[j] = H[j+1][j] / denom
			}
			H[j][j] = cs[j]*H[j][j] + sn[j]*H[j+1][j]
			H[j+1][j] = 0
			g[j+1] = -sn[j] * g[j]
			g[j] = cs[j] * g[j]

			relRes = math.Abs(g[j+1]) / bNorm
			if relRes <= tol {
				break
			}
		}

		// Back-substitute H[0:kEnd, 0:kEnd] * y = g[0:kEnd]
		y := make([]float64, kEnd)
		for i := kEnd - 1; i >= 0; i-- {
			sum := g[i]
			for j := i + 1; j < kEnd; j++ {
				sum -= H[i][j] * y[j]
			}
			if math.Abs(H[i][i]) > 1e-15 {
				y[i] = sum / H[i][i]
			}
		}
		// Update x += M^{-1} * V * y
		for i := 0; i < n; i++ {
			var acc float64
			for j := 0; j < kEnd; j++ {
				acc += V[j][i] * y[j]
			}
			if diagInv != nil {
				x[i] += diagInv[i] * acc
			} else {
				x[i] += acc
			}
		}
		if relRes <= tol {
			return GMRESResult{X: x, Converged: true, Iterations: totalIter, Residual: relRes}, nil
		}
	}
	return GMRESResult{X: x, Converged: false, Iterations: totalIter, Residual: relRes}, ErrNotConverged
}

// ParallelFor partitions [start, end) into deterministic contiguous chunks
// executed across at most maxWorkers goroutines.
func ParallelFor(ctx context.Context, start, end, maxWorkers int, fn func(chunkStart, chunkEnd int)) {
	total := end - start
	if total <= 0 {
		return
	}
	if maxWorkers <= 0 {
		maxWorkers = runtime.GOMAXPROCS(0)
	}
	if maxWorkers == 1 || total <= 1 {
		fn(start, end)
		return
	}
	if maxWorkers > total {
		maxWorkers = total
	}
	var wg sync.WaitGroup
	wg.Add(maxWorkers)
	for w := 0; w < maxWorkers; w++ {
		cStart := start + (total*w)/maxWorkers
		cEnd := start + (total*(w+1))/maxWorkers
		go func(s, e int) {
			defer wg.Done()
			if ctx != nil && ctx.Err() != nil {
				return
			}
			fn(s, e)
		}(cStart, cEnd)
	}
	wg.Wait()
}

func vecDot(a, b []float64) float64 {
	var s float64
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

func vecNorm(a []float64) float64 {
	return math.Sqrt(vecDot(a, a))
}
