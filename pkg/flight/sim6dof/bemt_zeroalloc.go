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

func bemtEvalResidual(
	phi, beta, alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR float64,
) (res, a, ap, cn, ct float64) {
	const invPi2 = 2.0 / math.Pi
	sPhi, cPhi := math.Sincos(phi)
	if sPhi < 1e-6 {
		sPhi = 1e-6
	}
	if cPhi < 1e-6 {
		cPhi = 1e-6
	}
	fTip := tipCoef / sPhi
	fHub := hubCoef / sPhi
	F := invPi2 * math.Acos(math.Min(1.0, math.Exp(-math.Min(fTip, 40.0)))) *
		invPi2 * math.Acos(math.Min(1.0, math.Exp(-math.Min(fHub, 40.0))))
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

	k := sigma * cn / (4.0 * F * sPhi * sPhi)
	if k > 0.7 {
		k = 0.7
	} else if k < -0.5 {
		k = -0.5
	}
	a = k / (1.0 - k)

	kp := sigma * ct / (4.0 * F * sPhi * cPhi)
	if kp > 0.7 {
		kp = 0.7
	} else if kp < -0.5 {
		kp = -0.5
	}
	ap = kp / (1.0 + kp)

	res = sPhi/(1.0+a) - lambdaR*cPhi/(1.0-ap)
	return res, a, ap, cn, ct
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
			!isFinite(st.TwistRad) || !isFinite(st.Alpha0L) {
			return BEMTScalarResult{}
		}
	}

	b := float64(spec.NumBlades)
	rTip := spec.RadiusM
	rHub := math.Max(spec.HubRadius, 0.05*rTip)
	vEff := math.Max(v0, 0.2)

	var thrust, torque float64
	var prevDT, prevDQ, prevR float64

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
			lambdaR := vEff / (omega * r)

			lo, hi := 1e-3, 0.5*math.Pi-1e-3
			rLo, _, _, _, _ := bemtEvalResidual(lo, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
			for iter := 0; iter < 40; iter++ {
				mid := 0.5 * (lo + hi)
				rMid, _, _, _, _ := bemtEvalResidual(mid, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
				if (rLo <= 0 && rMid <= 0) || (rLo >= 0 && rMid >= 0) {
					lo, rLo = mid, rMid
				} else {
					hi = mid
				}
			}
			phi := 0.5 * (lo + hi)
			_, a, ap, cn, ct := bemtEvalResidual(phi, beta, st.Alpha0L, clAlpha, cd0, clMax, sigma, tipCoef, hubCoef, lambdaR)
			vAx := vEff * (1.0 + a)
			vTan := omega * r * (1.0 - ap)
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
