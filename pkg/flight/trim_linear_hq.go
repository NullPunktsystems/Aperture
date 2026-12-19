package flight

import (
	"errors"
	"math"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// TrimMode selects the steady-state trim constraint set.
type TrimMode string

const (
	TrimLevelCruise    TrimMode = "level_cruise"
	TrimClimbDescent   TrimMode = "climb_descent"
	TrimSteadyTurn     TrimMode = "steady_turn"
	TrimSteadySideslip TrimMode = "steady_sideslip"
	TrimOEI            TrimMode = "oei"
)

// TrimRequest specifies the desired flight condition for nonlinear trim.
type TrimRequest struct {
	Mode       TrimMode `json:"mode"`
	TAS        float64  `json:"tas_m_s"`
	AltM       float64  `json:"alt_m"`
	GammaRad   float64  `json:"gamma_rad"`    // Flight path angle for climb/descent
	BankPhiRad float64  `json:"bank_phi_rad"` // Target bank angle for steady turn
	BetaRad    float64  `json:"beta_rad"`     // Target sideslip for steady sideslip
}

// TrimResult holds the converged trim state, control settings, and diagnostics.
type TrimResult struct {
	State       State6DOF               `json:"state"`
	Input       ControlInput            `json:"input"`
	AlphaRad    float64                 `json:"alpha_rad"`
	BetaRad     float64                 `json:"beta_rad"`
	ThetaRad    float64                 `json:"theta_rad"`
	PhiRad      float64                 `json:"phi_rad"`
	Diagnostics model.SolverDiagnostics `json:"diagnostics"`
}

// solveBankedTheta solves the exact banked flight-path kinematic constraint
// sin(gamma) = cos(alpha)*cos(beta)*sin(theta) - (sin(beta)*sin(phi) + sin(alpha)*cos(beta)*cos(phi))*cos(theta)
// (Stevens & Lewis Eq. 3.6-8) for pitch attitude theta.
func solveBankedTheta(alpha, beta, phi, gamma float64) float64 {
	ca, sa := math.Cos(alpha), math.Sin(alpha)
	cb, sb := math.Cos(beta), math.Sin(beta)
	sp, cp := math.Sin(phi), math.Cos(phi)
	a := ca * cb
	b := sb*sp + sa*cb*cp
	r := math.Hypot(a, b)
	if r < 1e-12 {
		return alpha + gamma
	}
	arg := math.Sin(gamma) / r
	if arg > 1.0 {
		arg = 1.0
	} else if arg < -1.0 {
		arg = -1.0
	}
	return math.Atan2(b, a) + math.Asin(arg)
}

// SolveTrim solves for steady-state 6-DOF trim via damped Levenberg-Marquardt
// over free vector z = [alpha, beta|phi, de, da, dr, PLA] (6 equations: uDot, vDot, wDot, pDot, qDot, rDot = 0).
func SolveTrim(ac *Aircraft6DOF, req TrimRequest) (*TrimResult, error) {
	tStart := time.Now()
	if ac == nil {
		return nil, errors.New("flight: aircraft model is nil")
	}
	if req.Mode == TrimOEI {
		return nil, errors.New("flight: TrimOEI is unsupported with single-deck symmetric propulsion")
	}
	if math.IsNaN(req.TAS) || math.IsInf(req.TAS, 0) || req.TAS <= 1.0 {
		return nil, errors.New("flight: trim TAS must be finite and > 1 m/s")
	}
	for _, v := range []float64{req.AltM, req.GammaRad, req.BankPhiRad, req.BetaRad} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, errors.New("flight: trim request contains non-finite parameter")
		}
	}
	if math.Abs(req.BankPhiRad) >= 1.48 {
		return nil, errors.New("flight: trim bank angle must satisfy |phi| < 1.48 rad")
	}
	if math.Abs(req.GammaRad) >= 1.48 {
		return nil, errors.New("flight: trim flight-path angle must satisfy |gamma| < 1.48 rad")
	}
	if math.Abs(req.BetaRad) >= 1.2 {
		return nil, errors.New("flight: trim sideslip must satisfy |beta| < 1.2 rad")
	}
	// Free vector z = [alpha, beta (or phi in TrimSteadySideslip), de, da, dr, pla]
	z := [6]float64{0.05, req.BetaRad, -0.02, 0.0, 0.0, 0.5}
	lo := [6]float64{-0.35, -0.35, -0.5, -0.5, -0.5, 0.0}
	hi := [6]float64{0.50, 0.35, 0.5, 0.5, 0.5, 2.0}
	if req.Mode == TrimSteadySideslip {
		z[1] = req.BankPhiRad
		lo[1], hi[1] = -0.50, 0.50
	} else if req.Mode == TrimLevelCruise || req.Mode == TrimClimbDescent || req.Mode == TrimSteadyTurn {
		z[1] = 0
	}

	buildStateInput := func(v [6]float64) (State6DOF, ControlInput) {
		alpha := v[0]
		beta, phi := v[1], req.BankPhiRad
		if req.Mode == TrimSteadySideslip {
			beta, phi = req.BetaRad, v[1]
		}
		theta := solveBankedTheta(alpha, beta, phi, req.GammaRad)
		ca, sa := math.Cos(alpha), math.Sin(alpha)
		cb, sb := math.Cos(beta), math.Sin(beta)
		velB := math3d.Vec3{X: req.TAS * ca * cb, Y: req.TAS * sb, Z: req.TAS * sa * cb}
		var omegaB math3d.Vec3
		if req.Mode == TrimSteadyTurn && math.Abs(phi) > 1e-5 {
			psiDot := 9.80665 * math.Tan(phi) / req.TAS
			sT, cT := math.Sincos(theta)
			sP, cP := math.Sincos(phi)
			omegaB = math3d.Vec3{X: -psiDot * sT, Y: psiDot * sP * cT, Z: psiDot * cP * cT}
		}
		st := State6DOF{
			AltM: req.AltM, VelBody: velB, OmegaBody: omegaB,
			Quat: math3d.FromEulerZYX(phi, theta, 0),
		}
		var inp ControlInput
		inp.Controls[model.SlotElevator] = v[2]
		inp.Controls[model.SlotAileron] = v[3]
		inp.Controls[model.SlotRudder] = v[4]
		inp.Controls[model.SlotLeftElevon] = v[2] - v[3]
		inp.Controls[model.SlotRightElevon] = v[2] + v[3]
		inp.PLA = v[5]
		return st, inp
	}

	evalRes := func(v [6]float64) [6]float64 {
		st, inp := buildStateInput(v)
		d := ac.EvaluateDeriv(&st, &inp, 0)
		// Scale rotational residuals slightly for balanced conditioning.
		return [6]float64{d.VelDot.X, d.VelDot.Y, d.VelDot.Z, d.OmegaDot.X * 5.0, d.OmegaDot.Y * 5.0, d.OmegaDot.Z * 5.0}
	}

	norm2 := func(r [6]float64) float64 {
		var s float64
		for _, x := range r {
			s += x * x
		}
		return math.Sqrt(s)
	}

	r := evalRes(z)
	resNorm := norm2(r)
	if !isFinite(resNorm) {
		return nil, errors.New("flight: non-finite initial trim residual")
	}
	lambda := 1e-3
	converged := resNorm < 1e-6
	iters := 0

	for iter := 1; iter <= 60 && !converged; iter++ {
		iters = iter
		// Central-difference 6x6 Jacobian.
		var jac [6][6]float64
		const eps = 1e-6
		jacFinite := true
		for j := 0; j < 6; j++ {
			zp, zm := z, z
			zp[j] += eps
			zm[j] -= eps
			rp := evalRes(zp)
			rm := evalRes(zm)
			for i := 0; i < 6; i++ {
				gij := (rp[i] - rm[i]) / (2.0 * eps)
				if !isFinite(gij) {
					jacFinite = false
					break
				}
				jac[i][j] = gij
			}
			if !jacFinite {
				break
			}
		}
		if !jacFinite {
			lambda = math.Min(1e6, lambda*10.0)
			continue
		}

		// Normal equations (J^T J + lambda I) dz = -J^T r.
		aMat := math3d.NewDenseMat(6, 6)
		rhs := make([]float64, 6)
		matFinite := true
		for i := 0; i < 6; i++ {
			for j := 0; j < 6; j++ {
				var sum float64
				for k := 0; k < 6; k++ {
					sum += jac[k][i] * jac[k][j]
				}
				if i == j {
					sum += lambda * (1.0 + sum)
				}
				if !isFinite(sum) {
					matFinite = false
					break
				}
				aMat.Set(i, j, sum)
			}
			if !matFinite {
				break
			}
			var g float64
			for k := 0; k < 6; k++ {
				g -= jac[k][i] * r[k]
			}
			if !isFinite(g) {
				matFinite = false
				break
			}
			rhs[i] = g
		}
		if !matFinite {
			lambda = math.Min(1e6, lambda*10.0)
			continue
		}

		lu, err := math3d.FactorLU(aMat)
		if err != nil {
			lambda = math.Min(1e6, lambda*10.0)
			continue
		}
		dz, err := lu.Solve(rhs)
		if err != nil {
			lambda = math.Min(1e6, lambda*10.0)
			continue
		}

		var zTry [6]float64
		stepFinite := true
		for j := 0; j < 6; j++ {
			if !isFinite(dz[j]) {
				stepFinite = false
				break
			}
			v := z[j] + dz[j]
			if !isFinite(v) || v < lo[j] {
				v = lo[j]
			} else if v > hi[j] {
				v = hi[j]
			}
			zTry[j] = v
		}
		if !stepFinite {
			lambda = math.Min(1e6, lambda*10.0)
			continue
		}
		rTry := evalRes(zTry)
		nTry := norm2(rTry)
		if isFinite(nTry) && nTry < resNorm {
			z, r, resNorm = zTry, rTry, nTry
			lambda = math.Max(1e-9, lambda*0.3)
			if resNorm < 1e-6 {
				converged = true
			}
		} else {
			lambda = math.Min(1e6, lambda*5.0)
		}
	}

	st, inp := buildStateInput(z)
	st.Quat = sanitizeQuat(st.Quat)
	phi, theta, _ := st.Quat.ToEulerZYX()
	betaOut := z[1]
	if req.Mode == TrimSteadySideslip {
		betaOut = req.BetaRad
	}
	return &TrimResult{
		State: st, Input: inp, AlphaRad: z[0], BetaRad: betaOut, ThetaRad: theta, PhiRad: phi,
		Diagnostics: model.SolverDiagnostics{
			Converged:     converged,
			Iterations:    iters,
			FinalResidual: resNorm,
			ElapsedNs:     time.Since(tStart).Nanoseconds(),
		},
	}, nil
}

