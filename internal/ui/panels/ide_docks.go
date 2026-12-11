package panels

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/Ingeniumware/aperture/internal/ui/app"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/components"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/dock"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/schema"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
	"github.com/Ingeniumware/aperture/pkg/blueprint/dfm"
	"github.com/Ingeniumware/aperture/pkg/hardware"
	"github.com/Ingeniumware/aperture/pkg/livery"
	"github.com/Ingeniumware/gongjang-core/pkg/materials"
	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
	"github.com/Ingeniumware/aperture/pkg/model"
	"github.com/Ingeniumware/gongjang-core/pkg/plm"
	"github.com/Ingeniumware/gongjang-core/pkg/render/camera"
	"github.com/Ingeniumware/aperture/pkg/render/scene"
	"github.com/Ingeniumware/gongjang-core/pkg/render/swrast"
)

// ============================================================================
// 1. IDEExplorerPanel (Left Dock: Project | Primitives | Loop 2D)
// ============================================================================

// IDEExplorerPanel implements the SCADE/CATIA-style Left Dock with an
// expandable Project Explorer tree, a schema-driven Aerospace Primitives
// catalog, and the embedded 2D Cross-Section Loop Editor.
type IDEExplorerPanel struct {
	ctrl       *app.Controller
	sc         *schema.UISchema
	activeTab  int // 0=Project, 1=Primitives, 2=Loop 2D
	tabClicks  [3]widget.Clickable
	list       widget.List
	loopEditor *ComponentTreePanel

	expanded map[string]bool
	clicks   map[string]*widget.Clickable
	btnDel   widget.Clickable
}

// NewIDEExplorerPanel creates the Left Dock explorer panel.
func NewIDEExplorerPanel(ctrl *app.Controller, sc *schema.UISchema) *IDEExplorerPanel {
	return &IDEExplorerPanel{
		ctrl:       ctrl,
		sc:         sc,
		loopEditor: &ComponentTreePanel{ctrl: ctrl},
		expanded: map[string]bool{
			"root_ac":    true,
			"geom":       true,
			"fuselages":  true,
			"wings":      true,
			"kinematics": false,
			"prop":       false,
			"stealth":    false,
			"materials":  false,
			"prim_0":     true,
			"prim_1":     true,
			"prim_2":     true,
		},
		clicks: make(map[string]*widget.Clickable),
	}
}

func (p *IDEExplorerPanel) ID() dock.PanelID              { return "ide_explorer" }
func (p *IDEExplorerPanel) Title() string                 { return "Project Explorer" }
func (p *IDEExplorerPanel) SetSchema(sc *schema.UISchema) { p.sc = sc }

func (p *IDEExplorerPanel) click(key string) *widget.Clickable {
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

func (p *IDEExplorerPanel) isExpanded(key string, def bool) bool {
	if p.expanded == nil {
		p.expanded = make(map[string]bool)
	}
	v, ok := p.expanded[key]
	if !ok {
		p.expanded[key] = def
		return def
	}
	return v
}

func (p *IDEExplorerPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.sc == nil {
		p.sc, _ = schema.LoadDefault()
	}
	if p.loopEditor == nil {
		p.loopEditor = &ComponentTreePanel{ctrl: p.ctrl}
	}
	p.list.Axis = layout.Vertical
	m := p.ctrl.Store.Snapshot()

	hdrTitle := "Project Explorer"
	switch p.activeTab {
	case 1:
		hdrTitle = "Primitives Catalog"
	case 2:
		hdrTitle = "Cross-Section Loop 2D"
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var extra layout.Widget
			if p.activeTab == 0 && (p.ctrl.SelectedComp > 0 || p.ctrl.SelectedHardwareID != "") {
				extra = func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnDel, "Del", false, func() {
						if p.ctrl.SelectedHardwareID != "" {
							p.ctrl.RemoveHardware(p.ctrl.SelectedHardwareID)
						} else {
							p.ctrl.DeleteSelectedComponent()
						}
					})
				}
			}
			return components.DockHeader(gtx, th, hdrTitle, extra)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			switch p.activeTab {
			case 1:
				return p.layoutPrimitives(gtx, th)
			case 2:
				return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return p.loopEditor.layoutCrossSectionEditor(gtx, th, m)
				})
			default:
				return p.layoutProjectTree(gtx, th, m)
			}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.BottomTabStrip(gtx, th, []string{"Project", "Primitives", "Loop 2D"}, p.activeTab, p.tabClicks[:], func(idx int) {
				p.activeTab = idx
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
	)
}

type explorerRow struct {
	key         string
	depth       int
	hasChildren bool
	expanded    bool
	selected    bool
	tag         string
	label       string
	meta        string
	onClick     func()
}

func (p *IDEExplorerPanel) layoutProjectTree(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	var rows []explorerRow
	add := func(r explorerRow) { rows = append(rows, r) }

	acExp := p.isExpanded("root_ac", true)
	add(explorerRow{
		key: "root_ac", depth: 0, hasChildren: true, expanded: acExp,
		selected: p.ctrl.SelectedComp == 0, tag: "AC",
		label: p.ctrl.ActiveAircraftShortName(), meta: m.Meta.Classification,
		onClick: func() {
			if p.ctrl.SelectedComp == 0 {
				p.expanded["root_ac"] = !acExp
			} else {
				p.ctrl.SelectedComp = 0
				p.ctrl.RebuildScene()
			}
			p.ctrl.MarkDirty(app.DirtyLayout)
		},
	})

	if acExp {
		geomExp := p.isExpanded("geom", true)
		add(explorerRow{
			key: "geom", depth: 1, hasChildren: true, expanded: geomExp,
			tag: "CAD", label: "Geometry",
			meta: fmt.Sprintf("%d parts", len(m.Geometry.Fuselages)+len(m.Geometry.Wings)),
			onClick: func() {
				p.expanded["geom"] = !geomExp
				p.ctrl.MarkDirty(app.DirtyLayout)
			},
		})

		if geomExp {
			fusExp := p.isExpanded("fuselages", true)
			add(explorerRow{
				key: "fuselages", depth: 2, hasChildren: len(m.Geometry.Fuselages) > 0, expanded: fusExp,
				tag: "BOD", label: "Fuselages", meta: fmt.Sprintf("%d", len(m.Geometry.Fuselages)),
				onClick: func() {
					p.expanded["fuselages"] = !fusExp
					p.ctrl.MarkDirty(app.DirtyLayout)
				},
			})
			if fusExp {
				for i, f := range m.Geometry.Fuselages {
					idx := i
					fus := f
					compID := uint32(idx + 1)
					fKey := fmt.Sprintf("fus_%d", idx)
					fExp := p.isExpanded(fKey, false)
					add(explorerRow{
						key: fKey, depth: 3, hasChildren: len(fus.Sections) > 0, expanded: fExp,
						selected: p.ctrl.SelectedComp == compID,
						tag:      "FUS", label: shortComponentName(fus.Name),
						meta: fmt.Sprintf("%d sta", len(fus.Sections)),
						onClick: func() {
							p.ctrl.SelectedHardwareID = ""
							if p.ctrl.SelectedComp == compID {
								p.expanded[fKey] = !fExp
							} else {
								p.ctrl.SelectedComp = compID
								p.ctrl.RebuildScene()
							}
							p.ctrl.MarkDirty(app.DirtyLayout)
						},
					})
					if fExp {
						for si, sec := range fus.Sections {
							sIdx := si
							sx := sec.StationX
							add(explorerRow{
								key: fmt.Sprintf("fus_%d_sta_%d", idx, sIdx), depth: 4,
								selected: p.ctrl.SelectedComp == compID && p.ctrl.ActiveStation == sIdx,
								tag:      "STA", label: fmt.Sprintf("Loop %d", sIdx+1),
								meta: fmt.Sprintf("X=%.2fm", sx),
								onClick: func() {
									p.ctrl.SelectedHardwareID = ""
									p.ctrl.SelectedComp = compID
									p.ctrl.ActiveStation = sIdx
									p.ctrl.RebuildScene()
									p.ctrl.MarkDirty(app.DirtyLayout)
								},
							})
						}
					}
				}
			}

			wingExp := p.isExpanded("wings", true)
			add(explorerRow{
				key: "wings", depth: 2, hasChildren: len(m.Geometry.Wings) > 0, expanded: wingExp,
				tag: "AIR", label: "Wings & Empennage", meta: fmt.Sprintf("%d", len(m.Geometry.Wings)),
				onClick: func() {
					p.expanded["wings"] = !wingExp
					p.ctrl.MarkDirty(app.DirtyLayout)
				},
			})
			if wingExp {
				nFus := len(m.Geometry.Fuselages)
				for i, w := range m.Geometry.Wings {
					idx := i
					wg := w
					compID := uint32(nFus + idx + 1)
					tag := "WNG"
					if wg.Role == "vstab" || wg.Role == "hstab" || wg.Role == "vtail" {
						tag = "EMP"
					} else if wg.Role == "canard" {
						tag = "CAN"
					}
					meta := "Single"
					if wg.Symmetric {
						meta = "Sym"
					}
					add(explorerRow{
						key: fmt.Sprintf("wing_%d", idx), depth: 3,
						selected: p.ctrl.SelectedComp == compID,
						tag:      tag, label: shortComponentName(wg.Name), meta: meta,
						onClick: func() {
							p.ctrl.SelectedHardwareID = ""
							p.ctrl.SelectedComp = compID
							p.ctrl.RebuildScene()
							p.ctrl.MarkDirty(app.DirtyLayout)
						},
					})
				}
			}
		}

		// Hardware & Internals (3D Packaging Tree)
		hwExp := p.isExpanded("hardware", true)
		var hwItems []hardware.HardwareItem
		if p.ctrl.LiveHardware != nil {
			hwItems = p.ctrl.LiveHardware.Items
		}
		add(explorerRow{
			key: "hardware", depth: 1, hasChildren: len(hwItems) > 0, expanded: hwExp,
			tag: "HW", label: "Hardware & Internals", meta: fmt.Sprintf("%d items", len(hwItems)),
			onClick: func() {
				p.expanded["hardware"] = !hwExp
				p.ctrl.MarkDirty(app.DirtyLayout)
			},
		})
		if hwExp {
			clashIDs := p.ctrl.LiveHWPack.ClashIDs
			for _, it := range hwItems {
				item := it
				tag := hwCategoryTag(item)
				meta := fmt.Sprintf("%.0fkg", item.DryMassKg*float64(item.InstanceCount()))
				if clashIDs != nil && clashIDs[item.ID] {
					tag = "!"
					meta = "CLASH"
				}
				add(explorerRow{
					key: "hw_" + item.ID, depth: 2,
					selected: p.ctrl.SelectedHardwareID == item.ID,
					tag:      tag, label: shortComponentName(item.Name), meta: meta,
					onClick: func() {
						p.ctrl.SelectedHardwareID = item.ID
						p.ctrl.SelectedComp = 0
						p.ctrl.RebuildScene()
						p.ctrl.MarkDirty(app.DirtyLayout)
					},
				})
			}
		}

		// Kinematics
		kinExp := p.isExpanded("kinematics", false)
		kinCount := 8
		if p.ctrl.LiveRig != nil && len(p.ctrl.LiveRig.Parts) > 0 {
			kinCount = len(p.ctrl.LiveRig.Parts)
		}
		add(explorerRow{
			key: "kinematics", depth: 1, hasChildren: true, expanded: kinExp,
			tag: "KIN", label: "Kinematics", meta: fmt.Sprintf("%d parts", kinCount),
			onClick: func() {
				p.expanded["kinematics"] = !kinExp
				p.ctrl.MarkDirty(app.DirtyLayout)
			},
		})
		if kinExp {
			mechs := []struct{ k, lbl, val string }{
				{"k_flap", "Flaps", fmt.Sprintf("%.0f°", p.ctrl.FlapDeg)},
				{"k_ail", "Ailerons", fmt.Sprintf("%+.0f°", p.ctrl.AileronDeg)},
				{"k_elev", "Elevators", fmt.Sprintf("%+.0f°", p.ctrl.ElevatorDeg)},
				{"k_rud", "Rudder", fmt.Sprintf("%+.0f°", p.ctrl.RudderDeg)},
				{"k_gear", "Landing Gear", fmt.Sprintf("%.0f%%", p.ctrl.GearDeploy01*100)},
				{"k_bay", "Weapons Bay", fmt.Sprintf("%.0f°", p.ctrl.BayDoorDeg)},
				{"k_canopy", "Canopy", fmt.Sprintf("%.0f°", p.ctrl.CanopyDeg)},
				{"k_tvc", "TVC Nozzle", fmt.Sprintf("%+.0f°", p.ctrl.TVCPitchDeg)},
			}
			for _, mc := range mechs {
				add(explorerRow{
					key: mc.k, depth: 2, tag: "ACT", label: mc.lbl, meta: mc.val,
				})
			}
		}

		// Propulsion
		propExp := p.isExpanded("prop", false)
		add(explorerRow{
			key: "prop", depth: 1, hasChildren: true, expanded: propExp,
			tag: "ENG", label: "Propulsion", meta: fmt.Sprintf("%.1f kN", p.ctrl.LiveProp.NetThrustKN),
			onClick: func() {
				p.expanded["prop"] = !propExp
				p.ctrl.MarkDirty(app.DirtyLayout)
			},
		})
		if propExp {
			add(explorerRow{key: "prop_thr", depth: 2, label: "Net Thrust", meta: fmt.Sprintf("%.1f kN", p.ctrl.LiveProp.NetThrustKN)})
			add(explorerRow{key: "prop_tsfc", depth: 2, label: "TSFC", meta: fmt.Sprintf("%.1f g/kN·s", p.ctrl.LiveProp.TSFCgPerKNs)})
			add(explorerRow{key: "prop_open", depth: 2, tag: "TAB", label: "Open Propulsion View", onClick: func() {
				p.ctrl.SetAnalyzeSubTab(1)
				p.ctrl.ActiveDocTab = 2
			}})
		}

		// Stealth / AESA
		stealthExp := p.isExpanded("stealth", false)
		rcsMeta := "N/A"
		if p.ctrl.LiveRadar != nil && p.ctrl.LiveRadar.RCS != nil {
			rcsMeta = fmt.Sprintf("%.1f dBsm", p.ctrl.LiveRadar.RCS.Frontal.MedianDBSM)
		}
		add(explorerRow{
			key: "stealth", depth: 1, hasChildren: true, expanded: stealthExp,
			tag: "RCS", label: "Stealth / AESA", meta: rcsMeta,
			onClick: func() {
				p.expanded["stealth"] = !stealthExp
				p.ctrl.MarkDirty(app.DirtyLayout)
			},
		})
		if stealthExp {
			add(explorerRow{key: "st_ram", depth: 2, label: "RAM Coating", meta: p.ctrl.RadarRAMName})
			add(explorerRow{key: "st_open", depth: 2, tag: "TAB", label: "Open Stealth Audit", onClick: func() {
				p.ctrl.SetAnalyzeSubTab(3)
				p.ctrl.ActiveDocTab = 4
			}})
		}

		// Materials
		matExp := p.isExpanded("materials", false)
		matMeta := shortComponentName(m.Structure.MaterialSpec)
		if idx := strings.Index(matMeta, " "); idx > 0 {
			matMeta = matMeta[:idx]
		}
		add(explorerRow{
			key: "materials", depth: 1, hasChildren: true, expanded: matExp,
			tag: "MAT", label: "Materials", meta: matMeta,
			onClick: func() {
				p.expanded["materials"] = !matExp
				p.ctrl.MarkDirty(app.DirtyLayout)
			},
		})
		if matExp {
			livName := "Default"
			if p.ctrl.ActiveLivery != nil {
				livName = p.ctrl.ActiveLivery.Name
			}
			add(explorerRow{key: "mat_alloy", depth: 2, label: "Airframe Alloy", meta: shortComponentName(m.Structure.MaterialSpec)})
			add(explorerRow{key: "mat_liv", depth: 2, label: "Livery", meta: shortComponentName(livName)})
		}

		// Requirements
		passed, total := computeQuickReqSummary(p.ctrl)
		add(explorerRow{
			key: "reqs", depth: 1, tag: "PLM", label: "Requirements",
			meta: fmt.Sprintf("%d/%d", passed, total),
			onClick: func() {
				p.ctrl.SetExportSubTab(2)
				p.ctrl.ActiveDocTab = 8
				p.ctrl.MarkDirty(app.DirtyLayout)
			},
		})
	}

	dims := p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		r := rows[i]
		return components.TreeRow(gtx, th, p.click(r.key), r.depth, r.hasChildren, r.expanded, r.selected, r.tag, r.label, r.meta, r.onClick)
	})
	drawThinScrollbar(gtx, th, &p.list, len(rows), dims)
	return dims
}

