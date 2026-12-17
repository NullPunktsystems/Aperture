package sim6dof

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (s *Simulator) evalRocketBarrowmanAeroLocked(
	st *State,
	vAirBody math3d.Vec3,
	va, alpha, beta, mach, altM float64,
	atmoSt atmo.AtmoState,
	cgCAD math3d.Vec3,
	remFuelKg float64,
) (fAero, mAeroCG math3d.Vec3) {
	rc := s.cfg.RocketPad
	d := math.Max(rc.CaliberDM, 1e-3)
	aRef := 0.25 * math.Pi * d * d
	cnAlpha := rc.CNAlpha
	xcp := rc.XCPM
	cdAxial := rc.CD0

	if rc.RocketBody != nil {
		spec := *rc.RocketBody
		spec.PoweredBurn = !st.Burnout && st.ThrustN > 1.0
		res := highspeed.EvaluateBarrowmanRocket(spec, math.Max(mach, 0.05), math.Max(altM, 0))
		cnAlpha = res.CNAlphaTotal
		xcp = res.XCP
		cdAxial = res.CDTotal
	}
	if xcp <= 0 {
		xcp = cgCAD.X + 1.8*d
	}
	s.lastSM = (xcp - cgCAD.X) / d

	if va <= 0.05 {
		s.lastCL, s.lastCD, s.lastCY = 0, cdAxial, 0
		s.lastCl, s.lastCm, s.lastCn = 0, 0, 0
		return math3d.Vec3{}, math3d.Vec3{}
	}

	qbar := 0.5 * atmoSt.Rho * va * va
	qA := qbar * aRef

	// 3D axisymmetric Barrowman normal + Jorgensen crossflow force opposing transverse velocity (v, w):
	vPerp := math.Hypot(vAirBody.Y, vAirBody.Z)
	alphaTot := math.Atan2(vPerp, math.Max(math.Abs(vAirBody.X), 1e-6))
	sTot, cTot := math.Sincos(alphaTot)
	cnMag := cnAlpha*sTot*cTot + 1.2*sTot*sTot

	// Construct pure drag + orthogonal normal force so F_aero . V_air <= 0 strictly:
	// Axial force along -V_airhat + normal lift force perpendicular to V_airhat.
	vHat := vAirBody.Scale(1.0 / va)
	cdTot := math.Max(cdAxial*cTot*cTot+cnMag*sTot, 1e-4)
	clTot := cnMag*cTot - cdAxial*sTot
	fDrag := vHat.Scale(-qA * cdTot)

	var fLift math3d.Vec3
	if vPerp > 1e-7 {
		// Unit vector perpendicular to vHat lying in the (+X_b, vAirBody) plane pointing away from vPerp:
		ePerp := math3d.Vec3{
			X: vPerp / va,
			Y: -(vAirBody.X / va) * (vAirBody.Y / vPerp),
			Z: -(vAirBody.X / va) * (vAirBody.Z / vPerp),
		}
		fLift = ePerp.Scale(qA * clTot)
	}
	fAero = fDrag.Add(fLift)

	// Weathercock restoring moment about instantaneous CG: r_{CP/CG,body} x F_aero.
	// In CAD (+X aft), r_{CP/CG,body} = [-(X_CP - X_CG), 0, 0].
	rCPBody := coord.CADToBodyPoint(math3d.Vec3{X: xcp, Y: cgCAD.Y, Z: cgCAD.Z}, cgCAD)
	mWeathercock := rCPBody.Cross(fAero)

	// Fin aerodynamic rate damping (pitch, yaw, roll).
	inv2V := 0.5 / va
	lChar := math.Max(math.Abs(xcp-cgCAD.X), d)
	mDamp := math3d.Vec3{
		X: -qA * d * 0.35 * (st.OmegaBody.X * d * inv2V),
		Y: -qA * lChar * (2.0 * cnAlpha) * (st.OmegaBody.Y * lChar * inv2V),
		Z: -qA * lChar * (2.0 * cnAlpha) * (st.OmegaBody.Z * lChar * inv2V),
	}
	mAeroCG = mWeathercock.Add(mDamp)

	_ = alpha
	_ = beta
	_ = remFuelKg
	s.lastCL = clTot
	s.lastCD = cdTot
	s.lastCY = fAero.Y / math.Max(qA, 1e-6)
	s.lastCl = mAeroCG.X / math.Max(qA*d, 1e-6)
	s.lastCm = mAeroCG.Y / math.Max(qA*d, 1e-6)
	s.lastCn = mAeroCG.Z / math.Max(qA*d, 1e-6)
	return fAero, mAeroCG
}

