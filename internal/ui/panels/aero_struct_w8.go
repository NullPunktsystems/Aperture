package panels

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/aero/slipstream"
	"github.com/NullPunktsystems/Aperture/pkg/aero/strip"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures/aeroelastic"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// AeroStructW8Snapshot provides a concurrency-safe read-only snapshot of Wave 5
// Slipstream/Viscous Strip (#141/#142) and Aeroelastic Static Trim/Flutter (#144)
// interactive solver outputs for UI layout, Stage 2 wiring, and -race tests.
type AeroStructW8Snapshot struct {
	CoupledComputing bool
	FlutterComputing bool
	AlphaDeg         float64
	AlphaMinDeg      float64
	AlphaMaxDeg      float64
	ThrustScale      float64
	Mach             float64
	VInfMS           float64
	LoadFactorN      float64
	DynamicPressKPa  float64
	EIScale          float64
	GJScale          float64
	FlutterVMaxMS    float64
	Slipstream       *slipstream.Result
	StripPoint       *strip.Result
	StripSweep       *strip.SweepResult
	Aeroelastic      *app.Wave5AeroelasticSummary
	LastCoupledErr   string
	LastFlutterErr   string
}

// AeroStructW8SubTab holds zero-value-safe interactive state, sliders, chart states,
// and async solver lifecycles for:
//   - Slipstream & Nonlinear Viscous Strip Polars (#141, #142)
//   - 3D Aeroelastic Static Trim, Reversal & Modal V-g / V-f Flutter (#144)
//
// Designed to be embedded inside AeroPolarPanel / StructVnPanel in Stage 2 and
// reused directly inside Wave5AeroPanel.
type AeroStructW8SubTab struct {
	OnSceneDirty func()

	mu     sync.RWMutex
	inited bool

	// Interactive slipstream / strip parameters
	alphaDeg    float64
	alphaMinDeg float64
	alphaMaxDeg float64
	thrustScale float64
	mach        float64
	vInfMS      float64

	// Interactive aeroelastic parameters
	loadFactorN     float64
	dynamicPressKPa float64
	eiScale         float64
	gjScale         float64
	flutterVMaxMS   float64

	// Async solver results and lifecycle
	coupledComputing bool
	coupledSeq       uint64
	coupledCancel    context.CancelFunc
	coupledDone      chan struct{}
	slipRes          *slipstream.Result
	stripRes         *strip.Result
	stripSweep       *strip.SweepResult
	lastCoupledErr   string

	flutterComputing bool
	flutterSeq       uint64
	flutterCancel    context.CancelFunc
	flutterDone      chan struct{}
	aeroelasticRes   *app.Wave5AeroelasticSummary
	lastFlutterErr   string

	// Gio widget state (UI thread only)
	coupledCtrlList widget.List
	flutterCtrlList widget.List
	slAlpha         widget.Float
	slAlphaMin      widget.Float
	slAlphaMax      widget.Float
	slThrustScale   widget.Float
	slMach          widget.Float
	slVInf          widget.Float
	runCoupledClk   widget.Clickable
	togWakeClk      widget.Clickable

	slLoadN         widget.Float
	slDynPress      widget.Float
	slEIScale       widget.Float
	slGJScale       widget.Float
	slFlutterVMax   widget.Float
	runFlutterClk   widget.Clickable
	flutterViewEnum components.PropEnumState
	flutterChartIdx int // 0=V-g & V-f, 1=Static Deflection & Reversal

	chartSpanload charts.State
	chartStripCL  charts.State
	chartVg       charts.State
	chartVf       charts.State
	chartDeflect  charts.State
	chartReversal charts.State
}

// NewAeroStructW8SubTab constructs an initialized AeroStructW8SubTab.
func NewAeroStructW8SubTab() *AeroStructW8SubTab {
	st := &AeroStructW8SubTab{}
	st.ensureInit()
	return st
}

func (s *AeroStructW8SubTab) ensureInit() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inited {
		return
	}
	s.alphaDeg = 4.0
	s.alphaMinDeg = -4.0
	s.alphaMaxDeg = 20.0
	s.thrustScale = 1.0
	s.mach = 0.22
	s.vInfMS = 45.0
	s.loadFactorN = 2.5
	s.dynamicPressKPa = 4.5
	s.eiScale = 1.0
	s.gjScale = 1.0
	s.flutterVMaxMS = 280.0
	s.inited = true
}

