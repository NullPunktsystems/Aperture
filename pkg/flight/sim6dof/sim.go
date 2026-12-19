package sim6dof

import (
	"errors"
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// Simulator executes fixed-timestep 60 Hz sub-stepped RK4 6-DOF rigid-body flight
// and vertical rocket launch simulation with thread-safe telemetry snapshots.
type Simulator struct {
	mu       sync.RWMutex
	cfg      Config
	state    State
	snap     TelemetrySnapshot
	inputSrc InputSource
	lastCmd  ControlCommand
	accumS   float64

	// Preallocated hot-path scratch buffers (0 heap allocs during RK4 steps).
	aeroQ   db.AeroQuery
	aeroC   db.AeroCoeffs
	onsetQ  db.AeroQuery
	onsetC  db.AeroCoeffs
	lastCL  float64
	lastCD  float64
	lastCY  float64
	lastCl  float64
	lastCm  float64
	lastCn  float64
	lastNx  float64
	lastNy  float64
	lastNz  float64
	lastCmdT float64
	lastSM  float64
	lastDep bool
}

type rk4Deriv struct {
	posDot    math3d.Vec3
	velDot    math3d.Vec3
	omegaDot  math3d.Vec3
	quatDot   math3d.Quat
	thrustDot float64
	fuelDot   float64
	battDot   float64
}

// NewSimulator validates cfg and constructs a ready-to-step 60 Hz 6-DOF Simulator.
func NewSimulator(cfg Config) (*Simulator, error) {
	if cfg.Mode == "" {
		if cfg.RocketPad.Enabled {
			cfg.Mode = ModeRocketPad
		} else {
			cfg.Mode = ModeAircraft
		}
	}
	if cfg.Mode == ModeAircraft && cfg.AeroDB == nil {
		adb, err := BuildParametricAeroDB(ParametricAeroSpec{})
		if err != nil {
			return nil, err
		}
		cfg.AeroDB = adb
	}
	if cfg.Atmo == nil {
		cfg.Atmo = atmo.DefaultISA()
	}
	if cfg.Substeps < 1 {
		cfg.Substeps = DefaultSubsteps
	} else if cfg.Substeps > 32 {
		cfg.Substeps = 32
	}
	cfg.Mass = cfg.Mass.Sanitize()
	cfg.Propulsion = cfg.Propulsion.Sanitize()
	cfg.RocketPad = cfg.RocketPad.Sanitize()
	cfg.WindNED = sanitizeVec3(cfg.WindNED)

	defaultStall := 15.0 * math.Pi / 180.0
	defaultAR := 6.5
	if cfg.AeroDB != nil {
		if cfg.AeroDB.AlphaStallRad > 0.05 {
			defaultStall = cfg.AeroDB.AlphaStallRad
		}
		if cfg.AeroDB.Ref.SRef > 0.01 && cfg.AeroDB.Ref.BRef > 0.05 {
			defaultAR = (cfg.AeroDB.Ref.BRef * cfg.AeroDB.Ref.BRef) / cfg.AeroDB.Ref.SRef
		}
	}
	cfg.Stall = cfg.Stall.Sanitize(defaultStall, defaultAR)

	if !isFinite(cfg.MaxElevatorRad) || cfg.MaxElevatorRad <= 0 {
		cfg.MaxElevatorRad = 25.0 * math.Pi / 180.0
	}
	if !isFinite(cfg.MaxAileronRad) || cfg.MaxAileronRad <= 0 {
		cfg.MaxAileronRad = 25.0 * math.Pi / 180.0
	}
	if !isFinite(cfg.MaxRudderRad) || cfg.MaxRudderRad <= 0 {
		cfg.MaxRudderRad = 30.0 * math.Pi / 180.0
	}
	if !isFinite(cfg.MaxFlapRad) || cfg.MaxFlapRad <= 0 {
		cfg.MaxFlapRad = 35.0 * math.Pi / 180.0
	}
	if !isFinite(cfg.MaxSpeedbrakeRad) || cfg.MaxSpeedbrakeRad <= 0 {
		cfg.MaxSpeedbrakeRad = 60.0 * math.Pi / 180.0
	}
	if !isFinite(cfg.CmTrimBias) {
		cfg.CmTrimBias = 0
	}

	sim := &Simulator{cfg: cfg}
	if cfg.Mode == ModeRocketPad {
		sim.ResetRocketPad()
	} else {
		sim.ResetState(State{
			PosNED:     math3d.Vec3{Z: -1000.0},
			VelBody:    math3d.Vec3{X: 60.0},
			Quat:       math3d.IdentityQuat(),
			FuelMassKg: cfg.Mass.FuelMassKg,
			BatteryWh:  cfg.Mass.BatteryWh,
		})
	}
	return sim, nil
}

// SetInputSource attaches or replaces an external MouseYokeSource / GamepadSource.
func (s *Simulator) SetInputSource(src InputSource) {
	s.mu.Lock()
	s.inputSrc = src
	s.mu.Unlock()
}

// SetPropulsionAvailability updates live engine availability and flameout state.
func (s *Simulator) SetPropulsionAvailability(availScale float64, flameout bool) {
	s.mu.Lock()
	avail := clamp(availScale, 0, 1)
	s.cfg.Propulsion.AvailScale = avail
	s.cfg.Propulsion.Flameout = flameout || avail <= 0
	if s.cfg.Propulsion.Flameout {
		s.state.ThrustN = 0
	}
	s.mu.Unlock()
}

// SetMassAndCGOverride updates runtime wet mass/CG when coupled to external fluid networks.
func (s *Simulator) SetMassAndCGOverride(dryMassKg, remFuelKg float64, cgCAD math3d.Vec3) {
	s.mu.Lock()
	if isFinite(dryMassKg) && dryMassKg > 0.05 {
		s.cfg.Mass.DryMassKg = dryMassKg
	}
	if isFinite(remFuelKg) && remFuelKg >= 0 {
		s.state.FuelMassKg = remFuelKg
		if remFuelKg > s.cfg.Mass.FuelMassKg {
			s.cfg.Mass.FuelMassKg = remFuelKg
		}
	}
	if isFiniteVec3(cgCAD) {
		s.cfg.Mass.CGWetCAD = cgCAD
		s.cfg.Mass.CGDryCAD = cgCAD
	}
	s.mu.Unlock()
}

// ConfigSnapshot returns a copy of the active simulation configuration.
func (s *Simulator) ConfigSnapshot() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// StateSnapshot returns a copy of the integrated 6-DOF state vector.
func (s *Simulator) StateSnapshot() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

// Snapshot returns an immutable thread-safe telemetry readout.
func (s *Simulator) Snapshot() TelemetrySnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snap
}

