package panels

import (
	"fmt"
	"image"
	"image/color"
	"sort"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/Ingeniumware/aperture/internal/ui/app"
	"github.com/Ingeniumware/gongjang-core/pkg/render/gpuvk"
	"github.com/Ingeniumware/gongjang-core/pkg/render/swrast"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
)

// PaletteAction represents one searchable command or part jump in the Ctrl+K Command Palette.
type PaletteAction struct {
	ID       string
	Category string
	Title    string
	Shortcut string
	Keywords string
	Run      func()
}

// CommandPalette renders Aperture's Universal Ctrl+K Command Palette overlay
// with instant fuzzy filtering across 45+ live engineering actions and active airframe parts.
type CommandPalette struct {
	ctrl       *app.Controller
	dispatch   func(cmdID string)
	searchEd   widget.Editor
	list       widget.List
	backdrop   widget.Clickable
	rowClicks  map[string]*widget.Clickable
	selected   int
	lastQuery  string
	justOpened bool
}

// NewCommandPalette creates a retained-state Ctrl+K Command Palette bound to ctrl and dispatch.
func NewCommandPalette(ctrl *app.Controller, dispatch func(cmdID string)) *CommandPalette {
	cp := &CommandPalette{
		ctrl:      ctrl,
		dispatch:  dispatch,
		rowClicks: make(map[string]*widget.Clickable),
	}
	cp.searchEd.SingleLine = true
	cp.searchEd.Submit = true
	return cp
}

// Open opens the palette, resets selection, and requests focus on the search input.
func (cp *CommandPalette) Open() {
	cp.selected = 0
	cp.justOpened = true
	if cp.ctrl != nil {
		cp.ctrl.SetCmdPaletteOpen(true)
	}
}

// Close closes the palette and releases text input focus.
func (cp *CommandPalette) Close() {
	cp.justOpened = false
	if cp.ctrl != nil {
		cp.ctrl.SetCmdPaletteOpen(false)
	}
}

// SetQuery sets the search filter programmatically (for tests and visual snapshots).
func (cp *CommandPalette) SetQuery(q string) {
	cp.searchEd.SetText(q)
	cp.lastQuery = q
	cp.selected = 0
}

// ActionCount returns the total number of live actions currently registered in the palette.
func (cp *CommandPalette) ActionCount() int {
	return len(cp.buildCatalog())
}

// FilteredActions returns the fuzzy-matched actions for the current query.
func (cp *CommandPalette) FilteredActions() []PaletteAction {
	return filterPaletteActions(cp.buildCatalog(), cp.searchEd.Text())
}

func (cp *CommandPalette) clickFor(id string) *widget.Clickable {
	if c, ok := cp.rowClicks[id]; ok {
		return c
	}
	c := new(widget.Clickable)
	cp.rowClicks[id] = c
	return c
}

