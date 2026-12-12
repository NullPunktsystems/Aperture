// Package highspeed implements Aperture's transonic, supersonic, and high-AoA
// fighter aerodynamics solvers: Korn drag-divergence Mach M_dd, Lock fourth-power
// wave drag rise, transonic buffet & AC shift, exact oblique shock (theta-beta-M)
// and Prandtl-Meyer (nu(M)) 2D shock-expansion, noise-immune Eminton-Lord
// Supersonic Area Rule wave drag, Polhamus delta/LERX vortex lift & breakdown,
// Viterna post-stall [-180, +180] blending, Cn_beta_dyn/LCDP departure metrics,
// and Eckert supersonic convective heat flux.
package highspeed

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const gamma = atmo.Gamma // 1.4

// TransonicResult reports transonic drag divergence, wave drag, AC shift, and buffet status.
type TransonicResult struct {
	Mdd          float64 // Drag divergence Mach number
	Mcr          float64 // Critical Mach number
	CDWave       float64 // Transonic wave drag rise
	DeltaXacFrac float64 // Aft shift of aerodynamic center (delta x_ac / c)
	DeltaCmTuck  float64 // Mach tuck pitching moment increment
	CLBuffet     float64 // Estimated buffet onset CL at this Mach
	InBuffet     bool
}

// EvaluateTransonic computes Korn M_dd, Lock fourth-power wave drag rise, AC shift,
// and buffet boundary for a swept wing at (mach, cl).
func EvaluateTransonic(mach, cl, tc, sweepQuarterC float64, supercritical bool) TransonicResult {
	for _, v := range []float64{mach, cl, tc, sweepQuarterC} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return TransonicResult{}
		}
	}
	if mach < 0 {
		mach = 0
	}
	if tc < 0 {
		tc = 0
	}
	kappaA := 0.87
	if supercritical {
		kappaA = 0.95
	}
	cosL := math.Max(0.3, math.Cos(sweepQuarterC))
	mdd := kappaA/cosL - tc/(cosL*cosL) - math.Abs(cl)/(10.0*cosL*cosL*cosL)
	// Lock's criterion: d(CDw)/dM = 0.1 at Mdd => M_cr = Mdd - (0.1/80)^(1/3)
	mcr := mdd - math.Cbrt(0.1/80.0)

	var cdw float64
	if mach > mcr {
		dm := mach - mcr
		if mach <= mdd+0.08 {
			cdw = 20.0 * dm * dm * dm * dm
		} else {
			// Cap transonic rise before blending into supersonic Area Rule
			dmCap := (mdd + 0.08) - mcr
			cdw = 20.0 * dmCap * dmCap * dmCap * dmCap
		}
	}

	// Smooth AC shift from 0.25c -> 0.50c across M in [Mcr, 1.25]
	var s float64
	if mach > mcr {
		u := math.Min(1.0, (mach-mcr)/math.Max(0.05, 1.25-mcr))
		s = u * u * (3.0 - 2.0*u) // C1 smoothstep
	}
	dxac := 0.25 * s
	dcmTuck := -cl * dxac

	// Transonic buffet onset envelope
	clBuff0 := 0.85
	if supercritical {
		clBuff0 = 0.95
	}
	var clBuff float64
	if mach <= mcr {
		clBuff = clBuff0 * cosL * cosL
	} else {
		ratio := math.Min(1.0, (mach-mcr)/0.22)
		clBuff = clBuff0 * cosL * cosL * (1.0 - 0.7*ratio*ratio)
	}

	return TransonicResult{
		Mdd:          mdd,
		Mcr:          mcr,
		CDWave:       cdw,
		DeltaXacFrac: dxac,
		DeltaCmTuck:  dcmTuck,
		CLBuffet:     clBuff,
		InBuffet:     math.Abs(cl) > clBuff,
	}
}

// ObliqueShockResult holds exact weak oblique-shock Rankine-Hugoniot jump ratios.
type ObliqueShockResult struct {
	BetaRad  float64 // Shock wave angle beta [rad]
	M2       float64 // Downstream Mach number
	P2OverP1 float64 // Static pressure ratio
	T2OverT1 float64 // Static temperature ratio
	Pt2Over1 float64 // Total pressure recovery
	Detached bool    // True if theta > theta_max(M1)
}