func (p *IDEExplorerPanel) layoutPrimitives(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.sc == nil {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	type primRow struct {
		isCat   bool
		catK    string
		title   string
		exp     bool
		item    schema.PrimitiveItem
		hwCatID string
		hwLabel string
		hwMeta  string
	}
	var rows []primRow
	for ci, cat := range p.sc.Primitives {
		ck := fmt.Sprintf("prim_%d", ci)
		exp := p.isExpanded(ck, true)
		rows = append(rows, primRow{isCat: true, catK: ck, title: cat.Category, exp: exp})
		if exp {
			for _, it := range cat.Items {
				rows = append(rows, primRow{item: it})
			}
		}
	}

	// Dynamic 3D Hardware & Propulsion Catalog grouped into 5 industrial categories
	hwGroups := []struct {
		key   string
		title string
		cats  []hardware.Category
	}{
		{"hw_cat_prop", "Propulsion", []hardware.Category{hardware.CategoryEngine}},
		{"hw_cat_duct", "Inlets & Nozzles", []hardware.Category{hardware.CategoryInletNozzle}},
		{"hw_cat_fuel", "Fuel & Energy", []hardware.Category{hardware.CategoryFuel}},
		{"hw_cat_av", "Avionics & Cockpit", []hardware.Category{hardware.CategoryAvionics, hardware.CategoryCockpit}},
		{"hw_cat_wpn", "Weapons & Gear", []hardware.Category{hardware.CategoryWeapons, hardware.CategoryGear}},
	}
	catalog := hardware.Catalog()
	for _, grp := range hwGroups {
		exp := p.isExpanded(grp.key, true)
		rows = append(rows, primRow{isCat: true, catK: grp.key, title: grp.title, exp: exp})
		if exp {
			for _, entry := range catalog {
				matched := false
				for _, c := range grp.cats {
					if entry.Category == c {
						matched = true
						break
					}
				}
				if !matched {
					continue
				}
				meta := fmt.Sprintf("%.0fkg", entry.DryMassKg)
				if entry.ThrustSLkN > 0 {
					meta = fmt.Sprintf("%.0fkN", entry.ThrustSLkN)
				} else if entry.FuelCapacityKg > 0 {
					meta = fmt.Sprintf("%.0fkgF", entry.FuelCapacityKg)
				}
				rows = append(rows, primRow{
					hwCatID: entry.ID,
					hwLabel: shortComponentName(entry.Name),
					hwMeta:  meta,
				})
			}
		}
	}

	dims := p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		r := rows[i]
		if r.isCat {
			ck := r.catK
			exp := r.exp
			return components.PropCategoryHeader(gtx, th, p.click(ck), r.title, exp, func() {
				p.expanded[ck] = !exp
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}
		if r.hwCatID != "" {
			catID := r.hwCatID
			return components.TreeRow(gtx, th, p.click("hw_prim_"+catID), 1, false, false, false, "+", r.hwLabel, r.hwMeta, func() {
				if _, err := p.ctrl.AddHardwareFromCatalog(catID); err == nil {
					p.ctrl.ShowRCSOverlay = false
					p.ctrl.Shading = swrast.ShadingXRay
					p.ctrl.RebuildScene()
				}
			})
		}
		it := r.item
		return components.TreeRow(gtx, th, p.click("prim_item_"+it.ID), 1, false, false, false, "+", it.Label, it.Meta, func() {
			executePrimitiveCommand(p.ctrl, it.CommandID)
		})
	})
	drawThinScrollbar(gtx, th, &p.list, len(rows), dims)
	return dims
}

// executePrimitiveCommand dispatches aerospace primitive / mechanism commands
// shared between the Primitives Catalog and Geometry menu.
func executePrimitiveCommand(ctrl *app.Controller, cmdID string) {
	switch cmdID {
	case "new_blank":
		_ = ctrl.LoadReferenceAircraft("blank")
		ctrl.LogConsole("CAD", "Created new blank aircraft")
	case "add_wing":
		ctrl.AddWingPrimitive("main_wing", "Wing", 4.2, 2.4, 1.0, 0.35, 0.05, true, math3d.Vec3{X: 6.0, Y: 0.6, Z: 0.0})
	case "add_delta_wing":
		ctrl.AddWingPrimitive("main_wing", "Delta Wing", 4.6, 5.8, 0.6, 0.91, 0.0, true, math3d.Vec3{X: 4.5, Y: 0.55, Z: 0.0})
	case "add_hstab":
		ctrl.AddWingPrimitive("hstab", "Stabilator", 2.2, 1.9, 0.7, 0.58, -0.04, true, math3d.Vec3{X: 11.4, Y: 0.5, Z: -0.05})
	case "add_tail":
		ctrl.AddWingPrimitive("vstab", "Vertical Tail", 2.4, 2.0, 0.7, 0.60, math.Pi/2, false, math3d.Vec3{X: 11.2, Y: 0.0, Z: 0.55})
	case "add_vtail":
		ctrl.AddWingPrimitive("vtail", "Twin V-Tail", 2.4, 1.9, 0.65, 0.62, 0.61, true, math3d.Vec3{X: 11.3, Y: 0.55, Z: 0.35})
	case "add_canard":
		ctrl.AddWingPrimitive("canard", "Canard", 1.8, 1.4, 0.45, 0.55, 0.05, true, math3d.Vec3{X: 2.8, Y: 0.55, Z: 0.15})
	case "add_fuselage":
		ctrl.AddFuselagePrimitive()
	case "actuate_aileron":
		if ctrl.AileronDeg == 0 {
			ctrl.AileronDeg = 15
		} else {
			ctrl.AileronDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Aileron deflection set to %+.0f°", ctrl.AileronDeg)
	case "actuate_flap", "actuate_slat":
		if ctrl.FlapDeg == 0 {
			ctrl.FlapDeg = 25
		} else {
			ctrl.FlapDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "High-lift flaps set to %.0f°", ctrl.FlapDeg)
	case "actuate_speedbrake":
		if ctrl.BayDoorDeg == 0 {
			ctrl.BayDoorDeg = 35
		} else {
			ctrl.BayDoorDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Speedbrake / bay doors set to %.0f°", ctrl.BayDoorDeg)
	case "actuate_bay":
		if ctrl.BayDoorDeg == 0 {
			ctrl.BayDoorDeg = 85
		} else {
			ctrl.BayDoorDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Weapons bay doors set to %.0f°", ctrl.BayDoorDeg)
	case "actuate_gear":
		if ctrl.GearDeploy01 < 0.5 {
			ctrl.GearDeploy01 = 1.0
		} else {
			ctrl.GearDeploy01 = 0.0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Landing gear set to %.0f%%", ctrl.GearDeploy01*100)
	case "actuate_canopy":
		if ctrl.CanopyDeg == 0 {
			ctrl.CanopyDeg = 42
		} else {
			ctrl.CanopyDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Canopy set to %.0f°", ctrl.CanopyDeg)
	case "actuate_tvc":
		if ctrl.TVCPitchDeg == 0 {
			ctrl.TVCPitchDeg = 15
		} else {
			ctrl.TVCPitchDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "2D TVC nozzle pitch set to %+.0f°", ctrl.TVCPitchDeg)
	case "view_stealth":
		ctrl.SetAnalyzeSubTab(3)
		ctrl.ActiveDocTab = 4
		ctrl.MarkDirty(app.DirtyLayout)
	}
}

// ============================================================================
// 2. IDEStructurePanel (Right-Top 35% Dock: Layers | Moving | History)
// ============================================================================

// IDEStructurePanel implements the Right-Top Dock with Layers toggles,
// Moving-Part kinematics sliders, and Undo/Redo edit history.
type IDEStructurePanel struct {
	ctrl      *app.Controller
	activeTab int // 0=Layers, 1=Moving, 2=History
	tabClicks [3]widget.Clickable
	list      widget.List

	// Header buttons
	btnSolid   widget.Clickable
	btnFit     widget.Clickable
	btnAnimate widget.Clickable
	btnReset   widget.Clickable
	btnUndo    widget.Clickable
	btnRedo    widget.Clickable

	// Layer toggles
	togWire  widget.Clickable
	togCp    widget.Clickable
	togRCS   widget.Clickable
	togXRay  widget.Clickable
	togMach  widget.Clickable
	togSlice widget.Clickable
	togDark  widget.Clickable

	// Moving sliders & Linkable Control Mixer state
	slFlap    widget.Float
	slAil     widget.Float
	slElev    widget.Float
	slRud     widget.Float
	slBay     widget.Float
	slGear    widget.Float
	slCanopy  widget.Float
	slTVC     widget.Float
	mixerDeck MixerDeckState
}

// NewIDEStructurePanel creates the Right-Top structure/layers/moving/history panel.
func NewIDEStructurePanel(ctrl *app.Controller) *IDEStructurePanel {
	return &IDEStructurePanel{ctrl: ctrl}
}

func (p *IDEStructurePanel) ID() dock.PanelID { return "ide_structure" }
func (p *IDEStructurePanel) Title() string    { return "Layers & Rig" }

func (p *IDEStructurePanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.list.Axis = layout.Vertical
	hdrTitle := "Display Layers"
	switch p.activeTab {
	case 1:
		hdrTitle = "Moving Parts"
	case 2:
		hdrTitle = "Edit History"
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, hdrTitle, func(gtx layout.Context) layout.Dimensions {
				switch p.activeTab {
				case 1:
					animLbl := "Animate"
					if p.ctrl.Animating {
						animLbl = "Stop"
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return LayoutFlyTopBarButton(gtx, th, p.ctrl)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnAnimate, animLbl, p.ctrl.Animating, func() {
								p.ctrl.Animating = !p.ctrl.Animating
								p.ctrl.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnReset, "Reset", false, func() {
								p.ctrl.GearDeploy01 = 0
								p.ctrl.FlapDeg = 0
								p.ctrl.AileronDeg = 0
								p.ctrl.ElevatorDeg = 0
								p.ctrl.RudderDeg = 0
								p.ctrl.BayDoorDeg = 0
								p.ctrl.CanopyDeg = 0
								p.ctrl.TVCPitchDeg = 0
								p.ctrl.Animating = false
								p.ctrl.RebuildScene()
							})
						}),
					)
				case 2:
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnUndo, "Undo", false, func() { _ = p.ctrl.Undo() })
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnRedo, "Redo", false, func() { _ = p.ctrl.Redo() })
						}),
					)
				default:
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnFit, "Reset View", false, func() {
								p.ctrl.Camera.Snap(camera.PresetIso)
								if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
									p.ctrl.Camera.FitBBox(sc.Primary.BBox)
								}
								p.ctrl.MarkDirty(app.DirtyCamera)
							})
						}),
					)
				}
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			switch p.activeTab {
			case 1:
				return p.layoutMoving(gtx, th)
			case 2:
				return p.layoutHistory(gtx, th)
			default:
				return p.layoutLayers(gtx, th)
			}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.BottomTabStrip(gtx, th, []string{"Layers", "Moving", "History"}, p.activeTab, p.tabClicks[:], func(idx int) {
				p.activeTab = idx
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
	)
}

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
	cadMeshEd     widget.Editor
	cadMeshItemID string
	cadMeshStatus string
	turbAlternator   float64
	turbABFAR        float64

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

