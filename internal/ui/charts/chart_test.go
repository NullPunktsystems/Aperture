package charts

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
	"github.com/Ingeniumware/gongjang-core/pkg/plot"
)

func testContext(w, h int) layout.Context {
	return layout.Context{
		Ops: new(op.Ops),
		Constraints: layout.Constraints{
			Max: image.Pt(w, h),
		},
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
}

func TestNiceTicksNegativeAndNarrowRanges(t *testing.T) {
	cases := []struct {
		name    string
		lo, hi  float64
		target  int
		minTick int
	}{
		{"OptimizeConvergence_-66_to_-30_padded", -67.8, -25.7, 5, 4},
		{"OptimizeConvergence_-70_to_-25", -70.0, -25.0, 5, 4},
		{"OptimizeConvergence_-68_to_-22", -68.0, -22.0, 5, 4},
		{"OptimizeConvergence_-76_to_-24", -76.0, -24.0, 5, 4},
		{"ZeroCrossingVn_-3_to_9", -3.6, 10.44, 5, 4},
		{"SmallPositive_0_to_1.2", 0.0, 1.2, 5, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticks := plot.NiceTicks(tc.lo, tc.hi, tc.target)
			if len(ticks) < tc.minTick {
				t.Fatalf("NiceTicks(%.2f, %.2f, %d) returned %d ticks %v, want >= %d",
					tc.lo, tc.hi, tc.target, len(ticks), ticks, tc.minTick)
			}
			for i := 1; i < len(ticks); i++ {
				if ticks[i] <= ticks[i-1] {
					t.Fatalf("ticks not strictly increasing: %v", ticks)
				}
			}
		})
	}
	// Specifically check that -66..-30 with headroom includes the -30 top bound tick.
	ticks := plot.NiceTicks(-67.8, -25.7, 5)
	hasMinus30 := false
	for _, v := range ticks {
		if v == -30 {
			hasMinus30 = true
		}
	}
	if !hasMinus30 {
		t.Errorf("expected -30 tick in %v for Optimize convergence range", ticks)
	}
}

func TestCustomXAxisTickLabels(t *testing.T) {
	stations := []string{"0", "2", "2.5", "13", "3", "4", "4.5", "5", "6", "7", "9"}
	xs := make([]float64, len(stations))
	ys := make([]float64, len(stations))
	for i := range stations {
		xs[i] = float64(i)
		ys[i] = 300.0 + float64(i)*120.0
	}
	spec := plot.PlotSpec{
		Kind:   plot.KindLine,
		Width:  520,
		Height: 240,
		Title:  "SAE Station Total Temperature",
		XAxis:  plot.AxisSpec{Label: "SAE Station", TickLabels: stations},
		YAxis:  plot.AxisSpec{Label: "Tt", Unit: "K"},
		Series: []plot.SeriesData{{Name: "Tt (K)", X: xs, Y: ys}},
	}
	lay := plot.ComputeLayout(spec)
	if len(lay.XTicks) != len(stations) {
		t.Fatalf("expected %d custom X ticks, got %d (%v)", len(stations), len(lay.XTicks), lay.XTicks)
	}
	for i, xt := range lay.XTicks {
		if int(xt) != i {
			t.Errorf("XTicks[%d] = %v, want %d", i, xt, i)
		}
	}

	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		dims := Layout(testContext(520, 240), th, spec)
		if dims.Size != image.Pt(520, 240) {
			t.Errorf("Layout(dark=%v) size = %v, want (520,240)", dark, dims.Size)
		}
	}
}

func TestDistinctSeriesColorsAndOverride(t *testing.T) {
	th := theme.New()
	palette := []color.NRGBA{
		th.Pal.AccentPrimary,
		{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF},
		th.Pal.StatusNominal,
		{R: 0xC0, G: 0x84, B: 0xFC, A: 0xFF},
		th.Pal.StatusCritical,
		{R: 0x14, G: 0xB8, B: 0xA6, A: 0xFF},
	}
	seen := make(map[color.NRGBA]bool)
	for i := 0; i < 6; i++ {
		c := seriesColor(plot.SeriesData{Name: "S"}, i, palette)
		if seen[c] {
			t.Fatalf("duplicate color %v at series index %d", c, i)
		}
		seen[c] = true
	}
	custom := color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xFF}
	got := seriesColor(plot.SeriesData{Color: custom}, 0, palette)
	if got != (color.NRGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xFF}) {
		t.Fatalf("explicit series color override failed: got %v", got)
	}
}

