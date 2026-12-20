package stkui

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

// Screen names indexed inside the multi-file .stk Project.
const (
	ScreenShell      = "shell"
	ScreenDesign     = "screens/design"
	ScreenStudio     = "screens/studio"
	ScreenSimulate   = "screens/simulate"
	ScreenFlight     = "screens/flight"
	ScreenOptimize   = "screens/optimize"
	ScreenRelease    = "screens/release"
	ScreenProjectHub = "screens/project_hub"
)

// WorkspaceScreens maps the 6 top-level workspace segmented indices to screen names.
var WorkspaceScreens = [6]string{
	ScreenDesign,
	ScreenStudio,
	ScreenSimulate,
	ScreenFlight,
	ScreenOptimize,
	ScreenRelease,
}

// AllScreens lists all 7 user-facing screens in Aperture's .stk UI.
var AllScreens = []string{
	ScreenDesign,
	ScreenStudio,
	ScreenSimulate,
	ScreenFlight,
	ScreenOptimize,
	ScreenRelease,
	ScreenProjectHub,
}

// RunConfig configures launching Aperture's self-contained .stk UI window.
type RunConfig struct {
	Title       string
	WidthDp     float32
	HeightDp    float32
	LightTheme  bool
	DevDir      string
	RefAircraft string
	OpenPath    string
	StartHub    bool
	GPUName     string
	GPUVRAMGB   int
	OnCommand   func(cmd string)
}

// Shell owns the multi-file *stk.Project, self-contained *stk.App, headless
// Vulkan DMABUF viewport engine, and live state bindings to Aperture's Controller.
// It imports ONLY github.com/NullPunktsystems/santokki/stk.
type Shell struct {
	proj      *stk.Project
	app       *stk.App
	ctrl      *uiapp.Controller
	vp        *viewportEngine
	onCommand func(cmd string)
	onQuit    func(save bool)

	actions stk.Actions

	dark              bool
	unitSys           units.UnitSystem
	workspaceIdx      int
	inspectorTab      int
	viewLayoutIdx     int
	shadingIdx        int
	studioModeIdx     int
	studioEnvIdx      int
	simTabIdx         int
	fbwModeIdx        int
	optObjectiveIdx   int
	releaseTabIdx     int
	hwCategoryIdx     int
	activeTool        string
	showProjectHub    bool
	showHardwareModal bool
	showQuitModal     bool
	showCmdPalette    bool
	showCtxMenu       bool
	ctxMenuOnPart     bool
	ctxMenuX          int
	ctxMenuY          int
	activeTopMenu     string // "", "file", "edit", "view", "aircraft", "tools"
	activeSwatch      string
	physAoADeg        float64
	flightThrottlePct int
	showConsole       bool
	lastFPS           float64
	lastRenderMs      float64
	statusHint        string
	partCompIDs       []uint32
	hwIDs             []string
}

// NewShell initializes Aperture's multi-file .stk UI and constructs a headless
// *stk.App ready for deterministic StepFrame tests or live window launch.
func NewShell(ctrl *uiapp.Controller, devDir string, lightTheme bool, onCommand func(string)) (*Shell, error) {
	proj, err := LoadProject(devDir)
	if err != nil {
		return nil, fmt.Errorf("stkui: load project: %w", err)
	}
	s := &Shell{
		proj:              proj,
		ctrl:              ctrl,
		vp:                newViewportEngine(ctrl),
		onCommand:         onCommand,
		dark:              !lightTheme,
		activeTool:        "select",
		activeSwatch:      "white",
		physAoADeg:        4.0,
		flightThrottlePct: 72,
		statusHint:        "Ready",
	}
	s.wireViewportCallbacks()
	s.centerCameraOnAircraft()
	if ctrl != nil && ctrl.IsStartScreenOpen() {
		s.showProjectHub = true
	}
	s.actions = s.buildActions()
	a, err := stk.NewApp(s.buildAppConfig("Aperture - Industrial Aerospace Engineering IDE", 1440, 900))
	if err != nil {
		s.vp.Close()
		return nil, fmt.Errorf("stkui: init app: %w", err)
	}
	s.app = a
	s.syncState()
	return s, nil
}

