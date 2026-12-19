package app

import (
	"context"
	"image"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	apneural "github.com/NullPunktsystems/Aperture/pkg/neural"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode/aero"
	gjneural "github.com/NullPunktsystems/Gongjang-core/pkg/neural"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var intentBenchPrompts = []struct {
	name   string
	preset string
	prompt string
}{
	{
		name:   "2m-UAV/aero_geometry",
		preset: "ref4_hale",
		prompt: "2m-UAV: increase cruise L/D > 18 with higher aspect ratio and static margin >= 10%",
	},
	{
		name:   "2m-UAV/structures_bay",
		preset: "ref4_hale",
		prompt: "2m-UAV: increase wing spar safety factor >= 1.8 and improve avionics bay cooling margin",
	},
	{
		name:   "Nara-X1/aero_propulsion",
		preset: "ref2_b747",
		prompt: "Nara-X1: optimize cruise L/D >= 17 and raise thrust-to-weight ratio while keeping static margin >= 8%",
	},
	{
		name:   "Nara-X1/livery_query",
		preset: "ref2_b747",
		prompt: "Nara-X1: inspect current cruise telemetry and livery balance without reducing spar margin",
	},
}

func loadIntentBenchModel(tb testing.TB) (*gjneural.AeroModel, string) {
	tb.Helper()
	if m, err := apneural.DefaultAero(); err == nil && m != nil {
		return m, "aero_v0.2-b"
	}
	// Fallback for offline/CI environments without the 15 MiB checkpoint on disk.
	if t, ok := tb.(*testing.T); ok {
		return buildSyntheticApertureAeroModel(t, 4.0), "synthetic"
	}
	return buildSyntheticAeroModelForBench(tb, 4.0), "synthetic"
}

func buildSyntheticAeroModelForBench(tb testing.TB, inDomainBias float64) *gjneural.AeroModel {
	tb.Helper()
	var t testing.T
	m := buildSyntheticApertureAeroModel(&t, inDomainBias)
	if t.Failed() {
		tb.Fatalf("failed to build synthetic AeroModel")
	}
	return m
}

func processRSSMB() float64 {
	raw, err := os.ReadFile("/proc/self/statm")
	if err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) >= 2 {
			if pages, perr := strconv.ParseUint(fields[1], 10, 64); perr == nil {
				return float64(pages*uint64(os.Getpagesize())) / (1024.0 * 1024.0)
			}
		}
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(ms.Sys) / (1024.0 * 1024.0)
}

func percentileMS(samples []time.Duration, q float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	cp := make([]time.Duration, len(samples))
	copy(cp, samples)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(float64(len(cp)-1) * q)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return float64(cp[idx].Nanoseconds()) / 1e6
}

func newIntentBenchController(tb testing.TB, preset string, aeroModel *gjneural.AeroModel) (*Controller, *IntentBridge) {
	tb.Helper()
	evalgate.Reset()
	tb.Cleanup(evalgate.Reset)

	ctrl, err := NewController(nil)
	if err != nil {
		tb.Fatalf("NewController: %v", err)
	}
	tb.Cleanup(ctrl.CloseIntentBridge)

	if preset != "" {
		_ = ctrl.LoadWorkstationPreset(preset)
	}
	bridge := ctrl.IntentBridge()
	bridge.SetModelProvider(func() (*gjneural.AeroModel, error) { return aeroModel, nil })
	return ctrl, bridge
}

func renderDiffCardFrame(th *theme.Theme, router *input.Router, ops *op.Ops, card *aero.EngineeringDiffCard, actions *components.IntentDiffActions) layout.Dimensions {
	ops.Reset()
	gtx := layout.Context{
		Ops:         ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(680, 640)),
	}
	dims, _ := components.LayoutEngineeringDiffCard(gtx, th, card, actions)
	router.Frame(ops)
	return dims
}

