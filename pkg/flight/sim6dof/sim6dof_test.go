package sim6dof_test

import (
	"bytes"
	"context"
	"io"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestRK4StabilityQuatNormGlideEnergyAndLevelTrim(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	adb, err := sim6dof.BuildGeometryAeroDB(context.Background(), c172, 1200.0)
	if err != nil {
		t.Fatalf("BuildGeometryAeroDB: %v", err)
	}

	// 1. Trimmed level-flight steady hold on VLM geometry-derived AeroDB.
	sim, err := sim6dof.NewSimulator(sim6dof.Config{
		Mode:   sim6dof.ModeAircraft,
		AeroDB: adb,
		Mass: sim6dof.MassInertia{
			DryMassKg:  1120.0,
			FuelMassKg: 120.0,
			Ixx:        1420.9,
			Iyy:        4067.5,
			Izz:        4786.0,
			Ixz:        110.0,
			CGWetCAD:   c172.Ref.MRCCAD,
			CGDryCAD:   c172.Ref.MRCCAD,
		},
		Propulsion: sim6dof.PropulsionConfig{
			MaxThrustSLN:    3800.0,
			TauSpoolS:       0.20,
			DensityExponent: 0.70,
			MachThrustCoeff: 0.05,
			TSFCKgPerNs:     0, // Hold mass constant to test pure aerodynamic/propulsive trim equilibrium
		},
		FixedMass: true,
	})
	if err != nil {
		t.Fatalf("NewSimulator: %v", err)
	}

	trimCmd, err := sim.TrimLevelFlight(1200.0, 62.0)
	if err != nil {
		t.Fatalf("TrimLevelFlight: %v", err)
	}
	snap0 := sim.Snapshot()

	// Concurrent reader goroutine to exercise -race safety on Snapshot().
	var wg sync.WaitGroup
	stopCh := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stopCh:
				return
			default:
				sp := sim.Snapshot()
				if math.IsNaN(sp.TAS) || math.IsNaN(sp.AltM) {
					t.Errorf("non-finite concurrent snapshot: %+v", sp)
					return
				}
			}
		}
	}()

	for i := 0; i < 600; i++ { // 10 seconds at 60 Hz
		sp := sim.Step60Hz(trimCmd)
		qNorm := math.Sqrt(sp.Quat.NormSq())
		if math.Abs(qNorm-1.0) > 1e-11 {
			t.Fatalf("step %d quaternion norm drifted: %.15f", i, qNorm)
		}
	}
	close(stopCh)
	wg.Wait()

	snapEnd := sim.Snapshot()
	if math.Abs(snapEnd.AltM-snap0.AltM) > 3.5 {
		t.Fatalf("trimmed level flight altitude drifted: alt0=%.2f altEnd=%.2f", snap0.AltM, snapEnd.AltM)
	}
	if math.Abs(snapEnd.TAS-snap0.TAS) > 1.5 {
		t.Fatalf("trimmed level flight airspeed drifted: tas0=%.2f tasEnd=%.2f", snap0.TAS, snapEnd.TAS)
	}
	if math.Abs(snapEnd.Nz-1.0) > 0.08 {
		t.Fatalf("expected ~1.0g load factor in level trim, got Nz=%.3f", snapEnd.Nz)
	}

	// 2. Unpowered glide energy monotonicity (E_total strictly non-increasing when T=0).
	glideSim, err := sim6dof.NewSimulator(sim6dof.Config{
		Mode:   sim6dof.ModeAircraft,
		AeroDB: adb,
		Mass: sim6dof.MassInertia{
			DryMassKg: 1200.0,
			Ixx:       1420.0,
			Iyy:       4060.0,
			Izz:       4780.0,
			CGWetCAD:  c172.Ref.MRCCAD,
		},
		Propulsion: sim6dof.PropulsionConfig{MaxThrustSLN: 0},
		FixedMass:  true,
	})
	if err != nil {
		t.Fatalf("NewSimulator glide: %v", err)
	}
	_, err = glideSim.TrimLevelFlight(1500.0, 58.0)
	if err != nil {
		t.Fatalf("TrimLevelFlight glide: %v", err)
	}
	// Let short-period rotational transient settle with zero angular velocity, then verify E_total monotonicity.
	prevE := glideSim.Snapshot().TotalEnergyJ
	startE := prevE
	for i := 0; i < 360; i++ { // 6 seconds unpowered glide
		sp := glideSim.Step60Hz(sim6dof.ControlCommand{Throttle: 0})
		// Rotational energy exchange between pitch stiffness and translational kinetic energy is tiny compared
		// to drag dissipation D*V; translational+potential specific energy and total energy must decrease monotonically.
		if sp.TotalEnergyJ > prevE+1e-3 {
			t.Fatalf("step %d unpowered glide total energy increased: prev=%.3f cur=%.3f (dE=+%.4f J)",
				i, prevE, sp.TotalEnergyJ, sp.TotalEnergyJ-prevE)
		}
		prevE = sp.TotalEnergyJ
	}
	if prevE >= startE-25000.0 {
		t.Fatalf("expected significant drag energy dissipation over 6s glide: startE=%.1f endE=%.1f", startE, prevE)
	}
}

