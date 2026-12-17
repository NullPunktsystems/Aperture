package composites_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
)

func assert3x3SPD(t *testing.T, m [3][3]float64, name string) {
	t.Helper()
	for r := 0; r < 3; r++ {
		for c := r + 1; c < 3; c++ {
			scale := math.Max(1.0, math.Abs(m[r][r])+math.Abs(m[c][c]))
			if math.Abs(m[r][c]-m[c][r]) > 1e-10*scale {
				t.Fatalf("%s not symmetric at (%d,%d): %g vs %g", name, r, c, m[r][c], m[c][r])
			}
		}
	}
	m1 := m[0][0]
	m2 := m[0][0]*m[1][1] - m[0][1]*m[1][0]
	det := m[0][0]*(m[1][1]*m[2][2]-m[1][2]*m[2][1]) -
		m[0][1]*(m[1][0]*m[2][2]-m[1][2]*m[2][0]) +
		m[0][2]*(m[1][0]*m[2][1]-m[1][1]*m[2][0])
	if m1 <= 0 || m2 <= 0 || det <= 0 {
		t.Fatalf("%s not positive-definite: m1=%g m2=%g det=%g", name, m1, m2, det)
	}
}

func TestCLTSymmetryQuasiIsotropicAndWarpage(t *testing.T) {
	t.Parallel()

	// Verify all built-in plies and cores pass thermodynamic validation.
	for _, p := range composites.ListPlies() {
		if err := composites.ValidatePlyMaterial(p); err != nil {
			t.Fatalf("ValidatePlyMaterial(%s): %v", p.ID, err)
		}
	}
	for _, c := range composites.ListCores() {
		if err := composites.ValidateCoreMaterial(c); err != nil {
			t.Fatalf("ValidateCoreMaterial(%s): %v", c.ID, err)
		}
	}

	// 1. Symmetric quasi-isotropic [0 / +45 / -45 / 90]s CFK IM7/8552 laminate:
	//    - B == 0 everywhere
	//    - A and D symmetric positive-definite
	//    - In-plane isotropic identity: Ex == Ey and Gxy == Ex / (2 * (1 + NuXY))
	//    - Balanced (A16 = A26 = 0) and zero cure-warpage curvature
	qi := composites.NewQuasiIsotropicLaminate("wing_skin_qi", "CFK_IM7_8552_UD", nil)
	clt, err := composites.EvaluateCLT(qi)
	if err != nil {
		t.Fatalf("EvaluateCLT(qi): %v", err)
	}
	if clt.NumStructuralPlies != 8 {
		t.Fatalf("expected 8 plies, got %d", clt.NumStructuralPlies)
	}
	if !clt.IsSymmetric || !clt.IsBalanced || clt.CureWarpageRisk {
		t.Fatalf("expected symmetric, balanced, warpage-free laminate: sym=%v bal=%v warp=%v",
			clt.IsSymmetric, clt.IsBalanced, clt.CureWarpageRisk)
	}
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			if math.Abs(clt.B[r][c]) > 1e-6 {
				t.Fatalf("expected B[%d][%d] == 0 for symmetric layup, got %g", r, c, clt.B[r][c])
			}
		}
	}
	assert3x3SPD(t, clt.A, "A_qi")
	assert3x3SPD(t, clt.D, "D_qi")

	if math.Abs(clt.ExGPa-clt.EyGPa) > 1e-6 {
		t.Fatalf("quasi-isotropic Ex (%g GPa) != Ey (%g GPa)", clt.ExGPa, clt.EyGPa)
	}
	wantGxy := clt.ExGPa / (2.0 * (1.0 + clt.NuXY))
	if math.Abs(clt.GxyGPa-wantGxy) > 1e-5 {
		t.Fatalf("quasi-isotropic shear modulus Gxy=%g GPa violates E/(2*(1+nu))=%g GPa", clt.GxyGPa, wantGxy)
	}

	// 2. Unsymmetric [0 / 90] GFK E-Glass cross-ply laminate MUST exhibit B11 != 0 and CureWarpageRisk.
	unsym := composites.Laminate{
		ID:        "unsym_0_90",
		Symmetric: false,
		Plies: []composites.PlyLayer{
			{MaterialID: "GFK_EGLASS_UD", AngleDeg: 0},
			{MaterialID: "GFK_EGLASS_UD", AngleDeg: 90},
		},
	}
	cltUnsym, err := composites.EvaluateCLT(unsym)
	if err != nil {
		t.Fatalf("EvaluateCLT(unsym): %v", err)
	}
	if cltUnsym.IsSymmetric || !cltUnsym.CureWarpageRisk {
		t.Fatalf("expected unsymmetric [0/90] laminate to flag IsSymmetric=false and CureWarpageRisk=true")
	}
	if math.Abs(cltUnsym.B[0][0]) < 1.0 {
		t.Fatalf("expected non-zero B11 coupling for [0/90], got %g", cltUnsym.B[0][0])
	}
	assert3x3SPD(t, cltUnsym.A, "A_unsym")
	assert3x3SPD(t, cltUnsym.D, "D_unsym")
}

