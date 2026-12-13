package panels

import (
	"fmt"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
)

// ComponentTreePanel displays the calm Airframe Outline & interactive 2D Fuselage Cross-Section Editor.
type ComponentTreePanel struct {
	ctrl        *app.Controller
	mode        int // 0=Outline, 1=Loop 2D
	modeClicks  [2]widget.Clickable
	btnNewBlank widget.Clickable
	btnAddWing  widget.Clickable
	btnAddTail  widget.Clickable
	btnAddFus   widget.Clickable
	btnDelete   widget.Clickable
	btnReqJump  widget.Clickable
	itemClicks  []widget.Clickable
	list        widget.List
	btnPrevSta  widget.Clickable
	btnNextSta  widget.Clickable
	btnAddSta   widget.Clickable
	btnDelSta   widget.Clickable
	slStaW      widget.Float
	slStaH      widget.Float
	slStaZ      widget.Float
	slStaExpTop widget.Float
	slStaExpBot widget.Float
}

func (p *ComponentTreePanel) ID() dock.PanelID { return "component_tree" }

func (p *ComponentTreePanel) Title() string { return "Airframe" }

func (p *ComponentTreePanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	m := p.ctrl.Store.Snapshot()
	p.list.Axis = layout.Vertical

	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			// Top Full-Width Segmented Switcher: Outline | Loop 2D
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControlFull(gtx, th, []string{"Outline", "Loop 2D"}, p.mode, p.modeClicks[:], func(idx int) {
						p.mode = idx
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if p.mode == 1 {
					return p.layoutCrossSectionEditor(gtx, th, m)
				}
				return p.layoutOutline(gtx, th, m)
			}),
		)
	})
}

func (p *ComponentTreePanel) layoutOutline(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	totalItems := len(m.Geometry.Fuselages) + len(m.Geometry.Wings)
	if len(p.itemClicks) != totalItems {
		p.itemClicks = make([]widget.Clickable, totalItems)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// Single clean horizontal row of 4 compact non-wrapping action buttons
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ActionButton(gtx, th, &p.btnAddWing, "+ Wing", false, color.NRGBA{}, func() {
								p.addWing("main_wing", "Wing", 4.0, 2.2, 1.0, 0.35, 0.05, true, math3d.Vec3{X: 6.0, Y: 0.6, Z: 0.0})
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ActionButton(gtx, th, &p.btnAddTail, "+ Tail", false, color.NRGBA{}, func() {
								p.addWing("vstab", "Tail", 2.4, 2.0, 0.7, 0.60, math.Pi/2, false, math3d.Vec3{X: 11.2, Y: 0.0, Z: 0.55})
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ActionButton(gtx, th, &p.btnAddFus, "+ Body", false, color.NRGBA{}, func() { p.addFuselage() })
						})
					}),
					layout.Flexed(0.75, func(gtx layout.Context) layout.Dimensions {
						return components.ActionButton(gtx, th, &p.btnDelete, "Del", false, color.NRGBA{}, func() { p.deleteSelected() })
					}),
				)
			})
		}),
		// Scrollable Airframe Tree (clean single-line names + quiet metadata subtitle)
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, totalItems, func(gtx layout.Context, i int) layout.Dimensions {
				compID := uint32(i + 1)
				isSelected := p.ctrl.SelectedComp == compID
				var title, meta string
				if i < len(m.Geometry.Fuselages) {
					f := m.Geometry.Fuselages[i]
					title = shortComponentName(f.Name)
					meta = fmt.Sprintf("BODY · %d stations", len(f.Sections))
				} else {
					w := m.Geometry.Wings[i-len(m.Geometry.Fuselages)]
					kind := "WING"
					if w.Role == "vstab" || w.Role == "hstab" || w.Role == "vtail" {
						kind = "TAIL"
					}
					title = shortComponentName(w.Name)
					if w.Symmetric {
						meta = kind + " · Symmetric"
					} else {
						meta = kind + " · Single"
					}
				}

				for p.itemClicks[i].Clicked(gtx) {
					p.ctrl.SelectedComp = compID
					p.ctrl.RebuildScene()
					p.ctrl.MarkDirty(app.DirtyLayout)
				}

				return p.itemClicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if isSelected {
							r := image.Rect(0, 0, gtx.Constraints.Max.X, gtx.Dp(unit.Dp(40)))
							rr := clip.UniformRRect(r, gtx.Dp(unit.Dp(2)))
							paint.FillShape(gtx.Ops, th.Pal.BgSelection, rr.Op(gtx.Ops))
							paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(2, r.Max.Y)}.Op())
							paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
						}
						return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body2(th.Mat, title)
									lbl.TextSize = unit.Sp(12.5)
									lbl.MaxLines = 1
									if isSelected {
										lbl.Font.Weight = font.SemiBold
									}
									lbl.Color = th.Pal.TextPrimary
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									sub := material.Body2(th.Mat, meta)
									sub.TextSize = unit.Sp(12)
									sub.MaxLines = 1
									sub.Color = th.Pal.TextSecondary
									return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, sub.Layout)
								}),
							)
						})
					})
				})
			})
		}),
		// Bottom Requirements & Moving Parts Summary Pill
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				for p.btnReqJump.Clicked(gtx) {
					p.ctrl.SetExportSubTab(2)
				}
				return p.btnReqJump.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					passed, total := computeQuickReqSummary(p.ctrl)
					tone := components.ToneNeutral
					if passed < total {
						tone = components.ToneCaution
					}
					return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, "Requirements")
								lbl.TextSize = unit.Sp(12)
								lbl.Color = th.Pal.TextSecondary
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.Badge(gtx, th, fmt.Sprintf("%d/%d PASS", passed, total), tone)
							}),
						)
					})
				})
			})
		}),
	)
}

