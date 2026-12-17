package groundeffect_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/groundeffect"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildWingTailMesh() *aero.VLMMesh {
	// Main wing: span 10 m, chord 1.5 m, AR = 6.67
	wing := l2.BuildPlanformMesh("MainWing", 10.0, 12, 4,
		func(eta float64) float64 { return 1.5 },
		func(eta float64) float64 { return 0.0 },
	)
	// Aft horizontal tail at x = +4.8 m, z = +0.25 m, span 3.6 m, chord 0.85 m
	tail := l2.BuildPlanformMesh("HTail", 3.6, 6, 2,
		func(eta float64) float64 { return 0.85 },
		func(eta float64) float64 { return 4.8 },
	)
	for i := range tail.Panels {
		p := &tail.Panels[i]
		p.SurfaceID = 1
		zOff := math3d.Vec3{Z: 0.25}
		p.P0 = p.P0.Add(zOff)
		p.P1 = p.P1.Add(zOff)
		p.P2 = p.P2.Add(zOff)
		p.P3 = p.P3.Add(zOff)
		p.BoundA = p.BoundA.Add(zOff)
		p.BoundB = p.BoundB.Add(zOff)
		p.Collocation = p.Collocation.Add(zOff)
	}
	combined := &aero.VLMMesh{
		Name:   "WingTail",
		Ref:    wing.Ref,
		Panels: append(append([]aero.VLMPanel{}, wing.Panels...), tail.Panels...),
	}
	// Place CG / MRC at 30% wing chord.
	combined.Ref.MRCCAD = math3d.Vec3{X: 0.30 * 1.5, Y: 0, Z: 0}
	return combined
}

func TestMirrorVLMAsymptoticConvergenceAndGroundAugmentation(t *testing.T) {
	ctx := context.Background()
	const span = 10.0
	const chord = 1.5
	mesh := l2.BuildPlanformMesh("Rect-AR6.67", span, 16, 4,
		func(eta float64) float64 { return chord },
		func(eta float64) float64 { return 0.0 },
	)
	alpha := 5.0 * math.Pi / 180.0

	// Reference free-air Level-2 VLM solution from pkg/aero/l2.
	l2OGE, err := l2.Solve(ctx, mesh, l2.Config{
		Alpha: alpha,
		Mach:  0.15,
	})
	if err != nil {
		t.Fatalf("l2.Solve OGE: %v", err)
	}

	// 1. Asymptotic convergence: h_AGL / b = 12 (>= 10) must match free-air OGE VLM within tight tolerance.
	highCmp, err := groundeffect.CompareIGE(ctx, mesh, groundeffect.Config{
		HeightAGL:     12.0 * span,
		Alpha:         alpha,
		Mach:          0.15,
		ComputeDerivs: true,
	})
	if err != nil {
		t.Fatalf("CompareIGE h/b=12: %v", err)
	}

	if relCL := math.Abs(highCmp.IGE.CL-highCmp.OGE.CL) / highCmp.OGE.CL; relCL > 1e-3 {
		t.Fatalf("h/b=12 IGE vs internal OGE CL mismatch: IGE=%.6f OGE=%.6f rel=%.6f", highCmp.IGE.CL, highCmp.OGE.CL, relCL)
	}
	if relCDi := math.Abs(highCmp.IGE.CDi-highCmp.OGE.CDi) / highCmp.OGE.CDi; relCDi > 2e-3 {
		t.Fatalf("h/b=12 IGE vs internal OGE CDi mismatch: IGE=%.6f OGE=%.6f rel=%.6f", highCmp.IGE.CDi, highCmp.OGE.CDi, relCDi)
	}
	if relL2CL := math.Abs(highCmp.IGE.CL-l2OGE.CL) / l2OGE.CL; relL2CL > 5e-3 {
		t.Fatalf("h/b=12 IGE vs pkg/aero/l2 OGE CL mismatch: IGE=%.6f l2=%.6f rel=%.6f", highCmp.IGE.CL, l2OGE.CL, relL2CL)
	}
	if relL2CDi := math.Abs(highCmp.IGE.CDi-l2OGE.CDiTrefftz) / l2OGE.CDiTrefftz; relL2CDi > 2e-2 {
		t.Fatalf("h/b=12 IGE vs pkg/aero/l2 OGE CDi mismatch: IGE=%.6f l2=%.6f rel=%.6f", highCmp.IGE.CDi, l2OGE.CDiTrefftz, relL2CDi)
	}

	// 2. Strong ground effect at h_AGL / b = 0.15: strictly increases CL and CL_alpha, strictly decreases CDi.
	lowCfg := groundeffect.Config{
		HeightAGL:     0.15 * span,
		Alpha:         alpha,
		Mach:          0.15,
		ComputeDerivs: true,
	}
	lowCmp, err := groundeffect.CompareIGE(ctx, mesh, lowCfg)
	if err != nil {
		t.Fatalf("CompareIGE h/b=0.15: %v", err)
	}
	t.Logf("h/b=0.15: CL_OGE=%.4f -> CL_IGE=%.4f (x%.3f), CDi_OGE=%.5f -> CDi_IGE=%.5f (x%.3f), CLAlpha %.3f -> %.3f",
		lowCmp.OGE.CL, lowCmp.IGE.CL, lowCmp.CLRatio,
		lowCmp.OGE.CDi, lowCmp.IGE.CDi, lowCmp.CDiRatio,
		lowCmp.OGE.CLAlpha, lowCmp.IGE.CLAlpha,
	)

	if lowCmp.IGE.CL <= lowCmp.OGE.CL || lowCmp.CLRatio <= 1.05 {
		t.Fatalf("expected significant CL increase at h/b=0.15, got CL_IGE=%.4f CL_OGE=%.4f (ratio %.4f)", lowCmp.IGE.CL, lowCmp.OGE.CL, lowCmp.CLRatio)
	}
	if lowCmp.IGE.CDi >= lowCmp.OGE.CDi || lowCmp.CDiRatio >= 0.85 {
		t.Fatalf("expected significant CDi reduction at h/b=0.15, got CDi_IGE=%.5f CDi_OGE=%.5f (ratio %.4f)", lowCmp.IGE.CDi, lowCmp.OGE.CDi, lowCmp.CDiRatio)
	}
	if lowCmp.IGE.CLAlpha <= lowCmp.OGE.CLAlpha {
		t.Fatalf("expected lift-curve slope augmentation in IGE: CLAlpha_IGE=%.4f <= CLAlpha_OGE=%.4f", lowCmp.IGE.CLAlpha, lowCmp.OGE.CLAlpha)
	}

	// 3. Exact zero normal flow (w_ground = 0) across the ground plane z = 0.
	if lowCmp.IGE.MaxGroundNormalVel > 1e-12 {
		t.Fatalf("expected zero normal velocity on z=0, got MaxGroundNormalVel=%e", lowCmp.IGE.MaxGroundNormalVel)
	}
	for _, pt := range []math3d.Vec3{
		{X: -1.0, Y: 0.0, Z: 0.0},
		{X: 0.75, Y: 2.3, Z: 0.0},
		{X: 3.5, Y: -4.1, Z: 0.0},
	} {
		vG, err := groundeffect.InducedVelocityGround(mesh, lowCfg, lowCmp.IGE.Gamma, pt)
		if err != nil {
			t.Fatalf("InducedVelocityGround: %v", err)
		}
		if math.Abs(vG.Z) > 1e-12 {
			t.Fatalf("ground normal velocity violation at %+v: w_z=%e", pt, vG.Z)
		}
	}
}

