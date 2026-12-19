package mission

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
)

// PropulsionMode distinguishes fuel-burning aircraft from battery-electric UAVs.
type PropulsionMode string

const (
	PropFuel     PropulsionMode = "fuel"
	PropElectric PropulsionMode = "electric"
)

// BatterySpec defines electrical energy storage and drivetrain efficiencies for electric aircraft.
type BatterySpec struct {
	CapacityWh float64 `json:"capacity_wh"` // Total pack energy (Wh)
	UsableFrac float64 `json:"usable_frac"` // Usable SoC window (default 0.85)
	MotorEff   float64 `json:"motor_eff"`   // Motor + ESC efficiency (default 0.88)
	PropEff    float64 `json:"prop_eff"`    // Propeller efficiency (default 0.78)
	MassKg     float64 `json:"mass_kg"`     // Battery pack mass (kg)
}

// MissionPerfInput configures a coupled mission performance & payload-range evaluation.
type MissionPerfInput struct {
	Model        AircraftPerfModel `json:"-"`
	Mode         PropulsionMode    `json:"mode"`
	OEWKg        float64           `json:"oew_kg"`          // Operating empty weight (excl. fuel/payload/removable battery)
	MTOWKg       float64           `json:"mtow_kg"`         // Maximum takeoff weight
	MaxPayloadKg float64           `json:"max_payload_kg"`  // Maximum structural payload
	MaxFuelKg    float64           `json:"max_fuel_kg"`     // Maximum fuel capacity (PropFuel)
	Battery      BatterySpec       `json:"battery"`         // Battery spec (PropElectric)
	CruiseAltM   float64           `json:"cruise_alt_m"`    // Design cruise altitude (m)
	CruiseMach   float64           `json:"cruise_mach"`     // Design cruise Mach (0 = auto best-range Mach)
	LoiterAltM   float64           `json:"loiter_alt_m"`    // Loiter altitude (m)
	LoiterMach   float64           `json:"loiter_mach"`     // Loiter Mach (0 = auto minimum-power Mach)
	ReserveFrac  float64           `json:"reserve_frac"`    // Fuel/energy reserve fraction in [0, 0.5)
	MuRoll       float64           `json:"mu_roll"`         // Rolling resistance coeff (default 0.025)
	MuBrake      float64           `json:"mu_brake"`        // Braking friction coeff (default 0.45)
	MaxAltSweepM float64           `json:"max_alt_sweep_m"` // Upper altitude for climb schedule (default 20000 m)
}

// ClimbPoint holds best-climb metrics at one altitude.
type ClimbPoint struct {
	AltM             float64 `json:"alt_m"`
	ROCMS            float64 `json:"roc_m_s"`
	BestClimbSpeedMS float64 `json:"best_climb_speed_m_s"`
	Mach             float64 `json:"mach"`
	ThrustAvailN     float64 `json:"thrust_avail_n"`
	DragMinN         float64 `json:"drag_min_n"`
}

// MissionPerfSummary holds cruise range, loiter endurance, climb/ceiling, field performance,
// and the coupled payload-range curve.
type MissionPerfSummary struct {
	Mode             PropulsionMode      `json:"mode"`
	CruiseRangeM     float64             `json:"cruise_range_m"`
	CruiseSpeedMS    float64             `json:"cruise_speed_m_s"`
	CruiseLD         float64             `json:"cruise_ld"`
	LoiterEnduranceS float64             `json:"loiter_endurance_s"`
	LoiterSpeedMS    float64             `json:"loiter_speed_m_s"`
	LoiterLD         float64             `json:"loiter_ld"`
	MaxClimbRateMS   float64             `json:"max_climb_rate_m_s"`
	ServiceCeilingM  float64             `json:"service_ceiling_m"`
	AbsoluteCeilingM float64             `json:"absolute_ceiling_m"`
	Field            FieldPerfResult     `json:"field"`
	PayloadRange     []PayloadRangePoint `json:"payload_range"`
	ClimbProfile     []ClimbPoint        `json:"climb_profile"`
	Infeasible       bool                `json:"infeasible,omitempty"`
	InfeasibleReason string              `json:"infeasible_reason,omitempty"`
}

