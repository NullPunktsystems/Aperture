package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// ElectricUAVSizingParams holds editable inputs for the Electric UAV Propulsion
// Sizing Card (#91, 0..200 N thrust range).
type ElectricUAVSizingParams struct {
	MotorKV         float64 // Motor velocity constant [RPM/V]
	MotorRmOhm      float64 // Motor winding phase-to-phase resistance [Ohm]
	MotorI0A        float64 // Motor no-load current [A]
	BatteryCellsS   int     // LiPo series cell count (S)
	BatteryCapAh    float64 // LiPo pack capacity [Ah]
	BatteryMaxCRate float64 // LiPo continuous discharge rating [C]
	PropDiamM       float64 // Propeller diameter D [m]
	PropPitchM      float64 // Propeller geometric pitch P [m]
	PropBlades      int     // Propeller blade count
	Throttle        float64 // Throttle fraction [0.05..1.0]
	CruiseMS        float64 // Reference cruise airspeed [m/s]
	AltM            float64 // Operating altitude [m]
}

// ElectricUAVSizingResult holds live physics-derived outputs for the Electric
// UAV Sizing Card (#91).
type ElectricUAVSizingResult struct {
	PackNominalV       float64
	PackOCVV           float64
	TerminalVoltV      float64
	StaticRPM          float64
	CruiseRPM          float64
	StaticCurrentA     float64
	CruiseCurrentA     float64
	ElecPowerW         float64
	ShaftPowerW        float64
	StaticThrustN      float64
	CruiseThrustN      float64
	MotorEfficiency    float64
	PropEfficiency     float64
	SystemEfficiency   float64
	CRateLoad          float64
	CRateWarning       bool
	CRateOverLimit     bool
	HoverEnduranceMin  float64
	CruiseEnduranceMin float64
	AdvanceRatioJ      float64
	PitchToDiamRatio   float64
}

// DefaultElectricUAVParams derives sensible ElectricUAVSizingParams from a
// PropulsionSpec (or defaults to a typical 2m UAV 6S 5Ah 14x7 setup).
func DefaultElectricUAVParams(spec model.PropulsionSpec, cruiseMS, altM, throttle float64) ElectricUAVSizingParams {
	cells := spec.BatteryCellsS
	if cells < 2 {
		cells = 6
	}
	capAh := spec.BatteryCapacityAh
	if capAh <= 0 {
		capAh = 5.0
	}
	diam := spec.PropDiamM
	if diam <= 0 {
		diam = 0.3556 // 14 in
	}
	blades := spec.PropBlades
	if blades < 2 {
		blades = 2
	}
	// Derive KV inversely with diameter and cell count so tip speed stays subsonic (~0.4M).
	kv := math.Round(math.Max(180, math.Min(2400, 1250.0/(math.Max(diam, 0.12)*float64(cells)))))
	if throttle <= 0 {
		throttle = 0.75
	}
	if cruiseMS <= 0 {
		cruiseMS = 18.0
	}
	return ElectricUAVSizingParams{
		MotorKV:         kv,
		MotorRmOhm:      0.045,
		MotorI0A:        1.2,
		BatteryCellsS:   cells,
		BatteryCapAh:    capAh,
		BatteryMaxCRate: 25.0,
		PropDiamM:       diam,
		PropPitchM:      diam * 0.50,
		PropBlades:      blades,
		Throttle:        clampF(throttle, 0.05, 1.0),
		CruiseMS:        clampF(cruiseMS, 0.0, 90.0),
		AltM:            clampF(altM, 0.0, 12000.0),
	}
}

func buildPitchedBEMTProp(diamM, pitchM float64, blades int) prop.BEMTPropSpec {
	if diamM <= 0.05 {
		diamM = 0.3556
	}
	if pitchM <= 0.02 {
		pitchM = diamM * 0.50
	}
	if blades < 2 {
		blades = 2
	}
	rTip := 0.5 * diamM
	rHub := 0.14 * rTip
	const n = 14
	stations := make([]prop.BladeStation, n)
	for i := 0; i < n; i++ {
		frac := 0.16 + 0.80*(float64(i)/float64(n-1))
		r := frac * rTip
		chord := rTip * (0.165 - 0.14*math.Pow(frac-0.45, 2))
		if chord < 0.045*rTip {
			chord = 0.045 * rTip
		}
		beta := math.Atan2(pitchM, 2.0*math.Pi*r)
		stations[i] = prop.BladeStation{
			RadiusM:  r,
			ChordM:   chord,
			TwistRad: beta,
			ClAlpha:  5.73,
			Alpha0L:  -0.035,
			Cd0:      0.015,
			ClMax:    1.30,
		}
	}
	return prop.BEMTPropSpec{
		NumBlades: blades,
		RadiusM:   rTip,
		HubRadius: rHub,
		Stations:  stations,
	}
}

