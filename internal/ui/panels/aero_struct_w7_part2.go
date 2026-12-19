package panels

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// StructVnTab* constants identify StructVnPanel tabs.
const (
	StructVnTabVn        = 0
	StructVnTabWingbox   = 1
	StructVnTabFSI       = 2
	StructVnTabThermal   = 3
	StructVnTabSizing    = 4
	StructVnTabMaterials = 5
	StructVnTabMassCG    = 6
	StructVnTabHealth    = 7
)

// structW7State holds Wave 7-6 state for UpdateStructuralParams (#103),
// LiveSAWEBreakdown (#78), LiveCGEnvelope (#110), SetOMLArealDensity (#77),
// and EvaluateModelHealth (#109).
type structW7State struct {
	// Structural params (#103)
	paramsOpen      bool
	paramsInited    bool
	catParamsClick  widget.Clickable
	slNLimitPos     widget.Float
	slNLimitNeg     widget.Float
	slFrontSpar     widget.Float
	slRearSpar      widget.Float
	nLimitPos       float64
	nLimitNeg       float64
	frontSparFrac   float64
	rearSparFrac    float64
	applyParamClick widget.Clickable
	paramStatus     string

	// Mass & CG (#77, #78, #110)
	massList       widget.List
	slFusAreal     widget.Float
	slWingAreal    widget.Float
	resetArealClk  widget.Clickable
	chartCGEnv     charts.State
	catArealClick  widget.Clickable
	catSAWEClick   widget.Clickable
	catCGEnvClick  widget.Clickable
	arealOpen      bool
	saweOpen       bool
	cgEnvOpen      bool
	massInited     bool

	// Model Health (#109)
	healthList     widget.List
	healthFilter   int // 0=All, 1=Fail, 2=Warn, 3=Pass
	filterClicks   [4]widget.Clickable
	recheckClick   widget.Clickable
	autoHealthSent bool
}

func (s *structW7State) syncStructParams(ctrl *app.Controller) {
	if s.paramsInited || ctrl == nil || ctrl.Store == nil {
		return
	}
	m := ctrl.Store.Snapshot()
	s.nLimitPos = m.Structure.NLimitPos
	if s.nLimitPos < 1.5 || s.nLimitPos > 15.0 {
		s.nLimitPos = 3.8
	}
	s.nLimitNeg = m.Structure.NLimitNeg
	if s.nLimitNeg > -0.5 || s.nLimitNeg < -10.0 {
		s.nLimitNeg = -1.52
	}
	s.frontSparFrac = m.Structure.FrontSparFrac
	if s.frontSparFrac < 0.05 || s.frontSparFrac > 0.70 {
		s.frontSparFrac = 0.15
	}
	s.rearSparFrac = m.Structure.RearSparFrac
	if s.rearSparFrac < s.frontSparFrac+0.10 || s.rearSparFrac > 0.92 {
		s.rearSparFrac = math.Min(0.92, math.Max(0.65, s.frontSparFrac+0.25))
	}
	s.paramsOpen = true
	s.paramsInited = true
}

