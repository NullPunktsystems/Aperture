package stkui

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"
)

func TestCSECanvas_IdleAndOrbitZeroRebuilds(t *testing.T) {
	sh, ctrl, acts := newTestShellForCSE(t)
	const cw, ch = 552, 400

	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	acts["cse_open"](stk.Event{})
	acts["cse_preset_ellipse"](stk.Event{})

	st := sh.cseState()
	f0 := sh.renderCSECanvas(cw, ch)
	if f0.Image == nil {
		t.Fatal("expected non-nil CSE canvas image")
	}

	st.mu.Lock()
	rasters0 := st.canvasRasterCount
	st.mu.Unlock()
	if rasters0 != 1 {
		t.Fatalf("expected exactly 1 initial CSE rasterization, got %d", rasters0)
	}
	sceneVer0 := ctrl.SceneVersion()
	geomVer0 := ctrl.GeomVersion()

	// Calling cse_open again while already open must not rebuild the 3D scene.
	acts["cse_open"](stk.Event{})
	if ctrl.SceneVersion() != sceneVer0 || ctrl.GeomVersion() != geomVer0 {
		t.Fatalf("redundant cse_open triggered scene rebuild: scene %d->%d geom %d->%d",
			sceneVer0, ctrl.SceneVersion(), geomVer0, ctrl.GeomVersion())
	}

	// 25 idle frames + 25 3D orbit frames must cause 0 CSE bitmap rebuilds and 0 scene rebuilds.
	for i := 0; i < 25; i++ {
		f := sh.renderCSECanvas(cw, ch)
		if f.Version != f0.Version {
			t.Fatalf("idle frame %d bumped CSE canvas version: %d -> %d", i, f0.Version, f.Version)
		}
	}
	for i := 0; i < 25; i++ {
		ctrl.Camera.YawRad += 0.04
		_, _, _ = sh.vp.render(320, 200, true)
		f := sh.renderCSECanvas(cw, ch)
		if f.Version != f0.Version {
			t.Fatalf("3D orbit frame %d bumped CSE canvas version: %d -> %d", i, f0.Version, f.Version)
		}
	}

	st.mu.Lock()
	rastersAfter := st.canvasRasterCount
	st.mu.Unlock()
	if rastersAfter != rasters0 {
		t.Fatalf("expected 0 CSE bitmap rebuilds during idle/orbit, got %d", rastersAfter-rasters0)
	}
	if ctrl.SceneVersion() != sceneVer0 || ctrl.GeomVersion() != geomVer0 {
		t.Fatalf("idle/orbit with CSE open triggered scene rebuild: scene %d->%d geom %d->%d",
			sceneVer0, ctrl.SceneVersion(), geomVer0, ctrl.GeomVersion())
	}
	if sh.needsContinuousRedraw() {
		t.Fatal("expected needsContinuousRedraw() == false while CSE is open and idle")
	}

	// Mutating hover or zoom must trigger exactly 1 re-rasterization and bump Version.
	st.mu.Lock()
	st.hoverVert = 3
	st.mu.Unlock()
	fHover := sh.renderCSECanvas(cw, ch)
	if fHover.Version <= f0.Version {
		t.Fatalf("expected hover change to bump canvas version: %d -> %d", f0.Version, fHover.Version)
	}
	st.mu.Lock()
	rastersHover := st.canvasRasterCount
	st.mu.Unlock()
	if rastersHover != rasters0+1 {
		t.Fatalf("expected 1 rasterization on hover change, got %d", rastersHover-rasters0)
	}

	sh.handleCSECanvasScroll(nil, stk.ScrollEvent{DY: -120, PhysW: cw, PhysH: ch})
	fZoom := sh.renderCSECanvas(cw, ch)
	if fZoom.Version <= fHover.Version {
		t.Fatalf("expected zoom change to bump canvas version: %d -> %d", fHover.Version, fZoom.Version)
	}
}

