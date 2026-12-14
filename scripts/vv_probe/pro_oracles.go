package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bom"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/materials"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	cadbom "github.com/NullPunktsystems/Gongjang-core/pkg/cad/bom"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

// initVVEvalgate configures evalgate for V&V verification:
//   - proTest=false enters real Free Evaluation Mode (unlicensed).
//   - proTest=true generates an ephemeral Ed25519 keypair, signs a real Pro .nplic
//     in a temporary directory, and verifies it cryptographically via evalgate.
func initVVEvalgate(proTest bool) {
	if !proTest {
		evalgate.InitFromDiscovery("/nonexistent/vv-eval-check.nplic")
		return
	}
	now := time.Now().UTC()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fmt.Fprintf(os.Stderr, "vv_probe: generate ed25519 key: %v\n", err)
		os.Exit(1)
	}
	const kid = "vv-probe-ephemeral-pro-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:     "LIC-VV-PROBE-PRO-001",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "vv_probe: sign ephemeral pro license: %v\n", err)
		os.Exit(1)
	}
	tmpDir, err := os.MkdirTemp("", "vv-probe-lic-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "vv_probe: mktemp: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	licPath := filepath.Join(tmpDir, "pro.nplic")
	if err := os.WriteFile(licPath, raw, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "vv_probe: write ephemeral pro license: %v\n", err)
		os.Exit(1)
	}
	st := evalgate.InitFromDiscoveryWithOptions(licPath, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring: license.Keyring{
			kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
		},
	})
	if !st.Valid || st.Code != license.CodeOK {
		fmt.Fprintf(os.Stderr, "vv_probe: ephemeral pro license verification failed: %+v\n", st)
		os.Exit(1)
	}
}

func execVVTool(ctx context.Context, ref, tool string, params map[string]any) {
	lb := livebackend.New()
	if ref != "" {
		if _, err := lb.CreateProject(ctx, "", "Ref-"+ref, ref, "", ""); err != nil {
			fmt.Fprintf(os.Stderr, "vv_probe: load ref %s: %v\n", ref, err)
			os.Exit(1)
		}
	}
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb, AllowLocalCLIDispatch: true})
	rawParams, err := json.Marshal(map[string]any{"name": tool, "arguments": params})
	if err != nil {
		fmt.Fprintf(os.Stderr, "vv_probe: marshal params: %v\n", err)
		os.Exit(1)
	}
	resp := srv.HandleRequest(ctx, &mcp.Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Method:  "tools/call",
		Params:  rawParams,
	})
	if resp.Error != nil {
		fmt.Fprintf(os.Stderr, "vv_probe: %s failed: %s\n", tool, resp.Error.Message)
		os.Exit(1)
	}
	rawRes, _ := json.Marshal(resp.Result)
	var res mcp.CallToolResult
	if err := json.Unmarshal(rawRes, &res); err != nil {
		fmt.Fprintf(os.Stderr, "vv_probe: decode %s result: %v\n", tool, err)
		os.Exit(1)
	}
	for _, blk := range res.Content {
		if blk.Type == "text" {
			fmt.Println(blk.Text)
		}
	}
	if res.IsError {
		os.Exit(2)
	}
}

func runProTDP(args []string) {
	fs := flag.NewFlagSet("tdp", flag.ExitOnError)
	ref := fs.String("ref", "c172", "Reference aircraft ID")
	out := fs.String("out", "aircraft_TDP.zip", "Destination TDP .zip path")
	proTest := fs.Bool("pro-test", false, "Use ephemeral cryptographic Pro license")
	_ = fs.Parse(args)

	initVVEvalgate(*proTest)
	execVVTool(context.Background(), *ref, "blueprint_export_tdp", map[string]any{
		"output_path":      *out,
		"require_dfm_pass": true,
	})
}

