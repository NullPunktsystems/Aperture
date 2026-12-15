package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

func newResilienceTestServer(t *testing.T) (*Server, []string, int) {
	t.Helper()
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	t.Cleanup(srv.Shutdown)

	nativeCount := len(ToolSchemaRegistry())
	if nativeCount != expectedCatalogToolCount() {
		t.Fatalf("expected %d native tools, got %d", expectedCatalogToolCount(), nativeCount)
	}

	mgr := userplugin.NewManager(userplugin.ManagerConfig{
		AppID: "aperture",
		Roots: []string{t.TempDir()},
	})
	RegisterDefaultBuiltins(mgr)
	if err := srv.RegisterPluginTools(mgr); err != nil {
		t.Fatalf("RegisterPluginTools: %v", err)
	}

	resp, err := srv.HandleRaw(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatalf("tools/list HandleRaw error: %v", err)
	}
	assertValidEnvelope(t, "tools/list", resp, true)

	resMap, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatalf("tools/list result is %T, want map[string]any", resp.Result)
	}
	descs, ok := resMap["tools"].([]mcpcore.ToolSpec)
	if !ok {
		t.Fatalf("tools/list tools field is %T, want []mcpcore.ToolSpec", resMap["tools"])
	}

	pluginCount := len(descs) - nativeCount
	if pluginCount <= 0 {
		t.Fatalf("expected registered plugin tools in addition to %d native tools, got total %d", nativeCount, len(descs))
	}

	seen := make(map[string]bool, len(descs))
	names := make([]string, 0, len(descs))
	for _, d := range descs {
		if d.Name == "" {
			t.Fatalf("registered tool has empty name: %+v", d)
		}
		if seen[d.Name] {
			t.Fatalf("duplicate registered tool name %q", d.Name)
		}
		seen[d.Name] = true
		names = append(names, d.Name)
	}
	t.Logf("enumerated %d registered MCP tools (%d native + %d plugin)", len(names), nativeCount, pluginCount)
	return srv, names, pluginCount
}

func assertValidEnvelope(t *testing.T, label string, resp *Response, wantResult bool) {
	t.Helper()
	if resp == nil {
		t.Fatalf("%s: nil response for request", label)
	}
	if resp.JSONRPC != "2.0" {
		t.Fatalf("%s: jsonrpc=%q, want 2.0", label, resp.JSONRPC)
	}
	hasResult := resp.Result != nil
	hasError := resp.Error != nil
	if hasResult == hasError {
		t.Fatalf("%s: invalid envelope: hasResult=%v hasError=%v resp=%+v", label, hasResult, hasError, resp)
	}
	if hasError && (resp.Error.Code == 0 || resp.Error.Message == "") {
		t.Fatalf("%s: incomplete RPC error: %+v", label, resp.Error)
	}
	if wantResult && !hasResult {
		t.Fatalf("%s: expected result, got error: %+v", label, resp.Error)
	}
	if _, err := json.Marshal(resp); err != nil {
		t.Fatalf("%s: response failed json.Marshal: %v", label, err)
	}
}

func assertValidEnvelopeConc(resp *Response) error {
	if resp == nil {
		return fmt.Errorf("nil response")
	}
	if resp.JSONRPC != "2.0" {
		return fmt.Errorf("jsonrpc=%q, want 2.0", resp.JSONRPC)
	}
	hasResult := resp.Result != nil
	hasError := resp.Error != nil
	if hasResult == hasError {
		return fmt.Errorf("invalid envelope: hasResult=%v hasError=%v", hasResult, hasError)
	}
	if hasError && (resp.Error.Code == 0 || resp.Error.Message == "") {
		return fmt.Errorf("incomplete RPC error: %+v", resp.Error)
	}
	if _, err := json.Marshal(resp); err != nil {
		return fmt.Errorf("json.Marshal failed: %v", err)
	}
	return nil
}

