package panels

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/acoustics"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/groundeffect"
	"github.com/NullPunktsystems/Aperture/pkg/flight/oei"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func (p *SafetyAcousticsPanel) buildFOVRows(
	th *theme.Theme,
	params SafetyAcousticsParams,
	snap SafetyAcousticsSnapshot,
) []layout.Widget {
	ck := params.Cockpit
	sn := params.Sensor

	components.SetSliderNorm(&p.slEyeX, ck.DesignEyePointCAD.X, -1.0, 6.0)
	components.SetSliderNorm(&p.slEyeZ, ck.DesignEyePointCAD.Z, -0.5, 2.5)
	components.SetSliderNorm(&p.slApproachAlpha, ck.ApproachAlphaDeg, 0.0, 15.0)
	components.SetSliderNorm(&p.slGlidepathDeg, ck.GlidepathDeg, 1.0, 7.0)
	components.SetSliderNorm(&p.slSensorX, sn.OriginCAD.X, -1.0, 6.0)
	components.SetSliderNorm(&p.slSensorZ, sn.OriginCAD.Z, -2.0, 2.0)
	components.SetSliderNorm(&p.slSensorPan, sn.PanDeg, -180.0, 180.0)
	components.SetSliderNorm(&p.slSensorTilt, sn.TiltDeg, -90.0, 45.0)
	components.SetSliderNorm(&p.slSensorHFOV, sn.HFOVDeg, 10.0, 140.0)
	components.SetSliderNorm(&p.slSensorVFOV, sn.VFOVDeg, 10.0, 120.0)

	shapeIdx := int(sn.Shape)
	if shapeIdx < 0 || shapeIdx >= len(fovShapeLabels) {
		shapeIdx = 0
	}

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		var kpis []components.KPI
		if snap.CockpitVis != nil && snap.SensorFOV != nil {
			cv := snap.CockpitVis
			sf := snap.SensorFOV
			saeTone := components.ToneNominal
			if !cv.MeetsSAEAS580 {
				saeTone = components.ToneCaution
			}
			fovTone := components.ToneNominal
			if sf.UnobstructedPct < 80.0 {
				fovTone = components.ToneCaution
			}
			if sf.UnobstructedPct < 50.0 {
				fovTone = components.ToneCritical
			}
			kpis = []components.KPI{
				{Label: "Over-Nose Down", Value: fmt.Sprintf("%.1f deg", cv.OverNoseDownAngleDeg), Tone: saeTone},
				{Label: "Horizon Clear", Value: fmt.Sprintf("%.0f%%", cv.PanoramicHorizonClearPct), Tone: saeTone},
				{Label: "Sensor Clear", Value: fmt.Sprintf("%.1f%%", sf.UnobstructedPct), Tone: fovTone},
			}
		} else {
			kpis = []components.KPI{
				{Label: "Over-Nose Down", Value: "--", Tone: components.ToneNeutral},
				{Label: "Horizon Clear", Value: "--", Tone: components.ToneNeutral},
				{Label: "Sensor Clear", Value: "--", Tone: components.ToneNeutral},
			}
		}
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 3, kpis)
		})
	})

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Show 3D FOV Cones in Viewport", params.ShowFOVCones, true, &p.togShowFOV, func() {
				p.SetShowFOVCones(!params.ShowFOVCones)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Cockpit Eye X", fmt.Sprintf("%.2f m", ck.DesignEyePointCAD.X), &p.slEyeX, ck.DesignEyePointCAD.X, -1.0, 6.0)
			if ev.Changed || ev.DragEnd {
				next := ck
				next.DesignEyePointCAD.X = ev.Value
				p.SetFOVParams(next, sn)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Cockpit Eye Z", fmt.Sprintf("%.2f m", ck.DesignEyePointCAD.Z), &p.slEyeZ, ck.DesignEyePointCAD.Z, -0.5, 2.5)
			if ev.Changed || ev.DragEnd {
				next := ck
				next.DesignEyePointCAD.Z = ev.Value
				p.SetFOVParams(next, sn)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Approach Alpha", fmt.Sprintf("%.1f deg", ck.ApproachAlphaDeg), &p.slApproachAlpha, ck.ApproachAlphaDeg, 0.0, 15.0)
			if ev.Changed || ev.DragEnd {
				next := ck
				next.ApproachAlphaDeg = ev.Value
				p.SetFOVParams(next, sn)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Glidepath", fmt.Sprintf("%.1f deg", ck.GlidepathDeg), &p.slGlidepathDeg, ck.GlidepathDeg, 1.0, 7.0)
			if ev.Changed || ev.DragEnd {
				next := ck
				next.GlidepathDeg = ev.Value
				p.SetFOVParams(next, sn)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowEnum(gtx, th, &p.enumFOVShape, "Gimbal Cone Shape", fovShapeLabels[shapeIdx], fovShapeLabels, false, func(sel string) {
				next := sn
				if sel == fovShapeLabels[1] {
					next.Shape = fov.FOVCircular
				} else {
					next.Shape = fov.FOVRectangular
				}
				p.SetFOVParams(ck, next)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Gimbal Origin X", fmt.Sprintf("%.2f m", sn.OriginCAD.X), &p.slSensorX, sn.OriginCAD.X, -1.0, 6.0)
			if ev.Changed || ev.DragEnd {
				next := sn
				next.OriginCAD.X = ev.Value
				p.SetFOVParams(ck, next)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Gimbal Origin Z", fmt.Sprintf("%.2f m", sn.OriginCAD.Z), &p.slSensorZ, sn.OriginCAD.Z, -2.0, 2.0)
			if ev.Changed || ev.DragEnd {
				next := sn
				next.OriginCAD.Z = ev.Value
				p.SetFOVParams(ck, next)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Gimbal Azimuth", fmt.Sprintf("%+.0f deg", sn.PanDeg), &p.slSensorPan, sn.PanDeg, -180.0, 180.0)
			if ev.Changed || ev.DragEnd {
				next := sn
				next.PanDeg = ev.Value
				p.SetFOVParams(ck, next)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Gimbal Elevation", fmt.Sprintf("%+.0f deg", sn.TiltDeg), &p.slSensorTilt, sn.TiltDeg, -90.0, 45.0)
			if ev.Changed || ev.DragEnd {
				next := sn
				next.TiltDeg = ev.Value
				p.SetFOVParams(ck, next)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "HFOV / Cone Angle", fmt.Sprintf("%.0f deg", sn.HFOVDeg), &p.slSensorHFOV, sn.HFOVDeg, 10.0, 140.0)
			if ev.Changed || ev.DragEnd {
				next := sn
				next.HFOVDeg = ev.Value
				p.SetFOVParams(ck, next)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Vertical FOV", fmt.Sprintf("%.0f deg", sn.VFOVDeg), &p.slSensorVFOV, sn.VFOVDeg, 10.0, 120.0)
			if ev.Changed || ev.DragEnd {
				next := sn
				next.VFOVDeg = ev.Value
				p.SetFOVParams(ck, next)
			}
			return dims
		},
	)

	if snap.SensorFOV != nil {
		breakdown := formatOcclusionBreakdown(snap.SensorFOV.OcclusionByCategory)
		saeLabel := "FAIL"
		if snap.CockpitVis != nil && snap.CockpitVis.MeetsSAEAS580 {
			saeLabel = "PASS"
		}
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			line := fmt.Sprintf("SAE AS580B: %s | Occluders: %d meshes, %d prop disks | Blocked %.1f%% (%s)",
				saeLabel, snap.OccluderCount, snap.PropDiskCount, snap.SensorFOV.OccludedPct, breakdown)
			return layoutSafetyInfoLine(gtx, th, line)
		})
	}
	return rows
}

func (p *SafetyAcousticsPanel) buildAcousticsRows(
	th *theme.Theme,
	params SafetyAcousticsParams,
	snap SafetyAcousticsSnapshot,
) []layout.Widget {
	components.SetSliderNorm(&p.slObsDistM, params.ObserverDistM, 20.0, 500.0)
	components.SetSliderNorm(&p.slRotorRPM, params.RotorRPM, 600.0, 9000.0)
	components.SetSliderNorm(&p.slNumBlades, float64(params.NumBlades), 2.0, 6.0)
	components.SetSliderNorm(&p.slFlightSpeed, params.FlightSpeedMPS, 0.0, 120.0)

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		var kpis []components.KPI
		if snap.Observer != nil {
			ob := snap.Observer
			dbaTone := components.ToneNominal
			if ob.DBALevel >= 75.0 {
				dbaTone = components.ToneCaution
			}
			if ob.DBALevel >= 85.0 {
				dbaTone = components.ToneCritical
			}
			machTone := components.ToneNominal
			if ob.HelicalTipMach >= 0.85 {
				machTone = components.ToneCritical
			} else if ob.HelicalTipMach >= 0.72 {
				machTone = components.ToneCaution
			}
			kpis = []components.KPI{
				{Label: "Observer dBA", Value: fmt.Sprintf("%.1f dBA", ob.DBALevel), Tone: dbaTone},
				{Label: "BPF / OASPL", Value: fmt.Sprintf("%.0f Hz / %.1f dB", ob.BPFHz, ob.OASPLDB), Tone: components.ToneNeutral},
				{Label: "Helical Tip M", Value: fmt.Sprintf("M %.2f", ob.HelicalTipMach), Tone: machTone},
			}
		} else {
			kpis = []components.KPI{
				{Label: "Observer dBA", Value: "--", Tone: components.ToneNeutral},
				{Label: "BPF / OASPL", Value: "--", Tone: components.ToneNeutral},
				{Label: "Helical Tip M", Value: "--", Tone: components.ToneNeutral},
			}
		}
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 3, kpis)
		})
	})

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Observer Distance", fmt.Sprintf("%.0f m", params.ObserverDistM), &p.slObsDistM, params.ObserverDistM, 20.0, 500.0)
			if ev.Changed || ev.DragEnd {
				p.SetAcousticsParams(ev.Value, params.RotorRPM, params.NumBlades, params.FlightSpeedMPS)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Rotor RPM", fmt.Sprintf("%.0f RPM", params.RotorRPM), &p.slRotorRPM, params.RotorRPM, 600.0, 9000.0)
			if ev.Changed || ev.DragEnd {
				p.SetAcousticsParams(params.ObserverDistM, ev.Value, params.NumBlades, params.FlightSpeedMPS)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Blade Count", fmt.Sprintf("%d blades", params.NumBlades), &p.slNumBlades, float64(params.NumBlades), 2.0, 6.0)
			if ev.Changed || ev.DragEnd {
				p.SetAcousticsParams(params.ObserverDistM, params.RotorRPM, int(math.Round(ev.Value)), params.FlightSpeedMPS)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Flight Speed", fmt.Sprintf("%.0f m/s", params.FlightSpeedMPS), &p.slFlightSpeed, params.FlightSpeedMPS, 0.0, 120.0)
			if ev.Changed || ev.DragEnd {
				p.SetAcousticsParams(params.ObserverDistM, params.RotorRPM, params.NumBlades, ev.Value)
			}
			return dims
		},
	)

	if snap.Observer != nil && snap.NoiseGrid != nil {
		ob := snap.Observer
		gr := snap.NoiseGrid
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			line := fmt.Sprintf("Prop D=%.2f m | Tonal %.1f dB / Broadband %.1f dB | Peak Footprint %.1f dBA (>65 dBA: %.2f ha)",
				snap.PropDiamM, ob.TonalOASPLDB, ob.BroadbandOASPLDB, gr.PeakDBA, gr.AreaAboveThresholdM2[65.0]/10000.0)
			return layoutSafetyInfoLine(gtx, th, line)
		})
	}

	specChart, contChart := buildAcousticsCharts(snap.Observer, snap.NoiseGrid)
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return layoutSafetyChartCard(gtx, th, &p.acoustSpecCh, specChart, 190)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layoutSafetyChartCard(gtx, th, &p.acoustContCh, contChart, 190)
		},
	)
	return rows
}