// Run launches Aperture's native desktop window using santokki/stk.Run.
func Run(cfg RunConfig) error {
	if cfg.WidthDp <= 0 {
		cfg.WidthDp = 1440
	}
	if cfg.HeightDp <= 0 {
		cfg.HeightDp = 900
	}
	if strings.TrimSpace(cfg.Title) == "" {
		cfg.Title = "Aperture - Industrial Aerospace Engineering IDE"
	}

	var liveApp *stk.App
	ctrl, err := uiapp.NewControllerWithOptions(func() {
		if liveApp != nil {
			liveApp.Invalidate()
		}
	}, uiapp.ControllerOptions{
		AsyncEvoInit:    true,
		CustomGPUName:   cfg.GPUName,
		CustomGPUVRAMGB: cfg.GPUVRAMGB,
	})
	if err != nil {
		return fmt.Errorf("stkui: controller init: %w", err)
	}
	defer ctrl.Close()

	ctrl.ShowLeftDock = false
	ctrl.ShowRightDock = true
	ctrl.ShowBottomDock = false
	if cfg.RefAircraft != "" && !strings.EqualFold(strings.TrimSpace(cfg.RefAircraft), "f16") {
		_ = ctrl.LoadReferenceAircraft(strings.ToLower(strings.TrimSpace(cfg.RefAircraft)))
	}
	if cfg.OpenPath != "" {
		_ = ctrl.OpenLocalProject(cfg.OpenPath, "")
	}
	if ctrl.Scene() == nil {
		ctrl.RefreshLivePhysics(context.Background())
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.FitBBox(sc.Primary.BBox)
		}
	}

	proj, err := LoadProject(cfg.DevDir)
	if err != nil {
		return fmt.Errorf("stkui: load project: %w", err)
	}

	s := &Shell{
		proj:              proj,
		ctrl:              ctrl,
		vp:                newViewportEngine(ctrl),
		onCommand:         cfg.OnCommand,
		dark:              !cfg.LightTheme,
		activeTool:        "select",
		showProjectHub:    cfg.StartHub,
		showCmdPalette:    os.Getenv("APERTURE_STK_PALETTE") == "1",
		showHardwareModal: os.Getenv("APERTURE_STK_HW") == "1",
		showCtxMenu:       os.Getenv("APERTURE_STK_CTX") == "1",
		ctxMenuX:          420,
		ctxMenuY:          320,
		activeTopMenu:     os.Getenv("APERTURE_STK_MENU"),
		activeSwatch:      "white",
		physAoADeg:        4.0,
		flightThrottlePct: 72,
		statusHint:        "Ready",
	}
	s.wireViewportCallbacks()
	s.centerCameraOnAircraft()
	if os.Getenv("APERTURE_STK_EXPLORER") == "1" {
		ctrl.ShowLeftDock = true
	}
	if os.Getenv("APERTURE_STK_QUAD") == "1" {
		s.viewLayoutIdx = 1
		ctrl.SetViewportLayoutMode(uiapp.ViewModeQuadCAD)
	}
	if os.Getenv("APERTURE_STK_SCREEN") == "studio" {
		s.workspaceIdx = 1
		s.applyWorkspaceSideEffects(1)
	}
	if os.Getenv("APERTURE_STK_UNDERNEATH") == "1" {
		ctrl.Camera.PitchRad = -0.42
		ctrl.MarkDirty(uiapp.DirtyCamera)
	}
	defer s.vp.Close()
	s.actions = s.buildActions()
	s.syncState()

	appCfg := s.buildAppConfig(cfg.Title, cfg.WidthDp, cfg.HeightDp)
	appCfg.OnStart = func(a *stk.App) {
		liveApp = a
		s.app = a
		s.syncState()
	}
	return stk.Run(appCfg)
}

