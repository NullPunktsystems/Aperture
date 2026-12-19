package panels

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/slipstream"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures/aeroelastic"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// LayoutFlutter renders the Aeroelastic Static Trim, Reversal & Modal V-g / V-f
// Flutter sub-tab (#144), ready for direct wiring into StructVnPanel or Wave5AeroPanel.
func (s *AeroStructW8SubTab) LayoutFlutter(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	s.ensureInit()
	snap := s.Snapshot(ctrl)

	components.SetSliderNorm(&s.slLoadN, snap.LoadFactorN, -3.0, 9.0)
	components.SetSliderNorm(&s.slDynPress, snap.DynamicPressKPa, 0.25, 40.0)
	components.SetSliderNorm(&s.slEIScale, snap.EIScale, 0.25, 3.0)
	components.SetSliderNorm(&s.slGJScale, snap.GJScale, 0.25, 3.0)
	components.SetSliderNorm(&s.slFlutterVMax, snap.FlutterVMaxMS, 80.0, 500.0)

	viewLabels := []string{"V-g & V-f Flutter", "Static Deflection & Reversal"}
	activeView := viewLabels[0]
	if s.flutterChartIdx == 1 {
		activeView = viewLabels[1]
	}

	left := func(gtx layout.Context) layout.Dimensions {
		runLabel := "Run Aeroelastic & Flutter"
		if snap.FlutterComputing {
			runLabel = "Solving..."
		}
		rows := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Aeroelastic & Flutter Controls", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowEnum(gtx, th, &s.flutterViewEnum, "Chart View", activeView, viewLabels, false, func(sel string) {
					if sel == viewLabels[1] {
						s.flutterChartIdx = 1
					} else {
						s.flutterChartIdx = 0
					}
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Load Factor n", fmt.Sprintf("%+.2f g", snap.LoadFactorN), &s.slLoadN, snap.LoadFactorN, -3.0, 9.0)
				if ev.Changed || ev.DragEnd {
					s.SetFlutterParams(ev.Value, snap.DynamicPressKPa, snap.EIScale, snap.GJScale, snap.FlutterVMaxMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Dynamic Press q", fmt.Sprintf("%.2f kPa", snap.DynamicPressKPa), &s.slDynPress, snap.DynamicPressKPa, 0.25, 40.0)
				if ev.Changed || ev.DragEnd {
					s.SetFlutterParams(snap.LoadFactorN, ev.Value, snap.EIScale, snap.GJScale, snap.FlutterVMaxMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Bending EI Scale", fmt.Sprintf("%.2fx", snap.EIScale), &s.slEIScale, snap.EIScale, 0.25, 3.0)
				if ev.Changed || ev.DragEnd {
					s.SetFlutterParams(snap.LoadFactorN, snap.DynamicPressKPa, ev.Value, snap.GJScale, snap.FlutterVMaxMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Torsion GJ Scale", fmt.Sprintf("%.2fx", snap.GJScale), &s.slGJScale, snap.GJScale, 0.25, 3.0)
				if ev.Changed || ev.DragEnd {
					s.SetFlutterParams(snap.LoadFactorN, snap.DynamicPressKPa, snap.EIScale, ev.Value, snap.FlutterVMaxMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Sweep V_max", fmt.Sprintf("%.0f m/s", snap.FlutterVMaxMS), &s.slFlutterVMax, snap.FlutterVMaxMS, 80.0, 500.0)
				if ev.Changed || ev.DragEnd {
					s.SetFlutterParams(snap.LoadFactorN, snap.DynamicPressKPa, snap.EIScale, snap.GJScale, ev.Value)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &s.runFlutterClk, runLabel, snap.FlutterComputing, func() {
						s.RunFlutterAsync(ctrl)
					})
				})
			},
		}

		if snap.LastFlutterErr != "" {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Solver Error", snap.LastFlutterErr, false)
			})
		}

		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Flutter & Divergence Limits", true, nil)
		})
		if snap.Aeroelastic != nil {
			ae := snap.Aeroelastic
			if ae.Flutter != nil {
				fl := ae.Flutter
				vFlut := "Clear (> V_max)"
				if fl.FoundFlutter {
					vFlut = fmt.Sprintf("%.1f m/s (%.1f Hz)", fl.VFlutterMS, fl.FFlutterHz)
				}
				rows = append(rows,
					func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Flutter Speed", vFlut, false)
					},
					func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Modes (Bend/Tors)", fmt.Sprintf("%.1f / %.1f Hz", fl.NaturalBendingHz, fl.NaturalTorsionHz), true)
					},
				)
			}
			if ae.StaticTrim != nil {
				tr := ae.StaticTrim
				rows = append(rows,
					func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Divergence V_D", fmt.Sprintf("%.1f m/s", tr.VDivergenceMS), false)
					},
					func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Tip Deflection w", fmt.Sprintf("%+.3f m", tr.TipDeflectionM), true)
					},
					func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Tip Elastic Twist", fmt.Sprintf("%+.2f deg", tr.TipTwistRad*180.0/math.Pi), false)
					},
				)
			}
			if ae.Reversal != nil {
				rv := ae.Reversal
				revTxt := "None in range"
				if rv.FoundReversal {
					revTxt = fmt.Sprintf("%.1f m/s", rv.VReversalMS)
				}
				rows = append(rows, func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Aileron Reversal", revTxt, true)
				})
			}
		}

		s.flutterCtrlList.Axis = layout.Vertical
		return s.flutterCtrlList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	right := func(gtx layout.Context) layout.Dimensions {
		if snap.Aeroelastic == nil || snap.Aeroelastic.Flutter == nil {
			msg := "Click 'Run Aeroelastic & Flutter' to compute 3D static trim, aileron reversal, and Theodorsen V-g / V-f curves."
			if snap.FlutterComputing {
				msg = "Solving coupled 3D beam-torsion aeroelastic trim and modal flutter..."
			}
			return textLinesPanel(gtx, th, []string{msg})
		}

		if s.flutterChartIdx == 1 {
			return s.layoutStaticReversalCharts(gtx, th, snap.Aeroelastic)
		}
		return s.layoutVgVfCharts(gtx, th, snap.Aeroelastic.Flutter)
	}

	return layoutW8SplitPane(gtx, left, right)
}

