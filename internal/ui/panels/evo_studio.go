package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/charts"
	"github.com/cinderflaer/gongjang-core/pkg/ui/components"
	"github.com/cinderflaer/gongjang-core/pkg/ui/dock"
	"github.com/cinderflaer/gongjang-core/pkg/ui/theme"
	"github.com/cinderflaer/aperture/pkg/evo"
	"github.com/cinderflaer/gongjang-core/pkg/colab"
	"github.com/cinderflaer/aperture/pkg/evo/neural"
	"github.com/cinderflaer/aperture/pkg/evo/topology"
	"github.com/cinderflaer/gongjang-core/pkg/plot"
)

type evoPartOption struct {
	kind     evo.PartKind
	title    string
	subtitle string
}

var evoPartOptions = [6]evoPartOption{
	{
		kind:     evo.PartFullAircraft,
		title:    "Full Aircraft",
		subtitle: "11-gene coupled wing, tail, fuselage, propulsion & CG",
	},
	{
		kind:     evo.PartWingPlanform,
		title:    "Wing Planform & Stealth",
		subtitle: "Sweep, taper & span for lift + low radar signature",
	},
	{
		kind:     evo.PartAirfoilCST,
		title:    "Airfoil CST Section",
		subtitle: "Cross-section camber & thickness for higher L/D",
	},
	{
		kind:     evo.PartWingboxRibTopology,
		title:    "SIMP Rib Topology",
		subtitle: "Lightweight internal wingbox structure under load",
	},
	{
		kind:     evo.PartStealthChineTail,
		title:    "Stealth Chine & Tail",
		subtitle: "V-tail cant angle & edge alignment for low RCS",
	},
	{
		kind:     evo.PartSDuctNozzle,
		title:    "S-Duct & Exhaust Nozzle",
		subtitle: "Intake shielding & 2D nozzle shaping for low IR/RCS",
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

var evoLoopPresets = [5]int{12, 25, 50, 100, 200}
var evoArchiveBinPresets = [4]int{4, 6, 8, 10}
var evoArchiveBinLabels = []string{"4x4", "6x6", "8x8", "10x10"}
var evoInverseConfigLabels = []string{"Conventional", "Stealth V-Tail", "Canard Delta", "Forward Swept"}

// EvoStudioPanel implements the Optimize workspace with full-aircraft & component
// evolution, Differentiable MAP-Elites QD heatmap, Named Archetypes, Hall of Fame,
// Pareto trade-off chart, neural active-learning telemetry, and Mission-to-Airframe
// Inverse Designer.
type EvoStudioPanel struct {
	ctrl *app.Controller

	// Top mode switcher: 0 = Evolution Optimizer, 1 = Inverse Airframe Designer
	activeTab int
	tabClicks [2]widget.Clickable

	// Step 1 & Step 2 controls
	partClicks         [6]widget.Clickable
	algoClicks         [2]widget.Clickable
	objClicks          [4]widget.Clickable
	loopPresetClicks   [5]widget.Clickable
	btnLoopMinus       widget.Clickable
	btnLoopPlus        widget.Clickable
	archiveBinClicks   [4]widget.Clickable
	behaviorAxisClicks [3]widget.Clickable
	computeClicks      [2]widget.Clickable
	gpuClicks          [4]widget.Clickable
	btnSurrogate       widget.Clickable
	btnRandomSeed      widget.Clickable
	btnRun             widget.Clickable
	btnCancel          widget.Clickable

	// Step 2 machined sliders
	slGenerations widget.Float
	slPopSize     widget.Float
	slMutSigma    widget.Float
	slGradSteps   widget.Float
	slTargetMach  widget.Float
	slStaticMarg  widget.Float
	slMaxRCS      widget.Float

	// Step 3 Results & MAP-Elites interactive state
	heatmapTag       int
	heatmapRect      image.Rectangle
	selectedCellRow  int
	selectedCellCol  int
	hasSelectedCell  bool
	hoveredCellRow   int
	hoveredCellCol   int
	hasHoveredCell   bool
	btnApplyNiche    widget.Clickable
	archetypeClicks  [8]widget.Clickable
	hofApplyClicks   [5]widget.Clickable
	btnApply         widget.Clickable
	btnRevert        widget.Clickable
	btnExportJSON    widget.Clickable
	btnReset         widget.Clickable

	// Inverse Airframe Designer controls
	invCfgClicks     [4]widget.Clickable
	slInvMach        widget.Float
	slInvRange       widget.Float
	slInvPayload     widget.Float
	slInvMaxRCS      widget.Float
	slInvMinTW       widget.Float
	slInvCeiling     widget.Float
	btnSynthesize    widget.Clickable
	btnApplyInverse  widget.Clickable

	list widget.List

	cachedSimpPtr *topology.SIMPResult
	cachedSimpW   int
	cachedSimpOp  paint.ImageOp
	chartConv     charts.State
	chartPareto   charts.State
}

func (p *EvoStudioPanel) ID() dock.PanelID { return "evo_studio" }
func (p *EvoStudioPanel) Title() string    { return "Optimize" }

// SetActiveSection switches between 0 (Evolution Optimizer) and 1 (Inverse Airframe Designer).
func (p *EvoStudioPanel) SetActiveSection(tab int) {
	if tab < 0 || tab > 1 {
		tab = 0
	}
	p.activeTab = tab
}

// SelectMAPElitesCell selects a specific (row, col) cell in the 2D MAP-Elites archive.
func (p *EvoStudioPanel) SelectMAPElitesCell(row, col int) {
	p.selectedCellRow = row
	p.selectedCellCol = col
	p.hasSelectedCell = true
}

// ApplySelectedNiche applies the currently selected MAP-Elites cell candidate to the live aircraft.
func (p *EvoStudioPanel) ApplySelectedNiche() error {
	st := p.ctrl.EvoSnapshot()
	if st.Result == nil || st.Result.MAPElites == nil {
		return fmt.Errorf("no MAP-Elites archive available")
	}
	cell := p.findSelectedCell(st.Result.MAPElites)
	if cell == nil {
		return fmt.Errorf("no occupied MAP-Elites cell selected")
	}
	return p.ctrl.ApplyEvoCandidate(cell.Candidate, cell.Archetype)
}

func (p *EvoStudioPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	st := p.ctrl.EvoSnapshot()
	if st.Running {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(100 * time.Millisecond)})
	}

	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)

	var sections []layout.Widget
	sections = append(sections, func(gtx layout.Context) layout.Dimensions {
		return p.layoutStudioHeader(gtx, th, st, panelW)
	})

	if p.activeTab == 1 {
		sections = append(sections, func(gtx layout.Context) layout.Dimensions {
			return p.layoutInverseDesigner(gtx, th, st, panelW)
		})
	} else {
		sections = append(sections,
			func(gtx layout.Context) layout.Dimensions {
				return p.layoutStep1Parts(gtx, th, st, panelW)
			},
			func(gtx layout.Context) layout.Dimensions {
				return p.layoutStep2GoalCompute(gtx, th, st, panelW)
			},
			func(gtx layout.Context) layout.Dimensions {
				return p.layoutLiveTelemetryBar(gtx, th, st, panelW)
			},
			func(gtx layout.Context) layout.Dimensions {
				return p.layoutStep3Results(gtx, th, st, panelW)
			},
		)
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

func (p *EvoStudioPanel) layoutStudioHeader(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControlFull(gtx, th, []string{"Evolution Optimizer", "Mission Inverse Designer"}, p.activeTab, p.tabClicks[:], func(idx int) {
					p.activeTab = idx
				})
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutAISuiteBadges(gtx, th, st.SuiteStatus, panelW)
			}),
		)
	})
}

