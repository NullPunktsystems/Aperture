package model_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestWave15C_ApertureModelRoundTripBezierCSEUnderlayAndFairings(t *testing.T) {
	orig := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "w15c", Name: "Wave 15C RoundTrip"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fus_0",
					Name: "Fuselage",
					Sections: []model.FuselageSection{
						{
							StationX:      1.0,
							Width:         1.6,
							Height:        1.2,
							Shape:         "chine",
							SmoothContour: true,
							ContourYZ:     [][2]float64{{0, 0.6}, {-0.8, 0}, {0, -0.6}, {0.8, 0}},
							VertexMeta: []model.ContourVertexMeta{
								{HasOutTangent: true, TangentOut: [2]float64{-0.25, 0}},
								{HardCorner: true},
								{},
								{HardCorner: true},
							},
						},
					},
				},
			},
			Fairings: []model.KarmanFairingSpec{
				{
					ID:                "fairing_main",
					WingID:            "wing_0",
					FuselageID:        "fus_0",
					ForwardExtensionM: 0.4,
					AftExtensionM:     0.5,
					FilletRadiusM:     0.2,
					VerticalBlendM:    0.15,
					AxialStations:     24,
					ProfilePoints:     20,
					BlendPower:        2.0,
				},
			},
			CSEUnderlay: &model.CSEUnderlaySpec{
				Enabled:      true,
				ImagePath:    "refs/front.png",
				WorldWidthM:  3.2,
				WorldHeightM: 2.4,
				CenterYM:     0.0,
				CenterZM:     0.15,
				Opacity:      0.42,
				Scale:        1.0,
				FlipH:        true,
			},
		},
	}

	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal AircraftModel: %v", err)
	}
	var decoded model.AircraftModel
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal AircraftModel: %v", err)
	}

	sec := decoded.Geometry.Fuselages[0].Sections[0]
	if !sec.SmoothContour {
		t.Fatalf("expected SmoothContour=true after round-trip")
	}
	if len(sec.VertexMeta) != 4 || !sec.VertexMeta[1].HardCorner || !sec.VertexMeta[3].HardCorner {
		t.Fatalf("expected VertexMeta HardCorner flags preserved, got %+v", sec.VertexMeta)
	}
	if !sec.VertexMeta[0].HasOutTangent || math.Abs(sec.VertexMeta[0].TangentOut[0]+0.25) > 1e-9 {
		t.Fatalf("expected explicit TangentOut preserved, got %+v", sec.VertexMeta[0])
	}
	if len(decoded.Geometry.Fairings) != 1 || decoded.Geometry.Fairings[0].ID != "fairing_main" {
		t.Fatalf("expected persisted Karman fairing preserved, got %+v", decoded.Geometry.Fairings)
	}
	if decoded.Geometry.CSEUnderlay == nil || !decoded.Geometry.CSEUnderlay.Enabled || !decoded.Geometry.CSEUnderlay.FlipH ||
		math.Abs(decoded.Geometry.CSEUnderlay.Opacity-0.42) > 1e-9 {
		t.Fatalf("expected CSEUnderlay preserved, got %+v", decoded.Geometry.CSEUnderlay)
	}

	// Verify Undo/Redo safety of UpsertKarmanFairingCommand & DeleteKarmanFairingCommand.
	store, err := model.NewStore(&decoded)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	f2 := model.KarmanFairingSpec{ID: "fairing_tail", WingID: "htail", FuselageID: "fus_0", FilletRadiusM: 0.12}
	if _, _, err := store.Commit(model.UpsertKarmanFairingCommand(f2)); err != nil {
		t.Fatalf("Commit UpsertKarmanFairingCommand: %v", err)
	}
	if len(store.Snapshot().Geometry.Fairings) != 2 {
		t.Fatalf("expected 2 fairings after upsert, got %d", len(store.Snapshot().Geometry.Fairings))
	}
	if _, err := store.Undo(); err != nil {
		t.Fatalf("Undo upsert: %v", err)
	}
	if len(store.Snapshot().Geometry.Fairings) != 1 {
		t.Fatalf("expected 1 fairing after undo, got %d", len(store.Snapshot().Geometry.Fairings))
	}
	if _, _, err := store.Commit(model.DeleteKarmanFairingCommand("fairing_main")); err != nil {
		t.Fatalf("Commit DeleteKarmanFairingCommand: %v", err)
	}
	if len(store.Snapshot().Geometry.Fairings) != 0 {
		t.Fatalf("expected 0 fairings after delete, got %d", len(store.Snapshot().Geometry.Fairings))
	}
	if _, err := store.Undo(); err != nil {
		t.Fatalf("Undo delete: %v", err)
	}
	if len(store.Snapshot().Geometry.Fairings) != 1 || store.Snapshot().Geometry.Fairings[0].ID != "fairing_main" {
		t.Fatalf("expected fairing_main restored on undo, got %+v", store.Snapshot().Geometry.Fairings)
	}
}