func TestTsaiWuFailureIndexScalingAndUniaxialTruth(t *testing.T) {
	t.Parallel()

	// Unidirectional [0]_4 T700 UD laminate loaded at exact longitudinal tensile strength:
	// Nx_ult = Xt (MPa) * 1e6 * H (m) -> must yield Tsai-Wu FI = 1.0 and RF = 1.0!
	mat, ok := composites.LookupPly("CFK_T700_UD")
	if !ok {
		t.Fatal("missing CFK_T700_UD")
	}
	ud := composites.Laminate{
		ID:        "ud_0",
		Symmetric: true,
		Plies: []composites.PlyLayer{
			{MaterialID: "CFK_T700_UD", AngleDeg: 0},
			{MaterialID: "CFK_T700_UD", AngleDeg: 0},
		},
	}
	hM := ud.TotalThicknessMM() * 1e-3
	nxTensUlt := mat.XtMPa * 1e6 * hM

	resUlt, err := composites.EvaluateStrength(ud, composites.InPlaneAndBendingLoad{Nx: nxTensUlt})
	if err != nil {
		t.Fatalf("EvaluateStrength ult tension: %v", err)
	}
	if math.Abs(resUlt.MaxTsaiWuFI-1.0) > 1e-3 || math.Abs(resUlt.MinTsaiWuRF-1.0) > 1e-3 {
		t.Fatalf("at exact Xt load expected FI=1.0 RF=1.0, got FI=%.5f RF=%.5f", resUlt.MaxTsaiWuFI, resUlt.MinTsaiWuRF)
	}

	// Half load -> Reserve Factor must double to 2.0!
	resHalf, err := composites.EvaluateStrength(ud, composites.InPlaneAndBendingLoad{Nx: 0.5 * nxTensUlt})
	if err != nil {
		t.Fatalf("EvaluateStrength half tension: %v", err)
	}
	if math.Abs(resHalf.MinTsaiWuRF-2.0) > 1e-3 {
		t.Fatalf("at 0.5*Xt load expected RF=2.0, got %.5f", resHalf.MinTsaiWuRF)
	}
	if !(resHalf.MaxTsaiWuFI < resUlt.MaxTsaiWuFI && !resHalf.FirstPlyFailed) {
		t.Fatalf("expected half load FI < 1, got FI=%.5f failed=%v", resHalf.MaxTsaiWuFI, resHalf.FirstPlyFailed)
	}

	// Exact uniaxial compressive ultimate load Nx = -Xc * H -> FI = 1.0, RF = 1.0.
	nxCompUlt := -mat.XcMPa * 1e6 * hM
	resComp, err := composites.EvaluateStrength(ud, composites.InPlaneAndBendingLoad{Nx: nxCompUlt})
	if err != nil {
		t.Fatalf("EvaluateStrength ult compression: %v", err)
	}
	if math.Abs(resComp.MaxTsaiWuFI-1.0) > 1e-3 || math.Abs(resComp.MinTsaiWuRF-1.0) > 1e-3 {
		t.Fatalf("at exact -Xc load expected FI=1.0 RF=1.0, got FI=%.5f RF=%.5f", resComp.MaxTsaiWuFI, resComp.MinTsaiWuRF)
	}
}

