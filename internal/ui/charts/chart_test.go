package charts_test

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"image/png"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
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
	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		dims := charts.Layout(testContext(520, 240), th, spec)
		if dims.Size != image.Pt(520, 240) {
			t.Errorf("Layout(dark=%v) size = %v, want (520,240)", dark, dims.Size)
		}
	}
}

func TestYAxisAutoHeadroomAndLayoutNonPanic(t *testing.T) {
	specs := []plot.PlotSpec{
		{Kind: plot.KindLine, Title: "Empty Spec"},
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
	}

	sizes := [][2]int{{40, 40}, {160, 120}, {640, 320}}
	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		for _, sz := range sizes {
			for _, sp := range specs {
				dims := charts.Layout(testContext(sz[0], sz[1]), th, sp)
				if dims.Size != image.Pt(sz[0], sz[1]) {
					t.Fatalf("Layout(%q, dark=%v, %v) returned %v", sp.Title, dark, sz, dims.Size)
				}
			}
		}
	}
}

func TestPointerHoverPinDeltaUnpinAndLeaveCancel(t *testing.T) {
	th := theme.New()
	var router input.Router
	var state charts.State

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
		charts.LayoutInteractive(gtx, th, &state, spec)
		router.Frame(&ops)
	}

	probeSpec := spec
	probeSpec.Width = w
	probeSpec.Height = h - 34 - 26
	lo, hi := -0.32-0.05*1.52, 1.20+0.12*1.52
	probeSpec.YAxis.Min = &lo
	probeSpec.YAxis.Max = &hi
	lay := plot.ComputeLayout(probeSpec)
	ptA0 := f32.Pt(float32(lay.MapX(0, probeSpec.XAxis)), float32(lay.MapY(0.08, probeSpec.YAxis)+34))
	ptA8 := f32.Pt(float32(lay.MapX(8, probeSpec.XAxis)), float32(lay.MapY(0.88, probeSpec.YAxis)+34))

	runFrame()

	router.Queue(pointer.Event{Kind: pointer.Move, Position: ptA0})
	runFrame()
	hovering, hSnap, pinned, _ := state.Snapshot()
	if !hovering || !hSnap.Valid || hSnap.AnchorX != 0 {
		t.Fatalf("after Move(ptA0): hovering=%v snap=%+v, want AnchorX=0", hovering, hSnap)
	}
	if pinned {
		t.Fatalf("expected not pinned before click")
	}

	router.Queue(
		pointer.Event{Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: ptA0},
		pointer.Event{Kind: pointer.Release, Buttons: pointer.ButtonPrimary, Position: ptA0},
	)
	runFrame()
	_, _, pinned, pSnap := state.Snapshot()
	if !pinned || !pSnap.Valid || pSnap.AnchorX != 0 || pSnap.AnchorY != 0.08 {
		t.Fatalf("after Press(ptA0): pinned=%v pinSnap=%+v, want (0, 0.08)", pinned, pSnap)
	}

	router.Queue(pointer.Event{Kind: pointer.Move, Position: ptA8})
	runFrame()
	hovering, hSnap, pinned, pSnap = state.Snapshot()
	if !hovering || !pinned || hSnap.AnchorX != 8 {
		t.Fatalf("after Move(ptA8): hovering=%v pinned=%v hSnap=%+v", hovering, pinned, hSnap)
	}
	delta := charts.ComputeDelta(pSnap, hSnap)
	if !delta.Valid || math.Abs(delta.DX-8.0) > 1e-6 || math.Abs(delta.DY-0.80) > 1e-6 {
		t.Fatalf("unexpected delta: %+v, want DX=8, DY=0.80", delta)
	}
	if !delta.HasSlope || math.Abs(delta.Slope-0.10) > 1e-6 {
		t.Fatalf("unexpected slope: %+v, want 0.10", delta)
	}

	router.Queue(pointer.Event{Kind: pointer.Leave, Position: ptA8})
	runFrame()
	hovering, _, pinned, _ = state.Snapshot()
	if hovering || !pinned {
		t.Errorf("after Leave: hovering=%v pinned=%v, want false/true", hovering, pinned)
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

func TestEdgeCasesEmptyOnePointNaNAndLongSeriesNames(t *testing.T) {
	th := theme.New()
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
	}

	for _, sp := range edgeSpecs {
		var st charts.State
		st.SetHover(f32.Pt(200, 150))
		st.PinAt(0, 0.1, 0, true)
		for _, sz := range [][2]int{{40, 40}, {180, 120}, {520, 260}} {
			dims := charts.LayoutInteractive(testContext(sz[0], sz[1]), th, &st, sp)
			if dims.Size != image.Pt(sz[0], sz[1]) {
				t.Fatalf("LayoutInteractive(%q, %v) returned %v", sp.Title, sz, dims.Size)
			}
		}
	}
}

func TestStateConcurrencyRaceSafety(t *testing.T) {
	th := theme.New()
	var state charts.State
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
		charts.LayoutInteractive(testContext(480, 240), th, &state, spec)
	}
	wg.Wait()
}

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
			{Name: "NACA 0012 (L/D=62)", X: []float64{-4, 0, 4, 8, 12}, Y: []float64{-0.42, 0.0, 0.44, 0.87, 1.18}},
			{Name: "NACA 2412 (L/D=78)", X: []float64{-4, 0, 4, 8, 12}, Y: []float64{-0.18, 0.24, 0.68, 1.11, 1.40}},
		},
	}
	th := theme.New()
	var st charts.State
	st.PinAt(0, 0.24, 1, true)
	st.SetHover(f32.Pt(420, 140))

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(w, h)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
	charts.LayoutInteractive(gtx, th, &st, multiSpec)
	if err := win.Frame(&ops); err != nil {
		t.Fatalf("win.Frame: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := win.Screenshot(img); err != nil {
		t.Fatalf("win.Screenshot: %v", err)
	}
	f, err := os.Create(filepath.Join(outDir, "chart_pin_delta_dark.png"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
}
