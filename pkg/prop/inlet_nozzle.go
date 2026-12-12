package prop

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// InletType selects the supersonic/subsonic inlet pressure recovery model.
type InletType string

const (
	InletSubsonic   InletType = "subsonic"
	InletMIL5008B   InletType = "mil_e_5008b"
	InletMultiShock InletType = "multi_shock"
	InletDSI        InletType = "dsi"
)

// InletSpec configures inlet diffuser efficiency, ramp schedule, and spillage penalties.
type InletSpec struct {
	Type           InletType `json:"type"`
	PiDMax         float64   `json:"pi_d_max"`         // Subsonic diffuser total pressure recovery (e.g. 0.96-0.99)
	RampAnglesRad  []float64 `json:"ramp_angles_rad"`  // Oblique shock ramp turning angles for InletMultiShock
	CaptureAreaM2  float64   `json:"capture_area_m2"`  // Inlet highlight area A1 [m^2]
	SpillageFactor float64   `json:"spillage_factor"`  // K_spill in [0, 1]
	BleedFraction  float64   `json:"bleed_fraction"`   // Boundary-layer bleed mass fraction
}

// MIL5008BRecovery returns the exact MIL-E-5008B supersonic ram recovery factor eta_r(M0).
func MIL5008BRecovery(m0 float64) float64 {
	if math.IsNaN(m0) || m0 <= 1.0 {
		return 1.0
	}
	if math.IsInf(m0, 1) {
		return 0.0
	}
	if m0 <= 5.0 {
		return 1.0 - 0.075*math.Pow(m0-1.0, 1.35)
	}
	return 800.0 / (math.Pow(m0, 4.0) + 935.0)
}

// NormalShockRecovery returns total pressure ratio Pt2/Pt1 across a normal shock at Mach m1.
func NormalShockRecovery(m1, gamma float64) (piNS, m2 float64) {
	if math.IsNaN(m1) || math.IsInf(m1, 0) {
		return 1.0, 0
	}
	if m1 <= 1.0 {
		return 1.0, math.Max(0, m1)
	}
	g := gamma
	if math.IsNaN(g) || math.IsInf(g, 0) || g <= 1.01 {
		g = 1.4
	}
	m1sq := m1 * m1
	t1 := ((g + 1.0) * m1sq) / ((g-1.0)*m1sq + 2.0)
	t2 := (g + 1.0) / (2.0*g*m1sq - (g - 1.0))
	piNS = math.Pow(t1, g/(g-1.0)) * math.Pow(t2, 1.0/(g-1.0))
	m2sq := ((g-1.0)*m1sq + 2.0) / (2.0*g*m1sq - (g - 1.0))
	m2 = math.Sqrt(math.Max(m2sq, 1e-6))
	return piNS, m2
}

// ObliqueShockWeak solves the weak oblique shock wave angle beta for deflection theta (rad)
// at upstream Mach m1 and ratio of specific heats gamma. Returns (beta, m2, piObl, detached).
func ObliqueShockWeak(m1, theta, gamma float64) (beta, m2, piObl float64, detached bool) {
	if math.IsNaN(m1) || math.IsInf(m1, 0) || math.IsNaN(theta) || math.IsInf(theta, 0) || m1 <= 1.0 || theta <= 0 {
		if math.IsNaN(m1) || math.IsInf(m1, 0) || m1 < 0 {
			m1 = 0
		}
		return 0.5 * math.Pi, m1, 1.0, false
	}
	mu := math.Asin(1.0 / m1)
	g := gamma
	if math.IsNaN(g) || math.IsInf(g, 0) || g <= 1.01 {
		g = 1.4
	}
	lo, hi := mu+1e-6, 0.5*math.Pi-1e-6
	if lo >= hi {
		piNS, m2n := NormalShockRecovery(m1, g)
		return 0.5 * math.Pi, m2n, piNS, true
	}
	thetaFn := func(b float64) float64 {
		sb := math.Sin(b)
		mn1sq := m1 * m1 * sb * sb
		num := 2.0 * (mn1sq - 1.0)
		den := math.Tan(b) * (m1*m1*(g+math.Cos(2.0*b)) + 2.0)
		return math.Atan(num / den)
	}
	// Locate theta_max via golden-section search on [mu, pi/2].
	const gr = 0.6180339887498949
	a, b := lo, hi
	for i := 0; i < 40; i++ {
		c := b - gr*(b-a)
		d := a + gr*(b-a)
		if thetaFn(c) < thetaFn(d) {
			a = c
		} else {
			b = d
		}
	}
	bMax := 0.5 * (a + b)
	if theta >= thetaFn(bMax) {
		piNS, m2n := NormalShockRecovery(m1, g)
		return 0.5 * math.Pi, m2n, piNS, true
	}
	// Bisect weak branch [mu, bMax].
	lo, hi = mu+1e-7, bMax
	for i := 0; i < 60; i++ {
		mid := 0.5 * (lo + hi)
		if thetaFn(mid) < theta {
			lo = mid
		} else {
			hi = mid
		}
	}
	beta = 0.5 * (lo + hi)
	mn1 := m1 * math.Sin(beta)
	piObl, mn2 := NormalShockRecovery(mn1, g)
	m2 = mn2 / math.Max(math.Sin(beta-theta), 1e-6)
	return beta, m2, piObl, false
}

