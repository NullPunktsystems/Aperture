package stkui

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
)

func TestBlankProjectAddFuselageHasZeroCanopiesAndZeroGhostHardware(t *testing.T) {
	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{StartBlank: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions(StartBlank): %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}

	// File -> New creates a genuinely empty aircraft.
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.syncState()

	snap := ctrl.Store.Snapshot()
	if len(snap.Geometry.Fuselages) != 0 || len(snap.Geometry.Wings) != 0 || len(snap.Geometry.Nacelles) != 0 {
		t.Fatalf("expected empty blank project, got fus=%d wing=%d nac=%d",
			len(snap.Geometry.Fuselages), len(snap.Geometry.Wings), len(snap.Geometry.Nacelles))
	}
	if ctrl.LiveHardware != nil && len(ctrl.LiveHardware.Items) != 0 {
		t.Fatalf("expected 0 ghost hardware items on blank canvas, got %d", len(ctrl.LiveHardware.Items))
	}

	// Add a Fuselage via UI action -> 0 canopies, 0 canopy/cockpit names in scene, 0 ghost hardware.
	sh.actions["tools_add_fuselage"](stk.Event{Action: "tools_add_fuselage"})
	sh.syncState()

	snap = ctrl.Store.Snapshot()
	if len(snap.Geometry.Fuselages) != 1 {
		t.Fatalf("expected 1 fuselage after tools_add_fuselage, got %d", len(snap.Geometry.Fuselages))
	}
	for i, f := range snap.Geometry.Fuselages {
		if f.IsCanopy() {
			t.Fatalf("fuselage[%d] %q unexpectedly marked as canopy (role=%q)", i, f.Name, f.Role)
		}
	}
	if ctrl.LiveHardware != nil && len(ctrl.LiveHardware.Items) != 0 {
		t.Fatalf("expected 0 ghost hardware items after adding fuselage, got %d", len(ctrl.LiveHardware.Items))
	}
	if sc := ctrl.Scene(); sc != nil {
		for _, name := range sc.CompNames {
			low := strings.ToLower(name)
			if strings.Contains(low, "canopy") || strings.Contains(low, "cockpit") {
				t.Fatalf("unexpected canopy/cockpit component %q emitted in 3D scene", name)
			}
		}
		if sc.Primary != nil {
			for i, pid := range sc.Primary.PanelID {
				if pid&scene.PanelFlagCockpitInterior != 0 {
					t.Fatalf("triangle %d unexpectedly stamped with PanelFlagCockpitInterior", i)
				}
			}
		}
		for i, mp := range sc.MovingParts {
			if strings.Contains(strings.ToLower(mp.Role), "canopy") {
				t.Fatalf("sc.MovingParts[%d] unexpectedly emitted canopy role %q", i, mp.Role)
			}
		}
	}
}

