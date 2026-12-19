package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
)

func TestLiquidGlassVisualCapture(t *testing.T) {
	outDir := os.Getenv("APERTURE_GLASS_SCREENSHOT_DIR")
	shell := newTestShell(t)

	type viewCase struct {
		name        string
		startOpen   bool
		tabID       string
		showLeft    bool
		showRight   bool
		selectID    uint32
		openCmd     bool
		openHW      bool
		openAddPart bool
		zoomClose   bool
	}
	views := []viewCase{
		{name: "start_screen", startOpen: true},
		{name: "design_inspector", startOpen: false, tabID: "design", showLeft: false, showRight: true},
		{name: "design_refraction_zoom", startOpen: false, tabID: "design", showLeft: false, showRight: true, zoomClose: true},
		{name: "design_explorer_inspector", startOpen: false, tabID: "design", showLeft: true, showRight: true},
		{name: "design_selected_pivot", startOpen: false, tabID: "design", showLeft: false, showRight: true, selectID: 1},
		{name: "design_hardware_modal", startOpen: false, tabID: "design", showLeft: false, showRight: true, openHW: true},
		{name: "design_add_part", startOpen: false, tabID: "design", showLeft: false, showRight: true, openAddPart: true},
		{name: "design_cmd_palette", startOpen: false, tabID: "design", showLeft: false, showRight: true, openCmd: true},
		{name: "optimize", startOpen: false, tabID: "optimize", showLeft: false, showRight: false},
		{name: "simulate", startOpen: false, tabID: "simulate", showLeft: true, showRight: false},
		{name: "release", startOpen: false, tabID: "release", showLeft: true, showRight: false},
	}
	baseCam := shell.ctrl.Camera
	applyView := func(v viewCase) {
		shell.ctrl.ShowLeftDock = v.showLeft
		shell.ctrl.ShowRightDock = v.showRight
		shell.ctrl.SetSelection(v.selectID, "", false)
		if v.openCmd {
			shell.cmdPalette.Open()
		} else {
			shell.cmdPalette.Close()
		}
		if vp, _ := shell.registry["viewport"].(*panels.ViewportPanel); vp != nil {
			vp.SetHardwareMenuOpen(v.openHW)
			vp.SetAddMenuOpen(v.openAddPart)
		}
		shell.ctrl.Camera = baseCam
		if v.zoomClose {
			shell.ctrl.Camera.Distance = baseCam.Distance * 0.48
			shell.ctrl.Camera.YawRad = baseCam.YawRad + 0.32
			shell.ctrl.Camera.PitchRad = baseCam.PitchRad - 0.14
		}
		shell.ctrl.SetStartScreenOpen(v.startOpen)
		if v.tabID != "" {
			shell.setDocTabByID(v.tabID)
		}
	}
	themes := []struct {
		name string
		dark bool
	}{
		{name: "dark", dark: true},
		{name: "daylight", dark: false},
	}

	if outDir == "" {
		// Fast layout-only smoke check during normal go test runs.
		for _, thCase := range themes {
			if shell.th.Dark != thCase.dark {
				shell.th.ToggleTheme()
			}
			for _, v := range views {
				applyView(v)
				var ops op.Ops
				gtx := layout.Context{
					Ops:         &ops,
					Constraints: layout.Exact(image.Pt(1440, 900)),
					Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				}
				if v.startOpen {
					shell.startScreen.Layout(gtx, shell.th, shell.ctrl)
				} else {
					shell.layoutWorkbench(gtx)
				}
			}
		}
		return
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", outDir, err)
	}
	sizes := []struct {
		name string
		w, h int
	}{
		{name: "1440x900", w: 1440, h: 900},
		{name: "1280x720", w: 1280, h: 720},
	}
	for _, sz := range sizes {
		win, err := headless.NewWindow(sz.w, sz.h)
		if err != nil {
			t.Fatalf("headless.NewWindow(%dx%d): %v", sz.w, sz.h, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, sz.w, sz.h))
		for _, thCase := range themes {
			if shell.th.Dark != thCase.dark {
				shell.th.ToggleTheme()
			}
			for _, v := range views {
				applyView(v)
				// Render two frames so cached Vulkan/swrast viewport + blur settle.
				for frame := 0; frame < 2; frame++ {
					var ops op.Ops
					gtx := layout.Context{
						Ops:         &ops,
						Constraints: layout.Exact(image.Pt(sz.w, sz.h)),
						Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
					}
					if v.startOpen {
						shell.startScreen.Layout(gtx, shell.th, shell.ctrl)
					} else {
						shell.layoutWorkbench(gtx)
					}
					if err := win.Frame(&ops); err != nil {
						t.Fatalf("win.Frame(%s/%s/%s): %v", sz.name, thCase.name, v.name, err)
					}
				}
				if err := win.Screenshot(img); err != nil {
					t.Fatalf("win.Screenshot(%s/%s/%s): %v", sz.name, thCase.name, v.name, err)
				}
				fname := filepath.Join(outDir, v.name+"_"+thCase.name+"_"+sz.name+".png")
				f, err := os.Create(fname)
				if err != nil {
					t.Fatalf("os.Create(%s): %v", fname, err)
				}
				if err := png.Encode(f, img); err != nil {
					_ = f.Close()
					t.Fatalf("png.Encode(%s): %v", fname, err)
				}
				_ = f.Close()
			}
		}
		win.Release()
	}
}
