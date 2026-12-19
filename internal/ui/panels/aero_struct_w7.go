package panels

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// AeroPolarChart* constants identify AeroPolarPanel tab indices.
const (
	AeroPolarChartCLAlpha   = 0
	AeroPolarChartDragPolar = 1
	AeroPolarChartSpanload  = 2
	AeroPolarChartAirfoil   = 3
	AeroPolarChartCmAlpha   = 4
	AeroPolarChartStallRe   = 5
	AeroPolarChartRocket    = 6
)

// aeroDeckW7State holds Wave 7-6 interactive sweep (#98), coupled 1g trim (#94),
// AVL stability/control derivatives (#96), and VLM hinge-moment servo torque (#114) UI state.
type aeroDeckW7State struct {
	catSweepClick widget.Clickable
	catTrimClick  widget.Clickable
	catStabClick  widget.Clickable
	catServoClick widget.Clickable

	sweepOpen bool
	trimOpen  bool
	stabOpen  bool
	servoOpen bool
	inited    bool

	slAlphaMin  widget.Float
	slAlphaMax  widget.Float
	slAlphaStep widget.Float
	slBeta      widget.Float
	slHeightAGL widget.Float
	slElevDefl  widget.Float
	slFlapDefl  widget.Float
	slAilDefl   widget.Float
	slRudDefl   widget.Float
	slVneMS     widget.Float

	waveDragClick widget.Clickable
	solverEnum    components.PropEnumState

	runSweepClick widget.Clickable
	runTrimClick  widget.Clickable
}

func (s *aeroDeckW7State) ensureInit() {
	if s.inited {
		return
	}
	s.sweepOpen = true
	s.trimOpen = true
	s.stabOpen = false
	s.servoOpen = false
	s.inited = true
}

func (s *aeroDeckW7State) layoutRows(th *theme.Theme, ctrl *app.Controller) []layout.Widget {
	if ctrl == nil {
		return nil
	}
	s.ensureInit()

	p := ctrl.AeroSweepParamsSnapshot()
	sweep := ctrl.LastAeroSweepSnapshot()
	sweepBusy := ctrl.IsAeroSweepRunning()
	sweepErr := ctrl.LastAeroSweepError()
	trim := ctrl.LastCoupledTrimSnapshot()
	trimBusy := ctrl.IsCoupledTrimRunning()
	trimErr := ctrl.LastCoupledTrimError()
	live := ctrl.SnapshotLivePhysics().LiveAero

	components.SetSliderNorm(&s.slAlphaMin, p.AlphaMinDeg, -16.0, 4.0)
	components.SetSliderNorm(&s.slAlphaMax, p.AlphaMaxDeg, 4.0, 30.0)
	components.SetSliderNorm(&s.slAlphaStep, p.AlphaStepDeg, 0.5, 5.0)
	components.SetSliderNorm(&s.slBeta, p.BetaDeg, -20.0, 20.0)
	components.SetSliderNorm(&s.slHeightAGL, p.HeightAGL, 0.0, 50.0)
	components.SetSliderNorm(&s.slElevDefl, p.ElevatorDeflDeg, -25.0, 25.0)
	components.SetSliderNorm(&s.slFlapDefl, p.FlapDeflDeg, -10.0, 45.0)
	components.SetSliderNorm(&s.slAilDefl, p.AileronDeflDeg, -25.0, 25.0)
	components.SetSliderNorm(&s.slRudDefl, p.RudderDeflDeg, -25.0, 25.0)
	components.SetSliderNorm(&s.slVneMS, p.VneMS, 0.0, 400.0)

	var rows []layout.Widget

	// 1. Interactive Aero Sweep (#98)
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &s.catSweepClick, "Interactive Aero Sweep", s.sweepOpen, func() {
			s.sweepOpen = !s.sweepOpen
		})
	})
	if s.sweepOpen {
		rows = append(rows, s.layoutSweepControls(th, ctrl, p, sweep, sweepBusy, sweepErr)...)
	}

	// 2. Coupled 1g Trim (#94)
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &s.catTrimClick, "Coupled 1g Trim (L=W, Cm=0)", s.trimOpen, func() {
			s.trimOpen = !s.trimOpen
		})
	})
	if s.trimOpen {
		rows = append(rows, s.layoutCoupledTrimRows(th, ctrl, live, trim, trimBusy, trimErr)...)
	}

	// 3. AVL-Style Stability & Control Derivatives (#96)
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &s.catStabClick, "AVL Stability & Control Derivatives", s.stabOpen, func() {
			s.stabOpen = !s.stabOpen
		})
	})
	if s.stabOpen {
		rows = append(rows, layoutStabilityDerivativeRows(th, sweep)...)
	}

	// 4. VLM Hinge-Moment Servo Torque at V_NE (#114)
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &s.catServoClick, "VLM Hinge-Moment Servo Torque (V_NE)", s.servoOpen, func() {
			s.servoOpen = !s.servoOpen
		})
	})
	if s.servoOpen {
		rows = append(rows, layoutServoTorqueRows(th, sweep)...)
	}

	return rows
}

