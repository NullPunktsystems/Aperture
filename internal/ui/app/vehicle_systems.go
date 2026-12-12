package app

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Gongjang-core/pkg/controls"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fluidnet"
	gjkin "github.com/NullPunktsystems/Gongjang-core/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/powernet"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
)

// VehicleSystemsSnapshot is an immutable, race-free snapshot of the live
// closed-loop aircraft systems plant (cockpit deck, 28V electrical grid,
// fuel & hydraulic piping, twin turbofans, and articulated kinematic rig).
type VehicleSystemsSnapshot struct {
	PlantName       string
	SimTimeSec      float64
	AutoSim         bool
	ComputerOnline  bool
	TotalThrustN    float64
	FluidMassKg     float64
	FluidCG_M       [3]float64
	HydPressureBar  float64
	FuelPressureBar float64
	FuelFlowLPM     float64
	HILActive       bool
	HILSource       string
	HILFaultActive  bool
	HILFaultReason  string
	GenLEnabled     bool
	GenREnabled     bool
	CrossfeedOpen   bool
	Deck            controls.DeckSnapshot
	Power           *powernet.PowerSnapshot
	Fluid           *fluidnet.FluidSnapshot
	Kinematics      *gjkin.KinematicSnapshot
	Engines         []vehiclesim.EngineUnit
	Annunciators    []controls.Annunciator
	Gauges          []controls.GaugeReadout
	Events          []string
	ActiveFaults    []string
	LastActionMsg   string
}

func (c *Controller) initDefaultVehiclePlant() {
	plant := vehiclesim.DefaultJetSystemsPlant()
	c.vehiclePlant = plant
	c.vehicleAutoSim = true
	c.vehicleGenLOn = true
	c.vehicleGenROn = true
	c.vehicleCrossfeedOn = false
	c.vehicleExplicitCold = false
	c.vehicleLastAction = "Cold & Dark initialized"
	if snap, err := plant.Step(0.05, vehiclesim.StandardAmbientEnv(), nil); err == nil {
		c.vehiclePlantSnap = snap
	}
}

func (c *Controller) ensureVehiclePlantLocked() *vehiclesim.VehiclePlant {
	if c.vehiclePlant == nil {
		c.initDefaultVehiclePlant()
	}
	return c.vehiclePlant
}

// VehicleAutoSim reports whether continuous real-time plant stepping is enabled.
func (c *Controller) VehicleAutoSim() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	on := c.vehicleAutoSim
	c.mu.RUnlock()
	return on
}

