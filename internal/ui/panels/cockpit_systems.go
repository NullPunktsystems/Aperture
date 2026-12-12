package panels

import (
	"fmt"
	"image"
	"image/color"
	"sort"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/controls"
	"github.com/NullPunktsystems/Gongjang-core/pkg/powernet"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type cockpitSwitchSpec struct {
	id    string
	label string
}

var cockpitSwitchSpecs = []cockpitSwitchSpec{
	{"master_batt", "MASTER BATT"},
	{"avionics", "AVIONICS"},
	{"gen_l", "GEN L"},
	{"gen_r", "GEN R"},
	{"fuel_pump_l", "FUEL PUMP L"},
	{"fuel_pump_r", "FUEL PUMP R"},
	{"crossfeed", "CROSSFEED"},
	{"hyd_pump", "HYD PUMP"},
	{"eng_start_l", "ENG START L"},
	{"eng_start_r", "ENG START R"},
	{"canopy", "CANOPY"},
	{"gear", "GEAR"},
}

var breakerOrder = []string{
	"MASTER_BATT",
	"AVIONICS_FC",
	"FUEL_PUMP_L",
	"FUEL_PUMP_R",
	"HYD_PUMP",
	"STARTER_L",
	"STARTER_R",
	"FLAP_ACT",
	"GEAR_ACT",
	"CANOPY",
}

// CockpitSystemsPanel provides Aperture's interactive Cockpit, Electrical Power Grid,
// Fuel & Hydraulic Piping, and Articulated Mechanisms Studio inside the Flight/FBW workspace.
type CockpitSystemsPanel struct {
	ctrl *app.Controller

	list widget.List

	btnColdDark   widget.Clickable
	btnQuickStart widget.Clickable
	btnStep1s     widget.Clickable
	btnAutoSim    widget.Clickable

	switchClicks  [12]widget.Clickable
	flapClicks    [3]widget.Clickable
	breakerClicks [10]widget.Clickable

	slThrottle widget.Float
	slPitch    widget.Float
	slRoll     widget.Float
	slYaw      widget.Float

	btnFaultHyd    widget.Clickable
	btnFaultCable  widget.Clickable
	btnFaultFuel   widget.Clickable
	btnRepairFault widget.Clickable

	lastStepAt time.Time
}

// NewCockpitSystemsPanel constructs the interactive Cockpit & Vehicle Systems Studio panel.
func NewCockpitSystemsPanel(ctrl *app.Controller) *CockpitSystemsPanel {
	return &CockpitSystemsPanel{
		ctrl: ctrl,
		list: widget.List{List: layout.List{Axis: layout.Vertical}},
	}
}

func (p *CockpitSystemsPanel) ID() dock.PanelID { return "cockpit_systems" }
func (p *CockpitSystemsPanel) Title() string    { return "Cockpit & Systems" }

func (p *CockpitSystemsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.ctrl != nil && p.ctrl.VehicleAutoSim() && !gtx.Now.IsZero() {
		if p.lastStepAt.IsZero() {
			p.lastStepAt = gtx.Now
		} else if dt := gtx.Now.Sub(p.lastStepAt); dt >= 100*time.Millisecond {
			stepSec := dt.Seconds()
			if stepSec > 0.25 {
				stepSec = 0.25
			}
			_, _ = p.ctrl.StepVehiclePlant(stepSec)
			p.lastStepAt = gtx.Now
		}
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(100 * time.Millisecond)})
	}

	var snap app.VehicleSystemsSnapshot
	if p.ctrl != nil {
		snap = p.ctrl.VehicleSystemsSnapshot()
	}

	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutTopActionBar(gtx, th, snap)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Divider(gtx, th)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutAnnunciatorBar(gtx, th, snap)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Divider(gtx, th)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(th.Mat, &p.list).Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(12), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					wide := gtx.Constraints.Max.X >= gtx.Dp(unit.Dp(820))
					if wide {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
							layout.Flexed(0.50, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return p.layoutCockpitControlsCard(gtx, th, snap)
									}),
									layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return p.layoutPowerAndBreakersCard(gtx, th, snap)
									}),
								)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Flexed(0.50, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return p.layoutFluidPipingCard(gtx, th, snap)
									}),
									layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return p.layoutKinematicsAndEnginesCard(gtx, th, snap)
									}),
								)
							}),
						)
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return p.layoutCockpitControlsCard(gtx, th, snap)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return p.layoutPowerAndBreakersCard(gtx, th, snap)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return p.layoutFluidPipingCard(gtx, th, snap)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return p.layoutKinematicsAndEnginesCard(gtx, th, snap)
						}),
					)
				})
			})
		}),
	)
}

