package panels

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func (p *MissionPanel) layoutSplitPane(gtx layout.Context, leftW layout.Widget, rightW layout.Widget) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Dp(unit.Dp(268))
			if w > gtx.Constraints.Max.X/2 {
				w = gtx.Constraints.Max.X / 2
			}
			gtx.Constraints.Min.X = w
			gtx.Constraints.Max.X = w
			return leftW(gtx)
		}),
		layout.Flexed(1, rightW),
	)
}

func (p *MissionPanel) layoutMissionTab(gtx layout.Context, th *theme.Theme, snap MissionPanelSnapshot) layout.Dimensions {
	p.mu.RLock()
	mode := p.propMode
	cruiseAlt := p.cruiseAltM
	cruiseMach := p.cruiseMach
	maxPay := p.maxPayloadKg
	maxFuel := p.maxFuelKg
	battWh := p.batteryWh
	p.mu.RUnlock()

	components.SetSliderNorm(&p.slCruiseAlt, cruiseAlt, 0, 18000)
	components.SetSliderNorm(&p.slCruiseMach, cruiseMach, 0.05, 1.80)
	components.SetSliderNorm(&p.slMaxPayload, maxPay, 0, 5000)
	components.SetSliderNorm(&p.slMaxFuel, maxFuel, 0, 10000)
	components.SetSliderNorm(&p.slBatteryWh, battWh, 50, 20000)

	modeLabel := "Fuel (Breguet)"
	if mode == mission.PropElectric {
		modeLabel = "Electric UAV"
	}

	left := func(gtx layout.Context) layout.Dimensions {
		rows := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Mission Profile", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowEnum(gtx, th, &p.propEnum, "Propulsion", modeLabel, []string{"Fuel (Breguet)", "Electric UAV"}, false, func(sel string) {
					p.mu.Lock()
					if sel == "Electric UAV" {
						p.propMode = mission.PropElectric
					} else {
						p.propMode = mission.PropFuel
					}
					p.mu.Unlock()
					p.TriggerRecompute()
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Cruise Alt", fmt.Sprintf("%.0f m", cruiseAlt), &p.slCruiseAlt, cruiseAlt, 0, 18000)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.cruiseAltM = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Cruise Mach", fmt.Sprintf("M %.2f", cruiseMach), &p.slCruiseMach, cruiseMach, 0.05, 1.80)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.cruiseMach = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Payload", fmt.Sprintf("%.0f kg", maxPay), &p.slMaxPayload, maxPay, 0, 5000)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.maxPayloadKg = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
		}
		if mode == mission.PropElectric {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Battery Energy", fmt.Sprintf("%.0f Wh", battWh), &p.slBatteryWh, battWh, 50, 20000)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.batteryWh = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			})
		} else {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Fuel", fmt.Sprintf("%.0f kg", maxFuel), &p.slMaxFuel, maxFuel, 0, 10000)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.maxFuelKg = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			})
		}
		if snap.MissionValid {
			m := snap.Mission
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, "Field & Climb", true, nil)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Cruise L/D", fmt.Sprintf("%.1f", m.CruiseLD), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Takeoff Dist", fmt.Sprintf("%.0f m", m.Field.TakeoffDistM), true)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Landing Dist", fmt.Sprintf("%.0f m", m.Field.LandingDistM), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Abs Ceiling", fmt.Sprintf("%.0f m", m.AbsoluteCeilingM), true)
				},
			)
		}
		p.ctrlList.Axis = layout.Vertical
		return p.ctrlList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	right := func(gtx layout.Context) layout.Dimensions {
		if !snap.MissionValid {
			return textLinesPanel(gtx, th, []string{"Computing mission performance..."})
		}
		var prX, prY []float64
		for _, pt := range snap.Mission.PayloadRange {
			prX = append(prX, pt.RangeM/1000.0)
			prY = append(prY, pt.PayloadKg)
		}
		var clAlt, clROC []float64
		for _, cp := range snap.Mission.ClimbProfile {
			clAlt = append(clAlt, cp.AltM/1000.0)
			clROC = append(clROC, cp.ROCMS)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return charts.LayoutInteractive(gtx, th, &p.chartPayloadRange, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: "Payload-Range Diagram",
					XAxis: plot.AxisSpec{Label: "Range", Unit: "km"},
					YAxis: plot.AxisSpec{Label: "Payload", Unit: "kg"},
					Series: []plot.SeriesData{
						{Name: "Payload-Range", X: prX, Y: prY},
					},
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return charts.LayoutInteractive(gtx, th, &p.chartClimb, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: "Best Rate of Climb vs Altitude",
					XAxis: plot.AxisSpec{Label: "Altitude", Unit: "km"},
					YAxis: plot.AxisSpec{Label: "ROC", Unit: "m/s"},
					Series: []plot.SeriesData{
						{Name: "Max ROC", X: clAlt, Y: clROC},
					},
				})
			}),
		)
	}

	return p.layoutSplitPane(gtx, left, right)
}

