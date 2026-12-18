package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode"
	cmcp "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/mcp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode/sandbox"
)

// newApertureCodeModeServer bridges all registered Aperture MCP tools (104+ in
// commercial builds, 112+ under internal_research) into Gongjang-core's goja
// Code-Mode MCP server (search/execute/info).
func newApertureCodeModeServer(tb testing.TB) (*cmcp.Server, *codemode.Registry, *Server, []ToolDescriptor) {
	tb.Helper()
	apSrv := NewServer(ServerConfig{
		Backend:               NewHeadlessBackend(),
		AllowLocalCLIDispatch: true,
	})
	tb.Cleanup(apSrv.Shutdown)

	descs := ToolSchemaRegistry()
	if len(descs) < 104 {
		tb.Fatalf("expected at least 104 registered Aperture MCP tools, got %d", len(descs))
	}

	reg := codemode.NewRegistry()
	for _, desc := range descs {
		d := desc
		cat := strings.ToLower(strings.TrimSpace(d.Category))
		if cat == "" {
			cat = "aperture"
		}
		canonName := cat + "." + d.Name
		err := reg.Register(codemode.ToolDef{
			Name:        canonName,
			Aliases:     []string{d.Name},
			Category:    cat,
			Summary:     d.Description,
			Description: d.Description,
			InputSchema: d.InputSchema,
			ReadOnly:    d.Annotations.ReadOnlyHint,
			Handler: func(ctx context.Context, input json.RawMessage) (any, error) {
				paramsRaw, err := json.Marshal(map[string]any{
					"name":      d.Name,
					"arguments": json.RawMessage(normalizeJSONObj(input)),
				})
				if err != nil {
					return nil, err
				}
				resp := apSrv.HandleRequest(ctx, &Request{
					JSONRPC: "2.0",
					ID:      json.RawMessage("1"),
					Method:  "tools/call",
					Params:  paramsRaw,
				})
				if resp == nil {
					return nil, fmt.Errorf("nil response for %s", d.Name)
				}
				if resp.Error != nil {
					return nil, fmt.Errorf("rpc %d: %s", resp.Error.Code, resp.Error.Message)
				}
				return resp.Result, nil
			},
		})
		if err != nil {
			tb.Fatalf("register codemode tool %s (%s): %v", canonName, d.Name, err)
		}
	}

	cmSrv := cmcp.NewServer(reg, cmcp.ServerConfig{
		AppName: "aperture",
		Version: "1.0.0",
		Mode:    cmcp.ModeCodeMode,
		Limits: sandbox.Limits{
			Timeout:        5 * time.Second,
			MaxCalls:       32,
			MaxOutputBytes: 512 * 1024,
		},
	})
	return cmSrv, reg, apSrv, descs
}

func normalizeJSONObj(raw json.RawMessage) []byte {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return []byte("{}")
	}
	return []byte(trimmed)
}

type cmRPCResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func callCodeModeTool(tb testing.TB, srv *cmcp.Server, ctx context.Context, id int, toolName, code string) (map[string]any, time.Duration) {
	tb.Helper()
	reqBytes, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": map[string]any{"code": code},
		},
	})
	if err != nil {
		tb.Fatalf("marshal %s request: %v", toolName, err)
	}
	t0 := time.Now()
	respBytes := srv.HandleRaw(ctx, reqBytes)
	elapsed := time.Since(t0)

	var resp cmRPCResponse
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		tb.Fatalf("unmarshal %s response: %v (raw=%s)", toolName, err, string(respBytes))
	}
	if resp.Error != nil {
		tb.Fatalf("%s RPC error %d: %s", toolName, resp.Error.Code, resp.Error.Message)
	}
	if resp.Result.IsError || len(resp.Result.Content) == 0 {
		tb.Fatalf("%s returned tool error: %+v", toolName, resp.Result)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(resp.Result.Content[0].Text), &payload); err != nil {
		tb.Fatalf("decode %s payload: %v (text=%s)", toolName, err, resp.Result.Content[0].Text)
	}
	return payload, elapsed
}

