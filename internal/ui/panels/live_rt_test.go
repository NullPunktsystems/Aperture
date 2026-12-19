package panels

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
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

	// Hardware Vulkan 4x MSAA PBR raster (ShadingMatte) must be the default in NewController;
	// Live GPU RT (ShadingPathTrace) is an explicit opt-in mode.
	if ctrl.Shading != swrast.ShadingMatte {
		t.Fatalf("expected default Controller.Shading = ShadingMatte, got %v", ctrl.Shading)
	}
	if LiveRTMaxSamples != 64 {
		t.Fatalf("expected LiveRTMaxSamples = 64, got %d", LiveRTMaxSamples)
	}
	// Explicitly opt into Live GPU RT to verify progressive accumulation and hybrid drag behavior.
	ctrl.Shading = swrast.ShadingPathTrace
	ctrl.RebuildScene()

	// Render wide (1280x720) and narrow half-screen tile (600x480) with Live RT active.
	var q input.Router
	renderFrame := func(sz image.Point) {
		t.Helper()
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      q.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(sz),
		}
		dims := vp.Layout(gtx, th)
		q.Frame(&ops)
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

		// Hybrid interactive speed: while dragging, render Fast PBR and reset RT accum.
		vp.dragging = true
		renderFrame(image.Pt(1280, 720))
		if got := vp.vk.PathTraceSampleCount(); got != 0 {
			t.Fatalf("expected PathTraceSampleCount() == 0 during interactive drag, got %d", got)
		}
		// Releasing drag immediately resumes progressive GPU RT accumulation in-place.
		vp.dragging = false
		renderFrame(image.Pt(1280, 720))
		if got := vp.vk.PathTraceSampleCount(); got < 1 {
			t.Fatalf("expected PathTraceSampleCount() >= 1 after drag release, got %d", got)
		}

		// Preview model drag also triggers hybrid Fast PBR and resets RT accum.
		previewCopy, err := ctrl.Store.Snapshot().Clone()
		if err != nil {
			t.Fatalf("Snapshot.Clone: %v", err)
		}
		ctrl.SetPreviewModel(previewCopy)
		if !ctrl.HasPreviewModel() {
			t.Fatalf("expected HasPreviewModel() == true during preview drag")
		}
		renderFrame(image.Pt(1280, 720))
		if got := vp.vk.PathTraceSampleCount(); got != 0 {
			t.Fatalf("expected PathTraceSampleCount() == 0 during preview model drag, got %d", got)
		}
		ctrl.ClearPreview()
		renderFrame(image.Pt(1280, 720))
		if got := vp.vk.PathTraceSampleCount(); got < 1 {
			t.Fatalf("expected PathTraceSampleCount() >= 1 after ClearPreview, got %d", got)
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

	// Verify Part Focus Isolation renders Focus pill and unfocuses cleanly without panics.
	ctrl.SetSelection(2, "", true)
	if !ctrl.FocusSelectedPart() {
		t.Fatalf("expected FocusSelectedPart to succeed for selected component 2")
	}
	renderFrame(image.Pt(1280, 720))
	if !ctrl.UnfocusPart() {
		t.Fatalf("expected UnfocusPart to succeed while focused")
	}
	renderFrame(image.Pt(1280, 720))
}