func layoutSafetyInfoLine(gtx layout.Context, th *theme.Theme, text string) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := panelLabel(th, text)
		lbl.TextSize = unit.Sp(12)
		lbl.Color = th.Pal.TextSecondary
		return lbl.Layout(gtx)
	})
}

func layoutSafetyChartCard(gtx layout.Context, th *theme.Theme, st *charts.State, spec plot.PlotSpec, heightDp int) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(6), Bottom: unit.Dp(6)}, func(gtx layout.Context) layout.Dimensions {
			px := gtx.Dp(unit.Dp(heightDp))
			gtx.Constraints.Min.Y = px
			gtx.Constraints.Max.Y = px
			if len(spec.Series) == 0 {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := panelLabel(th, "Awaiting solver output...")
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextMuted
					return lbl.Layout(gtx)
				})
			}
			return charts.LayoutInteractive(gtx, th, st, spec)
		})
	})
}

func buildIGEComparisonCharts(sweep []groundeffect.Comparison) (plot.PlotSpec, plot.PlotSpec) {
	if len(sweep) < 2 {
		return plot.PlotSpec{Title: "IGE vs. OGE Lift (CL)"}, plot.PlotSpec{Title: "IGE vs. OGE Induced Drag (CDi)"}
	}
	hb := make([]float64, 0, len(sweep))
	clIGE := make([]float64, 0, len(sweep))
	clOGE := make([]float64, 0, len(sweep))
	cdIGE := make([]float64, 0, len(sweep))
	cdOGE := make([]float64, 0, len(sweep))
	for _, s := range sweep {
		if s.IGE == nil || s.OGE == nil {
			continue
		}
		hb = append(hb, s.HeightOverSpan)
		clIGE = append(clIGE, s.IGE.CL)
		clOGE = append(clOGE, s.OGE.CL)
		cdIGE = append(cdIGE, s.IGE.CDi)
		cdOGE = append(cdOGE, s.OGE.CDi)
	}
	clSpec := plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: "Mirror-VLM Lift: IGE vs. OGE",
		XAxis: plot.AxisSpec{Label: "Height Ratio h/b"},
		YAxis: plot.AxisSpec{Label: "CL"},
		Series: []plot.SeriesData{
			{Name: "CL (IGE)", X: hb, Y: clIGE},
			{Name: "CL (OGE)", X: hb, Y: clOGE},
		},
	}
	cdSpec := plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: "Mirror-VLM Induced Drag: IGE vs. OGE",
		XAxis: plot.AxisSpec{Label: "Height Ratio h/b"},
		YAxis: plot.AxisSpec{Label: "CDi"},
		Series: []plot.SeriesData{
			{Name: "CDi (IGE)", X: hb, Y: cdIGE},
			{Name: "CDi (OGE)", X: hb, Y: cdOGE},
		},
	}
	return clSpec, cdSpec
}

