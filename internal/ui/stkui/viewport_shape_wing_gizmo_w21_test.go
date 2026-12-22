package stkui

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

func setupThreeSectionWingForGizmoTest(t *testing.T) (*Shell, *uiapp.Controller) {
	t.Helper()
	sh, ctrl, _ := newTestShellForCSE(t)
	cmd := &model.FuncCommand{
		CmdID: "setup-3sec-wing-gizmo",
		Desc:  "Setup 3-section symmetric wing for axis gizmo test",
		Paths: []string{"geometry.wings", "geometry.controls"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Controls = nil
			m.Geometry.Wings = []model.WingSpec{{
				ID:        "main_wing",
				Name:      "MainWing",
				Role:      "main",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 1.0, Y: 0.0, Z: 0.0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 1.8, SweepRad: 0.12, Dihedral: 0.05},
					{SpanY: 1.8, Chord: 1.2, SweepRad: 0.22, Dihedral: 0.08},
					{SpanY: 3.6, Chord: 0.7, SweepRad: 0.30, Dihedral: 0.12},
				},
			}}
			uiapp.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error { return nil },
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		t.Fatalf("setup commit: %v", err)
	}
	wingCompID := uint32(len(ctrl.Store.Snapshot().Geometry.Fuselages) + 1)
	ctrl.SetMultiSelection([]uint32{wingCompID}, nil, false, true)
	ctrl.SetWingShapeMode(true)
	ctrl.ActiveWingStation = 1
	ctrl.RebuildScene()
	ctrl.Camera.Snap(camera.PresetIso)
	sh.vp.FitSelectedOrScene(720, 460)
	sh.vp.render(720, 460, true)
	return sh, ctrl
}

func projectWingAxisArrowTip(t *testing.T, vp *viewportEngine, axis int, physW, physH int) (ox, oy, tx, ty float32) {
	t.Helper()
	vp.mu.Lock()
	defer vp.mu.Unlock()
	snap := vp.ctrl.ActiveModelSnapshot()
	w := snap.Geometry.Wings[vp.ctrl.SelectedWingIndex()]
	lePts, tePts, _, _, _ := wingAnchorsSTK(w)
	_, _, origin, ok := vp.activeWingGizmoNodeLocked(w, lePts, tePts)
	if !ok {
		t.Fatal("failed to resolve active wing gizmo node")
	}
	axisLen := vp.wingAxisGizmoLengthLocked()
	dir := wingAxisDirByIndex(w, axis)
	oX, oY, okO := vp.projectWorldLocked(origin, physW, physH)
	tX, tY, okT := vp.projectWorldLocked(origin.Add(dir.Scale(axisLen)), physW, physH)
	if !okO || !okT {
		t.Fatalf("failed to project axis %d arrow", axis)
	}
	return float32(oX), float32(oY), float32(tX), float32(tY)
}

