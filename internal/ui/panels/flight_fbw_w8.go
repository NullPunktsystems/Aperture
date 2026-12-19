package panels

import (
	"fmt"
	"math"
	"sync"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var (
	w8TrimModes = [4]flight.TrimMode{
		flight.TrimLevelCruise,
		flight.TrimClimbDescent,
		flight.TrimSteadyTurn,
		flight.TrimCrosswind,
	}
	w8TrimModeLabels = []string{"Level", "Climb", "Turn", "Crosswind"}

	w8Excitations = [4]flight.ExcitationKind{
		flight.Excitation3211,
		flight.ExcitationDoublet,
		flight.ExcitationDryden,
		flight.Excitation3211WithDryden,
	}
	w8ExcitationLabels = []string{"3-2-1-1", "Doublet", "Dryden", "3211+Gust"}

	w8Axes       = [3]string{"pitch", "roll", "yaw"}
	w8AxisLabels = []string{"Pitch", "Roll", "Yaw"}

	w8DrydenSevs = [3]flight.DrydenSeverity{
		flight.DrydenLight,
		flight.DrydenModerate,
		flight.DrydenSevere,
	}
	w8DrydenSevLabels = []string{"Light", "Moderate", "Severe"}

	w8DynamicModes = [4]flight.DynamicModeKind{
		flight.ModeShortPeriod,
		flight.ModePhugoid,
		flight.ModeDutchRoll,
		flight.ModeSpiral,
	}
	w8DynamicModeLabels = []string{"Short Period", "Phugoid", "Dutch Roll", "Spiral"}
)

type telemetryW8State struct {
	mu          sync.RWMutex
	initialized bool
	viewMode    int // 0=Live 6-DOF, 1=Trim & 3-2-1-1

	// #133 Multi-Mode Nonlinear Trim parameters & async results
	trimModeIdx int
	tasMS       float64
	altM        float64
	gammaDeg    float64
	bankDeg     float64
	crosswindMS float64
	trimSeq     uint64
	trimRunning bool
	trimResult  *flight.MultiModeTrimResult
	trimSuite   *flight.MultiModeTrimSuite
	trimErr     string

	// #133 Dryden Turbulence & 3-2-1-1 Response parameters & async results
	exciteIdx    int
	axisIdx      int
	drydenSevIdx int
	plotChanIdx  int // 0=Alpha & Rate, 1=Nz, 2=Gust & Input
	respSeq      uint64
	respRunning  bool
	respTrace    *flight.ResponseTrace
	respErr      string

	// Retained Gio UI widgets
	btnViewLive    widget.Clickable
	btnViewW8      widget.Clickable
	trimModeClicks [4]widget.Clickable
	exciteClicks   [4]widget.Clickable
	axisClicks     [3]widget.Clickable
	sevClicks      [3]widget.Clickable
	plotChanClicks [3]widget.Clickable
	btnSolveTrim   widget.Clickable
	btnRunResp     widget.Clickable
	slTAS          widget.Float
	slAlt          widget.Float
	slGamma        widget.Float
	slBank         widget.Float
	slXwind        widget.Float
	list           widget.List
	respChart      charts.State
}

func (p *TelemetryStripPanel) initW8Defaults() {
	p.w8.mu.Lock()
	defer p.w8.mu.Unlock()
	if p.w8.initialized {
		return
	}
	p.w8.initialized = true
	p.w8.tasMS = 75.0
	p.w8.altM = 1500.0
	p.w8.gammaDeg = 4.0
	p.w8.bankDeg = 30.0
	p.w8.crosswindMS = 8.0
	p.w8.drydenSevIdx = 1 // Moderate
	if p.ctrl != nil {
		if trimRes := p.ctrl.SnapshotLivePhysics().LiveFlight.TrimRes; trimRes != nil {
			if tas := trimRes.State.VelBody.Norm(); !math.IsNaN(tas) && !math.IsInf(tas, 0) && tas >= 15.0 {
				p.w8.tasMS = tas
			}
			if alt := trimRes.State.AltM; !math.IsNaN(alt) && !math.IsInf(alt, 0) && alt >= 0 {
				p.w8.altM = alt
			}
		}
	}
}

// RunMultiModeTrimAsync solves nonlinear 6-DOF trim for the requested mode and
// full 4-mode suite asynchronously off the Gio UI thread.
func (p *TelemetryStripPanel) RunMultiModeTrimAsync(mode flight.TrimMode, tas, altM, gammaDeg, bankDeg, crosswindMS float64) {
	if p == nil || p.ctrl == nil {
		return
	}
	coupled := p.ctrl.SnapshotLivePhysics().LiveFlight.Coupled
	if coupled == nil || coupled.Sim == nil {
		p.w8.mu.Lock()
		p.w8.trimErr = "flight model unavailable (solve trim first)"
		p.w8.mu.Unlock()
		return
	}
	simCopy := *coupled.Sim

	p.w8.mu.Lock()
	p.w8.initialized = true
	p.w8.tasMS = tas
	p.w8.altM = altM
	p.w8.gammaDeg = gammaDeg
	p.w8.bankDeg = bankDeg
	p.w8.crosswindMS = crosswindMS
	p.w8.trimSeq++
	seq := p.w8.trimSeq
	p.w8.trimRunning = true
	p.w8.trimErr = ""
	p.w8.mu.Unlock()
	p.ctrl.MarkDirty(app.DirtyLayout)

	go func() {
		gammaRad := gammaDeg * math.Pi / 180.0
		bankRad := bankDeg * math.Pi / 180.0
		req := flight.MultiModeTrimRequest{
			Mode:        mode,
			TAS:         tas,
			AltM:        altM,
			GammaRad:    gammaRad,
			BankPhiRad:  bankRad,
			CrosswindMS: crosswindMS,
		}
		res, err := flight.SolveMultiModeTrim(&simCopy, req)
		suite, _ := flight.SolveAllTrimModes(&simCopy, tas, altM, gammaRad, bankRad, crosswindMS)

		p.w8.mu.Lock()
		if p.w8.trimSeq != seq {
			p.w8.mu.Unlock()
			return
		}
		p.w8.trimRunning = false
		if err != nil {
			p.w8.trimErr = err.Error()
		} else {
			p.w8.trimResult = res
			p.w8.trimSuite = suite
			p.w8.trimErr = ""
		}
		p.w8.mu.Unlock()
		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCharts)
	}()
}

