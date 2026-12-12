package rcs

import (
	"context"
	"math"
	"testing"
)

func TestSecurityCVESwarm2026006RCS(t *testing.T) {
	// 1. M2ToDBSM handles NaN and ±Inf cleanly.
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0, -1} {
		got := M2ToDBSM(v)
		if math.IsNaN(got) || math.IsInf(got, 0) || got != -80.0 {
			t.Errorf("M2ToDBSM(%v) = %v, want -80.0", v, got)
		}
	}

	// 2. NewSolver sanitizes NaN/Inf FreqHz and EdgeRAMFactor without propagating NaN/Inf.
	sanSolver := NewSolver(nil, Config{FreqHz: math.NaN(), EdgeRAMFactor: math.Inf(1)})
	aspect := sanSolver.SolveAspect(0, 0, nil)
	if math.IsNaN(aspect.TotalM2) || math.IsInf(aspect.TotalM2, 0) || math.IsNaN(aspect.TotalDBSM) || math.IsInf(aspect.TotalDBSM, 0) {
		t.Errorf("SolveAspect with NaN/Inf config produced non-finite result: %+v", aspect)
	}

	// 3. Sweep360 clamps tiny stepDeg >= 0.5 and nSteps <= 720 (no OOM!).
	solver := NewSolver(nil, DefaultConfig())
	res, err := solver.Sweep360(context.Background(), math.NaN(), 1e-6)
	if err != nil {
		t.Fatalf("Sweep360 failed: %v", err)
	}
	if len(res.Samples) > 720 || len(res.Samples) < 4 {
		t.Errorf("Sweep360 sample count = %d, expected in [4, 720]", len(res.Samples))
	}
}
