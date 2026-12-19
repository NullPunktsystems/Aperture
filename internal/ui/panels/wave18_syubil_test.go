package panels

import (
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestWave18SyubilClampPanelFloatNaN(t *testing.T) {
	if got := clampPanelFloat(math.NaN(), -5.0, 10.0); got != -5.0 {
		t.Fatalf("clampPanelFloat(NaN) = %v, want -5.0", got)
	}
}

func TestWave18SyubilReorderPropulsionNoAliasing(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()
	if err := ctrl.CommitEditInteractive(&model.FuncCommand{
		CmdID: "seed-prop",
		Desc:  "Seed 3 propulsion units",
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			m.Propulsion = []model.PropulsionSpec{
				{ID: "p0", Name: "Eng0"},
				{ID: "p1", Name: "Eng1"},
				{ID: "p2", Name: "Eng2"},
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Propulsion = nil
			return nil
		},
	}); err != nil {
		t.Fatalf("seed propulsion: %v", err)
	}

	if !ReorderPropulsionUnit(ctrl, 0, 2) {
		t.Fatal("expected ReorderPropulsionUnit(0, 2) to succeed")
	}
	snap := ctrl.Store.Snapshot()
	if len(snap.Propulsion) != 3 || snap.Propulsion[0].ID != "p1" || snap.Propulsion[1].ID != "p2" || snap.Propulsion[2].ID != "p0" {
		t.Fatalf("unexpected reordered propulsion: %+v", snap.Propulsion)
	}
	// Undo and redo to ensure backing arrays were not corrupted by subslice aliasing.
	if _, err := ctrl.Store.Undo(); err != nil {
		t.Fatalf("undo failed: %v", err)
	}
	snapUndo := ctrl.Store.Snapshot()
	if snapUndo.Propulsion[0].ID != "p0" || snapUndo.Propulsion[1].ID != "p1" || snapUndo.Propulsion[2].ID != "p2" {
		t.Fatalf("unexpected propulsion after undo: %+v", snapUndo.Propulsion)
	}
	if _, err := ctrl.Store.Redo(); err != nil {
		t.Fatalf("redo failed: %v", err)
	}
	snapRedo := ctrl.Store.Snapshot()
	if snapRedo.Propulsion[0].ID != "p1" || snapRedo.Propulsion[1].ID != "p2" || snapRedo.Propulsion[2].ID != "p0" {
		t.Fatalf("unexpected propulsion after redo: %+v", snapRedo.Propulsion)
	}
}

func TestWave18SyubilWaitIdleTimer(t *testing.T) {
	tab := &AeroStructW8SubTab{}
	if !tab.WaitIdle(0) {
		t.Fatal("expected idle tab to return true immediately")
	}
	ch := make(chan struct{})
	tab.mu.Lock()
	tab.coupledComputing = true
	tab.coupledDone = ch
	tab.mu.Unlock()

	if tab.WaitIdle(5 * time.Millisecond) {
		t.Fatal("expected timeout while busy")
	}
	go func() {
		time.Sleep(2 * time.Millisecond)
		tab.mu.Lock()
		tab.coupledComputing = false
		close(ch)
		tab.mu.Unlock()
	}()
	if !tab.WaitIdle(200 * time.Millisecond) {
		t.Fatal("expected WaitIdle to succeed once job completes")
	}
}
