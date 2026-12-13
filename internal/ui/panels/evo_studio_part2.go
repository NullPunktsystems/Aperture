package panels

import (
	"fmt"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
)

func (p *EvoStudioPanel) layoutStep2GoalCompute(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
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

	// Sync sliders when user is not dragging
	components.SetSliderNorm(&p.slGenerations, float64(st.Generations), 5, 500)
	components.SetSliderNorm(&p.slPopSize, float64(st.PopSize), 8, 128)
	components.SetSliderNorm(&p.slMutSigma, st.MutationSigma, 0.03, 0.50)
	components.SetSliderNorm(&p.slGradSteps, float64(st.GradientSteps), 0, 16)
	components.SetSliderNorm(&p.slTargetMach, st.TargetMach, 0.25, 2.50)
	components.SetSliderNorm(&p.slStaticMarg, st.MinStaticMarginPct, -5.0, 25.0)
	components.SetSliderNorm(&p.slMaxRCS, st.MaxRCSdBsm, -40.0, 20.0)

	algoBadge := fmt.Sprintf("%d loops · Pop %d", st.Generations, st.PopSize)

	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutStepHeader(gtx, th, "2", "Solver, Loops & Constraints", algoBadge, components.ToneNeutral)
			}),
			// Algorithm mode: MAP-Elites (QD) vs NSGA-II / ES
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.fieldLabel(gtx, th, "Search Algorithm")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControlFull(gtx, th, []string{"MAP-Elites (QD)", "NSGA-II / ES"}, algoIdx, p.algoClicks[:], func(idx int) {
					if !st.Running {
						p.ctrl.SetEvoUseMAPElites(idx == 0)
					}
				})
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),

			// Optimization Goal
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.fieldLabel(gtx, th, "Optimization Goal")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if panelW >= 540 {
					labels := make([]string, len(evoObjectiveOptions))
					for i, opt := range evoObjectiveOptions {
						labels[i] = opt.label
					}
					return components.SegmentedControlFull(gtx, th, labels, activeObj, p.objClicks[:len(evoObjectiveOptions)], func(idx int) {
						if !st.Running && idx >= 0 && idx < len(evoObjectiveOptions) {
							p.ctrl.SetEvoObjective(evoObjectiveOptions[idx].preset)
						}
					})
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return p.layoutObjectivePair(gtx, th, 0, 1, activeObj, st.Running)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return p.layoutObjectivePair(gtx, th, 2, 3, activeObj, st.Running)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),

			// Evolution Loops (Generations): Quick presets + stepper + slider
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return p.fieldLabel(gtx, th, "Evolution Loops (5..500)")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ActionButton(gtx, th, &p.btnLoopMinus, "-5", false, color.NRGBA{}, func() {
									if !st.Running {
										p.ctrl.SetEvoGenerations(st.Generations - 5)
									}
								})
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ActionButton(gtx, th, &p.btnLoopPlus, "+5", false, color.NRGBA{}, func() {
									if !st.Running {
										p.ctrl.SetEvoGenerations(st.Generations + 5)
									}
								})
							}),
						)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				presetIdx := -1
				labels := make([]string, len(evoLoopPresets))
				for i, n := range evoLoopPresets {
					labels[i] = fmt.Sprintf("%d", n)
					if st.Generations == n {
						presetIdx = i
					}
				}
				return components.SegmentedControlFull(gtx, th, labels, presetIdx, p.loopPresetClicks[:], func(idx int) {
					if !st.Running && idx >= 0 && idx < len(evoLoopPresets) {
						p.ctrl.SetEvoGenerations(evoLoopPresets[idx])
					}
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d, ch := components.SliderRow(gtx, th, "Generations / Iterations", fmt.Sprintf("%d loops", st.Generations), &p.slGenerations, 5, 500)
				if ch && !st.Running {
					p.ctrl.SetEvoGenerations(int(math.Round(components.SliderValue(&p.slGenerations, 5, 500))))
				}
				return d
			}),

			// Two-column hyperparameter sliders on wide panels
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				slPop := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Population Size", fmt.Sprintf("%d", st.PopSize), &p.slPopSize, 8, 128)
					if ch && !st.Running {
						p.ctrl.SetEvoPopSize(int(math.Round(components.SliderValue(&p.slPopSize, 8, 128))))
					}
					return d
				}
				slSig := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Mutation Sigma", fmt.Sprintf("%.2f", st.MutationSigma), &p.slMutSigma, 0.03, 0.50)
					if ch && !st.Running {
						p.ctrl.SetEvoMutationSigma(components.SliderValue(&p.slMutSigma, 0.03, 0.50))
					}
					return d
				}
				slGrad := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Surrogate Gradient Steps", fmt.Sprintf("%d", st.GradientSteps), &p.slGradSteps, 0, 16)
					if ch && !st.Running {
						p.ctrl.SetEvoGradientSteps(int(math.Round(components.SliderValue(&p.slGradSteps, 0, 16))))
					}
					return d
				}
				slMach := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Target Mach", fmt.Sprintf("M %.2f", st.TargetMach), &p.slTargetMach, 0.25, 2.50)
					if ch && !st.Running {
						p.ctrl.SetEvoTargetMach(components.SliderValue(&p.slTargetMach, 0.25, 2.50))
					}
					return d
				}
				slSM := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Min Static Margin", fmt.Sprintf("%+.1f%% MAC", st.MinStaticMarginPct), &p.slStaticMarg, -5.0, 25.0)
					if ch && !st.Running {
						p.ctrl.SetEvoMinStaticMarginPct(components.SliderValue(&p.slStaticMarg, -5.0, 25.0))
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

		// MAP-Elites Archive Grid & Behavior Axes selectors
		if st.UseMAPElites && st.Part != evo.PartWingboxRibTopology {
			axisLabels := []string{
				app.EvoBehaviorAxisOptions[0].Label,
				app.EvoBehaviorAxisOptions[1].Label,
				app.EvoBehaviorAxisOptions[2].Label,
			}
			if panelW < 520 {
				axisLabels = evoCompactAxisLabels
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.fieldLabel(gtx, th, "MAP-Elites Archive Grid")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControlFull(gtx, th, evoArchiveBinLabels, activeBinIdx, p.archiveBinClicks[:], func(idx int) {
						if !st.Running && idx >= 0 && idx < len(evoArchiveBinPresets) {
							p.ctrl.SetEvoArchiveBins(evoArchiveBinPresets[idx])
						}
					})
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.fieldLabel(gtx, th, "Behavior Space Axes")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControlFull(gtx, th, axisLabels, st.BehaviorAxesIdx, p.behaviorAxisClicks[:], func(idx int) {
						if !st.Running {
							p.ctrl.SetEvoBehaviorAxes(idx)
						}
					})
				}),
			)
		}

		// Seed row + Compute backend
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, fmt.Sprintf("Deterministic RNG Seed: %d", st.Seed))
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ActionButton(gtx, th, &p.btnRandomSeed, "Randomize Seed", false, color.NRGBA{}, func() {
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
				return components.SegmentedControlFull(gtx, th, []string{"Local (Fast)", "Google Colab GPU"}, computeIdx, p.computeClicks[:], func(idx int) {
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
			hwNote := "Runs locally on multi-core CPU."
			if st.GPUProbe.Available && st.GPUProbe.DeviceName != "" {
				vramGB := st.GPUProbe.VRAMBytes / (1024 * 1024 * 1024)
				if vramGB > 0 {
					hwNote = fmt.Sprintf("Local hardware: %s (%d GB VRAM)", st.GPUProbe.DeviceName, vramGB)
				} else {
					hwNote = fmt.Sprintf("Local hardware: %s", st.GPUProbe.DeviceName)
				}
			}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, hwNote)
				lbl.TextSize = unit.Sp(12)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return layout.Inset{Top: unit.Dp(5)}.Layout(gtx, lbl.Layout)
			}))
		} else {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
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
					return components.SegmentedControlFull(gtx, th, evoColabGPULabels, activeGPU, p.gpuClicks[:], func(idx int) {
						if !st.Running && idx >= 0 && idx < len(evoColabGPUs) {
							p.ctrl.SetEvoColabGPU(evoColabGPUs[idx])
						}
					})
				}),
			)
		}

		// AI Surrogate toggle + Run / Progress
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutSurrogateToggle(gtx, th, st.UseSurrogate, st.Running)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutRunOrProgress(gtx, th, st)
			}),
		)

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (p *EvoStudioPanel) layoutLiveTelemetryBar(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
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
	sigmaStr := "—"
	if st.EpistemicSigma > 0 {
		sigmaStr = fmt.Sprintf("%.3f", st.EpistemicSigma)
	}

	kpis := []components.KPI{
		{Label: "Generation", Value: fmt.Sprintf("%d / %d", st.CurrentGen, totalGens)},
		{Label: "Evaluations", Value: fmt.Sprintf("%d", st.TotalEvals)},
		{Label: "Surrogate Speedup", Value: speedupStr, Tone: components.ToneAccent},
		{Label: "Epistemic Sigma", Value: sigmaStr},
		{Label: "Exact Verified", Value: fmt.Sprintf("%d", st.ExactEvals), Tone: components.ToneNeutral},
	}
	cols := 5
	if panelW < 680 {
		cols = 3
	}
	if panelW < 420 {
		cols = 2
	}
	return components.Card(gtx, th, "Live Telemetry & Neural Active Learning", func(gtx layout.Context) layout.Dimensions {
		return components.KPIGrid(gtx, th, cols, kpis)
	})
}

