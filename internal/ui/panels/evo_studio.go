package panels

import (
	"fmt"
	"image"
	"time"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/topology"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type evoPartOption struct {
	kind     evo.PartKind
	title    string
	subtitle string
}

type evoObjectiveOption struct {
	preset evo.ObjectivePreset
	label  string
}

var evoColabGPUs = [4]evo.ColabGPU{
	colab.GPUT4,
	colab.GPUL4,
	colab.GPUA100,
	colab.GPUH100,
}

var evoColabGPULabels = []string{"T4", "L4", "A100", "H100"}

var evoArchiveBinPresets = [4]int{4, 6, 8, 10}

var evoArchiveBinLabels = []string{"4x4", "6x6", "8x8", "10x10"}

// EvoStudioPanel implements the Optimize workspace with full-aircraft & component
// evolution, Differentiable MAP-Elites QD heatmap, Named Archetypes, Hall of Fame,
// Pareto trade-off chart, inline telemetry, and Mission-to-Airframe Inverse Designer.
type EvoStudioPanel struct {
	ctrl *app.Controller

	// Top mode switcher: 0 = Evolution Optimizer, 1 = Inverse Airframe Designer
	activeTab int
	tabClicks [2]widget.Clickable

	// Setup controls
	partClicks         [6]widget.Clickable
	algoClicks         [2]widget.Clickable
	objClicks          [4]widget.Clickable
	archiveBinClicks   [4]widget.Clickable
	behaviorAxisClicks [3]widget.Clickable
	computeClicks      [2]widget.Clickable
	gpuClicks          [4]widget.Clickable
	btnSurrogate       widget.Clickable
	btnRandomSeed      widget.Clickable
	btnRun             widget.Clickable
	btnCancel          widget.Clickable

	// Machined sliders (single Evolution Loops control; zero duplicate steppers/presets)
	slGenerations widget.Float
	slPopSize     widget.Float
	slMutSigma    widget.Float
	slGradSteps   widget.Float
	slTargetMach  widget.Float
	slStaticMarg  widget.Float
	slMaxRCS      widget.Float

	// Results & MAP-Elites interactive state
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
	invCfgClicks       [4]widget.Clickable
	slInvMach          widget.Float
	slInvRange         widget.Float
	slInvPayload       widget.Float
	slInvMaxRCS        widget.Float
	slInvMinTW         widget.Float
	slInvCeiling       widget.Float
	btnSynthesize      widget.Clickable
	btnApplyInverse    widget.Clickable
	btnActivateLicense widget.Clickable

	// Resizable workspace splitters
	setupSplitRatio   float64
	setupSplit        components.DragSplitter
	archiveSplitRatio float64
	archiveSplit      components.DragSplitter

	list      widget.List
	leftList  widget.List
	rightList widget.List

	cachedSimpPtr *topology.SIMPResult
	cachedSimpW   int
	cachedSimpOp  paint.ImageOp
	chartConv     charts.State
	chartPareto   charts.State

	// Constraint-aware optimization studio (#132)
	constraints        *ConstraintStudioState
	constraintModelRev model.RevisionID
	constraintPart     evo.PartKind
}

func (p *EvoStudioPanel) ensureConstraints(st app.LiveEvoSnapshot) *ConstraintStudioState {
	var m *model.AircraftModel
	var rev model.RevisionID
	if p.ctrl != nil && p.ctrl.Store != nil {
		m = p.ctrl.Store.Snapshot()
		if m != nil {
			rev = m.Revision
		}
	}
	cfg := evo.EvolutionConfig{
		Part:       st.Part,
		FlightMach: st.TargetMach,
	}
	if p.constraints == nil {
		p.constraints = NewConstraintStudioState(m, cfg)
		p.constraintModelRev = rev
		p.constraintPart = st.Part
		return p.constraints
	}
	if rev != p.constraintModelRev || st.Part != p.constraintPart {
		p.constraints.SyncModel(m, cfg)
		p.constraintModelRev = rev
		p.constraintPart = st.Part
	}
	return p.constraints
}

// Constraints returns the live ConstraintStudioState mounted in EvoStudioPanel (#132).
func (p *EvoStudioPanel) Constraints() *ConstraintStudioState {
	var st app.LiveEvoSnapshot
	if p.ctrl != nil {
		st = p.ctrl.EvoSnapshot()
	}
	return p.ensureConstraints(st)
}

