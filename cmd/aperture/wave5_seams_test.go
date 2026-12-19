package main

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newWave5TestShell(t *testing.T) *ideShell {
	t.Helper()
	s := newWave4TestShell(t)
	s.registerCommands()
	s.initWave5Seams()
	t.Cleanup(func() {
		s.closeWave5Seams()
		s.ctrl.StopLiveFlight()
		s.ctrl.CancelBackgroundRefresh()
	})
	return s
}

func waitWave5Cond(t *testing.T, s *ideShell, label string, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if lastErr := s.ctrl.Wave5Snapshot().LastError; lastErr != "" {
			t.Fatalf("Wave 5 async error during %s: %s", label, lastErr)
		}
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap := s.ctrl.Wave5Snapshot()
	t.Fatalf("timed out waiting for Wave 5 condition %s (lastErr=%q trans=%v aero=%v wake=%v flut=%v stg=%v scr=%v mc=%v nest=%v trace=%v)",
		label,
		snap.LastError,
		snap.Transition != nil,
		snap.CoupledAero != nil,
		snap.ShowWakeStreamlines,
		snap.Aeroelastic != nil,
		snap.Staging != nil,
		snap.ScriptResult != nil,
		snap.MonteCarlo != nil,
		snap.Nesting != nil,
		snap.TraceReport != nil,
	)
}

func TestWave5Seams_GongjangCoreV130BackendProbes(t *testing.T) {
	probe := DefaultPlatformBackendProbe()
	metalRep := probe.ProbeCapabilities(RenderBackendMetal)
	if metalRep.BackendID != RenderBackendMetal {
		t.Fatalf("Metal BackendID = %q, want %q", metalRep.BackendID, RenderBackendMetal)
	}
	d3dRep := probe.ProbeCapabilities(RenderBackendD3D11)
	if d3dRep.BackendID != RenderBackendD3D11 {
		t.Fatalf("D3D11 BackendID = %q, want %q", d3dRep.BackendID, RenderBackendD3D11)
	}
	vkRep := probe.ProbeCapabilities(RenderBackendVulkan)
	if vkRep.BackendID != RenderBackendVulkan {
		t.Fatalf("Vulkan BackendID = %q, want %q", vkRep.BackendID, RenderBackendVulkan)
	}

	if runtime.GOOS == "linux" {
		if metalRep.HardwareAvailable || d3dRep.HardwareAvailable {
			t.Fatalf("expected Metal and D3D11 HardwareAvailable=false on Linux, got metal=%v d3d11=%v", metalRep.HardwareAvailable, d3dRep.HardwareAvailable)
		}
	}

	sel := SelectDefaultRenderBackend()
	if sel.SelectedBackend == "" || sel.StatusLabel == "" {
		t.Fatalf("SelectDefaultRenderBackend returned empty selection: %+v", sel)
	}
}

