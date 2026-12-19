package fcs

import (
	"math"
	"testing"
)

func TestClampScalarNaNSafe_R3_6(t *testing.T) {
	if got := clampScalar(math.NaN(), -30, 30); math.IsNaN(got) || got != 0 {
		t.Fatalf("clampScalar(NaN, -30, 30) = %v, want 0", got)
	}
	if got := clampScalar(math.NaN(), 5, 10); math.IsNaN(got) || got != 5 {
		t.Fatalf("clampScalar(NaN, 5, 10) = %v, want 5", got)
	}
	if got := clampScalar(math.NaN(), -10, -2); math.IsNaN(got) || got != -2 {
		t.Fatalf("clampScalar(NaN, -10, -2) = %v, want -2", got)
	}
}
