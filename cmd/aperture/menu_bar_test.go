package main

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
)

func renderMenuFrame(s *ideShell, router *input.Router, size image.Point) {
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(size),
	}
	s.layoutWorkbench(gtx)
	router.Frame(gtx.Ops)
}

func measureMenuAnchors(s *ideShell, size image.Point) []int {
	menus := s.buildWorkbenchMenus()
	anchors := make([]int, len(menus))
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(size.X, menuBarHeightDp)},
	}
	// Account for 10dp left inset + 16dp AppIcon + 8dp gap before File.
	curX := 10 + 16 + 8
	for i, m := range menus {
		anchors[i] = curX
		d := components.MenuBarItem(gtx, s.th, nil, m.Label, false, nil)
		curX += d.Size.X
	}
	return anchors
}

func clickAt(router *input.Router, x, y float32) {
	router.Queue(
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(x, y)},
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)},
	)
}

func TestMenuBarSwitchingHoverAndDismiss(t *testing.T) {
	s := newTestShell(t)
	wb := s.ensureWorkbench()
	var router input.Router
	size := image.Pt(1280, 720)

	// Initial layout establishes hit targets through workbench.Shell.
	renderMenuFrame(s, &router, size)
	anchors := measureMenuAnchors(s, size)
	if len(anchors) < 4 {
		t.Fatalf("expected at least 4 menus, got %d", len(anchors))
	}
	if wb.OpenMenu() != -1 {
		t.Fatalf("expected closed menu initially, got %d", wb.OpenMenu())
	}

	fileX := float32(anchors[0] + 10)
	editX := float32(anchors[1] + 10)
	viewX := float32(anchors[2] + 10)
	geomX := float32(anchors[3] + 10)
	barY := float32(menuBarHeightDp / 2)

	// 1. Click File -> opens menu 0 in 1 click.
	clickAt(&router, fileX, barY)
	renderMenuFrame(s, &router, size)
	if wb.OpenMenu() != 0 {
		t.Fatalf("expected File menu (0) open after 1 click, got %d", wb.OpenMenu())
	}

	// 2. Hover Edit while File is open -> immediately switches to menu 1 without clicking.
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(editX, barY)})
	renderMenuFrame(s, &router, size)
	if wb.OpenMenu() != 1 {
		t.Fatalf("expected hover-switch to Edit menu (1), got %d", wb.OpenMenu())
	}

	// 3. Hover View on subsequent frame -> immediately switches to menu 2 without clicking.
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(viewX, barY)})
	renderMenuFrame(s, &router, size)
	if wb.OpenMenu() != 2 {
		t.Fatalf("expected hover-switch to View menu (2), got %d", wb.OpenMenu())
	}

	// 4. 1-click switch directly to Geometry while View is open (menu bar strip excluded from dismiss backdrop).
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(geomX, barY)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(geomX, barY)},
	)
	renderMenuFrame(s, &router, size)
	if wb.OpenMenu() != 3 {
		t.Fatalf("expected 1-click switch to Geometry menu (3), got %d", wb.OpenMenu())
	}

	// 5. Clicking inside dropdown top padding below the 4dp menu gap must NOT leak through to dismiss backdrop.
	clickAt(&router, float32(anchors[3]+20), float32(menuBarHeightDp+5))
	renderMenuFrame(s, &router, size)
	if wb.OpenMenu() != 3 {
		t.Fatalf("expected click on dropdown padding not to leak through to dismiss backdrop, got OpenMenu()=%d", wb.OpenMenu())
	}

	// 6. Clicking active Geometry menu again toggles it closed in 1 click.
	clickAt(&router, geomX, barY)
	renderMenuFrame(s, &router, size)
	if wb.OpenMenu() != -1 {
		t.Fatalf("expected same-item click to close menu in 1 click, got %d", wb.OpenMenu())
	}

	// 7. Re-open File, then click outside below the 26dp menu bar -> dismisses in 1 click.
	clickAt(&router, fileX, barY)
	renderMenuFrame(s, &router, size)
	if wb.OpenMenu() != 0 {
		t.Fatalf("expected File menu (0) open, got %d", wb.OpenMenu())
	}
	clickAt(&router, 900, 400)
	renderMenuFrame(s, &router, size)
	if wb.OpenMenu() != -1 {
		t.Fatalf("expected outside click to dismiss menu in 1 click, got %d", wb.OpenMenu())
	}
}