// ComputeElectricUAVSizing solves the coupled LiPo BatteryPack2RC + BLDC motor
// (KV, Rm, I0) + Ning BEMT propeller (D x P) operating point at both static
// (hover/takeoff) and cruise airspeeds.
func ComputeElectricUAVSizing(p ElectricUAVSizingParams) ElectricUAVSizingResult {
	kv := clampF(sanitizeFinite(p.MotorKV, 650.0), 80.0, 5000.0)
	rm := clampF(sanitizeFinite(p.MotorRmOhm, 0.045), 0.002, 2.0)
	i0 := clampF(sanitizeFinite(p.MotorI0A, 1.2), 0.05, 15.0)
	cells := p.BatteryCellsS
	if cells < 2 {
		cells = 2
	} else if cells > 24 {
		cells = 24
	}
	capAh := clampF(sanitizeFinite(p.BatteryCapAh, 5.0), 0.3, 100.0)
	maxC := clampF(sanitizeFinite(p.BatteryMaxCRate, 25.0), 2.0, 120.0)
	diam := clampF(sanitizeFinite(p.PropDiamM, 0.3556), 0.08, 1.20)
	pitch := clampF(sanitizeFinite(p.PropPitchM, diam*0.50), 0.03, 1.00)
	blades := p.PropBlades
	if blades < 2 {
		blades = 2
	} else if blades > 6 {
		blades = 6
	}
	thr := clampF(sanitizeFinite(p.Throttle, 0.75), 0.05, 1.0)
	vCruise := clampF(sanitizeFinite(p.CruiseMS, 18.0), 0.0, 90.0)
	altM := clampF(sanitizeFinite(p.AltM, 150.0), 0.0, 12000.0)

	atmoSt := atmo.DefaultISA().Sample(altM)
	rho := atmoSt.Rho
	if rho <= 0 {
		rho = 1.225
	}

	rPack := 0.004 * float64(cells) * (5.0 / math.Max(capAh, 1.0))
	batt := prop.BatteryPack2RC{
		CapacityAh:  capAh,
		CellsSeries: cells,
		CellsPar:    1,
		R0Ohm:       rPack,
		MaxCRate:    maxC,
		SoC:         0.85,
		TempK:       atmoSt.T,
	}
	vOCV := batt.OpenCircuitVoltage()
	vNom := 3.7 * float64(cells)

	ke := 60.0 / (2.0 * math.Pi * kv)
	kt := ke
	rTotal := rm + rPack + 0.008
	vBus := thr * vOCV
	bemt := buildPitchedBEMTProp(diam, pitch, blades)

	solvePoint := func(v0 float64) (omega, currentA, vTerm, elecW, shaftW, thrustN, propEff, advJ float64) {
		omegaMax := vBus / math.Max(ke, 1e-6)
		if omegaMax <= 1.0 {
			return 0, 0, vOCV, 0, 0, 0, 0, 0
		}
		lo, hi := 1.0, omegaMax*0.995
		for iter := 0; iter < 36; iter++ {
			mid := 0.5 * (lo + hi)
			iMid := (vBus - mid*ke) / rTotal
			if iMid < i0 {
				iMid = i0
			}
			qMotor := kt * math.Max(0, iMid-i0)
			res := prop.SolveBEMT(bemt, v0, rho, mid, 0.0)
			if qMotor > res.TorqueNm {
				lo = mid
			} else {
				hi = mid
			}
		}
		omega = 0.5 * (lo + hi)
		currentA = (vBus - omega*ke) / rTotal
		if currentA < i0 {
			currentA = i0
		}
		vTerm = math.Max(0, vOCV-currentA*rPack)
		elecW = vTerm * currentA
		res := prop.SolveBEMT(bemt, v0, rho, omega, 0.0)
		shaftW = res.PowerW
		thrustN = math.Max(0, res.ThrustN)
		propEff = res.Efficiency
		advJ = res.AdvanceRatio
		return
	}

	omegaStat, iStat, _, _, _, tStat, _, _ := solvePoint(0.0)
	omegaCr, iCr, vTerm, elecW, shaftW, tCr, propEff, advJ := solvePoint(vCruise)

	motorEff := 0.0
	if elecW > 1e-3 {
		motorEff = clampF(shaftW/elecW, 0, 0.96)
	}
	sysEff := clampF(motorEff*propEff, 0, 0.90)
	cLoad := iCr / capAh
	hoverMin := 0.0
	if iStat > 1e-3 {
		hoverMin = (0.80 * capAh / iStat) * 60.0
	}
	cruiseMin := 0.0
	if iCr > 1e-3 {
		cruiseMin = (0.80 * capAh / iCr) * 60.0
	}

	return ElectricUAVSizingResult{
		PackNominalV:       vNom,
		PackOCVV:           vOCV,
		TerminalVoltV:      vTerm,
		StaticRPM:          omegaStat * 30.0 / math.Pi,
		CruiseRPM:          omegaCr * 30.0 / math.Pi,
		StaticCurrentA:     iStat,
		CruiseCurrentA:     iCr,
		ElecPowerW:         elecW,
		ShaftPowerW:        shaftW,
		StaticThrustN:      tStat,
		CruiseThrustN:      tCr,
		MotorEfficiency:    motorEff,
		PropEfficiency:     propEff,
		SystemEfficiency:   sysEff,
		CRateLoad:          cLoad,
		CRateWarning:       cLoad > 0.80*maxC,
		CRateOverLimit:     cLoad > maxC,
		HoverEnduranceMin:  hoverMin,
		CruiseEnduranceMin: cruiseMin,
		AdvanceRatioJ:      advJ,
		PitchToDiamRatio:   pitch / diam,
	}
}

