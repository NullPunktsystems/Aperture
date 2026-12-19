package aeroelastic

import (
	"errors"
	"math"
	"math/cmplx"

	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

// FlutterSweepConfig configures a coupled 3D modal bending-torsion Theodorsen p-k sweep.
type FlutterSweepConfig struct {
	VMinMS   float64 // Start airspeed [m/s] (default 15.0)
	VMaxMS   float64 // End airspeed [m/s] (default 350.0)
	NumSteps int     // Number of airspeed steps (default 80)
	VDiveMS  float64 // Optional design dive speed V_D [m/s] for margin calculation
}

// ModalFlutterPoint records V-g damping and V-f frequency at one airspeed for a single mode.
type ModalFlutterPoint struct {
	VelocityMS float64
	FreqRadS   float64
	FreqHz     float64
	DampingG   float64 // g = 2*Re(s)/Im(s); g > 0 indicates unstable flutter
	ReducedK   float64 // Reference reduced frequency k = omega * b_ref / V
}

// CoupledFlutterResult holds V-g / V-f curves for fundamental 3D bending and
// torsion modes, modal natural frequencies, and interpolated critical V_flutter / f_flutter.
type CoupledFlutterResult struct {
	FoundFlutter       bool
	VFlutterMS         float64
	FFlutterHz         float64
	OmegaFlutterRadS   float64
	CriticalMode       string  // "bending" or "torsion"
	MarginOverDivePct  float64 // 100 * (V_flutter / V_dive - 1) when VDiveMS > 0
	NaturalBendingHz   float64
	NaturalTorsionHz   float64
	NaturalBendingRadS float64
	NaturalTorsionRadS float64
	BendingModeShape   []float64
	TorsionModeShape   []float64
	BendingCurve       []ModalFlutterPoint
	TorsionCurve       []ModalFlutterPoint
}

// SolveCoupledFlutter extracts the fundamental 3D cantilevered bending mode Phi_h(y)
// and torsion mode Phi_theta(y) from the beam-torsion flexibility matrices, then
// integrates spanwise Theodorsen unsteady aerodynamics C(k(y)) across [VMinMS, VMaxMS]
// using a modal p-k solver to generate V-g and V-f curves and critical flutter speed.
func (w *Workbench) SolveCoupledFlutter(cfg FlutterSweepConfig) (*CoupledFlutterResult, error) {
	if w == nil {
		return nil, errors.New("aeroelastic: nil Workbench")
	}
	vMin := finiteOr(cfg.VMinMS, 15.0)
	if vMin < 1.0 {
		vMin = 1.0
	}
	vMax := finiteOr(cfg.VMaxMS, 350.0)
	if vMax <= vMin {
		vMax = vMin + 100.0
	}
	nSteps := cfg.NumSteps
	if nSteps < 10 {
		nSteps = 80
	}

	m := w.m
	// 1. Extract fundamental 3D bending mode Phi_h(y) and natural frequency omega_h
	// from flexibility-mass eigenproblem: (F_ww * M_diag) * Phi_h = (1 / omega_h^2) * Phi_h.
	massDiag := make([]float64, m)
	inertDiag := make([]float64, m)
	for i := 0; i < m; i++ {
		massDiag[i] = w.st[i].MassPerSpanKgM * w.ds[i]
		inertDiag[i] = w.st[i].PolarInertiaEAKgM * w.ds[i]
	}

	phiH, invOmegaH2 := fundamentalFlexMode(m, w.fWW, massDiag)
	phiT, invOmegaT2 := fundamentalFlexMode(m, w.fTT, inertDiag)
	if invOmegaH2 <= 1e-18 || invOmegaT2 <= 1e-18 {
		return nil, errors.New("aeroelastic: degenerate zero-frequency structural mode")
	}
	omegaH := 1.0 / math.Sqrt(invOmegaH2)
	omegaT := 1.0 / math.Sqrt(invOmegaT2)

	// Generalized 2x2 structural mass, damping, and stiffness matrices (+h downward plunge,
	// +theta nose-up streamwise pitch: phi_t_streamwise = phiT * cos(Lambda)).
	// Note: upward bending mode w_up = -h_down, and swept bending slope induces streamwise
	// pitch delta_theta = -sin(Lambda)*(dw_up/ds) = +sin(Lambda)*(dh_down/ds).
	var mHH, mTT, mHT float64
	var bRefSum, wRefSum float64
	phiSlopeH := make([]float64, m)
	for i := 0; i < m; i++ {
		// Structural bending slope per unit modal h_down via F_sw * (M_diag * omegaH^2 * phiH)
		var sl float64
		for j := 0; j < m; j++ {
			sl += w.fSW[i*m+j] * massDiag[j] * (omegaH * omegaH) * phiH[j]
		}
		phiSlopeH[i] = sl
	}

	// Finite-span 3D aerodynamic lift attenuation factor kappa_i = (sum_j C_sym[i,j]) / (2*pi/beta)
	mach := math.Min(0.85, math.Max(0.0, finiteOr(w.spec.Mach, 0.0)))
	betaPG := math.Sqrt(1.0 - mach*mach)
	twoPiBeta := 2.0 * math.Pi / betaPG
	kappa3D := make([]float64, m)
	for i := 0; i < m; i++ {
		var cRow float64
		for j := 0; j < m; j++ {
			cRow += w.cSym[i*m+j]
		}
		k := cRow / twoPiBeta
		if !isFinite(k) || k <= 0.25 {
			k = 0.75
		} else if k > 1.05 {
			k = 1.05
		}
		kappa3D[i] = k
	}

	for i := 0; i < m; i++ {
		si := &w.st[i]
		dsi := w.ds[i]
		ph := phiH[i]
		pt := phiT[i] * w.cosSweep
		sTheta := si.MassPerSpanKgM * (si.XCGChordFrac - si.XEAChordFrac) * si.ChordM

		mHH += si.MassPerSpanKgM * ph * ph * dsi
		mTT += si.PolarInertiaEAKgM * phiT[i] * phiT[i] * dsi
		mHT += sTheta * ph * pt * dsi

		bRefSum += 0.5 * si.ChordM * pt * pt * w.dy[i]
		wRefSum += pt * pt * w.dy[i]
	}
	bRef := 0.5 * w.st[m/2].ChordM
	if wRefSum > 1e-12 {
		bRef = bRefSum / wRefSum
	}

	zetaH := math.Max(0, finiteOr(w.spec.StructuralDampingH, 0.01))
	zetaT := math.Max(0, finiteOr(w.spec.StructuralDampingTheta, 0.01))
	kHH := mHH * omegaH * omegaH
	kTT := mTT * omegaT * omegaT
	cHH := 2.0 * zetaH * mHH * omegaH
	cTT := 2.0 * zetaT * mTT * omegaT

	// Precompute spanwise non-circulatory Theodorsen added-mass modal integrals.
	rho := w.spec.RhoKgM3
	var m11A, m12A, m21A, m22A float64
	for i := 0; i < m; i++ {
		b := 0.5 * w.st[i].ChordM
		a := 2.0*w.st[i].XEAChordFrac - 1.0 // Nondim EA offset aft of mid-chord [-1..+1]
		piRhoB2 := math.Pi * rho * b * b * w.dy[i]
		ph := phiH[i]
		pt := phiT[i] * w.cosSweep

		m11A += piRhoB2 * ph * ph
		m12A += -piRhoB2 * b * a * ph * pt
		m21A += -piRhoB2 * b * a * ph * pt
		m22A += piRhoB2 * b * b * (0.125 + a*a) * pt * pt
	}

	bendCurve := make([]ModalFlutterPoint, 0, nSteps+1)
	torsCurve := make([]ModalFlutterPoint, 0, nSteps+1)

	res := &CoupledFlutterResult{
		NaturalBendingRadS: omegaH,
		NaturalTorsionRadS: omegaT,
		NaturalBendingHz:   omegaH / (2.0 * math.Pi),
		NaturalTorsionHz:   omegaT / (2.0 * math.Pi),
		BendingModeShape:   phiH,
		TorsionModeShape:   phiT,
	}

	// Track mode 0 (initially bending) and mode 1 (initially torsion) via complex mode shapes
	// so V-g and V-f branches stay smooth even when frequencies cross!
	prevOmega := [2]float64{omegaH, omegaT}
	prevEigVec := [2][2]complex128{
		{complex(1, 0), complex(0, 0)},
		{complex(0, 0), complex(1, 0)},
	}
	prevG := [2]float64{-1, -1}
	prevV := vMin

	evalModalAero := func(v, omega float64) (c11, c12, c21, c22, k11, k12, k21, k22 float64) {
		wSafe := math.Max(0.2, omega)
		for i := 0; i < m; i++ {
			b := 0.5 * w.st[i].ChordM
			a := 2.0*w.st[i].XEAChordFrac - 1.0
			dyi := w.dy[i]
			ph := phiH[i]
			pt := phiT[i] * w.cosSweep
			// Swept kinematic streamwise pitch induced by downward plunge h_down (+sin(Lambda)*dh_down/ds)
			ptFromH := w.sinSweep * phiSlopeH[i]

			kLoc := wSafe * b / v
			ck := structures.TheodorsenC(kLoc)
			fC, gC := real(ck), imag(ck)

			piRhoB2 := math.Pi * rho * b * b * dyi
			c2pi := 2.0 * math.Pi * rho * v * b * kappa3D[i] * dyi
			arm1 := b * (0.5 - a)
			arm2 := b * (0.5 + a)

			// Local 2x2 section Theodorsen coefficients (h, theta_streamwise)
			locC11 := c2pi * fC
			locC12 := piRhoB2*v + c2pi*(fC*arm1+gC*v/wSafe)
			locK11 := -c2pi * gC * wSafe
			locK12 := c2pi * (fC*v - gC*wSafe*arm1)

			locC21 := -arm2 * c2pi * fC
			locC22 := piRhoB2*v*arm1 - arm2*c2pi*(fC*arm1+gC*v/wSafe)
			locK21 := arm2 * c2pi * gC * wSafe
			locK22 := -arm2 * c2pi * (fC*v - gC*wSafe*arm1)

			// Project via [h_i; th_i] = [ph, 0; ptFromH, pt] * [q_h; q_t]
			c11 += ph * (locC11*ph + locC12*ptFromH)
			c12 += ph * (locC12 * pt)
			k11 += ph * (locK11*ph + locK12*ptFromH)
			k12 += ph * (locK12 * pt)

			c21 += pt * (locC21*ph + locC22*ptFromH)
			c22 += pt * (locC22 * pt)
			k21 += pt * (locK21*ph + locK22*ptFromH)
			k22 += pt * (locK22 * pt)
		}
		return
	}

	for step := 0; step <= nSteps; step++ {
		v := vMin + (vMax-vMin)*float64(step)/float64(nSteps)
		var stepRoots [2]complex128
		var stepVecs [2][2]complex128

		// First solve p-k fixed-point at each branch's tracked frequency.
		for branch := 0; branch < 2; branch++ {
			omega := prevOmega[branch]
			if omega < 0.5 {
				omega = 0.5 * (omegaH + omegaT)
			}
			var chosenRoot complex128
			var chosenVec [2]complex128

			for iter := 0; iter < 16; iter++ {
				c11A, c12A, c21A, c22A, k11A, k12A, k21A, k22A := evalModalAero(v, omega)
				roots, vecs := solveModal2DOF(
					mHH+m11A, mHT+m12A, mHT+m21A, mTT+m22A,
					cHH+c11A, c12A, c21A, cTT+c22A,
					kHH+k11A, k12A, k21A, kTT+k22A,
				)
				// Pick root whose mode shape best correlates with prevEigVec[branch].
				corr0 := macCorrelation(prevEigVec[branch], vecs[0])
				corr1 := macCorrelation(prevEigVec[branch], vecs[1])
				pick := 0
				if corr1 > corr0+0.08 || (math.Abs(corr1-corr0) <= 0.08 && math.Abs(imag(roots[1])-omega) < math.Abs(imag(roots[0])-omega)) {
					pick = 1
				}
				chosenRoot = roots[pick]
				chosenVec = vecs[pick]
				wNew := math.Max(0.5, finiteOr(imag(chosenRoot), omega))
				if math.Abs(wNew-omega)/math.Max(1.0, omega) < 1e-4 {
					omega = wNew
					break
				}
				omega = 0.5*omega + 0.5*wNew
			}
			stepRoots[branch] = chosenRoot
			stepVecs[branch] = chosenVec
		}

		// Prevent both branches from locking onto the exact same root near coalescence.
		if cmplx.Abs(stepRoots[0]-stepRoots[1]) < 1e-3*math.Max(1.0, imag(stepRoots[0])) {
			wMid := 0.5 * (prevOmega[0] + prevOmega[1])
			c11A, c12A, c21A, c22A, k11A, k12A, k21A, k22A := evalModalAero(v, wMid)
			roots, vecs := solveModal2DOF(
				mHH+m11A, mHT+m12A, mHT+m21A, mTT+m22A,
				cHH+c11A, c12A, c21A, cTT+c22A,
				kHH+k11A, k12A, k21A, kTT+k22A,
			)
			c00 := macCorrelation(prevEigVec[0], vecs[0]) + macCorrelation(prevEigVec[1], vecs[1])
			c01 := macCorrelation(prevEigVec[0], vecs[1]) + macCorrelation(prevEigVec[1], vecs[0])
			if c00 >= c01 {
				stepRoots[0], stepRoots[1] = roots[0], roots[1]
				stepVecs[0], stepVecs[1] = vecs[0], vecs[1]
			} else {
				stepRoots[0], stepRoots[1] = roots[1], roots[0]
				stepVecs[0], stepVecs[1] = vecs[1], vecs[0]
			}
		}

		for branch := 0; branch < 2; branch++ {
			rt := stepRoots[branch]
			sr := finiteOr(real(rt), 0)
			si := math.Max(0.1, finiteOr(imag(rt), prevOmega[branch]))
			gDamp := finiteOr(2.0*sr/si, 0)
			kRed := si * bRef / v
			pt := ModalFlutterPoint{
				VelocityMS: v,
				FreqRadS:   si,
				FreqHz:     si / (2.0 * math.Pi),
				DampingG:   gDamp,
				ReducedK:   kRed,
			}
			if branch == 0 {
				bendCurve = append(bendCurve, pt)
			} else {
				torsCurve = append(torsCurve, pt)
			}

			if step > 0 && prevG[branch] <= 0 && gDamp > 0 {
				frac := finiteOr(-prevG[branch]/(gDamp-prevG[branch]), 0)
				vCross := prevV + frac*(v-prevV)
				wCross := prevOmega[branch] + frac*(si-prevOmega[branch])
				if !res.FoundFlutter || vCross < res.VFlutterMS {
					res.FoundFlutter = true
					res.VFlutterMS = vCross
					res.OmegaFlutterRadS = wCross
					res.FFlutterHz = wCross / (2.0 * math.Pi)
					if branch == 0 {
						res.CriticalMode = "bending"
					} else {
						res.CriticalMode = "torsion"
					}
				}
			}
			prevG[branch] = gDamp
			prevOmega[branch] = si
			prevEigVec[branch] = stepVecs[branch]
		}
		prevV = v
	}

	res.BendingCurve = bendCurve
	res.TorsionCurve = torsCurve
	if cfg.VDiveMS > 0 && isFinite(cfg.VDiveMS) {
		vLim := vMax
		if res.FoundFlutter {
			vLim = res.VFlutterMS
		}
		res.MarginOverDivePct = 100.0 * (vLim/cfg.VDiveMS - 1.0)
	}
	return res, nil
}

// fundamentalFlexMode extracts the tip-normalized fundamental mode shape phi
// and dominant eigenvalue lambda = 1/omega^2 of (F * M_diag) * phi = lambda * phi.
func fundamentalFlexMode(m int, flex, massDiag []float64) (phi []float64, lambda float64) {
	v := make([]float64, m)
	w := make([]float64, m)
	for i := 0; i < m; i++ {
		v[i] = float64(i+1) / float64(m)
	}
	for iter := 0; iter < 80; iter++ {
		var maxAbs float64
		for i := 0; i < m; i++ {
			var acc float64
			row := flex[i*m:]
			for j := 0; j < m; j++ {
				acc += row[j] * massDiag[j] * v[j]
			}
			w[i] = acc
			if math.Abs(acc) > maxAbs {
				maxAbs = math.Abs(acc)
			}
		}
		if maxAbs <= 1e-24 {
			return v, 0
		}
		lambda = maxAbs
		for i := 0; i < m; i++ {
			v[i] = w[i] / maxAbs
		}
	}
	tip := v[m-1]
	if math.Abs(tip) > 1e-12 {
		for i := range v {
			v[i] /= tip
		}
	}
	return v, lambda
}

func solveModal2DOF(m11, m12, m21, m22, c11, c12, c21, c22, k11, k12, k21, k22 float64) ([2]complex128, [2][2]complex128) {
	a4 := m11*m22 - m12*m21
	if !isFinite(a4) || math.Abs(a4) < 1e-20 {
		return [2]complex128{}, [2][2]complex128{}
	}
	a3 := m11*c22 + c11*m22 - m12*c21 - c12*m21
	a2 := m11*k22 + c11*c22 + k11*m22 - m12*k21 - c12*c21 - k12*m21
	a1 := c11*k22 + k11*c22 - c12*k21 - k12*c21
	a0 := k11*k22 - k12*k21

	p3 := complex(a3/a4, 0)
	p2 := complex(a2/a4, 0)
	p1 := complex(a1/a4, 0)
	p0 := complex(a0/a4, 0)
	evalP := func(z complex128) complex128 {
		return (((z+p3)*z+p2)*z+p1)*z + p0
	}

	wScale := math.Max(5.0, math.Sqrt(math.Abs(a0/a4)+1.0))
	wScale = math.Sqrt(wScale)
	roots := [4]complex128{
		complex(-0.5, 0.7*wScale),
		complex(-0.5, -0.7*wScale),
		complex(-1.0, 1.4*wScale),
		complex(-1.0, -1.4*wScale),
	}
	for iter := 0; iter < 70; iter++ {
		maxStep := 0.0
		for i := 0; i < 4; i++ {
			den := complex(1, 0)
			for j := 0; j < 4; j++ {
				if i != j {
					den *= (roots[i] - roots[j])
				}
			}
			if cmplx.Abs(den) < 1e-20 {
				continue
			}
			step := evalP(roots[i]) / den
			if cmplx.IsNaN(step) || cmplx.IsInf(step) {
				continue
			}
			roots[i] -= step
			if s := cmplx.Abs(step); s > maxStep {
				maxStep = s
			}
		}
		if maxStep < 1e-11 {
			break
		}
	}

	var pos []complex128
	for _, r := range roots {
		if !cmplx.IsNaN(r) && !cmplx.IsInf(r) && imag(r) >= 0 {
			pos = append(pos, r)
		}
	}
	for len(pos) < 2 {
		pos = append(pos, complex(0, 1))
	}
	if imag(pos[0]) > imag(pos[1]) {
		pos[0], pos[1] = pos[1], pos[0]
	}

	var vecs [2][2]complex128
	for k := 0; k < 2; k++ {
		s := pos[k]
		s2 := s * s
		d11 := complex(m11, 0)*s2 + complex(c11, 0)*s + complex(k11, 0)
		d12 := complex(m12, 0)*s2 + complex(c12, 0)*s + complex(k12, 0)
		d21 := complex(m21, 0)*s2 + complex(c21, 0)*s + complex(k21, 0)
		d22 := complex(m22, 0)*s2 + complex(c22, 0)*s + complex(k22, 0)

		// Extract nullspace vector of 2x2 [d11, d12; d21, d22] using larger row.
		var v0, v1 complex128
		if cmplx.Abs(d11)+cmplx.Abs(d12) >= cmplx.Abs(d21)+cmplx.Abs(d22) {
			v0, v1 = -d12, d11
		} else {
			v0, v1 = d22, -d21
		}
		nrm := math.Hypot(cmplx.Abs(v0), cmplx.Abs(v1))
		if nrm > 1e-18 {
			vecs[k] = [2]complex128{v0 / complex(nrm, 0), v1 / complex(nrm, 0)}
		} else if k == 0 {
			vecs[k] = [2]complex128{1, 0}
		} else {
			vecs[k] = [2]complex128{0, 1}
		}
	}
	return [2]complex128{pos[0], pos[1]}, vecs
}

func macCorrelation(a, b [2]complex128) float64 {
	num := cmplx.Conj(a[0])*b[0] + cmplx.Conj(a[1])*b[1]
	na := cmplx.Abs(a[0])*cmplx.Abs(a[0]) + cmplx.Abs(a[1])*cmplx.Abs(a[1])
	nb := cmplx.Abs(b[0])*cmplx.Abs(b[0]) + cmplx.Abs(b[1])*cmplx.Abs(b[1])
	if na*nb <= 1e-24 {
		return 0
	}
	return (cmplx.Abs(num) * cmplx.Abs(num)) / (na * nb)
}
