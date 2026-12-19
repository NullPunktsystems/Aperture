package main

import (
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestCloneFuselageDeepIsolatesVertexMeta(t *testing.T) {
	t.Parallel()
	src := model.FuselageSpec{
		ID: "fus_src",
		Sections: []model.FuselageSection{
			{
				StationX:      0.5,
				Width:         0.4,
				Height:        0.3,
				SmoothContour: true,
				ContourYZ:     [][2]float64{{0, 0.15}, {0.2, 0}},
				VertexMeta: []model.ContourVertexMeta{
					{HardCorner: false, HasOutTangent: true, TangentOut: [2]float64{0.05, 0.01}},
					{HardCorner: true},
				},
			},
		},
	}
	cloned := cloneFuselageDeep(src)
	cloned.Sections[0].VertexMeta[0].HardCorner = true
	cloned.Sections[0].VertexMeta[0].TangentOut[0] = 0.99
	cloned.Sections[0].ContourYZ[0][0] = 9.99

	if src.Sections[0].VertexMeta[0].HardCorner {
		t.Fatalf("mutating cloned VertexMeta mutated source HardCorner")
	}
	if src.Sections[0].VertexMeta[0].TangentOut[0] != 0.05 {
		t.Fatalf("mutating cloned VertexMeta mutated source TangentOut: got %.2f, want 0.05", src.Sections[0].VertexMeta[0].TangentOut[0])
	}
	if src.Sections[0].ContourYZ[0][0] != 0 {
		t.Fatalf("mutating cloned ContourYZ mutated source")
	}
}

func TestClipboardCopyPasteUndoAndKeyShortcuts(t *testing.T) {
	s := newTestShell(t)
	s.ctrl.LiveHardware = &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{ID: "hw_cam", Name: "EO Camera", Category: "avionics", DryMassKg: 1.5, PositionCAD: math3d.Vec3{X: 0.4, Y: 0, Z: -0.1}},
		},
	}

	beforeFus := len(s.ctrl.Store.Snapshot().Geometry.Fuselages)
	beforeHW := len(s.ctrl.LiveHardware.Items)

	// Multi-select fuselage 1 + hardware item "hw_cam", then Ctrl+C and Ctrl+V.
	s.ctrl.SetMultiSelection([]uint32{1}, []string{"hw_cam"}, false, true)
	var router input.Router
	pumpShellKey(s, &router, "C", key.ModShortcut)
	pumpShellKey(s, &router, "V", key.ModShortcut)

	after := s.ctrl.Store.Snapshot()
	if len(after.Geometry.Fuselages) != beforeFus+1 {
		t.Fatalf("after paste fuselages = %d, want %d", len(after.Geometry.Fuselages), beforeFus+1)
	}
	if len(s.ctrl.LiveHardware.Items) != beforeHW+1 {
		t.Fatalf("after paste hardware = %d, want %d", len(s.ctrl.LiveHardware.Items), beforeHW+1)
	}
	pastedFus := after.Geometry.Fuselages[len(after.Geometry.Fuselages)-1]
	origFus := after.Geometry.Fuselages[0]
	if pastedFus.ID == origFus.ID {
		t.Fatalf("pasted fuselage collided on ID %q", pastedFus.ID)
	}
	if pastedFus.OriginCAD.X != origFus.OriginCAD.X+0.5 {
		t.Fatalf("pasted fuselage X = %.2f, want %.2f", pastedFus.OriginCAD.X, origFus.OriginCAD.X+0.5)
	}

	// Single Undo must revert both fuselage and hardware paste cleanly.
	if err := s.ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny paste: %v", err)
	}
	if len(s.ctrl.Store.Snapshot().Geometry.Fuselages) != beforeFus {
		t.Fatalf("after Undo fuselages = %d, want %d", len(s.ctrl.Store.Snapshot().Geometry.Fuselages), beforeFus)
	}
	if len(s.ctrl.LiveHardware.Items) != beforeHW {
		t.Fatalf("after Undo hardware = %d, want %d", len(s.ctrl.LiveHardware.Items), beforeHW)
	}
}

