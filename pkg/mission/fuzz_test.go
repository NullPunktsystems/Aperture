package mission

import (
	"math"
	"testing"
)

func assertMotorFinite(t *testing.T, m *RocketMotor) {
	t.Helper()
	if m == nil {
		return
	}
	check := func(name string, v float64) {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("motor field %s is non-finite: %v", name, v)
		}
	}
	check("DiameterM", m.DiameterM)
	check("LengthM", m.LengthM)
	check("TotalMassKg", m.TotalMassKg)
	check("PropMassKg", m.PropMassKg)
	check("DryMassKg", m.DryMassKg)
	check("BurnTimeS", m.BurnTimeS)
	check("TotalImpulseNs", m.TotalImpulseNs)
	check("AvgThrustN", m.AvgThrustN)
	check("PeakThrustN", m.PeakThrustN)
	check("SpecificImpulseS", m.SpecificImpulseS)
	for i, s := range m.Samples {
		check("Sample.TimeS", s.TimeS)
		check("Sample.ThrustN", s.ThrustN)
		check("Sample.MassKg", s.MassKg)
		if s.ThrustN < 0 {
			t.Fatalf("sample[%d] negative thrust %v", i, s.ThrustN)
		}
	}
}

func FuzzMotorParsers(f *testing.F) {
	f.Add("sample.eng", []byte("; comment\nG80 29 124 4-7-10 0.062 0.125 AeroTech\n0.05 90.0\n0.50 85.0\n1.40 0.0\n"))
	f.Add("sample.rse", []byte(`<engine-database><engine-list><engine code="H128" mfg="AeroTech" dia="29" len="194" initWt="196" propWt="92" delays="6"><data><eng-data t="0.05" f="140" m="90"/><eng-data t="1.2" f="0" m="0"/></data></engine></engine-list></engine-database>`))
	f.Add("bad.eng", []byte("X1 NaN Inf 0 -1 -2 Bad\n0.1 Inf\n"))
	f.Add("bad.rse", []byte(`<engine-database><truncated`))
	f.Add("", []byte{})

	f.Fuzz(func(t *testing.T, filename string, data []byte) {
		if len(data) > 256*1024 || len(filename) > 128 {
			return
		}
		if m, err := ParseMotorFile(filename, data); err == nil {
			assertMotorFinite(t, m)
		}
		if m, err := ParseRASPBytes(data); err == nil {
			assertMotorFinite(t, m)
		}
		if m, err := ParseRockSimBytes(data); err == nil {
			assertMotorFinite(t, m)
		}
	})
}
