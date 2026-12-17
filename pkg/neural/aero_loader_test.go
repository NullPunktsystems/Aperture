package neural

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCandidateAeroPathsIncludesEnvXDGAndDocs(t *testing.T) {
	t.Setenv(EnvAeroModelPath, "/custom/override/aero_v0.2-b.json.gz")
	t.Setenv("XDG_DATA_HOME", "/tmp/xdg-test")

	paths := CandidateAeroPaths()
	if len(paths) < 4 {
		t.Fatalf("expected >=4 candidate paths, got %d", len(paths))
	}
	if paths[0] != filepath.Clean("/custom/override/aero_v0.2-b.json.gz") {
		t.Fatalf("expected env override first, got %q", paths[0])
	}
	hasXDG := false
	hasDocs := false
	for _, p := range paths {
		if p == filepath.Clean("/tmp/xdg-test/aperture/models/"+AeroModelFilename) {
			hasXDG = true
		}
		if p == filepath.Clean(DefaultDocsAeroPath) {
			hasDocs = true
		}
	}
	if !hasXDG {
		t.Fatalf("expected XDG aperture path in %v", paths)
	}
	if !hasDocs {
		t.Fatalf("expected DefaultDocsAeroPath in %v", paths)
	}
}

func TestLoadAeroFromFileMissingDegradesGracefully(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does_not_exist.json.gz")
	m, err := LoadAeroFromFile(missing)
	if m != nil || !errors.Is(err, ErrAeroUnavailable) {
		t.Fatalf("expected (nil, ErrAeroUnavailable), got (%v, %v)", m, err)
	}
}

func TestLoadAeroV02BIfPresent(t *testing.T) {
	if _, err := os.Stat(DefaultDocsAeroPath); err != nil {
		t.Skipf("shared Docs checkpoint %s not present in this environment", DefaultDocsAeroPath)
	}
	t.Cleanup(ResetDefaultAero)
	ResetDefaultAero()

	m, err := DefaultAero()
	if err != nil {
		t.Fatalf("DefaultAero() failed: %v", err)
	}
	if m.Checkpoint.Version != "0.2-b" {
		t.Fatalf("expected Aero version 0.2-b, got %q", m.Checkpoint.Version)
	}
	if _, ok := m.IntentSpec(ApertureIntentID); !ok {
		t.Fatalf("expected intent %q in Aero 0.2-b checkpoint", ApertureIntentID)
	}
	if _, ok := m.PolicySpec(AperturePolicyID); !ok {
		t.Fatalf("expected policy %q in Aero 0.2-b checkpoint", AperturePolicyID)
	}
	st := DefaultAeroStatus()
	if !st.Available || st.NumIntents < 1 || st.NumPolicies < 1 {
		t.Fatalf("unexpected AeroStatus: %+v", st)
	}
}