func buildAcousticsCharts(obs *acoustics.ObserverResult, grid *acoustics.NoiseContourGrid) (plot.PlotSpec, plot.PlotSpec) {
	specChart := plot.PlotSpec{Title: "BPF Tonal & Broadband Spectrum (dBA)"}
	if obs != nil && (len(obs.Harmonics) > 0 || len(obs.BroadbandSpectrum) > 0) {
		var series []plot.SeriesData
		if len(obs.Harmonics) > 0 {
			fx := make([]float64, 0, len(obs.Harmonics))
			fy := make([]float64, 0, len(obs.Harmonics))
			for _, h := range obs.Harmonics {
				fx = append(fx, h.FrequencyHz)
				fy = append(fy, h.AWeightedDBA)
			}
			series = append(series, plot.SeriesData{Name: "BPF Tonal (dBA)", X: fx, Y: fy})
		}
		if len(obs.BroadbandSpectrum) > 0 {
			bx := make([]float64, 0, len(obs.BroadbandSpectrum))
			by := make([]float64, 0, len(obs.BroadbandSpectrum))
			for _, b := range obs.BroadbandSpectrum {
				bx = append(bx, b.FrequencyHz)
				by = append(by, b.AWeightedDBA)
			}
			series = append(series, plot.SeriesData{Name: "Broadband 1/3-Oct (dBA)", X: bx, Y: by})
		}
		specChart = plot.PlotSpec{
			Kind:   plot.KindLine,
			Title:  "BPF Tonal & Broadband Spectrum (dBA)",
			XAxis:  plot.AxisSpec{Label: "Frequency", Unit: "Hz"},
			YAxis:  plot.AxisSpec{Label: "Level", Unit: "dBA"},
			Series: series,
		}
	}

	contChart := plot.PlotSpec{Title: "Flyover Ground-Track dBA Contour"}
	if grid != nil && len(grid.XCoordsM) >= 2 && len(grid.DBA) >= 2 {
		midY := len(grid.DBA) / 2
		sideY := 0
		if len(grid.DBA) >= 4 {
			sideY = len(grid.DBA) / 4
		}
		contChart = plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: "Flyover Ground-Track dBA Contour",
			XAxis: plot.AxisSpec{Label: "Ground Track X", Unit: "m"},
			YAxis: plot.AxisSpec{Label: "Sound Level", Unit: "dBA"},
			Series: []plot.SeriesData{
				{Name: "Centerline (Y=0)", X: grid.XCoordsM, Y: grid.DBA[midY]},
				{Name: fmt.Sprintf("Sideline (Y=%.0fm)", grid.YCoordsM[sideY]), X: grid.XCoordsM, Y: grid.DBA[sideY]},
			},
		}
	}
	return specChart, contChart
}

