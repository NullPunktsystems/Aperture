// Package topology delegates 2D Q4 SIMP structural topology optimization,
// TPMS Gyroid lattice infill, and void contour extraction to Gongjang-core/pkg/topology.
package topology

import (
	"context"

	coretopo "github.com/NullPunktsystems/Gongjang-core/pkg/topology"
)

type (
	LoadCase   = coretopo.LoadCase
	SIMPConfig = coretopo.SIMPConfig
	SIMPResult = coretopo.SIMPResult
)

const (
	LoadCaseCantilever = coretopo.LoadCaseCantilever
	LoadCaseMBB        = coretopo.LoadCaseMBB
	LoadCaseWingRib    = coretopo.LoadCaseWingRib
)

// SanitizeSIMPConfig clamps extreme, zero-volume, negative, or non-finite topology
// inputs into safe physical bounds before invoking the Q4 SIMP solver.
func SanitizeSIMPConfig(cfg SIMPConfig) SIMPConfig {
	return coretopo.SanitizeSIMPConfig(cfg)
}

// RunSIMP runs 2D Q4 SIMP structural topology optimization with sanitized inputs
// and finite-value output guarantees.
func RunSIMP(ctx context.Context, cfg SIMPConfig) (*SIMPResult, error) {
	return coretopo.RunSIMP(ctx, cfg)
}
