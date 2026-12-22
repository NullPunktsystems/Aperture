package stkui

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
)

func TestLoadFSAllScreensCompile(t *testing.T) {
	proj, err := LoadProject("")
	if err != nil {
		t.Fatalf("LoadProject(embedded) failed: %v", err)
	}
	required := []string{
		ScreenShell,
		"explorer",
		"inspector",
		"modals",
		ScreenDesign,
		ScreenStudio,
		ScreenSimulate,
		ScreenFlight,
		ScreenOptimize,
		ScreenRelease,
		ScreenProjectHub,
	}
	for _, name := range required {
		if proj.Screen(name) == nil {
			t.Errorf("expected compiled screen %q in project (got %v)", name, proj.ScreenNames())
		}
	}
}

func TestScreenSwitchingAllSevenScreens(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()
	sh.App().DisableFontShaping()

	for _, dark := range []bool{true, false} {
		sh.SetDarkTheme(dark)
		for _, screen := range AllScreens {
			sh.SetActiveScreen(screen)
			if got := sh.ActiveScreen(); got != screen {
				t.Fatalf("ActiveScreen() = %q, want %q", got, screen)
			}
			sh.App().StepFrame(1440, 900, 1.0)
		}
	}
	if sh.App().FrameCount() < uint64(len(AllScreens)*2) {
		t.Fatalf("FrameCount() = %d, want >= %d", sh.App().FrameCount(), len(AllScreens)*2)
	}
	if !sh.App().HasRGBABackdrop() && !sh.App().HasExternalBackdrop() {
		t.Fatal("expected <viewport> to publish live RGBA or DMABUF backdrop to *stk.Project")
	}
}

func TestViewportOrbitAndScrollZoom(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()
	sh.App().DisableFontShaping()
	sh.App().StepFrame(1440, 900, 1.0)

	origYaw := ctrl.Camera.YawRad
	origDist := ctrl.Camera.Distance

	sh.App().InjectScroll(stk.ScrollEvent{X: 720, Y: 450, DY: -120, PhysW: 1440, PhysH: 900, PxPerDp: 1})
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 720, Y: 450, PhysW: 1440, PhysH: 900, PxPerDp: 1, Buttons: stk.ButtonPrimary})
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerDrag, X: 820, Y: 430, PhysW: 1440, PhysH: 900, PxPerDp: 1, Buttons: stk.ButtonPrimary})
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 820, Y: 430, PhysW: 1440, PhysH: 900, PxPerDp: 1})
	sh.App().StepFrame(1440, 900, 1.0)
	if ctrl.Camera.YawRad == origYaw {
		t.Fatalf("expected viewport drag to orbit camera YawRad (orig=%v got=%v)", origYaw, ctrl.Camera.YawRad)
	}
	if ctrl.Camera.Distance == origDist {
		t.Fatalf("expected viewport scroll to zoom camera Distance (orig=%v got=%v)", origDist, ctrl.Camera.Distance)
	}
}

func TestCameraPivotOffsetCentering(t *testing.T) {
	if got := ComputeCameraOffsetX(0, 320, 1600); math.Abs(got-(-0.1)) > 1e-9 {
		t.Fatalf("ComputeCameraOffsetX(0, 320, 1600) = %v, want -0.1", got)
	}
	if got := ComputeCameraOffsetX(320, 320, 1600); math.Abs(got) > 1e-9 {
		t.Fatalf("ComputeCameraOffsetX(320, 320, 1600) = %v, want 0", got)
	}
	if got := ComputeCameraOffsetX(320, 0, 1600); math.Abs(got-0.1) > 1e-9 {
		t.Fatalf("ComputeCameraOffsetX(320, 0, 1600) = %v, want 0.1", got)
	}
	if got := ComputeCameraOffsetX(0, 320, 0); got != 0 {
		t.Fatalf("ComputeCameraOffsetX(..., physW=0) = %v, want 0", got)
	}
}

func TestModalAndFuelFractionActions(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()

	sh.actions["open_hardware_modal"](stk.Event{Action: "open_hardware_modal"})
	if !sh.showHardwareModal {
		t.Fatal("expected showHardwareModal=true")
	}
	sh.actions["close_modals"](stk.Event{Action: "close_modals"})
	if sh.showHardwareModal {
		t.Fatal("expected showHardwareModal=false after close_modals")
	}

	sh.OpenQuitModal()
	if !sh.showQuitModal {
		t.Fatal("expected showQuitModal=true")
	}
	sh.actions["close_modals"](stk.Event{Action: "close_modals"})

	sh.OpenCmdPalette()
	if !sh.showCmdPalette {
		t.Fatal("expected showCmdPalette=true")
	}

	sh.actions["set_fuel_fraction"](stk.Event{Action: "set_fuel_fraction", Value: float32(45)})
	if math.Abs(ctrl.FuelFraction-0.45) > 0.02 {
		t.Fatalf("ctrl.FuelFraction = %.3f, want ~0.45", ctrl.FuelFraction)
	}
}