// Snapshot returns a race-free snapshot of interactive parameters and solver outputs.
// When local custom runs have not yet completed, it falls back to ctrl.Wave5Snapshot().
func (s *AeroStructW8SubTab) Snapshot(ctrl *app.Controller) AeroStructW8Snapshot {
	if s == nil {
		return AeroStructW8Snapshot{}
	}
	s.ensureInit()
	s.mu.RLock()
	out := AeroStructW8Snapshot{
		CoupledComputing: s.coupledComputing,
		FlutterComputing: s.flutterComputing,
		AlphaDeg:         s.alphaDeg,
		AlphaMinDeg:      s.alphaMinDeg,
		AlphaMaxDeg:      s.alphaMaxDeg,
		ThrustScale:      s.thrustScale,
		Mach:             s.mach,
		VInfMS:           s.vInfMS,
		LoadFactorN:      s.loadFactorN,
		DynamicPressKPa:  s.dynamicPressKPa,
		EIScale:          s.eiScale,
		GJScale:          s.gjScale,
		FlutterVMaxMS:    s.flutterVMaxMS,
		Slipstream:       s.slipRes,
		StripPoint:       s.stripRes,
		StripSweep:       s.stripSweep,
		Aeroelastic:      s.aeroelasticRes,
		LastCoupledErr:   s.lastCoupledErr,
		LastFlutterErr:   s.lastFlutterErr,
	}
	s.mu.RUnlock()

	if ctrl != nil {
		w5 := ctrl.Wave5Snapshot()
		if out.Slipstream == nil && w5.CoupledAero != nil {
			out.Slipstream = w5.CoupledAero.Slipstream
		}
		if out.StripPoint == nil && w5.CoupledAero != nil {
			out.StripPoint = w5.CoupledAero.Strip
		}
		if out.Aeroelastic == nil && w5.Aeroelastic != nil {
			out.Aeroelastic = w5.Aeroelastic
		}
	}
	return out
}

// SetCoupledParams updates alpha, alpha-sweep bounds, thrust scale, Mach, and V_inf.
func (s *AeroStructW8SubTab) SetCoupledParams(alphaDeg, alphaMinDeg, alphaMaxDeg, thrustScale, mach, vInfMS float64) {
	if s == nil {
		return
	}
	s.ensureInit()
	s.mu.Lock()
	if finiteW8(alphaDeg) {
		s.alphaDeg = clampPanelFloat(alphaDeg, -10.0, 26.0)
	}
	if finiteW8(alphaMinDeg) {
		s.alphaMinDeg = clampPanelFloat(alphaMinDeg, -12.0, 8.0)
	}
	if finiteW8(alphaMaxDeg) {
		s.alphaMaxDeg = clampPanelFloat(alphaMaxDeg, s.alphaMinDeg+6.0, 30.0)
	}
	if finiteW8(thrustScale) {
		s.thrustScale = clampPanelFloat(thrustScale, 0.0, 2.5)
	}
	if finiteW8(mach) {
		s.mach = clampPanelFloat(mach, 0.05, 0.78)
	}
	if finiteW8(vInfMS) {
		s.vInfMS = clampPanelFloat(vInfMS, 8.0, 240.0)
	}
	s.mu.Unlock()
}

// SetFlutterParams updates maneuver load factor n, dynamic pressure q [kPa],
// EI/GJ stiffness multipliers, and flutter sweep V_max [m/s].
func (s *AeroStructW8SubTab) SetFlutterParams(loadFactorN, qKPa, eiScale, gjScale, vMaxMS float64) {
	if s == nil {
		return
	}
	s.ensureInit()
	s.mu.Lock()
	if finiteW8(loadFactorN) {
		s.loadFactorN = clampPanelFloat(loadFactorN, -3.0, 9.0)
	}
	if finiteW8(qKPa) {
		s.dynamicPressKPa = clampPanelFloat(qKPa, 0.25, 40.0)
	}
	if finiteW8(eiScale) {
		s.eiScale = clampPanelFloat(eiScale, 0.25, 3.0)
	}
	if finiteW8(gjScale) {
		s.gjScale = clampPanelFloat(gjScale, 0.25, 3.0)
	}
	if finiteW8(vMaxMS) {
		s.flutterVMaxMS = clampPanelFloat(vMaxMS, 80.0, 500.0)
	}
	s.mu.Unlock()
}

