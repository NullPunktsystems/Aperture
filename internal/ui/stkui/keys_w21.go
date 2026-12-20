package stkui

import (
	"strings"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

// normalizeKeyName maps Santokki/Wayland Unicode special key symbols and
// cross-platform key aliases onto canonical lowercase names.
func normalizeKeyName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	switch trimmed {
	case "\u238b": // NameEscape "⎋"
		return "escape"
	case "\u2326": // NameDeleteForward "⌦"
		return "delete"
	case "\u232b": // NameDeleteBackward "⌫"
		return "backspace"
	case "\u21f1": // NameHome "⇱"
		return "home"
	case "\u21f2": // NameEnd "⇲"
		return "end"
	case "\u23ce", "\u2324": // NameReturn "⏎", NameEnter "⌤"
		return "enter"
	}

	lower := strings.ToLower(trimmed)
	switch lower {
	case "esc", "escape":
		return "escape"
	case "del", "delete", "deleteforward", "delete_forward":
		return "delete"
	case "backspace", "deletebackward", "delete_backward", "bksp":
		return "backspace"
	case "home":
		return "home"
	case "end":
		return "end"
	case "return", "enter":
		return "enter"
	case "shift", "lshift", "rshift", "shift_l", "shift_r":
		return "shift"
	default:
		return lower
	}
}

// isTextInputFocused reports whether any Inspector/Tree text editor or modal
// dialog with text input is active, preventing single-key shortcuts and
// Delete/Backspace from mutating 3D geometry while typing.
func (s *Shell) isTextInputFocused() bool {
	if s == nil {
		return false
	}
	return s.isInspectorOrTreeTextFocused() ||
		s.showCmdPalette ||
		s.showSaveAsModal ||
		s.showHardwareModal ||
		s.showQuitModal ||
		s.hasDialogModalOpen()
}

// blurActiveTextInput cancels and blurs any active Inspector numeric input or
// Feature Tree rename input.
func (s *Shell) blurActiveTextInput() bool {
	if s == nil {
		return false
	}
	inspectorTreeMu.Lock()
	st := inspectorTreeStates[s]
	inspectorTreeMu.Unlock()
	if st == nil {
		return false
	}
	st.mu.Lock()
	wasFocused := st.renameActive || st.numericFocused
	if wasFocused {
		st.renameActive = false
		st.renameDraft = ""
		st.numericFocused = false
		st.numericField = ""
		st.numericDraft = ""
	}
	st.mu.Unlock()
	if wasFocused {
		s.statusHint = "Input cancelled"
		s.syncInspectorAndTreeState()
	}
	return wasFocused
}

func (s *Shell) closeOpenOverlaysAndModals() bool {
	if s == nil {
		return false
	}
	if !s.showCtxMenu && s.activeTopMenu == "" && !s.showCmdPalette &&
		!s.showHardwareModal && !s.showQuitModal && !s.showSaveAsModal && !s.hasDialogModalOpen() {
		return false
	}
	s.showCtxMenu = false
	s.activeTopMenu = ""
	s.showCmdPalette = false
	s.showHardwareModal = false
	s.showQuitModal = false
	s.showSaveAsModal = false
	s.pendingQuitAfterSave = false
	s.closeDialogModals()
	return true
}

func (s *Shell) exitMeasureSectionOrIsolate() bool {
	if s == nil {
		return false
	}
	exited := false
	if s.activeTool == "measure" || (s.ctrl != nil && (s.ctrl.Viewport.RulerActive || s.ctrl.ActiveTool == "measure")) {
		if s.ctrl != nil {
			s.ctrl.Viewport.RulerActive = false
			s.ctrl.ClearMeasureTool()
			if s.ctrl.ActiveTool == "measure" {
				s.ctrl.ActiveTool = "select"
			}
			s.ctrl.SetRailTool("select")
			s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
		}
		if s.activeTool == "measure" {
			s.activeTool = "select"
		}
		s.statusHint = "Measure tool off"
		exited = true
	}
	if s.activeTool == "section" || (s.ctrl != nil && s.ctrl.SliceActive) {
		if s.ctrl != nil {
			s.ctrl.SliceActive = false
			s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
		}
		if s.activeTool == "section" {
			s.activeTool = "select"
		}
		s.statusHint = "Section cut off"
		exited = true
	}
	if s.ctrl != nil {
		if s.ctrl.IsFocusActive() {
			s.ctrl.UnfocusPart()
			s.statusHint = "Exited isolate mode"
			exited = true
		} else {
			ac, hwLayout := s.ctrl.ActiveAircraftForPhysics()
			skipComps, skipHW := s.ctrl.HiddenCompAndHardwareSets(ac, hwLayout)
			if len(skipComps) > 0 || len(skipHW) > 0 {
				s.ctrl.ResetFeatureVisibility()
				s.statusHint = "Restored hidden parts"
				exited = true
			}
		}
	}
	return exited
}

