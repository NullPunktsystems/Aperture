package panels

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestFuselageShapeHotkeysExtrudeScaleRotateMergeAndMeasureGuard(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)

	// Guard: outside Fuselage Shape Mode, M/E/S/R must NOT be handled by fuselage sculpting.
	ctrl.SetFuselageShapeMode(false)
	for _, k := range []key.Name{"E", "S", "R", "M"} {
		if vp.dispatchFuselageShapeKey(k, w, h) {
			t.Fatalf("expected %q ignored outside Fuselage Shape Mode", k)
		}
	}

	// Enter Fuselage Shape Mode on station 1 (middle of 3 stations: 0, 1, 2).
	ctrl.SetFuselageShapeMode(true)
	ctrl.SetActiveStation(1)
	startPos := f32.Pt(640, 360)
	vp.sculptState().lastCursorPos = startPos
	vp.sculptState().hasCursorPos = true

	// 1. E (Extrude): creates a new editable station and immediately enters modal X/Z drag.
	if !vp.dispatchFuselageShapeKey("E", w, h) {
		t.Fatal("expected E hotkey to extrude active station")
	}
	if len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections) != 4 {
		t.Fatalf("after E extrude: got %d stations, want 4", len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections))
	}
	if !vp.HasActiveFuselageModal() {
		t.Fatal("expected E extrude to start immediate modal drag")
	}
	vp.previewFuselageModalOp(f32.Pt(startPos.X+40, startPos.Y-25), w, h, 0)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live preview model during modal extrude slide")
	}
	vp.finishFuselageModalOp(true)
	if vp.HasActiveFuselageModal() || ctrl.HasPreviewModel() {
		t.Fatal("expected modal extrude cleanly finished")
	}

	// 2. S (Uniform Scale), S+Y (Width-only), S+Z (Height-only) + Shift fine mode.
	ctrl.SetActiveStation(1)
	origSec := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if !vp.dispatchFuselageShapeKey("S", w, h) {
		t.Fatal("expected S hotkey to enter modal scale")
	}
	if !vp.dispatchFuselageShapeKey("Y", w, h) {
		t.Fatal("expected S+Y to constrain width axis")
	}
	vp.previewFuselageModalOp(f32.Pt(startPos.X+60, startPos.Y), w, h, key.ModShift)
	if !strings.Contains(vp.sculptState().modalReadout, "FINE") {
		t.Fatalf("expected FINE tag in Shift modal scale readout, got %q", vp.sculptState().modalReadout)
	}
	vp.finishFuselageModalOp(true)
	afterSY := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if math.Abs(afterSY.Width-origSec.Width) < 0.01 {
		t.Fatalf("expected S+Y to change Width: orig=%.3f after=%.3f", origSec.Width, afterSY.Width)
	}
	if math.Abs(afterSY.Height-origSec.Height) > 1e-6 {
		t.Fatalf("expected S+Y to keep Height unchanged: orig=%.3f after=%.3f", origSec.Height, afterSY.Height)
	}

	// S+Z constrains height only.
	origH := afterSY.Height
	origW := afterSY.Width
	if !vp.dispatchFuselageShapeKey("S", w, h) || !vp.dispatchFuselageShapeKey("Z", w, h) {
		t.Fatal("expected S+Z to constrain height axis")
	}
	vp.previewFuselageModalOp(f32.Pt(startPos.X+60, startPos.Y), w, h, 0)
	vp.finishFuselageModalOp(true)
	afterSZ := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if math.Abs(afterSZ.Height-origH) < 0.01 {
		t.Fatalf("expected S+Z to change Height: orig=%.3f after=%.3f", origH, afterSZ.Height)
	}
	if math.Abs(afterSZ.Width-origW) > 1e-6 {
		t.Fatalf("expected S+Z to keep Width unchanged: orig=%.3f after=%.3f", origW, afterSZ.Width)
	}

	// 3. R (Rotate) updates RotateDeg and reverts cleanly in 1 Undo.
	origRot := afterSZ.RotateDeg
	if !vp.dispatchFuselageShapeKey("R", w, h) {
		t.Fatal("expected R hotkey to enter modal rotate")
	}
	vp.previewFuselageModalOp(f32.Pt(startPos.X+50, startPos.Y), w, h, 0)
	vp.finishFuselageModalOp(true)
	afterRot := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1].RotateDeg
	if math.Abs(afterRot-origRot) < 5.0 {
		t.Fatalf("expected R rotate to update RotateDeg: orig=%.2f after=%.2f", origRot, afterRot)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo rotate failed: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1].RotateDeg; math.Abs(got-origRot) > 1e-6 {
		t.Fatalf("expected Undo to restore RotateDeg %.2f, got %.2f", origRot, got)
	}

	// 4. M (Merge) merges active station into nearest neighbor and reverts cleanly in 1 Undo.
	countBeforeMerge := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections)
	if !vp.dispatchFuselageShapeKey("M", w, h) {
		t.Fatal("expected M hotkey to merge active station in Fuselage Shape Mode")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != countBeforeMerge-1 {
		t.Fatalf("after M merge: got %d stations, want %d", got, countBeforeMerge-1)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo merge failed: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != countBeforeMerge {
		t.Fatalf("after Undo merge: got %d stations, want %d", got, countBeforeMerge)
	}
}

func TestActiveLoop3DGizmoDragShiftFineAndSingleUndo(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)
	ctrl.SetFuselageShapeMode(true)
	ctrl.SetActiveStation(1)
	ctrl.SnapMode = true

	// Orbit camera slightly so X, Y, and Z loop gizmo axes are all visible in 3D.
	ctrl.Camera.YawRad = -math.Pi * 0.35
	ctrl.Camera.PitchRad = 0.25

	f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	origin := app.FuselageStationCenterWorld(f, 1)
	axisX, _, _ := fuselageLocalAxes(f.RotationDeg)
	axisLen := loopGizmoAxisLenWorld(ctrl.Camera, origin, h)
	tipX, okT := projectWorldToScreen(ctrl.Camera, origin.Add(axisX.Scale(axisLen*0.75)), w, h)
	if !okT {
		t.Fatal("failed to project loop X gizmo arm")
	}

	kind, staIdx, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, tipX, w, h)
	if !hit || kind != "loop_move_x" || staIdx != 1 || fIdx != 0 {
		t.Fatalf("hitTest loop X gizmo = (%q, sta=%d, f=%d, hit=%v), want loop_move_x", kind, staIdx, fIdx, hit)
	}

	// Compare normal vs Shift fine-precision drag delta: Shift scales ~0.2x and tags FINE.
	origX := f.Sections[1].StationX
	if !vp.beginFuselageNodeDrag("loop_move_x", 0, 1, tipX) {
		t.Fatal("beginFuselageNodeDrag(loop_move_x) failed")
	}
	dragTo := f32.Pt(tipX.X+80, tipX.Y)
	vp.previewFuselageNodeDragWithMods(dragTo, w, h, 0)
	normalDelta := math.Abs(vp.sculptState().dragDeltaX)

	vp.previewFuselageNodeDragWithMods(dragTo, w, h, key.ModShift)
	fineDelta := math.Abs(vp.sculptState().dragDeltaX)
	if !strings.Contains(vp.sculptState().dragReadout, "FINE") {
		t.Fatalf("expected FINE tag in Shift loop gizmo readout, got %q", vp.sculptState().dragReadout)
	}
	if normalDelta < 0.05 || fineDelta >= normalDelta*0.4 {
		t.Fatalf("expected Shift fine delta (~0.2x) << normal delta: fine=%.4f normal=%.4f", fineDelta, normalDelta)
	}
	if vp.marqueeActive {
		t.Fatal("marquee must never activate during Shift fine loop gizmo drag")
	}

	vp.finishFuselageNodeDrag(dragTo, w, h, true)
	afterX := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1].StationX
	if math.Abs(afterX-origX) < 0.005 {
		t.Fatalf("expected loop_move_x commit to move StationX: orig=%.4f after=%.4f", origX, afterX)
	}

	// Single Ctrl+Z Undo restores exact StationX.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo loop_move_x failed: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1].StationX; math.Abs(got-origX) > 1e-6 {
		t.Fatalf("expected Undo to restore StationX=%.4f, got %.4f", origX, got)
	}
}

