package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestToolSchemaRegistry106ToolsAndSIUnits(t *testing.T) {
	reg := ToolSchemaRegistry()
	if len(reg) != expectedCatalogToolCount() {
		t.Fatalf("expected exactly %d registered MCP tools, got %d", expectedCatalogToolCount(), len(reg))
	}
	seen := make(map[string]bool, len(reg))
	for _, td := range reg {
		if td.Name == "" || td.Description == "" {
			t.Fatalf("tool missing name or description: %+v", td)
		}
		if seen[td.Name] {
			t.Fatalf("duplicate tool name %q", td.Name)
		}
		seen[td.Name] = true
		if td.InputSchema["type"] != "object" {
			t.Fatalf("tool %q inputSchema type must be object", td.Name)
		}
		props, ok := td.InputSchema["properties"].(map[string]any)
		if !ok {
			t.Fatalf("tool %q missing properties map", td.Name)
		}
		for pName, raw := range props {
			pm, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if pm["type"] == "number" {
				if _, hasUnit := pm["x-unit"]; !hasUnit {
					t.Fatalf("tool %q numeric property %q missing SI x-unit annotation", td.Name, pName)
				}
			}
		}
	}
}

func TestStdioTransportEndToEnd(t *testing.T) {
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- NewStdioTransport(inR, outW).Serve(ctx, srv)
	}()

	reader := bufio.NewReader(outR)
	rpcCall := func(id int, method string, params any) Response {
		t.Helper()
		req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
		b, _ := json.Marshal(req)
		b = append(b, '\n')
		if _, err := inW.Write(b); err != nil {
			t.Fatalf("write %s: %v", method, err)
		}
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read %s: %v", method, err)
		}
		var resp Response
		if err := json.Unmarshal(line, &resp); err != nil {
			t.Fatalf("unmarshal %s: %v", method, err)
		}
		if resp.Error != nil {
			t.Fatalf("unexpected RPC error on %s: %+v", method, resp.Error)
		}
		return resp
	}

	// 1. Initialize
	initResp := rpcCall(1, "initialize", map[string]any{"protocolVersion": ProtocolVersionLatest})
	initMap := initResp.Result.(map[string]any)
	if initMap["protocolVersion"] != ProtocolVersionLatest {
		t.Fatalf("expected protocolVersion %s, got %v", ProtocolVersionLatest, initMap["protocolVersion"])
	}

	// 2. List tools
	listResp := rpcCall(2, "tools/list", nil)
	tools := listResp.Result.(map[string]any)["tools"].([]any)
	if len(tools) != expectedCatalogToolCount() {
		t.Fatalf("expected %d tools via tools/list, got %d", expectedCatalogToolCount(), len(tools))
	}

	// 3. Create project in temp dir + upsert wing + inspect
	projDir := filepath.Join(t.TempDir(), "test.aperture")
	rpcCall(3, "tools/call", map[string]any{
		"name": "project_create",
		"arguments": map[string]any{
			"path": projDir,
			"name": "Aperture Test Wing",
		},
	})
	rpcCall(4, "tools/call", map[string]any{
		"name": "wing_upsert",
		"arguments": map[string]any{
			"id":           "htail",
			"role":         "hstab",
			"origin_cad_m": []float64{6.2, 0.0, 0.2},
			"sections": []map[string]any{
				{"span_m": 0.0, "chord_m": 1.1, "airfoil_id": "0012"},
				{"span_m": 1.8, "chord_m": 0.7, "airfoil_id": "0012"},
			},
		},
	})

	// 4. Deterministic MDAO optimization via MCP tool
	opt1 := rpcCall(5, "tools/call", map[string]any{
		"name": "optimize_run",
		"arguments": map[string]any{
			"algorithm":       "ego_kriging",
			"variables":       []map[string]any{{"path": "wings[main].aspect_ratio", "min": 6, "max": 11}},
			"objectives":      []map[string]any{{"metric": "aero.ld_cruise", "direction": "maximize"}},
			"max_evaluations": 16,
			"execution":       map[string]any{"seed": 1337},
		},
	})
	opt2 := rpcCall(6, "tools/call", map[string]any{
		"name": "optimize_run",
		"arguments": map[string]any{
			"algorithm":       "ego_kriging",
			"variables":       []map[string]any{{"path": "wings[main].aspect_ratio", "min": 6, "max": 11}},
			"objectives":      []map[string]any{{"metric": "aero.ld_cruise", "direction": "maximize"}},
			"max_evaluations": 16,
			"execution":       map[string]any{"seed": 1337},
		},
	})
	// Cache hit & deterministic canonical JSON check.
	b1, _ := json.Marshal(opt1.Result)
	b2, _ := json.Marshal(opt2.Result)
	if !bytes.Equal(b1, b2) {
		t.Fatalf("expected deterministic identical optimize_run outputs:\n%s\nvs\n%s", b1, b2)
	}

	// 5. Resources & Prompts
	resRead := rpcCall(7, "resources/read", map[string]any{"uri": "aperture://standards/mil-std-1797a"})
	contents := resRead.Result.(map[string]any)["contents"].([]any)
	if len(contents) != 1 {
		t.Fatalf("expected 1 resource content item")
	}
	promptsResp := rpcCall(8, "prompts/list", nil)
	if len(promptsResp.Result.(map[string]any)["prompts"].([]any)) != 5 {
		t.Fatalf("expected 5 built-in prompts")
	}
	rpcCall(9, "prompts/get", map[string]any{"name": "design-transonic-airliner", "arguments": map[string]string{"cruise_mach": "0.82"}})

	_ = inW.Close()
	<-done
}

