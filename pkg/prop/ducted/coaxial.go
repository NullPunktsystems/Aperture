package ducted

import (
	"errors"
	"fmt"
	"math"
)

// RotorDiskSpec parameterizes a single rotor/propeller disk inside a coaxial pair.
type RotorDiskSpec struct {
	DiameterM        float64 `json:"diameter_m"`         // Outer diameter D [m] (> 0)
	HubDiameterRatio float64 `json:"hub_diameter_ratio"` // d_hub / D in [0, 0.50]
	NumBlades        int     `json:"num_blades"`         // Blade count (default 3)
	Solidity         float64 `json:"solidity"`           // Blade solidity sigma = N*c/(pi*R) (default 0.10)
	PitchDeg         float64 `json:"pitch_deg"`          // Collective blade pitch at 75% radius [deg]
	Cd0Blade         float64 `json:"cd0_blade"`          // Mean airfoil profile drag (default 0.012)
	ClAlphaPerRad    float64 `json:"cl_alpha_per_rad"`   // 2D lift-curve slope [1/rad] (default 5.73)
	InducedKappa     float64 `json:"induced_kappa"`      // Non-uniform inflow/tip-loss factor >= 1.0 (default 1.12)
	RPM              float64 `json:"rpm"`                // Rotor rotational speed (> 0)
}

// Sanitize validates bounds and fills defaults on RotorDiskSpec.
func (r RotorDiskSpec) Sanitize(role string) (RotorDiskSpec, error) {
	for _, v := range []float64{
		r.DiameterM, r.HubDiameterRatio, r.Solidity,
		r.PitchDeg, r.Cd0Blade, r.ClAlphaPerRad, r.InducedKappa, r.RPM,
	} {
		if !isFinite(v) {
			return r, fmt.Errorf("ducted: non-finite %s rotor parameter", role)
		}
	}
	if r.DiameterM <= 0.01 {
		return r, fmt.Errorf("ducted: %s DiameterM must be > 0.01 m, got %v", role, r.DiameterM)
	}
	if r.HubDiameterRatio < 0 || r.HubDiameterRatio > 0.50 {
		return r, fmt.Errorf("ducted: %s HubDiameterRatio must be in [0, 0.50], got %v", role, r.HubDiameterRatio)
	}
	if r.NumBlades < 0 {
		return r, fmt.Errorf("ducted: %s negative NumBlades %d", role, r.NumBlades)
	}
	if r.NumBlades == 0 {
		r.NumBlades = 3
	}
	if r.Solidity < 0 || r.Solidity > 0.55 {
		return r, fmt.Errorf("ducted: %s Solidity must be in (0, 0.55], got %v", role, r.Solidity)
	}
	if r.Solidity == 0 {
		r.Solidity = 0.10
	}
	if r.PitchDeg <= 0.5 || r.PitchDeg > 55.0 {
		return r, fmt.Errorf("ducted: %s PitchDeg must be in (0.5, 55] deg, got %v", role, r.PitchDeg)
	}
	if r.Cd0Blade < 0 {
		return r, fmt.Errorf("ducted: %s negative Cd0Blade", role)
	}
	if r.Cd0Blade == 0 {
		r.Cd0Blade = 0.012
	}
	if r.ClAlphaPerRad < 0 {
		return r, fmt.Errorf("ducted: %s negative ClAlphaPerRad", role)
	}
	if r.ClAlphaPerRad == 0 {
		r.ClAlphaPerRad = 5.73
	}
	if r.InducedKappa != 0 && r.InducedKappa < 1.0 {
		return r, fmt.Errorf("ducted: %s InducedKappa must be >= 1.0, got %v", role, r.InducedKappa)
	}
	if r.InducedKappa == 0 {
		r.InducedKappa = 1.12
	}
	if r.RPM <= 1.0 {
		return r, fmt.Errorf("ducted: %s RPM must be > 1, got %v", role, r.RPM)
	}
	return r, nil
}

