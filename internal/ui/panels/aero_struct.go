package panels

import (
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// flatToolbar renders a crisp desktop IDE toolbar strip with BgHeader fill,
// horizontal padding, and a 1px bottom hairline.
func flatToolbar(gtx layout.Context, th *theme.Theme, heightDp int, children ...layout.FlexChild) layout.Dimensions {
	h := gtx.Dp(unit.Dp(heightDp))
	w := gtx.Constraints.Max.X

	barGtx := gtx
	barGtx.Constraints = layout.Exact(image.Pt(w, h))
	layout.W.Layout(barGtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		gtx.Constraints.Max = image.Pt(w, h)
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
		})
	})
	return layout.Dimensions{Size: image.Pt(w, h)}
}

// toolbarLabel renders a compact 12sp muted toolbar prefix label.
func toolbarLabel(gtx layout.Context, th *theme.Theme, text string) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := panelLabel(th, text)
		lbl.TextSize = unit.Sp(12)
		lbl.MaxLines = 1
		lbl.Color = th.Pal.TextMuted
		return lbl.Layout(gtx)
	})
}

// AeroDeckPanel displays a flat Mach condition toolbar, inline Mach scrubber,
// and hairline-divided aerodynamic performance properties.
type AeroDeckPanel struct {
	ctrl         *app.Controller
	slAlt        widget.Float
	slVel        widget.Float
	slMach       widget.Float
	machClicks   [4]widget.Clickable
	catCondClick widget.Clickable
	catPerfClick widget.Clickable
	condOpen     bool
	perfOpen     bool
	inited       bool
	list         widget.List
	w7           aeroDeckW7State
	exportSec    aeroExportSection
}

func (p *AeroDeckPanel) ID() dock.PanelID { return "aero_deck" }
func (p *AeroDeckPanel) Title() string    { return "Aerodynamics" }

