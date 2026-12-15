package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
)

func TestCreateNewProjectLocalRefusesOverwriteFileAndSymlink(t *testing.T) {
	dir := t.TempDir()
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	origName := ctrl.ProjectName
	origPath := ctrl.ProjectPath
	origRef := ctrl.ActiveRefID

	// 1. Existing regular file must be refused without mutating disk or controller state.
	existingPath := filepath.Join(dir, "existing.aperture")
	sentinel := []byte("SENTINEL_DO_NOT_OVERWRITE")
	if err := os.WriteFile(existingPath, sentinel, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	err = ctrl.CreateNewProjectLocal("Existing", "blank", existingPath, false, "")
	if err == nil {
		t.Fatalf("expected error refusing overwrite of existing file, got nil")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("unexpected error text: %v", err)
	}
	gotBytes, err := os.ReadFile(existingPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(gotBytes) != string(sentinel) {
		t.Fatalf("existing file was mutated: got %q, want %q", string(gotBytes), string(sentinel))
	}
	if ctrl.ProjectName != origName || ctrl.ProjectPath != origPath || ctrl.ActiveRefID != origRef {
		t.Fatalf("controller state mutated on refused overwrite: name=%q path=%q ref=%q",
			ctrl.ProjectName, ctrl.ProjectPath, ctrl.ActiveRefID)
	}

	// 2. Existing symlink (even dangling) must be refused via os.Lstat.
	linkPath := filepath.Join(dir, "symlinked.aperture")
	if err := os.Symlink(filepath.Join(dir, "nonexistent-target.aperture"), linkPath); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	err = ctrl.CreateNewProjectLocal("Symlinked", "blank", linkPath, false, "")
	if err == nil {
		t.Fatalf("expected error refusing overwrite of existing symlink, got nil")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("unexpected symlink error text: %v", err)
	}

	// 3. Fresh path succeeds, clears undo/redo, and marks clean (Dirty() == false).
	freshPath := filepath.Join(dir, "fresh-airframe.aperture")
	if err := ctrl.CreateNewProjectLocal("Fresh Airframe", "blank", freshPath, false, ""); err != nil {
		t.Fatalf("CreateNewProjectLocal fresh path: %v", err)
	}
	if ctrl.Dirty() {
		t.Errorf("expected Dirty() == false immediately after CreateNewProjectLocal")
	}
	if !ctrl.HasProjectPath() {
		t.Errorf("expected HasProjectPath() == true after CreateNewProjectLocal")
	}
}

func TestDirtyTrackingUndoRedoAndApplyProjectBundleReset(t *testing.T) {
	dir := t.TempDir()
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	if ctrl.Dirty() {
		t.Fatalf("fresh controller should not be dirty")
	}
	if ctrl.HasProjectPath() {
		t.Fatalf("fresh controller should not have project path")
	}

	editCmd := func(label string, name string) model.Command {
		return &model.FuncCommand{
			Desc: label,
			DoFn: func(m *model.AircraftModel) error {
				m.Meta.Name = name
				return nil
			},
		}
	}

	// Edit 1 sets Dirty() == true.
	if err := ctrl.CommitEditInteractive(editCmd("rename 1", "Alpha-1")); err != nil {
		t.Fatalf("CommitEditInteractive 1: %v", err)
	}
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after edit 1")
	}

	// SaveActiveProjectAs appends .aperture, sets HasProjectPath, clears Dirty(), and pushes toast.
	saveTarget := filepath.Join(dir, "alpha-save")
	savedPath, err := ctrl.SaveActiveProjectAs(context.Background(), saveTarget)
	if err != nil {
		t.Fatalf("SaveActiveProjectAs: %v", err)
	}
	if !strings.HasSuffix(savedPath, ".aperture") {
		t.Fatalf("expected .aperture suffix, got %q", savedPath)
	}
	if !ctrl.HasProjectPath() {
		t.Fatalf("expected HasProjectPath() == true after SaveActiveProjectAs")
	}
	if ctrl.Dirty() {
		t.Fatalf("expected Dirty() == false after SaveActiveProjectAs")
	}
	toasts := ctrl.ActiveToasts()
	if len(toasts) == 0 {
		t.Fatalf("expected success toast after SaveActiveProjectAs")
	}
	ctrl.DismissToast(toasts[0].ID)
	if len(ctrl.ActiveToasts()) != 0 {
		t.Fatalf("expected toast dismissed after DismissToast")
	}

	// Edit 2 sets Dirty() == true; Undo back to saved revision clears Dirty(); Redo sets Dirty() == true.
	if err := ctrl.CommitEditInteractive(editCmd("rename 2", "Alpha-2")); err != nil {
		t.Fatalf("CommitEditInteractive 2: %v", err)
	}
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after edit 2")
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if ctrl.Dirty() {
		t.Fatalf("expected Dirty() == false after undoing back to saved revision")
	}
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after redoing past saved revision")
	}

	// MarkUnsaved sets Dirty() == true; MarkSaved clears it.
	ctrl.MarkSaved()
	if ctrl.Dirty() {
		t.Fatalf("expected Dirty() == false after MarkSaved")
	}
	ctrl.MarkUnsaved()
	if !ctrl.Dirty() {
		t.Fatalf("expected Dirty() == true after MarkUnsaved")
	}

	// ApplyProjectBundle resets undoStack, redoStack, editHistory, and Dirty().
	bundle := ctrl.BuildProjectBundle()
	if err := ctrl.ApplyProjectBundle(bundle, savedPath, "", 0, false, nil); err != nil {
		t.Fatalf("ApplyProjectBundle: %v", err)
	}
	ctrl.mu.RLock()
	uLen, rLen := len(ctrl.undoStack), len(ctrl.redoStack)
	ctrl.mu.RUnlock()
	if uLen != 0 || rLen != 0 {
		t.Fatalf("ApplyProjectBundle left stale undo/redo: undo=%d redo=%d", uLen, rLen)
	}
	if ctrl.Dirty() {
		t.Fatalf("expected Dirty() == false after ApplyProjectBundle")
	}
}

