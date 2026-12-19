package panels

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// CGPotatoSubTab renders the interactive Raymer/Roskam CG Loading Excursion
// ("Potato Plot") inside StructVnPanel without modifying aero_struct_part2.go.
type CGPotatoSubTab struct {
	chart     charts.State
	list      widget.List
	slFwdLim  widget.Float
	slAftLim  widget.Float
	slGearDX  widget.Float
	fwdLimPct float64
	aftLimPct float64
	gearDXM   float64
	cachedRev model.RevisionID
	cached    mass.UnifiedMassRollup
	inited    bool
}

func (s *CGPotatoSubTab) ensureInit() {
	if s.inited {
		return
	}
	s.fwdLimPct = 15.0
	s.aftLimPct = 35.0
	s.gearDXM = 0.08
	s.inited = true
}

func (p *StructVnPanel) layoutCGPotato(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.potato == nil {
		p.potato = &CGPotatoSubTab{}
	}
	s := p.potato
	s.ensureInit()

	var m *model.AircraftModel
	if p.ctrl != nil && p.ctrl.Store != nil {
		m = p.ctrl.Store.Snapshot()
	}
	if m == nil {
		return textLinesPanel(gtx, th, []string{
			"CG Potato Plot unavailable: no active aircraft model.",
		})
	}
	if m.Revision != s.cachedRev || !s.cached.HasMass {
		fusGm2, wingGm2 := p.ctrl.OMLArealDensity()
		s.cached = mass.BuildUnifiedMassRollup(m, nil, mass.RollupOptions{
			OML: mass.OMLMassOptions{
				DefaultFuselageArealGm2: fusGm2,
				DefaultWingArealGm2:     wingGm2,
				IncludeDefaultAutoShell: true,
			},
		})
		s.cachedRev = m.Revision
	}
	rollup := s.cached
	if !rollup.HasMass || rollup.MassModel == nil {
		return textLinesPanel(gtx, th, []string{
			"CG Potato Plot unavailable: active aircraft has no computed mass rollup.",
			"Add wing/fuselage geometry or discrete MassItems to evaluate CG excursion.",
		})
	}

	components.SetSliderNorm(&s.slFwdLim, s.fwdLimPct, 0.0, 40.0)
	components.SetSliderNorm(&s.slAftLim, s.aftLimPct, 10.0, 65.0)
	components.SetSliderNorm(&s.slGearDX, s.gearDXM, -0.50, 0.50)

	fwdLim := s.fwdLimPct / 100.0
	aftLim := math.Max(fwdLim+0.02, s.aftLimPct/100.0)
	potato, err := mass.ComputeCGPotatoPlot(mass.PotatoPlotInput{
		BaseModel:       rollup.MassModel,
		FwdLimitMAC:     fwdLim,
		AftLimitMAC:     aftLim,
		ReserveFuelFrac: 0.10,
		FuelSteps:       8,
		GearDeltaXUpM:   s.gearDXM,
	})
	if err != nil {
		return textLinesPanel(gtx, th, []string{"CG Potato Plot error: " + err.Error()})
	}

	toXY := func(pts []mass.CGExcursionPoint) (xs, ys []float64) {
		xs = make([]float64, 0, len(pts))
		ys = make([]float64, 0, len(pts))
		for _, pt := range pts {
			xs = append(xs, pt.CGPctMAC*100.0)
			ys = append(ys, pt.MassKg)
		}
		return xs, ys
	}

	series := make([]plot.SeriesData, 0, 7)
	if x, y := toXY(potato.FrontToAftArc.Points); len(x) > 0 {
		series = append(series, plot.SeriesData{Name: "Front->Aft Load", X: x, Y: y})
	}
	if x, y := toXY(potato.AftToFrontArc.Points); len(x) > 0 {
		series = append(series, plot.SeriesData{Name: "Aft->Front Load", X: x, Y: y})
	}
	if x, y := toXY(potato.FuelBurnCurve.Points); len(x) > 0 {
		series = append(series, plot.SeriesData{Name: "Fuel Burn", X: x, Y: y})
	}
	if x, y := toXY(potato.BatterySwaps); len(x) > 0 {
		series = append(series, plot.SeriesData{Name: "Battery Swaps", X: x, Y: y, Points: true})
	}
	if x, y := toXY(potato.GearUpPoints); len(x) > 0 {
		series = append(series, plot.SeriesData{Name: "Gear Retracted", X: x, Y: y, Points: true})
	}

	// Vertical forward & aft %MAC stability limit lines spanning [0.9*MinMass, 1.08*MaxMass].
	yLo := math.Max(0, potato.MinMassKg*0.92)
	yHi := math.Max(yLo+1.0, potato.MaxMassKg*1.08)
	series = append(series,
		plot.SeriesData{Name: fmt.Sprintf("Fwd Limit (%.0f%%)", fwdLim*100), X: []float64{fwdLim * 100, fwdLim * 100}, Y: []float64{yLo, yHi}},
		plot.SeriesData{Name: fmt.Sprintf("Aft Limit (%.0f%%)", aftLim*100), X: []float64{aftLim * 100, aftLim * 100}, Y: []float64{yLo, yHi}},
	)

	statusStr := "PASS"
	statusTone := components.ToneNeutral
	if !potato.WithinLimits {
		statusStr = "WARN: CG OUT OF LIMITS"
		statusTone = components.ToneCaution
	}

	fwdStatus, fwdTone := "PASS", components.ToneNeutral
	if potato.FwdMarginMAC < 0 {
		fwdStatus, fwdTone = "WARN", components.ToneCaution
	}
	aftStatus, aftTone := "PASS", components.ToneNeutral
	if potato.AftMarginMAC < 0 {
		aftStatus, aftTone = "WARN", components.ToneCaution
	}

	auditRows := [][]components.TableCell{
		{
			{Text: "BOW"},
			{Text: fmt.Sprintf("%.2f kg", potato.BOW.MassKg)},
			{Text: fmt.Sprintf("%.1f%% MAC", potato.BOW.CGPctMAC*100)},
			{Text: "NOMINAL", Tone: components.ToneNeutral},
		},
		{
			{Text: "Most Forward"},
			{Text: fmt.Sprintf("%.1f%% MAC (%s)", potato.MostFwdCGMAC*100, potato.MostFwdLabel)},
			{Text: fmt.Sprintf("Margin %+.1f%%", potato.FwdMarginMAC*100)},
			{Text: fwdStatus, Tone: fwdTone},
		},
		{
			{Text: "Most Aft"},
			{Text: fmt.Sprintf("%.1f%% MAC (%s)", potato.MostAftCGMAC*100, potato.MostAftLabel)},
			{Text: fmt.Sprintf("Margin %+.1f%%", potato.AftMarginMAC*100)},
			{Text: aftStatus, Tone: aftTone},
		},
		{
			{Text: "Envelope Status"},
			{Text: fmt.Sprintf("Mass %.1f .. %.1f kg", potato.MinMassKg, potato.MaxMassKg)},
			{Text: fmt.Sprintf("Limits %.0f%% .. %.0f%%", fwdLim*100, aftLim*100)},
			{Text: statusStr, Tone: statusTone},
		},
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(0.56, func(gtx layout.Context) layout.Dimensions {
			return charts.LayoutInteractive(gtx, th, &s.chart, plot.PlotSpec{
				Kind:  plot.KindLine,
				Title: fmt.Sprintf("CG Loading Excursion Potato Plot (%s)", statusStr),
				XAxis: plot.AxisSpec{Label: "Center of Gravity", Unit: "%MAC"},
				YAxis: plot.AxisSpec{Label: "Gross Mass", Unit: "kg"},
				Series: series,
			})
		}),
		layout.Flexed(0.44, func(gtx layout.Context) layout.Dimensions {
			rows := []layout.Widget{
				func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, "CG Stability Limits & Gear Shift", true, nil)
				},
				func(gtx layout.Context) layout.Dimensions {
					d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Fwd CG Limit", fmt.Sprintf("%.1f%% MAC", s.fwdLimPct), &s.slFwdLim, s.fwdLimPct, 0.0, 40.0)
					if ev.Changed || ev.DragEnd {
						s.fwdLimPct = ev.Value
					}
					return d
				},
				func(gtx layout.Context) layout.Dimensions {
					d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Aft CG Limit", fmt.Sprintf("%.1f%% MAC", s.aftLimPct), &s.slAftLim, s.aftLimPct, 10.0, 65.0)
					if ev.Changed || ev.DragEnd {
						s.aftLimPct = ev.Value
					}
					return d
				},
				func(gtx layout.Context) layout.Dimensions {
					d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Gear Retract dX", fmt.Sprintf("%+.2f m", s.gearDXM), &s.slGearDX, s.gearDXM, -0.50, 0.50)
					if ev.Changed || ev.DragEnd {
						s.gearDXM = ev.Value
					}
					return d
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.DenseGridTable(gtx, th,
						[]string{"Check", "Value / Case", "Margin / Range", "Status"},
						[]float32{0.9, 1.4, 1.0, 0.9},
						auditRows,
					)
				},
			}
			s.list.Axis = layout.Vertical
			return s.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
	)
}
