package main

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

func (s *ideShell) getClick(id string) *widget.Clickable {
	c, ok := s.cmdClicks[id]
	if !ok {
		c = &widget.Clickable{}
		s.cmdClicks[id] = c
	}
	return c
}

func (s *ideShell) setDocTabByID(id string) {
	normID := strings.ToLower(strings.TrimSpace(id))
	switch normID {
	case "3d", "model":
		normID = "design"
	case "render_studio":
		normID = "studio"
	case "fly":
		normID = "flight"
	case "blueprint":
		normID = "blueprints"
	case "stealth":
		normID = "observables"
	}
	// Auto-enable opt-in built-in plugin when user/command explicitly invokes its workspace or sub-tab.
	mgr := s.ctrl.PluginManager()
	switch normID {
	case "observables":
		_ = mgr.Enable("observables-suite")
	case "optimize":
		_ = mgr.Enable("evo-mdao-studio")
	case "plm":
		_ = mgr.Enable("plm-compliance")
	}

	visibleWS := schema.VisibleWorkspaces(s.appManifest.Workspaces, mgr.IsEnabled)
	if len(visibleWS) == 0 {
		visibleWS = s.appManifest.Workspaces
	}
	if s.activeSubTab == nil {
		s.activeSubTab = make(map[string]string)
	}
	matchedWSID := normID
	for i, ws := range visibleWS {
		if ws.ID == normID {
			s.ctrl.ActiveDocTab = i
			matchedWSID = ws.ID
			break
		}
		for _, st := range ws.SubTabs {
			if st.ID == normID {
				s.ctrl.ActiveDocTab = i
				s.activeSubTab[ws.ID] = st.ID
				matchedWSID = ws.ID
				break
			}
		}
	}
	s.ctrl.SetActiveWorkspaceTab(matchedWSID)
	s.onWorkspaceTabChanged(matchedWSID)
	switch normID {
	case "design":
		s.ctrl.SetWorkspace(uiapp.WorkspaceModel)
	case "simulate", "aero":
		s.ctrl.SelectSimulateSubTabAsync(0, nil)
	case "prop":
		s.ctrl.SelectSimulateSubTabAsync(1, nil)
	case "struct":
		s.ctrl.SelectSimulateSubTabAsync(2, nil)
	case "observables":
		s.ctrl.SelectSimulateSubTabAsync(3, nil)
	case "flight":
		s.ctrl.SetWorkspace(uiapp.WorkspaceFly)
	case "optimize":
		s.ctrl.SetWorkspace(uiapp.WorkspaceOptimize)
	case "release", "blueprints":
		s.ctrl.SetExportSubTab(0)
	case "plm":
		s.ctrl.SetExportSubTab(2)
	}
	s.ctrl.MarkDirty(uiapp.DirtyLayout)
}

func (s *ideShell) isCommandChecked(cmdID string) bool {
	switch cmdID {
	case "theme_dark":
		return s.th.Dark
	case "theme_light":
		return !s.th.Dark
	case "units_si":
		return s.th.Units == units.SystemSI
	case "units_aviation":
		return s.th.Units == units.SystemAviation
	case "units_imperial":
		return s.th.Units == units.SystemImperial
	case "shade_solid":
		return s.ctrl.Shading == swrast.ShadingMatte && !s.ctrl.ShowRCSOverlay
	case "shade_wire":
		return s.ctrl.Shading == swrast.ShadingWireframeHLR
	case "shade_cp":
		return s.ctrl.Shading == swrast.ShadingColormap && !s.ctrl.ShowRCSOverlay
	case "shade_rcs":
		return s.ctrl.Shading == swrast.ShadingColormap && s.ctrl.ShowRCSOverlay
	case "shade_xray":
		return s.ctrl.Shading == swrast.ShadingXRay
	case "toggle_slice":
		return s.ctrl.SliceActive
	case "toggle_mach":
		return s.ctrl.ShowMachCone
	case "workspace_standard":
		return !s.ctrl.IsExpertWorkspace()
	case "workspace_expert":
		return s.ctrl.IsExpertWorkspace()
	case "toggle_local_frame":
		return s.ctrl.Viewport.LocalFrame
	case "toggle_attach_snap":
		return s.ctrl.Viewport.AttachSnapNodes
	case "toggle_left_dock":
		return s.ctrl.ShowLeftDock
	case "toggle_loop_editor":
		return s.ctrl.ShowLoopEditor
	case "toggle_bottom_dock":
		exp, _ := s.ctrl.BottomDrawerState()
		return exp
	case "toggle_right_dock":
		return s.ctrl.ShowRightDock
	case "tool_measure":
		return s.ctrl.Viewport.RulerActive || s.ctrl.ActiveTool == "measure"
	case "load_b747":
		return s.ctrl.ActiveRefID == "ref2_b747"
	case "load_c172":
		return s.ctrl.ActiveRefID == "ref1_c172"
	case "load_hale":
		return s.ctrl.ActiveRefID == "ref4_hale"
	case "view_3d":
		return s.activeLeafTabID() == "design"
	case "view_studio":
		return s.activeLeafTabID() == "studio"
	case "view_aero":
		return s.activeLeafTabID() == "aero"
	case "view_prop":
		return s.activeLeafTabID() == "prop"
	case "view_struct":
		return s.activeLeafTabID() == "struct"
	case "view_stealth", "view_observables":
		return s.activeLeafTabID() == "observables"
	case "view_fly":
		return s.activeLeafTabID() == "flight"
	case "view_optimize":
		return s.activeLeafTabID() == "optimize"
	case "view_blueprint":
		return s.activeLeafTabID() == "blueprints"
	case "view_plm":
		return s.activeLeafTabID() == "plm"
	default:
		if active, handled := s.isResearchCmdActive(cmdID); handled {
			return active
		}
	}
	return false
}