// RunCoupledAeroAsync executes slipstream blown-wing VLM and nonlinear viscous strip
// alpha sweep asynchronously off the Gio UI thread.
func (s *AeroStructW8SubTab) RunCoupledAeroAsync(ctrl *app.Controller) {
	if s == nil {
		return
	}
	s.ensureInit()

	var m *model.AircraftModel
	if ctrl != nil {
		m, _ = ctrl.ModelAndHardwareSnapshot()
	}

	s.mu.Lock()
	if s.coupledCancel != nil {
		s.coupledCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.coupledCancel = cancel
	s.coupledSeq++
	mySeq := s.coupledSeq
	s.coupledComputing = true
	s.lastCoupledErr = ""
	doneCh := make(chan struct{})
	s.coupledDone = doneCh

	alphaDeg := s.alphaDeg
	alphaMinDeg := s.alphaMinDeg
	alphaMaxDeg := s.alphaMaxDeg
	thrustScale := s.thrustScale
	mach := s.mach
	vInf := s.vInfMS
	s.mu.Unlock()

	go func() {
		defer close(doneCh)
		defer cancel()

		vlm, err := buildW8VLMMesh(m)
		var slipRes *slipstream.Result
		var stripPt *strip.Result
		var sweepRes *strip.SweepResult

		if err == nil {
			alphaRad := alphaDeg * math.Pi / 180.0
			rotors := buildW8Rotors(m, thrustScale)
			slipRes, err = slipstream.Solve(ctx, vlm, slipstream.Config{
				VInfMS: vInf,
				Mach:   mach,
				Alpha:  alphaRad,
				Rotors: rotors,
			})
		}
		if err == nil {
			const nSweep = 13
			alphas := make([]float64, nSweep)
			for i := 0; i < nSweep; i++ {
				frac := float64(i) / float64(nSweep-1)
				deg := alphaMinDeg + frac*(alphaMaxDeg-alphaMinDeg)
				alphas[i] = deg * math.Pi / 180.0
			}
			polar := strip.NewParametricPolar(strip.ParametricPolarSpec{})
			sweepRes, err = strip.SweepAlpha(ctx, vlm, alphas, strip.Config{
				Mach:         mach,
				DefaultPolar: polar,
				MaxIter:      45,
			})
			if err == nil {
				stripPt, err = strip.Solve(ctx, vlm, strip.Config{
					Mach:         mach,
					Alpha:        alphaDeg * math.Pi / 180.0,
					DefaultPolar: polar,
					MaxIter:      45,
				})
			}
		}

		s.mu.Lock()
		if s.coupledSeq == mySeq {
			s.coupledComputing = false
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					s.lastCoupledErr = err.Error()
				}
			} else {
				s.slipRes = slipRes
				s.stripRes = stripPt
				s.stripSweep = sweepRes
				s.lastCoupledErr = ""
			}
		}
		s.mu.Unlock()

		if ctrl != nil {
			ctrl.MarkDirty(app.DirtyCharts | app.DirtyLayout)
		}
	}()
}