func (p *ComponentTreePanel) layoutCrossSectionEditor(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	if len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Fuselages[0].Sections) == 0 {
		return textLinesPanel(gtx, th, []string{"Add a fuselage body to edit cross-section loops."})
	}
	fIdx := 0
	if sel := int(p.ctrl.SelectedComp); sel >= 1 && sel <= len(m.Geometry.Fuselages) {
		fIdx = sel - 1
	}
	f := m.Geometry.Fuselages[fIdx]
	nSta := len(f.Sections)
	if p.ctrl.ActiveStation < 0 || p.ctrl.ActiveStation >= nSta {
		p.ctrl.ActiveStation = min(nSta/2, nSta-1)
	}
	sIdx := p.ctrl.ActiveStation
	sec := f.Sections[sIdx]

	components.SetSliderNorm(&p.slStaW, sec.Width, 0.05, 5.0)
	components.SetSliderNorm(&p.slStaH, sec.Height, 0.05, 4.5)
	components.SetSliderNorm(&p.slStaZ, sec.CenterZ, -1.5, 1.5)
	expTop := sec.ExpTop
	if expTop <= 0 {
		expTop = 2.0
	}
	expBot := sec.ExpBot
	if expBot <= 0 {
		expBot = 2.0
	}
	components.SetSliderNorm(&p.slStaExpTop, expTop, 0.5, 6.0)
	components.SetSliderNorm(&p.slStaExpBot, expBot, 0.5, 6.0)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// Live 2D Cross-Section Ring Canvas
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(170))
			gtx.Constraints.Min.Y = h
			gtx.Constraints.Max.Y = h
			return drawCrossSectionCanvas(gtx, th, sec)
		}),
		// Station Switcher
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					toolBtn(gtx, th, &p.btnPrevSta, "<", func() {
						if p.ctrl.ActiveStation > 0 {
							p.ctrl.ActiveStation--
							p.ctrl.RebuildScene()
						}
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, fmt.Sprintf("Loop %d/%d  (X=%.2fm)", sIdx+1, nSta, sec.StationX))
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.TextPrimary
						return layout.Center.Layout(gtx, lbl.Layout)
					}),
					toolBtn(gtx, th, &p.btnNextSta, ">", func() {
						if p.ctrl.ActiveStation+1 < nSta {
							p.ctrl.ActiveStation++
							p.ctrl.RebuildScene()
						}
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toolBtn(gtx, th, &p.btnAddSta, "+ Add Loop", func() { addFuselageStation(p.ctrl, fIdx, sIdx) }),
					toolBtn(gtx, th, &p.btnDelSta, "Remove", func() { deleteFuselageStation(p.ctrl, fIdx, sIdx) }),
				)
			})
		}),
		// Sliders for active station
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			dims, ch := components.SliderRow(gtx, th, "Width", th.FormatLength(sec.Width), &p.slStaW, 0.05, 5.0)
			if ch {
				v := components.SliderValue(&p.slStaW, 0.05, 5.0)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Width", func(s *model.FuselageSection) { s.Width = v })
			}
			return dims
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			dims, ch := components.SliderRow(gtx, th, "Height", th.FormatLength(sec.Height), &p.slStaH, 0.05, 4.5)
			if ch {
				v := components.SliderValue(&p.slStaH, 0.05, 4.5)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Height", func(s *model.FuselageSection) { s.Height = v })
			}
			return dims
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			dims, ch := components.SliderRow(gtx, th, "Z Offset", th.FormatLength(sec.CenterZ), &p.slStaZ, -1.5, 1.5)
			if ch {
				v := components.SliderValue(&p.slStaZ, -1.5, 1.5)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Z Offset", func(s *model.FuselageSection) { s.CenterZ = v })
			}
			return dims
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			dims, ch := components.SliderRow(gtx, th, "Chine Top", fmt.Sprintf("%.2f", expTop), &p.slStaExpTop, 0.5, 6.0)
			if ch {
				v := components.SliderValue(&p.slStaExpTop, 0.5, 6.0)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Chine Top", func(s *model.FuselageSection) {
					s.Shape = "superellipse"
					s.ExpTop = v
				})
			}
			return dims
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			dims, ch := components.SliderRow(gtx, th, "Chine Bottom", fmt.Sprintf("%.2f", expBot), &p.slStaExpBot, 0.5, 6.0)
			if ch {
				v := components.SliderValue(&p.slStaExpBot, 0.5, 6.0)
				editFuselageStation(p.ctrl, fIdx, sIdx, "Chine Bottom", func(s *model.FuselageSection) {
					s.Shape = "superellipse"
					s.ExpBot = v
				})
			}
			return dims
		}),
	)
}

