package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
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
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestCustomGPUNameWorkstationOverride(t *testing.T) {
	const customGPU = "NVIDIA RTX PRO 6000 Blackwell Workstation"
	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
		CustomGPUName:    customGPU,
		CustomGPUVRAMGB:  96,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	wantLabel := "Vulkan: " + customGPU + " (4x MSAA)"
	if got := ctrl.FormatRenderBackendLabel("Vulkan: AMD Radeon RX 9060 XT (4x MSAA)"); got != wantLabel {
		t.Fatalf("FormatRenderBackendLabel = %q, want %q", got, wantLabel)
	}
	if ctrl.RenderBackendLabel != wantLabel {
		t.Fatalf("initial RenderBackendLabel = %q, want %q", ctrl.RenderBackendLabel, wantLabel)
	}
	evo := ctrl.EvoSnapshot()
	if !evo.GPUProbe.Available || evo.GPUProbe.DeviceName != customGPU {
		t.Fatalf("Evo GPUProbe = %+v, want Available=true DeviceName=%q", evo.GPUProbe, customGPU)
	}
	if evo.GPUProbe.VRAMBytes != 96<<30 {
		t.Fatalf("Evo GPUProbe.VRAMBytes = %d, want %d", evo.GPUProbe.VRAMBytes, uint64(96)<<30)
	}

	outPath := os.Getenv("APERTURE_WORKSTATION_SHOT")
	if strings.TrimSpace(outPath) == "" {
		return
	}

	projPath := filepath.Join("..", "..", "examples", "nara-x1", "nara_x1.aperture")
	bundle, err := storage.LoadProjectBundleFile(projPath)
	if err != nil {
		t.Fatalf("LoadProjectBundleFile(%s): %v", projPath, err)
	}
	if err := ctrl.ApplyProjectBundle(bundle, projPath, "", 0, false, nil); err != nil {
		t.Fatalf("ApplyProjectBundle: %v", err)
	}
	ctrl.RebuildScene()
	ctrl.ShowLeftDock = false
	ctrl.ShowBottomDock = false
	ctrl.ShowRightDock = true
	ctrl.ViewportShading = gpuvk.ShadingPBRWithEdges

	const w, h = 1920, 1080
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Skipf("headless GPU window unavailable: %v", err)
		return
	}
	defer win.Release()

	ctrl.Camera.Snap(camera.PresetIso)
	if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
		ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, float64(w-296)/float64(h-60))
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

	th := theme.New()
	reg := panels.NewRegistry(ctrl)
	panels.SetRegistrySchema(reg, uiSchema)
	if vp, ok := reg["viewport"].(*panels.ViewportPanel); ok {
		defer vp.Close()
	}
	var dummyClicks [24]widget.Clickable

	var ops op.Ops
	for pass := 0; pass < 3; pass++ {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(w, h)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: gtx.Constraints.Max}.Op())
		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				barH := gtx.Dp(unit.Dp(32))
				totalW := gtx.Constraints.Max.X
				paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(totalW, barH)}.Op())
				mgtx := gtx
				mgtx.Constraints = layout.Exact(image.Pt(totalW, barH))
				children := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							if appIconSize.X <= 0 {
								return layout.Dimensions{}
							}
							sz := gtx.Dp(unit.Dp(18))
							sc := float32(sz) / float32(appIconSize.X)
							st := op.Affine(f32.AffineId().Scale(f32.Pt(0, 0), f32.Pt(sc, sc))).Push(gtx.Ops)
							appIconOp.Add(gtx.Ops)
							paint.PaintOp{}.Add(gtx.Ops)
							st.Pop()
							return layout.Dimensions{Size: image.Pt(sz, sz)}
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &dummyClicks[0], "File", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &dummyClicks[1], "View", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &dummyClicks[2], "Tools", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &dummyClicks[3], ctrl.ActiveAircraftShortName()+" v", false, nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
				}
				wsTabs := []string{"3D", "Aero", "Prop", "Struct", "Stealth", "Flight", "Optimize", "Blueprints", "PLM"}
				for i, lbl := range wsTabs {
					l := lbl
					active := i == 0
					clk := &dummyClicks[(4+i)%len(dummyClicks)]
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(1), Right: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, clk, l, active, nil)
						})
					}))
				}
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
				}))
				for i, db := range []struct {
					label  string
					active bool
				}{
					{"Explorer", ctrl.ShowLeftDock},
					{"Loop 2D", ctrl.ShowLoopEditor},
					{"DFM/Console", ctrl.ShowBottomDock},
					{"Inspector", ctrl.ShowRightDock},
				} {
					b := db
					clk := &dummyClicks[(14+i)%len(dummyClicks)]
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(1), Right: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, clk, b.label, b.active, nil)
						})
					}))
				}
				children = append(children,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &dummyClicks[20], "Light", false, nil)
						})
					}),
				)
				return layout.W.Layout(mgtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Pt(totalW, 0)
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				wPx := gtx.Dp(unit.Dp(296))
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return reg["viewport"].Layout(gtx, th)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, gtx.Constraints.Max.Y)}.Op())
						return layout.Dimensions{Size: image.Pt(1, gtx.Constraints.Max.Y)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						rgtx := gtx
						rgtx.Constraints.Min.X = wPx
						rgtx.Constraints.Max.X = wPx
						return reg["ide_propgrid"].Layout(rgtx, th)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				barH := gtx.Dp(unit.Dp(26))
				totalW := gtx.Constraints.Max.X
				paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(totalW, 1)}.Op())
				sgtx := gtx
				sgtx.Constraints = layout.Exact(image.Pt(totalW, barH))
				bRep := ctrl.BuildabilitySnapshot()
				bLabel, bCol := "BUILDABLE", th.Pal.StatusNominal
				if bRep.Status == dfm.StatusUnbuildable {
					bLabel, bCol = "UNBUILDABLE", th.Pal.StatusCritical
				} else if bRep.Status == dfm.StatusWarnings {
					bLabel, bCol = "WARNINGS", th.Pal.StatusCaution
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, ctrl.SelectedComponentLabel(), th.Pal.AccentPrimary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, bLabel, bCol)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, "Drag: Orbit · R-Drag: Pan · Shift+Drag: Box · Scroll: Zoom", color.NRGBA{})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, ctrl.RenderBackendLabel, th.Pal.AccentPrimary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, "Server: Local Integrated (1)", th.Pal.StatusNominal)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusCell(gtx, th, "Units: SI", color.NRGBA{})
					}),
				)
			}),
		)
		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame pass %d: %v", pass, err)
		}
	}
	_ = dock.PanelID("")

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := win.Screenshot(img); err != nil {
		t.Fatalf("win.Screenshot: %v", err)
	}
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create %s: %v", outPath, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
}
