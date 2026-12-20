package stkui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func (s *Shell) dispatch(cmd string) {
	if s.onCommand != nil {
		s.onCommand(cmd)
	}
}

func (s *Shell) toggleTopMenu(name string) {
	s.showCtxMenu = false
	if s.activeTopMenu == name {
		s.activeTopMenu = ""
	} else {
		s.activeTopMenu = name
	}
}

func (s *Shell) closePopups() {
	s.activeTopMenu = ""
	s.showCtxMenu = false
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
	s.closePopups()
	if err := s.ctrl.LoadReferenceAircraft(ref); err == nil {
		s.showProjectHub = false
		s.ctrl.SetStartScreenOpen(false)
		s.centerCameraOnAircraft()
		s.fitCamera()
		s.statusHint = "Loaded " + s.ctrl.ActiveAircraftShortName()
		s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera | uiapp.DirtySceneGeom)
	}
}

func (s *Shell) buildActions() stk.Actions {
	a := stk.Actions{
		// Top menu bar dropdown triggers
		"menu_file":      func(stk.Event) { s.toggleTopMenu("file") },
		"menu_edit":      func(stk.Event) { s.toggleTopMenu("edit") },
		"menu_view":      func(stk.Event) { s.toggleTopMenu("view") },
		"menu_aircraft":  func(stk.Event) { s.toggleTopMenu("aircraft") },
		"menu_tools":     func(stk.Event) { s.toggleTopMenu("tools") },
		"close_top_menu": func(stk.Event) { s.activeTopMenu = "" },

		// File menu items
		"file_new_blank": func(stk.Event) { s.loadRefAircraft("blank") },
		"file_save": func(stk.Event) {
			s.closePopups()
			s.saveProject(false)
		},
		"file_save_as": func(stk.Event) {
			s.closePopups()
			s.openSaveAsModal(false)
			s.dispatch("save_as")
		},
		"save_as_path_change": func(ev stk.Event) {
			if str, ok := ev.Value.(string); ok {
				s.saveAsPath = str
			}
		},
		"save_as_confirm": func(stk.Event) {
			if s.ctrl == nil {
				return
			}
			dest, err := s.ctrl.SaveActiveProjectAs(context.Background(), s.saveAsPath)
			if err != nil {
				s.statusHint = fmt.Sprintf("Save failed: %v", err)
				return
			}
			s.showSaveAsModal = false
			quitAfter := s.pendingQuitAfterSave
			s.pendingQuitAfterSave = false
			s.statusHint = "Saved " + filepath.Base(dest)
			s.dispatch("save_project")
			if quitAfter {
				s.forceQuit = true
				if s.app != nil {
					s.app.Close()
				}
			}
		},
		"file_quit": func(stk.Event) {
			s.closePopups()
			s.OpenQuitModal()
		},

		// Edit menu items
		"edit_undo": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				if err := s.ctrl.UndoAny(); err == nil {
					s.statusHint = "Undid last edit"
				} else {
					s.statusHint = "Nothing to undo"
				}
			}
			s.dispatch("undo")
		},
		"edit_redo": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				if err := s.ctrl.RedoAny(); err == nil {
					s.statusHint = "Redid edit"
				} else {
					s.statusHint = "Nothing to redo"
				}
			}
			s.dispatch("redo")
		},
		"edit_select_all": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil && len(s.partCompIDs) > 0 {
				s.ctrl.SetMultiSelection(append([]uint32(nil), s.partCompIDs...), nil, false, true)
				s.statusHint = fmt.Sprintf("Selected all %d parts", len(s.partCompIDs))
			}
		},
		"edit_deselect": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.SetMultiSelection(nil, nil, false, true)
				s.statusHint = "Selection cleared"
			}
		},

		// View menu camera presets
		"view_front": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.Camera.Snap(camera.PresetFront)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
				s.statusHint = "Front View"
			}
		},
		"view_side": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.Camera.Snap(camera.PresetRight)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
				s.statusHint = "Side View"
			}
		},
		"view_top": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.Camera.Snap(camera.PresetTop)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
				s.statusHint = "Top View"
			}
		},
		"view_iso": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.Camera.Snap(camera.PresetIso)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
				s.statusHint = "Isometric View"
			}
		},

		// Aircraft menu presets
		"preset_c172":   func(stk.Event) { s.loadRefAircraft("c172") },
		"preset_f16":    func(stk.Event) { s.loadRefAircraft("f16") },
		"preset_b747":   func(stk.Event) { s.loadRefAircraft("b747") },
		"preset_hale":   func(stk.Event) { s.loadRefAircraft("hale") },
		"preset_5thgen": func(stk.Event) { s.loadRefAircraft("5thgen") },
		"preset_arrow":  func(stk.Event) { s.loadRefAircraft("arrow-x1") },

		// Tools menu component creation
		"tools_add_wing": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.AddNeutralWingPrimitive()
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Wing"
			}
		},
		"tools_add_fuselage": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.AddFuselagePrimitive()
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Fuselage"
			}
		},
		"tools_add_htail": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.AddWingPrimitive("hstab", "Horizontal Tail", 3.6, 1.1, 0.55, 0.25, 0, true, math3d.Vec3{})
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Horizontal Tail"
			}
		},
		"tools_add_vtail": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.AddWingPrimitive("vstab", "Vertical Tail", 2.2, 1.4, 0.65, 0.45, 1.5707963, false, math3d.Vec3{})
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Vertical Tail"
			}
		},
		"tools_add_canard": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.AddWingPrimitive("canard", "Canard", 2.4, 0.75, 0.40, 0.25, 0, true, math3d.Vec3{})
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Canard"
			}
		},
		"tools_add_nacelle": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.AddNacellePrimitive()
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Nacelle / Pod"
			}
		},

		// Global chrome
		"switch_workspace": func(ev stk.Event) {
			s.closePopups()
			s.showProjectHub = false
			if ev.Index >= 0 && ev.Index < len(WorkspaceScreens) {
				s.workspaceIdx = ev.Index
				s.applyWorkspaceSideEffects(ev.Index)
			}
		},
		"open_cmd_palette": func(stk.Event) {
			s.closePopups()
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
			s.closePopups()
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
			s.closePopups()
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
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.Viewport.ShowCGNP = !s.ctrl.Viewport.ShowCGNP
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			}
			s.dispatch("toggle_cgnp_overlay")
		},
		"toggle_gizmo": func(stk.Event) {
			s.closePopups()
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
			s.statusHint = "Tool: Select"
			s.dispatch("tool_select")
		},
		"tool_move": func(stk.Event) {
			s.activeTool = "move"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("move")
			}
			s.statusHint = "Tool: Move (G)"
			s.dispatch("tool_move")
		},
		"tool_rotate": func(stk.Event) {
			s.activeTool = "rotate"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("rotate")
			}
			s.statusHint = "Tool: Rotate (R)"
			s.dispatch("tool_rotate")
		},
		"tool_scale": func(stk.Event) {
			s.activeTool = "scale"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("scale")
			}
			s.statusHint = "Tool: Scale (S)"
			s.dispatch("tool_scale")
		},
		"tool_measure": func(stk.Event) {
			if s.ctrl != nil {
				active := s.ctrl.ToggleMeasureTool()
				if active {
					s.activeTool = "measure"
					s.statusHint = "Measure tool active"
				} else {
					s.activeTool = "select"
					s.statusHint = "Measure tool off"
				}
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			}
		},
		"tool_section": func(stk.Event) {
			if s.ctrl != nil {
				s.ctrl.SliceActive = !s.ctrl.SliceActive
				if s.ctrl.SliceActive {
					if s.ctrl.SliceX == 0 {
						if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
							s.ctrl.SliceX = float32(sc.Primary.BBox.Center().X)
						}
					}
					s.activeTool = "section"
					s.statusHint = fmt.Sprintf("Section cut active (X=%.2fm)", s.ctrl.SliceX)
				} else {
					s.activeTool = "select"
					s.statusHint = "Section cut off"
				}
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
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
			s.closePopups()
			s.showHardwareModal = true
			s.showQuitModal = false
			s.showCmdPalette = false
		},
		"align_parts": func(stk.Event) {
			s.closePopups()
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
			case 0:
				s.ctrl.ViewportShading = gpuvk.ShadingCADWithEdges
				s.ctrl.SetShadingState(swrast.ShadingMatte, false, s.ctrl.Colormap)
			case 1:
				s.ctrl.ViewportShading = gpuvk.ShadingCAD
				s.ctrl.SetShadingState(swrast.ShadingMatte, false, s.ctrl.Colormap)
			case 2:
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

		// Modals & Hardware Catalog
		"hw_category_change": func(ev stk.Event) { s.hwCategoryIdx = ev.Index },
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

		// Dynamic Explorer tree selection (supports Shift+click multi-selection)
		"select_part": func(ev stk.Event) {
			if s.ctrl != nil && ev.Index >= 0 && ev.Index < len(s.partCompIDs) {
				cid := s.partCompIDs[ev.Index]
				if s.vp.isShiftHeld() {
					s.ctrl.ToggleSelection(cid, "", true)
				} else {
					s.ctrl.SetMultiSelection([]uint32{cid}, nil, false, true)
				}
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
				if s.ctrl.HasMultiSelection() {
					s.statusHint = fmt.Sprintf("Selected %d parts", s.ctrl.SelectionCount())
				} else {
					s.statusHint = "Selected " + s.ctrl.SelectedComponentLabel()
				}
			}
		},
		"select_hw": func(ev stk.Event) {
			if ev.Index >= 0 && ev.Index < len(s.hwIDs) {
				if s.hwIDs[ev.Index] == "" {
					s.showHardwareModal = true
				} else if s.ctrl != nil {
					hwID := s.hwIDs[ev.Index]
					if s.vp.isShiftHeld() {
						s.ctrl.ToggleSelection(0, hwID, true)
					} else {
						s.ctrl.SetMultiSelection(nil, []string{hwID}, false, true)
					}
					s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
					if s.ctrl.HasMultiSelection() {
						s.statusHint = fmt.Sprintf("Selected %d parts", s.ctrl.SelectionCount())
					} else {
						s.statusHint = "Selected hardware"
					}
				}
			}
		},

		// Command Palette actions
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
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.Viewport.ShowCGNP = !s.ctrl.Viewport.ShowCGNP
				s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			}
		},
		"cmd_toggle_theme": func(stk.Event) {
			s.showCmdPalette = false
			s.closePopups()
			s.SetDarkTheme(!s.dark)
		},

		// Right-click CAD Context Menu (<popover>) actions
		"close_ctx_menu": func(stk.Event) { s.showCtxMenu = false },
		"ctx_fit": func(stk.Event) {
			s.closePopups()
			s.fitCamera()
		},
		"ctx_focus": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				if s.ctrl.IsFocusActive() {
					s.ctrl.UnfocusPart()
					s.statusHint = "Unfocused part"
				} else if s.ctrl.SelectionCount() > 0 {
					s.ctrl.FocusSelectedPart()
					s.statusHint = "Focused " + s.ctrl.SelectedComponentLabel()
				} else {
					s.fitCamera()
				}
			}
		},
		"ctx_tool_move": func(stk.Event) {
			s.closePopups()
			s.activeTool = "move"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("move")
			}
			s.statusHint = "Tool: Move (G)"
		},
		"ctx_tool_rotate": func(stk.Event) {
			s.closePopups()
			s.activeTool = "rotate"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("rotate")
			}
			s.statusHint = "Tool: Rotate (R)"
		},
		"ctx_tool_scale": func(stk.Event) {
			s.closePopups()
			s.activeTool = "scale"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("scale")
			}
			s.statusHint = "Tool: Scale (S)"
		},
		"ctx_add_part": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.AddNeutralWingPrimitive()
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Wing / Part"
			}
		},
		"ctx_add_fuselage": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.AddFuselagePrimitive()
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Fuselage"
			}
		},
		"ctx_add_canard": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.AddWingPrimitive("canard", "Canard", 2.4, 0.75, 0.40, 0.25, 0, true, math3d.Vec3{})
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = "Added Canard"
			}
		},
		"ctx_add_hw": func(stk.Event) {
			s.closePopups()
			s.showHardwareModal = true
		},
		"ctx_duplicate": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil && s.ctrl.DuplicateSelectedComponent() {
				s.statusHint = "Duplicated selected component"
			}
		},
		"ctx_mirror_y": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil && s.ctrl.MirrorSelected("Y") {
				s.statusHint = "Mirrored across Y"
			}
		},
		"ctx_toggle_sym": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil && s.ctrl.ToggleMirrorSelected() {
				s.statusHint = "Toggled live symmetry"
			}
		},
		"ctx_isolate": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil && (s.ctrl.SelectedComp > 0 || s.ctrl.SelectedHardwareID != "") {
				s.ctrl.IsolateFeature(s.ctrl.SelectedComp, s.ctrl.SelectedHardwareID, s.ctrl.SelectedComponentLabel())
				s.statusHint = "Isolated selected part"
			}
		},
		"ctx_hide": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				if keyStr, lbl, ok := s.ctrl.FeatureKeyForSelection(); ok {
					s.ctrl.ToggleFeatureHidden(keyStr, lbl)
					s.statusHint = "Hid " + lbl
				}
			}
		},
		"ctx_unhide_all": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.ResetFeatureVisibility()
				s.statusHint = "Unhid all parts"
			}
		},
		"ctx_delete": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil && s.ctrl.DeleteSelectedIfUnlocked() {
				s.statusHint = "Deleted selected component"
			}
		},
		"ctx_xray": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.ToggleShadingMode(swrast.ShadingXRay)
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
				s.statusHint = "Toggled X-Ray"
			}
		},
		"ctx_wire": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				if s.ctrl.ViewportShading == gpuvk.ShadingWireframe {
					s.shadingIdx = 0
					s.ctrl.ViewportShading = gpuvk.ShadingCADWithEdges
					s.ctrl.SetShadingState(swrast.ShadingMatte, false, s.ctrl.Colormap)
				} else {
					s.shadingIdx = 2
					s.ctrl.ViewportShading = gpuvk.ShadingWireframe
					s.ctrl.SetShadingState(swrast.ShadingWireframeHLR, false, s.ctrl.Colormap)
				}
				s.ctrl.MarkDirty(uiapp.DirtyCamera)
				s.statusHint = "Toggled Wireframe"
			}
		},
		"ctx_quad": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				if s.ctrl.Viewport.LayoutMode == uiapp.ViewModeQuadCAD {
					s.viewLayoutIdx = 0
					s.ctrl.SetViewportLayoutMode(uiapp.ViewModeSingle)
				} else {
					s.viewLayoutIdx = 1
					s.ctrl.SetViewportLayoutMode(uiapp.ViewModeQuadCAD)
				}
				s.statusHint = "Toggled Quad View"
			}
		},
		"ctx_reset_cam": func(stk.Event) {
			s.closePopups()
			if s.ctrl != nil {
				s.ctrl.Camera = camera.DefaultIso()
			}
			s.fitCamera()
			s.statusHint = "Camera reset"
		},

		"close_modals": func(stk.Event) {
			s.showHardwareModal = false
			s.showQuitModal = false
			s.showSaveAsModal = false
			s.pendingQuitAfterSave = false
			s.showCmdPalette = false
			s.showCtxMenu = false
			s.activeTopMenu = ""
		},
		"quit_discard": func(stk.Event) {
			s.showQuitModal = false
			s.forceQuit = true
			if s.onQuit != nil {
				s.onQuit(false)
			} else if s.app != nil {
				s.app.Close()
			}
		},
		"quit_save": func(stk.Event) {
			s.showQuitModal = false
			if s.customOnQuit && s.onQuit != nil {
				s.forceQuit = true
				s.onQuit(true)
				return
			}
			if s.onQuit != nil {
				s.onQuit(true)
			} else {
				_ = s.saveProject(true)
			}
		},
	}
	s.registerInspectorAndScreenActions(a)
	return a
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

