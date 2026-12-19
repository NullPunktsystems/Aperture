package panels

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// MissionBuilderState holds retained Gio widget state for the interactive
// multi-segment mission editor tab inside MissionPanel.
type MissionBuilderState struct {
	segments     []mission.MissionSegment
	selected     int
	addClk       widget.Clickable
	delClk       widget.Clickable
	upClk        widget.Clickable
	downClk      widget.Clickable
	resetClk     widget.Clickable
	rowClicks    []widget.Clickable
	typeEnum     components.PropEnumState
	slAlt        widget.Float
	slEndAlt     widget.Float
	slSpeed      widget.Float
	slRangeKm    widget.Float
	slDurMin     widget.Float
	slClimbRate  widget.Float
	slHeadwind   widget.Float
	slDropKg     widget.Float
	tableList    widget.List
	chartProfile charts.State
}

var missionSegTypeLabels = []string{
	string(mission.SegTaxi),
	string(mission.SegTakeoff),
	string(mission.SegClimb),
	string(mission.SegCruise),
	string(mission.SegLoiter),
	string(mission.SegPayloadDrop),
	string(mission.SegDescent),
	string(mission.SegLanding),
	string(mission.SegReserve),
}

// SetSegments replaces the active multi-segment mission profile and schedules
// an asynchronous time-marching recompute.
func (p *MissionPanel) SetSegments(segs []mission.MissionSegment) {
	if p == nil {
		return
	}
	p.ensureInit()
	p.mu.Lock()
	cp := make([]mission.MissionSegment, len(segs))
	copy(cp, segs)
	p.builder.segments = cp
	if p.builder.selected >= len(cp) {
		p.builder.selected = max(0, len(cp)-1)
	}
	p.mu.Unlock()
	p.TriggerRecompute()
}

// Segments returns a snapshot copy of the current multi-segment mission legs.
func (p *MissionPanel) Segments() []mission.MissionSegment {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	cp := make([]mission.MissionSegment, len(p.builder.segments))
	copy(cp, p.builder.segments)
	return cp
}