// Canonical12States is the locked state ordering (#13/#21).
var Canonical12States = []string{"u", "v", "w", "p", "q", "r", "phi", "theta", "psi", "pN", "pE", "pD"}

// LinearModel holds the 12-state (A, B) matrices and decoupled 4-state longitudinal/lateral models.
type LinearModel struct {
	StateNames []string         `json:"state_names"`
	InputNames []string         `json:"input_names"`
	A          *math3d.DenseMat `json:"-"` // 12x12
	B          *math3d.DenseMat `json:"-"` // 12x4 [de, da, dr, PLA]
	ALon       *math3d.DenseMat `json:"-"` // 4x4 [u, w, q, theta]
	ALat       *math3d.DenseMat `json:"-"` // 4x4 [v, p, r, phi]
	BLat       *math3d.DenseMat `json:"-"` // Optional 4x2 [da, dr] lateral control matrix
}

// Linearize12 computes the central-difference 12-state (A, B) Jacobian at (s0, u0).
func Linearize12(ac *Aircraft6DOF, s0 State6DOF, u0 ControlInput) *LinearModel {
	if ac == nil {
		return nil
	}
	phi0, th0, psi0 := s0.Quat.ToEulerZYX()
	x0 := [12]float64{s0.VelBody.X, s0.VelBody.Y, s0.VelBody.Z, s0.OmegaBody.X, s0.OmegaBody.Y, s0.OmegaBody.Z, phi0, th0, psi0, 0, 0, -s0.AltM}
	uVec := [4]float64{u0.Controls[model.SlotElevator], u0.Controls[model.SlotAileron], u0.Controls[model.SlotRudder], u0.PLA}

	evalXDot := func(x [12]float64, u [4]float64) [12]float64 {
		st := s0
		st.VelBody = math3d.Vec3{X: x[0], Y: x[1], Z: x[2]}
		st.OmegaBody = math3d.Vec3{X: x[3], Y: x[4], Z: x[5]}
		st.Quat = math3d.FromEulerZYX(x[6], x[7], x[8])
		st.AltM = -x[11]
		inp := u0
		inp.Controls[model.SlotElevator] = u[0]
		inp.Controls[model.SlotAileron] = u[1]
		inp.Controls[model.SlotRudder] = u[2]
		inp.PLA = u[3]
		d := ac.EvaluateDeriv(&st, &inp, 0)
		// Euler angle rates from body (p,q,r) & (phi,theta).
		sP, cP := math.Sincos(x[6])
		sT, cTRaw := math.Sincos(x[7])
		cT := cTRaw
		if math.Abs(cT) < 1e-4 {
			if cT < 0 {
				cT = -1e-4
			} else {
				cT = 1e-4
			}
		}
		tT := sT / cT
		phiDot := x[3] + (x[4]*sP+x[5]*cP)*tT
		thDot := x[4]*cP - x[5]*sP
		psiDot := (x[4]*sP + x[5]*cP) / cT
		vNED := st.Quat.RotateVec(st.VelBody)
		return [12]float64{d.VelDot.X, d.VelDot.Y, d.VelDot.Z, d.OmegaDot.X, d.OmegaDot.Y, d.OmegaDot.Z, phiDot, thDot, psiDot, vNED.X, vNED.Y, vNED.Z}
	}

	aMat := math3d.NewDenseMat(12, 12)
	bMat := math3d.NewDenseMat(12, 4)
	epsX := [12]float64{1e-2, 1e-2, 1e-2, 1e-4, 1e-4, 1e-4, 1e-4, 1e-4, 1e-4, 1.0, 1.0, 1.0}
	for j := 0; j < 12; j++ {
		xp, xm := x0, x0
		xp[j] += epsX[j]
		xm[j] -= epsX[j]
		fp := evalXDot(xp, uVec)
		fm := evalXDot(xm, uVec)
		for i := 0; i < 12; i++ {
			aMat.Set(i, j, (fp[i]-fm[i])/(2.0*epsX[j]))
		}
	}
	const epsU = 1e-4
	for j := 0; j < 4; j++ {
		up, um := uVec, uVec
		up[j] += epsU
		um[j] -= epsU
		fp := evalXDot(x0, up)
		fm := evalXDot(x0, um)
		for i := 0; i < 12; i++ {
			bMat.Set(i, j, (fp[i]-fm[i])/(2.0*epsU))
		}
	}

	// Extract 4x4 Longitudinal [u(0), w(2), q(4), theta(7)] and Lateral [v(1), p(3), r(5), phi(6)].
	lonIdx := [4]int{0, 2, 4, 7}
	latIdx := [4]int{1, 3, 5, 6}
	aLon := math3d.NewDenseMat(4, 4)
	aLat := math3d.NewDenseMat(4, 4)
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			aLon.Set(i, j, aMat.At(lonIdx[i], lonIdx[j]))
			aLat.Set(i, j, aMat.At(latIdx[i], latIdx[j]))
		}
	}

	return &LinearModel{
		StateNames: Canonical12States,
		InputNames: []string{"de", "da", "dr", "pla"},
		A: aMat, B: bMat, ALon: aLon, ALat: aLat,
	}
}

