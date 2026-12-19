// Package mission implements aircraft field performance (takeoff ground roll,
// V1/VR/V2, Balanced Field Length, OEI climb gradient, landing rollout),
// climb/ceiling schedules, Breguet & time-marching multi-segment missions with
// payload-range diagrams, and fighter Energy-Maneuverability (Ps contours,
// turn-rate doghouse plots, and corner velocity).
package mission

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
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

// FieldPerfOptions configures non-ISA atmosphere, wind, runway slope, lift
// unloading during braking, and obstacle screen height for field performance.
type FieldPerfOptions struct {
	DeltaISAK         float64 `json:"delta_isa_k,omitempty"`         // Temperature deviation from ISA [K] (+ = hot day)
	HeadwindMPS       float64 `json:"headwind_m_s,omitempty"`        // Positive = headwind, negative = tailwind [m/s]
	RunwaySlope       float64 `json:"runway_slope,omitempty"`        // Fractional grade sin(theta): + = uphill, - = downhill
	SpoilerLiftDump   float64 `json:"spoiler_lift_dump,omitempty"`   // Fraction of ground-roll lift dumped by spoilers [0..1]
	ObstacleHeightM   float64 `json:"obstacle_height_m,omitempty"`   // Takeoff screen height: 15.0 m (CS-23 50 ft) or 10.7 m (FAR 25 35 ft)
	LandingObstacleM  float64 `json:"landing_obstacle_m,omitempty"`  // Landing screen height (default 15.24 m / 50 ft)
	GroundRollCL      float64 `json:"ground_roll_cl,omitempty"`      // Ground-attitude CL (default 0.35)
}

// FieldPerfResult holds takeoff, Balanced Field Length (BFL), OEI climb, and landing metrics.
type FieldPerfResult struct {
	VStallTO        float64 `json:"v_stall_to_m_s"`
	V1MS            float64 `json:"v1_m_s"`
	VRMS            float64 `json:"vr_m_s"`
	V2MS            float64 `json:"v2_m_s"`
	GroundRollM     float64 `json:"ground_roll_m"`
	TakeoffDistM    float64 `json:"takeoff_dist_m"`
	BFLM            float64 `json:"balanced_field_length_m"`
	OEIClimbGrad    float64 `json:"oei_climb_gradient"`
	LandingDistM    float64 `json:"landing_dist_m"`
	DensityAltM     float64 `json:"density_alt_m"`
	ObstacleHeightM float64 `json:"obstacle_height_m"`
}

// ComputeFieldPerformance simulates takeoff, Balanced Field Length (V1 bisection),
// FAR 25.121 OEI climb gradient, and landing rollout under standard ISA conditions.
func ComputeFieldPerformance(pm AircraftPerfModel, massKg, altM, muRoll, muBrake float64) FieldPerfResult {
	return ComputeFieldPerformanceWithOptions(pm, massKg, altM, muRoll, muBrake, FieldPerfOptions{})
}