func TestYAxisAutoHeadroomAndLayoutNonPanic(t *testing.T) {
	specs := []plot.PlotSpec{
		{
			Kind:  plot.KindLine,
			Title: "Empty Spec",
		},
		{
			Kind:   plot.KindLine,
			Title:  "Constant Series",
			XAxis:  plot.AxisSpec{Label: "Time", Unit: "s"},
			YAxis:  plot.AxisSpec{Label: "Nz", Unit: "g"},
			Series: []plot.SeriesData{{Name: "Nz", X: []float64{0, 1, 2}, Y: []float64{1, 1, 1}}},
		},
		{
			Kind:  plot.KindVn,
			Title: "MIL-A-8861 V-n Envelope",
			XAxis: plot.AxisSpec{Label: "EAS", Unit: "m/s"},
			YAxis: plot.AxisSpec{Label: "Load Factor Nz", Unit: "g"},
			Series: []plot.SeriesData{
				{Name: "Pos Limit", X: []float64{0, 100, 410}, Y: []float64{0, 9, 9}},
				{Name: "Neg Limit", X: []float64{0, 100, 410}, Y: []float64{0, -3, -3}},
				{Name: "V_D Limit", X: []float64{410, 410}, Y: []float64{9, -3}},
			},
		},
		{
			Kind:  plot.KindSPlane,
			Title: "s-Plane Eigenmodes",
			XAxis: plot.AxisSpec{Label: "Real", Unit: "1/s"},
			YAxis: plot.AxisSpec{Label: "Imag", Unit: "rad/s"},
			Series: []plot.SeriesData{
				{Name: "Poles", X: []float64{-1.2, -1.2, -0.02}, Y: []float64{2.4, -2.4, 0.1}, Points: true},
			},
		},
		{
			Kind:  plot.KindLine,
			Title: "Optimize Convergence",
			XAxis: plot.AxisSpec{Label: "Generation"},
			YAxis: plot.AxisSpec{Label: "Fitness"},
			Series: []plot.SeriesData{
				{Name: "Best", X: []float64{0, 1, 2, 3, 4}, Y: []float64{-66, -54, -42, -35, -30}},
			},
		},
	}

	sizes := [][2]int{{40, 40}, {160, 120}, {640, 320}}
	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		for _, sz := range sizes {
			for _, sp := range specs {
				dims := Layout(testContext(sz[0], sz[1]), th, sp)
				if dims.Size != image.Pt(sz[0], sz[1]) {
					t.Fatalf("Layout(%q, dark=%v, %v) returned %v", sp.Title, dark, sz, dims.Size)
				}
			}
		}
	}
}