func (s *structW7State) layoutStructuralParamRows(th *theme.Theme, ctrl *app.Controller) []layout.Widget {
	if ctrl == nil {
		return nil
	}
	s.syncStructParams(ctrl)
	components.SetSliderNorm(&s.slNLimitPos, s.nLimitPos, 1.5, 15.0)
	components.SetSliderNorm(&s.slNLimitNeg, s.nLimitNeg, -10.0, -0.5)
	components.SetSliderNorm(&s.slFrontSpar, s.frontSparFrac, 0.05, 0.70)
	components.SetSliderNorm(&s.slRearSpar, s.rearSparFrac, 0.20, 0.92)

	busy := ctrl.IsStructuresSizingRunning()
	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, &s.catParamsClick, "Structural Design Parameters", s.paramsOpen, func() {
				s.paramsOpen = !s.paramsOpen
			})
		},
	}
	if !s.paramsOpen {
		return rows
	}

	commitParams := func() {
		if s.rearSparFrac < s.frontSparFrac+0.10 {
			s.rearSparFrac = math.Min(0.92, s.frontSparFrac+0.10)
		}
		if err := ctrl.UpdateStructuralParams(s.nLimitPos, s.nLimitNeg, s.frontSparFrac, s.rearSparFrac); err != nil {
			s.paramStatus = err.Error()
		} else {
			s.paramStatus = fmt.Sprintf("Queued sizing (+%.1f / %.1fg, %.0f%%-%.0f%%c)",
				s.nLimitPos, s.nLimitNeg, s.frontSparFrac*100, s.rearSparFrac*100)
		}
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Pos Limit Load", fmt.Sprintf("+%.1f g", s.nLimitPos), &s.slNLimitPos, s.nLimitPos, 1.5, 15.0)
			if ev.Changed {
				s.nLimitPos = ev.Value
			}
			if ev.DragEnd {
				s.nLimitPos = ev.Value
				commitParams()
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Neg Limit Load", fmt.Sprintf("%.1f g", s.nLimitNeg), &s.slNLimitNeg, s.nLimitNeg, -10.0, -0.5)
			if ev.Changed {
				s.nLimitNeg = ev.Value
			}
			if ev.DragEnd {
				s.nLimitNeg = ev.Value
				commitParams()
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Front Spar", fmt.Sprintf("%.0f%% c", s.frontSparFrac*100), &s.slFrontSpar, s.frontSparFrac, 0.05, 0.70)
			if ev.Changed {
				s.frontSparFrac = ev.Value
				if s.rearSparFrac < s.frontSparFrac+0.10 {
					s.rearSparFrac = math.Min(0.92, s.frontSparFrac+0.10)
				}
			}
			if ev.DragEnd {
				s.frontSparFrac = ev.Value
				commitParams()
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Rear Spar", fmt.Sprintf("%.0f%% c", s.rearSparFrac*100), &s.slRearSpar, s.rearSparFrac, 0.20, 0.92)
			if ev.Changed {
				s.rearSparFrac = math.Max(s.frontSparFrac+0.10, ev.Value)
			}
			if ev.DragEnd {
				s.rearSparFrac = math.Max(s.frontSparFrac+0.10, ev.Value)
				commitParams()
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			lbl := "Apply & Size Wingbox"
			if busy {
				lbl = "Sizing Wingbox..."
			}
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &s.applyParamClick, lbl, components.ButtonPrimary, components.ButtonCompact, false, func() {
					if !busy {
						commitParams()
					}
				})
			})
		},
	)
	if s.paramStatus != "" {
		msg := s.paramStatus
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Sizing Status", msg, false)
		})
	}
	return rows
}

// BuildCGEnvelopePlotSpec constructs the interactive CG-burn envelope chart (#110).
func BuildCGEnvelopePlotSpec(env mass.CGEnvelopeReport) (plot.PlotSpec, bool) {
	if len(env.Points) < 2 {
		return plot.PlotSpec{}, false
	}
	xs := make([]float64, 0, len(env.Points))
	ys := make([]float64, 0, len(env.Points))
	minMass, maxMass := env.Points[0].MassKg, env.Points[0].MassKg
	for _, pt := range env.Points {
		xs = append(xs, pt.CGPctMAC*100.0)
		ys = append(ys, pt.MassKg)
		if pt.MassKg < minMass {
			minMass = pt.MassKg
		}
		if pt.MassKg > maxMass {
			maxMass = pt.MassKg
		}
	}
	if maxMass <= minMass {
		maxMass = minMass + 1.0
	}
	series := []plot.SeriesData{
		{Name: "Fuel Burn CG Path", X: xs, Y: ys, Points: true},
	}
	if env.FwdLimitMAC > 0 {
		fwd := env.FwdLimitMAC * 100.0
		series = append(series, plot.SeriesData{
			Name:   fmt.Sprintf("Fwd Limit (%.0f%% MAC)", fwd),
			X:      []float64{fwd, fwd},
			Y:      []float64{minMass, maxMass},
			Dashed: true,
		})
	}
	if env.AftLimitMAC > 0 {
		aft := env.AftLimitMAC * 100.0
		series = append(series, plot.SeriesData{
			Name:   fmt.Sprintf("Aft Limit (%.0f%% MAC)", aft),
			X:      []float64{aft, aft},
			Y:      []float64{minMass, maxMass},
			Dashed: true,
		})
	}
	limStatus := "WITHIN LIMITS"
	if !env.WithinLimits {
		limStatus = "OUT OF LIMITS"
	}
	return plot.PlotSpec{
		Kind: plot.KindLine,
		Title: fmt.Sprintf("CG Burn Envelope (%s | %.1f%% - %.1f%% MAC)",
			limStatus, env.MinCGMAC*100.0, env.MaxCGMAC*100.0),
		XAxis:  plot.AxisSpec{Label: "CG Position", Unit: "% MAC"},
		YAxis:  plot.AxisSpec{Label: "Total Mass", Unit: "kg"},
		Series: series,
	}, true
}

