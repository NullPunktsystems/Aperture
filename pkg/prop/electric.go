package prop

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// ElectricPowertrainSpec holds the coupled BLDC motor, ESC, 2RC LiPo battery,
// and BEMT propeller parameters for an electric aircraft powertrain.
type ElectricPowertrainSpec struct {
	MotorKV          float64 `json:"motor_kv"`            // Motor velocity constant [RPM/V]
	MotorRmOhm       float64 `json:"motor_rm_ohm"`        // Winding phase-to-phase resistance [Ohm]
	MotorI0A         float64 `json:"motor_i0_a"`          // No-load current [A]
	ESCResistanceOhm float64 `json:"esc_resistance_ohm"`  // ESC MOSFET + wiring resistance [Ohm]
	BatteryCellsS    int     `json:"battery_cells_s"`     // LiPo series cell count (S)
	BatteryCapAh     float64 `json:"battery_cap_ah"`      // LiPo pack capacity [Ah]
	BatteryMaxCRate  float64 `json:"battery_max_c_rate"`  // Continuous discharge rating [C]
	BatterySoC       float64 `json:"battery_soc"`         // State of charge [0..1]
	PropDiamM        float64 `json:"prop_diam_m"`         // Propeller diameter D [m]
	PropPitchM       float64 `json:"prop_pitch_m"`        // Propeller geometric pitch P [m]
	PropBlades       int     `json:"prop_blades"`         // Propeller blade count
	Throttle         float64            `json:"throttle"`            // ESC throttle duty [0..1]
	CruiseMS         float64            `json:"cruise_m_s"`          // Reference cruise airspeed [m/s]
	AltM             float64            `json:"alt_m"`               // Operating altitude [m]
	PropTable        *MeasuredPropTable `json:"-"`                   // Optional measured APC/UIUC table; nil falls back to BEMT
}

// ElectricPointResult holds the solved BLDC + ESC + Battery + BEMT operating
// point at a single flight condition (v0, rho, throttle).
type ElectricPointResult struct {
	OmegaRadS        float64 `json:"omega_rad_s"`
	RPM              float64 `json:"rpm"`
	CurrentA         float64 `json:"current_a"`
	BusVoltV         float64 `json:"bus_volt_v"`
	TerminalVoltV    float64 `json:"terminal_volt_v"`
	ElecPowerW       float64 `json:"elec_power_w"`
	ShaftPowerW      float64 `json:"shaft_power_w"`
	ThrustN          float64 `json:"thrust_n"`
	TorqueNm         float64 `json:"torque_nm"`
	MotorEfficiency  float64 `json:"motor_efficiency"`
	PropEfficiency   float64 `json:"prop_efficiency"`
	SystemEfficiency float64 `json:"system_efficiency"`
	AdvanceRatioJ    float64 `json:"advance_ratio_j"`
}

// ElectricSizingResult holds static + cruise sizing metrics for an electric
// UAV/aircraft powertrain.
type ElectricSizingResult struct {
	PackNominalV       float64 `json:"pack_nominal_v"`
	PackOCVV           float64 `json:"pack_ocv_v"`
	TerminalVoltV      float64 `json:"terminal_volt_v"`
	StaticRPM          float64 `json:"static_rpm"`
	CruiseRPM          float64 `json:"cruise_rpm"`
	StaticCurrentA     float64 `json:"static_current_a"`
	CruiseCurrentA     float64 `json:"cruise_current_a"`
	ElecPowerW         float64 `json:"elec_power_w"`
	ShaftPowerW        float64 `json:"shaft_power_w"`
	StaticThrustN      float64 `json:"static_thrust_n"`
	CruiseThrustN      float64 `json:"cruise_thrust_n"`
	MotorEfficiency    float64 `json:"motor_efficiency"`
	PropEfficiency     float64 `json:"prop_efficiency"`
	SystemEfficiency   float64 `json:"system_efficiency"`
	CRateLoad          float64 `json:"c_rate_load"`
	CRateWarning       bool    `json:"c_rate_warning"`
	CRateOverLimit     bool    `json:"c_rate_over_limit"`
	HoverEnduranceMin  float64 `json:"hover_endurance_min"`
	CruiseEnduranceMin float64 `json:"cruise_endurance_min"`
	AdvanceRatioJ      float64 `json:"advance_ratio_j"`
	PitchToDiamRatio   float64 `json:"pitch_to_diam_ratio"`
}

