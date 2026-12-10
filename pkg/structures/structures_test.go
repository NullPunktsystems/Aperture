package structures

import (
	"math"
	"testing"
)

func TestVnEnvelopeAndSpanLoadsExactUniformBeam(t *testing.T) {
	vn := GenerateVnEnvelope(VnInput{
		Standard: StdMILA8861Fighter, MassKg: 10000, WingAreaM2: 27.87, MAC: 3.45,
		AltGeomM: 0, RhoKgM3: 1.225, CLAlpha: 3.8, CLMaxPos: 1.6, CLMaxNeg: 1.0,
		VCEAS: 280, VDEAS: 360,
	})
	if vn.NMax != 9.0 || vn.NMin != -3.0 || len(vn.Corners) < 5 {
		t.Fatalf("unexpected fighter V-n envelope: %+v", vn)
	}

	// Exact uniform cantilevered beam verification: L = 10 m, constant load w = 1000 N/m.
	// Exact root shear V(0) = w*L = 10,000 N; exact root bending M(0) = w*L^2/2 = 50,000 N*m.
	n := 101
	stations := make([]SpanStationLoad, n)
	for i := 0; i < n; i++ {
		y := 10.0 * float64(i) / float64(n-1)
		stations[i] = SpanStationLoad{Y: y, Chord: 2.0, LiftPerM: 1000.0, EI: 1e7, GJ: 5e6}
	}
	diag := IntegrateSpanLoads("main_wing", stations, nil, 1.0, 0.0, 0.0)
	if math.Abs(diag.ShearN[0]-10000.0)/10000.0 > 1e-4 {
		t.Fatalf("root shear = %.2f N, want 10000 N", diag.ShearN[0])
	}
	if math.Abs(diag.BendNm[0]-50000.0)/50000.0 > 1e-3 {
		t.Fatalf("root bending = %.2f N*m, want 50000 N*m", diag.BendNm[0])
	}
	// Exact uniform beam tip deflection w(L) = w*L^4 / (8*EI) = 1000 * 10000 / (8e7) = 0.125 m.
	if math.Abs(diag.DeflectionM[n-1]-0.125)/0.125 > 1e-2 {
		t.Fatalf("tip deflection = %.5f m, want 0.125 m", diag.DeflectionM[n-1])
	}
}

func TestWingboxAndStructuralSizingResult(t *testing.T) {
	stations := []SpanStationLoad{
		{Y: 0, Chord: 2.5, LiftPerM: 15000},
		{Y: 2.5, Chord: 2.0, LiftPerM: 12000},
		{Y: 5.0, Chord: 1.5, LiftPerM: 5000},
	}
	diag := IntegrateSpanLoads("main_wing", stations, nil, 1.0, 0, 0)
	boxes := []WingboxStationSpec{
		{Y: 0, BoxWidthM: 1.0, BoxHeightM: 0.25, SkinUpperM: 0.005, SkinLowerM: 0.005, SparWebFrontM: 0.004, SparWebRearM: 0.003, StringerArea: 0.0012, StringerPitch: 0.12, Material: MatCFRPIM7},
		{Y: 2.5, BoxWidthM: 0.8, BoxHeightM: 0.20, SkinUpperM: 0.004, SkinLowerM: 0.004, SparWebFrontM: 0.003, SparWebRearM: 0.0025, StringerArea: 0.0008, StringerPitch: 0.12, Material: MatCFRPIM7},
		{Y: 5.0, BoxWidthM: 0.6, BoxHeightM: 0.15, SkinUpperM: 0.003, SkinLowerM: 0.003, SparWebFrontM: 0.002, SparWebRearM: 0.002, StringerArea: 0.0005, StringerPitch: 0.12, Material: MatCFRPIM7},
	}
	res := EvaluateWingbox("rev:test", boxes, diag, 1.5)
	if len(res.Spars) != 6 || len(res.Ribs) != 3 || len(res.FastenerJoints) != 3 || len(res.CompositeLaminates) != 3 {
		t.Fatalf("incomplete StructuralSizingResult: spars=%d ribs=%d fast=%d comp=%d",
			len(res.Spars), len(res.Ribs), len(res.FastenerJoints), len(res.CompositeLaminates))
	}
	if res.MinOverallMoS < 0 {
		t.Fatalf("expected positive MoS on sized CFRP wingbox, got %.3f", res.MinOverallMoS)
	}
	for _, fj := range res.FastenerJoints {
		if fj.EdgeDistanceM < 2.0*fj.DiameterM {
			t.Fatalf("DFM 2D edge distance violation on %+v", fj)
		}
	}
}

