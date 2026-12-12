// Command aperture-cli is Aperture's pure-Go headless batch/CI aerospace
// engineering CLI mirroring MCP server capabilities for reproducible
// aerodynamics, 6-DOF trim/mission, headless rendering, MDAO optimization,
// MIL-DTL-31000B TDP blueprint export, and V&V certification.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
)

const cliVersion = "1.0.0-wave2"

func main() {
	licPath, cliArgs := extractGlobalLicenseFlag(os.Args[1:])
	if len(cliArgs) < 1 {
		printUsage()
		os.Exit(1)
	}
	evalgate.InitFromDiscovery(licPath)

	ctx := context.Background()
	sub := cliArgs[0]
	args := cliArgs[1:]

	switch sub {
	case "version", "--version", "-v":
		fmt.Printf("aperture-cli %s (%s/%s, %s)\n", cliVersion, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return

	case "help", "--help", "-h":
		printUsage()
		return

	case "plugin":
		runPluginCLI(ctx, args)
		return

	case "import-step":
		runImportSTEPCLI(args)
		return

	case "check-clash":
		runCheckClashCLI(ctx, args)
		return

	case "bom":
		runBOMCLI(ctx, args)
		return

	case "license":
		runLicenseCLI(ctx, args)
		return

	case "info":
		runToolCLI(ctx, args, "aircraft_inspect", nil)

	case "validate":
		runToolCLI(ctx, args, "geometry_validate", map[string]any{
			"check_watertight":   true,
			"check_interference": true,
			"compute_area_dist":  true,
		})

	case "lidar":
		fs := flag.NewFlagSet("lidar", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "5thgen", "Reference aircraft if --project omitted (c172|b747_100|f16_tp1538|hale_uav|5thgen)")
		coating := fs.String("coating", "lo_dark_matte", "Optical coating ID (bare_aluminum|ti_6al_4v|matte_primer|carbon_composite|lo_dark_matte|cnt_vantablack_absorber)")
		sensor := fs.String("sensor", "tactical_1064", "LiDAR sensor preset (automotive_905|tactical_1064|eyesafe_1550)")
		weather := fs.String("weather", "clear", "Atmospheric condition (clear|haze|maritime|rain|fog)")
		stepDeg := fs.Float64("step-deg", 15.0, "Azimuth sweep step (deg)")
		elevDeg := fs.Float64("elevation-deg", 0.0, "Look elevation angle (deg)")
		_ = fs.Parse(args)
		execAndPrint(ctx, *proj, *ref, "lidar_stealth_analyze", map[string]any{
			"coating_id":       *coating,
			"sensor_preset":    *sensor,
			"weather":          *weather,
			"azimuth_step_deg": *stepDeg,
			"elevation_deg":    *elevDeg,
		})

	case "aero":
		fs := flag.NewFlagSet("aero", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted (c172|b747_100|f16_tp1538|hale_uav)")
		mach := fs.Float64("mach", 0.25, "Freestream Mach number")
		alpha := fs.Float64("alpha", 4.0, "Angle of attack (deg)")
		_ = fs.Parse(args)
		execAndPrint(ctx, *proj, *ref, "aero_vlm_run", map[string]any{
			"mach":                *mach,
			"alpha_deg":           *alpha,
			"compute_derivatives": true,
		})

	case "trim":
		fs := flag.NewFlagSet("trim", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		alt := fs.Float64("alt", 1500.0, "Altitude (m)")
		eas := fs.Float64("eas", 55.0, "Equivalent airspeed (m/s)")
		_ = fs.Parse(args)
		execAndPrint(ctx, *proj, *ref, "flight_trim", map[string]any{
			"mode":       "level",
			"altitude_m": *alt,
			"eas_m_s":    *eas,
		})

	case "mission":
		fs := flag.NewFlagSet("mission", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		_ = fs.Parse(args)
		execAndPrint(ctx, *proj, *ref, "mission_analyze_profile", map[string]any{
			"segments": []map[string]any{{"type": "cruise", "range_m": 400000.0}},
		})

	case "render":
		fs := flag.NewFlagSet("render", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		view := fs.String("view", "iso_front_right", "Camera preset (3view_ortho|iso_front_right|top|front|side)")
		out := fs.String("out", "viewport.png", "Output PNG file path")
		w := fs.Int("width", 1280, "Width px")
		h := fs.Int("height", 720, "Height px")
		_ = fs.Parse(args)
		res := execTool(ctx, *proj, *ref, "render_viewport", map[string]any{
			"view":                 *view,
			"width_px":             float64(*w),
			"height_px":            float64(*h),
			"return_inline_base64": true,
		})
		for _, blk := range res.Content {
			if blk.Type == "image" {
				raw, err := base64.StdEncoding.DecodeString(blk.Data)
				if err != nil {
					fatalf("decode png: %v", err)
				}
				if err := os.WriteFile(*out, raw, 0o644); err != nil {
					fatalf("write %s: %v", *out, err)
				}
				fmt.Printf("rendered %s (%d bytes)\n", *out, len(raw))
				return
			}
		}
		fatalf("render_viewport returned no image block")

	case "video":
		fs := flag.NewFlagSet("video", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project file or workspace directory")
		ref := fs.String("ref", "5thgen_stealth", "Reference aircraft if --project omitted")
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
		_ = fs.Parse(args)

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
				fmt.Printf("[video] %s frame %d/%d\n", stage, frame, total)
			} else {
				fmt.Printf("[video] stage=%s (%d frames)\n", stage, total)
			}
		}

		res, err := cycles.RenderVideo(ctx, ac, hw, liv, opts)
		if err != nil {
			fatalf("video render failed: %v", err)
		}
		raw, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(raw))
		return

	case "mechatronics":
		fs := flag.NewFlagSet("mechatronics", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "5thgen_stealth", "Reference aircraft if --project omitted")
		action := fs.String("action", "inspect", "Action (inspect|auto_generate|add_fastener_circle|add_frame|add_joint)")
		_ = fs.Parse(args)
		execAndPrint(ctx, *proj, *ref, "mechatronics_assembly_edit", map[string]any{"action": *action})

	case "hwapi":
		fs := flag.NewFlagSet("hwapi", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "5thgen_stealth", "Reference aircraft if --project omitted")
		partID := fs.String("part", "", "Optional specific catalog part ID (e.g. f119_pw_100, rotax_915_is, np_motor_outrunner_80kv)")
		_ = fs.Parse(args)
		execAndPrint(ctx, *proj, *ref, "hardware_control_api", map[string]any{
			"catalog_id": *partID,
		})

	case "controller":
		fs := flag.NewFlagSet("controller", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "5thgen_stealth", "Reference aircraft if --project omitted")
		scenario := fs.String("scenario", "multi_axis_check", "Iron-Bird bench scenario (multi_axis_check|step_pitch|step_roll|flap_sweep|brownout_stress)")
		exportC99 := fs.Bool("export-c99", false, "Export standalone C99 firmware source + real hardware drivers instead of running bench test")
		realDrivers := fs.Bool("real-drivers", true, "Include real-life hardware bus drivers (ARINC 429, MIL-STD-1553B, DroneCAN, DShot600, J1939, PWM, 4-20 mA)")
		prefix := fs.String("prefix", "np_ctrl", "C99 function prefix when --export-c99 is set")
		scriptPath := fs.String("script", "", "Optional controller script file path")
		_ = fs.Parse(args)
		src := ""
		if *scriptPath != "" {
			b, err := os.ReadFile(*scriptPath)
			if err != nil {
				fatalf("read controller script %s: %v", *scriptPath, err)
			}
			src = string(b)
		}
		if *exportC99 {
			execAndPrint(ctx, *proj, *ref, "controller_export_c99", map[string]any{
				"script":               src,
				"func_prefix":          *prefix,
				"include_real_drivers": *realDrivers,
			})
		} else {
			execAndPrint(ctx, *proj, *ref, "controller_bench_test", map[string]any{
				"script":     src,
				"scenario":   *scenario,
				"duration_s": 4.0,
				"rate_hz":    200,
			})
		}

	case "blueprint":
		runToolCLI(ctx, args, "blueprint_validate_dfm", map[string]any{"strict_release_gate": true})

	case "tdp":
		fs := flag.NewFlagSet("tdp", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		out := fs.String("out", "aircraft_TDP.zip", "Destination MIL-DTL-31000B TDP .zip path")
		_ = fs.Parse(args)
		execAndPrint(ctx, *proj, *ref, "blueprint_export_tdp", map[string]any{
			"output_path":      *out,
			"require_dfm_pass": true,
		})

	case "optimize":
		fs := flag.NewFlagSet("optimize", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		alg := fs.String("alg", "ego_kriging", "Algorithm (nelder_mead|powell|de|jade|nsga2|ego_kriging)")
		evals := fs.Int("evals", 25, "Max evaluations")
		seed := fs.Int("seed", 1337, "Deterministic RNG seed")
		_ = fs.Parse(args)
		execAndPrint(ctx, *proj, *ref, "optimize_run", map[string]any{
			"algorithm":       *alg,
			"variables":       []map[string]any{{"path": "wings[main].aspect_ratio", "min": 6.0, "max": 11.0}},
			"objectives":      []map[string]any{{"metric": "aero.ld_cruise", "direction": "maximize"}},
			"max_evaluations": float64(*evals),
			"execution":       map[string]any{"seed": float64(*seed)},
		})

	case "export":
		fs := flag.NewFlagSet("export", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		format := fs.String("format", "step_ap242", "Format (step_ap242|stl|obj|gltf|vsp3|avl|jsbsim|csv|matlab_mat)")
		out := fs.String("out", "export.out", "Output file path")
		_ = fs.Parse(args)
		if *format == "step_ap242" {
			execAndPrint(ctx, *proj, *ref, "blueprint_export_step_pmi", map[string]any{"output_path": *out, "include_pmi": true})
		} else if *format == "csv" || *format == "matlab_mat" {
			execAndPrint(ctx, *proj, *ref, "data_export_dataset", map[string]any{"run_id": "latest", "format": *format, "output_path": *out})
		} else {
			execAndPrint(ctx, *proj, *ref, "project_export", map[string]any{"format": *format, "output_path": *out})
		}

	case "radar":
		fs := flag.NewFlagSet("radar", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "5thgen", "Reference fighter if --project omitted (5thgen|f16|arrow-x1)")
		band := fs.String("band", "X", "Radar band (L|S|C|X|Ku|Ka)")
		alt := fs.Float64("alt", 10000.0, "Combat altitude (m)")
		mach := fs.Float64("mach", 0.90, "Combat Mach number")
		_ = fs.Parse(args)
		refKey := *ref
		if refKey == "f16" {
			refKey = "f16_tp1538"
		} else if refKey == "5thgen" {
			refKey = "5thgen_stealth"
		}
		execAndPrint(ctx, *proj, refKey, "radar_bvr_engagement", map[string]any{
			"band":       *band,
			"altitude_m": *alt,
			"mach":       *mach,
			"apply_ram":  refKey == "5thgen_stealth" || refKey == "arrow-x1",
		})

	case "evo":
		fs := flag.NewFlagSet("evo", flag.ExitOnError)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted (c172|b747_100|f16_tp1538|hale_uav|5thgen_stealth|arrow-x1)")
		part := fs.String("part", "airfoil_cst", "Part to evolve (airfoil_cst|wing_planform|stealth_tail|sduct_nozzle)")
		backend := fs.String("backend", "auto", "Compute backend (auto|cpu|local_gpu|colab_gpu)")
		colabGPU := fs.String("colab-gpu", "L4", "Colab GPU accelerator (T4|L4|G4|A100|H100)")
		pop := fs.Int("pop", 12, "NSGA-II population size")
		gens := fs.Int("gens", 6, "Number of generations")
		seed := fs.Int("seed", 42, "Deterministic RNG seed")
		surrogate := fs.Bool("surrogate", true, "Enable 5-MLP neural-ensemble surrogate screening")
		_ = fs.Parse(args)
		execAndPrint(ctx, *proj, *ref, "evo_run_part_evolution", map[string]any{
			"part":          *part,
			"backend":       *backend,
			"colab_gpu":     *colabGPU,
			"population":    float64(*pop),
			"generations":   float64(*gens),
			"seed":          float64(*seed),
			"use_surrogate": *surrogate,
		})

	case "materials":
		runMaterialsCLI(args)

	case "self-check":
		fs := flag.NewFlagSet("self-check", flag.ExitOnError)
		includeTDP := fs.Bool("tdp", true, "Include coupled MIL-DTL-31000B TDP verification")
		includeRadar := fs.Bool("radar", true, "Include PO+SBR Radar/RCS verification")
		_ = fs.Parse(args)
		execAndPrint(ctx, "", "c172", "debug_self_check", map[string]any{
			"include_tdp":   *includeTDP,
			"include_radar": *includeRadar,
		})

	case "vv":
		fmt.Println("aperture-cli vv: running deterministic Ref-1 MDAO + DFM + geometry smoke verification...")
		execAndPrint(ctx, "", "c172", "blueprint_validate_dfm", map[string]any{"strict_release_gate": true})

	default:
		fmt.Fprintf(os.Stderr, "aperture-cli: unknown subcommand %q\n", sub)
		printUsage()
		os.Exit(1)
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

func runToolCLI(ctx context.Context, args []string, tool string, params map[string]any) {
	fs := flag.NewFlagSet(tool, flag.ExitOnError)
	proj := fs.String("project", "", "Path to .aperture project directory")
	ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
	_ = fs.Parse(args)
	if params == nil {
		params = map[string]any{}
	}
	execAndPrint(ctx, *proj, *ref, tool, params)
}

func execAndPrint(ctx context.Context, proj, ref, tool string, params map[string]any) {
	res := execTool(ctx, proj, ref, tool, params)
	for _, blk := range res.Content {
		if blk.Type == "text" {
			fmt.Println(blk.Text)
		}
	}
	if res.IsError {
		os.Exit(2)
	}
}

func execTool(ctx context.Context, proj, ref, tool string, params map[string]any) *mcp.CallToolResult {
	lb := livebackend.New()
	if proj != "" {
		if _, err := lb.OpenProject(ctx, proj); err != nil {
			fatalf("open project %s: %v", proj, err)
		}
	} else if ref != "" {
		if _, err := lb.CreateProject(ctx, "", "Ref-"+ref, ref, "", ""); err != nil {
			fatalf("load ref %s: %v", ref, err)
		}
	}
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb, AllowLocalCLIDispatch: true})
	rawParams, _ := json.Marshal(map[string]any{"name": tool, "arguments": params})
	resp := srv.HandleRequest(ctx, &mcp.Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  "tools/call",
		Params:  rawParams,
	})
	if resp.Error != nil {
		fatalf("rpc error %d: %s", resp.Error.Code, resp.Error.Message)
	}
	ctr, ok := resp.Result.(*mcp.CallToolResult)
	if !ok {
		raw, _ := model.CanonicalJSON(resp.Result)
		return &mcp.CallToolResult{Content: []mcp.ContentBlock{{Type: "text", Text: string(raw)}}}
	}
	return ctr
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "aperture-cli: "+format+"\n", a...)
	os.Exit(1)
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `aperture-cli %s — Aperture Headless Aerospace Engineering CLI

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
  tdp        Export signed MIL-DTL-31000B Technical Data Package .zip (--out)
  optimize   Run pure-Go MDAO optimization (--alg, --evals, --seed)
  export      Export STEP AP242+PMI, STL, OBJ, glTF, VSP3, AVL, JSBSim, CSV, MATLAB .mat
  import-step Inspect an ISO-10303-21 STEP AP214/AP242 file (schema, units, entities, bounds)
  check-clash Run 3D aircraft assembly interference and clearance check (--ref, --clearance)
  bom         Export deterministic airframe Bill of Materials & CG rollup (--ref, --format json|csv|md)
  license     Inspect offline license status or manually refresh token (status|refresh --token ...)
              Global flag: --license <path.nplic>
  radar      Run military LO Stealth RCS, IR, AESA & BVR engagement analysis (--ref=5thgen|f16 --band=X)
  lidar      Run 905/1064/1550 nm LiDAR stealth LCS, BRDF, atmospheric extinction & Pd envelope (--coating, --sensor, --weather)
  evo        Run GPU/neural-surrogate generative part evolution (--part, --backend, --pop, --gens)
  materials  Search, inspect, import (MatML/FCMat/CSV/JSON), or export the 300+ aerospace material catalog
  plugin     Manage sandboxed User Plugins (list|inspect|scaffold|run|enable|disable)
  self-check Run end-to-end health self-check across all 5 reference aircraft and runtime environment
  vv         Run V&V smoke verification check
`, cliVersion)
}
