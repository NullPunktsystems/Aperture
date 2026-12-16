package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode"
	codemodeaero "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/aero"
	codemodemcp "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/mcp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode/plan"
	"github.com/NullPunktsystems/Gongjang-core/pkg/neural"
)

func buildSyntheticApertureAeroModel(t *testing.T, oodDisagree bool) *neural.AeroModel {
	t.Helper()
	const (
		hiddenDim = 4
		inDim     = 18 // 12 state + 6 goal
		numTools  = 9
	)
	zeroDense := func(in, out int) neural.DenseParams {
		return neural.DenseParams{
			InDim:  in,
			OutDim: out,
			W:      make([]float64, in*out),
			B:      make([]float64, out),
		}
	}
	ones := func(n int) []float64 {
		v := make([]float64, n)
		for i := range v {
			v[i] = 1.0
		}
		return v
	}
	zeros := func(n int) []float64 {
		return make([]float64, n)
	}

	tools := []neural.AeroPolicyToolSpec{
		{ToolName: "aircraft.inspect", ReadOnly: true},
		{
			ToolName: "aero.vlm_run",
			ReadOnly: true,
			ArgNames: []string{"mach", "alpha_deg"},
			ArgMin:   []float64{0.2, -2.0},
			ArgMax:   []float64{2.2, 12.0},
			YMean:    []float64{0.65, 3.0},
			YStd:     []float64{1.0, 1.0},
		},
		{
			ToolName: "wing.adjust_planform",
			ReadOnly: false,
			ArgNames: []string{"aspect_ratio_delta", "sweep_delta_deg", "taper_delta"},
			ArgMin:   []float64{-2.0, -10.0, -0.15},
			ArgMax:   []float64{2.5, 12.0, 0.15},
			YMean:    []float64{0.0, 0.0, 0.0},
			YStd:     []float64{1.0, 1.0, 1.0},
		},
		{
			ToolName: "tail.adjust_stability",
			ReadOnly: false,
			ArgNames: []string{"cg_shift_m", "tail_volume_delta"},
			ArgMin:   []float64{-0.6, -0.25},
			ArgMax:   []float64{0.6, 0.30},
			YMean:    []float64{0.0, 0.0},
			YStd:     []float64{1.0, 1.0},
		},
		{
			ToolName: "stealth.tune_edges",
			ReadOnly: false,
			ArgNames: []string{"le_sweep_delta_deg", "sawtooth_alignment_deg"},
			ArgMin:   []float64{-8.0, -15.0},
			ArgMax:   []float64{12.0, 15.0},
			YMean:    []float64{0.0, 0.0},
			YStd:     []float64{1.0, 1.0},
		},
		{
			ToolName: "propulsion.size_engine",
			ReadOnly: false,
			ArgNames: []string{"bypass_ratio_delta", "opr_delta", "throttle_trim"},
			ArgMin:   []float64{-1.5, -6.0, 0.6},
			ArgMax:   []float64{2.0, 10.0, 1.0},
			YMean:    []float64{0.0, 0.0, 0.85},
			YStd:     []float64{1.0, 1.0, 1.0},
		},
		{
			ToolName: "structures.resize_spar",
			ReadOnly: false,
			ArgNames: []string{"spar_cap_delta_mm", "rib_pitch_delta_mm"},
			ArgMin:   []float64{-4.0, -80.0},
			ArgMax:   []float64{8.0, 80.0},
			YMean:    []float64{0.0, 0.0},
			YStd:     []float64{1.0, 1.0},
		},
		{
			ToolName: "bay.repack_cg",
			ReadOnly: false,
			ArgNames: []string{"avionics_shift_m", "cooling_flow_delta_pct"},
			ArgMin:   []float64{-0.5, -10.0},
			ArgMax:   []float64{0.5, 40.0},
			YMean:    []float64{0.0, 0.0},
			YStd:     []float64{1.0, 1.0},
		},
		{ToolName: "abstain", ReadOnly: true},
	}

	makeMember := func(routerBias []float64) neural.AeroMember {
		argHeads := make([]neural.AeroToolArgHead, numTools)
		for i, ts := range tools {
			nArgs := len(ts.ArgNames)
			if nArgs == 0 {
				continue
			}
			head := zeroDense(hiddenDim, 2*nArgs)
			skip := zeroDense(inDim, nArgs)
			if ts.ToolName == "wing.adjust_planform" {
				// Deliberately exceed upper bound (2.5) to test schema clamping.
				head.B[0] = 99.0
				head.B[1] = 4.5
				head.B[2] = -0.05
			}
			argHeads[i] = neural.AeroToolArgHead{
				Head: head,
				Skip: skip,
			}
		}

		router := zeroDense(hiddenDim, numTools)
		copy(router.B, routerBias)

		taskHead := zeroDense(hiddenDim, 2)
		taskHead.B[0] = 12.5
		taskHead.B[1] = -4.0

		return neural.AeroMember{
			Blocks: []neural.ResNetBlock{
				{
					LN:  neural.LayerNormParams{Gamma: ones(hiddenDim), Beta: zeros(hiddenDim)},
					FC1: zeroDense(hiddenDim, hiddenDim),
					FC2: zeroDense(hiddenDim, hiddenDim),
				},
			},
			FinalLN: neural.LayerNormParams{Gamma: ones(hiddenDim), Beta: zeros(hiddenDim)},
			Tasks: map[string]neural.AeroTaskAdapter{
				"aperture:ld_surrogate": {
					InputProj: zeroDense(2, hiddenDim),
					TaskBias:  zeros(hiddenDim),
					BlockFiLM: []neural.AeroFiLM{{Gamma: zeros(hiddenDim), Beta: zeros(hiddenDim)}},
					Head:      taskHead,
					Skip:      zeroDense(2, 1),
				},
			},
			Policies: map[string]neural.AeroPolicyAdapter{
				mcp.AeroPolicyID: {
					InputProj:  zeroDense(inDim, hiddenDim),
					PolicyBias: zeros(hiddenDim),
					BlockFiLM:  []neural.AeroFiLM{{Gamma: zeros(hiddenDim), Beta: zeros(hiddenDim)}},
					RouterHead: router,
					ArgHeads:   argHeads,
				},
			},
		}
	}

	// Default member biases: wing.adjust_planform (idx 2) highest, aircraft.inspect (idx 0) second.
	m0Bias := []float64{3.0, 1.0, 8.0, 0.0, 0.0, 0.0, 0.0, 0.0, -2.0}
	m1Bias := []float64{3.0, 1.0, 8.0, 0.0, 0.0, 0.0, 0.0, 0.0, -2.0}
	if oodDisagree {
		// Opposite confident distributions produce large Jensen-Shannon disagreement => high OODRatio.
		m0Bias = []float64{0.0, 0.0, 10.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0}
		m1Bias = []float64{0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 10.0, 0.0, 0.0}
	}

	ckpt := neural.AeroCheckpoint{
		Name:         "aero_test_aperture",
		Version:      "0.2-test",
		Architecture: "aero_film_resnet_ensemble_v1",
		HiddenDim:    hiddenDim,
		NumBlocks:    1,
		LayerNormEps: 1e-5,
		Tasks: map[string]neural.AeroTaskSpec{
			"aperture:ld_surrogate": {
				ID:          "aperture:ld_surrogate",
				App:         "aperture",
				InputNames:  []string{"mach", "alpha_deg"},
				OutputNames: []string{"ld_ratio"},
				XMean:       []float64{0.65, 3.0},
				XStd:        []float64{1.0, 1.0},
				YMean:       []float64{0.0},
				YStd:        []float64{1.0},
				CalibScale:  1.0,
			},
		},
		Policies: map[string]neural.AeroPolicySpec{
			mcp.AeroPolicyID: {
				ID:            mcp.AeroPolicyID,
				App:           "aperture",
				StateNames:    []string{"cl_cruise", "cd_total", "ld_ratio", "static_margin_pct", "frontal_rcs_dbsm", "edge_scatter_score", "tsfc_dry", "thrust_to_weight", "spar_margin_sf", "flutter_margin_pct", "cg_offset_m", "bay_temp_margin_c"},
				GoalNames:     []string{"g_inspect", "g_aero_ld", "g_stability_trim", "g_stealth_rcs", "g_propulsion_range", "g_struct_thermal"},
				XMean:         zeros(inDim),
				XStd:          ones(inDim),
				Tools:         tools,
				AbstainIndex:  8,
				RouterTemp:    1.0,
				IDDisagreeRef: 0.02,
			},
		},
		Members: []neural.AeroMember{
			makeMember(m0Bias),
			makeMember(m1Bias),
		},
	}

	raw, err := json.Marshal(ckpt)
	if err != nil {
		t.Fatalf("marshal synthetic AeroCheckpoint: %v", err)
	}
	aeroModel, err := neural.LoadAeroCheckpoint(raw)
	if err != nil {
		t.Fatalf("LoadAeroCheckpoint: %v", err)
	}
	return aeroModel
}

