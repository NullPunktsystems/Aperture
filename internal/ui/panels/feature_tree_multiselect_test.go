package panels

import (
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/key"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestFeatureTreeMultiSelectAndBatchInspectorUndo(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.LiveHardware = &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{ID: "hw_batt_1", Name: "Main Battery", Category: "avionics", DryMassKg: 4.0, PositionCAD: math3d.Vec3{X: 1.0, Y: 0, Z: 0}},
		},
	}

	ft := NewFeatureTreePanel(ctrl)
	m := ctrl.Store.Snapshot()
	rows := ft.buildRows(m)
	var itemRows []featureRow
	for _, r := range rows {
		if r.kind == featureRowItem {
			itemRows = append(itemRows, r)
		}
	}
	if len(itemRows) < 3 {
		t.Fatalf("expected >= 3 feature rows, got %d", len(itemRows))
	}

	// Single click sets anchor.
	ft.SelectRowWithModifiers(rows, itemRows[0], 0)
	if ctrl.SelectionCount() != 1 {
		t.Fatalf("single click SelectionCount = %d, want 1", ctrl.SelectionCount())
	}

	// Shift+Click selects range [0..2].
	ft.SelectRowWithModifiers(rows, itemRows[2], key.ModShift)
	if ctrl.SelectionCount() != 3 {
		t.Fatalf("Shift+Click range SelectionCount = %d, want 3", ctrl.SelectionCount())
	}

	// Ctrl+Click toggles itemRows[1] off -> 2 selected.
	ft.SelectRowWithModifiers(rows, itemRows[1], key.ModCtrl)
	if ctrl.SelectionCount() != 2 {
		t.Fatalf("Ctrl+Click toggle SelectionCount = %d, want 2", ctrl.SelectionCount())
	}

	// Sync check: buildRows reflects multi-selection state.
	rowsAfter := ft.buildRows(ctrl.Store.Snapshot())
	selCount := 0
	for _, r := range rowsAfter {
		if r.kind == featureRowItem && r.selected {
			selCount++
		}
	}
	if selCount != 2 {
		t.Fatalf("buildRows selected count = %d, want 2", selCount)
	}

	// Batch Inspector edits (visibility, lock, suppress, material, XYZ offset + Undo).
	pg := NewIDEPropertyGridPanel(ctrl, nil)
	if n := pg.ApplyBatchVisibility(true); n != 2 {
		t.Fatalf("ApplyBatchVisibility(true) changed %d, want 2", n)
	}
	if n := pg.ApplyBatchVisibility(false); n != 2 {
		t.Fatalf("ApplyBatchVisibility(false) changed %d, want 2", n)
	}
	if n := pg.ApplyBatchSuppress(true); n != 2 {
		t.Fatalf("ApplyBatchSuppress(true) changed %d, want 2", n)
	}
	if n := pg.ApplyBatchSuppress(false); n != 2 {
		t.Fatalf("ApplyBatchSuppress(false) changed %d, want 2", n)
	}
	if n := pg.ApplyBatchLock(true); n != 2 {
		t.Fatalf("ApplyBatchLock(true) changed %d, want 2", n)
	}
	if n := pg.ApplyBatchLock(false); n != 2 {
		t.Fatalf("ApplyBatchLock(false) changed %d, want 2", n)
	}

	prevMat := ctrl.Store.Snapshot().Structure.MaterialSpec
	if err := pg.ApplyBatchMaterial("AMS-4911 (Ti-6Al-4V)"); err != nil {
		t.Fatalf("ApplyBatchMaterial: %v", err)
	}
	if got := ctrl.Store.Snapshot().Structure.MaterialSpec; got != "AMS-4911 (Ti-6Al-4V)" {
		t.Fatalf("MaterialSpec = %q, want AMS-4911 (Ti-6Al-4V)", got)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny material: %v", err)
	}
	if got := ctrl.Store.Snapshot().Structure.MaterialSpec; got != prevMat {
		t.Fatalf("after Undo MaterialSpec = %q, want %q", got, prevMat)
	}

	// Batch XYZ offset + Undo rollback.
	origX := ctrl.Store.Snapshot().Geometry.Fuselages[0].OriginCAD.X
	if err := pg.ApplyBatchOffsetXYZ(math3d.Vec3{X: 0.5, Y: 0.1, Z: -0.2}); err != nil {
		t.Fatalf("ApplyBatchOffsetXYZ: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].OriginCAD.X; got != origX+0.5 {
		t.Fatalf("after batch offset OriginCAD.X = %.3f, want %.3f", got, origX+0.5)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny offset: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].OriginCAD.X; got != origX {
		t.Fatalf("after Undo OriginCAD.X = %.3f, want %.3f", got, origX)
	}
}

func TestStartScreenWalkthroughTemplatesAndUndoSafeAsyncTutorial(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want WalkthroughID
	}{
		{"walkthrough:uav_2m", WalkthroughUAV2M},
		{"walkthrough:flying_wing", WalkthroughFlyingWing},
		{"walkthrough:sounding_rocket_4fin", WalkthroughSoundingRocket},
	} {
		got, ok := IsWalkthroughTemplateID(tc.id)
		if !ok || got != tc.want {
			t.Fatalf("IsWalkthroughTemplateID(%q) = (%q, %v), want (%q, true)", tc.id, got, ok, tc.want)
		}
	}

	// Verify TutorialsPanel preserves Undo history (0 Undo wipes) and runs async cleanly.
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.AddFuselagePrimitive()
	depthBefore := ctrl.UndoDepth()
	if depthBefore < 1 {
		t.Fatalf("expected UndoDepth >= 1 before tutorial step, got %d", depthBefore)
	}

	tp := NewTutorialsPanel(ctrl)
	tp.SelectScenario(WalkthroughUAV2M)
	if !tp.ApplyCurrentStepAsync() {
		t.Fatalf("expected ApplyCurrentStepAsync to launch")
	}
	deadline := time.Now().Add(5 * time.Second)
	for tp.IsApplyingAsync() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if tp.IsApplyingAsync() {
		t.Fatalf("timed out waiting for ApplyCurrentStepAsync")
	}
	if ctrl.UndoDepth() <= depthBefore {
		t.Fatalf("tutorial step wiped or skipped Undo stack: before=%d after=%d", depthBefore, ctrl.UndoDepth())
	}

	// Verify engineering tooltips return non-empty guidance for core domains.
	for _, key := range []string{"span", "chord", "sweep", "mach", "thrust", "n_limit", "spar"} {
		if tip := engineeringTooltipFor(key, key); tip == "" {
			t.Errorf("engineeringTooltipFor(%q) returned empty string", key)
		}
	}
}
