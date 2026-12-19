package sim6dof

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/prop"
)

// BEMTScalarResult holds integrated propeller performance computed with zero heap allocations.
type BEMTScalarResult struct {
	ThrustN      float64
	TorqueNm     float64
	PowerW       float64
	Efficiency   float64
	AdvanceRatio float64
	CT           float64
	CP           float64
	VSlipMS      float64
}

func bemtDefaultIfZero(v, def float64) float64 {
	if v == 0 {
		return def
	}
	return v
}

func bemtPrandtlFactor(f float64) float64 {
	const invPi2 = 2.0 / math.Pi
	if f >= 37.0 {
		return 1.0
	}
	if f <= 0 {
		return 0.0
	}
	e := math.Exp(-f)
	if f >= 3.0 {
		e2 := e * e
		return 1.0 - invPi2*e*(1.0+e2*(1.0/6.0+e2*(3.0/40.0+e2*(5.0/112.0))))
	}
	if e > 1.0 {
		e = 1.0
	}
	return invPi2 * math.Acos(e)
}

func bemtEvalResidual(
	phi, beta, alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR float64,
) (res, F, sPhi, cPhi, cn, ct float64) {
	sPhi, cPhi = math.Sincos(phi)
	if sPhi < 1e-6 {
		sPhi = 1e-6
	}
	if cPhi < 1e-6 {
		cPhi = 1e-6
	}
	F = bemtPrandtlFactor(tipCoef/sPhi) * bemtPrandtlFactor(hubCoef/sPhi)
	if F < 1e-4 {
		F = 1e-4
	}
	alpha := beta - phi
	clLin := clAlpha * (alpha - alpha0L)
	var cl, cd float64
	if math.Abs(clLin) <= clMax {
		cl = clLin
		cd = cd0 + 0.015*cl*cl
	} else {
		sign := 1.0
		if clLin < 0 {
			sign = -1.0
		}
		cl = sign * (0.85*clMax + 0.3*math.Sin(2.0*alpha))
		sa := math.Sin(alpha)
		cd = cd0 + 1.1*sa*sa
	}
	cn = cl*cPhi - cd*sPhi
	ct = cl*sPhi + cd*cPhi
	res = 4.0*F*sPhi*(sPhi-lambdaR*cPhi) - sigma*(cn+lambdaR*ct)
	return res, F, sPhi, cPhi, cn, ct
}

