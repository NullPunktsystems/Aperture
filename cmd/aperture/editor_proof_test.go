package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/assets"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func TestEditorV2ProofScreenshots(t *testing.T) {
	outDir := os.Getenv("APERTURE_UI_POLISH_DIR")
	if outDir == "" {
		outDir = "/tmp/aperture-ui-polish"
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", outDir, err)
	}

	uiSchema, err := schema.LoadDefault()
	if err != nil {
		t.Fatalf("schema.LoadDefault: %v", err)
	}
	var appIconOp paint.ImageOp
	var appIconSize image.Point
	if img := assets.AppIconImage(); img != nil {
		appIconOp = paint.NewImageOp(img)
		appIconSize = img.Bounds().Size()
	}

	renderShot := func(name string, dark bool, openLoop bool, openAddPart bool, openHardware bool, ref string) {
		const w, h = 1920, 1080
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
		if ref != "" {
			if err := ctrl.LoadReferenceAircraft(ref); err != nil {
				t.Fatalf("LoadReferenceAircraft(%s): %v", ref, err)
			}
		}
		ctrl.ShowLeftDock = false
		ctrl.ShowBottomDock = false
		ctrl.ShowRightDock = true
		ctrl.SetLoopEditorOpen(openLoop)
		if openLoop {
			ctrl.Camera.Snap(camera.PresetRight)
			ctrl.Camera.Orbit(-0.32, 0.16)
		} else {
			ctrl.Camera.Snap(camera.PresetIso)
		}
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, float64(w-356)/float64(h-60))
		}

		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		reg := panels.NewRegistry(ctrl)
		panels.SetRegistrySchema(reg, uiSchema)
		if vp, ok := reg["viewport"].(*panels.ViewportPanel); ok {
			defer vp.Close()
			if openAddPart {
				vp.SetAddMenuOpen(true)
			}
			if openHardware {
				vp.SetHardwareMenuOpen(true)
			}
		}

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		var dummyClicks [24]widget.Clickable

		// Render exact Viewport-First IDE shell frame
		paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
		var vpSize image.Point
		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			// 32dp Unified Top Menu, Workspace Tabs & Dock Bar
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				barH := gtx.Dp(unit.Dp(32))
				totalW := gtx.Constraints.Max.X
				paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(totalW, barH)}.Op())
				mgtx := gtx
				mgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

				var children []layout.FlexChild
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					iconPx := gtx.Dp(unit.Dp(20))
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if appIconSize.X > 0 && appIconSize.Y > 0 {
							sx := float32(iconPx) / float32(appIconSize.X)
							sy := float32(iconPx) / float32(appIconSize.Y)
							st := op.Affine(f32.Affine2D{}.Scale(f32.Pt(0, 0), f32.Pt(sx, sy))).Push(gtx.Ops)
							appIconOp.Add(gtx.Ops)
							paint.PaintOp{}.Add(gtx.Ops)
							st.Pop()
						}
						return layout.Dimensions{Size: image.Pt(iconPx, iconPx)}
					})
				}))
				for i, mDef := range uiSchema.Menus {
					lbl := mDef.Label
					clk := &dummyClicks[i%len(dummyClicks)]
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.MenuBarItem(gtx, th, clk, lbl, false, nil)
					}))
				}
				children = append(children,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &dummyClicks[8], ctrl.ActiveAircraftShortName()+" v", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
				)
				wsTabs := []string{"3D", "Aero", "Prop", "Struct", "Stealth", "Flight", "Optimize", "Blueprints", "PLM"}
				for i, lbl := range wsTabs {
					l := lbl
					active := i == 0
					clk := &dummyClicks[(9+i)%len(dummyClicks)]
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(1), Right: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, clk, l, active, nil)
						})
					}))
				}
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
				}))
				docks := []struct {
					label  string
					active bool
				}{
					{"Explorer", ctrl.ShowLeftDock},
					{"Loop 2D", ctrl.ShowLoopEditor},
					{"DFM/Console", ctrl.ShowBottomDock},
					{"Inspector", ctrl.ShowRightDock},
				}
				for i, db := range docks {
					b := db
					clk := &dummyClicks[(18+i)%len(dummyClicks)]
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(1), Right: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, clk, b.label, b.active, nil)
						})
					}))
				}
				themeLbl := "Light"
				if !th.Dark {
					themeLbl = "Dark"
				}
				children = append(children,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &dummyClicks[23], themeLbl, false, nil)
						})
					}),
				)
				return layout.W.Layout(mgtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Pt(totalW, 0)
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			}),
			// Body
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				var cols []layout.FlexChild
				if ctrl.ShowLoopEditor {
					wPx := gtx.Dp(unit.Dp(330))
					cols = append(cols,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lgtx := gtx
							lgtx.Constraints.Min.X = wPx
							lgtx.Constraints.Max.X = wPx
							return reg["loop_editor"].Layout(lgtx, th)
						}),
						vHairline(th),
					)
				}
				cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					dims := reg["viewport"].Layout(gtx, th)
					vpSize = dims.Size
					return dims
				}))
				if ctrl.ShowRightDock {
					wPx := gtx.Dp(unit.Dp(356))
					cols = append(cols,
						vHairline(th),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							rgtx := gtx
							rgtx.Constraints.Min.X = wPx
							rgtx.Constraints.Max.X = wPx
							return reg["ide_propgrid"].Layout(rgtx, th)
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
			}),
			// 28dp Status Bar
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				barH := gtx.Dp(unit.Dp(28))
				totalW := gtx.Constraints.Max.X
				paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(totalW, 1)}.Op())
				sgtx := gtx
				sgtx.Constraints = layout.Exact(image.Pt(totalW, barH))
				bRep := ctrl.BuildabilitySnapshot()
				bLabel := "BUILDABLE"
				bCol := th.Pal.StatusNominal
				switch bRep.Status {
				case dfm.StatusUnbuildable:
					bLabel = "UNBUILDABLE"
					bCol = th.Pal.StatusCritical
				case dfm.StatusWarnings:
					bLabel = "WARNINGS"
					bCol = th.Pal.StatusCaution
				}
				gpuLbl := ctrl.RenderBackendLabel
				if gpuLbl == "" {
					gpuLbl = "CPU: swrast (SSAA)"
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, ctrl.SelectedComponentLabel(), th.Pal.AccentPrimary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, bLabel, bCol)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, "Drag: Orbit · R-Drag: Pan · Shift+Drag: Box Select · Scroll: Zoom · Del: Delete", color.NRGBA{})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, gpuLbl, th.Pal.AccentPrimary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, "Units: SI", color.NRGBA{})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, "Synced", th.Pal.StatusNominal)
					}),
				)
			}),
		)

		if !openLoop {
			areaRatio := float64(vpSize.X*vpSize.Y) / float64(w*h)
			if areaRatio < 0.75 {
				t.Fatalf("%s: expected 3D viewport >= 75%% of canvas, got %.1f%% (%dx%d)", name, areaRatio*100, vpSize.X, vpSize.Y)
			}
			t.Logf("%s: 3D viewport occupies %.1f%% of 1920x1080 canvas (%dx%d)", name, areaRatio*100, vpSize.X, vpSize.Y)
		}

		if err := win.Frame(gtx.Ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", name, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", name, err)
		}
		outPath := filepath.Join(outDir, name)
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("Create(%s): %v", outPath, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("png.Encode(%s): %v", outPath, err)
		}
	}

	renderShot("04_editor_1920x1080_3d_dark.png", true, false, false, false, "5thgen")
	renderShot("05_editor_1920x1080_loop2d_dark.png", true, true, false, false, "ref3_f16")
	renderShot("06_editor_1920x1080_addpart_dark.png", true, false, true, false, "5thgen")
	renderShot("07_editor_1920x1080_hardware_dark.png", true, false, false, true, "5thgen")
}

