package panels_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestUserUsageRegression_CSERingsHiddenWhenLoopEditorClosed(t *testing.T) {
	if panels.ShouldDrawCSERingsOverlay(nil, false) {
		t.Fatalf("expected ShouldDrawCSERingsOverlay(nil, false) == false")
	}
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if ctrl.ShowLoopEditor {
		t.Fatalf("expected ShowLoopEditor to default to false")
	}
	if panels.ShouldDrawCSERingsOverlay(ctrl, false) {
		t.Fatalf("expected CSE station rings hidden when Loop 2D editor is closed")
	}

	ctrl.ShowLoopEditor = true
	if !panels.ShouldDrawCSERingsOverlay(ctrl, false) {
		t.Fatalf("expected CSE station rings visible when Loop 2D editor is open")
	}
	if panels.ShouldDrawCSERingsOverlay(ctrl, true) {
		t.Fatalf("expected CSE station rings suppressed while Flight HUD is active")
	}
}

func TestUserUsageRegression_SelectedPartBannerMassMatchesFeatureTree(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	m := ctrl.Store.Snapshot()
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		t.Fatalf("expected default aircraft model with fuselages")
	}

	foundCanopy := false
	for i, f := range m.Geometry.Fuselages {
		ctrl.SelectedHardwareID = ""
		ctrl.SelectedComp = uint32(i + 1)
		info := ctrl.ResolvePartInspectInfo()
		if !info.Valid {
			t.Fatalf("fuselage %d (%q): ResolvePartInspectInfo returned invalid", i+1, f.Name)
		}
		wantKg := app.EstimateFuselageMassKg(f)
		if math.Abs(info.MassKg-wantKg) > 1e-6 {
			t.Fatalf("fuselage %d (%q): banner MassKg=%.2f, want FeatureTree mass %.2f", i+1, f.Name, info.MassKg, wantKg)
		}
		if f.IsCanopy() {
			foundCanopy = true
			if info.MassKg > 500 {
				t.Fatalf("canopy %q banner mass %.1f kg looks like total airframe mass (expected < 500 kg)", f.Name, info.MassKg)
			}
		}
	}
	if !foundCanopy {
		t.Logf("default aircraft has no canopy fuselage; verified all %d fuselages", len(m.Geometry.Fuselages))
	}

	wingBase := len(m.Geometry.Fuselages) + 1
	for i, w := range m.Geometry.Wings {
		ctrl.SelectedHardwareID = ""
		ctrl.SelectedComp = uint32(wingBase + i)
		info := ctrl.ResolvePartInspectInfo()
		if !info.Valid {
			t.Fatalf("wing %d (%q): ResolvePartInspectInfo returned invalid", i+1, w.Name)
		}
		wantKg := app.EstimateWingMassKg(w)
		if math.Abs(info.MassKg-wantKg) > 1e-6 {
			t.Fatalf("wing %d (%q): banner MassKg=%.2f, want FeatureTree mass %.2f", i+1, w.Name, info.MassKg, wantKg)
		}
	}
}

func TestUserUsageRegression_NarrowBottomDrawerTabLabelNoClip(t *testing.T) {
	if got := panels.BottomDrawerGitTabTitle(520, 1); got != "Git (1)" {
		t.Fatalf("BottomDrawerGitTabTitle(520, 1) = %q, want %q", got, "Git (1)")
	}
	if got := panels.BottomDrawerGitTabTitle(579, 3); got != "Git (3)" {
		t.Fatalf("BottomDrawerGitTabTitle(579, 3) = %q, want %q", got, "Git (3)")
	}
	if got := panels.BottomDrawerGitTabTitle(900, 1); got != "Hardware Git / Comments (1)" {
		t.Fatalf("BottomDrawerGitTabTitle(900, 1) = %q, want %q", got, "Hardware Git / Comments (1)")
	}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	drawer := panels.NewBottomDrawer(ctrl)
	ctrl.SetBottomDrawerExpanded(true)

	th := theme.New()
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for _, w := range []int{520, 1024} {
			dims := drawer.Layout(makeTestContext(w, 200), th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("BottomDrawer.Layout(w=%d, dark=%v) returned degenerate dims %+v", w, dark, dims.Size)
			}
			if dims.Size.X > w {
				t.Fatalf("BottomDrawer.Layout(w=%d, dark=%v) overflowed width: %d > %d", w, dark, dims.Size.X, w)
			}
		}
	}
}

func TestUserUsageRegression_WorkspaceSweepThemeToggleAndStartScreen(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	th := theme.New()
	reg := panels.NewRegistry(ctrl)
	rail := panels.NewToolRail(ctrl)
	start := panels.NewStartScreen(t.TempDir())

	modes := []app.EngineeringMode{
		app.ModeCAD,
		app.ModeAero,
		app.ModeStructProp,
		app.ModeFlightFBW,
		app.ModeBlueprint,
		app.ModeAIMCP,
		app.ModeStealthRadar,
		app.ModeEvolution,
	}

	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		// Start Screen at 1024x700 must render cleanly in both themes.
		if dims := start.Layout(makeTestContext(1024, 700), th, ctrl); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("StartScreen.Layout(dark=%v) returned degenerate dims %+v", dark, dims.Size)
		}

		// Tool rail with bottom drawer open must not panic or mis-size.
		ctrl.SetBottomDrawerExpanded(true)
		if dims := rail.Layout(makeTestContext(36, 620), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("ToolRail.Layout(dark=%v) returned degenerate dims %+v", dark, dims.Size)
		}

		// Sweep every engineering mode and lay out all registered panels.
		for _, mode := range modes {
			ctrl.Mode = mode
			for id, p := range reg {
				dims := p.Layout(makeTestContext(1024, 700), th)
				if dims.Size.X <= 0 || dims.Size.Y <= 0 {
					t.Errorf("mode=%s dark=%v panel=%s returned degenerate dims %+v", mode.Key(), dark, id, dims.Size)
				}
			}
		}
	}
}