// RunFlutterAsync executes coupled 3D beam-torsion static trim, aileron reversal,
// and Theodorsen modal V-g / V-f flutter analysis off the Gio UI thread.
func (s *AeroStructW8SubTab) RunFlutterAsync(ctrl *app.Controller) {
	if s == nil {
		return
	}
	s.ensureInit()

	var m *model.AircraftModel
	var hw *hardware.HardwareLayout
	if ctrl != nil {
		m, hw = ctrl.ModelAndHardwareSnapshot()
	}

	s.mu.Lock()
	if s.flutterCancel != nil {
		s.flutterCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.flutterCancel = cancel
	s.flutterSeq++
	mySeq := s.flutterSeq
	s.flutterComputing = true
	s.lastFlutterErr = ""
	doneCh := make(chan struct{})
	s.flutterDone = doneCh

	loadN := s.loadFactorN
	qPa := s.dynamicPressKPa * 1000.0
	eiScale := s.eiScale
	gjScale := s.gjScale
	vMax := s.flutterVMaxMS
	s.mu.Unlock()

	go func() {
		defer close(doneCh)
		defer cancel()

		spec := buildW8AeroelasticSpec(m, hw, eiScale, gjScale)
		wb, err := aeroelastic.NewWorkbench(ctx, spec)
		var summary *app.Wave5AeroelasticSummary
		if err == nil {
			trimRes, terr := wb.SolveStaticTrim(loadN, qPa)
			if terr != nil {
				err = terr
			} else {
				revRes, rerr := wb.SolveAileronReversal(20)
				if rerr != nil {
					err = rerr
				} else {
					flutRes, ferr := wb.SolveCoupledFlutter(aeroelastic.FlutterSweepConfig{
						VMinMS:   15.0,
						VMaxMS:   vMax,
						NumSteps: 56,
					})
					if ferr != nil {
						err = ferr
					} else {
						summary = &app.Wave5AeroelasticSummary{
							StaticTrim: trimRes,
							Reversal:   revRes,
							Flutter:    flutRes,
						}
					}
				}
			}
		}

		s.mu.Lock()
		if s.flutterSeq == mySeq {
			s.flutterComputing = false
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					s.lastFlutterErr = err.Error()
				}
			} else {
				s.aeroelasticRes = summary
				s.lastFlutterErr = ""
			}
		}
		s.mu.Unlock()

		if ctrl != nil {
			ctrl.MarkDirty(app.DirtyCharts | app.DirtyLayout)
		}
	}()
}

// WaitIdle blocks until active coupled-aero and flutter jobs complete or timeout elapses.
func (s *AeroStructW8SubTab) WaitIdle(timeout time.Duration) bool {
	if s == nil {
		return true
	}
	if timeout <= 0 {
		s.mu.RLock()
		idle := !s.coupledComputing && !s.flutterComputing
		s.mu.RUnlock()
		return idle
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		s.mu.RLock()
		cBusy, cCh := s.coupledComputing, s.coupledDone
		fBusy, fCh := s.flutterComputing, s.flutterDone
		s.mu.RUnlock()

		if !cBusy && !fBusy {
			return true
		}
		var waitCh chan struct{}
		if cBusy && cCh != nil {
			waitCh = cCh
		} else if fBusy && fCh != nil {
			waitCh = fCh
		} else {
			return true
		}
		select {
		case <-waitCh:
		case <-timer.C:
			return false
		}
	}
}

