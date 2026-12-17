package panels

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var tradeAxisOptions = []struct {
	param evo.TradeAxisParam
	label string
	minV  float64
	maxV  float64
}{
	{evo.TradeParamSpan, "Half-Span (m)", 4.0, 7.0},
	{evo.TradeParamSweepDeg, "Sweep (deg)", 0.0, 25.0},
	{evo.TradeParamTaper, "Taper Ratio", 0.35, 0.85},
	{evo.TradeParamThickness, "Thickness t/c", 0.08, 0.16},
	{evo.TradeParamCGFrac, "CG (% MAC)", 0.18, 0.36},
}

var tradeStepPresets = [3]int{3, 4, 5}
var tradeStepLabels = []string{"3 pts", "4 pts", "5 pts"}

// TradeStudyPanel renders the Multi-Case 1D/2D Trade Study & Sensitivity Matrix (#131).
type TradeStudyPanel struct {
	ctrl *app.Controller

	mu         sync.Mutex
	is2D       bool
	axisXIdx   int
	axisYIdx   int
	stepIdx    int
	maxStallMS float64
	minSMPct   float64
	running    bool
	errMsg     string
	result     *evo.TradeStudyResult
	cancelRun  context.CancelFunc

	modeClicks  [2]widget.Clickable
	axisXClicks [5]widget.Clickable
	axisYClicks [5]widget.Clickable
	stepClicks  [3]widget.Clickable
	slMaxStall  widget.Float
	slMinSM     widget.Float
	btnRun      widget.Clickable
	btnCancel   widget.Clickable
	list        widget.List
	matrixList  widget.List
}

// NewTradeStudyPanel creates a TradeStudyPanel configured for a 2D Span x Sweep carpet study.
func NewTradeStudyPanel(ctrl *app.Controller) *TradeStudyPanel {
	p := &TradeStudyPanel{
		ctrl:       ctrl,
		is2D:       true,
		axisXIdx:   0,
		axisYIdx:   1,
		stepIdx:    0,
		maxStallMS: 32.0,
		minSMPct:   5.0,
	}
	p.list.Axis = layout.Vertical
	p.matrixList.Axis = layout.Vertical
	return p
}

func (p *TradeStudyPanel) ID() dock.PanelID { return "trade_study" }
func (p *TradeStudyPanel) Title() string    { return "Trade Study" }

// Close cancels any running background trade study sweep.
func (p *TradeStudyPanel) Close() {
	p.mu.Lock()
	if p.cancelRun != nil {
		p.cancelRun()
		p.cancelRun = nil
	}
	p.mu.Unlock()
}

// Result returns the latest completed TradeStudyResult.
func (p *TradeStudyPanel) Result() *evo.TradeStudyResult {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.result
}

// BuildConfig constructs an evo.TradeStudyConfig from the current panel controls.
func (p *TradeStudyPanel) BuildConfig() evo.TradeStudyConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	ax := tradeAxisOptions[p.axisXIdx]
	steps := tradeStepPresets[p.stepIdx]
	cfg := evo.TradeStudyConfig{
		AxisX: evo.TradeAxisSpec{
			Param: ax.param,
			Min:   ax.minV,
			Max:   ax.maxV,
			Steps: steps,
		},
		FlightMach:         0.20,
		AltitudeM:          1500.0,
		AlphaDeg:           4.0,
		MaxStallSpeedMS:    p.maxStallMS,
		MinStaticMarginPct: p.minSMPct,
	}
	if p.is2D {
		yIdx := p.axisYIdx
		if yIdx == p.axisXIdx {
			yIdx = (p.axisXIdx + 1) % len(tradeAxisOptions)
		}
		ay := tradeAxisOptions[yIdx]
		cfg.AxisY = &evo.TradeAxisSpec{
			Param: ay.param,
			Min:   ay.minV,
			Max:   ay.maxV,
			Steps: steps,
		}
	}
	return cfg
}