// EigenMode describes a classified aircraft dynamic mode.
type EigenMode struct {
	Name        string  `json:"name"` // "ShortPeriod", "Phugoid", "DutchRoll", "RollSubsidence", "Spiral"
	Real        float64 `json:"real"`
	Imag        float64 `json:"imag"`
	OmegaN      float64 `json:"omega_n_rad_s"`
	Zeta        float64 `json:"zeta"`
	PeriodS     float64 `json:"period_s"`
	TimeHalfS   float64 `json:"time_half_s"`   // Positive if stable
	TimeDoubleS float64 `json:"time_double_s"` // Positive if unstable
	Level       int     `json:"mil1797_level"` // 1, 2, or 3
}

// HQAircraftClass identifies the MIL-STD-1797A / CS-23 aircraft class.
type HQAircraftClass int

const (
	ClassI   HQAircraftClass = 1 // Small, light aircraft / UAVs
	ClassII  HQAircraftClass = 2 // Medium weight, low-to-medium maneuverability
	ClassIII HQAircraftClass = 3 // Large, heavy, low-to-medium maneuverability
	ClassIV  HQAircraftClass = 4 // High-maneuverability aircraft
)

// String returns the Roman-numeral class label.
func (c HQAircraftClass) String() string {
	switch c {
	case ClassI:
		return "Class I"
	case ClassII:
		return "Class II"
	case ClassIII:
		return "Class III"
	case ClassIV:
		return "Class IV"
	default:
		return "Class I"
	}
}