func (p *EvoStudioPanel) layoutAISuiteBadges(gtx layout.Context, th *theme.Theme, statuses []neural.ModelStatus, panelW float32) layout.Dimensions {
	if len(statuses) == 0 {
		return layout.Dimensions{}
	}
	loadedCount := 0
	for _, s := range statuses {
		if s.Loaded {
			loadedCount++
		}
	}
	shortName := func(id neural.ModelID) string {
		switch id {
		case neural.ModelAirfoil:
			return "Airfoil"
		case neural.ModelFighterWing:
			return "Wing"
		case neural.ModelStealthRCS:
			return "RCS"
		case neural.ModelPropulsionCycle:
			return "Prop"
		case neural.ModelFBWAutotuner:
			return "FBW"
		case neural.ModelStructuresFlutter:
			return "Struct"
		case neural.ModelInverseDesigner:
			return "Inverse"
		default:
			return string(id)
		}
	}

	perRow := 7
	if panelW < 620 {
		perRow = 4
	}
	if panelW < 420 {
		perRow = 3
	}

	var rows []layout.FlexChild
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, fmt.Sprintf("AI Suite Models (%d/%d Loaded)", loadedCount, len(statuses)))
		lbl.TextSize = unit.Sp(12)
		lbl.Font.Weight = font.Medium
		lbl.MaxLines = 1
		lbl.Color = th.Pal.TextSecondary
		return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
	}))

	for i := 0; i < len(statuses); i += perRow {
		end := min(i+perRow, len(statuses))
		slice := statuses[i:end]
		isLast := end >= len(statuses)
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var cols []layout.FlexChild
			for j, ms := range slice {
				modelSt := ms
				rightPad := unit.Dp(4)
				if j == len(slice)-1 {
					rightPad = 0
				}
				cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					tone := components.ToneNeutral
					tag := shortName(modelSt.ID) + ": Physics"
					if modelSt.Loaded {
						tone = components.ToneNominal
						if modelSt.ValR2 > 0 {
							tag = fmt.Sprintf("%s R2=%.2f", shortName(modelSt.ID), modelSt.ValR2)
						} else {
							tag = shortName(modelSt.ID) + ": Ready"
						}
					}
					return layout.Inset{Right: rightPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.Badge(gtx, th, tag, tone)
					})
				}))
			}
			bot := unit.Dp(4)
			if isLast {
				bot = 0
			}
			return layout.Inset{Bottom: bot}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, cols...)
			})
		}))
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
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
				return p.layoutStepHeader(gtx, th, "1", "What to Optimize", partDisplayName(st.Part), components.ToneAccent)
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
					isLastRow := rightIdx >= len(evoPartOptions)-1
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
				slRCS := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Max Frontal RCS", fmt.Sprintf("%+.1f dBsm", st.MaxRCSdBsm), &p.slMaxRCS, -40.0, 20.0)
					if ch && !st.Running {
						p.ctrl.SetEvoMaxRCSdBsm(components.SliderValue(&p.slMaxRCS, -40.0, 20.0))
					}
					return d
				}

				if panelW >= 540 {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutTwoCol(gtx, slPop, slSig)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutTwoCol(gtx, slGrad, slMach)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutTwoCol(gtx, slSM, slRCS)
						}),
					)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(slPop),
					layout.Rigid(slSig),
					layout.Rigid(slGrad),
					layout.Rigid(slMach),
					layout.Rigid(slSM),
					layout.Rigid(slRCS),
				)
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
				axisLabels = []string{"L/D vs RCS", "Range vs Turn", "Mass vs SM"}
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
		{Label: "Exact Verified", Value: fmt.Sprintf("%d", st.ExactEvals), Tone: components.ToneNominal},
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
				return p.layoutStepHeader(gtx, th, "3", "Results, MAP-Elites Archive & Apply", badgeText, badgeTone)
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

		if st.Result == nil {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "Configure loop count, algorithm, and constraints above, then click Run to build the MAP-Elites archive and compare Before vs After performance.")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		}

		res := st.Result

		// 1. Named Archetype Champions Strip
		archetypes := extractNamedArchetypes(res)
		if len(archetypes) > 0 {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutArchetypeStrip(gtx, th, archetypes, panelW)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			)
		}

		// 2. Interactive 2D MAP-Elites Quality-Diversity Heatmap + Selected Niche Inspector
		if res.MAPElites != nil && res.MAPElites.Rows > 0 && res.MAPElites.Cols > 0 {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutMAPElitesSection(gtx, th, res.MAPElites, panelW)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			)
		}

		// 3. Before vs After Comparison Table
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

		// 4. Hall of Fame (Top-5 Designs)
		hof := extractHallOfFame(res, 5)
		if len(hof) > 0 {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutHallOfFame(gtx, th, hof)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			)
		}

		// 5. SIMP topology heatmap (when applicable)
		if res.TopologyResult != nil && len(res.TopologyResult.Densities) > 0 {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutSIMPHeatmap(gtx, th, res.TopologyResult, "Optimized Rib Structure")
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			)
		}

		// 6. Convergence + Pareto Trade-off Charts (side-by-side on wide, stacked on narrow)
		hasHistory := len(res.History) >= 2
		hasPareto := len(res.ParetoFront) >= 2 || (res.MAPElites != nil && len(res.MAPElites.Cells) >= 2)
		if hasHistory || hasPareto {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					convWidget := func(gtx layout.Context) layout.Dimensions {
						h := gtx.Dp(unit.Dp(210))
						cgtx := gtx
						cgtx.Constraints.Min.Y = h
						cgtx.Constraints.Max.Y = h
						return p.layoutHistoryChart(cgtx, th, partDisplayName(res.Part), res.History)
					}
					paretoWidget := func(gtx layout.Context) layout.Dimensions {
						h := gtx.Dp(unit.Dp(210))
						cgtx := gtx
						cgtx.Constraints.Min.Y = h
						cgtx.Constraints.Max.Y = h
						return p.layoutParetoChart(cgtx, th, res)
					}
					if hasHistory && hasPareto && panelW >= 720 {
						return layoutTwoCol(gtx, convWidget, paretoWidget)
					}
					var cRows []layout.FlexChild
					if hasHistory {
						cRows = append(cRows, layout.Rigid(convWidget))
					}
					if hasHistory && hasPareto {
						cRows = append(cRows, layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout))
					}
					if hasPareto {
						cRows = append(cRows, layout.Rigid(paretoWidget))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, cRows...)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			)
		}

		if st.AppliedNote != "" {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutInlineBanner(gtx, th, st.AppliedNote, components.ToneNominal)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			)
		}
		if st.ExportNote != "" {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutInlineBanner(gtx, th, st.ExportNote, components.ToneAccent)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			)
		}

		// 7. Action Row: Apply Best | Undo / Revert | Export JSON | Reset
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			applyLabel := "Apply Best to Aircraft"
			applyPrimary := true
			if st.AppliedNote != "" {
				applyLabel = "Apply Best Again"
				applyPrimary = false
			}
			row1 := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1.3, func(gtx layout.Context) layout.Dimensions {
						gtxA := gtx
						gtxA.Constraints.Min.X = gtx.Constraints.Max.X
						return components.ActionButton(gtxA, th, &p.btnApply, applyLabel, applyPrimary, color.NRGBA{}, func() {
							_ = p.ctrl.ApplyBestEvoCandidate()
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						gtxB := gtx
						gtxB.Constraints.Min.X = gtx.Constraints.Max.X
						return components.ActionButton(gtxB, th, &p.btnRevert, "Revert to Baseline", false, color.NRGBA{}, func() {
							_ = p.ctrl.RevertEvoToBaseline()
						})
					}),
				)
			}
			row2 := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						gtxE := gtx
						gtxE.Constraints.Min.X = gtx.Constraints.Max.X
						return components.ActionButton(gtxE, th, &p.btnExportJSON, "Export Genome JSON", false, color.NRGBA{}, func() {
							_, _ = p.ctrl.ExportEvoGenomeJSON(res.Best)
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						gtxR := gtx
						gtxR.Constraints.Min.X = gtx.Constraints.Max.X
						return components.ActionButton(gtxR, th, &p.btnReset, "Reset / Discard", false, color.NRGBA{}, func() {
							p.hasSelectedCell = false
							p.ctrl.ResetEvo()
						})
					}),
				)
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(row1),
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(row2),
			)
		}))

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

