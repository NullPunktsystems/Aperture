package airfoil

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func assertSectionFinite(t *testing.T, label string, sec *Section) {
	t.Helper()
	if sec == nil {
		return
	}
	check := func(v float64) {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("%s returned non-finite scalar %v", label, v)
		}
	}
	check(sec.Chord)
	check(sec.ThicknessRatio)
	check(sec.MaxThickX)
	check(sec.CamberRatio)
	check(sec.MaxCamberX)
	check(sec.LERadius)
	check(sec.TEGap)
	for i, p := range sec.Points {
		if math.IsNaN(p.X) || math.IsInf(p.X, 0) || math.IsNaN(p.Y) || math.IsInf(p.Y, 0) {
			t.Fatalf("%s point[%d] non-finite: %+v", label, i, p)
		}
	}
	for i, p := range sec.Upper {
		if math.IsNaN(p.X) || math.IsInf(p.X, 0) || math.IsNaN(p.Y) || math.IsInf(p.Y, 0) {
			t.Fatalf("%s upper[%d] non-finite: %+v", label, i, p)
		}
	}
	for i, p := range sec.Lower {
		if math.IsNaN(p.X) || math.IsInf(p.X, 0) || math.IsNaN(p.Y) || math.IsInf(p.Y, 0) {
			t.Fatalf("%s lower[%d] non-finite: %+v", label, i, p)
		}
	}
}

func FuzzAirfoilDatParser(f *testing.F) {
	f.Add("NACA 0012\n1.0 0.0\n0.5 0.06\n0.0 0.0\n0.5 -0.06\n1.0 0.0\n0.9 -0.01\n", "0012")
	f.Add("NACA 2412\n1.0 0.001\n0.7 0.05\n0.3 0.08\n0.0 0.0\n0.3 -0.04\n0.7 -0.02\n1.0 -0.001\n", "2412")
	f.Add("BAD NAN\n1.0 0.0\nNaN 0.05\n0.0 0.0\nInf -0.05\n1.0 0.0\n0.5 0.0\n", "23012")
	f.Add("", "64A010")
	f.Add("1e308 1e308\n-1e308 -1e308\n0 0\n0 0\n0 0\n0 0\n", "9999")

	f.Fuzz(func(t *testing.T, dat string, code string) {
		if len(dat) > 64*1024 || len(code) > 64 {
			return
		}
		if sec, err := ParseSelig(strings.NewReader(dat)); err == nil {
			assertSectionFinite(t, "ParseSelig", sec)
		}
		if sec, err := NACA4Code(code, 33, true); err == nil {
			assertSectionFinite(t, "NACA4Code", sec)
		}
		if sec, err := NACA5Code(code, 33, true); err == nil {
			assertSectionFinite(t, "NACA5Code", sec)
		}
		for _, typ := range []string{"naca4", "naca5", "naca6", "biconvex", "diamond"} {
			if sec, err := FromSpec(model.AirfoilSpec{Type: typ, Code: code, ThickMax: 0.12}, 33); err == nil {
				assertSectionFinite(t, "FromSpec("+typ+")", sec)
			}
		}
	})
}
