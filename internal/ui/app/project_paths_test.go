package app

import (
	"path/filepath"
	"testing"
)

func TestDefaultProjectsDirForPlatforms(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		goos      string
		xdg       string
		configDir string
		homeDir   string
		want      string
	}{
		{
			name:      "xdg override honored on all OSes",
			goos:      "windows",
			xdg:       "/custom/xdg",
			configDir: "/cfg",
			homeDir:   "/home/user",
			want:      filepath.Join("/custom/xdg", "aperture", "projects"),
		},
		{
			name:      "windows uses UserConfigDir",
			goos:      "windows",
			configDir: "/Users/alice/AppData/Roaming",
			homeDir:   "/Users/alice",
			want:      filepath.Join("/Users/alice/AppData/Roaming", "Aperture", "projects"),
		},
		{
			name:      "darwin uses UserConfigDir",
			goos:      "darwin",
			configDir: "/Users/alice/Library/Application Support",
			homeDir:   "/Users/alice",
			want:      filepath.Join("/Users/alice/Library/Application Support", "Aperture", "projects"),
		},
		{
			name:    "windows falls back to home without .local/share",
			goos:    "windows",
			homeDir: "/Users/alice",
			want:    filepath.Join("/Users/alice", "Aperture", "projects"),
		},
		{
			name:      "linux uses ~/.local/share/aperture/projects",
			goos:      "linux",
			configDir: "/home/alice/.config",
			homeDir:   "/home/alice",
			want:      filepath.Join("/home/alice", ".local", "share", "aperture", "projects"),
		},
		{
			name: "empty dirs fall back to relative .aperture-projects",
			goos: "linux",
			want: filepath.Join(".", ".aperture-projects"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := defaultProjectsDirFor(tc.goos, tc.xdg, tc.configDir, tc.homeDir)
			if got != tc.want {
				t.Fatalf("defaultProjectsDirFor(%q, %q, %q, %q) = %q, want %q",
					tc.goos, tc.xdg, tc.configDir, tc.homeDir, got, tc.want)
			}
		})
	}
}