// SetVehicleAutoSim enables or pauses continuous real-time stepping of the VehiclePlant.
func (c *Controller) SetVehicleAutoSim(on bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.vehicleAutoSim = on
	if on {
		c.vehicleLastAction = "Auto-Sim enabled"
	} else {
		c.vehicleLastAction = "Auto-Sim paused"
	}
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// VehicleSystemsSnapshot returns a thread-safe snapshot of the active VehiclePlant.
func (c *Controller) VehicleSystemsSnapshot() VehicleSystemsSnapshot {
	if c == nil {
		return VehicleSystemsSnapshot{}
	}
	c.mu.Lock()
	plant := c.ensureVehiclePlantLocked()
	snap := c.vehiclePlantSnap
	if snap == nil {
		if s, err := plant.Step(0.05, vehiclesim.StandardAmbientEnv(), nil); err == nil {
			c.vehiclePlantSnap = s
			snap = s
		}
	}
	out := VehicleSystemsSnapshot{
		PlantName:     plant.Name,
		AutoSim:       c.vehicleAutoSim,
		GenLEnabled:   c.vehicleGenLOn,
		GenREnabled:   c.vehicleGenROn,
		CrossfeedOpen: c.vehicleCrossfeedOn,
		Deck:          plant.Deck.Snapshot(),
		LastActionMsg: c.vehicleLastAction,
	}
	if len(plant.Engines) > 0 {
		out.Engines = make([]vehiclesim.EngineUnit, len(plant.Engines))
		for i, eng := range plant.Engines {
			if eng != nil {
				out.Engines[i] = *eng
			}
		}
	}
	if pipe, ok := plant.Fluid.Pipes["pipe_hyd_main"]; ok && pipe.Ruptured {
		out.ActiveFaults = append(out.ActiveFaults, "HYD_PIPE_RUPTURED")
	}
	if cab, ok := plant.Power.Cables["cable_batt_main"]; ok && cab.Severed {
		out.ActiveFaults = append(out.ActiveFaults, "MAIN_CABLE_SEVERED")
	}
	if vl, ok := plant.Fluid.Valves["valve_fuel_shutoff_l"]; ok && vl.OpenFraction < 0.05 {
		out.ActiveFaults = append(out.ActiveFaults, "FUEL_SHUTOFF")
	} else if vr, ok := plant.Fluid.Valves["valve_fuel_shutoff_r"]; ok && vr.OpenFraction < 0.05 {
		out.ActiveFaults = append(out.ActiveFaults, "FUEL_SHUTOFF")
	}

	if snap != nil {
		out.SimTimeSec = snap.TimeSec
		out.ComputerOnline = snap.ComputerOnline
		out.TotalThrustN = snap.TotalThrustN
		out.FluidMassKg = snap.FluidMassKg
		out.FluidCG_M = snap.FluidCG_M
		out.Power = snap.Power
		out.Fluid = snap.Fluid
		out.Kinematics = snap.Kinematics
		if len(snap.Annunciators) > 0 {
			out.Annunciators = append([]controls.Annunciator(nil), snap.Annunciators...)
		}
		if len(snap.Gauges) > 0 {
			out.Gauges = append([]controls.GaugeReadout(nil), snap.Gauges...)
		}
		if len(snap.Events) > 0 {
			out.Events = append([]string(nil), snap.Events...)
		}
		if snap.Fluid != nil {
			if bar, ok := snap.Fluid.NodePressuresBar["hyd_manifold"]; ok {
				out.HydPressureBar = bar
			} else if cons, ok := snap.Fluid.Consumers["cons_hyd_actuators"]; ok {
				out.HydPressureBar = cons.InletPressureBar
			}
			var fuelP float64
			var fuelPCount int
			for _, cid := range []string{"cons_eng_l", "cons_eng_r"} {
				if cons, ok := snap.Fluid.Consumers[cid]; ok {
					out.FuelFlowLPM += cons.ActualFlowLPM
					fuelP += cons.InletPressureBar
					fuelPCount++
				}
			}
			if fuelPCount > 0 {
				out.FuelPressureBar = fuelP / float64(fuelPCount)
			}
		}
	}
	if c.LiveHILCmd != nil {
		out.HILActive = out.ComputerOnline
		out.HILSource = c.LiveHILCmd.SourceApp
		if out.HILSource == "" {
			out.HILSource = "trace-hil"
		}
		out.HILFaultActive = c.LiveHILCmd.FaultActive
		out.HILFaultReason = c.LiveHILCmd.FaultKind
	}
	c.mu.Unlock()
	return out
}

// buildPlantAmbientEnvLocked computes atmospheric boundary conditions for VehiclePlant.Step.
func (c *Controller) buildPlantAmbientEnvLocked() vehiclesim.AmbientEnv {
	altM := c.PropAltM
	tasMS := 0.0
	if c.LiveFlyActive && c.LiveFly.Initialized {
		altM = c.LiveFly.State.AltM
		tasMS = c.LiveFly.Telemetry.AirspeedMS
	}
	if math.IsNaN(altM) || math.IsInf(altM, 0) || altM < 0 {
		altM = 0
	}
	atmo := flight.StandardAtmo{}.Sample(altM)
	return vehiclesim.AmbientEnv{
		TempC:            atmo.T - 273.15,
		PressureBar:      atmo.P * 1e-5,
		AirDensityKgM3:   atmo.Rho,
		WaterDensityKgM3: 1025.0,
		AltitudeM:        altM,
		TrueSpeedMS:      tasMS,
	}
}

// buildPlantHILOverrideLocked maps live incoming Trace hil-telemetry/v1 into ExternalHILOverride.
func (c *Controller) buildPlantHILOverrideLocked() *vehiclesim.ExternalHILOverride {
	if c.LiveHILCmd == nil {
		return nil
	}
	pkt := c.LiveHILCmd
	src := strings.TrimSpace(pkt.SourceApp)
	if src == "" {
		src = "trace-hil"
	}
	return &vehiclesim.ExternalHILOverride{
		Active:              true,
		Source:              src,
		ThrottleOverride:    clampF64App(pkt.Throttle, 0, 1),
		PitchOverride:       clampF64App(pkt.Elevator, -1, 1),
		RollOverride:        clampF64App(pkt.Aileron, -1, 1),
		YawOverride:         clampF64App(pkt.Rudder, -1, 1),
		BusVoltageOverrideV: c.LiveHILBusVoltV,
		FaultActive:         pkt.FaultActive,
		FaultReason:         pkt.FaultKind,
	}
}

// applyAuxSwitchesToPlantLocked applies cockpit generator disconnect and crossfeed valve states.
func (c *Controller) applyAuxSwitchesToPlantLocked(plant *vehiclesim.VehiclePlant) {
	if plant == nil {
		return
	}
	if plant.Fluid != nil {
		if v, ok := plant.Fluid.Valves["valve_crossfeed"]; ok {
			if c.vehicleCrossfeedOn {
				v.OpenFraction = 1.0
			} else {
				v.OpenFraction = 0.0
			}
		}
	}
	if plant.Power != nil {
		if g, ok := plant.Power.Generators["gen_l"]; ok && !c.vehicleGenLOn {
			g.Online = false
		}
		if g, ok := plant.Power.Generators["gen_r"]; ok && !c.vehicleGenROn {
			g.Online = false
		}
	}
}

// postStepAuxSwitchesLocked ensures generator disconnects stay enforced on generator output telemetry.
func (c *Controller) postStepAuxSwitchesLocked(plant *vehiclesim.VehiclePlant) {
	if plant == nil || plant.Power == nil {
		return
	}
	if !c.vehicleGenLOn {
		if g, ok := plant.Power.Generators["gen_l"]; ok {
			g.Online = false
			g.Active = false
			g.CurrentA = 0
			g.PowerW = 0
		}
	}
	if !c.vehicleGenROn {
		if g, ok := plant.Power.Generators["gen_r"]; ok {
			g.Online = false
			g.Active = false
			g.CurrentA = 0
			g.PowerW = 0
		}
	}
}

// mirrorPlantRigTo3DLocked mirrors solved VehiclePlant kinematic joint angles into
// Controller's 3D Vulkan moving-part fields and reports whether a scene rebuild is needed.
func (c *Controller) mirrorPlantRigTo3DLocked(snap *vehiclesim.VehicleSnapshot) bool {
	if snap == nil || snap.Kinematics == nil {
		return false
	}
	var (
		flapSum, flapN     float64
		ailVal             float64
		hasAil             bool
		canardSum, canardN float64
		rudSum, rudN       float64
		tvcSum, tvcN       float64
		canopyDeg          float64
		hasCanopy          bool
		gearDeg            float64
		hasGear            bool
		rotorDeg           float64
		hasRotor           bool
	)
	for _, js := range snap.Kinematics.Joints {
		switch js.ID {
		case "flap_l", "flap_r":
			flapSum += js.AngleDeg
			flapN++
		case "aileron_l":
			ailVal = js.AngleDeg
			hasAil = true
		case "canard_l", "canard_r":
			canardSum += js.AngleDeg
			canardN++
		case "rudder_l", "rudder_r":
			rudSum += js.AngleDeg
			rudN++
		case "tvc_nozzle_l", "tvc_nozzle_r":
			tvcSum += js.AngleDeg
			tvcN++
		case "canopy":
			canopyDeg = js.AngleDeg
			hasCanopy = true
		case "gear_nose_retract":
			gearDeg = js.AngleDeg
			hasGear = true
		case "fan_rotor_l":
			rotorDeg = js.SpinPhaseDeg
			hasRotor = true
		}
	}

	changed := false
	const eps = 0.15
	if flapN > 0 {
		v := flapSum / flapN
		if math.Abs(v-c.FlapDeg) > eps {
			c.FlapDeg = v
			changed = true
		}
	}
	if hasAil && math.Abs(ailVal-c.AileronDeg) > eps {
		c.AileronDeg = ailVal
		changed = true
	}
	if canardN > 0 {
		v := canardSum / canardN
		if math.Abs(v-c.ElevatorDeg) > eps {
			c.ElevatorDeg = v
			changed = true
		}
	}
	if rudN > 0 {
		v := rudSum / rudN
		if math.Abs(v-c.RudderDeg) > eps {
			c.RudderDeg = v
			changed = true
		}
	}
	if tvcN > 0 {
		v := tvcSum / tvcN
		if math.Abs(v-c.TVCPitchDeg) > eps {
			c.TVCPitchDeg = v
			changed = true
		}
	}
	if hasCanopy && math.Abs(canopyDeg-c.CanopyDeg) > eps {
		c.CanopyDeg = canopyDeg
		changed = true
	}
	if hasGear {
		// gear_nose_retract: 0 deg = deployed (GearDeploy01=1), 90 deg = retracted (GearDeploy01=0)
		dep := clamp01F64(1.0 - gearDeg/90.0)
		if math.Abs(dep-c.GearDeploy01) > 0.005 {
			c.GearDeploy01 = dep
			changed = true
		}
	}
	if hasRotor && math.Abs(rotorDeg-c.RotorSpinDeg) > 1.0 {
		c.RotorSpinDeg = rotorDeg
		changed = true
	}
	return changed
}

// StepVehiclePlant advances the live closed-loop VehiclePlant by dt seconds,
// applies any live Trace HIL override, and mirrors articulated joint angles
// into the 3D Vulkan moving-part scene.
func (c *Controller) StepVehiclePlant(dt float64) (*vehiclesim.VehicleSnapshot, error) {
	if c == nil {
		return nil, fmt.Errorf("controller is nil")
	}
	if math.IsNaN(dt) || math.IsInf(dt, 0) || dt <= 0 {
		dt = 0.05
	}
	if dt > 2.0 {
		dt = 2.0
	}

	c.mu.Lock()
	plant := c.ensureVehiclePlantLocked()
	c.applyAuxSwitchesToPlantLocked(plant)
	env := c.buildPlantAmbientEnvLocked()
	hil := c.buildPlantHILOverrideLocked()
	snap, err := plant.Step(dt, env, hil)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	c.postStepAuxSwitchesLocked(plant)
	c.vehiclePlantSnap = snap
	changed := c.mirrorPlantRigTo3DLocked(snap)
	c.mu.Unlock()

	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout | DirtyTelemetry)
	} else {
		c.MarkDirty(DirtyLayout | DirtyTelemetry)
	}
	return snap, nil
}

