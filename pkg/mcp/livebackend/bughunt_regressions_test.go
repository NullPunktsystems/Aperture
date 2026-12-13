//go:build internal_research

package livebackend

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func invokeMCPTool(t *testing.T, srv *mcp.Server, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	rawParams, err := json.Marshal(map[string]any{"name": name, "arguments": args})
	if err != nil {
		t.Fatalf("marshal params for %s: %v", name, err)
	}
	resp := srv.HandleRequest(context.Background(), &mcp.Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  "tools/call",
		Params:  rawParams,
	})
	if resp == nil || resp.Error != nil {
		t.Fatalf("tools/call %s rpc error: %+v", name, resp)
	}
	b, _ := json.Marshal(resp.Result)
	var out mcp.CallToolResult
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal CallToolResult for %s: %v", name, err)
	}
	return &out
}

func decodeMCPText(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatalf("empty CallToolResult content")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &m); err != nil {
		t.Fatalf("unmarshal text content: %v (%s)", err, res.Content[0].Text)
	}
	return m
}

func TestBugHunt_B4_ISARAndEvoParameterCaps(t *testing.T) {
	lb := New()
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb})

	t.Run("comp_isar_image_caps", func(t *testing.T) {
		cases := []struct {
			name string
			args map[string]any
		}{
			{"huge_n_freq", map[string]any{"n_freq": 1000000, "n_aspect": 16}},
			{"huge_n_aspect", map[string]any{"n_freq": 16, "n_aspect": 1000000}},
			{"huge_top_k", map[string]any{"n_freq": 16, "n_aspect": 16, "top_k": 1000000}},
			{"zero_n_freq", map[string]any{"n_freq": 0}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				res := invokeMCPTool(t, srv, "comp_isar_image", tc.args)
				if !res.IsError {
					t.Fatalf("expected error for %s, got success", tc.name)
				}
				if !strings.Contains(res.Content[0].Text, string(mcp.ErrInvalidParameter)) {
					t.Fatalf("expected INVALID_PARAMETER, got %s", res.Content[0].Text)
				}
			})
		}
	})

	t.Run("comp_isar_image_honors_cancelled_ctx", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		cur, _, err := lb.CurrentModel(context.Background())
		if err != nil {
			t.Fatalf("CurrentModel: %v", err)
		}
		_, err = lb.ExecuteTool(ctx, "comp_isar_image", map[string]any{"n_freq": 8, "n_aspect": 8}, cur)
		if err == nil {
			t.Fatalf("expected context cancellation error")
		}
	})

	t.Run("evo_topology_optimize_rib_caps", func(t *testing.T) {
		cases := []struct {
			name string
			args map[string]any
		}{
			{"huge_nx", map[string]any{"nx": 500, "ny": 8}},
			{"too_many_cells", map[string]any{"nx": 100, "ny": 100}},
			{"huge_max_iter", map[string]any{"nx": 20, "ny": 8, "max_iter": 1000}},
			{"zero_volume_frac", map[string]any{"volume_frac": 0.0}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				res := invokeMCPTool(t, srv, "evo_topology_optimize_rib", tc.args)
				if !res.IsError {
					t.Fatalf("expected error for %s, got success", tc.name)
				}
				if !strings.Contains(res.Content[0].Text, string(mcp.ErrInvalidParameter)) {
					t.Fatalf("expected INVALID_PARAMETER, got %s", res.Content[0].Text)
				}
			})
		}
	})

	t.Run("evo_run_part_evolution_caps", func(t *testing.T) {
		cases := []struct {
			name string
			args map[string]any
		}{
			{"huge_population", map[string]any{"part": "airfoil_cst", "population": 1000, "generations": 2}},
			{"huge_generations", map[string]any{"part": "airfoil_cst", "population": 4, "generations": 1000}},
			{"zero_population", map[string]any{"part": "airfoil_cst", "population": 0, "generations": 2}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				res := invokeMCPTool(t, srv, "evo_run_part_evolution", tc.args)
				if !res.IsError {
					t.Fatalf("expected error for %s, got success", tc.name)
				}
				if !strings.Contains(res.Content[0].Text, string(mcp.ErrInvalidParameter)) {
					t.Fatalf("expected INVALID_PARAMETER, got %s", res.Content[0].Text)
				}
			})
		}
	})
}

