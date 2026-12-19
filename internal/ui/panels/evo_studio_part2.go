package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func (p *EvoStudioPanel) layoutSolverSection(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	activeObj := 0
	for i, o := range evoObjectiveOptions {
		if st.Objective == o.preset {
			activeObj = i
			break
		}
	}
	algoIdx := 0
	if !st.UseMAPElites {
		algoIdx = 1
	}
	isColab := st.Backend == evo.BackendColabGPU
	computeIdx := 0
	if isColab {
		computeIdx = 1
	}
	activeGPU := 0
	for i, g := range evoColabGPUs {
		if st.ColabGPU == g {
			activeGPU = i
			break
		}
	}
	activeBinIdx := 1
	for i, b := range evoArchiveBinPresets {
		if st.ArchiveBins == b {
			activeBinIdx = i
			break
		}
	}

	// Sync sliders when user is not dragging.
	components.SetSliderNorm(&p.slGenerations, float64(st.Generations), 5, 500)
	components.SetSliderNorm(&p.slPopSize, float64(st.PopSize), 8, 128)
	components.SetSliderNorm(&p.slMutSigma, st.MutationSigma, 0.03, 0.50)
	components.SetSliderNorm(&p.slGradSteps, float64(st.GradientSteps), 0, 16)
	components.SetSliderNorm(&p.slTargetMach, st.TargetMach, 0.25, 2.50)
	components.SetSliderNorm(&p.slStaticMarg, st.MinStaticMarginPct, -5.0, 25.0)
	components.SetSliderNorm(&p.slMaxRCS, st.MaxRCSdBsm, -40.0, 20.0)

	return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(10)}, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, "Solver & Constraints", true, nil)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				inner := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return p.fieldLabel(gtx, th, "Search Algorithm")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, []string{"MAP-Elites (QD)", "NSGA-II / ES"}, algoIdx, p.algoClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
							if !st.Running {
								p.ctrl.SetEvoUseMAPElites(idx == 0)
							}
						})
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return p.fieldLabel(gtx, th, "Optimization Goal")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						labels := make([]string, len(evoObjectiveOptions))
						for i, opt := range evoObjectiveOptions {
							if panelW < 540 {
								labels[i] = compactEvoObjectiveLabel(opt)
							} else {
								labels[i] = opt.label
							}
						}
						return components.SegmentedControl(gtx, th, labels, activeObj, p.objClicks[:len(evoObjectiveOptions)], components.SegmentedOpts{FullWidth: true}, func(idx int) {
							if !st.Running && idx >= 0 && idx < len(evoObjectiveOptions) {
								p.ctrl.SetEvoObjective(evoObjectiveOptions[idx].preset)
							}
						})
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),

					// Single clean Evolution Loops control (replaces stacked stepper + presets + slider).
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Evolution Loops", fmt.Sprintf("%d loops", st.Generations), &p.slGenerations, float64(st.Generations), 5, 500)
						if (ev.Changed || ev.DragEnd) && !st.Running {
							p.ctrl.SetEvoGenerations(int(math.Round(ev.Value)))
						}
						return d
					}),

					// Hyperparameter & constraint sliders
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						slPop := func(gtx layout.Context) layout.Dimensions {
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Population Size", fmt.Sprintf("%d", st.PopSize), &p.slPopSize, float64(st.PopSize), 8, 128)
							if (ev.Changed || ev.DragEnd) && !st.Running {
								p.ctrl.SetEvoPopSize(int(math.Round(ev.Value)))
							}
							return d
						}
						slSig := func(gtx layout.Context) layout.Dimensions {
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Mutation Sigma", fmt.Sprintf("%.2f", st.MutationSigma), &p.slMutSigma, st.MutationSigma, 0.03, 0.50)
							if (ev.Changed || ev.DragEnd) && !st.Running {
								p.ctrl.SetEvoMutationSigma(ev.Value)
							}
							return d
						}
						slGrad := func(gtx layout.Context) layout.Dimensions {
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Surrogate Gradient Steps", fmt.Sprintf("%d", st.GradientSteps), &p.slGradSteps, float64(st.GradientSteps), 0, 16)
							if (ev.Changed || ev.DragEnd) && !st.Running {
								p.ctrl.SetEvoGradientSteps(int(math.Round(ev.Value)))
							}
							return d
						}
						slMach := func(gtx layout.Context) layout.Dimensions {
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Target Mach", fmt.Sprintf("M %.2f", st.TargetMach), &p.slTargetMach, st.TargetMach, 0.25, 2.50)
							if (ev.Changed || ev.DragEnd) && !st.Running {
								p.ctrl.SetEvoTargetMach(ev.Value)
							}
							return d
						}
						slSM := func(gtx layout.Context) layout.Dimensions {
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Min Static Margin", fmt.Sprintf("%+.1f%% MAC", st.MinStaticMarginPct), &p.slStaticMarg, st.MinStaticMarginPct, -5.0, 25.0)
							if (ev.Changed || ev.DragEnd) && !st.Running {
								p.ctrl.SetEvoMinStaticMarginPct(ev.Value)
							}
							return d
						}
						slRCS := evoMaxRCSSliderWidget(p, th, st)

						if panelW >= 540 {
							flexRows := []layout.FlexChild{
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layoutTwoCol(gtx, slPop, slSig)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layoutTwoCol(gtx, slGrad, slMach)
								}),
							}
							if slRCS != nil {
								flexRows = append(flexRows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layoutTwoCol(gtx, slSM, slRCS)
								}))
							} else {
								flexRows = append(flexRows, layout.Rigid(slSM))
							}
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx, flexRows...)
						}
						flexRows := []layout.FlexChild{
							layout.Rigid(slPop),
							layout.Rigid(slSig),
							layout.Rigid(slGrad),
							layout.Rigid(slMach),
							layout.Rigid(slSM),
						}
						if slRCS != nil {
							flexRows = append(flexRows, layout.Rigid(slRCS))
						}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, flexRows...)
					}),
				}

				if st.UseMAPElites && st.Part != evo.PartWingboxRibTopology {
					axisLabels := []string{
						app.EvoBehaviorAxisOptions[0].Label,
						app.EvoBehaviorAxisOptions[1].Label,
						app.EvoBehaviorAxisOptions[2].Label,
					}
					if panelW < 520 {
						axisLabels = evoCompactAxisLabels
					}
					inner = append(inner,
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return p.fieldLabel(gtx, th, "MAP-Elites Archive Grid")
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.SegmentedControl(gtx, th, evoArchiveBinLabels, activeBinIdx, p.archiveBinClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
								if !st.Running && idx >= 0 && idx < len(evoArchiveBinPresets) {
									p.ctrl.SetEvoArchiveBins(evoArchiveBinPresets[idx])
								}
							})
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return p.fieldLabel(gtx, th, "Behavior Space Axes")
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.SegmentedControl(gtx, th, axisLabels, st.BehaviorAxesIdx, p.behaviorAxisClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
								if !st.Running {
									p.ctrl.SetEvoBehaviorAxes(idx)
								}
							})
						}),
					)
				}

				inner = append(inner,
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := panelLabel(th, fmt.Sprintf("Deterministic RNG Seed: %d", st.Seed))
								lbl.TextSize = unit.Sp(12)
								lbl.Color = th.Pal.TextSecondary
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnRandomSeed, "Randomize", components.ButtonSecondary, components.ButtonCompact, false, func() {
									if !st.Running {
										p.ctrl.RandomizeEvoSeed()
									}
								})
							}),
						)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return p.fieldLabel(gtx, th, "Compute Backend")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, []string{"Local (Fast)", "Google Colab GPU"}, computeIdx, p.computeClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
							if st.Running {
								return
							}
							if idx == 1 {
								p.ctrl.SetEvoBackend(evo.BackendColabGPU)
							} else {
								p.ctrl.SetEvoBackend(evo.BackendAuto)
							}
						})
					}),
				)

				if !isColab {
					hwNote := "Local multi-core CPU"
					if st.GPUProbe.Available && st.GPUProbe.DeviceName != "" {
						vramGB := st.GPUProbe.VRAMBytes / (1024 * 1024 * 1024)
						if vramGB > 0 {
							hwNote = fmt.Sprintf("Local: %s (%d GB VRAM)", st.GPUProbe.DeviceName, vramGB)
						} else {
							hwNote = fmt.Sprintf("Local: %s", st.GPUProbe.DeviceName)
						}
					}
					inner = append(inner, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, hwNote)
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextMuted
						return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, lbl.Layout)
					}))
				} else {
					inner = append(inner,
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return p.fieldLabel(gtx, th, "Colab GPU Tier")
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if st.ColabAvail {
										return components.Badge(gtx, th, "CLI Ready", components.ToneNeutral)
									}
									return components.Badge(gtx, th, "Local Fallback", components.ToneCaution)
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.SegmentedControl(gtx, th, evoColabGPULabels, activeGPU, p.gpuClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
								if !st.Running && idx >= 0 && idx < len(evoColabGPUs) {
									p.ctrl.SetEvoColabGPU(evoColabGPUs[idx])
								}
							})
						}),
					)
				}

				inner = append(inner,
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowToggle(gtx, th, "AI Surrogate Speed-Up", st.UseSurrogate, false, &p.btnSurrogate, func() {
							if !st.Running {
								p.ctrl.SetEvoUseSurrogate(!st.UseSurrogate)
							}
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutEvoSubsonicGuardNote(gtx, th, st)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return p.layoutVariableBoundsSection(gtx, th, st, panelW)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return p.layoutRunOrProgress(gtx, th, st)
					}),
				)

				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, inner...)
			}),
		)
	})
}

