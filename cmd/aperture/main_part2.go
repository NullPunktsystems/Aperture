package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	gioapp "github.com/NullPunktsystems/santokki/app"
	"github.com/NullPunktsystems/santokki/gpu"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/widget"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/assets"
	"github.com/NullPunktsystems/Aperture/internal/ui/ipc"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appmesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/workbench"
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

	wbShell            *workbench.WorkbenchShell
	wb                 *workbench.Shell
	explorerWidthDp    int
	loopWidthDp        int
	aircraftPickerOpen bool
	aircraftPicker     workbench.HeaderPickerPopover
	cmdClicks          map[string]*widget.Clickable
	activeSubTab       map[string]string

	pluginsModalOpen bool
	pluginsModal     workbench.GlassModal
	shortcutsModal   components.ShortcutsModal
	licenseModal     *panels.LicenseModal
	confirmModal     components.ConfirmModal
	pendingConfirm   *pendingConfirmAction
	forceClosing     bool
	onWindowClose    func()

	pendingMu     sync.Mutex
	pendingUnlock *uiapp.LocalProjectEntry

	boardImportModal workbench.FilePathModal
	bpModal          workbench.FilePathModal

	toastCloseClks map[uint64]*widget.Clickable

	featureTree  *panels.FeatureTreePanel
	toolRail     *panels.ToolRail
	bottomDrawer *panels.BottomDrawer
	cmdPalette   *panels.CommandPalette
	clipboard    componentClipboard

	smoothedFPS float64
	fps         fpsTracker
}

func (s *ideShell) ensureWorkbenchShell() *workbench.WorkbenchShell {
	if s.wbShell != nil {
		return s.wbShell
	}
	s.wbShell = workbench.NewWorkbenchShell(workbench.ShellConfig{
		Left:              workbench.DockSpec{DefaultDp: 240, MinDp: 160, MaxDp: 520, Open: false},
		Right:             workbench.DockSpec{DefaultDp: 300, MinDp: 280, MaxDp: 520, Open: true},
		Bottom:            workbench.DockSpec{DefaultDp: 190, MinDp: 120, MaxDp: 460, Open: false},
		MinCenterWidthDp:  360,
		MinCenterHeightDp: 180,
		OnMenuStateChange: func(openIdx int) {
			if openIdx >= 0 {
				s.aircraftPickerOpen = false
				s.aircraftPicker.Close()
			}
		},
	})
	s.wbShell.SetLeftDockModeDefaults(map[string]workbench.LeftDockModeSpec{
		"explorer": {DefaultDp: 240, NarrowDefaultDp: 210, NarrowBreakpointDp: 1080},
		"loop":     {DefaultDp: 310, NarrowDefaultDp: 280, NarrowBreakpointDp: 1280},
	})
	s.wb = s.wbShell.Shell()
	return s.wbShell
}

func (s *ideShell) ensureWorkbench() *workbench.Shell {
	return s.ensureWorkbenchShell().Shell()
}

const fpsIdleTimeout = 500 * time.Millisecond

func configureStartupLicenseGate(ctrl *uiapp.Controller, modal *panels.LicenseModal, now time.Time) {
	if ctrl == nil || modal == nil {
		return
	}
	st := ctrl.LicenseStatus()
	if isFreeEvalLicenseStatus(st) {
		modal.SetAllowFreeEvaluation(true)
		modal.SetOnContinueFree(func() {
			ctrl.MarkDirty(uiapp.DirtyLayout)
		})
		modal.SetBlocking(true)
		modal.Open()
		return
	}
	modal.SetAllowFreeEvaluation(false)
	modal.SetOnContinueFree(nil)
	modal.SetBlocking(false)
	if st.InPaymentGrace(now) {
		modal.OpenGrace()
		return
	}
	if modal.OpenGiftIfUnseen(st) {
		return
	}
	modal.Close()
}

type fpsTracker struct {
	lastFrameAt time.Time
	smoothedFPS float64
}

