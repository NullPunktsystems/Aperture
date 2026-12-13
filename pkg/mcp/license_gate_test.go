package mcp

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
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

	// tools/list still reports all 112 catalog tools.
	listResp := srv.HandleRequest(ctx, &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`0`),
		Method:  "tools/list",
	})
	if listResp.Error != nil {
		t.Fatalf("tools/list should succeed in evaluation mode: %+v", listResp.Error)
	}
	if tools, ok := listResp.Result.(map[string]any)["tools"].([]ToolDescriptor); !ok || len(tools) != expectedCatalogToolCount() {
		t.Fatalf("expected %d tools in catalog, got %T len=%d", expectedCatalogToolCount(), listResp.Result.(map[string]any)["tools"], len(tools))
	}

	resp := srv.HandleRequest(ctx, callReq)
	if resp.Error == nil {
		t.Fatalf("expected tools/call to fail in evaluation mode, got result: %+v", resp.Result)
	}
	if resp.Error.Code != CodeLicenseRequired {
		t.Fatalf("expected RPC code %d, got %d (%s)", CodeLicenseRequired, resp.Error.Code, resp.Error.Message)
	}
	if !strings.Contains(resp.Error.Message, string(license.CodeNoLicense)) {
		t.Fatalf("expected %s in error message, got %q", license.CodeNoLicense, resp.Error.Message)
	}

	// Local CLI dispatch bypasses the MCP transport gate so Free Evaluation CLI
	// commands (watermarked TDP/STEP export, geometry inspect, deterministic aero)
	// remain usable while FeatureNeural and FeatureOEMCatalog stay hard-locked.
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

	// 2. Valid Pro .nplic: unlocks MCP tools/call, neural surrogates, and full OEM catalog.
	evalgate.SetStatus(makeSignedProStatusForMCP(t))

	okResp := srv.HandleRequest(ctx, callReq)
	if okResp.Error != nil {
		t.Fatalf("expected tools/call to succeed with valid Pro license, got error: %+v", okResp.Error)
	}
	if _, err := neural.DefaultSuite().Model(neural.ModelAirfoil); errors.Is(err, license.ErrLocked) {
		t.Fatalf("expected neural inference unlocked with valid Pro license, got %v", err)
	}
	cat, err := hardware.OEMCatalog()
	if err != nil || len(cat) < 100 {
		t.Fatalf("expected full OEMCatalog unlocked with valid Pro license, got len=%d err=%v", len(cat), err)
	}
}
