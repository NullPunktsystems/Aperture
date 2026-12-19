package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmitPackagingManifestCLI(t *testing.T) {
	if outDir := strings.TrimSpace(os.Getenv("APERTURE_PACKAGING_OUT_DIR")); outDir != "" {
		targetOS := strings.TrimSpace(os.Getenv("APERTURE_PACKAGING_OS"))
		targetArch := strings.TrimSpace(os.Getenv("APERTURE_PACKAGING_ARCH"))
		ver := strings.TrimSpace(os.Getenv("APERTURE_PACKAGING_VERSION"))
		if _, err := EmitPackagingManifestFiles(targetOS, targetArch, ver, outDir); err != nil {
			t.Fatalf("EmitPackagingManifestFiles(%s/%s, %s): %v", targetOS, targetArch, ver, err)
		}
		return
	}

	cases := []struct {
		goos      string
		goarch    string
		wantFiles []string
		wantSub   string
	}{
		{
			goos:      "linux",
			goarch:    "amd64",
			wantFiles: []string{"systems.nullpunkt.aperture.desktop", "systems.nullpunkt.aperture.xml", "packaging-manifest.json"},
			wantSub:   "*.vsp3",
		},
		{
			goos:      "darwin",
			goarch:    "arm64",
			wantFiles: []string{"Info.plist", "packaging-manifest.json"},
			wantSub:   "systems.nullpunkt.aperture.vsp3",
		},
		{
			goos:      "windows",
			goarch:    "amd64",
			wantFiles: []string{"AppxManifest.xml", "packaging-manifest.json"},
			wantSub:   "<uap:FileType>.vsp3</uap:FileType>",
		},
	}

	for _, tc := range cases {
		t.Run(tc.goos+"_"+tc.goarch, func(t *testing.T) {
			dir := t.TempDir()
			m, err := EmitPackagingManifestFiles(tc.goos, tc.goarch, "v1.5.0", dir)
			if err != nil {
				t.Fatalf("EmitPackagingManifestFiles: %v", err)
			}
			if m.Version != "1.5.0" {
				t.Fatalf("version = %q, want 1.5.0", m.Version)
			}
			var combined strings.Builder
			for _, f := range tc.wantFiles {
				raw, err := os.ReadFile(filepath.Join(dir, f))
				if err != nil {
					t.Fatalf("missing emitted file %s: %v", f, err)
				}
				combined.Write(raw)
			}
			if !strings.Contains(combined.String(), tc.wantSub) {
				t.Fatalf("emitted manifest for %s missing %q", tc.goos, tc.wantSub)
			}
		})
	}
}