// ComputeMissionPerformance evaluates coupled cruise range, loiter endurance, climb schedule,
// takeoff/landing field performance, and payload-range trade for fuel or electric aircraft.
func ComputeMissionPerformance(in MissionPerfInput) (MissionPerfSummary, error) {
	if err := validatePerfModel(in.Model); err != nil {
		return MissionPerfSummary{}, err
	}
	if !isFinite(in.OEWKg) || in.OEWKg <= 0 || !isFinite(in.MTOWKg) || in.MTOWKg < in.OEWKg {
		return MissionPerfSummary{}, errors.New("mission: invalid OEWKg or MTOWKg")
	}
	if !isFinite(in.MaxPayloadKg) || in.MaxPayloadKg < 0 {
		return MissionPerfSummary{}, errors.New("mission: invalid MaxPayloadKg")
	}
	if !isFinite(in.CruiseAltM) || in.CruiseAltM < 0 || !isFinite(in.LoiterAltM) || in.LoiterAltM < 0 {
		return MissionPerfSummary{}, errors.New("mission: invalid cruise or loiter altitude")
	}
	reserve := in.ReserveFrac
	if !isFinite(reserve) || reserve < 0 {
		reserve = 0
	}
	if reserve >= 0.5 {
		return MissionPerfSummary{}, errors.New("mission: reserve fraction must be < 0.5")
	}

	mode := in.Mode
	if mode == "" {
		if in.Battery.CapacityWh > 0 && in.MaxFuelKg <= 0 {
			mode = PropElectric
		} else {
			mode = PropFuel
		}
	}

	muRoll := in.MuRoll
	if !isFinite(muRoll) || muRoll <= 0 {
		muRoll = 0.025
	}
	muBrake := in.MuBrake
	if !isFinite(muBrake) || muBrake <= 0 {
		muBrake = 0.45
	}

	const g0 = atmo.G0
	isa := atmo.DefaultISA()
	atmCruise := isa.Sample(in.CruiseAltM)
	atmLoiter := isa.Sample(in.LoiterAltM)

	// Resolve cruise speed (use provided CruiseMach or compute optimal L/D speed).
	cruiseV := in.CruiseMach * atmCruise.SpeedOfSound
	if !isFinite(cruiseV) || cruiseV <= 1.0 {
		cd0 := math.Max(in.Model.CD0(0.15), 1e-4)
		k := math.Max(in.Model.KInduced(0.15), 1e-4)
		clOpt := math.Sqrt(cd0 / k)
		cruiseV = math.Sqrt(2.0 * in.MTOWKg * g0 / (atmCruise.Rho * in.Model.WingAreaM2 * clOpt))
	}
	cruiseM := cruiseV / math.Max(atmCruise.SpeedOfSound, 1.0)

	// Resolve loiter speed (use provided LoiterMach or compute minimum-power speed CL = sqrt(3*CD0/K)).
	loiterV := in.LoiterMach * atmLoiter.SpeedOfSound
	if !isFinite(loiterV) || loiterV <= 1.0 {
		cd0 := math.Max(in.Model.CD0(0.10), 1e-4)
		k := math.Max(in.Model.KInduced(0.10), 1e-4)
		clMP := math.Min(in.Model.CLMaxClean(0.10)*0.85, math.Sqrt(3.0*cd0/k))
		if clMP < 0.2 {
			clMP = 0.6
		}
		loiterV = math.Sqrt(2.0 * in.MTOWKg * g0 / (atmLoiter.Rho * in.Model.WingAreaM2 * clMP))
	}
	loiterM := loiterV / math.Max(atmLoiter.SpeedOfSound, 1.0)

	summary := MissionPerfSummary{
		Mode:          mode,
		CruiseSpeedMS: cruiseV,
		LoiterSpeedMS: loiterV,
		Field:         ComputeFieldPerformance(in.Model, in.MTOWKg, 0, muRoll, muBrake),
	}

	// Climb schedule & ceilings at MTOW.
	maxAlt := in.MaxAltSweepM
	if !isFinite(maxAlt) || maxAlt <= 0 {
		maxAlt = 20000.0
	}
	summary.ClimbProfile, summary.MaxClimbRateMS, summary.ServiceCeilingM, summary.AbsoluteCeilingM =
		computeClimbSchedule(in.Model, in.MTOWKg, maxAlt)

	// Evaluate cruise and loiter L/D & range/endurance by propulsion mode.
	switch mode {
	case PropElectric:
		if !isFinite(in.Battery.CapacityWh) || in.Battery.CapacityWh <= 0 {
			return MissionPerfSummary{}, errors.New("mission: electric mode requires positive Battery.CapacityWh")
		}
		usable := in.Battery.UsableFrac
		if !isFinite(usable) || usable <= 0 || usable > 1 {
			usable = 0.85
		}
		etaM := in.Battery.MotorEff
		if !isFinite(etaM) || etaM <= 0 || etaM > 1 {
			etaM = 0.88
		}
		etaP := in.Battery.PropEff
		if !isFinite(etaP) || etaP <= 0 || etaP > 1 {
			etaP = 0.78
		}
		eUsableJ := in.Battery.CapacityWh * 3600.0 * usable * etaM * etaP * (1.0 - reserve)

		evalElec := func(massKg, altM, v float64) (rangeM, endurS, ld, dragN, thrustN float64) {
			atm := isa.Sample(altM)
			m := v / math.Max(atm.SpeedOfSound, 1.0)
			qS := 0.5 * atm.Rho * v * v * in.Model.WingAreaM2
			w := massKg * g0
			cl := w / math.Max(qS, 1e-3)
			cd := in.Model.CD0(m) + in.Model.KInduced(m)*cl*cl
			ld = cl / math.Max(cd, 1e-6)
			dragN = qS * cd
			thrustN, _ = in.Model.ThrustTSFC(m, altM, 1.0)
			rangeM = eUsableJ * ld / math.Max(w, 1e-3)
			endurS = eUsableJ / math.Max(dragN*v, 1e-3)
			return rangeM, endurS, ld, dragN, thrustN
		}

		// Design mission mass = min(MTOW, OEW + Battery + MaxPayload)
		baseMass := in.OEWKg + math.Max(0, in.Battery.MassKg)
		designPayload := math.Min(in.MaxPayloadKg, math.Max(0, in.MTOWKg-baseMass))
		designMass := math.Min(in.MTOWKg, baseMass+designPayload)
		cRange, _, cLD, cDrag, cThrust := evalElec(designMass, in.CruiseAltM, cruiseV)
		_, lEndur, lLD, _, _ := evalElec(designMass, in.LoiterAltM, loiterV)
		summary.CruiseRangeM = cRange
		summary.CruiseLD = cLD
		summary.LoiterEnduranceS = lEndur
		summary.LoiterLD = lLD
		if cThrust < cDrag {
			summary.Infeasible = true
			summary.InfeasibleReason = fmt.Sprintf("cruise thrust %.1f N < drag %.1f N", cThrust, cDrag)
		}

		// Electric payload-range curve: 5 points from MaxPayload down to Ferry (0 payload).
		summary.PayloadRange = make([]PayloadRangePoint, 0, 5)
		steps := 4
		for i := 0; i <= steps; i++ {
			frac := 1.0 - float64(i)/float64(steps)
			pay := designPayload * frac
			mKg := math.Max(baseMass, baseMass+pay)
			rM, _, _, _, _ := evalElec(mKg, in.CruiseAltM, cruiseV)
			lbl := fmt.Sprintf("Payload %.0f%%", frac*100.0)
			if i == 0 {
				lbl = "MaxPayload"
			} else if i == steps {
				lbl = "Ferry"
			}
			summary.PayloadRange = append(summary.PayloadRange, PayloadRangePoint{
				Label:     lbl,
				PayloadKg: pay,
				FuelKg:    in.Battery.MassKg,
				RangeM:    rM,
			})
		}

	default: // PropFuel
		if !isFinite(in.MaxFuelKg) || in.MaxFuelKg < 0 {
			return MissionPerfSummary{}, errors.New("mission: invalid MaxFuelKg")
		}
		effFuel := in.MaxFuelKg * (1.0 - reserve)
		pr3 := ComputePayloadRange(in.Model, in.OEWKg, in.MTOWKg, in.MaxPayloadKg, effFuel, cruiseM, in.CruiseAltM)
		summary.PayloadRange = []PayloadRangePoint{pr3[0], pr3[1], pr3[2]}

		// Design point: MaxFuel at MTOW (Point B) for range & endurance.
		wStart := in.OEWKg + pr3[1].PayloadKg + pr3[1].FuelKg
		wEnd := math.Max(in.OEWKg, wStart-pr3[1].FuelKg)
		wMid := 0.5 * (wStart + wEnd)

		qSCruise := 0.5 * atmCruise.Rho * cruiseV * cruiseV * in.Model.WingAreaM2
		clC := (wMid * g0) / math.Max(qSCruise, 1e-3)
		cdC := in.Model.CD0(cruiseM) + in.Model.KInduced(cruiseM)*clC*clC
		ldC := clC / math.Max(cdC, 1e-6)
		dragC := qSCruise * cdC
		thrustC, _ := in.Model.ThrustTSFC(cruiseM, in.CruiseAltM, 1.0)
		summary.CruiseLD = ldC
		summary.CruiseRangeM = pr3[1].RangeM
		if thrustC < dragC {
			summary.Infeasible = true
			summary.InfeasibleReason = fmt.Sprintf("cruise thrust %.1f N < drag %.1f N", thrustC, dragC)
		}

		// Breguet loiter endurance: E = (1 / (g0 * TSFC)) * (L/D)_loiter * ln(W_start / W_end).
		qSLoiter := 0.5 * atmLoiter.Rho * loiterV * loiterV * in.Model.WingAreaM2
		clL := (wMid * g0) / math.Max(qSLoiter, 1e-3)
		cdL := in.Model.CD0(loiterM) + in.Model.KInduced(loiterM)*clL*clL
		ldL := clL / math.Max(cdL, 1e-6)
		_, tsfcL := in.Model.ThrustTSFC(loiterM, in.LoiterAltM, 0.70)
		summary.LoiterLD = ldL
		if wStart > wEnd && tsfcL > 0 {
			summary.LoiterEnduranceS = (1.0 / (g0 * tsfcL)) * ldL * math.Log(wStart/wEnd)
		}
	}

	return summary, nil
}