// Layout draws the Ctrl+K command palette overlay when open, returning empty dimensions when closed.
func (cp *CommandPalette) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if cp.ctrl == nil || !cp.ctrl.IsCmdPaletteOpen() {
		return layout.Dimensions{}
	}
	cp.list.Axis = layout.Vertical

	if cp.justOpened {
		cp.justOpened = false
		gtx.Execute(key.FocusCmd{Tag: &cp.searchEd})
	}

	items := cp.FilteredActions()
	if cp.searchEd.Text() != cp.lastQuery {
		cp.lastQuery = cp.searchEd.Text()
		cp.selected = 0
	}
	if cp.selected >= len(items) {
		cp.selected = max(0, len(items)-1)
	}

	// Keyboard navigation: Up, Down, Enter, Escape.
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: key.NameUpArrow},
			key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NameReturn},
			key.Filter{Name: key.NameEnter},
		)
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			switch ke.Name {
			case key.NameEscape:
				cp.Close()
				return layout.Dimensions{}
			case key.NameUpArrow:
				if cp.selected > 0 {
					cp.selected--
				}
			case key.NameDownArrow:
				if cp.selected+1 < len(items) {
					cp.selected++
				}
			case key.NameReturn, key.NameEnter:
				if cp.selected >= 0 && cp.selected < len(items) {
					act := items[cp.selected]
					cp.Close()
					if act.Run != nil {
						act.Run()
					}
					return layout.Dimensions{}
				}
			}
		}
	}

	// Drain submit events from the search editor.
	for {
		ev, ok := cp.searchEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			if cp.selected >= 0 && cp.selected < len(items) {
				act := items[cp.selected]
				cp.Close()
				if act.Run != nil {
					act.Run()
				}
				return layout.Dimensions{}
			}
		}
	}

	for cp.backdrop.Clicked(gtx) {
		cp.Close()
		return layout.Dimensions{}
	}

	return layout.Stack{Alignment: layout.N}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 132}, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return cp.backdrop.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(48)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				modalW := min(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(32)), gtx.Dp(unit.Dp(580)))
				maxH := min(gtx.Constraints.Max.Y-gtx.Dp(unit.Dp(96)), gtx.Dp(unit.Dp(440)))
				mgtx := gtx
				mgtx.Constraints.Min = image.Pt(modalW, 0)
				mgtx.Constraints.Max = image.Pt(modalW, maxH)

				return layout.Stack{}.Layout(mgtx,
					layout.Expanded(func(gtx layout.Context) layout.Dimensions {
						rect := image.Rect(0, 0, gtx.Constraints.Min.X, gtx.Constraints.Min.Y)
						rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(2)))
						paint.FillShape(gtx.Ops, th.Pal.BgPanel, rr.Op(gtx.Ops))
						paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
						return layout.Dimensions{Size: gtx.Constraints.Min}
					}),
					layout.Stacked(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return cp.layoutInputHeader(gtx, th, len(items))
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								listH := min(maxH-gtx.Dp(unit.Dp(68)), gtx.Dp(unit.Dp(330)))
								if listH < gtx.Dp(unit.Dp(90)) {
									listH = gtx.Dp(unit.Dp(90))
								}
								lgtx := gtx
								lgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, listH))
								cl := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, listH)}.Push(gtx.Ops)
								defer cl.Pop()
								if len(items) == 0 {
									return layout.Inset{Top: unit.Dp(16), Bottom: unit.Dp(16), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body2(th.Mat, "No matching commands or airframe parts.")
										lbl.TextSize = unit.Sp(12)
										lbl.Color = th.Pal.TextMuted
										return lbl.Layout(gtx)
									})
								}
								return cp.list.Layout(lgtx, len(items), func(gtx layout.Context, idx int) layout.Dimensions {
									return cp.layoutActionRow(gtx, th, items[idx], idx == cp.selected)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return cp.layoutFooter(gtx, th, len(items))
							}),
						)
					}),
				)
			})
		}),
	)
}

func (cp *CommandPalette) layoutInputHeader(gtx layout.Context, th *theme.Theme, count int) layout.Dimensions {
	h := gtx.Dp(unit.Dp(40))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	hgtx := gtx
	hgtx.Constraints = layout.Exact(image.Pt(w, h))
	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(hgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, ">")
					lbl.TextSize = unit.Sp(13)
					lbl.Font.Typeface = font.Typeface("monospace")
					lbl.Font.Weight = font.Bold
					lbl.Color = th.Pal.AccentPrimary
					return lbl.Layout(gtx)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				ed := material.Editor(th.Mat, &cp.searchEd, "Search commands, presets, workspaces, materials, and parts...")
				ed.TextSize = unit.Sp(13)
				ed.Color = th.Pal.TextPrimary
				ed.HintColor = th.Pal.TextMuted
				return ed.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, fmt.Sprintf("%d", count))
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Typeface = font.Typeface("monospace")
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx)
			}),
		)
	})
}