func (p *CockpitSystemsPanel) layoutTopActionBar(gtx layout.Context, th *theme.Theme, snap app.VehicleSystemsSnapshot) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		compact := gtx.Constraints.Max.X < gtx.Dp(unit.Dp(760))
		autoLabel := "Auto-Sim: OFF"
		if snap.AutoSim {
			autoLabel = "Auto-Sim: ON"
		}
		if compact {
			if snap.AutoSim {
				autoLabel = "Auto: ON"
			} else {
				autoLabel = "Auto: OFF"
			}
		}
		quickLabel := "Quick-Start Ready"
		if compact {
			quickLabel = "Quick-Start"
		}
		hilLabel := "Trace HIL: STANDBY"
		if compact {
			hilLabel = "HIL: STANDBY"
		}
		hilAccent := th.Pal.BorderStrong
		if snap.HILActive {
			hilLabel = "Trace HIL: LIVE"
			if compact {
				hilLabel = "HIL: LIVE"
			}
			hilAccent = th.Pal.AccentPrimary
			if snap.HILFaultActive {
				hilLabel = "Trace HIL: FAULT"
				if compact {
					hilLabel = "HIL: FAULT"
				}
				hilAccent = th.Pal.StatusCritical
			}
		}

		clockText := fmt.Sprintf("T=%.1fs  •  %s", snap.SimTimeSec, snap.LastActionMsg)
		if compact {
			clockText = fmt.Sprintf("T=%.1fs", snap.SimTimeSec)
		}

		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnColdDark, "Cold & Dark", false, func() {
					if p.ctrl != nil {
						_ = p.ctrl.VehicleColdAndDark()
					}
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnQuickStart, quickLabel, snap.ComputerOnline && snap.TotalThrustN > 0, func() {
					if p.ctrl != nil {
						_ = p.ctrl.VehicleQuickStart()
					}
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnStep1s, "Step +1s", false, func() {
					if p.ctrl != nil {
						_, _ = p.ctrl.StepVehiclePlant(1.0)
					}
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnAutoSim, autoLabel, snap.AutoSim, func() {
					if p.ctrl != nil {
						p.ctrl.SetVehicleAutoSim(!snap.AutoSim)
					}
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, clockText)
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextMuted
					lbl.MaxLines = 1
					return lbl.Layout(gtx)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return cockpitStatusBadge(gtx, th, hilLabel, hilAccent)
			}),
		)
	})
}

func (p *CockpitSystemsPanel) layoutAnnunciatorBar(gtx layout.Context, th *theme.Theme, snap app.VehicleSystemsSnapshot) layout.Dimensions {
	annMap := make(map[string]controls.Annunciator, len(snap.Annunciators))
	for _, a := range snap.Annunciators {
		annMap[strings.ToUpper(a.ID)] = a
	}

	type annCell struct {
		label  string
		lit    bool
		accent color.NRGBA
	}
	masterLit := annMap["MASTER_WARN"].Lit
	lowBattLit := annMap["LOW_BATT"].Lit
	hydLowLit := annMap["HYD_LOW"].Lit
	lowFuelLit := annMap["LOW_FUEL"].Lit
	flameLit := annMap["ENG_FLAMEOUT"].Lit

	compact := gtx.Constraints.Max.X < gtx.Dp(unit.Dp(760))
	cells := []annCell{
		{"MASTER WARN", masterLit, th.Pal.StatusCritical},
		{"LOW BATT", lowBattLit, th.Pal.StatusCaution},
		{"HYD LOW", hydLowLit, th.Pal.StatusCritical},
		{"LOW FUEL", lowFuelLit, th.Pal.StatusCaution},
		{"FLAMEOUT", flameLit, th.Pal.StatusCritical},
		{"COMPUTER ONLINE", snap.ComputerOnline, th.Pal.AccentPrimary},
	}
	if compact {
		cells[0].label = "WARN"
		cells[1].label = "BATT"
		cells[2].label = "HYD"
		cells[3].label = "FUEL"
		cells[4].label = "FLAME"
		cells[5].label = "FC OK"
	}

	return layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return cockpitAnnunciatorTile(gtx, th, cells[0].label, cells[0].lit, cells[0].accent)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return cockpitAnnunciatorTile(gtx, th, cells[1].label, cells[1].lit, cells[1].accent)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return cockpitAnnunciatorTile(gtx, th, cells[2].label, cells[2].lit, cells[2].accent)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return cockpitAnnunciatorTile(gtx, th, cells[3].label, cells[3].lit, cells[3].accent)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return cockpitAnnunciatorTile(gtx, th, cells[4].label, cells[4].lit, cells[4].accent)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return cockpitAnnunciatorTile(gtx, th, cells[5].label, cells[5].lit, cells[5].accent)
			}),
		)
	})
}

