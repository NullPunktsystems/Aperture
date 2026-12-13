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
	if len(s.menuAnchorX) < 3 {
		t.Fatalf("expected at least 3 menus, got %d", len(s.menuAnchorX))
	}
	if s.openMenuIdx != -1 {
		t.Fatalf("expected closed menu initially, got %d", s.openMenuIdx)
	}

	fileX := float32(s.menuAnchorX[0] + 10)
	editX := float32(s.menuAnchorX[1] + 10)
	viewX := float32(s.menuAnchorX[2] + 10)

	// 1. Click File -> opens menu 0.
	clickAt(&router, fileX, 12)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 0 {
		t.Fatalf("expected File menu (0) open after click, got %d", s.openMenuIdx)
	}

	// 2. Hover Edit while File is open -> immediately switches to menu 1 without clicking.
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(editX, 12)})
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 1 {
		t.Fatalf("expected hover-switch to Edit menu (1), got %d", s.openMenuIdx)
	}

	// 3. 1-click switch to View (menu bar strip excluded from dismiss backdrop).
	clickAt(&router, viewX, 12)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 2 {
		t.Fatalf("expected 1-click switch to View menu (2), got %d", s.openMenuIdx)
	}

	// 4. Clicking active View menu again toggles it closed.
	clickAt(&router, viewX, 12)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != -1 {
		t.Fatalf("expected same-item click to close menu, got %d", s.openMenuIdx)
	}

	// 5. Re-open File, then click outside below menu bar -> dismisses in 1 click.
	clickAt(&router, fileX, 12)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != 0 {
		t.Fatalf("expected File menu (0) open, got %d", s.openMenuIdx)
	}
	clickAt(&router, 900, 400)
	renderMenuFrame(s, &router, size)
	if s.openMenuIdx != -1 {
		t.Fatalf("expected outside click to dismiss menu, got %d", s.openMenuIdx)
	}
}
