package compgeom

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func cylinderAndWingModel(wingRootY float64) *model.AircraftModel {
	// Circular cylinder: radius R = 0.5 m (Width=1.0, Height=1.0), Length L = 6.0 m.
	// Analytic cylinder volume = pi * R^2 * L = pi * 0.25 * 6 = 4.712389 m^3.
	// Analytic cylinder wetted area (with flat end caps) = 2*pi*R*L + 2*pi*R^2 = 18.849556 + 1.570796 = 20.420352 m^2.
	return &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "analytic-cyl-wing", Name: "Analytic Cylinder+Wing"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:        "cyl_fuse",
					Name:      "Cylinder Fuselage",
					OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
						{StationX: 3.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
						{StationX: 6.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "rect_wing",
					Name:      "Rectangular Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.5, Y: wingRootY, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 3.0, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					},
				},
			},
		},
	}
}

func TestCompGeomAnalyticBuriedWingSubtraction(t *testing.T) {
	// Wing root starts at Y=0 (buried inside R=0.5 m cylinder).
	mBuried := cylinderAndWingModel(0.0)
	opts := DefaultOptions()
	opts.CircumferentialSegs = 48
	opts.SpanSubdivisions = 48

	res, err := AnalyzeModel(mBuried, opts)
	if err != nil {
		t.Fatalf("AnalyzeModel: %v", err)
	}
	if len(res.Components) != 2 {
		t.Fatalf("expected 2 components, got %d", len(res.Components))
	}

	fuse := res.Components[0]
	wing := res.Components[1]

	// Analytic cylinder baselines (R=0.5, L=6.0):
	const R = 0.5
	const L = 6.0
	wantCylVol := math.Pi * R * R * L
	wantCylWet := 2*math.Pi*R*L + 2*math.Pi*R*R
	if math.Abs(fuse.GrossVolumeM3-wantCylVol)/wantCylVol > 0.02 {
		t.Errorf("cylinder gross volume = %.4f m^3, want %.4f (tol 2%%)", fuse.GrossVolumeM3, wantCylVol)
	}
	if math.Abs(fuse.GrossWetAreaM2-wantCylWet)/wantCylWet > 0.02 {
		t.Errorf("cylinder gross wet area = %.4f m^2, want %.4f (tol 2%%)", fuse.GrossWetAreaM2, wantCylWet)
	}

	// NACA 0012 area ~ 0.0822 * c^2 = 0.0822 m^2; symmetric semi-span = 3.0 m -> total span = 6.0 m.
	// Buried span = 2 * R = 1.0 m -> buried fraction = R / 3.0 = 1/6 = 0.1667.
	wantBuriedFrac := R / 3.0
	if math.Abs(wing.BuriedSpanFrac-wantBuriedFrac) > 0.03 {
		t.Errorf("wing buried span frac = %.4f, want near %.4f", wing.BuriedSpanFrac, wantBuriedFrac)
	}

	// Buried wing wetted area ~ 2 sides * (2 * c * R) = 2.0 m^2 (slightly higher due to airfoil arc length ~ 1.02*c).
	wantBuriedWet := 2.0 * (2.0 * 1.02 * R)
	if math.Abs(wing.BuriedWetAreaM2-wantBuriedWet)/wantBuriedWet > 0.08 {
		t.Errorf("wing buried wet area = %.4f m^2, want near %.4f (tol 8%%)", wing.BuriedWetAreaM2, wantBuriedWet)
	}

	// Buried wing volume ~ 2 * 0.0822 * R = 0.0822 m^3.
	wantBuriedVol := wing.GrossVolumeM3 * wantBuriedFrac
	if math.Abs(wing.BuriedVolumeM3-wantBuriedVol)/wantBuriedVol > 0.08 {
		t.Errorf("wing buried volume = %.4f m^3, want near %.4f (tol 8%%)", wing.BuriedVolumeM3, wantBuriedVol)
	}

	// Fuselage skin footprint occluded by both wing roots (~ 2 * NACA0012 area ~ 0.164 m^2).
	if res.WingBodyFootprintAreaM2 <= 0.10 || res.WingBodyFootprintAreaM2 >= 0.25 {
		t.Errorf("wing-body footprint area = %.4f m^2, want in (0.10, 0.25)", res.WingBodyFootprintAreaM2)
	}
	if res.TotalNetWetAreaM2 >= res.TotalGrossWetAreaM2 {
		t.Errorf("net wet area (%.4f) must be strictly less than gross (%.4f)", res.TotalNetWetAreaM2, res.TotalGrossWetAreaM2)
	}
	if res.TotalNetVolumeM3 >= res.TotalGrossVolumeM3 {
		t.Errorf("net volume (%.4f) must be strictly less than gross (%.4f)", res.TotalNetVolumeM3, res.TotalGrossVolumeM3)
	}
}

func TestCompGeomUnburiedWingZeroSubtraction(t *testing.T) {
	// Wing root starts cleanly outside cylinder (Y = 0.75 m > R = 0.5 m).
	mClean := cylinderAndWingModel(0.75)
	res, err := AnalyzeModel(mClean, DefaultOptions())
	if err != nil {
		t.Fatalf("AnalyzeModel: %v", err)
	}
	wing := res.Components[1]
	if wing.BuriedWetAreaM2 != 0 || wing.BuriedVolumeM3 != 0 {
		t.Errorf("unburied wing should have 0 buried area/vol, got area=%.4f vol=%.4f", wing.BuriedWetAreaM2, wing.BuriedVolumeM3)
	}
	if res.WingBodyFootprintAreaM2 != 0 {
		t.Errorf("unburied wing should have 0 footprint area, got %.4f", res.WingBodyFootprintAreaM2)
	}
}

