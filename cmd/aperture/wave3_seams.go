package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"weak"

	"github.com/NullPunktsystems/santokki/layout"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/workbench"
)

type shellWave3State struct {
	mu            sync.Mutex
	undoPop       *panels.UndoHistoryPopover
	tplPop        *panels.TemplatesPopover
	recoveryModal components.ConfirmModal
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
// - B2 <-> B5: Pre-autosave 3-view bundle sync hook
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

	s.ctrl.SetPreAutosaveHook(func() {
		_ = panels.SyncThreeViewToBundle(s.ctrl)
	})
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

func (s *ideShell) dismissWave3Popovers() bool {
	if s == nil {
		return false
	}
	st := s.wave3State()
	if st == nil {
		return false
	}
	dismissed := false
	if st.tplPop != nil && st.tplPop.IsOpen() {
		st.tplPop.Close()
		dismissed = true
	}
	if st.undoPop != nil && st.undoPop.IsOpen() {
		st.undoPop.Close()
		dismissed = true
	}
	return dismissed
}

func (s *ideShell) activeCrashRecoveryModal() workbench.SlotFunc {
	if s == nil || s.ctrl == nil || !s.ctrl.HasCrashRecovery() {
		return nil
	}
	return s.layoutCrashRecoveryModal
}

func (s *ideShell) layoutCrashRecoveryModal(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if s == nil || s.ctrl == nil || th == nil {
		return layout.Dimensions{}
	}
	st := s.wave3State()
	recName := filepath.Base(s.ctrl.CrashRecoveryPath())
	if recName == "" || recName == "." {
		recName = "autosave"
	}

	msg := fmt.Sprintf("An autosave recovery snapshot (%s) was found from an unexpected exit. Restore it or discard it to continue.", recName)
	dims, action := st.recoveryModal.Layout(gtx, th, components.ConfirmModalOpts{
		HeaderTitle:  "CRASH RECOVERY",
		BadgeLabel:   "AUTOSAVE",
		BadgeTone:    components.ToneCaution,
		Title:        "Recover Unsaved Session",
		Body:         msg,
		ConfirmLabel: "Recover",
		CancelLabel:  "Discard",
		Destructive:  false,
		WidthDp:      460,
	})
	switch action {
	case components.ConfirmModalConfirmed:
		if err := s.ctrl.RecoverAutosave(); err != nil {
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Recovery failed: %v", err), 5*time.Second)
		} else {
			panels.SyncThreeViewFromBundle(s.ctrl)
			s.ctrl.PushToast(appbase.ToastSuccess, "Recovered autosaved project", 4*time.Second)
		}
		s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtySceneGeom)
	case components.ConfirmModalCanceled:
		if err := s.ctrl.DiscardAutosave(); err != nil {
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Discard failed: %v", err), 5*time.Second)
		} else {
			s.ctrl.PushToast(appbase.ToastInfo, "Discarded autosave snapshot", 3*time.Second)
		}
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
	}
	return dims
}
