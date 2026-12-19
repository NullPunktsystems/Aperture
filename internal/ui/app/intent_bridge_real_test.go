package app

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode"
)

func TestIntentSandboxRealSolversMatchGeombridgeAndHandleNilEmpty(t *testing.T) {
	ctx := context.Background()

	// 1. Nil and empty models must return zero state safely (never fabricate 1200 kg or fake L/D).
	nilState := evaluateIntentModelState(ctx, nil, 0.25, 1500, 2.0, false)
	for i, v := range nilState {
		if v != 0 {
			t.Fatalf("nil model state[%d] = %.4f, want 0", i, v)
		}
	}
	emptyModel := &model.AircraftModel{Schema: model.SchemaAircraft}
	emptyState := evaluateIntentModelState(ctx, emptyModel, 0.25, 1500, 2.0, false)
	for i, v := range emptyState {
		if v != 0 {
			t.Fatalf("empty model state[%d] = %.4f, want 0", i, v)
		}
	}

	// 2. Real C172 model: sandbox aero.vlm_run and wing.adjust_planform must match real geombridge outputs.
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	baseState := evaluateIntentModelState(ctx, c172, 0.25, 1500, 2.0, false)
	sb := newIntentSandbox(c172, baseState[:])
	reg, err := sb.buildRegistry()
	if err != nil {
		t.Fatalf("buildRegistry: %v", err)
	}

	// Call aero.vlm_run at alpha=4 deg and compare directly against geombridge.EvaluateAircraftAero.
	if _, err := reg.Call(ctx, codemode.CallOptions{}, "aero.vlm_run", json.RawMessage(`{"mach":0.25,"alpha_deg":4.0}`)); err != nil {
		t.Fatalf("aero.vlm_run: %v", err)
	}
	afterVLM, _ := sb.observe(ctx, reg, codemode.CallOptions{})
	directRep, err := geombridge.EvaluateAircraftAero(ctx, c172, geombridge.FlowCondition{
		Mach:      0.25,
		AltitudeM: 1500.0,
		AlphaRad:  4.0 * math.Pi / 180.0,
	})
	if err != nil {
		t.Fatalf("direct EvaluateAircraftAero: %v", err)
	}
	if math.Abs(afterVLM[intentStateCLCruise]-directRep.CL) > 1e-4 {
		t.Fatalf("sandbox CL=%.6f does not match real VLM CL=%.6f", afterVLM[intentStateCLCruise], directRep.CL)
	}
	if math.Abs(afterVLM[intentStateCDTotal]-directRep.CD) > 1e-4 {
		t.Fatalf("sandbox CD=%.6f does not match real VLM CD=%.6f", afterVLM[intentStateCDTotal], directRep.CD)
	}

	// Call wing.adjust_planform and verify mutated model matches real solver L/D (not toy +0.85*arDelta).
	workModel, err := c172.Clone()
	if err != nil {
		t.Fatalf("clone c172: %v", err)
	}
	sb.reset(workModel, c172, baseState[:], 0.25, 1500.0)
	if _, err := reg.Call(ctx, codemode.CallOptions{}, "wing.adjust_planform", json.RawMessage(`{"aspect_ratio_delta":2.0,"sweep_delta_deg":0.0,"taper_delta":0.0}`)); err != nil {
		t.Fatalf("wing.adjust_planform: %v", err)
	}
	afterWing, _ := sb.observe(ctx, reg, codemode.CallOptions{})
	mutated := sb.detachModel()
	mutRep, err := geombridge.EvaluateAircraftAero(ctx, mutated, geombridge.FlowCondition{
		Mach:      0.25,
		AltitudeM: 1500.0,
		AlphaRad:  2.0 * math.Pi / 180.0,
	})
	if err != nil {
		t.Fatalf("mutated EvaluateAircraftAero: %v", err)
	}
	wantLD := mutRep.CL / mutRep.CD
	if math.Abs(afterWing[intentStateLDRatio]-wantLD) > 1e-3 {
		t.Fatalf("sandbox L/D=%.4f does not match real solver L/D=%.4f after wing.adjust_planform", afterWing[intentStateLDRatio], wantLD)
	}
	if math.Abs(afterWing[intentStateLDRatio]-baseState[intentStateLDRatio]) < 1e-4 {
		t.Fatalf("expected non-zero real L/D delta after wing planform span increase")
	}
}
