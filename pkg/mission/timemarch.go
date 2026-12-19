package mission

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
)

// SegmentType identifies the canonical phase of a multi-segment mission leg.
type SegmentType string

const (
	SegTaxi        SegmentType = "taxi"
	SegTakeoff     SegmentType = "takeoff"
	SegClimb       SegmentType = "climb"
	SegCruise      SegmentType = "cruise"
	SegLoiter      SegmentType = "loiter"
	SegPayloadDrop SegmentType = "payload_drop"
	SegDescent     SegmentType = "descent"
	SegLanding     SegmentType = "landing"
	SegReserve     SegmentType = "reserve"
)

// AllSegmentTypes returns the ordered list of supported mission segment types.
func AllSegmentTypes() []SegmentType {
	return []SegmentType{
		SegTaxi, SegTakeoff, SegClimb, SegCruise, SegLoiter,
		SegPayloadDrop, SegDescent, SegLanding, SegReserve,
	}
}

// ResolveSegmentType returns the canonical SegmentType for seg, inferring it
// from seg.Name when seg.Type is empty.
func ResolveSegmentType(seg MissionSegment) SegmentType {
	if seg.Type != "" {
		return SegmentType(strings.ToLower(strings.TrimSpace(string(seg.Type))))
	}
	n := strings.ToLower(strings.TrimSpace(seg.Name))
	switch {
	case strings.Contains(n, "taxi"):
		return SegTaxi
	case strings.Contains(n, "takeoff") || strings.Contains(n, "to"):
		if n == "to" || strings.Contains(n, "takeoff") {
			return SegTakeoff
		}
		return SegCruise
	case strings.Contains(n, "climb"):
		return SegClimb
	case strings.Contains(n, "loiter") || strings.Contains(n, "orbit") || strings.Contains(n, "hold"):
		return SegLoiter
	case strings.Contains(n, "drop") || strings.Contains(n, "payload") || strings.Contains(n, "jettison"):
		return SegPayloadDrop
	case strings.Contains(n, "descent") || strings.Contains(n, "descend"):
		return SegDescent
	case strings.Contains(n, "land"):
		return SegLanding
	case strings.Contains(n, "reserve"):
		return SegReserve
	default:
		return SegCruise
	}
}

// TimeMarchOptions configures fuel or electric discharge physics for
// RunTimeMarchingMissionWithOptions.
type TimeMarchOptions struct {
	Mode               PropulsionMode               `json:"mode,omitempty"`
	MinMassKg          float64                      `json:"min_mass_kg,omitempty"`
	ElectricPowertrain *prop.ElectricPowertrainSpec `json:"electric_powertrain,omitempty"`
	NumMotors          int                          `json:"num_motors,omitempty"`
	Battery            *prop.BatteryPack2RC         `json:"battery,omitempty"`
	PeukertExponent    float64                      `json:"peukert_exponent,omitempty"`  // >= 1.0 (default 1.05 for LiPo; 1.0 = ideal)
	PeukertRefHours    float64                      `json:"peukert_ref_hours,omitempty"` // Reference discharge time [h] (default 1.0 h)
	FallbackMotorEff   float64                      `json:"fallback_motor_eff,omitempty"`
	FallbackPropEff    float64                      `json:"fallback_prop_eff,omitempty"`
	AvionicsPowerW     float64                      `json:"avionics_power_w,omitempty"`
	MinSoC             float64                      `json:"min_soc,omitempty"`
}

