package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/charts"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/plot"
)

// AeroDeckPanel displays interactive Mach controls and live L0 + L2 VLM + High-Speed readouts.
type AeroDeckPanel struct {
	ctrl       *app.Controller
	machClicks [6]widget.Clickable
	list       widget.List
}

func (p *AeroDeckPanel) ID() dock.PanelID { return "aero_deck" }
func (p *AeroDeckPanel) Title() string    { return "Wind Tunnel Deck (Live Aero)" }

func (p *AeroDeckPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	a := p.ctrl.LiveAero
	machs := [6]float64{0.25, 0.65, 0.85, 1.20, 1.60, 2.00}

	buffetTag := "CLEAR"
	if a.InBuffet {
		buffetTag = "IN BUFFET"
	}
	vortTag := "ATTACHED"
	if a.VortexBreakdown {
		vortTag = "BREAKDOWN"
	}
	sm := 0.0
	if a.CLAlpha > 0.2 {
		sm = -a.CmAlpha / a.CLAlpha * 100.0
	}

	rows := []layout.FlexChild{
		sectionHeader(gtx, th, "MACH NUMBER SELECTOR"),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toggleBtn(gtx, th, &p.machClicks[0], "0.25", math.Abs(a.Mach-machs[0]) < 0.03, func() { p.ctrl.SetAeroMach(machs[0]) }),
					toggleBtn(gtx, th, &p.machClicks[1], "0.65", math.Abs(a.Mach-machs[1]) < 0.03, func() { p.ctrl.SetAeroMach(machs[1]) }),
					toggleBtn(gtx, th, &p.machClicks[2], "0.85", math.Abs(a.Mach-machs[2]) < 0.03, func() { p.ctrl.SetAeroMach(machs[2]) }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toggleBtn(gtx, th, &p.machClicks[3], "1.20", math.Abs(a.Mach-machs[3]) < 0.03, func() { p.ctrl.SetAeroMach(machs[3]) }),
					toggleBtn(gtx, th, &p.machClicks[4], "1.60", math.Abs(a.Mach-machs[4]) < 0.03, func() { p.ctrl.SetAeroMach(machs[4]) }),
					toggleBtn(gtx, th, &p.machClicks[5], "2.00", math.Abs(a.Mach-machs[5]) < 0.03, func() { p.ctrl.SetAeroMach(machs[5]) }),
				)
			})
		}),
		sectionHeader(gtx, th, "L2 3D VLM (alpha = 4 deg)"),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return textLinesPanel(gtx, th, []string{
				fmt.Sprintf("Mach: %.2f (%.1f ms, %d panels)", a.Mach, a.ElapsedMs, len(a.PanelDCp)),
				fmt.Sprintf("CL: %.3f | CDi: %.4f | e: %.3f", a.CruiseCL, a.CruiseCDi, a.OswaldE),
				fmt.Sprintf("CL_a: %.2f /rad | Cm_a: %.3f /rad", a.CLAlpha, a.CmAlpha),
				fmt.Sprintf("Static Margin: %.1f%% MAC", sm),
			})
		}),
		sectionHeader(gtx, th, "L0 PARASITE DRAG BUILDUP"),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return textLinesPanel(gtx, th, []string{
				fmt.Sprintf("CD0_total: %.4f (Comp %.4f)", a.CD0Total, a.CD0Comp),
				fmt.Sprintf("CD0_leak/prot: %.4f", a.CD0Leak),
				fmt.Sprintf("Subsonic (L/D)_max: %.1f", a.LDMax),
			})
		}),
		sectionHeader(gtx, th, "HIGH-SPEED & VORTEX LIFT"),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return textLinesPanel(gtx, th, []string{
				fmt.Sprintf("M_dd: %.3f | CD_wave: %.4f", a.Mdd, a.CDWave),
				fmt.Sprintf("Transonic Buffet: %s", buffetTag),
				fmt.Sprintf("Polhamus @12deg: CLp=%.2f CLv=%.2f", a.PolhamusCLPot, a.PolhamusCLVort),
				fmt.Sprintf("Vortex Core: %s", vortTag),
			})
		}),
	}

	p.list.Axis = layout.Vertical
	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows[i])
		})
	})
}

