// Command aperture launches Aperture's native industrial aerospace engineering IDE
// built with Go + gioui.org (zero Electron/WebView).
package main

import (
	"flag"
	"log"
	"os"
	"strings"
	"time"

	gioapp "github.com/NullPunktsystems/santokki/app"
	"github.com/NullPunktsystems/santokki/unit"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/stkui"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

type launchOpts struct {
	sockPath      string
	sockExplicit  bool
	mode          string
	ref           string
	openPath      string
	startScreen   bool
	refExplicit   bool
	openExplicit  bool
	shading       string
	serverURL     string
	token         string
	user          string
	schemaPath    string
	themeName     string
	gpuName       string
	gpuVRAMGB     int
	allowHumanMCP   bool
	licensePath     string
	benchFirstFrame bool
	stkUI           bool
	legacyGio       bool
	stkDevDir       string
}

func main() {
	procStart := time.Now()
	// Harden process memory before any secrets or projects are loaded.
	if st := storage.HardenProcessMemory(); st.Err != nil {
		log.Printf("warning: process memory hardening partial: %v", st.Err)
	}

	var opts launchOpts
	flag.StringVar(&opts.sockPath, "ipc-socket", "", "Unix domain socket path for Live MCP Attached Mode")
	flag.StringVar(&opts.mode, "mode", "model", modeFlagUsage())
	flag.StringVar(&opts.ref, "ref", defaultStartupRefFlag(), startupRefFlagUsage())
	flag.StringVar(&opts.openPath, "open", "", "Open a local .aperture project file or workspace directory")
	flag.BoolVar(&opts.startScreen, "start", false, "Launch directly into the Aperture Start Screen")
	flag.StringVar(&opts.shading, "shading", "matte", shadingFlagUsage())
	flag.StringVar(&opts.serverURL, "server", "", "Remote enterprise aperture-server URL (empty = Minecraft-style local integrated server)")
	flag.StringVar(&opts.token, "token", "", "Bearer session token for remote aperture-server")
	flag.StringVar(&opts.user, "user", "", "Username (or user:pass) for remote aperture-server login")
	flag.StringVar(&opts.schemaPath, "ui-schema", "", "Optional path to UI schema JSON override")
	flag.StringVar(&opts.themeName, "theme", "dark", "Initial UI theme: dark|light")
	flag.StringVar(&opts.gpuName, "gpu-name", "", "Custom GPU hardware label override for status bar and hardware telemetry")
	flag.IntVar(&opts.gpuVRAMGB, "gpu-vram", 0, "Optional custom GPU VRAM size in GB when -gpu-name is set")
	flag.BoolVar(&opts.allowHumanMCP, "allow-human-mcp", false, "Allow external MCP human-interaction usability testing input injection")
	flag.StringVar(&opts.licensePath, "license", "", "Optional explicit path to .nplic offline license file")
	flag.BoolVar(&opts.benchFirstFrame, "bench-first-frame", false, "Run headless cold-start benchmark (Vulkan + shaders + Aero model + 1st frame), print JSON metrics, and exit")
	flag.BoolVar(&opts.stkUI, "stk-ui", true, "Enable Aperture's multi-file .stk GPU Liquid Glass UI (default)")
	flag.BoolVar(&opts.legacyGio, "legacy-gio", os.Getenv("APERTURE_LEGACY_GIO") == "1", "Opt in to legacy Gio UI instead of default .stk UI")
	flag.StringVar(&opts.stkDevDir, "stk-dev-dir", os.Getenv("APERTURE_STK_DEV_DIR"), "Optional .stk views directory for live hot-reload via stk.LoadDir")
	flag.Parse()

	evalgate.InitFromDiscovery(opts.licensePath)

	if opts.benchFirstFrame {
		if err := runBenchFirstFrame(opts, procStart); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}

	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "ipc-socket":
			opts.sockExplicit = true
		case "ref":
			opts.refExplicit = true
		case "open":
			opts.openExplicit = true
		}
	})

	if opts.stkUI && !opts.legacyGio {
		if err := stkui.Run(stkui.RunConfig{
			Title:       "Aperture - Industrial Aerospace Engineering IDE",
			WidthDp:     1440,
			HeightDp:    900,
			LightTheme:  strings.EqualFold(strings.TrimSpace(opts.themeName), "light"),
			DevDir:      opts.stkDevDir,
			RefAircraft: opts.ref,
			OpenPath:    opts.openPath,
			StartHub:    opts.startScreen,
			GPUName:     opts.gpuName,
			GPUVRAMGB:   opts.gpuVRAMGB,
			OnCommand: func(cmd string) {
				log.Printf("stkui command: %s", cmd)
			},
		}); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}

	go func() {
		w := new(gioapp.Window)
		w.Option(
			gioapp.Title("Aperture — Industrial Aerospace Engineering IDE"),
			gioapp.Size(unit.Dp(1440), unit.Dp(900)),
		)
		if err := run(w, opts); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	gioapp.Main()
}

func applyInitialMode(ctrl *uiapp.Controller, s string) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "analyze", "aero", "2":
		ctrl.SetAnalyzeSubTab(0)
		ctrl.ActiveDocTab = 1
		ctrl.SetActiveWorkspaceTab("aero")
	case "prop":
		ctrl.SetAnalyzeSubTab(1)
		ctrl.ActiveDocTab = 2
		ctrl.SetActiveWorkspaceTab("prop")
	case "struct", "struct_prop", "3":
		ctrl.SetAnalyzeSubTab(2)
		ctrl.ActiveDocTab = 3
		ctrl.SetActiveWorkspaceTab("struct")
	case "radar", "stealth", "stealth_radar", "7":
		ctrl.SetAnalyzeSubTab(3)
		ctrl.ActiveDocTab = 4
		ctrl.SetActiveWorkspaceTab("stealth")
	case "fly", "flight", "flight_fbw", "fbw", "4":
		ctrl.SetWorkspace(uiapp.WorkspaceFly)
		ctrl.ActiveDocTab = 5
		ctrl.SetActiveWorkspaceTab("flight")
	case "optimize", "evo", "evolution", "gpu", "8":
		ctrl.SetWorkspace(uiapp.WorkspaceOptimize)
		ctrl.ActiveDocTab = 6
		ctrl.SetActiveWorkspaceTab("optimize")
	case "export", "blueprint", "blueprints", "bp", "dfm", "tdp", "5":
		ctrl.SetExportSubTab(0)
		ctrl.ActiveDocTab = 7
		ctrl.SetActiveWorkspaceTab("blueprints")
	case "plm", "requirements", "req", "mcp", "ai_mcp", "ai", "6":
		ctrl.SetExportSubTab(2)
		ctrl.ActiveDocTab = 8
		ctrl.SetActiveWorkspaceTab("plm")
	default:
		ctrl.SetWorkspace(uiapp.WorkspaceModel)
		ctrl.ActiveDocTab = 0
		ctrl.SetActiveWorkspaceTab("3d")
	}
}
