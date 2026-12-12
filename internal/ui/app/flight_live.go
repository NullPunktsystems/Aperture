package app

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

// LiveFlyInput holds continuous pilot stick/pedal/throttle and key-hold states.
type LiveFlyInput struct {
	Pitch    float64 // [-1..+1], +1 = nose up (pull back)
	Roll     float64 // [-1..+1], +1 = roll right
	Yaw      float64 // [-1..+1], +1 = yaw right
	Throttle float64 // [0..1.15], >1.0 = afterburner
	Flaps    float64 // [0..1]
	Airbrake float64 // [0..1]
	Gear     float64 // [0..1], 1 = deployed down

	// Key-hold flags for smooth 60 Hz keyboard flight control.
	KeyPitchUp   bool
	KeyPitchDown bool
	KeyRollLeft  bool
	KeyRollRight bool
	KeyYawLeft   bool
	KeyYawRight  bool
	KeyThrUp     bool
	KeyThrDown   bool
}

// LiveFlyTelemetry holds formatted real-time HUD & flight-test readouts.
type LiveFlyTelemetry struct {
	SimTimeS    float64
	AirspeedMS  float64
	AirspeedKts float64
	Mach        float64
	AltM        float64
	AltFt       float64
	VSIMS       float64
	VSIFpm      float64
	GLoad       float64
	AoADeg      float64
	BetaDeg     float64
	PitchDeg    float64
	RollDeg     float64
	HeadingDeg  float64
	ThrottlePct float64
	Afterburner bool
	ThrustKN    float64
	FuelPct     float64
	StallWarn   bool
	OnGround    bool
	PosNM       float64
	PosEM       float64
}

// RunwayGroundTransform describes the aircraft's relative pose over the runway/ground plane.
type RunwayGroundTransform struct {
	AltM          float64
	PosNM         float64
	PosEM         float64
	HeadingRad    float64
	PitchRad      float64
	RollRad       float64
	OnGround      bool
	RunwayOffsetM float64
}

// LiveFlySession owns the interactive 60 Hz 6-DOF flight state, chase camera dynamics,
// saved editor camera for clean exit, and latest telemetry snapshot.
type LiveFlySession struct {
	Initialized bool
	StartMode   string // "airborne" | "runway"
	Input       LiveFlyInput
	State       flight.State6DOF
	Telemetry   LiveFlyTelemetry
	Ground      RunwayGroundTransform
	Deflections map[string]float64

	// Saved editor camera restored on StopLiveFlight.
	savedCam       camera.State
	hasSavedCam    bool
	baseChaseDist  float64
	chaseYawLag    float64
	chasePitchLag  float64
	dryMassKg      float64
	baseCGCAD      math3d.Vec3
	fuelKg         float64
	maxFuelKg      float64
	lastBuiltDefl map[string]float64
	mixerModelID  string
	lastSW1Val    float64
	lastSW2Val    float64

	// Persistent 6-DOF aircraft physics instance.
	ac6  flight.Aircraft6DOF
	aero *liveFlyAeroModel
	prop *liveFlyPropModel
}

// EnsureControlMixer returns the active ControlMixer, initializing it from the active
// AircraftModel if nil or if the active model changed.
func (c *Controller) EnsureControlMixer() *kinematics.ControlMixer {
	c.mu.Lock()
	defer c.mu.Unlock()
	var cur *model.AircraftModel
	if c.Store != nil {
		cur = c.Store.Snapshot()
	}
	c.ensureMixerForModelLocked(cur)
	return c.ControlMixer
}

func (c *Controller) ensureMixerForModelLocked(cur *model.AircraftModel) {
	modelID := ""
	if cur != nil {
		modelID = cur.Meta.ID
	}
	if c.ControlMixer == nil || (modelID != "" && c.LiveFly.mixerModelID != "" && c.LiveFly.mixerModelID != modelID) {
		c.ControlMixer = kinematics.DefaultMixerForModel(cur)
		c.LiveFly.lastBuiltDefl = nil
	}
	if modelID != "" {
		c.LiveFly.mixerModelID = modelID
	}
}