func TestMonotonicAndEuclideanSnapping(t *testing.T) {
	th := theme.New()
	palette := []color.NRGBA{th.Pal.AccentPrimary, th.Pal.StatusNominal, th.Pal.StatusCritical}

	t.Run("monotonic_multi_series_shared_X", func(t *testing.T) {
		spec := plot.PlotSpec{
			Kind:   plot.KindLine,
			Width:  600,
			Height: 300,
			Title:  "Airfoil Polar Lab",
			XAxis:  plot.AxisSpec{Label: "Alpha", Unit: "deg"},
			YAxis:  plot.AxisSpec{Label: "Section Cl"},
			Series: []plot.SeriesData{
				{Name: "NACA 0012", X: []float64{-4, 0, 4, 8, 12}, Y: []float64{-0.4, 0.0, 0.44, 0.88, 1.25}},
				{Name: "NACA 2412", X: []float64{-4, 0, 4, 8, 12}, Y: []float64{-0.2, 0.22, 0.66, 1.10, 1.48}},
			},
		}
		if !isMonotonicChart(spec) {
			t.Fatalf("expected monotonic chart for Airfoil Polar Lab")
		}
		lay := plot.ComputeLayout(spec)
		headerH := 34
		// Aim near alpha = 4 deg, closer to NACA 2412 (y = 0.66).
		targetX := float32(lay.MapX(4.1, spec.XAxis))
		targetY := float32(lay.MapY(0.66, spec.YAxis) + float64(headerH))
		snap := snapToData(spec, lay, headerH, palette, f32.Pt(targetX, targetY))
		if !snap.Valid || !snap.Monotonic {
			t.Fatalf("expected valid monotonic snap, got %+v", snap)
		}
		if len(snap.Points) != 2 {
			t.Fatalf("expected 2 snapped series points, got %d", len(snap.Points))
		}
		if snap.AnchorX != 4 {
			t.Errorf("AnchorX = %v, want 4", snap.AnchorX)
		}
		if snap.AnchorY != 0.66 {
			t.Errorf("AnchorY = %v, want 0.66 (closer series to cursor Y)", snap.AnchorY)
		}
	})

	t.Run("non_monotonic_drag_polar_euclidean", func(t *testing.T) {
		// Drag polar CD decreases from negative alpha to min-drag, then increases.
		spec := plot.PlotSpec{
			Kind:   plot.KindLine,
			Width:  600,
			Height: 300,
			Title:  "Drag Polar CL vs CD",
			XAxis:  plot.AxisSpec{Label: "CD"},
			YAxis:  plot.AxisSpec{Label: "CL"},
			Series: []plot.SeriesData{
				{Name: "CD_total", X: []float64{0.045, 0.020, 0.015, 0.022, 0.055}, Y: []float64{-0.4, -0.1, 0.2, 0.6, 1.2}},
			},
		}
		if isMonotonicChart(spec) {
			t.Fatalf("expected non-monotonic detection for Drag Polar loop")
		}
		lay := plot.ComputeLayout(spec)
		headerH := 34
		// Hover near upper branch (CD=0.022, CL=0.6) rather than lower branch (CD=0.020, CL=-0.1).
		targetX := float32(lay.MapX(0.022, spec.XAxis))
		targetY := float32(lay.MapY(0.6, spec.YAxis) + float64(headerH))
		snap := snapToData(spec, lay, headerH, palette, f32.Pt(targetX, targetY))
		if !snap.Valid || snap.Monotonic {
			t.Fatalf("expected valid Euclidean snap, got %+v", snap)
		}
		if snap.AnchorX != 0.022 || snap.AnchorY != 0.6 {
			t.Errorf("snapped to (%v, %v), want (0.022, 0.6)", snap.AnchorX, snap.AnchorY)
		}
	})

	t.Run("vn_envelope_and_splane_euclidean", func(t *testing.T) {
		vnSpec := plot.PlotSpec{
			Kind:   plot.KindVn,
			Width:  600,
			Height: 300,
			Series: []plot.SeriesData{
				{Name: "Pos Limit", X: []float64{0, 120, 300}, Y: []float64{0, 9, 9}},
				{Name: "Neg Limit", X: []float64{0, 120, 300}, Y: []float64{0, -3, -3}},
				{Name: "V_D Limit", X: []float64{300, 300}, Y: []float64{9, -3}},
			},
		}
		if isMonotonicChart(vnSpec) {
			t.Fatalf("expected KindVn to use Euclidean snapping")
		}
		lay := plot.ComputeLayout(vnSpec)
		headerH := 34
		targetX := float32(lay.MapX(120, vnSpec.XAxis))
		targetY := float32(lay.MapY(-3, vnSpec.YAxis) + float64(headerH))
		snap := snapToData(vnSpec, lay, headerH, palette, f32.Pt(targetX, targetY))
		if !snap.Valid || snap.AnchorY != -3 {
			t.Errorf("expected Neg Limit (-3g) snap, got %+v", snap)
		}

		spSpec := plot.PlotSpec{
			Kind:   plot.KindSPlane,
			Width:  600,
			Height: 300,
			Series: []plot.SeriesData{
				{Name: "Poles", X: []float64{-2.5, -2.5, -0.05}, Y: []float64{3.1, -3.1, 0.08}, Points: true},
			},
		}
		if isMonotonicChart(spSpec) {
			t.Fatalf("expected KindSPlane to use Euclidean snapping")
		}
		spLay := plot.ComputeLayout(spSpec)
		px := float32(spLay.MapX(-2.5, spSpec.XAxis))
		py := float32(spLay.MapY(-3.1, spSpec.YAxis) + float64(headerH))
		spSnap := snapToData(spSpec, spLay, headerH, palette, f32.Pt(px, py))
		if !spSnap.Valid || spSnap.AnchorX != -2.5 || spSnap.AnchorY != -3.1 {
			t.Errorf("expected pole (-2.5, -3.1), got %+v", spSnap)
		}
	})
}

