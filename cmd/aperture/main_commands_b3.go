package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"weak"

	"github.com/NullPunktsystems/santokki/layout"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/workbench"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

const (
	prefKeyLeftExplorer   = "left_explorer"
	prefKeyLeftLoop       = "left_loop"
	prefKeyRightInspector = "right_inspector"
	prefKeyBottomDrawer   = "bottom_drawer"
	prefKeyUnitSystem     = "unit_system"
	maxRecentMenuEntries  = 5
)

type shellB3State struct {
	mu sync.Mutex

	designRightDockOpen    bool
	designRightDockInit    bool
	rightDockAutoCollapsed bool
	lastWorkspaceID        string

	prefsPath      string
	prefsLoaded    bool
	prefs          appbase.Preferences
	lastSavedDocks [4]int // explorer, loop, right, bottom
	savePending    bool
	saveInFlight   bool
	saveDone       chan struct{}
	pendingPath    string
	pendingPrefs   appbase.Preferences

	// Stage-2 hook for B5's Undo History popover button.
	undoHistoryOnClick func()
	undoHistoryIsOpen  func() bool
	undoHistoryPopover workbench.SlotFunc
}

var (
	shellB3Mu       sync.Mutex
	shellB3Registry = make(map[weak.Pointer[ideShell]]*shellB3State)
)

func cleanupShellB3State(wp weak.Pointer[ideShell]) {
	shellB3Mu.Lock()
	delete(shellB3Registry, wp)
	shellB3Mu.Unlock()
}

func (s *ideShell) b3State() *shellB3State {
	if s == nil {
		return nil
	}
	wp := weak.Make(s)
	shellB3Mu.Lock()
	st, ok := shellB3Registry[wp]
	if !ok {
		st = &shellB3State{
			designRightDockOpen: true,
			prefs:               appbase.DefaultPreferences(),
		}
		shellB3Registry[wp] = st
		runtime.AddCleanup(s, cleanupShellB3State, wp)
	}
	shellB3Mu.Unlock()
	return st
}

// SetUndoHistoryHook registers the Stage-2 Undo History toolbar trigger and popover slot.
func (s *ideShell) SetUndoHistoryHook(onClick func(), isOpen func() bool, popover workbench.SlotFunc) {
	st := s.b3State()
	if st == nil {
		return
	}
	st.mu.Lock()
	st.undoHistoryOnClick = onClick
	st.undoHistoryIsOpen = isOpen
	st.undoHistoryPopover = popover
	st.mu.Unlock()
}

func (s *ideShell) undoHistoryHeaderAction() (workbench.HeaderActionSpec, bool) {
	st := s.b3State()
	if st == nil {
		return workbench.HeaderActionSpec{}, false
	}
	st.mu.Lock()
	onClick := st.undoHistoryOnClick
	isOpen := st.undoHistoryIsOpen
	st.mu.Unlock()
	if onClick == nil {
		return workbench.HeaderActionSpec{}, false
	}
	return workbench.HeaderActionSpec{
		Priority: 1,
		Widget: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			active := isOpen != nil && isOpen()
			return components.Button(gtx, th, s.getClick("tb_undo_history"), "History", components.ButtonGhost, components.ButtonCompact, active, onClick)
		},
	}, true
}

func (s *ideShell) activeUndoHistoryPopover() workbench.SlotFunc {
	st := s.b3State()
	if st == nil {
		return nil
	}
	st.mu.Lock()
	isOpen := st.undoHistoryIsOpen
	pop := st.undoHistoryPopover
	st.mu.Unlock()
	if pop != nil && isOpen != nil && isOpen() {
		return pop
	}
	return nil
}

func isDesignWorkspaceID(wsID string) bool {
	switch strings.ToLower(strings.TrimSpace(wsID)) {
	case "", "design", "3d", "model", "studio", "render_studio":
		return true
	default:
		return false
	}
}

// onWorkspaceTabChanged auto-collapses the Right CAD Inspector on non-Design
// workspaces (Simulate, Flight, Optimize, Release) and restores it cleanly when
// returning to Design unless the user explicitly toggled it.
func (s *ideShell) onWorkspaceTabChanged(wsID string) {
	if s == nil || s.ctrl == nil {
		return
	}
	st := s.b3State()
	st.mu.Lock()
	defer st.mu.Unlock()

	norm := strings.ToLower(strings.TrimSpace(wsID))
	if !st.designRightDockInit {
		st.designRightDockOpen = s.ctrl.ShowRightDock
		st.designRightDockInit = true
	}
	if norm == st.lastWorkspaceID {
		return
	}
	wasDesign := isDesignWorkspaceID(st.lastWorkspaceID)
	nowDesign := isDesignWorkspaceID(norm)
	st.lastWorkspaceID = norm

	if wasDesign && !nowDesign {
		st.designRightDockOpen = s.ctrl.ShowRightDock
		if s.ctrl.ShowRightDock {
			s.ctrl.ShowRightDock = false
			st.rightDockAutoCollapsed = true
		}
	} else if !wasDesign && nowDesign {
		if st.rightDockAutoCollapsed {
			s.ctrl.ShowRightDock = st.designRightDockOpen
			st.rightDockAutoCollapsed = false
		}
	}
}

