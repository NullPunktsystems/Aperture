package acoustics

import (
	"math"
	"testing"
)

func TestAcousticsNaNInfAndNegativeHumiditySafety(t *testing.T) {
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -100, 0} {
		v := AWeightingDB(f)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("AWeightingDB(%v) returned non-finite %v", f, v)
		}
	}
	if v := AWeightingDB(1000.0); math.Abs(v) > 0.1 {
		t.Fatalf("AWeightingDB(1000 Hz) = %v, want ~0 dB", v)
	}

	badCases := [][4]float64{
		{math.NaN(), 293.15, 101325, 50},
		{1000, math.NaN(), 101325, 50},
		{1000, 293.15, math.NaN(), 50},
		{1000, 293.15, 101325, math.NaN()},
		{math.Inf(1), 293.15, 101325, 50},
		{1000, 293.15, 101325, -50.0},
		{1000, 293.15, 101325, 500.0},
	}
	for _, tc := range badCases {
		v := AtmosphericAbsorptionDBPerM(tc[0], tc[1], tc[2], tc[3])
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			t.Fatalf("AtmosphericAbsorptionDBPerM(%v) returned invalid %v", tc, v)
		}
	}
}
