// Package mission implements aircraft field performance (takeoff ground roll,
// V1/VR/V2, Balanced Field Length, OEI climb gradient, landing rollout),
// climb/ceiling schedules, Breguet & time-marching multi-segment missions with
// payload-range diagrams, and fighter Energy-Maneuverability (Ps contours,
// turn-rate doghouse plots, and corner velocity).
package mission

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/prop"
)

// AircraftPerfModel defines a lightweight drag-polar + thrust-callback performance model
// usable standalone or wired directly to AeroDB + EngineDeck.
type AircraftPerfModel struct {
	WingAreaM2 float64
	CD0        func(mach float64) float64
	KInduced   func(mach float64) float64
	CLMaxClean func(mach float64) float64
	CLMaxTO    float64
	CLMaxLand  float64
	NMaxStruct float64
	NumEngines int
	ThrustTSFC func(mach, altM, pla float64) (thrustN, tsfcKgNS float64)
}

// FieldPerfResult holds takeoff, Balanced Field Length (BFL), OEI climb, and landing metrics.
type FieldPerfResult struct {
	VStallTO     float64 `json:"v_stall_to_m_s"`
	V1MS         float64 `json:"v1_m_s"`
	VRMS         float64 `json:"vr_m_s"`
	V2MS         float64 `json:"v2_m_s"`
	GroundRollM  float64 `json:"ground_roll_m"`
	TakeoffDistM float64 `json:"takeoff_dist_m"`
	BFLM         float64 `json:"balanced_field_length_m"`
	OEIClimbGrad float64 `json:"oei_climb_gradient"`
	LandingDistM float64 `json:"landing_dist_m"`
}

// ComputeFieldPerformance simulates takeoff, Balanced Field Length (V1 bisection),
// FAR 25.121 OEI climb gradient, and landing rollout.
func ComputeFieldPerformance(pm AircraftPerfModel, massKg, altM, muRoll, muBrake float64) FieldPerfResult {
	const g0 = 9.80665
	_, _, rho := prop.ISAQuick(altM)
	t0, _, _ := prop.ISAQuick(altM)
	a0 := math.Sqrt(1.4 * 287.05287 * t0)
	w := massKg * g0

	clTO := math.Max(pm.CLMaxTO, 1.4)
	clLnd := math.Max(pm.CLMaxLand, 1.8)
	vStallTO := math.Sqrt(2.0 * w / (rho * pm.WingAreaM2 * clTO))
	vR := 1.10 * vStallTO
	v2 := 1.20 * vStallTO

	// Time-march all-engine ground roll to VR.
	simAccel := func(vStart, vEnd float64, engScale float64) float64 {
		v, dist := vStart, 0.0
		const dt = 0.05
		for v < vEnd && dist < 15000.0 {
			m := v / a0
			tAll, _ := pm.ThrustTSFC(m, altM, 1.0)
			tAvail := tAll * engScale
			q := 0.5 * rho * v * v
			clG := 0.35
			cd := pm.CD0(m) + pm.KInduced(m)*clG*clG + 0.025 // gear + flap drag
			lift := q * pm.WingAreaM2 * clG
			drag := q * pm.WingAreaM2 * cd
			fric := muRoll * math.Max(0, w-lift)
			acc := (tAvail - drag - fric) / massKg
			if acc < 0.05 {
				return 15000.0
			}
			v += acc * dt
			dist += v * dt
		}
		return dist
	}

	// Simulate abort braking from vDecision to 0 (with 2s pilot recognition delay).
	simStop := func(vDec float64) float64 {
		dist := vDec * 2.0
		v := vDec
		const dt = 0.05
		for v > 0.1 && dist < 15000.0 {
			m := v / a0
			q := 0.5 * rho * v * v
			drag := q * pm.WingAreaM2 * (pm.CD0(m) + 0.08) // spoilers + gear
			fric := muBrake * w
			dec := (drag + fric) / massKg
			v = math.Max(0, v-dec*dt)
			dist += v * dt
		}
		return dist
	}

	groundRoll := simAccel(0, vR, 1.0)
	// Airborne transition + climb to 10.7 m screen height.
	tV2, _ := pm.ThrustTSFC(v2/a0, altM, 1.0)
	dV2 := 0.5 * rho * v2 * v2 * pm.WingAreaM2 * (pm.CD0(v2/a0) + pm.KInduced(v2/a0)*math.Pow(clTO/1.44, 2) + 0.015)
	climbGradAEO := math.Max(0.03, (tV2-dV2)/w)
	airDist := v2*2.5 + 10.7/climbGradAEO

	// OEI second-segment climb gradient at V2 (1 engine failed out of NumEngines).
	nEng := pm.NumEngines
	if nEng < 1 {
		nEng = 2
	}
	oeiScale := float64(nEng-1) / float64(nEng)
	oeiGrad := (tV2*oeiScale - dV2) / w

	// Balanced Field Length via V1 bisection (ASD(V1) == AGD(V1)).
	lo, hi := 0.5*vR, vR
	var v1, bfl float64
	for i := 0; i < 25; i++ {
		mid := 0.5 * (lo + hi)
		dToV1 := simAccel(0, mid, 1.0)
		asd := dToV1 + simStop(mid)
		agd := dToV1 + simAccel(mid, vR, math.Max(oeiScale, 0.3)) + airDist*1.35
		v1 = mid
		bfl = 0.5 * (asd + agd)
		if asd < agd {
			lo = mid
		} else {
			hi = mid
		}
	}

	// Landing distance: 15.24 m screen height at 3 deg glide + braking rollout from Vref = 1.23*Vs0.
	vStallLnd := math.Sqrt(2.0 * w / (rho * pm.WingAreaM2 * clLnd))
	vRef := 1.23 * vStallLnd
	landAir := 15.24 / math.Tan(3.0*math.Pi/180.0)
	landDist := landAir + simStop(vRef)

	return FieldPerfResult{
		VStallTO: vStallTO, V1MS: v1, VRMS: vR, V2MS: v2,
		GroundRollM: groundRoll, TakeoffDistM: groundRoll + airDist,
		BFLM: bfl, OEIClimbGrad: oeiGrad, LandingDistM: landDist,
	}
}