func (s *ideShell) onUserToggleRightDock() {
	if s == nil || s.ctrl == nil {
		return
	}
	s.ctrl.ShowRightDock = !s.ctrl.ShowRightDock
	st := s.b3State()
	st.mu.Lock()
	st.rightDockAutoCollapsed = false
	if isDesignWorkspaceID(st.lastWorkspaceID) {
		st.designRightDockOpen = s.ctrl.ShowRightDock
		st.designRightDockInit = true
	}
	st.mu.Unlock()
	s.ctrl.MarkDirty(uiapp.DirtyLayout)
}

func defaultPreferencesPath() string {
	if testing.Testing() {
		return ""
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(cfgDir) == "" {
		home, herr := os.UserHomeDir()
		if herr != nil || strings.TrimSpace(home) == "" {
			return ""
		}
		cfgDir = filepath.Join(home, ".config")
	}
	return filepath.Join(cfgDir, "aperture", "preferences.json")
}

// SetPreferencesPath sets the JSON file path used for appbase.Preferences persistence.
func (s *ideShell) SetPreferencesPath(path string) {
	st := s.b3State()
	if st == nil {
		return
	}
	st.mu.Lock()
	st.prefsPath = strings.TrimSpace(path)
	st.prefsLoaded = false
	st.mu.Unlock()
}

// LoadAndApplyPreferences loads appbase.Preferences from path (falling back to
// defaults on missing or corrupt files) and applies theme, units, dock widths,
// workspace mode, and recent files to the shell.
func (s *ideShell) LoadAndApplyPreferences(path string) appbase.Preferences {
	st := s.b3State()
	if st == nil {
		return appbase.DefaultPreferences()
	}
	clean := strings.TrimSpace(path)
	prefs, err := appbase.LoadPreferences(clean)
	if err != nil {
		prefs = appbase.DefaultPreferences()
	}
	st.mu.Lock()
	st.prefsPath = clean
	st.prefs = prefs
	st.prefsLoaded = true
	st.mu.Unlock()

	s.applyLoadedPreferences(prefs)
	return prefs
}

func (s *ideShell) ensurePreferencesLoaded() {
	st := s.b3State()
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.prefsLoaded {
		st.mu.Unlock()
		return
	}
	path := st.prefsPath
	if path == "" {
		path = defaultPreferencesPath()
		st.prefsPath = path
	}
	st.prefsLoaded = true
	st.mu.Unlock()
	if path == "" {
		return
	}
	s.LoadAndApplyPreferences(path)
}

func (s *ideShell) applyLoadedPreferences(prefs appbase.Preferences) {
	if s == nil {
		return
	}
	if s.th != nil {
		switch strings.ToLower(strings.TrimSpace(prefs.ThemeMode)) {
		case "light":
			if s.th.Dark {
				s.th.ToggleTheme()
			}
		case "dark":
			if !s.th.Dark {
				s.th.ToggleTheme()
			}
		}
		if rawUnit, ok := prefs.PanelWidths[prefKeyUnitSystem]; ok {
			u := units.UnitSystem(int(rawUnit))
			if u == units.SystemSI || u == units.SystemAviation || u == units.SystemImperial {
				s.th.Units = u
			}
		}
	}
	if s.ctrl != nil {
		switch strings.ToLower(strings.TrimSpace(prefs.WorkspaceMode)) {
		case "expert":
			s.ctrl.SetWorkspaceMode(uiapp.WorkspaceExpert)
		case "standard":
			s.ctrl.SetWorkspaceMode(uiapp.WorkspaceStandard)
		}
	}
	wb := s.ensureWorkbench()
	if w, ok := prefs.PanelWidths[prefKeyLeftExplorer]; ok && w >= 160 {
		s.explorerWidthDp = int(w)
		if !s.ctrl.ShowLoopEditor {
			wb.SetLeftWidthDp(s.explorerWidthDp)
		}
	}
	if w, ok := prefs.PanelWidths[prefKeyLeftLoop]; ok && w >= 160 {
		s.loopWidthDp = int(w)
		if s.ctrl != nil && s.ctrl.ShowLoopEditor {
			wb.SetLeftWidthDp(s.loopWidthDp)
		}
	}
	if w, ok := prefs.PanelWidths[prefKeyRightInspector]; ok && w >= 280 {
		wb.SetRightWidthDp(int(w))
	}
	if h, ok := prefs.PanelWidths[prefKeyBottomDrawer]; ok && h >= 120 {
		wb.SetBottomHeightDp(int(h))
	}
	st := s.b3State()
	st.mu.Lock()
	st.lastSavedDocks = [4]int{s.explorerWidthDp, s.loopWidthDp, wb.RightWidthDp(), wb.BottomHeightDp()}
	st.mu.Unlock()
}

// SavePreferencesNow atomically persists theme, unit system, dock widths,
// workspace mode, and recent project files via appbase.SavePreferences.
func (s *ideShell) SavePreferencesNow() error {
	s.FlushPreferencesAsync()
	path, prefs, ok := s.snapshotPreferencesLocked()
	if !ok {
		return nil
	}
	return appbase.SavePreferences(path, prefs)
}

// SavePreferencesAsync snapshots the current preferences and persists them off
// the UI goroutine, coalescing rapid toggles or dock drags so Light <-> Dark
// switching never blocks on disk fsync.
func (s *ideShell) SavePreferencesAsync() {
	path, prefs, ok := s.snapshotPreferencesLocked()
	if !ok {
		return
	}
	st := s.b3State()
	st.mu.Lock()
	st.pendingPath = path
	st.pendingPrefs = prefs
	st.savePending = true
	if st.saveInFlight {
		st.mu.Unlock()
		return
	}
	st.saveInFlight = true
	done := make(chan struct{})
	st.saveDone = done
	st.mu.Unlock()

	go func() {
		defer close(done)
		for {
			st.mu.Lock()
			if !st.savePending {
				st.saveInFlight = false
				st.mu.Unlock()
				return
			}
			p := st.pendingPath
			pr := st.pendingPrefs
			st.savePending = false
			st.mu.Unlock()
			_ = appbase.SavePreferences(p, pr)
		}
	}()
}

// FlushPreferencesAsync waits for any in-flight background preference write to complete.
func (s *ideShell) FlushPreferencesAsync() {
	st := s.b3State()
	if st == nil {
		return
	}
	for {
		st.mu.Lock()
		inFlight := st.saveInFlight
		done := st.saveDone
		st.mu.Unlock()
		if !inFlight || done == nil {
			return
		}
		<-done
	}
}

func (s *ideShell) snapshotPreferencesLocked() (string, appbase.Preferences, bool) {
	st := s.b3State()
	if st == nil {
		return "", appbase.Preferences{}, false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	path := st.prefsPath
	if path == "" {
		path = defaultPreferencesPath()
		st.prefsPath = path
	}
	if path == "" {
		return "", appbase.Preferences{}, false
	}
	prefs := st.prefs
	if prefs.PanelWidths == nil {
		prefs.PanelWidths = make(map[string]float32, 5)
	}
	if s.th != nil {
		if s.th.Dark {
			prefs.ThemeMode = "dark"
		} else {
			prefs.ThemeMode = "light"
		}
		prefs.PanelWidths[prefKeyUnitSystem] = float32(s.th.Units)
	}
	if s.ctrl != nil {
		if s.ctrl.IsExpertWorkspace() {
			prefs.WorkspaceMode = "expert"
		} else {
			prefs.WorkspaceMode = "standard"
		}
	}
	if s.explorerWidthDp > 0 {
		prefs.PanelWidths[prefKeyLeftExplorer] = float32(s.explorerWidthDp)
	}
	if s.loopWidthDp > 0 {
		prefs.PanelWidths[prefKeyLeftLoop] = float32(s.loopWidthDp)
	}
	if s.wb != nil {
		prefs.PanelWidths[prefKeyRightInspector] = float32(s.wb.RightWidthDp())
		prefs.PanelWidths[prefKeyBottomDrawer] = float32(s.wb.BottomHeightDp())
		st.lastSavedDocks = [4]int{s.explorerWidthDp, s.loopWidthDp, s.wb.RightWidthDp(), s.wb.BottomHeightDp()}
	}
	st.prefs = prefs
	// Deep-copy map/slice fields for safe off-thread persistence.
	snap := prefs
	snap.PanelWidths = make(map[string]float32, len(prefs.PanelWidths))
	for k, v := range prefs.PanelWidths {
		snap.PanelWidths[k] = v
	}
	if len(prefs.RecentFiles) > 0 {
		snap.RecentFiles = append([]string(nil), prefs.RecentFiles...)
	}
	return path, snap, true
}

func (s *ideShell) maybePersistDockWidths(wb *workbench.Shell) {
	st := s.b3State()
	if st == nil || wb == nil {
		return
	}
	cur := [4]int{s.explorerWidthDp, s.loopWidthDp, wb.RightWidthDp(), wb.BottomHeightDp()}
	st.mu.Lock()
	path := st.prefsPath
	changed := path != "" && st.prefsLoaded && cur != st.lastSavedDocks
	st.mu.Unlock()
	if changed {
		s.SavePreferencesAsync()
	}
}

// RecordRecentProject adds path to the persisted Open Recent list and saves preferences.
func (s *ideShell) RecordRecentProject(path string) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return
	}
	st := s.b3State()
	if st == nil {
		return
	}
	st.mu.Lock()
	st.prefs.AddRecent(clean)
	st.mu.Unlock()
	_ = s.SavePreferencesNow()
}

