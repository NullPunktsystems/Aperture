package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/gongjang-core/pkg/ui/components"
	"github.com/cinderflaer/gongjang-core/pkg/ui/dock"
	"github.com/cinderflaer/gongjang-core/pkg/ui/theme"
	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/gongjang-core/pkg/materials"
	"github.com/cinderflaer/gongjang-core/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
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
func (p *ComponentTreePanel) Title() string    { return "Airframe" }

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
					tone := components.ToneNominal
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
	slSpan    widget.Float
	slRootC   widget.Float
	slTipC    widget.Float
	slSweep   widget.Float
	slDih     widget.Float
	slTwist   widget.Float
	slOrigX   widget.Float
	slOrigZ   widget.Float
	slFusLen    widget.Float
	slFusRad    widget.Float
	slWallMM    widget.Float
	slRotX      widget.Float
	slRotY      widget.Float
	slRotZ      widget.Float
	resetRotBtn widget.Clickable
	wSymBtn     widget.Clickable
	btnAddSec widget.Clickable

	// Airfoil tab
	afPresetClicks [7]widget.Clickable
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
func (p *PropertyInspectorPanel) Title() string    { return "Properties" }

var airfoilPresets = []struct {
	label  string
	spec   model.AirfoilSpec
	thick  float64
	camber float64
}{
	{"NACA 0012", model.AirfoilSpec{Type: "naca4", Code: "0012"}, 12, 0},
	{"NACA 2412", model.AirfoilSpec{Type: "naca4", Code: "2412"}, 12, 2},
	{"NACA 4412", model.AirfoilSpec{Type: "naca4", Code: "4412"}, 12, 4},
	{"NACA 64A004", model.AirfoilSpec{Type: "naca6", Code: "64A004"}, 4, 0},
	{"SC(2)-0714", model.AirfoilSpec{Type: "sc2", Code: "SC(2)-0714"}, 14, 2.5},
	{"Biconvex 4%", model.AirfoilSpec{Type: "biconvex", Code: "04"}, 4, 0},
	{"Diamond 4%", model.AirfoilSpec{Type: "diamond", Code: "04"}, 4, 0},
}

