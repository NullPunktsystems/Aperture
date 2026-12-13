package app

import (
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"math"
	"strings"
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
	FuelKg      float64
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
	savedCam      camera.State
	hasSavedCam   bool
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

	// Compute a steady level-flight trim point (alphaTrim, Cm0 decalage, and trim thrust/PLA)
	// so neutral stick (de = 0) holds 1g unaccelerated level flight instead of nose-diving.
	cruiseAltM := altM
	cruiseTAS := tasMS
	if mode != "airborne" || cruiseTAS <= 20.0 {
		cruiseAltM = 1500.0
		cruiseTAS = 185.0
	}
	atmoCruise := flight.StandardAtmo{}.Sample(cruiseAltM)
	weightN := ac6.MassKg * 9.80665
	// Ensure airborne spawn speed stays comfortably above stall speed for high wing-loading designs.
	vMinSafe := math.Sqrt((2.0 * weightN) / math.Max(atmoCruise.Rho*aeroM.ref.SRef*0.65, 1.0))
	if mode == "airborne" && vMinSafe > cruiseTAS {
		cruiseTAS = clampF64App(vMinSafe, cruiseTAS, 320.0)
		tasMS = cruiseTAS
	}
	qCruise := 0.5 * atmoCruise.Rho * cruiseTAS * cruiseTAS
	qSCruise := math.Max(qCruise*aeroM.ref.SRef, 1.0)
	cruiseAlpha := 0.03
	for iter := 0; iter < 8; iter++ {
		cl := aeroM.cl0 + aeroM.clAlpha*cruiseAlpha
		cd := aeroM.cd0 + aeroM.kInd*cl*cl
		clNeed := weightN/qSCruise - cd*math.Tan(cruiseAlpha)
		cruiseAlpha = clampF64App((clNeed-aeroM.cl0)/math.Max(aeroM.clAlpha, 1.5), -0.05, 0.16)
	}
	// Horizontal-tail trim decalage so Cm(cruiseAlpha, de=0) == 0 identically.
	aeroM.cm0 = -aeroM.cmAlpha * cruiseAlpha

	alphaTrim := 0.0
	initThrustN := 0.0
	if mode == "airborne" && tasMS > 20.0 {
		alphaTrim = cruiseAlpha
		if propM.maxMilThrustN > 1e-3 {
			clTrim := aeroM.cl0 + aeroM.clAlpha*alphaTrim
			cdTrim := aeroM.cd0 + aeroM.kInd*clTrim*clTrim
			tNeed := (qSCruise * cdTrim) / math.Max(math.Cos(alphaTrim), 0.5)
			machCruise := tasMS / math.Max(atmoCruise.SpeedOfSound, 1.0)
			sigmaCruise := clampF64App(atmoCruise.Rho/1.225, 0.12, 1.15)
			machFactor := 1.0 + 0.12*clampF64App(machCruise, 0, 1.6)
			milThrustAtFlight := propM.maxMilThrustN * math.Pow(sigmaCruise, 0.7) * machFactor
			throttle = clampF64App(tNeed/math.Max(milThrustAtFlight, 1.0), 0.02, 1.0)
			initThrustN = math.Min(tNeed, milThrustAtFlight)
		} else {
			throttle = 0.0
			initThrustN = 0.0
		}
	} else if propM.maxMilThrustN <= 1e-3 {
		throttle = 0.0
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
	c.LiveFly.baseMassKg = ac6.MassKg
	c.LiveFly.dryMassKg = math.Max(1.0, ac6.MassKg-fuelKg)
	c.LiveFly.baseCGCAD = ac6.CGCAD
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
	c.LiveFly.State = flight.State6DOF{
		TimeS:     0,
		LatRad:    0,
		LonRad:    0,
		AltM:      altM,
		VelBody:   vBody,
		OmegaBody: math3d.Vec3{},
		Quat:      qInit,
	}
	c.updateLiveFlyTelemetryLocked(initThrustN, 0)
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

	// Coupled mass & inertia from LiveMass + LiveHWMass + explicit Model.MassItems.
	massKg := c.LiveMass.MassKg
	if c.LiveHWMass.TotalMassKg > massKg {
		massKg = c.LiveHWMass.TotalMassKg
	}
	modelFuelKg := 0.0
	if cur != nil && len(cur.MassItems) > 0 {
		modelMass := 0.0
		for _, mi := range cur.MassItems {
			if mi.MassKg > 0 && !math.IsNaN(mi.MassKg) && !math.IsInf(mi.MassKg, 0) {
				modelMass += mi.MassKg
				if strings.EqualFold(strings.TrimSpace(mi.Category), "fuel") {
					modelFuelKg += mi.MassKg
				}
			}
			if mi.FuelMassKg > 0 && !math.IsNaN(mi.FuelMassKg) && !math.IsInf(mi.FuelMassKg, 0) {
				modelMass += mi.FuelMassKg
				modelFuelKg += mi.FuelMassKg
			}
		}
		if modelMass > massKg {
			massKg = modelMass
		}
	}
	if (massKg <= 0 || math.IsNaN(massKg) || math.IsInf(massKg, 0)) && cur != nil {
		hwMass := hardware.ComputeBuiltUpMass(cur, c.LiveHardware, "")
		if hwMass.TotalMassKg > 0 && !math.IsNaN(hwMass.TotalMassKg) && !math.IsInf(hwMass.TotalMassKg, 0) {
			massKg = hwMass.TotalMassKg
		}
		if hwMass.FuelMassKg > modelFuelKg && !math.IsNaN(hwMass.FuelMassKg) && !math.IsInf(hwMass.FuelMassKg, 0) {
			modelFuelKg = hwMass.FuelMassKg
		}
	}
	if massKg < 1.0 || math.IsNaN(massKg) || math.IsInf(massKg, 0) {
		massKg = 1.0
	}

	ixx := math.Max(c.LiveMass.I.At(0, 0), math.Max(massKg*ref.BRef*ref.BRef*0.022, 1.0))
	iyy := math.Max(c.LiveMass.I.At(1, 1), math.Max(massKg*ref.CRef*ref.CRef*0.35, 1.0))
	izz := math.Max(c.LiveMass.I.At(2, 2), math.Max(ixx+iyy*0.85, 1.0))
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

	// Aerodynamic parameters from LiveAero with safe finite bounds.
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

	// Coupled propulsion thrust strictly from real model propulsion, placed engine
	// hardware, or LiveProp (never synthesizing a fake jet fallback on unpowered craft).
	unpowered := isUnpoweredModel(cur, c.ActiveRefID, c.LiveHardware)
	maxThrustN := 0.0
	if !unpowered {
		if c.LiveProp.NetThrustKN > 0 && !math.IsNaN(c.LiveProp.NetThrustKN) && !math.IsInf(c.LiveProp.NetThrustKN, 0) {
			maxThrustN = c.LiveProp.NetThrustKN * 1000.0
		}
		if hwThrustN := c.LiveHWDeltas.TotalThrustSLkN * 1000.0; hwThrustN > maxThrustN && !math.IsNaN(hwThrustN) && !math.IsInf(hwThrustN, 0) {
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
			}
			if specThrustN > maxThrustN {
				maxThrustN = specThrustN
			}
		}
	}
	if math.IsNaN(maxThrustN) || math.IsInf(maxThrustN, 0) || maxThrustN < 0 {
		maxThrustN = 0
	}

	// Actual fuel mass from hardware fuel tanks, LiveMass, or model fuel MassItems (0 if unpowered/no fuel).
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
	if math.IsNaN(fuelKg) || math.IsInf(fuelKg, 0) || fuelKg < 0 {
		fuelKg = 0
	}

	cmAlpha := -0.45
	if sm := c.LiveAero.StaticMarginPct / 100.0; !math.IsNaN(sm) && !math.IsInf(sm, 0) && sm > 0.03 && sm < 0.35 {
		cmAlpha = clampF64App(-sm*clAlpha, -0.85, -0.22)
	}

	aeroM := &liveFlyAeroModel{
		ref:     ref,
		cl0:     0.06,
		clAlpha: clAlpha,
		cd0:     cd0,
		kInd:    1.0 / (math.Pi * ar * oswaldE),
		cmAlpha: cmAlpha,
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
