package tanks_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertWatertightManifold(t *testing.T, mesh tanks.TankMesh) {
	t.Helper()
	type edge struct{ u, v uint32 }
	edges := make(map[edge]int, len(mesh.Triangles)*3)
	for i, tri := range mesh.Triangles {
		if tri[0] == tri[1] || tri[1] == tri[2] || tri[2] == tri[0] {
			t.Fatalf("triangle %d has duplicate vertex indices %v", i, tri)
		}
		e0 := edge{tri[0], tri[1]}
		e1 := edge{tri[1], tri[2]}
		e2 := edge{tri[2], tri[0]}
		edges[e0]++
		edges[e1]++
		edges[e2]++
	}
	for e, cnt := range edges {
		if cnt != 1 {
			t.Fatalf("non-manifold directed edge %v count=%d (want 1)", e, cnt)
		}
		rev := edge{e.v, e.u}
		if edges[rev] != 1 {
			t.Fatalf("boundary leak: edge %v missing unique opposite twin %v (got %d)", e, rev, edges[rev])
		}
	}
}

func assertSymmetricPositiveDefinite(t *testing.T, m math3d.Mat3, label string) {
	t.Helper()
	if math.Abs(m[1]-m[3]) > 1e-7 || math.Abs(m[2]-m[6]) > 1e-7 || math.Abs(m[5]-m[7]) > 1e-7 {
		t.Fatalf("%s inertia tensor not symmetric: %+v", label, m)
	}
	// Sylvester's criterion for 3x3 positive definiteness: m00 > 0, minor2 > 0, det > 0.
	m00 := m[0]
	minor2 := m[0]*m[4] - m[1]*m[3]
	det := m.Det()
	if m00 <= 0 || minor2 <= 0 || det <= 0 {
		t.Fatalf("%s inertia tensor not positive-definite: m00=%g minor2=%g det=%g (%+v)", label, m00, minor2, det, m)
	}
}

