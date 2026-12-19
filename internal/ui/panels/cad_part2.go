package panels

import (
	"fmt"
	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
)

func (p *PropertyInspectorPanel) shapeTabRows(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) []layout.FlexChild {
	aero, massSt := p.ctrl.LiveAeroMassSnapshot()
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
		components.SetSliderNorm(&p.slFusLen, fLen, MinInspectorDimM, 40.0)
		components.SetSliderNorm(&p.slFusRad, maxRad, MinInspectorDimM, 4.0)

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
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Length", th.FormatLength(fLen), &p.slFusLen, fLen, MinInspectorDimM, 40.0)
						if ev.Changed || ev.DragEnd {
							p.setFuselageLength(fIdx, ev.Value)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Radius", th.FormatLength(maxRad), &p.slFusRad, maxRad, MinInspectorDimM, 4.0)
						if ev.Changed || ev.DragEnd {
							p.setFuselageRadius(fIdx, ev.Value)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Wall / Skin", wallLbl, &p.slWallMM, dispWallMM, 1.5, 80.0)
						if ev.Changed || ev.DragEnd {
							p.ctrl.SetFuselageWallThicknessMM(fIdx, ev.Value)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Roll X", fmt.Sprintf("%+.1f°", f.RotationDeg.X), &p.slRotX, f.RotationDeg.X, -180.0, 180.0)
						if ev.Changed || ev.DragEnd {
							next := f.RotationDeg
							next.X = ev.Value
							p.ctrl.SetFuselageRotation(fIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Pitch Y", fmt.Sprintf("%+.1f°", f.RotationDeg.Y), &p.slRotY, f.RotationDeg.Y, -180.0, 180.0)
						if ev.Changed || ev.DragEnd {
							next := f.RotationDeg
							next.Y = ev.Value
							p.ctrl.SetFuselageRotation(fIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Yaw Z", fmt.Sprintf("%+.1f°", f.RotationDeg.Z), &p.slRotZ, f.RotationDeg.Z, -180.0, 180.0)
						if ev.Changed || ev.DragEnd {
							next := f.RotationDeg
							next.Z = ev.Value
							p.ctrl.SetFuselageRotation(fIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, th, &p.resetRotBtn, "Reset Rot", components.ButtonSecondary, components.ButtonCompact, false, func() {
								p.ctrl.SetFuselageRotation(fIdx, math3d.Vec3{})
							})
						})
					}),
				)
			})
		}))
		return rows
	}

	// Wing sculptor (only when a wing is explicitly selected; otherwise show Aircraft Overview)
	wIdx := -1
	if sel > nFus && sel-nFus-1 < len(m.Geometry.Wings) {
		wIdx = sel - nFus - 1
	}
	if wIdx < 0 {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Aircraft Overview", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Aircraft", p.ctrl.ActiveAircraftShortName(), false)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Fuselages", fmt.Sprintf("%d", len(m.Geometry.Fuselages)), true)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Wings", fmt.Sprintf("%d", len(m.Geometry.Wings)), false)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Controls", fmt.Sprintf("%d", len(m.Geometry.Controls)), true)
					}),
				)
			})
		}))
		return rows
	}
	if wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) >= 2 {
		w := m.Geometry.Wings[wIdx]
		s0 := w.Sections[0]
		sLast := w.Sections[len(w.Sections)-1]
		sweepDeg := s0.SweepRad * 180 / math.Pi
		dihDeg := sLast.Dihedral * 180 / math.Pi
		twistDeg := sLast.TwistRad * 180 / math.Pi

		components.SetSliderNorm(&p.slSpan, sLast.SpanY, MinInspectorDimM, 25.0)
		components.SetSliderNorm(&p.slRootC, s0.Chord, MinInspectorDimM, 12.0)
		components.SetSliderNorm(&p.slTipC, sLast.Chord, MinInspectorDimM, 8.0)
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
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Semi-Span", th.FormatLength(sLast.SpanY), &p.slSpan, sLast.SpanY, MinInspectorDimM, 25.0)
						if ev.Changed || ev.DragEnd {
							v := math.Max(MinInspectorDimM, ev.Value)
							p.editWing(wIdx, "Span", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].SpanY = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Root Chord", th.FormatLength(s0.Chord), &p.slRootC, s0.Chord, MinInspectorDimM, 12.0)
						if ev.Changed || ev.DragEnd {
							v := math.Max(MinInspectorDimM, ev.Value)
							p.editWing(wIdx, "Root Chord", func(ws *model.WingSpec) { ws.Sections[0].Chord = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Tip Chord", th.FormatLength(sLast.Chord), &p.slTipC, sLast.Chord, MinInspectorDimM, 8.0)
						if ev.Changed || ev.DragEnd {
							v := math.Max(MinInspectorDimM, ev.Value)
							p.editWing(wIdx, "Tip Chord", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].Chord = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Sweep", fmt.Sprintf("%.1f deg", sweepDeg), &p.slSweep, sweepDeg, -20.0, 68.0)
						if ev.Changed || ev.DragEnd {
							v := ev.Value
							p.editWing(wIdx, "Sweep", func(ws *model.WingSpec) {
								ApplyWingSweepDelta(ws, v)
							})
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Dihedral", fmt.Sprintf("%.1f deg", dihDeg), &p.slDih, dihDeg, -15.0, 90.0)
						if ev.Changed || ev.DragEnd {
							v := ev.Value
							p.editWing(wIdx, "Dihedral", func(ws *model.WingSpec) {
								ApplyWingDihedralDelta(ws, v)
							})
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Tip Twist", fmt.Sprintf("%+.1f deg", twistDeg), &p.slTwist, twistDeg, -12.0, 12.0)
						if ev.Changed || ev.DragEnd {
							rad := ev.Value * math.Pi / 180.0
							p.editWing(wIdx, "Twist", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].TwistRad = rad })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Position X", th.FormatLength(w.OriginCAD.X), &p.slOrigX, w.OriginCAD.X, 0.0, 25.0)
						if ev.Changed || ev.DragEnd {
							v := ev.Value
							p.editWing(wIdx, "Position X", func(ws *model.WingSpec) { ws.OriginCAD.X = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Position Z", th.FormatLength(w.OriginCAD.Z), &p.slOrigZ, w.OriginCAD.Z, -3.0, 3.0)
						if ev.Changed || ev.DragEnd {
							v := ev.Value
							p.editWing(wIdx, "Position Z", func(ws *model.WingSpec) { ws.OriginCAD.Z = v })
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Skin Gauge", skinLbl, &p.slWallMM, dispSkinMM, 1.5, 80.0)
						if ev.Changed || ev.DragEnd {
							p.ctrl.SetWingSkinThicknessMM(wIdx, ev.Value)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Roll X", fmt.Sprintf("%+.1f°", w.RotationDeg.X), &p.slRotX, w.RotationDeg.X, -180.0, 180.0)
						if ev.Changed || ev.DragEnd {
							next := w.RotationDeg
							next.X = ev.Value
							p.ctrl.SetWingRotation(wIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Pitch Y", fmt.Sprintf("%+.1f°", w.RotationDeg.Y), &p.slRotY, w.RotationDeg.Y, -180.0, 180.0)
						if ev.Changed || ev.DragEnd {
							next := w.RotationDeg
							next.Y = ev.Value
							p.ctrl.SetWingRotation(wIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Yaw Z", fmt.Sprintf("%+.1f°", w.RotationDeg.Z), &p.slRotZ, w.RotationDeg.Z, -180.0, 180.0)
						if ev.Changed || ev.DragEnd {
							next := w.RotationDeg
							next.Z = ev.Value
							p.ctrl.SetWingRotation(wIdx, next)
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, th, &p.resetRotBtn, "Reset Rot", components.ButtonSecondary, components.ButtonCompact, false, func() {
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
	activeSpec := model.AirfoilSpec{Type: "naca4", Code: "0012"}
	if wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) > 0 {
		activeSpec = m.Geometry.Wings[wIdx].Sections[0].Airfoil
		if c := activeSpec.Code; c != "" {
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
				return drawAirfoilSpecCanvas(gtx, th, activeSpec, p.afThickPct/100.0, p.afCamberPct/100.0)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Shape Parameters", func(gtx layout.Context) layout.Dimensions {
				if !IsNACA4Airfoil(activeSpec) {
					return components.PropRowText(gtx, th, "NACA 4 Sliders", "Protected ("+activeSpec.Type+")", false)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Thickness (t/c)", fmt.Sprintf("%.1f%%", p.afThickPct), &p.slAfThick, p.afThickPct, 3.0, 20.0)
						if ev.Changed || ev.DragEnd {
							p.afThickPct = ev.Value
							if next, ok := ApplyNACA4Params(activeSpec, p.afCamberPct, 40.0, p.afThickPct, false); ok {
								p.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
									for i := range ws.Sections {
										ws.Sections[i].Airfoil = next
									}
								})
							}
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Camber", fmt.Sprintf("%.1f%%", p.afCamberPct), &p.slAfCamber, p.afCamberPct, 0.0, 6.0)
						if ev.Changed || ev.DragEnd {
							p.afCamberPct = ev.Value
							if next, ok := ApplyNACA4Params(activeSpec, p.afCamberPct, 40.0, p.afThickPct, false); ok {
								p.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
									for i := range ws.Sections {
										ws.Sections[i].Airfoil = next
									}
								})
							}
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

func drawAirfoilSpecCanvas(gtx layout.Context, th *theme.Theme, spec model.AirfoilSpec, fallbackTC, fallbackCamber float64) layout.Dimensions {
	sec, err := airfoil.FromSpec(spec, 49)
	if err != nil || sec == nil || len(sec.Upper) < 2 || len(sec.Lower) < 2 {
		return drawAirfoilCanvas(gtx, th, fallbackTC, fallbackCamber)
	}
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
	maxAbsY := 0.08
	for _, pt := range sec.Upper {
		if a := math.Abs(pt.Y); a > maxAbsY {
			maxAbsY = a
		}
	}
	for _, pt := range sec.Lower {
		if a := math.Abs(pt.Y); a > maxAbsY {
			maxAbsY = a
		}
	}
	scaleY := chordPx * 0.9
	if maxScaleY := float32(sz.Y) * 0.42 / float32(maxAbsY); scaleY > maxScaleY {
		scaleY = maxScaleY
	}

	var ch clip.Path
	ch.Begin(gtx.Ops)
	ch.MoveTo(f32.Pt(padX, cy))
	ch.LineTo(f32.Pt(padX+chordPx, cy))
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: ch.End(), Width: 1}.Op())

	var prof clip.Path
	prof.Begin(gtx.Ops)
	for i, pt := range sec.Upper {
		p := f32.Pt(padX+float32(pt.X)*chordPx, cy-float32(pt.Y)*scaleY)
		if i == 0 {
			prof.MoveTo(p)
		} else {
			prof.LineTo(p)
		}
	}
	for i := len(sec.Lower) - 1; i >= 0; i-- {
		pt := sec.Lower[i]
		prof.LineTo(f32.Pt(padX+float32(pt.X)*chordPx, cy-float32(pt.Y)*scaleY))
	}
	prof.Close()
	paint.FillShape(gtx.Ops, th.Pal.TextPrimary, clip.Stroke{Path: prof.End(), Width: 1.8}.Op())
	return layout.Dimensions{Size: sz}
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
			rcsTone := components.ToneNeutral
			if dRCS > 5.0 {
				rcsTone = components.ToneCaution
			}
			clashTone := components.ToneNeutral
			clashBadge := "CLEAR"
			if len(c.LiveClashes) > 0 {
				clashTone = components.ToneCritical
				clashBadge = "CLASH"
			}
			kpis := []components.KPI{
				{Label: "Delta CD0", Value: fmt.Sprintf("%+.4f", dCD0)},
				{Label: "Delta CL_max", Value: fmt.Sprintf("%+.2f", dCLMax)},
			}
			kpis = appendCadObservablesKPI(kpis, dRCS, rcsTone)
			kpis = append(kpis, components.KPI{Label: "Clearance", Value: fmt.Sprintf("%d Clashes", len(c.LiveClashes)), Badge: clashBadge, Tone: clashTone})
			return components.KPIGrid(gtx, th, 2, kpis)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Control Surfaces", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Flaps", fmt.Sprintf("%.0f deg", c.FlapDeg), &p.slFlap, c.FlapDeg, 0, 40)
						if ev.Changed || ev.DragEnd {
							c.FlapDeg = ev.Value
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Ailerons", fmt.Sprintf("%+.0f deg", c.AileronDeg), &p.slAil, c.AileronDeg, -25, 25)
						if ev.Changed || ev.DragEnd {
							c.AileronDeg = ev.Value
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Elevators", fmt.Sprintf("%+.0f deg", c.ElevatorDeg), &p.slElev, c.ElevatorDeg, -25, 25)
						if ev.Changed || ev.DragEnd {
							c.ElevatorDeg = ev.Value
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Rudder", fmt.Sprintf("%+.0f deg", c.RudderDeg), &p.slRud, c.RudderDeg, -30, 30)
						if ev.Changed || ev.DragEnd {
							c.RudderDeg = ev.Value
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
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Landing Gear", fmt.Sprintf("%.0f%%", c.GearDeploy01*100), &p.slGear, c.GearDeploy01*100, 0, 100)
						if ev.Changed || ev.DragEnd {
							c.GearDeploy01 = ev.Value / 100.0
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Payload Bay", fmt.Sprintf("%.0f deg", c.BayDoorDeg), &p.slBay, c.BayDoorDeg, 0, 95)
						if ev.Changed || ev.DragEnd {
							c.BayDoorDeg = ev.Value
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Canopy", fmt.Sprintf("%.0f deg", c.CanopyDeg), &p.slCanopy, c.CanopyDeg, 0, 48)
						if ev.Changed || ev.DragEnd {
							c.CanopyDeg = ev.Value
							c.RebuildScene()
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "TVC Nozzle Pitch", fmt.Sprintf("%+.0f deg", c.TVCPitchDeg), &p.slTVC, c.TVCPitchDeg, -20, 20)
						if ev.Changed || ev.DragEnd {
							c.TVCPitchDeg = ev.Value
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

	presets := manifest.Liveries()

	return []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "Livery ("+activeName+")", func(gtx layout.Context) layout.Dimensions {
				var rows []layout.FlexChild
				for i := 0; i < len(presets) && i < len(p.presetClicks); i += 2 {
					i0, i1 := i, i+1
					isLast := i+2 >= len(presets) || i+2 >= len(p.presetClicks)
					rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						bottom := unit.Dp(4)
						if isLast {
							bottom = 0
						}
						return layout.Inset{Bottom: bottom}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							var cols []layout.FlexChild
							p0 := presets[i0]
							cols = append(cols, toggleBtn(gtx, th, &p.presetClicks[i0], p0.ShortLabel, activeID == p0.ID, func() { p.ctrl.ApplyLiveryPreset(p0.ID) }))
							if i1 < len(presets) && i1 < len(p.presetClicks) {
								p1 := presets[i1]
								cols = append(cols, toggleBtn(gtx, th, &p.presetClicks[i1], p1.ShortLabel, activeID == p1.ID, func() { p.ctrl.ApplyLiveryPreset(p1.ID) }))
							}
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
						})
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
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