func TestMultiBodyPresetsUndoable(t *testing.T) {
	s := newTestShell(t)
	presets := []string{"add_pylon", "add_pod", "add_twin_boom", "add_biplane", "add_tandem_wing"}
	for _, cmdID := range presets {
		beforeFus := len(s.ctrl.Store.Snapshot().Geometry.Fuselages)
		beforeWings := len(s.ctrl.Store.Snapshot().Geometry.Wings)
		s.dispatchCommand(cmdID)
		after := s.ctrl.Store.Snapshot()
		if len(after.Geometry.Fuselages) == beforeFus && len(after.Geometry.Wings) == beforeWings {
			t.Fatalf("%s added no geometry", cmdID)
		}
		if err := s.ctrl.UndoAny(); err != nil {
			t.Fatalf("UndoAny after %s: %v", cmdID, err)
		}
		reverted := s.ctrl.Store.Snapshot()
		if len(reverted.Geometry.Fuselages) != beforeFus || len(reverted.Geometry.Wings) != beforeWings {
			t.Fatalf("UndoAny did not revert %s", cmdID)
		}
	}
}

func TestFileViewSubmenusAndFullShortcutsModalParity(t *testing.T) {
	s := newTestShell(t)

	// 1. Verify File and View menus use Core submenu flyouts.
	var fileSubs, viewSubs int
	for _, m := range s.appManifest.Menus {
		for _, it := range m.Items {
			if len(it.Submenu) > 0 {
				if m.Label == "File" {
					fileSubs++
				}
				if m.Label == "View" {
					viewSubs++
				}
			}
		}
	}
	if fileSubs < 2 {
		t.Fatalf("expected File menu to have >= 2 collapsible submenus (Export/Import/Vault), got %d", fileSubs)
	}
	if viewSubs < 5 {
		t.Fatalf("expected View menu to have >= 5 collapsible submenus, got %d", viewSubs)
	}

	// 2. Verify 100% of wired keyboard shortcuts appear in Shortcuts Modal manifest.
	byShortcut := make(map[string]string, len(s.appManifest.Commands))
	for _, cmd := range s.appManifest.Commands {
		if cmd.Shortcut != "" {
			byShortcut[cmd.Shortcut] = cmd.ID
		}
	}
	allWired := map[string]string{
		"Ctrl+1":       "view_3d",
		"Ctrl+2":       "view_studio",
		"Ctrl+3":       "view_aero",
		"Ctrl+4":       "view_fly",
		"Ctrl+5":       "view_optimize",
		"Ctrl+6":       "view_blueprint",
		"Ctrl+S":       "save_project",
		"Ctrl+Shift+S": "save_project_as",
		"Ctrl+O":       "open_project",
		"Ctrl+N":       "new_blank",
		"Ctrl+E":       "export_tdp",
		"Ctrl+K":       "open_cmd_palette",
		"Ctrl+Q":       "quit",
		"Ctrl+I":       "toggle_intent_bar",
		"Ctrl+Z":       "undo",
		"Ctrl+Y":       "redo",
		"Ctrl+C":       "copy_selected",
		"Ctrl+V":       "paste_clipboard",
		"Ctrl+D":       "duplicate_selected",
		"F5":           "solve_now",
		"?":            "show_shortcuts",
		"Tab":          "toggle_loop_editor",
		"B":            "toggle_mirror_symmetry",
		"E":            "extrude_selected",
		"F2":           "rename_selected",
		"V":            "tool_select",
		"G":            "tool_move",
		"S":            "tool_scale",
		"R":            "tool_rotate",
		"M":            "tool_measure",
		"F":            "cam_fit",
		"W":            "shade_wire",
		"X":            "shade_xray",
		"Shift+I":      "toggle_isolate_selected",
		"Shift+L":      "toggle_lock_selected",
		"Shift+M":      "mirror_selected_y",
		"Del":          "delete_selected",
	}
	for sc, wantID := range allWired {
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