// ObliqueShock solves the exact theta-beta-M relation for the weak oblique shock
// at upstream Mach M1 > 1 and flow deflection angle theta > 0 [rad].
func ObliqueShock(m1, theta float64) (ObliqueShockResult, error) {
	if math.IsNaN(m1) || math.IsInf(m1, 0) || math.IsNaN(theta) || math.IsInf(theta, 0) || m1 <= 1.0 {
		return ObliqueShockResult{}, errors.New("highspeed: oblique shock requires finite M1 > 1 and finite theta")
	}
	if theta <= 0 {
		return ObliqueShockResult{
			BetaRad:  math.Asin(1.0 / m1),
			M2:       m1,
			P2OverP1: 1,
			T2OverT1: 1,
			Pt2Over1: 1,
		}, nil
	}

	mu := math.Asin(1.0 / m1)
	// Find theta_max by scanning/golden-section for beta_max in (mu, pi/2)
	thetaOfBeta := func(b float64) float64 {
		sb := math.Sin(b)
		m1n2 := m1 * m1 * sb * sb
		num := 2.0 * (1.0 / math.Tan(b)) * (m1n2 - 1.0)
		den := m1*m1*(gamma+math.Cos(2.0*b)) + 2.0
		return math.Atan(num / den)
	}

	// Golden section search for maximum deflection betaMax
	lo, hi := mu+1e-7, 0.5*math.Pi-1e-7
	const phi = 0.6180339887498949
	detachedNormal := func() ObliqueShockResult {
		m12 := m1 * m1
		p2p1 := 1.0 + (2.0*gamma/(gamma+1.0))*(m12-1.0)
		m2 := math.Sqrt((1.0 + 0.5*(gamma-1.0)*m12) / (gamma*m12 - 0.5*(gamma-1.0)))
		rho2rho1 := ((gamma + 1.0) * m12) / (2.0 + (gamma-1.0)*m12)
		t2t1 := p2p1 / rho2rho1
		pt2pt1 := math.Pow(rho2rho1, gamma/(gamma-1.0)) * math.Pow(1.0/p2p1, 1.0/(gamma-1.0))
		return ObliqueShockResult{
			BetaRad:  0.5 * math.Pi,
			M2:       m2,
			P2OverP1: p2p1,
			T2OverT1: t2t1,
			Pt2Over1: pt2pt1,
			Detached: true,
		}
	}
	if lo >= hi {
		return detachedNormal(), nil
	}
	for i := 0; i < 45; i++ {
		b1 := hi - phi*(hi-lo)
		b2 := lo + phi*(hi-lo)
		if thetaOfBeta(b1) < thetaOfBeta(b2) {
			lo = b1
		} else {
			hi = b2
		}
	}
	betaMax := 0.5 * (lo + hi)
	thetaMax := thetaOfBeta(betaMax)
	if theta > thetaMax {
		// Detached bow shock: return normal shock state with Detached=true
		return detachedNormal(), nil
	}

	// Bracketed Newton-bisection on [mu, betaMax] for weak shock solution to < 1e-13
	a, b := mu, betaMax
	beta := 0.5 * (a + b)
	for i := 0; i < 60; i++ {
		f := thetaOfBeta(beta) - theta
		if math.Abs(f) < 1e-13 {
			break
		}
		if f < 0 {
			a = beta
		} else {
			b = beta
		}
		eps := 1e-7
		df := (thetaOfBeta(beta+eps) - thetaOfBeta(beta-eps)) / (2 * eps)
		next := beta - f/df
		if next <= a || next >= b || math.IsNaN(next) {
			beta = 0.5 * (a + b)
		} else {
			beta = next
		}
	}

	mn1 := m1 * math.Sin(beta)
	mn12 := mn1 * mn1
	p2p1 := 1.0 + (2.0*gamma/(gamma+1.0))*(mn12-1.0)
	rho2rho1 := ((gamma + 1.0) * mn12) / (2.0 + (gamma-1.0)*mn12)
	t2t1 := p2p1 / rho2rho1
	mn2 := math.Sqrt((1.0 + 0.5*(gamma-1.0)*mn12) / (gamma*mn12 - 0.5*(gamma-1.0)))
	m2 := mn2 / math.Max(1e-9, math.Sin(beta-theta))
	pt2pt1 := math.Pow(rho2rho1, gamma/(gamma-1.0)) * math.Pow(1.0/p2p1, 1.0/(gamma-1.0))

	return ObliqueShockResult{
		BetaRad:  beta,
		M2:       m2,
		P2OverP1: p2p1,
		T2OverT1: t2t1,
		Pt2Over1: pt2pt1,
		Detached: false,
	}, nil
}

