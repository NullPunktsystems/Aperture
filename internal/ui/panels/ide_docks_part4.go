package panels

import (
	"fmt"
	"gioui.org/layout"
	"gioui.org/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image/color"
	"math"
	"strings"
)

func (p *IDEPropertyGridPanel) wingStationsRows(th *theme.Theme, m *model.AircraftModel, wIdx int) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	w := m.Geometry.Wings[wIdx]
	nSta := len(w.Sections)
	sIdx := clampInt(c.ActiveWingStation, 0, nSta-1)
	c.ActiveWingStation = sIdx
	sec := w.Sections[sIdx]
	nFus := len(m.Geometry.Fuselages)
	wingCompID := uint32(nFus + wIdx + 1)

	spanLo, spanHi := 0.0, 25.0
	if sIdx == 0 {
		spanLo, spanHi = 0.0, 0.0
	} else {
		spanLo = w.Sections[sIdx-1].SpanY + 0.05
		if sIdx < nSta-1 {
			spanHi = math.Max(spanLo+0.05, w.Sections[sIdx+1].SpanY-0.05)
		} else {
			spanHi = math.Max(spanLo+1.0, sec.SpanY*2.0+5.0)
		}
	}

	sweepDeg := sec.SweepRad * 180.0 / math.Pi
	dihDeg := sec.Dihedral * 180.0 / math.Pi
	twistDeg := sec.TwistRad * 180.0 / math.Pi
	afCode := sec.Airfoil.Code
	if afCode == "" {
		afCode = "0012"
	}

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Active Station", fmt.Sprintf("Station %d / %d", sIdx+1, nSta), false,
				p.click("ws_prev"), p.click("ws_next"),
				func() {
					if c.ActiveWingStation > 0 {
						c.ActiveWingStation--
						c.MarkDirty(app.DirtyLayout)
					}
				},
				func() {
					if c.ActiveWingStation < nSta-1 {
						c.ActiveWingStation++
						c.MarkDirty(app.DirtyLayout)
					}
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.CompactActionButton(gtx, th, p.click("ws_split"), "+ Split Station", false, th.Pal.AccentPrimary, func() {
							c.SelectedComp = wingCompID
							c.SelectedHardwareID = ""
							c.ExtrudeSelected()
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if nSta <= 2 {
							return layout.Dimensions{}
						}
						return components.CompactActionButton(gtx, th, p.click("ws_remove"), "- Remove", false, th.Pal.StatusCritical, func() {
							RemoveWingStation(c, wIdx, sIdx)
						})
					}),
				)
			})
		},
	}

	if sIdx > 0 {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_span_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.SpanY, spanLo, spanHi)
			d, ch := components.FlyoutSliderRow(gtx, th, "Span (m)", th.FormatLength(sec.SpanY), fl)
			if ch {
				v := components.SliderValue(fl, spanLo, spanHi)
				EditWingStation(c, wIdx, sIdx, "Span", func(s *model.WingSection) { s.SpanY = v })
			}
			return d
		})
	} else {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Span (m)", th.FormatLength(sec.SpanY)+" (Root)", true)
		})
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_chord_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.Chord, 0.10, 15.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Chord (m)", th.FormatLength(sec.Chord), fl)
			if ch {
				v := components.SliderValue(fl, 0.10, 15.0)
				EditWingStation(c, wIdx, sIdx, "Chord", func(s *model.WingSection) { s.Chord = v })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_sweep_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sweepDeg, -75.0, 75.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Sweep (°)", fmt.Sprintf("%.1f°", sweepDeg), fl)
			if ch {
				rad := components.SliderValue(fl, -75.0, 75.0) * math.Pi / 180.0
				EditWingStation(c, wIdx, sIdx, "Sweep", func(s *model.WingSection) { s.SweepRad = rad })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_dih_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, dihDeg, -90.0, 90.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Dihedral (°)", fmt.Sprintf("%.1f°", dihDeg), fl)
			if ch {
				rad := components.SliderValue(fl, -90.0, 90.0) * math.Pi / 180.0
				EditWingStation(c, wIdx, sIdx, "Dihedral", func(s *model.WingSection) { s.Dihedral = rad })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_twist_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, twistDeg, -20.0, 20.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Twist (°)", fmt.Sprintf("%+.1f°", twistDeg), fl)
			if ch {
				rad := components.SliderValue(fl, -20.0, 20.0) * math.Pi / 180.0
				EditWingStation(c, wIdx, sIdx, "Twist", func(s *model.WingSection) { s.TwistRad = rad })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Airfoil", afCode, false,
				p.click(fmt.Sprintf("ws_af_prev_%d_%d", wIdx, sIdx)),
				p.click(fmt.Sprintf("ws_af_next_%d_%d", wIdx, sIdx)),
				func() {
					curIdx := 0
					for i, pr := range airfoilPresets {
						if pr.spec.Code == afCode {
							curIdx = i
							break
						}
					}
					nextIdx := (curIdx - 1 + len(airfoilPresets)) % len(airfoilPresets)
					EditWingStation(c, wIdx, sIdx, "Airfoil", func(s *model.WingSection) { s.Airfoil = airfoilPresets[nextIdx].spec })
				},
				func() {
					curIdx := 0
					for i, pr := range airfoilPresets {
						if pr.spec.Code == afCode {
							curIdx = i
							break
						}
					}
					nextIdx := (curIdx + 1) % len(airfoilPresets)
					EditWingStation(c, wIdx, sIdx, "Airfoil", func(s *model.WingSection) { s.Airfoil = airfoilPresets[nextIdx].spec })
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_offx_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.OffsetCAD.X, -5.0, 5.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset X (m)", fmt.Sprintf("%+.2f m", sec.OffsetCAD.X), fl)
			if ch {
				v := components.SliderValue(fl, -5.0, 5.0)
				EditWingStation(c, wIdx, sIdx, "OffsetX", func(s *model.WingSection) { s.OffsetCAD.X = v })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_offy_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.OffsetCAD.Y, -5.0, 5.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset Y (m)", fmt.Sprintf("%+.2f m", sec.OffsetCAD.Y), fl)
			if ch {
				v := components.SliderValue(fl, -5.0, 5.0)
				EditWingStation(c, wIdx, sIdx, "OffsetY", func(s *model.WingSection) { s.OffsetCAD.Y = v })
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider(fmt.Sprintf("ws_offz_%d_%d", wIdx, sIdx))
			components.SetSliderNorm(fl, sec.OffsetCAD.Z, -5.0, 5.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset Z (m)", fmt.Sprintf("%+.2f m", sec.OffsetCAD.Z), fl)
			if ch {
				v := components.SliderValue(fl, -5.0, 5.0)
				EditWingStation(c, wIdx, sIdx, "OffsetZ", func(s *model.WingSection) { s.OffsetCAD.Z = v })
			}
			return d
		},
	)
	return rows
}

func (p *IDEPropertyGridPanel) fuselageScaleRows(th *theme.Theme, m *model.AircraftModel, fIdx int) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	f := m.Geometry.Fuselages[fIdx]
	fLen := 0.20
	if len(f.Sections) >= 2 {
		fLen = math.Max(0.15, f.Sections[len(f.Sections)-1].StationX-f.Sections[0].StationX)
	}
	maxW, maxH := 0.10, 0.10
	for _, s := range f.Sections {
		if s.Width > maxW {
			maxW = s.Width
		}
		if s.Height > maxH {
			maxH = s.Height
		}
	}
	orig := f.OriginCAD
	idTag := fmt.Sprintf("%d_%s", fIdx, f.ID)

	lenMax := 30.0
	if fLen > 30.0 {
		lenMax = 60.0
	}
	widMax := 8.0
	if maxW > 8.0 {
		widMax = 16.0
	}
	hgtMax := 8.0
	if maxH > 8.0 {
		hgtMax = 16.0
	}
	origXLo, origXHi := -15.0, 25.0
	if orig.X < origXLo {
		origXLo = math.Floor(orig.X - 5.0)
	}
	if orig.X > origXHi {
		origXHi = math.Ceil(orig.X + 5.0)
	}
	origYLo, origYHi := -10.0, 10.0
	if orig.Y < origYLo {
		origYLo = math.Floor(orig.Y - 2.0)
	}
	if orig.Y > origYHi {
		origYHi = math.Ceil(orig.Y + 2.0)
	}
	origZLo, origZHi := -5.0, 5.0
	if orig.Z < origZLo {
		origZLo = math.Floor(orig.Z - 2.0)
	}
	if orig.Z > origZHi {
		origZHi = math.Ceil(orig.Z + 2.0)
	}

	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_len_" + idTag)
			components.SetSliderNorm(fl, fLen, 0.20, lenMax)
			d, ch := components.FlyoutSliderRow(gtx, th, "Length (X)", th.FormatLength(fLen), fl)
			if ch {
				c.SetFuselageAxisDimension(fIdx, 0, components.SliderValue(fl, 0.20, lenMax))
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_wid_" + idTag)
			components.SetSliderNorm(fl, maxW, 0.10, widMax)
			d, ch := components.FlyoutSliderRow(gtx, th, "Width (Y)", th.FormatLength(maxW), fl)
			if ch {
				c.SetFuselageAxisDimension(fIdx, 1, components.SliderValue(fl, 0.10, widMax))
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_hgt_" + idTag)
			components.SetSliderNorm(fl, maxH, 0.10, hgtMax)
			d, ch := components.FlyoutSliderRow(gtx, th, "Height (Z)", th.FormatLength(maxH), fl)
			if ch {
				c.SetFuselageAxisDimension(fIdx, 2, components.SliderValue(fl, 0.10, hgtMax))
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Uniform Scale", "−10% / +10%", false,
				p.click("fus_usc_dec_"+idTag), p.click("fus_usc_inc_"+idTag),
				func() { c.ScaleFuselageUniform(fIdx, 0.90) },
				func() { c.ScaleFuselageUniform(fIdx, 1.10) },
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_ox_" + idTag)
			components.SetSliderNorm(fl, orig.X, origXLo, origXHi)
			d, ch := components.FlyoutSliderRow(gtx, th, "Origin X", fmt.Sprintf("%+.2f m", orig.X), fl)
			if ch {
				next := orig
				next.X = components.SliderValue(fl, origXLo, origXHi)
				c.SetFuselageOrigin(fIdx, next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_oy_" + idTag)
			components.SetSliderNorm(fl, orig.Y, origYLo, origYHi)
			d, ch := components.FlyoutSliderRow(gtx, th, "Origin Y", fmt.Sprintf("%+.2f m", orig.Y), fl)
			if ch {
				next := orig
				next.Y = components.SliderValue(fl, origYLo, origYHi)
				c.SetFuselageOrigin(fIdx, next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("fus_oz_" + idTag)
			components.SetSliderNorm(fl, orig.Z, origZLo, origZHi)
			d, ch := components.FlyoutSliderRow(gtx, th, "Origin Z", fmt.Sprintf("%+.2f m", orig.Z), fl)
			if ch {
				next := orig
				next.Z = components.SliderValue(fl, origZLo, origZHi)
				c.SetFuselageOrigin(fIdx, next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			curMM := f.EffectiveWallThicknessMM()
			dispMM := curMM
			valText := fmt.Sprintf("%.1f mm", curMM)
			if curMM <= 0 {
				dispMM = 8.0
				valText = "Auto (8.0 mm)"
			}
			fl := p.slider("fus_wall_mm_" + idTag)
			components.SetSliderNorm(fl, dispMM, 1.5, 80.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Wall / Skin (mm)", valText, fl)
			if ch {
				c.SetFuselageWallThicknessMM(fIdx, components.SliderValue(fl, 1.5, 80.0))
			}
			return d
		},
	}
}

func (p *IDEPropertyGridPanel) wingThicknessRow(th *theme.Theme, w model.WingSpec, wIdx int) func(gtx layout.Context) layout.Dimensions {
	idTag := fmt.Sprintf("%d_%s", wIdx, w.ID)
	curMM := w.EffectiveSkinThicknessMM()
	dispMM := curMM
	valText := fmt.Sprintf("%.1f mm", curMM)
	if curMM <= 0 {
		dispMM = 8.0
		valText = "Auto (8.0 mm)"
	}
	return func(gtx layout.Context) layout.Dimensions {
		fl := p.slider("wing_skin_mm_" + idTag)
		components.SetSliderNorm(fl, dispMM, 1.5, 80.0)
		d, ch := components.FlyoutSliderRow(gtx, th, "Skin Gauge (mm)", valText, fl)
		if ch {
			p.ctrl.SetWingSkinThicknessMM(wIdx, components.SliderValue(fl, 1.5, 80.0))
		}
		return d
	}
}

func (p *IDEPropertyGridPanel) rotationRows(
	th *theme.Theme,
	keyPrefix string,
	rot math3d.Vec3,
	onSet func(math3d.Vec3),
) []func(gtx layout.Context) layout.Dimensions {
	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("rot_x_" + keyPrefix)
			components.SetSliderNorm(fl, rot.X, -180.0, 180.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Roll X (°)", fmt.Sprintf("%+.1f°", rot.X), fl)
			if ch {
				next := rot
				next.X = components.SliderValue(fl, -180.0, 180.0)
				onSet(next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("rot_y_" + keyPrefix)
			components.SetSliderNorm(fl, rot.Y, -180.0, 180.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Pitch Y (°)", fmt.Sprintf("%+.1f°", rot.Y), fl)
			if ch {
				next := rot
				next.Y = components.SliderValue(fl, -180.0, 180.0)
				onSet(next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("rot_z_" + keyPrefix)
			components.SetSliderNorm(fl, rot.Z, -180.0, 180.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Yaw Z (°)", fmt.Sprintf("%+.1f°", rot.Z), fl)
			if ch {
				next := rot
				next.Z = components.SliderValue(fl, -180.0, 180.0)
				onSet(next)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CompactActionButton(gtx, th, p.click("rot_reset_"+keyPrefix), "Reset Rot", false, color.NRGBA{}, func() {
					onSet(math3d.Vec3{})
				})
			})
		},
	}
}

func (p *IDEPropertyGridPanel) layoutPropRow(gtx layout.Context, th *theme.Theme, m *model.AircraftModel, fIdx, wIdx int, def schema.PropRowDef, even bool) layout.Dimensions {
	textVal, numVal, boolVal, applyNum, applyToggle := p.bindProperty(th, m, fIdx, wIdx, def.Key)

	switch def.Editor {
	case "toggle":
		return components.PropRowToggle(gtx, th, def.Label, boolVal, even, p.click("tog_"+def.Key), func() {
			if applyToggle != nil {
				applyToggle()
			}
		})
	case "stepper":
		if def.Max > def.Min && applyNum != nil {
			fl := p.slider("sl_" + def.Key)
			components.SetSliderNorm(fl, numVal, def.Min, def.Max)
			dims, ch := components.FlyoutSliderRow(gtx, th, def.Label, textVal, fl)
			if ch {
				applyNum(components.SliderValue(fl, def.Min, def.Max))
			}
			return dims
		}
		step := def.Step
		if step <= 0 {
			step = 0.1
		}
		return components.PropRowStepper(gtx, th, def.Label, textVal, even,
			p.click("dec_"+def.Key), p.click("inc_"+def.Key),
			func() {
				if applyNum != nil {
					applyNum(clampF64(numVal-step, def.Min, def.Max))
				}
			},
			func() {
				if applyNum != nil {
					applyNum(clampF64(numVal+step, def.Min, def.Max))
				}
			},
		)
	case "slider":
		fl := p.slider("sl_" + def.Key)
		components.SetSliderNorm(fl, numVal, def.Min, def.Max)
		dims, ch := components.FlyoutSliderRow(gtx, th, def.Label, textVal, fl)
		if ch && applyNum != nil {
			applyNum(components.SliderValue(fl, def.Min, def.Max))
		}
		return dims
	default:
		return components.PropRowText(gtx, th, def.Label, textVal, even)
	}
}

func (p *IDEPropertyGridPanel) bindProperty(th *theme.Theme, m *model.AircraftModel, fIdx, wIdx int, key string) (textVal string, numVal float64, boolVal bool, applyNum func(float64), applyToggle func()) {
	c := p.ctrl
	aero := c.LiveAero
	massSt := c.LiveMass
	sm := 8.0
	if aero.CLAlpha > 0.2 {
		sm = -aero.CmAlpha / aero.CLAlpha * 100.0
	}

	// Common live aircraft / physics keys
	switch key {
	case "ac.name":
		return c.ActiveAircraftShortName(), 0, false, nil, nil
	case "ac.class":
		return m.Meta.Classification, 0, false, nil, nil
	case "ac.fcs":
		return m.FCS.Architecture, 0, false, nil, nil
	case "ac.sref":
		return fmt.Sprintf("%.2f m²", m.Ref.SRef), m.Ref.SRef, false, nil, nil
	case "ac.cref":
		return th.FormatLength(m.Ref.CRef), m.Ref.CRef, false, nil, nil
	case "aero.mach":
		return fmt.Sprintf("M %.2f", aero.Mach), aero.Mach, false, nil, nil
	case "aero.ld_max":
		return fmt.Sprintf("%.2f", aero.LDMax), aero.LDMax, false, nil, nil
	case "aero.cd0":
		return fmt.Sprintf("%.4f", aero.CD0Total), aero.CD0Total, false, nil, nil
	case "aero.static_margin":
		return fmt.Sprintf("%.1f%%", sm), sm, false, nil, nil
	case "mass.total":
		return th.FormatMass(massSt.MassKg), massSt.MassKg, false, nil, nil
	case "mass.wingspan":
		return th.FormatLength(m.Ref.BRef), m.Ref.BRef, false, nil, nil
	case "mass.cg_x":
		return th.FormatLength(massSt.CGCAD.X), massSt.CGCAD.X, false, nil, nil
	case "rcs.frontal":
		if c.LiveRadar != nil && c.LiveRadar.RCS != nil {
			v := c.LiveRadar.RCS.Frontal.MedianDBSM
			return fmt.Sprintf("%.1f dBsm", v), v, false, nil, nil
		}
		return "N/A", 0, false, nil, nil
	case "rcs.ram":
		return c.RadarRAMName, 0, false, nil, nil
	case "mat.structure":
		return shortComponentName(m.Structure.MaterialSpec), 0, false, nil, nil
	case "mat.livery":
		if c.ActiveLivery != nil {
			return shortComponentName(c.ActiveLivery.Name), 0, false, nil, nil
		}
		return "Default", 0, false, nil, nil
	}

	// Fuselage keys
	if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
		f := m.Geometry.Fuselages[fIdx]
		fLen := 12.0
		maxRad := 0.8
		noseX, tailX := 0.0, 12.0
		if len(f.Sections) >= 2 {
			noseX = f.Sections[0].StationX
			tailX = f.Sections[len(f.Sections)-1].StationX
			fLen = tailX - noseX
		}
		for _, s := range f.Sections {
			if s.Width*0.5 > maxRad {
				maxRad = s.Width * 0.5
			}
		}
		switch key {
		case "fus.name":
			return shortComponentName(f.Name), 0, false, nil, nil
		case "fus.id":
			return f.ID, 0, false, nil, nil
		case "fus.stations":
			return fmt.Sprintf("%d loops", len(f.Sections)), float64(len(f.Sections)), false, nil, nil
		case "fus.length":
			return th.FormatLength(fLen), fLen, false, func(v float64) { p.editHelper.setFuselageLength(fIdx, v) }, nil
		case "fus.max_radius":
			return th.FormatLength(maxRad), maxRad, false, func(v float64) { p.editHelper.setFuselageRadius(fIdx, v) }, nil
		case "fus.fineness":
			fin := fLen / math.Max(2*maxRad, 0.1)
			return fmt.Sprintf("%.2f", fin), fin, false, nil, nil
		case "fus.nose_x":
			return th.FormatLength(noseX), noseX, false, nil, nil
		case "fus.tail_x":
			return th.FormatLength(tailX), tailX, false, nil, nil
		}
	}

	// Wing keys
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) >= 2 {
		w := m.Geometry.Wings[wIdx]
		s0 := w.Sections[0]
		sLast := w.Sections[len(w.Sections)-1]
		sweepDeg := s0.SweepRad * 180 / math.Pi
		dihDeg := sLast.Dihedral * 180 / math.Pi
		twistDeg := sLast.TwistRad * 180 / math.Pi

		switch key {
		case "wing.name":
			return shortComponentName(w.Name), 0, false, nil, nil
		case "wing.role":
			return w.Role, 0, false, nil, nil
		case "wing.symmetric":
			return fmt.Sprintf("%v", w.Symmetric), 0, w.Symmetric, nil, func() {
				p.editHelper.editWing(wIdx, "Symmetric", func(ws *model.WingSpec) { ws.Symmetric = !ws.Symmetric })
			}
		case "wing.sections":
			return fmt.Sprintf("%d stations", len(w.Sections)), float64(len(w.Sections)), false, nil, nil
		case "wing.span":
			return th.FormatLength(sLast.SpanY), sLast.SpanY, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Semi-Span", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].SpanY = v })
			}, nil
		case "wing.root_chord":
			return th.FormatLength(s0.Chord), s0.Chord, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Root Chord", func(ws *model.WingSpec) { ws.Sections[0].Chord = v })
			}, nil
		case "wing.tip_chord":
			return th.FormatLength(sLast.Chord), sLast.Chord, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Tip Chord", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].Chord = v })
			}, nil
		case "wing.sweep_deg":
			return fmt.Sprintf("%.1f°", sweepDeg), sweepDeg, false, func(v float64) {
				rad := v * math.Pi / 180.0
				p.editHelper.editWing(wIdx, "Sweep", func(ws *model.WingSpec) {
					for i := range ws.Sections {
						ws.Sections[i].SweepRad = rad
					}
				})
			}, nil
		case "wing.dihedral_deg":
			return fmt.Sprintf("%.1f°", dihDeg), dihDeg, false, func(v float64) {
				rad := v * math.Pi / 180.0
				p.editHelper.editWing(wIdx, "Dihedral", func(ws *model.WingSpec) {
					for i := range ws.Sections {
						ws.Sections[i].Dihedral = rad
					}
				})
			}, nil
		case "wing.twist_deg":
			return fmt.Sprintf("%+.1f°", twistDeg), twistDeg, false, func(v float64) {
				rad := v * math.Pi / 180.0
				p.editHelper.editWing(wIdx, "Tip Twist", func(ws *model.WingSpec) { ws.Sections[len(ws.Sections)-1].TwistRad = rad })
			}, nil
		case "wing.taper":
			taper := sLast.Chord / math.Max(s0.Chord, 0.05)
			return fmt.Sprintf("%.3f", taper), taper, false, nil, nil
		case "wing.airfoil":
			code := s0.Airfoil.Code
			if code == "" {
				code = "NACA 0012"
			}
			return code, 0, false, nil, nil
		case "wing.origin_x":
			return th.FormatLength(w.OriginCAD.X), w.OriginCAD.X, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Origin X", func(ws *model.WingSpec) { ws.OriginCAD.X = v })
			}, nil
		case "wing.origin_y":
			return th.FormatLength(w.OriginCAD.Y), w.OriginCAD.Y, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Origin Y", func(ws *model.WingSpec) { ws.OriginCAD.Y = v })
			}, nil
		case "wing.origin_z":
			return th.FormatLength(w.OriginCAD.Z), w.OriginCAD.Z, false, func(v float64) {
				p.editHelper.editWing(wIdx, "Origin Z", func(ws *model.WingSpec) { ws.OriginCAD.Z = v })
			}, nil
		}
	}

	return "—", 0, false, nil, nil
}

func formatNACA4Code(camberPct, thickPct float64) string {
	camber := int(math.Round(camberPct))
	thick := int(math.Round(thickPct))
	if thick < 3 {
		thick = 3
	}
	if thick > 30 {
		thick = 30
	}
	if camber <= 0 {
		return fmt.Sprintf("00%02d", thick)
	}
	if camber > 9 {
		camber = 9
	}
	return fmt.Sprintf("%d4%02d", camber, thick)
}

func parseNACA4Params(af model.AirfoilSpec) (thickPct, camberPct float64) {
	thickPct = 12.0
	camberPct = 0.0
	if af.ThickMax > 0 {
		thickPct = clampF64(af.ThickMax*100.0, 3.0, 20.0)
	}
	code := strings.TrimSpace(af.Code)
	if len(code) == 4 && code[0] >= '0' && code[0] <= '9' && code[2] >= '0' && code[2] <= '9' && code[3] >= '0' && code[3] <= '9' {
		camberPct = clampF64(float64(code[0]-'0'), 0.0, 6.0)
		thickPct = clampF64(float64((code[2]-'0')*10+(code[3]-'0')), 3.0, 20.0)
	} else if len(code) >= 2 {
		d1, d2 := code[len(code)-2], code[len(code)-1]
		if d1 >= '0' && d1 <= '9' && d2 >= '0' && d2 <= '9' {
			thickPct = clampF64(float64((d1-'0')*10+(d2-'0')), 3.0, 20.0)
		}
	}
	return thickPct, camberPct
}

func (p *IDEPropertyGridPanel) layoutAirfoil(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	wIdx := 0
	nFus := len(m.Geometry.Fuselages)
	if sel := int(p.ctrl.SelectedComp); sel > nFus && sel-nFus-1 < len(m.Geometry.Wings) {
		wIdx = sel - nFus - 1
	}
	activeCode := "0012"
	if wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) > 0 {
		af := m.Geometry.Wings[wIdx].Sections[0].Airfoil
		if af.Code != "" {
			activeCode = af.Code
		}
		syncKey := fmt.Sprintf("%d|%s|%s", wIdx, af.Type, af.Code)
		if p.afSyncKey != syncKey {
			p.afSyncKey = syncKey
			p.afThickPct, p.afCamberPct = parseNACA4Params(af)
		}
	}
	components.SetSliderNorm(&p.slAfThick, p.afThickPct, 3.0, 20.0)
	components.SetSliderNorm(&p.slAfCamber, p.afCamberPct, 0.0, 6.0)

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				h := gtx.Dp(unit.Dp(108))
				gtx.Constraints.Min.Y = h
				gtx.Constraints.Max.Y = h
				return drawAirfoilCanvas(gtx, th, p.afThickPct/100.0, p.afCamberPct/100.0)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Active Profile", activeCode, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Thickness (t/c)", fmt.Sprintf("%.1f%%", p.afThickPct), true, &p.slAfThick)
			if ch {
				p.afThickPct = components.SliderValue(&p.slAfThick, 3.0, 20.0)
				code := formatNACA4Code(p.afCamberPct, p.afThickPct)
				p.editHelper.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
					for i := range ws.Sections {
						ws.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
					}
				})
				p.afSyncKey = fmt.Sprintf("%d|naca4|%s", wIdx, code)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, "Max Camber", fmt.Sprintf("%.1f%%", p.afCamberPct), false, &p.slAfCamber)
			if ch {
				p.afCamberPct = components.SliderValue(&p.slAfCamber, 0.0, 6.0)
				code := formatNACA4Code(p.afCamberPct, p.afThickPct)
				p.editHelper.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
					for i := range ws.Sections {
						ws.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
					}
				})
				p.afSyncKey = fmt.Sprintf("%d|naca4|%s", wIdx, code)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Airfoil Presets", true, nil)
		},
	}

	for i, pr := range airfoilPresets {
		preset := pr
		idx := i
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click(fmt.Sprintf("af_%d", idx)), 0, false, false, activeCode == preset.spec.Code, "AF", preset.label, fmt.Sprintf("%.0f%%", preset.thick), func() {
				p.afThickPct = preset.thick
				p.afCamberPct = preset.camber
				p.editHelper.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
					for k := range ws.Sections {
						ws.Sections[k].Airfoil = preset.spec
					}
				})
			})
		})
	}

	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}
