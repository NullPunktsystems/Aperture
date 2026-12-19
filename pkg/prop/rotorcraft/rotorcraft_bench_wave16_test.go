package rotorcraft_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/prop/rotorcraft"
)

func benchQuadConfig() rotorcraft.RotorConfig {
	return rotorcraft.RotorConfig{
		NumRotors:    4,
		RadiusM:      0.38,
		NumBlades:    3,
		MeanChordM:   0.032,
		TipSpeedMS:   82.0,
		Cd0Blade:     0.012,
		InducedKappa: 1.15,
		SwirlFactor:  0.03,
		DownloadFrac: 0.04,
		MotorESCEff:  0.86,
	}
}

func TestRotorcraftFiniteGuards(t *testing.T) {
	q := benchQuadConfig()
	if _, err := rotorcraft.EvaluateHover(q, math.NaN(), 0, 1.225); err == nil {
		t.Fatal("expected error for NaN mass")
	}
	if _, err := rotorcraft.EvaluateHover(q, -5.0, 0, 1.225); err == nil {
		t.Fatal("expected error for negative mass")
	}
}

func BenchmarkRotorcraftEvaluateHover(b *testing.B) {
	q := benchQuadConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		res, err := rotorcraft.EvaluateHover(q, 12.0, 500.0, 0)
		if err != nil || res.TotalElecPowerW <= 0 {
			b.Fatalf("EvaluateHover: %v", err)
		}
	}
}

func BenchmarkRotorcraftEvaluateForwardPower(b *testing.B) {
	q := benchQuadConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		res, err := rotorcraft.EvaluateForwardRotorPower(q, 12.0, 18.0, 0.14, 500.0, 0)
		if err != nil || res.TotalElecPowerW <= 0 {
			b.Fatalf("EvaluateForwardRotorPower: %v", err)
		}
	}
}