func (p *PropertyInspectorPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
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

func (p *PropertyInspectorPanel) shapeTabRows(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) []layout.FlexChild {
	massSt := p.ctrl.LiveMass
	aero := p.ctrl.LiveAero
	sm := 8.0
	if aero.CLAlpha > 0.2 {
		sm = -aero.CmAlpha / aero.CLAlpha * 100.0
	}

	rows := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 2, []components.KPI{
				{Label: "Mass", Value: th.FormatMass(massSt.MassKg)},
				{Label: "Wingspan", Value: th.FormatLength(m.Ref.BRef)},
				{Label: "CG X", Value: th.FormatLength(massSt.CGCAD.X)},
				{Label: "Static Margin", Value: fmt.Sprintf("%.1f%%", sm)},
			})
		}),
	}

	sel := int(p.ctrl.SelectedComp)
	nFus := len(m.Geometry.Fuselages)
	if sel >= 1 && sel <= nFus {
		fIdx := sel - 1
		f := m.Geometry.Fuselages[fIdx]
		fLen := 12.0
		maxRad := 0.8
		if len(f.Sections) >= 2 {
			fLen = f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX
		}
		for _, s := range f.Sections {
			if s.Width*0.5 > maxRad {
				maxRad = s.Width * 0.5
			}
		}
		components.SetSliderNorm(&p.slFusLen, fLen, 3.0, 40.0)
		components.SetSliderNorm(&p.slFusRad, maxRad, 0.2, 4.0)

		curWallMM := f.EffectiveWallThicknessMM()
		dispWallMM := curWallMM
		wallLbl := fmt.Sprintf("%.1f mm", curWallMM)
		if curWallMM <= 0 {
			dispWallMM = 8.0
			wallLbl = "Auto (8.0 mm)"
		}
		components.SetSliderNorm(&p.slWallMM, dispWallMM, 1.5, 80.0)
		components.SetSliderNorm(&p.slRotX, f.RotationDeg.X, -180.0, 180.0)
		components.SetSliderNorm(&p.slRotY, f.RotationDeg.Y, -180.0, 180.0)
		components.SetSliderNorm(&p.slRotZ, f.RotationDeg.Z, -180.0, 180.0)

		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, shortComponentName(f.Name), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Length", th.FormatLength(fLen), &p.slFusLen, 3.0, 40.0)
						if ch {
							p.setFuselageLength(fIdx, components.SliderValue(&p.slFusLen, 3.0, 40.0))
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Max Radius", th.FormatLength(maxRad), &p.slFusRad, 0.2, 4.0)
						if ch {
							p.setFuselageRadius(fIdx, components.SliderValue(&p.slFusRad, 0.2, 4.0))
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Wall / Skin", wallLbl, &p.slWallMM, 1.5, 80.0)
						if ch {
							p.ctrl.SetFuselageWallThicknessMM(fIdx, components.SliderValue(&p.slWallMM, 1.5, 80.0))
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Roll X", fmt.Sprintf("%+.1f°", f.RotationDeg.X), &p.slRotX, -180.0, 180.0)
						if ch {
							next := f.RotationDeg
							next.X = components.SliderValue(&p.slRotX, -180.0, 180.0)
							p.ctrl.SetFuselageRotation(fIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Pitch Y", fmt.Sprintf("%+.1f°", f.RotationDeg.Y), &p.slRotY, -180.0, 180.0)
						if ch {
							next := f.RotationDeg
							next.Y = components.SliderValue(&p.slRotY, -180.0, 180.0)
							p.ctrl.SetFuselageRotation(fIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Yaw Z", fmt.Sprintf("%+.1f°", f.RotationDeg.Z), &p.slRotZ, -180.0, 180.0)
						if ch {
							next := f.RotationDeg
							next.Z = components.SliderValue(&p.slRotZ, -180.0, 180.0)
							p.ctrl.SetFuselageRotation(fIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.CompactActionButton(gtx, th, &p.resetRotBtn, "Reset Rot", false, th.Pal.TextSecondary, func() {
								p.ctrl.SetFuselageRotation(fIdx, math3d.Vec3{})
							})
						})
					}),
				)
			})
		}))
		return rows
	}

	// Wing sculptor (selected wing or main wing)
	wIdx := 0
	if sel > nFus && sel-nFus-1 < len(m.Geometry.Wings) {
		wIdx = sel - nFus - 1
	}
	if wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) >= 2 {
		w := m.Geometry.Wings[wIdx]
		s0 := w.Sections[0]
		sLast := w.Sections[len(w.Sections)-1]
		sweepDeg := s0.SweepRad * 180 / math.Pi
		dihDeg := sLast.Dihedral * 180 / math.Pi
		twistDeg := sLast.TwistRad * 180 / math.Pi

		components.SetSliderNorm(&p.slSpan, sLast.SpanY, 0.6, 25.0)
		components.SetSliderNorm(&p.slRootC, s0.Chord, 0.4, 12.0)
		components.SetSliderNorm(&p.slTipC, sLast.Chord, 0.2, 8.0)
		components.SetSliderNorm(&p.slSweep, sweepDeg, -20.0, 68.0)
		components.SetSliderNorm(&p.slDih, dihDeg, -15.0, 90.0)
		components.SetSliderNorm(&p.slTwist, twistDeg, -12.0, 12.0)
		curSkinMM := w.EffectiveSkinThicknessMM()
		dispSkinMM := curSkinMM
		skinLbl := fmt.Sprintf("%.1f mm", curSkinMM)
		if curSkinMM <= 0 {
			dispSkinMM = 8.0
			skinLbl = "Auto (8.0 mm)"
		}
		components.SetSliderNorm(&p.slOrigX, w.OriginCAD.X, 0.0, 25.0)
		components.SetSliderNorm(&p.slOrigZ, w.OriginCAD.Z, -3.0, 3.0)
		components.SetSliderNorm(&p.slWallMM, dispSkinMM, 1.5, 80.0)
		components.SetSliderNorm(&p.slRotX, w.RotationDeg.X, -180.0, 180.0)
		components.SetSliderNorm(&p.slRotY, w.RotationDeg.Y, -180.0, 180.0)
		components.SetSliderNorm(&p.slRotZ, w.RotationDeg.Z, -180.0, 180.0)

		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, shortComponentName(w.Name), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Semi-Span", th.FormatLength(sLast.SpanY), &p.slSpan, 0.6, 25.0)
						if ch {
							v := components.SliderValue(&p.slSpan, 0.6, 25.0)
							p.editWing(wIdx, "Span", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].SpanY = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Root Chord", th.FormatLength(s0.Chord), &p.slRootC, 0.4, 12.0)
						if ch {
							v := components.SliderValue(&p.slRootC, 0.4, 12.0)
							p.editWing(wIdx, "Root Chord", func(ws *model.WingSpec) { ws.Sections[0].Chord = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Tip Chord", th.FormatLength(sLast.Chord), &p.slTipC, 0.2, 8.0)
						if ch {
							v := components.SliderValue(&p.slTipC, 0.2, 8.0)
							p.editWing(wIdx, "Tip Chord", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].Chord = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Sweep", fmt.Sprintf("%.1f deg", sweepDeg), &p.slSweep, -20.0, 68.0)
						if ch {
							rad := components.SliderValue(&p.slSweep, -20.0, 68.0) * math.Pi / 180.0
							p.editWing(wIdx, "Sweep", func(ws *model.WingSpec) {
								for i := range ws.Sections {
									ws.Sections[i].SweepRad = rad
								}
							})
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Dihedral", fmt.Sprintf("%.1f deg", dihDeg), &p.slDih, -15.0, 90.0)
						if ch {
							rad := components.SliderValue(&p.slDih, -15.0, 90.0) * math.Pi / 180.0
							p.editWing(wIdx, "Dihedral", func(ws *model.WingSpec) {
								for i := range ws.Sections {
									ws.Sections[i].Dihedral = rad
								}
							})
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Tip Twist", fmt.Sprintf("%+.1f deg", twistDeg), &p.slTwist, -12.0, 12.0)
						if ch {
							rad := components.SliderValue(&p.slTwist, -12.0, 12.0) * math.Pi / 180.0
							p.editWing(wIdx, "Twist", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].TwistRad = rad })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Position X", th.FormatLength(w.OriginCAD.X), &p.slOrigX, 0.0, 25.0)
						if ch {
							v := components.SliderValue(&p.slOrigX, 0.0, 25.0)
							p.editWing(wIdx, "Position X", func(ws *model.WingSpec) { ws.OriginCAD.X = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Position Z", th.FormatLength(w.OriginCAD.Z), &p.slOrigZ, -3.0, 3.0)
						if ch {
							v := components.SliderValue(&p.slOrigZ, -3.0, 3.0)
							p.editWing(wIdx, "Position Z", func(ws *model.WingSpec) { ws.OriginCAD.Z = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Skin Gauge", skinLbl, &p.slWallMM, 1.5, 80.0)
						if ch {
							p.ctrl.SetWingSkinThicknessMM(wIdx, components.SliderValue(&p.slWallMM, 1.5, 80.0))
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Roll X", fmt.Sprintf("%+.1f°", w.RotationDeg.X), &p.slRotX, -180.0, 180.0)
						if ch {
							next := w.RotationDeg
							next.X = components.SliderValue(&p.slRotX, -180.0, 180.0)
							p.ctrl.SetWingRotation(wIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Pitch Y", fmt.Sprintf("%+.1f°", w.RotationDeg.Y), &p.slRotY, -180.0, 180.0)
						if ch {
							next := w.RotationDeg
							next.Y = components.SliderValue(&p.slRotY, -180.0, 180.0)
							p.ctrl.SetWingRotation(wIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Yaw Z", fmt.Sprintf("%+.1f°", w.RotationDeg.Z), &p.slRotZ, -180.0, 180.0)
						if ch {
							next := w.RotationDeg
							next.Z = components.SliderValue(&p.slRotZ, -180.0, 180.0)
							p.ctrl.SetWingRotation(wIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.CompactActionButton(gtx, th, &p.resetRotBtn, "Reset Rot", false, th.Pal.TextSecondary, func() {
								p.ctrl.SetWingRotation(wIdx, math3d.Vec3{})
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							symLbl := "Symmetric: Off"
							if w.Symmetric {
								symLbl = "Symmetric: On"
							}
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return components.ActionButton(gtx, th, &p.wSymBtn, symLbl, w.Symmetric, color.NRGBA{}, func() {
											p.editWing(wIdx, "Symmetric", func(ws *model.WingSpec) { ws.Symmetric = !ws.Symmetric })
										})
									})
								}),
								layout.Flexed(0.85, func(gtx layout.Context) layout.Dimensions {
									return components.ActionButton(gtx, th, &p.btnAddSec, "+ Split", false, color.NRGBA{}, func() {
										p.editWing(wIdx, "Split Section", func(ws *model.WingSpec) {
											n := len(ws.Sections)
											if n >= 2 {
												a, b := ws.Sections[n-2], ws.Sections[n-1]
												mid := a
												mid.SpanY = 0.5 * (a.SpanY + b.SpanY)
												mid.Chord = 0.5 * (a.Chord + b.Chord)
												ws.Sections = append(ws.Sections[:n-1], mid, b)
											}
										})
									})
								}),
							)
						})
					}),
				)
			})
		}))
	}
	return rows
}

func (p *PropertyInspectorPanel) airfoilTabRows(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) []layout.FlexChild {
	wIdx := 0
	nFus := len(m.Geometry.Fuselages)
	if sel := int(p.ctrl.SelectedComp); sel > nFus && sel-nFus-1 < len(m.Geometry.Wings) {
		wIdx = sel - nFus - 1
	}
	activeCode := "2412"
	if wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) > 0 {
		if c := m.Geometry.Wings[wIdx].Sections[0].Airfoil.Code; c != "" {
			activeCode = c
		}
	}
	components.SetSliderNorm(&p.slAfThick, p.afThickPct, 3.0, 20.0)
	components.SetSliderNorm(&p.slAfCamber, p.afCamberPct, 0.0, 6.0)

	return []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Airfoil Profile ("+activeCode+")", func(gtx layout.Context) layout.Dimensions {
				h := gtx.Dp(unit.Dp(120))
				gtx.Constraints.Min.Y = h
				gtx.Constraints.Max.Y = h
				return drawAirfoilCanvas(gtx, th, p.afThickPct/100.0, p.afCamberPct/100.0)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Shape Parameters", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Thickness (t/c)", fmt.Sprintf("%.1f%%", p.afThickPct), &p.slAfThick, 3.0, 20.0)
						if ch {
							p.afThickPct = components.SliderValue(&p.slAfThick, 3.0, 20.0)
							code := fmt.Sprintf("%d4%02d", int(math.Round(p.afCamberPct)), int(math.Round(p.afThickPct)))
							p.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
								for i := range ws.Sections {
									ws.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
								}
							})
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Max Camber", fmt.Sprintf("%.1f%%", p.afCamberPct), &p.slAfCamber, 0.0, 6.0)
						if ch {
							p.afCamberPct = components.SliderValue(&p.slAfCamber, 0.0, 6.0)
							code := fmt.Sprintf("%d4%02d", int(math.Round(p.afCamberPct)), int(math.Round(p.afThickPct)))
							p.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
								for i := range ws.Sections {
									ws.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
								}
							})
						}
						return dims
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Airfoil Library", func(gtx layout.Context) layout.Dimensions {
				var rows []layout.FlexChild
				for i := 0; i < len(airfoilPresets); i += 2 {
					a := i
					b := i + 1
					rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							var cols []layout.FlexChild
							pa := airfoilPresets[a]
							cols = append(cols, toggleBtn(gtx, th, &p.afPresetClicks[a], pa.label, activeCode == pa.spec.Code, func() {
								p.afThickPct = pa.thick
								p.afCamberPct = pa.camber
								p.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
									for k := range ws.Sections {
										ws.Sections[k].Airfoil = pa.spec
									}
								})
							}))
							if b < len(airfoilPresets) {
								pb := airfoilPresets[b]
								cols = append(cols, toggleBtn(gtx, th, &p.afPresetClicks[b], pb.label, activeCode == pb.spec.Code, func() {
									p.afThickPct = pb.thick
									p.afCamberPct = pb.camber
									p.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
										for k := range ws.Sections {
											ws.Sections[k].Airfoil = pb.spec
										}
									})
								}))
							}
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
						})
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
			})
		}),
	}
}