// AeroPolarPanel renders live synchronized 2D CL-alpha, Drag Polar, Spanload Cl(y), and Airfoil Lab charts.
type AeroPolarPanel struct {
	ctrl          *app.Controller
	btnCLAlpha    widget.Clickable
	btnPolar      widget.Clickable
	btnSpan       widget.Clickable
	btnAirfoilLab widget.Clickable
}

func (p *AeroPolarPanel) ID() dock.PanelID { return "aero_polars" }
func (p *AeroPolarPanel) Title() string    { return "2D Aero Polars (Live L0+L2)" }

func (p *AeroPolarPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	a := p.ctrl.LiveAero
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					toggleBtn(gtx, th, &p.btnCLAlpha, "CL vs Alpha", p.ctrl.AeroChartKind == 0, func() {
						p.ctrl.AeroChartKind = 0
						p.ctrl.MarkDirty(app.DirtyCharts)
					}),
					toggleBtn(gtx, th, &p.btnPolar, "Drag Polar", p.ctrl.AeroChartKind == 1, func() {
						p.ctrl.AeroChartKind = 1
						p.ctrl.MarkDirty(app.DirtyCharts)
					}),
					toggleBtn(gtx, th, &p.btnSpan, "Spanload Cl(y)", p.ctrl.AeroChartKind == 2, func() {
						p.ctrl.AeroChartKind = 2
						p.ctrl.MarkDirty(app.DirtyCharts)
					}),
					toggleBtn(gtx, th, &p.btnAirfoilLab, "Airfoil Lab", p.ctrl.AeroChartKind == 3, func() {
						p.ctrl.AeroChartKind = 3
						p.ctrl.MarkDirty(app.DirtyCharts)
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch p.ctrl.AeroChartKind {
			case 3:
				lab := p.ctrl.EnsureAirfoilLab()
				if lab == nil || len(lab.Curves) == 0 {
					return textLinesPanel(gtx, th, []string{"Computing multi-airfoil viscous polars (pkg/aerocomp/airfoillab)..."})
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
					Title:  fmt.Sprintf("Airfoil Polar Lab (Re=3e6, M=%.2f | Best L/D: %s)", lab.Mach, lab.Curves[lab.BestLDIndex].AirfoilName),
					XAxis:  plot.AxisSpec{Label: "Alpha", Unit: "deg"},
					YAxis:  plot.AxisSpec{Label: "Section Cl"},
					Series: series,
				})
			case 1:
				return charts.Layout(gtx, th, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: fmt.Sprintf("Total Drag Polar CL vs CD (M=%.2f, CD0=%.4f, CDw=%.4f)", a.Mach, a.CD0Total, a.CDWave),
					XAxis: plot.AxisSpec{Label: "CD"},
					YAxis: plot.AxisSpec{Label: "CL"},
					Series: []plot.SeriesData{
						{Name: "CD_total (L0+L2+Wave)", X: a.CDTotal, Y: a.CL},
						{Name: "CDi (Trefftz)", X: a.CDi, Y: a.CL},
					},
				})
			case 2:
				return charts.Layout(gtx, th, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: fmt.Sprintf("Spanwise Lift Distribution Cl(y) (M=%.2f, alpha=4 deg, e=%.3f)", a.Mach, a.OswaldE),
					XAxis: plot.AxisSpec{Label: "Spanwise Y", Unit: "m"},
					YAxis: plot.AxisSpec{Label: "Section Cl"},
					Series: []plot.SeriesData{
						{Name: "VLM Cl(y)", X: a.SpanY, Y: a.SpanCl},
					},
				})
			default:
				return charts.Layout(gtx, th, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: fmt.Sprintf("Live L2 VLM CL vs Alpha (M=%.2f, Oswald e=%.3f)", a.Mach, a.OswaldE),
					XAxis: plot.AxisSpec{Label: "Alpha", Unit: "deg"},
					YAxis: plot.AxisSpec{Label: "CL"},
					Series: []plot.SeriesData{
						{Name: "Live L2 VLM", X: a.AlphaDeg, Y: a.CL},
					},
				})
			}
		}),
	)
}

// PropSchematicPanel renders LIVE pkg/prop thermodynamic cycle telemetry with throttle/altitude controls.
type PropSchematicPanel struct {
	ctrl       *app.Controller
	btnIdle    widget.Clickable
	btnMil     widget.Clickable
	btnMaxAB   widget.Clickable
	btnSL      widget.Clickable
	btnAlt10k  widget.Clickable
	btnAlt15k  widget.Clickable
	list       widget.List
}

