package fcs

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// EffectorID names a physical control effector driven by the dynamic mixer.
type EffectorID string

const (
	EffectorLeftAileron  EffectorID = "left_aileron"
	EffectorRightAileron EffectorID = "right_aileron"
	EffectorElevator     EffectorID = "elevator"
	EffectorRudder       EffectorID = "rudder"
	EffectorLeftFlap     EffectorID = "left_flap"
	EffectorRightFlap    EffectorID = "right_flap"
	EffectorLeftSpoiler  EffectorID = "left_spoiler"
	EffectorRightSpoiler EffectorID = "right_spoiler"
	EffectorLeftElevon   EffectorID = "left_elevon"
	EffectorRightElevon  EffectorID = "right_elevon"
	EffectorThrottle     EffectorID = "throttle"
)

// CanonicalEffectors defines the deterministic order of mixer effector channels.
var CanonicalEffectors = []EffectorID{
	EffectorLeftAileron,
	EffectorRightAileron,
	EffectorElevator,
	EffectorRudder,
	EffectorLeftFlap,
	EffectorRightFlap,
	EffectorLeftSpoiler,
	EffectorRightSpoiler,
	EffectorLeftElevon,
	EffectorRightElevon,
	EffectorThrottle,
}

// CommandVector holds normalized pilot or autopilot primary axis and auxiliary
// demands:
//   - Roll, Pitch, Yaw in [-1, +1] (+Roll = right wing down, +Pitch = nose up, +Yaw = nose right)
//   - Flaps, Airbrake, Throttle in [0, 1]
type CommandVector struct {
	Roll     float64 `json:"roll"`
	Pitch    float64 `json:"pitch"`
	Yaw      float64 `json:"yaw"`
	Flaps    float64 `json:"flaps"`
	Airbrake float64 `json:"airbrake"`
	Throttle float64 `json:"throttle"`
}

// FlightCondition supplies instantaneous flight-state scheduling variables to
// the control mixer.
type FlightCondition struct {
	AirspeedMS        float64 `json:"airspeed_m_s"`
	AltitudeM         float64 `json:"altitude_m"`
	RhoKgM3           float64 `json:"rho_kg_m3"`
	DynamicPressurePa float64 `json:"dynamic_pressure_pa"`
	AlphaDeg          float64 `json:"alpha_deg"`
}

// EffectiveDynamicPressurePa resolves q [Pa] from DynamicPressurePa when > 0,
// or from 0.5 * rho * V^2 otherwise.
func (fc FlightCondition) EffectiveDynamicPressurePa() float64 {
	if isFinite(fc.DynamicPressurePa) && fc.DynamicPressurePa > 0 {
		return fc.DynamicPressurePa
	}
	if !isFinite(fc.AirspeedMS) || fc.AirspeedMS <= 0 {
		return 0
	}
	rho := fc.RhoKgM3
	if !isFinite(rho) || rho <= 0 {
		rho = ISADensityKgM3(fc.AltitudeM)
	}
	return 0.5 * rho * fc.AirspeedMS * fc.AirspeedMS
}

// MixWeights maps the 6-element CommandVector (Roll, Pitch, Yaw, Flaps,
// Airbrake, Throttle) into an effector's unscheduled demand (degrees for
// angular surfaces, [0, 1] for normalized throttle).
type MixWeights struct {
	Roll     float64 `json:"roll"`
	Pitch    float64 `json:"pitch"`
	Yaw      float64 `json:"yaw"`
	Flaps    float64 `json:"flaps"`
	Airbrake float64 `json:"airbrake"`
	Throttle float64 `json:"throttle"`
}

// Dot computes the linear combination w . cmd.
func (w MixWeights) Dot(cmd CommandVector) float64 {
	return w.Roll*cmd.Roll +
		w.Pitch*cmd.Pitch +
		w.Yaw*cmd.Yaw +
		w.Flaps*cmd.Flaps +
		w.Airbrake*cmd.Airbrake +
		w.Throttle*cmd.Throttle
}

// EffectorSpec configures linear mixer weights, mechanical travel stops,
// dynamic-pressure scaling participation, and aerodynamic hinge-moment blowdown
// limits for one physical surface or actuator.
type EffectorSpec struct {
	ID               EffectorID `json:"id"`
	Name             string     `json:"name"`
	Unit             string     `json:"unit"` // "deg" or "norm"
	Weights          MixWeights `json:"weights"`
	MinVal           float64    `json:"min_val"`
	MaxVal           float64    `json:"max_val"`
	ApplyQFeel       bool       `json:"apply_q_feel"`
	MaxHingeMomentNm float64    `json:"max_hinge_moment_nm,omitempty"`
	SurfaceAreaM2    float64    `json:"surface_area_m2,omitempty"`
	SurfaceChordM    float64    `json:"surface_chord_m,omitempty"`
	ChDeltaPerRad    float64    `json:"ch_delta_per_rad,omitempty"`
}

