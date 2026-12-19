package panels

import (
	"fmt"
	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/topology"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
)

func (p *EvoStudioPanel) layoutInverseDesigner(gtx layout.Context, th *theme.Theme, st app.LiveEvoSnapshot, panelW float32) layout.Dimensions {
	in := st.InverseInput
	minTW := st.InverseMinTW
	if minTW <= 0 {
		minTW = 0.95
	}
	cfgIdx := int(math.Round(in.ConfigTypeID))
	if cfgIdx < 0 || cfgIdx >= len(evoInverseConfigLabels) {
		cfgIdx = 1
	}

	components.SetSliderNorm(&p.slInvMach, in.CruiseMach, 0.04, 2.50)
	components.SetSliderNorm(&p.slInvRange, in.RangeKm, 1, 10000)
	components.SetSliderNorm(&p.slInvPayload, in.PayloadKg, 0.1, 20000)
	components.SetSliderNorm(&p.slInvMaxRCS, in.TargetFrontalRCSDBSM, -40, 15)
	components.SetSliderNorm(&p.slInvMinTW, minTW, 0.15, 2.50)
	components.SetSliderNorm(&p.slInvCeiling, in.ServiceCeilingKm, 0.1, 25.0)

	headerTitle := "Mission-to-Airframe Inverse Designer"
	if st.InverseSource != "" {
		headerTitle = fmt.Sprintf("Mission-to-Airframe Inverse Designer (%s)", st.InverseSource)
	}
	synthPrimary := st.InverseOutput == nil

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, headerTitle, true, nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return p.fieldLabel(gtx, th, "Target Configuration Archetype")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, evoInverseConfigLabels, cfgIdx, p.invCfgClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
							in.ConfigTypeID = float64(idx)
							p.ctrl.SetInverseDesignerInput(in, minTW)
						})
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						slMach := func(gtx layout.Context) layout.Dimensions {
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Target Mach", fmt.Sprintf("M %.2f", in.CruiseMach), &p.slInvMach, in.CruiseMach, 0.04, 2.50)
							if ev.Changed || ev.DragEnd {
								in.CruiseMach = ev.Value
								p.ctrl.SetInverseDesignerInput(in, minTW)
							}
							return d
						}
						slRange := func(gtx layout.Context) layout.Dimensions {
							rngFmt := fmt.Sprintf("%.0f km", in.RangeKm)
							if in.RangeKm < 10 {
								rngFmt = fmt.Sprintf("%.1f km", in.RangeKm)
							}
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Target Range", rngFmt, &p.slInvRange, in.RangeKm, 1, 10000)
							if ev.Changed || ev.DragEnd {
								in.RangeKm = ev.Value
								p.ctrl.SetInverseDesignerInput(in, minTW)
							}
							return d
						}
						slPayload := func(gtx layout.Context) layout.Dimensions {
							payFmt := fmt.Sprintf("%.0f kg", in.PayloadKg)
							if in.PayloadKg < 10 {
								payFmt = fmt.Sprintf("%.1f kg", in.PayloadKg)
							}
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Payload", payFmt, &p.slInvPayload, in.PayloadKg, 0.1, 20000)
							if ev.Changed || ev.DragEnd {
								in.PayloadKg = ev.Value
								p.ctrl.SetInverseDesignerInput(in, minTW)
							}
							return d
						}
						slRCS := inverseMaxRCSSliderWidget(p, th, &in, minTW)
						slTW := func(gtx layout.Context) layout.Dimensions {
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Min T/W Ratio", fmt.Sprintf("%.2f", minTW), &p.slInvMinTW, minTW, 0.15, 2.50)
							if ev.Changed || ev.DragEnd {
								minTW = ev.Value
								p.ctrl.SetInverseDesignerInput(in, minTW)
							}
							return d
						}
						slCeil := func(gtx layout.Context) layout.Dimensions {
							d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Service Ceiling", fmt.Sprintf("%.1f km", in.ServiceCeilingKm), &p.slInvCeiling, in.ServiceCeilingKm, 0.1, 25.0)
							if ev.Changed || ev.DragEnd {
								in.ServiceCeilingKm = ev.Value
								p.ctrl.SetInverseDesignerInput(in, minTW)
							}
							return d
						}

						if panelW >= 540 {
							if slRCS != nil {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutTwoCol(gtx, slMach, slRange) }),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutTwoCol(gtx, slPayload, slRCS) }),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutTwoCol(gtx, slTW, slCeil) }),
								)
							}
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutTwoCol(gtx, slMach, slRange) }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutTwoCol(gtx, slPayload, slTW) }),
								layout.Rigid(slCeil),
							)
						}
						flexRows := []layout.FlexChild{
							layout.Rigid(slMach),
							layout.Rigid(slRange),
							layout.Rigid(slPayload),
						}
						if slRCS != nil {
							flexRows = append(flexRows, layout.Rigid(slRCS))
						}
						flexRows = append(flexRows, layout.Rigid(slTW), layout.Rigid(slCeil))
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, flexRows...)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtxS := gtx
						gtxS.Constraints.Min.X = gtx.Constraints.Max.X
						return components.ActionButton(gtxS, th, &p.btnSynthesize, "Synthesize Airframe", synthPrimary, color.NRGBA{}, func() {
							p.ctrl.SynthesizeInverseAirframe(in, minTW)
						})
					}),
				}

				if st.InverseNote != "" {
					children = append(children,
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return p.layoutInlineBanner(gtx, th, st.InverseNote, components.ToneNeutral)
						}),
					)
				}

				if st.InverseOutput != nil {
					out := *st.InverseOutput
					lenFmt := fmt.Sprintf("%.1f m", out.LengthM)
					if out.LengthM < 5 {
						lenFmt = fmt.Sprintf("%.2f m", out.LengthM)
					}
					spanFmt := fmt.Sprintf("%.1f m", out.SpanM)
					if out.SpanM < 5 {
						spanFmt = fmt.Sprintf("%.2f m", out.SpanM)
					}
					areaFmt := fmt.Sprintf("%.1f m²", out.SRefM2)
					if out.SRefM2 < 5 {
						areaFmt = fmt.Sprintf("%.2f m²", out.SRefM2)
					}
					thrustFmt := fmt.Sprintf("%.0f kN", out.ThrustTotalKN)
					if out.ThrustTotalKN < 10 {
						thrustFmt = fmt.Sprintf("%.2f kN", out.ThrustTotalKN)
					}
					specRows := [][]components.TableCell{
						{{Text: "Length"}, {Text: lenFmt}, {Text: "Wingspan"}, {Text: spanFmt}},
						{{Text: "Wing Area"}, {Text: areaFmt}, {Text: "LE Sweep"}, {Text: fmt.Sprintf("%+.1f deg", out.LESweepDeg)}},
						{{Text: "Taper / t/c"}, {Text: fmt.Sprintf("%.2f / %.1f%%", out.Taper, out.TCRoot*100)}, {Text: "V-Tail Cant"}, {Text: fmt.Sprintf("%.1f deg", out.VTailCantDeg)}},
						{{Text: "Total Thrust"}, {Text: thrustFmt}, {Text: "BPR / CG"}, {Text: fmt.Sprintf("%.2f / %.0f%%", out.BPR, out.CGPctMAC*100)}},
					}
					children = append(children,
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.DataTable(gtx, th, []string{"Param", "Value", "Param", "Value"}, []float32{1, 1, 1, 1}, specRows)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							gtxA := gtx
							gtxA.Constraints.Min.X = gtx.Constraints.Max.X
							return components.ActionButton(gtxA, th, &p.btnApplyInverse, "Apply Synthesized Airframe to 3D Model", true, color.NRGBA{}, func() {
								_ = p.ctrl.ApplyInverseAirframe(out)
							})
						}),
					)
				}

				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
			})
		}),
	)
}