// --- Live Model Binding Helpers ---

func isFiniteF64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func deriveAircraftScalars(m *model.AircraftModel, hw *hardware.HardwareLayout) (massKg, sRef, bRef float64) {
	massKg, sRef, bRef = 950.0, 16.2, 11.0
	if m == nil {
		return massKg, sRef, bRef
	}
	rollup := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
		OML:          mass.OMLMassOptions{IncludeDefaultAutoShell: true},
		FuelFraction: 1.0,
	})
	if rollup.SAWE.TotalMassKg > 0 {
		massKg = rollup.SAWE.TotalMassKg
	}
	if m.Ref.SRef > 0.05 {
		sRef = m.Ref.SRef
	}
	if m.Ref.BRef > 0.2 {
		bRef = m.Ref.BRef
	}
	return massKg, sRef, bRef
}

func derivePropSpecFromModel(m *model.AircraftModel, bRef float64) (diamM float64, blades int) {
	diamM = clampPanelFloat(0.16*bRef, 0.28, 3.60)
	blades = 3
	if m == nil {
		return diamM, blades
	}
	for _, ps := range m.Propulsion {
		if ps.PropDiamM > 0.05 {
			diamM = ps.PropDiamM
			if ps.PropBlades >= 2 && ps.PropBlades <= 8 {
				blades = ps.PropBlades
			}
			return diamM, blades
		}
	}
	return diamM, blades
}

