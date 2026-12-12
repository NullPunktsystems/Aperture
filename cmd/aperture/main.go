// Command aperture launches Aperture's native industrial aerospace engineering IDE
// built with Go + gioui.org (zero Electron/WebView).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/assets"
	"github.com/NullPunktsystems/Aperture/internal/ui/ipc"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appmesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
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
	allowHumanMCP bool
	noDiscordRPC  bool
}

func main() {
	// Harden process memory before any secrets or projects are loaded.
	if st := storage.HardenProcessMemory(); st.Err != nil {
		log.Printf("warning: process memory hardening partial: %v", st.Err)
	}

	var opts launchOpts
	flag.StringVar(&opts.sockPath, "ipc-socket", "", "Unix domain socket path for Live MCP Attached Mode")
	flag.StringVar(&opts.mode, "mode", "model", "Initial document tab: model|3d|aero|prop|struct|stealth|fly|optimize|blueprint|plm")
	flag.StringVar(&opts.ref, "ref", "f16", "Initial reference aircraft: blank|c172|b747|f16|hale|5thgen")
	flag.StringVar(&opts.openPath, "open", "", "Open a local .aperture project file or workspace directory")
	flag.BoolVar(&opts.startScreen, "start", false, "Launch directly into the Aperture Start Screen")
	flag.StringVar(&opts.shading, "shading", "matte", "Initial 3D shading: matte|pathtrace|wire|cp|rcs|xray")
	flag.StringVar(&opts.serverURL, "server", "", "Remote enterprise aperture-server URL (empty = Minecraft-style local integrated server)")
	flag.StringVar(&opts.token, "token", "", "Bearer session token for remote aperture-server")
	flag.StringVar(&opts.user, "user", "", "Username (or user:pass) for remote aperture-server login")
	flag.StringVar(&opts.schemaPath, "ui-schema", "", "Optional path to UI schema JSON override")
	flag.StringVar(&opts.themeName, "theme", "dark", "Initial UI theme: dark|light")
	flag.StringVar(&opts.gpuName, "gpu-name", "", "Custom GPU hardware label override for status bar and hardware telemetry")
	flag.IntVar(&opts.gpuVRAMGB, "gpu-vram", 0, "Optional custom GPU VRAM size in GB when -gpu-name is set")
	flag.BoolVar(&opts.allowHumanMCP, "allow-human-mcp", false, "Allow external MCP human-interaction usability testing input injection")
	flag.BoolVar(&opts.noDiscordRPC, "no-discord-rpc", false, "Disable Discord Rich Presence local IPC")
	flag.Parse()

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

func run(w *gioapp.Window, opts launchOpts) error {
	openStartScreen := opts.startScreen || (!opts.refExplicit && !opts.openExplicit && strings.TrimSpace(opts.sockPath) == "")
	openPath := strings.TrimSpace(opts.openPath)
	refLower := strings.ToLower(strings.TrimSpace(opts.ref))
	hasAltRef := openPath == "" && refLower != "" && refLower != "f16" && refLower != "ref3_f16"

	// Skip redundant default F-16 meshing/physics when immediately loading a specific
	// project (-open), alternate reference aircraft (-ref), or the Start Screen (-start).
	ctrl, err := uiapp.NewControllerWithOptions(w.Invalidate, uiapp.ControllerOptions{
		SkipDefaultBuild: openPath != "" || hasAltRef || openStartScreen,
		AsyncEvoInit:     true,
		CustomGPUName:    opts.gpuName,
		CustomGPUVRAMGB:  opts.gpuVRAMGB,
	})
	if err != nil {
		return err
	}
	defer ctrl.CancelBackgroundRefresh()

	// Join the zero-daemon live cross-app mesh (silently hosts embedded broker if
	// Aperture is the first Nullpunkt app open; auto-discovers sibling app menus
	// and streams real-time .np-board / controller updates).
	liveMesh, meshErr := busbridge.JoinLiveMesh(context.Background(), busbridge.LiveMeshOptions{
		Version: "1.0.0",
	})
	if meshErr != nil {
		log.Printf("[appmesh] warning: live cross-app mesh unavailable: %v", meshErr)
	} else {
		defer func() {
			_ = liveMesh.Close()
		}()
		ctrl.AttachLiveMesh(liveMesh)
		liveMesh.SetMenusLiveHandler(func(menus []appmesh.ResolvedMenu) {
			ctrl.LogConsole("MESH", "Cross-app menu registry updated (%d sibling actions)", len(menus))
			w.Invalidate()
		})
		liveMesh.SetBoardLiveHandler(func(bp mechatronics.BoardPackage) {
			if err := ctrl.ApplySyncedBoard(bp, "trace-live"); err != nil {
				ctrl.LogConsole("MESH", "Rejected invalid live .np-board %q: %v", bp.ID, err)
			}
			w.Invalidate()
		})
		liveMesh.SetHarnessLiveHandler(func(payload busbridge.AirframeHarnessPayload) {
			if err := ctrl.ApplySyncedHarness(payload, "trace-live"); err != nil {
				ctrl.LogConsole("MESH", "Rejected invalid live 3D harness %q: %v", payload.SystemID, err)
			}
			w.Invalidate()
		})
		liveMesh.SetHILTelemetryHandler(func(pkt busbridge.HILTelemetryPayload) {
			ctrl.ApplyLiveHILCommand(pkt)
			w.Invalidate()
		})
		liveMesh.SetActionHandler(func(inv appmesh.ActionInvocation) (appmesh.ActionResult, error) {
			ctrl.LogConsole("MESH", "Cross-app action %q from %s (target=%s)", inv.Action, inv.FromApp, inv.TargetID)
			switch inv.Action {
			case "run_iron_bird":
				if inv.TargetID != "" {
					if bp, ok := liveMesh.LatestBoard(inv.TargetID); ok {
						if err := ctrl.ApplySyncedBoard(bp, "trace-live"); err != nil {
							ctrl.LogConsole("MESH", "Invalid board %q on run_iron_bird: %v", inv.TargetID, err)
						}
					}
				}
				ctrl.RequestIronBirdFocusAndRun()
			case "open_airframe":
				ctrl.SetWorkspace(uiapp.WorkspaceModel)
				ctrl.SetActiveDocTab(0)
				ctrl.MarkDirty(uiapp.DirtyLayout)
			default:
				ctrl.MarkDirty(uiapp.DirtyLayout)
			}
			w.Invalidate()
			return appmesh.ActionResult{
				OK:      true,
				Focused: true,
				Message: "Aperture focused for " + inv.Action,
			}, nil
		})
	}
	defer ctrl.WipeSecretsOnShutdown()

	// Load modular JSON AppManifest (embedded defaults + optional user override)
	appManifest, err := manifest.Load(opts.schemaPath)
	if err != nil {
		log.Printf("warning: manifest override failed (%v), falling back to embedded defaults", err)
		appManifest, err = manifest.LoadDefault()
		if err != nil {
			return fmt.Errorf("load default app manifest: %w", err)
		}
	}

	discordEnabled := !opts.noDiscordRPC && !uiapp.DiscordRPCDisabledByEnv()
	ctrl.ConfigureRuntime(appManifest, discordEnabled)
	ctrl.SyncDiscordPresence()
	defer ctrl.CloseDiscordRPC()

	startScreen := panels.NewStartScreen("")
	// Launch Start Screen when invoked bare (no explicit -ref/-open and no -ipc-socket) or with -start=true.
	if openStartScreen {
		ctrl.SetStartScreenOpen(true)
	}

	// Load legacy property-grid schema for existing inspector panels.
	uiSchema, err := schema.LoadDefault()
	if err != nil {
		return fmt.Errorf("load default ui schema: %w", err)
	}
	// Default to Viewport-First 3D modeling layout (80%+ full-canvas viewport):
	// collapsible Left Explorer & Bottom Utility Dock start closed while Right Inspector is open.
	ctrl.ShowLeftDock = false
	ctrl.ShowBottomDock = false
	ctrl.ShowRightDock = true
	ctrl.LogConsole("UI", "Loaded manifest (%s)", appManifest.SourceLabel())

	// Minecraft-style decoupled client-server bootstrap
	srvCtx, srvCancel := context.WithCancel(context.Background())
	defer srvCancel()
	if strings.TrimSpace(opts.serverURL) == "" {
		intSrv, err := server.StartIntegrated(srvCtx)
		if err != nil {
			log.Printf("warning: integrated server failed: %v", err)
		} else {
			defer intSrv.Close()
			ctrl.ServerClient = intSrv.NewIntegratedClient()
			ctrl.ServerLabel = "Local"
			ctrl.OnlineUsers = 1
		}
	} else {
		client := server.NewClient(strings.TrimSpace(opts.serverURL))
		if opts.token != "" {
			client.SetToken(opts.token)
		} else if opts.user != "" {
			parts := strings.SplitN(opts.user, ":", 2)
			pass := ""
			if len(parts) == 2 {
				pass = parts[1]
			}
			if _, err := client.Login(srvCtx, parts[0], pass); err != nil {
				log.Printf("warning: remote server login failed: %v", err)
			}
		}
		ctrl.ServerClient = client
		ctrl.ServerLabel = strings.TrimSpace(opts.serverURL)
		ctrl.OnlineUsers = 1
		if projs, err := client.ListProjects(srvCtx); err == nil && len(projs) > 0 {
			if pres, err := client.GetPresence(srvCtx, projs[0].ID); err == nil && len(pres) > 0 {
				ctrl.OnlineUsers = len(pres)
			}
		}
		defer client.Close()
	}

	// Apply initial shading flags before loading the target aircraft so the first
	// RefreshLivePhysics/RebuildScene renders directly in the requested shading mode.
	nonDefaultShading := false
	switch strings.ToLower(strings.TrimSpace(opts.shading)) {
	case "wire", "hlr", "wireframe":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingWireframeHLR
		nonDefaultShading = true
	case "cp", "colormap":
		ctrl.ShowRCSOverlay = false
		ctrl.Colormap = "coolwarm"
		ctrl.Shading = swrast.ShadingColormap
		nonDefaultShading = true
	case "rcs":
		ctrl.ShowRCSOverlay = true
		ctrl.Colormap = "turbo"
		ctrl.Shading = swrast.ShadingColormap
		nonDefaultShading = true
	case "xray", "x-ray", "cutaway":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingXRay
		nonDefaultShading = true
	case "pathtrace", "raytrace", "rt":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingPathTrace
		nonDefaultShading = true
	default:
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingMatte
	}

	builtCustomTarget := false
	if openPath != "" {
		if err := ctrl.OpenLocalProject(openPath, ""); err != nil {
			if errors.Is(err, storage.ErrVaultLocked) {
				ctrl.SetStartScreenOpen(true)
				startScreen.SelectUnlockTarget(uiapp.LocalProjectEntry{
					Name:      strings.TrimSuffix(filepath.Base(openPath), filepath.Ext(openPath)),
					Path:      openPath,
					Encrypted: true,
				}, "")
			} else {
				log.Printf("warning: failed opening -open=%s: %v", openPath, err)
			}
		} else {
			ctrl.SetStartScreenOpen(false)
			builtCustomTarget = true
		}
	} else if hasAltRef {
		if err := ctrl.LoadReferenceAircraft(refLower); err != nil {
			log.Printf("warning: failed loading --ref=%s: %v", opts.ref, err)
		} else {
			builtCustomTarget = true
		}
	}
	// If a custom target failed to load and we are entering the workbench directly,
	// materialize the fallback F-16 scene once.
	if !ctrl.IsStartScreenOpen() && ctrl.Scene() == nil {
		ctrl.RefreshLivePhysics(context.Background())
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.FitBBox(sc.Primary.BBox)
		}
		builtCustomTarget = true
	}
	if nonDefaultShading && !builtCustomTarget && ctrl.Scene() != nil {
		ctrl.RebuildScene()
	}
	applyInitialMode(ctrl, opts.mode)

	ctrl.SetAllowHumanMCP(opts.allowHumanMCP)
	ipcSrv, err := ipc.Start(ctrl, opts.sockPath)
	if err != nil {
		if opts.sockExplicit {
			return fmt.Errorf(
				"ipc server failed on explicit -ipc-socket=%q: %w (create a 0700 user-owned dir, e.g. /tmp/aperture-$USER/ide.sock)",
				opts.sockPath,
				err,
			)
		}
		log.Printf("warning: IPC server disabled: %v", err)
	} else {
		ctrl.IPCSocketPath = ipcSrv.SocketPath()
		defer ipcSrv.Close()
	}

	th := theme.New()
	if strings.EqualFold(strings.TrimSpace(opts.themeName), "light") && th.Dark {
		th.ToggleTheme()
	}
	registry := panels.NewRegistry(ctrl)
	panels.SetRegistrySchema(registry, uiSchema)
	if ipcSrv != nil {
		if vp, ok := registry["viewport"].(*panels.ViewportPanel); ok {
			ipcSrv.SetViewport(vp)
		}
	}

	layoutCache := map[string]*dock.WorkspaceLayout{
		"cad_viewport_only": dock.DefaultLayout("cad_viewport_only"),
		"aero":              dock.DefaultLayout("aero"),
		"prop":              dock.DefaultLayout("prop"),
		"struct_only":       dock.DefaultLayout("struct_only"),
		"stealth_radar":     dock.DefaultLayout("stealth_radar"),
		"flight_fbw": {
			Mode: "flight_fbw",
			Root: &dock.Node{
				ID: "root", IsSplit: true, Axis: dock.AxisVertical, Ratio: 0.58,
				First: &dock.Node{
					ID: "top", IsSplit: true, Axis: dock.AxisHorizontal, Ratio: 0.50,
					First:  &dock.Node{ID: "pfd", Tabs: []dock.PanelID{"flight_pfd", "cockpit_systems", "fcs_graph", "ironbird_studio"}},
					Second: &dock.Node{ID: "vp", Tabs: []dock.PanelID{"viewport"}},
				},
				Second: &dock.Node{ID: "bottom", Tabs: []dock.PanelID{"flight_telemetry", "flight_splane"}},
			},
		},
		"evo":               dock.DefaultLayout("evo"),
		"blueprint":         dock.DefaultLayout("blueprint"),
		"export_plm":        dock.DefaultLayout("export_plm"),
	}
	// Responsive vertical-stack layouts for narrow tiled center panes (< 680dp)
	narrowLayoutCache := map[string]*dock.WorkspaceLayout{
		"cad_viewport_only": dock.DefaultLayout("cad_viewport_only"),
		"aero": {
			Mode: "aero_narrow",
			Root: &dock.Node{
				ID: "root", IsSplit: true, Axis: dock.AxisVertical, Ratio: 0.48,
				First:  &dock.Node{ID: "top", Tabs: []dock.PanelID{"aero_deck"}},
				Second: &dock.Node{ID: "bot", Tabs: []dock.PanelID{"aero_polars"}},
			},
		},
		"prop": {
			Mode: "prop_narrow",
			Root: &dock.Node{ID: "prop", Tabs: []dock.PanelID{"prop_schematic"}},
		},
		"struct_only": {
			Mode: "struct_narrow",
			Root: &dock.Node{ID: "struct", Tabs: []dock.PanelID{"struct_vn"}},
		},
		"stealth_radar": {
			Mode: "stealth_narrow",
			Root: &dock.Node{
				ID: "root", IsSplit: true, Axis: dock.AxisVertical, Ratio: 0.48,
				First:  &dock.Node{ID: "rcs_polar", Tabs: []dock.PanelID{"radar_rcs_polar"}},
				Second: &dock.Node{ID: "bvr_audit", Tabs: []dock.PanelID{"radar_bvr_audit"}},
			},
		},
		"flight_fbw": {
			Mode: "flight_narrow",
			Root: &dock.Node{
				ID: "root", IsSplit: true, Axis: dock.AxisVertical, Ratio: 0.56,
				First:  &dock.Node{ID: "pfd", Tabs: []dock.PanelID{"flight_pfd", "cockpit_systems", "fcs_graph", "ironbird_studio"}},
				Second: &dock.Node{ID: "bot", Tabs: []dock.PanelID{"flight_telemetry", "flight_splane"}},
			},
		},
		"evo": {
			Mode: "evo_narrow",
			Root: &dock.Node{ID: "evo", Tabs: []dock.PanelID{"evo_studio"}},
		},
		"blueprint": {
			Mode: "blueprint_narrow",
			Root: &dock.Node{
				ID: "root", IsSplit: true, Axis: dock.AxisVertical, Ratio: 0.62,
				First:  &dock.Node{ID: "sheet", Tabs: []dock.PanelID{"blueprint_sheet"}},
				Second: &dock.Node{ID: "dfm", Tabs: []dock.PanelID{"blueprint_dfm"}},
			},
		},
		"export_plm": {
			Mode: "plm_narrow",
			Root: &dock.Node{ID: "plm", Tabs: []dock.PanelID{"plm_requirements"}},
		},
	}

	// Pre-decode embedded 64x64 Aperture monochrome icon
	var appIconOp paint.ImageOp
	var appIconSize image.Point
	if img := assets.AppIconImage(); img != nil {
		appIconOp = paint.NewImageOp(img)
		appIconSize = img.Bounds().Size()
	}

	// Interactive widget state keyed cleanly by string/index
	openMenuIdx := -1
	aircraftPickerOpen := false
	menuClicks := make([]widget.Clickable, 0)
	menuAnchorX := make([]int, 0)
	cmdClicks := make(map[string]*widget.Clickable)
	docTabClicks := make([]widget.Clickable, 0)
	var backdropClk widget.Clickable
	var boardImportOpen bool
	var boardImportPathEd widget.Editor
	boardImportPathEd.SingleLine = true
	boardImportPathEd.Submit = true
	var boardImportErr string
	var boardImportApplyClk widget.Clickable
	var boardImportCancelClk widget.Clickable
	var boardImportBackdropClk widget.Clickable
	var bpModalOpen bool
	var bpPathEd widget.Editor
	bpPathEd.SingleLine = true
	bpPathEd.Submit = true
	var bpModalErr string
	var bpApplyClk widget.Clickable
	var bpCancelClk widget.Clickable
	var bpBackdropClk widget.Clickable
	var ops op.Ops
	var frameID uint64
	var lastFrameAt time.Time
	var smoothedFPS float64

	getClick := func(id string) *widget.Clickable {
		c, ok := cmdClicks[id]
		if !ok {
			c = &widget.Clickable{}
			cmdClicks[id] = c
		}
		return c
	}

	aircraftOptions := []struct {
		id    string
		label string
		cmdID string
	}{
		{"blank", "+ New Blank Aircraft", "new_blank"},
		{"arrow-x1", "The Arrow (Arrow-X1)", "load_arrow_x1"},
		{"5thgen", "5th-Gen Stealth Fighter", "load_5thgen"},
		{"ref3_f16", "F-16 Supersonic Fighter", "load_f16"},
		{"ref2_b747", "Boeing 747 Airliner", "load_b747"},
		{"ref1_c172", "Cessna 172 Trainer", "load_c172"},
		{"ref4_hale", "HALE UAV", "load_hale"},
	}

	setDocTabByID := func(id string) {
		normID := strings.ToLower(strings.TrimSpace(id))
		switch normID {
		case "fly":
			normID = "flight"
		case "blueprint":
			normID = "blueprints"
		}
		for i, tab := range appManifest.Workspaces {
			if tab.ID == normID {
				ctrl.ActiveDocTab = i
				break
			}
		}
		ctrl.SetActiveWorkspaceTab(normID)
		switch normID {
		case "3d":
			ctrl.SetWorkspace(uiapp.WorkspaceModel)
		case "aero":
			ctrl.SetAnalyzeSubTab(0)
		case "prop":
			ctrl.SetAnalyzeSubTab(1)
		case "struct":
			ctrl.SetAnalyzeSubTab(2)
		case "stealth":
			ctrl.SetAnalyzeSubTab(3)
		case "flight":
			ctrl.SetWorkspace(uiapp.WorkspaceFly)
		case "optimize":
			ctrl.SetWorkspace(uiapp.WorkspaceOptimize)
		case "blueprints":
			ctrl.SetExportSubTab(0)
		case "plm":
			ctrl.SetExportSubTab(2)
		}
		ctrl.MarkDirty(uiapp.DirtyLayout)
	}

	isCommandChecked := func(cmdID string) bool {
		switch cmdID {
		case "theme_dark":
			return th.Dark
		case "theme_light":
			return !th.Dark
		case "units_si":
			return th.Units == units.SystemSI
		case "units_aviation":
			return th.Units == units.SystemAviation
		case "units_imperial":
			return th.Units == units.SystemImperial
		case "shade_solid":
			return ctrl.Shading == swrast.ShadingMatte && !ctrl.ShowRCSOverlay
		case "shade_wire":
			return ctrl.Shading == swrast.ShadingWireframeHLR
		case "shade_cp":
			return ctrl.Shading == swrast.ShadingColormap && !ctrl.ShowRCSOverlay
		case "shade_rcs":
			return ctrl.Shading == swrast.ShadingColormap && ctrl.ShowRCSOverlay
		case "shade_xray":
			return ctrl.Shading == swrast.ShadingXRay
		case "toggle_slice":
			return ctrl.SliceActive
		case "toggle_mach":
			return ctrl.ShowMachCone
		case "workspace_standard":
			return !ctrl.IsExpertWorkspace()
		case "workspace_expert":
			return ctrl.IsExpertWorkspace()
		case "toggle_discord_rpc":
			return ctrl.DiscordRPCEnabled()
		case "toggle_local_frame":
			return ctrl.Viewport.LocalFrame
		case "toggle_attach_snap":
			return ctrl.Viewport.AttachSnapNodes
		case "toggle_left_dock":
			return ctrl.ShowLeftDock
		case "toggle_loop_editor":
			return ctrl.ShowLoopEditor
		case "toggle_bottom_dock":
			exp, _ := ctrl.BottomDrawerState()
			return exp
		case "toggle_right_dock":
			return ctrl.ShowRightDock
		case "load_arrow_x1":
			return ctrl.ActiveRefID == "arrow-x1"
		case "load_5thgen":
			return ctrl.ActiveRefID == "5thgen"
		case "load_f16":
			return ctrl.ActiveRefID == "ref3_f16"
		case "load_b747":
			return ctrl.ActiveRefID == "ref2_b747"
		case "load_c172":
			return ctrl.ActiveRefID == "ref1_c172"
		case "load_hale":
			return ctrl.ActiveRefID == "ref4_hale"
		case "view_3d":
			return ctrl.ActiveDocTab == 0
		case "view_aero":
			return ctrl.ActiveDocTab == 1
		case "view_prop":
			return ctrl.ActiveDocTab == 2
		case "view_struct":
			return ctrl.ActiveDocTab == 3
		case "view_stealth":
			return ctrl.ActiveDocTab == 4
		case "view_fly":
			return ctrl.ActiveDocTab == 5
		case "view_optimize":
			return ctrl.ActiveDocTab == 6
		case "view_blueprint":
			return ctrl.ActiveDocTab == 7
		case "view_plm":
			return ctrl.ActiveDocTab == 8
		}
		return false
	}

	dispatchCommand := func(cmdID string) {
		if strings.HasPrefix(cmdID, "appmesh:") {
			openMenuIdx = -1
			aircraftPickerOpen = false
			targetMenuID := strings.TrimPrefix(cmdID, "appmesh:")
			if liveMesh == nil {
				ctrl.LogConsole("MESH", "Live cross-app mesh unavailable")
				return
			}
			if targetMenuID == "refresh" {
				go func() {
					menus := liveMesh.ForeignMenus("")
					ctrl.LogConsole("MESH", "Refreshed sibling apps (%d menu items)", len(menus))
					w.Invalidate()
				}()
				return
			}
			targetBoardID := ctrl.SyncedBoardSnapshot().Mounted.Board.ID
			if strings.TrimSpace(targetBoardID) == "" {
				targetBoardID = "fc_primary_01"
			}
			ctrl.InvokeForeignApp(targetMenuID, "np-board", targetBoardID)
			return
		}
		switch cmdID {
		case "import_np_board":
			boardImportOpen = true
			boardImportErr = ""
			ctrl.SetTextInputFocused(true)
			ctrl.MarkDirty(uiapp.DirtyLayout)
			openMenuIdx = -1
			aircraftPickerOpen = false
			return
		case "open_aircraft_picker":
			aircraftPickerOpen = !aircraftPickerOpen
			openMenuIdx = -1
			return
		case "start_screen":
			startScreen.RefreshProjects()
			ctrl.SetStartScreenOpen(true)
			ctrl.MarkDirty(uiapp.DirtyLayout)
		case "save_project":
			go func() {
				dest, err := ctrl.SaveActiveProject(context.Background())
				if err != nil {
					ctrl.LogConsole("FILE", "Save project failed: %v", err)
				} else {
					ctrl.LogConsole("FILE", "Saved project to %s", dest)
				}
				ctrl.MarkDirty(uiapp.DirtyLayout)
			}()
		case "lock_vault_password":
			ctrl.SetLockModalOpen(true)
			ctrl.MarkDirty(uiapp.DirtyLayout)
		case "lock_and_return_start":
			startScreen.ClearPasswordEditors()
			ctrl.LockVaultAndReturnToStart()
			startScreen.RefreshProjects()
		case "new_blank":
			_ = ctrl.LoadReferenceAircraft("blank")
			ctrl.LogConsole("FILE", "Created new blank aircraft")
		case "load_arrow_x1":
			_ = ctrl.LoadWorkstationPreset("arrow-x1")
			ctrl.LogConsole("FILE", "Loaded The Arrow (Arrow-X1)")
		case "load_nara_x1":
			_ = ctrl.LoadWorkstationPreset("nara-x1")
			ctrl.LogConsole("FILE", "Loaded Nara-X1")
		case "load_daphne_02":
			_ = ctrl.LoadWorkstationPreset("daphne-02")
			ctrl.LogConsole("FILE", "Loaded Daphne-02")
		case "load_5thgen":
			_ = ctrl.LoadReferenceAircraft("5thgen")
			ctrl.LogConsole("FILE", "Loaded 5th-Gen Stealth Fighter")
		case "load_f16":
			_ = ctrl.LoadReferenceAircraft("ref3_f16")
			ctrl.LogConsole("FILE", "Loaded F-16 Supersonic Fighter")
		case "load_b747":
			_ = ctrl.LoadReferenceAircraft("ref2_b747")
			ctrl.LogConsole("FILE", "Loaded Boeing 747 Airliner")
		case "load_c172":
			_ = ctrl.LoadReferenceAircraft("ref1_c172")
			ctrl.LogConsole("FILE", "Loaded Cessna 172 Trainer")
		case "load_hale":
			_ = ctrl.LoadReferenceAircraft("ref4_hale")
			ctrl.LogConsole("FILE", "Loaded HALE UAV")
		case "export_tdp":
			if path, err := ctrl.ExportTDPToTemp(); err != nil {
				ctrl.LogConsole("TDP", "Export failed: %v", err)
			} else {
				ctrl.LogConsole("TDP", "Exported TDP package to %s", path)
			}
		case "export_pdf", "export_step", "export_iges", "export_gltf", "export_3mf", "export_stl":
			fmtID := strings.TrimPrefix(cmdID, "export_")
			if path, err := ctrl.ExportFormatToTemp(fmtID); err != nil {
				ctrl.LogConsole("EXPORT", "Export %s failed: %v", strings.ToUpper(fmtID), err)
			} else {
				ctrl.LogConsole("EXPORT", "Exported %s to %s", strings.ToUpper(fmtID), path)
			}
		case "ws_cockpit_live":
			setDocTabByID("flight")
			ctrl.RequestFocusPanel("cockpit_systems")
		case "view_quad":
			ctrl.QuadView = !ctrl.QuadView
			ctrl.MarkDirty(uiapp.DirtyCamera | uiapp.DirtyLayout)
			ctrl.LogConsole("VIEW", "Quad CAD 4-View: %v", ctrl.QuadView)
		case "cockpit_quickstart":
			_ = ctrl.VehicleQuickStart()
		case "cockpit_cold_dark":
			_ = ctrl.VehicleColdAndDark()
		case "mat_search":
			setDocTabByID("struct")
			ctrl.LogConsole("MAT", "Opened 326-material aerospace database in Structures workbench")
		case "tool_select":
			ctrl.SetRailTool("select")
		case "tool_move":
			ctrl.SetRailTool("move")
		case "tool_scale":
			ctrl.SetRailTool("scale")
		case "tool_rotate":
			ctrl.SetRailTool("rotate")
		case "tool_measure":
			ctrl.SetRailTool("measure")
		case "tool_section":
			ctrl.SetRailTool("section")
		case "tool_comment":
			ctrl.SetRailTool("comment")
		case "tool_checks":
			ctrl.SetRailTool("checks")
		case "tool_fly":
			ctrl.SetRailTool("fly")
		case "cmd_palette":
			ctrl.SetRailTool("search")
		case "shade_edges":
			ctrl.ViewportShading = gpuvk.ShadingPBRWithEdges
			ctrl.Shading = swrast.ShadingMatte
			ctrl.ShowRCSOverlay = false
			ctrl.RebuildScene()
		case "shade_rt":
			ctrl.ShowRCSOverlay = false
			ctrl.Shading = swrast.ShadingPathTrace
			ctrl.RebuildScene()
		case "ai_copilot":
			ctrl.OpenBottomDrawerTab(uiapp.DrawerTabCopilot)
			ctrl.LogConsole("AI", "Triggered 5-Model Airframe Copilot evaluation")
		case "ai_bug_scan":
			ctrl.OpenBottomDrawerTab(uiapp.DrawerTabProblems)
		case "trace_edit_pcb":
			boardID := ctrl.SyncedBoardSnapshot().Mounted.Board.ID
			if strings.TrimSpace(boardID) == "" {
				boardID = "fc_primary_01"
			}
			ctrl.InvokeForeignApp("trace:edit_pcb", "np-board", boardID)
		case "undo":
			if err := ctrl.Undo(); err == nil {
				ctrl.LogConsole("EDIT", "Undo applied")
			}
		case "redo":
			if err := ctrl.Redo(); err == nil {
				ctrl.LogConsole("EDIT", "Redo applied")
			}
		case "delete_selected":
			if ctrl.SelectedHardwareID != "" {
				id := ctrl.SelectedHardwareID
				if ctrl.RemoveHardware(id) {
					ctrl.SelectedHardwareID = ""
					ctrl.LogConsole("EDIT", "Deleted hardware %s", id)
				}
			} else if ctrl.SelectedComp > 0 {
				ctrl.DeleteSelectedComponent()
			}
		case "auto_repair_dfm":
			if err := ctrl.AutoRepairDFM(); err != nil {
				ctrl.LogConsole("DFM", "Auto-Repair error: %v", err)
			} else {
				ctrl.LogConsole("DFM", "Auto-Repair completed")
			}
		case "theme_dark":
			if !th.Dark {
				th.ToggleTheme()
				ctrl.MarkDirty(uiapp.DirtyTheme | uiapp.DirtyCamera)
			}
		case "theme_light":
			if th.Dark {
				th.ToggleTheme()
				ctrl.MarkDirty(uiapp.DirtyTheme | uiapp.DirtyCamera)
			}
		case "units_si":
			th.Units = units.SystemSI
			ctrl.MarkDirty(uiapp.DirtyTheme)
		case "units_aviation":
			th.Units = units.SystemAviation
			ctrl.MarkDirty(uiapp.DirtyTheme)
		case "units_imperial":
			th.Units = units.SystemImperial
			ctrl.MarkDirty(uiapp.DirtyTheme)
		case "reload_schema":
			if nextM, err := manifest.Load(opts.schemaPath); err != nil {
				ctrl.LogConsole("UI", "Manifest reload failed: %v", err)
			} else {
				appManifest = nextM
				ctrl.ConfigureRuntime(appManifest, ctrl.DiscordRPCEnabled())
				ctrl.LogConsole("UI", "Reloaded manifest (%s)", appManifest.SourceLabel())
			}
		case "workspace_standard":
			ctrl.SetWorkspaceMode(uiapp.WorkspaceStandard)
		case "workspace_expert":
			ctrl.SetWorkspaceMode(uiapp.WorkspaceExpert)
		case "toggle_discord_rpc":
			next := !ctrl.DiscordRPCEnabled()
			ctrl.SetDiscordRPCEnabled(next)
			if next {
				ctrl.LogConsole("RPC", "Discord Rich Presence enabled")
			} else {
				ctrl.LogConsole("RPC", "Discord Rich Presence disabled")
			}
		case "toggle_local_frame":
			ctrl.Viewport.LocalFrame = !ctrl.Viewport.LocalFrame
			ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
		case "cycle_angle_snap":
			ctrl.CycleAngleSnapDeg()
		case "toggle_attach_snap":
			ctrl.Viewport.AttachSnapNodes = !ctrl.Viewport.AttachSnapNodes
			ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
		case "import_blueprint_plane":
			bpModalOpen = true
			bpModalErr = ""
			ctrl.SetTextInputFocused(true)
		case "toggle_left_dock":
			ctrl.ShowLeftDock = !ctrl.ShowLeftDock
			if ctrl.ShowLeftDock {
				ctrl.ShowLoopEditor = false
				ctrl.RebuildScene()
			}
			ctrl.MarkDirty(uiapp.DirtyLayout)
		case "toggle_loop_editor":
			ctrl.ToggleLoopEditor()
		case "toggle_bottom_dock":
			exp, _ := ctrl.BottomDrawerState()
			ctrl.SetBottomDrawerExpanded(!exp)
		case "toggle_right_dock":
			ctrl.ShowRightDock = !ctrl.ShowRightDock
			ctrl.MarkDirty(uiapp.DirtyLayout)
		case "toggle_theme":
			th.ToggleTheme()
			ctrl.MarkDirty(uiapp.DirtyTheme | uiapp.DirtyCamera)
		case "add_wing":
			ctrl.AddWingPrimitive("main_wing", "Wing", 4.2, 2.4, 1.0, 0.35, 0.05, true, math3d.Vec3{X: 6.0, Y: 0.6, Z: 0.0})
		case "add_delta_wing":
			ctrl.AddWingPrimitive("main_wing", "Delta Wing", 4.6, 5.8, 0.6, 0.91, 0.0, true, math3d.Vec3{X: 4.5, Y: 0.55, Z: 0.0})
		case "add_hstab":
			ctrl.AddWingPrimitive("hstab", "Stabilator", 2.2, 1.9, 0.7, 0.58, -0.04, true, math3d.Vec3{X: 11.4, Y: 0.5, Z: -0.05})
		case "add_tail":
			ctrl.AddWingPrimitive("vstab", "Vertical Tail", 2.4, 2.0, 0.7, 0.60, math.Pi/2, false, math3d.Vec3{X: 11.2, Y: 0.0, Z: 0.55})
		case "add_vtail":
			ctrl.AddWingPrimitive("vtail", "Twin V-Tail", 2.4, 1.9, 0.65, 0.62, 0.61, true, math3d.Vec3{X: 11.3, Y: 0.55, Z: 0.35})
		case "add_canard":
			ctrl.AddWingPrimitive("canard", "Canard", 1.8, 1.4, 0.45, 0.55, 0.05, true, math3d.Vec3{X: 2.8, Y: 0.55, Z: 0.15})
		case "add_fuselage":
			ctrl.AddFuselagePrimitive()
		case "add_canopy":
			ctrl.AddCanopyPrimitive()
		case "view_3d":
			setDocTabByID("3d")
		case "view_aero":
			setDocTabByID("aero")
		case "view_prop":
			setDocTabByID("prop")
		case "view_struct":
			setDocTabByID("struct")
		case "view_stealth":
			setDocTabByID("stealth")
		case "view_fly":
			setDocTabByID("fly")
		case "view_optimize":
			setDocTabByID("optimize")
		case "view_blueprint":
			setDocTabByID("blueprint")
		case "view_plm":
			setDocTabByID("plm")
		case "shade_solid":
			ctrl.ShowRCSOverlay = false
			ctrl.Shading = swrast.ShadingMatte
			ctrl.RebuildScene()
		case "shade_wire":
			ctrl.ShowRCSOverlay = false
			ctrl.Shading = swrast.ShadingWireframeHLR
			ctrl.RebuildScene()
		case "shade_cp":
			ctrl.ShowRCSOverlay = false
			ctrl.Colormap = "coolwarm"
			ctrl.Shading = swrast.ShadingColormap
			ctrl.RebuildScene()
		case "shade_rcs":
			ctrl.ShowRCSOverlay = true
			ctrl.Colormap = "turbo"
			ctrl.Shading = swrast.ShadingColormap
			ctrl.RebuildScene()
		case "shade_xray":
			ctrl.ShowRCSOverlay = false
			ctrl.Shading = swrast.ShadingXRay
			ctrl.RebuildScene()
		case "cam_iso":
			ctrl.Camera.Snap(camera.PresetIso)
			ctrl.MarkDirty(uiapp.DirtyCamera)
		case "cam_top":
			ctrl.Camera.Snap(camera.PresetTop)
			ctrl.MarkDirty(uiapp.DirtyCamera)
		case "cam_front":
			ctrl.Camera.Snap(camera.PresetFront)
			ctrl.MarkDirty(uiapp.DirtyCamera)
		case "cam_side":
			ctrl.Camera.Snap(camera.PresetRight)
			ctrl.MarkDirty(uiapp.DirtyCamera)
		case "cam_fit":
			if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
				ctrl.Camera.FitBBox(sc.Primary.BBox)
				ctrl.MarkDirty(uiapp.DirtyCamera)
			}
		case "toggle_slice":
			ctrl.SliceActive = !ctrl.SliceActive
			if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
				ctrl.SliceX = float32((sc.Primary.BBox.Min.X + sc.Primary.BBox.Max.X) * 0.5)
			}
			ctrl.MarkDirty(uiapp.DirtyCamera)
		case "toggle_mach":
			ctrl.ShowMachCone = !ctrl.ShowMachCone
			ctrl.RebuildScene()
		case "solve_now":
			ctrl.RefreshLivePhysics(context.Background())
			ctrl.LogConsole("SOLVER", "Refreshed Aero/Prop/Struct/Flight/RCS physics")
		case "sim_pitch_doublet":
			ctrl.TriggerFlightManeuver("Pitch Doublet")
			ctrl.LogConsole("SIM", "Executed 6-DOF Pitch Doublet maneuver")
		case "sim_reset_trim":
			ctrl.ResetFlightTrim()
			ctrl.LogConsole("SIM", "Reset 6-DOF flight trim")
		case "mcp_propose_sweep":
			if prop, err := ctrl.CreateSweepOptProposal(); err != nil {
				ctrl.LogConsole("MCP", "Sweep proposal failed: %v", err)
			} else if prop != nil {
				ctrl.LogConsole("MCP", "Staged AI ghost proposal %s", prop.ID)
			}
		case "help_diagnostics":
			snap := ctrl.Store.Snapshot()
			ctrl.LogConsole("DIAG", "Model=%s Rev=%s Fus=%d Wings=%d Manifest=%s",
				snap.Meta.Name, snap.Revision, len(snap.Geometry.Fuselages), len(snap.Geometry.Wings), appManifest.SourceLabel())
		}
		openMenuIdx = -1
		aircraftPickerOpen = false
	}

	// Register all manifest commands, rail tools, and exports on appkit.Runtime.Commands
	// so ToolRail, CommandPalette, ExportFormatBar, and top menus dispatch via CommandBus.
	if ctrl.Runtime != nil && ctrl.Runtime.Commands != nil {
		registerCmd := func(id string) {
			if id == "" {
				return
			}
			cid := id
			ctrl.Runtime.Commands.RegisterToggle(cid, func() {
				dispatchCommand(cid)
			}, func() bool {
				return isCommandChecked(cid)
			})
		}
		for _, c := range appManifest.Commands {
			registerCmd(c.ID)
		}
		for _, t := range appManifest.ToolRail {
			registerCmd(t.CommandID)
		}
		for _, ex := range appManifest.Exports {
			registerCmd(ex.CommandID)
		}
		for _, m := range appManifest.Menus {
			for _, it := range m.Items {
				registerCmd(it.CommandID)
			}
		}
	}

	// Workstation chrome panels (isolated retained-state widgets)
	featureTree := panels.NewFeatureTreePanel(ctrl)
	toolRail := panels.NewToolRail(ctrl)
	bottomDrawer := panels.NewBottomDrawer(ctrl)
	cmdPalette := panels.NewCommandPalette(ctrl, dispatchCommand)

	// Retained draggable dock widths (dp) and industrial DragSplitters.
	leftDockWidthDp := float32(240)
	rightDockWidthDp := float32(300)
	var leftDockSplitter components.DragSplitter
	var rightDockSplitter components.DragSplitter

	for {
		switch e := w.Event().(type) {
		case gioapp.DestroyEvent:
			ctrl.CloseDiscordRPC()
			return e.Err
		case gioapp.FrameEvent:
			start := time.Now()
			if !lastFrameAt.IsZero() {
				dt := start.Sub(lastFrameAt).Seconds()
				if dt > 1e-4 && dt < 0.6 {
					instFPS := 1.0 / dt
					if smoothedFPS <= 0 {
						smoothedFPS = instFPS
					} else {
						smoothedFPS = smoothedFPS*0.85 + instFPS*0.15
					}
				} else {
					smoothedFPS = 0
				}
			}
			lastFrameAt = start
			gtx := gioapp.NewContext(&ops, e)
			dirty := ctrl.ConsumeDirty()
			ctrl.SyncDiscordPresence()

			// Apply any IPC-requested theme or unit changes on the UI goroutine
			if ctrl.PendingTheme != "" {
				switch ctrl.PendingTheme {
				case "dark":
					if !th.Dark {
						th.ToggleTheme()
					}
				case "light":
					if th.Dark {
						th.ToggleTheme()
					}
				default:
					th.ToggleTheme()
				}
				ctrl.PendingTheme = ""
			}
			if ctrl.PendingUnits {
				th.CycleUnits()
				ctrl.PendingUnits = false
			}
			if focusID := ctrl.ConsumePendingFocusPanel(); focusID != "" {
				pid := dock.PanelID(focusID)
				focusPanelInLayout(layoutCache["flight_fbw"], pid)
				focusPanelInLayout(narrowLayoutCache["flight_fbw"], pid)
			}

			// Render Start Screen when active (bypasses 4-zone IDE workbench).
			if ctrl.IsStartScreenOpen() {
				startScreen.Layout(gtx, th, ctrl)
				frameID++
				ctrl.RecordMetrics(uiapp.FrameMetrics{
					FrameID:    frameID,
					TotalNs:    time.Since(start).Nanoseconds(),
					DirtyFlags: dirty,
				})
				e.Frame(gtx.Ops)
				continue
			}

			// Materialize the default F-16 scene lazily if the user dismissed the Start Screen
			// without opening a project or selecting a reference aircraft.
			if ctrl.Scene() == nil {
				ctrl.RefreshLivePhysics(context.Background())
				if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
					ctrl.Camera.FitBBox(sc.Primary.BBox)
				}
			}

			// Global keyboard shortcuts: when the Lock/Change Password modal is open,
			// bypass all IDE shortcuts except Escape so typing passphrases never triggers
			// Delete/Backspace/F/X/W/Ctrl+Z/Ctrl+S in the background workbench.
			if ctrl.IsLockModalOpen() {
				for {
					ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
					if !ok {
						break
					}
					if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
						startScreen.ClearPasswordEditors()
						ctrl.SetLockModalOpen(false)
						ctrl.MarkDirty(uiapp.DirtyLayout)
					}
				}
			} else if boardImportOpen || bpModalOpen {
				for {
					ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
					if !ok {
						break
					}
					if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
						boardImportOpen = false
						boardImportErr = ""
						bpModalOpen = false
						bpModalErr = ""
						ctrl.SetTextInputFocused(false)
						ctrl.MarkDirty(uiapp.DirtyLayout)
					}
				}
			} else if ctrl.IsCmdPaletteOpen() {
				// CommandPalette handles Escape, Up, Down, Enter while open.
			} else if ctrl.LiveFlyActive {
				const optFly = key.ModShift | key.ModCtrl | key.ModAlt
				for {
					ev, ok := gtx.Event(
						key.Filter{Name: "W", Optional: optFly},
						key.Filter{Name: "S", Optional: optFly},
						key.Filter{Name: "A", Optional: optFly},
						key.Filter{Name: "D", Optional: optFly},
						key.Filter{Name: "Q", Optional: optFly},
						key.Filter{Name: "E", Optional: optFly},
						key.Filter{Name: key.NameUpArrow, Optional: optFly},
						key.Filter{Name: key.NameDownArrow, Optional: optFly},
						key.Filter{Name: key.NameLeftArrow, Optional: optFly},
						key.Filter{Name: key.NameRightArrow, Optional: optFly},
						key.Filter{Name: key.NameShift, Optional: optFly},
						key.Filter{Name: key.NameCtrl, Optional: optFly},
						key.Filter{Name: "F", Optional: optFly},
						key.Filter{Name: "B", Optional: optFly},
						key.Filter{Name: "G", Optional: optFly},
						key.Filter{Name: "C", Optional: optFly},
						key.Filter{Name: "1", Optional: optFly},
						key.Filter{Name: "2", Optional: optFly},
						key.Filter{Name: "3", Optional: optFly},
						key.Filter{Name: "4", Optional: optFly},
						key.Filter{Name: "R", Optional: optFly},
						key.Filter{Name: key.NameEscape, Optional: optFly},
					)
					if !ok {
						break
					}
					if ke, ok := ev.(key.Event); ok {
						panels.HandleFlyKeyInput(ctrl, string(ke.Name), ke.State == key.Press)
					}
				}
			} else {
				for {
					ev, ok := gtx.Event(
						key.Filter{Name: "1", Required: key.ModShortcut},
						key.Filter{Name: "2", Required: key.ModShortcut},
						key.Filter{Name: "3", Required: key.ModShortcut},
						key.Filter{Name: "4", Required: key.ModShortcut},
						key.Filter{Name: "5", Required: key.ModShortcut},
						key.Filter{Name: "Z", Optional: key.ModShortcut},
						key.Filter{Name: "Y", Optional: key.ModShortcut},
						key.Filter{Name: "N", Required: key.ModShortcut},
						key.Filter{Name: "K", Required: key.ModShortcut},
						key.Filter{Name: "S", Optional: key.ModShortcut | key.ModShift},
						key.Filter{Name: "E", Optional: key.ModShortcut | key.ModShift},
						key.Filter{Name: "W", Optional: key.ModShift},
						key.Filter{Name: "A", Required: key.ModShift},
						key.Filter{Name: "D", Required: key.ModShift},
						key.Filter{Name: "Q", Required: key.ModShift},
						key.Filter{Name: "B"},
						key.Filter{Name: key.NameTab},
						key.Filter{Name: "G"},
						key.Filter{Name: "R"},
						key.Filter{Name: key.NameDeleteForward},
						key.Filter{Name: key.NameDeleteBackward},
						key.Filter{Name: "F"},
						key.Filter{Name: "X"},
						key.Filter{Name: key.NameUpArrow},
						key.Filter{Name: key.NameDownArrow},
						key.Filter{Name: key.NameF5},
						key.Filter{Name: key.NameEscape},
					)
					if !ok {
						break
					}
					if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
						switch ke.Name {
						case "1":
							dispatchCommand("view_3d")
						case "2":
							dispatchCommand("view_aero")
						case "3":
							dispatchCommand("view_fly")
						case "4":
							dispatchCommand("view_optimize")
						case "5":
							dispatchCommand("view_blueprint")
						case "Z":
							if ke.Modifiers.Contain(key.ModShortcut) {
								dispatchCommand("undo")
							} else if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								ctrl.CenterSelectedOnAxis(2)
							}
						case "Y":
							if ke.Modifiers.Contain(key.ModShortcut) {
								dispatchCommand("redo")
							} else if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								ctrl.CenterSelectedOnAxis(1)
							}
						case "N":
							dispatchCommand("new_blank")
						case "K":
							cmdPalette.Open()
						case "B":
							if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								ctrl.MirrorMode = !ctrl.MirrorMode
								ctrl.MarkDirty(uiapp.DirtyLayout)
								ctrl.LogConsole("CAD", "Symmetry (Mirror) = %v", ctrl.MirrorMode)
							}
						case key.NameTab:
							if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								m := ctrl.Store.Snapshot()
								if m != nil && ctrl.ActiveFuselageIndex(m) >= 0 {
									ctrl.SetLoopEditorOpen(!ctrl.ShowLoopEditor)
								}
							}
						case "S":
							if ke.Modifiers.Contain(key.ModShortcut) {
								dispatchCommand("save_project")
							} else if ke.Modifiers.Contain(key.ModShift) && !ctrl.IsTextInputFocused() {
								ctrl.StepSelectedRotation(1, -1)
							} else if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								ctrl.SetGizmoTool("scale")
							}
						case "E":
							if ke.Modifiers.Contain(key.ModShortcut) {
								dispatchCommand("export_tdp")
							} else if ke.Modifiers.Contain(key.ModShift) && !ctrl.IsTextInputFocused() {
								ctrl.StepSelectedRotation(0, +1)
							} else if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								if ctrl.ExtrudeSelected() {
									ctrl.LogConsole("CAD", "Extruded selected component")
								}
							}
						case "Q":
							if ke.Modifiers.Contain(key.ModShift) && !ctrl.IsTextInputFocused() {
								ctrl.StepSelectedRotation(0, -1)
							}
						case "A":
							if ke.Modifiers.Contain(key.ModShift) && !ctrl.IsTextInputFocused() {
								ctrl.StepSelectedRotation(2, -1)
							}
						case "D":
							if ke.Modifiers.Contain(key.ModShift) && !ctrl.IsTextInputFocused() {
								ctrl.StepSelectedRotation(2, +1)
							}
						case "G":
							if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								ctrl.SetGizmoTool("move")
							}
						case "R":
							if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								ctrl.SetGizmoTool("rotate")
							}
						case key.NameUpArrow:
							if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								ctrl.StepActiveStation(-1)
							}
						case key.NameDownArrow:
							if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								ctrl.StepActiveStation(+1)
							}
						case key.NameDeleteForward, key.NameDeleteBackward:
							dispatchCommand("delete_selected")
						case "F":
							if ke.Modifiers == 0 {
								dispatchCommand("cam_fit")
							}
						case "X":
							if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								if ctrl.SelectedComp > 0 || ctrl.SelectedHardwareID != "" {
									ctrl.CenterSelectedOnAxis(0)
								} else if ctrl.Shading == swrast.ShadingXRay {
									dispatchCommand("shade_solid")
								} else {
									dispatchCommand("shade_xray")
								}
							}
						case "W":
							if ke.Modifiers.Contain(key.ModShift) && !ctrl.IsTextInputFocused() {
								ctrl.StepSelectedRotation(1, +1)
							} else if ke.Modifiers == 0 && !ctrl.IsTextInputFocused() {
								if ctrl.Shading == swrast.ShadingWireframeHLR {
									dispatchCommand("shade_solid")
								} else {
									dispatchCommand("shade_wire")
								}
							}
						case key.NameF5:
							dispatchCommand("solve_now")
						case key.NameEscape:
							if openMenuIdx >= 0 || aircraftPickerOpen {
								openMenuIdx = -1
								aircraftPickerOpen = false
							} else if ctrl.SelectedComp != 0 || ctrl.SelectedHardwareID != "" {
								ctrl.SelectedComp = 0
								ctrl.SelectedHardwareID = ""
								ctrl.ActiveGizmoAxis = -1
								ctrl.RebuildScene()
							}
						}
					}
				}
			}

			// Ensure dynamic click slices match current manifest
			if len(menuClicks) != len(appManifest.Menus) {
				menuClicks = make([]widget.Clickable, len(appManifest.Menus))
				menuAnchorX = make([]int, len(appManifest.Menus))
			}
			if len(docTabClicks) != len(appManifest.Workspaces) {
				docTabClicks = make([]widget.Clickable, len(appManifest.Workspaces))
			}
			activeTab := ctrl.GetActiveDocTab()
			if activeTab < 0 || activeTab >= len(appManifest.Workspaces) {
				activeTab = 0
				ctrl.SetActiveDocTab(0)
			}
			if activeTab >= 0 && activeTab < len(appManifest.Workspaces) {
				ctrl.SetActiveWorkspaceTab(appManifest.Workspaces[activeTab].ID)
			}

			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

			winWidthDp := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
			loopW := 310
			if winWidthDp < 1280 {
				loopW = 280
			}
			leftW := leftDockWidthDp
			rightW := rightDockWidthDp
			if winWidthDp < 1100 {
				leftW = min(leftW, 228)
				rightW = min(rightW, 272)
			}
			aircraftPickerX := 0
			topMenus := resolveTopMenus(appManifest.Menus, ctrl, liveMesh)
			for len(menuClicks) < len(topMenus) {
				menuClicks = append(menuClicks, widget.Clickable{})
			}
			for len(menuAnchorX) < len(topMenus) {
				menuAnchorX = append(menuAnchorX, 0)
			}

			// Main Stack: Viewport-First 4-Zone Workbench Shell + Backdrop/Dropdown Overlays
			layout.Stack{}.Layout(gtx,
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						// ====================================================
						// ROW 1 (24dp): Compact Industrial Menu Bar + Preset + Docks + Theme
						// ====================================================
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							barH := gtx.Dp(unit.Dp(24))
							totalW := gtx.Constraints.Max.X
							paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
							paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
								Min: image.Pt(0, barH-1),
								Max: image.Pt(totalW, barH),
							}.Op())

							mgtx := gtx
							mgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

							curX := 0
							leftChildren := make([]layout.FlexChild, 1+len(topMenus))
							// Embedded 16x16dp Aperture monochrome icon
							leftChildren[0] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								iconPx := gtx.Dp(unit.Dp(16))
								padL := gtx.Dp(unit.Dp(8))
								padR := gtx.Dp(unit.Dp(6))
								curX += padL + iconPx + padR
								return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									if appIconSize.X > 0 && appIconSize.Y > 0 {
										sx := float32(iconPx) / float32(appIconSize.X)
										sy := float32(iconPx) / float32(appIconSize.Y)
										st := op.Affine(f32.Affine2D{}.Scale(f32.Pt(0, 0), f32.Pt(sx, sy))).Push(gtx.Ops)
										appIconOp.Add(gtx.Ops)
										paint.PaintOp{}.Add(gtx.Ops)
										st.Pop()
									}
									return layout.Dimensions{Size: image.Pt(iconPx, iconPx)}
								})
							})

							for i := 0; i < len(topMenus); i++ {
								idx := i
								lbl := topMenus[i].Label
								leftChildren[1+i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									menuAnchorX[idx] = curX
									dims := components.MenuBarItem(gtx, th, &menuClicks[idx], lbl, openMenuIdx == idx, func() {
										if openMenuIdx == idx {
											openMenuIdx = -1
										} else {
											openMenuIdx = idx
										}
										aircraftPickerOpen = false
									})
									curX += dims.Size.X
									return dims
								})
							}

							// Measure right-aligned cluster: Preset dropdown | Dock toggles | Theme switch
							rightMacro := op.Record(gtx.Ops)
							rgtx := gtx
							rgtx.Constraints.Min = image.Point{}
							rgtx.Constraints.Max = image.Pt(totalW, barH)
							dockButtons := []struct {
								id     string
								label  string
								active bool
								cmd    string
							}{
								{"dock_exp", "Explorer", ctrl.ShowLeftDock, "toggle_left_dock"},
								{"dock_loop", "Loop 2D", ctrl.ShowLoopEditor, "toggle_loop_editor"},
								{"dock_dfm", "Console", ctrl.ShowBottomDock, "toggle_bottom_dock"},
								{"dock_insp", "Inspector", ctrl.ShowRightDock, "toggle_right_dock"},
							}
							themeLbl := "Light"
							if !th.Dark {
								themeLbl = "Dark"
							}
							rightChildren := make([]layout.FlexChild, 6+len(dockButtons))
							rightChildren[0] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, getClick("tb_cmd_palette"), "Search commands & parts (Ctrl+K)", ctrl.IsCmdPaletteOpen(), func() {
									cmdPalette.Open()
								})
							})
							rightChildren[1] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolSep(gtx, th)
							})
							rightChildren[2] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, getClick("tb_aircraft_picker"), ctrl.ActiveAircraftShortName()+" ▾", aircraftPickerOpen, func() {
									dispatchCommand("open_aircraft_picker")
								})
							})
							rightChildren[3] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolSep(gtx, th)
							})
							for i := 0; i < len(dockButtons); i++ {
								b := dockButtons[i]
								rightChildren[4+i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Left: unit.Dp(1), Right: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return components.ToolButton(gtx, th, getClick(b.id), b.label, b.active, func() {
											dispatchCommand(b.cmd)
										})
									})
								})
							}
							rightChildren[4+len(dockButtons)] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolSep(gtx, th)
							})
							rightChildren[5+len(dockButtons)] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, getClick("tb_theme_toggle"), themeLbl, false, func() {
										dispatchCommand("toggle_theme")
									})
								})
							})
							rightDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx, rightChildren...)
							rightCall := rightMacro.Stop()

							// Draw left menus
							layout.W.Layout(mgtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, leftChildren...)
							})

							// Draw right cluster flush right and record exact Preset picker X anchor
							rightStartX := max(curX+gtx.Dp(unit.Dp(8)), totalW-rightDims.Size.X)
							aircraftPickerX = min(rightStartX, max(gtx.Dp(unit.Dp(4)), totalW-gtx.Dp(unit.Dp(248))))
							rOff := op.Offset(image.Pt(rightStartX, max(0, (barH-rightDims.Size.Y)/2))).Push(gtx.Ops)
							rightCall.Add(gtx.Ops)
							rOff.Pop()
							return layout.Dimensions{Size: image.Pt(totalW, barH)}
						}),

						// ====================================================
						// ROW 2 (24dp): Dedicated Flush Workbench Tab Strip (All 9 Tabs)
						// ====================================================
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							tabH := gtx.Dp(unit.Dp(24))
							totalW := gtx.Constraints.Max.X
							paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(totalW, tabH)}.Op())
							paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
								Min: image.Pt(0, tabH-1),
								Max: image.Pt(totalW, tabH),
							}.Op())

							nTabs := min(len(appManifest.Workspaces), len(docTabClicks))
							tabChildren := make([]layout.FlexChild, 2*nTabs+1)
							for i := 0; i < nTabs; i++ {
								idx := i
								ws := appManifest.Workspaces[i]
								isActive := activeTab == idx
								tabChildren[2*i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return workbenchTabCell(gtx, th, &docTabClicks[idx], ws.Label, isActive, tabH, func() {
										setDocTabByID(ws.ID)
									})
								})
								tabChildren[2*i+1] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, tabH)}.Op())
									return layout.Dimensions{Size: image.Pt(1, tabH)}
								})
							}
							tabChildren[2*nTabs] = layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, tabH)}
							})

							tgtx := gtx
							tgtx.Constraints = layout.Exact(image.Pt(totalW, tabH))
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(tgtx, tabChildren...)
						}),

						// ====================================================
						// ROW 2: Viewport-First 4-Zone Desktop Engineering Body
						// ====================================================
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							var cols []layout.FlexChild

							activeTabID := "3d"
							if activeTab >= 0 && activeTab < len(appManifest.Workspaces) {
								activeTabID = appManifest.Workspaces[activeTab].ID
							}
							activeKey := workspaceLayoutKey(activeTabID)
							chrome := ctrl.ActiveTabChrome()

							// Zone 0: Flush 36dp Docked Left CAD Tool Rail (context-aware via workspaces.json)
							if chrome.ShowToolRail {
								cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return toolRail.Layout(gtx, th)
								}))
							}

							// Zone A: Left Dock (2D Cross-Section Loop Editor OR Interactive Feature Tree)
							if ctrl.ShowLoopEditor {
								wPx := gtx.Dp(unit.Dp(loopW))
								cols = append(cols,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lgtx := gtx
										lgtx.Constraints.Min.X = wPx
										lgtx.Constraints.Max.X = wPx
										if p, ok := registry["loop_editor"]; ok && p != nil {
											return p.Layout(lgtx, th)
										}
										return layout.Dimensions{Size: image.Pt(wPx, gtx.Constraints.Max.Y)}
									}),
									vHairline(th),
								)
							} else if ctrl.ShowLeftDock {
								wPx := gtx.Dp(unit.Dp(leftW))
								cols = append(cols,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lgtx := gtx
										lgtx.Constraints.Min.X = wPx
										lgtx.Constraints.Max.X = wPx
										return featureTree.Layout(lgtx, th)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										var dx int
										dims := leftDockSplitter.LayoutVertical(gtx, th, &dx)
										if dx != 0 {
											pxPerDp := max(gtx.Metric.PxPerDp, 1)
											leftDockWidthDp += float32(dx) / pxPerDp
											if leftDockWidthDp < 160 {
												leftDockWidthDp = 160
											} else if leftDockWidthDp > 460 {
												leftDockWidthDp = 460
											}
										}
										return dims
									}),
								)
							}

							// Zone B: Center Column (Full-Canvas 3D Viewport / Active Workspace + Optional Bottom Dock)
							cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								var centerRows []layout.FlexChild

								// Center Active Document View (switches to clean vertical stack when center width < 680dp)
								centerWidthDp := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
								var activeLayout *dock.WorkspaceLayout
								if centerWidthDp < 680 {
									activeLayout = narrowLayoutCache[activeKey]
								}
								if activeLayout == nil {
									activeLayout = layoutCache[activeKey]
								}
								if activeLayout == nil {
									activeLayout = layoutCache["cad_viewport_only"]
								}
								centerRows = append(centerRows, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return activeLayout.Root.Layout(gtx, th, registry)
								}))

								// Zone C: Collapsible Bottom Engineering Console Drawer (context-aware via
								// rt.ChromeForActiveTab(), shown on canvas tab or when explicitly expanded).
								drawerExp, _ := ctrl.BottomDrawerState()
								if chrome.IsCanvas || chrome.ShowBottomDrawer || drawerExp {
									centerRows = append(centerRows,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return bottomDrawer.Layout(gtx, th)
										}),
									)
								}
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx, centerRows...)
							}))

							// Zone D: Sleek Full-Height Right-Hand Scrollable Parameter Inspector (~300dp)
							if ctrl.ShowRightDock {
								wPx := gtx.Dp(unit.Dp(rightW))
								cols = append(cols,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										var dx int
										dims := rightDockSplitter.LayoutVertical(gtx, th, &dx)
										if dx != 0 {
											pxPerDp := max(gtx.Metric.PxPerDp, 1)
											rightDockWidthDp -= float32(dx) / pxPerDp
											if rightDockWidthDp < 220 {
												rightDockWidthDp = 220
											} else if rightDockWidthDp > 520 {
												rightDockWidthDp = 520
											}
										}
										return dims
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										rgtx := gtx
										rgtx.Constraints.Min.X = wPx
										rgtx.Constraints.Max.X = wPx
										if p, ok := registry["ide_propgrid"]; ok && p != nil {
											return p.Layout(rgtx, th)
										}
										return layout.Dimensions{Size: image.Pt(wPx, gtx.Constraints.Max.Y)}
									}),
								)
							}

							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
						}),

						// ====================================================
						// ROW 4: 24dp Hairline-Segmented Status Bar
						// ====================================================
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							barH := gtx.Dp(unit.Dp(24))
							totalW := gtx.Constraints.Max.X
							paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
							paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(totalW, 1)}.Op())

							fm := ctrl.LastMetrics()
							ms := float64(fm.TotalNs) / 1e6
							perfLabel := "Idle"
							if smoothedFPS >= 1.0 {
								perfLabel = fmt.Sprintf("%.1f ms · %.0f fps", ms, math.Round(smoothedFPS))
							}

							sgtx := gtx
							sgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

							syncText := "Synced"
							syncCol := th.Pal.TextSecondary
							if ctrl.IsComputing() {
								syncText = "Solving..."
								syncCol = th.Pal.AccentPrimary
							}

							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.StatusCell(gtx, th, ctrl.SelectedComponentLabel(), th.Pal.TextSecondary)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									bRep := ctrl.BuildabilitySnapshot()
									bLabel := "BUILDABLE"
									bCol := th.Pal.TextSecondary
									switch bRep.Status {
									case dfm.StatusUnbuildable:
										bLabel = fmt.Sprintf("UNBUILDABLE (%d)", bRep.BlockerCount)
										bCol = th.Pal.StatusCritical
									case dfm.StatusWarnings:
										bLabel = fmt.Sprintf("WARNINGS (%d)", bRep.WarningCount)
										bCol = th.Pal.StatusCaution
									}
									return components.StatusCell(gtx, th, bLabel, bCol)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.StatusCell(gtx, th, "Drag: Orbit · R-Drag: Pan · Shift+Drag: Box · Scroll: Zoom · Del: Delete", color.NRGBA{})
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := ctrl.RenderBackendLabel
									if lbl == "" {
										lbl = "CPU: swrast (SSAA)"
									}
									col := th.Pal.TextSecondary
									return components.StatusCell(gtx, th, lbl, col)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.StatusCell(gtx, th, fmt.Sprintf("Server: %s (%d)", ctrl.ServerLabel, ctrl.OnlineUsers), th.Pal.TextSecondary)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.StatusCell(gtx, th, "Units: "+th.Units.String(), color.NRGBA{})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if ctrl.Shading != swrast.ShadingPathTrace {
										return layout.Dimensions{}
									}
									samples, hasGPU := ctrl.LiveRTProgress()
									rtText := "RT CPU"
									rtCol := th.Pal.TextMuted
									if hasGPU {
										if samples >= panels.LiveRTMaxSamples {
											rtText = fmt.Sprintf("RT %d spp", panels.LiveRTMaxSamples)
											rtCol = th.Pal.TextSecondary
										} else {
											rtText = fmt.Sprintf("RT %d/%d", samples, panels.LiveRTMaxSamples)
											rtCol = th.Pal.AccentPrimary
										}
									}
									return components.StatusCell(gtx, th, rtText, rtCol)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.StatusCell(gtx, th, perfLabel, color.NRGBA{})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.StatusCell(gtx, th, syncText, syncCol)
								}),
							)
						}),
					)
				}),

				// Click-outside transparent backdrop to dismiss open menus/dropdowns
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					if openMenuIdx < 0 && !aircraftPickerOpen {
						return layout.Dimensions{}
					}
					for backdropClk.Clicked(gtx) {
						openMenuIdx = -1
						aircraftPickerOpen = false
					}
					return backdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: gtx.Constraints.Max}
					})
				}),

				// Active Menu Bar Dropdown Overlay
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					if openMenuIdx < 0 || openMenuIdx >= len(topMenus) {
						return layout.Dimensions{}
					}
					mDef := topMenus[openMenuIdx]
					items := make([]components.MenuItem, 0, len(mDef.Items))
					for _, it := range mDef.Items {
						itemDef := it
						if itemDef.Divider {
							items = append(items, components.MenuItem{Divider: true})
							continue
						}
						items = append(items, components.MenuItem{
							Label:    itemDef.Label,
							Shortcut: itemDef.Shortcut,
							Checked:  isCommandChecked(itemDef.CommandID),
							Click:    getClick("menu_" + itemDef.CommandID),
							OnClick: func() {
								dispatchCommand(itemDef.CommandID)
							},
						})
					}
					xOff := menuAnchorX[openMenuIdx]
					yOff := gtx.Dp(unit.Dp(24))
					off := op.Offset(image.Pt(xOff, yOff)).Push(gtx.Ops)
					dims := components.MenuDropdown(gtx, th, 256, items)
					off.Pop()
					return dims
				}),

				// Aircraft Picker Flat Dropdown Overlay (under toolbar picker)
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					if !aircraftPickerOpen {
						return layout.Dimensions{}
					}
					items := make([]components.MenuItem, 0, len(aircraftOptions))
					for _, opt := range aircraftOptions {
						o := opt
						items = append(items, components.MenuItem{
							Label:   o.label,
							Checked: ctrl.ActiveRefID == o.id,
							Click:   getClick("acpick_" + o.id),
							OnClick: func() {
								dispatchCommand(o.cmdID)
							},
						})
					}
					off := op.Offset(image.Pt(max(gtx.Dp(unit.Dp(4)), aircraftPickerX), gtx.Dp(unit.Dp(24)))).Push(gtx.Ops)
					dims := components.MenuDropdown(gtx, th, 240, items)
					off.Pop()
					return dims
				}),

				// Universal Ctrl+K Command Palette Overlay
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					return cmdPalette.Layout(gtx, th)
				}),

				// In-IDE Lock / Change Vault Password Modal Overlay
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					return startScreen.LayoutLockModal(gtx, th, ctrl)
				}),

				// File -> Import PCB (.np-board)… Modal Overlay
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					if !boardImportOpen {
						return layout.Dimensions{}
					}
					applyBoardImport := func() {
						p := strings.TrimSpace(boardImportPathEd.Text())
						bp, err := uiapp.LoadBoardPackageFile(p)
						if err != nil {
							boardImportErr = err.Error()
							return
						}
						if err := ctrl.ApplySyncedBoard(bp, "import:"+filepath.Base(p)); err != nil {
							boardImportErr = err.Error()
							return
						}
						boardImportErr = ""
						boardImportOpen = false
						ctrl.SetTextInputFocused(false)
						ctrl.LogConsole("FILE", "Imported .np-board %s from %s", bp.ID, p)
					}
					for {
						ev, ok := boardImportPathEd.Update(gtx)
						if !ok {
							break
						}
						if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
							applyBoardImport()
						}
					}
					for boardImportBackdropClk.Clicked(gtx) {
						boardImportOpen = false
						boardImportErr = ""
						ctrl.SetTextInputFocused(false)
					}
					return layout.Stack{Alignment: layout.Center}.Layout(gtx,
						layout.Expanded(func(gtx layout.Context) layout.Dimensions {
							paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 140}, clip.Rect{Max: gtx.Constraints.Max}.Op())
							return boardImportBackdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Dimensions{Size: gtx.Constraints.Max}
							})
						}),
						layout.Stacked(func(gtx layout.Context) layout.Dimensions {
							modalW := min(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(32)), gtx.Dp(unit.Dp(520)))
							cgtx := gtx
							cgtx.Constraints.Min.X = modalW
							cgtx.Constraints.Max.X = modalW
							return components.Card(cgtx, th, "IMPORT PCB (.NP-BOARD)", func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body2(th.Mat, "Enter path to a validated .np-board JSON file to mount standoffs, mass/power budget, and Iron-Bird rails:")
										lbl.TextSize = unit.Sp(11.5)
										lbl.Color = th.Pal.TextSecondary
										return lbl.Layout(gtx)
									}),
									layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										h := gtx.Dp(unit.Dp(28))
										egtx := gtx
										egtx.Constraints.Min.Y = h
										egtx.Constraints.Max.Y = h
										rect := image.Rect(0, 0, egtx.Constraints.Max.X, h)
										rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
										paint.FillShape(gtx.Ops, th.Pal.BgCanvas, rr.Op(gtx.Ops))
										ed := material.Editor(th.Mat, &boardImportPathEd, "/path/to/fc_primary_01.np-board")
										ed.TextSize = unit.Sp(11.5)
										ed.Color = th.Pal.TextPrimary
										ed.HintColor = th.Pal.TextMuted
										ed.Font.Typeface = font.Typeface("monospace")
										layout.UniformInset(unit.Dp(5)).Layout(egtx, ed.Layout)
										paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
										return layout.Dimensions{Size: image.Pt(egtx.Constraints.Max.X, h)}
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if boardImportErr == "" {
											return layout.Dimensions{}
										}
										return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											lbl := material.Body2(th.Mat, boardImportErr)
											lbl.TextSize = unit.Sp(11.0)
											lbl.Color = th.Pal.StatusCritical
											return lbl.Layout(gtx)
										})
									}),
									layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return components.ActionButton(gtx, th, &boardImportApplyClk, "Import .np-board", true, color.NRGBA{}, applyBoardImport)
											}),
											layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return components.ActionButton(gtx, th, &boardImportCancelClk, "Cancel", false, color.NRGBA{}, func() {
													boardImportOpen = false
													boardImportErr = ""
													ctrl.SetTextInputFocused(false)
												})
											}),
										)
									}),
								)
							})
						}),
					)
				}),
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					if !bpModalOpen {
						return layout.Dimensions{}
					}
					applyBPImport := func() {
						p := strings.TrimSpace(bpPathEd.Text())
						if err := ctrl.LoadBlueprintPlanePNG(p); err != nil {
							bpModalErr = err.Error()
							return
						}
						bpModalErr = ""
						bpModalOpen = false
						ctrl.SetTextInputFocused(false)
					}
					for {
						ev, ok := bpPathEd.Update(gtx)
						if !ok {
							break
						}
						if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
							applyBPImport()
						}
					}
					for bpBackdropClk.Clicked(gtx) {
						bpModalOpen = false
						bpModalErr = ""
						ctrl.SetTextInputFocused(false)
					}
					return layout.Stack{Alignment: layout.Center}.Layout(gtx,
						layout.Expanded(func(gtx layout.Context) layout.Dimensions {
							paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 140}, clip.Rect{Max: gtx.Constraints.Max}.Op())
							return bpBackdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Dimensions{Size: gtx.Constraints.Max}
							})
						}),
						layout.Stacked(func(gtx layout.Context) layout.Dimensions {
							modalW := min(gtx.Dp(unit.Dp(480)), max(gtx.Dp(unit.Dp(320)), gtx.Constraints.Max.X-gtx.Dp(unit.Dp(32))))
							cgtx := gtx
							cgtx.Constraints.Min.X = modalW
							cgtx.Constraints.Max.X = modalW
							return components.Card(cgtx, th, "IMPORT 3D REFERENCE BLUEPRINT (PNG)", func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body2(th.Mat, "Enter path to a local PNG 3-view/planform drawing to align onto the 1m 3D CAD ground grid:")
										lbl.TextSize = unit.Sp(12)
										lbl.Color = th.Pal.TextSecondary
										return lbl.Layout(gtx)
									}),
									layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										h := gtx.Dp(unit.Dp(28))
										egtx := gtx
										egtx.Constraints.Min.Y = h
										egtx.Constraints.Max.Y = h
										rect := image.Rect(0, 0, egtx.Constraints.Max.X, h)
										rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
										paint.FillShape(gtx.Ops, th.Pal.BgCanvas, rr.Op(gtx.Ops))
										ed := material.Editor(th.Mat, &bpPathEd, "/path/to/aircraft_3view.png")
										ed.TextSize = unit.Sp(12)
										ed.Color = th.Pal.TextPrimary
										ed.HintColor = th.Pal.TextMuted
										ed.Font.Typeface = font.Typeface("monospace")
										layout.UniformInset(unit.Dp(5)).Layout(egtx, ed.Layout)
										paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
										return layout.Dimensions{Size: image.Pt(egtx.Constraints.Max.X, h)}
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if bpModalErr == "" {
											return layout.Dimensions{}
										}
										return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											lbl := material.Body2(th.Mat, bpModalErr)
											lbl.TextSize = unit.Sp(12)
											lbl.Color = th.Pal.StatusCritical
											return lbl.Layout(gtx)
										})
									}),
									layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return components.ActionButton(gtx, th, &bpApplyClk, "Load PNG Plane", true, color.NRGBA{}, applyBPImport)
											}),
											layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return components.ActionButton(gtx, th, &bpCancelClk, "Cancel", false, color.NRGBA{}, func() {
													bpModalOpen = false
													bpModalErr = ""
													ctrl.SetTextInputFocused(false)
												})
											}),
										)
									}),
								)
							})
						}),
					)
				}),
			)

			frameID++
			ctrl.RecordMetrics(uiapp.FrameMetrics{
				FrameID:    frameID,
				TotalNs:    time.Since(start).Nanoseconds(),
				DirtyFlags: dirty,
			})
			e.Frame(gtx.Ops)
		}
	}
}

