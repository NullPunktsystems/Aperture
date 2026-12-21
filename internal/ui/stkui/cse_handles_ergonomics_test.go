package stkui

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestCSEPresets_TopStrip_SharpnessVisibility_Live3DMesh_AndSingleStepUndo(t *testing.T) {
	sh, ctrl, acts := newTestShellForCSE(t)
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
	sh.syncState()

	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	acts["cse_open"](stk.Event{})
	midSta := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections) / 2
	ctrl.SetActiveStation(midSta)
	sh.syncCSEAndShapeState()

	stateBool := func(k string) bool {
		v, _ := sh.proj.State()[k].(bool)
		return v
	}

	// Verify preset order and single-step Undo + sharpness visibility per preset.
	cases := []struct {
		action         string
		wantShape      string
		wantActiveKey  string
		wantSharpShown bool
	}{
		{"cse_preset_chine", "chine", "csePresetChine", false},
		{"cse_preset_super", "superellipse", "csePresetSuper", true},
		{"cse_preset_square", "superellipse", "csePresetSquare", false},
		{"cse_preset_ellipse", "ellipse", "csePresetEllipse", false},
	}

	for _, tc := range cases {
		beforeSec := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta]
		beforeVer := ctrl.GeomVersion()

		acts[tc.action](stk.Event{})

		afterSec := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta]
		if afterSec.Shape != tc.wantShape || len(afterSec.ContourYZ) < 3 {
			t.Fatalf("%s: got shape=%q pts=%d, want shape=%q", tc.action, afterSec.Shape, len(afterSec.ContourYZ), tc.wantShape)
		}
		if ctrl.GeomVersion() == beforeVer {
			t.Fatalf("%s: expected 3D mesh GeomVersion to advance on preset click", tc.action)
		}
		if !stateBool(tc.wantActiveKey) {
			t.Fatalf("%s: expected state[%q]=true", tc.action, tc.wantActiveKey)
		}
		if gotSharp := stateBool("cseShowSharpness"); gotSharp != tc.wantSharpShown {
			t.Fatalf("%s: cseShowSharpness=%v, want %v", tc.action, gotSharp, tc.wantSharpShown)
		}

		// 1-step Undo must revert the preset cleanly.
		if err := ctrl.UndoAny(); err != nil {
			t.Fatalf("%s: UndoAny() failed: %v", tc.action, err)
		}
		sh.syncCSEAndShapeState()
		reverted := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta]
		if reverted.Shape != beforeSec.Shape {
			t.Fatalf("%s: UndoAny() reverted shape to %q, want %q", tc.action, reverted.Shape, beforeSec.Shape)
		}

		// Re-apply so next transition starts from this preset.
		acts[tc.action](stk.Event{})
	}

	// Dragging Sharpness while Super is active must keep Super & Sharpness visible even at exp=6.0.
	acts["cse_preset_super"](stk.Event{})
	if !stateBool("cseShowSharpness") {
		t.Fatal("expected cseShowSharpness=true after clicking Super")
	}
	// norm = (6.0-1.0)/7.0 * 1000 = 714.285...
	acts["cse_slider_sharpness"](stk.Event{Value: 714.285714})
	if !stateBool("csePresetSuper") || !stateBool("cseShowSharpness") {
		t.Fatal("expected Super and Sharpness slider to remain visible when dragging sharpness to 6.0")
	}
	// Clicking Square hides Sharpness again.
	acts["cse_preset_square"](stk.Event{})
	if stateBool("cseShowSharpness") || !stateBool("csePresetSquare") {
		t.Fatal("expected Square to activate csePresetSquare and hide cseShowSharpness")
	}
}

