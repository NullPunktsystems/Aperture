package compgeom

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func sampleWingBodyForTrim() *model.AircraftModel {
	return &model.AircraftModel{
		Meta: model.AircraftMetadata{Name: "TrimTest"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fus_main",
					Name: "Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
						{StationX: 2.0, Width: 1.6, Height: 1.6, Shape: "ellipse"},
						{StationX: 6.0, Width: 1.6, Height: 1.6, Shape: "ellipse"},
						{StationX: 8.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing_main",
					Name:      "Main Wing",
					Role:      "main_wing",
					OriginCAD: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.0},
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.8, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 5.0, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
			},
		},
	}
}

func TestTrimWingAgainstFuselagesWatertight(t *testing.T) {
	m := sampleWingBodyForTrim()
	ew, err := component.EvaluateWing(m.Geometry.Wings[0], 33)
	if err != nil {
		t.Fatalf("EvaluateWing: %v", err)
	}
	tr := TrimWingAgainstFuselages(m, ew)
	if !tr.Trimmed {
		t.Fatalf("expected wing starting at Y=0 inside 1.6m fuselage to be trimmed")
	}
	if tr.BuriedSpanFrac <= 0.05 || tr.BuriedSpanFrac >= 0.4 {
		t.Fatalf("expected buried span fraction around ~0.16 (0.8m/5.0m), got %.4f", tr.BuriedSpanFrac)
	}
	if tr.TrimmedWetAreaM2 >= tr.OriginalWetAreaM2 {
		t.Fatalf("expected trimmed wet area %.4f < original %.4f", tr.TrimmedWetAreaM2, tr.OriginalWetAreaM2)
	}
	// Root station Y must now lie near the fuselage wall (Y ~ 0.8m), not at Y=0.
	rootY := tr.TrimmedWing.Stations[0].LE.Y
	if rootY < 0.65 || rootY > 0.95 {
		t.Fatalf("expected trimmed root LE.Y near 0.8m fuselage boundary, got %.4f", rootY)
	}
	shells := mesh.BuildTrimmedWingMeshes(tr.TrimmedWing, 1, 1)
	if len(shells) != 2 {
		t.Fatalf("expected 2 watertight shells (starboard+port), got %d", len(shells))
	}
	for i, sh := range shells {
		if !sh.IsWatertight() {
			t.Fatalf("trimmed shell %d is not watertight", i)
		}
		if open := mesh.CountOpenBoundaryEdges(sh); open != 0 {
			t.Fatalf("trimmed shell %d has %d open boundary edges, want 0", i, open)
		}
	}
}

func TestHonestWettedAreaM2ExcludesBuriedRoot(t *testing.T) {
	m := sampleWingBodyForTrim()
	netArea, res, err := HonestWettedAreaM2(m, DefaultOptions())
	if err != nil {
		t.Fatalf("HonestWettedAreaM2: %v", err)
	}
	if res.TotalBuriedWetAreaM2 <= 0.1 {
		t.Fatalf("expected positive buried wet area, got %.4f", res.TotalBuriedWetAreaM2)
	}
	if netArea >= res.TotalGrossWetAreaM2 {
		t.Fatalf("expected net wet area %.4f < gross %.4f", netArea, res.TotalGrossWetAreaM2)
	}
}
