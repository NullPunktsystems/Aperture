package panels

import (
	"image"
	"testing"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

func TestViewportPanel_LiveRTAndNarrowCyclesOverlayLayout(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	vp := NewViewportPanel(ctrl)
	defer vp.Close()

	th := theme.New()

	ctrl.Shading = swrast.ShadingPathTrace
	ctrl.RebuildScene()

	// Render wide (1280x720) and narrow half-screen tile (600x480) with Live RT active.
	for _, sz := range []image.Point{{1280, 720}, {600, 480}} {
		var ops op.Ops
		var q input.Router
		gtx := layout.Context{
			Ops:         &ops,
			Source:      q.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(sz),
		}
		dims := vp.Layout(gtx, th)
		if dims.Size != sz {
			t.Fatalf("Layout(%v) dims = %v, want %v", sz, dims.Size, sz)
		}
	}

	// Verify narrow Cycles overlay (< 560dp) wraps cleanly without panic or bad dimensions.
	ctrl.OpenCyclesOverlay()
	if !ctrl.IsCyclesOverlayOpen() {
		t.Fatalf("expected OpenCyclesOverlay to mark overlay open")
	}
	{
		var ops op.Ops
		var q input.Router
		sz := image.Pt(480, 360)
		gtx := layout.Context{
			Ops:         &ops,
			Source:      q.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(sz),
		}
		dims := vp.Layout(gtx, th)
		if dims.Size != sz {
			t.Fatalf("narrow Cycles overlay Layout dims = %v, want %v", dims.Size, sz)
		}
	}
	ctrl.CloseCyclesOverlay()
	if ctrl.IsCyclesOverlayOpen() {
		t.Fatalf("expected CloseCyclesOverlay to mark overlay closed")
	}
}