func TestWave5Seams_M1ToM5CommandsAsyncAndManifests(t *testing.T) {
	s := newWave5TestShell(t)

	// Verify all 17 Wave 5 commands are present in the loaded AppManifest.
	wantCmds := []string{
		"run_evtol_transition",
		"toggle_rocket_pad_mode",
		"run_coupled_viscous_aero",
		"toggle_wake_streamlines",
		"run_aeroelastic_flutter",
		"eval_parametric_equations",
		"export_cnc_nesting",
		"export_lwpla_3mf",
		"run_multistage_rocket",
		"toggle_guided_tutorials",
		"start_tutorial_uav",
		"start_tutorial_flying_wing",
		"start_tutorial_rocket",
		"compute_revision_diff",
		"run_batch_script",
		"run_monte_carlo",
		"import_trace_board",
	}
	manifestSet := make(map[string]bool, len(s.appManifest.Commands))
	for _, c := range s.appManifest.Commands {
		manifestSet[c.ID] = true
	}
	for _, id := range wantCmds {
		if !manifestSet[id] {
			t.Errorf("AppManifest missing Wave 5 command %q", id)
		}
	}

	// M3: Parametric equation graph binding & model revision update.
	eq := s.ctrl.EquationGraph()
	if err := eq.SetVariable("wing_span", 12.0); err != nil {
		t.Fatalf("SetVariable: %v", err)
	}
	if err := eq.SetEquation("half_span", "wing_span / 2.0"); err != nil {
		t.Fatalf("SetEquation: %v", err)
	}
	if err := eq.Bind("half_span", "wings.main_wing.sections.1.span_y"); err != nil {
		t.Fatalf("Bind: %v", err)
	}
	s.dispatchCommand("eval_parametric_equations")
	mAfter, _ := s.ctrl.ModelAndHardwareSnapshot()
	if mAfter == nil || mAfter.Geometry.Wings[0].Sections[1].SpanY != 6.0 {
		t.Fatalf("expected wing tip span_y=6.0 after eval_parametric_equations, got %+v", mAfter)
	}

	// M5: Revision diff against initial baseline captured in initWave5Seams.
	s.dispatchCommand("compute_revision_diff")
	w5 := s.ctrl.Wave5Snapshot()
	if w5.DiffReport == nil || len(w5.DiffReport.Components) == 0 {
		t.Fatalf("expected non-empty revision diff report after wing span change, got %+v", w5.DiffReport)
	}

	// M1, M2, M3, M5 async solver dispatches.
	s.dispatchCommand("run_evtol_transition")
	s.dispatchCommand("run_coupled_viscous_aero")
	s.dispatchCommand("toggle_wake_streamlines")
	s.dispatchCommand("run_aeroelastic_flutter")
	s.dispatchCommand("run_multistage_rocket")
	s.dispatchCommand("run_batch_script")
	s.dispatchCommand("run_monte_carlo")

	waitWave5Cond(t, s, "M1-M5 async solvers", func() bool {
		snap := s.ctrl.Wave5Snapshot()
		if snap.LastError != "" {
			t.Fatalf("Wave 5 async solver error: %s", snap.LastError)
		}
		return snap.Transition != nil &&
			snap.CoupledAero != nil &&
			snap.ShowWakeStreamlines &&
			snap.Aeroelastic != nil &&
			snap.Staging != nil &&
			snap.ScriptResult != nil &&
			snap.MonteCarlo != nil
	})

	snap := s.ctrl.Wave5Snapshot()
	if len(snap.Transition.Schedule) == 0 {
		t.Fatal("expected solved eVTOL transition schedule points")
	}
	if len(snap.CoupledAero.Streamlines) == 0 || snap.CoupledAero.VortexSheet == nil {
		t.Fatal("expected 3D wake streamlines and Trefftz vortex sheet")
	}
	if snap.Aeroelastic.Flutter == nil || len(snap.Aeroelastic.Flutter.BendingCurve) == 0 {
		t.Fatal("expected coupled aeroelastic flutter V-g/V-f curve")
	}
	if snap.Staging.ApogeeAltAGLM <= 0 {
		t.Fatalf("expected positive multi-stage rocket apogee, got %.2f", snap.Staging.ApogeeAltAGLM)
	}
	if len(snap.ScriptResult.Rows) != 6 {
		t.Fatalf("expected 6 batch sweep rows, got %d", len(snap.ScriptResult.Rows))
	}
	if len(snap.MonteCarlo.Samples) != 64 {
		t.Fatalf("expected 64 Monte Carlo trials, got %d", len(snap.MonteCarlo.Samples))
	}

	// M1: Toggle rocket launch-rail pad mode on and off cleanly.
	s.dispatchCommand("toggle_rocket_pad_mode")
	if !s.ctrl.Wave5Snapshot().RocketPadEnabled || !s.ctrl.LiveFlightTelemetrySnapshot().RocketPadMode {
		t.Fatal("expected toggle_rocket_pad_mode to enable RocketPadMode")
	}
	s.dispatchCommand("toggle_rocket_pad_mode")
	if s.ctrl.Wave5Snapshot().RocketPadEnabled {
		t.Fatal("expected second toggle_rocket_pad_mode to disable RocketPadEnabled")
	}

	// M3: Async CNC/laser nesting + LW-PLA 3MF export via dialog seam.
	tmpDir := t.TempDir()
	origSave := pickSaveFile
	t.Cleanup(func() { pickSaveFile = origSave })
	pickSaveFile = func(_, defaultName, _, _ string) (string, error) {
		return filepath.Join(tmpDir, defaultName), nil
	}
	s.dispatchCommand("export_lwpla_3mf")
	waitWave5Cond(t, s, "export_lwpla_3mf", func() bool {
		ns := s.ctrl.Wave5Snapshot().Nesting
		return ns != nil && len(ns.DXFBytes) > 0 && len(ns.SVGBytes) > 0 && len(ns.ThreeMFBytes) > 0
	})

	// M5: Trace .np-board import via dialog seam.
	boardPath := filepath.Join(tmpDir, "fc_avionics.np-board")
	boardRaw, err := json.Marshal(mechatronics.DefaultFlightControllerBoard())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boardPath, boardRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	origOpen := pickOpenFile
	t.Cleanup(func() { pickOpenFile = origOpen })
	pickOpenFile = func(_, _, _ string) (string, error) {
		return boardPath, nil
	}
	s.dispatchCommand("import_trace_board")
	waitWave5Cond(t, s, "import_trace_board", func() bool {
		return s.ctrl.Wave5Snapshot().TraceReport != nil
	})
	// Verify canceled file dialog is a clean no-op.
	canceledCh := make(chan struct{})
	pickOpenFile = func(_, _, _ string) (string, error) {
		defer close(canceledCh)
		return "", filedialog.ErrCanceled
	}
	s.dispatchCommand("import_trace_board")
	<-canceledCh
}