// ResetState initializes the simulator to st with NaN/Inf sanitization.
func (s *Simulator) ResetState(st State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = s.sanitizeStateLocked(st)
	s.accumS = 0
	_ = s.evaluateDerivLocked(&s.state, s.lastCmd)
	s.updateSnapshotLocked()
}

// ResetRocketPad places the vehicle at rest on the launch pad rail along (ElevationDeg, AzimuthDeg).
func (s *Simulator) ResetRocketPad() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Mode = ModeRocketPad
	s.cfg.RocketPad.Enabled = true
	s.cfg.RocketPad = s.cfg.RocketPad.Sanitize()

	elRad := s.cfg.RocketPad.ElevationDeg * math.Pi / 180.0
	azRad := s.cfg.RocketPad.AzimuthDeg * math.Pi / 180.0
	qRail := EulerToQuatFRD(0, elRad, azRad)

	s.state = State{
		TimeS:      0,
		PosNED:     math3d.Vec3{X: 0, Y: 0, Z: -s.cfg.RocketPad.PadAltM},
		VelBody:    math3d.Vec3{},
		OmegaBody:  math3d.Vec3{},
		Quat:       qRail,
		ThrustN:    0,
		FuelMassKg: s.cfg.Mass.FuelMassKg,
		BatteryWh:  s.cfg.Mass.BatteryWh,
		OnGround:   true,
		OnPadRail:  true,
		RailDistM:  0,
		MaxAltM:    s.cfg.RocketPad.PadAltM,
	}
	s.accumS = 0
	s.lastCmd = ControlCommand{LaunchTrigger: true, Throttle: 1.0}
	s.updateSnapshotLocked()
}