// MultiModeTrimSnapshot returns a concurrency-safe snapshot of the async multi-mode trim state.
func (p *TelemetryStripPanel) MultiModeTrimSnapshot() (bool, *flight.MultiModeTrimResult, *flight.MultiModeTrimSuite, string) {
	if p == nil {
		return false, nil, nil, ""
	}
	p.w8.mu.RLock()
	defer p.w8.mu.RUnlock()
	return p.w8.trimRunning, p.w8.trimResult, p.w8.trimSuite, p.w8.trimErr
}

// RunResponseSimAsync runs a 6-DOF Dryden turbulence / 3-2-1-1 time-domain
// excitation response simulation off the Gio UI thread.
func (p *TelemetryStripPanel) RunResponseSimAsync(excite flight.ExcitationKind, axis string, sev flight.DrydenSeverity) {
	if p == nil || p.ctrl == nil {
		return
	}
	lf := p.ctrl.SnapshotLivePhysics().LiveFlight
	coupled := lf.Coupled
	if coupled == nil || coupled.Sim == nil {
		p.w8.mu.Lock()
		p.w8.respErr = "flight model unavailable"
		p.w8.mu.Unlock()
		return
	}
	simCopy := *coupled.Sim

	p.w8.mu.Lock()
	var baseTrim *flight.TrimResult
	if p.w8.trimResult != nil && p.w8.trimResult.Trim != nil {
		cp := *p.w8.trimResult.Trim
		baseTrim = &cp
	} else if lf.TrimRes != nil {
		cp := *lf.TrimRes
		baseTrim = &cp
	}
	if baseTrim == nil {
		p.w8.respErr = "no trim equilibrium available"
		p.w8.mu.Unlock()
		return
	}
	p.w8.respSeq++
	seq := p.w8.respSeq
	p.w8.respRunning = true
	p.w8.respErr = ""
	p.w8.mu.Unlock()
	p.ctrl.MarkDirty(app.DirtyLayout)

	go func() {
		altAGL := math.Max(100.0, baseTrim.State.AltM)
		tas := math.Max(15.0, baseTrim.State.VelBody.Norm())
		span := 10.0
		if coupled.Model != nil && coupled.Model.Ref.BRef > 0.5 {
			span = coupled.Model.Ref.BRef
		}
		cfg := flight.ResponseSimConfig{
			Excitation:   excite,
			Axis:         axis,
			AmplitudeRad: 0.035,
			UnitStepS:    0.35,
			StartTimeS:   0.5,
			DurationS:    8.0,
			DtS:          0.02,
			Dryden: &flight.DrydenConfig{
				Severity:  sev,
				AltAGLM:   altAGL,
				TAS:       tas,
				WingspanM: span,
				Seed:      1337,
			},
		}
		trace, err := flight.SimulateResponse(&simCopy, baseTrim, cfg)

		p.w8.mu.Lock()
		if p.w8.respSeq != seq {
			p.w8.mu.Unlock()
			return
		}
		p.w8.respRunning = false
		if err != nil {
			p.w8.respErr = err.Error()
		} else {
			p.w8.respTrace = trace
			p.w8.respErr = ""
		}
		p.w8.mu.Unlock()
		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCharts)
	}()
}

