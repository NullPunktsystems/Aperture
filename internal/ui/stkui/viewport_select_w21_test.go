package stkui

import (
	"testing"

	"github.com/NullPunktsystems/santokki/stk"
)

func TestViewport3D_ShiftDragMarqueeAndShiftClick_NoOrbit(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	ctrl.SetMultiSelection(nil, nil, false, true)
	sh.App().StepFrame(1440, 900, 1.0)
	origCam := ctrl.Camera

	// 1. Shift+Primary drag through real santokki/stk pipeline (where stk sets Action=CADPan)
	// must activate marquee multi-select and NOT orbit or pan the camera.
	sh.App().InjectPointer(stk.PointerEvent{
		Kind:      stk.PointerPress,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         120,
		Y:         120,
	})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{
		Kind:      stk.PointerDrag,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         1040,
		Y:         780,
	})
	sh.App().StepFrame(1440, 900, 1.0)

	sh.vp.mu.Lock()
	marqueeOn := sh.vp.marqueeActive
	sh.vp.mu.Unlock()
	if !marqueeOn {
		t.Fatal("expected Shift+Primary drag to activate marquee selection")
	}
	if ctrl.Camera != origCam {
		t.Fatalf("expected Shift+Primary drag not to orbit or pan camera: orig=%+v got=%+v", origCam, ctrl.Camera)
	}

	sh.App().InjectPointer(stk.PointerEvent{
		Kind:      stk.PointerRelease,
		Modifiers: stk.ModShift,
		X:         1040,
		Y:         780,
	})
	sh.App().StepFrame(1440, 900, 1.0)
	if ctrl.SelectionCount() < 1 {
		t.Fatalf("expected Shift+Drag marquee over aircraft to select at least 1 component, got %d", ctrl.SelectionCount())
	}
	if ctrl.Camera != origCam {
		t.Fatalf("expected camera unchanged after Shift+Drag marquee release: orig=%+v got=%+v", origCam, ctrl.Camera)
	}

	// 2. Shift+Click toggles a picked part in/out of selection without orbiting or panning.
	// Clear selection first so the 3D transform gizmo does not occupy pick pixels.
	ctrl.SetMultiSelection(nil, nil, false, true)
	sh.App().StepFrame(1440, 900, 1.0)
	p1, id1, p2, id2, ok := findTwoDistinctPartPixels(sh, 1440, 900)
	if !ok {
		t.Fatalf("could not find 2 distinct pickable parts (id1=%d)", id1)
	}
	camBeforeClick := ctrl.Camera
	injectClick(sh, p1[0], p1[1], stk.ButtonPrimary, 0)
	if ctrl.SelectionCount() != 1 || !ctrl.IsComponentSelected(id1) {
		t.Fatalf("expected single select comp %d, got count=%d", id1, ctrl.SelectionCount())
	}
	injectClick(sh, p2[0], p2[1], stk.ButtonPrimary, stk.ModShift)
	if ctrl.SelectionCount() != 2 || !ctrl.IsComponentSelected(id1) || !ctrl.IsComponentSelected(id2) {
		t.Fatalf("expected Shift+Click to add comp %d to selection, got count=%d", id2, ctrl.SelectionCount())
	}
	// Shift+Click comp 2 again toggles it off (invoke PointerPrimaryClick directly to avoid
	// triggering the synthetic double-click timer on immediate back-to-back clicks at p2).
	sh.vp.onPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerPrimaryClick,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         p2[0],
		Y:         p2[1],
		PhysW:     1440,
		PhysH:     900,
	})
	if ctrl.SelectionCount() != 1 || !ctrl.IsComponentSelected(id1) || ctrl.IsComponentSelected(id2) {
		t.Fatalf("expected second Shift+Click to toggle comp %d off, got count=%d", id2, ctrl.SelectionCount())
	}
	if ctrl.Camera != camBeforeClick {
		t.Fatalf("expected Shift+Click not to move camera: before=%+v after=%+v", camBeforeClick, ctrl.Camera)
	}
}
