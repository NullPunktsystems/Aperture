package stkui

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestWave21FileSaveAndQuitPersistToProjectPath(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	var dispatched []string
	sh.onCommand = func(cmd string) {
		dispatched = append(dispatched, cmd)
	}

	// 1. Empty ProjectPath must route to Save As flow and NOT fake-save or clear Dirty.
	ctrl.ProjectPath = ""
	sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: float32(160)}) // 16.0 m
	if !ctrl.Dirty() {
		t.Fatal("expected controller to be dirty after prop_set_span")
	}
	sh.actions["file_save"](stk.Event{Action: "file_save"})
	if !sh.showSaveAsModal {
		t.Fatal("expected file_save with empty ProjectPath to open Save As modal")
	}
	if !ctrl.Dirty() {
		t.Fatal("expected file_save with empty ProjectPath NOT to clear Dirty()")
	}
	if len(dispatched) == 0 || dispatched[len(dispatched)-1] != "save_as" {
		t.Fatalf("expected save_as command dispatch, got %v", dispatched)
	}

	// Confirm Save As to a temp .aperture path.
	savePath := filepath.Join(t.TempDir(), "wave21_test.aperture")
	sh.actions["save_as_path_change"](stk.Event{Action: "save_as_path_change", Value: savePath})
	sh.actions["save_as_confirm"](stk.Event{Action: "save_as_confirm"})
	if sh.showSaveAsModal {
		t.Fatal("expected save_as_confirm to close Save As modal")
	}
	if ctrl.Dirty() {
		t.Fatal("expected save_as_confirm to clear Dirty()")
	}
	if _, err := os.Stat(savePath); err != nil {
		t.Fatalf("expected saved .aperture file at %s: %v", savePath, err)
	}

	// 2. Subsequent edit + file_save persists directly to ctrl.ProjectPath and survives reload.
	sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: float32(220)}) // 22.0 m
	wantHalfSpan := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections)-1].SpanY
	sh.actions["file_save"](stk.Event{Action: "file_save"})
	if ctrl.Dirty() {
		t.Fatal("expected file_save to clear Dirty() when ProjectPath is set")
	}

	reloaded, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController(reload): %v", err)
	}
	defer reloaded.Close()
	if err := reloaded.OpenLocalProject(savePath, ""); err != nil {
		t.Fatalf("OpenLocalProject(%s): %v", savePath, err)
	}
	gotHalfSpan := reloaded.Store.Snapshot().Geometry.Wings[0].Sections[len(reloaded.Store.Snapshot().Geometry.Wings[0].Sections)-1].SpanY
	if math.Abs(gotHalfSpan-wantHalfSpan) > 1e-3 {
		t.Fatalf("reloaded half-span = %.4f, want %.4f (file_save did not persist)", gotHalfSpan, wantHalfSpan)
	}

	// 3. Save & Quit persists a new edit to ctrl.ProjectPath before setting forceQuit.
	sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: float32(260)}) // 26.0 m
	wantQuitHalfSpan := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections)-1].SpanY
	sh.OpenQuitModal()
	sh.actions["quit_save"](stk.Event{Action: "quit_save"})
	if !sh.forceQuit {
		t.Fatal("expected quit_save with valid ProjectPath to set forceQuit=true")
	}

	reloaded2, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController(reload2): %v", err)
	}
	defer reloaded2.Close()
	if err := reloaded2.OpenLocalProject(savePath, ""); err != nil {
		t.Fatalf("OpenLocalProject(reload2): %v", err)
	}
	gotQuitHalfSpan := reloaded2.Store.Snapshot().Geometry.Wings[0].Sections[len(reloaded2.Store.Snapshot().Geometry.Wings[0].Sections)-1].SpanY
	if math.Abs(gotQuitHalfSpan-wantQuitHalfSpan) > 1e-3 {
		t.Fatalf("reloaded half-span after quit_save = %.4f, want %.4f", gotQuitHalfSpan, wantQuitHalfSpan)
	}
}