func (p *MissionPanel) layoutRocketTab(gtx layout.Context, th *theme.Theme, snap MissionPanelSnapshot) layout.Dimensions {
	p.mu.RLock()
	dryMass := p.rocketDryKg
	railLen := p.railLenM
	launchAng := p.launchAngDeg
	importing := p.importing
	p.mu.RUnlock()

	components.SetSliderNorm(&p.slRocketMass, dryMass, 0.2, 80.0)
	components.SetSliderNorm(&p.slRailLen, railLen, 0.5, 15.0)
	components.SetSliderNorm(&p.slLaunchAngle, launchAng, 60.0, 90.0)

	left := func(gtx layout.Context) layout.Dimensions {
		rows := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Rocket Motor (.eng / .rse)", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Active Motor", snap.MotorStatus, false)
			},
			func(gtx layout.Context) layout.Dimensions {
				lbl := "Import .eng / .rse..."
				if importing {
					lbl = "Importing..."
				}
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.importClk, lbl, components.ButtonSecondary, components.ButtonCompact, false, func() {
						if !importing {
							p.ImportMotorAsync()
						}
					})
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Launch & Vehicle", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Dry Airframe", fmt.Sprintf("%.2f kg", dryMass), &p.slRocketMass, dryMass, 0.2, 80.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.rocketDryKg = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Launch Rail", fmt.Sprintf("%.1f m", railLen), &p.slRailLen, railLen, 0.5, 15.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.railLenM = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Launch Angle", fmt.Sprintf("%.1f deg", launchAng), &p.slLaunchAngle, launchAng, 60.0, 90.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.launchAngDeg = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
		}
		if snap.Motor != nil {
			m := snap.Motor
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Wet / Dry Motor", fmt.Sprintf("%.2f / %.2f kg", m.TotalMassKg, m.DryMassKg), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Peak / Avg Thrust", fmt.Sprintf("%.0f / %.0f N", m.PeakThrustN, m.AvgThrustN), true)
				},
			)
		}
		if snap.RocketValid {
			r := snap.Rocket
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, "Ascent Events", true, nil)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Liftoff TWR", fmt.Sprintf("%.2f", r.LiftoffTWR), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Burnout Alt / M", fmt.Sprintf("%.0f m / M%.2f", r.BurnoutAltM, r.BurnoutMach), true)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Max Accel", fmt.Sprintf("%.1f g", r.MaxAccelG), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Apogee Time", fmt.Sprintf("%.1f s", r.ApogeeTimeS), true)
				},
			)
		}
		p.ctrlList.Axis = layout.Vertical
		return p.ctrlList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	right := func(gtx layout.Context) layout.Dimensions {
		if !snap.RocketValid {
			msg := "Computing sounding rocket ascent..."
			if snap.LastError != "" {
				msg = snap.LastError
			}
			return textLinesPanel(gtx, th, []string{msg})
		}
		var tArr, altArr, machArr []float64
		for _, pt := range snap.Rocket.Samples {
			tArr = append(tArr, pt.TimeS)
			altArr = append(altArr, pt.AltM)
			machArr = append(machArr, pt.Mach)
		}
		var mtArr, mfArr []float64
		if snap.Motor != nil {
			for _, s := range snap.Motor.Samples {
				mtArr = append(mtArr, s.TimeS)
				mfArr = append(mfArr, s.ThrustN)
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return charts.LayoutInteractive(gtx, th, &p.chartRocketAlt, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: fmt.Sprintf("Sounding Rocket Ascent (Apogee %.0f m, Max-Q %.1f kPa)", snap.Rocket.ApogeeAGLM, snap.Rocket.MaxQPa/1000.0),
					XAxis: plot.AxisSpec{Label: "Time", Unit: "s"},
					YAxis: plot.AxisSpec{Label: "Altitude", Unit: "m"},
					Series: []plot.SeriesData{
						{Name: "Altitude (m)", X: tArr, Y: altArr},
					},
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				series := []plot.SeriesData{
					{Name: "Thrust (N)", X: mtArr, Y: mfArr},
				}
				if len(tArr) > 0 && len(machArr) == len(tArr) && len(mtArr) == 0 {
					series = []plot.SeriesData{{Name: "Mach", X: tArr, Y: machArr}}
				}
				return charts.LayoutInteractive(gtx, th, &p.chartRocketThrust, plot.PlotSpec{
					Kind:   plot.KindLine,
					Title:  "Motor Thrust Curve",
					XAxis:  plot.AxisSpec{Label: "Burn Time", Unit: "s"},
					YAxis:  plot.AxisSpec{Label: "Thrust", Unit: "N"},
					Series: series,
				})
			}),
		)
	}

	return p.layoutSplitPane(gtx, left, right)
}