func layoutTwoCol(gtx layout.Context, left, right layout.Widget) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, left)
		}),
		layout.Flexed(1, right),
	)
}

func (p *EvoStudioPanel) layoutObjectivePair(gtx layout.Context, th *theme.Theme, a, b, activeObj int, disabled bool) layout.Dimensions {
	if a >= len(evoObjectiveOptions) {
		return layout.Dimensions{}
	}
	if b >= len(evoObjectiveOptions) {
		return p.layoutObjectivePill(gtx, th, a, activeObj == a, disabled)
	}
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return p.layoutObjectivePill(gtx, th, a, activeObj == a, disabled)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.layoutObjectivePill(gtx, th, b, activeObj == b, disabled)
		}),
	)
}

func (p *EvoStudioPanel) layoutObjectivePill(gtx layout.Context, th *theme.Theme, idx int, active, disabled bool) layout.Dimensions {
	opt := evoObjectiveOptions[idx]
	clk := &p.objClicks[idx]
	for clk.Clicked(gtx) {
		if !disabled {
			p.ctrl.SetEvoObjective(opt.preset)
		}
	}
	bg := th.Pal.BgPanel
	border := th.Pal.BorderSubtle
	fg := th.Pal.TextSecondary
	if active {
		bg = th.Pal.BgSelection
		border = th.Pal.AccentPrimary
		fg = th.Pal.TextPrimary
	} else if clk.Hovered() && !disabled {
		bg = th.Pal.BgHover
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, opt.label)
				lbl.TextSize = unit.Sp(12)
				lbl.MaxLines = 1
				if active {
					lbl.Font.Weight = font.SemiBold
				}
				lbl.Color = fg
				return lbl.Layout(gtx)
			})
		})
		call := macro.Stop()
		w := max(dims.Size.X, gtx.Constraints.Max.X)
		rect := image.Rect(0, 0, w, dims.Size.Y)
		rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(2)))
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		if active && rect.Dy() > 2 {
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(1, rect.Max.Y-2), Max: image.Pt(max(1, w-1), rect.Max.Y)}.Op())
		}
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	})
}