func TestWave5Seams_DnDRouterAndTutorialsOverlayDarkAndLight(t *testing.T) {
	s := newWave5TestShell(t)

	var ops op.Ops
	var router input.Router
	makeGtx := func() layout.Context {
		ops.Reset()
		return layout.Context{
			Ops:    &ops,
			Source: router.Source(),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{
				Min: image.Point{},
				Max: image.Pt(1280, 720),
			},
		}
	}

	// Default startup state must keep tutorials dismissed (0x0 dimensions).
	if dims := s.layoutWave5TutorialsOverlay(makeGtx(), s.th); dims.Size != (image.Point{}) {
		t.Fatalf("expected 0x0 tutorials overlay by default, got %v", dims.Size)
	}

	// Activate guided walkthrough via command and render in Precision Dark & Technical Daylight.
	s.dispatchCommand("start_tutorial_flying_wing")
	darkTh := theme.New()
	lightTh := theme.New()
	lightTh.ToggleTheme()
	for _, th := range []*theme.Theme{darkTh, lightTh} {
		dims := s.layoutWave5TutorialsOverlay(makeGtx(), th)
		if dims.Size.X != 1280 || dims.Size.Y <= 0 {
			t.Fatalf("active tutorials overlay dims = %v, want 1280x>0", dims.Size)
		}
	}

	// Toggle off returns immediately to 0x0.
	s.dispatchCommand("toggle_guided_tutorials")
	if dims := s.layoutWave5TutorialsOverlay(makeGtx(), darkTh); dims.Size != (image.Point{}) {
		t.Fatalf("expected 0x0 tutorials overlay after toggle close, got %v", dims.Size)
	}

	// Verify ideShell.EnqueueFileDrop routes .dat airfoil and .png backdrop to Controller.
	dir := t.TempDir()
	datPath := filepath.Join(dir, "mh60.dat")
	datRaw := strings.Join([]string{
		"MH-60 FLYING WING",
		"1.00 0.001",
		"0.75 0.032",
		"0.40 0.068",
		"0.00 0.000",
		"0.40 -0.026",
		"0.75 -0.004",
		"1.00 -0.001",
	}, "\n")
	if err := os.WriteFile(datPath, []byte(datRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(dir, "side_calib.png")
	writeValidPNGFixture(t, pngPath, 200, 120)

	if err := s.EnqueueFileDrop("file://" + datPath); err != nil {
		t.Fatalf("EnqueueFileDrop(.dat): %v", err)
	}
	if err := s.EnqueueFileDrop("file://" + pngPath); err != nil {
		t.Fatalf("EnqueueFileDrop(.png): %v", err)
	}
	waitWave5Cond(t, s, "shell DnD drops", func() bool {
		return s.DnDRouter().Snapshot().Completed >= 2
	})

	m, _ := s.ctrl.ModelAndHardwareSnapshot()
	if m == nil || m.Geometry.Wings[0].Sections[0].Airfoil.Type != "selig" {
		t.Fatalf("expected dropped .dat to update main wing airfoil, got %+v", m.Geometry.Wings[0].Sections[0].Airfoil)
	}
	topPlane := panels.GetThreeViewPlane(s.ctrl, panels.RefPlaneTop)
	if !topPlane.Active || topPlane.Image == nil {
		t.Fatal("expected dropped .png to populate 3-view reference plane")
	}
}
