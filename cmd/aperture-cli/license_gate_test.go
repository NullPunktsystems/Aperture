package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func makeTestProLicenseFile(t *testing.T) (string, license.VerifyOptions) {
	t.Helper()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	kid := "cli-pro-test-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:     "LIC-CLI-PRO-001",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	})
	if err != nil {
		t.Fatalf("sign license: %v", err)
	}
	licPath := filepath.Join(t.TempDir(), "pro.nplic")
	if err := os.WriteFile(licPath, raw, 0o600); err != nil {
		t.Fatalf("write license: %v", err)
	}
	opts := license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring: license.Keyring{
			kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
		},
	}
	return licPath, opts
}

func isolateEvalEnv(t *testing.T) string {
	t.Helper()
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("NULLPUNKT_LICENSE", "")
	return xdg
}

func TestApertureCLI_FreeCommandsUnlockedInEval(t *testing.T) {
	isolateEvalEnv(t)
	ctx := context.Background()

	cases := []struct {
		name      string
		args      []string
		wantOut   string
		wantErr   string
		checkBoth bool
	}{
		{name: "version", args: []string{"version"}, wantOut: "aperture-cli "},
		{name: "--version", args: []string{"--version"}, wantOut: "aperture-cli "},
		{name: "-v", args: []string{"-v"}, wantOut: "aperture-cli "},
		{name: "help", args: []string{"help"}, wantErr: "Usage:"},
		{name: "--help", args: []string{"--help"}, wantErr: "Usage:"},
		{name: "-h", args: []string{"-h"}, wantErr: "Usage:"},
		{name: "license status", args: []string{"license", "status"}, checkBoth: true},
		{name: "info", args: []string{"info", "--ref", "c172"}, wantOut: `"main_wing"`},
		{name: "validate", args: []string{"validate", "--ref", "c172"}, wantOut: "{"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(ctx, tc.args, &stdout, &stderr)
			if code != 0 {
				t.Fatalf("args=%v: exit=%d want 0 (stdout=%q stderr=%q)", tc.args, code, stdout.String(), stderr.String())
			}
			if tc.wantOut != "" && !strings.Contains(stdout.String(), tc.wantOut) {
				t.Fatalf("args=%v: stdout %q missing %q", tc.args, stdout.String(), tc.wantOut)
			}
			if tc.wantErr != "" && !strings.Contains(stderr.String(), tc.wantErr) {
				t.Fatalf("args=%v: stderr %q missing %q", tc.args, stderr.String(), tc.wantErr)
			}
			if tc.checkBoth && stdout.Len() == 0 && stderr.Len() == 0 {
				t.Fatalf("args=%v: expected output on stdout or stderr", tc.args)
			}
		})
	}
}

func TestApertureCLI_BatchCommandsLockedInEval(t *testing.T) {
	isolateEvalEnv(t)
	ctx := context.Background()

	batchCommands := []string{
		"plugin",
		"import-step",
		"check-clash",
		"bom",
		"aero",
		"trim",
		"mission",
		"render",
		"video",
		"mechatronics",
		"hwapi",
		"controller",
		"blueprint",
		"tdp",
		"optimize",
		"export",
		"evo",
		"materials",
		"self-check",
		"vv",
	}

	for _, sub := range batchCommands {
		t.Run(sub, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(ctx, []string{sub}, &stdout, &stderr)
			if code == 0 {
				t.Fatalf("subcommand %q: expected non-zero exit in Free Eval, got 0 (stdout=%q)", sub, stdout.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("subcommand %q: expected empty stdout when locked, got %q", sub, stdout.String())
			}
			errLine := strings.TrimSuffix(stderr.String(), "\n")
			if errLine == "" {
				t.Fatalf("subcommand %q: expected stderr lock message, got empty", sub)
			}
			if strings.Contains(errLine, "\n") {
				t.Fatalf("subcommand %q: expected single-line stderr message, got multi-line %q", sub, stderr.String())
			}
			want := evalgate.FormatCLILockedError(sub, evalgate.ErrLicenseRequired)
			if errLine != want {
				t.Fatalf("subcommand %q: stderr=%q, want %q", sub, errLine, want)
			}
			for _, tok := range []string{"--license", "NULLPUNKT_LICENSE", "~/.config/nullpunkt/license.nplic"} {
				if !strings.Contains(errLine, tok) {
					t.Fatalf("subcommand %q: stderr %q missing %q", sub, errLine, tok)
				}
			}
		})
	}

	t.Run("unknown_subcommand_not_license_error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"not-a-real-subcommand"}, &stdout, &stderr)
		if code == 0 {
			t.Fatalf("expected non-zero exit for unknown subcommand")
		}
		if !strings.Contains(stderr.String(), "unknown subcommand") {
			t.Fatalf("expected unknown subcommand error, got %q", stderr.String())
		}
	})
}

