// Package kinematics delegates generic rigid-body kinematic chain joints and
// forward kinematics to Gongjang-core/pkg/kinematics/chain, retaining
// Aperture's aerospace mechanisms and tilt-propulsor solvers.
package kinematics

import (
	"math"

	corechain "github.com/NullPunktsystems/Gongjang-core/pkg/kinematics/chain"
)

type (
	JointKind      = corechain.JointKind
	Mat4           = corechain.Mat4
	Transform      = corechain.Transform
	Joint          = corechain.Joint
	JointValue     = corechain.JointValue
	JointPose      = corechain.JointPose
	KinematicChain = corechain.KinematicChain
)

const (
	RevoluteHinge     = corechain.RevoluteHinge
	PrismaticActuator = corechain.PrismaticActuator
	HelicalFold       = corechain.HelicalFold
	Gimbal2Axis       = corechain.Gimbal2Axis

	PresetRetracted    = corechain.PresetRetracted
	PresetIntermediate = corechain.PresetIntermediate
	PresetDeployed     = corechain.PresetDeployed
)

var (
	Identity4               = corechain.Identity4
	IdentityTransform       = corechain.IdentityTransform
	RotationAboutAxisMatrix = corechain.RotationAboutAxisMatrix
	TransformAboutPivot     = corechain.TransformAboutPivot
	NewKinematicChain       = corechain.NewKinematicChain
)

func degToRad(d float64) float64 { return d * (math.Pi / 180.0) }
func radToDeg(r float64) float64 { return r * (180.0 / math.Pi) }

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

//syubil:no_nan
func clampFinite(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func slewScalar(cur, tgt, maxStep float64) float64 {
	d := tgt - cur
	if math.Abs(d) <= maxStep {
		return tgt
	}
	if d > 0 {
		return cur + maxStep
	}
	return cur - maxStep
}