// HQFlightPhase identifies the MIL-STD-1797A flight phase category.
type HQFlightPhase int

const (
	PhaseCatA HQFlightPhase = 1 // Nonterminal rapid maneuvering / precision tracking
	PhaseCatB HQFlightPhase = 2 // Nonterminal gradual maneuvers (climb, cruise, descent)
	PhaseCatC HQFlightPhase = 3 // Terminal flight phases (takeoff, approach, landing)
)

// String returns the flight phase category label.
func (p HQFlightPhase) String() string {
	switch p {
	case PhaseCatA:
		return "Cat A"
	case PhaseCatB:
		return "Cat B"
	case PhaseCatC:
		return "Cat C"
	default:
		return "Cat B"
	}
}

// HQEvalOptions parameterizes MIL-STD-1797A / CS-23 flying qualities grading.
type HQEvalOptions struct {
	Class         HQAircraftClass `json:"class"`
	Phase         HQFlightPhase   `json:"phase"`
	PB2V          float64         `json:"pb_2v,omitempty"`           // Optional precomputed roll helix angle pb/(2V) [rad]
	AirspeedMS    float64         `json:"airspeed_m_s,omitempty"`    // Optional trim airspeed V [m/s] for pb/2V derivation
	SpanB         float64         `json:"span_b_m,omitempty"`        // Optional wingspan b [m] for pb/2V derivation
	MaxAileronRad float64         `json:"max_aileron_rad,omitempty"` // Optional max aileron deflection [rad] (default 20 deg)
}

