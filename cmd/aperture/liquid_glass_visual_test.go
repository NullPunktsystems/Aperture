package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func TestLiquidGlassVisualCapture(t *testing.T) {
	outDir := os.Getenv("APERTURE_GLASS_SCREENSHOT_DIR")
	shell := newTestShell(t)

	type viewCase struct {
		name      string
		startOpen bool
		tabID     string
		showLeft  bool
		showRight bool
		selectID  uint32
		openCmd   bool
	}
	views := []viewCase{
		{name: "start_screen", startOpen: true},
		{name: "design_inspector", startOpen: false, tabID: "design", showLeft: false, showRight: true},
		{name: "design_explorer_inspector", startOpen: false, tabID: "design", showLeft: true, showRight: true},
		{name: "design_selected_pivot", startOpen: false, tabID: "design", showLeft: false, showRight: true, selectID: 1},
		{name: "design_cmd_palette", startOpen: false, tabID: "design", showLeft: false, showRight: true, openCmd: true},
		{name: "simulate", startOpen: false, tabID: "simulate", showLeft: true, showRight: false},
		{name: "release", startOpen: false, tabID: "release", showLeft: true, showRight: false},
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
				shell.ctrl.ShowLeftDock = v.showLeft
				shell.ctrl.ShowRightDock = v.showRight
				shell.ctrl.SetSelection(v.selectID, "", false)
				if v.openCmd {
					shell.cmdPalette.Open()
				} else {
					shell.cmdPalette.Close()
				}
				shell.ctrl.SetStartScreenOpen(v.startOpen)
				if v.tabID != "" {
					shell.setDocTabByID(v.tabID)
				}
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
				shell.ctrl.ShowLeftDock = v.showLeft
				shell.ctrl.ShowRightDock = v.showRight
				shell.ctrl.SetSelection(v.selectID, "", false)
				if v.openCmd {
					shell.cmdPalette.Open()
				} else {
					shell.cmdPalette.Close()
				}
				shell.ctrl.SetStartScreenOpen(v.startOpen)
				if v.tabID != "" {
					shell.setDocTabByID(v.tabID)
				}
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
