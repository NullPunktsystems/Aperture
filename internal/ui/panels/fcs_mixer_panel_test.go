package panels

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestFCSMixerPanelDarkAndDaylightRenderAndExport(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	panel := NewFCSMixerPanel(nil)
	panel.ExportDir = t.TempDir()

	darkTheme := theme.New()
	daylightTheme := theme.New()
	daylightTheme.ToggleTheme()
	if daylightTheme.Dark {
		t.Fatalf("expected Technical Daylight theme after ToggleTheme")
	}

	themes := []struct {
		name string
		th   *theme.Theme
	}{
		{"PrecisionDark", darkTheme},
		{"TechnicalDaylight", daylightTheme},
	}

	sizes := []image.Point{
		{X: 360, Y: 640},
		{X: 920, Y: 760},
	}

	for _, tc := range themes {
		for _, sz := range sizes {
			for phaseIdx := range flightfcs.CanonicalPhases {
				panel.activePhaseIdx = phaseIdx
				panel.blendFrac = 0.65
				var ops op.Ops
				gtx := layout.Context{
					Ops:         &ops,
					Constraints: layout.Exact(sz),
				}
				dims := panel.Layout(gtx, tc.th)
				if dims.Size.X <= 0 || dims.Size.Y <= 0 {
					t.Fatalf("%s at %v phase %d: expected positive dimensions, got %v",
						tc.name, sz, phaseIdx, dims.Size)
				}
			}
		}
	}

	// Verify live mixer output sensitivity inside the panel state.
	panel.PreviewCmd.Roll = 0.8
	panel.PreviewCond.DynamicPressurePa = 800.0
	lowQOut := panel.EvaluateCurrent()
	if lowQOut.UpGoingAileronMagDeg() <= lowQOut.DownGoingAileronMagDeg() {
		t.Fatalf("expected differential up-going aileron > down-going in panel preview")
	}

	panel.PreviewCond.DynamicPressurePa = 16000.0
	highQOut := panel.EvaluateCurrent()
	if highQOut.QFeelScale >= lowQOut.QFeelScale {
		t.Fatalf("expected Q-feel attenuation at 16 kPa (%.3f vs %.3f)",
			highQOut.QFeelScale, lowQOut.QFeelScale)
	}

	// Verify PX4, ArduPilot, and JSBSim export triggers write non-empty artifacts.
	for _, target := range []string{"px4", "ardupilot", "jsbsim"} {
		if err := panel.TriggerExport(target); err != nil {
			t.Fatalf("TriggerExport(%s): %v", target, err)
		}
		written := filepath.Join(panel.ExportDir, panel.LastExportName)
		st, err := os.Stat(written)
		if err != nil || st.Size() == 0 {
			t.Fatalf("expected non-empty exported file %s, err=%v", written, err)
		}
	}
}