type namedArchetype struct {
	label     string
	candidate evo.Candidate
	row, col  int
	hasCell   bool
}

func extractNamedArchetypes(res *evo.EvolutionResult) []namedArchetype {
	if res == nil {
		return nil
	}
	var pool []evo.Candidate
	if res.MAPElites != nil {
		for _, c := range res.MAPElites.Cells {
			pool = append(pool, c.Candidate)
		}
	}
	if len(pool) == 0 {
		pool = append(pool, res.ParetoFront...)
	}
	if len(pool) == 0 {
		pool = []evo.Candidate{res.Best}
	}

	var out []namedArchetype
	findCell := func(id string) (int, int, bool) {
		if res.MAPElites == nil {
			return 0, 0, false
		}
		for _, cell := range res.MAPElites.Cells {
			if cell.Candidate.ID == id {
				return cell.Row, cell.Col, true
			}
		}
		return 0, 0, false
	}

	// Standard 4 tactical archetypes
	bestLD := pool[0]
	bestStealth := pool[0]
	lightest := pool[0]
	balanced := res.Best
	for _, c := range pool[1:] {
		if c.Metrics["L_D"] > bestLD.Metrics["L_D"] {
			bestLD = c
		}
		if c.Metrics["frontal_rcs_dbsm"] < bestStealth.Metrics["frontal_rcs_dbsm"] {
			bestStealth = c
		}
		mC := c.Metrics["wing_mass_kg"]
		mL := lightest.Metrics["wing_mass_kg"]
		if mC > 0 && (mL <= 0 || mC < mL) {
			lightest = c
		}
	}

	addItem := func(label string, cand evo.Candidate) {
		r, col, ok := findCell(cand.ID)
		out = append(out, namedArchetype{label: label, candidate: cand, row: r, col: col, hasCell: ok})
	}
	addItem("Max L/D", bestLD)
	addItem("Deep Stealth", bestStealth)
	addItem("Lightest", lightest)
	addItem("Balanced", balanced)

	if res.MAPElites != nil && len(res.MAPElites.ArchetypeChampions) > 0 {
		orderedNames := []string{
			evo.ArchetypeStealthInterceptor,
			evo.ArchetypeSupercruiser,
			evo.ArchetypeHighGDogfighter,
			evo.ArchetypeLongRangeStrike,
		}
		for _, name := range orderedNames {
			if c, ok := res.MAPElites.ArchetypeChampions[name]; ok && len(out) < 8 {
				addItem(name, c)
			}
		}
	}
	return out
}