func (s *ideShell) activeLeafTabID() string {
	if s.appManifest == nil || s.ctrl == nil {
		return "design"
	}
	visibleWS := schema.VisibleWorkspaces(s.appManifest.Workspaces, s.ctrl.PluginManager().IsEnabled)
	if len(visibleWS) == 0 {
		visibleWS = s.appManifest.Workspaces
	}
	if len(visibleWS) == 0 {
		return "design"
	}
	activeTab := s.ctrl.GetActiveDocTab()
	if activeTab < 0 || activeTab >= len(visibleWS) {
		activeTab = 0
	}
	curWS := visibleWS[activeTab]
	if len(curWS.SubTabs) > 0 {
		if want := s.activeSubTab[curWS.ID]; want != "" {
			for _, st := range curWS.SubTabs {
				if st.ID == want {
					return st.ID
				}
			}
		}
		return curWS.SubTabs[0].ID
	}
	return curWS.ID
}

func (s *ideShell) dispatchCommand(cmdID string) {
	if strings.HasPrefix(cmdID, "appmesh:") {
		s.ensureWorkbench().CloseMenu()
		s.aircraftPickerOpen = false
		targetMenuID := strings.TrimPrefix(cmdID, "appmesh:")
		if s.liveMesh == nil {
			s.ctrl.LogConsole("MESH", "Live cross-app mesh unavailable")
			return
		}
		if targetMenuID == "refresh" {
			go func() {
				menus := s.liveMesh.ForeignMenus("")
				s.ctrl.LogConsole("MESH", "Refreshed sibling apps (%d menu items)", len(menus))
				s.w.Invalidate()
			}()
			return
		}
		targetBoardID := s.ctrl.SyncedBoardSnapshot().Mounted.Board.ID
		if strings.TrimSpace(targetBoardID) == "" {
			targetBoardID = "fc_primary_01"
		}
		s.ctrl.InvokeForeignApp(targetMenuID, "np-board", targetBoardID)
		return
	}
	switch cmdID {
	case "import_np_board":
		s.boardImportOpen = true
		s.boardImportErr = ""
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
		s.ensureWorkbench().CloseMenu()
		s.aircraftPickerOpen = false
		return
	case "open_aircraft_picker":
		s.aircraftPickerOpen = !s.aircraftPickerOpen
		s.ensureWorkbench().CloseMenu()
		return
	case "start_screen":
		s.startScreen.RefreshProjects()
		s.ctrl.SetStartScreenOpen(true)
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
	case "open_project":
		s.confirmIfDirty(
			"Unsaved Changes",
			"You have unsaved changes. Discard them and open another project?",
			"Discard & Open",
			s.startOpenProjectDialog,
		)
	case "save_project":
		if !s.ctrl.HasProjectPath() {
			s.startSaveProjectAsDialog()
		} else {
			go func() {
				_ = panels.SyncThreeViewToBundle(s.ctrl)
				dest, err := s.ctrl.SaveActiveProject(context.Background())
				if err != nil {
					s.ctrl.LogConsole("FILE", "Save project failed: %v", err)
					s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Save failed: %v", err), 5*time.Second)
				} else {
					s.RecordRecentProject(dest)
					s.ctrl.LogConsole("FILE", "Saved project to %s", dest)
					s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Saved %s", filepath.Base(dest)), 4*time.Second)
				}
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
			}()
		}
	case "save_project_as":
		s.startSaveProjectAsDialog()
	case "quit", "exit", "close_window":
		s.requestWindowClose()
	case "lock_vault_password":
		s.ctrl.SetLockModalOpen(true)
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
	case "lock_and_return_start":
		s.startScreen.ClearPasswordEditors()
		s.ctrl.LockVaultAndReturnToStart()
		s.startScreen.RefreshProjects()
	case "new_blank":
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and create a new blank aircraft?", "Discard & New", func() {
			s.ctrl.NewProjectAsync("blank", func(error) { s.ctrl.ClearSyncedBoard() })
			s.ctrl.LogConsole("FILE", "Created new blank aircraft")
		})
	case "load_nara_x1":
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and load Nara-X1?", "Discard & Load", func() {
			_ = s.ctrl.LoadWorkstationPreset("nara-x1")
			s.ctrl.LogConsole("FILE", "Loaded Nara-X1")
		})
	case "load_daphne_02":
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and load Daphne-02?", "Discard & Load", func() {
			_ = s.ctrl.LoadWorkstationPreset("daphne-02")
			s.ctrl.LogConsole("FILE", "Loaded Daphne-02")
		})
	case "load_b747":
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and load Boeing 747 Airliner?", "Discard & Load", func() {
			s.ctrl.LoadPresetAsync("ref2_b747", nil)
			s.ctrl.LogConsole("FILE", "Loaded Boeing 747 Airliner")
		})
	case "load_c172":
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and load Cessna 172 Trainer?", "Discard & Load", func() {
			s.ctrl.LoadPresetAsync("ref1_c172", nil)
			s.ctrl.LogConsole("FILE", "Loaded Cessna 172 Trainer")
		})
	case "load_hale":
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and load HALE UAV?", "Discard & Load", func() {
			s.ctrl.LoadPresetAsync("ref4_hale", nil)
			s.ctrl.LogConsole("FILE", "Loaded HALE UAV")
		})
	case "export_tdp":
		s.startExportDialog("tdp")
	case "export_pdf", "export_step", "export_dxf", "export_iges", "export_gltf", "export_3mf", "export_stl":
		s.startExportDialog(strings.TrimPrefix(cmdID, "export_"))
	case "ws_cockpit_live":
		s.setDocTabByID("flight")
		s.ctrl.RequestFocusPanel("cockpit_systems")
	case "view_quad":
		s.ctrl.QuadView = !s.ctrl.QuadView
		s.ctrl.MarkDirty(uiapp.DirtyCamera | uiapp.DirtyLayout)
		s.ctrl.LogConsole("VIEW", "Quad CAD 4-View: %v", s.ctrl.QuadView)
	case "cockpit_quickstart":
		_ = s.ctrl.VehicleQuickStart()
	case "cockpit_cold_dark":
		_ = s.ctrl.VehicleColdAndDark()
	case "mat_search":
		s.setDocTabByID("struct")
		s.ctrl.LogConsole("MAT", "Opened 326-material aerospace database in Structures workbench")
	case "tool_select", "tool_move", "tool_scale", "tool_rotate":
		s.ctrl.SetWingShapeMode(false)
		s.ctrl.SetFuselageShapeMode(false)
		s.ctrl.SetRailTool(strings.TrimPrefix(cmdID, "tool_"))
	case "tool_measure":
		s.ctrl.ToggleMeasureTool()
	case "tool_section":
		s.ctrl.SetRailTool("section")
	case "tool_comment":
		s.ctrl.SetRailTool("comment")
	case "tool_checks":
		s.ctrl.SetRailTool("checks")
	case "tool_fly":
		s.ctrl.SetRailTool("fly")
	case "cmd_palette":
		s.ctrl.SetRailTool("search")
	case "shade_edges":
		panels.SetViewportShading(s.ctrl, panels.UnifiedShadingEdges)
	case "shade_rt":
		s.ctrl.ShowRCSOverlay = false
		s.ctrl.ViewportShading = gpuvk.ShadingPBRWithEdges
		s.ctrl.Shading = swrast.ShadingPathTrace
		s.ctrl.RebuildScene()
	case "ai_copilot":
		s.ctrl.OpenBottomDrawerTab(uiapp.DrawerTabCopilot)
		s.ctrl.LogConsole("AI", "Triggered 5-Model Airframe Copilot evaluation")
	case "ai_bug_scan":
		s.ctrl.OpenBottomDrawerTab(uiapp.DrawerTabProblems)
	case "trace_edit_pcb":
		boardID := s.ctrl.SyncedBoardSnapshot().Mounted.Board.ID
		if strings.TrimSpace(boardID) == "" {
			boardID = "fc_primary_01"
		}
		s.ctrl.InvokeForeignApp("trace:edit_pcb", "np-board", boardID)
	case "undo":
		if err := s.ctrl.UndoAny(); err == nil {
			s.ctrl.LogConsole("EDIT", "Undo applied")
		}
	case "redo":
		if err := s.ctrl.RedoAny(); err == nil {
			s.ctrl.LogConsole("EDIT", "Redo applied")
		}
	case "delete_selected":
		s.ctrl.DeleteSelectedIfUnlocked()
	case "mirror_selected_y":
		s.ctrl.MirrorSelected("Y")
	case "mirror_selected_x":
		s.ctrl.MirrorSelected("X")
	case "mirror_selected_z":
		s.ctrl.MirrorSelected("Z")
	case "toggle_mirror_symmetry":
		s.ctrl.ToggleMirrorSelected()
	case "auto_repair_dfm":
		if err := s.ctrl.AutoRepairDFM(); err != nil {
			s.ctrl.LogConsole("DFM", "Auto-Repair error: %v", err)
		} else {
			s.ctrl.LogConsole("DFM", "Auto-Repair completed")
		}
	case "theme_dark":
		if !s.th.Dark {
			s.th.ToggleTheme()
			s.SavePreferencesAsync()
			s.ctrl.MarkDirty(uiapp.DirtyTheme | uiapp.DirtyCamera)
		}
	case "theme_light":
		if s.th.Dark {
			s.th.ToggleTheme()
			s.SavePreferencesAsync()
			s.ctrl.MarkDirty(uiapp.DirtyTheme | uiapp.DirtyCamera)
		}
	case "units_si":
		s.th.Units = units.SystemSI
		s.SavePreferencesAsync()
		s.ctrl.MarkDirty(uiapp.DirtyTheme)
	case "units_aviation":
		s.th.Units = units.SystemAviation
		s.SavePreferencesAsync()
		s.ctrl.MarkDirty(uiapp.DirtyTheme)
	case "units_imperial":
		s.th.Units = units.SystemImperial
		s.SavePreferencesAsync()
		s.ctrl.MarkDirty(uiapp.DirtyTheme)
	case "reload_schema":
		if nextM, err := manifest.Load(s.opts.schemaPath); err != nil {
			s.ctrl.LogConsole("UI", "Manifest reload failed: %v", err)
		} else {
			s.appManifest = nextM
			s.ctrl.ConfigureRuntime(s.appManifest)
			s.ctrl.LogConsole("UI", "Reloaded manifest (%s)", s.appManifest.SourceLabel())
		}
	case "workspace_standard":
		s.ctrl.SetWorkspaceMode(uiapp.WorkspaceStandard)
		s.SavePreferencesAsync()
	case "workspace_expert":
		s.ctrl.SetWorkspaceMode(uiapp.WorkspaceExpert)
		s.SavePreferencesAsync()
	case "toggle_local_frame":
		s.ctrl.Viewport.LocalFrame = !s.ctrl.Viewport.LocalFrame
		s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
	case "cycle_angle_snap":
		s.ctrl.CycleAngleSnapDeg()
	case "toggle_attach_snap":
		s.ctrl.Viewport.AttachSnapNodes = !s.ctrl.Viewport.AttachSnapNodes
		s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
	case "import_blueprint_plane":
		s.bpModalOpen = true
		s.bpModalErr = ""
	case "toggle_left_dock":
		s.ctrl.ShowLeftDock = !s.ctrl.ShowLeftDock
		if s.ctrl.ShowLeftDock {
			s.ctrl.ShowLoopEditor = false
			s.ctrl.RebuildScene()
		}
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
	case "toggle_loop_editor":
		s.ctrl.ToggleLoopEditor()
	case "toggle_bottom_dock":
		exp, _ := s.ctrl.BottomDrawerState()
		s.ctrl.SetBottomDrawerExpanded(!exp)
	case "toggle_right_dock":
		s.onUserToggleRightDock()
	case "toggle_theme":
		s.th.ToggleTheme()
		s.SavePreferencesAsync()
		s.ctrl.MarkDirty(uiapp.DirtyTheme | uiapp.DirtyCamera)
	case "add_wing":
		s.ctrl.AddNeutralWingPrimitive()
	case "add_delta_wing":
		s.ctrl.AddWingPrimitive("main_wing", "Delta Wing", 4.6, 5.8, 0.6, 0.91, 0.0, true, math3d.Vec3{X: 4.5, Y: 0.55, Z: 0.0})
	case "add_hstab":
		s.ctrl.AddWingPrimitive("hstab", "Stabilator", 2.2, 1.9, 0.7, 0.58, -0.04, true, math3d.Vec3{X: 11.4, Y: 0.5, Z: -0.05})
	case "add_tail":
		s.ctrl.AddWingPrimitive("vstab", "Vertical Tail", 2.4, 2.0, 0.7, 0.60, math.Pi/2, false, math3d.Vec3{X: 11.2, Y: 0.0, Z: 0.55})
	case "add_vtail":
		s.ctrl.AddWingPrimitive("vtail", "Twin V-Tail", 2.4, 1.9, 0.65, 0.62, 0.61, true, math3d.Vec3{X: 11.3, Y: 0.55, Z: 0.35})
	case "add_canard":
		s.ctrl.AddWingPrimitive("canard", "Canard", 1.8, 1.4, 0.45, 0.55, 0.05, true, math3d.Vec3{X: 2.8, Y: 0.55, Z: 0.15})
	case "add_fuselage":
		s.ctrl.AddFuselagePrimitive()
	case "add_nosecone":
		s.ctrl.AddNoseconePrimitive("von_karman", 0.45, 0.12)
	case "add_nacelle":
		s.ctrl.AddNacellePrimitive()
	case "add_propeller":
		s.ctrl.AddPropellerPrimitive()
	case "add_canopy":
		s.ctrl.AddCanopyPrimitive()
	case "view_3d":
		s.setDocTabByID("3d")
	case "view_studio":
		s.setDocTabByID("studio")
	case "view_aero":
		s.setDocTabByID("aero")
	case "view_prop":
		s.setDocTabByID("prop")
	case "view_struct":
		s.setDocTabByID("struct")
	case "view_stealth":
		s.setDocTabByID("stealth")
	case "view_observables":
		s.setDocTabByID("observables")
	case "view_fly":
		s.setDocTabByID("fly")
	case "view_optimize":
		s.setDocTabByID("optimize")
	case "view_blueprint":
		s.setDocTabByID("blueprint")
	case "view_plm":
		s.setDocTabByID("plm")
	case "plugins_manage":
		s.pluginsModalOpen = !s.pluginsModalOpen
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
	case "shade_solid":
		panels.SetViewportShading(s.ctrl, panels.UnifiedShadingShaded)
	case "shade_wire":
		panels.SetViewportShading(s.ctrl, panels.UnifiedShadingWire)
	case "shade_cp":
		s.ctrl.Colormap = "coolwarm"
		panels.SetViewportShading(s.ctrl, panels.UnifiedShadingColormap)
	case "shade_rcs":
		s.ctrl.ShowRCSOverlay = true
		s.ctrl.Colormap = "turbo"
		s.ctrl.ViewportShading = gpuvk.ShadingPBRWithEdges
		s.ctrl.Shading = swrast.ShadingColormap
		s.ctrl.RebuildScene()
	case "shade_xray":
		panels.SetViewportShading(s.ctrl, panels.UnifiedShadingXRay)
	case "cam_iso":
		s.ctrl.Camera.Snap(camera.PresetIso)
		s.ctrl.MarkDirty(uiapp.DirtyCamera)
	case "cam_top":
		s.ctrl.Camera.Snap(camera.PresetTop)
		s.ctrl.MarkDirty(uiapp.DirtyCamera)
	case "cam_front":
		s.ctrl.Camera.Snap(camera.PresetFront)
		s.ctrl.MarkDirty(uiapp.DirtyCamera)
	case "cam_side":
		s.ctrl.Camera.Snap(camera.PresetRight)
		s.ctrl.MarkDirty(uiapp.DirtyCamera)
	case "cam_fit":
		if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil {
			s.ctrl.Camera.FitBBox(sc.Primary.BBox)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "toggle_slice":
		s.ctrl.SliceActive = !s.ctrl.SliceActive
		if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil {
			s.ctrl.SliceX = float32((sc.Primary.BBox.Min.X + sc.Primary.BBox.Max.X) * 0.5)
		}
		s.ctrl.MarkDirty(uiapp.DirtyCamera)
	case "toggle_mach":
		s.ctrl.ShowMachCone = !s.ctrl.ShowMachCone
		s.ctrl.RebuildScene()
	case "solve_now":
		s.ctrl.TriggerFullPhysicsRebuildAsync(nil)
		s.ctrl.LogConsole("SOLVER", "%s", solveNowLogMessage())
	case "sim_pitch_doublet":
		s.ctrl.TriggerFlightManeuver("Pitch Doublet")
		s.ctrl.LogConsole("SIM", "Executed 6-DOF Pitch Doublet maneuver")
	case "sim_reset_trim":
		s.ctrl.ResetFlightTrim()
		s.ctrl.LogConsole("SIM", "Reset 6-DOF flight trim")
	case "mcp_propose_sweep":
		if prop, err := s.ctrl.CreateSweepOptProposal(); err != nil {
			s.ctrl.LogConsole("MCP", "Sweep proposal failed: %v", err)
		} else if prop != nil {
			s.ctrl.LogConsole("MCP", "Staged AI ghost proposal %s", prop.ID)
		}
	case "show_shortcuts":
		s.shortcutsModal.Toggle()
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
	case "license_settings":
		if s.licenseModal != nil {
			s.licenseModal.Toggle()
			s.ctrl.MarkDirty(uiapp.DirtyLayout)
		}
	case "help_diagnostics":
		snap := s.ctrl.Store.Snapshot()
		s.ctrl.LogConsole("DIAG", "Model=%s Rev=%s Fus=%d Wings=%d Manifest=%s",
			snap.Meta.Name, snap.Revision, len(snap.Geometry.Fuselages), len(snap.Geometry.Wings), s.appManifest.SourceLabel())
	default:
		if !s.dispatchB3Command(cmdID) && !s.dispatchWave4Command(cmdID) && !s.dispatchWave5Command(cmdID) && !s.dispatchWave9Command(cmdID) {
			s.execResearchCmd(cmdID)
		}
	}
	s.ensureWorkbench().CloseMenu()
	s.aircraftPickerOpen = false
}