func (p *PropSchematicPanel) ID() dock.PanelID { return "prop_schematic" }
func (p *PropSchematicPanel) Title() string    { return "Propulsion Cycle (Live pkg/prop)" }

func (p *PropSchematicPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	pr := p.ctrl.LiveProp
	pla := p.ctrl.PropPLA
	alt := p.ctrl.PropAltM

	lines := []string{
		fmt.Sprintf("Engine: %s", pr.EngineName),
		fmt.Sprintf("Cycle:  %s | M=%.2f | Alt=%.0f m | PLA=%.2f", pr.ArchLabel, pr.Mach, pr.AltM, pr.PLA),
		fmt.Sprintf("Net Thrust Fn: %.2f kN | Fuel Flow: %.3f kg/s | TSFC: %.1f g/(kN*s)", pr.NetThrustKN, pr.FuelFlowKgS, pr.TSFCgPerKNs),
	}
	if pr.IsPiston || pr.ShaftPowerKW > 1.0 {
		lines = append(lines, fmt.Sprintf("Shaft Power: %.1f kW | Prop Efficiency: %.1f%%", pr.ShaftPowerKW, pr.PropEff*100))
	}
	if pr.ABActive {
		lines = append(lines, "Afterburner: ACTIVE (Wet Augmented)")
	}
	if pr.Note != "" {
		lines = append(lines, pr.Note)
	}
	if len(pr.Stations) > 0 {
		lines = append(lines, "--- SAE ARP755A Station Table ---")
		for _, st := range pr.Stations {
			lines = append(lines, fmt.Sprintf("Sta %-3s %-14s | Tt=%6.1f K | Pt=%8.1f kPa | M=%.2f",
				st.StationID, st.Name, st.Tt, st.Pt/1000.0, st.Mach))
		}
	}

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					toggleBtn(gtx, th, &p.btnIdle, "Idle", pla < 0.5, func() { p.ctrl.SetPropCondition(0.25, alt) }),
					toggleBtn(gtx, th, &p.btnMil, "Mil", pla >= 0.5 && pla <= 1.1, func() { p.ctrl.SetPropCondition(1.0, alt) }),
					toggleBtn(gtx, th, &p.btnMaxAB, "Max AB", pla > 1.1, func() { p.ctrl.SetPropCondition(1.8, alt) }),
					toggleBtn(gtx, th, &p.btnSL, "SL", alt < 2000, func() { p.ctrl.SetPropCondition(pla, 0.0) }),
					toggleBtn(gtx, th, &p.btnAlt10k, "10 km", alt >= 2000 && alt < 12500, func() { p.ctrl.SetPropCondition(pla, 10000.0) }),
					toggleBtn(gtx, th, &p.btnAlt15k, "15 km", alt >= 12500, func() { p.ctrl.SetPropCondition(pla, 15000.0) }),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(lines), func(gtx layout.Context, i int) layout.Dimensions {
				return textLinesPanel(gtx, th, []string{lines[i]})
			})
		}),
	)
}

// StructVnPanel renders live pkg/structures/bridge wingbox sizing, V-n envelope,
// Two-Way Aeroelastic FSI + Supersonic Thermal Soak, and SUAVE/Raymer T/W-W/S Sizing.
type StructVnPanel struct {
	ctrl       *app.Controller
	tab        int // 0=V-n, 1=FSI & Thermal, 2=Sizing T/W-W/S
	btnVn      widget.Clickable
	btnFSI     widget.Clickable
	btnSizing  widget.Clickable
}

func (p *StructVnPanel) ID() dock.PanelID { return "struct_vn" }
func (p *StructVnPanel) Title() string    { return "Structures, FSI/Thermal & Sizing (Live)" }

