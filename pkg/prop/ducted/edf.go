// Package ducted implements parametric electric ducted fan (EDF) / shrouded
// propeller momentum-actuator-disk aerodynamics (static thrust augmentation,
// bellmouth lip suction, tip-clearance leakage, and high-advance-ratio shroud
// drag crossover) and coaxial counter-rotating rotor slipstream interference
// and yaw-torque cancellation solvers.
package ducted

import (
	"errors"
	"fmt"
	"math"
)

// ShroudGeometry parameterizes an electric ducted fan (EDF) or shrouded propeller.
type ShroudGeometry struct {
	RotorDiameterM      float64 `json:"rotor_diameter_m"`       // Rotor outer diameter D [m] (> 0)
	HubDiameterRatio    float64 `json:"hub_diameter_ratio"`     // d_hub / D in [0, 0.65]
	InletLipRadiusRatio float64 `json:"inlet_lip_radius_ratio"` // Bellmouth lip radius r_lip / D in [0, 0.25]
	DiffuserAreaRatio   float64 `json:"diffuser_area_ratio"`    // Exit-to-disk area ratio A_exit / A_disk in [0.60, 1.50]
	ChordToDiameter     float64 `json:"chord_to_diameter"`      // Shroud axial chord L / D in [0.10, 2.50]
	TipClearanceRatio   float64 `json:"tip_clearance_ratio"`    // Radial blade-tip gap delta_tip / R in [0, 0.15]
	ShroudCd0           float64 `json:"shroud_cd0"`             // Shroud skin-friction/profile drag coeff (default 0.008)
	NumBlades           int     `json:"num_blades"`             // Blade count (default 5)
	Solidity            float64 `json:"solidity"`               // Rotor blade solidity sigma (default 0.18)
	BladeCd0            float64 `json:"blade_cd0"`              // Mean rotor airfoil Cd0 (default 0.014)
	MotorEfficiency     float64 `json:"motor_efficiency"`       // Motor * ESC efficiency in (0, 1] (default 0.88)
}

// DuctedOperatingPoint defines ambient flight and shaft power inputs for an EDF.
type DuctedOperatingPoint struct {
	AirspeedMS  float64 `json:"airspeed_m_s"`
	RhoKgM3     float64 `json:"rho_kg_m3"`
	RPM         float64 `json:"rpm"`
	ShaftPowerW float64 `json:"shaft_power_w"`
}

// DuctedFanResult summarizes shrouded vs open-rotor thrust, lip suction, tip loss,
// shroud profile drag, power partition, and efficiency metrics.
type DuctedFanResult struct {
	NetThrustN              float64 `json:"net_thrust_n"`
	GrossThrustN            float64 `json:"gross_thrust_n"`
	RotorThrustN            float64 `json:"rotor_thrust_n"`
	LipSuctionThrustN       float64 `json:"lip_suction_thrust_n"`
	ShroudProfileDragN      float64 `json:"shroud_profile_drag_n"`
	OpenRotorRefThrustN     float64 `json:"open_rotor_ref_thrust_n"`
	NetThrustAugmentation   float64 `json:"net_thrust_augmentation"`
	GrossThrustAugmentation float64 `json:"gross_thrust_augmentation"`
	WakeExpansionSigmaD     float64 `json:"wake_expansion_sigma_d"`
	TipLeakageSealFactor    float64 `json:"tip_leakage_seal_factor"`
	LipSuctionEfficiency    float64 `json:"lip_suction_efficiency"`
	DiskAreaM2              float64 `json:"disk_area_m2"`
	ExitAreaM2              float64 `json:"exit_area_m2"`
	MassFlowKgS             float64 `json:"mass_flow_kg_s"`
	DiskVelocityMS          float64 `json:"disk_velocity_m_s"`
	JetExitVelocityMS       float64 `json:"jet_exit_velocity_m_s"`
	InducedPowerW           float64 `json:"induced_power_w"`
	BladeProfilePowerW      float64 `json:"blade_profile_power_w"`
	ShaftPowerW             float64 `json:"shaft_power_w"`
	ElectricalPowerW        float64 `json:"electrical_power_w"`
	AdvanceRatioJ           float64 `json:"advance_ratio_j"`
	PropulsiveEfficiency    float64 `json:"propulsive_efficiency"`
	FigureOfMerit           float64 `json:"figure_of_merit"`
}