// OnFrame updates the EMA-smoothed FPS while frames actively render and schedules
// a single op.InvalidateCmd deadline (>500ms) so the readout transitions cleanly to
// Idle after inactivity without burning GPU in a continuous redraw loop.
func (f *fpsTracker) OnFrame(now time.Time) (fps float64, idleAt time.Time, scheduleIdle bool) {
	if !f.lastFrameAt.IsZero() {
		dt := now.Sub(f.lastFrameAt)
		if dt > 100*time.Microsecond && dt <= fpsIdleTimeout {
			instFPS := 1.0 / dt.Seconds()
			if f.smoothedFPS <= 0 {
				f.smoothedFPS = instFPS
			} else {
				f.smoothedFPS = f.smoothedFPS*0.85 + instFPS*0.15
			}
			f.lastFrameAt = now
			return f.smoothedFPS, now.Add(fpsIdleTimeout + 20*time.Millisecond), true
		}
		f.smoothedFPS = 0
		f.lastFrameAt = now
		return 0, time.Time{}, false
	}
	f.lastFrameAt = now
	f.smoothedFPS = 0
	return 0, time.Time{}, false
}

func run(w *gioapp.Window, opts launchOpts) error {
	openStartScreen := opts.startScreen || (!opts.refExplicit && !opts.openExplicit && strings.TrimSpace(opts.sockPath) == "")
	openPath := strings.TrimSpace(opts.openPath)
	refLower := strings.ToLower(strings.TrimSpace(opts.ref))
	hasAltRef := openPath == "" && !isDefaultStartupRef(refLower)

	// Skip redundant default F-16 meshing/physics when immediately loading a specific
	// project (-open), alternate reference aircraft (-ref), or the Start Screen (-start).
	ctrl, err := uiapp.NewControllerWithOptions(w.Invalidate, uiapp.ControllerOptions{
		SkipDefaultBuild: openPath != "" || hasAltRef || openStartScreen,
		AsyncEvoInit:     true,
		CustomGPUName:    opts.gpuName,
		CustomGPUVRAMGB:  opts.gpuVRAMGB,
		StartBlank:       openPath == "" && !hasAltRef,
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

	ctrl.ConfigureRuntime(appManifest)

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
			panels.SyncThreeViewFromBundle(ctrl)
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
		"render_studio": {
			Mode: "render_studio",
			Root: &dock.Node{ID: "studio", Tabs: []dock.PanelID{"render_studio"}},
		},
		"aero": {
			Mode: "aero",
			Root: &dock.Node{
				ID: "root", IsSplit: true, Axis: dock.AxisHorizontal, Ratio: 0.45,
				First:  &dock.Node{ID: "deck", Tabs: []dock.PanelID{"aero_deck", "wave5_aero", "high_lift", "airfoil_editor", "mission_perf"}},
				Second: &dock.Node{ID: "polars", Tabs: []dock.PanelID{"aero_polars"}},
			},
		},
		"prop": {
			Mode: "prop",
			Root: &dock.Node{ID: "prop", Tabs: []dock.PanelID{"prop_schematic", "kinematics", "gear_intake"}},
		},
		"struct_only": {
			Mode: "struct_only",
			Root: &dock.Node{ID: "struct", Tabs: []dock.PanelID{"struct_vn", "composites", "packaging_check", "equations_dag"}},
		},
		"stealth_radar": dock.DefaultLayout("stealth_radar"),
		"flight_fbw": {
			Mode: "flight_fbw",
			Root: &dock.Node{
				ID: "root", IsSplit: true, Axis: dock.AxisVertical, Ratio: 0.58,
				First: &dock.Node{
					ID: "top", IsSplit: true, Axis: dock.AxisHorizontal, Ratio: 0.50,
					First:  &dock.Node{ID: "pfd", Tabs: []dock.PanelID{"flight_pfd", "fcs_mixer", "safety_acoustics", "cockpit_systems", "fcs_graph", "ironbird_studio"}},
					Second: &dock.Node{ID: "vp", Tabs: []dock.PanelID{"viewport"}},
				},
				Second: &dock.Node{ID: "bottom", Tabs: []dock.PanelID{"flight_telemetry", "flight_splane"}},
			},
		},
		"evo": {
			Mode: "evo",
			Root: &dock.Node{ID: "evo", Tabs: []dock.PanelID{"evo_studio", "trade_study", "diff_script_mc"}},
		},
		"blueprint": dock.DefaultLayout("blueprint"),
		"export_plm": {
			Mode: "export_plm",
			Root: &dock.Node{ID: "plm", Tabs: []dock.PanelID{"plm_requirements", "enterprise_reviews", "enterprise_signoff", "enterprise_library"}},
		},
	}
	// Responsive vertical-stack layouts for narrow tiled center panes (< 680dp)
	narrowLayoutCache := buildNarrowLayoutCache()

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
		cmdClicks:         make(map[string]*widget.Clickable),
		featureTree:       panels.NewFeatureTreePanel(ctrl),
		toolRail:          panels.NewToolRail(ctrl),
		bottomDrawer:      panels.NewBottomDrawer(ctrl),
		licenseModal:      panels.NewLicenseModal(),
	}
	s.ensureWorkbench()
	if vp, ok := registry["viewport"].(*panels.ViewportPanel); ok && vp != nil {
		vp.SetExternalTextureRegistry(gpu.NewExternalTextureRegistry(nil), 1)
	}
	if img := assets.AppIconImage(); img != nil {
		s.appIconOp = paint.NewImageOp(img)
		s.appIconSize = img.Bounds().Size()
		if s.appIconSize.X > 0 && s.appIconSize.Y > 0 {
			startScreen.SetAppIcon(func(gtx layout.Context, sizePx int) layout.Dimensions {
				if sizePx <= 0 {
					return layout.Dimensions{}
				}
				return widget.Image{Src: s.appIconOp, Fit: widget.Contain}.Layout(gtx)
			})
		}
	}
	s.cmdPalette = panels.NewCommandPalette(ctrl, s.dispatchCommand)
	s.registerCommands()
	s.initWave3Seams()
	s.initWave4Seams()
	s.initWave5Seams()
	defer s.closeWave5Seams()
	startScreen.SetOnStartWalkthrough(func(id panels.WalkthroughID) {
		switch id {
		case panels.WalkthroughUAV2M:
			s.dispatchCommand("start_tutorial_uav")
		case panels.WalkthroughFlyingWing:
			s.dispatchCommand("start_tutorial_flying_wing")
		case panels.WalkthroughSoundingRocket:
			s.dispatchCommand("start_tutorial_rocket")
		}
	})
	startScreen.SetHeaderRight(func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
		if s.licenseModal == nil {
			return layout.Dimensions{}
		}
		return s.licenseModal.LayoutStatusPillSized(gtx, th, ctrl, 30)
	})

	configureStartupLicenseGate(ctrl, s.licenseModal, time.Now().UTC())
	refreshDoneCh := make(chan struct{}, 1)
	if ctrl.HasDesktopSession() {
		go func() {
			rctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err := ctrl.RefreshAccountLicense(rctx); err == nil {
				select {
				case refreshDoneCh <- struct{}{}:
				default:
				}
				w.Invalidate()
			}
		}()
	}

	var ops op.Ops
	var frameID uint64

	for {
		switch e := w.Event().(type) {
		case *gioapp.ClosingEvent:
			if !s.forceClosing && !ctrl.IsStartScreenOpen() && ctrl.Dirty() {
				e.Abort()
				s.requestWindowClose()
				w.Invalidate()
			}
		case gioapp.DestroyEvent:
			return e.Err
		case gioapp.FrameEvent:
			select {
			case <-refreshDoneCh:
				configureStartupLicenseGate(ctrl, s.licenseModal, time.Now().UTC())
			default:
			}
			start := time.Now()
			gtx := gioapp.NewContext(&ops, e)
			pumpGioTransferFileDrops(gtx, s, s.DnDRouter())
			fps, idleAt, scheduleIdle := s.fps.OnFrame(start)
			s.smoothedFPS = fps
			if scheduleIdle {
				gtx.Execute(op.InvalidateCmd{At: idleAt})
			}
			dirty := ctrl.ConsumeDirty()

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

			// Render Start Screen when active (bypasses 4-zone IDE workbench),
			// gating with the blocking Login Screen or startup Grace/Gift popups.
			if ctrl.IsStartScreenOpen() {
				s.applyPendingUnlockTarget()
				if s.licenseModal != nil {
					s.licenseModal.SetPopoverTopOffsetDp(54)
				}
				if ctrl.ConsumeLicenseModalRequest() && s.licenseModal != nil {
					s.licenseModal.Open()
				}
				if s.licenseModal != nil && s.licenseModal.IsModalOpen() {
					s.licenseModal.Layout(gtx, th, ctrl)
				} else {
					layout.Stack{}.Layout(gtx,
						layout.Stacked(func(gtx layout.Context) layout.Dimensions {
							sgtx := gtx
							sgtx.Constraints.Min = sgtx.Constraints.Max
							return startScreen.Layout(sgtx, th, ctrl)
						}),
						layout.Expanded(func(gtx layout.Context) layout.Dimensions {
							return s.layoutToastOverlay(gtx)
						}),
						layout.Expanded(func(gtx layout.Context) layout.Dimensions {
							if s.licenseModal == nil {
								return layout.Dimensions{}
							}
							return s.licenseModal.Layout(gtx, th, ctrl)
						}),
					)
				}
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

			if s.licenseModal != nil {
				s.licenseModal.SetPopoverTopOffsetDp(56)
			}
			s.layoutWorkbench(gtx)
			s.handleGlobalKeys(gtx)

			frameID++
			ctrl.RecordMetrics(uiapp.FrameMetrics{
				FrameID:    frameID,
				TotalNs:    time.Since(start).Nanoseconds(),
				DirtyFlags: dirty,
			})
			e.Frame(gtx.Ops)
		default:
			dispatchOSWindowEventToDnD(s.DnDRouter(), e)
		}
	}
}