func (s *aeroDeckW7State) layoutSweepControls(
	th *theme.Theme,
	ctrl *app.Controller,
	p app.AeroSweepParams,
	sweep *geombridge.AeroPolarSweepResult,
	busy bool,
	errMsg string,
) []layout.Widget {
	updateParam := func(mut func(*app.AeroSweepParams)) {
		next := ctrl.AeroSweepParamsSnapshot()
		mut(&next)
		ctrl.SetAeroSweepParams(next)
	}
	vneLabel := "Auto"
	if p.VneMS > 0 {
		vneLabel = fmt.Sprintf("%.0f m/s", p.VneMS)
	}
	solverOpts := []string{"auto", "vlm", "barrowman"}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Alpha Min", fmt.Sprintf("%.1f deg", p.AlphaMinDeg), &s.slAlphaMin, p.AlphaMinDeg, -16.0, 4.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.AlphaMinDeg = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Alpha Max", fmt.Sprintf("%.1f deg", p.AlphaMaxDeg), &s.slAlphaMax, p.AlphaMaxDeg, 4.0, 30.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.AlphaMaxDeg = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Alpha Step", fmt.Sprintf("%.1f deg", p.AlphaStepDeg), &s.slAlphaStep, p.AlphaStepDeg, 0.5, 5.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.AlphaStepDeg = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Sideslip Beta", fmt.Sprintf("%+.1f deg", p.BetaDeg), &s.slBeta, p.BetaDeg, -20.0, 20.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.BetaDeg = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Height AGL", fmt.Sprintf("%.1f m", p.HeightAGL), &s.slHeightAGL, p.HeightAGL, 0.0, 50.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.HeightAGL = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Elevator", fmt.Sprintf("%+.1f deg", p.ElevatorDeflDeg), &s.slElevDefl, p.ElevatorDeflDeg, -25.0, 25.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.ElevatorDeflDeg = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Flap Defl", fmt.Sprintf("%+.1f deg", p.FlapDeflDeg), &s.slFlapDefl, p.FlapDeflDeg, -10.0, 45.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.FlapDeflDeg = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Aileron", fmt.Sprintf("%+.1f deg", p.AileronDeflDeg), &s.slAilDefl, p.AileronDeflDeg, -25.0, 25.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.AileronDeflDeg = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Rudder", fmt.Sprintf("%+.1f deg", p.RudderDeflDeg), &s.slRudDefl, p.RudderDeflDeg, -25.0, 25.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.RudderDeflDeg = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "V_NE Speed", vneLabel, &s.slVneMS, p.VneMS, 0.0, 400.0)
			if ev.Changed || ev.DragEnd {
				updateParam(func(sp *app.AeroSweepParams) { sp.VneMS = ev.Value })
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Wave Drag", p.IncludeWaveDrag, false, &s.waveDragClick, func() {
				updateParam(func(sp *app.AeroSweepParams) { sp.IncludeWaveDrag = !sp.IncludeWaveDrag })
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowEnum(gtx, th, &s.solverEnum, "Solver Mode", p.SolverOverride, solverOpts, true, func(sel string) {
				updateParam(func(sp *app.AeroSweepParams) { sp.SolverOverride = sel })
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			lbl := "Run Aero Sweep"
			if busy {
				lbl = "Running Sweep..."
			}
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &s.runSweepClick, lbl, components.ButtonPrimary, components.ButtonCompact, false, func() {
					if !busy {
						ctrl.StartAeroSweepAsync()
					}
				})
			})
		},
	}

	if errMsg != "" {
		msg := errMsg
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Sweep Error", msg, false)
		})
	} else if sweep != nil {
		summary := fmt.Sprintf("%s | %d pts | CL_max=%.2f @ %.1f deg",
			sweep.Mode, len(sweep.Points), sweep.Stall.CLMax, sweep.Stall.AlphaStallDeg)
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Sweep Result", summary, false)
		})
	}
	return rows
}