// Sanitize validates physical bounds and fills engineering defaults on ShroudGeometry.
func (g ShroudGeometry) Sanitize() (ShroudGeometry, error) {
	for _, v := range []float64{
		g.RotorDiameterM, g.HubDiameterRatio, g.InletLipRadiusRatio,
		g.DiffuserAreaRatio, g.ChordToDiameter, g.TipClearanceRatio,
		g.ShroudCd0, g.Solidity, g.BladeCd0, g.MotorEfficiency,
	} {
		if !isFinite(v) {
			return g, errors.New("ducted: non-finite ShroudGeometry parameter")
		}
	}
	if g.RotorDiameterM <= 0.01 {
		return g, fmt.Errorf("ducted: RotorDiameterM must be > 0.01 m, got %v", g.RotorDiameterM)
	}
	if g.HubDiameterRatio < 0 || g.HubDiameterRatio > 0.65 {
		return g, fmt.Errorf("ducted: HubDiameterRatio must be in [0, 0.65], got %v", g.HubDiameterRatio)
	}
	if g.InletLipRadiusRatio < 0 || g.InletLipRadiusRatio > 0.30 {
		return g, fmt.Errorf("ducted: InletLipRadiusRatio must be in [0, 0.30], got %v", g.InletLipRadiusRatio)
	}
	if g.DiffuserAreaRatio == 0 {
		g.DiffuserAreaRatio = 1.0
	}
	if g.DiffuserAreaRatio < 0.60 || g.DiffuserAreaRatio > 1.50 {
		return g, fmt.Errorf("ducted: DiffuserAreaRatio must be in [0.60, 1.50], got %v", g.DiffuserAreaRatio)
	}
	if g.ChordToDiameter == 0 {
		g.ChordToDiameter = 0.55
	}
	if g.ChordToDiameter < 0.08 || g.ChordToDiameter > 2.50 {
		return g, fmt.Errorf("ducted: ChordToDiameter must be in [0.08, 2.50], got %v", g.ChordToDiameter)
	}
	if g.TipClearanceRatio < 0 || g.TipClearanceRatio > 0.15 {
		return g, fmt.Errorf("ducted: TipClearanceRatio must be in [0, 0.15], got %v", g.TipClearanceRatio)
	}
	if g.ShroudCd0 < 0 {
		return g, fmt.Errorf("ducted: negative ShroudCd0 %v", g.ShroudCd0)
	}
	if g.ShroudCd0 == 0 {
		g.ShroudCd0 = 0.0085
	}
	if g.NumBlades < 0 {
		return g, fmt.Errorf("ducted: negative NumBlades %d", g.NumBlades)
	}
	if g.NumBlades == 0 {
		g.NumBlades = 5
	}
	if g.Solidity < 0 || g.Solidity > 0.70 {
		return g, fmt.Errorf("ducted: Solidity must be in (0, 0.70], got %v", g.Solidity)
	}
	if g.Solidity == 0 {
		g.Solidity = 0.18
	}
	if g.BladeCd0 < 0 {
		return g, fmt.Errorf("ducted: negative BladeCd0 %v", g.BladeCd0)
	}
	if g.BladeCd0 == 0 {
		g.BladeCd0 = 0.014
	}
	if g.MotorEfficiency < 0 || g.MotorEfficiency > 1.0 {
		return g, fmt.Errorf("ducted: MotorEfficiency must be in (0, 1], got %v", g.MotorEfficiency)
	}
	if g.MotorEfficiency == 0 {
		g.MotorEfficiency = 0.88
	}
	return g, nil
}