func compactEvoObjectiveLabel(opt evoObjectiveOption) string {
	switch opt.preset {
	case evo.ObjectiveBalanced:
		return "Balanced"
	case evo.ObjectiveMaxRange:
		return "Max Range"
	case evo.ObjectiveMinRCS:
		return "Min RCS"
	case evo.ObjectiveLightWeight:
		return "Lightest"
	default:
		return opt.label
	}
}

func (p *EvoStudioPanel) layoutLiveTelemetryBar(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot) layout.Dimensions {
	totalGens := st.TotalGens
	if totalGens <= 0 {
		totalGens = st.Generations
	}
	speedup := 1.0
	if st.ExactEvals > 0 && st.SurrogateEvals > 0 {
		speedup = float64(st.ExactEvals+st.SurrogateEvals) / float64(st.ExactEvals)
	}
	speedupStr := fmt.Sprintf("%.1fx", speedup)
	if st.SurrogateR2 > 0 {
		speedupStr = fmt.Sprintf("%.1fx (R2=%.2f)", speedup, st.SurrogateR2)
	}
	sigmaStr := "-"
	if st.EpistemicSigma > 0 {
		sigmaStr = fmt.Sprintf("%.3f", st.EpistemicSigma)
	}

	line := fmt.Sprintf("Gen %d/%d  |  Evals %d  |  Speedup %s  |  Sigma %s  |  Exact %d",
		st.CurrentGen, totalGens, st.TotalEvals, speedupStr, sigmaStr, st.ExactEvals)

	h := gtx.Dp(unit.Dp(28))
	sz := image.Pt(gtx.Constraints.Max.X, h)
	paint.FillShape(gtx.Ops, th.Pal.BgCardInset, clip.Rect{Max: sz}.Op())

	cgtx := gtx
	cgtx.Constraints = layout.Exact(sz)
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := panelLabel(th, line)
			lbl.Font.Typeface = "monospace"
			lbl.TextSize = unit.Sp(12)
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		})
	})
	return layout.Dimensions{Size: sz}
}

