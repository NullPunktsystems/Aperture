package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
)

func TestControllerAppbaseHistoryToastsAndPrefs(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}

	hist := ctrl.EditHistory()
	hist.Push("rev-2", "Sweep Wing +2 deg", "")
	if !hist.CanUndo() || hist.UndoLabel() != "Sweep Wing +2 deg" {
		t.Fatalf("expected undoable history entry, canUndo=%v label=%q", hist.CanUndo(), hist.UndoLabel())
	}
	if prev, ok := hist.Undo(); !ok || prev != "initial" {
		t.Fatalf("Undo = (%q, %v), want (initial, true)", prev, ok)
	}
	if next, ok := hist.Redo(); !ok || next != "rev-2" {
		t.Fatalf("Redo = (%q, %v), want (rev-2, true)", next, ok)
	}

	id := ctrl.PushToast(appbase.ToastInfo, "Saved airframe snapshot", 5*time.Second)
	if id == 0 || len(ctrl.ActiveToasts()) != 1 {
		t.Fatalf("expected 1 active toast, got id=%d active=%d", id, len(ctrl.ActiveToasts()))
	}
	ctrl.ToastQueue().Dismiss(id)
	if len(ctrl.ActiveToasts()) != 0 {
		t.Fatalf("expected 0 active toasts after dismiss")
	}

	prefsPath := filepath.Join(t.TempDir(), "prefs.json")
	p := appbase.DefaultPreferences()
	p.ThemeMode = "light"
	p.AddRecent("/tmp/demo.aperture")
	if err := SaveUserPreferences(prefsPath, p); err != nil {
		t.Fatalf("SaveUserPreferences: %v", err)
	}
	loaded, err := LoadUserPreferences(prefsPath)
	if err != nil || loaded.ThemeMode != "light" || len(loaded.RecentFiles) != 1 {
		t.Fatalf("LoadUserPreferences = (%+v, %v)", loaded, err)
	}
}
