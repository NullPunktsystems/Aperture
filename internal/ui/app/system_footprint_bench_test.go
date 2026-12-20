package app

import (
	"context"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func readProcStatusMB() (rssMB, hwmMB float64) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, 0
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			if fields := strings.Fields(line); len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
					rssMB = kb / 1024.0
				}
			}
		} else if strings.HasPrefix(line, "VmHWM:") {
			if fields := strings.Fields(line); len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
					hwmMB = kb / 1024.0
				}
			}
		}
	}
	return rssMB, hwmMB
}

func percentileFloat64(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func setupIdleController(tb testing.TB, mode string, invalidates *atomic.Int64) *Controller {
	tb.Helper()
	onInv := func() {
		if invalidates != nil {
			invalidates.Add(1)
		}
	}
	var (
		ctrl *Controller
		err  error
	)
	switch mode {
	case "StartScreen":
		ctrl, err = NewControllerWithOptions(onInv, ControllerOptions{SkipDefaultBuild: true})
		if err != nil {
			tb.Fatalf("NewControllerWithOptions: %v", err)
		}
		ctrl.SetStartScreenOpen(true)
	case "BlankScene":
		ctrl, err = NewControllerWithOptions(onInv, ControllerOptions{SkipDefaultBuild: true})
		if err != nil {
			tb.Fatalf("NewControllerWithOptions: %v", err)
		}
		if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
			tb.Fatalf("LoadReferenceAircraft(blank): %v", err)
		}
	case "2m-UAV":
		ctrl, err = NewControllerWithOptions(onInv, ControllerOptions{SkipDefaultBuild: true})
		if err != nil {
			tb.Fatalf("NewControllerWithOptions: %v", err)
		}
		if err := ctrl.LoadReferenceAircraft("ref4_hale"); err != nil {
			tb.Fatalf("LoadReferenceAircraft(ref4_hale): %v", err)
		}
	case "Nara-X1":
		ctrl, err = NewControllerWithOptions(onInv, ControllerOptions{SkipDefaultBuild: true})
		if err != nil {
			tb.Fatalf("NewControllerWithOptions: %v", err)
		}
		if err := ctrl.LoadReferenceAircraft("ref2_b747"); err != nil {
			tb.Fatalf("LoadReferenceAircraft(ref2_b747): %v", err)
		}
	case "Nara-X1_PanelsOpen":
		ctrl, err = NewControllerWithOptions(onInv, ControllerOptions{SkipDefaultBuild: true})
		if err != nil {
			tb.Fatalf("NewControllerWithOptions: %v", err)
		}
		if err := ctrl.LoadReferenceAircraft("ref2_b747"); err != nil {
			tb.Fatalf("LoadReferenceAircraft(ref2_b747): %v", err)
		}
		ctrl.mu.Lock()
		ctrl.ShowLeftDock = true
		ctrl.ShowRightDock = true
		ctrl.ShowBottomDock = true
		ctrl.ShowLoopEditor = true
		ctrl.mu.Unlock()
	default:
		tb.Fatalf("unknown idle mode %q", mode)
	}
	ctrl.CancelBackgroundRefresh()
	ctrl.ConsumeDirty()
	if invalidates != nil {
		invalidates.Store(0)
	}
	return ctrl
}

func benchIdleCPU(b *testing.B, mode string) {
	var inv atomic.Int64
	ctrl := setupIdleController(b, mode, &inv)
	defer ctrl.Close()

	const window = 200 * time.Millisecond
	cpuBefore := processCPUTimeSec()
	wallBefore := time.Now()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		time.Sleep(window)
	}
	b.StopTimer()
	wallSec := time.Since(wallBefore).Seconds()
	cpuAfter := processCPUTimeSec()
	cpuPct := 0.0
	if wallSec > 0 && cpuAfter >= cpuBefore {
		cpuPct = ((cpuAfter - cpuBefore) / wallSec) * 100.0
	}
	rssMB, _ := readProcStatusMB()
	b.ReportMetric(cpuPct, "cpu_pct")
	b.ReportMetric(float64(runtime.NumGoroutine()), "goroutines")
	if rssMB > 0 {
		b.ReportMetric(rssMB, "rss_mb")
	}
	if wakeups := inv.Load(); wakeups != 0 {
		b.Fatalf("%s: expected 0 idle invalidation wakeups, got %d", mode, wakeups)
	}
}

func BenchmarkIdleCPU_StartScreen(b *testing.B)        { benchIdleCPU(b, "StartScreen") }
func BenchmarkIdleCPU_2mUAV(b *testing.B)              { benchIdleCPU(b, "2m-UAV") }
func BenchmarkIdleCPU_NaraX1_PanelsOpen(b *testing.B)  { benchIdleCPU(b, "Nara-X1_PanelsOpen") }

