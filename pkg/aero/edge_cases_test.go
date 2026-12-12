package aero_test

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l3"
	"github.com/NullPunktsystems/Aperture/pkg/aero/surrogate"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertFinite(t *testing.T, name string, vals ...float64) {
	t.Helper()
	for i, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("%s[%d] is non-finite: %v", name, i, v)
		}
	}
}

func TestAeroL0ExtremeMachAltitudeAndDegenerateGeom(t *testing.T) {
	isa := atmo.DefaultISA()
	cfg := l0.Config{
		SRef:          25.0,
		AspectRatio:   4.5,
		SweepQuarterC: 35.0 * math.Pi / 180.0,
		SweepLE:       42.0 * math.Pi / 180.0,
		BaseArea:      0.8,
		FuseMaxArea:   1.5,
		AftUpsweepRad: 0.1,
		Components: []l0.ComponentSpec{
			{Name: "wing", Kind: l0.CompWing, WetArea: 52.0, CharLength: 2.5, ThickRatio: 0.06, MaxThickXC: 0.35},
			{Name: "fuse", Kind: l0.CompFuselage, WetArea: 40.0, CharLength: 14.0, FinenessRatio: 9.0},
		},
	}

	machs := []float64{0.01, 0.2, 0.85, 0.95, 0.98, 0.999, 1.0, 1.001, 1.02, 1.05, 1.5, 2.5, 3.5}
	alts := []float64{-500, 0, 5000, 11000, 20000, 25000}
	for _, alt := range alts {
		st := isa.Sample(alt)
		for _, m := range machs {
			res := l0.Compute(cfg, m, st)
			assertFinite(t, "l0.Compute", res.CD0Total, res.CD0Comp, res.CD0Base, res.CLAlpha, res.OswaldE, res.KInduced, res.CLMaxClean, res.LDMax)
		}
	}

	// Verify smooth transonic base-drag continuity across Mach 0.95..1.05 (no step jump at Mach 1.0).
	stSL := isa.Sample(0)
	prev := l0.Compute(cfg, 0.94, stSL).CD0Base
	for m := 0.945; m <= 1.06; m += 0.005 {
		cur := l0.Compute(cfg, m, stSL).CD0Base
		assertFinite(t, "l0.CD0Base", cur)
		if math.Abs(cur-prev) > 0.002 {
			t.Fatalf("base drag discontinuity near M=%.3f: prev=%.6f cur=%.6f", m, prev, cur)
		}
		prev = cur
	}

	// Degenerate geometry: zero SRef, zero chord/length, negative WetArea, 90-deg sweep, zero-viscosity atmo.
	degen := l0.Config{
		SRef:          0,
		AspectRatio:   0,
		SweepQuarterC: 0.5 * math.Pi,
		Components: []l0.ComponentSpec{
			{Name: "zero", Kind: l0.CompWing, WetArea: -5.0, CharLength: 0, ThickRatio: 0},
		},
	}
	res := l0.Compute(degen, 0.0, atmo.AtmoState{})
	assertFinite(t, "l0.Degenerate", res.CD0Total, res.CLAlpha, res.OswaldE, res.KInduced, res.LDMax)

	cf, reEff := l0.EckertSkinFriction(0, -1, -2, -1, math.NaN())
	assertFinite(t, "l0.EckertSkinFriction", cf, reEff)
}

