package geombridge

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestBuildL0ConfigExcludesBuriedWingRootFromCD0(t *testing.T) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{Name: "BuriedRootCD0"},
		Ref:  model.ReferenceGeom{SRef: 14.0, BRef: 10.0, CRef: 1.4},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fus",
					Name: "Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
						{StationX: 2.0, Width: 2.0, Height: 2.0, Shape: "ellipse"},
						{StationX: 6.0, Width: 2.0, Height: 2.0, Shape: "ellipse"},
						{StationX: 8.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing",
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

	wings, fuses, err := BuildEvaluatedGeometry(m)
	if err != nil {
		t.Fatalf("BuildEvaluatedGeometry: %v", err)
	}
	cfg := BuildL0Config(m, wings, fuses)
	grossWingWet := wings[0].Metrics.WetArea

	foundWing := false
	for _, c := range cfg.Components {
		if c.Name == "wing" {
			foundWing = true
			if c.WetArea >= grossWingWet*0.95 {
				t.Fatalf("expected L0 wing wetted area (%.4f) to exclude buried fuselage root (< 95%% of gross %.4f)",
					c.WetArea, grossWingWet)
			}
			if c.WetArea <= 0 {
				t.Fatalf("expected positive exposed wing wetted area, got %.4f", c.WetArea)
			}
		}
	}
	if !foundWing {
		t.Fatalf("wing component missing from L0 config")
	}
}
