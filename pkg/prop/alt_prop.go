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
	if math.IsNaN(rho) || math.IsInf(rho, 0) || math.IsNaN(altM) || math.IsInf(altM, 0) || math.IsNaN(pla) || math.IsInf(pla, 0) || p.RatedPowerW <= 0 || rho <= 0 {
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
	if p.CriticalAltM > 0 && altM <= p.CriticalAltM {
		lapse = 1.0
	} else {
		// Gagg-Farrar altitude lapse law.
		lapse = math.Max(0.0, (sigma-0.117)/(1.0-0.117))
	}
	powerW = p.RatedPowerW * lapse * pla
	bsfc := p.BSFCKgPerWs
	if bsfc <= 0 {
		bsfc = 7.6e-8 // ~0.45 lbm/(hp*hr)
	}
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

// SolveBEMT evaluates propeller thrust, torque, power, and efficiency at flight speed v0 [m/s],
// air density rho [kg/m^3], angular speed omega [rad/s], and collective pitch offset deltaBetaRad [rad].
func SolveBEMT(spec BEMTPropSpec, v0, rho, omega, deltaBetaRad float64) BEMTResult {
	n := len(spec.Stations)
	for _, v := range []float64{v0, rho, omega, deltaBetaRad, spec.RadiusM, spec.HubRadius} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return BEMTResult{}
		}
	}
	if n == 0 || spec.NumBlades <= 0 || omega <= 1e-3 || rho <= 0 || spec.RadiusM <= 0 || spec.RadiusM <= spec.HubRadius {
		return BEMTResult{}
	}
	b := float64(spec.NumBlades)
	rTip := spec.RadiusM
	rHub := math.Max(spec.HubRadius, 0.05*rTip)
	vEff := math.Max(v0, 0.2)

	dtDr := make([]float64, n)
	dqDr := make([]float64, n)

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

		// Eval airfoil Cl, Cd with smooth post-stall Viterna blend.
		aero2D := func(alpha float64) (cl, cd float64) {
			clLin := clAlpha * (alpha - st.Alpha0L)
			if math.Abs(clLin) <= clMax {
				cl = clLin
				cd = cd0 + 0.015*cl*cl
			} else {
				sign := 1.0
				if clLin < 0 {
					sign = -1.0
				}
				cl = sign * (0.85*clMax + 0.3*math.Sin(2.0*alpha))
				cd = cd0 + 1.1*math.Sin(alpha)*math.Sin(alpha)
			}
			return cl, cd
		}

		// Ning's (2014) residual R(phi) = sin(phi)/(1+a) - (vEff/(omega*r))*cos(phi)/(1-a') = 0
		// For propellers (momentum-adding): a > 0, a' > 0 ->
		// k  = sigma * cn / (4 * F * sin^2(phi)), a  = k / (1 - k)
		// kp = sigma * ct / (4 * F * sin(phi)*cos(phi)), a' = kp / (1 + kp)
		resFn := func(phi float64) (res, a, ap, cn, ct float64) {
			sPhi, cPhi := math.Sincos(phi)
			if sPhi < 1e-6 {
				sPhi = 1e-6
			}
			if cPhi < 1e-6 {
				cPhi = 1e-6
			}
			fTip := (b / 2.0) * (rTip - r) / (r * sPhi)
			fHub := (b / 2.0) * (r - rHub) / (rHub * sPhi)
			F := (2.0 / math.Pi) * math.Acos(math.Min(1.0, math.Exp(-math.Min(fTip, 40.0)))) *
				(2.0 / math.Pi) * math.Acos(math.Min(1.0, math.Exp(-math.Min(fHub, 40.0))))
			if F < 1e-4 {
				F = 1e-4
			}
			alpha := beta - phi
			cl, cd := aero2D(alpha)
			// Propeller thrust coefficient normal to disk (cn) and torque coefficient tangential (ct).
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

			res = sPhi/(1.0+a) - (vEff/(omega*r))*cPhi/(1.0-ap)
			return res, a, ap, cn, ct
		}

		// Bracket and bisect phi in (1e-4, pi/2 - 1e-4).
		lo, hi := 1e-3, 0.5*math.Pi-1e-3
		rLo, _, _, _, _ := resFn(lo)
		for iter := 0; iter < 40; iter++ {
			mid := 0.5 * (lo + hi)
			rMid, _, _, _, _ := resFn(mid)
			if (rLo <= 0 && rMid <= 0) || (rLo >= 0 && rMid >= 0) {
				lo, rLo = mid, rMid
			} else {
				hi = mid
			}
		}
		phi := 0.5 * (lo + hi)
		_, a, ap, cn, ct := resFn(phi)
		vAx := vEff * (1.0 + a)
		vTan := omega * r * (1.0 - ap)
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
	j := v0 / math.Max(nRev*diam, 1e-6)
	ctCoeff := thrust / math.Max(rho*nRev*nRev*math.Pow(diam, 4), 1e-9)
	cpCoeff := power / math.Max(rho*nRev*nRev*nRev*math.Pow(diam, 5), 1e-9)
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
	s := math.Max(0.0, math.Min(1.0, b.SoC))
	vCell := 3.0 + 1.15*s - 0.25*math.Exp(-18.0*s) + 0.08*s*s*s
	return float64(b.CellsSeries) * vCell
}

// Step advances the 2-RC battery electrical & thermal state for requested power reqPowerW [W] over dt [s].
func (b *BatteryPack2RC) Step(reqPowerW, tAmbK, dt float64) (deliveredW, vTerm, currentA float64) {
	if b.SoC <= 0.02 || reqPowerW <= 0 {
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
		if b.R1Ohm > 0 && b.C1F > 0 {
			a1 := math.Exp(-dt / (b.R1Ohm * b.C1F))
			b.Vc1 = b.Vc1*a1 + currentA*b.R1Ohm*(1.0-a1)
		}
		if b.R2Ohm > 0 && b.C2F > 0 {
			a2 := math.Exp(-dt / (b.R2Ohm * b.C2F))
			b.Vc2 = b.Vc2*a2 + currentA*b.R2Ohm*(1.0-a2)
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
	if math.IsNaN(p0) || math.IsInf(p0, 0) || math.IsNaN(pla) || math.IsInf(pla, 0) || math.IsNaN(dt) || math.IsInf(dt, 0) {
		return 0, 0, 0
	}
	if p0 < 0 {
		p0 = 0
	}
	if r.PropMassKg <= 0 || r.MaxMDotKgS <= 0 || pla <= 0 {
		return 0, 0, 0
	}
	th := pla
	if r.IsSolid {
		th = 1.0
	} else {
		if th < r.MinThrottle {
			th = r.MinThrottle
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