func TestAeroHighspeedTransonicSupersonicAndHighAlpha(t *testing.T) {
	// Fine transonic sweep around Mach 0.90..1.10 asserting continuity and finiteness.
	prevCDw := highspeed.EvaluateTransonic(0.90, 0.3, 0.08, 30.0*math.Pi/180.0, false).CDWave
	for m := 0.905; m <= 1.10; m += 0.005 {
		tr := highspeed.EvaluateTransonic(m, 0.3, 0.08, 30.0*math.Pi/180.0, false)
		assertFinite(t, "EvaluateTransonic", tr.Mdd, tr.Mcr, tr.CDWave, tr.DeltaXacFrac, tr.DeltaCmTuck, tr.CLBuffet)
		if math.Abs(tr.CDWave-prevCDw) > 0.01 {
			t.Fatalf("wave drag jump at M=%.3f: prev=%.6f cur=%.6f", m, prevCDw, tr.CDWave)
		}
		prevCDw = tr.CDWave
	}

	// Full Mach 0.01..3.5 sweep for EvaluateTransonic, ObliqueShock, PrandtlMeyer, SupersonicHeatFlux.
	isa := atmo.DefaultISA()
	for _, m := range []float64{0.01, 0.5, 0.95, 1.0, 1.0 + 1e-12, 1.05, 1.5, 2.5, 3.5} {
		tr := highspeed.EvaluateTransonic(m, 0.5, 0.06, 40.0*math.Pi/180.0, true)
		assertFinite(t, "EvaluateTransonic", tr.Mdd, tr.Mcr, tr.CDWave, tr.DeltaCmTuck)
		nu := highspeed.PrandtlMeyerNu(m)
		assertFinite(t, "PrandtlMeyerNu", nu)
		if m > 1.0 {
			sh, err := highspeed.ObliqueShock(m, 5.0*math.Pi/180.0)
			if err != nil {
				t.Fatalf("ObliqueShock(M=%g) unexpected error: %v", m, err)
			}
			assertFinite(t, "ObliqueShock", sh.BetaRad, sh.M2, sh.P2OverP1, sh.T2OverT1, sh.Pt2Over1)
		}
		for _, alt := range []float64{0, 11000, 25000} {
			st := isa.Sample(alt)
			q := highspeed.SupersonicHeatFlux(m, m*st.SpeedOfSound, 0.002, 320.0, st)
			assertFinite(t, "SupersonicHeatFlux", q)
		}
	}

	// Extreme alpha (-30..+45 deg) for Polhamus and Viterna.
	for deg := -30.0; deg <= 45.0; deg += 5.0 {
		rad := deg * math.Pi / 180.0
		pol := highspeed.PolhamusVortexLift(rad, 2.6, 2.8, 55.0*math.Pi/180.0)
		assertFinite(t, "Polhamus", pol.CLPotential, pol.CLVortex, pol.CLTotal, pol.CDi)
		cl, cd := highspeed.ViternaPostStall(rad, 14.0*math.Pi/180.0, 1.2, 0.08, 4.0)
		assertFinite(t, "Viterna", cl, cd)
	}

	// Non-finite inputs must not leak NaN/Inf.
	trNaN := highspeed.EvaluateTransonic(math.NaN(), math.Inf(1), -0.1, math.NaN(), false)
	assertFinite(t, "EvaluateTransonicNaN", trNaN.CDWave, trNaN.DeltaCmTuck)
	clV, cdV := highspeed.ViternaPostStall(0.5, 0.2, math.NaN(), math.NaN(), -3.0)
	assertFinite(t, "ViternaNaN", clV, cdV)
}

func TestAeroL1ExtremeAlphaMachAndDegenerateAirfoil(t *testing.T) {
	sec := aero.GenerateNACA4(0.02, 0.4, 0.12, 40)
	alphas := []float64{-30, -15, 0, 10, 25, 45}
	for i := range alphas {
		alphas[i] *= math.Pi / 180.0
	}
	for _, m := range []float64{0.01, 0.5, 0.85, 1.5, 3.5} {
		polar, err := l1.SolvePolar(context.Background(), sec, m, 3e6, alphas, l1.DefaultConfig())
		if err != nil {
			t.Fatalf("l1.SolvePolar(M=%.2f) error: %v", m, err)
		}
		assertFinite(t, "l1.Polar", polar.ClAlpha, polar.Alpha0L, polar.ClMax, polar.CdMin)
		for _, pt := range polar.Points {
			assertFinite(t, "l1.Point", pt.Cl, pt.Cd, pt.Cdp, pt.Cdf, pt.CmC4)
		}
	}

	// Empty alpha slice must not return +/-Inf in CdMin/ClMax.
	emptyPolar, err := l1.SolvePolar(context.Background(), sec, 0.2, 1e6, nil, l1.DefaultConfig())
	if err != nil {
		t.Fatalf("l1.SolvePolar(empty alphas) error: %v", err)
	}
	assertFinite(t, "l1.EmptyPolar", emptyPolar.CdMin, emptyPolar.ClMax)

	// Degenerate zero-chord airfoil must return error cleanly (no panic, no NaN).
	zeroPts := make([]math3d.Vec2, 16)
	if _, err := l1.SolvePolar(context.Background(), &aero.AirfoilSection{Points: zeroPts}, 0.2, 1e6, []float64{0}, l1.DefaultConfig()); err == nil {
		t.Fatal("expected error for zero-chord airfoil")
	}
}

