package manifest_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appkit"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/icons"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
)

func TestEmbeddedManifestValidationAndSections(t *testing.T) {
	m, err := manifest.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	if m.AppID != "aperture" {
		t.Errorf("AppID = %q, want aperture", m.AppID)
	}
	if m.DisplayName != "Nullpunkt Aperture" {
		t.Errorf("DisplayName = %q, want Nullpunkt Aperture", m.DisplayName)
	}
	if m.DefaultWorkspaceMode != appkit.WorkspaceModeStandard {
		t.Errorf("DefaultWorkspaceMode = %q, want standard", m.DefaultWorkspaceMode)
	}

	// Verify all 6 primary workspaces exist in exact order (5 default + 1 opt-in).
	wantWS := []string{"design", "studio", "simulate", "flight", "optimize", "release"}
	if len(m.Workspaces) != len(wantWS) {
		t.Fatalf("len(Workspaces) = %d, want %d", len(m.Workspaces), len(wantWS))
	}
	for i, id := range wantWS {
		if m.Workspaces[i].ID != id {
			t.Errorf("Workspaces[%d].ID = %q, want %q", i, m.Workspaces[i].ID, id)
		}
	}
	// Verify VisibleWorkspaces shows only the 5 clean default tabs when opt-in built-ins are off.
	defVis := schema.VisibleWorkspaces(m.Workspaces, func(string) bool { return false })
	if len(defVis) != 5 || defVis[0].ID != "design" || defVis[1].ID != "studio" || defVis[2].ID != "simulate" || defVis[3].ID != "flight" || defVis[4].ID != "release" {
		t.Fatalf("default VisibleWorkspaces = %+v, want [design studio simulate flight release]", defVis)
	}
	if len(defVis[2].SubTabs) != 3 {
		t.Errorf("default Simulate sub_tabs = %d, want 3 (aero, prop, struct)", len(defVis[2].SubTabs))
	}
	allVis := schema.VisibleWorkspaces(m.Workspaces, func(string) bool { return true })
	if len(allVis) != 6 || len(allVis[2].SubTabs) != 4 || len(allVis[5].SubTabs) != 2 {
		t.Fatalf("all-enabled VisibleWorkspaces unexpected: len=%d simSub=%d relSub=%d", len(allVis), len(allVis[2].SubTabs), len(allVis[5].SubTabs))
	}

	// Verify all 8 tool rail items and shared gongjang-core icon registry hits.
	if len(m.ToolRail) != 8 {
		t.Fatalf("len(ToolRail) = %d, want 8", len(m.ToolRail))
	}
	for _, it := range m.ToolRail {
		if !icons.Has(it.Icon) {
			t.Errorf("tool_rail item %q references unregistered icon %q", it.ID, it.Icon)
		}
	}

	// Verify all 12 export formats and primary tdp_zip.
	wantExports := []string{"tdp_zip", "pdf", "step", "dxf", "iges", "gltf", "3mf", "stl", "px4", "ardupilot", "jsbsim", "ply_book"}
	if len(m.Exports) != len(wantExports) {
		t.Fatalf("len(Exports) = %d, want %d", len(m.Exports), len(wantExports))
	}
	for i, id := range wantExports {
		if m.Exports[i].ID != id {
			t.Errorf("Exports[%d].ID = %q, want %q", i, m.Exports[i].ID, id)
		}
	}
	if !m.Exports[0].Primary {
		t.Error("expected tdp_zip export format to have primary: true")
	}

	// Verify parts catalog has tagged procedural primitives.
	var totalParts, taggedParts int
	for _, cat := range m.Parts {
		for _, it := range cat.Items {
			totalParts++
			if len(it.Tags) > 0 {
				taggedParts++
			}
		}
	}
	if totalParts < 11 {
		t.Errorf("totalParts = %d, want >= 11", totalParts)
	}
	if taggedParts != totalParts {
		t.Errorf("taggedParts = %d, want all %d parts tagged", taggedParts, totalParts)
	}

	// Verify all 8 top bar menus.
	wantMenus := []string{"File", "Edit", "View", "Geometry", "Analysis", "Tools", "Help", "Apps"}
	if len(m.Menus) != len(wantMenus) {
		t.Fatalf("len(Menus) = %d, want %d", len(m.Menus), len(wantMenus))
	}
	for i, lbl := range wantMenus {
		if m.Menus[i].Label != lbl {
			t.Errorf("Menus[%d].Label = %q, want %q", i, m.Menus[i].Label, lbl)
		}
	}

	// Verify command palette actions.
	if len(m.Commands) < 50 {
		t.Errorf("len(Commands) = %d, want >= 50", len(m.Commands))
	}
}