// MissionSegmentResult holds energy, mass, range, and battery telemetry for one leg.
type MissionSegmentResult struct {
	Name             string      `json:"name"`
	Type             SegmentType `json:"type"`
	StartAltM        float64     `json:"start_alt_m"`
	EndAltM          float64     `json:"end_alt_m"`
	StartMassKg      float64     `json:"start_mass_kg"`
	EndMassKg        float64     `json:"end_mass_kg"`
	FuelBurnedKg     float64     `json:"fuel_burned_kg"`
	PayloadDroppedKg float64     `json:"payload_dropped_kg"`
	RangeM           float64     `json:"range_m"`
	DurationS        float64     `json:"duration_s"`
	MeanTASMS        float64     `json:"mean_tas_m_s"`
	MeanGSMS         float64     `json:"mean_gs_m_s"`
	MeanLD           float64     `json:"mean_ld"`
	DragWorkJ        float64     `json:"drag_work_j"`
	PotentialEnergyJ float64     `json:"potential_energy_j"`
	KineticEnergyJ   float64     `json:"kinetic_energy_j"`
	PropulsiveWorkJ  float64     `json:"propulsive_work_j"`
	ElecEnergyUsedJ  float64     `json:"elec_energy_used_j"`
	ElecEnergyUsedWh float64     `json:"elec_energy_used_wh"`
	StartSoC         float64     `json:"start_soc"`
	EndSoC           float64     `json:"end_soc"`
	MeanEffProp      float64     `json:"mean_eff_prop"`
	MeanEffMotor     float64     `json:"mean_eff_motor"`
	Infeasible       bool        `json:"infeasible,omitempty"`
}

// DefaultMissionSegments returns a standard 7-segment mission profile scaled for
// either a fuel aircraft or a small electric UAV.
func DefaultMissionSegments(mode PropulsionMode, cruiseAltM, cruiseSpeedMS float64) []MissionSegment {
	if !isFinite(cruiseAltM) || cruiseAltM < 20 {
		if mode == PropElectric {
			cruiseAltM = 120
		} else {
			cruiseAltM = 3000
		}
	}
	if !isFinite(cruiseSpeedMS) || cruiseSpeedMS < 5 {
		if mode == PropElectric {
			cruiseSpeedMS = 16.0
		} else {
			cruiseSpeedMS = 70.0
		}
	}
	if mode == PropElectric {
		return []MissionSegment{
			{Name: "Takeoff", Type: SegTakeoff, AltM: 0, EndAltM: 15, SpeedMS: math.Max(10, cruiseSpeedMS*0.8), DurationS: 10, PLA: 1.0},
			{Name: "Climb", Type: SegClimb, AltM: 15, EndAltM: cruiseAltM, SpeedMS: math.Max(10, cruiseSpeedMS*0.85), ClimbRateMS: 2.5, PLA: 0.90},
			{Name: "Cruise", Type: SegCruise, AltM: cruiseAltM, EndAltM: cruiseAltM, SpeedMS: cruiseSpeedMS, RangeM: 8000, PLA: 0.70},
			{Name: "Loiter", Type: SegLoiter, AltM: cruiseAltM, EndAltM: cruiseAltM, SpeedMS: math.Max(9, cruiseSpeedMS*0.80), DurationS: 300, PLA: 0.60},
			{Name: "Payload Drop", Type: SegPayloadDrop, AltM: cruiseAltM, EndAltM: cruiseAltM, PayloadDropKg: 0.25},
			{Name: "Descent", Type: SegDescent, AltM: cruiseAltM, EndAltM: 0, SpeedMS: math.Max(10, cruiseSpeedMS*0.90), ClimbRateMS: -2.0, PLA: 0.15},
			{Name: "Reserve", Type: SegReserve, AltM: 50, EndAltM: 50, SpeedMS: math.Max(9, cruiseSpeedMS*0.80), DurationS: 180, PLA: 0.60},
		}
	}
	return []MissionSegment{
		{Name: "Taxi", Type: SegTaxi, AltM: 0, EndAltM: 0, SpeedMS: 5, DurationS: 300, PLA: 0.08},
		{Name: "Takeoff", Type: SegTakeoff, AltM: 0, EndAltM: 50, SpeedMS: math.Max(20, cruiseSpeedMS*0.65), DurationS: 30, PLA: 1.0},
		{Name: "Climb", Type: SegClimb, AltM: 50, EndAltM: cruiseAltM, SpeedMS: math.Max(25, cruiseSpeedMS*0.82), ClimbRateMS: 5.0, PLA: 0.95},
		{Name: "Cruise", Type: SegCruise, AltM: cruiseAltM, EndAltM: cruiseAltM, SpeedMS: cruiseSpeedMS, RangeM: 350000, PLA: 0.85},
		{Name: "Loiter", Type: SegLoiter, AltM: math.Max(300, cruiseAltM*0.6), EndAltM: math.Max(300, cruiseAltM*0.6), SpeedMS: math.Max(20, cruiseSpeedMS*0.75), DurationS: 1200, PLA: 0.65},
		{Name: "Descent", Type: SegDescent, AltM: math.Max(300, cruiseAltM*0.6), EndAltM: 0, SpeedMS: math.Max(25, cruiseSpeedMS*0.85), ClimbRateMS: -4.0, PLA: 0.15},
		{Name: "Reserve", Type: SegReserve, AltM: 500, EndAltM: 500, SpeedMS: math.Max(20, cruiseSpeedMS*0.75), DurationS: 900, PLA: 0.65},
	}
}

