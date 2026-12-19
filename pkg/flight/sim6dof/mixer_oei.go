package sim6dof

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const degToRad = math.Pi / 180.0
const radToDeg = 180.0 / math.Pi

// SetEngineFailed toggles failure and feathering state on engine index idx
// (0 <= idx < cfg.Propulsion.EngineCount) for live OEI asymmetric-thrust testing.
func (s *Simulator) SetEngineFailed(idx int, failed, feathered bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.cfg.Propulsion.EngineCount
	if n > MaxEngines {
		n = MaxEngines
	}
	if idx < 0 || idx >= n {
		return
	}
	s.cfg.Propulsion.Engines[idx].Failed = failed
	s.cfg.Propulsion.Engines[idx].Feathered = feathered
}

// mapControlsWithMixerZeroAlloc maps pilot commands through s.cfg.Mixer (when
// configured) with zero heap allocations: Q-Feel dynamic-pressure scaling,
// aileron differential, flap-to-elevator pitch-trim interconnect, and
// alpha/q-scheduled Rudder-Aileron Interconnect (ARI).
func (s *Simulator) mapControlsWithMixerZeroAlloc(
	cmd ControlCommand,
	qbar, alphaRad float64,
) [model.NumControlSlots]float64 {
	slots := s.mapControlsToSlotsLocked(cmd)
	mx := s.cfg.Mixer
	if mx == nil {
		return slots
	}
	adb := s.cfg.AeroDB
	pitch, roll, yaw := cmd.EffectiveAxes()

	// 1. Q-Feel dynamic-pressure scaling factor in [MinGain, 1.0].
	qScale := mx.QFeel.Evaluate(qbar)

	// 2. Aileron differential: up-going deflection exceeds down-going deflection.
	// Net effective roll deflection scales smoothly with (1 + 0.25*kDiff) while
	// reducing adverse yaw coupling.
	kDiff := clamp(mx.AileronDifferential, 0.0, 1.0)
	ailUp := math.Abs(roll) * (1.0 + 0.5*kDiff)
	ailDown := math.Abs(roll) * (1.0 - 0.5*kDiff)
	effRollMag := clamp(0.5*(ailUp+ailDown), 0.0, 1.0)
	effRoll := math.Copysign(effRollMag, roll) * qScale

	// 3. Flap-to-elevator pitch-trim compensation [deg -> rad].
	flapDeg := cmd.Flaps * s.cfg.MaxFlapRad * radToDeg
	deFlapRad := mx.FlapPitch.Evaluate(flapDeg) * degToRad

	// Match AeroDB sign conventions for elevator, aileron, and rudder.
	elevSign := -1.0
	if adb != nil && len(adb.Controls.CmDelta[model.SlotElevator]) > 0 && adb.Controls.CmDelta[model.SlotElevator][0] > 0 {
		elevSign = 1.0
	}
	ailSign := -1.0
	if adb != nil && len(adb.Controls.ClDelta[model.SlotAileron]) > 0 && adb.Controls.ClDelta[model.SlotAileron][0] > 0 {
		ailSign = 1.0
	}
	rudSign := -1.0
	if adb != nil && len(adb.Controls.CnDelta[model.SlotRudder]) > 0 && adb.Controls.CnDelta[model.SlotRudder][0] > 0 {
		rudSign = 1.0
	}

	// 4. ARI (Aileron-Rudder Interconnect) scheduled by AoA and optional Q-Feel.
	ari := mx.ARI
	alphaDeg := alphaRad * radToDeg
	alphaScale := 1.0
	if ari.AlphaSlopePerDeg != 0 {
		rawScale := 1.0 + ari.AlphaSlopePerDeg*(alphaDeg-ari.AlphaRefDeg)
		minS := ari.MinAlphaScale
		maxS := ari.MaxAlphaScale
		if maxS <= 0 {
			maxS = 2.0
		}
		alphaScale = clamp(rawScale, minS, maxS)
	}
	ariGain := ari.KARI * alphaScale
	if ari.ScheduleWithQ {
		ariGain *= qScale
	}
	effAilRad := ailSign * effRoll * s.cfg.MaxAileronRad
	ariRudderRad := rudSign * (ariGain * effRoll * s.cfg.MaxAileronRad)

	hasElevon := adb != nil && len(adb.Controls.CmDelta[model.SlotLeftElevon]) > 0 &&
		math.Abs(adb.Controls.CmDelta[model.SlotLeftElevon][0]) > 1e-5 &&
		(len(adb.Controls.CmDelta[model.SlotElevator]) == 0 || math.Abs(adb.Controls.CmDelta[model.SlotElevator][0]) <= 1e-5)

	if hasElevon {
		ePitchSign := -1.0
		if adb.Controls.CmDelta[model.SlotLeftElevon][0] > 0 {
			ePitchSign = 1.0
		}
		eRollSign := 1.0
		if len(adb.Controls.ClDelta[model.SlotLeftElevon]) > 0 && adb.Controls.ClDelta[model.SlotLeftElevon][0] < 0 {
			eRollSign = -1.0
		}
		de := ePitchSign*pitch*qScale*s.cfg.MaxElevatorRad + deFlapRad
		da := eRollSign * effRoll * s.cfg.MaxAileronRad
		slots[model.SlotLeftElevon] = clamp(de+da, -s.cfg.MaxElevatorRad, s.cfg.MaxElevatorRad)
		slots[model.SlotRightElevon] = clamp(de-da, -s.cfg.MaxElevatorRad, s.cfg.MaxElevatorRad)
	} else {
		de := elevSign*pitch*qScale*s.cfg.MaxElevatorRad + deFlapRad
		slots[model.SlotElevator] = clamp(de, -s.cfg.MaxElevatorRad, s.cfg.MaxElevatorRad)
		slots[model.SlotAileron] = clamp(effAilRad, -s.cfg.MaxAileronRad, s.cfg.MaxAileronRad)
	}

	dr := rudSign*yaw*qScale*s.cfg.MaxRudderRad + ariRudderRad
	slots[model.SlotRudder] = clamp(dr, -s.cfg.MaxRudderRad, s.cfg.MaxRudderRad)
	return slots
}