func TestWave21CtrlSSavesAndCtrlShiftZRedoAndB5UndoAny(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	savePath := filepath.Join(t.TempDir(), "ctrl_s_test.aperture")
	if _, err := ctrl.SaveActiveProjectAs(context.Background(), savePath); err != nil {
		t.Fatalf("SaveActiveProjectAs: %v", err)
	}

	// Edit wing span and press Ctrl+S: must save and NOT activate Scale tool.
	sh.actions["tool_select"](stk.Event{Action: "tool_select"})
	sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: float32(190)})
	if !ctrl.Dirty() {
		t.Fatal("expected dirty state before Ctrl+S")
	}

	sh.App().InjectKey(stk.KeyEvent{Name: "S", Pressed: true, Modifiers: stk.ModCtrl})
	sh.App().StepFrame(1440, 900, 1.0)
	if sh.activeTool != "select" {
		t.Fatalf("Ctrl+S changed activeTool to %q, want %q", sh.activeTool, "select")
	}
	if ctrl.Dirty() {
		t.Fatal("expected Ctrl+S to save project and clear Dirty()")
	}

	// Ctrl+G / Ctrl+R must not activate Move/Rotate tools.
	sh.App().InjectKey(stk.KeyEvent{Name: "G", Pressed: true, Modifiers: stk.ModCtrl})
	sh.App().InjectKey(stk.KeyEvent{Name: "R", Pressed: true, Modifiers: stk.ModCtrl})
	sh.App().StepFrame(1440, 900, 1.0)
	if sh.activeTool != "select" {
		t.Fatalf("Ctrl+G/R changed activeTool to %q, want %q", sh.activeTool, "select")
	}

	// B5 edit (livery paint swatch) must undo on Ctrl+Z and redo on Ctrl+Shift+Z.
	var origMat string
	if ctrl.ActiveLivery != nil {
		origMat = ctrl.ActiveLivery.ComponentMaterials["fuselage"]
	}
	sh.actions["swatch_obsidian"](stk.Event{Action: "swatch_obsidian"})
	if ctrl.ActiveLivery == nil || ctrl.ActiveLivery.ComponentMaterials["fuselage"] != "cfrp_im7_8552" {
		t.Fatalf("expected swatch_obsidian to apply cfrp_im7_8552, got %+v", ctrl.ActiveLivery)
	}

	sh.App().InjectKey(stk.KeyEvent{Name: "Z", Pressed: true, Modifiers: stk.ModCtrl})
	sh.App().StepFrame(1440, 900, 1.0)
	var afterUndoMat string
	if ctrl.ActiveLivery != nil {
		afterUndoMat = ctrl.ActiveLivery.ComponentMaterials["fuselage"]
	}
	if afterUndoMat != origMat {
		t.Fatalf("Ctrl+Z failed on B5 livery edit: got %q, want %q", afterUndoMat, origMat)
	}

	sh.App().InjectKey(stk.KeyEvent{Name: "Z", Pressed: true, Modifiers: stk.ModCtrl | stk.ModShift})
	sh.App().StepFrame(1440, 900, 1.0)
	if ctrl.ActiveLivery == nil || ctrl.ActiveLivery.ComponentMaterials["fuselage"] != "cfrp_im7_8552" {
		t.Fatalf("Ctrl+Shift+Z failed to redo B5 livery edit: got %+v", ctrl.ActiveLivery)
	}

	// Menu edit_undo / edit_redo must also use UndoAny / RedoAny.
	sh.actions["edit_undo"](stk.Event{Action: "edit_undo"})
	if ctrl.ActiveLivery != nil && ctrl.ActiveLivery.ComponentMaterials["fuselage"] != origMat {
		t.Fatalf("edit_undo failed on B5 livery edit: got %q, want %q", ctrl.ActiveLivery.ComponentMaterials["fuselage"], origMat)
	}
	sh.actions["edit_redo"](stk.Event{Action: "edit_redo"})
	if ctrl.ActiveLivery == nil || ctrl.ActiveLivery.ComponentMaterials["fuselage"] != "cfrp_im7_8552" {
		t.Fatalf("edit_redo failed on B5 livery edit: got %+v", ctrl.ActiveLivery)
	}
}