// FlapPitchKnot is one breakpoint (FlapDeg -> ElevatorCompDeg) in a
// piecewise-linear flap-to-elevator pitch-trim compensation curve.
type FlapPitchKnot struct {
	FlapDeg         float64 `json:"flap_deg"`
	ElevatorCompDeg float64 `json:"elevator_comp_deg"`
}

// FlapPitchLaw configures flap-to-elevator pitch-trim compensation via
// piecewise-linear knots, polynomial coefficients c[0] + c[1]*df + c[2]*df^2...,
// or the sum of both when both are populated.
type FlapPitchLaw struct {
	Knots      []FlapPitchKnot `json:"knots,omitempty"`
	PolyCoeffs []float64       `json:"poly_coeffs,omitempty"`
}

// Evaluate computes delta_e_comp [deg] at flap deflection flapDeg [deg].
func (l FlapPitchLaw) Evaluate(flapDeg float64) float64 {
	if !isFinite(flapDeg) {
		return 0
	}
	var total float64
	if len(l.Knots) > 0 {
		total += evalPiecewiseKnots(l.Knots, flapDeg)
	}
	if len(l.PolyCoeffs) > 0 {
		p := 0.0
		for i := len(l.PolyCoeffs) - 1; i >= 0; i-- {
			p = p*flapDeg + l.PolyCoeffs[i]
		}
		total += p
	}
	return total
}

func evalPiecewiseKnots(knots []FlapPitchKnot, x float64) float64 {
	if len(knots) == 0 {
		return 0
	}
	if len(knots) == 1 {
		return knots[0].ElevatorCompDeg
	}
	if x <= knots[0].FlapDeg {
		return knots[0].ElevatorCompDeg
	}
	last := knots[len(knots)-1]
	if x >= last.FlapDeg {
		return last.ElevatorCompDeg
	}
	for i := 0; i < len(knots)-1; i++ {
		x0, x1 := knots[i].FlapDeg, knots[i+1].FlapDeg
		if x <= x1 {
			dx := x1 - x0
			if math.Abs(dx) < 1e-12 {
				return knots[i+1].ElevatorCompDeg
			}
			t := (x - x0) / dx
			return lerp(knots[i].ElevatorCompDeg, knots[i+1].ElevatorCompDeg, t)
		}
	}
	return last.ElevatorCompDeg
}

// ARILaw configures Rudder-Aileron Interconnect feed-forward
// delta_r = k_ari_eff(alpha, q) * delta_a_eff.
type ARILaw struct {
	KARI             float64 `json:"k_ari"`
	AlphaRefDeg      float64 `json:"alpha_ref_deg"`
	AlphaSlopePerDeg float64 `json:"alpha_slope_per_deg"`
	MinAlphaScale    float64 `json:"min_alpha_scale"`
	MaxAlphaScale    float64 `json:"max_alpha_scale"`
	ScheduleWithQ    bool    `json:"schedule_with_q"`
}

// QFeelLaw configures dynamic-pressure gain scheduling:
// scale(q) = clamp((QCornerPa / q)^Exponent, MinGain, 1.0).
type QFeelLaw struct {
	Enabled   bool    `json:"enabled"`
	QCornerPa float64 `json:"q_corner_pa"`
	Exponent  float64 `json:"exponent"`
	MinGain   float64 `json:"min_gain"`
}

// Evaluate computes scale(q) in [MinGain, 1.0].
func (qf QFeelLaw) Evaluate(qPa float64) float64 {
	if !qf.Enabled || !isFinite(qPa) || qPa <= 0 || qf.QCornerPa <= 0 || qPa <= qf.QCornerPa {
		return 1.0
	}
	exp := qf.Exponent
	if !isFinite(exp) || exp <= 0 {
		exp = 1.0
	}
	minG := clampScalar(qf.MinGain, 0.05, 1.0)
	raw := math.Pow(qf.QCornerPa/qPa, exp)
	return clampScalar(raw, minG, 1.0)
}

