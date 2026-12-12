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

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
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
	evoPanel, ok := p.(*panels.EvoStudioPanel)
	if !ok {
		t.Fatalf("expected *panels.EvoStudioPanel, got %T", p)
	}
	fcsPanel := reg["fcs_graph"]

	// Verify zero hardcoded 12 loops: custom 50 and 200 loops propagate cleanly
	ctrl.SetEvoGenerations(50)
	if got := ctrl.EvoSnapshot().Generations; got != 50 {
		t.Fatalf("expected 50 loops, got %d", got)
	}
	ctrl.SetEvoGenerations(200)
	if got := ctrl.EvoSnapshot().Generations; got != 200 {
		t.Fatalf("expected 200 loops, got %d", got)
	}

	viewports := []image.Point{
		{1920, 1080},
		{1366, 768},
		{420, 860},
	}

	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		for _, sz := range viewports {
			// Idle Evolution tab
			evoPanel.SetActiveSection(0)
			ctrl.ResetEvo()
			dims := p.Layout(makeTestContext(sz.X, sz.Y), th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("idle dark=%v sz=%v returned degenerate dims %v", dark, sz, dims.Size)
			}

			// Colab selected state
			ctrl.SetEvoBackend(evo.BackendColabGPU)
			dims = p.Layout(makeTestContext(sz.X, sz.Y), th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("colab dark=%v sz=%v returned degenerate dims %v", dark, sz, dims.Size)
			}
			ctrl.SetEvoBackend(evo.BackendAuto)

			// Inverse Designer tab
			evoPanel.SetActiveSection(1)
			dims = p.Layout(makeTestContext(sz.X, sz.Y), th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("inverse dark=%v sz=%v returned degenerate dims %v", dark, sz, dims.Size)
			}
		}
	}

	// Full Aircraft Co-Evolution + MAP-Elites + cell selection + niche apply
	evoPanel.SetActiveSection(0)
	ctrl.SetEvoPart(evo.PartFullAircraft)
	ctrl.SetEvoBackend(evo.BackendCPU)
	ctrl.SetEvoUseMAPElites(true)
	ctrl.SetEvoGenerations(5)
	ctrl.SetEvoPopSize(10)
	ctrl.SetEvoArchiveBins(4)
	res, err := ctrl.RunEvolutionNow()
	if err != nil {
		t.Fatalf("RunEvolutionNow(FullAircraft MAP-Elites): %v", err)
	}
	if res.MAPElites == nil || len(res.MAPElites.Cells) == 0 {
		t.Fatalf("expected non-empty MAP-Elites archive")
	}

	firstCell := res.MAPElites.Cells[0]
	evoPanel.SelectMAPElitesCell(firstCell.Row, firstCell.Col)
	if err := evoPanel.ApplySelectedNiche(); err != nil {
		t.Fatalf("ApplySelectedNiche: %v", err)
	}

	// Mission Inverse Designer synthesis & render
	ctrl.SynthesizeInverseAirframe(neural.InverseDesignerInput{
		CruiseMach:           1.3,
		RangeKm:              2500,
		TargetFrontalRCSDBSM: -22,
		MaxG:                 9,
		PayloadKg:            2600,
		RunwayM:              1200,
		ConfigTypeID:         1,
		ServiceCeilingKm:     16,
	}, 1.0)

	// AI Auto-FBW Tune & FCS panel layout
	if _, err := ctrl.AutoTuneFBW(); err != nil {
		t.Fatalf("AutoTuneFBW: %v", err)
	}

	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		for _, sz := range []image.Point{{1920, 1080}, {1366, 768}} {
			evoPanel.SetActiveSection(0)
			if dims := p.Layout(makeTestContext(sz.X, sz.Y), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("results evo dark=%v sz=%v degenerate dims %v", dark, sz, dims.Size)
			}
			evoPanel.SetActiveSection(1)
			if dims := p.Layout(makeTestContext(sz.X, sz.Y), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("inverse synthesized dark=%v sz=%v degenerate dims %v", dark, sz, dims.Size)
			}
			if dims := fcsPanel.Layout(makeTestContext(sz.X, sz.Y), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("fcs_graph dark=%v sz=%v degenerate dims %v", dark, sz, dims.Size)
			}
		}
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
	evoPanel := p.(*panels.EvoStudioPanel)
	fcsPanel := reg["fcs_graph"]

	renderPanelShot := func(target layout.Widget, name string, w, h int, dark bool) {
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
		target(gtx)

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

	// 1. Full Aircraft MAP-Elites Results (Dark & Light at 1920x1080 and 1366x768)
	ctrl.SetEvoPart(evo.PartFullAircraft)
	ctrl.SetEvoBackend(evo.BackendCPU)
	ctrl.SetEvoUseMAPElites(true)
	ctrl.SetEvoGenerations(6)
	ctrl.SetEvoPopSize(12)
	ctrl.SetEvoArchiveBins(6)
	res, err := ctrl.RunEvolutionNow()
	if err != nil {
		t.Fatalf("RunEvolutionNow: %v", err)
	}
	if res.MAPElites != nil && len(res.MAPElites.Cells) > 0 {
		evoPanel.SelectMAPElitesCell(res.MAPElites.Cells[0].Row, res.MAPElites.Cells[0].Col)
	}

	evoPanel.SetActiveSection(0)
	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		tag := "dark"
		if !dark {
			tag = "light"
		}
		renderPanelShot(func(gtx layout.Context) layout.Dimensions { return p.Layout(gtx, th) },
			"evo_studio_"+tag+"_1920x1080.png", 1920, 1080, dark)
		renderPanelShot(func(gtx layout.Context) layout.Dimensions { return p.Layout(gtx, th) },
			"evo_studio_"+tag+"_1366x768.png", 1366, 768, dark)
	}

	// 2. Mission Inverse Designer (Dark & Light)
	ctrl.SynthesizeInverseAirframe(ctrl.EvoSnapshot().InverseInput, 1.0)
	evoPanel.SetActiveSection(1)
	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		tag := "dark"
		if !dark {
			tag = "light"
		}
		renderPanelShot(func(gtx layout.Context) layout.Dimensions { return p.Layout(gtx, th) },
			"evo_inverse_"+tag+"_1366x768.png", 1366, 768, dark)
	}

	// 3. FCS Graph Panel with AI Auto-FBW Tune (Dark)
	_, _ = ctrl.AutoTuneFBW()
	thDark := theme.New()
	renderPanelShot(func(gtx layout.Context) layout.Dimensions { return fcsPanel.Layout(gtx, thDark) },
		"fcs_autofbw_dark_1366x768.png", 1366, 768, true)
}
