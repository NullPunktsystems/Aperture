package app_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

func TestControllerApplySyncedBoardUpdatesStandoffsMassAndHardware(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}

	initSnap := ctrl.SyncedBoardSnapshot()
	if initSnap.Mounted.Board.ID == "" || len(initSnap.Standoffs) == 0 {
		t.Fatalf("expected default mounted board with standoffs, got %+v", initSnap)
	}

	bp := mechatronics.DefaultFlightControllerBoard()
	bp.ID = "fc_trace_rev4"
	bp.Name = "Trace H7 Dual-Bus Flight Controller"
	bp.Revision = "4.2"
	bp.LengthMM = 132.0
	bp.WidthMM = 88.0
	bp.MassG = 260.0
	if err := ctrl.ApplySyncedBoard(bp, "trace-live"); err != nil {
		t.Fatalf("ApplySyncedBoard: %v", err)
	}

	got := ctrl.SyncedBoardSnapshot()
	if got.Mounted.Board.ID != "fc_trace_rev4" {
		t.Fatalf("expected board ID fc_trace_rev4, got %q", got.Mounted.Board.ID)
	}
	if got.Mounted.Board.LengthMM != 132.0 || got.Mounted.Board.WidthMM != 88.0 {
		t.Fatalf("unexpected board dims: %.1fx%.1f", got.Mounted.Board.LengthMM, got.Mounted.Board.WidthMM)
	}
	if len(got.Standoffs) != len(bp.MountingHoles) {
		t.Fatalf("expected %d M3 standoffs, got %d", len(bp.MountingHoles), len(got.Standoffs))
	}
	if got.TotalMassG < 260.0 {
		t.Fatalf("expected total mass >= 260g (board + standoffs), got %.2f", got.TotalMassG)
	}
	if !strings.Contains(got.Summary, "fc_trace_rev4") {
		t.Fatalf("expected summary to include board ID, got %q", got.Summary)
	}

	_, hw := ctrl.ModelAndHardwareSnapshot()
	found := false
	for _, it := range hw.Items {
		if it.ID == "np_board_fc" {
			found = true
			if math.Abs(it.LengthM-0.132) > 1e-6 || math.Abs(it.WidthM-0.088) > 1e-6 {
				t.Fatalf("hardware item dims mismatch: %.4fx%.4f m", it.LengthM, it.WidthM)
			}
			if it.DryMassKg < 0.26 {
				t.Fatalf("expected hardware dry mass >= 0.26 kg, got %.4f", it.DryMassKg)
			}
		}
	}
	if !found {
		t.Fatalf("expected np_board_fc item in LiveHardware")
	}

	// Verify concurrent reads/writes under -race.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			b := bp
			b.WidthMM = 88.0 + float64(idx)
			_ = ctrl.ApplySyncedBoard(b, "trace-live")
			_ = ctrl.SyncedBoardSnapshot()
		}(i)
	}
	wg.Wait()
}

func TestLoadBoardPackageFileValidation(t *testing.T) {
	dir := t.TempDir()
	valid := mechatronics.DefaultFlightControllerBoard()
	valid.ID = "fc_imported_01"
	valid.MassG = 195.0
	raw, err := json.Marshal(valid)
	if err != nil {
		t.Fatalf("marshal valid board: %v", err)
	}
	validPath := filepath.Join(dir, "fc_imported_01.np-board")
	if err := os.WriteFile(validPath, raw, 0o600); err != nil {
		t.Fatalf("write valid board: %v", err)
	}
	loaded, err := app.LoadBoardPackageFile(validPath)
	if err != nil || loaded.ID != "fc_imported_01" {
		t.Fatalf("LoadBoardPackageFile valid failed: bp=%+v err=%v", loaded, err)
	}

	// Reject non-positive dimensions and negative mass.
	bad := valid
	bad.LengthMM = -10.0
	if err := app.ValidateBoardPackage(&bad); err == nil {
		t.Fatalf("expected ValidateBoardPackage to reject negative length_mm")
	}

	nanBoard := valid
	nanBoard.MassG = math.NaN()
	if err := app.ValidateBoardPackage(&nanBoard); err == nil {
		t.Fatalf("expected ValidateBoardPackage to reject NaN mass_g")
	}
}

func TestRequestIronBirdFocusAndRun(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	ctrl.RequestIronBirdFocusAndRun()
	if ctrl.GetActiveDocTab() != 5 {
		t.Fatalf("expected ActiveDocTab=5 (Fly/Iron-Bird), got %d", ctrl.GetActiveDocTab())
	}
	if p := ctrl.ConsumePendingFocusPanel(); p != "ironbird_studio" {
		t.Fatalf("expected pending focus panel ironbird_studio, got %q", p)
	}
	if !ctrl.ConsumePendingIronBirdRun() {
		t.Fatalf("expected pending Iron-Bird run flag to be true")
	}
	if ctrl.ConsumePendingIronBirdRun() {
		t.Fatalf("expected pending Iron-Bird run flag to clear after consume")
	}
}
