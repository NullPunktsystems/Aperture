package stkui

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

func newTestShellForCSE(t *testing.T) (*Shell, *uiapp.Controller, stk.Actions) {
	t.Helper()
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })
	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	t.Cleanup(func() {
		sh.cleanupCSEAndShapeState()
		sh.Close()
	})
	acts := make(stk.Actions)
	sh.registerCSEAndShapeActions(acts)
	return sh, ctrl, acts
}

func TestCSEViewParsesCleanlyInEmbeddedFS(t *testing.T) {
	if _, err := ViewsFS.ReadFile("views/cse.stk"); err != nil {
		t.Fatalf("expected views/cse.stk in embedded ViewsFS: %v", err)
	}
	proj, err := stk.LoadFS(ViewsFS, "views")
	if err != nil {
		t.Fatalf("stk.LoadFS failed with cse.stk present: %v", err)
	}
	if proj == nil {
		t.Fatal("stk.LoadFS returned nil project")
	}
}

func TestCSE_HidesGizmo_SuppressesHitTest_AndEscapeKeepsSelection(t *testing.T) {
	sh, ctrl, acts := newTestShellForCSE(t)
	const physW, physH = 640, 400

	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	ctrl.ActiveTool = "move"
	ctrl.RebuildScene()
	sh.vp.render(physW, physH, true)

	// Before opening CSE, gizmo is visible and hit-testable.
	if sh.vp.IsCSEShapeExclusiveActive() {
		t.Fatal("expected IsCSEShapeExclusiveActive == false before cse_open")
	}
	if !ctrl.GizmoOverlayVisible() {
		t.Fatal("expected GizmoOverlayVisible == true before cse_open")
	}

	sh.vp.mu.Lock()
	origin, axisLen, hasOrigin := sh.vp.resolveGizmoLocked(ctrl.Scene())
	if !hasOrigin {
		sh.vp.mu.Unlock()
		t.Fatal("expected valid gizmo origin for selected fuselage")
	}
	midPt := origin.Add(gizmoAxes[0].dir.Scale(axisLen * 0.5))
	gx, gy, okProj := sh.vp.projectWorldLocked(midPt, physW, physH)
	sh.vp.mu.Unlock()
	if !okProj {
		t.Fatal("failed to project gizmo X axis point")
	}

	// Open 2D CSE via frozen Contract C2 action.
	acts["cse_open"](stk.Event{})

	if !ctrl.ShowLoopEditor {
		t.Fatal("expected ctrl.ShowLoopEditor == true after cse_open")
	}
	if !sh.vp.IsCSEShapeExclusiveActive() {
		t.Fatal("expected IsCSEShapeExclusiveActive == true while CSE is open")
	}
	if ctrl.GizmoOverlayVisible() {
		t.Fatal("expected GizmoOverlayVisible() == false while CSE is open")
	}

	// Gizmo hit-test MUST return false while CSE is active.
	sh.vp.mu.Lock()
	_, _, hit := sh.vp.hitTestGizmoLocked(float32(gx), float32(gy), physW, physH)
	sh.vp.mu.Unlock()
	if hit {
		t.Fatal("expected hitTestGizmoLocked to return false while CSE is open")
	}

	// Render frame with CSE active (exercises shape handle overlay path).
	sh.vp.render(physW, physH, true)

	// Escape closes CSE cleanly while preserving fuselage selection.
	if !sh.handleCSEAndShapeEscape() {
		t.Fatal("expected handleCSEAndShapeEscape() to return true when CSE is open")
	}
	if ctrl.ShowLoopEditor {
		t.Fatal("expected ShowLoopEditor == false after Escape")
	}
	if ctrl.SelectedFuselageIndex() != 0 {
		t.Fatalf("expected fuselage 0 to stay selected after Escape, got %d", ctrl.SelectedFuselageIndex())
	}
	if !ctrl.GizmoOverlayVisible() {
		t.Fatal("expected GizmoOverlayVisible() == true after Escape closes CSE")
	}
	// Second Escape returns false since CSE/Shape Mode are already closed.
	if sh.handleCSEAndShapeEscape() {
		t.Fatal("expected second handleCSEAndShapeEscape() to return false")
	}
}

