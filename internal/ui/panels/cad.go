package panels

import (
	"fmt"
	"image"
	"math"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/livery"
	"github.com/cinderflaer/aerosym/pkg/materials"
	"github.com/cinderflaer/aerosym/pkg/math3d"
	"github.com/cinderflaer/aerosym/pkg/model"
)

// ComponentTreePanel displays the interactive parametric aircraft component hierarchy
// with click-to-select (3D amber highlight) and reversible CAD add/delete commands.
type ComponentTreePanel struct {
	ctrl       *app.Controller
	btnAddWing widget.Clickable
	btnAddCan  widget.Clickable
	btnAddVT   widget.Clickable
	btnAddFus  widget.Clickable
	btnDelete  widget.Clickable
	itemClicks []widget.Clickable
	list       widget.List
}

func (p *ComponentTreePanel) ID() dock.PanelID { return "component_tree" }
func (p *ComponentTreePanel) Title() string    { return "Component Tree" }

func (p *ComponentTreePanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	m := p.ctrl.Store.Snapshot()
	totalItems := len(m.Geometry.Fuselages) + len(m.Geometry.Wings)
	if len(p.itemClicks) != totalItems {
		p.itemClicks = make([]widget.Clickable, totalItems)
	}
	p.list.Axis = layout.Vertical

	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, m.Meta.Name)
				lbl.TextSize = unit.Sp(11)
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, fmt.Sprintf("Rev %.12s | %d bodies, %d wings",
					string(m.Revision), len(m.Geometry.Fuselages), len(m.Geometry.Wings)))
				lbl.TextSize = unit.Sp(9)
				lbl.Color = th.Pal.TextSecondary
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
			}),
			// Row 1 of creation buttons
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						toolBtn(gtx, th, &p.btnAddWing, "+ Wing", func() { p.addWing("main_wing", "Wing", 4.0, 2.2, 1.0, 0.35, 0.05, true, math3d.Vec3{X: 6.0, Y: 0.6, Z: 0.0}) }),
						toolBtn(gtx, th, &p.btnAddCan, "+ Canard", func() { p.addWing("canard", "Canard", 1.8, 1.4, 0.55, 0.52, 0.0, true, math3d.Vec3{X: 3.0, Y: 0.55, Z: 0.1}) }),
						toolBtn(gtx, th, &p.btnAddVT, "+ VTail", func() { p.addWing("vstab", "Vertical Tail", 2.4, 2.0, 0.7, 0.60, math.Pi/2, false, math3d.Vec3{X: 11.2, Y: 0.0, Z: 0.55}) }),
					)
				})
			}),
			// Row 2: + Fuselage and Delete
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						toolBtn(gtx, th, &p.btnAddFus, "+ Fuselage", func() { p.addFuselage() }),
						accentBtn(gtx, th, &p.btnDelete, "Delete", th.Pal.StatusCritical, func() { p.deleteSelected() }),
					)
				})
			}),
			// Clickable component list
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return p.list.Layout(gtx, totalItems, func(gtx layout.Context, i int) layout.Dimensions {
					compID := uint32(i + 1)
					isSelected := p.ctrl.SelectedComp == compID
					var label string
					if i < len(m.Geometry.Fuselages) {
						f := m.Geometry.Fuselages[i]
						label = fmt.Sprintf("[Body] %s (%d stns)", f.Name, len(f.Sections))
					} else {
						w := m.Geometry.Wings[i-len(m.Geometry.Fuselages)]
						symTag := "1x"
						if w.Symmetric {
							symTag = "sym"
						}
						label = fmt.Sprintf("[Wing] %s (%s, %s)", w.Name, w.Role, symTag)
					}

					for p.itemClicks[i].Clicked(gtx) {
						p.ctrl.SelectedComp = compID
						p.ctrl.RebuildScene()
						p.ctrl.MarkDirty(app.DirtyLayout)
					}

					return p.itemClicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							if isSelected {
								paint.FillShape(gtx.Ops, th.Pal.SelectionCAD, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(20)))}.Op())
							}
							return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, label)
								lbl.TextSize = unit.Sp(10)
								if isSelected {
									lbl.Color = th.Pal.BgCanvas
								} else {
									lbl.Color = th.Pal.TextPrimary
								}
								return lbl.Layout(gtx)
							})
						})
					})
				})
			}),
		)
	})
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
	if err := p.ctrl.CommitEdit(cmd); err == nil {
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
		Name: fmt.Sprintf("Pod/Fuselage %d", idx),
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
	if err := p.ctrl.CommitEdit(cmd); err == nil {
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
			return // preserve at least 1 fuselage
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
		if err := p.ctrl.CommitEdit(cmd); err == nil {
			p.ctrl.SelectedComp = 0
			p.ctrl.RebuildScene()
		}
		return
	}
	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) || len(cur.Geometry.Wings) <= 1 {
		return // preserve at least 1 lifting surface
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
	if err := p.ctrl.CommitEdit(cmd); err == nil {
		p.ctrl.SelectedComp = 0
		p.ctrl.RebuildScene()
	}
}

