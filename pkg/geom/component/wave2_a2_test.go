package component

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestOpenLoopCanopyOuterSkinWetArea(t *testing.T) {
	// Semicircular cylinder canopy: R = 0.50 m, L = 2.00 m.
	// Outer aerodynamic skin area = pi * R * L = pi ≈ 3.14159 m^2.
	// Inner skin must NOT be double-counted in WetArea.
	const (
		radius = 0.50
		length = 2.00
	)
	spec := model.FuselageSpec{
		ID:              "open_canopy_wet",
		Role:            "canopy",
		OpenLoop:        true,
		OpenArcStartDeg: 0,
		OpenArcEndDeg:   180,
		ShellThicknessM: 0.035,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 2 * radius, Height: 2 * radius, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
			{StationX: length, Width: 2 * radius, Height: 2 * radius, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
		},
	}
	ef, err := EvaluateFuselage(spec, 64)
	if err != nil {
		t.Fatalf("EvaluateFuselage: %v", err)
	}
	wantOuter := math.Pi * radius * length
	relErr := math.Abs(ef.WetArea-wantOuter) / wantOuter
	if relErr > 0.03 {
		t.Fatalf("OpenLoop canopy WetArea = %.4f m^2, want outer-skin %.4f m^2 (relErr=%.2f%%)", ef.WetArea, wantOuter, relErr*100)
	}
}

func TestRadialFinRootOffsetOutsideBodyRadM(t *testing.T) {
	bodyDia := 0.20
	rBody := 0.5 * bodyDia
	fuses := []model.FuselageSpec{
		{
			ID: "tube", Role: "fuselage", OriginCAD: math3d.Vec3{X: 0.5, Y: 0, Z: 0},
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: bodyDia, Height: bodyDia, Shape: "ellipse"},
				{StationX: 1.5, Width: bodyDia, Height: bodyDia, Shape: "ellipse"},
			},
		},
	}
	gotR := LocalBodyRadiusAtX(fuses, 1.6)
	if math.Abs(gotR-rBody) > 1e-6 {
		t.Fatalf("LocalBodyRadiusAtX = %.6f, want %.6f", gotR, rBody)
	}

	buriedFin := model.WingSpec{
		ID: "fins", Role: "vstab", RadialCount: 4,
		OriginCAD: math3d.Vec3{X: 1.6, Y: 0, Z: 0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 0.25, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
			{SpanY: 0.15, Chord: 0.10, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
		},
	}
	fixed := OffsetRadialFinOutsideBody(buriedFin, gotR)
	if math.Abs(fixed.OriginCAD.Z-rBody) > 1e-6 {
		t.Fatalf("OffsetRadialFinOutsideBody Z = %.6f, want %.6f", fixed.OriginCAD.Z, rBody)
	}
	if math.Abs((fixed.Sections[1].SpanY-fixed.Sections[0].SpanY)-0.15) > 1e-9 {
		t.Fatalf("semi-span changed after radial offset: %v", fixed.Sections)
	}

	// Already outside body: must be a no-op.
	alreadyOut := fixed
	alreadyOut.OriginCAD.Z = rBody + 0.02
	same := OffsetRadialFinOutsideBody(alreadyOut, gotR)
	if same.OriginCAD != alreadyOut.OriginCAD {
		t.Fatalf("expected no-op when fin already outside BodyRadM: got %+v, want %+v", same.OriginCAD, alreadyOut.OriginCAD)
	}
}

func TestExpandFuselageAndWingRadialSpecs(t *testing.T) {
	boom := model.FuselageSpec{
		ID: "boom", Name: "Boom", Symmetric: true,
		OriginCAD:   math3d.Vec3{X: 1.0, Y: 0.6, Z: 0.1},
		RotationDeg: math3d.Vec3{X: 5, Y: 2, Z: 3},
		Sections: []model.FuselageSection{
			{StationX: 0, Width: 0.1, Height: 0.1},
			{StationX: 1, Width: 0.08, Height: 0.08},
		},
	}
	expandedF := ExpandFuselageSpecs(boom)
	if len(expandedF) != 2 {
		t.Fatalf("ExpandFuselageSpecs len = %d, want 2", len(expandedF))
	}
	if math.Abs(expandedF[1].OriginCAD.Y+0.6) > 1e-9 || expandedF[1].RotationDeg.Z != -3 {
		t.Fatalf("mirrored boom mismatch: origin=%+v rot=%+v", expandedF[1].OriginCAD, expandedF[1].RotationDeg)
	}

	fin := model.WingSpec{
		ID: "fin", Name: "Fin", Role: "vstab", RadialCount: 4,
		OriginCAD:   math3d.Vec3{X: 1.4, Y: 0, Z: 0.1},
		RotationDeg: math3d.Vec3{X: 0, Y: 1.5, Z: 0},
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 0.2, Dihedral: 0.5 * math.Pi},
			{SpanY: 0.12, Chord: 0.1, Dihedral: 0.5 * math.Pi},
		},
	}
	expandedW := ExpandWingRadialSpecs(fin)
	if len(expandedW) != 4 {
		t.Fatalf("ExpandWingRadialSpecs len = %d, want 4", len(expandedW))
	}
	// Fin 2 (+90 deg about X) moves (0, 0.1) -> (-0.1, 0).
	if math.Abs(expandedW[1].OriginCAD.Y+0.1) > 1e-6 || math.Abs(expandedW[1].OriginCAD.Z) > 1e-6 {
		t.Fatalf("fin 2 rotated origin = %+v, want Y=-0.1, Z=0", expandedW[1].OriginCAD)
	}
	if math.Abs(expandedW[2].RotationDeg.X-180.0) > 1e-6 || math.Abs(expandedW[2].RotationDeg.Y-1.5) > 1e-6 {
		t.Fatalf("fin 3 rotation = %+v, want X=180, Y=1.5", expandedW[2].RotationDeg)
	}
}

