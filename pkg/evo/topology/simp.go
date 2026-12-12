// Package topology delegates 2D Q4 SIMP structural topology optimization,
// TPMS Gyroid lattice infill, and void contour extraction to Gongjang-core/pkg/topology.
package topology

import coretopo "github.com/NullPunktsystems/Gongjang-core/pkg/topology"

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

var RunSIMP = coretopo.RunSIMP