func TestIdleCPUZeroWakeup(t *testing.T) {
	dur := 1 * time.Second
	if os.Getenv("APERTURE_IDLE_FULL") == "1" {
		dur = 60 * time.Second
	} else if !testing.Short() && os.Getenv("APERTURE_IDLE_CI") == "1" {
		dur = 10 * time.Second
	}
	modes := []string{"StartScreen", "2m-UAV", "Nara-X1_PanelsOpen"}
	perMode := dur / time.Duration(len(modes))
	if perMode < 250*time.Millisecond {
		perMode = 250 * time.Millisecond
	}
	for _, mode := range modes {
		var inv atomic.Int64
		ctrl := setupIdleController(t, mode, &inv)
		// Flush GC and background heap scavenging from prior tests in the same binary before sampling idle CPU.
		runtime.GC()
		debug.FreeOSMemory()
		time.Sleep(50 * time.Millisecond)
		cpuBefore := processCPUTimeSec()
		wallBefore := time.Now()
		time.Sleep(perMode)
		wallSec := time.Since(wallBefore).Seconds()
		cpuAfter := processCPUTimeSec()
		ctrl.Close()

		cpuPct := 0.0
		if wallSec > 0 && cpuAfter >= cpuBefore {
			cpuPct = ((cpuAfter - cpuBefore) / wallSec) * 100.0
		}
		wakeups := inv.Load()
		rssMB, _ := readProcStatusMB()
		t.Logf("idle[%s] window=%.2fs cpu_pct=%.3f%% wakeups=%d goroutines=%d rss_mb=%.1f",
			mode, wallSec, cpuPct, wakeups, runtime.NumGoroutine(), rssMB)
		if wakeups != 0 {
			t.Fatalf("idle[%s]: detected %d stray invalidation wakeups", mode, wakeups)
		}
		maxCPU := 5.0
		if interactiveApplyBudget > 200*time.Millisecond {
			maxCPU = 15.0
		}
		if cpuPct > maxCPU {
			t.Fatalf("idle[%s]: CPU %.2f%% exceeded idle ceiling (%.1f%%)", mode, cpuPct, maxCPU)
		}
	}
}

func benchRSSFootprintMode(b *testing.B, mode string) {
	ctrl := setupIdleController(b, mode, nil)
	defer ctrl.Close()

	runtime.GC()
	debug.FreeOSMemory()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	rssMB, hwmMB := readProcStatusMB()
	heapMB := float64(ms.HeapInuse) / (1024 * 1024)
	sysMB := float64(ms.Sys) / (1024 * 1024)
	goros := float64(runtime.NumGoroutine())

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ctrl.SceneVersion()
	}
	b.StopTimer()
	if rssMB > 0 {
		b.ReportMetric(rssMB, "rss_mb")
	}
	if hwmMB > 0 {
		b.ReportMetric(hwmMB, "hwm_mb")
	}
	b.ReportMetric(heapMB, "heap_mb")
	b.ReportMetric(sysMB, "sys_mb")
	b.ReportMetric(goros, "goroutines")
}

func BenchmarkRSSFootprint(b *testing.B) {
	b.Run("StartScreen", func(b *testing.B) { benchRSSFootprintMode(b, "StartScreen") })
	b.Run("BlankScene", func(b *testing.B) { benchRSSFootprintMode(b, "BlankScene") })
	b.Run("2m-UAV", func(b *testing.B) { benchRSSFootprintMode(b, "2m-UAV") })
	b.Run("Nara-X1", func(b *testing.B) { benchRSSFootprintMode(b, "Nara-X1") })
}

func collectGCPausesMS(before, after *runtime.MemStats) (p95MS, p99MS float64) {
	if after.NumGC <= before.NumGC {
		return 0, 0
	}
	n := int(after.NumGC - before.NumGC)
	if n > len(after.PauseNs) {
		n = len(after.PauseNs)
	}
	pauses := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		idx := (after.NumGC - 1 - uint32(i)) % uint32(len(after.PauseNs))
		pauses = append(pauses, float64(after.PauseNs[idx])/1e6)
	}
	slices.Sort(pauses)
	return percentileFloat64(pauses, 0.95), percentileFloat64(pauses, 0.99)
}

func BenchmarkGCPause_Orbit(b *testing.B) {
	ctrl := setupIdleController(b, "Nara-X1", nil)
	defer ctrl.Close()

	runtime.GC()
	var msBefore, msAfter runtime.MemStats
	runtime.ReadMemStats(&msBefore)

	baseYaw := ctrl.Camera.YawRad
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctrl.Camera.YawRad = baseYaw + float64(i)*0.015
		_ = ctrl.Camera.ViewProj(16.0 / 9.0)
		_ = ctrl.Camera.Eye()
		_ = ctrl.Scene()
	}
	b.StopTimer()
	runtime.ReadMemStats(&msAfter)
	p95, p99 := collectGCPausesMS(&msBefore, &msAfter)
	rssMB, _ := readProcStatusMB()
	b.ReportMetric(p95, "gc_p95_ms")
	b.ReportMetric(p99, "gc_p99_ms")
	b.ReportMetric(float64(msAfter.HeapInuse)/(1024*1024), "heap_mb")
	if rssMB > 0 {
		b.ReportMetric(rssMB, "rss_mb")
	}
}

func BenchmarkGCPause_SliderDrag(b *testing.B) {
	ctrl := setupIdleController(b, "2m-UAV", nil)
	defer ctrl.Close()

	runtime.GC()
	var msBefore, msAfter runtime.MemStats
	runtime.ReadMemStats(&msBefore)

	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctrl.mu.Lock()
		ctrl.AeroMach = 0.25 + float64(i%20)*0.02
		ctrl.physicsGen.Add(1)
		ctrl.mu.Unlock()
		if i%8 == 0 {
			ctrl.RefreshLivePhysics(ctx)
		} else {
			ctrl.ScheduleBackgroundRefresh(50 * time.Millisecond)
		}
	}
	b.StopTimer()
	ctrl.CancelBackgroundRefresh()
	runtime.ReadMemStats(&msAfter)
	p95, p99 := collectGCPausesMS(&msBefore, &msAfter)
	rssMB, _ := readProcStatusMB()
	b.ReportMetric(p95, "gc_p95_ms")
	b.ReportMetric(p99, "gc_p99_ms")
	b.ReportMetric(float64(msAfter.HeapInuse)/(1024*1024), "heap_mb")
	if rssMB > 0 {
		b.ReportMetric(rssMB, "rss_mb")
	}
}