// PrandtlMeyerNu returns the exact Prandtl-Meyer expansion angle nu(M) [rad] for M >= 1.
func PrandtlMeyerNu(m float64) float64 {
	if math.IsNaN(m) || m <= 1.0 {
		return 0
	}
	if math.IsInf(m, 1) {
		return 0.5 * math.Pi * (math.Sqrt((gamma+1.0)/(gamma-1.0)) - 1.0)
	}
	k := math.Sqrt((gamma + 1.0) / (gamma - 1.0))
	m2m1 := math.Sqrt(m*m - 1.0)
	return k*math.Atan(m2m1/k) - math.Atan(m2m1)
}

// InversePrandtlMeyer inverts nu(M) = targetNu [rad] via Newton-Raphson to < 1e-13.
func InversePrandtlMeyer(targetNu float64) (float64, error) {
	if math.IsNaN(targetNu) || math.IsInf(targetNu, 0) {
		return 0, errors.New("highspeed: non-finite Prandtl-Meyer angle")
	}
	if targetNu < 0 {
		return 1.0, errors.New("highspeed: negative Prandtl-Meyer angle")
	}
	nuMax := 0.5 * math.Pi * (math.Sqrt((gamma+1.0)/(gamma-1.0)) - 1.0)
	if targetNu >= nuMax {
		return 0, errors.New("highspeed: Prandtl-Meyer angle exceeds vacuum limit")
	}
	if targetNu == 0 {
		return 1.0, nil
	}
	m := 1.0 + 1.5*targetNu
	for i := 0; i < 50; i++ {
		f := PrandtlMeyerNu(m) - targetNu
		if math.Abs(f) < 1e-13 {
			return m, nil
		}
		// Exact derivative d(nu)/dM = sqrt(M^2 - 1) / (M * (1 + (gamma-1)/2 * M^2))
		df := math.Sqrt(m*m-1.0) / (m * (1.0 + 0.5*(gamma-1.0)*m*m))
		step := f / df
		m -= step
		if m <= 1.0000001 {
			m = 1.0000001
		}
		if math.Abs(step) < 1e-13 {
			return m, nil
		}
	}
	return m, nil
}

// CpProfile2D holds the 2D supersonic upper and lower surface pressure coefficient
// distributions Cp(x/c) along with integrated section lift, wave drag, and pitching moment.
type CpProfile2D struct {
	UpperX  []float64 // chord fractions x/c in [0, 1]
	UpperCp []float64
	LowerX  []float64
	LowerCp []float64
	Cl      float64
	Cdw     float64
	CmC2    float64
}

