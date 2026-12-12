package atmo

import (
	"math"
	"testing"
)

func TestAtmoDelegationSmoke(t *testing.T) {
	st := DefaultISA().Sample(0)
	if math.Abs(st.T-T0) > 1e-6 || math.Abs(st.P-P0) > 1e-3 {
		t.Fatalf("unexpected SL ISA state: %+v", st)
	}
	hot := NewMIL310(MIL310Hot1Pct).Sample(0)
	if hot.T <= T0 {
		t.Fatalf("expected hot-day temperature > T0, got %v", hot.T)
	}
	turb := NewTurbulence(TurbulenceConfig{Model: TurbDryden, Severity: 1, Seed: 7})
	s := turb.Step(0.01, 100.0, 500.0, 10.0)
	if math.IsNaN(s.WindNED[0]) {
		t.Fatalf("unexpected NaN turbulence sample")
	}
}