// ComputeInletRecovery evaluates total pressure recovery pi_d = Pt2/Pt0.
func ComputeInletRecovery(spec InletSpec, m0, gamma float64) (piD, etaR float64) {
	piMax := defaultIfZero(spec.PiDMax, 0.97)
	if math.IsNaN(m0) || m0 <= 0 {
		return piMax, 1.0
	}
	if math.IsInf(m0, 1) {
		return 0, 0
	}
	switch spec.Type {
	case InletSubsonic:
		if m0 <= 1.0 {
			etaR = 1.0
		} else {
			etaR, _ = NormalShockRecovery(m0, gamma)
		}
	case InletDSI:
		if m0 <= 1.0 {
			etaR = 1.0
		} else {
			etaR = math.Max(0.55, 1.0-0.065*math.Pow(m0-1.0, 1.55))
		}
	case InletMultiShock:
		if m0 <= 1.0 {
			etaR = 1.0
		} else {
			mCur := m0
			etaR = 1.0
			for _, th := range spec.RampAnglesRad {
				if mCur <= 1.0 {
					break
				}
				_, mNext, piObl, det := ObliqueShockWeak(mCur, th, gamma)
				etaR *= piObl
				mCur = mNext
				if det {
					break
				}
			}
			if mCur > 1.0 {
				piNS, _ := NormalShockRecovery(mCur, gamma)
				etaR *= piNS
			}
		}
	default: // InletMIL5008B
		etaR = MIL5008BRecovery(m0)
	}
	return piMax * etaR, etaR
}

// NozzleType selects convergent vs convergent-divergent nozzle behavior.
type NozzleType string

const (
	NozzleConvergent NozzleType = "convergent"
	NozzleCD         NozzleType = "cd_variable"
	NozzleCDFixed    NozzleType = "cd_fixed"
)

// NozzleSpec defines nozzle performance, area scheduling, and 2D/3D TVC geometry.
type NozzleSpec struct {
	Type           NozzleType  `json:"type"`
	Cfg            float64     `json:"cfg"`               // Gross thrust coefficient (0.95-0.99)
	PiN            float64     `json:"pi_n"`              // Nozzle total pressure ratio Pt9/Pt7
	AreaRatioMax   float64     `json:"area_ratio_max"`    // Max A9/A8 for variable C-D
	AreaRatioFixed float64     `json:"area_ratio_fixed"`  // Fixed A9/A8
	TVCPitchMaxRad float64     `json:"tvc_pitch_max_rad"` // Max 2D/3D pitch vector angle
	TVCYawMaxRad   float64     `json:"tvc_yaw_max_rad"`   // Max 3D yaw vector angle
	TVCEfficiency  float64     `json:"tvc_efficiency"`    // Turning efficiency eta_tv (default 0.98)
	PosCAD         math3d.Vec3 `json:"pos_cad"`           // Nozzle exit position in CAD frame [m]
	CantPitchRad   float64     `json:"cant_pitch_rad"`    // Static engine thrust line pitch angle
	CantYawRad     float64     `json:"cant_yaw_rad"`      // Static engine thrust line yaw angle
	SpoolInertia   float64     `json:"spool_inertia_kgm2"`
	SpoolRatedRadS float64     `json:"spool_rated_rad_s"`
}

// NozzleResult holds nozzle throat/exit states and gross thrust.
type NozzleResult struct {
	Choked       bool
	Mach9        float64
	Ts9, Ps9, V9 float64
	A8, A9       float64
	GrossThrustN float64
}