// ShockExpansion2DProfile computes nonlinear supersonic upper and lower surface Cp(x/c)
// distributions along with integrated Cl, Cd_wave, and Cm_c2 for a 2D airfoil section
// using exact oblique-shock + Prandtl-Meyer shock-expansion marching.
func ShockExpansion2DProfile(sec *aero.AirfoilSection, mach, alpha float64) (CpProfile2D, error) {
	if sec == nil || len(sec.Points) < 4 || mach <= 1.02 || math.IsNaN(mach) || math.IsInf(mach, 0) || math.IsNaN(alpha) || math.IsInf(alpha, 0) {
		return CpProfile2D{}, errors.New("highspeed: ShockExpansion2D requires supersonic M > 1.02 and valid section")
	}
	// Locate LE index (min X) and chord bounds for normalized x/c output.
	leIdx := 0
	xMin := sec.Points[0].X
	xMax := sec.Points[0].X
	for i, p := range sec.Points {
		if p.X < sec.Points[leIdx].X {
			leIdx = i
		}
		if p.X < xMin {
			xMin = p.X
		}
		if p.X > xMax {
			xMax = p.X
		}
	}
	chord := xMax - xMin
	if chord <= 1e-9 {
		chord = 1.0
	}

	// Upper surface: LE -> TE (reverse of 0..leIdx)
	// Lower surface: LE -> TE (leIdx..len-1)
	marchSide := func(pts []math3d.Vec2, isUpper bool) (xs, cps []float64, fx, fy, mom float64, e error) {
		mCur := mach
		pCur := 1.0 // p / p_inf
		thetaPrev := alpha
		if !isUpper {
			thetaPrev = -alpha
		}
		xs = make([]float64, 0, len(pts))
		cps = make([]float64, 0, len(pts))
		for i := 0; i < len(pts)-1; i++ {
			dx := pts[i+1].X - pts[i].X
			dy := pts[i+1].Y - pts[i].Y
			if dx <= 1e-9 {
				continue
			}
			slope := math.Atan2(dy, dx)
			var flowDefl float64 // Positive = compression (into flow), negative = expansion
			if isUpper {
				flowDefl = slope - thetaPrev
				thetaPrev = slope
			} else {
				flowDefl = -slope - thetaPrev
				thetaPrev = -slope
			}
			if flowDefl > 1e-9 {
				sh, er := ObliqueShock(mCur, flowDefl)
				if er != nil {
					return nil, nil, 0, 0, 0, er
				}
				mCur = sh.M2
				pCur *= sh.P2OverP1
			} else if flowDefl < -1e-9 {
				nu2 := PrandtlMeyerNu(mCur) + math.Abs(flowDefl)
				m2, er := InversePrandtlMeyer(nu2)
				if er != nil {
					return nil, nil, 0, 0, 0, er
				}
				pRatio := math.Pow((1.0+0.5*(gamma-1.0)*mCur*mCur)/(1.0+0.5*(gamma-1.0)*m2*m2), gamma/(gamma-1.0))
				mCur = m2
				pCur *= pRatio
			}
			cp := (2.0 / (gamma * mach * mach)) * (pCur - 1.0)
			xm := 0.5 * (pts[i].X + pts[i+1].X)
			ym := 0.5 * (pts[i].Y + pts[i+1].Y)
			xs = append(xs, (xm-xMin)/chord)
			cps = append(cps, cp)
			if isUpper {
				// Outward normal on upper surface is (-dy, dx), pressure acts inward: (+dy, -dx)
				dfx := cp * dy
				dfy := -cp * dx
				fx += dfx
				fy += dfy
				mom += -(xm-0.5)*dfy + ym*dfx
			} else {
				// Outward normal on lower surface is (dy, -dx), pressure acts inward: (-dy, +dx)
				dfx := -cp * dy
				dfy := cp * dx
				fx += dfx
				fy += dfy
				mom += -(xm-0.5)*dfy + ym*dfx
			}
		}
		return xs, cps, fx, fy, mom, nil
	}

	upper := make([]math3d.Vec2, leIdx+1)
	for i := 0; i <= leIdx; i++ {
		upper[i] = sec.Points[leIdx-i]
	}
	lower := sec.Points[leIdx:]

	uX, uCp, fxU, fyU, mU, err := marchSide(upper, true)
	if err != nil {
		return CpProfile2D{}, err
	}
	lX, lCp, fxL, fyL, mL, err := marchSide(lower, false)
	if err != nil {
		return CpProfile2D{}, err
	}
	fx, fy := fxU+fxL, fyU+fyL
	ca, sa := math.Cos(alpha), math.Sin(alpha)
	return CpProfile2D{
		UpperX:  uX,
		UpperCp: uCp,
		LowerX:  lX,
		LowerCp: lCp,
		Cl:      fy*ca - fx*sa,
		Cdw:     fx*ca + fy*sa,
		CmC2:    mU + mL,
	}, nil
}

// ShockExpansion2D computes nonlinear supersonic Cl, Cd_wave, and Cm_c2 for a 2D
// airfoil section (e.g., diamond or biconvex) using exact oblique-shock + Prandtl-Meyer
// shock-expansion marching along upper and lower surfaces.
func ShockExpansion2D(sec *aero.AirfoilSection, mach, alpha float64) (cl, cdw, cmC2 float64, err error) {
	prof, err := ShockExpansion2DProfile(sec, mach, alpha)
	if err != nil {
		return 0, 0, 0, err
	}
	return prof.Cl, prof.Cdw, prof.CmC2, nil
}