func TestCSE_AllActions_StationDragCrossNeighbor_Presets_Vertices_Extrude(t *testing.T) {
	sh, ctrl, acts := newTestShellForCSE(t)

	// Set up a 3-station fuselage with distinct widths & contours.
	pts0, _, _, _ := uiapp.GenerateFuselagePresetContour("ellipse", 0.20, 0.20, 16)
	pts1, _, _, _ := uiapp.GenerateFuselagePresetContour("ellipse", 1.50, 1.30, 16)
	pts2, _, _, _ := uiapp.GenerateFuselagePresetContour("ellipse", 0.35, 0.30, 16)
	cmd := &model.FuncCommand{
		CmdID: "setup-cse-actions-fus",
		Desc:  "Setup CSE test fuselage",
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = []model.FuselageSpec{{
				ID:   "fus-cse",
				Name: "CSEFus",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.20, Height: 0.20, Shape: "ellipse", ContourYZ: pts0},
					{StationX: 2.0, Width: 1.50, Height: 1.30, Shape: "ellipse", ContourYZ: pts1},
					{StationX: 4.5, Width: 0.35, Height: 0.30, Shape: "ellipse", ContourYZ: pts2},
				},
			}}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error { return nil },
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		t.Fatalf("setup commit: %v", err)
	}

	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	acts["cse_open"](stk.Event{})

	// Select station 0 and move X past station 1 (2.0 -> 3.0).
	acts["cse_select_station"](stk.Event{Value: 0})
	if ctrl.ActiveStation != 0 {
		t.Fatalf("expected ActiveStation=0, got %d", ctrl.ActiveStation)
	}
	acts["cse_set_station_x"](stk.Event{Value: 3.0})

	secs := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections
	if ctrl.ActiveStation != 1 {
		t.Fatalf("expected ActiveStation to track moved station to index 1, got %d", ctrl.ActiveStation)
	}
	if math.Abs(secs[0].Width-1.50) > 1e-6 || math.Abs(secs[0].StationX-2.0) > 1e-6 {
		t.Fatalf("neighbor station 1 corrupted after X-reorder: X=%.3f W=%.3f", secs[0].StationX, secs[0].Width)
	}
	if math.Abs(secs[1].Width-0.20) > 1e-6 || math.Abs(secs[1].StationX-3.0) > 1e-6 {
		t.Fatalf("moved station mismatch: X=%.3f W=%.3f", secs[1].StationX, secs[1].Width)
	}

	// Width & height sub-meter edits.
	acts["cse_set_width"](stk.Event{Value: 0.08})
	acts["cse_set_height"](stk.Event{Value: 0.06})
	sec := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[ctrl.ActiveStation]
	if math.Abs(sec.Width-0.08) > 1e-6 || math.Abs(sec.Height-0.06) > 1e-6 {
		t.Fatalf("expected sub-meter dims 0.08x0.06, got %.4fx%.4f", sec.Width, sec.Height)
	}

	// Presets.
	for _, tc := range []struct {
		action string
		shape  string
	}{
		{"cse_preset_chine", "chine"},
		{"cse_preset_super", "superellipse"},
		{"cse_preset_square", "superellipse"},
		{"cse_preset_ellipse", "ellipse"},
	} {
		acts[tc.action](stk.Event{})
		cur := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[ctrl.ActiveStation]
		if cur.Shape != tc.shape || len(cur.ContourYZ) < 3 {
			t.Fatalf("%s: got shape=%q nPts=%d", tc.action, cur.Shape, len(cur.ContourYZ))
		}
	}

	// Vertex insert / move / mirror / delete.
	beforeN := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[ctrl.ActiveStation].ContourYZ)
	acts["cse_vertex_insert"](stk.Event{Index: 1})
	afterIns := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[ctrl.ActiveStation].ContourYZ)
	if afterIns != beforeN+1 {
		t.Fatalf("cse_vertex_insert: len=%d, want %d", afterIns, beforeN+1)
	}
	acts["cse_vertex_move"](stk.Event{Index: 2, Value: [2]float64{0.05, 0.02}})
	acts["cse_vertex_mirror"](stk.Event{})
	acts["cse_vertex_delete"](stk.Event{Index: 2})
	afterDel := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[ctrl.ActiveStation].ContourYZ)
	if afterDel < 3 {
		t.Fatalf("cse_vertex_delete dropped below 3 vertices: %d", afterDel)
	}

	// Extrude station.
	staBefore := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections)
	acts["cse_extrude_station"](stk.Event{})
	staAfter := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections)
	if staAfter != staBefore+1 {
		t.Fatalf("cse_extrude_station: stations=%d, want %d", staAfter, staBefore+1)
	}

	// Toggle 3D Shape Modes (fuselage & wing).
	acts["shape_toggle_fuselage"](stk.Event{})
	if !ctrl.FuselageHandlesVisible() || ctrl.ShowLoopEditor || !sh.vp.IsCSEShapeExclusiveActive() {
		t.Fatal("shape_toggle_fuselage did not activate exclusive Fuselage Shape Mode")
	}
	acts["shape_toggle_wing"](stk.Event{})
	if !ctrl.WingHandlesVisible() || ctrl.FuselageHandlesVisible() || !sh.vp.IsCSEShapeExclusiveActive() {
		t.Fatal("shape_toggle_wing did not switch to exclusive Wing Shape Mode")
	}
	if !sh.handleCSEAndShapeEscape() || ctrl.WingHandlesVisible() {
		t.Fatal("handleCSEAndShapeEscape did not close Wing Shape Mode")
	}
	acts["cse_close"](stk.Event{})
	sh.syncCSEAndShapeState()
}