func vHairline(th *theme.Theme) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		sz := image.Pt(1, gtx.Constraints.Max.Y)
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
		return layout.Dimensions{Size: sz}
	})
}

func hHairline(th *theme.Theme) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		sz := image.Pt(gtx.Constraints.Max.X, 1)
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
		return layout.Dimensions{Size: sz}
	})
}

func workspaceLayoutKey(tabID string) string {
	switch tabID {
	case "aero":
		return "aero"
	case "prop":
		return "prop"
	case "struct":
		return "struct_only"
	case "stealth":
		return "stealth_radar"
	case "flight", "fly":
		return "flight_fbw"
	case "optimize":
		return "evo"
	case "blueprints", "blueprint":
		return "blueprint"
	case "plm":
		return "export_plm"
	default:
		return "cad_viewport_only"
	}
}

// resolveTopMenus binds dynamic labels (angle snap) and live cross-app mesh
// entries into the manifest's Menus slice without mutating the base manifest.
func resolveTopMenus(menus []schema.MenuDef, ctrl *uiapp.Controller, liveMesh *busbridge.LiveMesh) []schema.MenuDef {
	out := make([]schema.MenuDef, len(menus))
	for i, m := range menus {
		cp := m
		cp.Items = append([]schema.MenuItemDef(nil), m.Items...)
		switch strings.ToLower(strings.TrimSpace(m.Label)) {
		case "view":
			for j := range cp.Items {
				switch cp.Items[j].CommandID {
				case "toggle_local_frame":
					if ctrl != nil && ctrl.Viewport.LocalFrame {
						cp.Items[j].Label = "Gizmo Frame: Local"
					} else {
						cp.Items[j].Label = "Gizmo Frame: Global"
					}
				case "cycle_angle_snap":
					if ctrl != nil {
						cp.Items[j].Label = fmt.Sprintf("Angle Snap: %.0f° (Cycle)", ctrl.EffectiveAngleSnapDeg())
					}
				}
			}
		case "apps":
			cp.Items = buildForeignAppsMenuItems(liveMesh)
		}
		out[i] = cp
	}
	return out
}