func TestSandwichPanelBucklingWrinklingAndCrimping(t *testing.T) {
	t.Parallel()

	mono := composites.NewQuasiIsotropicLaminate("mono_skin", "CFK_IM7_8552_UD", nil)
	sand := composites.NewQuasiIsotropicLaminate("sand_skin", "CFK_IM7_8552_UD", &composites.SandwichCoreLayer{
		MaterialID:  "CORE_NOMEX_HRH10_48",
		ThicknessMM: 12.0,
	})

	cltMono, err := composites.EvaluateCLT(mono)
	if err != nil {
		t.Fatalf("EvaluateCLT(mono): %v", err)
	}
	cltSand, err := composites.EvaluateCLT(sand)
	if err != nil {
		t.Fatalf("EvaluateCLT(sand): %v", err)
	}
	if !cltSand.IsSymmetric {
		t.Fatalf("expected symmetric sandwich panel B=0")
	}
	assert3x3SPD(t, cltSand.D, "D_sandwich")
	if cltSand.D[0][0] < 50.0*cltMono.D[0][0] {
		t.Fatalf("12mm Nomex core should boost D11 by >50x: got %g vs %g", cltSand.D[0][0], cltMono.D[0][0])
	}

	in := composites.PanelBucklingInput{LengthAM: 0.80, WidthBM: 0.45, NxCompNm: 45000.0}
	bMono, err := composites.EvaluatePanelBuckling(mono, in)
	if err != nil {
		t.Fatalf("EvaluatePanelBuckling(mono): %v", err)
	}
	bSand, err := composites.EvaluatePanelBuckling(sand, in)
	if err != nil {
		t.Fatalf("EvaluatePanelBuckling(sand): %v", err)
	}

	if !(bSand.GoverningCriticalLoadNm > 15.0*bMono.GoverningCriticalLoadNm) {
		t.Fatalf("expected sandwich panel buckling capacity >> monolithic: %g vs %g N/m",
			bSand.GoverningCriticalLoadNm, bMono.GoverningCriticalLoadNm)
	}
	if bSand.WrinklingCriticalStressMPa <= 0 || bSand.CoreShearCrimpingNm <= 0 || bSand.HoneycombDimplingStressMPa <= 0 {
		t.Fatalf("expected positive wrinkling, crimping, and honeycomb dimpling checks: %+v", bSand)
	}
	if !(bSand.ShearKnockdownBucklingNm < bSand.GlobalEulerBucklingNm) {
		t.Fatalf("expected core-shear flexibility knockdown < pure Kirchhoff Euler load: %g vs %g",
			bSand.ShearKnockdownBucklingNm, bSand.GlobalEulerBucklingNm)
	}
}