// evalWave56RuntimeIncrementsLocked computes zero-allocation runtime aerodynamic
// increments from s.cfg.AeroCoupling (highlift flaps/spoilers, installation/gear
// drag, and propeller slipstream dynamic-pressure augmentation).
func (s *Simulator) evalWave56RuntimeIncrementsLocked(
	cmd ControlCommand,
	qbar, thrust float64,
) (dCL, dCD, dCm, dAlphaStall, slipQFactor float64) {
	ac := s.cfg.AeroCoupling
	adb := s.cfg.AeroDB

	if cmd.Flaps > 0 {
		if adb == nil || len(adb.Controls.CLDelta[model.SlotFlap]) == 0 {
			if ac.FlapDeltaCL != 0 {
				dCL += ac.FlapDeltaCL * cmd.Flaps
			}
			if ac.FlapDeltaCm != 0 {
				dCm += ac.FlapDeltaCm * cmd.Flaps
			}
		}
		if adb == nil || len(adb.Controls.CDDelta[model.SlotFlap]) == 0 {
			if ac.FlapDeltaCD0 > 0 {
				dCD += ac.FlapDeltaCD0 * cmd.Flaps
			}
		}
		dAlphaStall = ac.FlapDeltaAlphaStallRad * cmd.Flaps
	}

	if cmd.Airbrake > 0 {
		if adb == nil || len(adb.Controls.CLDelta[model.SlotSpeedbrake]) == 0 {
			dCL += ac.SpoilerDeltaCL * cmd.Airbrake
			dCm += ac.SpoilerDeltaCm * cmd.Airbrake
		}
		if adb == nil || len(adb.Controls.CDDelta[model.SlotSpeedbrake]) == 0 {
			if ac.SpoilerDeltaCD0 > 0 {
				dCD += ac.SpoilerDeltaCD0 * cmd.Airbrake
			}
		}
	}

	if cmd.Gear > 0 && (adb == nil || len(adb.Controls.CDDelta[model.SlotGear]) == 0) {
		if ac.GearDeltaCD0 > 0 {
			dCD += ac.GearDeltaCD0 * cmd.Gear
		}
	}

	if ac.InstallationCD0 > 0 {
		dCD += ac.InstallationCD0
	}

	// Propeller slipstream dynamic-pressure augmentation:
	// q_slip / q_inf = 1 + T / (q_inf * A_disk), weighted by immersed wing fraction.
	slipQFactor = 1.0
	if ac.SlipstreamWingFrac > 0 && ac.PropDiskAreaM2 > 1e-4 && thrust > 0 && qbar > 1.0 {
		tCoeff := clamp(thrust/(qbar*ac.PropDiskAreaM2), 0.0, 6.0)
		slipQFactor = 1.0 + clamp(ac.SlipstreamWingFrac, 0.0, 1.0)*tCoeff
	}
	return dCL, dCD, dCm, dAlphaStall, slipQFactor
}