// SetCockpitToggle switches a cockpit toggle or guarded switch (including
// virtual electrical/fuel toggles gen_l, gen_r, crossfeed) and immediately steps
// the plant to reflect the new state.
func (c *Controller) SetCockpitToggle(id string, on bool) error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	key := strings.ToLower(strings.TrimSpace(id))

	c.mu.Lock()
	plant := c.ensureVehiclePlantLocked()
	switch key {
	case "gen_l":
		c.vehicleGenLOn = on
		c.vehicleLastAction = fmt.Sprintf("GEN L -> %s", onOffLabel(on))
	case "gen_r":
		c.vehicleGenROn = on
		c.vehicleLastAction = fmt.Sprintf("GEN R -> %s", onOffLabel(on))
	case "crossfeed":
		c.vehicleCrossfeedOn = on
		c.vehicleLastAction = fmt.Sprintf("CROSSFEED -> %s", onOffLabel(on))
	default:
		w, ok := plant.Deck.Widget(key)
		if !ok {
			c.mu.Unlock()
			return fmt.Errorf("cockpit switch %q not found", id)
		}
		if w.Guarded || w.Kind == controls.GuardedSwitch {
			_ = plant.Deck.LiftGuard(key, true)
		}
		if err := plant.Deck.SetToggle(key, on); err != nil {
			c.mu.Unlock()
			return err
		}
		c.vehicleLastAction = fmt.Sprintf("%s -> %s", strings.ToUpper(key), onOffLabel(on))
	}
	c.applyAuxSwitchesToPlantLocked(plant)
	snap, err := plant.Step(0.05, c.buildPlantAmbientEnvLocked(), c.buildPlantHILOverrideLocked())
	if err == nil {
		c.postStepAuxSwitchesLocked(plant)
		c.vehiclePlantSnap = snap
	}
	changed := c.mirrorPlantRigTo3DLocked(snap)
	c.mu.Unlock()

	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout | DirtyTelemetry)
	} else {
		c.MarkDirty(DirtyLayout | DirtyTelemetry)
	}
	return err
}

