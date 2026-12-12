// Package flight implements Aperture's rotating WGS-84 6-DOF nonlinear flight
// dynamics kernel, multi-dimensional Levenberg-Marquardt trim solver, 12-state
// Jacobian linearization, eigenmode & MIL-STD-1797A / FAR 25 flying qualities
// evaluation, lock-free SPSC TelemetryRing, and deterministic Monte Carlo runner.
package flight

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
)

// AtmoState mirrors pkg/atmo.AtmoState so pkg/flight compiles cleanly without waiting on pkg/aero.
type AtmoState struct {
	T, P, Rho, SpeedOfSound, Mu, AltGeopot float64
}

// WindSample mirrors pkg/atmo.WindSample for wind/shear/turbulence coupling.
type WindSample struct {
	WindNED       math3d.Vec3
	GustRatesBody math3d.Vec3
}

// AtmoProvider supplies ambient atmosphere and optional wind/turbulence on the 6-DOF hot path.
type AtmoProvider interface {
	Sample(altGeom float64) AtmoState
	Wind(t, altAGL, tas, span float64) WindSample
}

// AeroQuery is the canonical zero-allocation 6-DOF -> AeroDB lookup input (#14).
type AeroQuery struct {
	Mach        float64
	Alpha       float64
	Beta        float64
	Re          float64
	PHat        float64
	QHat        float64
	RHat        float64
	AlphaDotHat float64
	BetaDotHat  float64
	Controls    [model.NumControlSlots]float64
	HeightAGL   float64
}

// AeroCoeffs is the canonical zero-allocation AeroDB -> 6-DOF output (#14).
type AeroCoeffs struct {
	CL, CD, CY       float64
	CX, CYBody, CZ   float64
	Cl, Cm, Cn       float64
	HingeMoments     [model.NumControlSlots]float64
	Flags            uint32
}

// AeroProvider supplies aerodynamic coefficients about MomentRefCAD on the 6-DOF hot path.
type AeroProvider interface {
	Lookup(in *AeroQuery, out *AeroCoeffs) error
	RefGeom() model.ReferenceGeom
}

// SimIsolationFlags allows pkg/vv to isolate individual physics terms for analytical truth tests (#13).
type SimIsolationFlags struct {
	DisableAero          bool `json:"disable_aero"`
	DisablePropulsion    bool `json:"disable_propulsion"`
	DisableGravity       bool `json:"disable_gravity"`
	DisableEarthRotation bool `json:"disable_earth_rotation"`
	FlatEarth            bool `json:"flat_earth"`
	FixedMass            bool `json:"fixed_mass"`
}

// State6DOF is the canonical 6-DOF rigid-body state vector (plus optional flexible modal states).
type State6DOF struct {
	TimeS     float64
	LatRad    float64     // Geodetic latitude [rad] (or pN [m] when FlatEarth==true)
	LonRad    float64     // Geodetic longitude [rad] (or pE [m] when FlatEarth==true)
	AltM      float64     // Geodetic altitude [m] (or -pD [m] when FlatEarth==true)
	VelBody   math3d.Vec3 // [u, v, w] Earth-relative velocity in Body FRD [m/s]
	OmegaBody math3d.Vec3 // [p, q, r] Inertial angular rate in Body FRD [rad/s]
	Quat      math3d.Quat // Unit quaternion [W, X, Y, Z] Body -> NED
}

// StateDeriv holds time derivatives of State6DOF (value type for zero-alloc RK4).
type StateDeriv struct {
	LatDot, LonDot, AltDot float64
	VelDot                 math3d.Vec3
	OmegaDot               math3d.Vec3
	QuatDot                math3d.Quat
}

// ControlInput bundles pilot/FCS control surface deflections and throttle for one step.
type ControlInput struct {
	Controls [model.NumControlSlots]float64
	PLA      float64
}

// Aircraft6DOF holds immutable/runtime references for zero-allocation 6-DOF evaluation.
type Aircraft6DOF struct {
	Aero     AeroProvider
	Atmo     AtmoProvider
	Prop     prop.PropulsionModel
	MassKg   float64
	CGCAD    math3d.Vec3
	IBody    math3d.Mat3
	IInvBody math3d.Mat3
	Flags    SimIsolationFlags

	// Scratch buffers owned by Aircraft6DOF to guarantee 0 allocs/op on hot path.
	aeroQ   AeroQuery
	aeroC   AeroCoeffs
	propQ   prop.PropQuery
	propS   prop.PropState
	LastNz  float64
	LastNy  float64
	LastNx  float64
	LastAoA float64
	LastBet float64
	LastM   float64
	LastTas float64
}