// MixerConfig holds the full configurable control allocation matrix, nonlinear
// mixing laws, and dynamic-pressure gain schedule.
type MixerConfig struct {
	Effectors           []EffectorSpec `json:"effectors"`
	AileronDifferential float64        `json:"aileron_differential"` // k_diff in [0, 1]: up-going > down-going
	FlapPitch           FlapPitchLaw   `json:"flap_pitch"`
	ARI                 ARILaw         `json:"ari"`
	QFeel               QFeelLaw       `json:"q_feel"`
}

var ErrInvalidMixer = errors.New("flight/fcs: invalid mixer configuration")

// DefaultMixerConfig returns a physically realistic baseline control mixer for
// a conventional civil fixed-wing / tilt-transition aircraft.
//
// Surface sign conventions:
//   - LeftAileron / RightAileron [deg]: + = TE down, - = TE up.
//     Right roll (+Roll) drives LeftAileron + (TE down) and RightAileron - (TE up).
//   - Elevator [deg]: + = TE down (nose down), - = TE up (nose up).
//     Pull back (+Pitch) drives Elevator negative (TE up).
//   - Rudder [deg]: + = yaw-right coordination, - = yaw-left.
//   - Flaps / Spoilers [deg]: [0, MaxVal] deployed.
func DefaultMixerConfig() MixerConfig {
	return MixerConfig{
		AileronDifferential: 0.35,
		FlapPitch: FlapPitchLaw{
			Knots: []FlapPitchKnot{
				{FlapDeg: 0.0, ElevatorCompDeg: 0.0},
				{FlapDeg: 15.0, ElevatorCompDeg: 2.4},
				{FlapDeg: 35.0, ElevatorCompDeg: 5.6},
			},
		},
		ARI: ARILaw{
			KARI:             0.25,
			AlphaRefDeg:      2.0,
			AlphaSlopePerDeg: 0.06,
			MinAlphaScale:    0.60,
			MaxAlphaScale:    2.00,
			ScheduleWithQ:    true,
		},
		QFeel: QFeelLaw{
			Enabled:   true,
			QCornerPa: 1800.0, // ~54 m/s EAS at sea level
			Exponent:  0.85,
			MinGain:   0.20,
		},
		Effectors: []EffectorSpec{
			{
				ID:               EffectorLeftAileron,
				Name:             "Left Aileron",
				Unit:             "deg",
				Weights:          MixWeights{Roll: 22.0},
				MinVal:           -28.0, // TE up limit
				MaxVal:           22.0,  // TE down limit
				ApplyQFeel:       true,
				MaxHingeMomentNm: 260.0,
				SurfaceAreaM2:    0.42,
				SurfaceChordM:    0.32,
				ChDeltaPerRad:    0.48,
			},
			{
				ID:               EffectorRightAileron,
				Name:             "Right Aileron",
				Unit:             "deg",
				Weights:          MixWeights{Roll: -22.0},
				MinVal:           -28.0, // TE up limit
				MaxVal:           22.0,  // TE down limit
				ApplyQFeel:       true,
				MaxHingeMomentNm: 260.0,
				SurfaceAreaM2:    0.42,
				SurfaceChordM:    0.32,
				ChDeltaPerRad:    0.48,
			},
			{
				ID:               EffectorElevator,
				Name:             "Elevator",
				Unit:             "deg",
				Weights:          MixWeights{Pitch: -25.0},
				MinVal:           -26.0, // TE up
				MaxVal:           20.0,  // TE down
				ApplyQFeel:       true,
				MaxHingeMomentNm: 520.0,
				SurfaceAreaM2:    0.95,
				SurfaceChordM:    0.44,
				ChDeltaPerRad:    0.52,
			},
			{
				ID:               EffectorRudder,
				Name:             "Rudder",
				Unit:             "deg",
				Weights:          MixWeights{Yaw: 25.0},
				MinVal:           -26.0,
				MaxVal:           26.0,
				ApplyQFeel:       true,
				MaxHingeMomentNm: 480.0,
				SurfaceAreaM2:    0.88,
				SurfaceChordM:    0.46,
				ChDeltaPerRad:    0.50,
			},
			{
				ID:               EffectorLeftFlap,
				Name:             "Left Flap",
				Unit:             "deg",
				Weights:          MixWeights{Flaps: 35.0},
				MinVal:           0.0,
				MaxVal:           40.0,
				ApplyQFeel:       false,
				MaxHingeMomentNm: 950.0,
				SurfaceAreaM2:    1.10,
				SurfaceChordM:    0.40,
				ChDeltaPerRad:    0.55,
			},
			{
				ID:               EffectorRightFlap,
				Name:             "Right Flap",
				Unit:             "deg",
				Weights:          MixWeights{Flaps: 35.0},
				MinVal:           0.0,
				MaxVal:           40.0,
				ApplyQFeel:       false,
				MaxHingeMomentNm: 950.0,
				SurfaceAreaM2:    1.10,
				SurfaceChordM:    0.40,
				ChDeltaPerRad:    0.55,
			},
			{
				ID:         EffectorLeftSpoiler,
				Name:       "Left Spoiler",
				Unit:       "deg",
				Weights:    MixWeights{Airbrake: 45.0},
				MinVal:     0.0,
				MaxVal:     55.0,
				ApplyQFeel: false,
			},
			{
				ID:         EffectorRightSpoiler,
				Name:       "Right Spoiler",
				Unit:       "deg",
				Weights:    MixWeights{Airbrake: 45.0},
				MinVal:     0.0,
				MaxVal:     55.0,
				ApplyQFeel: false,
			},
			{
				ID:         EffectorLeftElevon,
				Name:       "Left Elevon",
				Unit:       "deg",
				Weights:    MixWeights{Pitch: -20.0, Roll: 16.0},
				MinVal:     -28.0,
				MaxVal:     24.0,
				ApplyQFeel: true,
			},
			{
				ID:         EffectorRightElevon,
				Name:       "Right Elevon",
				Unit:       "deg",
				Weights:    MixWeights{Pitch: -20.0, Roll: -16.0},
				MinVal:     -28.0,
				MaxVal:     24.0,
				ApplyQFeel: true,
			},
			{
				ID:         EffectorThrottle,
				Name:       "Throttle",
				Unit:       "norm",
				Weights:    MixWeights{Throttle: 1.0},
				MinVal:     0.0,
				MaxVal:     1.0,
				ApplyQFeel: false,
			},
		},
	}
}

