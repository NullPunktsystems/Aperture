package stkui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
)

const testSeligDatSample = `UAV NACA-LIKE TEST
 1.000000  0.001260
 0.750000  0.042000
 0.500000  0.076000
 0.250000  0.088000
 0.100000  0.062000
 0.025000  0.031000
 0.000000  0.000000
 0.025000 -0.015000
 0.100000 -0.023000
 0.250000 -0.022000
 0.500000 -0.016000
 0.750000 -0.008000
 1.000000 -0.001260
`

func init() {
	// Default native OS pickers to ErrUnavailable under go test so no test
	// blocks on an OS GUI dialog; tests that exercise picker flows swap these
	// seams via withMockFilePickers.
	pickOpenFileFn = func(string, string, string) (string, error) {
		return "", filedialog.ErrUnavailable
	}
	pickSaveFileFn = func(string, string, string, string) (string, error) {
		return "", filedialog.ErrUnavailable
	}
}

func withMockFilePickers(
	t *testing.T,
	openFn func(title, filterLabel, pattern string) (string, error),
	saveFn func(title, defaultName, filterLabel, pattern string) (string, error),
) {
	t.Helper()
	prevOpen := pickOpenFileFn
	prevSave := pickSaveFileFn
	pickOpenFileFn = openFn
	pickSaveFileFn = saveFn
	t.Cleanup(func() {
		pickOpenFileFn = prevOpen
		pickSaveFileFn = prevSave
	})
}

func TestWave21ExportProGateBlocksBeforePickerAndAllowsRef1C172(t *testing.T) {
	evalgate.EnforceInTests(true)
	t.Cleanup(evalgate.Reset)

	ctrl, sh := newHeadlessTestShell(t)
	tmpDir := t.TempDir()

	pickerCalls := 0
	var nextSavePath string
	withMockFilePickers(t,
		func(string, string, string) (string, error) { return "", filedialog.ErrCanceled },
		func(title, defaultName, filterLabel, pattern string) (string, error) {
			pickerCalls++
			if nextSavePath != "" {
				return nextSavePath, nil
			}
			return filepath.Join(tmpDir, defaultName), nil
		},
	)

	// 1. Custom UAV model (blank + fuselage + wing) must be blocked by evalgate
	// BEFORE pickSaveFileFn is ever called, across STEP, DXF, STL, and 3MF.
	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	ctrl.AddFuselagePrimitive()
	ctrl.AddNeutralWingPrimitive()

	for _, act := range []string{"export_step", "export_dxf", "export_stl", "export_3mf"} {
		sh.actions[act](stk.Event{Action: act})
		sh.syncState()
		if pickerCalls != 0 {
			t.Fatalf("%s invoked save picker (%d calls) despite evalgate Pro-gate rejection", act, pickerCalls)
		}
		vis, level, msg := sh.statusToastSnapshot()
		if !vis || level != "warn" || strings.TrimSpace(msg) == "" {
			t.Fatalf("%s expected visible warn toast on Pro-gate rejection, got vis=%v level=%q msg=%q", act, vis, level, msg)
		}
		if show, _ := sh.proj.State()["showToast"].(bool); !show {
			t.Fatalf("%s expected st[showToast]=true after syncState", act)
		}
	}

	// 2. Unmodified Ref1C172 passes Free-Eval for STEP and 1:1 DXF.
	if err := ctrl.LoadReferenceAircraft("c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(c172): %v", err)
	}
	stepOut := filepath.Join(tmpDir, "c172_free_eval.step")
	nextSavePath = stepOut
	sh.actions["export_step"](stk.Event{Action: "export_step"})
	sh.syncState()
	if pickerCalls != 1 {
		t.Fatalf("expected pickerCalls=1 for Ref1C172 STEP export, got %d", pickerCalls)
	}
	if info, err := os.Stat(stepOut); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty STEP export at %s: err=%v", stepOut, err)
	}
	if vis, level, _ := sh.statusToastSnapshot(); !vis || level != "ok" {
		t.Fatalf("expected ok toast after Ref1C172 STEP export, got vis=%v level=%q", vis, level)
	}

	dxfOut := filepath.Join(tmpDir, "c172_free_eval.dxf")
	nextSavePath = dxfOut
	sh.actions["export_dxf"](stk.Event{Action: "export_dxf"})
	sh.syncState()
	if pickerCalls != 2 {
		t.Fatalf("expected pickerCalls=2 for Ref1C172 DXF export, got %d", pickerCalls)
	}
	if info, err := os.Stat(dxfOut); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty DXF export at %s: err=%v", dxfOut, err)
	}
	if vis, level, _ := sh.statusToastSnapshot(); !vis || level != "ok" {
		t.Fatalf("expected ok toast after Ref1C172 DXF export, got vis=%v level=%q", vis, level)
	}

	// 3. STL and 3MF remain Pro-gated even on Ref1C172 (picker must NOT be called).
	for _, act := range []string{"export_stl", "export_3mf"} {
		sh.actions[act](stk.Event{Action: act})
		if pickerCalls != 2 {
			t.Fatalf("%s on Ref1C172 called save picker (calls=%d, want 2)", act, pickerCalls)
		}
		if vis, level, _ := sh.statusToastSnapshot(); !vis || level != "warn" {
			t.Fatalf("%s on Ref1C172 expected warn toast, got vis=%v level=%q", act, vis, level)
		}
	}
}