// SetCockpitDetent selects a discrete detent position on a rotary knob (e.g. "flaps": 0|1|2).
func (c *Controller) SetCockpitDetent(id string, index int) error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	key := strings.ToLower(strings.TrimSpace(id))

	c.mu.Lock()
	plant := c.ensureVehiclePlantLocked()
	if err := plant.Deck.SetDetent(key, index); err != nil {
		c.mu.Unlock()
		return err
	}
	c.vehicleLastAction = fmt.Sprintf("%s detent -> %d", strings.ToUpper(key), index)
	snap, err := plant.Step(0.1, c.buildPlantAmbientEnvLocked(), c.buildPlantHILOverrideLocked())
	if err == nil {
		c.vehiclePlantSnap = snap
	}
	changed := c.mirrorPlantRigTo3DLocked(snap)
	c.mu.Unlock()

	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout | DirtyTelemetry)
	} else {
		c.MarkDirty(DirtyLayout | DirtyTelemetry)
	}
	return err
}

// SetCockpitAnalog sets an analog cockpit axis or lever ("throttle", "throttle_l",
// "throttle_r", "pitch", "roll", "yaw", "rudder", "brake") and steps the plant.
func (c *Controller) SetCockpitAnalog(id string, value float64) error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return fmt.Errorf("cockpit analog %q: non-finite value", id)
	}
	key := strings.ToLower(strings.TrimSpace(id))

	c.mu.Lock()
	plant := c.ensureVehiclePlantLocked()
	var err error
	switch key {
	case "throttle":
		v := clamp01F64(value)
		err = plant.Deck.SetAnalog("throttle_l", v)
		if err == nil {
			err = plant.Deck.SetAnalog("throttle_r", v)
		}
		if c.LiveFlyActive {
			c.LiveFly.Input.Throttle = v
		}
	case "pitch":
		w, _ := plant.Deck.Widget("stick")
		err = plant.Deck.SetAxis2D("stick", w.Value, clampF64App(value, -1, 1))
		if c.LiveFlyActive {
			c.LiveFly.Input.Pitch = clampF64App(value, -1, 1)
		}
	case "roll":
		w, _ := plant.Deck.Widget("stick")
		err = plant.Deck.SetAxis2D("stick", clampF64App(value, -1, 1), w.ValueY)
		if c.LiveFlyActive {
			c.LiveFly.Input.Roll = clampF64App(value, -1, 1)
		}
	case "yaw":
		err = plant.Deck.SetAnalog("rudder", clampF64App(value, -1, 1))
		if c.LiveFlyActive {
			c.LiveFly.Input.Yaw = clampF64App(value, -1, 1)
		}
	default:
		err = plant.Deck.SetAnalog(key, value)
	}
	if err != nil {
		c.mu.Unlock()
		return err
	}
	c.vehicleLastAction = fmt.Sprintf("%s -> %.2f", strings.ToUpper(key), value)
	snap, stepErr := plant.Step(0.05, c.buildPlantAmbientEnvLocked(), c.buildPlantHILOverrideLocked())
	if stepErr == nil {
		c.vehiclePlantSnap = snap
	}
	changed := c.mirrorPlantRigTo3DLocked(snap)
	c.mu.Unlock()

	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout | DirtyTelemetry)
	} else {
		c.MarkDirty(DirtyLayout | DirtyTelemetry)
	}
	return stepErr
}