func (p *AeroDeckPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if !p.inited {
		p.condOpen = true
		p.perfOpen = true
		p.inited = true
	}
	a, _ := p.ctrl.LiveAeroMassSnapshot()
	components.SetSliderNorm(&p.slAlt, a.AltM, 0.0, 25000.0)
	components.SetSliderNorm(&p.slVel, a.VelocityMS, 5.0, 1500.0)
	components.SetSliderNorm(&p.slMach, a.Mach, 0.02, 5.00)

	presets := [4]float64{0.06, 0.25, 0.85, 1.60}
	presetLabels := [4]string{"0.06", "0.25", "0.85", "1.60"}
	activePreset := -1
	for i, m := range presets {
		if math.Abs(a.Mach-m) < 0.02 {
			activePreset = i
			break
		}
	}

	buffetStatus := "CLEAR"
	if a.InBuffet {
		buffetStatus = "BUFFET (ONSET)"
	}
	vortexStatus := "ATTACHED"
	if a.VortexBreakdown {
		vortexStatus = "BREAKDOWN"
	}

	trimStatus := "N/A"
	if a.TrimSlotName != "" && a.TrimSlotName != "None" {
		if a.TrimConverged {
			trimStatus = fmt.Sprintf("%+.2f deg (%s)", a.TrimDeflDeg, a.TrimSlotName)
		} else {
			trimStatus = fmt.Sprintf("%+.2f deg (limit)", a.TrimDeflDeg)
		}
	}

	perfProps := [][2]string{
		{"Ref Area (SRef)", fmt.Sprintf("%.3f m2", a.SRefM2)},
		{"Reynolds (Re)", fmt.Sprintf("%.2e", a.Reynolds)},
		{"CG X (X_CG)", components.FormatUnitValue(th.Units, components.QuantityLength, a.XCG, 3)},
		{"Neutral Point (X_NP)", components.FormatUnitValue(th.Units, components.QuantityLength, a.XNP, 3)},
		{"Static Margin", fmt.Sprintf("%.1f%% MAC", a.StaticMarginPct)},
		{"Cm0 (alpha=0)", fmt.Sprintf("%+.4f", a.Cm0)},
		{"Trim Alpha", fmt.Sprintf("%.2f deg", a.TrimAlphaDeg)},
		{"Trim Defl", trimStatus},
		{"Trim CL", fmt.Sprintf("%.3f", a.TrimCL)},
		{"Cn_beta", fmt.Sprintf("%+.4f /rad", a.CnBeta)},
		{"Cl_beta", fmt.Sprintf("%+.4f /rad", a.ClBeta)},
		{"Cruise CL", fmt.Sprintf("%.3f", a.CruiseCL)},
		{"(L/D) Max", fmt.Sprintf("%.1f", a.LDMax)},
		{"CD0 Parasite", fmt.Sprintf("%.4f", a.CD0Total)},
		{"CD Wave", fmt.Sprintf("%.4f", a.CDWave)},
		{"Oswald e", fmt.Sprintf("%.3f", a.OswaldE)},
		{"Drag Div Mdd", fmt.Sprintf("%.3f", a.Mdd)},
		{"Buffet Status", buffetStatus},
		{"Polhamus Vortex Lift", fmt.Sprintf("%.3f", a.PolhamusCLVort)},
		{"Vortex Status", vortexStatus},
	}
	if a.RocketMode {
		perfProps = [][2]string{
			{"Aero Mode", "Barrowman Rocket"},
			{"Center of Pressure (X_CP)", components.FormatUnitValue(th.Units, components.QuantityLength, a.RocketXCP, 3)},
			{"CG Wet / Dry (X_CG)", components.FormatUnitValue(th.Units, components.QuantityLength, a.RocketXCGWet, 3) + " / " + components.FormatUnitValue(th.Units, components.QuantityLength, a.RocketXCGDry, 3)},
			{"Static Margin Wet", fmt.Sprintf("%.2f cal", a.RocketStaticMarginWetCal)},
			{"Static Margin Dry", fmt.Sprintf("%.2f cal", a.RocketStaticMarginDryCal)},
			{"Body Caliber (D)", components.FormatUnitValue(th.Units, components.QuantityLength, a.RocketCaliberD, 3)},
			{"CN_alpha Total", fmt.Sprintf("%.2f /rad", a.RocketCNAlpha)},
			{"CD Base", fmt.Sprintf("%.4f", a.RocketCDBase)},
			{"CD0 + Base", fmt.Sprintf("%.4f", a.CD0Total)},
			{"CD Wave", fmt.Sprintf("%.4f", a.CDWave)},
			{"Reynolds (Re)", fmt.Sprintf("%.2e", a.Reynolds)},
		}
	}

	var rows []layout.Widget
	if a.SolverError != "" {
		errMsg := a.SolverError
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layoutSolverDiagnosticBanner(gtx, th, true, "FAULT", errMsg)
		})
	} else if a.SolverWarning != "" {
		warnMsg := a.SolverWarning
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layoutSolverDiagnosticBanner(gtx, th, false, "WARN", warnMsg)
		})
	}
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catCondClick, "Flight Condition", p.condOpen, func() {
			p.condOpen = !p.condOpen
		})
	})
	if p.condOpen {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.UnitSliderRow(gtx, th, "Altitude", components.QuantityAltitude, 0, &p.slAlt, a.AltM, 0.0, 25000.0)
			if ev.Changed || ev.DragEnd {
				p.ctrl.SetAeroAltM(ev.Value)
			}
			return dims
		})
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.UnitSliderRow(gtx, th, "Airspeed (TAS)", components.QuantitySpeed, 1, &p.slVel, a.VelocityMS, 5.0, 1500.0)
			if ev.Changed || ev.DragEnd {
				p.ctrl.SetAeroVelocityMS(ev.Value)
			}
			return dims
		})
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Mach Number", fmt.Sprintf("M %.2f", a.Mach), &p.slMach, a.Mach, 0.02, 5.00)
			if ev.Changed || ev.DragEnd {
				p.ctrl.SetAeroMach(ev.Value)
			}
			return dims
		})
	}
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catPerfClick, "Aerodynamic Performance", p.perfOpen, func() {
			p.perfOpen = !p.perfOpen
		})
	})
	if p.perfOpen {
		for idx, kv := range perfProps {
			k, v, even := kv[0], kv[1], idx%2 == 1
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, k, v, even)
			})
		}
	}
	rows = append(rows, p.w7.layoutRows(th, p.ctrl)...)
	rows = append(rows, p.exportSec.layoutRows(th, p.ctrl)...)

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			tbChildren := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return toolbarLabel(gtx, th, "Mach")
				}),
			}
			for i := 0; i < 4; i++ {
				idx := i
				tbChildren = append(tbChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.machClicks[idx], presetLabels[idx], activePreset == idx, func() {
							p.ctrl.SetAeroMach(presets[idx])
						})
					})
				}))
			}
			tbChildren = append(tbChildren,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return toolbarLabel(gtx, th, fmt.Sprintf("M %.2f", a.Mach))
				}),
			)
			return flatToolbar(gtx, th, 28, tbChildren...)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
					return rows[i](gtx)
				})
			})
		}),
	)
}

