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
	"math"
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
	type moveSpec struct {
		lbl, val string
		cur, lo, hi float64
		even bool
		sl   *widget.Float
		set  func(float64)
	}
	specs := []moveSpec{
		{"Flaps", fmt.Sprintf("%.0f°", c.FlapDeg), c.FlapDeg, 0, 40, false, &p.slFlap, func(v float64) { c.FlapDeg = v }},
		{"Ailerons", fmt.Sprintf("%+.0f°", c.AileronDeg), c.AileronDeg, -25, 25, true, &p.slAil, func(v float64) { c.AileronDeg = v }},
		{"Elevator", fmt.Sprintf("%+.0f°", c.ElevatorDeg), c.ElevatorDeg, -25, 25, false, &p.slElev, func(v float64) { c.ElevatorDeg = v }},
		{"Rudder", fmt.Sprintf("%+.0f°", c.RudderDeg), c.RudderDeg, -30, 30, true, &p.slRud, func(v float64) { c.RudderDeg = v }},
		{"Bay Doors", fmt.Sprintf("%.0f°", c.BayDoorDeg), c.BayDoorDeg, 0, 95, false, &p.slBay, func(v float64) { c.BayDoorDeg = v }},
		{"Gear", fmt.Sprintf("%.0f%%", c.GearDeploy01*100), c.GearDeploy01 * 100, 0, 100, true, &p.slGear, func(v float64) { c.GearDeploy01 = v / 100.0 }},
		{"Canopy", fmt.Sprintf("%.0f°", c.CanopyDeg), c.CanopyDeg, 0, 48, false, &p.slCanopy, func(v float64) { c.CanopyDeg = v }},
		{"TVC Pitch", fmt.Sprintf("%+.0f°", c.TVCPitchDeg), c.TVCPitchDeg, -20, 20, true, &p.slTVC, func(v float64) { c.TVCPitchDeg = v }},
	}
	rows := make([]func(gtx layout.Context) layout.Dimensions, 0, len(specs)+1)
	for _, s := range specs {
		sp := s
		components.SetSliderNorm(sp.sl, sp.cur, sp.lo, sp.hi)
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, sp.lbl, sp.val, sp.even, sp.sl)
			if ch {
				sp.set(components.SliderValue(sp.sl, sp.lo, sp.hi))
				c.RebuildScene()
			}
			return d
		})
	}
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropRowText(gtx, th, "Delta CD0 / RCS", fmt.Sprintf("%+.4f / +%.1f dB", c.LiveKinDeltas.DeltaCD0, c.LiveKinDeltas.DeltaRCSdB), false)
	})
	rows = append(rows, BuildControlMixerRows(th, c, &p.mixerDeck)...)
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions { return rows[i](gtx) })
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

