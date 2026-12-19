package panels

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestTradeStudyPanelAndConstraintStudioState(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	// 1. TradeStudyPanel async sweep
	tp := NewTradeStudyPanel(nil)
	defer tp.Close()
	cfg := tp.BuildConfig()
	if cfg.AxisY == nil {
		t.Fatalf("expected default 2D trade study config")
	}
	tp.RunAsync(ac)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if tp.Result() != nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	res := tp.Result()
	if res == nil || !res.Is2D || len(res.Points) == 0 {
		t.Fatalf("expected completed 2D trade study result, got %+v", res)
	}

	// 2. ConstraintStudioState builds locked/bounded config
	cs := NewConstraintStudioState(ac, evo.EvolutionConfig{
		Part:       evo.PartWingPlanform,
		FlightMach: 0.20,
	})
	if len(cs.Variables) != 5 {
		t.Fatalf("expected 5 variables, got %d", len(cs.Variables))
	}
	cs.SetVariableLocked(0, true)
	cs.SetVariableBounds(2, 0.40, 0.70)
	cs.MaxStallSpeedMS = 30.0
	cs.MinFuelVolumeM3 = 0.20
	outCfg := cs.BuildConfig(evo.EvolutionConfig{Part: evo.PartWingPlanform, FlightMach: 0.20})
	if !outCfg.VariableConstraints[0].Locked {
		t.Fatalf("expected variable 0 locked")
	}
	if outCfg.VariableConstraints[2].Min != 0.40 || outCfg.VariableConstraints[2].Max != 0.70 {
		t.Fatalf("unexpected variable 2 bounds: [%.2f, %.2f]", outCfg.VariableConstraints[2].Min, outCfg.VariableConstraints[2].Max)
	}
	if !outCfg.PreserveSubsonicAirfoil {
		t.Fatalf("expected subsonic airfoil preservation enabled for Mach 0.20")
	}
	if outCfg.TargetWingID == "" {
		t.Fatalf("expected TargetWingID populated")
	}
}

func TestTradeStudyCarpetPlotRenderAndApply(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(ac)
	tp := NewTradeStudyPanel(ctrl)
	defer tp.Close()

	// Verify UAV-safe dynamic span bounds (not hardcoded 4..7 m).
	uav, _ := ac.Clone()
	uav.Geometry.Wings[0].Sections[0].SpanY = 0
	uav.Geometry.Wings[0].Sections[len(uav.Geometry.Wings[0].Sections)-1].SpanY = 0.75
	uavCfg := tp.BuildConfigForModel(uav)
	if uavCfg.AxisX.Min >= 1.0 || uavCfg.AxisX.Max > 2.0 {
		t.Fatalf("expected UAV-scaled span bounds, got [%.2f, %.2f]", uavCfg.AxisX.Min, uavCfg.AxisX.Max)
	}

	tp.RunAsync(ac)
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if tp.Result() != nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	res := tp.Result()
	if res == nil || !res.Is2D || res.Rows < 2 || res.Cols < 2 {
		t.Fatalf("expected completed 2D trade study result, got %+v", res)
	}

	// Verify click-to-apply mutates model and preserves Undo history.
	origSpan := ac.Ref.BRef
	if err := tp.ApplyTradePoint(res.Rows-1, res.Cols-1); err != nil {
		t.Fatalf("ApplyTradePoint: %v", err)
	}
	after, _ := ctrl.ModelAndHardwareSnapshot()
	if math.Abs(after.Ref.BRef-origSpan) < 0.05 {
		t.Fatalf("expected ApplyTradePoint to update span: before=%.3f after=%.3f", origSpan, after.Ref.BRef)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("ctrl.Undo: %v", err)
	}
	undone, _ := ctrl.ModelAndHardwareSnapshot()
	if math.Abs(undone.Ref.BRef-origSpan) > 1e-4 {
		t.Fatalf("expected Undo to restore original span %.3f, got %.3f", origSpan, undone.Ref.BRef)
	}

	// Verify CSV & JSON export under unlocked state and license gate under Free-Eval.
	csvBytes, err := tp.ExportResultBytes("csv")
	if err != nil || !strings.Contains(string(csvBytes), "l_over_d") {
		t.Fatalf("ExportResultBytes(csv) failed: err=%v len=%d", err, len(csvBytes))
	}
	jsonBytes, err := tp.ExportResultBytes("json")
	if err != nil || !strings.Contains(string(jsonBytes), "\"points\"") {
		t.Fatalf("ExportResultBytes(json) failed: err=%v len=%d", err, len(jsonBytes))
	}
	evalgate.EnforceInTests(true)
	if _, err := tp.ExportResultBytes("csv"); err == nil {
		t.Fatalf("expected ExportResultBytes to enforce evalgate in Free-Eval mode")
	}
	evalgate.Reset()

	// Headless screenshot render in Precision Dark and Technical Daylight.
	outDir := strings.TrimSpace(os.Getenv("APERTURE_CARPET_SHOT_DIR"))
	if outDir == "" {
		outDir = t.TempDir()
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{name: "trade_carpet_dark.png", dark: true},
		{name: "trade_carpet_daylight.png", dark: false},
	} {
		w, h := 960, 760
		win, err := headless.NewWindow(w, h)
		if err != nil {
			t.Skipf("headless.NewWindow unavailable: %v", err)
		}
		th := theme.New()
		if !tc.dark {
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
		tp.Layout(gtx, th)
		if err := win.Frame(&ops); err != nil {
			win.Release()
			t.Fatalf("win.Frame(%s): %v", tc.name, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			win.Release()
			t.Fatalf("win.Screenshot(%s): %v", tc.name, err)
		}
		win.Release()
		outPath := filepath.Join(outDir, tc.name)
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
}