func TestAeroL2ExtremeAlphaMachAndDegenerateGeometry(t *testing.T) {
	mesh := l2.BuildPlanformMesh("rect", 10.0, 6, 3,
		func(eta float64) float64 { return 1.5 },
		func(eta float64) float64 { return 0.0 },
	)
	for _, m := range []float64{0.01, 0.5, 0.85, 2.0, 3.5} {
		for _, deg := range []float64{-30, -10, 0, 15, 30, 45} {
			sol, err := l2.Solve(context.Background(), mesh, l2.Config{
				Mach:          m,
				Alpha:         deg * math.Pi / 180.0,
				ComputeDerivs: deg == 0,
			})
			if err != nil {
				t.Fatalf("l2.Solve(M=%.2f, a=%.0f) error: %v", m, deg, err)
			}
			assertFinite(t, "l2.Sol", sol.CL, sol.CDiTrefftz, sol.CDiNearField, sol.CY, sol.Cl, sol.Cm, sol.Cn, sol.OswaldE)
			if deg == 0 {
				assertFinite(t, "l2.Derivs", sol.Derivs.CLAlpha, sol.Derivs.CmAlpha, sol.Derivs.Clp, sol.Derivs.Cnr)
			}
		}
	}

	// Zero-span & zero-chord wings must return empty mesh and graceful error (no panic/div0).
	zeroSpan := l2.BuildPlanformMesh("zero-span", 0, 4, 2, func(float64) float64 { return 1 }, func(float64) float64 { return 0 })
	if _, err := l2.Solve(context.Background(), zeroSpan, l2.Config{Mach: 0.3}); err == nil {
		t.Fatal("expected error for zero-span VLM mesh")
	}
	zeroChord := l2.BuildPlanformMesh("zero-chord", 10, 4, 2, func(float64) float64 { return 0 }, func(float64) float64 { return 0 })
	if _, err := l2.Solve(context.Background(), zeroChord, l2.Config{Mach: 0.3}); err == nil {
		t.Fatal("expected error for zero-chord VLM mesh")
	}

	// Zero-chord control panel must not divide by zero in hinge moment normalization.
	mesh.Panels[0].ControlSlot = int(model.SlotElevator)
	mesh.Panels[0].ControlGain = 1.0
	mesh.Panels[0].Chord = 0
	mesh.Panels[0].HingeAxis = math3d.Vec3{Y: 1}
	sol, err := l2.Solve(context.Background(), mesh, l2.Config{Mach: 0.3, Alpha: 0.1})
	if err != nil {
		t.Fatalf("l2.Solve with zero-chord control panel error: %v", err)
	}
	assertFinite(t, "l2.Hinge", sol.HingeMoments[:]...)
}

func TestAeroDBAndL3AndSurrogateEdgeCases(t *testing.T) {
	// Duplicate breakpoints in AeroDB must not divide by zero.
	slab := make([]float64, 2*2*2*6)
	adb, err := db.NewAeroDB(aero.RefGeometry{SRef: 10, BRef: 5, CRef: 2}, []float64{0.5, 0.5}, []float64{-0.5, 0.8}, []float64{-0.2, 0.2}, slab)
	if err != nil {
		t.Fatalf("NewAeroDB error: %v", err)
	}
	var out db.AeroCoeffs
	if err := adb.Lookup(&db.AeroQuery{Mach: 0.5, Alpha: 0.1}, &out); err != nil {
		t.Fatalf("AeroDB.Lookup error: %v", err)
	}
	assertFinite(t, "AeroDB", out.CL, out.CD, out.CX, out.CZ, out.Cm)
	if err := adb.Lookup(&db.AeroQuery{Mach: math.NaN()}, &out); err == nil {
		t.Fatal("expected error for NaN AeroQuery")
	}

	// L3 must reject NaN Re cleanly.
	if _, err := l3.Solve(context.Background(), nil, l3.Config{Re: math.NaN()}); err == nil {
		t.Fatal("expected error for nil PanelMesh / NaN Re")
	}

	// Kriging with zero/negative lengthScales must not produce NaN.
	kr, err := surrogate.FitKriging([][]float64{{0, 0}, {1, 0}, {0, 1}}, []float64{0.1, 0.5, 0.8}, []float64{0, -1})
	if err != nil {
		t.Fatalf("FitKriging error: %v", err)
	}
	mean, variance := kr.Predict([]float64{0.5, 0.5})
	assertFinite(t, "Kriging.Predict", mean, variance)
}
