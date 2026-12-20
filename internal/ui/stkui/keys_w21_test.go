package stkui

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func injectKeyStep(sh *Shell, ev stk.KeyEvent) {
	sh.App().InjectKey(ev)
	sh.App().StepFrame(1440, 900, 1.0)
}

func TestWave21DeleteAndBackspaceVariantsAndTextFocusGuard(t *testing.T) {
	variants := []struct {
		label string
		name  string
	}{
		{label: "Delete", name: "Delete"},
		{label: "Del", name: "Del"},
		{label: "UnicodeDeleteForward", name: "\u2326"}, // ⌦
		{label: "Backspace", name: "Backspace"},
		{label: "UnicodeDeleteBackward", name: "\u232b"}, // ⌫
	}

	for _, tc := range variants {
		t.Run(tc.label, func(t *testing.T) {
			ctrl, sh := newHeadlessTestShell(t)
			snap0 := ctrl.Store.Snapshot()
			if snap0 == nil || len(snap0.Geometry.Wings) == 0 {
				t.Fatal("expected default aircraft with wings")
			}
			// Add a fresh wing so deleting it always leaves valid geometry.
			ctrl.AddNeutralWingPrimitive()
			snapBefore := ctrl.Store.Snapshot()
			wingsBefore := len(snapBefore.Geometry.Wings)
			wingCompID := uint32(len(snapBefore.Geometry.Fuselages) + wingsBefore)
			ctrl.SetMultiSelection([]uint32{wingCompID}, nil, false, true)
			sh.syncState()
			sh.App().StepFrame(1440, 900, 1.0)

			// 1. While Inspector numeric input is focused, Del/Backspace MUST NOT delete 3D part.
			sh.openNumericPrompt("span", "Wing Span", "10.0")
			sh.syncState()
			sh.App().StepFrame(1440, 900, 1.0)

			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if got := len(ctrl.Store.Snapshot().Geometry.Wings); got != wingsBefore {
				t.Fatalf("%s deleted 3D part while numeric input focused (wings %d -> %d)", tc.label, wingsBefore, got)
			}

			// 2. While Feature Tree rename input is focused, Del/Backspace MUST NOT delete 3D part.
			sh.blurActiveTextInput()
			ist := sh.inspectorState()
			ist.mu.Lock()
			ist.renameActive = true
			ist.renameDraft = "Main Wing"
			ist.mu.Unlock()
			sh.syncState()
			sh.App().StepFrame(1440, 900, 1.0)

			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if got := len(ctrl.Store.Snapshot().Geometry.Wings); got != wingsBefore {
				t.Fatalf("%s deleted 3D part while tree rename focused (wings %d -> %d)", tc.label, wingsBefore, got)
			}

			// 3. While a modal with text input (Cmd Palette / Save As) is open, MUST NOT delete.
			sh.blurActiveTextInput()
			sh.showCmdPalette = true
			sh.syncState()
			sh.App().StepFrame(1440, 900, 1.0)

			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if got := len(ctrl.Store.Snapshot().Geometry.Wings); got != wingsBefore {
				t.Fatalf("%s deleted 3D part while Cmd Palette open (wings %d -> %d)", tc.label, wingsBefore, got)
			}

			// 4. Close modal & blur inputs -> viewport is active; Del/Backspace MUST delete selected 3D part!
			sh.showCmdPalette = false
			sh.syncState()
			sh.App().StepFrame(1440, 900, 1.0)

			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if got := len(ctrl.Store.Snapshot().Geometry.Wings); got != wingsBefore-1 {
				t.Fatalf("%s failed to delete selected 3D part when viewport active (wings=%d, want %d)", tc.label, got, wingsBefore-1)
			}
		})
	}
}