func (p *IDEPropertyGridPanel) ID() dock.PanelID              { return "ide_propgrid" }
func (p *IDEPropertyGridPanel) Title() string                 { return "Properties" }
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

func (p *IDEPropertyGridPanel) layoutHardwarePropertyGrid(gtx layout.Context, th *theme.Theme, it hardware.HardwareItem) layout.Dimensions {
	c := p.ctrl
	itemID := it.ID
	cnt := float64(it.InstanceCount())
	mountStr := "Internal"
	if it.Mount == hardware.MountExternal {
		mountStr = "External"
	}
	_, hp, _, fuelFrac := c.HardwareTelemetrySnapshot()
	packStatus := hwPackagingStatus(it.ID, hp)
	pwrStr := fmt.Sprintf("+%.0f / -%.0f kW", it.PowerGenKW*cnt, it.PowerDrawKW*cnt)
	thmStr := fmt.Sprintf("+%.0f / -%.0f kW", it.CoolingCapKW*cnt, it.HeatRejectKW*cnt)

	var rowFns []func(gtx layout.Context) layout.Dimensions
	if it.Category == hardware.CategoryEngine {
		rowFns = append(rowFns, p.turbineCustomizerRows(th, it)...)
	}
	rowFns = append(rowFns,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Selected Hardware", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Name", shortComponentName(it.Name), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Category", string(it.Category), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Mount", mountStr, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Symmetric", it.Symmetric, true, p.click("hw_sym_"+itemID), func() {
				c.SetHardwareSymmetric(itemID, !it.Symmetric)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Position X", fmt.Sprintf("%.2f m", it.PositionCAD.X), false,
				p.click("hw_dec_x_"+itemID), p.click("hw_inc_x_"+itemID),
				func() { c.MoveHardware(itemID, math3d.Vec3{X: -0.20}) },
				func() { c.MoveHardware(itemID, math3d.Vec3{X: 0.20}) },
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Position Y", fmt.Sprintf("%.2f m", it.PositionCAD.Y), true,
				p.click("hw_dec_y_"+itemID), p.click("hw_inc_y_"+itemID),
				func() { c.MoveHardware(itemID, math3d.Vec3{Y: -0.15}) },
				func() { c.MoveHardware(itemID, math3d.Vec3{Y: 0.15}) },
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Position Z", fmt.Sprintf("%.2f m", it.PositionCAD.Z), false,
				p.click("hw_dec_z_"+itemID), p.click("hw_inc_z_"+itemID),
				func() { c.MoveHardware(itemID, math3d.Vec3{Z: -0.10}) },
				func() { c.MoveHardware(itemID, math3d.Vec3{Z: 0.10}) },
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Scale & Dimensions", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			maxLen := 12.0
			if it.LengthM > 12.0 {
				maxLen = 24.0
			}
			fl := p.slider("sl_hw_len_" + itemID)
			components.SetSliderNorm(fl, it.LengthM, 0.05, maxLen)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Length (X)", th.FormatLength(it.LengthM), fl)
			if ch {
				v := math.Max(0.05, components.SliderValue(fl, 0.05, maxLen))
				if math.Abs(v-it.LengthM) > 1e-4 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.LengthM = v })
				}
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			maxWid := 6.0
			if it.WidthM > 6.0 {
				maxWid = 12.0
			}
			fl := p.slider("sl_hw_wid_" + itemID)
			components.SetSliderNorm(fl, it.WidthM, 0.05, maxWid)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Width (Y)", th.FormatLength(it.WidthM), fl)
			if ch {
				v := math.Max(0.05, components.SliderValue(fl, 0.05, maxWid))
				if math.Abs(v-it.WidthM) > 1e-4 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.WidthM = v })
				}
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			maxHgt := 6.0
			if it.HeightM > 6.0 {
				maxHgt = 12.0
			}
			fl := p.slider("sl_hw_hgt_" + itemID)
			components.SetSliderNorm(fl, it.HeightM, 0.05, maxHgt)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Height (Z)", th.FormatLength(it.HeightM), fl)
			if ch {
				v := math.Max(0.05, components.SliderValue(fl, 0.05, maxHgt))
				if math.Abs(v-it.HeightM) > 1e-4 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.HeightM = v })
				}
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			baseLen := 1.0
			if ent, ok := hardware.Lookup(it.CatalogID); ok && ent.LengthM > 0.05 {
				baseLen = ent.LengthM
			}
			curScale := clampF64(it.LengthM/baseLen, 0.25, 3.0)
			fl := p.slider("sl_hw_scale_" + itemID)
			components.SetSliderNorm(fl, curScale*100.0, 25.0, 300.0)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Scale All", fmt.Sprintf("%.0f%%", curScale*100.0), fl)
			if ch {
				newScale := components.SliderValue(fl, 25.0, 300.0) / 100.0
				ratio := newScale / math.Max(curScale, 1e-3)
				if math.Abs(ratio-1.0) > 1e-3 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) {
						h.LengthM = math.Max(0.05, h.LengthM*ratio)
						h.WidthM = math.Max(0.05, h.WidthM*ratio)
						h.HeightM = math.Max(0.05, h.HeightM*ratio)
					})
				}
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Rotation (Euler XYZ)", true, nil)
		},
	)
	rowFns = append(rowFns, p.rotationRows(th, "hw_"+itemID, it.RotationDeg, func(next math3d.Vec3) {
		c.SetHardwareRotation(itemID, next)
	})...)
	if it.FuelCapacityKg > 0 {
		rowFns = append(rowFns, func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("sl_hw_fuel_" + itemID)
			components.SetSliderNorm(fl, fuelFrac*100.0, 0, 100)
			dims, ch := components.PropRowSlider(gtx, th, "Fuel Level", fmt.Sprintf("%.0f%%", fuelFrac*100.0), true, fl)
			if ch {
				c.SetHardwareFuelFraction(components.SliderValue(fl, 0, 100) / 100.0)
			}
			return dims
		})
	}
	rowFns = append(rowFns,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Dry Mass", fmt.Sprintf("%.0f kg", it.DryMassKg*cnt), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Thrust SL", fmt.Sprintf("%.1f kN", it.ThrustSLkN*cnt), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Power Gen/Draw", pwrStr, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Cool / Heat", thmStr, true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Packaging", packStatus, false)
		},
	)
	rowFns = append(rowFns, p.customCADMeshRows(th, it)...)
	rowFns = append(rowFns,
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("hw_rm_"+itemID), "Remove Hardware", false, func() {
							c.RemoveHardware(itemID)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("hw_back_airframe"), "Airframe", false, func() {
							c.SelectedHardwareID = ""
							c.MarkDirty(app.DirtyLayout)
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Built-Up Mass, CG & Packaging", true, nil)
		},
	)
	rowFns = append(rowFns, p.builtUpMassRows(th)...)

	dims := p.list.Layout(gtx, len(rowFns), func(gtx layout.Context, i int) layout.Dimensions {
		return rowFns[i](gtx)
	})
	drawThinScrollbar(gtx, th, &p.list, len(rowFns), dims)
	return dims
}

func (p *IDEPropertyGridPanel) customCADMeshRows(th *theme.Theme, it hardware.HardwareItem) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	itemID := it.ID
	if p.cadMeshItemID != itemID {
		p.cadMeshItemID = itemID
		p.cadMeshEd.SingleLine = true
		p.cadMeshEd.Submit = true
		p.cadMeshEd.SetText(scene.GetCustomHardwareMeshOverride(itemID))
		p.cadMeshStatus = ""
	}
	applyPath := func() {
		rawPath := strings.TrimSpace(p.cadMeshEd.Text())
		if rawPath == "" {
			scene.SetCustomHardwareMeshOverride(itemID, "")
			p.cadMeshStatus = "Reverted to procedural CAD mesh"
			c.RebuildScene()
			c.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
			return
		}
		target := math3d.Vec3{
			X: math.Max(it.LengthM, 0.05),
			Y: math.Max(it.WidthM, 0.05),
			Z: math.Max(it.HeightM, 0.05),
		}
		mb, err := scene.LoadCustomHardwareMesh(rawPath, target, it.PositionCAD, 1000)
		if err != nil {
			p.cadMeshStatus = fmt.Sprintf("Import error: %v", err)
			c.MarkDirty(app.DirtyLayout)
			return
		}
		scene.SetCustomHardwareMeshOverride(itemID, rawPath)
		p.cadMeshStatus = fmt.Sprintf("Loaded %s (%d tris)", filepath.Base(rawPath), mb.TriangleCount())
		c.RebuildScene()
		c.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
	}
	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Custom CAD Mesh (.STL / .OBJ)", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			for {
				ev, ok := p.cadMeshEd.Update(gtx)
				if !ok {
					break
				}
				if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
					applyPath()
				}
			}
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Stack{}.Layout(gtx,
							layout.Expanded(func(gtx layout.Context) layout.Dimensions {
								sz := gtx.Constraints.Min
								paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
								paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{
									Path:  clip.Rect{Max: sz}.Path(),
									Width: 1,
								}.Op())
								return layout.Dimensions{Size: sz}
							}),
							layout.Stacked(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									ed := material.Editor(th.Mat, &p.cadMeshEd, "/path/to/engine.stl or .obj")
									ed.TextSize = unit.Sp(12)
									ed.Color = th.Pal.TextPrimary
									ed.HintColor = th.Pal.TextMuted
									return ed.Layout(gtx)
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, p.click("hw_cad_apply_"+itemID), "Apply", false, applyPath)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, p.click("hw_cad_clear_"+itemID), "Clear", false, func() {
										p.cadMeshEd.SetText("")
										scene.SetCustomHardwareMeshOverride(itemID, "")
										p.cadMeshStatus = "Cleared custom CAD mesh"
										c.RebuildScene()
										c.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
									})
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if p.cadMeshStatus == "" {
							return layout.Dimensions{}
						}
						return layout.Inset{Top: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, p.cadMeshStatus)
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						})
					}),
				)
			})
		},
	}
}

