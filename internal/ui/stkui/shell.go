package stkui

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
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
	proj         *stk.Project
	app          *stk.App
	liveApp      atomic.Pointer[stk.App]
	ctrl         *uiapp.Controller
	vp           *viewportEngine
	onCommand    func(cmd string)
	onQuit       func(save bool)
	customOnQuit bool
	forceQuit    bool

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
	showProjectHub       bool
	coreLoopFocus        bool
	showHardwareModal    bool
	showQuitModal        bool
	showSaveAsModal      bool
	saveAsPath           string
	pendingQuitAfterSave bool
	showCmdPalette       bool
	showCtxMenu          bool
	ctxMenuOnPart        bool
	ctxMenuX             int
	ctxMenuY             int
	activeTopMenu        string // "", "file", "edit", "view", "aircraft", "tools"
	activeSwatch         string
	physAoADeg           float64
	flightThrottlePct    int
	lastFlightStep       time.Time
	lastFPS              float64
	lastRenderMs         float64
	statusHint           string
	asyncHintMu          sync.Mutex
	pendingHint          string
	hasPendingHint       bool
	partCompIDs          []uint32
	hwIDs                []string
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
	s.onQuit = s.defaultOnQuit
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
	s.liveApp.Store(a)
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
	refTrim := strings.ToLower(strings.TrimSpace(cfg.RefAircraft))
	startBlank := refTrim == "" || refTrim == "blank" || refTrim == "new_blank"
	ctrl, err := uiapp.NewControllerWithOptions(func() {
		if liveApp != nil {
			liveApp.Invalidate()
		}
	}, uiapp.ControllerOptions{
		AsyncEvoInit:    true,
		CustomGPUName:   cfg.GPUName,
		CustomGPUVRAMGB: cfg.GPUVRAMGB,
		StartBlank:      startBlank,
	})
	if err != nil {
		return fmt.Errorf("stkui: controller init: %w", err)
	}
	defer ctrl.Close()

	ctrl.ShowLeftDock = false
	ctrl.ShowRightDock = true
	ctrl.ShowBottomDock = false
	if !startBlank && strings.TrimSpace(cfg.OpenPath) == "" && refTrim != "" {
		_ = ctrl.LoadReferenceAircraft(refTrim)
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
	s.onQuit = s.defaultOnQuit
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
		s.liveApp.Store(a)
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
		Project:       s.proj,
		InitialScreen: ScreenShell,
		OnAction: func(a *stk.App, ev stk.Event) {
			s.app = a
			s.liveApp.Store(a)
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
			s.liveApp.Store(a)
			if fn, ok := s.actions[ev.Action]; ok && fn != nil {
				fn(ev)
			}
			s.syncState()
			if a != nil {
				a.Invalidate()
			}
		},
		OnViewportRender: func(a *stk.App, id string, physW, physH int, pxPerDp float32) stk.ViewportFrame {
			s.app = a
			s.liveApp.Store(a)
			if id == "cse" {
				return s.renderCSECanvas(physW, physH)
			}
			if s.ctrl != nil {
				// Keep 3D orbit pivot dead-center on the aircraft mesh centroid
				// with zero artificial NDC horizontal/vertical offset.
				s.ctrl.Camera.OffsetX = 0
				s.ctrl.Camera.OffsetY = 0
				s.sanitizeCameraState(physW, physH)
				if s.ctrl.LiveFlyActive {
					now := time.Now()
					dt := 1.0 / 60.0
					if !s.lastFlightStep.IsZero() {
						dt = now.Sub(s.lastFlightStep).Seconds()
						if dt < 1.0/240.0 {
							dt = 1.0 / 240.0
						} else if dt > 0.05 {
							dt = 0.05
						}
					}
					s.lastFlightStep = now
					s.ctrl.StepLiveFlight(dt)
				} else if !s.lastFlightStep.IsZero() {
					s.lastFlightStep = time.Time{}
				}
			}
			frame, fps, renderMs := s.vp.render(physW, physH, s.dark)
			if fps >= 1.0 {
				s.lastFPS = fps
			}
			if renderMs > 0 {
				s.lastRenderMs = renderMs
			}
			s.syncState()
			if a != nil && s.needsContinuousRedraw() {
				a.Invalidate()
			}
			return frame
		},
		OnViewportPointer: func(a *stk.App, id string, ev stk.PointerEvent) {
			if id == "cse" {
				s.handleCSECanvasPointer(a, ev)
				return
			}
			s.vp.onPointer(a, ev)
		},
		OnViewportScroll: func(a *stk.App, id string, ev stk.ScrollEvent) {
			if id == "cse" {
				s.handleCSECanvasScroll(a, ev)
				return
			}
			s.vp.onScroll(a, ev)
		},
		OnKey: func(a *stk.App, ev stk.KeyEvent) {
			s.handleKey(a, ev)
		},
		OnClosing: func(a *stk.App) bool {
			if s.forceQuit {
				return true
			}
			if s.ctrl != nil && s.ctrl.Dirty() && !s.showQuitModal && !s.isUnsavedModalOpen() {
				s.requestQuit()
				s.syncState()
				if a != nil {
					a.Invalidate()
				}
				return false
			}
			return true
		},
		OnClose: func(*stk.App) {
			s.cleanupInspectorAndTreeState()
			s.cleanupCSEAndShapeState()
			s.cleanupDialogState()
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
		s.customOnQuit = fn != nil
	}
}