// AeroPolarPanel renders synchronized 2D CL-alpha, Drag Polar, Spanload Cl(y), Airfoil Lab,
// Cm vs Alpha (#95), local viscous Cl_max(Re) stall onset (#97), and Rocket curves (#99).
type AeroPolarPanel struct {
	ctrl        *app.Controller
	tabClicks   [8]widget.Clickable
	tabList     widget.List
	chartStates [7]charts.State
	overlay     polarOverlayState
	w7          aeroPolarW7State
	w8          *AeroStructW8SubTab
}

func (p *AeroPolarPanel) ID() dock.PanelID { return "aero_polars" }
func (p *AeroPolarPanel) Title() string    { return "Aero Polars" }

func (p *AeroPolarPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	a, _ := p.ctrl.LiveAeroMassSnapshot()
	tabs := [8]string{
		"CL vs Alpha", "Drag Polar", "Spanload Cl(y)", "Airfoil Lab",
		"Cm vs Alpha", "Stall Cl_max(Re)", "Rocket CN/CD/Xcp", "Slipstream/Strip",
	}
	p.tabList.Axis = layout.Horizontal

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return flatToolbar(gtx, th, 26,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return p.tabList.Layout(gtx, len(tabs), func(gtx layout.Context, idx int) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.tabClicks[idx], tabs[idx], p.ctrl.AeroChartKind == idx, func() {
								p.ctrl.AeroChartKind = idx
								p.ctrl.MarkDirty(app.DirtyCharts)
							})
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.overlay.layoutToolbarControls(gtx, th, p.ctrl)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return toolbarLabel(gtx, th, fmt.Sprintf("M %.2f · e=%.3f", a.Mach, a.OswaldE))
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.overlay.layoutDeltaStrip(gtx, th, a)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if a.SolverError != "" {
				return layoutSolverDiagnosticBanner(gtx, th, true, "FAULT", a.SolverError)
			}
			if a.SolverWarning != "" {
				return layoutSolverDiagnosticBanner(gtx, th, false, "WARN", a.SolverWarning)
			}
			return layout.Dimensions{}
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
				reDisp := a.Reynolds
				if reDisp <= 0 {
					reDisp = 1e6
				}
				return charts.LayoutInteractive(gtx, th, &p.chartStates[3], plot.PlotSpec{
					Kind:   plot.KindLine,
					Title:  fmt.Sprintf("Airfoil Polar Lab (Re=%.2e, M=%.2f | Best: %s)", reDisp, lab.Mach, lab.Curves[lab.BestLDIndex].AirfoilName),
					XAxis:  plot.AxisSpec{Label: "Alpha", Unit: "deg"},
					YAxis:  plot.AxisSpec{Label: "Section Cl"},
					Series: series,
				})
			case 1:
				return charts.LayoutInteractive(gtx, th, &p.chartStates[1], plot.PlotSpec{
					Kind:   plot.KindLine,
					Title:  fmt.Sprintf("Total Drag Polar CL vs CD (M=%.2f, CD0=%.4f)", a.Mach, a.CD0Total),
					XAxis:  plot.AxisSpec{Label: "CD"},
					YAxis:  plot.AxisSpec{Label: "CL"},
					Series: p.overlay.mergeSeries(1, []plot.SeriesData{
						{Name: "CD_total", X: a.CDTotal, Y: a.CL},
						{Name: "CDi (Trefftz)", X: a.CDi, Y: a.CL},
					}),
				})
			case 2:
				spanSeries := []plot.SeriesData{
					{Name: "VLM Cl(y)", X: a.SpanY, Y: a.SpanCl},
				}
				if sw := p.ctrl.LastAeroSweepSnapshot(); sw != nil &&
					len(sw.Stall.SpanY) >= 2 && len(sw.Stall.LocalClMax2D) == len(sw.Stall.SpanY) {
					spanSeries = append(spanSeries, plot.SeriesData{
						Name:   "Local Cl_max(Re)",
						X:      sw.Stall.SpanY,
						Y:      sw.Stall.LocalClMax2D,
						Dashed: true,
					})
				}
				return charts.LayoutInteractive(gtx, th, &p.chartStates[2], plot.PlotSpec{
					Kind:   plot.KindLine,
					Title:  fmt.Sprintf("Spanwise Lift Distribution Cl(y) (M=%.2f, e=%.3f)", a.Mach, a.OswaldE),
					XAxis:  plot.AxisSpec{Label: "Spanwise Y", Unit: "m"},
					YAxis:  plot.AxisSpec{Label: "Section Cl"},
					Series: p.overlay.mergeSeries(2, spanSeries),
				})
			case AeroPolarChartCmAlpha:
				return p.layoutCmAlphaTab(gtx, th)
			case AeroPolarChartStallRe:
				return p.layoutStallOnsetTab(gtx, th)
			case AeroPolarChartRocket:
				return p.layoutRocketTab(gtx, th)
			case 7:
				if p.w8 == nil {
					p.w8 = NewAeroStructW8SubTab()
					p.w8.OnSceneDirty = func() { NotifyViewportWave56Dirty(p.ctrl) }
				}
				return p.w8.LayoutSlipstreamStrip(gtx, th, p.ctrl)
			default:
				return charts.LayoutInteractive(gtx, th, &p.chartStates[0], plot.PlotSpec{
					Kind:   plot.KindLine,
					Title:  fmt.Sprintf("L2 VLM CL vs Alpha (M=%.2f, e=%.3f)", a.Mach, a.OswaldE),
					XAxis:  plot.AxisSpec{Label: "Alpha", Unit: "deg"},
					YAxis:  plot.AxisSpec{Label: "CL"},
					Series: p.overlay.mergeSeries(0, []plot.SeriesData{
						{Name: "L2 VLM", X: a.AlphaDeg, Y: a.CL},
					}),
				})
			}
		}),
	)
}