// SolveNozzle computes nozzle expansion from (Tt7, Pt7, mDot, f) to ambient p0.
func SolveNozzle(spec NozzleSpec, tt7, pt7, p0, mDot, f float64, fuel FuelSpec) NozzleResult {
	for _, v := range []float64{tt7, pt7, p0, mDot, f} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return NozzleResult{}
		}
	}
	if p0 < 0 {
		p0 = 0
	}
	if mDot <= 0 || pt7 <= 0 || tt7 <= 0 {
		return NozzleResult{Ts9: clampTemp(tt7), Ps9: p0}
	}
	cfg := defaultIfZero(spec.Cfg, 0.98)
	piN := defaultIfZero(spec.PiN, 0.98)
	pt9 := pt7 * piN
	r := GasR(f, fuel)

	// Critical (choked) throat state M8 = 1.0.
	ts8, ps8, v8 := StaticFromTotalMach(tt7, pt9, 1.0, f, fuel)
	rho8 := ps8 / (r * ts8)
	a8 := 0.0
	if rho8*v8 > 1e-9 {
		a8 = mDot / (rho8 * v8)
	}

	var res NozzleResult
	res.A8 = a8
	if pt9 <= p0 {
		res.Ts9, res.Ps9, res.V9, res.A9 = tt7, p0, 0, a8
		return res
	}

	if ps8 <= p0 {
		// Unchoked subsonic expansion to Ps9 = p0.
		res.Choked = false
		ts9 := IsentropicTemp(tt7, p0/pt9, f, fuel)
		dh := math.Max(0, GasEnthalpy(tt7, f, fuel)-GasEnthalpy(ts9, f, fuel))
		v9 := math.Sqrt(2.0 * dh)
		g9 := GasGamma(ts9, f, fuel)
		m9 := v9 / math.Sqrt(g9*r*ts9)
		rho9 := p0 / (r * ts9)
		a9 := a8
		if rho9*v9 > 1e-9 {
			a9 = mDot / (rho9 * v9)
		}
		res.Mach9, res.Ts9, res.Ps9, res.V9, res.A9 = m9, ts9, p0, v9, a9
		res.GrossThrustN = cfg * mDot * v9
		return res
	}

	// Choked nozzle.
	res.Choked = true
	if spec.Type == NozzleConvergent {
		res.Mach9, res.Ts9, res.Ps9, res.V9, res.A9 = 1.0, ts8, ps8, v8, a8
		res.GrossThrustN = cfg * (mDot*v8 + (ps8-p0)*a8)
		return res
	}

	// C-D nozzle: ideal matched expansion clamped to AreaRatioMax (or fixed ratio).
	ts9Ideal := IsentropicTemp(tt7, p0/pt9, f, fuel)
	dhIdeal := math.Max(0, GasEnthalpy(tt7, f, fuel)-GasEnthalpy(ts9Ideal, f, fuel))
	v9Ideal := math.Sqrt(2.0 * dhIdeal)
	rho9Ideal := p0 / (r * ts9Ideal)
	a9Ideal := a8
	if rho9Ideal*v9Ideal > 1e-9 {
		a9Ideal = mDot / (rho9Ideal * v9Ideal)
	}
	arMax := spec.AreaRatioMax
	if math.IsNaN(arMax) || math.IsInf(arMax, 0) || arMax < 1.0 {
		arMax = 3.0
	}
	targetAR := a9Ideal / math.Max(a8, 1e-9)
	if spec.Type == NozzleCDFixed && !math.IsNaN(spec.AreaRatioFixed) && !math.IsInf(spec.AreaRatioFixed, 0) && spec.AreaRatioFixed >= 1.0 {
		targetAR = spec.AreaRatioFixed
	} else if targetAR > arMax {
		targetAR = arMax
	} else if targetAR < 1.0 {
		targetAR = 1.0
	}

	// Solve supersonic Mach M9 matching A9/A8 = targetAR via bisection.
	if math.Abs(targetAR-a9Ideal/math.Max(a8, 1e-9)) < 1e-4 {
		g9 := GasGamma(ts9Ideal, f, fuel)
		res.Mach9 = v9Ideal / math.Sqrt(g9*r*ts9Ideal)
		res.Ts9, res.Ps9, res.V9, res.A9 = ts9Ideal, p0, v9Ideal, a9Ideal
		res.GrossThrustN = cfg * mDot * v9Ideal
		return res
	}

	lo, hi := 1.0, 6.0
	for i := 0; i < 40; i++ {
		mid := 0.5 * (lo + hi)
		tsM, psM, vM := StaticFromTotalMach(tt7, pt9, mid, f, fuel)
		denom := (psM / (r * tsM)) * vM
		if denom <= 1e-12 || math.IsNaN(denom) {
			hi = mid
			continue
		}
		arM := (mDot / denom) / math.Max(a8, 1e-9)
		if arM < targetAR {
			lo = mid
		} else {
			hi = mid
		}
	}
	m9 := 0.5 * (lo + hi)
	ts9, ps9, v9 := StaticFromTotalMach(tt7, pt9, m9, f, fuel)
	// Summerfield separation clamp for extreme over-expansion.
	if ps9 < 0.35*p0 {
		ps9 = 0.35 * p0
	}
	a9 := targetAR * a8
	res.Mach9, res.Ts9, res.Ps9, res.V9, res.A9 = m9, ts9, ps9, v9, a9
	res.GrossThrustN = cfg * (mDot*v9 + (ps9-p0)*a9)
	return res
}