func TestNoseconeLawsLoftEvaluation(t *testing.T) {
	for _, law := range []string{"conical", "tangent_ogive", "secant_ogive", "von_karman"} {
		spec := model.FuselageSpec{
			ID: "nc_" + law, Role: "nosecone", NoseconeLaw: law,
			NoseconeLengthM: 0.60, NoseconeBaseDiaM: 0.16,
			Sections: BuildNoseconeSections(law, 0.60, 0.16, 17),
		}
		ef, err := EvaluateFuselage(spec, 32)
		if err != nil {
			t.Fatalf("%s EvaluateFuselage: %v", law, err)
		}
		if ef.Volume <= 0 || ef.WetArea <= 0 || math.IsNaN(ef.Volume) || math.IsNaN(ef.WetArea) {
			t.Fatalf("%s invalid metrics: vol=%g wet=%g", law, ef.Volume, ef.WetArea)
		}
	}
}

func TestEvaluatePropellerTractorAndPusher(t *testing.T) {
	tractor, err := EvaluatePropeller(PropellerSpec{
		ID: "prop_t", OriginCAD: math3d.Vec3{X: 0.2, Y: 0, Z: 0},
		DiameterM: 0.80, PitchM: 0.50, Blades: 3, SpinnerDiaM: 0.14, Config: PropConfigTractor,
	}, 10)
	if err != nil {
		t.Fatalf("EvaluatePropeller tractor: %v", err)
	}
	if len(tractor.Blades) != 3 || tractor.DiskAreaM2 <= 0 || tractor.Solidity <= 0 {
		t.Fatalf("unexpected tractor metrics: blades=%d disk=%g sol=%g", len(tractor.Blades), tractor.DiskAreaM2, tractor.Solidity)
	}
	// Tractor spinner nose extends forward (-X) of OriginCAD.X.
	if tractor.BBox.Min.X >= 0.2-0.10 {
		t.Fatalf("tractor spinner did not extend forward (-X): bbox=%+v", tractor.BBox)
	}
	// Blade pitch angle must decrease monotonically from hub to tip.
	if tractor.Blade0[0].PitchRad <= tractor.Blade0[len(tractor.Blade0)-1].PitchRad {
		t.Fatalf("expected blade pitch to decrease from hub (%.3f) to tip (%.3f)",
			tractor.Blade0[0].PitchRad, tractor.Blade0[len(tractor.Blade0)-1].PitchRad)
	}

	pusher, err := EvaluatePropeller(PropellerSpec{
		ID: "prop_p", OriginCAD: math3d.Vec3{X: 1.5, Y: 0, Z: 0},
		DiameterM: 0.60, PitchM: 0.40, Blades: 4, SpinnerDiaM: 0.10, Config: PropConfigPusher,
	}, 10)
	if err != nil {
		t.Fatalf("EvaluatePropeller pusher: %v", err)
	}
	if len(pusher.Blades) != 4 {
		t.Fatalf("pusher blades = %d, want 4", len(pusher.Blades))
	}
	if pusher.BBox.Max.X <= 1.5+0.08 {
		t.Fatalf("pusher spinner did not extend aft (+X): bbox=%+v", pusher.BBox)
	}

	// Nacelle param encoding round-trip.
	nac := model.NacelleSpec{
		ID: "propeller_1", Name: "Propeller Drive 1",
		OriginCAD: math3d.Vec3{X: 0.5, Y: 0, Z: 0}, Length: 0.30,
		InletDia: 0.12, MaxDia: 0.16, ExitDia: 0.10,
		InletType: PropConfigPusher, NozzleType: EncodePropellerNacelleParams(0.75, 0.48, 3),
	}
	ps, ok := PropellerSpecFromNacelle(nac)
	if !ok || math.Abs(ps.DiameterM-0.75) > 1e-4 || math.Abs(ps.PitchM-0.48) > 1e-4 || ps.Blades != 3 || ps.Config != PropConfigPusher {
		t.Fatalf("PropellerSpecFromNacelle round-trip mismatch: ok=%v spec=%+v", ok, ps)
	}
}
