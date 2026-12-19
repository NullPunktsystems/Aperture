package oei_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/flight/oei"
)

func TestOEIFiniteGuards(t *testing.T) {
	cfg := twinPropBaselineConfig()
	if _, err := oei.SolveEquilibrium(cfg, math.NaN()); err == nil {
		t.Fatal("expected error for NaN airspeed")
	}
	if _, err := oei.SolveEquilibrium(cfg, 0); err == nil {
		t.Fatal("expected error for zero airspeed")
	}
}

func BenchmarkOEISolveEquilibrium(b *testing.B) {
	cfg := twinPropBaselineConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		res, err := oei.SolveEquilibrium(cfg, 45.0+float64(i%20))
		if err != nil || res == nil {
			b.Fatalf("SolveEquilibrium: %v", err)
		}
	}
}

func BenchmarkOEISolveVMC(b *testing.B) {
	cfg := twinPropBaselineConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		res, err := oei.SolveVMC(cfg)
		if err != nil || res == nil {
			b.Fatalf("SolveVMC: %v", err)
		}
	}
}

func BenchmarkOEIAnalyzeCriticalEngine(b *testing.B) {
	cfg := twinPropBaselineConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		rep, err := oei.AnalyzeCriticalEngine(cfg)
		if err != nil || rep == nil {
			b.Fatalf("AnalyzeCriticalEngine: %v", err)
		}
	}
}
