package mcp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverIDESocketIn(t *testing.T) {
	t.Parallel()

	t.Run("prefers runtimeDir over tempDir", func(t *testing.T) {
		t.Parallel()
		rtDir := t.TempDir()
		tmpDir := t.TempDir()
		want := filepath.Join(rtDir, "aperture", "ide-101.sock")
		if err := os.MkdirAll(filepath.Dir(want), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(want, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := discoverIDESocketIn("linux", rtDir, tmpDir, 1000)
		if err != nil {
			t.Fatalf("discoverIDESocketIn: %v", err)
		}
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("finds per-uid fallback under tempDir on unix", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		want := filepath.Join(tmpDir, "aperture-1000", "ide-202.sock")
		if err := os.MkdirAll(filepath.Dir(want), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(want, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := discoverIDESocketIn("darwin", "", tmpDir, 1000)
		if err != nil {
			t.Fatalf("discoverIDESocketIn: %v", err)
		}
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("finds aperture-local dir under tempDir on windows", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		want := filepath.Join(tmpDir, "aperture-local", "ide-303.sock")
		if err := os.MkdirAll(filepath.Dir(want), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(want, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := discoverIDESocketIn("windows", "", tmpDir, -1)
		if err != nil {
			t.Fatalf("discoverIDESocketIn: %v", err)
		}
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("falls back to aperture dir under tempDir on windows", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		want := filepath.Join(tmpDir, "aperture", "ide-304.sock")
		if err := os.MkdirAll(filepath.Dir(want), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(want, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := discoverIDESocketIn("windows", "", tmpDir, -1)
		if err != nil {
			t.Fatalf("discoverIDESocketIn: %v", err)
		}
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("returns error when no socket exists", func(t *testing.T) {
		t.Parallel()
		if _, err := discoverIDESocketIn("linux", t.TempDir(), t.TempDir(), 1000); err == nil {
			t.Fatal("expected error when no socket exists")
		}
	})
}