func TestWave21UnsavedChangesModalGatesNewOpenLoadRefAndQuit(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	tmpDir := t.TempDir()

	// Create a saved baseline project on disk to open later.
	savedPath := filepath.Join(tmpDir, "saved_baseline.aperture")
	if _, err := ctrl.SaveActiveProjectAs(t.Context(), savedPath); err != nil {
		t.Fatalf("SaveActiveProjectAs: %v", err)
	}

	openCalls := 0
	saveCalls := 0
	saveTarget := filepath.Join(tmpDir, "unsaved_commit.aperture")
	withMockFilePickers(t,
		func(string, string, string) (string, error) {
			openCalls++
			return savedPath, nil
		},
		func(string, string, string, string) (string, error) {
			saveCalls++
			return saveTarget, nil
		},
	)

	dirtySpan := float32(180)
	makeDirty := func() {
		if len(ctrl.Store.Snapshot().Geometry.Wings) == 0 {
			sh.actions["tools_add_wing"](stk.Event{Action: "tools_add_wing"})
		} else {
			dirtySpan += 10
			sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: dirtySpan})
		}
		if !ctrl.Dirty() {
			t.Fatal("expected controller Dirty() == true")
		}
	}

	// 1. Gate New (`file_new_blank`) -> Cancel preserves dirty model; Discard resets to blank.
	makeDirty()
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	if !sh.isUnsavedModalOpen() {
		t.Fatal("expected file_new_blank when dirty to open unsaved-changes modal")
	}
	if len(ctrl.Store.Snapshot().Geometry.Wings) == 0 {
		t.Fatal("file_new_blank must not reset model before user confirms")
	}
	sh.actions["confirm_unsaved_cancel"](stk.Event{Action: "confirm_unsaved_cancel"})
	if sh.isUnsavedModalOpen() || !ctrl.Dirty() {
		t.Fatal("confirm_unsaved_cancel must close modal and preserve dirty state")
	}

	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.actions["confirm_unsaved_discard"](stk.Event{Action: "confirm_unsaved_discard"})
	if sh.isUnsavedModalOpen() {
		t.Fatal("expected confirm_unsaved_discard to close modal")
	}
	if len(ctrl.Store.Snapshot().Geometry.Wings) != 0 {
		t.Fatalf("expected blank aircraft after discard, got %d wings", len(ctrl.Store.Snapshot().Geometry.Wings))
	}

	// 2. Gate Open (`file_open`) -> blocks picker until Discard, then opens savedPath.
	ctrl.AddNeutralWingPrimitive()
	if !ctrl.Dirty() {
		t.Fatal("expected dirty after AddNeutralWingPrimitive")
	}
	sh.actions["file_open"](stk.Event{Action: "file_open"})
	if !sh.isUnsavedModalOpen() || openCalls != 0 {
		t.Fatalf("expected file_open when dirty to gate picker (modal=%v openCalls=%d)", sh.isUnsavedModalOpen(), openCalls)
	}
	sh.actions["confirm_unsaved_discard"](stk.Event{Action: "confirm_unsaved_discard"})
	if openCalls != 1 {
		t.Fatalf("expected open picker to run once after discard, got %d", openCalls)
	}
	if ctrl.ProjectPath != savedPath {
		t.Fatalf("expected ProjectPath=%q after open, got %q", savedPath, ctrl.ProjectPath)
	}

	// 3. Gate New Blank (`file_new_blank`) -> Save & Continue saves first then resets to blank.
	ctrl.ProjectPath = ""
	makeDirty()
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	if !sh.isUnsavedModalOpen() {
		t.Fatal("expected file_new_blank when dirty to open unsaved-changes modal")
	}
	sh.actions["confirm_unsaved_save"](stk.Event{Action: "confirm_unsaved_save"})
	if saveCalls != 1 {
		t.Fatalf("expected Save As picker called once on confirm_unsaved_save, got %d", saveCalls)
	}
	if _, err := os.Stat(saveTarget); err != nil {
		t.Fatalf("expected saved file %s: %v", saveTarget, err)
	}
	if ctrl.ActiveRefID != "blank" {
		t.Fatalf("expected blank loaded after Save & Continue, got %q", ctrl.ActiveRefID)
	}

	// 4. Gate Quit (`file_quit`) -> Save & Quit persists and sets forceQuit.
	ctrl.ProjectPath = saveTarget
	makeDirty()
	sh.actions["file_quit"](stk.Event{Action: "file_quit"})
	sh.syncState()
	if !sh.isUnsavedModalOpen() || sh.forceQuit {
		t.Fatalf("expected file_quit when dirty to open modal without quitting (modal=%v forceQuit=%v)", sh.isUnsavedModalOpen(), sh.forceQuit)
	}
	if lbl, _ := sh.proj.State()["unsavedSaveLabel"].(string); lbl != "Save & Quit" {
		t.Fatalf("expected unsavedSaveLabel='Save & Quit', got %q", lbl)
	}
	sh.actions["confirm_unsaved_save"](stk.Event{Action: "confirm_unsaved_save"})
	if !sh.forceQuit || ctrl.Dirty() {
		t.Fatalf("expected confirm_unsaved_save on quit to save and quit (forceQuit=%v dirty=%v)", sh.forceQuit, ctrl.Dirty())
	}
}

