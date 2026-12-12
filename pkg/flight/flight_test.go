package flight

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
)

// linearAeroModel is a clean C172-class linear stability-derivative AeroProvider for 6-DOF V&V.
type linearAeroModel struct {
	ref model.ReferenceGeom
}

func (m linearAeroModel) RefGeom() model.ReferenceGeom { return m.ref }

func (m linearAeroModel) Lookup(in *AeroQuery, out *AeroCoeffs) error {
	de := in.Controls[model.SlotElevator]
	da := in.Controls[model.SlotAileron]
	dr := in.Controls[model.SlotRudder]

	cl := 0.28 + 4.8*in.Alpha + 3.9*in.QHat + 0.43*de
	cd := 0.030 + 0.055*cl*cl
	cy := -0.35*in.Beta + 0.19*dr

	fBody := coord.WindForcesToBody(cd, cy, cl, in.Alpha, in.Beta)
	out.CL, out.CD, out.CY = cl, cd, cy
	out.CX, out.CYBody, out.CZ = fBody.X, fBody.Y, fBody.Z
	out.Cl = -0.09*in.Beta - 0.48*in.PHat + 0.08*in.RHat - 0.17*da + 0.015*dr
	out.Cm = 0.04 - 0.85*in.Alpha - 12.5*in.QHat - 1.15*de
	out.Cn = 0.065*in.Beta - 0.03*in.PHat - 0.11*in.RHat - 0.01*da - 0.065*dr
	return nil
}

type simpleThrustModel struct {
	maxThrustN float64
}

func (s *simpleThrustModel) Evaluate(in *prop.PropQuery, out *prop.PropState) error {
	t := s.maxThrustN * math.Max(0, in.PLA) * (in.Atmo.Rho / 1.225)
	out.ForceBody = math3d.Vec3{X: t}
	out.MomentBody = math3d.Vec3{}
	out.NetThrustN = t
	return nil
}
func (s *simpleThrustModel) Reset(_ *prop.PropQuery) error { return nil }
func (s *simpleThrustModel) Clone() prop.PropulsionModel   { cp := *s; return &cp }

func makeTestAircraft() *Aircraft6DOF {
	iMat := math3d.Mat3{1285, 0, -50, 0, 1825, 0, -50, 0, 2667}
	iInv, _ := iMat.Inv()
	return &Aircraft6DOF{
		Aero:     linearAeroModel{ref: model.ReferenceGeom{SRef: 16.2, BRef: 11.0, CRef: 1.49, MRCCAD: math3d.Vec3{X: 3.0}}},
		Atmo:     StandardAtmo{},
		Prop:     &simpleThrustModel{maxThrustN: 3200.0},
		MassKg:   1043.0,
		CGCAD:    math3d.Vec3{X: 3.0},
		IBody:    iMat,
		IInvBody: iInv,
	}
}

func TestTorqueFreeConservationAndQuaternionDrift(t *testing.T) {
	// Asymmetric rigid body Poinsot motion: zero aero, zero prop, zero gravity, zero Earth rotation.
	iMat := math3d.Mat3{120, 0, 0, 0, 250, 0, 0, 0, 400}
	iInv, _ := iMat.Inv()
	ac := &Aircraft6DOF{
		MassKg: 500, IBody: iMat, IInvBody: iInv,
		Flags: SimIsolationFlags{
			DisableAero: true, DisablePropulsion: true, DisableGravity: true,
			DisableEarthRotation: true, FlatEarth: true,
		},
	}
	st := State6DOF{
		VelBody:   math3d.Vec3{X: 50, Y: 10, Z: -5},
		OmegaBody: math3d.Vec3{X: 1.5, Y: 0.8, Z: 1.2},
		Quat:      math3d.IdentityQuat(),
	}
	var u ControlInput
	energy := func(s State6DOF) float64 {
		return 0.5*s.OmegaBody.Dot(iMat.MulVec(s.OmegaBody)) + 0.5*ac.MassKg*s.VelBody.NormSq()
	}
	angMom := func(s State6DOF) float64 {
		return iMat.MulVec(s.OmegaBody).Norm()
	}
	e0 := energy(st)
	h0 := angMom(st)

	// Integrate 20 seconds at dt = 0.005s (4000 steps) through full 3D tumbling / vertical pitch.
	for i := 0; i < 4000; i++ {
		ac.StepRK4(&st, &u, 0.005)
		if math.Abs(st.Quat.Norm()-1.0) > 1e-12 {
			t.Fatalf("quaternion norm drift exceeded 1e-12 at step %d: %.3e", i, math.Abs(st.Quat.Norm()-1.0))
		}
	}
	if dE := math.Abs(energy(st)-e0) / e0; dE > 1e-10 {
		t.Fatalf("energy conservation violated: dE/E = %.3e (> 1e-10)", dE)
	}
	if dH := math.Abs(angMom(st)-h0) / h0; dH > 1e-10 {
		t.Fatalf("angular momentum conservation violated: dH/H = %.3e (> 1e-10)", dH)
	}
}