// BuildConstrainedConfig merges the mounted ConstraintStudioState locks, bounds,
// TargetWingID, and subsonic airfoil preservation into base.
func (p *EvoStudioPanel) BuildConstrainedConfig(base evo.EvolutionConfig) evo.EvolutionConfig {
	return p.Constraints().BuildConfig(base)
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

// SetSetupSplitRatio sets the preferred left setup pane ratio in [0.28, 0.62].
func (p *EvoStudioPanel) SetSetupSplitRatio(r float64) {
	p.setupSplitRatio = clampF64(r, 0.28, 0.62)
}

// ClampSetupSplitWidth computes the clamped left setup pane pixel width so neither
// the setup controls nor the results pane collapses or clips.
func (p *EvoStudioPanel) ClampSetupSplitWidth(availPx int, pxPerDp float32) int {
	if pxPerDp <= 0 {
		pxPerDp = 1
	}
	if p.setupSplitRatio <= 0 {
		p.setupSplitRatio = 0.42
	}
	minLeft := int(300 * pxPerDp)
	minRight := int(360 * pxPerDp)
	maxLeft := availPx - minRight
	if maxLeft < minLeft {
		maxLeft = minLeft
	}
	lo := max(minLeft, int(float64(availPx)*0.28))
	hi := min(maxLeft, int(float64(availPx)*0.62))
	if hi < lo {
		hi = lo
	}
	w := clampInt(int(float64(availPx)*p.setupSplitRatio), lo, hi)
	if availPx > 0 {
		p.setupSplitRatio = clampF64(float64(w)/float64(availPx), 0.28, 0.62)
	}
	return max(1, w)
}

// SetArchiveSplitRatio sets the preferred MAP-Elites heatmap vs inspector split ratio.
func (p *EvoStudioPanel) SetArchiveSplitRatio(r float64) {
	p.archiveSplitRatio = clampF64(r, 0.38, 0.72)
}

// ClampArchiveSplitWidth computes the clamped MAP-Elites heatmap width in pixels.
func (p *EvoStudioPanel) ClampArchiveSplitWidth(availPx int, pxPerDp float32) int {
	if pxPerDp <= 0 {
		pxPerDp = 1
	}
	if p.archiveSplitRatio <= 0 {
		p.archiveSplitRatio = 0.57
	}
	minPane := int(220 * pxPerDp)
	lo := max(minPane, int(float64(availPx)*0.38))
	hi := min(availPx-minPane, int(float64(availPx)*0.72))
	if hi < lo {
		hi = lo
	}
	w := clampInt(int(float64(availPx)*p.archiveSplitRatio), lo, hi)
	if availPx > 0 {
		p.archiveSplitRatio = clampF64(float64(w)/float64(availPx), 0.38, 0.72)
	}
	return max(1, w)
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

	pxPerDp := max(gtx.Metric.PxPerDp, 1)
	panelW := float32(gtx.Constraints.Max.X) / pxPerDp

	evoChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutStudioHeader(gtx, th)
		}),
	}
	if !evalgate.Allows(evalgate.FeatureOptimize) {
		evoChildren = append(evoChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutLicenseNoticeStrip(
				gtx, th,
				"Free Evaluation: Evolution Optimizer, Mission Inverse Designer, and sweeps require an offline .nplic license.",
				&p.btnActivateLicense,
				func() { p.ctrl.RequestLicenseModal() },
			)
		}))
	}
	evoChildren = append(evoChildren,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if p.activeTab == 1 {
				p.list.Axis = layout.Vertical
				return p.list.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
					return p.layoutInverseDesigner(gtx, th, st, panelW)
				})
			}
			cs := p.ensureConstraints(st)

			// Wide layout: resizable 2-pane CAD split (Setup | Draggable Splitter | Results & Archive).
			if panelW >= 820 {
				splitW := max(6, gtx.Dp(unit.Dp(6)))
				availPx := max(2, gtx.Constraints.Max.X-splitW)
				leftW := p.ClampSetupSplitWidth(availPx, pxPerDp)
				rightW := max(1, availPx-leftW)
				leftDp := float32(leftW) / pxPerDp
				rightDp := float32(rightW) / pxPerDp

				leftSections := []layout.Widget{
					func(gtx layout.Context) layout.Dimensions {
						return p.layoutTargetSection(gtx, th, st, leftDp)
					},
					func(gtx layout.Context) layout.Dimensions {
						return p.layoutSolverSection(gtx, th, st, leftDp)
					},
					func(gtx layout.Context) layout.Dimensions {
						return cs.Layout(gtx, th)
					},
				}
				rightSections := []layout.Widget{
					func(gtx layout.Context) layout.Dimensions {
						return p.layoutLiveTelemetryBar(gtx, th, st)
					},
					func(gtx layout.Context) layout.Dimensions {
						return p.layoutResultsSection(gtx, th, st, rightDp)
					},
				}

				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						cgtx := gtx
						cgtx.Constraints.Min = image.Pt(leftW, gtx.Constraints.Max.Y)
						cgtx.Constraints.Max = image.Pt(leftW, gtx.Constraints.Max.Y)
						p.leftList.Axis = layout.Vertical
						return p.leftList.Layout(cgtx, len(leftSections), func(gtx layout.Context, i int) layout.Dimensions {
							bottom := unit.Dp(8)
							if i == len(leftSections)-1 {
								bottom = unit.Dp(16)
							}
							top := unit.Dp(0)
							if i == 0 {
								top = unit.Dp(8)
							}
							return layout.Inset{Top: top, Bottom: bottom, Left: unit.Dp(12), Right: unit.Dp(10)}.Layout(gtx, leftSections[i])
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						var dx int
						dims := p.setupSplit.LayoutVertical(gtx, th, &dx)
						if dx != 0 && availPx > 0 {
							p.setupSplitRatio = clampF64(p.setupSplitRatio+float64(dx)/float64(availPx), 0.28, 0.62)
							p.ClampSetupSplitWidth(availPx, pxPerDp)
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
						return dims
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						p.rightList.Axis = layout.Vertical
						return p.rightList.Layout(gtx, len(rightSections), func(gtx layout.Context, i int) layout.Dimensions {
							bottom := unit.Dp(0)
							if i == len(rightSections)-1 {
								bottom = unit.Dp(16)
							}
							return layout.Inset{Bottom: bottom}.Layout(gtx, rightSections[i])
						})
					}),
				)
			}

			// Narrow layout: single vertical scrollable column.
			sections := []layout.Widget{
				func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return p.layoutTargetSection(gtx, th, st, panelW)
					})
				},
				func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return p.layoutSolverSection(gtx, th, st, panelW)
					})
				},
				func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return cs.Layout(gtx, th)
					})
				},
				func(gtx layout.Context) layout.Dimensions {
					return p.layoutLiveTelemetryBar(gtx, th, st)
				},
				func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return p.layoutResultsSection(gtx, th, st, panelW)
					})
				},
			}
			p.list.Axis = layout.Vertical
			return p.list.Layout(gtx, len(sections), func(gtx layout.Context, i int) layout.Dimensions {
				return sections[i](gtx)
			})
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, evoChildren...)
}