// SyncMixerToRig evaluates the ControlMixer with current cockpit axes (or neutral axes
// when in editor mode), writes deflections into LiveRig and the Controller's scalar
// moving-part fields, and optionally triggers a scene rebuild.
func (c *Controller) SyncMixerToRig(axes map[kinematics.InputChannel]float64, dt float64, rebuild bool) map[string]float64 {
	c.mu.Lock()
	var cur *model.AircraftModel
	if c.Store != nil {
		cur = c.Store.Snapshot()
	}
	c.ensureMixerForModelLocked(cur)
	if c.LiveRig == nil {
		c.LiveRig = kinematics.DefaultRigForModel(cur)
	}
	defl := c.ControlMixer.Evaluate(axes, dt)

	// Couple automatic LE slat droop (Flaps * 18 deg) and speedbrake deflection cleanly
	// even if a custom mixer omits explicit links for those parts.
	if axes != nil {
		flapsAxis := clamp01F64(axes[kinematics.ChannelFlaps])
		airbrakeAxis := clamp01F64(axes[kinematics.ChannelAirbrake])
		for _, p := range c.LiveRig.Parts {
			switch p.Kind {
			case kinematics.KindSlat:
				slatDeg := p.ClampAngle(flapsAxis * 18.0)
				if curDeg, ok := defl[p.ID]; !ok || (flapsAxis > 0 && curDeg < slatDeg) {
					defl[p.ID] = slatDeg
				}
			case kinematics.KindSpeedbrake:
				if _, ok := defl[p.ID]; !ok {
					defl[p.ID] = p.ClampAngle(airbrakeAxis * p.MaxAngleDeg)
				}
			}
		}
	}

	c.ControlMixer.ApplyToRig(c.LiveRig, defl)
	c.LiveFly.Deflections = defl

	// Mirror evaluated deflections into Controller scalar fields so buildMovingPartSceneMeshes
	// renders articulated 3D surfaces immediately in the viewport.
	for _, p := range c.LiveRig.Parts {
		ang, ok := defl[p.ID]
		if !ok {
			continue
		}
		switch p.Kind {
		case kinematics.KindLandingGear:
			span := p.MaxAngleDeg - p.MinAngleDeg
			if math.Abs(span) > 1e-6 {
				c.GearDeploy01 = clamp01F64(1.0 - (ang-p.MinAngleDeg)/span)
			}
		case kinematics.KindFlap:
			c.FlapDeg = ang
		case kinematics.KindAileron, kinematics.KindFlaperon, kinematics.KindElevon:
			c.AileronDeg = ang
		case kinematics.KindElevator:
			c.ElevatorDeg = ang
		case kinematics.KindRudder:
			c.RudderDeg = ang
		case kinematics.KindWeaponsBayDoor:
			c.BayDoorDeg = ang
		case kinematics.KindCanopy:
			c.CanopyDeg = ang
		case kinematics.KindTVCNozzle:
			c.TVCPitchDeg = ang
		}
	}
	if rebuild {
		cp := make(map[string]float64, len(defl))
		for k, v := range defl {
			cp[k] = v
		}
		c.LiveFly.lastBuiltDefl = cp
	}
	c.mu.Unlock()

	if rebuild {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout)
	}
	return defl
}

// StartLiveFlight enters interactive 3D Live Fly Mode at the airborne flight-test point,
// saving the current editor camera for restoration on StopLiveFlight.
func (c *Controller) StartLiveFlight() {
	c.mu.Lock()
	if !c.LiveFly.hasSavedCam {
		c.LiveFly.savedCam = c.Camera
		c.LiveFly.hasSavedCam = true
	}
	c.LiveFlyActive = true
	c.Animating = false
	needQuickStart := false
	plant := c.ensureVehiclePlantLocked()
	if !c.vehicleExplicitCold {
		anyRunning := false
		for _, eng := range plant.Engines {
			if eng != nil && eng.Running {
				anyRunning = true
				break
			}
		}
		if !anyRunning {
			needQuickStart = true
		}
	}
	c.mu.Unlock()

	if needQuickStart {
		_ = c.VehicleQuickStart()
	}
	c.ResetLiveFlightAirborne()
	c.LogConsole("FLY", "Entered Live 3D Fly Mode (Airborne Flight Test: 1500m, 360 KT)")
}