func TestBugHunt_E2E003_WingUpsertAirfoilValidationAndDragBuildup(t *testing.T) {
	lb := New()
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb})

	validAirfoils := []struct {
		id       string
		wantType string
	}{
		{"0006", "naca4"},
		{"NACA 2412", "naca4"},
		{"NACA 23012", "naca5"},
		{"NACA 64A006", "naca6"},
		{"SC(2)-0714", "sc2"},
		{"biconvex-6%", "biconvex"},
		{"diamond-0.04", "diamond"},
	}

	for _, tc := range validAirfoils {
		t.Run("valid_"+tc.id, func(t *testing.T) {
			invokeMCPTool(t, srv, "aircraft_new_blank", map[string]any{"name": "AirfoilTest", "class": "fighter"})
			fusRes := invokeMCPTool(t, srv, "fuselage_upsert", map[string]any{
				"id":           "main_fuselage",
				"role":         "fuselage",
				"origin_cad_m": []float64{0.0, 0.0, 0.0},
				"stations": []any{
					map[string]any{"x_m": 0.0, "width_m": 0.1, "height_m": 0.1},
					map[string]any{"x_m": 6.0, "width_m": 1.6, "height_m": 1.3},
					map[string]any{"x_m": 14.0, "width_m": 0.4, "height_m": 0.4},
				},
			})
			if fusRes.IsError {
				t.Fatalf("fuselage_upsert failed for %q: %s", tc.id, fusRes.Content[0].Text)
			}
			res := invokeMCPTool(t, srv, "wing_upsert", map[string]any{
				"id":           "main_wing",
				"role":         "main_wing",
				"origin_cad_m": []float64{4.0, 0.0, 0.0},
				"sections": []any{
					map[string]any{"span_m": 0.0, "chord_m": 4.0, "airfoil_id": tc.id},
					map[string]any{"span_m": 5.0, "chord_m": 1.5, "airfoil_id": tc.id},
				},
			})
			if res.IsError {
				t.Fatalf("wing_upsert(%q) failed: %s", tc.id, res.Content[0].Text)
			}

			cur, _, err := lb.CurrentModel(context.Background())
			if err != nil {
				t.Fatalf("CurrentModel: %v", err)
			}
			if got := cur.Geometry.Wings[0].Sections[0].Airfoil.Type; got != tc.wantType {
				t.Fatalf("airfoil_id %q: got type %q, want %q", tc.id, got, tc.wantType)
			}

			dragRes := invokeMCPTool(t, srv, "aero_drag_buildup", map[string]any{"mach": 0.6, "altitude_m": 3000.0})
			if dragRes.IsError {
				t.Fatalf("aero_drag_buildup failed for %q: %s", tc.id, dragRes.Content[0].Text)
			}
			dragOut := decodeMCPText(t, dragRes)
			comps, _ := dragOut["components"].([]any)
			if len(comps) < 2 {
				t.Fatalf("expected >= 2 components (fuselage + wing) for %q, got %d: %+v", tc.id, len(comps), comps)
			}
		})
	}

	t.Run("invalid_airfoil_rejected_at_upsert", func(t *testing.T) {
		for _, bad := range []string{"BOGUS-999", "NACA 123", "NACA 123456", "biconvex-99%"} {
			res := invokeMCPTool(t, srv, "wing_upsert", map[string]any{
				"id":           "bad_wing",
				"role":         "main_wing",
				"origin_cad_m": []float64{4.0, 0.0, 0.0},
				"sections": []any{
					map[string]any{"span_m": 0.0, "chord_m": 2.0, "airfoil_id": bad},
					map[string]any{"span_m": 4.0, "chord_m": 1.0, "airfoil_id": bad},
				},
			})
			if !res.IsError {
				t.Fatalf("expected wing_upsert to reject invalid airfoil_id %q", bad)
			}
			if !strings.Contains(res.Content[0].Text, string(mcp.ErrInvalidParameter)) || !strings.Contains(res.Content[0].Text, "airfoil_id") {
				t.Fatalf("expected INVALID_PARAMETER mentioning airfoil_id for %q, got %s", bad, res.Content[0].Text)
			}
		}
	})

	t.Run("drag_buildup_does_not_silently_fallback_on_corrupt_geometry", func(t *testing.T) {
		corrupt := &model.AircraftModel{
			Ref: model.ReferenceGeom{SRef: 20, BRef: 10, CRef: 2},
			Geometry: model.GeometryTree{
				Wings: []model.WingSpec{{
					ID: "w1", Name: "w1", Role: "main_wing", Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 2, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "INVALID"}},
						{SpanY: 5, Chord: 1, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "INVALID"}},
					},
				}},
			},
		}
		corrupt.Meta.ID = "corrupt"
		corrupt.Meta.Name = "Corrupt"
		_, err := lb.handleAeroDragBuildup(context.Background(), corrupt, map[string]any{"mach": 0.3})
		if err == nil {
			t.Fatalf("expected aero_drag_buildup to return error on corrupt airfoil geometry instead of silent fallback")
		}
	})

	t.Run("arg extractors reject NaN and Inf", func(t *testing.T) {
		args := map[string]any{
			"nan":   math.NaN(),
			"inf":   math.Inf(1),
			"slice": []any{1.5, math.NaN(), math.Inf(-1), 2.5},
			"f64s":  []float64{math.NaN(), 3.0},
		}
		if got := floatArg(args, "nan", 7.5); got != 7.5 {
			t.Errorf("floatArg(NaN) = %v, want 7.5", got)
		}
		if got := floatArg(args, "inf", 7.5); got != 7.5 {
			t.Errorf("floatArg(+Inf) = %v, want 7.5", got)
		}
		if got := intArg(args, "nan", 42); got != 42 {
			t.Errorf("intArg(NaN) = %v, want 42", got)
		}
		if got := intArg(args, "inf", 42); got != 42 {
			t.Errorf("intArg(+Inf) = %v, want 42", got)
		}
		if got := floatSliceArg(args, "slice", nil); len(got) != 2 || got[0] != 1.5 || got[1] != 2.5 {
			t.Errorf("floatSliceArg(slice) = %v, want [1.5 2.5]", got)
		}
		if got := floatSliceArg(args, "f64s", nil); len(got) != 1 || got[0] != 3.0 {
			t.Errorf("floatSliceArg(f64s) = %v, want [3.0]", got)
		}
		if _, ok := toFloat(math.NaN()); ok {
			t.Error("toFloat(NaN) returned ok=true")
		}
		if _, ok := toFloat(float32(math.Inf(1))); ok {
			t.Error("toFloat(float32(+Inf)) returned ok=true")
		}
	})
}
