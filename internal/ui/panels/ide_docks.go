package panels

import (
	"fmt"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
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
	"math"
	"strings"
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

func (p *IDEExplorerPanel) ID() dock.PanelID { return "ide_explorer" }

func (p *IDEExplorerPanel) Title() string { return "Project Explorer" }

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
	if p.activeTab == 1 {
		hdrTitle = "Primitives Catalog"
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var extra layout.Widget
			if p.activeTab == 0 && (p.ctrl.SelectedComp > 0 || p.ctrl.SelectedHardwareID != "") {
				extra = func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.btnDel, "Del", components.ButtonDanger, components.ButtonCompact, false, func() {
						if p.ctrl.SelectedHardwareID != "" {
							p.ctrl.RemoveHardware(p.ctrl.SelectedHardwareID)
						} else if nIdx, ok := p.ctrl.ResolveNacelleIndex(p.ctrl.SelectedComp); ok {
							p.ctrl.DeleteNacelle(nIdx)
						} else {
							p.ctrl.DeleteSelectedComponent()
						}
					})
				}
			}
			return components.DockHeader(gtx, th, hdrTitle, extra)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(gtx, th, []string{"Project", "Primitives"}, p.activeTab, p.tabClicks[:2], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(22)}, func(idx int) {
					p.activeTab = idx
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Divider(gtx, th)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			if p.activeTab == 1 {
				return p.layoutPrimitives(gtx, th)
			}
			return p.layoutProjectTree(gtx, th, m)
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
			meta: fmt.Sprintf("%d parts", len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+len(m.Geometry.Nacelles)),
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

			if len(m.Geometry.Nacelles) > 0 {
				nacExp := p.isExpanded("nacelles", true)
				add(explorerRow{
					key: "nacelles", depth: 2, hasChildren: true, expanded: nacExp,
					tag: "NAC", label: "Nacelles & Props", meta: fmt.Sprintf("%d", len(m.Geometry.Nacelles)),
					onClick: func() {
						p.expanded["nacelles"] = !nacExp
						p.ctrl.MarkDirty(app.DirtyLayout)
					},
				})
				if nacExp {
					baseComp := uint32(len(m.Geometry.Fuselages) + len(m.Geometry.Wings) + 1)
					for i, nac := range m.Geometry.Nacelles {
						idx := i
						nSpec := nac
						compID := baseComp + uint32(idx)
						tag := "NAC"
						meta := "Single"
						if nSpec.Symmetric {
							meta = "Sym"
						}
						if pSpec, ok := component.PropellerSpecFromNacelle(nSpec); ok {
							tag = "PRP"
							meta = fmt.Sprintf("%dB %.2fm", pSpec.Blades, pSpec.DiameterM)
						}
						add(explorerRow{
							key: fmt.Sprintf("nac_%d", idx), depth: 3,
							selected: p.ctrl.SelectedComp == compID,
							tag:      tag, label: shortComponentName(nSpec.Name), meta: meta,
							onClick: func() {
								p.ctrl.SelectNacelle(idx)
							},
						})
					}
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
				{"k_bay", "Payload Bay", fmt.Sprintf("%.0f°", p.ctrl.BayDoorDeg)},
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

		// Optional Observables (internal research builds only)
		if p.ctrl.ObservablesEnabled() {
			stealthExp := p.isExpanded("stealth", false)
			rcsMeta := "N/A"
			if v, ok := p.ctrl.RadarFrontalDBSM(); ok {
				rcsMeta = fmt.Sprintf("%.1f dBsm", v)
			}
			add(explorerRow{
				key: "stealth", depth: 1, hasChildren: true, expanded: stealthExp,
				tag: "OBS", label: "Observables", meta: rcsMeta,
				onClick: func() {
					p.expanded["stealth"] = !stealthExp
					p.ctrl.MarkDirty(app.DirtyLayout)
				},
			})
			if stealthExp {
				add(explorerRow{key: "st_ram", depth: 2, label: "Surface Coating", meta: p.ctrl.RadarRAMLabel()})
				add(explorerRow{key: "st_open", depth: 2, tag: "TAB", label: "Open Observables Audit", onClick: func() {
					p.ctrl.SetAnalyzeSubTab(3)
					p.ctrl.ActiveDocTab = 4
				}})
			}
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
		{"hw_cat_wpn", "Payloads & Gear", []hardware.Category{hardware.CategoryWeapons, hardware.CategoryGear}},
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
		ctrl.AddNeutralWingPrimitive()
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
	case "add_nosecone":
		ctrl.AddNoseconePrimitive("von_karman", 0.45, 0.12)
	case "add_nacelle":
		ctrl.AddNacellePrimitive()
	case "add_propeller":
		ctrl.AddPropellerPrimitive()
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
		ctrl.LogConsole("KIN", "Payload bay doors set to %.0f°", ctrl.BayDoorDeg)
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

func (p *IDEStructurePanel) Title() string { return "Layers & Rig" }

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
			var extra layout.Widget
			if p.activeTab == 1 {
				animLbl := "Animate"
				if p.ctrl.Animating {
					animLbl = "Stop"
				}
				extra = func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnAnimate, animLbl, components.ButtonSecondary, components.ButtonCompact, p.ctrl.Animating, func() {
									p.ctrl.Animating = !p.ctrl.Animating
									p.ctrl.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, th, &p.btnReset, "Reset", components.ButtonGhost, components.ButtonCompact, false, func() {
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
				}
			}
			return components.DockHeader(gtx, th, hdrTitle, extra)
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