// ToggleBreaker pops or resets a named circuit breaker and returns its new tripped state.
func (c *Controller) ToggleBreaker(id string) (bool, error) {
	if c == nil {
		return false, fmt.Errorf("controller is nil")
	}
	key := strings.ToUpper(strings.TrimSpace(id))

	c.mu.Lock()
	plant := c.ensureVehiclePlantLocked()
	brk, ok := plant.Power.Breakers[key]
	if !ok {
		c.mu.Unlock()
		return false, fmt.Errorf("circuit breaker %q not found", id)
	}
	if brk.Tripped {
		brk.Reset()
		c.vehicleLastAction = fmt.Sprintf("Breaker %s RESET (IN)", key)
	} else {
		brk.Pop()
		c.vehicleLastAction = fmt.Sprintf("Breaker %s POPPED (OUT)", key)
	}
	tripped := brk.Tripped
	snap, err := plant.Step(0.05, c.buildPlantAmbientEnvLocked(), c.buildPlantHILOverrideLocked())
	if err == nil {
		c.vehiclePlantSnap = snap
	}
	changed := c.mirrorPlantRigTo3DLocked(snap)
	c.mu.Unlock()

	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout | DirtyTelemetry)
	} else {
		c.MarkDirty(DirtyLayout | DirtyTelemetry)
	}
	return tripped, err
}

