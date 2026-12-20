package stkui

import (
	"context"
	"fmt"
	"math"
	"strings"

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
	showConsole       bool
	lastFPS           float64
	statusHint        string
}

// NewShell initializes Aperture's multi-file .stk UI and constructs a headless
// *stk.App ready for deterministic StepFrame tests or live window launch.
func NewShell(ctrl *uiapp.Controller, devDir string, lightTheme bool, onCommand func(string)) (*Shell, error) {
	proj, err := LoadProject(devDir)
	if err != nil {
		return nil, fmt.Errorf("stkui: load project: %w", err)
	}
	s := &Shell{
		proj:       proj,
		ctrl:       ctrl,
		vp:         newViewportEngine(ctrl),
		onCommand:  onCommand,
		dark:       !lightTheme,
		activeTool: "select",
		statusHint: "Ready",
	}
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
		proj:           proj,
		ctrl:           ctrl,
		vp:             newViewportEngine(ctrl),
		onCommand:      cfg.OnCommand,
		dark:           !cfg.LightTheme,
		activeTool:     "select",
		showProjectHub: cfg.StartHub,
		statusHint:     "Ready",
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
			if pxPerDp <= 0 {
				pxPerDp = 1
			}
			leftDockPx := 0
			rightDockPx := 0
			if s.ctrl != nil {
				if s.ctrl.ShowLeftDock {
					leftDockPx = int(math.Round(float64(312 * pxPerDp)))
				} else if s.ActiveScreen() == ScreenDesign {
					leftDockPx = int(math.Round(float64(58 * pxPerDp)))
				}
				if s.ctrl.ShowRightDock {
					rightDockPx = int(math.Round(float64(324 * pxPerDp)))
				}
				s.ctrl.Camera.OffsetX = ComputeCameraOffsetX(leftDockPx, rightDockPx, physW)
			}
			frame, fps := s.vp.render(physW, physH, s.dark)
			s.lastFPS = fps
			s.syncState()
			return frame
		},
		OnViewportPointer: func(a *stk.App, _ string, ev stk.PointerEvent) {
			s.vp.onPointer(a, ev)
		},
		OnViewportScroll: func(a *stk.App, _ string, ev stk.ScrollEvent) {
			s.vp.onScroll(a, ev)
		},
		OnViewportKey: func(a *stk.App, _ string, ev stk.KeyEvent) {
			if !ev.Pressed {
				return
			}
			switch strings.ToLower(ev.Name) {
			case "k":
				if ev.Modifiers.Contain(stk.ModCtrl) {
					s.OpenCmdPalette()
					s.syncState()
					if a != nil {
						a.Invalidate()
					}
				}
			case "escape":
				if s.showCmdPalette || s.showHardwareModal || s.showQuitModal {
					s.showCmdPalette = false
					s.showHardwareModal = false
					s.showQuitModal = false
					s.syncState()
					if a != nil {
						a.Invalidate()
					}
				}
			case "f":
				s.fitCamera()
				if a != nil {
					a.Invalidate()
				}
			}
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
	st["showBottomConsole"] = s.showConsole
	st["consoleActive"] = s.showConsole
	st["statusHint"] = s.statusHint

	st["toolSelectActive"] = s.activeTool == "select"
	st["toolMoveActive"] = s.activeTool == "move"
	st["toolRotateActive"] = s.activeTool == "rotate"
	st["toolScaleActive"] = s.activeTool == "scale"
	st["toolMeasureActive"] = s.activeTool == "measure"
	st["toolSectionActive"] = s.activeTool == "section"

	if s.lastFPS >= 1.0 {
		st["fpsLabel"] = fmt.Sprintf("%.0f FPS", s.lastFPS)
	} else {
		st["fpsLabel"] = "Idle"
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
	st["showCGNP"] = s.ctrl.CGNPOverlayVisible()
	st["showGizmo"] = s.ctrl.GizmoOverlayVisible()
	st["xrayActive"] = s.ctrl.Shading == swrast.ShadingXRay
	st["flightRunning"] = s.ctrl.LiveFlyActive

	if name := strings.TrimSpace(s.ctrl.ActiveAircraftShortName()); name != "" {
		st["aircraftName"] = name
		st["aircraftTitle"] = name
	}
	if gpuLbl := strings.TrimSpace(s.ctrl.RenderBackendLabel); gpuLbl != "" {
		st["gpuLabel"] = gpuLbl
	}
	if selLbl := strings.TrimSpace(s.ctrl.SelectedComponentLabel()); selLbl != "" {
		st["selectedPartName"] = selLbl
	}

	fuelPct := int(math.Round(s.ctrl.FuelFraction * 100))
	if fuelPct < 0 {
		fuelPct = 0
	} else if fuelPct > 100 {
		fuelPct = 100
	}
	st["fuelFractionPct"] = fuelPct

	ac, _ := s.ctrl.ActiveAircraftForPhysics()
	if ac != nil {
		partCount := len(ac.Geometry.Fuselages) + len(ac.Geometry.Wings) + len(ac.Geometry.Nacelles)
		st["partCountLabel"] = fmt.Sprintf("%d components", partCount)
		if ac.Meta.Name != "" {
			st["aircraftTitle"] = ac.Meta.Name
		}
		if len(ac.Geometry.Wings) > 0 {
			w := ac.Geometry.Wings[0]
			if len(w.Sections) >= 2 {
				span := math.Abs(w.Sections[len(w.Sections)-1].SpanY)
				if w.Symmetric {
					span *= 2
				}
				rootC := w.Sections[0].Chord
				tipC := w.Sections[len(w.Sections)-1].Chord
				if span > 0 {
					st["wingSpanM"] = fmt.Sprintf("%.2f m", span)
				}
				if rootC > 0 && tipC > 0 {
					st["taperRatio"] = fmt.Sprintf("%.2f", tipC/rootC)
				}
				sweepDeg := w.Sections[0].SweepRad * 180.0 / math.Pi
				if sweepDeg != 0 {
					st["sweepDeg"] = fmt.Sprintf("%.1f deg", sweepDeg)
				}
				if w.Sections[0].Airfoil.Code != "" {
					st["airfoilName"] = strings.ToUpper(w.Sections[0].Airfoil.Type) + " " + w.Sections[0].Airfoil.Code
				}
			}
		}
	}

	aeroSt, massSt := s.ctrl.LiveAeroMassSnapshot()
	if aeroSt.SRefM2 > 0 {
		st["wingAreaM2"] = fmt.Sprintf("%.2f m2", aeroSt.SRefM2)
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
