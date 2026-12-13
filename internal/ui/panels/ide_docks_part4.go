package panels

import (
	"fmt"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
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
		rows = append(rows, p.flyoutSliderRow(th, fmt.Sprintf("ws_span_%d_%d", wIdx, sIdx), "Span (m)", th.FormatLength(sec.SpanY), sec.SpanY, spanLo, spanHi, func(v float64) {
			EditWingStation(c, wIdx, sIdx, "Span", func(s *model.WingSection) { s.SpanY = v })
		}))
	} else {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Span (m)", th.FormatLength(sec.SpanY)+" (Root)", true)
		})
	}

	rows = append(rows,
		p.flyoutSliderRow(th, fmt.Sprintf("ws_chord_%d_%d", wIdx, sIdx), "Chord (m)", th.FormatLength(sec.Chord), sec.Chord, 0.10, 15.0, func(v float64) {
			EditWingStation(c, wIdx, sIdx, "Chord", func(s *model.WingSection) { s.Chord = v })
		}),
		p.flyoutSliderRow(th, fmt.Sprintf("ws_sweep_%d_%d", wIdx, sIdx), "Sweep (°)", fmt.Sprintf("%.1f°", sweepDeg), sweepDeg, -75.0, 75.0, func(v float64) {
			EditWingStation(c, wIdx, sIdx, "Sweep", func(s *model.WingSection) { s.SweepRad = v * math.Pi / 180.0 })
		}),
		p.flyoutSliderRow(th, fmt.Sprintf("ws_dih_%d_%d", wIdx, sIdx), "Dihedral (°)", fmt.Sprintf("%.1f°", dihDeg), dihDeg, -90.0, 90.0, func(v float64) {
			EditWingStation(c, wIdx, sIdx, "Dihedral", func(s *model.WingSection) { s.Dihedral = v * math.Pi / 180.0 })
		}),
		p.flyoutSliderRow(th, fmt.Sprintf("ws_twist_%d_%d", wIdx, sIdx), "Twist (°)", fmt.Sprintf("%+.1f°", twistDeg), twistDeg, -20.0, 20.0, func(v float64) {
			EditWingStation(c, wIdx, sIdx, "Twist", func(s *model.WingSection) { s.TwistRad = v * math.Pi / 180.0 })
		}),
		func(gtx layout.Context) layout.Dimensions {
			stepAirfoil := func(delta int) {
				curIdx := 0
				for i, pr := range airfoilPresets {
					if pr.spec.Code == afCode {
						curIdx = i
						break
					}
				}
				nextIdx := (curIdx + delta + len(airfoilPresets)) % len(airfoilPresets)
				EditWingStation(c, wIdx, sIdx, "Airfoil", func(s *model.WingSection) { s.Airfoil = airfoilPresets[nextIdx].spec })
			}
			return components.PropRowStepper(gtx, th, "Airfoil", afCode, false,
				p.click(fmt.Sprintf("ws_af_prev_%d_%d", wIdx, sIdx)),
				p.click(fmt.Sprintf("ws_af_next_%d_%d", wIdx, sIdx)),
				func() { stepAirfoil(-1) }, func() { stepAirfoil(1) },
			)
		},
		p.flyoutSliderRow(th, fmt.Sprintf("ws_offx_%d_%d", wIdx, sIdx), "Offset X (m)", fmt.Sprintf("%+.2f m", sec.OffsetCAD.X), sec.OffsetCAD.X, -5.0, 5.0, func(v float64) {
			EditWingStation(c, wIdx, sIdx, "OffsetX", func(s *model.WingSection) { s.OffsetCAD.X = v })
		}),
		p.flyoutSliderRow(th, fmt.Sprintf("ws_offy_%d_%d", wIdx, sIdx), "Offset Y (m)", fmt.Sprintf("%+.2f m", sec.OffsetCAD.Y), sec.OffsetCAD.Y, -5.0, 5.0, func(v float64) {
			EditWingStation(c, wIdx, sIdx, "OffsetY", func(s *model.WingSection) { s.OffsetCAD.Y = v })
		}),
		p.flyoutSliderRow(th, fmt.Sprintf("ws_offz_%d_%d", wIdx, sIdx), "Offset Z (m)", fmt.Sprintf("%+.2f m", sec.OffsetCAD.Z), sec.OffsetCAD.Z, -5.0, 5.0, func(v float64) {
			EditWingStation(c, wIdx, sIdx, "OffsetZ", func(s *model.WingSection) { s.OffsetCAD.Z = v })
		}),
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
		p.flyoutSliderRow(th, "fus_len_"+idTag, "Length (X)", th.FormatLength(fLen), fLen, 0.20, lenMax, func(v float64) { c.SetFuselageAxisDimension(fIdx, 0, v) }),
		p.flyoutSliderRow(th, "fus_wid_"+idTag, "Width (Y)", th.FormatLength(maxW), maxW, 0.10, widMax, func(v float64) { c.SetFuselageAxisDimension(fIdx, 1, v) }),
		p.flyoutSliderRow(th, "fus_hgt_"+idTag, "Height (Z)", th.FormatLength(maxH), maxH, 0.10, hgtMax, func(v float64) { c.SetFuselageAxisDimension(fIdx, 2, v) }),
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Uniform Scale", "−10% / +10%", false,
				p.click("fus_usc_dec_"+idTag), p.click("fus_usc_inc_"+idTag),
				func() { c.ScaleFuselageUniform(fIdx, 0.90) },
				func() { c.ScaleFuselageUniform(fIdx, 1.10) },
			)
		},
		p.flyoutSliderRow(th, "fus_ox_"+idTag, "Origin X", fmt.Sprintf("%+.2f m", orig.X), orig.X, origXLo, origXHi, func(v float64) { next := orig; next.X = v; c.SetFuselageOrigin(fIdx, next) }),
		p.flyoutSliderRow(th, "fus_oy_"+idTag, "Origin Y", fmt.Sprintf("%+.2f m", orig.Y), orig.Y, origYLo, origYHi, func(v float64) { next := orig; next.Y = v; c.SetFuselageOrigin(fIdx, next) }),
		p.flyoutSliderRow(th, "fus_oz_"+idTag, "Origin Z", fmt.Sprintf("%+.2f m", orig.Z), orig.Z, origZLo, origZHi, func(v float64) { next := orig; next.Z = v; c.SetFuselageOrigin(fIdx, next) }),
		func(gtx layout.Context) layout.Dimensions {
			curMM := f.EffectiveWallThicknessMM()
			dispMM, valText := curMM, fmt.Sprintf("%.1f mm", curMM)
			if curMM <= 0 {
				dispMM, valText = 8.0, "Auto (8.0 mm)"
			}
			return p.flyoutSliderRow(th, "fus_wall_mm_"+idTag, "Wall / Skin (mm)", valText, dispMM, 1.5, 80.0, func(v float64) { c.SetFuselageWallThicknessMM(fIdx, v) })(gtx)
		},
	}
}

