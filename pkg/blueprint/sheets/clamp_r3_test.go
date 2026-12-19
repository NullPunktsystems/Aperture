package sheets

import (
	"math"
	"testing"
)

func TestClampFloatNaNSafe_R3_6(t *testing.T) {
	if got := clampFloat(math.NaN(), 0, 100); math.IsNaN(got) || got != 0 {
		t.Fatalf("clampFloat(NaN, 0, 100) = %v, want 0", got)
	}
}
