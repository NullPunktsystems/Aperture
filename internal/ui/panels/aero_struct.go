package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/charts"
	"github.com/cinderflaer/aerosym/internal/ui/components"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/plot"
)

// AeroDeckPanel displays a smooth Mach slider, quick presets, and crisp KPI tiles for live Aero.
type AeroDeckPanel struct {
	ctrl       *app.Controller
	slMach     widget.Float
	machClicks [4]widget.Clickable
	list       widget.List
}

func (p *AeroDeckPanel) ID() dock.PanelID { return "aero_deck" }
func (p *AeroDeckPanel) Title() string    { return "Aerodynamics" }

func (p *AeroDeckPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	a := p.ctrl.LiveAero
	components.SetSliderNorm(&p.slMach, a.Mach, 0.15, 2.20)

	presets := [4]float64{0.25, 0.85, 1.20, 1.80}
	presetLabels := []string{"0.25", "0.85", "1.20", "1.80"}
	activePreset := -1
	for i, m := range presets {
		if math.Abs(a.Mach-m) < 0.04 {
			activePreset = i
			break
		}
	}

	buffetBadge, buffetTone := "CLEAR", components.ToneNominal
	if a.InBuffet {
		buffetBadge, buffetTone = "BUFFET", components.ToneCaution
	}
	vortBadge, vortTone := "ATTACHED", components.ToneNominal
	if a.VortexBreakdown {
		vortBadge, vortTone = "BREAKDOWN", components.ToneCaution
	}
	sm := 0.0
	if a.CLAlpha > 0.2 {
		sm = -a.CmAlpha / a.CLAlpha * 100.0
	}

	rows := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Flight Condition", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Mach Number", fmt.Sprintf("M %.2f", a.Mach), &p.slMach, 0.15, 2.20)
						if ch {
							p.ctrl.SetAeroMach(components.SliderValue(&p.slMach, 0.15, 2.20))
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.SegmentedControl(gtx, th, presetLabels, activePreset, p.machClicks[:], func(idx int) {
								p.ctrl.SetAeroMach(presets[idx])
							})
						})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 2, []components.KPI{
				{Label: "Cruise CL", Value: fmt.Sprintf("%.3f", a.CruiseCL)},
				{Label: "(L/D) Max", Value: fmt.Sprintf("%.1f", a.LDMax)},
				{Label: "CD0 Parasite", Value: fmt.Sprintf("%.4f", a.CD0Total)},
				{Label: "CD Wave", Value: fmt.Sprintf("%.4f", a.CDWave), Badge: buffetBadge, Tone: buffetTone},
				{Label: "Static Margin", Value: fmt.Sprintf("%.1f%%", sm)},
				{Label: "Oswald e", Value: fmt.Sprintf("%.3f", a.OswaldE)},
				{Label: "Drag Div Mdd", Value: fmt.Sprintf("%.3f", a.Mdd)},
				{Label: "Vortex Lift", Value: fmt.Sprintf("%.2f", a.PolhamusCLVort), Badge: vortBadge, Tone: vortTone},
			})
		}),
	}

	p.list.Axis = layout.Vertical
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows[i])
			})
		})
	})
}

// AeroPolarPanel renders synchronized 2D CL-alpha, Drag Polar, Spanload Cl(y), and Airfoil Lab charts.
type AeroPolarPanel struct {
	ctrl      *app.Controller
	tabClicks [4]widget.Clickable
}

func (p *AeroPolarPanel) ID() dock.PanelID { return "aero_polars" }
func (p *AeroPolarPanel) Title() string    { return "Aero Polars" }