func (p *StructVnPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	vn := p.ctrl.LiveVn
	st := p.ctrl.LiveStruct

	var summaryLines []string
	if st != nil {
		maxBM := 0.0
		for _, bm := range st.SpanLoads.BendNm {
			if math.Abs(bm) > maxBM {
				maxBM = math.Abs(bm)
			}
		}
		summaryLines = []string{
			fmt.Sprintf("Wingbox Sizing: Min MoS = %+.2f | Wingbox Mass = %.1f kg | Spars=%d Ribs=%d Fasteners=%d",
				st.Sizing.MinOverallMoS, st.Sizing.WingboxMassKg, len(st.Sizing.Spars), len(st.Sizing.Ribs), len(st.Sizing.FastenerJoints)),
			fmt.Sprintf("Max Root BM: %.1f kN*m | Flutter Vf: %.1f m/s (Margin %+.1f%%) | Divergence qD: %.1f kPa (VD: %.1f m/s)",
				maxBM/1000.0, st.Flutter.FlutterSpeedMS, st.Flutter.MarginPct, st.StaticAero.QDivergencePa/1000.0, st.StaticAero.VDivergenceMS),
		}
	} else {
		summaryLines = []string{
			fmt.Sprintf("V-n Envelope: %s (+%.1fg / %.1fg Limit)", vn.Standard, vn.NMax, vn.NMin),
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					toggleBtn(gtx, th, &p.btnVn, "V-n Envelope", p.tab == 0, func() { p.tab = 0; p.ctrl.MarkDirty(app.DirtyCharts) }),
					toggleBtn(gtx, th, &p.btnFSI, "FSI & Thermal", p.tab == 1, func() { p.tab = 1; p.ctrl.MarkDirty(app.DirtyCharts) }),
					toggleBtn(gtx, th, &p.btnSizing, "Sizing T/W-W/S", p.tab == 2, func() { p.tab = 2; p.ctrl.MarkDirty(app.DirtyCharts) }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return textLinesPanel(gtx, th, summaryLines)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch p.tab {
			case 1:
				fsiRes, zones, mats := p.ctrl.EnsureFSIAndThermal()
				var lines []string
				if fsiRes != nil {
					lines = append(lines,
						fmt.Sprintf("Two-Way Aeroelastic FSI (pkg/aerocomp/fsi): Converged=%v (%d iters) | q=%.1f kPa | q/qD=%.2f",
							fsiRes.Converged, fsiRes.Iterations, fsiRes.DynamicQPa/1000.0, fsiRes.DivergenceRatio),
						fmt.Sprintf("Rigid CL = %.3f -> Elastic CL = %.3f (Ratio %.3f) | Tip Deflection = %.3f m | Max Twist = %+.2f deg",
							fsiRes.RigidCL, fsiRes.ElasticCL, fsiRes.CLRatio, fsiRes.MaxTipDeflectionM, fsiRes.MaxAbsElasticTwistDeg),
					)
				}
				lines = append(lines, "--- Supersonic Radiative Equilibrium Thermal Soak (M>=2.2 @ 15 km) ---")
				for _, z := range zones {
					lines = append(lines, fmt.Sprintf("  %-14s | T_rec=%5.0f K | T_eq=%5.0f K | h_c=%5.1f W/m2K | q_eq=%4.1f kW/m2",
						z.Zone.Name, z.TRecoveryK, z.TEquilibriumK, z.ConvectiveHC, z.HeatFluxEqWM2/1000.0))
				}
				lines = append(lines, "--- Material Temperature-Limit & Thermal Stress Audit ---")
				for _, ma := range mats {
					lines = append(lines, fmt.Sprintf("  [%s] %-16s | T_max=%4.0f K | Margin=%+4.0f K | sigma_th=%5.1f MPa | MoS=%+.2f",
						ma.Status, ma.MaterialName, ma.MaxTempK, ma.TempMarginK, ma.ThermalStressPa/1e6, ma.MoSStress))
				}
				return textLinesPanel(gtx, th, lines)
			case 2:
				diag, eval := p.ctrl.EnsureSizingDiagram()
				if diag == nil {
					return textLinesPanel(gtx, th, []string{"Computing SUAVE/Raymer T/W vs W/S constraint diagram..."})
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
					Title: fmt.Sprintf("Constraint Diagram T/W vs W/S (Opt W/S=%.0f Pa, T/W=%.2f, Limit=%s)",
						diag.OptimalPoint.WSPa, diag.OptimalPoint.TWSL, diag.OptimalLimitingID),
					XAxis:  plot.AxisSpec{Label: "Wing Loading W/S", Unit: "N/m^2"},
					YAxis:  plot.AxisSpec{Label: "Thrust-to-Weight T/W"},
					Series: series,
				})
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
					Title: fmt.Sprintf("Live %s V-n Envelope (+%.1fg / %.1fg Limit)", vn.Standard, vn.NMax, vn.NMin),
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
}
