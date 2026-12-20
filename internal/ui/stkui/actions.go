package stkui

import (
	"context"
	"math"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func (s *Shell) dispatch(cmd string) {
	if s.onCommand != nil {
		s.onCommand(cmd)
	}
}

func (s *Shell) applyWorkspaceSideEffects(idx int) {
	if s.ctrl == nil {
		return
	}
	switch idx {
	case 0: // Design
		s.ctrl.SetWorkspace(uiapp.WorkspaceModel)
		s.ctrl.ViewportShading = gpuvk.ShadingCADWithEdges
		s.ctrl.SetShadingState(swrast.ShadingMatte, false, s.ctrl.Colormap)
		s.statusHint = "Design Workspace"
	case 1: // Studio
		s.ctrl.SetWorkspace(uiapp.WorkspaceModel)
		s.ctrl.ViewportShading = gpuvk.ShadingStudioPBR
		s.ctrl.SetShadingState(swrast.ShadingMatte, false, s.ctrl.Colormap)
		s.statusHint = "Studio PBR"
	case 2: // Simulate
		s.ctrl.SetWorkspace(uiapp.WorkspaceAnalyze)
		s.statusHint = "Aerodynamics & Physics"
	case 3: // Flight
		s.ctrl.SetWorkspace(uiapp.WorkspaceFly)
		s.statusHint = "6-DOF Flight & FBW"
	case 4: // Optimize
		s.ctrl.SetWorkspace(uiapp.WorkspaceOptimize)
		s.statusHint = "Evolutionary Optimizer"
	case 5: // Release
		s.ctrl.SetWorkspace(uiapp.WorkspaceExport)
		s.statusHint = "Blueprints & Release"
	}
	s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
}

func (s *Shell) loadRefAircraft(ref string) {
	if s.ctrl == nil {
		return
	}
	if err := s.ctrl.LoadReferenceAircraft(ref); err == nil {
		s.showProjectHub = false
		s.ctrl.SetStartScreenOpen(false)
		if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil {
			s.ctrl.Camera.FitBBox(sc.Primary.BBox)
		}
		s.statusHint = "Loaded " + ref
		s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera | uiapp.DirtySceneGeom)
	}
}

