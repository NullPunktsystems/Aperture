package panels_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/panels"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/evo"
)

func TestEvoStudioPanelLayoutStatesAndThemes(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.ResetEvo()

	reg := panels.NewRegistry(ctrl)
	p := reg["evo_studio"]

	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		for _, sz := range []image.Point{{420, 860}, {920, 860}} {
			// Idle state
			ctrl.ResetEvo()
			dims := p.Layout(makeTestContext(sz.X, sz.Y), th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("idle dark=%v sz=%v returned degenerate dims %v", dark, sz, dims.Size)
			}

			// Colab selected state (reveals GPU tier selector)
			ctrl.SetEvoBackend(evo.BackendColabGPU)
			dims = p.Layout(makeTestContext(sz.X, sz.Y), th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("colab dark=%v sz=%v returned degenerate dims %v", dark, sz, dims.Size)
			}
			ctrl.SetEvoBackend(evo.BackendAuto)
		}
	}

	// Results state
	ctrl.SetEvoPart(evo.PartWingPlanform)
	ctrl.SetEvoBackend(evo.BackendCPU)
	if _, err := ctrl.RunEvolutionNow(); err != nil {
		t.Fatalf("RunEvolutionNow: %v", err)
	}
	th := theme.New()
	dims := p.Layout(makeTestContext(920, 960), th)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("results layout returned degenerate dims %v", dims.Size)
	}
}

func TestEvoStudioProofScreenshots(t *testing.T) {
	outDir := os.Getenv("APERTURE_EVO_PROOF_DIR")
	if outDir == "" {
		t.Skip("set APERTURE_EVO_PROOF_DIR to emit rendered PNG proof screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.ResetEvo()

	reg := panels.NewRegistry(ctrl)
	p := reg["evo_studio"]

	renderShot := func(name string, w, h int, dark bool) {
		t.Helper()
		win, err := headless.NewWindow(w, h)
		if err != nil {
			t.Fatalf("headless.NewWindow(%s): %v", name, err)
		}
		defer win.Release()

		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Now:         time.Now(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, h)}.Op())
		p.Layout(gtx, th)

		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", name, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", name, err)
		}
		outPath := filepath.Join(outDir, name)
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("os.Create(%s): %v", outPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			_ = f.Close()
			t.Fatalf("png.Encode(%s): %v", outPath, err)
		}
		_ = f.Close()
		t.Logf("wrote %s (%dx%d)", outPath, w, h)
	}

	// 1. Idle (Dark Wide + Light Narrow)
	ctrl.ResetEvo()
	ctrl.SetEvoPart(evo.PartWingPlanform)
	ctrl.SetEvoBackend(evo.BackendAuto)
	renderShot("evo_idle_dark_wide.png", 900, 860, true)
	renderShot("evo_idle_light_narrow.png", 420, 960, false)

	// 2. Running state (Progress bar + live convergence chart)
	ctrl.LiveEvo.Running = true
	ctrl.LiveEvo.CurrentGen = 7
	ctrl.LiveEvo.TotalGens = 12
	ctrl.LiveEvo.ProgressFrac = 7.0 / 12.0
	ctrl.LiveEvo.ElapsedMS = 1420
	ctrl.LiveEvo.StartedAt = time.Now().Add(-1420 * time.Millisecond)
	ctrl.LiveEvo.LiveBestLabel = "Best L/D 14.3 · RCS -58.1 dBsm"
	ctrl.LiveEvo.LiveHistory = []evo.GenerationEvent{
		{Generation: 1, TotalGens: 12, BestScore: 10.2, BaselineScore: 8.5},
		{Generation: 2, TotalGens: 12, BestScore: 11.4, BaselineScore: 8.5},
		{Generation: 3, TotalGens: 12, BestScore: 12.1, BaselineScore: 8.5},
		{Generation: 4, TotalGens: 12, BestScore: 13.0, BaselineScore: 8.5},
		{Generation: 5, TotalGens: 12, BestScore: 13.8, BaselineScore: 8.5},
		{Generation: 6, TotalGens: 12, BestScore: 14.1, BaselineScore: 8.5},
		{Generation: 7, TotalGens: 12, BestScore: 14.3, BaselineScore: 8.5},
	}
	renderShot("evo_running_dark_wide.png", 900, 980, true)

	// 3. Completed Results state (real Wing Shape & Stealth evolution)
	ctrl.ResetEvo()
	ctrl.SetEvoPart(evo.PartWingPlanform)
	ctrl.SetEvoBackend(evo.BackendCPU)
	if _, err := ctrl.RunEvolutionNow(); err != nil {
		t.Fatalf("RunEvolutionNow: %v", err)
	}
	renderShot("evo_results_dark_wide.png", 900, 1180, true)
	renderShot("evo_results_light_wide.png", 900, 1180, false)
	renderShot("evo_results_dark_narrow.png", 420, 1340, true)
}