func TestWave21EscapeSevenStepPriorityChain(t *testing.T) {
	escVariants := []struct {
		label string
		name  string
	}{
		{label: "Escape", name: "Escape"},
		{label: "Esc", name: "Esc"},
		{label: "UnicodeEscape", name: "\u238b"}, // ⎋
	}

	for _, tc := range escVariants {
		t.Run(tc.label, func(t *testing.T) {
			ctrl, sh := newHeadlessTestShell(t)
			snap := ctrl.Store.Snapshot()
			if snap == nil || len(snap.Geometry.Fuselages) == 0 {
				t.Fatal("expected default aircraft with fuselage")
			}

			// Select fuselage (compID 1) and sync selection before arming every stage of the 7-step chain.
			ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
			sh.syncState()
			sh.activeTool = "move"
			ctrl.SetGizmoTool("move")
			ctrl.SliceActive = true
			ctrl.SetFuselageShapeMode(true)
			ctrl.SetLoopEditorOpen(true)
			sh.vp.mu.Lock()
			sh.vp.gizmoAxis = 0
			sh.vp.gizmoMode = "move"
			sh.vp.mu.Unlock()
			sh.openNumericPrompt("fus_len", "Fuselage Length", "8.0")
			sh.syncState()
			sh.App().StepFrame(1440, 900, 1.0)
			if !sh.isInspectorOrTreeTextFocused() {
				t.Fatalf("%s setup: expected numeric input to be focused", tc.label)
			}

			isGizmoDragging := func() bool {
				sh.vp.mu.Lock()
				defer sh.vp.mu.Unlock()
				return sh.vp.gizmoAxis >= 0
			}

			// Step 1: Blur active text input (keeps gizmo drag, CSE, shape mode, section, tool, selection).
			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if sh.isInspectorOrTreeTextFocused() {
				t.Fatalf("%s step 1: expected active text input to blur", tc.label)
			}
			if !isGizmoDragging() || !ctrl.ShowLoopEditor || !ctrl.FuselageHandlesVisible() || !ctrl.SliceActive || sh.activeTool != "move" || ctrl.SelectionCount() == 0 {
				t.Fatalf("%s step 1: blurred text input must not disturb downstream states", tc.label)
			}

			// Step 2: Open context menu -> Esc closes context menu only.
			sh.showCtxMenu = true
			sh.syncState()
			sh.App().StepFrame(1440, 900, 1.0)

			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if sh.showCtxMenu {
				t.Fatalf("%s step 2: expected context menu to close", tc.label)
			}
			if !isGizmoDragging() || !ctrl.ShowLoopEditor || !ctrl.FuselageHandlesVisible() || !ctrl.SliceActive || sh.activeTool != "move" || ctrl.SelectionCount() == 0 {
				t.Fatalf("%s step 2: closing context menu must not disturb downstream states", tc.label)
			}

			// Step 3: Cancel active gizmo drag (keeps CSE, shape mode, section, tool, selection).
			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if isGizmoDragging() {
				t.Fatalf("%s step 3: expected gizmo drag to cancel", tc.label)
			}
			if !ctrl.ShowLoopEditor || !ctrl.FuselageHandlesVisible() || !ctrl.SliceActive || sh.activeTool != "move" || ctrl.SelectionCount() == 0 {
				t.Fatalf("%s step 3: cancelling gizmo drag must not disturb downstream states", tc.label)
			}

			// Step 4: Exit 2D CSE (keeps 3D shape mode, section, tool, selection).
			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if ctrl.ShowLoopEditor {
				t.Fatalf("%s step 4: expected 2D CSE to close", tc.label)
			}
			if !ctrl.FuselageHandlesVisible() || !ctrl.SliceActive || sh.activeTool != "move" || ctrl.SelectionCount() == 0 {
				t.Fatalf("%s step 4: closing CSE must keep shape mode, section, tool, selection", tc.label)
			}

			// Step 5: Exit 3D Shape Mode (keeps section, tool, selection).
			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if ctrl.FuselageHandlesVisible() || ctrl.WingHandlesVisible() {
				t.Fatalf("%s step 5: expected 3D shape mode to exit", tc.label)
			}
			if !ctrl.SliceActive || sh.activeTool != "move" || ctrl.SelectionCount() == 0 {
				t.Fatalf("%s step 5: exiting shape mode must keep section, tool, selection", tc.label)
			}

			// Step 6: Exit active Measure / Section-Cut / Isolate mode (keeps tool "move" and selection).
			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if ctrl.SliceActive {
				t.Fatalf("%s step 6: expected section cut mode to exit", tc.label)
			}
			if sh.activeTool != "move" || ctrl.SelectionCount() == 0 {
				t.Fatalf("%s step 6: exiting section cut must keep move tool & selection (tool=%q sel=%d)", tc.label, sh.activeTool, ctrl.SelectionCount())
			}

			// Step 7a: Reset tool to Select (keeps 3D selection).
			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if sh.activeTool != "select" {
				t.Fatalf("%s step 7a: expected activeTool='select', got %q", tc.label, sh.activeTool)
			}
			if ctrl.SelectionCount() == 0 {
				t.Fatalf("%s step 7a: resetting tool to select must keep 3D selection", tc.label)
			}

			// Step 7b: Next Esc clears 3D selection.
			injectKeyStep(sh, stk.KeyEvent{Name: tc.name, Pressed: true})
			if ctrl.SelectionCount() != 0 {
				t.Fatalf("%s step 7b: expected 3D selection cleared, got %d", tc.label, ctrl.SelectionCount())
			}
		})
	}
}