func (p *MissionPanel) layoutVnTab(gtx layout.Context, th *theme.Theme, snap MissionPanelSnapshot) layout.Dimensions {
	p.mu.RLock()
	clMax := p.envCLMax
	nPos := p.envNLimitPos
	nNeg := p.envNLimitNeg
	p.mu.RUnlock()

	components.SetSliderNorm(&p.slEnvCLMax, clMax, 0.8, 2.8)
	components.SetSliderNorm(&p.slEnvNPos, nPos, 2.0, 9.0)
	components.SetSliderNorm(&p.slEnvNNeg, math.Abs(nNeg), 0.5, 4.0)

	left := func(gtx layout.Context) layout.Dimensions {
		rows := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "V-n Envelope Limits", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "CL_max", fmt.Sprintf("%.2f", clMax), &p.slEnvCLMax, clMax, 0.8, 2.8)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.envCLMax = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "N_limit (+)", fmt.Sprintf("+%.1f g", nPos), &p.slEnvNPos, nPos, 2.0, 9.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.envNLimitPos = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "N_limit (-)", fmt.Sprintf("-%.1f g", math.Abs(nNeg)), &p.slEnvNNeg, math.Abs(nNeg), 0.5, 4.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.envNLimitNeg = -ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
		}
		if snap.EnvelopeValid && len(snap.Envelope.Vn.Corners) > 0 {
			tableRows := make([][]components.TableCell, 0, len(snap.Envelope.Vn.Corners))
			for _, c := range snap.Envelope.Vn.Corners {
				tableRows = append(tableRows, []components.TableCell{
					{Text: c.Name},
					{Text: fmt.Sprintf("%.0f m/s", c.VEAS)},
					{Text: fmt.Sprintf("%+.2fg", c.Nz)},
				})
			}
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, "Corner Load Cases", true, nil)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.DenseGridTable(gtx, th,
						[]string{"Case", "V_EAS", "Nz"},
						[]float32{1.0, 0.9, 0.8},
						tableRows,
					)
				},
			)
		}
		p.ctrlList.Axis = layout.Vertical
		return p.ctrlList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	right := func(gtx layout.Context) layout.Dimensions {
		if !snap.EnvelopeValid {
			return textLinesPanel(gtx, th, []string{"Computing V-n flight envelope..."})
		}
		vn := snap.Envelope.Vn
		var xPos, yPos, xNeg, yNeg, gxPos, gyPos, gxNeg, gyNeg []float64
		for _, pt := range vn.ManeuverPos {
			xPos = append(xPos, pt[0])
			yPos = append(yPos, pt[1])
		}
		for _, pt := range vn.ManeuverNeg {
			xNeg = append(xNeg, pt[0])
			yNeg = append(yNeg, pt[1])
		}
		for _, pt := range vn.GustPos {
			gxPos = append(gxPos, pt[0])
			gyPos = append(gyPos, pt[1])
		}
		for _, pt := range vn.GustNeg {
			gxNeg = append(gxNeg, pt[0])
			gyNeg = append(gyNeg, pt[1])
		}
		return charts.LayoutInteractive(gtx, th, &p.chartVn, plot.PlotSpec{
			Kind:  plot.KindVn,
			Title: fmt.Sprintf("V-n Maneuver & Gust Diagram (+%.1fg / %.1fg)", vn.NMax, vn.NMin),
			XAxis: plot.AxisSpec{Label: "Airspeed (EAS)", Unit: "m/s"},
			YAxis: plot.AxisSpec{Label: "Load Factor Nz", Unit: "g"},
			Series: []plot.SeriesData{
				{Name: "Maneuver (+)", X: xPos, Y: yPos},
				{Name: "Maneuver (-)", X: xNeg, Y: yNeg},
				{Name: "Gust (+)", X: gxPos, Y: gyPos, Dashed: true},
				{Name: "Gust (-)", X: gxNeg, Y: gyNeg, Dashed: true},
			},
		})
	}

	return p.layoutSplitPane(gtx, left, right)
}