func drawCrossSectionCanvas(gtx layout.Context, th *theme.Theme, sec model.FuselageSection) layout.Dimensions {
	sz := gtx.Constraints.Max
	if sz.X < 40 || sz.Y < 40 {
		return layout.Dimensions{Size: sz}
	}
	r := image.Rect(0, 0, sz.X, sz.Y)
	rr := clip.UniformRRect(r, gtx.Dp(unit.Dp(2)))
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())

	cx := float32(sz.X) * 0.5
	cy := float32(sz.Y) * 0.5
	// Subtle crosshair grid
	var grid clip.Path
	grid.Begin(gtx.Ops)
	grid.MoveTo(f32.Pt(cx, 6))
	grid.LineTo(f32.Pt(cx, float32(sz.Y-6)))
	grid.MoveTo(f32.Pt(6, cy))
	grid.LineTo(f32.Pt(float32(sz.X-6), cy))
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: grid.End(), Width: 1}.Op())

	// Superellipse ring
	rx := float64(sz.X) * 0.36
	ry := float64(sz.Y) * 0.36
	maxDim := math.Max(math.Max(sec.Width, sec.Height), 0.2)
	sx := rx * (sec.Width / maxDim)
	sy := ry * (sec.Height / maxDim)
	nTop := sec.ExpTop
	if nTop <= 0 {
		nTop = 2.0
	}
	nBot := sec.ExpBot
	if nBot <= 0 {
		nBot = 2.0
	}

	var ring clip.Path
	ring.Begin(gtx.Ops)
	const N = 48
	for i := 0; i <= N; i++ {
		ang := float64(i) * 2.0 * math.Pi / N
		c, s := math.Cos(ang), math.Sin(ang)
		exp := nTop
		if s < 0 {
			exp = nBot
		}
		pow := 2.0 / exp
		px := cx + float32(math.Copysign(math.Pow(math.Abs(c), pow), c)*sx)
		py := cy - float32(math.Copysign(math.Pow(math.Abs(s), pow), s)*sy)
		if i == 0 {
			ring.MoveTo(f32.Pt(px, py))
		} else {
			ring.LineTo(f32.Pt(px, py))
		}
	}
	ring.Close()
	paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: ring.End(), Width: 2.0}.Op())

	// Draw 8 cardinal control vertex dots
	for i := 0; i < 8; i++ {
		ang := float64(i) * math.Pi / 4.0
		c, s := math.Cos(ang), math.Sin(ang)
		exp := nTop
		if s < 0 {
			exp = nBot
		}
		pow := 2.0 / exp
		px := int(cx + float32(math.Copysign(math.Pow(math.Abs(c), pow), c)*sx))
		py := int(cy - float32(math.Copysign(math.Pow(math.Abs(s), pow), s)*sy))
		dot := image.Rect(px-3, py-3, px+3, py+3)
		paint.FillShape(gtx.Ops, th.Pal.TextPrimary, clip.Rect(dot).Op())
	}

	return layout.Dimensions{Size: sz}
}

