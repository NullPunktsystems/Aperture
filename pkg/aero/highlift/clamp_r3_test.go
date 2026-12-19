package highlift

import (
	"math"
	"testing"
)

func TestClampNaNSafe_R3_6(t *testing.T) {
	if got := clamp(math.NaN(), 0, 1); math.IsNaN(got) || got != 0 {
		t.Fatalf("clamp(NaN, 0, 1) = %v, want 0", got)
	}
}