func (p *EvoStudioPanel) layoutStudioHeader(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return flatToolbar(gtx, th, 32,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return components.SegmentedControl(gtx, th, []string{"Evolution Optimizer", "Mission Inverse Designer"}, p.activeTab, p.tabClicks[:], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(24)}, func(idx int) {
				p.activeTab = idx
			})
		}),
	)
}

func (p *EvoStudioPanel) layoutTargetSection(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	activeIdx := 0
	for i, opt := range evoPartOptions {
		if st.Part == opt.kind {
			activeIdx = i
			break
		}
	}

	return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Target Component (%s)", partDisplayName(st.Part)), true, nil)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				twoCol := panelW >= 540
				if !twoCol {
					return (&layout.List{Axis: layout.Vertical}).Layout(gtx, len(evoPartOptions), func(gtx layout.Context, idx int) layout.Dimensions {
						return p.layoutPartRow(gtx, th, idx, activeIdx == idx, st.Running)
					})
				}

				pairCount := (len(evoPartOptions) + 1) / 2
				return (&layout.List{Axis: layout.Vertical}).Layout(gtx, pairCount, func(gtx layout.Context, row int) layout.Dimensions {
					leftIdx := row * 2
					rightIdx := leftIdx + 1
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return p.layoutPartRow(gtx, th, leftIdx, activeIdx == leftIdx, st.Running)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if rightIdx >= len(evoPartOptions) {
								return layout.Dimensions{}
							}
							return p.layoutPartRow(gtx, th, rightIdx, activeIdx == rightIdx, st.Running)
						}),
					)
				})
			}),
		)
	})
}

func (p *EvoStudioPanel) layoutPartRow(gtx layout.Context, th *theme.Theme, idx int, selected, disabled bool) layout.Dimensions {
	opt := evoPartOptions[idx]
	clk := &p.partClicks[idx]
	for clk.Clicked(gtx) {
		if !disabled {
			p.ctrl.SetEvoPart(opt.kind)
		}
	}

	return components.SelectableListRow(gtx, th, clk, components.SelectableListRowOpts{
		Selected: selected,
		HeightDp: unit.Dp(42),
		PadH:     unit.Dp(8),
		Disabled: disabled,
	}, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := panelLabel(th, opt.title)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					sub := panelLabel(th, opt.subtitle)
					sub.TextSize = unit.Sp(12)
					sub.MaxLines = 1
					sub.Color = th.Pal.TextSecondary
					return sub.Layout(gtx)
				}),
			)
		})
	})
}
