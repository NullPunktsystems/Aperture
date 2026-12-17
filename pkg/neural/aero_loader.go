// Package neural provides Aperture's unified Aero v0.2-b checkpoint discovery,
// loading, and process-wide cached runtime backed by Gongjang-core/pkg/neural.
package neural

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	gjneural "github.com/NullPunktsystems/Gongjang-core/pkg/neural"
)

const (
	// AeroModelFilename is the canonical unified Aero checkpoint filename.
	AeroModelFilename = "aero_v0.2-b.json.gz"

	// EnvAeroModelPath overrides checkpoint discovery with an explicit path.
	EnvAeroModelPath = "APERTURE_AERO_MODEL"

	// EnvNullpunktAeroModelPath is the suite-wide fallback env override.
	EnvNullpunktAeroModelPath = "NULLPUNKT_AERO_MODEL"

	// ApertureIntentID is the canonical Aperture natural-language intent encoder ID.
	ApertureIntentID = "aperture:intent_encoder"

	// AperturePolicyID is the canonical Aperture closed-loop tool policy ID.
	AperturePolicyID = "aperture:tool_policy"

	// DefaultDocsAeroPath is the shared workstation Docs checkpoint location.
	DefaultDocsAeroPath = "/mnt/bigdrive/Projects/Docs/ai/models/" + AeroModelFilename

	maxAeroCheckpointBytes = 64 << 20 // 64 MiB hard cap
)

// ErrAeroUnavailable is returned when no aero_v0.2-b.json.gz checkpoint can be
// located on disk. Callers should degrade gracefully offline.
var ErrAeroUnavailable = errors.New("neural: aero_v0.2-b checkpoint unavailable")

// AeroModel aliases Gongjang-core's unified FiLM-ResNet ensemble runtime.
type AeroModel = gjneural.AeroModel

// AeroStatus describes the loaded Aero checkpoint state for UI/telemetry surfaces.
type AeroStatus struct {
	Available    bool
	Path         string
	Name         string
	Version      string
	Architecture string
	ParamCount   int
	NumTasks     int
	NumPolicies  int
	NumIntents   int
	Err          string
}

var (
	defaultAeroMu     sync.RWMutex
	defaultAeroLoaded bool
	defaultAeroModel  *AeroModel
	defaultAeroPath   string
	defaultAeroErr    error
)

// CandidateAeroPaths returns the ordered discovery search paths for aero_v0.2-b.json.gz:
// 1. Explicit env override (APERTURE_AERO_MODEL, then NULLPUNKT_AERO_MODEL)
// 2. Executable-relative paths (models/, ../share/aperture/models/, same dir)
// 3. XDG data directories ($XDG_DATA_HOME / ~/.local/share under aperture/ and nullpunkt/)
// 4. Shared Docs repository path (/mnt/bigdrive/Projects/Docs/ai/models/aero_v0.2-b.json.gz)
func CandidateAeroPaths() []string {
	seen := make(map[string]struct{}, 12)
	paths := make([]string, 0, 12)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if _, dup := seen[clean]; dup {
			return
		}
		seen[clean] = struct{}{}
		paths = append(paths, clean)
	}

	if env := strings.TrimSpace(os.Getenv(EnvAeroModelPath)); env != "" {
		add(env)
	}
	if env := strings.TrimSpace(os.Getenv(EnvNullpunktAeroModelPath)); env != "" {
		add(env)
	}

	if exe, err := os.Executable(); err == nil && exe != "" {
		exeDir := filepath.Dir(exe)
		add(filepath.Join(exeDir, "models", AeroModelFilename))
		add(filepath.Join(exeDir, "..", "share", "aperture", "models", AeroModelFilename))
		add(filepath.Join(exeDir, AeroModelFilename))
	}

	xdgData := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
	if xdgData == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			xdgData = filepath.Join(home, ".local", "share")
		}
	}
	if xdgData != "" {
		add(filepath.Join(xdgData, "aperture", "models", AeroModelFilename))
		add(filepath.Join(xdgData, "nullpunkt", "models", AeroModelFilename))
	}

	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		add(filepath.Join(cwd, "..", "Docs", "ai", "models", AeroModelFilename))
		add(filepath.Join(cwd, "models", AeroModelFilename))
	}

	add(DefaultDocsAeroPath)
	return paths
}

// DiscoverAeroCheckpoint locates the first existing regular Aero checkpoint file
// from CandidateAeroPaths.
func DiscoverAeroCheckpoint() (string, error) {
	for _, p := range CandidateAeroPaths() {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Size() <= 0 {
			continue
		}
		return p, nil
	}
	return "", ErrAeroUnavailable
}

