package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type nilModelBackend struct {
	*HeadlessBackend
}

func (b *nilModelBackend) CurrentModel(context.Context) (*model.AircraftModel, model.RevisionID, error) {
	return nil, "", nil
}

func decodeToolTextMap(t *testing.T, resp *Response) map[string]any {
	t.Helper()
	if resp == nil {
		t.Fatalf("nil JSON-RPC response")
	}
	if resp.Error != nil {
		t.Fatalf("unexpected JSON-RPC error: %+v", resp.Error)
	}
	raw, err := json.Marshal(resp.Result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	var ctr CallToolResult
	if err := json.Unmarshal(raw, &ctr); err != nil {
		t.Fatalf("unmarshal CallToolResult: %v", err)
	}
	if ctr.IsError {
		t.Fatalf("unexpected tool error result: %+v", ctr.Content)
	}
	if len(ctr.Content) == 0 {
		t.Fatalf("empty tool result content")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(ctr.Content[0].Text), &payload); err != nil {
		t.Fatalf("unmarshal tool text JSON %q: %v", ctr.Content[0].Text, err)
	}
	return payload
}

func TestAsyncToolCallOutlivesHandleRequestAndJobSubmitRace(t *testing.T) {
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	defer srv.Shutdown()

	callRaw := func(id int, method string, params any) *Response {
		t.Helper()
		b, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  method,
			"params":  params,
		})
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		resp, err := srv.HandleRaw(context.Background(), b)
		if err != nil {
			t.Fatalf("HandleRaw(%s): %v", method, err)
		}
		return resp
	}

	startPayload := decodeToolTextMap(t, callRaw(1, "tools/call", map[string]any{
		"name": "sensitivity_analyze",
		"arguments": map[string]any{
			"method":    "local_fd",
			"variables": []map[string]any{{"path": "wings[main].aspect_ratio", "min": 6, "max": 11}},
			"metrics":   []string{"aero.ld_cruise"},
			"execution": map[string]any{"mode": "async", "seed": 77},
		},
	}))
	jobID, _ := startPayload["job_id"].(string)
	if jobID == "" {
		t.Fatalf("expected non-empty async job_id, got %+v", startPayload)
	}

	deadline := time.Now().Add(5 * time.Second)
	var finalStatus string
	for time.Now().Before(deadline) {
		st := decodeToolTextMap(t, callRaw(2, "tools/call", map[string]any{
			"name":      "job_status",
			"arguments": map[string]any{"job_id": jobID},
		}))
		finalStatus, _ = st["status"].(string)
		if finalStatus == string(JobCompleted) {
			break
		}
		if finalStatus == string(JobCancelled) || finalStatus == string(JobFailed) {
			t.Fatalf("async job terminated prematurely with status=%q payload=%+v", finalStatus, st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if finalStatus != string(JobCompleted) {
		t.Fatalf("async job %s did not complete before deadline (last status=%q)", jobID, finalStatus)
	}

	// Concurrent Submit/Get race check (including nil parent context).
	jm := NewJobManager(BudgetConfig{MaxConcurrentJobs: 8, DefaultTimeout: 2 * time.Second})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			//nolint:staticcheck // intentionally verifying nil parent context guard
			rec, err := jm.Submit(nil, "test_tool", time.Second, nil, nil, func(ctx context.Context, report func(float64, float64, string)) (*CallToolResult, error) {
				report(1, 2, "halfway")
				out, _ := TextResult(map[string]any{"ok": true})
				return out, nil
			})
			if err != nil {
				t.Errorf("Submit error: %v", err)
				return
			}
			_ = rec.Status
			_, _ = jm.Get(rec.JobID)
		}()
	}
	wg.Wait()
}