// StopLiveFlight exits interactive 3D Live Fly Mode and cleanly restores the saved editor camera.
func (c *Controller) StopLiveFlight() {
	c.mu.Lock()
	wasActive := c.LiveFlyActive
	c.LiveFlyActive = false
	c.LiveFly.Input.KeyPitchUp = false
	c.LiveFly.Input.KeyPitchDown = false
	c.LiveFly.Input.KeyRollLeft = false
	c.LiveFly.Input.KeyRollRight = false
	c.LiveFly.Input.KeyYawLeft = false
	c.LiveFly.Input.KeyYawRight = false
	c.LiveFly.Input.KeyThrUp = false
	c.LiveFly.Input.KeyThrDown = false
	if c.LiveFly.hasSavedCam {
		c.Camera = c.LiveFly.savedCam
		c.LiveFly.hasSavedCam = false
	}
	c.mu.Unlock()

	if wasActive {
		c.SyncMixerToRig(nil, 0, true)
		c.MarkDirty(DirtyCamera | DirtyLayout | DirtySceneGeom)
		c.LogConsole("FLY", "Exited Live 3D Fly Mode")
	}
}

// ToggleLiveFlight starts Live Fly Mode if inactive, or stops it if active.
func (c *Controller) ToggleLiveFlight() {
	c.mu.RLock()
	active := c.LiveFlyActive
	c.mu.RUnlock()
	if active {
		c.StopLiveFlight()
		return
	}
	c.StartLiveFlight()
}

// ResetLiveFlightAirborne initializes the live 6-DOF state at a level trimmed airborne
// flight-test point (Alt = 1500 m, TAS = 185 m/s ~ 360 kts).
func (c *Controller) ResetLiveFlightAirborne() {
	c.initLiveFlightState("airborne", 1500.0, 185.0, 0.78, 0.0, 0.0, 0.0)
}

// ResetLiveFlightRunway initializes the live 6-DOF state parked on the runway threshold
// ready for throttle-up and takeoff rotation (Alt = 0 m, TAS = 0 m/s, gear down, takeoff flaps).
func (c *Controller) ResetLiveFlightRunway() {
	c.initLiveFlightState("runway", 0.0, 0.0, 0.20, 0.35, 0.0, 1.0)
}

func (c *Controller) initLiveFlightState(mode string, altM, tasMS, throttle, flaps, airbrake, gear float64) {
	c.mu.Lock()
	var cur *model.AircraftModel
	if c.Store != nil {
		cur = c.Store.Snapshot()
	}
	c.ensureMixerForModelLocked(cur)
	if c.LiveRig == nil {
		c.LiveRig = kinematics.DefaultRigForModel(cur)
	}

	// Sync starter switches for airbrake & gear.
	c.ControlMixer.SetSwitch(kinematics.ChannelSW1, airbrake > 0.5)
	c.ControlMixer.SetSwitch(kinematics.ChannelSW2, gear > 0.5)
	c.LiveFly.lastSW1Val = 0
	if airbrake > 0.5 {
		c.LiveFly.lastSW1Val = 1.0
	}
	c.LiveFly.lastSW2Val = 0
	if gear > 0.5 {
		c.LiveFly.lastSW2Val = 1.0
	}

	ac6, aeroM, propM, fuelKg := c.buildLiveFlyPhysicsLocked(cur)

	// Slight nose-up trim alpha in airborne flight so level flight holds altitude cleanly.
	alphaTrim := 0.0
	if mode == "airborne" && tasMS > 20 {
		atmo := flight.StandardAtmo{}.Sample(altM)
		qbar := 0.5 * atmo.Rho * tasMS * tasMS
		clNeed := (ac6.MassKg * 9.80665) / math.Max(qbar*aeroM.ref.SRef, 1.0)
		alphaTrim = clampF64App((clNeed-aeroM.cl0)/math.Max(aeroM.clAlpha, 1.5), -0.05, 0.14)
	}

	// Level attitude with pitch = alphaTrim so velocity is horizontal in NED.
	qInit := eulerToQuatFRD(0, alphaTrim, 0)
	vBody := math3d.Vec3{
		X: tasMS * math.Cos(alphaTrim),
		Y: 0,
		Z: tasMS * math.Sin(alphaTrim),
	}

	baseDist := 20.0
	if sc := c.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
		rad := sc.Primary.BBox.Max.Sub(sc.Primary.BBox.Min).Norm() * 0.5
		if rad > 1.0 {
			baseDist = clampF64App(rad*2.25, 11.0, 48.0)
		}
	}

	c.LiveFly.Initialized = true
	c.LiveFly.StartMode = mode
	c.LiveFly.ac6 = ac6
	c.LiveFly.aero = aeroM
	c.LiveFly.prop = propM
	c.LiveFly.dryMassKg = math.Max(500.0, ac6.MassKg-fuelKg)
	c.LiveFly.baseCGCAD = ac6.CGCAD
	c.LiveFly.fuelKg = fuelKg
	c.LiveFly.maxFuelKg = math.Max(fuelKg, 100.0)
	c.LiveFly.baseChaseDist = baseDist
	c.LiveFly.chaseYawLag = 0
	c.LiveFly.chasePitchLag = 0
	c.LiveFly.Input = LiveFlyInput{
		Throttle: throttle,
		Flaps:    flaps,
		Airbrake: airbrake,
		Gear:     gear,
	}
	c.LiveFly.State = flight.State6DOF{
		TimeS:     0,
		LatRad:    0,
		LonRad:    0,
		AltM:      altM,
		VelBody:   vBody,
		OmegaBody: math3d.Vec3{},
		Quat:      qInit,
	}
	c.updateLiveFlyTelemetryLocked(0, 0)
	c.Camera = c.chaseCameraLocked(c.Camera)
	c.LiveFly.lastBuiltDefl = nil
	axes := c.liveFlyAxes()
	c.mu.Unlock()

	c.SyncMixerToRig(axes, 0, true)
	c.MarkDirty(DirtyCamera | DirtyTelemetry | DirtyLayout | DirtySceneGeom)
}