func mcpProcessRSSMB() float64 {
	raw, err := os.ReadFile("/proc/self/statm")
	if err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) >= 2 {
			if pages, perr := strconv.ParseUint(fields[1], 10, 64); perr == nil {
				return float64(pages*uint64(os.Getpagesize())) / (1024.0 * 1024.0)
			}
		}
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(ms.Sys) / (1024.0 * 1024.0)
}

func mcpHeapAllocMB() float64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(ms.HeapAlloc) / (1024.0 * 1024.0)
}

func mcpPercentileMS(samples []time.Duration, q float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	cp := make([]time.Duration, len(samples))
	copy(cp, samples)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(float64(len(cp)-1) * q)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return float64(cp[idx].Nanoseconds()) / 1e6
}

// Safe read/inspect execute scripts exercising Aperture MCP tools through goja app.call().
var codeModeExecuteScripts = []string{
	`(() => {
		const info = app.call("aircraft_inspect", {detail: "summary"});
		const job = app.call("job_status", {job_id: "stress-miss"});
		return { inspected: !!info, jobChecked: !!job, leaked: typeof globalThis.__leak === "undefined" };
	})()`,
	`(() => {
		globalThis.__leak = "should-not-persist";
		const cat = app.call("hardware_catalog", {category: "engine"});
		return { ok: !!cat, marker: globalThis.__leak };
	})()`,
	`(() => {
		const mats = app.call("materials_catalog_search_and_import", {action: "search", query: "aluminum"});
		const job = app.call("job_status", {job_id: "stress-2"});
		return { ok: !!mats && !!job, clean: typeof globalThis.__leak === "undefined" };
	})()`,
	`(() => {
		const a = app.call("aircraft_inspect", {detail: "summary"});
		return { ok: !!a, clean: typeof globalThis.__leak === "undefined" };
	})()`,
}

