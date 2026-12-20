package panels

import (
	"fmt"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"math"
	"strings"
	"sync"
)

func (p *IDEStructurePanel) layoutLayers(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	c := p.ctrl
	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			isCp := c.Shading == swrast.ShadingColormap && !c.ShowRCSOverlay
			return components.PropRowToggle(gtx, th, "Cp Overlay", isCp, false, &p.togCp, func() {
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
	}
	rows = appendObservablesViewportToggle(rows, p, th)
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Mach Cone", c.ShowMachCone, true, &p.togMach, func() {
				c.ShowMachCone = !c.ShowMachCone
				c.RebuildScene()
			})
		},
	)
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *IDEStructurePanel) layoutMoving(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	c := p.ctrl
	type moveSpec struct {
		lbl, val    string
		cur, lo, hi float64
		even        bool
		sl          *widget.Float
		set         func(float64)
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
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, sp.lbl, sp.val, sp.sl, sp.cur, sp.lo, sp.hi)
			if ev.Changed || ev.DragEnd {
				sp.set(ev.Value)
				c.RebuildScene()
			}
			return d
		})
	}
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return kinematicsDeltaRow(gtx, th, c)
	})
	rows = append(rows, BuildControlMixerRows(th, c, &p.mixerDeck)...)
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, rows[i])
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
	enums       map[string]*components.PropEnumState
	tooltips    map[string]*components.TooltipState

	// Airfoil tab state
	afThickPct       float64
	afCamberPct      float64
	afCamberPosPct   float64
	afSyncKey        string
	afTargetStation  int
	afStatus         string
	afCodeEd         widget.Editor
	afImportMu       sync.Mutex
	afPendingSpec    *model.AirfoilSpec
	afPendingWing    int
	afPendingStation int
	afPendingErr     string
	slAfThick        widget.Float
	slAfCamber       widget.Float

	// Parametric Turbine Customizer state (seeded from selected engine hardware)
	turbSyncKey   string
	turbPresetIdx int
	turbParams    hardware.TurbineCycleParams

	// Direct Custom CAD Mesh (.STL / .OBJ) importer state for selected hardware/engine
	cadMeshEd          widget.Editor
	cadMeshItemID      string
	cadMeshStatus      string
	cadMeshPickMu      sync.Mutex
	cadMeshPendingPath string
	cadMeshPendingItem string
	cadMeshPendingErr  string
	turbAlternator     float64

	// Helper to reuse PropertyInspectorPanel's editWing / setFuselage* methods
	editHelper  *PropertyInspectorPanel
	movingPanel *IDEStructurePanel
	w8          idePropertyW8State
}