// EmintonLordWaveDrag computes the exact noise-immune Supersonic Area Rule zero-lift
// wave drag D_w / q [m^2] and CD_wave = (D_w / q) / S_ref directly from Mach-cut
// cross-sectional area distributions A(x, theta).
func EmintonLordWaveDrag(dist aero.AreaDistribution, sRef float64) (dwOverQ, cdWave float64, err error) {
	if len(dist.XStations) < 5 || len(dist.Areas) == 0 || math.IsNaN(dist.Length) || math.IsInf(dist.Length, 0) || dist.Length <= 0 {
		return 0, 0, errors.New("highspeed: invalid AreaDistribution")
	}
	for _, x := range dist.XStations {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, 0, errors.New("highspeed: non-finite XStation in AreaDistribution")
		}
	}
	for _, areaCut := range dist.Areas {
		for _, a := range areaCut {
			if math.IsNaN(a) || math.IsInf(a, 0) {
				return 0, 0, errors.New("highspeed: non-finite area in AreaDistribution")
			}
		}
	}
	x0 := dist.XStations[0]
	L := dist.Length

	// Select interior stations xi in (0, 1) strictly avoiding 0 and 1 singularities
	var xi []float64
	var idxList []int
	for i, x := range dist.XStations {
		u := (x - x0) / L
		if u > 1e-5 && u < 1.0-1e-5 {
			xi = append(xi, u)
			idxList = append(idxList, i)
		}
	}
	n := len(xi)
	if n < 3 {
		return 0, 0, errors.New("highspeed: need at least 3 interior x stations")
	}

	// Build symmetric positive-definite Eminton-Lord (1955) kernel matrix P:
	// P_ij = 0.5*(xi_i - xi_j)^2 * ln((a+b-2ab-2*sab)/(a+b-2ab+2*sab)) + 2*(a+b-2ab)*sab
	// where sab = sqrt(a*b*(1-a)*(1-b)). On diagonal (a==b): P_ii = 4*a^2*(1-a)^2.
	P := make([]float64, n*n)
	for i := 0; i < n; i++ {
		a := xi[i]
		P[i*n+i] = 4.0 * a * a * (1.0 - a) * (1.0 - a)
		for j := i + 1; j < n; j++ {
			b := xi[j]
			abTerm := a + b - 2.0*a*b
			sab := math.Sqrt(a * b * (1.0 - a) * (1.0 - b))
			num := abTerm - 2.0*sab
			den := abTerm + 2.0*sab
			var val float64
			if num > 1e-18 && den > 1e-18 {
				val = 0.5*(a-b)*(a-b)*math.Log(num/den) + 2.0*abTerm*sab
			} else {
				val = 2.0 * abTerm * sab
			}
			P[i*n+j] = val
			P[j*n+i] = val
		}
	}

	lu, err := linalg.FactorLU(n, P)
	if err != nil {
		return 0, 0, err
	}

	// Precompute base-area ramp function u(xi)
	uRamp := make([]float64, n)
	for i, u := range xi {
		uRamp[i] = (math.Acos(1.0-2.0*u) - 2.0*(1.0-2.0*u)*math.Sqrt(u*(1.0-u))) / math.Pi
	}

	var sumDwQ float64
	S := make([]float64, n)
	for _, areaCut := range dist.Areas {
		if len(areaCut) != len(dist.XStations) {
			return 0, 0, errors.New("highspeed: area cut length mismatch")
		}
		aBase := areaCut[len(areaCut)-1]
		for i, origIdx := range idxList {
			S[i] = areaCut[origIdx] - aBase*uRamp[i]
		}
		cVec, err := lu.Solve(S)
		if err != nil {
			return 0, 0, err
		}
		var stc float64
		for i := 0; i < n; i++ {
			stc += S[i] * cVec[i]
		}
		// Eminton-Lord (1955) exact wave drag per roll angle:
		// D_w / q = (4 / (pi * L^2)) * A_base^2 + (pi / L^2) * S^T P^{-1} S
		dwCut := (4.0/(math.Pi*L*L))*aBase*aBase + (math.Pi/(L*L))*stc
		sumDwQ += dwCut
	}
	dwOverQ = sumDwQ / float64(len(dist.Areas))
	if !math.IsNaN(sRef) && !math.IsInf(sRef, 0) && sRef > 0 {
		cdWave = dwOverQ / sRef
	}
	return dwOverQ, cdWave, nil
}

// PolhamusResult separates potential and vortex lift for slender delta / LERX wings.
type PolhamusResult struct {
	CLPotential     float64
	CLVortex        float64
	CLTotal         float64
	CDi             float64
	AlphaBreakdown  float64 // Estimated vortex breakdown onset [rad]
	VortexBreakdown bool
}

// PolhamusVortexLift computes slender-delta / LERX leading-edge suction vortex lift
// with Wentz-Kohlman breakdown roll-off.
func PolhamusVortexLift(alpha, kp, kv, sweepLE float64) PolhamusResult {
	for _, v := range []float64{alpha, kp, kv, sweepLE} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return PolhamusResult{}
		}
	}
	// Wentz-Kohlman empirical breakdown onset angle (rad) vs LE sweep (50..75 deg)
	degLE := sweepLE * 180.0 / math.Pi
	degBD := 12.0 + math.Max(0, math.Min(30.0, (degLE-50.0)*1.05))
	alphaBD := degBD * math.Pi / 180.0

	absA := math.Abs(alpha)
	signA := 1.0
	if alpha < 0 {
		signA = -1.0
	}
	s, c := math.Sin(absA), math.Cos(absA)
	clP := kp * s * c * c
	clV := kv * s * s * c

	rollOff := 1.0
	breakdown := absA > alphaBD
	if breakdown {
		da := absA - alphaBD
		rollOff = math.Exp(-(da / 0.22) * (da / 0.22))
		clV *= rollOff
	}
	clTot := signA * (clP + clV)
	// Exact identity: clTot * tan(alpha) = (kp*sin*cos + kv*sin^2*rollOff) * sin, avoiding 0*Inf at alpha=±pi/2.
	cdi := s * (kp*s*c + kv*s*s*rollOff)
	return PolhamusResult{
		CLPotential:     signA * clP,
		CLVortex:        signA * clV,
		CLTotal:         clTot,
		CDi:             math.Abs(cdi),
		AlphaBreakdown:  alphaBD,
		VortexBreakdown: breakdown,
	}
}

