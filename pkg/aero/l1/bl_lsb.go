package l1

import "math"

type surfaceBLResult struct {
	cf       []float64
	dstar    []float64
	theta    []float64
	xTr      float64
	xSep     float64
	lsbStart float64
	lsbEnd   float64
	lsbBurst bool
	thetaTE  float64
	dstarTE  float64
	hTE      float64
	ueTE     float64
	cdf      float64
}

// marchSurfaceBL integrates the 2D integral boundary layer from stagnation to TE:
//   - Thwaites laminar momentum integral with Drela e^N spatial amplification
//   - Horton / Gaster Laminar Separation Bubble (LSB) transition, reattachment,
//     and short-to-long bubble burst stall model for low-Re airfoils (Re = 50k-500k)
//   - Head turbulent entrainment with Drela low-Re turbulent skin friction (no
//     artificial Re_theta >= 200 clamp)
func marchSurfaceBL(s, x, ue []float64, re, nCrit, forcedTrip float64) surfaceBLResult {
	n := len(s)
	slab := make([]float64, 3*n)
	cf := slab[0:n]
	dstar := slab[n : 2*n]
	theta := slab[2*n : 3*n]
	res := surfaceBLResult{
		cf:       cf,
		dstar:    dstar,
		theta:    theta,
		xTr:      1.0,
		xSep:     1.0,
		lsbStart: -1.0,
		lsbEnd:   -1.0,
	}
	if n < 3 {
		return res
	}

	nu := 1.0 / re
	// Thwaites stagnation initialization.
	ds0 := math.Max(1e-5, s[1]-s[0])
	duds0 := math.Max(0.5, (ue[1]-ue[0])/ds0)
	th := math.Sqrt(0.075 * nu / duds0)
	H := 2.2
	H1 := headH1FromH(1.45)
	nAmp := 0.0
	turbulent := false
	separated := false

	// Laminar Separation Bubble (LSB) state.
	inLSB := false
	lsbSepS := 0.0
	lsbSepX := 1.0
	lsbSepU := 0.5
	lsbSepTh := th
	lsbLenL1 := 0.0
	lsbTotalLen := 0.0

	theta[0] = th
	dstar[0] = H * th

	var integralU5 float64
	var cdf float64

	for i := 1; i < n; i++ {
		ds := s[i] - s[i-1]
		if ds < 1e-9 {
			theta[i] = th
			dstar[i] = H * th
			cf[i] = cf[i-1]
			continue
		}
		u0 := math.Max(0.02, ue[i-1])
		u1 := math.Max(0.02, ue[i])
		uMid := 0.5 * (u0 + u1)
		duds := (u1 - u0) / ds

		if !turbulent && !inLSB {
			// Thwaites quadrature: theta^2 * u^6 = 0.45 * nu * int_0^s u^5 ds.
			u0_2 := u0 * u0
			u1_2 := u1 * u1
			u0_5 := u0_2 * u0_2 * u0
			u1_5 := u1_2 * u1_2 * u1
			u1_6 := u1_5 * u1
			integralU5 += 0.5 * (u0_5 + u1_5) * ds
			th2 := (0.45 * nu / u1_6) * integralU5
			if th2 > 1e-14 {
				th = math.Sqrt(th2)
			}
			lambda := th * th * duds / nu
			if lambda < -0.09 {
				// Laminar separation detected -> enter Horton/Gaster LSB model.
				inLSB = true
				lsbSepS = s[i]
				lsbSepX = x[i]
				lsbSepU = u1
				lsbSepTh = math.Max(1e-6, th)
				res.lsbStart = lsbSepX

				// Horton/Roberts separated shear-layer transition length:
				// Re_{l1} = u_s * l_1 / nu ~ 24,600 at nCrit = 9 (Roberts 1980).
				reL1 := 12000.0 + 1400.0*math.Max(1.0, nCrit)
				lsbLenL1 = math.Max(0.004, reL1*nu/math.Max(0.1, lsbSepU))
				lsbTotalLen = 1.45 * lsbLenL1
				H = 3.55
				cf[i] = 0.0
			} else {
				// Thwaites correlations for H(lambda) and l(lambda).
				if lambda >= 0 {
					H = 2.61 - 3.75*lambda + 5.24*lambda*lambda
					lLam := 0.22 + 1.57*lambda - 1.8*lambda*lambda
					cf[i] = 2.0 * lLam * nu / (u1 * th)
				} else {
					// Cebeci-Bradshaw / Thwaites exact adverse-gradient correlation:
					// H(0) = 2.610, H(-0.09) = 3.550 (continuous at lambda = 0).
					H = 2.088 + 0.0731/(lambda+0.14)
					lLam := 0.22 + 1.402*lambda + 0.018*lambda/(lambda+0.107)
					cf[i] = math.Max(0, 2.0*lLam*nu/(u1*th))
				}

				// Drela e^N spatial amplification envelope (single canonical logReCrit).
				reTh := u1 * th / nu
				hEff := math.Max(1.8, H)
				logReCrit := 2.492*math.Pow(1.0/(hEff-1.0), 0.43) + 0.7*(math.Tanh(14.0/(hEff-1.0)-9.24)+1.0)
				if math.Log10(math.Max(10.0, reTh)) > logReCrit {
					t := 2.4*H - 3.7 + 2.5*math.Tanh(1.5*H-4.65)
					dnDre := 0.01 * math.Sqrt(t*t+0.25)
					dThPos := math.Max(0, th-theta[i-1])
					fsFac := 0.22 + 0.56*math.Max(0, H-2.55)
					dReTh := math.Max(uMid*dThPos/nu, fsFac*ds/math.Max(1e-6, th))
					nAmp += dnDre * dReTh
				}
				if nAmp >= nCrit || x[i] >= forcedTrip {
					turbulent = true
					res.xTr = x[i]
					H = math.Max(1.35, math.Min(1.65, H-0.9))
					H1 = headH1FromH(H)
				}
			}
		} else if inLSB {
			// Inside Laminar Separation Bubble: dead-air shear layer (Cf = 0)
			// growing toward transition at s_sep + l_1 and reattachment at s_sep + l_b.
			cf[i] = 0.0
			dist := s[i] - lsbSepS
			// Separated shear-layer momentum thickness growth across the bubble.
			dudsEff := math.Min(0.0, duds)
			hMom := math.Min(3.5, H)
			dth := (-(hMom + 2.0) * (th / uMid) * dudsEff * 0.92) * ds
			th = math.Max(lsbSepTh, th+math.Max(0, dth))

			if dist < lsbLenL1 {
				// Laminar part of bubble: displacement thickness thickens, H rises smoothly.
				frac := dist / math.Max(1e-6, lsbLenL1)
				H = 3.55 + 0.75*frac
			} else {
				// Transition triggered inside separated shear layer -> check Gaster burst criterion.
				if res.xTr >= 0.999 {
					res.xTr = x[i]
				}
				reThSep := lsbSepU * lsbSepTh / nu
				avgDuDs := (u1 - lsbSepU) / math.Max(1e-5, dist)
				gasterP := (lsbSepTh * lsbSepTh / nu) * avgDuDs
				// Gaster (1967) short-to-long bubble burst boundary:
				// Higher Re_theta_s stabilizes short bubbles (more negative P_burst);
				// low Re_theta_s (< 125) makes bubbles prone to bursting into laminar stall.
				var gasterPBurst float64
				if reThSep >= 125.0 {
					gasterPBurst = -0.25 - 0.00040*math.Min(500.0, reThSep-125.0)
				} else {
					gasterPBurst = -0.25 * math.Max(0.35, reThSep/125.0)
				}
				burst := (reThSep < 60.0) || (gasterP < gasterPBurst) || (lsbSepS+lsbTotalLen > s[n-1])

				if burst {
					// Bubble bursts into long-bubble / laminar stall.
					inLSB = false
					turbulent = true
					separated = true
					res.lsbBurst = true
					res.xSep = lsbSepX
					res.lsbEnd = 1.0
					H = 3.2
					H1 = headH1FromH(2.8)
				} else if dist >= lsbTotalLen {
					// Short bubble reattaches as turbulent boundary layer.
					inLSB = false
					turbulent = true
					res.lsbEnd = x[i]
					// Bubble pressure-recovery momentum penalty.
					th *= 1.0 + math.Min(0.24, 0.073*(1.0+math.Abs(gasterP)/0.10))
					H = 1.72
					H1 = headH1FromH(H)
				} else {
					// Turbulent reattachment ramp inside rear of short bubble.
					recFrac := (dist - lsbLenL1) / math.Max(1e-6, lsbTotalLen-lsbLenL1)
					H = 4.30*(1.0-recFrac) + 1.72*recFrac
				}
			}
		}

		if turbulent && !inLSB {
			// Drela low-Re turbulent skin friction (no artificial reTh >= 200 clamp).
			reTh := math.Max(25.0, uMid*th/nu)
			cfLoc := drelaTurbulentCf(H, reTh)
			if separated {
				cfLoc = 0.0
			}
			cf[i] = cfLoc

			// Momentum integral: d(theta)/ds = Cf/2 - (H + 2) * (theta/u) * du/ds.
			dudsEff := duds
			if x[i] > 0.96 && dudsEff > 0 {
				dudsEff = 0
			}
			dth := (0.5*cfLoc - (H+2.0)*(th/uMid)*dudsEff) * ds
			if dth < -0.25*th {
				dth = -0.25 * th
			}
			th = math.Max(1e-6, th+dth)

			// Head's entrainment equation: d(u*theta*H1)/ds = u * F(H1).
			fEnt := 0.0306 * math.Pow(math.Max(0.1, H1-3.0), -0.6169)
			qEnt := u0*theta[i-1]*H1 + uMid*fEnt*ds
			H1 = math.Max(3.05, math.Min(12.0, qEnt/(u1*th)))
			H = headHFromH1(H1)

			if H > 2.65 && !separated {
				separated = true
				res.xSep = x[i]
			}
		}

		theta[i] = th
		dstar[i] = H * th
		cdf += cf[i] * uMid * uMid * ds
	}

	// If still inside an un-reattached bubble at TE, treat as burst stall.
	if inLSB {
		res.lsbBurst = true
		res.xSep = lsbSepX
		res.lsbEnd = 1.0
	}

	// Evaluate Squire-Young wake boundary condition at the last interior panel
	// station (n-2) so theta, H, and ue are co-located before the singular closed-TE
	// stagnation node (preserving exact Squire-Young invariance).
	teIdx := n - 2
	if teIdx < 1 {
		teIdx = n - 1
	}
	res.thetaTE = theta[teIdx]
	res.dstarTE = dstar[teIdx]
	hTE := H
	if theta[teIdx] > 1e-9 {
		hTE = dstar[teIdx] / theta[teIdx]
	}
	res.hTE = math.Min(2.8, math.Max(1.1, hTE))
	res.ueTE = ue[teIdx]
	res.cdf = cdf
	return res
}