// computeClimbSchedule sweeps altitude from 0 to maxAltM to compute max rate of climb,
// service ceiling (ROC <= 0.508 m/s = 100 fpm), and absolute ceiling (ROC <= 0).
func computeClimbSchedule(pm AircraftPerfModel, massKg, maxAltM float64) (pts []ClimbPoint, maxROC, serviceCeil, absCeil float64) {
	const g0 = atmo.G0
	const serviceROC = 0.508 // 100 ft/min standard aviation service ceiling
	isa := atmo.DefaultISA()
	w := massKg * g0

	const altSteps = 20
	pts = make([]ClimbPoint, 0, altSteps+1)
	foundService := false
	foundAbs := false

	for i := 0; i <= altSteps; i++ {
		alt := maxAltM * float64(i) / float64(altSteps)
		atm := isa.Sample(alt)
		clMax := math.Max(pm.CLMaxClean(0.2), 0.8)
		vStall := math.Sqrt(2.0 * w / (atm.Rho * pm.WingAreaM2 * clMax))
		vMin := math.Max(vStall*1.12, 8.0)
		vMax := math.Max(vMin*3.5, atm.SpeedOfSound*0.95)

		bestROC := -1e9
		bestV := vMin
		bestThr := 0.0
		bestDrg := 0.0
		const vSteps = 24
		for j := 0; j <= vSteps; j++ {
			v := vMin + (vMax-vMin)*float64(j)/float64(vSteps)
			m := v / math.Max(atm.SpeedOfSound, 1.0)
			qS := 0.5 * atm.Rho * v * v * pm.WingAreaM2
			cl := w / math.Max(qS, 1e-3)
			if cl > clMax {
				continue
			}
			cd := pm.CD0(m) + pm.KInduced(m)*cl*cl
			drag := qS * cd
			thrust, _ := pm.ThrustTSFC(m, alt, 1.0)
			roc := (thrust - drag) * v / w
			if roc > bestROC {
				bestROC = roc
				bestV = v
				bestThr = thrust
				bestDrg = drag
			}
		}
		if bestROC < -1e8 {
			bestROC = 0
		}
		if i == 0 || bestROC > maxROC {
			maxROC = math.Max(0, bestROC)
		}

		// Linearly interpolate ceiling crossings.
		if i > 0 {
			prev := pts[len(pts)-1]
			if !foundService && prev.ROCMS >= serviceROC && bestROC < serviceROC {
				frac := (prev.ROCMS - serviceROC) / math.Max(prev.ROCMS-bestROC, 1e-9)
				serviceCeil = prev.AltM + frac*(alt-prev.AltM)
				foundService = true
			}
			if !foundAbs && prev.ROCMS >= 0 && bestROC < 0 {
				frac := prev.ROCMS / math.Max(prev.ROCMS-bestROC, 1e-9)
				absCeil = prev.AltM + frac*(alt-prev.AltM)
				foundAbs = true
			}
		}

		pts = append(pts, ClimbPoint{
			AltM:             alt,
			ROCMS:            math.Max(0, bestROC),
			BestClimbSpeedMS: bestV,
			Mach:             bestV / math.Max(atm.SpeedOfSound, 1.0),
			ThrustAvailN:     bestThr,
			DragMinN:         bestDrg,
		})
		if foundAbs {
			break
		}
	}

	if !foundService && len(pts) > 0 && pts[len(pts)-1].ROCMS >= serviceROC {
		serviceCeil = pts[len(pts)-1].AltM
	}
	if !foundAbs && len(pts) > 0 && pts[len(pts)-1].ROCMS >= 0 {
		absCeil = pts[len(pts)-1].AltM
	}
	return pts, maxROC, serviceCeil, absCeil
}

