package panels

import (
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// PropChartMode identifies which propulsion chart set is active (#93).
type PropChartMode int

const (
	PropChartModeTurbine PropChartMode = iota
	PropChartModeElectric
	PropChartModePiston
	PropChartModeRocket
)

// PropChartBundle holds the interactive PlotSpecs rendered in the lower
// propulsion panel. Turbine modes keep SAE ARP755A Brayton Tt/Pt charts;
// non-turbine modes replace them with live BEMT, BatteryPack2RC, altitude
// lapse, or rocket thrust/impulse curves.
type PropChartBundle struct {
	Mode         PropChartMode
	Left         plot.PlotSpec
	Right        plot.PlotSpec
	AltLeft      plot.PlotSpec // Optional secondary left-pane plot (e.g. BEMT spanwise dT/dr)
	HasAltLeft   bool
	AltLeftLabel string
	LeftLabel    string
	EmptyMsg     string
}

// ResolvePropChartMode determines the active propulsion chart family from the
// selected PropulsionSpec (when present) and LivePropState.
func ResolvePropChartMode(pr app.LivePropState, m *model.AircraftModel, selectedIdx int) PropChartMode {
	if m != nil && len(m.Propulsion) > 0 {
		idx := selectedIdx
		if idx < 0 || idx >= len(m.Propulsion) {
			idx = 0
		}
		switch strings.ToLower(strings.TrimSpace(m.Propulsion[idx].Type)) {
		case "electric":
			return PropChartModeElectric
		case "piston_prop":
			return PropChartModePiston
		case "rocket":
			return PropChartModeRocket
		case "turbofan", "turbojet", "turboprop":
			return PropChartModeTurbine
		}
	}
	switch {
	case pr.IsElectric || pr.PropType == "electric":
		return PropChartModeElectric
	case pr.IsPiston || pr.PropType == "piston_prop":
		return PropChartModePiston
	case pr.IsRocket || pr.PropType == "rocket":
		return PropChartModeRocket
	default:
		return PropChartModeTurbine
	}
}

// BuildPropulsionCharts generates live interactive chart series for the active
// propulsion mode (#93).
func BuildPropulsionCharts(
	pr app.LivePropState,
	m *model.AircraftModel,
	selectedIdx int,
	uavParams *ElectricUAVSizingParams,
) PropChartBundle {
	mode := ResolvePropChartMode(pr, m, selectedIdx)
	var spec model.PropulsionSpec
	if m != nil && len(m.Propulsion) > 0 {
		idx := selectedIdx
		if idx < 0 || idx >= len(m.Propulsion) {
			idx = 0
		}
		spec = m.Propulsion[idx]
	}

	switch mode {
	case PropChartModeElectric:
		return buildElectricPropCharts(pr, spec, uavParams)
	case PropChartModePiston:
		return buildPistonPropCharts(pr, spec)
	case PropChartModeRocket:
		return buildRocketPropCharts(pr, spec)
	default:
		return buildTurbineBraytonCharts(pr)
	}
}

func buildTurbineBraytonCharts(pr app.LivePropState) PropChartBundle {
	staX := make([]float64, 0, len(pr.Stations))
	staLabels := make([]string, 0, len(pr.Stations))
	staT := make([]float64, 0, len(pr.Stations))
	staP := make([]float64, 0, len(pr.Stations))
	for i, st := range pr.Stations {
		staX = append(staX, float64(i))
		staLabels = append(staLabels, st.StationID)
		staT = append(staT, st.Tt)
		staP = append(staP, st.Pt/1000.0)
	}
	if len(staX) < 2 {
		return PropChartBundle{
			Mode:     PropChartModeTurbine,
			EmptyMsg: "Computing SAE station thermodynamic profile...",
		}
	}
	return PropChartBundle{
		Mode: PropChartModeTurbine,
		Left: plot.PlotSpec{
			Kind:   plot.KindLine,
			Title:  "SAE Station Total Temperature",
			XAxis:  plot.AxisSpec{Label: "SAE Station", TickLabels: staLabels},
			YAxis:  plot.AxisSpec{Label: "Tt", Unit: "K"},
			Series: []plot.SeriesData{{Name: "Tt (K)", X: staX, Y: staT}},
		},
		Right: plot.PlotSpec{
			Kind:   plot.KindLine,
			Title:  "SAE Station Total Pressure",
			XAxis:  plot.AxisSpec{Label: "SAE Station", TickLabels: staLabels},
			YAxis:  plot.AxisSpec{Label: "Pt", Unit: "kPa"},
			Series: []plot.SeriesData{{Name: "Pt (kPa)", X: staX, Y: staP}},
		},
	}
}

func buildElectricPropCharts(pr app.LivePropState, spec model.PropulsionSpec, uavParams *ElectricUAVSizingParams) PropChartBundle {
	p := DefaultElectricUAVParams(spec, 18.0, pr.AltM, pr.PLA)
	if uavParams != nil {
		p = *uavParams
	}
	res := ComputeElectricUAVSizing(p)
	atmoSt := atmo.DefaultISA().Sample(p.AltM)
	rho := atmoSt.Rho
	if rho <= 0 {
		rho = 1.225
	}
	bemt := buildPitchedBEMTProp(p.PropDiamM, p.PropPitchM, p.PropBlades)
	omega := res.CruiseRPM * math.Pi / 30.0
	if omega < 10.0 {
		omega = 120.0 / math.Max(0.5*p.PropDiamM, 0.05)
	}
	nRev := omega / (2.0 * math.Pi)

	// 1. BEMT propulsive efficiency eta_p(J) across advance ratio J.
	const nJ = 24
	jMax := math.Max(0.85, (p.PropPitchM/math.Max(p.PropDiamM, 0.05))*1.35)
	jXs := make([]float64, 0, nJ)
	etaYs := make([]float64, 0, nJ)
	for i := 0; i < nJ; i++ {
		jVal := 0.04 + (jMax-0.04)*(float64(i)/float64(nJ-1))
		v0 := jVal * nRev * p.PropDiamM
		r := prop.SolveBEMT(bemt, v0, rho, omega, 0.0)
		jXs = append(jXs, jVal)
		etaYs = append(etaYs, r.Efficiency*100.0)
	}

	// 2. Spanwise thrust distribution dT/dr(r/R) at operating cruise airspeed.
	opRes := prop.SolveBEMT(bemt, p.CruiseMS, rho, omega, 0.0)
	rNorm := make([]float64, 0, len(bemt.Stations))
	dtDr := make([]float64, 0, len(bemt.Stations))
	for i, st := range bemt.Stations {
		if i < len(opRes.RadialDTdR) {
			rNorm = append(rNorm, st.RadiusM/bemt.RadiusM)
			dtDr = append(dtDr, opRes.RadialDTdR[i])
		}
	}

	// 3. BatteryPack2RC voltage sag & thermal discharge curve.
	rPack := 0.004 * float64(p.BatteryCellsS) * (5.0 / math.Max(p.BatteryCapAh, 1.0))
	batt := prop.BatteryPack2RC{
		CapacityAh:   p.BatteryCapAh,
		CellsSeries:  p.BatteryCellsS,
		CellsPar:     1,
		R0Ohm:        rPack,
		R1Ohm:        rPack * 0.45,
		C1F:          1200.0,
		R2Ohm:        rPack * 0.30,
		C2F:          8000.0,
		MaxCRate:     p.BatteryMaxCRate,
		SoC:          1.0,
		TempK:        atmoSt.T,
		ThermalCapJK: math.Max(400.0, 950.0*0.045*float64(p.BatteryCellsS)*p.BatteryCapAh),
		CoolCoeffWK:  math.Max(4.0, 1.5*float64(p.BatteryCellsS)),
	}
	reqW := math.Max(25.0, res.ElecPowerW)
	estMin := math.Max(2.0, math.Min(120.0, res.CruiseEnduranceMin*1.25))
	const nSteps = 32
	dtSec := (estMin * 60.0) / float64(nSteps)
	tMin := make([]float64, 0, nSteps+1)
	vCurve := make([]float64, 0, nSteps+1)
	tempC := make([]float64, 0, nSteps+1)
	for i := 0; i <= nSteps; i++ {
		if i == 0 {
			tMin = append(tMin, 0.0)
			vCurve = append(vCurve, batt.OpenCircuitVoltage())
			tempC = append(tempC, batt.TempK-273.15)
			continue
		}
		_, vTerm, _ := batt.Step(reqW, atmoSt.T, dtSec)
		tMin = append(tMin, float64(i)*dtSec/60.0)
		vCurve = append(vCurve, vTerm)
		tempC = append(tempC, batt.TempK-273.15)
		if batt.SoC <= 0.02 {
			break
		}
	}

	return PropChartBundle{
		Mode:         PropChartModeElectric,
		HasAltLeft:   true,
		LeftLabel:    "BEMT eta_p(J)",
		AltLeftLabel: "Spanwise dT/dr",
		Left: plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("BEMT Propulsive Efficiency eta_p(J) (D=%.2fm, P/D=%.2f)", p.PropDiamM, p.PropPitchM/p.PropDiamM),
			XAxis: plot.AxisSpec{Label: "Advance Ratio J"},
			YAxis: plot.AxisSpec{Label: "Efficiency", Unit: "%"},
			Series: []plot.SeriesData{
				{Name: "eta_p(J)", X: jXs, Y: etaYs},
			},
		},
		AltLeft: plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("BEMT Spanwise Thrust Loading dT/dr (T=%.1f N @ %.0f RPM)", opRes.ThrustN, res.CruiseRPM),
			XAxis: plot.AxisSpec{Label: "Normalized Radius r/R"},
			YAxis: plot.AxisSpec{Label: "dT/dr", Unit: "N/m"},
			Series: []plot.SeriesData{
				{Name: "dT/dr (N/m)", X: rNorm, Y: dtDr},
			},
		},
		Right: plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("BatteryPack2RC Discharge (%dS %.1fAh @ %.0f W)", p.BatteryCellsS, p.BatteryCapAh, reqW),
			XAxis: plot.AxisSpec{Label: "Discharge Time", Unit: "min"},
			YAxis: plot.AxisSpec{Label: "Voltage (V) / Temp (C)"},
			Series: []plot.SeriesData{
				{Name: "Terminal V (V)", X: tMin, Y: vCurve},
				{Name: "Pack Temp (C)", X: tMin, Y: tempC},
			},
		},
	}
}