// HQReport summarizes MIL-STD-1797A / CS-23 / Cooper-Harper flying qualities compliance.
type HQReport struct {
	Class              HQAircraftClass `json:"class"`
	Phase              HQFlightPhase   `json:"phase"`
	Modes              []EigenMode     `json:"modes"`
	CAP                float64         `json:"cap"` // Control Anticipation Parameter omega_sp^2 / (n/alpha)
	CAPLevel           int             `json:"cap_level"`
	DutchRollZetaOmega float64         `json:"dutch_roll_zeta_omega"` // zeta_d * omega_nd [rad/s]
	DutchRollLevel     int             `json:"dutch_roll_level"`
	PB2V               float64         `json:"pb_2v"` // Steady-state roll helix angle pb/(2V) [rad]
	RollPowerLevel     int             `json:"roll_power_level"`
	OverallLevel       int             `json:"overall_level"`
	CooperHarperEst    int             `json:"cooper_harper_est"`
	PassedLevel1       bool            `json:"passed_level1"`
}

func makeMode(name string, eig complex128) EigenMode {
	re, im := real(eig), math.Abs(imag(eig))
	wn := math.Hypot(re, im)
	zeta := 0.0
	if wn > 1e-9 {
		zeta = -re / wn
	}
	period := 0.0
	if im > 1e-6 {
		period = 2.0 * math.Pi / im
	}
	var tHalf, tDouble float64
	if re < -1e-9 {
		tHalf = math.Ln2 / (-re)
	} else if re > 1e-9 {
		tDouble = math.Ln2 / re
	}
	return EigenMode{
		Name: name, Real: re, Imag: im, OmegaN: wn, Zeta: zeta,
		PeriodS: period, TimeHalfS: tHalf, TimeDoubleS: tDouble, Level: 1,
	}
}

