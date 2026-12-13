//go:build internal_research

package panels_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/radar/lidar"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestLiDARStealthPanelAnalysisAndHeadlessLayout(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	p := panels.NewLiDARStealthPanel(ctrl)
	if p.ID() != "lidar_stealth" {
		t.Fatalf("unexpected panel ID %q", p.ID())
	}

	th := theme.New()
	// Pre-run layout in Precision Dark & Technical Daylight themes.
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		dims := p.Layout(makeTestContext(680, 480), th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("pre-run Layout(dark=%v) returned degenerate dims %+v", dark, dims.Size)
		}
	}

	// Run analysis across 1550 nm Clear vs Fog and verify physical attenuation.
	p.SetWavelengthNM(1550)
	p.SetCoatingID("lo_dark_matte")
	p.SetWeather(lidar.WeatherClear)
	clearRes, err := p.RunAnalysis()
	if err != nil {
		t.Fatalf("RunAnalysis(1550nm, Clear) failed: %v", err)
	}
	if clearRes == nil || math.IsNaN(clearRes.PeakLCS_M2) || clearRes.PeakLCS_M2 <= 0 {
		t.Fatalf("expected positive finite PeakLCS_M2, got %+v", clearRes)
	}
	if clearRes.MaxRange50M < clearRes.MaxRange90M {
		t.Fatalf("expected MaxRange50M (%.1f) >= MaxRange90M (%.1f)", clearRes.MaxRange50M, clearRes.MaxRange90M)
	}
	if len(clearRes.PeakViewHotspots) == 0 {
		t.Fatalf("expected non-empty PeakViewHotspots")
	}

	p.SetWeather(lidar.WeatherFog)
	fogRes, err := p.RunAnalysis()
	if err != nil {
		t.Fatalf("RunAnalysis(1550nm, Fog) failed: %v", err)
	}
	if fogRes.MaxRange90M >= clearRes.MaxRange90M && clearRes.MaxRange90M > 0 {
		t.Fatalf("expected Fog R90 (%.1fm) < Clear R90 (%.1fm)", fogRes.MaxRange90M, clearRes.MaxRange90M)
	}

	// Post-run layout with populated tabular results across both themes.
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		dims := p.Layout(makeTestContext(680, 480), th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("post-run Layout(dark=%v) returned degenerate dims %+v", dark, dims.Size)
		}
	}
}