func buildPistonPropCharts(pr app.LivePropState, spec model.PropulsionSpec) PropChartBundle {
	ratedW := spec.PowerW
	if ratedW <= 0 {
		ratedW = 119312.0
	}
	diamM := spec.PropDiamM
	if diamM <= 0 {
		diamM = 1.90
	}
	blades := spec.PropBlades
	if blades < 2 {
		blades = 2
	}
	pla := clampF(sanitizeFinite(pr.PLA, 0.85), 0.15, 1.0)
	altM := clampF(sanitizeFinite(pr.AltM, 0.0), 0.0, 10000.0)
	atmoSt := atmo.DefaultISA().Sample(altM)
	rho := atmoSt.Rho
	if rho <= 0 {
		rho = 1.225
	}

	// 1. BEMT eta_p(J) for piston propeller.
	bemt := buildPitchedBEMTProp(diamM, diamM*0.62, blades)
	rpm := 2700.0 * (0.55 + 0.45*pla)
	omega := rpm * 2.0 * math.Pi / 60.0
	nRev := omega / (2.0 * math.Pi)
	const nJ = 24
	jXs := make([]float64, 0, nJ)
	etaYs := make([]float64, 0, nJ)
	for i := 0; i < nJ; i++ {
		jVal := 0.05 + 1.05*(float64(i)/float64(nJ-1))
		v0 := jVal * nRev * diamM
		r := prop.SolveBEMT(bemt, v0, rho, omega, 0.0)
		jXs = append(jXs, jVal)
		etaYs = append(etaYs, r.Efficiency*100.0)
	}

	// 2. Gagg-Farrar altitude power lapse curve via prop.PistonSpec.AvailablePower.
	piston := prop.PistonSpec{
		RatedPowerW:  ratedW,
		RatedRPM:     2700.0,
		CriticalAltM: 0,
		BSFCKgPerWs:  7.6e-8,
	}
	const nAlt = 21
	altKm := make([]float64, 0, nAlt)
	pwrKW := make([]float64, 0, nAlt)
	pwrFullKW := make([]float64, 0, nAlt)
	for i := 0; i < nAlt; i++ {
		hM := 8000.0 * (float64(i) / float64(nAlt-1))
		st := atmo.DefaultISA().Sample(hM)
		pCur, _ := piston.AvailablePower(st.Rho, hM, pla)
		pFull, _ := piston.AvailablePower(st.Rho, hM, 1.0)
		altKm = append(altKm, hM/1000.0)
		pwrKW = append(pwrKW, pCur/1000.0)
		pwrFullKW = append(pwrFullKW, pFull/1000.0)
	}

	return PropChartBundle{
		Mode: PropChartModePiston,
		Left: plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("Piston Prop BEMT eta_p(J) (D=%.2fm, %.0f RPM)", diamM, rpm),
			XAxis: plot.AxisSpec{Label: "Advance Ratio J"},
			YAxis: plot.AxisSpec{Label: "Efficiency", Unit: "%"},
			Series: []plot.SeriesData{
				{Name: "eta_p(J)", X: jXs, Y: etaYs},
			},
		},
		Right: plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("Piston Altitude Power Lapse (Rated %.0f kW)", ratedW/1000.0),
			XAxis: plot.AxisSpec{Label: "Altitude", Unit: "km"},
			YAxis: plot.AxisSpec{Label: "Shaft Power", Unit: "kW"},
			Series: []plot.SeriesData{
				{Name: fmt.Sprintf("PLA %.0f%%", pla*100.0), X: altKm, Y: pwrKW},
				{Name: "Max Continuous (100%)", X: altKm, Y: pwrFullKW},
			},
		},
	}
}