func mapPropulsorType(modelType string) oei.PropulsorType {
	switch strings.ToLower(strings.TrimSpace(modelType)) {
	case "turbofan", "turbojet":
		return oei.PropulsorTurbofanJet
	case "electric":
		return oei.PropulsorEDF
	default:
		return oei.PropulsorPropeller
	}
}

func buildOEIEnginesFromModel(m *model.AircraftModel, massKg, bRef, fallbackDiam float64) ([]oei.EngineSpec, string) {
	yArm := math.Max(0.25, 0.22*bRef)
	defaultThrust := math.Max(50.0, massKg*9.80665*0.24)
	var engines []oei.EngineSpec

	if m != nil {
		for idx, ps := range m.Propulsion {
			cnt := ps.Count
			if cnt <= 0 {
				cnt = 1
			}
			thrust := ps.MaxThrustN
			if thrust <= 0 {
				thrust = defaultThrust
			}
			diam := ps.PropDiamM
			if diam <= 0.05 {
				diam = fallbackDiam
			}
			ptype := mapPropulsorType(ps.Type)
			baseID := ps.ID
			if baseID == "" {
				baseID = fmt.Sprintf("eng_%d", idx+1)
			}
			if cnt == 1 {
				engines = append(engines, oei.EngineSpec{
					ID:                baseID,
					Type:              ptype,
					LateralYM:         ps.ThrustPointCAD.Y,
					VerticalZM:        -ps.ThrustPointCAD.Z,
					AxialXM:           -ps.ThrustPointCAD.X,
					MaxTakeoffThrustN: thrust,
					DiameterM:         diam,
				})
			} else {
				lat := math.Abs(ps.ThrustPointCAD.Y)
				if lat < 0.15 {
					lat = yArm
				}
				for k := 0; k < cnt; k++ {
					sign := -1.0
					side := "L"
					if k%2 == 1 {
						sign = 1.0
						side = "R"
					}
					scale := 1.0 + 0.35*float64(k/2)
					engines = append(engines, oei.EngineSpec{
						ID:                fmt.Sprintf("%s_%s%d", baseID, side, k/2+1),
						Type:              ptype,
						LateralYM:         sign * lat * scale,
						VerticalZM:        -ps.ThrustPointCAD.Z,
						AxialXM:           -ps.ThrustPointCAD.X,
						MaxTakeoffThrustN: thrust,
						DiameterM:         diam,
					})
				}
			}
		}
	}

	if len(engines) >= 2 {
		// Ensure at least one engine has a non-zero lateral arm for asymmetric OEI yaw.
		hasArm := false
		for _, e := range engines {
			if math.Abs(e.LateralYM) >= 0.10 {
				hasArm = true
				break
			}
		}
		if !hasArm {
			for i := range engines {
				if i%2 == 0 {
					engines[i].LateralYM = -yArm
				} else {
					engines[i].LateralYM = yArm
				}
			}
		}
		return engines, ""
	}

	// Single-engine or propulsion-free aircraft: synthesize a twin-engine OEI baseline from live thrust/mass.
	thrust := defaultThrust
	diam := fallbackDiam
	ptype := oei.PropulsorPropeller
	if len(engines) == 1 {
		thrust = math.Max(50.0, 0.5*engines[0].MaxTakeoffThrustN)
		diam = engines[0].DiameterM
		ptype = engines[0].Type
	}
	twin := []oei.EngineSpec{
		{ID: "eng_port", Type: ptype, LateralYM: -yArm, MaxTakeoffThrustN: thrust, DiameterM: diam},
		{ID: "eng_stbd", Type: ptype, LateralYM: yArm, MaxTakeoffThrustN: thrust, DiameterM: diam},
	}
	return twin, "Single-engine airframe: evaluating twin-engine OEI baseline scaled to live mass & thrust."
}