func (p *IDEPropertyGridPanel) builtUpMassRows(th *theme.Theme) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	hm, hp, hd, fuelFrac := c.HardwareTelemetrySnapshot()
	clashSummary := "OK (0)"
	if len(hp.Issues) > 0 {
		clashSummary = fmt.Sprintf("%d issues", len(hp.Issues))
	}
	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Airframe Struct", fmt.Sprintf("%.0f kg", hm.AirframeStructKg), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Hardware Dry", fmt.Sprintf("%.0f kg", hm.HardwareDryKg), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Fuel Mass", fmt.Sprintf("%.0f kg", hm.FuelMassKg), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("sl_global_fuel_frac")
			components.SetSliderNorm(fl, fuelFrac*100.0, 0, 100)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Fuel Fraction", fmt.Sprintf("%.0f%%", fuelFrac*100.0), fl)
			if ch {
				c.SetHardwareFuelFraction(components.SliderValue(fl, 0, 100) / 100.0)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Total MTOW", fmt.Sprintf("%.0f kg", hm.TotalMassKg), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "CG X / Travel", fmt.Sprintf("%.2fm (Δ%.2fm)", hm.CG.X, hm.CGShiftM), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Installed T/W", fmt.Sprintf("%.2f", hd.InstalledTWR), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Power Gen/Draw", fmt.Sprintf("%.0f / %.0f kW", hp.PowerGenKW, hp.PowerDrawKW), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Thermal Cool/Heat", fmt.Sprintf("%.0f / %.0f kW", hp.CoolingCapKW, hp.HeatRejectKW), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Packaging Clashes", clashSummary, true)
		},
	}
}

// ApplyTurbineCycleToHardware evaluates hardware.EstimateCycleFromTurbineParams
// and writes the coupled thrust, mass, and physical dimensions onto the selected
// engine HardwareItem via ctrl.UpdateHardwareItem (rebuilding 3D engine meshes).
func ApplyTurbineCycleToHardware(ctrl *app.Controller, itemID string, params hardware.TurbineCycleParams) (hardware.TurbineCycleEstimate, bool) {
	est := hardware.EstimateCycleFromTurbineParams(params)
	if ctrl == nil || itemID == "" {
		return est, false
	}
	diam := clampF64(params.DiameterM, 0.25, 4.0)
	thrustKN := est.DryThrustKN
	if params.Afterburner && est.ABThrustKN > thrustKN {
		thrustKN = est.ABThrustKN
	}
	ok := ctrl.UpdateHardwareItem(itemID, func(it *hardware.HardwareItem) {
		it.ThrustSLkN = thrustKN
		it.DryMassKg = est.DryMassKg
		it.LengthM = math.Max(0.35, est.LengthM)
		it.WidthM = diam
		it.HeightM = diam
	})
	return est, ok
}

func (p *IDEPropertyGridPanel) seedTurbineFromItem(it hardware.HardwareItem, oemEngines []hardware.CatalogEntry) {
	syncKey := it.ID + "|" + it.CatalogID
	if p.turbSyncKey == syncKey {
		return
	}
	p.turbSyncKey = syncKey
	p.turbPresetIdx = 0
	for i, e := range oemEngines {
		if strings.EqualFold(e.ID, it.CatalogID) {
			p.turbPresetIdx = i
			break
		}
	}

	entry, ok := hardware.Lookup(it.CatalogID)
	diam := it.WidthM
	if diam <= 0.1 && ok {
		diam = entry.WidthM
	}
	if diam <= 0.1 {
		diam = 1.0
	}
	bpr := 0.60
	lpc := 3
	hpc := 6
	t4 := 1800.0
	t7 := 2150.0
	ab := true
	idle := 0.30
	hptPR := 0.25
	lptPR := 0.35
	hyd := 0.40
	alt := 0.40
	abFAR := 0.080
	if ok {
		bpr = entry.BPR
		if entry.LPCStages > 0 {
			lpc = entry.LPCStages
		}
		if entry.HPCStages > 0 {
			hpc = entry.HPCStages
		}
		if entry.CombustorTempK > 0 {
			t4 = entry.CombustorTempK
		}
		ab = entry.ABThrustKN > entry.DryThrustKN || entry.ABTempK > 0
		if entry.ABTempK > 0 {
			t7 = entry.ABTempK
		}
		if entry.IdleThrottle > 0 {
			idle = entry.IdleThrottle
		}
		if entry.HPTPR > 0 {
			hptPR = entry.HPTPR
		}
		if entry.LPTPR > 0 {
			lptPR = entry.LPTPR
		}
		if entry.HydraulicLoad > 0 {
			hyd = entry.HydraulicLoad
		}
		if entry.AlternatorLoad > 0 {
			alt = entry.AlternatorLoad
		}
		if entry.ABFuelAirRatio > 0 {
			abFAR = entry.ABFuelAirRatio
		}
	}
	p.turbParams = hardware.TurbineCycleParams{
		DiameterM:      clampF64(diam, 0.25, 3.5),
		BPR:            clampF64(bpr, 0.0, 12.0),
		LPCStages:      lpc,
		HPCStages:      hpc,
		CombustorTempK: clampF64(t4, 1050.0, 2250.0),
		Afterburner:    ab,
		ABTempK:        clampF64(t7, 1550.0, 2400.0),
	}
	p.turbIdleThrottle = clampF64(idle, 0.10, 0.50)
	p.turbHPTPR = clampF64(hptPR, 0.15, 0.60)
	p.turbLPTPR = clampF64(lptPR, 0.15, 0.65)
	p.turbHydraulic = clampF64(hyd, 0.0, 1.0)
	p.turbAlternator = clampF64(alt, 0.0, 1.0)
	p.turbABFAR = clampF64(abFAR, 0.020, 0.120)
}

func (p *IDEPropertyGridPanel) applyTurbinePreset(itemID string, preset hardware.CatalogEntry) {
	p.ctrl.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) {
		h.CatalogID = preset.ID
		h.Name = preset.Name
		h.LengthM = preset.LengthM
		h.WidthM = preset.WidthM
		h.HeightM = preset.HeightM
		h.DryMassKg = preset.DryMassKg
		h.ThrustSLkN = preset.ThrustSLkN
		h.PowerGenKW = preset.PowerGenKW
		h.HeatRejectKW = preset.HeatRejectKW
	})
	p.turbSyncKey = ""
}

