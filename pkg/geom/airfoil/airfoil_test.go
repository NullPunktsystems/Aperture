package airfoil

import (
	"bytes"
	"math"
	"testing"
)

func TestNACA4MetricsAndSeligRoundTrip(t *testing.T) {
	af, err := NACA4Code("2412", 65, true)
	if err != nil {
		t.Fatalf("NACA4Code failed: %v", err)
	}
	if math.Abs(af.ThicknessRatio-0.12) > 0.002 {
		t.Fatalf("NACA 2412 thickness=%g, want ~0.12", af.ThicknessRatio)
	}
	if math.Abs(af.CamberRatio-0.02) > 0.001 {
		t.Fatalf("NACA 2412 camber=%g, want ~0.02", af.CamberRatio)
	}
	if af.TEGap > 1e-12 {
		t.Fatalf("expected closed TE, got gap=%g", af.TEGap)
	}

	var buf bytes.Buffer
	if err := af.WriteSelig(&buf); err != nil {
		t.Fatalf("WriteSelig failed: %v", err)
	}
	parsed, err := ParseSelig(&buf)
	if err != nil {
		t.Fatalf("ParseSelig failed: %v", err)
	}
	if math.Abs(parsed.ThicknessRatio-af.ThicknessRatio) > 1e-4 {
		t.Fatalf("Selig round-trip thickness mismatch: %g vs %g", parsed.ThicknessRatio, af.ThicknessRatio)
	}
}

func TestCSTFitRoundTrip(t *testing.T) {
	orig, _ := NACA4Code("0012", 65, true)
	uW, err := FitCST(orig.Upper, 6, 0.5, 1.0, 0)
	if err != nil {
		t.Fatalf("FitCST upper failed: %v", err)
	}
	lW, err := FitCST(orig.Lower, 6, 0.5, 1.0, 0)
	if err != nil {
		t.Fatalf("FitCST lower failed: %v", err)
	}
	rebuilt, err := FromCST("CST-0012", uW, lW, 0.5, 1.0, 0, 65)
	if err != nil {
		t.Fatalf("FromCST failed: %v", err)
	}
	for i := range orig.Upper {
		if d := orig.Upper[i].Dist(rebuilt.Upper[i]); d > 5e-4 {
			t.Fatalf("CST fit max error exceeded at %d: %g", i, d)
		}
	}
}

func TestAirfoilFamilies(t *testing.T) {
	n5, err := NACA5Code("23012", 49, true)
	if err != nil || math.Abs(n5.ThicknessRatio-0.12) > 0.003 {
		t.Fatalf("NACA5 23012 failed: err=%v t=%v", err, n5)
	}
	n6, err := NACA6("64A012", 0.12, 0.2, 49)
	if err != nil || n6.ThicknessRatio < 0.10 {
		t.Fatalf("NACA6 failed: err=%v", err)
	}
	sc2, err := SupercriticalSC2("SC(2)-0714", 49)
	if err != nil || sc2.ThicknessRatio < 0.11 {
		t.Fatalf("SC(2) failed: err=%v t=%g", err, sc2.ThicknessRatio)
	}
	bi, err := Biconvex(0.06, 0, 49)
	if err != nil || math.Abs(bi.ThicknessRatio-0.06) > 1e-3 {
		t.Fatalf("Biconvex 6%% failed: err=%v t=%g", err, bi.ThicknessRatio)
	}
	di, err := Diamond(0.06, 0.5, 49)
	if err != nil || math.Abs(di.ThicknessRatio-0.06) > 1e-3 {
		t.Fatalf("Diamond 6%% failed: err=%v t=%g", err, di.ThicknessRatio)
	}
}