func (p *EvoStudioPanel) layoutArchetypeStrip(gtx layout.Context, th *theme.Theme, items []namedArchetype, panelW float32) layout.Dimensions {
	perRow := 4
	if panelW < 540 {
		perRow = 2
	}
	var rows []layout.FlexChild
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return p.fieldLabel(gtx, th, "Named Archetype Champions (Click to Apply)")
	}))
	for i := 0; i < len(items) && i < len(p.archetypeClicks); i += perRow {
		end := min(i+perRow, min(len(items), len(p.archetypeClicks)))
		isLastRow := end >= len(items)
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var cols []layout.FlexChild
			for j := i; j < end; j++ {
				idx := j
				item := items[idx]
				rightPad := unit.Dp(4)
				if j == end-1 {
					rightPad = 0
				}
				cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: rightPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtxB := gtx
						gtxB.Constraints.Min.X = gtx.Constraints.Max.X
						return components.ActionButton(gtxB, th, &p.archetypeClicks[idx], item.label, false, color.NRGBA{}, func() {
							if item.hasCell {
								p.SelectMAPElitesCell(item.row, item.col)
							}
							_ = p.ctrl.ApplyEvoCandidate(item.candidate, item.label)
						})
					})
				}))
			}
			bot := unit.Dp(4)
			if isLastRow {
				bot = 0
			}
			return layout.Inset{Bottom: bot}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func (p *EvoStudioPanel) findSelectedCell(arc *evo.MAPElitesArchive) *evo.MAPElitesCell {
	if arc == nil || len(arc.Cells) == 0 {
		return nil
	}
	if p.hasSelectedCell {
		for i := range arc.Cells {
			if arc.Cells[i].Row == p.selectedCellRow && arc.Cells[i].Col == p.selectedCellCol {
				return &arc.Cells[i]
			}
		}
	}
	// Default to global champion cell
	bestIdx := 0
	for i := 1; i < len(arc.Cells); i++ {
		if arc.Cells[i].Candidate.ScalarScore > arc.Cells[bestIdx].Candidate.ScalarScore {
			bestIdx = i
		}
	}
	return &arc.Cells[bestIdx]
}

func (p *EvoStudioPanel) layoutMAPElitesSection(gtx layout.Context, th *theme.Theme, arc *evo.MAPElitesArchive, panelW float32) layout.Dimensions {
	gridWidget := func(gtx layout.Context) layout.Dimensions {
		return p.layoutMAPElitesHeatmap(gtx, th, arc)
	}
	inspectorWidget := func(gtx layout.Context) layout.Dimensions {
		return p.layoutSelectedNicheInspector(gtx, th, arc)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th,
				fmt.Sprintf("MAP-Elites %dx%d Quality-Diversity Archive", arc.Rows, arc.Cols),
				func(gtx layout.Context) layout.Dimensions {
					return toolbarLabel(gtx, th, fmt.Sprintf("Coverage %.0f%% · %d/%d Niches · QD %.1f",
						arc.CoveragePct, len(arc.Cells), arc.Rows*arc.Cols, arc.QDScore))
				})
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if panelW >= 680 {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
					layout.Flexed(1.15, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, gridWidget)
					}),
					layout.Flexed(0.85, inspectorWidget),
				)
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(gridWidget),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(inspectorWidget),
			)
		}),
	)
}