func (s *Shell) buildAppConfig(title string, widthDp, heightDp float32) stk.AppConfig {
	return stk.AppConfig{
		Title:         title,
		WidthDp:       widthDp,
		HeightDp:      heightDp,
		LightTheme:    !s.dark,
		LiveHUDHz:     240,
		Project:       s.proj,
		InitialScreen: ScreenShell,
		OnAction: func(a *stk.App, ev stk.Event) {
			s.app = a
			if fn, ok := s.actions[ev.Action]; ok && fn != nil {
				fn(ev)
			}
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		},
		OnChange: func(a *stk.App, ev stk.Event) {
			s.app = a
			if fn, ok := s.actions[ev.Action]; ok && fn != nil {
				fn(ev)
			}
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		},
		OnViewportRender: func(a *stk.App, _ string, physW, physH int, pxPerDp float32) stk.ViewportFrame {
			s.app = a
			if s.ctrl != nil {
				// Keep 3D orbit pivot dead-center on the aircraft mesh centroid
				// with zero artificial NDC horizontal/vertical offset.
				s.ctrl.Camera.OffsetX = 0
				s.ctrl.Camera.OffsetY = 0
			}
			frame, fps, renderMs := s.vp.render(physW, physH, s.dark)
			if fps >= 1.0 {
				s.lastFPS = fps
			}
			if renderMs > 0 {
				s.lastRenderMs = renderMs
			}
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
			return frame
		},
		OnViewportPointer: func(a *stk.App, _ string, ev stk.PointerEvent) {
			s.vp.onPointer(a, ev)
		},
		OnViewportScroll: func(a *stk.App, _ string, ev stk.ScrollEvent) {
			s.vp.onScroll(a, ev)
		},
		OnViewportKey: func(a *stk.App, _ string, ev stk.KeyEvent) {
			s.handleKey(a, ev)
		},
		OnKey: func(a *stk.App, ev stk.KeyEvent) {
			s.handleKey(a, ev)
		},
		OnClosing: func(a *stk.App) bool {
			if s.ctrl != nil && s.ctrl.Dirty() && !s.showQuitModal {
				s.OpenQuitModal()
				s.syncState()
				if a != nil {
					a.Invalidate()
				}
				return false
			}
			return true
		},
		OnClose: func(*stk.App) {
			s.vp.Close()
		},
	}
}

// App returns the underlying self-contained *stk.App.
func (s *Shell) App() *stk.App {
	if s == nil {
		return nil
	}
	return s.app
}

// Project returns the underlying multi-file *stk.Project.
func (s *Shell) Project() *stk.Project {
	if s == nil {
		return nil
	}
	return s.proj
}

// SetOnQuit configures the quit confirmation callback (save=true saves first).
func (s *Shell) SetOnQuit(fn func(save bool)) {
	if s != nil {
		s.onQuit = fn
	}
}

// OpenQuitModal displays the glass Confirm Quit modal.
func (s *Shell) OpenQuitModal() {
	if s != nil {
		s.showQuitModal = true
		s.showHardwareModal = false
		s.showCmdPalette = false
	}
}

// OpenCmdPalette toggles the glass Command Palette modal.
func (s *Shell) OpenCmdPalette() {
	if s != nil {
		s.showCmdPalette = !s.showCmdPalette
		if s.showCmdPalette {
			s.showHardwareModal = false
			s.showQuitModal = false
		}
	}
}

// ActiveScreen returns the currently active screen name in *stk.Project.
func (s *Shell) ActiveScreen() string {
	if s == nil {
		return ScreenDesign
	}
	if s.showProjectHub {
		return ScreenProjectHub
	}
	if s.workspaceIdx >= 0 && s.workspaceIdx < len(WorkspaceScreens) {
		return WorkspaceScreens[s.workspaceIdx]
	}
	return ScreenDesign
}

// SetActiveScreen switches the active screen by name (one of AllScreens).
func (s *Shell) SetActiveScreen(name string) {
	if s == nil {
		return
	}
	if name == ScreenProjectHub {
		s.showProjectHub = true
		s.syncState()
		return
	}
	s.showProjectHub = false
	for i, sc := range WorkspaceScreens {
		if sc == name {
			s.workspaceIdx = i
			s.applyWorkspaceSideEffects(i)
			s.syncState()
			return
		}
	}
}

// SetDarkTheme switches the shell and underlying *stk.App between Dark and Light themes.
func (s *Shell) SetDarkTheme(dark bool) {
	if s == nil {
		return
	}
	s.dark = dark
	if s.app != nil {
		s.app.SetDarkTheme(dark)
	}
	s.syncState()
}

// Close releases GPU resources held by the shell.
func (s *Shell) Close() {
	if s == nil {
		return
	}
	if s.app != nil {
		s.app.Close()
	}
	if s.vp != nil {
		s.vp.Close()
	}
}

// ComputeCameraOffsetX returns the normalized NDC horizontal camera center
// shift that keeps the 3D origin and orbit pivot dead-center in the
// unobstructed canvas between floating left and right docks.
func ComputeCameraOffsetX(leftDockPx, rightDockPx, physW int) float64 {
	if physW <= 0 {
		return 0
	}
	off := -float64(rightDockPx-leftDockPx) / float64(2*physW)
	if off < -0.45 {
		return -0.45
	}
	if off > 0.45 {
		return 0.45
	}
	return off
}