func TestExportFormatToPathCheckExportLicenseAndFocusBridge(t *testing.T) {
	dir := t.TempDir()
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft: %v", err)
	}

	// Focus helper delegates to components.AnyTextInputFocused.
	components.ResetTextInputFocus()
	if ctrl.TextInputFocused() || ctrl.IsTextInputFocused() {
		t.Fatalf("expected TextInputFocused() == false after ResetTextInputFocus")
	}

	// DefaultProjectSaveName produces a valid .aperture slug.
	if got := ctrl.DefaultProjectSaveName(); !strings.HasSuffix(got, ".aperture") || len(got) <= len(".aperture") {
		t.Fatalf("unexpected DefaultProjectSaveName: %q", got)
	}

	// ExportSpec covers all supported formats and rejects unknown ones.
	for _, fmtID := range []string{"tdp", "tdp_zip", "pdf", "step", "dxf", "iges", "gltf", "3mf", "stl"} {
		defName, label, pat, err := ctrl.ExportSpec(fmtID)
		if err != nil || defName == "" || label == "" || pat == "" {
			t.Fatalf("ExportSpec(%q) = (%q, %q, %q, %v)", fmtID, defName, label, pat, err)
		}
	}
	if _, _, _, err := ctrl.ExportSpec("bogus"); err == nil {
		t.Fatalf("expected error for unsupported export format")
	}

	// CheckExportLicense respects evalgate FreeEval restrictions.
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	evalgate.EnforceInTests(true)
	if err := ctrl.CheckExportLicense("tdp_zip"); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired for tdp_zip in FreeEval, got %v", err)
	}
	if err := ctrl.CheckExportLicense("stl"); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired for stl in FreeEval, got %v", err)
	}

	// Unlock evalgate and verify ExportFormatToPath writes to caller-provided path and pushes toast.
	evalgate.Reset()
	if _, err := ctrl.ExportFormatToPath("stl", "   "); err == nil {
		t.Fatalf("expected error for empty export path")
	}
	stlOut := filepath.Join(dir, "custom_windtunnel.stl")
	gotPath, err := ctrl.ExportFormatToPath("stl", stlOut)
	if err != nil {
		t.Fatalf("ExportFormatToPath(stl): %v", err)
	}
	if gotPath != stlOut {
		t.Fatalf("ExportFormatToPath returned %q, want %q", gotPath, stlOut)
	}
	fi, err := os.Stat(stlOut)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("expected non-empty exported STL at %s: err=%v", stlOut, err)
	}
	ctrl.mu.RLock()
	lastExported := ctrl.LiveBlueprint.LastExported
	ctrl.mu.RUnlock()
	if lastExported != stlOut {
		t.Fatalf("LastExported = %q, want %q", lastExported, stlOut)
	}
	foundToast := false
	for _, toast := range ctrl.ActiveToasts() {
		if toast.Severity == appbase.ToastSuccess && strings.Contains(toast.Message, "STL") {
			foundToast = true
			break
		}
	}
	if !foundToast {
		t.Fatalf("expected ToastSuccess for STL export, got %+v", ctrl.ActiveToasts())
	}
}
