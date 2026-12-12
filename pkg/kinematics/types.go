// Package kinematics provides Aperture's moving-parts articulation, hinge
// kinematics, blank-scratch aircraft creation, swept clearance checking, and
// real-time aerodynamic/RCS/TVC physics deltas in canonical CAD coordinates
// (+X aft, +Y right, +Z up, SI meters).
package kinematics

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// PartKind identifies the kinematic and aerodynamic category of a MovingPart.
type PartKind string

const (
	KindAileron        PartKind = "aileron"
	KindElevator       PartKind = "elevator"
	KindElevon         PartKind = "elevon"
	KindFlaperon       PartKind = "flaperon"
	KindRudder         PartKind = "rudder"
	KindFlap           PartKind = "flap"
	KindSlat           PartKind = "slat"
	KindSpeedbrake     PartKind = "speedbrake"
	KindLandingGear    PartKind = "landing_gear"
	KindWeaponsBayDoor PartKind = "weapons_bay_door"
	KindCanopy         PartKind = "canopy"
	KindTVCNozzle      PartKind = "tvc_nozzle"
	KindSwingWing      PartKind = "swing_wing"
	KindPropRotor      PartKind = "prop_rotor"
)

// AllPartKinds returns all 14 canonical moving-part kinds in deterministic order.
func AllPartKinds() []PartKind {
	return []PartKind{
		KindAileron,
		KindElevator,
		KindElevon,
		KindFlaperon,
		KindRudder,
		KindFlap,
		KindSlat,
		KindSpeedbrake,
		KindLandingGear,
		KindWeaponsBayDoor,
		KindCanopy,
		KindTVCNozzle,
		KindSwingWing,
		KindPropRotor,
	}
}

// IsBidirectional returns true for control surfaces and nozzles whose travel
// spans negative to positive angles (e.g. [-25, +25] deg).
func (k PartKind) IsBidirectional() bool {
	switch k {
	case KindAileron, KindElevator, KindElevon, KindFlaperon, KindRudder, KindTVCNozzle:
		return true
	default:
		return false
	}
}

// DefaultRole returns the canonical render/material role tag for a PartKind.
func (k PartKind) DefaultRole() string {
	switch k {
	case KindLandingGear:
		return "landing_gear"
	case KindWeaponsBayDoor:
		return "bay_door"
	case KindCanopy:
		return "canopy"
	case KindTVCNozzle:
		return "nozzle"
	case KindPropRotor:
		return "rotor"
	default:
		return "control_surface"
	}
}

// MovingPart defines a single articulated mechanism or control surface on an aircraft.
type MovingPart struct {
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Kind          PartKind    `json:"kind"`
	ParentCompID  string      `json:"parent_comp_id"`
	HingeOrigin   math3d.Vec3 `json:"hinge_origin"`
	HingeAxis     math3d.Vec3 `json:"hinge_axis"`
	SpanStartFrac float64     `json:"span_start_frac"`
	SpanEndFrac   float64     `json:"span_end_frac"`
	ChordFrac     float64     `json:"chord_frac"`
	MinAngleDeg   float64     `json:"min_angle_deg"`
	MaxAngleDeg   float64     `json:"max_angle_deg"`
	DefaultDeg    float64     `json:"default_deg"`
	RateDegPerSec float64     `json:"rate_deg_per_sec"`
	Symmetric     bool        `json:"symmetric"`
	AntiSym       bool        `json:"anti_sym,omitempty"` // True for differential roll surfaces (ailerons/flaperons)
	Travel01      float64     `json:"travel_01"`          // Normalized [0..1] deploy or [-1..1] bi-directional
	Dimensions    [3]float64  `json:"dimensions"`         // Mechanism dims: gear [strutL, wheelR, tireW], door/canopy/nozzle [L, W, H/T], prop [radius, chord, blades]
}

// ClampAngle clamps angleDeg to [MinAngleDeg, MaxAngleDeg].
func (p MovingPart) ClampAngle(angleDeg float64) float64 {
	if math.IsNaN(angleDeg) || math.IsInf(angleDeg, 0) {
		return p.DefaultDeg
	}
	lo, hi := p.MinAngleDeg, p.MaxAngleDeg
	if lo > hi {
		lo, hi = hi, lo
	}
	if angleDeg < lo {
		return lo
	}
	if angleDeg > hi {
		return hi
	}
	return angleDeg
}

// AngleFromTravel01 converts a normalized travel value ([0..1] for deployable parts
// or [-1..1] for bi-directional control surfaces) into degrees within [MinAngleDeg, MaxAngleDeg].
func (p MovingPart) AngleFromTravel01(t float64) float64 {
	if math.IsNaN(t) || math.IsInf(t, 0) {
		return p.DefaultDeg
	}
	if p.Kind.IsBidirectional() || (p.MinAngleDeg < 0 && p.MaxAngleDeg > 0) {
		if t < -1 {
			t = -1
		} else if t > 1 {
			t = 1
		}
		if t >= 0 {
			return t * p.MaxAngleDeg
		}
		return -t * p.MinAngleDeg
	}
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return p.MinAngleDeg + t*(p.MaxAngleDeg-p.MinAngleDeg)
}

