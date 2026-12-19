package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"weak"

	"github.com/NullPunktsystems/santokki/layout"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
	tracebridge "github.com/NullPunktsystems/Aperture/pkg/bridge/trace"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/prop/rotorcraft"
	"github.com/NullPunktsystems/Aperture/pkg/script"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type shellWave5State struct {
	mu        sync.Mutex
	inited    bool
	tutorials *panels.TutorialsPanel
	dndRouter *DnDRouter
	backend   RenderBackendSelection
}

var (
	shellW5Mu  sync.Mutex
	shellW5Map = make(map[weak.Pointer[ideShell]]*shellWave5State)
)

func (s *ideShell) wave5State() *shellWave5State {
	if s == nil {
		return nil
	}
	wp := weak.Make(s)
	shellW5Mu.Lock()
	st, ok := shellW5Map[wp]
	if !ok {
		tut := panels.NewTutorialsPanel(s.ctrl)
		// Default to calm/dismissed on startup so existing headless layout & visual tests
		// remain 100% deterministic until toggled via Help / Command Palette (#151).
		tut.Dismiss()
		st = &shellWave5State{
			tutorials: tut,
			backend:   SelectDefaultRenderBackend(),
		}
		shellW5Map[wp] = st
		runtime.AddCleanup(s, func(w weak.Pointer[ideShell]) {
			shellW5Mu.Lock()
			old := shellW5Map[w]
			delete(shellW5Map, w)
			shellW5Mu.Unlock()
			if old != nil && old.dndRouter != nil {
				old.dndRouter.Close()
			}
		}, wp)
	}
	shellW5Mu.Unlock()
	return st
}

// initWave5Seams binds Gongjang-core v1.30.0 cross-OS GPU backend selection,
// the bounded asynchronous OS drag-and-drop router, and guided onboarding (#149-#155).
func (s *ideShell) initWave5Seams() {
	if s == nil || s.ctrl == nil {
		return
	}
	st := s.wave5State()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.inited {
		return
	}
	st.inited = true

	if strings.TrimSpace(s.ctrl.RenderBackendLabel) == "" {
		s.ctrl.RenderBackendLabel = s.ctrl.FormatRenderBackendLabel(st.backend.StatusLabel)
	}

	var mp *panels.MissionPanel
	if s.registry != nil {
		mp, _ = s.registry["mission_perf"].(*panels.MissionPanel)
	}
	invalidate := func() {
		s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtySceneGeom)
		if s.w != nil {
			s.w.Invalidate()
		}
	}
	handlers := NewControllerDropHandlers(s.ctrl, mp, invalidate)
	handlers.OnDropDone = func(drop ValidatedDrop, err error) {
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				s.ctrl.LogConsole("DND", "Rejected dropped file %s: %v", filepath.Base(drop.CleanPath), err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Drop rejected: %v", err), 5*time.Second)
			}
			return
		}
		s.ctrl.LogConsole("DND", "Imported %s (%s)", filepath.Base(drop.CleanPath), drop.Action)
		s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Loaded %s", filepath.Base(drop.CleanPath)), 4*time.Second)
	}
	st.dndRouter = NewDnDRouter(DnDRouterConfig{
		QueueCapacity: defaultDropQueueCap,
		Handlers:      handlers,
	})

	if m, _ := s.ctrl.ModelAndHardwareSnapshot(); m != nil {
		s.ctrl.SetDiffBaselineModel(m)
	}
}

func (s *ideShell) closeWave5Seams() {
	if s == nil {
		return
	}
	wp := weak.Make(s)
	shellW5Mu.Lock()
	st := shellW5Map[wp]
	shellW5Mu.Unlock()
	if st == nil {
		return
	}
	st.mu.Lock()
	router := st.dndRouter
	st.dndRouter = nil
	st.mu.Unlock()
	if router != nil {
		router.Close()
	}
}

// TutorialsPanel returns the shell's Wave 5 guided onboarding panel (#151).
func (s *ideShell) TutorialsPanel() *panels.TutorialsPanel {
	st := s.wave5State()
	if st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.tutorials
}

// DnDRouter returns the shell's bounded asynchronous OS drag-and-drop router (#150).
func (s *ideShell) DnDRouter() *DnDRouter {
	st := s.wave5State()
	if st == nil {
		return nil
	}
	st.mu.Lock()
	if !st.inited {
		st.mu.Unlock()
		s.initWave5Seams()
		st.mu.Lock()
	}
	r := st.dndRouter
	st.mu.Unlock()
	return r
}

// EnqueueFileDrop routes a single native OS dropped path or file:// URI asynchronously.
func (s *ideShell) EnqueueFileDrop(uriOrPath string) error {
	r := s.DnDRouter()
	if r == nil {
		return ErrDropRouterClosed
	}
	return r.EnqueuePath(uriOrPath)
}