// RunAsync executes the trade study in a cancellable background goroutine.
func (p *TradeStudyPanel) RunAsync(baseModel *model.AircraftModel) {
	if baseModel == nil {
		return
	}
	cfg := p.BuildConfig()
	p.mu.Lock()
	if p.cancelRun != nil {
		p.cancelRun()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelRun = cancel
	p.running = true
	p.errMsg = ""
	p.mu.Unlock()

	go func() {
		defer cancel()
		res, err := evo.RunTradeStudy(ctx, baseModel, cfg)
		if ctx.Err() != nil {
			return
		}
		p.mu.Lock()
		p.running = false
		if err != nil {
			p.errMsg = err.Error()
		} else {
			p.result = res
			p.errMsg = ""
		}
		p.mu.Unlock()
	}()
}

// Layout renders the Trade Study configuration and 1D/2D sensitivity matrix.
func (p *TradeStudyPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.mu.Lock()
	is2D := p.is2D
	axIdx := p.axisXIdx
	ayIdx := p.axisYIdx
	stepIdx := p.stepIdx
	maxStall := p.maxStallMS
	minSM := p.minSMPct
	running := p.running
	errMsg := p.errMsg
	res := p.result
	p.mu.Unlock()

	if running {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(40 * time.Millisecond)})
	}

	modeIdx := 0
	if is2D {
		modeIdx = 1
	}
	axisLabels := make([]string, len(tradeAxisOptions))
	for i, o := range tradeAxisOptions {
		axisLabels[i] = o.label
	}
	components.SetSliderNorm(&p.slMaxStall, maxStall, 15.0, 80.0)
	components.SetSliderNorm(&p.slMinSM, minSM, -5.0, 25.0)

	items := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(10)}, func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.PropCategoryHeader(gtx, th, nil, "Multi-Case Trade Study & Carpet Matrix", true, nil)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, []string{"1D Sensitivity", "2D Carpet Matrix"}, modeIdx, p.modeClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
							if !running {
								p.mu.Lock()
								p.is2D = idx == 1
								p.mu.Unlock()
							}
						})
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, axisLabels, axIdx, p.axisXClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
							if !running {
								p.mu.Lock()
								p.axisXIdx = idx
								p.mu.Unlock()
							}
						})
					}),
				}
				if is2D {
					children = append(children,
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.SegmentedControl(gtx, th, axisLabels, ayIdx, p.axisYClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
								if !running {
									p.mu.Lock()
									p.axisYIdx = idx
									p.mu.Unlock()
								}
							})
						}),
					)
				}
				children = append(children,
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, tradeStepLabels, stepIdx, p.stepClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
							if !running {
								p.mu.Lock()
								p.stepIdx = idx
								p.mu.Unlock()
							}
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Stall Speed", fmt.Sprintf("%.1f m/s", maxStall), &p.slMaxStall, maxStall, 15.0, 80.0)
						if (ev.Changed || ev.DragEnd) && !running {
							p.mu.Lock()
							p.maxStallMS = ev.Value
							p.mu.Unlock()
						}
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Min Static Margin", fmt.Sprintf("%+.1f%% MAC", minSM), &p.slMinSM, minSM, -5.0, 25.0)
						if (ev.Changed || ev.DragEnd) && !running {
							p.mu.Lock()
							p.minSMPct = ev.Value
							p.mu.Unlock()
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if running {
							return components.ActionButton(gtx, th, &p.btnCancel, "Cancel Sweep", false, th.Pal.StatusCritical, func() {
								p.Close()
							})
						}
						gtxBtn := gtx
						gtxBtn.Constraints.Min.X = gtx.Constraints.Max.X
						return components.ActionButton(gtxBtn, th, &p.btnRun, "Run Trade Study", true, color.NRGBA{}, func() {
							if p.ctrl != nil {
								m, _ := p.ctrl.ModelAndHardwareSnapshot()
								p.RunAsync(m)
							}
						})
					}),
				)
				if errMsg != "" {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, errMsg)
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.StatusCritical
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, lbl.Layout)
					}))
				}
				if res != nil {
					children = append(children,
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutTradeMatrixResults(gtx, th, &p.matrixList, res)
						}),
					)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
			})
		},
	}

	return p.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, items[i])
	})
}

func layoutTradeMatrixResults(gtx layout.Context, th *theme.Theme, list *widget.List, res *evo.TradeStudyResult) layout.Dimensions {
	header := fmt.Sprintf("Matrix %dx%d  |  d(L/D)/dX = %+.2f  |  %d ms", res.Rows, res.Cols, res.SensitivityLDPerX, res.ElapsedMS)
	maxRows := len(res.Points)
	if maxRows > 16 {
		maxRows = 16
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := panelLabel(th, header)
			lbl.Font.Weight = font.Medium
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextPrimary
			return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return list.Layout(gtx, maxRows, func(gtx layout.Context, i int) layout.Dimensions {
				ptCopy := res.Points[i]
				status := "OK"
				tone := components.ToneNeutral
				if !ptCopy.Feasible {
					status = "LIMIT"
					tone = components.ToneCaution
				}
				line := fmt.Sprintf("X=%.2f", ptCopy.XVal)
				if res.Is2D {
					line += fmt.Sprintf(" Y=%.2f", ptCopy.YVal)
				}
				line += fmt.Sprintf("  |  L/D %.1f  |  Vs %.1f m/s  |  SM %+.1f%%", ptCopy.LD, ptCopy.StallSpeedMS, ptCopy.StaticMarginPct)
				return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							lbl := panelLabel(th, line)
							lbl.Font.Typeface = "monospace"
							lbl.TextSize = unit.Sp(12)
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.Badge(gtx, th, status, tone)
						}),
					)
				})
			})
		}),
	)
}

