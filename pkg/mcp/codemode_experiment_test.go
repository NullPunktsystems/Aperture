package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode"
	codemodecli "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/cli"
	codemodemcp "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/mcp"
)

func newCodeModeTestServer(t *testing.T) *mcp.Server {
	t.Helper()
	srv := mcp.NewServer(mcp.ServerConfig{
		Name:    "aperture-mcp",
		Version: "1.0.0",
		Backend: livebackend.New(),
	})
	t.Cleanup(srv.Shutdown)
	return srv
}

func rpcCallCodeMode(t *testing.T, srv *codemodemcp.Server, id int, method string, params any) map[string]any {
	t.Helper()
	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
	}
	if params != nil {
		req["params"] = params
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal %s: %v", method, err)
	}
	respRaw := srv.HandleRaw(context.Background(), raw)
	var out map[string]any
	if err := json.Unmarshal(respRaw, &out); err != nil {
		t.Fatalf("unmarshal %s response: %v (raw=%s)", method, err, string(respRaw))
	}
	return out
}

func extractMCPTextJSON(t *testing.T, resp map[string]any) (map[string]any, bool) {
	t.Helper()
	if resp["error"] != nil {
		t.Fatalf("unexpected RPC error: %+v", resp["error"])
	}
	res, _ := resp["result"].(map[string]any)
	isErr, _ := res["isError"].(bool)
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("empty MCP content: %+v", resp)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	var decoded map[string]any
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		return map[string]any{"raw_text": text}, isErr
	}
	return decoded, isErr
}

func TestCodeModeCatalogAndTokenSavings(t *testing.T) {
	srv := newCodeModeTestServer(t)

	reg, err := srv.CodeModeRegistry()
	if err != nil {
		t.Fatalf("CodeModeRegistry: %v", err)
	}
	catalog := mcp.ToolSchemaRegistry()
	wantMin := len(catalog) + mcp.AeroPolicyExtraToolCount
	if reg.Len() != wantMin {
		t.Fatalf("ported tool count mismatch: got %d, want %d (catalog=%d + aero_policy=%d)", reg.Len(), wantMin, len(catalog), mcp.AeroPolicyExtraToolCount)
	}
	for _, td := range catalog {
		if _, ok := reg.Get(td.Name); !ok {
			t.Errorf("legacy tool alias %q missing from CodeModeRegistry", td.Name)
		}
	}

	cmSrv, err := srv.CodeModeMCPServer(codemodemcp.ServerConfig{
		AppName:   "aperture-mcp",
		Version:   "1.0.0",
		Mode:      codemodemcp.ModeCodeMode,
		TierLabel: "pro",
	})
	if err != nil {
		t.Fatalf("CodeModeMCPServer(codemode): %v", err)
	}
	classicSrv, err := srv.CodeModeMCPServer(codemodemcp.ServerConfig{
		AppName:           "aperture-mcp",
		Version:           "1.0.0",
		Mode:              codemodemcp.ModeClassic,
		TierLabel:         "pro",
		ClassicUseAliases: true,
	})
	if err != nil {
		t.Fatalf("CodeModeMCPServer(classic): %v", err)
	}

	listReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	cmBytes := cmSrv.HandleRaw(context.Background(), listReq)
	classicBytes := classicSrv.HandleRaw(context.Background(), listReq)

	if len(cmBytes) > 4500 {
		t.Fatalf("Code-Mode tools/list exceeds 4,500B budget: %d bytes", len(cmBytes))
	}
	savingsPct := (1.0 - float64(len(cmBytes))/float64(len(classicBytes))) * 100.0
	t.Logf("APERTURE CODE-MODE METRICS: tools=%d classic_bytes=%d (~%d tokens) codemode_bytes=%d (~%d tokens) savings=%.2f%%",
		reg.Len(), len(classicBytes), len(classicBytes)/4, len(cmBytes), len(cmBytes)/4, savingsPct)

	// Verify info tool returns clean metadata with zero host paths or secrets.
	infoResp := rpcCallCodeMode(t, cmSrv, 2, "tools/call", map[string]any{
		"name":      "info",
		"arguments": map[string]any{},
	})
	infoJSON, isErr := extractMCPTextJSON(t, infoResp)
	if isErr {
		t.Fatalf("info returned error: %+v", infoJSON)
	}
	infoRaw, _ := json.Marshal(infoJSON)
	for _, forbidden := range []string{"/home/", "/mnt/", "secret", "token", "password"} {
		if strings.Contains(strings.ToLower(string(infoRaw)), forbidden) {
			t.Fatalf("info leaked forbidden substring %q: %s", forbidden, string(infoRaw))
		}
	}
	if int(infoJSON["tool_count"].(float64)) != reg.Len() {
		t.Fatalf("info tool_count=%v, want %d", infoJSON["tool_count"], reg.Len())
	}
}

