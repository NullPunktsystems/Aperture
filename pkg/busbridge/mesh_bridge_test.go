package busbridge

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ingeniumware/gongjang-core/pkg/appmesh"
	"github.com/Ingeniumware/gongjang-core/pkg/mechatronics"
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
