package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func isolateWave5CIEnv(t *testing.T) {
	t.Helper()
	isolateEvalEnv(t)
	t.Setenv("NULLPUNKT_CI_TOKEN", "")
	t.Setenv("NULLPUNKT_SERVICE_TOKEN", "")
	t.Setenv("NULLPUNKT_SERVER_URL", "")
}

func makeWave5CIKeyringOpts(t *testing.T, now time.Time) (ed25519.PublicKey, ed25519.PrivateKey, license.VerifyOptions) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	kid := "ci-svc-test-v1"
	opts := license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring: license.Keyring{
			kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
		},
	}
	return pub, priv, opts
}

func TestWave5CLI_LockedInFreeEvalWithoutToken(t *testing.T) {
	isolateWave5CIEnv(t)
	ctx := context.Background()

	for _, sub := range []string{"ci-sweep", "verify-signoff"} {
		t.Run(sub, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(ctx, []string{sub}, &stdout, &stderr)
			if code != 1 {
				t.Fatalf("%s: exit=%d, want 1 in Free Eval (stdout=%q stderr=%q)", sub, code, stdout.String(), stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("%s: expected empty stdout when locked, got %q", sub, stdout.String())
			}
			gotErr := strings.TrimSuffix(stderr.String(), "\n")
			wantErr := evalgate.FormatCLILockedError(sub, evalgate.ErrLicenseRequired)
			if gotErr != wantErr {
				t.Fatalf("%s: stderr=%q, want %q", sub, gotErr, wantErr)
			}
		})
	}

	t.Run("ci_token_does_not_unlock_unrelated_batch_commands", func(t *testing.T) {
		now := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
		_, priv, opts := makeWave5CIKeyringOpts(t, now)
		tok, err := MintCIServiceToken(priv, CIServiceTokenPayload{
			TokenID:   "tok-ci-only",
			OrgID:     "org-aero",
			Scopes:    []string{"ci:sweep"},
			IssuedAt:  now.Add(-time.Hour).Format(time.RFC3339),
			ExpiresAt: now.Add(time.Hour).Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("mint token: %v", err)
		}
		t.Setenv("NULLPUNKT_CI_TOKEN", tok)
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{"aero", "--ref", "c172"}, &opts, &stdout, &stderr)
		if code == 0 {
			t.Fatalf("expected aero to remain locked without .nplic even when NULLPUNKT_CI_TOKEN is set")
		}
	})
}

