package airframevcs

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestCommentStoreLifecycleAndFocus(t *testing.T) {
	store := NewCommentStore()

	c1, err := store.AddComment(SpatialComment{
		PartID:    "wing_main",
		AnchorCAD: math3d.Vec3{X: 6.2, Y: 1.8, Z: 0.1},
		Author:    "aerodynamics",
		Title:     "Root spar fatigue margin",
		Body:      "Verify root cap gauge at 9g ultimate",
		Severity:  SeverityBlocker,
	})
	if err != nil {
		t.Fatalf("AddComment failed: %v", err)
	}
	if c1.ID == "" || c1.Status != StatusOpen {
		t.Fatalf("unexpected comment state: %+v", c1)
	}

	_, err = store.AddReply(c1.ID, "structures", "Increasing cap gauge to 12 mm")
	if err != nil {
		t.Fatalf("AddReply failed: %v", err)
	}

	focus, err := store.JumpToComment(c1.ID)
	if err != nil {
		t.Fatalf("JumpToComment failed: %v", err)
	}
	if focus.PartID != "wing_main" || focus.AnchorCAD.X != 6.2 {
		t.Fatalf("unexpected focus target: %+v", focus)
	}

	if got := len(store.OpenBlockers()); got != 1 {
		t.Fatalf("expected 1 open blocker, got %d", got)
	}

	raw, err := json.Marshal(store)
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	var roundtrip CommentStore
	if err := json.Unmarshal(raw, &roundtrip); err != nil {
		t.Fatalf("UnmarshalJSON failed: %v", err)
	}
	if len(roundtrip.ByPart("wing_main")) != 1 {
		t.Fatalf("expected 1 comment for wing_main after roundtrip")
	}

	if err := store.Resolve(c1.ID, "lead"); err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if got := len(store.OpenBlockers()); got != 0 {
		t.Fatalf("expected 0 open blockers after resolve, got %d", got)
	}
	if err := store.Reopen(c1.ID); err != nil {
		t.Fatalf("Reopen failed: %v", err)
	}
	if got := len(store.OpenBlockers()); got != 1 {
		t.Fatalf("expected 1 open blocker after reopen, got %d", got)
	}
}

func TestScanAirframeBugsAndAutoFix(t *testing.T) {
	ac := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "xf-1", Name: "XF-1 Test"},
		Ref: model.ReferenceGeom{
			SRef:   38.0,
			BRef:   11.5,
			CRef:   3.5,
			MRCCAD: math3d.Vec3{X: 7.0, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:              "wing_main",
					Name:            "Main Wing",
					Role:            "main_wing",
					Symmetric:       true,
					OriginCAD:       math3d.Vec3{X: 5.5, Y: 0, Z: 0.0},
					SkinThicknessMM: 2.0, // deliberately thin to trigger root load bug
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.0},
						{SpanY: 5.75, Chord: 1.2},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{
					ID:        "engine_left",
					Name:      "Left Intake",
					OriginCAD: math3d.Vec3{X: 5.8, Y: -1.1, Z: 0.05}, // clashes with wing Z=0
					Length:    3.2,
					InletDia:  0.85,
					MaxDia:    0.95,
				},
			},
		},
		MassItems: []model.MassItem{
			{ID: "airframe", Category: "structure", MassKg: 11000, CGCAD: math3d.Vec3{X: 7.1, Y: 0, Z: 0}}, // aft CG -> negative SM
			{ID: "fuel_main", Category: "fuel", MassKg: 300, CGCAD: math3d.Vec3{X: 7.1, Y: 0, Z: 0}},     // <5% fuel
		},
		Structure: model.StructureSpec{
			NLimitPos:    9.0,
			SafetyFactor: 1.5,
			MaterialSpec: "Al7075-T6",
		},
	}

	layout := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:           "bay_avionics",
				Name:         "Mission Computer",
				Category:     hardware.CategoryAvionics,
				Mount:        hardware.MountInternal,
				PositionCAD:  math3d.Vec3{X: 3.0, Y: 0, Z: 0},
				LengthM:      0.6,
				WidthM:       0.4,
				HeightM:      0.3,
				DryMassKg:    45.0,
				HeatRejectKW: 18.0,
				CoolingCapKW: 6.0,
			},
		},
	}

	store := NewCommentStore()
	_, err := store.AddComment(SpatialComment{
		PartID:    "bay_avionics",
		AnchorCAD: math3d.Vec3{X: 3.0, Y: 0, Z: 0},
		Author:    "systems",
		Title:     "Confirm EMI bulkhead seal",
		Body:      "Blocker before PDR freeze",
		Severity:  SeverityBlocker,
	})
	if err != nil {
		t.Fatalf("AddComment: %v", err)
	}

	cfg := ScanConfig{
		Model:    ac,
		Layout:   layout,
		Comments: store,
	}
	rep := ScanAirframeBugs(cfg)
	if rep.Pass {
		t.Fatalf("expected failing scan report, got Pass=true")
	}
	if rep.BlockerCount < 2 {
		t.Fatalf("expected >=2 blockers (SM + comment + structure), got %d", rep.BlockerCount)
	}

	// Verify 1-click auto-fixes resolve each fixable bug.
	fixIDs := []string{
		"bug-static-margin-low",
		"bug-intake-clearance-engine_left",
		"bug-wing-root-load",
		"bug-bay-thermal-deficit",
		"bug-fuel-fraction-low",
	}
	for _, id := range fixIDs {
		res, err := ApplyAirframeAutoFix(&cfg, id)
		if err != nil {
			t.Fatalf("ApplyAirframeAutoFix(%q) failed: %v", id, err)
		}
		if !res.Applied {
			t.Fatalf("expected Applied=true for %q", id)
		}
	}

	// Non-fixable blocker comment should return ErrNotAutoFixable.
	_, err = ApplyAirframeAutoFix(&cfg, "bug-blocker-comment-cmt-0001")
	if !errors.Is(err, ErrNotAutoFixable) {
		t.Fatalf("expected ErrNotAutoFixable for blocker comment, got %v", err)
	}

	// Re-scan after fixes: static margin, intake, thermal, fuel should be resolved!
	after := ScanAirframeBugs(cfg)
	for _, b := range after.Bugs {
		if b.ID == "bug-static-margin-low" || b.ID == "bug-intake-clearance-engine_left" ||
			b.ID == "bug-bay-thermal-deficit" || b.ID == "bug-fuel-fraction-low" {
			t.Errorf("bug %q still present after 1-click auto-fix: %s", b.ID, b.Summary)
		}
	}
}