func (p *IDEPropertyGridPanel) turbineCustomizerRows(th *theme.Theme, it hardware.HardwareItem) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	itemID := it.ID
	oemEngines := hardware.ByCategory(hardware.CategoryEngine)
	p.seedTurbineFromItem(it, oemEngines)

	est := hardware.EstimateCycleFromTurbineParams(p.turbParams)
	presetLabel := shortComponentName(it.Name)
	if len(oemEngines) > 0 {
		p.turbPresetIdx = clampInt(p.turbPresetIdx, 0, len(oemEngines)-1)
		presetLabel = fmt.Sprintf("%s (%d/%d)", shortComponentName(oemEngines[p.turbPresetIdx].Name), p.turbPresetIdx+1, len(oemEngines))
	}

	commitCycle := func() {
		_, _ = ApplyTurbineCycleToHardware(c, itemID, p.turbParams)
	}

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Turbine Customizer", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "OEM Preset", presetLabel, false,
				p.click("turb_preset_prev_"+itemID), p.click("turb_preset_next_"+itemID),
				func() {
					if len(oemEngines) == 0 {
						return
					}
					p.turbPresetIdx = (p.turbPresetIdx - 1 + len(oemEngines)) % len(oemEngines)
					p.applyTurbinePreset(itemID, oemEngines[p.turbPresetIdx])
				},
				func() {
					if len(oemEngines) == 0 {
						return
					}
					p.turbPresetIdx = (p.turbPresetIdx + 1) % len(oemEngines)
					p.applyTurbinePreset(itemID, oemEngines[p.turbPresetIdx])
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "General & Compression", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_diam_" + itemID)
			components.SetSliderNorm(fl, p.turbParams.DiameterM, 0.25, 3.50)
			d, ch := components.FlyoutSliderRow(gtx, th, "Diameter (m)", fmt.Sprintf("%.2f m", p.turbParams.DiameterM), fl)
			if ch {
				p.turbParams.DiameterM = components.SliderValue(fl, 0.25, 3.50)
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_bpr_" + itemID)
			components.SetSliderNorm(fl, p.turbParams.BPR, 0.0, 12.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Bypass Ratio", fmt.Sprintf("%.2f", p.turbParams.BPR), fl)
			if ch {
				p.turbParams.BPR = components.SliderValue(fl, 0.0, 12.0)
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_lpc_" + itemID)
			components.SetSliderNorm(fl, float64(p.turbParams.LPCStages), 1.0, 6.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "LPC Stages", fmt.Sprintf("%d", p.turbParams.LPCStages), fl)
			if ch {
				p.turbParams.LPCStages = int(math.Round(components.SliderValue(fl, 1.0, 6.0)))
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_hpc_" + itemID)
			components.SetSliderNorm(fl, float64(p.turbParams.HPCStages), 1.0, 14.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "HPC Stages", fmt.Sprintf("%d", p.turbParams.HPCStages), fl)
			if ch {
				p.turbParams.HPCStages = int(math.Round(components.SliderValue(fl, 1.0, 14.0)))
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Combustor & Turbine", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_t4_" + itemID)
			components.SetSliderNorm(fl, p.turbParams.CombustorTempK, 1050.0, 2250.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Combustor Temp (K)", fmt.Sprintf("%.0f K", p.turbParams.CombustorTempK), fl)
			if ch {
				p.turbParams.CombustorTempK = components.SliderValue(fl, 1050.0, 2250.0)
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_idle_" + itemID)
			components.SetSliderNorm(fl, p.turbIdleThrottle, 0.10, 0.50)
			d, ch := components.FlyoutSliderRow(gtx, th, "Idle Throttle", fmt.Sprintf("%.2f", p.turbIdleThrottle), fl)
			if ch {
				p.turbIdleThrottle = components.SliderValue(fl, 0.10, 0.50)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_hpt_" + itemID)
			components.SetSliderNorm(fl, p.turbHPTPR, 0.15, 0.60)
			d, ch := components.FlyoutSliderRow(gtx, th, "HPT PR", fmt.Sprintf("%.2f", p.turbHPTPR), fl)
			if ch {
				p.turbHPTPR = components.SliderValue(fl, 0.15, 0.60)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_lpt_" + itemID)
			components.SetSliderNorm(fl, p.turbLPTPR, 0.15, 0.65)
			d, ch := components.FlyoutSliderRow(gtx, th, "LPT PR", fmt.Sprintf("%.2f", p.turbLPTPR), fl)
			if ch {
				p.turbLPTPR = components.SliderValue(fl, 0.15, 0.65)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Utility Drive & Afterburner", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_hyd_" + itemID)
			components.SetSliderNorm(fl, p.turbHydraulic, 0.0, 1.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Hydraulic", fmt.Sprintf("%.2f", p.turbHydraulic), fl)
			if ch {
				p.turbHydraulic = components.SliderValue(fl, 0.0, 1.0)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_alt_" + itemID)
			components.SetSliderNorm(fl, p.turbAlternator, 0.0, 1.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Alternator", fmt.Sprintf("%.2f", p.turbAlternator), fl)
			if ch {
				p.turbAlternator = components.SliderValue(fl, 0.0, 1.0)
				c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) {
					h.PowerGenKW = 20.0 + p.turbAlternator*120.0
				})
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Afterburner Enable", p.turbParams.Afterburner, false, p.click("turb_ab_en_"+itemID), func() {
				p.turbParams.Afterburner = !p.turbParams.Afterburner
				commitCycle()
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_ab_t7_" + itemID)
			components.SetSliderNorm(fl, p.turbParams.ABTempK, 1550.0, 2400.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "AB Temp (K)", fmt.Sprintf("%.0f K", p.turbParams.ABTempK), fl)
			if ch {
				p.turbParams.ABTempK = components.SliderValue(fl, 1550.0, 2400.0)
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_ab_far_" + itemID)
			components.SetSliderNorm(fl, p.turbABFAR, 0.020, 0.120)
			d, ch := components.FlyoutSliderRow(gtx, th, "AB FAR", fmt.Sprintf("%.3f", p.turbABFAR), fl)
			if ch {
				p.turbABFAR = components.SliderValue(fl, 0.020, 0.120)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Live Cycle Output", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Dry / AB Thrust", fmt.Sprintf("%.1f / %.1f kN", est.DryThrustKN, est.ABThrustKN), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			abTSFC := "—"
			if p.turbParams.Afterburner && est.TSFCAB > 0 {
				abTSFC = fmt.Sprintf("%.1f", est.TSFCAB)
			}
			return components.PropRowText(gtx, th, "TSFC (Dry / AB)", fmt.Sprintf("%.1f / %s g/kN·s", est.TSFCDry, abTSFC), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "OPR / Mass Flow", fmt.Sprintf("%.1f / %.1f kg/s", est.OPR, est.MassFlowKgS), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Est. Dry Mass", fmt.Sprintf("%.0f kg", est.DryMassKg), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Size (L × W × H)", fmt.Sprintf("%.2f × %.2f × %.2f m", est.LengthM, p.turbParams.DiameterM, p.turbParams.DiameterM), false)
		},
	}
	return rows
}

// EditWingStation mutates a single spanwise station of wing wIdx with single
// Undo support and recalculates aerodynamic reference geometry.
func EditWingStation(ctrl *app.Controller, wIdx, sIdx int, field string, mut func(*model.WingSection)) bool {
	if ctrl == nil || mut == nil {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if sIdx < 0 || sIdx >= len(orig.Sections) {
		return false
	}
	next := cloneWingSpec(orig)
	mut(&next.Sections[sIdx])
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-sta-%d-%d-%s", wIdx, sIdx, field),
		Desc:  fmt.Sprintf("Edit %s Station %d %s", orig.Name, sIdx+1, field),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(next)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(orig)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	ctrl.RebuildScene()
	return true
}

// RemoveWingStation deletes spanwise station sIdx from wing wIdx when more than
// 2 stations exist, preserving single Undo and recomputing reference geometry.
func RemoveWingStation(ctrl *app.Controller, wIdx, sIdx int) bool {
	if ctrl == nil {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if len(orig.Sections) <= 2 || sIdx < 0 || sIdx >= len(orig.Sections) {
		return false
	}
	next := cloneWingSpec(orig)
	next.Sections = append(next.Sections[:sIdx], next.Sections[sIdx+1:]...)
	if len(next.Sections) > 0 && sIdx == 0 {
		next.Sections[0].SpanY = 0
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-sta-rm-%d-%d", wIdx, sIdx),
		Desc:  fmt.Sprintf("Remove %s Station %d", orig.Name, sIdx+1),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(next)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(orig)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	ctrl.ActiveWingStation = clampInt(sIdx, 0, len(next.Sections)-1)
	ctrl.RebuildScene()
	return true
}

func (p *IDEPropertyGridPanel) wingStationsRows(th *theme.Theme, m *model.AircraftModel, wIdx int) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	w := m.Geometry.Wings[wIdx]
	nSta := len(w.Sections)
	sIdx := clampInt(c.ActiveWingStation, 0, nSta-1)
	c.ActiveWingStation = sIdx
	sec := w.Sections[sIdx]
	nFus := len(m.Geometry.Fuselages)
	wingCompID := uint32(nFus + wIdx + 1)

	spanLo, spanHi := 0.0, 25.0
	if sIdx == 0 {
		spanLo, spanHi = 0.0, 0.0
	} else {
		spanLo = w.Sections[sIdx-1].SpanY + 0.05
		if sIdx < nSta-1 {
			spanHi = math.Max(spanLo+0.05, w.Sections[sIdx+1].SpanY-0.05)
		} else {
			spanHi = math.Max(spanLo+1.0, sec.SpanY*2.0+5.0)
		}
	}

	sweepDeg := sec.SweepRad * 180.0 / math.Pi
	dihDeg := sec.Dihedral * 180.0 / math.Pi
	twistDeg := sec.TwistRad * 180.0 / math.Pi
	afCode := sec.Airfoil.Code
	if afCode == "" {
		afCode = "0012"
	}

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Active Station", fmt.Sprintf("Station %d / %d", sIdx+1, nSta), false,
				p.click("ws_prev"), p.click("ws_next"),
				func() {
					if c.ActiveWingStation > 0 {
						c.ActiveWingStation--
						c.MarkDirty(app.DirtyLayout)
					}
				},
				func() {
					if c.ActiveWingStation < nSta-1 {
						c.ActiveWingStation++
						c.MarkDirty(app.DirtyLayout)
					}
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, p.click("ws_split"), "+ Split Station", false, th.Pal.AccentPrimary, func() {
							c.SelectedComp = wingCompID
							c.SelectedHardwareID = ""
							c.ExtrudeSelected()
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if nSta <= 2 {
							return layout.Dimensions{}
						}
						return components.CompactActionButton(gtx, th, p.click("ws_remove"), "- Remove", false, th.Pal.StatusCritical, func() {
							RemoveWingStation(c, wIdx, sIdx)
						})
					}),
				)
			})
		},
	}

	if sIdx > 0 {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_span_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.SpanY, spanLo, spanHi)
			d, ch := components.FlyoutSliderRow(gtx, th, "Span (m)", th.FormatLength(sec.SpanY), fl)
			if ch {
				v := components.SliderValue(fl, spanLo, spanHi)
				EditWingStation(c, wIdx, sIdx, "Span", func(s *model.WingSection) { s.SpanY = v })
			}
			return d
		})
	} else {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Span (m)", th.FormatLength(sec.SpanY)+" (Root)", true)
		})
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_chord_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.Chord, 0.10, 15.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Chord (m)", th.FormatLength(sec.Chord), fl)
			if ch {
				v := components.SliderValue(fl, 0.10, 15.0)
				EditWingStation(c, wIdx, sIdx, "Chord", func(s *model.WingSection) { s.Chord = v })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_sweep_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sweepDeg, -75.0, 75.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Sweep (°)", fmt.Sprintf("%.1f°", sweepDeg), fl)
			if ch {
				rad := components.SliderValue(fl, -75.0, 75.0) * math.Pi / 180.0
				EditWingStation(c, wIdx, sIdx, "Sweep", func(s *model.WingSection) { s.SweepRad = rad })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_dih_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, dihDeg, -90.0, 90.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Dihedral (°)", fmt.Sprintf("%.1f°", dihDeg), fl)
			if ch {
				rad := components.SliderValue(fl, -90.0, 90.0) * math.Pi / 180.0
				EditWingStation(c, wIdx, sIdx, "Dihedral", func(s *model.WingSection) { s.Dihedral = rad })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_twist_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, twistDeg, -20.0, 20.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Twist (°)", fmt.Sprintf("%+.1f°", twistDeg), fl)
			if ch {
				rad := components.SliderValue(fl, -20.0, 20.0) * math.Pi / 180.0
				EditWingStation(c, wIdx, sIdx, "Twist", func(s *model.WingSection) { s.TwistRad = rad })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Airfoil", afCode, false,
				p.click(fmt.Sprintf("ws_af_prev_%d_%d", wIdx, sIdx)),
				p.click(fmt.Sprintf("ws_af_next_%d_%d", wIdx, sIdx)),
				func() {
					curIdx := 0
					for i, pr := range airfoilPresets {
						if pr.spec.Code == afCode {
							curIdx = i
							break
						}
					}
					nextIdx := (curIdx - 1 + len(airfoilPresets)) % len(airfoilPresets)
					EditWingStation(c, wIdx, sIdx, "Airfoil", func(s *model.WingSection) { s.Airfoil = airfoilPresets[nextIdx].spec })
				},
				func() {
					curIdx := 0
					for i, pr := range airfoilPresets {
						if pr.spec.Code == afCode {
							curIdx = i
							break
						}
					}
					nextIdx := (curIdx + 1) % len(airfoilPresets)
					EditWingStation(c, wIdx, sIdx, "Airfoil", func(s *model.WingSection) { s.Airfoil = airfoilPresets[nextIdx].spec })
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_offx_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.OffsetCAD.X, -5.0, 5.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset X (m)", fmt.Sprintf("%+.2f m", sec.OffsetCAD.X), fl)
			if ch {
				v := components.SliderValue(fl, -5.0, 5.0)
				EditWingStation(c, wIdx, sIdx, "OffsetX", func(s *model.WingSection) { s.OffsetCAD.X = v })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_offy_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.OffsetCAD.Y, -5.0, 5.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset Y (m)", fmt.Sprintf("%+.2f m", sec.OffsetCAD.Y), fl)
			if ch {
				v := components.SliderValue(fl, -5.0, 5.0)
				EditWingStation(c, wIdx, sIdx, "OffsetY", func(s *model.WingSection) { s.OffsetCAD.Y = v })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_offz_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.OffsetCAD.Z, -5.0, 5.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset Z (m)", fmt.Sprintf("%+.2f m", sec.OffsetCAD.Z), fl)
			if ch {
				v := components.SliderValue(fl, -5.0, 5.0)
				EditWingStation(c, wIdx, sIdx, "OffsetZ", func(s *model.WingSection) { s.OffsetCAD.Z = v })
			}
			return d
		},
	)
	return rows
}

func (p *IDEPropertyGridPanel) fuselageScaleRows(th *theme.Theme, m *model.AircraftModel, fIdx int) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	f := m.Geometry.Fuselages[fIdx]
	fLen := 0.20
	if len(f.Sections) >= 2 {
		fLen = math.Max(0.15, f.Sections[len(f.Sections)-1].StationX-f.Sections[0].StationX)
	}
	maxW, maxH := 0.10, 0.10
	for _, s := range f.Sections {
		if s.Width > maxW {
			maxW = s.Width
		}
		if s.Height > maxH {
			maxH = s.Height
		}
	}
	orig := f.OriginCAD
	idTag := fmt.Sprintf("%d_%s", fIdx, f.ID)

	lenMax := 30.0
	if fLen > 30.0 {
		lenMax = 60.0
	}
	widMax := 8.0
	if maxW > 8.0 {
		widMax = 16.0
	}
	hgtMax := 8.0
	if maxH > 8.0 {
		hgtMax = 16.0
	}
	origXLo, origXHi := -15.0, 25.0
	if orig.X < origXLo {
		origXLo = math.Floor(orig.X - 5.0)
	}
	if orig.X > origXHi {
		origXHi = math.Ceil(orig.X + 5.0)
	}
	origYLo, origYHi := -10.0, 10.0
	if orig.Y < origYLo {
		origYLo = math.Floor(orig.Y - 2.0)
	}
	if orig.Y > origYHi {
		origYHi = math.Ceil(orig.Y + 2.0)
	}
	origZLo, origZHi := -5.0, 5.0
	if orig.Z < origZLo {
		origZLo = math.Floor(orig.Z - 2.0)
	}
	if orig.Z > origZHi {
		origZHi = math.Ceil(orig.Z + 2.0)
	}

	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_len_" + idTag)
			components.SetSliderNorm(fl, fLen, 0.20, lenMax)
			d, ch := components.FlyoutSliderRow(gtx, th, "Length (X)", th.FormatLength(fLen), fl)
			if ch {
				c.SetFuselageAxisDimension(fIdx, 0, components.SliderValue(fl, 0.20, lenMax))
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_wid_" + idTag)
			components.SetSliderNorm(fl, maxW, 0.10, widMax)
			d, ch := components.FlyoutSliderRow(gtx, th, "Width (Y)", th.FormatLength(maxW), fl)
			if ch {
				c.SetFuselageAxisDimension(fIdx, 1, components.SliderValue(fl, 0.10, widMax))
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_hgt_" + idTag)
			components.SetSliderNorm(fl, maxH, 0.10, hgtMax)
			d, ch := components.FlyoutSliderRow(gtx, th, "Height (Z)", th.FormatLength(maxH), fl)
			if ch {
				c.SetFuselageAxisDimension(fIdx, 2, components.SliderValue(fl, 0.10, hgtMax))
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Uniform Scale", "−10% / +10%", false,
				p.click("fus_usc_dec_"+idTag), p.click("fus_usc_inc_"+idTag),
				func() { c.ScaleFuselageUniform(fIdx, 0.90) },
				func() { c.ScaleFuselageUniform(fIdx, 1.10) },
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_ox_" + idTag)
			components.SetSliderNorm(fl, orig.X, origXLo, origXHi)
			d, ch := components.FlyoutSliderRow(gtx, th, "Origin X", fmt.Sprintf("%+.2f m", orig.X), fl)
			if ch {
				next := orig
				next.X = components.SliderValue(fl, origXLo, origXHi)
				c.SetFuselageOrigin(fIdx, next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_oy_" + idTag)
			components.SetSliderNorm(fl, orig.Y, origYLo, origYHi)
			d, ch := components.FlyoutSliderRow(gtx, th, "Origin Y", fmt.Sprintf("%+.2f m", orig.Y), fl)
			if ch {
				next := orig
				next.Y = components.SliderValue(fl, origYLo, origYHi)
				c.SetFuselageOrigin(fIdx, next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_oz_" + idTag)
			components.SetSliderNorm(fl, orig.Z, origZLo, origZHi)
			d, ch := components.FlyoutSliderRow(gtx, th, "Origin Z", fmt.Sprintf("%+.2f m", orig.Z), fl)
			if ch {
				next := orig
				next.Z = components.SliderValue(fl, origZLo, origZHi)
				c.SetFuselageOrigin(fIdx, next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			curMM := f.EffectiveWallThicknessMM()
			dispMM := curMM
			valText := fmt.Sprintf("%.1f mm", curMM)
			if curMM <= 0 {
				dispMM = 8.0
				valText = "Auto (8.0 mm)"
			}
			fl := p.slider("fus_wall_mm_" + idTag)
			components.SetSliderNorm(fl, dispMM, 1.5, 80.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Wall / Skin (mm)", valText, fl)
			if ch {
				c.SetFuselageWallThicknessMM(fIdx, components.SliderValue(fl, 1.5, 80.0))
			}
			return d
		},
	}
}

func (p *IDEPropertyGridPanel) wingThicknessRow(th *theme.Theme, w model.WingSpec, wIdx int) func(gtx layout.Context) layout.Dimensions {
	idTag := fmt.Sprintf("%d_%s", wIdx, w.ID)
	curMM := w.EffectiveSkinThicknessMM()
	dispMM := curMM
	valText := fmt.Sprintf("%.1f mm", curMM)
	if curMM <= 0 {
		dispMM = 8.0
		valText = "Auto (8.0 mm)"
	}
	return func(gtx layout.Context) layout.Dimensions {
		fl := p.slider("wing_skin_mm_" + idTag)
		components.SetSliderNorm(fl, dispMM, 1.5, 80.0)
		d, ch := components.FlyoutSliderRow(gtx, th, "Skin Gauge (mm)", valText, fl)
		if ch {
			p.ctrl.SetWingSkinThicknessMM(wIdx, components.SliderValue(fl, 1.5, 80.0))
		}
		return d
	}
}

func (p *IDEPropertyGridPanel) rotationRows(
	th *theme.Theme,
	keyPrefix string,
	rot math3d.Vec3,
	onSet func(math3d.Vec3),
) []func(gtx layout.Context) layout.Dimensions {
	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("rot_x_" + keyPrefix)
			components.SetSliderNorm(fl, rot.X, -180.0, 180.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Roll X (°)", fmt.Sprintf("%+.1f°", rot.X), fl)
			if ch {
				next := rot
				next.X = components.SliderValue(fl, -180.0, 180.0)
				onSet(next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("rot_y_" + keyPrefix)
			components.SetSliderNorm(fl, rot.Y, -180.0, 180.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Pitch Y (°)", fmt.Sprintf("%+.1f°", rot.Y), fl)
			if ch {
				next := rot
				next.Y = components.SliderValue(fl, -180.0, 180.0)
				onSet(next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("rot_z_" + keyPrefix)
			components.SetSliderNorm(fl, rot.Z, -180.0, 180.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Yaw Z (°)", fmt.Sprintf("%+.1f°", rot.Z), fl)
			if ch {
				next := rot
				next.Z = components.SliderValue(fl, -180.0, 180.0)
				onSet(next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CompactActionButton(gtx, th, p.click("rot_reset_"+keyPrefix), "Reset Rot", false, color.NRGBA{}, func() {
					onSet(math3d.Vec3{})
				})
			})
		},
	}
}

func (p *IDEPropertyGridPanel) layoutPropRow(gtx layout.Context, th *theme.Theme, m *model.AircraftModel, fIdx, wIdx int, def schema.PropRowDef, even bool) layout.Dimensions {
	textVal, numVal, boolVal, applyNum, applyToggle := p.bindProperty(th, m, fIdx, wIdx, def.Key)

	switch def.Editor {
	case "toggle":
		return components.PropRowToggle(gtx, th, def.Label, boolVal, even, p.click("tog_"+def.Key), func() {
			if applyToggle != nil {
				applyToggle()
			}
		})
	case "stepper":
		if def.Max > def.Min && applyNum != nil {
			fl := p.slider("sl_" + def.Key)
			components.SetSliderNorm(fl, numVal, def.Min, def.Max)
			dims, ch := components.FlyoutSliderRow(gtx, th, def.Label, textVal, fl)
			if ch {
				applyNum(components.SliderValue(fl, def.Min, def.Max))
			}
			return dims
		}
		step := def.Step
		if step <= 0 {
			step = 0.1
		}
		return components.PropRowStepper(gtx, th, def.Label, textVal, even,
			p.click("dec_"+def.Key), p.click("inc_"+def.Key),
			func() {
				if applyNum != nil {
					applyNum(clampF64(numVal-step, def.Min, def.Max))
				}
			},
			func() {
				if applyNum != nil {
					applyNum(clampF64(numVal+step, def.Min, def.Max))
				}
			},
		)
	case "slider":
		fl := p.slider("sl_" + def.Key)
		components.SetSliderNorm(fl, numVal, def.Min, def.Max)
		dims, ch := components.FlyoutSliderRow(gtx, th, def.Label, textVal, fl)
		if ch && applyNum != nil {
			applyNum(components.SliderValue(fl, def.Min, def.Max))
		}
		return dims
	default:
		return components.PropRowText(gtx, th, def.Label, textVal, even)
	}
}

func (p *IDEPropertyGridPanel) bindProperty(th *theme.Theme, m *model.AircraftModel, fIdx, wIdx int, key string) (textVal string, numVal float64, boolVal bool, applyNum func(float64), applyToggle func()) {
	c := p.ctrl
	aero := c.LiveAero
	massSt := c.LiveMass
	sm := 8.0
	if aero.CLAlpha > 0.2 {
		sm = -aero.CmAlpha / aero.CLAlpha * 100.0
	}

	// Common live aircraft / physics keys
	switch key {
	case "ac.name":
		return c.ActiveAircraftShortName(), 0, false, nil, nil
	case "ac.class":
		return m.Meta.Classification, 0, false, nil, nil
	case "ac.fcs":
		return m.FCS.Architecture, 0, false, nil, nil
	case "ac.sref":
		return fmt.Sprintf("%.2f m²", m.Ref.SRef), m.Ref.SRef, false, nil, nil
	case "ac.cref":
		return th.FormatLength(m.Ref.CRef), m.Ref.CRef, false, nil, nil
	case "aero.mach":
		return fmt.Sprintf("M %.2f", aero.Mach), aero.Mach, false, nil, nil
	case "aero.ld_max":
		return fmt.Sprintf("%.2f", aero.LDMax), aero.LDMax, false, nil, nil
	case "aero.cd0":
		return fmt.Sprintf("%.4f", aero.CD0Total), aero.CD0Total, false, nil, nil
	case "aero.static_margin":
		return fmt.Sprintf("%.1f%%", sm), sm, false, nil, nil
	case "mass.total":
		return th.FormatMass(massSt.MassKg), massSt.MassKg, false, nil, nil
	case "mass.wingspan":
		return th.FormatLength(m.Ref.BRef), m.Ref.BRef, false, nil, nil
	case "mass.cg_x":
		return th.FormatLength(massSt.CGCAD.X), massSt.CGCAD.X, false, nil, nil
	case "rcs.frontal":
		if c.LiveRadar != nil && c.LiveRadar.RCS != nil {
			v := c.LiveRadar.RCS.Frontal.MedianDBSM
			return fmt.Sprintf("%.1f dBsm", v), v, false, nil, nil
		}
		return "N/A", 0, false, nil, nil
	case "rcs.ram":
		return c.RadarRAMName, 0, false, nil, nil
	case "mat.structure":
		return shortComponentName(m.Structure.MaterialSpec), 0, false, nil, nil
	case "mat.livery":
		if c.ActiveLivery != nil {
			return shortComponentName(c.ActiveLivery.Name), 0, false, nil, nil
		}
		return "Default", 0, false, nil, nil
	}

	// Fuselage keys
	if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
		f := m.Geometry.Fuselages[fIdx]
		fLen := 12.0
		maxRad := 0.8
		noseX, tailX := 0.0, 12.0
		if len(f.Sections) >= 2 {
			noseX = f.Sections[0].StationX
			tailX = f.Sections[len(f.Sections)-1].StationX
			fLen = tailX - noseX
		}
		for _, s := range f.Sections {
			if s.Width*0.5 > maxRad {
				maxRad = s.Width * 0.5
			}
		}
		switch key {
		case "fus.name":
			return shortComponentName(f.Name), 0, false, nil, nil
		case "fus.id":
			return f.ID, 0, false, nil, nil
		case "fus.stations":
			return fmt.Sprintf("%d loops", len(f.Sections)), float64(len(f.Sections)), false, nil, nil
		case "fus.length":
			return th.FormatLength(fLen), fLen, false, func(v float64) { p.editHelper.setFuselageLength(fIdx, v) }, nil
		case "fus.max_radius":
			return th.FormatLength(maxRad), maxRad, false, func(v float64) { p.editHelper.setFuselageRadius(fIdx, v) }, nil
		case "fus.fineness":
			fin := fLen / math.Max(2*maxRad, 0.1)
			return fmt.Sprintf("%.2f", fin), fin, false, nil, nil
		case "fus.nose_x":
			return th.FormatLength(noseX), noseX, false, nil, nil
		case "fus.tail_x":
			return th.FormatLength(tailX), tailX, false, nil, nil
		}
	}

	// Wing keys
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) >= 2 {
		w := m.Geometry.Wings[wIdx]
		s0 := w.Sections[0]
		sLast := w.Sections[len(w.Sections)-1]
		sweepDeg := s0.SweepRad * 180 / math.Pi
		dihDeg := sLast.Dihedral * 180 / math.Pi
		twistDeg := sLast.TwistRad * 180 / math.Pi

		switch key {
		case "wing.name":
			return shortComponentName(w.Name), 0, false, nil, nil
		case "wing.role":
			return w.Role, 0, false, nil, nil
		case "wing.symmetric":
			return fmt.Sprintf("%v", w.Symmetric), 0, w.Symmetric, nil, func() {
				p.editHelper.editWing(wIdx, "Symmetric", func(ws *model.WingSpec) { ws.Symmetric = !ws.Symmetric })
			}
		case "wing.sections":
			return fmt.Sprintf("%d stations", len(w.Sections)), float64(len(w.Sections)), false, nil, nil
		case "wing.span":
			return th.FormatLength(sLast.SpanY), sLast.SpanY, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Semi-Span", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].SpanY = v })
			}, nil
		case "wing.root_chord":
			return th.FormatLength(s0.Chord), s0.Chord, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Root Chord", func(ws *model.WingSpec) { ws.Sections[0].Chord = v })
			}, nil
		case "wing.tip_chord":
			return th.FormatLength(sLast.Chord), sLast.Chord, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Tip Chord", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].Chord = v })
			}, nil
		case "wing.sweep_deg":
			return fmt.Sprintf("%.1f°", sweepDeg), sweepDeg, false, func(v float64) {
				rad := v * math.Pi / 180.0
				p.editHelper.editWing(wIdx, "Sweep", func(ws *model.WingSpec) {
					for i := range ws.Sections {
						ws.Sections[i].SweepRad = rad
					}
				})
			}, nil
		case "wing.dihedral_deg":
			return fmt.Sprintf("%.1f°", dihDeg), dihDeg, false, func(v float64) {
				rad := v * math.Pi / 180.0
				p.editHelper.editWing(wIdx, "Dihedral", func(ws *model.WingSpec) {
					for i := range ws.Sections {
						ws.Sections[i].Dihedral = rad
					}
				})
			}, nil
		case "wing.twist_deg":
			return fmt.Sprintf("%+.1f°", twistDeg), twistDeg, false, func(v float64) {
				rad := v * math.Pi / 180.0
				p.editHelper.editWing(wIdx, "Tip Twist", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].TwistRad = rad })
			}, nil
		case "wing.taper":
			taper := sLast.Chord / math.Max(s0.Chord, 0.05)
			return fmt.Sprintf("%.3f", taper), taper, false, nil, nil
		case "wing.airfoil":
			code := s0.Airfoil.Code
			if code == "" {
				code = "NACA 0012"
			}
			return code, 0, false, nil, nil
		case "wing.origin_x":
			return th.FormatLength(w.OriginCAD.X), w.OriginCAD.X, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Origin X", func(ws *model.WingSpec) { ws.OriginCAD.X = v })
			}, nil
		case "wing.origin_y":
			return th.FormatLength(w.OriginCAD.Y), w.OriginCAD.Y, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Origin Y", func(ws *model.WingSpec) { ws.OriginCAD.Y = v })
			}, nil
		case "wing.origin_z":
			return th.FormatLength(w.OriginCAD.Z), w.OriginCAD.Z, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Origin Z", func(ws *model.WingSpec) { ws.OriginCAD.Z = v })
			}, nil
		}
	}

	return "—", 0, false, nil, nil
}

func formatNACA4Code(camberPct, thickPct float64) string {
	camber := int(math.Round(camberPct))
	thick := int(math.Round(thickPct))
	if thick < 3 {
		thick = 3
	}
	if thick > 30 {
		thick = 30
	}
	if camber <= 0 {
		return fmt.Sprintf("00%02d", thick)
	}
	if camber > 9 {
		camber = 9
	}
	return fmt.Sprintf("%d4%02d", camber, thick)
}

func parseNACA4Params(af model.AirfoilSpec) (thickPct, camberPct float64) {
	thickPct = 12.0
	camberPct = 0.0
	if af.ThickMax > 0 {
		thickPct = clampF64(af.ThickMax*100.0, 3.0, 20.0)
	}
	code := strings.TrimSpace(af.Code)
	if len(code) == 4 && code[0] >= '0' && code[0] <= '9' && code[2] >= '0' && code[2] <= '9' && code[3] >= '0' && code[3] <= '9' {
		camberPct = clampF64(float64(code[0]-'0'), 0.0, 6.0)
		thickPct = clampF64(float64((code[2]-'0')*10+(code[3]-'0')), 3.0, 20.0)
	} else if len(code) >= 2 {
		d1, d2 := code[len(code)-2], code[len(code)-1]
		if d1 >= '0' && d1 <= '9' && d2 >= '0' && d2 <= '9' {
			thickPct = clampF64(float64((d1-'0')*10+(d2-'0')), 3.0, 20.0)
		}
	}
	return thickPct, camberPct
}

func (p *IDEPropertyGridPanel) layoutAirfoil(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	wIdx := 0
	nFus := len(m.Geometry.Fuselages)
	if sel := int(p.ctrl.SelectedComp); sel > nFus && sel-nFus-1 < len(m.Geometry.Wings) {
		wIdx = sel - nFus - 1
	}
	activeCode := "0012"
	if wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) > 0 {
		af := m.Geometry.Wings[wIdx].Sections[0].Airfoil
		if af.Code != "" {
			activeCode = af.Code
		}
		syncKey := fmt.Sprintf("%d|%s|%s", wIdx, af.Type, af.Code)
		if p.afSyncKey != syncKey {
			p.afSyncKey = syncKey
			p.afThickPct, p.afCamberPct = parseNACA4Params(af)
		}
	}
	components.SetSliderNorm(&p.slAfThick, p.afThickPct, 3.0, 20.0)
	components.SetSliderNorm(&p.slAfCamber, p.afCamberPct, 0.0, 6.0)

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				h := gtx.Dp(unit.Dp(108))
				gtx.Constraints.Min.Y = h
				gtx.Constraints.Max.Y = h
				return drawAirfoilCanvas(gtx, th, p.afThickPct/100.0, p.afCamberPct/100.0)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Active Profile", activeCode, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Thickness (t/c)", fmt.Sprintf("%.1f%%", p.afThickPct), true, &p.slAfThick)
			if ch {
				p.afThickPct = components.SliderValue(&p.slAfThick, 3.0, 20.0)
				code := formatNACA4Code(p.afCamberPct, p.afThickPct)
				p.editHelper.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
					for i := range ws.Sections {
						ws.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
					}
				})
				p.afSyncKey = fmt.Sprintf("%d|naca4|%s", wIdx, code)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Max Camber", fmt.Sprintf("%.1f%%", p.afCamberPct), false, &p.slAfCamber)
			if ch {
				p.afCamberPct = components.SliderValue(&p.slAfCamber, 0.0, 6.0)
				code := formatNACA4Code(p.afCamberPct, p.afThickPct)
				p.editHelper.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
					for i := range ws.Sections {
						ws.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
					}
				})
				p.afSyncKey = fmt.Sprintf("%d|naca4|%s", wIdx, code)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Airfoil Presets", true, nil)
		},
	}

	for i, pr := range airfoilPresets {
		preset := pr
		idx := i
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click(fmt.Sprintf("af_%d", idx)), 0, false, false, activeCode == preset.spec.Code, "AF", preset.label, fmt.Sprintf("%.0f%%", preset.thick), func() {
				p.afThickPct = preset.thick
				p.afCamberPct = preset.camber
				p.editHelper.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
					for k := range ws.Sections {
						ws.Sections[k].Airfoil = preset.spec
					}
				})
			})
		})
	}

	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *IDEPropertyGridPanel) layoutMaterial(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	liv := p.ctrl.ActiveLivery
	activeID := ""
	decalCount := 0
	fusMat, wingMat, tailMat := "Default", "Default", "Default"
	if liv != nil {
		activeID = liv.ID
		decalCount = len(liv.Decals)
		if id := liv.ComponentMaterials["fuselage"]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				fusMat = mat.Name
			} else {
				fusMat = id
			}
		}
		if id := liv.ComponentMaterials["main_wing"]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				wingMat = mat.Name
			} else {
				wingMat = id
			}
		}
		if id := liv.ComponentMaterials["vstab"]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				tailMat = mat.Name
			} else {
				tailMat = id
			}
		}
	}

	presets := []struct{ id, lbl string }{
		{"have_glass_v", "Have Glass V (RAM)"},
		{"compass_ghost", "Compass Ghost Gray"},
		{"raptor_metallic", "Raptor LO Metallic"},
		{"nasa_flight_test", "NASA Flight-Test"},
		{"factory_primer", "Factory Primer"},
		{"commercial_airline", "Commercial Airline"},
	}

	var rows []func(gtx layout.Context) layout.Dimensions
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, nil, "Livery Schemes", true, nil)
	})
	for _, pr := range presets {
		preset := pr
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("liv_"+preset.id), 0, false, false, activeID == preset.id, "LIV", preset.lbl, "", func() {
				p.ctrl.ApplyLiveryPreset(preset.id)
			})
		})
	}
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Component Materials (Click to Cycle)", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("mat_fus"), 0, false, false, false, "FUS", "Fuselage", shortComponentName(fusMat), func() {
				p.ctrl.CycleComponentMaterial("fuselage")
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("mat_wng"), 0, false, false, false, "WNG", "Main Wing", shortComponentName(wingMat), func() {
				p.ctrl.CycleComponentMaterial("main_wing")
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("mat_tail"), 0, false, false, false, "EMP", "Vertical Tail", shortComponentName(tailMat), func() {
				p.ctrl.CycleComponentMaterial("vstab")
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Markings (%d)", decalCount), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("dec_star"), "+Star", false, func() { p.ctrl.AddLiveryDecal(livery.DecalStarAndBarsLowVis) })
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("dec_rnd"), "+Roundel", false, func() { p.ctrl.AddLiveryDecal(livery.DecalRoundelTactical) })
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("dec_chv"), "+Chevron", false, func() { p.ctrl.AddLiveryDecal(livery.DecalTailChevron) })
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("dec_clr"), "Clear", false, func() { p.ctrl.ClearLiveryDecals() })
					}),
				)
			})
		},
	)

	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *IDEPropertyGridPanel) layoutPhysics(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	c := p.ctrl
	a := c.LiveAero
	pr := c.LiveProp
	sm := 8.0
	if a.CLAlpha > 0.2 {
		sm = -a.CmAlpha / a.CLAlpha * 100.0
	}
	flutter := "N/A"
	minMoS := "N/A"
	if c.LiveStruct != nil {
		flutter = th.FormatSpeed(c.LiveStruct.Flutter.FlutterSpeedMS)
		minMoS = fmt.Sprintf("%.2f", c.LiveStruct.Sizing.MinOverallMoS)
	}
	rcsFront := "N/A"
	bvrDelta := "N/A"
	if c.LiveRadar != nil && c.LiveRadar.RCS != nil {
		rcsFront = fmt.Sprintf("%.1f dBsm", c.LiveRadar.RCS.Frontal.MedianDBSM)
		if len(c.LiveRadar.Engagements) > 0 {
			bvrDelta = fmt.Sprintf("%+.1f km", c.LiveRadar.Engagements[0].FirstLookDeltaKm)
		}
	}

	type kv struct {
		cat   bool
		label string
		val   string
	}
	items := []kv{
		{cat: true, label: "Aerodynamics (L0 / L2 VLM)"},
		{label: "Design Mach", val: fmt.Sprintf("M %.2f", a.Mach)},
		{label: "L/D Max", val: fmt.Sprintf("%.2f", a.LDMax)},
		{label: "CD0 Total", val: fmt.Sprintf("%.4f", a.CD0Total)},
		{label: "CD Wave", val: fmt.Sprintf("%.4f", a.CDWave)},
		{label: "CL_alpha", val: fmt.Sprintf("%.2f /rad", a.CLAlpha)},
		{label: "Static Margin", val: fmt.Sprintf("%.1f%% MAC", sm)},
		{cat: true, label: "Propulsion (Brayton)"},
		{label: "Net Thrust", val: fmt.Sprintf("%.1f kN", pr.NetThrustKN)},
		{label: "TSFC", val: fmt.Sprintf("%.1f g/kN·s", pr.TSFCgPerKNs)},
		{label: "Afterburner", val: fmt.Sprintf("%v", pr.ABActive)},
		{cat: true, label: "Structures & FSI"},
		{label: "Wingbox Min MoS", val: minMoS},
		{label: "Flutter Speed", val: flutter},
		{label: "Load Factor", val: fmt.Sprintf("+%.1f / %.1f g", m.Structure.NLimitPos, m.Structure.NLimitNeg)},
		{cat: true, label: "Stealth & RCS"},
		{label: "Frontal Median RCS", val: rcsFront},
		{label: "BVR First-Look", val: bvrDelta},
		{label: "RAM Treatment", val: c.RadarRAMName},
		{cat: true, label: "6-DOF Flight & FBW"},
		{label: "Phase Margin", val: fmt.Sprintf("%.1f°", c.LiveFlight.Margins.PhaseMarginDeg)},
		{label: "Gain Margin", val: fmt.Sprintf("%.1f dB", c.LiveFlight.Margins.GainMarginDB)},
		{cat: true, label: "Built-Up Mass, CG & Packaging"},
		{label: "Airframe Struct", val: fmt.Sprintf("%.0f kg", c.LiveHWMass.AirframeStructKg)},
		{label: "Hardware Dry", val: fmt.Sprintf("%.0f kg", c.LiveHWMass.HardwareDryKg)},
		{label: "Fuel Mass", val: fmt.Sprintf("%.0f kg (%.0f%%)", c.LiveHWMass.FuelMassKg, c.FuelFraction*100.0)},
		{label: "Total MTOW", val: fmt.Sprintf("%.0f kg", c.LiveHWMass.TotalMassKg)},
		{label: "CG X / Travel", val: fmt.Sprintf("%.2fm (Δ%.2fm)", c.LiveHWMass.CG.X, c.LiveHWMass.CGShiftM)},
		{label: "Installed T/W", val: fmt.Sprintf("%.2f", c.LiveHWDeltas.InstalledTWR)},
		{label: "Power Gen/Draw", val: fmt.Sprintf("%.0f / %.0f kW", c.LiveHWPack.PowerGenKW, c.LiveHWPack.PowerDrawKW)},
		{label: "Thermal Cool/Heat", val: fmt.Sprintf("%.0f / %.0f kW", c.LiveHWPack.CoolingCapKW, c.LiveHWPack.HeatRejectKW)},
		{label: "Packaging Clashes", val: fmt.Sprintf("%d issues", len(c.LiveHWPack.Issues))},
	}

	evenIdx := 0
	return p.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		it := items[i]
		if it.cat {
			evenIdx = 0
			return components.PropCategoryHeader(gtx, th, nil, it.label, true, nil)
		}
		ev := evenIdx%2 == 1
		evenIdx++
		return components.PropRowText(gtx, th, it.label, it.val, ev)
	})
}

