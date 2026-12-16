package app

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestWave3B3_DuplicateFuselageWingAndHardware(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	ctrl.AddFuselagePrimitive()
	ctrl.AddNeutralWingPrimitive()

	// Duplicate fuselage (compID 1).
	ctrl.SetSelection(1, "", true)
	if !ctrl.DuplicateSelectedComponent() {
		t.Fatalf("expected DuplicateSelectedComponent to duplicate fuselage")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages); got != 2 {
		t.Fatalf("fuselages after duplicate = %d, want 2", got)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo fuselage duplicate: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages); got != 1 {
		t.Fatalf("fuselages after undo = %d, want 1", got)
	}

	// Duplicate wing (compID 2).
	ctrl.SetSelection(2, "", true)
	if !ctrl.DuplicateSelectedComponent() {
		t.Fatalf("expected DuplicateSelectedComponent to duplicate wing")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Wings); got != 2 {
		t.Fatalf("wings after duplicate = %d, want 2", got)
	}

	// Duplicate hardware item.
	cat := hardware.Catalog()
	if len(cat) == 0 {
		t.Fatal("empty hardware catalog")
	}
	added, err := ctrl.AddHardwareFromCatalog(cat[0].ID)
	if err != nil {
		t.Fatalf("AddHardwareFromCatalog: %v", err)
	}
	ctrl.SetSelection(0, added.ID, true)
	if !ctrl.DuplicateSelectedComponent() {
		t.Fatalf("expected DuplicateSelectedComponent to duplicate hardware item")
	}
	_, hw := ctrl.ModelAndHardwareSnapshot()
	if hw == nil || len(hw.Items) < 2 {
		t.Fatalf("expected >= 2 hardware items after duplicate")
	}
	if hw.Items[0].ID == hw.Items[1].ID {
		t.Fatalf("duplicated hardware item must have unique ID, got %q", hw.Items[1].ID)
	}
}