// RunTimeMarchingMissionWithOptions integrates an energy-consistent multi-segment
// mission supporting both fuel burn (SFC) and electric discharge (BatteryPack2RC +
// Peukert capacity effect + headless pkg/prop BLDC/BEMT powertrain).
func RunTimeMarchingMissionWithOptions(pm AircraftPerfModel, initMassKg float64, segs []MissionSegment, opts TimeMarchOptions) MissionResult {
	const g0 = atmo.G0
	if !isFinite(initMassKg) || initMassKg <= 0 || !isFinite(pm.WingAreaM2) || pm.WingAreaM2 <= 0 {
		return MissionResult{
			InitialMassKg:    initMassKg,
			FinalMassKg:      initMassKg,
			Infeasible:       true,
			InfeasibleReason: "invalid initial mass or wing area",
		}
	}

	mode := opts.Mode
	if mode == "" {
		if opts.Battery != nil || opts.ElectricPowertrain != nil {
			mode = PropElectric
		} else {
			mode = PropFuel
		}
	}

	minMass := opts.MinMassKg
	if !isFinite(minMass) || minMass <= 0 {
		if mode == PropElectric {
			minMass = initMassKg * 0.10
		} else {
			minMass = initMassKg * 0.35
		}
	}
	if minMass > initMassKg {
		minMass = initMassKg
	}

	nMotors := opts.NumMotors
	if nMotors < 1 {
		nMotors = 1
	}
	peukertK := opts.PeukertExponent
	if !isFinite(peukertK) || peukertK < 1.0 {
		peukertK = 1.05
	}
	peukertRefH := opts.PeukertRefHours
	if !isFinite(peukertRefH) || peukertRefH <= 0 {
		peukertRefH = 1.0
	}
	etaM := opts.FallbackMotorEff
	if !isFinite(etaM) || etaM <= 0 || etaM > 1.0 {
		etaM = 0.88
	}
	etaP := opts.FallbackPropEff
	if !isFinite(etaP) || etaP <= 0 || etaP > 1.0 {
		etaP = 0.78
	}
	avionicsW := opts.AvionicsPowerW
	if !isFinite(avionicsW) || avionicsW < 0 {
		avionicsW = 0
	}
	minSoC := opts.MinSoC
	if !isFinite(minSoC) || minSoC < 0 || minSoC >= 1.0 {
		minSoC = 0.05
	}

	var batt *prop.BatteryPack2RC
	if mode == PropElectric {
		if opts.Battery != nil {
			bCopy := *opts.Battery
			batt = &bCopy
		} else if opts.ElectricPowertrain != nil {
			b := prop.NewBatteryPack2RC(*opts.ElectricPowertrain, 288.15)
			batt = &b
		} else {
			b := prop.BatteryPack2RC{
				CapacityAh:  5.0,
				CellsSeries: 6,
				CellsPar:    1,
				R0Ohm:       0.024,
				MaxCRate:    25.0,
				SoC:         1.0,
				TempK:       288.15,
			}
			batt = &b
		}
	}

	initSoC := 0.0
	if batt != nil {
		initSoC = batt.SoC
	}

	res := MissionResult{
		InitialMassKg: initMassKg,
		Mode:          mode,
		InitialSoC:    initSoC,
		Segments:      make([]MissionSegmentResult, 0, len(segs)),
	}

	mass := initMassKg
	var lastLD float64
	var curAlt float64

	markInfeasible := func(segName, reason string) {
		res.Infeasible = true
		res.InfeasibleSegs = append(res.InfeasibleSegs, segName)
		if res.InfeasibleReason == "" {
			res.InfeasibleReason = reason
		}
	}

	for segIdx, seg := range segs {
		st := ResolveSegmentType(seg)
		name := seg.Name
		if name == "" {
			name = string(st)
		}
		h0 := seg.AltM
		if !isFinite(h0) || h0 < 0 {
			h0 = curAlt
		}
		h1 := seg.EndAltM
		if !isFinite(h1) || h1 < 0 {
			h1 = h0
		}
		if st != SegClimb && st != SegDescent && st != SegTakeoff {
			h1 = h0
		} else if st == SegClimb && h1 <= h0 && seg.EndAltM == 0 {
			h1 = h0
		}

		segRes := MissionSegmentResult{
			Name:        name,
			Type:        st,
			StartAltM:   h0,
			EndAltM:     h1,
			StartMassKg: mass,
		}
		if batt != nil {
			segRes.StartSoC = batt.SoC
		}

		// Instantaneous payload drop segment.
		if st == SegPayloadDrop {
			drop := seg.PayloadDropKg
			if !isFinite(drop) || drop < 0 {
				drop = 0
			}
			maxDrop := math.Max(0, mass-minMass)
			if drop > maxDrop {
				drop = maxDrop
			}
			mass -= drop
			segRes.EndMassKg = mass
			segRes.PayloadDroppedKg = drop
			if batt != nil {
				segRes.EndSoC = batt.SoC
			}
			res.PayloadDroppedKg += drop
			res.Segments = append(res.Segments, segRes)
			curAlt = h1
			continue
		}

		// Sample mid-segment atmosphere (including optional non-ISA temperature deviation).
		hMidNom := 0.5 * (h0 + h1)
		atmNom := sampleMissionAtmo(hMidNom, seg.DeltaISAK)
		v := resolveSegmentSpeed(seg, atmNom.SpeedOfSound, st)
		hw := 0.0
		if isFinite(seg.HeadwindMPS) {
			hw = seg.HeadwindMPS
		}
		vGS := v - hw

		// Determine segment duration.
		dur := seg.DurationS
		if !isFinite(dur) || dur < 0 {
			dur = 0
		}
		dh := h1 - h0
		if dur <= 0 {
			switch {
			case seg.RangeM > 0:
				if vGS <= 0.1 {
					segRes.Infeasible = true
					segRes.EndMassKg = mass
					if batt != nil {
						segRes.EndSoC = batt.SoC
					}
					markInfeasible(name, fmt.Sprintf("segment %q: headwind %.1f m/s >= TAS %.1f m/s", name, hw, v))
					res.Segments = append(res.Segments, segRes)
					continue
				}
				dur = seg.RangeM / vGS
			case (st == SegClimb || st == SegDescent) && math.Abs(dh) > 0.1:
				rate := seg.ClimbRateMS
				if !isFinite(rate) || math.Abs(rate) < 0.05 {
					if st == SegClimb {
						rate = estimateClimbRate(pm, mass, hMidNom, v, seg.DeltaISAK, opts, batt, nMotors)
					} else {
						rate = -2.5
					}
				}
				if st == SegClimb && rate <= 0.05 {
					segRes.Infeasible = true
					segRes.EndMassKg = mass
					if batt != nil {
						segRes.EndSoC = batt.SoC
					}
					markInfeasible(name, fmt.Sprintf("segment %q: insufficient excess power to climb", name))
					res.Segments = append(res.Segments, segRes)
					continue
				}
				dur = math.Abs(dh) / math.Abs(rate)
			case st == SegTaxi || st == SegLanding:
				dur = 60.0
			case st == SegTakeoff:
				dur = 15.0
			}
		} else if (st == SegClimb || st == SegDescent) && dh == 0 && isFinite(seg.ClimbRateMS) && seg.ClimbRateMS != 0 {
			dh = seg.ClimbRateMS * dur
			h1 = math.Max(0, h0+dh)
			dh = h1 - h0
			segRes.EndAltM = h1
		}

		if dur <= 0 {
			segRes.EndMassKg = mass
			if batt != nil {
				segRes.EndSoC = batt.SoC
			}
			res.Segments = append(res.Segments, segRes)
			curAlt = h1
			continue
		}

		const steps = 20
		dt := dur / float64(steps)
		dhStep := dh / float64(steps)
		roc := dh / dur

		var sumLD, sumEffM, sumEffP float64
		var effCount int
		segFailed := false

		constAlt := dhStep == 0 && st != SegTakeoff
		var constMach, constQS, constCD0, constKInd, constThrustAvail, constTSFC float64
		pla := seg.PLA
		if !isFinite(pla) || pla <= 0 {
			if st == SegTaxi || st == SegLanding {
				pla = 0.08
			} else if st == SegClimb || st == SegTakeoff {
				pla = 1.0
			} else {
				pla = 0.85
			}
		}
		if constAlt {
			constMach = v / math.Max(atmNom.SpeedOfSound, 1.0)
			constQS = 0.5 * atmNom.Rho * v * v * pm.WingAreaM2
			if st != SegTaxi && st != SegLanding {
				constCD0 = pm.CD0(constMach)
				constKInd = pm.KInduced(constMach)
			}
			if mode == PropFuel {
				constThrustAvail, constTSFC = pm.ThrustTSFC(constMach, h0, pla)
			}
		}

		for s := 0; s < steps; s++ {
			var hStep, vStep, machStep, qS float64
			atm := atmNom
			if constAlt {
				hStep = h0
				vStep = v
				machStep = constMach
				qS = constQS
			} else {
				hStep = h0 + (float64(s)+0.5)*dhStep
				atm = sampleMissionAtmo(hStep, seg.DeltaISAK)
				vStep = v
				if st == SegTakeoff {
					// Linear ground/climb acceleration 0 -> v over takeoff leg; mean speed in substep.
					vStep = v * (float64(s) + 0.5) / float64(steps)
					if vStep < 0.5 {
						vStep = 0.5
					}
				}
				machStep = vStep / math.Max(atm.SpeedOfSound, 1.0)
				qS = 0.5 * atm.Rho * vStep * vStep * pm.WingAreaM2
			}

			var drag, tReq, dPE, dKE, dDragWork, dPropWork float64
			switch st {
			case SegTaxi, SegLanding:
				if mode == PropFuel {
					tIdle, tsfc := constThrustAvail, constTSFC
					if !constAlt {
						tIdle, tsfc = pm.ThrustTSFC(machStep, hStep, pla)
					}
					if tIdle > 0 && tsfc > 0 {
						fb := tIdle * tsfc * dt
						mass = math.Max(minMass, mass-fb)
						segRes.FuelBurnedKg += fb
					}
				} else if batt != nil {
					pIdle := avionicsW
					if opts.ElectricPowertrain != nil {
						ep := *opts.ElectricPowertrain
						ep.Throttle = pla
						pt := prop.SolveElectricPoint(ep, vStep, atm.Rho, batt, 0)
						pIdle += pt.ElecPowerW * float64(nMotors)
					} else {
						pIdle += 0.05 * mass * g0 * math.Max(vStep, 1.0)
					}
					eUsedJ, depleted := stepBatteryPeukert(batt, pIdle, atm.T, dt, peukertK, peukertRefH, minSoC)
					segRes.ElecEnergyUsedJ += eUsedJ
					if depleted {
						segFailed = true
						markInfeasible(name, fmt.Sprintf("segment %q: battery depleted (SoC %.1f%% < %.1f%%)", name, batt.SoC*100, minSoC*100))
					}
				}
				segRes.DurationS += dt
				if st == SegLanding && vGS > 0 {
					segRes.RangeM += math.Max(0, vGS) * dt
				}
				if segFailed {
					break
				}
				continue

			case SegTakeoff:
				sinG := clampMission(roc/math.Max(vStep, 1.0), 0.0, 0.7)
				cosG := math.Sqrt(math.Max(0.0, 1.0-sinG*sinG))
				cl := math.Min(math.Max(pm.CLMaxTO, 1.2), (mass*g0*cosG)/math.Max(qS, 1e-3))
				cd := pm.CD0(machStep) + pm.KInduced(machStep)*cl*cl
				drag = qS * cd
				accelForce := mass * (v / dur)
				tReq = drag + mass*g0*sinG + accelForce
				dDragWork = drag * vStep * dt
				dPE = mass * g0 * dhStep
				v0Sub := v * float64(s) / float64(steps)
				v1Sub := v * float64(s+1) / float64(steps)
				dKE = 0.5 * mass * (v1Sub*v1Sub - v0Sub*v0Sub)
				dPropWork = dDragWork + dPE + dKE
				sumLD += cl / math.Max(cd, 1e-6)

			case SegClimb:
				sinG := clampMission(roc/math.Max(vStep, 0.5), 0.0, 0.8)
				cosG := math.Sqrt(math.Max(0.0, 1.0-sinG*sinG))
				cl := (mass * g0 * cosG) / math.Max(qS, 1e-3)
				var cd float64
				if constAlt {
					cd = constCD0 + constKInd*cl*cl
				} else {
					cd = pm.CD0(machStep) + pm.KInduced(machStep)*cl*cl
				}
				drag = qS * cd
				tReq = drag + mass*g0*sinG
				dDragWork = drag * vStep * dt
				dPE = mass * g0 * dhStep
				dPropWork = dDragWork + dPE
				sumLD += cl / math.Max(cd, 1e-6)

			case SegDescent:
				sinG := clampMission(roc/math.Max(vStep, 0.5), -0.6, 0.0)
				cosG := math.Sqrt(math.Max(0.0, 1.0-sinG*sinG))
				cl := (mass * g0 * cosG) / math.Max(qS, 1e-3)
				var cd float64
				if constAlt {
					cd = constCD0 + constKInd*cl*cl
				} else {
					cd = pm.CD0(machStep) + pm.KInduced(machStep)*cl*cl
				}
				drag = qS * cd
				tReq = math.Max(0.0, drag+mass*g0*sinG)
				dDragWork = drag * vStep * dt
				dPE = mass * g0 * dhStep
				dPropWork = tReq * vStep * dt
				sumLD += cl / math.Max(cd, 1e-6)

			default: // SegCruise, SegLoiter, SegReserve
				cl := (mass * g0) / math.Max(qS, 1e-3)
				var cd float64
				if constAlt {
					cd = constCD0 + constKInd*cl*cl
				} else {
					cd = pm.CD0(machStep) + pm.KInduced(machStep)*cl*cl
				}
				drag = qS * cd
				tReq = drag
				dDragWork = drag * vStep * dt
				dPropWork = dDragWork
				sumLD += cl / math.Max(cd, 1e-6)
			}

			if mode == PropElectric {
				pElecW, eM, eP, okThrust, maxT := solveElectricSegmentPower(
					opts, batt, nMotors, vStep, atm.Rho, tReq, dPropWork/dt, etaM, etaP, avionicsW,
				)
				if st != SegDescent && !okThrust {
					segFailed = true
					markInfeasible(name, fmt.Sprintf("segment %q: max electric thrust %.2f N < required %.2f N", name, maxT, tReq))
					break
				}
				eUsedJ, depleted := stepBatteryPeukert(batt, pElecW, atm.T, dt, peukertK, peukertRefH, minSoC)
				segRes.ElecEnergyUsedJ += eUsedJ
				sumEffM += eM
				sumEffP += eP
				effCount++
				if depleted {
					segFailed = true
					markInfeasible(name, fmt.Sprintf("segment %q: battery depleted (SoC %.1f%% < %.1f%%)", name, batt.SoC*100, minSoC*100))
					break
				}
			} else {
				thrustAvail, tsfc := constThrustAvail, constTSFC
				if !constAlt {
					thrustAvail, tsfc = pm.ThrustTSFC(machStep, hStep, pla)
				}
				if st != SegDescent && thrustAvail < tReq {
					segFailed = true
					markInfeasible(name, fmt.Sprintf("segment %q: available thrust %.1f N < drag %.1f N", name, thrustAvail, tReq))
					break
				}
				if thrustAvail > 0 && tsfc > 0 && tReq > 0 {
					fuelBurn := tReq * tsfc * dt
					prevMass := mass
					mass = math.Max(minMass, mass-fuelBurn)
					segRes.FuelBurnedKg += prevMass - mass
				}
			}

			segRes.DragWorkJ += dDragWork
			segRes.PotentialEnergyJ += dPE
			segRes.KineticEnergyJ += dKE
			segRes.PropulsiveWorkJ += dPropWork
			segRes.DurationS += dt
			if st != SegLoiter && st != SegReserve {
				vGSStep := math.Max(0, vStep-hw)
				segRes.RangeM += vGSStep * dt
			}
			lastLD = sumLD / float64(s+1)
		}

		segRes.EndMassKg = mass
		segRes.MeanTASMS = v
		segRes.MeanGSMS = math.Max(0, vGS)
		if segRes.DurationS > 0 {
			segRes.MeanLD = lastLD
		}
		if effCount > 0 {
			segRes.MeanEffMotor = sumEffM / float64(effCount)
			segRes.MeanEffProp = sumEffP / float64(effCount)
		}
		segRes.ElecEnergyUsedWh = segRes.ElecEnergyUsedJ / 3600.0
		if batt != nil {
			segRes.EndSoC = batt.SoC
		}
		segRes.Infeasible = segFailed

		res.FuelBurnedKg += segRes.FuelBurnedKg
		res.TotalRangeM += segRes.RangeM
		res.TotalTimeS += segRes.DurationS
		res.TotalDragWorkJ += segRes.DragWorkJ
		res.TotalPotentialEnergyJ += segRes.PotentialEnergyJ
		res.TotalPropulsiveWorkJ += segRes.PropulsiveWorkJ
		res.TotalElecEnergyJ += segRes.ElecEnergyUsedJ
		res.Segments = append(res.Segments, segRes)
		if !segFailed {
			curAlt = h1
		}
		_ = segIdx
	}

	res.FinalMassKg = mass
	res.CruiseLD = lastLD
	res.TotalElecEnergyWh = res.TotalElecEnergyJ / 3600.0
	if batt != nil {
		res.FinalSoC = batt.SoC
	}
	return res
}