// CoaxialConfig defines a counter-rotating coaxial rotor or propeller system
// separated axially by z / D_upper = AxialSpacingRatio.
type CoaxialConfig struct {
	Upper             RotorDiskSpec `json:"upper"`
	Lower             RotorDiskSpec `json:"lower"`
	AxialSpacingRatio float64       `json:"axial_spacing_ratio"` // z / D_upper in [0.02, 2.0]
	MotorEfficiency   float64       `json:"motor_efficiency"`    // Combined motor * ESC efficiency (default 0.88)
}

// CoaxialResult contains coupled upper/lower thrust, counter-rotating torque
// balance, slipstream contraction, interference factor kappa_int, and FM.
type CoaxialResult struct {
	UpperThrustN               float64 `json:"upper_thrust_n"`
	LowerThrustN               float64 `json:"lower_thrust_n"`
	TotalThrustN               float64 `json:"total_thrust_n"`
	UpperTorqueNm              float64 `json:"upper_torque_nm"` // Positive (+CCW/CW convention)
	LowerTorqueNm              float64 `json:"lower_torque_nm"` // Negative (counter-rotating)
	NetYawTorqueNm             float64 `json:"net_yaw_torque_nm"`
	UpperShaftPowerW           float64 `json:"upper_shaft_power_w"`
	LowerShaftPowerW           float64 `json:"lower_shaft_power_w"`
	TotalShaftPowerW           float64 `json:"total_shaft_power_w"`
	TotalElectricalPowerW      float64 `json:"total_electrical_power_w"`
	UpperInducedVelMS          float64 `json:"upper_induced_vel_m_s"`
	LowerInnerInducedVelMS     float64 `json:"lower_inner_induced_vel_m_s"`
	LowerOuterInducedVelMS     float64 `json:"lower_outer_induced_vel_m_s"`
	WakeVelocityFactor         float64 `json:"wake_velocity_factor"`         // f_w(z) in [1, 2): 1 -> 2 as z/D grows
	SlipstreamContractionRatio float64 `json:"slipstream_contraction_ratio"` // A_slip(z)/A_u = 1/f_w(z) -> 0.5 far wake
	InterferenceKappaInt       float64 `json:"interference_kappa_int"`       // P_ind_coax / P_ind_isolated_pair
	FigureOfMerit              float64 `json:"figure_of_merit"`
	Iterations                 int     `json:"iterations"`
}

// Sanitize validates CoaxialConfig bounds and fills defaults.
func (c CoaxialConfig) Sanitize() (CoaxialConfig, error) {
	var err error
	c.Upper, err = c.Upper.Sanitize("upper")
	if err != nil {
		return c, err
	}
	c.Lower, err = c.Lower.Sanitize("lower")
	if err != nil {
		return c, err
	}
	if !isFinite(c.AxialSpacingRatio) || !isFinite(c.MotorEfficiency) {
		return c, errors.New("ducted: non-finite coaxial spacing or motor efficiency")
	}
	if c.AxialSpacingRatio < 0 {
		return c, fmt.Errorf("ducted: negative AxialSpacingRatio %v", c.AxialSpacingRatio)
	}
	if c.AxialSpacingRatio == 0 {
		c.AxialSpacingRatio = 0.18
	}
	if c.MotorEfficiency < 0 || c.MotorEfficiency > 1.0 {
		return c, fmt.Errorf("ducted: invalid MotorEfficiency %v", c.MotorEfficiency)
	}
	if c.MotorEfficiency == 0 {
		c.MotorEfficiency = 0.88
	}
	return c, nil
}