// ViternaPostStall smoothly blends attached aerodynamic (cl, cd) into flat-plate
// crossflow aerodynamics across [-180 deg, +180 deg] for 6-DOF spin/departure continuity.
func ViternaPostStall(alpha, alphaStall, clStall, cdStall, ar float64) (cl, cd float64) {
	if math.IsNaN(clStall) || math.IsInf(clStall, 0) {
		clStall = 0
	}
	if math.IsNaN(cdStall) || math.IsInf(cdStall, 0) {
		cdStall = 0
	}
	if math.IsNaN(ar) || math.IsInf(ar, 0) || ar < 0 {
		ar = 0
	}
	if math.IsNaN(alpha) || math.IsInf(alpha, 0) || math.IsNaN(alphaStall) || math.IsInf(alphaStall, 0) {
		return clStall, cdStall
	}
	if alphaStall <= 1e-4 {
		alphaStall = 1e-4
	} else if alphaStall > 0.5*math.Pi-1e-3 {
		alphaStall = 0.5*math.Pi - 1e-3
	}
	absA := math.Abs(alpha)
	if absA <= alphaStall {
		return clStall, cdStall
	}
	signA := 1.0
	if alpha < 0 {
		signA = -1.0
	}
	// Map absA into [0, pi/2] symmetry for deep post-stall
	aEff := absA
	if aEff > 0.5*math.Pi {
		aEff = math.Pi - aEff
	}
	cdMax := math.Min(2.0, 1.11+0.018*ar)
	sS, cS := math.Sin(alphaStall), math.Cos(alphaStall)
	b1 := cdMax
	a1 := 0.5 * b1
	a2 := (clStall - cdMax*sS*cS) * (sS / (cS * cS))
	b2 := (cdStall - cdMax*sS*sS) / cS

	s, c := math.Sin(aEff), math.Cos(aEff)
	clPost := a1*math.Sin(2.0*aEff) + a2*(c*c/math.Max(0.05, s))
	cdPost := b1*s*s + b2*c
	if absA > 0.5*math.Pi {
		clPost = -clPost
	}
	// C1 blend over [alphaStall, alphaStall + 10 deg]
	const blendW = 10.0 * math.Pi / 180.0
	if absA < alphaStall+blendW {
		u := (absA - alphaStall) / blendW
		w := u * u * (3.0 - 2.0*u)
		return signA * (clStall*(1.0-w) + clPost*w), cdStall*(1.0-w) + cdPost*w
	}
	return signA * clPost, cdPost
}

// DepartureMetrics computes fighter high-AoA dynamic directional stability (Cn_beta_dyn)
// and Lateral Control Departure Parameter (LCDP).
func DepartureMetrics(alpha, cnBeta, clBeta, cnDa, clDa, ixx, izz float64) (cnBetaDyn, lcdp float64) {
	for _, v := range []float64{alpha, cnBeta, clBeta, cnDa, clDa, ixx, izz} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, 0
		}
	}
	if ixx <= 0 {
		ixx = 1.0
	}
	cnBetaDyn = cnBeta*math.Cos(alpha) - (izz/ixx)*clBeta*math.Sin(alpha)
	if math.Abs(clDa) > 1e-9 {
		lcdp = cnBeta - clBeta*(cnDa/clDa)
	}
	return cnBetaDyn, lcdp
}

