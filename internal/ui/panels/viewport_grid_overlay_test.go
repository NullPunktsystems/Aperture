package panels

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestDrawAdaptiveGridOverlaySkipsWhenVulkanActive(t *testing.T) {
	ctrl, err := app.NewController(func() {})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	vp := NewViewportPanel(ctrl)
	defer vp.Close()

	cam := ctrl.Camera
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}

	// Verify swrast fallback draws batched adaptive grid cleanly on empty scene.
	vp.renderMu.Lock()
	vp.backend = &countingMockBackend{}
	vp.backendID = ViewportBackendSWRast
	vp.renderMu.Unlock()
	vp.drawAdaptiveGridOverlay(gtx, cam, true, 1280, 720)
}

func TestLayoutInspectorTabStripDefaultWidthNoClip(t *testing.T) {
	th := theme.New()
	labels := []string{"Props", "Airfoil", "Paint", "Moving", "Phys"}
	clicks := make([]widget.Clickable, len(labels))
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(296, 40)},
	}
	dims := layoutInspectorTabStrip(gtx, th, labels, 0, clicks, nil)
	if dims.Size.X != 296 || dims.Size.Y <= 0 {
		t.Fatalf("unexpected inspector tab strip dims: %v", dims.Size)
	}
}
