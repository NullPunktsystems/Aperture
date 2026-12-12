package panels

import (
	"fmt"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"sort"
	"strings"
)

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
