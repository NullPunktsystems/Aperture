package app

import (
	"image/color"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBlueprintAsyncDrawListNonBlockingCacheAndCancel(t *testing.T) {
	var invalidations atomic.Int64
	ctrl, err := NewController(func() {
		invalidations.Add(1)
	})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	bp := ctrl.BlueprintSnapshot()
	if len(bp.Sheets) < 2 {
		t.Fatalf("expected >=2 blueprint sheets, got %d", len(bp.Sheets))
	}

	// 1. Sheet selection + draw-list request must return immediately (<16ms) on UI thread.
	rev := ctrl.BlueprintModelRevision()
	start := time.Now()
	ctrl.SelectBlueprintSheet(1)
	key1 := BlueprintDrawKey{
		ModelRev:   rev,
		SheetID:    bp.Sheets[1].SheetID,
		WidthPx:    960,
		HeightPx:   640,
		DarkTheme:  true,
		LayerMask:  BlueprintLayerAll,
		ScaleMilli: 1000,
	}
	dl, pending := ctrl.RequestBlueprintDrawList(key1, bp.Sheets[1], 1.0, color.NRGBA{R: 0xF2, G: 0xF4, B: 0xF7, A: 0xFF})
	elapsed := time.Since(start)
	if elapsed > 16*time.Millisecond {
		t.Fatalf("sheet selection + async request took %v, want <16ms", elapsed)
	}
	if !pending && dl == nil {
		t.Fatalf("expected either cached draw-list or pending async build")
	}

	// Wait for background build to populate cache and trigger invalidation.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		dl, pending = ctrl.RequestBlueprintDrawList(key1, bp.Sheets[1], 1.0, color.NRGBA{R: 0xF2, G: 0xF4, B: 0xF7, A: 0xFF})
		if dl != nil && !pending {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if dl == nil || pending {
		t.Fatalf("timed out waiting for async blueprint draw-list cache hit (dl=%v pending=%v)", dl != nil, pending)
	}
	if len(dl.Layers) == 0 {
		t.Fatalf("compiled draw-list has zero layers")
	}
	if invalidations.Load() == 0 {
		t.Fatalf("expected invalidation callback after async sheet compile")
	}

	// 2. Rapid re-clicks across all sheets cancel stale jobs cleanly with zero races.
	rapidStart := time.Now()
	for round := 0; round < 3; round++ {
		for i, sh := range bp.Sheets {
			if sh == nil {
				continue
			}
			ctrl.SelectBlueprintSheet(i)
			k := BlueprintDrawKey{
				ModelRev:   rev,
				SheetID:    sh.SheetID,
				WidthPx:    960 + round*10,
				HeightPx:   640,
				DarkTheme:  round%2 == 0,
				LayerMask:  BlueprintLayerAll,
				ScaleMilli: 1000,
			}
			_, _ = ctrl.RequestBlueprintDrawList(k, sh, 1.0, color.NRGBA{R: 0xF2, G: 0xF4, B: 0xF7, A: 0xFF})
		}
	}
	if dur := time.Since(rapidStart); dur > 50*time.Millisecond {
		t.Fatalf("rapid sheet switching took %v, expected non-blocking dispatch", dur)
	}

	// Wait for final requested sheet to settle cleanly.
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !ctrl.BlueprintAsyncState().SheetRendering {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if ctrl.BlueprintDrawListCacheLen() == 0 {
		t.Fatalf("expected cached blueprint draw-lists > 0")
	}
}

func TestBlueprintAsyncExportAndDFMNonBlocking(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	bp := ctrl.BlueprintSnapshot()
	if len(bp.Sheets) == 0 {
		t.Fatalf("expected at least 1 blueprint sheet")
	}

	// Async SVG export must return immediately (<16ms) and set inline status.
	t0 := time.Now()
	ctrl.StartExportSheetSVGAsync(bp.Sheets[0])
	if dur := time.Since(t0); dur > 16*time.Millisecond {
		t.Fatalf("StartExportSheetSVGAsync blocked for %v", dur)
	}
	st := ctrl.BlueprintAsyncState()
	if !st.ExportRunning && !strings.Contains(st.ExportStatus, "Exported") {
		t.Fatalf("expected ExportRunning or completed Exported status, got %+v", st)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st = ctrl.BlueprintAsyncState()
		if !st.ExportRunning {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.ExportRunning {
		t.Fatalf("timed out waiting for async SVG export")
	}
	if !strings.Contains(st.ExportStatus, "Exported") {
		t.Fatalf("unexpected SVG export status: %q", st.ExportStatus)
	}

	// Async TDP export must return immediately (<16ms) and complete cleanly.
	t0 = time.Now()
	ctrl.StartExportFormatAsync("tdp_zip")
	if dur := time.Since(t0); dur > 16*time.Millisecond {
		t.Fatalf("StartExportFormatAsync blocked for %v", dur)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st = ctrl.BlueprintAsyncState()
		if !st.ExportRunning {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.ExportRunning || !strings.Contains(st.ExportStatus, "Exported") {
		t.Fatalf("unexpected async TDP export state: %+v", st)
	}

	// Async DFM auto-repair must return immediately (<16ms) and complete cleanly.
	t0 = time.Now()
	ctrl.StartAutoRepairDFMAsync()
	if dur := time.Since(t0); dur > 16*time.Millisecond {
		t.Fatalf("StartAutoRepairDFMAsync blocked for %v", dur)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st = ctrl.BlueprintAsyncState()
		if !st.DFMRunning {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if st.DFMRunning || !strings.Contains(st.DFMStatus, "complete") {
		t.Fatalf("unexpected async DFM repair state: %+v", st)
	}
}
