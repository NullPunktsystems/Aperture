package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func loadCivilianTestJet(t *testing.T, ctrl *Controller) {
	t.Helper()
	m := defaultDemoAircraft()
	m.MassItems = []model.MassItem{
		{ID: "airframe", Name: "Airframe", Category: "structure", MassKg: 9500, CGCAD: math3d.Vec3{X: 7.2}},
		{ID: "fuel", Name: "Jet-A Fuel", Category: "fuel", MassKg: 2500, CGCAD: math3d.Vec3{X: 7.2}},
	}
	if err := m.Finalize(); err != nil {
		t.Fatalf("Finalize civilian test jet: %v", err)
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel civilian test jet: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	ctrl.LiveAero.CD0Total = 0.020
	ctrl.LiveAero.CLAlpha = 4.6
	ctrl.LiveAero.OswaldE = 0.82
	ctrl.LiveProp.NetThrustKN = 95.0
}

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
	loadCivilianTestJet(t, ctrl)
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
	loadCivilianTestJet(t, ctrl)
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
		t.Fatalf("expected aircraft to rotate and lift off runway (alt > 2m), got alt=%.2f m (tas=%.1f m/s, pitch=%.1f deg, mass=%.0f kg, sref=%.1f m2, thrust=%.1f kN)",
			tel.AltM, tel.AirspeedMS, tel.PitchDeg, ctrl.LiveFly.ac6.MassKg, ctrl.LiveFly.aero.ref.SRef, tel.ThrustKN)
	}
}

func TestLiveFlight_ControlSurfaceDeflectionsAndSlatSpeedbrakeCoupling(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.StartLiveFlight()

	// 1. Deploy flaps to 50% and 100%: FlapDeg and automatic LE slat droop (Flaps * 18 deg) must update immediately.
	ctrl.LiveFly.Input.Flaps = 0.5
	ctrl.StepLiveFlight(1.0 / 60.0)
	if ctrl.FlapDeg <= 10.0 {
		t.Fatalf("expected FlapDeg > 10 deg at Flaps=0.5, got %.2f", ctrl.FlapDeg)
	}
	for _, p := range ctrl.LiveRig.Parts {
		if p.Kind == kinematics.KindSlat {
			if ang := ctrl.LiveRig.EffectiveAngleDeg(p); math.Abs(ang-9.0) > 0.5 {
				t.Errorf("expected LE slat %s at ~9.0 deg for Flaps=0.5, got %.2f", p.ID, ang)
			}
		}
	}

	ctrl.LiveFly.Input.Flaps = 1.0
	ctrl.StepLiveFlight(1.0 / 60.0)
	if ctrl.FlapDeg <= 25.0 {
		t.Fatalf("expected FlapDeg > 25 deg at Flaps=1.0, got %.2f", ctrl.FlapDeg)
	}
	for _, p := range ctrl.LiveRig.Parts {
		if p.Kind == kinematics.KindSlat {
			if ang := ctrl.LiveRig.EffectiveAngleDeg(p); math.Abs(ang-18.0) > 0.5 {
				t.Errorf("expected LE slat %s at ~18.0 deg for Flaps=1.0, got %.2f", p.ID, ang)
			}
		}
	}

	// 2. Deploy speedbrake directly via LiveFly.Input.Airbrake: must not be clobbered to 0.
	ctrl.LiveFly.Input.Airbrake = 1.0
	ctrl.StepLiveFlight(1.0 / 60.0)
	for _, p := range ctrl.LiveRig.Parts {
		if p.Kind == kinematics.KindSpeedbrake {
			if ang := ctrl.LiveRig.EffectiveAngleDeg(p); ang < 30.0 {
				t.Errorf("expected speedbrake %s >= 30 deg at Airbrake=1.0, got %.2f", p.ID, ang)
			}
		}
	}

	// 3. Hold Roll Right, Pitch Up, and Yaw Right: AileronDeg, ElevatorDeg, RudderDeg must all deflect positively.
	ctrl.LiveFly.Input.KeyRollRight = true
	ctrl.LiveFly.Input.KeyPitchUp = true
	ctrl.LiveFly.Input.KeyYawRight = true
	for i := 0; i < 15; i++ {
		ctrl.StepLiveFlight(1.0 / 60.0)
	}
	ctrl.LiveFly.Input.KeyRollRight = false
	ctrl.LiveFly.Input.KeyPitchUp = false
	ctrl.LiveFly.Input.KeyYawRight = false

	if ctrl.AileronDeg <= 5.0 {
		t.Errorf("expected AileronDeg > 5 deg on KeyRollRight, got %.2f", ctrl.AileronDeg)
	}
	if ctrl.ElevatorDeg <= 5.0 {
		t.Errorf("expected ElevatorDeg > 5 deg on KeyPitchUp, got %.2f", ctrl.ElevatorDeg)
	}
	if ctrl.RudderDeg <= 5.0 {
		t.Errorf("expected RudderDeg > 5 deg on KeyYawRight, got %.2f", ctrl.RudderDeg)
	}
}

