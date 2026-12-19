package compgeom

import (
	"math"
	"testing"
)

func TestFairingAndTrimNaNSafety(t *testing.T) {
	if got := karmanEnvelope(math.NaN(), 0, 1, 2, 3); got != 0 {
		t.Fatalf("karmanEnvelope(NaN) = %v, want 0", got)
	}
	if got := karmanEnvelope(math.Inf(1), 0, 1, 2, 3); got != 0 {
		t.Fatalf("karmanEnvelope(+Inf) = %v, want 0", got)
	}
	if got := clampF64(math.NaN(), -2.0, 4.0); got != -2.0 {
		t.Fatalf("clampF64(NaN, -2, 4) = %v, want -2.0", got)
	}
}