func TestFuselagePerimeterHandles3D_WidthTopBot_ClampAndLiveReadout(t *testing.T) {
	sh, ctrl, acts := newTestShellForCSE(t)
	const physW, physH = 640, 400

	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	acts["shape_toggle_fuselage"](stk.Event{})
	ctrl.RebuildScene()
	sh.vp.FitSelectedOrScene(physW, physH)

	midSta := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections) / 2
	ctrl.SetActiveStation(midSta)
	sh.vp.render(physW, physH, true)

	// Verify all three perimeter handles exist with hitRadius >= 15px.
	sh.vp.mu.Lock()
	handles := sh.vp.collectFuselageShapeHandlesLocked(physW, physH)
	sh.vp.mu.Unlock()
	seenPerim := map[shapeHandleKind]bool{}
	for _, h := range handles {
		if h.kind == shapeHandleFusWidth || h.kind == shapeHandleFusHeightTop || h.kind == shapeHandleFusHeightBot {
			seenPerim[h.kind] = true
			if h.hitRadius < 15.0 {
				t.Fatalf("perimeter handle kind=%d hitRadius=%.1f < 15px", h.kind, h.hitRadius)
			}
		}
	}
	for _, k := range []shapeHandleKind{shapeHandleFusWidth, shapeHandleFusHeightTop, shapeHandleFusHeightBot} {
		if !seenPerim[k] {
			t.Fatalf("missing active-station perimeter handle kind=%d", k)
		}
	}

	// Helper: hover -> press -> drag (capture live readout + render overlay) -> release.
	dragWithReadout := func(kind shapeHandleKind, dx, dy float32) string {
		hx, hy := findShapeHandleScreenPos(t, sh.vp, kind, midSta, "", physW, physH)
		// Hover highlight check.
		sh.vp.onPointer(nil, stk.PointerEvent{
			Kind: stk.PointerMove, X: hx, Y: hy, PhysW: physW, PhysH: physH,
		})
		sh.vp.mu.Lock()
		hovKind := sh.vp.hoverShape.kind
		sh.vp.mu.Unlock()
		if hovKind != kind {
			t.Fatalf("expected hoverShape.kind=%d on handle hover, got %d", kind, hovKind)
		}
		sh.vp.render(physW, physH, true)

		sh.vp.onPointer(nil, stk.PointerEvent{
			Kind: stk.PointerPress, Buttons: stk.ButtonPrimary, X: hx, Y: hy, PhysW: physW, PhysH: physH,
		})
		sh.vp.onPointer(nil, stk.PointerEvent{
			Kind: stk.PointerDrag, Buttons: stk.ButtonPrimary, X: hx + dx, Y: hy + dy, PhysW: physW, PhysH: physH,
		})
		readout := sh.vp.ShapeDragReadout()
		sh.vp.render(physW, physH, true)
		sh.vp.onPointer(nil, stk.PointerEvent{
			Kind: stk.PointerRelease, Buttons: stk.ButtonPrimary, X: hx + dx, Y: hy + dy, PhysW: physW, PhysH: physH,
		})
		if after := sh.vp.ShapeDragReadout(); after != "" {
			t.Fatalf("expected ShapeDragReadout cleared on release, got %q", after)
		}
		return readout
	}

	// 1. +Y Width drag + live readout + 1-step Undo.
	origW := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Width
	wReadout := dragWithReadout(shapeHandleFusWidth, 40, -8)
	if !strings.HasPrefix(wReadout, "W ") || !strings.HasSuffix(wReadout, "m") {
		t.Fatalf("expected live width readout 'W <val>m', got %q", wReadout)
	}
	if w := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Width; math.Abs(w-origW) < 1e-4 {
		t.Fatalf("expected +Y width drag to update width: orig=%.4f after=%.4f", origW, w)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny (+Y width): %v", err)
	}

	// 2. +Z Top height drag + live readout + 1-step Undo.
	origH := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Height
	topReadout := dragWithReadout(shapeHandleFusHeightTop, 0, -36)
	if !strings.HasPrefix(topReadout, "Top ") || !strings.HasSuffix(topReadout, "m") {
		t.Fatalf("expected live top readout 'Top <val>m', got %q", topReadout)
	}
	if h := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Height; math.Abs(h-origH) < 1e-4 {
		t.Fatalf("expected +Z top drag to update height: orig=%.4f after=%.4f", origH, h)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny (+Z top): %v", err)
	}

	// 3. -Z Bottom height drag + live readout + 1-step Undo.
	botReadout := dragWithReadout(shapeHandleFusHeightBot, 0, 36)
	if !strings.HasPrefix(botReadout, "Bot ") || !strings.HasSuffix(botReadout, "m") {
		t.Fatalf("expected live bottom readout 'Bot <val>m', got %q", botReadout)
	}
	if h := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Height; math.Abs(h-origH) < 1e-4 {
		t.Fatalf("expected -Z bottom drag to update height: orig=%.4f after=%.4f", origH, h)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny (-Z bottom): %v", err)
	}

	// 4. Extreme inward drags enforce >= 0.002 m clamp on Width, Top, and Bottom.
	dragWithReadout(shapeHandleFusWidth, -2000, 2000)
	if w := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Width; w < uiapp.MinFuselageStationDimM-1e-9 {
		t.Fatalf("expected width >= %.4fm after extreme inward drag, got %.6f", uiapp.MinFuselageStationDimM, w)
	}
	_ = ctrl.UndoAny()

	dragWithReadout(shapeHandleFusHeightTop, 0, 2000)
	if h := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Height; h < uiapp.MinFuselageStationDimM-1e-9 {
		t.Fatalf("expected height >= %.4fm after extreme inward +Z top drag, got %.6f", uiapp.MinFuselageStationDimM, h)
	}
	_ = ctrl.UndoAny()

	dragWithReadout(shapeHandleFusHeightBot, 0, -2000)
	if h := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Height; h < uiapp.MinFuselageStationDimM-1e-9 {
		t.Fatalf("expected height >= %.4fm after extreme inward -Z bottom drag, got %.6f", uiapp.MinFuselageStationDimM, h)
	}
}

