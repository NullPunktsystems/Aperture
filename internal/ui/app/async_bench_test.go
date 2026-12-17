package app

import (
	"runtime"
	"testing"
	"time"
)

func BenchmarkAsyncCoalesceRapidSliderDrag(b *testing.B) {
	ctrl, err := NewController(nil)
	if err != nil {
		b.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// Warm up runner once before measuring.
	ctrl.CancelBackgroundRefresh()
	baseGoroutines := runtime.NumGoroutine()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Simulate a 32-event rapid slider drag burst: each event supersedes the previous
		// pending debounce timer before any background physics job starts.
		for step := 0; step < 32; step++ {
			ctrl.mu.Lock()
			ctrl.AeroMach = 0.20 + 0.01*float64(step)
			ctrl.physicsGen.Add(1)
			ctrl.mu.Unlock()
			ctrl.ScheduleBackgroundRefresh(25 * time.Millisecond)
		}
		ctrl.CancelBackgroundRefresh()
	}
	b.StopTimer()

	// Ensure no goroutine buildup after burst cancellation.
	runtime.Gosched()
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > baseGoroutines+16 {
		b.Fatalf("goroutine leak suspected: before=%d after=%d", baseGoroutines, afterGoroutines)
	}
}