func BenchmarkIntentBarE2E_ParseToDiffCard(b *testing.B) {
	aeroModel, _ := loadIntentBenchModel(b)
	th := theme.New()

	for _, tc := range intentBenchPrompts {
		tc := tc
		b.Run(tc.name, func(b *testing.B) {
			_, bridge := newIntentBenchController(b, tc.preset, aeroModel)
			var router input.Router
			var ops op.Ops
			var actions components.IntentDiffActions
			ctx := context.Background()

			// Warm one pass so font shaper & caches are initialized before timing.
			if err := bridge.SubmitIntent(tc.prompt); err != nil {
				b.Fatalf("warmup SubmitIntent: %v", err)
			}
			if err := bridge.WaitIdle(ctx); err != nil {
				b.Fatalf("warmup WaitIdle: %v", err)
			}
			if card := bridge.Snapshot().Card; card != nil {
				renderDiffCardFrame(th, &router, &ops, card, &actions)
			}

			samples := make([]time.Duration, 0, b.N)
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				t0 := time.Now()
				if err := bridge.SubmitIntent(tc.prompt); err != nil {
					b.Fatalf("SubmitIntent: %v", err)
				}
				if err := bridge.WaitIdle(ctx); err != nil {
					b.Fatalf("WaitIdle: %v", err)
				}
				snap := bridge.Snapshot()
				if snap.Card == nil {
					b.Fatalf("expected EngineeringDiffCard, got nil (err=%q)", snap.LastErr)
				}
				dims := renderDiffCardFrame(th, &router, &ops, snap.Card, &actions)
				if dims.Size.X <= 0 || dims.Size.Y <= 0 {
					b.Fatalf("expected non-empty EngineeringDiffCard dims, got %v", dims.Size)
				}
				samples = append(samples, time.Since(t0))
			}

			b.StopTimer()
			b.ReportMetric(percentileMS(samples, 0.50), "p50_ms")
			b.ReportMetric(percentileMS(samples, 0.95), "p95_ms")
			b.ReportMetric(percentileMS(samples, 0.99), "p99_ms")
			b.ReportMetric(processRSSMB(), "rss_mb")
		})
	}
}

func BenchmarkIntentBarE2E_HotkeyAndSubmit(b *testing.B) {
	aeroModel, _ := loadIntentBenchModel(b)
	th := theme.New()
	ctrl, bridge := newIntentBenchController(b, "ref4_hale", aeroModel)

	var router input.Router
	var ops op.Ops
	var barState components.IntentBarState
	barState.Hint = "Aero 0.2-b intent..."
	toggleFilter := key.Filter{Name: "I", Required: key.ModShortcut}
	ctx := context.Background()

	pumpBarFrame := func(injectCtrlI bool) (layout.Dimensions, components.IntentBarAction) {
		ops.Reset()
		if injectCtrlI {
			router.Queue(key.Event{Name: "I", Modifiers: key.ModShortcut, State: key.Press})
		}
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(680, 640)),
		}
		for {
			ev, ok := gtx.Event(toggleFilter)
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
				ctrl.ToggleIntentBar()
			}
		}
		if !ctrl.IsIntentBarOpen() {
			router.Frame(&ops)
			return layout.Dimensions{}, components.IntentBarNone
		}
		snap := bridge.Snapshot()
		barState.Busy = snap.Busy
		barState.Card = snap.Card
		dims, act := components.LayoutIntentBar(gtx, th, &barState)
		router.Frame(&ops)
		return dims, act
	}

	// Prime router with one frame so toggleFilter is registered before Ctrl+I events.
	pumpBarFrame(false)
	// Warm font shaper & router state.
	pumpBarFrame(true)
	barState.Editor.SetText(intentBenchPrompts[0].prompt)
	pumpBarFrame(false)
	pumpBarFrame(true)
	ctrl.SetIntentBarOpen(false)
	pumpBarFrame(false)

	e2eSamples := make([]time.Duration, 0, b.N)
	uiSubmitSamples := make([]time.Duration, 0, b.N)

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		prompt := intentBenchPrompts[i%len(intentBenchPrompts)].prompt
		t0 := time.Now()

		// 1. Ctrl+I hotkey opens Intent Bar.
		pumpBarFrame(true)
		if !ctrl.IsIntentBarOpen() {
			b.Fatalf("expected Ctrl+I to open Intent Bar")
		}

		// 2. Type prompt into editor and submit on UI thread (non-blocking).
		tSubmit := time.Now()
		barState.Editor.SetText(prompt)
		barState.RecordHistory(prompt)
		if err := bridge.SubmitIntent(barState.Prompt()); err != nil {
			b.Fatalf("SubmitIntent: %v", err)
		}
		pumpBarFrame(false)
		uiSubmitSamples = append(uiSubmitSamples, time.Since(tSubmit))

		// 3. Async worker completes -> render final EngineeringDiffCard inside Intent Bar.
		if err := bridge.WaitIdle(ctx); err != nil {
			b.Fatalf("WaitIdle: %v", err)
		}
		dims, _ := pumpBarFrame(false)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			b.Fatalf("expected rendered Intent Bar + DiffCard, got %v", dims.Size)
		}

		// 4. Dismiss & Ctrl+I close.
		bridge.Dismiss()
		pumpBarFrame(true)
		if ctrl.IsIntentBarOpen() {
			b.Fatalf("expected second Ctrl+I to close Intent Bar")
		}

		e2eSamples = append(e2eSamples, time.Since(t0))
	}

	b.StopTimer()
	b.ReportMetric(percentileMS(e2eSamples, 0.50), "p50_ms")
	b.ReportMetric(percentileMS(e2eSamples, 0.95), "p95_ms")
	b.ReportMetric(percentileMS(e2eSamples, 0.99), "p99_ms")
	b.ReportMetric(percentileMS(uiSubmitSamples, 0.99), "ui_submit_p99_ms")
	b.ReportMetric(processRSSMB(), "rss_mb")
}

