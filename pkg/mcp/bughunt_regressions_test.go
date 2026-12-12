package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestBugHunt_M11_HTTPOriginExactHostCheck(t *testing.T) {
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	ts := httptest.NewServer(NewHTTPHandler(srv, HTTPTransportOptions{}))
	defer ts.Close()

	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`

	blocked := []string{
		"http://localhost.evil.com",
		"http://127.0.0.1.attacker.com",
		"https://localhost.evil.com:8443",
		"http://localhost@evil.com",
		"http://evil.com/localhost",
		"javascript://localhost",
	}
	for _, origin := range blocked {
		req, _ := http.NewRequest(http.MethodPost, ts.URL, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST with origin %q: %v", origin, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("origin %q: got status %d, want 403 Forbidden", origin, resp.StatusCode)
		}
	}

	allowed := []string{
		"",
		"http://localhost",
		"http://localhost:3000",
		"https://localhost:8443",
		"http://127.0.0.1",
		"http://127.0.0.1:8765",
		"http://[::1]:8080",
	}
	for _, origin := range allowed {
		req, _ := http.NewRequest(http.MethodPost, ts.URL, strings.NewReader(body))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST with origin %q: %v", origin, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("origin %q: got status %d, want 200 OK", origin, resp.StatusCode)
		}
	}
}

func TestBugHunt_M11_DeleteClosesZombieSSEAndSessionCap(t *testing.T) {
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	ts := httptest.NewServer(NewHTTPHandler(srv, HTTPTransportOptions{
		MaxSessions: 2,
		SessionTTL:  5 * time.Minute,
	}))
	defer ts.Close()

	initSession := func() (int, string) {
		req, _ := http.NewRequest(http.MethodPost, ts.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("initialize: %v", err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("Mcp-Session-Id")
	}

	code1, sess1 := initSession()
	if code1 != http.StatusOK || sess1 == "" {
		t.Fatalf("session 1 init failed: code=%d sess=%q", code1, sess1)
	}
	code2, sess2 := initSession()
	if code2 != http.StatusOK || sess2 == "" {
		t.Fatalf("session 2 init failed: code=%d sess=%q", code2, sess2)
	}
	// 3rd session exceeds MaxSessions=2.
	code3, _ := initSession()
	if code3 != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when exceeding MaxSessions, got %d", code3)
	}

	// Open an SSE stream on sess1, then DELETE sess1 and confirm SSE terminates cleanly.
	sseReq, _ := http.NewRequest(http.MethodGet, ts.URL, nil)
	sseReq.Header.Set("Mcp-Session-Id", sess1)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET SSE: %v", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("GET SSE status=%d", sseResp.StatusCode)
	}

	sseDone := make(chan error, 1)
	go func() {
		buf := make([]byte, 256)
		for {
			_, rErr := sseResp.Body.Read(buf)
			if rErr != nil {
				sseDone <- rErr
				return
			}
		}
	}()

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL, nil)
	delReq.Header.Set("Mcp-Session-Id", sess1)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE session: %v", err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE status=%d, want 204", delResp.StatusCode)
	}

	select {
	case <-sseDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("SSE stream remained open (zombie) after DELETE /mcp")
	}

	// After DELETE freed a slot, a new session succeeds.
	code4, sess4 := initSession()
	if code4 != http.StatusOK || sess4 == "" {
		t.Fatalf("expected new session after DELETE, got code=%d sess=%q", code4, sess4)
	}
}

func TestBugHunt_M11_InFlightSessionIsolation(t *testing.T) {
	startedA := make(chan struct{})
	startedB := make(chan struct{})
	releaseB := make(chan struct{})
	var ctxErrA, ctxErrB error
	var mu sync.Mutex

	hb := NewHeadlessBackend()
	hb.SetExtensionHandler(func(ctx context.Context, name string, args map[string]any, m *model.AircraftModel) (any, error) {
		tag, _ := args["tag"].(string)
		if tag == "A" {
			close(startedA)
			<-ctx.Done()
			mu.Lock()
			ctxErrA = ctx.Err()
			mu.Unlock()
			return nil, ctx.Err()
		}
		close(startedB)
		select {
		case <-ctx.Done():
			mu.Lock()
			ctxErrB = ctx.Err()
			mu.Unlock()
			return nil, ctx.Err()
		case <-releaseB:
			return map[string]any{"ok": true}, nil
		}
	})

	srv := NewServer(ServerConfig{Backend: hb})

	// Both Session A and Session B use identical JSON-RPC request ID "1".
	reqA := &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"aero_drag_buildup","arguments":{"mach":0.31,"altitude_m":1000,"tag":"A"}}`),
	}
	reqB := &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"aero_drag_buildup","arguments":{"mach":0.32,"altitude_m":1000,"tag":"B"}}`),
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = srv.HandleRequest(withSessionID(context.Background(), "sess-A"), reqA)
	}()
	go func() {
		defer wg.Done()
		_ = srv.HandleRequest(withSessionID(context.Background(), "sess-B"), reqB)
	}()

	select {
	case <-startedA:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for sess-A request to start")
	}
	select {
	case <-startedB:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for sess-B request to start")
	}

	// Cancel ID 1 ONLY in sess-A.
	cancelNotif := &Request{
		JSONRPC: "2.0",
		Method:  "notifications/cancelled",
		Params:  json.RawMessage(`{"requestId":1}`),
	}
	_ = srv.HandleRequest(withSessionID(context.Background(), "sess-A"), cancelNotif)

	// Give cancellation a moment to propagate, then release sess-B.
	time.Sleep(30 * time.Millisecond)
	close(releaseB)
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if !errors.Is(ctxErrA, context.Canceled) {
		t.Fatalf("expected sess-A request to be cancelled, got %v", ctxErrA)
	}
	if ctxErrB != nil {
		t.Fatalf("sess-B request should NOT have been cancelled by sess-A, got %v", ctxErrB)
	}
}

type failingReplacerBackend struct {
	*HeadlessBackend
	replaceErr error
}

func (f *failingReplacerBackend) ReplaceModel(_ *model.AircraftModel) error {
	return f.replaceErr
}

func TestBugHunt_E2E001_AircraftNewBlankSyncsEmptyHardwareAndSurfacesReplaceErr(t *testing.T) {
	sockDir, err := os.MkdirTemp("/tmp", "mcp-e2e001-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer os.RemoveAll(sockDir)
	sockPath := filepath.Join(sockDir, "ide.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	baseModel := NewHeadlessBackend().store.Snapshot()
	var mu sync.Mutex
	var syncedHW map[string]any
	syncCalls := 0

	go func() {
		for {
			conn, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					var req struct {
						ID     any            `json:"id"`
						Method string         `json:"method"`
						Params map[string]any `json:"params"`
					}
					if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
						return
					}
					var resp map[string]any
					switch req.Method {
					case "ide.get_model":
						resp = map[string]any{
							"jsonrpc": "2.0",
							"id":      req.ID,
							"result": map[string]any{
								"revision_id": baseModel.Revision,
								"model":       baseModel,
								"hardware": map[string]any{
									"items":         []map[string]any{{"id": "ghost_engine", "catalog_id": "f119_pw_100"}},
									"fuel_fraction": 0.9,
								},
							},
						}
					case "ide.sync_model":
						mu.Lock()
						syncCalls++
						if hw, ok := req.Params["hardware"].(map[string]any); ok {
							syncedHW = hw
						}
						mu.Unlock()
						resp = map[string]any{
							"jsonrpc": "2.0",
							"id":      req.ID,
							"result":  map[string]any{"status": "ok"},
						}
					}
					b, _ := json.Marshal(resp)
					_, _ = c.Write(append(b, '\n'))
				}
			}(conn)
		}
	}()

	// 1. aircraft_new_blank must push an explicit empty hardware payload to ide.sync_model.
	hb := NewHeadlessBackend()
	hb.SetExtensionHandler(func(ctx context.Context, name string, args map[string]any, m *model.AircraftModel) (any, error) {
		if name == "aircraft_new_blank" {
			return map[string]any{"hardware_count": 0}, nil
		}
		return nil, nil
	})
	attached := NewIDEAttachedBackendWithBase(sockPath, hb)
	_, err = attached.ExecuteTool(context.Background(), "aircraft_new_blank", map[string]any{"name": "Blank"}, baseModel)
	if err != nil {
		t.Fatalf("ExecuteTool(aircraft_new_blank): %v", err)
	}
	mu.Lock()
	gotCalls := syncCalls
	gotHW := syncedHW
	mu.Unlock()
	if gotCalls == 0 {
		t.Fatalf("expected ide.sync_model to be called on aircraft_new_blank")
	}
	if gotHW == nil {
		t.Fatalf("expected non-nil empty hardware payload in ide.sync_model on aircraft_new_blank")
	}
	items, ok := gotHW["items"].([]any)
	if !ok || len(items) != 0 {
		t.Fatalf("expected empty hardware items slice, got %#v", gotHW["items"])
	}

	// 2. syncFromIDE must surface ReplaceModel errors cleanly.
	wantErr := errors.New("replace model exploded")
	failing := NewIDEAttachedBackendWithBase(sockPath, &failingReplacerBackend{
		HeadlessBackend: NewHeadlessBackend(),
		replaceErr:      wantErr,
	})
	_, _, err = failing.CurrentModel(context.Background())
	if err == nil || !errors.Is(err, wantErr) {
		t.Fatalf("expected ReplaceModel error to surface, got %v", err)
	}
}

func TestBugHunt_E2E005_HumanInteractCaseInsensitiveKeys(t *testing.T) {
	var desc ToolDescriptor
	for _, td := range ToolSchemaRegistry() {
		if td.Name == "ide_human_interact" {
			desc = td
			break
		}
	}
	if desc.Name == "" {
		t.Fatal("ide_human_interact not found in registry")
	}

	for _, k := range []string{"esc", "Esc", "ESC", "delete", "Delete", "ctrl+z", "Ctrl+Z", "ctrl+y", "backspace", "f", "F", "x", "X", "w", "W"} {
		if err := ValidateToolArgs(desc, map[string]any{"action": "key", "key": k}); err != nil {
			t.Errorf("ValidateToolArgs rejected valid key %q: %v", k, err)
		}
	}
	if err := ValidateToolArgs(desc, map[string]any{"action": "key", "key": "not_a_real_key"}); err == nil {
		t.Errorf("ValidateToolArgs should reject invalid key")
	}
}