// ResponseSimSnapshot returns a concurrency-safe snapshot of the async response simulation.
func (p *TelemetryStripPanel) ResponseSimSnapshot() (bool, *flight.ResponseTrace, string) {
	if p == nil {
		return false, nil, ""
	}
	p.w8.mu.RLock()
	defer p.w8.mu.RUnlock()
	return p.w8.respRunning, p.w8.respTrace, p.w8.respErr
}

func (p *TelemetryStripPanel) layoutW8TrimAndResponse(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.initW8Defaults()
	p.w8.mu.RLock()
	modeIdx := p.w8.trimModeIdx
	tas := p.w8.tasMS
	alt := p.w8.altM
	gamma := p.w8.gammaDeg
	bank := p.w8.bankDeg
	xwind := p.w8.crosswindMS
	trimRunning := p.w8.trimRunning
	trimRes := p.w8.trimResult
	trimSuite := p.w8.trimSuite
	trimErr := p.w8.trimErr
	exciteIdx := p.w8.exciteIdx
	axisIdx := p.w8.axisIdx
	sevIdx := p.w8.drydenSevIdx
	plotChan := p.w8.plotChanIdx
	respRunning := p.w8.respRunning
	respTrace := p.w8.respTrace
	respErr := p.w8.respErr
	p.w8.mu.RUnlock()

	p.w8.list.Axis = layout.Vertical
	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Multi-Mode Nonlinear 6-DOF Trim", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(gtx, th, w8TrimModeLabels, modeIdx, p.w8.trimModeClicks[:], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(24)}, func(idx int) {
					p.w8.mu.Lock()
					p.w8.trimModeIdx = idx
					p.w8.mu.Unlock()
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Trim TAS", fmt.Sprintf("%.0f m/s", tas), &p.w8.slTAS, tas, 20.0, 320.0)
			if ev.DragEnd {
				p.w8.mu.Lock()
				p.w8.tasMS = ev.Value
				p.w8.mu.Unlock()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Altitude", fmt.Sprintf("%.0f m", alt), &p.w8.slAlt, alt, 0.0, 15000.0)
			if ev.DragEnd {
				p.w8.mu.Lock()
				p.w8.altM = ev.Value
				p.w8.mu.Unlock()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Climb Gamma", fmt.Sprintf("%+.1f°", gamma), &p.w8.slGamma, gamma, -10.0, 20.0)
			if ev.DragEnd {
				p.w8.mu.Lock()
				p.w8.gammaDeg = ev.Value
				p.w8.mu.Unlock()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Turn Bank Phi", fmt.Sprintf("%.0f°", bank), &p.w8.slBank, bank, 5.0, 65.0)
			if ev.DragEnd {
				p.w8.mu.Lock()
				p.w8.bankDeg = ev.Value
				p.w8.mu.Unlock()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Crosswind", fmt.Sprintf("%.1f m/s", xwind), &p.w8.slXwind, xwind, 0.0, 25.0)
			if ev.DragEnd {
				p.w8.mu.Lock()
				p.w8.crosswindMS = ev.Value
				p.w8.mu.Unlock()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			lbl := "Solve Multi-Mode Trim"
			if trimRunning {
				lbl = "Solving Trim..."
			}
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return components.Button(gtx, th, &p.w8.btnSolveTrim, lbl, components.ButtonPrimary, components.ButtonCompact, trimRunning, func() {
					if !trimRunning {
						p.RunMultiModeTrimAsync(w8TrimModes[modeIdx], tas, alt, gamma, bank, xwind)
					}
				})
			})
		},
	}

	if trimErr != "" {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Trim Status", "Error: "+trimErr, false)
		})
	} else if trimSuite != nil || trimRes != nil {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			var tRows [][]components.TableCell
			addRow := func(name string, r *flight.MultiModeTrimResult) {
				if r == nil || r.Trim == nil {
					return
				}
				extra := fmt.Sprintf("Nz %.2fg", r.LoadFactorNz)
				switch r.Mode {
				case flight.TrimClimbDescent:
					extra = fmt.Sprintf("RoC %+.1f m/s", r.ClimbRateMS)
				case flight.TrimSteadyTurn:
					extra = fmt.Sprintf("Nz %.2fg · %.1f°/s", r.LoadFactorNz, r.TurnRateRadS*180/math.Pi)
				case flight.TrimCrosswind:
					extra = fmt.Sprintf("Crab %+.1f°", r.CrabAngleRad*180/math.Pi)
				}
				tRows = append(tRows, []components.TableCell{
					{Text: name},
					{Text: fmt.Sprintf("%+.2f°", r.Trim.AlphaRad*180/math.Pi)},
					{Text: fmt.Sprintf("%+.2f°", r.Trim.Input.Controls[model.SlotElevator]*180/math.Pi)},
					{Text: fmt.Sprintf("%.0f%%", r.Trim.Input.PLA*100)},
					{Text: extra},
				})
			}
			if trimSuite != nil {
				addRow("Level", trimSuite.Level)
				addRow("Climb", trimSuite.Climb)
				addRow("Turn", trimSuite.Turn)
				addRow("Xwind", trimSuite.Crosswind)
			} else {
				addRow(w8TrimModeLabels[modeIdx], trimRes)
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Mode", "Alpha", "Elev", "Thr", "Metric"},
				[]float32{0.8, 0.7, 0.7, 0.6, 1.3},
				tRows,
			)
		})
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Dryden Turbulence & 3-2-1-1 Excitation", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(gtx, th, w8ExcitationLabels, exciteIdx, p.w8.exciteClicks[:], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(24)}, func(idx int) {
					p.w8.mu.Lock()
					p.w8.exciteIdx = idx
					p.w8.mu.Unlock()
					p.ctrl.MarkDirty(app.DirtyLayout)
				})
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, w8AxisLabels, axisIdx, p.w8.axisClicks[:], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(22)}, func(idx int) {
							p.w8.mu.Lock()
							p.w8.axisIdx = idx
							p.w8.mu.Unlock()
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, w8DrydenSevLabels, sevIdx, p.w8.sevClicks[:], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(22)}, func(idx int) {
							p.w8.mu.Lock()
							p.w8.drydenSevIdx = idx
							p.w8.mu.Unlock()
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			lbl := "Run 3-2-1-1 / Dryden Response"
			if respRunning {
				lbl = "Simulating Response..."
			}
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return components.Button(gtx, th, &p.w8.btnRunResp, lbl, components.ButtonSecondary, components.ButtonCompact, respRunning, func() {
					if !respRunning {
						p.RunResponseSimAsync(w8Excitations[exciteIdx], w8Axes[axisIdx], w8DrydenSevs[sevIdx])
					}
				})
			})
		},
	)

	if respErr != "" {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Response Status", "Error: "+respErr, false)
		})
	} else if respTrace != nil && len(respTrace.TimeS) > 1 {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				kpi := fmt.Sprintf("Peak α %.1f° · Peak Nz %.2fg · RMS q %.1f°/s · RMS p %.1f°/s",
					respTrace.PeakAlphaDeg, respTrace.PeakNz, respTrace.RMSPitchRateDegS, respTrace.RMSRollRateDegS)
				return components.PropRowText(gtx, th, "Response KPIs", kpi, true)
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, []string{"Alpha & Rate", "Load Nz", "Gust & Input"}, plotChan, p.w8.plotChanClicks[:], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(22)}, func(idx int) {
						p.w8.mu.Lock()
						p.w8.plotChanIdx = idx
						p.w8.mu.Unlock()
						p.ctrl.MarkDirty(app.DirtyCharts)
					})
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				chartH := gtx.Dp(unit.Dp(180))
				cgtx := gtx
				cgtx.Constraints.Min.Y = chartH
				cgtx.Constraints.Max.Y = chartH
				return charts.LayoutInteractive(cgtx, th, &p.w8.respChart, buildResponsePlotSpec(respTrace, plotChan))
			},
		)
	}

	return p.w8.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func buildResponsePlotSpec(tr *flight.ResponseTrace, ch int) plot.PlotSpec {
	switch ch {
	case 1:
		return plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: "6-DOF Response: Normal Load Factor Nz",
			XAxis: plot.AxisSpec{Label: "Time", Unit: "s"},
			YAxis: plot.AxisSpec{Label: "Nz", Unit: "g"},
			Series: []plot.SeriesData{
				{Name: "Nz (g)", X: tr.TimeS, Y: tr.Nz},
			},
		}
	case 2:
		inpDeg := make([]float64, len(tr.InputRad))
		for i, v := range tr.InputRad {
			inpDeg[i] = v * 180.0 / math.Pi
		}
		return plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: "Dryden Vertical Gust & Pilot Excitation",
			XAxis: plot.AxisSpec{Label: "Time", Unit: "s"},
			YAxis: plot.AxisSpec{Label: "Amplitude", Unit: "m/s | deg"},
			Series: []plot.SeriesData{
				{Name: "Gust w (m/s)", X: tr.TimeS, Y: tr.GustWMS},
				{Name: "Input (deg)", X: tr.TimeS, Y: inpDeg},
			},
		}
	default:
		return plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: "6-DOF Response: Alpha & Pitch Rate",
			XAxis: plot.AxisSpec{Label: "Time", Unit: "s"},
			YAxis: plot.AxisSpec{Label: "Angle / Rate", Unit: "deg | deg/s"},
			Series: []plot.SeriesData{
				{Name: "Alpha (deg)", X: tr.TimeS, Y: tr.AlphaDeg},
				{Name: "q (deg/s)", X: tr.TimeS, Y: tr.PitchRateDegS},
			},
		}
	}
}