// TrimLevelFlight solves 1g steady horizontal flight trim at (altM, tasMS) and initializes
// attitude, velocity, propulsion spool state, and pitch moment trim decalage so neutral
// stick holds steady level flight.
func (s *Simulator) TrimLevelFlight(altM, tasMS float64) (ControlCommand, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.AeroDB == nil {
		return ControlCommand{}, errors.New("sim6dof: cannot trim without AeroDB")
	}
	if !isFinite(altM) || altM < 0 {
		altM = 1000.0
	}
	if !isFinite(tasMS) || tasMS <= 1.0 {
		return ControlCommand{}, errors.New("sim6dof: trim TAS must be > 1 m/s")
	}

	s.cfg.Mode = ModeAircraft
	atmoSt := s.cfg.Atmo.Sample(altM)
	massKg := s.cfg.Mass.DryMassKg + s.cfg.Mass.FuelMassKg
	weightN := massKg * G0
	ref := s.cfg.AeroDB.Ref
	qbar := 0.5 * atmoSt.Rho * tasMS * tasMS
	qS := math.Max(qbar*ref.SRef, 1e-3)
	mach := tasMS / math.Max(atmoSt.SpeedOfSound, 1.0)
	re := atmoSt.Rho * tasMS * ref.CRef / math.Max(atmoSt.Mu, 1e-9)

	// Ensure TAS stays safely above stall if requested TAS is below V_stall.
	aStall := s.cfg.Stall.AlphaStallRad
	var cMax db.AeroCoeffs
	_ = s.cfg.AeroDB.Lookup(&db.AeroQuery{Mach: mach, Alpha: 0.85 * aStall, Re: re}, &cMax)
	clSafe := math.Max(cMax.CL, 0.55)
	vMinSafe := math.Sqrt((2.0 * weightN) / math.Max(atmoSt.Rho*ref.SRef*clSafe, 1e-3))
	if tasMS < vMinSafe {
		tasMS = clamp(vMinSafe, tasMS, 340.0)
		qbar = 0.5 * atmoSt.Rho * tasMS * tasMS
		qS = math.Max(qbar*ref.SRef, 1e-3)
		mach = tasMS / math.Max(atmoSt.SpeedOfSound, 1.0)
		re = atmoSt.Rho * tasMS * ref.CRef / math.Max(atmoSt.Mu, 1e-9)
	}
	// If requested TAS exceeds maximum thrust-sustainable level speed, reduce TAS into
	// the aircraft's sustainable cruise envelope while keeping TAS >= vMinSafe.
	if s.cfg.Propulsion.MaxThrustSLN > 1e-3 && !s.cfg.Propulsion.Flameout {
		var c0 db.AeroCoeffs
		_ = s.cfg.AeroDB.Lookup(&db.AeroQuery{Mach: mach, Alpha: 0.03, Re: re, HeightAGL: altM}, &c0)
		cdMin := math.Max(c0.CD, 0.015)
		fullDry := s.commandedThrustAtPLALocked(1.0, atmoSt, mach, s.cfg.Mass.FuelMassKg, s.cfg.Mass.BatteryWh, 0)
		if fullDry > 1e-3 {
			vMaxSust := math.Sqrt((2.0 * 0.88 * fullDry) / math.Max(atmoSt.Rho*ref.SRef*cdMin, 1e-4))
			if tasMS > vMaxSust && vMaxSust > vMinSafe*1.05 {
				tasMS = vMaxSust
				qbar = 0.5 * atmoSt.Rho * tasMS * tasMS
				qS = math.Max(qbar*ref.SRef, 1e-3)
				mach = tasMS / math.Max(atmoSt.SpeedOfSound, 1.0)
				re = atmoSt.Rho * tasMS * ref.CRef / math.Max(atmoSt.Mu, 1e-9)
			}
		}
	}

	// Solve alpha & thrust T such that vertical NED force = 0 and horizontal NED force = 0:
	// With pitch theta = alpha and thrust along ThrustAxisBody (~ +X_b):
	// Upward force: L + T_x*sin(alpha) - T_z*cos(alpha) = W
	// Forward force: T_x*cos(alpha) + T_z*sin(alpha) - D = 0
	txDir := s.cfg.Propulsion.ThrustAxisBody.X
	if txDir < 0.1 {
		txDir = 1.0
	}
	alpha := 0.03
	thrustNeed := 0.0
	for iter := 0; iter < 20; iter++ {
		var c0, c1 db.AeroCoeffs
		_ = s.cfg.AeroDB.Lookup(&db.AeroQuery{Mach: mach, Alpha: alpha, Re: re, HeightAGL: altM}, &c0)
		_ = s.cfg.AeroDB.Lookup(&db.AeroQuery{Mach: mach, Alpha: alpha + 1e-3, Re: re, HeightAGL: altM}, &c1)
		cl, cd := c0.CL, math.Max(c0.CD, 1e-4)
		dCL := (c1.CL - c0.CL) / 1e-3
		if math.Abs(dCL) < 0.5 {
			dCL = 4.0
		}
		if s.cfg.Propulsion.MaxThrustSLN > 1e-3 && !s.cfg.Propulsion.Flameout {
			thrustNeed = math.Max(0, (qS*cd)/math.Max(txDir*math.Cos(alpha), 0.25))
		} else {
			thrustNeed = 0
		}
		fVert := qS*cl + thrustNeed*txDir*math.Sin(alpha) - weightN
		dfVert := qS*dCL + thrustNeed*txDir*math.Cos(alpha)
		alpha = clamp(alpha-fVert/math.Max(dfVert, 1.0), -0.15, 0.85*aStall)
		if math.Abs(fVert) < 1e-4 {
			break
		}
	}

	// Compute throttle setting for thrustNeed at (altM, mach).
	throttle := 0.0
	initThrust := 0.0
	if s.cfg.Propulsion.MaxThrustSLN > 1e-3 && thrustNeed > 0 {
		fullDry := s.commandedThrustAtPLALocked(1.0, atmoSt, mach, s.cfg.Mass.FuelMassKg, s.cfg.Mass.BatteryWh, 0)
		if fullDry > 1e-3 {
			if thrustNeed <= fullDry {
				throttle = clamp(thrustNeed/fullDry, 0.0, 1.0)
				initThrust = thrustNeed
			} else if s.cfg.Propulsion.BoostMultiplier > 1.001 {
				maxBoost := fullDry * s.cfg.Propulsion.BoostMultiplier
				abFrac := clamp((thrustNeed-fullDry)/math.Max(maxBoost-fullDry, 1.0), 0, 1)
				throttle = 1.0 + 0.15*abFrac
				initThrust = math.Min(thrustNeed, maxBoost)
			} else {
				throttle = 1.0
				initThrust = fullDry
			}
		}
	}

	// Set CmTrimBias so total pitching moment about current CG vanishes at neutral stick (Pitch=0).
	s.cfg.CmTrimBias = 0
	cgCAD := s.cfg.Mass.CurrentCGCAD(s.cfg.Mass.FuelMassKg)
	var cTrim db.AeroCoeffs
	_ = s.cfg.AeroDB.Lookup(&db.AeroQuery{Mach: mach, Alpha: alpha, Re: re, HeightAGL: altM}, &cTrim)
	fAero := math3d.Vec3{X: qS * cTrim.CX, Y: qS * cTrim.CYBody, Z: qS * cTrim.CZ}
	rMRC := coord.CADToBodyPoint(ref.MRCCAD, cgCAD)
	mTransferY := rMRC.Cross(fAero).Y
	mPropY := s.cfg.Propulsion.ThrustOffsetBody.Cross(s.cfg.Propulsion.ThrustAxisBody.Scale(initThrust)).Y
	s.cfg.CmTrimBias = -(cTrim.Cm + (mTransferY+mPropY)/math.Max(qS*ref.CRef, 1e-3))

	qInit := EulerToQuatFRD(0, alpha, 0)
	vBody := math3d.Vec3{
		X: tasMS * math.Cos(alpha),
		Y: 0,
		Z: tasMS * math.Sin(alpha),
	}
	cmd := ControlCommand{Throttle: throttle}
	s.lastCmd = cmd
	s.state = State{
		TimeS:      0,
		PosNED:     math3d.Vec3{X: 0, Y: 0, Z: -altM},
		VelBody:    vBody,
		OmegaBody:  math3d.Vec3{},
		Quat:       qInit,
		ThrustN:    initThrust,
		FuelMassKg: s.cfg.Mass.FuelMassKg,
		BatteryWh:  s.cfg.Mass.BatteryWh,
		OnGround:   altM <= 0.05,
		MaxAltM:    altM,
	}
	s.accumS = 0
	_ = s.evaluateDerivLocked(&s.state, cmd)
	s.updateSnapshotLocked()
	return cmd, nil
}