func TestStrictModeSeparation_GizmoHiddenInCSEAndShapeMode_EscapeChain(t *testing.T) {
	sh, ctrl, acts := newTestShellForCSE(t)
	const physW, physH = 640, 400

	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	ctrl.ActiveTool = "move"
	sh.activeTool = "move"
	ctrl.RebuildScene()
	sh.vp.render(physW, physH, true)

	// Record a projected point on the X gizmo axis while gizmo is visible.
	sh.vp.mu.Lock()
	origin, axisLen, hasOrigin := sh.vp.resolveGizmoLocked(ctrl.Scene())
	if !hasOrigin {
		sh.vp.mu.Unlock()
		t.Fatal("expected valid gizmo origin before entering exclusive mode")
	}
	gx, gy, okProj := sh.vp.projectWorldLocked(origin.Add(gizmoAxes[0].dir.Scale(axisLen*0.5)), physW, physH)
	sh.vp.mu.Unlock()
	if !okProj {
		t.Fatal("failed to project gizmo X axis point")
	}

	assertGizmoStrictlySuppressed := func(label string) {
		t.Helper()
		if !sh.vp.IsCSEShapeExclusiveActive() {
			t.Fatalf("%s: expected IsCSEShapeExclusiveActive() == true", label)
		}
		if ctrl.GizmoOverlayVisible() {
			t.Fatalf("%s: expected GizmoOverlayVisible() == false", label)
		}
		sh.vp.mu.Lock()
		_, _, hit := sh.vp.hitTestGizmoLocked(float32(gx), float32(gy), physW, physH)
		// Direct drawGizmoOverlayLocked must also be a strict no-op in exclusive mode.
		blank := image.NewRGBA(image.Rect(0, 0, 64, 64))
		sh.vp.drawGizmoOverlayLocked(blank, origin, axisLen, "move", 0, 64, 64)
		sh.vp.mu.Unlock()
		if hit {
			t.Fatalf("%s: expected hitTestGizmoLocked == false", label)
		}
		for i := 0; i < len(blank.Pix); i += 4 {
			if blank.Pix[i] != 0 || blank.Pix[i+1] != 0 || blank.Pix[i+2] != 0 || blank.Pix[i+3] != 0 {
				t.Fatalf("%s: drawGizmoOverlayLocked painted pixels while exclusive mode active", label)
			}
		}
	}

	// 1. 3D Fuselage Shape Mode suppresses gizmo rendering & hit-testing.
	acts["shape_toggle_fuselage"](stk.Event{})
	assertGizmoStrictlySuppressed("3D Fuselage Shape Mode")

	// 2. 2D CSE suppresses gizmo rendering & hit-testing.
	acts["cse_open"](stk.Event{})
	assertGizmoStrictlySuppressed("2D CSE")

	// 3. Step Esc cleanly: 2D CSE -> 3D Shape Mode -> normal gizmo state, preserving selection and clearing preview.
	ctrl.SetFuselageShapeMode(true)
	ctrl.SetLoopEditorOpen(true)
	if cp, err := ctrl.Store.Snapshot().Clone(); err == nil && cp != nil {
		ctrl.SetPreviewModel(cp)
	}

	// First Esc: closes 2D CSE only, keeps 3D Shape Mode & selection, clears stale preview.
	sh.handleKey(nil, stk.KeyEvent{Name: "Escape", Pressed: true})
	if ctrl.ShowLoopEditor {
		t.Fatal("first Esc did not close 2D CSE")
	}
	if !ctrl.FuselageHandlesVisible() {
		t.Fatal("first Esc unexpectedly exited 3D Shape Mode while closing 2D CSE")
	}
	if ctrl.SelectedFuselageIndex() != 0 {
		t.Fatalf("first Esc dropped fuselage selection: got %d", ctrl.SelectedFuselageIndex())
	}
	if ctrl.HasPreviewModel() {
		t.Fatal("first Esc left stale preview model behind")
	}

	// Second Esc: exits 3D Shape Mode, preserves selection, restores normal gizmo visibility.
	sh.handleKey(nil, stk.KeyEvent{Name: "Escape", Pressed: true})
	if ctrl.FuselageHandlesVisible() {
		t.Fatal("second Esc did not exit 3D Shape Mode")
	}
	if ctrl.SelectedFuselageIndex() != 0 {
		t.Fatalf("second Esc dropped fuselage selection: got %d", ctrl.SelectedFuselageIndex())
	}
	if !ctrl.GizmoOverlayVisible() || sh.vp.IsCSEShapeExclusiveActive() {
		t.Fatal("second Esc did not restore normal Transform Gizmo state")
	}
}

