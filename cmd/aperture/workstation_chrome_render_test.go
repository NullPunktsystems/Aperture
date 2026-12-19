package main

import (
	"image"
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
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestWorkstationChromeGPUScreenshots(t *testing.T) {
	if os.Getenv("APERTURE_WAVE_H_SCREENSHOTS") == "" {
		t.Skip("set APERTURE_WAVE_H_SCREENSHOTS=1 to capture 1440x900 headless GPU screenshots")
	}

	outDir := "/tmp/wave_h_aperture"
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

	renderFrame := func(filename string, dark bool, openPalette bool) {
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

		if err := ctrl.LoadWorkstationPreset("arrow-x1"); err != nil {
			t.Fatalf("LoadWorkstationPreset(arrow-x1): %v", err)
		}
		ctrl.SelectedComp = 2
		ctrl.ShowLeftDock = true
		ctrl.ShowRightDock = true
		ctrl.PinFeatureComment("Cranked Arrow Wing", math3d.Vec3{X: 7.4, Y: 2.3, Z: 0.12}, "Verify Ti-6Al-4V root spar radius")
		ctrl.OpenBottomDrawerTab(uiapp.DrawerTabProblems)
		ctrl.Camera.Snap(camera.PresetIso)
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, float64(w-36-268-296)/float64(h-48-150-24))
		}

		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}

		reg := panels.NewRegistry(ctrl)
		panels.SetRegistrySchema(reg, uiSchema)
		if vp, ok := reg["viewport"].(*panels.ViewportPanel); ok {
			defer vp.Close()
		}

		featureTree := panels.NewFeatureTreePanel(ctrl)
		toolRail := panels.NewToolRail(ctrl)
		bottomDrawer := panels.NewBottomDrawer(ctrl)
		cmdPalette := panels.NewCommandPalette(ctrl, func(string) {})
		if openPalette {
			cmdPalette.Open()
		}

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		var clicks [32]widget.Clickable

		paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: gtx.Constraints.Max}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

		layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					// Row 1 (24dp): Menu Bar + Ctrl+K Quick Search + Preset + Docks + Theme
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						barH := gtx.Dp(unit.Dp(24))
						totalW := gtx.Constraints.Max.X
						paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
						paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(totalW, barH)}.Op())

						mgtx := gtx
						mgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

						var leftChildren []layout.FlexChild
						leftChildren = append(leftChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							iconPx := gtx.Dp(unit.Dp(16))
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
						menus := resolveTopMenus(ctrl.Runtime.Manifest.Menus, ctrl, nil)
						for i, m := range menus {
							lbl := m.Label
							clk := &clicks[i%8]
							leftChildren = append(leftChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.MenuBarItem(gtx, th, clk, lbl, false, nil)
							}))
						}
						leftChildren = append(leftChildren, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, barH)}
						}))
						leftChildren = append(leftChildren,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &clicks[10], "Search commands & parts (Ctrl+K)", openPalette, nil)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &clicks[11], ctrl.ActiveAircraftShortName()+" ▾", false, nil)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &clicks[12], "Explorer", true, nil)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &clicks[13], "Console", true, nil)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &clicks[14], "Inspector", true, nil)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								themeLbl := "Light"
								if !th.Dark {
									themeLbl = "Dark"
								}
								return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, &clicks[15], themeLbl, false, nil)
								})
							}),
						)
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(mgtx, leftChildren...)
					}),
					// Row 2 (24dp): Workbench Tabs
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						tabH := gtx.Dp(unit.Dp(24))
						totalW := gtx.Constraints.Max.X
						paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(totalW, tabH)}.Op())
						paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, tabH-1), Max: image.Pt(totalW, tabH)}.Op())
						tabs := []string{"3D", "Aero", "Prop", "Struct", "Stealth", "Flight", "Optimize", "Blueprints", "PLM"}
						children := make([]layout.FlexChild, 0, len(tabs)*2+1)
						for i, l := range tabs {
							lbl := l
							active := i == 0
							clk := &clicks[16+i]
							children = append(children,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return testWorkbenchTabCell(gtx, th, clk, lbl, active, tabH)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, tabH)}.Op())
									return layout.Dimensions{Size: image.Pt(1, tabH)}
								}),
							)
						}
						children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, tabH)}
						}))
						tgtx := gtx
						tgtx.Constraints = layout.Exact(image.Pt(totalW, tabH))
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(tgtx, children...)
					}),
					// Body: Tool Rail + Feature Tree + Viewport/Bottom Drawer + Inspector
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return toolRail.Layout(gtx, th)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lgtx := gtx
								lgtx.Constraints.Min.X = gtx.Dp(unit.Dp(268))
								lgtx.Constraints.Max.X = gtx.Dp(unit.Dp(268))
								return featureTree.Layout(lgtx, th)
							}),
							vHairline(th),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										wl := dock.DefaultLayout("cad_viewport_only")
										return wl.Root.Layout(gtx, th, reg)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return bottomDrawer.Layout(gtx, th)
									}),
								)
							}),
							vHairline(th),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								rgtx := gtx
								rgtx.Constraints.Min.X = gtx.Dp(unit.Dp(296))
								rgtx.Constraints.Max.X = gtx.Dp(unit.Dp(296))
								return reg["ide_propgrid"].Layout(rgtx, th)
							}),
						)
					}),
					// Status Bar (24dp)
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						barH := gtx.Dp(unit.Dp(24))
						totalW := gtx.Constraints.Max.X
						paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
						paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(totalW, 1)}.Op())
						sgtx := gtx
						sgtx.Constraints = layout.Exact(image.Pt(totalW, barH))
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.StatusCell(gtx, th, ctrl.SelectedComponentLabel(), th.Pal.AccentPrimary)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.StatusCell(gtx, th, "Vulkan 4x MSAA  |  Arrow-X1", th.Pal.AccentPrimary)
							}),
						)
					}),
				)
			}),
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				return cmdPalette.Layout(gtx, th)
			}),
		)

		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", filename, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", filename, err)
		}
		outPath := filepath.Join(outDir, filename)
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("os.Create(%s): %v", outPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("png.Encode(%s): %v", outPath, err)
		}
		f.Close()
		t.Logf("Captured %s", outPath)
	}

	renderFrame("aperture_workstation_full_dark.png", true, false)
	renderFrame("aperture_workstation_full_light.png", false, false)
	renderFrame("aperture_cmd_palette_dark.png", true, true)
}