// ============================================================================
// #134 3D Dynamic Stability Mode Animator (attached to SPlanePanel)
// ============================================================================

type sPlaneW8State struct {
	mu           sync.RWMutex
	initialized  bool
	modeIdx      int // 0=ShortPeriod, 1=Phugoid, 2=DutchRoll, 3=Spiral
	anim         *flight.DynamicModeAnimator
	animRev      model.RevisionID
	animSeq      uint64
	animRunning  bool
	playing      bool
	applyDamping bool
	exaggeration float64
	timeScale    float64
	lastFrame    flight.ModeAnimationFrame
	hasFrame     bool
	animErr      string
	onSceneDirty func()

	modeClicks [4]widget.Clickable
	btnPlay    widget.Clickable
	btnDamp    widget.Clickable
	slExag     widget.Float
	slSpeed    widget.Float
}

func (p *SPlanePanel) initW8Defaults() {
	p.w8.mu.Lock()
	defer p.w8.mu.Unlock()
	if p.w8.initialized {
		return
	}
	p.w8.initialized = true
	p.w8.applyDamping = true
	p.w8.exaggeration = 1.0
	p.w8.timeScale = 1.0
}

// SetOnSceneDirty registers a Stage 2 callback notified when 3D dynamic mode
// animation frames advance so the main Vulkan viewport can apply the modal pose.
func (p *SPlanePanel) SetOnSceneDirty(fn func()) {
	if p == nil {
		return
	}
	p.w8.mu.Lock()
	p.w8.onSceneDirty = fn
	p.w8.mu.Unlock()
}