var (
	fuselageCapTypes  = []string{model.FuselageCapOpen, model.FuselageCapFlat, model.FuselageCapPoint, model.FuselageCapRound, model.FuselageCapOgive}
	fuselageCapLabels = []string{"Open", "Flat", "Point", "Round", "Ogive"}
)

func fuselageCapIndex(effectiveType string) int {
	switch model.NormalizeFuselageCapType(effectiveType) {
	case model.FuselageCapOpen:
		return 0
	case model.FuselageCapPoint:
		return 2
	case model.FuselageCapRound:
		return 3
	case model.FuselageCapOgive:
		return 4
	default:
		return 1 // Flat (includes legacy closed default)
	}
}

func fuselageCapLengthRange(sec model.FuselageSection, curLen float64) (lo, hi float64) {
	lo = 0.05
	if curLen > 0 && curLen < lo {
		lo = 0.02
	}
	rMax := model.FuselageSectionMaxRadius(sec)
	hi = math.Max(2.0, math.Max(rMax*6.0, curLen*1.5))
	if hi > 20.0 {
		hi = 20.0
	}
	return lo, hi
}

func (p *IDEPropertyGridPanel) fuselageEndCapRows(th *theme.Theme, m *model.AircraftModel, fIdx int) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	f := m.Geometry.Fuselages[fIdx]
	idTag := fmt.Sprintf("%d_%s", fIdx, f.ID)
	frontType := f.EffectiveFrontCapType()
	rearType := f.EffectiveRearCapType()
	frontIdx := fuselageCapIndex(frontType)
	rearIdx := fuselageCapIndex(rearType)

	capSelectorRow := func(title string, activeIdx int, clicks []widget.Clickable, isRear bool) func(gtx layout.Context) layout.Dimensions {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, title)
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.TextSecondary
						lbl.MaxLines = 1
						return layout.Inset{Bottom: unit.Dp(3)}.Layout(gtx, lbl.Layout)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControlFull(gtx, th, fuselageCapLabels, activeIdx, clicks, func(idx int) {
							if idx >= 0 && idx < len(fuselageCapTypes) {
								c.SetFuselageCapType(fIdx, isRear, fuselageCapTypes[idx])
							}
						})
					}),
				)
			})
		}
	}

	rows := make([]func(gtx layout.Context) layout.Dimensions, 0, 4)
	rows = append(rows, capSelectorRow("Front Cap", frontIdx, p.frontCapClicks[:], false))
	if model.FuselageCapHasLength(frontType) {
		curLen := f.EffectiveFrontCapLenM()
		lo, hi := fuselageCapLengthRange(f.Sections[0], curLen)
		rows = append(rows, p.flyoutSliderRow(th, "fus_fcap_len_"+idTag, "Front Cap Length", th.FormatLength(curLen), curLen, lo, hi, func(v float64) {
			c.SetFuselageCapLength(fIdx, false, v)
		}))
	}
	rows = append(rows, capSelectorRow("Rear Cap", rearIdx, p.rearCapClicks[:], true))
	if model.FuselageCapHasLength(rearType) {
		curLen := f.EffectiveRearCapLenM()
		lo, hi := fuselageCapLengthRange(f.Sections[len(f.Sections)-1], curLen)
		rows = append(rows, p.flyoutSliderRow(th, "fus_rcap_len_"+idTag, "Rear Cap Length", th.FormatLength(curLen), curLen, lo, hi, func(v float64) {
			c.SetFuselageCapLength(fIdx, true, v)
		}))
	}
	return rows
}