func (p *EvoStudioPanel) layoutMAPElitesHeatmap(gtx layout.Context, th *theme.Theme, arc *evo.MAPElitesArchive) layout.Dimensions {
	w := gtx.Constraints.Max.X
	if w < 120 {
		w = 120
	}
	gridH := min(gtx.Dp(unit.Dp(260)), max(gtx.Dp(unit.Dp(170)), w*3/5))
	padL := gtx.Dp(unit.Dp(18))
	padR := gtx.Dp(unit.Dp(8))
	padT := gtx.Dp(unit.Dp(8))
	padB := gtx.Dp(unit.Dp(22))
	gridRect := image.Rect(padL, padT, max(padL+40, w-padR), max(padT+40, gridH-padB))
	p.heatmapRect = gridRect

	// Build lookup map and min/max score + champion location
	cellMap := make(map[[2]int]*evo.MAPElitesCell, len(arc.Cells))
	minScore, maxScore := math.Inf(1), math.Inf(-1)
	champRow, champCol := -1, -1
	for i := range arc.Cells {
		c := &arc.Cells[i]
		cellMap[[2]int{c.Row, c.Col}] = c
		s := c.Candidate.ScalarScore
		if s < minScore {
			minScore = s
		}
		if s > maxScore {
			maxScore = s
			champRow, champCol = c.Row, c.Col
		}
	}
	if !isFinite(minScore) || !isFinite(maxScore) || maxScore-minScore < 1e-9 {
		minScore, maxScore = 0, 1
	}

	// Process pointer events (click & hover on cells)
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: &p.heatmapTag,
			Kinds:  pointer.Press | pointer.Move | pointer.Leave | pointer.Cancel,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		if pe.Kind == pointer.Leave || pe.Kind == pointer.Cancel {
			p.hasHoveredCell = false
			continue
		}
		px, py := int(pe.Position.X), int(pe.Position.Y)
		if px >= gridRect.Min.X && px < gridRect.Max.X && py >= gridRect.Min.Y && py < gridRect.Max.Y {
			col := (px - gridRect.Min.X) * arc.Cols / max(1, gridRect.Dx())
			// Row 0 at bottom, Rows-1 at top
			rowFromTop := (py - gridRect.Min.Y) * arc.Rows / max(1, gridRect.Dy())
			row := arc.Rows - 1 - rowFromTop
			if row >= 0 && row < arc.Rows && col >= 0 && col < arc.Cols {
				if pe.Kind == pointer.Move {
					p.hoveredCellRow = row
					p.hoveredCellCol = col
					p.hasHoveredCell = true
				} else if pe.Kind == pointer.Press {
					if _, exists := cellMap[[2]int{row, col}]; exists {
						p.selectedCellRow = row
						p.selectedCellCol = col
						p.hasSelectedCell = true
					}
				}
			}
		} else {
			p.hasHoveredCell = false
		}
	}

	totalSz := image.Pt(w, gridH)
	area := clip.Rect{Max: totalSz}.Push(gtx.Ops)
	event.Op(gtx.Ops, &p.heatmapTag)

	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: totalSz}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect(gridRect).Op())

	cellW := float64(gridRect.Dx()) / float64(arc.Cols)
	cellH := float64(gridRect.Dy()) / float64(arc.Rows)

	for r := 0; r < arc.Rows; r++ {
		for c := 0; c < arc.Cols; c++ {
			x0 := gridRect.Min.X + int(math.Round(float64(c)*cellW))
			x1 := gridRect.Min.X + int(math.Round(float64(c+1)*cellW))
			// Flip vertical so higher row (X/Y) sits at top-right
			dispR := arc.Rows - 1 - r
			y0 := gridRect.Min.Y + int(math.Round(float64(dispR)*cellH))
			y1 := gridRect.Min.Y + int(math.Round(float64(dispR+1)*cellH))
			box := image.Rect(x0, y0, max(x0+1, x1), max(y0+1, y1))

			if cell, ok := cellMap[[2]int{r, c}]; ok {
				t := (cell.Candidate.ScalarScore - minScore) / (maxScore - minScore)
				fillCol := machinedHeatmapColor(t, th.Dark)
				paint.FillShape(gtx.Ops, fillCol, clip.Rect(box).Op())
			}

			// 1px steel gridline
			drawBoxOutline(gtx.Ops, box, th.Pal.BorderSubtle)

			// Highlight hovered cell
			if p.hasHoveredCell && p.hoveredCellRow == r && p.hoveredCellCol == c {
				drawBoxOutline(gtx.Ops, box, th.Pal.TextPrimary)
			}
			// Highlight selected cell
			if p.hasSelectedCell && p.selectedCellRow == r && p.selectedCellCol == c {
				inner := image.Rect(box.Min.X+1, box.Min.Y+1, max(box.Min.X+2, box.Max.X-1), max(box.Min.Y+2, box.Max.Y-1))
				drawBoxOutline(gtx.Ops, box, th.Pal.AccentPrimary)
				drawBoxOutline(gtx.Ops, inner, th.Pal.AccentPrimary)
			}

			// Champion star marker (vector diamond + crosshair)
			if r == champRow && c == champCol {
				cx := float32(box.Min.X+box.Max.X) * 0.5
				cy := float32(box.Min.Y+box.Max.Y) * 0.5
				rad := float32(min(box.Dx(), box.Dy())) * 0.28
				if rad < 4 {
					rad = 4
				}
				var star clip.Path
				star.Begin(gtx.Ops)
				star.MoveTo(f32.Pt(cx, cy-rad))
				star.LineTo(f32.Pt(cx+rad*0.75, cy))
				star.LineTo(f32.Pt(cx, cy+rad))
				star.LineTo(f32.Pt(cx-rad*0.75, cy))
				star.Close()
				starCol := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
				paint.FillShape(gtx.Ops, starCol, clip.Outline{Path: star.End()}.Op())
			}
		}
	}

	drawBoxOutline(gtx.Ops, gridRect, th.Pal.BorderStrong)
	// Bottom axis label
	xAxisTxt := fmt.Sprintf("X: %s  |  Y: %s  (* = Champion)", arc.AxisXLabel, arc.AxisYLabel)
	drawOverlayText(gtx, th, xAxisTxt, gridRect.Min.X, gridRect.Max.Y+4, unit.Sp(12), th.Pal.TextSecondary)
	drawBoxOutline(gtx.Ops, image.Rect(0, 0, totalSz.X, totalSz.Y), th.Pal.BorderSubtle)
	area.Pop()

	return layout.Dimensions{Size: totalSz}
}