// SetBreaker explicitly pops (popped=true) or resets (popped=false) a circuit breaker.
func (c *Controller) SetBreaker(id string, popped bool) error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	key := strings.ToUpper(strings.TrimSpace(id))

	c.mu.Lock()
	plant := c.ensureVehiclePlantLocked()
	brk, ok := plant.Power.Breakers[key]
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("circuit breaker %q not found", id)
	}
	if popped {
		brk.Pop()
		c.vehicleLastAction = fmt.Sprintf("Breaker %s POPPED", key)
	} else {
		brk.Reset()
		c.vehicleLastAction = fmt.Sprintf("Breaker %s RESET", key)
	}
	snap, err := plant.Step(0.05, c.buildPlantAmbientEnvLocked(), c.buildPlantHILOverrideLocked())
	if err == nil {
		c.vehiclePlantSnap = snap
	}
	changed := c.mirrorPlantRigTo3DLocked(snap)
	c.mu.Unlock()

	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout | DirtyTelemetry)
	} else {
		c.MarkDirty(DirtyLayout | DirtyTelemetry)
	}
	return err
}

// InjectPlantFault injects or clears a physical subsystem fault on the live VehiclePlant.
// Supported faults: "rupture_hyd_pipe", "sever_main_cable", "fuel_shutoff", "clear_faults".
func (c *Controller) InjectPlantFault(fault string) error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	key := strings.ToLower(strings.TrimSpace(fault))

	c.mu.Lock()
	plant := c.ensureVehiclePlantLocked()
	switch key {
	case "rupture_hyd", "rupture_hyd_pipe", "hyd_rupture":
		if pipe, ok := plant.Fluid.Pipes["pipe_hyd_main"]; ok {
			pipe.Ruptured = !pipe.Ruptured
			if pipe.Ruptured {
				c.vehicleLastAction = "FAULT: Main hydraulic pipe RUPTURED"
			} else {
				c.vehicleLastAction = "REPAIRED: Main hydraulic pipe sealed"
			}
		}
	case "sever_main_cable", "sever_cable", "cable_sever":
		if cab, ok := plant.Power.Cables["cable_batt_main"]; ok {
			cab.Severed = !cab.Severed
			if cab.Severed {
				c.vehicleLastAction = "FAULT: Main battery feeder cable SEVERED"
			} else {
				c.vehicleLastAction = "REPAIRED: Main battery feeder cable spliced"
			}
		}
	case "fuel_shutoff", "close_fuel_valves":
		closed := false
		if vl, ok := plant.Fluid.Valves["valve_fuel_shutoff_l"]; ok {
			if vl.OpenFraction > 0.5 {
				vl.OpenFraction = 0.0
				closed = true
			} else {
				vl.OpenFraction = 1.0
			}
		}
		if vr, ok := plant.Fluid.Valves["valve_fuel_shutoff_r"]; ok {
			if closed {
				vr.OpenFraction = 0.0
			} else {
				vr.OpenFraction = 1.0
			}
		}
		if closed {
			c.vehicleLastAction = "FAULT: Fuel shutoff valves CLOSED"
		} else {
			c.vehicleLastAction = "REPAIRED: Fuel shutoff valves OPEN"
		}
	case "clear", "clear_faults", "repair", "repair_all":
		for _, p := range plant.Fluid.Pipes {
			p.Ruptured = false
		}
		for _, cab := range plant.Power.Cables {
			cab.Severed = false
		}
		for _, id := range []string{"valve_fuel_shutoff_l", "valve_fuel_shutoff_r"} {
			if v, ok := plant.Fluid.Valves[id]; ok {
				v.OpenFraction = 1.0
			}
		}
		for _, brk := range plant.Power.Breakers {
			brk.Reset()
		}
		c.vehicleLastAction = "All subsystem faults cleared & breakers reset"
	default:
		c.mu.Unlock()
		return fmt.Errorf("unknown fault %q (supported: rupture_hyd_pipe, sever_main_cable, fuel_shutoff, clear_faults)", fault)
	}

	snap, err := plant.Step(0.1, c.buildPlantAmbientEnvLocked(), c.buildPlantHILOverrideLocked())
	if err == nil {
		c.vehiclePlantSnap = snap
	}
	changed := c.mirrorPlantRigTo3DLocked(snap)
	c.mu.Unlock()

	c.LogConsole("SYS", "%s", c.vehicleLastAction)
	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout | DirtyTelemetry)
	} else {
		c.MarkDirty(DirtyLayout | DirtyTelemetry)
	}
	return err
}

