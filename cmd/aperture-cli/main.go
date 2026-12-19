// Command aperture-cli is Aperture's pure-Go headless batch/CI aerospace
// engineering CLI mirroring MCP server capabilities for reproducible
// aerodynamics, 6-DOF trim/mission, headless rendering, MDAO optimization,
// ASME Y14.5 / ISO 128 TDP blueprint export, and V&V certification.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

const cliVersion = "1.0.0-wave2"

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, rawArgs []string, stdout, stderr io.Writer) int {
	return runWithVerifyOptions(ctx, rawArgs, nil, stdout, stderr)
}

func runWithVerifyOptions(ctx context.Context, rawArgs []string, opts *license.VerifyOptions, stdout, stderr io.Writer) int {
	licPath, cliArgs := extractGlobalLicenseFlag(rawArgs)
	if len(cliArgs) < 1 {
		printUsage(stderr)
		return 1
	}
	if opts != nil {
		evalgate.InitFromDiscoveryWithOptions(licPath, *opts)
	} else {
		evalgate.InitFromDiscovery(licPath)
	}
	return dispatchCLIWithVerifyOptions(ctx, cliArgs, opts, stdout, stderr)
}

func isBatchCLISubcommand(sub string) bool {
	switch sub {
	case "plugin", "import-step", "check-clash", "bom",
		"aero", "trim", "mission", "render", "video",
		"mechatronics", "hwapi", "controller",
		"blueprint", "tdp", "optimize", "export", "evo",
		"materials", "self-check", "vv",
		"ci-sweep", "verify-signoff",
		"trade_study_run", "equations_list", "equations_set", "equations_eval",
		"script_execute", "montecarlo_run", "report_export":
		return true
	default:
		return isResearchSubcommand(sub)
	}
}

func dispatchCLI(ctx context.Context, cliArgs []string, stdout, stderr io.Writer) int {
	return dispatchCLIWithVerifyOptions(ctx, cliArgs, nil, stdout, stderr)
}