func (p *EvoStudioPanel) layoutSelectedNicheInspector(gtx layout.Context, th *theme.Theme, arc *evo.MAPElitesArchive) layout.Dimensions {
	cell := p.findSelectedCell(arc)
	if cell == nil {
		return layout.Dimensions{}
	}
	c := cell.Candidate
	verifyTag := "EXACT VERIFIED"
	verifyTone := components.ToneNominal
	if !cell.VerifiedExact {
		verifyTag = "SURROGATE"
		verifyTone = components.ToneCaution
	}

	rows := [][]components.TableCell{
		{{Text: "Archetype"}, {Text: cell.Archetype}},
		{{Text: "Archive Cell"}, {Text: fmt.Sprintf("Row %d, Col %d", cell.Row, cell.Col)}},
		{{Text: "Scalar Score"}, {Text: fmt.Sprintf("%.2f", c.ScalarScore)}},
		{{Text: "L/D Ratio"}, {Text: fmt.Sprintf("%.2f", c.Metrics["L_D"])}},
		{{Text: "Frontal RCS"}, {Text: fmt.Sprintf("%.1f dBsm", c.Metrics["frontal_rcs_dbsm"])}},
		{{Text: "Epistemic Sigma"}, {Text: fmt.Sprintf("%.3f", cell.UncertaintySigma)}},
	}

	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, "Selected Niche Inspector")
						lbl.TextSize = unit.Sp(12.5)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Badge(gtx, th, verifyTag, verifyTone)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.DataTable(gtx, th, []string{"Field", "Value"}, []float32{1.0, 1.1}, rows)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtxBtn := gtx
				gtxBtn.Constraints.Min.X = gtx.Constraints.Max.X
				return components.ActionButton(gtxBtn, th, &p.btnApplyNiche, "Apply Selected Niche", true, color.NRGBA{}, func() {
					_ = p.ctrl.ApplyEvoCandidate(cell.Candidate, cell.Archetype)
				})
			}),
		)
	})
}

func extractHallOfFame(res *evo.EvolutionResult, maxN int) []evo.Candidate {
	if res == nil {
		return nil
	}
	seen := make(map[string]bool)
	var all []evo.Candidate
	add := func(c evo.Candidate) {
		if c.ID == "" || seen[c.ID] {
			return
		}
		seen[c.ID] = true
		all = append(all, c)
	}
	add(res.Best)
	for _, c := range res.ParetoFront {
		add(c)
	}
	if res.MAPElites != nil {
		for _, cell := range res.MAPElites.Cells {
			add(cell.Candidate)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ScalarScore > all[j].ScalarScore })
	if len(all) > maxN {
		all = all[:maxN]
	}
	return all
}

func (p *EvoStudioPanel) layoutHallOfFame(gtx layout.Context, th *theme.Theme, top []evo.Candidate) layout.Dimensions {
	var rows []layout.FlexChild
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return p.fieldLabel(gtx, th, "Hall of Fame — Top-5 Designs")
	}))

	// Header
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(0.4, hofText(th, "#", true)),
				layout.Flexed(1.3, hofText(th, "Design ID", true)),
				layout.Flexed(0.8, hofText(th, "Score", true)),
				layout.Flexed(0.7, hofText(th, "L/D", true)),
				layout.Flexed(0.9, hofText(th, "RCS", true)),
				layout.Flexed(0.9, hofText(th, "Action", true)),
			)
		})
	}))

	for i, cand := range top {
		if i >= len(p.hofApplyClicks) {
			break
		}
		idx := i
		c := cand
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(0.4, hofText(th, fmt.Sprintf("#%d", idx+1), false)),
					layout.Flexed(1.3, hofText(th, c.ID, false)),
					layout.Flexed(0.8, hofText(th, fmt.Sprintf("%.2f", c.ScalarScore), false)),
					layout.Flexed(0.7, hofText(th, fmt.Sprintf("%.1f", c.Metrics["L_D"]), false)),
					layout.Flexed(0.9, hofText(th, fmt.Sprintf("%.1f", c.Metrics["frontal_rcs_dbsm"]), false)),
					layout.Flexed(0.9, func(gtx layout.Context) layout.Dimensions {
						return components.ActionButton(gtx, th, &p.hofApplyClicks[idx], "Apply", false, color.NRGBA{}, func() {
							_ = p.ctrl.ApplyEvoCandidate(c, fmt.Sprintf("Hall of Fame #%d", idx+1))
						})
					}),
				)
			})
			call := macro.Stop()
			if idx%2 == 1 {
				paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)}.Op())
			}
			call.Add(gtx.Ops)
			return dims
		}))
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func hofText(th *theme.Theme, text string, header bool) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, text)
		lbl.TextSize = unit.Sp(12)
		lbl.MaxLines = 1
		if header {
			lbl.Font.Weight = font.SemiBold
			lbl.Color = th.Pal.TextSecondary
		} else {
			lbl.Color = th.Pal.TextPrimary
		}
		return lbl.Layout(gtx)
	}
}

