package stkui

import (
	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
)

// CoreLoopFocus reports whether the shell is in core-loop focus mode
// (Viewport + Feature Tree + Inspector + Basic Primitives only).
func (s *Shell) CoreLoopFocus() bool {
	if s == nil {
		return false
	}
	return s.coreLoopFocus
}

// SetCoreLoopFocus enables or disables core-loop focus mode without
// removing any ported studio screens or breaking existing actions.
func (s *Shell) SetCoreLoopFocus(enabled bool) {
	if s == nil {
		return
	}
	s.coreLoopFocus = enabled
	if enabled {
		s.showProjectHub = false
		s.workspaceIdx = 0
		s.inspectorTab = 0
		s.closePopups()
		s.showHardwareModal = false
		s.applyWorkspaceSideEffects(0)
		if s.ctrl != nil {
			if !s.ctrl.ShowLoopEditor {
				s.ctrl.ShowLeftDock = true
			}
			s.ctrl.ShowRightDock = true
			s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
		}
		s.asyncHintMu.Lock()
		s.pendingHint = "Core-Loop Focus Mode"
		s.hasPendingHint = true
		s.asyncHintMu.Unlock()
	} else {
		s.asyncHintMu.Lock()
		s.pendingHint = "Full Workspace Mode"
		s.hasPendingHint = true
		s.asyncHintMu.Unlock()
	}
	s.syncState()
	if s.app != nil {
		s.app.Invalidate()
	}
}

func (s *Shell) registerCoreLoopFocusActions(a stk.Actions) {
	toggle := func(stk.Event) {
		s.closePopups()
		s.SetCoreLoopFocus(!s.coreLoopFocus)
	}
	a["toggleCoreLoopFocus"] = toggle
	a["toggle_core_loop_focus"] = toggle
}

func (s *Shell) syncCoreLoopFocusState(st map[string]any) {
	if st == nil {
		return
	}
	focused := s.coreLoopFocus
	st["coreLoopFocus"] = focused
	st["showStudioSwitcher"] = !focused
	st["showExtendedTools"] = !focused
	if focused {
		st["coreLoopFocusLabel"] = "Exit Core-Loop Focus"
		st["isDesign"] = true
		st["isStudio"] = false
		st["isSimulate"] = false
		st["isFlight"] = false
		st["isOptimize"] = false
		st["isRelease"] = false
		st["isProjectHub"] = false
	} else {
		st["coreLoopFocusLabel"] = "Core-Loop Focus Mode"
	}
}
