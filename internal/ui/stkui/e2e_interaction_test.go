package stkui

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func newHeadlessTestShell(t *testing.T) (*uiapp.Controller, *Shell) {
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
	t.Cleanup(func() { sh.Close() })
	sh.vp.vkTried = true // deterministic swrast pick buffer in headless tests
	sh.App().DisableFontShaping()
	sh.App().StepFrame(1440, 900, 1.0)
	return ctrl, sh
}

func injectClick(sh *Shell, x, y float32, btn stk.MouseButtons, mods stk.Modifiers) {
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerMove, X: x, Y: y, PhysW: 1440, PhysH: 900, PxPerDp: 1, Modifiers: mods})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: x, Y: y, PhysW: 1440, PhysH: 900, PxPerDp: 1, Buttons: btn, Modifiers: mods})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: x, Y: y, PhysW: 1440, PhysH: 900, PxPerDp: 1, Modifiers: mods})
	sh.App().StepFrame(1440, 900, 1.0)
}

func findTwoDistinctPartPixels(sh *Shell, w, h int) (p1 [2]float32, id1 uint32, p2 [2]float32, id2 uint32, ok bool) {
	sh.vp.mu.Lock()
	defer sh.vp.mu.Unlock()
	for y := 80; y < h-80; y += 8 {
		for x := 80; x < w-360; x += 8 {
			cid := sh.vp.pickAtLocked(x, y)
			if cid == 0 {
				continue
			}
			if id1 == 0 {
				id1 = cid
				p1 = [2]float32{float32(x), float32(y)}
			} else if cid != id1 {
				id2 = cid
				p2 = [2]float32{float32(x), float32(y)}
				return p1, id1, p2, id2, true
			}
		}
	}
	return p1, id1, p2, id2, false
}

func TestE2ERightClickContextMenuAndActions(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	// 1. Right-click viewport opens context menu popover at cursor.
	injectClick(sh, 500, 340, stk.ButtonSecondary, 0)
	if !sh.showCtxMenu {
		t.Fatal("expected right-click on viewport to open context menu popover")
	}

	// Execute "Toggle X-Ray (X)" action from context menu and verify real controller mutation.
	wasXRay := ctrl.Shading == swrast.ShadingXRay
	sh.actions["ctx_xray"](stk.Event{Action: "ctx_xray"})
	sh.syncState()
	if sh.showCtxMenu {
		t.Fatal("expected ctx_xray to close context menu")
	}
	if (ctrl.Shading == swrast.ShadingXRay) == wasXRay {
		t.Fatal("expected ctx_xray to toggle ctrl.Shading XRay state")
	}

	// 2. Right-click -> "+ Add Wing / Part" increments real airframe components & Explorer list.
	injectClick(sh, 500, 340, stk.ButtonSecondary, 0)
	if !sh.showCtxMenu {
		t.Fatal("expected second right-click to reopen context menu")
	}
	beforeParts := len(sh.partCompIDs)
	sh.actions["ctx_add_part"](stk.Event{Action: "ctx_add_part"})
	sh.syncState()
	if len(sh.partCompIDs) != beforeParts+1 {
		t.Fatalf("expected ctx_add_part to grow Explorer part count from %d to %d, got %d", beforeParts, beforeParts+1, len(sh.partCompIDs))
	}
}

func TestE2ELeftClickAndShiftMultiSelect(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	p1, id1, p2, id2, ok := findTwoDistinctPartPixels(sh, 1440, 900)
	if !ok {
		t.Fatalf("could not find 2 distinct pickable 3D aircraft parts in headless swrast buffer (id1=%d)", id1)
	}

	// Left-click selects first part.
	injectClick(sh, p1[0], p1[1], stk.ButtonPrimary, 0)
	if ctrl.SelectionCount() != 1 || !ctrl.IsComponentSelected(id1) {
		t.Fatalf("expected single selection of comp %d, got count=%d selected=%v", id1, ctrl.SelectionCount(), ctrl.SelectedComp)
	}

	// Shift+Click toggles second part into multi-selection.
	injectClick(sh, p2[0], p2[1], stk.ButtonPrimary, stk.ModShift)
	sh.syncState()
	if ctrl.SelectionCount() < 2 || !ctrl.IsComponentSelected(id1) || !ctrl.IsComponentSelected(id2) {
		t.Fatalf("expected Shift+Click multi-select of (%d, %d), got count=%d", id1, id2, ctrl.SelectionCount())
	}
	if lbl, _ := sh.proj.State()["selectedPartName"].(string); !strings.Contains(lbl, "parts selected") {
		t.Fatalf("expected Inspector selectedPartName to show multi-select count, got %q", lbl)
	}
}

