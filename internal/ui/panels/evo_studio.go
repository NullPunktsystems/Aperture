package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/charts"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/dock"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/evo"
	"github.com/cinderflaer/aperture/pkg/evo/colab"
	"github.com/cinderflaer/aperture/pkg/evo/topology"
	"github.com/cinderflaer/aperture/pkg/plot"
)

type evoPartOption struct {
	kind     evo.PartKind
	title    string
	subtitle string
}

var evoPartOptions = [5]evoPartOption{
	{
		kind:     evo.PartWingPlanform,
		title:    "Wing Shape & Stealth",
		subtitle: "Sweep, taper & span for lift + low radar signature",
	},
	{
		kind:     evo.PartAirfoilCST,
		title:    "Airfoil Section",
		subtitle: "Cross-section camber & thickness for higher L/D",
	},
	{
		kind:     evo.PartWingboxRibTopology,
		title:    "Wing Rib Structure",
		subtitle: "Lightweight internal topology under load",
	},
	{
		kind:     evo.PartStealthChineTail,
		title:    "Stealth Tail",
		subtitle: "V-tail cant angle & area for stability + stealth",
	},
	{
		kind:     evo.PartSDuctNozzle,
		title:    "Engine Duct & Nozzle",
		subtitle: "S-duct / exhaust shaping for low RCS",
	},
}

type evoObjectiveOption struct {
	preset evo.ObjectivePreset
	label  string
}

var evoObjectiveOptions = [4]evoObjectiveOption{
	{preset: evo.ObjectiveBalanced, label: "Balanced"},
	{preset: evo.ObjectiveMaxRange, label: "Max Range (L/D)"},
	{preset: evo.ObjectiveMinRCS, label: "Min Radar (RCS)"},
	{preset: evo.ObjectiveLightWeight, label: "Lightest Weight"},
}

var evoColabGPUs = [4]evo.ColabGPU{
	colab.GPUT4,
	colab.GPUL4,
	colab.GPUA100,
	colab.GPUH100,
}

var evoColabGPULabels = []string{"T4", "L4", "A100", "H100"}

// EvoStudioPanel implements the Optimize workspace as a clear 3-step guided
// engineering panel: (1) What to Optimize, (2) Goal & Compute, (3) Results & Apply.
type EvoStudioPanel struct {
	ctrl *app.Controller

	partClicks    [5]widget.Clickable
	objClicks     [4]widget.Clickable
	computeClicks [2]widget.Clickable
	gpuClicks     [4]widget.Clickable
	btnSurrogate  widget.Clickable
	btnRun        widget.Clickable
	btnCancel     widget.Clickable
	btnApply      widget.Clickable
	btnReset      widget.Clickable
	list          widget.List

	cachedSimpPtr *topology.SIMPResult
	cachedSimpW   int
	cachedSimpOp  paint.ImageOp
	chartConv     charts.State
}

func (p *EvoStudioPanel) ID() dock.PanelID { return "evo_studio" }
func (p *EvoStudioPanel) Title() string    { return "Optimize" }

func (p *EvoStudioPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	st := p.ctrl.EvoSnapshot()
	if st.Running {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(100 * time.Millisecond)})
	}

	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)

	sections := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutStep1Parts(gtx, th, st, panelW)
		},
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutStep2GoalCompute(gtx, th, st, panelW)
		},
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutStep3Results(gtx, th, st, panelW)
		},
	}

	p.list.Axis = layout.Vertical
	return layout.UniformInset(unit.Dp(10)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return p.list.Layout(gtx, len(sections), func(gtx layout.Context, i int) layout.Dimensions {
			bottom := unit.Dp(10)
			if i == len(sections)-1 {
				bottom = unit.Dp(4)
			}
			return layout.Inset{Bottom: bottom}.Layout(gtx, sections[i])
		})
	})
}