func buildNarrowLayoutCache() map[string]*dock.WorkspaceLayout {
	return map[string]*dock.WorkspaceLayout{
		"cad_viewport_only": dock.DefaultLayout("cad_viewport_only"),
		"render_studio": {
			Mode: "render_studio",
			Root: &dock.Node{ID: "studio", Tabs: []dock.PanelID{"render_studio"}},
		},
		"aero": {
			Mode: "aero_narrow",
			Root: &dock.Node{
				ID: "root", IsSplit: true, Axis: dock.AxisVertical, Ratio: 0.48,
				First:  &dock.Node{ID: "top", Tabs: []dock.PanelID{"aero_deck", "wave5_aero", "high_lift", "airfoil_editor", "mission_perf"}},
				Second: &dock.Node{ID: "bot", Tabs: []dock.PanelID{"aero_polars"}},
			},
		},
		"prop": {
			Mode: "prop_narrow",
			Root: &dock.Node{ID: "prop", Tabs: []dock.PanelID{"prop_schematic", "kinematics", "gear_intake"}},
		},
		"struct_only": {
			Mode: "struct_narrow",
			Root: &dock.Node{ID: "struct", Tabs: []dock.PanelID{"struct_vn", "composites", "packaging_check", "equations_dag"}},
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
				First:  &dock.Node{ID: "pfd", Tabs: []dock.PanelID{"flight_pfd", "fcs_mixer", "safety_acoustics", "cockpit_systems", "fcs_graph", "ironbird_studio"}},
				Second: &dock.Node{ID: "bot", Tabs: []dock.PanelID{"flight_telemetry", "flight_splane"}},
			},
		},
		"evo": {
			Mode: "evo_narrow",
			Root: &dock.Node{ID: "evo", Tabs: []dock.PanelID{"evo_studio", "trade_study", "diff_script_mc"}},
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
			Root: &dock.Node{ID: "plm", Tabs: []dock.PanelID{"plm_requirements", "enterprise_reviews", "enterprise_signoff", "enterprise_library"}},
		},
	}
}
