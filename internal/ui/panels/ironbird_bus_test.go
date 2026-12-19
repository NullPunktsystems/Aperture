package panels_test

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appmesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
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
		{1, false, "/tmp/e2e_ironbird_bench_light.png"},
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

func TestIronBirdBusPanelBidirectionalTraceSyncAndRailUpdate(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ap-ib-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "m.sock")
	regDir := filepath.Join(dir, "apps")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}

	lm, err := busbridge.JoinLiveMesh(ctx, busbridge.LiveMeshOptions{
		SocketPath:        sock,
		RegistryDir:       regDir,
		Version:           "1.0.0",
		DisableAutoLaunch: true,
	})
	if err != nil {
		t.Fatalf("JoinLiveMesh: %v", err)
	}
	defer func() { _ = lm.Close() }()
	ctrl.AttachLiveMesh(lm)

	lm.SetBoardLiveHandler(func(bp mechatronics.BoardPackage) {
		_ = ctrl.ApplySyncedBoard(bp, "trace-live")
	})
	lm.SetActionHandler(func(inv appmesh.ActionInvocation) (appmesh.ActionResult, error) {
		if inv.Action == "run_iron_bird" {
			ctrl.RequestIronBirdFocusAndRun()
		}
		return appmesh.ActionResult{OK: true, Focused: true}, nil
	})

	trace, err := appmesh.Join(ctx, appmesh.Options{
		SocketPath:        sock,
		RegistryDir:       regDir,
		DisableAutoLaunch: true,
		Manifest: appmesh.AppManifest{
			AppID:       "trace",
			DisplayName: "Trace PCB Studio",
			Version:     "0.2.0",
			Menus: []appmesh.MenuContribution{
				{
					ID:           "trace.edit_pcb",
					Label:        "Edit PCB in Trace…",
					MenuPath:     "Apps",
					Action:       "open_board",
					AcceptsTypes: []string{"np-board"},
				},
				{
					ID:           "trace.open_harness",
					Label:        "Inspect Harness in Trace…",
					MenuPath:     "Apps",
					Action:       "open_harness",
					AcceptsTypes: []string{"np-board"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("trace Join: %v", err)
	}
	defer func() { _ = trace.Close() }()

	traceInvokedCh := make(chan appmesh.ActionInvocation, 4)
	trace.OnAction(func(_ context.Context, inv appmesh.ActionInvocation) (appmesh.ActionResult, error) {
		traceInvokedCh <- inv
		return appmesh.ActionResult{OK: true, Focused: true, Message: "Trace opened " + inv.TargetID}, nil
	})
	traceBoardCh := make(chan appmesh.StateUpdate, 4)
	trace.OnStateUpdate("np-board", func(upd appmesh.StateUpdate) {
		traceBoardCh <- upd
	})

	p := panels.NewIronBirdBusPanel(ctrl)
	baseRep, err := p.RunIronBird()
	if err != nil || baseRep == nil {
		t.Fatalf("initial RunIronBird: %v", err)
	}
	baseMinV := baseRep.MinBusVoltV
	basePeakC := baseRep.PeakBoardTempC

	// 1. Trace pushes a higher-resistance, higher-thermal-impedance .np-board live.
	stressed := mechatronics.DefaultFlightControllerBoard()
	stressed.ID = "fc_stressed_28v"
	stressed.Name = "Trace Stressed 28V FC"
	stressed.LengthMM = 140.0
	stressed.WidthMM = 92.0
	stressed.MassG = 245.0
	for i := range stressed.PowerRails {
		stressed.PowerRails[i].SeriesOhm *= 4.0
	}
	for i := range stressed.ThermalNodes {
		stressed.ThermalNodes[i].RdsOnOhm *= 3.0
		stressed.ThermalNodes[i].QuiescentW += 4.0
	}
	if _, err := trace.PublishState(ctx, "np-board", stressed.ID, stressed); err != nil {
		t.Fatalf("trace PublishState: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ctrl.SyncedBoardSnapshot().Mounted.Board.ID == "fc_stressed_28v" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if gotID := ctrl.SyncedBoardSnapshot().Mounted.Board.ID; gotID != "fc_stressed_28v" {
		t.Fatalf("expected live synced board fc_stressed_28v, got %q", gotID)
	}

	// 2. Trace triggers run_iron_bird deep-link -> Layout consumes pending run & updates rail/thermal telemetry!
	if _, err := trace.InvokeMenu(ctx, "aperture.iron_bird", appmesh.ActionInvocation{
		TargetType: "np-board",
		TargetID:   stressed.ID,
	}); err != nil {
		t.Fatalf("trace InvokeMenu(aperture.iron_bird): %v", err)
	}

	th := theme.New()
	p.SetActiveSubTab(1)
	p.Layout(makeTestContext(1040, 720), th)
	updatedRep := p.LastBenchReport()
	if updatedRep == nil {
		t.Fatalf("expected updated Iron-Bird report after live board sync")
	}
	if updatedRep.MinBusVoltV >= baseMinV {
		t.Fatalf("expected 4x rail resistance to increase 28V bus sag (base=%.3fV, updated=%.3fV)", baseMinV, updatedRep.MinBusVoltV)
	}
	if updatedRep.PeakBoardTempC <= basePeakC {
		t.Fatalf("expected higher thermal dissipation to raise peak PCB temp (base=%.2fC, updated=%.2fC)", basePeakC, updatedRep.PeakBoardTempC)
	}

	// 3. Aperture triggers "Edit PCB in Trace…" & "Inspect Harness in Trace…" -> Trace receives both!
	p.EditPCBInTrace()
	select {
	case inv := <-traceInvokedCh:
		if inv.Action != "open_board" || inv.TargetID != "fc_stressed_28v" {
			t.Fatalf("unexpected EditPCBInTrace invocation: %+v", inv)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for trace.edit_pcb")
	}

	p.InspectHarnessInTrace()
	select {
	case inv := <-traceInvokedCh:
		if inv.Action != "open_harness" || inv.TargetID != "fc_stressed_28v" {
			t.Fatalf("unexpected InspectHarnessInTrace invocation: %+v", inv)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for trace.open_harness")
	}

	// 4. Aperture updates board locally (e.g., imported/edited) and triggers "Sync Board -> Trace" -> Trace receives board broadcast!
	outbound := stressed
	outbound.ID = "fc_aperture_sync_02"
	outbound.Revision = "5.0"
	if err := ctrl.ApplySyncedBoard(outbound, "import:fc_aperture_sync_02.np-board"); err != nil {
		t.Fatalf("ApplySyncedBoard outbound: %v", err)
	}
	p.SyncBoardToTrace()
	select {
	case upd := <-traceBoardCh:
		if upd.EntityID != "fc_aperture_sync_02" {
			t.Fatalf("expected SyncBoardToTrace to broadcast fc_aperture_sync_02, got %q", upd.EntityID)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for SyncBoardToTrace broadcast")
	}
}
