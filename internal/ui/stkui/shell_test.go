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