func TestWingboxTank_AnalyticDiamondPrismAndConformalAllowances(t *testing.T) {
	t.Parallel()

	// Rectangular straight wing with Diamond airfoil (t/c = 0.12, max thickness at x/c = 0.50).
	// Between front spar xf0 = 0.20 and rear spar xf1 = 0.80, the Diamond cross-section
	// is two symmetric trapezoids meeting at x/c = 0.50:
	//   halfT = 0.06
	//   yt(0.20) = 0.06 * (0.20 / 0.50) = 0.024 -> full height h(0.20) = 0.048 * c
	//   yt(0.50) = 0.06                          -> full height h(0.50) = 0.120 * c
	//   yt(0.80) = 0.06 * (0.20 / 0.50) = 0.024 -> full height h(0.80) = 0.048 * c
	// Exact cross-sectional area = 2 * [0.5 * (0.048 + 0.120) * 0.30] * c^2 = 0.0504 * c^2.
	const chord = 2.0
	const halfSpan = 5.0
	wing := model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.5},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: chord, Airfoil: model.AirfoilSpec{Type: "diamond", ThickMax: 0.12}},
			{SpanY: halfSpan, Chord: chord, Airfoil: model.AirfoilSpec{Type: "diamond", ThickMax: 0.12}},
		},
	}

	// Verify airfoil CamberAt matches our analytic check.
	af, err := airfoil.FromSpec(wing.Sections[0].Airfoil, 65)
	if err != nil {
		t.Fatalf("FromSpec: %v", err)
	}
	_, thMid := af.CamberAt(0.5)
	if math.Abs(thMid-0.12) > 1e-3 {
		t.Fatalf("unexpected diamond mid thickness %g", thMid)
	}

	tk, err := tanks.BuildWingboxTank(wing, tanks.WingboxTankSpec{
		ID:            "wb_right",
		EtaIn:         0.10,
		EtaOut:        0.90,
		FrontSparFrac: 0.20,
		RearSparFrac:  0.80,
		Medium:        tanks.MediumJetA,
		ChordSubdivs:  65,
	})
	if err != nil {
		t.Fatalf("BuildWingboxTank: %v", err)
	}
	assertWatertightManifold(t, tk.Mesh)
	assertSymmetricPositiveDefinite(t, tk.Full.InertiaCG, "wingbox_diamond")

	spanLen := (0.90 - 0.10) * halfSpan // 4.0 m
	exactArea := 0.0504 * chord * chord // 0.2016 m^2
	exactVol := exactArea * spanLen     // 0.8064 m^3
	relErr := math.Abs(tk.Full.UsableVolumeM3-exactVol) / exactVol
	if relErr >= 0.01 {
		t.Fatalf("wingbox prism volume error %.4f%% >= 1%% (got %.6f m^3, want %.6f m^3)", relErr*100, tk.Full.UsableVolumeM3, exactVol)
	}
	wantMass := tk.Full.UsableLiters * tanks.DensityJetAKgL
	if math.Abs(tk.Full.MassKg-wantMass) > 1e-6 {
		t.Fatalf("mass mismatch: got %g kg, want %g kg", tk.Full.MassKg, wantMass)
	}
	// Exact centroid: X = 3.0 + 0.5*chord = 4.0, Y = 0.5*(0.5 + 4.5) = 2.5, Z = 0.5.
	if tk.Full.CGCAD.Dist(math3d.Vec3{X: 4.0, Y: 2.5, Z: 0.5}) > 1e-3 {
		t.Fatalf("unexpected wingbox centroid %+v", tk.Full.CGCAD)
	}

	// Adding skin, spar, and rib allowances must strictly reduce usable volume.
	tkInset, err := tanks.BuildWingboxTank(wing, tanks.WingboxTankSpec{
		ID:             "wb_inset",
		EtaIn:          0.10,
		EtaOut:         0.90,
		FrontSparFrac:  0.20,
		RearSparFrac:   0.80,
		SkinAllowanceM: 0.008,
		SparAllowanceM: 0.015,
		RibAllowanceM:  0.040,
		Medium:         tanks.MediumAvgas100LL,
	})
	if err != nil {
		t.Fatalf("BuildWingboxTank with allowances: %v", err)
	}
	assertWatertightManifold(t, tkInset.Mesh)
	if tkInset.Full.UsableVolumeM3 >= tk.Full.UsableVolumeM3 {
		t.Fatalf("allowances did not reduce volume: %g >= %g", tkInset.Full.UsableVolumeM3, tk.Full.UsableVolumeM3)
	}

	// Symmetric left + right wingbox pair must balance to CG.Y == 0.
	left, right, err := tanks.BuildSymmetricWingboxTanks(wing, tanks.WingboxTankSpec{
		ID:            "main_wb",
		EtaIn:         0.12,
		EtaOut:        0.85,
		FrontSparFrac: 0.18,
		RearSparFrac:  0.68,
		Medium:        tanks.MediumJetA,
	})
	if err != nil {
		t.Fatalf("BuildSymmetricWingboxTanks: %v", err)
	}
	assertWatertightManifold(t, left.Mesh)
	assertWatertightManifold(t, right.Mesh)
	if math.Abs(left.Full.MassKg-right.Full.MassKg) > 1e-9 {
		t.Fatalf("left/right mass asymmetry: %g vs %g", left.Full.MassKg, right.Full.MassKg)
	}
	if math.Abs(left.Full.CGCAD.Y+right.Full.CGCAD.Y) > 1e-9 {
		t.Fatalf("left/right Y CG not mirrored: %g vs %g", left.Full.CGCAD.Y, right.Full.CGCAD.Y)
	}
}

