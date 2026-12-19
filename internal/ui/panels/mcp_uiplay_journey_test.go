package panels_test

import (
	"context"
	"encoding/json"
	"image"
	"math"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore/uiplay"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type aperturePlaytestHarness struct {
	ctrl *app.Controller
	th   *theme.Theme
	reg  map[dock.PanelID]dock.Panel
	vp   *panels.ViewportPanel

	tab3D         widget.Clickable
	tabAero       widget.Clickable
	tabStealth    widget.Clickable
	tabFlight     widget.Clickable
	tabBlueprints widget.Clickable
	btnLoop2D     widget.Clickable
	btnTheme      widget.Clickable
}

func (h *aperturePlaytestHarness) layout(gtx layout.Context) layout.Dimensions {
	type btnSpec struct {
		clk   *widget.Clickable
		rect  image.Rectangle
		onClk func()
	}
	btns := []btnSpec{
		{&h.tab3D, image.Rect(12, 6, 84, 34), func() { h.ctrl.Mode = app.ModeCAD }},
		{&h.tabAero, image.Rect(92, 6, 176, 34), func() { h.ctrl.Mode = app.ModeAero }},
		{&h.tabStealth, image.Rect(184, 6, 276, 34), func() { h.ctrl.Mode = app.ModeStealthRadar }},
		{&h.tabFlight, image.Rect(284, 6, 368, 34), func() { h.ctrl.Mode = app.ModeFlightFBW }},
		{&h.tabBlueprints, image.Rect(376, 6, 484, 34), func() { h.ctrl.Mode = app.ModeBlueprint }},
		{&h.btnLoop2D, image.Rect(496, 6, 588, 34), func() { h.ctrl.ShowLoopEditor = !h.ctrl.ShowLoopEditor }},
		{&h.btnTheme, image.Rect(600, 6, 708, 34), func() { h.th.ToggleTheme() }},
	}
	for _, b := range btns {
		if b.clk.Clicked(gtx) {
			b.onClk()
		}
		off := op.Offset(b.rect.Min).Push(gtx.Ops)
		bgtx := gtx
		bgtx.Constraints = layout.Exact(b.rect.Size())
		b.clk.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: b.rect.Size()}
		})
		off.Pop()
	}

	// Lay out the real Aperture active panel inside [0, 40, 1280, 680].
	bodyOff := op.Offset(image.Pt(0, 40)).Push(gtx.Ops)
	bodyGtx := gtx
	bodyGtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, max(64, gtx.Constraints.Max.Y-40)))
	switch h.ctrl.Mode {
	case app.ModeAero:
		h.reg["aero_deck"].Layout(bodyGtx, h.th)
	case app.ModeStealthRadar:
		h.reg["lidar_stealth"].Layout(bodyGtx, h.th)
	case app.ModeFlightFBW:
		h.reg["flight_pfd"].Layout(bodyGtx, h.th)
	case app.ModeBlueprint:
		h.reg["blueprint_sheet"].Layout(bodyGtx, h.th)
	default:
		h.vp.Layout(bodyGtx, h.th)
	}
	bodyOff.Pop()
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