func (p *IDEPropertyGridPanel) flyoutSliderRow(th *theme.Theme, key, label, valText string, cur, lo, hi float64, onChange func(float64)) func(gtx layout.Context) layout.Dimensions {
	return func(gtx layout.Context) layout.Dimensions {
		fl := p.slider(key)
		components.SetSliderNorm(fl, cur, lo, hi)
		d, ch := components.FlyoutSliderRow(gtx, th, label, valText, fl)
		if ch && onChange != nil {
			onChange(components.SliderValue(fl, lo, hi))
		}
		return d
	}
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
			fCur := m.Geometry.Fuselages[fi]
			fTag := fmt.Sprintf("fus_%d_%s", fi, fCur.ID)
			rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
				return components.PropRowToggle(gtx, th, "Symmetric (Y Mirror)", fCur.Symmetric, false, p.click("fus_sym_"+fTag), func() {
					p.ctrl.SetFuselageSymmetric(fi, !fCur.Symmetric)
				})
			}})
			if strings.EqualFold(fCur.Role, "nosecone") || fCur.NoseconeLaw != "" {
				laws := [4]string{"von_karman", "tangent_ogive", "secant_ogive", "conical"}
				lawLabels := [4]string{"Von Karman", "Tangent Ogive", "Secant Ogive", "Conical"}
				curLaw := fCur.NoseconeLaw
				if curLaw == "" {
					curLaw = "von_karman"
				}
				curIdx := 0
				for i, l := range laws {
					if strings.EqualFold(l, curLaw) {
						curIdx = i
						break
					}
				}
				nLen := fCur.NoseconeLengthM
				if nLen <= 0.02 && len(fCur.Sections) >= 2 {
					nLen = math.Abs(fCur.Sections[len(fCur.Sections)-1].StationX - fCur.Sections[0].StationX)
				}
				if nLen <= 0.02 {
					nLen = 0.45
				}
				nDia := fCur.NoseconeBaseDiaM
				if nDia <= 0.01 && len(fCur.Sections) > 0 {
					nDia = fCur.Sections[len(fCur.Sections)-1].Width
				}
				if nDia <= 0.01 {
					nDia = 0.12
				}
				rows = append(rows,
					gridRow{custom: func(gtx layout.Context) layout.Dimensions {
						return components.PropRowStepper(gtx, th, "Nosecone Law", lawLabels[curIdx], true,
							p.click("nc_prev_"+fTag), p.click("nc_next_"+fTag),
							func() {
								nextIdx := (curIdx + len(laws) - 1) % len(laws)
								p.ctrl.SetFuselageNosecone(fi, laws[nextIdx], nLen, nDia)
							},
							func() {
								nextIdx := (curIdx + 1) % len(laws)
								p.ctrl.SetFuselageNosecone(fi, laws[nextIdx], nLen, nDia)
							},
						)
					}},
					gridRow{custom: p.flyoutSliderRow(th, "nc_len_"+fTag, "Nosecone Length (m)", fmt.Sprintf("%.2f m", nLen), nLen, 0.05, 5.0, func(v float64) {
						p.ctrl.SetFuselageNosecone(fi, curLaw, v, nDia)
					})},
					gridRow{custom: p.flyoutSliderRow(th, "nc_dia_"+fTag, "Base Diameter (m)", fmt.Sprintf("%.2f m", nDia), nDia, 0.03, 2.0, func(v float64) {
						p.ctrl.SetFuselageNosecone(fi, curLaw, nLen, v)
					})},
				)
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
				rc := w.RadialCount
				if rc < 1 {
					rc = 1
				}
				return components.PropRowStepper(gtx, th, "Radial Fins (1..8)", fmt.Sprintf("%d", rc), true,
					p.click("wing_rad_prev_"+idTag), p.click("wing_rad_next_"+idTag),
					func() {
						if rc > 1 {
							p.ctrl.SetWingRadialCount(wi, rc-1)
						}
					},
					func() {
						if rc < 8 {
							p.ctrl.SetWingRadialCount(wi, rc+1)
						}
					},
				)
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
				gridRow{custom: p.flyoutSliderRow(th, "wing_pitch_"+idTag, "Pitch Response", fmt.Sprintf("%+.2f", resp.Pitch), resp.Pitch, -1, 1, func(v float64) { next := resp; next.Pitch = v; p.ctrl.SetWingControlResponses(wi, next) })},
				gridRow{custom: p.flyoutSliderRow(th, "wing_roll_"+idTag, "Roll Response", fmt.Sprintf("%+.2f", resp.Roll), resp.Roll, -1, 1, func(v float64) { next := resp; next.Roll = v; p.ctrl.SetWingControlResponses(wi, next) })},
				gridRow{custom: p.flyoutSliderRow(th, "wing_yaw_"+idTag, "Yaw Response", fmt.Sprintf("%+.2f", resp.Yaw), resp.Yaw, -1, 1, func(v float64) { next := resp; next.Yaw = v; p.ctrl.SetWingControlResponses(wi, next) })},
				gridRow{custom: p.flyoutSliderRow(th, "wing_flap_"+idTag, "Flap Response", fmt.Sprintf("%.2f", resp.Flap), resp.Flap, 0, 1, func(v float64) { next := resp; next.Flap = v; p.ctrl.SetWingControlResponses(wi, next) })},
				gridRow{custom: p.flyoutSliderRow(th, "wing_airbrake_"+idTag, "Airbrake Response", fmt.Sprintf("%.2f", resp.Airbrake), resp.Airbrake, 0, 1, func(v float64) { next := resp; next.Airbrake = v; p.ctrl.SetWingControlResponses(wi, next) })},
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
				gridRow{custom: p.flyoutSliderRow(th, "bp_opacity", "Opacity", fmt.Sprintf("%.0f%%", bp.Opacity*100), float64(bp.Opacity), 0.05, 1.0, func(v float64) { bp.Opacity = float32(v); p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera) })},
				gridRow{custom: p.flyoutSliderRow(th, "bp_scale", "Scale (m)", fmt.Sprintf("%.1f m", bp.ScaleM), bp.ScaleM, 2.0, 60.0, func(v float64) { bp.ScaleM = v; p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera) })},
				gridRow{custom: p.flyoutSliderRow(th, "bp_pos_x", "Plane X", fmt.Sprintf("%+.2f m", bp.Origin.X), bp.Origin.X, -20.0, 20.0, func(v float64) { bp.Origin.X = v; p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera) })},
				gridRow{custom: p.flyoutSliderRow(th, "bp_pos_z", "Plane Z", fmt.Sprintf("%+.2f m", bp.Origin.Z), bp.Origin.Z, -10.0, 10.0, func(v float64) { bp.Origin.Z = v; p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera) })},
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
		title := cat.Title
		if strings.Contains(strings.ToLower(title), "stealth") {
			if !p.ctrl.PluginManager().IsEnabled("observables-suite") {
				continue
			}
			title = "Observables & RF"
		}
		ck := kind + ":" + title
		defaultExp := cat.Expanded
		if !p.ctrl.IsExpertWorkspace() {
			tLow := strings.ToLower(title)
			defaultExp = ci == 0 || strings.Contains(tLow, "general") || strings.Contains(tLow, "scale") || strings.Contains(tLow, "dimension")
		}
		exp := p.isCatExpanded(ck, defaultExp)
		rows = append(rows, gridRow{isCat: true, catK: ck, title: title, exp: exp})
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

	// Discrete Mass Items editor (lumped masses: battery, FC, payload, fuel)
	dmKey := "discrete_mass_items"
	dmExp := p.isCatExpanded(dmKey, len(m.MassItems) > 0)
	rows = append(rows, gridRow{isCat: true, catK: dmKey, title: fmt.Sprintf("Discrete Mass Items (%d)", len(m.MassItems)), exp: dmExp})
	if dmExp {
		for _, fn := range p.discreteMassItemRows(th, m) {
			rows = append(rows, gridRow{custom: fn})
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