// drelaTurbulentCf computes Drela's turbulent skin-friction coefficient valid
// across low-to-high Re_theta without an artificial Re_theta >= 200 clamp.
func drelaTurbulentCf(H, reTh float64) float64 {
	logRe := math.Log10(math.Max(25.0, reTh))
	hClamp := math.Max(1.15, math.Min(4.0, H))
	expTerm := 0.30 * math.Exp(-1.33*hClamp)
	den := math.Pow(logRe, 1.74+0.31*hClamp)
	cf := expTerm/math.Max(0.5, den) + 0.00011*(math.Tanh(4.0-hClamp/0.875)-1.0)
	if cf < 0 {
		return 0
	}
	return cf
}

func headH1FromH(H float64) float64 {
	if H <= 1.6 {
		return 3.3 + 0.8234*math.Pow(math.Max(0.05, H-1.1), -1.287)
	}
	return 3.3 + 1.5501*math.Pow(math.Max(0.05, H-0.6778), -3.064)
}

func headHFromH1(H1 float64) float64 {
	if H1 >= 5.3 {
		return 1.1 + 0.86*math.Pow(math.Max(0.1, H1-3.3), -0.777)
	}
	return 0.6778 + 1.1536*math.Pow(math.Max(0.05, H1-3.3), -0.326)
}
