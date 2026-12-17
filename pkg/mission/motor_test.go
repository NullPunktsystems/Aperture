package mission

import (
	"math"
	"strings"
	"testing"
)

func TestMotorRASPAndRockSimRoundTripAndMassDepletion(t *testing.T) {
	const raspData = `; AeroTech K550W test motor
K550W 54.0 410.0 P 0.850 1.520 AeroTech
  0.000 0.0
  0.050 640.0
  0.500 700.0
  1.500 600.0
  2.800 420.0
  3.300 0.0
`
	m, err := ParseMotorFile("k550w.eng", []byte(raspData))
	if err != nil {
		t.Fatalf("ParseMotorFile(.eng): %v", err)
	}
	if m.Name != "K550W" || m.Manufacturer != "AeroTech" || m.Format != "rasp" {
		t.Fatalf("unexpected motor metadata: %+v", m)
	}
	if math.Abs(m.DryMassKg-0.670) > 1e-6 {
		t.Fatalf("DryMassKg = %.4f, want 0.670", m.DryMassKg)
	}
	if m.ImpulseClass != "K" || m.TotalImpulseNs < 1600 || m.TotalImpulseNs > 2000 {
		t.Fatalf("unexpected impulse: class=%s total=%.1f Ns", m.ImpulseClass, m.TotalImpulseNs)
	}

	// Verify monotonic time-varying mass depletion from wet to dry.
	m0 := m.MassAt(0)
	mMid := m.MassAt(1.65)
	mEnd := m.MassAt(m.BurnTimeS)
	mPost := m.MassAt(m.BurnTimeS + 5.0)
	if math.Abs(m0-m.TotalMassKg) > 1e-6 || math.Abs(mEnd-m.DryMassKg) > 1e-6 || math.Abs(mPost-m.DryMassKg) > 1e-6 {
		t.Fatalf("unexpected mass endpoints: m0=%.4f mEnd=%.4f mPost=%.4f", m0, mEnd, mPost)
	}
	if !(m0 > mMid && mMid > mEnd) {
		t.Fatalf("expected strictly decreasing mass during burn: %.4f -> %.4f -> %.4f", m0, mMid, mEnd)
	}
	if m.ThrustAt(-0.1) != 0 || m.ThrustAt(m.BurnTimeS+0.1) != 0 {
		t.Fatalf("expected 0 thrust outside burn window")
	}

	// RASP round-trip.
	raspOut, err := FormatRASP(m)
	if err != nil {
		t.Fatalf("FormatRASP: %v", err)
	}
	mRasp2, err := ParseRASP(strings.NewReader(raspOut))
	if err != nil {
		t.Fatalf("ParseRASP round-trip: %v", err)
	}
	if math.Abs(mRasp2.TotalImpulseNs-m.TotalImpulseNs) > 1.0 {
		t.Fatalf("RASP round-trip impulse drift: %.2f vs %.2f", mRasp2.TotalImpulseNs, m.TotalImpulseNs)
	}

	// RockSim (.rse) XML round-trip.
	rseOut, err := FormatRockSim(m)
	if err != nil {
		t.Fatalf("FormatRockSim: %v", err)
	}
	mRse, err := ParseMotorFile("k550w.rse", []byte(rseOut))
	if err != nil {
		t.Fatalf("ParseMotorFile(.rse): %v", err)
	}
	if mRse.Format != "rocksim" || mRse.Name != "K550W" {
		t.Fatalf("unexpected rocksim metadata: %+v", mRse)
	}
	if math.Abs(mRse.TotalImpulseNs-m.TotalImpulseNs) > 1.0 {
		t.Fatalf("RockSim round-trip impulse drift: %.2f vs %.2f", mRse.TotalImpulseNs, m.TotalImpulseNs)
	}
	if math.Abs(mRse.MassAt(1.65)-mMid) > 0.02 {
		t.Fatalf("RockSim mass depletion mismatch at mid-burn: %.4f vs %.4f", mRse.MassAt(1.65), mMid)
	}
}

func TestMotorMalformedInputsRejected(t *testing.T) {
	badCases := []struct {
		name string
		file string
		data string
	}{
		{"empty", "a.eng", ""},
		{"bad_header", "a.eng", "BAD 54.0 410.0\n0.0 0.0\n1.0 10.0\n"},
		{"negative_thrust", "a.eng", "M1 54.0 410.0 P 0.5 1.0 Mfg\n0.0 0.0\n0.5 -10.0\n1.0 0.0\n"},
		{"xml_xxe_doctype", "a.rse", `<!DOCTYPE foo [<!ENTITY xxe "bad">]><engine-database/>`},
		{"xml_missing_samples", "a.rse", `<engine-database><engine-list><engine code="X1" mfg="M" dia="54" len="300" initWt="1000" propWt="500"><data></data></engine></engine-list></engine-database>`},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseMotorFile(tc.file, []byte(tc.data)); err == nil {
				t.Fatalf("expected error for malformed motor %q, got nil", tc.name)
			}
		})
	}
}