func TestRuntimeChromeAndCommandBusCoverage(t *testing.T) {
	m, err := manifest.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	rt := appkit.NewRuntime(m)
	defer rt.Close()

	// Default tab ("3d") is canvas in Standard mode: ToolRail ON, BottomDrawer collapsed (Law 10).
	chrome3D := rt.ChromeForActiveTab()
	if !chrome3D.IsCanvas || !chrome3D.ShowToolRail || !chrome3D.ShowInspector {
		t.Fatalf("unexpected 3d chrome in standard mode: %+v", chrome3D)
	}
	if chrome3D.ShowBottomDrawer {
		t.Errorf("expected ShowBottomDrawer=false in standard mode (Law 10), got true")
	}

	// Switching to Expert mode opens bottom drawer on 3d tab.
	rt.SetWorkspaceMode(appkit.WorkspaceModeExpert)
	chrome3DExp := rt.ChromeForActiveTab()
	if !chrome3DExp.ShowBottomDrawer {
		t.Errorf("expected ShowBottomDrawer=true on 3d tab in expert mode")
	}

	// Non-canvas tabs automatically hide ToolRail and BottomDrawer.
	for _, tabID := range []string{"simulate", "flight", "optimize", "release"} {
		if !rt.SetActiveTab(tabID) {
			t.Fatalf("SetActiveTab(%q) returned false", tabID)
		}
		ch := rt.ChromeForActiveTab()
		if ch.IsCanvas {
			t.Errorf("tab %q: expected IsCanvas=false", tabID)
		}
		if ch.ShowToolRail {
			t.Errorf("tab %q: expected ShowToolRail=false", tabID)
		}
		if ch.ShowBottomDrawer {
			t.Errorf("tab %q: expected ShowBottomDrawer=false", tabID)
		}
	}

	// Register and verify CommandBus dispatch coverage for all rail tools, exports, and commands.
	hits := make(map[string]int)
	register := func(id string) {
		cid := id
		rt.Commands.Register(cid, func() { hits[cid]++ })
	}
	for _, item := range m.ToolRail {
		register(item.CommandID)
	}
	for _, ex := range m.Exports {
		register(ex.CommandID)
	}
	for _, cmd := range m.Commands {
		register(cmd.ID)
	}

	for _, item := range m.ToolRail {
		if !rt.Commands.Dispatch(item.CommandID) {
			t.Errorf("CommandBus failed to dispatch tool_rail command %q", item.CommandID)
		}
	}
	for _, ex := range m.Exports {
		if !rt.Commands.Dispatch(ex.CommandID) {
			t.Errorf("CommandBus failed to dispatch export command %q", ex.CommandID)
		}
	}
	for _, cmd := range m.Commands {
		if !rt.Commands.Dispatch(cmd.ID) {
			t.Errorf("CommandBus failed to dispatch palette command %q", cmd.ID)
		}
	}
	if len(hits) < 50 {
		t.Errorf("dispatched unique commands = %d, want >= 50", len(hits))
	}
}

func TestManifestUserOverride(t *testing.T) {
	tmp := t.TempDir()
	overPath := filepath.Join(tmp, "manifest.json")
	if err := os.WriteFile(overPath, []byte(`{"window_title":"Custom Aperture Override"}`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	m, err := manifest.Load(overPath)
	if err != nil {
		t.Fatalf("Load override: %v", err)
	}
	if m.WindowTitle != "Custom Aperture Override" {
		t.Errorf("WindowTitle = %q, want Custom Aperture Override", m.WindowTitle)
	}
	if len(m.ToolRail) != 8 {
		t.Errorf("expected base ToolRail preserved after partial override, got %d", len(m.ToolRail))
	}
}

func TestNoseConeWiredInManifests(t *testing.T) {
	m, err := manifest.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	foundPart := false
	for _, cat := range m.Parts {
		for _, it := range cat.Items {
			if it.ID == "part_nose_cone" && it.CommandID == "add_nosecone" {
				foundPart = true
			}
		}
	}
	if !foundPart {
		t.Errorf("LoadDefault().Parts missing part_nose_cone / add_nosecone item")
	}
	foundMenu := false
	for _, menu := range m.Menus {
		for _, it := range menu.Items {
			if it.CommandID == "add_nosecone" {
				foundMenu = true
			}
		}
	}
	if !foundMenu {
		t.Errorf("LoadDefault().Menus missing add_nosecone menu item")
	}

	// Validate both standard and commercial JSON files directly on disk.
	for _, rel := range []string{"parts.json", filepath.Join("commercial", "parts.json")} {
		data, err := os.ReadFile(rel)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", rel, err)
		}
		var cats []schema.PrimitiveCategory
		if err := json.Unmarshal(data, &cats); err != nil {
			t.Fatalf("Unmarshal(%s): %v", rel, err)
		}
		ok := false
		for _, cat := range cats {
			for _, it := range cat.Items {
				if it.ID == "part_nose_cone" && it.CommandID == "add_nosecone" {
					ok = true
				}
			}
		}
		if !ok {
			t.Errorf("%s missing part_nose_cone / add_nosecone item", rel)
		}
	}
	for _, rel := range []string{"menus.json", filepath.Join("commercial", "menus.json")} {
		data, err := os.ReadFile(rel)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", rel, err)
		}
		var menus []schema.MenuDef
		if err := json.Unmarshal(data, &menus); err != nil {
			t.Fatalf("Unmarshal(%s): %v", rel, err)
		}
		ok := false
		for _, menu := range menus {
			for _, it := range menu.Items {
				if it.CommandID == "add_nosecone" {
					ok = true
				}
			}
		}
		if !ok {
			t.Errorf("%s missing add_nosecone menu item", rel)
		}
	}
}
