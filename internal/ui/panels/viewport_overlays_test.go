package panels

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestTopOverlayStrictExclusivityAndViewCubeSafeZone(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	m := ctrl.Store.Snapshot()
	if m == nil || len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Wings) == 0 {
		t.Fatal("default model missing fuselage or wing")
	}

	// Select Fuselage 1 AND activate Caliper measure tool simultaneously.
	ctrl.SelectedComp = 1
	ctrl.ActiveTool = "measure"
	ctrl.Viewport.RulerActive = true

	modes := ResolveActiveTopOverlayModes(ctrl, false)
	if len(modes) != 1 || modes[0] != TopOverlayCaliper {
		t.Fatalf("expected strict exclusivity [TopOverlayCaliper] when Caliper + selected fuselage active, got %v", modes)
	}

	// Select Wing 1 while Caliper is active -> Caliper must still win exclusively.
	ctrl.SelectedComp = uint32(len(m.Geometry.Fuselages) + 1)
	modes = ResolveActiveTopOverlayModes(ctrl, false)
	if len(modes) != 1 || modes[0] != TopOverlayCaliper {
		t.Fatalf("expected strict exclusivity [TopOverlayCaliper] when Caliper + selected wing active, got %v", modes)
	}

	// Deactivate Caliper while Fuselage 1 is selected -> FuselageShape cue appears alone.
	ctrl.ActiveTool = "select"
	ctrl.Viewport.RulerActive = false
	ctrl.SelectedComp = 1
	modes = ResolveActiveTopOverlayModes(ctrl, false)
	if len(modes) != 1 || modes[0] != TopOverlayFuselageShape {
		t.Fatalf("expected [TopOverlayFuselageShape] when fuselage selected without Caliper, got %v", modes)
	}

	// ShowLoopEditor active without Caliper -> TopOverlayLoopEditor replaces FuselageShape exclusively.
	ctrl.ShowLoopEditor = true
	modes = ResolveActiveTopOverlayModes(ctrl, false)
	if len(modes) != 1 || modes[0] != TopOverlayLoopEditor {
		t.Fatalf("expected [TopOverlayLoopEditor] when ShowLoopEditor=true without Caliper, got %v", modes)
	}
	if vcRect := ViewCubeSafeRect(1024, 700, 1.0); !vcRect.Empty() {
		loopSlots := ComputeTopOverlayRects(ctrl, 1024, 700, 1.0, false, []int{1024}, 0)
		if len(loopSlots) != 1 || loopSlots[0].Kind != TopOverlayLoopEditor || loopSlots[0].Rect.Max.X >= vcRect.Min.X {
			t.Fatalf("expected LoopEditor slot strictly left of ViewCube %v, got %+v", vcRect, loopSlots)
		}
	}

	// ShowLoopEditor + Caliper active simultaneously -> Caliper wins exclusively.
	ctrl.ActiveTool = "measure"
	ctrl.Viewport.RulerActive = true
	modes = ResolveActiveTopOverlayModes(ctrl, false)
	if len(modes) != 1 || modes[0] != TopOverlayCaliper {
		t.Fatalf("expected strict exclusivity [TopOverlayCaliper] when ShowLoopEditor + Caliper active, got %v", modes)
	}
	ctrl.ShowLoopEditor = false

	// Flight HUD active -> zero contextual top overlays.
	if got := ResolveActiveTopOverlayModes(ctrl, true); len(got) != 0 {
		t.Fatalf("expected no top overlays while flightHUDActive=true, got %v", got)
	}

	// Re-enable Caliper + Focus simultaneously and test across narrow & wide viewports.
	ctrl.ActiveTool = "measure"
	ctrl.Viewport.RulerActive = true
	ctrl.FocusSelectedPart()

	cases := []struct {
		name    string
		w, h    int
		pxPerDp float32
	}{
		{"narrow_1024", 1024, 700, 1.0},
		{"std_1280", 1280, 720, 1.0},
		{"wide_1920", 1920, 1080, 1.0},
		{"hidpi_1280", 2560, 1440, 2.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vcRect := ViewCubeSafeRect(tc.w, tc.h, tc.pxPerDp)
			if vcRect.Empty() {
				t.Fatalf("expected non-empty ViewCubeSafeRect at %dx%d", tc.w, tc.h)
			}
			// Pass oversized measured widths to verify strict clamping left of ViewCube.
			slots := ComputeTopOverlayRects(ctrl, tc.w, tc.h, tc.pxPerDp, false, []int{tc.w, tc.w}, 0)
			if len(slots) != 2 {
				t.Fatalf("expected 2 stacked slots (Focus + Caliper), got %d (%+v)", len(slots), slots)
			}
			if slots[0].Kind != TopOverlayFocus || slots[1].Kind != TopOverlayCaliper {
				t.Fatalf("unexpected slot order: %+v", slots)
			}
			for i, s := range slots {
				if s.Rect.Empty() {
					t.Fatalf("slot %d has empty rect", i)
				}
				if !s.Rect.Intersect(vcRect).Empty() {
					t.Fatalf("slot %d (%v) overlaps ViewCube safe rect (%v)", i, s.Rect, vcRect)
				}
				if s.Rect.Max.X >= vcRect.Min.X {
					t.Fatalf("slot %d right edge %d >= ViewCube left edge %d", i, s.Rect.Max.X, vcRect.Min.X)
				}
			}
			if !slots[0].Rect.Intersect(slots[1].Rect).Empty() {
				t.Fatalf("stacked slots overlap: %v vs %v", slots[0].Rect, slots[1].Rect)
			}
			if slots[0].Rect.Max.Y >= slots[1].Rect.Min.Y {
				t.Fatalf("expected positive vertical gap between stacked slots: %v vs %v", slots[0].Rect, slots[1].Rect)
			}
		})
	}
}

func TestTopOverlayStackAndInspectorRenderAt280dp(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SelectedComp = 1
	ctrl.ActiveTool = "measure"
	ctrl.Viewport.RulerActive = true
	th := theme.New()

	vp := NewViewportPanel(ctrl)
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1024, 700)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
	vp.layoutTopOverlayStack(gtx, th, makeCADOverlayPalette(th), 1024, 700, false)

	// Verify Right Inspector renders cleanly at minimum 280dp width with selection readout & sliders.
	propGrid := NewIDEPropertyGridPanel(ctrl, nil)
	ops.Reset()
	igtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(280, 720)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
	dims := propGrid.Layout(igtx, th)
	if dims.Size.X != 280 || dims.Size.Y != 720 {
		t.Fatalf("inspector dimensions = %v, want (280, 720)", dims.Size)
	}
}

func TestPipesHarnessOverlayNoPanic(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.Viewport.ShowPipesHarness = true
	th := theme.New()
	vp := NewViewportPanel(ctrl)

	cam := ctrl.Camera
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1280, 720)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
	vp.layoutViewportCanvasOverlays(gtx, th, cam, 1280, 720, 28, false)

	// Edge case: camera far behind the aircraft so route points clip behind the near plane.
	camBehind := cam
	camBehind.Target.X = -500
	camBehind.Distance = 5
	ops.Reset()
	vp.layoutViewportCanvasOverlays(gtx, th, camBehind, 1280, 720, 28, false)
}
