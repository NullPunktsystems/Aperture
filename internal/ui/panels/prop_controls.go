package panels

import (
	"fmt"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type propTypeOption struct {
	id    string
	label string
}

var propulsionTypeOptions = [5]propTypeOption{
	{id: "electric", label: "Electric+BEMT"},
	{id: "piston_prop", label: "Piston+BEMT"},
	{id: "turboprop", label: "Turboprop"},
	{id: "turbofan", label: "Turbofan/Jet"},
	{id: "rocket", label: "Rocket"},
}

func activePropTypeIndex(pr app.LivePropState) int {
	switch {
	case pr.IsElectric || pr.PropType == "electric":
		return 0
	case pr.IsPiston || pr.PropType == "piston_prop":
		return 1
	case pr.PropType == "turboprop":
		return 2
	case pr.IsRocket || pr.PropType == "rocket":
		return 4
	default:
		return 3
	}
}

func propulsionTypeSelectorToolbar(gtx layout.Context, th *theme.Theme, ctrl *app.Controller, clicks *[5]widget.Clickable, pr app.LivePropState) layout.Dimensions {
	activeIdx := activePropTypeIndex(pr)
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return toolbarLabel(gtx, th, "Type")
		}),
	}
	for i := 0; i < len(propulsionTypeOptions); i++ {
		idx := i
		opt := propulsionTypeOptions[idx]
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &clicks[idx], opt.label, activeIdx == idx, func() {
					ctrl.SetPropulsionType(opt.id)
				})
			})
		}))
	}
	return flatToolbar(gtx, th, 26, children...)
}

func propulsionMetricsForState(pr app.LivePropState, m *model.AircraftModel) [][2]string {
	altOpStr := "SL"
	if pr.AltM >= 50 {
		altOpStr = fmt.Sprintf("%.1f km", pr.AltM/1000.0)
	}
	if pr.IsElectric {
		return [][2]string{
			{"Thrust", fmt.Sprintf("%.1f N (%.3f kN)", pr.NetThrustKN*1000.0, pr.NetThrustKN)},
			{"Shaft Power", fmt.Sprintf("%.2f kW", pr.ShaftPowerKW)},
			{"Prop Efficiency", fmt.Sprintf("%.1f%%", pr.PropEff*100.0)},
			{"Battery Pack", fmt.Sprintf("%.1f V | %.1f A | SoC %.0f%%", pr.BatteryVoltV, pr.BatteryCurrA, pr.BatterySoC*100.0)},
			{"Operating Point", fmt.Sprintf("M %.2f | %s | %s", pr.Mach, altOpStr, shortEngineLabel(pr.EngineName))},
		}
	}
	if pr.IsRocket {
		return [][2]string{
			{"Thrust", fmt.Sprintf("%.1f N (%.2f kN)", pr.NetThrustKN*1000.0, pr.NetThrustKN)},
			{"Specific Impulse", fmt.Sprintf("%.1f s", pr.RocketIspS)},
			{"Propellant Flow", fmt.Sprintf("%.3f kg/s", pr.FuelFlowKgS)},
			{"Est. Burn Time", fmt.Sprintf("%.1f s", pr.RocketBurnS)},
			{"Operating Point", fmt.Sprintf("M %.2f | %s | %s", pr.Mach, altOpStr, shortEngineLabel(pr.EngineName))},
		}
	}
	if pr.IsPiston {
		return [][2]string{
			{"Thrust", fmt.Sprintf("%.1f N (%.2f kN)", pr.NetThrustKN*1000.0, pr.NetThrustKN)},
			{"Shaft Power", fmt.Sprintf("%.1f kW", pr.ShaftPowerKW)},
			{"Prop Efficiency", fmt.Sprintf("%.1f%%", pr.PropEff*100.0)},
			{"Fuel Flow / TSFC", fmt.Sprintf("%.4f kg/s (%.1f g/kNs)", pr.FuelFlowKgS, pr.TSFCgPerKNs)},
			{"Operating Point", fmt.Sprintf("M %.2f | %s | %s", pr.Mach, altOpStr, shortEngineLabel(pr.EngineName))},
		}
	}
	abTag := "DRY"
	if pr.ABActive {
		abTag = "MAX AB"
	}
	bprStr, oprStr, t4Str := "-", "-", "-"
	if m != nil && len(m.Propulsion) > 0 {
		ps := m.Propulsion[0]
		if ps.BypassRatio > 0 {
			bprStr = fmt.Sprintf("%.2f", ps.BypassRatio)
		}
		if ps.OPR > 0 {
			oprStr = fmt.Sprintf("%.1f : 1", ps.OPR)
		}
		if ps.TITMaxK > 0 {
			t4Str = fmt.Sprintf("%.0f K", ps.TITMaxK)
		}
	}
	for _, st := range pr.Stations {
		if st.StationID == "4" || st.StationID == "04" {
			t4Str = fmt.Sprintf("%.0f K", st.Tt)
			break
		}
	}
	return [][2]string{
		{"Thrust", fmt.Sprintf("%.1f kN (%s)", pr.NetThrustKN, abTag)},
		{"TSFC", fmt.Sprintf("%.1f g/kNs (%.3f kg/s)", pr.TSFCgPerKNs, pr.FuelFlowKgS)},
		{"BPR", bprStr},
		{"OPR", oprStr},
		{"T4 (Turbine Inlet)", t4Str},
		{"Operating Point", fmt.Sprintf("M %.2f | %s | %s", pr.Mach, altOpStr, shortEngineLabel(pr.EngineName))},
	}
}