func (p *AeroPolarPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	a := p.ctrl.LiveAero
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(gtx, th,
					[]string{"CL vs Alpha", "Drag Polar", "Spanload Cl(y)", "Airfoil Lab"},
					p.ctrl.AeroChartKind, p.tabClicks[:], func(idx int) {
						p.ctrl.AeroChartKind = idx
						p.ctrl.MarkDirty(app.DirtyCharts)
					})
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch p.ctrl.AeroChartKind {
			case 3:
				lab := p.ctrl.EnsureAirfoilLab()
				if lab == nil || len(lab.Curves) == 0 {
					return textLinesPanel(gtx, th, []string{"Computing multi-airfoil viscous polars..."})
				}
				series := make([]plot.SeriesData, 0, len(lab.Curves))
				for _, cv := range lab.Curves {
					xs := make([]float64, 0, len(cv.Points))
					ys := make([]float64, 0, len(cv.Points))
					for _, pt := range cv.Points {
						xs = append(xs, pt.AlphaDeg)
						ys = append(ys, pt.Cl)
					}
					series = append(series, plot.SeriesData{
						Name: fmt.Sprintf("%s (L/D=%.0f)", cv.AirfoilName, cv.MaxLD),
						X:    xs,
						Y:    ys,
					})
				}
				return charts.Layout(gtx, th, plot.PlotSpec{
					Kind:   plot.KindLine,
					Title:  fmt.Sprintf("Airfoil Polar Lab (Re=3e6, M=%.2f | Best: %s)", lab.Mach, lab.Curves[lab.BestLDIndex].AirfoilName),
					XAxis:  plot.AxisSpec{Label: "Alpha", Unit: "deg"},
					YAxis:  plot.AxisSpec{Label: "Section Cl"},
					Series: series,
				})
			case 1:
				return charts.Layout(gtx, th, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: fmt.Sprintf("Total Drag Polar CL vs CD (M=%.2f, CD0=%.4f)", a.Mach, a.CD0Total),
					XAxis: plot.AxisSpec{Label: "CD"},
					YAxis: plot.AxisSpec{Label: "CL"},
					Series: []plot.SeriesData{
						{Name: "CD_total", X: a.CDTotal, Y: a.CL},
						{Name: "CDi (Trefftz)", X: a.CDi, Y: a.CL},
					},
				})
			case 2:
				return charts.Layout(gtx, th, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: fmt.Sprintf("Spanwise Lift Distribution Cl(y) (M=%.2f, e=%.3f)", a.Mach, a.OswaldE),
					XAxis: plot.AxisSpec{Label: "Spanwise Y", Unit: "m"},
					YAxis: plot.AxisSpec{Label: "Section Cl"},
					Series: []plot.SeriesData{
						{Name: "VLM Cl(y)", X: a.SpanY, Y: a.SpanCl},
					},
				})
			default:
				return charts.Layout(gtx, th, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: fmt.Sprintf("L2 VLM CL vs Alpha (M=%.2f, e=%.3f)", a.Mach, a.OswaldE),
					XAxis: plot.AxisSpec{Label: "Alpha", Unit: "deg"},
					YAxis: plot.AxisSpec{Label: "CL"},
					Series: []plot.SeriesData{
						{Name: "L2 VLM", X: a.AlphaDeg, Y: a.CL},
					},
				})
			}
		}),
	)
}

// PropSchematicPanel renders live propulsion KPI tiles and an aligned SAE ARP755A station table.
type PropSchematicPanel struct {
	ctrl      *app.Controller
	plaClicks [3]widget.Clickable
	altClicks [3]widget.Clickable
	list      widget.List
}

func (p *PropSchematicPanel) ID() dock.PanelID { return "prop_schematic" }
func (p *PropSchematicPanel) Title() string    { return "Propulsion" }