func (cp *CommandPalette) layoutActionRow(gtx layout.Context, th *theme.Theme, act PaletteAction, selected bool) layout.Dimensions {
	clk := cp.clickFor(act.ID)
	if clk.Clicked(gtx) {
		cp.Close()
		if act.Run != nil {
			act.Run()
		}
		return layout.Dimensions{}
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		h := gtx.Dp(unit.Dp(30))
		w := gtx.Constraints.Max.X
		if selected {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect{Max: image.Pt(w, h)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(gtx.Dp(unit.Dp(2)), h)}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect{Max: image.Pt(w, h)}.Op())
		}
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

		rgtx := gtx
		rgtx.Constraints = layout.Exact(image.Pt(w, h))
		return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					catW := gtx.Dp(unit.Dp(82))
					cgtx := gtx
					cgtx.Constraints.Min.X = catW
					cgtx.Constraints.Max.X = catW
					lbl := material.Body2(th.Mat, act.Category)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Typeface = font.Typeface("monospace")
					lbl.MaxLines = 1
					if selected {
						lbl.Color = th.Pal.AccentPrimary
						lbl.Font.Weight = font.SemiBold
					} else {
						lbl.Color = th.Pal.TextMuted
					}
					return lbl.Layout(cgtx)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, act.Title)
					lbl.TextSize = unit.Sp(12)
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					if selected {
						lbl.Font.Weight = font.SemiBold
					}
					return lbl.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if act.Shortcut == "" {
						return layout.Dimensions{}
					}
					lbl := material.Body2(th.Mat, act.Shortcut)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Typeface = font.Typeface("monospace")
					lbl.Color = th.Pal.TextMuted
					lbl.MaxLines = 1
					return lbl.Layout(gtx)
				}),
			)
		})
	})
}

func (cp *CommandPalette) layoutFooter(gtx layout.Context, th *theme.Theme, count int) layout.Dimensions {
	h := gtx.Dp(unit.Dp(26))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
	fgtx := gtx
	fgtx.Constraints = layout.Exact(image.Pt(w, h))
	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(fgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "Up/Down: Navigate  |  Enter: Execute  |  Esc: Close")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextMuted
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, fmt.Sprintf("%d actions", count))
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Typeface = font.Typeface("monospace")
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}),
		)
	})
}

func (cp *CommandPalette) runCmd(id string) func() {
	return func() {
		if cp.dispatch != nil {
			cp.dispatch(id)
		}
	}
}