func TestWave5CLI_CISweep_ExitCodesDeterminismAndServerHeaders(t *testing.T) {
	isolateWave5CIEnv(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	_, ciPriv, ciOpts := makeWave5CIKeyringOpts(t, now)

	validSweepTok, err := MintCIServiceToken(ciPriv, CIServiceTokenPayload{
		TokenID:       "tok-sweep-01",
		OrgID:         "org-nullpunkt-ci",
		Scopes:        []string{"ci:sweep", "library:read"},
		PinnedVersion: "1.0.",
		IssuedAt:      now.Add(-30 * time.Minute).Format(time.RFC3339),
		ExpiresAt:     now.Add(4 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("mint valid sweep token: %v", err)
	}

	t.Run("exit_0_pass_and_deterministic_json_with_service_token", func(t *testing.T) {
		outFile := filepath.Join(t.TempDir(), "reports", "sweep.json")
		var stdout1, stderr1 bytes.Buffer
		code1 := runWithVerifyOptions(ctx, []string{
			"ci-sweep",
			"--ref", "c172",
			"--mach", "0.25,0.20",
			"--alpha", "8,0,4",
			"--min-ld", "5.0",
			"--require-watertight",
			"--require-service-token",
			"--service-token", validSweepTok,
			"--out", outFile,
		}, &ciOpts, &stdout1, &stderr1)
		if code1 != 0 {
			t.Fatalf("ci-sweep exit=%d want 0 (stderr=%q)", code1, stderr1.String())
		}

		var stdout2, stderr2 bytes.Buffer
		code2 := runWithVerifyOptions(ctx, []string{
			"ci-sweep",
			"--ref", "c172",
			"--mach", "0.20,0.25",
			"--alpha", "0,4,8",
			"--min-ld", "5.0",
			"--require-watertight",
			"--require-service-token",
			"--service-token=" + validSweepTok,
		}, &ciOpts, &stdout2, &stderr2)
		if code2 != 0 {
			t.Fatalf("ci-sweep repeat exit=%d want 0 (stderr=%q)", code2, stderr2.String())
		}
		if stdout1.String() != stdout2.String() {
			t.Fatalf("non-deterministic canonical JSON across runs:\nrun1=%s\nrun2=%s", stdout1.String(), stdout2.String())
		}

		diskBytes, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("read --out file: %v", err)
		}
		if string(diskBytes) != stdout1.String() {
			t.Fatalf("--out file differs from stdout:\ndisk=%q\nstdout=%q", string(diskBytes), stdout1.String())
		}

		var rep CISweepReport
		if err := json.Unmarshal(stdout1.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal CISweepReport: %v", err)
		}
		if rep.Schema != CISweepReportSchema {
			t.Fatalf("schema=%q, want %q", rep.Schema, CISweepReportSchema)
		}
		if rep.CLIVersion != cliVersion {
			t.Fatalf("cli_version=%q, want %q", rep.CLIVersion, cliVersion)
		}
		if rep.Target != "c172" {
			t.Fatalf("target=%q, want c172", rep.Target)
		}
		if rep.AuthMode != "service_token" {
			t.Fatalf("auth_mode=%q, want service_token", rep.AuthMode)
		}
		if !rep.Watertight || !rep.GatesPassed {
			t.Fatalf("expected watertight && gates_passed, got %+v", rep)
		}
		if len(rep.Points) != 6 {
			t.Fatalf("len(points)=%d, want 6", len(rep.Points))
		}
		if rep.MaxLD < 5.0 {
			t.Fatalf("max_ld=%v, want >= 5.0", rep.MaxLD)
		}
	})

	t.Run("exit_1_threshold_failure", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{
			"ci-sweep",
			"--ref", "c172",
			"--mach", "0.20",
			"--alpha", "4",
			"--min-ld", "500.0",
			"--service-token", validSweepTok,
		}, &ciOpts, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("expected exit 1 on min-ld threshold failure, got %d (stderr=%q)", code, stderr.String())
		}
		var rep CISweepReport
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal failure report: %v", err)
		}
		if rep.GatesPassed || len(rep.GateFailures) == 0 {
			t.Fatalf("expected gates_passed=false with gate_failures, got %+v", rep)
		}
	})

	t.Run("exit_2_bad_flags_and_inputs", func(t *testing.T) {
		badCases := [][]string{
			{"ci-sweep", "--service-token", validSweepTok, "--not-a-valid-flag"},
			{"ci-sweep", "--service-token", validSweepTok, "--mach", "abc"},
			{"ci-sweep", "--service-token", validSweepTok, "--alpha", "99"},
			{"ci-sweep", "--service-token", validSweepTok, "--min-ld", "-2"},
			{"ci-sweep", "--service-token", validSweepTok, "--ref", "nonexistent_ref"},
			{"ci-sweep", "--service-token", validSweepTok, "--out", "../escape.json"},
			{"ci-sweep", "--service-token", validSweepTok, "--server-url", "ftp://bad-scheme"},
		}
		for _, args := range badCases {
			var stdout, stderr bytes.Buffer
			code := runWithVerifyOptions(ctx, args, &ciOpts, &stdout, &stderr)
			if code != 2 {
				t.Fatalf("args=%v: exit=%d, want 2 (stderr=%q)", args, code, stderr.String())
			}
		}
	})

	t.Run("exit_3_expired_invalid_wrong_scope_and_pin_mismatch", func(t *testing.T) {
		expiredTok, err := MintCIServiceToken(ciPriv, CIServiceTokenPayload{
			TokenID:   "tok-expired",
			OrgID:     "org-ci",
			Scopes:    []string{"ci:sweep"},
			IssuedAt:  now.Add(-4 * time.Hour).Format(time.RFC3339),
			ExpiresAt: now.Add(-1 * time.Minute).Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("mint expired token: %v", err)
		}
		wrongScopeTok, err := MintCIServiceToken(ciPriv, CIServiceTokenPayload{
			TokenID:   "tok-wrong-scope",
			OrgID:     "org-ci",
			Scopes:    []string{"signoff:verify"},
			IssuedAt:  now.Add(-time.Hour).Format(time.RFC3339),
			ExpiresAt: now.Add(time.Hour).Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("mint wrong-scope token: %v", err)
		}
		wrongPinTok, err := MintCIServiceToken(ciPriv, CIServiceTokenPayload{
			TokenID:       "tok-wrong-pin",
			OrgID:         "org-ci",
			Scopes:        []string{"ci:sweep"},
			PinnedVersion: "9.9.9-lts",
			IssuedAt:      now.Add(-time.Hour).Format(time.RFC3339),
			ExpiresAt:     now.Add(time.Hour).Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("mint wrong-pin token: %v", err)
		}
		_, untrustedPriv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("generate untrusted key: %v", err)
		}
		untrustedTok, err := MintCIServiceToken(untrustedPriv, CIServiceTokenPayload{
			TokenID:   "tok-untrusted",
			OrgID:     "org-ci",
			Scopes:    []string{"ci:sweep"},
			IssuedAt:  now.Add(-time.Hour).Format(time.RFC3339),
			ExpiresAt: now.Add(time.Hour).Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("mint untrusted token: %v", err)
		}

		for name, tok := range map[string]string{
			"expired":     expiredTok,
			"wrong_scope": wrongScopeTok,
			"wrong_pin":   wrongPinTok,
			"untrusted":   untrustedTok,
			"malformed":   "npsvc.not-base64.bad",
		} {
			t.Run(name, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := runWithVerifyOptions(ctx, []string{"ci-sweep", "--mach", "0.20", "--alpha", "2", "--service-token", tok}, &ciOpts, &stdout, &stderr)
				if code != 3 {
					t.Fatalf("%s: exit=%d, want 3 (stderr=%q)", name, code, stderr.String())
				}
			})
		}

		proPath, proOpts := makeTestProLicenseFile(t)
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{"--license", proPath, "ci-sweep", "--mach", "0.20", "--alpha", "2", "--require-service-token"}, &proOpts, &stdout, &stderr)
		if code != 3 {
			t.Fatalf("require-service-token missing token: exit=%d, want 3 (stderr=%q)", code, stderr.String())
		}
	})

	t.Run("httptest_server_bearer_and_version_headers_and_401_403", func(t *testing.T) {
		var hits atomic.Int32
		var gotAuth, gotVer, gotPath string
		var returnStatus atomic.Int32
		returnStatus.Store(http.StatusOK)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			gotAuth = r.Header.Get("Authorization")
			gotVer = r.Header.Get("X-Nullpunkt-CI-Version")
			gotPath = r.URL.Path
			w.WriteHeader(int(returnStatus.Load()))
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		defer srv.Close()

		t.Setenv("NULLPUNKT_CI_TOKEN", validSweepTok)
		t.Setenv("NULLPUNKT_SERVER_URL", srv.URL)

		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{"ci-sweep", "--ref", "c172", "--mach", "0.20", "--alpha", "4"}, &ciOpts, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("server 200 exit=%d, want 0 (stderr=%q)", code, stderr.String())
		}
		if hits.Load() != 1 {
			t.Fatalf("server hits=%d, want 1", hits.Load())
		}
		if gotAuth != "Bearer "+validSweepTok {
			t.Fatalf("Authorization=%q, want %q", gotAuth, "Bearer "+validSweepTok)
		}
		if gotVer != cliVersion {
			t.Fatalf("X-Nullpunkt-CI-Version=%q, want %q", gotVer, cliVersion)
		}
		if gotPath != "/api/v1/ci/verify" {
			t.Fatalf("path=%q, want /api/v1/ci/verify", gotPath)
		}

		for _, status := range []int32{http.StatusUnauthorized, http.StatusForbidden} {
			returnStatus.Store(status)
			var outB, errB bytes.Buffer
			code := runWithVerifyOptions(ctx, []string{"ci-sweep", "--ref", "c172", "--mach", "0.20", "--alpha", "4"}, &ciOpts, &outB, &errB)
			if code != 3 {
				t.Fatalf("server HTTP %d: exit=%d, want 3 (stderr=%q)", status, code, errB.String())
			}
		}
	})
}

