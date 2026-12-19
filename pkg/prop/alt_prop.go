package prop

import (
	"math"
)

// PistonSpec defines a naturally aspirated or turbocharged aviation piston engine.
type PistonSpec struct {
	RatedPowerW   float64 `json:"rated_power_w"`    // Sea-level max shaft power [W]
	RatedRPM      float64 `json:"rated_rpm"`        // Rated crankshaft RPM
	CriticalAltM  float64 `json:"critical_alt_m"`   // 0 = naturally aspirated, >0 = turbocharged flat-rate alt
	BSFCKgPerWs   float64 `json:"bsfc_kg_per_w_s"`  // Brake specific fuel consumption [kg/(W*s)] (~7.5e-8 for AvGas)
}

// AvailablePower returns shaft power [W] at air density rho [kg/m^3], altitude altM [m], and throttle pla in [0,1].
func (p PistonSpec) AvailablePower(rho, altM, pla float64) (powerW, fuelFlowKgS float64) {
	if math.IsNaN(rho) || math.IsInf(rho, 0) || math.IsNaN(altM) || math.IsInf(altM, 0) ||
		math.IsNaN(pla) || math.IsInf(pla, 0) || math.IsNaN(p.RatedPowerW) || math.IsInf(p.RatedPowerW, 0) ||
		p.RatedPowerW <= 0 || rho <= 0 {
		return 0, 0
	}
	if pla < 0 {
		pla = 0
	}
	if pla > 1 {
		pla = 1
	}
	sigma := rho / 1.225
	lapse := 1.0
	if !math.IsNaN(p.CriticalAltM) && p.CriticalAltM > 0 && altM <= p.CriticalAltM {
		lapse = 1.0
	} else {
		// Gagg-Farrar altitude lapse law.
		lapse = math.Max(0.0, (sigma-0.117)/(1.0-0.117))
	}
	powerW = p.RatedPowerW * lapse * pla
	bsfc := defaultIfZero(p.BSFCKgPerWs, 7.6e-8) // ~0.45 lbm/(hp*hr)
	fuelFlowKgS = bsfc * powerW
	return powerW, fuelFlowKgS
}

// BladeStation describes one radial station of a BEMT propeller blade.
type BladeStation struct {
	RadiusM  float64 `json:"radius_m"`
	ChordM   float64 `json:"chord_m"`
	TwistRad float64 `json:"twist_rad"` // Geometric pitch angle beta [rad]
	ClAlpha  float64 `json:"cl_alpha"`  // 2D lift slope [1/rad] (default 2*pi)
	Alpha0L  float64 `json:"alpha_0l"`  // Zero-lift AoA [rad]
	Cd0      float64 `json:"cd0"`       // Minimum profile drag
	ClMax    float64 `json:"cl_max"`
}

// BEMTPropSpec defines a multi-blade propeller solved via Ning's (2014) guaranteed-convergent BEMT.
type BEMTPropSpec struct {
	NumBlades int            `json:"num_blades"`
	RadiusM   float64        `json:"radius_m"`
	HubRadius float64        `json:"hub_radius_m"`
	Stations  []BladeStation `json:"stations"`
}