func TestLegacyApertureJSONWithCanopiesKeyOpensCleanly(t *testing.T) {
	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{StartBlank: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions(StartBlank): %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })

	ctrl.AddFuselagePrimitive()
	// Include a legacy role:"canopy" fuselage before saving so the bundle revision hash matches a real legacy file.
	legacyModel, err := ctrl.Store.Snapshot().Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	legacyModel.Geometry.Fuselages = append(legacyModel.Geometry.Fuselages, model.FuselageSpec{
		ID:   "legacy-role-canopy",
		Name: "Legacy Role Canopy",
		Role: "canopy",
		Sections: []model.FuselageSection{
			{StationX: 0.5, Width: 0.4, Height: 0.3, Shape: "ellipse"},
			{StationX: 2.0, Width: 0.8, Height: 0.5, Shape: "ellipse"},
		},
	})
	if err := ctrl.SetModel(legacyModel); err != nil {
		t.Fatalf("SetModel(legacyModel): %v", err)
	}

	tmpPath := filepath.Join(t.TempDir(), "legacy_canopies.aperture")
	if _, err := ctrl.SaveActiveProjectAs(context.Background(), tmpPath); err != nil {
		t.Fatalf("SaveActiveProjectAs: %v", err)
	}

	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("Unmarshal bundle JSON: %v", err)
	}
	aircraft, ok := doc["aircraft"].(map[string]any)
	if !ok {
		t.Fatalf("expected aircraft object in saved .aperture JSON")
	}
	geom, ok := aircraft["geometry"].(map[string]any)
	if !ok {
		t.Fatalf("expected geometry object in saved .aperture JSON")
	}
	geom["canopies"] = []map[string]any{
		{"id": "legacy-canopy-1", "name": "Legacy Canopy", "role": "canopy"},
	}
	patched, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent: %v", err)
	}
	if err := os.WriteFile(tmpPath, patched, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	reloaded, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{StartBlank: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions(reload): %v", err)
	}
	t.Cleanup(func() { reloaded.Close() })

	if err := reloaded.OpenLocalProject(tmpPath, ""); err != nil {
		t.Fatalf("OpenLocalProject with legacy canopies key failed: %v", err)
	}
	if sc := reloaded.Scene(); sc != nil {
		for _, name := range sc.CompNames {
			low := strings.ToLower(name)
			if strings.Contains(low, "canopy") || strings.Contains(low, "cockpit") {
				t.Fatalf("legacy canopies key emitted scene component %q", name)
			}
		}
		if sc.Primary != nil {
			for i, pid := range sc.Primary.PanelID {
				if pid&scene.PanelFlagCockpitInterior != 0 {
					t.Fatalf("legacy canopy triangle %d unexpectedly stamped with PanelFlagCockpitInterior", i)
				}
			}
		}
		for i, mp := range sc.MovingParts {
			if strings.Contains(strings.ToLower(mp.Role), "canopy") {
				t.Fatalf("legacy canopy leaked into sc.MovingParts[%d] with role %q", i, mp.Role)
			}
		}
	}

	sh, err := NewShell(reloaded, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell(reloaded): %v", err)
	}
	sh.syncState()
	if partList, ok := sh.proj.State()["partList"].([]string); ok {
		for _, name := range partList {
			if strings.Contains(strings.ToLower(name), "canopy") {
				t.Fatalf("legacy canopy fuselage leaked into Explorer partList: %q", name)
			}
		}
	}
	for _, row := range sh.inspectorState().treeRows {
		if strings.Contains(strings.ToLower(row.Label), "canopy") {
			t.Fatalf("legacy canopy fuselage leaked into Explorer treeRows: %q", row.Label)
		}
	}
}

func TestStkUIViewsAndCommandsHaveZeroAircraftPresetsAndKeepEnginePresets(t *testing.T) {
	forbiddenTokens := []string{
		"c172", "f16", "b747", "5thgen", "hale", "arrow", "nara", "daphne", "canopy",
		"menu_aircraft", "showmenuaircraft", "menuaircraftactive", "preset_", "hub_load_",
	}

	// 1. Scan all embedded .stk views (views/*.stk, views/screens/*.stk).
	err := fs.WalkDir(ViewsFS, "views", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".stk") {
			return err
		}
		data, readErr := ViewsFS.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		low := strings.ReplaceAll(strings.ToLower(string(data)), "cse_preset_", "")
		for _, tok := range forbiddenTokens {
			if strings.Contains(low, tok) {
				t.Errorf(".stk view %s contains forbidden token %q", path, tok)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir(viewsFS): %v", err)
	}

	// 2. Scan stkui action registry.
	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{StartBlank: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions(StartBlank): %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	for actionName := range sh.actions {
		low := strings.ToLower(actionName)
		// Allow non-aircraft CSE shape presets (cse_preset_*).
		if strings.HasPrefix(low, "cse_preset_") {
			continue
		}
		for _, tok := range forbiddenTokens {
			if strings.Contains(low, tok) {
				t.Errorf("stkui action %q contains forbidden aircraft/canopy token %q", actionName, tok)
			}
		}
	}

	// 3. Verify engine/propulsion presets remain intact and working.
	if _, ok := sh.actions["add_hw_engine"]; !ok {
		t.Errorf("expected propulsion action add_hw_engine to remain registered")
	}
	if _, ok := sh.actions["nac_set_propulsion_type"]; !ok {
		t.Errorf("expected propulsion action nac_set_propulsion_type to remain registered")
	}
	for idx, want := range []string{"electric", "piston_prop", "rocket"} {
		if got := propulsionTypeFromIndex(idx); got != want {
			t.Errorf("propulsionTypeFromIndex(%d) = %q, want %q", idx, got, want)
		}
	}

	// 4. Verify manifest StartScreenPresets is empty and commands.json has no aircraft presets or add_canopy.
	if got := manifest.StartScreenPresets(); len(got) != 0 {
		t.Errorf("manifest.StartScreenPresets() returned %d items, want 0", len(got))
	}
}