func TestCSECanvas_ShiftDragMarquee_AndShiftClickToggle(t *testing.T) {
	sh, ctrl, acts := newTestShellForCSE(t)
	const cw, ch = 296, 220

	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	acts["cse_open"](stk.Event{})
	acts["cse_preset_ellipse"](stk.Event{})
	_ = sh.renderCSECanvas(cw, ch)

	_, _, _, pts, ok := sh.activeCSEContourSnapshot()
	if !ok || len(pts) != 16 {
		t.Fatalf("expected 16 ellipse vertices, got %d", len(pts))
	}
	st := sh.cseState()
	st.mu.Lock()
	cx, cy, scale := st.lastViewCX, st.lastViewCY, st.lastViewScale
	st.mu.Unlock()

	// Build a marquee box enclosing vertices 3, 4, 5 (+Y right flank) starting on empty canvas.
	v3x, v3y := cseWorldToCanvas(pts[3][0], pts[3][1], cx, cy, scale)
	v4x, v4y := cseWorldToCanvas(pts[4][0], pts[4][1], cx, cy, scale)
	v5x, v5y := cseWorldToCanvas(pts[5][0], pts[5][1], cx, cy, scale)
	minX := math.Min(v3x, math.Min(v4x, v5x)) - 6
	maxX := math.Max(v3x, math.Max(v4x, v5x)) + 16
	minY := math.Min(v3y, math.Min(v4y, v5y)) - 6
	maxY := math.Max(v3y, math.Max(v4y, v5y)) + 6

	// Start on empty canvas outside the contour with ModShift held.
	startX, startY := float32(maxX), float32(minY)
	endX, endY := float32(minX), float32(maxY)

	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerPress,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         startX,
		Y:         startY,
		PhysW:     cw,
		PhysH:     ch,
	})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerDrag,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         endX,
		Y:         endY,
		PhysW:     cw,
		PhysH:     ch,
	})

	st.mu.Lock()
	marqOn := st.marqueeActive
	st.mu.Unlock()
	if !marqOn {
		t.Fatal("expected marqueeActive == true during Shift+Drag on empty canvas")
	}
	_ = sh.renderCSECanvas(cw, ch)

	// Release completes marquee; SYM Y is on by default so {3,4,5} + mirror {11,12,13} must be selected.
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerRelease,
		Button:    stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         endX,
		Y:         endY,
		PhysW:     cw,
		PhysH:     ch,
	})

	// Ensure no edge vertex was accidentally inserted.
	_, _, _, ptsAfter, _ := sh.activeCSEContourSnapshot()
	if len(ptsAfter) != 16 {
		t.Fatalf("Shift+Drag inserted a vertex: len=%d, want 16", len(ptsAfter))
	}

	st.mu.Lock()
	sel := st.selectedVertsSliceLocked(len(pts))
	st.mu.Unlock()
	wantSym := []int{3, 4, 5, 11, 12, 13}
	if len(sel) != len(wantSym) {
		t.Fatalf("SYM Y marquee selected %v, want %v", sel, wantSym)
	}
	for i := range wantSym {
		if sel[i] != wantSym[i] {
			t.Fatalf("SYM Y marquee selected %v, want %v", sel, wantSym)
		}
	}

	// Shift+Click on vertex 4 toggles it OUT of the selection.
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerPress,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         float32(v4x),
		Y:         float32(v4y),
		PhysW:     cw,
		PhysH:     ch,
	})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:   stk.PointerRelease,
		Button: stk.ButtonPrimary,
		X:      float32(v4x),
		Y:      float32(v4y),
		PhysW:  cw,
		PhysH:  ch,
	})
	st.mu.Lock()
	if st.isVertSelectedLocked(4) {
		st.mu.Unlock()
		t.Fatal("expected Shift+Click to toggle vertex 4 out of selection")
	}
	if !st.isVertSelectedLocked(3) || !st.isVertSelectedLocked(5) {
		st.mu.Unlock()
		t.Fatal("expected other selected vertices to remain selected after toggling vertex 4")
	}
	st.mu.Unlock()

	// Shift+Click on vertex 4 again toggles it BACK IN.
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerPress,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         float32(v4x),
		Y:         float32(v4y),
		PhysW:     cw,
		PhysH:     ch,
	})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerRelease,
		Button:    stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         float32(v4x),
		Y:         float32(v4y),
		PhysW:     cw,
		PhysH:     ch,
	})
	st.mu.Lock()
	if !st.isVertSelectedLocked(4) {
		st.mu.Unlock()
		t.Fatal("expected second Shift+Click to toggle vertex 4 back into selection")
	}
	st.mu.Unlock()

	// Disable SYM Y and re-run marquee: only {3, 4, 5} should be selected (no mirror partners).
	acts["cse_toggle_sym_y"](stk.Event{})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerPress,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         startX,
		Y:         startY,
		PhysW:     cw,
		PhysH:     ch,
	})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerDrag,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         endX,
		Y:         endY,
		PhysW:     cw,
		PhysH:     ch,
	})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerRelease,
		Button:    stk.ButtonPrimary,
		Modifiers: stk.ModShift,
		X:         endX,
		Y:         endY,
		PhysW:     cw,
		PhysH:     ch,
	})
	st.mu.Lock()
	selNoSym := st.selectedVertsSliceLocked(len(pts))
	st.mu.Unlock()
	wantNoSym := []int{3, 4, 5}
	if len(selNoSym) != len(wantNoSym) {
		t.Fatalf("non-symmetric marquee selected %v, want %v", selNoSym, wantNoSym)
	}
	for i := range wantNoSym {
		if selNoSym[i] != wantNoSym[i] {
			t.Fatalf("non-symmetric marquee selected %v, want %v", selNoSym, wantNoSym)
		}
	}
}