func buildRocketPropCharts(pr app.LivePropState, spec model.PropulsionSpec) PropChartBundle {
	ispDesign := spec.IspS
	if ispDesign <= 0 {
		if spec.IsSolid {
			ispDesign = 245.0
		} else {
			ispDesign = 310.0
		}
	}
	thrustSL := spec.MaxThrustN
	if thrustSL <= 0 {
		thrustSL = 2500.0
	}
	maxMDot := thrustSL / (ispDesign * 9.80665)
	propMass := spec.PropMassKg
	burnS := spec.BurnTimeS
	if propMass <= 0 {
		if burnS <= 0 {
			burnS = 12.0
		}
		propMass = maxMDot * burnS
	} else if burnS <= 0 {
		burnS = propMass / math.Max(maxMDot, 1e-6)
	}
	cStar := 1550.0
	cfVac := (ispDesign * 9.80665) / cStar
	exitArea := math.Max(1e-4, thrustSL/4.5e5)

	altM := clampF(sanitizeFinite(pr.AltM, 0.0), 0.0, 80000.0)
	p0 := atmo.DefaultISA().Sample(altM).P
	pla := clampF(sanitizeFinite(pr.PLA, 1.0), 0.20, 1.0)

	rk := prop.RocketSpec{
		IsSolid:     spec.IsSolid,
		CStarMS:     cStar,
		CFVac:       cfVac,
		ExitAreaM2:  exitArea,
		MaxMDotKgS:  maxMDot,
		MinThrottle: 0.20,
		PropMassKg:  propMass,
	}

	const nSteps = 32
	totalSimS := burnS * 1.15
	dt := totalSimS / float64(nSteps)
	tAxis := make([]float64, 0, nSteps+1)
	thrustKN := make([]float64, 0, nSteps+1)
	massKg := make([]float64, 0, nSteps+1)
	impKNs := make([]float64, 0, nSteps+1)

	cumImpulseNs := 0.0
	for i := 0; i <= nSteps; i++ {
		tNow := float64(i) * dt
		stepDt := dt
		if i == 0 {
			stepDt = 0
		}
		tN, _, _ := rk.EvaluateRocket(p0, pla, stepDt)
		if i > 0 {
			cumImpulseNs += tN * dt
		}
		tAxis = append(tAxis, tNow)
		thrustKN = append(thrustKN, tN/1000.0)
		massKg = append(massKg, rk.PropMassKg)
		impKNs = append(impKNs, cumImpulseNs/1000.0)
	}

	modeTag := "Liquid"
	if spec.IsSolid {
		modeTag = "Solid"
	}
	return PropChartBundle{
		Mode: PropChartModeRocket,
		Left: plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("%s Rocket Thrust Profile T(t) (Isp=%.0f s)", modeTag, ispDesign),
			XAxis: plot.AxisSpec{Label: "Burn Time", Unit: "s"},
			YAxis: plot.AxisSpec{Label: "Thrust", Unit: "kN"},
			Series: []plot.SeriesData{
				{Name: "Thrust (kN)", X: tAxis, Y: thrustKN},
			},
		},
		Right: plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("Propellant Mass & Cumulative Impulse (%.1f kN*s)", cumImpulseNs/1000.0),
			XAxis: plot.AxisSpec{Label: "Burn Time", Unit: "s"},
			YAxis: plot.AxisSpec{Label: "Mass (kg) / Impulse (kN*s)"},
			Series: []plot.SeriesData{
				{Name: "Propellant Mass (kg)", X: tAxis, Y: massKg},
				{Name: "Cumulative Impulse (kN*s)", X: tAxis, Y: impKNs},
			},
		},
	}
}

