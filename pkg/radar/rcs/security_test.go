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

	// 2. Config.normalized sanitizes NaN/Inf FreqHz and EdgeRAMFactor.
	cfg := (Config{FreqHz: math.NaN(), EdgeRAMFactor: math.Inf(1)}).normalized()
	if math.IsNaN(cfg.FreqHz) || cfg.FreqHz <= 0 {
		t.Errorf("normalized FreqHz invalid: %v", cfg.FreqHz)
	}
	if math.IsNaN(cfg.EdgeRAMFactor) || math.IsInf(cfg.EdgeRAMFactor, 0) || cfg.EdgeRAMFactor <= 0 {
		t.Errorf("normalized EdgeRAMFactor invalid: %v", cfg.EdgeRAMFactor)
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