func (s *aeroDeckW7State) layoutCoupledTrimRows(
	th *theme.Theme,
	ctrl *app.Controller,
	live app.LiveAeroState,
	trim *geombridge.CoupledTrimResult,
	busy bool,
	errMsg string,
) []layout.Widget {
	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			lbl := "Solve 1g Trim"
			if busy {
				lbl = "Solving 1g Trim..."
			}
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &s.runTrimClick, lbl, components.ButtonSecondary, components.ButtonCompact, false, func() {
					if !busy {
						ctrl.StartCoupled1gTrimAsync(0, live.VelocityMS)
					}
				})
			})
		},
	}
	if errMsg != "" {
		msg := errMsg
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Trim Error", msg, false)
		})
		return rows
	}
	if trim == nil {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Status", "Click Solve 1g Trim to evaluate L=W & Cm=0", false)
		})
		return rows
	}
	status := "CONVERGED"
	if !trim.Converged {
		status = "LIMIT REACHED"
	}
	kvList := [][2]string{
		{"Status", fmt.Sprintf("%s (%d iter)", status, trim.Iterations)},
		{"Trim Alpha", fmt.Sprintf("%+.2f deg", trim.AlphaDeg)},
		{"Trim Control", fmt.Sprintf("%+.2f deg (%s)", trim.ControlDeflDeg, trim.ControlName)},
		{"CL Trim / Target", fmt.Sprintf("%.3f / %.3f", trim.CLTrim, trim.CLTarget)},
		{"CD Trim (dCD)", fmt.Sprintf("%.4f (%+.4f)", trim.CDTrim, trim.TrimDragDeltaCD)},
		{"L/D Trim", fmt.Sprintf("%.2f", trim.LDTrim)},
		{"Required Thrust", fmt.Sprintf("%.1f N", trim.RequiredThrustN)},
		{"Residuals (L, Cm)", fmt.Sprintf("%+.1f N, %+.4f", trim.LiftResidualN, trim.CmResidual)},
	}
	for idx, kv := range kvList {
		k, v, even := kv[0], kv[1], idx%2 == 1
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, k, v, even)
		})
	}
	return rows
}