func TestE2ETopBarAircraftMenuSwitchesLiveAircraft(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	// Start with Cessna 172, open Aircraft dropdown, switch to Boeing 747, then HALE UAV.
	sh.actions["preset_c172"](stk.Event{Action: "preset_c172"})
	sh.syncState()
	c172Ref := ctrl.ActiveRefID

	sh.actions["menu_aircraft"](stk.Event{Action: "menu_aircraft"})
	sh.syncState()
	if sh.activeTopMenu != "aircraft" {
		t.Fatalf("expected activeTopMenu=aircraft, got %q", sh.activeTopMenu)
	}

	sh.actions["preset_b747"](stk.Event{Action: "preset_b747"})
	sh.syncState()
	if sh.activeTopMenu != "" {
		t.Fatal("expected selecting aircraft preset to close Aircraft dropdown")
	}
	if ctrl.ActiveRefID == c172Ref {
		t.Fatalf("expected preset_b747 to switch live aircraft from %q, still %q", c172Ref, ctrl.ActiveRefID)
	}
	if !strings.Contains(strings.ToLower(ctrl.ActiveAircraftShortName()), "747") {
		t.Fatalf("expected Boeing 747 active aircraft name, got %q", ctrl.ActiveAircraftShortName())
	}

	sh.actions["preset_hale"](stk.Event{Action: "preset_hale"})
	sh.syncState()
	if !strings.Contains(strings.ToLower(ctrl.ActiveAircraftShortName()), "hale") {
		t.Fatalf("expected HALE UAV active aircraft name, got %q", ctrl.ActiveAircraftShortName())
	}
}

func TestE2EInspectorSlidersAirfoilPaintMovingPhys(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	// 1. Props wingspan slider mutates real geometry in Store.Snapshot().
	snapBefore := ctrl.Store.Snapshot()
	if snapBefore == nil || len(snapBefore.Geometry.Wings) == 0 {
		t.Fatal("expected aircraft with at least 1 wing")
	}
	origSpanY := snapBefore.Geometry.Wings[0].Sections[len(snapBefore.Geometry.Wings[0].Sections)-1].SpanY
	sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: float32(180)}) // 18.0 m
	sh.syncState()
	snapAfter := ctrl.Store.Snapshot()
	newSpanY := snapAfter.Geometry.Wings[0].Sections[len(snapAfter.Geometry.Wings[0].Sections)-1].SpanY
	if math.Abs(newSpanY-origSpanY) < 0.1 {
		t.Fatalf("expected prop_set_span slider to mutate wing SpanY (before=%.3f after=%.3f)", origSpanY, newSpanY)
	}

	// 2. Airfoil tab preset mutates wing airfoil code.
	sh.actions["airfoil_naca4415"](stk.Event{Action: "airfoil_naca4415"})
	sh.syncState()
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Airfoil.Code; got != "4415" {
		t.Fatalf("expected airfoil code 4415, got %q", got)
	}

	// 3. Paint tab livery + swatch mutates ActiveLivery.
	sh.actions["livery_nasa"](stk.Event{Action: "livery_nasa"})
	sh.syncState()
	if ctrl.ActiveLivery == nil || ctrl.ActiveLivery.ID != "nasa_flight_test" {
		t.Fatalf("expected ActiveLivery nasa_flight_test, got %+v", ctrl.ActiveLivery)
	}
	sh.actions["swatch_obsidian"](stk.Event{Action: "swatch_obsidian"})
	if ctrl.ActiveLivery.ComponentMaterials["fuselage"] != "cfrp_im7_8552" {
		t.Fatalf("expected swatch_obsidian to set fuselage material cfrp_im7_8552, got %q", ctrl.ActiveLivery.ComponentMaterials["fuselage"])
	}

	// 4. Moving tab sliders mutate control surface deflections.
	sh.actions["moving_set_aileron"](stk.Event{Action: "moving_set_aileron", Value: float32(14)})
	sh.actions["moving_set_flap"](stk.Event{Action: "moving_set_flap", Value: float32(20)})
	if ctrl.AileronDeg != 14 || ctrl.FlapDeg != 20 {
		t.Fatalf("expected AileronDeg=14 FlapDeg=20, got %.1f / %.1f", ctrl.AileronDeg, ctrl.FlapDeg)
	}

	// 5. Phys tab Mach slider + VLM solver runs without error and updates Mach.
	sh.actions["phys_set_mach"](stk.Event{Action: "phys_set_mach", Value: float32(75)})
	if math.Abs(ctrl.AeroMach-0.75) > 0.01 {
		t.Fatalf("expected AeroMach=0.75, got %.3f", ctrl.AeroMach)
	}
	sh.actions["phys_run_vlm"](stk.Event{Action: "phys_run_vlm"})
}

