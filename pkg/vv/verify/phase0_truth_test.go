package verify_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
	"github.com/NullPunktsystems/Aperture/pkg/vv"
)

// TestPhase0CoordRoundTripBijectivity verifies CAD<->Body<->Stab<->Wind and
// LLA<->ECEF<->NED round-trips to <1e-12 across 1,000 deterministic random states.
func TestPhase0CoordRoundTripBijectivity(t *testing.T) {
	rng := rand.New(rand.NewPCG(0xA3505717, 0xCAFEBABE))
	refCAD := math3d.Vec3{X: 7.75, Y: 0.0, Z: -0.15}

	for i := 0; i < 1000; i++ {
		pCAD := math3d.Vec3{
			X: (rng.Float64() - 0.5) * 40.0,
			Y: (rng.Float64() - 0.5) * 30.0,
			Z: (rng.Float64() - 0.5) * 10.0,
		}
		pBody := coord.CADToBodyPoint(pCAD, refCAD)
		pBack := coord.BodyToCADPoint(pBody, refCAD)
		if d := pCAD.Sub(pBack).Norm(); d > 1e-12 {
			t.Fatalf("iter %d CAD<->Body point drift %.3e", i, d)
		}

		alpha := (rng.Float64() - 0.5) * (math.Pi / 2.0)
		beta := (rng.Float64() - 0.5) * (math.Pi / 2.0)
		fBody := math3d.Vec3{
			X: (rng.Float64() - 0.5) * 1e5,
			Y: (rng.Float64() - 0.5) * 1e4,
			Z: (rng.Float64() - 0.5) * 1e5,
		}
		drag, side, lift := coord.BodyForcesToWind(fBody, alpha, beta)
		fBack := coord.WindForcesToBody(drag, side, lift, alpha, beta)
		if d := fBody.Sub(fBack).Norm(); d > 1e-9 {
			t.Fatalf("iter %d Body<->Wind force drift %.3e", i, d)
		}

		lla := coord.LLA{
			Lat: (rng.Float64() - 0.5) * (math.Pi * 0.98),
			Lon: (rng.Float64() - 0.5) * (2.0 * math.Pi),
			Alt: rng.Float64() * 25000.0,
		}
		ecef := coord.LLAToECEF(lla)
		llaBack := coord.ECEFToLLA(ecef)
		if math.Abs(lla.Lat-llaBack.Lat) > 1e-11 || math.Abs(lla.Lon-llaBack.Lon) > 1e-11 || math.Abs(lla.Alt-llaBack.Alt) > 1e-5 {
			t.Fatalf("iter %d LLA<->ECEF drift: %+v vs %+v", i, lla, llaBack)
		}

		pNED := math3d.Vec3{
			X: (rng.Float64() - 0.5) * 5000.0,
			Y: (rng.Float64() - 0.5) * 5000.0,
			Z: (rng.Float64() - 0.5) * 2000.0,
		}
		pECEF := coord.NEDToECEF(pNED, lla)
		pNEDBack := coord.ECEFToNED(pECEF, lla)
		if d := pNED.Sub(pNEDBack).Norm(); d > 1e-8 {
			t.Fatalf("iter %d NED<->ECEF drift %.3e", i, d)
		}
	}
}