func layoutStabilityDerivativeRows(th *theme.Theme, sweep *geombridge.AeroPolarSweepResult) []layout.Widget {
	if sweep == nil {
		return []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Derivatives", "Run Aero Sweep to populate AVL table", false)
			},
		}
	}
	st := sweep.Stability
	stabRows := [][]components.TableCell{
		{{Text: "CL_alpha"}, {Text: fmt.Sprintf("%+.4f /rad", st.CLAlpha)}, {Text: "CL_q"}, {Text: fmt.Sprintf("%+.4f", st.CLq)}},
		{{Text: "Cm_alpha"}, {Text: fmt.Sprintf("%+.4f /rad", st.CmAlpha)}, {Text: "Cm_q"}, {Text: fmt.Sprintf("%+.4f", st.Cmq)}},
		{{Text: "CY_beta"}, {Text: fmt.Sprintf("%+.4f /rad", st.CYBeta)}, {Text: "Cl_p"}, {Text: fmt.Sprintf("%+.4f", st.Clp)}},
		{{Text: "Cl_beta"}, {Text: fmt.Sprintf("%+.4f /rad", st.ClBeta)}, {Text: "Cn_p"}, {Text: fmt.Sprintf("%+.4f", st.Cnp)}},
		{{Text: "Cn_beta"}, {Text: fmt.Sprintf("%+.4f /rad", st.CnBeta)}, {Text: "Cl_r"}, {Text: fmt.Sprintf("%+.4f", st.Clr)}},
		{{Text: "CL_adot"}, {Text: fmt.Sprintf("%+.4f", st.CLAlphaDot)}, {Text: "Cn_r"}, {Text: fmt.Sprintf("%+.4f", st.Cnr)}},
		{{Text: "Cm_adot"}, {Text: fmt.Sprintf("%+.4f", st.CmAlphaDot)}, {Text: "SM %MAC"}, {Text: fmt.Sprintf("%+.1f%%", st.StaticMarginPct)}},
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Static", "Value", "Dynamic", "Value"},
				[]float32{0.9, 1.0, 0.85, 0.9},
				stabRows,
			)
		},
	}

	if len(st.Controls) > 0 {
		ctrlRows := make([][]components.TableCell, 0, len(st.Controls))
		for _, c := range st.Controls {
			ctrlRows = append(ctrlRows, []components.TableCell{
				{Text: c.Name},
				{Text: fmt.Sprintf("%+.3f", c.CLDelta)},
				{Text: fmt.Sprintf("%+.3f", c.CmDelta)},
				{Text: fmt.Sprintf("%+.3f", c.ClDelta)},
				{Text: fmt.Sprintf("%+.3f", c.CnDelta)},
			})
		}
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Control", "CL_d", "Cm_d", "Cl_d", "Cn_d"},
				[]float32{1.2, 0.7, 0.7, 0.7, 0.7},
				ctrlRows,
			)
		})
	}
	return rows
}

func layoutServoTorqueRows(th *theme.Theme, sweep *geombridge.AeroPolarSweepResult) []layout.Widget {
	if sweep == nil || len(sweep.HingeTorques) == 0 {
		return []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Servo Torque", "Run Aero Sweep to compute V_NE hinge moments", false)
			},
		}
	}
	tRows := make([][]components.TableCell, 0, len(sweep.HingeTorques))
	for _, h := range sweep.HingeTorques {
		tRows = append(tRows, []components.TableCell{
			{Text: h.Name},
			{Text: fmt.Sprintf("%.0f m/s", h.EvalSpeedMS)},
			{Text: fmt.Sprintf("%.2f N*m", h.TorqueNm)},
			{Text: fmt.Sprintf("%.1f kg*cm", h.TorqueKgCm)},
			{Text: fmt.Sprintf("%.1f kg*cm", h.RecommendedKgCm)},
		})
	}
	return []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Surface", "V_NE", "Torque", "Servo", "Rec (2x)"},
				[]float32{1.15, 0.8, 0.9, 0.95, 0.95},
				tRows,
			)
		},
	}
}

// aeroPolarW7State holds Wave 7-6 state for AeroPolarPanel (#95, #97, #99).
type aeroPolarW7State struct {
	rocketCurveIdx    int // 0=CN(alpha), 1=CD(M), 2=X_CP(M)
	rocketCurveClicks [3]widget.Clickable
	runSweepClick     widget.Clickable
	runRocketClick    widget.Clickable
	autoSweepSent     bool
	autoRocketSent    bool
}