// MissionSegment defines one leg of a multi-segment mission profile.
type MissionSegment struct {
	Name      string  `json:"name"` // "climb", "cruise", "loiter", "dash", "descent"
	AltM      float64 `json:"alt_m"`
	Mach      float64 `json:"mach"`
	RangeM    float64 `json:"range_m,omitempty"`
	DurationS float64 `json:"duration_s,omitempty"`
	PLA       float64 `json:"pla,omitempty"`
}

// MissionResult summarizes fuel burn, range, endurance, and segment breakdown.
type MissionResult struct {
	InitialMassKg    float64  `json:"initial_mass_kg"`
	FinalMassKg      float64  `json:"final_mass_kg"`
	FuelBurnedKg     float64  `json:"fuel_burned_kg"`
	TotalRangeM      float64  `json:"total_range_m"`
	TotalTimeS       float64  `json:"total_time_s"`
	CruiseLD         float64  `json:"cruise_ld"`
	Infeasible       bool     `json:"infeasible,omitempty"`
	InfeasibleReason string   `json:"infeasible_reason,omitempty"`
	InfeasibleSegs   []string `json:"infeasible_segments,omitempty"`
}

// RunTimeMarchingMission integrates trimmed fuel burn and range across all MissionSegments.
func RunTimeMarchingMission(pm AircraftPerfModel, initMassKg float64, segs []MissionSegment) MissionResult {
	const g0 = 9.80665
	mass := initMassKg
	var totRange, totTime, lastLD float64
	var infeasible bool
	var infeasibleReason string
	var infeasibleSegs []string

	for _, seg := range segs {
		t0, _, rho := prop.ISAQuick(seg.AltM)
		a0 := math.Sqrt(1.4 * 287.05287 * t0)
		v := math.Max(seg.Mach*a0, 30.0)
		q := 0.5 * rho * v * v

		steps := 20
		dur := seg.DurationS
		if dur <= 0 && seg.RangeM > 0 {
			dur = seg.RangeM / v
		}
		if dur <= 0 {
			continue
		}
		dt := dur / float64(steps)
		for s := 0; s < steps; s++ {
			cl := (mass * g0) / math.Max(q*pm.WingAreaM2, 1.0)
			cd := pm.CD0(seg.Mach) + pm.KInduced(seg.Mach)*cl*cl
			drag := q * pm.WingAreaM2 * cd
			lastLD = cl / math.Max(cd, 1e-6)
			pla := seg.PLA
			if pla <= 0 {
				pla = 0.85
			}
			thrustAvail, tsfc := pm.ThrustTSFC(seg.Mach, seg.AltM, pla)
			if seg.Name != "descent" && thrustAvail < drag {
				infeasible = true
				infeasibleSegs = append(infeasibleSegs, seg.Name)
				if infeasibleReason == "" {
					infeasibleReason = fmt.Sprintf("segment %q: available thrust %.1f N < drag %.1f N", seg.Name, thrustAvail, drag)
				}
				break
			}
			if thrustAvail <= 0 || tsfc <= 0 {
				totRange += v * dt
				totTime += dt
				continue
			}
			fuelBurn := drag * tsfc * dt
			mass = math.Max(initMassKg*0.35, mass-fuelBurn)
			totRange += v * dt
			totTime += dt
		}
	}
	return MissionResult{
		InitialMassKg: initMassKg, FinalMassKg: mass, FuelBurnedKg: initMassKg - mass,
		TotalRangeM: totRange, TotalTimeS: totTime, CruiseLD: lastLD,
		Infeasible: infeasible, InfeasibleReason: infeasibleReason, InfeasibleSegs: infeasibleSegs,
	}
}

