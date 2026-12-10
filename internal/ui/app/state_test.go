package app_test

import (
	"sync"
	"testing"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/pkg/model"
)

func TestTelemetryRingSPSCConcurrent(t *testing.T) {
	ring := app.NewTelemetryRing(1024)
	const total = 5000
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			f := app.TelemetryFrame{TimeSec: float64(i) * 0.0025, Nz: 1.0 + float64(i%5)}
			for !ring.Push(f) {
				// spin until consumer drains
			}
		}
	}()

	got := 0
	for got < total {
		if f, ok := ring.Pop(); ok {
			if f.TimeSec != float64(got)*0.0025 {
				t.Fatalf("out of order frame %d: got t=%v", got, f.TimeSec)
			}
			got++
		}
	}
	wg.Wait()
}

func TestControllerProposalUndoAndDirtyZeroIdle(t *testing.T) {
	invalidations := 0
	ctrl, err := app.NewController(func() { invalidations++ })
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	_ = ctrl.ConsumeDirty()
	if ctrl.ConsumeDirty() != app.DirtyNone {
		t.Fatalf("expected DirtyNone when idle")
	}

	baseRev := ctrl.Store.Snapshot().Revision
	oldSpan := ctrl.Store.Snapshot().Ref.BRef
	cmd := &model.FuncCommand{
		CmdID:  "ai-wing-span",
		Desc:   "Increase wingspan by 0.8m",
		Paths:  []string{"ref.b_ref"},
		DoFn:   func(m *model.AircraftModel) error { m.Ref.BRef = oldSpan + 0.8; return nil },
		UndoFn: func(m *model.AircraftModel) error { m.Ref.BRef = oldSpan; return nil },
	}
	prop, err := ctrl.ProposeDiff("p1", "Improve L/D", "+4% L/D", cmd)
	if err != nil || prop.Status != app.ProposalPending {
		t.Fatalf("expected pending proposal, got %+v err=%v", prop, err)
	}
	if ctrl.Scene().Ghost == nil {
		t.Fatalf("expected 3D Ghost mesh while proposal is pending")
	}
	if err := ctrl.DecideProposal("p1", true); err != nil {
		t.Fatalf("DecideProposal accept failed: %v", err)
	}
	if ctrl.Store.Snapshot().Revision == baseRev {
		t.Fatalf("expected new revision after accepting proposal")
	}
	if _, err := ctrl.Store.Undo(); err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	if ctrl.Store.Snapshot().Revision != baseRev {
		t.Fatalf("expected Undo to restore base revision %s, got %s", baseRev, ctrl.Store.Snapshot().Revision)
	}
}