// Step60Hz advances the simulation by exactly one 60 Hz frame (dt = 1/60 s) using sub-stepped RK4.
func (s *Simulator) Step60Hz(cmd ControlCommand) TelemetrySnapshot {
	return s.StepFixed(cmd, NominalDt)
}

// StepInput60Hz samples the attached InputSource at 60 Hz and advances one frame.
func (s *Simulator) StepInput60Hz() TelemetrySnapshot {
	s.mu.RLock()
	src := s.inputSrc
	fallback := s.lastCmd
	s.mu.RUnlock()

	cmd := fallback
	if src != nil {
		cmd = src.Sample(NominalDt)
	}
	return s.StepFixed(cmd, NominalDt)
}

// StepRealTime accumulates elapsed wall-clock dt and executes fixed 60 Hz ticks
// (capped at 4 catch-up frames to prevent spiral-of-death stalls).
func (s *Simulator) StepRealTime(dt float64, cmd *ControlCommand) TelemetrySnapshot {
	if !isFinite(dt) || dt <= 0 {
		return s.Snapshot()
	}
	if dt > 4.0*NominalDt {
		dt = 4.0 * NominalDt
	}
	s.mu.Lock()
	s.accumS += dt
	src := s.inputSrc
	for s.accumS >= NominalDt-1e-9 {
		var c ControlCommand
		if cmd != nil {
			c = cmd.Sanitize()
		} else if src != nil {
			c = src.Sample(NominalDt)
		} else {
			c = s.lastCmd
		}
		s.stepFixedLocked(c, NominalDt)
		s.accumS -= NominalDt
	}
	if s.accumS < 0 {
		s.accumS = 0
	}
	snap := s.snap
	s.mu.Unlock()
	return snap
}