// evalMultiEnginePropulsionLocked computes total propulsion force and moment
// about CG in Body FRD coordinates with zero heap allocations.
// When EngineCount > 0, each operative engine contributes thrust + r x F moment
// and each failed engine contributes windmilling/feathered drag + asymmetric yaw/roll moment.
func (s *Simulator) evalMultiEnginePropulsionLocked(
	qbar, totalThrust float64,
) (fProp, mProp math3d.Vec3) {
	pc := &s.cfg.Propulsion
	n := pc.EngineCount
	if n <= 0 {
		fProp = pc.ThrustAxisBody.Scale(totalThrust)
		mProp = pc.ThrustOffsetBody.Cross(fProp)
		return fProp, mProp
	}
	if n > MaxEngines {
		n = MaxEngines
	}

	// Sum nominal maximum thrust across all configured engines to compute throttle fraction.
	var totalCap float64
	for i := 0; i < n; i++ {
		capI := pc.Engines[i].MaxThrustSLN
		if capI <= 0 {
			capI = pc.MaxThrustSLN / float64(n)
		}
		totalCap += capI
	}
	throttleFrac := 0.0
	if totalCap > 1e-6 && totalThrust > 0 {
		throttleFrac = clamp(totalThrust/totalCap, 0.0, pc.BoostMultiplier)
	}

	for i := 0; i < n; i++ {
		eng := &pc.Engines[i]
		rBody := sanitizeVec3(eng.PositionBody)
		if eng.Failed {
			// Failed engine produces zero thrust and windmilling/feathered drag along -X_body.
			diskA := eng.DiskAreaM2
			if !isFinite(diskA) || diskA <= 0 {
				diskA = 0.25
			}
			cdInop := eng.WindmillCD
			if eng.Feathered {
				cdInop = eng.FeatheredCD
				if !isFinite(cdInop) || cdInop <= 0 {
					cdInop = 0.12
				}
			} else if !isFinite(cdInop) || cdInop <= 0 {
				cdInop = 0.75
			}
			dragN := math.Max(0, qbar*diskA*cdInop)
			fDrag := math3d.Vec3{X: -dragN, Y: 0, Z: 0}
			fProp = fProp.Add(fDrag)
			mProp = mProp.Add(rBody.Cross(fDrag))
			continue
		}

		capI := eng.MaxThrustSLN
		if capI <= 0 {
			capI = pc.MaxThrustSLN / float64(n)
		}
		scaleI := eng.ThrottleScale
		if !isFinite(scaleI) || scaleI <= 0 {
			scaleI = 1.0
		}
		tI := math.Max(0, capI*throttleFrac*scaleI)
		axis := eng.ThrustAxisBody
		if !isFiniteVec3(axis) || axis.NormSq() < 1e-9 {
			axis = pc.ThrustAxisBody
		} else {
			axis = axis.Normalized()
		}
		fI := axis.Scale(tI)
		fProp = fProp.Add(fI)
		mProp = mProp.Add(rBody.Cross(fI))
	}
	return fProp, mProp
}
