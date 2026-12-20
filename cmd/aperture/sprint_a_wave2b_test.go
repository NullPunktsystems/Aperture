package main

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestOfflineFreeEvaluationStartupAndProGates(t *testing.T) {
	t.Cleanup(evalgate.Reset)

	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	ctrl.SetStartScreenOpen(true)

	th := theme.New()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	for _, st := range []license.Status{
		{Code: license.CodeNoLicense, Valid: false},
		{Code: license.CodeExpired, Valid: false, Payload: &license.Payload{Tier: license.TierTrialPro}},
	} {
		evalgate.Gate().SetStatus(st)
		modal := panels.NewLicenseModal()
		configureStartupLicenseGate(ctrl, modal, now)
		if !modal.IsModalOpen() {
			t.Fatalf("status %s: expected startup license modal open", st.Code)
		}

		// Render one frame to confirm modal lays out cleanly.
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Now:         now,
			Constraints: layout.Exact(image.Pt(1280, 800)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		if dims := modal.Layout(gtx, th, ctrl); dims.Size.X == 0 || dims.Size.Y == 0 {
			t.Fatalf("status %s: expected non-zero license modal layout", st.Code)
		}

		// Dismissing into Free Evaluation leaves Start Screen reachable while Pro gates stay locked.
		modal.Close()
		if modal.IsModalOpen() {
			t.Fatalf("status %s: expected modal closed after entering Free Evaluation", st.Code)
		}
		if !ctrl.IsStartScreenOpen() {
			t.Fatalf("status %s: expected Start Screen open after dismissing startup modal", st.Code)
		}
		if !isFreeEvalLicenseStatus(ctrl.LicenseStatus()) {
			t.Fatalf("status %s: expected Free Evaluation license status", st.Code)
		}
		if err := evalgate.CheckASMETDPExport(); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("status %s: expected TDP export gated with ErrLicenseRequired, got %v", st.Code, err)
		}
		if err := evalgate.CheckFeature(evalgate.FeatureCADExport); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("status %s: expected CAD export gated with ErrLicenseRequired, got %v", st.Code, err)
		}
	}
}

func TestPerFrameFocusProtects3DPartsAndRestoresOnUnmount(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	edPanel := &stubEditorPanel{mounted: true, requestFocus: true}
	s.registry["ide_propgrid"] = edPanel

	origSnap := s.ctrl.Store.Snapshot()
	if origSnap == nil || len(origSnap.Geometry.Fuselages) == 0 {
		t.Fatalf("expected default aircraft with at least one fuselage")
	}
	origFusCount := len(origSnap.Geometry.Fuselages)
	s.ctrl.SetSelection(1, "", false)

	// Frame 1: request focus on docked editor; Frame 2: confirm focus is tracked.
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 800)),
	}
	s.layoutWorkbench(gtx)
	s.handleGlobalKeys(gtx)
	router.Frame(&ops)

	ops.Reset()
	gtx.Ops = &ops
	s.layoutWorkbench(gtx)
	s.handleGlobalKeys(gtx)
	router.Frame(&ops)
	if !s.isTextInputFocused() {
		t.Fatalf("expected isTextInputFocused() == true while docked editor has focus")
	}

	// Backspace and Delete while focused must NOT delete the selected 3D fuselage.
	pumpShellKey(s, &router, key.NameDeleteBackward, 0)
	pumpShellKey(s, &router, key.NameDeleteForward, 0)
	if got := len(s.ctrl.Store.Snapshot().Geometry.Fuselages); got != origFusCount {
		t.Fatalf("focused editor deleted 3D fuselage: got %d, want %d", got, origFusCount)
	}

	// Unmounting the editor immediately clears focus on the very next frame and restores hotkeys.
	edPanel.mounted = false
	ops.Reset()
	gtx.Ops = &ops
	s.layoutWorkbench(gtx)
	s.handleGlobalKeys(gtx)
	router.Frame(&ops)
	if s.isTextInputFocused() {
		t.Fatalf("expected isTextInputFocused() == false immediately after editor unmount")
	}

	// Hotkey 'G' now activates move gizmo tool.
	pumpShellKey(s, &router, "G", 0)
	if s.ctrl.ActiveTool != "move" {
		t.Fatalf("expected G hotkey restored after unmount, ActiveTool=%q", s.ctrl.ActiveTool)
	}
}