func (s *Shell) syncState() {
	if s == nil || s.proj == nil {
		return
	}
	st := s.proj.State()
	if st == nil {
		return
	}

	active := s.ActiveScreen()
	st["isDesign"] = active == ScreenDesign
	st["isStudio"] = active == ScreenStudio
	st["isSimulate"] = active == ScreenSimulate
	st["isFlight"] = active == ScreenFlight
	st["isOptimize"] = active == ScreenOptimize
	st["isRelease"] = active == ScreenRelease
	st["isProjectHub"] = active == ScreenProjectHub

	st["workspaceIdx"] = s.workspaceIdx
	st["inspectorTab"] = s.inspectorTab
	st["isTabProps"] = s.inspectorTab == 0
	st["isTabAirfoil"] = s.inspectorTab == 1
	st["isTabPaint"] = s.inspectorTab == 2
	st["isTabMoving"] = s.inspectorTab == 3
	st["isTabPhys"] = s.inspectorTab == 4
	st["viewLayoutIdx"] = s.viewLayoutIdx
	st["shadingIdx"] = s.shadingIdx
	st["studioModeIdx"] = s.studioModeIdx
	st["studioEnvIdx"] = s.studioEnvIdx
	st["simTabIdx"] = s.simTabIdx
	st["fbwModeIdx"] = s.fbwModeIdx
	st["optObjectiveIdx"] = s.optObjectiveIdx
	st["releaseTabIdx"] = s.releaseTabIdx
	st["hwCategoryIdx"] = s.hwCategoryIdx

	st["showHardwareModal"] = s.showHardwareModal
	st["showQuitModal"] = s.showQuitModal
	st["showCmdPalette"] = s.showCmdPalette
	st["showCtxMenu"] = s.showCtxMenu
	st["ctxMenuOnPart"] = s.ctxMenuOnPart
	st["ctxMenuX"] = s.ctxMenuX
	st["ctxMenuY"] = s.ctxMenuY
	st["showMenuFile"] = s.activeTopMenu == "file"
	st["showMenuEdit"] = s.activeTopMenu == "edit"
	st["showMenuView"] = s.activeTopMenu == "view"
	st["showMenuAircraft"] = s.activeTopMenu == "aircraft"
	st["showMenuTools"] = s.activeTopMenu == "tools"
	st["menuFileActive"] = s.activeTopMenu == "file"
	st["menuEditActive"] = s.activeTopMenu == "edit"
	st["menuViewActive"] = s.activeTopMenu == "view"
	st["menuAircraftActive"] = s.activeTopMenu == "aircraft"
	st["menuToolsActive"] = s.activeTopMenu == "tools"
	st["swatchWhiteActive"] = s.activeSwatch == "white"
	st["swatchGreyActive"] = s.activeSwatch == "grey"
	st["swatchObsidianActive"] = s.activeSwatch == "obsidian"
	st["swatchOrangeActive"] = s.activeSwatch == "orange"
	st["swatchBlueActive"] = s.activeSwatch == "blue"
	st["swatchGreenActive"] = s.activeSwatch == "green"
	st["showBottomConsole"] = s.showConsole
	st["consoleActive"] = s.showConsole
	st["statusHint"] = s.statusHint

	st["toolSelectActive"] = s.activeTool == "select"
	st["toolMoveActive"] = s.activeTool == "move"
	st["toolRotateActive"] = s.activeTool == "rotate"
	st["toolScaleActive"] = s.activeTool == "scale"
	st["toolMeasureActive"] = s.activeTool == "measure"
	st["toolSectionActive"] = s.activeTool == "section"

	if s.lastFPS >= 1.0 && s.lastRenderMs > 0 {
		st["fpsLabel"] = fmt.Sprintf("%.0f FPS · %.1f ms", s.lastFPS, s.lastRenderMs)
	} else if s.lastFPS >= 1.0 {
		st["fpsLabel"] = fmt.Sprintf("%.0f FPS", s.lastFPS)
	} else if s.lastRenderMs > 0 {
		st["fpsLabel"] = fmt.Sprintf("%.1f ms", s.lastRenderMs)
	} else {
		st["fpsLabel"] = "LIVE"
	}

	if s.dark {
		st["themeLabel"] = "Light"
	} else {
		st["themeLabel"] = "Dark"
	}
	if u := s.unitSys.String(); u != "" {
		st["unitsLabel"] = u
	}

	if s.ctrl == nil {
		return
	}
	st["showExplorer"] = s.ctrl.ShowLeftDock
	st["showInspector"] = s.ctrl.ShowRightDock
	st["aeroActive"] = s.ctrl.IsIntentBarOpen()
	st["showCGNP"] = s.ctrl.CGNPOverlayVisible()
	st["showGizmo"] = s.ctrl.GizmoOverlayVisible()
	st["xrayActive"] = s.ctrl.Shading == swrast.ShadingXRay
	st["flightRunning"] = s.ctrl.LiveFlyActive
	if s.ctrl.ActiveLivery != nil && strings.TrimSpace(s.ctrl.ActiveLivery.Name) != "" {
		st["liveryName"] = strings.TrimSpace(s.ctrl.ActiveLivery.Name)
	} else {
		st["liveryName"] = "Standard Factory Finish"
	}

	if name := strings.TrimSpace(s.ctrl.ActiveAircraftShortName()); name != "" {
		st["aircraftName"] = name
		st["aircraftTitle"] = name
	}
	if gpuLbl := strings.TrimSpace(s.ctrl.RenderBackendLabel); gpuLbl != "" {
		st["gpuLabel"] = gpuLbl
	}
	if s.ctrl.HasMultiSelection() {
		st["selectedPartName"] = fmt.Sprintf("%d parts selected", s.ctrl.SelectionCount())
	} else if selLbl := strings.TrimSpace(s.ctrl.SelectedComponentLabel()); selLbl != "" {
		st["selectedPartName"] = selLbl
	} else {
		st["selectedPartName"] = "Aircraft"
	}

	st["aileronDeg"] = int(math.Round(s.ctrl.AileronDeg))
	st["elevatorDeg"] = int(math.Round(s.ctrl.ElevatorDeg))
	st["rudderDeg"] = int(math.Round(s.ctrl.RudderDeg))
	st["flapDeg"] = int(math.Round(s.ctrl.FlapDeg))
	st["aileronLabel"] = fmt.Sprintf("%+.0f deg", s.ctrl.AileronDeg)
	st["elevatorLabel"] = fmt.Sprintf("%+.0f deg", s.ctrl.ElevatorDeg)
	st["rudderLabel"] = fmt.Sprintf("%+.0f deg", s.ctrl.RudderDeg)
	st["flapLabel"] = fmt.Sprintf("%.0f deg", s.ctrl.FlapDeg)

	machPct := int(math.Round(s.ctrl.AeroMach * 100.0))
	if machPct < 15 {
		machPct = 15
	} else if machPct > 220 {
		machPct = 220
	}
	st["simMachPct"] = machPct
	st["physMachLabel"] = fmt.Sprintf("M %.2f", float64(machPct)/100.0)
	st["simAoADeg"] = int(math.Round(s.physAoADeg))
	st["physAoALabel"] = fmt.Sprintf("%+.1f deg", s.physAoADeg)
	st["flightThrottlePct"] = s.flightThrottlePct

	if ft := s.ctrl.LiveFlightTelemetrySnapshot(); ft.AirspeedKts > 0 || s.ctrl.LiveFlyActive {
		st["flightSpeedKts"] = fmt.Sprintf("%.0f kts", ft.AirspeedKts)
		st["flightAltFt"] = fmt.Sprintf("%.0f ft", ft.AltFt)
		st["flightMach"] = fmt.Sprintf("M %.2f", ft.Mach)
		st["flightGLoad"] = fmt.Sprintf("%.1f G", ft.GLoad)
	}
	if evoSnap := s.ctrl.EvoSnapshot(); evoSnap.Generations > 0 {
		st["optRunning"] = evoSnap.Running
		curGen := 0
		if evoSnap.Result != nil {
			curGen = len(evoSnap.Result.History)
		}
		st["optGenLabel"] = fmt.Sprintf("Gen %d / %d", curGen, evoSnap.Generations)
		if evoSnap.Result != nil && evoSnap.Result.Best.ScalarScore > 0 {
			st["optBestScore"] = fmt.Sprintf("Score %.2f", evoSnap.Result.Best.ScalarScore)
		}
	}

	fuelPct := int(math.Round(s.ctrl.FuelFraction * 100))
	if fuelPct < 0 {
		fuelPct = 0
	} else if fuelPct > 100 {
		fuelPct = 100
	}
	st["fuelFractionPct"] = fuelPct

	var wingSpanM float64
	ac, hwLayout := s.ctrl.ActiveAircraftForPhysics()
	if ac != nil {
		partCount := len(ac.Geometry.Fuselages) + len(ac.Geometry.Wings) + len(ac.Geometry.Nacelles)
		st["partCountLabel"] = fmt.Sprintf("%d components", partCount)
		partNames := make([]string, 0, partCount)
		partIDs := make([]uint32, 0, partCount)
		var compID uint32 = 1
		for i, f := range ac.Geometry.Fuselages {
			name := strings.TrimSpace(f.Name)
			if name == "" {
				name = fmt.Sprintf("Fuselage %d", i+1)
			}
			partNames = append(partNames, name)
			partIDs = append(partIDs, compID)
			compID++
		}
		for i, w := range ac.Geometry.Wings {
			name := strings.TrimSpace(w.Name)
			if name == "" {
				name = fmt.Sprintf("Wing %d", i+1)
			}
			partNames = append(partNames, name)
			partIDs = append(partIDs, compID)
			compID++
		}
		for i, n := range ac.Geometry.Nacelles {
			name := strings.TrimSpace(n.Name)
			if name == "" {
				name = fmt.Sprintf("Nacelle %d", i+1)
			}
			partNames = append(partNames, name)
			partIDs = append(partIDs, compID)
			compID++
		}
		s.partCompIDs = partIDs
		st["partList"] = partNames

		hwNames := make([]string, 0, 8)
		hwIDs := make([]string, 0, 8)
		if hwLayout != nil {
			for _, it := range hwLayout.Items {
				lbl := strings.TrimSpace(it.Name)
				if lbl == "" {
					lbl = it.CatalogID
				}
				hwNames = append(hwNames, lbl)
				hwIDs = append(hwIDs, it.ID)
			}
		}
		if len(hwNames) == 0 {
			hwNames = append(hwNames, "Add Hardware Packaging...")
			hwIDs = append(hwIDs, "")
		}
		s.hwIDs = hwIDs
		st["hardwareList"] = hwNames
		if ac.Meta.Name != "" {
			st["aircraftTitle"] = ac.Meta.Name
		}
		st["aircraftCategory"] = formatClassification(ac.Meta.Classification)
		if len(ac.Geometry.Wings) > 0 {
			wIdx := s.activeWingIndex(ac)
			if wIdx < 0 || wIdx >= len(ac.Geometry.Wings) {
				wIdx = 0
			}
			w := ac.Geometry.Wings[wIdx]
			if len(w.Sections) >= 2 {
				span := math.Abs(w.Sections[len(w.Sections)-1].SpanY)
				if w.Symmetric {
					span *= 2
				}
				rootC := w.Sections[0].Chord
				tipC := w.Sections[len(w.Sections)-1].Chord
				if span > 0 {
					wingSpanM = span
					st["wingSpanM"] = fmt.Sprintf("%.2f m", span)
					st["propSpanVal"] = int(math.Round(span * 10.0)) // decimeters for 0.1m resolution
				}
				if rootC > 0 {
					st["rootChordM"] = fmt.Sprintf("%.2f m", rootC)
					st["propRootChordVal"] = int(math.Round(rootC * 10.0))
				}
				if rootC > 0 && tipC > 0 {
					taper := tipC / rootC
					st["taperRatio"] = fmt.Sprintf("%.2f", taper)
					st["propTaperPct"] = int(math.Round(taper * 100.0))
				}
				sweepDeg := w.Sections[0].SweepRad * 180.0 / math.Pi
				st["sweepDeg"] = fmt.Sprintf("%.1f deg", sweepDeg)
				st["propSweepDeg"] = int(math.Round(sweepDeg))
				dihedralDeg := w.Sections[0].Dihedral * 180.0 / math.Pi
				st["dihedralDeg"] = fmt.Sprintf("%.1f deg", dihedralDeg)
				st["propDihedralDeg"] = int(math.Round(dihedralDeg))
				if w.Sections[0].Airfoil.Code != "" {
					st["airfoilName"] = strings.ToUpper(w.Sections[0].Airfoil.Type) + " " + w.Sections[0].Airfoil.Code
				}
				thickPct := w.Sections[0].Airfoil.ThickMax * 100.0
				if thickPct <= 0 {
					thickPct = 12.0
				}
				camberPct := 2.0
				if w.Sections[0].Airfoil.Type == "naca4" && len(w.Sections[0].Airfoil.Code) == 4 && w.Sections[0].Airfoil.Code[0] >= '0' && w.Sections[0].Airfoil.Code[0] <= '9' {
					camberPct = float64(w.Sections[0].Airfoil.Code[0] - '0')
				}
				st["airfoilThickPct"] = int(math.Round(thickPct))
				st["airfoilCamberPct"] = int(math.Round(camberPct * 10.0))
				st["airfoilThickLabel"] = fmt.Sprintf("%.1f%%", thickPct)
				st["airfoilCamberLabel"] = fmt.Sprintf("%.1f%%", camberPct)
			}
			// Selected component origin X/Y/Z (or active wing origin)
			origin := w.OriginCAD
			sel := int(s.ctrl.SelectedComp)
			nFus := len(ac.Geometry.Fuselages)
			if sel >= 1 && sel <= nFus {
				origin = ac.Geometry.Fuselages[sel-1].OriginCAD
			} else if nIdx := sel - nFus - len(ac.Geometry.Wings) - 1; nIdx >= 0 && nIdx < len(ac.Geometry.Nacelles) {
				origin = ac.Geometry.Nacelles[nIdx].OriginCAD
			}
			st["propPosX"] = int(math.Round(origin.X * 10.0))
			st["propPosY"] = int(math.Round(origin.Y * 10.0))
			st["propPosZ"] = int(math.Round(origin.Z * 10.0))
			st["posXLabel"] = fmt.Sprintf("%.2f m", origin.X)
			st["posYLabel"] = fmt.Sprintf("%.2f m", origin.Y)
			st["posZLabel"] = fmt.Sprintf("%.2f m", origin.Z)
		}
	}

	aeroSt, massSt := s.ctrl.LiveAeroMassSnapshot()
	if aeroSt.SRefM2 > 0 {
		st["wingAreaM2"] = fmt.Sprintf("%.2f m2", aeroSt.SRefM2)
		if wingSpanM > 0 {
			st["aspectRatio"] = fmt.Sprintf("%.2f", (wingSpanM*wingSpanM)/aeroSt.SRefM2)
		}
	}
	if aeroSt.StaticMarginPct != 0 || aeroSt.XNP != 0 {
		st["staticMarginPct"] = fmt.Sprintf("%.1f%% MAC", aeroSt.StaticMarginPct)
		st["npXM"] = fmt.Sprintf("%.2f m", aeroSt.XNP)
	}
	if aeroSt.TrimCL != 0 {
		st["simCL"] = fmt.Sprintf("%.2f", aeroSt.TrimCL)
	}
	if aeroSt.TrimCD > 0 {
		st["simCD"] = fmt.Sprintf("%.4f", aeroSt.TrimCD)
		st["simLD"] = fmt.Sprintf("%.1f", aeroSt.TrimCL/aeroSt.TrimCD)
		st["ldMax"] = fmt.Sprintf("%.1f", aeroSt.TrimCL/aeroSt.TrimCD)
	}
	if massSt.MassKg > 0 {
		st["mtowKg"] = fmt.Sprintf("%.0f kg", massSt.MassKg)
		emptyKg := math.Max(0, massSt.MassKg-massSt.FuelKg-massSt.PayloadKg)
		st["emptyMassKg"] = fmt.Sprintf("%.0f kg", emptyKg)
		st["cgXM"] = fmt.Sprintf("%.2f m", massSt.CGCAD.X)
	}
}

