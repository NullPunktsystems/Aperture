package scene

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestBlankModelPlusFuselageEmitsZeroCanopyGeometry(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "blank_plus_fus", Name: "Blank Plus Fuselage"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fuselage_1",
					Name: "Fuselage 1",
					Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
						{StationX: 2.0, Width: 1.0, Height: 0.9, Shape: "ellipse"},
						{StationX: 5.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
					},
				},
			},
		},
	}

	for _, f := range m.Geometry.Fuselages {
		if f.IsCanopy() {
			t.Fatalf("expected 0 canopy fuselages, found %q", f.ID)
		}
	}

	mb := BuildAircraftPreviewMesh(m)
	if mb.TriangleCount() == 0 {
		t.Fatal("expected non-empty mesh for added fuselage")
	}
	for i, pid := range mb.PanelID {
		if pid&PanelFlagCockpitInterior != 0 {
			t.Fatalf("triangle %d unexpectedly stamped with PanelFlagCockpitInterior", i)
		}
	}
	for cid, name := range BuildComponentNames(m) {
		if strings.Contains(strings.ToLower(name), "canopy") || strings.Contains(strings.ToLower(name), "cockpit") {
			t.Fatalf("unexpected canopy/cockpit component name compID=%d name=%q", cid, name)
		}
	}
}

func TestLegacyCanopiesJSONUnmarshalsCleanlyAndEmitsZeroCanopyGeometry(t *testing.T) {
	t.Parallel()

	raw := `{
		"schema": "aperture.aircraft.v1",
		"meta": {"id": "legacy_canopy_scene", "name": "Legacy Canopy Scene"},
		"geometry": {
			"canopies": [
				{"id": "legacy_json_canopy", "name": "Legacy Bubble", "origin_cad": {"X": 1.0, "Y": 0, "Z": 0.6}}
			],
			"fuselages": [
				{
					"id": "fus_main",
					"name": "Main Fuselage",
					"role": "fuselage",
					"sections": [
						{"station_x": 0.0, "width": 0.2, "height": 0.2, "shape": "ellipse"},
						{"station_x": 2.5, "width": 1.1, "height": 1.0, "shape": "ellipse"},
						{"station_x": 5.5, "width": 0.2, "height": 0.2, "shape": "ellipse"}
					]
				},
				{
					"id": "canopy_legacy",
					"name": "Bubble Canopy",
					"role": "canopy",
					"origin_cad": {"X": 1.2, "Y": 0.0, "Z": 0.5},
					"sections": [
						{"station_x": 0.0, "width": 0.2, "height": 0.15, "shape": "ellipse"},
						{"station_x": 1.0, "width": 0.8, "height": 0.5, "shape": "ellipse"},
						{"station_x": 2.0, "width": 0.2, "height": 0.15, "shape": "ellipse"}
					]
				}
			]
		}
	}`

	var m model.AircraftModel
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("unmarshal legacy canopy JSON: %v", err)
	}

	mb := BuildAircraftPreviewMesh(&m)
	if mb.TriangleCount() == 0 {
		t.Fatal("expected main fuselage triangles to still render")
	}
	for tri, cid := range mb.ComponentID {
		if cid == 2 {
			t.Fatalf("legacy role:canopy fuselage (compID=2) emitted triangle %d, want 0", tri)
		}
	}

	names := BuildComponentNames(&m)
	if _, exists := names[2]; exists {
		t.Fatalf("BuildComponentNames must omit legacy canopy compID=2, got %q", names[2])
	}
	if got := BuildFuselageStationLoop(m.Geometry.Fuselages[1], 1, 16); got != nil {
		t.Fatalf("BuildFuselageStationLoop must return nil for canopy, got %d points", len(got))
	}
	if got := BuildAllFuselageStationLoops(m.Geometry.Fuselages[1], 16); got != nil {
		t.Fatalf("BuildAllFuselageStationLoops must return nil for canopy, got %d loops", len(got))
	}

	rig := BuildArticulatedAircraftRig(&m)
	for tri, cid := range rig.Static.ComponentID {
		if cid == 2 {
			t.Fatalf("BuildArticulatedAircraftRig emitted canopy triangle %d, want 0", tri)
		}
	}

	// Canopy-only model must emit zero triangles.
	canopyOnly := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{m.Geometry.Fuselages[1]},
		},
	}
	mbOnly := BuildAircraftPreviewMesh(canopyOnly)
	if mbOnly.TriangleCount() != 0 {
		t.Fatalf("canopy-only model emitted %d triangles, want 0", mbOnly.TriangleCount())
	}
	if !math3d.BBox3(mbOnly.BBox).IsEmpty() {
		t.Fatalf("canopy-only model expected empty bbox, got %+v", mbOnly.BBox)
	}
}