func (p *EvoStudioPanel) fieldLabel(gtx layout.Context, th *theme.Theme, text string) layout.Dimensions {
	lbl := panelLabel(th, text)
	lbl.TextSize = unit.Sp(12)
	lbl.Font.Weight = font.Medium
	lbl.MaxLines = 1
	lbl.Color = th.Pal.TextSecondary
	return layout.Inset{Bottom: unit.Dp(5)}.Layout(gtx, lbl.Layout)
}

func (p *EvoStudioPanel) layoutInlineBanner(gtx layout.Context, th *theme.Theme, msg string, tone components.Tone) layout.Dimensions {
	bg, border, accent, fg := components.IndustrialToneStyle(th, tone)
	return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := panelLabel(th, msg)
			lbl.TextSize = unit.Sp(12)
			lbl.Color = fg
			return lbl.Layout(gtx)
		})
		call := macro.Stop()
		w := max(dims.Size.X, gtx.Constraints.Max.X)
		rect := image.Rect(0, 0, w, dims.Size.Y)
		rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(2)))
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		if accent.A > 0 && rect.Dy() > 2 {
			paint.FillShape(gtx.Ops, accent, clip.Rect{Min: image.Pt(1, 1), Max: image.Pt(3, rect.Max.Y-1)}.Op())
		}
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
	})
}