func TestIntentBarE2E_ZeroUIStallAndGoroutineHygiene(t *testing.T) {
	aeroModel, source := loadIntentBenchModel(t)
	th := theme.New()
	ctrl, bridge := newIntentBenchController(t, "ref4_hale", aeroModel)

	runtime.GC()
	baseGoroutines := runtime.NumGoroutine()

	var router input.Router
	var ops op.Ops
	var actions components.IntentDiffActions
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var uiSubmitSamples []time.Duration
	var e2eSamples []time.Duration

	for _, tc := range intentBenchPrompts {
		for rep := 0; rep < 3; rep++ {
			t0 := time.Now()
			tSub := time.Now()
			if err := bridge.SubmitIntent(tc.prompt); err != nil {
				t.Fatalf("%s SubmitIntent: %v", tc.name, err)
			}
			uiSubmitSamples = append(uiSubmitSamples, time.Since(tSub))

			if err := bridge.WaitIdle(ctx); err != nil {
				t.Fatalf("%s WaitIdle: %v", tc.name, err)
			}
			snap := bridge.Snapshot()
			if snap.Card == nil {
				t.Fatalf("%s: expected EngineeringDiffCard, got nil (err=%q)", tc.name, snap.LastErr)
			}
			dims := renderDiffCardFrame(th, &router, &ops, snap.Card, &actions)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("%s: expected positive diff card dims, got %v", tc.name, dims.Size)
			}
			e2eSamples = append(e2eSamples, time.Since(t0))
		}
	}

	uiP99 := percentileMS(uiSubmitSamples, 0.99)
	e2eP50 := percentileMS(e2eSamples, 0.50)
	e2eP99 := percentileMS(e2eSamples, 0.99)
	t.Logf("IntentBar E2E (%s): ui_submit_p99=%.3fms e2e_p50=%.3fms e2e_p99=%.3fms rss=%.1fMB",
		source, uiP99, e2eP50, e2eP99, processRSSMB())

	// Non-blocking UI thread guarantee: SubmitIntent must stay well below 16ms frame budget.
	const maxUIStallMS = 16.0
	if uiP99 > maxUIStallMS {
		t.Fatalf("UI stall detected: SubmitIntent P99=%.3fms > %.1fms frame budget", uiP99, maxUIStallMS)
	}

	ctrl.CloseIntentBridge()
	runtime.GC()
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baseGoroutines && time.Now().Before(deadline) {
		runtime.Gosched()
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > baseGoroutines {
		t.Fatalf("goroutine leak after IntentBar E2E: before=%d after=%d (delta=%+d)", baseGoroutines, after, after-baseGoroutines)
	}
}