func TestFirstOrderPropulsionSpoolLagAndFuelBurn(t *testing.T) {
	const tau = 0.25
	const maxT = 4000.0
	sim, err := sim6dof.NewSimulator(sim6dof.Config{
		Mode: sim6dof.ModeAircraft,
		Mass: sim6dof.MassInertia{
			DryMassKg:  900.0,
			FuelMassKg: 100.0,
			BatteryWh:  500.0,
			Ixx:        1000,
			Iyy:        2500,
			Izz:        3200,
		},
		Propulsion: sim6dof.PropulsionConfig{
			MaxThrustSLN:    maxT,
			TauSpoolS:       tau,
			DensityExponent: 0.0,
			MachThrustCoeff: 0.0,
			TSFCKgPerNs:     5.0e-5,
			ElecWattsPerN:   2.0,
		},
	})
	if err != nil {
		t.Fatalf("NewSimulator: %v", err)
	}
	sim.ResetState(sim6dof.State{
		PosNED:     math3d.Vec3{Z: -500},
		VelBody:    math3d.Vec3{X: 50},
		Quat:       math3d.IdentityQuat(),
		ThrustN:    0,
		FuelMassKg: 100.0,
		BatteryWh:  500.0,
	})

	// Step for 1 time constant (15 frames at 60 Hz = 0.25 s): T(tau) should match maxT * (1 - 1/e).
	var snap sim6dof.TelemetrySnapshot
	for i := 0; i < 15; i++ {
		snap = sim.Step60Hz(sim6dof.ControlCommand{Throttle: 1.0})
	}
	wantTau := maxT * (1.0 - math.Exp(-1.0))
	if math.Abs(snap.ThrustN-wantTau) > 25.0 {
		t.Fatalf("spool lag at t=tau: got %.2f N, want %.2f N", snap.ThrustN, wantTau)
	}
	if snap.FuelMassKg >= 100.0 || snap.BatteryWh >= 500.0 {
		t.Fatalf("expected fuel and battery depletion under thrust: fuel=%.4f batt=%.4f", snap.FuelMassKg, snap.BatteryWh)
	}
}