func (p *CockpitSystemsPanel) layoutCockpitControlsCard(gtx layout.Context, th *theme.Theme, snap app.VehicleSystemsSnapshot) layout.Dimensions {
	widgets := make(map[string]controls.ControlWidget, len(snap.Deck.Widgets))
	for _, w := range snap.Deck.Widgets {
		widgets[w.ID] = w
	}

	switchState := func(id string) bool {
		switch id {
		case "gen_l":
			return snap.GenLEnabled
		case "gen_r":
			return snap.GenREnabled
		case "crossfeed":
			return snap.CrossfeedOpen
		default:
			return widgets[id].BoolState
		}
	}

	flapIdx := int(widgets["flaps"].Value + 0.5)
	if flapIdx < 0 {
		flapIdx = 0
	}
	if flapIdx > 2 {
		flapIdx = 2
	}

	thrVal := 0.5 * (widgets["throttle_l"].Value + widgets["throttle_r"].Value)
	pitchVal := widgets["stick"].ValueY
	rollVal := widgets["stick"].Value
	yawVal := widgets["rudder"].Value

	components.SetSliderNorm(&p.slThrottle, thrVal, 0, 1)
	components.SetSliderNorm(&p.slPitch, pitchVal, -1, 1)
	components.SetSliderNorm(&p.slRoll, rollVal, -1, 1)
	components.SetSliderNorm(&p.slYaw, yawVal, -1, 1)

	return cockpitSectionCard(gtx, th, "COCKPIT CONTROLS", "12 Switches • Flaps Detent • 4 Axes", func(gtx layout.Context) layout.Dimensions {
		rows := make([]layout.FlexChild, 0, 10)
		// 3 rows of 4 machined toggle switches.
		for row := 0; row < 3; row++ {
			r := row
			if r > 0 {
				rows = append(rows, layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout))
			}
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				cols := make([]layout.FlexChild, 0, 7)
				for col := 0; col < 4; col++ {
					idx := r*4 + col
					spec := cockpitSwitchSpecs[idx]
					on := switchState(spec.id)
					if col > 0 {
						cols = append(cols, layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout))
					}
					cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitSwitchButton(gtx, th, &p.switchClicks[idx], spec.label, on, func() {
							if p.ctrl != nil {
								_ = p.ctrl.SetCockpitToggle(spec.id, !on)
							}
						})
					}))
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, cols...)
			}))
		}

		rows = append(rows,
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, "FLAPS DETENT")
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.TextMuted
						return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, lbl.Layout)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControlFull(
							gtx, th,
							[]string{"0° UP", "15° T/O", "30° LDG"},
							flapIdx,
							p.flapClicks[:],
							func(idx int) {
								if p.ctrl != nil {
									_ = p.ctrl.SetCockpitDetent("flaps", idx)
								}
							},
						)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ch := components.SliderRow(gtx, th, "THROTTLE", fmt.Sprintf("%.0f%%", thrVal*100), &p.slThrottle, 0, 1)
				if ch && p.ctrl != nil {
					_ = p.ctrl.SetCockpitAnalog("throttle", components.SliderValue(&p.slThrottle, 0, 1))
				}
				return dims
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ch := components.SliderRow(gtx, th, "PITCH", fmt.Sprintf("%+.2f", pitchVal), &p.slPitch, -1, 1)
				if ch && p.ctrl != nil {
					_ = p.ctrl.SetCockpitAnalog("pitch", components.SliderValue(&p.slPitch, -1, 1))
				}
				return dims
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ch := components.SliderRow(gtx, th, "ROLL", fmt.Sprintf("%+.2f", rollVal), &p.slRoll, -1, 1)
				if ch && p.ctrl != nil {
					_ = p.ctrl.SetCockpitAnalog("roll", components.SliderValue(&p.slRoll, -1, 1))
				}
				return dims
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ch := components.SliderRow(gtx, th, "YAW", fmt.Sprintf("%+.2f", yawVal), &p.slYaw, -1, 1)
				if ch && p.ctrl != nil {
					_ = p.ctrl.SetCockpitAnalog("yaw", components.SliderValue(&p.slYaw, -1, 1))
				}
				return dims
			}),
		)

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	})
}

