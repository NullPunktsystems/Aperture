package main

import (
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
)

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
	if s.boardImportModal.IsOpen() || s.bpModal.IsOpen() || s.pluginsModalOpen || s.pluginsModal.IsOpen() {
		for {
			ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
				s.boardImportModal.Close()
				s.bpModal.Close()
				s.pluginsModal.Close()
				s.pluginsModalOpen = false
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
			}
		}
		return
	}
	if s.pendingConfirm != nil || s.ctrl.IsCmdPaletteOpen() || s.shortcutsModal.IsOpen() || (s.licenseModal != nil && s.licenseModal.IsOpen()) || s.isEnterpriseModalOpen() {
		// ConfirmModal, CommandPalette, ShortcutsModal, LicenseModal, and EnterpriseModal
		// own Escape and keyboard input while open so single-key hotkeys never leak through.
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

	filters := make([]event.Filter, 0, 40)
	// Always-active global command shortcuts (work even when text/numeric inputs hold focus).
	filters = append(filters,
		key.Filter{Name: key.NameEscape},
		key.Filter{Name: "S", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "O", Required: key.ModShortcut},
		key.Filter{Name: "K", Required: key.ModShortcut},
		key.Filter{Name: "Q", Required: key.ModShortcut},
		key.Filter{Name: key.NameF5},
	)
	if !textFocused {
		filters = append(filters,
			key.Filter{Name: "1", Required: key.ModShortcut},
			key.Filter{Name: "2", Required: key.ModShortcut},
			key.Filter{Name: "3", Required: key.ModShortcut},
			key.Filter{Name: "4", Required: key.ModShortcut},
			key.Filter{Name: "5", Required: key.ModShortcut},
			key.Filter{Name: "6", Required: key.ModShortcut},
			key.Filter{Name: "N", Required: key.ModShortcut},
			key.Filter{Name: "I", Required: key.ModShortcut},
			key.Filter{Name: "?", Optional: key.ModShift},
			key.Filter{Name: "/", Required: key.ModShift},
		)
		if !isoOpen {
			filters = append(filters,
				key.Filter{Name: "Z", Optional: key.ModShortcut | key.ModShift},
				key.Filter{Name: "Y", Optional: key.ModShortcut | key.ModShift},
				key.Filter{Name: "S", Optional: key.ModShift},
				key.Filter{Name: "E", Optional: key.ModShortcut | key.ModShift},
				key.Filter{Name: "W", Optional: key.ModShift},
				key.Filter{Name: "A", Required: key.ModShift},
				key.Filter{Name: "D", Optional: key.ModShortcut | key.ModShift},
				key.Filter{Name: key.NameF2},
				key.Filter{Name: "Q", Required: key.ModShift},
				key.Filter{Name: "B"},
				key.Filter{Name: key.NameTab},
				key.Filter{Name: "C", Required: key.ModShortcut},
				key.Filter{Name: "V", Optional: key.ModShortcut},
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
			s.dispatchKeyEvent(gtx, ke, textFocused, isoOpen, isoPanel)
		}
	}
}

func (s *ideShell) dispatchKeyEvent(gtx layout.Context, ke key.Event, textFocused, isoOpen bool, isoPanel isoSheetDismissible) {
	switch ke.Name {
	case "1":
		s.dispatchCommand("view_3d")
	case "2":
		s.dispatchCommand("view_studio")
	case "3":
		s.dispatchCommand("view_aero")
	case "4":
		s.dispatchCommand("view_fly")
	case "5":
		s.dispatchCommand("view_optimize")
	case "6":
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
		if ke.Modifiers.Contain(key.ModShortcut) {
			s.dispatchCommand("open_cmd_palette")
		}
	case "?", "/":
		if (ke.Name == "?" || ke.Modifiers.Contain(key.ModShift)) && !textFocused {
			s.dispatchCommand("show_shortcuts")
		}
	case "B":
		if ke.Modifiers == 0 && !textFocused {
			s.dispatchCommand("toggle_mirror_symmetry")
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
			s.dispatchCommand("extrude_selected")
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
	case "C":
		if ke.Modifiers.Contain(key.ModShortcut) && !textFocused {
			s.dispatchCommand("copy_selected")
		}
	case "V":
		if ke.Modifiers.Contain(key.ModShortcut) && !textFocused {
			s.dispatchCommand("paste_clipboard")
		} else if ke.Modifiers == 0 && !textFocused {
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
					return
				}
			}
			if s.ctrl.WingHandlesVisible() {
				if wIdx := s.ctrl.SelectedWingIndex(); wIdx >= 0 {
					if s.ctrl.RemoveWingSection(wIdx, s.ctrl.ActiveWingStation) {
						return
					}
				}
			}
			if !s.ctrl.IsCSEFocused() {
				s.dispatchCommand("delete_selected")
			}
		}
	case "I":
		if ke.Modifiers.Contain(key.ModShortcut) {
			s.dispatchCommand("toggle_intent_bar")
		} else if ke.Modifiers == key.ModShift && !textFocused {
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
		s.handleEscapeKey(gtx, textFocused, isoOpen, isoPanel)
	}
}

func (s *ideShell) handleEscapeKey(gtx layout.Context, textFocused, isoOpen bool, isoPanel isoSheetDismissible) {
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