func (s *Simulator) stepRocketPadRailLocked(cmd ControlCommand, h float64) {
	rc := s.cfg.RocketPad
	elRad := rc.ElevationDeg * math.Pi / 180.0
	azRad := rc.AzimuthDeg * math.Pi / 180.0
	qRail := EulerToQuatFRD(0, elRad, azRad)
	uRailNED := qRail.RotateVec(math3d.Vec3{X: 1, Y: 0, Z: 0})

	altM := s.state.AltM()
	atmoSt := s.cfg.Atmo.Sample(math.Max(altM, 0))
	vRail := math.Max(0, s.state.VelBody.X)
	mach := vRail / math.Max(atmoSt.SpeedOfSound, 1.0)

	remFuel := s.state.FuelMassKg
	if s.cfg.FixedMass {
		remFuel = s.cfg.Mass.FuelMassKg
	}
	massKg := math.Max(0.05, s.cfg.Mass.DryMassKg+remFuel)

	tCmd := s.commandedThrustLocked(&s.state, cmd, atmoSt, mach)
	s.lastCmdT = tCmd
	tau := math.Max(s.cfg.Propulsion.TauSpoolS, 0.004)
	alphaLag := 1.0 - math.Exp(-h/tau)
	s.state.ThrustN = math.Max(0, s.state.ThrustN+alphaLag*(tCmd-s.state.ThrustN))

	if !s.cfg.FixedMass && s.state.ThrustN > 0 {
		if s.cfg.Propulsion.TSFCKgPerNs > 0 && s.state.FuelMassKg > 0 {
			s.state.FuelMassKg = math.Max(0, s.state.FuelMassKg-s.cfg.Propulsion.TSFCKgPerNs*s.state.ThrustN*h)
		} else if len(s.cfg.Propulsion.ThrustCurve) >= 2 && s.cfg.Mass.FuelMassKg > 0 {
			totImpulse := thrustCurveTotalImpulse(s.cfg.Propulsion.ThrustCurve)
			if totImpulse > 1e-3 {
				dm := (s.state.ThrustN * h / totImpulse) * s.cfg.Mass.FuelMassKg
				s.state.FuelMassKg = math.Max(0, s.state.FuelMassKg-dm)
			}
		}
		if s.cfg.Mass.FuelMassKg > 0 && s.state.FuelMassKg <= 0 {
			s.state.ThrustN = 0
		}
	}

	d := math.Max(rc.CaliberDM, 1e-3)
	aRef := 0.25 * math.Pi * d * d
	cd0 := rc.CD0
	if rc.RocketBody != nil {
		spec := *rc.RocketBody
		spec.PoweredBurn = s.state.ThrustN > 1.0
		res := highspeed.EvaluateBarrowmanRocket(spec, math.Max(mach, 0.05), math.Max(altM, 0))
		cd0 = res.CDTotal
		s.lastSM = (res.XCP - s.cfg.Mass.CurrentCGCAD(s.state.FuelMassKg).X) / d
	} else {
		xcp := rc.XCPM
		cgX := s.cfg.Mass.CurrentCGCAD(s.state.FuelMassKg).X
		if xcp <= 0 {
			xcp = cgX + 1.8*d
		}
		s.lastSM = (xcp - cgX) / d
	}

	dragN := 0.5 * atmoSt.Rho * vRail * vRail * aRef * cd0
	gravAxialN := -massKg * G0 * math.Sin(elRad)
	fAxial := s.state.ThrustN - dragN + gravAxialN

	// Pad base plate supports rocket weight until thrust exceeds gravity along the rail.
	if s.state.RailDistM <= 1e-6 && vRail <= 1e-6 && fAxial <= 0 {
		vRail = 0
		fAxial = 0
		s.lastNx = math.Sin(elRad)
		s.lastNz = math.Cos(elRad)
	} else {
		acc := fAxial / massKg
		vNext := math.Max(0, vRail+acc*h)
		s.state.RailDistM += 0.5 * (vRail + vNext) * h
		vRail = vNext
		s.lastNx = (s.state.ThrustN - dragN) / (massKg * G0)
		s.lastNz = 0
	}

	padOrigin := math3d.Vec3{X: 0, Y: 0, Z: -rc.PadAltM}
	s.state.PosNED = padOrigin.Add(uRailNED.Scale(s.state.RailDistM))
	s.state.VelBody = math3d.Vec3{X: vRail, Y: 0, Z: 0}
	s.state.OmegaBody = math3d.Vec3{} // Rail holds angular rates strictly zero!
	s.state.Quat = qRail
	s.state.OnGround = s.state.RailDistM <= 1e-4
	s.state.TimeS += h

	if s.state.RailDistM >= rc.RailLengthM && vRail >= rc.MinExitSpeedMS {
		s.state.OnPadRail = false
		s.state.OnGround = false
		s.state.RailCleared = true
		s.state.RailExitSpeedMS = vRail
		s.state.RailExitTimeS = s.state.TimeS
	}
}

