package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"path/filepath"
	"strings"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/widget"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/assets"
	"github.com/NullPunktsystems/Aperture/internal/ui/ipc"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appmesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/bugreport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type ideShell struct {
	w           *gioapp.Window
	opts        launchOpts
	ctrl        *uiapp.Controller
	liveMesh    *busbridge.LiveMesh
	appManifest *schema.AppManifest
	startScreen *panels.StartScreen
	th          *theme.Theme
	registry    map[dock.PanelID]dock.Panel

	layoutCache       map[string]*dock.WorkspaceLayout
	narrowLayoutCache map[string]*dock.WorkspaceLayout

	appIconOp   paint.ImageOp
	appIconSize image.Point

	openMenuIdx        int
	aircraftPickerOpen bool
	menuClicks         []widget.Clickable
	menuAnchorX        []int
	cmdClicks          map[string]*widget.Clickable
	docTabClicks       []widget.Clickable
	subTabClicks       []widget.Clickable
	activeSubTab       map[string]string
	backdropClk        widget.Clickable

	pluginsModalOpen   bool
	pluginsBackdropClk widget.Clickable
	pluginsCloseClk    widget.Clickable
	shortcutsModal     components.ShortcutsModal
	licenseModal       *panels.LicenseModal
	bugReportModal     *components.BugReportModal
	licenseBadgeClk    widget.Clickable

	boardImportOpen        bool
	boardImportPathEd      widget.Editor
	boardImportErr         string
	boardImportApplyClk    widget.Clickable
	boardImportCancelClk   widget.Clickable
	boardImportBackdropClk widget.Clickable

	bpModalOpen   bool
	bpPathEd      widget.Editor
	bpModalErr    string
	bpApplyClk    widget.Clickable
	bpCancelClk   widget.Clickable
	bpBackdropClk widget.Clickable

	featureTree  *panels.FeatureTreePanel
	toolRail     *panels.ToolRail
	bottomDrawer *panels.BottomDrawer
	cmdPalette   *panels.CommandPalette

	leftDockWidthDp   float32
	rightDockWidthDp  float32
	leftDockSplitter  components.DragSplitter
	rightDockSplitter components.DragSplitter

	smoothedFPS float64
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
		"evo":        dock.DefaultLayout("evo"),
		"blueprint":  dock.DefaultLayout("blueprint"),
		"export_plm": dock.DefaultLayout("export_plm"),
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

	s := &ideShell{
		w:                 w,
		opts:              opts,
		ctrl:              ctrl,
		liveMesh:          liveMesh,
		appManifest:       appManifest,
		startScreen:       startScreen,
		th:                th,
		registry:          registry,
		layoutCache:       layoutCache,
		narrowLayoutCache: narrowLayoutCache,
		openMenuIdx:       -1,
		cmdClicks:         make(map[string]*widget.Clickable),
		featureTree:       panels.NewFeatureTreePanel(ctrl),
		toolRail:          panels.NewToolRail(ctrl),
		bottomDrawer:      panels.NewBottomDrawer(ctrl),
		licenseModal:      panels.NewLicenseModal(),
		bugReportModal: components.NewBugReportModal(components.BugReportModalConfig{
			AppName:       "Aperture",
			Product:       "aperture",
			AppVersion:    "1.0.0",
			DefaultAPIURL: uiapp.DefaultLicenseRefreshAPI,
			LicenseTier: func() string {
				st := ctrl.LicenseStatus()
				if st.Payload != nil && st.Payload.Tier != "" {
					return st.Payload.Tier
				}
				return "evaluation"
			},
			CollectDiagnostics: func() string {
				snap := ctrl.Store.Snapshot()
				var sb strings.Builder
				fmt.Fprintf(&sb, "Model=%s Rev=%s Fus=%d Wings=%d\n",
					snap.Meta.Name, snap.Revision, len(snap.Geometry.Fuselages), len(snap.Geometry.Wings))
				logs := ctrl.ActivitySnapshot()
				start := 0
				if len(logs) > 20 {
					start = len(logs) - 20
				}
				for _, a := range logs[start:] {
					fmt.Fprintf(&sb, "[%s] %s: %s\n", a.Time.Format("15:04:05"), a.Source, a.Message)
				}
				return sb.String()
			},
			OnSubmitted: func(res *bugreport.Response) {
				if res != nil {
					ctrl.LogConsole("BUGREPORT", "Submitted %s (%s)", res.ReportID, res.Status)
				}
				ctrl.MarkDirty(uiapp.DirtyLayout)
			},
		}),
		leftDockWidthDp:   240,
		rightDockWidthDp:  300,
	}
	s.boardImportPathEd.SingleLine = true
	s.boardImportPathEd.Submit = true
	s.bpPathEd.SingleLine = true
	s.bpPathEd.Submit = true
	if img := assets.AppIconImage(); img != nil {
		s.appIconOp = paint.NewImageOp(img)
		s.appIconSize = img.Bounds().Size()
	}
	s.cmdPalette = panels.NewCommandPalette(ctrl, s.dispatchCommand)
	s.registerCommands()

	var ops op.Ops
	var frameID uint64
	var lastFrameAt time.Time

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
					if s.smoothedFPS <= 0 {
						s.smoothedFPS = instFPS
					} else {
						s.smoothedFPS = s.smoothedFPS*0.85 + instFPS*0.15
					}
				} else {
					s.smoothedFPS = 0
				}
			}
			lastFrameAt = start
			gtx := gioapp.NewContext(&ops, e)
			dirty := ctrl.ConsumeDirty()
			ctrl.SyncDiscordPresence()

			// Apply any IPC-requested theme or unit changes on the UI goroutine
			if pendingTheme := ctrl.ConsumePendingTheme(); pendingTheme != "" {
				switch pendingTheme {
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
			}
			if ctrl.ConsumePendingUnits() {
				th.CycleUnits()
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

			s.handleGlobalKeys(gtx)
			s.layoutWorkbench(gtx)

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
