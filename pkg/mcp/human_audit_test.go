package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
)

func TestRunHumanAuditKernelChecks(t *testing.T) {
	t.Parallel()

	checks := RunHumanAuditKernelChecks(context.Background())
	wantNames := []string{
		"blank_empty_check",
		"delete_all_zero_ghost_check",
		"catalog_spawn_all_categories_check",
		"blueprint_lossless_svg_check",
	}
	if len(checks) != len(wantNames) {
		t.Fatalf("got %d kernel audit checks, want %d", len(checks), len(wantNames))
	}
	for i, want := range wantNames {
		c := checks[i]
		if c.Name != want {
			t.Errorf("check[%d].Name = %q, want %q", i, c.Name, want)
		}
		if c.Status != "PASS" {
			t.Errorf("check %q failed: status=%q summary=%s measured=%+v", c.Name, c.Status, c.Summary, c.Measured)
		}
	}

	// Verify catalog_spawn_all_categories_check exercised the full 93-item OEM/ATA catalog.
	catCheck := checks[2]
	if entries, _ := catCheck.Measured["catalog_entries"].(int); entries < 93 {
		t.Errorf("catalog_spawn_all_categories_check catalog_entries = %d, want >= 93", entries)
	}
	if cats, _ := catCheck.Measured["categories_covered"].(int); cats != 7 {
		t.Errorf("catalog_spawn_all_categories_check categories_covered = %d, want 7", cats)
	}
	if engines, _ := catCheck.Measured["engine_entries_checked"].(int); engines < 10 {
		t.Errorf("catalog_spawn_all_categories_check engine_entries_checked = %d, want >= 10", engines)
	}
}

func TestHumanUsabilityAuditMergesKernelChecks(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tmp := t.TempDir()
	mockSock := filepath.Join(tmp, "ide-audit-r2.sock")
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
			payload := map[string]any{
				"jsonrpc": "2.0",
				"id":      req["id"],
				"result": map[string]any{
					"overall_pass":  true,
					"passed_checks": 7,
					"total_checks":  7,
					"checks": []map[string]any{
						{"name": "zoom_scroll", "status": "PASS", "summary": "ok"},
					},
				},
			}
			raw, _ := json.Marshal(payload)
			_, _ = conn.Write(append(raw, '\n'))
			_ = conn.Close()
		}
	}()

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
		ID:      json.RawMessage("1"),
		Method:  "tools/call",
		Params:  params,
	})
	ctr, ok := resp.Result.(*CallToolResult)
	if !ok || ctr.IsError {
		t.Fatalf("ide_human_usability_audit failed: %+v", resp.Result)
	}

	var out map[string]any
	if err := json.Unmarshal([]byte(ctr.Content[0].Text), &out); err != nil {
		t.Fatalf("unmarshal audit output: %v", err)
	}
	if out["overall_pass"] != true {
		t.Fatalf("expected overall_pass=true, got %+v", out)
	}
	if got := out["passed_checks"].(float64); got != 11 {
		t.Errorf("passed_checks = %.0f, want 11", got)
	}
	if got := out["total_checks"].(float64); got != 11 {
		t.Errorf("total_checks = %.0f, want 11", got)
	}

	rawChecks, ok := out["checks"].([]any)
	if !ok || len(rawChecks) != 5 {
		t.Fatalf("expected 5 check entries (1 mock + 4 kernel), got %d: %+v", len(rawChecks), out["checks"])
	}
	seen := make(map[string]string, len(rawChecks))
	for _, rc := range rawChecks {
		cm, _ := rc.(map[string]any)
		name, _ := cm["name"].(string)
		status, _ := cm["status"].(string)
		seen[name] = status
	}
	for _, want := range []string{
		"zoom_scroll",
		"blank_empty_check",
		"delete_all_zero_ghost_check",
		"catalog_spawn_all_categories_check",
		"blueprint_lossless_svg_check",
	} {
		if seen[want] != "PASS" {
			t.Errorf("check %q status = %q, want PASS", want, seen[want])
		}
	}
}

func TestMergeKernelAuditChecksPreservesIPCFailure(t *testing.T) {
	t.Parallel()

	out := map[string]any{
		"overall_pass":  false,
		"passed_checks": 6.0,
		"total_checks":  7.0,
		"checks":        []any{},
	}
	mergeKernelAuditChecks(out, RunHumanAuditKernelChecks(context.Background()))
	if out["overall_pass"] != false {
		t.Fatalf("expected overall_pass=false when IPC audit failed, got %+v", out["overall_pass"])
	}
	if out["passed_checks"] != 10 || out["total_checks"] != 11 {
		t.Fatalf("unexpected counts: passed=%v total=%v", out["passed_checks"], out["total_checks"])
	}
}
