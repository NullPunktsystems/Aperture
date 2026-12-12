package systems

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestActuatorDynamicsBlowdownAndFaults(t *testing.T) {
	act := ActuatorState{
		Spec: ActuatorSpec{
			Slot: model.SlotElevator, OmegaNRadS: 40.0, Zeta: 0.7,
			MinPosRad: -0.4, MaxPosRad: 0.4, MaxRateRadS: 1.0,
			MaxHingeMomNm: 5000.0, SurfaceAreaM2: 2.0, SurfaceChordM: 0.5,
		},
	}
	// Step response should converge toward 0.2 rad without exceeding rate limit.
	for i := 0; i < 400; i++ {
		act.Step(0.2, 5000.0, -0.1, 1.0, 0.002)
		if math.Abs(act.Rate) > 1.0001 {
			t.Fatalf("rate limit exceeded: %.4f", act.Rate)
		}
	}
	if math.Abs(act.Pos-0.2) > 0.01 {
		t.Fatalf("actuator did not converge to 0.2 rad: got %.4f", act.Pos)
	}

	// Extreme dynamic pressure triggers hinge-moment blowdown.
	act.Step(0.3, 100000.0, -0.5, 1.0, 0.002)
	if !act.BlowdownFlag {
		t.Fatal("expected hinge-moment blowdown flag under excessive qbar*S*c*Ch")
	}

	// Jam fault freezes position.
	act.Fault = FaultJam
	act.FaultParam = 0.05
	if pos := act.Step(0.3, 5000.0, 0, 1.0, 0.01); pos != 0.05 {
		t.Fatalf("jammed actuator moved to %.4f, want 0.05", pos)
	}
}

func TestUtilityBusCascadeAndLandingGearContact(t *testing.T) {
	bus := UtilityBuses{ElecLoadW: 25000, HydLoadW: 15000, ECSBleedKgS: 0.4, NumEngines: 2, EngineRunning: [4]bool{true, false}}
	shaftW, bleed := bus.EvaluateBudgets()
	if shaftW != 40000 || bleed != 0.4 || bus.HydPressureFrac[2] >= 1.0 {
		t.Fatalf("unexpected OEI bus state: W=%.1f bleed=%.2f hyd=%v", shaftW, bleed, bus.HydPressureFrac)
	}

	strut := GearStrutState{
		Spec: GearStrutSpec{
			ID: "main_left", AttachCAD: math3d.Vec3{X: 6.0, Y: -1.5, Z: -0.5},
			UnloadedLenM: 1.2, MaxStrokeM: 0.4, PreloadN: 25000, GasGamma: 1.25,
			DampComp: 40000, DampRebound: 80000, TireRadiusM: 0.35, WheelInertia: 4.0,
			MaxBrakeNm: 12000, HasBrakes: true,
		},
	}
	// Aircraft CG at 1.55 m AGL, attach is 0.5 m below CG -> tip at 1.55 - 0.5 - 1.2 = -0.15 m (compressed 0.15 m).
	fB, mB := strut.EvaluateGearContact(
		1.55, math3d.IdentityQuat(),
		math3d.Vec3{X: 60.0, Z: 1.5}, math3d.Vec3{}, math3d.Vec3{X: 5.5, Y: 0, Z: 0},
		0.8, 0.0, SurfaceDryAsphalt, 0.01,
	)
	if !strut.WOW || fB.Z >= 0 || fB.X >= 0 || mB.Norm() <= 0 {
		t.Fatalf("expected upward (-Z) normal & aft (-X) braking force on touchdown: WOW=%v F=%+v M=%+v", strut.WOW, fB, mB)
	}
	if RunwayFriction(0.15, SurfaceDryAsphalt) <= RunwayFriction(0.15, SurfaceIce)*4.0 {
		t.Fatal("expected dry asphalt friction >> ice friction")
	}
}
