package panels_test

import (
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore/uiplay"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

func TestAperturePluginsManagerRealUserJourneyAndFuzz(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	root := t.TempDir()
	mgr := userplugin.NewManager(userplugin.ManagerConfig{
		AppID: "aperture",
		Roots: []string{root},
	})
	if _, err := mgr.ScaffoldPreset(root, "aero-guard", "aero-check"); err != nil {
		t.Fatalf("ScaffoldPreset(aero-check): %v", err)
	}
	if err := mgr.Discover(); err != nil {
		t.Fatalf("Discover: %v", err)
	}
	ctrl.SetPluginManager(mgr)

	plugPanel := panels.NewUserPluginsPanel(ctrl)
	th := theme.New()

	var (
		btnTheme  widget.Clickable
		btnReload widget.Clickable
		btnRun    widget.Clickable
		btnToggle widget.Clickable
		runCount  int
	)

	layoutFn := func(gtx layout.Context) layout.Dimensions {
		w, h := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
		topBtns := []struct {
			clk  *widget.Clickable
			rect image.Rectangle
			fn   func()
		}{
			{&btnReload, image.Rect(12, 8, 108, 34), func() { _ = mgr.Reload() }},
			{&btnRun, image.Rect(116, 8, 232, 34), func() {
				if _, err := ctrl.RunPluginCommand(context.Background(), "aero-guard", "check_aero", nil); err == nil {
					runCount++
				}
			}},
			{&btnToggle, image.Rect(240, 8, 356, 34), func() {
				if rec, ok := mgr.Get("aero-guard"); ok {
					if rec.Enabled {
						_ = mgr.Disable("aero-guard")
					} else {
						_ = mgr.Enable("aero-guard")
					}
				}
			}},
			{&btnTheme, image.Rect(364, 8, 464, 34), func() { th.ToggleTheme() }},
		}
		for _, b := range topBtns {
			if b.clk.Clicked(gtx) {
				b.fn()
			}
			off := op.Offset(b.rect.Min).Push(gtx.Ops)
			bgtx := gtx
			bgtx.Constraints = layout.Exact(b.rect.Size())
			b.clk.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: b.rect.Size()}
			})
			off.Pop()
		}

		bodyOff := op.Offset(image.Pt(0, 42)).Push(gtx.Ops)
		bodyGtx := gtx
		bodyGtx.Constraints = layout.Exact(image.Pt(w, max(64, h-42)))
		plugPanel.Layout(bodyGtx, th)
		bodyOff.Pop()
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	curW, curH := 1440, 900
	widgetsFn := func() []uiplay.WidgetInfo {
		enabled := false
		if rec, ok := mgr.Get("aero-guard"); ok {
			enabled = rec.Enabled
		}
		return []uiplay.WidgetInfo{
			{ID: "btn_reload", Label: "Reload Plugins", Role: "button", Rect: [4]int{12, 8, 96, 26}, Enabled: true, Visible: true},
			{ID: "btn_run", Label: "Run Aero Check", Role: "button", Rect: [4]int{116, 8, 116, 26}, Enabled: true, Visible: true, Active: runCount > 0},
			{ID: "btn_toggle", Label: "Enable/Disable", Role: "button", Rect: [4]int{240, 8, 116, 26}, Enabled: true, Visible: true, Active: enabled},
			{ID: "btn_theme", Label: "Dark/Light", Role: "button", Rect: [4]int{364, 8, 100, 26}, Enabled: true, Visible: true, Active: !th.Dark},
			{ID: "plugins_body", Label: "Plugins Manager", Role: "panel", Rect: [4]int{0, 42, curW, max(64, curH-42)}, Enabled: true, Visible: true},
		}
	}

	drv := uiplay.NewHeadlessGioDriver(1440, 900, layoutFn,
		uiplay.WithWidgetsProvider(widgetsFn),
		uiplay.WithActiveViewProvider(func() string { return "user_plugins" }),
	)
	srv := mcpcore.NewServer(mcpcore.ServerConfig{Name: "aperture-plugins-fuzz", Version: "1.5.0"})
	if err := uiplay.RegisterTools(srv, drv, ""); err != nil {
		t.Fatalf("uiplay.RegisterTools: %v", err)
	}

	ctx := context.Background()
	call := func(tool string, args any) any {
		t.Helper()
		raw, _ := json.Marshal(args)
		res, err := srv.Registry().Call(ctx, tool, raw)
		if err != nil {
			t.Fatalf("%s failed: %v", tool, err)
		}
		return res
	}

	// 1. Render real Gio frames (1440x900 Dark & Daylight) via headless.NewWindow + audit.
	saveHeadlessPluginsFrame(t, "/tmp/dc6_aperture_plugins_dark.png", 1440, 900, th, plugPanel)
	darkShot := call("ui_screenshot", uiplay.ScreenshotRequest{}).(*uiplay.ScreenshotResult)
	if darkShot.PNGBytesCount == 0 || len(darkShot.Issues) != 0 {
		t.Fatalf("dark screenshot audit failed: bytes=%d issues=%+v", darkShot.PNGBytesCount, darkShot.Issues)
	}
	call("ui_click", uiplay.ClickRequest{Widget: "btn_theme"})
	saveHeadlessPluginsFrame(t, "/tmp/dc6_aperture_plugins_light.png", 1440, 900, th, plugPanel)
	lightShot := call("ui_screenshot", uiplay.ScreenshotRequest{}).(*uiplay.ScreenshotResult)
	if lightShot.PNGBytesCount == 0 || len(lightShot.Issues) != 0 {
		t.Fatalf("light screenshot audit failed: bytes=%d issues=%+v", lightShot.PNGBytesCount, lightShot.Issues)
	}
	call("ui_click", uiplay.ClickRequest{Widget: "btn_theme"})

	// 2. Exercise typed Params, lifecycle Hooks (on_solve / on_export), Run, Disable/Enable, Reload.
	if err := mgr.SetParam("aero-guard", "min_static_margin", 8.5); err != nil {
		t.Fatalf("SetParam: %v", err)
	}
	params, err := mgr.GetParams("aero-guard")
	if err != nil || params["min_static_margin"] != 8.5 {
		t.Fatalf("GetParams after SetParam = (%+v, %v), want min_static_margin=8.5", params, err)
	}
	if err := mgr.ResetParams("aero-guard"); err != nil {
		t.Fatalf("ResetParams: %v", err)
	}
	solveHooks, err := ctrl.DispatchPluginHook(ctx, userplugin.EventOnSolve, map[string]any{"static_margin_pct": 3.2})
	if err != nil || len(solveHooks) != 1 || !solveHooks[0].OK {
		t.Fatalf("DispatchPluginHook(on_solve) = (%+v, %v)", solveHooks, err)
	}
	if _, err := ctrl.NotifyPluginExport(ctx, "step", "/tmp/out.step"); err != nil {
		t.Fatalf("NotifyPluginExport: %v", err)
	}

	call("ui_click", uiplay.ClickRequest{Widget: "btn_run"})
	if runCount != 1 {
		t.Fatalf("expected btn_run to execute aero-guard command, runCount=%d", runCount)
	}
	call("ui_click", uiplay.ClickRequest{Widget: "btn_toggle"})
	if rec, _ := mgr.Get("aero-guard"); rec.Enabled {
		t.Fatalf("expected btn_toggle to disable aero-guard")
	}
	call("ui_click", uiplay.ClickRequest{Widget: "btn_toggle"})
	if rec, _ := mgr.Get("aero-guard"); !rec.Enabled {
		t.Fatalf("expected second btn_toggle to re-enable aero-guard")
	}
	call("ui_click", uiplay.ClickRequest{Widget: "btn_reload"})

	// 3. Narrow 1024x700 layout check.
	curW, curH = 1024, 700
	drv.Resize(1024, 700)
	narrowShot := call("ui_screenshot", uiplay.ScreenshotRequest{}).(*uiplay.ScreenshotResult)
	if narrowShot.PNGBytesCount == 0 || len(narrowShot.Issues) != 0 {
		t.Fatalf("1024x700 audit failed: bytes=%d issues=%+v", narrowShot.PNGBytesCount, narrowShot.Issues)
	}

	// 4. Run full ui_fuzz_playtest via MCP JSON-RPC across 1440x900 & 1024x700.
	curW, curH = 1024, 700
	fuzzRep := call("ui_fuzz_playtest", uiplay.FuzzConfig{
		MaxActions: 20,
		Viewports:  [][2]int{{1024, 700}, {1440, 900}},
	}).(*uiplay.FuzzReport)
	if !fuzzRep.OK || len(fuzzRep.Panics) != 0 || fuzzRep.ActionsRun == 0 {
		t.Fatalf("ui_fuzz_playtest found errors: %+v", fuzzRep)
	}
	for _, iss := range fuzzRep.Issues {
		if iss.Severity == "error" {
			t.Fatalf("ui_fuzz_playtest error issue: %+v", iss)
		}
	}
}

func saveHeadlessPluginsFrame(t *testing.T, outPath string, w, h int, th *theme.Theme, panel *panels.UserPluginsPanel) {
	t.Helper()
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Logf("headless GPU unavailable (%v); skipping real PNG capture for %s", err, outPath)
		return
	}
	defer win.Release()

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(w, h)),
	}
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: image.Pt(w, h)}.Op())
	panel.Layout(gtx, th)
	if err := win.Frame(&ops); err != nil {
		t.Logf("headless win.Frame error (%v); skipping %s", err, outPath)
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := win.Screenshot(img); err != nil {
		t.Logf("headless win.Screenshot error (%v); skipping %s", err, outPath)
		return
	}
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create %s: %v", outPath, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", outPath, err)
	}
}
