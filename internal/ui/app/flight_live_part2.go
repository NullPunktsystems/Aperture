package app

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

// StepLiveFlight advances the interactive 60 Hz 6-DOF flight simulation by dt seconds,
// merges keyboard, Mouse-Yoke, and USB Gamepad inputs, couples VehiclePlant subsystems,
// updates articulated 3D surfaces, computes the chase camera, and pushes telemetry to TelemetryRing.
func (c *Controller) StepLiveFlight(dt float64) {
	if math.IsNaN(dt) || math.IsInf(dt, 0) || dt <= 0 {
		dt = sim6dof.NominalDt
	}
	if dt > 0.05 {
		dt = 0.05
	}

	c.mu.Lock()
	if !c.LiveFlyActive {
		c.mu.Unlock()
		return
	}
	if !c.LiveFly.Initialized || c.LiveFly.Sim == nil {
		rocket := c.LiveFly.RocketPadMode
		c.mu.Unlock()
		if rocket {
			c.ResetLiveFlightRocketPad()
		} else {
			c.ResetLiveFlightAirborne()
		}
		c.mu.Lock()
	}

	in := &c.LiveFly.Input
	inputSrcName := "keyboard"

	// 1. Sample attached Gamepad or Mouse-Yoke when active; keyboard holds override cleanly.
	var extCmd sim6dof.ControlCommand
	hasExtAxes := false
	if c.LiveFly.Gamepad != nil {
		extCmd = c.LiveFly.Gamepad.Sample(dt)
		hasExtAxes = true
		inputSrcName = c.LiveFly.Gamepad.Name()
	} else if c.LiveFly.MouseYokeEnabled && c.LiveFly.MouseYoke != nil {
		c.LiveFly.MouseYoke.SetAux(in.Throttle, in.Yaw, in.Flaps, in.Airbrake, in.Gear, c.LiveFly.RocketPadMode)
		extCmd = c.LiveFly.MouseYoke.Sample(dt)
		hasExtAxes = true
		inputSrcName = c.LiveFly.MouseYoke.Name()
	}

	targetPitch := 0.0
	if in.KeyPitchUp {
		targetPitch += 1.0
	}
	if in.KeyPitchDown {
		targetPitch -= 1.0
	}
	targetRoll := 0.0
	if in.KeyRollRight {
		targetRoll += 1.0
	}
	if in.KeyRollLeft {
		targetRoll -= 1.0
	}
	targetYaw := 0.0
	if in.KeyYawRight {
		targetYaw += 1.0
	}
	if in.KeyYawLeft {
		targetYaw -= 1.0
	}

	if in.KeyPitchUp || in.KeyPitchDown {
		in.Pitch = approachF64(in.Pitch, targetPitch, 5.5*dt)
	} else if hasExtAxes {
		in.Pitch = extCmd.Pitch
	} else {
		in.Pitch = approachF64(in.Pitch, 0, 4.5*dt)
	}

	if in.KeyRollLeft || in.KeyRollRight {
		in.Roll = approachF64(in.Roll, targetRoll, 6.5*dt)
	} else if hasExtAxes {
		in.Roll = extCmd.Roll
	} else {
		in.Roll = approachF64(in.Roll, 0, 5.5*dt)
	}

	if in.KeyYawLeft || in.KeyYawRight {
		in.Yaw = approachF64(in.Yaw, targetYaw, 5.0*dt)
	} else if c.LiveFly.Gamepad != nil {
		in.Yaw = extCmd.Yaw
	} else {
		in.Yaw = approachF64(in.Yaw, 0, 5.0*dt)
	}

	if in.KeyThrUp {
		in.Throttle = clampF64App(in.Throttle+0.48*dt, 0.0, 1.15)
	} else if in.KeyThrDown {
		in.Throttle = clampF64App(in.Throttle-0.48*dt, 0.0, 1.15)
	} else if c.LiveFly.Gamepad != nil {
		in.Throttle = extCmd.Throttle
		in.Flaps = extCmd.Flaps
		in.Airbrake = extCmd.Airbrake
		in.Gear = extCmd.Gear
	}

	// Sync switch states (SW1 Airbrake, SW2 Gear) into live flight inputs only when slewed.
	if c.ControlMixer != nil {
		for _, sw := range c.ControlMixer.Switches {
			switch sw.ID {
			case kinematics.ChannelSW1:
				if math.Abs(sw.CurrentVal-c.LiveFly.lastSW1Val) > 1e-6 {
					in.Airbrake = sw.CurrentVal
					c.LiveFly.lastSW1Val = sw.CurrentVal
				}
			case kinematics.ChannelSW2:
				if math.Abs(sw.CurrentVal-c.LiveFly.lastSW2Val) > 1e-6 {
					in.Gear = sw.CurrentVal
					c.LiveFly.lastSW2Val = sw.CurrentVal
				}
			}
		}
	}

	// 2. Step coupled VehiclePlant subsystems (avionics FBW computer, hydraulic pressure, engines).
	fbwOnline := true
	hydOK := true
	if !c.LiveFly.RocketPadMode {
		plant := c.ensureVehiclePlantLocked()
		hilOv := c.buildPlantHILOverrideLocked()
		if hilOv == nil {
			thrPlant := clamp01F64(in.Throttle)
			_ = plant.Deck.SetAnalog("throttle_l", thrPlant)
			_ = plant.Deck.SetAnalog("throttle_r", thrPlant)
			_ = plant.Deck.SetAxis2D("stick", clampF64App(in.Roll, -1, 1), clampF64App(in.Pitch, -1, 1))
			_ = plant.Deck.SetAnalog("rudder", clampF64App(in.Yaw, -1, 1))
			flapDet := 0
			if in.Flaps >= 0.75 {
				flapDet = 2
			} else if in.Flaps >= 0.25 {
				flapDet = 1
			}
			_ = plant.Deck.SetDetent("flaps", flapDet)
		}
		c.applyAuxSwitchesToPlantLocked(plant)
		plantSnap, plantErr := plant.Step(dt, c.buildPlantAmbientEnvLocked(), hilOv)
		if plantErr == nil && plantSnap != nil {
			c.postStepAuxSwitchesLocked(plant)
			c.vehiclePlantSnap = plantSnap
			fbwOnline = plantSnap.ComputerOnline
			if plantSnap.Fluid != nil {
				hydBar := plantSnap.Fluid.NodePressuresBar["hyd_manifold"]
				hydOK = hydBar >= 100.0
			}
			if !c.LiveFly.hasBaseFluid {
				c.LiveFly.baseFluidMassKg = plantSnap.FluidMassKg
				c.LiveFly.baseFluidCG = plantSnap.FluidCG_M
				c.LiveFly.hasBaseFluid = true
			}
			runningCount := 0
			totalEngines := 0
			for _, eng := range plant.Engines {
				if eng != nil {
					totalEngines++
					if eng.Running {
						runningCount++
					}
				}
			}
			avail := 1.0
			flameout := false
			if totalEngines > 0 {
				avail = float64(runningCount) / float64(totalEngines)
				flameout = runningCount == 0
			}
			c.LiveFly.Sim.SetPropulsionAvailability(avail, flameout)

			// Couple plant fluid CG migration relative to spawn CG.
			totalM := math.Max(1.0, c.LiveFly.dryMassKg+c.LiveFly.fuelKg)
			cgShiftFrac := clamp01F64(c.LiveFly.fuelKg / totalM)
			cgNow := math3d.Vec3{
				X: c.LiveFly.baseCGCAD.X + cgShiftFrac*(plantSnap.FluidCG_M[0]-c.LiveFly.baseFluidCG[0]),
				Y: c.LiveFly.baseCGCAD.Y + cgShiftFrac*(plantSnap.FluidCG_M[1]-c.LiveFly.baseFluidCG[1]),
				Z: c.LiveFly.baseCGCAD.Z + cgShiftFrac*(plantSnap.FluidCG_M[2]-c.LiveFly.baseFluidCG[2]),
			}
			c.LiveFly.Sim.SetMassAndCGOverride(c.LiveFly.dryMassKg, c.LiveFly.fuelKg, cgNow)

			if plantSnap.Kinematics != nil {
				for _, js := range plantSnap.Kinematics.Joints {
					switch js.ID {
					case "fan_rotor_l":
						c.RotorSpinDeg = js.SpinPhaseDeg
					case "canopy":
						c.CanopyDeg = js.AngleDeg
					case "tvc_nozzle_l":
						c.TVCPitchDeg = js.AngleDeg
					}
				}
			}
		}
	}

	// 3. Detect external mutations to c.LiveFly.State (e.g. test fault/NaN injection) and push into Sim.
	if c.externalStateMutatedLocked() {
		simSt := c.LiveFly.Sim.StateSnapshot()
		simSt.TimeS = c.LiveFly.State.TimeS
		simSt.PosNED = math3d.Vec3{X: c.LiveFly.State.LatRad, Y: c.LiveFly.State.LonRad, Z: -c.LiveFly.State.AltM}
		simSt.VelBody = c.LiveFly.State.VelBody
		simSt.OmegaBody = c.LiveFly.State.OmegaBody
		simSt.Quat = c.LiveFly.State.Quat
		c.LiveFly.Sim.ResetState(simSt)
	}

	// 4. Build ControlCommand honoring FBW & hydraulic health.
	cmd := sim6dof.ControlCommand{
		Pitch:         in.Pitch,
		Roll:          in.Roll,
		Yaw:           in.Yaw,
		Throttle:      in.Throttle,
		Flaps:         in.Flaps,
		Airbrake:      in.Airbrake,
		Gear:          in.Gear,
		LaunchTrigger: c.LiveFly.RocketPadMode && in.Throttle > 0.01,
	}
	if !fbwOnline {
		cmd.Pitch = 0
		cmd.Roll = 0
		cmd.Yaw = 0
	}
	if !hydOK {
		cmd.Flaps = 0
	}

	// 5. Advance 60 Hz sub-stepped RK4 6-DOF kernel.
	snap := c.LiveFly.Sim.StepFixed(cmd, dt)
	c.LiveFly.fuelKg = snap.FuelMassKg
	c.syncSimToControllerLocked(dt)
	c.LiveFly.Telemetry.InputSourceName = inputSrcName

	// 6. Push live telemetry frame into SPSC TelemetryRing so PFD / Telemetry Strip stay live.
	f := TelemetryFrame{
		TimeSec: snap.TimeS,
		Quat:    [4]float64{snap.Quat.W, snap.Quat.X, snap.Quat.Y, snap.Quat.Z},
		PosLLA:  [3]float64{snap.PosNED.X, snap.PosNED.Y, snap.AltM},
		VelNED:  [3]float64{snap.VelNED.X, snap.VelNED.Y, snap.VelNED.Z},
		Vtas:    snap.TAS,
		Vcas:    snap.CAS,
		Mach:    snap.Mach,
		Alpha:   snap.AlphaRad,
		Beta:    snap.BetaRad,
		Nz:      snap.Nz,
		Ny:      snap.Ny,
		P:       snap.OmegaBody.X,
		Q:       snap.OmegaBody.Y,
		R:       snap.OmegaBody.Z,
		Thrust:  snap.ThrustN,
		Mass:    snap.MassKg,
		CG:      [3]float64{snap.CGCAD.X, snap.CGCAD.Y, snap.CGCAD.Z},
		Flags:   snap.Flags,
	}
	c.LatestTelem = f
	if c.Ring != nil {
		c.Ring.Push(f)
	}

	c.Camera = c.chaseCameraLocked(c.Camera)
	axes := c.liveFlyAxes()
	c.mu.Unlock()

	// Sync mixer deflections to 3D articulated surfaces; trigger scene rebuild only when
	// any deflection changed by > 0.20 deg so 60 Hz flight stays smooth.
	defl := c.SyncMixerToRig(axes, dt, false)
	needRebuild := false
	c.mu.Lock()
	if c.LiveFly.lastBuiltDefl == nil || len(c.LiveFly.lastBuiltDefl) != len(defl) {
		needRebuild = true
	} else {
		for k, v := range defl {
			if math.Abs(v-c.LiveFly.lastBuiltDefl[k]) > 0.20 {
				needRebuild = true
				break
			}
		}
	}
	if needRebuild {
		cp := make(map[string]float64, len(defl))
		for k, v := range defl {
			cp[k] = v
		}
		c.LiveFly.lastBuiltDefl = cp
	}
	c.mu.Unlock()
	if needRebuild {
		c.RebuildScene()
	}
	c.MarkDirty(DirtyCamera | DirtyTelemetry | DirtyLayout | DirtySceneGeom)
}