func TestStaticDivergenceAndGolandPKFlutter(t *testing.T) {
	// Static divergence check.
	sa := ComputeStaticAeroelastic(DivergenceSpec{
		SpanHalfM: 6.096, ChordM: 1.8288, GJ: 0.99e6, CLAlpha: 2.0 * math.Pi,
		EFrac: 0.08, CLDeltaA: 0.5, CMDeltaA: -0.15,
	}, 1.225)
	if sa.VDivergenceMS < 150 || sa.VDivergenceMS > 500 || sa.VReversalMS <= 0 {
		t.Fatalf("unexpected static aeroelastic speeds: %+v", sa)
	}

	// Goland (1945) classic wing benchmark typical-section parameters:
	// b = 0.9144 m (3 ft), m = 35.71 kg/m, x_theta = 0.20 (S_theta = m*x_theta*b = 6.53 kg*m/m),
	// I_theta = 8.64 kg*m^2/m, a_h = -0.34, omega_h = 50.0 rad/s (1st bending), omega_theta = 90.0 rad/s (1st torsion).
	// Benchmark flutter speed ~ 135-145 m/s, frequency ~ 68-75 rad/s.
	goland := TypicalSectionSpec{
		SemiChordB: 0.9144, MassPerSpan: 35.71, StaticUnbal: 35.71 * 0.20 * 0.9144,
		InertiaEA: 8.64, OmegaH: 50.0, OmegaTheta: 90.0, AH: -0.34, RhoKgM3: 1.225,
	}
	fl := SolvePKFlutter2DOF(goland, 40.0, 220.0, 110.0, 45)
	if !fl.FoundFlutter {
		t.Fatalf("expected Goland flutter onset within [40, 220] m/s")
	}
	if fl.FlutterSpeedMS < 115.0 || fl.FlutterSpeedMS > 170.0 {
		t.Fatalf("Goland flutter speed = %.2f m/s (freq=%.2f rad/s), out of expected benchmark band",
			fl.FlutterSpeedMS, fl.FlutterFreqRadS)
	}
}

func TestVnEnvelopeGuardsAndRightBoundaryClosure(t *testing.T) {
	cases := []struct {
		name string
		in   VnInput
	}{
		{name: "zero_mass_fighter", in: VnInput{Standard: StdMILA8861Fighter, MassKg: 0, WingAreaM2: 28}},
		{name: "negative_mass_transport", in: VnInput{Standard: StdFAR25Transport, MassKg: -100, WingAreaM2: 28}},
		{name: "nan_inputs", in: VnInput{Standard: StdFAR23Normal, MassKg: math.NaN(), WingAreaM2: math.Inf(1), MAC: math.NaN()}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vn := GenerateVnEnvelope(tc.in)
			for _, v := range []float64{vn.MassKg, vn.VS1, vn.VA, vn.VB, vn.VC, vn.VD, vn.NMax, vn.NMin, vn.KgGust} {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					t.Fatalf("non-finite scalar in VnEnvelope: %+v", vn)
				}
			}
			for _, pt := range vn.ManeuverPos {
				if math.IsNaN(pt[0]) || math.IsNaN(pt[1]) || math.IsInf(pt[0], 0) || math.IsInf(pt[1], 0) {
					t.Fatalf("non-finite ManeuverPos point: %+v", pt)
				}
			}
			for _, pt := range vn.ManeuverNeg {
				if math.IsNaN(pt[0]) || math.IsNaN(pt[1]) || math.IsInf(pt[0], 0) || math.IsInf(pt[1], 0) {
					t.Fatalf("non-finite ManeuverNeg point: %+v", pt)
				}
			}
		})
	}

	fighter := GenerateVnEnvelope(VnInput{
		Standard: StdMILA8861Fighter, MassKg: 10000, WingAreaM2: 27.87, MAC: 3.45,
		RhoKgM3: 1.225, CLAlpha: 3.8, CLMaxPos: 1.6, CLMaxNeg: 1.0, VCEAS: 280, VDEAS: 360,
	})
	lastPos := fighter.ManeuverPos[len(fighter.ManeuverPos)-1]
	lastNeg := fighter.ManeuverNeg[len(fighter.ManeuverNeg)-1]
	if math.Abs(lastPos[0]-fighter.VD) > 1e-9 || math.Abs(lastPos[1]-lastNeg[1]) > 1e-9 {
		t.Fatalf("MIL-A-8861 right boundary not closed at V_D: lastPos=%v lastNeg=%v VD=%g", lastPos, lastNeg, fighter.VD)
	}
}