func (s *Simulator) stepRunwayGroundRollLocked(cmd ControlCommand, h float64) {
	st := &s.state
	roll, pitch, yaw := QuatToEulerFRD(st.Quat)
	vNED := st.Quat.RotateVec(st.VelBody)
	speedH := math.Hypot(vNED.X, vNED.Y)
	pitchCmd, _, yawCmd := cmd.EffectiveAxes()

	if pitchCmd > 0.05 && speedH > 35.0 {
		pitch = clamp(pitch+pitchCmd*0.42*h, 0.0, 14.0*math.Pi/180.0)
	} else if pitch > 0 {
		pitch = math.Max(0, pitch-2.5*h)
	} else {
		pitch = 0
	}
	roll = approachZero(roll, 6.0*h)
	if math.Abs(yawCmd) > 0.01 && speedH > 1.5 {
		yaw += yawCmd * 0.45 * h
	}
	st.Quat = EulerToQuatFRD(roll, pitch, yaw)

	atmoSt := s.cfg.Atmo.Sample(0)
	mach := speedH / math.Max(atmoSt.SpeedOfSound, 1.0)
	tCmd := s.commandedThrustLocked(st, cmd, atmoSt, mach)
	s.lastCmdT = tCmd
	tau := math.Max(s.cfg.Propulsion.TauSpoolS, 0.004)
	st.ThrustN = math.Max(0, st.ThrustN+(1.0-math.Exp(-h/tau))*(tCmd-st.ThrustN))

	if !s.cfg.FixedMass && st.ThrustN > 0 && s.cfg.Propulsion.TSFCKgPerNs > 0 {
		st.FuelMassKg = math.Max(0, st.FuelMassKg-s.cfg.Propulsion.TSFCKgPerNs*st.ThrustN*h)
	}

	remFuel := st.FuelMassKg
	if s.cfg.FixedMass {
		remFuel = s.cfg.Mass.FuelMassKg
	}
	massKg := math.Max(0.05, s.cfg.Mass.DryMassKg+remFuel)
	weightN := massKg * G0

	var liftN, dragN float64
	if s.cfg.AeroDB != nil && speedH > 0.5 {
		slots := s.mapControlsToSlotsLocked(cmd)
		_ = s.cfg.AeroDB.Lookup(&db.AeroQuery{
			Mach:      mach,
			Alpha:     pitch,
			Re:        atmoSt.Rho * speedH * s.cfg.AeroDB.Ref.CRef / math.Max(atmoSt.Mu, 1e-9),
			Controls:  slots,
			HeightAGL: 0.2,
		}, &s.aeroC)
		cl := s.aeroC.CL
		cd := math.Max(s.aeroC.CD, 1e-4)
		if len(s.cfg.AeroDB.Controls.CLDelta[model.SlotFlap]) == 0 && cmd.Flaps > 0 {
			cl += 0.50 * cmd.Flaps
			cd += 0.035 * cmd.Flaps
		}
		if len(s.cfg.AeroDB.Controls.CDDelta[model.SlotSpeedbrake]) == 0 && cmd.Airbrake > 0 {
			cd += 0.095 * cmd.Airbrake
		}
		qS := 0.5 * atmoSt.Rho * speedH * speedH * s.cfg.AeroDB.Ref.SRef
		liftN = qS * cl
		dragN = qS * cd
		s.lastCL, s.lastCD = cl, cd
	}

	normalN := math.Max(0, weightN-liftN)
	muRoll := 0.018 + 0.08*cmd.Airbrake
	ax := (st.ThrustN*math.Cos(pitch) - dragN - muRoll*normalN) / massKg
	nextSpeed := math.Max(0, speedH+ax*h)

	if liftN > weightN*1.02 && pitch > 0.035 {
		vyUp := ((liftN - weightN) / massKg) * h
		vNED = math3d.Vec3{
			X: nextSpeed * math.Cos(yaw),
			Y: nextSpeed * math.Sin(yaw),
			Z: -math.Max(vyUp, nextSpeed*math.Sin(pitch)*0.35),
		}
		st.PosNED.X += vNED.X * h
		st.PosNED.Y += vNED.Y * h
		st.PosNED.Z = -math.Max(0.12, -vNED.Z*h)
		st.VelBody = st.Quat.InverseRotateVec(vNED)
		st.OmegaBody = math3d.Vec3{Y: pitchCmd * 0.15}
		st.OnGround = false
		st.TimeS += h
		s.lastNz = liftN / weightN
		return
	}

	vNED = math3d.Vec3{X: nextSpeed * math.Cos(yaw), Y: nextSpeed * math.Sin(yaw), Z: 0}
	st.PosNED.X += vNED.X * h
	st.PosNED.Y += vNED.Y * h
	st.PosNED.Z = 0
	st.VelBody = st.Quat.InverseRotateVec(vNED)
	st.OmegaBody = math3d.Vec3{}
	st.OnGround = true
	st.TimeS += h
	s.lastNz = 1.0
	s.lastNx = ax / G0
	s.lastNy = 0
}

