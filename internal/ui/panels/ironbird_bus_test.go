package panels_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/Ingeniumware/aperture/internal/ui/app"
	"github.com/Ingeniumware/aperture/internal/ui/panels"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
)

func TestIronBirdBusPanelLayoutBenchAndExport(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	p := panels.NewIronBirdBusPanel(ctrl)
	if p.ID() != "ironbird_studio" {
		t.Fatalf("unexpected panel ID %q", p.ID())
	}

	rep, err := p.RunIronBird()
	if err != nil || rep == nil || !rep.Pass || len(rep.Trace) < 10 {
		t.Fatalf("RunIronBird failed: rep=%+v err=%v", rep, err)
	}

	outDir := filepath.Join(t.TempDir(), "fw_out")
	gotDir, err := p.ExportFirmwareToDir(outDir)
	if err != nil || gotDir != outDir {
		t.Fatalf("ExportFirmwareToDir failed: dir=%q err=%v", gotDir, err)
	}
	for _, name := range []string{"np_hw_hal.h", "np_vehicle_firmware.c"} {
		st, err := os.Stat(filepath.Join(outDir, name))
		if err != nil || st.Size() < 1000 {
			t.Fatalf("expected generated firmware file %s > 1KB, err=%v", name, err)
		}
	}

	// Verify headless Gio layout across both Precision Dark and Technical Daylight themes.
	th := theme.New()
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for tab := 0; tab < 3; tab++ {
			p.SetActiveSubTab(tab)
			gtx := makeTestContext(1040, 720)
			dims := p.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("IronBirdBusPanel dark=%v tab=%d rendered empty dims %+v", dark, tab, dims.Size)
			}
		}
	}

	// Capture real offscreen GPU PNG screenshots when headless GPU is available.
	const w, h = 1120, 760
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Logf("headless GPU unavailable (%v); skipping PNG screenshot capture", err)
		return
	}
	defer win.Release()

	shots := []struct {
		tab  int
		dark bool
		path string
	}{
		{0, true, "/tmp/e2e_ironbird_bus_dark.png"},
		{1, true, "/tmp/e2e_ironbird_bench_dark.png"},
		{0, false, "/tmp/e2e_ironbird_bus_light.png"},
	}
	for _, sh := range shots {
		if th.Dark != sh.dark {
			th.ToggleTheme()
		}
		p.SetActiveSubTab(sh.tab)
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