// BuildCmAlphaSeries returns Cm vs Alpha series (#95) from the latest sweep,
// falling back to live linearized Cm(alpha) when a sweep has not run yet.
func BuildCmAlphaSeries(live app.LiveAeroState, sweep *geombridge.AeroPolarSweepResult) ([]plot.SeriesData, string) {
	if sweep != nil && len(sweep.Points) >= 2 {
		xs := make([]float64, 0, len(sweep.Points))
		ys := make([]float64, 0, len(sweep.Points))
		for _, pt := range sweep.Points {
			xs = append(xs, pt.AlphaDeg)
			ys = append(ys, pt.Cm)
		}
		zeroY := []float64{0, 0}
		zeroX := []float64{xs[0], xs[len(xs)-1]}
		title := fmt.Sprintf("Pitching Moment Cm vs Alpha (M=%.2f, Cm_a=%+.3f /rad, SM=%.1f%%)",
			sweep.Mach, sweep.Stability.CmAlpha, sweep.Stability.StaticMarginPct)
		return []plot.SeriesData{
			{Name: "Cm(alpha) Sweep", X: xs, Y: ys},
			{Name: "Cm = 0 Trim Line", X: zeroX, Y: zeroY, Dashed: true},
		}, title
	}
	if len(live.AlphaDeg) < 2 {
		return nil, "Pitching Moment Cm vs Alpha (no polar data)"
	}
	xs := make([]float64, 0, len(live.AlphaDeg))
	ys := make([]float64, 0, len(live.AlphaDeg))
	for _, aDeg := range live.AlphaDeg {
		xs = append(xs, aDeg)
		ys = append(ys, live.Cm0+live.CmAlpha*(aDeg*math.Pi/180.0))
	}
	title := fmt.Sprintf("Pitching Moment Cm vs Alpha (M=%.2f, Cm0=%+.3f, Cm_a=%+.3f /rad)",
		live.Mach, live.Cm0, live.CmAlpha)
	return []plot.SeriesData{
		{Name: "Cm(alpha) Linear", X: xs, Y: ys},
		{Name: "Cm = 0 Trim Line", X: []float64{xs[0], xs[len(xs)-1]}, Y: []float64{0, 0}, Dashed: true},
	}, title
}

// BuildStallOnsetSeries returns local viscous Cl_max(Re) and critical Cl(y) series (#97).
func BuildStallOnsetSeries(live app.LiveAeroState, sweep *geombridge.AeroPolarSweepResult) ([]plot.SeriesData, string) {
	if sweep != nil && len(sweep.Stall.SpanY) >= 2 && len(sweep.Stall.LocalClMax2D) == len(sweep.Stall.SpanY) {
		st := sweep.Stall
		series := []plot.SeriesData{
			{Name: "Local Cl_max(Re)", X: st.SpanY, Y: st.LocalClMax2D, Dashed: true},
		}
		if len(st.CriticalCl) == len(st.SpanY) {
			series = append(series, plot.SeriesData{
				Name: fmt.Sprintf("Cl(y) @ Stall (%.1f deg)", st.AlphaStallDeg),
				X:    st.SpanY,
				Y:    st.CriticalCl,
			})
		}
		if len(live.SpanY) >= 2 && len(live.SpanCl) == len(live.SpanY) {
			series = append(series, plot.SeriesData{
				Name: "Active VLM Cl(y)",
				X:    live.SpanY,
				Y:    live.SpanCl,
			})
		}
		title := fmt.Sprintf("Local Viscous Stall Onset Cl_max(Re) | alpha_stall=%.1f deg, CL_max=%.2f (%s stall @ eta=%.2f)",
			st.AlphaStallDeg, st.CLMax, st.RootTipStall, st.StallEta)
		return series, title
	}
	if len(live.SpanY) >= 2 && len(live.SpanCl) == len(live.SpanY) {
		return []plot.SeriesData{
			{Name: "Active VLM Cl(y)", X: live.SpanY, Y: live.SpanCl},
		}, "Local Viscous Stall Onset Cl_max(Re) (run Aero Sweep for local Re envelope)"
	}
	return nil, "Local Viscous Stall Onset Cl_max(Re)"
}

