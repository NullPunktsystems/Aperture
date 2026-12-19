package panels

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestBatchInspectorNaNOffsetAndAtomicBatchUndo(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     true,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	t.Cleanup(func() {
		ctrl.CancelBackgroundRefresh()
		ctrl.CancelAllAsyncWorkers()
	})

	ctrl.SetMultiSelection([]uint32{1, 2}, nil, false, true)
	pg := NewIDEPropertyGridPanel(ctrl, nil)

	if err := pg.ApplyBatchOffsetXYZ(math3d.Vec3{X: math.NaN()}); err == nil {
		t.Fatalf("expected error for NaN batch offset")
	}
	if err := pg.ApplyBatchOffsetXYZ(math3d.Vec3{Y: math.Inf(1)}); err == nil {
		t.Fatalf("expected error for +Inf batch offset")
	}

	depthBefore := ctrl.UndoDepth()
	changed := pg.ApplyBatchVisibility(true)
	if changed < 2 {
		t.Fatalf("expected >= 2 hidden items, got %d", changed)
	}
	if ctrl.UndoDepth() != depthBefore+1 {
		t.Fatalf("ApplyBatchVisibility pushed %d undo steps, want 1", ctrl.UndoDepth()-depthBefore)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny: %v", err)
	}
	if ctrl.IsFeatureHidden("fus:0") || ctrl.IsFeatureHidden("wing:0") {
		t.Fatalf("expected both features visible after single UndoAny")
	}
}