func (p *ComponentTreePanel) addWing(role, name string, span, cRoot, cTip, sweepRad, dihedralRad float64, sym bool, orig math3d.Vec3) {
	cur := p.ctrl.Store.Snapshot()
	idx := len(cur.Geometry.Wings) + 1
	newWing := model.WingSpec{
		ID:        fmt.Sprintf("%s-%d", role, idx),
		Name:      fmt.Sprintf("%s %d", name, idx),
		Role:      role,
		Symmetric: sym,
		OriginCAD: orig,
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: cRoot, SweepRad: sweepRad, Dihedral: dihedralRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: span, Chord: cTip, SweepRad: sweepRad, Dihedral: dihedralRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-wing-%d", idx),
		Desc:  "Add " + newWing.Name,
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = append(m.Geometry.Wings, newWing)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) > 0 {
				m.Geometry.Wings = m.Geometry.Wings[:len(m.Geometry.Wings)-1]
			}
			return nil
		},
	}
	if err := p.ctrl.CommitEditInteractive(cmd); err == nil {
		m := p.ctrl.Store.Snapshot()
		p.ctrl.SelectedComp = uint32(len(m.Geometry.Fuselages) + len(m.Geometry.Wings))
		p.ctrl.RebuildScene()
	}
}

func (p *ComponentTreePanel) addFuselage() {
	cur := p.ctrl.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	newFus := model.FuselageSpec{
		ID:   fmt.Sprintf("pod-%d", idx),
		Name: fmt.Sprintf("Body %d", idx),
		Sections: []model.FuselageSection{
			{StationX: 4.0, Width: 0.06, Height: 0.06, CenterZ: -0.65, Shape: "point"},
			{StationX: 5.2, Width: 0.55, Height: 0.55, CenterZ: -0.65, Shape: "ellipse"},
			{StationX: 8.5, Width: 0.55, Height: 0.55, CenterZ: -0.65, Shape: "ellipse"},
			{StationX: 10.0, Width: 0.06, Height: 0.06, CenterZ: -0.65, Shape: "point"},
		},
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-fus-%d", idx),
		Desc:  "Add " + newFus.Name,
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, newFus)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Fuselages) > 0 {
				m.Geometry.Fuselages = m.Geometry.Fuselages[:len(m.Geometry.Fuselages)-1]
			}
			return nil
		},
	}
	if err := p.ctrl.CommitEditInteractive(cmd); err == nil {
		m := p.ctrl.Store.Snapshot()
		p.ctrl.SelectedComp = uint32(len(m.Geometry.Fuselages))
		p.ctrl.RebuildScene()
	}
}