// DefaultElectricPowertrain derives a sanitized ElectricPowertrainSpec from a
// persisted model.PropulsionSpec (falling back to a 2 m UAV 6S 5 Ah 14x7 setup
// when optional fields are omitted).
func DefaultElectricPowertrain(spec model.PropulsionSpec, cruiseMS, altM, throttle float64) ElectricPowertrainSpec {
	cells := spec.BatteryCellsS
	if cells < 2 {
		cells = 6
	} else if cells > 24 {
		cells = 24
	}
	capAh := sanitizePos(spec.BatteryCapacityAh, 5.0)
	maxC := sanitizePos(spec.BatteryMaxCRate, 25.0)
	diam := sanitizePos(spec.PropDiamM, 0.3556) // 14 in
	pitch := sanitizePos(spec.PropPitchM, diam*0.50)
	blades := spec.PropBlades
	if blades < 2 {
		blades = 2
	} else if blades > 6 {
		blades = 6
	}
	kv := sanitizePos(spec.MotorKV, 0)
	if kv <= 0 {
		// Size KV inversely with diameter and cell count so tip speed stays subsonic (~0.4 M).
		kv = math.Round(clampFloat(1250.0/(math.Max(diam, 0.12)*float64(cells)), 180.0, 2400.0))
	}
	rm := sanitizePos(spec.MotorRmOhm, 0.045)
	i0 := sanitizePos(spec.MotorI0A, 1.2)
	rESC := sanitizePos(spec.ESCResistanceOhm, 0.008)
	if throttle <= 0 || math.IsNaN(throttle) || math.IsInf(throttle, 0) {
		throttle = 0.75
	}
	if cruiseMS <= 0 || math.IsNaN(cruiseMS) || math.IsInf(cruiseMS, 0) {
		cruiseMS = 18.0
	}
	if math.IsNaN(altM) || math.IsInf(altM, 0) {
		altM = 0
	}
	tbl := LookupMeasuredProp(spec.ID)
	if tbl == nil && spec.Name != "" {
		tbl = LookupMeasuredProp(spec.Name)
	}
	return ElectricPowertrainSpec{
		MotorKV:          clampFloat(kv, 80.0, 5000.0),
		MotorRmOhm:       clampFloat(rm, 0.002, 2.0),
		MotorI0A:         clampFloat(i0, 0.05, 15.0),
		ESCResistanceOhm: clampFloat(rESC, 0.001, 0.5),
		BatteryCellsS:    cells,
		BatteryCapAh:     clampFloat(capAh, 0.3, 100.0),
		BatteryMaxCRate:  clampFloat(maxC, 2.0, 120.0),
		BatterySoC:       0.85,
		PropDiamM:        clampFloat(diam, 0.08, 3.0),
		PropPitchM:       clampFloat(pitch, 0.03, 2.5),
		PropBlades:       blades,
		Throttle:         clampFloat(throttle, 0.0, 1.0),
		CruiseMS:         clampFloat(cruiseMS, 0.0, 120.0),
		AltM:             clampFloat(altM, 0.0, 20000.0),
		PropTable:        tbl,
	}
}

// ApplyElectricPowertrainToSpec writes sanitized electric powertrain parameters
// and solved thrust/power back onto a model.PropulsionSpec for persistence.
func ApplyElectricPowertrainToSpec(dst *model.PropulsionSpec, p ElectricPowertrainSpec, res ElectricSizingResult) {
	if dst == nil {
		return
	}
	s := sanitizeElectricSpec(p)
	dst.Type = "electric"
	dst.BatteryCellsS = s.BatteryCellsS
	dst.BatteryCapacityAh = s.BatteryCapAh
	dst.BatteryMaxCRate = s.BatteryMaxCRate
	dst.PropDiamM = s.PropDiamM
	dst.PropPitchM = s.PropPitchM
	dst.PropBlades = s.PropBlades
	dst.MotorKV = s.MotorKV
	dst.MotorRmOhm = s.MotorRmOhm
	dst.MotorI0A = s.MotorI0A
	dst.ESCResistanceOhm = s.ESCResistanceOhm
	if !math.IsNaN(res.ElecPowerW) && !math.IsInf(res.ElecPowerW, 0) {
		dst.PowerW = math.Max(50.0, res.ElecPowerW)
	}
	if !math.IsNaN(res.StaticThrustN) && !math.IsInf(res.StaticThrustN, 0) {
		dst.MaxThrustN = math.Max(1.0, res.StaticThrustN)
	}
}