func (p *EvoStudioPanel) layoutStepHeader(gtx layout.Context, th *theme.Theme, stepNum, title string, badgeText string, badgeTone components.Tone) layout.Dimensions {
	return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Dp(unit.Dp(20))
				rect := image.Rect(0, 0, sz, sz)
				rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
				paint.FillShape(gtx.Ops, th.Pal.BgElevated, rr.Op(gtx.Ops))
				paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
				cgtx := gtx
				cgtx.Constraints = layout.Exact(image.Pt(sz, sz))
				return layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, stepNum)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.Bold
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body1(th.Mat, title)
				lbl.TextSize = unit.Sp(12.5)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if badgeText == "" {
					return layout.Dimensions{}
				}
				return components.Badge(gtx, th, badgeText, badgeTone)
			}),
		)
	})
}

func (p *EvoStudioPanel) layoutStep1Parts(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	activeIdx := 0
	for i, opt := range evoPartOptions {
		if st.Part == opt.kind {
			activeIdx = i
			break
		}
	}

	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutStepHeader(gtx, th, "1", "What to Optimize", "", components.ToneNeutral)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				twoCol := panelW >= 540
				if !twoCol {
					children := make([]layout.FlexChild, 0, len(evoPartOptions))
					for i := range evoPartOptions {
						idx := i
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							bottom := unit.Dp(6)
							if idx == len(evoPartOptions)-1 {
								bottom = 0
							}
							return layout.Inset{Bottom: bottom}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return p.layoutPartCard(gtx, th, idx, activeIdx == idx, st.Running)
							})
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				}

				var rows []layout.FlexChild
				for i := 0; i < len(evoPartOptions); i += 2 {
					leftIdx := i
					rightIdx := i + 1
					isLastRow := rightIdx >= len(evoPartOptions)
					rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						bottom := unit.Dp(6)
						if isLastRow {
							bottom = 0
						}
						return layout.Inset{Bottom: bottom}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return p.layoutPartCard(gtx, th, leftIdx, activeIdx == leftIdx, st.Running)
									})
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									if rightIdx >= len(evoPartOptions) {
										return layout.Dimensions{}
									}
									return p.layoutPartCard(gtx, th, rightIdx, activeIdx == rightIdx, st.Running)
								}),
							)
						})
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
			}),
		)
	})
}

func (p *EvoStudioPanel) layoutPartCard(gtx layout.Context, th *theme.Theme, idx int, selected, disabled bool) layout.Dimensions {
	opt := evoPartOptions[idx]
	clk := &p.partClicks[idx]
	for clk.Clicked(gtx) {
		if !disabled {
			p.ctrl.SetEvoPart(opt.kind)
		}
	}

	bg := th.Pal.BgPanel
	border := th.Pal.BorderSubtle
	borderW := float32(1)
	if selected {
		bg = th.Pal.BgSelection
		border = th.Pal.AccentPrimary
		borderW = 1.5
	} else if clk.Hovered() && !disabled {
		bg = th.Pal.BgHover
	}

	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						sz := gtx.Dp(unit.Dp(13))
						outer := clip.UniformRRect(image.Rect(0, 0, sz, sz), gtx.Dp(unit.Dp(1)))
						ringCol := th.Pal.BorderStrong
						if selected {
							ringCol = th.Pal.AccentPrimary
						}
						paint.FillShape(gtx.Ops, ringCol, clip.Stroke{Path: outer.Path(gtx.Ops), Width: 1}.Op())
						if selected {
							pad := gtx.Dp(unit.Dp(3))
							paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect(image.Rect(pad, pad, sz-pad, sz-pad)).Op())
						}
						return layout.Dimensions{Size: image.Pt(sz, sz)}
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, opt.title)
							lbl.TextSize = unit.Sp(12.5)
							lbl.Font.Weight = font.SemiBold
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextPrimary
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							sub := material.Body2(th.Mat, opt.subtitle)
							sub.TextSize = unit.Sp(12)
							sub.MaxLines = 2
							sub.Color = th.Pal.TextSecondary
							return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, sub.Layout)
						}),
					)
				}),
			)
		})
		call := macro.Stop()

		w := max(dims.Size.X, gtx.Constraints.Max.X)
		rect := image.Rect(0, 0, w, dims.Size.Y)
		rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(2)))
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		if selected && rect.Dy() > 2 {
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(1, 1), Max: image.Pt(3, rect.Max.Y-1)}.Op())
		}
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: borderW}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	})
}