func TestFileDialogsScratchSaveExportAndToasts(t *testing.T) {
	origOpen := pickOpenFile
	origSave := pickSaveFile
	t.Cleanup(func() {
		pickOpenFile = origOpen
		pickSaveFile = origSave
		evalgate.Reset()
	})

	s := newTestShell(t)
	tmpDir := t.TempDir()
	savedPath := filepath.Join(tmpDir, "scratch_test.aperture")

	// Scratch Ctrl+S (no ProjectPath) routes through Save As dialog.
	var saveCalls atomic.Int32
	pickSaveFile = func(_, _, _, _ string) (string, error) {
		saveCalls.Add(1)
		return savedPath, nil
	}
	if s.ctrl.HasProjectPath() {
		t.Fatalf("expected fresh test shell to have no ProjectPath")
	}
	s.ctrl.MarkUnsaved()
	s.dispatchCommand("save_project")
	waitUntil(t, 3*time.Second, func() bool {
		return s.ctrl.HasProjectPath() && !s.ctrl.Dirty() && len(s.ctrl.ActiveToasts()) > 0
	}, "scratch save_project to complete via Save As")
	if saveCalls.Load() != 1 {
		t.Fatalf("expected 1 Save As dialog call, got %d", saveCalls.Load())
	}
	if _, err := os.Stat(savedPath); err != nil {
		t.Fatalf("expected saved .aperture file at %s: %v", savedPath, err)
	}

	// Canceled Save As returns quietly without error toast.
	beforeToasts := len(s.ctrl.ActiveToasts())
	var cancelDone atomic.Bool
	pickSaveFile = func(_, _, _, _ string) (string, error) {
		defer cancelDone.Store(true)
		return "", filedialog.ErrCanceled
	}
	s.dispatchCommand("save_project_as")
	waitUntil(t, 2*time.Second, cancelDone.Load, "canceled save_project_as")
	time.Sleep(30 * time.Millisecond)
	if len(s.ctrl.ActiveToasts()) != beforeToasts {
		t.Fatalf("canceled Save As should not push a toast")
	}

	// Open Project via pickOpenFile loads saved file and pushes toast.
	pickOpenFile = func(_, _, _ string) (string, error) {
		return savedPath, nil
	}
	s.dispatchCommand("open_project")
	waitUntil(t, 3*time.Second, func() bool {
		for _, toast := range s.ctrl.ActiveToasts() {
			if toast.Severity == appbase.ToastSuccess {
				return true
			}
		}
		return false
	}, "open_project success toast")

	// Export license check blocks BEFORE opening save dialog in Free Evaluation mode.
	evalgate.Gate().SetStatus(license.Status{Code: license.CodeNoLicense, Valid: false})
	var exportDialogCalls atomic.Int32
	pickSaveFile = func(_, _, _, _ string) (string, error) {
		exportDialogCalls.Add(1)
		return filepath.Join(tmpDir, "blocked.stl"), nil
	}
	s.dispatchCommand("export_stl")
	time.Sleep(50 * time.Millisecond)
	if exportDialogCalls.Load() != 0 {
		t.Fatalf("unlicensed export_stl must not open save dialog, got %d calls", exportDialogCalls.Load())
	}

	// Render toast overlay and verify non-zero layout dimensions.
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Now:         time.Now(),
		Constraints: layout.Exact(image.Pt(1280, 800)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
	if dims := s.layoutToastOverlay(gtx); dims.Size.X == 0 || dims.Size.Y == 0 {
		t.Fatalf("expected non-zero toast overlay dimensions when toasts are active")
	}
}

func TestUnsavedChangesConfirmModalGuards(t *testing.T) {
	origOpen := pickOpenFile
	t.Cleanup(func() {
		pickOpenFile = origOpen
	})

	s := newTestShell(t)
	var router input.Router

	// Dirty state triggers ConfirmModal on new_blank, preset switch, open_project, and window close.
	s.ctrl.MarkUnsaved()
	if !s.ctrl.Dirty() {
		t.Fatalf("expected controller Dirty() == true after MarkUnsaved()")
	}

	origRef := s.ctrl.ActiveRefID
	var openCalls atomic.Int32
	pickOpenFile = func(_, _, _ string) (string, error) {
		openCalls.Add(1)
		return "", filedialog.ErrCanceled
	}

	// 1. new_blank opens confirmation modal instead of discarding immediately.
	s.dispatchCommand("new_blank")
	if s.pendingConfirm == nil || !s.IsModalOpen() {
		t.Fatalf("expected ConfirmModal open on dirty new_blank")
	}
	if s.ctrl.ActiveRefID != origRef {
		t.Fatalf("expected ActiveRefID unchanged before confirm")
	}
	// Pressing Esc cancels ConfirmModal and preserves dirty edits.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.pendingConfirm != nil {
		t.Fatalf("expected Esc to cancel ConfirmModal")
	}
	if !s.ctrl.Dirty() || s.ctrl.ActiveRefID != origRef {
		t.Fatalf("expected canceling ConfirmModal to preserve dirty state and active model")
	}

	// 2. New blank canvas opens confirmation modal when dirty; confirming proceeds.
	s.dispatchCommand("new_blank")
	if s.pendingConfirm == nil {
		t.Fatalf("expected ConfirmModal open on dirty new_blank")
	}
	proceed := s.pendingConfirm.proceed
	s.pendingConfirm = nil
	proceed()
	s.ctrl.WaitAsyncWorkers()
	if s.ctrl.ActiveRefID != "blank" {
		t.Fatalf("expected confirming new_blank to load blank, got %q", s.ctrl.ActiveRefID)
	}
	if s.ctrl.Dirty() {
		t.Fatalf("expected creating blank aircraft to reset Dirty() == false")
	}

	// 3. open_project opens confirmation modal when dirty and does not invoke picker until confirmed.
	s.ctrl.MarkUnsaved()
	s.dispatchCommand("open_project")
	if s.pendingConfirm == nil {
		t.Fatalf("expected ConfirmModal open on dirty open_project")
	}
	if openCalls.Load() != 0 {
		t.Fatalf("expected pickOpenFile not called before confirming")
	}
	s.pendingConfirm = nil

	// 4. requestWindowClose opens confirmation modal when dirty; confirming invokes close callback.
	var closed atomic.Bool
	s.onWindowClose = func() { closed.Store(true) }
	s.requestWindowClose()
	if s.pendingConfirm == nil {
		t.Fatalf("expected ConfirmModal open on dirty requestWindowClose")
	}
	if closed.Load() {
		t.Fatalf("expected window not closed before confirm")
	}
	closeProceed := s.pendingConfirm.proceed
	s.pendingConfirm = nil
	closeProceed()
	if !closed.Load() || !s.forceClosing {
		t.Fatalf("expected confirming requestWindowClose to invoke close and set forceClosing")
	}
}

