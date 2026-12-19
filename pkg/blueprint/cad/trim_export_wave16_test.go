package cad

import (
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestBuildTrimmedCADAssemblyClearsUntrimmedNURBSAndTrimsRadialFins(t *testing.T) {
	m := &model.AircraftModel{
		Meta:     model.AircraftMetadata{Name: "TrimRadialTest"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "body",
					Name: "Body",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.4, Height: 0.4, Shape: "ellipse"},
						{StationX: 2.0, Width: 0.6, Height: 0.6, Shape: "ellipse"},
						{StationX: 4.0, Width: 0.4, Height: 0.4, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:          "fin",
					Name:        "Radial Fin",
					Role:        "main_wing",
					RadialCount: 3,
					OriginCAD:   math3d.Vec3{X: 1.5, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 1.2, Chord: 0.3, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					},
				},
			},
		},
	}

	asm := BuildTrimmedCADAssembly(m, STEPPMIOptions{Mode: STEPModeNURBSPatches})
	finParts := 0
	for _, p := range asm.Parts {
		if p.ID == "fin" || strings.HasPrefix(p.ID, "fin_fin_") {
			finParts++
			if p.HasNURBS || len(p.NURBSSurfaces) > 0 {
				t.Fatalf("trimmed radial fin part %q still carries stale untrimmed NURBS", p.ID)
			}
			if len(p.Triangles) == 0 {
				t.Fatalf("trimmed radial fin part %q has no triangles", p.ID)
			}
		}
	}
	if finParts != 3 {
		t.Fatalf("expected 3 trimmed radial fin parts, got %d", finParts)
	}
}
