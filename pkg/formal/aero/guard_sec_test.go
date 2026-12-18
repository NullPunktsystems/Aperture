package aero

import (
	"math"
	"testing"
)

func TestCheckMassCGRejectsIntermediateSumOverflow(t *testing.T) {
	t.Parallel()

	// PoV: Two finite masses whose sum overflows float64 to +Inf, and two finite
	// moments whose sum overflows to +Inf/-Inf -> NaN. Must return ViolationNonFinite,
	// never ViolationNone (+Inf > +Inf is false in IEEE-754!).
	items := []PointMass{
		{MassKg: 1e308, X: 2.0},
		{MassKg: 1e308, X: -2.0},
	}
	if code := CheckMassCG(items, 1e308, 0.0, 1e-6); code != ViolationNonFinite {
		t.Fatalf("VULN-AP-01: CheckMassCG accepted overflowing sumM/sumMX (got %v, want ViolationNonFinite)", code)
	}
}

func TestCheckStaticStabilityRejectsIntermediateOverflow(t *testing.T) {
	t.Parallel()

	// PoV: xNP - xCG overflows to +Inf (or division by tiny MAC overflows to +Inf).
	// Previously math.Abs(cmAlpha - (-Inf)) > tol*(+Inf) evaluated (+Inf > +Inf) == false!
	if code := CheckStaticStability(1e308, -1e308, 1.0, 5.0, -1.0, 1e-6); code != ViolationNonFinite {
		t.Fatalf("VULN-AP-01: CheckStaticStability accepted overflowing SM (got %v, want ViolationNonFinite)", code)
	}
	if code := CheckStaticStability(10.0, 5.0, math.SmallestNonzeroFloat64, 5.0, -1.0, 1e-6); code != ViolationNonFinite {
		t.Fatalf("VULN-AP-01: CheckStaticStability accepted overflowing SM from tiny MAC (got %v, want ViolationNonFinite)", code)
	}
}
