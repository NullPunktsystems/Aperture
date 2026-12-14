package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalProjectManageLifecycleAndPathGuards(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "escape.aperture")
	if err := os.WriteFile(outsideFile, []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	orig := filepath.Join(dir, "alpha.aperture")
	if err := os.WriteFile(orig, []byte(`{"name":"alpha"}`), 0o600); err != nil {
		t.Fatalf("write orig: %v", err)
	}

	// Path traversal / outside-dir / symlink-escape guards must fail closed.
	if _, err := RenameLocalProject(dir, outsideFile, "pwned"); err == nil {
		t.Fatal("expected RenameLocalProject to reject outside file")
	}
	if _, err := DuplicateLocalProject(dir, outsideFile); err == nil {
		t.Fatal("expected DuplicateLocalProject to reject outside file")
	}
	if err := DeleteLocalProject(dir, outsideFile); err == nil {
		t.Fatal("expected DeleteLocalProject to reject outside file")
	}
	symlinkEscape := filepath.Join(dir, "symlink-escape.aperture")
	if err := os.Symlink(outsideFile, symlinkEscape); err != nil {
		t.Fatalf("create symlink escape: %v", err)
	}
	if _, err := RenameLocalProject(dir, symlinkEscape, "pwned"); err == nil {
		t.Fatal("expected RenameLocalProject to reject symlink escaping projects dir")
	}
	if _, err := DuplicateLocalProject(dir, symlinkEscape); err == nil {
		t.Fatal("expected DuplicateLocalProject to reject symlink escaping projects dir")
	}
	if err := DeleteLocalProject(dir, symlinkEscape); err == nil {
		t.Fatal("expected DeleteLocalProject to reject symlink escaping projects dir")
	}

	// Duplicate creates alpha-copy.aperture with identical bytes.
	dup1, err := DuplicateLocalProject(dir, orig)
	if err != nil {
		t.Fatalf("DuplicateLocalProject #1: %v", err)
	}
	if filepath.Base(dup1) != "alpha-copy.aperture" {
		t.Fatalf("dup1 base = %q, want alpha-copy.aperture", filepath.Base(dup1))
	}
	dup2, err := DuplicateLocalProject(dir, orig)
	if err != nil {
		t.Fatalf("DuplicateLocalProject #2: %v", err)
	}
	if filepath.Base(dup2) != "alpha-copy-2.aperture" {
		t.Fatalf("dup2 base = %q, want alpha-copy-2.aperture", filepath.Base(dup2))
	}

	// Rename succeeds and refuses colliding names.
	renamed, err := RenameLocalProject(dir, dup1, "Delta Wing Rev2")
	if err != nil {
		t.Fatalf("RenameLocalProject: %v", err)
	}
	if filepath.Base(renamed) != "delta-wing-rev2.aperture" {
		t.Fatalf("renamed base = %q", filepath.Base(renamed))
	}
	if _, err := RenameLocalProject(dir, dup2, "Delta Wing Rev2"); err == nil {
		t.Fatal("expected collision error when renaming over existing project")
	}

	// Delete removes target cleanly.
	if err := DeleteLocalProject(dir, renamed); err != nil {
		t.Fatalf("DeleteLocalProject: %v", err)
	}
	if _, err := os.Stat(renamed); !os.IsNotExist(err) {
		t.Fatalf("expected deleted project gone, stat err = %v", err)
	}
}