func TestWave21LiveFlightStepsAcrossFramesAndControlsWired(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	// Static idle frame should not demand continuous redraws.
	if sh.needsContinuousRedraw() {
		t.Fatal("expected needsContinuousRedraw() == false while idle")
	}

	// Wire throttle & FBW modes to real controller state.
	sh.actions["flight_set_throttle"](stk.Event{Action: "flight_set_throttle", Value: float32(90)})
	if math.Abs(ctrl.PropPLA-0.90) > 1e-6 || math.Abs(ctrl.LiveFly.Input.Throttle-0.90) > 1e-6 {
		t.Fatalf("flight_set_throttle(90): PropPLA=%.2f LiveFly.Throttle=%.2f, want 0.90", ctrl.PropPLA, ctrl.LiveFly.Input.Throttle)
	}

	sh.actions["set_fbw_mode"](stk.Event{Action: "set_fbw_mode", Index: 1})
	if got := ctrl.Store.Snapshot().FCS.Architecture; got != "mechanical" {
		t.Fatalf("set_fbw_mode(1/Direct) FCS.Architecture = %q, want mechanical", got)
	}
	sh.actions["set_fbw_mode"](stk.Event{Action: "set_fbw_mode", Index: 2})
	if got := ctrl.Store.Snapshot().FCS.Architecture; got != "fbw_cas" {
		t.Fatalf("set_fbw_mode(2/Autotrim) FCS.Architecture = %q, want fbw_cas", got)
	}
	sh.actions["set_fbw_mode"](stk.Event{Action: "set_fbw_mode", Index: 0})
	if got := ctrl.Store.Snapshot().FCS.Architecture; got != "fbw_ndi" {
		t.Fatalf("set_fbw_mode(0/Normal) FCS.Architecture = %q, want fbw_ndi", got)
	}

	// Activate 6-DOF flight and step multiple frames.
	sh.actions["flight_toggle_play"](stk.Event{Action: "flight_toggle_play"})
	if !ctrl.LiveFlyActive {
		t.Fatal("expected LiveFlyActive=true after flight_toggle_play")
	}
	if !sh.needsContinuousRedraw() {
		t.Fatal("expected needsContinuousRedraw() == true while LiveFlyActive")
	}

	t0 := ctrl.LiveFlightTelemetrySnapshot().SimTimeS
	for i := 0; i < 6; i++ {
		time.Sleep(5 * time.Millisecond)
		sh.App().StepFrame(1440, 900, 1.0)
	}
	t1 := ctrl.LiveFlightTelemetrySnapshot().SimTimeS
	if t1 <= t0 {
		t.Fatalf("expected 6-DOF SimTimeS to advance across frames (before=%.4f after=%.4f)", t0, t1)
	}

	// Pause flight and confirm idle redraw stops.
	sh.actions["flight_toggle_play"](stk.Event{Action: "flight_toggle_play"})
	if ctrl.LiveFlyActive {
		t.Fatal("expected LiveFlyActive=false after second flight_toggle_play")
	}
	if sh.needsContinuousRedraw() {
		t.Fatal("expected needsContinuousRedraw() == false after pausing flight")
	}
}

func TestWave21OptimizeObjectiveEnumMapping(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	cases := []struct {
		idx  int
		want evo.ObjectivePreset
	}{
		{0, evo.ObjectiveBalanced},
		{1, evo.ObjectiveMaxRange},
		{2, evo.ObjectiveLightWeight},
	}
	for _, tc := range cases {
		sh.actions["set_opt_objective"](stk.Event{Action: "set_opt_objective", Index: tc.idx})
		if got := ctrl.EvoSnapshot().Objective; got != tc.want {
			t.Fatalf("set_opt_objective(index=%d) = %q, want %q", tc.idx, got, tc.want)
		}
	}
}

