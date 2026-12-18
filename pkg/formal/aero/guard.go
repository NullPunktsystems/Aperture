// Package aero provides pure-Go, zero-allocation runtime invariant guards
// corresponding to the Lean 4 formal proofs in formal/lean/AeroInvariants.
package aero

import "math"

// SpecSHA256 is the canonical SHA-256 digest over formal/lean/AeroInvariants
// sources (sorted relative paths + file bytes) verified by unit tests.
const SpecSHA256 = "38dca82e9ea3688d938b3b6b4317358de5313edfaff36422a8c6623c1dc67efe"

// SpecFiles lists the exact sorted files covered by SpecSHA256.
var SpecFiles = [...]string{
	"AeroInvariants.lean",
	"AeroInvariants/AttitudeSymmetry.lean",
	"AeroInvariants/AxiomCheck.lean",
	"AeroInvariants/MassCG.lean",
	"AeroInvariants/StaticStability.lean",
	"lakefile.toml",
}

// ViolationCode identifies a formal physics or geometry invariant violation.
// Returning a value type keeps hot-path invariant checks strictly zero-alloc.
type ViolationCode uint8

const (
	ViolationNone ViolationCode = iota
	ViolationNonFinite
	ViolationNegativeMass
	ViolationMassSumDrift
	ViolationCGOutsideHull
	ViolationNonPositiveAreaOrMAC
	ViolationStaticStabilitySign
	ViolationQuatNormDrift
	ViolationEulerGimbalLock
	ViolationSymmetryBreak
)

// OK reports whether no invariant was violated.
func (v ViolationCode) OK() bool {
	return v == ViolationNone
}

// String returns a concise diagnostic description for the violation code.
func (v ViolationCode) String() string {
	switch v {
	case ViolationNone:
		return "ok"
	case ViolationNonFinite:
		return "non-finite scalar (NaN/Inf)"
	case ViolationNegativeMass:
		return "negative or non-positive component/total mass"
	case ViolationMassSumDrift:
		return "total mass deviates from exact component sum"
	case ViolationCGOutsideHull:
		return "center of gravity lies outside component convex hull"
	case ViolationNonPositiveAreaOrMAC:
		return "reference area, span, or MAC is non-positive"
	case ViolationStaticStabilitySign:
		return "longitudinal static margin and Cm_alpha signs contradict"
	case ViolationQuatNormDrift:
		return "attitude quaternion squared norm drifted from unity"
	case ViolationEulerGimbalLock:
		return "Euler ZYX pitch angle violates gimbal-safe bound"
	case ViolationSymmetryBreak:
		return "XZ-symmetric wing produced non-zero Cl or Cn at beta=0"
	default:
		return "unknown formal invariant violation"
	}
}