func TestAeroPolicyToolsCallableAndFiniteState(t *testing.T) {
	srv := newCodeModeTestServer(t)
	reg, err := srv.CodeModeRegistry()
	if err != nil {
		t.Fatalf("CodeModeRegistry: %v", err)
	}

	for i, name := range mcp.AeroPolicyExecutableTools {
		tool, ok := reg.Get(name)
		if !ok {
			t.Fatalf("canonical policy tool %q missing from CodeModeRegistry", name)
		}
		wantRO := i < 2
		if tool.ReadOnly != wantRO {
			t.Fatalf("tool %q ReadOnly=%v, want %v", name, tool.ReadOnly, wantRO)
		}
	}

	obs := srv.AeroStateObserver()
	state, err := obs(context.Background(), reg, codemode.CallOptions{})
	if err != nil {
		t.Fatalf("AeroStateObserver: %v", err)
	}
	if len(state) != 12 {
		t.Fatalf("state len=%d, want 12", len(state))
	}
	for i, v := range state {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("state[%d] is non-finite: %v", i, v)
		}
	}
	if state[5] < 30.0 || state[5] > 99.0 {
		t.Fatalf("edge_scatter_score (state[5])=%v, want within [30, 99]", state[5])
	}
}

func TestJSFreePlanExecuteMultiStep(t *testing.T) {
	srv := newCodeModeTestServer(t)
	reg, err := srv.CodeModeRegistry()
	if err != nil {
		t.Fatalf("CodeModeRegistry: %v", err)
	}

	// Execute a JS-free multi-step chain: inspect -> drag_buildup (guarded) -> wing.adjust_planform (bound) -> skipped step.
	p := plan.Plan{
		MaxCalls:    8,
		StopOnError: true,
		Steps: []plan.Step{
			{
				ID:   "inspect",
				Tool: "aircraft.inspect",
				Args: map[string]any{"detail": "summary"},
			},
			{
				ID:   "drag",
				Tool: "aero.drag_buildup",
				Args: map[string]any{"mach": 0.65, "altitude_m": 3000.0},
				When: &plan.Guard{Path: "$inspect.name", Op: "exists"},
			},
			{
				ID:       "vlm",
				Tool:     "aero.vlm_run",
				Args:     map[string]any{"alpha_deg": 3.0},
				Bindings: map[string]string{"mach": "$drag.mach"},
				When:     &plan.Guard{Path: "$drag.cd0_total", Op: "gt", Value: 0.0},
			},
			{
				ID:   "never_runs",
				Tool: "wing.adjust_planform",
				Args: map[string]any{"aspect_ratio_delta": 0.5, "sweep_delta_deg": 2.0, "taper_delta": 0.0},
				When: &plan.Guard{Path: "$drag.cd0_total", Op: "lt", Value: 0.0},
			},
		},
	}

	res, err := plan.Execute(context.Background(), reg, codemode.CallOptions{ReadOnly: true}, p)
	if err != nil {
		t.Fatalf("plan.Execute: %v", err)
	}
	if res.CallCount != 3 {
		t.Fatalf("plan CallCount=%d, want 3 (steps=%+v)", res.CallCount, res.Steps)
	}
	if len(res.Steps) != 4 || !res.Steps[3].Skipped {
		t.Fatalf("expected step 4 to be skipped by guard, got %+v", res.Steps)
	}

	// Verify EnablePlanTool=false keeps 3-tool Code-Mode list, while EnablePlanTool=true adds `plan` and executes via RPC.
	cmNoPlan, err := srv.CodeModeMCPServer(codemodemcp.ServerConfig{
		Mode:           codemodemcp.ModeCodeMode,
		EnablePlanTool: false,
	})
	if err != nil {
		t.Fatalf("CodeModeMCPServer(plan=false): %v", err)
	}
	cmWithPlan, err := srv.CodeModeMCPServer(codemodemcp.ServerConfig{
		Mode:           codemodemcp.ModeCodeMode,
		EnablePlanTool: true,
	})
	if err != nil {
		t.Fatalf("CodeModeMCPServer(plan=true): %v", err)
	}

	listReq := map[string]any{}
	noPlanList := rpcCallCodeMode(t, cmNoPlan, 1, "tools/list", listReq)
	withPlanList := rpcCallCodeMode(t, cmWithPlan, 2, "tools/list", listReq)
	noPlanTools := noPlanList["result"].(map[string]any)["tools"].([]any)
	withPlanTools := withPlanList["result"].(map[string]any)["tools"].([]any)
	if len(noPlanTools) != 3 {
		t.Fatalf("EnablePlanTool=false tool count=%d, want 3", len(noPlanTools))
	}
	if len(withPlanTools) != 4 {
		t.Fatalf("EnablePlanTool=true tool count=%d, want 4", len(withPlanTools))
	}

	planResp := rpcCallCodeMode(t, cmWithPlan, 3, "tools/call", map[string]any{
		"name": "plan",
		"arguments": map[string]any{
			"steps": []map[string]any{
				{"id": "inspect", "tool": "aircraft.inspect", "args": map[string]any{"detail": "summary"}},
				{"id": "drag", "tool": "aero.drag_buildup", "args": map[string]any{"mach": 0.65, "altitude_m": 3000.0}},
			},
		},
	})
	planData, isErr := extractMCPTextJSON(t, planResp)
	if isErr || int(planData["call_count"].(float64)) != 2 {
		t.Fatalf("MCP plan tool failed: isErr=%v data=%+v", isErr, planData)
	}
}