// ElectricUAVCardState retains per-panel widget state for the Electric UAV
// Propulsion Sizing Card (#91).
type ElectricUAVCardState struct {
	inited   bool
	open     bool
	catClk   widget.Clickable
	params   ElectricUAVSizingParams
	minusClk [8]widget.Clickable
	plusClk  [8]widget.Clickable
}

// Params returns the current sizing parameters, seeding from the model if not
// yet initialized.
func (s *ElectricUAVCardState) Params(spec model.PropulsionSpec, pr app.LivePropState, vCruise float64) ElectricUAVSizingParams {
	if !s.inited {
		s.open = true
		s.params = DefaultElectricUAVParams(spec, vCruise, pr.AltM, pr.PLA)
		s.inited = true
	}
	if pr.PLA > 0 {
		s.params.Throttle = clampF(pr.PLA, 0.05, 1.0)
	}
	s.params.AltM = clampF(pr.AltM, 0.0, 12000.0)
	if vCruise > 0 {
		s.params.CruiseMS = clampF(vCruise, 0.0, 90.0)
	}
	return s.params
}

// LayoutRows returns the collapsible Electric UAV Sizing Card rows using
// Gongjang-core v1.28.2 inline numeric steppers (KV, Rm, I0, S, Ah, C-rate, D, P).
func (s *ElectricUAVCardState) LayoutRows(th *theme.Theme, ctrl *app.Controller, pr app.LivePropState, m *model.AircraftModel, selIdx int) []layout.Widget {
	var spec model.PropulsionSpec
	if m != nil && selIdx >= 0 && selIdx < len(m.Propulsion) {
		spec = m.Propulsion[selIdx]
	} else if m != nil && len(m.Propulsion) > 0 {
		spec = m.Propulsion[0]
		selIdx = 0
	}
	vCruise := 18.0
	if ctrl != nil && ctrl.LiveAero.VelocityMS > 1.0 {
		vCruise = ctrl.LiveAero.VelocityMS
	}
	p := s.Params(spec, pr, vCruise)
	res := ComputeElectricUAVSizing(p)

	syncToModel := func(next ElectricUAVSizingParams) {
		s.params = next
		if ctrl == nil {
			return
		}
		nextRes := ComputeElectricUAVSizing(next)
		UpdatePropulsionUnit(ctrl, selIdx, func(ps *model.PropulsionSpec) {
			ps.Type = "electric"
			ps.BatteryCellsS = next.BatteryCellsS
			ps.BatteryCapacityAh = next.BatteryCapAh
			ps.PropDiamM = next.PropDiamM
			ps.PropBlades = next.PropBlades
			ps.PowerW = math.Max(50.0, nextRes.ElecPowerW)
			ps.MaxThrustN = math.Max(1.0, nextRes.StaticThrustN)
		})
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, &s.catClk, "Electric UAV Propulsion Sizing (0-200 N)", s.open, func() {
				s.open = !s.open
			})
		},
	}
	if !s.open {
		return rows
	}

	type fieldDef struct {
		idx      int
		label    string
		valStr   string
		cur      float64
		minV     float64
		maxV     float64
		defV     float64
		step     float64
		unitHint string
		apply    func(v float64)
	}
	fields := []fieldDef{
		{0, "Motor KV", fmt.Sprintf("%.0f RPM/V", p.MotorKV), p.MotorKV, 80, 5000, 650, 25, "RPM/V", func(v float64) {
			next := s.params
			next.MotorKV = clampF(v, 80, 5000)
			syncToModel(next)
		}},
		{1, "Winding Rm", fmt.Sprintf("%.3f Ohm", p.MotorRmOhm), p.MotorRmOhm, 0.005, 1.0, 0.045, 0.005, "Ohm", func(v float64) {
			next := s.params
			next.MotorRmOhm = clampF(v, 0.005, 1.0)
			syncToModel(next)
		}},
		{2, "No-Load I0", fmt.Sprintf("%.2f A", p.MotorI0A), p.MotorI0A, 0.1, 10.0, 1.2, 0.1, "A", func(v float64) {
			next := s.params
			next.MotorI0A = clampF(v, 0.1, 10.0)
			syncToModel(next)
		}},
		{3, "LiPo Pack S", fmt.Sprintf("%dS (%.1f V)", p.BatteryCellsS, res.PackNominalV), float64(p.BatteryCellsS), 2, 24, 6, 1, "S", func(v float64) {
			next := s.params
			next.BatteryCellsS = int(clampF(math.Round(v), 2, 24))
			syncToModel(next)
		}},
		{4, "LiPo Capacity", fmt.Sprintf("%.1f Ah", p.BatteryCapAh), p.BatteryCapAh, 0.5, 60.0, 5.0, 0.5, "Ah", func(v float64) {
			next := s.params
			next.BatteryCapAh = clampF(v, 0.5, 60.0)
			syncToModel(next)
		}},
		{5, "LiPo Max C-Rate", fmt.Sprintf("%.0f C", p.BatteryMaxCRate), p.BatteryMaxCRate, 5, 100, 25, 5, "C", func(v float64) {
			next := s.params
			next.BatteryMaxCRate = clampF(v, 5, 100)
			syncToModel(next)
		}},
		{6, "Prop Diameter D", fmt.Sprintf("%.3f m (%.1f in)", p.PropDiamM, p.PropDiamM/0.0254), p.PropDiamM, 0.10, 0.90, 0.3556, 0.0254, "m", func(v float64) {
			next := s.params
			next.PropDiamM = clampF(v, 0.10, 0.90)
			syncToModel(next)
		}},
		{7, "Prop Pitch P", fmt.Sprintf("%.3f m (%.1f in)", p.PropPitchM, p.PropPitchM/0.0254), p.PropPitchM, 0.04, 0.60, 0.1778, 0.0127, "m", func(v float64) {
			next := s.params
			next.PropPitchM = clampF(v, 0.04, 0.60)
			syncToModel(next)
		}},
	}
	for i, f := range fields {
		fd := f
		even := i%2 == 1
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepperEditable(
				gtx, th, fd.label, fd.valStr, even,
				&s.minusClk[fd.idx], &s.plusClk[fd.idx],
				fd.cur, fd.minV, fd.maxV, fd.defV, fd.unitHint,
				func() { fd.apply(fd.cur - fd.step) },
				func() { fd.apply(fd.cur + fd.step) },
				func(v float64) { fd.apply(v) },
			)
		})
	}

	cRateText := fmt.Sprintf("%.1f C / %.0f C (OK)", res.CRateLoad, p.BatteryMaxCRate)
	if res.CRateOverLimit {
		cRateText = fmt.Sprintf("%.1f C / %.0f C (OVER-LIMIT)", res.CRateLoad, p.BatteryMaxCRate)
	} else if res.CRateWarning {
		cRateText = fmt.Sprintf("%.1f C / %.0f C (HIGH LOAD)", res.CRateLoad, p.BatteryMaxCRate)
	}

	readouts := [][2]string{
		{"Static / Cruise Thrust", fmt.Sprintf("%.1f N / %.1f N (P/D %.2f)", res.StaticThrustN, res.CruiseThrustN, res.PitchToDiamRatio)},
		{"Motor Current & Voltage", fmt.Sprintf("%.1f A @ %.1f V (%.0f RPM)", res.CruiseCurrentA, res.TerminalVoltV, res.CruiseRPM)},
		{"Elec / Shaft Power", fmt.Sprintf("%.0f W / %.0f W (eta %.1f%%)", res.ElecPowerW, res.ShaftPowerW, res.SystemEfficiency*100.0)},
		{"Battery C-Rate Load", cRateText},
		{"Hover / Cruise Endurance", fmt.Sprintf("%.1f min / %.1f min (80%% DoD)", res.HoverEnduranceMin, res.CruiseEnduranceMin)},
	}
	for i, kv := range readouts {
		k, v, even := kv[0], kv[1], (len(fields)+i)%2 == 1
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, k, v, even)
		})
	}
	return rows
}

func sanitizeFinite(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func clampF(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
