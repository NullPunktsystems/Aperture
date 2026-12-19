package verify_test

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/vv"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
)

// TestVV_AbbottVonDoenhoffNACA824Parity verifies the Level-1 viscous airfoil
// solver against published Abbott & von Doenhoff (NACA Technical Report 824)
// data for NACA 0012 (symmetric) and NACA 2412 (cambered) sections.
func TestVV_AbbottVonDoenhoffNACA824Parity(t *testing.T) {
	ctx := context.Background()
	cfg := l1.DefaultConfig()
	const deg2Rad = math.Pi / 180.0
	const rad2Deg = 180.0 / math.Pi

	t.Run("NACA0012_Symmetric", func(t *testing.T) {
		sec := aero.GenerateNACA4(0.0, 0.0, 0.12, 80)
		sec.ID = "NACA0012"
		alphas := []float64{-4 * deg2Rad, -2 * deg2Rad, 0, 2 * deg2Rad, 4 * deg2Rad, 6 * deg2Rad}

		pol, err := l1.SolvePolar(ctx, sec, 0.15, 6e6, alphas, cfg)
		if err != nil {
			t.Fatalf("NACA 0012 SolvePolar: %v", err)
		}
		if len(pol.Points) != len(alphas) {
			t.Fatalf("expected %d polar points, got %d", len(alphas), len(pol.Points))
		}

		alpha0Deg := pol.Alpha0L * rad2Deg
		checks := []vv.CheckResult{
			vv.CheckScalar(vv.ToleranceSpec{Name: "NACA0012 alpha_0L", Unit: "deg", AbsTol: 0.2}, 0.0, alpha0Deg),
			vv.CheckScalar(vv.ToleranceSpec{Name: "NACA0012 Cl_alpha", Unit: "/rad", RelTol: 0.10}, 2.0*math.Pi, pol.ClAlpha),
			vv.CheckScalar(vv.ToleranceSpec{Name: "NACA0012 Cm_c4(0)", AbsTol: 0.01}, 0.0, pol.Points[2].CmC4),
			// Symmetric drag polar: Cd(-2 deg) == Cd(+2 deg) and Cd(-4 deg) == Cd(+4 deg)
			vv.CheckScalar(vv.ToleranceSpec{Name: "NACA0012 Cd symmetry +/-2deg", AbsTol: 5e-4}, pol.Points[1].Cd, pol.Points[3].Cd),
			vv.CheckScalar(vv.ToleranceSpec{Name: "NACA0012 Cd symmetry +/-4deg", AbsTol: 5e-4}, pol.Points[0].Cd, pol.Points[4].Cd),
			// Exact profile drag decomposition: Cdp + Cdf == Cd
			vv.CheckScalar(vv.ToleranceSpec{Name: "NACA0012 Cd split", AbsTol: 1e-9}, pol.Points[2].Cd, pol.Points[2].Cdp+pol.Points[2].Cdf),
		}
		for _, ch := range checks {
			if ch.Verdict == vv.VerdictFail {
				t.Errorf("NACA 0012 parity failed: %s", ch.Message)
			}
		}
		if pol.Points[2].Cd <= 0 || pol.Points[2].Cd > 0.025 {
			t.Errorf("NACA 0012 Cd0 out of physical bounds: %.5f", pol.Points[2].Cd)
		}
		t.Logf("NACA 0012 (Re=6e6, M=0.15): alpha_0L=%.3f deg, Cl_alpha=%.3f /rad, Cd0=%.5f, Cm0=%.5f",
			alpha0Deg, pol.ClAlpha, pol.Points[2].Cd, pol.Points[2].CmC4)
	})

	t.Run("NACA2412_Cambered", func(t *testing.T) {
		sec := aero.GenerateNACA4(0.02, 0.4, 0.12, 80)
		sec.ID = "NACA2412"
		alphas := []float64{-4 * deg2Rad, -2 * deg2Rad, 0, 2 * deg2Rad, 4 * deg2Rad}

		pol, err := l1.SolvePolar(ctx, sec, 0.10, 3e6, alphas, cfg)
		if err != nil {
			t.Fatalf("NACA 2412 SolvePolar: %v", err)
		}
		if len(pol.Points) != len(alphas) {
			t.Fatalf("expected %d polar points, got %d", len(alphas), len(pol.Points))
		}

		alpha0Deg := pol.Alpha0L * rad2Deg
		checks := []vv.CheckResult{
			vv.CheckScalar(vv.ToleranceSpec{Name: "NACA2412 alpha_0L", Unit: "deg", AbsTol: 0.5}, -2.1, alpha0Deg),
			vv.CheckScalar(vv.ToleranceSpec{Name: "NACA2412 Cm_c4(0)", AbsTol: 0.02}, -0.05, pol.Points[2].CmC4),
		}
		for _, ch := range checks {
			if ch.Verdict == vv.VerdictFail {
				t.Errorf("NACA 2412 parity failed: %s", ch.Message)
			}
		}
		if pol.Points[2].Cl <= 0.15 {
			t.Errorf("NACA 2412 expected positive camber Cl(0) > 0.15, got %.4f", pol.Points[2].Cl)
		}
		t.Logf("NACA 2412 (Re=3e6, M=0.10): alpha_0L=%.3f deg, Cl_alpha=%.3f /rad, Cl0=%.4f, Cm0=%.4f",
			alpha0Deg, pol.ClAlpha, pol.Points[2].Cl, pol.Points[2].CmC4)
	})
}

