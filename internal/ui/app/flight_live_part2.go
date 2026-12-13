package app

import (
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"math"
)

// StepLiveFlight advances the interactive 6-DOF flight simulation by dt seconds,
// evaluates the ControlMixer, updates articulated 3D surfaces, computes the dynamic
// chase camera, and pushes telemetry to TelemetryRing.
func (c *Controller) StepLiveFlight(dt float64) {
	if math.IsNaN(dt) || math.IsInf(dt, 0) || dt <= 0 {
		dt = 1.0 / 60.0
	}
	if dt > 0.05 {
		dt = 0.05
	}

	c.mu.Lock()
	if !c.LiveFlyActive {
		c.mu.Unlock()
		return
	}
	if !c.LiveFly.Initialized {
		c.mu.Unlock()
		c.ResetLiveFlightAirborne()
		c.mu.Lock()
	}

	in := &c.LiveFly.Input

	// Smoothly ramp stick/pedal axes from held keys (or spring back to neutral when released).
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
	} else if !hasExternalAxisOverride(in.Pitch) {
		in.Pitch = approachF64(in.Pitch, 0, 4.5*dt)
	}
	if in.KeyRollLeft || in.KeyRollRight {
		in.Roll = approachF64(in.Roll, targetRoll, 6.5*dt)
	} else if !hasExternalAxisOverride(in.Roll) {
		in.Roll = approachF64(in.Roll, 0, 5.5*dt)
	}
	if in.KeyYawLeft || in.KeyYawRight {
		in.Yaw = approachF64(in.Yaw, targetYaw, 5.0*dt)
	} else if !hasExternalAxisOverride(in.Yaw) {
		in.Yaw = approachF64(in.Yaw, 0, 5.0*dt)
	}
	if in.KeyThrUp {
		in.Throttle = clampF64App(in.Throttle+0.48*dt, 0.0, 1.15)
	}
	if in.KeyThrDown {
		in.Throttle = clampF64App(in.Throttle-0.48*dt, 0.0, 1.15)
	}

	// Sync switch states (SW1 Airbrake, SW2 Gear) into live flight inputs only when
	// the switch slewed, so direct Airbrake/Gear axis inputs are never clobbered.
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

	// Step the coupled closed-loop VehiclePlant (powernet, fluidnet, twin turbofans, kinematics)
	// in real time alongside 6-DOF flight so fuel pumps, AVIONICS_FC, and hydraulic pressure
	// directly govern thrust, mass/CG shift, and control surface authority.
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
	fbwOnline := true
	hydOK := true
	if plantErr == nil && plantSnap != nil {
		c.postStepAuxSwitchesLocked(plant)
		c.vehiclePlantSnap = plantSnap
		fbwOnline = plantSnap.ComputerOnline
		if plantSnap.Fluid != nil {
			hydBar := plantSnap.Fluid.NodePressuresBar["hyd_manifold"]
			hydOK = hydBar >= 100.0
		}
		// Couple live fluid mass burn and relative 3D CG migration into 6-DOF rigid-body
		// inertia without injecting generic plant tank coordinates as a spurious CG offset.
		if !c.LiveFly.hasBaseFluid {
			c.LiveFly.baseFluidMassKg = plantSnap.FluidMassKg
			c.LiveFly.baseFluidCG = plantSnap.FluidCG_M
			c.LiveFly.hasBaseFluid = true
		}
		baseM := c.LiveFly.baseMassKg
		if baseM < 1.0 {
			baseM = math.Max(c.LiveFly.dryMassKg, 1.0)
		}
		// Scale fuel-burn mass loss to this aircraft's own thrust-driven burn while
		// still reflecting plant tank CG migration relative to spawn.
		burnedKg := math.Max(0, c.LiveFly.initFuelKg-c.LiveFly.fuelKg)
		totalM := math.Max(1.0, baseM-burnedKg)
		c.LiveFly.ac6.MassKg = totalM
		cgShiftFrac := clamp01F64(c.LiveFly.fuelKg / totalM)
		c.LiveFly.ac6.CGCAD = math3d.Vec3{
			X: c.LiveFly.baseCGCAD.X + cgShiftFrac*(plantSnap.FluidCG_M[0]-c.LiveFly.baseFluidCG[0]),
			Y: c.LiveFly.baseCGCAD.Y + cgShiftFrac*(plantSnap.FluidCG_M[1]-c.LiveFly.baseFluidCG[1]),
			Z: c.LiveFly.baseCGCAD.Z + cgShiftFrac*(plantSnap.FluidCG_M[2]-c.LiveFly.baseFluidCG[2]),
		}
		// Couple live engine availability & mid-air flameout into 6-DOF propulsion while
		// preserving the active aircraft's own trimmed thrust sizing.
		if c.LiveFly.prop != nil {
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
			c.LiveFly.prop.plantCoupled = true
			c.LiveFly.prop.plantFlameout = runningCount == 0
			if totalEngines > 0 {
				c.LiveFly.prop.plantAvailScale = float64(runningCount) / float64(totalEngines)
			} else {
				c.LiveFly.prop.plantAvailScale = 1.0
			}
		}
		// Mirror spinning turbine rotor & secondary mechanisms from plant.Rig.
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

	// Configure flap/airbrake/gear aero deltas on the live aero provider.
	if c.LiveFly.aero != nil {
		if fbwOnline && hydOK {
			c.LiveFly.aero.flapFrac = clamp01F64(in.Flaps)
		}
		c.LiveFly.aero.brakeFrac = clamp01F64(in.Airbrake)
		c.LiveFly.aero.gearFrac = clamp01F64(in.Gear)
	}

	// Build 6-DOF ControlInput (radians for surfaces, PLA in [0..1.15]).
	var ctrlIn flight.ControlInput
	ctrlIn.PLA = clampF64App(in.Throttle, 0.0, 1.15)
	if !fbwOnline {
		// Fail-passive FBW lock when AVIONICS_FC is unpowered/popped.
		ctrlIn.Controls = c.vehicleLastFBWCtrl
	} else {
		ctrlIn.Controls[model.SlotElevator] = clampF64App(in.Pitch, -1, 1) * (25.0 * math.Pi / 180.0)
		ctrlIn.Controls[model.SlotAileron] = clampF64App(in.Roll, -1, 1) * (25.0 * math.Pi / 180.0)
		ctrlIn.Controls[model.SlotRudder] = clampF64App(in.Yaw, -1, 1) * (30.0 * math.Pi / 180.0)
		if hydOK {
			ctrlIn.Controls[model.SlotFlap] = clamp01F64(in.Flaps) * (35.0 * math.Pi / 180.0)
		} else {
			ctrlIn.Controls[model.SlotFlap] = c.vehicleLastFBWCtrl[model.SlotFlap]
		}
		ctrlIn.Controls[model.SlotSpeedbrake] = clamp01F64(in.Airbrake) * (60.0 * math.Pi / 180.0)
		c.vehicleLastFBWCtrl = ctrlIn.Controls
	}

	// Substep RK4 for crisp stability at 60 Hz.
	const substeps = 2
	subDt := dt / substeps
	s := &c.LiveFly.State
	for step := 0; step < substeps; step++ {
		onRunway := s.AltM <= 0.05
		if onRunway {
			// On the runway, landing gear normal force supports weight until Lift > Weight.
			roll, pitch, yaw := quatToEulerFRD(s.Quat)
			vNED := s.Quat.RotateVec(s.VelBody)
			speedH := math.Hypot(vNED.X, vNED.Y)
			if in.Pitch > 0.05 && speedH > 45.0 {
				pitch = clampF64App(pitch+in.Pitch*0.35*subDt, 0.0, 14.0*math.Pi/180.0)
			} else if pitch > 0 {
				pitch = approachF64(pitch, 0.0, 2.5*subDt)
			} else {
				pitch = 0
			}
			roll = approachF64(roll, 0.0, 6.0*subDt)
			if math.Abs(in.Yaw) > 0.01 && speedH > 2.0 {
				yaw += in.Yaw * 0.45 * subDt
			}
			s.Quat = eulerToQuatFRD(roll, pitch, yaw)

			// Compute aerodynamic lift/drag & thrust at current runway speed and pitch angle.
			atmo := flight.StandardAtmo{}.Sample(0)
			var ps prop.PropState
			_ = c.LiveFly.prop.Evaluate(&prop.PropQuery{
				Mach:    speedH / math.Max(atmo.SpeedOfSound, 1.0),
				AltGeom: 0,
				Atmo:    prop.AtmoSample{T: atmo.T, P: atmo.P, Rho: atmo.Rho, SpeedOfSound: atmo.SpeedOfSound},
				PLA:     ctrlIn.PLA,
			}, &ps)
			qbar := 0.5 * atmo.Rho * speedH * speedH
			var ac flight.AeroCoeffs
			_ = c.LiveFly.aero.Lookup(&flight.AeroQuery{
				Mach:      speedH / math.Max(atmo.SpeedOfSound, 1.0),
				Alpha:     pitch,
				Controls:  ctrlIn.Controls,
				HeightAGL: 0,
			}, &ac)
			liftN := qbar * c.LiveFly.aero.ref.SRef * ac.CL
			dragN := qbar * c.LiveFly.aero.ref.SRef * ac.CD
			weightN := c.LiveFly.ac6.MassKg * 9.80665
			normalN := math.Max(0, weightN-liftN)
			muRoll := 0.018 + 0.08*in.Airbrake
			ax := (ps.NetThrustN*math.Cos(pitch) - dragN - muRoll*normalN) / math.Max(c.LiveFly.ac6.MassKg, 1.0)
			nextSpeed := math.Max(0, speedH+ax*subDt)

			// Check for liftoff when Lift exceeds Weight and aircraft is rotated nose-up.
			if liftN > weightN*1.02 && pitch > 0.04 {
				vyUp := ((liftN - weightN) / math.Max(c.LiveFly.ac6.MassKg, 1.0)) * subDt
				vNED = math3d.Vec3{
					X: nextSpeed * math.Cos(yaw),
					Y: nextSpeed * math.Sin(yaw),
					Z: -math.Max(vyUp, nextSpeed*math.Sin(pitch)*0.35),
				}
				s.AltM = math.Max(0.12, -vNED.Z*subDt)
				s.LatRad += vNED.X * subDt
				s.LonRad += vNED.Y * subDt
				s.VelBody = s.Quat.InverseRotateVec(vNED)
				s.OmegaBody = math3d.Vec3{Y: in.Pitch * 0.15}
				s.TimeS += subDt
				c.LiveFly.ac6.LastNz = liftN / math.Max(weightN, 1.0)
				c.LiveFly.ac6.LastAoA = pitch
				c.LiveFly.ac6.LastBet = 0
				continue
			}

			// Stay rolling smoothly along the runway.
			vNED = math3d.Vec3{X: nextSpeed * math.Cos(yaw), Y: nextSpeed * math.Sin(yaw), Z: 0}
			s.LatRad += vNED.X * subDt
			s.LonRad += vNED.Y * subDt
			s.AltM = 0
			s.VelBody = s.Quat.InverseRotateVec(vNED)
			s.OmegaBody = math3d.Vec3{}
			s.TimeS += subDt
			c.LiveFly.ac6.LastNz = 1.0
			c.LiveFly.ac6.LastAoA = pitch
			c.LiveFly.ac6.LastBet = 0
			continue
		}

		c.LiveFly.ac6.StepRK4(s, &ctrlIn, subDt)

		// Guard against numerical NaN/Inf across all integrated state components.
		if !isFiniteState6DOF(s) {
			s.AltM = math.Max(0, c.LiveFly.Telemetry.AltM)
			s.VelBody = math3d.Vec3{X: 120, Y: 0, Z: 0}
			s.OmegaBody = math3d.Vec3{}
			s.Quat = math3d.Quat{W: 1}
		}

		// Touchdown clamp at ground level.
		if s.AltM <= 0.0 {
			s.AltM = 0.0
			roll, pitch, yaw := quatToEulerFRD(s.Quat)
			vNED := s.Quat.RotateVec(s.VelBody)
			if vNED.Z > 0 {
				vNED.Z = 0
			}
			roll = approachF64(roll, 0.0, 6.0*subDt)
			if pitch < 0 {
				pitch = 0
			}
			s.Quat = eulerToQuatFRD(roll, pitch, yaw)
			s.VelBody = s.Quat.InverseRotateVec(vNED)
			s.OmegaBody = math3d.Vec3{}
		}
	}

	// Burn fuel gently based on thrust.
	thrustN := 0.0
	if c.LiveFly.prop != nil {
		thrustN = c.LiveFly.prop.lastThrustN
	}
	c.LiveFly.fuelKg = math.Max(0, c.LiveFly.fuelKg-thrustN*1.8e-5*dt)

	c.updateLiveFlyTelemetryLocked(thrustN, dt)

	// Push live telemetry frame into SPSC TelemetryRing so PFD / Telemetry Strip also stay live.
	f := TelemetryFrame{
		TimeSec: s.TimeS,
		Quat:    [4]float64{s.Quat.W, s.Quat.X, s.Quat.Y, s.Quat.Z},
		PosLLA:  [3]float64{s.LatRad, s.LonRad, s.AltM},
		Vtas:    c.LiveFly.Telemetry.AirspeedMS,
		Vcas:    c.LiveFly.Telemetry.AirspeedMS,
		Mach:    c.LiveFly.Telemetry.Mach,
		Alpha:   c.LiveFly.ac6.LastAoA,
		Beta:    c.LiveFly.ac6.LastBet,
		Nz:      c.LiveFly.Telemetry.GLoad,
		P:       s.OmegaBody.X,
		Q:       s.OmegaBody.Y,
		R:       s.OmegaBody.Z,
		Thrust:  thrustN,
		Mass:    c.LiveFly.ac6.MassKg,
	}
	c.LatestTelem = f
	if c.Ring != nil {
		c.Ring.Push(f)
	}

	// Update dynamic 3D chase camera.
	c.Camera = c.chaseCameraLocked(c.Camera)
	axes := c.liveFlyAxes()
	c.mu.Unlock()

	// Sync mixer deflections to 3D articulated surfaces; trigger scene rebuild
	// whenever any control surface deflection changed by > 0.20 deg so 60 Hz flight stays crisp.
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

func hasExternalAxisOverride(v float64) bool {
	return false
}

func (c *Controller) updateLiveFlyTelemetryLocked(thrustN, dt float64) {
	s := &c.LiveFly.State
	vNED := s.Quat.RotateVec(s.VelBody)
	tas := s.VelBody.Norm()
	atmo := flight.StandardAtmo{}.Sample(s.AltM)
	mach := 0.0
	if atmo.SpeedOfSound > 1.0 {
		mach = tas / atmo.SpeedOfSound
	}
	_, alpha, beta := coord.AeroAngles(s.VelBody)
	roll, pitch, yaw := quatToEulerFRD(s.Quat)
	hdgDeg := math.Mod(yaw*180.0/math.Pi+360.0, 360.0)

	vsiMS := -vNED.Z // NED +Z is down
	nz := c.LiveFly.ac6.LastNz
	if s.AltM <= 0.05 && math.Abs(vsiMS) < 0.2 {
		nz = 1.0
	}
	if math.IsNaN(nz) || math.IsInf(nz, 0) {
		nz = 1.0
	}

	aoaDeg := alpha * 180.0 / math.Pi
	onGround := s.AltM <= 0.08
	stallWarn := !onGround && (math.Abs(aoaDeg) > 19.0 || (tas < 48.0 && s.AltM > 5.0))

	fuelPct := 0.0
	if c.LiveFly.maxFuelKg > 1e-6 {
		fuelPct = 100.0 * clamp01F64(c.LiveFly.fuelKg/c.LiveFly.maxFuelKg)
	}
	c.LiveFly.Telemetry = LiveFlyTelemetry{
		SimTimeS:    s.TimeS,
		AirspeedMS:  tas,
		AirspeedKts: tas * 1.9438445,
		Mach:        mach,
		AltM:        s.AltM,
		AltFt:       s.AltM * 3.28084,
		VSIMS:       vsiMS,
		VSIFpm:      vsiMS * 196.8504,
		GLoad:       nz,
		AoADeg:      aoaDeg,
		BetaDeg:     beta * 180.0 / math.Pi,
		PitchDeg:    pitch * 180.0 / math.Pi,
		RollDeg:     roll * 180.0 / math.Pi,
		HeadingDeg:  hdgDeg,
		ThrottlePct: c.LiveFly.Input.Throttle * 100.0,
		Afterburner: c.LiveFly.Input.Throttle > 1.01,
		ThrustKN:    thrustN / 1000.0,
		FuelKg:      c.LiveFly.fuelKg,
		FuelPct:     fuelPct,
		StallWarn:   stallWarn,
		OnGround:    onGround,
		PosNM:       s.LatRad,
		PosEM:       s.LonRad,
	}
	c.LiveFly.Ground = RunwayGroundTransform{
		AltM:          s.AltM,
		PosNM:         s.LatRad,
		PosEM:         s.LonRad,
		HeadingRad:    yaw,
		PitchRad:      pitch,
		RollRad:       roll,
		OnGround:      onGround,
		RunwayOffsetM: math.Mod(s.LatRad, 50.0),
	}

	// Smoothly update chase camera lag states.
	if dt > 0 {
		blend := clamp01F64(dt * 4.5)
		targetYawLag := clampF64App(-s.OmegaBody.Z*0.35-math.Sin(roll)*0.18, -0.35, 0.35)
		targetPitchLag := clampF64App(-alpha*0.45-(nz-1.0)*0.025, -0.18, 0.25)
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
	// YawRad = 0 looks from +X (behind tail) toward -X (nose) in Aperture's CAD frame.
	cam.YawRad = c.LiveFly.chaseYawLag
	cam.PitchRad = clampF64App(0.22+c.LiveFly.chasePitchLag, 0.04, 0.65)
	cam.FOVDeg = clampF64App(45.0+9.0*clamp01F64((t.Mach-0.35)/1.1), 40.0, 58.0)
	return cam
}

// ============================================================================
// Coupled 6-DOF Aero & Propulsion Adapters for Interactive Live Fly Mode
// ============================================================================

type liveFlyAeroModel struct {
	ref       model.ReferenceGeom
	cl0       float64
	clAlpha   float64
	cd0       float64
	kInd      float64
	cm0       float64
	cmAlpha   float64
	flapFrac  float64
	brakeFrac float64
	gearFrac  float64
}

func (a *liveFlyAeroModel) RefGeom() model.ReferenceGeom { return a.ref }

func (a *liveFlyAeroModel) Lookup(in *flight.AeroQuery, out *flight.AeroCoeffs) error {
	alpha := clampF64App(in.Alpha, -0.75, 0.75)
	beta := clampF64App(in.Beta, -0.55, 0.55)

	// Smooth post-stall lift roll-off above 21 deg AoA.
	const stallRad = 21.0 * math.Pi / 180.0
	effAlpha := alpha
	stallCD := 0.0
	if math.Abs(alpha) > stallRad {
		excess := math.Abs(alpha) - stallRad
		effAlpha = math.Copysign(stallRad+0.25*math.Sin(excess*2.0), alpha)
		stallCD = 0.85 * excess * excess
	}

	de := in.Controls[model.SlotElevator]
	da := in.Controls[model.SlotAileron]
	dr := in.Controls[model.SlotRudder]

	cl := a.cl0 + a.clAlpha*effAlpha + 0.55*a.flapFrac + 0.35*de
	cd := a.cd0 + a.kInd*cl*cl + stallCD + 0.035*a.flapFrac + 0.095*a.brakeFrac + 0.025*a.gearFrac + 0.12*beta*beta
	// Pilot-command sign convention: +dr = yaw right (rudder TE right -> sideforce -Y, yawing moment +Cn).
	cy := -0.65*beta - 0.22*dr

	sinA, cosA := math.Sincos(alpha)
	cx := cl*sinA - cd*cosA
	cz := -cl*cosA - cd*sinA

	// Pitch, roll, yaw moments with horizontal-tail trim decalage (cm0) and SAS rate damping.
	cmAlpha := a.cmAlpha
	if cmAlpha >= -0.05 {
		cmAlpha = -0.45
	}
	cm := a.cm0 + cmAlpha*alpha + 1.35*de - 11.5*in.QHat - 3.0*in.AlphaDotHat
	clRoll := -0.09*beta + 0.42*da - 0.52*in.PHat + 0.06*in.RHat
	cnYaw := 0.18*beta + 0.14*dr - 0.28*in.RHat

	out.CL = cl
	out.CD = cd
	out.CY = cy
	out.CX = cx
	out.CYBody = cy
	out.CZ = cz
	out.Cl = clRoll
	out.Cm = cm
	out.Cn = cnYaw
	return nil
}

type liveFlyPropModel struct {
	maxMilThrustN   float64
	abMultiplier    float64
	lastThrustN     float64
	plantCoupled    bool
	plantFlameout   bool
	plantAvailScale float64
}

func (p *liveFlyPropModel) Clone() prop.PropulsionModel {
	if p == nil {
		return &liveFlyPropModel{}
	}
	cp := *p
	return &cp
}

func (p *liveFlyPropModel) Reset(_ *prop.PropQuery) error {
	if p != nil {
		p.lastThrustN = 0
	}
	return nil
}

func (p *liveFlyPropModel) Evaluate(in *prop.PropQuery, out *prop.PropState) error {
	if p.plantCoupled && p.plantFlameout {
		p.lastThrustN = 0
		out.ForceBody = math3d.Vec3{}
		out.MomentBody = math3d.Vec3{}
		out.NetThrustN = 0
		return nil
	}
	pla := clampF64App(in.PLA, 0.0, 1.15)
	sigma := clampF64App(in.Atmo.Rho/1.225, 0.12, 1.15)
	thrustFrac := pla
	if pla > 1.0 {
		abFrac := (pla - 1.0) / 0.15
		thrustFrac = 1.0 + abFrac*(p.abMultiplier-1.0)
	}
	// Mild ram-air recovery with Mach.
	machFactor := 1.0 + 0.12*clampF64App(in.Mach, 0, 1.6)
	avail := 1.0
	if p.plantCoupled {
		avail = clamp01F64(p.plantAvailScale)
	}
	thrust := p.maxMilThrustN * thrustFrac * math.Pow(sigma, 0.7) * machFactor * avail
	p.lastThrustN = thrust
	out.ForceBody = math3d.Vec3{X: thrust, Y: 0, Z: 0}
	out.MomentBody = math3d.Vec3{}
	out.NetThrustN = thrust
	return nil
}

// ============================================================================
// Quaternion & Scalar Helpers (FRD Body -> NED)
// ============================================================================

func eulerToQuatFRD(roll, pitch, yaw float64) math3d.Quat {
	cr, sr := math.Cos(roll*0.5), math.Sin(roll*0.5)
	cp, sp := math.Cos(pitch*0.5), math.Sin(pitch*0.5)
	cy, sy := math.Cos(yaw*0.5), math.Sin(yaw*0.5)
	return math3d.Quat{
		W: cr*cp*cy + sr*sp*sy,
		X: sr*cp*cy - cr*sp*sy,
		Y: cr*sp*cy + sr*cp*sy,
		Z: cr*cp*sy - sr*sp*cy,
	}.Normalized()
}

func quatToEulerFRD(q math3d.Quat) (roll, pitch, yaw float64) {
	q = q.Normalized()
	sinr := 2.0 * (q.W*q.X + q.Y*q.Z)
	cosr := 1.0 - 2.0*(q.X*q.X+q.Y*q.Y)
	roll = math.Atan2(sinr, cosr)

	sinp := 2.0 * (q.W*q.Y - q.Z*q.X)
	if math.Abs(sinp) >= 1.0 {
		pitch = math.Copysign(math.Pi/2.0, sinp)
	} else {
		pitch = math.Asin(sinp)
	}

	siny := 2.0 * (q.W*q.Z + q.X*q.Y)
	cosy := 1.0 - 2.0*(q.Y*q.Y+q.Z*q.Z)
	yaw = math.Atan2(siny, cosy)
	return roll, pitch, yaw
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

func isFiniteState6DOF(s *flight.State6DOF) bool {
	if s == nil {
		return false
	}
	vals := []float64{
		s.AltM, s.LatRad, s.LonRad,
		s.VelBody.X, s.VelBody.Y, s.VelBody.Z,
		s.OmegaBody.X, s.OmegaBody.Y, s.OmegaBody.Z,
		s.Quat.W, s.Quat.X, s.Quat.Y, s.Quat.Z,
	}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return s.Quat.NormSq() > 1e-12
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