func TestPointerHoverPinDeltaUnpinAndLeaveCancel(t *testing.T) {
	th := theme.New()
	var router input.Router
	var state State

	spec := plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: "L2 VLM CL vs Alpha",
		XAxis: plot.AxisSpec{Label: "Alpha", Unit: "deg"},
		YAxis: plot.AxisSpec{Label: "CL"},
		Series: []plot.SeriesData{
			{Name: "L2 VLM", X: []float64{-4, 0, 4, 8, 12}, Y: []float64{-0.32, 0.08, 0.48, 0.88, 1.20}},
		},
	}

	const w, h = 640, 320
	runFrame := func() {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Constraints: layout.Constraints{Max: image.Pt(w, h)},
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		LayoutInteractive(gtx, th, &state, spec)
		router.Frame(&ops)
	}

	// Compute expected screen coordinates for alpha=0 (point 1) and alpha=8 (point 3).
	probeSpec := spec
	probeSpec.Width = w
	probeSpec.Height = h - 34 - 26
	lo, hi := -0.32-0.05*1.52, 1.20+0.12*1.52
	probeSpec.YAxis.Min = &lo
	probeSpec.YAxis.Max = &hi
	lay := plot.ComputeLayout(probeSpec)
	ptA0 := f32.Pt(float32(lay.MapX(0, probeSpec.XAxis)), float32(lay.MapY(0.08, probeSpec.YAxis)+34))
	ptA8 := f32.Pt(float32(lay.MapX(8, probeSpec.XAxis)), float32(lay.MapY(0.88, probeSpec.YAxis)+34))

	// Frame 1: register hit area.
	runFrame()

	// Frame 2: hover at alpha=0.
	router.Queue(pointer.Event{Kind: pointer.Move, Position: ptA0})
	runFrame()
	hovering, hSnap, pinned, _ := state.Snapshot()
	if !hovering || !hSnap.Valid || hSnap.AnchorX != 0 {
		t.Fatalf("after Move(ptA0): hovering=%v snap=%+v, want AnchorX=0", hovering, hSnap)
	}
	if pinned {
		t.Fatalf("expected not pinned before click")
	}

	// Frame 3: left-click (press + release) at alpha=0 to pin.
	router.Queue(
		pointer.Event{Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: ptA0},
		pointer.Event{Kind: pointer.Release, Buttons: pointer.ButtonPrimary, Position: ptA0},
	)
	runFrame()
	_, _, pinned, pSnap := state.Snapshot()
	if !pinned || !pSnap.Valid || pSnap.AnchorX != 0 || pSnap.AnchorY != 0.08 {
		t.Fatalf("after Press(ptA0): pinned=%v pinSnap=%+v, want (0, 0.08)", pinned, pSnap)
	}

	// Frame 4: hover at alpha=8 while alpha=0 is pinned -> verify delta & slope.
	router.Queue(pointer.Event{Kind: pointer.Move, Position: ptA8})
	runFrame()
	hovering, hSnap, pinned, pSnap = state.Snapshot()
	if !hovering || !pinned || hSnap.AnchorX != 8 {
		t.Fatalf("after Move(ptA8): hovering=%v pinned=%v hSnap=%+v", hovering, pinned, hSnap)
	}
	delta := computeDelta(pSnap, hSnap)
	if !delta.Valid || math.Abs(delta.DX-8.0) > 1e-6 || math.Abs(delta.DY-0.80) > 1e-6 {
		t.Fatalf("unexpected delta: %+v, want DX=8, DY=0.80", delta)
	}
	if !delta.HasSlope || math.Abs(delta.Slope-0.10) > 1e-6 {
		t.Fatalf("unexpected slope: %+v, want 0.10", delta)
	}

	// Frame 5: Leave clears hover but preserves pin.
	router.Queue(pointer.Event{Kind: pointer.Leave, Position: ptA8})
	runFrame()
	hovering, _, pinned, _ = state.Snapshot()
	if hovering {
		t.Errorf("expected hovering=false after pointer.Leave")
	}
	if !pinned {
		t.Errorf("expected pinned=true to persist after pointer.Leave")
	}

	// Frame 6: Hover again, then Cancel clears hover.
	router.Queue(pointer.Event{Kind: pointer.Move, Position: ptA8})
	runFrame()
	router.Queue(pointer.Event{Kind: pointer.Cancel})
	runFrame()
	hovering, _, pinned, _ = state.Snapshot()
	if hovering {
		t.Errorf("expected hovering=false after pointer.Cancel")
	}
	if !pinned {
		t.Errorf("expected pinned=true to persist after pointer.Cancel")
	}

	// Frame 7: Left-click near pinned point (ptA0) unpins.
	router.Queue(
		pointer.Event{Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: ptA0},
		pointer.Event{Kind: pointer.Release, Buttons: pointer.ButtonPrimary, Position: ptA0},
	)
	runFrame()
	_, _, pinned, _ = state.Snapshot()
	if pinned {
		t.Errorf("expected clicking near pinned point to unpin")
	}

	// Frame 8: Pin at ptA8, then right-click anywhere inside plotBox to unpin.
	router.Queue(
		pointer.Event{Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: ptA8},
		pointer.Event{Kind: pointer.Release, Buttons: pointer.ButtonPrimary, Position: ptA8},
	)
	runFrame()
	_, _, pinned, _ = state.Snapshot()
	if !pinned {
		t.Fatalf("expected pinned=true after clicking ptA8")
	}
	router.Queue(
		pointer.Event{Kind: pointer.Press, Buttons: pointer.ButtonSecondary, Position: ptA0},
		pointer.Event{Kind: pointer.Release, Buttons: pointer.ButtonSecondary, Position: ptA0},
	)
	runFrame()
	_, _, pinned, _ = state.Snapshot()
	if pinned {
		t.Errorf("expected right-click to clear pin")
	}
}

