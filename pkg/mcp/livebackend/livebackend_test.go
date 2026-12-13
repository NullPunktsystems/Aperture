//go:build internal_research

package livebackend_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
)

func callMCPTool(t *testing.T, srv *mcp.Server, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"name": name, "arguments": args})
	if err != nil {
		t.Fatalf("marshal %s: %v", name, err)
	}
	resp := srv.HandleRequest(context.Background(), &mcp.Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  "tools/call",
		Params:  raw,
	})
	if resp.Error != nil {
		t.Fatalf("tool %s RPC error: %+v", name, resp.Error)
	}
	ctr, ok := resp.Result.(*mcp.CallToolResult)
	if !ok {
		t.Fatalf("tool %s unexpected result type %T", name, resp.Result)
	}
	if ctr.IsError {
		t.Fatalf("tool %s returned domain error: %s", name, ctr.Content[0].Text)
	}
	return ctr
}

// TestLiveBackendEndToEndAerospacePipeline exercises the full AI-engineer workflow
// over MCP JSON-RPC:
//  1. Create project from Ref-1 C172 template
//  2. Validate geometry watertightness & area distribution
//  3. Run real Level-2 3D VLM aerodynamics
//  4. Solve real 6-DOF nonlinear trim
//  5. Render real multimodal base64 PNG 3D viewport (verified valid PNG!)
//  6. Export real 2D polar SVG plot
//  7. Validate 24-rule DFM gate
//  8. Export real signed MIL-DTL-31000B TDP .zip archive (verified valid ZIP!)
//  9. Export raw MATLAB v5 .mat dataset
func TestLiveBackendEndToEndAerospacePipeline(t *testing.T) {
	tmp := t.TempDir()
	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})

	// 1. Create Ref-1 C172 project
	projDir := filepath.Join(tmp, "c172.aperture")
	callMCPTool(t, srv, "project_create", map[string]any{
		"path":     projDir,
		"name":     "C172 E2E",
		"template": "c172",
	})

	// 2. Geometry validation
	valRes := callMCPTool(t, srv, "geometry_validate", map[string]any{
		"check_watertight":  true,
		"compute_area_dist": true,
	})
	var valOut map[string]any
	_ = json.Unmarshal([]byte(valRes.Content[0].Text), &valOut)
	if valOut["valid"] != true {
		t.Fatalf("expected valid geometry, got %v", valOut)
	}

	// 3. Real Level-2 VLM run
	vlmRes := callMCPTool(t, srv, "aero_vlm_run", map[string]any{
		"mach":                0.20,
		"alpha_deg":           4.0,
		"compute_derivatives": true,
	})
	var vlmOut map[string]any
	_ = json.Unmarshal([]byte(vlmRes.Content[0].Text), &vlmOut)
	coeffs := vlmOut["coeffs"].(map[string]any)
	if cl := coeffs["CL"].(float64); cl <= 0.1 || cl > 1.5 {
		t.Fatalf("unexpected VLM CL at alpha=4 deg: %g", cl)
	}

	// 4. Real 6-DOF nonlinear trim
	trimRes := callMCPTool(t, srv, "flight_trim", map[string]any{
		"mode":       "level",
		"altitude_m": 1500.0,
		"eas_m_s":    55.0,
	})
	var trimOut map[string]any
	_ = json.Unmarshal([]byte(trimRes.Content[0].Text), &trimOut)
	diag := trimOut["diagnostics"].(map[string]any)
	if diag["converged"] != true {
		t.Fatalf("expected converged 6-DOF trim, got %+v", diag)
	}

	// 5. Real multimodal base64 PNG render
	renRes := callMCPTool(t, srv, "render_viewport", map[string]any{
		"view":                 "iso_front_right",
		"width_px":             320.0,
		"height_px":            200.0,
		"return_inline_base64": true,
	})
	if len(renRes.Content) < 2 || renRes.Content[1].Type != "image" || renRes.Content[1].MimeType != "image/png" {
		t.Fatalf("expected multimodal image/png content block, got %+v", renRes.Content)
	}
	pngBytes, err := base64.StdEncoding.DecodeString(renRes.Content[1].Data)
	if err != nil {
		t.Fatalf("base64 decode png: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 200 {
		t.Fatalf("unexpected PNG dimensions %v", img.Bounds())
	}

	// 6. Real 2D scientific plot export (SVG)
	plotRes := callMCPTool(t, srv, "plot_export", map[string]any{
		"plot_type": "drag_polar",
		"run_ids":   []string{"run_001"},
		"format":    "svg",
	})
	if len(plotRes.Content) < 2 {
		t.Fatalf("expected SVG plot output")
	}

	// 7. Real 24-rule DFM gate
	dfmRes := callMCPTool(t, srv, "blueprint_validate_dfm", map[string]any{"strict_release_gate": true})
	var dfmOut map[string]any
	_ = json.Unmarshal([]byte(dfmRes.Content[0].Text), &dfmOut)
	if dfmOut["release_ready"] != true {
		t.Fatalf("expected release_ready=true, got %+v", dfmOut)
	}

	// 8. Real signed MIL-DTL-31000B TDP .zip export
	tdpPath := filepath.Join(tmp, "c172_TDP.zip")
	callMCPTool(t, srv, "blueprint_export_tdp", map[string]any{
		"output_path":      tdpPath,
		"require_dfm_pass": true,
	})
	zr, err := zip.OpenReader(tdpPath)
	if err != nil {
		t.Fatalf("open exported TDP zip: %v", err)
	}
	if len(zr.File) < 5 {
		t.Fatalf("expected >=5 files in TDP zip, got %d", len(zr.File))
	}
	_ = zr.Close()

	// 9. Real MATLAB v5 .mat bulk data export
	matPath := filepath.Join(tmp, "aero.mat")
	callMCPTool(t, srv, "data_export_dataset", map[string]any{
		"run_id":      "run_001",
		"format":      "matlab_mat",
		"output_path": matPath,
	})
	st, err := os.Stat(matPath)
	if err != nil || st.Size() < 128 {
		t.Fatalf("expected valid MATLAB .mat file, err=%v", err)
	}
}