func (p *PropSchematicPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	pr := p.ctrl.LiveProp
	pla := p.ctrl.PropPLA
	alt := p.ctrl.PropAltM

	plaIdx := 1
	if pla < 0.5 {
		plaIdx = 0
	} else if pla > 1.1 {
		plaIdx = 2
	}
	altIdx := 0
	if alt >= 2000 && alt < 12500 {
		altIdx = 1
	} else if alt >= 12500 {
		altIdx = 2
	}

	abBadge, abTone := "DRY", components.ToneNeutral
	if pr.ABActive {
		abBadge, abTone = "MAX AB", components.ToneCaution
	}

	staRows := make([][]components.TableCell, 0, len(pr.Stations))
	for _, st := range pr.Stations {
		staRows = append(staRows, []components.TableCell{
			{Text: st.StationID},
			{Text: st.Name},
			{Text: fmt.Sprintf("%.0f K", st.Tt)},
			{Text: fmt.Sprintf("%.1f kPa", st.Pt/1000.0)},
			{Text: fmt.Sprintf("%.2f", st.Mach)},
		})
	}

	items := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, []string{"Idle", "Mil", "Max AB"}, plaIdx, p.plaClicks[:], func(idx int) {
							vals := [3]float64{0.25, 1.0, 1.8}
							p.ctrl.SetPropCondition(vals[idx], alt)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, []string{"Sea Level", "10 km", "15 km"}, altIdx, p.altClicks[:], func(idx int) {
						vals := [3]float64{0.0, 10000.0, 15000.0}
						p.ctrl.SetPropCondition(pla, vals[idx])
					})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 2, []components.KPI{
				{Label: "Net Thrust", Value: fmt.Sprintf("%.1f kN", pr.NetThrustKN), Badge: abBadge, Tone: abTone},
				{Label: "Fuel Flow", Value: fmt.Sprintf("%.3f kg/s", pr.FuelFlowKgS)},
				{Label: "TSFC", Value: fmt.Sprintf("%.1f g/kNs", pr.TSFCgPerKNs)},
				{Label: "Mach / Alt", Value: fmt.Sprintf("M%.2f · %.0fkm", pr.Mach, pr.AltM/1000.0)},
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, pr.EngineName+" — SAE ARP755A Stations", func(gtx layout.Context) layout.Dimensions {
				if len(staRows) == 0 {
					return textLinesPanel(gtx, th, []string{pr.ArchLabel, pr.Note})
				}
				return components.DataTable(gtx, th,
					[]string{"Sta", "Component", "Tt", "Pt", "Mach"},
					[]float32{0.55, 1.45, 0.8, 0.9, 0.6},
					staRows,
				)
			})
		}),
	}

	p.list.Axis = layout.Vertical
	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return p.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items[i])
			})
		})
	})
}

// StructVnPanel renders live wingbox sizing KPIs, V-n envelope, FSI & Thermal tables, and Sizing diagrams.
type StructVnPanel struct {
	ctrl      *app.Controller
	tab       int // 0=V-n, 1=FSI & Thermal, 2=Sizing T/W-W/S
	tabClicks [3]widget.Clickable
	list      widget.List
}

func (p *StructVnPanel) ID() dock.PanelID { return "struct_vn" }
func (p *StructVnPanel) Title() string    { return "Structures & FSI" }

func (p *StructVnPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	vn := p.ctrl.LiveVn
	st := p.ctrl.LiveStruct

	mosVal, massVal, vfVal, qdVal := "+1.20", "—", "—", "—"
	mosTone := components.ToneNominal
	if st != nil {
		mosVal = fmt.Sprintf("%+.2f", st.Sizing.MinOverallMoS)
		if st.Sizing.MinOverallMoS < 0 {
			mosTone = components.ToneCritical
		}
		massVal = fmt.Sprintf("%.0f kg", st.Sizing.WingboxMassKg)
		vfVal = fmt.Sprintf("%.0f m/s", st.Flutter.FlutterSpeedMS)
		qdVal = fmt.Sprintf("%.1f kPa", st.StaticAero.QDivergencePa/1000.0)
	}

	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th,
						[]string{"V-n Envelope", "FSI & Thermal", "Sizing T/W-W/S"},
						p.tab, p.tabClicks[:], func(idx int) {
							p.tab = idx
							p.ctrl.MarkDirty(app.DirtyCharts)
						})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.KPIGrid(gtx, th, 4, []components.KPI{
						{Label: "Wingbox MoS", Value: mosVal, Badge: "LIMIT", Tone: mosTone},
						{Label: "Wingbox Mass", Value: massVal},
						{Label: "Flutter Vf", Value: vfVal},
						{Label: "Divergence qD", Value: qdVal},
					})
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				switch p.tab {
				case 1:
					return p.layoutFSIThermal(gtx, th)
				case 2:
					return p.layoutSizing(gtx, th)
				default:
					var xPos, yPos, xNeg, yNeg []float64
					for _, pt := range vn.ManeuverPos {
						xPos = append(xPos, pt[0])
						yPos = append(yPos, pt[1])
					}
					for _, pt := range vn.ManeuverNeg {
						xNeg = append(xNeg, pt[0])
						yNeg = append(yNeg, pt[1])
					}
					return charts.Layout(gtx, th, plot.PlotSpec{
						Kind:  plot.KindVn,
						Title: fmt.Sprintf("%s V-n Envelope (+%.1fg / %.1fg Limit)", vn.Standard, vn.NMax, vn.NMin),
						XAxis: plot.AxisSpec{Label: "EAS", Unit: "m/s"},
						YAxis: plot.AxisSpec{Label: "Load Factor Nz", Unit: "g"},
						Series: []plot.SeriesData{
							{Name: "Pos Limit", X: xPos, Y: yPos},
							{Name: "Neg Limit", X: xNeg, Y: yNeg},
						},
					})
				}
			}),
		)
	})
}