// EvaluateCoaxialRotor solves the coupled momentum-blade-element interference
// system (Leishman / Coleman vortex-cylinder contraction model) for counter-rotating
// upper and lower rotors at axial freestream speed airspeedMS [m/s].
func EvaluateCoaxialRotor(cfg CoaxialConfig, airspeedMS, rhoKgM3 float64) (CoaxialResult, error) {
	cc, err := cfg.Sanitize()
	if err != nil {
		return CoaxialResult{}, err
	}
	if !isFinite(airspeedMS) || !isFinite(rhoKgM3) {
		return CoaxialResult{}, errors.New("ducted: non-finite airspeed or air density")
	}
	if airspeedMS < 0 {
		return CoaxialResult{}, fmt.Errorf("ducted: airspeedMS must be >= 0, got %v", airspeedMS)
	}
	if rhoKgM3 <= 1e-6 {
		return CoaxialResult{}, fmt.Errorf("ducted: rhoKgM3 must be > 0, got %v", rhoKgM3)
	}

	rU := 0.5 * cc.Upper.DiameterM
	rL := 0.5 * cc.Lower.DiameterM
	areaU := math.Pi * rU * rU * (1.0 - cc.Upper.HubDiameterRatio*cc.Upper.HubDiameterRatio)
	areaL := math.Pi * rL * rL * (1.0 - cc.Lower.HubDiameterRatio*cc.Lower.HubDiameterRatio)

	// Biot-Savart semi-infinite vortex-cylinder wake development at axial distance z:
	// z / R_u = 2 * (z / D_u). As z/D -> 0, f_w -> 1 (A_slip = A_u); as z/D -> inf, f_w -> 2 (A_slip = 0.5*A_u).
	zOverRU := 2.0 * cc.AxialSpacingRatio
	fWake := 1.0 + zOverRU/math.Sqrt(1.0+zOverRU*zOverRU)
	slipRatio := 1.0 / fWake // A_slip(z) / A_u in (0.5, 1.0]

	// Fraction of lower disk immersed in the contracted upper slipstream:
	aSlip := areaU * slipRatio
	overlapFrac := math.Min(1.0, aSlip/areaL)
	outerFrac := math.Max(0.0, 1.0-overlapFrac)

	// Mutual suction of lower rotor on upper disk decays with axial spacing (2 - fWake in (0, 1]):
	fMutualUp := 0.28 * (2.0 - fWake)

	// Couple upper induced velocity viU and lower inner/outer induced velocities (viLIn, viLOut)
	// via damped fixed-point iteration on combined BET-momentum thrust & inflow equations.
	viU := 8.0
	viLIn := 8.0
	viLOut := 8.0

	var tU, tLIn, tLOut float64
	iters := 0
	for iter := 1; iter <= 60; iter++ {
		iters = iter
		vInflowU := airspeedMS + fMutualUp*(overlapFrac*viLIn)
		tU = solveDiskBETThrust(cc.Upper, rhoKgM3, areaU, 1.0, vInflowU, viU)
		nextViU := momentumInducedVel(tU, rhoKgM3, areaU, vInflowU)

		vInflowLIn := airspeedMS + fWake*nextViU
		if overlapFrac > 1e-6 {
			tLIn = solveDiskBETThrust(cc.Lower, rhoKgM3, areaL, overlapFrac, vInflowLIn, viLIn)
			viLInTarget := momentumInducedVel(tLIn, rhoKgM3, areaL*overlapFrac, vInflowLIn)
			viLIn = 0.55*viLIn + 0.45*viLInTarget
		} else {
			tLIn, viLIn = 0, 0
		}

		if outerFrac > 1e-6 {
			tLOut = solveDiskBETThrust(cc.Lower, rhoKgM3, areaL, outerFrac, airspeedMS, viLOut)
			viLOutTarget := momentumInducedVel(tLOut, rhoKgM3, areaL*outerFrac, airspeedMS)
			viLOut = 0.55*viLOut + 0.45*viLOutTarget
		} else {
			tLOut, viLOut = 0, 0
		}

		delta := math.Abs(nextViU - viU)
		viU = 0.55*viU + 0.45*nextViU
		if delta < 1e-9 && iter >= 6 {
			break
		}
	}

	tL := tLIn + tLOut
	totalT := tU + tL

	omegaU := cc.Upper.RPM * 2.0 * math.Pi / 60.0
	omegaL := cc.Lower.RPM * 2.0 * math.Pi / 60.0
	vTipU := omegaU * rU
	vTipL := omegaL * rL

	// Induced + profile shaft powers:
	vInflowUFinal := airspeedMS + fMutualUp*(overlapFrac*viLIn)
	pIndU := cc.Upper.InducedKappa * tU * (vInflowUFinal + viU - airspeedMS)
	if airspeedMS > 0 {
		pIndU = cc.Upper.InducedKappa * tU * (airspeedMS + fMutualUp*overlapFrac*viLIn + viU)
	}
	pProfU := (cc.Upper.Solidity * cc.Upper.Cd0Blade / 8.0) * rhoKgM3 * areaU * vTipU * vTipU * vTipU

	var pIndL float64
	if airspeedMS > 0 {
		pIndL = cc.Lower.InducedKappa * (tLIn*(airspeedMS+fWake*viU+viLIn) + tLOut*(airspeedMS+viLOut))
	} else {
		// In hover, lower inner disk works against accelerated slipstream (fWake*viU + viLIn):
		pIndL = cc.Lower.InducedKappa * (tLIn*(fWake*viU+viLIn) + tLOut*viLOut)
	}
	// Swirl recovery benefit (~5% reduced swirl loss from counter-rotating lower stage):
	pIndCoax := 0.96 * (pIndU + pIndL)
	scaleInd := 1.0
	if pIndU+pIndL > 1e-9 {
		scaleInd = pIndCoax / (pIndU + pIndL)
	}
	pIndU *= scaleInd
	pIndL *= scaleInd

	pProfL := (cc.Lower.Solidity * cc.Lower.Cd0Blade / 8.0) * rhoKgM3 * areaL * vTipL * vTipL * vTipL

	pShaftU := pIndU + pProfU
	pShaftL := pIndL + pProfL
	pShaftTot := pShaftU + pShaftL

	qU := pShaftU / math.Max(omegaU, 1e-6)
	qL := -(pShaftL / math.Max(omegaL, 1e-6)) // Opposite rotation direction

	// Interference factor kappa_int = P_ind_coax / P_ind_isolated_pair carrying identical totalT:
	// Two isolated identical rotors of mean area A_mean each carrying totalT/2 at hover/climb:
	aMean := 0.5 * (areaU + areaL)
	kappaMean := 0.5 * (cc.Upper.InducedKappa + cc.Lower.InducedKappa)
	halfT := 0.5 * totalT
	viIso := momentumInducedVel(halfT, rhoKgM3, aMean, airspeedMS)
	var pIndIsoPair float64
	if airspeedMS > 0 {
		pIndIsoPair = 2.0 * kappaMean * halfT * (airspeedMS + viIso)
	} else {
		pIndIsoPair = 2.0 * kappaMean * halfT * viIso
	}
	kappaInt := 1.0
	if pIndIsoPair > 1e-9 {
		kappaInt = pIndCoax / pIndIsoPair
	}

	// Coaxial Figure of Merit referenced to ideal 2-disk momentum power 2*(T/2)^(3/2)/sqrt(2*rho*A_mean)
	// = T^(3/2)/(2*sqrt(rho*A_mean)) so FM strictly lies in (0, 1].
	fm := 0.0
	if totalT > 0 && pShaftTot > 1e-9 {
		pIdealRef := math.Pow(totalT, 1.5) / math.Sqrt(2.0*rhoKgM3*(areaU+areaL))
		fm = clampScalar(pIdealRef/pShaftTot, 0, 1.0)
	}

	return CoaxialResult{
		UpperThrustN:               tU,
		LowerThrustN:               tL,
		TotalThrustN:               totalT,
		UpperTorqueNm:              qU,
		LowerTorqueNm:              qL,
		NetYawTorqueNm:             qU + qL,
		UpperShaftPowerW:           pShaftU,
		LowerShaftPowerW:           pShaftL,
		TotalShaftPowerW:           pShaftTot,
		TotalElectricalPowerW:      pShaftTot / cc.MotorEfficiency,
		UpperInducedVelMS:          viU,
		LowerInnerInducedVelMS:     viLIn,
		LowerOuterInducedVelMS:     viLOut,
		WakeVelocityFactor:         fWake,
		SlipstreamContractionRatio: slipRatio,
		InterferenceKappaInt:       kappaInt,
		FigureOfMerit:              fm,
		Iterations:                 iters,
	}, nil
}

