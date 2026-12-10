// Package panels implements all interactive engineering workbench panels for
// AeroSym's 7 Native UI IDE modes (CAD, Aero, Struct/Prop, 6-DOF/FBW,
// Blueprint Studio, AI/MCP Co-Engineer, and Stealth & Radar).
package panels

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/render/camera"
	"github.com/cinderflaer/aerosym/pkg/render/swrast"
)

// NewRegistry builds all workbench panels wired to ctrl.
func NewRegistry(ctrl *app.Controller) map[dock.PanelID]dock.Panel {
	return map[dock.PanelID]dock.Panel{
		"viewport":           &ViewportPanel{ctrl: ctrl},
		"component_tree":     &ComponentTreePanel{ctrl: ctrl},
		"property_inspector": &PropertyInspectorPanel{ctrl: ctrl},
		"aero_deck":          &AeroDeckPanel{ctrl: ctrl},
		"aero_polars":        &AeroPolarPanel{ctrl: ctrl},
		"prop_schematic":     &PropSchematicPanel{ctrl: ctrl},
		"struct_vn":          &StructVnPanel{ctrl: ctrl},
		"flight_pfd":         &FlightPFDPanel{ctrl: ctrl},
		"fcs_graph":          &FCSGraphPanel{ctrl: ctrl},
		"flight_telemetry":   &TelemetryStripPanel{ctrl: ctrl},
		"flight_splane":      &SPlanePanel{ctrl: ctrl},
		"blueprint_sheet":    &BlueprintSheetPanel{ctrl: ctrl, zoom: 1.0, showOML: true, showDims: true, showChrome: true, showStruct: true},
		"blueprint_dfm":      &BlueprintDFMPanel{ctrl: ctrl},
		"mcp_review":         &MCPReviewPanel{ctrl: ctrl},
		"radar_rcs_polar":    &RadarRCSPolarPanel{ctrl: ctrl},
		"radar_bvr_audit":    &RadarBVRAuditPanel{ctrl: ctrl},
		"evo_studio":         &EvoStudioPanel{ctrl: ctrl},
	}
}

type viewportCacheKey struct {
	sceneVersion   uint64
	camera         camera.State
	shading        swrast.ShadingMode
	colormap       string
	showMachCone   bool
	showRCSOverlay bool
	sliceActive    bool
	sliceX         float32
	physW          int
	physH          int
	darkTheme      bool
}

// ViewportPanel renders the physical-pixel 1:1 3D CAD/Aero viewport with cached
// software rasterization (<1ms static frames), orbit, pan, zoom, slice & picking.
type ViewportPanel struct {
	ctrl       *app.Controller
	fb         *swrast.Framebuffer
	cacheValid bool
	cacheKey   viewportCacheKey
	cachedOp   paint.ImageOp
	lastAspect float64

	dragging  bool
	panMode   bool
	lastPos   f32.Point
	btnMatte  widget.Clickable
	btnWire   widget.Clickable
	btnCp     widget.Clickable
	btnRCS    widget.Clickable
	btnFront  widget.Clickable
	btnSide   widget.Clickable
	btnTop    widget.Clickable
	btnIso    widget.Clickable
	btnFit    widget.Clickable
	btnSlice  widget.Clickable
	btnMachCn widget.Clickable
}

func (p *ViewportPanel) ID() dock.PanelID { return "viewport" }
func (p *ViewportPanel) Title() string    { return "3D CAD / Aero Viewport" }