// BuildRocketCurveSpec builds the PlotSpec for Rocket CN(alpha), CD(M), or X_CP(M) (#99).
func BuildRocketCurveSpec(rs *geombridge.RocketPolarSweep, curveIdx int) (plot.PlotSpec, bool) {
	if rs == nil {
		return plot.PlotSpec{}, false
	}
	switch curveIdx {
	case 1: // CD(M)
		if len(rs.MachCurve) < 2 {
			return plot.PlotSpec{}, false
		}
		ms := make([]float64, 0, len(rs.MachCurve))
		cdTot := make([]float64, 0, len(rs.MachCurve))
		cdFric := make([]float64, 0, len(rs.MachCurve))
		cdBase := make([]float64, 0, len(rs.MachCurve))
		cdWave := make([]float64, 0, len(rs.MachCurve))
		for _, pt := range rs.MachCurve {
			ms = append(ms, pt.Mach)
			cdTot = append(cdTot, pt.CDTotal)
			cdFric = append(cdFric, pt.CDFriction)
			cdBase = append(cdBase, pt.CDBase)
			cdWave = append(cdWave, pt.CDWave)
		}
		return plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("Rocket Drag Breakdown CD(M) (Alt=%.0f m, D=%.3f m)", rs.AltitudeM, rs.CaliberDM),
			XAxis: plot.AxisSpec{Label: "Mach"},
			YAxis: plot.AxisSpec{Label: "CD"},
			Series: []plot.SeriesData{
				{Name: "CD_total", X: ms, Y: cdTot},
				{Name: "CD_wave", X: ms, Y: cdWave, Dashed: true},
				{Name: "CD_base", X: ms, Y: cdBase, Dashed: true},
				{Name: "CD_friction", X: ms, Y: cdFric, Dashed: true},
			},
		}, true
	case 2: // X_CP(M)
		if len(rs.MachCurve) < 2 {
			return plot.PlotSpec{}, false
		}
		ms := make([]float64, 0, len(rs.MachCurve))
		xcps := make([]float64, 0, len(rs.MachCurve))
		for _, pt := range rs.MachCurve {
			ms = append(ms, pt.Mach)
			xcps = append(xcps, pt.XCPM)
		}
		mSpan := []float64{ms[0], ms[len(ms)-1]}
		return plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("Rocket Center of Pressure X_CP(M) vs Wet/Dry CG (D=%.3f m)", rs.CaliberDM),
			XAxis: plot.AxisSpec{Label: "Mach"},
			YAxis: plot.AxisSpec{Label: "Axial Station X", Unit: "m"},
			Series: []plot.SeriesData{
				{Name: "X_CP(M)", X: ms, Y: xcps},
				{Name: "X_CG Wet", X: mSpan, Y: []float64{rs.XCGWetM, rs.XCGWetM}, Dashed: true},
				{Name: "X_CG Dry", X: mSpan, Y: []float64{rs.XCGDryM, rs.XCGDryM}, Dashed: true},
			},
		}, true
	default: // CN(alpha)
		if len(rs.AlphaCurve) < 2 {
			return plot.PlotSpec{}, false
		}
		as := make([]float64, 0, len(rs.AlphaCurve))
		cns := make([]float64, 0, len(rs.AlphaCurve))
		cls := make([]float64, 0, len(rs.AlphaCurve))
		cms := make([]float64, 0, len(rs.AlphaCurve))
		for _, pt := range rs.AlphaCurve {
			as = append(as, pt.AlphaDeg)
			cns = append(cns, pt.CN)
			cls = append(cls, pt.CL)
			cms = append(cms, pt.CM)
		}
		return plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("Rocket Normal Force CN(alpha) (M_ref=%.2f, D=%.3f m)", rs.RefMach, rs.CaliberDM),
			XAxis: plot.AxisSpec{Label: "Alpha", Unit: "deg"},
			YAxis: plot.AxisSpec{Label: "Force / Moment Coeff"},
			Series: []plot.SeriesData{
				{Name: "CN(alpha)", X: as, Y: cns},
				{Name: "CL(alpha)", X: as, Y: cls, Dashed: true},
				{Name: "Cm(alpha)", X: as, Y: cms, Dashed: true},
			},
		}, true
	}
}

