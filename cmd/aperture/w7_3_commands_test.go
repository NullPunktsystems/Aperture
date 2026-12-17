package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

func TestW7_3_AddNoseconeDispatch(t *testing.T) {
	s := newTestShell(t)
	if err := s.ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	before := len(s.ctrl.Store.Snapshot().Geometry.Fuselages)
	s.dispatchCommand("add_nosecone")
	after := len(s.ctrl.Store.Snapshot().Geometry.Fuselages)
	if after != before+1 {
		t.Fatalf("add_nosecone expected +1 fuselage, before=%d after=%d", before, after)
	}
}

func TestW7_3_ManifestCommandsZeroDeadAndExposeIsolateLock(t *testing.T) {
	// Collect all command IDs handled in cmd/aperture/*.go switch statements.
	handled := make(map[string]bool)
	caseRe := regexp.MustCompile(`case\s+([^:]+):`)
	strRe := regexp.MustCompile(`"([a-zA-Z0-9_:-]+)"`)
	goFiles, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("Glob(*.go): %v", err)
	}
	for _, f := range goFiles {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", f, err)
		}
		for _, m := range caseRe.FindAllStringSubmatch(string(raw), -1) {
			for _, sm := range strRe.FindAllStringSubmatch(m[1], -1) {
				handled[sm[1]] = true
			}
		}
	}

	manifestDirs := []string{
		filepath.Join("..", "..", "internal", "ui", "manifest"),
		filepath.Join("..", "..", "internal", "ui", "manifest", "commercial"),
	}
	for _, dir := range manifestDirs {
		// commands.json
		var cmds []struct {
			ID string `json:"id"`
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "commands.json")); err == nil {
			if err := json.Unmarshal(raw, &cmds); err != nil {
				t.Fatalf("unmarshal %s/commands.json: %v", dir, err)
			}
			for _, c := range cmds {
				if c.ID != "" && !strings.HasPrefix(c.ID, "appmesh:") && !handled[c.ID] {
					t.Errorf("dead command %q in %s/commands.json", c.ID, dir)
				}
			}
		}
		// menus.json
		var menus []struct {
			Items []struct {
				CommandID string `json:"command_id"`
			} `json:"items"`
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "menus.json")); err == nil {
			if err := json.Unmarshal(raw, &menus); err != nil {
				t.Fatalf("unmarshal %s/menus.json: %v", dir, err)
			}
			for _, m := range menus {
				for _, it := range m.Items {
					if it.CommandID != "" && !strings.HasPrefix(it.CommandID, "appmesh:") && !handled[it.CommandID] {
						t.Errorf("dead menu command %q in %s/menus.json", it.CommandID, dir)
					}
				}
			}
		}
		// workspaces.json
		var wsList []struct {
			CommandID string `json:"command_id"`
			SubTabs   []struct {
				ID        string `json:"id"`
				CommandID string `json:"command_id"`
			} `json:"sub_tabs"`
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "workspaces.json")); err == nil {
			if err := json.Unmarshal(raw, &wsList); err != nil {
				t.Fatalf("unmarshal %s/workspaces.json: %v", dir, err)
			}
			for _, ws := range wsList {
				if ws.CommandID == "view_clean" {
					t.Errorf("found dead view_clean in %s/workspaces.json", dir)
				}
				if ws.CommandID != "" && !handled[ws.CommandID] {
					t.Errorf("dead workspace command %q in %s/workspaces.json", ws.CommandID, dir)
				}
				for _, st := range ws.SubTabs {
					if st.CommandID == "view_clean" {
						t.Errorf("found dead view_clean in %s/workspaces.json sub_tab %q", dir, st.ID)
					}
					if st.CommandID != "" && !handled[st.CommandID] {
						t.Errorf("dead workspace sub_tab command %q in %s/workspaces.json", st.CommandID, dir)
					}
				}
			}
		}
		// tool_rail.json, exports.json, parts.json
		var rail []struct {
			CommandID string `json:"command_id"`
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "tool_rail.json")); err == nil {
			if err := json.Unmarshal(raw, &rail); err != nil {
				t.Fatalf("unmarshal %s/tool_rail.json: %v", dir, err)
			}
			for _, it := range rail {
				if it.CommandID != "" && !handled[it.CommandID] {
					t.Errorf("dead tool_rail command %q in %s/tool_rail.json", it.CommandID, dir)
				}
			}
		}
		var exps []struct {
			CommandID string `json:"command_id"`
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "exports.json")); err == nil {
			if err := json.Unmarshal(raw, &exps); err != nil {
				t.Fatalf("unmarshal %s/exports.json: %v", dir, err)
			}
			for _, it := range exps {
				if it.CommandID != "" && !handled[it.CommandID] {
					t.Errorf("dead export command %q in %s/exports.json", it.CommandID, dir)
				}
			}
		}
		var parts []struct {
			Items []struct {
				CommandID string `json:"command_id"`
			} `json:"items"`
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "parts.json")); err == nil {
			if err := json.Unmarshal(raw, &parts); err != nil {
				t.Fatalf("unmarshal %s/parts.json: %v", dir, err)
			}
			for _, cat := range parts {
				for _, it := range cat.Items {
					if it.CommandID != "" && !handled[it.CommandID] {
						t.Errorf("dead part command %q in %s/parts.json", it.CommandID, dir)
					}
				}
			}
		}
	}

	// Verify toggle_isolate_selected & toggle_lock_selected are exposed in commands.json & menus.json.
	baseDir := filepath.Join("..", "..", "internal", "ui", "manifest")
	cmdRaw, err := os.ReadFile(filepath.Join(baseDir, "commands.json"))
	if err != nil {
		t.Fatalf("read commands.json: %v", err)
	}
	var baseCmds []struct {
		ID       string `json:"id"`
		Shortcut string `json:"shortcut"`
	}
	if err := json.Unmarshal(cmdRaw, &baseCmds); err != nil {
		t.Fatalf("unmarshal commands.json: %v", err)
	}
	foundCmd := map[string]string{}
	for _, c := range baseCmds {
		foundCmd[c.ID] = c.Shortcut
	}
	if foundCmd["toggle_isolate_selected"] == "" {
		t.Errorf("toggle_isolate_selected missing or has no shortcut in commands.json")
	}
	if foundCmd["toggle_lock_selected"] == "" {
		t.Errorf("toggle_lock_selected missing or has no shortcut in commands.json")
	}

	menuRaw, err := os.ReadFile(filepath.Join(baseDir, "menus.json"))
	if err != nil {
		t.Fatalf("read menus.json: %v", err)
	}
	var baseMenus []struct {
		Items []struct {
			CommandID string `json:"command_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(menuRaw, &baseMenus); err != nil {
		t.Fatalf("unmarshal menus.json: %v", err)
	}
	foundMenu := map[string]bool{}
	for _, m := range baseMenus {
		for _, it := range m.Items {
			foundMenu[it.CommandID] = true
		}
	}
	for _, req := range []string{"toggle_isolate_selected", "toggle_lock_selected"} {
		if !foundMenu[req] {
			t.Errorf("%q missing from menus.json", req)
		}
	}
}

func collectNodeTabs(n *dock.Node, out map[dock.PanelID]bool) {
	if n == nil {
		return
	}
	for _, id := range n.Tabs {
		out[id] = true
	}
	collectNodeTabs(n.First, out)
	collectNodeTabs(n.Second, out)
}

func TestW7_3_NarrowLayoutCacheIncludesWave4Panels(t *testing.T) {
	cache := buildNarrowLayoutCache()
	required := map[string][]dock.PanelID{
		"aero":        {"airfoil_editor", "mission_perf"},
		"struct_only": {"packaging_check"},
		"evo":         {"trade_study"},
	}
	for wsKey, wantPanels := range required {
		ws, ok := cache[wsKey]
		if !ok || ws == nil {
			t.Fatalf("narrowLayoutCache missing workspace %q", wsKey)
		}
		got := map[dock.PanelID]bool{}
		collectNodeTabs(ws.Root, got)
		for _, pid := range wantPanels {
			if !got[pid] {
				t.Errorf("narrowLayoutCache[%q] missing Wave 4 panel %q", wsKey, pid)
			}
		}
	}
}
