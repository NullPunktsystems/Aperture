package propulsion_drag

import (
	"math"
	"testing"
)

func TestClampNaNSafe_R4(t *testing.T) {
	if got := clamp(math.NaN(), 0.1, 2.0); math.IsNaN(got) || got != 0.1 {
		t.Fatalf("clamp(NaN, 0.1, 2.0) = %v, want 0.1", got)
	}
}