func (p *AeroPolarPanel) layoutCmAlphaTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	sweep := p.ctrl.LastAeroSweepSnapshot()
	if sweep == nil && !p.w7.autoSweepSent && !p.ctrl.IsAeroSweepRunning() {
		p.w7.autoSweepSent = true
		p.ctrl.StartAeroSweepAsync()
	}
	series, title := BuildCmAlphaSeries(p.ctrl.SnapshotLivePhysics().LiveAero, sweep)
	if len(series) == 0 {
		return textLinesPanel(gtx, th, []string{"Computing Cm vs Alpha pitching moment polar..."})
	}
	return charts.LayoutInteractive(gtx, th, &p.chartStates[AeroPolarChartCmAlpha], plot.PlotSpec{
		Kind:   plot.KindLine,
		Title:  title,
		XAxis:  plot.AxisSpec{Label: "Alpha", Unit: "deg"},
		YAxis:  plot.AxisSpec{Label: "Cm"},
		Series: series,
	})
}

func (p *AeroPolarPanel) layoutStallOnsetTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	sweep := p.ctrl.LastAeroSweepSnapshot()
	busy := p.ctrl.IsAeroSweepRunning()
	if sweep == nil && !p.w7.autoSweepSent && !busy {
		p.w7.autoSweepSent = true
		p.ctrl.StartAeroSweepAsync()
	}
	series, title := BuildStallOnsetSeries(p.ctrl.SnapshotLivePhysics().LiveAero, sweep)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := "Refresh Sweep"
			if busy {
				lbl = "Sweeping..."
			}
			status := "Pending sweep"
			if sweep != nil {
				status = fmt.Sprintf("alpha_stall=%.1f deg | CL_max=%.2f | %s stall (Y=%.2f m)",
					sweep.Stall.AlphaStallDeg, sweep.Stall.CLMax, sweep.Stall.RootTipStall, sweep.Stall.StallSpanY)
			}
			return flatToolbar(gtx, th, 24,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return toolbarLabel(gtx, th, status)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.w7.runSweepClick, lbl, false, func() {
						if !busy {
							p.ctrl.StartAeroSweepAsync()
						}
					})
				}),
			)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(series) == 0 {
				return textLinesPanel(gtx, th, []string{"Computing local viscous Cl_max(Re) stall onset..."})
			}
			return charts.LayoutInteractive(gtx, th, &p.chartStates[AeroPolarChartStallRe], plot.PlotSpec{
				Kind:   plot.KindLine,
				Title:  title,
				XAxis:  plot.AxisSpec{Label: "Spanwise Y", Unit: "m"},
				YAxis:  plot.AxisSpec{Label: "Section Cl"},
				Series: series,
			})
		}),
	)
}

func (p *AeroPolarPanel) layoutRocketTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	rs := p.ctrl.LastRocketSweepSnapshot()
	busy := p.ctrl.IsRocketSweepRunning()
	if rs == nil && !p.w7.autoRocketSent && !busy {
		p.w7.autoRocketSent = true
		p.ctrl.StartRocketPolarSweepAsync()
	}
	curveLabels := [3]string{"CN(alpha)", "CD(M)", "X_CP(M)"}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			tb := make([]layout.FlexChild, 0, 5)
			for i := 0; i < 3; i++ {
				idx := i
				tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.w7.rocketCurveClicks[idx], curveLabels[idx], p.w7.rocketCurveIdx == idx, func() {
							p.w7.rocketCurveIdx = idx
							p.ctrl.MarkDirty(app.DirtyCharts)
						})
					})
				}))
			}
			btnLbl := "Refresh Rocket"
			if busy {
				btnLbl = "Computing..."
			}
			tb = append(tb,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.w7.runRocketClick, btnLbl, false, func() {
						if !busy {
							p.ctrl.StartRocketPolarSweepAsync()
						}
					})
				}),
			)
			return flatToolbar(gtx, th, 24, tb...)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			spec, ok := BuildRocketCurveSpec(rs, p.w7.rocketCurveIdx)
			if !ok {
				if busy {
					return textLinesPanel(gtx, th, []string{"Computing Barrowman/supersonic Rocket CN(alpha), CD(M), and X_CP(M) curves..."})
				}
				return textLinesPanel(gtx, th, []string{"No rocket fuselage/fin sweep available. Add a fuselage and click Refresh Rocket."})
			}
			return charts.LayoutInteractive(gtx, th, &p.chartStates[AeroPolarChartRocket], spec)
		}),
	)
}