func deriveLateralDerivs(ctrl *app.Controller) oei.LateralDerivatives {
	d := oei.LateralDerivatives{
		CYBeta: -0.38, CYDeltaA: 0.0, CYDeltaR: 0.19,
		ClBeta: -0.085, ClDeltaA: -0.165, ClDeltaR: 0.014,
		CnBeta: 0.095, CnDeltaA: -0.010, CnDeltaR: -0.085,
	}
	if ctrl == nil {
		return d
	}
	if ctrl.LiveAero.CnBeta > 0.01 && isFiniteF64(ctrl.LiveAero.CnBeta) {
		d.CnBeta = ctrl.LiveAero.CnBeta
	}
	if ctrl.LiveAero.ClBeta < -0.005 && isFiniteF64(ctrl.LiveAero.ClBeta) {
		d.ClBeta = ctrl.LiveAero.ClBeta
	}
	return d
}

func buildSafetyVLMMesh(m *model.AircraftModel) (*aero.VLMMesh, error) {
	var rawSpecs []model.WingSpec
	if m != nil && len(m.Geometry.Wings) > 0 {
		rawSpecs = m.Geometry.Wings
	} else {
		rawSpecs = []model.WingSpec{{
			ID:        "main_wing",
			Name:      "Main Wing",
			Role:      "main_wing",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 2.2, Y: 0, Z: 0.1},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 1.8, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				{SpanY: 5.5, Chord: 1.1, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			},
		}}
	}
	wings := make([]*component.EvaluatedWing, 0, len(rawSpecs))
	for _, ws := range rawSpecs {
		cp := ws
		cp.Sections = make([]model.WingSection, len(ws.Sections))
		copy(cp.Sections, ws.Sections)
		for i := range cp.Sections {
			if cp.Sections[i].Airfoil.Type == "" {
				cp.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: "2412"}
			}
		}
		if ew, err := component.EvaluateWing(cp, 21); err == nil && ew != nil {
			wings = append(wings, ew)
		}
	}
	if len(wings) == 0 {
		return nil, errors.New("no valid wings for VLM ground-effect mesh")
	}
	gm := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      4,
		NSpanPerSeg: 8,
		CosineChord: true,
	})
	vlm := geombridge.ConvertVLMMesh(m, gm)
	if vlm == nil || len(vlm.Panels) == 0 {
		return nil, errors.New("empty VLM panel mesh")
	}
	if vlm.Ref.SRef <= 0 {
		vlm.Ref.SRef = 16.2
	}
	if vlm.Ref.BRef <= 0 {
		vlm.Ref.BRef = 11.0
	}
	if vlm.Ref.CRef <= 0 {
		vlm.Ref.CRef = vlm.Ref.SRef / vlm.Ref.BRef
	}
	return vlm, nil
}