func (p *ViewportPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					toggleBtn(gtx, th, &p.btnMatte, "Matte", !p.ctrl.ShowRCSOverlay && p.ctrl.Shading == swrast.ShadingMatte, func() {
						p.ctrl.ShowRCSOverlay = false
						p.ctrl.Shading = swrast.ShadingMatte
						p.ctrl.RebuildScene()
					}),
					toggleBtn(gtx, th, &p.btnWire, "Wire", !p.ctrl.ShowRCSOverlay && p.ctrl.Shading == swrast.ShadingWireframeHLR, func() {
						p.ctrl.ShowRCSOverlay = false
						p.ctrl.Shading = swrast.ShadingWireframeHLR
						p.ctrl.RebuildScene()
					}),
					toggleBtn(gtx, th, &p.btnCp, "Cp", !p.ctrl.ShowRCSOverlay && p.ctrl.Shading == swrast.ShadingColormap, func() {
						p.ctrl.ShowRCSOverlay = false
						p.ctrl.Colormap = "coolwarm"
						p.ctrl.Shading = swrast.ShadingColormap
						p.ctrl.RebuildScene()
					}),
					toggleBtn(gtx, th, &p.btnRCS, "RCS", p.ctrl.ShowRCSOverlay && p.ctrl.Shading == swrast.ShadingColormap, func() {
						p.ctrl.ShowRCSOverlay = true
						p.ctrl.Colormap = "turbo"
						p.ctrl.Shading = swrast.ShadingColormap
						p.ctrl.RebuildScene()
					}),
					toolBtn(gtx, th, &p.btnFront, "Front", func() {
						p.ctrl.Camera.Snap(camera.PresetFront)
						p.ctrl.MarkDirty(app.DirtyCamera)
					}),
					toolBtn(gtx, th, &p.btnSide, "Side", func() {
						p.ctrl.Camera.Snap(camera.PresetRight)
						p.ctrl.MarkDirty(app.DirtyCamera)
					}),
					toolBtn(gtx, th, &p.btnTop, "Top", func() {
						p.ctrl.Camera.Snap(camera.PresetTop)
						p.ctrl.MarkDirty(app.DirtyCamera)
					}),
					toolBtn(gtx, th, &p.btnIso, "Iso", func() {
						p.ctrl.Camera.Snap(camera.PresetIso)
						p.ctrl.MarkDirty(app.DirtyCamera)
					}),
					toolBtn(gtx, th, &p.btnFit, "Fit", func() {
						if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
							asp := p.lastAspect
							if asp <= 0 {
								asp = 1.5
							}
							p.ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, asp)
							p.ctrl.MarkDirty(app.DirtyCamera)
						}
					}),
					toggleBtn(gtx, th, &p.btnSlice, "Slice", p.ctrl.SliceActive, func() {
						p.ctrl.SliceActive = !p.ctrl.SliceActive
						if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
							p.ctrl.SliceX = float32((sc.Primary.BBox.Min.X + sc.Primary.BBox.Max.X) * 0.5)
						}
						p.ctrl.MarkDirty(app.DirtyCamera)
					}),
					toggleBtn(gtx, th, &p.btnMachCn, "Mach Cone", p.ctrl.ShowMachCone, func() {
						p.ctrl.ShowMachCone = !p.ctrl.ShowMachCone
						p.ctrl.RebuildScene()
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			physW, physH := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
			if physW < 8 || physH < 8 {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			}
			aspect := float64(physW) / float64(physH)
			if p.lastAspect == 0 {
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, aspect)
				}
			}
			p.lastAspect = aspect
			area := clip.Rect{Max: image.Pt(physW, physH)}.Push(gtx.Ops)
			event.Op(gtx.Ops, p)
			for {
				ev, ok := gtx.Event(pointer.Filter{
					Target: p,
					Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Scroll,
				})
				if !ok {
					break
				}
				if pe, ok := ev.(pointer.Event); ok {
					switch pe.Kind {
					case pointer.Press:
						p.dragging = true
						p.panMode = pe.Buttons.Contain(pointer.ButtonSecondary) || pe.Buttons.Contain(pointer.ButtonTertiary)
						p.lastPos = pe.Position
						if !p.panMode && p.fb != nil {
							compID, _ := p.fb.PickAt(int(pe.Position.X), int(pe.Position.Y))
							if compID != 0 {
								p.ctrl.SelectedComp = compID
								p.ctrl.RebuildScene()
							}
						}
					case pointer.Drag:
						if p.dragging {
							if p.panMode {
								dxNorm := float64(pe.Position.X-p.lastPos.X) / float64(max(physW, 1))
								dyNorm := float64(pe.Position.Y-p.lastPos.Y) / float64(max(physH, 1))
								p.ctrl.Camera.Pan(dxNorm, dyNorm)
							} else {
								dx := float64(pe.Position.X-p.lastPos.X) * 0.008
								dy := float64(pe.Position.Y-p.lastPos.Y) * 0.008
								p.ctrl.Camera.Orbit(-dx, dy)
							}
							p.lastPos = pe.Position
							p.ctrl.MarkDirty(app.DirtyCamera)
						}
					case pointer.Release:
						p.dragging = false
						p.panMode = false
					case pointer.Scroll:
						if pe.Scroll.Y > 0 {
							p.ctrl.Camera.Zoom(1.12)
						} else if pe.Scroll.Y < 0 {
							p.ctrl.Camera.Zoom(0.89)
						}
						p.ctrl.MarkDirty(app.DirtyCamera)
					}
				}
			}

			key := viewportCacheKey{
				sceneVersion:   p.ctrl.SceneVersion(),
				camera:         p.ctrl.Camera,
				shading:        p.ctrl.Shading,
				colormap:       p.ctrl.Colormap,
				showMachCone:   p.ctrl.ShowMachCone,
				showRCSOverlay: p.ctrl.ShowRCSOverlay,
				sliceActive:    p.ctrl.SliceActive,
				sliceX:         p.ctrl.SliceX,
				physW:          physW,
				physH:          physH,
				darkTheme:      th.Dark,
			}

			if !p.cacheValid || p.cacheKey != key || p.fb == nil {
				if p.fb == nil || p.fb.Width != physW || p.fb.Height != physH {
					p.fb = swrast.NewFramebuffer(physW, physH)
				}
				var slicePtr *[4]float32
				if p.ctrl.SliceActive {
					sp := [4]float32{1, 0, 0, -p.ctrl.SliceX}
					slicePtr = &sp
				}
				swrast.Render(p.fb, p.ctrl.Scene(), swrast.Options{
					Width:        physW,
					Height:       physH,
					Camera:       p.ctrl.Camera,
					Shading:      p.ctrl.Shading,
					ColormapName: p.ctrl.Colormap,
					ShowColorbar: p.ctrl.Shading == swrast.ShadingColormap,
					ShowMarkers:  true,
					ShowTriad:    true,
					SlicePlane:   slicePtr,
					DarkTheme:    th.Dark,
				})
				p.cachedOp = paint.NewImageOp(p.fb.Image)
				p.cacheKey = key
				p.cacheValid = true
			}

			p.cachedOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			area.Pop()
			return layout.Dimensions{Size: image.Pt(physW, physH)}
		}),
	)
}

func toolBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, fn func()) layout.FlexChild {
	return toggleBtn(gtx, th, clk, label, false, fn)
}

func toggleBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, fn func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		for clk.Clicked(gtx) {
			fn()
		}
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			btn := material.Button(th.Mat, clk, label)
			btn.TextSize = unit.Sp(10)
			btn.CornerRadius = unit.Dp(4)
			btn.Inset = layout.Inset{Left: unit.Dp(7), Right: unit.Dp(7), Top: unit.Dp(3), Bottom: unit.Dp(3)}
			if active {
				btn.Background = th.Pal.AccentPrimary
				btn.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
			} else {
				btn.Background = th.Pal.BgElevated
				btn.Color = th.Pal.TextPrimary
			}
			return btn.Layout(gtx)
		})
	})
}

func accentBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, bg color.NRGBA, fn func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		for clk.Clicked(gtx) {
			fn()
		}
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			btn := material.Button(th.Mat, clk, label)
			btn.TextSize = unit.Sp(10)
			btn.CornerRadius = unit.Dp(4)
			btn.Inset = layout.Inset{Left: unit.Dp(7), Right: unit.Dp(7), Top: unit.Dp(3), Bottom: unit.Dp(3)}
			btn.Background = bg
			btn.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
			return btn.Layout(gtx)
		})
	})
}

func stepperRow(gtx layout.Context, th *theme.Theme, label, value string, decClk, incClk *widget.Clickable, onDec, onInc func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, label+": "+value)
					lbl.TextSize = unit.Sp(10)
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				toolBtn(gtx, th, decClk, "-", onDec),
				toolBtn(gtx, th, incClk, "+", onInc),
			)
		})
	})
}

func sectionHeader(gtx layout.Context, th *theme.Theme, title string) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, title)
			lbl.TextSize = unit.Sp(10)
			lbl.Color = th.Pal.SelectionCAD
			return lbl.Layout(gtx)
		})
	})
}

func textLinesPanel(gtx layout.Context, th *theme.Theme, lines []string) layout.Dimensions {
	children := make([]layout.FlexChild, 0, len(lines))
	for _, line := range lines {
		txt := line
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, txt)
			lbl.TextSize = unit.Sp(11)
			lbl.Color = th.Pal.TextPrimary
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2)}.Layout(gtx, lbl.Layout)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