func partDisplayName(part evo.PartKind) string {
	for _, opt := range evoPartOptions {
		if opt.kind == part {
			return opt.title
		}
	}
	return string(part)
}

func buildComparisonRows(res *evo.EvolutionResult) [][]components.TableCell {
	if res == nil {
		return nil
	}
	b := res.Baseline.Metrics
	a := res.Best.Metrics
	var rows [][]components.TableCell

	addPctRow := func(name string, bv, av float64, unitFmt string, higherBetter bool) {
		pct := 0.0
		if math.Abs(bv) > 1e-9 {
			pct = (av - bv) / math.Abs(bv) * 100.0
		}
		tone := components.ToneNeutral
		if (higherBetter && av > bv+1e-6) || (!higherBetter && av < bv-1e-6) {
			tone = components.ToneNeutral
		} else if (higherBetter && av < bv-1e-6) || (!higherBetter && av > bv+1e-6) {
			tone = components.ToneCaution
		}
		rows = append(rows, []components.TableCell{
			{Text: name},
			{Text: fmt.Sprintf(unitFmt, bv)},
			{Text: fmt.Sprintf(unitFmt, av)},
			{Text: fmt.Sprintf("%+.1f%%", pct), IsBadge: true, Tone: tone},
		})
	}

	addDiffRow := func(name string, bv, av float64, unitFmt, diffFmt string, higherBetter bool) {
		diff := av - bv
		tone := components.ToneNeutral
		if (higherBetter && diff > 1e-6) || (!higherBetter && diff < -1e-6) {
			tone = components.ToneNeutral
		} else if (higherBetter && diff < -1e-6) || (!higherBetter && diff > 1e-6) {
			tone = components.ToneCaution
		}
		rows = append(rows, []components.TableCell{
			{Text: name},
			{Text: fmt.Sprintf(unitFmt, bv)},
			{Text: fmt.Sprintf(unitFmt, av)},
			{Text: fmt.Sprintf(diffFmt, diff), IsBadge: true, Tone: tone},
		})
	}

	switch res.Part {
	case evo.PartFullAircraft:
		addPctRow("Lift-to-Drag (L/D)", b["L_D"], a["L_D"], "%.1f", true)
		appendEvoDiffObservablesRow(addDiffRow, b, a)
		addPctRow("Overall Score", res.Baseline.ScalarScore, res.Best.ScalarScore, "%.2f", true)
	case evo.PartWingPlanform:
		addPctRow("Lift-to-Drag (L/D)", b["L_D"], a["L_D"], "%.1f", true)
		appendEvoDiffObservablesRow(addDiffRow, b, a)
		addPctRow("Wing Mass", b["wing_mass_kg"], a["wing_mass_kg"], "%.0f kg", false)
	case evo.PartAirfoilCST:
		addPctRow("Lift-to-Drag (L/D)", b["L_D"], a["L_D"], "%.1f", true)
		addPctRow("Lift Coeff (Cl)", b["Cl"], a["Cl"], "%.3f", true)
		addPctRow("Drag Coeff (Cd)", b["Cd"], a["Cd"], "%.4f", false)
	case evo.PartWingboxRibTopology:
		rows = append(rows,
			[]components.TableCell{
				{Text: "Mass Reduction"},
				{Text: "0%"},
				{Text: fmt.Sprintf("-%.0f%%", a["mass_reduction_pct"])},
				{Text: fmt.Sprintf("-%.0f%% mass", a["mass_reduction_pct"]), IsBadge: true, Tone: components.ToneNeutral},
			},
			[]components.TableCell{
				{Text: "Solid Volume"},
				{Text: "100%"},
				{Text: fmt.Sprintf("%.0f%%", a["volume_fraction"]*100.0)},
				{Text: fmt.Sprintf("%.0f%% saved", (1.0-a["volume_fraction"])*100.0), IsBadge: true, Tone: components.ToneNeutral},
			},
		)
	case evo.PartStealthChineTail:
		appendEvoDiffObservablesRow(addDiffRow, b, a)
		addDiffRow("Edge Alignment", b["planform_alignment_score"], a["planform_alignment_score"], "%.1f", "%+.1f", true)
		addDiffRow("Tail Cant Angle", b["cant_deg"], a["cant_deg"], "%.1f deg", "%+.1f deg", true)
	case evo.PartSDuctNozzle:
		addPctRow("Pressure Recovery", b["pressure_recovery"]*100, a["pressure_recovery"]*100, "%.1f%%", true)
		addPctRow("Intake Shielding", b["los_shielding_frac"]*100, a["los_shielding_frac"]*100, "%.0f%%", true)
		addPctRow("Tail IR Signature", b["ir_tail_kw_sr"], a["ir_tail_kw_sr"], "%.2f kW/sr", false)
	default:
		addPctRow("Overall Score", res.Baseline.ScalarScore, res.Best.ScalarScore, "%.2f", true)
	}

	elapsedStr := fmt.Sprintf("%d ms", res.ElapsedMS)
	if res.ElapsedMS >= 1000 {
		elapsedStr = fmt.Sprintf("%.2f s", float64(res.ElapsedMS)/1000.0)
	}
	rows = append(rows, []components.TableCell{
		{Text: "Run Time"},
		{Text: "-"},
		{Text: elapsedStr},
		{Text: string(res.BackendUsed), IsBadge: true, Tone: components.ToneNeutral},
	})
	return rows
}