func (p *EvoStudioPanel) layoutStep2GoalCompute(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	activeObj := 0
	for i, o := range evoObjectiveOptions {
		if st.Objective == o.preset {
			activeObj = i
			break
		}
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

	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutStepHeader(gtx, th, "2", "Goal & Compute", "", components.ToneNeutral)
			}),
			// Objective preset
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.fieldLabel(gtx, th, "Optimization Goal")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if panelW >= 540 {
					labels := []string{
						evoObjectiveOptions[0].label,
						evoObjectiveOptions[1].label,
						evoObjectiveOptions[2].label,
						evoObjectiveOptions[3].label,
					}
					return components.SegmentedControlFull(gtx, th, labels, activeObj, p.objClicks[:], func(idx int) {
						if !st.Running && idx >= 0 && idx < len(evoObjectiveOptions) {
							p.ctrl.SetEvoObjective(evoObjectiveOptions[idx].preset)
						}
					})
				}
				// Compact 2x2 grid so labels never clip at narrow widths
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
			// Compute selector
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.fieldLabel(gtx, th, "Compute")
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
		}

		// Local hardware info OR Colab GPU tier selector (strictly conditional!)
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
								return components.Badge(gtx, th, "CLI Ready", components.ToneNominal)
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

		// AI Surrogate speed-up toggle
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutSurrogateToggle(gtx, th, st.UseSurrogate, st.Running)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			// Primary Run / Running Progress + Cancel control
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutRunOrProgress(gtx, th, st)
			}),
		)

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (p *EvoStudioPanel) layoutObjectivePair(gtx layout.Context, th *theme.Theme, a, b, activeObj int, disabled bool) layout.Dimensions {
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
								lbl := material.Body2(th.Mat, "✓")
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
							sub := material.Body2(th.Mat, "Screens 10x more designs per generation with neural models")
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
		return components.ActionButton(gtxBtn, th, &p.btnRun, "Run Optimization", true, color.NRGBA{}, func() {
			p.ctrl.StartEvo()
		})
	}

	// Live non-blocking progress bar + status + Cancel button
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

func (p *EvoStudioPanel) layoutStep3Results(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	badgeText := ""
	badgeTone := components.ToneNeutral
	if st.Running {
		badgeText = "RUNNING"
		badgeTone = components.ToneAccent
	} else if st.AppliedNote != "" {
		badgeText = "APPLIED"
		badgeTone = components.ToneNominal
	} else if st.Result != nil {
		badgeText = "READY TO APPLY"
		badgeTone = components.ToneNominal
	}

	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutStepHeader(gtx, th, "3", "Results & Apply", badgeText, badgeTone)
			}),
		}

		if st.LastError != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutInlineBanner(gtx, th, "Optimization failed: "+st.LastError, components.ToneCritical)
			}))
		} else if st.StatusNote != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutInlineBanner(gtx, th, st.StatusNote, components.ToneCaution)
			}))
		}

		// While running, show live convergence chart once >= 2 generations have reported
		if st.Running {
			if len(st.LiveHistory) >= 2 {
				children = append(children,
					layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						h := gtx.Dp(unit.Dp(200))
						cgtx := gtx
						cgtx.Constraints.Min.Y = h
						cgtx.Constraints.Max.Y = h
						return p.layoutHistoryChart(cgtx, th, partDisplayName(st.Part), st.LiveHistory)
					}),
				)
			} else {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "Evaluating candidate designs in the background — the 3D viewport stays interactive.")
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		}

		// Idle empty state
		if st.Result == nil {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "Click Run Optimization above to compare Before vs After performance and apply the winning design.")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		}

		// Completed Results: Before -> After table + Visualization + Apply/Reset
		res := st.Result
		headers := []string{"Metric", "Before", "After", "Change"}
		weights := []float32{1.45, 0.85, 0.85, 0.95}
		if panelW < 420 {
			weights = []float32{1.25, 0.80, 0.80, 1.0}
		}
		rows := buildComparisonRows(res)

		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.DataTable(gtx, th, headers, weights, rows)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		)

		// SIMP topology heatmap or interactive convergence chart
		if res.TopologyResult != nil && len(res.TopologyResult.Densities) > 0 {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutSIMPHeatmap(gtx, th, res.TopologyResult, "Optimized Rib Structure")
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			)
		}
		if len(res.History) >= 2 {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					h := gtx.Dp(unit.Dp(210))
					cgtx := gtx
					cgtx.Constraints.Min.Y = h
					cgtx.Constraints.Max.Y = h
					return p.layoutHistoryChart(cgtx, th, partDisplayName(res.Part), res.History)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			)
		}

		if st.AppliedNote != "" {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutInlineBanner(gtx, th, st.AppliedNote, components.ToneNominal)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			)
		}

		// Apply to Aircraft + Reset / Discard
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			applyLabel := "Apply to Aircraft"
			applyPrimary := true
			if st.AppliedNote != "" {
				applyLabel = "Apply Again"
				applyPrimary = false
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1.4, func(gtx layout.Context) layout.Dimensions {
					gtxA := gtx
					gtxA.Constraints.Min.X = gtx.Constraints.Max.X
					return components.ActionButton(gtxA, th, &p.btnApply, applyLabel, applyPrimary, color.NRGBA{}, func() {
						_ = p.ctrl.ApplyBestEvoCandidate()
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					gtxR := gtx
					gtxR.Constraints.Min.X = gtx.Constraints.Max.X
					return components.ActionButton(gtxR, th, &p.btnReset, "Reset / Discard", false, color.NRGBA{}, func() {
						p.ctrl.ResetEvo()
					})
				}),
			)
		}))

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (p *EvoStudioPanel) fieldLabel(gtx layout.Context, th *theme.Theme, text string) layout.Dimensions {
	lbl := material.Body2(th.Mat, text)
	lbl.TextSize = unit.Sp(12)
	lbl.Font.Weight = font.Medium
	lbl.MaxLines = 1
	lbl.Color = th.Pal.TextSecondary
	return layout.Inset{Bottom: unit.Dp(5)}.Layout(gtx, lbl.Layout)
}