func TestRunCacheNilPutAndRunIDOverwriteCleanup(t *testing.T) {
	c := NewRunCache(2)
	c.Put(nil) // must not panic

	c.Put(&CachedRun{RunID: "run_old", CacheKey: "hash_A", Payload: "v1"})
	c.Put(&CachedRun{RunID: "run_new", CacheKey: "hash_A", Payload: "v2"})

	if _, ok := c.GetByRunID("run_old"); ok {
		t.Fatalf("expected overwritten RunID run_old to be deleted from byRunID index")
	}
	if got, ok := c.GetByRunID("run_new"); !ok || got.Payload != "v2" {
		t.Fatalf("expected run_new in cache with Payload=v2, got ok=%v run=%+v", ok, got)
	}

	c.Put(&CachedRun{RunID: "run_b", CacheKey: "hash_B", Payload: "b"})
	c.Put(&CachedRun{RunID: "run_c", CacheKey: "hash_C", Payload: "c"})
	if _, ok := c.GetByKey("hash_A"); ok {
		t.Fatalf("expected oldest key hash_A to be evicted when maxItems=2")
	}
	if _, ok := c.GetByRunID("run_new"); ok {
		t.Fatalf("expected evicted run_new to be removed from byRunID")
	}
}

func TestReadResourceNilCurrentModelReturnsRPCError(t *testing.T) {
	srv := NewServer(ServerConfig{Backend: &nilModelBackend{HeadlessBackend: NewHeadlessBackend()}})
	defer srv.Shutdown()

	for _, uri := range []string{"aperture://project/model", "aperture://project/mass"} {
		reqBytes, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "resources/read",
			"params":  map[string]any{"uri": uri},
		})
		resp, err := srv.HandleRaw(context.Background(), reqBytes)
		if err != nil {
			t.Fatalf("HandleRaw(%s): %v", uri, err)
		}
		if resp == nil || resp.Error == nil {
			t.Fatalf("expected clean RPCError when CurrentModel returns nil on %s, got %+v", uri, resp)
		}
	}
}

func TestSensitivityAndDOECacheArtifactAndBounds(t *testing.T) {
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	defer srv.Shutdown()

	callRaw := func(id int, method string, params any) *Response {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		resp, err := srv.HandleRaw(context.Background(), b)
		if err != nil {
			t.Fatalf("HandleRaw(%s): %v", method, err)
		}
		return resp
	}

	sensArgs := map[string]any{
		"method":    "local_fd",
		"variables": []map[string]any{{"path": "wings[main].aspect_ratio", "min": 6, "max": 11}},
		"metrics":   []string{"aero.ld_cruise"},
		"execution": map[string]any{"seed": 99},
	}
	p1 := decodeToolTextMap(t, callRaw(1, "tools/call", map[string]any{"name": "sensitivity_analyze", "arguments": sensArgs}))
	p2 := decodeToolTextMap(t, callRaw(2, "tools/call", map[string]any{"name": "sensitivity_analyze", "arguments": sensArgs}))
	uri1, _ := p1["artifact_uri"].(string)
	uri2, _ := p2["artifact_uri"].(string)
	if uri1 == "" || uri1 != uri2 {
		t.Fatalf("expected deterministic cached sensitivity artifact_uri, got %q vs %q", uri1, uri2)
	}

	resResp := callRaw(3, "resources/read", map[string]any{"uri": uri1})
	if resResp.Error != nil {
		t.Fatalf("expected sensitivity artifact_uri %q to resolve in RunCache, got error: %+v", uri1, resResp.Error)
	}

	// Huge sample_count must clamp cleanly to <= 4096 and cache its result.
	doeArgs := map[string]any{
		"method":       "sobol",
		"sample_count": 1e12,
		"variables":    []map[string]any{{"path": "wings[main].aspect_ratio", "min": 6, "max": 11}},
		"metrics":      []string{"aero.ld_cruise"},
	}
	d1 := decodeToolTextMap(t, callRaw(4, "tools/call", map[string]any{"name": "doe_sample", "arguments": doeArgs}))
	d2 := decodeToolTextMap(t, callRaw(5, "tools/call", map[string]any{"name": "doe_sample", "arguments": doeArgs}))
	if cnt, _ := d1["sample_count"].(float64); cnt != 4096 {
		t.Fatalf("expected clamped doe_sample count 4096, got %v", d1["sample_count"])
	}
	if d1["artifact_uri"] != d2["artifact_uri"] {
		t.Fatalf("expected doe_sample cache hit to preserve artifact_uri, got %v vs %v", d1["artifact_uri"], d2["artifact_uri"])
	}
}