func drawAirfoilCanvas(gtx layout.Context, th *theme.Theme, tc, camber float64) layout.Dimensions {
	sz := gtx.Constraints.Max
	if sz.X < 40 || sz.Y < 40 {
		return layout.Dimensions{Size: sz}
	}
	r := image.Rect(0, 0, sz.X, sz.Y)
	rr := clip.UniformRRect(r, gtx.Dp(unit.Dp(2)))
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	area := rr.Push(gtx.Ops)
	defer area.Pop()

	padX := float32(14)
	chordPx := float32(sz.X) - 2*padX
	cy := float32(sz.Y) * 0.54
	scaleY := chordPx * 0.9
	maxHalf := math.Max(tc*0.5+math.Abs(camber), 0.08)
	if maxScaleY := float32(sz.Y) * 0.42 / float32(maxHalf); scaleY > maxScaleY {
		scaleY = maxScaleY
	}

	// Chord line
	var ch clip.Path
	ch.Begin(gtx.Ops)
	ch.MoveTo(f32.Pt(padX, cy))
	ch.LineTo(f32.Pt(padX+chordPx, cy))
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: ch.End(), Width: 1}.Op())

	nacaY := func(x float64) (yu, yl float64) {
		yt := 5.0 * tc * (0.2969*math.Sqrt(x) - 0.1260*x - 0.3516*x*x + 0.2843*x*x*x - 0.1015*x*x*x*x)
		yc := 0.0
		pPos := 0.4
		if camber > 0 {
			if x < pPos {
				yc = camber / (pPos * pPos) * (2*pPos*x - x*x)
			} else {
				yc = camber / ((1 - pPos) * (1 - pPos)) * ((1 - 2*pPos) + 2*pPos*x - x*x)
			}
		}
		return yc + yt, yc - yt
	}

	var prof clip.Path
	prof.Begin(gtx.Ops)
	const N = 40
	for i := 0; i <= N; i++ {
		beta := float64(i) * math.Pi / N
		x := 0.5 * (1 - math.Cos(beta))
		yu, _ := nacaY(x)
		pt := f32.Pt(padX+float32(x)*chordPx, cy-float32(yu)*scaleY)
		if i == 0 {
			prof.MoveTo(pt)
		} else {
			prof.LineTo(pt)
		}
	}
	for i := N; i >= 0; i-- {
		beta := float64(i) * math.Pi / N
		x := 0.5 * (1 - math.Cos(beta))
		_, yl := nacaY(x)
		prof.LineTo(f32.Pt(padX+float32(x)*chordPx, cy-float32(yl)*scaleY))
	}
	prof.Close()
	paint.FillShape(gtx.Ops, th.Pal.TextPrimary, clip.Stroke{Path: prof.End(), Width: 1.8}.Op())
	return layout.Dimensions{Size: sz}
}