// EvaluateDuctedFan solves the 1D shrouded actuator-disk momentum and blade-profile
// power balance, decomposing gross thrust into rotor pressure-jump thrust and
// bellmouth lip suction thrust while accounting for tip-clearance leakage and
// high-speed external/internal shroud profile drag.
func EvaluateDuctedFan(geom ShroudGeometry, op DuctedOperatingPoint) (DuctedFanResult, error) {
	sg, err := geom.Sanitize()
	if err != nil {
		return DuctedFanResult{}, err
	}
	if !isFinite(op.AirspeedMS) || !isFinite(op.RhoKgM3) || !isFinite(op.RPM) || !isFinite(op.ShaftPowerW) {
		return DuctedFanResult{}, errors.New("ducted: non-finite operating point")
	}
	if op.AirspeedMS < 0 {
		return DuctedFanResult{}, fmt.Errorf("ducted: AirspeedMS must be >= 0, got %v", op.AirspeedMS)
	}
	if op.RhoKgM3 <= 1e-6 {
		return DuctedFanResult{}, fmt.Errorf("ducted: RhoKgM3 must be > 0, got %v", op.RhoKgM3)
	}
	if op.RPM <= 1.0 {
		return DuctedFanResult{}, fmt.Errorf("ducted: RPM must be > 1, got %v", op.RPM)
	}
	if op.ShaftPowerW <= 0 {
		return DuctedFanResult{}, fmt.Errorf("ducted: ShaftPowerW must be > 0, got %v", op.ShaftPowerW)
	}

	rTip := 0.5 * sg.RotorDiameterM
	fullDisk := math.Pi * rTip * rTip
	diskArea := fullDisk * (1.0 - sg.HubDiameterRatio*sg.HubDiameterRatio)
	exitArea := sg.DiffuserAreaRatio * diskArea

	nRev := op.RPM / 60.0
	vTip := math.Pi * sg.RotorDiameterM * nRev
	advJ := op.AirspeedMS / math.Max(nRev*sg.RotorDiameterM, 1e-9)

	// Blade profile drag power across disk:
	muAxial := op.AirspeedMS / math.Max(vTip, 1.0)
	pBladeProfile := (sg.Solidity * sg.BladeCd0 / 8.0) * op.RhoKgM3 * diskArea * vTip * vTip * vTip * (1.0 + 2.5*muAxial*muAxial)
	if pBladeProfile > 0.72*op.ShaftPowerW {
		pBladeProfile = 0.72 * op.ShaftPowerW
	}
	pAvailRotor := math.Max(0, op.ShaftPowerW-pBladeProfile)

	// Effective wake expansion factor sigma_d (Kuchemann-Weber / McCormick):
	//   - Unshrouded open rotor has sigma_open = 0.5 (far-wake area = 0.5 * A_disk).
	//   - Ideal sealed shroud prevents wake vena-contracta contraction -> sigma_ideal = A_exit / A_disk.
	//   - Tip gap leakage (delta_tip / R) relaxes sigma_d exponentially toward 0.5.
	//   - Sharp inlet lips (small r_lip / D) lose leading-edge suction via inlet separation.
	//   - Over-aggressive diffuser angles (high (A_exit/A_disk - 1) / (L/D)) stall smoothly.
	fSeal := math.Exp(-14.0 * sg.TipClearanceRatio)
	etaLip := 1.0 - 0.35*math.Exp(-28.0*sg.InletLipRadiusRatio)

	maxSafeExpansion := 1.0 + 0.42*math.Tanh(1.6*sg.ChordToDiameter)
	effDiffuser := sg.DiffuserAreaRatio
	if effDiffuser > maxSafeExpansion {
		// Boundary-layer separation caps effective wake expansion beyond safe diffuser angle.
		excess := effDiffuser - maxSafeExpansion
		effDiffuser = maxSafeExpansion - 0.25*excess
	}

	sigmaD := 0.5 + fSeal*etaLip*(effDiffuser-0.5)
	if sigmaD < 0.42 {
		sigmaD = 0.42
	}

	// Internal duct wall friction & swirl non-ideal induced loss factor kappa_duct >= 1.04:
	kappaDuct := 1.06 + 0.03*sg.ChordToDiameter + 0.35*sg.TipClearanceRatio
	pIdealJet := pAvailRotor / kappaDuct

	// Solve exact 1D momentum + kinetic-energy balance for far-wake velocity increment dv >= 0:
	//   V_e    = V_0 + dv
	//   V_disk = V_0 + sigma_d * dv
	//   m_dot  = rho * A_disk * V_disk
	//   P_ideal = 0.5 * m_dot * (V_e^2 - V_0^2)
	//           = rho * A_disk * (V_0 + sigma_d * dv) * (V_0 + 0.5 * dv) * dv
	dv := solveJetVelocityIncrement(op.RhoKgM3, diskArea, op.AirspeedMS, sigmaD, pIdealJet)
	vDisk := op.AirspeedMS + sigmaD*dv
	vExit := op.AirspeedMS + dv
	mDot := op.RhoKgM3 * diskArea * vDisk

	grossThrust := mDot * dv
	rotorThrust := op.RhoKgM3 * diskArea * (op.AirspeedMS + 0.5*dv) * dv
	lipThrust := grossThrust - rotorThrust

	// Reference unshrouded open rotor (sigma_open = 0.5, zero shroud drag, Prandtl tip loss kappa = 1.12):
	pIdealOpen := pAvailRotor / 1.12
	dvOpen := solveJetVelocityIncrement(op.RhoKgM3, diskArea, op.AirspeedMS, 0.5, pIdealOpen)
	openRefThrust := op.RhoKgM3 * diskArea * (op.AirspeedMS + 0.5*dvOpen) * dvOpen

	// Shroud external + internal wetted-area profile & form drag in forward flight:
	// S_wet_shroud = 2 * pi * D * L (inner + outer cowl surfaces), form factor (1 + 1.5 * r_lip/L).
	shroudChordM := sg.ChordToDiameter * sg.RotorDiameterM
	sWetShroud := 2.0 * math.Pi * sg.RotorDiameterM * shroudChordM
	lipThicknessRatio := sg.InletLipRadiusRatio / math.Max(sg.ChordToDiameter, 0.08)
	formFactor := 1.0 + 1.4*lipThicknessRatio + 0.45*math.Abs(sg.DiffuserAreaRatio-1.0)
	q0 := 0.5 * op.RhoKgM3 * op.AirspeedMS * op.AirspeedMS
	shroudDrag := q0 * sWetShroud * sg.ShroudCd0 * formFactor

	netThrust := grossThrust - shroudDrag

	grossAug := 1.0
	netAug := 1.0
	if openRefThrust > 1e-9 {
		grossAug = grossThrust / openRefThrust
		netAug = netThrust / openRefThrust
	}

	etaProp := 0.0
	if op.AirspeedMS > 0 && op.ShaftPowerW > 1e-9 && netThrust > 0 {
		etaProp = clampScalar((netThrust*op.AirspeedMS)/op.ShaftPowerW, 0, 1.0)
	}

	// Hover-equivalent Figure of Merit referenced to ideal open single-disk power T_gross^(3/2)/sqrt(2*rho*A_d):
	// Note that a shrouded rotor with sigma_d > 0.5 can exceed open-disk FM=1 if unnormalized by 2*sigma_d,
	// so normalize against the shrouded ideal power T_gross^(3/2)/sqrt(4*sigma_d*rho*A_d) to keep FM in [0, 1].
	fm := 0.0
	if grossThrust > 0 && op.ShaftPowerW > 1e-9 {
		pIdealHoverShroud := math.Pow(grossThrust, 1.5) / math.Sqrt(4.0*sigmaD*op.RhoKgM3*diskArea)
		fm = clampScalar(pIdealHoverShroud/op.ShaftPowerW, 0, 1.0)
	}

	return DuctedFanResult{
		NetThrustN:              netThrust,
		GrossThrustN:            grossThrust,
		RotorThrustN:            rotorThrust,
		LipSuctionThrustN:       lipThrust,
		ShroudProfileDragN:      shroudDrag,
		OpenRotorRefThrustN:     openRefThrust,
		NetThrustAugmentation:   netAug,
		GrossThrustAugmentation: grossAug,
		WakeExpansionSigmaD:     sigmaD,
		TipLeakageSealFactor:    fSeal,
		LipSuctionEfficiency:    etaLip,
		DiskAreaM2:              diskArea,
		ExitAreaM2:              exitArea,
		MassFlowKgS:             mDot,
		DiskVelocityMS:          vDisk,
		JetExitVelocityMS:       vExit,
		InducedPowerW:           pAvailRotor,
		BladeProfilePowerW:      pBladeProfile,
		ShaftPowerW:             op.ShaftPowerW,
		ElectricalPowerW:        op.ShaftPowerW / sg.MotorEfficiency,
		AdvanceRatioJ:           advJ,
		PropulsiveEfficiency:    etaProp,
		FigureOfMerit:           fm,
	}, nil
}