// Validate checks finite values and physical limits on MixerConfig.
func (cfg MixerConfig) Validate() error {
	if len(cfg.Effectors) == 0 {
		return fmt.Errorf("%w: zero effectors configured", ErrInvalidMixer)
	}
	scalars := []struct {
		name string
		val  float64
	}{
		{"aileron_differential", cfg.AileronDifferential},
		{"ari.k_ari", cfg.ARI.KARI},
		{"ari.alpha_ref_deg", cfg.ARI.AlphaRefDeg},
		{"ari.alpha_slope_per_deg", cfg.ARI.AlphaSlopePerDeg},
		{"ari.min_alpha_scale", cfg.ARI.MinAlphaScale},
		{"ari.max_alpha_scale", cfg.ARI.MaxAlphaScale},
		{"q_feel.q_corner_pa", cfg.QFeel.QCornerPa},
		{"q_feel.exponent", cfg.QFeel.Exponent},
		{"q_feel.min_gain", cfg.QFeel.MinGain},
	}
	for _, s := range scalars {
		if err := checkFinite(s.name, s.val); err != nil {
			return err
		}
	}
	if cfg.AileronDifferential < -0.95 || cfg.AileronDifferential > 1.5 {
		return fmt.Errorf("%w: aileron_differential %.3f outside [-0.95, 1.5]", ErrInvalidMixer, cfg.AileronDifferential)
	}
	if cfg.QFeel.Enabled {
		if cfg.QFeel.QCornerPa <= 0 {
			return fmt.Errorf("%w: q_feel.q_corner_pa %.3f must be > 0", ErrInvalidMixer, cfg.QFeel.QCornerPa)
		}
		if cfg.QFeel.Exponent <= 0 {
			return fmt.Errorf("%w: q_feel.exponent %.3f must be > 0", ErrInvalidMixer, cfg.QFeel.Exponent)
		}
		if cfg.QFeel.MinGain <= 0 || cfg.QFeel.MinGain > 1.0 {
			return fmt.Errorf("%w: q_feel.min_gain %.3f must be in (0, 1]", ErrInvalidMixer, cfg.QFeel.MinGain)
		}
	}
	for i, k := range cfg.FlapPitch.Knots {
		if err := checkFinite("flap_knot_deg", k.FlapDeg); err != nil {
			return err
		}
		if err := checkFinite("flap_knot_comp", k.ElevatorCompDeg); err != nil {
			return err
		}
		if i > 0 && k.FlapDeg < cfg.FlapPitch.Knots[i-1].FlapDeg {
			return fmt.Errorf("%w: flap_pitch knots must be sorted in ascending flap_deg", ErrInvalidMixer)
		}
	}
	for _, c := range cfg.FlapPitch.PolyCoeffs {
		if err := checkFinite("flap_poly_coeff", c); err != nil {
			return err
		}
	}
	for _, ef := range cfg.Effectors {
		if ef.ID == "" {
			return fmt.Errorf("%w: empty effector ID", ErrInvalidMixer)
		}
		vals := []float64{
			ef.Weights.Roll, ef.Weights.Pitch, ef.Weights.Yaw,
			ef.Weights.Flaps, ef.Weights.Airbrake, ef.Weights.Throttle,
			ef.MinVal, ef.MaxVal, ef.MaxHingeMomentNm,
			ef.SurfaceAreaM2, ef.SurfaceChordM, ef.ChDeltaPerRad,
		}
		for _, v := range vals {
			if !isFinite(v) {
				return fmt.Errorf("%w: effector %s has non-finite parameter", ErrNonFinite, ef.ID)
			}
		}
		if ef.MaxVal < ef.MinVal {
			return fmt.Errorf("%w: effector %s max_val %.2f < min_val %.2f", ErrInvalidMixer, ef.ID, ef.MaxVal, ef.MinVal)
		}
	}
	return nil
}

