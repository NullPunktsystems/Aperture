package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func percentileDurationMS(durs []time.Duration, q float64) float64 {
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

// BenchmarkColdStart_OSProcess measures genuine OS subprocess cold start of the
// compiled aperture binary: ELF exec -> process hardening -> controller + Nara-X1
// scene load -> Vulkan device + SPIR-V shaders -> aero_v0.2-b.json.gz load -> 1st frame.
func BenchmarkColdStart_OSProcess(b *testing.B) {
	naraPath, err := filepath.Abs(filepath.Join("..", "..", "examples", "nara-x1", "nara_x1.aperture"))
	if err != nil {
		b.Fatalf("resolve nara_x1.aperture: %v", err)
	}
	if _, err := os.Stat(naraPath); err != nil {
		b.Fatalf("stat %s: %v", naraPath, err)
	}

	binPath := filepath.Join(b.TempDir(), "aperture-bench")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		b.Fatalf("go build cmd/aperture: %v\n%s", err, string(out))
	}

	// Single warmup run to verify binary and warm OS page cache consistently.
	warmCmd := exec.Command(binPath, "-bench-first-frame", "-open", naraPath)
	warmOut, err := warmCmd.Output()
	if err != nil {
		b.Fatalf("warmup -bench-first-frame failed: %v", err)
	}
	var warmRep benchColdStartReport
	if err := json.Unmarshal(bytes.TrimSpace(warmOut), &warmRep); err != nil {
		b.Fatalf("parse warmup report %q: %v", string(warmOut), err)
	}

	durs := make([]time.Duration, 0, b.N)
	var sumRSS, sumVK, sumAero, sumFrame float64

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		cmd := exec.Command(binPath, "-bench-first-frame", "-open", naraPath)
		out, err := cmd.Output()
		elapsed := time.Since(t0)
		if err != nil {
			b.Fatalf("iter %d -bench-first-frame failed: %v", i, err)
		}
		var rep benchColdStartReport
		if err := json.Unmarshal(bytes.TrimSpace(out), &rep); err != nil {
			b.Fatalf("iter %d parse report %q: %v", i, string(out), err)
		}
		durs = append(durs, elapsed)
		rss := rep.PeakRSSMB
		if rss <= 0 {
			rss = rep.RSSMB
		}
		sumRSS += rss
		sumVK += rep.VulkanMS
		sumAero += rep.AeroMS
		sumFrame += rep.FrameMS
	}
	b.StopTimer()

	n := float64(len(durs))
	if n > 0 {
		b.ReportMetric(percentileDurationMS(durs, 0.50), "p50_ms")
		b.ReportMetric(percentileDurationMS(durs, 0.95), "p95_ms")
		b.ReportMetric(percentileDurationMS(durs, 0.99), "p99_ms")
		b.ReportMetric(sumRSS/n, "rss_mb")
		b.ReportMetric(sumVK/n, "vulkan_ms")
		b.ReportMetric(sumAero/n, "aero_ms")
		b.ReportMetric(sumFrame/n, "frame_ms")
	}
}
