// Package panels implements all interactive engineering workbench panels for
// AeroSym's 5 modern workspaces (Model, Analyze, Fly, Optimize, Export).
package panels

import (
	"fmt"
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
	"github.com/cinderflaer/aerosym/internal/ui/components"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/schema"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/model"
	"github.com/cinderflaer/aerosym/pkg/render/camera"
	"github.com/cinderflaer/aerosym/pkg/render/gpuvk"
	"github.com/cinderflaer/aerosym/pkg/render/pick"
	"github.com/cinderflaer/aerosym/pkg/render/swrast"
)

// SchemaConsumer is implemented by schema-driven IDE dock panels so live
// schema reloads propagate cleanly without rebuilding the registry.
type SchemaConsumer interface {
	SetSchema(sc *schema.UISchema)
}

// SetRegistrySchema pushes a freshly loaded or reloaded UISchema to all panels
// in the registry that implement SchemaConsumer.
func SetRegistrySchema(reg map[dock.PanelID]dock.Panel, sc *schema.UISchema) {
	if sc == nil {
		return
	}
	for _, p := range reg {
		if scPanel, ok := p.(SchemaConsumer); ok {
			scPanel.SetSchema(sc)
		}
	}
}

// NewRegistry builds all workbench panels wired to ctrl.
func NewRegistry(ctrl *app.Controller) map[dock.PanelID]dock.Panel {
	defSchema, _ := schema.LoadDefault()
	return map[dock.PanelID]dock.Panel{
		"viewport":           newViewportPanel(ctrl),
		"component_tree":     &ComponentTreePanel{ctrl: ctrl},
		"property_inspector": &PropertyInspectorPanel{ctrl: ctrl},
		"ide_explorer":       NewIDEExplorerPanel(ctrl, defSchema),
		"ide_structure":      NewIDEStructurePanel(ctrl),
		"ide_propgrid":       NewIDEPropertyGridPanel(ctrl, defSchema),
		"ide_utility":        NewIDEUtilityPanel(ctrl),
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
		"plm_requirements":   &PLMRequirementsPanel{ctrl: ctrl},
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
	ssaa2x         bool
	fxaa           bool
}

// ViewportPanel renders the physical-pixel 1:1 pure, unobstructed 3D CAD/CAE
// viewport using hardware Vulkan 4x MSAA (gpuvk) as primary backend with
// automatic fallback to cached software rasterization (swrast). All viewport
// controls live in the docked top tool ribbon and bottom status bar.
type ViewportPanel struct {
	ctrl       *app.Controller
	vk         *gpuvk.Renderer
	vkTried    bool
	vkImg      *image.RGBA
	fb         *swrast.Framebuffer
	cacheValid bool
	cacheKey   viewportCacheKey
	cachedOp   paint.ImageOp
	lastAspect float64

	dragging    bool
	panMode     bool
	gizmoAxis   int // -1 = none, 0=X, 1=Y, 2=Z
	gizmoAccumM float64
	lastPos     f32.Point
}

func newViewportPanel(ctrl *app.Controller) *ViewportPanel {
	p := &ViewportPanel{ctrl: ctrl, gizmoAxis: -1}
	p.ensureVulkan()
	return p
}

func (p *ViewportPanel) ensureVulkan() {
	if p.vkTried {
		return
	}
	p.vkTried = true
	if r, err := gpuvk.New(); err == nil {
		p.vk = r
		if p.ctrl != nil {
			p.ctrl.RenderBackendLabel = r.StatusLabel()
		}
		return
	}
	if p.ctrl != nil && p.ctrl.RenderBackendLabel == "" {
		p.ctrl.RenderBackendLabel = "CPU: swrast (SSAA)"
	}
}

func (p *ViewportPanel) pickAt(x, y int) (uint32, uint32) {
	if p.vk != nil {
		return p.vk.PickAt(x, y)
	}
	if p.fb != nil {
		return p.fb.PickAt(x, y)
	}
	return 0, 0
}

func (p *ViewportPanel) ID() dock.PanelID { return "viewport" }
func (p *ViewportPanel) Title() string    { return "3D Viewport" }

func (p *ViewportPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ensureVulkan()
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
				p.gizmoAxis = -1
				p.gizmoAccumM = 0
				p.panMode = pe.Buttons.Contain(pointer.ButtonSecondary) || pe.Buttons.Contain(pointer.ButtonTertiary)
				p.lastPos = pe.Position
				if !p.panMode {
					compID, _ := p.pickAt(int(pe.Position.X), int(pe.Position.Y))
					if axis, isGizmo := pick.IsGizmoComp(compID); isGizmo && p.ctrl.SelectedComp > 0 {
						p.gizmoAxis = axis
						p.ctrl.ActiveGizmoAxis = axis
						p.ctrl.RebuildScene()
					} else if compID != 0 {
						p.ctrl.SelectedComp = compID
						p.ctrl.RebuildScene()
					}
				}
			case pointer.Drag:
				if p.gizmoAxis >= 0 {
					dxPx := float64(pe.Position.X - p.lastPos.X)
					dyPx := float64(pe.Position.Y - p.lastPos.Y)
					scale := p.ctrl.Camera.Distance * 0.0025
					deltaM := dxPx * scale
					if p.gizmoAxis == 2 {
						deltaM = -dyPx * scale
					}
					p.gizmoAccumM += deltaM
					p.lastPos = pe.Position
					p.applyGizmoDrag(p.gizmoAxis, deltaM)
				} else if p.dragging {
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
				if p.gizmoAxis >= 0 {
					p.gizmoAxis = -1
					p.ctrl.ActiveGizmoAxis = -1
					p.ctrl.RebuildScene()
				}
				p.dragging = false
				p.panMode = false
				p.ctrl.MarkDirty(app.DirtyCamera)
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

	interactive := p.dragging || p.gizmoAxis >= 0 || p.ctrl.Animating
	useSSAA := p.vk == nil && !interactive
	useFXAA := p.vk == nil && interactive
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
		ssaa2x:         useSSAA,
		fxaa:           useFXAA,
	}

	needRender := !p.cacheValid || p.cacheKey != key || (p.vk == nil && p.fb == nil) || (p.vk != nil && p.vkImg == nil)
	if needRender {
		var slicePtr *[4]float32
		if p.ctrl.SliceActive {
			sp := [4]float32{1, 0, 0, -p.ctrl.SliceX}
			slicePtr = &sp
		}
		opts := swrast.Options{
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
			HalfRes:      false,
			SSAA2x:       useSSAA,
			FXAA:         useFXAA,
		}
		var outImg *image.RGBA
		if p.vk != nil {
			if img, err := p.vk.Render(p.vkImg, p.ctrl.Scene(), opts, p.ctrl.SceneVersion()); err == nil {
				p.vkImg = img
				outImg = img
			} else {
				// Graceful runtime fallback to software rasterizer
				_ = p.vk.Close()
				p.vk = nil
				p.ctrl.RenderBackendLabel = "CPU: swrast (SSAA)"
			}
		}
		if outImg == nil {
			if p.fb == nil || p.fb.Width != physW || p.fb.Height != physH {
				p.fb = swrast.NewFramebuffer(physW, physH)
			}
			swrast.Render(p.fb, p.ctrl.Scene(), opts)
			outImg = p.fb.Image
		}
		p.cachedOp = paint.NewImageOp(outImg)
		p.cacheKey = key
		p.cacheValid = true
	}

	p.cachedOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	area.Pop()
	return layout.Dimensions{Size: image.Pt(physW, physH)}
}

func (p *ViewportPanel) applyGizmoDrag(axis int, deltaM float64) {
	if deltaM == 0 {
		return
	}
	cur := p.ctrl.Store.Snapshot()
	sel := int(p.ctrl.SelectedComp)
	if sel <= 0 {
		return
	}
	nFus := len(cur.Geometry.Fuselages)
	axisName := [3]string{"X", "Y", "Z"}[axis]
	if sel <= nFus {
		fIdx := sel - 1
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("gizmo-fus-%d-%s", fIdx, axisName),
			Desc:  fmt.Sprintf("Move %s %+.2fm along %s", cur.Geometry.Fuselages[fIdx].Name, deltaM, axisName),
			Paths: []string{"geometry.fuselages"},
			DoFn: func(m *model.AircraftModel) error {
				if fIdx < len(m.Geometry.Fuselages) {
					for i := range m.Geometry.Fuselages[fIdx].Sections {
						if axis == 0 {
							m.Geometry.Fuselages[fIdx].Sections[i].StationX += deltaM
						} else if axis == 2 {
							m.Geometry.Fuselages[fIdx].Sections[i].CenterZ += deltaM
						}
					}
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if fIdx < len(m.Geometry.Fuselages) {
					for i := range m.Geometry.Fuselages[fIdx].Sections {
						if axis == 0 {
							m.Geometry.Fuselages[fIdx].Sections[i].StationX -= deltaM
						} else if axis == 2 {
							m.Geometry.Fuselages[fIdx].Sections[i].CenterZ -= deltaM
						}
					}
				}
				return nil
			},
		}
		_ = p.ctrl.CommitEditInteractive(cmd)
		return
	}
	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("gizmo-wing-%d-%s", wIdx, axisName),
		Desc:  fmt.Sprintf("Move %s %+.2fm along %s", cur.Geometry.Wings[wIdx].Name, deltaM, axisName),
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				switch axis {
				case 0:
					m.Geometry.Wings[wIdx].OriginCAD.X += deltaM
				case 1:
					m.Geometry.Wings[wIdx].OriginCAD.Y += deltaM
				case 2:
					m.Geometry.Wings[wIdx].OriginCAD.Z += deltaM
				}
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				switch axis {
				case 0:
					m.Geometry.Wings[wIdx].OriginCAD.X -= deltaM
				case 1:
					m.Geometry.Wings[wIdx].OriginCAD.Y -= deltaM
				case 2:
					m.Geometry.Wings[wIdx].OriginCAD.Z -= deltaM
				}
			}
			return nil
		},
	}
	_ = p.ctrl.CommitEditInteractive(cmd)
}

func toolBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, fn func()) layout.FlexChild {
	return toggleBtn(gtx, th, clk, label, false, fn)
}

func toggleBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, fn func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.ActionButton(gtx, th, clk, label, active, color.NRGBA{}, fn)
		})
	})
}

func accentBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, bg color.NRGBA, fn func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.ActionButton(gtx, th, clk, label, true, bg, fn)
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
		return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, title)
			lbl.TextSize = unit.Sp(10)
			lbl.Color = th.Pal.TextSecondary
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
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(2), Bottom: unit.Dp(1)}.Layout(gtx, lbl.Layout)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