// BEMTResult holds integrated propeller performance and radial distributions.
type BEMTResult struct {
	ThrustN      float64   `json:"thrust_n"`
	TorqueNm     float64   `json:"torque_nm"`
	PowerW       float64   `json:"power_w"`
	Efficiency   float64   `json:"efficiency"`
	AdvanceRatio float64   `json:"advance_ratio"`
	CT           float64   `json:"ct"`
	CP           float64   `json:"cp"`
	VSlipMS      float64   `json:"v_slip_m_s"`
	RadialDTdR   []float64 `json:"radial_dt_dr"`
	RadialDQdR   []float64 `json:"radial_dq_dr"`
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
		// e <= exp(-3) ~= 0.0498: 4-term arcsin series is accurate to < 6e-14.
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

// SolveBEMT evaluates propeller thrust, torque, power, and efficiency at flight speed v0 [m/s],
// air density rho [kg/m^3], angular speed omega [rad/s], and collective pitch offset deltaBetaRad [rad].
func SolveBEMT(spec BEMTPropSpec, v0, rho, omega, deltaBetaRad float64) BEMTResult {
	n := len(spec.Stations)
	for _, v := range [6]float64{v0, rho, omega, deltaBetaRad, spec.RadiusM, spec.HubRadius} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return BEMTResult{}
		}
	}
	if n == 0 || spec.NumBlades <= 0 || omega <= 1e-3 || rho <= 0 || spec.RadiusM <= 0 || spec.RadiusM <= spec.HubRadius {
		return BEMTResult{}
	}
	for _, st := range spec.Stations {
		if math.IsNaN(st.RadiusM) || math.IsInf(st.RadiusM, 0) ||
			math.IsNaN(st.ChordM) || math.IsInf(st.ChordM, 0) || st.ChordM <= 0 ||
			math.IsNaN(st.TwistRad) || math.IsInf(st.TwistRad, 0) ||
			math.IsNaN(st.Alpha0L) || math.IsInf(st.Alpha0L, 0) ||
			math.IsNaN(st.ClAlpha) || math.IsInf(st.ClAlpha, 0) ||
			math.IsNaN(st.Cd0) || math.IsInf(st.Cd0, 0) ||
			math.IsNaN(st.ClMax) || math.IsInf(st.ClMax, 0) {
			return BEMTResult{}
		}
	}
	b := float64(spec.NumBlades)
	rTip := spec.RadiusM
	rHub := math.Max(spec.HubRadius, 0.05*rTip)
	vAxial := math.Max(v0, 0.0)

	radialSlab := make([]float64, 2*n)
	dtDr := radialSlab[0:n]
	dqDr := radialSlab[n : 2*n]

	const phiMin = 1e-4
	const phiMax = 0.5*math.Pi - 1e-4
	hasPrevPhi := false
	prevPhiSol := 0.0

	for i, st := range spec.Stations {
		r := st.RadiusM
		if r <= rHub || r >= rTip {
			continue
		}
		beta := st.TwistRad + deltaBetaRad
		clAlpha := defaultIfZero(st.ClAlpha, 5.73)
		cd0 := defaultIfZero(st.Cd0, 0.012)
		clMax := defaultIfZero(st.ClMax, 1.35)
		sigma := b * st.ChordM / (2.0 * math.Pi * r)
		tipCoef := (0.5 * b) * (rTip - r) / r
		hubCoef := (0.5 * b) * (r - rHub) / rHub
		lambdaR := vAxial / (omega * r)

		// Try a tight warm-started bracket first (from previous station or atan(lambdaR))
		// to cut root-finding evaluations by ~2-3x while falling back to the full [phiMin, phiMax] bracket.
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
		dtDr[i] = 0.5 * rho * wSq * b * st.ChordM * cn
		dqDr[i] = 0.5 * rho * wSq * b * st.ChordM * ct * r
	}

	// Trapezoidal radial integration.
	var thrust, torque float64
	for i := 0; i < n-1; i++ {
		dr := spec.Stations[i+1].RadiusM - spec.Stations[i].RadiusM
		thrust += 0.5 * (dtDr[i] + dtDr[i+1]) * dr
		torque += 0.5 * (dqDr[i] + dqDr[i+1]) * dr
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

	return BEMTResult{
		ThrustN:      thrust,
		TorqueNm:     torque,
		PowerW:       power,
		Efficiency:   eta,
		AdvanceRatio: j,
		CT:           ctCoeff,
		CP:           cpCoeff,
		VSlipMS:      vSlip,
		RadialDTdR:   dtDr,
		RadialDQdR:   dqDr,
	}
}