func TestWingShapeAxisGizmo_XYZLockedDrag_ReadoutAndUndo(t *testing.T) {
	const physW, physH = 720, 460
	sh, ctrl := setupThreeSectionWingForGizmoTest(t)

	// Activate section 1 LE node explicitly.
	ctrl.ActiveWingStation = 1
	sh.vp.mu.Lock()
	sh.vp.activeWingNodeKind = shapeHandleWingLE
	sh.vp.mu.Unlock()
	sh.vp.render(physW, physH, true)

	// 1. X-only drag on LE: changes SweepRad ONLY (SpanY and Dihedral unchanged) + readout + 1-step Undo.
	orig := cloneWingSpecSTK(ctrl.Store.Snapshot().Geometry.Wings[0])
	ox, oy, tx, ty := projectWingAxisArrowTip(t, sh.vp, 0, physW, physH)
	// Click near arrow tip (75% along arrow, outside center dot priority radius).
	startX := ox + (tx-ox)*0.75
	startY := oy + (ty-oy)*0.75
	endX := startX + (tx-ox)*0.8
	endY := startY + (ty-oy)*0.8

	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerPress, Buttons: stk.ButtonPrimary, X: startX, Y: startY, PhysW: physW, PhysH: physH})
	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerDrag, Buttons: stk.ButtonPrimary, X: endX, Y: endY, PhysW: physW, PhysH: physH})
	readoutX := sh.vp.ShapeDragReadout()
	if !strings.Contains(readoutX, "DX") || !strings.Contains(readoutX, "SWEEP") {
		t.Fatalf("expected X-axis drag readout to contain DX and SWEEP, got %q", readoutX)
	}
	sh.vp.render(physW, physH, true)
	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerRelease, Buttons: stk.ButtonPrimary, X: endX, Y: endY, PhysW: physW, PhysH: physH})

	afterX := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1]
	if math.Abs(afterX.SweepRad-orig.Sections[1].SweepRad) < 1e-3 {
		t.Fatalf("expected X-axis drag to change SweepRad: orig=%.4f after=%.4f", orig.Sections[1].SweepRad, afterX.SweepRad)
	}
	if math.Abs(afterX.SpanY-orig.Sections[1].SpanY) > 1e-6 {
		t.Fatalf("expected X-axis drag to preserve SpanY: orig=%.4f after=%.4f", orig.Sections[1].SpanY, afterX.SpanY)
	}
	if math.Abs(afterX.Dihedral-orig.Sections[1].Dihedral) > 1e-6 {
		t.Fatalf("expected X-axis drag to preserve Dihedral: orig=%.4f after=%.4f", orig.Sections[1].Dihedral, afterX.Dihedral)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny X-axis drag: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1].SweepRad; math.Abs(got-orig.Sections[1].SweepRad) > 1e-6 {
		t.Fatalf("expected 1-step Undo to restore SweepRad %.4f, got %.4f", orig.Sections[1].SweepRad, got)
	}

	// 2. Z-only drag on LE: alters Dihedral without shifting SpanY or SweepRad + readout + 1-step Undo.
	ox, oy, tx, ty = projectWingAxisArrowTip(t, sh.vp, 2, physW, physH)
	startX = ox + (tx-ox)*0.75
	startY = oy + (ty-oy)*0.75
	endX = startX + (tx-ox)*0.8
	endY = startY + (ty-oy)*0.8

	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerPress, Buttons: stk.ButtonPrimary, X: startX, Y: startY, PhysW: physW, PhysH: physH})
	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerDrag, Buttons: stk.ButtonPrimary, X: endX, Y: endY, PhysW: physW, PhysH: physH})
	readoutZ := sh.vp.ShapeDragReadout()
	if !strings.Contains(readoutZ, "DZ") || !strings.Contains(readoutZ, "DIH") {
		t.Fatalf("expected Z-axis drag readout to contain DZ and DIH, got %q", readoutZ)
	}
	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerRelease, Buttons: stk.ButtonPrimary, X: endX, Y: endY, PhysW: physW, PhysH: physH})

	afterZ := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1]
	if math.Abs(afterZ.Dihedral-orig.Sections[1].Dihedral) < 1e-3 {
		t.Fatalf("expected Z-axis drag to change Dihedral: orig=%.4f after=%.4f", orig.Sections[1].Dihedral, afterZ.Dihedral)
	}
	if math.Abs(afterZ.SpanY-orig.Sections[1].SpanY) > 1e-6 {
		t.Fatalf("expected Z-axis drag to preserve SpanY: orig=%.4f after=%.4f", orig.Sections[1].SpanY, afterZ.SpanY)
	}
	if math.Abs(afterZ.SweepRad-orig.Sections[1].SweepRad) > 1e-6 {
		t.Fatalf("expected Z-axis drag to preserve SweepRad: orig=%.4f after=%.4f", orig.Sections[1].SweepRad, afterZ.SweepRad)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny Z-axis drag: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1].Dihedral; math.Abs(got-orig.Sections[1].Dihedral) > 1e-6 {
		t.Fatalf("expected 1-step Undo to restore Dihedral %.4f, got %.4f", orig.Sections[1].Dihedral, got)
	}

	// 3. Y-only drag on intermediate section: clamps strictly between neighbor sections (prev+0.05 .. next-0.05).
	ox, oy, tx, ty = projectWingAxisArrowTip(t, sh.vp, 1, physW, physH)
	startX = ox + (tx-ox)*0.75
	startY = oy + (ty-oy)*0.75
	// Drag massively outboard to verify neighbor clamping.
	endX = startX + (tx-ox)*25.0
	endY = startY + (ty-oy)*25.0

	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerPress, Buttons: stk.ButtonPrimary, X: startX, Y: startY, PhysW: physW, PhysH: physH})
	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerDrag, Buttons: stk.ButtonPrimary, X: endX, Y: endY, PhysW: physW, PhysH: physH})
	readoutY := sh.vp.ShapeDragReadout()
	if !strings.Contains(readoutY, "DY") || !strings.Contains(readoutY, "SPAN") {
		t.Fatalf("expected Y-axis drag readout to contain DY and SPAN, got %q", readoutY)
	}
	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerRelease, Buttons: stk.ButtonPrimary, X: endX, Y: endY, PhysW: physW, PhysH: physH})

	afterY := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1]
	maxAllowed := orig.Sections[2].SpanY - 0.05
	minAllowed := orig.Sections[0].SpanY + 0.05
	if afterY.SpanY > maxAllowed+1e-6 || afterY.SpanY < minAllowed-1e-6 {
		t.Fatalf("expected Y-axis drag to clamp SpanY in [%.3f, %.3f], got %.4f", minAllowed, maxAllowed, afterY.SpanY)
	}
	if math.Abs(afterY.SweepRad-orig.Sections[1].SweepRad) > 1e-6 || math.Abs(afterY.Dihedral-orig.Sections[1].Dihedral) > 1e-6 {
		t.Fatalf("expected Y-axis drag to preserve SweepRad and Dihedral")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny Y-axis drag: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1].SpanY; math.Abs(got-orig.Sections[1].SpanY) > 1e-6 {
		t.Fatalf("expected 1-step Undo to restore SpanY %.4f, got %.4f", orig.Sections[1].SpanY, got)
	}

	// 4. TE node X-axis drag: changes Chord ONLY + readout + 1-step Undo.
	sh.vp.mu.Lock()
	sh.vp.activeWingNodeKind = shapeHandleWingTE
	sh.vp.mu.Unlock()
	ox, oy, tx, ty = projectWingAxisArrowTip(t, sh.vp, 0, physW, physH)
	startX = ox + (tx-ox)*0.75
	startY = oy + (ty-oy)*0.75
	endX = startX + (tx-ox)*0.8
	endY = startY + (ty-oy)*0.8

	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerPress, Buttons: stk.ButtonPrimary, X: startX, Y: startY, PhysW: physW, PhysH: physH})
	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerDrag, Buttons: stk.ButtonPrimary, X: endX, Y: endY, PhysW: physW, PhysH: physH})
	readoutTE := sh.vp.ShapeDragReadout()
	if !strings.Contains(readoutTE, "DX") || !strings.Contains(readoutTE, "CHORD") {
		t.Fatalf("expected TE X-axis drag readout to contain DX and CHORD, got %q", readoutTE)
	}
	sh.vp.onPointer(nil, stk.PointerEvent{Kind: stk.PointerRelease, Buttons: stk.ButtonPrimary, X: endX, Y: endY, PhysW: physW, PhysH: physH})

	afterTE := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1]
	if math.Abs(afterTE.Chord-orig.Sections[1].Chord) < 1e-3 {
		t.Fatalf("expected TE X-axis drag to change Chord: orig=%.4f after=%.4f", orig.Sections[1].Chord, afterTE.Chord)
	}
	if math.Abs(afterTE.SpanY-orig.Sections[1].SpanY) > 1e-6 || math.Abs(afterTE.Dihedral-orig.Sections[1].Dihedral) > 1e-6 {
		t.Fatalf("expected TE X-axis drag to preserve SpanY and Dihedral")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny TE X-axis drag: %v", err)
	}
}
