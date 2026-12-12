// Package sizing implements Aperture's SUAVE / Raymer Constraint Diagram
// (T/W vs W/S) Aircraft Sizing Engine:
//   - Exact analytical constraint curves over Wing Loading W/S (500..9000 N/m^2):
//     * Stall speed & Landing field length (vertical W/S_max bounds)
//     * Balanced Takeoff field length
//     * Cruise speed / altitude
//     * Sustained Combat Turn (load factor N_z at Mach / altitude)
//     * Specific Excess Power P_s climb
//     * Service Ceiling
//     * Supersonic Dash (with wave drag & afterburner thrust lapse)
//   - Feasible design region boundary and optimal minimum-T/W design point (W/S*, T/W*)
//   - Active aircraft (W/S, T/W) evaluation with per-constraint margin readout.
package sizing

import (
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// PropulsionKind selects the Mattingly / Raymer thrust-lapse model alpha(M, h).
type PropulsionKind string

const (
	PropTurbofanLowBPR  PropulsionKind = "turbofan_low_bpr"  // Fighter afterburning / low-BPR turbofan
	PropTurbofanHighBPR PropulsionKind = "turbofan_high_bpr" // Airliner high-BPR turbofan
	PropTurbojet        PropulsionKind = "turbojet"
	PropPistonProp      PropulsionKind = "piston_prop" // Constant-power propeller aircraft
	PropTurboprop       PropulsionKind = "turboprop"
)

// AeroPolar defines subsonic and optional supersonic drag polar parameters.
type AeroPolar struct {
	CD0            float64 // Subsonic zero-lift drag coefficient
	AspectRatio    float64 // Wing aspect ratio AR
	OswaldE        float64 // Subsonic Oswald efficiency e
	CLMaxClean     float64 // Clean stall CL_max
	CLMaxTakeoff   float64 // Takeoff flap CL_max,TO
	CLMaxLanding   float64 // Landing flap CL_max,L
	CD0Supersonic  float64 // Supersonic zero-lift + wave drag CD0_sup (optional)
	KSupersonic    float64 // Supersonic induced drag factor K_sup (optional, default 1/(pi*AR*0.65))
}

// KSubsonic returns induced drag factor K = 1 / (pi * AR * e).
func (p AeroPolar) KSubsonic() float64 {
	ar := math.Max(p.AspectRatio, 1.5)
	e := math.Max(p.OswaldE, 0.4)
	return 1.0 / (math.Pi * ar * e)
}

// KSup returns supersonic induced drag factor.
func (p AeroPolar) KSup() float64 {
	if p.KSupersonic > 0 {
		return p.KSupersonic
	}
	return 1.0 / (math.Pi * math.Max(p.AspectRatio, 1.5) * 0.60)
}

// Requirements configures all mission & performance constraints for the T/W vs W/S diagram.
// Any optional constraint with zero/unset primary requirement is omitted cleanly.
type Requirements struct {
	Propulsion PropulsionKind
	Polar      AeroPolar

	// Sweep range for Wing Loading W/S [N/m^2] (defaults: 500..9000, 171 points).
	WSMinPa float64
	WSMaxPa float64
	NumPts  int

	// Stall & Landing Field Length (vertical W/S_max bounds).
	VStallMS         float64 // Max clean/landing stall speed at sea level [m/s]
	LandingFieldM    float64 // Required FAR/MIL landing field length S_L [m]
	LandingWeightFrac float64 // Weight fraction beta_L = W_L / W_TO (default 0.85)

	// Balanced Takeoff Field Length.
	TakeoffFieldM    float64 // Balanced takeoff field length S_TOFL [m]
	TakeoffAltM      float64 // Field elevation [m] (default 0)
	TakeoffMuRoll    float64 // Runway rolling friction (default 0.04)

	// Cruise Speed / Altitude.
	CruiseMach       float64 // Cruise Mach (or use CruiseTASMS if > 0)
	CruiseTASMS      float64 // Optional cruise TAS [m/s] (overrides CruiseMach if > 0)
	CruiseAltM       float64 // Cruise altitude [m]
	CruiseWeightFrac float64 // Weight fraction beta_cr (default 0.92)

	// Sustained Combat Turn.
	TurnNz         float64 // Sustained load factor N_z [g] (e.g. 5.0..7.0)
	TurnMach       float64 // Combat turn Mach
	TurnAltM       float64 // Combat turn altitude [m]
	TurnWeightFrac float64 // Combat weight fraction beta_turn (default 0.85)
	TurnUseAB      bool    // True to use afterburner lapse for combat turn

	// Specific Excess Power (P_s) Climb.
	ClimbPsMS       float64 // Required specific excess power P_s = dh_e/dt [m/s]
	ClimbMach       float64 // Climb Mach (or ClimbTASMS)
	ClimbTASMS      float64 // Optional climb TAS [m/s]
	ClimbAltM       float64 // Climb altitude [m]
	ClimbWeightFrac float64 // Weight fraction beta_cl (default 0.96)

	// Service Ceiling.
	CeilingAltM       float64 // Service ceiling altitude [m]
	CeilingRCMS       float64 // Minimum climb rate at ceiling [m/s] (default 0.508 m/s = 100 fpm)
	CeilingWeightFrac float64 // Weight fraction at ceiling (default 0.90)

	// Supersonic Dash.
	DashMach       float64 // Supersonic dash Mach (> 1.0)
	DashAltM       float64 // Supersonic dash altitude [m]
	DashWeightFrac float64 // Combat dash weight fraction (default 0.85)
	DashUseAB      bool    // True to use afterburner lapse for supersonic dash
}

// ConstraintCurve holds one named T/W(W/S) constraint curve or vertical W/S_max bound.
type ConstraintCurve struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	IsVertical bool      `json:"is_vertical"` // True for stall / landing W/S_max limits
	WSMaxPa    float64   `json:"ws_max_pa"`   // Valid when IsVertical == true
	WSGridPa   []float64 `json:"ws_grid_pa"`
	TWRequired []float64 `json:"tw_required"` // Sea-level static T/W_SL required at each W/S
}