// RecentProjectPaths returns a copy of the persisted Open Recent project paths.
func (s *ideShell) RecentProjectPaths() []string {
	st := s.b3State()
	if st == nil {
		return nil
	}
	st.mu.Lock()
	out := append([]string(nil), st.prefs.RecentFiles...)
	st.mu.Unlock()
	return out
}

func (s *ideShell) augmentWorkbenchMenus(menus []workbench.MenuSpec) []workbench.MenuSpec {
	recent := s.RecentProjectPaths()
	for i := range menus {
		switch strings.ToLower(strings.TrimSpace(menus[i].Label)) {
		case "file":
			if len(recent) > 0 {
				items := make([]workbench.MenuItemSpec, 0, len(menus[i].Items)+len(recent)+2)
				inserted := false
				for _, it := range menus[i].Items {
					items = append(items, it)
					if !inserted && strings.HasPrefix(it.Label, "Open Project") {
						inserted = true
						items = append(items, workbench.MenuItemSpec{Separator: true})
						limit := min(len(recent), maxRecentMenuEntries)
						for r := 0; r < limit; r++ {
							p := recent[r]
							items = append(items, workbench.MenuItemSpec{
								Label:    "Open Recent: " + filepath.Base(p),
								Shortcut: fmt.Sprintf("#%d", r+1),
								OnClick: func() {
									s.dispatchCommand("open_recent:" + p)
								},
							})
						}
					}
				}
				menus[i].Items = items
			}
		case "edit":
			hasDup := false
			for _, it := range menus[i].Items {
				if strings.HasPrefix(strings.ToLower(it.Label), "duplicate") {
					hasDup = true
					break
				}
			}
			if !hasDup {
				items := make([]workbench.MenuItemSpec, 0, len(menus[i].Items)+2)
				inserted := false
				for _, it := range menus[i].Items {
					if !inserted && strings.Contains(strings.ToLower(it.Label), "delete") {
						inserted = true
						items = append(items,
							workbench.MenuItemSpec{
								Label:    "Duplicate",
								Shortcut: "Ctrl+D",
								OnClick: func() {
									s.dispatchCommand("duplicate_selected")
								},
							},
							workbench.MenuItemSpec{
								Label:    "Rename Selected",
								Shortcut: "F2",
								OnClick: func() {
									s.dispatchCommand("rename_selected")
								},
							},
						)
					}
					items = append(items, it)
				}
				menus[i].Items = items
			}
		}
	}
	return menus
}