func (p *CockpitSystemsPanel) layoutPowerAndBreakersCard(gtx layout.Context, th *theme.Theme, snap app.VehicleSystemsSnapshot) layout.Dimensions {
	var mainV, essV, avV float64
	var battSoC, battTempC float64
	var maxDropMV float64
	var totalLoadW, totalGenW float64
	var breakers map[string]powernet.Breaker

	if snap.Power != nil {
		mainV = snap.Power.Buses["bus_main"].VoltageV
		essV = snap.Power.Buses["bus_essential"].VoltageV
		avV = snap.Power.Buses["bus_avionics"].VoltageV
		if b, ok := snap.Power.Batteries["batt_main"]; ok {
			battSoC = b.SoC * 100.0
			battTempC = b.TempC
		}
		for _, cab := range snap.Power.Cables {
			if mv := cab.VoltageDropV * 1000.0; mv > maxDropMV {
				maxDropMV = mv
			}
		}
		totalLoadW = snap.Power.TotalLoadW
		totalGenW = snap.Power.TotalGenerationW
		breakers = snap.Power.Breakers
	}

	sub := fmt.Sprintf("Gen %.0f W  •  Load %.0f W", totalGenW, totalLoadW)
	return cockpitSectionCard(gtx, th, "ELECTRICAL GRID & CIRCUIT BREAKERS", sub, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "MAIN 28V", fmt.Sprintf("%.2f V", mainV), mainV >= 22.0)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "ESS 28V", fmt.Sprintf("%.2f V", essV), essV >= 22.0)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "AVIONICS", fmt.Sprintf("%.2f V", avV), avV >= 22.0)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "BATT SoC", fmt.Sprintf("%.1f%%", battSoC), battSoC >= 25.0)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "BATT TEMP", fmt.Sprintf("%.1f °C", battTempC), battTempC < 55.0)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "CABLE DROP", fmt.Sprintf("%.1f mV", maxDropMV), maxDropMV < 500.0)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "CIRCUIT BREAKERS (CLICK TO POP / RESET)")
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			// 2 rows of 5 clickable circuit breakers.
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutBreakerRow(gtx, th, breakerOrder[:5], 0, breakers)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.layoutBreakerRow(gtx, th, breakerOrder[5:], 5, breakers)
			}),
		)
	})
}

func (p *CockpitSystemsPanel) layoutBreakerRow(
	gtx layout.Context,
	th *theme.Theme,
	ids []string,
	baseIdx int,
	breakers map[string]powernet.Breaker,
) layout.Dimensions {
	btnAt := func(slot int) layout.FlexChild {
		brkID := ids[slot]
		idx := baseIdx + slot
		brk := breakers[brkID]
		return layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return cockpitBreakerButton(gtx, th, &p.breakerClicks[idx], brkID, brk.Tripped, brk.CurrentA, func() {
				if p.ctrl != nil {
					_, _ = p.ctrl.ToggleBreaker(brkID)
				}
			})
		})
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		btnAt(0),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		btnAt(1),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		btnAt(2),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		btnAt(3),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		btnAt(4),
	)
}