// BatteryPack2RC models a lithium-ion battery pack with 2-RC Thevenin polarization dynamics.
type BatteryPack2RC struct {
	CapacityAh   float64 `json:"capacity_ah"`
	CellsSeries  int     `json:"cells_series"`
	CellsPar     int     `json:"cells_parallel"`
	R0Ohm        float64 `json:"r0_ohm"`
	R1Ohm, C1F   float64 `json:"-"`
	R2Ohm, C2F   float64 `json:"-"`
	MaxCRate     float64 `json:"max_c_rate"`
	SoC          float64 `json:"soc"`
	Vc1, Vc2     float64 `json:"-"`
	TempK        float64 `json:"temp_k"`
	ThermalCapJK float64 `json:"thermal_cap_j_k"`
	CoolCoeffWK  float64 `json:"cool_coeff_w_k"`
}

// OpenCircuitVoltage returns pack OCV(SoC) [V] using a standard NMC lithium-ion discharge curve.
func (b *BatteryPack2RC) OpenCircuitVoltage() float64 {
	if b == nil || b.CellsSeries <= 0 {
		return 0
	}
	s := b.SoC
	if math.IsNaN(s) || math.IsInf(s, -1) || s < 0 {
		s = 0
	} else if math.IsInf(s, 1) || s > 1 {
		s = 1
	}
	vCell := 3.0 + 1.15*s - 0.25*math.Exp(-18.0*s) + 0.08*s*s*s
	return float64(b.CellsSeries) * vCell
}

// Step advances the 2-RC battery electrical & thermal state for requested power reqPowerW [W] over dt [s].
func (b *BatteryPack2RC) Step(reqPowerW, tAmbK, dt float64) (deliveredW, vTerm, currentA float64) {
	if b == nil {
		return 0, 0, 0
	}
	if math.IsNaN(b.SoC) || math.IsInf(b.SoC, -1) || b.SoC < 0 {
		b.SoC = 0
	} else if math.IsInf(b.SoC, 1) || b.SoC > 1 {
		b.SoC = 1
	}
	if math.IsNaN(b.Vc1) || math.IsInf(b.Vc1, 0) {
		b.Vc1 = 0
	}
	if math.IsNaN(b.Vc2) || math.IsInf(b.Vc2, 0) {
		b.Vc2 = 0
	}
	if math.IsNaN(reqPowerW) || math.IsInf(reqPowerW, 0) || reqPowerW <= 0 ||
		math.IsNaN(b.CapacityAh) || math.IsInf(b.CapacityAh, 0) || b.CapacityAh <= 0 ||
		b.CellsSeries <= 0 || b.SoC <= 0.02 {
		return 0, b.OpenCircuitVoltage(), 0
	}
	vOC := b.OpenCircuitVoltage()
	r0 := defaultIfZero(b.R0Ohm, 0.02)
	vEff := math.Max(1.0, vOC-b.Vc1-b.Vc2)
	// Solve I * (vEff - I * r0) = reqPowerW.
	disc := vEff*vEff - 4.0*r0*reqPowerW
	if disc < 0 {
		currentA = vEff / (2.0 * r0)
	} else {
		currentA = (vEff - math.Sqrt(disc)) / (2.0 * r0)
	}
	maxI := defaultIfZero(b.MaxCRate, 5.0) * b.CapacityAh
	if currentA > maxI {
		currentA = maxI
	}
	vTerm = vEff - currentA*r0
	deliveredW = vTerm * currentA
	if dt > 0 && !math.IsNaN(dt) && !math.IsInf(dt, 0) {
		b.SoC = math.Max(0.0, b.SoC-(currentA*dt)/(3600.0*math.Max(b.CapacityAh, 1e-3)))
		if !math.IsNaN(b.R1Ohm) && !math.IsInf(b.R1Ohm, 0) && b.R1Ohm > 0 &&
			!math.IsNaN(b.C1F) && !math.IsInf(b.C1F, 0) && b.C1F > 0 {
			a1 := math.Exp(-dt / (b.R1Ohm * b.C1F))
			b.Vc1 = b.Vc1*a1 + currentA*b.R1Ohm*(1.0-a1)
		}
		if !math.IsNaN(b.R2Ohm) && !math.IsInf(b.R2Ohm, 0) && b.R2Ohm > 0 &&
			!math.IsNaN(b.C2F) && !math.IsInf(b.C2F, 0) && b.C2F > 0 {
			a2 := math.Exp(-dt / (b.R2Ohm * b.C2F))
			b.Vc2 = b.Vc2*a2 + currentA*b.R2Ohm*(1.0-a2)
		}
		if math.IsNaN(tAmbK) || math.IsInf(tAmbK, 0) || tAmbK <= 0 {
			tAmbK = 288.15
		}
		if math.IsNaN(b.TempK) || math.IsInf(b.TempK, 0) || b.TempK <= 0 {
			b.TempK = tAmbK
		}
		cTh := defaultIfZero(b.ThermalCapJK, 50000.0)
		hCool := defaultIfZero(b.CoolCoeffWK, 40.0)
		qGen := currentA * currentA * r0
		tEq := tAmbK + qGen/hCool
		aTh := math.Exp(-dt * hCool / cTh)
		b.TempK = tEq + (b.TempK-tEq)*aTh
	}
	return deliveredW, vTerm, currentA
}

