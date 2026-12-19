package main

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

func TestWave3B3_CtrlDDuplicateAndEditMenu(t *testing.T) {
	s := newTestShell(t)
	if err := s.ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	s.ctrl.AddFuselagePrimitive()
	s.ctrl.SetSelection(1, "", true)

	// Verify Edit -> Duplicate menu entry is present.
	menus := s.buildWorkbenchMenus()
	foundDup := false
	for _, m := range menus {
		if strings.EqualFold(m.Label, "Edit") {
			for _, it := range m.Items {
				if it.Label == "Duplicate" && it.Shortcut == "Ctrl+D" {
					foundDup = true
					break
				}
			}
		}
	}
	if !foundDup {
		t.Fatalf("expected Edit -> Duplicate (Ctrl+D) menu item")
	}

	// Send Ctrl+D via router and verify fuselage is duplicated.
	var router input.Router
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	router.Queue(key.Event{Name: "D", Modifiers: key.ModShortcut, State: key.Press})
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now.Add(16*time.Millisecond))

	if got := len(s.ctrl.Store.Snapshot().Geometry.Fuselages); got != 2 {
		t.Fatalf("fuselages after Ctrl+D = %d, want 2", got)
	}
}

func TestWave3B3_F2InlineRenameSuppressesHotkeys(t *testing.T) {
	s := newTestShell(t)
	if err := s.ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	s.ctrl.AddFuselagePrimitive()
	s.ctrl.SetSelection(1, "", true)

	var router input.Router
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)

	// Press F2 -> opens Feature Tree and enters inline rename.
	router.Queue(key.Event{Name: key.NameF2, State: key.Press})
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now.Add(16*time.Millisecond))
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now.Add(32*time.Millisecond))

	if !s.ctrl.ShowLeftDock || !s.featureTree.IsRenaming() {
		t.Fatalf("expected F2 to open Feature Tree and start inline rename")
	}
	if !s.isTextInputFocused() {
		t.Fatalf("expected isTextInputFocused() == true during Feature Tree rename")
	}

	// Pressing Delete while renaming must NOT delete the fuselage.
	router.Queue(key.Event{Name: key.NameDeleteForward, State: key.Press})
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now.Add(48*time.Millisecond))
	if got := len(s.ctrl.Store.Snapshot().Geometry.Fuselages); got != 1 {
		t.Fatalf("Delete during rename must not delete fuselage, got %d", got)
	}

	// Esc cancels rename cleanly.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now.Add(64*time.Millisecond))
	if s.featureTree.IsRenaming() {
		t.Fatalf("expected Esc to cancel inline rename")
	}
}

func TestWave3B3_RightInspectorAutoCollapseAndNarrowFeatureTree(t *testing.T) {
	s := newTestShell(t)
	wb := s.ensureWorkbench()
	var router input.Router
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	// Start on Design with Right Inspector open.
	s.ctrl.ShowRightDock = true
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	if !s.ctrl.ShowRightDock {
		t.Fatalf("expected Right Inspector open on Design")
	}

	// #29: Switching to Simulate / Flight / Optimize / Release auto-collapses Right Inspector.
	for _, tab := range []string{"simulate", "flight", "optimize", "release"} {
		s.setDocTabByID(tab)
		renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
		if s.ctrl.ShowRightDock {
			t.Fatalf("tab %q: expected Right Inspector auto-collapsed", tab)
		}
	}

	// Returning to Design restores Right Inspector cleanly.
	s.setDocTabByID("design")
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	if !s.ctrl.ShowRightDock {
		t.Fatalf("expected Right Inspector restored on return to Design")
	}

	// Explicit user toggle on Simulate overrides auto-collapse.
	s.setDocTabByID("simulate")
	s.dispatchCommand("toggle_right_dock")
	if !s.ctrl.ShowRightDock {
		t.Fatalf("expected explicit user toggle to open Right Inspector on Simulate")
	}

	// #30: Left Feature Tree dock toggle works cleanly below 1080dp window width.
	s.setDocTabByID("design")
	for _, width := range []int{960, 800} {
		s.ctrl.ShowLeftDock = false
		renderShellFrameAt(s, &router, image.Pt(width, 640), now)
		if !wb.LastMetrics().LeftDock.Empty() {
			t.Fatalf("w=%d: expected closed LeftDock to be empty", width)
		}
		s.dispatchCommand("toggle_left_dock")
		renderShellFrameAt(s, &router, image.Pt(width, 640), now)
		if !s.ctrl.ShowLeftDock || wb.LastMetrics().LeftDock.Dx() <= 0 {
			t.Fatalf("w=%d: expected Left Feature Tree dock to open below 1080dp, open=%v rect=%v",
				width, s.ctrl.ShowLeftDock, wb.LastMetrics().LeftDock)
		}
		s.dispatchCommand("toggle_left_dock")
		renderShellFrameAt(s, &router, image.Pt(width, 640), now)
		if s.ctrl.ShowLeftDock || !wb.LastMetrics().LeftDock.Empty() {
			t.Fatalf("w=%d: expected Left Feature Tree dock to close cleanly", width)
		}
	}
}