func (p *PropertyInspectorPanel) movingTabRows(gtx layout.Context, th *theme.Theme) []layout.FlexChild {
	c := p.ctrl
	components.SetSliderNorm(&p.slGear, c.GearDeploy01*100.0, 0, 100)
	components.SetSliderNorm(&p.slFlap, c.FlapDeg, 0, 40)
	components.SetSliderNorm(&p.slAil, c.AileronDeg, -25, 25)
	components.SetSliderNorm(&p.slElev, c.ElevatorDeg, -25, 25)
	components.SetSliderNorm(&p.slRud, c.RudderDeg, -30, 30)
	components.SetSliderNorm(&p.slBay, c.BayDoorDeg, 0, 95)
	components.SetSliderNorm(&p.slCanopy, c.CanopyDeg, 0, 48)
	components.SetSliderNorm(&p.slTVC, c.TVCPitchDeg, -20, 20)

	// Live aerodynamic & RCS impact deltas computed by pkg/kinematics
	d := c.LiveKinDeltas
	dCD0 := d.DeltaCD0
	dCLMax := d.DeltaCLMax
	dRCS := d.DeltaRCSdB

	animLbl := "Animate Cycle"
	if c.Animating {
		animLbl = "Stop Cycle"
	}

	return []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				toggleBtn(gtx, th, &p.btnAnimate, animLbl, c.Animating, func() {
					c.Animating = !c.Animating
					c.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
				}),
				toolBtn(gtx, th, &p.btnResetRig, "Reset All", func() {
					c.GearDeploy01 = 0
					c.FlapDeg = 0
					c.AileronDeg = 0
					c.ElevatorDeg = 0
					c.RudderDeg = 0
					c.BayDoorDeg = 0
					c.CanopyDeg = 0
					c.TVCPitchDeg = 0
					c.Animating = false
					c.RebuildScene()
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			rcsTone := components.ToneNominal
			if dRCS > 5.0 {
				rcsTone = components.ToneCaution
			}
			clashTone := components.ToneNominal
			clashBadge := "CLEAR"
			if len(c.LiveClashes) > 0 {
				clashTone = components.ToneCritical
				clashBadge = "CLASH"
			}
			return components.KPIGrid(gtx, th, 2, []components.KPI{
				{Label: "Delta CD0", Value: fmt.Sprintf("%+.4f", dCD0)},
				{Label: "Delta CL_max", Value: fmt.Sprintf("%+.2f", dCLMax)},
				{Label: "Delta RCS", Value: fmt.Sprintf("+%.1f dB", dRCS), Badge: "LIVE", Tone: rcsTone},
				{Label: "Clearance", Value: fmt.Sprintf("%d Clashes", len(c.LiveClashes)), Badge: clashBadge, Tone: clashTone},
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Control Surfaces", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Flaps", fmt.Sprintf("%.0f deg", c.FlapDeg), &p.slFlap, 0, 40)
						if ch {
							c.FlapDeg = components.SliderValue(&p.slFlap, 0, 40)
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Ailerons", fmt.Sprintf("%+.0f deg", c.AileronDeg), &p.slAil, -25, 25)
						if ch {
							c.AileronDeg = components.SliderValue(&p.slAil, -25, 25)
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Elevators", fmt.Sprintf("%+.0f deg", c.ElevatorDeg), &p.slElev, -25, 25)
						if ch {
							c.ElevatorDeg = components.SliderValue(&p.slElev, -25, 25)
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Rudder", fmt.Sprintf("%+.0f deg", c.RudderDeg), &p.slRud, -30, 30)
						if ch {
							c.RudderDeg = components.SliderValue(&p.slRud, -30, 30)
							c.RebuildScene()
						}
						return dims
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Mechanisms & Propulsion", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Landing Gear", fmt.Sprintf("%.0f%%", c.GearDeploy01*100), &p.slGear, 0, 100)
						if ch {
							c.GearDeploy01 = components.SliderValue(&p.slGear, 0, 100) / 100.0
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Weapons Bay", fmt.Sprintf("%.0f deg", c.BayDoorDeg), &p.slBay, 0, 95)
						if ch {
							c.BayDoorDeg = components.SliderValue(&p.slBay, 0, 95)
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "Canopy", fmt.Sprintf("%.0f deg", c.CanopyDeg), &p.slCanopy, 0, 48)
						if ch {
							c.CanopyDeg = components.SliderValue(&p.slCanopy, 0, 48)
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ch := components.SliderRow(gtx, th, "TVC Nozzle Pitch", fmt.Sprintf("%+.0f deg", c.TVCPitchDeg), &p.slTVC, -20, 20)
						if ch {
							c.TVCPitchDeg = components.SliderValue(&p.slTVC, -20, 20)
							c.RebuildScene()
						}
						return dims
					}),
				)
			})
		}),
	}
}