// layoutWave5TutorialsOverlay renders the guided walkthrough banner when active,
// returning 0x0 with 0 allocations immediately when dismissed (#151).
func (s *ideShell) layoutWave5TutorialsOverlay(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if s == nil || th == nil {
		return layout.Dimensions{}
	}
	wp := weak.Make(s)
	shellW5Mu.Lock()
	st := shellW5Map[wp]
	shellW5Mu.Unlock()
	if st == nil || st.tutorials == nil || st.tutorials.Dismissed || !st.tutorials.Active {
		return layout.Dimensions{}
	}
	return st.tutorials.Layout(gtx, th)
}

// dispatchWave5Command routes Wave 5 M1-M5 commands asynchronously off the Gio UI thread.
func (s *ideShell) dispatchWave5Command(cmdID string) bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	switch cmdID {
	// M1: 60 Hz 6-DOF Rocket Pad & Rotorcraft/eVTOL Transition
	case "run_evtol_transition":
		s.focusWave6Panel("aero", "aero", "wave5_aero")
		if wp, ok := s.registry["wave5_aero"].(*panels.Wave5AeroPanel); ok && wp != nil {
			wp.SetTab(0)
		}
		s.ctrl.RunRotorcraftTransitionAsync(rotorcraft.ArchTiltRotor, func(res *rotorcraft.TransitionCorridorResult, err error) {
			if err != nil {
				s.ctrl.LogConsole("PROP", "eVTOL transition solve failed: %v", err)
				return
			}
			s.ctrl.LogConsole("PROP", "eVTOL transition corridor solved (%d trim points, feasible=%v)", len(res.Schedule), res.AllPointsFeasible)
		})
		return true
	case "toggle_rocket_pad_mode":
		on := s.ctrl.ToggleWave5RocketPadMode()
		s.ctrl.LogConsole("FLIGHT", "Rocket launch-rail 6-DOF pad mode: %v", on)
		return true

	// M2: Coupled Slipstream, Viscous Strip, 3D Wake & Aeroelastic Flutter
	case "run_coupled_viscous_aero":
		s.focusWave6Panel("aero", "aero", "wave5_aero")
		if wp, ok := s.registry["wave5_aero"].(*panels.Wave5AeroPanel); ok && wp != nil {
			wp.SetTab(1)
		}
		s.ctrl.RunWave5CoupledAeroAsync(func(res *uiapp.Wave5CoupledAeroSummary, err error) {
			if err != nil {
				s.ctrl.LogConsole("AERO", "Coupled slipstream/strip/wake solve failed: %v", err)
				return
			}
			panels.NotifyViewportWave56Dirty(s.ctrl)
			s.ctrl.LogConsole("AERO", "Coupled aero solved (CL_visc=%.3f, streamlines=%d)", res.Strip.CL, len(res.Streamlines))
		})
		return true
	case "toggle_wake_streamlines":
		on := s.ctrl.ToggleWakeStreamlines()
		panels.NotifyViewportWave56Dirty(s.ctrl)
		s.ctrl.LogConsole("AERO", "3D wake streamlines and tip-vortex tracks: %v", on)
		return true
	case "run_aeroelastic_flutter":
		s.focusWave6Panel("aero", "aero", "wave5_aero")
		if wp, ok := s.registry["wave5_aero"].(*panels.Wave5AeroPanel); ok && wp != nil {
			wp.SetTab(2)
		}
		s.ctrl.RunWave5FlutterAsync(func(res *uiapp.Wave5AeroelasticSummary, err error) {
			if err != nil {
				s.ctrl.LogConsole("STRUCT", "Aeroelastic flutter solve failed: %v", err)
				return
			}
			s.ctrl.LogConsole("STRUCT", "Aeroelastic solved (tip_w=%.3f m, V_flut=%.1f m/s)", res.StaticTrim.TipDeflectionM, res.Flutter.VFlutterMS)
		})
		return true

	// M3: Parametric Equations DAG, 1:1 CNC/LW-PLA Nesting & Multi-Stage Rocket
	case "eval_parametric_equations":
		s.focusWave6Panel("struct", "struct_only", "equations_dag")
		next, err := s.ctrl.ApplyParametricEquations(nil)
		if err != nil {
			s.ctrl.LogConsole("MODEL", "Parametric equations failed: %v", err)
			return true
		}
		panels.NotifyViewportWave56Dirty(s.ctrl)
		s.ctrl.LogConsole("MODEL", "Evaluated parametric equation graph -> %s", next.Revision)
		return true
	case "export_cnc_nesting":
		s.startWave5NestingExport(false)
		return true
	case "export_lwpla_3mf":
		s.startWave5NestingExport(true)
		return true
	case "run_multistage_rocket":
		s.focusWave6Panel("aero", "aero", "mission_perf")
		s.ctrl.RunRocketStagingAsync(nil, func(res *staging.SimulationResult, err error) {
			if err != nil {
				s.ctrl.LogConsole("MISSION", "Multi-stage rocket simulation failed: %v", err)
				return
			}
			s.ctrl.LogConsole("MISSION", "Multi-stage rocket apogee: %.1f m (%d stages)", res.ApogeeAltAGLM, len(res.StageSummaries))
		})
		return true

	// M4: Guided 5-Minute Blank-Canvas Walkthroughs
	case "toggle_guided_tutorials":
		tut := s.TutorialsPanel()
		if tut != nil {
			if tut.Dismissed || !tut.Active {
				tut.Reopen()
			} else {
				tut.Dismiss()
			}
		}
		return true
	case "start_tutorial_uav":
		if tut := s.TutorialsPanel(); tut != nil {
			tut.SelectScenario(panels.WalkthroughUAV2M)
		}
		return true
	case "start_tutorial_flying_wing":
		if tut := s.TutorialsPanel(); tut != nil {
			tut.SelectScenario(panels.WalkthroughFlyingWing)
		}
		return true
	case "start_tutorial_rocket":
		if tut := s.TutorialsPanel(); tut != nil {
			tut.SelectScenario(panels.WalkthroughSoundingRocket)
		}
		return true

	// M5: Revision Diff, Batch Script, Monte Carlo Studio & Trace Avionics Bridge
	case "compute_revision_diff":
		s.focusWave6Panel("evo", "evo", "diff_script_mc")
		rep, err := s.ctrl.ComputeModelRevisionDiff(context.Background(), nil)
		if err != nil {
			s.ctrl.LogConsole("MODEL", "Revision diff failed: %v", err)
			return true
		}
		s.ctrl.LogConsole("MODEL", "Revision diff computed (%d component changes, dMass=%+.2f kg)", len(rep.Components), rep.Deltas.DMassKg)
		return true
	case "run_batch_script":
		s.focusWave6Panel("evo", "evo", "diff_script_mc")
		s.ctrl.RunBatchScriptAsync("", func(res *script.ExecutionResult, err error) {
			if err != nil {
				s.ctrl.LogConsole("SCRIPT", "Batch sweep script failed: %v", err)
				return
			}
			s.ctrl.LogConsole("SCRIPT", "Batch sweep finished (%d rows recorded)", len(res.Rows))
		})
		return true
	case "run_monte_carlo":
		s.focusWave6Panel("evo", "evo", "diff_script_mc")
		s.ctrl.RunMonteCarloDispersionAsync(64, 20260501, func(rep *montecarlo.Report, err error) {
			if err != nil {
				s.ctrl.LogConsole("FLIGHT", "Monte Carlo dispersion failed: %v", err)
				return
			}
			s.ctrl.LogConsole("FLIGHT", "Monte Carlo completed (%d trials)", len(rep.Samples))
		})
		return true
	case "import_trace_board":
		s.startWave5ImportTraceBoard()
		return true
	default:
		return s.dispatchWave6Command(cmdID)
	}
}

