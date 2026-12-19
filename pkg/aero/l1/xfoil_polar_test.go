package l1

import (
	"math"
	"strings"
	"testing"
)

const sampleXFOILType1Re100k = `
       XFOIL         Version 6.99

 Calculated polar for: NACA 2412

 1 1 Reynolds number fixed          Mach number fixed

 xtrf =   1.000 (top)        1.000 (bottom)
 Mach =   0.000     Re =     0.100 e 6     Ncrit =   9.000

  alpha    CL        CD       CDp       CM     Top_Xtr  Bot_Xtr
 ------ -------- --------- --------- -------- -------- --------
  4.000   0.6420   0.01580   0.00610  -0.0520   0.5200   1.0000
 -2.000   0.0250   0.01490   0.00520  -0.0510   0.9800   0.3800
  0.000   0.2350   0.01380   0.00460  -0.0525   0.8500   0.9200
  2.000   0.4400   0.01420   0.00500  -0.0528   0.6800   1.0000
  8.000   1.0200   0.02150   0.01100  -0.0480   0.2200   1.0000
  # comment line should be ignored
  0.000   0.2350   0.01380   0.00460  -0.0525   0.8500   0.9200
  bad     nan      inf       0.00000   0.0000   1.0000   1.0000
`

const sampleXFLR5Type1Re1M = `
xflr5 v6.48

 Calculated polar for: NACA 2412

 1 1 Reynolds number fixed          Mach number fixed

 xtrf =   1.000 (top)        1.000 (bottom)
 Mach =   0.000     Re =     1.000 e 6     Ncrit =   9.000

  alpha     CL        CD       CDp       Cm    Top Xtr Bot Xtr   Cpmin    Chinge    XCp
 ------- -------- --------- --------- -------- ------- ------- -------- --------- ---------
 -2.000   0.0280   0.00620   0.00140  -0.0530  0.7200  0.2900  -0.4100   0.0000    2.1000
  0.000   0.2450   0.00560   0.00120  -0.0540  0.5800  0.6600  -0.5200   0.0000    0.4700
  2.000   0.4620   0.00590   0.00130  -0.0542  0.4400  0.8600  -0.8400   0.0000    0.3650
  4.000   0.6780   0.00680   0.00170  -0.0538  0.3100  0.9700  -1.2600   0.0000    0.3280
  8.000   1.0950   0.01020   0.00380  -0.0510  0.1100  1.0000  -2.3400   0.0000    0.2960
`

const sampleXFOILType2 = `
       XFOIL         Version 6.99

 Calculated polar for: Clark-Y

 2 1 Reynolds number fixed (Re*sqrt(Cl))   Mach number fixed

 Mach =   0.000     Re =     0.200 e 6     Ncrit =   9.000

  alpha    CL        CD       CDp       CM     Top_Xtr  Bot_Xtr
 ------ -------- --------- --------- -------- -------- --------
  0.000   0.3600   0.01120   0.00320  -0.0780   0.6500   0.9800
  4.000   0.7800   0.01350   0.00440  -0.0750   0.3800   1.0000
  8.000   1.1600   0.01880   0.00850  -0.0710   0.1600   1.0000
`

func TestParseXFOILAndXFLR5MultiRePolar(t *testing.T) {
	p1, err := ParseXFOILPolar(strings.NewReader(sampleXFOILType1Re100k))
	if err != nil {
		t.Fatalf("ParseXFOILPolar Re=100k: %v", err)
	}
	if p1.AirfoilName != "NACA 2412" {
		t.Fatalf("expected NACA 2412, got %q", p1.AirfoilName)
	}
	if p1.Type != XFOILPolarType1 {
		t.Fatalf("expected Type 1, got %v", p1.Type)
	}
	if math.Abs(p1.Re-100000) > 1.0 {
		t.Fatalf("expected Re=100000, got %.1f", p1.Re)
	}
	// Non-monotonic input should be sorted and deduplicated (5 unique angles).
	if len(p1.Points) != 5 {
		t.Fatalf("expected 5 sorted deduplicated points, got %d", len(p1.Points))
	}
	for i := 1; i < len(p1.Points); i++ {
		if p1.Points[i].AlphaDeg <= p1.Points[i-1].AlphaDeg {
			t.Fatalf("points not strictly ascending at %d", i)
		}
	}

	// Parse concatenated multi-Re set (XFOIL + XFLR5 with extra columns).
	set, err := ParseXFOILPolarSet(strings.NewReader(sampleXFOILType1Re100k + "\n" + sampleXFLR5Type1Re1M))
	if err != nil {
		t.Fatalf("ParseXFOILPolarSet: %v", err)
	}
	if set.Len() != 2 {
		t.Fatalf("expected 2 polars in multi-Re set, got %d", set.Len())
	}
	minRe, maxRe := set.ReRange()
	if math.Abs(minRe-1e5) > 1 || math.Abs(maxRe-1e6) > 1 {
		t.Fatalf("unexpected Re range: [%.0f, %.0f]", minRe, maxRe)
	}

	// Geometric mean Re = sqrt(1e5 * 1e6) = 316,227.77 -> exact midpoint in log-Re!
	midRe := math.Sqrt(1e5 * 1e6)
	smp := set.Eval(2.0*math.Pi/180.0, midRe)
	wantCl := 0.5 * (0.4400 + 0.4620)
	wantCd := 0.5 * (0.01420 + 0.00590)
	if math.Abs(smp.Cl-wantCl) > 1e-4 {
		t.Fatalf("log-Re midpoint Cl=%.5f, want %.5f", smp.Cl, wantCl)
	}
	if math.Abs(smp.Cd-wantCd) > 1e-5 {
		t.Fatalf("log-Re midpoint Cd=%.6f, want %.6f", smp.Cd, wantCd)
	}
	if smp.DClDAlpha < 5.0 || smp.DClDAlpha > 7.5 {
		t.Fatalf("unexpected DClDAlpha=%.3f", smp.DClDAlpha)
	}

	// Boundary clamping should stay finite and flag Clamped.
	lowReSmp := set.Eval(25.0*math.Pi/180.0, 1e4)
	if !lowReSmp.Clamped || math.IsNaN(lowReSmp.Cl) || lowReSmp.Cd <= 0 {
		t.Fatalf("unsafe boundary clamping: %+v", lowReSmp)
	}

	// Type 2 (fixed lift Re*sqrt(Cl)) parsing.
	p2, err := ParseXFOILPolar(strings.NewReader(sampleXFOILType2))
	if err != nil {
		t.Fatalf("ParseXFOILPolar Type 2: %v", err)
	}
	if p2.Type != XFOILPolarType2 {
		t.Fatalf("expected Type 2 polar, got %v", p2.Type)
	}
	if math.Abs(p2.Re-2e5) > 1 {
		t.Fatalf("expected Type 2 Re=200000, got %.1f", p2.Re)
	}
}
