package l1

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestThinAirfoilInviscidTwoPi(t *testing.T) {
	// 1% symmetric NACA 0001 -> theoretical thin-airfoil Cl_alpha = 2*pi
	sec := aero.GenerateNACA4(0.0, 0.0, 0.01, 64)
	sec.ID = "NACA0001"
	cfg := DefaultConfig()
	cfg.Viscous = false
	alphas := []float64{-2 * math.Pi / 180, 0, 2 * math.Pi / 180, 4 * math.Pi / 180}
	res, err := SolvePolar(context.Background(), sec, 0.0, 1e6, alphas, cfg)
	if err != nil {
		t.Fatalf("SolvePolar: %v", err)
	}
	relErr := math.Abs(res.ClAlpha-2.0*math.Pi) / (2.0 * math.Pi)
	if relErr > 0.025 {
		t.Fatalf("thin airfoil Cl_alpha=%.4f, want 2*pi=%.4f (rel=%.2f%%)", res.ClAlpha, 2*math.Pi, relErr*100)
	}
	if math.Abs(res.Alpha0L) > 1e-4 {
		t.Fatalf("symmetric airfoil alpha_0L=%.5f, want 0", res.Alpha0L)
	}
}

func TestNACA0012ViscousPolarAndLatency(t *testing.T) {
	sec := aero.GenerateNACA4(0.0, 0.0, 0.12, 80)
	sec.ID = "NACA0012"
	cfg := DefaultConfig()

	alphas := make([]float64, 20)
	for i := range alphas {
		alphas[i] = (-4.0 + float64(i)*1.0) * math.Pi / 180.0
	}

	t0 := time.Now()
	res, err := SolvePolar(context.Background(), sec, 0.15, 6e6, alphas, cfg)
	elapsed := time.Since(t0)
	if err != nil {
		t.Fatalf("SolvePolar: %v", err)
	}
	t.Logf("NACA 0012 20-pt polar: Cl_alpha=%.3f/rad, Cd_min=%.5f, Cl_max=%.3f, elapsed=%v",
		res.ClAlpha, res.CdMin, res.ClMax, elapsed)

	// Published NACA 0012 @ Re=6e6: Cl_alpha ~ 6.0-6.6/rad, Cd0 ~ 0.0045-0.0085, Cm0 ~ 0
	if res.ClAlpha < 5.5 || res.ClAlpha > 7.2 {
		t.Errorf("NACA 0012 Cl_alpha out of range: %.3f", res.ClAlpha)
	}
	if res.CdMin < 0.003 || res.CdMin > 0.012 {
		t.Errorf("NACA 0012 Cd_min out of range: %.5f", res.CdMin)
	}
	// Check Cdp + Cdf == Cd split at alpha=0 (idx=4)
	p0 := res.Points[4]
	if math.Abs((p0.Cdp+p0.Cdf)-p0.Cd) > 1e-9 {
		t.Errorf("Cdp+Cdf != Cd: %.6f + %.6f != %.6f", p0.Cdp, p0.Cdf, p0.Cd)
	}
	if math.Abs(p0.CmC4) > 0.01 {
		t.Errorf("NACA 0012 Cm0 should be ~0, got %.5f", p0.CmC4)
	}
	if elapsed > 1500*time.Millisecond {
		t.Errorf("20-pt polar too slow: %v", elapsed)
	}
}

func TestNACA2412Cambered(t *testing.T) {
	sec := aero.GenerateNACA4(0.02, 0.4, 0.12, 64)
	sec.ID = "NACA2412"
	cfg := DefaultConfig()
	alphas := []float64{-4 * math.Pi / 180, -2 * math.Pi / 180, 0, 2 * math.Pi / 180, 4 * math.Pi / 180}
	res, err := SolvePolar(context.Background(), sec, 0.1, 3e6, alphas, cfg)
	if err != nil {
		t.Fatalf("SolvePolar: %v", err)
	}
	// NACA 2412: alpha_0L ~ -2.1 deg, Cm0 ~ -0.05
	alpha0Deg := res.Alpha0L * 180.0 / math.Pi
	if alpha0Deg > -1.0 || alpha0Deg < -3.5 {
		t.Errorf("NACA 2412 alpha_0L=%.2f deg, expected ~-2.1 deg", alpha0Deg)
	}
	if res.Points[2].CmC4 > -0.02 || res.Points[2].CmC4 < -0.09 {
		t.Errorf("NACA 2412 Cm0=%.4f, expected ~-0.05", res.Points[2].CmC4)
	}
}

func TestSC20714DragFloorAndTransonicClmax(t *testing.T) {
	// Approximate supercritical SC(2)-0714 section with linearly tapered blunt TE (TEgap=0.004)
	naca := aero.GenerateNACA4(0.02, 0.4, 0.14, 64)
	sc2 := &aero.AirfoilSection{
		ID:     "SC2-0714-blunt",
		Points: make([]math3d.Vec2, len(naca.Points)),
	}
	mid := len(naca.Points) / 2
	for i, pt := range naca.Points {
		if i <= mid {
			pt.Y += 0.002 * pt.X
		} else {
			pt.Y -= 0.002 * pt.X
		}
		sc2.Points[i] = pt
	}

	cfg := DefaultConfig()
	alphas := make([]float64, 0, 21)
	for deg := -4.0; deg <= 16.0; deg += 1.0 {
		alphas = append(alphas, deg*math.Pi/180.0)
	}

	airfoils := []struct {
		name string
		sec  *aero.AirfoilSection
	}{
		{name: "NACA0012", sec: aero.GenerateNACA4(0, 0, 0.12, 64)},
		{name: "SC2-0714", sec: sc2},
	}

	for _, af := range airfoils {
		lowM, err := SolvePolar(context.Background(), af.sec, 0.15, 3e6, alphas, cfg)
		if err != nil {
			t.Fatalf("SolvePolar(%s lowM): %v", af.name, err)
		}
		p0Low := lowM.Points[4] // alpha=0
		t.Logf("%s M=0.15 a=0: Cd=%.5f Cdf=%.5f Cdp=%.5f ClMax=%.3f", af.name, p0Low.Cd, p0Low.Cdf, p0Low.Cdp, lowM.ClMax)
		if p0Low.Cd < p0Low.Cdf {
			t.Errorf("%s Cd=%.6f < Cdf=%.6f", af.name, p0Low.Cd, p0Low.Cdf)
		}
		if p0Low.Cd < 0.003 {
			t.Errorf("%s Cd=%.6f collapsed below physical floor", af.name, p0Low.Cd)
		}

		for _, mach := range []float64{0.70, 0.85} {
			res, err := SolvePolar(context.Background(), af.sec, mach, 3e6, alphas, cfg)
			if err != nil {
				t.Fatalf("SolvePolar(%s, M=%.2f): %v", af.name, mach, err)
			}
			t.Logf("%s M=%.2f: ClMax=%.3f Cd(0)=%.5f", af.name, mach, res.ClMax, res.Points[4].Cd)
			if res.ClMax > 2.5 {
				t.Errorf("%s M=%.2f ClMax=%.3f exceeds physical transonic bound (2.5)", af.name, mach, res.ClMax)
			}
			if mach >= 0.80 && res.Points[4].Cd <= p0Low.Cd {
				t.Errorf("%s M=%.2f Cd(0)=%.5f did not rise above low-Mach Cd=%.5f", af.name, mach, res.Points[4].Cd, p0Low.Cd)
			}
		}
	}
}
