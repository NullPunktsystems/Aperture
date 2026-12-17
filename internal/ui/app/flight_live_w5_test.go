package app

import (
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
)

func TestLiveFlight_Wave5Sim6DOFInputsRocketPadAndSnapshotRace(t *testing.T) {
	t.Run("MouseYoke and SyntheticGamepad drive 60 Hz StepLiveFlight safely under -race", func(t *testing.T) {
		ctrl, err := NewController(nil)
		if err != nil {
			t.Fatalf("NewController: %v", err)
		}
		loadCivilianTestJet(t, ctrl)
		ctrl.StartLiveFlight()
		defer ctrl.StopLiveFlight()

		// Concurrent telemetry reader goroutine to verify thread-safe snapshot access.
		stopCh := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stopCh:
					return
				default:
					tel := ctrl.LiveFlightTelemetrySnapshot()
					simSnap := ctrl.LiveFlightSimSnapshot()
					if tel.AirspeedMS < 0 || simSnap.Quat.NormSq() < 0.5 {
						t.Errorf("invalid concurrent snapshot: tel=%+v sim=%+v", tel, simSnap)
						return
					}
				}
			}
		}()

		// 1. Mouse-yoke roll & pitch input.
		ctrl.SetLiveFlyMouseYokeCursor(0.75, 0.60, true)
		for i := 0; i < 45; i++ {
			ctrl.StepLiveFlight(sim6dof.NominalDt)
		}
		telYoke := ctrl.LiveFlightTelemetrySnapshot()
		if telYoke.InputSourceName != "mouse-yoke" || telYoke.RollDeg <= 3.0 {
			t.Fatalf("expected mouse-yoke right roll > 3 deg, got src=%q roll=%.2f deg",
				telYoke.InputSourceName, telYoke.RollDeg)
		}
		ctrl.EnableLiveFlyMouseYoke(false)

		// 2. Synthetic USB Gamepad input.
		pad := sim6dof.NewSyntheticGamepad(sim6dof.DefaultGamepadMapping())
		pad.SetAxisNormalized(0, -0.80) // Roll left
		pad.SetAxisNormalized(3, -1.00) // Full dry throttle
		pad.SetButton(1, true)          // Flaps cycle -> 0.5
		ctrl.AttachLiveFlyGamepad(pad)
		for i := 0; i < 60; i++ {
			ctrl.StepLiveFlight(sim6dof.NominalDt)
		}
		telPad := ctrl.LiveFlightTelemetrySnapshot()
		if telPad.InputSourceName != "synthetic-js0" || ctrl.LiveFly.Input.Flaps != 0.5 || telPad.RollDeg >= telYoke.RollDeg-5.0 {
			t.Fatalf("expected synthetic-js0 gamepad to drive flaps & left roll: src=%q flaps=%.2f rollBefore=%.2f rollAfter=%.2f",
				telPad.InputSourceName, ctrl.LiveFly.Input.Flaps, telYoke.RollDeg, telPad.RollDeg)
		}
		ctrl.AttachLiveFlyGamepad(nil)

		close(stopCh)
		wg.Wait()
	})

	t.Run("Vertical Rocket Pad Mode launches along rail through burnout and apogee", func(t *testing.T) {
		ctrl, err := NewController(nil)
		if err != nil {
			t.Fatalf("NewController: %v", err)
		}
		ctrl.StartLiveFlight()
		defer ctrl.StopLiveFlight()

		ctrl.SetLiveFlightRocketPadMode(true, &sim6dof.RocketPadConfig{
			Enabled:      true,
			RailLengthM:  8.0,
			ElevationDeg: 89.0,
			AzimuthDeg:   0.0,
			CaliberDM:    0.16,
			CNAlpha:      14.0,
			CD0:          0.35,
		})
		// Configure compact sounding-rocket dry/propellant mass so burnout & apogee complete quickly.
		ctrl.mu.Lock()
		ctrl.LiveFly.maxFuelKg = 180.0
		ctrl.LiveFly.Sim.SetMassAndCGOverride(950.0, 180.0, ctrl.LiveFly.baseCGCAD)
		ctrl.mu.Unlock()

		tel0 := ctrl.LiveFlightTelemetrySnapshot()
		if !tel0.RocketPadMode || !tel0.OnPadRail {
			t.Fatalf("expected RocketPadMode=true and OnPadRail=true at launch start, got %+v", tel0)
		}

		sawClear := false
		sawBurnout := false
		sawApogee := false
		for i := 0; i < 60*45; i++ {
			ctrl.StepLiveFlight(sim6dof.NominalDt)
			tel := ctrl.LiveFlightTelemetrySnapshot()
			if tel.RailCleared {
				sawClear = true
			}
			if tel.MotorBurnout {
				sawBurnout = true
			}
			if tel.ApogeeReached {
				sawApogee = true
				break
			}
		}
		telEnd := ctrl.LiveFlightTelemetrySnapshot()
		if !sawClear || !sawBurnout || !sawApogee || telEnd.ApogeeAltM <= 8.0 {
			t.Fatalf("expected full pad rail -> burnout -> apogee lifecycle: clear=%v burnout=%v apogee=%v alt=%.1f m",
				sawClear, sawBurnout, sawApogee, telEnd.ApogeeAltM)
		}
	})
}