func (s *Simulator) postSubstepEventsLocked(cmd ControlCommand, prevVUp, h float64) {
	st := &s.state
	altM := st.AltM()
	if altM > st.MaxAltM {
		st.MaxAltM = altM
	}
	if st.ThrustN > 1e-2 || s.lastCmdT > 1e-2 {
		st.HadIgnition = true
	}

	// Rocket motor burnout & apogee detection.
	if st.HadIgnition && !st.Burnout {
		curveDone := false
		if nc := len(s.cfg.Propulsion.ThrustCurve); nc > 0 {
			lastT := s.cfg.Propulsion.ThrustCurve[nc-1].TimeS
			curveDone = st.TimeS >= lastT && s.lastCmdT <= 1e-3
		}
		fuelDone := !s.cfg.FixedMass && s.cfg.Mass.FuelMassKg > 0 && st.FuelMassKg <= 1e-6
		if (curveDone || fuelDone) && st.ThrustN <= 0.02*math.Max(s.peakConfiguredThrustLocked(), 1.0) {
			st.Burnout = true
			st.BurnoutTimeS = st.TimeS
			st.ThrustN = 0
			if !s.cfg.FixedMass && curveDone {
				st.FuelMassKg = 0
			}
		}
	}
	curVUp := -st.Quat.RotateVec(st.VelBody).Z
	if s.cfg.Mode == ModeRocketPad && !st.OnPadRail && !st.ApogeeReached &&
		altM > s.cfg.RocketPad.PadAltM+0.5 && prevVUp > 0 && curVUp <= 0 {
		st.ApogeeReached = true
		st.ApogeeAltM = st.MaxAltM
		st.ApogeeTimeS = st.TimeS
	}

	// Ground contact clamp when GroundContact is enabled.
	if s.cfg.GroundContact && !st.OnPadRail && altM <= 0.0 {
		st.PosNED.Z = 0.0
		vNED := st.Quat.RotateVec(st.VelBody)
		if vNED.Z > 0 {
			vNED.Z = 0
		}
		if s.cfg.Mode == ModeAircraft {
			roll, pitch, yaw := QuatToEulerFRD(st.Quat)
			roll = approachZero(roll, 6.0*h)
			if pitch < 0 {
				pitch = 0
			}
			st.Quat = EulerToQuatFRD(roll, pitch, yaw)
			st.VelBody = st.Quat.InverseRotateVec(vNED)
			st.OmegaBody = math3d.Vec3{}
			st.OnGround = true
		} else {
			st.VelBody = math3d.Vec3{}
			st.OmegaBody = math3d.Vec3{}
			st.OnGround = true
		}
	}
	_ = cmd
}