func TestWaveIApertureProofScreenshots(t *testing.T) {
	outDir := os.Getenv("APERTURE_WAVE_I_PROOF_DIR")
	if outDir == "" {
		t.Skip("set APERTURE_WAVE_I_PROOF_DIR to capture Wave I proof screenshots")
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

	savePNG := func(win *headless.Window, w, h int, filename string) {
		t.Helper()
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", filename, err)
		}
		outPath := filepath.Join(outDir, filename)
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("os.Create(%s): %v", outPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			_ = f.Close()
			t.Fatalf("png.Encode(%s): %v", outPath, err)
		}
		_ = f.Close()
		t.Logf("Captured %s", outPath)
	}

	// 1. Start Screen (Dark, 1440x900)
	{
		const w, h = 1440, 900
		win, err := headless.NewWindow(w, h)
		if err != nil {
			t.Skipf("headless GPU window unavailable: %v", err)
			return
		}
		ctrl, err := uiapp.NewController(nil)
		if err != nil {
			win.Release()
			t.Fatalf("NewController: %v", err)
		}
		ss := panels.NewStartScreen(t.TempDir())
		th := theme.New()
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		ss.Layout(gtx, th, ctrl)
		if err := win.Frame(&ops); err != nil {
			ctrl.CancelBackgroundRefresh()
			win.Release()
			t.Fatalf("win.Frame(start): %v", err)
		}
		savePNG(win, w, h, "aperture_start_dark.png")
		ctrl.CancelBackgroundRefresh()
		win.Release()
	}

	renderWorkspace := func(filename string, w, h int, dark bool, expert bool) {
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

		if err := ctrl.LoadWorkstationPreset("arrow-x1"); err != nil {
			t.Fatalf("LoadWorkstationPreset(arrow-x1): %v", err)
		}
		if expert {
			ctrl.SetWorkspaceMode(uiapp.WorkspaceExpert)
			ctrl.SelectedComp = 2
			ctrl.ShowLeftDock = true
			ctrl.ShowRightDock = true
			ctrl.PinFeatureComment("Cranked Arrow Wing", math3d.Vec3{X: 7.4, Y: 2.3, Z: 0.12}, "Verify Ti-6Al-4V root spar radius")
			ctrl.OpenBottomDrawerTab(uiapp.DrawerTabProblems)
		} else {
			ctrl.SetWorkspaceMode(uiapp.WorkspaceStandard)
			ctrl.SelectedComp = 0
			ctrl.ShowLeftDock = false
			ctrl.ShowRightDock = true
		}

		leftW := 0
		if ctrl.ShowLeftDock {
			leftW = 240
			if w >= 1200 {
				leftW = 268
			}
		}
		rightW := 280
		if w >= 1200 {
			rightW = 296
		}
		bottomH := 26
		if expert {
			bottomH = 150
		}
		ctrl.Camera.Snap(camera.PresetIso)
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, float64(w-36-leftW-rightW)/float64(h-48-bottomH-24))
		}

		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}

		reg := panels.NewRegistry(ctrl)
		panels.SetRegistrySchema(reg, uiSchema)
		if vp, ok := reg["viewport"].(*panels.ViewportPanel); ok {
			defer vp.Close()
		}

		featureTree := panels.NewFeatureTreePanel(ctrl)
		toolRail := panels.NewToolRail(ctrl)
		bottomDrawer := panels.NewBottomDrawer(ctrl)

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		var clicks [32]widget.Clickable

		paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: gtx.Constraints.Max}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				barH := gtx.Dp(unit.Dp(24))
				totalW := gtx.Constraints.Max.X
				paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(totalW, barH)}.Op())
				mgtx := gtx
				mgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

				var leftChildren []layout.FlexChild
				leftChildren = append(leftChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					iconPx := gtx.Dp(unit.Dp(16))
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
				menus := resolveTopMenus(ctrl.Runtime.Manifest.Menus, ctrl, nil)
				for i, m := range menus {
					lbl := m.Label
					clk := &clicks[i%8]
					leftChildren = append(leftChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.MenuBarItem(gtx, th, clk, lbl, false, nil)
					}))
				}
				leftChildren = append(leftChildren, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, barH)}
				}))
				searchLbl := "Search (Ctrl+K)"
				if w >= 1200 {
					searchLbl = "Search commands & parts (Ctrl+K)"
				}
				leftChildren = append(leftChildren,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &clicks[10], searchLbl, false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &clicks[11], ctrl.ActiveAircraftShortName()+" ▾", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &clicks[12], "Explorer", ctrl.ShowLeftDock, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &clicks[13], "Console", expert, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &clicks[14], "Inspector", ctrl.ShowRightDock, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						themeLbl := "Light"
						if !th.Dark {
							themeLbl = "Dark"
						}
						return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &clicks[15], themeLbl, false, nil)
						})
					}),
				)
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(mgtx, leftChildren...)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				tabH := gtx.Dp(unit.Dp(24))
				totalW := gtx.Constraints.Max.X
				paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(totalW, tabH)}.Op())
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, tabH-1), Max: image.Pt(totalW, tabH)}.Op())
				tabs := []string{"3D", "Aero", "Prop", "Struct", "Stealth", "Flight", "Optimize", "Blueprints", "PLM"}
				children := make([]layout.FlexChild, 0, len(tabs)*2+1)
				for i, l := range tabs {
					lbl := l
					active := i == 0
					clk := &clicks[16+i]
					children = append(children,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return testWorkbenchTabCell(gtx, th, clk, lbl, active, tabH)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, tabH)}.Op())
							return layout.Dimensions{Size: image.Pt(1, tabH)}
						}),
					)
				}
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, tabH)}
				}))
				tgtx := gtx
				tgtx.Constraints = layout.Exact(image.Pt(totalW, tabH))
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(tgtx, children...)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				var cols []layout.FlexChild
				cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return toolRail.Layout(gtx, th)
				}))
				if ctrl.ShowLeftDock {
					cols = append(cols,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lgtx := gtx
							lgtx.Constraints.Min.X = gtx.Dp(unit.Dp(leftW))
							lgtx.Constraints.Max.X = gtx.Dp(unit.Dp(leftW))
							return featureTree.Layout(lgtx, th)
						}),
						vHairline(th),
					)
				}
				cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							wl := dock.DefaultLayout("cad_viewport_only")
							return wl.Root.Layout(gtx, th, reg)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return bottomDrawer.Layout(gtx, th)
						}),
					)
				}))
				if ctrl.ShowRightDock {
					cols = append(cols,
						vHairline(th),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							rgtx := gtx
							rgtx.Constraints.Min.X = gtx.Dp(unit.Dp(rightW))
							rgtx.Constraints.Max.X = gtx.Dp(unit.Dp(rightW))
							return reg["ide_propgrid"].Layout(rgtx, th)
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				barH := gtx.Dp(unit.Dp(24))
				totalW := gtx.Constraints.Max.X
				paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(totalW, 1)}.Op())
				sgtx := gtx
				sgtx.Constraints = layout.Exact(image.Pt(totalW, barH))
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, ctrl.SelectedComponentLabel(), th.Pal.TextSecondary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, "BUILDABLE", th.Pal.TextSecondary)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, "Vulkan 4x MSAA  |  Arrow-X1", th.Pal.TextSecondary)
					}),
				)
			}),
		)

		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", filename, err)
		}
		savePNG(win, w, h, filename)
	}

	renderWorkspace("aperture_first_run_dark.png", 1440, 900, true, false)
	renderWorkspace("aperture_first_run_light.png", 1440, 900, false, false)
	renderWorkspace("aperture_workstation_dark.png", 1440, 900, true, true)
	renderWorkspace("aperture_workstation_light.png", 1440, 900, false, true)
	renderWorkspace("aperture_workstation_1024_dark.png", 1024, 700, true, true)
	renderWorkspace("aperture_workstation_1024_light.png", 1024, 700, false, true)
}

func testWorkbenchTabCell(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, tabH int) layout.Dimensions {
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := components.Label(th, label)
		lbl.TextSize = unit.Sp(12)
		lbl.MaxLines = 1
		if active {
			lbl.Color = th.Pal.TextPrimary
		} else {
			lbl.Color = th.Pal.TextSecondary
		}
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		dims := layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(mgtx, func(gtx layout.Context) layout.Dimensions {
			return components.CenteredText(gtx, th, tabH, layout.Center, lbl)
		})
		w := dims.Size.X
		if active {
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, tabH-2), Max: image.Pt(w, tabH)}.Op())
		}
		return layout.Dimensions{Size: image.Pt(w, tabH)}
	})
}