// LayoutPropulsionCharts renders the lower propulsion chart area using
// charts.LayoutInteractive, including an optional left-pane chart toggle
// (e.g. BEMT eta_p(J) vs Spanwise dT/dr for Electric propulsion).
func LayoutPropulsionCharts(
	gtx layout.Context,
	th *theme.Theme,
	bundle PropChartBundle,
	leftState, rightState *charts.State,
	toggleClk *widget.Clickable,
	showAltLeft *bool,
) layout.Dimensions {
	if bundle.EmptyMsg != "" {
		return textLinesPanel(gtx, th, []string{bundle.EmptyMsg})
	}
	leftSpec := bundle.Left
	if bundle.HasAltLeft && showAltLeft != nil && *showAltLeft {
		leftSpec = bundle.AltLeft
	}
	renderCharts := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Flexed(0.5, func(gtx layout.Context) layout.Dimensions {
				return charts.LayoutInteractive(gtx, th, leftState, leftSpec)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				sz := image.Pt(1, gtx.Constraints.Max.Y)
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
				return layout.Dimensions{Size: sz}
			}),
			layout.Flexed(0.5, func(gtx layout.Context) layout.Dimensions {
				return charts.LayoutInteractive(gtx, th, rightState, bundle.Right)
			}),
		)
	}
	if !bundle.HasAltLeft || toggleClk == nil || showAltLeft == nil {
		return renderCharts(gtx)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := bundle.LeftLabel
			if *showAltLeft {
				lbl = bundle.AltLeftLabel
			}
			return flatToolbar(gtx, th, 24,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return toolbarLabel(gtx, th, "Prop Plot")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, toggleClk, "Switch: "+lbl, *showAltLeft, func() {
							*showAltLeft = !*showAltLeft
						})
					})
				}),
			)
		}),
		layout.Flexed(1, renderCharts),
	)
}