func (h *aperturePlaytestHarness) widgets() []uiplay.WidgetInfo {
	themeLbl := "Dark"
	if !h.th.Dark {
		themeLbl = "Light"
	}
	return []uiplay.WidgetInfo{
		{ID: "tab_3d", Label: "3D", Role: "tab", Rect: [4]int{12, 6, 72, 28}, Enabled: true, Visible: true, Active: h.ctrl.Mode == app.ModeCAD},
		{ID: "tab_aero", Label: "Aero", Role: "tab", Rect: [4]int{92, 6, 84, 28}, Enabled: true, Visible: true, Active: h.ctrl.Mode == app.ModeAero},
		{ID: "tab_stealth", Label: "Stealth", Role: "tab", Rect: [4]int{184, 6, 92, 28}, Enabled: true, Visible: true, Active: h.ctrl.Mode == app.ModeStealthRadar},
		{ID: "tab_flight", Label: "Flight", Role: "tab", Rect: [4]int{284, 6, 84, 28}, Enabled: true, Visible: true, Active: h.ctrl.Mode == app.ModeFlightFBW},
		{ID: "tab_blueprints", Label: "Blueprints", Role: "tab", Rect: [4]int{376, 6, 108, 28}, Enabled: true, Visible: true, Active: h.ctrl.Mode == app.ModeBlueprint},
		{ID: "btn_loop2d", Label: "Loop 2D", Role: "button", Rect: [4]int{496, 6, 92, 28}, Enabled: true, Visible: true, Active: h.ctrl.ShowLoopEditor},
		{ID: "btn_theme", Label: themeLbl, Role: "button", Rect: [4]int{600, 6, 108, 28}, Enabled: true, Visible: true, Active: !h.th.Dark},
		{ID: "viewport_3d", Label: "3D Viewport", Role: "canvas", Rect: [4]int{0, 40, 1280, 680}, Enabled: true, Visible: true, Active: h.ctrl.Mode == app.ModeCAD},
	}
}