// SolveTorqueBalancedCoaxial adjusts the lower rotor collective PitchDeg so
// counter-rotating aerodynamic torques cancel (|UpperTorqueNm + LowerTorqueNm| ~ 0).
func SolveTorqueBalancedCoaxial(cfg CoaxialConfig, airspeedMS, rhoKgM3 float64) (CoaxialConfig, CoaxialResult, error) {
	cc, err := cfg.Sanitize()
	if err != nil {
		return cfg, CoaxialResult{}, err
	}

	evalPitch := func(pitchDeg float64) (CoaxialResult, error) {
		trial := cc
		trial.Lower.PitchDeg = pitchDeg
		return EvaluateCoaxialRotor(trial, airspeedMS, rhoKgM3)
	}

	lo, hi := 1.0, 50.0
	rLo, err := evalPitch(lo)
	if err != nil {
		return cfg, CoaxialResult{}, err
	}
	rHi, err := evalPitch(hi)
	if err != nil {
		return cfg, CoaxialResult{}, err
	}
	// NetYawTorqueNm = qU + qL; increasing lower pitch increases |qL| (more negative),
	// driving NetYawTorqueNm monotonically downward from >0 at lo to <0 at hi.
	if rLo.NetYawTorqueNm < 0 || rHi.NetYawTorqueNm > 0 {
		return cfg, CoaxialResult{}, fmt.Errorf("ducted: unable to bracket coaxial torque balance in [%.1f, %.1f] deg (netQ=[%.3f, %.3f] Nm)",
			lo, hi, rLo.NetYawTorqueNm, rHi.NetYawTorqueNm)
	}

	var bestRes CoaxialResult
	bestPitch := cc.Lower.PitchDeg
	for iter := 0; iter < 46; iter++ {
		mid := 0.5 * (lo + hi)
		rm, err := evalPitch(mid)
		if err != nil {
			return cfg, CoaxialResult{}, err
		}
		bestPitch = mid
		bestRes = rm
		if math.Abs(rm.NetYawTorqueNm) < 1e-7 {
			break
		}
		if rm.NetYawTorqueNm > 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	balanced := cc
	balanced.Lower.PitchDeg = bestPitch
	return balanced, bestRes, nil
}

// solveDiskBETThrust computes blade-element thrust over areaFrac * diskArea at
// representative 75% blade station (r = 0.75 R) given local axial inflow vInflow + vi.
func solveDiskBETThrust(spec RotorDiskSpec, rho, diskArea, areaFrac, vInflow, vi float64) float64 {
	rTip := 0.5 * spec.DiameterM
	omega := spec.RPM * 2.0 * math.Pi / 60.0
	vTip := omega * rTip
	if vTip <= 1e-3 || areaFrac <= 0 {
		return 0
	}
	vAx := math.Max(0, vInflow+vi)
	vTan := 0.75 * vTip
	phi := math.Atan2(vAx, vTan)
	theta75 := spec.PitchDeg * (math.Pi / 180.0)
	alpha := theta75 - phi
	if alpha <= 0 {
		return 0
	}
	cl := spec.ClAlphaPerRad * alpha
	if cl > 1.35 {
		cl = 1.35
	}
	// Integrated blade-element thrust: C_T = (1/6) * sigma * Cl_75 -> T = C_T * rho * (areaFrac * A) * V_tip^2.
	ct := (spec.Solidity * cl) / 6.0
	return ct * rho * (diskArea * areaFrac) * vTip * vTip
}

// momentumInducedVel solves T = 2 * rho * A_sub * (vInflow + vi) * vi for vi >= 0.
func momentumInducedVel(thrustN, rho, subArea, vInflow float64) float64 {
	if thrustN <= 0 || rho <= 1e-9 || subArea <= 1e-9 {
		return 0
	}
	vh2 := thrustN / (2.0 * rho * subArea)
	halfV := 0.5 * math.Max(0, vInflow)
	return math.Max(0, -halfV+math.Sqrt(halfV*halfV+vh2))
}