// DesignPoint represents an aircraft's (W/S, T/W) coordinates.
type DesignPoint struct {
	Name   string  `json:"name"`
	WSPa   float64 `json:"ws_pa"`   // Wing loading W/S [N/m^2]
	TWSL   float64 `json:"tw_sl"`   // Sea-level static thrust-to-weight ratio T_SL / W_TO
}

// ConstraintMargin reports how a DesignPoint performs against one constraint.
type ConstraintMargin struct {
	ConstraintID   string  `json:"constraint_id"`
	ConstraintName string  `json:"constraint_name"`
	Required       float64 `json:"required"` // Required T/W (or max W/S if vertical)
	Actual         float64 `json:"actual"`   // Aircraft T/W (or W/S if vertical)
	Margin         float64 `json:"margin"`   // Positive => feasible (Actual - Required for T/W; WSMax - Actual for vertical)
	MarginPct      float64 `json:"margin_pct"`
	Feasible       bool    `json:"feasible"`
}

// Evaluation compares an active aircraft DesignPoint against the full constraint diagram.
type Evaluation struct {
	Point              DesignPoint        `json:"point"`
	Feasible           bool               `json:"feasible"`
	LimitingConstraint string             `json:"limiting_constraint"`
	MinTWMargin        float64            `json:"min_tw_margin"`
	WSMarginPa         float64            `json:"ws_margin_pa"`
	Margins            []ConstraintMargin `json:"margins"`
}

// Diagram holds the complete T/W vs W/S constraint diagram, feasible envelope, and optimum.
type Diagram struct {
	WSGridPa          []float64         `json:"ws_grid_pa"`
	Curves            []ConstraintCurve `json:"curves"`
	EnvelopeTW        []float64         `json:"envelope_tw"`         // Active lower bound T/W(W/S) across all non-vertical constraints
	WSMaxFeasiblePa   float64           `json:"ws_max_feasible_pa"`  // Tightest vertical W/S limit
	OptimalPoint      DesignPoint       `json:"optimal_point"`       // Minimum T/W feasible design point (W/S*, T/W*)
	OptimalLimitingID string            `json:"optimal_limiting_id"` // Active constraint at optimum
	HasFeasibleRegion bool              `json:"has_feasible_region"`
}