func TestCodeModeSearchExecuteAndPolicies(t *testing.T) {
	srv := newCodeModeTestServer(t)

	cmSrv, err := srv.CodeModeMCPServer(codemodemcp.ServerConfig{
		AppName:   "aperture-mcp",
		Version:   "1.0.0",
		Mode:      codemodemcp.ModeCodeMode,
		TierLabel: "pro",
	})
	if err != nil {
		t.Fatalf("CodeModeMCPServer: %v", err)
	}

	// 1. Search JS query finds real Aperture tools from pre-resolved spec.
	searchResp := rpcCallCodeMode(t, cmSrv, 10, "tools/call", map[string]any{
		"name": "search",
		"arguments": map[string]any{
			"code": `() => tools.filter(t => t.name.startsWith("aero.") || t.name.startsWith("aircraft.")).map(t => t.name)`,
		},
	})
	searchData, isErr := extractMCPTextJSON(t, searchResp)
	if isErr {
		t.Fatalf("search failed: %+v", searchData)
	}
	foundRaw, _ := json.Marshal(searchData)
	if !strings.Contains(string(foundRaw), "aircraft.inspect") || !strings.Contains(string(foundRaw), "aero.drag_buildup") {
		t.Fatalf("search did not find expected Aperture tools: %s", string(foundRaw))
	}

	// 2. Execute JS script chaining 3 real Aperture app.call() steps.
	execResp := rpcCallCodeMode(t, cmSrv, 11, "tools/call", map[string]any{
		"name": "execute",
		"arguments": map[string]any{
			"code": `() => {
				const ac = app.call("aircraft.inspect", {});
				const drag = app.call("aero.drag_buildup", { mach: 0.65, altitude_m: 3000 });
				const cat = app.call("hardware.catalog", { category: "engine" });
				return {
					aircraft_name: ac.name,
					cd0_total: drag.cd0_total,
					catalog_ok: cat !== null
				};
			}`,
		},
	})
	execData, isErr := extractMCPTextJSON(t, execResp)
	if isErr {
		t.Fatalf("execute failed: %+v", execData)
	}
	if int(execData["call_count"].(float64)) != 3 {
		t.Fatalf("expected call_count=3, got %+v", execData)
	}
	resultMap, _ := execData["result"].(map[string]any)
	if resultMap["cd0_total"] == nil {
		t.Fatalf("expected real aero.drag_buildup cd0_total in chained result, got %+v", resultMap)
	}

	// 3. ReadOnly blocks a real mutating Aperture tool (wing_upsert).
	reg, err := srv.CodeModeRegistry()
	if err != nil {
		t.Fatal(err)
	}
	_, err = reg.Call(context.Background(), codemode.CallOptions{ReadOnly: true}, "wing.upsert", json.RawMessage(`{}`))
	if !errors.Is(err, codemode.ErrReadOnly) {
		t.Fatalf("expected ErrReadOnly for wing.upsert in ReadOnly mode, got %v", err)
	}
	roSrv, err := srv.CodeModeMCPServer(codemodemcp.ServerConfig{
		AppName:  "aperture-mcp",
		Version:  "1.0.0",
		Mode:     codemodemcp.ModeCodeMode,
		ReadOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	roResp := rpcCallCodeMode(t, roSrv, 12, "tools/call", map[string]any{
		"name": "execute",
		"arguments": map[string]any{
			"code": `() => app.call("wing.upsert", { id: "blocked_wing" })`,
		},
	})
	roData, roErr := extractMCPTextJSON(t, roResp)
	roRaw, _ := json.Marshal(roData)
	if !roErr || !strings.Contains(strings.ToLower(string(roRaw)), "read-only") {
		t.Fatalf("expected read-only denial in execute, got isErr=%v data=%s", roErr, string(roRaw))
	}

	// 4. GateChecker blocks a gated tool before handler runs.
	gateErr := errors.New("enterprise tier required")
	var gatedFeature string
	_, err = reg.Call(context.Background(), codemode.CallOptions{
		GateChecker: func(_ context.Context, feature string) error {
			gatedFeature = feature
			return gateErr
		},
	}, "aircraft.inspect", json.RawMessage(`{}`))
	if !errors.Is(err, codemode.ErrGateDenied) || !errors.Is(err, gateErr) {
		t.Fatalf("expected ErrGateDenied, got %v", err)
	}
	if gatedFeature != "aircraft_inspect" {
		t.Fatalf("expected gate feature aircraft_inspect, got %q", gatedFeature)
	}
}

func TestCodeModeClassicParityAndCLI(t *testing.T) {
	srv := newCodeModeTestServer(t)

	// 1. ModeClassic parity calling real tools by legacy alias name.
	classicSrv, err := srv.CodeModeMCPServer(codemodemcp.ServerConfig{
		AppName:           "aperture-mcp",
		Version:           "1.0.0",
		Mode:              codemodemcp.ModeClassic,
		ClassicUseAliases: true,
	})
	if err != nil {
		t.Fatalf("CodeModeMCPServer(classic): %v", err)
	}
	resp := rpcCallCodeMode(t, classicSrv, 20, "tools/call", map[string]any{
		"name":      "aero_drag_buildup",
		"arguments": map[string]any{"mach": 0.65, "altitude_m": 3000.0},
	})
	data, isErr := extractMCPTextJSON(t, resp)
	if isErr || data["cd0_total"] == nil {
		t.Fatalf("classic aero_drag_buildup failed: isErr=%v data=%+v", isErr, data)
	}

	// 2. Generated CLI smoke test: --help, real read-only tool --json, completion bash, docs-md.
	runCLI := func(args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		runner, err := srv.CodeModeCLIRunner(codemodecli.Config{
			AppName: "aperture-mcp cli",
			Version: "1.0.0",
			Stdout:  &stdout,
			Stderr:  &stderr,
		})
		if err != nil {
			t.Fatalf("CodeModeCLIRunner: %v", err)
		}
		code := runner.Run(context.Background(), args)
		return code, stdout.String(), stderr.String()
	}

	if code, out, errOut := runCLI("--help"); code != codemodecli.ExitOK || !strings.Contains(out, "aircraft") {
		t.Fatalf("CLI --help failed: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI("aircraft", "inspect", "--json"); code != codemodecli.ExitOK || !strings.Contains(out, "name") {
		t.Fatalf("CLI aircraft inspect --json failed: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI("completion", "bash"); code != codemodecli.ExitOK || !strings.Contains(out, "complete") {
		t.Fatalf("CLI completion bash failed: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI("docs-md"); code != codemodecli.ExitOK || !strings.Contains(out, "aircraft inspect") {
		t.Fatalf("CLI docs-md failed: code=%d out=%q err=%q", code, out, errOut)
	}
}