func (s *AeroStructW8SubTab) layoutVgVfCharts(gtx layout.Context, th *theme.Theme, fl *aeroelastic.CoupledFlutterResult) layout.Dimensions {
	bV, bG, bF := extractFlutterPoints(fl.BendingCurve)
	tV, tG, tF := extractFlutterPoints(fl.TorsionCurve)

	zeroX := bV
	if len(zeroX) == 0 {
		zeroX = tV
	}
	zeroY := make([]float64, len(zeroX))

	vgSeries := []plot.SeriesData{
		{Name: "Bending Mode g", X: bV, Y: bG},
		{Name: "Torsion Mode g", X: tV, Y: tG},
		{Name: "Flutter Boundary (g=0)", X: zeroX, Y: zeroY},
	}
	vfSeries := []plot.SeriesData{
		{Name: "Bending Mode f", X: bV, Y: bF},
		{Name: "Torsion Mode f", X: tV, Y: tF},
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return charts.LayoutInteractive(gtx, th, &s.chartVg, plot.PlotSpec{
				Kind:   plot.KindLine,
				Title:  "V-g Modal Damping (g > 0 Unstable Flutter)",
				XAxis:  plot.AxisSpec{Label: "Airspeed V", Unit: "m/s"},
				YAxis:  plot.AxisSpec{Label: "Damping g"},
				Series: vgSeries,
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return charts.LayoutInteractive(gtx, th, &s.chartVf, plot.PlotSpec{
				Kind:   plot.KindLine,
				Title:  "V-f Modal Frequency Coalescence",
				XAxis:  plot.AxisSpec{Label: "Airspeed V", Unit: "m/s"},
				YAxis:  plot.AxisSpec{Label: "Frequency", Unit: "Hz"},
				Series: vfSeries,
			})
		}),
	)
}

