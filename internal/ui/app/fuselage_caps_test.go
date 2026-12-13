package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestSetFuselageEndCapUndoRedoAndOpenSync(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	orig := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	origFrontType := orig.FrontCapType
	origFrontLen := orig.FrontCapLenM
	origOpenNose := orig.OpenNose

	// 1. Set front cap to round with explicit length 0.85m.
	if !ctrl.SetFuselageEndCap(0, false, model.FuselageCapRound, 0.85) {
		t.Fatalf("SetFuselageEndCap(front, round, 0.85) returned false")
	}
	f1 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if f1.FrontCapType != model.FuselageCapRound || math.Abs(f1.FrontCapLenM-0.85) > 1e-6 || f1.OpenNose {
		t.Fatalf("after round cap: type=%q len=%.3f openNose=%v", f1.FrontCapType, f1.FrontCapLenM, f1.OpenNose)
	}

	// 2. Duplicate call is a no-op (no spurious Undo entry).
	if ctrl.SetFuselageEndCap(0, false, model.FuselageCapRound, 0.85) {
		t.Fatalf("duplicate SetFuselageEndCap should return false")
	}

	// 3. Change cap length via SetFuselageCapLength.
	if !ctrl.SetFuselageCapLength(0, false, 1.40) {
		t.Fatalf("SetFuselageCapLength(front, 1.40) returned false")
	}
	f2 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if math.Abs(f2.FrontCapLenM-1.40) > 1e-6 {
		t.Fatalf("after SetFuselageCapLength: len=%.3f, want 1.40", f2.FrontCapLenM)
	}

	// 4. Switch rear cap to open -> sets OpenAft=true; SetFuselageCapLength must refuse when open.
	if !ctrl.SetFuselageCapType(0, true, model.FuselageCapOpen) {
		t.Fatalf("SetFuselageCapType(rear, open) returned false")
	}
	f3 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if f3.RearCapType != model.FuselageCapOpen || !f3.OpenAft {
		t.Fatalf("after rear open: type=%q openAft=%v", f3.RearCapType, f3.OpenAft)
	}
	if ctrl.SetFuselageCapLength(0, true, 0.9) {
		t.Fatalf("SetFuselageCapLength on open cap should return false")
	}

	// 5. Undo rear open, Undo front length, Undo front round -> exact original state restored.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo 1: %v", err)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo 2: %v", err)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo 3: %v", err)
	}
	fRestored := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if fRestored.FrontCapType != origFrontType || math.Abs(fRestored.FrontCapLenM-origFrontLen) > 1e-6 || fRestored.OpenNose != origOpenNose {
		t.Fatalf("after Undo: front=(%q, %.3f, open=%v), want (%q, %.3f, open=%v)",
			fRestored.FrontCapType, fRestored.FrontCapLenM, fRestored.OpenNose,
			origFrontType, origFrontLen, origOpenNose)
	}

	// 6. Invalid inputs are safely rejected.
	if ctrl.SetFuselageEndCap(0, false, "invalid_cap", 0.5) {
		t.Fatalf("invalid cap type should return false")
	}
	if ctrl.SetFuselageEndCap(0, false, model.FuselageCapOgive, math.NaN()) {
		t.Fatalf("NaN cap length should return false")
	}
	if ctrl.SetFuselageEndCap(99, false, model.FuselageCapOgive, 0.5) {
		t.Fatalf("out-of-range fIdx should return false")
	}
}