func TestMassSyncAndTDPPlyBookExport(t *testing.T) {
	t.Parallel()

	wingLam := composites.NewQuasiIsotropicLaminate("wing_skin", "CFK_IM7_8552_UD", &composites.SandwichCoreLayer{
		MaterialID:             "CORE_ROHACELL_71WF",
		ThicknessMM:            6.0,
		AdhesiveFilmGm2PerSide: 180.0,
	})
	fusLam := composites.NewQuasiIsotropicLaminate("fus_skin", "GFK_S2GLASS_UD", nil)

	// Verify exact thickness and areal weight accounting:
	// 8 plies IM7 (0.131 mm, 208.3 g/m^2) + 6 mm Rohacell 71WF (75 kg/m^3 -> 450 g/m^2) + 2*180 g/m^2 adhesive.
	wantThick := 8*0.131 + 6.0
	wantGm2 := 8*208.3 + 6.0*75.0 + 2*180.0
	if math.Abs(wingLam.TotalThicknessMM()-wantThick) > 1e-6 {
		t.Fatalf("TotalThicknessMM = %g, want %g", wingLam.TotalThicknessMM(), wantThick)
	}
	if math.Abs(wingLam.ArealDensityGm2()-wantGm2) > 1e-6 {
		t.Fatalf("ArealDensityGm2 = %g, want %g", wingLam.ArealDensityGm2(), wantGm2)
	}

	// Sync directly into pkg/mass.OMLMassOptions and verify EstimateOMLMass uses exact areal weights!
	ac := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fus_main",
					Sections: []model.FuselageSection{
						{StationX: 0, Width: 1.4, Height: 1.4, Shape: "ellipse"},
						{StationX: 6, Width: 1.4, Height: 1.4, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing_main",
					Role:      "main_wing",
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 1.8, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 5, Chord: 1.2, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
			},
		},
	}

	baseOpts := mass.OMLMassOptions{
		ComponentArealGm2: map[string]float64{"untouched_part": 1234.0},
	}
	syncedOpts := composites.ApplyToOMLMassOptions(baseOpts, map[string]composites.Laminate{
		"wing_main": wingLam,
		"fus_main":  fusLam,
	})
	// Caller's original map must not be mutated.
	if _, mutated := baseOpts.ComponentArealGm2["wing_main"]; mutated {
		t.Fatal("ApplyToOMLMassOptions mutated base.ComponentArealGm2 in-place")
	}
	if syncedOpts.ComponentArealGm2["untouched_part"] != 1234.0 {
		t.Fatal("ApplyToOMLMassOptions dropped existing ComponentArealGm2 entry")
	}

	omlMasses := mass.EstimateOMLMass(ac, syncedOpts)
	if len(omlMasses) != 2 {
		t.Fatalf("expected 2 OML component masses, got %d", len(omlMasses))
	}
	for _, cm := range omlMasses {
		switch cm.ID {
		case "fus_main":
			if math.Abs(cm.ArealDensityGm2-fusLam.ArealDensityGm2()) > 1e-6 {
				t.Fatalf("fus_main areal density=%g, want %g", cm.ArealDensityGm2, fusLam.ArealDensityGm2())
			}
		case "wing_main":
			if math.Abs(cm.ArealDensityGm2-wingLam.ArealDensityGm2()) > 1e-6 {
				t.Fatalf("wing_main areal density=%g, want %g", cm.ArealDensityGm2, wingLam.ArealDensityGm2())
			}
			wantMass := cm.WetAreaM2 * wingLam.ArealDensityKgM2()
			if math.Abs(cm.MassKg-wantMass) > 1e-6 {
				t.Fatalf("wing_main mass=%g kg, want %g kg", cm.MassKg, wantMass)
			}
		}
	}

	// Build TDP PlyBook + flat 2D CutPatternTable.
	const panelArea = 4.5
	pb, cut := composites.BuildTDPPlyBook("wing_upper_skin", wingLam, panelArea)
	if len(pb.Plies) != 8 || len(cut.Rows) != 8 {
		t.Fatalf("expected 8 plies in PlyBook and CutPatternTable, got %d and %d", len(pb.Plies), len(cut.Rows))
	}
	if len(pb.CoreZones) != 1 || cut.CoreMassKg <= 0 || cut.AdhesiveMassKg <= 0 {
		t.Fatalf("expected core zone and positive core/adhesive mass in TDP export: %+v", cut)
	}
	if pb.MaxDropOffRatio > 0.05 {
		t.Fatalf("expected drop-off ratio <= 0.05 (1:20), got %g", pb.MaxDropOffRatio)
	}
	wantPanelMass := panelArea * wingLam.ArealDensityKgM2()
	if math.Abs(pb.TotalMassKg-wantPanelMass) > 1e-6 || math.Abs(cut.TotalMassKg-wantPanelMass) > 1e-6 {
		t.Fatalf("TDP panel mass mismatch: pb=%g cut=%g want=%g", pb.TotalMassKg, cut.TotalMassKg, wantPanelMass)
	}
	for i, row := range cut.Rows {
		if math.Abs(row.ArrowVector2D.Norm()-1.0) > 1e-9 {
			t.Fatalf("row %d orientation arrow not unit length: %+v", i, row.ArrowVector2D)
		}
	}
}

func TestCompositesFiniteValueGuards(t *testing.T) {
	t.Parallel()

	badPly := composites.PlyMaterial{
		ID: "BAD", E1GPa: 100, E2GPa: 100, G12GPa: 5, Nu12: 1.5, // violates 1 - nu12*nu21 > 0
		CuredThickMM: 0.1, DensityKgM3: 1500, XtMPa: 500, XcMPa: 500, YtMPa: 50, YcMPa: 50, S12MPa: 50,
	}
	if err := composites.ValidatePlyMaterial(badPly); err == nil {
		t.Fatal("expected thermodynamic Poisson error for Nu12=1.5 on E1=E2")
	}
	lam := composites.NewQuasiIsotropicLaminate("ok", "CFK_IM7_8552_UD", nil)
	if _, err := composites.EvaluateStrength(lam, composites.InPlaneAndBendingLoad{Nx: math.NaN()}); err == nil {
		t.Fatal("expected error for NaN load")
	}
	if _, err := composites.EvaluatePanelBuckling(lam, composites.PanelBucklingInput{LengthAM: -1, WidthBM: 0.5, NxCompNm: 1000}); err == nil {
		t.Fatal("expected error for negative panel length")
	}
}