// ============================================================================
// 4. IDEUtilityPanel (Bottom Dock: Problems/DFM | Console | Requirements | Telemetry | MCP)
// ============================================================================

// IDEUtilityPanel implements the Bottom Dock utility console with Problems/DFM,
// Console log, Requirements verification, Telemetry, MCP status, and AI Copilot & Bugs.
type IDEUtilityPanel struct {
	ctrl              *app.Controller
	activeTab         int // 0=Problems/DFM, 1=Console, 2=Requirements, 3=Telemetry, 4=MCP, 5=AI Copilot & Bugs
	tabClicks         [6]widget.Clickable
	btnRepair         widget.Clickable
	btnTDP            widget.Clickable
	btnClear          widget.Clickable
	chkBuildHighlight widget.Clickable
	copilotCard       *CopilotBugsCard
	list              widget.List
}

// NewIDEUtilityPanel creates the Bottom Dock utility panel.
func NewIDEUtilityPanel(ctrl *app.Controller) *IDEUtilityPanel {
	return &IDEUtilityPanel{
		ctrl:        ctrl,
		copilotCard: NewCopilotBugsCard(ctrl),
	}
}

func (p *IDEUtilityPanel) ID() dock.PanelID { return "ide_utility" }
func (p *IDEUtilityPanel) Title() string    { return "Utility Console" }