func layoutTwoCol(gtx layout.Context, left, right layout.Widget) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, left)
		}),
		layout.Flexed(1, right),
	)
}

func (p *EvoStudioPanel) layoutRunOrProgress(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot) layout.Dimensions {
	if !st.Running {
		gtxBtn := gtx
		gtxBtn.Constraints.Min.X = gtx.Constraints.Max.X
		modeTag := "MAP-Elites QD"
		if !st.UseMAPElites || st.Part == evo.PartWingboxRibTopology {
			modeTag = "NSGA-II"
		}
		label := fmt.Sprintf("Run %s (%d Loops)", modeTag, st.Generations)
		// Max 1 Signal Orange CTA per view: yield primary highlight to Apply Best when unapplied results are ready.
		runPrimary := st.Result == nil || st.AppliedNote != ""
		return components.ActionButton(gtxBtn, th, &p.btnRun, label, runPrimary, color.NRGBA{}, func() {
			p.ctrl.StartEvo(p.BuildConstrainedConfig)
		})
	}

	statusLine := fmt.Sprintf("Optimizing... Gen %d/%d", st.CurrentGen, max(st.TotalGens, 1))
	if st.CancelRequested {
		statusLine = "Canceling optimization..."
	} else {
		if st.ElapsedMS > 0 {
			statusLine += fmt.Sprintf(" · %.1fs", float64(st.ElapsedMS)/1000.0)
		}
		if st.LiveBestLabel != "" {
			statusLine += " · " + st.LiveBestLabel
		}
	}

	frac := st.ProgressFrac
	if frac < 0.06 {
		frac = 0.06
	}
	if frac > 1.0 {
		frac = 1.0
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := panelLabel(th, statusLine)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.Medium
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ActionButton(gtx, th, &p.btnCancel, "Cancel", false, th.Pal.StatusCritical, func() {
						p.ctrl.CancelEvo()
					})
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			h := gtx.Dp(unit.Dp(8))
			r := min(gtx.Dp(th.RadiusPill), h/2)
			trackRect := image.Rect(0, 0, w, h)
			track := clip.UniformRRect(trackRect, r)
			paint.FillShape(gtx.Ops, th.Pal.BgControl, track.Op(gtx.Ops))
			fillW := max(h, int(float64(w)*frac))
			if fillW > w {
				fillW = w
			}
			bar := clip.UniformRRect(image.Rect(0, 0, fillW, h), r)
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, bar.Op(gtx.Ops))
			return layout.Dimensions{Size: image.Pt(w, h)}
		}),
	)
}