func (p *MissionPanel) layoutAltMachTab(gtx layout.Context, th *theme.Theme, snap MissionPanelSnapshot) layout.Dimensions {
	p.mu.RLock()
	clMax := p.envCLMax
	maxMach := p.envMaxMach
	p.mu.RUnlock()

	components.SetSliderNorm(&p.slEnvCLMax, clMax, 0.8, 2.8)
	components.SetSliderNorm(&p.slEnvMaxMach, maxMach, 0.25, 2.50)

	left := func(gtx layout.Context) layout.Dimensions {
		rows := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Alt-Mach Envelope", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "CL_max", fmt.Sprintf("%.2f", clMax), &p.slEnvCLMax, clMax, 0.8, 2.8)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.envCLMax = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Mach Cap", fmt.Sprintf("M %.2f", maxMach), &p.slEnvMaxMach, maxMach, 0.25, 2.50)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.envMaxMach = ev.Value
					p.mu.Unlock()
					p.TriggerRecompute()
				}
				return dims
			},
		}
		if snap.EnvelopeValid {
			e := snap.Envelope
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Thrust Ceiling", fmt.Sprintf("%.0f m", e.CeilingAltM), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Max Mach", fmt.Sprintf("M %.2f", e.MaxAchievableMach), true)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Min Stall EAS", fmt.Sprintf("%.1f m/s", e.MinStallSpeedEAS), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "q_max Limit", fmt.Sprintf("%.1f kPa", e.MaxQPa/1000.0), true)
				},
			)
		}
		p.ctrlList.Axis = layout.Vertical
		return p.ctrlList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	right := func(gtx layout.Context) layout.Dimensions {
		if !snap.EnvelopeValid || len(snap.Envelope.StallCurveMach) < 2 {
			return textLinesPanel(gtx, th, []string{"Computing Altitude-Mach flight envelope..."})
		}
		e := snap.Envelope
		stallKm := make([]float64, len(e.StallCurveAltM))
		upperKm := make([]float64, len(e.UpperCurveAltM))
		for i := range e.StallCurveAltM {
			stallKm[i] = e.StallCurveAltM[i] / 1000.0
		}
		for i := range e.UpperCurveAltM {
			upperKm[i] = e.UpperCurveAltM[i] / 1000.0
		}
		return charts.LayoutInteractive(gtx, th, &p.chartAltMach, plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("Altitude-Mach Flight Envelope (Ceiling %.1f km)", e.CeilingAltM/1000.0),
			XAxis: plot.AxisSpec{Label: "Mach", Unit: "M"},
			YAxis: plot.AxisSpec{Label: "Altitude", Unit: "km"},
			Series: []plot.SeriesData{
				{Name: "1-g Stall Boundary", X: e.StallCurveMach, Y: stallKm},
				{Name: "Thrust / q_max Limit", X: e.UpperCurveMach, Y: upperKm},
			},
		})
	}

	return p.layoutSplitPane(gtx, left, right)
}
