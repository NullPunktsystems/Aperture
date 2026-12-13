package main

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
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

func clickAt(router *input.Router, x, y float32) {
	router.Queue(
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(x, y)},
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)},
	)
}

func TestMenuBarSwitchingHoverAndDismiss(t *testing.T) {
	s := newTestShell(t)
	var router input.Router
	size := image.Pt(1280, 720)

	// Initial layout establishes hit targets and menuAnchorX coordinates.
	renderMenuFrame(s, &router, size)
	if len(s.menuAnchorX) < 4 {
		t.Fatalf("expected at least 4 menus, got %d", len(s.menuAnchorX))
	}
	if s.openMenuIdx != -1 {
		t.Fatalf("expected closed menu initially, got %d", s.openMenuIdx)
	}

	fileX := float32(s.menuAnchorX[0] + 10)
	editX := float32(s.menuAnchorX[1] + 10)
	viewX := float32(s.menuAnchorX[2] + 10)
	geomX := float32(s.menuAnchorX[3] + 10)
	barY := float32(menuBarHeightDp / 2)

	// 1. Click File -> opens menu 0 in 1 click.
	clickAt(&router, fileX, barY)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 0 {
		t.Fatalf("expected File menu (0) open after 1 click, got %d", s.openMenuIdx)
	}

	// 2. Hover Edit while File is open -> immediately switches to menu 1 without clicking.
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(editX, barY)})
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 1 {
		t.Fatalf("expected hover-switch to Edit menu (1), got %d", s.openMenuIdx)
	}

	// 3. Hover View on subsequent frame -> immediately switches to menu 2 without clicking.
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(viewX, barY)})
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 2 {
		t.Fatalf("expected hover-switch to View menu (2), got %d", s.openMenuIdx)
	}

	// 4. 1-click switch directly to Geometry while View is open (menu bar strip excluded from dismiss backdrop).
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(geomX, barY)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(geomX, barY)},
	)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 3 {
		t.Fatalf("expected 1-click switch to Geometry menu (3), got %d", s.openMenuIdx)
	}

	// 5. Clicking inside dropdown padding/top border below menu bar must NOT leak through to dismiss backdrop.
	clickAt(&router, float32(s.menuAnchorX[3]+2), float32(menuBarHeightDp+2))
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 3 {
		t.Fatalf("expected click on dropdown padding not to leak through to dismiss backdrop, got openMenuIdx=%d", s.openMenuIdx)
	}

	// 6. Clicking active Geometry menu again toggles it closed in 1 click.
	clickAt(&router, geomX, barY)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != -1 {
		t.Fatalf("expected same-item click to close menu in 1 click, got %d", s.openMenuIdx)
	}

	// 7. Re-open File, then click outside below the 26dp menu bar -> dismisses in 1 click.
	clickAt(&router, fileX, barY)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 0 {
		t.Fatalf("expected File menu (0) open, got %d", s.openMenuIdx)
	}
	clickAt(&router, 900, 400)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != -1 {
		t.Fatalf("expected outside click to dismiss menu in 1 click, got %d", s.openMenuIdx)
	}
}