// BuildPitchedBEMTProp constructs a 14-station tapered propeller blade geometry
// with constant geometric pitch P [m] across radius for Ning BEMT analysis.
func BuildPitchedBEMTProp(diamM, pitchM float64, blades int) BEMTPropSpec {
	if math.IsNaN(diamM) || math.IsInf(diamM, 0) || diamM <= 0.05 {
		diamM = 0.3556
	}
	if math.IsNaN(pitchM) || math.IsInf(pitchM, 0) || pitchM <= 0.02 {
		pitchM = diamM * 0.50
	}
	if blades < 2 {
		blades = 2
	} else if blades > 8 {
		blades = 8
	}
	rTip := 0.5 * diamM
	rHub := 0.14 * rTip
	const n = 14
	stations := make([]BladeStation, n)
	for i := 0; i < n; i++ {
		frac := 0.16 + 0.80*(float64(i)/float64(n-1))
		r := frac * rTip
		chord := rTip * (0.165 - 0.14*math.Pow(frac-0.45, 2))
		if chord < 0.045*rTip {
			chord = 0.045 * rTip
		}
		beta := math.Atan2(pitchM, 2.0*math.Pi*r)
		stations[i] = BladeStation{
			RadiusM:  r,
			ChordM:   chord,
			TwistRad: beta,
			ClAlpha:  5.73,
			Alpha0L:  -0.035,
			Cd0:      0.015,
			ClMax:    1.30,
		}
	}
	return BEMTPropSpec{
		NumBlades: blades,
		RadiusM:   rTip,
		HubRadius: rHub,
		Stations:  stations,
	}
}

// NewBatteryPack2RC creates a BatteryPack2RC initialized with realistic LiPo
// series resistance and 2-RC polarization time constants from an electric spec.
func NewBatteryPack2RC(p ElectricPowertrainSpec, tempK float64) BatteryPack2RC {
	s := sanitizeElectricSpec(p)
	if math.IsNaN(tempK) || math.IsInf(tempK, 0) || tempK <= 0 {
		tempK = 288.15
	}
	rPack := 0.004 * float64(s.BatteryCellsS) * (5.0 / math.Max(s.BatteryCapAh, 1.0))
	return BatteryPack2RC{
		CapacityAh:  s.BatteryCapAh,
		CellsSeries: s.BatteryCellsS,
		CellsPar:    1,
		R0Ohm:       rPack,
		R1Ohm:       0.4 * rPack,
		C1F:         120.0,
		R2Ohm:       0.6 * rPack,
		C2F:         600.0,
		MaxCRate:    s.BatteryMaxCRate,
		SoC:         s.BatterySoC,
		TempK:       tempK,
	}
}