func (s *AeroStructW8SubTab) layoutStaticReversalCharts(gtx layout.Context, th *theme.Theme, ae *app.Wave5AeroelasticSummary) layout.Dimensions {
	var defSeries []plot.SeriesData
	if ae.StaticTrim != nil && len(ae.StaticTrim.Y) > 0 {
		defSeries = []plot.SeriesData{
			{Name: "Bending w(y) [m]", X: ae.StaticTrim.Y, Y: ae.StaticTrim.DeflectionWM},
		}
	}
	var revSeries []plot.SeriesData
	if ae.Reversal != nil && len(ae.Reversal.Curve) > 0 {
		rvV := make([]float64, 0, len(ae.Reversal.Curve))
		rvEff := make([]float64, 0, len(ae.Reversal.Curve))
		for _, pt := range ae.Reversal.Curve {
			rvV = append(rvV, pt.AirspeedMS)
			rvEff = append(rvEff, pt.EffectivenessRatio)
		}
		revSeries = []plot.SeriesData{
			{Name: "Roll Effectiveness (Cl_da_el / Cl_da_rig)", X: rvV, Y: rvEff},
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(defSeries) == 0 {
				return textLinesPanel(gtx, th, []string{"No static deflection stations computed."})
			}
			return charts.LayoutInteractive(gtx, th, &s.chartDeflect, plot.PlotSpec{
				Kind:   plot.KindLine,
				Title:  "Spanwise Aeroelastic Wing Deflection w(y)",
				XAxis:  plot.AxisSpec{Label: "Semi-Span Y", Unit: "m"},
				YAxis:  plot.AxisSpec{Label: "Deflection w", Unit: "m"},
				Series: defSeries,
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(revSeries) == 0 {
				return textLinesPanel(gtx, th, []string{"No aileron reversal curve computed."})
			}
			return charts.LayoutInteractive(gtx, th, &s.chartReversal, plot.PlotSpec{
				Kind:   plot.KindLine,
				Title:  "Aileron Control Effectiveness vs Airspeed",
				XAxis:  plot.AxisSpec{Label: "Airspeed V", Unit: "m/s"},
				YAxis:  plot.AxisSpec{Label: "Effectiveness Ratio"},
				Series: revSeries,
			})
		}),
	)
}

func extractFlutterPoints(curve []aeroelastic.ModalFlutterPoint) (v, g, f []float64) {
	v = make([]float64, 0, len(curve))
	g = make([]float64, 0, len(curve))
	f = make([]float64, 0, len(curve))
	for _, pt := range curve {
		v = append(v, pt.VelocityMS)
		g = append(g, pt.DampingG)
		f = append(f, pt.FreqHz)
	}
	return v, g, f
}

func buildW8VLMMesh(m *model.AircraftModel) (*aero.VLMMesh, error) {
	if m == nil || len(m.Geometry.Wings) == 0 {
		m = defaultW8ReferenceModel()
	}
	wings := make([]*component.EvaluatedWing, 0, len(m.Geometry.Wings))
	for _, ws := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(ws, 21)
		if err != nil {
			continue
		}
		wings = append(wings, ew)
	}
	if len(wings) == 0 {
		return nil, errors.New("wave5: failed to evaluate wing surfaces")
	}
	gm := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      4,
		NSpanPerSeg: 8,
		CosineChord: true,
	})
	vlm := geombridge.ConvertVLMMesh(m, gm)
	if vlm == nil || len(vlm.Panels) == 0 {
		return nil, errors.New("wave5: empty VLM panel mesh")
	}
	return vlm, nil
}

func buildW8Rotors(m *model.AircraftModel, thrustScale float64) []slipstream.RotorSpec {
	var rotors []slipstream.RotorSpec
	if m != nil {
		for i, p := range m.Propulsion {
			if p.PropDiamM <= 0.05 {
				continue
			}
			r := 0.5 * p.PropDiamM
			thrust := p.MaxThrustN
			if thrust <= 0 {
				thrust = 40.0
			}
			rotors = append(rotors, slipstream.RotorSpec{
				ID:            fmt.Sprintf("prop_%d", i),
				DiskCenterCAD: p.ThrustPointCAD,
				RadiusM:       r,
				ThrustN:       0.65 * thrust * thrustScale,
				RotationSense: 1,
			})
		}
	}
	if len(rotors) == 0 {
		// Place twin symmetric tractor/DEP disks ahead of the main wing leading edge
		// so jet/glider/blank models still produce a physical blown-wing study.
		wingX, wingZ := 0.0, 0.0
		bHalf, cRef := 1.6, 0.44
		thrustBase := 45.0
		if m != nil {
			if m.Ref.BRef > 0.4 {
				bHalf = 0.5 * m.Ref.BRef
			}
			if m.Ref.CRef > 0.1 {
				cRef = m.Ref.CRef
			}
			if len(m.Geometry.Wings) > 0 {
				w0 := m.Geometry.Wings[0]
				wingX = w0.OriginCAD.X
				wingZ = w0.OriginCAD.Z
			}
			for _, p := range m.Propulsion {
				if p.MaxThrustN > thrustBase {
					thrustBase = 0.15 * p.MaxThrustN
				}
			}
		}
		rad := math.Max(0.28*cRef, 0.22)
		yOff := math.Max(0.30*bHalf, rad*1.2)
		xDisk := wingX - 0.35*cRef
		rotors = []slipstream.RotorSpec{
			{
				ID:            "tractor_port",
				DiskCenterCAD: math3d.Vec3{X: xDisk, Y: -yOff, Z: wingZ},
				RadiusM:       rad,
				ThrustN:       thrustBase * thrustScale,
				RotationSense: 1,
			},
			{
				ID:            "tractor_stbd",
				DiskCenterCAD: math3d.Vec3{X: xDisk, Y: yOff, Z: wingZ},
				RadiusM:       rad,
				ThrustN:       thrustBase * thrustScale,
				RotationSense: -1,
			},
		}
	}
	return rotors
}