func TestMCPNegativeFramesAndNilGuards(t *testing.T) {
	srv, _, _ := newResilienceTestServer(t)
	ctx := context.Background()

	// Nil request and nil context guards.
	assertValidEnvelope(t, "nil request", srv.HandleRequest(ctx, nil), false)
	assertValidEnvelope(t, "nil context", srv.HandleRequest(nil, &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  "ping",
	}), true)

	// Malformed/empty/null raw JSON-RPC frames.
	rawCases := []struct {
		name     string
		frame    string
		wantCode int
	}{
		{"malformed_json", `{bad`, CodeParseError},
		{"empty_frame", ``, CodeParseError},
		{"null_frame", `null`, CodeInvalidRequest},
		{"empty_object", `{}`, CodeInvalidRequest},
		{"missing_method", `{"jsonrpc":"2.0","id":1}`, CodeInvalidRequest},
		{"bad_version", `{"jsonrpc":"1.0","id":1,"method":"ping"}`, CodeInvalidRequest},
	}
	for _, tc := range rawCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := srv.HandleRaw(ctx, []byte(tc.frame))
			if err != nil {
				t.Fatalf("HandleRaw returned unexpected error: %v", err)
			}
			assertValidEnvelope(t, tc.name, resp, false)
			if resp.Error.Code != tc.wantCode {
				t.Fatalf("%s: got error code %d, want %d (%s)", tc.name, resp.Error.Code, tc.wantCode, resp.Error.Message)
			}
		})
	}

	// Malformed, empty, and nil params across core methods.
	methods := []string{"tools/call", "resources/read", "resources/subscribe", "prompts/get"}
	for _, m := range methods {
		for _, pc := range []struct {
			name   string
			params json.RawMessage
		}{
			{"malformed", json.RawMessage(`{bad`)},
			{"empty_obj", json.RawMessage(`{}`)},
			{"nil_params", nil},
			{"null_params", json.RawMessage(`null`)},
		} {
			label := m + "/" + pc.name
			resp := srv.HandleRequest(ctx, &Request{
				JSONRPC: "2.0",
				ID:      json.RawMessage(`2`),
				Method:  m,
				Params:  pc.params,
			})
			assertValidEnvelope(t, label, resp, false)
			if resp.Error.Code != CodeInvalidParams {
				t.Fatalf("%s: got error code %d, want %d (%s)", label, resp.Error.Code, CodeInvalidParams, resp.Error.Message)
			}
		}
	}
}

func TestMCPAllToolsNegativeInputResilience(t *testing.T) {
	srv, toolNames, _ := newResilienceTestServer(t)
	ctx := context.Background()

	for _, name := range toolNames {
		name := name
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("tool %q panicked on negative input: %v", name, r)
				}
			}()

			// 1. Malformed JSON params frame targeting this tool.
			badFrame := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":{bad}}`, name)
			badResp, err := srv.HandleRaw(ctx, []byte(badFrame))
			if err != nil {
				t.Fatalf("malformed HandleRaw error: %v", err)
			}
			assertValidEnvelope(t, name+"/malformed", badResp, false)
			if badResp.Error.Code != CodeParseError {
				t.Fatalf("%s/malformed: got code %d, want %d", name, badResp.Error.Code, CodeParseError)
			}

			// 2. Empty arguments {}.
			emptyParams, _ := json.Marshal(map[string]any{"name": name, "arguments": map[string]any{}})
			emptyResp := srv.HandleRequest(ctx, &Request{
				JSONRPC: "2.0",
				ID:      json.RawMessage(`2`),
				Method:  "tools/call",
				Params:  emptyParams,
			})
			assertValidEnvelope(t, name+"/empty", emptyResp, true)
			if ctr, ok := emptyResp.Result.(*CallToolResult); !ok || len(ctr.Content) == 0 {
				t.Fatalf("%s/empty: expected non-empty *CallToolResult, got %#v", name, emptyResp.Result)
			}

			// 3. Omitted (nil) arguments.
			nilParams, _ := json.Marshal(map[string]any{"name": name})
			nilResp := srv.HandleRequest(ctx, &Request{
				JSONRPC: "2.0",
				ID:      json.RawMessage(`3`),
				Method:  "tools/call",
				Params:  nilParams,
			})
			assertValidEnvelope(t, name+"/nil_args", nilResp, true)
			if ctr, ok := nilResp.Result.(*CallToolResult); !ok || len(ctr.Content) == 0 {
				t.Fatalf("%s/nil_args: expected non-empty *CallToolResult, got %#v", name, nilResp.Result)
			}

			// 4. Explicit null arguments.
			nullResp := srv.HandleRequest(ctx, &Request{
				JSONRPC: "2.0",
				ID:      json.RawMessage(`4`),
				Method:  "tools/call",
				Params:  json.RawMessage(fmt.Sprintf(`{"name":%q,"arguments":null}`, name)),
			})
			assertValidEnvelope(t, name+"/null_args", nullResp, true)
			if ctr, ok := nullResp.Result.(*CallToolResult); !ok || len(ctr.Content) == 0 {
				t.Fatalf("%s/null_args: expected non-empty *CallToolResult, got %#v", name, nullResp.Result)
			}

			// 5. Direct raw Request with nil Params.
			rawNilResp := srv.HandleRequest(ctx, &Request{
				JSONRPC: "2.0",
				ID:      json.RawMessage(`5`),
				Method:  "tools/call",
				Params:  nil,
			})
			assertValidEnvelope(t, name+"/nil_params", rawNilResp, false)
			if rawNilResp.Error.Code != CodeInvalidParams {
				t.Fatalf("%s/nil_params: got code %d, want %d", name, rawNilResp.Error.Code, CodeInvalidParams)
			}
		})
	}
}

