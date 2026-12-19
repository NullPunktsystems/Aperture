package export

import (
	"math"
	"testing"
)

func TestExportClampsNaNSafe_R4(t *testing.T) {
	if got := clampNorm(math.NaN()); math.IsNaN(got) || got != 0 {
		t.Fatalf("clampNorm(NaN) = %v, want 0", got)
	}
	if got := clampRange(math.NaN(), 5, 10); math.IsNaN(got) || got != 5 {
		t.Fatalf("clampRange(NaN, 5, 10) = %v, want 5", got)
	}
}