func buildW8AeroelasticSpec(m *model.AircraftModel, hw *hardware.HardwareLayout, eiScale, gjScale float64) aeroelastic.WingSpec {
	if m == nil {
		m = defaultW8ReferenceModel()
	}
	roll := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
		OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
	})
	acMass := math.Max(roll.SAWE.TotalMassKg, 20.0)
	spanHalf := math.Max(0.5*m.Ref.BRef, 1.0)
	cRoot := math.Max(m.Ref.CRef*1.2, 0.25)
	cTip := math.Max(m.Ref.CRef*0.7, 0.15)
	sweep := 0.12
	if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
		ws := m.Geometry.Wings[0]
		s0 := ws.Sections[0]
		sN := ws.Sections[len(ws.Sections)-1]
		if sN.SpanY > 0.1 {
			spanHalf = sN.SpanY
		}
		if s0.Chord > 0.05 {
			cRoot = s0.Chord
		}
		if sN.Chord > 0.04 {
			cTip = sN.Chord
		}
		sweep = sN.SweepRad
	}

	const nSta = 8
	stations := make([]aeroelastic.BeamStation, nSta)
	weightScale := math.Max(acMass/25.0, 0.25)
	for i := 0; i < nSta; i++ {
		eta := float64(i+1) / float64(nSta)
		c := cRoot + (cTip-cRoot)*eta
		ailW := 0.0
		if eta >= 0.55 {
			ailW = 1.0
		}
		stations[i] = aeroelastic.BeamStation{
			YM:                eta * spanHalf,
			ChordM:            c,
			EI:                2.4e5 * weightScale * eiScale * math.Pow(c/cRoot, 3),
			GJ:                1.6e5 * weightScale * gjScale * math.Pow(c/cRoot, 3),
			XEAChordFrac:      0.35,
			XACChordFrac:      0.25,
			XCGChordFrac:      0.43,
			MassPerSpanKgM:    math.Max(0.12*acMass/spanHalf*(1.1-0.4*eta), 0.35),
			PolarInertiaEAKgM: math.Max(0.008*acMass*c*c/spanHalf, 0.005),
			AileronWeight:     ailW,
		}
	}

	return aeroelastic.WingSpec{
		Name:           m.Meta.Name,
		SpanHalfM:      spanHalf,
		SweepEARad:     math.Max(math.Min(sweep, 0.75), -0.35),
		AircraftMassKg: acMass,
		RhoKgM3:        1.225,
		Mach:           0.25,
		Stations:       stations,
	}
}

func defaultW8ReferenceModel() *model.AircraftModel {
	return &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "ref-utility", Name: "Reference Utility Wing", Classification: "ga"},
		Ref:    model.ReferenceGeom{SRef: 1.4, BRef: 3.2, CRef: 0.44},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.50, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 1.6, Chord: 0.36, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
			},
		},
	}
}

func layoutW8SplitPane(gtx layout.Context, leftW, rightW layout.Widget) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Dp(unit.Dp(272))
			if w > gtx.Constraints.Max.X/2 {
				w = gtx.Constraints.Max.X / 2
			}
			gtx.Constraints.Min.X = w
			gtx.Constraints.Max.X = w
			return leftW(gtx)
		}),
		layout.Flexed(1, rightW),
	)
}

func finiteW8(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
