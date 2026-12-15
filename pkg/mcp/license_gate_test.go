package mcp

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
)

func makeSignedProStatusForMCP(t *testing.T) license.Status {
	t.Helper()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "mcp-pro-test-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:     "LIC-MCP-PRO-001",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	st := license.VerifyBytes(raw, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring: license.Keyring{
			kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
		},
	})
	if !st.Valid || st.Code != license.CodeOK {
		t.Fatalf("expected valid Pro status, got %+v", st)
	}
	return st
}

func TestMCPLicenseGate_EvaluationBlocksAndProUnlocks(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	defer srv.Shutdown()

	ctx := context.Background()
	callReq := &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  "tools/call",
		Params:  mustJSON(t, map[string]any{"name": "aircraft_inspect", "arguments": map[string]any{}}),
	}

	// 1. Evaluation Mode: tools/call hard-blocked with -32001 + ERR_NO_LICENSE; neural & OEM catalog locked.
	evalgate.EnforceInTests(true)

	// tools/list still reports all catalog tools (104 commercial / 112 internal_research).
	listResp := srv.HandleRequest(ctx, &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`0`),
		Method:  "tools/list",
	})
	if listResp.Error != nil {
		t.Fatalf("tools/list should succeed in evaluation mode: %+v", listResp.Error)
	}
	tools, ok := listResp.Result.(map[string]any)["tools"].([]mcpcore.ToolSpec)
	if !ok || len(tools) != expectedCatalogToolCount() {
		t.Fatalf("expected %d tools in catalog, got %T len=%d", expectedCatalogToolCount(), listResp.Result.(map[string]any)["tools"], len(tools))
	}

	// Every single catalog tool must be hard-blocked with CodeLicenseRequired in Free Eval.
	for i, desc := range tools {
		req := &Request{
			JSONRPC: "2.0",
			ID:      json.RawMessage(`1`),
			Method:  "tools/call",
			Params:  mustJSON(t, map[string]any{"name": desc.Name, "arguments": map[string]any{}}),
		}
		resp := srv.HandleRequest(ctx, req)
		if resp.Error == nil {
			t.Fatalf("tool[%d] %q: expected tools/call to fail in evaluation mode, got result: %+v", i, desc.Name, resp.Result)
		}
		if resp.Error.Code != CodeLicenseRequired {
			t.Fatalf("tool[%d] %q: expected RPC code %d, got %d (%s)", i, desc.Name, CodeLicenseRequired, resp.Error.Code, resp.Error.Message)
		}
		if !strings.Contains(resp.Error.Message, string(license.CodeNoLicense)) {
			t.Fatalf("tool[%d] %q: expected %s in error message, got %q", i, desc.Name, license.CodeNoLicense, resp.Error.Message)
		}
	}

	// Local CLI dispatch bypasses the MCP transport gate so Free Evaluation CLI
	// utility commands (info, validate) remain usable while FeatureNeural and
	// FeatureOEMCatalog stay hard-locked.
	cliSrv := NewServer(ServerConfig{Backend: NewHeadlessBackend(), AllowLocalCLIDispatch: true})
	defer cliSrv.Shutdown()
	cliResp := cliSrv.HandleRequest(ctx, callReq)
	if cliResp.Error != nil {
		t.Fatalf("expected AllowLocalCLIDispatch to succeed in evaluation mode, got error: %+v", cliResp.Error)
	}

	if _, err := neural.DefaultSuite().Model(neural.ModelAirfoil); !errors.Is(err, license.ErrLocked) {
		t.Fatalf("expected neural inference locked in evaluation mode, got %v", err)
	}
	if _, err := hardware.OEMCatalog(); !errors.Is(err, license.ErrLocked) {
		t.Fatalf("expected OEMCatalog locked in evaluation mode, got %v", err)
	}

	// 2. Valid Pro .nplic: unlocks all catalog tools, neural surrogates, and full OEM catalog.
	evalgate.SetStatus(makeSignedProStatusForMCP(t))

	okResp := srv.HandleRequest(ctx, callReq)
	if okResp.Error != nil {
		t.Fatalf("expected tools/call to succeed with valid Pro license, got error: %+v", okResp.Error)
	}
	for i, desc := range tools {
		req := &Request{
			JSONRPC: "2.0",
			ID:      json.RawMessage(`2`),
			Method:  "tools/call",
			Params:  mustJSON(t, map[string]any{"name": desc.Name, "arguments": map[string]any{}}),
		}
		resp := srv.HandleRequest(ctx, req)
		if resp.Error != nil && resp.Error.Code == CodeLicenseRequired {
			t.Fatalf("tool[%d] %q: still returned CodeLicenseRequired after Pro unlock: %+v", i, desc.Name, resp.Error)
		}
	}
	if _, err := neural.DefaultSuite().Model(neural.ModelAirfoil); errors.Is(err, license.ErrLocked) {
		t.Fatalf("expected neural inference unlocked with valid Pro license, got %v", err)
	}
	cat, err := hardware.OEMCatalog()
	if err != nil || len(cat) < 100 {
		t.Fatalf("expected full OEMCatalog unlocked with valid Pro license, got len=%d err=%v", len(cat), err)
	}
}