func propulsionSizingRows(th *theme.Theme, ctrl *app.Controller, pr app.LivePropState, m *model.AircraftModel, sliders map[string]*widget.Float, solidClk *widget.Clickable) []layout.Widget {
	getSlider := func(key string) *widget.Float {
		fl, ok := sliders[key]
		if !ok {
			fl = new(widget.Float)
			sliders[key] = fl
		}
		return fl
	}
	var spec model.PropulsionSpec
	if m != nil && len(m.Propulsion) > 0 {
		spec = m.Propulsion[0]
	}
	var rows []layout.Widget
	switch {
	case pr.IsElectric || pr.PropType == "electric":
		pwr := spec.PowerW
		if pwr <= 0 {
			pwr = 1200.0
		}
		diam := spec.PropDiamM
		if diam <= 0 {
			diam = 0.36
		}
		blades := spec.PropBlades
		if blades < 2 {
			blades = 2
		}
		capAh := spec.BatteryCapacityAh
		if capAh <= 0 {
			capAh = 10.0
		}
		cells := spec.BatteryCellsS
		if cells < 3 {
			cells = 6
		}
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_pwr")
				components.SetSliderNorm(fl, pwr, 100.0, 25000.0)
				d, ch := components.PropRowSlider(gtx, th, "Motor Power", fmt.Sprintf("%.0f W", pwr), false, fl)
				if ch {
					v := components.SliderValue(fl, 100.0, 25000.0)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PowerW = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_diam")
				components.SetSliderNorm(fl, diam, 0.15, 2.50)
				d, ch := components.PropRowSlider(gtx, th, "Prop Diameter", fmt.Sprintf("%.2f m", diam), true, fl)
				if ch {
					v := components.SliderValue(fl, 0.15, 2.50)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropDiamM = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_blades")
				components.SetSliderNorm(fl, float64(blades), 2.0, 6.0)
				d, ch := components.PropRowSlider(gtx, th, "Prop Blades", fmt.Sprintf("%d", blades), false, fl)
				if ch {
					v := int(components.SliderValue(fl, 2.0, 6.0) + 0.5)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropBlades = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_cap")
				components.SetSliderNorm(fl, capAh, 1.0, 100.0)
				d, ch := components.PropRowSlider(gtx, th, "Battery Capacity", fmt.Sprintf("%.1f Ah", capAh), true, fl)
				if ch {
					v := components.SliderValue(fl, 1.0, 100.0)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.BatteryCapacityAh = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_cells")
				components.SetSliderNorm(fl, float64(cells), 3.0, 24.0)
				d, ch := components.PropRowSlider(gtx, th, "Battery Cells", fmt.Sprintf("%dS", cells), false, fl)
				if ch {
					v := int(components.SliderValue(fl, 3.0, 24.0) + 0.5)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.BatteryCellsS = v })
				}
				return d
			},
		)
	case pr.IsPiston || pr.PropType == "piston_prop":
		pwr := spec.PowerW
		if pwr <= 0 {
			pwr = 119312.0
		}
		diam := spec.PropDiamM
		if diam <= 0 {
			diam = 1.90
		}
		blades := spec.PropBlades
		if blades < 2 {
			blades = 2
		}
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_pist_pwr")
				components.SetSliderNorm(fl, pwr, 5000.0, 400000.0)
				d, ch := components.PropRowSlider(gtx, th, "Rated Power", fmt.Sprintf("%.1f kW", pwr/1000.0), false, fl)
				if ch {
					v := components.SliderValue(fl, 5000.0, 400000.0)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PowerW = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_pist_diam")
				components.SetSliderNorm(fl, diam, 0.40, 3.20)
				d, ch := components.PropRowSlider(gtx, th, "Prop Diameter", fmt.Sprintf("%.2f m", diam), true, fl)
				if ch {
					v := components.SliderValue(fl, 0.40, 3.20)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropDiamM = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_pist_blades")
				components.SetSliderNorm(fl, float64(blades), 2.0, 6.0)
				d, ch := components.PropRowSlider(gtx, th, "Prop Blades", fmt.Sprintf("%d", blades), false, fl)
				if ch {
					v := int(components.SliderValue(fl, 2.0, 6.0) + 0.5)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropBlades = v })
				}
				return d
			},
		)
	case pr.IsRocket || pr.PropType == "rocket":
		isp := spec.IspS
		if isp <= 0 {
			isp = 245.0
		}
		burn := spec.BurnTimeS
		if burn <= 0 {
			burn = 12.0
		}
		pmass := spec.PropMassKg
		if pmass <= 0 {
			pmass = 12.5
		}
		solid := spec.IsSolid
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_rk_isp")
				components.SetSliderNorm(fl, isp, 150.0, 460.0)
				d, ch := components.PropRowSlider(gtx, th, "Specific Impulse", fmt.Sprintf("%.0f s", isp), false, fl)
				if ch {
					v := components.SliderValue(fl, 150.0, 460.0)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.IspS = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_rk_burn")
				components.SetSliderNorm(fl, burn, 1.0, 180.0)
				d, ch := components.PropRowSlider(gtx, th, "Burn Time", fmt.Sprintf("%.1f s", burn), true, fl)
				if ch {
					v := components.SliderValue(fl, 1.0, 180.0)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.BurnTimeS = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_rk_mass")
				components.SetSliderNorm(fl, pmass, 0.2, 500.0)
				d, ch := components.PropRowSlider(gtx, th, "Propellant Mass", fmt.Sprintf("%.1f kg", pmass), false, fl)
				if ch {
					v := components.SliderValue(fl, 0.2, 500.0)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropMassKg = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				lbl := "Liquid Bipropellant"
				if solid {
					lbl = "Solid Grain"
				}
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, solidClk, "Grain Mode: "+lbl, solid, func() {
						ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.IsSolid = !ps.IsSolid })
					})
				})
			},
		)
	}
	return rows
}