func (p *EvoStudioPanel) layoutInlineBanner(gtx layout.Context, th *theme.Theme, msg string, tone components.Tone) layout.Dimensions {
	bg, border, accent, fg := components.IndustrialToneStyle(th, tone)
	return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, msg)
			lbl.TextSize = unit.Sp(12)
			lbl.Color = fg
			return lbl.Layout(gtx)
		})
		call := macro.Stop()
		w := max(dims.Size.X, gtx.Constraints.Max.X)
		rect := image.Rect(0, 0, w, dims.Size.Y)
		rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(2)))
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		if accent.A > 0 && rect.Dy() > 2 {
			paint.FillShape(gtx.Ops, accent, clip.Rect{Min: image.Pt(1, 1), Max: image.Pt(3, rect.Max.Y-1)}.Op())
		}
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
	})
}

func partDisplayName(part evo.PartKind) string {
	for _, opt := range evoPartOptions {
		if opt.kind == part {
			return opt.title
		}
	}
	return string(part)
}

func buildComparisonRows(res *evo.EvolutionResult) [][]components.TableCell {
	if res == nil {
		return nil
	}
	b := res.Baseline.Metrics
	a := res.Best.Metrics
	var rows [][]components.TableCell

	addPctRow := func(name string, bv, av float64, unitFmt string, higherBetter bool) {
		pct := 0.0
		if math.Abs(bv) > 1e-9 {
			pct = (av - bv) / math.Abs(bv) * 100.0
		}
		tone := components.ToneNeutral
		if (higherBetter && av > bv+1e-6) || (!higherBetter && av < bv-1e-6) {
			tone = components.ToneNominal
		} else if (higherBetter && av < bv-1e-6) || (!higherBetter && av > bv+1e-6) {
			tone = components.ToneCaution
		}
		rows = append(rows, []components.TableCell{
			{Text: name},
			{Text: fmt.Sprintf(unitFmt, bv)},
			{Text: fmt.Sprintf(unitFmt, av)},
			{Text: fmt.Sprintf("%+.1f%%", pct), IsBadge: true, Tone: tone},
		})
	}

	addDiffRow := func(name string, bv, av float64, unitFmt, diffFmt string, higherBetter bool) {
		diff := av - bv
		tone := components.ToneNeutral
		if (higherBetter && diff > 1e-6) || (!higherBetter && diff < -1e-6) {
			tone = components.ToneNominal
		} else if (higherBetter && diff < -1e-6) || (!higherBetter && diff > 1e-6) {
			tone = components.ToneCaution
		}
		rows = append(rows, []components.TableCell{
			{Text: name},
			{Text: fmt.Sprintf(unitFmt, bv)},
			{Text: fmt.Sprintf(unitFmt, av)},
			{Text: fmt.Sprintf(diffFmt, diff), IsBadge: true, Tone: tone},
		})
	}

	switch res.Part {
	case evo.PartWingPlanform:
		addPctRow("Lift-to-Drag (L/D)", b["L_D"], a["L_D"], "%.1f", true)
		addDiffRow("Frontal RCS", b["frontal_rcs_dbsm"], a["frontal_rcs_dbsm"], "%.1f dBsm", "%+.1f dB", false)
		addPctRow("Wing Mass", b["wing_mass_kg"], a["wing_mass_kg"], "%.0f kg", false)
	case evo.PartAirfoilCST:
		addPctRow("Lift-to-Drag (L/D)", b["L_D"], a["L_D"], "%.1f", true)
		addPctRow("Lift Coeff (Cl)", b["Cl"], a["Cl"], "%.3f", true)
		addPctRow("Drag Coeff (Cd)", b["Cd"], a["Cd"], "%.4f", false)
	case evo.PartWingboxRibTopology:
		rows = append(rows,
			[]components.TableCell{
				{Text: "Mass Reduction"},
				{Text: "0%"},
				{Text: fmt.Sprintf("-%.0f%%", a["mass_reduction_pct"])},
				{Text: fmt.Sprintf("-%.0f%% mass", a["mass_reduction_pct"]), IsBadge: true, Tone: components.ToneNominal},
			},
			[]components.TableCell{
				{Text: "Solid Volume"},
				{Text: "100%"},
				{Text: fmt.Sprintf("%.0f%%", a["volume_fraction"]*100.0)},
				{Text: fmt.Sprintf("%.0f%% saved", (1.0-a["volume_fraction"])*100.0), IsBadge: true, Tone: components.ToneNominal},
			},
		)
	case evo.PartStealthChineTail:
		addDiffRow("Frontal RCS", b["frontal_rcs_dbsm"], a["frontal_rcs_dbsm"], "%.1f dBsm", "%+.1f dB", false)
		addDiffRow("Edge Alignment", b["planform_alignment_score"], a["planform_alignment_score"], "%.1f", "%+.1f", true)
		addDiffRow("Tail Cant Angle", b["cant_deg"], a["cant_deg"], "%.1f°", "%+.1f°", true)
	case evo.PartSDuctNozzle:
		addPctRow("Pressure Recovery", b["pressure_recovery"]*100, a["pressure_recovery"]*100, "%.1f%%", true)
		addPctRow("Intake Shielding", b["los_shielding_frac"]*100, a["los_shielding_frac"]*100, "%.0f%%", true)
		addPctRow("Tail IR Signature", b["ir_tail_kw_sr"], a["ir_tail_kw_sr"], "%.2f kW/sr", false)
	default:
		addPctRow("Overall Score", res.Baseline.ScalarScore, res.Best.ScalarScore, "%.2f", true)
	}

	elapsedStr := fmt.Sprintf("%d ms", res.ElapsedMS)
	if res.ElapsedMS >= 1000 {
		elapsedStr = fmt.Sprintf("%.2f s", float64(res.ElapsedMS)/1000.0)
	}
	rows = append(rows, []components.TableCell{
		{Text: "Run Time"},
		{Text: "—"},
		{Text: elapsedStr},
		{Text: string(res.BackendUsed), IsBadge: true, Tone: components.ToneNeutral},
	})
	return rows
}

