package component

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func baseCylinderFuselage() model.FuselageSpec {
	return model.FuselageSpec{
		ID:        "fus_caps_test",
		Name:      "Caps Test",
		OriginCAD: math3d.Vec3{X: 1.0, Y: 0.0, Z: 0.2},
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.1, Width: 1.0, Height: 0.8, Shape: "ellipse"},
			{StationX: 4.0, CenterZ: 0.1, Width: 1.0, Height: 0.8, Shape: "ellipse"},
		},
	}
}

func TestEvaluateFuselageEndCapsBackwardsCompatibility(t *testing.T) {
	specEmpty := baseCylinderFuselage()
	efEmpty, err := EvaluateFuselage(specEmpty, 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage(empty): %v", err)
	}

	specFlat := baseCylinderFuselage()
	specFlat.FrontCapType = model.FuselageCapFlat
	specFlat.RearCapType = model.FuselageCapFlat
	efFlat, err := EvaluateFuselage(specFlat, 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage(flat): %v", err)
	}

	if len(efEmpty.Rings) != len(efFlat.Rings) {
		t.Fatalf("ring count mismatch: empty=%d flat=%d", len(efEmpty.Rings), len(efFlat.Rings))
	}
	if math.Abs(efEmpty.Volume-efFlat.Volume) > 1e-12 || math.Abs(efEmpty.WetArea-efFlat.WetArea) > 1e-12 {
		t.Fatalf("empty vs flat volume/wet mismatch: (%g,%g) vs (%g,%g)",
			efEmpty.Volume, efEmpty.WetArea, efFlat.Volume, efFlat.WetArea)
	}
}

func TestEvaluateFuselageEndCapsProfilesAndPoles(t *testing.T) {
	spec := baseCylinderFuselage()
	spec.FrontCapType = model.FuselageCapRound
	spec.FrontCapLenM = 0.75
	spec.RearCapType = model.FuselageCapPoint
	spec.RearCapLenM = 1.25

	ef, err := EvaluateFuselage(spec, 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage(round/point): %v", err)
	}

	first := ef.Rings[0]
	last := ef.Rings[len(ef.Rings)-1]
	if math.Abs(first.StationX-(-0.75)) > 1e-9 {
		t.Fatalf("front cap pole StationX = %g, want -0.75", first.StationX)
	}
	if math.Abs(last.StationX-5.25) > 1e-9 {
		t.Fatalf("rear cap pole StationX = %g, want 5.25", last.StationX)
	}
	if math.Abs(ef.Length-6.0) > 1e-9 {
		t.Fatalf("capped fuselage Length = %g, want 6.0", ef.Length)
	}
	// Front & rear pole rings should collapse to single point.
	for i, p := range first.Ring3D[1:] {
		if p.Dist(first.Ring3D[0]) > 1e-9 {
			t.Fatalf("front pole ring vertex %d not collapsed: dist=%g", i+1, p.Dist(first.Ring3D[0]))
		}
	}
	for i, p := range last.Ring3D[1:] {
		if p.Dist(last.Ring3D[0]) > 1e-9 {
			t.Fatalf("rear pole ring vertex %d not collapsed: dist=%g", i+1, p.Dist(last.Ring3D[0]))
		}
	}

	// Ogive cap test
	ogive := baseCylinderFuselage()
	ogive.FrontCapType = model.FuselageCapOgive
	ogive.FrontCapLenM = 1.5
	efOgive, err := EvaluateFuselage(ogive, 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage(ogive): %v", err)
	}
	if math.Abs(efOgive.Rings[0].StationX-(-1.5)) > 1e-9 {
		t.Fatalf("ogive front pole StationX = %g, want -1.5", efOgive.Rings[0].StationX)
	}
}

