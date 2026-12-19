package panels

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestAeroPolarOverlayBaselineAVsLiveB(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	panel := &AeroPolarPanel{ctrl: ctrl}

	if panel.HasBaseline() {
		t.Fatalf("expected no baseline pinned initially")
	}
	if got := len(panel.MergePolarSeries(0)); got != 1 {
		t.Fatalf("expected 1 CL-alpha series without baseline, got %d", got)
	}

	// Pin Baseline Polar A at initial Mach.
	if !panel.PinBaseline("Base A (M0.18)") {
		t.Fatalf("PinBaseline returned false on valid LiveAero")
	}
	if !panel.HasBaseline() {
		t.Fatalf("expected HasBaseline=true after PinBaseline")
	}
	baseSnap, ok := panel.BaselineSnapshot()
	if !ok || !baseSnap.Valid() {
		t.Fatalf("expected valid BaselineSnapshot")
	}

	// Mutate live Mach so Live Polar B diverges from Baseline Polar A.
	ctrl.SetAeroMach(0.45)

	// Verify CL-alpha (0), Drag Polar (1), and Spanload (2) all overlay Baseline A dashed.
	s0 := panel.MergePolarSeries(0)
	if len(s0) != 2 || !s0[1].Dashed {
		t.Fatalf("CL-alpha overlay expected 2 series with dashed Baseline A, got len=%d dashed=%v", len(s0), len(s0) > 1 && s0[1].Dashed)
	}
	s1 := panel.MergePolarSeries(1)
	if len(s1) != 3 || !s1[2].Dashed {
		t.Fatalf("Drag Polar overlay expected 3 series with dashed Baseline A, got len=%d", len(s1))
	}
	if len(baseSnap.SpanY) >= 2 {
		s2 := panel.MergePolarSeries(2)
		if len(s2) != 2 || !s2[1].Dashed {
			t.Fatalf("Spanload overlay expected 2 series with dashed Baseline A, got len=%d", len(s2))
		}
	}

	// Layout both AeroPolarPanel and AeroDeckPanel in Dark & Daylight themes.
	thDark := theme.New()
	thLight := theme.New()
	thLight.Pal = theme.TechnicalDaylight()
	for _, th := range []*theme.Theme{thDark, thLight} {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(900, 600)),
		}
		dims := panel.Layout(gtx, th)
		if dims.Size.X == 0 || dims.Size.Y == 0 {
			t.Fatalf("AeroPolarPanel returned zero dims: %v", dims.Size)
		}

		deck := &AeroDeckPanel{ctrl: ctrl}
		dimsDeck := deck.Layout(gtx, th)
		if dimsDeck.Size.X == 0 || dimsDeck.Size.Y == 0 {
			t.Fatalf("AeroDeckPanel returned zero dims: %v", dimsDeck.Size)
		}
	}

	panel.ClearBaseline()
	if panel.HasBaseline() {
		t.Fatalf("expected HasBaseline=false after ClearBaseline")
	}
	if got := len(panel.MergePolarSeries(0)); got != 1 {
		t.Fatalf("expected 1 series after ClearBaseline, got %d", got)
	}
}

func TestAeroExportSectionRespectsEvalGate(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	evalgate.EnforceInTests(true)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	calledDialog := false
	origPick := pickSaveFile
	pickSaveFile = func(title, defaultName, filterLabel, pattern string) (string, error) {
		calledDialog = true
		return "", nil
	}
	t.Cleanup(func() { pickSaveFile = origPick })

	sec := &aeroExportSection{}
	sec.ensureInit()
	sec.triggerExport(ctrl, app.ExportDatasetPolars, "CSV")

	if calledDialog {
		t.Fatalf("unlicensed export must not open file dialog")
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("unlicensed export must trigger License modal request")
	}
}
