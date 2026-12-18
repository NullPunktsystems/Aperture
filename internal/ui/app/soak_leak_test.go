package app

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func soakIterationCounts() (switches, undoRedo, themes, panels int) {
	if os.Getenv("APERTURE_SOAK") == "1" {
		return 50, 100, 50, 200
	}
	// Under -race (interactiveApplyBudget == 500ms vs 100ms), scale down so
	// full-repo `go test -race ./...` stays fast while covering every soak path.
	if interactiveApplyBudget > 200*time.Millisecond {
		return 2, 4, 10, 20
	}
	return 50, 100, 50, 200
}

func TestSoakLeakStability(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.Close()

	// Warm caches once across both real reference aircraft before capturing baseline.
	if err := ctrl.LoadReferenceAircraft("ref4_hale"); err != nil {
		t.Fatalf("warmup ref4_hale: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("ref2_b747"); err != nil {
		t.Fatalf("warmup ref2_b747: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	time.Sleep(25 * time.Millisecond)
	runtime.GC()
	debug.FreeOSMemory()

	var msBefore runtime.MemStats
	runtime.ReadMemStats(&msBefore)
	rssBefore, _ := readProcStatusMB()
	goroBefore := runtime.NumGoroutine()

	switches, undoRedo, themes, panels := soakIterationCounts()

	// 1. Project switches (2m-UAV / ref4_hale <-> Nara-X1 / ref2_b747).
	for i := 0; i < switches; i++ {
		refID := "ref4_hale"
		if i%2 == 1 {
			refID = "ref2_b747"
		}
		if err := ctrl.LoadReferenceAircraft(refID); err != nil {
			t.Fatalf("project switch %d (%s): %v", i, refID, err)
		}
	}

	// 2. Undo/Redo cycles on real AircraftModel edits.
	for i := 0; i < undoRedo; i++ {
		oldName := ""
		newName := fmt.Sprintf("SoakIter-%03d", i)
		cmd := &model.FuncCommand{
			Desc: "soak rename",
			DoFn: func(m *model.AircraftModel) error {
				oldName = m.Meta.Name
				m.Meta.Name = newName
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				m.Meta.Name = oldName
				return nil
			},
		}
		if err := ctrl.CommitEdit(cmd); err != nil {
			t.Fatalf("CommitEdit %d: %v", i, err)
		}
		if err := ctrl.Undo(); err != nil {
			t.Fatalf("Undo %d: %v", i, err)
		}
		if err := ctrl.Redo(); err != nil {
			t.Fatalf("Redo %d: %v", i, err)
		}
	}

	// 3. Light/Dark theme & shading toggles + camera/livery dirty notifications.
	for i := 0; i < themes; i++ {
		ctrl.mu.Lock()
		ctrl.ViewportShading = (ctrl.ViewportShading + 1) % 4
		ctrl.mu.Unlock()
		ctrl.MarkDirty(DirtyLayout | DirtySceneGeom)
		ctrl.ConsumeDirty()
	}

	// 4. Panel open/close cycles.
	for i := 0; i < panels; i++ {
		open := (i % 2) == 0
		ctrl.mu.Lock()
		ctrl.ShowLeftDock = open
		ctrl.ShowRightDock = !open
		ctrl.ShowBottomDock = open
		ctrl.ShowLoopEditor = !open
		ctrl.mu.Unlock()
		ctrl.ToggleCmdPalette()
		ctrl.ToggleIntentBar()
	}

	// Return to ref2_b747 (same state as baseline), cancel async work, and collect garbage.
	if err := ctrl.LoadReferenceAircraft("ref2_b747"); err != nil {
		t.Fatalf("final LoadReferenceAircraft: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	ctrl.CloseIntentBridge()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()
	debug.FreeOSMemory()

	var msAfter runtime.MemStats
	runtime.ReadMemStats(&msAfter)
	rssAfter, hwmAfter := readProcStatusMB()
	goroAfter := runtime.NumGoroutine()

	heapBeforeMB := float64(msBefore.HeapAlloc) / (1024 * 1024)
	heapAfterMB := float64(msAfter.HeapAlloc) / (1024 * 1024)
	heapDeltaMB := heapAfterMB - heapBeforeMB
	rssDeltaMB := rssAfter - rssBefore
	goroDelta := goroAfter - goroBefore

	metrics := map[string]any{
		"heap_before_mb": heapBeforeMB,
		"heap_after_mb":  heapAfterMB,
		"heap_delta_mb":  heapDeltaMB,
		"rss_before_mb":  rssBefore,
		"rss_after_mb":   rssAfter,
		"rss_delta_mb":   rssDeltaMB,
		"hwm_mb":         hwmAfter,
		"goro_before":    goroBefore,
		"goro_after":     goroAfter,
		"goro_delta":     goroDelta,
	}
	rawJSON, _ := json.Marshal(metrics)
	t.Logf("SOAK_METRICS: %s", string(rawJSON))

	if goroDelta > 4 {
		t.Fatalf("goroutine leak detected: before=%d after=%d (delta=+%d)", goroBefore, goroAfter, goroDelta)
	}
	if heapDeltaMB > 32.0 {
		t.Fatalf("heap retention leak detected: before=%.2f MB after=%.2f MB (delta=+%.2f MB)", heapBeforeMB, heapAfterMB, heapDeltaMB)
	}
}