func (s *Shell) wireViewportCallbacks() {
	if s == nil || s.vp == nil {
		return
	}
	s.vp.onRightClick = func(x, y float32, onPart bool) {
		s.activeTopMenu = ""
		s.showCtxMenu = true
		s.ctxMenuOnPart = onPart
		s.ctxMenuX = int(math.Round(float64(x)))
		s.ctxMenuY = int(math.Round(float64(y)))
		s.syncState()
	}
	s.vp.onPartPicked = func(compID uint32, multi bool) {
		s.showCtxMenu = false
		s.activeTopMenu = ""
		if s.ctrl != nil {
			if s.ctrl.HasMultiSelection() {
				s.statusHint = fmt.Sprintf("Selected %d parts", s.ctrl.SelectionCount())
			} else if compID > 0 {
				s.statusHint = "Selected " + s.ctrl.SelectedComponentLabel()
			} else {
				s.statusHint = "Selection cleared"
			}
		}
		s.syncState()
	}
	s.vp.onGizmoCommit = func(mode string, axis int, delta float64) {
		if s.commitGizmoTransform(mode, axis, delta) {
			axisName := [3]string{"X", "Y", "Z"}[axis%3]
			s.statusHint = fmt.Sprintf("Gizmo %s %s (%+.2f)", mode, axisName, delta)
			s.syncState()
		}
	}
}