func TestWave5CLI_VerifySignOff_BundleDigestsAndTamperDetection(t *testing.T) {
	isolateWave5CIEnv(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 10, 15, 0, 0, 0, time.UTC)

	proPath, proOpts := makeTestProLicenseFile(t)
	signerPub, signerPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate signer key: %v", err)
	}
	_, wrongPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate wrong key: %v", err)
	}
	wrongPub := wrongPriv.Public().(ed25519.PublicKey)

	dir := t.TempDir()
	stepBytes := []byte("ISO-10303-21;\nHEADER;\nFILE_SCHEMA(('AP242_MANAGED_MODEL_BASED_3D_ENGINEERING_MIM_LF'));\nENDSEC;\nDATA;\nENDSEC;\nEND-ISO-10303-21;\n")
	tdpZipBytes := []byte("PK\x03\x04deterministic-tdp-bundle-payload-v1")

	stepPath := filepath.Join(dir, "airframe.step")
	tdpZipPath := filepath.Join(dir, "airframe_TDP.zip")
	if err := os.WriteFile(stepPath, stepBytes, 0o600); err != nil {
		t.Fatalf("write step: %v", err)
	}
	if err := os.WriteFile(tdpZipPath, tdpZipBytes, 0o600); err != nil {
		t.Fatalf("write tdp zip: %v", err)
	}

	stepSHA, tdpSHA, bundleSHA, err := ComputeBundleDigests(stepPath, tdpZipPath)
	if err != nil {
		t.Fatalf("ComputeBundleDigests: %v", err)
	}
	wantStepSum := sha256.Sum256(stepBytes)
	wantTDPSum := sha256.Sum256(tdpZipBytes)
	if stepSHA != hex.EncodeToString(wantStepSum[:]) {
		t.Fatalf("step_sha256=%s, want %x", stepSHA, wantStepSum)
	}
	if tdpSHA != hex.EncodeToString(wantTDPSum[:]) {
		t.Fatalf("tdp_sha256=%s, want %x", tdpSHA, wantTDPSum)
	}
	wantBundleSum := sha256.Sum256([]byte("nullpunkt-design-signoff-v1\nstep:" + stepSHA + "\ntdp:" + tdpSHA + "\n"))
	if bundleSHA != hex.EncodeToString(wantBundleSum[:]) {
		t.Fatalf("bundle_sha256=%s, want %x", bundleSHA, wantBundleSum)
	}

	if _, _, _, err := ComputeBundleDigests("../escape.step", tdpZipPath); err == nil {
		t.Fatalf("expected traversal path in ComputeBundleDigests to fail")
	}

	env, err := SignDesignBundle(stepPath, tdpZipPath, signerPriv, SignDesignOptions{
		ProjectID:  "proj-c172-cert",
		Revision:   "rev-2026-08",
		Standard:   "ISO-9001/AS9100",
		SignerID:   "lead.reviewer@example.org",
		SignerRole: "Lead-Reviewer",
		AuthMethod: SignOffMethodHardware,
		SignedAt:   now,
	})
	if err != nil {
		t.Fatalf("SignDesignBundle: %v", err)
	}
	sigPath := filepath.Join(dir, "signoff.json")
	envRaw, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		t.Fatalf("marshal env: %v", err)
	}
	if err := os.WriteFile(sigPath, envRaw, 0o600); err != nil {
		t.Fatalf("write signoff.json: %v", err)
	}

	pubKeyFile := filepath.Join(dir, "trusted_signer.pub")
	if err := os.WriteFile(pubKeyFile, []byte(base64.StdEncoding.EncodeToString(signerPub)+"\n"), 0o600); err != nil {
		t.Fatalf("write pubkey file: %v", err)
	}

	t.Run("valid_ed25519_signoff_exit_0", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{
			"--license", proPath,
			"verify-signoff",
			"--step", stepPath,
			"--tdp", tdpZipPath,
			"--sig", sigPath,
			"--pubkey", pubKeyFile,
			"--json",
		}, &proOpts, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("verify-signoff exit=%d, want 0 (stderr=%q stdout=%q)", code, stderr.String(), stdout.String())
		}
		var verdict SignOffVerdict
		if err := json.Unmarshal(stdout.Bytes(), &verdict); err != nil {
			t.Fatalf("unmarshal verdict: %v", err)
		}
		if !verdict.Verified || verdict.BundleSHA256 != bundleSHA {
			t.Fatalf("unexpected verdict: %+v", verdict)
		}
	})

	t.Run("valid_with_ci_service_token_and_server_verify", func(t *testing.T) {
		_, ciPriv, ciOpts := makeWave5CIKeyringOpts(t, now)
		verifyTok, err := MintCIServiceToken(ciPriv, CIServiceTokenPayload{
			TokenID:   "tok-signoff-01",
			OrgID:     "org-qa",
			Scopes:    []string{"signoff:verify"},
			IssuedAt:  now.Add(-15 * time.Minute).Format(time.RFC3339),
			ExpiresAt: now.Add(2 * time.Hour).Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("mint signoff token: %v", err)
		}

		var gotBearer string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotBearer = r.Header.Get("Authorization")
			if r.URL.Path != "/api/v1/signoff/verify" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"verified":       true,
				"public_key_b64": base64.StdEncoding.EncodeToString(signerPub),
			})
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{
			"verify-signoff",
			"--step", stepPath,
			"--tdp", tdpZipPath,
			"--sig", sigPath,
			"--server-url", srv.URL,
			"--service-token", verifyTok,
			"--json",
		}, &ciOpts, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("server verify-signoff exit=%d, want 0 (stderr=%q stdout=%q)", code, stderr.String(), stdout.String())
		}
		if gotBearer != "Bearer "+verifyTok {
			t.Fatalf("server Authorization=%q, want %q", gotBearer, "Bearer "+verifyTok)
		}
	})

	t.Run("tampered_step_1byte_exit_3", func(t *testing.T) {
		tamperedSTEP := filepath.Join(dir, "tampered.step")
		mut := append([]byte(nil), stepBytes...)
		mut[len(mut)-5] ^= 0x01
		if err := os.WriteFile(tamperedSTEP, mut, 0o600); err != nil {
			t.Fatalf("write tampered step: %v", err)
		}
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{
			"--license", proPath,
			"verify-signoff",
			"--step", tamperedSTEP,
			"--tdp", tdpZipPath,
			"--sig", sigPath,
			"--pubkey", base64.StdEncoding.EncodeToString(signerPub),
			"--json",
		}, &proOpts, &stdout, &stderr)
		if code != 3 {
			t.Fatalf("tampered STEP exit=%d, want 3 (stdout=%q)", code, stdout.String())
		}
	})

	t.Run("tampered_tdp_1byte_exit_3", func(t *testing.T) {
		tamperedTDP := filepath.Join(dir, "tampered_TDP.zip")
		mut := append([]byte(nil), tdpZipBytes...)
		mut[len(mut)-1] ^= 0x01
		if err := os.WriteFile(tamperedTDP, mut, 0o600); err != nil {
			t.Fatalf("write tampered tdp: %v", err)
		}
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{
			"--license", proPath,
			"verify-signoff",
			"--step", stepPath,
			"--tdp", tamperedTDP,
			"--sig", sigPath,
			"--pubkey", base64.StdEncoding.EncodeToString(signerPub),
		}, &proOpts, &stdout, &stderr)
		if code != 3 {
			t.Fatalf("tampered TDP exit=%d, want 3", code)
		}
	})

	t.Run("wrong_public_key_and_untrusted_key_exit_3", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{
			"--license", proPath,
			"verify-signoff",
			"--step", stepPath,
			"--tdp", tdpZipPath,
			"--sig", sigPath,
			"--pubkey", base64.StdEncoding.EncodeToString(wrongPub),
		}, &proOpts, &stdout, &stderr)
		if code != 3 {
			t.Fatalf("wrong pubkey exit=%d, want 3", code)
		}

		stdout.Reset()
		stderr.Reset()
		code = runWithVerifyOptions(ctx, []string{
			"--license", proPath,
			"verify-signoff",
			"--step", stepPath,
			"--tdp", tdpZipPath,
			"--sig", sigPath,
		}, &proOpts, &stdout, &stderr)
		if code != 3 {
			t.Fatalf("omitted pubkey without --allow-embedded-key exit=%d, want 3", code)
		}
	})

	t.Run("tdp_directory_manifest_sign_and_tamper", func(t *testing.T) {
		tdpDir := filepath.Join(dir, "unpacked_tdp")
		if err := os.MkdirAll(filepath.Join(tdpDir, "sheets"), 0o755); err != nil {
			t.Fatalf("mkdir tdpDir: %v", err)
		}
		sheetPath := filepath.Join(tdpDir, "sheets", "wing_rib_01.svg")
		bomPath := filepath.Join(tdpDir, "bom.csv")
		if err := os.WriteFile(sheetPath, []byte("<svg>rib-01</svg>\n"), 0o600); err != nil {
			t.Fatalf("write sheet: %v", err)
		}
		if err := os.WriteFile(bomPath, []byte("part,mass_kg\nrib_01,1.25\n"), 0o600); err != nil {
			t.Fatalf("write bom: %v", err)
		}

		dirEnv, err := SignDesignBundle(stepPath, tdpDir, signerPriv, SignDesignOptions{
			ProjectID:  "proj-c172-dir",
			Revision:   "rev-dir-01",
			SignerID:   "qa@example.org",
			SignerRole: "Lead-Reviewer",
			SignedAt:   now,
		})
		if err != nil {
			t.Fatalf("SignDesignBundle dir: %v", err)
		}
		dirSigPath := filepath.Join(dir, "signoff_dir.json")
		rawDirEnv, _ := json.Marshal(dirEnv)
		if err := os.WriteFile(dirSigPath, rawDirEnv, 0o600); err != nil {
			t.Fatalf("write dirSigPath: %v", err)
		}

		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{
			"--license", proPath,
			"verify-signoff",
			"--step", stepPath,
			"--tdp", tdpDir,
			"--sig", dirSigPath,
			"--allow-embedded-key",
		}, &proOpts, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("valid TDP directory verify exit=%d, want 0 (stderr=%q)", code, stderr.String())
		}

		if err := os.WriteFile(bomPath, []byte("part,mass_kg\nrib_01,9.99\n"), 0o600); err != nil {
			t.Fatalf("tamper bom: %v", err)
		}
		stdout.Reset()
		stderr.Reset()
		code = runWithVerifyOptions(ctx, []string{
			"--license", proPath,
			"verify-signoff",
			"--step", stepPath,
			"--tdp", tdpDir,
			"--sig", dirSigPath,
			"--allow-embedded-key",
		}, &proOpts, &stdout, &stderr)
		if code != 3 {
			t.Fatalf("tampered TDP directory verify exit=%d, want 3", code)
		}
	})

	t.Run("missing_required_flags_exit_2", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runWithVerifyOptions(ctx, []string{"--license", proPath, "verify-signoff", "--step", stepPath}, &proOpts, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("missing flags exit=%d, want 2", code)
		}
	})
}