// LoadAeroFromFile reads and parses a gzipped (.json.gz) or raw (.json) Aero
// checkpoint from disk with a strict 64 MiB size cap.
func LoadAeroFromFile(path string) (*AeroModel, error) {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." {
		return nil, fmt.Errorf("%w: empty path", ErrAeroUnavailable)
	}
	info, err := os.Stat(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrAeroUnavailable, clean)
		}
		return nil, fmt.Errorf("neural: stat aero checkpoint %q: %w", clean, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("neural: aero checkpoint path %q is a directory", clean)
	}
	if info.Size() <= 0 || info.Size() > maxAeroCheckpointBytes {
		return nil, fmt.Errorf("neural: aero checkpoint %q size %d out of bounds (1..%d)", clean, info.Size(), maxAeroCheckpointBytes)
	}
	raw, err := os.ReadFile(clean)
	if err != nil {
		return nil, fmt.Errorf("neural: read aero checkpoint %q: %w", clean, err)
	}
	if strings.HasSuffix(strings.ToLower(clean), ".gz") {
		m, err := gjneural.LoadAeroCheckpointGZ(raw)
		if err != nil {
			return nil, fmt.Errorf("neural: decode gzipped aero checkpoint %q: %w", clean, err)
		}
		return m, nil
	}
	m, err := gjneural.LoadAeroCheckpoint(raw)
	if err != nil {
		return nil, fmt.Errorf("neural: decode aero checkpoint %q: %w", clean, err)
	}
	return m, nil
}

// DefaultAero returns the process-wide cached Aero v0.2-b model, loading it
// lazily from DiscoverAeroCheckpoint on first call. If no checkpoint exists on
// disk, it returns (nil, ErrAeroUnavailable) for graceful offline degradation.
func DefaultAero() (*AeroModel, error) {
	defaultAeroMu.RLock()
	if defaultAeroLoaded {
		m, err := defaultAeroModel, defaultAeroErr
		defaultAeroMu.RUnlock()
		return m, err
	}
	defaultAeroMu.RUnlock()

	defaultAeroMu.Lock()
	defer defaultAeroMu.Unlock()
	if defaultAeroLoaded {
		return defaultAeroModel, defaultAeroErr
	}

	p, err := DiscoverAeroCheckpoint()
	if err != nil {
		defaultAeroLoaded = true
		defaultAeroErr = err
		return nil, err
	}
	m, err := LoadAeroFromFile(p)
	defaultAeroLoaded = true
	if err != nil {
		defaultAeroErr = err
		return nil, err
	}
	defaultAeroModel = m
	defaultAeroPath = p
	defaultAeroErr = nil
	return m, nil
}

// DefaultAeroStatus returns a thread-safe metadata snapshot of the cached Aero model.
func DefaultAeroStatus() AeroStatus {
	m, err := DefaultAero()
	defaultAeroMu.RLock()
	path := defaultAeroPath
	defaultAeroMu.RUnlock()
	if err != nil || m == nil {
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		return AeroStatus{Available: false, Path: path, Err: errMsg}
	}
	return AeroStatus{
		Available:    true,
		Path:         path,
		Name:         m.Checkpoint.Name,
		Version:      m.Checkpoint.Version,
		Architecture: m.Checkpoint.Architecture,
		ParamCount:   m.ParamCount(),
		NumTasks:     len(m.TaskIDs()),
		NumPolicies:  len(m.PolicyIDs()),
		NumIntents:   len(m.IntentIDs()),
	}
}

// SetDefaultAeroForTest injects a synthetic or preloaded AeroModel into the
// process-wide cache for deterministic unit tests.
func SetDefaultAeroForTest(m *AeroModel, path string) {
	defaultAeroMu.Lock()
	defer defaultAeroMu.Unlock()
	defaultAeroLoaded = true
	defaultAeroModel = m
	defaultAeroPath = path
	if m == nil {
		defaultAeroErr = ErrAeroUnavailable
	} else {
		defaultAeroErr = nil
	}
}

// ResetDefaultAero clears the cached AeroModel so the next DefaultAero call
// re-runs discovery.
func ResetDefaultAero() {
	defaultAeroMu.Lock()
	defer defaultAeroMu.Unlock()
	defaultAeroLoaded = false
	defaultAeroModel = nil
	defaultAeroPath = ""
	defaultAeroErr = nil
}
