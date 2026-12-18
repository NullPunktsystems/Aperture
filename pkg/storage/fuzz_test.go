package storage

import (
	"path/filepath"
	"strings"
	"testing"
)

func FuzzApertureBundleAndVault(f *testing.F) {
	f.Add([]byte(`{"schema":"aperture.project.bundle.v1","manifest":{"schema":"aperture.project.v1","name":"demo","aircraft_file":"aircraft.json"},"aircraft":{"schema":"aperture.aircraft.v1","meta":{"name":"demo"}}}`), "aircraft.json")
	f.Add([]byte(`{"schema":"aperture.project.bundle.v1","manifest":{"aircraft_file":"../../etc/passwd"},"aircraft":{"schema":"aperture.aircraft.v1"}}`), "../../etc/passwd")
	f.Add([]byte("APERTURE_VAULT_V1\x00\x01\x02\x03"), "/etc/passwd")
	f.Add([]byte(`{}`), "airfoils/naca2412.dat")
	f.Add([]byte{}, "")

	baseDir := f.TempDir()

	f.Fuzz(func(t *testing.T, raw []byte, relPath string) {
		if len(raw) > 256*1024 || len(relPath) > 512 {
			return
		}
		_, _ = UnmarshalProjectBundle(raw)
		_ = IsEncryptedVault(raw)
		_, _ = ParseVaultHeader(raw)

		if resolved, err := resolveProjectFile(baseDir, relPath); err == nil {
			rel, relErr := filepath.Rel(baseDir, resolved)
			if relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				t.Fatalf("CWE-22 path escape allowed for %q -> %q", relPath, resolved)
			}
		}
	})
}