// Travel01FromAngle converts an angle in degrees into normalized travel ([0..1] or [-1..1]).
func (p MovingPart) Travel01FromAngle(angleDeg float64) float64 {
	a := p.ClampAngle(angleDeg)
	if p.Kind.IsBidirectional() || (p.MinAngleDeg < 0 && p.MaxAngleDeg > 0) {
		if a >= 0 {
			if p.MaxAngleDeg > 1e-12 {
				return a / p.MaxAngleDeg
			}
			return 0
		}
		if p.MinAngleDeg < -1e-12 {
			return -a / p.MinAngleDeg
		}
		return 0
	}
	span := p.MaxAngleDeg - p.MinAngleDeg
	if math.Abs(span) < 1e-12 {
		return 0
	}
	return (a - p.MinAngleDeg) / span
}

// RigState holds the complete moving-parts rig and live articulation values for an aircraft.
type RigState struct {
	Parts          []MovingPart       `json:"parts"`
	Values         map[string]float64 `json:"values"`          // Live deflection in deg (or [0..1] deploy via SetTravel01)
	AnimationPhase float64            `json:"animation_phase"` // Continuous phase (rad) for live demo cycling & rotor spin
}

// NewRigState constructs an initialized empty RigState.
func NewRigState() *RigState {
	return &RigState{
		Values: make(map[string]float64),
	}
}

// Clone returns a deep copy of RigState safe for independent mutation or swept testing.
func (r *RigState) Clone() *RigState {
	if r == nil {
		return NewRigState()
	}
	cp := &RigState{
		Parts:          make([]MovingPart, len(r.Parts)),
		Values:         make(map[string]float64, len(r.Values)),
		AnimationPhase: r.AnimationPhase,
	}
	copy(cp.Parts, r.Parts)
	for k, v := range r.Values {
		cp.Values[k] = v
	}
	return cp
}

// AddPart appends a MovingPart (or replaces an existing part with the same ID)
// and initializes its live value to DefaultDeg if not already set.
func (r *RigState) AddPart(p MovingPart) {
	if r.Values == nil {
		r.Values = make(map[string]float64)
	}
	for i := range r.Parts {
		if r.Parts[i].ID == p.ID {
			r.Parts[i] = p
			if _, ok := r.Values[p.ID]; !ok {
				r.Values[p.ID] = p.DefaultDeg
			}
			return
		}
	}
	r.Parts = append(r.Parts, p)
	if _, ok := r.Values[p.ID]; !ok {
		r.Values[p.ID] = p.DefaultDeg
	}
}

// RemovePart removes the part with the given ID from the rig and its live value map.
func (r *RigState) RemovePart(id string) bool {
	for i := range r.Parts {
		if r.Parts[i].ID == id {
			r.Parts = append(r.Parts[:i], r.Parts[i+1:]...)
			delete(r.Values, id)
			return true
		}
	}
	return false
}

// FindPart looks up a MovingPart by ID.
func (r *RigState) FindPart(id string) (MovingPart, bool) {
	if r == nil {
		return MovingPart{}, false
	}
	for _, p := range r.Parts {
		if p.ID == id {
			return p, true
		}
	}
	return MovingPart{}, false
}

// EffectiveAngleDeg returns the live clamped angle in degrees for part p.
func (r *RigState) EffectiveAngleDeg(p MovingPart) float64 {
	if r != nil && r.Values != nil {
		if v, ok := r.Values[p.ID]; ok {
			return p.ClampAngle(v)
		}
	}
	if math.Abs(p.Travel01) > 1e-12 {
		return p.AngleFromTravel01(p.Travel01)
	}
	return p.ClampAngle(p.DefaultDeg)
}

// SetAngleDeg sets a part's live deflection angle in degrees and synchronizes Travel01.
func (r *RigState) SetAngleDeg(id string, angleDeg float64) {
	if r == nil {
		return
	}
	if r.Values == nil {
		r.Values = make(map[string]float64)
	}
	for i := range r.Parts {
		if r.Parts[i].ID == id {
			clamped := r.Parts[i].ClampAngle(angleDeg)
			r.Values[id] = clamped
			r.Parts[i].Travel01 = r.Parts[i].Travel01FromAngle(clamped)
			return
		}
	}
	r.Values[id] = angleDeg
}