func (p *IDEPropertyGridPanel) wingThicknessRow(th *theme.Theme, w model.WingSpec, wIdx int) func(gtx layout.Context) layout.Dimensions {
	idTag := fmt.Sprintf("%d_%s", wIdx, w.ID)
	curMM := w.EffectiveSkinThicknessMM()
	dispMM, valText := curMM, fmt.Sprintf("%.1f mm", curMM)
	if curMM <= 0 {
		dispMM, valText = 8.0, "Auto (8.0 mm)"
	}
	return p.flyoutSliderRow(th, "wing_skin_mm_"+idTag, "Skin Gauge (mm)", valText, dispMM, 1.5, 80.0, func(v float64) { p.ctrl.SetWingSkinThicknessMM(wIdx, v) })
}

func (p *IDEPropertyGridPanel) rotationRows(
	th *theme.Theme,
	keyPrefix string,
	rot math3d.Vec3,
	onSet func(math3d.Vec3),
) []func(gtx layout.Context) layout.Dimensions {
	return []func(gtx layout.Context) layout.Dimensions{
		p.flyoutSliderRow(th, "rot_x_"+keyPrefix, "Roll X (°)", fmt.Sprintf("%+.1f°", rot.X), rot.X, -180.0, 180.0, func(v float64) { next := rot; next.X = v; onSet(next) }),
		p.flyoutSliderRow(th, "rot_y_"+keyPrefix, "Pitch Y (°)", fmt.Sprintf("%+.1f°", rot.Y), rot.Y, -180.0, 180.0, func(v float64) { next := rot; next.Y = v; onSet(next) }),
		p.flyoutSliderRow(th, "rot_z_"+keyPrefix, "Yaw Z (°)", fmt.Sprintf("%+.1f°", rot.Z), rot.Z, -180.0, 180.0, func(v float64) { next := rot; next.Z = v; onSet(next) }),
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
	aero, massSt := c.LiveAeroMassSnapshot()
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
		if v, ok := c.RadarFrontalDBSM(); ok {
			return fmt.Sprintf("%.1f dBsm", v), v, false, nil, nil
		}
		return "N/A", 0, false, nil, nil
	case "rcs.ram":
		return c.RadarRAMLabel(), 0, false, nil, nil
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
	activeSpec := model.AirfoilSpec{Type: "naca4", Code: "0012"}
	if wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) > 0 {
		af := m.Geometry.Wings[wIdx].Sections[0].Airfoil
		activeSpec = af
		if af.Code != "" {
			activeCode = af.Code
		}
		syncKey := fmt.Sprintf("%d|%s|%s|%s", wIdx, af.Type, af.Code, af.FileRef)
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
				return drawAirfoilSpecCanvas(gtx, th, activeSpec, p.afThickPct/100.0, p.afCamberPct/100.0)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Active Profile", activeCode, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CompactActionButton(gtx, th, p.click("af_import_dat"), "Import .dat (Selig)...", false, th.Pal.AccentPrimary, func() {
					wingIdx := wIdx
					go func() {
						path, err := pickSeligDatFile()
						if err != nil || path == "" {
							return
						}
						spec, err := ImportSeligDatFromPath(path)
						if err != nil {
							p.ctrl.LogConsole("AIRFOIL", "Selig .dat import failed: %v", err)
							return
						}
						p.editHelper.editWing(wingIdx, "Selig Airfoil", func(ws *model.WingSpec) {
							for k := range ws.Sections {
								ws.Sections[k].Airfoil = spec
							}
						})
						p.ctrl.LogConsole("AIRFOIL", "Imported Selig .dat %s (t/c=%.1f%%, embedded inline)", spec.Code, spec.ThickMax*100.0)
					}()
				})
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ev := components.PropRowSliderCoalesced(gtx, th, "Thickness (t/c)", fmt.Sprintf("%.1f%%", p.afThickPct), true, &p.slAfThick, p.afThickPct, 3.0, 20.0)
			if ev.Changed || ev.DragEnd {
				p.afThickPct = ev.Value
				code := formatNACA4Code(p.afCamberPct, p.afThickPct)
				p.afSyncKey = fmt.Sprintf("%d|naca4|%s|", wIdx, code)
				if ev.DragEnd {
					p.ctrl.SetPreviewModel(nil)
					p.editHelper.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
						for i := range ws.Sections {
							ws.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
						}
					})
				} else if preview, err := m.Clone(); err == nil && wIdx < len(preview.Geometry.Wings) {
					for i := range preview.Geometry.Wings[wIdx].Sections {
						preview.Geometry.Wings[wIdx].Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
					}
					p.ctrl.SetPreviewModel(preview)
				}
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			d, ev := components.PropRowSliderCoalesced(gtx, th, "Max Camber", fmt.Sprintf("%.1f%%", p.afCamberPct), false, &p.slAfCamber, p.afCamberPct, 0.0, 6.0)
			if ev.Changed || ev.DragEnd {
				p.afCamberPct = ev.Value
				code := formatNACA4Code(p.afCamberPct, p.afThickPct)
				p.afSyncKey = fmt.Sprintf("%d|naca4|%s|", wIdx, code)
				if ev.DragEnd {
					p.ctrl.SetPreviewModel(nil)
					p.editHelper.editWing(wIdx, "Airfoil", func(ws *model.WingSpec) {
						for i := range ws.Sections {
							ws.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
						}
					})
				} else if preview, err := m.Clone(); err == nil && wIdx < len(preview.Geometry.Wings) {
					for i := range preview.Geometry.Wings[wIdx].Sections {
						preview.Geometry.Wings[wIdx].Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: code}
					}
					p.ctrl.SetPreviewModel(preview)
				}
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

