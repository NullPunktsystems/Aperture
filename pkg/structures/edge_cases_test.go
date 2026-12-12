package structures

import (
	"math"
	"math/cmplx"
	"testing"
)

func assertFinite(t *testing.T, label string, v float64) {
	t.Helper()
	if math.IsNaN(v) || math.IsInf(v, 0) {
		t.Fatalf("%s is non-finite: %v", label, v)
	}
}

func assertNotNaN(t *testing.T, label string, v float64) {
	t.Helper()
	if math.IsNaN(v) {
		t.Fatalf("%s is NaN", label)
	}
}

func TestEdgeCasesTheodorsenC(t *testing.T) {
	inputs := []float64{
		0, -1, -1e6, 1e-12, 1e-8, 0.2, 1.0, 100.0, 1e7,
		math.NaN(), math.Inf(1), math.Inf(-1),
	}
	for _, k := range inputs {
		c := TheodorsenC(k)
		if cmplx.IsNaN(c) || cmplx.IsInf(c) {
			t.Fatalf("TheodorsenC(%v) returned non-finite %v", k, c)
		}
	}
}

func TestEdgeCasesStaticAeroelastic(t *testing.T) {
	cases := []struct {
		name string
		spec DivergenceSpec
		rho  float64
	}{
		{"zero_all", DivergenceSpec{}, 0},
		{"negative_span_chord", DivergenceSpec{SpanHalfM: -5, ChordM: -1, GJ: 1e6, CLAlpha: -2, EFrac: 0.1, CLDeltaA: 0.5, CMDeltaA: -0.2}, -1.225},
		{"nan_inf_inputs", DivergenceSpec{SpanHalfM: math.NaN(), ChordM: math.Inf(1), GJ: math.NaN(), CLAlpha: math.NaN(), EFrac: math.NaN(), CLDeltaA: math.Inf(-1), CMDeltaA: math.NaN()}, math.NaN()},
		{"supersonic_high_q", DivergenceSpec{SpanHalfM: 4.5, ChordM: 2.5, GJ: 5e6, CLAlpha: 4.0, EFrac: 0.05, CLDeltaA: 0.3, CMDeltaA: -0.1}, 0.4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ComputeStaticAeroelastic(tc.spec, tc.rho)
			assertNotNaN(t, "QDivergencePa", res.QDivergencePa)
			assertNotNaN(t, "VDivergenceMS", res.VDivergenceMS)
			assertNotNaN(t, "QReversalPa", res.QReversalPa)
			assertNotNaN(t, "VReversalMS", res.VReversalMS)
		})
	}
}

func TestEdgeCasesPKFlutter(t *testing.T) {
	cases := []struct {
		name   string
		spec   TypicalSectionSpec
		vMin   float64
		vMax   float64
		vDive  float64
		nSteps int
	}{
		{"zero_section", TypicalSectionSpec{}, 0, 0, 0, 0},
		{"negative_airspeed_and_mass", TypicalSectionSpec{SemiChordB: -1, MassPerSpan: -10, InertiaEA: -5}, -100, -50, -10, 10},
		{"zero_frequencies", TypicalSectionSpec{SemiChordB: 0.9, MassPerSpan: 35, InertiaEA: 8, OmegaH: 0, OmegaTheta: 0, RhoKgM3: 1.225}, 10, 200, 150, 10},
		{"nan_inf_section", TypicalSectionSpec{SemiChordB: math.NaN(), MassPerSpan: math.Inf(1), InertiaEA: math.NaN(), OmegaH: math.NaN(), OmegaTheta: math.Inf(-1), RhoKgM3: math.NaN()}, math.NaN(), math.Inf(1), math.NaN(), 5},
		{"supersonic_sweep", TypicalSectionSpec{SemiChordB: 1.2, MassPerSpan: 120, StaticUnbal: 15, InertiaEA: 45, OmegaH: 60, OmegaTheta: 110, AH: -0.3, ZetaH: 0.02, ZetaTheta: 0.02, RhoKgM3: 0.36}, 500, 1500, 1200, 20},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := SolvePKFlutter2DOF(tc.spec, tc.vMin, tc.vMax, tc.vDive, tc.nSteps)
			assertFinite(t, "FlutterSpeedMS", rep.FlutterSpeedMS)
			assertFinite(t, "FlutterFreqRadS", rep.FlutterFreqRadS)
			assertFinite(t, "MarginPct", rep.MarginPct)
			for _, pt := range rep.Points {
				assertFinite(t, "VelocityMS", pt.VelocityMS)
				assertFinite(t, "FreqRadS", pt.FreqRadS)
				assertFinite(t, "DampingG", pt.DampingG)
				assertFinite(t, "ReducedK", pt.ReducedK)
			}
		})
	}
}