// TestVV_ONERAM6_AGARD_AR138Parity constructs the exact AGARD-AR-138 ONERA M6
// reference wing planform and verifies VLM lift-curve slope parity against
// Helmbold/Lowry-Polhamus subsonic lifting-surface theory plus transonic
// Mach 0.8395 drag-rise continuity.
func TestVV_ONERAM6_AGARD_AR138Parity(t *testing.T) {
	ctx := context.Background()
	const deg2Rad = math.Pi / 180.0

	// Exact AGARD-AR-138 ONERA M6 planform dimensions.
	const (
		semiSpan  = 1.1963 // b/2 [m]
		fullSpan  = 2.0 * semiSpan
		cRoot     = 0.8059 // [m]
		taper     = 0.562
		sweepLE   = 30.0 * deg2Rad
		targetAR  = 3.8
		machAGARD = 0.8395
	)
	tanLE := math.Tan(sweepLE)
	cTip := cRoot * taper
	wingArea := semiSpan * (cRoot + cTip)
	actualAR := (fullSpan * fullSpan) / wingArea

	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "ONERA M6 AR", AbsTol: 0.02}, targetAR, actualAR); r.Verdict == vv.VerdictFail {
		t.Fatalf("ONERA M6 planform AR mismatch: %s", r.Message)
	}

	m6Mesh := l2.BuildPlanformMesh("ONERA_M6", fullSpan, 16, 4,
		func(eta float64) float64 {
			return cRoot * (1.0 - (1.0-taper)*eta)
		},
		func(eta float64) float64 {
			return eta * semiSpan * tanLE
		},
	)

	// Half-chord sweep angle for Helmbold / Lowry-Polhamus lifting-surface formula:
	// tan(Lambda_c/2) = tan(Lambda_LE) - 2*(1-lambda)/(AR*(1+lambda))
	tanMid := tanLE - 2.0*(1.0-taper)/(actualAR*(1.0+taper))
	helmboldCLAlpha := func(mach float64) float64 {
		beta := math.Sqrt(1.0 - mach*mach)
		denom := 2.0 + math.Sqrt(4.0+actualAR*actualAR*(beta*beta+tanMid*tanMid))
		return (2.0 * math.Pi * actualAR) / denom
	}

	// Verify VLM lift slope against Helmbold/AGARD theory across subsonic Mach sweep.
	var prevSlope float64
	for _, mach := range []float64{0.0, 0.50, machAGARD} {
		sol, err := l2.Solve(ctx, m6Mesh, l2.Config{
			Formulation:   l2.FormHorseshoe,
			Mach:          mach,
			Alpha:         3.06 * deg2Rad, // AGARD-AR-138 Test 2308 nominal AoA
			ComputeDerivs: true,
		})
		if err != nil {
			t.Fatalf("ONERA M6 VLM Solve (M=%.4f): %v", mach, err)
		}
		if math.IsNaN(sol.Derivs.CLAlpha) || math.IsInf(sol.Derivs.CLAlpha, 0) {
			t.Fatalf("ONERA M6 VLM returned non-finite CLAlpha at M=%.4f", mach)
		}
		if sol.CDiTrefftz <= 0 || sol.OswaldE <= 0.80 || sol.OswaldE > 1.0001 {
			t.Errorf("ONERA M6 M=%.4f unexpected induced drag/Oswald: CDi=%.5f e=%.4f",
				mach, sol.CDiTrefftz, sol.OswaldE)
		}
		// Check subsonic lifting-surface parity where linear compressibility scaling applies.
		if mach <= 0.50 {
			theory := helmboldCLAlpha(mach)
			if r := vv.CheckScalar(vv.ToleranceSpec{Name: "ONERA M6 CL_alpha", Unit: "/rad", RelTol: 0.10}, theory, sol.Derivs.CLAlpha); r.Verdict == vv.VerdictFail {
				t.Errorf("M=%.4f: %s", mach, r.Message)
			}
			t.Logf("ONERA M6 M=%.4f: VLM CL_alpha=%.3f /rad, Helmbold=%.3f /rad, e=%.4f",
				mach, sol.Derivs.CLAlpha, theory, sol.OswaldE)
		} else {
			t.Logf("ONERA M6 M=%.4f: VLM CL_alpha=%.3f /rad, CL=%.4f, e=%.4f",
				mach, sol.Derivs.CLAlpha, sol.CL, sol.OswaldE)
		}
		if prevSlope > 0 && sol.Derivs.CLAlpha <= prevSlope {
			t.Errorf("ONERA M6 CL_alpha did not increase with Mach: M=%.4f got %.3f <= prev %.3f",
				mach, sol.Derivs.CLAlpha, prevSlope)
		}
		prevSlope = sol.Derivs.CLAlpha
	}

	// Verify transonic drag-rise continuity up to AGARD-AR-138 Mach 0.8395 on the
	// ONERA M6 representative 9.8% symmetric section thickness ratio.
	secM6 := aero.GenerateNACA4(0.0, 0.0, 0.098, 80)
	secM6.ID = "ONERA_M6_98"
	cfg := l1.DefaultConfig()
	machSweep := []float64{0.30, 0.60, 0.75, 0.80, machAGARD}
	cdVals := make([]float64, len(machSweep))
	for i, m := range machSweep {
		pol, err := l1.SolvePolar(ctx, secM6, m, 11.72e6, []float64{3.06 * deg2Rad}, cfg)
		if err != nil {
			t.Fatalf("ONERA M6 section SolvePolar (M=%.4f): %v", m, err)
		}
		cd := pol.Points[0].Cd
		if math.IsNaN(cd) || math.IsInf(cd, 0) || cd <= 0 {
			t.Fatalf("ONERA M6 section non-physical Cd=%.5f at M=%.4f", cd, m)
		}
		cdVals[i] = cd
	}
	if cdVals[len(cdVals)-1] <= cdVals[0] {
		t.Errorf("ONERA M6 expected transonic drag rise at M=%.4f: Cd(%.4f)=%.5f <= Cd(0.30)=%.5f",
			machAGARD, machAGARD, cdVals[len(cdVals)-1], cdVals[0])
	}
	if cdVals[len(cdVals)-1] <= cdVals[2] {
		t.Errorf("ONERA M6 expected drag rise between M=0.75 and M=%.4f: %.5f <= %.5f",
			machAGARD, cdVals[len(cdVals)-1], cdVals[2])
	}
	if jump := math.Abs(cdVals[len(cdVals)-1] - cdVals[len(cdVals)-2]); jump > 0.08 {
		t.Errorf("ONERA M6 transonic drag jump between M=0.80 and M=%.4f too large: %.5f", machAGARD, jump)
	}
	t.Logf("ONERA M6 section Cd drag rise (alpha=3.06 deg, Re=11.72e6): M0.30=%.5f M0.60=%.5f M0.75=%.5f M0.80=%.5f M0.8395=%.5f",
		cdVals[0], cdVals[1], cdVals[2], cdVals[3], cdVals[4])
}

