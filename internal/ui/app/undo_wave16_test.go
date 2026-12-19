package app

import (
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestUndoAnyRedoAnyConcurrencyAndB5StateLeakFix(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     true,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	t.Cleanup(func() {
		ctrl.CancelBackgroundRefresh()
		ctrl.CancelAllAsyncWorkers()
	})

	// 1. Verify b5State.edits does not leak when redoStack is truncated by a new edit.
	for i := 0; i < 8; i++ {
		ctrl.ApplyLiveryWithUndo("paint", func(l *livery.LiverySpec) {
			l.Name = "scheme"
		})
	}
	for i := 0; i < 8; i++ {
		if err := ctrl.UndoAny(); err != nil {
			t.Fatalf("UndoAny step %d: %v", i, err)
		}
	}
	// Pushing a new edit clears redoStack and must purge all 8 discarded b5 entries.
	ctrl.ApplyLiveryWithUndo("new-branch", func(l *livery.LiverySpec) {
		l.Name = "fresh"
	})
	st := ctrl.ensureB5State()
	st.mu.RLock()
	editsLen := len(st.edits)
	st.mu.RUnlock()
	if editsLen != 1 {
		t.Fatalf("b5State.edits leaked discarded redo entries: got %d, want 1", editsLen)
	}

	// 2. Verify atomic batch hide & suppress push 1 undo step and restore all items on 1 UndoAny.
	targets := []BatchFeatureTarget{
		{Key: "fus:0", Label: "Fuselage"},
		{Key: "wing:0", Label: "Wing"},
		{Key: "hw:bat", Label: "Battery"},
	}
	depthBefore := ctrl.UndoDepth()
	if changed := ctrl.SetBatchFeatureHiddenWithUndo(targets, true); changed != 3 {
		t.Fatalf("SetBatchFeatureHiddenWithUndo changed=%d, want 3", changed)
	}
	if ctrl.UndoDepth() != depthBefore+1 {
		t.Fatalf("batch hide pushed %d undo steps, want 1", ctrl.UndoDepth()-depthBefore)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny batch hide: %v", err)
	}
	for _, tg := range targets {
		if ctrl.IsFeatureHidden(tg.Key) {
			t.Fatalf("expected %s to be visible after single UndoAny", tg.Key)
		}
	}

	// 3. Concurrent UndoAny/RedoAny + edits under -race must never race or panic.
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			ctrl.ToggleFeatureHiddenWithUndo("fus:0", "Fuselage")
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = ctrl.UndoAny()
			_ = ctrl.RedoAny()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			cmd := &model.FuncCommand{
				CmdID: "race-noop",
				Desc:  "race noop",
				DoFn:  func(m *model.AircraftModel) error { return nil },
				UndoFn: func(m *model.AircraftModel) error {
					return nil
				},
			}
			_ = ctrl.CommitEditInteractive(cmd)
		}
	}()
	wg.Wait()
}
