package busbridge

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/appmesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

func TestApertureLiveMesh_ZeroDaemonMenusAndLiveBoardSync(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "aperture-live.sock")
	regDir := filepath.Join(dir, "apps")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Aperture joins with zero external daemon running.
	lm, err := JoinLiveMesh(ctx, LiveMeshOptions{
		SocketPath:        sock,
		RegistryDir:       regDir,
		Version:           "1.0.0",
		DisableAutoLaunch: true,
	})
	if err != nil {
		t.Fatalf("JoinLiveMesh: %v", err)
	}
	defer func() { _ = lm.Close() }()

	liveBoardCh := make(chan mechatronics.BoardPackage, 1)
	lm.SetBoardLiveHandler(func(bp mechatronics.BoardPackage) {
		liveBoardCh <- bp
	})

	// 2. Peer PCB app ("trace") joins and contributes "Edit PCB in Trace…" menu.
	trace, err := appmesh.Join(ctx, appmesh.Options{
		SocketPath:        sock,
		RegistryDir:       regDir,
		DisableAutoLaunch: true,
		Manifest: appmesh.AppManifest{
			AppID:       "trace",
			DisplayName: "Trace PCB Studio",
			Version:     "0.1.0",
			Menus: []appmesh.MenuContribution{
				{
					ID:           "trace.edit_pcb",
					Label:        "Edit PCB in Trace…",
					MenuPath:     "Apps",
					Action:       "open_board",
					AcceptsTypes: []string{"np-board"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("trace Join: %v", err)
	}
	defer func() { _ = trace.Close() }()

	// 3. Aperture sees Trace's menu item and invokes it on fc_primary_01.
	var openedTarget string
	trace.OnAction(func(_ context.Context, inv appmesh.ActionInvocation) (appmesh.ActionResult, error) {
		openedTarget = inv.TargetID
		return appmesh.ActionResult{OK: true, Focused: true}, nil
	})
	menus := lm.ForeignMenus("np-board")
	if len(menus) != 1 || menus[0].ID != "trace.edit_pcb" || !menus[0].Running {
		t.Fatalf("expected live trace menu in Aperture, got %+v", menus)
	}
	res, err := lm.InvokeForeignMenu(ctx, "trace.edit_pcb", "np-board", "fc_primary_01")
	if err != nil || !res.OK || openedTarget != "fc_primary_01" {
		t.Fatalf("InvokeForeignMenu failed: res=%+v err=%v target=%q", res, err, openedTarget)
	}

	// 4. Trace edits fc_primary_01 live -> Aperture receives updated .np-board in real time!
	bp := mechatronics.DefaultFlightControllerBoard()
	bp.ID = "fc_primary_01"
	bp.WidthMM = 78.0
	if _, err := trace.PublishState(ctx, "np-board", bp.ID, bp); err != nil {
		t.Fatalf("trace PublishState: %v", err)
	}

	select {
	case got := <-liveBoardCh:
		if got.WidthMM != 78.0 {
			t.Fatalf("expected live board width 78.0 mm, got %.2f", got.WidthMM)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for live .np-board update in Aperture")
	}
}

func TestApertureLiveMesh_BidirectionalBoardSyncAndDeepLinks(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ap-mesh-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "m.sock")
	regDir := filepath.Join(dir, "apps")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	lm, err := JoinLiveMesh(ctx, LiveMeshOptions{
		SocketPath:        sock,
		RegistryDir:       regDir,
		Version:           "1.0.0",
		DisableAutoLaunch: true,
	})
	if err != nil {
		t.Fatalf("JoinLiveMesh: %v", err)
	}
	defer func() { _ = lm.Close() }()

	apertureActionCh := make(chan appmesh.ActionInvocation, 4)
	lm.SetActionHandler(func(inv appmesh.ActionInvocation) (appmesh.ActionResult, error) {
		apertureActionCh <- inv
		return appmesh.ActionResult{OK: true, Focused: true, Message: "Aperture ran " + inv.Action}, nil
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

	traceActionCh := make(chan appmesh.ActionInvocation, 4)
	trace.OnAction(func(_ context.Context, inv appmesh.ActionInvocation) (appmesh.ActionResult, error) {
		traceActionCh <- inv
		return appmesh.ActionResult{OK: true, Focused: true, Message: "Trace focused " + inv.Action}, nil
	})
	traceBoardCh := make(chan appmesh.StateUpdate, 4)
	trace.OnStateUpdate("np-board", func(upd appmesh.StateUpdate) {
		traceBoardCh <- upd
	})

	// 1. Aperture -> Trace: PublishBoardLive broadcasts .np-board directly into Trace.
	bp := mechatronics.DefaultFlightControllerBoard()
	bp.ID = "fc_aperture_out_01"
	bp.LengthMM = 128.0
	if err := lm.PublishBoardLive(ctx, bp); err != nil {
		t.Fatalf("PublishBoardLive: %v", err)
	}
	select {
	case upd := <-traceBoardCh:
		if upd.EntityID != "fc_aperture_out_01" {
			t.Fatalf("expected trace to receive fc_aperture_out_01, got %q", upd.EntityID)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for Aperture -> Trace .np-board broadcast")
	}

	// 2. Aperture -> Trace: Invoke trace.open_harness and trace.edit_pcb.
	for _, menuID := range []string{"trace.edit_pcb", "trace.open_harness"} {
		res, err := lm.InvokeForeignMenu(ctx, menuID, "np-board", bp.ID)
		if err != nil || !res.OK {
			t.Fatalf("InvokeForeignMenu(%s): res=%+v err=%v", menuID, res, err)
		}
		select {
		case inv := <-traceActionCh:
			if inv.TargetID != bp.ID {
				t.Fatalf("expected target %q for %s, got %q", bp.ID, menuID, inv.TargetID)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %s on Trace", menuID)
		}
	}

	// 3. Trace -> Aperture: Invoke aperture.iron_bird (run_iron_bird) deep-link.
	res, err := trace.InvokeMenu(ctx, "aperture.iron_bird", appmesh.ActionInvocation{
		TargetType: "np-board",
		TargetID:   bp.ID,
	})
	if err != nil || !res.OK {
		t.Fatalf("trace InvokeMenu(aperture.iron_bird): res=%+v err=%v", res, err)
	}
	select {
	case inv := <-apertureActionCh:
		if inv.Action != "run_iron_bird" || inv.TargetID != bp.ID {
			t.Fatalf("unexpected Aperture action invocation: %+v", inv)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for run_iron_bird in Aperture")
	}
}
