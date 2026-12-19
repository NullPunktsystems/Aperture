package app

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWave18SyubilClampNaNAndSymlinks(t *testing.T) {
	if got := clampWave6(math.NaN(), -2.0, 5.0); got != -2.0 {
		t.Fatalf("clampWave6(NaN) = %v, want -2.0", got)
	}
	if got := clampFinite(math.NaN(), 1.0, 9.0, math.NaN()); got != 1.0 {
		t.Fatalf("clampFinite(NaN, NaN) = %v, want 1.0", got)
	}

	dir := t.TempDir()
	realTpl := filepath.Join(dir, "real.json")
	if err := os.WriteFile(realTpl, []byte(`{"id":"real","name":"Real","kind":"aircraft"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	linkTpl := filepath.Join(dir, "link.json")
	if err := os.Symlink(realTpl, linkTpl); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, err := readAndValidateTemplateFile(linkTpl, "link"); err == nil || !strings.Contains(err.Error(), "symlinks") {
		t.Fatalf("expected symlink rejection on template, got %v", err)
	}

	outsideDir := t.TempDir()
	outsideProj := filepath.Join(outsideDir, "secret.aperture")
	if err := os.WriteFile(outsideProj, []byte("vault"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkProj := filepath.Join(dir, "sym.aperture")
	if err := os.Symlink(outsideProj, linkProj); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, err := DuplicateLocalProject(dir, linkProj); err == nil {
		t.Fatal("expected DuplicateLocalProject to refuse symlink escaping projectsDir")
	}
	realProj := filepath.Join(dir, "base.aperture")
	if err := os.WriteFile(realProj, []byte("vault"), 0o600); err != nil {
		t.Fatal(err)
	}
	dupPath, err := DuplicateLocalProject(dir, realProj)
	if err != nil {
		t.Fatalf("DuplicateLocalProject regular file failed: %v", err)
	}
	if _, err := os.Stat(dupPath); err != nil {
		t.Fatalf("expected duplicated file at %q: %v", dupPath, err)
	}
}