func (p *ComponentTreePanel) deleteSelected() {
	cur := p.ctrl.Store.Snapshot()
	sel := int(p.ctrl.SelectedComp)
	if sel <= 0 {
		return
	}
	nFus := len(cur.Geometry.Fuselages)
	if sel <= nFus {
		if nFus <= 1 {
			return
		}
		delIdx := sel - 1
		removed := cur.Geometry.Fuselages[delIdx]
		cmd := &model.FuncCommand{
			CmdID: "del-fus-" + removed.ID,
			Desc:  "Delete " + removed.Name,
			Paths: []string{"geometry.fuselages"},
			DoFn: func(m *model.AircraftModel) error {
				if delIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages = append(m.Geometry.Fuselages[:delIdx], m.Geometry.Fuselages[delIdx+1:]...)
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				idx := min(delIdx, len(m.Geometry.Fuselages))
				m.Geometry.Fuselages = append(m.Geometry.Fuselages, model.FuselageSpec{})
				copy(m.Geometry.Fuselages[idx+1:], m.Geometry.Fuselages[idx:])
				m.Geometry.Fuselages[idx] = removed
				return nil
			},
		}
		if err := p.ctrl.CommitEditInteractive(cmd); err == nil {
			p.ctrl.SelectedComp = 0
			p.ctrl.RebuildScene()
		}
		return
	}
	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) || len(cur.Geometry.Wings) <= 1 {
		return
	}
	removed := cur.Geometry.Wings[wIdx]
	cmd := &model.FuncCommand{
		CmdID: "del-wing-" + removed.ID,
		Desc:  "Delete " + removed.Name,
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings = append(m.Geometry.Wings[:wIdx], m.Geometry.Wings[wIdx+1:]...)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			idx := min(wIdx, len(m.Geometry.Wings))
			m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{})
			copy(m.Geometry.Wings[idx+1:], m.Geometry.Wings[idx:])
			m.Geometry.Wings[idx] = removed
			return nil
		},
	}
	if err := p.ctrl.CommitEditInteractive(cmd); err == nil {
		p.ctrl.SelectedComp = 0
		p.ctrl.RebuildScene()
	}
}

// PropertyInspectorPanel is the modern card-based right inspector with full-width
// segmented tabs: [Shape | Airfoil | Moving | Paint] (or [Parts | Shape | Airfoil | Moving | Paint]
// in responsive compact 2-column mode < 1240dp).
type PropertyInspectorPanel struct {
	ctrl          *app.Controller
	tab           int // 0=Shape, 1=Airfoil, 2=Moving, 3=Paint, -1=Parts (compact mode only)
	tabClicks     [4]widget.Clickable
	compactClicks [5]widget.Clickable
	embeddedTree  *ComponentTreePanel
	list          widget.List

	// Shape sliders (Wing & Fuselage)
	slSpan      widget.Float
	slRootC     widget.Float
	slTipC      widget.Float
	slSweep     widget.Float
	slDih       widget.Float
	slTwist     widget.Float
	slOrigX     widget.Float
	slOrigZ     widget.Float
	slFusLen    widget.Float
	slFusRad    widget.Float
	slWallMM    widget.Float
	slRotX      widget.Float
	slRotY      widget.Float
	slRotZ      widget.Float
	resetRotBtn widget.Clickable
	wSymBtn     widget.Clickable
	btnAddSec   widget.Clickable

	// Airfoil tab
	afPresetClicks []widget.Clickable
	slAfThick      widget.Float
	slAfCamber     widget.Float
	afThickPct     float64
	afCamberPct    float64

	// Moving tab (Kinematics rig sliders)
	btnAnimate  widget.Clickable
	btnResetRig widget.Clickable
	slGear      widget.Float
	slFlap      widget.Float
	slAil       widget.Float
	slElev      widget.Float
	slRud       widget.Float
	slBay       widget.Float
	slCanopy    widget.Float
	slTVC       widget.Float

	// Paint tab
	presetClicks [6]widget.Clickable
	matFusBtn    widget.Clickable
	matWingBtn   widget.Clickable
	matTailBtn   widget.Clickable
	decalClicks  [5]widget.Clickable
	btnClrDecals widget.Clickable
}