// SupersonicHeatFlux estimates convective aerodynamic heating q_w [W/m^2] via
// Eckert reference enthalpy and Reynolds analogy (St = Cf / (2 * Pr^(2/3))).
func SupersonicHeatFlux(mach, ue, cf, tWall float64, state atmo.AtmoState) float64 {
	if math.IsNaN(mach) || math.IsInf(mach, 0) ||
		math.IsNaN(ue) || math.IsInf(ue, 0) ||
		math.IsNaN(cf) || math.IsInf(cf, 0) ||
		math.IsNaN(state.T) || math.IsInf(state.T, 0) || state.T <= 0 ||
		math.IsNaN(state.Rho) || math.IsInf(state.Rho, 0) || state.Rho <= 0 ||
		mach <= 0.5 || cf <= 0 {
		return 0
	}
	const cpAir = 1004.5 // [J/(kg*K)]
	const pr = 0.71
	const rRec = 0.89
	tRec := state.T * (1.0 + rRec*0.5*(gamma-1.0)*mach*mach)
	if math.IsNaN(tWall) || math.IsInf(tWall, 0) || tWall <= 0 {
		tWall = 300.0
	}
	tStar := state.T * (0.5 + 0.039*mach*mach + 0.5*(tWall/state.T))
	rhoStar := state.Rho * (state.T / tStar)
	st := cf / (2.0 * math.Pow(pr, 2.0/3.0))
	return rhoStar * ue * st * cpAir * (tRec - tWall)
}

// ComputeLoadDrivenRibEtas returns strictly increasing non-uniform span stations
// eta in [0, 1] with denser rib spacing where root bending moment, shear force,
// and supersonic shock-expansion pressure gradient peak.
func ComputeLoadDrivenRibEtas(w model.WingSpec, nLimitPos float64, maxRibs int) []float64 {
	if maxRibs <= 0 {
		maxRibs = 12
	}
	if maxRibs < 2 {
		return []float64{0, 1}
	}
	if maxRibs > 64 {
		maxRibs = 64
	}
	if math.IsNaN(nLimitPos) || math.IsInf(nLimitPos, 0) || nLimitPos <= 0 {
		nLimitPos = 9.0
	}

	const nGrid = 64
	etas := make([]float64, nGrid+1)
	chords := make([]float64, nGrid+1)
	for i := 0; i <= nGrid; i++ {
		eta := float64(i) / float64(nGrid)
		etas[i] = eta
		chords[i] = evalWingChordAtEta(w, eta)
	}

	// Mean chord for Schrenk lift blending (50% elliptical + 50% chord-proportional).
	cMean := 0.0
	for i := 0; i < nGrid; i++ {
		cMean += 0.5 * (chords[i] + chords[i+1]) / float64(nGrid)
	}
	if cMean <= 1e-6 {
		cMean = 1.0
	}

	lift := make([]float64, nGrid+1)
	for i, eta := range etas {
		ellip := (4.0 / math.Pi) * math.Sqrt(math.Max(0, 1.0-eta*eta))
		lift[i] = 0.5*(chords[i]/cMean) + 0.5*ellip
	}

	// Integrate from tip (eta=1) to root (eta=0) for shear Vz and bending moment Mx.
	dEta := 1.0 / float64(nGrid)
	vz := make([]float64, nGrid+1)
	mx := make([]float64, nGrid+1)
	for i := nGrid - 1; i >= 0; i-- {
		vz[i] = vz[i+1] + 0.5*(lift[i]+lift[i+1])*dEta
	}
	for i := nGrid - 1; i >= 0; i-- {
		mx[i] = mx[i+1] + 0.5*(vz[i]+vz[i+1])*dEta
	}

	vzMax := math.Max(1e-9, vz[0])
	mxMax := math.Max(1e-9, mx[0])

	// Supersonic shock-expansion chordwise pressure-gradient intensity at M=2.0, alpha=5 deg.
	tc := estimateWingThicknessRatio(w)
	cpGrad := supersonicCpRange(tc, 2.0, 5.0*math.Pi/180.0)
	gFactor := math.Min(2.0, math.Max(0.5, nLimitPos/6.0))
	cpFactor := math.Min(1.5, math.Max(0.0, cpGrad))

	weights := make([]float64, nGrid+1)
	for i := 0; i <= nGrid; i++ {
		mNorm := mx[i] / mxMax
		vNorm := vz[i] / vzMax
		weights[i] = 0.22 + (0.58*gFactor)*mNorm + (0.20+0.12*cpFactor)*vNorm
	}

	// Cumulative density function F(eta) in [0, 1].
	cdf := make([]float64, nGrid+1)
	for i := 1; i <= nGrid; i++ {
		cdf[i] = cdf[i-1] + 0.5*(weights[i-1]+weights[i])*dEta
	}
	total := cdf[nGrid]
	if total <= 1e-9 {
		out := make([]float64, maxRibs)
		for i := range out {
			out[i] = float64(i) / float64(maxRibs-1)
		}
		return out
	}
	for i := range cdf {
		cdf[i] /= total
	}
	cdf[0] = 0
	cdf[nGrid] = 1

	out := make([]float64, maxRibs)
	out[0] = 0
	out[maxRibs-1] = 1
	cursor := 0
	for k := 1; k < maxRibs-1; k++ {
		target := float64(k) / float64(maxRibs-1)
		for cursor < nGrid-1 && cdf[cursor+1] < target {
			cursor++
		}
		dc := cdf[cursor+1] - cdf[cursor]
		t := 0.0
		if dc > 1e-12 {
			t = (target - cdf[cursor]) / dc
		}
		eta := etas[cursor] + t*(etas[cursor+1]-etas[cursor])
		if eta <= out[k-1]+1e-6 {
			eta = out[k-1] + 1e-6
		}
		if eta >= 1.0-1e-6 {
			eta = 1.0 - 1e-6
		}
		out[k] = eta
	}
	return out
}

