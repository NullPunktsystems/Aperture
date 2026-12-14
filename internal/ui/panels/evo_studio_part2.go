package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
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

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Solver & Constraints", true, nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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
						if panelW >= 540 {
							labels := make([]string, len(evoObjectiveOptions))
							for i, opt := range evoObjectiveOptions {
								labels[i] = opt.label
							}
							return components.SegmentedControl(gtx, th, labels, activeObj, p.objClicks[:len(evoObjectiveOptions)], components.SegmentedOpts{FullWidth: true}, func(idx int) {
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
								lbl := material.Body2(th.Mat, fmt.Sprintf("Deterministic RNG Seed: %d", st.Seed))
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
						lbl := material.Body2(th.Mat, hwNote)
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
					layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return p.layoutRunOrProgress(gtx, th, st)
					}),
				)

				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, inner...)
			})
		}),
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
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
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: sz}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: sz}.Op())

	cgtx := gtx
	cgtx.Constraints = layout.Exact(sz)
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, line)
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
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return components.Button(gtx, th, clk, opt.label, components.ButtonSecondary, components.ButtonStandard, active, func() {
		if !disabled {
			p.ctrl.SetEvoObjective(opt.preset)
		}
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
		// Max 1 Signal Orange CTA per view: yield primary highlight to Apply Best when unapplied results are ready.
		runPrimary := st.Result == nil || st.AppliedNote != ""
		return components.ActionButton(gtxBtn, th, &p.btnRun, label, runPrimary, color.NRGBA{}, func() {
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