func sampleMissionAtmo(altM, deltaISAK float64) atmo.AtmoState {
	if !isFinite(altM) || altM < 0 {
		altM = 0
	}
	if !isFinite(deltaISAK) {
		deltaISAK = 0
	}
	return atmo.ISA1976{DeltaT: deltaISAK}.Sample(altM)
}

func resolveSegmentSpeed(seg MissionSegment, a0 float64, st SegmentType) float64 {
	if isFinite(seg.SpeedMS) && seg.SpeedMS > 0 {
		return seg.SpeedMS
	}
	if isFinite(seg.Mach) && seg.Mach > 0 {
		return math.Max(seg.Mach*a0, 0.5)
	}
	if st == SegTaxi || st == SegLanding {
		return 0
	}
	return 15.0
}

func estimateClimbRate(pm AircraftPerfModel, massKg, altM, v, deltaISAK float64, opts TimeMarchOptions, batt *prop.BatteryPack2RC, nMotors int) float64 {
	atm := sampleMissionAtmo(altM, deltaISAK)
	mach := v / math.Max(atm.SpeedOfSound, 1.0)
	qS := 0.5 * atm.Rho * v * v * pm.WingAreaM2
	w := massKg * atmo.G0
	cl := w / math.Max(qS, 1e-3)
	drag := qS * (pm.CD0(mach) + pm.KInduced(mach)*cl*cl)
	var tAvail float64
	if opts.ElectricPowertrain != nil {
		ep := *opts.ElectricPowertrain
		ep.Throttle = 1.0
		pt := prop.SolveElectricPoint(ep, v, atm.Rho, batt, 0)
		tAvail = pt.ThrustN * float64(nMotors)
	} else {
		tAvail, _ = pm.ThrustTSFC(mach, altM, 1.0)
	}
	return (tAvail - drag) * v / math.Max(w, 1e-3)
}