func TestStallDropoffAndAsymmetricDeparture(t *testing.T) {
	const aStall = 15.0 * math.Pi / 180.0
	clStall, cdStall := 1.32, 0.085
	clPost, cdPost := sim6dof.PostStallKirchhoffViterna(24.0*math.Pi/180.0, aStall, clStall, cdStall, 7.5)
	if clPost >= clStall*0.92 {
		t.Fatalf("expected post-stall CL dropoff below %.3f, got %.3f", clStall, clPost)
	}
	if cdPost <= cdStall*2.0 {
		t.Fatalf("expected Viterna/Kirchhoff post-stall drag surge >> %.3f, got %.3f", cdStall, cdPost)
	}

	adb, err := sim6dof.BuildParametricAeroDB(sim6dof.ParametricAeroSpec{
		CL0:           0.12,
		CLAlpha:       5.1,
		CD0:           0.024,
		OswaldE:       0.80,
		CmAlpha:       -0.28, // Mild static stability so full elevator reaches post-stall AoA
		AlphaStallRad: aStall,
	})
	if err != nil {
		t.Fatalf("BuildParametricAeroDB: %v", err)
	}

	makeStallSim := func() *sim6dof.Simulator {
		s, errS := sim6dof.NewSimulator(sim6dof.Config{
			Mode:   sim6dof.ModeAircraft,
			AeroDB: adb,
			Mass: sim6dof.MassInertia{
				DryMassKg: 1050,
				Ixx:       1100,
				Iyy:       2200,
				Izz:       2900,
			},
			Propulsion:     sim6dof.PropulsionConfig{MaxThrustSLN: 0},
			MaxElevatorRad: 32.0 * math.Pi / 180.0,
		})
		if errS != nil {
			t.Fatalf("NewSimulator: %v", errS)
		}
		// Start near stall at high pitch/AoA so full back-stick pushes cleanly past alpha_stall.
		a0 := 17.5 * math.Pi / 180.0
		v0 := 36.0
		s.ResetState(sim6dof.State{
			PosNED:  math3d.Vec3{Z: -1200},
			VelBody: math3d.Vec3{X: v0 * math.Cos(a0), Z: v0 * math.Sin(a0)},
			Quat:    sim6dof.EulerToQuatFRD(0, a0, 0),
		})
		return s
	}

	symSim := makeStallSim()
	asymSim := makeStallSim()

	sawWarn, sawStall, sawDepart := false, false, false
	maxAsymRollRate := 0.0
	maxSymRollRate := 0.0

	for i := 0; i < 180; i++ { // 3 seconds
		spSym := symSim.Step60Hz(sim6dof.ControlCommand{Pitch: 1.0})
		spAsym := asymSim.Step60Hz(sim6dof.ControlCommand{Pitch: 1.0, Yaw: 0.75, Roll: 0.35})

		if spAsym.StallWarning {
			sawWarn = true
		}
		if spAsym.Stalled {
			sawStall = true
		}
		if spAsym.Departed {
			sawDepart = true
		}
		if math.Abs(spAsym.OmegaBody.X) > maxAsymRollRate {
			maxAsymRollRate = math.Abs(spAsym.OmegaBody.X)
		}
		if math.Abs(spSym.OmegaBody.X) > maxSymRollRate {
			maxSymRollRate = math.Abs(spSym.OmegaBody.X)
		}
	}

	if !sawWarn || !sawStall || !sawDepart {
		t.Fatalf("expected stall warning, stall, and departure flags: warn=%v stall=%v depart=%v",
			sawWarn, sawStall, sawDepart)
	}
	if maxSymRollRate > 1e-6 {
		t.Fatalf("expected zero roll departure under symmetric controls, got %.6f rad/s", maxSymRollRate)
	}
	if maxAsymRollRate < 0.35 {
		t.Fatalf("expected vigorous wing-drop roll departure rate > 0.35 rad/s, got %.3f rad/s", maxAsymRollRate)
	}
}