func TestWave21EscapeExitsMeasureAndIsolateModes(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)

	// Measure mode exits on Esc without clearing selection.
	sh.actions["tool_measure"](stk.Event{Action: "tool_measure"})
	sh.syncState()
	sh.App().StepFrame(1440, 900, 1.0)
	if sh.activeTool != "measure" || !ctrl.Viewport.RulerActive {
		t.Fatalf("expected measure mode active (tool=%q ruler=%v)", sh.activeTool, ctrl.Viewport.RulerActive)
	}
	injectKeyStep(sh, stk.KeyEvent{Name: "\u238b", Pressed: true})
	if sh.activeTool != "select" || ctrl.Viewport.RulerActive {
		t.Fatalf("expected Esc to exit measure mode (tool=%q ruler=%v)", sh.activeTool, ctrl.Viewport.RulerActive)
	}
	if ctrl.SelectionCount() == 0 {
		t.Fatal("expected Esc exiting measure mode to keep selection")
	}

	// Isolate mode exits on Esc without clearing selection.
	ctrl.IsolateFeature(1, "", "Fuselage")
	sh.syncState()
	sh.App().StepFrame(1440, 900, 1.0)
	if !ctrl.IsFocusActive() {
		t.Fatal("expected IsolateFeature to activate focus isolation")
	}
	injectKeyStep(sh, stk.KeyEvent{Name: "\u238b", Pressed: true})
	if ctrl.IsFocusActive() {
		t.Fatal("expected Esc to exit isolate mode")
	}
	if ctrl.SelectionCount() == 0 {
		t.Fatal("expected Esc exiting isolate mode to keep selection")
	}
}

func TestWave21HomeAndShiftRResetCameraWithoutDistortion(t *testing.T) {
	cases := []struct {
		label string
		ev    stk.KeyEvent
	}{
		{label: "Home", ev: stk.KeyEvent{Name: "Home", Pressed: true}},
		{label: "UnicodeHome", ev: stk.KeyEvent{Name: "\u21f1", Pressed: true}}, // ⇱
		{label: "Shift+R", ev: stk.KeyEvent{Name: "R", Modifiers: stk.ModShift, Pressed: true}},
	}

	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			ctrl, sh := newHeadlessTestShell(t)
			// Perturb camera away from clean iso default.
			ctrl.Camera.YawRad = 2.4
			ctrl.Camera.PitchRad = -0.95
			ctrl.Camera.Distance = 95.0
			ctrl.Camera.Target = math3d.Vec3{X: 12, Y: -8, Z: 5}
			ctrl.MarkDirty(uiapp.DirtyCamera)
			sh.App().StepFrame(1440, 900, 1.0)

			injectKeyStep(sh, tc.ev)

			if math.Abs(ctrl.Camera.YawRad-2.4) < 1e-3 || math.Abs(ctrl.Camera.PitchRad-(-0.95)) < 1e-3 {
				t.Fatalf("%s did not reset camera orientation (yaw=%.3f pitch=%.3f)", tc.label, ctrl.Camera.YawRad, ctrl.Camera.PitchRad)
			}
			if ctrl.Camera.Distance >= 90.0 || ctrl.Camera.Distance <= 0 {
				t.Fatalf("%s did not refit camera distance (dist=%.3f)", tc.label, ctrl.Camera.Distance)
			}
			if sh.activeTool == "rotate" {
				t.Fatalf("%s must not activate rotate tool", tc.label)
			}
		})
	}

	// Plain 'R' must still activate Rotate tool without resetting camera.
	ctrl, sh := newHeadlessTestShell(t)
	ctrl.Camera.YawRad = 2.1
	sh.App().StepFrame(1440, 900, 1.0)
	injectKeyStep(sh, stk.KeyEvent{Name: "R", Pressed: true})
	if sh.activeTool != "rotate" {
		t.Fatalf("plain R should set activeTool='rotate', got %q", sh.activeTool)
	}
	if math.Abs(ctrl.Camera.YawRad-2.1) > 1e-6 {
		t.Fatalf("plain R should not reset camera yaw (got %.3f, want 2.1)", ctrl.Camera.YawRad)
	}
}