func TestOrbitDeadzone_PreservesOrthographicOnSmallJitter(t *testing.T) {
	ctrl, vp := newTestViewportEngine(t)
	const physW, physH = 640, 400

	// Snap to Orthographic Top view.
	ctrl.Camera.Snap(camera.PresetTop)
	if ctrl.Camera.Proj != camera.Orthographic {
		t.Fatalf("expected Orthographic projection, got %v", ctrl.Camera.Proj)
	}
	initYaw := ctrl.Camera.YawRad
	initPitch := ctrl.Camera.PitchRad

	// Left-click with 3px jitter (< 4px deadzone) must NOT orbit or leave Ortho.
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPress,
		Buttons: stk.ButtonPrimary,
		X:       200,
		Y:       200,
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDrag,
		Buttons: stk.ButtonPrimary,
		X:       202,
		Y:       202, // hypot(2,2) = 2.83px < 4px
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerRelease,
		Buttons: stk.ButtonPrimary,
		X:       202,
		Y:       202,
		PhysW:   physW,
		PhysH:   physH,
	})

	if ctrl.Camera.Proj != camera.Orthographic {
		t.Fatalf("3px click jitter kicked camera out of Orthographic mode")
	}
	if ctrl.Camera.YawRad != initYaw || ctrl.Camera.PitchRad != initPitch {
		t.Fatalf("3px click jitter orbited camera: yaw %.6f->%.6f pitch %.6f->%.6f",
			initYaw, ctrl.Camera.YawRad, initPitch, ctrl.Camera.PitchRad)
	}

	// Intentional drag >= 4px DOES orbit.
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPress,
		Buttons: stk.ButtonPrimary,
		X:       200,
		Y:       200,
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDrag,
		Buttons: stk.ButtonPrimary,
		X:       220,
		Y:       210, // hypot(20,10) = 22.36px >= 4px
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerRelease,
		Buttons: stk.ButtonPrimary,
		X:       220,
		Y:       210,
		PhysW:   physW,
		PhysH:   physH,
	})

	if ctrl.Camera.YawRad == initYaw && ctrl.Camera.PitchRad == initPitch {
		t.Fatal("expected >= 4px drag to orbit camera")
	}
}

func TestZoomAtCursorAndFitSelectedOrScene_PerspAndOrtho(t *testing.T) {
	ctrl, vp := newTestViewportEngine(t)
	const physW, physH = 800, 500
	ctrl.RebuildScene()

	// 1. Perspective ZoomAtCursor + FitSelectedOrScene
	ctrl.Camera.Proj = camera.Perspective
	if !vp.FitSelectedOrScene(physW, physH) {
		t.Fatal("FitSelectedOrScene (persp) returned false")
	}
	distBefore := ctrl.Camera.Distance
	targetBefore := ctrl.Camera.Target
	vp.onScroll(nil, stk.ScrollEvent{
		X:     620,
		Y:     120,
		DY:    -120, // zoom in off-center
		PhysW: physW,
		PhysH: physH,
	})
	if !(ctrl.Camera.Distance < distBefore) {
		t.Fatalf("expected Perspective zoom-in to decrease Distance: %.3f -> %.3f", distBefore, ctrl.Camera.Distance)
	}
	if ctrl.Camera.Target == targetBefore {
		t.Fatal("expected off-center Perspective ZoomAtCursor to shift camera target toward cursor")
	}

	// 2. Orthographic ZoomAtCursor + FitSelectedOrScene
	ctrl.Camera.Snap(camera.PresetTop)
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	if !vp.FitSelectedOrScene(physW, physH) {
		t.Fatal("FitSelectedOrScene (ortho) returned false")
	}
	if ctrl.Camera.Proj != camera.Orthographic {
		t.Fatal("FitSelectedOrScene failed to preserve Orthographic mode")
	}
	orthoBefore := ctrl.Camera.OrthoHalfH
	orthoTargetBefore := ctrl.Camera.Target
	vp.onScroll(nil, stk.ScrollEvent{
		X:     620,
		Y:     120,
		DY:    -120, // zoom in off-center
		PhysW: physW,
		PhysH: physH,
	})
	if !(ctrl.Camera.OrthoHalfH < orthoBefore) {
		t.Fatalf("expected Orthographic zoom-in to decrease OrthoHalfH: %.3f -> %.3f", orthoBefore, ctrl.Camera.OrthoHalfH)
	}
	if ctrl.Camera.Target == orthoTargetBefore {
		t.Fatal("expected off-center Orthographic ZoomAtCursor to shift camera target toward cursor")
	}
}