func TestWGS84CoriolisDeflection(t *testing.T) {
	// Free-falling point mass dropped from h = 500 m at lat = 45 deg N with Earth rotation enabled.
	// Analytical eastward Coriolis deflection: dE = (1/3) * Omega_E * g * t^3 * cos(lat).
	iMat := math3d.Identity3()
	ac := &Aircraft6DOF{
		MassKg: 100, IBody: iMat, IInvBody: iMat,
		Flags: SimIsolationFlags{DisableAero: true, DisablePropulsion: true, FlatEarth: true},
	}
	lat := 45.0 * math.Pi / 180.0
	st := State6DOF{LatRad: lat, AltM: 500.0, Quat: math3d.IdentityQuat()}
	var u ControlInput
	const tDrop = 10.0
	const dt = 0.005
	for i := 0; i < int(tDrop/dt); i++ {
		ac.StepRK4(&st, &u, dt)
	}
	expectedE := (1.0 / 3.0) * coord.WGS84OmegaE * 9.80665 * math.Pow(tDrop, 3) * math.Cos(lat)
	if math.Abs(st.LonRad-expectedE)/expectedE > 0.01 {
		t.Fatalf("Coriolis eastward deflection = %.5f m, want %.5f m", st.LonRad, expectedE)
	}
}

func TestTrimLinearizeAndFlyingQualities(t *testing.T) {
	ac := makeTestAircraft()
	ac.Flags.FlatEarth = true
	ac.Flags.DisableEarthRotation = true

	tr, err := SolveTrim(ac, TrimRequest{Mode: TrimLevelCruise, TAS: 58.0, AltM: 1500.0})
	if err != nil {
		t.Fatalf("SolveTrim error: %v", err)
	}
	if !tr.Diagnostics.Converged || tr.Diagnostics.FinalResidual > 1e-5 {
		t.Fatalf("Trim failed to converge: %+v", tr.Diagnostics)
	}

	lm := Linearize12(ac, tr.State, tr.Input)
	hq, err := EvaluateFlyingQualities(lm, 8.5)
	if err != nil {
		t.Fatalf("EvaluateFlyingQualities error: %v", err)
	}
	if len(hq.Modes) < 4 {
		t.Fatalf("expected >= 4 classified eigenmodes, got %d: %+v", len(hq.Modes), hq.Modes)
	}

	// Verify Lanchester phugoid approximation T_p ~ pi * sqrt(2) * V / g (~ 26.2 s at 58 m/s).
	foundPh := false
	for _, m := range hq.Modes {
		if m.Name == "Phugoid" {
			foundPh = true
			tLan := math.Pi * math.Sqrt2 * 58.0 / 9.80665
			if math.Abs(m.PeriodS-tLan)/tLan > 0.35 {
				t.Fatalf("phugoid period = %.2f s, expected near Lanchester %.2f s", m.PeriodS, tLan)
			}
		}
	}
	if !foundPh {
		t.Fatalf("Phugoid mode not classified: %+v", hq.Modes)
	}
}

func TestTelemetryRingSPSCAndMonteCarloDeterminism(t *testing.T) {
	ring := NewTelemetryRing(64)
	var wg sync.WaitGroup
	wg.Add(2)
	const n = 500
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			for !ring.Push(TelemetryFrame{TimeS: float64(i)}) {
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			var f TelemetryFrame
			var ok bool
			for {
				if f, ok = ring.Pop(); ok {
					break
				}
			}
			if f.TimeS != float64(i) {
				t.Errorf("out-of-order telemetry frame: got %.0f want %d", f.TimeS, i)
				return
			}
		}
	}()
	wg.Wait()

	// Deterministic Monte Carlo repeatability under fixed baseSeed.
	runOnce := func() []MonteCarloTrialResult {
		res, err := RunMonteCarlo(context.Background(), 16, 42, 4, func(id int, seed uint64, randn func() float64) MonteCarloTrialResult {
			return MonteCarloTrialResult{TrialID: id, Seed: seed, MaxNz: 1.0 + 0.1*randn(), Passed: true}
		})
		if err != nil {
			t.Fatalf("RunMonteCarlo: %v", err)
		}
		return res
	}
	r1, r2 := runOnce(), runOnce()
	for i := range r1 {
		if r1[i] != r2[i] {
			t.Fatalf("Monte Carlo non-deterministic at trial %d: %+v vs %+v", i, r1[i], r2[i])
		}
	}
}

