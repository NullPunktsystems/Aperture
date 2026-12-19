package panels_test

import (
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestCockpitSystemsPanelLayoutAndScreenshots(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	if err := ctrl.VehicleQuickStart(); err != nil {
		t.Fatalf("VehicleQuickStart: %v", err)
	}
	_ = ctrl.SetCockpitDetent("flaps", 1)
	_ = ctrl.SetCockpitAnalog("throttle", 0.72)
	_ = ctrl.SetCockpitAnalog("pitch", 0.25)
	_ = ctrl.SetCockpitAnalog("roll", -0.15)
	for i := 0; i < 8; i++ {
		_, _ = ctrl.StepVehiclePlant(0.15)
	}
	// Pause Auto-Sim during static screenshot capture for determinism.
	ctrl.SetVehicleAutoSim(false)

	p := panels.NewCockpitSystemsPanel(ctrl)
	if p.ID() != "cockpit_systems" {
		t.Fatalf("unexpected panel ID %q", p.ID())
	}

	th := theme.New()
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for _, sz := range [][2]int{{1440, 900}, {640, 800}} {
			gtx := makeTestContext(sz[0], sz[1])
			dims := p.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("CockpitSystemsPanel dark=%v size=%v rendered empty dims %+v", dark, sz, dims.Size)
			}
		}
	}

	const w, h = 1440, 900
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Logf("headless GPU unavailable (%v); skipping PNG screenshot capture", err)
		return
	}
	defer win.Release()

	shots := []struct {
		dark bool
		path string
	}{
		{true, "/tmp/aperture_cockpit_dark.png"},
		{false, "/tmp/aperture_cockpit_light.png"},
	}
	for _, sh := range shots {
		if th.Dark != sh.dark {
			th.ToggleTheme()
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		p.Layout(gtx, th)
		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", sh.path, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", sh.path, err)
		}
		f, err := os.Create(sh.path)
		if err != nil {
			t.Fatalf("create %s: %v", sh.path, err)
		}
		if err := png.Encode(f, img); err != nil {
			_ = f.Close()
			t.Fatalf("encode %s: %v", sh.path, err)
		}
		_ = f.Close()
	}
}
