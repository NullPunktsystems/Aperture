// Package storage implements Aperture's .aperture project workspace persistence,
// deterministic canonical JSON serialization, binary columnar .aerodb/.astel
// framing primitives, and bulk CSV/JSON/MATLAB-v5 (.mat) data exporters.
package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fastjson"
)

// resolveProjectFile validates that rel is a clean relative path strictly
// contained within dir and rejects path traversal, control characters, and
// symlinks along the path under dir.
func resolveProjectFile(dir, rel string) (string, error) {
	if rel == "" || rel == "." {
		return "", fmt.Errorf("storage: invalid project file path %q", rel)
	}
	if strings.ContainsAny(rel, "\\\x00\r\n") || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("storage: invalid project file path %q", rel)
	}
	if !fs.ValidPath(rel) {
		return "", fmt.Errorf("storage: invalid project file path %q", rel)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("storage: resolve project dir: %w", err)
	}
	absTarget, err := filepath.Abs(filepath.Join(absDir, filepath.FromSlash(rel)))
	if err != nil {
		return "", fmt.Errorf("storage: resolve target path: %w", err)
	}
	relCheck, err := filepath.Rel(absDir, absTarget)
	if err != nil {
		return "", fmt.Errorf("storage: rel path check: %w", err)
	}
	if relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
		return "", fmt.Errorf("storage: path %q escapes project directory", rel)
	}
	// Reject symlinks on any existing path component under absDir.
	cur := absDir
	for _, part := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return "", fmt.Errorf("storage: lstat %q: %w", cur, err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("storage: symlink not allowed for project file %q", rel)
		}
	}
	return absTarget, nil
}

// ProjectManifest is stored at <project>.aperture/project.json.
type ProjectManifest struct {
	Schema        string           `json:"schema"` // "aperture.project.v1"
	Name          string           `json:"name"`
	ActiveRev     model.RevisionID `json:"active_rev"`
	AircraftFile  string           `json:"aircraft_file"` // Default "aircraft.json"
	UnitSystem    string           `json:"unit_system,omitempty"`
}

// SaveProject writes a human-readable, git-diffable .aperture workspace directory.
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
	acTarget, err := resolveProjectFile(dir, manifest.AircraftFile)
	if err != nil {
		return err
	}
	if manifest.AircraftFile == "project.json" {
		return errors.New("storage: aircraft_file cannot overwrite project.json")
	}
	manifestTarget, err := resolveProjectFile(dir, "project.json")
	if err != nil {
		return err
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

	acBytes, err := fastjson.MarshalIndent(aircraft, "", "  ")
	if err != nil {
		return err
	}
	acBytes = append(acBytes, '\n')
	if err := os.MkdirAll(filepath.Dir(acTarget), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(acTarget, acBytes, 0o644); err != nil {
		return err
	}

	mBytes, err := fastjson.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	mBytes = append(mBytes, '\n')
	return os.WriteFile(manifestTarget, mBytes, 0o644)
}

// LoadProject reads a .aperture workspace directory (or single-file plaintext
// bundle) and verifies its RevisionID integrity. If path is an encrypted vault
// file, LoadProject immediately returns ErrVaultLocked.
func LoadProject(dir string) (ProjectManifest, *model.AircraftModel, error) {
	if locked, err := IsEncryptedVaultFile(dir); err != nil {
		return ProjectManifest{}, nil, err
	} else if locked {
		return ProjectManifest{}, nil, ErrVaultLocked
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return ProjectManifest{}, nil, err
	}
	if !fi.IsDir() {
		bundle, err := LoadProjectBundleFile(dir)
		if err != nil {
			return ProjectManifest{}, nil, err
		}
		return bundle.Manifest, bundle.Aircraft, nil
	}
	manifestTarget, err := resolveProjectFile(dir, "project.json")
	if err != nil {
		return ProjectManifest{}, nil, err
	}
	mBytes, err := readBoundedFile(manifestTarget, 16<<20)
	if err != nil {
		return ProjectManifest{}, nil, err
	}
	var manifest ProjectManifest
	if err := fastjson.Unmarshal(mBytes, &manifest); err != nil {
		return ProjectManifest{}, nil, fmt.Errorf("storage: parse project.json: %w", err)
	}
	if manifest.Schema != model.SchemaProject {
		return ProjectManifest{}, nil, fmt.Errorf("storage: unsupported project schema %q", manifest.Schema)
	}
	acFile := manifest.AircraftFile
	if acFile == "" {
		acFile = "aircraft.json"
	}
	acTarget, err := resolveProjectFile(dir, acFile)
	if err != nil {
		return ProjectManifest{}, nil, err
	}
	ac, err := LoadAircraftFile(acTarget)
	if err != nil {
		return ProjectManifest{}, nil, err
	}
	if manifest.ActiveRev != "" && ac.Revision != "" && manifest.ActiveRev != ac.Revision {
		return ProjectManifest{}, nil, fmt.Errorf("storage: manifest active_rev %s does not match aircraft revision %s", manifest.ActiveRev, ac.Revision)
	}
	return manifest, ac, nil
}

// LoadAircraftFile reads and validates a standalone aircraft JSON file.
func LoadAircraftFile(path string) (*model.AircraftModel, error) {
	if locked, err := IsEncryptedVaultFile(path); err != nil {
		return nil, err
	} else if locked {
		return nil, ErrVaultLocked
	}
	raw, err := readBoundedFile(path, 64<<20)
	if err != nil {
		return nil, err
	}
	var ac model.AircraftModel
	if err := fastjson.Unmarshal(raw, &ac); err != nil {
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