// ImportSeligDatFromPath reads a Selig .dat airfoil file, validates it with airfoil.ParseSelig,
// and embeds the raw .dat text inline in AirfoilSpec.FileRef so saved projects remain portable.
func ImportSeligDatFromPath(path string) (model.AirfoilSpec, error) {
	return airfoil.ImportSeligDatFromPath(path)
}

func pickSeligDatFile() (string, error) {
	return filedialog.PickOpenFile("Import Selig Airfoil (.dat)", "Airfoil files (*.dat)", "*.dat")
}

var controlSurfaceTypes = []struct {
	key   string
	label string
}{
	{key: "flap", label: "Flap"},
	{key: "aileron", label: "Aileron"},
	{key: "elevator", label: "Elevator"},
	{key: "rudder", label: "Rudder"},
	{key: "elevon", label: "Elevon"},
	{key: "slat", label: "Slat"},
}

func controlSurfaceTypeLabel(t string) string {
	low := strings.ToLower(strings.TrimSpace(t))
	for _, ct := range controlSurfaceTypes {
		if ct.key == low {
			return ct.label
		}
	}
	if low == "" {
		return "Flap"
	}
	return strings.ToUpper(low[:1]) + low[1:]
}

func (p *IDEPropertyGridPanel) wingControlSurfaceRows(th *theme.Theme, m *model.AircraftModel, wIdx int) []func(gtx layout.Context) layout.Dimensions {
	if m == nil || wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
		return nil
	}
	w := m.Geometry.Wings[wIdx]
	idTag := fmt.Sprintf("wing_%d_%s", wIdx, w.ID)
	wi := wIdx

	var wingCtrls []model.ControlSurfaceSpec
	for _, cs := range m.Geometry.Controls {
		if strings.EqualFold(cs.ParentID, w.ID) || (w.Name != "" && strings.EqualFold(cs.ParentID, w.Name)) {
			wingCtrls = append(wingCtrls, cs)
		}
	}

	var rows []func(gtx layout.Context) layout.Dimensions
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, p.click("add_cs_flap_"+idTag), "+ Flap", false, color.NRGBA{}, func() {
								p.ctrl.AddWingControlSurface(wi, "flap")
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, p.click("add_cs_ail_"+idTag), "+ Aileron", false, color.NRGBA{}, func() {
								p.ctrl.AddWingControlSurface(wi, "aileron")
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, p.click("add_cs_elevon_"+idTag), "+ Elevon", false, color.NRGBA{}, func() {
								p.ctrl.AddWingControlSurface(wi, "elevon")
							})
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, p.click("add_cs_elev_"+idTag), "+ Elevator", false, color.NRGBA{}, func() {
								p.ctrl.AddWingControlSurface(wi, "elevator")
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.CompactActionButton(gtx, th, p.click("add_cs_rud_"+idTag), "+ Rudder", false, color.NRGBA{}, func() {
								p.ctrl.AddWingControlSurface(wi, "rudder")
							})
						})
					}),
				)
			})
		},
	)

	if len(wingCtrls) == 0 {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Configured Controls", "None (clean wing)", true)
		})
		return rows
	}

	selCtrlID := p.ctrl.SelectedControlIDSnapshot()
	for ci, csSpec := range wingCtrls {
		cs := csSpec
		idx := ci
		csTag := fmt.Sprintf("cs_%s_%d", cs.ID, idx)
		tLow := strings.ToLower(strings.TrimSpace(cs.Type))
		typeIdx := 0
		for ti, ct := range controlSurfaceTypes {
			if ct.key == tLow {
				typeIdx = ti
				break
			}
		}
		isSelCtrl := cs.ID != "" && cs.ID == selCtrlID
		swatchCol := controlSurfaceAccentColor(cs.Type)

		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				hdrClick := p.click("cs_sel_" + csTag)
				if hdrClick.Clicked(gtx) {
					p.ctrl.SetSelectedControlID(cs.ID)
				}
				return hdrClick.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					macro := op.Record(gtx.Ops)
					dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								wBar := max(3, gtx.Dp(unit.Dp(3)))
								hBar := gtx.Dp(unit.Dp(20))
								paint.FillShape(gtx.Ops, swatchCol, clip.Rect{Max: image.Pt(wBar, hBar)}.Op())
								return layout.Dimensions{Size: image.Pt(wBar+gtx.Dp(unit.Dp(4)), hBar)}
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return components.PropRowStepper(gtx, th, fmt.Sprintf("Control #%d", idx+1), controlSurfaceTypeLabel(cs.Type), idx%2 == 1,
									p.click("cs_tprev_"+csTag), p.click("cs_tnext_"+csTag),
									func() {
										nextType := controlSurfaceTypes[(typeIdx+len(controlSurfaceTypes)-1)%len(controlSurfaceTypes)].key
										p.ctrl.UpdateControlSurface(cs.ID, "Set control surface type", func(s *model.ControlSurfaceSpec) {
											wasSlat := strings.EqualFold(s.Type, "slat")
											s.Type = nextType
											if nextType == "slat" && !wasSlat {
												s.HingeFracIn, s.HingeFracOut = 0.16, 0.16
											} else if nextType != "slat" && wasSlat {
												s.HingeFracIn, s.HingeFracOut = 0.72, 0.72
											}
										})
									},
									func() {
										nextType := controlSurfaceTypes[(typeIdx+1)%len(controlSurfaceTypes)].key
										p.ctrl.UpdateControlSurface(cs.ID, "Set control surface type", func(s *model.ControlSurfaceSpec) {
											wasSlat := strings.EqualFold(s.Type, "slat")
											s.Type = nextType
											if nextType == "slat" && !wasSlat {
												s.HingeFracIn, s.HingeFracOut = 0.16, 0.16
											} else if nextType != "slat" && wasSlat {
												s.HingeFracIn, s.HingeFracOut = 0.72, 0.72
											}
										})
									},
								)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return components.CompactActionButton(gtx, th, p.click("cs_rm_"+csTag), "Remove", false, th.Pal.StatusCritical, func() {
										p.ctrl.RemoveControlSurface(cs.ID)
									})
								})
							}),
						)
					})
					call := macro.Stop()
					if isSelCtrl && dims.Size.X > 0 && dims.Size.Y > 0 {
						paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect{Max: dims.Size}.Op())
					}
					call.Add(gtx.Ops)
					return dims
				})
			},
			p.flyoutSliderRow(th, "cs_etain_"+csTag, "Span Start (%)", fmt.Sprintf("%.0f%%", cs.EtaIn*100.0), cs.EtaIn*100.0, 2.0, 92.0, func(v float64) {
				p.ctrl.UpdateControlSurface(cs.ID, "Set control span start", func(s *model.ControlSurfaceSpec) {
					s.EtaIn = v / 100.0
				})
			}),
			p.flyoutSliderRow(th, "cs_etaout_"+csTag, "Span End (%)", fmt.Sprintf("%.0f%%", cs.EtaOut*100.0), cs.EtaOut*100.0, 8.0, 98.0, func(v float64) {
				p.ctrl.UpdateControlSurface(cs.ID, "Set control span end", func(s *model.ControlSurfaceSpec) {
					s.EtaOut = v / 100.0
				})
			}),
		)

		hinge := cs.HingeFracIn
		if hinge <= 0 {
			hinge = cs.HingeFracOut
		}
		if tLow == "slat" {
			chordPct := hinge * 100.0
			if chordPct < 8.0 || chordPct > 32.0 {
				chordPct = 16.0
			}
			rows = append(rows, p.flyoutSliderRow(th, "cs_chord_"+csTag, "Chord (%)", fmt.Sprintf("%.0f%%", chordPct), chordPct, 8.0, 32.0, func(v float64) {
				p.ctrl.UpdateControlSurface(cs.ID, "Set slat chord", func(s *model.ControlSurfaceSpec) {
					s.HingeFracIn = v / 100.0
					s.HingeFracOut = v / 100.0
				})
			}))
		} else {
			chordPct := (1.0 - hinge) * 100.0
			if chordPct < 10.0 || chordPct > 50.0 {
				chordPct = 28.0
			}
			rows = append(rows, p.flyoutSliderRow(th, "cs_chord_"+csTag, "Chord (%)", fmt.Sprintf("%.0f%%", chordPct), chordPct, 10.0, 50.0, func(v float64) {
				p.ctrl.UpdateControlSurface(cs.ID, "Set control chord", func(s *model.ControlSurfaceSpec) {
					hf := 1.0 - v/100.0
					s.HingeFracIn = hf
					s.HingeFracOut = hf
				})
			}))
		}
	}
	return rows
}
