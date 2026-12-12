package flight

import (
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestTelemetryRingOverflowCapAndLinearizeNilGuard(t *testing.T) {
	t.Parallel()

	// Previously pow2Cap > (1<<62) overflowed signed int shift into 0 and looped forever.
	rHuge := NewTelemetryRing((1 << 62) + 123)
	if rHuge == nil || len(rHuge.buf) != (1<<20) {
		t.Fatalf("unexpected capped ring capacity: %d", len(rHuge.buf))
	}
	if !rHuge.Push(TelemetryFrame{TimeS: 1.25}) {
		t.Fatal("Push to capped TelemetryRing failed")
	}
	f, ok := rHuge.Pop()
	if !ok || f.TimeS != 1.25 {
		t.Fatalf("Pop from capped TelemetryRing = (%+v, %v)", f, ok)
	}

	rNeg := NewTelemetryRing(-16)
	if rNeg == nil || len(rNeg.buf) != 1 {
		t.Fatalf("expected capacity 1 for negative pow2Cap, got %d", len(rNeg.buf))
	}

	// Linearize12(nil, ...) must return nil instead of panicking.
	if lm := Linearize12(nil, State6DOF{}, ControlInput{}); lm != nil {
		t.Fatalf("expected nil LinearModel for nil Aircraft6DOF, got %+v", lm)
	}

	// EvaluateFlyingQualities with 5 distinct modes must compute accurate CAP without dangling slice pointer.
	aLon := math3d.NewDenseMat(4, 4)
	// Block 1 (Short Period): lambda = -2 +- 4i -> wn^2 = 20
	aLon.Set(0, 0, -2)
	aLon.Set(0, 1, -4)
	aLon.Set(1, 0, 4)
	aLon.Set(1, 1, -2)
	// Block 2 (Phugoid): lambda = -0.05 +- 0.2i
	aLon.Set(2, 2, -0.05)
	aLon.Set(2, 3, -0.2)
	aLon.Set(3, 2, 0.2)
	aLon.Set(3, 3, -0.05)

	aLat := math3d.NewDenseMat(4, 4)
	// Dutch Roll (-0.3 +- 2i), Roll Subsidence (-3.0), Spiral (-0.01)
	aLat.Set(0, 0, -0.3)
	aLat.Set(0, 1, -2.0)
	aLat.Set(1, 0, 2.0)
	aLat.Set(1, 1, -0.3)
	aLat.Set(2, 2, -3.0)
	aLat.Set(3, 3, -0.01)

	hq, err := EvaluateFlyingQualities(&LinearModel{ALon: aLon, ALat: aLat}, 10.0)
	if err != nil {
		t.Fatalf("EvaluateFlyingQualities: %v", err)
	}
	if len(hq.Modes) != 5 || hq.CAP < 1.99 || hq.CAP > 2.01 {
		t.Fatalf("unexpected HQReport: modes=%d CAP=%.4f (want ~2.0)", len(hq.Modes), hq.CAP)
	}
}