// LayoutSlipstreamStrip renders the Slipstream & Nonlinear Viscous Strip Polars
// sub-tab (#141/#142), ready for direct wiring into AeroPolarPanel or Wave5AeroPanel.
func (s *AeroStructW8SubTab) LayoutSlipstreamStrip(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	s.ensureInit()
	snap := s.Snapshot(ctrl)

	components.SetSliderNorm(&s.slAlpha, snap.AlphaDeg, -10.0, 26.0)
	components.SetSliderNorm(&s.slAlphaMin, snap.AlphaMinDeg, -12.0, 8.0)
	components.SetSliderNorm(&s.slAlphaMax, snap.AlphaMaxDeg, 8.0, 30.0)
	components.SetSliderNorm(&s.slThrustScale, snap.ThrustScale, 0.0, 2.5)
	components.SetSliderNorm(&s.slMach, snap.Mach, 0.05, 0.78)
	components.SetSliderNorm(&s.slVInf, snap.VInfMS, 8.0, 240.0)

	wakeOn := false
	streamlineCount := 0
	if ctrl != nil {
		w5 := ctrl.Wave5Snapshot()
		wakeOn = w5.ShowWakeStreamlines
		if w5.CoupledAero != nil {
			streamlineCount = len(w5.CoupledAero.Streamlines)
		}
	}

	left := func(gtx layout.Context) layout.Dimensions {
		runLabel := "Run Slipstream & Strip"
		if snap.CoupledComputing {
			runLabel = "Solving..."
		}
		rows := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Blown-Wing & Strip Sweep", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Alpha", fmt.Sprintf("%.1f deg", snap.AlphaDeg), &s.slAlpha, snap.AlphaDeg, -10.0, 26.0)
				if ev.Changed || ev.DragEnd {
					s.SetCoupledParams(ev.Value, snap.AlphaMinDeg, snap.AlphaMaxDeg, snap.ThrustScale, snap.Mach, snap.VInfMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Sweep Min", fmt.Sprintf("%.1f deg", snap.AlphaMinDeg), &s.slAlphaMin, snap.AlphaMinDeg, -12.0, 8.0)
				if ev.Changed || ev.DragEnd {
					s.SetCoupledParams(snap.AlphaDeg, ev.Value, snap.AlphaMaxDeg, snap.ThrustScale, snap.Mach, snap.VInfMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Sweep Max", fmt.Sprintf("%.1f deg", snap.AlphaMaxDeg), &s.slAlphaMax, snap.AlphaMaxDeg, 8.0, 30.0)
				if ev.Changed || ev.DragEnd {
					s.SetCoupledParams(snap.AlphaDeg, snap.AlphaMinDeg, ev.Value, snap.ThrustScale, snap.Mach, snap.VInfMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Thrust Scale", fmt.Sprintf("%.2fx", snap.ThrustScale), &s.slThrustScale, snap.ThrustScale, 0.0, 2.5)
				if ev.Changed || ev.DragEnd {
					s.SetCoupledParams(snap.AlphaDeg, snap.AlphaMinDeg, snap.AlphaMaxDeg, ev.Value, snap.Mach, snap.VInfMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Airspeed V_inf", fmt.Sprintf("%.1f m/s", snap.VInfMS), &s.slVInf, snap.VInfMS, 8.0, 240.0)
				if ev.Changed || ev.DragEnd {
					s.SetCoupledParams(snap.AlphaDeg, snap.AlphaMinDeg, snap.AlphaMaxDeg, snap.ThrustScale, snap.Mach, ev.Value)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Mach", fmt.Sprintf("M %.2f", snap.Mach), &s.slMach, snap.Mach, 0.05, 0.78)
				if ev.Changed || ev.DragEnd {
					s.SetCoupledParams(snap.AlphaDeg, snap.AlphaMinDeg, snap.AlphaMaxDeg, snap.ThrustScale, ev.Value, snap.VInfMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &s.runCoupledClk, runLabel, snap.CoupledComputing, func() {
						s.RunCoupledAeroAsync(ctrl)
					})
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowToggle(gtx, th, "3D Wake Streamlines", wakeOn, false, &s.togWakeClk, func() {
					if ctrl != nil {
						ctrl.ToggleWakeStreamlines()
					}
					if s.OnSceneDirty != nil {
						s.OnSceneDirty()
					}
				})
			},
		}

		if snap.LastCoupledErr != "" {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Solver Error", snap.LastCoupledErr, false)
			})
		}

		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Coupled Aero Telemetry", true, nil)
		})
		if snap.Slipstream != nil {
			sl := snap.Slipstream
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Blown CL / Unblown", fmt.Sprintf("%.3f / %.3f", sl.CL, sl.UnblownCL), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Slipstream dCL", fmt.Sprintf("%+.3f", sl.DeltaCL), true)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Scrubbing dCD0", fmt.Sprintf("%+.4f", sl.DeltaCD0Scrub), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Swirl dCl (Roll)", fmt.Sprintf("%+.4f", sl.DeltaClSwirl), true)
				},
			)
		}
		if snap.StripSweep != nil {
			sw := snap.StripSweep
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Nonlinear CL_max", fmt.Sprintf("%.3f @ %.1f deg", sw.CLMax, sw.AlphaStallRad*180.0/math.Pi), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Stall Onset Region", sw.StallRegion, true)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Min Viscous CD", fmt.Sprintf("%.4f", sw.CDMin), false)
				},
			)
		} else if snap.StripPoint != nil {
			sp := snap.StripPoint
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Strip CL / Linear", fmt.Sprintf("%.3f / %.3f", sp.CL, sp.LinearCL), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Total CD (CDi+Visc)", fmt.Sprintf("%.4f", sp.CD), true)
				},
			)
		}
		if streamlineCount > 0 {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Wake Streamlines", fmt.Sprintf("%d traces", streamlineCount), false)
			})
		}

		s.coupledCtrlList.Axis = layout.Vertical
		return s.coupledCtrlList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	right := func(gtx layout.Context) layout.Dimensions {
		if snap.Slipstream == nil && snap.StripSweep == nil && snap.StripPoint == nil {
			msg := "Click 'Run Slipstream & Strip' to compute blown-wing spanload and nonlinear viscous post-stall polars."
			if snap.CoupledComputing {
				msg = "Solving coupled actuator-disk slipstream and viscous strip polars..."
			}
			return textLinesPanel(gtx, th, []string{msg})
		}

		var spanSeries []plot.SeriesData
		if snap.Slipstream != nil && len(snap.Slipstream.SpanLoad.Y) > 0 {
			spanSeries = append(spanSeries,
				plot.SeriesData{Name: "Blown Cl(y)", X: snap.Slipstream.SpanLoad.Y, Y: snap.Slipstream.SpanLoad.Cl},
			)
			if len(snap.Slipstream.UnblownSpanLoad.Y) > 0 {
				spanSeries = append(spanSeries,
					plot.SeriesData{Name: "Unblown Cl(y)", X: snap.Slipstream.UnblownSpanLoad.Y, Y: snap.Slipstream.UnblownSpanLoad.Cl},
				)
			}
		}

		var polarSeries []plot.SeriesData
		polarTitle := "Nonlinear Viscous Strip Polar (Post-Stall Rollover)"
		if snap.StripSweep != nil && len(snap.StripSweep.Points) > 0 {
			aDeg := make([]float64, 0, len(snap.StripSweep.Points))
			clVisc := make([]float64, 0, len(snap.StripSweep.Points))
			clLin := make([]float64, 0, len(snap.StripSweep.Points))
			for _, pt := range snap.StripSweep.Points {
				aDeg = append(aDeg, pt.Alpha*180.0/math.Pi)
				clVisc = append(clVisc, pt.CL)
				clLin = append(clLin, pt.LinearCL)
			}
			polarSeries = []plot.SeriesData{
				{Name: "Viscous Nonlinear CL", X: aDeg, Y: clVisc},
				{Name: "Inviscid Linear CL", X: aDeg, Y: clLin},
			}
			polarTitle = fmt.Sprintf("Viscous Strip CL vs Alpha (CL_max=%.2f, stall=%s)", snap.StripSweep.CLMax, snap.StripSweep.StallRegion)
		} else if snap.StripPoint != nil && len(snap.StripPoint.Stations) > 0 {
			yVec := make([]float64, 0, len(snap.StripPoint.Stations))
			clVec := make([]float64, 0, len(snap.StripPoint.Stations))
			for _, st := range snap.StripPoint.Stations {
				yVec = append(yVec, st.YM)
				clVec = append(clVec, st.Cl)
			}
			polarSeries = []plot.SeriesData{{Name: "Strip Cl(y)", X: yVec, Y: clVec}}
			polarTitle = "Viscous Strip Spanwise Cl (Run Sweep for Full Post-Stall Polar)"
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(spanSeries) == 0 {
					return textLinesPanel(gtx, th, []string{"No slipstream spanload points available."})
				}
				return charts.LayoutInteractive(gtx, th, &s.chartSpanload, plot.PlotSpec{
					Kind:   plot.KindLine,
					Title:  "Blown-Wing vs Unblown Spanload Cl(y)",
					XAxis:  plot.AxisSpec{Label: "Span Y", Unit: "m"},
					YAxis:  plot.AxisSpec{Label: "Section Cl"},
					Series: spanSeries,
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(polarSeries) == 0 {
					return textLinesPanel(gtx, th, []string{"No viscous strip polar points available."})
				}
				return charts.LayoutInteractive(gtx, th, &s.chartStripCL, plot.PlotSpec{
					Kind:   plot.KindLine,
					Title:  polarTitle,
					XAxis:  plot.AxisSpec{Label: "Alpha", Unit: "deg"},
					YAxis:  plot.AxisSpec{Label: "Lift Coefficient CL"},
					Series: polarSeries,
				})
			}),
		)
	}

	return layoutW8SplitPane(gtx, left, right)
}