func (s *Shell) buildActions() stk.Actions {
	return stk.Actions{
		// Top menu bar & global chrome
		"menu_file": func(stk.Event) {
			s.showProjectHub = !s.showProjectHub
		},
		"menu_edit": func(stk.Event) {
			if s.ctrl != nil {
				if err := s.ctrl.Undo(); err == nil {
					s.statusHint = "Undid last edit"
				}
			}
			s.dispatch("undo")
		},
		"menu_view": func(stk.Event) {
			s.fitCamera()
		},
		"menu_aircraft": func(stk.Event) {
			s.showProjectHub = true
		},
		"menu_tools": func(stk.Event) {
			s.OpenCmdPalette()
		},
		"switch_workspace": func(ev stk.Event) {
			s.showProjectHub = false
			if ev.Index >= 0 && ev.Index < len(WorkspaceScreens) {
				s.workspaceIdx = ev.Index
				s.applyWorkspaceSideEffects(ev.Index)
			}
		},
		"toggle_aero": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.ToggleIntentBar()
			}
			s.dispatch("toggle_intent_bar")
		},
		"open_cmd_palette": func(stk.Event) {
			s.OpenCmdPalette()
		},
		"toggle_explorer": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.ShowLeftDock = !s.ctrl.ShowLeftDock
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			}
		},
		"toggle_inspector": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.ShowRightDock = !s.ctrl.ShowRightDock
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			}
		},
		"toggle_theme": func(stk.Event) {
			s.SetDarkTheme(!s.dark)
			if s.ctrl != nil {
				s.ctrl.MarkDirty(uiapp.DirtyTheme | uiapp.DirtyCamera)
			}
		},
		"cycle_units": func(stk.Event) {
			s.unitSys = (s.unitSys + 1) % 3
			if s.ctrl != nil {
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
			}
		},
		"open_project_hub": func(stk.Event) {
			s.showProjectHub = true
			s.showCmdPalette = false
		},

		// Design screen controls
		"set_view_layout": func(ev stk.Event) {
			s.viewLayoutIdx = ev.Index
			if s.ctrl != nil {
				if ev.Index == 1 {
					s.ctrl.SetViewportLayoutMode(uiapp.ViewModeQuadCAD)
				} else {
					s.ctrl.SetViewportLayoutMode(uiapp.ViewModeSingle)
				}
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			}
		},
		"toggle_cgnp": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.Viewport.ShowCGNP = !s.ctrl.Viewport.ShowCGNP
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			}
			s.dispatch("toggle_cgnp_overlay")
		},
		"toggle_gizmo": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.SetGizmoOverlayVisible(!s.ctrl.GizmoOverlayVisible())
			}
			s.dispatch("toggle_gizmo_overlay")
		},
		"tool_select": func(stk.Event) {
			s.activeTool = "select"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("select")
			}
			s.dispatch("tool_select")
		},
		"tool_move": func(stk.Event) {
			s.activeTool = "move"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("move")
			}
			s.dispatch("tool_move")
		},
		"tool_rotate": func(stk.Event) {
			s.activeTool = "rotate"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("rotate")
			}
			s.dispatch("tool_rotate")
		},
		"tool_scale": func(stk.Event) {
			s.activeTool = "scale"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("scale")
			}
			s.dispatch("tool_scale")
		},
		"tool_measure": func(stk.Event) {
			s.activeTool = "measure"
			if s.ctrl != nil {
				s.ctrl.ToggleMeasureTool()
			}
		},
		"tool_section": func(stk.Event) {
			s.activeTool = "section"
			if s.ctrl != nil {
				s.ctrl.SliceActive = !s.ctrl.SliceActive
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
			}
		},
		"add_part": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.AddWingPrimitive("canard", "Canard", 2.4, 0.75, 0.40, 0.25, 0, true, math3d.Vec3{})
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
			}
			s.dispatch("add_wing")
			s.statusHint = "Added Canard"
		},
		"open_hardware_modal": func(stk.Event) {
			s.showHardwareModal = true
			s.showQuitModal = false
			s.showCmdPalette = false
		},
		"align_parts": func(stk.Event) {
			s.fitCamera()
			s.dispatch("align_centerline")
			s.statusHint = "Aligned view"
		},
		"set_shading_mode": func(ev stk.Event) {
			s.shadingIdx = ev.Index
			if s.ctrl == nil {
				return
			}
			switch ev.Index {
			case 0: // EDGES
				s.ctrl.ViewportShading = gpuvk.ShadingCADWithEdges
				s.ctrl.SetShadingState(swrast.ShadingMatte, false, s.ctrl.Colormap)
			case 1: // SHADED
				s.ctrl.ViewportShading = gpuvk.ShadingCAD
				s.ctrl.SetShadingState(swrast.ShadingMatte, false, s.ctrl.Colormap)
			case 2: // WIRE
				s.ctrl.ViewportShading = gpuvk.ShadingWireframe
				s.ctrl.SetShadingState(swrast.ShadingWireframeHLR, false, s.ctrl.Colormap)
			}
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		},
		"toggle_xray": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.ToggleShadingMode(swrast.ShadingXRay)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
			}
		},
		"toggle_console": func(stk.Event) {
			s.showConsole = !s.showConsole
			if s.ctrl != nil {
				s.ctrl.ShowBottomDock = s.showConsole
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
			}
		},

		// Explorer & Inspector
		"select_fuselage": func(stk.Event) {
			s.statusHint = "Selected Fuselage"
			s.dispatch("select_fuselage")
		},
		"select_main_wing": func(stk.Event) {
			s.statusHint = "Selected Main Wing"
			s.dispatch("select_main_wing")
		},
		"select_htail": func(stk.Event) {
			s.statusHint = "Selected Horizontal Tail"
			s.dispatch("select_htail")
		},
		"select_vtail": func(stk.Event) {
			s.statusHint = "Selected Vertical Stabilizer"
			s.dispatch("select_vtail")
		},
		"select_propulsion": func(stk.Event) {
			s.statusHint = "Selected Powerplant Bay"
			s.dispatch("select_propulsion")
		},
		"switch_inspector_tab": func(ev stk.Event) {
			s.inspectorTab = ev.Index
		},
		"fit_camera": func(stk.Event) {
			s.fitCamera()
		},
		"refresh_physics": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.RefreshLivePhysics(context.Background())
				s.statusHint = "Physics recalculated"
			}
		},
		"set_fuel_fraction": func(ev stk.Event) {
			if s.ctrl == nil {
				return
			}
			var pct float64
			switch v := ev.Value.(type) {
			case float32:
				pct = float64(v)
			case float64:
				pct = v
			case int:
				pct = float64(v)
			default:
				return
			}
			frac := math.Max(0, math.Min(1, pct/100.0))
			s.ctrl.SetHardwareFuelFraction(frac)
			s.ctrl.MarkDirty(uiapp.DirtySceneAero | uiapp.DirtyCamera)
		},

		// Studio screen
		"set_studio_mode": func(ev stk.Event) {
			s.studioModeIdx = ev.Index
			if s.ctrl == nil {
				return
			}
			if ev.Index == 1 {
				s.ctrl.SetShadingState(swrast.ShadingPathTrace, false, s.ctrl.Colormap)
				s.statusHint = "Live RT Path Tracer"
			} else {
				s.ctrl.ViewportShading = gpuvk.ShadingStudioPBR
				s.ctrl.SetShadingState(swrast.ShadingMatte, false, s.ctrl.Colormap)
				s.statusHint = "Studio PBR"
			}
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		},
		"set_studio_env": func(ev stk.Event) {
			s.studioEnvIdx = ev.Index
			s.statusHint = "Updated Studio lighting"
		},
		"studio_render": func(stk.Event) {
			s.dispatch("render_studio_still")
			s.statusHint = "Studio render queued"
		},

		// Simulate screen
		"set_sim_tab": func(ev stk.Event) {
			s.simTabIdx = ev.Index
			if s.ctrl != nil {
				s.ctrl.SetAnalyzeSubTab(ev.Index)
			}
		},
		"sim_update_condition": func(stk.Event) {
			s.statusHint = "Flight condition updated"
		},
		"sim_run_sweep": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.RefreshLivePhysics(context.Background())
				s.statusHint = "Polar sweep complete"
			}
		},
		"sim_toggle_cp": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.ToggleShadingMode(swrast.ShadingColormap)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
			}
		},

		// Flight screen
		"flight_toggle_play": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.ToggleLiveFlight()
			}
		},
		"set_fbw_mode": func(ev stk.Event) {
			s.fbwModeIdx = ev.Index
			s.statusHint = "FBW mode updated"
		},
		"flight_reset": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.ResetFlightTrim()
			}
			s.dispatch("reset_flight_sim")
			s.statusHint = "6-DOF reset"
		},

		// Optimize screen
		"set_opt_objective": func(ev stk.Event) {
			s.optObjectiveIdx = ev.Index
		},
		"opt_toggle_run": func(stk.Event) {
			s.dispatch("toggle_evo_run")
			s.statusHint = "Evolution toggled"
		},
		"opt_apply_best": func(stk.Event) {
			s.dispatch("apply_evo_best")
			s.statusHint = "Applied best candidate"
		},

		// Release screen
		"set_release_tab": func(ev stk.Event) {
			s.releaseTabIdx = ev.Index
			if s.ctrl != nil {
				s.ctrl.SetExportSubTab(ev.Index)
			}
		},
		"export_blueprint": func(stk.Event) {
			s.dispatch("export_blueprint_pdf")
			s.statusHint = "Blueprint queued"
		},
		"export_step": func(stk.Event) {
			s.dispatch("export_step")
			s.statusHint = "STEP export queued"
		},
		"export_tdp": func(stk.Event) {
			s.dispatch("export_tdp")
			s.statusHint = "TDP export queued"
		},

		// Project Hub screen
		"hub_load_f16": func(stk.Event) {
			s.loadRefAircraft("f16")
		},
		"hub_load_5thgen": func(stk.Event) {
			s.loadRefAircraft("5thgen")
		},
		"hub_load_bwb": func(stk.Event) {
			s.loadRefAircraft("bwb")
		},
		"hub_load_uav": func(stk.Event) {
			s.loadRefAircraft("uav")
		},
		"hub_resume": func(stk.Event) {
			s.showProjectHub = false
			if s.ctrl != nil {
				s.ctrl.SetStartScreenOpen(false)
			}
		},

		// Modals
		"hw_category_change": func(ev stk.Event) {
			s.hwCategoryIdx = ev.Index
		},
		"add_hw_fcc": func(stk.Event) {
			if s.ctrl != nil {
				_, _ = s.ctrl.AddHardwareFromCatalog("payload_pod_standard")
			}
			s.dispatch("add_hw_fcc")
			s.showHardwareModal = false
			s.statusHint = "Added Flight Control Computer"
		},
		"add_hw_fuel": func(stk.Event) {
			if s.ctrl != nil {
				_, _ = s.ctrl.AddHardwareFromCatalog("drop_tank_370gal")
			}
			s.dispatch("add_hw_fuel")
			s.showHardwareModal = false
			s.statusHint = "Added Main Fuel Tank"
		},
		"add_hw_engine": func(stk.Event) {
			if s.ctrl != nil {
				_, _ = s.ctrl.AddHardwareFromCatalog("turbofan_afterburner")
			}
			s.dispatch("add_hw_engine")
			s.showHardwareModal = false
			s.statusHint = "Added Powerplant"
		},
		// Dynamic Explorer tree selection
		"select_part": func(ev stk.Event) {
			if s.ctrl != nil && ev.Index >= 0 && ev.Index < len(s.partCompIDs) {
				s.ctrl.SelectedComp = s.partCompIDs[ev.Index]
				s.ctrl.SelectedHardwareID = ""
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
				s.statusHint = "Selected " + s.ctrl.SelectedComponentLabel()
			}
		},
		"select_hw": func(ev stk.Event) {
			if ev.Index >= 0 && ev.Index < len(s.hwIDs) {
				if s.hwIDs[ev.Index] == "" {
					s.showHardwareModal = true
				} else if s.ctrl != nil {
					s.ctrl.SelectedHardwareID = s.hwIDs[ev.Index]
					s.ctrl.SelectedComp = 0
					s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
					s.statusHint = "Selected hardware"
				}
			}
		},

		// Command Palette actions (auto-close after executing)
		"cmd_fit_camera": func(stk.Event) {
			s.showCmdPalette = false
			s.fitCamera()
		},
		"cmd_toggle_xray": func(stk.Event) {
			s.showCmdPalette = false
			if s.ctrl != nil {
				s.ctrl.ToggleShadingMode(swrast.ShadingXRay)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
			}
		},
		"cmd_toggle_quad": func(stk.Event) {
			s.showCmdPalette = false
			if s.ctrl != nil {
				if s.ctrl.Viewport.LayoutMode == uiapp.ViewModeQuadCAD {
					s.viewLayoutIdx = 0
					s.ctrl.SetViewportLayoutMode(uiapp.ViewModeSingle)
				} else {
					s.viewLayoutIdx = 1
					s.ctrl.SetViewportLayoutMode(uiapp.ViewModeQuadCAD)
				}
			}
		},
		"cmd_toggle_cgnp": func(stk.Event) {
			s.showCmdPalette = false
			if s.ctrl != nil {
				s.ctrl.Viewport.ShowCGNP = !s.ctrl.Viewport.ShowCGNP
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			}
		},
		"cmd_toggle_theme": func(stk.Event) {
			s.showCmdPalette = false
			s.SetDarkTheme(!s.dark)
		},

		// Right-click CAD Context Menu (<popover>) actions
		"close_ctx_menu": func(stk.Event) {
			s.showCtxMenu = false
		},
		"ctx_fit": func(stk.Event) {
			s.showCtxMenu = false
			s.fitCamera()
		},
		"ctx_add_part": func(stk.Event) {
			s.showCtxMenu = false
			if s.ctrl != nil {
				s.ctrl.AddWingPrimitive("canard", "Canard", 2.4, 0.75, 0.40, 0.25, 0, true, math3d.Vec3{})
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Canard"
			}
		},
		"ctx_add_hw": func(stk.Event) {
			s.showCtxMenu = false
			s.showHardwareModal = true
		},
		"ctx_duplicate": func(stk.Event) {
			s.showCtxMenu = false
			if s.ctrl != nil && s.ctrl.DuplicateSelectedComponent() {
				s.statusHint = "Duplicated selected component"
			}
		},
		"ctx_delete": func(stk.Event) {
			s.showCtxMenu = false
			if s.ctrl != nil && s.ctrl.DeleteSelectedIfUnlocked() {
				s.statusHint = "Deleted selected component"
			}
		},
		"ctx_xray": func(stk.Event) {
			s.showCtxMenu = false
			if s.ctrl != nil {
				s.ctrl.ToggleShadingMode(swrast.ShadingXRay)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
			}
		},
		"ctx_wire": func(stk.Event) {
			s.showCtxMenu = false
			if s.ctrl != nil {
				s.shadingIdx = 2
				s.ctrl.ViewportShading = gpuvk.ShadingWireframe
				s.ctrl.SetShadingState(swrast.ShadingWireframeHLR, false, s.ctrl.Colormap)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
			}
		},
		"ctx_quad": func(stk.Event) {
			s.showCtxMenu = false
			if s.ctrl != nil {
				if s.ctrl.Viewport.LayoutMode == uiapp.ViewModeQuadCAD {
					s.viewLayoutIdx = 0
					s.ctrl.SetViewportLayoutMode(uiapp.ViewModeSingle)
				} else {
					s.viewLayoutIdx = 1
					s.ctrl.SetViewportLayoutMode(uiapp.ViewModeQuadCAD)
				}
			}
		},
		"ctx_reset_cam": func(stk.Event) {
			s.showCtxMenu = false
			s.fitCamera()
		},

		"close_modals": func(stk.Event) {
			s.showHardwareModal = false
			s.showQuitModal = false
			s.showCmdPalette = false
			s.showCtxMenu = false
		},
		"quit_discard": func(stk.Event) {
			s.showQuitModal = false
			if s.onQuit != nil {
				s.onQuit(false)
			}
		},
		"quit_save": func(stk.Event) {
			s.showQuitModal = false
			if s.onQuit != nil {
				s.onQuit(true)
			}
		},
	}
}

func (s *Shell) fitCamera() {
	if s.ctrl == nil {
		return
	}
	if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil {
		s.ctrl.Camera.FitBBox(sc.Primary.BBox)
		s.ctrl.Camera.OffsetX = 0
		s.ctrl.Camera.OffsetY = 0
		s.ctrl.Camera.Target = sc.Primary.BBox.Center()
		s.ctrl.MarkDirty(uiapp.DirtyCamera)
	}
}