func (p *CockpitSystemsPanel) layoutFluidPipingCard(gtx layout.Context, th *theme.Theme, snap app.VehicleSystemsSnapshot) layout.Dimensions {
	var fuelLKg, fuelRKg, fuelCKg float64
	var hydRuptured, cableSevered, fuelShutoff bool
	if snap.Fluid != nil {
		if t, ok := snap.Fluid.Tanks["tank_fuel_l"]; ok {
			fuelLKg = t.MassKg()
		}
		if t, ok := snap.Fluid.Tanks["tank_fuel_r"]; ok {
			fuelRKg = t.MassKg()
		}
		if t, ok := snap.Fluid.Tanks["tank_fuel_c"]; ok {
			fuelCKg = t.MassKg()
		}
		if pipe, ok := snap.Fluid.Pipes["pipe_hyd_main"]; ok {
			hydRuptured = pipe.Ruptured
		}
		if v, ok := snap.Fluid.Valves["valve_fuel_shutoff_l"]; ok && v.OpenFraction < 0.05 {
			fuelShutoff = true
		}
	}
	if snap.Power != nil {
		if cab, ok := snap.Power.Cables["cable_batt_main"]; ok {
			cableSevered = cab.Severed
		}
	}

	cgStr := fmt.Sprintf("CG (%.2f, %.2f, %.2f) m", snap.FluidCG_M[0], snap.FluidCG_M[1], snap.FluidCG_M[2])
	return cockpitSectionCard(gtx, th, "FUEL & HYDRAULIC PIPING", cgStr, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "LEFT TANK", fmt.Sprintf("%.0f kg", fuelLKg), fuelLKg > 150)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "CENTER TANK", fmt.Sprintf("%.0f kg", fuelCKg), fuelCKg > 200)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "RIGHT TANK", fmt.Sprintf("%.0f kg", fuelRKg), fuelRKg > 150)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "FUEL PRESS", fmt.Sprintf("%.2f bar", snap.FuelPressureBar), snap.FuelPressureBar >= 1.2)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "FUEL FLOW", fmt.Sprintf("%.1f LPM", snap.FuelFlowLPM), snap.FuelFlowLPM > 0)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitMetricCell(gtx, th, "HYD PRESS", fmt.Sprintf("%.1f bar", snap.HydPressureBar), snap.HydPressureBar >= 120.0)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "FAULT INJECTION (LIVE PHYSICAL RESPONSE)")
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitFaultButton(gtx, th, &p.btnFaultHyd, "Rupture Hyd Pipe", hydRuptured, func() {
							if p.ctrl != nil {
								_ = p.ctrl.InjectPlantFault("rupture_hyd_pipe")
							}
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitFaultButton(gtx, th, &p.btnFaultCable, "Sever Main Cable", cableSevered, func() {
							if p.ctrl != nil {
								_ = p.ctrl.InjectPlantFault("sever_main_cable")
							}
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return cockpitFaultButton(gtx, th, &p.btnFaultFuel, "Fuel Shutoff", fuelShutoff, func() {
							if p.ctrl != nil {
								_ = p.ctrl.InjectPlantFault("fuel_shutoff")
							}
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnRepairFault, "Repair", false, func() {
							if p.ctrl != nil {
								_ = p.ctrl.InjectPlantFault("clear_faults")
							}
						})
					}),
				)
			}),
		)
	})
}