func (s *Simulator) commandedThrustLocked(st *State, cmd ControlCommand, atmoSt atmo.AtmoState, mach float64) float64 {
	pla := cmd.Throttle
	if s.cfg.Mode == ModeRocketPad && (cmd.LaunchTrigger || st.HadIgnition) && pla < 1.0 && len(s.cfg.Propulsion.ThrustCurve) > 0 {
		pla = 1.0
	}
	return s.commandedThrustAtPLALocked(pla, atmoSt, mach, st.FuelMassKg, st.BatteryWh, st.TimeS)
}

func (s *Simulator) commandedThrustAtPLALocked(pla float64, atmoSt atmo.AtmoState, mach, remFuelKg, remBattWh, timeS float64) float64 {
	p := s.cfg.Propulsion
	if p.Flameout {
		return 0
	}
	if !s.cfg.FixedMass {
		if s.cfg.Mass.FuelMassKg > 0 && remFuelKg <= 1e-7 {
			return 0
		}
		if s.cfg.Mass.BatteryWh > 0 && p.ElecWattsPerN > 0 && remBattWh <= 1e-7 {
			return 0
		}
	}
	avail := clamp(p.AvailScale, 0, 1)
	if len(p.ThrustCurve) > 0 {
		if pla <= 0.001 {
			return 0
		}
		return evalThrustCurve(p.ThrustCurve, timeS) * avail
	}
	if p.MaxThrustSLN <= 0 || pla <= 0 {
		return 0
	}
	pla = clamp(pla, 0, 1.15)
	frac := pla
	if pla > 1.0 {
		ab := (pla - 1.0) / 0.15
		frac = 1.0 + ab*(p.BoostMultiplier-1.0)
	}
	lapse := 1.0
	if p.DensityExponent > 0 {
		sigma := clamp(atmoSt.Rho/atmo.Rho0, 0.01, 1.25)
		lapse = math.Pow(sigma, p.DensityExponent)
	}
	machBoost := 1.0 + p.MachThrustCoeff*clamp(mach, 0, 2.5)
	return p.MaxThrustSLN * frac * lapse * machBoost * avail
}

func (s *Simulator) peakConfiguredThrustLocked() float64 {
	peak := s.cfg.Propulsion.MaxThrustSLN
	for _, pt := range s.cfg.Propulsion.ThrustCurve {
		if pt.ThrustN > peak {
			peak = pt.ThrustN
		}
	}
	return peak
}

func evalThrustCurve(curve []ThrustSample, t float64) float64 {
	n := len(curve)
	if n == 0 || !isFinite(t) || t < 0 {
		return 0
	}
	if t <= curve[0].TimeS {
		if curve[0].TimeS <= 1e-6 {
			return math.Max(0, curve[0].ThrustN)
		}
		return math.Max(0, curve[0].ThrustN*(t/curve[0].TimeS))
	}
	if t >= curve[n-1].TimeS {
		return 0
	}
	for i := 0; i < n-1; i++ {
		t0, t1 := curve[i].TimeS, curve[i+1].TimeS
		if t >= t0 && t <= t1 {
			dt := t1 - t0
			if dt <= 1e-9 {
				return math.Max(0, curve[i+1].ThrustN)
			}
			u := (t - t0) / dt
			return math.Max(0, curve[i].ThrustN*(1.0-u)+curve[i+1].ThrustN*u)
		}
	}
	return 0
}

