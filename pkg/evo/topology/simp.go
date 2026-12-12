// Package topology delegates 2D Q4 SIMP structural topology optimization,
// TPMS Gyroid lattice infill, and void contour extraction to Gongjang-core/pkg/topology.
package topology

import (
	"context"
	"math"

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

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// SanitizeSIMPConfig clamps extreme, zero-volume, negative, or non-finite topology
// inputs into safe physical bounds before invoking the Q4 SIMP solver.
func SanitizeSIMPConfig(cfg SIMPConfig) SIMPConfig {
	if cfg.Nx <= 0 {
		cfg.Nx = 24
	} else if cfg.Nx < 2 {
		cfg.Nx = 2
	} else if cfg.Nx > 120 {
		cfg.Nx = 120
	}
	if cfg.Ny <= 0 {
		cfg.Ny = 10
	} else if cfg.Ny < 2 {
		cfg.Ny = 2
	} else if cfg.Ny > 120 {
		cfg.Ny = 120
	}
	if !isFinite(cfg.WidthM) || cfg.WidthM <= 0 {
		cfg.WidthM = 1.0
	}
	if !isFinite(cfg.HeightM) || cfg.HeightM <= 0 {
		cfg.HeightM = 0.4
	}
	if !isFinite(cfg.VolumeFrac) || cfg.VolumeFrac == 0 {
		cfg.VolumeFrac = 0.45
	} else if cfg.VolumeFrac < 0.05 {
		cfg.VolumeFrac = 0.05
	} else if cfg.VolumeFrac > 0.98 {
		cfg.VolumeFrac = 0.98
	}
	if !isFinite(cfg.Penal) || cfg.Penal <= 0 {
		cfg.Penal = 3.0
	} else if cfg.Penal < 1.0 {
		cfg.Penal = 1.0
	} else if cfg.Penal > 10.0 {
		cfg.Penal = 10.0
	}
	if !isFinite(cfg.RMin) || cfg.RMin <= 0 {
		cfg.RMin = 1.5
	} else if cfg.RMin < 1.05 {
		cfg.RMin = 1.05
	}
	if cfg.MaxIter <= 0 {
		cfg.MaxIter = 35
	} else if cfg.MaxIter > 500 {
		cfg.MaxIter = 500
	}
	if !isFinite(cfg.ConvTol) || cfg.ConvTol <= 0 {
		cfg.ConvTol = 0.005
	}
	if !isFinite(cfg.AppliedForceN) || cfg.AppliedForceN <= 0 {
		cfg.AppliedForceN = 1000.0
	}
	if !isFinite(cfg.GyroidFreq) || cfg.GyroidFreq < 0 {
		cfg.GyroidFreq = 0
	}
	return cfg
}

// RunSIMP runs 2D Q4 SIMP structural topology optimization with sanitized inputs
// and finite-value output guarantees.
func RunSIMP(ctx context.Context, cfg SIMPConfig) (*SIMPResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg = SanitizeSIMPConfig(cfg)
	res, err := coretopo.RunSIMP(ctx, cfg)
	if err != nil || res == nil {
		return res, err
	}
	if !isFinite(res.InitialCompliance) || res.InitialCompliance < 0 {
		res.InitialCompliance = 0
	}
	if !isFinite(res.FinalCompliance) || res.FinalCompliance < 0 {
		res.FinalCompliance = res.InitialCompliance
	}
	if !isFinite(res.VolumeFraction) || res.VolumeFraction < 0 || res.VolumeFraction > 1 {
		res.VolumeFraction = cfg.VolumeFrac
	}
	if !isFinite(res.MassReductionPct) {
		res.MassReductionPct = (1.0 - res.VolumeFraction) * 100.0
	}
	for i, d := range res.Densities {
		if !isFinite(d) || d < 0 {
			res.Densities[i] = 0
		} else if d > 1 {
			res.Densities[i] = 1
		}
	}
	return res, nil
}