func TestCSECanvas_MultiVertexGroupDrag_LivePreview_AndSingleUndo(t *testing.T) {
	sh, ctrl, acts := newTestShellForCSE(t)
	const cw, ch = 296, 220

	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	acts["cse_open"](stk.Event{})
	acts["cse_preset_ellipse"](stk.Event{})
	_ = sh.renderCSECanvas(cw, ch)

	fIdx, sIdx, _, origPts, ok := sh.activeCSEContourSnapshot()
	if !ok || len(origPts) != 16 {
		t.Fatalf("expected 16 ellipse vertices, got %d", len(origPts))
	}
	origCopy := append([][2]float64(nil), origPts...)

	st := sh.cseState()
	st.mu.Lock()
	cx, cy, scale := st.lastViewCX, st.lastViewCY, st.lastViewScale
	st.mu.Unlock()

	// Select vertices 3, 4, 5 via Shift+Click (with SYM Y enabled).
	v3x, v3y := cseWorldToCanvas(origCopy[3][0], origCopy[3][1], cx, cy, scale)
	v4x, v4y := cseWorldToCanvas(origCopy[4][0], origCopy[4][1], cx, cy, scale)
	v5x, v5y := cseWorldToCanvas(origCopy[5][0], origCopy[5][1], cx, cy, scale)

	// Regular press+release on 3 to set single selection, then Shift+Click 4 and 5.
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{Kind: stk.PointerPress, Buttons: stk.ButtonPrimary, X: float32(v3x), Y: float32(v3y), PhysW: cw, PhysH: ch})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{Kind: stk.PointerRelease, Button: stk.ButtonPrimary, X: float32(v3x), Y: float32(v3y), PhysW: cw, PhysH: ch})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{Kind: stk.PointerPress, Buttons: stk.ButtonPrimary, Modifiers: stk.ModShift, X: float32(v4x), Y: float32(v4y), PhysW: cw, PhysH: ch})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{Kind: stk.PointerRelease, Button: stk.ButtonPrimary, Modifiers: stk.ModShift, X: float32(v4x), Y: float32(v4y), PhysW: cw, PhysH: ch})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{Kind: stk.PointerPress, Buttons: stk.ButtonPrimary, Modifiers: stk.ModShift, X: float32(v5x), Y: float32(v5y), PhysW: cw, PhysH: ch})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{Kind: stk.PointerRelease, Button: stk.ButtonPrimary, Modifiers: stk.ModShift, X: float32(v5x), Y: float32(v5y), PhysW: cw, PhysH: ch})

	// Now drag vertex 4 without Shift: entire selected group {3, 4, 5} + SYM Y partners {11, 12, 13} move together.
	dragX := float32(v4x + 24.0)
	dragY := float32(v4y - 12.0)
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{Kind: stk.PointerPress, Buttons: stk.ButtonPrimary, X: float32(v4x), Y: float32(v4y), PhysW: cw, PhysH: ch})
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{Kind: stk.PointerDrag, Buttons: stk.ButtonPrimary, X: dragX, Y: dragY, PhysW: cw, PhysH: ch})

	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live 3D preview model during multi-vertex group drag")
	}
	prevPts := ctrl.ActiveModelSnapshot().Geometry.Fuselages[fIdx].Sections[sIdx].ContourYZ
	dy := prevPts[4][0] - origCopy[4][0]
	dz := prevPts[4][1] - origCopy[4][1]
	if math.Abs(dy) < 1e-3 || math.Abs(dz) < 1e-3 {
		t.Fatalf("expected non-zero group drag delta, got dy=%v dz=%v", dy, dz)
	}
	for _, idx := range []int{3, 4, 5} {
		if math.Abs((prevPts[idx][0]-origCopy[idx][0])-dy) > 1e-5 ||
			math.Abs((prevPts[idx][1]-origCopy[idx][1])-dz) > 1e-5 {
			t.Fatalf("selected vertex %d did not move with group: got delta (%v,%v), want (%v,%v)",
				idx, prevPts[idx][0]-origCopy[idx][0], prevPts[idx][1]-origCopy[idx][1], dy, dz)
		}
	}
	for _, pair := range [][2]int{{3, 13}, {4, 12}, {5, 11}} {
		a, b := pair[0], pair[1]
		if math.Abs(prevPts[b][0]+prevPts[a][0]) > 1e-5 || math.Abs(prevPts[b][1]-prevPts[a][1]) > 1e-5 {
			t.Fatalf("expected SYM Y mirror for pair (%d,%d): a=%v b=%v", a, b, prevPts[a], prevPts[b])
		}
	}
	// Unselected top/bottom vertices (0 and 8) must remain untouched.
	for _, idx := range []int{0, 8} {
		if math.Abs(prevPts[idx][0]-origCopy[idx][0]) > 1e-6 || math.Abs(prevPts[idx][1]-origCopy[idx][1]) > 1e-6 {
			t.Fatalf("unselected vertex %d moved unexpectedly: %v -> %v", idx, origCopy[idx], prevPts[idx])
		}
	}

	// Release commits as a single Undo step.
	sh.handleCSECanvasPointer(nil, stk.PointerEvent{Kind: stk.PointerRelease, Button: stk.ButtonPrimary, X: dragX, Y: dragY, PhysW: cw, PhysH: ch})
	if ctrl.HasPreviewModel() {
		t.Fatal("expected preview model cleared after release")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny failed: %v", err)
	}
	undonePts := ctrl.Store.Snapshot().Geometry.Fuselages[fIdx].Sections[sIdx].ContourYZ
	for i := range origCopy {
		if math.Abs(undonePts[i][0]-origCopy[i][0]) > 1e-5 || math.Abs(undonePts[i][1]-origCopy[i][1]) > 1e-5 {
			t.Fatalf("UndoAny did not restore vertex %d in 1 step: got %v, want %v", i, undonePts[i], origCopy[i])
		}
	}
}
