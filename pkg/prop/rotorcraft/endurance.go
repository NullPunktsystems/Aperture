package rotorcraft

import (
	"errors"
	"math"
)

// BatteryPackConfig models a LiPo/Li-Ion battery pack with Peukert high-rate capacity
// derating and internal ohmic resistance discharge efficiency.
type BatteryPackConfig struct {
	NominalVoltageV float64 `json:"nominal_voltage_v"`
	CellsSeries     int     `json:"cells_series"`
	CapacityAh      float64 `json:"capacity_ah"`
	ReferenceHours  float64 `json:"reference_hours"`  // Rated discharge time t_ref [h] (default 1.0 h = 1C)
	PeukertExponent float64 `json:"peukert_exponent"` // k_P >= 1.0 (default 1.08 for LiPo/Li-Ion)
	UsableDoD       float64 `json:"usable_dod"`       // Usable depth of discharge in (0, 1] (default 0.80)
	InternalResOhm  float64 `json:"internal_res_ohm"` // Pack DC internal resistance R0 [Ohm] (default 0.015)
}

// Sanitize validates and populates defaults on BatteryPackConfig.
func (b BatteryPackConfig) Sanitize() (BatteryPackConfig, error) {
	if (!isFinite(b.NominalVoltageV) || b.NominalVoltageV <= 0) && b.CellsSeries > 0 {
		b.NominalVoltageV = float64(b.CellsSeries) * 3.7
	}
	if !isFinite(b.NominalVoltageV) || b.NominalVoltageV <= 1.0 {
		return b, errors.New("rotorcraft: battery NominalVoltageV must be > 1 V")
	}
	if !isFinite(b.CapacityAh) || b.CapacityAh <= 0.01 {
		return b, errors.New("rotorcraft: battery CapacityAh must be > 0.01 Ah")
	}
	if !isFinite(b.ReferenceHours) || b.ReferenceHours <= 0 {
		b.ReferenceHours = 1.0
	}
	if !isFinite(b.PeukertExponent) || b.PeukertExponent < 1.0 {
		b.PeukertExponent = 1.08
	} else if b.PeukertExponent > 1.50 {
		b.PeukertExponent = 1.50
	}
	if !isFinite(b.UsableDoD) || b.UsableDoD <= 0.05 || b.UsableDoD > 1.0 {
		b.UsableDoD = 0.80
	}
	if !isFinite(b.InternalResOhm) || b.InternalResOhm < 0 {
		b.InternalResOhm = 0.015
	}
	return b, nil
}

// DischargeAtPower solves terminal voltage sag I*(V_nom - I*R0) = elecPowerW and returns
// pack current [A], terminal voltage [V], ohmic discharge efficiency eta_batt = V_term/V_nom,
// and Peukert endurance [s] at constant electrical power draw.
func (b BatteryPackConfig) DischargeAtPower(elecPowerW float64) (currentA, vTerm, dischargeEff, enduranceS float64, ok bool) {
	bs, err := b.Sanitize()
	if err != nil || !isFinite(elecPowerW) || elecPowerW <= 0 {
		return 0, 0, 0, 0, false
	}
	vNom := bs.NominalVoltageV
	r0 := bs.InternalResOhm
	if r0 <= 1e-9 {
		currentA = elecPowerW / vNom
		vTerm = vNom
		dischargeEff = 1.0
	} else {
		disc := vNom*vNom - 4.0*r0*elecPowerW
		if disc <= 0 {
			// Power exceeds maximum Thévenin power transfer V^2 / (4*R0).
			return vNom / (2.0 * r0), 0.5 * vNom, 0.5, 0, false
		}
		currentA = (vNom - math.Sqrt(disc)) / (2.0 * r0)
		vTerm = vNom - currentA*r0
		dischargeEff = clamp(vTerm/vNom, 0.0, 1.0)
	}
	if currentA <= 1e-9 {
		return 0, vNom, 1.0, 0, false
	}
	// Peukert's law: t_h = t_ref * DoD * (C_nom / (I * t_ref))^k_P
	tHours := bs.ReferenceHours * bs.UsableDoD * math.Pow(bs.CapacityAh/(currentA*bs.ReferenceHours), bs.PeukertExponent)
	return currentA, vTerm, dischargeEff, tHours * 3600.0, true
}