// NormalGravityWGS84 computes Somigliana + inverse-square altitude-dependent normal gravity g(lat, h) [m/s^2].
func NormalGravityWGS84(latRad, altM float64) float64 {
	const (
		ge = 9.7803253359
		k  = 0.00193185265241
	)
	if math.IsNaN(latRad) || math.IsInf(latRad, 0) {
		latRad = 0
	}
	if math.IsNaN(altM) || math.IsInf(altM, 0) {
		altM = 0
	}
	s := math.Sin(latRad)
	s2 := s * s
	g0 := ge * (1.0 + k*s2) / math.Sqrt(1.0-coord.WGS84E2*s2)
	// Inverse-square altitude attenuation (strictly attractive at all altitudes).
	altClamped := math.Max(altM, -0.5*coord.WGS84A)
	ratio := 1.0 + altClamped/coord.WGS84A
	return g0 / (ratio * ratio)
}

// StandardAtmo is a lightweight pure-Go ISA 1976 AtmoProvider fallback for standalone/V&V runs.
type StandardAtmo struct{}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func sanitizeQuat(q math3d.Quat) math3d.Quat {
	if !isFinite(q.W) || !isFinite(q.X) || !isFinite(q.Y) || !isFinite(q.Z) || q.NormSq() < 1e-12 {
		return math3d.IdentityQuat()
	}
	return q.Normalized()
}

func (StandardAtmo) Sample(altGeom float64) AtmoState {
	if !isFinite(altGeom) {
		altGeom = 0
	}
	t, p, rho := prop.ISAQuick(altGeom)
	if !isFinite(t) || t < 1.0 {
		t = 216.65
	}
	if !isFinite(p) || p < 0 {
		p = 0
	}
	if !isFinite(rho) || rho < 0 {
		rho = 0
	}
	a := math.Sqrt(1.4 * 287.05287 * t)
	mu := 1.458e-6 * math.Pow(t, 1.5) / (t + 110.4)
	return AtmoState{T: t, P: p, Rho: rho, SpeedOfSound: a, Mu: mu, AltGeopot: altGeom}
}

func (StandardAtmo) Wind(t, altAGL, tas, span float64) WindSample {
	return WindSample{}
}