func (s *Shell) centerCameraOnAircraft() {
	if s == nil || s.ctrl == nil {
		return
	}
	s.ctrl.Camera.OffsetX = 0
	s.ctrl.Camera.OffsetY = 0
	if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
		s.ctrl.Camera.Target = sc.Primary.BBox.Center()
	}
}

func (s *Shell) handleKey(a *stk.App, ev stk.KeyEvent) {
	if s == nil || !ev.Pressed {
		return
	}
	name := strings.ToLower(strings.TrimSpace(ev.Name))
	ctrlMod := ev.Modifiers.Contain(stk.ModCtrl) || ev.Modifiers.Contain(stk.ModCommand)

	switch name {
	case "escape":
		if s.showCtxMenu || s.activeTopMenu != "" || s.showCmdPalette || s.showHardwareModal || s.showQuitModal {
			s.showCtxMenu = false
			s.activeTopMenu = ""
			s.showCmdPalette = false
			s.showHardwareModal = false
			s.showQuitModal = false
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		} else if s.ctrl != nil && s.ctrl.SelectionCount() > 0 {
			s.ctrl.SetMultiSelection(nil, nil, false, true)
			s.statusHint = "Selection cleared"
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		}
		return
	case "k":
		if ctrlMod {
			s.OpenCmdPalette()
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		}
		return
	case "z":
		if ctrlMod && s.ctrl != nil {
			_ = s.ctrl.Undo()
			s.statusHint = "Undo"
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		}
		return
	case "y":
		if ctrlMod && s.ctrl != nil {
			_ = s.ctrl.Redo()
			s.statusHint = "Redo"
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		}
		return
	}

	// Suppress single-key CAD shortcuts while a modal is open.
	if s.showCmdPalette || s.showHardwareModal || s.showQuitModal {
		return
	}

	switch name {
	case "f":
		s.fitCamera()
	case "q":
		if s.ctrl != nil {
			if s.ctrl.Viewport.LayoutMode == uiapp.ViewModeQuadCAD {
				s.viewLayoutIdx = 0
				s.ctrl.SetViewportLayoutMode(uiapp.ViewModeSingle)
			} else {
				s.viewLayoutIdx = 1
				s.ctrl.SetViewportLayoutMode(uiapp.ViewModeQuadCAD)
			}
		}
	case "x":
		if s.ctrl != nil {
			s.ctrl.ToggleShadingMode(swrast.ShadingXRay)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "w":
		if s.ctrl != nil {
			s.shadingIdx = 2
			s.ctrl.ViewportShading = gpuvk.ShadingWireframe
			s.ctrl.SetShadingState(swrast.ShadingWireframeHLR, false, s.ctrl.Colormap)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "g":
		s.activeTool = "move"
		if s.ctrl != nil {
			s.ctrl.SetGizmoTool("move")
		}
	case "r":
		s.activeTool = "rotate"
		if s.ctrl != nil {
			s.ctrl.SetGizmoTool("rotate")
		}
	case "s":
		s.activeTool = "scale"
		if s.ctrl != nil {
			s.ctrl.SetGizmoTool("scale")
		}
	case "1":
		if s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetFront)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "2":
		if s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetRight)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "3":
		if s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetTop)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "7":
		if s.ctrl != nil {
			s.ctrl.Camera.Snap(camera.PresetIso)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	case "delete", "deleteforward", "backspace":
		if s.ctrl != nil && s.ctrl.DeleteSelectedIfUnlocked() {
			s.statusHint = "Deleted selected component"
		}
	default:
		return
	}
	s.syncState()
	if a != nil {
		a.Invalidate()
	}
}

func formatClassification(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ga", "general_aviation", "light_aircraft":
		return "General Aviation"
	case "airliner", "transport", "commercial":
		return "Commercial Airliner"
	case "uav", "drone", "hale", "male":
		return "Unmanned Aerial Vehicle"
	case "bwb", "blended_wing":
		return "Blended Wing Body"
	case "rocket", "sounding_rocket", "launch_vehicle":
		return "Sounding Rocket"
	case "fighter", "tactical", "supersonic":
		return "Supersonic Aircraft"
	case "business_jet", "bizjet":
		return "Business Jet"
	case "glider", "sailplane":
		return "Sailplane"
	case "":
		return "Aircraft"
	default:
		s := strings.ReplaceAll(strings.TrimSpace(raw), "_", " ")
		if len(s) > 0 {
			return strings.ToUpper(s[:1]) + s[1:]
		}
		return "Aircraft"
	}
}