// FindCruiseDragCrossoverSpeed locates the forward flight speed V_crossover [m/s]
// and advance ratio J_crossover where shroud profile drag overtakes duct thrust
// augmentation (NetThrustN == OpenRotorRefThrustN).
func FindCruiseDragCrossoverSpeed(
	geom ShroudGeometry,
	rhoKgM3, rpm, shaftPowerW, maxSpeedMS float64,
) (crossoverSpeedMS, crossoverAdvanceRatioJ float64, err error) {
	if !isFinite(maxSpeedMS) || maxSpeedMS <= 1.0 {
		maxSpeedMS = 180.0
	}
	res0, err := EvaluateDuctedFan(geom, DuctedOperatingPoint{
		AirspeedMS:  0,
		RhoKgM3:     rhoKgM3,
		RPM:         rpm,
		ShaftPowerW: shaftPowerW,
	})
	if err != nil {
		return 0, 0, err
	}
	diff0 := res0.NetThrustN - res0.OpenRotorRefThrustN
	if diff0 <= 0 {
		return 0, 0, nil
	}

	// Bracket crossover in (0, maxSpeedMS].
	lo, hi := 0.0, maxSpeedMS
	resHi, err := EvaluateDuctedFan(geom, DuctedOperatingPoint{
		AirspeedMS:  hi,
		RhoKgM3:     rhoKgM3,
		RPM:         rpm,
		ShaftPowerW: shaftPowerW,
	})
	if err != nil {
		return 0, 0, err
	}
	if resHi.NetThrustN-resHi.OpenRotorRefThrustN > 0 {
		return 0, 0, fmt.Errorf("ducted: no drag crossover below %v m/s", maxSpeedMS)
	}

	for iter := 0; iter < 48; iter++ {
		mid := 0.5 * (lo + hi)
		rm, err := EvaluateDuctedFan(geom, DuctedOperatingPoint{
			AirspeedMS:  mid,
			RhoKgM3:     rhoKgM3,
			RPM:         rpm,
			ShaftPowerW: shaftPowerW,
		})
		if err != nil {
			return 0, 0, err
		}
		if rm.NetThrustN >= rm.OpenRotorRefThrustN {
			lo = mid
		} else {
			hi = mid
		}
	}
	vCross := 0.5 * (lo + hi)
	nRev := rpm / 60.0
	jCross := vCross / math.Max(nRev*geom.RotorDiameterM, 1e-9)
	return vCross, jCross, nil
}