func TestClampTooltipRectAllCornersAndNarrowBounds(t *testing.T) {
	bounds := image.Rect(64, 68, 560, 260)
	tip := image.Pt(150, 72)

	cases := []struct {
		name   string
		anchor image.Point
		tip    image.Point
		bounds image.Rectangle
	}{
		{"top_left_corner", image.Pt(bounds.Min.X+2, bounds.Min.Y+2), tip, bounds},
		{"top_right_corner", image.Pt(bounds.Max.X-2, bounds.Min.Y+2), tip, bounds},
		{"bottom_left_corner", image.Pt(bounds.Min.X+2, bounds.Max.Y-2), tip, bounds},
		{"bottom_right_corner", image.Pt(bounds.Max.X-2, bounds.Max.Y-2), tip, bounds},
		{"center", image.Pt(310, 164), tip, bounds},
		{"narrow_bounds", image.Pt(80, 90), image.Pt(180, 90), image.Rect(64, 68, 200, 140)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := clampTooltipRect(tc.anchor, tc.tip, tc.bounds)
			if r.Empty() {
				t.Fatalf("clampTooltipRect returned empty rect")
			}
			if r.Min.X < tc.bounds.Min.X || r.Min.Y < tc.bounds.Min.Y {
				t.Errorf("tooltip clipped top/left: rect=%v bounds=%v", r, tc.bounds)
			}
			if tc.tip.X <= tc.bounds.Dx() && r.Max.X > tc.bounds.Max.X {
				t.Errorf("tooltip clipped right: rect=%v bounds=%v", r, tc.bounds)
			}
			if tc.tip.Y <= tc.bounds.Dy() && r.Max.Y > tc.bounds.Max.Y {
				t.Errorf("tooltip clipped bottom: rect=%v bounds=%v", r, tc.bounds)
			}
		})
	}
}