func TestApertureCLI_BatchCommandsUnlockWithProLicenseAndReload(t *testing.T) {
	xdg := isolateEvalEnv(t)
	ctx := context.Background()
	proPath, opts := makeTestProLicenseFile(t)

	// 1. --license flag before subcommand unlocks batch CLI command.
	t.Run("flag_before_subcommand", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{"--license", proPath, "aero", "--ref", "c172", "--mach", "0.2", "--alpha", "2.0"}, &opts, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("expected aero to succeed with --license, exit=%d stderr=%q", code, stderr.String())
		}
		if stdout.Len() == 0 {
			t.Fatalf("expected non-empty aero output on stdout")
		}
	})

	// 2. --license flag after subcommand unlocks batch CLI command.
	t.Run("flag_after_subcommand", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{"aero", "--ref", "c172", "--mach", "0.2", "--alpha", "2.0", "--license=" + proPath}, &opts, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("expected aero to succeed with trailing --license, exit=%d stderr=%q", code, stderr.String())
		}
		if stdout.Len() == 0 {
			t.Fatalf("expected non-empty aero output on stdout")
		}
	})

	// 3. NULLPUNKT_LICENSE env var unlocks batch CLI command.
	t.Run("env_var_unlock", func(t *testing.T) {
		t.Setenv("NULLPUNKT_LICENSE", proPath)
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{"aero", "--ref", "c172", "--mach", "0.2", "--alpha", "2.0"}, &opts, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("expected aero to succeed with NULLPUNKT_LICENSE, exit=%d stderr=%q", code, stderr.String())
		}
		if stdout.Len() == 0 {
			t.Fatalf("expected non-empty aero output on stdout")
		}
	})

	// 4. Offline reload picks up newly placed disk license file without restart.
	t.Run("offline_reload_updates_gate", func(t *testing.T) {
		t.Setenv("NULLPUNKT_LICENSE", "")
		st0 := evalgate.InitFromDiscovery("")
		if st0.Code != license.CodeNoLicense {
			t.Fatalf("expected ERR_NO_LICENSE before file exists, got %+v", st0)
		}
		xdgLicPath := filepath.Join(xdg, "nullpunkt", "license.nplic")
		if err := os.MkdirAll(filepath.Dir(xdgLicPath), 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(xdgLicPath, []byte("not-a-valid-nplic"), 0o600); err != nil {
			t.Fatalf("write invalid license: %v", err)
		}
		st1 := evalgate.Reload()
		if st1.Code == license.CodeNoLicense || st1.Unlocked {
			t.Fatalf("expected Reload() to detect newly written invalid file and stay locked, got %+v", st1)
		}
	})
}

func TestApertureCLI_HybridTrialAndAirGappedTiers(t *testing.T) {
	isolateEvalEnv(t)
	ctx := context.Background()

	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "cli-hybrid-v1"
	writeLic := func(name string, p license.Payload) string {
		raw, err := license.Sign(priv, kid, p)
		if err != nil {
			t.Fatalf("sign %s: %v", name, err)
		}
		path := filepath.Join(t.TempDir(), name+".nplic")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return path
	}
	optsAt := func(at time.Time) license.VerifyOptions {
		return license.VerifyOptions{
			Now:       at,
			BuildTime: now.Add(-48 * time.Hour),
			Keyring: license.Keyring{
				kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
			},
		}
	}

	trialProPath := writeLic("trial_pro", license.Payload{
		LicenseID:  "LIC-CLI-TRIAL-PRO",
		Tier:       license.TierTrialPro,
		Seats:      1,
		IssuedAt:   now.Format(time.RFC3339),
		ValidUntil: now.Add(14 * 24 * time.Hour).Format(time.RFC3339),
		AccountID:  "usr_cli_trial",
	})
	trialEntPath := writeLic("trial_ent", license.Payload{
		LicenseID:     "LIC-CLI-TRIAL-ENT",
		Tier:          license.TierTrialEnt,
		Seats:         4,
		IssuedAt:      now.Format(time.RFC3339),
		ValidUntil:    now.Add(30 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: true,
		AccountID:     "usr_cli_ent",
		OrgID:         "org_cli_ent",
	})
	airgapPath := writeLic("airgap_pro", license.Payload{
		LicenseID:  "LIC-CLI-AIRGAP",
		Tier:       license.TierPro,
		Seats:      1,
		IssuedAt:   now.Format(time.RFC3339),
		ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
	})

	t.Run("active_trial_pro_unlocks_batch_cli", func(t *testing.T) {
		opts := optsAt(now.Add(24 * time.Hour))
		var stdout, stderr bytes.Buffer
		if code := runWithVerifyOptions(ctx, []string{"--license", trialProPath, "aero", "--ref", "c172", "--mach", "0.2", "--alpha", "2.0"}, &opts, &stdout, &stderr); code != 0 {
			t.Fatalf("expected trial_pro to unlock aero, exit=%d stderr=%q", code, stderr.String())
		}
	})

	t.Run("expired_trial_pro_blocks_batch_cli", func(t *testing.T) {
		opts := optsAt(now.Add(15 * 24 * time.Hour))
		var stdout, stderr bytes.Buffer
		if code := runWithVerifyOptions(ctx, []string{"--license", trialProPath, "aero", "--ref", "c172", "--mach", "0.2", "--alpha", "2.0"}, &opts, &stdout, &stderr); code == 0 {
			t.Fatalf("expected expired trial_pro to block aero, stdout=%q", stdout.String())
		}
	})

	t.Run("active_trial_ent_unlocks_batch_cli", func(t *testing.T) {
		opts := optsAt(now.Add(24 * time.Hour))
		var stdout, stderr bytes.Buffer
		if code := runWithVerifyOptions(ctx, []string{"--license", trialEntPath, "aero", "--ref", "c172", "--mach", "0.2", "--alpha", "2.0"}, &opts, &stdout, &stderr); code != 0 {
			t.Fatalf("expected trial_ent to unlock aero, exit=%d stderr=%q", code, stderr.String())
		}
	})

	t.Run("airgapped_static_nplic_unlocks_batch_cli", func(t *testing.T) {
		opts := optsAt(now.Add(24 * time.Hour))
		var stdout, stderr bytes.Buffer
		if code := runWithVerifyOptions(ctx, []string{"--license", airgapPath, "aero", "--ref", "c172", "--mach", "0.2", "--alpha", "2.0"}, &opts, &stdout, &stderr); code != 0 {
			t.Fatalf("expected air-gapped static .nplic to unlock aero, exit=%d stderr=%q", code, stderr.String())
		}
	})
}
