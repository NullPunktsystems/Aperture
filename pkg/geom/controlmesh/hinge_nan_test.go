package controlmesh

import (
	"math"
	"testing"
)

func TestClampNaNSafety(t *testing.T) {
	if got := clamp(math.NaN(), 0.2, 0.8); got != 0.2 {
		t.Fatalf("clamp(NaN, 0.2, 0.8) = %v, want 0.2", got)
	}
}