// EnduranceSpec configures multi-rotor hover + cruise mission endurance & range estimation.
type EnduranceSpec struct {
	Rotor           RotorConfig       `json:"rotor"`
	Battery         BatteryPackConfig `json:"battery"`
	EmptyMassKg     float64           `json:"empty_mass_kg"` // Airframe + propulsion + battery mass (excl. payload)
	PayloadMassKg   float64           `json:"payload_mass_kg"`
	FlatPlateAreaM2 float64           `json:"flat_plate_area_m2"`
	AltM            float64           `json:"alt_m"`
	HoverTimeS      float64           `json:"hover_time_s"`    // Takeoff/landing/loiter hover duration [s]
	CruiseSpeedMS   float64           `json:"cruise_speed_m_s"` // <= 0 auto-selects optimal max-range airspeed
}

// EnduranceResult summarizes hover endurance, optimal forward speeds, and combined mission range.
type EnduranceResult struct {
	GrossMassKg             float64     `json:"gross_mass_kg"`
	UsableNominalEnergyWh   float64     `json:"usable_nominal_energy_wh"`
	Hover                   HoverResult `json:"hover"`
	HoverCurrentA           float64     `json:"hover_current_a"`
	HoverTerminalVoltV      float64     `json:"hover_terminal_volt_v"`
	HoverDischargeEff       float64     `json:"hover_discharge_eff"`
	PureHoverEnduranceS     float64     `json:"pure_hover_endurance_s"`
	PureHoverEnduranceMin   float64     `json:"pure_hover_endurance_min"`
	MaxEnduranceSpeedMS     float64     `json:"max_endurance_speed_m_s"`
	MaxEnduranceMin         float64     `json:"max_endurance_min"`
	MaxRangeSpeedMS         float64     `json:"max_range_speed_m_s"`
	MaxRangeKM              float64     `json:"max_range_km"`
	CruiseSpeedMS           float64     `json:"cruise_speed_m_s"`
	CruiseElecPowerW        float64     `json:"cruise_elec_power_w"`
	CruiseCurrentA          float64     `json:"cruise_current_a"`
	CruiseDischargeEff      float64     `json:"cruise_discharge_eff"`
	MissionCruiseEnduranceS float64     `json:"mission_cruise_endurance_s"`
	MissionTotalTimeS       float64     `json:"mission_total_time_s"`
	MissionRangeM           float64     `json:"mission_range_m"`
	MissionRangeKM          float64     `json:"mission_range_km"`
	MissionFeasible         bool        `json:"mission_feasible"`
}

// PayloadTradePoint captures one point on the payload vs endurance & range trade curve.
type PayloadTradePoint struct {
	PayloadKg         float64 `json:"payload_kg"`
	GrossMassKg       float64 `json:"gross_mass_kg"`
	DiskLoadingNm2    float64 `json:"disk_loading_n_m2"`
	HoverElecPowerW   float64 `json:"hover_elec_power_w"`
	HoverEnduranceMin float64 `json:"hover_endurance_min"`
	MissionRangeKM    float64 `json:"mission_range_km"`
	MaxRangeKM        float64 `json:"max_range_km"`
	Feasible          bool    `json:"feasible"`
}