// ThrustLapse returns sea-level-normalized available thrust ratio alpha(M, h) = T(M, h) / T_SL
// using Mattingly (Aircraft Engine Design) analytical correlations.
func ThrustLapse(kind PropulsionKind, mach, altM float64, afterburner bool) float64 {
	atm := atmo.DefaultISA().Sample(altM)
	sigma := atm.Rho / atmo.Rho0
	delta := atm.P / atmo.P0
	theta := atm.T / atmo.T0
	theta0 := theta * (1.0 + 0.5*(atmo.Gamma-1.0)*mach*mach)
	delta0 := delta * math.Pow(1.0+0.5*(atmo.Gamma-1.0)*mach*mach, atmo.Gamma/(atmo.Gamma-1.0))

	var alpha float64
	switch kind {
	case PropTurbofanLowBPR:
		if afterburner {
			// Mattingly low-BPR afterburning fighter turbofan:
			// T_AB / T_SL_AB scales with delta0*(1 - 0.1*M) in subsonic and rises with ram recovery in supersonic.
			if mach <= 1.0 {
				alpha = delta0 * (1.0 - 0.15*mach)
			} else {
				alpha = delta0 * (0.85 + 0.18*(mach-1.0))
			}
			// Throttle-ratio (TR ~ 1.08) flat-rating clamp at low altitude.
			if theta0 > 1.08 {
				alpha *= math.Pow(1.08/theta0, 1.5)
			}
		} else {
			// Dry military thrust: decays faster with Mach and altitude.
			alpha = 0.72 * delta0 * (1.0 - 0.25*mach)
			if theta0 > 1.06 {
				alpha *= math.Pow(1.06/theta0, 2.0)
			}
		}
	case PropTurbofanHighBPR:
		// Mattingly high-BPR turbofan: alpha = delta0 * (1 - 0.49*sqrt(M)) / 1.0
		alpha = delta0 * math.Max(0.15, 1.0-0.49*math.Sqrt(math.Max(mach, 0)))
		if theta0 > 1.07 {
			alpha *= math.Pow(1.07/theta0, 2.5)
		}
	case PropTurbojet:
		alpha = delta0 * (1.0 - 0.20*mach)
		if mach > 1.0 {
			alpha = delta0 * (0.80 + 0.12*(mach-1.0))
		}
	case PropPistonProp:
		// Constant-power piston engine: P(h) = P_SL * (sigma - (1 - sigma)/7.55),
		// Thrust T = eta_p * P / V. Normalized to static T_SL (referenced at V_ref ~ 30 m/s):
		// For constraint equations using T/W_SL where T_SL is defined as static thrust,
		// use realistic propulsive thrust ratio scaling with (sigma - (1-sigma)/7.55) / max(1, V/V_static_eq).
		pRatio := math.Max(0.05, sigma-(1.0-sigma)/7.55)
		vTAS := math.Max(mach*atm.SpeedOfSound, 25.0)
		// Typical GA prop static-to-cruise thrust ratio: T_avail/T_SL = pRatio * (vRef / vTAS)^0.75
		const vRef = 36.0
		alpha = pRatio * math.Pow(vRef/math.Max(vTAS, vRef), 0.75)
	case PropTurboprop:
		pRatio := math.Pow(sigma, 0.75)
		vTAS := math.Max(mach*atm.SpeedOfSound, 30.0)
		const vRef = 45.0
		alpha = pRatio * math.Pow(vRef/math.Max(vTAS, vRef), 0.72)
	default:
		alpha = math.Pow(sigma, 0.7)
	}
	if alpha < 0.02 {
		alpha = 0.02
	}
	return alpha
}