func TestMCPConcurrentListAndCallResilience(t *testing.T) {
	srv, toolNames, _ := newResilienceTestServer(t)
	ctx := context.Background()

	const workers = 12
	errCh := make(chan error, workers*40)
	var wg sync.WaitGroup

	// Concurrent plugin re-registration stresses tools/list slice copying under -race.
	mgr := userplugin.NewManager(userplugin.ManagerConfig{
		AppID: "aperture",
		Roots: []string{t.TempDir()},
	})
	RegisterDefaultBuiltins(mgr)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					errCh <- fmt.Errorf("worker %d panicked: %v", id, r)
				}
			}()

			if id == 0 {
				for i := 0; i < 6; i++ {
					if err := srv.RegisterPluginTools(mgr); err != nil {
						errCh <- fmt.Errorf("RegisterPluginTools iter %d: %w", i, err)
						return
					}
				}
			}

			for i := 0; i < len(toolNames); i++ {
				if i%4 == 0 {
					resp := srv.HandleRequest(ctx, &Request{
						JSONRPC: "2.0",
						ID:      json.RawMessage(fmt.Sprintf("%d", i)),
						Method:  "tools/list",
					})
					if err := assertValidEnvelopeConc(resp); err != nil {
						errCh <- fmt.Errorf("worker %d tools/list: %w", id, err)
						return
					}
				}

				name := toolNames[(i+id)%len(toolNames)]
				var resp *Response
				switch i % 3 {
				case 0:
					params, _ := json.Marshal(map[string]any{"name": name, "arguments": map[string]any{}})
					resp = srv.HandleRequest(ctx, &Request{
						JSONRPC: "2.0",
						ID:      json.RawMessage(fmt.Sprintf("%d", i)),
						Method:  "tools/call",
						Params:  params,
					})
				case 1:
					var err error
					resp, err = srv.HandleRaw(ctx, []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{bad`, i)))
					if err != nil {
						errCh <- fmt.Errorf("worker %d malformed HandleRaw: %w", id, err)
						return
					}
				case 2:
					resp = srv.HandleRequest(ctx, &Request{
						JSONRPC: "2.0",
						ID:      json.RawMessage(fmt.Sprintf("%d", i)),
						Method:  "tools/call",
						Params:  nil,
					})
				}
				if err := assertValidEnvelopeConc(resp); err != nil {
					errCh <- fmt.Errorf("worker %d tool %q: %w", id, name, err)
					return
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}