func (c *Controller) buildLiveFlyPhysicsLocked(cur *model.AircraftModel) (flight.Aircraft6DOF, *liveFlyAeroModel, *liveFlyPropModel, float64) {
	var ref model.ReferenceGeom
	if cur != nil {
		ref = cur.Ref
	}
	if ref.SRef < 2.0 {
		ref.SRef = 27.87
	}
	if ref.BRef < 2.0 {
		ref.BRef = 9.45
	}
	if ref.CRef < 0.5 {
		ref.CRef = 3.45
	}

	// Coupled mass & inertia from LiveMass + LiveHWMass.
	massKg := c.LiveMass.MassKg
	if c.LiveHWMass.TotalMassKg > massKg {
		massKg = c.LiveHWMass.TotalMassKg
	}
	if massKg < 500.0 || math.IsNaN(massKg) || math.IsInf(massKg, 0) {
		massKg = 9200.0
	}

	ixx := math.Max(c.LiveMass.I.At(0, 0), massKg*ref.BRef*ref.BRef*0.022)
	iyy := math.Max(c.LiveMass.I.At(1, 1), massKg*ref.CRef*ref.CRef*0.35)
	izz := math.Max(c.LiveMass.I.At(2, 2), ixx+iyy*0.85)
	iBody := math3d.Mat3{
		ixx, 0, 0,
		0, iyy, 0,
		0, 0, izz,
	}
	iInv := math3d.Mat3{
		1.0 / ixx, 0, 0,
		0, 1.0 / iyy, 0,
		0, 0, 1.0 / izz,
	}

	// Aerodynamic parameters from LiveAero with safe fighter-grade bounds.
	clAlpha := c.LiveAero.CLAlpha
	if clAlpha < 2.0 || clAlpha > 8.0 || math.IsNaN(clAlpha) {
		clAlpha = 4.6
	}
	cd0 := c.LiveAero.CD0Total
	if cd0 < 0.010 || cd0 > 0.12 || math.IsNaN(cd0) {
		cd0 = 0.022
	}
	oswaldE := c.LiveAero.OswaldE
	if oswaldE < 0.45 || oswaldE > 0.98 || math.IsNaN(oswaldE) {
		oswaldE = 0.80
	}
	ar := (ref.BRef * ref.BRef) / math.Max(ref.SRef, 1.0)
	if ar < 1.5 {
		ar = 3.2
	}

	// Coupled propulsion thrust from LiveProp and hardware-placed engines.
	maxThrustN := c.LiveProp.NetThrustKN * 1000.0
	if hwThrustN := c.LiveHWDeltas.TotalThrustSLkN * 1000.0; hwThrustN > maxThrustN {
		maxThrustN = hwThrustN
	}
	// Ensure aircraft has enough thrust-to-weight to accelerate and take off cleanly.
	minHealthyThrust := massKg * 9.80665 * 0.72
	if maxThrustN < minHealthyThrust || math.IsNaN(maxThrustN) || math.IsInf(maxThrustN, 0) {
		maxThrustN = math.Max(massKg*9.80665*0.95, 85000.0)
	}

	fuelKg := math.Max(c.LiveHWMass.FuelMassKg, massKg*0.24)

	aeroM := &liveFlyAeroModel{
		ref:     ref,
		cl0:     0.06,
		clAlpha: clAlpha,
		cd0:     cd0,
		kInd:    1.0 / (math.Pi * ar * oswaldE),
	}
	propM := &liveFlyPropModel{
		maxMilThrustN: maxThrustN,
		abMultiplier:  1.42,
	}

	ac6 := flight.Aircraft6DOF{
		Aero:     aeroM,
		Atmo:     flight.StandardAtmo{},
		Prop:     propM,
		MassKg:   massKg,
		CGCAD:    ref.MRCCAD,
		IBody:    iBody,
		IInvBody: iInv,
		Flags: flight.SimIsolationFlags{
			DisableEarthRotation: true,
			FlatEarth:            true,
		},
	}
	return ac6, aeroM, propM, fuelKg
}