// PayloadRangePoint is one corner of the classic 3-corner Payload-Range diagram.
type PayloadRangePoint struct {
	Label     string  `json:"label"`
	PayloadKg float64 `json:"payload_kg"`
	FuelKg    float64 `json:"fuel_kg"`
	RangeM    float64 `json:"range_m"`
}

// ComputePayloadRange calculates Points A (Max Payload), B (Max Fuel at MTOW), and C (Ferry).
func ComputePayloadRange(pm AircraftPerfModel, oewKg, mtowKg, maxPayKg, maxFuelKg, cruiseMach, cruiseAltM float64) [3]PayloadRangePoint {
	const g0 = 9.80665
	t0, _, rho := prop.ISAQuick(cruiseAltM)
	a0 := math.Sqrt(1.4 * 287.05287 * t0)
	v := cruiseMach * a0
	q := 0.5 * rho * v * v

	breguetRange := func(wStartKg, fuelKg float64) float64 {
		wEnd := math.Max(oewKg, wStartKg-fuelKg)
		wMid := 0.5 * (wStartKg + wEnd)
		cl := (wMid * g0) / math.Max(q*pm.WingAreaM2, 1.0)
		cd := pm.CD0(cruiseMach) + pm.KInduced(cruiseMach)*cl*cl
		ld := cl / math.Max(cd, 1e-6)
		_, tsfc := pm.ThrustTSFC(cruiseMach, cruiseAltM, 0.85)
		return (v / (g0 * math.Max(tsfc, 1e-7))) * ld * math.Log(wStartKg/wEnd)
	}

	fuelA := math.Min(maxFuelKg, math.Max(0, mtowKg-oewKg-maxPayKg))
	payB := math.Max(0, mtowKg-oewKg-maxFuelKg)
	return [3]PayloadRangePoint{
		{Label: "MaxPayload", PayloadKg: maxPayKg, FuelKg: fuelA, RangeM: breguetRange(oewKg+maxPayKg+fuelA, fuelA)},
		{Label: "MaxFuelMTOW", PayloadKg: payB, FuelKg: maxFuelKg, RangeM: breguetRange(oewKg+payB+maxFuelKg, maxFuelKg)},
		{Label: "Ferry", PayloadKg: 0, FuelKg: maxFuelKg, RangeM: breguetRange(oewKg+maxFuelKg, maxFuelKg)},
	}
}

// DoghousePoint holds one Mach sample of a Fighter Energy-Maneuverability turn-rate doghouse plot.
type DoghousePoint struct {
	Mach           float64 `json:"mach"`
	TASMS          float64 `json:"tas_m_s"`
	Ps1gMS         float64 `json:"ps_1g_m_s"`
	NzInst         float64 `json:"nz_inst"`
	NzSust         float64 `json:"nz_sust"`
	TurnRateInstRS float64 `json:"turn_rate_inst_rad_s"`
	TurnRateSustRS float64 `json:"turn_rate_sust_rad_s"`
	TurnRadiusMinM float64 `json:"turn_radius_min_m"`
}