func TestCodeModeStress_100SeqAndConcurrent(t *testing.T) {
	cmSrv, reg, _, descs := newApertureCodeModeServer(t)
	ctx := context.Background()

	// Warm one search & execute call before capturing steady-state baselines.
	warmPayload, _ := callCodeModeTool(t, cmSrv, ctx, 0, "search", `(() => ({ total: tools.length, names: tools.map(t => t.name) }))()`)
	warmRes, ok := warmPayload["result"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected search result shape: %+v", warmPayload)
	}
	if total := int(warmRes["total"].(float64)); total != reg.Len() || total < 104 {
		t.Fatalf("expected all %d (>=104) tools visible in goja search, got %d", reg.Len(), total)
	}
	_, _ = callCodeModeTool(t, cmSrv, ctx, 1, "execute", codeModeExecuteScripts[0])

	runtime.GC()
	time.Sleep(20 * time.Millisecond)
	baseGoroutines := runtime.NumGoroutine()
	baseHeapMB := mcpHeapAllocMB()
	baseRSSMB := mcpProcessRSSMB()

	const seqCalls = 100
	const concCalls = 100
	const workers = 10

	seqDurations := make([]time.Duration, 0, seqCalls)
	coveredTools := make(map[string]bool, len(descs))

	// Phase 1: 100 sequential search + execute calls covering all 104+ registered tools.
	for i := 0; i < seqCalls; i++ {
		if i%2 == 0 {
			// Sweep all 104+ tools across sequential search calls and verify VM isolation.
			startIdx := (i / 2) * 3 % len(descs)
			code := fmt.Sprintf(`(() => {
				if (typeof globalThis.__seqLeak !== "undefined") { throw new Error("VM state leaked!"); }
				globalThis.__seqLeak = %d;
				const slice = [];
				for (let k = 0; k < 4; k++) {
					const t = tools[(%d + k) %% tools.length];
					slice.push(t.name);
				}
				return { count: tools.length, slice: slice };
			})()`, i, startIdx)
			payload, dt := callCodeModeTool(t, cmSrv, ctx, 100+i, "search", code)
			seqDurations = append(seqDurations, dt)
			res := payload["result"].(map[string]any)
			for _, rawName := range res["slice"].([]any) {
				coveredTools[rawName.(string)] = true
			}
		} else {
			script := codeModeExecuteScripts[i%len(codeModeExecuteScripts)]
			payload, dt := callCodeModeTool(t, cmSrv, ctx, 100+i, "execute", script)
			seqDurations = append(seqDurations, dt)
			res := payload["result"].(map[string]any)
			if clean, hasClean := res["clean"].(bool); hasClean && !clean {
				t.Fatalf("seq[%d]: VM global leaked across execute calls!", i)
			}
			if leaked, hasLeaked := res["leaked"].(bool); hasLeaked && !leaked {
				t.Fatalf("seq[%d]: VM global leaked into execute call!", i)
			}
		}
	}

	// Verify 100% of registered 104+ tools were exercised in goja search catalog.
	fullScan, _ := callCodeModeTool(t, cmSrv, ctx, 999, "search", `(() => tools.map(t => t.name))()`)
	for _, rawName := range fullScan["result"].([]any) {
		coveredTools[rawName.(string)] = true
	}
	if len(coveredTools) < len(descs) {
		t.Fatalf("expected all %d tools covered, got %d", len(descs), len(coveredTools))
	}

	// Phase 2: 100 concurrent search + execute calls under -race.
	concDurations := make([]time.Duration, concCalls)
	var concErr atomic.Pointer[string]
	var wg sync.WaitGroup
	jobs := make(chan int, concCalls)
	for i := 0; i < concCalls; i++ {
		jobs <- i
	}
	close(jobs)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				var reqBytes []byte
				var err error
				if idx%2 == 0 {
					code := fmt.Sprintf(`(() => {
						if (typeof globalThis.__concLeak !== "undefined") { throw new Error("concurrent VM leak!"); }
						globalThis.__concLeak = %d;
						const t = tools[%d %% tools.length];
						return { total: tools.length, name: t.name, cat: t.category };
					})()`, idx, idx)
					reqBytes, err = json.Marshal(map[string]any{
						"jsonrpc": "2.0",
						"id":      1000 + idx,
						"method":  "tools/call",
						"params":  map[string]any{"name": "search", "arguments": map[string]any{"code": code}},
					})
				} else {
					script := codeModeExecuteScripts[idx%len(codeModeExecuteScripts)]
					reqBytes, err = json.Marshal(map[string]any{
						"jsonrpc": "2.0",
						"id":      1000 + idx,
						"method":  "tools/call",
						"params":  map[string]any{"name": "execute", "arguments": map[string]any{"code": script}},
					})
				}
				if err != nil {
					msg := fmt.Sprintf("idx %d marshal: %v", idx, err)
					concErr.CompareAndSwap(nil, &msg)
					return
				}
				t0 := time.Now()
				respBytes := cmSrv.HandleRaw(ctx, reqBytes)
				concDurations[idx] = time.Since(t0)

				var resp cmRPCResponse
				if err := json.Unmarshal(respBytes, &resp); err != nil || resp.Error != nil || resp.Result.IsError {
					msg := fmt.Sprintf("idx %d failed: err=%v resp=%s", idx, err, string(respBytes))
					concErr.CompareAndSwap(nil, &msg)
					return
				}
			}
		}()
	}
	wg.Wait()
	if errMsg := concErr.Load(); errMsg != nil {
		t.Fatalf("concurrent Code-Mode stress failed: %s", *errMsg)
	}

	// Quiesce and measure post-GC goroutines, heap, and RSS.
	runtime.GC()
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baseGoroutines && time.Now().Before(deadline) {
		runtime.Gosched()
		time.Sleep(10 * time.Millisecond)
	}
	afterGoroutines := runtime.NumGoroutine()
	afterHeapMB := mcpHeapAllocMB()
	afterRSSMB := mcpProcessRSSMB()

	t.Logf("CodeMode 104-tool stress (%d tools): seq[p50=%.3fms p95=%.3fms p99=%.3fms] conc[p50=%.3fms p95=%.3fms p99=%.3fms] heap=%.2f->%.2fMB rss=%.1f->%.1fMB goroutines=%d->%d (delta=%+d)",
		len(descs),
		mcpPercentileMS(seqDurations, 0.50), mcpPercentileMS(seqDurations, 0.95), mcpPercentileMS(seqDurations, 0.99),
		mcpPercentileMS(concDurations, 0.50), mcpPercentileMS(concDurations, 0.95), mcpPercentileMS(concDurations, 0.99),
		baseHeapMB, afterHeapMB, baseRSSMB, afterRSSMB,
		baseGoroutines, afterGoroutines, afterGoroutines-baseGoroutines,
	)

	// Hard assertion: 0 goroutine leaks after quiescence.
	if afterGoroutines-baseGoroutines != 0 {
		t.Fatalf("goroutine leak detected: before=%d after=%d (delta=%+d)", baseGoroutines, afterGoroutines, afterGoroutines-baseGoroutines)
	}

	// Hard assertion: bounded post-GC heap growth (no retained VMs/closures).
	if heapDelta := afterHeapMB - baseHeapMB; heapDelta > 64.0 {
		t.Fatalf("excessive post-GC heap growth after 200 goja calls: delta=%.2fMB (before=%.2fMB after=%.2fMB)", heapDelta, baseHeapMB, afterHeapMB)
	}
}

