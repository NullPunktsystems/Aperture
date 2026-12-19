package flight

import (
	"math"
	"testing"
)

func TestClampFlightNaNSafe_R4(t *testing.T) {
	if got := clampFlight(math.NaN(), -10, 10); math.IsNaN(got) || got != 0 {
		t.Fatalf("clampFlight(NaN, -10, 10) = %v, want 0", got)
	}
	if got := clampFlight(math.NaN(), 2, 10); math.IsNaN(got) || got != 2 {
		t.Fatalf("clampFlight(NaN, 2, 10) = %v, want 2", got)
	}
}