func thrustCurveTotalImpulse(curve []ThrustSample) float64 {
	var imp float64
	for i := 0; i < len(curve)-1; i++ {
		dt := curve[i+1].TimeS - curve[i].TimeS
		if dt > 0 {
			imp += 0.5 * (math.Max(0, curve[i].ThrustN) + math.Max(0, curve[i+1].ThrustN)) * dt
		}
	}
	return imp
}

func (s *Simulator) mapControlsToSlotsLocked(cmd ControlCommand) [model.NumControlSlots]float64 {
	var slots [model.NumControlSlots]float64
	pitch, roll, yaw := cmd.EffectiveAxes()
	adb := s.cfg.AeroDB

	// Match pilot convention (+pitch = nose-up +Cm, +roll = right wing down +Cl, +yaw = nose right +Cn)
	// against the AeroDB's derivative signs.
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
		de := ePitchSign * pitch * s.cfg.MaxElevatorRad
		da := eRollSign * roll * s.cfg.MaxAileronRad
		slots[model.SlotLeftElevon] = clamp(de+da, -s.cfg.MaxElevatorRad, s.cfg.MaxElevatorRad)
		slots[model.SlotRightElevon] = clamp(de-da, -s.cfg.MaxElevatorRad, s.cfg.MaxElevatorRad)
	} else {
		slots[model.SlotElevator] = elevSign * pitch * s.cfg.MaxElevatorRad
		slots[model.SlotAileron] = ailSign * roll * s.cfg.MaxAileronRad
	}
	slots[model.SlotRudder] = rudSign * yaw * s.cfg.MaxRudderRad
	slots[model.SlotFlap] = cmd.Flaps * s.cfg.MaxFlapRad
	slots[model.SlotSpeedbrake] = cmd.Airbrake * s.cfg.MaxSpeedbrakeRad
	slots[model.SlotGear] = cmd.Gear
	return slots
}

func (s *Simulator) sanitizeStateLocked(st State) State {
	if !isFinite(st.TimeS) || st.TimeS < 0 {
		st.TimeS = 0
	}
	if !isFiniteVec3(st.PosNED) {
		prevAlt := math.Max(0, s.snap.AltM)
		st.PosNED = math3d.Vec3{Z: -prevAlt}
	}
	if !isFiniteVec3(st.VelBody) {
		fallbackV := 60.0
		if s.cfg.Mode == ModeRocketPad {
			fallbackV = 0
		} else if isFinite(s.snap.TAS) && s.snap.TAS > 1.0 {
			fallbackV = s.snap.TAS
		}
		st.VelBody = math3d.Vec3{X: fallbackV}
	}
	if !isFiniteVec3(st.OmegaBody) {
		st.OmegaBody = math3d.Vec3{}
	}
	// Guard extreme non-physical angular velocity blowups while allowing vigorous spins.
	st.OmegaBody.X = clamp(st.OmegaBody.X, -25.0, 25.0)
	st.OmegaBody.Y = clamp(st.OmegaBody.Y, -25.0, 25.0)
	st.OmegaBody.Z = clamp(st.OmegaBody.Z, -25.0, 25.0)
	st.Quat = sanitizeQuat(st.Quat)
	if !isFinite(st.ThrustN) || st.ThrustN < 0 {
		st.ThrustN = 0
	}
	if !isFinite(st.FuelMassKg) || st.FuelMassKg < 0 {
		st.FuelMassKg = 0
	}
	if !isFinite(st.BatteryWh) || st.BatteryWh < 0 {
		st.BatteryWh = 0
	}
	if !isFinite(st.MaxAltM) {
		st.MaxAltM = st.AltM()
	}
	return st
}

