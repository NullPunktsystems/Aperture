package l1

import (
	"math"
	"testing"
)

func TestClamp01NaNSafe_R4(t *testing.T) {
	if got := clamp01(math.NaN()); math.IsNaN(got) || got != 0 {
		t.Fatalf("clamp01(NaN) = %v, want 0", got)
	}
}
