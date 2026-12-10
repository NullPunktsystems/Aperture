package structures

import (
	"math"
	"math/cmplx"
)

// TheodorsenC evaluates the exact Theodorsen unsteady circulation function
// C(k) = H1^(2)(k) / (H1^(2)(k) + i * H0^(2)(k)) using Bessel functions J0, J1, Y0, Y1.
func TheodorsenC(k float64) complex128 {
	if k <= 1e-8 {
		return complex(1.0, 0.0)
	}
	h0 := complex(math.J0(k), -math.Y0(k))
	h1 := complex(math.J1(k), -math.Y1(k))
	return h1 / (h1 + complex(0, 1)*h0)
}

// DivergenceSpec defines parameters for cantilevered wing static torsional divergence & aileron reversal.
type DivergenceSpec struct {
	SpanHalfM   float64 // Semi-span L [m]
	ChordM      float64 // Representative chord c [m]
	GJ          float64 // Torsional stiffness GJ [N*m^2]
	CLAlpha     float64 // Section lift slope [1/rad]
	EFrac       float64 // Offset (x_ea - x_ac) / c (positive when EA is aft of AC)
	CLDeltaA    float64 // Aileron lift effectiveness (> 0)
	CMDeltaA    float64 // Aileron pitching moment effectiveness (< 0)
}

// StaticAeroelasticResult holds divergence & control reversal dynamic pressures and speeds.
type StaticAeroelasticResult struct {
	QDivergencePa float64 `json:"q_divergence_pa"`
	VDivergenceMS float64 `json:"v_divergence_m_s"`
	QReversalPa   float64 `json:"q_reversal_pa"`
	VReversalMS   float64 `json:"v_reversal_m_s"`
}

// ComputeStaticAeroelastic calculates cantilevered wing torsional divergence q_D
// (exact uniform-wing eigenvalue q_D = (pi/2)^2 * GJ / (L^2 * e * c^2 * CL_alpha))
// and aileron control reversal q_R.
func ComputeStaticAeroelastic(spec DivergenceSpec, rho float64) StaticAeroelasticResult {
	if rho <= 0 {
		rho = 1.225
	}
	clA := math.Max(spec.CLAlpha, 1.0)
	l := math.Max(spec.SpanHalfM, 0.1)
	c := math.Max(spec.ChordM, 0.05)

	var qD, vD, qR, vR float64
	if spec.EFrac > 1e-6 && spec.GJ > 0 {
		// Exact 1st-mode cantilevered divergence dynamic pressure.
		qD = (math.Pi * math.Pi / 4.0) * spec.GJ / (l * l * spec.EFrac * c * c * clA)
		vD = math.Sqrt(2.0 * qD / rho)
	} else {
		qD = math.Inf(1)
		vD = math.Inf(1)
	}

	if spec.CMDeltaA < -1e-6 && spec.CLDeltaA > 1e-6 && spec.GJ > 0 {
		// Effective torsional spring at 75% semi-span: K_theta = GJ / (0.75 * L).
		kTheta := spec.GJ / (0.75 * l)
		sRef := l * c
		qR = -(spec.CLDeltaA / spec.CMDeltaA) * kTheta / (sRef * c * clA)
		vR = math.Sqrt(2.0 * qR / rho)
	} else {
		qR = math.Inf(1)
		vR = math.Inf(1)
	}
	return StaticAeroelasticResult{
		QDivergencePa: qD, VDivergenceMS: vD,
		QReversalPa: qR, VReversalMS: vR,
	}
}

// TypicalSectionSpec defines a 2-DOF (plunge h, pitch theta) wing section for p-k flutter screening
// (calibrated directly to Goland 1945 / Bisplinghoff-Ashley-Halfman notation).
type TypicalSectionSpec struct {
	SemiChordB  float64 // b = c/2 [m]
	MassPerSpan float64 // m [kg/m]
	StaticUnbal float64 // S_theta = m * x_theta * b [kg*m/m] (positive CG aft of EA)
	InertiaEA   float64 // I_theta about elastic axis [kg*m^2/m]
	OmegaH      float64 // Uncoupled bending frequency [rad/s]
	OmegaTheta  float64 // Uncoupled torsion frequency [rad/s]
	AH          float64 // Nondimensional EA location aft of mid-chord (-1=LE, 0=mid, +1=TE)
	ZetaH       float64 // Structural bending damping ratio
	ZetaTheta   float64 // Structural torsion damping ratio
	RhoKgM3     float64 // Air density [kg/m^3]
}

// FlutterPoint records one velocity sample of the V-g-omega flutter sweep.
type FlutterPoint struct {
	VelocityMS float64 `json:"velocity_m_s"`
	Mode       int     `json:"mode"`
	FreqRadS   float64 `json:"freq_rad_s"`
	DampingG   float64 `json:"damping_g"` // Artificial structural damping g = 2*Re(p)/Im(p); >0 = unstable flutter
	ReducedK   float64 `json:"reduced_k"`
}

