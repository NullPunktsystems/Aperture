package panels

import (
	"fmt"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/evo/topology"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"time"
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
	heatmapTag      int
	heatmapRect     image.Rectangle
	selectedCellRow int
	selectedCellCol int
	hasSelectedCell bool
	hoveredCellRow  int
	hoveredCellCol  int
	hasHoveredCell  bool
	btnApplyNiche   widget.Clickable
	archetypeClicks [8]widget.Clickable
	hofApplyClicks  [5]widget.Clickable
	btnApply        widget.Clickable
	btnRevert       widget.Clickable
	btnExportJSON   widget.Clickable
	btnReset        widget.Clickable

	// Inverse Airframe Designer controls
	invCfgClicks    [4]widget.Clickable
	slInvMach       widget.Float
	slInvRange      widget.Float
	slInvPayload    widget.Float
	slInvMaxRCS     widget.Float
	slInvMinTW      widget.Float
	slInvCeiling    widget.Float
	btnSynthesize   widget.Clickable
	btnApplyInverse widget.Clickable

	list widget.List

	cachedSimpPtr *topology.SIMPResult
	cachedSimpW   int
	cachedSimpOp  paint.ImageOp
	chartConv     charts.State
	chartPareto   charts.State
}

func (p *EvoStudioPanel) ID() dock.PanelID { return "evo_studio" }

func (p *EvoStudioPanel) Title() string { return "Optimize" }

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
			bot := unit.Dp(4)
			if isLast {
				bot = 0
			}
			return layout.Inset{Bottom: bot}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return (&layout.List{Axis: layout.Horizontal, Alignment: layout.Middle}).Layout(gtx, len(slice), func(gtx layout.Context, j int) layout.Dimensions {
					modelSt := slice[j]
					rightPad := unit.Dp(4)
					if j == len(slice)-1 {
						rightPad = 0
					}
					tone := components.ToneNeutral
					tag := shortName(modelSt.ID) + ": Physics"
					if modelSt.Loaded {
						if modelSt.ValR2 > 0 {
							tag = fmt.Sprintf("%s R2=%.2f", shortName(modelSt.ID), modelSt.ValR2)
						} else {
							tag = shortName(modelSt.ID) + ": Ready"
						}
					}
					return layout.Inset{Right: rightPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.Badge(gtx, th, tag, tone)
					})
				})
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
					return (&layout.List{Axis: layout.Vertical}).Layout(gtx, len(evoPartOptions), func(gtx layout.Context, idx int) layout.Dimensions {
						bottom := unit.Dp(6)
						if idx == len(evoPartOptions)-1 {
							bottom = 0
						}
						return layout.Inset{Bottom: bottom}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return p.layoutPartCard(gtx, th, idx, activeIdx == idx, st.Running)
						})
					})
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
		dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						sz := gtx.Dp(unit.Dp(12))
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
							lbl.TextSize = unit.Sp(11.5)
							lbl.Font.Weight = font.SemiBold
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextPrimary
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							sub := material.Body2(th.Mat, opt.subtitle)
							sub.TextSize = unit.Sp(11.5)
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
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		if selected && rect.Dy() > 2 {
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(1, 1), Max: image.Pt(3, rect.Max.Y-1)}.Op())
		}
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: borderW}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	})
}