// SolveBEMTZeroAlloc evaluates Ning's (2014) guaranteed-convergent BEMT propeller model
// with zero heap allocations, matching prop.SolveBEMT on all integrated scalar outputs.
func SolveBEMTZeroAlloc(spec prop.BEMTPropSpec, v0, rho, omega, deltaBetaRad float64) BEMTScalarResult {
	n := len(spec.Stations)
	if !isFinite(v0) || !isFinite(rho) || !isFinite(omega) ||
		!isFinite(deltaBetaRad) || !isFinite(spec.RadiusM) || !isFinite(spec.HubRadius) {
		return BEMTScalarResult{}
	}
	if n == 0 || spec.NumBlades <= 0 || omega <= 1e-3 || rho <= 0 || spec.RadiusM <= 0 || spec.RadiusM <= spec.HubRadius {
		return BEMTScalarResult{}
	}
	for i := 0; i < n; i++ {
		st := spec.Stations[i]
		if !isFinite(st.RadiusM) || !isFinite(st.ChordM) || st.ChordM <= 0 ||
			!isFinite(st.TwistRad) || !isFinite(st.Alpha0L) ||
			!isFinite(st.ClAlpha) || !isFinite(st.Cd0) || !isFinite(st.ClMax) {
			return BEMTScalarResult{}
		}
	}

	b := float64(spec.NumBlades)
	rTip := spec.RadiusM
	rHub := math.Max(spec.HubRadius, 0.05*rTip)
	vAxial := math.Max(v0, 0.0)

	var thrust, torque float64
	var prevDT, prevDQ, prevR float64
	const phiMin = 1e-4
	const phiMax = 0.5*math.Pi - 1e-4
	hasPrevPhi := false
	prevPhiSol := 0.0

	for i := 0; i < n; i++ {
		st := spec.Stations[i]
		r := st.RadiusM
		var dt, dq float64
		if r > rHub && r < rTip {
			beta := st.TwistRad + deltaBetaRad
			clAlpha := bemtDefaultIfZero(st.ClAlpha, 5.73)
			cd0 := bemtDefaultIfZero(st.Cd0, 0.012)
			clMax := bemtDefaultIfZero(st.ClMax, 1.35)
			sigma := b * st.ChordM / (2.0 * math.Pi * r)
			tipCoef := (0.5 * b) * (rTip - r) / r
			hubCoef := (0.5 * b) * (r - rHub) / rHub
			lambdaR := vAxial / (omega * r)

			var lo, hi, rLo, rHi float64
			hasBracket := false
			var guess float64
			if hasPrevPhi {
				guess = prevPhiSol
			} else if lambdaR > 0 {
				guess = math.Atan(lambdaR) + 0.06
			} else {
				guess = math.Min(0.25, math.Max(0.05, 0.5*beta))
			}
			if guess < phiMin+0.02 {
				guess = phiMin + 0.02
			} else if guess > phiMax-0.02 {
				guess = phiMax - 0.02
			}
			gLo := math.Max(phiMin, guess-0.14)
			gHi := math.Min(phiMax, guess+0.14)
			rGLo, _, _, _, _, _ := bemtEvalResidual(gLo, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
			rGHi, _, _, _, _, _ := bemtEvalResidual(gHi, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
			if (rGLo <= 0 && rGHi >= 0) || (rGLo >= 0 && rGHi <= 0) {
				lo, hi, rLo, rHi = gLo, gHi, rGLo, rGHi
				hasBracket = true
			} else {
				lo, hi = phiMin, phiMax
				rLo, _, _, _, _, _ = bemtEvalResidual(lo, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
				rHi, _, _, _, _, _ = bemtEvalResidual(hi, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
				hasBracket = (rLo <= 0 && rHi >= 0) || (rLo >= 0 && rHi <= 0)
				if !hasBracket {
					const scanN = 24
					prevPhi := phiMin
					prevR := rLo
					bestPhi := math.Max(phiMin, math.Min(phiMax, math.Atan(lambdaR)))
					bestAbs := math.Inf(1)
					for s := 1; s <= scanN; s++ {
						curPhi := phiMin + (phiMax-phiMin)*float64(s)/float64(scanN)
						curR, _, _, _, _, _ := bemtEvalResidual(curPhi, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
						if math.Abs(curR) < bestAbs {
							bestAbs = math.Abs(curR)
							bestPhi = curPhi
						}
						if (prevR <= 0 && curR >= 0) || (prevR >= 0 && curR <= 0) {
							lo, rLo = prevPhi, prevR
							hi, rHi = curPhi, curR
							hasBracket = true
							break
						}
						prevPhi, prevR = curPhi, curR
					}
					if !hasBracket {
						lo, hi = bestPhi, bestPhi
					}
				}
			}
			var F, sPhi, cPhi, cn, ct float64
			haveFinal := false
			if hasBracket {
				if !isFinite(rHi) {
					rHi, _, _, _, _, _ = bemtEvalResidual(hi, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
				}
				lastSide := 0
				for iter := 0; iter < 48; iter++ {
					if hi-lo <= 1e-11 {
						break
					}
					var mid float64
					useBisect := iter%6 == 5 || rHi == rLo
					if !useBisect {
						mid = lo - rLo*(hi-lo)/(rHi-rLo)
						margin := 1e-3 * (hi - lo)
						if !(mid > lo+margin && mid < hi-margin) {
							useBisect = true
						}
					}
					if useBisect {
						mid = 0.5 * (lo + hi)
					}
					var rMid float64
					rMid, F, sPhi, cPhi, cn, ct = bemtEvalResidual(mid, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
					if math.Abs(rMid) <= 1e-11 {
						lo, hi = mid, mid
						haveFinal = true
						break
					}
					if (rLo <= 0 && rMid <= 0) || (rLo >= 0 && rMid >= 0) {
						lo, rLo = mid, rMid
						if lastSide == -1 {
							rHi *= 0.5
						}
						lastSide = -1
					} else {
						hi, rHi = mid, rMid
						if lastSide == 1 {
							rLo *= 0.5
						}
						lastSide = 1
					}
				}
			}
			phi := 0.5 * (lo + hi)
			prevPhiSol = phi
			hasPrevPhi = true
			if !haveFinal {
				_, F, sPhi, cPhi, cn, ct = bemtEvalResidual(phi, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
			}
			kp := sigma * ct / (4.0 * F * sPhi * cPhi)
			if kp > 5.0 {
				kp = 5.0
			} else if kp < -0.5 {
				kp = -0.5
			}
			ap := kp / (1.0 + kp)
			vTan := omega * r * (1.0 - ap)
			vAx := vTan * (sPhi / cPhi)
			wSq := vAx*vAx + vTan*vTan
			dt = 0.5 * rho * wSq * b * st.ChordM * cn
			dq = 0.5 * rho * wSq * b * st.ChordM * ct * r
		}
		if i > 0 {
			dr := r - prevR
			thrust += 0.5 * (prevDT + dt) * dr
			torque += 0.5 * (prevDQ + dq) * dr
		}
		prevDT, prevDQ, prevR = dt, dq, r
	}

	power := torque * omega
	nRev := omega / (2.0 * math.Pi)
	diam := 2.0 * rTip
	d2 := diam * diam
	d4 := d2 * d2
	j := v0 / math.Max(nRev*diam, 1e-6)
	ctCoeff := thrust / math.Max(rho*nRev*nRev*d4, 1e-9)
	cpCoeff := power / math.Max(rho*nRev*nRev*nRev*d4*diam, 1e-9)
	eta := 0.0
	if power > 1e-3 && v0 > 0 {
		eta = math.Max(0, math.Min(1.0, thrust*v0/power))
	}
	areaDisk := math.Pi * (rTip*rTip - rHub*rHub)
	vSlip := 0.0
	if thrust > 0 && areaDisk > 0 {
		vSlip = math.Sqrt(v0*v0 + 2.0*thrust/(rho*areaDisk))
	}

	return BEMTScalarResult{
		ThrustN:      thrust,
		TorqueNm:     torque,
		PowerW:       power,
		Efficiency:   eta,
		AdvanceRatio: j,
		CT:           ctCoeff,
		CP:           cpCoeff,
		VSlipMS:      vSlip,
	}
}