// EvaluateDeriv computes exact rotating WGS-84 6-DOF state derivatives with zero heap allocations.
func (a *Aircraft6DOF) EvaluateDeriv(s *State6DOF, u *ControlInput, dtProp float64) StateDeriv {
	if a == nil || s == nil {
		return StateDeriv{}
	}
	var zeroCtrl ControlInput
	if u == nil {
		u = &zeroCtrl
	}
	qNorm := sanitizeQuat(s.Quat)
	var atmo AtmoState
	var wind WindSample
	if a.Atmo != nil {
		atmo = a.Atmo.Sample(s.AltM)
	} else {
		atmo = StandardAtmo{}.Sample(s.AltM)
	}

	var ref model.ReferenceGeom
	if a.Aero != nil {
		ref = a.Aero.RefGeom()
	}
	if a.Atmo != nil {
		wind = a.Atmo.Wind(s.TimeS, s.AltM, s.VelBody.Norm(), ref.BRef)
	}

	// Air-relative velocity & angular rates in Body FRD.
	windBody := qNorm.InverseRotateVec(wind.WindNED)
	vAirBody := s.VelBody.Sub(windBody)
	omegaAir := s.OmegaBody.Sub(wind.GustRatesBody)
	va, alpha, beta := coord.AeroAngles(vAirBody)
	mach := 0.0
	if atmo.SpeedOfSound > 1e-3 {
		mach = va / atmo.SpeedOfSound
	}
	a.LastTas, a.LastAoA, a.LastBet, a.LastM = va, alpha, beta, mach

	var fTotal, mTotal math3d.Vec3
	var fAero, mAeroCG math3d.Vec3
	var qS, inv2V float64
	var rMRCBody math3d.Vec3
	hasAero := !a.Flags.DisableAero && a.Aero != nil && va > 0.05

	// 1. Aerodynamic forces & moments (transferred from MRC to instantaneous CG).
	if hasAero {
		inv2V = 0.5 / va
		a.aeroQ.Mach = mach
		a.aeroQ.Alpha = alpha
		a.aeroQ.Beta = beta
		a.aeroQ.Re = atmo.Rho * va * ref.CRef / math.Max(atmo.Mu, 1e-9)
		a.aeroQ.PHat = omegaAir.X * ref.BRef * inv2V
		a.aeroQ.QHat = omegaAir.Y * ref.CRef * inv2V
		a.aeroQ.RHat = omegaAir.Z * ref.BRef * inv2V
		a.aeroQ.AlphaDotHat = 0
		a.aeroQ.BetaDotHat = 0
		a.aeroQ.Controls = u.Controls
		a.aeroQ.HeightAGL = s.AltM
		_ = a.Aero.Lookup(&a.aeroQ, &a.aeroC)

		qbar := 0.5 * atmo.Rho * va * va
		qS = qbar * ref.SRef
		fAero = math3d.Vec3{X: qS * a.aeroC.CX, Y: qS * a.aeroC.CYBody, Z: qS * a.aeroC.CZ}
		mAeroMRC := math3d.Vec3{
			X: qS * ref.BRef * a.aeroC.Cl,
			Y: qS * ref.CRef * a.aeroC.Cm,
			Z: qS * ref.BRef * a.aeroC.Cn,
		}
		rMRCBody = coord.CADToBodyPoint(ref.MRCCAD, a.CGCAD)
		mAeroCG = mAeroMRC.Add(rMRCBody.Cross(fAero))
		fTotal = fTotal.Add(fAero)
		mTotal = mTotal.Add(mAeroCG)
	}

	// 2. Propulsion forces & moments.
	if !a.Flags.DisablePropulsion && a.Prop != nil {
		a.propQ.Mach = mach
		a.propQ.AltGeom = s.AltM
		a.propQ.Atmo = prop.AtmoSample{T: atmo.T, P: atmo.P, Rho: atmo.Rho, SpeedOfSound: atmo.SpeedOfSound}
		a.propQ.PLA = u.PLA
		a.propQ.TVPitchRad = u.Controls[model.SlotTVCPitch]
		a.propQ.TVYawRad = u.Controls[model.SlotTVCYaw]
		a.propQ.CGCAD = a.CGCAD
		a.propQ.OmegaBody = s.OmegaBody
		a.propQ.Dt = dtProp
		_ = a.Prop.Evaluate(&a.propQ, &a.propS)
		fTotal = fTotal.Add(a.propS.ForceBody)
		mTotal = mTotal.Add(a.propS.MomentBody)
	}

	// Specific forces (load factors Nx, Ny, Nz in g's, +Nz upward = -Fz/mg).
	mass := a.MassKg
	if math.IsNaN(mass) || math.IsInf(mass, 0) || mass < 1e-3 {
		mass = 1e-3
	}
	invM := 1.0 / mass
	const gRef = 9.80665
	a.LastNx = (fTotal.X * invM) / gRef
	a.LastNy = (fTotal.Y * invM) / gRef
	a.LastNz = -(fTotal.Z * invM) / gRef

	// 3. Gravity in Body FRD.
	var gBody math3d.Vec3
	if !a.Flags.DisableGravity {
		g := gRef
		if !a.Flags.FlatEarth {
			g = NormalGravityWGS84(s.LatRad, s.AltM)
		}
		gBody = qNorm.InverseRotateVec(math3d.Vec3{Z: g})
	}

	// 4. Earth rotation & NED transport rate.
	vNED := qNorm.RotateVec(s.VelBody)
	var omegaENed, omegaNENed math3d.Vec3
	var latDot, lonDot float64
	if a.Flags.FlatEarth {
		latDot = vNED.X
		lonDot = vNED.Y
		if !a.Flags.DisableEarthRotation {
			sL, cL := math.Sincos(s.LatRad)
			omegaENed = math3d.Vec3{X: coord.WGS84OmegaE * cL, Z: -coord.WGS84OmegaE * sL}
		}
	} else {
		sL, cL := math.Sincos(s.LatRad)
		denom := math.Sqrt(1.0 - coord.WGS84E2*sL*sL)
		rN := coord.WGS84A / denom
		rM := coord.WGS84A * (1.0 - coord.WGS84E2) / (denom * denom * denom)
		rmDenom := rM + s.AltM
		if math.IsNaN(rmDenom) || math.IsInf(rmDenom, 0) || rmDenom < 1.0 {
			rmDenom = 1.0
		}
		rnDenom := rN + s.AltM
		if math.IsNaN(rnDenom) || math.IsInf(rnDenom, 0) || rnDenom < 1.0 {
			rnDenom = 1.0
		}
		latDot = vNED.X / rmDenom
		cosSafe := math.Max(math.Abs(cL), 1e-6)
		lonDot = vNED.Y / (rnDenom * cosSafe)
		omegaNENed = math3d.Vec3{X: lonDot * cL, Y: -latDot, Z: -lonDot * sL}
		if !a.Flags.DisableEarthRotation {
			omegaENed = math3d.Vec3{X: coord.WGS84OmegaE * cL, Z: -coord.WGS84OmegaE * sL}
		}
	}

	omegaEBody := qNorm.InverseRotateVec(omegaENed)
	omegaRelNEDBody := s.OmegaBody.Sub(qNorm.InverseRotateVec(omegaENed.Add(omegaNENed)))

	// Translational EOM: V_dot = F/m + g_b - (omega_b/i + omega_e) x V_b
	// Note: omega_b/i = omega_b/e + omega_e -> (omega_b/e + 2*omega_e) x V_b = (omega_b/i + omega_e) x V_b.
	velDot := fTotal.Scale(invM).Add(gBody).Sub(s.OmegaBody.Add(omegaEBody).Cross(s.VelBody))

	// 1-pass fixed-point update for unsteady AlphaDotHat / BetaDotHat damping derivatives.
	if hasAero {
		uw2 := vAirBody.X*vAirBody.X + vAirBody.Z*vAirBody.Z
		if uw2 > 1e-6 {
			alphaDot := (vAirBody.X*velDot.Z - vAirBody.Z*velDot.X) / uw2
			vDot := (vAirBody.X*velDot.X + vAirBody.Y*velDot.Y + vAirBody.Z*velDot.Z) / va
			betaDot := (velDot.Y*va - vAirBody.Y*vDot) / (va * math.Sqrt(uw2))
			if math.Abs(alphaDot) > 1e-12 || math.Abs(betaDot) > 1e-12 {
				a.aeroQ.AlphaDotHat = alphaDot * ref.CRef * inv2V
				a.aeroQ.BetaDotHat = betaDot * ref.BRef * inv2V
				_ = a.Aero.Lookup(&a.aeroQ, &a.aeroC)
				fAero2 := math3d.Vec3{X: qS * a.aeroC.CX, Y: qS * a.aeroC.CYBody, Z: qS * a.aeroC.CZ}
				mAeroMRC2 := math3d.Vec3{
					X: qS * ref.BRef * a.aeroC.Cl,
					Y: qS * ref.CRef * a.aeroC.Cm,
					Z: qS * ref.BRef * a.aeroC.Cn,
				}
				mAeroCG2 := mAeroMRC2.Add(rMRCBody.Cross(fAero2))
				fTotal = fTotal.Sub(fAero).Add(fAero2)
				mTotal = mTotal.Sub(mAeroCG).Add(mAeroCG2)
				a.LastNx = (fTotal.X * invM) / gRef
				a.LastNy = (fTotal.Y * invM) / gRef
				a.LastNz = -(fTotal.Z * invM) / gRef
				velDot = fTotal.Scale(invM).Add(gBody).Sub(s.OmegaBody.Add(omegaEBody).Cross(s.VelBody))
			}
		}
	}

	// Rotational EOM: omega_dot = I^-1 * (M - omega x (I * omega))
	iOmega := a.IBody.MulVec(s.OmegaBody)
	omegaDot := a.IInvBody.MulVec(mTotal.Sub(s.OmegaBody.Cross(iOmega)))

	// Quaternion kinematics with Baumgarte norm stabilization.
	qDot := qNorm.Derivative(omegaRelNEDBody)
	qRaw := s.Quat
	if !isFinite(qRaw.W) || !isFinite(qRaw.X) || !isFinite(qRaw.Y) || !isFinite(qRaw.Z) || qRaw.NormSq() < 1e-12 {
		qRaw = qNorm
	}
	errNorm := 1.0 - qRaw.NormSq()
	const kQuat = 1.0
	qDot.W += kQuat * errNorm * qRaw.W
	qDot.X += kQuat * errNorm * qRaw.X
	qDot.Y += kQuat * errNorm * qRaw.Y
	qDot.Z += kQuat * errNorm * qRaw.Z

	return StateDeriv{
		LatDot:   latDot,
		LonDot:   lonDot,
		AltDot:   -vNED.Z,
		VelDot:   velDot,
		OmegaDot: omegaDot,
		QuatDot:  qDot,
	}
}

