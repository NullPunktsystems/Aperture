package io

import (
	"encoding/xml"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestExportOpenVSP3_MultiComponentAndXMLEscaping(t *testing.T) {
	t.Parallel()
	ac := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:   "CIVIL_SURVEY_1",
			Name: `Survey & Mapping <UAV> "Alpha"`,
		},
		Ref: model.ReferenceGeom{
			SRef:   11.5,
			BRef:   8.4,
			CRef:   1.37,
			MRCCAD: math3d.Vec3{X: 1.4, Y: 0.0, Z: 0.1},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:        "fus_main",
					Name:      "Main Pod",
					Role:      "fuselage",
					OriginCAD: math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.1, Height: 0.1, Shape: "ellipse"},
						{StationX: 2.4, Width: 0.5, Height: 0.55, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing_main",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					Incidence: 0.035,
					OriginCAD: math3d.Vec3{X: 0.9, Y: 0.0, Z: 0.2},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 4.2, Chord: 0.85, SweepRad: 0.12, Dihedral: 0.05, TwistRad: -0.03, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2410"}},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{
					ID:        "nac_prop",
					Name:      "Motor Pod",
					OriginCAD: math3d.Vec3{X: 0.4, Y: 1.2, Z: 0.15},
					Length:    0.65,
					MaxDia:    0.22,
					Symmetric: true,
				},
			},
		},
	}

	raw, err := ExportOpenVSP3(ac)
	if err != nil {
		t.Fatalf("ExportOpenVSP3: %v", err)
	}
	if !strings.Contains(string(raw), "<Vsp_Geometry>") {
		t.Fatal("missing <Vsp_Geometry> root")
	}

	var parsed VSP3Document
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("xml.Unmarshal(.vsp3): %v", err)
	}
	if parsed.Version != 5 {
		t.Fatalf("expected Version=5, got %d", parsed.Version)
	}
	if parsed.Vehicle.Name != ac.Meta.Name {
		t.Fatalf("name mismatch after XML escaping: got %q want %q", parsed.Vehicle.Name, ac.Meta.Name)
	}
	if len(parsed.Vehicle.Geoms) != 3 {
		t.Fatalf("expected 3 geoms (fuselage + wing + nacelle), got %d", len(parsed.Vehicle.Geoms))
	}
	if parsed.Vehicle.Geoms[0].Type != "FUSELAGE" || len(parsed.Vehicle.Geoms[0].FuseXSecs) != 2 {
		t.Fatalf("unexpected fuselage geom: %+v", parsed.Vehicle.Geoms[0])
	}
	if parsed.Vehicle.Geoms[1].Type != "WING" || len(parsed.Vehicle.Geoms[1].WingXSecs) != 2 {
		t.Fatalf("unexpected wing geom: %+v", parsed.Vehicle.Geoms[1])
	}
	if parsed.Vehicle.Geoms[2].Type != "POD" || !parsed.Vehicle.Geoms[2].Symmetric {
		t.Fatalf("unexpected nacelle pod geom: %+v", parsed.Vehicle.Geoms[2])
	}
}

func TestExportOpenVSP3_RejectsNilAndNaN(t *testing.T) {
	t.Parallel()
	if _, err := ExportOpenVSP3(nil); err == nil {
		t.Fatal("expected error on nil model")
	}
	bad := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: math.NaN()},
	}
	if _, err := ExportOpenVSP3(bad); err == nil {
		t.Fatal("expected error on NaN SRef")
	}
}
