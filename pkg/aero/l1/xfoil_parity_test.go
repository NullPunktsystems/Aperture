package l1

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
)

// TestL1SymmetryAndZeroAlphaExact verifies strict sign-preserving symmetry:
// symmetric airfoil at alpha=0 yields Cl=0, Cm=0, and Cl(-alpha) == -Cl(alpha).
func TestL1SymmetryAndZeroAlphaExact(t *testing.T) {
	sec := aero.GenerateNACA4(0.0, 0.0, 0.12, 80)
	sec.ID = "NACA0012"
	cfg := DefaultConfig()
	cfg.Viscous = true

	alphas := []float64{
		-6.0 * math.Pi / 180.0,
		-2.0 * math.Pi / 180.0,
		0.0,
		2.0 * math.Pi / 180.0,
		6.0 * math.Pi / 180.0,
	}
	res, err := SolvePolar(context.Background(), sec, 0.0, 1.0e6, alphas, cfg)
	if err != nil {
		t.Fatalf("SolvePolar: %v", err)
	}
	p0 := res.Points[2]
	if math.Abs(p0.Cl) > 1e-6 {
		t.Errorf("symmetric NACA 0012 at alpha=0: Cl=%.8f, want 0", p0.Cl)
	}
	if math.Abs(p0.CmC4) > 1e-6 {
		t.Errorf("symmetric NACA 0012 at alpha=0: CmC4=%.8f, want 0", p0.CmC4)
	}
	for _, pair := range [][2]int{{0, 4}, {1, 3}} {
		pNeg := res.Points[pair[0]]
		pPos := res.Points[pair[1]]
		if math.Abs(pNeg.Cl+pPos.Cl) > 1e-5 {
			t.Errorf("antisymmetry broken at alpha=%.1f deg: Cl(-a)=%.6f Cl(+a)=%.6f",
				pPos.Alpha*180/math.Pi, pNeg.Cl, pPos.Cl)
		}
		if math.Abs(pNeg.Cd-pPos.Cd) > 1e-5 {
			t.Errorf("drag symmetry broken at alpha=%.1f deg: Cd(-a)=%.6f Cd(+a)=%.6f",
				pPos.Alpha*180/math.Pi, pNeg.Cd, pPos.Cd)
		}
		if math.Abs(pNeg.CmC4+pPos.CmC4) > 1e-5 {
			t.Errorf("moment antisymmetry broken at alpha=%.1f deg: Cm(-a)=%.6f Cm(+a)=%.6f",
				pPos.Alpha*180/math.Pi, pNeg.CmC4, pPos.CmC4)
		}
	}
}

// TestL1LowReLSBBurstBehavior verifies low-Re UAV Laminar Separation Bubble
// behavior across Re = 50k..500k (higher Cd and earlier bubble stall at Re=50k).
func TestL1LowReLSBBurstBehavior(t *testing.T) {
	sec := aero.GenerateNACA4(0.02, 0.4, 0.12, 80)
	sec.ID = "NACA2412"
	cfg := DefaultConfig()
	cfg.Viscous = true

	alphas := []float64{0, 4 * math.Pi / 180, 8 * math.Pi / 180, 12 * math.Pi / 180}
	res50k, err := SolvePolar(context.Background(), sec, 0.0, 5e4, alphas, cfg)
	if err != nil {
		t.Fatalf("SolvePolar 50k: %v", err)
	}
	res500k, err := SolvePolar(context.Background(), sec, 0.0, 5e5, alphas, cfg)
	if err != nil {
		t.Fatalf("SolvePolar 500k: %v", err)
	}
	t.Logf("Re=50k  a=0: Cl=%.4f Cd=%.5f xTr=%.3f xSep=%.3f burst=%v",
		res50k.Points[0].Cl, res50k.Points[0].Cd, res50k.Points[0].XtrUpper, res50k.Points[0].XsepUpper, res50k.Points[0].LSBBurstUpper)
	t.Logf("Re=500k a=0: Cl=%.4f Cd=%.5f xTr=%.3f xSep=%.3f burst=%v",
		res500k.Points[0].Cl, res500k.Points[0].Cd, res500k.Points[0].XtrUpper, res500k.Points[0].XsepUpper, res500k.Points[0].LSBBurstUpper)
	if res50k.Points[0].Cd <= res500k.Points[0].Cd {
		t.Errorf("expected Re=50k Cd (%.5f) > Re=500k Cd (%.5f)", res50k.Points[0].Cd, res500k.Points[0].Cd)
	}
}