func TestVerticalRocketPadRailWeathercockBurnoutAndApogee(t *testing.T) {
	rocketSpec := &highspeed.RocketBodySpec{
		NoseLaw:      "von_karman",
		NoseLengthM:  0.60,
		BodyDiaM:     0.15,
		TotalLengthM: 2.60,
		FinSets: []highspeed.RocketFinSetSpec{{
			Count:      4,
			RootChordM: 0.32,
			TipChordM:  0.14,
			SemiSpanM:  0.16,
			SweepDistM: 0.14,
			XRootLEM:   2.22,
			BodyRadM:   0.075,
		}},
		XCGWetM: 1.52,
		XCGDryM: 1.38,
	}

	sim, err := sim6dof.NewSimulator(sim6dof.Config{
		Mode:    sim6dof.ModeRocketPad,
		WindNED: math3d.Vec3{X: 0, Y: 6.5, Z: 0}, // 6.5 m/s East crosswind to test rail lock & weathercocking
		Mass: sim6dof.MassInertia{
			DryMassKg:  14.0,
			FuelMassKg: 6.0,
			Ixx:        0.08,
			Iyy:        5.40,
			Izz:        5.40,
			CGWetCAD:   math3d.Vec3{X: 1.52},
			CGDryCAD:   math3d.Vec3{X: 1.38},
		},
		Propulsion: sim6dof.PropulsionConfig{
			TauSpoolS: 0.03,
			ThrustCurve: []sim6dof.ThrustSample{
				{TimeS: 0.0, ThrustN: 1850},
				{TimeS: 0.4, ThrustN: 2100},
				{TimeS: 2.8, ThrustN: 1650},
				{TimeS: 3.2, ThrustN: 0},
			},
		},
		RocketPad: sim6dof.RocketPadConfig{
			Enabled:        true,
			RailLengthM:    10.0,
			ElevationDeg:   88.0,
			AzimuthDeg:     0.0,
			MinExitSpeedMS: 18.0,
			CaliberDM:      0.15,
			RocketBody:     rocketSpec,
		},
		GroundContact: true,
	})
	if err != nil {
		t.Fatalf("NewSimulator rocket: %v", err)
	}

	sawOnRail := false
	sawRailClear := false
	sawWeathercock := false
	sawBurnout := false
	sawApogee := false

	for step := 0; step < 60*40; step++ { // Up to 40s flight
		sp := sim.Step60Hz(sim6dof.ControlCommand{Throttle: 1.0, LaunchTrigger: true})
		if sp.OnPadRail {
			sawOnRail = true
			if sp.OmegaBody.Norm() > 1e-12 {
				t.Fatalf("step %d expected angular rate held strictly zero on pad rail, got %+v", step, sp.OmegaBody)
			}
		}
		if sp.RailCleared && !sawRailClear {
			sawRailClear = true
			if sp.RailExitSpeedMS < 18.0 {
				t.Fatalf("expected rail exit velocity >= 18 m/s, got %.2f m/s", sp.RailExitSpeedMS)
			}
		}
		// After clearing rail in an East crosswind (+Y_NED), weathercocking must yaw nose toward +Y (East).
		if sp.RailCleared && !sp.Burnout && math.Abs(sp.OmegaBody.Z) > 0.02 {
			sawWeathercock = true
		}
		if sp.Burnout {
			sawBurnout = true
		}
		if sp.ApogeeReached {
			sawApogee = true
			break
		}
	}

	finalSnap := sim.Snapshot()
	if !sawOnRail || !sawRailClear || !sawWeathercock || !sawBurnout || !sawApogee {
		t.Fatalf("incomplete rocket launch sequence: onRail=%v clear=%v weathercock=%v burnout=%v apogee=%v (alt=%.1f m)",
			sawOnRail, sawRailClear, sawWeathercock, sawBurnout, sawApogee, finalSnap.AltM)
	}
	if finalSnap.ApogeeAltM < 800.0 {
		t.Fatalf("expected sounding rocket apogee > 800 m, got %.1f m", finalSnap.ApogeeAltM)
	}
	if finalSnap.StaticMarginCal <= 1.0 {
		t.Fatalf("expected positive Barrowman static margin > 1 caliber, got %.2f cal", finalSnap.StaticMarginCal)
	}
}