// RocketSpec models a throttleable liquid bipropellant or solid-grain rocket engine.
type RocketSpec struct {
	IsSolid     bool    `json:"is_solid"`
	CStarMS     float64 `json:"c_star_m_s"`     // Characteristic velocity c* [m/s]
	CFVac       float64 `json:"cf_vac"`         // Vacuum thrust coefficient
	ExitAreaM2  float64 `json:"exit_area_m2"`   // Nozzle exit area Ae [m^2]
	MaxMDotKgS  float64 `json:"max_mdot_kg_s"`  // Propellant mass flow at PLA=1 [kg/s]
	MinThrottle float64 `json:"min_throttle"`   // Minimum throttle for liquid rockets
	PropMassKg  float64 `json:"prop_mass_kg"`   // Remaining propellant mass [kg]
}

// EvaluateRocket computes altitude-compensated thrust, Isp, and propellant flow.
func (r *RocketSpec) EvaluateRocket(p0, pla, dt float64) (thrustN, ispS, mDot float64) {
	if r == nil || math.IsNaN(p0) || math.IsInf(p0, 0) || math.IsNaN(pla) || math.IsInf(pla, 0) || math.IsNaN(dt) || math.IsInf(dt, 0) {
		return 0, 0, 0
	}
	for _, v := range [5]float64{r.PropMassKg, r.MaxMDotKgS, r.CStarMS, r.CFVac, r.ExitAreaM2} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, 0, 0
		}
	}
	if p0 < 0 {
		p0 = 0
	}
	if r.PropMassKg <= 0 || r.MaxMDotKgS <= 0 || r.CStarMS <= 0 || r.CFVac <= 0 || r.ExitAreaM2 < 0 || pla <= 0 {
		return 0, 0, 0
	}
	th := pla
	if r.IsSolid {
		th = 1.0
	} else {
		minTh := sanitizeScalar(r.MinThrottle)
		if minTh < 0 {
			minTh = 0
		}
		if th < minTh {
			th = minTh
		}
		if th > 1.0 {
			th = 1.0
		}
	}
	mDot = r.MaxMDotKgS * th
	if dt > 0 && mDot*dt > r.PropMassKg {
		mDot = r.PropMassKg / dt
	}
	thrustN = math.Max(0, mDot*r.CStarMS*r.CFVac-p0*r.ExitAreaM2)
	if mDot > 1e-9 {
		ispS = thrustN / (mDot * 9.80665)
	}
	if dt > 0 {
		r.PropMassKg = math.Max(0, r.PropMassKg-mDot*dt)
	}
	return thrustN, ispS, mDot
}
