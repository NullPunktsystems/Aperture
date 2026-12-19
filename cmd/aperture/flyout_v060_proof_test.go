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

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestFlyoutV060VisualProofs(t *testing.T) {
	outDir := os.Getenv("APERTURE_FLYOUT_PROOF_DIR")
	if outDir == "" {
		outDir = "/tmp/verify_flyout_aperture"
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", outDir, err)
	}

	uiSchema, err := schema.LoadDefault()
	if err != nil {
		t.Fatalf("schema.LoadDefault: %v", err)
	}

	renderFrame := func(filename string, setup func(ctrl *uiapp.Controller, reg map[string]any, vp *panels.ViewportPanel, cp *panels.CommandPalette)) {
		const w, h = 1440, 900
		win, err := headless.NewWindow(w, h)
		if err != nil {
			t.Skipf("headless GPU window unavailable: %v", err)
			return
		}
		defer win.Release()

		ctrl, err := uiapp.NewController(nil)
		if err != nil {
			t.Fatalf("NewController: %v", err)
		}
		defer ctrl.CancelBackgroundRefresh()

		th := theme.New()
		reg := panels.NewRegistry(ctrl)
		panels.SetRegistrySchema(reg, uiSchema)
		vp, _ := reg["viewport"].(*panels.ViewportPanel)
		if vp != nil {
			defer vp.Close()
		}
		cp := panels.NewCommandPalette(ctrl, func(string) {})
		loopPanel := panels.NewLoopEditorPanel(ctrl)
		inspPanel := reg["inspector"]

		setup(ctrl, nil, vp, cp)

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}

		layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				var cols []layout.FlexChild
				if ctrl.ShowLoopEditor {
					cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lw := gtx.Dp(unit.Dp(310))
						lgtx := gtx
						lgtx.Constraints.Min.X = lw
						lgtx.Constraints.Max.X = lw
						return loopPanel.Layout(lgtx, th)
					}))
				}
				cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if vp != nil {
						return vp.Layout(gtx, th)
					}
					return layout.Dimensions{Size: gtx.Constraints.Max}
				}))
				if ctrl.ShowRightDock && inspPanel != nil {
					cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						rw := gtx.Dp(unit.Dp(310))
						rgtx := gtx
						rgtx.Constraints.Min.X = rw
						rgtx.Constraints.Max.X = rw
						return inspPanel.Layout(rgtx, th)
					}))
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
			}),
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				if ctrl.IsCmdPaletteOpen() {
					return cp.Layout(gtx, th)
				}
				return layout.Dimensions{}
			}),
		)

		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", filename, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", filename, err)
		}
		dst := filepath.Join(outDir, filename)
		f, err := os.Create(dst)
		if err != nil {
			t.Fatalf("create %s: %v", dst, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("png.Encode(%s): %v", dst, err)
		}
		t.Logf("wrote %s", dst)
	}

	// 1. Command Palette vertical centering proof
	renderFrame("cmd_palette_centered.png", func(ctrl *uiapp.Controller, _ map[string]any, _ *panels.ViewportPanel, cp *panels.CommandPalette) {
		ctrl.ShowRightDock = true
		ctrl.SetLoopEditorOpen(false)
		cp.Open()
	})

	// 2. Blank canvas + clean 32-vertex open procedural fuselage ring + docked Tab Cross-Section Editor
	renderFrame("blank_fuselage_ring_cse.png", func(ctrl *uiapp.Controller, _ map[string]any, _ *panels.ViewportPanel, _ *panels.CommandPalette) {
		if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
			t.Fatalf("LoadReferenceAircraft(blank): %v", err)
		}
		ctrl.AddFuselageRingPrimitive(32, true)
		ctrl.SelectedComp = 1
		ctrl.ShowRightDock = false
		ctrl.SetLoopEditorOpen(true)
		ctrl.Camera.Snap(camera.PresetIso)
		ctrl.Camera.Proj = camera.Perspective
		ctrl.Camera.Target = math3d.Vec3{X: 0, Y: 0, Z: 0}
		ctrl.Camera.Distance = 3.6
		ctrl.Camera.Orbit(-0.25, -0.08)
	})

	// 3. Modern thin RGB gizmo + 3D wing node handles (zero plastic cones)
	renderFrame("modern_gizmo_wing_nodes.png", func(ctrl *uiapp.Controller, _ map[string]any, _ *panels.ViewportPanel, _ *panels.CommandPalette) {
		if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
			t.Fatalf("LoadReferenceAircraft(blank): %v", err)
		}
		ctrl.AddFuselageRingPrimitive(32, true)
		ctrl.AddWingPrimitive("main_wing", "Wing Panel", 4.2, 2.2, 0.9, 0.38, 0.05, true, math3d.Vec3{X: -0.4, Y: 0.55, Z: 0})
		ctrl.SelectedComp = 2
		ctrl.Viewport.EditWingNodes = true
		ctrl.ShowRightDock = true
		ctrl.SetLoopEditorOpen(false)
		ctrl.Camera.Snap(camera.PresetIso)
		ctrl.Camera.Proj = camera.Perspective
		ctrl.Camera.Target = math3d.Vec3{X: 0.8, Y: 1.5, Z: 0}
		ctrl.Camera.Distance = 7.5
		ctrl.Camera.Orbit(0.15, 0.08)
	})

	// 4. Low-angle horizon 50mm lens + crisp 80m major/minor grid
	renderFrame("horizon_50mm_grid.png", func(ctrl *uiapp.Controller, _ map[string]any, _ *panels.ViewportPanel, _ *panels.CommandPalette) {
		if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
			t.Fatalf("LoadReferenceAircraft(blank): %v", err)
		}
		ctrl.AddFuselageRingPrimitive(32, true)
		ctrl.SelectedComp = 0
		ctrl.ShowRightDock = false
		ctrl.SetLoopEditorOpen(false)
		ctrl.Camera.Snap(camera.PresetIso)
		ctrl.Camera.Proj = camera.Perspective
		ctrl.Camera.Target = math3d.Vec3{X: 0, Y: 0, Z: 0.4}
		ctrl.Camera.Distance = 8.5
		ctrl.Camera.Orbit(0.45, -0.42)
	})
}