// EffectorState reports one physical effector's raw, scheduled, and clamped
// deflection after mixer evaluation.
type EffectorState struct {
	ID                 EffectorID `json:"id"`
	Name               string     `json:"name"`
	Unit               string     `json:"unit"`
	RawDemand          float64    `json:"raw_demand"`
	ScheduledDemand    float64    `json:"scheduled_demand"`
	FinalOutput        float64    `json:"final_output"`
	MinLimit           float64    `json:"min_limit"`
	MaxLimit           float64    `json:"max_limit"`
	BlowdownLimitDeg   float64    `json:"blowdown_limit_deg,omitempty"`
	MechanicalClamped  bool       `json:"mechanical_clamped"`
	HingeMomentClamped bool       `json:"hinge_moment_clamped"`
}

// MixerOutput aggregates all effector states, intermediate nonlinear law terms,
// and Aperture's 16-slot 6-DOF control vector.
type MixerOutput struct {
	DynamicPressurePa   float64                        `json:"dynamic_pressure_pa"`
	QFeelScale          float64                        `json:"q_feel_scale"`
	EffectiveARIGain    float64                        `json:"effective_ari_gain"`
	ARIRudderOffsetDeg  float64                        `json:"ari_rudder_offset_deg"`
	FlapElevatorCompDeg float64                        `json:"flap_elevator_comp_deg"`
	LeftAileronDeg      float64                        `json:"left_aileron_deg"`
	RightAileronDeg     float64                        `json:"right_aileron_deg"`
	ElevatorDeg         float64                        `json:"elevator_deg"`
	RudderDeg           float64                        `json:"rudder_deg"`
	LeftFlapDeg         float64                        `json:"left_flap_deg"`
	RightFlapDeg        float64                        `json:"right_flap_deg"`
	LeftSpoilerDeg      float64                        `json:"left_spoiler_deg"`
	RightSpoilerDeg     float64                        `json:"right_spoiler_deg"`
	LeftElevonDeg       float64                        `json:"left_elevon_deg"`
	RightElevonDeg      float64                        `json:"right_elevon_deg"`
	ThrottleOutput      float64                        `json:"throttle_output"`
	Effectors           []EffectorState                `json:"effectors"`
	ControlSlots        [model.NumControlSlots]float64 `json:"control_slots"`
}

// UpGoingAileronMagDeg returns the magnitude [deg] of whichever aileron is
// deflected trailing-edge-up (< 0), or 0 when neither is up-going.
func (o MixerOutput) UpGoingAileronMagDeg() float64 {
	var up float64
	if o.LeftAileronDeg < 0 {
		up = math.Max(up, -o.LeftAileronDeg)
	}
	if o.RightAileronDeg < 0 {
		up = math.Max(up, -o.RightAileronDeg)
	}
	return up
}

// DownGoingAileronMagDeg returns the magnitude [deg] of whichever aileron is
// deflected trailing-edge-down (> 0), or 0 when neither is down-going.
func (o MixerOutput) DownGoingAileronMagDeg() float64 {
	var dn float64
	if o.LeftAileronDeg > 0 {
		dn = math.Max(dn, o.LeftAileronDeg)
	}
	if o.RightAileronDeg > 0 {
		dn = math.Max(dn, o.RightAileronDeg)
	}
	return dn
}