func TestComponentRemoveAcrossAllComponentKinds(t *testing.T) {
	hb := NewHeadlessBackend()
	_, _, err := hb.CommitCommand(context.Background(), &model.FuncCommand{
		CmdID: "seed_all_kinds",
		Desc:  "Seed wing, fuselage, nacelle, store, propulsion",
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = []model.WingSpec{{
				ID: "w_main", Role: "main_wing", Symmetric: true,
				Sections: []model.WingSection{{SpanY: 0, Chord: 3.0}, {SpanY: 4.0, Chord: 1.5}},
			}}
			m.Geometry.Fuselages = []model.FuselageSpec{{
				ID: "fus_1",
				Sections: []model.FuselageSection{{StationX: 0, Width: 1, Height: 1}, {StationX: 6, Width: 1, Height: 1}},
			}}
			m.Geometry.Nacelles = []model.NacelleSpec{{ID: "nac_1", Length: 3.0, MaxDia: 1.0}}
			m.Geometry.Stores = []model.StoreSpec{{ID: "store_1", Length: 2.5, Diameter: 0.3, MassKg: 120}}
			m.Propulsion = []model.PropulsionSpec{{ID: "eng_1", Type: "turbofan", Count: 1, MaxThrustN: 50000, ThrustPointCAD: math3d.Vec3{X: 6}}}
			RecomputeReferenceGeom(m)
			return nil
		},
	}, "seed")
	if err != nil {
		t.Fatalf("seed CommitCommand: %v", err)
	}

	srv := NewServer(ServerConfig{Backend: hb})
	defer srv.Shutdown()

	for i, id := range []string{"nac_1", "store_1", "eng_1", "w_main", "fus_1"} {
		b, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      i + 1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      "component_remove",
				"arguments": map[string]any{"id": id, "rationale": "cleanup " + id},
			},
		})
		resp, err := srv.HandleRaw(context.Background(), b)
		if err != nil {
			t.Fatalf("HandleRaw remove %s: %v", id, err)
		}
		_ = decodeToolTextMap(t, resp)
	}

	cur, _, err := hb.CurrentModel(context.Background())
	if err != nil {
		t.Fatalf("CurrentModel: %v", err)
	}
	if len(cur.Geometry.Wings) != 0 || len(cur.Geometry.Fuselages) != 0 ||
		len(cur.Geometry.Nacelles) != 0 || len(cur.Geometry.Stores) != 0 || len(cur.Propulsion) != 0 {
		t.Fatalf("expected all components removed, got wings=%d fus=%d nac=%d stores=%d prop=%d",
			len(cur.Geometry.Wings), len(cur.Geometry.Fuselages), len(cur.Geometry.Nacelles),
			len(cur.Geometry.Stores), len(cur.Propulsion))
	}
}

func TestHTTPTransportRejectsEmptyEnvelopeAndOversizedBody(t *testing.T) {
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	defer srv.Shutdown()
	ts := httptest.NewServer(NewHTTPHandler(srv, HTTPTransportOptions{}))
	defer ts.Close()

	// 1. Empty JSON object {} is NOT a valid JSON-RPC 2.0 notification; must return 400 + CodeInvalidRequest.
	resp, err := http.Post(ts.URL, "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("POST {}: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on {}, got %d (%s)", resp.StatusCode, string(body))
	}
	var rpcResp Response
	if err := json.Unmarshal(body, &rpcResp); err != nil || rpcResp.Error == nil || rpcResp.Error.Code != CodeInvalidRequest {
		t.Fatalf("expected CodeInvalidRequest (%d), got body=%s", CodeInvalidRequest, string(body))
	}

	// 2. Oversized >16 MiB body must return 413 Request Entity Too Large instead of silently truncating.
	oversized := bytes.Repeat([]byte("a"), (16<<20)+64)
	respBig, err := http.Post(ts.URL, "application/json", bytes.NewReader(oversized))
	if err != nil {
		t.Fatalf("POST oversized: %v", err)
	}
	_ = respBig.Body.Close()
	if respBig.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Request Entity Too Large, got %d", respBig.StatusCode)
	}
}