// ComputeFieldPerformanceWithOptions simulates non-ISA CS-23 / FAR-25 field
// performance including density-altitude lapse (DeltaISAK), headwind, runway
// slope, aerodynamic lift unloading during braking (N = W - L), selectable
// 15 m vs 10.7 m screen height, and realistic aircraft CLMaxTO / CLMaxLand.
func ComputeFieldPerformanceWithOptions(pm AircraftPerfModel, massKg, altM, muRoll, muBrake float64, opts FieldPerfOptions) FieldPerfResult {
	const g0 = atmo.G0
	if !isFinite(altM) || altM < 0 {
		altM = 0
	}
	deltaISA := opts.DeltaISAK
	if !isFinite(deltaISA) {
		deltaISA = 0
	}
	atmISA := atmo.DefaultISA().Sample(altM)
	atm := atmo.ISA1976{DeltaT: deltaISA}.Sample(altM)
	rho := atm.Rho
	a0 := atm.SpeedOfSound
	// Density-altitude thrust scaling when non-ISA temperature alters air density
	// relative to ISA at the same pressure altitude.
	densRatio := rho / math.Max(atmISA.Rho, 1e-6)
	densAltM := atmo.DensityAltitude(rho)
	w := massKg * g0

	// Use actual aircraft CLMaxTO / CLMaxLand without artificial 1.4 / 1.8 minimum floors.
	clTO := pm.CLMaxTO
	if !isFinite(clTO) || clTO <= 0.1 {
		if pm.CLMaxClean != nil {
			clTO = pm.CLMaxClean(0.15)
		}
		if !isFinite(clTO) || clTO <= 0.1 {
			clTO = 1.2
		}
	}
	clLnd := pm.CLMaxLand
	if !isFinite(clLnd) || clLnd <= 0.1 {
		clLnd = clTO
	}

	headwind := opts.HeadwindMPS
	if !isFinite(headwind) {
		headwind = 0
	}
	slope := opts.RunwaySlope
	if !isFinite(slope) {
		slope = 0
	}
	slope = clampMission(slope, -0.15, 0.15)

	clG := opts.GroundRollCL
	if !isFinite(clG) || clG <= 0 {
		clG = 0.35
	}
	liftDump := opts.SpoilerLiftDump
	if !isFinite(liftDump) || liftDump < 0 {
		liftDump = 0
	} else if liftDump > 1.0 {
		liftDump = 1.0
	}
	clBrake := clG * (1.0 - liftDump)

	obsTO := opts.ObstacleHeightM
	if !isFinite(obsTO) || obsTO <= 0 {
		obsTO = 10.7 // Default FAR 25 35 ft; pass 15.0 for CS-23 50 ft
	}
	obsLand := opts.LandingObstacleM
	if !isFinite(obsLand) || obsLand <= 0 {
		obsLand = 15.24 // 50 ft standard landing screen height
	}

	vStallTO := math.Sqrt(2.0 * w / math.Max(rho*pm.WingAreaM2*clTO, 1e-6))
	vR := 1.10 * vStallTO
	v2 := 1.20 * vStallTO

	densScale := math.Pow(math.Max(densRatio, 0.2), 0.70)
	thrustNonISA := func(mach, pla float64) float64 {
		tISA, _ := pm.ThrustTSFC(mach, altM, pla)
		// Scale thrust for non-ISA density ratio (sigma_actual / sigma_ISA)^0.7.
		return tISA * densScale
	}

	// Time-march ground roll from ground speed vGSStart to TAS vEndTAS.
	simAccel := func(vGSStart, vEndTAS float64, engScale float64) float64 {
		vGS, dist := math.Max(0, vGSStart), 0.0
		vEndGS := math.Max(0, vEndTAS-headwind)
		const dt = 0.05
		for vGS < vEndGS && dist < 15000.0 {
			vTAS := math.Max(0, vGS+headwind)
			m := vTAS / math.Max(a0, 1.0)
			tAvail := thrustNonISA(m, 1.0) * engScale
			q := 0.5 * rho * vTAS * vTAS
			cd := pm.CD0(m) + pm.KInduced(m)*clG*clG + 0.025 // gear + flap drag
			lift := q * pm.WingAreaM2 * clG
			drag := q * pm.WingAreaM2 * cd
			fric := muRoll * math.Max(0, w-lift)
			slopeForce := w * slope
			acc := (tAvail - drag - fric - slopeForce) / massKg
			if acc < 0.05 {
				return 15000.0
			}
			vGS += acc * dt
			dist += vGS * dt
		}
		return dist
	}

	// Simulate abort/landing braking from TAS vDecTAS to 0 ground speed with lift
	// unloading N = max(0, W - L_brake) and runway slope effect.
	simStop := func(vDecTAS float64, recogDelayS float64) float64 {
		vGS := math.Max(0, vDecTAS-headwind)
		dist := vGS * recogDelayS
		const dt = 0.05
		for vGS > 0.1 && dist < 15000.0 {
			vTAS := math.Max(0, vGS+headwind)
			m := vTAS / math.Max(a0, 1.0)
			q := 0.5 * rho * vTAS * vTAS
			lift := q * pm.WingAreaM2 * clBrake
			drag := q * pm.WingAreaM2 * (pm.CD0(m) + 0.06 + 0.04*liftDump) // gear + optional spoilers
			normalForce := math.Max(0, w-lift)
			fric := muBrake * normalForce
			slopeForce := w * slope // uphill (+) helps deceleration, downhill (-) hurts
			dec := (drag + fric + slopeForce) / massKg
			if dec < 0.05 {
				return 15000.0
			}
			vGS = math.Max(0, vGS-dec*dt)
			dist += vGS * dt
		}
		return dist
	}

	groundRoll := simAccel(0, vR, 1.0)
	// Airborne transition + climb to selectable screen height obsTO (15.0 m CS-23 or 10.7 m FAR 25).
	tV2 := thrustNonISA(v2/math.Max(a0, 1.0), 1.0)
	dV2 := 0.5 * rho * v2 * v2 * pm.WingAreaM2 * (pm.CD0(v2/a0) + pm.KInduced(v2/a0)*math.Pow(clTO/1.44, 2) + 0.015)
	climbGradAEO := math.Max(0.03, (tV2-dV2)/w)
	v2GS := math.Max(1.0, v2-headwind)
	// Ground distance to clear obstacle scales with V_gs / V_tas.
	airDist := v2GS*2.5 + (obsTO/climbGradAEO)*(v2GS/math.Max(v2, 1.0))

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
		asd := dToV1 + simStop(mid, 2.0)
		agd := dToV1 + simAccel(math.Max(0, mid-headwind), vR, math.Max(oeiScale, 0.3)) + airDist*1.35
		v1 = mid
		bfl = 0.5 * (asd + agd)
		if asd < agd {
			lo = mid
		} else {
			hi = mid
		}
	}

	// Landing distance: obsLand screen height at 3 deg glide (adjusted for headwind) + braking rollout from Vref = 1.23*Vs0.
	vStallLnd := math.Sqrt(2.0 * w / math.Max(rho*pm.WingAreaM2*clLnd, 1e-6))
	vRef := 1.23 * vStallLnd
	vRefGS := math.Max(1.0, vRef-headwind)
	landAir := (obsLand / math.Tan(3.0*math.Pi/180.0)) * (vRefGS / math.Max(vRef, 1.0))
	landDist := landAir + simStop(vRef, 1.5)

	return FieldPerfResult{
		VStallTO: vStallTO, V1MS: v1, VRMS: vR, V2MS: v2,
		GroundRollM: groundRoll, TakeoffDistM: groundRoll + airDist,
		BFLM: bfl, OEIClimbGrad: oeiGrad, LandingDistM: landDist,
		DensityAltM: densAltM, ObstacleHeightM: obsTO,
	}
}

