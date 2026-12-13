package bridge

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestStepClosedLoop_ControlClampAndNaNGuards(t *testing.T) {
	m, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	adb, err := BuildAeroDBForModel(m)
	if err != nil {
		t.Fatalf("BuildAeroDBForModel: %v", err)
	}
	ca, err := NewCoupledAircraft(m, adb, makeDeckForClass(t, "fighter"), nil)
	if err != nil {
		t.Fatalf("NewCoupledAircraft: %v", err)
	}
	ca.Sim.Flags.FlatEarth = true
	ca.Sim.Flags.DisableEarthRotation = true

	// Set extreme trim bias + extreme stick/pedal/PLA inputs to verify deflection clamp cannot be bypassed.
	var hugeTrim [model.NumControlSlots]float64
	hugeTrim[model.SlotElevator] = 5.0
	hugeTrim[model.SlotAileron] = -5.0
	hugeTrim[model.SlotRudder] = 5.0
	ca.SetTrimControls(hugeTrim)

	st := flight.State6DOF{
		AltM:    5000.0,
		VelBody: math3d.Vec3{X: 220.0},
		Quat:    math3d.IdentityQuat(),
	}
	for i := 0; i < 200; i++ {
		ca.StepClosedLoop(&st, 100.0, -100.0, 100.0, 50.0, 0.01)
		if math.IsNaN(st.AltM) || math.IsInf(st.AltM, 0) || math.Abs(st.Quat.Norm()-1.0) > 1e-12 {
			t.Fatalf("StepClosedLoop extreme inputs diverged at step %d: alt=%v qNorm=%v", i, st.AltM, st.Quat.Norm())
		}
	}

	// NaN/Inf inputs and invalid dt must not corrupt state or panic.
	prevTime := st.TimeS
	ca.StepClosedLoop(&st, math.NaN(), math.Inf(1), math.Inf(-1), math.NaN(), 0.01)
	if math.IsNaN(st.AltM) || math.IsNaN(st.VelBody.X) || math.Abs(st.Quat.Norm()-1.0) > 1e-12 {
		t.Fatalf("StepClosedLoop NaN inputs corrupted state: %+v", st)
	}
	if st.TimeS <= prevTime {
		t.Fatalf("expected valid dt step to advance time: prev=%v cur=%v", prevTime, st.TimeS)
	}

	prevTime = st.TimeS
	ca.StepClosedLoop(&st, 0, 0, 0, 0.5, math.NaN())
	ca.StepClosedLoop(&st, 0, 0, 0, 0.5, -0.01)
	if st.TimeS != prevTime {
		t.Fatalf("invalid dt modified state time: prev=%v cur=%v", prevTime, st.TimeS)
	}

	// Nil receiver/state must not panic.
	var nilCA *CoupledAircraft
	nilCA.StepClosedLoop(&st, 0, 0, 0, 0.5, 0.01)
	ca.StepClosedLoop(nil, 0, 0, 0, 0.5, 0.01)
}