func TestWingTailFlarePitchingMomentAndHeightSweep(t *testing.T) {
	ctx := context.Background()
	wt := buildWingTailMesh()
	alpha := 7.0 * math.Pi / 180.0 // Landing flare / takeoff rotation attitude

	heights := []float64{100.0, 10.0, 5.0, 2.5, 1.5}
	sweep, err := groundeffect.SweepHeight(ctx, wt, groundeffect.Config{
		Alpha: alpha,
		Mach:  0.18,
	}, heights)
	if err != nil {
		t.Fatalf("SweepHeight: %v", err)
	}
	if len(sweep) != len(heights) {
		t.Fatalf("expected %d sweep points, got %d", len(heights), len(sweep))
	}

	// Verify monotonic CL increase, lift-to-induced-drag improvement, and nose-down DeltaCm < 0 during flare.
	for i := 1; i < len(sweep); i++ {
		if sweep[i].IGE.CL <= sweep[i-1].IGE.CL {
			t.Errorf("non-monotonic CL across descent %.1fm -> %.1fm: %.5f vs %.5f",
				heights[i-1], heights[i], sweep[i-1].IGE.CL, sweep[i].IGE.CL)
		}
		ldPrev := sweep[i-1].IGE.CL / sweep[i-1].IGE.CDi
		ldCur := sweep[i].IGE.CL / sweep[i].IGE.CDi
		if ldCur <= ldPrev {
			t.Errorf("expected L/Di improvement closer to ground (%.1fm -> %.1fm): %.2f vs %.2f",
				heights[i-1], heights[i], ldPrev, ldCur)
		}
	}

	flare := sweep[len(sweep)-1] // h = 1.5 m (h/b = 0.15)
	t.Logf("Wing-Tail Flare h/b=0.15: DeltaCL=%+.4f, DeltaCDi=%+.5f, DeltaCm=%+.4f (Cm_OGE=%.4f -> Cm_IGE=%.4f)",
		flare.DeltaCL, flare.DeltaCDi, flare.DeltaCm, flare.OGE.Cm, flare.IGE.Cm)
	if flare.DeltaCm >= -1e-3 {
		t.Fatalf("expected nose-down pitching moment shift (DeltaCm < 0) in ground effect for wing-tail flare, got DeltaCm=%+.5f", flare.DeltaCm)
	}
}

func TestGroundEffectGuards(t *testing.T) {
	ctx := context.Background()
	mesh := l2.BuildPlanformMesh("GuardWing", 8.0, 4, 2,
		func(eta float64) float64 { return 1.2 },
		func(eta float64) float64 { return 0.0 },
	)

	if _, err := groundeffect.Solve(ctx, nil, groundeffect.Config{HeightAGL: 2.0}); !errors.Is(err, groundeffect.ErrEmptyMesh) {
		t.Fatalf("expected ErrEmptyMesh, got %v", err)
	}
	if _, err := groundeffect.Solve(ctx, mesh, groundeffect.Config{HeightAGL: 0}); !errors.Is(err, groundeffect.ErrInvalidHeightAGL) {
		t.Fatalf("expected ErrInvalidHeightAGL, got %v", err)
	}
	if _, err := groundeffect.Solve(ctx, mesh, groundeffect.Config{HeightAGL: math.NaN()}); !errors.Is(err, groundeffect.ErrNonFiniteInput) {
		t.Fatalf("expected ErrNonFiniteInput, got %v", err)
	}
	// High pitch at tiny height forces trailing edge below z = 0.
	_, err := groundeffect.Solve(ctx, mesh, groundeffect.Config{
		HeightAGL: 0.05,
		Alpha:     20.0 * math.Pi / 180.0,
	})
	if !errors.Is(err, groundeffect.ErrGroundIntersection) {
		t.Fatalf("expected ErrGroundIntersection when trailing edge touches ground, got %v", err)
	}
}