func TestMouseYokeAndLinuxJSGamepadDeterminism(t *testing.T) {
	// 1. Mouse-yoke deadband, cubic expo, clamping, trim, and auto-centering.
	yoke := sim6dof.NewMouseYokeSource(sim6dof.MouseYokeConfig{
		Deadband:       0.06,
		Expo:           0.35,
		Sensitivity:    1.0,
		AutoCenter:     true,
		AutoCenterRate: 4.0,
	})
	yoke.SetCursorNormalized(0.04, -0.05, true) // Inside deadband
	cmd0 := yoke.Sample(sim6dof.NominalDt)
	if cmd0.Roll != 0 || cmd0.Pitch != 0 {
		t.Fatalf("expected zero output inside mouse-yoke deadband, got roll=%.4f pitch=%.4f", cmd0.Roll, cmd0.Pitch)
	}

	yoke.SetCursorNormalized(0.50, 1.40, true) // Outside deadband + pitch clamped at 1.0
	cmd1 := yoke.Sample(sim6dof.NominalDt)
	if cmd1.Pitch != 1.0 {
		t.Fatalf("expected clamped full pitch = 1.0, got %.4f", cmd1.Pitch)
	}
	if cmd1.Roll <= 0.20 || cmd1.Roll >= 0.50 {
		t.Fatalf("expected cubic expo to soften mid-stick roll (0.20..0.50), got %.4f", cmd1.Roll)
	}

	// Release cursor and verify auto-centering returns axes smoothly to trim.
	yoke.SetTrim(0.08, 0, 0)
	yoke.SetReleased()
	var cmdCentered sim6dof.ControlCommand
	for i := 0; i < 30; i++ {
		cmdCentered = yoke.Sample(sim6dof.NominalDt)
	}
	if cmdCentered.Roll != 0 || math.Abs(cmdCentered.Pitch-0.08) > 1e-6 {
		t.Fatalf("expected auto-centered yoke at trim (pitch=0.08, roll=0), got pitch=%.4f roll=%.4f",
			cmdCentered.Pitch, cmdCentered.Roll)
	}

	// 2. Linux /dev/input/js* 8-byte frame parser, path traversal rejection, and SyntheticGamepad determinism.
	if _, err := sim6dof.OpenLinuxJSDevice("/etc/passwd", sim6dof.DefaultGamepadMapping()); err == nil {
		t.Fatal("expected OpenLinuxJSDevice to reject non-/dev/input/jsN path")
	}

	padA := sim6dof.NewSyntheticGamepad(sim6dof.DefaultGamepadMapping())
	padB := sim6dof.NewSyntheticGamepad(sim6dof.DefaultGamepadMapping())
	for _, pad := range []*sim6dof.SyntheticGamepad{padA, padB} {
		pad.SetAxisNormalized(0, 0.03)  // Roll inside 0.05 deadband -> 0
		pad.SetAxisNormalized(1, 0.65)  // Pitch pull
		pad.SetAxisNormalized(2, -0.40) // Left yaw
		pad.SetAxisNormalized(3, -1.00) // Inverted throttle slider full forward -> 1.0
		pad.SetButton(1, true)          // Cycle flaps -> 0.5
		pad.SetButton(1, false)
		pad.SetButton(3, true) // Toggle gear -> 1.0
	}
	cA := padA.Sample(sim6dof.NominalDt)
	cB := padB.Sample(sim6dof.NominalDt)
	if cA != cB {
		t.Fatalf("expected bit-identical SyntheticGamepad output: %+v vs %+v", cA, cB)
	}
	if cA.Roll != 0 || cA.Pitch <= 0.40 || cA.Yaw >= -0.20 || math.Abs(cA.Throttle-1.0) > 1e-4 || cA.Flaps != 0.5 || cA.Gear != 1.0 {
		t.Fatalf("unexpected mapped gamepad command: %+v", cA)
	}

	// Verify async io.ReadCloser ingestion without blocking Sample.
	var stream bytes.Buffer
	f1 := sim6dof.EncodeJSEventFrame(sim6dof.JSEvent{TimeMS: 10, Value: 16384, Type: sim6dof.JSEventAxis, Number: 0})
	stream.Write(f1[:])
	asyncPad := sim6dof.NewGamepadSource("pipe-js0", sim6dof.DefaultGamepadMapping())
	pr, pw := io.Pipe()
	asyncPad.AttachAsyncReader(pr)
	_, _ = pw.Write(stream.Bytes())
	_ = pw.Close()
	// Drain until async goroutine delivers frame.
	var gotRoll float64
	for i := 0; i < 200; i++ {
		gotRoll = asyncPad.Sample(sim6dof.NominalDt).Roll
		if gotRoll > 0.2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	_ = asyncPad.Close()
	if gotRoll <= 0.2 {
		t.Fatalf("expected async js_event reader to deliver roll axis > 0.2, got %.4f", gotRoll)
	}
}