func (p *StructVnPanel) layoutMassCG(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	s := &p.w7
	if !s.massInited {
		s.arealOpen = true
		s.saweOpen = true
		s.cgEnvOpen = true
		s.massInited = true
	}

	fusGm2, wingGm2 := p.ctrl.OMLArealDensity()
	sawe := p.ctrl.LiveSAWEBreakdown()
	env := p.ctrl.LiveCGEnvelope()

	components.SetSliderNorm(&s.slFusAreal, fusGm2, 0.0, 8000.0)
	components.SetSliderNorm(&s.slWingAreal, wingGm2, 0.0, 8000.0)

	fusLabel := "Auto (Shell)"
	if fusGm2 > 0 {
		fusLabel = fmt.Sprintf("%.0f g/m2", fusGm2)
	}
	wingLabel := "Auto (Shell)"
	if wingGm2 > 0 {
		wingLabel = fmt.Sprintf("%.0f g/m2", wingGm2)
	}

	var rows []layout.Widget

	// 1. OML Areal Density Controls (#77)
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &s.catArealClick, "OML Structural Areal Density", s.arealOpen, func() {
			s.arealOpen = !s.arealOpen
		})
	})
	if s.arealOpen {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Fuselage Areal", fusLabel, &s.slFusAreal, fusGm2, 0.0, 8000.0)
				if ev.DragEnd {
					p.ctrl.SetOMLArealDensity(ev.Value, wingGm2)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Wing Areal", wingLabel, &s.slWingAreal, wingGm2, 0.0, 8000.0)
				if ev.DragEnd {
					p.ctrl.SetOMLArealDensity(fusGm2, ev.Value)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &s.resetArealClk, "Reset OML Areal to Auto", components.ButtonSecondary, components.ButtonCompact, false, func() {
						p.ctrl.SetOMLArealDensity(0, 0)
					})
				})
			},
		)
	}

	// 2. SAWE RP-8A Weight, CG & Inertia Breakdown (#78)
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &s.catSAWEClick, "SAWE RP-8A Weight, CG & Inertia", s.saweOpen, func() {
			s.saweOpen = !s.saweOpen
		})
	})
	if s.saweOpen {
		summary := [][2]string{
			{"Total Mass (MTOW)", fmt.Sprintf("%.2f kg", sawe.TotalMassKg)},
			{"Dry / Fuel / Payload", fmt.Sprintf("%.1f / %.1f / %.1f kg", sawe.DryMassKg, sawe.FuelMassKg, sawe.PayloadKg)},
			{"CG (X, Y, Z)", fmt.Sprintf("(%.3f, %.3f, %.3f) m (%.1f%% MAC)", sawe.CGCAD.X, sawe.CGCAD.Y, sawe.CGCAD.Z, sawe.CGPctMAC*100.0)},
			{"Inertia (Ixx, Iyy, Izz)", fmt.Sprintf("%.1f / %.1f / %.1f kg*m2", sawe.IxxKgM2, sawe.IyyKgM2, sawe.IzzKgM2)},
		}
		for idx, kv := range summary {
			k, v, even := kv[0], kv[1], idx%2 == 1
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, k, v, even)
			})
		}
		if len(sawe.Groups) > 0 {
			grpRows := make([][]components.TableCell, 0, len(sawe.Groups))
			for _, g := range sawe.Groups {
				grpRows = append(grpRows, []components.TableCell{
					{Text: g.Group},
					{Text: fmt.Sprintf("%.2f kg", g.MassKg)},
					{Text: fmt.Sprintf("%.1f%%", g.PctMTOW)},
					{Text: fmt.Sprintf("%.3f m", g.CGCAD.X)},
					{Text: fmt.Sprintf("%.1f", g.IyyKgM2)},
				})
			}
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.DenseGridTable(gtx, th,
					[]string{"SAWE Group", "Mass", "% MTOW", "X_CG", "Iyy"},
					[]float32{1.2, 0.85, 0.75, 0.8, 0.8},
					grpRows,
				)
			})
		}
		if len(sawe.Rows) > 0 {
			limit := min(len(sawe.Rows), 18)
			itemRows := make([][]components.TableCell, 0, limit)
			for i := 0; i < limit; i++ {
				it := sawe.Rows[i]
				itemRows = append(itemRows, []components.TableCell{
					{Text: it.Name},
					{Text: it.Source},
					{Text: fmt.Sprintf("%.2f kg", it.MassKg)},
					{Text: fmt.Sprintf("%.1f%%", it.PctMTOW)},
					{Text: fmt.Sprintf("%.3f m", it.CGCAD.X)},
				})
			}
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.DenseGridTable(gtx, th,
					[]string{"Item", "Source", "Mass", "% MTOW", "X_CG"},
					[]float32{1.4, 0.9, 0.8, 0.7, 0.8},
					itemRows,
				)
			})
		}
	}

	// 3. CG-Burn Envelope (#110)
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &s.catCGEnvClick, "Fuel/Payload CG-Burn Envelope", s.cgEnvOpen, func() {
			s.cgEnvOpen = !s.cgEnvOpen
		})
	})
	if s.cgEnvOpen {
		status := "WITHIN LIMITS"
		if !env.WithinLimits {
			status = "OUT OF LIMITS"
		}
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Envelope Status", status, false)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "CG Range (% MAC)",
					fmt.Sprintf("%.1f%% .. %.1f%% (Limits %.0f%% .. %.0f%%)",
						env.MinCGMAC*100.0, env.MaxCGMAC*100.0, env.FwdLimitMAC*100.0, env.AftLimitMAC*100.0), true)
			},
		)
	}

	cgSpec, hasCGChart := BuildCGEnvelopePlotSpec(env)
	s.massList.Axis = layout.Vertical
	if !hasCGChart {
		return s.massList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(0.60, func(gtx layout.Context) layout.Dimensions {
			return s.massList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
		layout.Flexed(0.40, func(gtx layout.Context) layout.Dimensions {
			return charts.LayoutInteractive(gtx, th, &s.chartCGEnv, cgSpec)
		}),
	)
}

// FilterHealthItems returns ModelHealthItems matching filterIdx (0=All, 1=Fail, 2=Warn, 3=Pass).
func FilterHealthItems(items []app.ModelHealthItem, filterIdx int) []app.ModelHealthItem {
	if filterIdx == 0 {
		return items
	}
	var want app.HealthSeverity
	switch filterIdx {
	case 1:
		want = app.HealthFail
	case 2:
		want = app.HealthWarn
	case 3:
		want = app.HealthPass
	default:
		return items
	}
	out := make([]app.ModelHealthItem, 0, len(items))
	for _, it := range items {
		if it.Severity == want {
			out = append(out, it)
		}
	}
	return out
}

func (p *StructVnPanel) layoutModelHealth(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	s := &p.w7
	rep, hasRep := p.ctrl.LastModelHealthSnapshot()
	busy := p.ctrl.IsModelHealthRunning()
	if !hasRep && !s.autoHealthSent && !busy {
		s.autoHealthSent = true
		p.ctrl.StartModelHealthCheckAsync()
	}

	filterLabels := [4]string{"All", "Fail", "Warn", "Pass"}
	filtered := FilterHealthItems(rep.Items, s.healthFilter)

	tableRows := make([][]components.TableCell, 0, len(filtered))
	for _, it := range filtered {
		tone := components.ToneNominal
		switch it.Severity {
		case app.HealthFail:
			tone = components.ToneCritical
		case app.HealthWarn:
			tone = components.ToneCaution
		}
		detail := it.Detail
		if it.Remediation != "" {
			detail += " | Fix: " + it.Remediation
		}
		tableRows = append(tableRows, []components.TableCell{
			{Text: it.ID},
			{Text: it.Category},
			{Text: string(it.Severity), IsBadge: true, Tone: tone},
			{Text: it.Title},
			{Text: detail},
		})
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			tb := make([]layout.FlexChild, 0, 7)
			for i := 0; i < 4; i++ {
				idx := i
				tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &s.filterClicks[idx], filterLabels[idx], s.healthFilter == idx, func() {
							s.healthFilter = idx
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}))
			}
			summary := "Running health audit..."
			if hasRep {
				summary = rep.Summary
			}
			btnLbl := "Re-Check"
			if busy {
				btnLbl = "Checking..."
			}
			tb = append(tb,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return toolbarLabel(gtx, th, summary)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &s.recheckClick, btnLbl, false, func() {
						if !busy {
							p.ctrl.StartModelHealthCheckAsync()
						}
					})
				}),
			)
			return flatToolbar(gtx, th, 26, tb...)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if !hasRep {
				return textLinesPanel(gtx, th, []string{"Running Pre-Flight / Pre-Export Model Health Checklist..."})
			}
			if len(tableRows) == 0 {
				return textLinesPanel(gtx, th, []string{"No checklist items match the active filter."})
			}
			s.healthList.Axis = layout.Vertical
			return s.healthList.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return components.DenseGridTable(gtx, th,
					[]string{"Check ID", "Category", "Status", "Title", "Detail & Remediation"},
					[]float32{0.95, 0.7, 0.6, 1.15, 2.2},
					tableRows,
				)
			})
		}),
	)
}