func TestApertureLiveMCPUIPlayJourney(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	reg := panels.NewRegistry(ctrl)
	vp, ok := reg["viewport"].(*panels.ViewportPanel)
	if !ok {
		t.Fatalf("expected *panels.ViewportPanel in registry")
	}
	defer vp.Close()

	h := &aperturePlaytestHarness{
		ctrl: ctrl,
		th:   theme.New(),
		reg:  reg,
		vp:   vp,
	}

	drv := uiplay.NewHeadlessGioDriver(1280, 720, h.layout,
		uiplay.WithWidgetsProvider(h.widgets),
		uiplay.WithActiveViewProvider(func() string { return ctrl.Mode.Key() }),
	)

	srv := mcpcore.NewServer(mcpcore.ServerConfig{Name: "aperture-uiplay-test", Version: "1.2.0"})
	if err := uiplay.RegisterTools(srv, drv, ""); err != nil {
		t.Fatalf("uiplay.RegisterTools: %v", err)
	}

	ctx := context.Background()
	call := func(tool string, args any) any {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatalf("marshal %s args: %v", tool, err)
		}
		res, err := srv.Registry().Call(ctx, tool, raw)
		if err != nil {
			t.Fatalf("MCP tool %s failed: %v", tool, err)
		}
		return res
	}

	// 1. ui_list_widgets: verify zero overlap/clipping issues on live Aperture shell.
	listRes := call("ui_list_widgets", map[string]any{}).(map[string]any)
	if issues := listRes["issues"].([]uiplay.VisualIssue); len(issues) != 0 {
		t.Fatalf("expected 0 layout issues in Aperture workstation chrome, got %+v", issues)
	}

	// 2. ui_click across top tabs: Aero -> Stealth -> Flight -> Blueprints -> 3D.
	tabChecks := []struct {
		widget string
		want   app.EngineeringMode
	}{
		{"Aero", app.ModeAero},
		{"Stealth", app.ModeStealthRadar},
		{"Flight", app.ModeFlightFBW},
		{"Blueprints", app.ModeBlueprint},
		{"3D", app.ModeCAD},
	}
	for _, tc := range tabChecks {
		res := call("ui_click", uiplay.ClickRequest{Widget: tc.widget}).(*uiplay.ActionResult)
		if !res.OK || ctrl.Mode != tc.want {
			t.Fatalf("ui_click(%q): ok=%v mode=%s, want %s", tc.widget, res.OK, ctrl.Mode.Key(), tc.want.Key())
		}
	}

	// 3. ui_click theme toggle (Dark -> Light -> Dark) and Loop 2D toggle.
	wasDark := h.th.Dark
	call("ui_click", uiplay.ClickRequest{Widget: "btn_theme"})
	if h.th.Dark == wasDark {
		t.Fatalf("expected btn_theme click to toggle Dark/Light theme")
	}
	call("ui_click", uiplay.ClickRequest{Widget: "btn_theme"})
	if h.th.Dark != wasDark {
		t.Fatalf("expected second btn_theme click to restore original theme")
	}

	call("ui_click", uiplay.ClickRequest{Widget: "Loop 2D"})
	if !ctrl.ShowLoopEditor || !panels.ShouldDrawCSERingsOverlay(ctrl, false) {
		t.Fatalf("expected Loop 2D click to open Cross-Section Loop editor and enable CSE rings")
	}
	call("ui_click", uiplay.ClickRequest{Widget: "Loop 2D"})
	if ctrl.ShowLoopEditor || panels.ShouldDrawCSERingsOverlay(ctrl, false) {
		t.Fatalf("expected second Loop 2D click to close editor and hide CSE rings")
	}

	// 4. ui_swipe orbiting the real 3D ViewportPanel camera.
	yawBefore, pitchBefore := ctrl.Camera.YawRad, ctrl.Camera.PitchRad
	swipeRes := call("ui_swipe", uiplay.SwipeRequest{
		X1: 220, Y1: 240, OffsetX: 140, OffsetY: 60, Steps: 8, Button: "left",
	}).(*uiplay.ActionResult)
	if !swipeRes.OK {
		t.Fatalf("ui_swipe failed: %+v", swipeRes)
	}
	if math.Abs(ctrl.Camera.YawRad-yawBefore) < 1e-4 && math.Abs(ctrl.Camera.PitchRad-pitchBefore) < 1e-4 {
		t.Fatalf("expected ui_swipe on 3D viewport to orbit camera (yaw=%.4f->%.4f pitch=%.4f->%.4f)",
			yawBefore, ctrl.Camera.YawRad, pitchBefore, ctrl.Camera.PitchRad)
	}

	// 5. ui_scroll zooming the real 3D ViewportPanel camera.
	distBefore := ctrl.Camera.Distance
	scrollRes := call("ui_scroll", uiplay.ScrollRequest{X: 300, Y: 300, DY: -120}).(*uiplay.ActionResult)
	if !scrollRes.OK {
		t.Fatalf("ui_scroll failed: %+v", scrollRes)
	}
	if math.Abs(ctrl.Camera.Distance-distBefore) < 1e-4 {
		t.Fatalf("expected ui_scroll on 3D viewport to zoom camera distance (before=%.4f after=%.4f)",
			distBefore, ctrl.Camera.Distance)
	}

	// 6. ui_screenshot visual audit writes valid PNG with zero layout bugs.
	shotPath := filepath.Join(t.TempDir(), "aperture_uiplay.png")
	shotRes := call("ui_screenshot", uiplay.ScreenshotRequest{OutPath: shotPath}).(*uiplay.ScreenshotResult)
	if shotRes.PNGBytesCount == 0 || len(shotRes.Issues) != 0 {
		t.Fatalf("ui_screenshot unexpected result: bytes=%d issues=%+v", shotRes.PNGBytesCount, shotRes.Issues)
	}

	// 7. ui_playtest_journey runs a full multi-step scripted user journey cleanly.
	rep := call("ui_playtest_journey", map[string]any{
		"steps": []uiplay.JourneyStep{
			{Name: "audit_initial", Action: "assert_no_issues"},
			{Name: "verify_viewport", Action: "assert_widget", Widget: "viewport_3d"},
			{Name: "open_aero", Action: "click", Widget: "Aero", RequireChanged: true},
			{Name: "open_stealth", Action: "click", Widget: "Stealth", RequireChanged: true},
			{Name: "return_3d", Action: "click", Widget: "3D", RequireChanged: true},
			{Name: "capture_final", Action: "screenshot"},
		},
	}).(*uiplay.JourneyReport)
	if !rep.OK || rep.PassedSteps != 6 || rep.FailedSteps != 0 {
		t.Fatalf("ui_playtest_journey failed: %+v", rep)
	}
}