func buildForeignAppsMenuItems(liveMesh *busbridge.LiveMesh) []schema.MenuItemDef {
	var items []schema.MenuItemDef
	if liveMesh != nil {
		for _, fm := range liveMesh.CachedForeignMenus() {
			tag := "OPEN"
			if fm.Running {
				tag = "LIVE"
			}
			items = append(items, schema.MenuItemDef{
				Label:     fm.Label,
				Shortcut:  tag,
				CommandID: "appmesh:" + fm.ID,
			})
		}
	}
	if len(items) == 0 {
		return []schema.MenuItemDef{{
			Label:     "No sibling apps registered yet",
			Shortcut:  "MESH",
			CommandID: "appmesh:refresh",
		}}
	}
	return append(items,
		schema.MenuItemDef{Divider: true},
		schema.MenuItemDef{
			Label:     "Refresh Connected Apps",
			CommandID: "appmesh:refresh",
		},
	)
}

// focusPanelInLayout switches the active tab of the leaf dock node containing target.
func focusPanelInLayout(wl *dock.WorkspaceLayout, target dock.PanelID) bool {
	if wl == nil || wl.Root == nil {
		return false
	}
	var walk func(n *dock.Node) bool
	walk = func(n *dock.Node) bool {
		if n == nil {
			return false
		}
		if !n.IsSplit {
			for i, id := range n.Tabs {
				if id == target {
					n.Active = i
					return true
				}
			}
			return false
		}
		return walk(n.First) || walk(n.Second)
	}
	return walk(wl.Root)
}

// workbenchTabCell renders a flush 0dp-radius industrial workbench tab cell inside the 26dp Row 2 strip.
func workbenchTabCell(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, tabH int, onClick func()) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		lbl := material.Body2(th.Mat, label)
		lbl.TextSize = unit.Sp(12)
		lbl.MaxLines = 1
		if active {
			lbl.Color = th.Pal.TextPrimary
			lbl.Font.Weight = font.SemiBold
		} else {
			lbl.Color = th.Pal.TextSecondary
			lbl.Font.Weight = font.Medium
		}
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		textDims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(mgtx, lbl.Layout)
		textCall := macro.Stop()

		w := textDims.Size.X
		h := tabH
		rect := image.Rect(0, 0, w, h)
		if active {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, h-2), Max: image.Pt(w, h)}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}
		ascent := textDims.Size.Y - textDims.Baseline
		if ascent <= 0 || ascent > textDims.Size.Y {
			ascent = textDims.Size.Y
		}
		yOff := max(0, (h-ascent)/2)
		off := op.Offset(image.Pt(0, yOff)).Push(gtx.Ops)
		textCall.Add(gtx.Ops)
		off.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}