func (p *EvoStudioPanel) layoutHistoryChart(gtx layout.Context, th *theme.Theme, title string, history []evo.GenerationEvent) layout.Dimensions {
	gens := make([]float64, 0, len(history))
	scores := make([]float64, 0, len(history))
	base := make([]float64, 0, len(history))
	for _, ev := range history {
		gens = append(gens, float64(ev.Generation))
		scores = append(scores, ev.BestScore)
		base = append(base, ev.BaselineScore)
	}
	return charts.LayoutInteractive(gtx, th, &p.chartConv, plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: fmt.Sprintf("Optimization Progress - %s", title),
		XAxis: plot.AxisSpec{Label: "Loop / Gen"},
		YAxis: plot.AxisSpec{Label: "Score"},
		Series: []plot.SeriesData{
			{Name: "Best", X: gens, Y: scores},
			{Name: "Baseline", X: gens, Y: base},
		},
	})
}

func (p *EvoStudioPanel) layoutSIMPHeatmap(gtx layout.Context, th *theme.Theme, tr *topology.SIMPResult, title string) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, title, func(gtx layout.Context) layout.Dimensions {
				return toolbarLabel(gtx, th, fmt.Sprintf("Solid %.0f%% · -%.0f%% mass", tr.VolumeFraction*100, tr.MassReductionPct))
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			if w < 40 || tr.Config.Nx <= 0 || tr.Config.Ny <= 0 {
				return layout.Dimensions{Size: image.Pt(w, gtx.Dp(unit.Dp(120)))}
			}
			maxH := gtx.Dp(unit.Dp(180))
			h := min(maxH, max(gtx.Dp(unit.Dp(96)), w*tr.Config.Ny/tr.Config.Nx))
			sz := image.Pt(w, h)

			if p.cachedSimpPtr != tr || p.cachedSimpW != w {
				nx, ny := tr.Config.Nx, tr.Config.Ny
				img := image.NewRGBA(image.Rect(0, 0, w, h))
				for py := 0; py < h; py++ {
					fy := (1.0 - float64(py)/float64(max(h-1, 1))) * float64(ny-1)
					y0 := int(math.Floor(fy))
					y1 := min(ny-1, y0+1)
					wy := fy - float64(y0)
					for px := 0; px < w; px++ {
						fx := float64(px) / float64(max(w-1, 1)) * float64(nx-1)
						x0 := int(math.Floor(fx))
						x1 := min(nx-1, x0+1)
						wx := fx - float64(x0)

						d00 := tr.Densities[y0*nx+x0]
						d10 := tr.Densities[y0*nx+x1]
						d01 := tr.Densities[y1*nx+x0]
						d11 := tr.Densities[y1*nx+x1]
						rho := (1-wy)*((1-wx)*d00+wx*d10) + wy*((1-wx)*d01+wx*d11)
						rho = math.Max(0, math.Min(1, rho))

						col := color.RGBA{
							R: uint8(30 + rho*158),
							G: uint8(34 + rho*172),
							B: uint8(42 + rho*192),
							A: 255,
						}
						img.SetRGBA(px, py, col)
					}
				}
				p.cachedSimpOp = paint.NewImageOp(img)
				p.cachedSimpPtr = tr
				p.cachedSimpW = w
			}

			area := clip.Rect{Max: sz}.Push(gtx.Ops)
			p.cachedSimpOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			area.Pop()
			drawBoxOutline(gtx.Ops, image.Rect(0, 0, sz.X, sz.Y), th.Pal.BorderSubtle)
			return layout.Dimensions{Size: sz}
		}),
	)
}

