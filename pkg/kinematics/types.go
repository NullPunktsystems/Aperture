// Package kinematics provides Aperture's moving-parts articulation, hinge
// kinematics, blank-scratch aircraft creation, swept clearance checking, and
// real-time aerodynamic/RCS/TVC physics deltas in canonical CAD coordinates
// (+X aft, +Y right, +Z up, SI meters), delegating shared rig/mixer primitives
// to Gongjang-core/pkg/kinematics.
package kinematics

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	corekin "github.com/NullPunktsystems/Gongjang-core/pkg/kinematics"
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

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
