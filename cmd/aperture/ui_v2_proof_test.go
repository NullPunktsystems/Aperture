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
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestApertureUIV2ProofScreenshots(t *testing.T) {
	if os.Getenv("APERTURE_UI_V2_SCREENSHOTS") == "" {
		t.Skip("set APERTURE_UI_V2_SCREENSHOTS=1 to capture UI v2 verification PNGs")
	}

	outDir := "/tmp/verify_aperture_v2"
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

	capture := func(filename string, configure func(ctrl *uiapp.Controller, vp *panels.ViewportPanel)) {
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
		ctrl.ShowLeftDock = false
		ctrl.ShowRightDock = true
		ctrl.SetBottomDrawerExpanded(false)

		reg := panels.NewRegistry(ctrl)
		panels.SetRegistrySchema(reg, uiSchema)
		vp, _ := reg["viewport"].(*panels.ViewportPanel)
		if vp != nil {
			defer vp.Close()
		}

		if configure != nil {
			configure(ctrl, vp)
		}

		th := theme.New()
		toolRail := panels.NewToolRail(ctrl)
		bottomDrawer := panels.NewBottomDrawer(ctrl)
		var clicks [32]widget.Clickable
		var rightSplitter components.DragSplitter

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				barH := gtx.Dp(unit.Dp(26))
				totalW := gtx.Constraints.Max.X
				paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(totalW, barH)}.Op())
				hgtx := gtx
				hgtx.Constraints = layout.Exact(image.Pt(totalW, barH))
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(hgtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if appIconSize.X <= 0 {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							sz := gtx.Dp(unit.Dp(16))
							st := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(float32(sz)/float32(appIconSize.X), float32(sz)/float32(appIconSize.Y)))).Push(gtx.Ops)
							appIconOp.Add(gtx.Ops)
							paint.PaintOp{}.Add(gtx.Ops)
							st.Pop()
							return layout.Dimensions{Size: image.Pt(sz, sz)}
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.MenuBarItem(gtx, th, &clicks[0], "File", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.MenuBarItem(gtx, th, &clicks[1], "Edit", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.MenuBarItem(gtx, th, &clicks[2], "View", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.MenuBarItem(gtx, th, &clicks[3], "Geometry", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.MenuBarItem(gtx, th, &clicks[4], "Analysis", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.MenuBarItem(gtx, th, &clicks[5], "Tools", false, nil)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, barH)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &clicks[12], "Explorer", ctrl.ShowLeftDock, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &clicks[13], "Inspector", ctrl.ShowRightDock, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &clicks[14], "Light", false, nil)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				tabH := gtx.Dp(unit.Dp(26))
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
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							var dx int
							return rightSplitter.LayoutVertical(gtx, th, &dx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							rgtx := gtx
							rgtx.Constraints.Min.X = gtx.Dp(unit.Dp(300))
							rgtx.Constraints.Max.X = gtx.Dp(unit.Dp(300))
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
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, "Vulkan 4x MSAA", th.Pal.TextSecondary)
					}),
				)
			}),
		)

		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", filename, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", filename, err)
		}
		f, err := os.Create(filepath.Join(outDir, filename))
		if err != nil {
			t.Fatalf("Create(%s): %v", filename, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("png.Encode(%s): %v", filename, err)
		}
	}

	// 1. Header optical centering + Signal Orange SVG tool rail + clean aircraft (no CG/NP spheres).
	capture("aperture_v2_header_rail_dark.png", func(ctrl *uiapp.Controller, vp *panels.ViewportPanel) {
		ctrl.Viewport.ShowCGNP = false
		ctrl.Camera.Snap(camera.PresetIso)
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, 1100.0/760.0)
		}
	})

	// 2. Hardware & Systems 2-column popup with live 3D F119-PW-100 preview.
	capture("aperture_v2_hw_preview_dark.png", func(ctrl *uiapp.Controller, vp *panels.ViewportPanel) {
		ctrl.Viewport.ShowCGNP = false
		if vp != nil {
			vp.SetHardwareMenuOpen(true)
			vp.SelectHardwarePreview("f119_pw_100")
		}
	})

	// 3. Interactive 3D ViewCube with hovered TOP face highlighted in Signal Orange.
	capture("aperture_v2_viewcube_hover_dark.png", func(ctrl *uiapp.Controller, vp *panels.ViewportPanel) {
		ctrl.Viewport.ShowCGNP = false
		ctrl.Camera.Snap(camera.PresetIso)
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, 1100.0/760.0)
		}
		if vp != nil {
			vp.SetViewCubeHoverFace("TOP")
		}
	})

	// 4. Blank 0-part aircraft centered dead-on (0, 0, 0).
	capture("aperture_v2_blank_origin_dark.png", func(ctrl *uiapp.Controller, vp *panels.ViewportPanel) {
		blank := &model.AircraftModel{}
		blank.Meta.ID = "blank_empty_proof"
		blank.Meta.Name = "Blank Canvas"
		if err := ctrl.SetModel(blank); err != nil {
			t.Fatalf("SetModel(blank): %v", err)
		}
		if ctrl.Camera.Target.Norm() > 1e-6 {
			t.Fatalf("blank canvas camera Target = %+v, want (0,0,0)", ctrl.Camera.Target)
		}
	})
}