// EvaluateFlyingQualities decomposes ALon & ALat into canonical modes and scores
// MIL-STD-1797A Level 1/2/3 using default Class I, Category B (cruise) criteria.
func EvaluateFlyingQualities(lm *LinearModel, nOverAlpha float64) (*HQReport, error) {
	return EvaluateFlyingQualitiesWithOptions(lm, nOverAlpha, HQEvalOptions{
		Class: ClassI,
		Phase: PhaseCatB,
	})
}

// EvaluateFlyingQualitiesWithOptions evaluates full MIL-STD-1797A / CS-23 flying
// qualities including CAP boundaries, Dutch Roll zeta_d*omega_nd product, and
// pb/2V roll control power grading for the selected Aircraft Class and Flight Phase.
func EvaluateFlyingQualitiesWithOptions(lm *LinearModel, nOverAlpha float64, opts HQEvalOptions) (*HQReport, error) {
	if lm == nil || lm.ALon == nil || lm.ALat == nil {
		return nil, errors.New("flight: linear model is nil")
	}
	if opts.Class < ClassI || opts.Class > ClassIV {
		opts.Class = ClassI
	}
	if opts.Phase < PhaseCatA || opts.Phase > PhaseCatC {
		opts.Phase = PhaseCatB
	}

	eLon, err := math3d.EigenvaluesReal(lm.ALon)
	if err != nil {
		return nil, err
	}
	eLat, err := math3d.EigenvaluesReal(lm.ALat)
	if err != nil {
		return nil, err
	}

	// Keep unique roots (one from each conjugate pair).
	dedup := func(eigs []complex128) []complex128 {
		var out []complex128
		for _, e := range eigs {
			if imag(e) < -1e-9 {
				continue
			}
			out = append(out, e)
		}
		return out
	}

	lonRoots := dedup(eLon)
	latRoots := dedup(eLat)

	modes := make([]EigenMode, 0, 5)
	hasSP := false
	spOmegaN := 0.0
	spZeta := 0.0
	// Classify longitudinal: highest |lambda| = Short Period, lowest = Phugoid.
	if len(lonRoots) >= 2 {
		bestSP, bestPh := 0, 0
		for i, e := range lonRoots {
			if math.Hypot(real(e), imag(e)) > math.Hypot(real(lonRoots[bestSP]), imag(lonRoots[bestSP])) {
				bestSP = i
			}
			if math.Hypot(real(e), imag(e)) < math.Hypot(real(lonRoots[bestPh]), imag(lonRoots[bestPh])) {
				bestPh = i
			}
		}
		mSP := makeMode("ShortPeriod", lonRoots[bestSP])
		mSP.Level = gradeShortPeriodDamping(mSP.Zeta, mSP.Real, opts.Phase)
		modes = append(modes, mSP)
		hasSP = true
		spOmegaN = mSP.OmegaN
		spZeta = mSP.Zeta

		if bestPh != bestSP {
			mPh := makeMode("Phugoid", lonRoots[bestPh])
			if mPh.Zeta < 0 {
				mPh.Level = 3
			} else if mPh.Zeta < 0.04 {
				mPh.Level = 2
			}
			modes = append(modes, mPh)
		}
	}

	// Classify lateral-directional: complex pair = Dutch Roll; faster real = Roll Subsidence; slower real = Spiral.
	var realLat []complex128
	drZetaOmega := 0.0
	drLevel := 1
	for _, e := range latRoots {
		if math.Abs(imag(e)) > 1e-4 {
			mDR := makeMode("DutchRoll", e)
			drZetaOmega = mDR.Zeta * mDR.OmegaN
			mDR.Level = gradeDutchRoll(mDR.Zeta, mDR.OmegaN, mDR.Real, opts.Class, opts.Phase)
			drLevel = mDR.Level
			modes = append(modes, mDR)
		} else {
			realLat = append(realLat, e)
		}
	}
	if len(realLat) >= 2 {
		if real(realLat[0]) > real(realLat[1]) {
			realLat[0], realLat[1] = realLat[1], realLat[0]
		}
		mRoll := makeMode("RollSubsidence", realLat[0])
		tauR := 1.0 / math.Max(-mRoll.Real, 1e-6)
		mRoll.Level = gradeRollModeTau(tauR, mRoll.Real, opts.Class, opts.Phase)

		mSpiral := makeMode("Spiral", realLat[1])
		mSpiral.Level = gradeSpiralMode(mSpiral.TimeDoubleS, opts.Phase)
		modes = append(modes, mRoll, mSpiral)
	}

	// CAP = omega_sp^2 / (n/alpha) grading per MIL-STD-1797A.
	capVal := 0.0
	capLevel := 1
	if hasSP && isFinite(nOverAlpha) && nOverAlpha > 0.1 {
		capVal = (spOmegaN * spOmegaN) / nOverAlpha
		capLevel = gradeCAP(capVal, spZeta, opts.Phase)
	}

	// pb/2V steady-state roll control power grading per MIL-STD-1797A / CS-23.157.
	pb2v := opts.PB2V
	rollPowerLevel := 1
	if pb2v <= 0 && lm.BLat != nil && lm.ALat.Rows >= 2 && lm.ALat.Cols >= 2 && lm.BLat.Rows >= 2 && lm.BLat.Cols >= 1 {
		lp := lm.ALat.At(1, 1) // roll damping derivative L_p (< 0)
		lda := lm.BLat.At(1, 0)
		maxAil := opts.MaxAileronRad
		if maxAil <= 0 {
			maxAil = 20.0 * math.Pi / 180.0
		}
		if lp < -1e-4 && math.Abs(lda) > 1e-5 && opts.AirspeedMS > 1.0 && opts.SpanB > 0.1 {
			pSteady := math.Abs(lda*maxAil) / (-lp)
			pb2v = (pSteady * opts.SpanB) / (2.0 * opts.AirspeedMS)
		}
	}
	if pb2v > 0 {
		rollPowerLevel = gradeRollPowerPB2V(pb2v, opts.Class, opts.Phase)
	}

	overall := 1
	for _, m := range modes {
		if m.Level > overall {
			overall = m.Level
		}
	}
	if capLevel > overall {
		overall = capLevel
	}
	if drLevel > overall {
		overall = drLevel
	}
	if rollPowerLevel > overall {
		overall = rollPowerLevel
	}

	chr := 2
	if overall == 2 {
		chr = 5
	} else if overall == 3 {
		chr = 8
	}
	return &HQReport{
		Class:              opts.Class,
		Phase:              opts.Phase,
		Modes:              modes,
		CAP:                capVal,
		CAPLevel:           capLevel,
		DutchRollZetaOmega: drZetaOmega,
		DutchRollLevel:     drLevel,
		PB2V:               pb2v,
		RollPowerLevel:     rollPowerLevel,
		OverallLevel:       overall,
		CooperHarperEst:    chr,
		PassedLevel1:       overall == 1,
	}, nil
}