func (p *EvoStudioPanel) layoutHistoryChart(gtx layout.Context, th *theme.Theme, title string, history []evo.GenerationEvent) layout.Dimensions {
	gens := make([]float64, 0, len(history))
	scores := make([]float64, 0, len(history))
	base := make([]float64, 0, len(history))
	for _, ev := range history {
		gens = append(gens, float64(ev.Generation))
		scores = append(scores, ev.BestScore)
		base = append(base, ev.BaselineScore)
	}
	return charts.LayoutInteractive(gtx, th, &p.chartConv, plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: fmt.Sprintf("Optimization Progress — %s", title),
		XAxis: plot.AxisSpec{Label: "Generation"},
		YAxis: plot.AxisSpec{Label: "Score"},
		Series: []plot.SeriesData{
			{Name: "Best", X: gens, Y: scores},
			{Name: "Baseline", X: gens, Y: base},
		},
	})
}

func (p *EvoStudioPanel) layoutSIMPHeatmap(gtx layout.Context, th *theme.Theme, tr *topology.SIMPResult, title string) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, title, func(gtx layout.Context) layout.Dimensions {
				return toolbarLabel(gtx, th, fmt.Sprintf("Solid %.0f%% · -%.0f%% mass", tr.VolumeFraction*100, tr.MassReductionPct))
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			if w < 40 || tr.Config.Nx <= 0 || tr.Config.Ny <= 0 {
				return layout.Dimensions{Size: image.Pt(w, gtx.Dp(unit.Dp(120)))}
			}
			maxH := gtx.Dp(unit.Dp(180))
			h := min(maxH, max(gtx.Dp(unit.Dp(96)), w*tr.Config.Ny/tr.Config.Nx))
			sz := image.Pt(w, h)

			if p.cachedSimpPtr != tr || p.cachedSimpW != w {
				nx, ny := tr.Config.Nx, tr.Config.Ny
				img := image.NewRGBA(image.Rect(0, 0, w, h))
				for py := 0; py < h; py++ {
					fy := (1.0 - float64(py)/float64(max(h-1, 1))) * float64(ny-1)
					y0 := int(math.Floor(fy))
					y1 := min(ny-1, y0+1)
					wy := fy - float64(y0)
					for px := 0; px < w; px++ {
						fx := float64(px) / float64(max(w-1, 1)) * float64(nx-1)
						x0 := int(math.Floor(fx))
						x1 := min(nx-1, x0+1)
						wx := fx - float64(x0)

						d00 := tr.Densities[y0*nx+x0]
						d10 := tr.Densities[y0*nx+x1]
						d01 := tr.Densities[y1*nx+x0]
						d11 := tr.Densities[y1*nx+x1]
						rho := (1-wy)*((1-wx)*d00+wx*d10) + wy*((1-wx)*d01+wx*d11)
						rho = math.Max(0, math.Min(1, rho))

						col := color.RGBA{
							R: uint8(30 + rho*158),
							G: uint8(34 + rho*172),
							B: uint8(42 + rho*192),
							A: 255,
						}
						img.SetRGBA(px, py, col)
					}
				}
				p.cachedSimpOp = paint.NewImageOp(img)
				p.cachedSimpPtr = tr
				p.cachedSimpW = w
			}

			area := clip.Rect{Max: sz}.Push(gtx.Ops)
			p.cachedSimpOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			area.Pop()
			drawBoxOutline(gtx.Ops, image.Rect(0, 0, sz.X, sz.Y), th.Pal.BorderSubtle)
			return layout.Dimensions{Size: sz}
		}),
	)
}

// Helper for thermal/ISAR heatmaps shared across panels.
func turboColor(t float64) color.RGBA {
	if math.IsNaN(t) || t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	r := math.Max(0, math.Min(1, 0.1357+t*(4.6153+t*(-42.6603+t*(132.1310+t*(-152.9423+t*59.2863))))))
	g := math.Max(0, math.Min(1, 0.0914+t*(2.2641+t*(1.4022+t*(-14.8726+t*(18.4264-t*6.8902))))))
	b := math.Max(0, math.Min(1, 0.1066+t*(12.7419+t*(-60.5820+t*(110.3627+t*(-89.9031+t*27.3482))))))
	return color.RGBA{R: uint8(r * 255), G: uint8(g * 255), B: uint8(b * 255), A: 255}
}