func safeGroundHeightForVLM(vlm *aero.VLMMesh, alphaRad, desiredH float64) float64 {
	if vlm == nil {
		return math.Max(1.0, desiredH)
	}
	pivot := vlm.Ref.MRCCAD
	cosA, sinA := math.Cos(alphaRad), math.Sin(alphaRad)
	minDelta := 0.0
	checkPt := func(pt math3d.Vec3) {
		rel := pt.Sub(pivot)
		dz := -rel.X*sinA + rel.Z*cosA
		if dz < minDelta {
			minDelta = dz
		}
	}
	for _, pnl := range vlm.Panels {
		checkPt(pnl.BoundA)
		checkPt(pnl.BoundB)
		checkPt(pnl.Collocation)
	}
	return math.Max(desiredH, -minDelta+0.35)
}

func buildFOVOccludersFromModel(ctrl *app.Controller, m *model.AircraftModel) ([]fov.Occluder, []fov.PropDiskOccluder) {
	var occs []fov.Occluder
	var props []fov.PropDiskOccluder

	if m != nil {
		for idx, fs := range m.Geometry.Fuselages {
			if fs.IsCanopy() || len(fs.Sections) < 2 {
				continue
			}
			if ef, err := component.EvaluateFuselage(fs, 20); err == nil && ef != nil {
				if fMesh := mesh.BuildFuselageMesh(ef, uint32(idx+1), 1); fMesh != nil && len(fMesh.Faces) > 0 {
					if occ, oErr := fov.OccluderFromPanelMesh(fs.ID, "fuselage", fMesh); oErr == nil {
						occs = append(occs, occ)
					}
				}
			}
		}
		for idx, ws := range m.Geometry.Wings {
			if len(ws.Sections) < 2 {
				continue
			}
			cp := ws
			cp.Sections = make([]model.WingSection, len(ws.Sections))
			copy(cp.Sections, ws.Sections)
			for i := range cp.Sections {
				if cp.Sections[i].Airfoil.Type == "" {
					cp.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: "2412"}
				}
			}
			if ew, err := component.EvaluateWing(cp, 17); err == nil && ew != nil {
				if wMesh := mesh.BuildWingMesh(ew, uint32(100+idx), 1); wMesh != nil && len(wMesh.Faces) > 0 {
					if occ, oErr := fov.OccluderFromPanelMesh(ws.ID, "wing", wMesh); oErr == nil {
						occs = append(occs, occ)
					}
				}
			}
		}
		for idx, ps := range m.Propulsion {
			if ps.PropDiamM <= 0.05 {
				continue
			}
			r := 0.5 * ps.PropDiamM
			blades := ps.PropBlades
			if blades < 2 {
				blades = 3
			}
			id := ps.ID
			if id == "" {
				id = fmt.Sprintf("prop_%d", idx+1)
			}
			props = append(props, fov.PropDiskOccluder{
				ID:              id,
				CenterCAD:       ps.ThrustPointCAD,
				RadiusM:         r,
				HubRadiusM:      0.14 * r,
				NumBlades:       blades,
				MeanBladeChordM: 0.075 * ps.PropDiamM,
			})
		}
	}

	if ctrl != nil {
		if w6 := ctrl.Wave6Snapshot(); w6.GearGround != nil {
			if gm, err := gear.BuildGearMesh(w6.GearGround.GearConfig, 1.0); err == nil && gm != nil && len(gm.Faces) > 0 {
				if occ, oErr := fov.OccluderFromPanelMesh("landing_gear", "gear", gm); oErr == nil {
					occs = append(occs, occ)
				}
			}
		}
	}
	return occs, props
}