func layoutEvoSubsonicGuardNote(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot) layout.Dimensions {
	if st.TargetMach >= 0.85 {
		return layout.Dimensions{}
	}
	lbl := panelLabel(th, "Subsonic regime (M < 0.85): existing airfoil family preserved automatically.")
	lbl.TextSize = unit.Sp(12)
	lbl.MaxLines = 1
	lbl.Color = th.Pal.TextMuted
	return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, lbl.Layout)
}

type evoBoundClickState struct {
	mu        sync.Mutex
	minDec    []widget.Clickable
	minInc    []widget.Clickable
	maxDec    []widget.Clickable
	maxInc    []widget.Clickable
	boundList widget.List
}

var evoBoundClicks sync.Map

func getEvoBoundClicks(cs *ConstraintStudioState, n int) *evoBoundClickState {
	v, ok := evoBoundClicks.Load(cs)
	var st *evoBoundClickState
	if ok {
		st = v.(*evoBoundClickState)
	} else {
		st = &evoBoundClickState{
			boundList: widget.List{List: layout.List{Axis: layout.Vertical}},
		}
		actual, _ := evoBoundClicks.LoadOrStore(cs, st)
		st = actual.(*evoBoundClickState)
	}
	st.mu.Lock()
	if len(st.minDec) < n {
		st.minDec = make([]widget.Clickable, n)
		st.minInc = make([]widget.Clickable, n)
		st.maxDec = make([]widget.Clickable, n)
		st.maxInc = make([]widget.Clickable, n)
	}
	st.mu.Unlock()
	return st
}

func (p *EvoStudioPanel) layoutVariableBoundsSection(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	cs := p.ensureConstraints(st)
	if cs == nil || len(cs.Variables) == 0 {
		return layout.Dimensions{}
	}
	unlocked := make([]int, 0, len(cs.Variables))
	for i := range cs.Variables {
		if !cs.Variables[i].Locked {
			unlocked = append(unlocked, i)
		}
	}
	if len(unlocked) == 0 {
		return layout.Dimensions{}
	}
	clicks := getEvoBoundClicks(cs, len(cs.Variables))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.fieldLabel(gtx, th, "Parameter Bounds [Min, Max]")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return clicks.boundList.Layout(gtx, len(unlocked), func(gtx layout.Context, row int) layout.Dimensions {
				idx := unlocked[row]
				vc := cs.Variables[idx]
				span := math.Abs(vc.Max - vc.Min)
				step := math.Max(0.01, span*0.05)
				loLimit := vc.Min - math.Max(1.0, span*2.0)
				hiLimit := vc.Max + math.Max(1.0, span*2.0)
				minRow := func(gtx layout.Context) layout.Dimensions {
					return components.PropRowStepperEditable(
						gtx, th, vc.Name+" Min", fmt.Sprintf("%.2f", vc.Min), row%2 == 1,
						&clicks.minDec[idx], &clicks.minInc[idx],
						vc.Min, loLimit, hiLimit, vc.Min, "",
						func() {
							if !st.Running {
								cs.SetVariableBounds(idx, vc.Min-step, vc.Max)
							}
						},
						func() {
							if !st.Running {
								cs.SetVariableBounds(idx, math.Min(vc.Max, vc.Min+step), vc.Max)
							}
						},
						func(v float64) {
							if !st.Running {
								cs.SetVariableBounds(idx, v, vc.Max)
							}
						},
					)
				}
				maxRow := func(gtx layout.Context) layout.Dimensions {
					return components.PropRowStepperEditable(
						gtx, th, vc.Name+" Max", fmt.Sprintf("%.2f", vc.Max), row%2 == 1,
						&clicks.maxDec[idx], &clicks.maxInc[idx],
						vc.Max, loLimit, hiLimit, vc.Max, "",
						func() {
							if !st.Running {
								cs.SetVariableBounds(idx, vc.Min, math.Max(vc.Min, vc.Max-step))
							}
						},
						func() {
							if !st.Running {
								cs.SetVariableBounds(idx, vc.Min, vc.Max+step)
							}
						},
						func(v float64) {
							if !st.Running {
								cs.SetVariableBounds(idx, vc.Min, v)
							}
						},
					)
				}
				if panelW >= 540 {
					return layoutTwoCol(gtx, minRow, maxRow)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(minRow),
					layout.Rigid(maxRow),
				)
			})
		}),
	)
}