func solveElectricSegmentPower(
	opts TimeMarchOptions,
	batt *prop.BatteryPack2RC,
	nMotors int,
	v, rho, tReq, pMechW, fallbackEtaM, fallbackEtaP, avionicsW float64,
) (pElecW, effM, effP float64, ok bool, maxThrustN float64) {
	if tReq <= 1e-6 {
		return avionicsW, fallbackEtaM, fallbackEtaP, true, 0
	}
	if opts.ElectricPowertrain == nil {
		effSys := math.Max(fallbackEtaM*fallbackEtaP, 0.05)
		return pMechW/effSys + avionicsW, fallbackEtaM, fallbackEtaP, true, tReq * 2.0
	}

	ep := *opts.ElectricPowertrain
	ep.Throttle = 1.0
	maxPt := prop.SolveElectricPoint(ep, v, rho, batt, 0)
	maxT := maxPt.ThrustN * float64(nMotors)
	if maxT < tReq {
		return maxPt.ElecPowerW*float64(nMotors) + avionicsW, maxPt.MotorEfficiency, maxPt.PropEfficiency, false, maxT
	}

	// Single-loop inversion: find omega in [1, maxPt.OmegaRadS] such that prop thrust matches tReq/nMotors.
	bemt := prop.BuildPitchedBEMTProp(ep.PropDiamM, ep.PropPitchM, ep.PropBlades)
	tPerMotor := tReq / float64(nMotors)
	lo, hi := 1.0, math.Max(maxPt.OmegaRadS, 2.0)
	var bRes prop.BEMTResult
	for iter := 0; iter < 18; iter++ {
		mid := 0.5 * (lo + hi)
		bRes = prop.SolveBEMT(bemt, v, rho, mid, 0.0)
		if bRes.ThrustN < tPerMotor {
			lo = mid
		} else {
			hi = mid
		}
	}
	omega := 0.5 * (lo + hi)
	bRes = prop.SolveBEMT(bemt, v, rho, omega, 0.0)

	kv := ep.MotorKV
	if kv <= 0 {
		kv = 650.0
	}
	ke := 60.0 / (2.0 * math.Pi * kv)
	kt := ke
	rm := ep.MotorRmOhm
	if rm <= 0 {
		rm = 0.045
	}
	i0 := ep.MotorI0A
	if i0 <= 0 {
		i0 = 1.2
	}
	rESC := ep.ESCResistanceOhm
	if rESC <= 0 {
		rESC = 0.008
	}
	rPack := 0.02
	vEff := 14.8
	if batt != nil {
		if batt.R0Ohm > 0 {
			rPack = batt.R0Ohm
		}
		vEff = math.Max(1.0, batt.OpenCircuitVoltage()-batt.Vc1-batt.Vc2)
	}
	iMotor := bRes.TorqueNm/math.Max(kt, 1e-6) + i0
	vMotor := omega*ke + iMotor*(rm+rESC)
	// Buck-converter ESC power conservation: P_pack = P_motor_in = V_motor * I_motor, bounded by vEff.
	pMotorIn := math.Max(bRes.PowerW, vMotor*iMotor)
	if vMotor > vEff {
		pMotorIn = vEff * iMotor
	}
	_ = rPack
	elecMotorW := pMotorIn * float64(nMotors)
	mEff := 0.0
	if pMotorIn > 1e-3 {
		mEff = clampMission(bRes.PowerW/pMotorIn, 0.0, 0.96)
	}
	return elecMotorW + avionicsW, mEff, bRes.Efficiency, true, maxT
}

// stepBatteryPeukert advances batt by dt seconds at reqPowerW [W] and applies
// the Peukert effective discharge rate factor I_eff = I * (I / I_ref)^(k - 1).
func stepBatteryPeukert(batt *prop.BatteryPack2RC, reqPowerW, tAmbK, dt, peukertK, peukertRefH, minSoC float64) (energyJ float64, depleted bool) {
	if batt == nil || dt <= 0 {
		return 0, false
	}
	if reqPowerW <= 0 {
		return 0, batt.SoC < minSoC
	}
	delivW, _, currA := batt.Step(reqPowerW, tAmbK, dt)
	energyJ = delivW * dt
	if peukertK > 1.0 && currA > 0 && batt.CapacityAh > 0 {
		iRef := batt.CapacityAh / math.Max(peukertRefH, 0.1)
		if currA > iRef {
			iEff := currA * math.Pow(currA/iRef, peukertK-1.0)
			extraAh := (iEff - currA) * dt / 3600.0
			batt.SoC = math.Max(0.0, batt.SoC-extraAh/batt.CapacityAh)
		}
	}
	return energyJ, batt.SoC < minSoC
}

func clampMission(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