func (p *MissionPanel) layoutSegmentsTab(gtx layout.Context, th *theme.Theme, snap MissionPanelSnapshot) layout.Dimensions {
	p.mu.RLock()
	mode := p.propMode
	cruiseAlt := p.cruiseAltM
	cruiseMach := p.cruiseMach
	segs := make([]mission.MissionSegment, len(p.builder.segments))
	copy(segs, p.builder.segments)
	sel := p.builder.selected
	p.mu.RUnlock()

	if sel >= len(segs) {
		sel = max(0, len(segs)-1)
	}
	for len(p.builder.rowClicks) < len(segs) {
		p.builder.rowClicks = append(p.builder.rowClicks, widget.Clickable{})
	}

	left := func(gtx layout.Context) layout.Dimensions {
		rows := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Mission Segments (%d)", len(segs)), true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				return flatToolbar(gtx, th, 26,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.builder.addClk, "+ Leg", false, func() {
								p.mu.Lock()
								spd := 16.0
								if p.propMode != mission.PropElectric {
									spd = math.Max(30.0, p.cruiseMach*320.0)
								}
								p.builder.segments = append(p.builder.segments, mission.MissionSegment{
									Name:    fmt.Sprintf("Cruise %d", len(p.builder.segments)+1),
									Type:    mission.SegCruise,
									AltM:    p.cruiseAltM,
									EndAltM: p.cruiseAltM,
									SpeedMS: spd,
									RangeM:  5000.0,
									PLA:     0.75,
								})
								p.builder.selected = len(p.builder.segments) - 1
								p.mu.Unlock()
								p.TriggerRecompute()
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.builder.upClk, "Up", false, func() {
								p.mu.Lock()
								if p.builder.selected > 0 && p.builder.selected < len(p.builder.segments) {
									i := p.builder.selected
									p.builder.segments[i-1], p.builder.segments[i] = p.builder.segments[i], p.builder.segments[i-1]
									p.builder.selected--
								}
								p.mu.Unlock()
								p.TriggerRecompute()
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.builder.downClk, "Dn", false, func() {
								p.mu.Lock()
								if p.builder.selected >= 0 && p.builder.selected+1 < len(p.builder.segments) {
									i := p.builder.selected
									p.builder.segments[i+1], p.builder.segments[i] = p.builder.segments[i], p.builder.segments[i+1]
									p.builder.selected++
								}
								p.mu.Unlock()
								p.TriggerRecompute()
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.builder.delClk, "Del", false, func() {
								p.mu.Lock()
								if len(p.builder.segments) > 1 && p.builder.selected >= 0 && p.builder.selected < len(p.builder.segments) {
									i := p.builder.selected
									p.builder.segments = append(p.builder.segments[:i], p.builder.segments[i+1:]...)
									if p.builder.selected >= len(p.builder.segments) {
										p.builder.selected = len(p.builder.segments) - 1
									}
								}
								p.mu.Unlock()
								p.TriggerRecompute()
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.builder.resetClk, "Reset", false, func() {
							p.mu.Lock()
							spd := cruiseMach * 320.0
							if mode == mission.PropElectric {
								spd = math.Min(math.Max(spd, 12.0), 28.0)
							}
							p.builder.segments = mission.DefaultMissionSegments(mode, cruiseAlt, spd)
							p.builder.selected = 0
							p.mu.Unlock()
							p.TriggerRecompute()
						})
					}),
				)
			},
		}

		for i, seg := range segs {
			idx := i
			st := mission.ResolveSegmentType(seg)
			detail := fmt.Sprintf("%s | %.0fm", string(st), seg.AltM)
			if st == mission.SegClimb || st == mission.SegDescent {
				detail = fmt.Sprintf("%s | %.0f->%.0fm", string(st), seg.AltM, seg.EndAltM)
			} else if st == mission.SegPayloadDrop {
				detail = fmt.Sprintf("drop %.2f kg", seg.PayloadDropKg)
			}
			label := fmt.Sprintf("[%d] %s", idx+1, seg.Name)
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				if p.builder.rowClicks[idx].Clicked(gtx) {
					p.mu.Lock()
					p.builder.selected = idx
					p.mu.Unlock()
				}
				return components.SelectableTextRow(gtx, th, &p.builder.rowClicks[idx], label, detail, idx == sel)
			})
		}

		if sel >= 0 && sel < len(segs) {
			cur := segs[sel]
			st := mission.ResolveSegmentType(cur)
			maxAlt := 18000.0
			maxSpd := 300.0
			maxRngKm := 1500.0
			maxDrop := 500.0
			if mode == mission.PropElectric {
				maxAlt = 2500.0
				maxSpd = 60.0
				maxRngKm = 100.0
				maxDrop = 10.0
			}
			components.SetSliderNorm(&p.builder.slAlt, cur.AltM, 0, maxAlt)
			components.SetSliderNorm(&p.builder.slEndAlt, cur.EndAltM, 0, maxAlt)
			components.SetSliderNorm(&p.builder.slSpeed, cur.SpeedMS, 5.0, maxSpd)
			components.SetSliderNorm(&p.builder.slRangeKm, cur.RangeM/1000.0, 0, maxRngKm)
			components.SetSliderNorm(&p.builder.slDurMin, cur.DurationS/60.0, 0, 120.0)
			components.SetSliderNorm(&p.builder.slClimbRate, cur.ClimbRateMS, -15.0, 25.0)
			components.SetSliderNorm(&p.builder.slHeadwind, cur.HeadwindMPS, -25.0, 25.0)
			components.SetSliderNorm(&p.builder.slDropKg, cur.PayloadDropKg, 0, maxDrop)

			mutateSeg := func(fn func(*mission.MissionSegment)) {
				p.mu.Lock()
				if sel >= 0 && sel < len(p.builder.segments) {
					fn(&p.builder.segments[sel])
				}
				p.mu.Unlock()
				p.TriggerRecompute()
			}

			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, "Selected Leg Parameters", true, nil)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowEnum(gtx, th, &p.builder.typeEnum, "Type", string(st), missionSegTypeLabels, false, func(chosen string) {
						mutateSeg(func(s *mission.MissionSegment) {
							s.Type = mission.SegmentType(chosen)
							s.Name = chosen
						})
					})
				},
				func(gtx layout.Context) layout.Dimensions {
					d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Start Alt", fmt.Sprintf("%.0f m", cur.AltM), &p.builder.slAlt, cur.AltM, 0, maxAlt)
					if ev.Changed || ev.DragEnd {
						mutateSeg(func(s *mission.MissionSegment) { s.AltM = ev.Value })
					}
					return d
				},
			)
			if st == mission.SegClimb || st == mission.SegDescent || st == mission.SegTakeoff {
				rows = append(rows,
					func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "End Alt", fmt.Sprintf("%.0f m", cur.EndAltM), &p.builder.slEndAlt, cur.EndAltM, 0, maxAlt)
						if ev.Changed || ev.DragEnd {
							mutateSeg(func(s *mission.MissionSegment) { s.EndAltM = ev.Value })
						}
						return d
					},
					func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "ROC/ROD", fmt.Sprintf("%+.1f m/s", cur.ClimbRateMS), &p.builder.slClimbRate, cur.ClimbRateMS, -15.0, 25.0)
						if ev.Changed || ev.DragEnd {
							mutateSeg(func(s *mission.MissionSegment) { s.ClimbRateMS = ev.Value })
						}
						return d
					},
				)
			}
			if st == mission.SegPayloadDrop {
				rows = append(rows, func(gtx layout.Context) layout.Dimensions {
					d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Drop Mass", fmt.Sprintf("%.2f kg", cur.PayloadDropKg), &p.builder.slDropKg, cur.PayloadDropKg, 0, maxDrop)
					if ev.Changed || ev.DragEnd {
						mutateSeg(func(s *mission.MissionSegment) { s.PayloadDropKg = ev.Value })
					}
					return d
				})
			} else {
				rows = append(rows,
					func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "TAS", fmt.Sprintf("%.1f m/s", cur.SpeedMS), &p.builder.slSpeed, cur.SpeedMS, 5.0, maxSpd)
						if ev.Changed || ev.DragEnd {
							mutateSeg(func(s *mission.MissionSegment) { s.SpeedMS = ev.Value; s.Mach = 0 })
						}
						return d
					},
					func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Range", fmt.Sprintf("%.1f km", cur.RangeM/1000.0), &p.builder.slRangeKm, cur.RangeM/1000.0, 0, maxRngKm)
						if ev.Changed || ev.DragEnd {
							mutateSeg(func(s *mission.MissionSegment) { s.RangeM = ev.Value * 1000.0; s.DurationS = 0 })
						}
						return d
					},
					func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Duration", fmt.Sprintf("%.1f min", cur.DurationS/60.0), &p.builder.slDurMin, cur.DurationS/60.0, 0, 120.0)
						if ev.Changed || ev.DragEnd {
							mutateSeg(func(s *mission.MissionSegment) { s.DurationS = ev.Value * 60.0; s.RangeM = 0 })
						}
						return d
					},
					func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Headwind", fmt.Sprintf("%+.1f m/s", cur.HeadwindMPS), &p.builder.slHeadwind, cur.HeadwindMPS, -25.0, 25.0)
						if ev.Changed || ev.DragEnd {
							mutateSeg(func(s *mission.MissionSegment) { s.HeadwindMPS = ev.Value })
						}
						return d
					},
				)
			}
		}

		p.ctrlList.Axis = layout.Vertical
		return p.ctrlList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	right := func(gtx layout.Context) layout.Dimensions {
		if !snap.TimeMarchValid {
			return textLinesPanel(gtx, th, []string{"Computing multi-segment mission..."})
		}
		tm := snap.TimeMarch
		var tMin, altM []float64
		curT := 0.0
		if len(tm.Segments) > 0 {
			tMin = append(tMin, 0)
			altM = append(altM, tm.Segments[0].StartAltM)
		}
		for _, sr := range tm.Segments {
			curT += sr.DurationS / 60.0
			tMin = append(tMin, curT)
			altM = append(altM, sr.EndAltM)
		}

		tblRows := make([][]components.TableCell, 0, len(tm.Segments))
		for _, sr := range tm.Segments {
			statusTxt := "OK"
			tone := components.ToneNeutral
			if sr.Infeasible {
				statusTxt = "FAIL"
				tone = components.ToneCritical
			}
			energyTxt := fmt.Sprintf("%.2f kg", sr.FuelBurnedKg)
			if tm.Mode == mission.PropElectric {
				energyTxt = fmt.Sprintf("%.1f Wh (%.0f%%)", sr.ElecEnergyUsedWh, sr.EndSoC*100.0)
			}
			tblRows = append(tblRows, []components.TableCell{
				{Text: sr.Name},
				{Text: fmt.Sprintf("%.0f->%.0f m", sr.StartAltM, sr.EndAltM)},
				{Text: fmt.Sprintf("%.1f / %.1f", sr.MeanTASMS, sr.MeanGSMS)},
				{Text: fmt.Sprintf("%.1f min", sr.DurationS/60.0)},
				{Text: fmt.Sprintf("%.2f kg", sr.EndMassKg)},
				{Text: energyTxt},
				{Text: statusTxt, Tone: tone},
			})
		}

		summaryLine := fmt.Sprintf("Total %.1f km | %.1f min | Mass %.2f->%.2f kg",
			tm.TotalRangeM/1000.0, tm.TotalTimeS/60.0, tm.InitialMassKg, tm.FinalMassKg)
		if tm.Mode == mission.PropElectric {
			summaryLine += fmt.Sprintf(" | Energy %.1f Wh | SoC %.0f%%->%.0f%%", tm.TotalElecEnergyWh, tm.InitialSoC*100, tm.FinalSoC*100)
		} else {
			summaryLine += fmt.Sprintf(" | Fuel %.2f kg", tm.FuelBurnedKg)
		}
		if tm.Infeasible {
			summaryLine += " | INFEASIBLE: " + tm.InfeasibleReason
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(0.52, func(gtx layout.Context) layout.Dimensions {
				return charts.LayoutInteractive(gtx, th, &p.builder.chartProfile, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: "Multi-Segment Altitude Profile",
					XAxis: plot.AxisSpec{Label: "Mission Time", Unit: "min"},
					YAxis: plot.AxisSpec{Label: "Altitude", Unit: "m"},
					Series: []plot.SeriesData{
						{Name: "Altitude", X: tMin, Y: altM},
					},
				})
			}),
			layout.Flexed(0.48, func(gtx layout.Context) layout.Dimensions {
				listRows := []layout.Widget{
					func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Summary", summaryLine, false)
					},
					func(gtx layout.Context) layout.Dimensions {
						return components.DenseGridTable(gtx, th,
							[]string{"Segment", "Altitude", "TAS/GS", "Time", "End Mass", "Energy/Fuel", "Status"},
							[]float32{1.0, 1.0, 0.9, 0.7, 0.8, 1.1, 0.55},
							tblRows,
						)
					},
				}
				p.builder.tableList.Axis = layout.Vertical
				return p.builder.tableList.Layout(gtx, len(listRows), func(gtx layout.Context, i int) layout.Dimensions {
					return listRows[i](gtx)
				})
			}),
		)
	}

	return p.layoutSplitPane(gtx, left, right)
}
