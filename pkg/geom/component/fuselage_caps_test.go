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

func countEvaluatedRingMeshFreeEdges(ef *EvaluatedFuselage) int {
	type vKey struct{ x, y, z int64 }
	q := func(p math3d.Vec3) vKey {
		return vKey{
			x: int64(math.Round(p.X * 1e5)),
			y: int64(math.Round(p.Y * 1e5)),
			z: int64(math.Round(p.Z * 1e5)),
		}
	}
	type eKey struct{ a, b vKey }
	edges := make(map[eKey]int)
	addTri := func(a, b, c math3d.Vec3) {
		vs := [3]vKey{q(a), q(b), q(c)}
		if vs[0] == vs[1] || vs[1] == vs[2] || vs[2] == vs[0] {
			return
		}
		for k := 0; k < 3; k++ {
			edges[eKey{vs[k], vs[(k+1)%3]}]++
		}
	}
	for i := 0; i < len(ef.Rings)-1; i++ {
		r0 := ef.Rings[i].Ring3D
		r1 := ef.Rings[i+1].Ring3D
		nSeg := len(r0) - 1
		for j := 0; j < nSeg; j++ {
			p00, p01 := r0[j], r0[j+1]
			p10, p11 := r1[j], r1[j+1]
			addTri(p00, p10, p11)
			addTri(p00, p11, p01)
		}
	}
	free := 0
	for ek, cnt := range edges {
		if edges[eKey{ek.b, ek.a}] != cnt {
			free++
		}
	}
	return free
}

func checkConvexZeroNippleCapProfile(t *testing.T, label string, xs, rs []float64) {
	t.Helper()
	if len(xs) < 3 {
		t.Fatalf("%s: expected >= 3 profile rings, got %d", label, len(xs))
	}
	// xs, rs ordered from pole (index 0, r=0) outward to shoulder (last index, r=R).
	if rs[0] > 1e-6 {
		t.Fatalf("%s: pole radius = %g, want 0", label, rs[0])
	}
	// Final ring-to-pole slope angle must be >= 80 deg (no conical nipple).
	dxPole := math.Abs(xs[1] - xs[0])
	drPole := rs[1] - rs[0]
	angleDeg := math.Atan2(drPole, dxPole) * 180.0 / math.Pi
	if angleDeg < 80.0 {
		t.Fatalf("%s: final ring-to-pole angle = %.2f deg (dx=%g, dr=%g), want >= 80 deg", label, angleDeg, dxPole, drPole)
	}
	prevSlope := math.Inf(1)
	for i := 1; i < len(xs); i++ {
		dx := math.Abs(xs[i] - xs[i-1])
		dr := rs[i] - rs[i-1]
		if dx <= 1e-9 {
			t.Fatalf("%s: non-positive axial step at ring %d (dx=%g)", label, i, dx)
		}
		if dr < -1e-9 {
			t.Fatalf("%s: non-monotonic radius at ring %d: r[%d]=%g < r[%d]=%g", label, i, i, rs[i], i-1, rs[i-1])
		}
		slope := dr / dx
		if slope > prevSlope+1e-6 {
			t.Fatalf("%s: convexity/inflection violation at ring %d: slope %.4f > prev %.4f (nipple)", label, i, slope, prevSlope)
		}
		prevSlope = slope
	}
}