// PropSchematicPanel renders flat propulsion controls, cycle key metrics,
// and an aligned 1px-hairline SAE ARP755A station table.
type PropSchematicPanel struct {
	ctrl            *app.Controller
	propTypeClicks  [5]widget.Clickable
	plaClicks       [3]widget.Clickable
	altClicks       [3]widget.Clickable
	catMetrics      widget.Clickable
	catSta          widget.Clickable
	solidClick      widget.Clickable
	propChartToggle widget.Clickable
	showAltPropPlot bool
	sizingSliders   map[string]*widget.Float
	propList        PropulsionListState
	uavCard         ElectricUAVCardState
	metricsOn       bool
	staOn           bool
	inited          bool
	list            widget.List
	chartTt         charts.State
	chartPt         charts.State
}

// NewPropSchematicPanel creates a PropSchematicPanel bound to ctrl.
func NewPropSchematicPanel(ctrl *app.Controller) *PropSchematicPanel {
	return &PropSchematicPanel{ctrl: ctrl}
}

func (p *PropSchematicPanel) ID() dock.PanelID { return "prop_schematic" }
func (p *PropSchematicPanel) Title() string    { return "Propulsion" }

func (p *PropSchematicPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if !p.inited {
		p.metricsOn = true
		p.staOn = true
		p.sizingSliders = make(map[string]*widget.Float)
		p.inited = true
	}
	if p.sizingSliders == nil {
		p.sizingSliders = make(map[string]*widget.Float)
	}
	snap := p.ctrl.SnapshotLivePhysics()
	pr := snap.LiveProp
	pla := p.ctrl.PropPLA
	alt := snap.PropAltM
	m := p.ctrl.Store.Snapshot()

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

	staRows := make([][]components.TableCell, 0, len(pr.Stations))
	for _, st := range pr.Stations {
		staRows = append(staRows, []components.TableCell{
			{Text: st.StationID},
			{Text: st.Name},
			{Text: fmt.Sprintf("%.0f", st.Tt)},
			{Text: fmt.Sprintf("%.1f", st.Pt/1000.0)},
			{Text: fmt.Sprintf("%.2f", st.Mach)},
		})
	}

	metrics := propulsionMetricsForState(pr, m)

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return propulsionTypeSelectorToolbar(gtx, th, p.ctrl, &p.propTypeClicks, pr)
	})
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catMetrics, "Cycle Performance: "+pr.EngineName, p.metricsOn, func() {
			p.metricsOn = !p.metricsOn
		})
	})
	if p.metricsOn {
		for idx, kv := range metrics {
			k, v, even := kv[0], kv[1], idx%2 == 1
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, k, v, even)
			})
		}
		rows = append(rows, propulsionSizingRows(th, p.ctrl, pr, m, p.sizingSliders, &p.solidClick)...)
	}
	if pr.IsElectric || pr.PropType == "electric" {
		rows = append(rows, p.uavCard.LayoutRows(th, p.ctrl, pr, m, p.propList.Selected)...)
	}
	rows = append(rows, p.propList.LayoutRows(th, p.ctrl, pr, m)...)
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catSta, "Propulsion Cycle: SAE Stations / Notes", p.staOn, func() {
			p.staOn = !p.staOn
		})
	})
	if p.staOn {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			if len(staRows) == 0 {
				return textLinesPanel(gtx, th, []string{pr.ArchLabel, pr.Note})
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Station", "Name", "T (K)", "P (kPa)", "Mach"},
				[]float32{0.55, 1.45, 0.75, 0.85, 0.55},
				staRows,
			)
		})
	}

	plaLabels := [3]string{"Idle", "Mil", "Max AB"}
	plaVals := [3]float64{0.25, 1.0, 1.8}
	altVals := [3]float64{0.0, 10000.0, 15000.0}
	altLabels := [3]string{"Sea Level", components.FormatAltitude(th, altVals[1]), components.FormatAltitude(th, altVals[2])}

	var uavParams *ElectricUAVSizingParams
	if pr.IsElectric || pr.PropType == "electric" {
		var selSpec model.PropulsionSpec
		if m != nil && len(m.Propulsion) > 0 {
			idx := p.propList.Selected
			if idx < 0 || idx >= len(m.Propulsion) {
				idx = 0
			}
			selSpec = m.Propulsion[idx]
		}
		up := p.uavCard.Params(selSpec, pr, snap.LiveAero.VelocityMS)
		uavParams = &up
	}
	chartBundle := BuildPropulsionCharts(pr, m, p.propList.Selected, uavParams)

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			tb := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return toolbarLabel(gtx, th, "PLA") }),
			}
			for i := 0; i < 3; i++ {
				idx := i
				tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.plaClicks[idx], plaLabels[idx], components.ButtonSecondary, components.ButtonCompact, plaIdx == idx, func() {
							p.ctrl.SetPropConditionAsync(plaVals[idx], alt, nil)
						})
					})
				}))
			}
			tb = append(tb,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return toolbarLabel(gtx, th, "Alt") }),
			)
			for i := 0; i < 3; i++ {
				idx := i
				tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.altClicks[idx], altLabels[idx], components.ButtonSecondary, components.ButtonCompact, altIdx == idx, func() {
							p.ctrl.SetPropConditionAsync(pla, altVals[idx], nil)
						})
					})
				}))
			}
			return flatToolbar(gtx, th, 26, tb...)
		}),
		layout.Flexed(0.56, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(gtx.Constraints.Max.X, 1)
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
			return layout.Dimensions{Size: sz}
		}),
		layout.Flexed(0.44, func(gtx layout.Context) layout.Dimensions {
			return LayoutPropulsionCharts(gtx, th, chartBundle, &p.chartTt, &p.chartPt, &p.propChartToggle, &p.showAltPropPlot)
		}),
	)
}