func (c *Controller) externalStateMutatedLocked() bool {
	a := c.LiveFly.State
	b := c.LiveFly.lastSyncedState
	diff := func(x, y float64) bool {
		if math.IsNaN(x) != math.IsNaN(y) || math.IsInf(x, 0) != math.IsInf(y, 0) {
			return true
		}
		if math.IsNaN(x) {
			return true
		}
		return math.Abs(x-y) > 1e-12
	}
	return diff(a.AltM, b.AltM) || diff(a.LatRad, b.LatRad) || diff(a.LonRad, b.LonRad) ||
		diff(a.VelBody.X, b.VelBody.X) || diff(a.VelBody.Y, b.VelBody.Y) || diff(a.VelBody.Z, b.VelBody.Z) ||
		diff(a.OmegaBody.X, b.OmegaBody.X) || diff(a.OmegaBody.Y, b.OmegaBody.Y) || diff(a.OmegaBody.Z, b.OmegaBody.Z) ||
		diff(a.Quat.W, b.Quat.W) || diff(a.Quat.X, b.Quat.X) || diff(a.Quat.Y, b.Quat.Y) || diff(a.Quat.Z, b.Quat.Z)
}

func (c *Controller) syncSimToControllerLocked(dt float64) {
	if c.LiveFly.Sim == nil {
		return
	}
	snap := c.LiveFly.Sim.Snapshot()
	st := flight.State6DOF{
		TimeS:     snap.TimeS,
		LatRad:    snap.PosNED.X,
		LonRad:    snap.PosNED.Y,
		AltM:      snap.AltM,
		VelBody:   snap.VelBody,
		OmegaBody: snap.OmegaBody,
		Quat:      snap.Quat,
	}
	c.LiveFly.State = st
	c.LiveFly.lastSyncedState = st
	c.LiveFly.fuelKg = snap.FuelMassKg
	c.LiveFly.ac6.MassKg = snap.MassKg
	c.LiveFly.ac6.CGCAD = snap.CGCAD
	c.LiveFly.ac6.LastNz = snap.Nz
	c.LiveFly.ac6.LastNy = snap.Ny
	c.LiveFly.ac6.LastNx = snap.Nx
	c.LiveFly.ac6.LastAoA = snap.AlphaRad
	c.LiveFly.ac6.LastBet = snap.BetaRad
	c.LiveFly.ac6.LastM = snap.Mach
	c.LiveFly.ac6.LastTas = snap.TAS

	const rad2deg = 180.0 / math.Pi
	hdgDeg := math.Mod(snap.YawRad*rad2deg+360.0, 360.0)
	vsiMS := -snap.VelNED.Z
	fuelPct := 0.0
	if c.LiveFly.maxFuelKg > 1e-6 {
		fuelPct = 100.0 * clamp01F64(snap.FuelMassKg/c.LiveFly.maxFuelKg)
	}
	onGround := snap.OnGround || (snap.AltM <= 0.08 && !snap.OnPadRail)
	aoaDeg := snap.AlphaRad * rad2deg
	stallWarn := snap.StallWarning || (!onGround && !c.LiveFly.RocketPadMode && snap.TAS < 42.0 && snap.AltM > 5.0)

	c.LiveFly.Telemetry = LiveFlyTelemetry{
		SimTimeS:        snap.TimeS,
		AirspeedMS:      snap.TAS,
		AirspeedKts:     snap.TAS * 1.9438445,
		Mach:            snap.Mach,
		AltM:            snap.AltM,
		AltFt:           snap.AltM * 3.28084,
		VSIMS:           vsiMS,
		VSIFpm:          vsiMS * 196.8504,
		GLoad:           snap.Nz,
		AoADeg:          aoaDeg,
		BetaDeg:         snap.BetaRad * rad2deg,
		PitchDeg:        snap.PitchRad * rad2deg,
		RollDeg:         snap.RollRad * rad2deg,
		HeadingDeg:      hdgDeg,
		ThrottlePct:     c.LiveFly.Input.Throttle * 100.0,
		Afterburner:     c.LiveFly.Input.Throttle > 1.01,
		ThrustKN:        snap.ThrustN / 1000.0,
		FuelKg:          snap.FuelMassKg,
		FuelPct:         fuelPct,
		StallWarn:       stallWarn,
		OnGround:        onGround,
		PosNM:           snap.PosNED.X,
		PosEM:           snap.PosNED.Y,
		AttitudeQuat:    [4]float64{snap.Quat.W, snap.Quat.X, snap.Quat.Y, snap.Quat.Z},
		Stalled:         snap.Stalled,
		Departed:        snap.Departed,
		RocketPadMode:   snap.Mode == sim6dof.ModeRocketPad,
		OnPadRail:       snap.OnPadRail,
		RailDistM:       snap.RailDistM,
		RailCleared:     snap.RailCleared,
		RailExitSpeedMS: snap.RailExitSpeedMS,
		MotorBurnout:    snap.Burnout,
		ApogeeReached:   snap.ApogeeReached,
		ApogeeAltM:      snap.ApogeeAltM,
		StaticMarginCal: snap.StaticMarginCal,
	}
	c.LiveFly.Ground = RunwayGroundTransform{
		AltM:          snap.AltM,
		PosNM:         snap.PosNED.X,
		PosEM:         snap.PosNED.Y,
		HeadingRad:    snap.YawRad,
		PitchRad:      snap.PitchRad,
		RollRad:       snap.RollRad,
		OnGround:      onGround,
		RunwayOffsetM: math.Mod(snap.PosNED.X, 50.0),
	}

	if dt > 0 {
		blend := clamp01F64(dt * 4.5)
		targetYawLag := clampF64App(-snap.OmegaBody.Z*0.35-math.Sin(snap.RollRad)*0.18, -0.35, 0.35)
		targetPitchLag := clampF64App(-snap.AlphaRad*0.45-(snap.Nz-1.0)*0.025, -0.18, 0.25)
		c.LiveFly.chaseYawLag += (targetYawLag - c.LiveFly.chaseYawLag) * blend
		c.LiveFly.chasePitchLag += (targetPitchLag - c.LiveFly.chasePitchLag) * blend
	}
}