// StepFixed advances the simulation by dt seconds using cfg.Substeps RK4 substeps.
func (s *Simulator) StepFixed(cmd ControlCommand, dt float64) TelemetrySnapshot {
	if !isFinite(dt) || dt <= 0 {
		dt = NominalDt
	}
	if dt > 0.1 {
		dt = 0.1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stepFixedLocked(cmd.Sanitize(), dt)
	return s.snap
}

func (s *Simulator) stepFixedLocked(cmd ControlCommand, dt float64) {
	s.lastCmd = cmd
	s.state = s.sanitizeStateLocked(s.state)

	h := dt / float64(s.cfg.Substeps)
	for step := 0; step < s.cfg.Substeps; step++ {
		prevVUp := -s.state.Quat.RotateVec(s.state.VelBody).Z
		if s.cfg.Mode == ModeRocketPad && s.state.OnPadRail {
			s.stepRocketPadRailLocked(cmd, h)
		} else if s.cfg.Mode == ModeAircraft && s.cfg.GroundContact && s.state.AltM() <= 0.05 && s.state.OnGround {
			s.stepRunwayGroundRollLocked(cmd, h)
		} else {
			s.stepRK4SubstepLocked(cmd, h)
		}
		s.postSubstepEventsLocked(cmd, prevVUp, h)
	}
	// Refresh exact diagnostic fields at final end-of-frame state.
	if !(s.cfg.Mode == ModeAircraft && s.cfg.GroundContact && s.state.OnGround) && !(s.cfg.Mode == ModeRocketPad && s.state.OnPadRail) {
		_ = s.evaluateDerivLocked(&s.state, cmd)
	}
	s.updateSnapshotLocked()
}

func (s *Simulator) stepRK4SubstepLocked(cmd ControlCommand, h float64) {
	st0 := s.state
	st0.Quat = sanitizeQuat(st0.Quat)

	k1 := s.evaluateDerivLocked(&st0, cmd)
	st2 := advanceState(st0, k1, 0.5*h)
	k2 := s.evaluateDerivLocked(&st2, cmd)
	st3 := advanceState(st0, k2, 0.5*h)
	k3 := s.evaluateDerivLocked(&st3, cmd)
	st4 := advanceState(st0, k3, h)
	k4 := s.evaluateDerivLocked(&st4, cmd)

	c := h / 6.0
	next := st0
	next.TimeS += h
	next.PosNED = st0.PosNED.Add(k1.posDot.Add(k2.posDot.Scale(2)).Add(k3.posDot.Scale(2)).Add(k4.posDot).Scale(c))
	next.VelBody = st0.VelBody.Add(k1.velDot.Add(k2.velDot.Scale(2)).Add(k3.velDot.Scale(2)).Add(k4.velDot).Scale(c))
	next.OmegaBody = st0.OmegaBody.Add(k1.omegaDot.Add(k2.omegaDot.Scale(2)).Add(k3.omegaDot.Scale(2)).Add(k4.omegaDot).Scale(c))
	next.Quat = sanitizeQuat(math3d.Quat{
		W: st0.Quat.W + c*(k1.quatDot.W+2*k2.quatDot.W+2*k3.quatDot.W+k4.quatDot.W),
		X: st0.Quat.X + c*(k1.quatDot.X+2*k2.quatDot.X+2*k3.quatDot.X+k4.quatDot.X),
		Y: st0.Quat.Y + c*(k1.quatDot.Y+2*k2.quatDot.Y+2*k3.quatDot.Y+k4.quatDot.Y),
		Z: st0.Quat.Z + c*(k1.quatDot.Z+2*k2.quatDot.Z+2*k3.quatDot.Z+k4.quatDot.Z),
	})
	next.ThrustN = math.Max(0, st0.ThrustN+c*(k1.thrustDot+2*k2.thrustDot+2*k3.thrustDot+k4.thrustDot))
	if !s.cfg.FixedMass {
		next.FuelMassKg = math.Max(0, st0.FuelMassKg+c*(k1.fuelDot+2*k2.fuelDot+2*k3.fuelDot+k4.fuelDot))
		next.BatteryWh = math.Max(0, st0.BatteryWh+c*(k1.battDot+2*k2.battDot+2*k3.battDot+k4.battDot))
		if (s.cfg.Mass.FuelMassKg > 0 && next.FuelMassKg <= 0) ||
			(s.cfg.Mass.BatteryWh > 0 && s.cfg.Propulsion.ElecWattsPerN > 0 && next.BatteryWh <= 0) {
			next.ThrustN = 0
		}
	}
	s.state = s.sanitizeStateLocked(next)
}

func advanceState(base State, d rk4Deriv, h float64) State {
	out := base
	out.TimeS += h
	out.PosNED = base.PosNED.Add(d.posDot.Scale(h))
	out.VelBody = base.VelBody.Add(d.velDot.Scale(h))
	out.OmegaBody = base.OmegaBody.Add(d.omegaDot.Scale(h))
	out.Quat = sanitizeQuat(math3d.Quat{
		W: base.Quat.W + h*d.quatDot.W,
		X: base.Quat.X + h*d.quatDot.X,
		Y: base.Quat.Y + h*d.quatDot.Y,
		Z: base.Quat.Z + h*d.quatDot.Z,
	})
	out.ThrustN = math.Max(0, base.ThrustN+h*d.thrustDot)
	out.FuelMassKg = math.Max(0, base.FuelMassKg+h*d.fuelDot)
	out.BatteryWh = math.Max(0, base.BatteryWh+h*d.battDot)
	return out
}

func (s *Simulator) evaluateDerivLocked(st *State, cmd ControlCommand) rk4Deriv {
	qNorm := sanitizeQuat(st.Quat)
	altM := st.AltM()
	atmoSt := s.cfg.Atmo.Sample(math.Max(altM, -500.0))

	windBody := qNorm.InverseRotateVec(s.cfg.WindNED)
	vAirBody := st.VelBody.Sub(windBody)
	va, alpha, beta := coord.AeroAngles(vAirBody)
	mach := 0.0
	if atmoSt.SpeedOfSound > 1.0 {
		mach = va / atmoSt.SpeedOfSound
	}

	remFuel := st.FuelMassKg
	if s.cfg.FixedMass {
		remFuel = s.cfg.Mass.FuelMassKg
	}
	massKg := math.Max(0.05, s.cfg.Mass.DryMassKg+remFuel)
	invM := 1.0 / massKg
	cgCAD := s.cfg.Mass.CurrentCGCAD(remFuel)
	iBody, iInv := s.cfg.Mass.InertiaMatrices(massKg)

	var fAero, mAeroCG math3d.Vec3
	if s.cfg.Mode == ModeRocketPad {
		fAero, mAeroCG = s.evalRocketBarrowmanAeroLocked(st, vAirBody, va, alpha, beta, mach, altM, atmoSt, cgCAD, remFuel)
	} else {
		fAero, mAeroCG = s.evalAircraftAeroLocked(st, cmd, va, alpha, beta, mach, altM, atmoSt, cgCAD)
	}

	tCmd := s.commandedThrustLocked(st, cmd, atmoSt, mach)
	s.lastCmdT = tCmd
	thrust := math.Max(0, st.ThrustN)
	if s.cfg.Propulsion.Flameout {
		thrust = 0
		tCmd = 0
	}
	if !s.cfg.FixedMass {
		if (s.cfg.Mass.FuelMassKg > 0 && st.FuelMassKg <= 1e-7) ||
			(s.cfg.Mass.BatteryWh > 0 && s.cfg.Propulsion.ElecWattsPerN > 0 && st.BatteryWh <= 1e-7) {
			thrust = 0
			tCmd = 0
		}
	}
	qbarProp := 0.5 * atmoSt.Rho * va * va
	fProp, mProp := s.evalMultiEnginePropulsionLocked(qbarProp, thrust)

	fTotal := fAero.Add(fProp)
	mTotal := mAeroCG.Add(mProp)

	s.lastNx = (fTotal.X * invM) / G0
	s.lastNy = (fTotal.Y * invM) / G0
	s.lastNz = -(fTotal.Z * invM) / G0

	gBody := qNorm.InverseRotateVec(math3d.Vec3{Z: G0})
	velDot := fTotal.Scale(invM).Add(gBody).Sub(st.OmegaBody.Cross(st.VelBody))

	iOmega := iBody.MulVec(st.OmegaBody)
	omegaDot := iInv.MulVec(mTotal.Sub(st.OmegaBody.Cross(iOmega)))

	// If MinExitSpeedMS is set in rocket mode and rocket just cleared physical rail below exit speed,
	// hold angular acceleration zero until exit speed is reached.
	if s.cfg.Mode == ModeRocketPad && s.cfg.RocketPad.MinExitSpeedMS > 0 && va < s.cfg.RocketPad.MinExitSpeedMS && !st.Burnout {
		omegaDot = math3d.Vec3{}
	}

	qDot := qNorm.Derivative(st.OmegaBody)
	errNorm := 1.0 - st.Quat.NormSq()
	qDot.W += errNorm * qNorm.W
	qDot.X += errNorm * qNorm.X
	qDot.Y += errNorm * qNorm.Y
	qDot.Z += errNorm * qNorm.Z

	tau := math.Max(s.cfg.Propulsion.TauSpoolS, 0.004)
	thrustDot := (tCmd - thrust) / tau

	var fuelDot, battDot float64
	if !s.cfg.FixedMass && thrust > 0 {
		if s.cfg.Propulsion.TSFCKgPerNs > 0 && st.FuelMassKg > 0 {
			fuelDot = -s.cfg.Propulsion.TSFCKgPerNs * thrust
		}
		if s.cfg.Propulsion.ElecWattsPerN > 0 && st.BatteryWh > 0 {
			battDot = -(s.cfg.Propulsion.ElecWattsPerN * thrust) / 3600.0
		}
	}

	return rk4Deriv{
		posDot:    qNorm.RotateVec(st.VelBody),
		velDot:    velDot,
		omegaDot:  omegaDot,
		quatDot:   qDot,
		thrustDot: thrustDot,
		fuelDot:   fuelDot,
		battDot:   battDot,
	}
}

func (s *Simulator) evalAircraftAeroLocked(
	st *State,
	cmd ControlCommand,
	va, alpha, beta, mach, altM float64,
	atmoSt atmo.AtmoState,
	cgCAD math3d.Vec3,
) (fAero, mAeroCG math3d.Vec3) {
	adb := s.cfg.AeroDB
	if adb == nil || va <= 0.05 {
		s.lastCL, s.lastCD, s.lastCY = 0, 0, 0
		s.lastCl, s.lastCm, s.lastCn = 0, 0, 0
		s.lastDep = false
		return math3d.Vec3{}, math3d.Vec3{}
	}
	ref := adb.Ref
	inv2V := 0.5 / va
	pHat := st.OmegaBody.X * ref.BRef * inv2V
	qHat := st.OmegaBody.Y * ref.CRef * inv2V
	rHat := st.OmegaBody.Z * ref.BRef * inv2V
	re := atmoSt.Rho * va * ref.CRef / math.Max(atmoSt.Mu, 1e-9)
	qbar := 0.5 * atmoSt.Rho * va * va
	slots := s.mapControlsWithMixerZeroAlloc(cmd, qbar, alpha)

	s.aeroQ = db.AeroQuery{
		Mach:      mach,
		Alpha:     alpha,
		Beta:      beta,
		Re:        re,
		PHat:      pHat,
		QHat:      qHat,
		RHat:      rHat,
		Controls:  slots,
		HeightAGL: altM,
	}
	_ = adb.Lookup(&s.aeroQ, &s.aeroC)

	cl := s.aeroC.CL
	cd := s.aeroC.CD
	cy := s.aeroC.CY
	cRoll := s.aeroC.Cl
	cPitch := s.aeroC.Cm + s.cfg.CmTrimBias
	cYaw := s.aeroC.Cn

	// Couple Wave-5/6 runtime increments (highlift, spoilers, installation/gear drag, slipstream).
	dCL56, dCD56, dCm56, dAlphaStall56, slipQFac := s.evalWave56RuntimeIncrementsLocked(cmd, qbar, st.ThrustN)
	cl = cl*slipQFac + dCL56
	cd += dCD56
	cPitch += dCm56

	// Apply fallback flap/speedbrake/gear increments only if both AeroDB and AeroCoupling left them unset.
	if len(adb.Controls.CLDelta[model.SlotFlap]) == 0 && s.cfg.AeroCoupling.FlapDeltaCL == 0 && cmd.Flaps > 0 {
		cl += 0.50 * cmd.Flaps
		cd += 0.035 * cmd.Flaps
	}
	if len(adb.Controls.CDDelta[model.SlotSpeedbrake]) == 0 && s.cfg.AeroCoupling.SpoilerDeltaCD0 == 0 && cmd.Airbrake > 0 {
		cd += 0.095 * cmd.Airbrake
	}
	if len(adb.Controls.CDDelta[model.SlotGear]) == 0 && s.cfg.AeroCoupling.GearDeltaCD0 == 0 && cmd.Gear > 0 {
		cd += 0.025 * cmd.Gear
	}

	// Honest Post-Stall & Asymmetric Wing-Drop Departure Coupling.
	aStall := math.Max(0.08, s.cfg.Stall.AlphaStallRad+dAlphaStall56)
	s.lastDep = false
	if math.Abs(alpha) > aStall {
		aOnset := math.Copysign(aStall, alpha)
		s.onsetQ = s.aeroQ
		s.onsetQ.Alpha = aOnset
		_ = adb.Lookup(&s.onsetQ, &s.onsetC)
		clOnset := math.Abs(s.onsetC.CL)
		cdOnset := math.Max(s.onsetC.CD, 1e-3)

		cl, cd = PostStallKirchhoffViterna(alpha, aStall, clOnset, cdOnset, s.cfg.Stall.AspectRatio)

		// Post-stall nose-down restoring pitch tendency + separated wake pitch damping.
		excess := math.Abs(alpha) - aStall
		cPitch -= math.Copysign(s.cfg.Stall.PostStallPitchGain*math.Sin(math.Min(excess, 0.5*math.Pi)), alpha)

		// Differential left/right semi-span strip angles of attack drive wing-drop roll & pro-spin yaw:
		pitchCmd, rollCmd, yawCmd := cmd.EffectiveAxes()
		_ = pitchCmd
		dAlphaAsym := clamp(0.55*pHat-0.35*rHat-0.45*beta+0.30*rollCmd+0.25*yawCmd, -0.45, 0.45)
		alphaR := alpha + dAlphaAsym
		alphaL := alpha - dAlphaAsym
		clR, cdR := PostStallKirchhoffViterna(alphaR, aStall, clOnset, cdOnset, s.cfg.Stall.AspectRatio)
		clL, cdL := PostStallKirchhoffViterna(alphaL, aStall, clOnset, cdOnset, s.cfg.Stall.AspectRatio)

		pen := math.Tanh(excess / 0.10)
		// Cancel linear pre-stall roll damping degradation during stall break and apply differential wing-drop:
		dClDep := pen * s.cfg.Stall.WingDropRollGain * ((clL - clR) - 0.35*beta + 0.30*yawCmd + 0.22*rollCmd)
		dCnDep := pen * s.cfg.Stall.DepartureYawGain * ((cdR - cdL) + 0.25*yawCmd - 0.18*beta)
		// Nonlinear quadratic spin damping limits equilibrium autorotation to physical spin rates:
		spinDampRoll := -0.85 * math.Abs(pHat) * pHat
		spinDampYaw := -0.65 * math.Abs(rHat) * rHat

		cRoll += dClDep + spinDampRoll
		cYaw += dCnDep + spinDampYaw

		if math.Abs(st.OmegaBody.X) > 0.22 || math.Abs(st.OmegaBody.Z) > 0.18 || math.Abs(dClDep) > 0.015 {
			s.lastDep = true
		}
	}

	cd = math.Max(cd, 1e-4)
	// Exact Wind-to-Body FRD transformation guarantees F_aero . V_air = -q*S*CD*Va <= 0 everywhere.
	sa, ca := math.Sincos(alpha)
	sb, cb := math.Sincos(beta)
	cx := -cd*ca*cb - cy*ca*sb + cl*sa
	cyB := -cd*sb + cy*cb
	cz := -cd*sa*cb - cy*sa*sb - cl*ca

	qS := qbar * ref.SRef
	fAero = math3d.Vec3{X: qS * cx, Y: qS * cyB, Z: qS * cz}
	mMRC := math3d.Vec3{
		X: qS * ref.BRef * cRoll,
		Y: qS * ref.CRef * cPitch,
		Z: qS * ref.BRef * cYaw,
	}
	rMRCBody := coord.CADToBodyPoint(ref.MRCCAD, cgCAD)
	mAeroCG = mMRC.Add(rMRCBody.Cross(fAero))

	s.lastCL, s.lastCD, s.lastCY = cl, cd, cy
	s.lastCl, s.lastCm, s.lastCn = cRoll, cPitch, cYaw
	return fAero, mAeroCG
}
