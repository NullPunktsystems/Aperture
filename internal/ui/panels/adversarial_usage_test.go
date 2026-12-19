//go:build internal_research

package panels_test

import (
	"context"
	"encoding/json"
	"image"
	"math"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/radar/lidar"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore/uiplay"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type adversarialHarness struct {
	ctrl   *app.Controller
	th     *theme.Theme
	reg    map[dock.PanelID]dock.Panel
	vp     *panels.ViewportPanel
	loopEd *panels.LoopEditorPanel
	lidarP *panels.LiDARStealthPanel

	activeTabIdx int
	lidarRes     *lidar.StealthSummary
	lidarErr     error

	tabClicks    [9]widget.Clickable
	btnAddFus    widget.Clickable
	btnAddWing   widget.Clickable
	btnLoop2D    widget.Clickable
	btnXMirror   widget.Clickable
	btnRunLiDAR  widget.Clickable
	btnTheme     widget.Clickable
}

var adversarialMainTabs = [9]struct {
	id      string
	label   string
	mode    app.EngineeringMode
	panelID dock.PanelID
}{
	{"tab_3d", "3D", app.ModeCAD, "viewport"},
	{"tab_aero", "Aero", app.ModeAero, "aero_deck"},
	{"tab_prop", "Prop", app.ModeStructProp, "prop_schematic"},
	{"tab_struct", "Struct", app.ModeStructProp, "struct_vn"},
	{"tab_stealth", "Stealth", app.ModeStealthRadar, "lidar_stealth"},
	{"tab_flight", "Flight", app.ModeFlightFBW, "flight_pfd"},
	{"tab_optimize", "Optimize", app.ModeEvolution, "evo_studio"},
	{"tab_blueprints", "Blueprints", app.ModeBlueprint, "blueprint_sheet"},
	{"tab_plm", "PLM", app.ModeBlueprint, "plm_requirements"},
}

func (h *adversarialHarness) tabRects(w int) [9]image.Rectangle {
	var rects [9]image.Rectangle
	// Fit all 9 tabs cleanly at both 1440px and 1024px without overlap or clipping.
	tabW := 72
	if w >= 1200 {
		tabW = 86
	}
	x := 8
	for i := range rects {
		rects[i] = image.Rect(x, 6, x+tabW, 34)
		x += tabW + 4
	}
	return rects
}

func (h *adversarialHarness) actionRects(w int) (addFus, addWing, loop2D, xMirror, runLiDAR, themeBtn image.Rectangle) {
	// Place action buttons in second toolbar row [y=40..68] so even at 1024px nothing clips.
	addFus = image.Rect(8, 40, 124, 68)
	addWing = image.Rect(130, 40, 230, 68)
	loop2D = image.Rect(236, 40, 324, 68)
	xMirror = image.Rect(330, 40, 426, 68)
	runLiDAR = image.Rect(432, 40, 580, 68)
	themeBtn = image.Rect(min(w-96, 588), 40, min(w-8, 676), 68)
	return
}

func (h *adversarialHarness) layout(gtx layout.Context) layout.Dimensions {
	w, height := gtx.Constraints.Max.X, gtx.Constraints.Max.Y

	// Handle Ctrl+Z / Ctrl+Y undo/redo shortcuts just like Aperture's main shell.
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: "Z", Required: key.ModCtrl},
			key.Filter{Name: "Y", Required: key.ModCtrl},
		)
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			switch ke.Name {
			case "Z":
				_ = h.ctrl.Undo()
			case "Y":
				_ = h.ctrl.Redo()
			}
		}
	}

	tabRects := h.tabRects(w)
	for i, r := range tabRects {
		if h.tabClicks[i].Clicked(gtx) {
			h.activeTabIdx = i
			h.ctrl.Mode = adversarialMainTabs[i].mode
		}
		off := op.Offset(r.Min).Push(gtx.Ops)
		bgtx := gtx
		bgtx.Constraints = layout.Exact(r.Size())
		h.tabClicks[i].Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: r.Size()}
		})
		off.Pop()
	}

	rFus, rWing, rLoop, rMir, rLiDAR, rTheme := h.actionRects(w)
	actions := []struct {
		clk  *widget.Clickable
		rect image.Rectangle
		fn   func()
	}{
		{&h.btnAddFus, rFus, func() { h.ctrl.AddFuselagePrimitive() }},
		{&h.btnAddWing, rWing, func() {
			h.ctrl.AddWingPrimitive("main_wing", "Wing", 4.2, 2.4, 1.0, 0.35, 0.05, h.ctrl.MirrorMode, math3d.Vec3{X: 6.0, Y: 0.6, Z: 0.0})
		}},
		{&h.btnLoop2D, rLoop, func() { h.ctrl.ShowLoopEditor = !h.ctrl.ShowLoopEditor }},
		{&h.btnXMirror, rMir, func() { h.ctrl.MirrorMode = !h.ctrl.MirrorMode }},
		{&h.btnRunLiDAR, rLiDAR, func() { h.lidarRes, h.lidarErr = h.lidarP.RunAnalysis() }},
		{&h.btnTheme, rTheme, func() { h.th.ToggleTheme() }},
	}
	for _, a := range actions {
		if a.clk.Clicked(gtx) {
			a.fn()
		}
		off := op.Offset(a.rect.Min).Push(gtx.Ops)
		bgtx := gtx
		bgtx.Constraints = layout.Exact(a.rect.Size())
		a.clk.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: a.rect.Size()}
		})
		off.Pop()
	}

	// Main workspace body [0, 74, w, height-74]
	bodyY := 74
	bodyH := max(64, height-bodyY)
	if h.activeTabIdx == 0 && h.ctrl.ShowLoopEditor {
		// Split 3D viewport + live Loop 2D Cross-Section Editor side-by-side.
		cseW := min(360, w/3)
		vpW := max(120, w-cseW)

		vpOff := op.Offset(image.Pt(0, bodyY)).Push(gtx.Ops)
		vpGtx := gtx
		vpGtx.Constraints = layout.Exact(image.Pt(vpW, bodyH))
		h.vp.Layout(vpGtx, h.th)
		vpOff.Pop()

		cseOff := op.Offset(image.Pt(vpW, bodyY)).Push(gtx.Ops)
		cseGtx := gtx
		cseGtx.Constraints = layout.Exact(image.Pt(cseW, bodyH))
		h.loopEd.Layout(cseGtx, h.th)
		cseOff.Pop()
	} else {
		bodyOff := op.Offset(image.Pt(0, bodyY)).Push(gtx.Ops)
		bodyGtx := gtx
		bodyGtx.Constraints = layout.Exact(image.Pt(w, bodyH))
		pid := adversarialMainTabs[h.activeTabIdx].panelID
		if p, ok := h.reg[pid]; ok {
			p.Layout(bodyGtx, h.th)
		} else {
			h.vp.Layout(bodyGtx, h.th)
		}
		bodyOff.Pop()
	}

	return layout.Dimensions{Size: gtx.Constraints.Max}
}

