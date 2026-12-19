package panels

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestUndoHistoryPopoverLayoutAndToggle(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer func() {
		ctrl.StopAutosave(true)
		ctrl.CancelAllAsyncWorkers()
		ctrl.WaitAsyncWorkers()
		ctrl.CancelBackgroundRefresh()
	}()

	ctrl.ApplyLiveryWithUndo("Paint matte grey", func(l *livery.LiverySpec) {
		l.Name = "Matte Grey"
	})
	ctrl.ApplyLiveryWithUndo("Paint gloss white", func(l *livery.LiverySpec) {
		l.Name = "Gloss White"
	})
	_ = ctrl.UndoAny()

	pop := NewUndoHistoryPopover(ctrl)
	if pop.IsOpen() {
		t.Fatal("expected popover closed initially")
	}
	pop.Toggle()
	if !pop.IsOpen() {
		t.Fatal("expected popover open after Toggle")
	}

	th := theme.New()
	var ops op.Ops
	gtx := layout.Context{
		Ops:    &ops,
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{
			Max: image.Pt(800, 600),
		},
	}
	dims := pop.Layout(gtx, th)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected positive popover dimensions, got %+v", dims.Size)
	}

	pop.Close()
	if pop.IsOpen() {
		t.Fatal("expected popover closed after Close")
	}
}