func TestCompGeomVerticalFinBuriedRoot(t *testing.T) {
	m := cylinderAndWingModel(0.0)
	// Add a vertical stabilizer whose root starts on the centerline (Z=0, inside R=0.5 m cylinder).
	m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{
		ID:        "vstab",
		Name:      "Vertical Fin",
		Role:      "vstab",
		Symmetric: false,
		OriginCAD: math3d.Vec3{X: 4.5, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 1.0, Dihedral: math.Pi * 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
			{SpanY: 2.0, Chord: 0.6, Dihedral: math.Pi * 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
		},
	})
	res, err := AnalyzeModel(m, DefaultOptions())
	if err != nil {
		t.Fatalf("AnalyzeModel: %v", err)
	}
	vstab := res.Components[2]
	if vstab.BuriedWetAreaM2 <= 0 || vstab.BuriedVolumeM3 <= 0 {
		t.Errorf("vertical fin buried root must be subtracted, got area=%.4f vol=%.4f", vstab.BuriedWetAreaM2, vstab.BuriedVolumeM3)
	}
	if vstab.NetWetAreaM2 >= vstab.GrossWetAreaM2 {
		t.Errorf("vertical fin net wet area (%.4f) must be < gross (%.4f)", vstab.NetWetAreaM2, vstab.GrossWetAreaM2)
	}
}

func TestKarmanFairingContinuityAndFiniteMesh(t *testing.T) {
	m := cylinderAndWingModel(0.0)
	spec := DefaultFairingSpec(m.Geometry.Wings[0], m.Geometry.Fuselages[0])
	res, err := BuildKarmanFairing(m, spec)
	if err != nil {
		t.Fatalf("BuildKarmanFairing: %v", err)
	}

	// Symmetric wing with Side==0 produces bilateral starboard + port meshes.
	if len(res.Meshes) != 2 {
		t.Fatalf("expected 2 bilateral fairing meshes, got %d", len(res.Meshes))
	}
	if res.WetAreaM2 <= 0 || res.VolumeM3 <= 0 {
		t.Fatalf("fairing wet area (%.4f) and volume (%.4f) must be > 0", res.WetAreaM2, res.VolumeM3)
	}

	// Verify smooth axial envelope continuity (bounded slope jump).
	if !isFinite(res.MaxSlopeDelta) || res.MaxSlopeDelta > 1.5 {
		t.Errorf("fairing axial slope delta = %.4f, expected smooth continuity <= 1.5", res.MaxSlopeDelta)
	}

	// Verify every vertex, normal, and area in both meshes is finite and non-empty.
	for mi, pm := range res.Meshes {
		if pm == nil || len(pm.Vertices) == 0 || len(pm.Faces) == 0 {
			t.Fatalf("mesh[%d] is empty", mi)
		}
		for vi, v := range pm.Vertices {
			if !isFinite(v.X) || !isFinite(v.Y) || !isFinite(v.Z) {
				t.Fatalf("mesh[%d] vertex[%d] non-finite: %+v", mi, vi, v)
			}
		}
		for fi, n := range pm.Normals {
			if !isFinite(n.X) || !isFinite(n.Y) || !isFinite(n.Z) {
				t.Fatalf("mesh[%d] normal[%d] non-finite: %+v", mi, fi, n)
			}
		}
		for fi, a := range pm.Areas {
			if !isFinite(a) || a < 0 {
				t.Fatalf("mesh[%d] area[%d] invalid: %g", mi, fi, a)
			}
		}
	}
}

func TestKarmanFairingInvalidInputs(t *testing.T) {
	m := cylinderAndWingModel(0.0)
	base := DefaultFairingSpec(m.Geometry.Wings[0], m.Geometry.Fuselages[0])

	badSpecs := []FairingSpec{
		func() FairingSpec { s := base; s.FilletRadiusM = -0.1; return s }(),
		func() FairingSpec { s := base; s.VerticalBlendM = math.NaN(); return s }(),
		func() FairingSpec { s := base; s.ForwardExtensionM = -1.0; return s }(),
		func() FairingSpec { s := base; s.WingID = "nonexistent"; return s }(),
		func() FairingSpec { s := base; s.FuselageID = "nonexistent"; return s }(),
	}
	for i, sp := range badSpecs {
		if _, err := BuildKarmanFairing(m, sp); err == nil {
			t.Errorf("badSpec[%d]: expected error, got nil", i)
		}
	}
}

func TestBuildAllKarmanFairings(t *testing.T) {
	m := cylinderAndWingModel(0.0)
	valid := DefaultFairingSpec(m.Geometry.Wings[0], m.Geometry.Fuselages[0])
	invalid := valid
	invalid.WingID = "missing_wing"

	results, meshes, err := BuildAllKarmanFairings(m, []FairingSpec{valid, invalid})
	if err == nil {
		t.Fatalf("expected error for invalid fairing spec")
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 valid fairing result, got %d", len(results))
	}
	if len(meshes) != 2 {
		t.Fatalf("expected 2 bilateral meshes from valid spec, got %d", len(meshes))
	}
	if gotRes, gotMeshes, gotErr := BuildAllKarmanFairings(m, nil); gotErr != nil || len(gotRes) != 0 || len(gotMeshes) != 0 {
		t.Fatalf("expected empty result for nil specs, got res=%d meshes=%d err=%v", len(gotRes), len(gotMeshes), gotErr)
	}
}
