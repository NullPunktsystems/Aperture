package strip

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
)

func TestLowAlphaAgreementWithLinearVLMAndViscousDrag(t *testing.T) {
	mesh := l2.BuildPlanformMesh("Rect-AR7", 14.0, 16, 4,
		func(eta float64) float64 { return 2.0 },
		func(eta float64) float64 { return 0.0 },
	)
	alpha := 3.0 * math.Pi / 180.0
	mach := 0.20

	linSol, err := l2.Solve(context.Background(), mesh, l2.Config{
		Alpha: alpha,
		Mach:  mach,
	})
	if err != nil {
		t.Fatalf("l2.Solve: %v", err)
	}

	// Coupled strip solve with thin-airfoil 2*pi/beta attached slope & NACA 0012 viscous drag bucket.
	naca0012 := aero.GenerateNACA4(0, 0, 0.12, 60)
	fittedPolar, err := FitAirfoilPolar(context.Background(), naca0012, mach, 3.0e6, l1.DefaultConfig())
	if err != nil {
		t.Fatalf("FitAirfoilPolar: %v", err)
	}

	res, err := Solve(context.Background(), mesh, Config{
		Alpha:        alpha,
		Mach:         mach,
		ReynoldsMAC:  3.0e6,
		DefaultPolar: fittedPolar,
	})
	if err != nil {
		t.Fatalf("strip.Solve: %v", err)
	}
	if !res.Diag.Converged {
		t.Fatalf("expected low-alpha convergence, max residual=%.3e", res.ResidualMax)
	}

	relErr := math.Abs(res.CL-linSol.CL) / math.Max(1e-6, math.Abs(linSol.CL))
	t.Logf("Low-alpha agreement: linear VLM CL=%.4f vs viscous strip CL=%.4f (rel diff=%.2f%%), CDi=%.5f, CD_visc=%.5f, CD_tot=%.5f",
		linSol.CL, res.CL, 100*relErr, res.CDi, res.CDVisc, res.CD)

	if relErr > 0.06 {
		t.Fatalf("expected low-alpha CL within 6%% of linear VLM, got strip=%.4f linear=%.4f", res.CL, linSol.CL)
	}
	if !(res.CD > linSol.CDiTrefftz && res.CDVisc > 0.004) {
		t.Fatalf("expected viscous total CD (%.5f) > inviscid CDi (%.5f) with positive CDVisc (%.5f)",
			res.CD, linSol.CDiTrefftz, res.CDVisc)
	}
}

func TestPostStallPeakAndRolloverVsUnboundedLinearVLM(t *testing.T) {
	mesh := l2.BuildPlanformMesh("Rect-Stall-AR6", 12.0, 14, 3,
		func(eta float64) float64 { return 2.0 },
		func(eta float64) float64 { return 0.0 },
	)

	alphas := make([]float64, 0, 29)
	for deg := 0.0; deg <= 28.0; deg += 1.0 {
		alphas = append(alphas, deg*math.Pi/180.0)
	}

	polar := NewParametricPolar(ParametricPolarSpec{
		AirfoilID:     "NACA-2412-Visc",
		ClAlpha:       2.0 * math.Pi,
		Alpha0L:       -2.0 * math.Pi / 180.0,
		ClMax:         1.42,
		ClMin:         -1.15,
		CdMin:         0.0065,
		StallWidthRad: 0.14,
	})

	sw, err := SweepAlpha(context.Background(), mesh, alphas, Config{
		Mach:         0.15,
		ReynoldsMAC:  2.5e6,
		DefaultPolar: polar,
	})
	if err != nil {
		t.Fatalf("SweepAlpha: %v", err)
	}
	if !sw.Diag.Converged {
		for _, pt := range sw.Points {
			if !pt.Diag.Converged {
				t.Logf("non-converged alpha=%.1f deg: CL=%.4f resMax=%.4e iter=%d",
					pt.Alpha*180/math.Pi, pt.CL, pt.ResidualMax, pt.Diag.Iterations)
			}
		}
		t.Fatalf("expected SweepAlpha convergence across full pre/post-stall envelope")
	}

	stallDeg := sw.AlphaStallRad * 180.0 / math.Pi
	lastPt := sw.Points[len(sw.Points)-1]
	t.Logf("Nonlinear sweep: CL_max=%.4f at alpha=%.1f deg (region=%s); at 28 deg: strip CL=%.4f vs linear VLM CL=%.4f, CD=%.4f",
		sw.CLMax, stallDeg, sw.StallRegion, lastPt.CL, lastPt.LinearCL, lastPt.CD)

	if !(sw.CLMax > 1.05 && sw.CLMax < 1.50) {
		t.Fatalf("expected physical 3D wing CL_max in (1.05, 1.50), got %.4f", sw.CLMax)
	}
	if !(stallDeg >= 12.0 && stallDeg <= 21.0) {
		t.Fatalf("expected 3D wing stall angle in [12, 21] deg, got %.1f deg", stallDeg)
	}
	// Verify post-stall rollover: dCL/dalpha < 0 beyond peak while linear VLM keeps climbing.
	if !(lastPt.CL < sw.CLMax-0.20 && lastPt.LinearCL > sw.CLMax+0.40) {
		t.Fatalf("expected clear post-stall CL rollover below CL_max (%.4f -> %.4f) unlike linear VLM (%.4f)",
			sw.CLMax, lastPt.CL, lastPt.LinearCL)
	}
	if !(lastPt.CDVisc > 10.0*sw.Points[2].CDVisc) {
		t.Fatalf("expected steep post-stall viscous pressure drag rise, got low=%.5f post-stall=%.5f",
			sw.Points[2].CDVisc, lastPt.CDVisc)
	}
	// Rectangular untwisted wing stalls at the root first!
	if sw.StallRegion != "root" {
		t.Fatalf("expected rectangular wing to initiate stall at root, got %q", sw.StallRegion)
	}
}

func TestRootVsTipStallProgressionTaperedSweptWing(t *testing.T) {
	// Highly tapered (lambda = 0.25), 25-deg swept wing stalls near the tip first
	// due to outboard section Cl peaking + lower tip Reynolds number.
	const span = 12.0
	const halfSpan = 6.0
	sweepTan := math.Tan(25.0 * math.Pi / 180.0)
	mesh := l2.BuildPlanformMesh("TaperedSwept-TipStall", span, 16, 3,
		func(eta float64) float64 { return 2.4 * (1.0 - 0.75*eta) },
		func(eta float64) float64 { return eta * halfSpan * sweepTan },
	)

	res, err := Solve(context.Background(), mesh, Config{
		Alpha:       14.5 * math.Pi / 180.0,
		Mach:        0.20,
		ReynoldsMAC: 2.0e6,
	})
	if err != nil {
		t.Fatalf("Solve tapered swept wing: %v", err)
	}
	t.Logf("Tapered swept wing at 14.5 deg: criticalEta=%.2f (%s), rootMargin=%.3f rad, tipMargin=%.3f rad",
		res.Stall.CriticalEta, res.Stall.CriticalRegion, res.Stall.RootMeanMargin, res.Stall.TipMeanMargin)

	if !(res.Stall.TipMeanMargin < res.Stall.RootMeanMargin && res.Stall.CriticalEta > 0.55) {
		t.Fatalf("expected outboard/tip stall margin < root stall margin on highly tapered swept wing, got root=%.3f tip=%.3f eta=%.2f",
			res.Stall.RootMeanMargin, res.Stall.TipMeanMargin, res.Stall.CriticalEta)
	}
}
