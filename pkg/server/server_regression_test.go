package server

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestParamFloatAndParamIntSanitizeNonFiniteAndOverflow(t *testing.T) {
	params := map[string]any{
		"nan":      math.NaN(),
		"pinf":     math.Inf(1),
		"ninf":     math.Inf(-1),
		"huge_f64": 1e25,
		"huge_i64": int64(math.MaxInt64),
		"low_i64":  int64(math.MinInt64),
		"ok_f64":   42.5,
		"ok_i64":   int64(17),
	}

	if got := paramFloat(params, "nan", 1.25); got != 1.25 {
		t.Fatalf("paramFloat(NaN) = %v, want 1.25", got)
	}
	if got := paramFloat(params, "pinf", 1.25); got != 1.25 {
		t.Fatalf("paramFloat(+Inf) = %v, want 1.25", got)
	}
	if got := paramFloat(params, "ninf", 1.25); got != 1.25 {
		t.Fatalf("paramFloat(-Inf) = %v, want 1.25", got)
	}
	if got := paramFloat(params, "ok_f64", 1.25); got != 42.5 {
		t.Fatalf("paramFloat(ok_f64) = %v, want 42.5", got)
	}

	for _, k := range []string{"nan", "pinf", "ninf", "huge_f64", "huge_i64", "low_i64"} {
		if got := paramInt(params, k, 9); got != 9 {
			t.Fatalf("paramInt(%s) = %d, want default 9", k, got)
		}
	}
	if got := paramInt(params, "ok_i64", 9); got != 17 {
		t.Fatalf("paramInt(ok_i64) = %d, want 17", got)
	}
}

func TestBuildCommandAndComputeRejectOutOfBoundsPayloads(t *testing.T) {
	invalidEnvs := []CommandEnvelope{
		{Op: "set_wing_chord", Payload: json.RawMessage(`{"wing_id":"main","root_chord_m":0}`)},
		{Op: "set_wing_chord", Payload: json.RawMessage(`{"wing_id":"main","tip_chord_m":-1.5}`)},
		{Op: "set_wing_dihedral", Payload: json.RawMessage(`{"wing_id":"main","dihedral_deg":270}`)},
		{Op: "set_ref_geom", Payload: json.RawMessage(`{"s_ref":0}`)},
		{Op: "set_ref_geom", Payload: json.RawMessage(`{"b_ref":-5}`)},
		{Op: "set_structure", Payload: json.RawMessage(`{"n_limit_pos":0}`)},
		{Op: "set_structure", Payload: json.RawMessage(`{"safety_factor":-1.5}`)},
	}
	for _, env := range invalidEnvs {
		if _, err := buildCommand(env); err == nil {
			t.Fatalf("expected buildCommand(%s, %s) to reject invalid payload", env.Op, string(env.Payload))
		}
	}

	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	_ = m.Finalize()

	// Pathological compute parameters (negative mach, 90-deg sweep on wing, negative safety_factor,
	// negative/zero evo population & generations) must clamp cleanly without panic or NaN.
	m.Geometry.Wings[0].Sections[1].SweepRad = math.Pi * 0.5
	aeroRes, err := executeCompute(context.Background(), ComputeAero, m, map[string]any{
		"mach": -3.0,
	})
	if err != nil {
		t.Fatalf("executeCompute(ComputeAero): %v", err)
	}
	if cl, ok := aeroRes["CL"].(float64); !ok || math.IsNaN(cl) || math.IsInf(cl, 0) {
		t.Fatalf("expected finite aero CL, got %v", aeroRes["CL"])
	}

	structRes, err := executeCompute(context.Background(), ComputeStructures, m, map[string]any{
		"load_factor_nz": -9.0,
		"safety_factor":  -2.0,
	})
	if err != nil {
		t.Fatalf("executeCompute(ComputeStructures): %v", err)
	}
	if structRes == nil {
		t.Fatalf("expected non-nil structures compute result")
	}

	evoRes, err := executeCompute(context.Background(), ComputeEvo, m, map[string]any{
		"population":  -10,
		"generations": 0,
	})
	if err != nil {
		t.Fatalf("executeCompute(ComputeEvo): %v", err)
	}
	if evoRes == nil {
		t.Fatalf("expected non-nil evo compute result")
	}
}