// ConstraintStudioState manages per-variable locks, [min, max] bounds, TargetWingID,
// stall/volume constraints, and subsonic airfoil preservation for Optimize Studio (#132).
type ConstraintStudioState struct {
	Variables               []evo.VariableConstraint
	TargetWingID            string
	WingIDs                 []string
	MaxStallSpeedMS         float64
	MinFuelVolumeM3         float64
	PreserveSubsonicAirfoil bool

	preserveTouched bool
	lockClicks      []widget.Clickable
	wingClicks      []widget.Clickable
	btnPreserveAF   widget.Clickable
	slMaxStall      widget.Float
	slMinFuelVol    widget.Float
	varList         widget.List
}

// NewConstraintStudioState initializes constraint controls from baseModel and cfg.
func NewConstraintStudioState(baseModel *model.AircraftModel, cfg evo.EvolutionConfig) *ConstraintStudioState {
	vars, _ := evo.DefaultVariableConstraints(baseModel, cfg)
	var wingIDs []string
	if baseModel != nil {
		for _, w := range baseModel.Geometry.Wings {
			wingIDs = append(wingIDs, w.ID)
		}
	}
	targetID := cfg.TargetWingID
	if targetID == "" && len(wingIDs) > 0 {
		targetID = wingIDs[0]
	}
	return &ConstraintStudioState{
		Variables:               vars,
		TargetWingID:            targetID,
		WingIDs:                 wingIDs,
		MaxStallSpeedMS:         cfg.MaxStallSpeedMS,
		MinFuelVolumeM3:         cfg.MinFuelVolumeM3,
		PreserveSubsonicAirfoil: cfg.PreserveSubsonicAirfoil || cfg.FlightMach < 0.85,
		lockClicks:              make([]widget.Clickable, len(vars)),
		wingClicks:              make([]widget.Clickable, len(wingIDs)),
		varList:                 widget.List{List: layout.List{Axis: layout.Vertical}},
	}
}

// SyncModel refreshes WingIDs and default variable bounds from baseModel and cfg
// while preserving any existing user locks, custom bounds, and TargetWingID selection.
func (s *ConstraintStudioState) SyncModel(baseModel *model.AircraftModel, cfg evo.EvolutionConfig) {
	if s == nil {
		return
	}
	var wingIDs []string
	if baseModel != nil {
		for _, w := range baseModel.Geometry.Wings {
			wingIDs = append(wingIDs, w.ID)
		}
	}
	s.WingIDs = wingIDs
	targetValid := false
	for _, id := range wingIDs {
		if id == s.TargetWingID {
			targetValid = true
			break
		}
	}
	if !targetValid {
		s.TargetWingID = cfg.TargetWingID
		if s.TargetWingID == "" && len(wingIDs) > 0 {
			s.TargetWingID = wingIDs[0]
		}
	}

	prevByName := make(map[string]evo.VariableConstraint, len(s.Variables))
	for _, v := range s.Variables {
		prevByName[v.Name] = v
	}
	vars, _ := evo.DefaultVariableConstraints(baseModel, cfg)
	for i := range vars {
		if old, ok := prevByName[vars[i].Name]; ok {
			vars[i].Locked = old.Locked
			if old.HasMin {
				vars[i].Min = old.Min
				vars[i].HasMin = true
			}
			if old.HasMax {
				vars[i].Max = old.Max
				vars[i].HasMax = true
			}
		}
	}
	s.Variables = vars
	if len(s.lockClicks) < len(vars) {
		s.lockClicks = make([]widget.Clickable, len(vars))
	}
	if len(s.wingClicks) < len(wingIDs) {
		s.wingClicks = make([]widget.Clickable, len(wingIDs))
	}
	if !s.preserveTouched && cfg.FlightMach > 0 && cfg.FlightMach < 0.85 {
		s.PreserveSubsonicAirfoil = true
	}
}