var benchTDPSink *bridge.ModelTDPResult

// BenchmarkTDPExportCivilian measures end-to-end ASME Y14.5 / ISO 128 TDP ZIP
// export latency and allocations on the civilian Ref2-B747 reference aircraft.
func BenchmarkTDPExportCivilian(b *testing.B) {
	m, err := refdata.Ref2B747()
	if err != nil {
		b.Fatalf("refdata.Ref2B747: %v", err)
	}
	ctx := context.Background()
	opts := bridge.ExportOptions{
		SheetFormat:          standards.FormatISOA1,
		Units:                standards.UnitsDualMM,
		Projection:           standards.ProjectionThirdAngle,
		AllowPrototypeWaiver: true,
	}

	b.ReportAllocs()
	b.ResetTimer()
	var lastBytes int
	for i := 0; i < b.N; i++ {
		res, err := bridge.ExportModelTDP(ctx, m, opts)
		if err != nil {
			b.Fatalf("ExportModelTDP: %v", err)
		}
		if res == nil || res.Bundle == nil || len(res.Bundle.ArchiveBytes) == 0 {
			b.Fatalf("ExportModelTDP produced empty TDP archive")
		}
		lastBytes = len(res.Bundle.ArchiveBytes)
		benchTDPSink = res
	}
	b.ReportMetric(float64(lastBytes), "zip_bytes")
}