func (h *adversarialHarness) widgetsForSize(w, height int) []uiplay.WidgetInfo {
	tabRects := h.tabRects(w)
	ws := make([]uiplay.WidgetInfo, 0, 18)
	for i, r := range tabRects {
		ws = append(ws, uiplay.WidgetInfo{
			ID:      adversarialMainTabs[i].id,
			Label:   adversarialMainTabs[i].label,
			Role:    "tab",
			Rect:    [4]int{r.Min.X, r.Min.Y, r.Dx(), r.Dy()},
			Enabled: true,
			Visible: true,
			Active:  h.activeTabIdx == i,
		})
	}
	rFus, rWing, rLoop, rMir, rLiDAR, rTheme := h.actionRects(w)
	ws = append(ws,
		uiplay.WidgetInfo{ID: "btn_add_fus", Label: "+ Add Fuselage", Role: "button", Rect: [4]int{rFus.Min.X, rFus.Min.Y, rFus.Dx(), rFus.Dy()}, Enabled: true, Visible: true},
		uiplay.WidgetInfo{ID: "btn_add_wing", Label: "+ Add Wing", Role: "button", Rect: [4]int{rWing.Min.X, rWing.Min.Y, rWing.Dx(), rWing.Dy()}, Enabled: true, Visible: true},
		uiplay.WidgetInfo{ID: "btn_loop2d", Label: "Loop 2D", Role: "button", Rect: [4]int{rLoop.Min.X, rLoop.Min.Y, rLoop.Dx(), rLoop.Dy()}, Enabled: true, Visible: true, Active: h.ctrl.ShowLoopEditor},
		uiplay.WidgetInfo{ID: "btn_xmirror", Label: "X MIRROR", Role: "button", Rect: [4]int{rMir.Min.X, rMir.Min.Y, rMir.Dx(), rMir.Dy()}, Enabled: true, Visible: true, Active: h.ctrl.MirrorMode},
		uiplay.WidgetInfo{ID: "btn_run_lidar", Label: "Run LiDAR Stealth", Role: "button", Rect: [4]int{rLiDAR.Min.X, rLiDAR.Min.Y, rLiDAR.Dx(), rLiDAR.Dy()}, Enabled: true, Visible: true, Active: h.lidarRes != nil},
		uiplay.WidgetInfo{ID: "btn_theme", Label: "Theme", Role: "button", Rect: [4]int{rTheme.Min.X, rTheme.Min.Y, rTheme.Dx(), rTheme.Dy()}, Enabled: true, Visible: true, Active: !h.th.Dark},
		uiplay.WidgetInfo{ID: "workspace_body", Label: "Workspace Body", Role: "canvas", Rect: [4]int{0, 74, w, max(64, height-74)}, Enabled: true, Visible: true},
	)
	return ws
}