// EstimateEnduranceAndRange computes Peukert hover endurance, forward-flight power-bucket
// optimal endurance/range speeds, and combined hover + cruise mission range.
func EstimateEnduranceAndRange(spec EnduranceSpec) (EnduranceResult, error) {
	rc, err := spec.Rotor.Sanitize()
	if err != nil {
		return EnduranceResult{}, err
	}
	bc, err := spec.Battery.Sanitize()
	if err != nil {
		return EnduranceResult{}, err
	}
	if !isFinite(spec.EmptyMassKg) || spec.EmptyMassKg <= 0 {
		return EnduranceResult{}, errors.New("rotorcraft: EmptyMassKg must be > 0")
	}
	if !isFinite(spec.PayloadMassKg) || spec.PayloadMassKg < 0 {
		return EnduranceResult{}, errors.New("rotorcraft: PayloadMassKg must be >= 0")
	}
	if !isFinite(spec.AltM) || !isFinite(spec.HoverTimeS) || spec.HoverTimeS < 0 {
		return EnduranceResult{}, errors.New("rotorcraft: invalid AltM or HoverTimeS")
	}

	grossMass := spec.EmptyMassKg + spec.PayloadMassKg
	hov, err := EvaluateHover(rc, grossMass, spec.AltM, 0)
	if err != nil {
		return EnduranceResult{}, err
	}
	iHov, vTermHov, effHov, tHovS, okHov := bc.DischargeAtPower(hov.TotalElecPowerW)
	if !okHov || tHovS <= 0 {
		return EnduranceResult{
			GrossMassKg:     grossMass,
			Hover:           hov,
			MissionFeasible: false,
		}, nil
	}

	// Sweep forward airspeeds 0..45 m/s to locate min-power (max endurance) and max-range speeds.
	bestEndS := tHovS
	bestEndV := 0.0
	bestRangeM := 0.0
	bestRangeV := 0.0
	for iv := 1; iv <= 90; iv++ {
		v := float64(iv) * 0.5
		fwd, errF := EvaluateForwardRotorPower(rc, grossMass, v, spec.FlatPlateAreaM2, spec.AltM, 0)
		if errF != nil {
			continue
		}
		_, _, _, tFwdS, okF := bc.DischargeAtPower(fwd.TotalElecPowerW)
		if !okF || tFwdS <= 0 {
			continue
		}
		if tFwdS > bestEndS {
			bestEndS = tFwdS
			bestEndV = v
		}
		rngM := v * tFwdS
		if rngM > bestRangeM {
			bestRangeM = rngM
			bestRangeV = v
		}
	}

	vCruise := spec.CruiseSpeedMS
	if !isFinite(vCruise) || vCruise <= 0 {
		vCruise = bestRangeV
	}
	fwdCruise, err := EvaluateForwardRotorPower(rc, grossMass, vCruise, spec.FlatPlateAreaM2, spec.AltM, 0)
	if err != nil {
		return EnduranceResult{}, err
	}
	iCruise, _, effCruise, tFullCruiseS, okCruise := bc.DischargeAtPower(fwdCruise.TotalElecPowerW)

	// Fractional Peukert capacity consumption across Hover segment + Cruise segment:
	// Hover consumes fraction f_hov = HoverTimeS / PureHoverEnduranceS of usable Peukert capacity.
	hovFrac := spec.HoverTimeS / tHovS
	feasible := okCruise && hovFrac <= 1.0 && tFullCruiseS > 0
	remFrac := 0.0
	if feasible {
		remFrac = 1.0 - hovFrac
	}
	missionCruiseS := remFrac * tFullCruiseS
	missionRangeM := vCruise * missionCruiseS

	return EnduranceResult{
		GrossMassKg:             grossMass,
		UsableNominalEnergyWh:   bc.NominalVoltageV * bc.CapacityAh * bc.UsableDoD,
		Hover:                   hov,
		HoverCurrentA:           iHov,
		HoverTerminalVoltV:      vTermHov,
		HoverDischargeEff:       effHov,
		PureHoverEnduranceS:     tHovS,
		PureHoverEnduranceMin:   tHovS / 60.0,
		MaxEnduranceSpeedMS:     bestEndV,
		MaxEnduranceMin:         bestEndS / 60.0,
		MaxRangeSpeedMS:         bestRangeV,
		MaxRangeKM:              bestRangeM / 1000.0,
		CruiseSpeedMS:           vCruise,
		CruiseElecPowerW:        fwdCruise.TotalElecPowerW,
		CruiseCurrentA:          iCruise,
		CruiseDischargeEff:      effCruise,
		MissionCruiseEnduranceS: missionCruiseS,
		MissionTotalTimeS:       math.Min(spec.HoverTimeS, tHovS) + missionCruiseS,
		MissionRangeM:           missionRangeM,
		MissionRangeKM:          missionRangeM / 1000.0,
		MissionFeasible:         feasible,
	}, nil
}

// EvaluatePayloadTrade evaluates hover power, endurance, and mission range across payloadsKg.
func EvaluatePayloadTrade(spec EnduranceSpec, payloadsKg []float64) ([]PayloadTradePoint, error) {
	if len(payloadsKg) == 0 {
		return nil, errors.New("rotorcraft: payloadsKg slice must be non-empty")
	}
	out := make([]PayloadTradePoint, 0, len(payloadsKg))
	for _, pKg := range payloadsKg {
		if !isFinite(pKg) || pKg < 0 {
			return nil, errors.New("rotorcraft: payload mass must be finite and >= 0")
		}
		sp := spec
		sp.PayloadMassKg = pKg
		res, err := EstimateEnduranceAndRange(sp)
		if err != nil {
			return nil, err
		}
		out = append(out, PayloadTradePoint{
			PayloadKg:         pKg,
			GrossMassKg:       res.GrossMassKg,
			DiskLoadingNm2:    res.Hover.DiskLoadingNm2,
			HoverElecPowerW:   res.Hover.TotalElecPowerW,
			HoverEnduranceMin: res.PureHoverEnduranceMin,
			MissionRangeKM:    res.MissionRangeKM,
			MaxRangeKM:        res.MaxRangeKM,
			Feasible:          res.MissionFeasible,
		})
	}
	return out, nil
}
