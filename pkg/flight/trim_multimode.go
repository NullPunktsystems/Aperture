package flight

import (
	"errors"
	"fmt"
	"math"
	"math/rand"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// TrimCrosswind trims the aircraft in steady crosswind approach/cruise using
// coordinated wing-low sideslip or crab angle.
const TrimCrosswind TrimMode = "crosswind"

// MultiModeTrimRequest extends TrimRequest with crosswind speed for #133.
type MultiModeTrimRequest struct {
	Mode        TrimMode `json:"mode"`
	TAS         float64  `json:"tas_m_s"`
	AltM        float64  `json:"alt_m"`
	GammaRad    float64  `json:"gamma_rad"`
	BankPhiRad  float64  `json:"bank_phi_rad"`
	CrosswindMS float64  `json:"crosswind_m_s"`
}

// MultiModeTrimResult augments TrimResult with derived flight-path & crosswind metrics.
type MultiModeTrimResult struct {
	Mode          TrimMode    `json:"mode"`
	Trim          *TrimResult `json:"trim"`
	LoadFactorNz  float64     `json:"load_factor_nz"`
	TurnRateRadS  float64     `json:"turn_rate_rad_s"`
	ClimbRateMS   float64     `json:"climb_rate_m_s"`
	CrabAngleRad  float64     `json:"crab_angle_rad"`
	CrosswindMS   float64     `json:"crosswind_m_s"`
}

// MultiModeTrimSuite bundles Level, Climb, Banked Turn, and Crosswind trim solutions.
type MultiModeTrimSuite struct {
	Level     *MultiModeTrimResult `json:"level"`
	Climb     *MultiModeTrimResult `json:"climb"`
	Turn      *MultiModeTrimResult `json:"turn"`
	Crosswind *MultiModeTrimResult `json:"crosswind"`
}

// SolveMultiModeTrim solves Level, Climb, Banked Turn, or Crosswind nonlinear 6-DOF trim.
func SolveMultiModeTrim(ac *Aircraft6DOF, req MultiModeTrimRequest) (*MultiModeTrimResult, error) {
	if ac == nil {
		return nil, errors.New("flight: aircraft model is nil")
	}
	for _, v := range []float64{req.TAS, req.AltM, req.GammaRad, req.BankPhiRad, req.CrosswindMS} {
		if !isFinite(v) {
			return nil, errors.New("flight: non-finite MultiModeTrimRequest parameter")
		}
	}
	if req.TAS <= 1.0 {
		return nil, errors.New("flight: trim TAS must be > 1 m/s")
	}

	baseReq := TrimRequest{
		Mode:       req.Mode,
		TAS:        req.TAS,
		AltM:       req.AltM,
		GammaRad:   req.GammaRad,
		BankPhiRad: req.BankPhiRad,
	}
	crabRad := 0.0
	switch req.Mode {
	case "", TrimLevelCruise:
		baseReq.Mode = TrimLevelCruise
		baseReq.GammaRad = 0
		baseReq.BankPhiRad = 0
	case TrimClimbDescent:
		baseReq.BankPhiRad = 0
	case TrimSteadyTurn:
		// Keep requested bank and optional climb angle.
	case TrimCrosswind:
		if math.Abs(req.CrosswindMS) >= 0.75*req.TAS {
			return nil, fmt.Errorf("flight: crosswind %.1f m/s exceeds 75%% of TAS %.1f m/s", req.CrosswindMS, req.TAS)
		}
		crabRad = math.Atan2(req.CrosswindMS, req.TAS)
		betaTarget := crabRad
		if betaTarget > 0.35 {
			betaTarget = 0.35
		} else if betaTarget < -0.35 {
			betaTarget = -0.35
		}
		baseReq.Mode = TrimSteadySideslip
		baseReq.BetaRad = betaTarget
	default:
		// Delegate any other supported TrimMode directly.
	}

	res, err := SolveTrim(ac, baseReq)
	if err != nil {
		return nil, err
	}

	nz := 1.0
	turnRate := 0.0
	if req.Mode == TrimSteadyTurn {
		cPhi := math.Max(0.1, math.Cos(res.PhiRad))
		nz = 1.0 / cPhi
		turnRate = 9.80665 * math.Tan(res.PhiRad) / req.TAS
	}
	roc := req.TAS * math.Sin(baseReq.GammaRad)

	return &MultiModeTrimResult{
		Mode:         req.Mode,
		Trim:         res,
		LoadFactorNz: nz,
		TurnRateRadS: turnRate,
		ClimbRateMS:  roc,
		CrabAngleRad: crabRad,
		CrosswindMS:  req.CrosswindMS,
	}, nil
}

// SolveAllTrimModes computes Level, Climb, Banked Turn, and Crosswind trim solutions in one batch.
func SolveAllTrimModes(ac *Aircraft6DOF, tas, altM, climbGammaRad, bankPhiRad, crosswindMS float64) (*MultiModeTrimSuite, error) {
	level, err := SolveMultiModeTrim(ac, MultiModeTrimRequest{Mode: TrimLevelCruise, TAS: tas, AltM: altM})
	if err != nil {
		return nil, fmt.Errorf("level trim: %w", err)
	}
	climb, err := SolveMultiModeTrim(ac, MultiModeTrimRequest{Mode: TrimClimbDescent, TAS: tas, AltM: altM, GammaRad: climbGammaRad})
	if err != nil {
		return nil, fmt.Errorf("climb trim: %w", err)
	}
	turn, err := SolveMultiModeTrim(ac, MultiModeTrimRequest{Mode: TrimSteadyTurn, TAS: tas, AltM: altM, BankPhiRad: bankPhiRad})
	if err != nil {
		return nil, fmt.Errorf("turn trim: %w", err)
	}
	xwind, err := SolveMultiModeTrim(ac, MultiModeTrimRequest{Mode: TrimCrosswind, TAS: tas, AltM: altM, CrosswindMS: crosswindMS})
	if err != nil {
		return nil, fmt.Errorf("crosswind trim: %w", err)
	}
	return &MultiModeTrimSuite{
		Level:     level,
		Climb:     climb,
		Turn:      turn,
		Crosswind: xwind,
	}, nil
}

// DrydenSeverity selects standard continuous turbulence intensity levels.
type DrydenSeverity string

const (
	DrydenLight    DrydenSeverity = "light"
	DrydenModerate DrydenSeverity = "moderate"
	DrydenSevere   DrydenSeverity = "severe"
)

// DrydenConfig configures a discrete-time Dryden atmospheric turbulence filter.
type DrydenConfig struct {
	Severity  DrydenSeverity `json:"severity"`
	W20MS     float64        `json:"w20_m_s"`    // Wind speed at 20 ft AGL [m/s]; <=0 uses Severity preset
	AltAGLM   float64        `json:"alt_agl_m"`  // Altitude AGL [m] for scale lengths
	TAS       float64        `json:"tas_m_s"`    // Reference airspeed [m/s]
	WingspanM float64        `json:"wingspan_m"` // Wingspan [m] for rotational gust filtering
	Seed      int64          `json:"seed"`
}

// DrydenTurbulence implements a deterministic first-order Dryden forming filter
// and satisfies AtmoProvider for direct 6-DOF gust coupling.
type DrydenTurbulence struct {
	base    AtmoProvider
	cfg     DrydenConfig
	rng     *rand.Rand
	lu, lv, lw       float64
	sigU, sigV, sigW float64
	uG, vG, wG       float64
	pG, qG, rG       float64
	lastT            float64
	hasLastT         bool
}

// NewDrydenTurbulence constructs a deterministic Dryden turbulence generator.
func NewDrydenTurbulence(base AtmoProvider, cfg DrydenConfig) *DrydenTurbulence {
	if base == nil {
		base = StandardAtmo{}
	}
	w20 := cfg.W20MS
	if !isFinite(w20) || w20 <= 0 {
		switch cfg.Severity {
		case DrydenSevere:
			w20 = 23.15 // 45 kt
		case DrydenModerate:
			w20 = 15.43 // 30 kt
		default:
			w20 = 7.72 // 15 kt
		}
	}
	alt := math.Max(10.0, cfg.AltAGLM)
	if !isFinite(alt) {
		alt = 300.0
	}
	tas := cfg.TAS
	if !isFinite(tas) || tas < 5.0 {
		tas = 50.0
	}
	span := cfg.WingspanM
	if !isFinite(span) || span < 0.5 {
		span = 10.0
	}
	seed := cfg.Seed
	if seed == 0 {
		seed = 1337
	}

	// Low/medium altitude Dryden scale lengths & intensities (SI conversion from standard ft formulas).
	hFt := math.Max(30.0, alt*3.28084)
	var luFt, lwFt, sigW float64
	if hFt < 1000.0 {
		lwFt = hFt
		luFt = hFt / math.Pow(0.177+0.000823*hFt, 1.2)
		sigW = 0.1 * w20
	} else {
		lwFt = 1750.0
		luFt = 1750.0
		sigW = 0.1 * w20 * math.Max(0.4, 1.0-(hFt-1000.0)/40000.0)
	}
	lu := math.Max(15.0, luFt*0.3048)
	lw := math.Max(10.0, lwFt*0.3048)
	sigU := sigW / math.Pow(0.177+0.000823*math.Min(hFt, 1000.0), 0.4)
	if !isFinite(sigU) || sigU <= 0 {
		sigU = sigW
	}

	cfg.W20MS = w20
	cfg.AltAGLM = alt
	cfg.TAS = tas
	cfg.WingspanM = span
	cfg.Seed = seed

	return &DrydenTurbulence{
		base: base,
		cfg:  cfg,
		rng:  rand.New(rand.NewSource(seed)),
		lu:   lu,
		lv:   lu,
		lw:   lw,
		sigU: sigU,
		sigV: sigU,
		sigW: sigW,
	}
}

// Sample delegates ambient ISA properties to the wrapped AtmoProvider.
func (d *DrydenTurbulence) Sample(altGeom float64) AtmoState {
	return d.base.Sample(altGeom)
}

// Step advances the Dryden forming filters by dt seconds and returns the current WindSample.
func (d *DrydenTurbulence) Step(dt float64) WindSample {
	if !isFinite(dt) || dt <= 0 {
		dt = 0.01
	}
	if dt > 0.25 {
		dt = 0.25
	}
	v := math.Max(5.0, d.cfg.TAS)
	// Exact Ornstein-Uhlenbeck discretization for first-order Dryden transfer function:
	// x_{k+1} = a * x_k + sigma * sqrt(1 - a^2) * N(0,1), a = exp(-dt / tau)
	stepOU := func(prev, tau, sigma float64) float64 {
		a := math.Exp(-dt / math.Max(1e-3, tau))
		return a*prev + sigma*math.Sqrt(math.Max(0, 1.0-a*a))*d.rng.NormFloat64()
	}
	tauU := d.lu / v
	tauV := d.lv / v
	tauW := d.lw / v

	prevV, prevW := d.vG, d.wG
	d.uG = stepOU(d.uG, tauU, d.sigU)
	d.vG = stepOU(d.vG, tauV, d.sigV)
	d.wG = stepOU(d.wG, tauW, d.sigW)

	// Rotational gust rates approximated from span-filtered spatial gradients.
	tauP := math.Max(0.05, d.cfg.WingspanM/(2.0*v))
	sigP := d.sigW / math.Max(1.0, math.Pow(d.lw*d.cfg.WingspanM, 0.5))
	d.pG = stepOU(d.pG, tauP, sigP)
	d.qG = (d.wG - prevW) / (v * dt)
	d.rG = -(d.vG - prevV) / (v * dt)

	// Clamp gust rates to physically bounded values.
	d.qG = clampFlight(d.qG, -0.5, 0.5)
	d.rG = clampFlight(d.rG, -0.5, 0.5)

	return WindSample{
		WindNED:       math3d.Vec3{X: d.uG, Y: d.vG, Z: d.wG},
		GustRatesBody: math3d.Vec3{X: d.pG, Y: d.qG, Z: d.rG},
	}
}

// Wind satisfies AtmoProvider by stepping deterministically when time advances.
func (d *DrydenTurbulence) Wind(t, altAGL, tas, span float64) WindSample {
	if !d.hasLastT || t > d.lastT+1e-6 {
		dt := 0.01
		if d.hasLastT {
			dt = t - d.lastT
		}
		d.lastT = t
		d.hasLastT = true
		return d.Step(dt)
	}
	return WindSample{
		WindNED:       math3d.Vec3{X: d.uG, Y: d.vG, Z: d.wG},
		GustRatesBody: math3d.Vec3{X: d.pG, Y: d.qG, Z: d.rG},
	}
}

// ExcitationKind selects the open-loop test excitation waveform.
type ExcitationKind string

const (
	Excitation3211           ExcitationKind = "3211"
	ExcitationDoublet        ExcitationKind = "doublet"
	ExcitationDryden         ExcitationKind = "dryden"
	Excitation3211WithDryden ExcitationKind = "3211_dryden"
)

// ResponseSimConfig configures a time-domain dynamic response simulation (#133).
type ResponseSimConfig struct {
	Excitation   ExcitationKind `json:"excitation"`
	Axis         string         `json:"axis"` // "pitch", "roll", "yaw"
	AmplitudeRad float64        `json:"amplitude_rad"`
	UnitStepS    float64        `json:"unit_step_s"`
	StartTimeS   float64        `json:"start_time_s"`
	DurationS    float64        `json:"duration_s"`
	DtS          float64        `json:"dt_s"`
	Dryden       *DrydenConfig  `json:"dryden,omitempty"`
}

// ResponseTrace holds plot-ready time-domain flight response series.
type ResponseTrace struct {
	TimeS            []float64 `json:"time_s"`
	InputRad         []float64 `json:"input_rad"`
	AlphaDeg         []float64 `json:"alpha_deg"`
	BetaDeg          []float64 `json:"beta_deg"`
	PitchDeg         []float64 `json:"pitch_deg"`
	RollDeg          []float64 `json:"roll_deg"`
	YawDeg           []float64 `json:"yaw_deg"`
	PitchRateDegS    []float64 `json:"pitch_rate_deg_s"`
	RollRateDegS     []float64 `json:"roll_rate_deg_s"`
	YawRateDegS      []float64 `json:"yaw_rate_deg_s"`
	Nz               []float64 `json:"nz"`
	AirspeedMS       []float64 `json:"airspeed_m_s"`
	GustWMS          []float64 `json:"gust_w_m_s"`
	PeakAlphaDeg     float64   `json:"peak_alpha_deg"`
	PeakNz           float64   `json:"peak_nz"`
	RMSPitchRateDegS float64   `json:"rms_pitch_rate_deg_s"`
	RMSRollRateDegS  float64   `json:"rms_roll_rate_deg_s"`
}

// Eval3211 evaluates the canonical 3-2-1-1 multi-step system identification waveform:
// +A on [0, 3T), -A on [3T, 5T), +A on [5T, 6T), -A on [6T, 7T), 0 elsewhere.
func Eval3211(t, tStart, unitStepS, amplitude float64) float64 {
	if !isFinite(t) || !isFinite(tStart) || !isFinite(unitStepS) || !isFinite(amplitude) || unitStepS <= 0 {
		return 0
	}
	tau := t - tStart
	if tau < 0 {
		return 0
	}
	switch {
	case tau < 3.0*unitStepS:
		return amplitude
	case tau < 5.0*unitStepS:
		return -amplitude
	case tau < 6.0*unitStepS:
		return amplitude
	case tau < 7.0*unitStepS:
		return -amplitude
	default:
		return 0
	}
}

// EvalDoublet evaluates a symmetric +A / -A doublet of pulse width unitStepS.
func EvalDoublet(t, tStart, unitStepS, amplitude float64) float64 {
	if !isFinite(t) || !isFinite(tStart) || !isFinite(unitStepS) || !isFinite(amplitude) || unitStepS <= 0 {
		return 0
	}
	tau := t - tStart
	if tau < 0 {
		return 0
	}
	if tau < unitStepS {
		return amplitude
	}
	if tau < 2.0*unitStepS {
		return -amplitude
	}
	return 0
}

// SimulateResponse integrates the 6-DOF aircraft from a trimmed equilibrium under
// 3-2-1-1 / doublet pilot excitation and/or Dryden atmospheric turbulence.
func SimulateResponse(ac *Aircraft6DOF, trim *TrimResult, cfg ResponseSimConfig) (*ResponseTrace, error) {
	if ac == nil || trim == nil {
		return nil, errors.New("flight: nil aircraft or trim result")
	}
	for _, v := range []float64{cfg.AmplitudeRad, cfg.UnitStepS, cfg.StartTimeS, cfg.DurationS, cfg.DtS} {
		if !isFinite(v) {
			return nil, errors.New("flight: non-finite ResponseSimConfig parameter")
		}
	}
	if cfg.Excitation == "" {
		cfg.Excitation = Excitation3211
	}
	if cfg.Axis == "" {
		cfg.Axis = "pitch"
	}
	if cfg.AmplitudeRad == 0 {
		cfg.AmplitudeRad = 0.035 // ~2 deg
	}
	if cfg.UnitStepS <= 0 {
		cfg.UnitStepS = 0.35
	}
	if cfg.StartTimeS < 0 {
		cfg.StartTimeS = 0.5
	}
	if cfg.DurationS <= 0 {
		cfg.DurationS = 8.0
	}
	if cfg.DurationS > 120.0 {
		cfg.DurationS = 120.0
	}
	if cfg.DtS <= 0 {
		cfg.DtS = 0.01
	}
	if cfg.DtS < 0.001 {
		cfg.DtS = 0.001
	} else if cfg.DtS > 0.05 {
		cfg.DtS = 0.05
	}

	// Shallow-copy Aircraft6DOF so scratch buffers and turbulence provider never race with caller.
	simAC := *ac
	var dryden *DrydenTurbulence
	if cfg.Excitation == ExcitationDryden || cfg.Excitation == Excitation3211WithDryden {
		var dCfg DrydenConfig
		if cfg.Dryden != nil {
			dCfg = *cfg.Dryden
		} else {
			dCfg = DrydenConfig{
				Severity: DrydenModerate,
				AltAGLM:  math.Max(100.0, trim.State.AltM),
				TAS:      math.Max(15.0, trim.State.VelBody.Norm()),
			}
		}
		dryden = NewDrydenTurbulence(simAC.Atmo, dCfg)
		simAC.Atmo = dryden
	}

	nSteps := int(math.Ceil(cfg.DurationS/cfg.DtS)) + 1
	trace := &ResponseTrace{
		TimeS:         make([]float64, 0, nSteps),
		InputRad:      make([]float64, 0, nSteps),
		AlphaDeg:      make([]float64, 0, nSteps),
		BetaDeg:       make([]float64, 0, nSteps),
		PitchDeg:      make([]float64, 0, nSteps),
		RollDeg:       make([]float64, 0, nSteps),
		YawDeg:        make([]float64, 0, nSteps),
		PitchRateDegS: make([]float64, 0, nSteps),
		RollRateDegS:  make([]float64, 0, nSteps),
		YawRateDegS:   make([]float64, 0, nSteps),
		Nz:            make([]float64, 0, nSteps),
		AirspeedMS:    make([]float64, 0, nSteps),
		GustWMS:       make([]float64, 0, nSteps),
	}

	st := trim.State
	st.TimeS = 0
	const rad2deg = 180.0 / math.Pi
	var sumQ2, sumP2 float64

	for k := 0; k < nSteps; k++ {
		t := float64(k) * cfg.DtS
		var delta float64
		switch cfg.Excitation {
		case Excitation3211, Excitation3211WithDryden:
			delta = Eval3211(t, cfg.StartTimeS, cfg.UnitStepS, cfg.AmplitudeRad)
		case ExcitationDoublet:
			delta = EvalDoublet(t, cfg.StartTimeS, cfg.UnitStepS, cfg.AmplitudeRad)
		}

		inp := trim.Input
		switch cfg.Axis {
		case "roll":
			inp.Controls[model.SlotAileron] += delta
		case "yaw":
			inp.Controls[model.SlotRudder] += delta
		default:
			inp.Controls[model.SlotElevator] += delta
			inp.Controls[model.SlotLeftElevon] += delta
			inp.Controls[model.SlotRightElevon] += delta
		}

		if k > 0 {
			simAC.StepRK4(&st, &inp, cfg.DtS)
		} else {
			_ = simAC.EvaluateDeriv(&st, &inp, 0)
		}

		phi, theta, psi := st.Quat.ToEulerZYX()
		alphaDeg := simAC.LastAoA * rad2deg
		betaDeg := simAC.LastBet * rad2deg
		qDeg := st.OmegaBody.Y * rad2deg
		pDeg := st.OmegaBody.X * rad2deg
		rDeg := st.OmegaBody.Z * rad2deg
		nz := simAC.LastNz
		if !isFinite(nz) {
			nz = 1.0
		}
		gustW := 0.0
		if dryden != nil {
			gustW = dryden.wG
		}

		trace.TimeS = append(trace.TimeS, t)
		trace.InputRad = append(trace.InputRad, delta)
		trace.AlphaDeg = append(trace.AlphaDeg, alphaDeg)
		trace.BetaDeg = append(trace.BetaDeg, betaDeg)
		trace.PitchDeg = append(trace.PitchDeg, theta*rad2deg)
		trace.RollDeg = append(trace.RollDeg, phi*rad2deg)
		trace.YawDeg = append(trace.YawDeg, psi*rad2deg)
		trace.PitchRateDegS = append(trace.PitchRateDegS, qDeg)
		trace.RollRateDegS = append(trace.RollRateDegS, pDeg)
		trace.YawRateDegS = append(trace.YawRateDegS, rDeg)
		trace.Nz = append(trace.Nz, nz)
		trace.AirspeedMS = append(trace.AirspeedMS, simAC.LastTas)
		trace.GustWMS = append(trace.GustWMS, gustW)

		if math.Abs(alphaDeg) > trace.PeakAlphaDeg {
			trace.PeakAlphaDeg = math.Abs(alphaDeg)
		}
		if math.Abs(nz) > trace.PeakNz {
			trace.PeakNz = math.Abs(nz)
		}
		sumQ2 += qDeg * qDeg
		sumP2 += pDeg * pDeg
	}

	if n := float64(len(trace.TimeS)); n > 0 {
		trace.RMSPitchRateDegS = math.Sqrt(sumQ2 / n)
		trace.RMSRollRateDegS = math.Sqrt(sumP2 / n)
	}
	return trace, nil
}

func clampFlight(v, lo, hi float64) float64 {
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
