package mcp

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func decodeToolResultMap(t *testing.T, res *CallToolResult) map[string]any {
	t.Helper()
	if res == nil || res.IsError || len(res.Content) == 0 {
		t.Fatalf("unexpected tool error result: %+v", res)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &out); err != nil {
		t.Fatalf("unmarshal tool result: %v (raw=%s)", err, res.Content[0].Text)
	}
	return out
}

func TestOptimizeRunAndSensitivityUseActiveAircraftAndUserVariables(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(ServerConfig{AllowLocalCLIDispatch: true})

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	// 1. User-supplied variable bounds must drive optimize_run directly (not Ref1WingOptSmoke).
	resLow := srv.handleOptimizeRun(ctx, c172, map[string]any{
		"algorithm":       "nelder_mead",
		"variables":       []any{map[string]any{"name": "ar", "path": "wings[main].aspect_ratio", "min": 5.0, "max": 6.0}},
		"objectives":      []any{map[string]any{"metric": "aero.ld_cruise", "direction": "maximize"}},
		"max_evaluations": 8.0,
		"execution":       map[string]any{"seed": 42.0},
	})
	outLow := decodeToolResultMap(t, resLow)
	bestLow := outLow["best_design"].(map[string]any)
	xLow := bestLow["x"].([]any)
	if len(xLow) != 1 {
		t.Fatalf("expected 1 user variable in best_design.x, got %v", xLow)
	}
	arLow := xLow[0].(float64)
	if arLow < 5.0-1e-6 || arLow > 6.0+1e-6 {
		t.Fatalf("expected optimized AR inside user bounds [5.0, 6.0], got %.4f", arLow)
	}

	resHigh := srv.handleOptimizeRun(ctx, c172, map[string]any{
		"algorithm":       "nelder_mead",
		"variables":       []any{map[string]any{"name": "ar", "path": "wings[main].aspect_ratio", "min": 9.5, "max": 11.0}},
		"objectives":      []any{map[string]any{"metric": "aero.ld_cruise", "direction": "maximize"}},
		"max_evaluations": 8.0,
		"execution":       map[string]any{"seed": 42.0},
	})
	outHigh := decodeToolResultMap(t, resHigh)
	bestHigh := outHigh["best_design"].(map[string]any)
	xHigh := bestHigh["x"].([]any)
	arHigh := xHigh[0].(float64)
	if arHigh < 9.5-1e-6 || arHigh > 11.0+1e-6 {
		t.Fatalf("expected optimized AR inside user bounds [9.5, 11.0], got %.4f", arHigh)
	}

	// Higher aspect ratio on the real C172 VLM model should produce a higher cruise L/D.
	ldLow := bestLow["metrics"].(map[string]any)["aero.ld_cruise"].(float64)
	ldHigh := bestHigh["metrics"].(map[string]any)["aero.ld_cruise"].(float64)
	if ldHigh <= ldLow {
		t.Fatalf("expected higher AR [9.5,11] to yield higher real L/D than [5,6]: high=%.3f low=%.3f", ldHigh, ldLow)
	}

	// 2. Distinct active aircraft must yield distinct real sensitivity outputs.
	smallUAV := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "uav-mdao-test", Name: "Small UAV", Classification: "uav"},
		Ref:    model.ReferenceGeom{SRef: 0.45, BRef: 1.8, CRef: 0.25, MRCCAD: math3d.Vec3{X: 0.35}},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{{
				ID:        "main",
				Name:      "Main Wing",
				Role:      "main_wing",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 0.25, Z: 0.04},
				Incidence: 0.02,
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 0.28, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "4412", ThickMax: 0.12}},
					{SpanY: 0.9, Chord: 0.20, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "4412", ThickMax: 0.12}},
				},
			}},
		},
		MassItems: []model.MassItem{
			{ID: "body", Name: "Body", MassKg: 2.0, CGCAD: math3d.Vec3{X: 0.35}},
		},
	}
	if err := smallUAV.Finalize(); err != nil {
		t.Fatalf("smallUAV.Finalize: %v", err)
	}

	sensArgs := map[string]any{
		"method":    "local_fd",
		"variables": []any{map[string]any{"name": "aspect_ratio", "path": "wings[main].aspect_ratio", "min": 5.5, "max": 9.5}},
		"metrics":   []any{"aero.ld_cruise"},
		"execution": map[string]any{"seed": 7.0},
	}
	sensC172 := decodeToolResultMap(t, srv.handleSensitivityAnalyze(ctx, c172, sensArgs))
	sensUAV := decodeToolResultMap(t, srv.handleSensitivityAnalyze(ctx, smallUAV, sensArgs))

	eC := sensC172["entries"].([]any)
	eU := sensUAV["entries"].([]any)
	if len(eC) != 1 || len(eU) != 1 {
		t.Fatalf("expected 1 sensitivity entry matching 1 user variable, got c172=%d uav=%d", len(eC), len(eU))
	}
	gC := eC[0].(map[string]any)["gradient"].(float64)
	gU := eU[0].(map[string]any)["gradient"].(float64)
	if math.IsNaN(gC) || math.IsNaN(gU) || math.Abs(gC-gU) < 1e-6 {
		t.Fatalf("expected distinct finite sensitivity gradients for C172 vs UAV: gC=%.6f gU=%.6f", gC, gU)
	}
}