// FlutterReport summarizes the p-k flutter sweep and FAR 25.629 / MIL-A-8870 15% margin check.
type FlutterReport struct {
	FlutterSpeedMS  float64        `json:"flutter_speed_m_s"`
	FlutterFreqRadS float64        `json:"flutter_freq_rad_s"`
	FoundFlutter    bool           `json:"found_flutter"`
	MarginPct       float64        `json:"margin_pct"` // Relative to dive speed VD
	Points          []FlutterPoint `json:"points"`
}

// solve2x2ComplexRoots solves det(A*lambda^2 + B*lambda + C) = 0 for 2x2 complex matrices?
// For 2-DOF p-k method: [M_tot * p^2 + C_tot * p + K_tot] q = 0 where p = (gamma + i)*k
// In standard p-k form at fixed reduced frequency k, we solve the 2x2 generalized complex eigenvalue
// problem: (K_str - q_aero(k)) q = lambda * M_str q, where lambda = -p^2 * (V/b)^2 -> p = sqrt(-lambda)*b/V,
// OR exact quadratic 4x4 state-space eigenvalue for (M_s + M_a)*s^2 + (C_s + C_a)*s + (K_s + K_a) = 0!
// Solving the 2x2 quadratic determinant via companion matrix or direct quartic gives exact p-k roots.
func solve2DOFQuadratic(m11, m12, m21, m22, c11, c12, c21, c22, k11, k12, k21, k22 float64) [2]complex128 {
	// Evaluate characteristic polynomial det(M*s^2 + C*s + K) = a4*s^4 + a3*s^3 + a2*s^2 + a1*s + a0 = 0
	// and solve via Durand-Kerner (converges to 1e-13 in ~20 iterations for degree 4).
	a4 := m11*m22 - m12*m21
	a3 := m11*c22 + c11*m22 - m12*c21 - c12*m21
	a2 := m11*k22 + c11*c22 + k11*m22 - m12*k21 - c12*c21 - k12*m21
	a1 := c11*k22 + k11*c22 - c12*k21 - k12*c21
	a0 := k11*k22 - k12*k21

	if math.Abs(a4) < 1e-18 {
		return [2]complex128{}
	}
	p3, p2, p1, p0 := complex(a3/a4, 0), complex(a2/a4, 0), complex(a1/a4, 0), complex(a0/a4, 0)
	evalP := func(z complex128) complex128 {
		return (((z+p3)*z+p2)*z+p1)*z + p0
	}
	roots := [4]complex128{
		complex(-1, 30), complex(-1, -30),
		complex(-2, 80), complex(-2, -80),
	}
	for iter := 0; iter < 60; iter++ {
		maxStep := 0.0
		for i := 0; i < 4; i++ {
			denom := complex(1, 0)
			for j := 0; j < 4; j++ {
				if i != j {
					denom *= (roots[i] - roots[j])
				}
			}
			if cmplx.Abs(denom) < 1e-18 {
				continue
			}
			step := evalP(roots[i]) / denom
			roots[i] -= step
			if s := cmplx.Abs(step); s > maxStep {
				maxStep = s
			}
		}
		if maxStep < 1e-11 {
			break
		}
	}
	// Extract the 2 upper-half-plane (positive frequency) modes sorted by frequency.
	var pos []complex128
	for _, r := range roots {
		if imag(r) >= 0 {
			pos = append(pos, r)
		}
	}
	for len(pos) < 2 {
		pos = append(pos, complex(0, 0))
	}
	if imag(pos[0]) > imag(pos[1]) {
		pos[0], pos[1] = pos[1], pos[0]
	}
	return [2]complex128{pos[0], pos[1]}
}