// ComputeDiagram generates all active T/W vs W/S constraint curves, the feasible
// design envelope, and the minimum-T/W optimal design point (W/S*, T/W*).
func ComputeDiagram(req Requirements) (*Diagram, error) {
	if req.Polar.CD0 <= 0 || req.Polar.AspectRatio <= 0 {
		return nil, errors.New("sizing: polar CD0 and AspectRatio must be positive")
	}
	if req.WSMinPa <= 0 {
		req.WSMinPa = 500.0
	}
	if req.WSMaxPa <= req.WSMinPa {
		req.WSMaxPa = 9000.0
	}
	if req.NumPts < 20 {
		req.NumPts = 171 // 50 N/m^2 step over 500..9000
	}
	if req.Propulsion == "" {
		req.Propulsion = PropTurbofanLowBPR
	}
	if req.Polar.CLMaxClean <= 0 {
		req.Polar.CLMaxClean = 1.4
	}
	if req.Polar.CLMaxTakeoff <= 0 {
		req.Polar.CLMaxTakeoff = 1.8
	}
	if req.Polar.CLMaxLanding <= 0 {
		req.Polar.CLMaxLanding = 2.2
	}

	wsGrid := make([]float64, req.NumPts)
	for i := 0; i < req.NumPts; i++ {
		wsGrid[i] = req.WSMinPa + (req.WSMaxPa-req.WSMinPa)*float64(i)/float64(req.NumPts-1)
	}

	isa := atmo.DefaultISA()
	kSub := req.Polar.KSubsonic()
	cd0 := req.Polar.CD0

	var curves []ConstraintCurve
	wsMaxFeasible := req.WSMaxPa

	// 1a. Stall Speed constraint (vertical W/S_max).
	if req.VStallMS > 0 {
		wsStall := 0.5 * atmo.Rho0 * req.VStallMS * req.VStallMS * req.Polar.CLMaxLanding
		if wsStall < wsMaxFeasible {
			wsMaxFeasible = wsStall
		}
		curves = append(curves, ConstraintCurve{
			ID: "stall", Name: "Stall Speed", IsVertical: true, WSMaxPa: wsStall,
		})
	}

	// 1b. Landing Field Length constraint (vertical W/S_max).
	// Raymer / Roskam: S_L [m] = k_L * (W_L/S) / (sigma * CL_max,L) + S_a
	// where S_a ~ 183 m (obstacle clearance), k_L ~ 0.5136 [m / (N/m^2) -> SI: 1 / (rho0 * g * 0.16)]
	// Using standard Raymer SI conversion: S_L = 0.085 * (W_L/S) / (sigma * CL_max,L) + 183 m (with 1.67 FAR factor for transports, ~1.25 for fighters/GA).
	if req.LandingFieldM > 0 {
		betaL := req.LandingWeightFrac
		if betaL <= 0 {
			betaL = 0.85
		}
		sGround := math.Max(req.LandingFieldM-180.0, 0.5*req.LandingFieldM)
		// Raymer Eq. 5.10 / braking kinematics in SI (V_TD = 1.15*V_s, mu_brake ~ 0.40, FAR 1.67 factor):
		//   W_L/S <= (0.40 / (1.3225 * 1.67)) * sGround * rho0 * g0 * CL_max,L = 0.181 * sGround * rho0 * g0 * CL_max,L
		wsLdg := (0.181 * sGround * atmo.Rho0 * atmo.G0 * req.Polar.CLMaxLanding) / betaL
		if wsLdg < wsMaxFeasible {
			wsMaxFeasible = wsLdg
		}
		curves = append(curves, ConstraintCurve{
			ID: "landing", Name: "Landing Field Length", IsVertical: true, WSMaxPa: wsLdg,
		})
	}

	// 2. Balanced Takeoff Field Length.
	// Raymer TOP formula (SI): T/W_SL >= (W/S) / (sigma * CL_TO * TOP_SI)
	// with S_TOFL [m] = 11.4 * TOP_imperial -> in SI: k_TO = 1.21 / (rho * g * CL_TO * S_TO_ground) * ...
	// Exact physics ground roll + liftoff + obstacle clearance:
	//   V_LOF = 1.1 * sqrt(2*(W/S)/(rho*CL_TO))
	//   a_avg = g * (T/W - mu - 0.5*q_avg*(CD0 + K*CL_TO^2)/(W/S))
	//   Solving for T/W_SL for S_TOFL (ground roll ~ 0.65 * S_TOFL):
	if req.TakeoffFieldM > 0 {
		atmTO := isa.Sample(req.TakeoffAltM)
		mu := req.TakeoffMuRoll
		if mu <= 0 {
			mu = 0.04
		}
		sRoll := 0.65 * req.TakeoffFieldM
		tw := make([]float64, req.NumPts)
		for i, ws := range wsGrid {
			vLOF := 1.15 * math.Sqrt(2.0*ws/(atmTO.Rho*req.Polar.CLMaxTakeoff))
			// Kinematics: sRoll = V_LOF^2 / (2 * a_avg) => a_avg / g = V_LOF^2 / (2 * g * sRoll)
			accelG := (vLOF * vLOF) / (2.0 * atmo.G0 * math.Max(sRoll, 50.0))
			// Mean drag during ground roll evaluated at 0.7 * V_LOF.
			qMean := 0.5 * atmTO.Rho * (0.7 * vLOF) * (0.7 * vLOF)
			clRoll := 0.4 * req.Polar.CLMaxTakeoff
			cdRoll := cd0 + 0.02 + kSub*clRoll*clRoll
			twReq := accelG + mu + (qMean*cdRoll)/ws
			// Account for average thrust lapse at 0.7 * V_LOF.
			mMean := (0.7 * vLOF) / atmTO.SpeedOfSound
			useAB := req.Propulsion == PropTurbofanLowBPR
			alphaTO := ThrustLapse(req.Propulsion, mMean, req.TakeoffAltM, useAB)
			tw[i] = twReq / alphaTO
		}
		curves = append(curves, ConstraintCurve{
			ID: "takeoff", Name: "Takeoff Field Length", WSGridPa: wsGrid, TWRequired: tw,
		})
	}

	// 3. Cruise Speed / Altitude.
	if req.CruiseMach > 0 || req.CruiseTASMS > 0 {
		atmCr := isa.Sample(req.CruiseAltM)
		vCr := req.CruiseTASMS
		mCr := req.CruiseMach
		if vCr > 0 {
			mCr = vCr / atmCr.SpeedOfSound
		} else {
			vCr = mCr * atmCr.SpeedOfSound
		}
		betaCr := req.CruiseWeightFrac
		if betaCr <= 0 {
			betaCr = 0.92
		}
		qCr := 0.5 * atmCr.Rho * vCr * vCr
		alphaCr := ThrustLapse(req.Propulsion, mCr, req.CruiseAltM, false)
		tw := make([]float64, req.NumPts)
		for i, ws := range wsGrid {
			tw[i] = (betaCr / alphaCr) * (qCr*cd0/(betaCr*ws) + kSub*(betaCr*ws)/qCr)
		}
		curves = append(curves, ConstraintCurve{
			ID: "cruise", Name: "Cruise Speed", WSGridPa: wsGrid, TWRequired: tw,
		})
	}

	// 4. Sustained Combat Turn (N_z at Mach / Altitude).
	if req.TurnNz > 1.0 && req.TurnMach > 0 {
		atmT := isa.Sample(req.TurnAltM)
		vT := req.TurnMach * atmT.SpeedOfSound
		qT := 0.5 * atmT.Rho * vT * vT
		betaT := req.TurnWeightFrac
		if betaT <= 0 {
			betaT = 0.85
		}
		alphaT := ThrustLapse(req.Propulsion, req.TurnMach, req.TurnAltM, req.TurnUseAB)
		tw := make([]float64, req.NumPts)
		for i, ws := range wsGrid {
			tw[i] = (betaT / alphaT) * (qT*cd0/(betaT*ws) + kSub*req.TurnNz*req.TurnNz*(betaT*ws)/qT)
		}
		curves = append(curves, ConstraintCurve{
			ID: "combat_turn", Name: "Sustained Combat Turn", WSGridPa: wsGrid, TWRequired: tw,
		})
	}

	// 5. Specific Excess Power (P_s) Climb.
	if req.ClimbPsMS > 0 && (req.ClimbMach > 0 || req.ClimbTASMS > 0) {
		atmCl := isa.Sample(req.ClimbAltM)
		vCl := req.ClimbTASMS
		mCl := req.ClimbMach
		if vCl > 0 {
			mCl = vCl / atmCl.SpeedOfSound
		} else {
			vCl = mCl * atmCl.SpeedOfSound
		}
		qCl := 0.5 * atmCl.Rho * vCl * vCl
		betaCl := req.ClimbWeightFrac
		if betaCl <= 0 {
			betaCl = 0.96
		}
		alphaCl := ThrustLapse(req.Propulsion, mCl, req.ClimbAltM, false)
		tw := make([]float64, req.NumPts)
		for i, ws := range wsGrid {
			tw[i] = (betaCl / alphaCl) * (qCl*cd0/(betaCl*ws) + kSub*(betaCl*ws)/qCl + req.ClimbPsMS/vCl)
		}
		curves = append(curves, ConstraintCurve{
			ID: "ps_climb", Name: "Specific Excess Power Climb", WSGridPa: wsGrid, TWRequired: tw,
		})
	}

	// 6. Service Ceiling (minimum-drag speed at ceiling altitude with R/C_min).
	if req.CeilingAltM > 0 {
		atmCeil := isa.Sample(req.CeilingAltM)
		rcMin := req.CeilingRCMS
		if rcMin <= 0 {
			rcMin = 0.508 // 100 fpm FAR standard
		}
		betaCeil := req.CeilingWeightFrac
		if betaCeil <= 0 {
			betaCeil = 0.90
		}
		// Best climb speed occurs near minimum-power / minimum-drag CL = sqrt(CD0 / K).
		clBest := math.Sqrt(cd0 / kSub)
		tw := make([]float64, req.NumPts)
		for i, ws := range wsGrid {
			vBest := math.Sqrt(2.0 * (betaCeil * ws) / (atmCeil.Rho * clBest))
			mBest := vBest / atmCeil.SpeedOfSound
			alphaCeil := ThrustLapse(req.Propulsion, mBest, req.CeilingAltM, false)
			// At CL_best = sqrt(CD0/K), D/W = 2*sqrt(CD0*K).
			tw[i] = (betaCeil / alphaCeil) * (2.0*math.Sqrt(cd0*kSub) + rcMin/vBest)
		}
		curves = append(curves, ConstraintCurve{
			ID: "service_ceiling", Name: "Service Ceiling", WSGridPa: wsGrid, TWRequired: tw,
		})
	}

	// 7. Supersonic Dash.
	if req.DashMach > 1.0 {
		atmD := isa.Sample(req.DashAltM)
		vD := req.DashMach * atmD.SpeedOfSound
		qD := 0.5 * atmD.Rho * vD * vD
		betaD := req.DashWeightFrac
		if betaD <= 0 {
			betaD = 0.85
		}
		cd0Sup := req.Polar.CD0Supersonic
		if cd0Sup <= 0 {
			cd0Sup = 2.2 * cd0 // Typical supersonic wave drag increment
		}
		kSup := req.Polar.KSup()
		alphaD := ThrustLapse(req.Propulsion, req.DashMach, req.DashAltM, req.DashUseAB)
		tw := make([]float64, req.NumPts)
		for i, ws := range wsGrid {
			tw[i] = (betaD / alphaD) * (qD*cd0Sup/(betaD*ws) + kSup*(betaD*ws)/qD)
		}
		curves = append(curves, ConstraintCurve{
			ID: "supersonic_dash", Name: "Supersonic Dash", WSGridPa: wsGrid, TWRequired: tw,
		})
	}

	// Compute upper envelope of all non-vertical T/W constraints and locate optimal minimum-T/W point.
	envTW := make([]float64, req.NumPts)
	optTW := math.Inf(1)
	optWS := 0.0
	optLim := ""
	hasFeasible := false

	for i, ws := range wsGrid {
		maxTW := 0.0
		limID := ""
		for _, c := range curves {
			if c.IsVertical {
				continue
			}
			if c.TWRequired[i] > maxTW {
				maxTW = c.TWRequired[i]
				limID = c.ID
			}
		}
		envTW[i] = maxTW
		if ws <= wsMaxFeasible {
			hasFeasible = true
			if maxTW < optTW {
				optTW = maxTW
				optWS = ws
				optLim = limID
			}
		}
	}

	return &Diagram{
		WSGridPa:          wsGrid,
		Curves:            curves,
		EnvelopeTW:        envTW,
		WSMaxFeasiblePa:   wsMaxFeasible,
		OptimalPoint:      DesignPoint{Name: "Optimal Min-T/W", WSPa: optWS, TWSL: optTW},
		OptimalLimitingID: optLim,
		HasFeasibleRegion: hasFeasible,
	}, nil
}

