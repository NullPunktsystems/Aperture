package panels

import (
	"fmt"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image/color"
	"strings"
)

func (p *IDEStructurePanel) layoutLayers(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	c := p.ctrl
	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			isWire := c.Shading == swrast.ShadingWireframeHLR
			return components.PropRowToggle(gtx, th, "3D Wireframe", isWire, false, &p.togWire, func() {
				c.ShowRCSOverlay = false
				if isWire {
					c.Shading = swrast.ShadingMatte
				} else {
					c.Shading = swrast.ShadingWireframeHLR
				}
				c.RebuildScene()
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			isCp := c.Shading == swrast.ShadingColormap && !c.ShowRCSOverlay
			return components.PropRowToggle(gtx, th, "Cp Overlay", isCp, true, &p.togCp, func() {
				c.ShowRCSOverlay = false
				if isCp {
					c.Shading = swrast.ShadingMatte
				} else {
					c.Colormap = "coolwarm"
					c.Shading = swrast.ShadingColormap
				}
				c.RebuildScene()
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			isRCS := c.Shading == swrast.ShadingColormap && c.ShowRCSOverlay
			return components.PropRowToggle(gtx, th, "RCS Overlay", isRCS, false, &p.togRCS, func() {
				if isRCS {
					c.ShowRCSOverlay = false
					c.Shading = swrast.ShadingMatte
				} else {
					c.ShowRCSOverlay = true
					c.Colormap = "turbo"
					c.Shading = swrast.ShadingColormap
				}
				c.RebuildScene()
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			isXRay := c.Shading == swrast.ShadingXRay
			return components.PropRowToggle(gtx, th, "X-Ray Cutaway", isXRay, true, &p.togXRay, func() {
				c.ShowRCSOverlay = false
				if isXRay {
					c.Shading = swrast.ShadingMatte
				} else {
					c.Shading = swrast.ShadingXRay
				}
				c.RebuildScene()
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Mach Cone", c.ShowMachCone, false, &p.togMach, func() {
				c.ShowMachCone = !c.ShowMachCone
				c.RebuildScene()
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "X-Slice Plane", c.SliceActive, false, &p.togSlice, func() {
				c.SliceActive = !c.SliceActive
				if sc := c.Scene(); sc != nil && sc.Primary != nil {
					c.SliceX = float32((sc.Primary.BBox.Min.X + sc.Primary.BBox.Max.X) * 0.5)
				}
				c.MarkDirty(app.DirtyCamera)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Dark Theme", th.Dark, true, &p.togDark, func() {
				th.ToggleTheme()
				c.MarkDirty(app.DirtyTheme | app.DirtyCamera)
			})
		},
	}
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *IDEStructurePanel) layoutMoving(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	c := p.ctrl
	components.SetSliderNorm(&p.slFlap, c.FlapDeg, 0, 40)
	components.SetSliderNorm(&p.slAil, c.AileronDeg, -25, 25)
	components.SetSliderNorm(&p.slElev, c.ElevatorDeg, -25, 25)
	components.SetSliderNorm(&p.slRud, c.RudderDeg, -30, 30)
	components.SetSliderNorm(&p.slBay, c.BayDoorDeg, 0, 95)
	components.SetSliderNorm(&p.slGear, c.GearDeploy01*100, 0, 100)
	components.SetSliderNorm(&p.slCanopy, c.CanopyDeg, 0, 48)
	components.SetSliderNorm(&p.slTVC, c.TVCPitchDeg, -20, 20)

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Flaps", fmt.Sprintf("%.0f°", c.FlapDeg), false, &p.slFlap)
			if ch {
				c.FlapDeg = components.SliderValue(&p.slFlap, 0, 40)
				c.RebuildScene()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Ailerons", fmt.Sprintf("%+.0f°", c.AileronDeg), true, &p.slAil)
			if ch {
				c.AileronDeg = components.SliderValue(&p.slAil, -25, 25)
				c.RebuildScene()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Elevator", fmt.Sprintf("%+.0f°", c.ElevatorDeg), false, &p.slElev)
			if ch {
				c.ElevatorDeg = components.SliderValue(&p.slElev, -25, 25)
				c.RebuildScene()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Rudder", fmt.Sprintf("%+.0f°", c.RudderDeg), true, &p.slRud)
			if ch {
				c.RudderDeg = components.SliderValue(&p.slRud, -30, 30)
				c.RebuildScene()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Bay Doors", fmt.Sprintf("%.0f°", c.BayDoorDeg), false, &p.slBay)
			if ch {
				c.BayDoorDeg = components.SliderValue(&p.slBay, 0, 95)
				c.RebuildScene()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Gear", fmt.Sprintf("%.0f%%", c.GearDeploy01*100), true, &p.slGear)
			if ch {
				c.GearDeploy01 = components.SliderValue(&p.slGear, 0, 100) / 100.0
				c.RebuildScene()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Canopy", fmt.Sprintf("%.0f°", c.CanopyDeg), false, &p.slCanopy)
			if ch {
				c.CanopyDeg = components.SliderValue(&p.slCanopy, 0, 48)
				c.RebuildScene()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "TVC Pitch", fmt.Sprintf("%+.0f°", c.TVCPitchDeg), true, &p.slTVC)
			if ch {
				c.TVCPitchDeg = components.SliderValue(&p.slTVC, -20, 20)
				c.RebuildScene()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Delta CD0 / RCS", fmt.Sprintf("%+.4f / +%.1f dB", c.LiveKinDeltas.DeltaCD0, c.LiveKinDeltas.DeltaRCSdB), false)
		},
	}
	rows = append(rows, BuildControlMixerRows(th, c, &p.mixerDeck)...)
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *IDEStructurePanel) layoutHistory(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	snap := p.ctrl.Store.Snapshot()
	revShort := string(snap.Revision)
	if len(revShort) > 8 {
		revShort = revShort[:8]
	}
	act := p.ctrl.ConsoleSnapshot()
	var tableRows [][]components.TableCell
	tableRows = append(tableRows, []components.TableCell{
		{Text: "HEAD", IsBadge: true, Tone: components.ToneAccent},
		{Text: "Rev " + revShort + " · " + p.ctrl.ActiveAircraftShortName()},
	})
	for i := len(act) - 1; i >= 0 && len(tableRows) < 12; i-- {
		e := act[i]
		tableRows = append(tableRows, []components.TableCell{
			{Text: e.Source},
			{Text: e.Message},
		})
	}
	return p.list.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		return components.DenseGridTable(gtx, th, []string{"Src", "Revision / Edit"}, []float32{0.28, 0.72}, tableRows)
	})
}

// ============================================================================
// 3. IDEPropertyGridPanel (Right-Bottom 65% Dock: Properties | Airfoil | Material | Physics)
// ============================================================================

// IDEPropertyGridPanel renders the schema-driven 2-column hairline Property Grid,
// plus Airfoil, Material, and live Physics inspector tabs.
type IDEPropertyGridPanel struct {
	ctrl      *app.Controller
	sc        *schema.UISchema
	activeTab int // 0=Props, 1=Airfoil, 2=Paint, 3=Moving, 4=Phys
	tabClicks [5]widget.Clickable
	list      widget.List

	catExpanded map[string]bool
	clicks      map[string]*widget.Clickable
	sliders     map[string]*widget.Float

	// Airfoil tab state
	afThickPct  float64
	afCamberPct float64
	afSyncKey   string
	slAfThick   widget.Float
	slAfCamber  widget.Float

	// Parametric Turbine Customizer state (seeded from selected engine hardware)
	turbSyncKey      string
	turbPresetIdx    int
	turbParams       hardware.TurbineCycleParams
	turbIdleThrottle float64
	turbHPTPR        float64
	turbLPTPR        float64
	turbHydraulic    float64

	// Direct Custom CAD Mesh (.STL / .OBJ) importer state for selected hardware/engine
	cadMeshEd      widget.Editor
	cadMeshItemID  string
	cadMeshStatus  string
	turbAlternator float64
	turbABFAR      float64

	// Helper to reuse PropertyInspectorPanel's editWing / setFuselage* methods
	editHelper  *PropertyInspectorPanel
	movingPanel *IDEStructurePanel
	btnLoop2D   widget.Clickable
}

// NewIDEPropertyGridPanel creates the Right-hand Flyout-style parameter inspector panel.
func NewIDEPropertyGridPanel(ctrl *app.Controller, sc *schema.UISchema) *IDEPropertyGridPanel {
	return &IDEPropertyGridPanel{
		ctrl:        ctrl,
		sc:          sc,
		afThickPct:  8.0,
		afCamberPct: 2.0,
		catExpanded: make(map[string]bool),
		clicks:      make(map[string]*widget.Clickable),
		sliders:     make(map[string]*widget.Float),
		editHelper:  &PropertyInspectorPanel{ctrl: ctrl},
		movingPanel: NewIDEStructurePanel(ctrl),
	}
}

func (p *IDEPropertyGridPanel) ID() dock.PanelID { return "ide_propgrid" }

func (p *IDEPropertyGridPanel) Title() string { return "Properties" }

func (p *IDEPropertyGridPanel) SetSchema(sc *schema.UISchema) { p.sc = sc }

func (p *IDEPropertyGridPanel) click(key string) *widget.Clickable {
	if p.clicks == nil {
		p.clicks = make(map[string]*widget.Clickable)
	}
	c, ok := p.clicks[key]
	if !ok {
		c = &widget.Clickable{}
		p.clicks[key] = c
	}
	return c
}

func (p *IDEPropertyGridPanel) slider(key string) *widget.Float {
	if p.sliders == nil {
		p.sliders = make(map[string]*widget.Float)
	}
	f, ok := p.sliders[key]
	if !ok {
		f = &widget.Float{}
		p.sliders[key] = f
	}
	return f
}

func (p *IDEPropertyGridPanel) isCatExpanded(key string, def bool) bool {
	if p.catExpanded == nil {
		p.catExpanded = make(map[string]bool)
	}
	v, ok := p.catExpanded[key]
	if !ok {
		p.catExpanded[key] = def
		return def
	}
	return v
}

func (p *IDEPropertyGridPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.sc == nil {
		p.sc, _ = schema.LoadDefault()
	}
	if p.editHelper == nil {
		p.editHelper = &PropertyInspectorPanel{ctrl: p.ctrl}
	}
	if p.movingPanel == nil {
		p.movingPanel = NewIDEStructurePanel(p.ctrl)
	}
	p.list.Axis = layout.Vertical
	m := p.ctrl.Store.Snapshot()

	hdrTitle := p.ctrl.SelectedComponentLabel()
	switch p.activeTab {
	case 1:
		hdrTitle = "Airfoil Section"
	case 2:
		hdrTitle = "Material & Paint"
	case 3:
		hdrTitle = "Moving Surfaces"
	case 4:
		hdrTitle = "Live Physics"
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			extra := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if p.activeTab == 0 && len(m.Geometry.Fuselages) > 0 {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &p.btnLoop2D, "Loop 2D", p.ctrl.ShowLoopEditor, func() {
									p.ctrl.ToggleLoopEditor()
								})
							})
						}
						return layout.Dimensions{}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return LayoutFlyTopBarButton(gtx, th, p.ctrl)
					}),
				)
			}
			return components.DockHeader(gtx, th, hdrTitle, extra)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			switch p.activeTab {
			case 1:
				return p.layoutAirfoil(gtx, th, m)
			case 2:
				return p.layoutMaterial(gtx, th)
			case 3:
				return p.movingPanel.layoutMoving(gtx, th)
			case 4:
				return p.layoutPhysics(gtx, th, m)
			default:
				return p.layoutSchemaPropertyGrid(gtx, th, m)
			}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.BottomTabStrip(gtx, th, []string{"Props", "Airfoil", "Paint", "Moving", "Phys"}, p.activeTab, p.tabClicks[:], func(idx int) {
				p.activeTab = idx
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
	)
}

func (p *IDEPropertyGridPanel) layoutSchemaPropertyGrid(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	if p.ctrl.SelectedHardwareID != "" && p.ctrl.LiveHardware != nil {
		if it := p.ctrl.LiveHardware.Find(p.ctrl.SelectedHardwareID); it != nil {
			return p.layoutHardwarePropertyGrid(gtx, th, *it)
		}
	}

	sel := int(p.ctrl.SelectedComp)
	nFus := len(m.Geometry.Fuselages)

	kind := "aircraft"
	fIdx := -1
	wIdx := -1
	if sel >= 1 && sel <= nFus {
		kind = "fuselage"
		fIdx = sel - 1
	} else if sel > nFus && sel-nFus-1 < len(m.Geometry.Wings) {
		kind = "wing"
		wIdx = sel - nFus - 1
	} else if len(m.Geometry.Wings) > 0 {
		// Default to main wing when nothing explicitly selected so the engineer
		// immediately sees rich editable wing + aircraft parameters.
		kind = "wing"
		wIdx = 0
	}

	var cats []schema.PropCategoryDef
	switch kind {
	case "fuselage":
		cats = p.sc.PropertyGrid.Fuselage
	case "wing":
		cats = p.sc.PropertyGrid.Wing
	default:
		cats = p.sc.PropertyGrid.Aircraft
	}

	type gridRow struct {
		isCat  bool
		catK   string
		title  string
		exp    bool
		even   bool
		def    schema.PropRowDef
		custom func(gtx layout.Context) layout.Dimensions
	}
	var rows []gridRow
	// Dedicated Scale & Dimensions + Rotation section for any selected fuselage, canopy, or nacelle
	if kind == "fuselage" && fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) && len(m.Geometry.Fuselages[fIdx].Sections) > 0 {
		fsKey := "fus_scale_dims"
		fsExp := p.isCatExpanded(fsKey, true)
		rows = append(rows, gridRow{isCat: true, catK: fsKey, title: "Scale & Dimensions", exp: fsExp})
		if fsExp {
			for _, fn := range p.fuselageScaleRows(th, m, fIdx) {
				rows = append(rows, gridRow{custom: fn})
			}
		}
		rotKey := "fus_rotation"
		rotExp := p.isCatExpanded(rotKey, p.ctrl.IsExpertWorkspace())
		rows = append(rows, gridRow{isCat: true, catK: rotKey, title: "Rotation (Euler XYZ)", exp: rotExp})
		if rotExp {
			f := m.Geometry.Fuselages[fIdx]
			fi := fIdx
			for _, fn := range p.rotationRows(th, fmt.Sprintf("fus_%d_%s", fi, f.ID), f.RotationDeg, func(next math3d.Vec3) {
				p.ctrl.SetFuselageRotation(fi, next)
			}) {
				rows = append(rows, gridRow{custom: fn})
			}
		}
	}
	// Dedicated Flyout Wing Node Editor, Span Split, Fuel Tank & Control Responses
	if kind == "wing" && wIdx >= 0 && wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) > 0 {
		w := m.Geometry.Wings[wIdx]
		wi := wIdx
		idTag := fmt.Sprintf("wing_%d_%s", wi, w.ID)
		wfKey := "wing_flyout_controls"
		wfExp := p.isCatExpanded(wfKey, true)
		rows = append(rows, gridRow{isCat: true, catK: wfKey, title: "Wing Nodes & Control Surfaces", exp: wfExp})
		if wfExp {
			rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								lbl := "Edit Wing Nodes"
								if p.ctrl.Viewport.EditWingNodes {
									lbl = "Editing Nodes"
								}
								return components.CompactActionButton(gtx, th, p.click("wing_nodes_"+idTag), lbl, p.ctrl.Viewport.EditWingNodes, color.NRGBA{}, func() {
									p.ctrl.Viewport.EditWingNodes = !p.ctrl.Viewport.EditWingNodes
									p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
								})
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return components.CompactActionButton(gtx, th, p.click("wing_split_"+idTag), "Split Wing Span", false, color.NRGBA{}, func() {
									p.ctrl.SplitWingSpan(wi)
								})
							})
						}),
					)
				})
			}})
			rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
				return components.PropRowToggle(gtx, th, "Fuel Tank (Wet Wing)", w.FuelTank, false, p.click("wing_fuel_"+idTag), func() {
					p.ctrl.SetWingFuelTank(wi, !w.FuelTank)
				})
			}})
			resp := w.ControlResponses
			rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
				return components.PropRowToggle(gtx, th, "Leading Edge Control", resp.LeadingEdge, true, p.click("wing_le_"+idTag), func() {
					next := resp
					next.LeadingEdge = !next.LeadingEdge
					p.ctrl.SetWingControlResponses(wi, next)
				})
			}})
			rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
				return components.PropRowToggle(gtx, th, "Trailing Edge Control", resp.TrailingEdge, false, p.click("wing_te_"+idTag), func() {
					next := resp
					next.TrailingEdge = !next.TrailingEdge
					p.ctrl.SetWingControlResponses(wi, next)
				})
			}})
			rows = append(rows,
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					fl := p.slider("wing_pitch_" + idTag)
					components.SetSliderNorm(fl, resp.Pitch, -1.0, 1.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Pitch Response", fmt.Sprintf("%+.2f", resp.Pitch), fl)
					if ch {
						next := resp
						next.Pitch = components.SliderValue(fl, -1.0, 1.0)
						p.ctrl.SetWingControlResponses(wi, next)
					}
					return d
				}},
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					fl := p.slider("wing_roll_" + idTag)
					components.SetSliderNorm(fl, resp.Roll, -1.0, 1.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Roll Response", fmt.Sprintf("%+.2f", resp.Roll), fl)
					if ch {
						next := resp
						next.Roll = components.SliderValue(fl, -1.0, 1.0)
						p.ctrl.SetWingControlResponses(wi, next)
					}
					return d
				}},
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					fl := p.slider("wing_yaw_" + idTag)
					components.SetSliderNorm(fl, resp.Yaw, -1.0, 1.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Yaw Response", fmt.Sprintf("%+.2f", resp.Yaw), fl)
					if ch {
						next := resp
						next.Yaw = components.SliderValue(fl, -1.0, 1.0)
						p.ctrl.SetWingControlResponses(wi, next)
					}
					return d
				}},
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					fl := p.slider("wing_flap_" + idTag)
					components.SetSliderNorm(fl, resp.Flap, 0.0, 1.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Flap Response", fmt.Sprintf("%.2f", resp.Flap), fl)
					if ch {
						next := resp
						next.Flap = components.SliderValue(fl, 0.0, 1.0)
						p.ctrl.SetWingControlResponses(wi, next)
					}
					return d
				}},
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					fl := p.slider("wing_airbrake_" + idTag)
					components.SetSliderNorm(fl, resp.Airbrake, 0.0, 1.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Airbrake Response", fmt.Sprintf("%.2f", resp.Airbrake), fl)
					if ch {
						next := resp
						next.Airbrake = components.SliderValue(fl, 0.0, 1.0)
						p.ctrl.SetWingControlResponses(wi, next)
					}
					return d
				}},
			)
		}

		wrKey := "wing_rot_thick"
		wrExp := p.isCatExpanded(wrKey, p.ctrl.IsExpertWorkspace())
		rows = append(rows, gridRow{isCat: true, catK: wrKey, title: "Rotation & Skin Gauge", exp: wrExp})
		if wrExp {
			rows = append(rows, gridRow{custom: p.wingThicknessRow(th, w, wi)})
			for _, fn := range p.rotationRows(th, fmt.Sprintf("wing_%d_%s", wi, w.ID), w.RotationDeg, func(next math3d.Vec3) {
				p.ctrl.SetWingRotation(wi, next)
			}) {
				rows = append(rows, gridRow{custom: fn})
			}
		}
	}
	// 3D Reference Blueprint Plane controls when loaded
	if p.ctrl.Viewport.BlueprintPlane.Active {
		bp := &p.ctrl.Viewport.BlueprintPlane
		bpKey := "blueprint_plane_3d"
		bpExp := p.isCatExpanded(bpKey, true)
		rows = append(rows, gridRow{isCat: true, catK: bpKey, title: "3D Reference Blueprint", exp: bpExp})
		if bpExp {
			rows = append(rows,
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					fl := p.slider("bp_opacity")
					components.SetSliderNorm(fl, float64(bp.Opacity), 0.05, 1.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Opacity", fmt.Sprintf("%.0f%%", bp.Opacity*100), fl)
					if ch {
						bp.Opacity = float32(components.SliderValue(fl, 0.05, 1.0))
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
					}
					return d
				}},
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					fl := p.slider("bp_scale")
					components.SetSliderNorm(fl, bp.ScaleM, 2.0, 60.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Scale (m)", fmt.Sprintf("%.1f m", bp.ScaleM), fl)
					if ch {
						bp.ScaleM = components.SliderValue(fl, 2.0, 60.0)
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
					}
					return d
				}},
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					fl := p.slider("bp_pos_x")
					components.SetSliderNorm(fl, bp.Origin.X, -20.0, 20.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Plane X", fmt.Sprintf("%+.2f m", bp.Origin.X), fl)
					if ch {
						bp.Origin.X = components.SliderValue(fl, -20.0, 20.0)
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
					}
					return d
				}},
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					fl := p.slider("bp_pos_z")
					components.SetSliderNorm(fl, bp.Origin.Z, -10.0, 10.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Plane Z", fmt.Sprintf("%+.2f m", bp.Origin.Z), fl)
					if ch {
						bp.Origin.Z = components.SliderValue(fl, -10.0, 10.0)
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
					}
					return d
				}},
				gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, p.click("bp_clear"), "Hide Blueprint Plane", false, color.NRGBA{}, func() {
							bp.Active = false
							p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
						})
					})
				}},
			)
		}
	}
	for ci, cat := range cats {
		ck := kind + ":" + cat.Title
		defaultExp := cat.Expanded
		if !p.ctrl.IsExpertWorkspace() {
			tLow := strings.ToLower(cat.Title)
			defaultExp = ci == 0 || strings.Contains(tLow, "general") || strings.Contains(tLow, "scale") || strings.Contains(tLow, "dimension")
		}
		exp := p.isCatExpanded(ck, defaultExp)
		rows = append(rows, gridRow{isCat: true, catK: ck, title: cat.Title, exp: exp})
		if exp {
			for ri, r := range cat.Rows {
				rows = append(rows, gridRow{even: ri%2 == 1, def: r})
			}
		}
	}

	// Multi-Section Wing Stations editor when a Wing is selected
	if kind == "wing" && wIdx >= 0 && wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) > 0 {
		wsKey := "wing_stations"
		wsExp := p.isCatExpanded(wsKey, p.ctrl.IsExpertWorkspace())
		rows = append(rows, gridRow{isCat: true, catK: wsKey, title: "Wing Stations", exp: wsExp})
		if wsExp {
			for _, fn := range p.wingStationsRows(th, m, wIdx) {
				rows = append(rows, gridRow{custom: fn})
			}
		}
	}

	// Nacelles wall thickness & rotation controls when NacelleSpecs exist
	if len(m.Geometry.Nacelles) > 0 {
		nacKey := "nacelles_thick_rot"
		nacExp := p.isCatExpanded(nacKey, false)
		rows = append(rows, gridRow{isCat: true, catK: nacKey, title: fmt.Sprintf("Nacelles (%d)", len(m.Geometry.Nacelles)), exp: nacExp})
		if nacExp {
			for ni, nac := range m.Geometry.Nacelles {
				nIdx := ni
				nSpec := nac
				rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Nacelle", shortComponentName(nSpec.Name), false)
				}})
				rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					curMM := nSpec.EffectiveWallThicknessMM()
					dispMM := curMM
					valText := fmt.Sprintf("%.1f mm", curMM)
					if curMM <= 0 {
						dispMM = 8.0
						valText = "Auto (8.0 mm)"
					}
					fl := p.slider(fmt.Sprintf("nac_wall_%d_%s", nIdx, nSpec.ID))
					components.SetSliderNorm(fl, dispMM, 1.5, 80.0)
					d, ch := components.FlyoutSliderRow(gtx, th, "Wall / Skin (mm)", valText, fl)
					if ch {
						p.ctrl.SetNacelleWallThicknessMM(nIdx, components.SliderValue(fl, 1.5, 80.0))
					}
					return d
				}})
				for _, fn := range p.rotationRows(th, fmt.Sprintf("nac_%d_%s", nIdx, nSpec.ID), nSpec.RotationDeg, func(next math3d.Vec3) {
					p.ctrl.SetNacelleRotation(nIdx, next)
				}) {
					rows = append(rows, gridRow{custom: fn})
				}
			}
		}
	}

	// Always show live Built-Up Mass, CG & Packaging section
	mbKey := "hw_mass_bal"
	mbExp := p.isCatExpanded(mbKey, true)
	rows = append(rows, gridRow{isCat: true, catK: mbKey, title: "Built-Up Mass, CG & Packaging", exp: mbExp})
	if mbExp {
		for _, fn := range p.builtUpMassRows(th) {
			rows = append(rows, gridRow{custom: fn})
		}
	}

	dims := p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		r := rows[i]
		if r.isCat {
			ck := r.catK
			exp := r.exp
			return components.FlyoutCategoryHeader(gtx, th, p.click("cat_"+ck), r.title, exp, func() {
				p.catExpanded[ck] = !exp
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}
		if r.custom != nil {
			return r.custom(gtx)
		}
		return p.layoutPropRow(gtx, th, m, fIdx, wIdx, r.def, r.even)
	})
	drawThinScrollbar(gtx, th, &p.list, len(rows), dims)
	return dims
}