// SetTravel01 sets a part's normalized travel ([0..1] or [-1..1]) and updates Values[id] in degrees.
func (r *RigState) SetTravel01(id string, travel float64) {
	if r == nil {
		return
	}
	if r.Values == nil {
		r.Values = make(map[string]float64)
	}
	for i := range r.Parts {
		if r.Parts[i].ID == id {
			ang := r.Parts[i].AngleFromTravel01(travel)
			r.Values[id] = ang
			r.Parts[i].Travel01 = r.Parts[i].Travel01FromAngle(ang)
			return
		}
	}
}

// DeployFraction returns [0..1] indicating how deployed/extended a part is at its live angle.
// For landing gear, 0 deg is fully deployed (1.0) and MaxAngleDeg (90 deg) is retracted (0.0).
// For flaps, slats, speedbrakes, bay doors, canopy, and swing-wing, 0 deg is stowed (0.0) and MaxAngleDeg is deployed (1.0).
func (r *RigState) DeployFraction(p MovingPart) float64 {
	ang := r.EffectiveAngleDeg(p)
	span := p.MaxAngleDeg - p.MinAngleDeg
	if math.Abs(span) < 1e-12 {
		return 0
	}
	if p.Kind == KindLandingGear {
		// 0 deg = deployed down (1.0), 90 deg = retracted flush (0.0)
		frac := 1.0 - (ang-p.MinAngleDeg)/span
		return clamp01(frac)
	}
	if p.Kind.IsBidirectional() {
		maxAbs := math.Max(math.Abs(p.MinAngleDeg), math.Abs(p.MaxAngleDeg))
		if maxAbs < 1e-12 {
			return 0
		}
		return clamp01(math.Abs(ang) / maxAbs)
	}
	return clamp01((ang - p.MinAngleDeg) / span)
}

// StepAnimation advances AnimationPhase by dtSec (in seconds) and smoothly cycles
// control surfaces if demoCycle is true.
func (r *RigState) StepAnimation(dtSec float64, demoCycle bool) {
	if r == nil || dtSec <= 0 {
		return
	}
	r.AnimationPhase += dtSec * 2.0 * math.Pi * 1.5 // 1.5 rev/s base phase
	if !demoCycle {
		return
	}
	s := math.Sin(r.AnimationPhase * 0.25)
	u := 0.5 * (1.0 - math.Cos(r.AnimationPhase*0.2))
	for i := range r.Parts {
		p := r.Parts[i]
		switch p.Kind {
		case KindAileron, KindElevator, KindElevon, KindFlaperon, KindRudder, KindTVCNozzle:
			r.SetTravel01(p.ID, 0.75*s)
		case KindFlap, KindSlat, KindSpeedbrake, KindWeaponsBayDoor, KindCanopy, KindSwingWing:
			r.SetTravel01(p.ID, u)
		case KindLandingGear:
			r.SetTravel01(p.ID, u)
		case KindPropRotor:
			// Rotor spins directly from AnimationPhase in BuildArticulatedMeshes.
		}
	}
}

// ArticulatedMesh is a watertight 3D mesh produced for a single MovingPart (or sub-element).
type ArticulatedMesh struct {
	PartID   string          `json:"part_id"`
	PartName string          `json:"part_name"`
	Kind     PartKind        `json:"kind"`
	Role     string          `json:"role"` // "control_surface"|"landing_gear"|"tire"|"bay_door"|"canopy"|"nozzle"|"rotor"
	Side     string          `json:"side"` // "center"|"right"|"left"
	Mesh     *mesh.PanelMesh `json:"-"`
}

// ClashReport describes a geometric interference detected between two moving parts
// along their swept articulation envelope.
type ClashReport struct {
	PartA        string      `json:"part_a"`
	PartB        string      `json:"part_b"`
	TravelFrac   float64     `json:"travel_frac"`
	PenetrationM float64     `json:"penetration_m"`
	LocationCAD  math3d.Vec3 `json:"location_cad"`
	Severity     string      `json:"severity"` // "warning" | "critical"
	Message      string      `json:"message"`
}

// PhysicsDeltas summarizes the instantaneous aerodynamic, stealth RCS, and thrust-vectoring
// effects of the current RigState articulation.
type PhysicsDeltas struct {
	DeltaCD0         float64 `json:"delta_cd0"`           // Parasite drag increment (drag counts / 10000)
	DeltaCLMax       float64 `json:"delta_cl_max"`        // Maximum lift coefficient increment (flaps/slats)
	DeltaRCSdB       float64 `json:"delta_rcs_db"`        // Radar cross-section penalty (dB)
	TVCPitchMomentNm float64 `json:"tvc_pitch_moment_nm"` // Thrust-vectoring pitching moment (N*m)
	TVCYawMomentNm   float64 `json:"tvc_yaw_moment_nm"`   // Thrust-vectoring yawing moment (N*m)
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