// NewIDEPropertyGridPanel creates the Right-hand Flyout-style parameter inspector panel.
func NewIDEPropertyGridPanel(ctrl *app.Controller, sc *schema.UISchema) *IDEPropertyGridPanel {
	return &IDEPropertyGridPanel{
		ctrl:            ctrl,
		sc:              sc,
		afThickPct:      8.0,
		afCamberPct:     2.0,
		afCamberPosPct:  40.0,
		afTargetStation: -1,
		catExpanded:     make(map[string]bool),
		clicks:          make(map[string]*widget.Clickable),
		sliders:         make(map[string]*widget.Float),
		enums:           make(map[string]*components.PropEnumState),
		tooltips:        make(map[string]*components.TooltipState),
		editHelper:      &PropertyInspectorPanel{ctrl: ctrl},
		movingPanel:     NewIDEStructurePanel(ctrl),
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
	tip := engineeringTooltipFor(key, label)
	return func(gtx layout.Context) layout.Dimensions {
		return components.HoverTooltip(gtx, th, p.tooltip(key), tip, func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(key)
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, label, valText, fl, cur, lo, hi)
			if onChange != nil && ev.DragEnd {
				onChange(ev.Value)
			}
			return d
		})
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
	m := p.ctrl.ActiveModelSnapshot()
	if m == nil {
		m = p.ctrl.Store.Snapshot()
	}

	hdrTitle := p.ctrl.SelectedComponentLabel()
	if p.ctrl.HasMultiSelection() && p.activeTab == 0 {
		hdrTitle = fmt.Sprintf("Batch (%d Selected)", p.ctrl.SelectionCount())
	}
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
	inspectInfo := p.ctrl.ResolvePartInspectInfo()

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, hdrTitle, nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !inspectInfo.Valid {
				return layout.Dimensions{}
			}
			return layoutInspectorSelectionMetaBar(gtx, th, inspectInfo, p.activeTab == 0)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutInspectorTabStrip(gtx, th, []string{"Props", "Airfoil", "Paint", "Moving", "Phys"}, p.activeTab, p.tabClicks[:], func(idx int) {
				p.activeTab = idx
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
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
	)
}

func (p *IDEPropertyGridPanel) layoutSchemaPropertyGrid(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	if p.ctrl.HasMultiSelection() {
		return p.layoutBatchInspector(gtx, th, m)
	}
	hwSnap := p.ctrl.ActiveHardwareSnapshot()
	if hwSnap == nil {
		hwSnap = p.ctrl.CloneLiveHardware()
	}
	kind, fIdx, wIdx := ResolveInspectorTarget(m, p.ctrl.SelectedComp, p.ctrl.SelectedHardwareID, hwSnap)
	if kind == "hardware" && hwSnap != nil {
		if it := hwSnap.Find(p.ctrl.SelectedHardwareID); it != nil {
			return p.layoutHardwarePropertyGrid(gtx, th, *it)
		}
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
	cats = FilterSchemaCategories(kind, cats)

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
	// True Aircraft Overview summary when nothing specific is selected
	if kind == "aircraft" {
		ovKey := "aircraft_overview"
		ovExp := p.isCatExpanded(ovKey, true)
		rows = append(rows, gridRow{isCat: true, catK: ovKey, title: "Aircraft Overview", exp: ovExp})
		if ovExp {
			for _, fn := range p.aircraftOverviewSummaryRows(th, m) {
				rows = append(rows, gridRow{custom: fn})
			}
		}
	}
	// Dedicated Scale & Dimensions, Nose/Tail Caps, and Rotation section for any selected fuselage, canopy, or nacelle
	if kind == "fuselage" && fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) && len(m.Geometry.Fuselages[fIdx].Sections) > 0 {
		fsKey := "fus_scale_dims"
		fsExp := p.isCatExpanded(fsKey, true)
		rows = append(rows, gridRow{isCat: true, catK: fsKey, title: "Scale & Dimensions", exp: fsExp})
		if fsExp {
			for _, fn := range p.fuselageScaleRows(th, m, fIdx) {
				rows = append(rows, gridRow{custom: fn})
			}
		}
		capKey := "fus_nose_tail_caps"
		capExp := p.isCatExpanded(capKey, true)
		rows = append(rows, gridRow{isCat: true, catK: capKey, title: "Nose & Tail Caps", exp: capExp})
		if capExp {
			for _, fn := range p.fuselageCapRows(th, m, fIdx) {
				rows = append(rows, gridRow{custom: fn})
			}
		}
		rotKey := "fus_rotation"
		rotExp := p.isCatExpanded(rotKey, p.ctrl.IsExpertWorkspace())
		rows = append(rows, gridRow{isCat: true, catK: rotKey, title: "Rotation (Euler XYZ)", exp: rotExp})
		if rotExp {
			f := m.Geometry.Fuselages[fIdx]
			fi := fIdx
			for _, fn := range p.rotationRowsPreview(th, fmt.Sprintf("fus_%d_%s", fi, f.ID), f.RotationDeg,
				func(next math3d.Vec3) {
					p.previewModelEdit(func(pm *model.AircraftModel) {
						if fi < len(pm.Geometry.Fuselages) {
							pm.Geometry.Fuselages[fi].RotationDeg = next
						}
					})
				},
				func(next math3d.Vec3) {
					p.ctrl.SetFuselageRotation(fi, next)
				},
			) {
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
					gridRow{custom: p.flyoutSliderRow(th, "nc_len_"+fTag, "Nosecone Length (m)", fmt.Sprintf("%.3f m", nLen), nLen, MinInspectorDimM, 5.0, func(v float64) {
						p.ctrl.SetFuselageNosecone(fi, curLaw, v, nDia)
					})},
					gridRow{custom: p.flyoutSliderRow(th, "nc_dia_"+fTag, "Base Diameter (m)", fmt.Sprintf("%.3f m", nDia), nDia, MinInspectorDimM, 2.0, func(v float64) {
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
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return components.Button(gtx, th, p.click("wing_split_"+idTag), "Split Wing Span", components.ButtonSecondary, components.ButtonCompact, false, func() {
						p.ctrl.SplitWingSpan(wi)
					})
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
			for _, fn := range p.wingControlSurfaceRows(th, m, wi) {
				rows = append(rows, gridRow{custom: fn})
			}
		}

		wrKey := "wing_rot_thick"
		wrExp := p.isCatExpanded(wrKey, p.ctrl.IsExpertWorkspace())
		rows = append(rows, gridRow{isCat: true, catK: wrKey, title: "Rotation & Skin Gauge", exp: wrExp})
		if wrExp {
			rows = append(rows, gridRow{custom: p.wingThicknessRow(th, w, wi)})
			for _, fn := range p.rotationRowsPreview(th, fmt.Sprintf("wing_%d_%s", wi, w.ID), w.RotationDeg,
				func(next math3d.Vec3) {
					p.previewModelEdit(func(pm *model.AircraftModel) {
						if wi < len(pm.Geometry.Wings) {
							pm.Geometry.Wings[wi].RotationDeg = next
						}
					})
				},
				func(next math3d.Vec3) {
					p.ctrl.SetWingRotation(wi, next)
				},
			) {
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
						return components.Button(gtx, th, p.click("bp_clear"), "Hide Blueprint Plane", components.ButtonSecondary, components.ButtonCompact, false, func() {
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

	// Nacelles & Propellers transform, propeller geometry, wall thickness, rotation & delete controls
	if len(m.Geometry.Nacelles) > 0 {
		nacKey := "nacelles_thick_rot"
		selNacIdx, isNacSel := p.ctrl.ResolveNacelleIndex(p.ctrl.SelectedComp)
		nacExp := p.isCatExpanded(nacKey, isNacSel)
		rows = append(rows, gridRow{isCat: true, catK: nacKey, title: fmt.Sprintf("Nacelles & Props (%d)", len(m.Geometry.Nacelles)), exp: nacExp})
		if nacExp {
			for ni, nac := range m.Geometry.Nacelles {
				nIdx := ni
				nSpec := nac
				nTag := fmt.Sprintf("nac_%d_%s", nIdx, nSpec.ID)
				rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Nacelle", shortComponentName(nSpec.Name), nIdx == selNacIdx)
				}})
				rows = append(rows, gridRow{custom: p.flyoutSliderRow(th, nTag+"_ox", "Origin X (m)", fmt.Sprintf("%.2f m", nSpec.OriginCAD.X), nSpec.OriginCAD.X, -5.0, 25.0, func(v float64) {
					orig := nSpec.OriginCAD
					orig.X = v
					p.ctrl.SetNacelleOrigin(nIdx, orig)
				})})
				rows = append(rows, gridRow{custom: p.flyoutSliderRow(th, nTag+"_oy", "Origin Y (m)", fmt.Sprintf("%.2f m", nSpec.OriginCAD.Y), nSpec.OriginCAD.Y, -10.0, 10.0, func(v float64) {
					orig := nSpec.OriginCAD
					orig.Y = v
					p.ctrl.SetNacelleOrigin(nIdx, orig)
				})})
				rows = append(rows, gridRow{custom: p.flyoutSliderRow(th, nTag+"_oz", "Origin Z (m)", fmt.Sprintf("%.2f m", nSpec.OriginCAD.Z), nSpec.OriginCAD.Z, -5.0, 5.0, func(v float64) {
					orig := nSpec.OriginCAD
					orig.Z = v
					p.ctrl.SetNacelleOrigin(nIdx, orig)
				})})
				if pSpec, ok := component.PropellerSpecFromNacelle(nSpec); ok {
					rows = append(rows, gridRow{custom: p.flyoutSliderRow(th, nTag+"_pdia", "Prop Diameter (m)", fmt.Sprintf("%.3f m", pSpec.DiameterM), pSpec.DiameterM, MinInspectorDimM, 4.0, func(v float64) {
						p.ctrl.UpdatePropellerParams(nIdx, v, pSpec.PitchM, pSpec.Blades, pSpec.SpinnerDiaM, pSpec.Config)
					})})
					rows = append(rows, gridRow{custom: p.flyoutSliderRow(th, nTag+"_ppit", "Prop Pitch (m)", fmt.Sprintf("%.3f m", pSpec.PitchM), pSpec.PitchM, MinInspectorDimM, 4.0, func(v float64) {
						p.ctrl.UpdatePropellerParams(nIdx, pSpec.DiameterM, v, pSpec.Blades, pSpec.SpinnerDiaM, pSpec.Config)
					})})
					rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
						return components.PropRowStepper(gtx, th, "Blades", fmt.Sprintf("%d", pSpec.Blades), true,
							p.click(nTag+"_bld_dec"), p.click(nTag+"_bld_inc"),
							func() {
								if pSpec.Blades > 2 {
									p.ctrl.UpdatePropellerParams(nIdx, pSpec.DiameterM, pSpec.PitchM, pSpec.Blades-1, pSpec.SpinnerDiaM, pSpec.Config)
								}
							},
							func() {
								if pSpec.Blades < 8 {
									p.ctrl.UpdatePropellerParams(nIdx, pSpec.DiameterM, pSpec.PitchM, pSpec.Blades+1, pSpec.SpinnerDiaM, pSpec.Config)
								}
							})
					}})
					rows = append(rows, gridRow{custom: p.flyoutSliderRow(th, nTag+"_pspin", "Spinner Dia (m)", fmt.Sprintf("%.3f m", pSpec.SpinnerDiaM), pSpec.SpinnerDiaM, MinInspectorDimM, 0.80, func(v float64) {
						p.ctrl.UpdatePropellerParams(nIdx, pSpec.DiameterM, pSpec.PitchM, pSpec.Blades, v, pSpec.Config)
					})})
					rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
						nextCfg := component.PropConfigPusher
						if pSpec.Config == component.PropConfigPusher {
							nextCfg = component.PropConfigTractor
						}
						return components.PropRowStepper(gtx, th, "Mount", strings.ToUpper(pSpec.Config), true,
							p.click(nTag+"_cfg_l"), p.click(nTag+"_cfg_r"),
							func() {
								p.ctrl.UpdatePropellerParams(nIdx, pSpec.DiameterM, pSpec.PitchM, pSpec.Blades, pSpec.SpinnerDiaM, nextCfg)
							},
							func() {
								p.ctrl.UpdatePropellerParams(nIdx, pSpec.DiameterM, pSpec.PitchM, pSpec.Blades, pSpec.SpinnerDiaM, nextCfg)
							})
					}})
				}
				rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					curMM := nSpec.EffectiveWallThicknessMM()
					dispMM := curMM
					valText := fmt.Sprintf("%.1f mm", curMM)
					if curMM <= 0 {
						dispMM = 8.0
						valText = "Auto (8.0 mm)"
					}
					fl := p.slider(fmt.Sprintf("nac_wall_%d_%s", nIdx, nSpec.ID))
					d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Wall / Skin (mm)", valText, fl, dispMM, 1.5, 80.0)
					if ev.DragEnd {
						p.ctrl.SetNacelleWallThicknessMM(nIdx, ev.Value)
					}
					return d
				}})
				for _, fn := range p.rotationRows(th, nTag, nSpec.RotationDeg, func(next math3d.Vec3) {
					p.ctrl.SetNacelleRotation(nIdx, next)
				}) {
					rows = append(rows, gridRow{custom: fn})
				}
				rows = append(rows, gridRow{custom: func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, p.click(nTag+"_del"), "Delete "+shortComponentName(nSpec.Name), components.ButtonDanger, components.ButtonCompact, false, func() {
							p.ctrl.DeleteNacelle(nIdx)
						})
					})
				}})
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

	// Wave 4 (#116): Component Parenting & Snap controls for selected airframe part
	if childID, childName := p.resolveSelectedChildID(m, kind, fIdx, wIdx); childID != "" {
		parKey := "w8_parenting_snap"
		parExp := p.isCatExpanded(parKey, p.ctrl.Viewport.AttachSnapNodes || p.ctrl.IsExpertWorkspace())
		rows = append(rows, gridRow{isCat: true, catK: parKey, title: "Parenting & Snap Nodes", exp: parExp})
		if parExp {
			for _, fn := range p.parentingSnapRows(th, m, childID, childName) {
				rows = append(rows, gridRow{custom: fn})
			}
		}
	}

	// Wave 4 (#117): CompGeom Honest OML Wetted-Area & Volume Accounting
	cgKey := "w8_compgeom_oml"
	cgExp := p.isCatExpanded(cgKey, true)
	rows = append(rows, gridRow{isCat: true, catK: cgKey, title: "CompGeom OML Accounting", exp: cgExp})
	if cgExp {
		for _, fn := range p.compGeomRows(th) {
			rows = append(rows, gridRow{custom: fn})
		}
	}

	// Wave 4 (#130): Parametric Karman Wing-Body Fairings
	kfKey := "w8_karman_fairing"
	kfExp := p.isCatExpanded(kfKey, len(p.ctrl.Wave4Fairings()) > 0 || p.ctrl.IsExpertWorkspace())
	rows = append(rows, gridRow{isCat: true, catK: kfKey, title: "Karman Wing-Body Fairing", exp: kfExp})
	if kfExp {
		for _, fn := range p.karmanFairingRows(th, m) {
			rows = append(rows, gridRow{custom: fn})
		}
	}

	// Wave 4 (#124): Interactive L3 3D Morino Panel & Surface Cp Overlay
	l3Key := "w8_l3_panel"
	l3Exp := p.isCatExpanded(l3Key, p.ctrl.L3PanelSnapshot().Result != nil || p.ctrl.IsExpertWorkspace())
	rows = append(rows, gridRow{isCat: true, catK: l3Key, title: "L3 3D Panel & Surface Cp", exp: l3Exp})
	if l3Exp {
		for _, fn := range p.l3PanelControlRows(th) {
			rows = append(rows, gridRow{custom: fn})
		}
	}

	type sectionGroup struct {
		catK  string
		title string
		exp   bool
		items []gridRow
	}
	var groups []sectionGroup
	for _, r := range rows {
		if r.isCat {
			groups = append(groups, sectionGroup{catK: r.catK, title: r.title, exp: r.exp})
		} else if len(groups) > 0 {
			groups[len(groups)-1].items = append(groups[len(groups)-1].items, r)
		} else {
			groups = append(groups, sectionGroup{items: []gridRow{r}})
		}
	}

	layoutCardBody := func(gtx layout.Context, g sectionGroup) layout.Dimensions {
		total := len(g.items)
		offset := 0
		if g.title != "" {
			total++
			offset = 1
		}
		cardList := layout.List{Axis: layout.Vertical}
		return cardList.Layout(gtx, total, func(gtx layout.Context, idx int) layout.Dimensions {
			if offset == 1 && idx == 0 {
				ck, exp := g.catK, g.exp
				return components.CategoryHeader(gtx, th, p.click("cat_"+ck), g.title, exp, func() {
					p.catExpanded[ck] = !exp
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			}
			it := g.items[idx-offset]
			if it.custom != nil {
				return it.custom(gtx)
			}
			return p.layoutPropRow(gtx, th, m, fIdx, wIdx, it.def, it.even)
		})
	}

	dims := p.list.Layout(gtx, len(groups), func(gtx layout.Context, i int) layout.Dimensions {
		g := groups[i]
		botDp := unit.Dp(8)
		if i == len(groups)-1 {
			botDp = unit.Dp(16)
		}
		return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(2), Bottom: botDp}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}, func(gtx layout.Context) layout.Dimensions {
				return layoutCardBody(gtx, g)
			})
		})
	})
	drawThinScrollbar(gtx, th, &p.list, len(groups), dims)
	return dims
}