func TestApertureAdversarialRealUserUsage(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	reg := panels.NewRegistry(ctrl)
	vp := reg["viewport"].(*panels.ViewportPanel)
	defer vp.Close()
	loopEd := reg["loop_editor"].(*panels.LoopEditorPanel)
	lidarP := reg["lidar_stealth"].(*panels.LiDARStealthPanel)

	h := &adversarialHarness{
		ctrl:   ctrl,
		th:     theme.New(),
		reg:    reg,
		vp:     vp,
		loopEd: loopEd,
		lidarP: lidarP,
	}

	// Start from blank workspace.
	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	blankSnap := ctrl.Store.Snapshot()
	initFus := len(blankSnap.Geometry.Fuselages)
	initWings := len(blankSnap.Geometry.Wings)

	ctx := context.Background()
	runWithSize := func(w, height int) (*mcpcore.Server, func(string, any) any) {
		drv := uiplay.NewHeadlessGioDriver(w, height, h.layout,
			uiplay.WithWidgetsProvider(func() []uiplay.WidgetInfo { return h.widgetsForSize(w, height) }),
			uiplay.WithActiveViewProvider(func() string { return adversarialMainTabs[h.activeTabIdx].label }),
		)
		srv := mcpcore.NewServer(mcpcore.ServerConfig{Name: "aperture-adversarial", Version: "1.2.0"})
		if err := uiplay.RegisterTools(srv, drv, ""); err != nil {
			t.Fatalf("uiplay.RegisterTools: %v", err)
		}
		call := func(tool string, args any) any {
			t.Helper()
			raw, _ := json.Marshal(args)
			res, err := srv.Registry().Call(ctx, tool, raw)
			if err != nil {
				t.Fatalf("%s(%dx%d) failed: %v", tool, w, height, err)
			}
			return res
		}
		return srv, call
	}

	// 1. Blank workspace -> add fuselage + wing -> Loop 2D -> swipe CSE -> X MIRROR -> Undo/Redo.
	_, call1440 := runWithSize(1440, 900)

	call1440("ui_click", uiplay.ClickRequest{Widget: "+ Add Fuselage"})
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages); got != initFus+1 {
		t.Fatalf("after + Add Fuselage: fuselages=%d, want %d", got, initFus+1)
	}

	call1440("ui_click", uiplay.ClickRequest{Widget: "+ Add Wing"})
	if got := len(ctrl.Store.Snapshot().Geometry.Wings); got != initWings+1 {
		t.Fatalf("after + Add Wing: wings=%d, want %d", got, initWings+1)
	}

	call1440("ui_click", uiplay.ClickRequest{Widget: "Loop 2D"})
	if !ctrl.ShowLoopEditor || !panels.ShouldDrawCSERingsOverlay(ctrl, false) {
		t.Fatalf("expected Loop 2D open and CSE rings enabled")
	}

	// Swipe inside the live Loop 2D CSE canvas (right 360px of 1440x900).
	cseSwipe := call1440("ui_swipe", uiplay.SwipeRequest{
		X1: 1260, Y1: 260, OffsetX: 28, OffsetY: -18, Steps: 6, Button: "left",
	}).(*uiplay.ActionResult)
	if !cseSwipe.OK {
		t.Fatalf("Loop 2D CSE swipe failed: %+v", cseSwipe)
	}

	// Toggle X MIRROR.
	mirBefore := ctrl.MirrorMode
	call1440("ui_click", uiplay.ClickRequest{Widget: "X MIRROR"})
	if ctrl.MirrorMode == mirBefore {
		t.Fatalf("expected X MIRROR click to toggle MirrorMode")
	}

	// Undo/Redo via Ctrl+Z / Ctrl+Y and verify exact revision & finite geometry roundtrip.
	revBeforeUndo := ctrl.Store.Snapshot().Revision
	call1440("ui_key", uiplay.KeyRequest{Key: "Ctrl+Z"})
	if got := ctrl.Store.Snapshot().Revision; got == revBeforeUndo {
		t.Fatalf("expected Ctrl+Z to revert latest revision (%s), stayed unchanged", revBeforeUndo)
	}
	call1440("ui_key", uiplay.KeyRequest{Key: "Ctrl+Y"})
	if got := ctrl.Store.Snapshot().Revision; got != revBeforeUndo {
		t.Fatalf("after Ctrl+Y: revision=%s, want %s", got, revBeforeUndo)
	}
	for _, f := range ctrl.Store.Snapshot().Geometry.Fuselages {
		for _, sec := range f.Sections {
			if math.IsNaN(sec.Width) || math.IsInf(sec.Width, 0) || math.IsNaN(sec.Height) || math.IsInf(sec.Height, 0) {
				t.Fatalf("non-finite fuselage section after CSE/Undo/Redo: %+v", sec)
			}
		}
	}

	// 2. Switch to Stealth -> click Run LiDAR Stealth -> verify live LCS/Rmax updates.
	call1440("ui_click", uiplay.ClickRequest{Widget: "Stealth"})
	call1440("ui_click", uiplay.ClickRequest{Widget: "Run LiDAR Stealth"})
	if h.lidarErr != nil || h.lidarRes == nil {
		t.Fatalf("Run LiDAR Stealth failed: err=%v res=%v", h.lidarErr, h.lidarRes)
	}
	if h.lidarRes.PeakLCS_M2 <= 0 || math.IsNaN(h.lidarRes.PeakLCS_M2) || h.lidarRes.MaxRange50M < h.lidarRes.MaxRange90M {
		t.Fatalf("invalid live LiDAR Stealth result: %+v", h.lidarRes)
	}

	// 3. Click EVERY main tab at 1440x900 AND 1024x700 in both Dark and Daylight themes.
	outDir := t.TempDir()
	for _, sz := range [][2]int{{1440, 900}, {1024, 700}} {
		_, call := runWithSize(sz[0], sz[1])
		for _, dark := range []bool{true, false} {
			if h.th.Dark != dark {
				call("ui_click", uiplay.ClickRequest{Widget: "btn_theme"})
			}
			for _, tab := range adversarialMainTabs {
				res := call("ui_click", uiplay.ClickRequest{Widget: tab.id}).(*uiplay.ActionResult)
				if !res.OK {
					t.Fatalf("tab %s (%dx%d dark=%v) click failed", tab.label, sz[0], sz[1], dark)
				}
			}
			shotPath := filepath.Join(outDir, "aperture_audit.png")
			shot := call("ui_screenshot", uiplay.ScreenshotRequest{OutPath: shotPath}).(*uiplay.ScreenshotResult)
			if shot.PNGBytesCount == 0 || len(shot.Issues) != 0 {
				t.Fatalf("visual audit failed at %dx%d dark=%v: bytes=%d issues=%+v",
					sz[0], sz[1], dark, shot.PNGBytesCount, shot.Issues)
			}
		}
	}
}
