package charts

import (
	"image"
	"image/color"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/plot"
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
