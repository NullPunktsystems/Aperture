package livebackend

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestSecurity_SEC_APT_001_ExportPathConfinementAndPartSanitization(t *testing.T) {
	lb := New()
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ctx := context.Background()

	// 1. Path traversal in output_path must be rejected for blueprint & project exports.
	for _, fn := range []struct {
		name string
		call func(string) error
	}{
		{"blueprint_export_sheet", func(p string) error {
			_, err := lb.handleBlueprintExportSheet(ctx, m, map[string]any{"output_path": p, "format": "svg"})
			return err
		}},
		{"blueprint_export_step", func(p string) error {
			_, err := lb.handleBlueprintExportSTEP(ctx, m, map[string]any{"output_path": p})
			return err
		}},
		{"project_export", func(p string) error {
			_, err := lb.handleProjectExport(ctx, m, map[string]any{"output_path": p, "format": "stl"})
			return err
		}},
		{"data_export", func(p string) error {
			_, err := lb.handleDataExport(ctx, m, map[string]any{"output_path": p, "format": "csv"})
			return err
		}},
	} {
		if err := fn.call("/tmp/../../etc/evil-aperture-test.out"); err == nil {
			t.Errorf("%s accepted path traversal output_path", fn.name)
		}
	}

	// 2. Untrusted Meta.ID with path traversal must not escape output_dir in CNC DXF export.
	badM, _ := m.Clone()
	badM.Meta.ID = "../../escape"
	outDir := filepath.Join(t.TempDir(), "cnc-out")
	res, err := lb.handleBlueprintExportCNCDXF(ctx, badM, map[string]any{"output_dir": outDir})
	if err != nil {
		t.Fatalf("handleBlueprintExportCNCDXF with sanitized Meta.ID failed: %v", err)
	}
	files, _ := res.(map[string]any)["files"].([]string)
	if len(files) != 1 {
		t.Fatalf("expected 1 exported DXF file, got %v", files)
	}
	rel, relErr := filepath.Rel(outDir, files[0])
	if relErr != nil || filepath.IsAbs(rel) || rel == ".." || len(rel) >= 2 && rel[:2] == ".." {
		t.Fatalf("CWE-22 escape: exported file %q escaped outDir %q (rel=%q)", files[0], outDir, rel)
	}
}

func TestSecurity_SEC_APT_002_LiveryPNGPathBoundsAndSymlink(t *testing.T) {
	lb := New()
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ctx := context.Background()
	dir := t.TempDir()

	// Symlink must be rejected.
	realFile := filepath.Join(dir, "real.png")
	if err := os.WriteFile(realFile, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 0o600); err != nil {
		t.Fatal(err)
	}
	symFile := filepath.Join(dir, "sym.png")
	if err := os.Symlink(realFile, symFile); err != nil {
		t.Fatal(err)
	}
	_, err = lb.handleLiveryAddLogoDecal(ctx, m, map[string]any{
		"kind":     "custom_png_logo",
		"png_path": symFile,
	})
	if err == nil {
		t.Fatalf("expected symlink png_path to be rejected")
	}

	// Non-PNG file must be rejected.
	nonPNG := filepath.Join(dir, "fake.png")
	if err := os.WriteFile(nonPNG, []byte("not a png"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = lb.handleLiveryAddLogoDecal(ctx, m, map[string]any{
		"kind":     "custom_png_logo",
		"png_path": nonPNG,
	})
	if err == nil {
		t.Fatalf("expected non-PNG file to be rejected")
	}
}
