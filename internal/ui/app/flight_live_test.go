package app

import (
	"math"
	"testing"
)

func TestLiveFlight_AirborneTrimmedStepStaysFiniteAndFliesForward(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	origCam := ctrl.Camera

	ctrl.StartLiveFlight()
	if !ctrl.LiveFlyActive {
		t.Fatalf("expected LiveFlyActive=true after StartLiveFlight")
	}

	startN := ctrl.LiveFly.Telemetry.PosNM
	for i := 0; i < 90; i++ {
		ctrl.StepLiveFlight(1.0 / 60.0)
	}
	tel := ctrl.LiveFly.Telemetry
	if math.IsNaN(tel.AirspeedMS) || math.IsInf(tel.AirspeedMS, 0) || tel.AirspeedMS < 50 {
		t.Fatalf("expected finite forward airspeed > 50 m/s, got %.2f", tel.AirspeedMS)
	}
	if tel.PosNM <= startN+100.0 {
		t.Fatalf("expected aircraft to fly forward > 100m, delta=%.2f", tel.PosNM-startN)
	}
	if math.IsNaN(tel.AltM) || tel.AltM < 1000.0 {
		t.Fatalf("expected trimmed airborne flight to stay aloft, alt=%.2f", tel.AltM)
	}

	// StopLiveFlight must cleanly restore the saved editor camera.
	ctrl.StopLiveFlight()
	if ctrl.LiveFlyActive {
		t.Fatalf("expected LiveFlyActive=false after StopLiveFlight")
	}
	if math.Abs(ctrl.Camera.YawRad-origCam.YawRad) > 1e-6 || math.Abs(ctrl.Camera.Distance-origCam.Distance) > 1e-6 {
		t.Fatalf("expected editor camera restored on StopLiveFlight: got %+v want %+v", ctrl.Camera, origCam)
	}
}

func TestLiveFlight_FullThrottleAcceleratesAndPitchUpClimbs(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.StartLiveFlight()

	// Full afterburner acceleration test.
	v0 := ctrl.LiveFly.Telemetry.AirspeedMS
	ctrl.LiveFly.Input.Throttle = 1.15
	for i := 0; i < 120; i++ {
		ctrl.StepLiveFlight(1.0 / 60.0)
	}
	if ctrl.LiveFly.Telemetry.AirspeedMS <= v0+5.0 {
		t.Fatalf("expected afterburner throttle to accelerate aircraft: v0=%.2f v1=%.2f", v0, ctrl.LiveFly.Telemetry.AirspeedMS)
	}

	// Nose-up pitch input climbs altitude.
	alt0 := ctrl.LiveFly.Telemetry.AltM
	ctrl.LiveFly.Input.KeyPitchUp = true
	for i := 0; i < 120; i++ {
		ctrl.StepLiveFlight(1.0 / 60.0)
	}
	ctrl.LiveFly.Input.KeyPitchUp = false
	if ctrl.LiveFly.Telemetry.AltM <= alt0+10.0 {
		t.Fatalf("expected nose-up pitch input to climb altitude: alt0=%.2f alt1=%.2f", alt0, ctrl.LiveFly.Telemetry.AltM)
	}
}

func TestLiveFlight_RunwayTakeoffAcceleratesAndLiftsOff(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.StartLiveFlight()
	ctrl.ResetLiveFlightRunway()

	if !ctrl.LiveFly.Telemetry.OnGround || ctrl.LiveFly.Telemetry.AltM > 0.1 {
		t.Fatalf("expected aircraft on runway at alt=0, got alt=%.2f onGround=%v", ctrl.LiveFly.Telemetry.AltM, ctrl.LiveFly.Telemetry.OnGround)
	}

	// Full afterburner down the runway for 5s, then rotate cleanly and climb out.
	ctrl.LiveFly.Input.Throttle = 1.15
	for i := 0; i < 480; i++ { // 8 seconds
		ctrl.LiveFly.Input.KeyPitchUp = i >= 300 && i < 400
		ctrl.StepLiveFlight(1.0 / 60.0)
	}
	ctrl.LiveFly.Input.KeyPitchUp = false

	tel := ctrl.LiveFly.Telemetry
	if tel.AirspeedMS < 60.0 {
		t.Fatalf("expected runway takeoff acceleration > 60 m/s, got %.2f m/s (alt=%.2f m, pitch=%.1f deg)", tel.AirspeedMS, tel.AltM, tel.PitchDeg)
	}
	if tel.AltM <= 2.0 {
		t.Fatalf("expected aircraft to rotate and lift off runway (alt > 2m), got alt=%.2f m (tas=%.1f m/s, pitch=%.1f deg)", tel.AltM, tel.AirspeedMS, tel.PitchDeg)
	}
}