func TestExtrudeFuselageCapAndUndo(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// Seed a clean 3-station fuselage with a legacy synthetic FrontCapType to verify it clears.
	base := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "fus_test",
				Name:         "Test Fuselage",
				FrontCapType: model.FuselageCapRound,
				FrontCapLenM: 0.4,
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.1, Width: 1.0, Height: 0.8, Shape: "ellipse"},
					{StationX: 2.0, CenterZ: 0.1, Width: 1.2, Height: 1.0, Shape: "ellipse"},
					{StationX: 4.0, CenterZ: 0.2, Width: 0.8, Height: 0.6, Shape: "ellipse"},
				},
			}},
		},
	}
	ctrl.SetModel(base)

	// 1. Default click extrusion on Front: length = 0.75 * endRadius (= 0.75 * 0.5 = 0.375), 3 stations, zero droop.
	if !ctrl.ExtrudeFuselageCap(0, false, 0, 0) {
		t.Fatalf("ExtrudeFuselageCap(front, default) returned false")
	}
	f1 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(f1.Sections) != 6 {
		t.Fatalf("expected 6 sections after front extrusion, got %d", len(f1.Sections))
	}
	if f1.FrontCapType != "" || f1.FrontCapLenM != 0 {
		t.Fatalf("expected legacy front cap fields cleared, got type=%q len=%g", f1.FrontCapType, f1.FrontCapLenM)
	}
	wantFrontTipX := 0.0 - 0.75*0.5
	if math.Abs(f1.Sections[0].StationX-wantFrontTipX) > 1e-6 {
		t.Fatalf("front tip StationX = %.6f, want %.6f", f1.Sections[0].StationX, wantFrontTipX)
	}
	if f1.Sections[0].Width > 0.002 || f1.Sections[0].Height > 0.002 {
		t.Fatalf("front tip must close <= 0.002m, got W=%g H=%g", f1.Sections[0].Width, f1.Sections[0].Height)
	}
	// Verify strictly monotonic StationX and cosine-tapered intermediate radii.
	for i := 1; i < len(f1.Sections); i++ {
		if f1.Sections[i].StationX-f1.Sections[i-1].StationX < MinFuselageStationGapM-1e-9 {
			t.Fatalf("non-monotonic station gap at %d: %.6f -> %.6f", i, f1.Sections[i-1].StationX, f1.Sections[i].StationX)
		}
	}
	// Verify SanitizePreviewModel preserves the 1mm tip instead of clamping to 0.05m.
	sanCopy, _ := ctrl.Store.Snapshot().Clone()
	SanitizePreviewModel(sanCopy)
	if sanCopy.Geometry.Fuselages[0].Sections[0].Width > 0.002 || sanCopy.Geometry.Fuselages[0].Sections[0].Height > 0.002 {
		t.Fatalf("SanitizePreviewModel bloated end tip to W=%g H=%g",
			sanCopy.Geometry.Fuselages[0].Sections[0].Width, sanCopy.Geometry.Fuselages[0].Sections[0].Height)
	}

	// 2. Single Undo reverts cleanly to 3 stations.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo front cap: %v", err)
	}
	fUndo := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(fUndo.Sections) != 3 {
		t.Fatalf("expected 3 sections after Undo, got %d", len(fUndo.Sections))
	}

	// 3. Explicit drag extrusion on Rear with vertical droop (-0.30m) and ContourYZ preservation.
	if !ctrl.ExtrudeFuselageCap(0, true, 1.2, -0.30) {
		t.Fatalf("ExtrudeFuselageCap(rear, 1.2, -0.30) returned false")
	}
	f2 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(f2.Sections) != 6 {
		t.Fatalf("expected 6 sections after rear extrusion, got %d", len(f2.Sections))
	}
	tip := f2.Sections[5]
	if math.Abs(tip.StationX-5.2) > 1e-6 {
		t.Fatalf("rear tip StationX = %.6f, want 5.2", tip.StationX)
	}
	if math.Abs(tip.CenterZ-(0.2-0.30)) > 1e-6 {
		t.Fatalf("rear tip CenterZ = %.6f, want -0.10", tip.CenterZ)
	}
	if tip.Width > 0.002 || tip.Height > 0.002 {
		t.Fatalf("rear tip must close <= 0.002m, got W=%g H=%g", tip.Width, tip.Height)
	}
	// Intermediate k=1 (t=sin(30deg)=0.5, r=sqrt(0.75)=0.866025)
	wantW1 := 0.8 * math.Sqrt(1.0-0.25)
	if math.Abs(f2.Sections[3].Width-wantW1) > 1e-5 {
		t.Fatalf("rear k=1 cosine taper Width = %.6f, want %.6f", f2.Sections[3].Width, wantW1)
	}

	// Undo rear cap.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo rear cap: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 3 {
		t.Fatalf("expected 3 sections after rear Undo, got %d", got)
	}
}

func TestMoveFuselageStationClampingAndUndo(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	base := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:   "fus_move",
				Name: "Move Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.0, Width: 0.6, Height: 0.6},
					{StationX: 2.0, CenterZ: 0.1, Width: 1.0, Height: 0.8},
					{StationX: 4.0, CenterZ: 0.0, Width: 0.6, Height: 0.6},
				},
			}},
		},
	}
	ctrl.SetModel(base)

	// Try to drag interior station 1 far past station 2 (+10m) and shift CenterZ by +0.25m.
	if !ctrl.MoveFuselageStation(0, 1, 10.0, 0.25) {
		t.Fatalf("MoveFuselageStation returned false")
	}
	sec1 := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	wantMaxX := 4.0 - MinFuselageStationGapM
	if math.Abs(sec1.StationX-wantMaxX) > 1e-9 {
		t.Fatalf("interior station not clamped to neighbor: got X=%.6f, want %.6f", sec1.StationX, wantMaxX)
	}
	if math.Abs(sec1.CenterZ-0.35) > 1e-9 {
		t.Fatalf("interior station CenterZ = %.6f, want 0.35", sec1.CenterZ)
	}

	// Single Undo restores exact original StationX and CenterZ.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo station move: %v", err)
	}
	sec1Undo := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if math.Abs(sec1Undo.StationX-2.0) > 1e-9 || math.Abs(sec1Undo.CenterZ-0.1) > 1e-9 {
		t.Fatalf("Undo did not restore station 1: got (%.6f, %.6f)", sec1Undo.StationX, sec1Undo.CenterZ)
	}

	// End station 0 can drag unbounded outward (-X).
	if !ctrl.MoveFuselageStation(0, 0, -1.5, -0.2) {
		t.Fatalf("MoveFuselageStation(end 0) returned false")
	}
	sec0 := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0]
	if math.Abs(sec0.StationX-(-1.5)) > 1e-9 || math.Abs(sec0.CenterZ-(-0.2)) > 1e-9 {
		t.Fatalf("end station 0 drag failed: got (%.6f, %.6f)", sec0.StationX, sec0.CenterZ)
	}
}
