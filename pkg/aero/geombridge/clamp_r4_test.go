package geombridge

import (
	"math"
	"testing"
)

func TestClampBridgeNaNInBounds_R4(t *testing.T) {
	if got := clampBridge(math.NaN(), 0.5, 2.0); math.IsNaN(got) || got != 0.5 {
		t.Fatalf("clampBridge(NaN, 0.5, 2.0) = %v, want 0.5", got)
	}
	if got := clampBridge(math.NaN(), -2.0, -0.5); math.IsNaN(got) || got != -0.5 {
		t.Fatalf("clampBridge(NaN, -2.0, -0.5) = %v, want -0.5", got)
	}
}