func gradeShortPeriodDamping(zeta, realPart float64, phase HQFlightPhase) int {
	if realPart > 0 || zeta < 0.15 {
		return 3
	}
	switch phase {
	case PhaseCatA, PhaseCatC:
		if zeta >= 0.35 && zeta <= 1.30 {
			return 1
		}
		if zeta >= 0.25 && zeta <= 2.00 {
			return 2
		}
		return 3
	default: // PhaseCatB
		if zeta >= 0.30 && zeta <= 2.00 {
			return 1
		}
		if zeta >= 0.20 && zeta <= 2.00 {
			return 2
		}
		return 3
	}
}

func gradeCAP(capVal, spZeta float64, phase HQFlightPhase) int {
	if !isFinite(capVal) || capVal <= 0 {
		return 3
	}
	var l1Min, l1Max, l2Min, l2Max float64
	switch phase {
	case PhaseCatA:
		l1Min, l1Max = 0.28, 3.60
		l2Min, l2Max = 0.16, 10.0
	case PhaseCatC:
		l1Min, l1Max = 0.16, 3.60
		l2Min, l2Max = 0.096, 10.0
	default: // PhaseCatB
		l1Min, l1Max = 0.085, 3.60
		l2Min, l2Max = 0.038, 10.0
	}
	if capVal >= l1Min && capVal <= l1Max && spZeta >= 0.30 {
		return 1
	}
	if capVal >= l2Min && capVal <= l2Max {
		return 2
	}
	return 3
}