func (p *CockpitSystemsPanel) layoutKinematicsAndEnginesCard(gtx layout.Context, th *theme.Theme, snap app.VehicleSystemsSnapshot) layout.Dimensions {
	sub := fmt.Sprintf("Total Thrust %.1f kN  •  Fluid Mass %.0f kg", snap.TotalThrustN/1000.0, snap.FluidMassKg)
	return cockpitSectionCard(gtx, th, "ARTICULATED JOINTS & TWIN TURBOFANS", sub, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, 12)

		// Twin Turbofans row.
		if len(snap.Engines) >= 2 {
			engWidget := func(idx int) layout.FlexChild {
				e := snap.Engines[idx]
				return layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					status := "OFF"
					accent := th.Pal.BorderStrong
					if e.Flameout {
						status = "FLAMEOUT"
						accent = th.Pal.StatusCritical
					} else if e.Running {
						status = "RUN"
						accent = th.Pal.AccentPrimary
					} else if e.Starting {
						status = "START"
						accent = th.Pal.StatusCaution
					}
					return cockpitEngineTile(gtx, th, e.Name, status, e.CurrentRPM, e.EGT_C, e.ThrustN/1000.0, accent)
				})
			}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					engWidget(0),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					engWidget(1),
				)
			}))
			children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout))
		}

		// Articulated joints table.
		type jointRow struct {
			name   string
			valStr string
			active bool
		}
		var rows []jointRow
		if snap.Kinematics != nil {
			byID := make(map[string]struct {
				angle float64
				spin  float64
				vel   float64
				act   bool
			}, len(snap.Kinematics.Joints))
			for _, js := range snap.Kinematics.Joints {
				byID[js.ID] = struct {
					angle float64
					spin  float64
					vel   float64
					act   bool
				}{js.AngleDeg, js.SpinPhaseDeg, js.Velocity, js.ActuatorActive}
			}
			rows = []jointRow{
				{"Flaps (L / R)", fmt.Sprintf("%.1f° / %.1f°", byID["flap_l"].angle, byID["flap_r"].angle), byID["flap_l"].act || byID["flap_r"].act},
				{"Ailerons (L / R)", fmt.Sprintf("%+.1f° / %+.1f°", byID["aileron_l"].angle, byID["aileron_r"].angle), byID["aileron_l"].act || byID["aileron_r"].act},
				{"Canards (L / R)", fmt.Sprintf("%+.1f° / %+.1f°", byID["canard_l"].angle, byID["canard_r"].angle), byID["canard_l"].act || byID["canard_r"].act},
				{"Rudders (L / R)", fmt.Sprintf("%+.1f° / %+.1f°", byID["rudder_l"].angle, byID["rudder_r"].angle), byID["rudder_l"].act || byID["rudder_r"].act},
				{"TVC Nozzles (L / R)", fmt.Sprintf("%+.1f° / %+.1f°", byID["tvc_nozzle_l"].angle, byID["tvc_nozzle_r"].angle), byID["tvc_nozzle_l"].act || byID["tvc_nozzle_r"].act},
				{"Landing Gear", fmt.Sprintf("%.0f° (N/ML/MR)", byID["gear_nose_retract"].angle), byID["gear_nose_retract"].act},
				{"Canopy", fmt.Sprintf("%.1f°", byID["canopy"].angle), byID["canopy"].act},
				{"Fan Rotors (L / R)", fmt.Sprintf("%.0f° / %.0f°", byID["fan_rotor_l"].spin, byID["fan_rotor_r"].spin), byID["fan_rotor_l"].vel > 1 || byID["fan_rotor_r"].vel > 1},
			}
		}

		if len(rows) > 0 {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var jl layout.List
				jl.Axis = layout.Vertical
				return jl.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
					row := rows[i]
					return cockpitJointRow(gtx, th, row.name, row.valStr, row.active, i%2 == 1)
				})
			}))
		}

		// Recent events footer if any faults or events occurred.
		if len(snap.Events) > 0 {
			evts := append([]string(nil), snap.Events...)
			sort.Strings(evts)
			if len(evts) > 3 {
				evts = evts[:3]
			}
			evtText := strings.Join(evts, "  |  ")
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "EVENTS: "+evtText)
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.StatusCaution
					lbl.MaxLines = 2
					return lbl.Layout(gtx)
				}),
			)
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func cockpitSectionCard(gtx layout.Context, th *theme.Theme, title, subtitle string, body layout.Widget) layout.Dimensions {
	r := gtx.Dp(unit.Dp(2))
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			rect := image.Rectangle{Max: gtx.Constraints.Min}
			rr := clip.UniformRRect(rect, r)
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, title)
								lbl.TextSize = unit.Sp(12)
								lbl.Font.Weight = font.Bold
								lbl.Color = th.Pal.TextPrimary
								return lbl.Layout(gtx)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, subtitle)
								lbl.TextSize = unit.Sp(12)
								lbl.Color = th.Pal.TextMuted
								lbl.MaxLines = 1
								return layout.E.Layout(gtx, lbl.Layout)
							}),
						)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Divider(gtx, th)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(body),
				)
			})
		}),
	)
}

func cockpitStatusBadge(gtx layout.Context, th *theme.Theme, text string, accent color.NRGBA) layout.Dimensions {
	r := gtx.Dp(unit.Dp(1))
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			rect := image.Rectangle{Max: gtx.Constraints.Min}
			rr := clip.UniformRRect(rect, r)
			paint.FillShape(gtx.Ops, th.Pal.BgElevated, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, accent, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			// Crisp 2px left status bar.
			bar := image.Rect(0, 0, gtx.Dp(unit.Dp(2)), rect.Dy())
			paint.FillShape(gtx.Ops, accent, clip.Rect(bar).Op())
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, text)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = th.Pal.TextPrimary
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			})
		}),
	)
}

