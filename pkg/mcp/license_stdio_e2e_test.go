package mcp_test

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func TestLicenseStdioAndServerEnforcement(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	evalgate.EnforceInTests(true)

	srv := mcp.NewServer(mcp.ServerConfig{
		Name:    "aperture-mcp",
		Version: "1.0.0",
		Backend: livebackend.New(),
	})
	defer srv.Shutdown()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- mcp.NewStdioTransport(inR, outW).Serve(ctx, srv)
	}()

	reader := bufio.NewReader(outR)
	send := func(line string) map[string]any {
		t.Helper()
		if _, err := io.WriteString(inW, line+"\n"); err != nil {
			t.Fatalf("write stdio: %v", err)
		}
		respLine, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read stdio: %v", err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(respLine), &out); err != nil {
			t.Fatalf("decode stdio response %q: %v", respLine, err)
		}
		return out
	}

	// 1. initialize succeeds in Eval Mode.
	initResp := send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"vv","version":"1"}}}`)
	if initResp["error"] != nil {
		t.Fatalf("initialize failed: %+v", initResp)
	}

	// 2. tools/list succeeds in Eval Mode.
	listResp := send(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	if listResp["error"] != nil {
		t.Fatalf("tools/list failed: %+v", listResp)
	}

	// 3. Malformed JSON returns -32700 without crashing the stdio loop.
	badResp := send(`{not-valid-json`)
	errObj, _ := badResp["error"].(map[string]any)
	if code, _ := errObj["code"].(float64); int(code) != mcp.CodeParseError {
		t.Fatalf("malformed JSON expected code %d, got %+v", mcp.CodeParseError, badResp)
	}

	// 4. Eval Mode blocks gated tools/call with CodeLicenseRequired (-32001).
	blockedResp := send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"aircraft_inspect","arguments":{}}}`)
	blkErr, _ := blockedResp["error"].(map[string]any)
	if code, _ := blkErr["code"].(float64); int(code) != mcp.CodeLicenseRequired {
		t.Fatalf("Eval Mode expected CodeLicenseRequired (%d), got %+v", mcp.CodeLicenseRequired, blockedResp)
	}

	// 5. Valid Ed25519 Key-A Pro .nplic unlocks tools/call cleanly.
	now := time.Now().UTC()
	pubA, privA, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	kr := license.Keyring{
		"pro-test-v1": {KID: "pro-test-v1", PubKey: pubA, KeyClass: license.KeyClassOnlinePro},
	}
	rawPro, err := license.Sign(privA, "pro-test-v1", license.Payload{
		LicenseID:     "LIC-PRO-VV-01",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Add(-time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(30 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	})
	if err != nil {
		t.Fatalf("sign pro: %v", err)
	}
	proPath := filepath.Join(t.TempDir(), "pro.nplic")
	if err := os.WriteFile(proPath, rawPro, 0o600); err != nil {
		t.Fatalf("write pro.nplic: %v", err)
	}
	st := evalgate.InitFromDiscoveryWithOptions(proPath, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-24 * time.Hour),
		Keyring:   kr,
	})
	if !st.Valid || !st.Unlocked {
		t.Fatalf("expected valid unlocked Pro status, got %+v", st)
	}

	okResp := send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"aircraft_inspect","arguments":{}}}`)
	if okResp["error"] != nil {
		t.Fatalf("Pro license should unlock tools/call, got error: %+v", okResp)
	}

	_ = inW.Close()
	cancel()
	<-done
}
