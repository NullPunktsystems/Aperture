package panels

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// ElectricUAVSizingParams holds editable inputs for the Electric UAV Propulsion
// Sizing Card (#91, 0..200 N thrust range).
type ElectricUAVSizingParams struct {
	MotorKV          float64 // Motor velocity constant [RPM/V]
	MotorRmOhm       float64 // Motor winding phase-to-phase resistance [Ohm]
	MotorI0A         float64 // Motor no-load current [A]
	ESCResistanceOhm float64 // ESC MOSFET + wiring resistance [Ohm]
	BatteryCellsS    int     // LiPo series cell count (S)
	BatteryCapAh     float64 // LiPo pack capacity [Ah]
	BatteryMaxCRate  float64 // LiPo continuous discharge rating [C]
	PropDiamM        float64 // Propeller diameter D [m]
	PropPitchM       float64 // Propeller geometric pitch P [m]
	PropBlades       int     // Propeller blade count
	Throttle         float64 // Throttle fraction [0.05..1.0]
	CruiseMS         float64 // Reference cruise airspeed [m/s]
	AltM             float64 // Operating altitude [m]
}

// ElectricUAVSizingResult aliases the headless pkg/prop ElectricSizingResult
// so UI readouts and headless CLI/mission evaluations share one source of truth.
type ElectricUAVSizingResult = prop.ElectricSizingResult

func (p ElectricUAVSizingParams) toPowertrainSpec() prop.ElectricPowertrainSpec {
	rESC := p.ESCResistanceOhm
	if rESC <= 0 || math.IsNaN(rESC) || math.IsInf(rESC, 0) {
		rESC = 0.008
	}
	return prop.ElectricPowertrainSpec{
		MotorKV:          p.MotorKV,
		MotorRmOhm:       p.MotorRmOhm,
		MotorI0A:         p.MotorI0A,
		ESCResistanceOhm: rESC,
		BatteryCellsS:    p.BatteryCellsS,
		BatteryCapAh:     p.BatteryCapAh,
		BatteryMaxCRate:  p.BatteryMaxCRate,
		BatterySoC:       0.85,
		PropDiamM:        p.PropDiamM,
		PropPitchM:       p.PropPitchM,
		PropBlades:       p.PropBlades,
		Throttle:         p.Throttle,
		CruiseMS:         p.CruiseMS,
		AltM:             p.AltM,
	}
}

func fromPowertrainSpec(s prop.ElectricPowertrainSpec) ElectricUAVSizingParams {
	return ElectricUAVSizingParams{
		MotorKV:          s.MotorKV,
		MotorRmOhm:       s.MotorRmOhm,
		MotorI0A:         s.MotorI0A,
		ESCResistanceOhm: s.ESCResistanceOhm,
		BatteryCellsS:    s.BatteryCellsS,
		BatteryCapAh:     s.BatteryCapAh,
		BatteryMaxCRate:  s.BatteryMaxCRate,
		PropDiamM:        s.PropDiamM,
		PropPitchM:       s.PropPitchM,
		PropBlades:       s.PropBlades,
		Throttle:         s.Throttle,
		CruiseMS:         s.CruiseMS,
		AltM:             s.AltM,
	}
}

// DefaultElectricUAVParams derives sensible ElectricUAVSizingParams from a
// PropulsionSpec via headless pkg/prop.DefaultElectricPowertrain.
func DefaultElectricUAVParams(spec model.PropulsionSpec, cruiseMS, altM, throttle float64) ElectricUAVSizingParams {
	return fromPowertrainSpec(prop.DefaultElectricPowertrain(spec, cruiseMS, altM, throttle))
}

func buildPitchedBEMTProp(diamM, pitchM float64, blades int) prop.BEMTPropSpec {
	return prop.BuildPitchedBEMTProp(diamM, pitchM, blades)
}

// ComputeElectricUAVSizing delegates coupled LiPo BatteryPack2RC + BLDC + ESC +
// Ning BEMT propeller evaluation directly to headless pkg/prop.EvaluateElectricPowertrain.
func ComputeElectricUAVSizing(p ElectricUAVSizingParams) ElectricUAVSizingResult {
	return prop.EvaluateElectricPowertrain(p.toPowertrainSpec())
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
// inline numeric steppers (KV, Rm, I0, S, Ah, C-rate, D, P) wired to headless pkg/prop.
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
		ptSpec := next.toPowertrainSpec()
		nextRes := prop.EvaluateElectricPowertrain(ptSpec)
		UpdatePropulsionUnit(ctrl, selIdx, func(ps *model.PropulsionSpec) {
			prop.ApplyElectricPowertrainToSpec(ps, ptSpec, nextRes)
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
		{6, "Prop Diameter D", components.FormatUnitValue(th.Units, components.QuantityLength, p.PropDiamM, 3), components.FromSI(th.Units, components.QuantityLength, p.PropDiamM), components.FromSI(th.Units, components.QuantityLength, 0.10), components.FromSI(th.Units, components.QuantityLength, 0.90), components.FromSI(th.Units, components.QuantityLength, 0.3556), components.FromSI(th.Units, components.QuantityLength, 0.0254), components.UnitSuffix(th.Units, components.QuantityLength), func(v float64) {
			next := s.params
			next.PropDiamM = clampF(components.ToSI(th.Units, components.QuantityLength, v), 0.10, 0.90)
			syncToModel(next)
		}},
		{7, "Prop Pitch P", components.FormatUnitValue(th.Units, components.QuantityLength, p.PropPitchM, 3), components.FromSI(th.Units, components.QuantityLength, p.PropPitchM), components.FromSI(th.Units, components.QuantityLength, 0.04), components.FromSI(th.Units, components.QuantityLength, 0.60), components.FromSI(th.Units, components.QuantityLength, 0.1778), components.FromSI(th.Units, components.QuantityLength, 0.0127), components.UnitSuffix(th.Units, components.QuantityLength), func(v float64) {
			next := s.params
			next.PropPitchM = clampF(components.ToSI(th.Units, components.QuantityLength, v), 0.04, 0.60)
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
		{"Static / Cruise Thrust", fmt.Sprintf("%s / %s (P/D %.2f)", components.FormatForce(th, res.StaticThrustN), components.FormatForce(th, res.CruiseThrustN), res.PitchToDiamRatio)},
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
