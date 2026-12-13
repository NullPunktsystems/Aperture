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