// SolveElectricPoint solves the coupled BatteryPack2RC + ESC + BLDC motor +
// Ning BEMT propeller torque-RPM equilibrium at flight speed v0 [m/s] and air
// density rho [kg/m^3]. If batt != nil and dt > 0, advances the 2-RC battery
// electrical & thermal state via batt.Step.
func SolveElectricPoint(p ElectricPowertrainSpec, v0, rho float64, batt *BatteryPack2RC, dt float64) ElectricPointResult {
	s := sanitizeElectricSpec(p)
	if math.IsNaN(v0) || math.IsInf(v0, 0) || v0 < 0 {
		v0 = 0
	}
	if math.IsNaN(rho) || math.IsInf(rho, 0) || rho <= 0 {
		return ElectricPointResult{}
	}
	if s.Throttle <= 1e-4 {
		var vOC float64
		if batt != nil {
			vOC = batt.OpenCircuitVoltage()
		} else {
			tmp := NewBatteryPack2RC(s, 288.15)
			vOC = tmp.OpenCircuitVoltage()
		}
		return ElectricPointResult{TerminalVoltV: vOC}
	}

	var localBatt BatteryPack2RC
	if batt == nil {
		localBatt = NewBatteryPack2RC(s, 288.15)
		batt = &localBatt
	}
	vOCV := batt.OpenCircuitVoltage()
	vEff := math.Max(1.0, vOCV-batt.Vc1-batt.Vc2)
	rPack := defaultIfZero(batt.R0Ohm, 0.004*float64(s.BatteryCellsS)*(5.0/math.Max(s.BatteryCapAh, 1.0)))

	ke := 60.0 / (2.0 * math.Pi * s.MotorKV)
	kt := ke
	rTotal := s.MotorRmOhm + s.ESCResistanceOhm + rPack
	vBus := s.Throttle * vEff
	bemt := BuildPitchedBEMTProp(s.PropDiamM, s.PropPitchM, s.PropBlades)
	evalProp := func(om float64) BEMTResult {
		if s.PropTable != nil {
			return SolveMeasuredProp(s.PropTable, s.PropDiamM, v0, rho, om)
		}
		return SolveBEMT(bemt, v0, rho, om, 0.0)
	}

	omegaMax := vBus / math.Max(ke, 1e-6)
	if omegaMax <= 1.0 {
		return ElectricPointResult{BusVoltV: vBus, TerminalVoltV: vEff}
	}

	lo, hi := 1.0, omegaMax*0.998
	tol := 1e-5 * math.Max(1.0, omegaMax)
	for iter := 0; iter < 42 && (hi-lo) > tol; iter++ {
		mid := 0.5 * (lo + hi)
		iMid := (vBus - mid*ke) / rTotal
		if iMid < s.MotorI0A {
			iMid = s.MotorI0A
		}
		qMotor := kt * math.Max(0, iMid-s.MotorI0A)
		res := evalProp(mid)
		if qMotor > res.TorqueNm {
			lo = mid
		} else {
			hi = mid
		}
	}

	omega := 0.5 * (lo + hi)
	currentA := (vBus - omega*ke) / rTotal
	if currentA < s.MotorI0A {
		currentA = s.MotorI0A
	}
	vTerm := math.Max(0, vEff-currentA*rPack)
	elecW := vTerm * currentA
	if dt > 0 && !math.IsNaN(dt) && !math.IsInf(dt, 0) {
		tAmb := batt.TempK
		if tAmb <= 0 || math.IsNaN(tAmb) || math.IsInf(tAmb, 0) {
			tAmb = 288.15
		}
		delivW, vStep, iStep := batt.Step(elecW, tAmb, dt)
		elecW = delivW
		vTerm = vStep
		currentA = iStep
	}
	res := evalProp(omega)
	shaftW := math.Max(0, res.PowerW)
	thrustN := math.Max(0, res.ThrustN)
	motorEff := 0.0
	if elecW > 1e-3 {
		motorEff = clampFloat(shaftW/elecW, 0, 0.96)
	}
	sysEff := clampFloat(motorEff*res.Efficiency, 0, 0.90)

	return ElectricPointResult{
		OmegaRadS:        omega,
		RPM:              omega * 30.0 / math.Pi,
		CurrentA:         currentA,
		BusVoltV:         vBus,
		TerminalVoltV:    vTerm,
		ElecPowerW:       elecW,
		ShaftPowerW:      shaftW,
		ThrustN:          thrustN,
		TorqueNm:         res.TorqueNm,
		MotorEfficiency:  motorEff,
		PropEfficiency:   res.Efficiency,
		SystemEfficiency: sysEff,
		AdvanceRatioJ:    res.AdvanceRatio,
	}
}