func TestEvaluateFuselageEndCapsContourOffsetRotationMirror(t *testing.T) {
	contour := [][2]float64{
		{0.0, 0.4},
		{0.5, 0.1},
		{0.3, -0.3},
		{-0.3, -0.3},
		{-0.5, 0.1},
	}
	spec := model.FuselageSpec{
		ID:           "boom_caps",
		Symmetric:    true,
		OriginCAD:    math3d.Vec3{X: 2.0, Y: 1.5, Z: 0.5},
		RotationDeg:  math3d.Vec3{X: 0, Y: 10, Z: 0},
		FrontCapType: model.FuselageCapRound,
		FrontCapLenM: 0.6,
		RearCapType:  model.FuselageCapOgive,
		RearCapLenM:  0.9,
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.2, OffsetY: 0.25, ContourYZ: contour},
			{StationX: 3.0, CenterZ: 0.2, OffsetY: 0.25, ContourYZ: contour},
		},
	}

	ef, err := EvaluateFuselage(spec, 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage(contour/rot/sym): %v", err)
	}
	if ef.Mirror == nil {
		t.Fatalf("expected symmetric mirror fuselage")
	}
	if ef.Mirror.Spec.FrontCapType != model.FuselageCapRound || ef.Mirror.Spec.RearCapType != model.FuselageCapOgive {
		t.Fatalf("MirroredFuselageSpec dropped cap types: %+v", ef.Mirror.Spec)
	}
	if math.Abs(ef.Volume-ef.Mirror.Volume) > 1e-6 {
		t.Fatalf("mirror volume mismatch: primary=%g mirror=%g", ef.Volume, ef.Mirror.Volume)
	}

	// Verify front pole rotated about fuselage pivot (not origin).
	pivot := math3d.Vec3{X: spec.OriginCAD.X + 1.5, Y: spec.OriginCAD.Y, Z: spec.OriginCAD.Z + 0.2}
	poleY, poleZ := model.FuselageSectionLocalCenterYZ(spec.Sections[0])
	unrotPole := math3d.Vec3{
		X: spec.OriginCAD.X - 0.6,
		Y: spec.OriginCAD.Y + poleY,
		Z: spec.OriginCAD.Z + spec.Sections[0].CenterZ + poleZ,
	}
	wantPole := model.RotatePointAboutEulerDeg(unrotPole, pivot, spec.RotationDeg)
	gotPole := ef.Rings[0].Ring3D[0]
	if gotPole.Dist(wantPole) > 1e-6 {
		t.Fatalf("rotated front pole = %+v, want %+v", gotPole, wantPole)
	}
}

func TestEvaluateFuselageEndCapsRejectsInvalidLengths(t *testing.T) {
	bad := baseCylinderFuselage()
	bad.FrontCapLenM = -0.2
	if _, err := EvaluateFuselage(bad, 16); err == nil {
		t.Fatal("expected error for negative FrontCapLenM")
	}
	bad2 := baseCylinderFuselage()
	bad2.RearCapLenM = math.NaN()
	if _, err := EvaluateFuselage(bad2, 16); err == nil {
		t.Fatal("expected error for NaN RearCapLenM")
	}
}

func TestEvaluateFuselageTinyEndStationPoleClosure(t *testing.T) {
	contour := [][2]float64{
		{0.0, 0.4},
		{0.5, 0.0},
		{0.0, -0.4},
		{-0.5, 0.0},
	}
	tinyContour := [][2]float64{
		{0.0, 0.0004},
		{0.0005, 0.0},
		{0.0, -0.0004},
		{-0.0005, 0.0},
	}

	cases := []struct {
		name string
		spec model.FuselageSpec
	}{
		{
			name: "parametric_1mm_ends",
			spec: model.FuselageSpec{
				ID:          "fus_1mm",
				OriginCAD:   math3d.Vec3{X: 0.5, Y: 0.0, Z: 0.1},
				RotationDeg: math3d.Vec3{X: 0, Y: 5, Z: 0},
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: -0.05, Width: 0.001, Height: 0.001, Shape: "ellipse"},
					{StationX: 1.0, CenterZ: 0.0, Width: 1.0, Height: 0.8, Shape: "ellipse"},
					{StationX: 3.0, CenterZ: 0.0, Width: 1.0, Height: 0.8, Shape: "ellipse"},
					{StationX: 4.0, CenterZ: 0.02, Width: 0.001, Height: 0.001, Shape: "ellipse"},
				},
			},
		},
		{
			name: "contour_1mm_ends",
			spec: model.FuselageSpec{
				ID:        "fus_contour_1mm",
				OriginCAD: math3d.Vec3{X: 1.0, Y: 0.2, Z: 0.0},
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.0, OffsetY: 0.1, Width: 0.001, Height: 0.001, ContourYZ: tinyContour},
					{StationX: 1.0, CenterZ: 0.0, OffsetY: 0.1, Width: 1.0, Height: 0.8, ContourYZ: contour},
					{StationX: 3.0, CenterZ: 0.0, OffsetY: 0.1, Width: 1.0, Height: 0.8, ContourYZ: contour},
					{StationX: 3.8, CenterZ: 0.0, OffsetY: 0.1, Width: 0.001, Height: 0.001, ContourYZ: tinyContour},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ef, err := EvaluateFuselage(tc.spec, 24)
			if err != nil {
				t.Fatalf("EvaluateFuselage: %v", err)
			}
			first := ef.Rings[0]
			last := ef.Rings[len(ef.Rings)-1]
			for i, p := range first.Ring3D[1:] {
				if p.Dist(first.Ring3D[0]) > 1e-9 {
					t.Fatalf("front 1mm end ring vertex %d not collapsed to pole: dist=%g", i+1, p.Dist(first.Ring3D[0]))
				}
			}
			for i, p := range last.Ring3D[1:] {
				if p.Dist(last.Ring3D[0]) > 1e-9 {
					t.Fatalf("rear 1mm end ring vertex %d not collapsed to pole: dist=%g", i+1, p.Dist(last.Ring3D[0]))
				}
			}
			if ef.Volume <= 0 || ef.WetArea <= 0 {
				t.Fatalf("expected positive volume/wetArea, got vol=%g wet=%g", ef.Volume, ef.WetArea)
			}
		})
	}
}