// ComputeThrustVectorForceMoment resolves installed scalar thrust, 2D/3D TVC angles,
// nozzle position relative to aircraft CG (CAD frame), and spool gyroscopic torque into Body FRD.
func sanitizeScalar(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func sanitizeVec3(v math3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{
		X: sanitizeScalar(v.X),
		Y: sanitizeScalar(v.Y),
		Z: sanitizeScalar(v.Z),
	}
}

func ComputeThrustVectorForceMoment(
	spec NozzleSpec,
	installedThrustN float64,
	tvPitchRad, tvYawRad float64,
	cgCAD math3d.Vec3,
	omegaBody math3d.Vec3,
	spoolFraction float64,
) (forceBody, momentBody math3d.Vec3) {
	if math.IsNaN(installedThrustN) || math.IsInf(installedThrustN, 0) {
		return math3d.Vec3{}, math3d.Vec3{}
	}
	pMax := sanitizeScalar(spec.TVCPitchMaxRad)
	if pMax < 0 {
		pMax = 0
	}
	yMax := sanitizeScalar(spec.TVCYawMaxRad)
	if yMax < 0 {
		yMax = 0
	}
	tvPitchRad = sanitizeScalar(tvPitchRad)
	tvYawRad = sanitizeScalar(tvYawRad)
	pCmd := math.Max(-pMax, math.Min(pMax, tvPitchRad))
	yCmd := math.Max(-yMax, math.Min(yMax, tvYawRad))
	thetaT := sanitizeScalar(spec.CantPitchRad) + pCmd
	psiT := sanitizeScalar(spec.CantYawRad) + yCmd

	etaTV := defaultIfZero(spec.TVCEfficiency, 0.98)
	if etaTV > 1.0 {
		etaTV = 1.0
	}
	defMag := math.Hypot(pCmd, yCmd)
	loss := 1.0 - (1.0-etaTV)*math.Sin(defMag)
	fMag := installedThrustN * loss

	sp, cp := math.Sincos(thetaT)
	sy, cy := math.Sincos(psiT)
	// Body FRD: +X fwd, +Y right, +Z down.
	// Positive tvPitch produces nose-up (+Y) moment at aft nozzle -> +Z downward reaction force.
	// Positive tvYaw produces nose-right (+Z) moment at aft nozzle -> -Y leftward reaction force.
	forceBody = math3d.Vec3{
		X: fMag * cp * cy,
		Y: -fMag * cp * sy,
		Z: fMag * sp,
	}

	posCAD := sanitizeVec3(spec.PosCAD)
	cgCAD = sanitizeVec3(cgCAD)
	// Lever arm from CG to nozzle in Body FRD: X_b = -(X_cad - X_cg), Y_b = Y_cad - Y_cg, Z_b = -(Z_cad - Z_cg).
	rBody := math3d.Vec3{
		X: -(posCAD.X - cgCAD.X),
		Y: posCAD.Y - cgCAD.Y,
		Z: -(posCAD.Z - cgCAD.Z),
	}
	momentBody = rBody.Cross(forceBody)

	// Spool gyroscopic torque: -omega x h_spool (h_spool along +X body shaft axis).
	spoolInertia := sanitizeScalar(spec.SpoolInertia)
	spoolRated := sanitizeScalar(spec.SpoolRatedRadS)
	spoolFraction = sanitizeScalar(spoolFraction)
	if spoolInertia > 0 && spoolRated != 0 {
		hSpool := math3d.Vec3{X: spoolInertia * spoolRated * spoolFraction}
		momentBody = momentBody.Sub(sanitizeVec3(omegaBody).Cross(hSpool))
	}
	return forceBody, momentBody
}