func TestWave21CommitGizmoHardwareAndNacellePersistAndUndo(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	// 1. Hardware Move + Rotate persistence and Undo.
	it, err := ctrl.AddHardwareFromCatalog("payload_pod_standard")
	if err != nil || it == nil {
		t.Fatalf("AddHardwareFromCatalog: %v", err)
	}
	hwID := it.ID
	origPos := it.PositionCAD
	origRot := it.RotationDeg

	ctrl.SetMultiSelection(nil, []string{hwID}, false, true)
	if !sh.commitGizmoTransform("move", 0, 1.25) {
		t.Fatal("expected commitGizmoTransform(move) on hardware to return true")
	}
	findHW := func() (posX, rotZ float64, ok bool) {
		hw := ctrl.ActiveHardwareSnapshot()
		if hw == nil {
			return 0, 0, false
		}
		for _, item := range hw.Items {
			if item.ID == hwID {
				return item.PositionCAD.X, item.RotationDeg.Z, true
			}
		}
		return 0, 0, false
	}
	movedX, _, ok := findHW()
	if !ok || math.Abs(movedX-(origPos.X+1.25)) > 1e-4 {
		t.Fatalf("hardware PositionCAD.X after move = %.4f (ok=%v), want %.4f", movedX, ok, origPos.X+1.25)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(hw move): %v", err)
	}
	undoneX, _, ok := findHW()
	if !ok || math.Abs(undoneX-origPos.X) > 1e-4 {
		t.Fatalf("hardware PositionCAD.X after undo = %.4f, want %.4f", undoneX, origPos.X)
	}

	if !sh.commitGizmoTransform("rotate", 2, 18.0) {
		t.Fatal("expected commitGizmoTransform(rotate) on hardware to return true")
	}
	_, rotZ, ok := findHW()
	if !ok || math.Abs(rotZ-(origRot.Z+18.0)) > 1e-4 {
		t.Fatalf("hardware RotationDeg.Z after rotate = %.4f, want %.4f", rotZ, origRot.Z+18.0)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(hw rotate): %v", err)
	}

	// 2. Nacelle Move + Scale persistence and Undo.
	sh.actions["tools_add_nacelle"](stk.Event{Action: "tools_add_nacelle"})
	snap := ctrl.Store.Snapshot()
	if len(snap.Geometry.Nacelles) == 0 {
		t.Fatal("expected at least 1 nacelle after tools_add_nacelle")
	}
	nacIdx := len(snap.Geometry.Nacelles) - 1
	nacCompID := uint32(len(snap.Geometry.Fuselages) + len(snap.Geometry.Wings) + nacIdx + 1)
	origNacY := snap.Geometry.Nacelles[nacIdx].OriginCAD.Y
	origNacLen := snap.Geometry.Nacelles[nacIdx].Length

	ctrl.SetMultiSelection([]uint32{nacCompID}, nil, false, true)
	if !sh.commitGizmoTransform("move", 1, 0.75) {
		t.Fatal("expected commitGizmoTransform(move) on nacelle to return true")
	}
	if got := ctrl.Store.Snapshot().Geometry.Nacelles[nacIdx].OriginCAD.Y; math.Abs(got-(origNacY+0.75)) > 1e-4 {
		t.Fatalf("nacelle OriginCAD.Y after move = %.4f, want %.4f", got, origNacY+0.75)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(nacelle move): %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Nacelles[nacIdx].OriginCAD.Y; math.Abs(got-origNacY) > 1e-4 {
		t.Fatalf("nacelle OriginCAD.Y after undo = %.4f, want %.4f", got, origNacY)
	}

	if !sh.commitGizmoTransform("scale", 0, 0.5) {
		t.Fatal("expected commitGizmoTransform(scale) on nacelle to return true")
	}
	if got := ctrl.Store.Snapshot().Geometry.Nacelles[nacIdx].Length; math.Abs(got-origNacLen*1.5) > 1e-4 {
		t.Fatalf("nacelle Length after scale = %.4f, want %.4f", got, origNacLen*1.5)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(nacelle scale): %v", err)
	}
}

func TestWave21AsyncSTEPExportAndPaintSwatchRaceFree(t *testing.T) {
	_, sh := newHeadlessTestShell(t)

	sh.actions["export_step"](stk.Event{Action: "export_step"})
	for i := 0; i < 10; i++ {
		sh.actions["swatch_orange"](stk.Event{Action: "swatch_orange"})
		sh.syncState()
		time.Sleep(2 * time.Millisecond)
	}
}

func TestWave21IntegratedEscapeMidGizmoDragAndHardwareDragRelease(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	// 1. Add hardware item, select it, activate Move gizmo.
	it, err := ctrl.AddHardwareFromCatalog("payload_pod_standard")
	if err != nil || it == nil {
		t.Fatalf("AddHardwareFromCatalog: %v", err)
	}
	hwID := it.ID
	origPos := it.PositionCAD

	ctrl.SetMultiSelection(nil, []string{hwID}, false, true)
	sh.actions["tool_move"](stk.Event{Action: "tool_move"})
	sh.App().StepFrame(1440, 900, 1.0)

	projectAxisPts := func() (hx, hy, ex, ey float64) {
		sh.vp.mu.Lock()
		defer sh.vp.mu.Unlock()
		origin := origPos
		axisLen := 1.5
		if sc := ctrl.Scene(); sc != nil && sc.Gizmo != nil && sc.Gizmo.Visible {
			origin = sc.Gizmo.Origin
			if sc.Gizmo.Scale > 0 {
				axisLen = sc.Gizmo.Scale
			}
		}
		var okH, okE bool
		hx, hy, okH = sh.vp.projectWorldLocked(origin.Add(math3d.Vec3{X: axisLen * 0.5}), 1440, 900)
		ex, ey, okE = sh.vp.projectWorldLocked(origin.Add(math3d.Vec3{X: axisLen * 1.2}), 1440, 900)
		if !okH || !okE {
			t.Fatal("failed to project hardware Move gizmo X axis onto viewport")
		}
		return hx, hy, ex, ey
	}

	// 2. Press + drag Move gizmo, then hit Escape mid-drag: must cancel drag & keep hardware selection!
	hx, hy, ex, ey := projectAxisPts()
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: float32(hx), Y: float32(hy), PhysW: 1440, PhysH: 900, PxPerDp: 1, Buttons: stk.ButtonPrimary})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerDrag, X: float32(ex), Y: float32(ey), PhysW: 1440, PhysH: 900, PxPerDp: 1, Buttons: stk.ButtonPrimary})
	sh.App().StepFrame(1440, 900, 1.0)

	sh.App().InjectKey(stk.KeyEvent{Name: "Escape", Pressed: true})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: float32(ex), Y: float32(ey), PhysW: 1440, PhysH: 900, PxPerDp: 1})
	sh.App().StepFrame(1440, 900, 1.0)

	if !ctrl.IsHardwareSelected(hwID) {
		t.Fatalf("expected Escape mid-gizmo-drag to preserve hardware selection %q", hwID)
	}
	findHWPos := func() math3d.Vec3 {
		hw := ctrl.ActiveHardwareSnapshot()
		if hw != nil {
			for _, item := range hw.Items {
				if item.ID == hwID {
					return item.PositionCAD
				}
			}
		}
		t.Fatalf("hardware %q not found", hwID)
		return math3d.Vec3{}
	}
	if got := findHWPos(); math.Abs(got.X-origPos.X) > 1e-4 {
		t.Fatalf("expected Escape mid-gizmo-drag not to commit move (got X=%.4f, want %.4f)", got.X, origPos.X)
	}

	// 3. Full Move gizmo drag-to-release on hardware persists PositionCAD.X and is undoable.
	hx, hy, ex, ey = projectAxisPts()
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: float32(hx), Y: float32(hy), PhysW: 1440, PhysH: 900, PxPerDp: 1, Buttons: stk.ButtonPrimary})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerDrag, X: float32(ex), Y: float32(ey), PhysW: 1440, PhysH: 900, PxPerDp: 1, Buttons: stk.ButtonPrimary})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: float32(ex), Y: float32(ey), PhysW: 1440, PhysH: 900, PxPerDp: 1})
	sh.App().StepFrame(1440, 900, 1.0)

	movedPos := findHWPos()
	if math.Abs(movedPos.X-origPos.X) < 1e-3 {
		t.Fatalf("expected hardware Move gizmo drag-to-release to persist PositionCAD.X (before=%.4f after=%.4f)", origPos.X, movedPos.X)
	}

	sh.App().InjectKey(stk.KeyEvent{Name: "Z", Pressed: true, Modifiers: stk.ModCtrl})
	sh.App().StepFrame(1440, 900, 1.0)
	if undonePos := findHWPos(); math.Abs(undonePos.X-origPos.X) > 1e-4 {
		t.Fatalf("expected Ctrl+Z to undo hardware Move gizmo commit (got=%.4f want=%.4f)", undonePos.X, origPos.X)
	}
}