func TestAeroAgentSyntheticPolicyAndGuards(t *testing.T) {
	ctx := context.Background()
	srv := newCodeModeTestServer(t)
	model := buildSyntheticApertureAeroModel(t, false)

	guard := codemodeaero.GuardConfig{
		MinConfidence: 0.5,
		MaxOODRatio:   3.0,
		MaxSteps:      3,
	}
	agent, err := srv.NewAeroAgent(model, guard)
	if err != nil {
		t.Fatalf("NewAeroAgent: %v", err)
	}

	goal := []float64{0, 1, 0, 0, 0, 0}

	// 1. Normal write execution + schema clamping (raw 99.0 -> clamped 2.5).
	trace, err := agent.Step(ctx, codemode.CallOptions{}, goal, nil)
	if err != nil {
		t.Fatalf("agent.Step(write): %v", err)
	}
	if !trace.Executed || trace.Abstained {
		t.Fatalf("expected write execution, got trace=%+v", trace)
	}
	if trace.Decision.ToolName != "wing.adjust_planform" {
		t.Fatalf("tool=%q, want wing.adjust_planform", trace.Decision.ToolName)
	}
	var encoded map[string]float64
	if err := json.Unmarshal(trace.EncodedArgs, &encoded); err != nil {
		t.Fatalf("unmarshal encoded args: %v", err)
	}
	if encoded["aspect_ratio_delta"] != 2.5 {
		t.Fatalf("aspect_ratio_delta=%v, want clamped 2.5", encoded["aspect_ratio_delta"])
	}

	// 2. ReadOnly mask blocks all write tools (0% leak) and routes to aircraft.inspect.
	roTrace, err := agent.Step(ctx, codemode.CallOptions{ReadOnly: true}, goal, nil)
	if err != nil {
		t.Fatalf("agent.Step(ReadOnly): %v", err)
	}
	if !roTrace.Executed || roTrace.Decision.ToolName != "aircraft.inspect" {
		t.Fatalf("ReadOnly expected aircraft.inspect, got executed=%v tool=%q", roTrace.Executed, roTrace.Decision.ToolName)
	}

	// 3. GateChecker denial blocks wing.adjust_planform and routes to aircraft.inspect.
	gateTrace, err := agent.Step(ctx, codemode.CallOptions{
		GateChecker: func(_ context.Context, feature string) error {
			if feature == "wing.adjust_planform" {
				return errors.New("pro license required")
			}
			return nil
		},
	}, goal, nil)
	if err != nil {
		t.Fatalf("agent.Step(GateChecker): %v", err)
	}
	if !gateTrace.Executed || gateTrace.Decision.ToolName != "aircraft.inspect" {
		t.Fatalf("GateChecker denial expected fallback to aircraft.inspect, got executed=%v tool=%q", gateTrace.Executed, gateTrace.Decision.ToolName)
	}

	// 4. OOD abstention: strong ensemble disagreement triggers abstention with zero mutation.
	oodModel := buildSyntheticApertureAeroModel(t, true)
	oodAgent, err := srv.NewAeroAgent(oodModel, codemodeaero.GuardConfig{
		MinConfidence: 0.2,
		MaxOODRatio:   2.0,
		MaxSteps:      2,
	})
	if err != nil {
		t.Fatalf("NewAeroAgent(ood): %v", err)
	}
	oodTrace, err := oodAgent.Step(ctx, codemode.CallOptions{}, goal, nil)
	if err != nil {
		t.Fatalf("oodAgent.Step: %v", err)
	}
	if !oodTrace.Abstained || oodTrace.Executed {
		t.Fatalf("expected OOD abstention without execution, got trace=%+v", oodTrace)
	}

	// 5. Reverse bridge tools: aero.status, aero.predict, aero.decide.
	reg, err := srv.CodeModeRegistry()
	if err != nil {
		t.Fatalf("CodeModeRegistry: %v", err)
	}
	if err := srv.RegisterAeroTools(reg, model); err != nil {
		t.Fatalf("RegisterAeroTools: %v", err)
	}
	for _, name := range []string{"aero.status", "aero.predict", "aero.grad", "aero.decide"} {
		tool, ok := reg.Get(name)
		if !ok || !tool.ReadOnly {
			t.Fatalf("reverse bridge tool %q missing or not read-only: ok=%v ro=%v", name, ok, tool.ReadOnly)
		}
	}
	if _, err := reg.Call(ctx, codemode.CallOptions{ReadOnly: true}, "aero.status", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("aero.status call failed: %v", err)
	}
	if _, err := reg.Call(ctx, codemode.CallOptions{ReadOnly: true}, "aero.predict", json.RawMessage(`{"task_id":"aperture:ld_surrogate","x":[0.65,3.0]}`)); err != nil {
		t.Fatalf("aero.predict call failed: %v", err)
	}
	decideOut, err := reg.Call(ctx, codemode.CallOptions{ReadOnly: true}, "aero.decide", json.RawMessage(`{
		"policy_id":"aperture:tool_policy",
		"state":[0.45,0.032,14.0,8.0,-10.0,86.0,0.78,0.85,1.5,22.0,0.0,18.0],
		"goal":[0,1,0,0,0,0]
	}`))
	if err != nil {
		t.Fatalf("aero.decide call failed: %v", err)
	}
	decideRaw, _ := json.Marshal(decideOut)
	if len(decideRaw) < 10 {
		t.Fatalf("unexpected empty aero.decide output: %s", string(decideRaw))
	}
}