// PointMass represents a discrete mass item at longitudinal station X (m).
type PointMass struct {
	MassKg float64
	X      float64
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// CheckMassCG verifies the Additive Mass & CG Convex-Hull Theorem
// (MassCG.lean: totalMass_append, totalMass_nonneg, cgX_in_convex_hull).
// Zero heap allocations on hot path.
func CheckMassCG(items []PointMass, totalMassKg, cgX, tol float64) ViolationCode {
	if !isFinite(totalMassKg) || !isFinite(cgX) || !isFinite(tol) || tol < 0 {
		return ViolationNonFinite
	}
	if len(items) == 0 {
		if totalMassKg < 0 {
			return ViolationNegativeMass
		}
		return ViolationNone
	}
	var sumM, sumMX float64
	minX := math.Inf(1)
	maxX := math.Inf(-1)
	for i := range items {
		m := items[i].MassKg
		x := items[i].X
		if !isFinite(m) || !isFinite(x) {
			return ViolationNonFinite
		}
		if m < 0 {
			return ViolationNegativeMass
		}
		sumM += m
		sumMX += m * x
		if !isFinite(sumM) || !isFinite(sumMX) {
			return ViolationNonFinite
		}
		if m > 0 {
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
		}
	}
	if totalMassKg < 0 {
		return ViolationNegativeMass
	}
	massTol := tol * math.Max(1.0, math.Abs(sumM))
	if math.Abs(totalMassKg-sumM) > massTol {
		return ViolationMassSumDrift
	}
	if sumM > 0 {
		span := math.Max(1.0, maxX-minX)
		posTol := tol * span
		if cgX < minX-posTol || cgX > maxX+posTol {
			return ViolationCGOutsideHull
		}
		expectedCG := sumMX / sumM
		if !isFinite(expectedCG) {
			return ViolationNonFinite
		}
		if math.Abs(cgX-expectedCG) > posTol {
			return ViolationCGOutsideHull
		}
	}
	return ViolationNone
}

// CheckMassCGBounds verifies that total mass is finite and positive and that
// X_CG lies within [minX, maxX] (within tolerance). Zero heap allocations.
func CheckMassCGBounds(totalMassKg, cgX, minX, maxX, tol float64) ViolationCode {
	if !isFinite(totalMassKg) || !isFinite(cgX) || !isFinite(minX) || !isFinite(maxX) || !isFinite(tol) || tol < 0 {
		return ViolationNonFinite
	}
	if totalMassKg <= 0 {
		return ViolationNegativeMass
	}
	if minX <= maxX {
		span := math.Max(1.0, maxX-minX)
		posTol := tol * span
		if cgX < minX-posTol || cgX > maxX+posTol {
			return ViolationCGOutsideHull
		}
	}
	return ViolationNone
}

// CheckAeroGeometry verifies positive finite reference area, span, and MAC.
// Zero heap allocations.
func CheckAeroGeometry(sRef, bRef, cRef float64) ViolationCode {
	if !isFinite(sRef) || !isFinite(bRef) || !isFinite(cRef) {
		return ViolationNonFinite
	}
	if sRef <= 0 || bRef <= 0 || cRef <= 0 {
		return ViolationNonPositiveAreaOrMAC
	}
	return ViolationNone
}

// CheckStaticStability verifies the Longitudinal Static Stability Sign Theorem
// (StaticStability.lean: staticMargin_pos_iff, longitudinal_static_stability_iff).
// For CL_alpha > 0 and MAC > 0, SM = (X_NP - X_CG) / MAC satisfies
// SM > 0 <=> Cm_alpha < 0 and Cm_alpha ≈ -CL_alpha * SM.
// Zero heap allocations.
func CheckStaticStability(xNP, xCG, mac, clAlpha, cmAlpha, tol float64) ViolationCode {
	if !isFinite(xNP) || !isFinite(xCG) || !isFinite(mac) || !isFinite(clAlpha) || !isFinite(cmAlpha) || !isFinite(tol) || tol < 0 {
		return ViolationNonFinite
	}
	if mac <= 0 {
		return ViolationNonPositiveAreaOrMAC
	}
	if clAlpha <= 0 {
		return ViolationNone
	}
	sm := (xNP - xCG) / mac
	expectedCm := -clAlpha * sm
	if !isFinite(sm) || !isFinite(expectedCm) {
		return ViolationNonFinite
	}
	scale := math.Max(1.0, math.Abs(expectedCm))
	if math.Abs(cmAlpha-expectedCm) > tol*scale {
		return ViolationStaticStabilitySign
	}
	if sm > tol && cmAlpha >= 0 {
		return ViolationStaticStabilitySign
	}
	if sm < -tol && cmAlpha <= 0 {
		return ViolationStaticStabilitySign
	}
	return ViolationNone
}

// CheckUnitQuat verifies quaternion unit norm preservation
// (AttitudeSymmetry.lean: quat_normSq_mul, unit_quat_mul_unit).
// Zero heap allocations.
func CheckUnitQuat(w, x, y, z, tol float64) ViolationCode {
	if !isFinite(w) || !isFinite(x) || !isFinite(y) || !isFinite(z) || !isFinite(tol) || tol < 0 {
		return ViolationNonFinite
	}
	normSq := w*w + x*x + y*y + z*z
	if !isFinite(normSq) {
		return ViolationNonFinite
	}
	if math.Abs(normSq-1.0) > tol {
		return ViolationQuatNormDrift
	}
	return ViolationNone
}

// CheckEulerGimbalSafe verifies Euler ZYX pitch gimbal-safe margin
// (AttitudeSymmetry.lean: euler_zyx_gimbal_safe, euler_zyx_cos_nonsingular).
// Zero heap allocations.
func CheckEulerGimbalSafe(pitchRad, epsRad float64) ViolationCode {
	if !isFinite(pitchRad) || !isFinite(epsRad) || epsRad <= 0 || epsRad >= 0.5*math.Pi {
		return ViolationNonFinite
	}
	limit := 0.5*math.Pi - epsRad
	if math.Abs(pitchRad) > limit {
		return ViolationEulerGimbalLock
	}
	if math.Cos(pitchRad) <= 0 {
		return ViolationEulerGimbalLock
	}
	return ViolationNone
}

// CheckXZSymmetryZeroBeta verifies the XZ-Symmetry Sign-Flip Law
// (AttitudeSymmetry.lean: odd_moment_zero_at_zero_sideslip,
// xz_symmetric_wing_zero_lateral_moments): at beta = 0, Cl = 0 and Cn = 0.
// Zero heap allocations.
func CheckXZSymmetryZeroBeta(betaRad, cl, cn, tol float64) ViolationCode {
	if !isFinite(betaRad) || !isFinite(cl) || !isFinite(cn) || !isFinite(tol) || tol < 0 {
		return ViolationNonFinite
	}
	if math.Abs(betaRad) <= 1e-12 {
		if math.Abs(cl) > tol || math.Abs(cn) > tol {
			return ViolationSymmetryBreak
		}
	}
	return ViolationNone
}