// EMDiagram holds a fighter's Ps(M, h) contour grid and turn-rate doghouse metrics.
type EMDiagram struct {
	AltM            float64         `json:"alt_m"`
	MassKg          float64         `json:"mass_kg"`
	PLA             float64         `json:"pla"`
	Doghouse        []DoghousePoint `json:"doghouse"`
	CornerMach      float64         `json:"corner_mach"`
	CornerTASMS     float64         `json:"corner_tas_m_s"`
	MaxInstTurnRadS float64         `json:"max_inst_turn_rad_s"`
	MaxSustTurnRadS float64         `json:"max_sust_turn_rad_s"`
	Accel08to16S    float64         `json:"accel_08_to_16_s"`
}

// ComputeEMDiagram evaluates fighter Specific Excess Power Ps, turn-rate doghouse, corner velocity,
// and level acceleration time across Machs at combat altitude altM and massKg.
func ComputeEMDiagram(pm AircraftPerfModel, massKg, altM, pla float64, machs []float64) EMDiagram {
	const g0 = 9.80665
	t0, _, rho := prop.ISAQuick(altM)
	a0 := math.Sqrt(1.4 * 287.05287 * t0)
	w := massKg * g0
	nStruct := math.Max(pm.NMaxStruct, 7.0)

	em := EMDiagram{AltM: altM, MassKg: massKg, PLA: pla, Doghouse: make([]DoghousePoint, 0, len(machs))}

	for _, m := range machs {
		v := m * a0
		q := 0.5 * rho * v * v
		qS := q * pm.WingAreaM2
		thrust, _ := pm.ThrustTSFC(m, altM, pla)
		cd0 := pm.CD0(m)
		k := pm.KInduced(m)

		// 1-g Ps = (T - D_1g)*V / W.
		cl1 := w / math.Max(qS, 1.0)
		d1 := qS * (cd0 + k*cl1*cl1)
		ps1g := (thrust - d1) * v / w

		// Instantaneous load factor (aerodynamic CLmax vs structural nMax).
		nAero := qS * pm.CLMaxClean(m) / w
		nInst := math.Min(nStruct, math.Max(1.0, nAero))

		// Sustained load factor where T == D(n): qS*(cd0 + k*(n*W/qS)^2) = T.
		nSust := 1.0
		if thrust > qS*cd0 && k > 1e-6 {
			clSust := math.Sqrt((thrust/math.Max(qS, 1.0) - cd0) / k)
			nSust = math.Min(nInst, math.Max(1.0, clSust*qS/w))
		}

		trInst := g0 * math.Sqrt(math.Max(0, nInst*nInst-1.0)) / math.Max(v, 1.0)
		trSust := g0 * math.Sqrt(math.Max(0, nSust*nSust-1.0)) / math.Max(v, 1.0)
		rMin := math.Inf(1)
		if trInst > 1e-5 {
			rMin = v / trInst
		}

		em.Doghouse = append(em.Doghouse, DoghousePoint{
			Mach: m, TASMS: v, Ps1gMS: ps1g, NzInst: nInst, NzSust: nSust,
			TurnRateInstRS: trInst, TurnRateSustRS: trSust, TurnRadiusMinM: rMin,
		})
		if trInst > em.MaxInstTurnRadS {
			em.MaxInstTurnRadS = trInst
			em.CornerMach = m
			em.CornerTASMS = v
		}
		if trSust > em.MaxSustTurnRadS {
			em.MaxSustTurnRadS = trSust
		}
	}

	// Level acceleration time M=0.8 -> M=1.6 via trapezoidal integral of dV / (g*Ps/V).
	var accTime float64
	for i := 0; i < len(em.Doghouse)-1; i++ {
		p0, p1 := em.Doghouse[i], em.Doghouse[i+1]
		if p1.Mach <= 0.8 || p0.Mach >= 1.6 {
			continue
		}
		ax0 := g0 * p0.Ps1gMS / math.Max(p0.TASMS, 1.0)
		ax1 := g0 * p1.Ps1gMS / math.Max(p1.TASMS, 1.0)
		axAvg := 0.5 * (ax0 + ax1)
		if axAvg > 0.05 {
			accTime += (p1.TASMS - p0.TASMS) / axAvg
		}
	}
	em.Accel08to16S = accTime
	return em
}