// VehicleColdAndDark resets the VehiclePlant to a clean cold-and-dark state.
func (c *Controller) VehicleColdAndDark() error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	c.mu.Lock()
	plant := vehiclesim.DefaultJetSystemsPlant()
	c.vehiclePlant = plant
	c.vehicleGenLOn = true
	c.vehicleGenROn = true
	c.vehicleCrossfeedOn = false
	c.vehicleExplicitCold = true
	c.vehicleLastAction = "Cold & Dark reset"
	snap, err := plant.Step(0.05, c.buildPlantAmbientEnvLocked(), nil)
	if err == nil {
		c.vehiclePlantSnap = snap
	}
	changed := c.mirrorPlantRigTo3DLocked(snap)
	c.mu.Unlock()

	c.LogConsole("SYS", "Vehicle systems reset to Cold & Dark")
	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout | DirtyTelemetry)
	} else {
		c.MarkDirty(DirtyLayout | DirtyTelemetry)
	}
	return err
}

// VehicleQuickStart repairs any faults, energizes buses, starts pumps and twin
// turbofans through the real physics plant, and stabilizes ready for takeoff.
func (c *Controller) VehicleQuickStart() error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	c.mu.Lock()
	plant := c.ensureVehiclePlantLocked()
	for _, p := range plant.Fluid.Pipes {
		p.Ruptured = false
	}
	for _, cab := range plant.Power.Cables {
		cab.Severed = false
	}
	for _, id := range []string{"valve_fuel_shutoff_l", "valve_fuel_shutoff_r"} {
		if v, ok := plant.Fluid.Valves[id]; ok {
			v.OpenFraction = 1.0
		}
	}
	for _, brk := range plant.Power.Breakers {
		brk.Reset()
	}
	c.vehicleGenLOn = true
	c.vehicleGenROn = true
	c.vehicleExplicitCold = false
	snap, err := plant.QuickStartReadyForTakeoff()
	if err != nil {
		c.mu.Unlock()
		return err
	}
	c.vehiclePlantSnap = snap
	c.vehicleLastAction = "Quick-Start Ready (28V + 207 bar Hyd + Twin Turbofans online)"
	changed := c.mirrorPlantRigTo3DLocked(snap)
	c.mu.Unlock()

	c.LogConsole("SYS", "Vehicle systems Quick-Start Ready (thrust %.1f kN)", snap.TotalThrustN/1000.0)
	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtySceneGeom | DirtyLayout | DirtyTelemetry)
	} else {
		c.MarkDirty(DirtyLayout | DirtyTelemetry)
	}
	return nil
}

func onOffLabel(on bool) string {
	if on {
		return "ON"
	}
	return "OFF"
}