// PropertyInspectorPanel displays live unit-formatted geometry, mass/CG/MAC, Undo/Redo,
// interactive precision engineering steppers, AND the Materials & Livery Designer tab.
type PropertyInspectorPanel struct {
	ctrl     *app.Controller
	tab      int // 0=Inspector, 1=Materials & Livery
	btnTab0  widget.Clickable
	btnTab1  widget.Clickable
	btnUndo  widget.Clickable
	btnRedo  widget.Clickable
	list     widget.List

	// Livery & Material Designer controls
	presetClicks [6]widget.Clickable
	matFusBtn    widget.Clickable
	matWingBtn   widget.Clickable
	matTailBtn   widget.Clickable
	decalClicks  [5]widget.Clickable
	btnClrDecals widget.Clickable

	// Wing steppers
	wSpanDec, wSpanInc   widget.Clickable
	wRootDec, wRootInc   widget.Clickable
	wTipDec, wTipInc     widget.Clickable
	wSwpDec, wSwpInc     widget.Clickable
	wDihDec, wDihInc     widget.Clickable
	wTwDec, wTwInc       widget.Clickable
	wOrigXDec, wOrigXInc widget.Clickable
	wOrigZDec, wOrigZInc widget.Clickable
	wSymBtn              widget.Clickable
	wAirfoilBtn          widget.Clickable

	// Fuselage steppers
	fLenDec, fLenInc widget.Clickable
	fRadDec, fRadInc widget.Clickable

	// Aircraft limit load stepper
	nzDec, nzInc widget.Clickable
}

func (p *PropertyInspectorPanel) ID() dock.PanelID { return "property_inspector" }
func (p *PropertyInspectorPanel) Title() string    { return "Inspector & Mass/CG" }

var airfoilPresets = []struct {
	label string
	spec  model.AirfoilSpec
}{
	{"NACA 0012", model.AirfoilSpec{Type: "naca4", Code: "0012"}},
	{"NACA 2412", model.AirfoilSpec{Type: "naca4", Code: "2412"}},
	{"NACA 64A004", model.AirfoilSpec{Type: "naca6", Code: "64A004"}},
	{"SC(2)-0714", model.AirfoilSpec{Type: "sc2", Code: "SC(2)-0714"}},
	{"Biconvex 4%", model.AirfoilSpec{Type: "biconvex", Code: "04"}},
}