func TestQuadCADModeAndInspectorTabs(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()
	sh.App().DisableFontShaping()

	// Switch Single 3D -> Quad and verify 4-pane render succeeds.
	sh.actions["set_view_layout"](stk.Event{Action: "set_view_layout", Index: 1})
	if ctrl.Viewport.LayoutMode != uiapp.ViewModeQuadCAD {
		t.Fatalf("LayoutMode = %v, want ViewModeQuadCAD", ctrl.Viewport.LayoutMode)
	}
	sh.App().StepFrame(1440, 900, 1.0)
	if sh.vp.quadImg == nil || sh.vp.quadImg.Bounds().Dx() != 1440 || sh.vp.quadImg.Bounds().Dy() != 900 {
		t.Fatalf("expected 1440x900 4-pane quadImg, got %v", sh.vp.quadImg)
	}

	// Switch back to Single 3D.
	sh.actions["set_view_layout"](stk.Event{Action: "set_view_layout", Index: 0})
	if ctrl.Viewport.LayoutMode != uiapp.ViewModeSingle {
		t.Fatalf("LayoutMode = %v, want ViewModeSingle", ctrl.Viewport.LayoutMode)
	}

	// Verify all 5 Inspector tabs toggle exclusive state flags cleanly.
	tabKeys := [5]string{"isTabProps", "isTabAirfoil", "isTabPaint", "isTabMoving", "isTabPhys"}
	for idx, wantKey := range tabKeys {
		sh.actions["switch_inspector_tab"](stk.Event{Action: "switch_inspector_tab", Index: idx})
		sh.syncState()
		for j, k := range tabKeys {
			got, _ := sh.proj.State()[k].(bool)
			if got != (j == idx) {
				t.Fatalf("tab %d: state[%q] = %v, want %v (active=%q)", idx, k, got, j == idx, wantKey)
			}
		}
	}
}

func TestWorkspaceSwitchPreservesExactCamera(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()
	sh.App().DisableFontShaping()

	sh.SetActiveScreen(ScreenDesign)
	sh.App().StepFrame(1440, 900, 1.0)
	wantCam := ctrl.Camera

	for _, sc := range WorkspaceScreens {
		sh.SetActiveScreen(sc)
		sh.App().StepFrame(1440, 900, 1.0)
		if ctrl.Camera != wantCam {
			t.Fatalf("switching to %q mutated camera: got %+v, want %+v", sc, ctrl.Camera, wantCam)
		}
	}
}

func TestCameraOrbitPivotDeadCenter(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()
	sh.App().DisableFontShaping()
	sh.App().StepFrame(1440, 900, 1.0)

	if ctrl.Camera.OffsetX != 0 || ctrl.Camera.OffsetY != 0 {
		t.Fatalf("expected dead-center camera offset (0, 0), got (%v, %v)", ctrl.Camera.OffsetX, ctrl.Camera.OffsetY)
	}
	if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
		want := sc.Primary.BBox.Center()
		if ctrl.Camera.Target != want {
			t.Fatalf("Camera.Target = %+v, want aircraft mesh centroid %+v", ctrl.Camera.Target, want)
		}
	}
}

func TestCADPanRightClickAndHotkeys(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()
	sh.App().DisableFontShaping()
	sh.App().StepFrame(1440, 900, 1.0)

	// Alt + Primary drag => CAD Pan moves Camera.Target (Shift + Primary drag is Marquee multi-select).
	origTarget := ctrl.Camera.Target
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 600, Y: 450, Buttons: stk.ButtonPrimary, Modifiers: stk.ModAlt})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerDrag, X: 680, Y: 420, Buttons: stk.ButtonPrimary, Modifiers: stk.ModAlt})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 680, Y: 420})
	sh.App().StepFrame(1440, 900, 1.0)
	if ctrl.Camera.Target == origTarget {
		t.Fatal("expected Alt+Primary drag to pan Camera.Target")
	}

	// Right-click without drag => opens frosted glass CAD Context Menu popover.
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 520, Y: 380, Buttons: stk.ButtonSecondary})
	sh.App().StepFrame(1440, 900, 1.0)
	sh.App().InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 520, Y: 380})
	sh.App().StepFrame(1440, 900, 1.0)
	if !sh.showCtxMenu {
		t.Fatal("expected right-click on viewport to open CAD context menu popover")
	}

	// Escape closes context menu.
	sh.App().InjectKey(stk.KeyEvent{Name: "Escape", Pressed: true})
	sh.App().StepFrame(1440, 900, 1.0)
	if sh.showCtxMenu {
		t.Fatal("expected Escape key to close CAD context menu popover")
	}

	// Q hotkey toggles Quad view.
	sh.App().InjectKey(stk.KeyEvent{Name: "Q", Pressed: true})
	sh.App().StepFrame(1440, 900, 1.0)
	if ctrl.Viewport.LayoutMode != uiapp.ViewModeQuadCAD {
		t.Fatalf("expected Q hotkey to toggle Quad CAD view, got %v", ctrl.Viewport.LayoutMode)
	}
}

func TestDynamicExplorerListsAddedParts(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()

	before := len(sh.partCompIDs)
	sh.actions["add_part"](stk.Event{Action: "add_part"})
	sh.syncState()
	if len(sh.partCompIDs) != before+1 {
		t.Fatalf("expected Explorer partCompIDs to grow from %d to %d after add_part, got %d", before, before+1, len(sh.partCompIDs))
	}
}
