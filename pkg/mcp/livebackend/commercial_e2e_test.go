//go:build !internal_research

package livebackend

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
)

func TestCommercialLiveBackendCivilianWorkflow(t *testing.T) {
	lb := New()
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb})
	ctx := context.Background()

	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		params, err := json.Marshal(map[string]any{"name": name, "arguments": args})
		if err != nil {
			t.Fatalf("marshal params: %v", err)
		}
		resp := srv.HandleRequest(ctx, &mcp.Request{
			JSONRPC: "2.0",
			ID:      []byte("1"),
			Method:  "tools/call",
			Params:  params,
		})
		if resp.Error != nil {
			t.Fatalf("tool %s RPC error: %+v", name, resp.Error)
		}
		res, ok := resp.Result.(*mcp.CallToolResult)
		if !ok || res.IsError || len(res.Content) == 0 {
			t.Fatalf("tool %s failed: %+v", name, resp.Result)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(res.Content[0].Text), &out); err != nil {
			t.Fatalf("decode tool %s result: %v (%s)", name, err, res.Content[0].Text)
		}
		return out
	}

	for _, tmpl := range []string{"c172", "b747_100", "hale_uav"} {
		call("project_create", map[string]any{
			"path":     t.TempDir() + "/" + tmpl + ".aperture",
			"name":     "Commercial " + tmpl,
			"template": tmpl,
		})
		aero := call("aero_vlm_run", map[string]any{"mach": 0.25, "alpha_deg": 4.0})
		if aero["coeffs"] == nil {
			t.Fatalf("aero_vlm_run(%s) missing coeffs: %+v", tmpl, aero)
		}
	}

	call("aircraft_new_blank", map[string]any{"name": "Civil Survey UAV", "class": "uav"})
	cat := call("hardware_catalog", map[string]any{})
	if cat["count"] == nil {
		t.Fatalf("hardware_catalog missing count: %+v", cat)
	}
}