func savePNGCrop(t *testing.T, img *image.RGBA, rect image.Rectangle, path string) {
	t.Helper()
	b := rect.Intersect(img.Bounds())
	if b.Empty() {
		t.Fatalf("empty crop rect %v for %s", rect, path)
	}
	sub := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			sub.SetRGBA(x, y, img.RGBAAt(b.Min.X+x, b.Min.Y+y))
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("Create(%s): %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, sub); err != nil {
		t.Fatalf("png.Encode(%s): %v", path, err)
	}
}

func TestBuilderUIOverhaulProofCrops(t *testing.T) {
	outDir := os.Getenv("APERTURE_BUILDER_UI_DIR")
	if outDir == "" {
		outDir = "/tmp/aperture-builder-ui/crops"
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", outDir, err)
	}
	fullDir := filepath.Dir(outDir)

	uiSchema, err := schema.LoadDefault()
	if err != nil {
		t.Fatalf("schema.LoadDefault: %v", err)
	}

	const w, h = 1920, 1080

	renderIDE := func(fullName, cropName string, cropRect image.Rectangle, setup func(ctrl *uiapp.Controller, reg map[dock.PanelID]dock.Panel), useBlueprintCenter bool) {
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

		ctrl.ShowLeftDock = false
		ctrl.ShowBottomDock = false
		ctrl.ShowRightDock = true
		ctrl.SetLoopEditorOpen(false)

		th := theme.New()
		reg := panels.NewRegistry(ctrl)
		panels.SetRegistrySchema(reg, uiSchema)
		if vp, ok := reg["viewport"].(*panels.ViewportPanel); ok {
			defer vp.Close()
		}

		setup(ctrl, reg)

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				var cols []layout.FlexChild
				if ctrl.ShowLoopEditor {
					wPx := gtx.Dp(unit.Dp(330))
					cols = append(cols,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lgtx := gtx
							lgtx.Constraints.Min.X = wPx
							lgtx.Constraints.Max.X = wPx
							return reg["loop_editor"].Layout(lgtx, th)
						}),
						vHairline(th),
					)
				}
				cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if useBlueprintCenter {
						return reg["blueprint_sheet"].Layout(gtx, th)
					}
					return reg["viewport"].Layout(gtx, th)
				}))
				if ctrl.ShowRightDock {
					wPx := gtx.Dp(unit.Dp(356))
					cols = append(cols,
						vHairline(th),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							rgtx := gtx
							rgtx.Constraints.Min.X = wPx
							rgtx.Constraints.Max.X = wPx
							return reg["ide_propgrid"].Layout(rgtx, th)
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
			}),
		)

		if err := win.Frame(gtx.Ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", fullName, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", fullName, err)
		}

		fullPath := filepath.Join(fullDir, fullName)
		f, err := os.Create(fullPath)
		if err != nil {
			t.Fatalf("Create(%s): %v", fullPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("png.Encode(%s): %v", fullPath, err)
		}
		f.Close()

		savePNGCrop(t, img, cropRect, filepath.Join(outDir, cropName))
	}

	// 1. Blank empty canvas + 3D grid + floating HUD pills
	renderIDE("01_blank_empty.png", "crop_blank_empty.png", image.Rect(460, 620, 1060, 1060), func(ctrl *uiapp.Controller, reg map[dock.PanelID]dock.Panel) {
		if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
			t.Fatalf("LoadReferenceAircraft(blank): %v", err)
		}
		ctrl.SetGizmoTool("scale")
	}, false)

	// 2. Parametric Turbine Customizer in right inspector + 3D engine X-Ray
	renderIDE("02_turbine_customizer.png", "crop_turbine_customizer.png", image.Rect(1360, 60, 1920, 500), func(ctrl *uiapp.Controller, reg map[dock.PanelID]dock.Panel) {
		if err := ctrl.LoadReferenceAircraft("5thgen"); err != nil {
			t.Fatalf("LoadReferenceAircraft(5thgen): %v", err)
		}
		if _, err := ctrl.AddHardwareFromCatalog("f119_pw_100"); err != nil {
			t.Fatalf("AddHardwareFromCatalog(f119_pw_100): %v", err)
		}
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.Snap(camera.PresetIso)
			ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, float64(w-356)/float64(h))
		}
	}, false)

	// 3. Right-click context menu over selected fuselage
	renderIDE("03_context_menu.png", "crop_context_menu.png", image.Rect(520, 280, 1040, 700), func(ctrl *uiapp.Controller, reg map[dock.PanelID]dock.Panel) {
		if err := ctrl.LoadReferenceAircraft("5thgen"); err != nil {
			t.Fatalf("LoadReferenceAircraft(5thgen): %v", err)
		}
		ctrl.SelectedComp = 1
		ctrl.RebuildScene()
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.Snap(camera.PresetIso)
			ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, float64(w-356)/float64(h))
		}
		if vp, ok := reg["viewport"].(*panels.ViewportPanel); ok {
			vp.SetContextMenuOpen(true, image.Pt(620, 340), true)
		}
	}, false)

	// 4. Upgraded 93-item Hardware & Systems Picker
	renderIDE("04_hardware_93.png", "crop_hardware_93.png", image.Rect(580, 580, 1180, 1020), func(ctrl *uiapp.Controller, reg map[dock.PanelID]dock.Panel) {
		if err := ctrl.LoadReferenceAircraft("5thgen"); err != nil {
			t.Fatalf("LoadReferenceAircraft(5thgen): %v", err)
		}
		if vp, ok := reg["viewport"].(*panels.ViewportPanel); ok {
			vp.SetHardwareMenuOpen(true)
		}
	}, false)

	// 5. Lossless GPU-Vector SVG Blueprint at 250% zoom
	renderIDE("05_blueprint_zoom250.png", "crop_blueprint_zoom250.png", image.Rect(0, 0, 600, 440), func(ctrl *uiapp.Controller, reg map[dock.PanelID]dock.Panel) {
		if err := ctrl.LoadReferenceAircraft("5thgen"); err != nil {
			t.Fatalf("LoadReferenceAircraft(5thgen): %v", err)
		}
		ctrl.ShowRightDock = false
		if bp, ok := reg["blueprint_sheet"].(*panels.BlueprintSheetPanel); ok {
			bp.SetZoom(2.5)
		}
	}, true)

	// 6. Hollow Open Half-Shell Cockpit + Loop 2D Editor
	renderIDE("06_hollow_cockpit.png", "crop_hollow_cockpit.png", image.Rect(560, 320, 1160, 760), func(ctrl *uiapp.Controller, reg map[dock.PanelID]dock.Panel) {
		if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
			t.Fatalf("LoadReferenceAircraft(blank): %v", err)
		}
		ctrl.AddCanopyPrimitive()
		ctrl.SetLoopEditorOpen(true)
		ctrl.Camera.Snap(camera.PresetIso)
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, float64(w-330-356)/float64(h))
		}
	}, false)
}

