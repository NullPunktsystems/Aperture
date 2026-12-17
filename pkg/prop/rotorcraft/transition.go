package rotorcraft

import (
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

// HybridArchitecture identifies the hybrid eVTOL propulsion topology.
type HybridArchitecture string

const (
	// ArchTiltRotor tilts its rotor nacelles from theta_tilt = 90 deg (vertical hover)
	// to theta_tilt = 0 deg (forward wing-borne cruise).
	ArchTiltRotor HybridArchitecture = "tilt_rotor"
	// ArchLiftPlusCruise pairs dedicated vertical lift rotors (90 deg) with a forward
	// cruise propulsor (0 deg), parameterized by effective thrust vector angle theta_tilt = atan2(T_lift, T_cruise).
	ArchLiftPlusCruise HybridArchitecture = "lift_plus_cruise"
)

// WingPolarFunc optionally supplies custom nonlinear wing+airframe (CL, CD, Cm) at (alphaRad, elevatorRad).
type WingPolarFunc func(alphaRad, elevatorRad float64) (cl, cd, cm float64)

// WingAeroModel defines the fixed-wing aerodynamic characteristics of a hybrid eVTOL.
type WingAeroModel struct {
	WingAreaM2     float64       `json:"wing_area_m2"`
	WingspanM      float64       `json:"wingspan_m"`
	MACM           float64       `json:"mac_m"`
	CL0            float64       `json:"cl0"`
	CLAlpha        float64       `json:"cl_alpha"`
	CD0            float64       `json:"cd0"`
	OswaldE        float64       `json:"oswald_e"`
	AlphaStallRad  float64       `json:"alpha_stall_rad"`
	Cm0            float64       `json:"cm0"`
	CmAlpha        float64       `json:"cm_alpha"`
	CmDe           float64       `json:"cm_de"`
	CLDe           float64       `json:"cl_de"`
	MaxElevatorRad float64       `json:"max_elevator_rad"`
	Polar          WingPolarFunc `json:"-"`
}

// Sanitize validates and populates defaults on WingAeroModel.
func (w WingAeroModel) Sanitize() (WingAeroModel, error) {
	if !isFinite(w.WingAreaM2) || w.WingAreaM2 <= 0.05 {
		return w, errors.New("rotorcraft: WingAreaM2 must be > 0.05 m^2")
	}
	if !isFinite(w.WingspanM) || w.WingspanM <= 0.2 {
		w.WingspanM = math.Sqrt(8.0 * w.WingAreaM2)
	}
	if !isFinite(w.MACM) || w.MACM <= 0.05 {
		w.MACM = w.WingAreaM2 / w.WingspanM
	}
	ar := (w.WingspanM * w.WingspanM) / w.WingAreaM2
	if !isFinite(w.CLAlpha) || w.CLAlpha <= 0.5 {
		w.CLAlpha = (2.0 * math.Pi * ar) / (2.0 + math.Sqrt(4.0+ar*ar))
	}
	if !isFinite(w.CL0) {
		w.CL0 = 0.20
	}
	if !isFinite(w.CD0) || w.CD0 <= 1e-4 {
		w.CD0 = 0.026
	}
	if !isFinite(w.OswaldE) || w.OswaldE < 0.3 || w.OswaldE > 1.0 {
		w.OswaldE = 0.80
	}
	if !isFinite(w.AlphaStallRad) || w.AlphaStallRad <= 0.08 {
		w.AlphaStallRad = 15.0 * math.Pi / 180.0
	}
	if !isFinite(w.Cm0) {
		w.Cm0 = -0.02
	}
	if !isFinite(w.CmAlpha) || math.Abs(w.CmAlpha) < 1e-4 {
		w.CmAlpha = -0.65
	}
	if !isFinite(w.CmDe) || math.Abs(w.CmDe) < 1e-3 {
		w.CmDe = -1.20
	}
	if !isFinite(w.CLDe) {
		w.CLDe = 0.32
	}
	if !isFinite(w.MaxElevatorRad) || w.MaxElevatorRad <= 0.05 {
		w.MaxElevatorRad = 25.0 * math.Pi / 180.0
	}
	return w, nil
}

// Eval evaluates wing+airframe (CL, CD, Cm) with smooth post-stall Viterna/Kirchhoff rollover.
func (w WingAeroModel) Eval(alphaRad, deRad float64) (cl, cd, cm float64) {
	if w.Polar != nil {
		cl, cd, cm = w.Polar(alphaRad, deRad)
		return cl, math.Max(cd, 1e-4), cm
	}
	ar := (w.WingspanM * w.WingspanM) / math.Max(w.WingAreaM2, 0.05)
	kInd := 1.0 / (math.Pi * ar * w.OswaldE)
	aS := w.AlphaStallRad

	if math.Abs(alphaRad) <= aS {
		cl = w.CL0 + w.CLAlpha*alphaRad + w.CLDe*deRad
		cd = w.CD0 + kInd*cl*cl + 0.015*deRad*deRad
		cm = w.Cm0 + w.CmAlpha*alphaRad + w.CmDe*deRad
		return cl, math.Max(cd, 1e-4), cm
	}

	// Post-stall Kirchhoff/flat-plate lift dropoff and high-alpha drag surge:
	aOnset := math.Copysign(aS, alphaRad)
	clOnset := w.CL0 + w.CLAlpha*aOnset + w.CLDe*deRad
	cdOnset := w.CD0 + kInd*clOnset*clOnset + 0.015*deRad*deRad
	excess := math.Abs(alphaRad) - aS
	fSep := math.Exp(-excess / 0.14)
	kirch := 0.25 * (1.0 + math.Sqrt(fSep)) * (1.0 + math.Sqrt(fSep))
	cl = clOnset * kirch * math.Cos(math.Min(excess, 0.5*math.Pi))
	cdMax := 1.11 + 0.018*ar
	sA := math.Sin(math.Min(math.Abs(alphaRad), 0.5*math.Pi))
	cd = math.Max(cdOnset, w.CD0+cdMax*sA*sA)
	cm = w.Cm0 + w.CmAlpha*alphaRad + w.CmDe*deRad - math.Copysign(0.35*math.Sin(math.Min(excess, 0.5*math.Pi)), alphaRad)
	return cl, math.Max(cd, 1e-4), cm
}

// TransitionSpec configures a Tilt-Rotor or Lift+Cruise hybrid eVTOL transition corridor analysis.
type TransitionSpec struct {
	Architecture      HybridArchitecture `json:"architecture"`
	GrossMassKg       float64            `json:"gross_mass_kg"`
	AltM              float64            `json:"alt_m"`
	Wing              WingAeroModel      `json:"wing"`
	LiftRotor         RotorConfig        `json:"lift_rotor"`
	MaxTotalThrustN   float64            `json:"max_total_thrust_n"`  // Max combined rotor thrust (or max lift-rotor thrust for Lift+Cruise)
	MaxCruiseThrustN  float64            `json:"max_cruise_thrust_n"` // Lift+Cruise forward propulsor max thrust
	CruisePropEff     float64            `json:"cruise_prop_eff"`     // Lift+Cruise forward propulsor efficiency (default 0.80)
	MaxShaftPowerW    float64            `json:"max_shaft_power_w"`   // Optional total shaft power ceiling (<=0 disables)
	RotorPitchArmM    float64            `json:"rotor_pitch_arm_m"`   // Fore/aft differential thrust moment arm [m]
	MaxDiffThrustFrac float64            `json:"max_diff_thrust_frac"`
	RotorHubXM        float64            `json:"rotor_hub_x_m"` // Hub offset ahead of CG (+forward in Body FRD) [m]
	RotorHubZM        float64            `json:"rotor_hub_z_m"` // Hub offset below CG (+down in Body FRD) [m]
	AirspeedsMS       []float64          `json:"airspeeds_m_s"`
	VCruiseMS         float64            `json:"v_cruise_m_s"`
	TiltStepDeg       float64            `json:"tilt_step_deg"`
}

// Sanitize validates and populates defaults on TransitionSpec.
func (s TransitionSpec) Sanitize() (TransitionSpec, error) {
	if s.Architecture == "" {
		s.Architecture = ArchTiltRotor
	}
	if s.Architecture != ArchTiltRotor && s.Architecture != ArchLiftPlusCruise {
		return s, errors.New("rotorcraft: unsupported HybridArchitecture")
	}
	if !isFinite(s.GrossMassKg) || s.GrossMassKg <= 0 {
		return s, errors.New("rotorcraft: GrossMassKg must be > 0")
	}
	if !isFinite(s.AltM) {
		return s, errors.New("rotorcraft: non-finite AltM")
	}
	var err error
	s.Wing, err = s.Wing.Sanitize()
	if err != nil {
		return s, err
	}
	s.LiftRotor, err = s.LiftRotor.Sanitize()
	if err != nil {
		return s, err
	}
	weightN := s.GrossMassKg * g0
	if !isFinite(s.MaxTotalThrustN) || s.MaxTotalThrustN <= 0 {
		s.MaxTotalThrustN = 1.45 * weightN
	}
	if s.Architecture == ArchLiftPlusCruise && (!isFinite(s.MaxCruiseThrustN) || s.MaxCruiseThrustN <= 0) {
		s.MaxCruiseThrustN = 0.45 * weightN
	}
	if !isFinite(s.CruisePropEff) || s.CruisePropEff <= 0.1 || s.CruisePropEff > 0.98 {
		s.CruisePropEff = 0.80
	}
	if !isFinite(s.RotorPitchArmM) || s.RotorPitchArmM <= 0.05 {
		s.RotorPitchArmM = 1.50
	}
	if !isFinite(s.MaxDiffThrustFrac) || s.MaxDiffThrustFrac <= 0 || s.MaxDiffThrustFrac > 0.8 {
		s.MaxDiffThrustFrac = 0.35
	}
	if !isFinite(s.RotorHubXM) {
		s.RotorHubXM = 0
	}
	if !isFinite(s.RotorHubZM) {
		s.RotorHubZM = 0
	}
	if !isFinite(s.TiltStepDeg) || s.TiltStepDeg < 0.25 || s.TiltStepDeg > 10.0 {
		s.TiltStepDeg = 1.0
	}
	if len(s.AirspeedsMS) == 0 {
		vCruise := s.VCruiseMS
		if !isFinite(vCruise) || vCruise <= 5.0 {
			atmoSt := atmo.DefaultISA().Sample(s.AltM)
			clMax, _, _ := s.Wing.Eval(s.Wing.AlphaStallRad, 0)
			vStall := math.Sqrt((2.0 * weightN) / math.Max(atmoSt.Rho*s.Wing.WingAreaM2*math.Max(clMax, 0.5), 1e-3))
			vCruise = 1.65 * vStall
		}
		s.VCruiseMS = vCruise
		const nPts = 13
		s.AirspeedsMS = make([]float64, nPts)
		for i := 0; i < nPts; i++ {
			s.AirspeedsMS[i] = vCruise * float64(i) / float64(nPts-1)
		}
	} else {
		for _, v := range s.AirspeedsMS {
			if !isFinite(v) || v < 0 {
				return s, errors.New("rotorcraft: AirspeedsMS must be finite and >= 0")
			}
			if v > s.VCruiseMS {
				s.VCruiseMS = v
			}
		}
	}
	return s, nil
}

// TransitionTrimPoint represents a solved longitudinal force & pitching-moment equilibrium
// at one (AirspeedMS, TiltDeg) state, annotated with corridor boundaries.
type TransitionTrimPoint struct {
	AirspeedMS            float64 `json:"airspeed_m_s"`
	Feasible              bool    `json:"feasible"`
	TiltDeg               float64 `json:"tilt_deg"` // 90 = vertical hover, 0 = forward wing-borne
	TiltRad               float64 `json:"tilt_rad"`
	AlphaDeg              float64 `json:"alpha_deg"`
	AlphaRad              float64 `json:"alpha_rad"`
	TotalThrustN          float64 `json:"total_thrust_n"`
	LiftRotorThrustN      float64 `json:"lift_rotor_thrust_n"`
	CruiseThrustN         float64 `json:"cruise_thrust_n"`
	WingLiftN             float64 `json:"wing_lift_n"`
	RotorVertForceN       float64 `json:"rotor_vert_force_n"`
	WingLiftShare         float64 `json:"wing_lift_share"`
	DragN                 float64 `json:"drag_n"`
	ElevatorDeg           float64 `json:"elevator_deg"`
	DiffPitchThrustN      float64 `json:"diff_pitch_thrust_n"`
	VertForceResidualN    float64 `json:"vert_force_residual_n"`
	HorizForceResidualN   float64 `json:"horiz_force_residual_n"`
	PitchMomentResidualNm float64 `json:"pitch_moment_residual_nm"`
	ShaftPowerW           float64 `json:"shaft_power_w"`
	ElecPowerW            float64 `json:"elec_power_w"`

	// Corridor limits at this AirspeedMS across theta_tilt in [0..90 deg]:
	CorridorMinTiltDeg   float64 `json:"corridor_min_tilt_deg"`
	CorridorMaxTiltDeg   float64 `json:"corridor_max_tilt_deg"`
	CorridorWidthDeg     float64 `json:"corridor_width_deg"`
	StallLimited         bool    `json:"stall_limited"`
	ThrustSaturated      bool    `json:"thrust_saturated"`
	PitchTrimSaturated   bool    `json:"pitch_trim_saturated"`
	StallBoundaryHit     bool    `json:"stall_boundary_hit"`
	ThrustSaturationHit  bool    `json:"thrust_saturation_hit"`
	StallMarginDeg       float64 `json:"stall_margin_deg"`
	ThrustMarginFrac     float64 `json:"thrust_margin_frac"`
}

// TransitionCorridorResult bundles the minimum-power transition schedule and corridor envelope
// across V in [0, V_cruise].
type TransitionCorridorResult struct {
	Architecture          HybridArchitecture    `json:"architecture"`
	StallSpeedWingBorneMS float64               `json:"stall_speed_wing_borne_m_s"`
	FullConversionSpeedMS float64               `json:"full_conversion_speed_m_s"`
	HoverPowerW           float64               `json:"hover_power_w"`
	PeakTransitionPowerW  float64               `json:"peak_transition_power_w"`
	CruisePowerW          float64               `json:"cruise_power_w"`
	AllPointsFeasible     bool                  `json:"all_points_feasible"`
	Schedule              []TransitionTrimPoint `json:"schedule"`
}

// SolveTransitionTrimAtTilt solves longitudinal equilibrium:
//
//	L_wing(alpha, de) + T_rotors * sin(theta_tilt + alpha) = W
//	T_rotors * cos(theta_tilt + alpha) = D(alpha, de)
//	M_pitch(alpha, de, dT_pitch) = 0
//
// at prescribed airspeedMS [m/s] and tiltDeg in [0..90 deg].
func SolveTransitionTrimAtTilt(spec TransitionSpec, airspeedMS, tiltDeg float64) (TransitionTrimPoint, error) {
	sp, err := spec.Sanitize()
	if err != nil {
		return TransitionTrimPoint{}, err
	}
	if !isFinite(airspeedMS) || airspeedMS < 0 || !isFinite(tiltDeg) || tiltDeg < 0 || tiltDeg > 90.0 {
		return TransitionTrimPoint{}, errors.New("rotorcraft: airspeedMS >= 0 and tiltDeg in [0, 90] required")
	}
	return solveTrimPointSanitized(&sp, airspeedMS, tiltDeg), nil
}

func solveTrimPointSanitized(sp *TransitionSpec, v, tiltDeg float64) TransitionTrimPoint {
	const deg2rad = math.Pi / 180.0
	const rad2deg = 180.0 / math.Pi

	theta := tiltDeg * deg2rad
	weightN := sp.GrossMassKg * g0
	atmoSt := atmo.DefaultISA().Sample(sp.AltM)
	rho := math.Max(atmoSt.Rho, 1e-5)
	qbar := 0.5 * rho * v * v
	qS := qbar * sp.Wing.WingAreaM2
	aStall := sp.Wing.AlphaStallRad

	// Pure hover (V ~ 0): L = 0, D = 0 -> theta + alpha = pi/2, T = W.
	if v < 0.05 {
		alpha := 0.5*math.Pi - theta
		tRot := weightN
		tLift := tRot * math.Sin(theta)
		tCruise := tRot * math.Cos(theta)
		if sp.Architecture == ArchTiltRotor {
			tLift = tRot
			tCruise = 0
		}
		// Hub offset pitch moment trimmed by differential fore/aft rotor thrust:
		// Force in Body FRD: F_x = T*cos(theta), F_z = -T*sin(theta).
		// Moment M_y = z_hub*F_x - x_hub*F_z = T*(z_hub*cos(theta) + x_hub*sin(theta)).
		mHub := tRot * (sp.RotorHubZM*math.Cos(theta) + sp.RotorHubXM*math.Sin(theta))
		maxDiff := sp.MaxDiffThrustFrac * math.Max(tLift, 1e-3)
		diffT := clamp(-mHub/sp.RotorPitchArmM, -maxDiff, maxDiff)
		mRes := mHub + diffT*sp.RotorPitchArmM

		stalled := math.Abs(alpha) > aStall+1e-6
		tSat, tMargin := checkThrustLimits(sp, tRot, tLift, tCruise)
		shaftW, elecW := computeHybridPower(sp, rho, v, alpha, theta, tRot, tLift, tCruise)
		if sp.MaxShaftPowerW > 0 && shaftW > sp.MaxShaftPowerW {
			tSat = true
		}
		pitchSat := math.Abs(mRes) > 1e-2

		return TransitionTrimPoint{
			AirspeedMS:            v,
			Feasible:              !stalled && !tSat && !pitchSat,
			TiltDeg:               tiltDeg,
			TiltRad:               theta,
			AlphaDeg:              alpha * rad2deg,
			AlphaRad:              alpha,
			TotalThrustN:          tRot,
			LiftRotorThrustN:      tLift,
			CruiseThrustN:         tCruise,
			WingLiftN:             0,
			RotorVertForceN:       tRot * math.Sin(theta+alpha),
			WingLiftShare:         0,
			DragN:                 0,
			ElevatorDeg:           0,
			DiffPitchThrustN:      diffT,
			VertForceResidualN:    tRot*math.Sin(theta+alpha) - weightN,
			HorizForceResidualN:   tRot * math.Cos(theta+alpha),
			PitchMomentResidualNm: mRes,
			ShaftPowerW:           shaftW,
			ElecPowerW:            elecW,
			StallLimited:          stalled,
			ThrustSaturated:       tSat,
			PitchTrimSaturated:    pitchSat,
			StallMarginDeg:        (aStall - math.Abs(alpha)) * rad2deg,
			ThrustMarginFrac:      tMargin,
		}
	}

	// For V >= 0.05 m/s, solve g(alpha) = (W - L)*cos(theta+alpha) - D*sin(theta+alpha) = 0
	// coupled with elevator + differential rotor thrust pitch trim M_pitch = 0.
	evalAtAlpha := func(alpha float64) (gVal, tRot, lWing, dWing, de, diffT, mRes float64) {
		de = 0
		for sub := 0; sub < 3; sub++ {
			cl, cd, cm := sp.Wing.Eval(alpha, de)
			lWing = qS * cl
			dWing = qS * cd
			tEst := math.Max(0, (weightN-lWing)*math.Sin(theta+alpha)+dWing*math.Cos(theta+alpha))
			mHub := tEst * (sp.RotorHubZM*math.Cos(theta) + sp.RotorHubXM*math.Sin(theta))
			// Solve Cm(alpha, de)*qS*c + mHub = 0 for elevator deflection within stops:
			cmNoDe := cm - sp.Wing.CmDe*de
			deTarget := -(cmNoDe + mHub/math.Max(qS*sp.Wing.MACM, 1e-6)) / sp.Wing.CmDe
			de = clamp(deTarget, -sp.Wing.MaxElevatorRad, sp.Wing.MaxElevatorRad)
		}
		cl, cd, cm := sp.Wing.Eval(alpha, de)
		lWing = qS * cl
		dWing = qS * cd
		sTA, cTA := math.Sincos(theta + alpha)
		gVal = (weightN-lWing)*cTA - dWing*sTA
		tRot = math.Max(0, (weightN-lWing)*sTA+dWing*cTA)

		mAero := qS * sp.Wing.MACM * cm
		mHub := tRot * (sp.RotorHubZM*math.Cos(theta) + sp.RotorHubXM*math.Sin(theta))
		tLiftAvail := tRot
		if sp.Architecture == ArchLiftPlusCruise {
			tLiftAvail = tRot * math.Sin(theta)
		}
		maxDiff := sp.MaxDiffThrustFrac * tLiftAvail
		diffT = clamp(-(mAero+mHub)/sp.RotorPitchArmM, -maxDiff, maxDiff)
		mRes = mAero + mHub + diffT*sp.RotorPitchArmM
		return gVal, tRot, lWing, dWing, de, diffT, mRes
	}

	// Scan alpha over [-35 deg, +45 deg] subject to theta + alpha in [-20 deg, 90 deg]
	// to bracket the attached-flow trim root cleanly (even when post-stall CL drops).
	alphaMin := math.Max(-35.0*deg2rad, -0.35-theta)
	alphaMax := math.Min(55.0*deg2rad, 0.5*math.Pi-theta+1e-6)
	if alphaMax <= alphaMin+1e-4 {
		alphaMin = alphaMax - 0.5
	}

	const nScan = 72
	bestBracket := false
	var brLo, brHi float64
	bestAbsG := math.Inf(1)
	bestAlpha := 0.0

	prevA := alphaMin
	prevG, _, _, _, _, _, _ := evalAtAlpha(prevA)
	if math.Abs(prevG) < bestAbsG {
		bestAbsG = math.Abs(prevG)
		bestAlpha = prevA
	}
	for i := 1; i <= nScan; i++ {
		curA := alphaMin + (alphaMax-alphaMin)*float64(i)/float64(nScan)
		curG, _, _, _, _, _, _ := evalAtAlpha(curA)
		if math.Abs(curG) < bestAbsG {
			bestAbsG = math.Abs(curG)
			bestAlpha = curA
		}
		if (prevG >= 0 && curG <= 0) || (prevG <= 0 && curG >= 0) {
			// Prefer the sub-stall attached-flow root whenever multiple roots exist (e.g. post-stall).
			if !bestBracket || math.Abs(0.5*(curA+prevA)) < math.Abs(0.5*(brLo+brHi)) {
				brLo, brHi = prevA, curA
				bestBracket = true
			}
		}
		prevA, prevG = curA, curG
	}

	alpha := bestAlpha
	if bestBracket {
		lo, hi := brLo, brHi
		gLo, _, _, _, _, _, _ := evalAtAlpha(lo)
		for iter := 0; iter < 52; iter++ {
			mid := 0.5 * (lo + hi)
			gMid, _, _, _, _, _, _ := evalAtAlpha(mid)
			if math.Abs(gMid) < 1e-11 || (hi-lo) < 1e-12 {
				alpha = mid
				break
			}
			if (gLo >= 0 && gMid >= 0) || (gLo <= 0 && gMid <= 0) {
				lo, gLo = mid, gMid
			} else {
				hi = mid
			}
			alpha = 0.5 * (lo + hi)
		}
	}

	_, tRot, lWing, dWing, de, diffT, mRes := evalAtAlpha(alpha)
	sTA, cTA := math.Sincos(theta + alpha)
	rVert := lWing + tRot*sTA - weightN
	rHoriz := tRot*cTA - dWing

	tLift := tRot
	tCruise := 0.0
	if sp.Architecture == ArchLiftPlusCruise {
		tLift = tRot * math.Sin(theta)
		tCruise = tRot * math.Cos(theta)
	}

	stalled := math.Abs(alpha) > aStall+1e-5
	tSat, tMargin := checkThrustLimits(sp, tRot, tLift, tCruise)
	shaftW, elecW := computeHybridPower(sp, rho, v, alpha, theta, tRot, tLift, tCruise)
	if sp.MaxShaftPowerW > 0 && shaftW > sp.MaxShaftPowerW {
		tSat = true
	}
	forceNotTrimmed := math.Hypot(rVert, rHoriz) > 1e-2*math.Max(weightN, 1.0)
	// If force equilibrium failed at theta=0 because wing CL_max could not support weight even at stall:
	if forceNotTrimmed && rVert < -1e-2 {
		stalled = true
	}
	pitchSat := math.Abs(mRes) > 1e-2*math.Max(weightN*sp.Wing.MACM, 1.0)

	feasible := !stalled && !tSat && !pitchSat && !forceNotTrimmed
	wingShare := clamp(lWing/math.Max(weightN, 1e-6), -1.0, 2.0)

	return TransitionTrimPoint{
		AirspeedMS:            v,
		Feasible:              feasible,
		TiltDeg:               tiltDeg,
		TiltRad:               theta,
		AlphaDeg:              alpha * rad2deg,
		AlphaRad:              alpha,
		TotalThrustN:          tRot,
		LiftRotorThrustN:      tLift,
		CruiseThrustN:         tCruise,
		WingLiftN:             lWing,
		RotorVertForceN:       tRot * sTA,
		WingLiftShare:         wingShare,
		DragN:                 dWing,
		ElevatorDeg:           de * rad2deg,
		DiffPitchThrustN:      diffT,
		VertForceResidualN:    rVert,
		HorizForceResidualN:   rHoriz,
		PitchMomentResidualNm: mRes,
		ShaftPowerW:           shaftW,
		ElecPowerW:            elecW,
		StallLimited:          stalled,
		ThrustSaturated:       tSat,
		PitchTrimSaturated:    pitchSat,
		StallMarginDeg:        (aStall - math.Abs(alpha)) * rad2deg,
		ThrustMarginFrac:      tMargin,
	}
}

// SolveTransitionCorridor sweeps theta_tilt in [0..90 deg] at each airspeed in spec.AirspeedsMS,
// identifies stall and thrust-saturation corridor boundaries, and extracts the minimum-power
// longitudinal trim schedule from hover (V=0) to wing-borne cruise (V=V_cruise).
func SolveTransitionCorridor(spec TransitionSpec) (TransitionCorridorResult, error) {
	sp, err := spec.Sanitize()
	if err != nil {
		return TransitionCorridorResult{}, err
	}

	weightN := sp.GrossMassKg * g0
	atmoSt := atmo.DefaultISA().Sample(sp.AltM)
	rho := math.Max(atmoSt.Rho, 1e-5)
	clMax, _, _ := sp.Wing.Eval(sp.Wing.AlphaStallRad, 0)
	vStall := math.Sqrt((2.0 * weightN) / math.Max(rho*sp.Wing.WingAreaM2*math.Max(clMax, 0.2), 1e-3))

	nSteps := int(math.Round(90.0 / sp.TiltStepDeg))
	if nSteps < 9 {
		nSteps = 9
	}

	schedule := make([]TransitionTrimPoint, 0, len(sp.AirspeedsMS))
	allFeasible := true
	fullConvV := -1.0
	var hoverPower, peakPower, cruisePower float64

	for idx, v := range sp.AirspeedsMS {
		minTilt := 91.0
		maxTilt := -1.0
		stallHit := false
		thrustHit := false
		var bestPt TransitionTrimPoint
		hasBest := false

		for k := 0; k <= nSteps; k++ {
			tiltDeg := 90.0 * float64(k) / float64(nSteps)
			pt := solveTrimPointSanitized(&sp, v, tiltDeg)
			if pt.StallLimited {
				stallHit = true
			}
			if pt.ThrustSaturated {
				thrustHit = true
			}
			if pt.Feasible {
				if tiltDeg < minTilt {
					minTilt = tiltDeg
				}
				if tiltDeg > maxTilt {
					maxTilt = tiltDeg
				}
				// Prefer wing-borne theta=0 once feasible at negligible power penalty, otherwise strictly min ElecPowerW:
				if !hasBest || pt.ElecPowerW < bestPt.ElecPowerW {
					bestPt = pt
					hasBest = true
				}
			}
		}

		// Also check exact theta = 0 deg for full wing-borne conversion tracking.
		ptZero := solveTrimPointSanitized(&sp, v, 0.0)
		if ptZero.Feasible && fullConvV < 0 {
			fullConvV = v
		}

		if !hasBest {
			allFeasible = false
			// Record least-violating point for diagnostics.
			fallbackTilt := 90.0
			if v >= vStall {
				fallbackTilt = 0.0
			}
			bestPt = solveTrimPointSanitized(&sp, v, fallbackTilt)
			minTilt, maxTilt = 0, 0
		} else {
			bestPt.CorridorMinTiltDeg = minTilt
			bestPt.CorridorMaxTiltDeg = maxTilt
			bestPt.CorridorWidthDeg = math.Max(0, maxTilt-minTilt)
		}
		bestPt.StallBoundaryHit = stallHit
		bestPt.ThrustSaturationHit = thrustHit

		if v < 0.05 || idx == 0 {
			hoverPower = bestPt.ElecPowerW
		}
		if bestPt.ElecPowerW > peakPower {
			peakPower = bestPt.ElecPowerW
		}
		if idx == len(sp.AirspeedsMS)-1 {
			cruisePower = bestPt.ElecPowerW
		}
		schedule = append(schedule, bestPt)
	}

	if fullConvV < 0 {
		fullConvV = vStall
	}

	return TransitionCorridorResult{
		Architecture:          sp.Architecture,
		StallSpeedWingBorneMS: vStall,
		FullConversionSpeedMS: fullConvV,
		HoverPowerW:           hoverPower,
		PeakTransitionPowerW:  peakPower,
		CruisePowerW:          cruisePower,
		AllPointsFeasible:     allFeasible,
		Schedule:              schedule,
	}, nil
}

func checkThrustLimits(sp *TransitionSpec, tRot, tLift, tCruise float64) (saturated bool, marginFrac float64) {
	if sp.Architecture == ArchLiftPlusCruise {
		uLift := tLift / math.Max(sp.MaxTotalThrustN, 1e-3)
		uCruise := tCruise / math.Max(sp.MaxCruiseThrustN, 1e-3)
		uMax := math.Max(uLift, uCruise)
		return uMax > 1.0+1e-6, 1.0 - uMax
	}
	u := tRot / math.Max(sp.MaxTotalThrustN, 1e-3)
	return u > 1.0+1e-6, 1.0 - u
}

func computeHybridPower(sp *TransitionSpec, rho, v, alpha, theta, tRot, tLift, tCruise float64) (shaftW, elecW float64) {
	rc := sp.LiftRotor
	fullDisk1 := math.Pi * rc.RadiusM * rc.RadiusM
	effDisk1 := fullDisk1 * (1.0 - rc.HubCutoutFrac*rc.HubCutoutFrac)
	totalDisk := float64(rc.NumRotors) * effDisk1
	vTip := rc.TipSpeedMS
	cp0 := (rc.Solidity * rc.Cd0Blade) / 8.0
	p0Hover := float64(rc.NumRotors) * cp0 * rho * fullDisk1 * vTip * vTip * vTip

	if sp.Architecture == ArchTiltRotor {
		// Freestream components relative to tilted rotor disk:
		// Thrust axis is tilted by gamma_T = theta + alpha above horizontal freestream V.
		gammaT := theta + alpha
		vAxial := math.Max(0, v*math.Cos(gammaT))
		vEdge := math.Abs(v * math.Sin(gammaT))
		vi := SolveGlauertObliqueInflow(tRot, rho, totalDisk, vAxial, vEdge)
		ct := (tRot / float64(rc.NumRotors)) / (rho * fullDisk1 * vTip * vTip)
		mu := vEdge / vTip
		pInd := rc.InducedKappa * rc.CoaxialFactor * (1.0 + rc.SwirlFactor*ct) * tRot * vi
		pClimb := tRot * vAxial
		pProf := p0Hover * (1.0 + 4.65*mu*mu)
		shaftW = (pInd + pClimb + pProf) * (1.0 + rc.AuxShaftFrac)
		elecW = shaftW/rc.MotorESCEff + rc.AuxElecPowerW
		return shaftW, elecW
	}

	// ArchLiftPlusCruise: vertical lift rotors (fixed at 90 deg to body) + forward cruise propulsor.
	var pLiftShaft float64
	if tLift > 1e-3 {
		gammaLift := 0.5*math.Pi + alpha
		vAxialL := math.Max(0, v*math.Cos(gammaLift))
		vEdgeL := math.Abs(v * math.Sin(gammaLift))
		viL := SolveGlauertObliqueInflow(tLift, rho, totalDisk, vAxialL, vEdgeL)
		ctL := (tLift / float64(rc.NumRotors)) / (rho * fullDisk1 * vTip * vTip)
		muL := vEdgeL / vTip
		pLiftShaft = rc.InducedKappa*rc.CoaxialFactor*(1.0+rc.SwirlFactor*ctL)*tLift*viL +
			tLift*vAxialL + p0Hover*(1.0+4.65*muL*muL)
	}
	var pCruiseShaft float64
	if tCruise > 1e-3 {
		// Actuator-disk + propulsive efficiency for forward cruise propulsor (valid down to V=0):
		aCruise := math.Max(0.25*totalDisk, 0.20)
		viC := SolveGlauertObliqueInflow(tCruise, rho, aCruise, v*math.Cos(alpha), math.Abs(v*math.Sin(alpha)))
		pCruiseIdeal := tCruise * (v*math.Cos(alpha) + viC)
		pCruiseShaft = pCruiseIdeal / sp.CruisePropEff
	}
	shaftW = (pLiftShaft + pCruiseShaft) * (1.0 + rc.AuxShaftFrac)
	elecW = shaftW/rc.MotorESCEff + rc.AuxElecPowerW
	return shaftW, elecW
}