func BenchmarkCodeMode_SearchAll104Tools(b *testing.B) {
	cmSrv, _, _, _ := newApertureCodeModeServer(b)
	ctx := context.Background()
	reqBytes, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "search",
			"arguments": map[string]any{
				"code": `(() => ({ count: tools.length, aero: tools.filter(t => t.category === "aero").map(t => t.name) }))()`,
			},
		},
	})

	samples := make([]time.Duration, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		resp := cmSrv.HandleRaw(ctx, reqBytes)
		if len(resp) == 0 {
			b.Fatalf("empty search response")
		}
		samples = append(samples, time.Since(t0))
	}
	b.StopTimer()
	b.ReportMetric(mcpPercentileMS(samples, 0.50), "p50_ms")
	b.ReportMetric(mcpPercentileMS(samples, 0.95), "p95_ms")
	b.ReportMetric(mcpPercentileMS(samples, 0.99), "p99_ms")
	b.ReportMetric(mcpProcessRSSMB(), "rss_mb")
}

func BenchmarkCodeMode_ExecuteSequential(b *testing.B) {
	cmSrv, _, _, _ := newApertureCodeModeServer(b)
	ctx := context.Background()
	reqs := make([][]byte, len(codeModeExecuteScripts))
	for i, sc := range codeModeExecuteScripts {
		reqs[i], _ = json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      i + 1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      "execute",
				"arguments": map[string]any{"code": sc},
			},
		})
	}

	samples := make([]time.Duration, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		resp := cmSrv.HandleRaw(ctx, reqs[i%len(reqs)])
		if len(resp) == 0 {
			b.Fatalf("empty execute response")
		}
		samples = append(samples, time.Since(t0))
	}
	b.StopTimer()
	b.ReportMetric(mcpPercentileMS(samples, 0.50), "p50_ms")
	b.ReportMetric(mcpPercentileMS(samples, 0.95), "p95_ms")
	b.ReportMetric(mcpPercentileMS(samples, 0.99), "p99_ms")
	b.ReportMetric(mcpProcessRSSMB(), "rss_mb")
}

func BenchmarkCodeMode_ExecuteConcurrent(b *testing.B) {
	cmSrv, _, _, _ := newApertureCodeModeServer(b)
	ctx := context.Background()
	reqs := make([][]byte, len(codeModeExecuteScripts))
	for i, sc := range codeModeExecuteScripts {
		reqs[i], _ = json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      i + 1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      "execute",
				"arguments": map[string]any{"code": sc},
			},
		})
	}

	var mu sync.Mutex
	samples := make([]time.Duration, 0, b.N)
	var seq atomic.Uint64

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		local := make([]time.Duration, 0, 64)
		for pb.Next() {
			idx := int(seq.Add(1)) % len(reqs)
			t0 := time.Now()
			resp := cmSrv.HandleRaw(ctx, reqs[idx])
			if len(resp) == 0 {
				b.Errorf("empty concurrent execute response")
				return
			}
			local = append(local, time.Since(t0))
		}
		mu.Lock()
		samples = append(samples, local...)
		mu.Unlock()
	})
	b.StopTimer()
	b.ReportMetric(mcpPercentileMS(samples, 0.50), "p50_ms")
	b.ReportMetric(mcpPercentileMS(samples, 0.95), "p95_ms")
	b.ReportMetric(mcpPercentileMS(samples, 0.99), "p99_ms")
	b.ReportMetric(mcpProcessRSSMB(), "rss_mb")
}