func TestFuselageConformalTank_CylinderAndHalfCylinderAccuracy(t *testing.T) {
	t.Parallel()

	// Right circular cylinder of radius R = 1.0 m (Width = Height = 2.0 m), axial length 10.0 m.
	const radius = 1.0
	fus := model.FuselageSpec{
		ID:        "fus_main",
		Name:      "Fuselage",
		Role:      "fuselage",
		OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 2 * radius, Height: 2 * radius, Shape: "ellipse"},
			{StationX: 10.0, Width: 2 * radius, Height: 2 * radius, Shape: "ellipse"},
		},
	}

	// 1. Full circular cylinder section [x=2..6] (L = 4 m), unclipped Z [-1.5..+1.5].
	fullCyl, err := tanks.BuildFuselageConformalTank(fus, tanks.FuselageTankSpec{
		ID:       "cyl_full",
		XStart:   2.0,
		XEnd:     6.0,
		FloorZ:   -1.5,
		CeilingZ: 1.5,
		Medium:   tanks.MediumJetA,
	})
	if err != nil {
		t.Fatalf("BuildFuselageConformalTank full cylinder: %v", err)
	}
	assertWatertightManifold(t, fullCyl.Mesh)
	assertSymmetricPositiveDefinite(t, fullCyl.Full.InertiaCG, "fuselage_full_cylinder")

	wantCylVol := math.Pi * radius * radius * 4.0
	relErrFull := math.Abs(fullCyl.Full.UsableVolumeM3-wantCylVol) / wantCylVol
	if relErrFull >= 0.01 {
		t.Fatalf("full cylinder volume error %.4f%% >= 1%% (got %.6f, want %.6f)", relErrFull*100, fullCyl.Full.UsableVolumeM3, wantCylVol)
	}

	// 2. Lower belly half-cylinder tank clipped at FloorZ = -1.0, CeilingZ = 0.0 (under cabin floor!).
	// Exact volume = 0.5 * pi * R^2 * L; exact semicircular Z centroid = -4*R / (3*pi).
	bellyTank, err := tanks.BuildFuselageConformalTank(fus, tanks.FuselageTankSpec{
		ID:       "belly_aux",
		XStart:   2.0,
		XEnd:     6.0,
		FloorZ:   -1.0,
		CeilingZ: 0.0,
		Medium:   tanks.MediumLH2,
	})
	if err != nil {
		t.Fatalf("BuildFuselageConformalTank half cylinder: %v", err)
	}
	assertWatertightManifold(t, bellyTank.Mesh)
	assertSymmetricPositiveDefinite(t, bellyTank.Full.InertiaCG, "fuselage_half_cylinder")

	wantHalfVol := 0.5 * wantCylVol
	relErrHalf := math.Abs(bellyTank.Full.UsableVolumeM3-wantHalfVol) / wantHalfVol
	if relErrHalf >= 0.01 {
		t.Fatalf("half-cylinder clipped volume error %.4f%% >= 1%% (got %.6f, want %.6f)", relErrHalf*100, bellyTank.Full.UsableVolumeM3, wantHalfVol)
	}
	wantZCG := -4.0 * radius / (3.0 * math.Pi)
	if math.Abs(bellyTank.Full.CGCAD.Z-wantZCG) > 0.005 {
		t.Fatalf("half-cylinder Z centroid = %.5f, want %.5f", bellyTank.Full.CGCAD.Z, wantZCG)
	}
	if math.Abs(bellyTank.Full.CGCAD.X-4.0) > 1e-4 {
		t.Fatalf("half-cylinder X centroid = %.5f, want 4.0", bellyTank.Full.CGCAD.X)
	}
}