// MissionSegment defines one leg of a multi-segment mission profile.
type MissionSegment struct {
	Name          string      `json:"name"` // "taxi", "takeoff", "climb", "cruise", "loiter", "payload_drop", "descent", "landing", "reserve"
	Type          SegmentType `json:"type,omitempty"`
	AltM          float64     `json:"alt_m"`
	EndAltM       float64     `json:"end_alt_m,omitempty"`
	Mach          float64     `json:"mach,omitempty"`
	SpeedMS       float64     `json:"speed_m_s,omitempty"`
	RangeM        float64     `json:"range_m,omitempty"`
	DurationS     float64     `json:"duration_s,omitempty"`
	ClimbRateMS   float64     `json:"climb_rate_m_s,omitempty"`
	PLA           float64     `json:"pla,omitempty"`
	HeadwindMPS   float64     `json:"headwind_m_s,omitempty"`
	PayloadDropKg float64     `json:"payload_drop_kg,omitempty"`
	DeltaISAK     float64     `json:"delta_isa_k,omitempty"`
}

// MissionResult summarizes fuel burn, electric energy, range, endurance, and segment breakdown.
type MissionResult struct {
	Mode                  PropulsionMode         `json:"mode,omitempty"`
	InitialMassKg         float64                `json:"initial_mass_kg"`
	FinalMassKg           float64                `json:"final_mass_kg"`
	FuelBurnedKg          float64                `json:"fuel_burned_kg"`
	PayloadDroppedKg      float64                `json:"payload_dropped_kg,omitempty"`
	TotalRangeM           float64                `json:"total_range_m"`
	TotalTimeS            float64                `json:"total_time_s"`
	CruiseLD              float64                `json:"cruise_ld"`
	InitialSoC            float64                `json:"initial_soc,omitempty"`
	FinalSoC              float64                `json:"final_soc,omitempty"`
	TotalDragWorkJ        float64                `json:"total_drag_work_j,omitempty"`
	TotalPotentialEnergyJ float64                `json:"total_potential_energy_j,omitempty"`
	TotalPropulsiveWorkJ  float64                `json:"total_propulsive_work_j,omitempty"`
	TotalElecEnergyJ      float64                `json:"total_elec_energy_j,omitempty"`
	TotalElecEnergyWh     float64                `json:"total_elec_energy_wh,omitempty"`
	Segments              []MissionSegmentResult `json:"segments,omitempty"`
	Infeasible            bool                   `json:"infeasible,omitempty"`
	InfeasibleReason      string                 `json:"infeasible_reason,omitempty"`
	InfeasibleSegs        []string               `json:"infeasible_segments,omitempty"`
}

// RunTimeMarchingMission integrates trimmed fuel burn and range across all MissionSegments.
func RunTimeMarchingMission(pm AircraftPerfModel, initMassKg float64, segs []MissionSegment) MissionResult {
	return RunTimeMarchingMissionWithOptions(pm, initMassKg, segs, TimeMarchOptions{Mode: PropFuel})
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
