package app

import (
	"context"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

// LiveFlyInput holds continuous pilot stick/pedal/throttle and key-hold states.
type LiveFlyInput struct {
	Pitch    float64 // [-1..+1], +1 = nose up (pull back)
	Roll     float64 // [-1..+1], +1 = roll right
	Yaw      float64 // [-1..+1], +1 = yaw right
	Throttle float64 // [0..1.15], >1.0 = boost / afterburner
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
	FuelKg      float64
	FuelPct     float64
	StallWarn   bool
	OnGround    bool
	PosNM       float64
	PosEM       float64

	// Honest 60 Hz 6-DOF & Vertical Rocket Pad fields (#139).
	AttitudeQuat    [4]float64
	Stalled         bool
	Departed        bool
	RocketPadMode   bool
	OnPadRail       bool
	RailDistM       float64
	RailCleared     bool
	RailExitSpeedMS float64
	MotorBurnout    bool
	ApogeeReached   bool
	ApogeeAltM      float64
	StaticMarginCal float64
	InputSourceName string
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

type liveFlyAeroRefHolder struct {
	ref model.ReferenceGeom
}

// LiveFlySession owns the interactive 60 Hz 6-DOF flight state, chase camera dynamics,
// saved editor camera for clean exit, pilot input sources, and latest telemetry snapshot.
type LiveFlySession struct {
	Initialized bool
	StartMode   string // "airborne" | "runway" | "rocket_pad"
	Input       LiveFlyInput
	State       flight.State6DOF
	Telemetry   LiveFlyTelemetry
	Ground      RunwayGroundTransform
	Deflections map[string]float64

	// Honest geometry-coupled 60 Hz 6-DOF simulator & input devices (#139).
	Sim              *sim6dof.Simulator
	AeroDB           *db.AeroDB
	MouseYoke        *sim6dof.MouseYokeSource
	MouseYokeEnabled bool
	Gamepad          sim6dof.InputSource
	RocketPadMode    bool
	RocketPadCfg     sim6dof.RocketPadConfig

	// Saved editor camera restored on StopLiveFlight.
	savedCam        camera.State
	hasSavedCam     bool
	baseChaseDist   float64
	chaseYawLag     float64
	chasePitchLag   float64
	dryMassKg       float64
	baseMassKg      float64
	baseCGCAD       math3d.Vec3
	baseFluidMassKg float64
	baseFluidCG     [3]float64
	hasBaseFluid    bool
	initFuelKg      float64
	fuelKg          float64
	maxFuelKg       float64
	lastBuiltDefl   map[string]float64
	mixerModelID    string
	lastSW1Val      float64
	lastSW2Val      float64
	lastSyncedState flight.State6DOF

	// Compatibility mirrors kept synchronized with Sim.
	ac6  flight.Aircraft6DOF
	aero *liveFlyAeroRefHolder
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

// LiveFlightTelemetrySnapshot returns a thread-safe snapshot of the current 60 Hz flight HUD readout.
func (c *Controller) LiveFlightTelemetrySnapshot() LiveFlyTelemetry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.LiveFly.Telemetry
}

// LiveFlightSimSnapshot returns a thread-safe snapshot from the underlying sim6dof.Simulator.
func (c *Controller) LiveFlightSimSnapshot() sim6dof.TelemetrySnapshot {
	c.mu.RLock()
	sim := c.LiveFly.Sim
	c.mu.RUnlock()
	if sim == nil {
		return sim6dof.TelemetrySnapshot{}
	}
	return sim.Snapshot()
}

// EnableLiveFlyMouseYoke toggles virtual Mouse-Yoke flight control in Live Fly Mode.
func (c *Controller) EnableLiveFlyMouseYoke(enabled bool) {
	c.mu.Lock()
	if c.LiveFly.MouseYoke == nil {
		c.LiveFly.MouseYoke = sim6dof.NewMouseYokeSource(sim6dof.DefaultMouseYokeConfig())
	}
	c.LiveFly.MouseYokeEnabled = enabled
	if !enabled {
		c.LiveFly.MouseYoke.SetReleased()
	}
	c.mu.Unlock()
}

// SetLiveFlyMouseYokeCursor feeds normalized [-1, +1] cursor displacements into the Mouse-Yoke.
func (c *Controller) SetLiveFlyMouseYokeCursor(normX, normY float64, held bool) {
	c.mu.Lock()
	if c.LiveFly.MouseYoke == nil {
		c.LiveFly.MouseYoke = sim6dof.NewMouseYokeSource(sim6dof.DefaultMouseYokeConfig())
	}
	c.LiveFly.MouseYokeEnabled = true
	yoke := c.LiveFly.MouseYoke
	c.mu.Unlock()
	yoke.SetCursorNormalized(normX, normY, held)
}

// AttachLiveFlyGamepad connects (or detaches when nil) a USB joystick/gamepad InputSource.
func (c *Controller) AttachLiveFlyGamepad(src sim6dof.InputSource) {
	c.mu.Lock()
	c.LiveFly.Gamepad = src
	if c.LiveFly.Sim != nil {
		c.LiveFly.Sim.SetInputSource(src)
	}
	c.mu.Unlock()
}

// SetLiveFlightRocketPadMode enables or disables Vertical Rocket Pad Launch Mode.
func (c *Controller) SetLiveFlightRocketPadMode(enabled bool, cfg *sim6dof.RocketPadConfig) {
	c.mu.Lock()
	c.LiveFly.RocketPadMode = enabled
	if cfg != nil {
		c.LiveFly.RocketPadCfg = cfg.Sanitize()
	}
	active := c.LiveFlyActive
	c.mu.Unlock()
	if active {
		if enabled {
			c.ResetLiveFlightRocketPad()
		} else {
			c.ResetLiveFlightAirborne()
		}
	}
}

// StartLiveFlight enters interactive 3D Live Fly Mode, saving the editor camera for StopLiveFlight.
func (c *Controller) StartLiveFlight() {
	c.mu.Lock()
	if !c.LiveFly.hasSavedCam {
		c.LiveFly.savedCam = c.Camera
		c.LiveFly.hasSavedCam = true
	}
	c.LiveFlyActive = true
	c.Animating = false
	rocketMode := c.LiveFly.RocketPadMode
	if !rocketMode && c.Store != nil {
		if cur := c.Store.Snapshot(); geombridge.IsRocketModel(cur) {
			rocketMode = true
			c.LiveFly.RocketPadMode = true
		}
	}
	needQuickStart := false
	plant := c.ensureVehiclePlantLocked()
	if !c.vehicleExplicitCold && !rocketMode {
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
	if rocketMode {
		c.ResetLiveFlightRocketPad()
		c.LogConsole("FLY", "Entered Live 3D Fly Mode (Vertical Rocket Pad Launch)")
		return
	}
	c.ResetLiveFlightAirborne()
	c.LogConsole("FLY", "Entered Live 3D Fly Mode (Airborne Flight Test: 1500m)")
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
// flight-test point (Alt = 1500 m, TAS = 185 m/s or sustainable cruise speed).
func (c *Controller) ResetLiveFlightAirborne() {
	c.mu.Lock()
	c.LiveFly.RocketPadMode = false
	c.mu.Unlock()
	c.initLiveFlightState("airborne", 1500.0, 185.0, 0.78, 0.0, 0.0, 0.0)
}

// ResetLiveFlightRunway initializes the live 6-DOF state parked on the runway threshold
// ready for throttle-up and takeoff rotation (Alt = 0 m, TAS = 0 m/s, gear down, takeoff flaps).
func (c *Controller) ResetLiveFlightRunway() {
	c.mu.Lock()
	c.LiveFly.RocketPadMode = false
	c.mu.Unlock()
	c.initLiveFlightState("runway", 0.0, 0.0, 0.20, 0.35, 0.0, 1.0)
}

// ResetLiveFlightRocketPad initializes Vertical Rocket Pad Launch Mode on the launch rail.
func (c *Controller) ResetLiveFlightRocketPad() {
	c.mu.Lock()
	c.LiveFly.RocketPadMode = true
	c.mu.Unlock()
	c.initLiveFlightState("rocket_pad", 0.0, 0.0, 1.0, 0.0, 0.0, 0.0)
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

	sim, adb, ref, wetMassKg, dryMassKg, fuelKg, cgCAD := c.buildLiveFlySimulatorLocked(cur, mode)

	if mode == "rocket_pad" {
		sim.ResetRocketPad()
	} else {
		// Trim level flight first so CmTrimBias is calibrated for hands-off 1g cruise/climbout.
		trimAlt := altM
		trimTAS := tasMS
		if mode != "airborne" || trimTAS <= 20.0 {
			trimAlt = 1500.0
			trimTAS = 185.0
		}
		trimCmd, err := sim.TrimLevelFlight(trimAlt, trimTAS)
		if mode == "airborne" && err == nil {
			throttle = trimCmd.Throttle
		} else if mode == "runway" {
			sim.ResetState(sim6dof.State{
				TimeS:      0,
				PosNED:     math3d.Vec3{X: 0, Y: 0, Z: 0},
				VelBody:    math3d.Vec3{},
				OmegaBody:  math3d.Vec3{},
				Quat:       math3d.IdentityQuat(),
				ThrustN:    0,
				FuelMassKg: fuelKg,
				OnGround:   true,
			})
			if sim.ConfigSnapshot().Propulsion.MaxThrustSLN <= 1e-3 {
				throttle = 0.0
			}
		}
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
	c.LiveFly.Sim = sim
	c.LiveFly.AeroDB = adb
	c.LiveFly.aero = &liveFlyAeroRefHolder{ref: ref}
	c.LiveFly.ac6.MassKg = wetMassKg
	c.LiveFly.ac6.CGCAD = cgCAD
	c.LiveFly.baseMassKg = wetMassKg
	c.LiveFly.dryMassKg = dryMassKg
	c.LiveFly.baseCGCAD = cgCAD
	c.LiveFly.hasBaseFluid = false
	if c.vehiclePlantSnap != nil {
		c.LiveFly.baseFluidMassKg = c.vehiclePlantSnap.FluidMassKg
		c.LiveFly.baseFluidCG = c.vehiclePlantSnap.FluidCG_M
		c.LiveFly.hasBaseFluid = true
	}
	c.LiveFly.initFuelKg = fuelKg
	c.LiveFly.fuelKg = fuelKg
	c.LiveFly.maxFuelKg = fuelKg
	c.LiveFly.baseChaseDist = baseDist
	c.LiveFly.chaseYawLag = 0
	c.LiveFly.chasePitchLag = 0
	c.LiveFly.Input = LiveFlyInput{
		Throttle: throttle,
		Flaps:    flaps,
		Airbrake: airbrake,
		Gear:     gear,
	}
	if c.LiveFly.MouseYoke == nil {
		c.LiveFly.MouseYoke = sim6dof.NewMouseYokeSource(sim6dof.DefaultMouseYokeConfig())
	}

	c.syncSimToControllerLocked(0)
	c.Camera = c.chaseCameraLocked(c.Camera)
	c.LiveFly.lastBuiltDefl = nil
	axes := c.liveFlyAxes()
	c.mu.Unlock()

	c.SyncMixerToRig(axes, 0, true)
	c.MarkDirty(DirtyCamera | DirtyTelemetry | DirtyLayout | DirtySceneGeom)
}

func (c *Controller) buildLiveFlySimulatorLocked(
	cur *model.AircraftModel,
	mode string,
) (*sim6dof.Simulator, *db.AeroDB, model.ReferenceGeom, float64, float64, float64, math3d.Vec3) {
	var ref model.ReferenceGeom
	if cur != nil {
		ref = cur.Ref
	}
	if ref.SRef < 0.02 {
		ref.SRef = 27.87
	}
	if ref.BRef < 0.10 {
		ref.BRef = 9.45
	}
	if ref.CRef < 0.05 {
		ref.CRef = 3.45
	}

	// Coupled mass, fuel, and inertia tensor (Ixx, Iyy, Izz, Ixz).
	massKg := c.LiveMass.MassKg
	if c.LiveHWMass.TotalMassKg > massKg {
		massKg = c.LiveHWMass.TotalMassKg
	}
	modelFuelKg := 0.0
	if cur != nil && len(cur.MassItems) > 0 {
		modelMass := 0.0
		for _, mi := range cur.MassItems {
			if mi.MassKg > 0 && isFiniteApp(mi.MassKg) {
				modelMass += mi.MassKg
				if strings.EqualFold(strings.TrimSpace(mi.Category), "fuel") {
					modelFuelKg += mi.MassKg
				}
			}
			if mi.FuelMassKg > 0 && isFiniteApp(mi.FuelMassKg) {
				modelMass += mi.FuelMassKg
				modelFuelKg += mi.FuelMassKg
			}
		}
		if modelMass > massKg {
			massKg = modelMass
		}
	}
	if cur != nil {
		for _, ps := range cur.Propulsion {
			if ps.PropMassKg > 0 && isFiniteApp(ps.PropMassKg) {
				cnt := ps.Count
				if cnt < 1 {
					cnt = 1
				}
				propFuel := ps.PropMassKg * float64(cnt)
				if propFuel > modelFuelKg {
					modelFuelKg = propFuel
				}
			}
		}
	}
	if (!isFiniteApp(massKg) || massKg <= 0) && cur != nil {
		hwMass := hardware.ComputeBuiltUpMass(cur, c.LiveHardware, "")
		if hwMass.TotalMassKg > 0 && isFiniteApp(hwMass.TotalMassKg) {
			massKg = hwMass.TotalMassKg
		}
		if hwMass.FuelMassKg > modelFuelKg && isFiniteApp(hwMass.FuelMassKg) {
			modelFuelKg = hwMass.FuelMassKg
		}
	}
	if !isFiniteApp(massKg) || massKg < 0.2 {
		massKg = 1.0
	}

	fuelKg := math.Max(c.LiveHWMass.FuelMassKg, c.LiveMass.FuelKg)
	if modelFuelKg > fuelKg {
		fuelKg = modelFuelKg
	}
	if c.LiveHardware != nil {
		hwFuelKg := 0.0
		for _, it := range c.LiveHardware.Items {
			if it.FuelCapacityKg > 0 {
				frac := c.FuelFraction
				if frac <= 0 {
					frac = 1.0
				}
				hwFuelKg += it.FuelCapacityKg * frac * float64(it.InstanceCount())
			}
		}
		if hwFuelKg > fuelKg {
			fuelKg = hwFuelKg
		}
	}
	if !isFiniteApp(fuelKg) || fuelKg < 0 {
		fuelKg = 0
	}
	if fuelKg >= massKg {
		massKg = fuelKg + math.Max(0.5, 0.25*fuelKg)
	}
	dryMassKg := math.Max(0.1, massKg-fuelKg)

	ixx := math.Max(c.LiveMass.I.At(0, 0), math.Max(massKg*ref.BRef*ref.BRef*0.022, 1e-2))
	iyy := math.Max(c.LiveMass.I.At(1, 1), math.Max(massKg*ref.CRef*ref.CRef*0.35, 1e-2))
	izz := math.Max(c.LiveMass.I.At(2, 2), math.Max(ixx+iyy*0.85, 1e-2))
	ixz := -c.LiveMass.I.At(0, 2)
	if !isFiniteApp(ixz) {
		ixz = 0
	}

	cgWet := ref.MRCCAD
	cgDry := ref.MRCCAD
	isRocket := mode == "rocket_pad" || geombridge.IsRocketModel(cur)
	if isRocket && cur != nil {
		if wM, wX, dM, dX := geombridge.ComputeRocketWetDryCG(cur); wM > 0 {
			cgWet = math3d.Vec3{X: wX}
			cgDry = math3d.Vec3{X: dX}
			if dM > 0.05 && wM > dM {
				dryMassKg = dM
				fuelKg = wM - dM
				massKg = wM
			}
		}
	}

	// Coupled propulsion thrust (strictly zero on unpowered blank vehicles).
	unpowered := isUnpoweredModel(cur, c.ActiveRefID, c.LiveHardware)
	maxThrustN := 0.0
	densityExp := 0.70
	tauSpool := 0.18
	tsfc := 1.8e-5
	if !unpowered {
		if c.LiveProp.NetThrustKN > 0 && isFiniteApp(c.LiveProp.NetThrustKN) {
			maxThrustN = c.LiveProp.NetThrustKN * 1000.0
		}
		if hwThrustN := c.LiveHWDeltas.TotalThrustSLkN * 1000.0; hwThrustN > maxThrustN && isFiniteApp(hwThrustN) {
			maxThrustN = hwThrustN
		}
		if c.LiveHardware != nil {
			hwDirectN := 0.0
			for _, it := range c.LiveHardware.Items {
				if it.ThrustSLkN > 0 {
					hwDirectN += it.ThrustSLkN * 1000.0 * float64(it.InstanceCount())
				}
			}
			if hwDirectN > maxThrustN {
				maxThrustN = hwDirectN
			}
		}
		if cur != nil && len(cur.Propulsion) > 0 {
			specThrustN := 0.0
			for _, ps := range cur.Propulsion {
				cnt := ps.Count
				if cnt < 1 {
					cnt = 1
				}
				if ps.MaxThrustN > 0 {
					specThrustN += ps.MaxThrustN * float64(cnt)
				}
				if strings.EqualFold(ps.Type, "rocket") {
					densityExp = 0.0
					tauSpool = 0.04
					if ps.IspS > 10.0 {
						tsfc = 1.0 / (ps.IspS * sim6dof.G0)
					} else {
						tsfc = 4.5e-4
					}
				} else if strings.Contains(strings.ToLower(ps.Type), "electric") {
					tauSpool = 0.05
				}
			}
			if specThrustN > maxThrustN {
				maxThrustN = specThrustN
			}
		}
	}
	if isRocket && !unpowered {
		hasExplicitRocket := false
		if cur != nil {
			for _, ps := range cur.Propulsion {
				if strings.EqualFold(ps.Type, "rocket") {
					hasExplicitRocket = true
					break
				}
			}
		}
		if !hasExplicitRocket {
			densityExp = 0.0
			tauSpool = 0.04
			tsfc = 4.5e-4
			if maxThrustN < 3.5*massKg*sim6dof.G0 {
				maxThrustN = 4.5 * massKg * sim6dof.G0
			}
			if fuelKg <= 0 {
				fuelKg = 0.25 * massKg
				dryMassKg = massKg - fuelKg
			}
		}
	}
	if !isFiniteApp(maxThrustN) || maxThrustN < 0 {
		maxThrustN = 0
	}

	// Build geometry-derived AeroDB (honoring explicit LiveAero overrides when present).
	var adb *db.AeroDB
	if c.LiveAero.CLAlpha >= 1.5 && c.LiveAero.CLAlpha <= 9.0 && isFiniteApp(c.LiveAero.CLAlpha) {
		cd0 := c.LiveAero.CD0Total
		if !isFiniteApp(cd0) || cd0 < 0.008 || cd0 > 0.25 {
			cd0 = 0.022
		}
		oswaldE := c.LiveAero.OswaldE
		if !isFiniteApp(oswaldE) || oswaldE < 0.35 || oswaldE > 0.99 {
			oswaldE = 0.80
		}
		cmAlpha := c.LiveAero.CmAlpha
		if !isFiniteApp(cmAlpha) || cmAlpha >= -0.05 {
			cmAlpha = -0.45
			if sm := c.LiveAero.StaticMarginPct / 100.0; isFiniteApp(sm) && sm > 0.03 && sm < 0.40 {
				cmAlpha = clampF64App(-sm*c.LiveAero.CLAlpha, -0.95, -0.20)
			}
		}
		adb, _ = sim6dof.BuildParametricAeroDB(sim6dof.ParametricAeroSpec{
			Ref: aero.RefGeometry{
				SRef:   ref.SRef,
				BRef:   ref.BRef,
				CRef:   ref.CRef,
				MRCCAD: ref.MRCCAD,
			},
			CL0:           0.06,
			CLAlpha:       c.LiveAero.CLAlpha,
			CD0:           cd0,
			OswaldE:       oswaldE,
			Cm0:           c.LiveAero.Cm0,
			CmAlpha:       cmAlpha,
			CnBeta:        c.LiveAero.CnBeta,
			ClBeta:        c.LiveAero.ClBeta,
			AlphaStallRad: 20.0 * math.Pi / 180.0,
		})
	} else if cur != nil {
		adb, _ = sim6dof.BuildGeometryAeroDB(context.Background(), cur, 1500.0)
	}
	if adb == nil {
		adb, _ = sim6dof.BuildParametricAeroDB(sim6dof.ParametricAeroSpec{
			Ref: aero.RefGeometry{SRef: ref.SRef, BRef: ref.BRef, CRef: ref.CRef, MRCCAD: ref.MRCCAD},
		})
	}

	padCfg := c.LiveFly.RocketPadCfg
	if !padCfg.Enabled && mode == "rocket_pad" {
		padCfg = sim6dof.ExtractRocketPadConfig(cur, 12.0, 88.0, 0.0)
	} else if mode == "rocket_pad" {
		padCfg.Enabled = true
		padCfg = padCfg.Sanitize()
	}

	fMode := sim6dof.ModeAircraft
	if mode == "rocket_pad" {
		fMode = sim6dof.ModeRocketPad
	}

	sim, _ := sim6dof.NewSimulator(sim6dof.Config{
		Mode:   fMode,
		AeroDB: adb,
		Mass: sim6dof.MassInertia{
			DryMassKg:  dryMassKg,
			FuelMassKg: fuelKg,
			Ixx:        ixx,
			Iyy:        iyy,
			Izz:        izz,
			Ixz:        ixz,
			CGWetCAD:   cgWet,
			CGDryCAD:   cgDry,
		},
		Propulsion: sim6dof.PropulsionConfig{
			MaxThrustSLN:    maxThrustN,
			BoostMultiplier: 1.42,
			TauSpoolS:       tauSpool,
			DensityExponent: densityExp,
			MachThrustCoeff: 0.12,
			TSFCKgPerNs:     tsfc,
			AvailScale:      1.0,
		},
		RocketPad:     padCfg,
		GroundContact: true,
	})
	if c.LiveFly.Gamepad != nil {
		sim.SetInputSource(c.LiveFly.Gamepad)
	}
	return sim, adb, ref, dryMassKg + fuelKg, dryMassKg, fuelKg, cgWet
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

func isFiniteApp(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