func formatClassification(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ga", "general_aviation", "light_aircraft":
		return "General Aviation"
	case "airliner", "transport", "commercial":
		return "Commercial Airliner"
	case "uav", "drone", "hale", "male":
		return "Unmanned Aerial Vehicle"
	case "bwb", "blended_wing":
		return "Blended Wing Body"
	case "rocket", "sounding_rocket", "launch_vehicle":
		return "Sounding Rocket"
	case "fighter", "tactical", "supersonic":
		return "Supersonic Aircraft"
	case "business_jet", "bizjet":
		return "Business Jet"
	case "glider", "sailplane":
		return "Sailplane"
	case "":
		return "Aircraft"
	default:
		s := strings.ReplaceAll(strings.TrimSpace(raw), "_", " ")
		if len(s) > 0 {
			return strings.ToUpper(s[:1]) + s[1:]
		}
		return "Aircraft"
	}
}

func (s *Shell) handleKey(a *stk.App, ev stk.KeyEvent) {
	if s == nil {
		return
	}
	name := strings.ToLower(strings.TrimSpace(ev.Name))
	if name == "shift" || name == "lshift" || name == "rshift" || name == "shift_l" || name == "shift_r" {
		s.vp.setShiftHeld(ev.Pressed)
	} else {
		s.vp.setShiftHeld(ev.Modifiers.Contain(stk.ModShift))
	}
	if !ev.Pressed {
		return
	}
	if s.ctrl != nil && s.ctrl.IsLockModalOpen() && name != "escape" {
		return
	}
	ctrlMod := ev.Modifiers.Contain(stk.ModCtrl) || ev.Modifiers.Contain(stk.ModCommand)

	switch name {
	case "escape":
		if c, ok := any(s.vp).(interface{ CancelGizmoDrag() bool }); ok && c.CancelGizmoDrag() {
			s.statusHint = "Transform cancelled"
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
			return
		}
		if s.showCtxMenu || s.activeTopMenu != "" || s.showCmdPalette || s.showHardwareModal || s.showQuitModal || s.showSaveAsModal {
			s.showCtxMenu = false
			s.activeTopMenu = ""
			s.showCmdPalette = false
			s.showHardwareModal = false
			s.showQuitModal = false
			s.showSaveAsModal = false
			s.pendingQuitAfterSave = false
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		} else if s.ctrl != nil && s.ctrl.SelectionCount() > 0 {
			s.ctrl.SetMultiSelection(nil, nil, false, true)
			s.statusHint = "Selection cleared"
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		}
		return
	case "k":
		if ctrlMod {
			s.OpenCmdPalette()
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		}
		return
	case "s":
		if ctrlMod {
			s.saveProject(false)
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
			return
		}
	case "z":
		if ctrlMod && s.ctrl != nil {
			if ev.Modifiers.Contain(stk.ModShift) {
				if err := s.ctrl.RedoAny(); err == nil {
					s.statusHint = "Redo"
				} else {
					s.statusHint = "Nothing to redo"
				}
			} else {
				if err := s.ctrl.UndoAny(); err == nil {
					s.statusHint = "Undo"
				} else {
					s.statusHint = "Nothing to undo"
				}
			}
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		}
		return
	case "y":
		if ctrlMod && s.ctrl != nil {
			if err := s.ctrl.RedoAny(); err == nil {
				s.statusHint = "Redo"
			} else {
				s.statusHint = "Nothing to redo"
			}
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		}
		return
	}

	// Suppress single-key CAD shortcuts while Ctrl/Cmd is held or a modal is open.
	if ctrlMod || s.showCmdPalette || s.showHardwareModal || s.showQuitModal || s.showSaveAsModal {
		return
	}

	switch name {
	case "f":
		s.fitCamera()
	case "q":
		if s.ctrl != nil {
			if s.ctrl.Viewport.LayoutMode == uiapp.ViewModeQuadCAD {
				s.viewLayoutIdx = 0
				s.ctrl.SetViewportLayoutMode(uiapp.ViewModeSingle)
			} else {
				s.viewLayoutIdx = 1
				s.ctrl.SetViewportLayoutMode(uiapp.ViewModeQuadCAD)
			}
		}
	case "x":
		if s.ctrl != nil {
			s.ctrl.ToggleShadingMode(swrast.ShadingXRay)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "w":
		if s.ctrl != nil {
			s.shadingIdx = 2
			s.ctrl.ViewportShading = gpuvk.ShadingWireframe
			s.ctrl.SetShadingState(swrast.ShadingWireframeHLR, false, s.ctrl.Colormap)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "g":
		s.activeTool = "move"
		if s.ctrl != nil {
			s.ctrl.SetGizmoTool("move")
		}
	case "r":
		s.activeTool = "rotate"
		if s.ctrl != nil {
			s.ctrl.SetGizmoTool("rotate")
		}
	case "s":
		s.activeTool = "scale"
		if s.ctrl != nil {
			s.ctrl.SetGizmoTool("scale")
		}
	case "1":
		if s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetFront)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "2":
		if s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetRight)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "3":
		if s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetTop)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "7":
		if s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetIso)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "delete", "deleteforward", "backspace":
		if s.ctrl != nil && s.ctrl.DeleteSelectedIfUnlocked() {
			s.statusHint = "Deleted selected component"
		}
	default:
		return
	}
	s.syncState()
	if a != nil {
		a.Invalidate()
	}
}