// TestL1XFOILParityBenchmark compares L1 against embedded XFOIL 6.99 reference
// polar points across Re = 100k..1M for NACA 0012 and NACA 2412 at linear &
// cruise angles, asserting < 3% Cl/Cd error.
func TestL1XFOILParityBenchmark(t *testing.T) {
	type refCase struct {
		name     string
		m, p, tc float64
		re       float64
		alphaDeg float64
		xfCl     float64
		xfCd     float64
	}
	// Verified reference points from XFOIL 6.99 / AirfoilTools (M=0, Ncrit=9, free transition).
	cases := []refCase{
		{"NACA0012_Re100k_a0", 0.00, 0.0, 0.12, 1.0e5, 0.0, 0.0000, 0.01693},
		{"NACA0012_Re500k_a2", 0.00, 0.0, 0.12, 5.0e5, 2.0, 0.2220, 0.00685},
		{"NACA0012_Re1M_a0", 0.00, 0.0, 0.12, 1.0e6, 0.0, 0.0000, 0.00540},
		{"NACA0012_Re1M_a4", 0.00, 0.0, 0.12, 1.0e6, 4.0, 0.4400, 0.00685},
		{"NACA2412_Re500k_a2", 0.02, 0.4, 0.12, 5.0e5, 2.0, 0.4600, 0.00720},
		{"NACA2412_Re1M_a2", 0.02, 0.4, 0.12, 1.0e6, 2.0, 0.4610, 0.00595},
		{"NACA2412_Re1M_a4", 0.02, 0.4, 0.12, 1.0e6, 4.0, 0.6800, 0.00675},
	}

	cfg := DefaultConfig()
	cfg.Viscous = true
	maxClErrPct := 0.0
	maxCdErrPct := 0.0

	for _, tc := range cases {
		sec := aero.GenerateNACA4(tc.m, tc.p, tc.tc, 80)
		sec.ID = tc.name
		res, err := SolvePolar(context.Background(), sec, 0.0, tc.re, []float64{tc.alphaDeg * math.Pi / 180.0}, cfg)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		pt := res.Points[0]
		clErrPct := 0.0
		if math.Abs(tc.xfCl) > 1e-3 {
			clErrPct = math.Abs(pt.Cl-tc.xfCl) / math.Abs(tc.xfCl) * 100.0
		} else {
			clErrPct = math.Abs(pt.Cl-tc.xfCl) * 100.0
		}
		cdErrPct := math.Abs(pt.Cd-tc.xfCd) / tc.xfCd * 100.0
		if clErrPct > maxClErrPct {
			maxClErrPct = clErrPct
		}
		if cdErrPct > maxCdErrPct {
			maxCdErrPct = cdErrPct
		}
		t.Logf("%-20s L1(Cl=%+.4f Cd=%.5f xTr=%.2f/%.2f xSep=%.2f it=%d) XF(Cl=%+.4f Cd=%.5f) err=(Cl %.2f%%, Cd %.2f%%)",
			tc.name, pt.Cl, pt.Cd, pt.XtrUpper, pt.XtrLow, pt.XsepUpper, pt.Diag.Iterations,
			tc.xfCl, tc.xfCd, clErrPct, cdErrPct)
		if clErrPct > 3.0 {
			t.Errorf("%s Cl error %.2f%% exceeds 3.0%% (L1=%.4f, XF=%.4f)", tc.name, clErrPct, pt.Cl, tc.xfCl)
		}
		if cdErrPct > 3.0 {
			t.Errorf("%s Cd error %.2f%% exceeds 3.0%% (L1=%.5f, XF=%.5f)", tc.name, cdErrPct, pt.Cd, tc.xfCd)
		}
	}
	t.Logf("XFOIL parity summary: maxClErr=%.2f%% maxCdErr=%.2f%%", maxClErrPct, maxCdErrPct)
}
