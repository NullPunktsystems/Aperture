// Package rotorcraft implements hover momentum-blade-element theory (MBET),
// multi-rotor Peukert battery endurance and payload-range estimation, and
// hybrid eVTOL (Tilt-Rotor & Lift+Cruise) longitudinal transition corridor solvers.
package rotorcraft

import (
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

const g0 = atmo.G0

// RotorConfig defines a single-rotor or multi-rotor lifting system.
type RotorConfig struct {
	NumRotors     int     `json:"num_rotors"`
	RadiusM       float64 `json:"radius_m"`
	HubCutoutFrac float64 `json:"hub_cutout_frac"` // r_hub / R in [0, 0.45]
	NumBlades     int     `json:"num_blades"`
	MeanChordM    float64 `json:"mean_chord_m"`
	Solidity      float64 `json:"solidity"`        // sigma = N_b * c / (pi * R); auto-derived if <= 0
	TipSpeedMS    float64 `json:"tip_speed_m_s"`   // Omega * R [m/s]
	RPM           float64 `json:"rpm"`             // Optional alternative to TipSpeedMS
	Cd0Blade      float64 `json:"cd0_blade"`       // Mean blade profile drag (default 0.012)
	InducedKappa  float64 `json:"induced_kappa"`   // Non-uniform inflow/tip-loss factor >= 1.0 (default 1.15)
	SwirlFactor   float64 `json:"swirl_factor"`    // Wake swirl induced factor multiplying CT (default 0.50)
	CoaxialFactor float64 `json:"coaxial_factor"`  // Coaxial overlap factor (1.0 isolated, ~1.28 coaxial)
	DownloadFrac  float64 `json:"download_frac"`   // Vertical airframe download f_dl in [0, 0.30]
	MotorESCEff   float64 `json:"motor_esc_eff"`   // Combined motor * ESC efficiency in (0, 1] (default 0.85)
	AuxShaftFrac  float64 `json:"aux_shaft_frac"`  // Anti-torque / transmission shaft fraction (default 0)
	AuxElecPowerW float64 `json:"aux_elec_power_w"` // Continuous avionics/payload electrical power [W]
}

// Sanitize validates and fills physical defaults on RotorConfig.
func (c RotorConfig) Sanitize() (RotorConfig, error) {
	if c.NumRotors < 1 {
		return c, errors.New("rotorcraft: NumRotors must be >= 1")
	}
	if !isFinite(c.RadiusM) || c.RadiusM <= 0.01 {
		return c, errors.New("rotorcraft: RadiusM must be > 0.01 m")
	}
	if !isFinite(c.HubCutoutFrac) || c.HubCutoutFrac < 0 {
		c.HubCutoutFrac = 0
	} else if c.HubCutoutFrac > 0.45 {
		c.HubCutoutFrac = 0.45
	}
	if c.NumBlades < 1 {
		c.NumBlades = 3
	}
	if (!isFinite(c.Solidity) || c.Solidity <= 0) && isFinite(c.MeanChordM) && c.MeanChordM > 0 {
		c.Solidity = float64(c.NumBlades) * c.MeanChordM / (math.Pi * c.RadiusM)
	}
	if !isFinite(c.Solidity) || c.Solidity <= 0 {
		c.Solidity = 0.08
	}
	if c.Solidity > 0.45 {
		c.Solidity = 0.45
	}
	if (!isFinite(c.TipSpeedMS) || c.TipSpeedMS <= 0) && isFinite(c.RPM) && c.RPM > 0 {
		c.TipSpeedMS = (c.RPM * 2.0 * math.Pi / 60.0) * c.RadiusM
	}
	if !isFinite(c.TipSpeedMS) || c.TipSpeedMS <= 1.0 {
		c.TipSpeedMS = 165.0
	}
	if !isFinite(c.Cd0Blade) || c.Cd0Blade <= 0 {
		c.Cd0Blade = 0.012
	}
	if !isFinite(c.InducedKappa) || c.InducedKappa < 1.0 {
		c.InducedKappa = 1.15
	}
	if !isFinite(c.SwirlFactor) || c.SwirlFactor < 0 {
		c.SwirlFactor = 0.50
	}
	if !isFinite(c.CoaxialFactor) || c.CoaxialFactor < 1.0 {
		c.CoaxialFactor = 1.0
	}
	if !isFinite(c.DownloadFrac) || c.DownloadFrac < 0 {
		c.DownloadFrac = 0
	} else if c.DownloadFrac > 0.30 {
		c.DownloadFrac = 0.30
	}
	if !isFinite(c.MotorESCEff) || c.MotorESCEff <= 0.05 || c.MotorESCEff > 1.0 {
		c.MotorESCEff = 0.85
	}
	if !isFinite(c.AuxShaftFrac) || c.AuxShaftFrac < 0 {
		c.AuxShaftFrac = 0
	}
	if !isFinite(c.AuxElecPowerW) || c.AuxElecPowerW < 0 {
		c.AuxElecPowerW = 0
	}
	return c, nil
}

// HoverResult contains hover momentum-blade-element theory (MBET) performance metrics.
type HoverResult struct {
	GrossWeightN        float64 `json:"gross_weight_n"`
	TotalThrustN        float64 `json:"total_thrust_n"`
	PerRotorThrustN     float64 `json:"per_rotor_thrust_n"`
	TotalDiskAreaM2     float64 `json:"total_disk_area_m2"`
	DiskLoadingNm2      float64 `json:"disk_loading_n_m2"`
	DiskLoadingKgM2     float64 `json:"disk_loading_kg_m2"`
	InducedVelocityMS   float64 `json:"induced_velocity_m_s"`
	IdealPowerW         float64 `json:"ideal_power_w"`
	InducedPowerW       float64 `json:"induced_power_w"`
	SwirlPowerW         float64 `json:"swirl_power_w"`
	ProfilePowerW       float64 `json:"profile_power_w"`
	TotalShaftPowerW    float64 `json:"total_shaft_power_w"`
	TotalElecPowerW     float64 `json:"total_elec_power_w"`
	FigureOfMerit       float64 `json:"figure_of_merit"`
	PowerLoadingNPerKW  float64 `json:"power_loading_n_per_kw"`
	CT                  float64 `json:"ct"`
	CP                  float64 `json:"cp"`
	MeanBladeCL         float64 `json:"mean_blade_cl"`
	TipMach             float64 `json:"tip_mach"`
	BladeStallRisk      bool    `json:"blade_stall_risk"`
	CompressibilityRisk bool    `json:"compressibility_risk"`
}

// ForwardFlightResult contains multi-rotor Glauert forward-flight power metrics.
type ForwardFlightResult struct {
	AirspeedMS        float64 `json:"airspeed_m_s"`
	RotorTiltRad      float64 `json:"rotor_tilt_rad"`
	TotalThrustN      float64 `json:"total_thrust_n"`
	ParasiteDragN     float64 `json:"parasite_drag_n"`
	InducedVelocityMS float64 `json:"induced_velocity_m_s"`
	AdvanceRatioMu    float64 `json:"advance_ratio_mu"`
	InducedPowerW     float64 `json:"induced_power_w"`
	ProfilePowerW     float64 `json:"profile_power_w"`
	ParasitePowerW    float64 `json:"parasite_power_w"`
	TotalShaftPowerW  float64 `json:"total_shaft_power_w"`
	TotalElecPowerW   float64 `json:"total_elec_power_w"`
}

// EvaluateHover computes hover disk loading, induced velocity, ideal/induced/swirl/profile
// power, total shaft & electrical power, and Figure of Merit (FM) via MBET.
// If rhoOverride <= 0, ISA 1976 atmosphere at altM is sampled automatically.
func EvaluateHover(cfg RotorConfig, grossMassKg, altM, rhoOverride float64) (HoverResult, error) {
	rc, err := cfg.Sanitize()
	if err != nil {
		return HoverResult{}, err
	}
	res, _, err := evaluateHoverSanitized(rc, grossMassKg, altM, rhoOverride)
	return res, err
}

func evaluateHoverSanitized(rc RotorConfig, grossMassKg, altM, rhoOverride float64) (HoverResult, float64, error) {
	if !isFinite(grossMassKg) || grossMassKg <= 0 {
		return HoverResult{}, 0, errors.New("rotorcraft: grossMassKg must be > 0")
	}
	if !isFinite(altM) {
		return HoverResult{}, 0, errors.New("rotorcraft: non-finite altitude")
	}
	atmoSt := atmo.DefaultISA().Sample(altM)
	rho := atmoSt.Rho
	if isFinite(rhoOverride) && rhoOverride > 0 {
		rho = rhoOverride
	}
	if rho <= 1e-6 {
		return HoverResult{}, 0, errors.New("rotorcraft: invalid air density")
	}

	weightN := grossMassKg * g0
	totalThrustN := weightN * (1.0 + rc.DownloadFrac)
	numRotorsF := float64(rc.NumRotors)
	perRotorT := totalThrustN / numRotorsF

	fullDisk1 := math.Pi * rc.RadiusM * rc.RadiusM
	effDisk1 := fullDisk1 * (1.0 - rc.HubCutoutFrac*rc.HubCutoutFrac)
	totalDiskArea := numRotorsF * effDisk1
	dlNm2 := weightN / totalDiskArea
	dlKgm2 := grossMassKg / totalDiskArea

	// Actuator-disk hover induced velocity & ideal momentum power:
	vh := math.Sqrt(totalThrustN / (2.0 * rho * totalDiskArea))
	pIdeal := totalThrustN * vh

	// Non-dimensional rotor thrust coefficient & wake swirl + induced power:
	vTip := rc.TipSpeedMS
	rhoFullV2 := rho * fullDisk1 * vTip * vTip
	ct := perRotorT / rhoFullV2
	pInducedBase := rc.InducedKappa * rc.CoaxialFactor * pIdeal
	pSwirl := pInducedBase * (rc.SwirlFactor * ct)
	pInducedTot := pInducedBase + pSwirl

	// Blade-element profile power P0 = N_rotors * (sigma * Cd0 / 8) * rho * A_1 * V_tip^3:
	cp0 := (rc.Solidity * rc.Cd0Blade) / 8.0
	rhoFullV3 := rhoFullV2 * vTip
	pProfile := numRotorsF * cp0 * rhoFullV3

	pRotorTot := pInducedTot + pProfile
	pShaft := pRotorTot * (1.0 + rc.AuxShaftFrac)
	pElec := pShaft/rc.MotorESCEff + rc.AuxElecPowerW

	fm := 0.0
	if pRotorTot > 1e-9 {
		fm = clamp(pIdeal/pRotorTot, 0.0, 1.0)
	}
	cp := (pRotorTot / numRotorsF) / rhoFullV3
	meanCL := 6.0 * ct / math.Max(rc.Solidity, 1e-4)
	tipMach := vTip / math.Max(atmoSt.SpeedOfSound, 1.0)
	pLoad := 0.0
	if pShaft > 1e-6 {
		pLoad = weightN / (pShaft / 1000.0)
	}

	return HoverResult{
		GrossWeightN:        weightN,
		TotalThrustN:        totalThrustN,
		PerRotorThrustN:     perRotorT,
		TotalDiskAreaM2:     totalDiskArea,
		DiskLoadingNm2:      dlNm2,
		DiskLoadingKgM2:     dlKgm2,
		InducedVelocityMS:   vh,
		IdealPowerW:         pIdeal,
		InducedPowerW:       pInducedTot,
		SwirlPowerW:         pSwirl,
		ProfilePowerW:       pProfile,
		TotalShaftPowerW:    pShaft,
		TotalElecPowerW:     pElec,
		FigureOfMerit:       fm,
		PowerLoadingNPerKW:  pLoad,
		CT:                  ct,
		CP:                  cp,
		MeanBladeCL:         meanCL,
		TipMach:             tipMach,
		BladeStallRisk:      meanCL > 1.25,
		CompressibilityRisk: tipMach > 0.82,
	}, rho, nil
}

// EvaluateForwardRotorPower solves Glauert oblique-inflow momentum balance and blade profile
// advance-ratio drag for a multi-rotor cruising horizontally at airspeedMS [m/s].
func EvaluateForwardRotorPower(cfg RotorConfig, grossMassKg, airspeedMS, flatPlateAreaM2, altM, rhoOverride float64) (ForwardFlightResult, error) {
	if !isFinite(airspeedMS) || airspeedMS < 0 {
		return ForwardFlightResult{}, errors.New("rotorcraft: airspeedMS must be >= 0")
	}
	if !isFinite(flatPlateAreaM2) || flatPlateAreaM2 < 0 {
		return ForwardFlightResult{}, errors.New("rotorcraft: invalid flatPlateAreaM2")
	}
	rc, err := cfg.Sanitize()
	if err != nil {
		return ForwardFlightResult{}, err
	}
	hov, rho, err := evaluateHoverSanitized(rc, grossMassKg, altM, rhoOverride)
	if err != nil {
		return ForwardFlightResult{}, err
	}
	if airspeedMS < 1e-4 {
		return ForwardFlightResult{
			AirspeedMS:        0,
			RotorTiltRad:      0,
			TotalThrustN:      hov.TotalThrustN,
			ParasiteDragN:     0,
			InducedVelocityMS: hov.InducedVelocityMS,
			AdvanceRatioMu:    0,
			InducedPowerW:     hov.InducedPowerW,
			ProfilePowerW:     hov.ProfilePowerW,
			ParasitePowerW:    0,
			TotalShaftPowerW:  hov.TotalShaftPowerW,
			TotalElecPowerW:   hov.TotalElecPowerW,
		}, nil
	}

	fEq := flatPlateAreaM2
	if fEq <= 0 {
		fEq = 0.025 * hov.TotalDiskAreaM2
	}
	dragN := 0.5 * rho * airspeedMS * airspeedMS * fEq
	// Download vanishes rapidly once wake washes aft in forward flight:
	dlFade := math.Exp(-airspeedMS / 6.0)
	vertForceN := hov.GrossWeightN * (1.0 + rc.DownloadFrac*dlFade)
	thrustN := math.Sqrt(vertForceN*vertForceN + dragN*dragN)
	alphaD := math.Atan2(dragN, vertForceN)

	// Glauert forward-flight inflow fixed-point / Newton iteration:
	// vi = vhT^2 / sqrt((V*cos(alphaD))^2 + (V*sin(alphaD) + vi)^2)
	vhT2 := thrustN / (2.0 * rho * hov.TotalDiskAreaM2)
	invThrust := 1.0 / thrustN
	vx := airspeedMS * (vertForceN * invThrust)
	vz := airspeedMS * (dragN * invThrust)
	vx2 := vx * vx
	vi := math.Sqrt(vhT2)
	for iter := 0; iter < 20; iter++ {
		vzvi := vz + vi
		uTot2 := vx2 + vzvi*vzvi
		uTot := math.Sqrt(uTot2)
		if uTot < 1e-6 {
			break
		}
		invU := 1.0 / uTot
		f := vi - vhT2*invU
		df := 1.0 + vhT2*vzvi*(invU/uTot2)
		step := f / df
		vi = math.Max(0, vi-step)
		if math.Abs(step) < 1e-10 {
			break
		}
	}

	fullDisk1 := math.Pi * rc.RadiusM * rc.RadiusM
	vTip := rc.TipSpeedMS
	ct := (thrustN / float64(rc.NumRotors)) / (rho * fullDisk1 * vTip * vTip)
	mu := vx / vTip

	pInduced := rc.InducedKappa * rc.CoaxialFactor * (1.0 + rc.SwirlFactor*ct) * thrustN * vi
	pProfile := hov.ProfilePowerW * (1.0 + 4.65*mu*mu)
	pParasite := dragN * airspeedMS
	pShaft := (pInduced + pProfile + pParasite) * (1.0 + rc.AuxShaftFrac)
	pElec := pShaft/rc.MotorESCEff + rc.AuxElecPowerW

	return ForwardFlightResult{
		AirspeedMS:        airspeedMS,
		RotorTiltRad:      alphaD,
		TotalThrustN:      thrustN,
		ParasiteDragN:     dragN,
		InducedVelocityMS: vi,
		AdvanceRatioMu:    mu,
		InducedPowerW:     pInduced,
		ProfilePowerW:     pProfile,
		ParasitePowerW:    pParasite,
		TotalShaftPowerW:  pShaft,
		TotalElecPowerW:   pElec,
	}, nil
}

// SolveGlauertObliqueInflow computes induced velocity vi [m/s] for a rotor producing thrustN [N]
// over disk area diskAreaM2 [m^2] at freestream speed V [m/s] with axial inflow component vAxialMS [m/s]
// and edgewise component vEdgeMS [m/s].
func SolveGlauertObliqueInflow(thrustN, rho, diskAreaM2, vAxialMS, vEdgeMS float64) float64 {
	if thrustN <= 0 || rho <= 1e-6 || diskAreaM2 <= 1e-6 {
		return 0
	}
	vh2 := thrustN / (2.0 * rho * diskAreaM2)
	vi := math.Sqrt(vh2)
	vEdge2 := vEdgeMS * vEdgeMS
	if vAxialMS*vAxialMS+vEdge2 < 1e-10 {
		return vi
	}
	for iter := 0; iter < 24; iter++ {
		vzTot := math.Max(0, vAxialMS+vi)
		uTot2 := vEdge2 + vzTot*vzTot
		uTot := math.Sqrt(uTot2)
		if uTot < 1e-6 {
			return math.Sqrt(vh2)
		}
		invU := 1.0 / uTot
		f := vi - vh2*invU
		df := 1.0 + vh2*vzTot*(invU/uTot2)
		step := f / math.Max(df, 0.2)
		vi = math.Max(0, vi-step)
		if math.Abs(step) < 1e-10 {
			break
		}
	}
	return vi
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func clamp(v, lo, hi float64) float64 {
	if !isFinite(v) {
		return lo
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