func TestLiveFlight_YawRightTurnsRightAndNaNStateRecovers(t *testing.T) {
	t.Run("KeyYawRight yaws nose right in airborne flight", func(t *testing.T) {
		ctrl, err := NewController(nil)
		if err != nil {
			t.Fatalf("NewController: %v", err)
		}
		ctrl.StartLiveFlight()
		ctrl.LiveFly.Input.KeyYawRight = true
		for i := 0; i < 45; i++ {
			ctrl.StepLiveFlight(1.0 / 60.0)
		}
		ctrl.LiveFly.Input.KeyYawRight = false

		hdg := ctrl.LiveFly.Telemetry.HeadingDeg
		if hdg <= 1.0 || hdg >= 180.0 {
			t.Fatalf("expected right yaw to increase heading clockwise from 0 deg into (1, 180), got %.2f deg", hdg)
		}
	})

	t.Run("nil store and NaN state recovery do not panic", func(t *testing.T) {
		ctrl := &Controller{}
		if mx := ctrl.EnsureControlMixer(); mx == nil {
			t.Fatal("expected non-nil ControlMixer even with nil Store")
		}
		_ = ctrl.SyncMixerToRig(nil, 0, false)

		ctrl2, err := NewController(nil)
		if err != nil {
			t.Fatalf("NewController: %v", err)
		}
		ctrl2.StartLiveFlight()
		ctrl2.mu.Lock()
		ctrl2.LiveFly.State.VelBody.Y = math.NaN()
		ctrl2.mu.Unlock()
		ctrl2.StepLiveFlight(1.0 / 60.0)
		if math.IsNaN(ctrl2.LiveFly.Telemetry.AirspeedMS) || math.IsInf(ctrl2.LiveFly.Telemetry.AirspeedMS, 0) {
			t.Fatalf("expected NaN VelBody.Y to recover cleanly, got airspeed=%v", ctrl2.LiveFly.Telemetry.AirspeedMS)
		}
	})
}

func TestLiveFlight_HandsOffHoldsLevelFlightWithoutNoseDive(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, ctrl *Controller)
	}{
		{
			name:  "defaultDemoAircraft",
			setup: func(t *testing.T, ctrl *Controller) {},
		},
		{
			name:  "civilianTestJet",
			setup: loadCivilianTestJet,
		},
		{
			name: "shiftedOriginCustomAircraft",
			setup: func(t *testing.T, ctrl *Controller) {
				m := defaultDemoAircraft()
				m.Meta.ID = "custom-shifted"
				m.Ref.MRCCAD = math3d.Vec3{X: 2.2, Y: 0, Z: 0.1}
				m.Ref.SRef = 14.5
				m.Ref.BRef = 10.2
				m.Ref.CRef = 1.6
				m.MassItems = []model.MassItem{
					{ID: "airframe", Name: "Airframe", Category: "structure", MassKg: 2600, CGCAD: math3d.Vec3{X: 2.2}},
				}
				if err := m.Finalize(); err != nil {
					t.Fatalf("Finalize custom shifted aircraft: %v", err)
				}
				if err := ctrl.SetModel(m); err != nil {
					t.Fatalf("SetModel custom shifted aircraft: %v", err)
				}
				ctrl.CancelBackgroundRefresh()
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl, err := NewController(nil)
			if err != nil {
				t.Fatalf("NewController: %v", err)
			}
			tc.setup(t, ctrl)
			ctrl.StartLiveFlight()

			alt0 := ctrl.LiveFly.Telemetry.AltM
			tas0 := ctrl.LiveFly.Telemetry.AirspeedMS
			minPitch := 90.0
			minAlt := alt0
			for i := 0; i < 600; i++ { // 10 seconds hands-off
				ctrl.StepLiveFlight(1.0 / 60.0)
				tel := ctrl.LiveFly.Telemetry
				if tel.PitchDeg < minPitch {
					minPitch = tel.PitchDeg
				}
				if tel.AltM < minAlt {
					minAlt = tel.AltM
				}
			}
			tel := ctrl.LiveFly.Telemetry
			if math.Abs(tel.AltM-alt0) > 15.0 || minAlt < alt0-15.0 {
				t.Fatalf("%s hands-off altitude drifted/dived: alt0=%.2f altEnd=%.2f minAlt=%.2f (vsi=%.2f m/s, pitch=%.2f deg)",
					tc.name, alt0, tel.AltM, minAlt, tel.VSIMS, tel.PitchDeg)
			}
			if minPitch < -2.5 || math.Abs(tel.PitchDeg) > 10.0 {
				t.Fatalf("%s hands-off pitched into nose-dive: minPitch=%.2f deg, endPitch=%.2f deg",
					tc.name, minPitch, tel.PitchDeg)
			}
			if math.Abs(tel.VSIMS) > 2.5 {
				t.Fatalf("%s hands-off vertical speed not level: VSI=%.2f m/s", tc.name, tel.VSIMS)
			}
			if math.Abs(tel.AirspeedMS-tas0) > 12.0 {
				t.Fatalf("%s hands-off airspeed drifted excessively: tas0=%.2f tasEnd=%.2f", tc.name, tas0, tel.AirspeedMS)
			}
		})
	}
}