// layoutInspectorSelectionMetaBar renders the single-home passive selection readout
// (Material · Mass · Station X) inside the Right Inspector header so it never floats
// over the 3D viewport or duplicates in the bottom status bar.
func layoutInspectorSelectionMetaBar(gtx layout.Context, th *theme.Theme, info app.PartInspectInfo, titleHasPartName bool) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X
	meta := fmt.Sprintf("%s · %.1f kg · X=%.2fm", info.Material, info.MassKg, info.StationX)
	if !titleHasPartName && strings.TrimSpace(info.Name) != "" {
		meta = fmt.Sprintf("%s · %s · %.1f kg", info.Name, info.Material, info.MassKg)
	}
	mgtx := gtx
	mgtx.Constraints = layout.Exact(image.Pt(w, barH))
	layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(mgtx, func(gtx layout.Context) layout.Dimensions {
		lbl := panelLabel(th, meta)
		lbl.TextSize = unit.Sp(12)
		lbl.Color = th.Pal.TextSecondary
		lbl.MaxLines = 1
		return panelCenteredLabel(gtx, barH, layout.W, lbl)
	})
	return layout.Dimensions{Size: image.Pt(w, barH)}
}

// layoutInspectorTabStrip renders a flush Industrial CAD sub-tab strip with
// auto-fit compact padding and a 2px bottom AccentPrimary active indicator so
// all Inspector tab labels stay crisp without ellipsis truncation.
func layoutInspectorTabStrip(
	gtx layout.Context,
	th *theme.Theme,
	labels []string,
	active int,
	clicks []widget.Clickable,
	onSelect func(int),
) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return components.SubTabStrip(gtx, th, clicks, labels, active, onSelect)
	})
}