func TestSixDOFZeroAllocAndLatencyBudget(t *testing.T) {
	ac := makeTestAircraft()
	st := State6DOF{AltM: 1500, VelBody: math3d.Vec3{X: 58}, Quat: math3d.IdentityQuat()}
	u := ControlInput{PLA: 0.6}

	allocs := testing.AllocsPerRun(500, func() {
		ac.StepRK4(&st, &u, 0.01)
	})
	if allocs > 0 {
		t.Fatalf("StepRK4 allocated %.1f times/op, want 0", allocs)
	}

	// Verify < 50 us per step (1000 steps < 50 ms).
	start := time.Now()
	for i := 0; i < 1000; i++ {
		ac.StepRK4(&st, &u, 0.01)
	}
	perStep := time.Since(start) / 1000
	if perStep > 50*time.Microsecond {
		t.Fatalf("StepRK4 latency %v exceeded 50us budget", perStep)
	}
}

func TestTrimSteadyTurnSideslipAndOEI(t *testing.T) {
	ac := makeTestAircraft()

	// Level steady turn at 30 deg bank: AltDot must be ~0.
	turnRes, err := SolveTrim(ac, TrimRequest{
		Mode:       TrimSteadyTurn,
		TAS:        60.0,
		AltM:       1500.0,
		BankPhiRad: 30.0 * math.Pi / 180.0,
	})
	if err != nil {
		t.Fatalf("SolveTrim(TrimSteadyTurn): %v", err)
	}
	dTurn := ac.EvaluateDeriv(&turnRes.State, &turnRes.Input, 0)
	if math.Abs(dTurn.AltDot) > 1e-4 {
		t.Fatalf("steady level turn violated AltDot == 0: got AltDot = %.6f m/s", dTurn.AltDot)
	}

	// Steady sideslip at target beta = 5 deg: BetaRad must match target and solve for bank phi.
	targetBeta := 5.0 * math.Pi / 180.0
	slipRes, err := SolveTrim(ac, TrimRequest{
		Mode:    TrimSteadySideslip,
		TAS:     60.0,
		AltM:    1500.0,
		BetaRad: targetBeta,
	})
	if err != nil {
		t.Fatalf("SolveTrim(TrimSteadySideslip): %v", err)
	}
	if math.Abs(slipRes.BetaRad-targetBeta) > 1e-9 {
		t.Fatalf("TrimSteadySideslip BetaRad = %.6f, want %.6f", slipRes.BetaRad, targetBeta)
	}

	// TrimOEI must return an explicit unsupported error.
	if _, err := SolveTrim(ac, TrimRequest{Mode: TrimOEI, TAS: 60.0, AltM: 1500.0}); err == nil {
		t.Fatal("expected TrimOEI to return an explicit unsupported error")
	}
}

func TestEvaluateDerivPopulatesAlphaDotHat(t *testing.T) {
	ac := makeTestAircraft()
	// Non-trimmed high-alpha state so wDot != 0 -> alphaDot != 0.
	st := State6DOF{
		AltM:    1500,
		VelBody: math3d.Vec3{X: 55, Y: 0, Z: 12},
		Quat:    math3d.IdentityQuat(),
	}
	u := ControlInput{PLA: 0.5}
	ac.EvaluateDeriv(&st, &u, 0)
	if math.Abs(ac.aeroQ.AlphaDotHat) < 1e-9 {
		t.Fatalf("expected non-zero AlphaDotHat during pitch/heave acceleration, got %g", ac.aeroQ.AlphaDotHat)
	}
}

func TestAircraft6DOF_NilAndNonFiniteGuards(t *testing.T) {
	ac := makeTestAircraft()
	st := State6DOF{
		AltM:    1000,
		VelBody: math3d.Vec3{X: 100},
		Quat:    math3d.IdentityQuat(),
	}
	// Nil state and nil control must not panic.
	_ = ac.EvaluateDeriv(nil, nil, 0)
	_ = ac.EvaluateDeriv(&st, nil, 0)
	ac.StepRK4(nil, nil, 0.01)
	ac.StepRK4(&st, nil, math.NaN())
	ac.StepRK4(&st, nil, math.Inf(1))
	if math.IsNaN(st.AltM) || math.IsNaN(st.VelBody.X) || st.TimeS != 0 {
		t.Fatalf("non-finite dt corrupted state: %+v", st)
	}
}
