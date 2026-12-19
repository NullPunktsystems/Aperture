package main

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestIntentBarFocusGuardSuppressesViewportHotkeys(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	origSnap := s.ctrl.Store.Snapshot()
	if origSnap == nil || len(origSnap.Geometry.Fuselages) == 0 {
		t.Fatalf("expected default aircraft with at least one fuselage")
	}
	origFusCount := len(origSnap.Geometry.Fuselages)
	s.ctrl.SetSelection(1, "", false)

	// Open Intent Bar (Stage 2 toggle seam) and pump two frames so Router grants
	// keyboard focus to slot.barState.Editor and TrackEditorFocus observes it.
	if !s.ToggleIntentBar() {
		t.Fatalf("expected ToggleIntentBar to open Intent Bar")
	}

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 800)),
	}
	for i := 0; i < 2; i++ {
		ops.Reset()
		gtx.Ops = &ops
		s.layoutWorkbench(gtx)
		s.handleGlobalKeys(gtx)
		router.Frame(&ops)
	}

	if !s.isTextInputFocused() {
		t.Fatalf("expected TrackEditorFocus to report Intent Bar editor focused")
	}

	origTool := s.ctrl.ActiveTool
	origGizmo := s.ctrl.GizmoMode

	// Single-key viewport shortcuts while typing in Intent Bar must NOT leak.
	for _, k := range []key.Name{"G", "R", "F", "X", key.NameDeleteForward} {
		pumpShellKey(s, &router, k, 0)
	}

	if s.ctrl.ActiveTool != origTool {
		t.Fatalf("viewport tool mutated while Intent Bar focused: got %q, want %q", s.ctrl.ActiveTool, origTool)
	}
	if s.ctrl.GizmoMode != origGizmo {
		t.Fatalf("gizmo mode mutated while Intent Bar focused: got %v, want %v", s.ctrl.GizmoMode, origGizmo)
	}
	if len(s.ctrl.Store.Snapshot().Geometry.Fuselages) != origFusCount {
		t.Fatalf("Delete key leaked out of Intent Bar and deleted fuselage")
	}
}

func TestIntentBarClosedZeroDimensionsAndCtrlIToggle(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	if s.ctrl.IsIntentBarOpen() {
		t.Fatalf("expected Intent Bar closed by default")
	}

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 800)),
	}
	dims := s.layoutIntentBarOverlay(gtx)
	if dims.Size != (image.Point{}) {
		t.Fatalf("expected zero dimensions when Intent Bar closed, got %v", dims.Size)
	}

	// Ctrl+I toggles Intent Bar open.
	pumpShellKey(s, &router, "I", key.ModShortcut)
	if !s.ctrl.IsIntentBarOpen() {
		t.Fatalf("expected Ctrl+I to open Intent Bar")
	}
	// Ctrl+I again toggles Intent Bar closed.
	pumpShellKey(s, &router, "I", key.ModShortcut)
	if s.ctrl.IsIntentBarOpen() {
		t.Fatalf("expected second Ctrl+I to close Intent Bar")
	}
}
