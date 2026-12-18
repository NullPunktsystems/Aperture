package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

func loadNaraX1UndoBenchController(tb testing.TB) *Controller {
	tb.Helper()
	naraPath := filepath.Join("..", "..", "..", "examples", "nara-x1", "nara_x1.aperture")
	bundle, err := storage.LoadProjectBundleFile(naraPath)
	if err != nil {
		tb.Fatalf("LoadProjectBundleFile(%s): %v", naraPath, err)
	}
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     true,
	})
	if err != nil {
		tb.Fatalf("NewControllerWithOptions: %v", err)
	}
	if err := ctrl.ApplyProjectBundle(bundle, naraPath, "", 0, false, nil); err != nil {
		tb.Fatalf("ApplyProjectBundle: %v", err)
	}
	tb.Cleanup(func() {
		ctrl.CancelBackgroundRefresh()
		ctrl.CancelAllAsyncWorkers()
		ctrl.clearWave46Stores()
	})
	return ctrl
}

func readUndoBenchRSSMB() float64 {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
					return kb / 1024.0
				}
			}
		}
	}
	return 0
}

func percentileUndoMS(durs []time.Duration, q float64) float64 {
	if len(durs) == 0 {
		return 0
	}
	cp := make([]time.Duration, len(durs))
	copy(cp, durs)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	if len(cp) == 1 {
		return float64(cp[0].Nanoseconds()) / 1e6
	}
	idx := int(math.Ceil(q*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return float64(cp[idx].Nanoseconds()) / 1e6
}

// runUndoRedoBench measures realistic edit + Undo + Redo latency and heap/RSS
// growth across `steps` sequential model/hardware mutations on Nara-X1.
func runUndoRedoBench(b *testing.B, steps int) {
	b.Helper()
	naraPath := filepath.Join("..", "..", "..", "examples", "nara-x1", "nara_x1.aperture")
	bundle, err := storage.LoadProjectBundleFile(naraPath)
	if err != nil {
		b.Fatalf("LoadProjectBundleFile: %v", err)
	}

	stepDurs := make([]time.Duration, 0, b.N*steps*2)
	var sumHeapGrowthMB float64
	var sumRSSMB float64

	b.ReportAllocs()
	b.ResetTimer()
	for iter := 0; iter < b.N; iter++ {
		b.StopTimer()
		ctrl, err := NewControllerWithOptions(nil, ControllerOptions{
			SkipDefaultBuild: true,
			AsyncEvoInit:     true,
		})
		if err != nil {
			b.Fatalf("NewControllerWithOptions: %v", err)
		}
		if err := ctrl.ApplyProjectBundle(bundle, naraPath, "", 0, false, nil); err != nil {
			b.Fatalf("ApplyProjectBundle: %v", err)
		}
		runtime.GC()
		runtime.GC()
		var msBefore runtime.MemStats
		runtime.ReadMemStats(&msBefore)
		b.StartTimer()

		// Apply `steps` realistic edits alternating wing geometry and hardware fuel/mass.
		for s := 0; s < steps; s++ {
			t0 := time.Now()
			if s%3 == 2 {
				frac := 0.20 + 0.005*float64(s%120)
				ctrl.setFuelFractionCoalesced(frac, time.Now().Add(time.Duration(s)*2*time.Second))
			} else {
				delta := 0.005 * float64((s%11)-5)
				cmd := &model.FuncCommand{
					CmdID: fmt.Sprintf("bench_edit_%d_%d", iter, s),
					Desc:  fmt.Sprintf("Adjust wing root chord step %d", s),
					Paths: []string{"geometry.wings[0].sections[0].chord"},
					DoFn: func(m *model.AircraftModel) error {
						if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) > 0 {
							m.Geometry.Wings[0].Sections[0].Chord += delta
						}
						return nil
					},
				}
				if _, _, err := ctrl.Store.Commit(cmd); err != nil {
					b.Fatalf("Store.Commit step %d: %v", s, err)
				}
				ctrl.mu.Lock()
				beforeRev, afterRev := ctrl.advanceRevLocked()
				ctrl.undoStack = append(ctrl.undoStack, editRecord{
					kind:      editKindModel,
					desc:      cmd.Desc,
					beforeRev: beforeRev,
					afterRev:  afterRev,
				})
				ctrl.trimUndoStackLocked()
				ctrl.redoStack = ctrl.redoStack[:0]
				ctrl.mu.Unlock()
			}
			stepDurs = append(stepDurs, time.Since(t0))
		}

		// Measure retained heap after `steps` live undo snapshots are resident.
		b.StopTimer()
		runtime.GC()
		runtime.GC()
		var msAfter runtime.MemStats
		runtime.ReadMemStats(&msAfter)
		if msAfter.HeapAlloc > msBefore.HeapAlloc {
			sumHeapGrowthMB += float64(msAfter.HeapAlloc-msBefore.HeapAlloc) / (1024.0 * 1024.0)
		}
		sumRSSMB += readUndoBenchRSSMB()
		b.StartTimer()

		// Full Undo pass.
		for s := 0; s < steps; s++ {
			t0 := time.Now()
			if err := ctrl.Undo(); err != nil {
				b.Fatalf("Undo step %d: %v", s, err)
			}
			stepDurs = append(stepDurs, time.Since(t0))
		}

		// Full Redo pass.
		for s := 0; s < steps; s++ {
			t0 := time.Now()
			if err := ctrl.Redo(); err != nil {
				b.Fatalf("Redo step %d: %v", s, err)
			}
			stepDurs = append(stepDurs, time.Since(t0))
		}

		b.StopTimer()
		ctrl.CancelBackgroundRefresh()
		ctrl.CancelAllAsyncWorkers()
		ctrl.clearWave46Stores()
		b.StartTimer()
	}
	b.StopTimer()

	n := float64(b.N)
	if n > 0 {
		b.ReportMetric(percentileUndoMS(stepDurs, 0.50), "p50_ms")
		b.ReportMetric(percentileUndoMS(stepDurs, 0.95), "p95_ms")
		b.ReportMetric(percentileUndoMS(stepDurs, 0.99), "p99_ms")
		b.ReportMetric(sumHeapGrowthMB/n, "heap_mb")
		b.ReportMetric(sumRSSMB/n, "rss_mb")
	}
}

func BenchmarkUndoRedo_50Steps_NaraX1(b *testing.B) {
	runUndoRedoBench(b, 50)
}

func BenchmarkUndoRedo_100Steps_NaraX1(b *testing.B) {
	runUndoRedoBench(b, 100)
}
