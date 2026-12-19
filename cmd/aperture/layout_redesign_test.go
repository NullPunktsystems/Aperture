package main

import (
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newTestShell(t *testing.T) *ideShell {
	t.Helper()
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	appManifest, err := manifest.LoadDefault()
	if err != nil {
		t.Fatalf("manifest.LoadDefault: %v", err)
	}
	ctrl.ConfigureRuntime(appManifest)
	ctrl.ShowLeftDock = false
	ctrl.ShowBottomDock = false
	ctrl.ShowRightDock = true

	th := theme.New()
	reg := panels.NewRegistry(ctrl)
	layoutCache := map[string]*dock.WorkspaceLayout{
		"cad_viewport_only": dock.DefaultLayout("cad_viewport_only"),
		"render_studio": {
			Mode: "render_studio",
			Root: &dock.Node{ID: "studio", Tabs: []dock.PanelID{"render_studio"}},
		},
		"aero":              dock.DefaultLayout("aero"),
		"prop":              dock.DefaultLayout("prop"),
		"struct_only":       dock.DefaultLayout("struct_only"),
		"stealth_radar":     dock.DefaultLayout("stealth_radar"),
		"flight_fbw":        dock.DefaultLayout("flight_fbw"),
		"evo":               dock.DefaultLayout("evo"),
		"blueprint":         dock.DefaultLayout("blueprint"),
		"export_plm":        dock.DefaultLayout("export_plm"),
	}
	s := &ideShell{
		ctrl:              ctrl,
		appManifest:       appManifest,
		startScreen:       panels.NewStartScreen(t.TempDir()),
		th:                th,
		registry:          reg,
		layoutCache:       layoutCache,
		narrowLayoutCache: layoutCache,
		cmdClicks:         make(map[string]*widget.Clickable),
		activeSubTab:      make(map[string]string),
		featureTree:       panels.NewFeatureTreePanel(ctrl),
		toolRail:          panels.NewToolRail(ctrl),
		bottomDrawer:      panels.NewBottomDrawer(ctrl),
		licenseModal:      panels.NewLicenseModal(),
	}
	s.ensureWorkbench()
	s.cmdPalette = panels.NewCommandPalette(ctrl, s.dispatchCommand)
	return s
}

func saveShellPNG(t *testing.T, s *ideShell, w, h int, outPath string) {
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
	s.layoutWorkbench(gtx)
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

func TestCleanFourTabLayoutAndBuiltinPlugins(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)
	s := newTestShell(t)
	mgr := s.ctrl.PluginManager()

	// 1. Default state: 3 built-in modules registered & disabled -> ONLY 4 top tabs visible.
	for _, id := range []string{"observables-suite", "evo-mdao-studio", "plm-compliance"} {
		if _, ok := mgr.Get(id); !ok {
			t.Fatalf("expected built-in plugin %q registered by default", id)
		}
		if mgr.IsEnabled(id) {
			t.Fatalf("expected built-in plugin %q disabled by default", id)
		}
	}
	vis := schema.VisibleWorkspaces(s.appManifest.Workspaces, mgr.IsEnabled)
	if len(vis) != 5 {
		t.Fatalf("default visible workspaces = %d, want 5 (Design | Studio | Simulate | Flight | Release)", len(vis))
	}
	if vis[0].Label != "Design" || vis[1].Label != "Studio" || vis[2].Label != "Simulate" || vis[3].Label != "Flight" || vis[4].Label != "Release" {
		t.Fatalf("unexpected default tab labels: %+v", vis)
	}

	// Render Clean 4-Tab Default in Precision Dark & Technical Daylight (1440x900).
	s.setDocTabByID("design")
	saveShellPNG(t, s, 1440, 900, "/tmp/dc7_aperture_clean_4tabs_dark.png")
	s.th.ToggleTheme()
	saveShellPNG(t, s, 1440, 900, "/tmp/dc7_aperture_clean_4tabs_light.png")
	s.th.ToggleTheme()

	// 2. Enable observables-suite -> Simulate reveals 4th sub-tab "Observables".
	if err := mgr.Enable("observables-suite"); err != nil {
		t.Fatalf("Enable(observables-suite): %v", err)
	}
	visObs := schema.VisibleWorkspaces(s.appManifest.Workspaces, mgr.IsEnabled)
	if len(visObs) != 5 || len(visObs[2].SubTabs) != 4 || visObs[2].SubTabs[3].Label != "Observables" {
		t.Fatalf("expected Simulate to reveal Observables sub-tab, got %+v", visObs[2].SubTabs)
	}
	s.setDocTabByID("observables")
	saveShellPNG(t, s, 1440, 900, "/tmp/dc7_aperture_observables_enabled_dark.png")

	// 3. Backward-compatibility check on all legacy tab IDs (auto-enables opt-in built-ins).
	for _, legacyID := range []string{"3d", "studio", "aero", "prop", "struct", "stealth", "observables", "flight", "fly", "optimize", "blueprints", "plm"} {
		s.setDocTabByID(legacyID)
	}
	if !mgr.IsEnabled("evo-mdao-studio") || !mgr.IsEnabled("plm-compliance") {
		t.Fatalf("expected legacy setDocTabByID(optimize/plm) to auto-enable built-in plugins")
	}
	visAll := schema.VisibleWorkspaces(s.appManifest.Workspaces, mgr.IsEnabled)
	if len(visAll) != 6 {
		t.Fatalf("expected all 6 top workspaces visible after enabling evo-mdao-studio, got %d", len(visAll))
	}
}

func TestAllWorkspacesVisualAuditScreenshots(t *testing.T) {
	if os.Getenv("APERTURE_DC9_AUDIT") != "1" {
		t.Skip("set APERTURE_DC9_AUDIT=1 to capture all 6 workspace audit PNGs")
	}
	s := newTestShell(t)
	mgr := s.ctrl.PluginManager()

	targets := []struct {
		tabID   string
		enable  string
		outPath string
	}{
		{"aero", "", "/tmp/dc9_ap_aero.png"},
		{"prop", "", "/tmp/dc9_ap_prop.png"},
		{"struct", "", "/tmp/dc9_ap_struct.png"},
		{"flight", "", "/tmp/dc9_ap_flight.png"},
		{"blueprints", "", "/tmp/dc9_ap_release.png"},
		{"optimize", "evo-mdao-studio", "/tmp/dc9_ap_optimize.png"},
	}
	for _, tgt := range targets {
		if tgt.enable != "" {
			if err := mgr.Enable(tgt.enable); err != nil {
				t.Fatalf("Enable(%s): %v", tgt.enable, err)
			}
		}
		s.setDocTabByID(tgt.tabID)
		saveShellPNG(t, s, 1440, 900, tgt.outPath)
	}
}