func (s *ideShell) startWave5NestingExport(include3MF bool) {
	defaultName := "aperture_nested_sheet.dxf"
	title := "Export 1:1 CNC/Laser Nested Kit (.dxf/.svg)"
	filter := "DXF Sheet (*.dxf)"
	pattern := "*.dxf"
	if include3MF {
		defaultName = "aperture_lwpla_shell.3mf"
		title = "Export Printable LW-PLA Split Shell (.3mf)"
		filter = "3MF Package (*.3mf)"
		pattern = "*.3mf"
	}
	saveFn := pickSaveFile
	go func() {
		outPath, err := saveFn(title, defaultName, filter, pattern)
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export failed: %v", err), 5*time.Second)
			}
			return
		}
		outPath = strings.TrimSpace(outPath)
		if outPath == "" {
			return
		}
		outDir := filepath.Dir(outPath)
		s.ctrl.ExportFabricationNestingAsync(outDir, include3MF, func(res *uiapp.Wave5NestingSummary, err error) {
			if err != nil {
				s.ctrl.LogConsole("EXPORT", "Fabrication nesting export failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Nesting failed: %v", err), 5*time.Second)
				return
			}
			s.ctrl.LogConsole("EXPORT", "Exported nested kit (%d sheets, %d shell sections) -> %s", len(res.Plan.Sheets), res.SectionCount, outDir)
			s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported fabrication kit to %s", filepath.Base(outDir)), 4*time.Second)
		})
	}()
}

func (s *ideShell) startWave5ImportTraceBoard() {
	openFn := pickOpenFile
	go func() {
		path, err := openFn("Import Trace Avionics Assembly (.np-board)", "Nullpunkt Board (*.np-board;*.json)", "*.np-board")
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Trace import failed: %v", err), 5*time.Second)
			}
			return
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		s.ctrl.ImportTraceAvionicsAsync(path, nil, tracebridge.ImportOptions{}, func(rep *tracebridge.CoDesignReport, err error) {
			if err != nil {
				s.ctrl.LogConsole("TRACE", "Trace avionics import failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Trace import failed: %v", err), 5*time.Second)
				return
			}
			s.ctrl.LogConsole("TRACE", "Imported Trace avionics %q (%d issues)", filepath.Base(path), len(rep.Issues))
			s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Imported Trace board %s", filepath.Base(path)), 4*time.Second)
		})
	}()
}
