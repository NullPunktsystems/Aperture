package mission

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
)

func TestSimulateRocketAscentVerticalAndTiltedRail(t *testing.T) {
	motor := DefaultSampleMotor()
	aero := highspeed.RocketBodySpec{
		NoseLaw:      "von_karman",
		NoseLengthM:  0.42,
		BodyDiaM:     0.098,
		TotalLengthM: 2.10,
		FinSets: []highspeed.RocketFinSetSpec{{
			Count:      4,
			RootChordM: 0.22,
			TipChordM:  0.09,
			SemiSpanM:  0.11,
			SweepDistM: 0.11,
			XRootLEM:   1.84,
			BodyRadM:   0.049,
		}},
		XCGWetM: 1.32,
		XCGDryM: 1.18,
	}

	res, err := SimulateRocketAscent(RocketAscentConfig{
		DryAirframeMassKg: 3.8,
		Motor:             motor,
		RocketAero:        aero,
		LaunchAltM:        100.0,
		RailLengthM:       3.0,
		LaunchAngleDeg:    90.0,
		DtS:               0.01,
	})
	if err != nil {
		t.Fatalf("SimulateRocketAscent: %v", err)
	}
	if res.LiftoffTWR < 10.0 {
		t.Fatalf("unexpected LiftoffTWR: %.2f", res.LiftoffTWR)
	}
	if res.RailExitVelMS < 15.0 || res.RailExitVelMS > 60.0 || res.RailExitTimeS <= 0 {
		t.Fatalf("unexpected rail exit: t=%.3fs v=%.1fm/s", res.RailExitTimeS, res.RailExitVelMS)
	}
	if res.MaxQPa <= 1000.0 || res.MaxMach <= 0.4 || res.MaxMach > 2.5 {
		t.Fatalf("unexpected MaxQ=%.1fPa MaxMach=%.3f", res.MaxQPa, res.MaxMach)
	}
	if res.ApogeeAGLM < 800.0 || res.ApogeeAGLM > 6000.0 || res.ApogeeTimeS <= res.BurnoutTimeS {
		t.Fatalf("unexpected apogee: agl=%.1fm t=%.2fs burnout=%.2fs", res.ApogeeAGLM, res.ApogeeTimeS, res.BurnoutTimeS)
	}
	if res.MinStaticMarginCal <= 0.5 {
		t.Fatalf("expected positive static margin in calibers, got %.2f", res.MinStaticMarginCal)
	}
	if len(res.Samples) < 20 {
		t.Fatalf("expected time-history samples, got %d", len(res.Samples))
	}

	// Slightly tilted launch rail (85 deg) should produce positive downrange distance.
	tilted, err := SimulateRocketAscent(RocketAscentConfig{
		DryAirframeMassKg: 3.8,
		Motor:             motor,
		RocketAero:        aero,
		LaunchAltM:        100.0,
		RailLengthM:       3.0,
		LaunchAngleDeg:    85.0,
		DtS:               0.01,
	})
	if err != nil {
		t.Fatalf("SimulateRocketAscent (85 deg): %v", err)
	}
	if tilted.ApogeeDownrangeM <= 20.0 || tilted.ApogeeAGLM >= res.ApogeeAGLM {
		t.Fatalf("expected tilted launch to have downrange > 20m and lower apogee: dr=%.1fm agl=%.1fm vs %.1fm",
			tilted.ApogeeDownrangeM, tilted.ApogeeAGLM, res.ApogeeAGLM)
	}
}

func TestSimulateRocketAscentValidation(t *testing.T) {
	motor := DefaultSampleMotor()
	if _, err := SimulateRocketAscent(RocketAscentConfig{DryAirframeMassKg: 2.0}); err == nil {
		t.Fatal("expected error for nil motor")
	}
	if _, err := SimulateRocketAscent(RocketAscentConfig{DryAirframeMassKg: math.NaN(), Motor: motor}); err == nil {
		t.Fatal("expected error for NaN airframe mass")
	}
	if _, err := SimulateRocketAscent(RocketAscentConfig{DryAirframeMassKg: 200.0, Motor: motor}); err == nil {
		t.Fatal("expected error for insufficient liftoff TWR")
	}
}