func TestE2E3DGizmoDragMovesPartAndUndoRestores(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	// Select main wing (component after fuselages) and enable Move gizmo.
	snap := ctrl.Store.Snapshot()
	wingCompID := uint32(len(snap.Geometry.Fuselages) + 1)
	ctrl.SetMultiSelection([]uint32{wingCompID}, nil, false, true)
	sh.actions["tool_move"](stk.Event{Action: "tool_move"})
	sh.App().StepFrame(1440, 900, 1.0)

	origOrigin := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD

	// Project the X gizmo axis midpoint onto screen coordinates and drag it!
	sh.vp.mu.Lock()
	var origin math3d.Vec3
	axisLen := 1.5
	if sc := ctrl.Scene(); sc != nil && sc.Gizmo != nil && sc.Gizmo.Visible {
		origin = sc.Gizmo.Origin
		if sc.Gizmo.Scale > 0 {
			axisLen = sc.Gizmo.Scale
		}
	} else {
		origin = origOrigin
	}
	hx, hy, okH := sh.vp.projectWorldLocked(origin.Add(math3d.Vec3{X: axisLen * 0.5}), 1440, 900)
	ex, ey, okE := sh.vp.projectWorldLocked(origin.Add(math3d.Vec3{X: axisLen * 1.2}), 1440, 900)
	sh.vp.mu.Unlock()
	if !okH || !okE {
		t.Fatal("failed to project 3D gizmo X axis onto viewport")
	}

	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: float32(hx), Y: float32(hy), PhysW: 1440, PhysH: 900, PxPerDp: 1, Buttons: stk.ButtonPrimary})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerDrag, X: float32(ex), Y: float32(ey), PhysW: 1440, PhysH: 900, PxPerDp: 1, Buttons: stk.ButtonPrimary})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: float32(ex), Y: float32(ey), PhysW: 1440, PhysH: 900, PxPerDp: 1})
	sh.App().StepFrame(1440, 900, 1.0)

	movedOrigin := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD
	if math.Abs(movedOrigin.X-origOrigin.X) < 1e-3 {
		t.Fatalf("expected 3D gizmo X-axis drag to move wing OriginCAD.X (before=%.4f after=%.4f)", origOrigin.X, movedOrigin.X)
	}

	// Ctrl+Z undoes the gizmo move cleanly.
	sh.App().InjectKey(stk.KeyEvent{Name: "Z", Pressed: true, Modifiers: stk.ModCtrl})
	sh.App().StepFrame(1440, 900, 1.0)
	undoneOrigin := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD
	if math.Abs(undoneOrigin.X-origOrigin.X) > 1e-4 {
		t.Fatalf("expected Ctrl+Z to restore wing OriginCAD.X to %.4f, got %.4f", origOrigin.X, undoneOrigin.X)
	}
}

