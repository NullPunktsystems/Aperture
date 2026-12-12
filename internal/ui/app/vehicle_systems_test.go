package app

import (
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
)

func TestVehicleSystemsPlant_ColdToQuickStartAndFaultCoupling(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}

	// 1. Starts Cold & Dark: bus unpowered, 0 thrust.
	cold := ctrl.VehicleSystemsSnapshot()
	if cold.ComputerOnline {
		t.Fatalf("expected Cold & Dark ComputerOnline=false")
	}
	if cold.TotalThrustN > 1.0 {
		t.Fatalf("expected Cold & Dark 0 thrust, got %.1f N", cold.TotalThrustN)
	}

	// 2. Quick-Start Ready: 28V bus, ~207 bar hydraulics, twin turbofans running.
	if err := ctrl.VehicleQuickStart(); err != nil {
		t.Fatalf("VehicleQuickStart: %v", err)
	}
	ready := ctrl.VehicleSystemsSnapshot()
	if !ready.ComputerOnline {
		t.Fatalf("expected ComputerOnline=true after QuickStart")
	}
	if ready.HydPressureBar < 150.0 {
		t.Fatalf("expected HydPressureBar >= 150 bar after QuickStart, got %.1f", ready.HydPressureBar)
	}
	if ready.TotalThrustN <= 1000.0 {
		t.Fatalf("expected positive idle thrust after QuickStart, got %.1f N", ready.TotalThrustN)
	}

	// 3. Throttle up + flaps detent -> 3D moving parts mirror plant.Rig.
	if err := ctrl.SetCockpitAnalog("throttle", 0.85); err != nil {
		t.Fatalf("SetCockpitAnalog(throttle): %v", err)
	}
	if err := ctrl.SetCockpitDetent("flaps", 2); err != nil {
		t.Fatalf("SetCockpitDetent(flaps): %v", err)
	}
	for i := 0; i < 20; i++ {
		if _, err := ctrl.StepVehiclePlant(0.15); err != nil {
			t.Fatalf("StepVehiclePlant: %v", err)
		}
	}
	ctrl.mu.RLock()
	flapAfter := ctrl.FlapDeg
	rotorAfter := ctrl.RotorSpinDeg
	ctrl.mu.RUnlock()
	if flapAfter < 20.0 {
		t.Fatalf("expected 3D FlapDeg >= 20 deg at detent 2 (30 deg), got %.2f", flapAfter)
	}
	if rotorAfter == 0 {
		t.Fatalf("expected spinning turbine rotor angle to advance")
	}

	// 4. Rupture hydraulic pipe -> hydraulic pressure drops and flaps freeze.
	if err := ctrl.InjectPlantFault("rupture_hyd_pipe"); err != nil {
		t.Fatalf("InjectPlantFault(rupture_hyd_pipe): %v", err)
	}
	if err := ctrl.SetCockpitDetent("flaps", 0); err != nil {
		t.Fatalf("SetCockpitDetent(flaps, 0): %v", err)
	}
	for i := 0; i < 10; i++ {
		_, _ = ctrl.StepVehiclePlant(0.15)
	}
	rupSnap := ctrl.VehicleSystemsSnapshot()
	if rupSnap.HydPressureBar >= 50.0 {
		t.Fatalf("expected ruptured hyd pressure < 50 bar, got %.1f", rupSnap.HydPressureBar)
	}
	ctrl.mu.RLock()
	frozenFlap := ctrl.FlapDeg
	ctrl.mu.RUnlock()
	if math.Abs(frozenFlap-flapAfter) > 2.0 {
		t.Fatalf("expected flaps to freeze when hydraulics ruptured: before=%.2f after=%.2f", flapAfter, frozenFlap)
	}

	// 5. Pop AVIONICS_FC breaker -> kills fly-by-wire computer.
	tripped, err := ctrl.ToggleBreaker("AVIONICS_FC")
	if err != nil || !tripped {
		t.Fatalf("ToggleBreaker(AVIONICS_FC) = (%v, %v), want (true, nil)", tripped, err)
	}
	fbwOff := ctrl.VehicleSystemsSnapshot()
	if fbwOff.ComputerOnline {
		t.Fatalf("expected ComputerOnline=false when AVIONICS_FC breaker is popped")
	}

	// 6. Repair all faults & turn off both fuel pumps -> real flameout -> 0 thrust.
	if err := ctrl.InjectPlantFault("clear_faults"); err != nil {
		t.Fatalf("clear_faults: %v", err)
	}
	if err := ctrl.SetCockpitToggle("fuel_pump_l", false); err != nil {
		t.Fatalf("fuel_pump_l off: %v", err)
	}
	if err := ctrl.SetCockpitToggle("fuel_pump_r", false); err != nil {
		t.Fatalf("fuel_pump_r off: %v", err)
	}
	for i := 0; i < 15; i++ {
		_, _ = ctrl.StepVehiclePlant(0.1)
	}
	flameSnap := ctrl.VehicleSystemsSnapshot()
	if flameSnap.TotalThrustN > 1.0 {
		t.Fatalf("expected flameout 0 thrust with fuel pumps off, got %.1f N", flameSnap.TotalThrustN)
	}
}

func TestVehicleSystemsPlant_HILAndFlightCoupling(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	if err := ctrl.VehicleQuickStart(); err != nil {
		t.Fatalf("VehicleQuickStart: %v", err)
	}

	// External Trace HIL commands pitch/roll when AVIONICS_FC is energized.
	ctrl.ApplyLiveHILCommand(busbridge.HILTelemetryPayload{
		SchemaVersion: busbridge.TopicHILTelemetryV1,
		Direction:     busbridge.HILDirectionTraceToAperture,
		SourceApp:     "trace",
		BoardID:       "fc_v1",
		Throttle:      0.9,
		Aileron:       0.6,
		Elevator:      0.5,
		Rudder:        0.2,
	})
	for i := 0; i < 10; i++ {
		_, _ = ctrl.StepVehiclePlant(0.1)
	}
	hilSnap := ctrl.VehicleSystemsSnapshot()
	if !hilSnap.HILActive || !hilSnap.ComputerOnline {
		t.Fatalf("expected HILActive=true and ComputerOnline=true")
	}

	// Start 6-DOF flight and verify fuel pump cutoff causes mid-air flameout (0 thrust).
	ctrl.StartLiveFlight()
	_ = ctrl.SetCockpitToggle("fuel_pump_l", false)
	_ = ctrl.SetCockpitToggle("fuel_pump_r", false)
	for i := 0; i < 20; i++ {
		ctrl.StepLiveFlight(1.0 / 60.0)
	}
	if ctrl.LiveFly.Telemetry.ThrustKN > 0.1 {
		t.Fatalf("expected 6-DOF thrust to drop to 0 kN on mid-air fuel pump cutoff, got %.2f kN", ctrl.LiveFly.Telemetry.ThrustKN)
	}
}

func TestVehicleSystemsPlant_ConcurrentRaceSafety(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	_ = ctrl.VehicleQuickStart()

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				_, _ = ctrl.StepVehiclePlant(0.05)
				_ = ctrl.VehicleSystemsSnapshot()
				if id%2 == 0 {
					_ = ctrl.SetCockpitAnalog("throttle", 0.5)
				} else {
					_ = ctrl.SetCockpitToggle("crossfeed", i%2 == 0)
				}
			}
		}(g)
	}
	wg.Wait()
}