// ActiveModeAnimationFrame returns the latest 3D eigenmode animation frame
// when playback is active (or sampled) for Stage 2 viewport wiring.
func (p *SPlanePanel) ActiveModeAnimationFrame() (flight.ModeAnimationFrame, bool) {
	if p == nil {
		return flight.ModeAnimationFrame{}, false
	}
	p.w8.mu.RLock()
	defer p.w8.mu.RUnlock()
	if !p.w8.hasFrame {
		return flight.ModeAnimationFrame{}, false
	}
	return p.w8.lastFrame, true
}

// InitDynamicModeAnimatorAsync builds the 12-state linearized DynamicModeAnimator
// asynchronously off the Gio UI thread for the current trimmed aircraft model.
func (p *SPlanePanel) InitDynamicModeAnimatorAsync() {
	if p == nil || p.ctrl == nil {
		return
	}
	p.initW8Defaults()
	lf := p.ctrl.SnapshotLivePhysics().LiveFlight
	coupled := lf.Coupled
	trim := lf.TrimRes
	hq := lf.HQ
	if coupled == nil || coupled.Sim == nil || trim == nil || hq == nil || len(hq.Modes) == 0 {
		p.w8.mu.Lock()
		p.w8.animErr = "trim/eigenmodes not ready"
		p.w8.mu.Unlock()
		return
	}
	simCopy := *coupled.Sim
	trimCopy := *trim
	hqCopy := *hq
	hqCopy.Modes = append([]flight.EigenMode(nil), hq.Modes...)
	rev := model.RevisionID("")
	if m := p.ctrl.Store.Snapshot(); m != nil {
		rev = m.Revision
	}

	p.w8.mu.Lock()
	p.w8.animSeq++
	seq := p.w8.animSeq
	p.w8.animRunning = true
	p.w8.animErr = ""
	modeKind := w8DynamicModes[p.w8.modeIdx]
	exag := p.w8.exaggeration
	speed := p.w8.timeScale
	damp := p.w8.applyDamping
	playing := p.w8.playing
	p.w8.mu.Unlock()

	go func() {
		lm := flight.Linearize12(&simCopy, trimCopy.State, trimCopy.Input)
		tas := math.Max(15.0, trimCopy.State.VelBody.Norm())
		anim, err := flight.NewDynamicModeAnimator(lm, &hqCopy, tas)
		if err == nil && anim != nil {
			anim.SetExaggeration(exag)
			anim.SetTimeScale(speed)
			anim.SetApplyDamping(damp)
			anim.SetPlaying(playing)
			anim.SetActiveMode(modeKind)
		}

		p.w8.mu.Lock()
		if p.w8.animSeq != seq {
			p.w8.mu.Unlock()
			return
		}
		p.w8.animRunning = false
		if err != nil {
			p.w8.animErr = err.Error()
		} else {
			p.w8.anim = anim
			p.w8.animRev = rev
			p.w8.animErr = ""
			p.w8.lastFrame = anim.SampleAt(0)
			p.w8.hasFrame = true
		}
		p.w8.mu.Unlock()
		p.ctrl.MarkDirty(app.DirtyLayout)
	}()
}

