package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func TestHumanModeGateAndDispatch(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	mockSock := filepath.Join(tmp, "ide-human-mock.sock")
	ln, err := net.Listen("unix", mockSock)
	if err != nil {
		t.Fatalf("listen mock socket: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadBytes('\n')
			var req map[string]any
			_ = json.Unmarshal(line, &req)
			method, _ := req["method"].(string)
			var payload map[string]any
			switch method {
			case "ide.human_interact":
				payload = map[string]any{
					"jsonrpc": "2.0",
					"id":      req["id"],
					"result":  map[string]any{"active_tab": "cad", "component_count": 3},
				}
			case "ide.human_usability_audit":
				payload = map[string]any{
					"jsonrpc": "2.0",
					"id":      req["id"],
					"result":  map[string]any{"overall_pass": true, "passed_checks": 7, "total_checks": 7},
				}
			default:
				payload = map[string]any{
					"jsonrpc": "2.0",
					"id":      req["id"],
					"error":   map[string]any{"code": -32601, "message": "unknown method"},
				}
			}
			raw, _ := json.Marshal(payload)
			_, _ = conn.Write(append(raw, '\n'))
			_ = conn.Close()
		}
	}()

	t.Run("disabled_without_flag_or_arg", func(t *testing.T) {
		srv := NewServer(ServerConfig{Backend: NewHeadlessBackend(), HumanMode: false})
		defer srv.Shutdown()

		for _, tool := range []string{"ide_human_interact", "ide_human_usability_audit"} {
			params, _ := json.Marshal(map[string]any{
				"name":      tool,
				"arguments": map[string]any{"socket_path": mockSock},
			})
			resp := srv.HandleRequest(ctx, &Request{
				JSONRPC: "2.0",
				ID:      json.RawMessage("1"),
				Method:  "tools/call",
				Params:  params,
			})
			ctr, ok := resp.Result.(*CallToolResult)
			if !ok || !ctr.IsError {
				t.Fatalf("%s: expected IsError=true when human mode disabled, got %+v", tool, resp.Result)
			}
			if !strings.Contains(ctr.Content[0].Text, "--human-mode") {
				t.Fatalf("%s: expected error mentioning --human-mode, got %s", tool, ctr.Content[0].Text)
			}
		}
	})

	t.Run("enabled_via_tool_arg", func(t *testing.T) {
		srv := NewServer(ServerConfig{Backend: NewHeadlessBackend(), HumanMode: false})
		defer srv.Shutdown()

		params, _ := json.Marshal(map[string]any{
			"name": "ide_human_interact",
			"arguments": map[string]any{
				"socket_path": mockSock,
				"human_mode":  true,
				"action":      "scroll_zoom",
				"scroll_y":    -120,
			},
		})
		resp := srv.HandleRequest(ctx, &Request{
			JSONRPC: "2.0",
			ID:      json.RawMessage("2"),
			Method:  "tools/call",
			Params:  params,
		})
		ctr, ok := resp.Result.(*CallToolResult)
		if !ok || ctr.IsError {
			t.Fatalf("expected success with human_mode: true arg, got %+v", resp.Result)
		}
		if !strings.Contains(ctr.Content[0].Text, `"human_mode":true`) {
			t.Fatalf("unexpected response text: %s", ctr.Content[0].Text)
		}
	})

	t.Run("enabled_via_server_flag_and_attached_backend", func(t *testing.T) {
		srv := NewServer(ServerConfig{
			Backend:   NewIDEAttachedBackend(mockSock),
			HumanMode: true,
		})
		defer srv.Shutdown()

		params, _ := json.Marshal(map[string]any{
			"name":      "ide_human_usability_audit",
			"arguments": map[string]any{},
		})
		resp := srv.HandleRequest(ctx, &Request{
			JSONRPC: "2.0",
			ID:      json.RawMessage("3"),
			Method:  "tools/call",
			Params:  params,
		})
		ctr, ok := resp.Result.(*CallToolResult)
		if !ok || ctr.IsError {
			t.Fatalf("expected success with ServerConfig.HumanMode=true, got %+v", resp.Result)
		}
		if !strings.Contains(ctr.Content[0].Text, `"overall_pass":true`) {
			t.Fatalf("unexpected audit response text: %s", ctr.Content[0].Text)
		}
	})
}