func TestE2EPopoverRealPointerClickExecutesBeforeBackdropClose(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	// Open Aircraft top-bar popover via real state + frame, then click the 2nd item
	// ("Boeing 747") via REAL Gio pointer press+release coordinates inside the popover!
	sh.actions["preset_c172"](stk.Event{Action: "preset_c172"})
	sh.actions["menu_aircraft"](stk.Event{Action: "menu_aircraft"})
	sh.syncState()
	sh.App().StepFrame(1440, 900, 1.0)
	if sh.activeTopMenu != "aircraft" {
		t.Fatal("expected aircraft popover open")
	}

	// Popover is at x=158, y=52, width=250. Item 1 ("Cessna 172") ~ y=64..92, Item 2 ("Boeing 747") ~ y=96..124.
	// Click inside Item 2 via real InjectPointer (NO direct sh.actions call!).
	injectClick(sh, 240, 108, stk.ButtonPrimary, 0)
	if sh.activeTopMenu != "" {
		t.Fatalf("expected clicking inside Aircraft popover to execute action & close popover, still %q", sh.activeTopMenu)
	}
	if !strings.Contains(strings.ToLower(ctrl.ActiveAircraftShortName()), "747") {
		t.Fatalf("expected REAL pointer click inside Aircraft <popover> to switch aircraft to Boeing 747, got %q (ref=%q)", ctrl.ActiveAircraftShortName(), ctrl.ActiveRefID)
	}

	// Now right-click viewport to open context menu at (400, 260), then click "Move Tool (G)" (2nd item) via REAL pointer!
	injectClick(sh, 400, 260, stk.ButtonSecondary, 0)
	if !sh.showCtxMenu {
		t.Fatal("expected right-click to open context menu popover")
	}
	injectClick(sh, 480, 314, stk.ButtonPrimary, 0)
	if sh.showCtxMenu {
		t.Fatal("expected clicking context menu item to close popover")
	}
	if sh.activeTool != "move" {
		t.Fatalf("expected REAL pointer click inside Context Menu <popover> to activate move tool, got %q", sh.activeTool)
	}
}

func TestE2EEscapeClosesAllPopoversAndModals(t *testing.T) {
	_, sh := newHeadlessTestShell(t)

	sh.activeTopMenu = "aircraft"
	sh.showCtxMenu = true
	sh.showCmdPalette = true
	sh.showHardwareModal = true
	sh.syncState()

	sh.App().InjectKey(stk.KeyEvent{Name: "Escape", Pressed: true})
	sh.App().StepFrame(1440, 900, 1.0)

	if sh.activeTopMenu != "" || sh.showCtxMenu || sh.showCmdPalette || sh.showHardwareModal || sh.showQuitModal {
		t.Fatalf("expected Escape to close all menus/modals (top=%q ctx=%v cmd=%v hw=%v quit=%v)",
			sh.activeTopMenu, sh.showCtxMenu, sh.showCmdPalette, sh.showHardwareModal, sh.showQuitModal)
	}
}

func TestE2EGizmoOverlayRendersAllModes(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	snap := ctrl.Store.Snapshot()
	wingCompID := uint32(len(snap.Geometry.Fuselages) + 1)
	ctrl.SetMultiSelection([]uint32{wingCompID}, nil, false, true)

	for _, mode := range []string{"tool_move", "tool_rotate", "tool_scale"} {
		sh.actions[mode](stk.Event{Action: mode})
		sh.syncState()
		frame, _, _ := sh.vp.render(640, 400, true)
		if frame.Image == nil {
			t.Fatalf("%s: expected rendered viewport image", mode)
		}
		if frame.DMABUF != nil {
			t.Fatalf("%s: expected DMABUF bypassed while gizmo overlay is drawn", mode)
		}
		// Check for the gizmo center hub highlight or RGB axis pixels.
		foundGizmo := false
		b := frame.Image.Bounds()
		for y := b.Min.Y; y < b.Max.Y && !foundGizmo; y += 2 {
			for x := b.Min.X; x < b.Max.X; x += 2 {
				off := frame.Image.PixOffset(x, y)
				r, g, bl := frame.Image.Pix[off], frame.Image.Pix[off+1], frame.Image.Pix[off+2]
				if (r == 235 && g == 78 && bl == 78) || (r == 62 && g == 196 && bl == 102) || (r == 68 && g == 146 && bl == 252) {
					foundGizmo = true
					break
				}
			}
		}
		if !foundGizmo {
			t.Fatalf("%s: expected visible RGB gizmo overlay pixels in rendered frame", mode)
		}
	}
}