func TestEdgeCasesEmptyOnePointNaNAndLongSeriesNames(t *testing.T) {
	th := theme.New()

	if got := formatValue(math.NaN()); got != "—" {
		t.Errorf("formatValue(NaN) = %q, want —", got)
	}
	if got := formatValue(math.Inf(1)); got != "—" {
		t.Errorf("formatValue(+Inf) = %q, want —", got)
	}
	if got := formatDelta(math.Inf(-1)); got != "—" {
		t.Errorf("formatDelta(-Inf) = %q, want —", got)
	}
	if got := formatAxisValue(2, plot.AxisSpec{TickLabels: []string{"0", "2", "2.5", "3"}}); got != "2.5" {
		t.Errorf("formatAxisValue custom tick = %q, want 2.5", got)
	}
	if got := truncateRunes("Very Long Aerospace Series Name Exceeding Limit", 20); !strings.HasSuffix(got, "…") {
		t.Errorf("expected ellipsis truncation, got %q", got)
	}

	edgeSpecs := []plot.PlotSpec{
		{Kind: plot.KindLine, Title: "Empty"},
		{
			Kind:   plot.KindLine,
			Title:  "Single Point",
			Series: []plot.SeriesData{{Name: "Only", X: []float64{5}, Y: []float64{10}}},
		},
		{
			Kind:   plot.KindLine,
			Title:  "All NaN and Inf",
			Series: []plot.SeriesData{{Name: "Bad", X: []float64{math.NaN(), math.Inf(1)}, Y: []float64{math.Inf(-1), math.NaN()}}},
		},
		{
			Kind:  plot.KindLine,
			Title: "Mixed NaN with Valid + Many Long Series",
			XAxis: plot.AxisSpec{Label: "Alpha", Unit: "deg"},
			YAxis: plot.AxisSpec{Label: "Cl"},
			Series: []plot.SeriesData{
				{Name: "Extremely Long Supercritical Airfoil Series Name #1", X: []float64{0, math.NaN(), 4, 8}, Y: []float64{0.1, 0.5, math.Inf(1), 0.9}},
				{Name: "Series 2", X: []float64{0, 4, 8}, Y: []float64{0.2, 0.6, 1.0}},
				{Name: "Series 3", X: []float64{0, 4, 8}, Y: []float64{0.3, 0.7, 1.1}},
				{Name: "Series 4", X: []float64{0, 4, 8}, Y: []float64{0.4, 0.8, 1.2}},
				{Name: "Series 5", X: []float64{0, 4, 8}, Y: []float64{0.5, 0.9, 1.3}},
				{Name: "Series 6", X: []float64{0, 4, 8}, Y: []float64{0.6, 1.0, 1.4}},
				{Name: "Series 7 Overflow", X: []float64{0, 4, 8}, Y: []float64{0.7, 1.1, 1.5}},
			},
		},
	}

	for _, sp := range edgeSpecs {
		var st State
		st.SetHover(f32.Pt(200, 150))
		st.PinAt(0, 0.1, 0, true)
		for _, sz := range [][2]int{{40, 40}, {180, 120}, {520, 260}} {
			dims := LayoutInteractive(testContext(sz[0], sz[1]), th, &st, sp)
			if dims.Size != image.Pt(sz[0], sz[1]) {
				t.Fatalf("LayoutInteractive(%q, %v) returned %v", sp.Title, sz, dims.Size)
			}
		}
	}
}