func TestEvaluateFuselageZeroNippleCapsAndSpherePod(t *testing.T) {
	roundSpec := baseCylinderFuselage()
	roundSpec.FrontCapType = model.FuselageCapRound
	roundSpec.FrontCapLenM = 0.75
	roundSpec.RearCapType = model.FuselageCapRound
	roundSpec.RearCapLenM = 0.75

	ogiveSpec := baseCylinderFuselage()
	ogiveSpec.FrontCapType = model.FuselageCapOgive
	ogiveSpec.FrontCapLenM = 1.2
	ogiveSpec.RearCapType = model.FuselageCapOgive
	ogiveSpec.RearCapLenM = 1.5

	sphereSecs := make([]model.FuselageSection, 11)
	for i := 0; i < 11; i++ {
		phi := -math.Pi*0.5 + math.Pi*float64(i)/10.0
		dia := 1.2 * math.Cos(phi)
		shape := "ellipse"
		if i == 0 || i == 10 {
			dia = 0.005
			shape = "point"
		}
		sphereSecs[i] = model.FuselageSection{
			StationX: 0.6 * math.Sin(phi),
			Width:    dia,
			Height:   dia,
			Shape:    shape,
		}
	}
	sphereSpec := model.FuselageSpec{
		ID:       "sphere_pod_zero_nipple",
		Name:     "Sphere / Pod",
		Sections: sphereSecs,
	}

	cases := []struct {
		name      string
		spec      model.FuselageSpec
		frontEndX float64
		rearStart float64
	}{
		{name: "round_caps", spec: roundSpec, frontEndX: 0.0, rearStart: 4.0},
		{name: "ogive_caps", spec: ogiveSpec, frontEndX: 0.0, rearStart: 4.0},
		{name: "sphere_pod", spec: sphereSpec, frontEndX: 0.0, rearStart: 0.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ef, err := EvaluateFuselage(tc.spec, 24)
			if err != nil {
				t.Fatalf("EvaluateFuselage: %v", err)
			}
			if ef.Surface == nil || len(ef.BRep.Faces) == 0 {
				t.Fatalf("expected valid NURBS surface and BRep faces")
			}
			if free := countEvaluatedRingMeshFreeEdges(ef); free != 0 {
				t.Fatalf("expected 0 free edges on closed BRep/ring loft, got %d", free)
			}

			ringMaxR := func(r FuselageRing3D) float64 {
				if len(r.Ring3D) <= 1 {
					return 0
				}
				var sum math3d.Vec3
				pts := r.Ring3D[:len(r.Ring3D)-1]
				for _, p := range pts {
					sum = sum.Add(p)
				}
				c := sum.Scale(1.0 / float64(len(pts)))
				maxR := 0.0
				for _, p := range pts {
					if d := p.Dist(c); d > maxR {
						maxR = d
					}
				}
				return maxR
			}

			var fxs, frs []float64
			for _, r := range ef.Rings {
				if r.StationX <= tc.frontEndX+1e-9 {
					fxs = append(fxs, r.StationX)
					frs = append(frs, ringMaxR(r))
				}
			}
			checkConvexZeroNippleCapProfile(t, tc.name+"/front", fxs, frs)

			var rxs, rrs []float64
			for i := len(ef.Rings) - 1; i >= 0; i-- {
				r := ef.Rings[i]
				if r.StationX >= tc.rearStart-1e-9 {
					rxs = append(rxs, r.StationX)
					rrs = append(rrs, ringMaxR(r))
				}
			}
			checkConvexZeroNippleCapProfile(t, tc.name+"/rear", rxs, rrs)
		})
	}
}

func TestEvaluateFuselageSharpConePointCapLinearTaper(t *testing.T) {
	spec := baseCylinderFuselage()
	spec.FrontCapType = model.FuselageCapPoint
	spec.FrontCapLenM = 1.2
	spec.RearCapType = model.FuselageCapPoint
	spec.RearCapLenM = 0.9

	ef, err := EvaluateFuselage(spec, 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage(point): %v", err)
	}
	if free := countEvaluatedRingMeshFreeEdges(ef); free != 0 {
		t.Fatalf("expected 0 free edges on point-capped fuselage, got %d", free)
	}
	const baseR = 0.5 // Width = 1.0, Height = 0.8
	for _, r := range ef.Rings {
		rad := 0.5 * math.Max(r.Width, r.Height)
		if r.StationX < 0.0-1e-9 {
			want := baseR * (1.0 - (0.0-r.StationX)/1.2)
			if math.Abs(rad-want) > 1e-9 {
				t.Fatalf("front point cap at X=%.4f: r=%.6f, want linear %.6f", r.StationX, rad, want)
			}
		} else if r.StationX > 4.0+1e-9 {
			want := baseR * (1.0 - (r.StationX-4.0)/0.9)
			if math.Abs(rad-want) > 1e-9 {
				t.Fatalf("rear point cap at X=%.4f: r=%.6f, want linear %.6f", r.StationX, rad, want)
			}
		}
	}

	// Multi-station linear cone must also preserve straight taper with zero bulge.
	coneSpec := model.FuselageSpec{
		ID: "linear_cone",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.0, Height: 0.0, Shape: "point"},
			{StationX: 0.5, Width: 0.5, Height: 0.5, Shape: "ellipse"},
			{StationX: 1.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
			{StationX: 2.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
		},
	}
	efCone, err := EvaluateFuselage(coneSpec, 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage(linear_cone): %v", err)
	}
	for _, r := range efCone.Rings {
		if r.StationX <= 0.5+1e-9 {
			want := 0.5 * r.StationX
			rad := 0.5 * r.Width
			if math.Abs(rad-want) > 1e-9 {
				t.Fatalf("linear cone bay at X=%.4f: r=%.6f, want %.6f (zero bulge)", r.StationX, rad, want)
			}
		}
	}
}
