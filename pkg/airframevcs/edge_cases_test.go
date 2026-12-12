package airframevcs

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func sampleTestAircraft() *model.AircraftModel {
	return &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "ac-edge-1", Name: "Edge Test", Classification: "uav"},
		Ref:    model.ReferenceGeom{SRef: 10.0, BRef: 8.0, CRef: 1.5, MRCCAD: math3d.Vec3{X: 2.0}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:       "fus_main",
					Name:     "Main Fuselage",
					Role:     "primary",
					Sections: []model.FuselageSection{{StationX: 0}, {StationX: 6.0}},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing_main",
					Name:      "Main Wing",
					Role:      "main_wing",
					OriginCAD: math3d.Vec3{X: 2.0},
					Sections:  []model.WingSection{{SpanY: 0, Chord: 2.0}, {SpanY: 4.0, Chord: 0.8}},
				},
			},
		},
		MassItems: []model.MassItem{
			{ID: "struct", Name: "Structure", Category: "structure", MassKg: 700, CGCAD: math3d.Vec3{X: 2.4}},
			{ID: "fuel", Name: "Fuel", Category: "fuel", MassKg: 250, CGCAD: math3d.Vec3{X: 2.4}},
		},
	}
}

func TestDiffNilAndEmptyAirframes(t *testing.T) {
	// All-nil inputs must never panic.
	if ents := EntitiesFromAirframe(nil, nil); len(ents) != 0 {
		t.Fatalf("expected 0 entities for nil/nil, got %d", len(ents))
	}
	repNil := DiffAirframes(nil, nil, nil, nil)
	if repNil == nil {
		t.Fatal("expected non-nil diff report for nil/nil inputs")
	}
	_ = BuildDiffMarkers(nil)
	_ = RenderDiffSVG(nil, "", 0, 0)

	// Empty aircraft model (no fuselage/wing sections).
	emptyAC := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{ID: "f_empty"}},
			Wings:     []model.WingSpec{{ID: "w_empty"}},
		},
	}
	entsEmpty := EntitiesFromAirframe(emptyAC, &hardware.HardwareLayout{})
	if len(entsEmpty) != 2 {
		t.Fatalf("expected 2 entities for empty fuselage+wing, got %d", len(entsEmpty))
	}

	// Nil -> aircraft and aircraft -> nil diffs.
	ac := sampleTestAircraft()
	if rep := DiffAirframes(nil, ac, nil, nil); rep == nil || rep.Added != 2 {
		t.Fatalf("expected 2 added entities for nil->ac diff, got %+v", rep)
	}
	if rep := DiffAirframes(ac, nil, nil, nil); rep == nil || rep.Removed != 2 {
		t.Fatalf("expected 2 removed entities for ac->nil diff, got %+v", rep)
	}

	// Identical aircraft diff produces zero changes.
	if rep := DiffAirframes(ac, ac, nil, nil); rep == nil || len(rep.Changes) != 0 {
		t.Fatalf("expected empty diff for identical aircraft, got %+v", rep)
	}

	// Modified wing position produces a moved diff entry.
	after := sampleTestAircraft()
	after.Geometry.Wings[0].OriginCAD.X += 0.5
	repMod := DiffAirframes(ac, after, nil, nil)
	if repMod == nil || repMod.Moved != 1 {
		t.Fatalf("expected 1 moved entity after wing shift, got %+v", repMod)
	}
}

