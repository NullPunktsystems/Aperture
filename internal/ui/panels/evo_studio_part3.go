package panels

import (
	"fmt"
	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
	"sort"
)

func (p *EvoStudioPanel) layoutResultsSection(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	title := "Results & MAP-Elites Archive"
	if st.Running {
		title = "Results & MAP-Elites Archive (Running)"
	} else if st.AppliedNote != "" {
		title = "Results & MAP-Elites Archive (Applied)"
	} else if st.Result != nil {
		title = "Results & MAP-Elites Archive (Ready)"
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, title, true, nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				var children []layout.FlexChild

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
							lbl := panelLabel(th, "Evaluating candidate designs in the background; the 3D viewport stays interactive.")
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				}

				if st.Result == nil {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, "Configure target, loops, and constraints, then click Run to build the MAP-Elites archive and compare Before vs After performance.")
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

				// 6. Convergence + Pareto Trade-off Charts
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
							return p.layoutInlineBanner(gtx, th, st.AppliedNote, components.ToneNeutral)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					)
				}
				if st.ExportNote != "" {
					children = append(children,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return p.layoutInlineBanner(gtx, th, st.ExportNote, components.ToneNeutral)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					)
				}

				// 7. Action Row: Apply Best | Revert | Export JSON | Reset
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
		}),
	)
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
	addItem(evoArchetypeSecondLabel, bestStealth)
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
			if panelW >= 620 {
				pxPerDp := max(gtx.Metric.PxPerDp, 1)
				splitW := max(6, gtx.Dp(unit.Dp(6)))
				availPx := max(2, gtx.Constraints.Max.X-splitW)
				leftW := p.ClampArchiveSplitWidth(availPx, pxPerDp)
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						cgtx := gtx
						cgtx.Constraints.Min.X = leftW
						cgtx.Constraints.Max.X = leftW
						return gridWidget(cgtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						cgtx := gtx
						cgtx.Constraints.Max.Y = gtx.Dp(unit.Dp(260))
						var dx int
						dims := p.archiveSplit.LayoutVertical(cgtx, th, &dx)
						if dx != 0 && availPx > 0 {
							p.archiveSplitRatio = clampF64(p.archiveSplitRatio+float64(dx)/float64(availPx), 0.38, 0.72)
							p.ClampArchiveSplitWidth(availPx, pxPerDp)
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
						return dims
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, inspectorWidget)
					}),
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
				starCol := th.Pal.TextPrimary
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
	verifyTone := components.ToneNeutral
	if !cell.VerifiedExact {
		verifyTag = "SURROGATE"
		verifyTone = components.ToneCaution
	}

	rows := [][]components.TableCell{
		{{Text: "Archetype"}, {Text: cell.Archetype}},
		{{Text: "Archive Cell"}, {Text: fmt.Sprintf("Row %d, Col %d", cell.Row, cell.Col)}},
		{{Text: "Scalar Score"}, {Text: fmt.Sprintf("%.2f", c.ScalarScore)}},
		{{Text: "L/D Ratio"}, {Text: fmt.Sprintf("%.2f", c.Metrics["L_D"])}},
	}
	rows = appendEvoNicheObservablesRow(rows, c)
	rows = append(rows, []components.TableCell{{Text: "Epistemic Sigma"}, {Text: fmt.Sprintf("%.3f", cell.UncertaintySigma)}})

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := panelLabel(th, "Selected Niche Inspector")
					lbl.TextSize = unit.Sp(12)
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
			return components.ActionButton(gtxBtn, th, &p.btnApplyNiche, "Apply Selected Niche", false, color.NRGBA{}, func() {
				_ = p.ctrl.ApplyEvoCandidate(cell.Candidate, cell.Archetype)
			})
		}),
	)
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
		return p.fieldLabel(gtx, th, "Hall of Fame - Top-5 Designs")
	}))

	// Header
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(0.4, hofText(th, "#", true)),
				layout.Flexed(1.3, hofText(th, "Design ID", true)),
				layout.Flexed(0.8, hofText(th, "Score", true)),
				layout.Flexed(0.7, hofText(th, "L/D", true)),
				layout.Flexed(0.9, hofText(th, evoHOFMetricHeader, true)),
				layout.Flexed(0.9, hofText(th, "Action", true)),
			)
		})
	}))

	rowCount := min(len(top), len(p.hofApplyClicks))
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return (&layout.List{Axis: layout.Vertical}).Layout(gtx, rowCount, func(gtx layout.Context, idx int) layout.Dimensions {
			c := top[idx]
			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(0.4, hofText(th, fmt.Sprintf("#%d", idx+1), false)),
					layout.Flexed(1.3, hofText(th, c.ID, false)),
					layout.Flexed(0.8, hofText(th, fmt.Sprintf("%.2f", c.ScalarScore), false)),
					layout.Flexed(0.7, hofText(th, fmt.Sprintf("%.1f", c.Metrics["L_D"]), false)),
					layout.Flexed(0.9, hofText(th, evoHOFMetricValue(c), false)),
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
		})
	}))

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func hofText(th *theme.Theme, text string, header bool) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		lbl := panelLabel(th, text)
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
	yLabel, yUnit, yMetricKey := evoParetoDefaultYAxis()
	useMass := yMetricKey == "wing_mass_kg"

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
		if !useMass {
			if _, hasMetric := c.Metrics[yMetricKey]; !hasMetric {
				useMass = true
			}
		}
		if useMass {
			xs = append(xs, ld)
			ys = append(ys, c.Metrics["wing_mass_kg"])
		} else {
			xs = append(xs, ld)
			ys = append(ys, c.Metrics[yMetricKey])
		}
	}
	if useMass {
		yLabel, yUnit = "Mass", "kg"
	}
	if len(xs) < 2 {
		xs = []float64{res.Baseline.Metrics["L_D"], res.Best.Metrics["L_D"]}
		if useMass {
			ys = []float64{res.Baseline.Metrics["wing_mass_kg"], res.Best.Metrics["wing_mass_kg"]}
		} else {
			ys = []float64{res.Baseline.Metrics[yMetricKey], res.Best.Metrics[yMetricKey]}
		}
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
