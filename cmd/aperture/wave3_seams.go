package main

import (
	"runtime"
	"sync"
	"weak"

	"gioui.org/layout"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/workbench"
)

type shellWave3State struct {
	mu      sync.Mutex
	undoPop *panels.UndoHistoryPopover
	tplPop  *panels.TemplatesPopover
}

var (
	shellW3Mu  sync.Mutex
	shellW3Map = make(map[weak.Pointer[ideShell]]*shellWave3State)
)

func (s *ideShell) wave3State() *shellWave3State {
	if s == nil {
		return nil
	}
	wp := weak.Make(s)
	shellW3Mu.Lock()
	st, ok := shellW3Map[wp]
	if !ok {
		st = &shellWave3State{
			undoPop: panels.NewUndoHistoryPopover(s.ctrl),
			tplPop:  panels.NewTemplatesPopover(),
		}
		shellW3Map[wp] = st
		runtime.AddCleanup(s, func(w weak.Pointer[ideShell]) {
			shellW3Mu.Lock()
			delete(shellW3Map, w)
			shellW3Mu.Unlock()
		}, wp)
	}
	shellW3Mu.Unlock()
	return st
}

// initWave3Seams wires all Stage-2 cross-blob seams onto ideShell:
// - B3 <-> B5: UndoHistoryPopover hook + periodic autosave + crash-recovery detection
// - B2 <-> B4: ThrustPointCAD 3D point-handle registration on ViewportPanel
// - B6 <-> B2/B3: TemplatesPopover toggle hooks for + Part and LoopEditorPanel
func (s *ideShell) initWave3Seams() {
	if s == nil || s.ctrl == nil {
		return
	}
	st := s.wave3State()
	st.mu.Lock()
	undoPop := st.undoPop
	tplPop := st.tplPop
	st.mu.Unlock()

	s.SetUndoHistoryHook(
		func() {
			undoPop.Toggle()
			s.ctrl.MarkDirty(uiapp.DirtyLayout)
		},
		undoPop.IsOpen,
		func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return undoPop.Layout(gtx, th)
		},
	)

	if vp, ok := s.registry["viewport"].(*panels.ViewportPanel); ok && vp != nil {
		panels.RegisterWave3ViewportSeams(vp)
		panels.SetAddPartTemplateCallback(vp, func() {
			tplPop.Toggle(uiapp.TemplateKindAll)
			s.ctrl.MarkDirty(uiapp.DirtyLayout)
		})
	}
	if lp, ok := s.registry["loop_editor"].(*panels.LoopEditorPanel); ok && lp != nil {
		panels.SetLoopEditorTemplateCallback(lp, func() {
			tplPop.Toggle(uiapp.TemplateKindCSEProfile)
			s.ctrl.MarkDirty(uiapp.DirtyLayout)
		})
	}

	s.ctrl.DetectCrashRecovery(s.ctrl.ProjectPath)
	s.ctrl.StartAutosave(0)
}

func (s *ideShell) activeTemplatesPopover() workbench.SlotFunc {
	if s == nil || s.ctrl == nil {
		return nil
	}
	st := s.wave3State()
	if st == nil || st.tplPop == nil || !st.tplPop.IsOpen() {
		return nil
	}
	tplPop := st.tplPop
	return func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
		return tplPop.Layout(gtx, th, s.ctrl)
	}
}