func (p *PropertyInspectorPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	m := p.ctrl.Store.Snapshot()
	massSt := p.ctrl.LiveMass
	aero := p.ctrl.LiveAero

	sm := 0.08
	if aero.CLAlpha > 0.2 {
		sm = -aero.CmAlpha / aero.CLAlpha
	}
	npX := massSt.CGCAD.X + sm*math.Max(m.Ref.CRef, 0.5)

	rows := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toggleBtn(gtx, th, &p.btnTab0, "Inspector", p.tab == 0, func() { p.tab = 0; p.ctrl.MarkDirty(app.DirtyLayout) }),
					toggleBtn(gtx, th, &p.btnTab1, "Materials & Livery", p.tab == 1, func() { p.tab = 1; p.ctrl.MarkDirty(app.DirtyLayout) }),
				)
			})
		}),
	}

	if p.tab == 1 {
		rows = append(rows, p.liveryRows(gtx, th)...)
		p.list.Axis = layout.Vertical
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows[i])
			})
		})
	}

	rows = append(rows,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				toolBtn(gtx, th, &p.btnUndo, "Undo", func() { _ = p.ctrl.Undo() }),
				toolBtn(gtx, th, &p.btnRedo, "Redo", func() { _ = p.ctrl.Redo() }),
			)
		}),
		sectionHeader(gtx, th, "AIRCRAFT MASS / CG / REFERENCE"),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return textLinesPanel(gtx, th, []string{
				fmt.Sprintf("Mass: %s | S_ref: %.2f m^2", th.FormatMass(massSt.MassKg), m.Ref.SRef),
				fmt.Sprintf("Span: %s | MAC: %s", th.FormatLength(m.Ref.BRef), th.FormatLength(m.Ref.CRef)),
				fmt.Sprintf("CG X: %s | NP X: %s (SM %.1f%%)", th.FormatLength(massSt.CGCAD.X), th.FormatLength(npX), sm*100),
				fmt.Sprintf("Material: %s | FCS: %s", m.Structure.MaterialSpec, m.FCS.Architecture),
			})
		}),
		stepperRow(gtx, th, "Limit +Nz", fmt.Sprintf("+%.1fg", m.Structure.NLimitPos), &p.nzDec, &p.nzInc,
			func() { p.editLimitNz(-0.5) },
			func() { p.editLimitNz(0.5) },
		),
	)

	// Determine selected component (default to first wing if nothing selected)
	sel := int(p.ctrl.SelectedComp)
	nFus := len(m.Geometry.Fuselages)
	if sel >= 1 && sel <= nFus {
		fIdx := sel - 1
		f := m.Geometry.Fuselages[fIdx]
		fLen := 0.0
		maxRad := 0.0
		if len(f.Sections) >= 2 {
			fLen = f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX
		}
		for _, s := range f.Sections {
			if s.Width*0.5 > maxRad {
				maxRad = s.Width * 0.5
			}
		}
		rows = append(rows,
			sectionHeader(gtx, th, "SELECTED BODY: "+f.Name),
			stepperRow(gtx, th, "Length", th.FormatLength(fLen), &p.fLenDec, &p.fLenInc,
				func() { p.editFuselageLength(fIdx, -0.5) },
				func() { p.editFuselageLength(fIdx, 0.5) },
			),
			stepperRow(gtx, th, "Max Radius", th.FormatLength(maxRad), &p.fRadDec, &p.fRadInc,
				func() { p.editFuselageRadius(fIdx, -0.1) },
				func() { p.editFuselageRadius(fIdx, 0.1) },
			),
		)
	} else {
		wIdx := 0
		if sel > nFus && sel-nFus-1 < len(m.Geometry.Wings) {
			wIdx = sel - nFus - 1
		}
		if wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) >= 2 {
			w := m.Geometry.Wings[wIdx]
			s0 := w.Sections[0]
			sLast := w.Sections[len(w.Sections)-1]
			afLabel := s0.Airfoil.Code
			if afLabel == "" {
				afLabel = s0.Airfoil.Type
			}
			if afLabel == "" {
				afLabel = "NACA 0012"
			}
			symText := "Symmetric: OFF"
			if w.Symmetric {
				symText = "Symmetric: ON"
			}
			rows = append(rows,
				sectionHeader(gtx, th, fmt.Sprintf("SELECTED WING: %s (%s)", w.Name, w.Role)),
				stepperRow(gtx, th, "Semi-Span", th.FormatLength(sLast.SpanY), &p.wSpanDec, &p.wSpanInc,
					func() { p.editWing(wIdx, "Span", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].SpanY = math.Max(0.5, ws.Sections[len(ws.Sections)-1].SpanY-0.5) }) },
					func() { p.editWing(wIdx, "Span", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].SpanY += 0.5 }) },
				),
				stepperRow(gtx, th, "Root Chord", th.FormatLength(s0.Chord), &p.wRootDec, &p.wRootInc,
					func() { p.editWing(wIdx, "Root Chord", func(ws *model.WingSpec) { ws.Sections[0].Chord = math.Max(0.3, ws.Sections[0].Chord-0.2) }) },
					func() { p.editWing(wIdx, "Root Chord", func(ws *model.WingSpec) { ws.Sections[0].Chord += 0.2 }) },
				),
				stepperRow(gtx, th, "Tip Chord", th.FormatLength(sLast.Chord), &p.wTipDec, &p.wTipInc,
					func() { p.editWing(wIdx, "Tip Chord", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].Chord = math.Max(0.15, ws.Sections[len(ws.Sections)-1].Chord-0.2) }) },
					func() { p.editWing(wIdx, "Tip Chord", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].Chord += 0.2 }) },
				),
				stepperRow(gtx, th, "Sweep", fmt.Sprintf("%.1f deg", s0.SweepRad*180/math.Pi), &p.wSwpDec, &p.wSwpInc,
					func() { p.editWingSweep(wIdx, -2.0*math.Pi/180.0) },
					func() { p.editWingSweep(wIdx, 2.0*math.Pi/180.0) },
				),
				stepperRow(gtx, th, "Dihedral", fmt.Sprintf("%.1f deg", sLast.Dihedral*180/math.Pi), &p.wDihDec, &p.wDihInc,
					func() { p.editWingDihedral(wIdx, -2.0*math.Pi/180.0) },
					func() { p.editWingDihedral(wIdx, 2.0*math.Pi/180.0) },
				),
				stepperRow(gtx, th, "Tip Twist", fmt.Sprintf("%.1f deg", sLast.TwistRad*180/math.Pi), &p.wTwDec, &p.wTwInc,
					func() { p.editWing(wIdx, "Twist", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].TwistRad -= math.Pi / 180.0 }) },
					func() { p.editWing(wIdx, "Twist", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].TwistRad += math.Pi / 180.0 }) },
				),
				stepperRow(gtx, th, "Origin X", th.FormatLength(w.OriginCAD.X), &p.wOrigXDec, &p.wOrigXInc,
					func() { p.editWing(wIdx, "Origin X", func(ws *model.WingSpec) { ws.OriginCAD.X -= 0.5 }) },
					func() { p.editWing(wIdx, "Origin X", func(ws *model.WingSpec) { ws.OriginCAD.X += 0.5 }) },
				),
				stepperRow(gtx, th, "Origin Z", th.FormatLength(w.OriginCAD.Z), &p.wOrigZDec, &p.wOrigZInc,
					func() { p.editWing(wIdx, "Origin Z", func(ws *model.WingSpec) { ws.OriginCAD.Z -= 0.2 }) },
					func() { p.editWing(wIdx, "Origin Z", func(ws *model.WingSpec) { ws.OriginCAD.Z += 0.2 }) },
				),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							toggleBtn(gtx, th, &p.wSymBtn, symText, w.Symmetric, func() {
								p.editWing(wIdx, "Symmetric", func(ws *model.WingSpec) { ws.Symmetric = !ws.Symmetric })
							}),
							toolBtn(gtx, th, &p.wAirfoilBtn, "Airfoil: "+afLabel, func() { p.cycleWingAirfoil(wIdx) }),
						)
					})
				}),
			)
		}
	}

	p.list.Axis = layout.Vertical
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows[i])
		})
	})
}