func cockpitAnnunciatorTile(gtx layout.Context, th *theme.Theme, label string, lit bool, accent color.NRGBA) layout.Dimensions {
	r := gtx.Dp(unit.Dp(1))
	bg := th.Pal.BgElevated
	border := th.Pal.BorderSubtle
	fg := th.Pal.TextMuted
	if lit {
		border = accent
		fg = th.Pal.TextPrimary
		if th.Dark {
			bg = color.NRGBA{R: accent.R / 4, G: accent.G / 4, B: accent.B / 4, A: 255}
		} else {
			bg = color.NRGBA{
				R: uint8(min(255, int(accent.R)/6+215)),
				G: uint8(min(255, int(accent.G)/6+215)),
				B: uint8(min(255, int(accent.B)/6+215)),
				A: 255,
			}
		}
	}

	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			rect := image.Rectangle{Max: gtx.Constraints.Min}
			rr := clip.UniformRRect(rect, r)
			paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			if lit {
				bar := image.Rect(0, 0, gtx.Dp(unit.Dp(3)), rect.Dy())
				paint.FillShape(gtx.Ops, accent, clip.Rect(bar).Op())
			}
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.Bold
				lbl.Color = fg
				lbl.MaxLines = 1
				return layout.Center.Layout(gtx, lbl.Layout)
			})
		}),
	)
}

func cockpitSwitchButton(gtx layout.Context, th *theme.Theme, click *widget.Clickable, label string, on bool, onClick func()) layout.Dimensions {
	if click.Clicked(gtx) && onClick != nil {
		onClick()
	}
	r := gtx.Dp(unit.Dp(1))
	bg := th.Pal.BgElevated
	border := th.Pal.BorderSubtle
	stateStr := "OFF"
	stateCol := th.Pal.TextMuted
	if on {
		bg = th.Pal.BgSelection
		border = th.Pal.BorderStrong
		stateStr = "ON"
		stateCol = th.Pal.TextPrimary
	}
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				rect := image.Rectangle{Max: gtx.Constraints.Min}
				rr := clip.UniformRRect(rect, r)
				paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
				paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, label)
							lbl.TextSize = unit.Sp(12)
							lbl.Font.Weight = font.Medium
							lbl.Color = th.Pal.TextPrimary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							st := material.Body2(th.Mat, stateStr)
							st.TextSize = unit.Sp(12)
							st.Font.Weight = font.Bold
							st.Color = stateCol
							st.MaxLines = 1
							return st.Layout(gtx)
						}),
					)
				})
			}),
		)
	})
}

func cockpitBreakerButton(gtx layout.Context, th *theme.Theme, click *widget.Clickable, id string, popped bool, amps float64, onClick func()) layout.Dimensions {
	if click.Clicked(gtx) && onClick != nil {
		onClick()
	}
	r := gtx.Dp(unit.Dp(1))
	bg := th.Pal.BgElevated
	border := th.Pal.BorderSubtle
	stateStr := "IN"
	subCol := th.Pal.TextMuted
	barCol := th.Pal.BorderStrong
	if popped {
		border = th.Pal.StatusCritical
		stateStr = "POP"
		subCol = th.Pal.StatusCritical
		barCol = th.Pal.StatusCritical
		if th.Dark {
			bg = color.NRGBA{R: 64, G: 24, B: 24, A: 255}
		} else {
			bg = color.NRGBA{R: 250, G: 228, B: 228, A: 255}
		}
	}
	short := strings.ReplaceAll(id, "_", " ")
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				rect := image.Rectangle{Max: gtx.Constraints.Min}
				rr := clip.UniformRRect(rect, r)
				paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
				paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
				if popped {
					bar := image.Rect(0, 0, gtx.Dp(unit.Dp(2)), rect.Dy())
					paint.FillShape(gtx.Ops, barCol, clip.Rect(bar).Op())
				}
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, short)
							lbl.TextSize = unit.Sp(12)
							lbl.Font.Weight = font.Medium
							lbl.Color = th.Pal.TextPrimary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							sub := material.Body2(th.Mat, fmt.Sprintf("%s  %.0fA", stateStr, amps))
							sub.TextSize = unit.Sp(12)
							sub.Font.Weight = font.Bold
							sub.Color = subCol
							sub.MaxLines = 1
							return sub.Layout(gtx)
						}),
					)
				})
			}),
		)
	})
}

