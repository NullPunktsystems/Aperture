package sim6dof

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestSim6DOFFCSMixerAndWave56ZeroAlloc(t *testing.T) {
	adb, err := BuildParametricAeroDB(ParametricAeroSpec{
		Ref:     aero.RefGeometry{SRef: 0.55, BRef: 2.2, CRef: 0.25},
		CLAlpha: 5.2,
		CD0:     0.025,
		CmAlpha: -0.65,
		CnBeta:  0.11,
		ClBeta:  -0.08,
	})
	if err != nil {
		t.Fatalf("BuildParametricAeroDB: %v", err)
	}
	mx := fcs.DefaultMixerConfig()
	cfg := Config{
		Mode:   ModeAircraft,
		AeroDB: adb,
		Mass: MassInertia{
			DryMassKg: 4.5,
			Ixx:       0.45,
			Iyy:       0.65,
			Izz:       0.95,
		},
		Propulsion: PropulsionConfig{
			MaxThrustSLN: 24.0,
			EngineCount:  2,
			Engines: [MaxEngines]EngineMount{
				{PositionBody: math3d.Vec3{X: 0.2, Y: -0.55, Z: 0.05}, MaxThrustSLN: 12.0, DiskAreaM2: 0.09, WindmillCD: 0.80, FeatheredCD: 0.14},
				{PositionBody: math3d.Vec3{X: 0.2, Y: +0.55, Z: 0.05}, MaxThrustSLN: 12.0, DiskAreaM2: 0.09, WindmillCD: 0.80, FeatheredCD: 0.14},
			},
		},
		Mixer: &mx,
		AeroCoupling: AeroCouplingConfig{
			FlapDeltaCL:        0.55,
			FlapDeltaCD0:       0.032,
			FlapDeltaCm:        -0.08,
			SpoilerDeltaCL:     -0.30,
			SpoilerDeltaCD0:    0.075,
			GearDeltaCD0:       0.022,
			InstallationCD0:    0.003,
			SlipstreamWingFrac: 0.35,
			PropDiskAreaM2:     0.18,
		},
		FixedMass: true,
	}
	sim, err := NewSimulator(cfg)
	if err != nil {
		t.Fatalf("NewSimulator: %v", err)
	}
	st := State{
		PosNED:  math3d.Vec3{Z: -200},
		VelBody: math3d.Vec3{X: 28},
		Quat:    math3d.IdentityQuat(),
		ThrustN: 10.0,
	}
	sim.ResetState(st)

	// Verify Q-Feel scales deflections down at high dynamic pressure and ARI couples roll -> rudder.
	cmdRoll := ControlCommand{Roll: 0.6, Flaps: 0.5, Throttle: 0.6}
	slotsLowQ := sim.mapControlsWithMixerZeroAlloc(cmdRoll, 200.0, 0.05)
	slotsHighQ := sim.mapControlsWithMixerZeroAlloc(cmdRoll, 25000.0, 0.05)
	if math.Abs(slotsHighQ[model.SlotAileron]) >= math.Abs(slotsLowQ[model.SlotAileron]) {
		t.Errorf("expected Q-Feel to reduce aileron deflection at high q: lowQ=%.4f highQ=%.4f",
			slotsLowQ[model.SlotAileron], slotsHighQ[model.SlotAileron])
	}
	if math.Abs(slotsLowQ[model.SlotRudder]) < 1e-4 {
		t.Errorf("expected ARI to drive rudder on roll input, got %.6f", slotsLowQ[model.SlotRudder])
	}
	if math.Abs(slotsLowQ[model.SlotElevator]) < 1e-4 {
		t.Errorf("expected flap-to-elevator interconnect to bias elevator when flaps=0.5, got %.6f", slotsLowQ[model.SlotElevator])
	}

	// Hard gate: 0 allocs/tick with Mixer + AeroCoupling + Multi-Engine OEI all active!
	sim.SetEngineFailed(1, true, false)
	allocs := testing.AllocsPerRun(50, func() {
		sim.Step60Hz(cmdRoll)
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/tick with Mixer+AeroCoupling+OEI active, got %.1f", allocs)
	}
}

func TestSim6DOFOEIAsymmetricThrustAndWindmillingDrag(t *testing.T) {
	adb, err := BuildParametricAeroDB(ParametricAeroSpec{
		Ref:     aero.RefGeometry{SRef: 16.0, BRef: 11.0, CRef: 1.5},
		CLAlpha: 5.0,
		CD0:     0.028,
		CmAlpha: -0.7,
		CnBeta:  0.10,
		ClBeta:  -0.07,
	})
	if err != nil {
		t.Fatalf("BuildParametricAeroDB: %v", err)
	}
	cfg := Config{
		Mode:   ModeAircraft,
		AeroDB: adb,
		Mass: MassInertia{
			DryMassKg: 1800,
			Ixx:       2200,
			Iyy:       2800,
			Izz:       4600,
		},
		Propulsion: PropulsionConfig{
			MaxThrustSLN: 8000.0,
			EngineCount:  2,
			Engines: [MaxEngines]EngineMount{
				{PositionBody: math3d.Vec3{X: 0.8, Y: -2.4, Z: 0.35}, MaxThrustSLN: 4000.0, DiskAreaM2: 2.2, WindmillCD: 0.85, FeatheredCD: 0.12},
				{PositionBody: math3d.Vec3{X: 0.8, Y: +2.4, Z: 0.35}, MaxThrustSLN: 4000.0, DiskAreaM2: 2.2, WindmillCD: 0.85, FeatheredCD: 0.12},
			},
		},
		FixedMass: true,
	}
	sim, err := NewSimulator(cfg)
	if err != nil {
		t.Fatalf("NewSimulator: %v", err)
	}

	const qbar = 1800.0
	const totalT = 6000.0

	// 1. Symmetric both engines operative -> zero yaw moment (M_z == 0).
	fSym, mSym := sim.evalMultiEnginePropulsionLocked(qbar, totalT)
	if math.Abs(mSym.Z) > 1e-6 {
		t.Fatalf("expected zero yaw moment with symmetric operative engines, got %.4f Nm", mSym.Z)
	}
	if math.Abs(fSym.X-totalT) > 1e-3 {
		t.Fatalf("expected symmetric thrust %.1f N, got %.1f N", totalT, fSym.X)
	}

	// 2. Fail right (+Y) engine windmilling -> positive yaw moment (nose right into dead engine) + drag loss.
	sim.SetEngineFailed(1, true, false)
	fWind, mWind := sim.evalMultiEnginePropulsionLocked(qbar, totalT)
	if mWind.Z <= 0 {
		t.Fatalf("expected positive (+Z nose-right) yaw moment when right engine fails, got %.2f Nm", mWind.Z)
	}

	// 3. Feather the failed right engine -> strictly less drag and smaller yawing moment than windmilling.
	sim.SetEngineFailed(1, true, true)
	fFeath, mFeath := sim.evalMultiEnginePropulsionLocked(qbar, totalT)
	if fFeath.X <= fWind.X {
		t.Fatalf("expected feathered engine net axial force (%.1f N) > windmilling (%.1f N)", fFeath.X, fWind.X)
	}
	if mFeath.Z >= mWind.Z {
		t.Fatalf("expected feathered yaw moment (%.1f Nm) < windmilling yaw moment (%.1f Nm)", mFeath.Z, mWind.Z)
	}
}
