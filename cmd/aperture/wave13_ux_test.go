package main

import (
	"image"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

func TestCtrl1To6MapsAllSixWorkspacesIncludingStudio(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	cases := []struct {
		keyName key.Name
		wantTab string
	}{
		{"1", "design"},
		{"2", "studio"},
		{"3", "aero"},
		{"4", "flight"},
		{"5", "optimize"},
		{"6", "blueprints"},
	}
	for _, tc := range cases {
		pumpShellKey(s, &router, tc.keyName, key.ModShortcut)
		got := s.activeLeafTabID()
		if got != tc.wantTab {
			t.Fatalf("Ctrl+%s: activeLeafTabID() = %q, want %q", tc.keyName, got, tc.wantTab)
		}
	}
}

func TestFocusedInputAllowsGlobalCommandShortcutsAndBlocksSingleKeys(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	edPanel := &stubEditorPanel{mounted: true, requestFocus: true}
	s.registry["ide_propgrid"] = edPanel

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
	if !s.isTextInputFocused() {
		t.Fatalf("expected text input to hold keyboard focus")
	}

	// Single-key hotkeys (e.g. G for move tool, M for measure) must remain blocked.
	s.ctrl.SetRailTool("select")
	pumpShellKey(s, &router, "G", 0)
	if s.ctrl.ActiveTool != "select" {
		t.Fatalf("single-key G fired while text input focused: ActiveTool=%q", s.ctrl.ActiveTool)
	}
	pumpShellKey(s, &router, "M", 0)
	if s.ctrl.Viewport.RulerActive {
		t.Fatalf("single-key M fired while text input focused")
	}

	// Global command shortcut Ctrl+K must open command palette even while text input has focus.
	pumpShellKey(s, &router, "K", key.ModShortcut)
	if !s.ctrl.IsCmdPaletteOpen() {
		t.Fatalf("Ctrl+K failed to open command palette while text input focused")
	}
	s.cmdPalette.Close()

	// Re-focus text input and verify F5 triggers solve_now.
	edPanel.requestFocus = true
	ops.Reset()
	gtx.Ops = &ops
	s.layoutWorkbench(gtx)
	s.handleGlobalKeys(gtx)
	router.Frame(&ops)
	if !s.isTextInputFocused() {
		t.Fatalf("expected text input re-focused")
	}
	pumpShellKey(s, &router, key.NameF5, 0)
	// F5 dispatches solve_now without panicking and without changing ActiveTool.
	if s.ctrl.ActiveTool != "select" {
		t.Fatalf("F5 altered ActiveTool unexpectedly: %q", s.ctrl.ActiveTool)
	}
}

func TestEnterpriseModalBlocksSingleKeyHotkeys(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	s.openEnterpriseModal("enterprise_reviews", "ENTERPRISE REVIEWS")
	if !s.isEnterpriseModalOpen() {
		t.Fatalf("expected enterprise modal to be open")
	}

	s.ctrl.SetRailTool("select")
	pumpShellKey(s, &router, "G", 0)
	if s.ctrl.ActiveTool != "select" {
		t.Fatalf("single-key G fired while enterpriseModal was open: ActiveTool=%q", s.ctrl.ActiveTool)
	}
	pumpShellKey(s, &router, "M", 0)
	if s.ctrl.Viewport.RulerActive {
		t.Fatalf("single-key M fired while enterpriseModal was open")
	}
	s.closeEnterpriseModal()
}

func TestShortcutsModalParityWithWiredShortcuts(t *testing.T) {
	s := newTestShell(t)

	byShortcut := make(map[string]string, len(s.appManifest.Commands))
	for _, cmd := range s.appManifest.Commands {
		if cmd.Shortcut != "" {
			byShortcut[cmd.Shortcut] = cmd.ID
		}
	}

	required := map[string]string{
		"Ctrl+1":       "view_3d",
		"Ctrl+2":       "view_studio",
		"Ctrl+3":       "view_aero",
		"Ctrl+4":       "view_fly",
		"Ctrl+5":       "view_optimize",
		"Ctrl+6":       "view_blueprint",
		"Ctrl+S":       "save_project",
		"Ctrl+Shift+S": "save_project_as",
		"Ctrl+O":       "open_project",
		"Ctrl+K":       "open_cmd_palette",
		"Ctrl+Q":       "quit",
		"Ctrl+I":       "toggle_intent_bar",
		"F5":           "solve_now",
		"?":            "show_shortcuts",
		"Tab":          "toggle_loop_editor",
		"B":            "toggle_mirror_symmetry",
		"E":            "extrude_selected",
		"Ctrl+D":       "duplicate_selected",
		"F2":           "rename_selected",
		"Del":          "delete_selected",
	}
	for sc, wantID := range required {
		gotID, ok := byShortcut[sc]
		if !ok {
			t.Errorf("Shortcuts Modal manifest missing wired shortcut %q (expected %q)", sc, wantID)
			continue
		}
		if gotID != wantID {
			t.Errorf("Shortcuts Modal shortcut %q mapped to %q, want %q", sc, gotID, wantID)
		}
	}
}

func TestStatusBarActionsAndSolverErrorIndicator(t *testing.T) {
	s := newTestShell(t)

	// 1. Clicking buildability status opens Problems drawer.
	items := s.buildWorkbenchStatusItems()
	if len(items) < 3 {
		t.Fatalf("expected 3 status bar items, got %d", len(items))
	}
	if items[0].OnClick == nil {
		t.Fatalf("expected buildability status item to have OnClick handler")
	}
	items[0].OnClick()
	exp, tab := s.ctrl.BottomDrawerState()
	if !exp || tab != uiapp.DrawerTabProblems {
		t.Fatalf("expected buildability click to open Problems drawer, got expanded=%v tab=%v", exp, tab)
	}

	// 2. Clicking units/sync pill cycles Units (NOT License modal).
	startUnits := s.th.Units
	if items[2].OnClick == nil {
		t.Fatalf("expected units/sync status item to have OnClick handler")
	}
	items[2].OnClick()
	if s.th.Units == startUnits {
		t.Fatalf("expected clicking units/sync status item to cycle th.Units from %v", startUnits)
	}
	if s.licenseModal != nil && s.licenseModal.IsOpen() {
		t.Fatalf("clicking units/sync status item must NOT open License modal")
	}
	// Cycle full loop SI -> Aviation -> Imperial -> SI.
	s.th.Units = units.SystemSI
	s.buildWorkbenchStatusItems()[2].OnClick()
	if s.th.Units != units.SystemAviation {
		t.Fatalf("expected SI -> Aviation, got %v", s.th.Units)
	}
	s.buildWorkbenchStatusItems()[2].OnClick()
	if s.th.Units != units.SystemImperial {
		t.Fatalf("expected Aviation -> Imperial, got %v", s.th.Units)
	}
	s.buildWorkbenchStatusItems()[2].OnClick()
	if s.th.Units != units.SystemSI {
		t.Fatalf("expected Imperial -> SI, got %v", s.th.Units)
	}

	// 3. Solver error surfaces in status bar instead of "Synced".
	s.ctrl.SetSolverDiagnosticsForTest("VLM failed", "", "")
	errItems := s.buildWorkbenchStatusItems()
	if strings.Contains(errItems[2].Label, "Synced") {
		t.Fatalf("status bar must not show Synced when solver has errors: %q", errItems[2].Label)
	}
	if !strings.Contains(errItems[2].Label, "Solver Error") || errItems[2].Tone != components.ToneCritical {
		t.Fatalf("expected Solver Error with ToneCritical, got label=%q tone=%v", errItems[2].Label, errItems[2].Tone)
	}
}
