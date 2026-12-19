package panels

import (
	"image"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func readViewportProcRSSMB() float64 {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return float64(ms.Sys) / (1024.0 * 1024.0)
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

func reportViewportFrameMetrics(b *testing.B, samples []float64, totalElapsed time.Duration) {
	b.Helper()
	if len(samples) == 0 {
		return
	}
	slices.Sort(samples)
	pct := func(p float64) float64 {
		idx := int(math.Ceil(p*float64(len(samples)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(samples) {
			idx = len(samples) - 1
		}
		return samples[idx]
	}
	p50 := pct(0.50)
	b.ReportMetric(p50, "p50_ms")
	b.ReportMetric(pct(0.95), "p95_ms")
	b.ReportMetric(pct(0.99), "p99_ms")
	if totalElapsed > 0 {
		b.ReportMetric(float64(len(samples))/totalElapsed.Seconds(), "fps")
	} else if p50 > 0 {
		b.ReportMetric(1000.0/p50, "fps")
	}
	b.ReportMetric(readViewportProcRSSMB(), "rss_mb")
}

func newStressViewport(b *testing.B) (*app.Controller, *ViewportPanel, *theme.Theme) {
	b.Helper()
	ctrl, vp, th := newBenchViewport(b)
	// Cancel async background aero/blueprint refresh spawned by SetModel so
	// per-frame viewport stress benchmarks measure rendering/layout deterministically.
	ctrl.CancelBackgroundRefresh()
	return ctrl, vp, th
}

// BenchmarkViewportQuadCAD_All4Dirty measures per-frame latency when all 4
// Quad-CAD viewports are invalidated simultaneously by real part edits.
func BenchmarkViewportQuadCAD_All4Dirty(b *testing.B) {
	ctrl, vp, th := newStressViewport(b)
	ctrl.SetViewportLayoutMode(app.ViewModeQuadCAD)
	vp.SetFloatingShellOverlay(true, 0, 0)

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)

	// Warm up all 4 quad panes and backend pipelines.
	for i := 0; i < 3; i++ {
		gtx := makeBenchContext(&ops, &router, 1280, 720, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	baseSnap := ctrl.Store.Snapshot()
	origChord := baseSnap.Geometry.Wings[0].Sections[len(baseSnap.Geometry.Wings[0].Sections)-1].Chord
	samples := make([]float64, 0, b.N)

	b.ReportAllocs()
	b.ResetTimer()
	tStart := time.Now()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		// Real live part edit (preview model mutation) dirties all 4 Quad-CAD viewports.
		m := ctrl.Store.Snapshot()
		m.Geometry.Wings[0].Sections[len(m.Geometry.Wings[0].Sections)-1].Chord = origChord + 0.05*math.Sin(float64(i)*0.15)
		ctrl.SetPreviewModel(m)

		gtx := makeBenchContext(&ops, &router, 1280, 720, now.Add(time.Duration(i)*16*time.Millisecond))
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
		samples = append(samples, float64(time.Since(t0).Nanoseconds())/1e6)
	}
	totalElapsed := time.Since(tStart)
	b.StopTimer()
	ctrl.SetPreviewModel(nil)
	reportViewportFrameMetrics(b, samples, totalElapsed)
}

// BenchmarkViewportDrag_Gizmo measures per-frame latency during active 3D
// gizmo axis pointer dragging with live preview updates.
func BenchmarkViewportDrag_Gizmo(b *testing.B) {
	ctrl, vp, th := newStressViewport(b)
	ctrl.SetViewportLayoutMode(app.ViewModeSingle)
	vp.SetFloatingShellOverlay(true, 0, 0)
	ctrl.SnapMode = false
	ctrl.SetSelection(1, "", false)
	ctrl.SetGizmoTool("translate")
	ctrl.SetGizmoOverlayVisible(true)
	ctrl.RebuildScene()

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)
	sz := image.Pt(1280, 720)

	// Warm up and resolve active X-axis gizmo tip badge.
	for i := 0; i < 3; i++ {
		gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	g := vp.resolveActiveGizmoGeometry(ctrl.Camera, vp.lastW, vp.lastH)
	if !g.valid || !g.badgeOK[0] {
		b.Fatalf("expected valid gizmo X badge, got %+v", g)
	}
	headerH := sz.Y - vp.lastH
	startPt := f32.Pt(g.badgePts[0].X, g.badgePts[0].Y+float32(headerH))

	// Begin drag with pointer.Press on X gizmo handle.
	router.Queue(pointer.Event{
		Kind:     pointer.Press,
		Source:   pointer.Mouse,
		Position: startPt,
		Buttons:  pointer.ButtonPrimary,
	})
	gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, now)
	vp.Layout(gtx, th)
	router.Frame(gtx.Ops)

	samples := make([]float64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	tStart := time.Now()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		dx := float32(60.0 * math.Sin(float64(i)*0.12))
		dy := float32(25.0 * math.Cos(float64(i)*0.12))
		pt := f32.Pt(startPt.X+dx, startPt.Y+dy)
		tNow := now.Add(time.Duration(i+1) * 16 * time.Millisecond)
		router.Queue(pointer.Event{
			Kind:     pointer.Move,
			Source:   pointer.Mouse,
			Position: pt,
			Buttons:  pointer.ButtonPrimary,
			Time:     time.Duration(i+1) * 16 * time.Millisecond,
		})
		gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, tNow)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
		samples = append(samples, float64(time.Since(t0).Nanoseconds())/1e6)
	}
	totalElapsed := time.Since(tStart)
	b.StopTimer()
	// End drag cleanly.
	router.Queue(pointer.Event{
		Kind:     pointer.Release,
		Source:   pointer.Mouse,
		Position: startPt,
		Buttons:  pointer.ButtonPrimary,
	})
	gtxEnd := makeBenchContext(&ops, &router, sz.X, sz.Y, now.Add(time.Duration(b.N+2)*16*time.Millisecond))
	vp.Layout(gtxEnd, th)
	router.Frame(gtxEnd.Ops)
	reportViewportFrameMetrics(b, samples, totalElapsed)
}

// BenchmarkViewportDrag_WingFuselageShapeMode measures per-frame latency during
// live Wing Shape Mode and Fuselage Shape Mode sculpting drags.
func BenchmarkViewportDrag_WingFuselageShapeMode(b *testing.B) {
	b.Run("WingShapeMode", func(b *testing.B) {
		ctrl, vp, th := newStressViewport(b)
		ctrl.SetViewportLayoutMode(app.ViewModeSingle)
		vp.SetFloatingShellOverlay(true, 0, 0)
		// Select main wing (compID 2 on C172: 1 fuselage + wings).
		ctrl.SetSelection(2, "", false)
		ctrl.SetWingShapeMode(true)
		ctrl.RebuildScene()

		var ops op.Ops
		var router input.Router
		now := time.Unix(1700000000, 0)
		sz := image.Pt(1280, 720)
		for i := 0; i < 3; i++ {
			gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, now)
			vp.Layout(gtx, th)
			router.Frame(gtx.Ops)
		}

		handles := vp.selectedWingNodeHandles()
		if len(handles) == 0 {
			b.Fatal("expected wing shape mode handles")
		}
		headerH := sz.Y - vp.lastH
		// Project first tip handle to screen space.
		targetH := handles[len(handles)-1]
		pt2D, ok := projectWorldToScreen(ctrl.Camera, targetH.pos3D, vp.lastW, vp.lastH)
		if !ok {
			pt2D = f32.Pt(float32(vp.lastW/2), float32(vp.lastH/2))
		}
		startPt := f32.Pt(pt2D.X, pt2D.Y+float32(headerH))
		router.Queue(pointer.Event{
			Kind:     pointer.Press,
			Source:   pointer.Mouse,
			Position: startPt,
			Buttons:  pointer.ButtonPrimary,
		})
		gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)

		samples := make([]float64, 0, b.N)
		b.ReportAllocs()
		b.ResetTimer()
		tStart := time.Now()
		for i := 0; i < b.N; i++ {
			t0 := time.Now()
			pt := f32.Pt(startPt.X+float32(30.0*math.Sin(float64(i)*0.15)), startPt.Y+float32(18.0*math.Cos(float64(i)*0.15)))
			tNow := now.Add(time.Duration(i+1) * 16 * time.Millisecond)
			router.Queue(pointer.Event{
				Kind:     pointer.Move,
				Source:   pointer.Mouse,
				Position: pt,
				Buttons:  pointer.ButtonPrimary,
				Time:     time.Duration(i+1) * 16 * time.Millisecond,
			})
			gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, tNow)
			vp.Layout(gtx, th)
			router.Frame(gtx.Ops)
			samples = append(samples, float64(time.Since(t0).Nanoseconds())/1e6)
		}
		totalElapsed := time.Since(tStart)
		b.StopTimer()
		ctrl.SetPreviewModel(nil)
		reportViewportFrameMetrics(b, samples, totalElapsed)
	})

	b.Run("FuselageShapeMode", func(b *testing.B) {
		ctrl, vp, th := newStressViewport(b)
		ctrl.SetViewportLayoutMode(app.ViewModeSingle)
		vp.SetFloatingShellOverlay(true, 0, 0)
		ctrl.SetSelection(1, "", false)
		ctrl.SetFuselageShapeMode(true)
		ctrl.SetActiveStation(1)
		ctrl.RebuildScene()

		var ops op.Ops
		var router input.Router
		now := time.Unix(1700000000, 0)
		sz := image.Pt(1280, 720)
		for i := 0; i < 3; i++ {
			gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, now)
			vp.Layout(gtx, th)
			router.Frame(gtx.Ops)
		}

		startPos := f32.Pt(640, 360)
		vp.sculptState().lastCursorPos = startPos
		vp.sculptState().hasCursorPos = true
		if !vp.dispatchFuselageShapeKey("S", vp.lastW, vp.lastH) {
			b.Fatal("expected S hotkey to enter fuselage modal scale")
		}

		samples := make([]float64, 0, b.N)
		b.ReportAllocs()
		b.ResetTimer()
		tStart := time.Now()
		for i := 0; i < b.N; i++ {
			t0 := time.Now()
			cursor := f32.Pt(startPos.X+float32(45.0*math.Sin(float64(i)*0.15)), startPos.Y)
			vp.previewFuselageModalOp(cursor, vp.lastW, vp.lastH, 0)
			gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, now.Add(time.Duration(i+1)*16*time.Millisecond))
			vp.Layout(gtx, th)
			router.Frame(gtx.Ops)
			samples = append(samples, float64(time.Since(t0).Nanoseconds())/1e6)
		}
		totalElapsed := time.Since(tStart)
		b.StopTimer()
		vp.finishFuselageModalOp(false)
		reportViewportFrameMetrics(b, samples, totalElapsed)
	})
}

// BenchmarkViewportContextMenu_Open measures per-frame latency of opening,
// laying out, and reopening the viewport right-click context menu.
func BenchmarkViewportContextMenu_Open(b *testing.B) {
	ctrl, vp, th := newStressViewport(b)
	ctrl.SetViewportLayoutMode(app.ViewModeSingle)
	vp.SetFloatingShellOverlay(true, 0, 0)

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)
	sz := image.Pt(1280, 720)

	for i := 0; i < 3; i++ {
		gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	samples := make([]float64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	tStart := time.Now()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		px := float32(360 + (i*29)%520)
		py := float32(220 + (i*19)%280)
		tNow := now.Add(time.Duration(i+1) * 40 * time.Millisecond)
		router.Queue(
			pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(px, py)},
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(px, py)},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(px, py)},
		)
		gtx := makeBenchContext(&ops, &router, sz.X, sz.Y, tNow)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
		samples = append(samples, float64(time.Since(t0).Nanoseconds())/1e6)
	}
	totalElapsed := time.Since(tStart)
	b.StopTimer()
	reportViewportFrameMetrics(b, samples, totalElapsed)
}