func TestWave21ExportIOErrorAndCancelToastFeedback(t *testing.T) {
	_, sh := newHeadlessTestShell(t)
	tmpDir := t.TempDir()

	// Cancel returns info toast.
	withMockFilePickers(t,
		func(string, string, string) (string, error) { return "", filedialog.ErrCanceled },
		func(string, string, string, string) (string, error) { return "", filedialog.ErrCanceled },
	)
	sh.actions["export_step"](stk.Event{Action: "export_step"})
	if vis, level, _ := sh.statusToastSnapshot(); !vis || level != "info" {
		t.Fatalf("expected info toast on cancel, got vis=%v level=%q", vis, level)
	}

	// I/O write error (parent path is a regular file) returns error toast.
	blockerFile := filepath.Join(tmpDir, "not_a_dir")
	if err := os.WriteFile(blockerFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker file: %v", err)
	}
	badOut := filepath.Join(blockerFile, "out.step")
	withMockFilePickers(t,
		func(string, string, string) (string, error) { return "", filedialog.ErrCanceled },
		func(string, string, string, string) (string, error) { return badOut, nil },
	)
	sh.actions["export_step"](stk.Event{Action: "export_step"})
	if vis, level, msg := sh.statusToastSnapshot(); !vis || level != "error" || !strings.Contains(strings.ToLower(msg), "failed") {
		t.Fatalf("expected error toast on I/O failure, got vis=%v level=%q msg=%q", vis, level, msg)
	}

	// Dismiss hides toast cleanly.
	sh.actions["dismiss_toast"](stk.Event{Action: "dismiss_toast"})
	if vis, _, _ := sh.statusToastSnapshot(); vis {
		t.Fatal("expected dismiss_toast to hide toast")
	}
}

