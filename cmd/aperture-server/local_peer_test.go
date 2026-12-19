package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	coresrv "github.com/NullPunktsystems/Gongjang-core/pkg/server"
)

type localPeerTestKeys struct {
	onlinePriv ed25519.PrivateKey
	masterPriv ed25519.PrivateKey
	verifyOpts license.VerifyOptions
	issuedAt   time.Time
}

func newLocalPeerTestKeys(t *testing.T) localPeerTestKeys {
	t.Helper()
	onPub, onPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate online key: %v", err)
	}
	maPub, maPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate master key: %v", err)
	}
	build := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	issued := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	kr := license.Keyring{
		license.DefaultOnlineProKID: {
			KID:      license.DefaultOnlineProKID,
			PubKey:   onPub,
			KeyClass: license.KeyClassOnlinePro,
		},
		license.DefaultOfflineMasterKID: {
			KID:      license.DefaultOfflineMasterKID,
			PubKey:   maPub,
			KeyClass: license.KeyClassOfflineMaster,
		},
	}
	return localPeerTestKeys{
		onlinePriv: onPriv,
		masterPriv: maPriv,
		verifyOpts: license.VerifyOptions{
			Now:       issued.Add(2 * time.Hour),
			BuildTime: build,
			Keyring:   kr,
		},
		issuedAt: issued,
	}
}

func writeSignedTestLicense(t *testing.T, priv ed25519.PrivateKey, kid string, payload license.Payload) string {
	t.Helper()
	raw, err := license.Sign(priv, kid, payload)
	if err != nil {
		t.Fatalf("license.Sign: %v", err)
	}
	p := filepath.Join(t.TempDir(), payload.LicenseID+".nplic")
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatalf("write license file: %v", err)
	}
	return p
}

func TestBuildServerConfigLocalPeerDefaultListen(t *testing.T) {
	t.Parallel()
	cfg := buildServerConfig(":8443", false, "./data", nil, true, true, "/tmp/pro.nplic")
	if !cfg.LocalPeerMode || cfg.ListenAddr != "127.0.0.1:8443" {
		t.Fatalf("expected LocalPeerMode=true and loopback default 127.0.0.1:8443, got %+v", cfg)
	}
	cfgExplicit := buildServerConfig("192.168.1.10:8443", true, "./data", nil, true, true, "/tmp/pro.nplic")
	if cfgExplicit.ListenAddr != "192.168.1.10:8443" {
		t.Fatalf("explicit LAN addr should be preserved, got %q", cfgExplicit.ListenAddr)
	}
}

func TestApertureServerLocalPeerPro3PeerCapAndEnterpriseBlocked(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(license.EnvLicenseVar, "")

	keys := newLocalPeerTestKeys(t)
	issuedAt := keys.issuedAt.Format(time.RFC3339)
	validUntil := keys.issuedAt.Add(30 * 24 * time.Hour).Format(time.RFC3339)

	// 1. Free/Eval rejected in --local-peer mode.
	cfgFree := buildServerConfig(":8443", false, "", nil, false, true, "")
	cfgFree.LicenseVerifyOpts = keys.verifyOpts
	if _, err := server.New(cfgFree); err == nil || !errors.Is(err, license.ErrLocked) {
		t.Fatalf("expected Free/Eval rejection in --local-peer mode, got %v", err)
	}

	proPath := writeSignedTestLicense(t, keys.onlinePriv, license.DefaultOnlineProKID, license.Payload{
		LicenseID:     "lic_ap_srv_pro",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      issuedAt,
		ValidUntil:    validUntil,
		ServerEnabled: false,
	})

	// 2. Full hosted mode (localPeer=false) still rejects TierPro.
	cfgHosted := buildServerConfig(":8443", false, "", nil, false, false, proPath)
	cfgHosted.LicenseVerifyOpts = keys.verifyOpts
	if _, err := server.New(cfgHosted); err == nil || !errors.Is(err, license.ErrLocked) || !strings.Contains(err.Error(), "server_enabled") {
		t.Fatalf("expected full hosted mode to reject Pro license, got %v", err)
	}

	// 3. Pro in --local-peer mode allows 3 concurrent peers and rejects the 4th.
	users := make([]server.UserSeed, 4)
	for i := range users {
		name := fmt.Sprintf("peer%d", i+1)
		users[i] = server.UserSeed{Username: name, Password: "pw", DisplayName: name, Role: server.RoleAdmin}
	}
	cfgLP := buildServerConfig("127.0.0.1:0", true, "", users, false, true, proPath)
	cfgLP.LicenseVerifyOpts = keys.verifyOpts
	srv, err := server.New(cfgLP)
	if err != nil {
		t.Fatalf("server.New(--local-peer, Pro): %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
	})

	tokens := make([]string, 4)
	for i, u := range users {
		c := server.NewClient(ts.URL)
		if _, err := c.Login(context.Background(), u.Username, u.Password); err != nil {
			t.Fatalf("Login(%s): %v", u.Username, err)
		}
		tokens[i] = c.Token()
		c.Close()
	}

	doAuthed := func(method, path, tok string) *http.Response {
		req, err := http.NewRequest(method, ts.URL+path, nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return resp
	}

	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for i := range 3 {
		wg.Add(1)
		go func(tok string) {
			defer wg.Done()
			resp := doAuthed(http.MethodGet, "/api/v1/auth/me", tok)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("peer status = %d, want 200", resp.StatusCode)
			}
		}(tokens[i])
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	resp4 := doAuthed(http.MethodGet, "/api/v1/auth/me", tokens[3])
	var seatErr coresrv.SeatLimitError
	decErr := json.NewDecoder(resp4.Body).Decode(&seatErr)
	resp4.Body.Close()
	if resp4.StatusCode != http.StatusForbidden || decErr != nil || seatErr.Error != coresrv.ErrCodeLocalPeerLimitExceeded || seatErr.MaxSeats != 3 {
		t.Fatalf("4th peer = status=%d body=%+v decErr=%v, want 403 %s max=3",
			resp4.StatusCode, seatErr, decErr, coresrv.ErrCodeLocalPeerLimitExceeded)
	}

	// 4. Enterprise-only endpoints return HTTP 403 enterprise_license_required.
	for _, ep := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/projects/p1/governance"},
		{http.MethodPost, "/api/v1/projects/p1/reviews"},
		{http.MethodGet, "/api/v1/audit/export"},
		{http.MethodGet, "/api/v1/library/items"},
		{http.MethodPost, "/api/v1/seats/delegated/lease"},
	} {
		resp := doAuthed(ep.method, ep.path, tokens[0])
		var apiErr coresrv.APIError
		err := json.NewDecoder(resp.Body).Decode(&apiErr)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden || err != nil || apiErr.Code != coresrv.ErrCodeEnterpriseRequired {
			t.Fatalf("%s %s = status=%d body=%+v err=%v, want 403 %s",
				ep.method, ep.path, resp.StatusCode, apiErr, err, coresrv.ErrCodeEnterpriseRequired)
		}
	}
}