func evalWingChordAtEta(w model.WingSpec, eta float64) float64 {
	if len(w.Sections) == 0 {
		return 1.0
	}
	if len(w.Sections) == 1 {
		c := w.Sections[0].Chord
		if c > 0 && !math.IsNaN(c) && !math.IsInf(c, 0) {
			return c
		}
		return 1.0
	}
	y0 := w.Sections[0].SpanY
	y1 := w.Sections[len(w.Sections)-1].SpanY
	span := y1 - y0
	if span <= 1e-6 || math.IsNaN(span) || math.IsInf(span, 0) {
		c := w.Sections[0].Chord
		if c > 0 && !math.IsNaN(c) && !math.IsInf(c, 0) {
			return c
		}
		return 1.0
	}
	safeChord := func(c float64) float64 {
		if math.IsNaN(c) || math.IsInf(c, 0) || c < 0.05 {
			return 0.05
		}
		return c
	}
	yTarget := y0 + eta*span
	for i := 0; i < len(w.Sections)-1; i++ {
		a, b := w.Sections[i], w.Sections[i+1]
		if yTarget >= a.SpanY-1e-9 && yTarget <= b.SpanY+1e-9 {
			dy := b.SpanY - a.SpanY
			t := 0.0
			if math.Abs(dy) > 1e-9 {
				t = math.Max(0, math.Min(1, (yTarget-a.SpanY)/dy))
			}
			ca := safeChord(a.Chord)
			cb := safeChord(b.Chord)
			return ca + t*(cb-ca)
		}
	}
	return safeChord(w.Sections[len(w.Sections)-1].Chord)
}

func estimateWingThicknessRatio(w model.WingSpec) float64 {
	if len(w.Sections) == 0 {
		return 0.06
	}
	spec := w.Sections[0].Airfoil
	if spec.ThickMax > 0.01 && spec.ThickMax < 0.30 && !math.IsNaN(spec.ThickMax) {
		return math.Min(0.12, math.Max(0.03, spec.ThickMax))
	}
	code := strings.TrimSpace(spec.Code)
	if len(code) >= 2 {
		if v, err := strconv.Atoi(code[len(code)-2:]); err == nil && v >= 2 && v <= 30 {
			return math.Min(0.12, math.Max(0.03, float64(v)/100.0))
		}
	}
	return 0.06
}

func supersonicCpRange(tc, mach, alpha float64) float64 {
	const nSide = 20
	pts := make([]math3d.Vec2, 0, 2*nSide+1)
	// TE-upper (x=1) -> LE (x=0)
	for i := nSide; i >= 0; i-- {
		x := float64(i) / float64(nSide)
		y := 2.0 * tc * x * (1.0 - x)
		pts = append(pts, math3d.Vec2{X: x, Y: y})
	}
	// LE -> TE-lower (x=1)
	for i := 1; i <= nSide; i++ {
		x := float64(i) / float64(nSide)
		y := -2.0 * tc * x * (1.0 - x)
		pts = append(pts, math3d.Vec2{X: x, Y: y})
	}
	prof, err := ShockExpansion2DProfile(&aero.AirfoilSection{ID: "biconvex-equiv", Points: pts}, mach, alpha)
	if err != nil || len(prof.UpperCp) == 0 || len(prof.LowerCp) == 0 {
		return 0.4
	}
	minCp, maxCp := math.Inf(1), math.Inf(-1)
	for _, c := range prof.UpperCp {
		if c < minCp {
			minCp = c
		}
		if c > maxCp {
			maxCp = c
		}
	}
	for _, c := range prof.LowerCp {
		if c < minCp {
			minCp = c
		}
		if c > maxCp {
			maxCp = c
		}
	}
	return math.Max(0, maxCp-minCp)
}