func addStateDeriv(s State6DOF, d StateDeriv, h float64) State6DOF {
	return State6DOF{
		TimeS:     s.TimeS + h,
		LatRad:    s.LatRad + h*d.LatDot,
		LonRad:    s.LonRad + h*d.LonDot,
		AltM:      s.AltM + h*d.AltDot,
		VelBody:   s.VelBody.Add(d.VelDot.Scale(h)),
		OmegaBody: s.OmegaBody.Add(d.OmegaDot.Scale(h)),
		Quat: math3d.Quat{
			W: s.Quat.W + h*d.QuatDot.W,
			X: s.Quat.X + h*d.QuatDot.X,
			Y: s.Quat.Y + h*d.QuatDot.Y,
			Z: s.Quat.Z + h*d.QuatDot.Z,
		},
	}
}

// StepRK4 advances State6DOF by fixed timestep dt [s] using 4th-order Runge-Kutta (0 allocs/op).
func (a *Aircraft6DOF) StepRK4(s *State6DOF, u *ControlInput, dt float64) {
	if a == nil || s == nil || math.IsNaN(dt) || math.IsInf(dt, 0) || dt == 0 {
		return
	}
	s.Quat = sanitizeQuat(s.Quat)
	var zeroCtrl ControlInput
	if u == nil {
		u = &zeroCtrl
	}
	k1 := a.EvaluateDeriv(s, u, 0)
	s2 := addStateDeriv(*s, k1, 0.5*dt)
	k2 := a.EvaluateDeriv(&s2, u, 0)
	s3 := addStateDeriv(*s, k2, 0.5*dt)
	k3 := a.EvaluateDeriv(&s3, u, 0)
	s4 := addStateDeriv(*s, k3, dt)
	k4 := a.EvaluateDeriv(&s4, u, dt)

	c := dt / 6.0
	s.TimeS += dt
	s.LatRad += c * (k1.LatDot + 2*k2.LatDot + 2*k3.LatDot + k4.LatDot)
	s.LonRad += c * (k1.LonDot + 2*k2.LonDot + 2*k3.LonDot + k4.LonDot)
	s.AltM += c * (k1.AltDot + 2*k2.AltDot + 2*k3.AltDot + k4.AltDot)
	s.VelBody = s.VelBody.Add(k1.VelDot.Add(k2.VelDot.Scale(2)).Add(k3.VelDot.Scale(2)).Add(k4.VelDot).Scale(c))
	s.OmegaBody = s.OmegaBody.Add(k1.OmegaDot.Add(k2.OmegaDot.Scale(2)).Add(k3.OmegaDot.Scale(2)).Add(k4.OmegaDot).Scale(c))
	s.Quat = sanitizeQuat(math3d.Quat{
		W: s.Quat.W + c*(k1.QuatDot.W+2*k2.QuatDot.W+2*k3.QuatDot.W+k4.QuatDot.W),
		X: s.Quat.X + c*(k1.QuatDot.X+2*k2.QuatDot.X+2*k3.QuatDot.X+k4.QuatDot.X),
		Y: s.Quat.Y + c*(k1.QuatDot.Y+2*k2.QuatDot.Y+2*k3.QuatDot.Y+k4.QuatDot.Y),
		Z: s.Quat.Z + c*(k1.QuatDot.Z+2*k2.QuatDot.Z+2*k3.QuatDot.Z+k4.QuatDot.Z),
	})
}