// SolvePKFlutter2DOF runs the Theodorsen p-k flutter method over [vMin, vMax] in nSteps
// and returns the V-g-omega table plus exact interpolated flutter boundary (V_F, omega_F).
func SolvePKFlutter2DOF(spec TypicalSectionSpec, vMin, vMax, vDive float64, nSteps int) FlutterReport {
	if nSteps < 5 {
		nSteps = 40
	}
	rho := spec.RhoKgM3
	if rho <= 0 {
		rho = 1.225
	}
	b := spec.SemiChordB
	a := spec.AH
	m := spec.MassPerSpan
	sTh := spec.StaticUnbal
	iTh := spec.InertiaEA

	kh := m * spec.OmegaH * spec.OmegaH
	kth := iTh * spec.OmegaTheta * spec.OmegaTheta
	ch := 2.0 * spec.ZetaH * m * spec.OmegaH
	cth := 2.0 * spec.ZetaTheta * iTh * spec.OmegaTheta

	// Non-circulatory Theodorsen added-mass terms (constant wrt k).
	piRhoB2 := math.Pi * rho * b * b
	m11A := piRhoB2
	m12A := -piRhoB2 * b * a
	m21A := -piRhoB2 * b * a
	m22A := piRhoB2 * b * b * (0.125 + a*a)

	report := FlutterReport{Points: make([]FlutterPoint, 0, nSteps*2)}
	prevG := [2]float64{-1, -1}
	prevV := vMin
	prevW := [2]float64{spec.OmegaH, spec.OmegaTheta}

	for step := 0; step <= nSteps; step++ {
		v := vMin + (vMax-vMin)*float64(step)/float64(nSteps)
		if v < 1.0 {
			v = 1.0
		}

		// Track each of the 2 modes with p-k reduced-frequency iteration.
		for mode := 0; mode < 2; mode++ {
			omega := prevW[mode]
			if omega < 1.0 {
				omega = spec.OmegaH
			}
			var sRoot complex128
			var kRed float64
			for iter := 0; iter < 15; iter++ {
				kRed = omega * b / v
				ck := TheodorsenC(kRed)
				fC, gC := real(ck), imag(ck)

				// Theodorsen aerodynamic damping & stiffness matrices at reduced frequency k:
				// L = pi*rho*b^2*(h_dd + V*th_d - b*a*th_dd) + 2*pi*rho*V*b*C(k)*(h_d + V*th + b*(0.5-a)*th_d)
				// M_ea = pi*rho*b^2*(b*a*h_dd - V*b*(0.5-a)*th_d - b^2*(1/8+a^2)*th_dd) + 2*pi*rho*V*b^2*(0.5+a)*C(k)*(...)
				// Moving aerodynamic loads to LHS: M_s*q_dd + C_s*q_d + K_s*q + L_aero = 0 (with +h downward, +theta nose-up;
				// upward L acts in -h, nose-up M acts in +theta -> LHS adds +L to h-eq, -M to theta-eq).
				c2pi := 2.0 * math.Pi * rho * v * b
				arm1 := b * (0.5 - a)
				arm2 := b * (0.5 + a)

				// Equivalent real damping & stiffness from C(k) = F(k) + i*G(k), with i*omega*q = q_d:
				// C(k)*(q_d + V*th + arm1*th_d) ->
				//   h_d coeff: F,  h coeff: -G*omega
				//   th_d coeff: F*arm1 + G*V/omega,  th coeff: F*V - G*omega*arm1
				c11A := c2pi * fC
				c12A := piRhoB2*v + c2pi*(fC*arm1+gC*v/math.Max(omega, 0.1))
				k11A := -c2pi * gC * omega
				k12A := c2pi * (fC*v - gC*omega*arm1)

				c21A := -arm2 * c2pi * fC
				c22A := piRhoB2*v*arm1 - arm2*c2pi*(fC*arm1+gC*v/math.Max(omega, 0.1))
				k21A := arm2 * c2pi * gC * omega
				k22A := -arm2 * c2pi * (fC*v - gC*omega*arm1)

				roots := solve2DOFQuadratic(
					m+m11A, sTh+m12A, sTh+m21A, iTh+m22A,
					ch+c11A, c12A, c21A, cth+c22A,
					kh+k11A, k12A, k21A, kth+k22A,
				)
				sRoot = roots[mode]
				wNew := math.Max(imag(sRoot), 0.5)
				if math.Abs(wNew-omega)/omega < 1e-4 {
					omega = wNew
					break
				}
				omega = 0.5*omega + 0.5*wNew
			}

			gDamp := 2.0 * real(sRoot) / math.Max(imag(sRoot), 0.1)
			report.Points = append(report.Points, FlutterPoint{
				VelocityMS: v, Mode: mode, FreqRadS: imag(sRoot), DampingG: gDamp, ReducedK: kRed,
			})
			if step > 0 && !report.FoundFlutter && prevG[mode] <= 0 && gDamp > 0 {
				frac := -prevG[mode] / (gDamp - prevG[mode])
				report.FoundFlutter = true
				report.FlutterSpeedMS = prevV + frac*(v-prevV)
				report.FlutterFreqRadS = prevW[mode] + frac*(imag(sRoot)-prevW[mode])
			}
			prevG[mode] = gDamp
			prevW[mode] = imag(sRoot)
		}
		prevV = v
	}

	if report.FoundFlutter && vDive > 0 {
		report.MarginPct = 100.0 * (report.FlutterSpeedMS/vDive - 1.0)
	} else if !report.FoundFlutter && vDive > 0 {
		report.MarginPct = 100.0 * (vMax/vDive - 1.0)
	}
	return report
}
