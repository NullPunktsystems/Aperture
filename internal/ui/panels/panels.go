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
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/components"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/model"
	"github.com/cinderflaer/aerosym/pkg/render/camera"
	"github.com/cinderflaer/aerosym/pkg/render/pick"
	"github.com/cinderflaer/aerosym/pkg/render/swrast"
)

// NewRegistry builds all workbench panels wired to ctrl.
func NewRegistry(ctrl *app.Controller) map[dock.PanelID]dock.Panel {
	return map[dock.PanelID]dock.Panel{
		"viewport":           &ViewportPanel{ctrl: ctrl, gizmoAxis: -1},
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
	halfRes        bool
}

// ViewportPanel renders the physical-pixel 1:1 3D Studio CAD/Aero viewport with cached
// software rasterization (<1ms static frames), calm floating toolbar, orbit, pan, zoom & picking.
type ViewportPanel struct {
	ctrl       *app.Controller
	fb         *swrast.Framebuffer
	cacheValid bool
	cacheKey   viewportCacheKey
	cachedOp   paint.ImageOp
	lastAspect float64

	dragging      bool
	panMode       bool
	gizmoAxis     int // -1 = none, 0=X, 1=Y, 2=Z
	gizmoAccumM   float64
	lastPos       f32.Point
	viewPresetIdx int // 0=Iso, 1=Top, 2=Front, 3=Side

	shadeClicks    [4]widget.Clickable
	btnView        widget.Clickable
	btnFit         widget.Clickable
	btnSlice       widget.Clickable
	btnMachCn      widget.Clickable
	btnUndo        widget.Clickable
	btnTogglePanel widget.Clickable
}

func (p *ViewportPanel) ID() dock.PanelID { return "viewport" }
func (p *ViewportPanel) Title() string    { return "3D Studio Viewport" }

func (p *ViewportPanel) activeShadingIdx() int {
	if p.ctrl.ShowRCSOverlay && p.ctrl.Shading == swrast.ShadingColormap {
		return 3
	}
	switch p.ctrl.Shading {
	case swrast.ShadingWireframeHLR:
		return 1
	case swrast.ShadingColormap:
		return 2
	default:
		return 0
	}
}

func (p *ViewportPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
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

	return layout.Stack{}.Layout(gtx,
		// Layer 1: Full-canvas 3D Studio Viewport
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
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
						if !p.panMode && p.fb != nil {
							compID, _ := p.fb.PickAt(int(pe.Position.X), int(pe.Position.Y))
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

			useHalfRes := p.dragging || p.gizmoAxis >= 0 || p.ctrl.Animating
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
				halfRes:        useHalfRes,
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
					HalfRes:      useHalfRes,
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

		// Layer 2: Calm Floating Bottom-Center Studio Dock (14dp bottom inset, never wraps!)
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return layout.S.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return p.layoutFloatingDock(gtx, th)
				})
			})
		}),

		// Layer 3: Top-Left Subtle Panel Collapse Toggle (Model workspace only)
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if p.ctrl.ActiveWorkspace() != app.WorkspaceModel {
				return layout.Dimensions{}
			}
			return layout.NW.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(10), Left: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := "Hide Panels"
					if p.ctrl.HideSidePanels {
						lbl = "Show Panels"
					}
					return components.ActionButton(gtx, th, &p.btnTogglePanel, lbl, false, color.NRGBA{R: 0x1E, G: 0x22, B: 0x28, A: 0xD8}, func() {
						p.ctrl.HideSidePanels = !p.ctrl.HideSidePanels
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			})
		}),

		// Layer 4: Subtle Contextual Shortcut Hint pinned to Top-Right (NEVER collides with bottom dock!)
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if physW < 420 {
				return layout.Dimensions{}
			}
			return layout.NE.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "Drag: Orbit · R-Drag: Pan · Scroll: Zoom")
					lbl.TextSize = unit.Sp(9.5)
					lbl.MaxLines = 1
					lbl.Color = color.NRGBA{R: 0xD4, G: 0xDC, B: 0xE6, A: 0xC4}
					return lbl.Layout(gtx)
				})
			})
		}),
	)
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

func (p *ViewportPanel) layoutFloatingDock(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	viewLabels := [4]string{"Iso v", "Top v", "Front v", "Side v"}
	viewPresets := [4]camera.Preset{camera.PresetIso, camera.PresetTop, camera.PresetFront, camera.PresetRight}

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, []string{"Solid", "Wire", "Cp", "RCS"}, p.activeShadingIdx(), p.shadeClicks[:], func(idx int) {
						switch idx {
						case 0:
							p.ctrl.ShowRCSOverlay = false
							p.ctrl.Shading = swrast.ShadingMatte
						case 1:
							p.ctrl.ShowRCSOverlay = false
							p.ctrl.Shading = swrast.ShadingWireframeHLR
						case 2:
							p.ctrl.ShowRCSOverlay = false
							p.ctrl.Colormap = "coolwarm"
							p.ctrl.Shading = swrast.ShadingColormap
						case 3:
							p.ctrl.ShowRCSOverlay = true
							p.ctrl.Colormap = "turbo"
							p.ctrl.Shading = swrast.ShadingColormap
						}
						p.ctrl.RebuildScene()
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					h := gtx.Dp(unit.Dp(18))
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, h)}.Op())
					return layout.Dimensions{Size: image.Pt(1, h)}
				})
			}),
			toolBtn(gtx, th, &p.btnView, viewLabels[p.viewPresetIdx], func() {
				p.viewPresetIdx = (p.viewPresetIdx + 1) % len(viewPresets)
				p.ctrl.Camera.Snap(viewPresets[p.viewPresetIdx])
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
			toggleBtn(gtx, th, &p.btnMachCn, "Mach", p.ctrl.ShowMachCone, func() {
				p.ctrl.ShowMachCone = !p.ctrl.ShowMachCone
				p.ctrl.RebuildScene()
			}),
			toolBtn(gtx, th, &p.btnUndo, "Undo", func() {
				_ = p.ctrl.Undo()
			}),
		)
	})
	call := macro.Stop()

	bg := color.NRGBA{R: 0x1E, G: 0x22, B: 0x28, A: 0xEB}
	border := th.Pal.BorderSubtle
	if !th.Dark {
		bg = color.NRGBA{R: 0xF4, G: 0xF6, B: 0xF9, A: 0xEB}
	}
	r := image.Rect(0, 0, dims.Size.X, dims.Size.Y)
	rr := clip.UniformRRect(r, gtx.Dp(unit.Dp(8)))
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return dims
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