func (p *PropertyInspectorPanel) editLimitNz(delta float64) {
	cur := p.ctrl.Store.Snapshot()
	oldVal := cur.Structure.NLimitPos
	newVal := math.Max(2.0, math.Min(12.0, oldVal+delta))
	cmd := &model.FuncCommand{
		CmdID: "edit-nz",
		Desc:  fmt.Sprintf("Set Limit +Nz to +%.1fg", newVal),
		Paths: []string{"structure.n_limit_pos"},
		DoFn:  func(m *model.AircraftModel) error { m.Structure.NLimitPos = newVal; return nil },
		UndoFn: func(m *model.AircraftModel) error { m.Structure.NLimitPos = oldVal; return nil },
	}
	_ = p.ctrl.CommitEdit(cmd)
}

func (p *PropertyInspectorPanel) editWing(wIdx int, field string, mut func(*model.WingSpec)) {
	cur := p.ctrl.Store.Snapshot()
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	updated := cloneWingSpec(orig)
	mut(&updated)

	// Recompute reference span if editing main_wing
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
	_ = p.ctrl.CommitEdit(cmd)
}

func (p *PropertyInspectorPanel) editWingSweep(wIdx int, deltaRad float64) {
	p.editWing(wIdx, "Sweep", func(ws *model.WingSpec) {
		for i := range ws.Sections {
			ws.Sections[i].SweepRad = math.Max(-0.5, math.Min(1.25, ws.Sections[i].SweepRad+deltaRad))
		}
	})
}

