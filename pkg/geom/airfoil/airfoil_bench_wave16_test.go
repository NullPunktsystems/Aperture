package airfoil

import (
	"math"
	"testing"
)

func TestAirfoilFiniteGuards(t *testing.T) {
	if _, err := Biconvex(math.NaN(), 0, 32); err == nil {
		t.Fatal("expected error for NaN thickness")
	}
	if _, err := Diamond(-0.1, 0.5, 32); err == nil {
		t.Fatal("expected error for negative thickness")
	}
}

func BenchmarkAirfoilNACA4(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sec := NACA4(0.02, 0.4, 0.12, 65, true)
		if sec == nil || len(sec.Upper) == 0 {
			b.Fatal("empty NACA4")
		}
	}
}

func BenchmarkAirfoilFromCST(b *testing.B) {
	upper := []float64{0.18, 0.22, 0.19, 0.16, 0.14}
	lower := []float64{-0.16, -0.18, -0.14, -0.10, -0.06}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sec, err := FromCST("cst_bench", upper, lower, 0.5, 1.0, 0.002, 65)
		if err != nil || sec == nil {
			b.Fatalf("FromCST: %v", err)
		}
	}
}