func (p *PropertyInspectorPanel) paintTabRows(gtx layout.Context, th *theme.Theme) []layout.FlexChild {
	liv := p.ctrl.ActiveLivery
	activeID := ""
	activeName := "Default"
	decalCount := 0
	fusMat, wingMat, tailMat := "Default", "Default", "Default"
	if liv != nil {
		activeID = liv.ID
		activeName = liv.Name
		decalCount = len(liv.Decals)
		if id := liv.ComponentMaterials["fuselage"]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				fusMat = mat.Name
			} else {
				fusMat = id
			}
		}
		if id := liv.ComponentMaterials["main_wing"]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				wingMat = mat.Name
			} else {
				wingMat = id
			}
		}
		if id := liv.ComponentMaterials["vstab"]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				tailMat = mat.Name
			} else {
				tailMat = id
			}
		}
	}

	presets := [6]struct{ id, lbl string }{
		{"have_glass_v", "Have Glass V"},
		{"compass_ghost", "Compass Ghost"},
		{"raptor_metallic", "Raptor LO"},
		{"nasa_flight_test", "Flight-Test"},
		{"factory_primer", "Primer"},
		{"commercial_airline", "Airline"},
	}

	return []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Livery ("+activeName+")", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								toggleBtn(gtx, th, &p.presetClicks[0], presets[0].lbl, activeID == presets[0].id, func() { p.ctrl.ApplyLiveryPreset(presets[0].id) }),
								toggleBtn(gtx, th, &p.presetClicks[1], presets[1].lbl, activeID == presets[1].id, func() { p.ctrl.ApplyLiveryPreset(presets[1].id) }),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								toggleBtn(gtx, th, &p.presetClicks[2], presets[2].lbl, activeID == presets[2].id, func() { p.ctrl.ApplyLiveryPreset(presets[2].id) }),
								toggleBtn(gtx, th, &p.presetClicks[3], presets[3].lbl, activeID == presets[3].id, func() { p.ctrl.ApplyLiveryPreset(presets[3].id) }),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							toggleBtn(gtx, th, &p.presetClicks[4], presets[4].lbl, activeID == presets[4].id, func() { p.ctrl.ApplyLiveryPreset(presets[4].id) }),
							toggleBtn(gtx, th, &p.presetClicks[5], presets[5].lbl, activeID == presets[5].id, func() { p.ctrl.ApplyLiveryPreset(presets[5].id) }),
						)
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Component Materials", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								toolBtn(gtx, th, &p.matFusBtn, "Fuselage: "+fusMat, func() { p.ctrl.CycleComponentMaterial("fuselage") }),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								toolBtn(gtx, th, &p.matWingBtn, "Wing: "+wingMat, func() { p.ctrl.CycleComponentMaterial("main_wing") }),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							toolBtn(gtx, th, &p.matTailBtn, "Tail: "+tailMat, func() { p.ctrl.CycleComponentMaterial("vstab") }),
						)
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, fmt.Sprintf("Markings & Logos (%d)", decalCount), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								toolBtn(gtx, th, &p.decalClicks[0], "+ Star", func() { p.ctrl.AddLiveryDecal(livery.DecalStarAndBarsLowVis) }),
								toolBtn(gtx, th, &p.decalClicks[1], "+ Roundel", func() { p.ctrl.AddLiveryDecal(livery.DecalRoundelTactical) }),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								toolBtn(gtx, th, &p.decalClicks[2], "+ Chevron", func() { p.ctrl.AddLiveryDecal(livery.DecalTailChevron) }),
								toolBtn(gtx, th, &p.decalClicks[3], "+ Intake", func() { p.ctrl.AddLiveryDecal(livery.DecalDangerIntake) }),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							accentBtn(gtx, th, &p.decalClicks[4], "+ Custom Logo", th.Pal.AccentPrimary, func() { p.ctrl.AddLiveryDecal(livery.DecalCustomPNGLogo) }),
							toolBtn(gtx, th, &p.btnClrDecals, "Clear", func() { p.ctrl.ClearLiveryDecals() }),
						)
					}),
				)
			})
		}),
	}
}

