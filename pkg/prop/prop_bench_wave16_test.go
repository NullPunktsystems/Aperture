package prop

import (
	"math"
	"testing"
)

func benchBEMTSpec() BEMTPropSpec {
	const rTip = 0.75
	const rHub = 0.12
	stations := make([]BladeStation, 14)
	for i := range stations {
		u := float64(i) / float64(len(stations)-1)
		r := rHub + u*(rTip-rHub)
		stations[i] = BladeStation{
			RadiusM:  r,
			ChordM:   0.095 - 0.045*u,
			TwistRad: (34.0 - 20.0*u) * math.Pi / 180.0,
			ClAlpha:  5.73,
			Cd0:      0.012,
			ClMax:    1.35,
		}
	}
	return BEMTPropSpec{
		NumBlades: 3,
		RadiusM:   rTip,
		HubRadius: rHub,
		Stations:  stations,
	}
}

func TestPropBEMTFiniteAndNegativeRPMGuards(t *testing.T) {
	spec := benchBEMTSpec()
	for _, tc := range []struct {
		name           string
		v0, rho, omega float64
	}{
		{"neg_omega", 20, 1.225, -100},
		{"zero_omega", 20, 1.225, 0},
		{"nan_v0", math.NaN(), 1.225, 220},
		{"inf_rho", 20, math.Inf(1), 220},
	} {
		res := SolveBEMT(spec, tc.v0, tc.rho, tc.omega, 0)
		if math.IsNaN(res.ThrustN) || math.IsInf(res.ThrustN, 0) || res.ThrustN != 0 {
			t.Fatalf("%s: expected zero finite thrust, got %+v", tc.name, res)
		}
	}
}

func BenchmarkPropSolveBEMT_Hover(b *testing.B) {
	spec := benchBEMTSpec()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		res := SolveBEMT(spec, 0, 1.225, 240.0, 0)
		if res.ThrustN <= 0 {
			b.Fatal("expected positive hover thrust")
		}
	}
}

func BenchmarkPropSolveBEMT_Cruise(b *testing.B) {
	spec := benchBEMTSpec()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		res := SolveBEMT(spec, 55.0, 1.0, 260.0, 0.08)
		if math.IsNaN(res.ThrustN) {
			b.Fatal("NaN cruise thrust")
		}
	}
}