// solveJetVelocityIncrement solves f(dv) = rho * A * (V0 + sigma*dv) * (V0 + 0.5*dv) * dv - P = 0
// for dv >= 0 via exact closed-form at V0=0 and monotone Newton-bisection for V0 > 0.
func solveJetVelocityIncrement(rho, area, v0, sigma, power float64) float64 {
	if power <= 1e-12 || rho <= 0 || area <= 0 || sigma <= 0 {
		return 0
	}
	if v0 <= 1e-9 {
		return math.Cbrt((2.0 * power) / (rho * area * sigma))
	}
	k := power / (rho * area)
	hi := math.Cbrt((2.0*k)/sigma) + k/math.Max(v0*v0, 1e-6)
	if hi > 2000 {
		hi = 2000
	}
	// Expand upper bracket if needed.
	for iter := 0; iter < 16 && (v0+sigma*hi)*(v0+0.5*hi)*hi < k; iter++ {
		hi *= 2.0
	}
	lo := 0.0
	dv := 0.5 * hi
	for iter := 0; iter < 40; iter++ {
		a := v0 + sigma*dv
		b := v0 + 0.5*dv
		f := a*b*dv - k
		if math.Abs(f) <= 1e-11*math.Max(1.0, k) {
			break
		}
		if f > 0 {
			hi = dv
		} else {
			lo = dv
		}
		df := sigma*b*dv + 0.5*a*dv + a*b
		next := dv - f/math.Max(df, 1e-12)
		if next <= lo || next >= hi {
			next = 0.5 * (lo + hi)
		}
		dv = next
	}
	return dv
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

//syubil:no_nan
func clampScalar(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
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
