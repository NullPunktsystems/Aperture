// Package gear provides parametric 3D landing-gear assemblies (tricycle,
// taildragger, quadricycle, and skid), watertight 3D triangle mesh generation,
// 3D retraction kinematics with CG and inertia-tensor shifts, wheel-bay stowage
// clearance checks, and direct coupling into pkg/structures/layout ground handling.
package gear

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// ErrInvalidGearConfig is returned when a GearSystemConfig or solver argument
// contains non-finite numbers or non-physical dimensions.
var ErrInvalidGearConfig = errors.New("gear: invalid configuration")

// Arrangement identifies the landing-gear layout topology.
type Arrangement string

const (
	ArrangementTricycle    Arrangement = "tricycle"
	ArrangementTaildragger Arrangement = "taildragger"
	ArrangementQuadricycle Arrangement = "quadricycle"
	ArrangementSkid        Arrangement = "skid"
)

// AssemblyRole tags the structural station of an individual gear leg or skid.
type AssemblyRole string

const (
	RoleNose      AssemblyRole = "nose"
	RoleTail      AssemblyRole = "tail"
	RoleLeftMain  AssemblyRole = "left_main"
	RoleRightMain AssemblyRole = "right_main"
	RoleFwdLeft   AssemblyRole = "fwd_left"
	RoleFwdRight  AssemblyRole = "fwd_right"
	RoleRearLeft  AssemblyRole = "rear_left"
	RoleRearRight AssemblyRole = "rear_right"
	RoleLeftSkid  AssemblyRole = "left_skid"
	RoleRightSkid AssemblyRole = "right_skid"
)

// RetractionDirection specifies the 3D retraction swing direction from deployed
// (deployFrac = 1) to stowed (deployFrac = 0) in canonical CAD coordinates
// (+X aft, +Y right, +Z up).
type RetractionDirection string

const (
	RetractFixed      RetractionDirection = "fixed"
	RetractForward    RetractionDirection = "forward"
	RetractAft        RetractionDirection = "aft"
	RetractInboard    RetractionDirection = "inboard"
	RetractOutboard   RetractionDirection = "outboard"
	RetractCustomAxis RetractionDirection = "custom"
)

// Mesh SurfaceID tags assigned to sub-shells in BuildGearMesh.
const (
	SurfStrut   uint32 = 1
	SurfPiston  uint32 = 2
	SurfTire    uint32 = 3
	SurfHub     uint32 = 4
	SurfFairing uint32 = 5
	SurfSkid    uint32 = 6
	SurfBayBox  uint32 = 7
)

// BogieSpec defines single-wheel or multi-wheel bogie truck geometry.
type BogieSpec struct {
	WheelsPerAxle  int     `json:"wheels_per_axle"`  // 1 = single, 2 = dual, 4 = quad
	TandemAxles    int     `json:"tandem_axles"`     // 1 = single axle, 2 = dual-tandem, 3 = tri-axle
	TrackSpacingM  float64 `json:"track_spacing_m"`  // Lateral center-to-center wheel spacing (m)
	TandemSpacingM float64 `json:"tandem_spacing_m"` // Longitudinal axle-to-axle spacing (m)
	BeamDiameterM  float64 `json:"beam_diameter_m"`  // Bogie beam outer diameter (m)
}

// WheelPantSpec configures an optional streamlined fairing (spat) enclosing a wheel.
type WheelPantSpec struct {
	Enabled       bool    `json:"enabled"`
	LengthM       float64 `json:"length_m"`        // Total fairing length (m); 0 derives 2.4 * TireDiameterM
	WidthM        float64 `json:"width_m"`         // Max fairing width (m); 0 derives 1.35 * TireWidthM
	HeightM       float64 `json:"height_m"`        // Max fairing height (m); 0 derives 1.12 * TireDiameterM
	ClearanceBotM float64 `json:"clearance_bot_m"` // Bottom tire exposure below fairing skirt (m)
}

// WheelSpec defines tire torus, wheel rim/hub cylinder, optional fairing, and bogie layout.
type WheelSpec struct {
	TireDiameterM float64        `json:"tire_diameter_m"` // Outer tire diameter (m)
	TireWidthM    float64        `json:"tire_width_m"`    // Tire section width (m)
	RimDiameterM  float64        `json:"rim_diameter_m"`  // Metallic wheel rim diameter (m); 0 derives 0.52 * TireDiameterM
	Bogie         BogieSpec      `json:"bogie"`
	WheelPant     *WheelPantSpec `json:"wheel_pant,omitempty"`
}

