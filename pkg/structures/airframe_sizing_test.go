package structures

import (
	"math"
	"testing"
)

func TestWingboxRealShearBucklingCripplingAndBrazierRibCrush(t *testing.T) {
	stations := []SpanStationLoad{
		{Y: 0, Chord: 2.0, LiftPerM: 12000},
		{Y: 2.0, Chord: 1.6, LiftPerM: 9000},
		{Y: 4.0, Chord: 1.2, LiftPerM: 4000},
	}
	diag := IntegrateSpanLoads("main_wing", stations, nil, 1.0, 0, 0)

	// Thin spar web should trigger lower shear-buckling MoS than a thick spar web,
	// and MoSCripple / MoSCrush must NOT be identical copies of MoSBuckle / MoSShear!
	thinBoxes := []WingboxStationSpec{
		{Y: 0, BoxWidthM: 0.9, BoxHeightM: 0.24, SkinUpperM: 0.004, SkinLowerM: 0.004, SparWebFrontM: 0.0012, SparWebRearM: 0.0012, StringerArea: 0.0010, StringerPitch: 0.12, RibSpacingM: 0.45, Material: MatAl7075T6},
		{Y: 2.0, BoxWidthM: 0.7, BoxHeightM: 0.19, SkinUpperM: 0.003, SkinLowerM: 0.003, SparWebFrontM: 0.0010, SparWebRearM: 0.0010, StringerArea: 0.0007, StringerPitch: 0.12, RibSpacingM: 0.40, Material: MatAl7075T6},
		{Y: 4.0, BoxWidthM: 0.5, BoxHeightM: 0.14, SkinUpperM: 0.002, SkinLowerM: 0.002, SparWebFrontM: 0.0008, SparWebRearM: 0.0008, StringerArea: 0.0004, StringerPitch: 0.12, RibSpacingM: 0.35, Material: MatAl7075T6},
	}
	thickBoxes := make([]WingboxStationSpec, len(thinBoxes))
	copy(thickBoxes, thinBoxes)
	for i := range thickBoxes {
		thickBoxes[i].SparWebFrontM *= 3.0
		thickBoxes[i].SparWebRearM *= 3.0
	}

	resThin := EvaluateWingbox("rev:thin", thinBoxes, diag, 1.5)
	resThick := EvaluateWingbox("rev:thick", thickBoxes, diag, 1.5)

	// 1. Spar web shear buckling scales with (t_w/h)^2 -> thick web has strictly higher MoSShearBuckle.
	if resThick.Spars[0].MoSShearBuckle <= resThin.Spars[0].MoSShearBuckle {
		t.Fatalf("expected thicker spar web to increase MoSShearBuckle: thin=%.3f thick=%.3f",
			resThin.Spars[0].MoSShearBuckle, resThick.Spars[0].MoSShearBuckle)
	}

	// 2. Stringer MoSCripple is independent of SkinPanel MoSBuckle (Gerard-Becker crippling).
	if math.Abs(resThin.Stringers[0].MoSCripple-resThin.Skins[0].MoSBuckle) < 1e-6 {
		t.Fatalf("MoSCripple (%.4f) appears stubbed equal to skin MoSBuckle (%.4f)",
			resThin.Stringers[0].MoSCripple, resThin.Skins[0].MoSBuckle)
	}

	// 3. Rib MoSCrush is independent of Spar MoSShear (Brazier crushing).
	if math.Abs(resThin.Ribs[0].MoSCrush-resThin.Spars[0].MoSShear) < 1e-6 {
		t.Fatalf("MoSCrush (%.4f) appears stubbed equal to spar MoSShear (%.4f)",
			resThin.Ribs[0].MoSCrush, resThin.Spars[0].MoSShear)
	}
}

func TestEmpennageFuselageAndTailboomSizing(t *testing.T) {
	emp, err := SizeEmpennage(EmpennageSizingInput{
		SurfaceName: "horizontal_tail", SemiSpanM: 1.6, RootChordM: 0.85,
		ThicknessRat: 0.10, LimitLoadN: 3200, TorsionArmM: 0.12,
		SkinGaugeM: 0.0012, SparWebM: 0.0018, SparCapArea: 0.00025,
		Material: MatAl7075T6,
	})
	if err != nil {
		t.Fatalf("SizeEmpennage failed: %v", err)
	}
	if emp.RootBendUltNm <= 0 || emp.EstMassKg <= 0 || emp.MinMoS <= 0 {
		t.Fatalf("unexpected empennage sizing result: %+v", emp)
	}

	fuse, err := SizeFuselage(FuselageSizingInput{
		RadiusM: 0.65, LengthM: 6.5, SkinGaugeM: 0.0016, LongeronAreaM2: 0.0022,
		LimitBendNm: 45000, LimitShearN: 12000, LimitTorsionNm: 9500,
		CabinDeltaPPa: 35000, Material: MatAl2024T3,
	})
	if err != nil {
		t.Fatalf("SizeFuselage failed: %v", err)
	}
	if fuse.ShellMassKg <= 0 || fuse.SigmaHoopPa <= 0 || fuse.MinMoS <= 0 {
		t.Fatalf("unexpected fuselage sizing result: %+v", fuse)
	}

	boom, err := SizeTailboom(TailboomSizingInput{
		OuterDiamM: 0.028, WallThickM: 0.0015, LengthM: 0.75,
		LimitBendNm: 18.0, LimitShearN: 25.0, LimitTorsionNm: 4.5,
		Material: MatCFRPIM7,
	})
	if err != nil {
		t.Fatalf("SizeTailboom failed: %v", err)
	}
	if boom.BoomMassKg <= 0 || boom.MinMoS <= 0 || boom.TipDeflectionM <= 0 || boom.TipTwistRad <= 0 {
		t.Fatalf("unexpected tailboom sizing result: %+v", boom)
	}
}