// machinedHeatmapColor maps normalized fitness t in [0..1] onto a muted industrial
// palette ramp derived from theme tokens (zero hardcoded colors).
func machinedHeatmapColor(t float64, dark bool) color.NRGBA {
	if math.IsNaN(t) || t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	pal := theme.PrecisionDark()
	if !dark {
		pal = theme.TechnicalDaylight()
	}
	stops := [4]color.NRGBA{
		pal.BgElevated,
		pal.BorderStrong,
		pal.StatusCaution,
		pal.AccentPrimary,
	}
	pos := t * float64(len(stops)-1)
	i0 := int(math.Floor(pos))
	if i0 >= len(stops)-1 {
		return stops[len(stops)-1]
	}
	f := pos - float64(i0)
	a, b := stops[i0], stops[i0+1]
	var out color.NRGBA
	out.R = uint8(float64(a.R) + (float64(b.R)-float64(a.R))*f)
	out.G = uint8(float64(a.G) + (float64(b.G)-float64(a.G))*f)
	out.B = uint8(float64(a.B) + (float64(b.B)-float64(a.B))*f)
	out.A = 0xFF
	return out
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// Helper for thermal/ISAR heatmaps shared across panels.
func turboColor(t float64) color.RGBA {
	if math.IsNaN(t) || t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	r := math.Max(0, math.Min(1, 0.1357+t*(4.6153+t*(-42.6603+t*(132.1310+t*(-152.9423+t*59.2863))))))
	g := math.Max(0, math.Min(1, 0.0914+t*(2.2641+t*(1.4022+t*(-14.8726+t*(18.4264-t*6.8902))))))
	b := math.Max(0, math.Min(1, 0.1066+t*(12.7419+t*(-60.5820+t*(110.3627+t*(-89.9031+t*27.3482))))))
	return color.RGBA{R: uint8(r * 255), G: uint8(g * 255), B: uint8(b * 255), A: 255}
}