// SelectDynamicMode switches the active dynamic stability mode on the 3D animator.
func (p *SPlanePanel) SelectDynamicMode(kind flight.DynamicModeKind) {
	if p == nil {
		return
	}
	p.initW8Defaults()
	p.w8.mu.Lock()
	for i, k := range w8DynamicModes {
		if k == kind {
			p.w8.modeIdx = i
			break
		}
	}
	anim := p.w8.anim
	if anim != nil {
		anim.SetActiveMode(kind)
		p.w8.lastFrame = anim.SampleAt(0)
		p.w8.hasFrame = true
	}
	needInit := anim == nil && !p.w8.animRunning
	p.w8.mu.Unlock()
	if needInit {
		p.InitDynamicModeAnimatorAsync()
	}
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// StepDynamicModeAnimator advances the active dynamic mode animation by dt seconds.
func (p *SPlanePanel) StepDynamicModeAnimator(dt float64) (flight.ModeAnimationFrame, bool) {
	if p == nil {
		return flight.ModeAnimationFrame{}, false
	}
	p.w8.mu.Lock()
	anim := p.w8.anim
	if anim == nil {
		p.w8.mu.Unlock()
		return flight.ModeAnimationFrame{}, false
	}
	frame := anim.Step(dt)
	p.w8.lastFrame = frame
	p.w8.hasFrame = true
	fn := p.w8.onSceneDirty
	p.w8.mu.Unlock()
	if fn != nil {
		fn()
	}
	return frame, true
}

// DynamicModeAnimatorSnapshot returns a concurrency-safe snapshot of animator state.
func (p *SPlanePanel) DynamicModeAnimatorSnapshot() (ready, running bool, active flight.DynamicModeKind, playing bool, frame flight.ModeAnimationFrame, errStr string) {
	if p == nil {
		return false, false, "", false, flight.ModeAnimationFrame{}, ""
	}
	p.w8.mu.RLock()
	defer p.w8.mu.RUnlock()
	ready = p.w8.anim != nil
	running = p.w8.animRunning
	active = w8DynamicModes[p.w8.modeIdx]
	playing = p.w8.playing
	frame = p.w8.lastFrame
	errStr = p.w8.animErr
	return ready, running, active, playing, frame, errStr
}

func (p *SPlanePanel) layoutDynamicModeAnimator(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.initW8Defaults()

	curRev := model.RevisionID("")
	if m := p.ctrl.Store.Snapshot(); m != nil {
		curRev = m.Revision
	}
	p.w8.mu.RLock()
	needInit := (p.w8.anim == nil || (curRev != "" && p.w8.animRev != curRev)) && !p.w8.animRunning
	modeIdx := p.w8.modeIdx
	playing := p.w8.playing
	damping := p.w8.applyDamping
	exag := p.w8.exaggeration
	speed := p.w8.timeScale
	hasFrame := p.w8.hasFrame
	frame := p.w8.lastFrame
	animErr := p.w8.animErr
	p.w8.mu.RUnlock()

	if needInit {
		p.InitDynamicModeAnimatorAsync()
	}
	if playing {
		if f, ok := p.StepDynamicModeAnimator(0.016); ok {
			frame = f
			hasFrame = true
		}
		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
	}

	playLabel := "Play 3D Mode"
	if playing {
		playLabel = "Pause Mode"
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "3D Dynamic Stability Mode Animator", true, nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(gtx, th, w8DynamicModeLabels, modeIdx, p.w8.modeClicks[:], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(24)}, func(idx int) {
					p.SelectDynamicMode(w8DynamicModes[idx])
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.w8.btnPlay, playLabel, components.ButtonPrimary, components.ButtonCompact, playing, func() {
							p.w8.mu.Lock()
							p.w8.playing = !p.w8.playing
							if p.w8.anim != nil {
								p.w8.anim.SetPlaying(p.w8.playing)
							}
							p.w8.mu.Unlock()
							p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dLbl := "Damping: OFF"
						if damping {
							dLbl = "Damping: ON"
						}
						return components.Button(gtx, th, &p.w8.btnDamp, dLbl, components.ButtonSecondary, components.ButtonCompact, damping, func() {
							p.w8.mu.Lock()
							p.w8.applyDamping = !p.w8.applyDamping
							if p.w8.anim != nil {
								p.w8.anim.SetApplyDamping(p.w8.applyDamping)
							}
							p.w8.mu.Unlock()
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Exaggeration", fmt.Sprintf("%.1fx", exag), &p.w8.slExag, exag, 0.2, 3.0)
			if ev.Changed || ev.DragEnd {
				p.w8.mu.Lock()
				p.w8.exaggeration = ev.Value
				if p.w8.anim != nil {
					p.w8.anim.SetExaggeration(ev.Value)
				}
				p.w8.mu.Unlock()
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Playback Speed", fmt.Sprintf("%.1fx", speed), &p.w8.slSpeed, speed, 0.2, 3.0)
			if ev.Changed || ev.DragEnd {
				p.w8.mu.Lock()
				p.w8.timeScale = ev.Value
				if p.w8.anim != nil {
					p.w8.anim.SetTimeScale(ev.Value)
				}
				p.w8.mu.Unlock()
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			val := "Initializing 12-state eigenvectors..."
			if animErr != "" {
				val = "Error: " + animErr
			} else if hasFrame {
				const r2d = 180.0 / math.Pi
				val = fmt.Sprintf("t=%.2fs · dPhi %+.1f° · dTheta %+.1f° · dPsi %+.1f° · Env %.2f",
					frame.TimeS,
					frame.DeltaEulerRad.X*r2d,
					frame.DeltaEulerRad.Y*r2d,
					frame.DeltaEulerRad.Z*r2d,
					frame.Envelope,
				)
			}
			return components.PropRowText(gtx, th, "Modal Pose", val, false)
		}),
	)
}