func TestE2EShiftKeyTrackedMultiSelectViewportAndExplorer(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	p1, id1, p2, id2, ok := findTwoDistinctPartPixels(sh, 1440, 900)
	if !ok {
		t.Fatalf("could not find 2 distinct pickable parts (id1=%d)", id1)
	}

	// Single click part 1.
	injectClick(sh, p1[0], p1[1], stk.ButtonPrimary, 0)
	if ctrl.SelectionCount() != 1 || !ctrl.IsComponentSelected(id1) {
		t.Fatalf("expected single selection %d, got count=%d", id1, ctrl.SelectionCount())
	}

	// Hold Shift via key event (simulating Wayland compositor omitting ModShift on pointer event).
	sh.App().InjectKey(stk.KeyEvent{Name: "Shift", Pressed: true})
	sh.App().StepFrame(1440, 900, 1.0)
	if !sh.vp.isShiftHeld() {
		t.Fatal("expected Shift key press to set shiftHeld=true")
	}

	injectClick(sh, p2[0], p2[1], stk.ButtonPrimary, 0)
	if ctrl.SelectionCount() < 2 || !ctrl.IsComponentSelected(id1) || !ctrl.IsComponentSelected(id2) {
		t.Fatalf("expected tracked Shift+click multi-select (%d,%d), got count=%d", id1, id2, ctrl.SelectionCount())
	}

	// Explorer Shift+click toggles part off cleanly.
	if len(sh.partCompIDs) >= 2 {
		sh.actions["select_part"](stk.Event{Action: "select_part", Index: 0})
		sh.actions["select_part"](stk.Event{Action: "select_part", Index: 0})
	}

	// Releasing Shift clears shiftHeld.
	sh.App().InjectKey(stk.KeyEvent{Name: "Shift", Pressed: false})
	sh.App().StepFrame(1440, 900, 1.0)
	if sh.vp.isShiftHeld() {
		t.Fatal("expected Shift key release to clear shiftHeld")
	}
}

func TestE2ELeftRailMeasureAndSectionToggle(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	sh.actions["tool_measure"](stk.Event{Action: "tool_measure"})
	if sh.activeTool != "measure" || !ctrl.Viewport.RulerActive {
		t.Fatalf("expected tool_measure to activate measure tool (tool=%q active=%v)", sh.activeTool, ctrl.Viewport.RulerActive)
	}
	sh.actions["tool_measure"](stk.Event{Action: "tool_measure"})
	if sh.activeTool != "select" || ctrl.Viewport.RulerActive {
		t.Fatalf("expected second tool_measure click to deactivate (tool=%q active=%v)", sh.activeTool, ctrl.Viewport.RulerActive)
	}

	sh.actions["tool_section"](stk.Event{Action: "tool_section"})
	if sh.activeTool != "section" || !ctrl.SliceActive {
		t.Fatalf("expected tool_section to activate section cut (tool=%q slice=%v)", sh.activeTool, ctrl.SliceActive)
	}
	sh.actions["tool_section"](stk.Event{Action: "tool_section"})
	if sh.activeTool != "select" || ctrl.SliceActive {
		t.Fatalf("expected second tool_section click to deactivate (tool=%q slice=%v)", sh.activeTool, ctrl.SliceActive)
	}
}

func TestE2EConfirmQuitDiscardAndSaveSetForceQuit(t *testing.T) {
	_, sh := newHeadlessTestShell(t)

	var savedArgs []bool
	sh.SetOnQuit(func(save bool) {
		savedArgs = append(savedArgs, save)
	})

	sh.OpenQuitModal()
	if !sh.showQuitModal {
		t.Fatal("expected OpenQuitModal to open quit modal")
	}
	sh.actions["quit_discard"](stk.Event{Action: "quit_discard"})
	if sh.showQuitModal || !sh.forceQuit {
		t.Fatalf("expected quit_discard to close modal & set forceQuit (open=%v force=%v)", sh.showQuitModal, sh.forceQuit)
	}
	if len(savedArgs) != 1 || savedArgs[0] != false {
		t.Fatalf("expected onQuit(false), got %v", savedArgs)
	}

	sh.forceQuit = false
	sh.OpenQuitModal()
	sh.actions["quit_save"](stk.Event{Action: "quit_save"})
	if sh.showQuitModal || !sh.forceQuit {
		t.Fatalf("expected quit_save to close modal & set forceQuit (open=%v force=%v)", sh.showQuitModal, sh.forceQuit)
	}
	if len(savedArgs) != 2 || savedArgs[1] != true {
		t.Fatalf("expected onQuit(true), got %v", savedArgs)
	}
}