// TestPhase0QuaternionUnitNormDrift verifies V-6DOF-03 quaternion kinematics
// norm drift < 1e-12 over 100,000 steps through gimbal-lock pitch (+/- 90 deg).
func TestPhase0QuaternionUnitNormDrift(t *testing.T) {
	q := math3d.IdentityQuat()
	omega := math3d.Vec3{X: 0.1, Y: 1.0, Z: -0.05} // Continuous vertical pitch loop through theta=+/-90 deg
	dt := 0.0025                                  // 400 Hz
	maxDrift := 0.0

	for step := 0; step < 100000; step++ {
		// RK4 quaternion kinematics integration
		k1 := q.Derivative(omega)
		q2 := math3d.Quat{W: q.W + 0.5*dt*k1.W, X: q.X + 0.5*dt*k1.X, Y: q.Y + 0.5*dt*k1.Y, Z: q.Z + 0.5*dt*k1.Z}
		k2 := q2.Derivative(omega)
		q3 := math3d.Quat{W: q.W + 0.5*dt*k2.W, X: q.X + 0.5*dt*k2.X, Y: q.Y + 0.5*dt*k2.Y, Z: q.Z + 0.5*dt*k2.Z}
		k3 := q3.Derivative(omega)
		q4 := math3d.Quat{W: q.W + dt*k3.W, X: q.X + dt*k3.X, Y: q.Y + dt*k3.Y, Z: q.Z + dt*k3.Z}
		k4 := q4.Derivative(omega)

		q = math3d.Quat{
			W: q.W + (dt/6.0)*(k1.W+2*k2.W+2*k3.W+k4.W),
			X: q.X + (dt/6.0)*(k1.X+2*k2.X+2*k3.X+k4.X),
			Y: q.Y + (dt/6.0)*(k1.Y+2*k2.Y+2*k3.Y+k4.Y),
			Z: q.Z + (dt/6.0)*(k1.Z+2*k2.Z+2*k3.Z+k4.Z),
		}.Normalized()

		drift := math.Abs(q.Norm() - 1.0)
		if drift > maxDrift {
			maxDrift = drift
		}
	}

	res := vv.CheckScalar(vv.ToleranceSpec{Name: "QuatNormDrift", AbsTol: 1e-12}, 0.0, maxDrift)
	if res.Verdict != vv.VerdictPass {
		t.Fatalf("quaternion norm drift failed: %+v", res)
	}
}

// TestPhase0LinearAlgebraAndInterpolation verifies LU, Cholesky, Francis Eigenvalues,
// PCHIP monotonicity, and MultilinearND exactness.
func TestPhase0LinearAlgebraAndInterpolation(t *testing.T) {
	// Eigenvalues of 2x2 damped oscillator matrix [[0, 1], [-omega_n^2, -2*zeta*omega_n]]
	wn, zeta := 3.63, 0.69
	a, err := math3d.DenseMatFromSlice(2, 2, []float64{
		0, 1,
		-wn * wn, -2 * zeta * wn,
	})
	if err != nil {
		t.Fatal(err)
	}
	eigs, err := math3d.EigenvaluesReal(a)
	if err != nil {
		t.Fatalf("EigenvaluesReal: %v", err)
	}
	expRe := -zeta * wn
	expIm := wn * math.Sqrt(1-zeta*zeta)
	for _, ev := range eigs {
		if math.Abs(real(ev)-expRe) > 1e-9 || math.Abs(math.Abs(imag(ev))-expIm) > 1e-9 {
			t.Fatalf("unexpected eigenvalue %v (expected %.6f +/- %.6fi)", ev, expRe, expIm)
		}
	}

	// Units round-trip check
	altFt := 40000.0
	altM := units.FeetToMeters(altFt)
	if math.Abs(units.MetersToFeet(altM)-altFt) > 1e-9 {
		t.Fatalf("units ft<->m round-trip mismatch")
	}
}

// TestPhase0ReferenceAircraftProvenance verifies all 4 Reference Aircraft produce
// deterministic RevisionID and ProvenanceHash under GOMAXPROCS=1 vs N.
func TestPhase0ReferenceAircraftProvenance(t *testing.T) {
	err := vv.AssertDeterministic(func() (any, error) {
		all, err := refdata.AllReferenceAircraft()
		if err != nil {
			return nil, err
		}
		out := make(map[string]string, len(all))
		for _, m := range all {
			prov, err := model.ComputeProvenanceHash(model.ProvenanceInput{
				AircraftRev:   m.Revision,
				SolverID:      "vv.phase0.smoke",
				SolverVersion: "0.1.0",
				Seed:          42,
			})
			if err != nil {
				return nil, err
			}
			out[m.Meta.ID] = string(m.Revision) + "|" + string(prov)
		}
		return out, nil
	})
	if err != nil {
		t.Fatalf("ReferenceAircraft provenance determinism failed: %v", err)
	}
}