func runProExport(args []string) {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	ref := fs.String("ref", "c172", "Reference aircraft ID")
	format := fs.String("format", "step_ap242", "Export format")
	out := fs.String("out", "export.out", "Output file path")
	proTest := fs.Bool("pro-test", false, "Use ephemeral cryptographic Pro license")
	_ = fs.Parse(args)

	initVVEvalgate(*proTest)
	ctx := context.Background()
	if *format == "step_ap242" {
		execVVTool(ctx, *ref, "blueprint_export_step_pmi", map[string]any{
			"output_path": *out,
			"include_pmi": true,
		})
		return
	}
	execVVTool(ctx, *ref, "project_export", map[string]any{
		"format":      *format,
		"output_path": *out,
	})
}

func runProSolver(args []string) {
	fs := flag.NewFlagSet("solver", flag.ExitOnError)
	cmd := fs.String("cmd", "", "Solver check name")
	ref := fs.String("ref", "c172", "Reference aircraft ID")
	mach := fs.Float64("mach", 0.25, "Mach number")
	alpha := fs.Float64("alpha", 4.0, "Angle of attack (deg)")
	alt := fs.Float64("alt", 1500.0, "Altitude (m)")
	eas := fs.Float64("eas", 55.0, "EAS (m/s)")
	band := fs.String("band", "X", "Radar band")
	scenario := fs.String("scenario", "step_pitch", "Controller bench scenario")
	proTest := fs.Bool("pro-test", false, "Use ephemeral cryptographic Pro license")
	_ = fs.Parse(args)

	initVVEvalgate(*proTest)
	ctx := context.Background()

	switch strings.ToLower(strings.TrimSpace(*cmd)) {
	case "aero":
		execVVTool(ctx, *ref, "aero_vlm_run", map[string]any{
			"mach":                *mach,
			"alpha_deg":           *alpha,
			"compute_derivatives": true,
		})
	case "trim":
		execVVTool(ctx, *ref, "flight_trim", map[string]any{
			"mode":       "level",
			"altitude_m": *alt,
			"eas_m_s":    *eas,
		})
	case "mission":
		execVVTool(ctx, *ref, "mission_analyze_profile", map[string]any{
			"segments": []map[string]any{{"type": "cruise", "range_m": 400000.0}},
		})
	case "radar":
		execVVTool(ctx, *ref, "stealth_rcs_sweep", map[string]any{
			"band": *band,
		})
	case "lidar":
		execVVTool(ctx, *ref, "lidar_stealth_analyze", map[string]any{})
	case "blueprint":
		execVVTool(ctx, *ref, "blueprint_validate_dfm", map[string]any{"strict_release_gate": true})
	case "check-clash":
		ac, err := loadRefAircraft(*ref)
		if err != nil {
			fmt.Fprintf(os.Stderr, "vv_probe check-clash: %v\n", err)
			os.Exit(1)
		}
		report, err := cad.CheckAircraftAssemblyClash(ac, 5.0)
		if err != nil {
			fmt.Fprintf(os.Stderr, "vv_probe check-clash: %v\n", err)
			os.Exit(1)
		}
		_ = json.NewEncoder(os.Stdout).Encode(report)
	case "bom":
		ac, err := loadRefAircraft(*ref)
		if err != nil {
			fmt.Fprintf(os.Stderr, "vv_probe bom: %v\n", err)
			os.Exit(1)
		}
		report, err := bom.BuildAircraftCoreBOM(ac)
		if err != nil {
			fmt.Fprintf(os.Stderr, "vv_probe bom: %v\n", err)
			os.Exit(1)
		}
		raw, err := cadbom.FormatJSON(report)
		if err != nil {
			fmt.Fprintf(os.Stderr, "vv_probe bom format: %v\n", err)
			os.Exit(1)
		}
		_, _ = os.Stdout.Write(raw)
	case "materials":
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"total_materials": materials.Count(),
		})
	case "controller":
		execVVTool(ctx, *ref, "controller_bench_test", map[string]any{
			"script":     "",
			"scenario":   *scenario,
			"duration_s": 4.0,
			"rate_hz":    200,
		})
	case "vv":
		execVVTool(ctx, "c172", "blueprint_validate_dfm", map[string]any{"strict_release_gate": true})
	default:
		fmt.Fprintf(os.Stderr, "vv_probe solver: unknown cmd %q\n", *cmd)
		os.Exit(1)
	}
}