// interpCurve linearly interpolates a non-vertical constraint curve at wsPa.
func interpCurve(c ConstraintCurve, wsPa float64) float64 {
	n := len(c.WSGridPa)
	if n == 0 {
		return 0
	}
	if wsPa <= c.WSGridPa[0] {
		return c.TWRequired[0]
	}
	if wsPa >= c.WSGridPa[n-1] {
		return c.TWRequired[n-1]
	}
	for i := 0; i < n-1; i++ {
		if wsPa >= c.WSGridPa[i] && wsPa <= c.WSGridPa[i+1] {
			f := (wsPa - c.WSGridPa[i]) / math.Max(c.WSGridPa[i+1]-c.WSGridPa[i], 1e-9)
			return c.TWRequired[i] + f*(c.TWRequired[i+1]-c.TWRequired[i])
		}
	}
	return c.TWRequired[n-1]
}

// EvaluateDesignPoint checks an aircraft DesignPoint against every constraint in diag
// and returns feasibility plus exact per-constraint margins.
func EvaluateDesignPoint(diag *Diagram, pt DesignPoint) (*Evaluation, error) {
	if diag == nil {
		return nil, errors.New("sizing: nil diagram")
	}
	margins := make([]ConstraintMargin, 0, len(diag.Curves))
	feasible := true
	minTWMargin := math.Inf(1)
	limiting := ""

	for _, c := range diag.Curves {
		if c.IsVertical {
			m := c.WSMaxPa - pt.WSPa
			ok := m >= 0
			if !ok {
				feasible = false
			}
			pct := 100.0 * m / math.Max(c.WSMaxPa, 1.0)
			margins = append(margins, ConstraintMargin{
				ConstraintID: c.ID, ConstraintName: c.Name,
				Required: c.WSMaxPa, Actual: pt.WSPa, Margin: m, MarginPct: pct, Feasible: ok,
			})
			if !ok && limiting == "" {
				limiting = c.ID
			}
			continue
		}
		reqTW := interpCurve(c, pt.WSPa)
		m := pt.TWSL - reqTW
		ok := m >= 0
		if !ok {
			feasible = false
		}
		pct := 100.0 * m / math.Max(reqTW, 1e-6)
		margins = append(margins, ConstraintMargin{
			ConstraintID: c.ID, ConstraintName: c.Name,
			Required: reqTW, Actual: pt.TWSL, Margin: m, MarginPct: pct, Feasible: ok,
		})
		if m < minTWMargin {
			minTWMargin = m
			limiting = c.ID
		}
	}
	if math.IsInf(minTWMargin, 1) {
		minTWMargin = 0
	}
	return &Evaluation{
		Point:              pt,
		Feasible:           feasible,
		LimitingConstraint: limiting,
		MinTWMargin:        minTWMargin,
		WSMarginPa:         diag.WSMaxFeasiblePa - pt.WSPa,
		Margins:            margins,
	}, nil
}

// DesignPointFromModel extracts (W/S, T/W_SL) directly from an Aperture AircraftModel.
func DesignPointFromModel(m *model.AircraftModel) (DesignPoint, error) {
	if m == nil || m.Ref.SRef <= 0 {
		return DesignPoint{}, errors.New("sizing: invalid AircraftModel or SRef")
	}
	var totalMass float64
	for _, mi := range m.MassItems {
		totalMass += mi.MassKg
	}
	if totalMass <= 0 {
		return DesignPoint{}, errors.New("sizing: AircraftModel has zero mass")
	}
	var totalThrust float64
	for _, p := range m.Propulsion {
		cnt := p.Count
		if cnt <= 0 {
			cnt = 1
		}
		t := p.MaxThrustN
		if p.MaxABThrustN > t {
			t = p.MaxABThrustN
		}
		totalThrust += float64(cnt) * t
	}
	weightN := totalMass * atmo.G0
	return DesignPoint{
		Name: m.Meta.Name,
		WSPa: weightN / m.Ref.SRef,
		TWSL: totalThrust / weightN,
	}, nil
}
