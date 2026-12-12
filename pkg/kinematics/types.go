// Package kinematics provides Aperture's moving-parts articulation, hinge
// kinematics, blank-scratch aircraft creation, swept clearance checking, and
// real-time aerodynamic/RCS/TVC physics deltas in canonical CAD coordinates
// (+X aft, +Y right, +Z up, SI meters), delegating shared rig/mixer primitives
// to Gongjang-core/pkg/kinematics.
package kinematics

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	corekin "github.com/NullPunktsystems/Gongjang-core/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type (
	PartKind      = corekin.PartKind
	MovingPart    = corekin.MovingPart
	RigState      = corekin.RigState
	ClashReport   = corekin.ClashReport
	PhysicsDeltas = corekin.PhysicsDeltas
)

const (
	KindAileron        = corekin.KindAileron
	KindElevator       = corekin.KindElevator
	KindElevon         = corekin.KindElevon
	KindFlaperon       = corekin.KindFlaperon
	KindRudder         = corekin.KindRudder
	KindFlap           = corekin.KindFlap
	KindSlat           = corekin.KindSlat
	KindSpeedbrake     = corekin.KindSpeedbrake
	KindLandingGear    = corekin.KindLandingGear
	KindWeaponsBayDoor = corekin.KindWeaponsBayDoor
	KindCanopy         = corekin.KindCanopy
	KindTVCNozzle      = corekin.KindTVCNozzle
	KindSwingWing      = corekin.KindSwingWing
	KindPropRotor      = corekin.KindPropRotor
)

var (
	AllPartKinds         = corekin.AllPartKinds
	NewRigState          = corekin.NewRigState
	RotatePointRodrigues = corekin.RotatePointRodrigues
)

// ArticulatedMesh is a watertight 3D mesh produced for a single MovingPart (or sub-element).
type ArticulatedMesh struct {
	PartID   string          `json:"part_id"`
	PartName string          `json:"part_name"`
	Kind     PartKind        `json:"kind"`
	Role     string          `json:"role"` // "control_surface"|"landing_gear"|"tire"|"bay_door"|"canopy"|"nozzle"|"rotor"
	Side     string          `json:"side"` // "center"|"right"|"left"
	Mesh     *mesh.PanelMesh `json:"-"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec3(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func sanitizePartAngleDeg(p MovingPart, angDeg float64) float64 {
	if !isFinite(angDeg) {
		angDeg = p.DefaultDeg
		if !isFinite(angDeg) {
			angDeg = 0
		}
	}
	lo, hi := p.MinAngleDeg, p.MaxAngleDeg
	if isFinite(lo) && isFinite(hi) {
		if lo > hi {
			lo, hi = hi, lo
		}
		if angDeg < lo {
			return lo
		}
		if angDeg > hi {
			return hi
		}
	}
	return angDeg
}