func TestMCPLicenseGate_TrialProAndTrialEntAndExpired(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "mcp-trial-test-v1"
	verifyAt := func(raw []byte, at time.Time) license.Status {
		return license.VerifyBytes(raw, license.VerifyOptions{
			Now:       at,
			BuildTime: now.Add(-48 * time.Hour),
			Keyring: license.Keyring{
				kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
			},
		})
	}

	trialProRaw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:  "LIC-MCP-TRIAL-PRO",
		Tier:       license.TierTrialPro,
		Seats:      1,
		IssuedAt:   now.Format(time.RFC3339),
		ValidUntil: now.Add(14 * 24 * time.Hour).Format(time.RFC3339),
		AccountID:  "usr_mcp_trial",
	})
	if err != nil {
		t.Fatalf("sign trial_pro: %v", err)
	}
	trialEntRaw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:     "LIC-MCP-TRIAL-ENT",
		Tier:          license.TierTrialEnt,
		Seats:         4,
		IssuedAt:      now.Format(time.RFC3339),
		ValidUntil:    now.Add(30 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: true,
		AccountID:     "usr_mcp_ent",
		OrgID:         "org_mcp_ent",
	})
	if err != nil {
		t.Fatalf("sign trial_ent: %v", err)
	}

	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	defer srv.Shutdown()
	ctx := context.Background()
	callReq := &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  "tools/call",
		Params:  mustJSON(t, map[string]any{"name": "aircraft_inspect", "arguments": map[string]any{}}),
	}

	// Active 14-day trial_pro unlocks MCP tools/call.
	evalgate.SetStatus(verifyAt(trialProRaw, now.Add(24*time.Hour)))
	if resp := srv.HandleRequest(ctx, callReq); resp.Error != nil {
		t.Fatalf("active trial_pro must unlock MCP tools/call, got %+v", resp.Error)
	}

	// Expired trial_pro blocks MCP tools/call with CodeLicenseRequired.
	evalgate.SetStatus(verifyAt(trialProRaw, now.Add(15*24*time.Hour)))
	if resp := srv.HandleRequest(ctx, callReq); resp.Error == nil || resp.Error.Code != CodeLicenseRequired {
		t.Fatalf("expired trial_pro must block MCP tools/call with CodeLicenseRequired, got %+v", resp)
	}

	// Active 30-day trial_ent unlocks MCP tools/call and FeatureCollabServer.
	evalgate.SetStatus(verifyAt(trialEntRaw, now.Add(24*time.Hour)))
	if resp := srv.HandleRequest(ctx, callReq); resp.Error != nil {
		t.Fatalf("active trial_ent must unlock MCP tools/call, got %+v", resp.Error)
	}
	if !evalgate.Allows(license.FeatureCollabServer) {
		t.Fatalf("active trial_ent must unlock FeatureCollabServer")
	}
}

func TestMCPLicenseGate_InstantOfflineReload(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("NULLPUNKT_LICENSE", "")

	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	defer srv.Shutdown()

	ctx := context.Background()
	callReq := &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`10`),
		Method:  "tools/call",
		Params:  mustJSON(t, map[string]any{"name": "aircraft_inspect", "arguments": map[string]any{}}),
	}

	// 1. No license on disk -> Eval Mode locks tools/call.
	if st := evalgate.InitFromDiscovery(""); st.Code != license.CodeNoLicense {
		t.Fatalf("expected ERR_NO_LICENSE, got %+v", st)
	}
	resp := srv.HandleRequest(ctx, callReq)
	if resp.Error == nil || resp.Error.Code != CodeLicenseRequired {
		t.Fatalf("expected CodeLicenseRequired before reload, got %+v", resp)
	}

	// 2. Writing a malformed file to XDG path and calling Reload() updates gate offline immediately.
	xdgLic := filepath.Join(xdg, "nullpunkt", "license.nplic")
	if err := os.MkdirAll(filepath.Dir(xdgLic), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(xdgLic, []byte("corrupt-license-bytes"), 0o600); err != nil {
		t.Fatalf("write corrupt license: %v", err)
	}
	stReload := evalgate.Reload()
	if stReload.Code == license.CodeNoLicense || stReload.Unlocked {
		t.Fatalf("expected Reload() to detect newly written corrupt file, got %+v", stReload)
	}
	resp = srv.HandleRequest(ctx, callReq)
	if resp.Error == nil || resp.Error.Code != CodeLicenseRequired {
		t.Fatalf("expected CodeLicenseRequired for corrupt file, got %+v", resp)
	}

	// 3. Placing a valid Ed25519 Pro .nplic unlocks the SAME running server with zero restart.
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	kid := "mcp-reload-test-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:  "LIC-MCP-RELOAD-001",
		Tier:       license.TierPro,
		Seats:      1,
		IssuedAt:   now.Add(-time.Hour).Format(time.RFC3339),
		ValidUntil: now.Add(90 * 24 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	proPath := filepath.Join(t.TempDir(), "pro.nplic")
	if err := os.WriteFile(proPath, raw, 0o600); err != nil {
		t.Fatalf("write pro.nplic: %v", err)
	}
	opts := license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-24 * time.Hour),
		Keyring: license.Keyring{
			kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
		},
	}
	if st := evalgate.InitFromDiscoveryWithOptions(proPath, opts); !st.Valid || !st.Unlocked {
		t.Fatalf("expected valid unlocked Pro status, got %+v", st)
	}
	resp = srv.HandleRequest(ctx, callReq)
	if resp.Error != nil {
		t.Fatalf("expected running MCP server to unlock immediately, got error: %+v", resp.Error)
	}

	// 4. Removing the file and re-running discovery immediately re-locks the SAME server.
	if err := os.Remove(proPath); err != nil {
		t.Fatalf("remove pro.nplic: %v", err)
	}
	if st := evalgate.InitFromDiscoveryWithOptions(proPath, opts); st.Unlocked {
		t.Fatalf("expected locked status after file removal, got %+v", st)
	}
	resp = srv.HandleRequest(ctx, callReq)
	if resp.Error == nil || resp.Error.Code != CodeLicenseRequired {
		t.Fatalf("expected CodeLicenseRequired after license removal, got %+v", resp)
	}
}
