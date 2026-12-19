package panels

import (
	"image"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func renderViewportCanvasFrame(vp *ViewportPanel, th *theme.Theme, router *input.Router, size image.Point, now time.Time) {
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Now:         now,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(size),
	}
	vp.layoutSingle3DCanvas(gtx, th, size.X, size.Y)
	router.Frame(gtx.Ops)
}

func rightClickAt(router *input.Router, x, y float32) {
	router.Queue(
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(x, y)},
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(x, y)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(x, y)},
	)
}

func TestViewportRightClickContextMenuAndReopen(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	th := theme.New()
	vp := newViewportPanel(ctrl)
	vp.vkTried = true // keep headless unit test deterministic on swrast
	var router input.Router
	size := image.Pt(900, 600)
	now := time.Now()

	// Establish viewport hit target.
	renderViewportCanvasFrame(vp, th, &router, size, now)
	if vp.ContextMenuOpen() {
		t.Fatalf("expected context menu closed initially")
	}

	// 1. Quick right-click (small jitter <= 5px deadzone) opens context menu at cursor.
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(200, 200)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(202, 201)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(202, 201)},
	)
	now = now.Add(40 * time.Millisecond)
	renderViewportCanvasFrame(vp, th, &router, size, now)
	open, pos, _, _ := vp.ContextMenuState()
	if !open {
		t.Fatalf("expected quick right-click within 5px deadzone to open context menu")
	}
	if pos != image.Pt(202, 201) {
		t.Fatalf("expected context menu at (202,201), got %v", pos)
	}

	// Render one frame with context menu open so ctxMenuRect is populated.
	now = now.Add(16 * time.Millisecond)
	renderViewportCanvasFrame(vp, th, &router, size, now)

	// 2. 1-click reopen: right-clicking elsewhere while context menu is already open
	// immediately moves/reopens the context menu at the new cursor position in 1 click.
	rightClickAt(&router, 450, 320)
	now = now.Add(40 * time.Millisecond)
	renderViewportCanvasFrame(vp, th, &router, size, now)
	open, pos, _, _ = vp.ContextMenuState()
	if !open {
		t.Fatalf("expected 1-click right-click reopen to keep context menu open")
	}
	if pos != image.Pt(450, 320) {
		t.Fatalf("expected context menu moved to (450,320) in 1 click, got %v", pos)
	}

	// 3. Left-click outside context menu dismisses it.
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(50, 50)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(50, 50)},
	)
	now = now.Add(30 * time.Millisecond)
	renderViewportCanvasFrame(vp, th, &router, size, now)
	if vp.ContextMenuOpen() {
		t.Fatalf("expected left-click outside context menu to dismiss it")
	}

	// 4. Right-drag (> 5px) pans camera and does NOT open context menu.
	camBefore := ctrl.Camera.Target
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(300, 300)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(318, 312)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(340, 325)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(340, 325)},
	)
	now = now.Add(60 * time.Millisecond)
	renderViewportCanvasFrame(vp, th, &router, size, now)
	if vp.ContextMenuOpen() {
		t.Fatalf("expected right-drag (>5px) not to open context menu")
	}
	if ctrl.Camera.Target == camBefore {
		t.Fatalf("expected right-drag (>5px) to pan camera target")
	}

	// 5. Right-click while + Part popover is open closes popover and opens context menu in 1 click.
	vp.SetAddMenuOpen(true)
	now = now.Add(16 * time.Millisecond)
	renderViewportCanvasFrame(vp, th, &router, size, now)
	rightClickAt(&router, 620, 260)
	now = now.Add(30 * time.Millisecond)
	renderViewportCanvasFrame(vp, th, &router, size, now)
	if vp.addMenuOpen {
		t.Fatalf("expected right-click to close + Part popover")
	}
	open, pos, _, _ = vp.ContextMenuState()
	if !open || pos != image.Pt(620, 260) {
		t.Fatalf("expected context menu open at (620,260) after right-clicking with + Part open, got open=%v pos=%v", open, pos)
	}

	// 6. Right-click while + Hardware popover is open closes popover and opens context menu in 1 click.
	vp.SetHardwareMenuOpen(true)
	now = now.Add(16 * time.Millisecond)
	renderViewportCanvasFrame(vp, th, &router, size, now)
	rightClickAt(&router, 60, 200)
	now = now.Add(30 * time.Millisecond)
	renderViewportCanvasFrame(vp, th, &router, size, now)
	if vp.hwMenuOpen {
		t.Fatalf("expected right-click to close + Hardware popover")
	}
	open, pos, _, _ = vp.ContextMenuState()
	if !open || pos != image.Pt(60, 200) {
		t.Fatalf("expected context menu open at (60,200) after right-clicking with + Hardware open, got open=%v pos=%v", open, pos)
	}
}
