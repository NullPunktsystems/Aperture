package stkui

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"
)

func TestCSECanvas_Render_SymYDragLive3D_Undo_AndDeleteVertex(t *testing.T) {
	sh, ctrl, acts := newTestShellForCSE(t)
	const cw, ch = 296, 220

	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	acts["cse_open"](stk.Event{})
	if !ctrl.ShowLoopEditor {
		t.Fatal("expected ShowLoopEditor == true")
	}

	// Apply ellipse preset so we have a clean 16-vertex symmetric contour.
	acts["cse_preset_ellipse"](stk.Event{})

	frame := sh.renderCSECanvas(cw, ch)
	if frame.Image == nil {
		t.Fatal("expected non-nil RGBA image from renderCSECanvas")
	}
	if frame.Image.Bounds().Dx() != cw || frame.Image.Bounds().Dy() != ch {
		t.Fatalf("unexpected canvas dims: %v, want %dx%d", frame.Image.Bounds().Size(), cw, ch)
	}

	// Pick vertex 4 (right-hand +Y side of 16-pt ellipse) and its -Y mirror partner (vertex 12).
	fIdx, sIdx, _, pts, ok := sh.activeCSEContourSnapshot()
	if !ok || len(pts) < 16 {
		t.Fatalf("expected >=16 contour points, got %d", len(pts))
	}
	vIdx := 4
	mirrorIdx := 12
	if pts[vIdx][0] <= 0.01 || pts[mirrorIdx][0] >= -0.01 {
		t.Fatalf("expected symmetric +/-Y vertices at %d (%v) and %d (%v)", vIdx, pts[vIdx], mirrorIdx, pts[mirrorIdx])
	}
	origPt := pts[vIdx]
	origMirror := pts[mirrorIdx]

	st := sh.cseState()
	st.mu.Lock()
	cx, cy, scale := st.lastViewCX, st.lastViewCY, st.lastViewScale
	if !st.mirrorY {
		t.Fatal("expected SYM Y enabled by default")
	}
	st.mu.Unlock()

	px, py := cseWorldToCanvas(origPt[0], origPt[1], cx, cy, scale)
	dragX := px + 26.0
	dragY := py - 14.0

	// Press on vertex 4.
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPress,
		Buttons: stk.ButtonPrimary,
		X:       float32(px),
		Y:       float32(py),
		PhysW:   cw,
		PhysH:   ch,
	})

	// Drag -> must update 3D preview model live with SYM Y mirroring.
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDrag,
		Buttons: stk.ButtonPrimary,
		X:       float32(dragX),
		Y:       float32(dragY),
		PhysW:   cw,
		PhysH:   ch,
	})
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live 3D preview model while dragging 2D CSE vertex")
	}
	prevSec := ctrl.ActiveModelSnapshot().Geometry.Fuselages[fIdx].Sections[sIdx]
	if math.Abs(prevSec.ContourYZ[vIdx][0]-origPt[0]) < 1e-3 {
		t.Fatalf("expected preview vertex %d to move: orig=%v preview=%v", vIdx, origPt, prevSec.ContourYZ[vIdx])
	}
	if math.Abs(prevSec.ContourYZ[mirrorIdx][0]+prevSec.ContourYZ[vIdx][0]) > 1e-5 ||
		math.Abs(prevSec.ContourYZ[mirrorIdx][1]-prevSec.ContourYZ[vIdx][1]) > 1e-5 {
		t.Fatalf("expected SYM Y mirror during live drag: v=%v mirror=%v", prevSec.ContourYZ[vIdx], prevSec.ContourYZ[mirrorIdx])
	}

	// Release -> commits 1 Undo step.
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerRelease,
		Buttons: stk.ButtonPrimary,
		X:       float32(dragX),
		Y:       float32(dragY),
		PhysW:   cw,
		PhysH:   ch,
	})
	if ctrl.HasPreviewModel() {
		t.Fatal("expected preview model cleared after release")
	}
	committedSec := ctrl.Store.Snapshot().Geometry.Fuselages[fIdx].Sections[sIdx]
	if math.Abs(committedSec.ContourYZ[mirrorIdx][0]+committedSec.ContourYZ[vIdx][0]) > 1e-5 {
		t.Fatalf("expected committed SYM Y mirror: v=%v mirror=%v", committedSec.ContourYZ[vIdx], committedSec.ContourYZ[mirrorIdx])
	}

	// Single Undo reverts the entire drag cleanly.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny() to revert 2D CSE vertex drag in 1 step: %v", err)
	}
	revertedSec := ctrl.Store.Snapshot().Geometry.Fuselages[fIdx].Sections[sIdx]
	if math.Abs(revertedSec.ContourYZ[vIdx][0]-origPt[0]) > 1e-5 ||
		math.Abs(revertedSec.ContourYZ[mirrorIdx][0]-origMirror[0]) > 1e-5 {
		t.Fatalf("expected UndoAny() to restore original vertices: got %v / %v, want %v / %v",
			revertedSec.ContourYZ[vIdx], revertedSec.ContourYZ[mirrorIdx], origPt, origMirror)
	}

	// handleCSEDeleteVertex() deletes vertex without deleting the 3D fuselage.
	fusCountBefore := len(ctrl.Store.Snapshot().Geometry.Fuselages)
	vertCountBefore := len(ctrl.Store.Snapshot().Geometry.Fuselages[fIdx].Sections[sIdx].ContourYZ)
	if !sh.handleCSEDeleteVertex() {
		t.Fatal("expected handleCSEDeleteVertex() to return true while CSE is open")
	}
	fusCountAfter := len(ctrl.Store.Snapshot().Geometry.Fuselages)
	vertCountAfter := len(ctrl.Store.Snapshot().Geometry.Fuselages[fIdx].Sections[sIdx].ContourYZ)
	if fusCountAfter != fusCountBefore {
		t.Fatalf("handleCSEDeleteVertex deleted fuselage: %d -> %d", fusCountBefore, fusCountAfter)
	}
	if vertCountAfter != vertCountBefore-1 {
		t.Fatalf("expected 1 vertex deleted: %d -> %d", vertCountBefore, vertCountAfter)
	}

	// Scroll zoom + sharpness slider + SYM Z toggle + Escape step.
	sh.handleCSECanvasScroll(nil, stk.ScrollEvent{DY: -120, PhysW: cw, PhysH: ch})
	acts["cse_toggle_sym_z"](stk.Event{})
	acts["cse_slider_sharpness"](stk.Event{Value: 650})
	if !sh.handleCSEEscapeStep() || ctrl.ShowLoopEditor {
		t.Fatal("expected handleCSEEscapeStep() to close CSE")
	}
	if ctrl.SelectedFuselageIndex() != 0 {
		t.Fatalf("expected fuselage 0 to stay selected after CSE Escape, got %d", ctrl.SelectedFuselageIndex())
	}
	if sh.handleCSEDeleteVertex() {
		t.Fatal("expected handleCSEDeleteVertex() == false when CSE is closed")
	}
}