func clampScalar(v, lo, hi float64) float64 {
	if lo > hi {
		lo, hi = hi, lo
	}
	if math.IsNaN(v) {
		if lo > 0 {
			return lo
		}
		if hi < 0 {
			return hi
		}
		return 0
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func applyAileronDifferential(deg, kDiff float64) float64 {
	if math.Abs(kDiff) < 1e-12 || math.Abs(deg) < 1e-12 {
		return deg
	}
	// Negative deflection = trailing-edge UP; positive deflection = trailing-edge DOWN.
	// When kDiff > 0, up-going magnitude exceeds down-going magnitude to counter adverse yaw.
	if deg < 0 {
		return deg * (1.0 + 0.35*kDiff)
	}
	denom := 1.0 + 0.65*kDiff
	if denom < 0.15 {
		denom = 0.15
	}
	return deg / denom
}

// EvaluateARIGain computes the scheduled Rudder-Aileron Interconnect gain at
// angle of attack alphaDeg and dynamic pressure qPa.
func (cfg MixerConfig) EvaluateARIGain(alphaDeg, qPa float64) float64 {
	alphaScale := 1.0 + cfg.ARI.AlphaSlopePerDeg*(alphaDeg-cfg.ARI.AlphaRefDeg)
	lo, hi := cfg.ARI.MinAlphaScale, cfg.ARI.MaxAlphaScale
	if lo <= 0 && hi <= 0 {
		lo, hi = 0.5, 2.0
	} else if hi < lo {
		hi = lo
	}
	alphaScale = clampScalar(alphaScale, lo, hi)
	qScale := 1.0
	if cfg.ARI.ScheduleWithQ {
		qScale = cfg.QFeel.Evaluate(qPa)
	}
	return cfg.ARI.KARI * alphaScale * qScale
}

func clampEffector(spec EffectorSpec, demand, qPa float64) EffectorState {
	st := EffectorState{
		ID:              spec.ID,
		Name:            spec.Name,
		Unit:            spec.Unit,
		ScheduledDemand: demand,
		MinLimit:        spec.MinVal,
		MaxLimit:        spec.MaxVal,
	}
	val := demand

	// Aerodynamic hinge-moment blowdown limit: |H| = q * S * c * |Ch_delta| * |delta_rad| <= H_max.
	if spec.Unit == "deg" && spec.MaxHingeMomentNm > 0 && qPa > 1e-6 &&
		spec.SurfaceAreaM2 > 0 && spec.SurfaceChordM > 0 && math.Abs(spec.ChDeltaPerRad) > 1e-6 {
		denom := qPa * spec.SurfaceAreaM2 * spec.SurfaceChordM * math.Abs(spec.ChDeltaPerRad)
		maxRad := spec.MaxHingeMomentNm / denom
		maxDeg := maxRad * 180.0 / math.Pi
		st.BlowdownLimitDeg = maxDeg
		if math.Abs(val) > maxDeg {
			val = math.Copysign(maxDeg, val)
			st.HingeMomentClamped = true
		}
	}

	if val < spec.MinVal {
		val = spec.MinVal
		st.MechanicalClamped = true
	} else if val > spec.MaxVal {
		val = spec.MaxVal
		st.MechanicalClamped = true
	}
	st.FinalOutput = val
	return st
}

// EvaluateMixer maps pilot/autopilot CommandVector, FlightCondition, and an
// optional active PhaseSchedule into physical effector deflections and 6-DOF
// ControlSlots.
func EvaluateMixer(
	cfg MixerConfig,
	cmd CommandVector,
	cond FlightCondition,
	phase *PhaseSchedule,
) (MixerOutput, error) {
	if err := cfg.Validate(); err != nil {
		return MixerOutput{}, err
	}
	inputs := []struct {
		name string
		val  float64
	}{
		{"cmd.roll", cmd.Roll},
		{"cmd.pitch", cmd.Pitch},
		{"cmd.yaw", cmd.Yaw},
		{"cmd.flaps", cmd.Flaps},
		{"cmd.airbrake", cmd.Airbrake},
		{"cmd.throttle", cmd.Throttle},
		{"cond.airspeed_m_s", cond.AirspeedMS},
		{"cond.altitude_m", cond.AltitudeM},
		{"cond.rho_kg_m3", cond.RhoKgM3},
		{"cond.dynamic_pressure_pa", cond.DynamicPressurePa},
		{"cond.alpha_deg", cond.AlphaDeg},
	}
	for _, in := range inputs {
		if err := checkFinite(in.name, in.val); err != nil {
			return MixerOutput{}, err
		}
	}
	if phase != nil {
		if err := ValidatePhaseSchedule(*phase); err != nil {
			return MixerOutput{}, err
		}
	}

	clampedCmd := CommandVector{
		Roll:     clampScalar(cmd.Roll, -1.0, 1.0),
		Pitch:    clampScalar(cmd.Pitch, -1.0, 1.0),
		Yaw:      clampScalar(cmd.Yaw, -1.0, 1.0),
		Flaps:    clampScalar(cmd.Flaps, 0.0, 1.0),
		Airbrake: clampScalar(cmd.Airbrake, 0.0, 1.0),
		Throttle: clampScalar(cmd.Throttle, 0.0, 1.0),
	}

	qPa := cond.EffectiveDynamicPressurePa()
	if qPa <= 0 && phase != nil {
		qPa = phase.EffectiveDynamicPressurePa()
	}
	alphaDeg := cond.AlphaDeg
	if alphaDeg == 0 && phase != nil {
		alphaDeg = phase.Trim.AlphaTrimDeg
	}
	qScale := cfg.QFeel.Evaluate(qPa)

	// Index effectors by ID while preserving slice ordering.
	specByID := make(map[EffectorID]EffectorSpec, len(cfg.Effectors))
	rawByID := make(map[EffectorID]float64, len(cfg.Effectors))
	schedByID := make(map[EffectorID]float64, len(cfg.Effectors))

	for _, ef := range cfg.Effectors {
		specByID[ef.ID] = ef
		raw := ef.Weights.Dot(clampedCmd)
		// Add phase baselines before clamping.
		if phase != nil {
			switch ef.ID {
			case EffectorLeftFlap, EffectorRightFlap:
				raw = math.Max(raw, phase.FlapDeflectDeg)
			case EffectorElevator, EffectorLeftElevon, EffectorRightElevon:
				raw += phase.Trim.ElevatorTrimDeg
			case EffectorThrottle:
				if clampedCmd.Throttle == 0 && phase.Trim.ThrottleTrim > 0 {
					raw = phase.Trim.ThrottleTrim
				}
			}
		}
		rawByID[ef.ID] = raw
		sched := raw
		if ef.ApplyQFeel {
			// Apply Q-feel scaling to pilot dynamic stick authority while keeping phase trim intact.
			stickPart := ef.Weights.Dot(clampedCmd) * qScale
			trimPart := raw - ef.Weights.Dot(clampedCmd)
			sched = stickPart + trimPart
		}
		schedByID[ef.ID] = sched
	}

	// 1. Aileron Differential on Left/Right Ailerons (and roll part of Elevons).
	if _, ok := specByID[EffectorLeftAileron]; ok {
		schedByID[EffectorLeftAileron] = applyAileronDifferential(schedByID[EffectorLeftAileron], cfg.AileronDifferential)
	}
	if _, ok := specByID[EffectorRightAileron]; ok {
		schedByID[EffectorRightAileron] = applyAileronDifferential(schedByID[EffectorRightAileron], cfg.AileronDifferential)
	}

	// Evaluate flaps first so Flap-to-Elevator compensation sees actual clamped flap angle.
	var flapAvgDeg float64
	var flapCount int
	for _, fid := range []EffectorID{EffectorLeftFlap, EffectorRightFlap} {
		if sp, ok := specByID[fid]; ok {
			st := clampEffector(sp, schedByID[fid], qPa)
			flapAvgDeg += st.FinalOutput
			flapCount++
		}
	}
	if flapCount > 0 {
		flapAvgDeg /= float64(flapCount)
	} else if phase != nil {
		flapAvgDeg = phase.FlapDeflectDeg
	}

	// 2. Flap-to-Elevator Pitch-Trim Compensation.
	flapCompDeg := cfg.FlapPitch.Evaluate(flapAvgDeg)
	if _, ok := specByID[EffectorElevator]; ok {
		schedByID[EffectorElevator] += flapCompDeg
	}
	for _, eid := range []EffectorID{EffectorLeftElevon, EffectorRightElevon} {
		if _, ok := specByID[eid]; ok {
			schedByID[eid] += flapCompDeg
		}
	}

	// Clamp ailerons first so ARI uses actual scheduled/clamped roll deflection.
	var leftAilFinal, rightAilFinal float64
	if sp, ok := specByID[EffectorLeftAileron]; ok {
		leftAilFinal = clampEffector(sp, schedByID[EffectorLeftAileron], qPa).FinalOutput
	}
	if sp, ok := specByID[EffectorRightAileron]; ok {
		rightAilFinal = clampEffector(sp, schedByID[EffectorRightAileron], qPa).FinalOutput
	}

	// 3. Rudder-Aileron Interconnect (ARI).
	ariGain := cfg.EvaluateARIGain(alphaDeg, qPa)
	effectiveAilDeg := 0.5 * (leftAilFinal - rightAilFinal)
	ariRudderDeg := ariGain * effectiveAilDeg
	if _, ok := specByID[EffectorRudder]; ok {
		schedByID[EffectorRudder] += ariRudderDeg
	}

	// 4. Final clamping & state assembly across all effectors.
	out := MixerOutput{
		DynamicPressurePa:   qPa,
		QFeelScale:          qScale,
		EffectiveARIGain:    ariGain,
		ARIRudderOffsetDeg:  ariRudderDeg,
		FlapElevatorCompDeg: flapCompDeg,
		Effectors:           make([]EffectorState, 0, len(cfg.Effectors)),
	}

	for _, ef := range cfg.Effectors {
		st := clampEffector(ef, schedByID[ef.ID], qPa)
		st.RawDemand = rawByID[ef.ID]
		out.Effectors = append(out.Effectors, st)

		switch ef.ID {
		case EffectorLeftAileron:
			out.LeftAileronDeg = st.FinalOutput
		case EffectorRightAileron:
			out.RightAileronDeg = st.FinalOutput
		case EffectorElevator:
			out.ElevatorDeg = st.FinalOutput
		case EffectorRudder:
			out.RudderDeg = st.FinalOutput
		case EffectorLeftFlap:
			out.LeftFlapDeg = st.FinalOutput
		case EffectorRightFlap:
			out.RightFlapDeg = st.FinalOutput
		case EffectorLeftSpoiler:
			out.LeftSpoilerDeg = st.FinalOutput
		case EffectorRightSpoiler:
			out.RightSpoilerDeg = st.FinalOutput
		case EffectorLeftElevon:
			out.LeftElevonDeg = st.FinalOutput
		case EffectorRightElevon:
			out.RightElevonDeg = st.FinalOutput
		case EffectorThrottle:
			out.ThrottleOutput = st.FinalOutput
		}
	}

	// Map physical surface outputs into Aperture's 16-slot 6-DOF ControlSlots (radians / [0,1]).
	const deg2rad = math.Pi / 180.0
	out.ControlSlots[model.SlotElevator] = out.ElevatorDeg * deg2rad
	// Aperture SlotAileron: + right TE down / left TE up; here +Roll has left TE down (+), right TE up (-).
	out.ControlSlots[model.SlotAileron] = 0.5 * (out.RightAileronDeg - out.LeftAileronDeg) * deg2rad
	// Aperture SlotRudder: + TE left; our +RudderDeg is nose-right (TE right), so negate for SlotRudder.
	out.ControlSlots[model.SlotRudder] = -out.RudderDeg * deg2rad
	out.ControlSlots[model.SlotFlap] = 0.5 * (out.LeftFlapDeg + out.RightFlapDeg) * deg2rad
	out.ControlSlots[model.SlotLeftElevon] = out.LeftElevonDeg * deg2rad
	out.ControlSlots[model.SlotRightElevon] = out.RightElevonDeg * deg2rad
	if sp, ok := specByID[EffectorLeftSpoiler]; ok && sp.MaxVal > 0 {
		out.ControlSlots[model.SlotLeftSpoiler] = clampScalar(out.LeftSpoilerDeg/sp.MaxVal, 0, 1)
	}
	if sp, ok := specByID[EffectorRightSpoiler]; ok && sp.MaxVal > 0 {
		out.ControlSlots[model.SlotRightSpoiler] = clampScalar(out.RightSpoilerDeg/sp.MaxVal, 0, 1)
	}
	out.ControlSlots[model.SlotSpeedbrake] = 0.5 * (out.ControlSlots[model.SlotLeftSpoiler] + out.ControlSlots[model.SlotRightSpoiler])
	if phase != nil {
		out.ControlSlots[model.SlotSlat] = phase.SlatDeflectDeg * deg2rad
		out.ControlSlots[model.SlotGear] = phase.EffectiveGearFrac()
	}

	return out, nil
}

// SortedKnots returns a sorted copy of knots by ascending FlapDeg.
func SortedKnots(knots []FlapPitchKnot) []FlapPitchKnot {
	cp := append([]FlapPitchKnot(nil), knots...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].FlapDeg < cp[j].FlapDeg })
	return cp
}