func TestFuelBurnSloshAndMultiTankSequencing(t *testing.T) {
	t.Parallel()

	// Swept wingbox pair (FeedPriority = 2, aft CG around X ~ 5.8 m) +
	// Forward fuselage auxiliary tank (FeedPriority = 1, forward CG at X = 2.5 m).
	fus := model.FuselageSpec{
		ID: "fus",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.6, Height: 1.6, Shape: "ellipse"},
			{StationX: 8.0, Width: 1.6, Height: 1.6, Shape: "ellipse"},
		},
	}
	auxTank, err := tanks.BuildFuselageConformalTank(fus, tanks.FuselageTankSpec{
		ID:           "fwd_aux",
		XStart:       1.0,
		XEnd:         4.0,
		FloorZ:       -0.8,
		CeilingZ:     0.2,
		Medium:       tanks.MediumJetA,
		FeedPriority: 1, // Burns FIRST
	})
	if err != nil {
		t.Fatalf("auxTank: %v", err)
	}

	// Test pitched slosh on the 3 m long fuselage tank at 50% fill:
	// Nose-up (+12 deg) must shift liquid CG aft (+X_CAD); nose-down (-12 deg) must shift CG forward (-X_CAD).
	stLevel, err := auxTank.EvaluateFill(0.50, tanks.AttitudeDeg{PitchDeg: 0, BankDeg: 0})
	if err != nil {
		t.Fatalf("EvaluateFill level: %v", err)
	}
	stNoseUp, err := auxTank.EvaluateFill(0.50, tanks.AttitudeDeg{PitchDeg: 12.0, BankDeg: 0})
	if err != nil {
		t.Fatalf("EvaluateFill nose-up: %v", err)
	}
	stNoseDown, err := auxTank.EvaluateFill(0.50, tanks.AttitudeDeg{PitchDeg: -12.0, BankDeg: 0})
	if err != nil {
		t.Fatalf("EvaluateFill nose-down: %v", err)
	}
	stBankRight, err := auxTank.EvaluateFill(0.50, tanks.AttitudeDeg{PitchDeg: 0, BankDeg: 15.0})
	if err != nil {
		t.Fatalf("EvaluateFill bank-right: %v", err)
	}

	if math.Abs(stNoseUp.Liquid.MassKg-stLevel.Liquid.MassKg) > 1e-4*stLevel.Liquid.MassKg {
		t.Fatalf("slosh attitude changed conserved liquid mass: %g vs %g", stNoseUp.Liquid.MassKg, stLevel.Liquid.MassKg)
	}
	if !(stNoseDown.Liquid.CGCAD.X < stLevel.Liquid.CGCAD.X-0.05 && stLevel.Liquid.CGCAD.X+0.05 < stNoseUp.Liquid.CGCAD.X) {
		t.Fatalf("expected X_CG(nose-down)=%.3f < X_CG(level)=%.3f < X_CG(nose-up)=%.3f",
			stNoseDown.Liquid.CGCAD.X, stLevel.Liquid.CGCAD.X, stNoseUp.Liquid.CGCAD.X)
	}
	if !(stBankRight.Liquid.CGCAD.Y > stLevel.Liquid.CGCAD.Y+0.03) {
		t.Fatalf("expected right bank to shift liquid CG right (+Y): got %.4f vs %.4f", stBankRight.Liquid.CGCAD.Y, stLevel.Liquid.CGCAD.Y)
	}
	assertSymmetricPositiveDefinite(t, stNoseUp.Liquid.InertiaCG, "pitched_slosh_inertia")

	// Swept main wingbox tanks (FeedPriority = 2, burn AFTER fwd_aux).
	sweptWing := model.WingSpec{
		ID:        "swept_wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 4.5, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.6, Chord: 2.4, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2415"}},
			{SpanY: 6.0, Chord: 1.2, SweepRad: 25.0 * math.Pi / 180.0, Dihedral: 4.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
		},
	}
	wbL, wbR, err := tanks.BuildSymmetricWingboxTanks(sweptWing, tanks.WingboxTankSpec{
		ID:            "main_wing_tank",
		EtaIn:         0.05,
		EtaOut:        0.85,
		FrontSparFrac: 0.18,
		RearSparFrac:  0.65,
		Medium:        tanks.MediumJetA,
		FeedPriority:  2,
	})
	if err != nil {
		t.Fatalf("BuildSymmetricWingboxTanks: %v", err)
	}

	curve, err := tanks.EvaluateBurnCurve([]*tanks.VolumetricTank{auxTank, wbL, wbR}, tanks.BurnSequenceOptions{
		Attitude:  tanks.AttitudeDeg{PitchDeg: 2.0, BankDeg: 0.0},
		Steps:     11,
		DryMassKg: 2800.0,
		DryCGCAD:  math3d.Vec3{X: 4.8, Y: 0.0, Z: 0.1},
		DryInertiaCG: math3d.Mat3{
			8500, 0, 0,
			0, 14200, 0,
			0, 0, 21000,
		},
	})
	if err != nil {
		t.Fatalf("EvaluateBurnCurve: %v", err)
	}
	if len(curve.Steps) != 11 {
		t.Fatalf("expected 11 burn steps, got %d", len(curve.Steps))
	}

	// Verify strict monotonic fuel mass decrease from 100% -> 0%, lateral symmetry (Y=0),
	// and forward-tank-first sequencing (FuelCG.X migrates aft toward wingbox CG as fwd_aux empties).
	for i := 1; i < len(curve.Steps); i++ {
		prev := curve.Steps[i-1]
		cur := curve.Steps[i]
		if !(cur.FuelMassKg < prev.FuelMassKg-1e-6) {
			t.Fatalf("step %d non-monotonic fuel mass: %g -> %g", i, prev.FuelMassKg, cur.FuelMassKg)
		}
		if math.Abs(cur.TotalCGCAD.Y) > 1e-5 {
			t.Fatalf("step %d symmetric burn drifted laterally: Y=%g", i, cur.TotalCGCAD.Y)
		}
		// While wbL/wbR are still 100% full, fwd_aux is burning first.
		if prev.TankStates[0].FillFraction > 0 && cur.TankStates[0].FillFraction == 0 {
			if cur.TankStates[1].FillFraction <= 0 || math.Abs(cur.TankStates[1].FillFraction-cur.TankStates[2].FillFraction) > 1e-9 {
				t.Fatalf("wing tanks did not remain balanced after aux depletion: L=%g R=%g",
					cur.TankStates[1].FillFraction, cur.TankStates[2].FillFraction)
			}
		}
	}
	firstFuelX := curve.Steps[0].FuelCGCAD.X
	lastActiveFuelX := curve.Steps[len(curve.Steps)-2].FuelCGCAD.X
	if !(lastActiveFuelX > firstFuelX+0.5) {
		t.Fatalf("expected aft fuel CG migration as forward tank burns first: start=%.3f end=%.3f", firstFuelX, lastActiveFuelX)
	}
	if curve.Steps[len(curve.Steps)-1].FuelMassKg != 0 {
		t.Fatalf("expected 0 kg fuel at final burn step, got %g", curve.Steps[len(curve.Steps)-1].FuelMassKg)
	}
}

func TestTanksFiniteValueGuards(t *testing.T) {
	t.Parallel()

	if _, err := tanks.ResolveDensityKgM3(tanks.MediumJetA, math.NaN(), 0); err == nil {
		t.Fatal("expected error for NaN density")
	}
	if _, err := tanks.FreeSurfaceUpVectorCAD(tanks.AttitudeDeg{PitchDeg: math.Inf(1)}); err == nil {
		t.Fatal("expected error for Inf pitch")
	}
	wing := model.WingSpec{
		ID: "w",
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 1, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 2, Chord: 1, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	if _, err := tanks.BuildWingboxTank(wing, tanks.WingboxTankSpec{EtaIn: 0.8, EtaOut: 0.2, FrontSparFrac: 0.2, RearSparFrac: 0.7}); err == nil {
		t.Fatal("expected error for EtaIn > EtaOut")
	}
	if _, err := tanks.BuildWingboxTank(wing, tanks.WingboxTankSpec{EtaIn: 0.1, EtaOut: 0.9, FrontSparFrac: 0.2, RearSparFrac: 0.7, SkinAllowanceM: 0.5}); err == nil {
		t.Fatal("expected error when skin allowance collapses wingbox cavity")
	}
}