func (s *ideShell) dispatchB3Command(cmdID string) bool {
	if strings.HasPrefix(cmdID, "open_recent:") {
		target := strings.TrimSpace(strings.TrimPrefix(cmdID, "open_recent:"))
		if target == "" {
			return true
		}
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and open recent project?", "Discard & Open", func() {
			if err := s.ctrl.OpenLocalProject(target, ""); err != nil {
				s.ctrl.LogConsole("FILE", "Open recent %s failed: %v", target, err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Open recent failed: %v", err), 5*time.Second)
				return
			}
			panels.SyncThreeViewFromBundle(s.ctrl)
			s.RecordRecentProject(target)
			s.ctrl.LogConsole("FILE", "Opened recent project %s", filepath.Base(target))
		})
		return true
	}
	switch cmdID {
	case "duplicate_selected":
		if !s.ctrl.DuplicateSelectedComponent() {
			s.ctrl.LogConsole("CAD", "Nothing selected to duplicate")
		}
		return true
	case "rename_selected":
		if s.featureTree != nil {
			if !s.ctrl.ShowLeftDock {
				s.ctrl.ShowLeftDock = true
				s.ctrl.ShowLoopEditor = false
			}
			s.featureTree.BeginRenameSelected()
		}
		return true
	case "toggle_isolate_selected":
		s.ctrl.IsolateSelected()
		return true
	case "toggle_lock_selected":
		if keyStr, lbl, ok := s.ctrl.FeatureKeyForSelection(); ok {
			s.ctrl.ToggleFeatureLocked(keyStr, lbl)
		}
		return true
	case "undo_history":
		st := s.b3State()
		st.mu.Lock()
		fn := st.undoHistoryOnClick
		st.mu.Unlock()
		if fn != nil {
			fn()
		}
		return true
	}
	return false
}