func gradeDutchRoll(zeta, omegaN, realPart float64, class HQAircraftClass, phase HQFlightPhase) int {
	if realPart > 0 || zeta < 0 {
		return 3
	}
	prod := zeta * omegaN
	var minZ1, minProd1, minWn1 float64
	switch phase {
	case PhaseCatA:
		minZ1, minProd1 = 0.19, 0.35
		if class == ClassI || class == ClassIV {
			minWn1 = 1.0
		} else {
			minWn1 = 0.4
		}
	case PhaseCatC:
		minZ1, minProd1 = 0.08, 0.15
		if class == ClassI || class == ClassIV {
			minWn1 = 1.0
		} else {
			minWn1 = 0.4
		}
	default: // PhaseCatB
		minZ1, minProd1, minWn1 = 0.08, 0.15, 0.4
	}
	if zeta >= minZ1 && prod >= minProd1 && omegaN >= minWn1 {
		return 1
	}
	if zeta >= 0.02 && prod >= 0.05 && omegaN >= 0.4 {
		return 2
	}
	return 3
}

func gradeRollModeTau(tauR, realPart float64, class HQAircraftClass, phase HQFlightPhase) int {
	if realPart >= 0 {
		return 3
	}
	l1Max := 1.4
	if phase == PhaseCatA && (class == ClassI || class == ClassIV) {
		l1Max = 1.0
	} else if class == ClassIII && phase == PhaseCatB {
		l1Max = 3.0
	}
	if tauR <= l1Max {
		return 1
	}
	if tauR <= math.Max(3.0, 2.0*l1Max) {
		return 2
	}
	return 3
}

func gradeSpiralMode(timeDoubleS float64, phase HQFlightPhase) int {
	if timeDoubleS <= 0 {
		return 1 // neutrally or asymptotically stable
	}
	l1Min := 20.0
	if phase == PhaseCatA {
		l1Min = 12.0
	}
	if timeDoubleS >= l1Min {
		return 1
	}
	if timeDoubleS >= 8.0 {
		return 2
	}
	return 3
}

// gradeRollPowerPB2V grades steady-state roll helix angle pb/(2V) [rad] per
// MIL-STD-1797A / CS-23.157 roll control power requirements.
func gradeRollPowerPB2V(pb2v float64, class HQAircraftClass, phase HQFlightPhase) int {
	var l1Min float64
	switch class {
	case ClassIV:
		if phase == PhaseCatA {
			l1Min = 0.12
		} else if phase == PhaseCatB {
			l1Min = 0.09
		} else {
			l1Min = 0.07
		}
	case ClassII:
		if phase == PhaseCatA {
			l1Min = 0.07
		} else if phase == PhaseCatB {
			l1Min = 0.06
		} else {
			l1Min = 0.05
		}
	case ClassIII:
		if phase == PhaseCatA {
			l1Min = 0.05
		} else {
			l1Min = 0.04
		}
	default: // ClassI
		if phase == PhaseCatA {
			l1Min = 0.09
		} else {
			l1Min = 0.07
		}
	}
	if pb2v >= l1Min {
		return 1
	}
	if pb2v >= 0.60*l1Min {
		return 2
	}
	return 3
}
