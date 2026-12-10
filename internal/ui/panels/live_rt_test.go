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
	renderFrame := func(sz image.Point) {
		t.Helper()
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

	renderFrame(image.Pt(1280, 720))
	if vp.vk != nil {
		s1 := vp.vk.PathTraceSampleCount()
		if s1 < 1 {
			t.Fatalf("expected PathTraceSampleCount() >= 1 after first Live RT frame, got %d", s1)
		}
		renderFrame(image.Pt(1280, 720))
		s2 := vp.vk.PathTraceSampleCount()
		if s2 <= s1 {
			t.Fatalf("expected PathTraceSampleCount() to advance on second Live RT frame (%d -> %d)", s1, s2)
		}
	}
	renderFrame(image.Pt(600, 480))

	// Verify narrow Cycles overlay (< 560dp) wraps cleanly and pauses Live RT accumulation.
	ctrl.OpenCyclesOverlay()
	if !ctrl.IsCyclesOverlayOpen() {
		t.Fatalf("expected OpenCyclesOverlay to mark overlay open")
	}
	renderFrame(image.Pt(480, 360))
	if vp.vk != nil {
		pausedAt := vp.vk.PathTraceSampleCount()
		renderFrame(image.Pt(480, 360))
		if after := vp.vk.PathTraceSampleCount(); after != pausedAt {
			t.Fatalf("expected Live RT accumulation to pause while CyclesOverlayOpen is true (%d -> %d)", pausedAt, after)
		}
	}
	ctrl.CloseCyclesOverlay()
	if ctrl.IsCyclesOverlayOpen() {
		t.Fatalf("expected CloseCyclesOverlay to mark overlay closed")
	}
}