func TestWave3B3_PartLockPreventsDeleteExtrudeRenameAndGizmo(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	ctrl.AddFuselagePrimitive()
	ctrl.SetSelection(1, "", true)

	if ctrl.IsFeatureLocked("fus:0") || ctrl.IsSelectionLocked() {
		t.Fatalf("expected fuselage to start unlocked")
	}
	if !ctrl.ToggleFeatureLocked("fus:0", "Fuselage 1") {
		t.Fatalf("expected ToggleFeatureLocked to return true")
	}
	if !ctrl.IsSelectionLocked() {
		t.Fatalf("expected IsSelectionLocked() == true")
	}
	// Gizmo must be suppressed when selection is locked.
	if sc := ctrl.Scene(); sc != nil && sc.Gizmo != nil {
		t.Fatalf("expected gizmo to be nil for locked selection")
	}
	// Delete, Extrude, Rename must be blocked while locked.
	if ctrl.DeleteSelectedIfUnlocked() {
		t.Fatalf("expected DeleteSelectedIfUnlocked to block deletion of locked part")
	}
	if ctrl.ExtrudeSelected() {
		t.Fatalf("expected ExtrudeSelected to block locked part")
	}
	if ctrl.RenameFeature("fus:0", "Locked Rename") {
		t.Fatalf("expected RenameFeature to block locked part")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages); got != 1 {
		t.Fatalf("locked fuselage should not be deleted, got %d", got)
	}

	// Unlock and verify rename + gizmo + delete succeed.
	if ctrl.ToggleFeatureLocked("fus:0", "Fuselage 1") {
		t.Fatalf("expected ToggleFeatureLocked to unlock")
	}
	if !ctrl.RenameFeature("fus:0", "Forward Fuselage") {
		t.Fatalf("expected RenameFeature to succeed after unlock")
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Name; got != "Forward Fuselage" {
		t.Fatalf("renamed fuselage = %q, want %q", got, "Forward Fuselage")
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo rename: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Name; got == "Forward Fuselage" {
		t.Fatalf("expected Undo to revert fuselage rename")
	}
	if !ctrl.DeleteSelectedIfUnlocked() {
		t.Fatalf("expected DeleteSelectedIfUnlocked to succeed after unlock")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages); got != 0 {
		t.Fatalf("fuselages after delete = %d, want 0", got)
	}
}

func TestWave3B3_DeleteDownToZeroAndBlankSceneHygiene(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	// #16: Blank scene must have zero ghost fc_primary_01 PCB.
	if snap := ctrl.SyncedBoardSnapshot(); snap.Mounted.Board.ID != "" {
		t.Fatalf("blank scene must have no ghost PCB, got %q", snap.Mounted.Board.ID)
	}

	// #15: + Part -> Wing defaults to Symmetric: true.
	ctrl.AddFuselagePrimitive()
	ctrl.AddNeutralWingPrimitive()
	m := ctrl.Store.Snapshot()
	if len(m.Geometry.Wings) != 1 || !m.Geometry.Wings[0].Symmetric {
		t.Fatalf("expected AddNeutralWingPrimitive to default Symmetric: true")
	}

	// #17: EditWingNodes cleared when selecting non-wing part.
	ctrl.SetSelection(2, "", true)
	ctrl.SetWingShapeMode(true)
	if !ctrl.Viewport.EditWingNodes {
		t.Fatalf("expected EditWingNodes == true on wing selection")
	}
	ctrl.SetSelection(1, "", true) // select fuselage
	if ctrl.Viewport.EditWingNodes {
		t.Fatalf("expected EditWingNodes to clear when selecting fuselage")
	}
	ctrl.SetSelection(2, "", true)
	ctrl.SetWingShapeMode(true)
	ctrl.SetSelection(0, "", true) // clear selection
	if ctrl.Viewport.EditWingNodes {
		t.Fatalf("expected EditWingNodes to clear on empty selection")
	}

	// #14: Delete down to 0 wings and 0 fuselages cleanly without panicking.
	ctrl.SetSelection(2, "", true)
	if !ctrl.DeleteSelectedIfUnlocked() {
		t.Fatalf("expected deleting last wing to succeed")
	}
	ctrl.SetSelection(1, "", true)
	if !ctrl.DeleteSelectedIfUnlocked() {
		t.Fatalf("expected deleting last fuselage to succeed")
	}
	final := ctrl.Store.Snapshot()
	if len(final.Geometry.Fuselages) != 0 || len(final.Geometry.Wings) != 0 {
		t.Fatalf("expected 0 fuselages & 0 wings, got %d / %d", len(final.Geometry.Fuselages), len(final.Geometry.Wings))
	}
	ctrl.RebuildScene()
}

func TestWave3B3_IsolateSelectedAndSpatialComments(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	ctrl.AddFuselagePrimitive()
	ctrl.SetSelection(1, "", true)

	// #48: Isolate Selected toggles focus cleanly.
	if !ctrl.IsolateSelected() {
		t.Fatalf("expected IsolateSelected to activate isolation")
	}
	if !ctrl.IsFeatureIsolated(1, "") {
		t.Fatalf("expected IsFeatureIsolated(1, \"\") == true")
	}
	if !ctrl.IsolateSelected() {
		t.Fatalf("expected second IsolateSelected to exit isolation")
	}
	if ctrl.IsFeatureIsolated(1, "") || ctrl.IsFocusActive() {
		t.Fatalf("expected isolation to be inactive after toggle off")
	}

	// #57: Spatial comments reject blank text and persist real input.
	if _, ok := ctrl.AddSpatialComment("Fuselage 1", math3d.Vec3{X: 1}, "   ", ""); ok {
		t.Fatalf("expected blank spatial comment to be rejected")
	}
	added, ok := ctrl.AddSpatialComment("Fuselage 1", math3d.Vec3{X: 1.5, Y: 0, Z: 0.2}, "Check bulkhead rib clearance", "")
	if !ok {
		t.Fatalf("expected AddSpatialComment to succeed")
	}
	list := ctrl.SpatialCommentsSnapshot()
	if len(list) == 0 || list[len(list)-1].ID != added.ID || list[len(list)-1].Title != "Check bulkhead rib clearance" {
		t.Fatalf("expected persisted spatial comment in snapshot, got %+v", list)
	}
}