// handleEscape enforces the deterministic 7-step Escape priority chain:
//  1. Blur active text input
//  2. Close open modal / dropdown / right-click context menu
//  3. Cancel active gizmo drag (keeping selection)
//  4. Exit 2D Cross-Section Editor (CSE) (keeping selection)
//  5. Exit 3D Fuselage/Wing Shape Mode (keeping selection)
//  6. Exit active Measure / Section-Cut / Isolate mode
//  7. Reset tool to Select -> clear 3D selection on subsequent Esc
func (s *Shell) handleEscape(a *stk.App) {
	changed := false
	switch {
	case s.blurActiveTextInput():
		changed = true
	case s.closeOpenOverlaysAndModals():
		changed = true
	case s.vp != nil && s.vp.CancelGizmoDrag():
		s.statusHint = "Transform cancelled"
		changed = true
	case s.ctrl != nil && s.ctrl.ShowLoopEditor:
		s.ctrl.SetLoopEditorOpen(false)
		if s.vp != nil {
			s.vp.cancelShapeHandleDrag()
		}
		s.statusHint = "2D Cross-Section Editor closed"
		s.syncCSEAndShapeState()
		changed = true
	case s.ctrl != nil && (s.ctrl.FuselageHandlesVisible() || s.ctrl.WingHandlesVisible()):
		if s.vp != nil {
			s.vp.cancelShapeHandleDrag()
		}
		if s.ctrl.FuselageHandlesVisible() {
			s.ctrl.SetFuselageShapeMode(false)
		}
		if s.ctrl.WingHandlesVisible() {
			s.ctrl.SetWingShapeMode(false)
		}
		s.statusHint = "Exited 3D Shape Mode"
		s.syncCSEAndShapeState()
		changed = true
	case s.exitMeasureSectionOrIsolate():
		changed = true
	case s.activeTool != "" && s.activeTool != "select":
		s.activeTool = "select"
		if s.ctrl != nil {
			s.ctrl.SetGizmoTool("select")
		}
		s.statusHint = "Tool: Select"
		changed = true
	case s.ctrl != nil && s.ctrl.SelectionCount() > 0:
		s.ctrl.SetMultiSelection(nil, nil, false, true)
		s.statusHint = "Selection cleared"
		changed = true
	}
	if changed {
		s.syncState()
		if a != nil {
			a.Invalidate()
		}
	}
}

func (s *Shell) resetCameraShortcut() {
	if s == nil {
		return
	}
	if fn, ok := s.actions["ctx_reset_cam"]; ok && fn != nil {
		fn(stk.Event{Action: "ctx_reset_cam"})
		return
	}
	s.closePopups()
	if s.ctrl != nil {
		s.ctrl.Camera = camera.DefaultIso()
	}
	s.fitCamera()
	s.statusHint = "Camera reset"
}

func (s *Shell) handleKey(a *stk.App, ev stk.KeyEvent) {
	if s == nil {
		return
	}
	name := normalizeKeyName(ev.Name)
	if s.vp != nil {
		if name == "shift" {
			s.vp.setShiftHeld(ev.Pressed)
		} else {
			s.vp.setShiftHeld(ev.Modifiers.Contain(stk.ModShift))
		}
	}
	if !ev.Pressed {
		return
	}
	if s.ctrl != nil && s.ctrl.IsLockModalOpen() && name != "escape" {
		return
	}

	ctrlMod := ev.Modifiers.Contain(stk.ModCtrl) || ev.Modifiers.Contain(stk.ModCommand)
	altMod := ev.Modifiers.Contain(stk.ModAlt) || ev.Modifiers.Contain(stk.ModSuper)
	shiftMod := ev.Modifiers.Contain(stk.ModShift)

	switch name {
	case "escape":
		s.handleEscape(a)
		return
	case "k":
		if ctrlMod {
			s.OpenCmdPalette()
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
			return
		}
	case "o":
		if ctrlMod {
			s.triggerFileOpen()
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
			return
		}
	case "s":
		if ctrlMod {
			if shiftMod {
				s.triggerFileSaveAs()
			} else {
				s.saveProject(false)
			}
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
			return
		}
	case "z":
		if ctrlMod && s.ctrl != nil {
			if shiftMod {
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
			return
		}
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
			return
		}
	}

	// Strictly suppress single-key CAD shortcuts and Delete/Backspace while
	// Ctrl/Cmd/Alt/Super is held, a modal is open, or a text input is focused.
	if ctrlMod || altMod || s.isTextInputFocused() {
		return
	}

	switch name {
	case "home":
		s.resetCameraShortcut()
	case "f":
		if !shiftMod {
			s.fitCamera()
		}
	case "q":
		if !shiftMod && s.ctrl != nil {
			if s.ctrl.Viewport.LayoutMode == uiapp.ViewModeQuadCAD {
				s.viewLayoutIdx = 0
				s.ctrl.SetViewportLayoutMode(uiapp.ViewModeSingle)
			} else {
				s.viewLayoutIdx = 1
				s.ctrl.SetViewportLayoutMode(uiapp.ViewModeQuadCAD)
			}
		}
	case "x":
		if !shiftMod && s.ctrl != nil {
			s.ctrl.ToggleShadingMode(swrast.ShadingXRay)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "w":
		if !shiftMod && s.ctrl != nil {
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
		}
	case "g":
		if !shiftMod {
			s.activeTool = "move"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("move")
			}
			s.statusHint = "Tool: Move (G)"
		}
	case "r":
		if shiftMod {
			s.resetCameraShortcut()
		} else {
			s.activeTool = "rotate"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("rotate")
			}
			s.statusHint = "Tool: Rotate (R)"
		}
	case "s":
		if !shiftMod {
			s.activeTool = "scale"
			if s.ctrl != nil {
				s.ctrl.SetGizmoTool("scale")
			}
			s.statusHint = "Tool: Scale (S)"
		}
	case "1":
		if !shiftMod && s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetFront)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "2":
		if !shiftMod && s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetRight)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "3":
		if !shiftMod && s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetTop)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "7":
		if !shiftMod && s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetIso)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "delete", "backspace":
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