func (p *StructVnPanel) layoutFSIThermal(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	fsiRes, zones, mats := p.ctrl.EnsureFSIAndThermal()
	zoneRows := make([][]components.TableCell, 0, len(zones))
	for _, z := range zones {
		zoneRows = append(zoneRows, []components.TableCell{
			{Text: z.Zone.Name},
			{Text: fmt.Sprintf("%.0f K", z.TRecoveryK)},
			{Text: fmt.Sprintf("%.0f K", z.TEquilibriumK)},
			{Text: fmt.Sprintf("%.1f kW/m2", z.HeatFluxEqWM2/1000.0)},
		})
	}
	matRows := make([][]components.TableCell, 0, len(mats))
	for _, ma := range mats {
		tone := components.ToneNominal
		if ma.Status != "PASS" && ma.Status != "OK" {
			tone = components.ToneCaution
		}
		matRows = append(matRows, []components.TableCell{
			{Text: ma.MaterialName},
			{Text: fmt.Sprintf("%.0f K", ma.MaxTempK)},
			{Text: fmt.Sprintf("%+.0f K", ma.TempMarginK)},
			{Text: fmt.Sprintf("%+.2f", ma.MoSStress)},
			{Text: string(ma.Status), IsBadge: true, Tone: tone},
		})
	}

	var items []layout.FlexChild
	if fsiRes != nil {
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 3, []components.KPI{
				{Label: "Elastic / Rigid CL", Value: fmt.Sprintf("%.3f", fsiRes.CLRatio)},
				{Label: "Tip Deflection", Value: fmt.Sprintf("%.3f m", fsiRes.MaxTipDeflectionM)},
				{Label: "Max Twist", Value: fmt.Sprintf("%+.2f deg", fsiRes.MaxAbsElasticTwistDeg)},
			})
		}))
	}
	items = append(items,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Supersonic Thermal Soak Zones", func(gtx layout.Context) layout.Dimensions {
				return components.DataTable(gtx, th,
					[]string{"Zone", "T_rec", "T_eq", "Heat Flux"},
					[]float32{1.4, 0.8, 0.8, 0.9},
					zoneRows,
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Material Thermal Stress Audit", func(gtx layout.Context) layout.Dimensions {
				return components.DataTable(gtx, th,
					[]string{"Material", "T_max", "Margin", "MoS", "Status"},
					[]float32{1.5, 0.7, 0.7, 0.7, 0.7},
					matRows,
				)
			})
		}),
	)

	p.list.Axis = layout.Vertical
	return p.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items[i])
		})
	})
}

func (p *StructVnPanel) layoutSizing(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	diag, eval := p.ctrl.EnsureSizingDiagram()
	if diag == nil {
		return textLinesPanel(gtx, th, []string{"Computing T/W vs W/S constraint diagram..."})
	}
	series := make([]plot.SeriesData, 0, len(diag.Curves)+1)
	for _, cv := range diag.Curves {
		if cv.IsVertical || len(cv.WSGridPa) == 0 {
			continue
		}
		series = append(series, plot.SeriesData{Name: cv.Name, X: cv.WSGridPa, Y: cv.TWRequired})
	}
	if eval != nil {
		series = append(series, plot.SeriesData{
			Name:   fmt.Sprintf("Active (Feasible=%v)", eval.Feasible),
			X:      []float64{eval.Point.WSPa},
			Y:      []float64{eval.Point.TWSL},
			Points: true,
		})
	}
	return charts.Layout(gtx, th, plot.PlotSpec{
		Kind: plot.KindLine,
		Title: fmt.Sprintf("Constraint Diagram T/W vs W/S (Opt W/S=%.0f Pa, T/W=%.2f)",
			diag.OptimalPoint.WSPa, diag.OptimalPoint.TWSL),
		XAxis:  plot.AxisSpec{Label: "Wing Loading W/S", Unit: "N/m^2"},
		YAxis:  plot.AxisSpec{Label: "Thrust-to-Weight T/W"},
		Series: series,
	})
}
