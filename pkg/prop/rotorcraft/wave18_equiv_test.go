package rotorcraft

import (
	"math"
	"testing"
)

func TestWave18GlauertForwardEquivalence(t *testing.T) {
	cfg := RotorConfig{
		NumRotors:     4,
		RadiusM:       0.45,
		NumBlades:     3,
		Solidity:      0.09,
		TipSpeedMS:    155,
		Cd0Blade:      0.012,
		InducedKappa:  1.15,
		SwirlFactor:   0.50,
		CoaxialFactor: 1.0,
		DownloadFrac:  0.06,
		MotorESCEff:   0.86,
	}
	for _, v := range []float64{0, 5, 15, 30} {
		got, err := EvaluateForwardRotorPower(cfg, 25.0, v, 0.18, 500.0, 1.167)
		if err != nil {
			t.Fatalf("v=%v: %v", v, err)
		}
		if v == 0 {
			continue
		}
		// Verify exact Glauert oblique-inflow fixed-point equation residual < 1e-10.
		hov, err := EvaluateHover(cfg, 25.0, 500.0, 1.167)
		if err != nil {
			t.Fatal(err)
		}
		vhT2 := got.TotalThrustN / (2.0 * 1.167 * hov.TotalDiskAreaM2)
		vx := v * math.Cos(got.RotorTiltRad)
		vz := v * math.Sin(got.RotorTiltRad)
		uTot := math.Hypot(vx, vz+got.InducedVelocityMS)
		res := math.Abs(got.InducedVelocityMS - vhT2/uTot)
		if res > 1e-10 {
			t.Fatalf("v=%v: Glauert residual %g > 1e-10", v, res)
		}
	}
}