// StructVnPanel renders a flat desktop engineering view strip for V-n Envelope,
// Wingbox & Allowables, Aeroelastic FSI, Thermal Soak, Constraint Sizing, Materials,
// SAWE Mass & CG Envelope (#77/#78/#110), and Model Health Checklist (#109).
type StructVnPanel struct {
	ctrl        *app.Controller
	tab         int // 0=V-n, 1=Wingbox, 2=FSI, 3=Thermal, 4=Sizing, 5=Materials, 6=Mass&CG, 7=Health, 8=W5 Flutter, 9=CG Potato
	tabClicks   [10]widget.Clickable
	tabList     widget.List
	list        widget.List
	chartVn     charts.State
	chartSizing charts.State
	materials   MaterialsLibrarySection
	w7          structW7State
	w8          *AeroStructW8SubTab
	potato      *CGPotatoSubTab
}

func (p *StructVnPanel) ID() dock.PanelID { return "struct_vn" }
func (p *StructVnPanel) Title() string    { return "Structures & FSI" }

func (p *StructVnPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	vn := p.ctrl.LiveVnSnapshot()
	st := p.ctrl.LiveStructSnapshot()
	structErr := p.ctrl.LiveStructError()

	mosVal, massVal, vfVal, qdVal := "—", "—", "—", "—"
	mosCol := th.Pal.TextPrimary
	if st != nil {
		mosVal = fmt.Sprintf("%+.2f", st.Sizing.MinOverallMoS)
		if st.Sizing.MinOverallMoS < 0 {
			mosCol = th.Pal.StatusCritical
		}
		massVal = components.FormatMass(th, st.Sizing.WingboxMassKg)
		vfVal = components.FormatSpeed(th, st.Flutter.FlutterSpeedMS)
		qdVal = fmt.Sprintf("%.1f kPa", st.StaticAero.QDivergencePa/1000.0)
	} else if structErr != "" {
		mosVal = "FAULT"
		mosCol = th.Pal.StatusCritical
	}

	tabs := [10]string{"V-n", "Wingbox", "Flutter/FSI", "Thermal", "Sizing", "Materials", "Mass & CG", "Health", "W5 Flutter", "CG Potato"}
	p.tabList.Axis = layout.Horizontal

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return flatToolbar(gtx, th, 26,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return p.tabList.Layout(gtx, len(tabs), func(gtx layout.Context, idx int) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.tabClicks[idx], tabs[idx], p.tab == idx, func() {
								p.tab = idx
								p.ctrl.MarkDirty(app.DirtyCharts)
							})
						})
					})
				}),
			)
		}),
		// Compact 22dp hairline structural summary strip (zero bulky KPI tiles)
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(22))
			w := gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, h)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())
			sgtx := gtx
			sgtx.Constraints = layout.Exact(image.Pt(w, h))
			layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, "MoS "+mosVal, mosCol)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, "Wingbox "+massVal, th.Pal.AccentPrimary)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, "Vf "+vfVal, th.Pal.TextMuted)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, "qD "+qdVal, th.Pal.TextMuted)
				}),
			)
			return layout.Dimensions{Size: image.Pt(w, h)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if structErr != "" {
				return layoutSolverDiagnosticBanner(gtx, th, true, "FAULT", structErr)
			}
			return layout.Dimensions{}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch p.tab {
			case 1:
				return p.layoutWingbox(gtx, th)
			case 2:
				return p.layoutFSI(gtx, th)
			case 3:
				return p.layoutThermal(gtx, th)
			case 4:
				return p.layoutSizing(gtx, th)
			case 5:
				return p.materials.LayoutWithController(gtx, th, p.ctrl)
			case StructVnTabMassCG:
				return p.layoutMassCG(gtx, th)
			case StructVnTabHealth:
				return p.layoutModelHealth(gtx, th)
			case 8:
				if p.w8 == nil {
					p.w8 = NewAeroStructW8SubTab()
					p.w8.OnSceneDirty = func() { NotifyViewportWave56Dirty(p.ctrl) }
				}
				return p.w8.LayoutFlutter(gtx, th, p.ctrl)
			case 9:
				return p.layoutCGPotato(gtx, th)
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
				xAxis := plot.AxisSpec{Label: "EAS", Unit: "m/s"}
				series := []plot.SeriesData{
					{Name: "Pos Limit", X: xPos, Y: yPos},
					{Name: "Neg Limit", X: xNeg, Y: yNeg},
				}
				if len(xPos) > 0 && len(xNeg) > 0 {
					vdX := xPos[len(xPos)-1]
					xMin, xMax := 0.0, vdX*1.05
					xAxis.Min = &xMin
					xAxis.Max = &xMax
					series = append(series, plot.SeriesData{
						Name: "V_D Limit",
						X:    []float64{vdX, vdX},
						Y:    []float64{yPos[len(yPos)-1], yNeg[len(yNeg)-1]},
					})
				}
				return charts.LayoutInteractive(gtx, th, &p.chartVn, plot.PlotSpec{
					Kind:   plot.KindVn,
					Title:  fmt.Sprintf("%s V-n Envelope (+%.1fg / %.1fg Limit)", vn.Standard, vn.NMax, vn.NMin),
					XAxis:  xAxis,
					YAxis:  plot.AxisSpec{Label: "Load Factor Nz", Unit: "g"},
					Series: series,
				})
			}
		}),
	)
}