func (p *EvoStudioPanel) layoutParetoChart(gtx layout.Context, th *theme.Theme, res *evo.EvolutionResult) layout.Dimensions {
	var xs, ys []float64
	yLabel, yUnit := "Frontal RCS", "dBsm"
	useMass := false

	var cands []evo.Candidate
	if res.MAPElites != nil && len(res.MAPElites.Cells) > 0 {
		for _, cell := range res.MAPElites.Cells {
			cands = append(cands, cell.Candidate)
		}
	} else {
		cands = res.ParetoFront
	}

	for _, c := range cands {
		ld := c.Metrics["L_D"]
		rcsVal, hasRCS := c.Metrics["frontal_rcs_dbsm"]
		if !hasRCS {
			useMass = true
		}
		if useMass {
			xs = append(xs, ld)
			ys = append(ys, c.Metrics["wing_mass_kg"])
		} else {
			xs = append(xs, ld)
			ys = append(ys, rcsVal)
		}
	}
	if useMass {
		yLabel, yUnit = "Mass", "kg"
	}
	if len(xs) < 2 {
		xs = []float64{res.Baseline.Metrics["L_D"], res.Best.Metrics["L_D"]}
		ys = []float64{res.Baseline.Metrics["frontal_rcs_dbsm"], res.Best.Metrics["frontal_rcs_dbsm"]}
	}

	return charts.LayoutInteractive(gtx, th, &p.chartPareto, plot.PlotSpec{
		Kind:  plot.KindPareto,
		Title: fmt.Sprintf("Pareto Trade-Off (L/D vs %s)", yLabel),
		XAxis: plot.AxisSpec{Label: "L/D"},
		YAxis: plot.AxisSpec{Label: yLabel, Unit: yUnit},
		Series: []plot.SeriesData{
			{Name: "Designs", X: xs, Y: ys, Points: true},
		},
	})
}