func (p *PropertyInspectorPanel) editWingDihedral(wIdx int, deltaRad float64) {
	p.editWing(wIdx, "Dihedral", func(ws *model.WingSpec) {
		for i := range ws.Sections {
			ws.Sections[i].Dihedral = math.Max(-0.35, math.Min(math.Pi/2, ws.Sections[i].Dihedral+deltaRad))
		}
	})
}

func (p *PropertyInspectorPanel) cycleWingAirfoil(wIdx int) {
	cur := p.ctrl.Store.Snapshot()
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) || len(cur.Geometry.Wings[wIdx].Sections) == 0 {
		return
	}
	curCode := cur.Geometry.Wings[wIdx].Sections[0].Airfoil.Code
	nextIdx := 0
	for i, pr := range airfoilPresets {
		if pr.spec.Code == curCode {
			nextIdx = (i + 1) % len(airfoilPresets)
			break
		}
	}
	nextSpec := airfoilPresets[nextIdx].spec
	p.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
		for i := range ws.Sections {
			ws.Sections[i].Airfoil = nextSpec
		}
	})
}

func (p *PropertyInspectorPanel) editFuselageLength(fIdx int, deltaM float64) {
	cur := p.ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || len(cur.Geometry.Fuselages[fIdx].Sections) < 2 {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	x0 := updated.Sections[0].StationX
	oldLen := math.Max(updated.Sections[len(updated.Sections)-1].StationX-x0, 1.0)
	newLen := math.Max(2.0, oldLen+deltaM)
	scale := newLen / oldLen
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
	_ = p.ctrl.CommitEdit(cmd)
}

func (p *PropertyInspectorPanel) editFuselageRadius(fIdx int, deltaM float64) {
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
	newR := math.Max(0.2, maxR+deltaM)
	scale := newR / maxR
	for i := range updated.Sections {
		updated.Sections[i].Width *= scale
		updated.Sections[i].Height *= scale
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-fus-rad-%d", fIdx),
		Desc:  fmt.Sprintf("Set %s max radius to %.2fm", orig.Name, newR),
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
	_ = p.ctrl.CommitEdit(cmd)
}

func cloneWingSpec(w model.WingSpec) model.WingSpec {
	cp := w
	cp.Sections = append([]model.WingSection(nil), w.Sections...)
	return cp
}

func cloneFuselageSpec(f model.FuselageSpec) model.FuselageSpec {
	cp := f
	cp.Sections = append([]model.FuselageSection(nil), f.Sections...)
	return cp
}

func (p *PropertyInspectorPanel) liveryRows(gtx layout.Context, th *theme.Theme) []layout.FlexChild {
	liv := p.ctrl.ActiveLivery
	activeID := ""
	activeName := "Default"
	decalCount := 0
	fusMat, wingMat, tailMat := "default", "default", "default"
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
		sectionHeader(gtx, th, "LIVERY PRESETS ("+activeName+")"),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toggleBtn(gtx, th, &p.presetClicks[0], presets[0].lbl, activeID == presets[0].id, func() { p.ctrl.ApplyLiveryPreset(presets[0].id) }),
					toggleBtn(gtx, th, &p.presetClicks[1], presets[1].lbl, activeID == presets[1].id, func() { p.ctrl.ApplyLiveryPreset(presets[1].id) }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toggleBtn(gtx, th, &p.presetClicks[2], presets[2].lbl, activeID == presets[2].id, func() { p.ctrl.ApplyLiveryPreset(presets[2].id) }),
					toggleBtn(gtx, th, &p.presetClicks[3], presets[3].lbl, activeID == presets[3].id, func() { p.ctrl.ApplyLiveryPreset(presets[3].id) }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toggleBtn(gtx, th, &p.presetClicks[4], presets[4].lbl, activeID == presets[4].id, func() { p.ctrl.ApplyLiveryPreset(presets[4].id) }),
					toggleBtn(gtx, th, &p.presetClicks[5], presets[5].lbl, activeID == presets[5].id, func() { p.ctrl.ApplyLiveryPreset(presets[5].id) }),
				)
			})
		}),
		sectionHeader(gtx, th, "COMPONENT PBR MATERIALS (12 AMS SPECS)"),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toolBtn(gtx, th, &p.matFusBtn, "Fuselage: "+fusMat, func() { p.ctrl.CycleComponentMaterial("fuselage") }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toolBtn(gtx, th, &p.matWingBtn, "Wing: "+wingMat, func() { p.ctrl.CycleComponentMaterial("main_wing") }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toolBtn(gtx, th, &p.matTailBtn, "Tail: "+tailMat, func() { p.ctrl.CycleComponentMaterial("vstab") }),
				)
			})
		}),
		sectionHeader(gtx, th, fmt.Sprintf("MARKINGS & LOGOS (%d ACTIVE)", decalCount)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toolBtn(gtx, th, &p.decalClicks[0], "+ Low-Vis Star", func() { p.ctrl.AddLiveryDecal(livery.DecalStarAndBarsLowVis) }),
					toolBtn(gtx, th, &p.decalClicks[1], "+ Roundel", func() { p.ctrl.AddLiveryDecal(livery.DecalRoundelTactical) }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toolBtn(gtx, th, &p.decalClicks[2], "+ Tail Chevron", func() { p.ctrl.AddLiveryDecal(livery.DecalTailChevron) }),
					toolBtn(gtx, th, &p.decalClicks[3], "+ Intake Danger", func() { p.ctrl.AddLiveryDecal(livery.DecalDangerIntake) }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					accentBtn(gtx, th, &p.decalClicks[4], "+ AeroSym Custom Logo", th.Pal.AccentPrimary, func() { p.ctrl.AddLiveryDecal(livery.DecalCustomPNGLogo) }),
					accentBtn(gtx, th, &p.btnClrDecals, "Clear Decals", th.Pal.StatusCritical, func() { p.ctrl.ClearLiveryDecals() }),
				)
			})
		}),
	}
}
