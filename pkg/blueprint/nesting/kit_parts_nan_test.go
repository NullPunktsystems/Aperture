package nesting

import (
	"math"
	"testing"
)

func TestClampFloatNaNSafety(t *testing.T) {
	if got := clampFloat(math.NaN(), 1.0, 5.0); got != 1.0 {
		t.Fatalf("clampFloat(NaN, 1, 5) = %v, want 1.0", got)
	}
	if got := clampFloat(3.0, 1.0, 5.0); got != 3.0 {
		t.Fatalf("clampFloat(3, 1, 5) = %v, want 3.0", got)
	}
}