func (s *ideShell) registerCommands() {
	if s.ctrl.Runtime == nil || s.ctrl.Runtime.Commands == nil {
		return
	}
	registerCmd := func(id string) {
		if id == "" {
			return
		}
		cid := id
		s.ctrl.Runtime.Commands.RegisterToggle(cid, func() {
			s.dispatchCommand(cid)
		}, func() bool {
			return s.isCommandChecked(cid)
		})
	}
	for _, c := range s.appManifest.Commands {
		registerCmd(c.ID)
	}
	for _, t := range s.appManifest.ToolRail {
		registerCmd(t.CommandID)
	}
	for _, ex := range s.appManifest.Exports {
		registerCmd(ex.CommandID)
	}
	for _, m := range s.appManifest.Menus {
		for _, it := range m.Items {
			registerCmd(it.CommandID)
		}
	}
}

type isoSheetDismissible interface {
	IsISOSheetOpen() bool
	DismissISOSheet() bool
}

func (s *ideShell) handleGlobalKeys(gtx layout.Context) {
	if s.ctrl.IsLockModalOpen() {
		for {
			ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
				s.startScreen.ClearPasswordEditors()
				s.ctrl.SetLockModalOpen(false)
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
			}
		}
		return
	}
	if s.boardImportOpen || s.bpModalOpen || s.pluginsModalOpen {
		for {
			ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
				s.boardImportOpen = false
				s.boardImportErr = ""
				s.bpModalOpen = false
				s.bpModalErr = ""
				s.pluginsModalOpen = false
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
			}
		}
		return
	}
	if s.pendingConfirm != nil || s.ctrl.IsCmdPaletteOpen() || s.shortcutsModal.IsOpen() || (s.licenseModal != nil && s.licenseModal.IsOpen()) {
		// ConfirmModal, CommandPalette, ShortcutsModal, and LicenseModal handle Escape and text input while open.
		return
	}
	if s.ctrl.LiveFlyActive {
		const optFly = key.ModShift | key.ModCtrl | key.ModAlt
		for {
			ev, ok := gtx.Event(
				key.Filter{Name: "W", Optional: optFly},
				key.Filter{Name: "S", Optional: optFly},
				key.Filter{Name: "A", Optional: optFly},
				key.Filter{Name: "D", Optional: optFly},
				key.Filter{Name: "Q", Optional: optFly},
				key.Filter{Name: "E", Optional: optFly},
				key.Filter{Name: key.NameUpArrow, Optional: optFly},
				key.Filter{Name: key.NameDownArrow, Optional: optFly},
				key.Filter{Name: key.NameLeftArrow, Optional: optFly},
				key.Filter{Name: key.NameRightArrow, Optional: optFly},
				key.Filter{Name: key.NameShift, Optional: optFly},
				key.Filter{Name: key.NameCtrl, Optional: optFly},
				key.Filter{Name: "F", Optional: optFly},
				key.Filter{Name: "B", Optional: optFly},
				key.Filter{Name: "G", Optional: optFly},
				key.Filter{Name: "C", Optional: optFly},
				key.Filter{Name: "1", Optional: optFly},
				key.Filter{Name: "2", Optional: optFly},
				key.Filter{Name: "3", Optional: optFly},
				key.Filter{Name: "4", Optional: optFly},
				key.Filter{Name: "R", Optional: optFly},
				key.Filter{Name: key.NameEscape, Optional: optFly},
			)
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok {
				panels.HandleFlyKeyInput(s.ctrl, string(ke.Name), ke.State == key.Press)
			}
		}
		return
	}

	textFocused := s.isTextInputFocused()
	cseFocused := s.ctrl.IsCSEFocused()
	isoPanel, _ := s.registry["blueprint_sheet"].(isoSheetDismissible)
	isoOpen := isoPanel != nil && isoPanel.IsISOSheetOpen()

	filters := make([]event.Filter, 0, 34)
	filters = append(filters, key.Filter{Name: key.NameEscape})
	if !textFocused {
		filters = append(filters,
			key.Filter{Name: "1", Required: key.ModShortcut},
			key.Filter{Name: "2", Required: key.ModShortcut},
			key.Filter{Name: "3", Required: key.ModShortcut},
			key.Filter{Name: "4", Required: key.ModShortcut},
			key.Filter{Name: "5", Required: key.ModShortcut},
			key.Filter{Name: "N", Required: key.ModShortcut},
			key.Filter{Name: "O", Required: key.ModShortcut},
			key.Filter{Name: "Q", Required: key.ModShortcut},
			key.Filter{Name: "K", Required: key.ModShortcut},
			key.Filter{Name: key.NameF5},
			key.Filter{Name: "?", Optional: key.ModShift},
			key.Filter{Name: "/", Required: key.ModShift},
		)
		if !isoOpen {
			filters = append(filters,
				key.Filter{Name: "Z", Optional: key.ModShortcut | key.ModShift},
				key.Filter{Name: "Y", Optional: key.ModShortcut | key.ModShift},
				key.Filter{Name: "S", Optional: key.ModShortcut | key.ModShift},
				key.Filter{Name: "E", Optional: key.ModShortcut | key.ModShift},
				key.Filter{Name: "W", Optional: key.ModShift},
				key.Filter{Name: "A", Required: key.ModShift},
				key.Filter{Name: "D", Optional: key.ModShortcut | key.ModShift},
				key.Filter{Name: key.NameF2},
				key.Filter{Name: "Q", Required: key.ModShift},
				key.Filter{Name: "B"},
				key.Filter{Name: key.NameTab},
				key.Filter{Name: "V"},
				key.Filter{Name: "G"},
				key.Filter{Name: "R"},
				key.Filter{Name: "F"},
				key.Filter{Name: "I", Required: key.ModShift},
				key.Filter{Name: "L", Required: key.ModShift},
				key.Filter{Name: "X", Optional: key.ModShift},
				key.Filter{Name: key.NameUpArrow},
				key.Filter{Name: key.NameDownArrow},
			)
			if !cseFocused {
				filters = append(filters,
					key.Filter{Name: "M", Optional: key.ModShift},
					key.Filter{Name: key.NameDeleteForward},
					key.Filter{Name: key.NameDeleteBackward},
				)
			}
		}
	}

	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			switch ke.Name {
			case "1":
				s.dispatchCommand("view_3d")
			case "2":
				s.dispatchCommand("view_aero")
			case "3":
				s.dispatchCommand("view_fly")
			case "4":
				s.dispatchCommand("view_optimize")
			case "5":
				s.dispatchCommand("view_blueprint")
			case "Z":
				if ke.Modifiers.Contain(key.ModShortcut) {
					if ke.Modifiers.Contain(key.ModShift) {
						s.dispatchCommand("redo")
					} else {
						s.dispatchCommand("undo")
					}
				} else if ke.Modifiers == key.ModShift && !textFocused {
					s.ctrl.CenterSelectedOnAxis(2)
				}
			case "Y":
				if ke.Modifiers.Contain(key.ModShortcut) {
					s.dispatchCommand("redo")
				} else if ke.Modifiers == key.ModShift && !textFocused {
					s.ctrl.CenterSelectedOnAxis(1)
				}
			case "N":
				s.dispatchCommand("new_blank")
			case "O":
				if ke.Modifiers.Contain(key.ModShortcut) {
					s.dispatchCommand("open_project")
				}
			case "K":
				s.cmdPalette.Open()
			case "?", "/":
				if (ke.Name == "?" || ke.Modifiers.Contain(key.ModShift)) && !textFocused {
					s.dispatchCommand("show_shortcuts")
				}
			case "B":
				if ke.Modifiers == 0 && !textFocused {
					s.ctrl.MirrorMode = !s.ctrl.MirrorMode
					s.ctrl.MarkDirty(uiapp.DirtyLayout)
					s.ctrl.LogConsole("CAD", "Symmetry (Mirror) = %v", s.ctrl.MirrorMode)
				}
			case key.NameTab:
				if ke.Modifiers == 0 && !textFocused {
					m := s.ctrl.Store.Snapshot()
					if m != nil && s.ctrl.ActiveFuselageIndex(m) >= 0 {
						s.ctrl.SetLoopEditorOpen(!s.ctrl.ShowLoopEditor)
					}
				}
			case "S":
				if ke.Modifiers.Contain(key.ModShortcut) {
					if ke.Modifiers.Contain(key.ModShift) {
						s.dispatchCommand("save_project_as")
					} else {
						s.dispatchCommand("save_project")
					}
				} else if ke.Modifiers.Contain(key.ModShift) && !textFocused {
					s.ctrl.StepSelectedRotation(1, -1)
				} else if ke.Modifiers == 0 && !textFocused {
					s.ctrl.SetWingShapeMode(false)
					s.ctrl.SetFuselageShapeMode(false)
					s.ctrl.SetGizmoTool("scale")
				}
			case "E":
				if ke.Modifiers.Contain(key.ModShortcut) {
					s.dispatchCommand("export_tdp")
				} else if ke.Modifiers.Contain(key.ModShift) && !textFocused {
					s.ctrl.StepSelectedRotation(0, +1)
				} else if ke.Modifiers == 0 && !textFocused {
					if s.ctrl.ExtrudeSelected() {
						s.ctrl.LogConsole("CAD", "Extruded selected component")
					}
				}
			case "Q":
				if ke.Modifiers.Contain(key.ModShortcut) {
					s.dispatchCommand("quit")
				} else if ke.Modifiers.Contain(key.ModShift) && !textFocused {
					s.ctrl.StepSelectedRotation(0, -1)
				}
			case "A":
				if ke.Modifiers.Contain(key.ModShift) && !textFocused {
					s.ctrl.StepSelectedRotation(2, -1)
				}
			case "D":
				if ke.Modifiers.Contain(key.ModShortcut) && !textFocused {
					s.dispatchCommand("duplicate_selected")
				} else if ke.Modifiers.Contain(key.ModShift) && !textFocused {
					s.ctrl.StepSelectedRotation(2, +1)
				}
			case key.NameF2:
				if ke.Modifiers == 0 && !textFocused {
					s.dispatchCommand("rename_selected")
				}
			case "V":
				if ke.Modifiers == 0 && !textFocused {
					s.dispatchCommand("tool_select")
				}
			case "G":
				if ke.Modifiers == 0 && !textFocused {
					s.ctrl.SetWingShapeMode(false)
					s.ctrl.SetFuselageShapeMode(false)
					s.ctrl.SetGizmoTool("move")
				}
			case "R":
				if ke.Modifiers == 0 && !textFocused {
					s.ctrl.SetWingShapeMode(false)
					s.ctrl.SetFuselageShapeMode(false)
					s.ctrl.SetGizmoTool("rotate")
				}
			case "M":
				if !textFocused && !s.ctrl.IsCSEFocused() {
					if ke.Modifiers == key.ModShift {
						s.dispatchCommand("mirror_selected_y")
					} else if ke.Modifiers == 0 {
						s.dispatchCommand("tool_measure")
					}
				}
			case key.NameUpArrow:
				if ke.Modifiers == 0 && !textFocused {
					s.ctrl.StepActiveStation(-1)
				}
			case key.NameDownArrow:
				if ke.Modifiers == 0 && !textFocused {
					s.ctrl.StepActiveStation(+1)
				}
			case key.NameDeleteForward, key.NameDeleteBackward:
				if !textFocused {
					if s.ctrl.ShowLoopEditor {
						if lp, ok := s.registry["loop_editor"].(*panels.LoopEditorPanel); ok && lp != nil && lp.HasSelectedVertices() {
							lp.DeleteSelectedVertices()
							break
						}
					}
					if s.ctrl.WingHandlesVisible() {
						if wIdx := s.ctrl.SelectedWingIndex(); wIdx >= 0 {
							if s.ctrl.RemoveWingSection(wIdx, s.ctrl.ActiveWingStation) {
								break
							}
						}
					}
					if !s.ctrl.IsCSEFocused() {
						s.dispatchCommand("delete_selected")
					}
				}
			case "I":
				if ke.Modifiers == key.ModShift && !textFocused {
					s.dispatchCommand("toggle_isolate_selected")
				}
			case "L":
				if ke.Modifiers == key.ModShift && !textFocused {
					s.dispatchCommand("toggle_lock_selected")
				}
			case "F":
				if ke.Modifiers == 0 && !textFocused {
					if s.ctrl.IsFocusActive() {
						s.ctrl.UnfocusPart()
					} else if s.ctrl.SelectedComp > 0 || s.ctrl.SelectedHardwareID != "" {
						s.ctrl.FocusSelectedPart()
					} else {
						s.dispatchCommand("cam_fit")
					}
				}
			case "X":
				if ke.Modifiers == key.ModShift && !textFocused {
					s.ctrl.CenterSelectedOnAxis(0)
				} else if ke.Modifiers == 0 && !textFocused {
					panels.ToggleXRayShading(s.ctrl)
				}
			case "W":
				if ke.Modifiers.Contain(key.ModShift) && !textFocused {
					s.ctrl.StepSelectedRotation(1, +1)
				} else if ke.Modifiers == 0 && !textFocused {
					panels.ToggleWireframeShading(s.ctrl)
				}
			case key.NameF5:
				s.dispatchCommand("solve_now")
			case key.NameEscape:
				vp, _ := s.registry["viewport"].(*panels.ViewportPanel)
				lp, _ := s.registry["loop_editor"].(*panels.LoopEditorPanel)
				wb := s.ensureWorkbench()
				if vp != nil && vp.CancelActiveGizmoDrag() {
					// Cancelled in-progress 3D gizmo/handle drag.
				} else if s.dismissWave3Popovers() {
					s.ctrl.MarkDirty(uiapp.DirtyLayout)
				} else if wb.OpenMenu() >= 0 || s.aircraftPickerOpen {
					wb.CloseMenu()
					s.aircraftPickerOpen = false
					s.ctrl.MarkDirty(uiapp.DirtyLayout)
				} else if textFocused {
					if s.featureTree != nil {
						s.featureTree.DismissPopups()
					}
					gtx.Execute(key.FocusCmd{Tag: nil})
					s.ctrl.MarkDirty(uiapp.DirtyLayout)
				} else if s.featureTree != nil && s.featureTree.DismissPopups() {
					// Closed Feature Tree context menu / rename / comment input.
				} else if vp != nil && vp.DismissOpenPopups() {
					// Closed viewport context menu / popover / Cycles overlay.
				} else if isoOpen && isoPanel.DismissISOSheet() {
					// Returned Blueprint ISO sheet to Sheet 1.
				} else if s.ctrl.ShowLoopEditor {
					if lp != nil && lp.HasSelectedVertices() {
						lp.ClearVertexSelection()
						s.ctrl.MarkDirty(uiapp.DirtyLayout)
					} else {
						s.ctrl.SetLoopEditorOpen(false)
					}
				} else if s.ctrl.SliceActive || s.ctrl.Viewport.ShowSectionBar {
					s.ctrl.SliceActive = false
					s.ctrl.Viewport.ShowSectionBar = false
					s.ctrl.MarkDirty(uiapp.DirtyCamera | uiapp.DirtyLayout)
				} else if s.ctrl.Viewport.EditWingNodes {
					s.ctrl.SetWingShapeMode(false)
				} else if s.ctrl.Viewport.EditFuselageNodes {
					s.ctrl.SetFuselageShapeMode(false)
				} else if s.ctrl.Viewport.RulerActive || s.ctrl.ActiveTool == "measure" {
					s.ctrl.ToggleMeasureTool()
				} else if s.ctrl.IsFocusActive() {
					s.ctrl.UnfocusPart()
				} else if s.ctrl.ActiveTool != "" && s.ctrl.ActiveTool != "select" {
					s.ctrl.SetRailTool("select")
				} else if selComp, selHW := s.ctrl.GetSelection(); selComp != 0 || selHW != "" {
					s.ctrl.SetActiveGizmoAxis(-1)
					s.ctrl.SetSelection(0, "", true)
				}
			}
		}
	}
}