func (c *Controller) liveFlyAxes() map[kinematics.InputChannel]float64 {
	in := c.LiveFly.Input
	return map[kinematics.InputChannel]float64{
		kinematics.ChannelPitch:    in.Pitch,
		kinematics.ChannelRoll:     in.Roll,
		kinematics.ChannelYaw:      in.Yaw,
		kinematics.ChannelThrottle: in.Throttle,
		kinematics.ChannelFlaps:    in.Flaps,
		kinematics.ChannelAirbrake: in.Airbrake,
		kinematics.ChannelGear:     in.Gear,
	}
}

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
			var plantFuelKg float64
			for _, tid := range []string{"tank_fuel_l", "tank_fuel_r", "tank_fuel_c"} {
				if t, ok := plantSnap.Fluid.Tanks[tid]; ok {
					plantFuelKg += t.MassKg()
				}
			}
			if plantFuelKg > 0 {
				c.LiveFly.fuelKg = plantFuelKg
				if plantFuelKg > c.LiveFly.maxFuelKg {
					c.LiveFly.maxFuelKg = plantFuelKg
				}
			}
		}
		// Couple live fluid mass and 3D CG shift into 6-DOF rigid-body inertia.
		dryM := c.LiveFly.dryMassKg
		if dryM < 500.0 {
			dryM = 6000.0
		}
		totalM := dryM + plantSnap.FluidMassKg
		if totalM > 500.0 {
			c.LiveFly.ac6.MassKg = totalM
			c.LiveFly.ac6.CGCAD = math3d.Vec3{
				X: (dryM*c.LiveFly.baseCGCAD.X + plantSnap.FluidMassKg*plantSnap.FluidCG_M[0]) / totalM,
				Y: (dryM*c.LiveFly.baseCGCAD.Y + plantSnap.FluidMassKg*plantSnap.FluidCG_M[1]) / totalM,
				Z: (dryM*c.LiveFly.baseCGCAD.Z + plantSnap.FluidMassKg*plantSnap.FluidCG_M[2]) / totalM,
			}
		}
		// Couple live engine thrust & mid-air flameout into 6-DOF propulsion.
		if c.LiveFly.prop != nil {
			anyRunning := false
			for _, eng := range plant.Engines {
				if eng != nil && eng.Running {
					anyRunning = true
					break
				}
			}
			c.LiveFly.prop.plantCoupled = true
			c.LiveFly.prop.plantFlameout = !anyRunning
			c.LiveFly.prop.plantThrustN = plantSnap.TotalThrustN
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
		FuelPct:     100.0 * clamp01F64(c.LiveFly.fuelKg/math.Max(c.LiveFly.maxFuelKg, 1.0)),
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

	// Pitch, roll, yaw moments with crisp FBW/SAS rate damping for responsive flight feel.
	cm := -0.45*alpha + 1.35*de - 11.5*in.QHat - 3.0*in.AlphaDotHat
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
	maxMilThrustN float64
	abMultiplier  float64
	lastThrustN   float64
	plantCoupled  bool
	plantFlameout bool
	plantThrustN  float64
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
	thrust := p.maxMilThrustN * thrustFrac * math.Pow(sigma, 0.7) * machFactor
	if p.plantCoupled && p.plantThrustN > 0 {
		abBoost := 1.0
		if pla > 1.0 {
			abFrac := (pla - 1.0) / 0.15
			abBoost = 1.0 + abFrac*(p.abMultiplier-1.0)
		}
		// Scale coupled plant thrust with afterburner boost when PLA > 1.0.
		plantT := p.plantThrustN * abBoost * machFactor
		if plantT > thrust {
			thrust = plantT
		} else if p.plantThrustN < p.maxMilThrustN*0.25 {
			// Reflect spool-down / partial engine-out thrust loss.
			thrust = plantT
		}
	}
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