func TestStateConcurrencyRaceSafety(t *testing.T) {
	th := theme.New()
	var state State
	spec := plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: "Concurrent Telemetry",
		XAxis: plot.AxisSpec{Label: "Time", Unit: "s"},
		YAxis: plot.AxisSpec{Label: "Nz", Unit: "g"},
		Series: []plot.SeriesData{
			{Name: "Nz", X: []float64{0, 1, 2, 3, 4}, Y: []float64{1.0, 1.8, 3.2, 2.4, 1.1}},
		},
	}

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				state.SetHover(f32.Pt(float32(100+i*4), float32(100+id*10)))
				state.PinAt(float64(i%5), 1.0+float64(i%3), 0, true)
				_, _, _, _ = state.Snapshot()
				if i%7 == 0 {
					state.ClearHover()
				}
				if i%11 == 0 {
					state.ClearPin()
				}
			}
		}(g)
	}
	for f := 0; f < 30; f++ {
		LayoutInteractive(testContext(480, 240), th, &state, spec)
	}
	wg.Wait()
}

// TestRenderInteractiveChartProofPNGs renders real GPU-rasterized PNGs of hovered
// and pinned-with-delta interactive charts in Dark & Light themes when
// APERTURE_CHART_PROOF_DIR is set.
func TestRenderInteractiveChartProofPNGs(t *testing.T) {
	outDir := os.Getenv("APERTURE_CHART_PROOF_DIR")
	if outDir == "" {
		t.Skip("set APERTURE_CHART_PROOF_DIR to emit rendered PNG proof screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	const w, h = 680, 340
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Fatalf("headless.NewWindow: %v", err)
	}
	defer win.Release()

	multiSpec := plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: "Airfoil Polar Lab (Re=3e6, M=0.72 | Best: NACA 2412)",
		XAxis: plot.AxisSpec{Label: "Alpha", Unit: "deg"},
		YAxis: plot.AxisSpec{Label: "Section Cl"},
		Series: []plot.SeriesData{
			{Name: "NACA 0012 (L/D=62)", X: []float64{-4, -2, 0, 2, 4, 6, 8, 10, 12}, Y: []float64{-0.42, -0.21, 0.0, 0.22, 0.44, 0.66, 0.87, 1.05, 1.18}},
			{Name: "NACA 2412 (L/D=78)", X: []float64{-4, -2, 0, 2, 4, 6, 8, 10, 12}, Y: []float64{-0.18, 0.03, 0.24, 0.46, 0.68, 0.90, 1.11, 1.29, 1.40}},
			{Name: "SC(2)-0714 (L/D=84)", X: []float64{-4, -2, 0, 2, 4, 6, 8, 10, 12}, Y: []float64{-0.05, 0.16, 0.37, 0.59, 0.81, 1.02, 1.22, 1.38, 1.46}},
		},
	}

	probe := multiSpec
	probe.Width = w
	probe.Height = h - 34 - 26
	lo, hi := -0.42-0.05*1.88, 1.46+0.12*1.88
	probe.YAxis.Min = &lo
	probe.YAxis.Max = &hi
	lay := plot.ComputeLayout(probe)
	hoverPt := f32.Pt(float32(lay.MapX(8, probe.XAxis)), float32(lay.MapY(1.11, probe.YAxis)+34))

	scenarios := []struct {
		name  string
		dark  bool
		pin   bool
		hover bool
	}{
		{"chart_hover_dark.png", true, false, true},
		{"chart_pin_delta_dark.png", true, true, true},
		{"chart_hover_light.png", false, false, true},
		{"chart_pin_delta_light.png", false, true, true},
	}

	for _, sc := range scenarios {
		th := theme.New()
		if !sc.dark {
			th.ToggleTheme()
		}
		var st State
		if sc.pin {
			st.PinAt(0, 0.24, 1, true)
		}
		if sc.hover {
			st.SetHover(hoverPt)
		}

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(w, h)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		LayoutInteractive(gtx, th, &st, multiSpec)
		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", sc.name, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", sc.name, err)
		}
		outPath := filepath.Join(outDir, sc.name)
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			_ = f.Close()
			t.Fatalf("png.Encode(%s): %v", outPath, err)
		}
		_ = f.Close()
		t.Logf("rendered %s", outPath)
	}
}
