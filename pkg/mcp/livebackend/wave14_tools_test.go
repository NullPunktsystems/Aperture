package livebackend

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
)

func TestWave14StudioMCPToolsParity(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	lb := New()
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb})
	ctx := context.Background()

	execRPC := func(name string, args map[string]any) (*mcp.CallToolResult, *mcp.Response) {
		raw, err := json.Marshal(map[string]any{"name": name, "arguments": args})
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		resp := srv.HandleRequest(ctx, &mcp.Request{
			JSONRPC: "2.0",
			ID:      json.RawMessage(`1`),
			Method:  "tools/call",
			Params:  raw,
		})
		if resp.Error != nil {
			return nil, resp
		}
		ctr, _ := resp.Result.(*mcp.CallToolResult)
		return ctr, resp
	}

	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		ctr, resp := execRPC(name, args)
		if resp.Error != nil {
			t.Fatalf("CallTool(%s) RPC error: %+v", name, resp.Error)
		}
		if ctr == nil || ctr.IsError {
			t.Fatalf("CallTool(%s) domain error: %+v", name, ctr)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(ctr.Content[0].Text), &out); err != nil {
			t.Fatalf("unmarshal %s: %v (raw=%s)", name, err, ctr.Content[0].Text)
		}
		return out
	}

	// 1. trade_study_run (2D carpet study with CSV output)
	ts := call("trade_study_run", map[string]any{
		"axis_x_param": "half_span_m",
		"axis_x_steps": 2,
		"axis_y_param": "sweep_deg",
		"axis_y_steps": 2,
		"flight_mach":  0.18,
		"format":       "csv",
	})
	if is2D, _ := ts["is_2d"].(bool); !is2D {
		t.Fatalf("expected 2D trade study, got %+v", ts)
	}
	if csvStr, _ := ts["csv"].(string); !strings.Contains(csvStr, "l_over_d") {
		t.Fatalf("expected CSV trade study output, got %q", csvStr)
	}

	// 2-4. equations_set, equations_list, equations_eval
	_ = call("equations_set", map[string]any{
		"name":        "wing_span",
		"value":       12.0,
		"bind_target": "wings.main.span_m",
	})
	_ = call("equations_set", map[string]any{
		"name": "half_span",
		"expr": "0.5 * wing_span",
	})
	eqList := call("equations_list", map[string]any{})
	vals, _ := eqList["values"].(map[string]any)
	if vals["half_span"] != 6.0 {
		t.Fatalf("expected half_span=6.0, got %+v", vals)
	}
	eqEval := call("equations_eval", map[string]any{"apply": true})
	if applied, _ := eqEval["applied"].(bool); !applied {
		t.Fatalf("expected equations_eval apply=true, got %+v", eqEval)
	}

	// 5. script_execute
	sc := call("script_execute", map[string]any{
		"source": "sweep alpha_deg from 0.0 to 4.0 step 2.0 {\n  run aero(mach=0.18, alpha=alpha_deg, alt=1000)\n  record\n}\n",
		"format": "csv",
	})
	if rows, _ := sc["rows"].([]any); len(rows) != 3 {
		t.Fatalf("expected 3 script sweep rows, got %d", len(rows))
	}

	// 6. montecarlo_run
	mc := call("montecarlo_run", map[string]any{
		"num_samples": 8,
		"seed":        42,
	})
	if mc["num_samples"] == nil && mc["NumSamples"] == nil {
		t.Fatalf("expected non-empty Monte Carlo report, got %+v", mc)
	}

	// 7. report_export (unlocked + Free-Eval license gate check)
	outPath := filepath.Join(t.TempDir(), "report.md")
	rep := call("report_export", map[string]any{
		"format":      "markdown",
		"output_path": outPath,
	})
	if content, _ := rep["content"].(string); !strings.Contains(content, "Aperture Engineering Report") {
		t.Fatalf("unexpected report content: %q", content)
	}
	for _, badPath := range []string{"/tmp/../etc/evil.md", "/etc/evil.md", "../escape.md"} {
		ctrBad, respBad := execRPC("report_export", map[string]any{
			"format":      "markdown",
			"output_path": badPath,
		})
		if respBad.Error == nil && (ctrBad == nil || !ctrBad.IsError) {
			t.Fatalf("expected report_export to reject unsafe output_path %q", badPath)
		}
	}
	evalgate.EnforceInTests(true)
	ctr, resp := execRPC("report_export", map[string]any{"format": "markdown"})
	if resp.Error == nil && (ctr == nil || !ctr.IsError) {
		t.Fatalf("expected report_export to fail under Free-Eval license gate")
	}
}
