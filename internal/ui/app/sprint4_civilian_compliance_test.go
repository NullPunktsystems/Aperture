//go:build !internal_research

package app_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
)

func repoRootForSprint4Test(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func TestSprint4_CommercialHardwareCatalogCleanliness(t *testing.T) {
	cat := hardware.Catalog()
	if len(cat) == 0 {
		t.Fatal("hardware.Catalog() returned empty catalog")
	}
	forbidden := regexp.MustCompile(`(?i)missile|ordnance|weapon|bomb|pylon|tactical|ram_absorber|stealth`)
	seen := make(map[string]bool, len(cat))
	for _, entry := range cat {
		seen[entry.ID] = true
		if entry.Category == hardware.CategoryWeapons {
			t.Errorf("commercial catalog contains weapons-category item %q", entry.ID)
		}
		if forbidden.MatchString(entry.ID) || forbidden.MatchString(entry.Name) || forbidden.MatchString(entry.Notes) {
			t.Errorf("commercial catalog entry %q (%q) matched forbidden military/stealth pattern", entry.ID, entry.Name)
		}
	}
	for _, required := range []string{
		"payload_pod_standard",
		"sensor_fairing_eo",
		"camera_gimbal_stabilized",
		"aux_fuel_battery_pod",
	} {
		if !seen[required] {
			t.Errorf("commercial catalog missing civilian replacement item %q", required)
		}
	}
}

func TestSprint4_CommercialManifestMCPAndCLIHelpCleanliness(t *testing.T) {
	forbidden := regexp.MustCompile(`(?i)\b(f16|5thgen|rcs|isar|stealth|lidar_stealth)\b|MIL-DTL-31000B`)

	presetsRaw, err := json.Marshal(manifest.Presets())
	if err != nil {
		t.Fatalf("marshal presets: %v", err)
	}
	if m := forbidden.FindString(string(presetsRaw)); m != "" {
		t.Errorf("commercial manifest.Presets() leaked forbidden token %q", m)
	}

	mDefault, err := manifest.LoadDefault()
	if err != nil {
		t.Fatalf("manifest.LoadDefault: %v", err)
	}
	cmdRaw, err := json.Marshal(mDefault.Commands)
	if err != nil {
		t.Fatalf("marshal commands: %v", err)
	}
	if m := forbidden.FindString(string(cmdRaw)); m != "" {
		t.Errorf("commercial manifest.LoadDefault().Commands leaked forbidden token %q", m)
	}

	toolsRaw, err := json.Marshal(mcp.ToolSchemaRegistry())
	if err != nil {
		t.Fatalf("marshal MCP tools: %v", err)
	}
	if m := forbidden.FindString(string(toolsRaw)); m != "" {
		t.Errorf("commercial mcp.ToolSchemaRegistry() leaked forbidden token %q", m)
	}

	root := repoRootForSprint4Test(t)
	tmpDir := t.TempDir()
	cliBin := filepath.Join(tmpDir, "aperture-cli")
	buildArgs := []string{"build"}
	if ld := strings.TrimSpace(os.Getenv("NULLPUNKT_BUILD_LDFLAGS")); ld != "" {
		buildArgs = append(buildArgs, "-ldflags", ld)
	}
	buildArgs = append(buildArgs, "-o", cliBin, "./cmd/aperture-cli")
	buildCmd := exec.Command("go", buildArgs...)
	buildCmd.Dir = root
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/aperture-cli failed: %v\n%s", err, string(out))
	}

	helpOut, err := exec.Command(cliBin, "--help").CombinedOutput()
	if err != nil {
		t.Fatalf("aperture-cli --help failed: %v\n%s", err, string(helpOut))
	}
	if m := forbidden.FindString(string(helpOut)); m != "" {
		t.Errorf("commercial aperture-cli --help leaked forbidden token %q:\n%s", m, string(helpOut))
	}
}

func TestSprint4_CommercialBinaryStringsAudit(t *testing.T) {
	root := repoRootForSprint4Test(t)
	tmpDir := t.TempDir()
	ldflags := strings.TrimSpace(os.Getenv("NULLPUNKT_BUILD_LDFLAGS"))

	forbiddenTokens := []string{
		"MIL-DTL-31000B",
		"5thgen_stealth",
		"f16_tp1538",
		"aim120",
		"gbu31",
		"gun_m61",
		"ram_absorber",
		"lidar_stealth_analyze",
		"radar_bvr_engagement",
		"Have Glass V",
		"Carbonyl-Iron Silicone RAM",
		"Stealth X-Band Advisor",
		"Weapons Bay",
		"Weapons & Gear",
		"Weapons & Pods",
		"Min Radar (RCS)",
		"Deep Stealth",
		"Stealth V-Tail",
		"BVR Delta",
		"RAM/Stealth",
	}

	for _, target := range []struct {
		name string
		pkg  string
	}{
		{"aperture-cli", "./cmd/aperture-cli"},
		{"aperture", "./cmd/aperture"},
	} {
		t.Run(target.name, func(t *testing.T) {
			outBin := filepath.Join(tmpDir, target.name)
			args := []string{"build"}
			if ldflags != "" {
				args = append(args, "-ldflags", ldflags)
			}
			args = append(args, "-o", outBin, target.pkg)
			cmd := exec.Command("go", args...)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go build %s failed: %v\n%s", target.pkg, err, string(out))
			}

			raw, err := os.ReadFile(outBin)
			if err != nil {
				t.Fatalf("read built binary %s: %v", outBin, err)
			}
			lower := bytes.ToLower(raw)
			for _, tok := range forbiddenTokens {
				if bytes.Contains(lower, bytes.ToLower([]byte(tok))) {
					t.Errorf("commercial binary %s leaked forbidden string %q", target.name, tok)
				}
			}
		})
	}
}