func TestEdgeCasesVnEnvelope(t *testing.T) {
	cases := []struct {
		name string
		in   VnInput
	}{
		{"zero_all", VnInput{}},
		{"negative_all", VnInput{Standard: StdFAR25Transport, MassKg: -500, WingAreaM2: -10, MAC: -2, RhoKgM3: -1.2, CLAlpha: -5, CLMaxPos: -1, CLMaxNeg: -1, VCEAS: -100, VDEAS: -200}},
		{"nan_inf_all", VnInput{Standard: StdMILA8861Fighter, MassKg: math.NaN(), WingAreaM2: math.Inf(-1), MAC: math.NaN(), AltGeomM: math.Inf(1), RhoKgM3: math.NaN(), CLAlpha: math.Inf(1), CLMaxPos: math.NaN(), CLMaxNeg: math.NaN(), VCEAS: math.NaN(), VDEAS: math.Inf(1), CustomNMax: math.Inf(1), CustomNMin: math.NaN()}},
		{"extreme_g_supersonic", VnInput{Standard: StdMILA8861Fighter, MassKg: 18000, WingAreaM2: 30, MAC: 3.5, AltGeomM: 15000, RhoKgM3: 0.19, CLAlpha: 3.2, CLMaxPos: 1.4, CLMaxNeg: 0.9, VCEAS: 600, VDEAS: 900, CustomNMax: 25, CustomNMin: -12}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vn := GenerateVnEnvelope(tc.in)
			for _, v := range []float64{vn.MassKg, vn.AltGeomM, vn.VS1, vn.VA, vn.VB, vn.VC, vn.VD, vn.NMax, vn.NMin, vn.UltimateFS, vn.KgGust} {
				assertFinite(t, tc.name, v)
			}
			for _, c := range vn.Corners {
				assertFinite(t, c.Name+".VEAS", c.VEAS)
				assertFinite(t, c.Name+".Nz", c.Nz)
				assertFinite(t, c.Name+".NzUlt", c.NzUlt)
			}
		})
	}
}

func TestEdgeCasesIntegrateSpanLoads(t *testing.T) {
	if d := IntegrateSpanLoads("empty", nil, nil, math.NaN(), math.Inf(1), math.NaN()); len(d.Y) != 0 {
		t.Fatalf("expected empty diag, got len=%d", len(d.Y))
	}
	stations := []SpanStationLoad{
		{Y: 0, Chord: -1, LiftPerM: math.NaN(), DragPerM: math.Inf(1), MomC4PerM: math.NaN(), MassPerM: -5, EI: math.NaN(), GJ: 0},
		{Y: 2.5, Chord: 2.0, LiftPerM: 1e5, DragPerM: 1e4, MomC4PerM: -5000, MassPerM: 100, EI: 1e7, GJ: 5e6},
		{Y: 5.0, Chord: 1.0, LiftPerM: 5e4, DragPerM: math.Inf(-1), MomC4PerM: 0, MassPerM: 50, EI: math.Inf(1), GJ: math.NaN()},
	}
	pts := []PointLoad{
		{Y: 1.0, ForceZN: math.NaN(), TorqueNm: math.Inf(1)},
		{Y: math.NaN(), ForceZN: 1000, TorqueNm: 500},
	}
	diag := IntegrateSpanLoads("edge", stations, pts, 25.0, math.NaN(), math.Inf(1))
	for i := range diag.Y {
		assertFinite(t, "Y", diag.Y[i])
		assertFinite(t, "ShearN", diag.ShearN[i])
		assertFinite(t, "BendNm", diag.BendNm[i])
		assertFinite(t, "TorsionNm", diag.TorsionNm[i])
		assertFinite(t, "DeflectionM", diag.DeflectionM[i])
		assertFinite(t, "TwistRad", diag.TwistRad[i])
	}
}

func TestEdgeCasesEvaluateWingbox(t *testing.T) {
	boxes := []WingboxStationSpec{
		{Y: 5.0, BoxWidthM: 0, BoxHeightM: -1, SkinUpperM: math.NaN(), SkinLowerM: 0, SparWebFrontM: -0.01, SparWebRearM: math.Inf(1), StringerArea: -1, StringerPitch: math.NaN(), Material: MaterialSpec{EModPa: 70e9, RhoKgM3: 0, Nu: 1.0, SigmaYield: 0, SigmaUlt: math.NaN(), TauUlt: -1}},
		{Y: 0.0, BoxWidthM: 0.8, BoxHeightM: 0.2, SkinUpperM: 0.004, SkinLowerM: 0.004, SparWebFrontM: 0.003, SparWebRearM: 0.003, StringerArea: 0.001, Material: MaterialSpec{EModPa: 65e9, IsComposite: true, XcPa: math.NaN(), SPa: 0}},
	}
	// Mismatched slice lengths must not panic.
	shortLoads := SpanLoadDiag{Y: []float64{5.0, 0.0}, BendNm: []float64{1000}}
	resShort := EvaluateWingbox("rev:short", boxes, shortLoads, 1.5)
	assertFinite(t, "short.MinOverallMoS", resShort.MinOverallMoS)

	// Degenerate geometry, material, safety factor, and NaN/Inf loads.
	badLoads := SpanLoadDiag{
		Y:         []float64{5.0, 0.0},
		BendNm:    []float64{math.NaN(), 1e7},
		ShearN:    []float64{math.Inf(1), -5e5},
		TorsionNm: []float64{math.Inf(-1), 2e5},
	}
	res := EvaluateWingbox("rev:edge", boxes, badLoads, math.NaN())
	assertFinite(t, "MinOverallMoS", res.MinOverallMoS)
	assertFinite(t, "WingboxMassKg", res.WingboxMassKg)
	if res.WingboxMassKg < 0 {
		t.Fatalf("negative WingboxMassKg: %v", res.WingboxMassKg)
	}
	for _, s := range res.Skins {
		assertFinite(t, "Skin.SigmaAppPa", s.SigmaAppPa)
		assertFinite(t, "Skin.MoSBend", s.MoSBend)
		assertFinite(t, "Skin.MoSBuckle", s.MoSBuckle)
	}
	for _, sp := range res.Spars {
		assertFinite(t, "Spar.MoSShear", sp.MoSShear)
	}
	for _, fj := range res.FastenerJoints {
		assertFinite(t, "Fastener.MoSShear", fj.MoSShear)
		assertFinite(t, "Fastener.MoSBearing", fj.MoSBearing)
	}
	for _, cl := range res.CompositeLaminates {
		assertFinite(t, "Composite.TsaiWuIndex", cl.TsaiWuIndex)
		assertFinite(t, "Composite.MoSFPF", cl.MoSFPF)
	}
}