// ChaseCamera computes a smooth dynamic 3D chase camera behind and slightly above
// the aircraft with speed-sensitive FOV and attitude/rate lag feedback.
func (c *Controller) ChaseCamera(baseCam camera.State) camera.State {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.chaseCameraLocked(baseCam)
}

func (c *Controller) chaseCameraLocked(baseCam camera.State) camera.State {
	cam := baseCam
	cam.Proj = camera.Perspective
	if sc := c.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
		center := sc.Primary.BBox.Min.Add(sc.Primary.BBox.Max).Scale(0.5)
		cam.Target = center.Add(math3d.Vec3{
			X: 0.4,
			Y: c.LiveFly.chaseYawLag * 1.4,
			Z: 0.35 + c.LiveFly.chasePitchLag*1.1,
		})
	}
	baseDist := c.LiveFly.baseChaseDist
	if baseDist < 5.0 {
		baseDist = 20.0
	}
	t := c.LiveFly.Telemetry
	thrBoost := 1.0 + 0.14*(c.LiveFly.Input.Throttle-0.5) + 0.03*clampF64App(t.GLoad-1.0, -1.0, 5.0)
	cam.Distance = clampF64App(baseDist*thrBoost, 8.0, 65.0)
	cam.YawRad = c.LiveFly.chaseYawLag
	cam.PitchRad = clampF64App(0.22+c.LiveFly.chasePitchLag, 0.04, 0.65)
	cam.FOVDeg = clampF64App(45.0+9.0*clamp01F64((t.Mach-0.35)/1.1), 40.0, 58.0)
	return cam
}

func approachF64(cur, target, maxDelta float64) float64 {
	if cur < target {
		return math.Min(cur+maxDelta, target)
	}
	return math.Max(cur-maxDelta, target)
}

func clamp01F64(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampF64App(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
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