func isFreeEvalSTEPOrDXFExport(args []string) bool {
	fs := flag.NewFlagSet("export-eval-check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	proj := fs.String("project", "", "")
	ref := fs.String("ref", "", "")
	format := fs.String("format", "step_ap242", "")
	_ = fs.String("out", "export.out", "")
	if err := fs.Parse(args); err != nil {
		return false
	}
	if strings.TrimSpace(*proj) != "" {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(*ref), "c172") {
		return false
	}
	fmtNorm := strings.ToLower(strings.TrimSpace(*format))
	if fmtNorm != "step_ap242" && fmtNorm != "dxf" {
		return false
	}
	m, err := refdata.Ref1C172()
	if err != nil {
		return false
	}
	return evalgate.CheckSTEPOrDXFExport(m) == nil
}

func dispatchCLIWithVerifyOptions(ctx context.Context, cliArgs []string, opts *license.VerifyOptions, stdout, stderr io.Writer) int {
	sub := cliArgs[0]
	args := cliArgs[1:]

	tokenPubs := trustedPubsFromVerifyOptions(opts)
	nowFn := nowFuncFromVerifyOptions(opts)
	unlockedByLicense := false

	if isBatchCLISubcommand(sub) {
		if err := evalgate.CheckFeature(evalgate.FeatureBatchCLI); err != nil {
			if sub == "export" && isFreeEvalSTEPOrDXFExport(args) {
				// Free Evaluation Mode explicitly permits unmodified Ref-1 C172 STEP/DXF export.
			} else {
				reqScope, supportsCIToken := requiredCIScopeForSubcommand(sub)
				tok := ""
				if supportsCIToken {
					tok = peekServiceTokenFromArgsOrEnv(args)
				}
				if !supportsCIToken || tok == "" {
					fmt.Fprintln(stderr, evalgate.FormatCLILockedError(sub, err))
					return 1
				}
				if _, tokErr := ValidateCIServiceToken(tok, reqScope, tokenPubs, nowFn()); tokErr != nil {
					fmt.Fprintf(stderr, "aperture-cli %s: service token rejected: %v\n", sub, tokErr)
					return 3
				}
			}
		} else {
			unlockedByLicense = true
		}
	}

	switch sub {
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "aperture-cli %s (%s/%s, %s)\n", cliVersion, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return 0

	case "help", "--help", "-h":
		printUsage(stderr)
		return 0

	case "plugin":
		runPluginCLI(ctx, args)
		return 0

	case "import-step":
		runImportSTEPCLI(args)
		return 0

	case "check-clash":
		runCheckClashCLI(ctx, args)
		return 0

	case "bom":
		runBOMCLI(ctx, args)
		return 0

	case "license":
		return runLicenseCLI(ctx, args, stdout, stderr)

	case "info":
		return runToolCLI(ctx, args, "aircraft_inspect", nil, stdout, stderr)

	case "validate":
		return runToolCLI(ctx, args, "geometry_validate", map[string]any{
			"check_watertight":   true,
			"check_interference": true,
			"compute_area_dist":  true,
		}, stdout, stderr)

	case "aero":
		fs := flag.NewFlagSet("aero", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted (c172|b747_100|hale_uav)")
		mach := fs.Float64("mach", 0.25, "Freestream Mach number")
		alpha := fs.Float64("alpha", 4.0, "Angle of attack (deg)")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		return execAndPrint(ctx, *proj, *ref, "aero_vlm_run", map[string]any{
			"mach":                *mach,
			"alpha_deg":           *alpha,
			"compute_derivatives": true,
		}, stdout, stderr)

	case "trim":
		fs := flag.NewFlagSet("trim", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		alt := fs.Float64("alt", 1500.0, "Altitude (m)")
		eas := fs.Float64("eas", 55.0, "Equivalent airspeed (m/s)")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		return execAndPrint(ctx, *proj, *ref, "flight_trim", map[string]any{
			"mode":       "level",
			"altitude_m": *alt,
			"eas_m_s":    *eas,
		}, stdout, stderr)

	case "mission":
		fs := flag.NewFlagSet("mission", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		return execAndPrint(ctx, *proj, *ref, "mission_analyze_profile", map[string]any{
			"segments": []map[string]any{{"type": "cruise", "range_m": 400000.0}},
		}, stdout, stderr)

	case "render":
		fs := flag.NewFlagSet("render", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		view := fs.String("view", "iso_front_right", "Camera preset (3view_ortho|iso_front_right|top|front|side)")
		out := fs.String("out", "viewport.png", "Output PNG file path")
		w := fs.Int("width", 1280, "Width px")
		h := fs.Int("height", 720, "Height px")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		res, err := execTool(ctx, *proj, *ref, "render_viewport", map[string]any{
			"view":                 *view,
			"width_px":             float64(*w),
			"height_px":            float64(*h),
			"return_inline_base64": true,
		})
		if err != nil {
			fmt.Fprintf(stderr, "aperture-cli: %v\n", err)
			return 1
		}
		for _, blk := range res.Content {
			if blk.Type == "image" {
				raw, err := base64.StdEncoding.DecodeString(blk.Data)
				if err != nil {
					fmt.Fprintf(stderr, "aperture-cli: decode png: %v\n", err)
					return 1
				}
				if err := os.WriteFile(*out, raw, 0o644); err != nil {
					fmt.Fprintf(stderr, "aperture-cli: write %s: %v\n", *out, err)
					return 1
				}
				fmt.Fprintf(stdout, "rendered %s (%d bytes)\n", *out, len(raw))
				return 0
			}
		}
		fmt.Fprintf(stderr, "aperture-cli: render_viewport returned no image block\n")
		return 1

	case "video":
		fs := flag.NewFlagSet("video", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project file or workspace directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		out := fs.String("out", "showcase_360.mp4", "Output .mp4 file path (or bundle directory when --backend=bundle)")
		backend := fs.String("backend", "colab", "Video render backend (colab|cycles|bundle)")
		gpu := fs.String("gpu", "L4", "Google Colab GPU accelerator (T4|L4|G4|A100|H100)")
		preset := fs.String("preset", "studio_dark", "Cycles studio preset (studio_dark|hangar_daylight|tarmac_sunset|xray_cutaway)")
		choreo := fs.String("choreography", "showcase_360", "Animation choreography (showcase_360|control_sweep|turntable_360)")
		w := fs.Int("width", 1920, "Output video width px")
		h := fs.Int("height", 1080, "Output video height px")
		fps := fs.Int("fps", 30, "Frames per second (12..60)")
		dur := fs.Float64("duration", 8.0, "Duration in seconds (2..30)")
		spp := fs.Int("samples", 48, "Cycles path-tracing samples per frame (16..512)")
		gear := fs.Bool("gear", false, "Include landing gear hardware during orbit")
		if err := fs.Parse(args); err != nil {
			return 2
		}

		ac, hw, liv := loadVideoTarget(ctx, *proj, *ref)
		opts := cycles.DefaultVideoOptions()
		opts.Width = *w
		opts.Height = *h
		opts.FPS = *fps
		opts.DurationSec = *dur
		opts.Samples = *spp
		opts.Preset = cycles.Preset(*preset)
		opts.Backend = cycles.VideoBackend(*backend)
		opts.ColabGPU = colab.GPU(*gpu)
		opts.Choreography = cycles.Choreography(*choreo)
		opts.OutPath = *out
		opts.IncludeGear = *gear
		opts.OnProgress = func(frame, total int, stage string) {
			if frame > 0 {
				fmt.Fprintf(stdout, "[video] %s frame %d/%d\n", stage, frame, total)
			} else {
				fmt.Fprintf(stdout, "[video] stage=%s (%d frames)\n", stage, total)
			}
		}

		res, err := cycles.RenderVideo(ctx, ac, hw, liv, opts)
		if err != nil {
			fmt.Fprintf(stderr, "aperture-cli: video render failed: %v\n", err)
			return 1
		}
		raw, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(stdout, string(raw))
		return 0

	case "mechatronics":
		fs := flag.NewFlagSet("mechatronics", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		action := fs.String("action", "inspect", "Action (inspect|auto_generate|add_fastener_circle|add_frame|add_joint)")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		return execAndPrint(ctx, *proj, *ref, "mechatronics_assembly_edit", map[string]any{"action": *action}, stdout, stderr)

	case "hwapi":
		fs := flag.NewFlagSet("hwapi", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		partID := fs.String("part", "", "Optional specific catalog part ID (e.g. rotax_915_is, np_motor_outrunner_80kv)")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		return execAndPrint(ctx, *proj, *ref, "hardware_control_api", map[string]any{
			"catalog_id": *partID,
		}, stdout, stderr)

	case "controller":
		fs := flag.NewFlagSet("controller", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		scenario := fs.String("scenario", "multi_axis_check", "Iron-Bird bench scenario (multi_axis_check|step_pitch|step_roll|flap_sweep|brownout_stress)")
		exportC99 := fs.Bool("export-c99", false, "Export standalone C99 firmware source + real hardware drivers instead of running bench test")
		realDrivers := fs.Bool("real-drivers", true, "Include real-life hardware bus drivers (ARINC 429, MIL-STD-1553B, DroneCAN, DShot600, J1939, PWM, 4-20 mA)")
		prefix := fs.String("prefix", "np_ctrl", "C99 function prefix when --export-c99 is set")
		scriptPath := fs.String("script", "", "Optional controller script file path")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		src := ""
		if *scriptPath != "" {
			b, err := os.ReadFile(*scriptPath)
			if err != nil {
				fmt.Fprintf(stderr, "aperture-cli: read controller script %s: %v\n", *scriptPath, err)
				return 1
			}
			src = string(b)
		}
		if *exportC99 {
			return execAndPrint(ctx, *proj, *ref, "controller_export_c99", map[string]any{
				"script":               src,
				"func_prefix":          *prefix,
				"include_real_drivers": *realDrivers,
			}, stdout, stderr)
		}
		return execAndPrint(ctx, *proj, *ref, "controller_bench_test", map[string]any{
			"script":     src,
			"scenario":   *scenario,
			"duration_s": 4.0,
			"rate_hz":    200,
		}, stdout, stderr)

	case "blueprint":
		return runToolCLI(ctx, args, "blueprint_validate_dfm", map[string]any{"strict_release_gate": true}, stdout, stderr)

	case "tdp":
		fs := flag.NewFlagSet("tdp", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		out := fs.String("out", "aircraft_TDP.zip", "Destination ASME Y14.5 / ISO 128 TDP .zip path")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		return execAndPrint(ctx, *proj, *ref, "blueprint_export_tdp", map[string]any{
			"output_path":      *out,
			"require_dfm_pass": true,
		}, stdout, stderr)

	case "optimize":
		fs := flag.NewFlagSet("optimize", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		alg := fs.String("alg", "ego_kriging", "Algorithm (nelder_mead|powell|de|jade|nsga2|ego_kriging)")
		varPath := fs.String("var", "wings[main].aspect_ratio", "Design variable parameter path")
		varMin := fs.Float64("min", 6.0, "Design variable lower bound")
		varMax := fs.Float64("max", 11.0, "Design variable upper bound")
		metric := fs.String("metric", "aero.ld_cruise", "Objective metric name")
		dir := fs.String("dir", "maximize", "Objective direction (maximize|minimize)")
		evals := fs.Int("evals", 25, "Max evaluations")
		seed := fs.Int("seed", 1337, "Deterministic RNG seed")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		return execAndPrint(ctx, *proj, *ref, "optimize_run", map[string]any{
			"algorithm":       *alg,
			"variables":       []map[string]any{{"path": *varPath, "min": *varMin, "max": *varMax}},
			"objectives":      []map[string]any{{"metric": *metric, "direction": *dir}},
			"max_evaluations": float64(*evals),
			"execution":       map[string]any{"seed": float64(*seed)},
		}, stdout, stderr)

	case "export":
		fs := flag.NewFlagSet("export", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		format := fs.String("format", "step_ap242", "Format (step_ap242|stl|obj|gltf|vsp3|avl|jsbsim|csv|matlab_mat)")
		out := fs.String("out", "export.out", "Output file path")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		if *format == "step_ap242" {
			return execAndPrint(ctx, *proj, *ref, "blueprint_export_step_pmi", map[string]any{"output_path": *out, "include_pmi": true}, stdout, stderr)
		} else if *format == "csv" || *format == "matlab_mat" {
			return execAndPrint(ctx, *proj, *ref, "data_export_dataset", map[string]any{"run_id": "latest", "format": *format, "output_path": *out}, stdout, stderr)
		}
		return execAndPrint(ctx, *proj, *ref, "project_export", map[string]any{"format": *format, "output_path": *out}, stdout, stderr)

	case "evo":
		fs := flag.NewFlagSet("evo", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted (c172|b747_100|hale_uav)")
		part := fs.String("part", "airfoil_cst", "Part to evolve (airfoil_cst|wing_planform|sduct_nozzle)")
		backend := fs.String("backend", "auto", "Compute backend (auto|cpu|local_gpu|colab_gpu)")
		colabGPU := fs.String("colab-gpu", "L4", "Colab GPU accelerator (T4|L4|G4|A100|H100)")
		pop := fs.Int("pop", 12, "NSGA-II population size")
		gens := fs.Int("gens", 6, "Number of generations")
		seed := fs.Int("seed", 42, "Deterministic RNG seed")
		surrogate := fs.Bool("surrogate", true, "Enable 5-MLP neural-ensemble surrogate screening")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		return execAndPrint(ctx, *proj, *ref, "evo_run_part_evolution", map[string]any{
			"part":          *part,
			"backend":       *backend,
			"colab_gpu":     *colabGPU,
			"population":    float64(*pop),
			"generations":   float64(*gens),
			"seed":          float64(*seed),
			"use_surrogate": *surrogate,
		}, stdout, stderr)

	case "materials":
		runMaterialsCLI(args)
		return 0

	case "self-check":
		fs := flag.NewFlagSet("self-check", flag.ContinueOnError)
		fs.SetOutput(stderr)
		includeTDP := fs.Bool("tdp", true, "Include coupled ASME Y14.5 / ISO 128 TDP verification")
		includeRadar := fs.Bool("observables", false, "Include optional observables verification when enabled")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		return execAndPrint(ctx, "", "c172", "debug_self_check", map[string]any{
			"include_tdp":   *includeTDP,
			"include_radar": *includeRadar,
		}, stdout, stderr)

	case "vv":
		fmt.Fprintln(stdout, "aperture-cli vv: running deterministic Ref-1 MDAO + DFM + geometry smoke verification...")
		return execAndPrint(ctx, "", "c172", "blueprint_validate_dfm", map[string]any{"strict_release_gate": true}, stdout, stderr)

	case "ci-sweep":
		return runCISweepCLI(ctx, args, tokenPubs, unlockedByLicense, nowFn, stdout, stderr)

	case "verify-signoff":
		return runVerifySignOffCLI(ctx, args, tokenPubs, unlockedByLicense, nowFn, stdout, stderr)

	default:
		if code, ok := dispatchWave14StudioCLI(ctx, sub, args, stdout, stderr); ok {
			return code
		}
		if handled, code := handleResearchSubcommand(ctx, sub, args, stdout, stderr); handled {
			return code
		}
		fmt.Fprintf(stderr, "aperture-cli: unknown subcommand %q\n", sub)
		printUsage(stderr)
		return 1
	}
}

func loadVideoTarget(ctx context.Context, proj, ref string) (*model.AircraftModel, *hardware.HardwareLayout, *livery.LiverySpec) {
	if proj != "" {
		if info, err := os.Stat(proj); err == nil && !info.IsDir() {
			bundle, err := storage.LoadProjectBundleFile(proj)
			if err != nil {
				fatalf("open project bundle %s: %v", proj, err)
			}
			hw := bundle.Hardware
			if hw == nil {
				hw = hardware.DefaultLayoutForModel(bundle.Aircraft)
			}
			return bundle.Aircraft, hw, bundle.Livery
		}
	}
	lb := livebackend.New()
	if proj != "" {
		if _, err := lb.OpenProject(ctx, proj); err != nil {
			fatalf("open project %s: %v", proj, err)
		}
	} else {
		if _, err := lb.CreateProject(ctx, "", "Ref-"+ref, ref, "", ""); err != nil {
			fatalf("load ref %s: %v", ref, err)
		}
	}
	ac, _, err := lb.CurrentModel(ctx)
	if err != nil {
		fatalf("current model: %v", err)
	}
	return ac, hardware.DefaultLayoutForModel(ac), nil
}

func runToolCLI(ctx context.Context, args []string, tool string, params map[string]any, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(tool, flag.ContinueOnError)
	fs.SetOutput(stderr)
	proj := fs.String("project", "", "Path to .aperture project directory")
	ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if params == nil {
		params = map[string]any{}
	}
	return execAndPrint(ctx, *proj, *ref, tool, params, stdout, stderr)
}

func execAndPrint(ctx context.Context, proj, ref, tool string, params map[string]any, stdout, stderr io.Writer) int {
	res, err := execTool(ctx, proj, ref, tool, params)
	if err != nil {
		fmt.Fprintf(stderr, "aperture-cli: %v\n", err)
		return 1
	}
	for _, blk := range res.Content {
		if blk.Type == "text" {
			fmt.Fprintln(stdout, blk.Text)
		}
	}
	if res.IsError {
		return 2
	}
	return 0
}

func execTool(ctx context.Context, proj, ref, tool string, params map[string]any) (*mcp.CallToolResult, error) {
	lb := livebackend.New()
	if proj != "" {
		if _, err := lb.OpenProject(ctx, proj); err != nil {
			return nil, fmt.Errorf("open project %s: %w", proj, err)
		}
	} else if ref != "" {
		if _, err := lb.CreateProject(ctx, "", "Ref-"+ref, ref, "", ""); err != nil {
			return nil, fmt.Errorf("load ref %s: %w", ref, err)
		}
	}
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb, AllowLocalCLIDispatch: true})
	defer srv.Shutdown()
	rawParams, _ := json.Marshal(map[string]any{"name": tool, "arguments": params})
	resp := srv.HandleRequest(ctx, &mcp.Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  "tools/call",
		Params:  rawParams,
	})
	if resp.Error != nil {
		return nil, fmt.Errorf("rpc error %d: %s", resp.Error.Code, resp.Error.Message)
	}
	ctr, ok := resp.Result.(*mcp.CallToolResult)
	if !ok {
		raw, _ := model.CanonicalJSON(resp.Result)
		return &mcp.CallToolResult{Content: []mcp.ContentBlock{{Type: "text", Text: string(raw)}}}, nil
	}
	return ctr, nil
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "aperture-cli: "+format+"\n", a...)
	os.Exit(1)
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `aperture-cli %s — Aperture Headless Aerospace Engineering CLI

Usage:
  aperture-cli <command> [flags]

Commands:
  version    Print CLI version and Go runtime
  info       Inspect aircraft model reference geometry and components
  validate   Validate watertightness (Euler V-E+F=2) and area distribution
  aero       Run Level-2 3D VLM aerodynamics (--mach, --alpha)
  trim       Solve nonlinear 6-DOF trim (--alt, --eas)
  mission    Analyze multi-segment mission fuel and range
  render     Render deterministic 3D CAD viewport PNG (--view, --out)
  video        Render 360° articulated showcase MP4 via Google Colab GPU or local Cycles (--backend, --gpu, --choreography, --out)
  mechatronics Inspect/edit internal structural frames, ISO/AN fasteners, kinematic joints, and .np-board PCBs
  controller   Run Iron-Bird coupled controller + .np-board bench test or export standalone C99 firmware (--scenario, --export-c99)
  blueprint  Run 24-rule DFM manufacturing release gate
  tdp        Export signed ASME Y14.5 / ISO 128 Technical Data Package .zip (--out)
  optimize   Run pure-Go MDAO optimization (--alg, --evals, --seed)
  export      Export STEP AP242+PMI, STL, OBJ, glTF, VSP3, AVL, JSBSim, CSV, MATLAB .mat
  import-step Inspect an ISO-10303-21 STEP AP214/AP242 file (schema, units, entities, bounds)
  check-clash Run 3D aircraft assembly interference and clearance check (--ref, --clearance)
  bom         Export deterministic airframe Bill of Materials & CG rollup (--ref, --format json|csv|md)
  license     Inspect offline license status or manually refresh token (status|refresh --token ...)
              Global flag: --license <path.nplic>
%s  evo        Run GPU/neural-surrogate generative part evolution (--part, --backend, --pop, --gens)
  materials  Search, inspect, import (MatML/FCMat/CSV/JSON), or export the 300+ aerospace material catalog
  plugin     Manage sandboxed User Plugins (list|inspect|scaffold|run|enable|disable)
  self-check Run end-to-end health self-check across reference aircraft and runtime environment
  vv         Run V&V smoke verification check
  ci-sweep   Run headless deterministic CI geometry + (Mach x Alpha) VLM sweep gate (--mach, --alpha, --min-ld)
  verify-signoff Verify Ed25519 cryptographic STEP + TDP bundle design sign-off (--step, --tdp, --sig)
`, cliVersion, researchUsageLines())
}