func (cp *CommandPalette) buildCatalog() []PaletteAction {
	c := cp.ctrl
	actions := []PaletteAction{
		// Presets (9)
		{ID: "preset_arrow_x1", Category: "PRESET", Title: "Load The Arrow (Arrow-X1)", Keywords: "arrow x1 supersonic cranked delta stealth", Run: func() { _ = c.LoadWorkstationPreset("arrow-x1") }},
		{ID: "preset_nara_x1", Category: "PRESET", Title: "Load Nara-X1", Keywords: "nara x1 stealth fighter", Run: func() { _ = c.LoadWorkstationPreset("nara-x1") }},
		{ID: "preset_daphne_02", Category: "PRESET", Title: "Load Daphne-02", Keywords: "daphne 02 forward swept stealth", Run: func() { _ = c.LoadWorkstationPreset("daphne-02") }},
		{ID: "preset_5thgen", Category: "PRESET", Title: "Load 5th-Gen Stealth Fighter", Keywords: "f22 f35 stealth 5thgen", Run: cp.runCmd("load_5thgen")},
		{ID: "preset_f16", Category: "PRESET", Title: "Load F-16 Supersonic Fighter", Keywords: "f16 viper fighter", Run: cp.runCmd("load_f16")},
		{ID: "preset_b747", Category: "PRESET", Title: "Load Boeing 747 Airliner", Keywords: "b747 airliner commercial", Run: cp.runCmd("load_b747")},
		{ID: "preset_c172", Category: "PRESET", Title: "Load Cessna 172 Trainer", Keywords: "c172 cessna trainer ga", Run: cp.runCmd("load_c172")},
		{ID: "preset_hale", Category: "PRESET", Title: "Load HALE UAV", Keywords: "hale uav drone high altitude", Run: cp.runCmd("load_hale")},
		{ID: "preset_blank", Category: "PRESET", Title: "New Blank Aircraft", Shortcut: "Ctrl+N", Keywords: "new empty blank start", Run: cp.runCmd("new_blank")},

		// Workspaces & View Modes (11)
		{ID: "ws_3d", Category: "WORKSPACE", Title: "Switch to 3D CAD Viewport", Shortcut: "Ctrl+1", Keywords: "3d cad model viewport", Run: cp.runCmd("view_3d")},
		{ID: "ws_cockpit_live", Category: "WORKSPACE", Title: "3D + Cockpit Live", Keywords: "cockpit live systems avionics flight", Run: func() {
			if cp.dispatch != nil {
				cp.dispatch("view_fly")
			}
			c.RequestFocusPanel("cockpit_systems")
		}},
		{ID: "view_quad", Category: "VIEW", Title: "Quad CAD (4-View Orthographic + Iso)", Keywords: "quad 4-view ortho split", Run: func() {
			c.QuadView = !c.QuadView
			c.MarkDirty(app.DirtyCamera | app.DirtyLayout)
			c.LogConsole("VIEW", "Quad CAD 4-View: %v", c.QuadView)
		}},
		{ID: "view_flight_hud", Category: "VIEW", Title: "Flight HUD (Live 6-DOF Test-Flight)", Keywords: "fly hud test flight 6dof", Run: func() { c.SetRailTool("fly") }},
		{ID: "ws_aero", Category: "WORKSPACE", Title: "Workspace: Aerodynamics (VLM / Polars)", Shortcut: "Ctrl+2", Keywords: "aero lift drag cl cd polar", Run: cp.runCmd("view_aero")},
		{ID: "ws_prop", Category: "WORKSPACE", Title: "Workspace: Propulsion Cycle", Keywords: "propulsion engine turbofan thrust", Run: cp.runCmd("view_prop")},
		{ID: "ws_struct", Category: "WORKSPACE", Title: "Workspace: Structures & V-n Envelope", Keywords: "structures stress spar vn flutter", Run: cp.runCmd("view_struct")},
		{ID: "ws_stealth", Category: "WORKSPACE", Title: "Workspace: Stealth & Radar RCS", Keywords: "stealth radar rcs xband", Run: cp.runCmd("view_stealth")},
		{ID: "ws_fly", Category: "WORKSPACE", Title: "Workspace: Flight & FBW Control", Shortcut: "Ctrl+3", Keywords: "flight fbw stability eigenmodes", Run: cp.runCmd("view_fly")},
		{ID: "ws_optimize", Category: "WORKSPACE", Title: "Workspace: Optimize (MAP-Elites Evo)", Shortcut: "Ctrl+4", Keywords: "optimize evo gpu neural map-elites", Run: cp.runCmd("view_optimize")},
		{ID: "ws_blueprint", Category: "WORKSPACE", Title: "Workspace: Blueprints & DFM", Shortcut: "Ctrl+5", Keywords: "blueprint iso asme drawing dfm", Run: cp.runCmd("view_blueprint")},
		{ID: "ws_plm", Category: "WORKSPACE", Title: "Workspace: PLM & Requirements", Keywords: "plm requirements certification", Run: cp.runCmd("view_plm")},

		// Cockpit & Vehicle Systems (4)
		{ID: "cockpit_quickstart", Category: "COCKPIT", Title: "Quick-Start Ready", Keywords: "cockpit startup engines apu generators ready", Run: func() { _ = c.VehicleQuickStart() }},
		{ID: "cockpit_cold_dark", Category: "COCKPIT", Title: "Cold & Dark", Keywords: "cockpit shutdown cold dark reset", Run: func() { _ = c.VehicleColdAndDark() }},
		{ID: "flight_doublet", Category: "FLIGHT", Title: "Execute 6-DOF Pitch Doublet", Keywords: "pitch doublet maneuver stability", Run: cp.runCmd("sim_pitch_doublet")},
		{ID: "flight_reset_trim", Category: "FLIGHT", Title: "Reset 6-DOF Flight Trim", Keywords: "reset trim level flight", Run: cp.runCmd("sim_reset_trim")},

		// Materials & Geometry (7)
		{ID: "mat_search", Category: "MATERIALS", Title: "Search 326 Materials", Keywords: "materials alloy titanium composite carbon stealth ram", Run: func() {
			if cp.dispatch != nil {
				cp.dispatch("view_struct")
			}
			c.LogConsole("MAT", "Opened 326-material aerospace database in Structures workbench")
		}},
		{ID: "geom_add_wing", Category: "GEOMETRY", Title: "Add Wing Surface", Keywords: "add wing lifting surface", Run: cp.runCmd("add_wing")},
		{ID: "geom_add_delta", Category: "GEOMETRY", Title: "Add Delta Wing", Keywords: "add delta cranked wing", Run: cp.runCmd("add_delta_wing")},
		{ID: "geom_add_canard", Category: "GEOMETRY", Title: "Add Forward Canards", Keywords: "add canard foreplane", Run: cp.runCmd("add_canard")},
		{ID: "geom_add_fuselage", Category: "GEOMETRY", Title: "Add Fuselage Loft", Keywords: "add fuselage body loft", Run: cp.runCmd("add_fuselage")},
		{ID: "geom_add_canopy", Category: "GEOMETRY", Title: "Add Canopy", Keywords: "add canopy glass cockpit", Run: cp.runCmd("add_canopy")},
		{ID: "geom_loop_2d", Category: "GEOMETRY", Title: "Toggle 2D Cross-Section Loop Editor", Keywords: "loop 2d cross section station", Run: cp.runCmd("toggle_loop_editor")},

		// Shading & Camera (11)
		{ID: "shade_pbr", Category: "SHADING", Title: "Shading: Shaded PBR (Vulkan 4x MSAA)", Keywords: "shaded pbr matte solid", Run: func() {
			c.ViewportShading = gpuvk.ShadingPBR
			if cp.dispatch != nil {
				cp.dispatch("shade_solid")
			}
		}},
		{ID: "shade_edges", Category: "SHADING", Title: "Shading: Shaded with CAD Hard Edges", Keywords: "edges solidworks catia crease", Run: func() {
			c.ViewportShading = gpuvk.ShadingPBRWithEdges
			c.Shading = swrast.ShadingMatte
			c.ShowRCSOverlay = false
			c.RebuildScene()
		}},
		{ID: "shade_wire", Category: "SHADING", Title: "Shading: CAD Wireframe (HLR)", Shortcut: "W", Keywords: "wireframe hlr lines", Run: cp.runCmd("shade_wire")},
		{ID: "shade_xray", Category: "SHADING", Title: "Shading: X-Ray Cutaway", Shortcut: "X", Keywords: "xray cutaway internal hardware", Run: cp.runCmd("shade_xray")},
		{ID: "shade_cp", Category: "SHADING", Title: "Shading: Cp Aerodynamic Colormap", Keywords: "cp pressure colormap aero", Run: cp.runCmd("shade_cp")},
		{ID: "shade_rcs", Category: "SHADING", Title: "Shading: RCS Stealth Colormap", Keywords: "rcs radar hotspot stealth", Run: cp.runCmd("shade_rcs")},
		{ID: "shade_rt", Category: "SHADING", Title: "Shading: Live GPU Path Tracing (RT)", Keywords: "raytrace pathtrace rt gpu", Run: func() {
			c.ShowRCSOverlay = false
			c.Shading = swrast.ShadingPathTrace
			c.RebuildScene()
		}},
		{ID: "cam_iso", Category: "CAMERA", Title: "Camera: Isometric 3/4 View", Keywords: "camera iso perspective", Run: cp.runCmd("cam_iso")},
		{ID: "cam_top", Category: "CAMERA", Title: "Camera: Top Planform View", Keywords: "camera top planform", Run: cp.runCmd("cam_top")},
		{ID: "cam_front", Category: "CAMERA", Title: "Camera: Front Head-On View", Keywords: "camera front nose", Run: cp.runCmd("cam_front")},
		{ID: "cam_side", Category: "CAMERA", Title: "Camera: Right Side Profile", Keywords: "camera side profile", Run: cp.runCmd("cam_side")},
		{ID: "cam_fit", Category: "CAMERA", Title: "Camera: Fit Aircraft to Viewport", Shortcut: "F", Keywords: "fit frame zoom all", Run: cp.runCmd("cam_fit")},
		{ID: "view_slice", Category: "VIEW", Title: "Toggle 3D Section Cut Plane", Keywords: "section slice cut plane", Run: cp.runCmd("toggle_slice")},

		// AI Copilot, Blueprints & Trace Sync (8)
		{ID: "ai_copilot", Category: "AI COPILOT", Title: "Run 5-Model Airframe Copilot", Keywords: "ai copilot neural models stability stealth flutter bay", Run: func() {
			c.OpenBottomDrawerTab(app.DrawerTabCopilot)
			c.LogConsole("AI", "Triggered 5-Model Airframe Copilot evaluation")
		}},
		{ID: "ai_bug_scan", Category: "AI COPILOT", Title: "Scan Airframe Bugs & DFM Blockers", Keywords: "bugs dfm scanner blockers warnings", Run: func() {
			c.OpenBottomDrawerTab(app.DrawerTabProblems)
		}},
		{ID: "dfm_repair", Category: "DFM", Title: "Auto-Repair DFM Buildability Issues", Keywords: "dfm repair fix buildability", Run: cp.runCmd("auto_repair_dfm")},
		{ID: "solve_physics", Category: "SOLVER", Title: "Recompute Live Physics Suite", Shortcut: "F5", Keywords: "solve refresh aero struct flight rcs", Run: cp.runCmd("solve_now")},
		{ID: "export_tdp", Category: "BLUEPRINTS", Title: "Export 19-Sheet TDP", Shortcut: "Ctrl+E", Keywords: "export tdp 19 sheet mil-dtl-31000b blueprint zip", Run: cp.runCmd("export_tdp")},
		{ID: "trace_edit_pcb", Category: "TRACE SYNC", Title: "Edit PCB in Trace...", Keywords: "trace pcb eda cross app sync", Run: func() {
			boardID := c.SyncedBoardSnapshot().Mounted.Board.ID
			if strings.TrimSpace(boardID) == "" {
				boardID = "fc_primary_01"
			}
			c.InvokeForeignApp("trace:edit_pcb", "np-board", boardID)
		}},
		{ID: "trace_import_pcb", Category: "TRACE SYNC", Title: "Import PCB (.np-board)...", Keywords: "import pcb np-board file", Run: cp.runCmd("import_np_board")},

		// Theme, Docks & Edit (6)
		{ID: "theme_toggle", Category: "THEME", Title: "Toggle Dark/Daylight", Keywords: "theme dark light daylight graphite", Run: cp.runCmd("toggle_theme")},
		{ID: "dock_explorer", Category: "DOCK", Title: "Toggle Feature Tree Explorer", Keywords: "explorer feature tree left dock", Run: cp.runCmd("toggle_left_dock")},
		{ID: "dock_inspector", Category: "DOCK", Title: "Toggle Parameter Inspector", Keywords: "inspector right dock properties", Run: cp.runCmd("toggle_right_dock")},
		{ID: "dock_console", Category: "DOCK", Title: "Toggle Bottom Console Drawer", Keywords: "console drawer bottom problems events", Run: func() {
			exp, _ := c.BottomDrawerState()
			c.SetBottomDrawerExpanded(!exp)
		}},
		{ID: "edit_undo", Category: "EDIT", Title: "Undo Last Edit", Shortcut: "Ctrl+Z", Keywords: "undo revert", Run: cp.runCmd("undo")},
		{ID: "edit_redo", Category: "EDIT", Title: "Redo Edit", Shortcut: "Ctrl+Y", Keywords: "redo reapply", Run: cp.runCmd("redo")},
		{ID: "file_save", Category: "FILE", Title: "Save Project", Shortcut: "Ctrl+S", Keywords: "save project vault", Run: cp.runCmd("save_project")},
	}

	// Append live airframe & hardware part focus actions dynamically.
	if c != nil && c.Store != nil {
		m := c.Store.Snapshot()
		for i, f := range m.Geometry.Fuselages {
			compID := uint32(i + 1)
			name := friendlyAirframeName(f.Name, f.Role, "Fuselage Loft")
			actions = append(actions, PaletteAction{
				ID:       fmt.Sprintf("part_fus_%d", i),
				Category: "PART",
				Title:    "Focus Part: " + name,
				Keywords: "fuselage airframe focus " + f.ID,
				Run:      func() { c.FocusFeature(compID, "", name) },
			})
		}
		for i, w := range m.Geometry.Wings {
			compID := uint32(len(m.Geometry.Fuselages) + i + 1)
			name := friendlyAirframeName(w.Name, w.Role, "Wing Surface")
			actions = append(actions, PaletteAction{
				ID:       fmt.Sprintf("part_wing_%d", i),
				Category: "PART",
				Title:    "Focus Part: " + name,
				Keywords: "wing airframe focus " + w.ID + " " + w.Role,
				Run:      func() { c.FocusFeature(compID, "", name) },
			})
		}
		if c.LiveHardware != nil {
			for _, it := range c.LiveHardware.Items {
				hwID := it.ID
				hwName := it.Name
				actions = append(actions, PaletteAction{
					ID:       "part_hw_" + hwID,
					Category: "HARDWARE",
					Title:    "Focus Hardware: " + hwName,
					Keywords: "hardware part focus " + string(it.Category) + " " + hwID,
					Run:      func() { c.FocusFeature(0, hwID, hwName) },
				})
			}
		}
	}

	return actions
}