func buildRotorConfigFromModel(m *model.AircraftModel, params SafetyAcousticsParams, massKg, propDiam float64) acoustics.RotorConfig {
	thrustN := math.Max(80.0, massKg*9.80665*0.24)
	powerW := math.Max(120.0, thrustN*35.0)
	hub := math3d.Vec3{X: 0.2, Y: 0, Z: 0.0}
	id := "main_prop"

	if m != nil && len(m.Propulsion) > 0 {
		ps := m.Propulsion[0]
		if ps.ID != "" {
			id = ps.ID
		}
		if ps.MaxThrustN > 10.0 {
			thrustN = ps.MaxThrustN
		}
		if ps.PowerW > 50.0 {
			powerW = ps.PowerW
		} else {
			powerW = math.Max(120.0, thrustN*35.0)
		}
		if ps.ThrustPointCAD.IsFinite() {
			hub = ps.ThrustPointCAD
		}
	}

	return acoustics.RotorConfig{
		ID:             id,
		NumBlades:      params.NumBlades,
		DiameterM:      math.Max(0.20, propDiam),
		RPM:            clampPanelFloat(params.RotorRPM, 600.0, 9000.0),
		ThrustN:        thrustN,
		ShaftPowerW:    powerW,
		FlightSpeedMPS: clampPanelFloat(params.FlightSpeedMPS, 0.0, 120.0),
		HubCAD:         hub,
	}
}

func formatOcclusionBreakdown(byCat map[string]float64) string {
	if len(byCat) == 0 {
		return "none"
	}
	keys := make([]string, 0, len(byCat))
	for k, v := range byCat {
		if v > 0.01 {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return "none"
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %.1f%%", k, byCat[k]))
	}
	return strings.Join(parts, ", ")
}