func TestOpenEncryptedProjectQueuesUnlockOnUIThread(t *testing.T) {
	origOpen := pickOpenFile
	t.Cleanup(func() {
		pickOpenFile = origOpen
	})

	s := newTestShell(t)
	tmpDir := t.TempDir()
	encPath := filepath.Join(tmpDir, "secret_vault.aperture")
	if err := s.ctrl.CreateNewProjectLocal("Secret Vault", "ref1_c172", encPath, true, "top-secret-passphrase"); err != nil {
		t.Fatalf("CreateNewProjectLocal encrypted: %v", err)
	}
	s.ctrl.SetStartScreenOpen(false)

	var pickerReturned atomic.Bool
	pickOpenFile = func(_, _, _ string) (string, error) {
		defer pickerReturned.Store(true)
		return encPath, nil
	}

	s.dispatchCommand("open_project")

	// Pump startScreen.Layout concurrently on the UI goroutine while the background
	// goroutine opens the encrypted vault and queues pendingUnlock.
	var ops op.Ops
	deadline := time.Now().Add(3 * time.Second)
	applied := false
	for time.Now().Before(deadline) {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Now:         time.Now(),
			Constraints: layout.Exact(image.Pt(1280, 800)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		s.pendingMu.Lock()
		hadPending := s.pendingUnlock != nil
		s.pendingMu.Unlock()
		s.applyPendingUnlockTarget()
		s.startScreen.Layout(gtx, s.th, s.ctrl)
		if hadPending {
			applied = true
		}
		if applied && pickerReturned.Load() && s.ctrl.IsStartScreenOpen() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !applied {
		t.Fatalf("expected encrypted open_project to queue pendingUnlock for UI-goroutine drain")
	}
	if !s.ctrl.IsStartScreenOpen() {
		t.Fatalf("expected Start Screen open for encrypted vault unlock")
	}
	s.pendingMu.Lock()
	remaining := s.pendingUnlock
	s.pendingMu.Unlock()
	if remaining != nil {
		t.Fatalf("expected pendingUnlock drained on UI goroutine, still %+v", remaining)
	}
}