func TestFuselageOverlayBehindCameraNoClipPathPanicAndLoop2DSync(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)
	ctrl.SetFuselageShapeMode(true)
	ctrl.SetLoopEditorOpen(true)
	ctrl.SetActiveStation(1)

	// Point camera completely away from the fuselage so all ring vertices are behind the camera.
	ctrl.Camera.Target = math3d.Vec3{X: -100, Y: 0, Z: 0}
	ctrl.Camera.YawRad = math.Pi
	ctrl.Camera.Distance = 5.0

	th := theme.New()
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Constraints: layout.Exact(image.Pt(w, h)),
	}
	pal := makeCADOverlayPalette(th)
	// Must NOT panic with "cannot mix multi ops with single ones".
	vp.drawFuselageStationRingsOverlay(gtx, th, ctrl.Camera, pal, w, h)
	vp.layoutFuselageShapeModeBar(gtx, th, pal, w, h)

	// Verify LoopEditorPanel syncs live with 3D preview model.
	lp := NewLoopEditorPanel(ctrl)
	ops.Reset()
	lgtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Constraints: layout.Exact(image.Pt(330, 720)),
	}
	lp.Layout(lgtx, th)
	snap := ctrl.Store.Snapshot()
	preview, err := snap.Clone()
	if err != nil {
		t.Fatalf("Clone failed: %v", err)
	}
	preview.Geometry.Fuselages[0].Sections[1].Width = 2.45
	ctrl.SetPreviewModel(preview)
	ops.Reset()
	lp.Layout(lgtx, th)
	secs := lp.editor.Sections()
	if len(secs) < 2 || math.Abs(secs[1].Width-2.45) > 1e-6 {
		t.Fatalf("expected LoopEditorPanel to sync 3D preview Width=2.45, got %.3f", secs[1].Width)
	}
	ctrl.ClearPreview()
}
