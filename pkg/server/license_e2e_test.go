package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func TestLicenseStdioAndServerEnforcement(t *testing.T) {
	now := time.Now().UTC()
	pubA, privA, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen A: %v", err)
	}
	pubB, privB, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen B: %v", err)
	}
	kr := license.Keyring{
		"pro-test-v1":    {KID: "pro-test-v1", PubKey: pubA, KeyClass: license.KeyClassOnlinePro},
		"master-test-v1": {KID: "master-test-v1", PubKey: pubB, KeyClass: license.KeyClassOfflineMaster},
	}
	vOpts := license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-24 * time.Hour),
		Keyring:   kr,
	}
	tmp := t.TempDir()

	writeSigned := func(name, kid string, priv ed25519.PrivateKey, p license.Payload) string {
		t.Helper()
		raw, err := license.Sign(priv, kid, p)
		if err != nil {
			t.Fatalf("sign %s: %v", name, err)
		}
		path := filepath.Join(tmp, name)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return path
	}

	// 1. Online Pro .nplic (server_enabled=false) must be REFUSED by aperture-server.
	proPath := writeSigned("pro.nplic", "pro-test-v1", privA, license.Payload{
		LicenseID:     "LIC-PRO-SRV-01",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Add(-time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(30 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	})
	if srv, err := New(Config{
		ListenAddr:        "127.0.0.1:0",
		DataDir:           filepath.Join(tmp, "data-pro"),
		RequireLicense:    true,
		LicensePath:       proPath,
		LicenseVerifyOpts: vOpts,
	}); err == nil {
		_ = srv.Close()
		t.Fatalf("aperture-server must refuse online Pro license (server_enabled=false)")
	}

	// 2. Forged Key-A Enterprise .nplic must be REFUSED with ERR_KEY_SCOPE_VIOLATION.
	forgedEntPath := writeSigned("forged_ent.nplic", "pro-test-v1", privA, license.Payload{
		LicenseID:     "LIC-FORGED-ENT-01",
		Tier:          license.TierEnterprise,
		Seats:         25,
		IssuedAt:      now.Add(-time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: true,
	})
	if st := license.VerifyFile(forgedEntPath, vOpts); st.Code != license.CodeKeyScopeViolation {
		t.Fatalf("expected %s for Key-A Enterprise forgery, got %+v", license.CodeKeyScopeViolation, st)
	}
	if srv, err := New(Config{
		ListenAddr:        "127.0.0.1:0",
		DataDir:           filepath.Join(tmp, "data-forged"),
		RequireLicense:    true,
		LicensePath:       forgedEntPath,
		LicenseVerifyOpts: vOpts,
	}); err == nil {
		_ = srv.Close()
		t.Fatalf("aperture-server must refuse Key-A forged Enterprise license")
	} else if !strings.Contains(err.Error(), string(license.CodeKeyScopeViolation)) {
		t.Fatalf("expected ERR_KEY_SCOPE_VIOLATION in server error, got: %v", err)
	}

	// 3. Offline Key-B Enterprise .nplic (server_enabled=true) must START cleanly.
	entPath := writeSigned("ent.nplic", "master-test-v1", privB, license.Payload{
		LicenseID:     "LIC-ENT-SRV-01",
		Tier:          license.TierEnterprise,
		Seats:         5,
		IssuedAt:      now.Add(-time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: true,
	})
	srv, err := New(Config{
		ListenAddr:        "127.0.0.1:0",
		DataDir:           filepath.Join(tmp, "data-ent"),
		RequireLicense:    true,
		LicensePath:       entPath,
		LicenseVerifyOpts: vOpts,
	})
	if err != nil {
		t.Fatalf("aperture-server must start cleanly with offline Key-B Enterprise license: %v", err)
	}
	defer srv.Close()
}