func TestWave21ContextMenuParityActionsAndView(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	// Verify embedded modals.stk includes both Edit Shape (Dbl-Click) and 2D Cross-Section.
	rawModals, err := ViewsFS.ReadFile("views/modals.stk")
	if err != nil {
		t.Fatalf("read embedded views/modals.stk: %v", err)
	}
	content := string(rawModals)
	for _, want := range []string{`on:click="ctx_edit_shape"`, `Edit Shape (Dbl-Click)`, `on:click="cse_open"`, `2D Cross-Section`} {
		if !strings.Contains(content, want) {
			t.Fatalf("views/modals.stk missing %q", want)
		}
	}

	// Select fuselage -> ctx_edit_shape enters Fuselage Shape Mode.
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	sh.showCtxMenu = true
	sh.actions["ctx_edit_shape"](stk.Event{Action: "ctx_edit_shape"})
	sh.syncState()
	if sh.showCtxMenu {
		t.Fatal("expected ctx_edit_shape to close context menu")
	}
	if !ctrl.FuselageHandlesVisible() {
		t.Fatal("expected ctx_edit_shape on selected fuselage to activate Fuselage Shape Mode")
	}

	// cse_open opens 2D CSE and exits shape mode cleanly.
	sh.actions["cse_open"](stk.Event{Action: "cse_open"})
	sh.syncState()
	if !ctrl.ShowLoopEditor {
		t.Fatal("expected cse_open to open 2D Cross-Section Editor")
	}
}

func TestWave21IntegratedCSEDispatchDeleteVertexAndCameraHUD(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	snap0 := ctrl.Store.Snapshot()
	if snap0 == nil || len(snap0.Geometry.Fuselages) == 0 {
		t.Fatal("expected default aircraft with fuselage")
	}
	fusCountBefore := len(snap0.Geometry.Fuselages)

	// 1. Open 2D CSE and step frame so <viewport id="cse"> renders via OnViewportRender dispatch.
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	sh.actions["cse_open"](stk.Event{Action: "cse_open"})
	sh.syncState()
	sh.App().StepFrame(1440, 900, 1.0)
	if !ctrl.ShowLoopEditor {
		t.Fatal("expected 2D CSE open")
	}
	frame := sh.renderCSECanvas(280, 240)
	if frame.Image == nil || frame.Image.Bounds().Dx() != 280 || frame.Image.Bounds().Dy() != 240 {
		t.Fatalf("expected CSE canvas viewport RGBA frame 280x240, got %+v", frame.Image)
	}

	// 2. Pressing Unicode Delete (⌦) while 2D CSE is open deletes a contour vertex, NOT the 3D fuselage!
	sh.actions["cse_preset_ellipse"](stk.Event{Action: "cse_preset_ellipse"})
	sh.syncState()
	sh.App().StepFrame(1440, 900, 1.0)
	_, sIdx, fusBefore := sh.activeCSEFuselageAndStation()
	vertsBefore := len(fusBefore.Sections[sIdx].ContourYZ)

	injectKeyStep(sh, stk.KeyEvent{Name: "\u2326", Pressed: true})
	_, sIdxAfter, fusAfter := sh.activeCSEFuselageAndStation()
	if gotFus := len(ctrl.Store.Snapshot().Geometry.Fuselages); gotFus != fusCountBefore {
		t.Fatalf("Delete in 2D CSE must NOT delete 3D fuselage (got %d, want %d)", gotFus, fusCountBefore)
	}
	if vertsBefore > 4 && len(fusAfter.Sections[sIdxAfter].ContourYZ) != vertsBefore-1 {
		t.Fatalf("expected Delete in 2D CSE to delete 1 contour vertex (got %d, want %d)", len(fusAfter.Sections[sIdxAfter].ContourYZ), vertsBefore-1)
	}

	// 3. Close CSE via Esc, corrupt camera state, toggle ortho, then press Home (⇱) -> clean PERSP ISO HUD!
	injectKeyStep(sh, stk.KeyEvent{Name: "\u238b", Pressed: true})
	if ctrl.ShowLoopEditor {
		t.Fatal("expected Esc to close 2D CSE")
	}
	sh.actions["cam_toggle_proj"](stk.Event{Action: "cam_toggle_proj"})
	sh.syncState()
	if got, _ := sh.proj.State()["camProjLabel"].(string); got != "ORTHO" {
		t.Fatalf("expected camProjLabel='ORTHO' after cam_toggle_proj, got %q", got)
	}
	ctrl.Camera.FOVDeg = math.NaN()
	ctrl.Camera.Distance = 99999
	injectKeyStep(sh, stk.KeyEvent{Name: "\u21f1", Pressed: true})
	if math.IsNaN(ctrl.Camera.FOVDeg) || ctrl.Camera.FOVDeg < 15 || ctrl.Camera.FOVDeg > 75 {
		t.Fatalf("expected Home to restore valid FOVDeg in [15,75], got %v", ctrl.Camera.FOVDeg)
	}
	if got, _ := sh.proj.State()["camProjLabel"].(string); got != "PERSP" {
		t.Fatalf("expected Home to restore camProjLabel='PERSP', got %q", got)
	}
	if got, _ := sh.proj.State()["camViewLabel"].(string); got != "ISO" {
		t.Fatalf("expected Home to restore camViewLabel='ISO', got %q", got)
	}
}
