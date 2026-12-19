package ducted

import (
	"math"
	"testing"
)

func benchEDFGeom() ShroudGeometry {
	return ShroudGeometry{
		RotorDiameterM:      0.30,
		HubDiameterRatio:    0.25,
		InletLipRadiusRatio: 0.08,
		DiffuserAreaRatio:   1.12,
		ChordToDiameter:     0.55,
		TipClearanceRatio:   0.003,
		ShroudCd0:           0.0085,
		NumBlades:           7,
		Solidity:            0.22,
		BladeCd0:            0.014,
		MotorEfficiency:     0.90,
	}
}

func TestDuctedFiniteAndNegativeRPMGuards(t *testing.T) {
	g := benchEDFGeom()
	if _, err := EvaluateDuctedFan(g, DuctedOperatingPoint{AirspeedMS: 0, RhoKgM3: 1.225, RPM: -5000, ShaftPowerW: 4500}); err == nil {
		t.Fatal("expected error for negative RPM")
	}
	if _, err := EvaluateDuctedFan(g, DuctedOperatingPoint{AirspeedMS: math.NaN(), RhoKgM3: 1.225, RPM: 14000, ShaftPowerW: 4500}); err == nil {
		t.Fatal("expected error for NaN airspeed")
	}
}

func BenchmarkEvaluateDuctedFan(b *testing.B) {
	g := benchEDFGeom()
	op := DuctedOperatingPoint{AirspeedMS: 25, RhoKgM3: 1.225, RPM: 14000, ShaftPowerW: 4500}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		res, err := EvaluateDuctedFan(g, op)
		if err != nil || res.NetThrustN <= 0 {
			b.Fatalf("EvaluateDuctedFan: %v", err)
		}
	}
}