// BuildPerfModelFromAircraft constructs an AircraftPerfModel coupled directly to
// an AircraftModel's geometry, live aerodynamic polar parameters, and propulsion specs.
func BuildPerfModelFromAircraft(
	m *model.AircraftModel,
	sRefM2, bRefM, cd0, oswaldE, clMax, slMaxThrustN, tsfcKgNS float64,
) AircraftPerfModel {
	if !isFinite(sRefM2) || sRefM2 <= 0 {
		if m != nil && m.Ref.SRef > 0 {
			sRefM2 = m.Ref.SRef
		} else {
			sRefM2 = 16.0
		}
	}
	if !isFinite(bRefM) || bRefM <= 0 {
		if m != nil && m.Ref.BRef > 0 {
			bRefM = m.Ref.BRef
		} else {
			bRefM = math.Sqrt(sRefM2 * 8.0)
		}
	}
	if !isFinite(cd0) || cd0 <= 1e-4 {
		cd0 = 0.025
	}
	if !isFinite(oswaldE) || oswaldE <= 0.1 || oswaldE > 1.0 {
		oswaldE = 0.80
	}
	if !isFinite(clMax) || clMax <= 0.4 {
		clMax = 1.45
	}
	ar := (bRefM * bRefM) / sRefM2
	kBase := 1.0 / (math.Pi * ar * oswaldE)

	type elecUnit struct {
		spec  prop.ElectricPowertrainSpec
		count float64
	}
	type pistonUnit struct {
		spec  prop.PistonSpec
		count float64
	}
	nMax := 3.8
	nEng := 1
	var elecUnits []elecUnit
	var elecPowerOnlyW float64
	var pistonUnits []pistonUnit
	var turbopropPowerW float64
	hasElectric := false
	hasPistonOrTurboprop := false
	hasJetOrOther := false
	if m != nil {
		if m.Structure.NLimitPos > 0 {
			nMax = m.Structure.NLimitPos
		}
		if len(m.Propulsion) > 0 {
			nEng = 0
			for _, p := range m.Propulsion {
				cnt := p.Count
				if cnt < 1 {
					cnt = 1
				}
				nEng += cnt
				pt := strings.ToLower(p.Type)
				switch pt {
				case "electric":
					hasElectric = true
					if p.BatteryCellsS > 0 || p.PropDiamM > 0 || p.MotorKV > 0 || p.PowerW <= 0 {
						elecUnits = append(elecUnits, elecUnit{
							spec:  prop.DefaultElectricPowertrain(p, 18.0, 0.0, 1.0),
							count: float64(cnt),
						})
					} else {
						elecPowerOnlyW += p.PowerW * float64(cnt)
					}
				case "piston_prop":
					hasPistonOrTurboprop = true
					pw := p.PowerW
					if pw <= 0 && p.MaxThrustN > 0 {
						pw = p.MaxThrustN * 25.0
					}
					pistonUnits = append(pistonUnits, pistonUnit{
						spec:  prop.PistonSpec{RatedPowerW: pw},
						count: float64(cnt),
					})
				case "turboprop":
					hasPistonOrTurboprop = true
					turbopropPowerW += p.PowerW * float64(cnt)
				default:
					hasJetOrOther = true
				}
			}
		}
	}
	if nEng < 1 {
		nEng = 1
	}
	if !isFinite(slMaxThrustN) || slMaxThrustN <= 0 {
		slMaxThrustN = 2500.0
		if m != nil {
			var sumT float64
			for _, p := range m.Propulsion {
				cnt := p.Count
				if cnt < 1 {
					cnt = 1
				}
				if p.MaxThrustN > 0 {
					sumT += p.MaxThrustN * float64(cnt)
				}
			}
			if sumT > 0 {
				slMaxThrustN = sumT
			}
		}
	}
	if !isFinite(tsfcKgNS) || tsfcKgNS <= 0 {
		tsfcKgNS = 1.8e-5
	}

	return AircraftPerfModel{
		WingAreaM2: sRefM2,
		CD0: func(mach float64) float64 {
			if mach > 0.78 {
				dm := mach - 0.78
				return cd0 + 0.08*dm*dm
			}
			return cd0
		},
		KInduced: func(mach float64) float64 {
			if mach > 0.95 {
				return kBase * 1.45
			}
			return kBase
		},
		CLMaxClean: func(mach float64) float64 {
			if mach > 0.75 {
				return math.Max(0.7, clMax*(1.0-0.35*(mach-0.75)))
			}
			return clMax
		},
		CLMaxTO:    clMax * 1.15,
		CLMaxLand:  clMax * 1.35,
		NMaxStruct: nMax,
		NumEngines: nEng,
		ThrustTSFC: func(mach, altM, pla float64) (float64, float64) {
			if pla <= 0 {
				return 0, tsfcKgNS
			}
			if pla > 1.0 {
				pla = 1.0
			}
			atm := atmo.DefaultISA().Sample(math.Max(0, altM))
			sigma := atm.Rho / atmo.Rho0
			v := math.Max(0.0, mach*atm.SpeedOfSound)

			// Electric propulsion: motor shaft torque/power has zero air-breathing density lapse.
			// Propeller thrust responds physically to rho via pkg/prop BLDC+BEMT coupling.
			if hasElectric && !hasJetOrOther && !hasPistonOrTurboprop {
				var totalT float64
				for _, eu := range elecUnits {
					ep := eu.spec
					ep.Throttle = pla
					pt := prop.SolveElectricPoint(ep, v, atm.Rho, nil, 0.0)
					totalT += pt.ThrustN * eu.count
				}
				if elecPowerOnlyW > 0 {
					vEff := math.Max(v, 10.0)
					totalT += (elecPowerOnlyW * 0.80 * pla) / vEff
				}
				return totalT, 0.0
			}

			// Piston / turboprop aircraft: air-breathing density lapse (Gagg-Farrar for piston, sigma^0.75 for turboprop).
			if hasPistonOrTurboprop && !hasJetOrOther {
				vEff := math.Max(v, 10.0)
				const etaP = 0.80
				var totalShaftW float64
				for _, pu := range pistonUnits {
					pw, _ := pu.spec.AvailablePower(atm.Rho, math.Max(0, altM), pla)
					totalShaftW += pw * pu.count
				}
				if turbopropPowerW > 0 {
					totalShaftW += turbopropPowerW * math.Pow(sigma, 0.75) * pla
				}
				t := (totalShaftW * etaP) / vEff
				if slMaxThrustN > 0 {
					capLapse := math.Pow(sigma, 0.75)
					if t > slMaxThrustN*capLapse*pla*1.5 {
						t = slMaxThrustN * capLapse * pla * 1.5
					}
				}
				return t, tsfcKgNS
			}

			// Turbofan / turbojet / default fallback.
			lapse := math.Pow(sigma, 0.70)
			t := slMaxThrustN * lapse * pla * (1.0 + 0.12*mach)
			return t, tsfcKgNS
		},
	}
}

func validatePerfModel(pm AircraftPerfModel) error {
	if !isFinite(pm.WingAreaM2) || pm.WingAreaM2 <= 0 {
		return errors.New("mission: WingAreaM2 must be finite and > 0")
	}
	if pm.CD0 == nil || pm.KInduced == nil || pm.CLMaxClean == nil || pm.ThrustTSFC == nil {
		return errors.New("mission: AircraftPerfModel callbacks (CD0, KInduced, CLMaxClean, ThrustTSFC) must be non-nil")
	}
	return nil
}
