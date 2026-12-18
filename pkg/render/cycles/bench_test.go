package cycles_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

var benchCyclesFrameSink int

func readProcMemMB() (rssMB, hwmMB float64) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		mb := float64(ms.Sys) / (1024 * 1024)
		return mb, mb
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
					rssMB = kb / 1024.0
				}
			}
		} else if strings.HasPrefix(line, "VmHWM:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
					hwmMB = kb / 1024.0
				}
			}
		}
	}
	return rssMB, hwmMB
}

func percentileMS(sortedNS []int64, p float64) float64 {
	if len(sortedNS) == 0 {
		return 0
	}
	idx := int(float64(len(sortedNS)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sortedNS) {
		idx = len(sortedNS) - 1
	}
	return float64(sortedNS[idx]) / 1e6
}

func buildCycles1080pScene(tb testing.TB) *scene.Scene {
	tb.Helper()
	bundlePath := filepath.Join("..", "..", "..", "examples", "nara-x1", "nara_x1.aperture")
	if bundle, err := storage.LoadProjectBundleFile(bundlePath); err == nil && bundle.Aircraft != nil {
		m := bundle.Aircraft
		if m.Revision == "" {
			_ = m.Finalize()
		}
		rig := scene.BuildArticulatedAircraftRig(m)
		if rig != nil && rig.Static != nil {
			sc := &scene.Scene{
				Primary:   rig.Static,
				CompNames: rig.CompNames,
			}
			hw := bundle.Hardware
			if hw == nil {
				hw = hardware.DefaultLayoutForModel(m)
			}
			if hw != nil && len(hw.Items) > 0 {
				sc.HardwareParts = scene.BuildHardwareParts(hw, nil)
			}
			return sc
		}
	}
	m, err := refdata.Ref1C172()
	if err != nil {
		tb.Fatalf("Ref1C172 fallback: %v", err)
	}
	rig := scene.BuildArticulatedAircraftRig(m)
	if rig == nil || rig.Static == nil {
		tb.Fatalf("BuildArticulatedAircraftRig returned nil")
	}
	return &scene.Scene{
		Primary:   rig.Static,
		CompNames: rig.CompNames,
	}
}

func benchCycles1080p(b *testing.B, workers int) {
	prev := runtime.GOMAXPROCS(workers)
	defer runtime.GOMAXPROCS(prev)

	ctx := context.Background()
	sc := buildCycles1080pScene(b)
	frameDir := b.TempDir()
	opts := cycles.TurntableOptions{
		Width:        1920,
		Height:       1080,
		FPS:          1,
		DurationSec:  1.0, // 1 frame per op at 1080p
		Samples:      32,
		Preset:       cycles.PresetStudioDark,
		Choreography: cycles.ChoreographyTurntable360,
		DarkTheme:    true,
		PreferCycles: false, // deterministic Blender-independent studio frame path
	}

	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	cpuStart := readCPUTimeSec()
	wallStart := time.Now()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		paths, _, err := cycles.GenerateTurntableFrames(ctx, sc, frameDir, opts)
		if err != nil {
			b.Fatalf("GenerateTurntableFrames(1080p): %v", err)
		}
		benchCyclesFrameSink = len(paths)
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	b.StopTimer()

	wallSec := time.Since(wallStart).Seconds()
	cpuSec := readCPUTimeSec() - cpuStart
	if len(durs) > 0 {
		slices.Sort(durs)
		var sum int64
		for _, d := range durs {
			sum += d
		}
		b.ReportMetric(float64(sum)/float64(len(durs))/1e6, "ms/op")
		b.ReportMetric(percentileMS(durs, 0.50), "p50_ms")
		b.ReportMetric(percentileMS(durs, 0.95), "p95_ms")
		b.ReportMetric(percentileMS(durs, 0.99), "p99_ms")
	}
	if wallSec > 0 && cpuSec > 0 {
		b.ReportMetric(100.0*(cpuSec/wallSec), "cpu_pct")
	}
	if rss, hwm := readProcMemMB(); rss > 0 {
		b.ReportMetric(rss, "rss_mb")
		if hwm > 0 {
			b.ReportMetric(hwm, "hwm_mb")
		}
	}
}

func BenchmarkCycles_1080p_1Core(b *testing.B) {
	benchCycles1080p(b, 1)
}

func BenchmarkCycles_1080p_AllCores(b *testing.B) {
	benchCycles1080p(b, runtime.NumCPU())
}