type scoredAction struct {
	action PaletteAction
	score  int
	order  int
}

func filterPaletteActions(all []PaletteAction, query string) []PaletteAction {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return all
	}
	var scored []scoredAction
	for i, act := range all {
		hay := strings.ToLower(act.Category + " " + act.Title + " " + act.Keywords)
		sc := fuzzyMatchScore(hay, strings.ToLower(act.Title), q)
		if sc > 0 {
			scored = append(scored, scoredAction{action: act, score: sc, order: i})
		}
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].order < scored[j].order
	})
	out := make([]PaletteAction, len(scored))
	for i, s := range scored {
		out[i] = s.action
	}
	return out
}

func fuzzyMatchScore(haystack, title, query string) int {
	if strings.HasPrefix(title, query) {
		return 1000
	}
	if strings.Contains(title, query) {
		return 700
	}
	if strings.Contains(haystack, query) {
		return 500
	}
	// Multi-token AND match.
	tokens := strings.Fields(query)
	if len(tokens) > 1 {
		allHit := true
		for _, tok := range tokens {
			if !strings.Contains(haystack, tok) {
				allHit = false
				break
			}
		}
		if allHit {
			return 400
		}
	}
	// Subsequence fuzzy match on title + category.
	qi := 0
	qRunes := []rune(query)
	for _, r := range haystack {
		if r == qRunes[qi] {
			qi++
			if qi == len(qRunes) {
				return 200
			}
		}
	}
	return 0
}