func TestOpenShellAndNarrowHUDProofCrops(t *testing.T) {
	outDir := "/tmp/aperture-realism/crops"
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", outDir, err)
	}

	uiSchema, err := schema.LoadDefault()
	if err != nil {
		t.Fatalf("schema.LoadDefault: %v", err)
	}

	// 1. Half-screen 960x1080 narrow viewport HUD overlap proof
	{
		const w, h = 960, 1080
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
		if err := ctrl.LoadReferenceAircraft("5thgen"); err != nil {
			t.Fatalf("LoadReferenceAircraft(5thgen): %v", err)
		}
		ctrl.Shading = swrast.ShadingXRay
		ctrl.ShowLeftDock = false
		ctrl.ShowBottomDock = false
		ctrl.ShowRightDock = true
		ctrl.RebuildScene()

		th := theme.New()
		reg := panels.NewRegistry(ctrl)
		panels.SetRegistrySchema(reg, uiSchema)
		if vp, ok := reg["viewport"].(*panels.ViewportPanel); ok {
			defer vp.Close()
		}

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
		layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return reg["viewport"].Layout(gtx, th)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				rw := gtx.Dp(unit.Dp(320))
				rgtx := gtx
				rgtx.Constraints = layout.Exact(image.Pt(rw, gtx.Constraints.Max.Y))
				return reg["ide_propgrid"].Layout(rgtx, th)
			}),
		)
		if err := win.Frame(gtx.Ops); err != nil {
			t.Fatalf("win.Frame(narrow): %v", err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(narrow): %v", err)
		}
		savePNGCrop(t, img, image.Rect(0, 760, w, h), filepath.Join(outDir, "crop_hud_narrow_960.png"))
	}

	// 2. Open cockpit bay + open aft exhaust + 3D fuel pipes + air tunnels X-Ray proof
	{
		fus := model.FuselageSpec{
			ID:              "open_shell_fus",
			Name:            "fuselage",
			Role:            "fuselage",
			OpenAft:         true,
			OpenNose:        true,
			ShellThicknessM: 0.04,
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: 0.55, Height: 0.50, Shape: "ellipse"},
				{StationX: 2.0, Width: 1.15, Height: 0.95, Shape: "chine"},
				{StationX: 2.1, Width: 1.18, Height: 0.98, Shape: "chine", OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
				{StationX: 4.4, Width: 1.32, Height: 1.08, Shape: "chine", OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
				{StationX: 4.5, Width: 1.34, Height: 1.10, Shape: "chine"},
				{StationX: 8.5, Width: 1.28, Height: 1.05, Shape: "chine"},
				{StationX: 12.2, Width: 0.92, Height: 0.88, Shape: "ellipse"},
			},
		}
		canopy := model.FuselageSpec{
			ID:              "cockpit_canopy",
			Name:            "canopy",
			Role:            "canopy",
			OpenLoop:        true,
			OpenArcStartDeg: 0,
			OpenArcEndDeg:   180,
			ShellThicknessM: 0.025,
			Sections: []model.FuselageSection{
				{StationX: 2.05, CenterZ: 0.30, Width: 0.82, Height: 0.16, Shape: "ellipse"},
				{StationX: 3.10, CenterZ: 0.36, Width: 0.98, Height: 0.72, Shape: "ellipse"},
				{StationX: 4.45, CenterZ: 0.30, Width: 0.86, Height: 0.18, Shape: "ellipse"},
			},
		}
		ac := &model.AircraftModel{
			Geometry: model.GeometryTree{
				Fuselages: []model.FuselageSpec{fus, canopy},
			},
		}
		hw := &hardware.HardwareLayout{
			Items: []hardware.HardwareItem{
				{ID: "seat", CatalogID: "martin_baker_us16e", Name: "US16E Seat", Category: hardware.CategoryCockpit, Mount: hardware.MountInternal, PositionCAD: math3d.Vec3{X: 3.25, Y: 0, Z: 0.15}, LengthM: 0.9, WidthM: 0.56, HeightM: 0.95},
				{ID: "inlet", CatalogID: "intake_duct_cheek", Name: "Cheek Intake", Category: hardware.CategoryInletNozzle, Mount: hardware.MountInternal, Symmetric: true, PositionCAD: math3d.Vec3{X: 4.6, Y: 0.52, Z: -0.05}, LengthM: 1.8, WidthM: 0.38, HeightM: 0.36},
				{ID: "fuel", CatalogID: "fuselage_fuel_cell", Name: "Main Fuel Cell", Category: hardware.CategoryFuel, Mount: hardware.MountInternal, PositionCAD: math3d.Vec3{X: 6.4, Y: 0, Z: 0.0}, LengthM: 2.2, WidthM: 0.90, HeightM: 0.65, FuelCapacityKg: 1900},
				{ID: "eng", CatalogID: "m88_2", Name: "Safran M88-2", Category: hardware.CategoryEngine, Mount: hardware.MountInternal, PositionCAD: math3d.Vec3{X: 10.2, Y: 0, Z: 0.0}, LengthM: 3.53, WidthM: 0.70, HeightM: 0.70},
			},
		}
		primary := scene.BuildAircraftPreviewMesh(ac)
		sc := &scene.Scene{
			Primary:       primary,
			CompNames:     scene.BuildComponentNames(ac),
			HardwareParts: scene.BuildHardwareParts(hw, nil),
		}
		cam := camera.DefaultIso()
		cam.FitBBoxAspect(primary.BBox, 960.0/640.0)
		cam.Distance *= 0.88

		var outImg *image.RGBA
		if vk, err := gpuvk.New(); err == nil {
			defer vk.Close()
			if rendered, rErr := vk.Render(nil, sc, swrast.Options{
				Width:     960,
				Height:    640,
				Camera:    cam,
				Shading:   swrast.ShadingXRay,
				DarkTheme: true,
			}, 1); rErr == nil && rendered != nil {
				outImg = rendered
			}
		}
		if outImg == nil {
			fb := swrast.NewFramebuffer(960, 640)
			swrast.Render(fb, sc, swrast.Options{
				Width:     960,
				Height:    640,
				Camera:    cam,
				Shading:   swrast.ShadingXRay,
				DarkTheme: true,
			})
			outImg = fb.Image
		}
		savePNGCrop(t, outImg, outImg.Bounds(), filepath.Join(outDir, "crop_open_cockpit_xray.png"))
	}

	// 3. Standalone close-up 3/4 Vulkan 4x MSAA render of m88_2 industrial CAD engine
	{
		engItem := hardware.HardwareItem{
			ID:          "m88_proof",
			CatalogID:   "m88_2",
			Name:        "Safran M88-2",
			Category:    hardware.CategoryEngine,
			Mount:       hardware.MountExternal,
			PositionCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
			LengthM:     3.53,
			WidthM:      0.70,
			HeightM:     0.70,
		}
		spec, _ := hardware.Lookup("m88_2")
		parts := scene.BuildEngineParts(engItem, spec, 1001)
		bbox := math3d.EmptyBBox3()
		for _, p := range parts {
			if p.Mesh != nil {
				bbox.Expand(p.Mesh.BBox.Min)
				bbox.Expand(p.Mesh.BBox.Max)
			}
		}
		sc := &scene.Scene{
			Primary:       &scene.MeshBuffer{BBox: bbox},
			HardwareParts: parts,
		}
		cam := camera.DefaultIso()
		cam.FitBBoxAspect(bbox, 960.0/640.0)
		cam.Distance *= 0.80

		var outImg *image.RGBA
		if vk, err := gpuvk.New(); err == nil {
			defer vk.Close()
			if rendered, rErr := vk.Render(nil, sc, swrast.Options{
				Width:     960,
				Height:    640,
				Camera:    cam,
				Shading:   swrast.ShadingMatte,
				DarkTheme: true,
			}, 1); rErr == nil && rendered != nil {
				outImg = rendered
			}
		}
		if outImg == nil {
			fb := swrast.NewFramebuffer(960, 640)
			swrast.Render(fb, sc, swrast.Options{
				Width:     960,
				Height:    640,
				Camera:    cam,
				Shading:   swrast.ShadingMatte,
				DarkTheme: true,
			})
			outImg = fb.Image
		}
		savePNGCrop(t, outImg, outImg.Bounds(), filepath.Join(outDir, "crop_engine_cad_closeup.png"))
	}
}