func (p *StructVnPanel) layoutWingbox(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	st := p.ctrl.LiveStructSnapshot()
	rows := p.w7.layoutStructuralParamRows(th, p.ctrl)
	if st == nil {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return textLinesPanel(gtx, th, []string{"Structural wingbox sizing unavailable. Click Apply & Size Wingbox above."})
		})
		p.list.Axis = layout.Vertical
		return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}
	skinRows := make([][]components.TableCell, 0, min(len(st.Sizing.Skins), 12))
	for i, sk := range st.Sizing.Skins {
		if i >= 12 {
			break
		}
		tone := components.ToneNeutral
		if sk.MoSBend < 0 || sk.MoSBuckle < 0 {
			tone = components.ToneCritical
		}
		skinRows = append(skinRows, []components.TableCell{
			{Text: sk.Side},
			{Text: fmt.Sprintf("%.2f m", sk.StationY)},
			{Text: fmt.Sprintf("%.2f mm", sk.GaugeM*1000.0)},
			{Text: fmt.Sprintf("%.0f MPa", sk.SigmaAppPa/1e6)},
			{Text: fmt.Sprintf("%+.2f", sk.MoSBend)},
			{Text: fmt.Sprintf("%+.2f", sk.MoSBuckle), IsBadge: true, Tone: tone},
		})
	}
	sparRows := make([][]components.TableCell, 0, min(len(st.Sizing.Spars), 12))
	for i, sp := range st.Sizing.Spars {
		if i >= 12 {
			break
		}
		tone := components.ToneNeutral
		if sp.MoSShear < 0 {
			tone = components.ToneCritical
		}
		sparRows = append(sparRows, []components.TableCell{
			{Text: sp.Location},
			{Text: fmt.Sprintf("%.2f m", sp.StationY)},
			{Text: fmt.Sprintf("%.2f mm", sp.WebGaugeM*1000.0)},
			{Text: sp.MaterialAMS},
			{Text: fmt.Sprintf("%+.2f", sp.MoSShear), IsBadge: true, Tone: tone},
		})
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Wingbox Summary & Allowables", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Minimum Overall MoS", fmt.Sprintf("%+.2f (Ultimate FS=1.5)", st.Sizing.MinOverallMoS), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Wingbox Structural Mass", components.FormatMass(th, st.Sizing.WingboxMassKg), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Flutter Margin", fmt.Sprintf("%.1f%% (Vf = %s)", st.Sizing.FlutterMarginPct, components.FormatSpeed(th, st.Flutter.FlutterSpeedMS)), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Skin Panels (Bending & Buckling)", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(skinRows) == 0 {
				return textLinesPanel(gtx, th, []string{"No skin panel stations computed."})
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Side", "Station Y", "Gauge", "Stress", "MoS Bend", "MoS Buckle"},
				[]float32{0.7, 0.8, 0.8, 0.9, 0.8, 0.85},
				skinRows,
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Spar Webs (Shear Allowables)", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(sparRows) == 0 {
				return textLinesPanel(gtx, th, []string{"No spar stations computed."})
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Spar", "Station Y", "Web Gauge", "Material", "MoS Shear"},
				[]float32{0.9, 0.75, 0.8, 1.35, 0.8},
				sparRows,
			)
		},
	)

	p.list.Axis = layout.Vertical
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *StructVnPanel) layoutFSI(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	fsiRes, _, _ := p.ctrl.EnsureFSIAndThermal()
	st := p.ctrl.LiveStructSnapshot()

	var props [][2]string
	if fsiRes != nil {
		props = append(props,
			[2]string{"Elastic / Rigid CL Ratio", fmt.Sprintf("%.3f", fsiRes.CLRatio)},
			[2]string{"Max Tip Deflection", components.FormatUnitValue(th.Units, components.QuantityLength, fsiRes.MaxTipDeflectionM, 3)},
			[2]string{"Max Elastic Twist", fmt.Sprintf("%+.2f deg", fsiRes.MaxAbsElasticTwistDeg)},
		)
	}
	if st != nil {
		props = append(props,
			[2]string{"Divergence Dynamic Pressure qD", fmt.Sprintf("%.1f kPa", st.StaticAero.QDivergencePa/1000.0)},
			[2]string{"Flutter Speed Vf", components.FormatSpeed(th, st.Flutter.FlutterSpeedMS)},
			[2]string{"Flutter Margin", fmt.Sprintf("%.1f%%", st.Sizing.FlutterMarginPct)},
		)
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Coupled Static & Dynamic Aeroelastic FSI", true, nil)
		},
	}
	for idx, kv := range props {
		k, v, even := kv[0], kv[1], idx%2 == 1
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, k, v, even)
		})
	}

	p.list.Axis = layout.Vertical
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *StructVnPanel) layoutThermal(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	_, zones, mats := p.ctrl.EnsureFSIAndThermal()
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
		tone := components.ToneNeutral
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

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Supersonic Thermal Soak Zones", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Zone", "T_rec", "T_eq", "Heat Flux"},
				[]float32{1.4, 0.8, 0.8, 0.9},
				zoneRows,
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Material Thermal Stress Audit", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Material", "T_max", "Margin", "MoS", "Status"},
				[]float32{1.5, 0.7, 0.7, 0.7, 0.7},
				matRows,
			)
		},
	}

	p.list.Axis = layout.Vertical
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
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
	return charts.LayoutInteractive(gtx, th, &p.chartSizing, plot.PlotSpec{
		Kind: plot.KindLine,
		Title: fmt.Sprintf("Constraint Diagram T/W vs W/S (Opt W/S=%.0f Pa, T/W=%.2f)",
			diag.OptimalPoint.WSPa, diag.OptimalPoint.TWSL),
		XAxis:  plot.AxisSpec{Label: "Wing Loading W/S", Unit: "N/m^2"},
		YAxis:  plot.AxisSpec{Label: "Thrust-to-Weight T/W"},
		Series: series,
	})
}

// shortEngineLabel condenses verbose propulsion cycle titles into a crisp
// engineering label so Operating Point never truncates in 2-column property tables.
func shortEngineLabel(name string) string {
	switch {
	case strings.Contains(name, "F119"):
		return "F119 Turbofan"
	case strings.Contains(name, "F100"):
		return "F100 Turbofan"
	case strings.Contains(name, "JT9D"):
		return "JT9D Turbofan (x4)"
	case strings.Contains(name, "Lycoming"):
		return "O-320 Piston"
	case strings.Contains(name, "HALE"):
		return "HALE Turboprop"
	default:
		if r := []rune(name); len(r) > 18 {
			return strings.TrimSpace(string(r[:18]))
		}
		return name
	}
}