// SkidSpec defines tubular landing-skid runner and cross-tube dimensions for ArrangementSkid.
type SkidSpec struct {
	RunnerLengthM    float64 `json:"runner_length_m"`      // Flat ground-contact runner length (m)
	RunnerRadiusM    float64 `json:"runner_radius_m"`      // Runner tube outer radius (m)
	TipTurnUpLengthM float64 `json:"tip_turn_up_length_m"` // Forward curved ski-tip length (m)
	TipTurnUpHeightM float64 `json:"tip_turn_up_height_m"` // Forward ski-tip vertical rise (m)
	FwdStrutOffsetXM float64 `json:"fwd_strut_offset_x_m"` // Forward cross-tube X offset relative to AttachCAD.X (m)
	AftStrutOffsetXM float64 `json:"aft_strut_offset_x_m"` // Aft cross-tube X offset relative to AttachCAD.X (m)
	CrossTubeRadiusM float64 `json:"cross_tube_radius_m"`  // Cross-tube outer radius (m)
}

// RetractionSpec defines 3D retraction hinge axis and bay door coupling for one assembly.
type RetractionSpec struct {
	Direction       RetractionDirection `json:"direction"`
	MaxAngleDeg     float64             `json:"max_angle_deg"`     // Retraction swing angle at deployFrac=0 (deg, [0, 135])
	CustomHingeAxis math3d.Vec3         `json:"custom_hinge_axis"` // Unit axis in CAD frame when Direction == RetractCustomAxis
	DoorAreaM2      float64             `json:"door_area_m2"`      // Exposed wheel-bay door area (m^2); 0 derives from bay/assembly
}

// BayEnvelope defines the axis-aligned internal wheel-bay keep-in volume in CAD coordinates.
type BayEnvelope struct {
	Name              string       `json:"name"`
	Bounds            math3d.BBox3 `json:"bounds"`
	MinWallClearanceM float64      `json:"min_wall_clearance_m"`
}

// AssemblyConfig specifies one landing-gear strut/wheel or skid assembly.
type AssemblyConfig struct {
	ID                  string         `json:"id"`
	Role                AssemblyRole   `json:"role"`
	AttachCAD           math3d.Vec3    `json:"attach_cad"`            // Trunnion pivot in CAD frame (+X aft, +Y right, +Z up, m)
	UncompressedLengthM float64        `json:"uncompressed_length_m"` // Extended strut length from AttachCAD to axle (m)
	StaticStrokeM       float64        `json:"static_stroke_m"`       // 1g static oleo compression stroke (m)
	MaxStrokeM          float64        `json:"max_stroke_m"`          // Full dynamic oleo stroke (m)
	StrutDiameterM      float64        `json:"strut_diameter_m"`      // Outer oleo cylinder diameter (m)
	RakeDeg             float64        `json:"rake_deg"`              // Longitudinal strut tilt in X-Z plane (+deg tilts axle aft +X)
	SplayDeg            float64        `json:"splay_deg"`             // Lateral strut cant in Y-Z plane (+deg tilts axle away from Y=0)
	TrailM              float64        `json:"trail_m"`               // Caster mechanical trail shifting axle +X aft of strut tip (m)
	StreamlinedStrut    bool           `json:"streamlined_strut"`     // Airfoil-faired strut vs circular cylinder
	MassKg              float64        `json:"mass_kg"`               // Total assembly mass (kg); 0 estimates from dimensions
	Wheel               WheelSpec      `json:"wheel"`
	Skid                *SkidSpec      `json:"skid,omitempty"`
	Retraction          RetractionSpec `json:"retraction"`
	Bay                 *BayEnvelope   `json:"bay,omitempty"`
}