// SetVariableLocked toggles the lock state of variable index idx.
func (s *ConstraintStudioState) SetVariableLocked(idx int, locked bool) {
	if s != nil && idx >= 0 && idx < len(s.Variables) {
		s.Variables[idx].Locked = locked
	}
}

// SetVariableBounds updates [minVal, maxVal] for variable index idx.
func (s *ConstraintStudioState) SetVariableBounds(idx int, minVal, maxVal float64) {
	if s == nil || idx < 0 || idx >= len(s.Variables) {
		return
	}
	if math.IsNaN(minVal) || math.IsInf(minVal, 0) || math.IsNaN(maxVal) || math.IsInf(maxVal, 0) {
		return
	}
	if minVal > maxVal {
		minVal, maxVal = maxVal, minVal
	}
	s.Variables[idx].Min = minVal
	s.Variables[idx].Max = maxVal
	s.Variables[idx].HasMin = true
	s.Variables[idx].HasMax = true
}

// BuildConfig copies base and populates all constraint-aware fields for evo.RunEvolution.
func (s *ConstraintStudioState) BuildConfig(base evo.EvolutionConfig) evo.EvolutionConfig {
	if s == nil {
		return base
	}
	out := base
	out.TargetWingID = s.TargetWingID
	out.MaxStallSpeedMS = s.MaxStallSpeedMS
	out.MinFuelVolumeM3 = s.MinFuelVolumeM3
	out.PreserveSubsonicAirfoil = s.PreserveSubsonicAirfoil
	out.VariableConstraints = make([]evo.VariableConstraint, len(s.Variables))
	copy(out.VariableConstraints, s.Variables)
	return out
}

// Layout renders the Constraint-Aware Optimize Studio card using Gongjang-core primitives.
func (s *ConstraintStudioState) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if s == nil {
		return layout.Dimensions{}
	}
	if len(s.lockClicks) < len(s.Variables) {
		s.lockClicks = make([]widget.Clickable, len(s.Variables))
	}
	if len(s.wingClicks) < len(s.WingIDs) {
		s.wingClicks = make([]widget.Clickable, len(s.WingIDs))
	}
	components.SetSliderNorm(&s.slMaxStall, s.MaxStallSpeedMS, 0.0, 80.0)
	components.SetSliderNorm(&s.slMinFuelVol, s.MinFuelVolumeM3, 0.0, 5.0)

	return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(10)}, func(gtx layout.Context) layout.Dimensions {
		rows := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, "Design Variable Locks & Constraints", true, nil)
				})
			}),
		}
		if len(s.WingIDs) > 0 {
			activeWing := 0
			for i, id := range s.WingIDs {
				if id == s.TargetWingID {
					activeWing = i
					break
				}
			}
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(gtx, th, s.WingIDs, activeWing, s.wingClicks, components.SegmentedOpts{FullWidth: true}, func(idx int) {
					if idx >= 0 && idx < len(s.WingIDs) {
						s.TargetWingID = s.WingIDs[idx]
					}
				})
			}))
		}
		rows = append(rows,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.PropRowToggle(gtx, th, "Preserve Subsonic Airfoil", s.PreserveSubsonicAirfoil, false, &s.btnPreserveAF, func() {
					s.PreserveSubsonicAirfoil = !s.PreserveSubsonicAirfoil
					s.preserveTouched = true
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := "Off"
				if s.MaxStallSpeedMS > 0 {
					lbl = fmt.Sprintf("%.1f m/s", s.MaxStallSpeedMS)
				}
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Stall Speed", lbl, &s.slMaxStall, s.MaxStallSpeedMS, 0.0, 80.0)
				if ev.Changed || ev.DragEnd {
					s.MaxStallSpeedMS = ev.Value
				}
				return d
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := "Off"
				if s.MinFuelVolumeM3 > 0 {
					lbl = fmt.Sprintf("%.2f m3", s.MinFuelVolumeM3)
				}
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Min Wing Volume", lbl, &s.slMinFuelVol, s.MinFuelVolumeM3, 0.0, 5.0)
				if ev.Changed || ev.DragEnd {
					s.MinFuelVolumeM3 = ev.Value
				}
				return d
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.varList.Layout(gtx, len(s.Variables), func(gtx layout.Context, idx int) layout.Dimensions {
					vc := s.Variables[idx]
					label := fmt.Sprintf("Lock %s [%.2f, %.2f]", vc.Name, vc.Min, vc.Max)
					return components.PropRowToggle(gtx, th, label, vc.Locked, false, &s.lockClicks[idx], func() {
						s.Variables[idx].Locked = !s.Variables[idx].Locked
					})
				})
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	})
}