func cockpitFaultButton(gtx layout.Context, th *theme.Theme, click *widget.Clickable, label string, active bool, onClick func()) layout.Dimensions {
	if click.Clicked(gtx) && onClick != nil {
		onClick()
	}
	r := gtx.Dp(unit.Dp(1))
	bg := th.Pal.BgElevated
	border := th.Pal.BorderStrong
	fg := th.Pal.TextPrimary
	if active {
		border = th.Pal.StatusCritical
		if th.Dark {
			bg = color.NRGBA{R: 84, G: 28, B: 28, A: 255}
		} else {
			bg = color.NRGBA{R: 250, G: 224, B: 224, A: 255}
		}
	}
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				rect := image.Rectangle{Max: gtx.Constraints.Min}
				rr := clip.UniformRRect(rect, r)
				paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
				paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, label)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.Color = fg
					lbl.MaxLines = 1
					return layout.Center.Layout(gtx, lbl.Layout)
				})
			}),
		)
	})
}

func cockpitMetricCell(gtx layout.Context, th *theme.Theme, label, value string, nominal bool) layout.Dimensions {
	r := gtx.Dp(unit.Dp(1))
	valCol := th.Pal.TextPrimary
	if !nominal {
		valCol = th.Pal.StatusCaution
	}
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			rect := image.Rectangle{Max: gtx.Constraints.Min}
			rr := clip.UniformRRect(rect, r)
			paint.FillShape(gtx.Ops, th.Pal.BgElevated, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(th.Mat, label)
						l.TextSize = unit.Sp(12)
						l.Color = th.Pal.TextMuted
						l.MaxLines = 1
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						v := material.Body2(th.Mat, value)
						v.TextSize = unit.Sp(13)
						v.Font.Weight = font.Bold
						v.Color = valCol
						v.MaxLines = 1
						return v.Layout(gtx)
					}),
				)
			})
		}),
	)
}

func cockpitEngineTile(gtx layout.Context, th *theme.Theme, name, status string, rpm, egtC, thrustKN float64, accent color.NRGBA) layout.Dimensions {
	r := gtx.Dp(unit.Dp(1))
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			rect := image.Rectangle{Max: gtx.Constraints.Min}
			rr := clip.UniformRRect(rect, r)
			paint.FillShape(gtx.Ops, th.Pal.BgElevated, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			bar := image.Rect(0, 0, gtx.Dp(unit.Dp(3)), rect.Dy())
			paint.FillShape(gtx.Ops, accent, clip.Rect(bar).Op())
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, name)
								lbl.TextSize = unit.Sp(12)
								lbl.Font.Weight = font.Bold
								lbl.Color = th.Pal.TextPrimary
								lbl.MaxLines = 1
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								st := material.Body2(th.Mat, status)
								st.TextSize = unit.Sp(12)
								st.Font.Weight = font.Bold
								st.Color = accent
								st.MaxLines = 1
								return st.Layout(gtx)
							}),
						)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						val := material.Body2(th.Mat, fmt.Sprintf("%.0f RPM  •  %.0f °C  •  %.1f kN", rpm, egtC, thrustKN))
						val.TextSize = unit.Sp(12)
						val.Color = th.Pal.TextMuted
						val.MaxLines = 1
						return val.Layout(gtx)
					}),
				)
			})
		}),
	)
}

func cockpitJointRow(gtx layout.Context, th *theme.Theme, name, value string, active, striped bool) layout.Dimensions {
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if striped {
				paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect{Max: gtx.Constraints.Min}.Op())
			}
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				valCol := th.Pal.TextPrimary
				if active {
					valCol = th.Pal.AccentPrimary
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(th.Mat, name)
						l.TextSize = unit.Sp(12)
						l.Color = th.Pal.TextMuted
						l.MaxLines = 1
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						v := material.Body2(th.Mat, value)
						v.TextSize = unit.Sp(12)
						v.Font.Weight = font.SemiBold
						v.Color = valCol
						v.MaxLines = 1
						return v.Layout(gtx)
					}),
				)
			})
		}),
	)
}