func (s *Simulator) updateSnapshotLocked() {
	st := &s.state
	q := sanitizeQuat(st.Quat)
	altM := st.AltM()
	atmoSt := s.cfg.Atmo.Sample(math.Max(altM, -500.0))
	vNED := q.RotateVec(st.VelBody)
	vAirBody := st.VelBody.Sub(q.InverseRotateVec(s.cfg.WindNED))
	tas, alpha, beta := coord.AeroAngles(vAirBody)
	if s.cfg.Mode == ModeAircraft && st.OnGround && tas > 0.1 {
		_, pitch, _ := QuatToEulerFRD(q)
		alpha = pitch
		beta = 0
	}
	mach := 0.0
	if atmoSt.SpeedOfSound > 1.0 {
		mach = tas / atmoSt.SpeedOfSound
	}
	cas := tas * math.Sqrt(math.Max(atmoSt.Rho, 0)/atmo.Rho0)
	qbar := 0.5 * atmoSt.Rho * tas * tas
	roll, pitch, yaw := QuatToEulerFRD(q)

	remFuel := st.FuelMassKg
	if s.cfg.FixedMass {
		remFuel = s.cfg.Mass.FuelMassKg
	}
	massKg := math.Max(0.05, s.cfg.Mass.DryMassKg+remFuel)
	cgCAD := s.cfg.Mass.CurrentCGCAD(remFuel)
	iBody, _ := s.cfg.Mass.InertiaMatrices(massKg)

	vGroundSq := st.VelBody.NormSq()
	eRot := 0.5 * st.OmegaBody.Dot(iBody.MulVec(st.OmegaBody))
	eTot := massKg*G0*altM + 0.5*massKg*vGroundSq + eRot
	eSpec := altM + 0.5*vGroundSq/G0

	stallWarn := !st.OnGround && !st.OnPadRail && s.cfg.Mode == ModeAircraft && math.Abs(alpha) >= s.cfg.Stall.AlphaWarnRad
	stalled := !st.OnGround && !st.OnPadRail && s.cfg.Mode == ModeAircraft && math.Abs(alpha) >= s.cfg.Stall.AlphaStallRad
	departed := stalled && s.lastDep

	var flags uint32
	if stallWarn {
		flags |= FlagStallWarning
	}
	if stalled {
		flags |= FlagStalled
	}
	if departed {
		flags |= FlagDeparted
	}
	if st.OnGround {
		flags |= FlagOnGround
	}
	if st.OnPadRail {
		flags |= FlagOnPadRail
	}
	if st.RailCleared {
		flags |= FlagRailCleared
	}
	if st.Burnout {
		flags |= FlagMotorBurnout
	}
	if st.ApogeeReached {
		flags |= FlagApogee
	}

	nz := s.lastNz
	if !isFinite(nz) {
		nz = 1.0
	}

	s.snap = TelemetrySnapshot{
		TimeS:           st.TimeS,
		Mode:            s.cfg.Mode,
		PosNED:          st.PosNED,
		AltM:            altM,
		VelBody:         st.VelBody,
		VelNED:          vNED,
		OmegaBody:       st.OmegaBody,
		Quat:            q,
		RollRad:         roll,
		PitchRad:        pitch,
		YawRad:          yaw,
		TAS:             tas,
		CAS:             cas,
		Mach:            mach,
		AlphaRad:        alpha,
		BetaRad:         beta,
		DynPressPa:      qbar,
		Nx:              s.lastNx,
		Ny:              s.lastNy,
		Nz:              nz,
		CL:              s.lastCL,
		CD:              s.lastCD,
		CY:              s.lastCY,
		Cl:              s.lastCl,
		Cm:              s.lastCm,
		Cn:              s.lastCn,
		ThrustN:         st.ThrustN,
		ThrustCmdN:      s.lastCmdT,
		MassKg:          massKg,
		FuelMassKg:      st.FuelMassKg,
		BatteryWh:       st.BatteryWh,
		CGCAD:           cgCAD,
		TotalEnergyJ:    eTot,
		SpecificEnergyM: eSpec,
		StallWarning:    stallWarn,
		Stalled:         stalled,
		Departed:        departed,
		OnGround:        st.OnGround,
		OnPadRail:       st.OnPadRail,
		RailDistM:       st.RailDistM,
		RailCleared:     st.RailCleared,
		RailExitSpeedMS: st.RailExitSpeedMS,
		Burnout:         st.Burnout,
		ApogeeReached:   st.ApogeeReached,
		ApogeeAltM:      st.ApogeeAltM,
		StaticMarginCal: s.lastSM,
		Flags:           flags,
	}
}
