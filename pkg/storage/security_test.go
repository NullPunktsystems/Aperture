package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestSaveAndLoadProjectRejectsTraversalAndSymlinks(t *testing.T) {
	base := t.TempDir()
	projDir := filepath.Join(base, "demo.aperture")
	outside := filepath.Join(base, "secret.json")

	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "demo", Name: "Demo Trainer"},
	}
	if err := ac.Finalize(); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	rawAC, err := json.Marshal(ac)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(outside, rawAC, 0o600); err != nil {
		t.Fatalf("write outside: %v", err)
	}

	badPaths := []string{
		"../secret.json",
		"../../etc/passwd",
		"/etc/passwd",
		"sub\\..\\secret.json",
		"sub/../../secret.json",
		".",
		"aircraft.json\n",
		"aircraft\x00.json",
	}

	for _, bad := range badPaths {
		err := SaveProject(projDir, ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         "bad",
			AircraftFile: bad,
		}, ac)
		if err == nil {
			t.Errorf("SaveProject(%q) succeeded, expected error", bad)
		}
	}

	// Valid save first.
	if err := SaveProject(projDir, ProjectManifest{
		Schema:       model.SchemaProject,
		Name:         "good",
		AircraftFile: "aircraft.json",
	}, ac); err != nil {
		t.Fatalf("valid SaveProject failed: %v", err)
	}

	// Craft malicious project.json with traversal paths.
	for _, bad := range badPaths {
		m := ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         "evil",
			AircraftFile: bad,
		}
		b, _ := json.Marshal(m)
		if err := os.WriteFile(filepath.Join(projDir, "project.json"), b, 0o644); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
		if _, _, err := LoadProject(projDir); err == nil {
			t.Errorf("LoadProject(%q) succeeded, expected error", bad)
		}
	}

	// Symlink escape test.
	linkPath := filepath.Join(projDir, "link.json")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	m := ProjectManifest{
		Schema:       model.SchemaProject,
		Name:         "symlink",
		AircraftFile: "link.json",
	}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(projDir, "project.json"), b, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if _, _, err := LoadProject(projDir); err == nil {
		t.Errorf("LoadProject with symlink AircraftFile succeeded, expected error")
	}
	if err := SaveProject(projDir, m, ac); err == nil {
		t.Errorf("SaveProject with symlink AircraftFile succeeded, expected error")
	}
}