func (s *Shell) defaultOnQuit(save bool) {
	if save && s.ctrl != nil {
		_ = s.saveProject(true)
		return
	}
	s.forceQuit = true
	if s.app != nil {
		s.app.Close()
	}
}

func (s *Shell) openSaveAsModal(quitAfter bool) {
	if s == nil {
		return
	}
	s.closePopups()
	s.showSaveAsModal = true
	s.pendingQuitAfterSave = quitAfter
	s.showQuitModal = false
	s.showHardwareModal = false
	s.showCmdPalette = false
	if strings.TrimSpace(s.saveAsPath) == "" && s.ctrl != nil {
		s.saveAsPath = filepath.Join(uiapp.DefaultProjectsDir(), s.ctrl.DefaultProjectSaveName())
	}
	s.statusHint = "Choose save path (.aperture)"
}

func (s *Shell) saveProject(quitAfter bool) bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	if !s.ctrl.HasProjectPath() {
		saved := s.saveProjectAsDialog(quitAfter)
		s.dispatch("save_as")
		return saved
	}
	dest, err := s.ctrl.SaveActiveProject(context.Background())
	if err != nil {
		s.setStatusToast("error", fmt.Sprintf("Save failed: %v", err))
		return false
	}
	s.setStatusToast("ok", "Saved "+filepath.Base(dest))
	s.dispatch("save_project")
	if quitAfter {
		s.performQuitNow()
	}
	return true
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
	s.cleanupInspectorAndTreeState()
	s.cleanupCSEAndShapeState()
	s.cleanupDialogState()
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

	s.asyncHintMu.Lock()
	if s.hasPendingHint {
		s.statusHint = s.pendingHint
		s.hasPendingHint = false
	}
	s.asyncHintMu.Unlock()

	st["showHardwareModal"] = s.showHardwareModal
	st["showQuitModal"] = s.showQuitModal
	st["showSaveAsModal"] = s.showSaveAsModal
	st["saveAsPath"] = s.saveAsPath
	st["showCmdPalette"] = s.showCmdPalette
	st["showCtxMenu"] = s.showCtxMenu
	st["ctxMenuOnPart"] = s.ctxMenuOnPart
	st["ctxMenuX"] = s.ctxMenuX
	st["ctxMenuY"] = s.ctxMenuY
	st["showMenuFile"] = s.activeTopMenu == "file"
	st["showMenuEdit"] = s.activeTopMenu == "edit"
	st["showMenuView"] = s.activeTopMenu == "view"
	st["showMenuTools"] = s.activeTopMenu == "tools"
	st["menuFileActive"] = s.activeTopMenu == "file"
	st["menuEditActive"] = s.activeTopMenu == "edit"
	st["menuViewActive"] = s.activeTopMenu == "view"
	st["menuToolsActive"] = s.activeTopMenu == "tools"
	st["swatchWhiteActive"] = s.activeSwatch == "white"
	st["swatchGreyActive"] = s.activeSwatch == "grey"
	st["swatchObsidianActive"] = s.activeSwatch == "obsidian"
	st["swatchOrangeActive"] = s.activeSwatch == "orange"
	st["swatchBlueActive"] = s.activeSwatch == "blue"
	st["swatchGreenActive"] = s.activeSwatch == "green"
	st["statusHint"] = s.statusHint
	s.syncDialogAndToastState(st)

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
	st["showExplorer"] = s.ctrl.ShowLeftDock && !s.ctrl.ShowLoopEditor
	st["showInspector"] = s.ctrl.ShowRightDock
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
		partNames := make([]string, 0, partCount)
		partIDs := make([]uint32, 0, partCount)
		var compID uint32 = 1
		for i, f := range ac.Geometry.Fuselages {
			if f.IsCanopy() {
				compID++
				continue
			}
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
		st["partCountLabel"] = fmt.Sprintf("%d components", len(partIDs))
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
	s.syncInspectorAndTreeState()
	s.syncCSEAndShapeState()
	s.syncCoreLoopFocusState(st)
	s.syncCameraGuardState(st)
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
	s.vp.onDoubleClick = func(_ uint32) {
		s.syncState()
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
