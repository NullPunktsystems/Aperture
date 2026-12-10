// Package storage implements AeroSym's .aerosym project workspace persistence,
// deterministic canonical JSON serialization, binary columnar .aerodb/.astel
// framing primitives, and bulk CSV/JSON/MATLAB-v5 (.mat) data exporters.
package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cinderflaer/aerosym/pkg/model"
)

// ProjectManifest is stored at <project>.aerosym/project.json.
type ProjectManifest struct {
	Schema        string           `json:"schema"` // "aerosym.project.v1"
	Name          string           `json:"name"`
	ActiveRev     model.RevisionID `json:"active_rev"`
	AircraftFile  string           `json:"aircraft_file"` // Default "aircraft.json"
	UnitSystem    string           `json:"unit_system,omitempty"`
}

// SaveProject writes a human-readable, git-diffable .aerosym workspace directory.
func SaveProject(dir string, manifest ProjectManifest, aircraft *model.AircraftModel) error {
	if aircraft == nil {
		return errors.New("storage: nil aircraft model")
	}
	if err := aircraft.Finalize(); err != nil {
		return err
	}
	if manifest.Schema == "" {
		manifest.Schema = model.SchemaProject
	}
	if manifest.AircraftFile == "" {
		manifest.AircraftFile = "aircraft.json"
	}
	if manifest.Name == "" {
		manifest.Name = aircraft.Meta.Name
	}
	manifest.ActiveRev = aircraft.Revision

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("storage: mkdir %s: %w", dir, err)
	}
	for _, sub := range []string{"airfoils", "cache/aerodb", "runs"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}

	acBytes, err := json.MarshalIndent(aircraft, "", "  ")
	if err != nil {
		return err
	}
	acBytes = append(acBytes, '\n')
	if err := os.WriteFile(filepath.Join(dir, manifest.AircraftFile), acBytes, 0o644); err != nil {
		return err
	}

	mBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	mBytes = append(mBytes, '\n')
	return os.WriteFile(filepath.Join(dir, "project.json"), mBytes, 0o644)
}

// LoadProject reads a .aerosym workspace directory and verifies its RevisionID integrity.
func LoadProject(dir string) (ProjectManifest, *model.AircraftModel, error) {
	mBytes, err := os.ReadFile(filepath.Join(dir, "project.json"))
	if err != nil {
		return ProjectManifest{}, nil, err
	}
	var manifest ProjectManifest
	if err := json.Unmarshal(mBytes, &manifest); err != nil {
		return ProjectManifest{}, nil, fmt.Errorf("storage: parse project.json: %w", err)
	}
	if manifest.Schema != model.SchemaProject {
		return ProjectManifest{}, nil, fmt.Errorf("storage: unsupported project schema %q", manifest.Schema)
	}
	acFile := manifest.AircraftFile
	if acFile == "" {
		acFile = "aircraft.json"
	}
	ac, err := LoadAircraftFile(filepath.Join(dir, acFile))
	if err != nil {
		return ProjectManifest{}, nil, err
	}
	return manifest, ac, nil
}

// LoadAircraftFile reads and validates a standalone aircraft JSON file.
func LoadAircraftFile(path string) (*model.AircraftModel, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ac model.AircraftModel
	if err := json.Unmarshal(raw, &ac); err != nil {
		return nil, fmt.Errorf("storage: parse aircraft %s: %w", path, err)
	}
	if ac.Schema == "" {
		ac.Schema = model.SchemaAircraft
	}
	if ac.Schema != model.SchemaAircraft {
		return nil, fmt.Errorf("storage: unsupported aircraft schema %q", ac.Schema)
	}
	computed, err := ac.ComputeRevision()
	if err != nil {
		return nil, err
	}
	if ac.Revision != "" && ac.Revision != computed {
		return nil, fmt.Errorf("storage: revision mismatch: file has %s, computed %s", ac.Revision, computed)
	}
	ac.Revision = computed
	return &ac, nil
}