func (p *PropertyInspectorPanel) editWing(wIdx int, field string, mut func(*model.WingSpec)) {
	cur := p.ctrl.Store.Snapshot()
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	updated := cloneWingSpec(orig)
	mut(&updated)

	oldBRef := cur.Ref.BRef
	newBRef := oldBRef
	if updated.Role == "main_wing" && len(updated.Sections) >= 2 {
		semi := updated.OriginCAD.Y + updated.Sections[len(updated.Sections)-1].SpanY
		if updated.Symmetric {
			newBRef = 2.0 * semi
		} else {
			newBRef = semi
		}
	}

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-wing-%d-%s", wIdx, field),
		Desc:  fmt.Sprintf("Edit %s %s", orig.Name, field),
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(updated)
				m.Ref.BRef = newBRef
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(orig)
				m.Ref.BRef = oldBRef
			}
			return nil
		},
	}
	_ = p.ctrl.CommitEditInteractive(cmd)
}

func (p *PropertyInspectorPanel) setFuselageLength(fIdx int, newLen float64) {
	cur := p.ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || len(cur.Geometry.Fuselages[fIdx].Sections) < 2 {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	x0 := updated.Sections[0].StationX
	oldLen := math.Max(updated.Sections[len(updated.Sections)-1].StationX-x0, 1.0)
	scale := math.Max(2.0, newLen) / oldLen
	for i := range updated.Sections {
		updated.Sections[i].StationX = x0 + (updated.Sections[i].StationX-x0)*scale
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-fus-len-%d", fIdx),
		Desc:  fmt.Sprintf("Set %s length to %.2fm", orig.Name, newLen),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	_ = p.ctrl.CommitEditInteractive(cmd)
}

func (p *PropertyInspectorPanel) setFuselageRadius(fIdx int, newR float64) {
	cur := p.ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	maxR := 0.2
	for _, s := range updated.Sections {
		if s.Width*0.5 > maxR {
			maxR = s.Width * 0.5
		}
	}
	scale := math.Max(0.2, newR) / maxR
	for i := range updated.Sections {
		updated.Sections[i].Width *= scale
		updated.Sections[i].Height *= scale
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-fus-rad-%d", fIdx),
		Desc:  fmt.Sprintf("Set %s radius to %.2fm", orig.Name, newR),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	_ = p.ctrl.CommitEditInteractive(cmd)
}

func editFuselageStation(ctrl *app.Controller, fIdx, sIdx int, field string, mut func(*model.FuselageSection)) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || sIdx < 0 || sIdx >= len(cur.Geometry.Fuselages[fIdx].Sections) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	mut(&updated.Sections[sIdx])
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-sta-%d-%d-%s", fIdx, sIdx, field),
		Desc:  fmt.Sprintf("Edit %s station %d %s", orig.Name, sIdx+1, field),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	_ = ctrl.CommitEditInteractive(cmd)
}

func addFuselageStation(ctrl *app.Controller, fIdx, sIdx int) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || len(cur.Geometry.Fuselages[fIdx].Sections) < 2 {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	n := len(updated.Sections)
	if sIdx >= n-1 {
		sIdx = n - 2
	}
	a, b := updated.Sections[sIdx], updated.Sections[sIdx+1]
	mid := model.FuselageSection{
		StationX: 0.5 * (a.StationX + b.StationX),
		CenterZ:  0.5 * (a.CenterZ + b.CenterZ),
		Width:    0.5 * (a.Width + b.Width),
		Height:   0.5 * (a.Height + b.Height),
		Shape:    "superellipse",
		ExpTop:   2.0,
		ExpBot:   2.0,
	}
	updated.Sections = append(updated.Sections[:sIdx+1], append([]model.FuselageSection{mid}, updated.Sections[sIdx+1:]...)...)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-sta-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Add station to %s", orig.Name),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err == nil {
		ctrl.ActiveStation = sIdx + 1
	}
}

func deleteFuselageStation(ctrl *app.Controller, fIdx, sIdx int) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || len(cur.Geometry.Fuselages[fIdx].Sections) <= 3 {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	if sIdx <= 0 || sIdx >= len(updated.Sections)-1 {
		return
	}
	updated.Sections = append(updated.Sections[:sIdx], updated.Sections[sIdx+1:]...)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("del-sta-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Remove station %d from %s", sIdx+1, orig.Name),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err == nil {
		if ctrl.ActiveStation >= len(updated.Sections) {
			ctrl.ActiveStation = len(updated.Sections) - 1
		}
	}
}

func cloneWingSpec(w model.WingSpec) model.WingSpec {
	cp := w
	cp.Sections = append([]model.WingSection(nil), w.Sections...)
	return cp
}

func cloneFuselageSpec(f model.FuselageSpec) model.FuselageSpec {
	cp := f
	cp.Sections = make([]model.FuselageSection, len(f.Sections))
	for i, sec := range f.Sections {
		cp.Sections[i] = cloneFuselageSection(sec)
	}
	return cp
}

func computeQuickReqSummary(ctrl *app.Controller) (passed, total int) {
	rep := evaluateLivePLM(ctrl)
	return rep.PassedCount, rep.TotalCount
}

func shortComponentName(name string) string {
	s := strings.TrimSpace(name)
	if idx := strings.Index(s, " ("); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if len(s) > 24 {
		s = strings.TrimSpace(s[:22]) + "…"
	}
	return s
}