func TestLiveBackendRadarStealthEndToEnd(t *testing.T) {
	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})

	// 1. Load 5th-Gen Stealth Fighter via MCP project_create
	callMCPTool(t, srv, "project_create", map[string]any{
		"path":     filepath.Join(t.TempDir(), "5thgen.aperture"),
		"name":     "5th-Gen Stealth Fighter",
		"template": "5thgen_stealth",
	})

	// 2. Run all 6 military radar & stealth MCP tools
	rcsRes := callMCPTool(t, srv, "stealth_rcs_sweep", map[string]any{
		"band":           "X",
		"sweep_step_deg": 15.0,
		"apply_ram":      true,
	})
	var rcsOut map[string]any
	_ = json.Unmarshal([]byte(rcsRes.Content[0].Text), &rcsOut)
	if rcsOut["panel_count"].(float64) < 10 {
		t.Fatalf("expected positive panel count, got %v", rcsOut["panel_count"])
	}

	callMCPTool(t, srv, "stealth_planform_audit", map[string]any{"freq_hz": 10e9})
	callMCPTool(t, srv, "stealth_ir_signature", map[string]any{"mach": 0.9, "altitude_m": 10000.0, "pla": 1.0})
	callMCPTool(t, srv, "radar_aesa_configure", map[string]any{"generation": "5th_gen_aesa"})
	callMCPTool(t, srv, "radar_detection_envelope", map[string]any{"target_rcs_dbsm": 0.0, "altitude_m": 10000.0})

	bvrRes := callMCPTool(t, srv, "radar_bvr_engagement", map[string]any{
		"band":       "X",
		"altitude_m": 10000.0,
		"mach":       0.90,
		"apply_ram":  true,
	})
	var bvrOut map[string]any
	_ = json.Unmarshal([]byte(bvrRes.Content[0].Text), &bvrOut)
	engs, ok := bvrOut["engagements"].([]any)
	if !ok || len(engs) == 0 {
		t.Fatalf("expected BVR engagement duel results, got %v", bvrOut["engagements"])
	}
}