func (p *EvoStudioPanel) layoutInverseDesigner(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	in := st.InverseInput
	minTW := st.InverseMinTW
	if minTW <= 0 {
		minTW = 0.95
	}
	cfgIdx := int(math.Round(in.ConfigTypeID))
	if cfgIdx < 0 || cfgIdx >= len(evoInverseConfigLabels) {
		cfgIdx = 1
	}

	components.SetSliderNorm(&p.slInvMach, in.CruiseMach, 0.25, 2.50)
	components.SetSliderNorm(&p.slInvRange, in.RangeKm, 300, 10000)
	components.SetSliderNorm(&p.slInvPayload, in.PayloadKg, 200, 20000)
	components.SetSliderNorm(&p.slInvMaxRCS, in.TargetFrontalRCSDBSM, -40, 15)
	components.SetSliderNorm(&p.slInvMinTW, minTW, 0.30, 1.50)
	components.SetSliderNorm(&p.slInvCeiling, in.ServiceCeilingKm, 5, 22)

	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				badge := "InverseDesigner-v1"
				tone := components.ToneAccent
				if st.InverseSource != "" {
					badge = st.InverseSource
					tone = components.ToneNominal
				}
				return p.layoutStepHeader(gtx, th, "AI", "Mission-to-Airframe Inverse Designer", badge, tone)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.fieldLabel(gtx, th, "Target Configuration Archetype")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControlFull(gtx, th, evoInverseConfigLabels, cfgIdx, p.invCfgClicks[:], func(idx int) {
					in.ConfigTypeID = float64(idx)
					p.ctrl.SetInverseDesignerInput(in, minTW)
				})
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				slMach := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Target Mach", fmt.Sprintf("M %.2f", in.CruiseMach), &p.slInvMach, 0.25, 2.50)
					if ch {
						in.CruiseMach = components.SliderValue(&p.slInvMach, 0.25, 2.50)
						p.ctrl.SetInverseDesignerInput(in, minTW)
					}
					return d
				}
				slRange := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Target Range", fmt.Sprintf("%.0f km", in.RangeKm), &p.slInvRange, 300, 10000)
					if ch {
						in.RangeKm = components.SliderValue(&p.slInvRange, 300, 10000)
						p.ctrl.SetInverseDesignerInput(in, minTW)
					}
					return d
				}
				slPayload := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Payload", fmt.Sprintf("%.0f kg", in.PayloadKg), &p.slInvPayload, 200, 20000)
					if ch {
						in.PayloadKg = components.SliderValue(&p.slInvPayload, 200, 20000)
						p.ctrl.SetInverseDesignerInput(in, minTW)
					}
					return d
				}
				slRCS := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Max Frontal RCS", fmt.Sprintf("%+.1f dBsm", in.TargetFrontalRCSDBSM), &p.slInvMaxRCS, -40, 15)
					if ch {
						in.TargetFrontalRCSDBSM = components.SliderValue(&p.slInvMaxRCS, -40, 15)
						p.ctrl.SetInverseDesignerInput(in, minTW)
					}
					return d
				}
				slTW := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Min T/W Ratio", fmt.Sprintf("%.2f", minTW), &p.slInvMinTW, 0.30, 1.50)
					if ch {
						minTW = components.SliderValue(&p.slInvMinTW, 0.30, 1.50)
						p.ctrl.SetInverseDesignerInput(in, minTW)
					}
					return d
				}
				slCeil := func(gtx layout.Context) layout.Dimensions {
					d, ch := components.SliderRow(gtx, th, "Service Ceiling", fmt.Sprintf("%.1f km", in.ServiceCeilingKm), &p.slInvCeiling, 5, 22)
					if ch {
						in.ServiceCeilingKm = components.SliderValue(&p.slInvCeiling, 5, 22)
						p.ctrl.SetInverseDesignerInput(in, minTW)
					}
					return d
				}

				if panelW >= 540 {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutTwoCol(gtx, slMach, slRange) }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutTwoCol(gtx, slPayload, slRCS) }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutTwoCol(gtx, slTW, slCeil) }),
					)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(slMach),
					layout.Rigid(slRange),
					layout.Rigid(slPayload),
					layout.Rigid(slRCS),
					layout.Rigid(slTW),
					layout.Rigid(slCeil),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtxS := gtx
				gtxS.Constraints.Min.X = gtx.Constraints.Max.X
				return components.ActionButton(gtxS, th, &p.btnSynthesize, "Synthesize Airframe", true, color.NRGBA{}, func() {
					p.ctrl.SynthesizeInverseAirframe(in, minTW)
				})
			}),
		}

		if st.InverseNote != "" {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutInlineBanner(gtx, th, st.InverseNote, components.ToneNominal)
				}),
			)
		}

		if st.InverseOutput != nil {
			out := *st.InverseOutput
			kpis := []components.KPI{
				{Label: "Length", Value: fmt.Sprintf("%.1f m", out.LengthM)},
				{Label: "Wingspan", Value: fmt.Sprintf("%.1f m", out.SpanM)},
				{Label: "Wing Area", Value: fmt.Sprintf("%.1f m²", out.SRefM2)},
				{Label: "LE Sweep", Value: fmt.Sprintf("%+.1f deg", out.LESweepDeg)},
				{Label: "Taper / t/c", Value: fmt.Sprintf("%.2f / %.1f%%", out.Taper, out.TCRoot*100)},
				{Label: "V-Tail Cant", Value: fmt.Sprintf("%.1f deg", out.VTailCantDeg)},
				{Label: "Total Thrust", Value: fmt.Sprintf("%.0f kN", out.ThrustTotalKN)},
				{Label: "BPR / CG", Value: fmt.Sprintf("%.2f / %.0f%%", out.BPR, out.CGPctMAC*100)},
			}
			cols := 4
			if panelW < 540 {
				cols = 2
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.KPIGrid(gtx, th, cols, kpis)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtxA := gtx
					gtxA.Constraints.Min.X = gtx.Constraints.Max.X
					return components.ActionButton(gtxA, th, &p.btnApplyInverse, "Apply Synthesized Airframe to 3D Model", true, color.NRGBA{}, func() {
						_ = p.ctrl.ApplyInverseAirframe(out)
					})
				}),
			)
		}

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
	case evo.PartFullAircraft:
		addPctRow("Lift-to-Drag (L/D)", b["L_D"], a["L_D"], "%.1f", true)
		addDiffRow("Frontal RCS", b["frontal_rcs_dbsm"], a["frontal_rcs_dbsm"], "%.1f dBsm", "%+.1f dB", false)
		addPctRow("Overall Score", res.Baseline.ScalarScore, res.Best.ScalarScore, "%.2f", true)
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
		addDiffRow("Tail Cant Angle", b["cant_deg"], a["cant_deg"], "%.1f deg", "%+.1f deg", true)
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
		XAxis: plot.AxisSpec{Label: "Loop / Gen"},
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

// machinedHeatmapColor maps normalized fitness t in [0..1] onto a muted industrial
// slate-steel -> teal -> machined-amber ramp (zero neon SaaS colors).
func machinedHeatmapColor(t float64, dark bool) color.NRGBA {
	if math.IsNaN(t) || t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	// 4-stop industrial Viridis/amber ramp
	type stop struct{ r, g, b float64 }
	stops := [4]stop{
		{0x28, 0x36, 0x4A}, // low: steel slate
		{0x2D, 0x62, 0x7A}, // mid-low: deep industrial teal
		{0x8E, 0x7B, 0x3E}, // mid-high: machined bronze
		{0xD6, 0xA4, 0x3A}, // high: machined CAD amber
	}
	if !dark {
		stops = [4]stop{
			{0xC8, 0xD3, 0xE0},
			{0x76, 0xA4, 0xB8},
			{0xC4, 0x9B, 0x45},
			{0xB8, 0x73, 0x14},
		}
	}
	pos := t * float64(len(stops)-1)
	i0 := int(math.Floor(pos))
	if i0 >= len(stops)-1 {
		s := stops[len(stops)-1]
		return color.NRGBA{R: uint8(s.r), G: uint8(s.g), B: uint8(s.b), A: 0xFF}
	}
	f := pos - float64(i0)
	a, b := stops[i0], stops[i0+1]
	return color.NRGBA{
		R: uint8(a.r + (b.r-a.r)*f),
		G: uint8(a.g + (b.g-a.g)*f),
		B: uint8(a.b + (b.b-a.b)*f),
		A: 0xFF,
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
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