func (p *IDEUtilityPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.list.Axis = layout.Vertical
	totalDFM := len(p.ctrl.DFMFindings) + len(p.ctrl.LiveHWPack.Issues)
	bugCnt := 0
	if p.copilotCard != nil {
		bugCnt = p.copilotCard.BugCount()
	}
	tabs := []string{fmt.Sprintf("DFM (%d)", totalDFM), "Console", "Req", "Telemetry", "MCP", fmt.Sprintf("AI Copilot (%d)", bugCnt)}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// Unified 24dp flat IDE tab strip on the left + contextual actions on the right (never clips!)
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(24))
			w := gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

			bgtx := gtx
			bgtx.Constraints.Min = image.Pt(w, 0)
			bgtx.Constraints.Max = image.Pt(w, h)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(bgtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(0, h)}
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return components.DocTabBar(gtx, th, tabs, p.activeTab, p.tabClicks[:], func(idx int) {
						p.activeTab = idx
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						switch p.activeTab {
						case 1:
							return components.ToolButton(gtx, th, &p.btnClear, "Clear", false, func() {
								p.ctrl.ClearConsole()
							})
						case 0:
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, &p.btnRepair, "Repair", false, func() {
										if err := p.ctrl.AutoRepairDFM(); err != nil {
											p.ctrl.LogConsole("DFM", "Auto-Repair error: %v", err)
										} else {
											p.ctrl.LogConsole("DFM", "Auto-Repair completed — release checks updated")
										}
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, &p.btnTDP, "TDP", false, func() {
										if path, err := p.ctrl.ExportTDPToTemp(); err != nil {
											p.ctrl.LogConsole("TDP", "Export failed: %v", err)
										} else {
											p.ctrl.LogConsole("TDP", "Exported TDP package to %s", path)
										}
									})
								}),
							)
						default:
							return components.ToolButton(gtx, th, &p.btnTDP, "TDP", false, func() {
								if path, err := p.ctrl.ExportTDPToTemp(); err != nil {
									p.ctrl.LogConsole("TDP", "Export failed: %v", err)
								} else {
									p.ctrl.LogConsole("TDP", "Exported TDP package to %s", path)
								}
							})
						}
					})
				}),
			)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			if p.activeTab == 5 {
				if p.copilotCard == nil {
					p.copilotCard = NewCopilotBugsCard(p.ctrl)
				}
				return p.copilotCard.Layout(gtx, th)
			}
			return p.list.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				switch p.activeTab {
				case 1:
					return p.layoutConsole(gtx, th)
				case 2:
					return p.layoutRequirements(gtx, th)
				case 3:
					return p.layoutTelemetry(gtx, th)
				case 4:
					return p.layoutMCP(gtx, th)
				default:
					return p.layoutProblems(gtx, th)
				}
			})
		}),
	)
}

