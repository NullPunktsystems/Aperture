// Package linalg forwards Aperture's dense LU, GMRES(m), and deterministic
// parallel loop primitives to Gongjang-core/pkg/linalg.
package linalg

import (
	"context"

	corelinalg "github.com/NullPunktsystems/Gongjang-core/pkg/linalg"
)

var (
	ErrSingularMatrix = corelinalg.ErrSingularMatrix
	ErrDimMismatch    = corelinalg.ErrDimMismatch
	ErrNotConverged   = corelinalg.ErrNotConverged
)

type (
	DenseLU     = corelinalg.DenseLU
	GMRESResult = corelinalg.GMRESResult
	MatVecFunc  = corelinalg.MatVecFunc
)

// FactorLU computes a partial-pivoted LU factorization of the row-major N x N
// matrix a without mutating a.
func FactorLU(n int, a []float64) (*DenseLU, error) {
	return corelinalg.FactorLU(n, a)
}

// FactorLUInPlace computes a partial-pivoted LU factorization in-place on lu.
func FactorLUInPlace(n int, lu []float64) (*DenseLU, error) {
	return corelinalg.FactorLUInPlace(n, lu)
}

// GMRES solves A*x = b via right-preconditioned restarted GMRES(restart).
func GMRES(ctx context.Context, n int, matvec MatVecFunc, b []float64, diagInv []float64, restart, maxIter int, tol float64) (GMRESResult, error) {
	return corelinalg.GMRES(ctx, n, matvec, b, diagInv, restart, maxIter, tol)
}

// ParallelFor partitions [start, end) into deterministic contiguous chunks
// executed across at most maxWorkers goroutines.
func ParallelFor(ctx context.Context, start, end, maxWorkers int, fn func(chunkStart, chunkEnd int)) {
	corelinalg.ParallelFor(ctx, start, end, maxWorkers, fn)
}