func (p *EvoStudioPanel) layoutSurrogateToggle(gtx layout.Context, th *theme.Theme, enabled, disabled bool) layout.Dimensions {
	for p.btnSurrogate.Clicked(gtx) {
		if !disabled {
			p.ctrl.SetEvoUseSurrogate(!enabled)
		}
	}
	return p.btnSurrogate.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						sz := gtx.Dp(unit.Dp(16))
						rect := image.Rect(0, 0, sz, sz)
						rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
						if enabled {
							paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, rr.Op(gtx.Ops))
							cgtx := gtx
							cgtx.Constraints = layout.Exact(image.Pt(sz, sz))
							return layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, "X")
								lbl.TextSize = unit.Sp(12)
								lbl.Font.Weight = font.Bold
								lbl.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
								return lbl.Layout(gtx)
							})
						}
						paint.FillShape(gtx.Ops, th.Pal.BgPanel, rr.Op(gtx.Ops))
						paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1.5}.Op())
						return layout.Dimensions{Size: image.Pt(sz, sz)}
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "Use AI Surrogate Speed-Up")
							lbl.TextSize = unit.Sp(12)
							lbl.Font.Weight = font.Medium
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextPrimary
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							sub := material.Body2(th.Mat, "Screens 10x more designs per loop with deep ensemble UCB + exact physics verification")
							sub.TextSize = unit.Sp(12)
							sub.MaxLines = 2
							sub.Color = th.Pal.TextSecondary
							return layout.Inset{Top: unit.Dp(1)}.Layout(gtx, sub.Layout)
						}),
					)
				}),
			)
		})
		call := macro.Stop()
		w := max(dims.Size.X, gtx.Constraints.Max.X)
		rect := image.Rect(0, 0, w, dims.Size.Y)
		rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(2)))
		bg := th.Pal.BgPanel
		if p.btnSurrogate.Hovered() && !disabled {
			bg = th.Pal.BgHover
		}
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	})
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
		return components.ActionButton(gtxBtn, th, &p.btnRun, label, true, color.NRGBA{}, func() {
			p.ctrl.StartEvo()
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
					lbl := material.Body2(th.Mat, statusLine)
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
			r := gtx.Dp(unit.Dp(1))
			trackRect := image.Rect(0, 0, w, h)
			track := clip.UniformRRect(trackRect, r)
			paint.FillShape(gtx.Ops, th.Pal.BgHeader, track.Op(gtx.Ops))
			fillW := max(h, int(float64(w)*frac))
			if fillW > w {
				fillW = w
			}
			bar := clip.UniformRRect(image.Rect(0, 0, fillW, h), r)
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, bar.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: track.Path(gtx.Ops), Width: 1}.Op())
			return layout.Dimensions{Size: image.Pt(w, h)}
		}),
	)
}