func (p *IDEPropertyGridPanel) discreteMassItemRows(th *theme.Theme, m *model.AircraftModel) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CompactActionButton(gtx, th, p.click("mass_add_item"), "+ Add Mass Item", false, th.Pal.AccentPrimary, func() {
					defaultCG := m.Ref.MRCCAD
					if defaultCG.X == 0 && defaultCG.Y == 0 && defaultCG.Z == 0 {
						defaultCG = math3d.Vec3{X: 0.5, Y: 0, Z: 0}
					}
					c.AddMassItem(fmt.Sprintf("Battery / Payload %d", len(m.MassItems)+1), "payload", 1.0, 0.0, defaultCG)
				})
			})
		},
	}
	for i, item := range m.MassItems {
		idx := i
		it := item
		key := fmt.Sprintf("mi_%d_%s", idx, strings.ReplaceAll(it.ID, " ", "_"))
		maxKg := 50.0
		if it.MassKg > 25.0 {
			maxKg = it.MassKg * 2.0
		}
		maxFuelKg := 50.0
		if it.FuelMassKg > 25.0 {
			maxFuelKg = it.FuelMassKg * 2.0
		}
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return components.PropRowText(gtx, th, it.Name, fmt.Sprintf("%.2f kg", it.MassKg+it.FuelMassKg), false)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.CompactActionButton(gtx, th, p.click(key+"_del"), "Delete", false, th.Pal.StatusCritical, func() {
								c.DeleteMassItem(idx)
							})
						}),
					)
				})
			},
			p.flyoutSliderRow(th, key+"_dry", "Dry Mass (kg)", fmt.Sprintf("%.2f kg", it.MassKg), it.MassKg, 0.0, maxKg, func(v float64) {
				next := it
				next.MassKg = v
				c.UpdateMassItem(idx, next)
			}),
			p.flyoutSliderRow(th, key+"_fuel", "Fuel / Wet (kg)", fmt.Sprintf("%.2f kg", it.FuelMassKg), it.FuelMassKg, 0.0, maxFuelKg, func(v float64) {
				next := it
				next.FuelMassKg = v
				c.UpdateMassItem(idx, next)
			}),
			p.flyoutSliderRow(th, key+"_cgx", "CG X (m)", fmt.Sprintf("%+.2f m", it.CGCAD.X), it.CGCAD.X, -5.0, 25.0, func(v float64) {
				next := it
				next.CGCAD.X = v
				c.UpdateMassItem(idx, next)
			}),
			p.flyoutSliderRow(th, key+"_cgy", "CG Y (m)", fmt.Sprintf("%+.2f m", it.CGCAD.Y), it.CGCAD.Y, -10.0, 10.0, func(v float64) {
				next := it
				next.CGCAD.Y = v
				c.UpdateMassItem(idx, next)
			}),
			p.flyoutSliderRow(th, key+"_cgz", "CG Z (m)", fmt.Sprintf("%+.2f m", it.CGCAD.Z), it.CGCAD.Z, -5.0, 5.0, func(v float64) {
				next := it
				next.CGCAD.Z = v
				c.UpdateMassItem(idx, next)
			}),
		)
	}
	return rows
}