func TestWave21SeligDatImportDialogAndShortcutsRoundTrip(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	tmpDir := t.TempDir()

	datPath := filepath.Join(tmpDir, "uav_airfoil.dat")
	if err := os.WriteFile(datPath, []byte(testSeligDatSample), 0o600); err != nil {
		t.Fatalf("write .dat: %v", err)
	}
	savePath := filepath.Join(tmpDir, "uav_selig.aperture")

	openTarget := datPath
	withMockFilePickers(t,
		func(string, string, string) (string, error) { return openTarget, nil },
		func(string, string, string, string) (string, error) { return savePath, nil },
	)

	// 1. Import Selig .dat via action + native picker seam.
	sh.actions["wing_import_selig_dat"](stk.Event{Action: "wing_import_selig_dat"})
	if vis, level, _ := sh.statusToastSnapshot(); !vis || level != "ok" {
		t.Fatalf("expected ok toast after wing_import_selig_dat, got vis=%v level=%q", vis, level)
	}
	if err := os.Remove(datPath); err != nil {
		t.Fatalf("remove source .dat: %v", err)
	}

	// 2. Save As via Ctrl+Shift+S shortcut.
	sh.App().InjectKey(stk.KeyEvent{Name: "S", Pressed: true, Modifiers: stk.ModCtrl | stk.ModShift})
	sh.App().StepFrame(1440, 900, 1.0)
	if ctrl.Dirty() {
		t.Fatal("expected Ctrl+Shift+S to save and clear Dirty()")
	}
	if _, err := os.Stat(savePath); err != nil {
		t.Fatalf("expected saved .aperture at %s: %v", savePath, err)
	}

	// 3. New Blank, then Open via Ctrl+O shortcut.
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	if len(ctrl.Store.Snapshot().Geometry.Wings) != 0 {
		t.Fatalf("expected 0 wings after blank reset, got %d", len(ctrl.Store.Snapshot().Geometry.Wings))
	}
	openTarget = savePath
	sh.App().InjectKey(stk.KeyEvent{Name: "O", Pressed: true, Modifiers: stk.ModCtrl})
	sh.App().StepFrame(1440, 900, 1.0)

	reloaded := ctrl.Store.Snapshot()
	if len(reloaded.Geometry.Wings) == 0 {
		t.Fatal("expected wings after Ctrl+O reload")
	}
	spec := reloaded.Geometry.Wings[0].Sections[0].Airfoil
	if spec.Type != "selig" || !strings.Contains(spec.FileRef, "\n") {
		t.Fatalf("expected inline selig airfoil after reload, got %+v", spec)
	}
	if sec, err := airfoil.FromSpec(spec, 41); err != nil || len(sec.Points) < 11 {
		t.Fatalf("airfoil.FromSpec failed after reload: sec=%v err=%v", sec, err)
	}
}

func TestWave21CancelledSaveAsClearsStalePendingAction(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	tmpDir := t.TempDir()

	// Make model dirty with no ProjectPath yet.
	ctrl.ProjectPath = ""
	sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: float32(150)})
	if !ctrl.Dirty() {
		t.Fatal("expected dirty model")
	}
	origWings := len(ctrl.Store.Snapshot().Geometry.Wings)

	// 1. Trigger file_new_blank -> opens unsaved modal with pendingNewBlank.
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	if !sh.isUnsavedModalOpen() {
		t.Fatal("expected unsaved modal to open for dirty file_new_blank")
	}

	// 2. Click Save & Continue, then cancel the Save As picker -> must clear pendingNewBlank.
	cancelPicker := true
	savePath := filepath.Join(tmpDir, "after_cancel.aperture")
	withMockFilePickers(t,
		func(string, string, string) (string, error) { return "", filedialog.ErrCanceled },
		func(string, string, string, string) (string, error) {
			if cancelPicker {
				return "", filedialog.ErrCanceled
			}
			return savePath, nil
		},
	)
	sh.actions["confirm_unsaved_save"](stk.Event{Action: "confirm_unsaved_save"})
	if len(ctrl.Store.Snapshot().Geometry.Wings) != origWings {
		t.Fatal("cancelled Save As must not wipe the active aircraft")
	}

	// 3. Subsequent normal File -> Save As must save the aircraft and NOT fire stale pendingNewBlank!
	cancelPicker = false
	sh.actions["file_save_as"](stk.Event{Action: "file_save_as"})
	if _, err := os.Stat(savePath); err != nil {
		t.Fatalf("expected normal Save As to write %s: %v", savePath, err)
	}
	if gotWings := len(ctrl.Store.Snapshot().Geometry.Wings); gotWings != origWings {
		t.Fatalf("stale pendingNewBlank fired during later normal Save As (wings=%d, want %d)", gotWings, origWings)
	}
}