// EvaluateElectricPowertrain solves both static (hover/takeoff, v0 = 0) and
// cruise operating points for an electric UAV/aircraft powertrain.
func EvaluateElectricPowertrain(p ElectricPowertrainSpec) ElectricSizingResult {
	s := sanitizeElectricSpec(p)
	atmoSt := atmo.DefaultISA().Sample(s.AltM)
	rho := atmoSt.Rho
	if rho <= 0 || math.IsNaN(rho) || math.IsInf(rho, 0) {
		rho = 1.225
	}
	batt := NewBatteryPack2RC(s, atmoSt.T)
	vOCV := batt.OpenCircuitVoltage()
	vNom := 3.7 * float64(s.BatteryCellsS)

	statPt := SolveElectricPoint(s, 0.0, rho, &batt, 0.0)
	crPt := SolveElectricPoint(s, s.CruiseMS, rho, &batt, 0.0)

	cLoad := crPt.CurrentA / s.BatteryCapAh
	hoverMin := 0.0
	if statPt.CurrentA > 1e-3 {
		hoverMin = (0.80 * s.BatteryCapAh / statPt.CurrentA) * 60.0
	}
	cruiseMin := 0.0
	if crPt.CurrentA > 1e-3 {
		cruiseMin = (0.80 * s.BatteryCapAh / crPt.CurrentA) * 60.0
	}

	return ElectricSizingResult{
		PackNominalV:       vNom,
		PackOCVV:           vOCV,
		TerminalVoltV:      crPt.TerminalVoltV,
		StaticRPM:          statPt.RPM,
		CruiseRPM:          crPt.RPM,
		StaticCurrentA:     statPt.CurrentA,
		CruiseCurrentA:     crPt.CurrentA,
		ElecPowerW:         crPt.ElecPowerW,
		ShaftPowerW:        crPt.ShaftPowerW,
		StaticThrustN:      statPt.ThrustN,
		CruiseThrustN:      crPt.ThrustN,
		MotorEfficiency:    crPt.MotorEfficiency,
		PropEfficiency:     crPt.PropEfficiency,
		SystemEfficiency:   crPt.SystemEfficiency,
		CRateLoad:          cLoad,
		CRateWarning:       cLoad > 0.80*s.BatteryMaxCRate,
		CRateOverLimit:     cLoad > s.BatteryMaxCRate,
		HoverEnduranceMin:  hoverMin,
		CruiseEnduranceMin: cruiseMin,
		AdvanceRatioJ:      crPt.AdvanceRatioJ,
		PitchToDiamRatio:   s.PropPitchM / s.PropDiamM,
	}
}

func sanitizeElectricSpec(p ElectricPowertrainSpec) ElectricPowertrainSpec {
	cells := p.BatteryCellsS
	if cells < 2 {
		cells = 2
	} else if cells > 24 {
		cells = 24
	}
	blades := p.PropBlades
	if blades < 2 {
		blades = 2
	} else if blades > 8 {
		blades = 8
	}
	diam := clampFloat(sanitizePos(p.PropDiamM, 0.3556), 0.08, 3.0)
	pitch := clampFloat(sanitizePos(p.PropPitchM, diam*0.50), 0.03, 2.5)
	soc := p.BatterySoC
	if math.IsNaN(soc) || math.IsInf(soc, 0) || soc <= 0 {
		soc = 0.85
	}
	soc = clampFloat(soc, 0.05, 1.0)
	thr := p.Throttle
	if math.IsNaN(thr) || math.IsInf(thr, 0) {
		thr = 0.75
	}
	thr = clampFloat(thr, 0.0, 1.0)
	alt := p.AltM
	if math.IsNaN(alt) || math.IsInf(alt, 0) {
		alt = 0.0
	}
	alt = clampFloat(alt, 0.0, 20000.0)
	vCr := p.CruiseMS
	if math.IsNaN(vCr) || math.IsInf(vCr, 0) {
		vCr = 18.0
	}
	vCr = clampFloat(vCr, 0.0, 120.0)
	return ElectricPowertrainSpec{
		MotorKV:          clampFloat(sanitizePos(p.MotorKV, 650.0), 80.0, 5000.0),
		MotorRmOhm:       clampFloat(sanitizePos(p.MotorRmOhm, 0.045), 0.002, 2.0),
		MotorI0A:         clampFloat(sanitizePos(p.MotorI0A, 1.2), 0.05, 15.0),
		ESCResistanceOhm: clampFloat(sanitizePos(p.ESCResistanceOhm, 0.008), 0.001, 0.5),
		BatteryCellsS:    cells,
		BatteryCapAh:     clampFloat(sanitizePos(p.BatteryCapAh, 5.0), 0.3, 100.0),
		BatteryMaxCRate:  clampFloat(sanitizePos(p.BatteryMaxCRate, 25.0), 2.0, 120.0),
		BatterySoC:       soc,
		PropDiamM:        diam,
		PropPitchM:       pitch,
		PropBlades:       blades,
		Throttle:         thr,
		CruiseMS:         vCr,
		AltM:             alt,
		PropTable:        p.PropTable,
	}
}

func sanitizePos(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return fallback
	}
	return v
}

func clampFloat(v, lo, hi float64) float64 {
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