func TestCSE_ExplorerMutualExclusion_AndLayoutInvariantsWithSuperSharpness(t *testing.T) {
	ctrl, sh := newShapedLayoutTestShell(t)
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
	ctrl.ShowLeftDock = true
	ctrl.ShowRightDock = true
	sh.syncState()

	if showExp, _ := sh.proj.State()["showExplorer"].(bool); !showExp {
		t.Fatal("expected Explorer visible before opening 2D CSE")
	}

	// Opening 2D CSE must immediately hide Explorer (mutual exclusion).
	sh.actions["fus_open_cse"](stk.Event{Action: "fus_open_cse"})
	if showCSE, _ := sh.proj.State()["showCSE"].(bool); !showCSE {
		t.Fatal("expected showCSE == true after fus_open_cse")
	}
	if showExp, _ := sh.proj.State()["showExplorer"].(bool); showExp {
		t.Fatal("expected showExplorer == false while 2D CSE is open")
	}

	sizes := []struct {
		name string
		w, h int
	}{
		{"1280x720", 1280, 720},
		{"1920x1080", 1920, 1080},
		{"2522x1357", 2522, 1357},
	}

	// Check layout invariants with Sharpness HIDDEN (Ellipse) and VISIBLE (Super).
	for _, preset := range []struct {
		name           string
		action         string
		wantSharpShown bool
	}{
		{"CSE_Ellipse_SharpnessHidden", "cse_preset_ellipse", false},
		{"CSE_Super_SharpnessVisible", "cse_preset_super", true},
	} {
		t.Run(preset.name, func(t *testing.T) {
			sh.actions[preset.action](stk.Event{Action: preset.action})
			if got, _ := sh.proj.State()["cseShowSharpness"].(bool); got != preset.wantSharpShown {
				t.Fatalf("cseShowSharpness=%v, want %v", got, preset.wantSharpShown)
			}
			for _, sz := range sizes {
				snap := sh.App().StepFrameSnapshot(sz.w, sz.h, 1.0)
				if snap == nil || len(snap.Nodes) == 0 {
					t.Fatalf("StepFrameSnapshot(%d,%d) returned empty snapshot", sz.w, sz.h)
				}
				if vs := CheckLayoutInvariants(snap); len(vs) > 0 {
					t.Errorf("layout invariant violations (%d) at %s (%s):\n%s",
						len(vs), sz.name, preset.name, formatViolations(vs))
				}
			}
		})
	}

	// Even if Explorer is toggled while 2D CSE is open, mutual exclusion keeps Explorer hidden.
	sh.actions["toggle_explorer"](stk.Event{Action: "toggle_explorer"})
	sh.syncState()
	if showExp, _ := sh.proj.State()["showExplorer"].(bool); showExp {
		t.Fatal("expected showExplorer to remain false while 2D CSE is open even after toggle_explorer")
	}

	// Closing 2D CSE restores Explorer visibility cleanly when ShowLeftDock is true.
	sh.actions["cse_close"](stk.Event{Action: "cse_close"})
	if showExp, _ := sh.proj.State()["showExplorer"].(bool); !showExp {
		t.Fatal("expected showExplorer restored to true after closing 2D CSE")
	}

	// Smoke check drawOverlayTag clamping on a small buffer.
	img := image.NewRGBA(image.Rect(0, 0, 80, 32))
	drawOverlayTag(img, 70, 26, "W 0.420m", color.RGBA{22, 24, 26, 255}, color.RGBA{232, 111, 58, 255}, color.RGBA{242, 244, 247, 255})
	_ = model.FuselageCapRound
}