func TestStreamableHTTPAuthSessionAndSSE(t *testing.T) {
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	ts := httptest.NewServer(NewHTTPHandler(srv, HTTPTransportOptions{AuthToken: "secret-token"}))
	defer ts.Close()

	// 1. Unauthorized without Bearer token
	resp, err := http.Post(ts.URL, "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	if err != nil {
		t.Fatalf("post error: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized, got %d", resp.StatusCode)
	}

	// 2. Forbidden Origin check
	reqBadOrigin, _ := http.NewRequest(http.MethodPost, ts.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	reqBadOrigin.Header.Set("Authorization", "Bearer secret-token")
	reqBadOrigin.Header.Set("Origin", "https://evil.example.com")
	resp, err = http.DefaultClient.Do(reqBadOrigin)
	if err != nil {
		t.Fatalf("bad origin post error: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden, got %d", resp.StatusCode)
	}

	// 3. Valid Initialize -> issues Mcp-Session-Id
	reqInit, _ := http.NewRequest(http.MethodPost, ts.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`))
	reqInit.Header.Set("Authorization", "Bearer secret-token")
	resp, err = http.DefaultClient.Do(reqInit)
	if err != nil {
		t.Fatalf("init post error: %v", err)
	}
	_ = resp.Body.Close()
	sessID := resp.Header.Get("Mcp-Session-Id")
	if resp.StatusCode != http.StatusOK || sessID == "" {
		t.Fatalf("expected 200 OK with Mcp-Session-Id, got status=%d sess=%q", resp.StatusCode, sessID)
	}

	// 4. DELETE session cleanly
	reqDel, _ := http.NewRequest(http.MethodDelete, ts.URL, nil)
	reqDel.Header.Set("Authorization", "Bearer secret-token")
	reqDel.Header.Set("Mcp-Session-Id", sessID)
	resp, err = http.DefaultClient.Do(reqDel)
	if err != nil {
		t.Fatalf("delete error: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 No Content, got %d", resp.StatusCode)
	}
}

func TestAsyncJobStatusAndCancellation(t *testing.T) {
	jm := NewJobManager(BudgetConfig{MaxConcurrentJobs: 2, DefaultTimeout: 5 * time.Second})
	started := make(chan struct{})
	rec, err := jm.Submit(context.Background(), "aero_sweep", 5*time.Second, "tok-1", nil, func(ctx context.Context, report func(float64, float64, string)) (*CallToolResult, error) {
		close(started)
		report(1, 10, "running")
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatalf("submit error: %v", err)
	}
	<-started
	if !jm.Cancel(rec.JobID) {
		t.Fatalf("expected Cancel to return true")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, ok := jm.Get(rec.JobID)
		if ok && st.Status == JobCancelled {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	st, _ := jm.Get(rec.JobID)
	t.Fatalf("expected JobCancelled, got %s", st.Status)
}

func TestIDEAttachedUnixSocketProposalFlow(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "ide-test.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	decisions := []string{"accepted", "rejected"}
	go func() {
		idx := 0
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadBytes('\n')
			var req map[string]any
			_ = json.Unmarshal(line, &req)
			method, _ := req["method"].(string)
			var resp map[string]any
			if method == "ide.propose_diff" && idx < len(decisions) {
				dec := decisions[idx]
				idx++
				resp = map[string]any{
					"jsonrpc": "2.0",
					"id":      req["id"],
					"result":  map[string]any{"decision": dec, "feedback": "engineer review: " + dec},
				}
			} else {
				resp = map[string]any{
					"jsonrpc": "2.0",
					"id":      req["id"],
					"error":   map[string]any{"code": CodeMethodNotFound, "message": "method not found: " + method},
				}
			}
			b, _ := json.Marshal(resp)
			_, _ = conn.Write(append(b, '\n'))
			_ = conn.Close()
		}
	}()

	srv := NewServer(ServerConfig{Backend: NewIDEAttachedBackend(sockPath)})
	args := map[string]any{
		"id":           "canard",
		"role":         "canard",
		"origin_cad_m": []float64{1.2, 0.0, 0.1},
		"sections": []map[string]any{
			{"span_m": 0.0, "chord_m": 0.9, "airfoil_id": "0012"},
			{"span_m": 1.1, "chord_m": 0.5, "airfoil_id": "0012"},
		},
	}

	// First proposal accepted -> commits cleanly.
	r1 := srv.HandleRequest(context.Background(), &Request{
		JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "tools/call",
		Params: mustJSON(t, map[string]any{"name": "wing_upsert", "arguments": args}),
	})
	res1 := r1.Result.(*CallToolResult)
	if res1.IsError {
		t.Fatalf("expected accepted proposal, got error: %s", res1.Content[0].Text)
	}

	// Second proposal rejected -> returns structured PROPOSAL_REJECTED DomainError.
	r2 := srv.HandleRequest(context.Background(), &Request{
		JSONRPC: "2.0", ID: json.RawMessage(`2`), Method: "tools/call",
		Params: mustJSON(t, map[string]any{"name": "wing_upsert", "arguments": args}),
	})
	res2 := r2.Result.(*CallToolResult)
	if !res2.IsError || !strings.Contains(res2.Content[0].Text, ErrProposalRejected) {
		t.Fatalf("expected PROPOSAL_REJECTED, got: %s", res2.Content[0].Text)
	}
}

func TestIDEIPCDebugClient(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "ide-debug.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadBytes('\n')
		var req map[string]any
		_ = json.Unmarshal(line, &req)
		resp := map[string]any{
			"jsonrpc": "2.0",
			"id":      req["id"],
			"result": map[string]any{
				"active_mode":     "aero",
				"active_aircraft": "F-16",
				"fps":             60.0,
			},
		}
		b, _ := json.Marshal(resp)
		_, _ = conn.Write(append(b, '\n'))
	}()

	sock, res, err := QueryIDEDebugState(context.Background(), sockPath, map[string]any{"include_runtime": true})
	if err != nil {
		t.Fatalf("QueryIDEDebugState failed: %v", err)
	}
	if sock != sockPath || res["active_mode"] != "aero" {
		t.Fatalf("unexpected IPC debug state: sock=%s res=%+v", sock, res)
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}