// GearSystemConfig defines a complete multi-assembly aircraft landing-gear system.
type GearSystemConfig struct {
	ComponentID            uint32           `json:"component_id"`
	Arrangement            Arrangement      `json:"arrangement"`
	Assemblies             []AssemblyConfig `json:"assemblies"`
	IncludeBayBoxesInMesh  bool             `json:"include_bay_boxes_in_mesh"`
	MainDoorsCloseWhenDown bool             `json:"main_doors_close_when_down"` // Pre-closing main bay doors (open only during transit)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec3(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

func isFiniteMat3(m math3d.Mat3) bool {
	for _, v := range m {
		if !isFinite(v) {
			return false
		}
	}
	return true
}

// Validate checks finite-value invariants and physical dimension bounds across cfg.
func (cfg GearSystemConfig) Validate() error {
	switch cfg.Arrangement {
	case ArrangementTricycle, ArrangementTaildragger, ArrangementQuadricycle, ArrangementSkid:
	default:
		return fmt.Errorf("%w: unsupported arrangement %q", ErrInvalidGearConfig, cfg.Arrangement)
	}
	if len(cfg.Assemblies) == 0 {
		return fmt.Errorf("%w: at least one gear assembly is required", ErrInvalidGearConfig)
	}
	for i, a := range cfg.Assemblies {
		if err := validateAssembly(i, cfg.Arrangement, a); err != nil {
			return err
		}
	}
	return nil
}

func validateAssembly(idx int, arr Arrangement, a AssemblyConfig) error {
	tag := a.ID
	if tag == "" {
		tag = fmt.Sprintf("assembly[%d]", idx)
	}
	if !isFiniteVec3(a.AttachCAD) {
		return fmt.Errorf("%w: %s has non-finite AttachCAD", ErrInvalidGearConfig, tag)
	}
	if !isFinite(a.UncompressedLengthM) || a.UncompressedLengthM <= 0.02 {
		return fmt.Errorf("%w: %s UncompressedLengthM (%.4f) must be > 0.02 m", ErrInvalidGearConfig, tag, a.UncompressedLengthM)
	}
	if !isFinite(a.StaticStrokeM) || a.StaticStrokeM < 0 {
		return fmt.Errorf("%w: %s StaticStrokeM (%.4f) must be >= 0", ErrInvalidGearConfig, tag, a.StaticStrokeM)
	}
	if !isFinite(a.MaxStrokeM) || a.MaxStrokeM < a.StaticStrokeM {
		return fmt.Errorf("%w: %s MaxStrokeM (%.4f) must be >= StaticStrokeM (%.4f)", ErrInvalidGearConfig, tag, a.MaxStrokeM, a.StaticStrokeM)
	}
	if a.MaxStrokeM >= 0.85*a.UncompressedLengthM {
		return fmt.Errorf("%w: %s MaxStrokeM (%.4f) exceeds 85%% of UncompressedLengthM (%.4f)", ErrInvalidGearConfig, tag, a.MaxStrokeM, a.UncompressedLengthM)
	}
	if !isFinite(a.StrutDiameterM) || a.StrutDiameterM <= 0.005 {
		return fmt.Errorf("%w: %s StrutDiameterM (%.4f) must be > 0.005 m", ErrInvalidGearConfig, tag, a.StrutDiameterM)
	}
	if !isFinite(a.RakeDeg) || math.Abs(a.RakeDeg) > 65 {
		return fmt.Errorf("%w: %s RakeDeg (%.2f) must be within [-65, 65] deg", ErrInvalidGearConfig, tag, a.RakeDeg)
	}
	if !isFinite(a.SplayDeg) || math.Abs(a.SplayDeg) > 65 {
		return fmt.Errorf("%w: %s SplayDeg (%.2f) must be within [-65, 65] deg", ErrInvalidGearConfig, tag, a.SplayDeg)
	}
	if !isFinite(a.TrailM) || math.Abs(a.TrailM) > 1.5 {
		return fmt.Errorf("%w: %s TrailM (%.4f) out of physical range", ErrInvalidGearConfig, tag, a.TrailM)
	}
	if !isFinite(a.MassKg) || a.MassKg < 0 {
		return fmt.Errorf("%w: %s MassKg (%.3f) must be >= 0", ErrInvalidGearConfig, tag, a.MassKg)
	}

	if arr == ArrangementSkid || a.Skid != nil {
		if a.Skid == nil {
			return fmt.Errorf("%w: %s in skid arrangement requires Skid spec", ErrInvalidGearConfig, tag)
		}
		sk := a.Skid
		if !isFinite(sk.RunnerLengthM) || sk.RunnerLengthM <= 0.1 ||
			!isFinite(sk.RunnerRadiusM) || sk.RunnerRadiusM <= 0.004 ||
			!isFinite(sk.TipTurnUpLengthM) || sk.TipTurnUpLengthM < 0 ||
			!isFinite(sk.TipTurnUpHeightM) || sk.TipTurnUpHeightM < 0 ||
			!isFinite(sk.FwdStrutOffsetXM) || !isFinite(sk.AftStrutOffsetXM) ||
			!isFinite(sk.CrossTubeRadiusM) || sk.CrossTubeRadiusM < 0 {
			return fmt.Errorf("%w: %s has invalid Skid dimensions", ErrInvalidGearConfig, tag)
		}
	} else {
		if !isFinite(a.Wheel.TireDiameterM) || a.Wheel.TireDiameterM <= 0.04 {
			return fmt.Errorf("%w: %s TireDiameterM (%.4f) must be > 0.04 m", ErrInvalidGearConfig, tag, a.Wheel.TireDiameterM)
		}
		if !isFinite(a.Wheel.TireWidthM) || a.Wheel.TireWidthM <= 0.01 || a.Wheel.TireWidthM >= a.Wheel.TireDiameterM {
			return fmt.Errorf("%w: %s TireWidthM (%.4f) must be in (0.01, TireDiameterM)", ErrInvalidGearConfig, tag, a.Wheel.TireWidthM)
		}
		if !isFinite(a.Wheel.RimDiameterM) || a.Wheel.RimDiameterM < 0 || a.Wheel.RimDiameterM >= 0.92*a.Wheel.TireDiameterM {
			return fmt.Errorf("%w: %s RimDiameterM (%.4f) out of bounds", ErrInvalidGearConfig, tag, a.Wheel.RimDiameterM)
		}
		if a.Wheel.Bogie.WheelsPerAxle < 0 || a.Wheel.Bogie.WheelsPerAxle > 6 ||
			a.Wheel.Bogie.TandemAxles < 0 || a.Wheel.Bogie.TandemAxles > 4 ||
			!isFinite(a.Wheel.Bogie.TrackSpacingM) || a.Wheel.Bogie.TrackSpacingM < 0 ||
			!isFinite(a.Wheel.Bogie.TandemSpacingM) || a.Wheel.Bogie.TandemSpacingM < 0 ||
			!isFinite(a.Wheel.Bogie.BeamDiameterM) || a.Wheel.Bogie.BeamDiameterM < 0 {
			return fmt.Errorf("%w: %s invalid Bogie parameters", ErrInvalidGearConfig, tag)
		}
		if wp := a.Wheel.WheelPant; wp != nil {
			if !isFinite(wp.LengthM) || wp.LengthM < 0 ||
				!isFinite(wp.WidthM) || wp.WidthM < 0 ||
				!isFinite(wp.HeightM) || wp.HeightM < 0 ||
				!isFinite(wp.ClearanceBotM) || wp.ClearanceBotM < 0 {
				return fmt.Errorf("%w: %s invalid WheelPant dimensions", ErrInvalidGearConfig, tag)
			}
		}
	}

	switch a.Retraction.Direction {
	case "", RetractFixed:
	case RetractForward, RetractAft, RetractInboard, RetractOutboard, RetractCustomAxis:
		if !isFinite(a.Retraction.MaxAngleDeg) || a.Retraction.MaxAngleDeg < 0 || a.Retraction.MaxAngleDeg > 135 {
			return fmt.Errorf("%w: %s MaxAngleDeg (%.2f) must be in [0, 135]", ErrInvalidGearConfig, tag, a.Retraction.MaxAngleDeg)
		}
		if a.Retraction.Direction == RetractCustomAxis {
			if !isFiniteVec3(a.Retraction.CustomHingeAxis) || a.Retraction.CustomHingeAxis.NormSq() < 1e-12 {
				return fmt.Errorf("%w: %s custom retraction requires non-zero CustomHingeAxis", ErrInvalidGearConfig, tag)
			}
		}
	default:
		return fmt.Errorf("%w: %s unsupported retraction direction %q", ErrInvalidGearConfig, tag, a.Retraction.Direction)
	}
	if !isFinite(a.Retraction.DoorAreaM2) || a.Retraction.DoorAreaM2 < 0 {
		return fmt.Errorf("%w: %s DoorAreaM2 must be >= 0", ErrInvalidGearConfig, tag)
	}

	if a.Bay != nil {
		b := a.Bay.Bounds
		if !isFiniteVec3(b.Min) || !isFiniteVec3(b.Max) || b.IsEmpty() {
			return fmt.Errorf("%w: %s Bay.Bounds must be finite and non-empty", ErrInvalidGearConfig, tag)
		}
		if !isFinite(a.Bay.MinWallClearanceM) || a.Bay.MinWallClearanceM < 0 {
			return fmt.Errorf("%w: %s Bay.MinWallClearanceM must be >= 0", ErrInvalidGearConfig, tag)
		}
	}
	return nil
}

// DefaultTricycleConfig returns a physically realistic retractable tricycle landing-gear
// baseline (nose gear retracting forward, left/right main gears retracting inboard).
func DefaultTricycleConfig() GearSystemConfig {
	return GearSystemConfig{
		ComponentID: 32,
		Arrangement: ArrangementTricycle,
		Assemblies: []AssemblyConfig{
			{
				ID:                  "nose_gear",
				Role:                RoleNose,
				AttachCAD:           math3d.Vec3{X: 1.25, Y: 0.0, Z: -0.35},
				UncompressedLengthM: 0.72,
				StaticStrokeM:       0.10,
				MaxStrokeM:          0.22,
				StrutDiameterM:      0.085,
				RakeDeg:             4.0,
				TrailM:              0.055,
				MassKg:              24.0,
				Wheel:               WheelSpec{TireDiameterM: 0.38, TireWidthM: 0.13},
				Retraction:          RetractionSpec{Direction: RetractForward, MaxAngleDeg: 90.0},
				Bay: &BayEnvelope{
					Name:   "nose_wheel_bay",
					Bounds: math3d.BBox3{Min: math3d.Vec3{X: 0.15, Y: -0.25, Z: -0.74}, Max: math3d.Vec3{X: 1.45, Y: 0.25, Z: -0.05}},
				},
			},
			{
				ID:                  "left_main_gear",
				Role:                RoleLeftMain,
				AttachCAD:           math3d.Vec3{X: 4.10, Y: -1.45, Z: -0.30},
				UncompressedLengthM: 0.78,
				StaticStrokeM:       0.11,
				MaxStrokeM:          0.25,
				StrutDiameterM:      0.105,
				MassKg:              46.0,
				Wheel:               WheelSpec{TireDiameterM: 0.52, TireWidthM: 0.18},
				Retraction:          RetractionSpec{Direction: RetractInboard, MaxAngleDeg: 90.0},
				Bay: &BayEnvelope{
					Name:   "left_main_bay",
					Bounds: math3d.BBox3{Min: math3d.Vec3{X: 3.72, Y: -1.62, Z: -0.62}, Max: math3d.Vec3{X: 4.48, Y: -0.25, Z: -0.02}},
				},
			},
			{
				ID:                  "right_main_gear",
				Role:                RoleRightMain,
				AttachCAD:           math3d.Vec3{X: 4.10, Y: 1.45, Z: -0.30},
				UncompressedLengthM: 0.78,
				StaticStrokeM:       0.11,
				MaxStrokeM:          0.25,
				StrutDiameterM:      0.105,
				MassKg:              46.0,
				Wheel:               WheelSpec{TireDiameterM: 0.52, TireWidthM: 0.18},
				Retraction:          RetractionSpec{Direction: RetractInboard, MaxAngleDeg: 90.0},
				Bay: &BayEnvelope{
					Name:   "right_main_bay",
					Bounds: math3d.BBox3{Min: math3d.Vec3{X: 3.72, Y: 0.25, Z: -0.62}, Max: math3d.Vec3{X: 4.48, Y: 1.62, Z: -0.02}},
				},
			},
		},
	}
}

// DefaultTaildraggerConfig returns a fixed streamlined taildragger landing-gear baseline
// with forward main gears (streamlined struts + optional wheel pants) and a steerable tailwheel.
func DefaultTaildraggerConfig(withWheelPants bool) GearSystemConfig {
	var pant *WheelPantSpec
	if withWheelPants {
		pant = &WheelPantSpec{Enabled: true}
	}
	return GearSystemConfig{
		ComponentID: 33,
		Arrangement: ArrangementTaildragger,
		Assemblies: []AssemblyConfig{
			{
				ID:                  "left_main_gear",
				Role:                RoleLeftMain,
				AttachCAD:           math3d.Vec3{X: 1.85, Y: -0.65, Z: -0.32},
				UncompressedLengthM: 0.74,
				StaticStrokeM:       0.08,
				MaxStrokeM:          0.19,
				StrutDiameterM:      0.075,
				RakeDeg:             -6.0,
				SplayDeg:            18.0,
				StreamlinedStrut:    true,
				MassKg:              21.0,
				Wheel:               WheelSpec{TireDiameterM: 0.44, TireWidthM: 0.15, WheelPant: pant},
				Retraction:          RetractionSpec{Direction: RetractFixed},
			},
			{
				ID:                  "right_main_gear",
				Role:                RoleRightMain,
				AttachCAD:           math3d.Vec3{X: 1.85, Y: 0.65, Z: -0.32},
				UncompressedLengthM: 0.74,
				StaticStrokeM:       0.08,
				MaxStrokeM:          0.19,
				StrutDiameterM:      0.075,
				RakeDeg:             -6.0,
				SplayDeg:            18.0,
				StreamlinedStrut:    true,
				MassKg:              21.0,
				Wheel:               WheelSpec{TireDiameterM: 0.44, TireWidthM: 0.15, WheelPant: pant},
				Retraction:          RetractionSpec{Direction: RetractFixed},
			},
			{
				ID:                  "tail_gear",
				Role:                RoleTail,
				AttachCAD:           math3d.Vec3{X: 6.40, Y: 0.0, Z: -0.18},
				UncompressedLengthM: 0.34,
				StaticStrokeM:       0.04,
				MaxStrokeM:          0.09,
				StrutDiameterM:      0.042,
				RakeDeg:             18.0,
				TrailM:              0.04,
				StreamlinedStrut:    true,
				MassKg:              5.5,
				Wheel:               WheelSpec{TireDiameterM: 0.18, TireWidthM: 0.065},
				Retraction:          RetractionSpec{Direction: RetractFixed},
			},
		},
	}
}

// DefaultQuadricycleConfig returns a 4-post quadricycle utility/cargo gear configuration.
func DefaultQuadricycleConfig() GearSystemConfig {
	mkPost := func(id string, role AssemblyRole, x, y float64, dir RetractionDirection) AssemblyConfig {
		return AssemblyConfig{
			ID:                  id,
			Role:                role,
			AttachCAD:           math3d.Vec3{X: x, Y: y, Z: -0.35},
			UncompressedLengthM: 0.68,
			StaticStrokeM:       0.09,
			MaxStrokeM:          0.20,
			StrutDiameterM:      0.095,
			MassKg:              32.0,
			Wheel:               WheelSpec{TireDiameterM: 0.46, TireWidthM: 0.16, Bogie: BogieSpec{WheelsPerAxle: 2, TrackSpacingM: 0.24}},
			Retraction:          RetractionSpec{Direction: dir, MaxAngleDeg: 90.0},
		}
	}
	return GearSystemConfig{
		ComponentID: 34,
		Arrangement: ArrangementQuadricycle,
		Assemblies: []AssemblyConfig{
			mkPost("fwd_left_gear", RoleFwdLeft, 1.90, -1.05, RetractAft),
			mkPost("fwd_right_gear", RoleFwdRight, 1.90, 1.05, RetractAft),
			mkPost("rear_left_gear", RoleRearLeft, 4.90, -1.05, RetractForward),
			mkPost("rear_right_gear", RoleRearRight, 4.90, 1.05, RetractForward),
		},
	}
}

// DefaultSkidConfig returns a bilateral tubular rotorcraft/UAV skid gear configuration.
func DefaultSkidConfig() GearSystemConfig {
	mkSkid := func(id string, role AssemblyRole, y float64) AssemblyConfig {
		return AssemblyConfig{
			ID:                  id,
			Role:                role,
			AttachCAD:           math3d.Vec3{X: 2.40, Y: y * 0.62, Z: -0.35},
			UncompressedLengthM: 0.54,
			StaticStrokeM:       0.035,
			MaxStrokeM:          0.095,
			StrutDiameterM:      0.055,
			SplayDeg:            28.0,
			StreamlinedStrut:    true,
			MassKg:              16.5,
			Skid: &SkidSpec{
				RunnerLengthM:    2.40,
				RunnerRadiusM:    0.032,
				TipTurnUpLengthM: 0.34,
				TipTurnUpHeightM: 0.14,
				FwdStrutOffsetXM: -0.72,
				AftStrutOffsetXM: 0.72,
				CrossTubeRadiusM: 0.028,
			},
			Retraction: RetractionSpec{Direction: RetractFixed},
		}
	}
	return GearSystemConfig{
		ComponentID: 35,
		Arrangement: ArrangementSkid,
		Assemblies: []AssemblyConfig{
			mkSkid("left_skid", RoleLeftSkid, -1.0),
			mkSkid("right_skid", RoleRightSkid, 1.0),
		},
	}
}