func TestWave3B3_PreferencesPersistenceAndUndoHistoryHook(t *testing.T) {
	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "preferences.json")

	// Graceful fallback on missing file.
	s1 := newTestShell(t)
	s1.LoadAndApplyPreferences(prefsPath)

	// Mutate theme, units, dock widths, and Open Recent, then persist.
	s1.dispatchCommand("theme_light")
	s1.dispatchCommand("units_aviation")
	wb1 := s1.ensureWorkbench()
	s1.explorerWidthDp = 268
	wb1.SetRightWidthDp(336)
	s1.RecordRecentProject(filepath.Join(dir, "nara_x1.aperture"))
	if err := s1.SavePreferencesNow(); err != nil {
		t.Fatalf("SavePreferencesNow: %v", err)
	}

	// Reload into a fresh shell and verify full round-trip.
	s2 := newTestShell(t)
	s2.LoadAndApplyPreferences(prefsPath)
	if s2.th.Dark {
		t.Fatalf("expected persisted light theme, got dark")
	}
	if s2.th.Units != units.SystemAviation {
		t.Fatalf("expected persisted Aviation units, got %v", s2.th.Units)
	}
	if s2.explorerWidthDp != 268 {
		t.Fatalf("expected persisted explorerWidthDp 268, got %d", s2.explorerWidthDp)
	}
	if s2.ensureWorkbench().RightWidthDp() != 336 {
		t.Fatalf("expected persisted RightWidthDp 336, got %d", s2.ensureWorkbench().RightWidthDp())
	}
	recent := s2.RecentProjectPaths()
	if len(recent) != 1 || filepath.Base(recent[0]) != "nara_x1.aperture" {
		t.Fatalf("expected persisted recent file, got %v", recent)
	}

	// Verify File menu includes Open Recent entry.
	foundRecent := false
	for _, m := range s2.buildWorkbenchMenus() {
		if strings.EqualFold(m.Label, "File") {
			for _, it := range m.Items {
				if strings.Contains(it.Label, "Open Recent: nara_x1.aperture") {
					foundRecent = true
				}
			}
		}
	}
	if !foundRecent {
		t.Fatalf("expected File -> Open Recent entry in menus")
	}

	// Graceful fallback on corrupt JSON file.
	corruptPath := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(corruptPath, []byte("{bad-json"), 0o600); err != nil {
		t.Fatalf("write corrupt prefs: %v", err)
	}
	s3 := newTestShell(t)
	p := s3.LoadAndApplyPreferences(corruptPath)
	if p.ThemeMode == "" {
		t.Fatalf("expected DefaultPreferences fallback on corrupt JSON")
	}

	// Stage-2 Undo History hook exposes History header action cleanly.
	clicked := false
	open := false
	s3.SetUndoHistoryHook(
		func() { clicked = true; open = !open },
		func() bool { return open },
		func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return components.Card(gtx, th, "HISTORY", func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(200, 80)}
			})
		},
	)
	s3.dispatchCommand("undo_history")
	if !clicked || !open {
		t.Fatalf("expected undo_history command to invoke registered Stage-2 hook")
	}
}