func TestCommentStoreFilterAndJSONEdgeCases(t *testing.T) {
	store := NewCommentStore()

	if _, err := store.AddComment(SpatialComment{
		PartID:    "wing_main",
		AnchorCAD: math3d.Vec3{X: 2.0, Y: 1.0, Z: 0.0},
		Title:     "Root spar check",
		Body:      "Verify ultimate load margin.",
		Severity:  SeverityBlocker,
	}); err != nil {
		t.Fatalf("AddComment blocker: %v", err)
	}
	c2, err := store.AddComment(SpatialComment{
		PartID:    "fus_main",
		AnchorCAD: math3d.Vec3{X: 10.0, Y: 0.0, Z: 0.0},
		Title:     "Nose sensor note",
		Body:      "Check access panel clearance.",
		Severity:  SeverityWarn,
	})
	if err != nil {
		t.Fatalf("AddComment warn: %v", err)
	}

	// Empty or whitespace part ID must NOT return all comments.
	if got := store.ByPart(""); len(got) != 0 {
		t.Fatalf("ByPart(\"\") returned %d comments, want 0", len(got))
	}
	if got := store.ByPart("   "); len(got) != 0 {
		t.Fatalf("ByPart(\"   \") returned %d comments, want 0", len(got))
	}
	if got := store.ByPart("  wing_main  "); len(got) != 1 || got[0].PartID != "wing_main" {
		t.Fatalf("ByPart trimmed mismatch: %+v", got)
	}
	if got := store.ByPart("missing_part"); len(got) != 0 {
		t.Fatalf("ByPart missing returned %d comments, want 0", len(got))
	}

	// Near filter edge cases.
	for _, badRadius := range []float64{-1.0, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := store.Near(math3d.Vec3{X: 2.0, Y: 1.0, Z: 0.0}, badRadius); len(got) != 0 {
			t.Fatalf("Near with radius=%v returned %d comments, want 0", badRadius, len(got))
		}
	}
	if got := store.Near(math3d.Vec3{X: 2.0, Y: 1.0, Z: 0.0}, 0); len(got) != 1 {
		t.Fatalf("Near with radius=0 at exact anchor returned %d comments, want 1", len(got))
	}

	// Reply and JumpToComment error handling.
	if _, err := store.AddReply(c2.ID, "   ", "body"); !errors.Is(err, ErrInvalidComment) {
		t.Errorf("AddReply blank author: got %v, want ErrInvalidComment", err)
	}
	if _, err := store.JumpToComment("does-not-exist"); !errors.Is(err, ErrCommentNotFound) {
		t.Errorf("JumpToComment missing: got %v, want ErrCommentNotFound", err)
	}

	// OpenBlockers excludes resolved comments.
	if got := store.OpenBlockers(); len(got) != 1 {
		t.Fatalf("expected 1 open blocker, got %d", len(got))
	}
	if err := store.Resolve(store.OpenBlockers()[0].ID, "reviewer"); err != nil {
		t.Fatalf("Resolve blocker: %v", err)
	}
	if got := store.OpenBlockers(); len(got) != 0 {
		t.Fatalf("expected 0 open blockers after resolve, got %d", len(got))
	}

	// JSON round-trip integrity.
	raw, err := json.Marshal(store)
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	restored := NewCommentStore()
	if err := json.Unmarshal(raw, restored); err != nil {
		t.Fatalf("UnmarshalJSON round-trip: %v", err)
	}
	if len(restored.List()) != 2 {
		t.Fatalf("restored store expected 2 comments, got %d", len(restored.List()))
	}

	// Invalid / empty JSON and null handling.
	if err := restored.UnmarshalJSON(nil); err == nil {
		t.Error("expected error unmarshaling zero-byte JSON")
	}
	if err := restored.UnmarshalJSON([]byte("null")); err != nil {
		t.Errorf("unexpected error unmarshaling null JSON: %v", err)
	}
}

func TestBugFinderAndCopilotBridgeEdgeCases(t *testing.T) {
	// Zero-value ScanConfig must return pass with no panic.
	rep := ScanAirframeBugs(ScanConfig{})
	if !rep.Pass || len(rep.Bugs) != 0 {
		t.Fatalf("expected clean pass for nil model, got %+v", rep)
	}

	// Nil config / model in ApplyAirframeAutoFix.
	if _, err := ApplyAirframeAutoFix(nil, "any"); !errors.Is(err, ErrNilScanConfig) {
		t.Errorf("nil cfg: got %v, want ErrNilScanConfig", err)
	}
	if _, err := ApplyAirframeAutoFix(&ScanConfig{}, "any"); !errors.Is(err, ErrNilScanConfig) {
		t.Errorf("nil model: got %v, want ErrNilScanConfig", err)
	}

	// NaN/Inf inputs in ScanConfig and hardware mass must not poison results.
	nanVal := math.NaN()
	ac := sampleTestAircraft()
	layout := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:        "nan_item",
				Name:      "Corrupt Mass Item",
				Category:  hardware.CategoryAvionics,
				DryMassKg: math.NaN(),
			},
		},
	}
	cfg := ScanConfig{
		Model:           ac,
		Layout:          layout,
		MinClearanceM:   math.Inf(1),
		StaticMarginPct: &nanVal,
	}
	rep = ScanAirframeBugs(cfg)
	if math.IsNaN(rep.TotalMassKg) || math.IsNaN(rep.CGXCAD) || math.IsNaN(rep.StaticMarginPct) {
		t.Fatalf("NaN leaked into ScanReport: %+v", rep)
	}
	if _, err := ApplyAirframeAutoFix(&cfg, "nonexistent-bug"); !errors.Is(err, ErrBugNotFound) {
		t.Errorf("unknown bugID: got %v, want ErrBugNotFound", err)
	}

	// BuildCopilotInput on nil and empty model must not panic or produce NaN.
	_ = BuildCopilotInput(ScanConfig{}, ScanReport{})
	in := BuildCopilotInput(cfg, rep)
	if math.IsNaN(in.BugDoctor.ThrustToWeight) || math.IsNaN(in.StabilityTrim.WingAR) || math.IsNaN(in.FlutterOracle.TaperRatio) {
		t.Fatalf("NaN leaked into CopilotInput: %+v", in)
	}
}