func (p *IDEUtilityPanel) layoutProblems(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	bRep := p.ctrl.BuildabilitySnapshot()
	seen := make(map[string]struct{}, len(bRep.Findings)+len(p.ctrl.DFMFindings))
	var rows [][]components.TableCell
	for _, f := range bRep.Findings {
		tone := components.ToneCaution
		sev := "WARN"
		if f.Severity == dfm.SeverityBlock {
			tone = components.ToneCritical
			sev = "BLOCK"
		}
		part := f.PartNumber
		if part == "" {
			part = f.Category
		}
		key := f.RuleID + "|" + part + "|" + f.Message
		seen[key] = struct{}{}
		rows = append(rows, []components.TableCell{
			{Text: sev, IsBadge: true, Tone: tone},
			{Text: f.RuleID},
			{Text: part},
			{Text: f.Message},
		})
	}
	for _, f := range p.ctrl.DFMFindings {
		key := f.RuleID + "|" + f.PartName + "|" + f.Message
		if _, dup := seen[key]; dup {
			continue
		}
		tone := components.ToneCaution
		sev := strings.ToUpper(strings.TrimSpace(f.Severity))
		if strings.Contains(sev, "BLOCK") || strings.Contains(sev, "FAIL") {
			tone = components.ToneCritical
			sev = "BLOCK"
		} else if sev == "" {
			sev = "WARN"
		}
		rows = append(rows, []components.TableCell{
			{Text: sev, IsBadge: true, Tone: tone},
			{Text: f.RuleID},
			{Text: f.PartName},
			{Text: f.Message},
		})
	}
	for _, iss := range p.ctrl.LiveHWPack.Issues {
		comp := iss.ItemID
		if comp == "" {
			comp = "Aircraft"
		}
		if iss.OtherItemID != "" {
			comp = comp + " / " + iss.OtherItemID
		}
		rows = append(rows, []components.TableCell{
			{Text: "BLOCK", IsBadge: true, Tone: components.ToneCritical},
			{Text: "HW-" + string(iss.Kind)},
			{Text: comp},
			{Text: iss.Message},
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []components.TableCell{
			{Text: "PASS", IsBadge: true, Tone: components.ToneNeutral},
			{Text: "DFM-000"},
			{Text: p.ctrl.ActiveAircraftShortName()},
			{Text: "Zero manufacturability blockers — ready for TDP release"},
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return LayoutBuildabilityBanner(gtx, th, p.ctrl, &p.chkBuildHighlight)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Severity", "Code", "Component", "Detail"},
				[]float32{0.15, 0.16, 0.21, 0.48}, rows)
		}),
	)
}

func (p *IDEUtilityPanel) layoutConsole(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	entries := p.ctrl.ConsoleSnapshot()
	var rows [][]components.TableCell
	for i := len(entries) - 1; i >= 0 && len(rows) < 40; i-- {
		e := entries[i]
		rows = append(rows, []components.TableCell{
			{Text: e.Time.Format("15:04:05")},
			{Text: e.Source, IsBadge: true, Tone: components.ToneAccent},
			{Text: e.Message},
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []components.TableCell{
			{Text: "--:--:--"},
			{Text: "SYS", IsBadge: true, Tone: components.ToneNeutral},
			{Text: "Console cleared"},
		})
	}
	return components.DenseGridTable(gtx, th,
		[]string{"Time", "Source", "Message"},
		[]float32{0.12, 0.12, 0.76}, rows)
}

func (p *IDEUtilityPanel) layoutRequirements(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	rep := evaluateLivePLM(p.ctrl)
	rows := make([][]components.TableCell, 0, len(rep.Results))
	for _, r := range rep.Results {
		tone := components.ToneCritical
		if r.Status == plm.StatusPass {
			tone = components.ToneNeutral
		}
		actualStr := fmt.Sprintf("%.2f %s", r.Actual, r.Requirement.Unit)
		if !r.HasActual {
			actualStr = "N/A"
		}
		rows = append(rows, []components.TableCell{
			{Text: r.Requirement.ID},
			{Text: r.Requirement.Title},
			{Text: fmt.Sprintf("%s %.2f %s", r.Requirement.Op, r.Requirement.Target, r.Requirement.Unit)},
			{Text: actualStr},
			{Text: r.Status, IsBadge: true, Tone: tone},
		})
	}
	return components.DenseGridTable(gtx, th,
		[]string{"ID", "Requirement", "Target", "Actual", "Status"},
		[]float32{0.12, 0.36, 0.20, 0.18, 0.14}, rows)
}

func (p *IDEUtilityPanel) layoutTelemetry(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	lt := p.ctrl.LatestTelem
	rows := [][]components.TableCell{
		{{Text: "Airspeed / Mach"}, {Text: fmt.Sprintf("%s (M %.2f)", th.FormatSpeed(lt.Vtas), lt.Mach)}, {Text: "6-DOF Trim"}},
		{{Text: "Alpha / Beta"}, {Text: fmt.Sprintf("%.2f° / %.2f°", lt.Alpha*180/math.Pi, lt.Beta*180/math.Pi)}, {Text: "Body Axes"}},
		{{Text: "Load Factor Nz"}, {Text: fmt.Sprintf("%.2f g", lt.Nz)}, {Text: "Normal Accel"}},
		{{Text: "FBW Margins"}, {Text: fmt.Sprintf("PM %.1f° · GM %.1f dB", p.ctrl.LiveFlight.Margins.PhaseMarginDeg, p.ctrl.LiveFlight.Margins.GainMarginDB)}, {Text: "Bode Loop"}},
	}
	if p.ctrl.LiveFlight.HQ != nil {
		for _, md := range p.ctrl.LiveFlight.HQ.Modes {
			rows = append(rows, []components.TableCell{
				{Text: "Mode: " + md.Name},
				{Text: fmt.Sprintf("ωn=%.2f rad/s · ζ=%.2f", md.OmegaN, md.Zeta)},
				{Text: fmt.Sprintf("Level %d", md.Level)},
			})
		}
	}
	return components.DenseGridTable(gtx, th,
		[]string{"Channel / Mode", "Live Value", "Category"},
		[]float32{0.28, 0.44, 0.28}, rows)
}

func (p *IDEUtilityPanel) layoutMCP(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	sock := p.ctrl.IPCSocketPath
	if sock == "" {
		sock = "in-process / disabled"
	}
	pending := 0
	for _, pr := range p.ctrl.Proposals {
		if pr.Status == app.ProposalPending {
			pending++
		}
	}
	rows := [][]components.TableCell{
		{{Text: "MCP Tool Bridge"}, {Text: "84/84 LIVE", IsBadge: true, Tone: components.ToneNeutral}, {Text: "IPC Socket: " + sock}},
		{{Text: "Sync Server"}, {Text: "CONNECTED", IsBadge: true, Tone: components.ToneAccent}, {Text: fmt.Sprintf("%s (%d online)", p.ctrl.ServerLabel, p.ctrl.OnlineUsers)}},
		{{Text: "AI Ghost Proposals"}, {Text: fmt.Sprintf("%d PENDING", pending), IsBadge: true, Tone: components.ToneNeutral}, {Text: "Use Tools -> AI Sweep-Opt Proposal to stage a 3D ghost diff"}},
	}
	return components.DenseGridTable(gtx, th,
		[]string{"Subsystem", "Status", "Detail"},
		[]float32{0.22, 0.18, 0.60}, rows)
}

func drawThinScrollbar(gtx layout.Context, th *theme.Theme, list *widget.List, total int, dims layout.Dimensions) {
	if list == nil || total <= 0 || list.Position.Count >= total || dims.Size.Y <= 24 {
		return
	}
	trackH := dims.Size.Y
	visFrac := float32(max(1, list.Position.Count)) / float32(total)
	thumbH := max(gtx.Dp(unit.Dp(18)), int(float32(trackH)*visFrac))
	topFrac := float32(list.Position.First) / float32(max(1, total-list.Position.Count))
	if topFrac > 1 {
		topFrac = 1
	}
	thumbY := int(float32(trackH-thumbH) * topFrac)
	sbW := gtx.Dp(unit.Dp(4))
	sbRect := image.Rect(dims.Size.X-sbW-1, thumbY, dims.Size.X-1, thumbY+thumbH)
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect(sbRect).Op())
}

func clampF64(v, lo, hi float64) float64 {
	if hi > lo {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
	}
	return v
}

func hwCategoryTag(it hardware.HardwareItem) string {
	switch it.Category {
	case hardware.CategoryEngine:
		return "ENG"
	case hardware.CategoryInletNozzle:
		return "DCT"
	case hardware.CategoryFuel:
		return "FUL"
	case hardware.CategoryAvionics:
		return "AVR"
	case hardware.CategoryCockpit:
		return "CKP"
	case hardware.CategoryWeapons:
		if it.Mount == hardware.MountExternal {
			return "PYL"
		}
		return "IWB"
	case hardware.CategoryGear:
		return "LND"
	default:
		return "HW"
	}
}

func hwPackagingStatus(id string, pack hardware.PackagingReport) string {
	for _, iss := range pack.Protrusions {
		if iss.ItemID == id {
			return "PROTRUSION"
		}
	}
	for _, iss := range pack.Clashes {
		if iss.ItemID == id || iss.OtherItemID == id {
			return "CLASH"
		}
	}
	return "OK"
}

// Ensure context import is used when Solve Now is triggered from panels if needed.
var _ = context.Background