func (p *PropertyInspectorPanel) ID() dock.PanelID { return "property_inspector" }

func (p *PropertyInspectorPanel) Title() string { return "Properties" }

var airfoilPresets = []struct {
	label  string
	spec   model.AirfoilSpec
	thick  float64
	camber float64
}{
	{"NACA 0012", model.AirfoilSpec{Type: "naca4", Code: "0012"}, 12, 0},
	{"NACA 2412", model.AirfoilSpec{Type: "naca4", Code: "2412"}, 12, 2},
	{"NACA 4412", model.AirfoilSpec{Type: "naca4", Code: "4412"}, 12, 4},
	{"NACA 23012", model.AirfoilSpec{Type: "naca5", Code: "23012"}, 12, 1.8},
	{"NACA 23112 (Reflex)", model.AirfoilSpec{Type: "naca5", Code: "23112"}, 12, 1.8},
	{"NACA 24112 (Reflex)", model.AirfoilSpec{Type: "naca5", Code: "24112"}, 12, 2.0},
	{"NACA 64A004", model.AirfoilSpec{Type: "naca6", Code: "64A004"}, 4, 0},
	{"SC(2)-0714", model.AirfoilSpec{Type: "sc2", Code: "SC(2)-0714"}, 14, 2.5},
	{"CST 12%", model.AirfoilSpec{Type: "cst", Code: "CST-12", UpperCST: []float64{0.18, 0.22, 0.16}, LowerCST: []float64{-0.18, -0.14, -0.10}}, 12, 1.2},
	{"Biconvex 4%", model.AirfoilSpec{Type: "biconvex", Code: "04"}, 4, 0},
	{"Diamond 4%", model.AirfoilSpec{Type: "diamond", Code: "04"}, 4, 0},
}

func (p *PropertyInspectorPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if len(p.afPresetClicks) < len(airfoilPresets) {
		p.afPresetClicks = make([]widget.Clickable, len(airfoilPresets))
	}
	if p.afThickPct == 0 {
		p.afThickPct = 8.0
	}
	if p.embeddedTree == nil {
		p.embeddedTree = &ComponentTreePanel{ctrl: p.ctrl}
	}
	if !p.ctrl.CompactModel && p.tab < 0 {
		p.tab = 0
	}
	m := p.ctrl.Store.Snapshot()
	p.list.Axis = layout.Vertical

	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if p.ctrl.CompactModel {
						activeIdx := p.tab + 1 // -1->0(Parts), 0->1(Shape), 1->2(Airfoil), 2->3(Moving), 3->4(Paint)
						return components.SegmentedControlFull(gtx, th, []string{"Parts", "Shape", "Airfoil", "Moving", "Paint"}, activeIdx, p.compactClicks[:], func(idx int) {
							p.tab = idx - 1
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					}
					return components.SegmentedControlFull(gtx, th, []string{"Shape", "Airfoil", "Moving", "Paint"}, p.tab, p.tabClicks[:], func(idx int) {
						p.tab = idx
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if p.ctrl.CompactModel && p.tab == -1 {
					return p.embeddedTree.Layout(gtx, th)
				}
				var rows []layout.FlexChild
				switch p.tab {
				case 1:
					rows = p.airfoilTabRows(gtx, th, m)
				case 2:
					rows = p.movingTabRows(gtx, th)
				case 3:
					rows = p.paintTabRows(gtx, th)
				default:
					rows = p.shapeTabRows(gtx, th, m)
				}
				return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows[i])
					})
				})
			}),
		)
	})
}
