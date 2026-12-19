// Package intake provides parametric 3D geometry, area-diffusion schedules,
// and watertight internal/external loft triangle meshes for Pitot, NACA flush,
// chin, and side-mounted air intakes, superelliptic-to-circular S-ducts, and
// convergent / convergent-divergent exhaust nozzles.
package intake

import (
	"errors"
	"fmt"
	"math"

	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// ErrInvalidIntakeConfig is returned when an intake, S-duct, or nozzle specification
// contains non-finite numbers or non-physical dimensions.
var ErrInvalidIntakeConfig = errors.New("intake: invalid configuration")

// IntakeKind identifies the external air-intake topology.
type IntakeKind string

const (
	PitotIntake       IntakeKind = "pitot"
	NACAFlushIntake   IntakeKind = "naca_flush"
	ChinIntake        IntakeKind = "chin"
	SideMountedIntake IntakeKind = "side_mounted"
)

// SidePlacement selects port, starboard, or bilateral twin inlets for SideMountedIntake.
type SidePlacement string

const (
	SideStarboard SidePlacement = "starboard"
	SidePort      SidePlacement = "port"
	SideBilateral SidePlacement = "bilateral"
)

// DiffusionScheduleKind controls the axial cross-sectional area progression A(s) along an S-duct.
type DiffusionScheduleKind string

const (
	DiffusionLinear         DiffusionScheduleKind = "linear"
	DiffusionCubicStratford DiffusionScheduleKind = "cubic_stratford"
	DiffusionGerlach        DiffusionScheduleKind = "gerlach"
)

// NozzleKind selects a convergent or convergent-divergent exhaust nozzle.
type NozzleKind string

const (
	ConvergentNozzle          NozzleKind = "convergent"
	ConvergentDivergentNozzle NozzleKind = "convergent_divergent"
)

// SurfaceID tags for generated intake, S-duct, and nozzle meshes.
const (
	SurfIntakeShell uint32 = 1
	SurfIntakeFlow  uint32 = 2
	SurfSDuctShell  uint32 = 3
	SurfSDuctFlow   uint32 = 4
	SurfNozzleShell uint32 = 5
	SurfNozzleFlow  uint32 = 6
)

// IntakeSpec parameterizes an external air intake cowl or submerged flush scoop.
type IntakeSpec struct {
	ComponentID             uint32        `json:"component_id"`
	Kind                    IntakeKind    `json:"kind"`
	OriginCAD               math3d.Vec3   `json:"origin_cad"`                 // Forward highlight / ramp leading edge in CAD frame (m)
	CaptureWidthM           float64       `json:"capture_width_m"`            // Highlight width or diameter (m)
	CaptureHeightM          float64       `json:"capture_height_m"`           // Highlight height (m); 0 defaults to CaptureWidthM for Pitot
	ThroatAreaRatio         float64       `json:"throat_area_ratio"`          // A_throat / A_capture in (0.4, 1.0]; 0 defaults by kind
	ExitDiameterM           float64       `json:"exit_diameter_m"`            // Circular aft exit diameter (m)
	LengthM                 float64       `json:"length_m"`                   // Axial cowl or flush-ramp length (m)
	OuterWallThicknessM     float64       `json:"outer_wall_thickness_m"`     // Cowl structural shell thickness (m)
	LipRadiusM              float64       `json:"lip_radius_m"`               // Highlight leading-edge lip radius (m)
	RampAngleDeg            float64       `json:"ramp_angle_deg"`             // NACAFlushIntake floor ramp inclination (deg, typical 5..9)
	RampCurvatureExp        float64       `json:"ramp_curvature_exp"`         // NACAFlushIntake divergent sidewall curvature exponent (> 0)
	SplitterOffsetM         float64       `json:"splitter_offset_m"`          // Boundary-layer diverter standoff gap (m)
	Side                    SidePlacement `json:"side"`                       // SideMountedIntake placement
	CompressionRampAngleDeg float64       `json:"compression_ramp_angle_deg"` // Optional external supersonic compression wedge angle (deg)
}

// EvaluatedIntake contains validated geometric metrics and watertight 3D meshes for an IntakeSpec.
type EvaluatedIntake struct {
	Spec                 IntakeSpec          `json:"spec"`
	InletCount           int                 `json:"inlet_count"` // 2 when SideMountedIntake is bilateral, else 1
	CaptureAreaM2        float64             `json:"capture_area_m2"`
	ThroatAreaM2         float64             `json:"throat_area_m2"`
	ExitAreaM2           float64             `json:"exit_area_m2"`
	HydraulicDiameterM   float64             `json:"hydraulic_diameter_m"`
	AspectRatio          float64             `json:"aspect_ratio"`
	RampAngleDeg         float64             `json:"ramp_angle_deg"`
	LipBluntnessRatio    float64             `json:"lip_bluntness_ratio"` // LipRadiusM / HydraulicDiameterM
	InternalWettedAreaM2 float64             `json:"internal_wetted_area_m2"`
	ExternalWettedAreaM2 float64             `json:"external_wetted_area_m2"`
	ShellMesh            *coremesh.PanelMesh `json:"-"` // Watertight 2-manifold cowl/scoop structural shell
	InternalFlowMesh     *coremesh.PanelMesh `json:"-"` // Watertight capped internal air volume
	InnerRings           [][]math3d.Vec3     `json:"-"` // Ordered axial inner-wall rings in meters
	OuterRings           [][]math3d.Vec3     `json:"-"` // Ordered axial outer-wall rings in meters
}

// SDuctSpec parameterizes a superelliptic-to-circular S-duct diffuser loft.
type SDuctSpec struct {
	ComponentID          uint32                `json:"component_id"`
	OriginCAD            math3d.Vec3           `json:"origin_cad"`
	EntryHalfWidthM      float64               `json:"entry_half_width_m"`
	EntryHalfHeightM     float64               `json:"entry_half_height_m"`
	EntrySuperellipseExp float64               `json:"entry_superellipse_exp"` // > 0; 2 = ellipse, 4 = rounded rectangle
	EntryTopExp          float64               `json:"entry_top_exp"`          // Optional upper-half exponent override
	EntryBottomExp       float64               `json:"entry_bottom_exp"`       // Optional lower-half exponent override
	ExitDiameterM        float64               `json:"exit_diameter_m"`        // Circular fan/compressor face diameter (m)
	LengthM              float64               `json:"length_m"`               // Axial length along +X (m)
	OffsetYM             float64               `json:"offset_y_m"`             // Lateral centerline offset at exit (m)
	OffsetZM             float64               `json:"offset_z_m"`             // Vertical centerline offset at exit (m)
	WallThicknessM       float64               `json:"wall_thickness_m"`       // Structural duct wall thickness (m)
	DiffusionSchedule    DiffusionScheduleKind `json:"diffusion_schedule"`
	AxialStations        int                   `json:"axial_stations"`
}

// SDuctStation records centerline coordinates, area A(s), curvature, and superellipse shape at one station.
type SDuctStation struct {
	Frac            float64     `json:"frac"`
	ArcLengthM      float64     `json:"arc_length_m"`
	CenterCAD       math3d.Vec3 `json:"center_cad"`
	AreaM2          float64     `json:"area_m2"`
	HalfWidthM      float64     `json:"half_width_m"`
	HalfHeightM     float64     `json:"half_height_m"`
	SuperellipseExp float64     `json:"superellipse_exp"`
	TurnAngleDeg    float64     `json:"turn_angle_deg"`
	CurvatureInvM   float64     `json:"curvature_inv_m"`
}

// EvaluatedSDuct holds the evaluated S-duct diffusion schedule, bend metrics, and watertight 3D meshes.
type EvaluatedSDuct struct {
	Spec                 SDuctSpec           `json:"spec"`
	EntryAreaM2          float64             `json:"entry_area_m2"`
	ExitAreaM2           float64             `json:"exit_area_m2"`
	DiffusionRatio       float64             `json:"diffusion_ratio"` // ExitAreaM2 / EntryAreaM2
	OffsetM              float64             `json:"offset_m"`        // hypot(OffsetYM, OffsetZM)
	ArcLengthM           float64             `json:"arc_length_m"`
	HydraulicDiameterM   float64             `json:"hydraulic_diameter_m"`
	MaxTurnAngleDeg      float64             `json:"max_turn_angle_deg"`
	MeanCurvatureInvM    float64             `json:"mean_curvature_inv_m"`
	MinBendRadiusM       float64             `json:"min_bend_radius_m"`
	InternalWettedAreaM2 float64             `json:"internal_wetted_area_m2"`
	Stations             []SDuctStation      `json:"stations"`
	ShellMesh            *coremesh.PanelMesh `json:"-"`
	InternalFlowMesh     *coremesh.PanelMesh `json:"-"`
	InnerRings           [][]math3d.Vec3     `json:"-"`
	OuterRings           [][]math3d.Vec3     `json:"-"`
}

// NozzleSpec parameterizes an axisymmetric convergent or convergent-divergent exhaust nozzle.
type NozzleSpec struct {
	ComponentID           uint32      `json:"component_id"`
	Kind                  NozzleKind  `json:"kind"`
	OriginCAD             math3d.Vec3 `json:"origin_cad"`               // Tailpipe entry Station 7 in CAD frame (m)
	InletDiameterM        float64     `json:"inlet_diameter_m"`         // Station 7 internal diameter (m)
	ThroatDiameterM       float64     `json:"throat_diameter_m"`        // Station 8 throat diameter (m)
	ExitDiameterM         float64     `json:"exit_diameter_m"`          // Station 9 exit diameter (m); 0 defaults to ThroatDiameterM for convergent
	OuterNacelleDiameterM float64     `json:"outer_nacelle_diameter_m"` // External aft nacelle diameter before boattail (m)
	OuterExitDiameterM    float64     `json:"outer_exit_diameter_m"`    // External aft cowl rim diameter >= ExitDiameterM (m)
	ConvergentLengthM     float64     `json:"convergent_length_m"`      // Axial length Station 7 -> 8 (m)
	DivergentLengthM      float64     `json:"divergent_length_m"`       // Axial length Station 8 -> 9 (m); 0 for ConvergentNozzle
}

// EvaluatedNozzle contains evaluated nozzle areas, boattail/base metrics, and watertight 3D meshes.
type EvaluatedNozzle struct {
	Spec                 NozzleSpec          `json:"spec"`
	InletAreaM2          float64             `json:"inlet_area_m2"`
	ThroatAreaM2         float64             `json:"throat_area_m2"`
	ExitAreaM2           float64             `json:"exit_area_m2"`
	ExpansionRatio       float64             `json:"expansion_ratio"`   // A_exit / A_throat
	ContractionRatio     float64             `json:"contraction_ratio"` // A_inlet / A_throat
	TotalLengthM         float64             `json:"total_length_m"`
	BoattailAngleDeg     float64             `json:"boattail_angle_deg"`
	BoattailProjAreaM2   float64             `json:"boattail_proj_area_m2"` // Projected aft-facing boattail annulus (m^2)
	BaseAreaM2           float64             `json:"base_area_m2"`          // Blunt annular base rim area (m^2)
	ExternalWettedAreaM2 float64             `json:"external_wetted_area_m2"`
	ShellMesh            *coremesh.PanelMesh `json:"-"`
	InternalFlowMesh     *coremesh.PanelMesh `json:"-"`
	InnerRings           [][]math3d.Vec3     `json:"-"`
	OuterRings           [][]math3d.Vec3     `json:"-"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec3(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

// Validate checks finite-value invariants and physical dimension bounds for an IntakeSpec.
func (s IntakeSpec) Validate() error {
	switch s.Kind {
	case PitotIntake, NACAFlushIntake, ChinIntake, SideMountedIntake:
	default:
		return fmt.Errorf("%w: unsupported intake kind %q", ErrInvalidIntakeConfig, s.Kind)
	}
	if !isFiniteVec3(s.OriginCAD) {
		return fmt.Errorf("%w: non-finite OriginCAD", ErrInvalidIntakeConfig)
	}
	if !isFinite(s.CaptureWidthM) || s.CaptureWidthM <= 0.01 {
		return fmt.Errorf("%w: CaptureWidthM (%.4f) must be > 0.01 m", ErrInvalidIntakeConfig, s.CaptureWidthM)
	}
	if !isFinite(s.CaptureHeightM) || s.CaptureHeightM < 0 || (s.Kind != PitotIntake && s.CaptureHeightM <= 0.005) {
		return fmt.Errorf("%w: CaptureHeightM (%.4f) invalid for %s", ErrInvalidIntakeConfig, s.CaptureHeightM, s.Kind)
	}
	if !isFinite(s.ThroatAreaRatio) || s.ThroatAreaRatio < 0 || s.ThroatAreaRatio > 1.05 || (s.ThroatAreaRatio > 0 && s.ThroatAreaRatio < 0.35) {
		return fmt.Errorf("%w: ThroatAreaRatio (%.4f) must be 0 or in [0.35, 1.05]", ErrInvalidIntakeConfig, s.ThroatAreaRatio)
	}
	if !isFinite(s.ExitDiameterM) || s.ExitDiameterM < 0 {
		return fmt.Errorf("%w: ExitDiameterM (%.4f) must be >= 0", ErrInvalidIntakeConfig, s.ExitDiameterM)
	}
	if !isFinite(s.LengthM) || (s.Kind != NACAFlushIntake && s.LengthM <= 0.02) || s.LengthM < 0 {
		return fmt.Errorf("%w: LengthM (%.4f) invalid", ErrInvalidIntakeConfig, s.LengthM)
	}
	if !isFinite(s.OuterWallThicknessM) || s.OuterWallThicknessM < 0 ||
		!isFinite(s.LipRadiusM) || s.LipRadiusM < 0 ||
		!isFinite(s.SplitterOffsetM) || s.SplitterOffsetM < 0 ||
		!isFinite(s.CompressionRampAngleDeg) || s.CompressionRampAngleDeg < 0 || s.CompressionRampAngleDeg > 40 {
		return fmt.Errorf("%w: invalid lip, wall, splitter, or ramp parameter", ErrInvalidIntakeConfig)
	}
	if s.Kind == NACAFlushIntake {
		if !isFinite(s.RampAngleDeg) || s.RampAngleDeg < 0 || s.RampAngleDeg > 25 {
			return fmt.Errorf("%w: NACAFlushIntake RampAngleDeg (%.2f) must be in (0, 25]", ErrInvalidIntakeConfig, s.RampAngleDeg)
		}
		if !isFinite(s.RampCurvatureExp) || s.RampCurvatureExp < 0 {
			return fmt.Errorf("%w: RampCurvatureExp must be >= 0", ErrInvalidIntakeConfig)
		}
	}
	return nil
}

// Validate checks finite-value invariants and physical dimension bounds for an SDuctSpec.
func (s SDuctSpec) Validate() error {
	if !isFiniteVec3(s.OriginCAD) {
		return fmt.Errorf("%w: non-finite S-duct OriginCAD", ErrInvalidIntakeConfig)
	}
	if !isFinite(s.EntryHalfWidthM) || s.EntryHalfWidthM <= 0.005 ||
		!isFinite(s.EntryHalfHeightM) || s.EntryHalfHeightM <= 0.005 {
		return fmt.Errorf("%w: S-duct entry half-axes must be > 0.005 m", ErrInvalidIntakeConfig)
	}
	if !isFinite(s.EntrySuperellipseExp) || s.EntrySuperellipseExp < 0 ||
		!isFinite(s.EntryTopExp) || s.EntryTopExp < 0 ||
		!isFinite(s.EntryBottomExp) || s.EntryBottomExp < 0 {
		return fmt.Errorf("%w: invalid S-duct superellipse exponent", ErrInvalidIntakeConfig)
	}
	if !isFinite(s.ExitDiameterM) || s.ExitDiameterM <= 0.01 {
		return fmt.Errorf("%w: S-duct ExitDiameterM (%.4f) must be > 0.01 m", ErrInvalidIntakeConfig, s.ExitDiameterM)
	}
	if !isFinite(s.LengthM) || s.LengthM <= 0.05 {
		return fmt.Errorf("%w: S-duct LengthM (%.4f) must be > 0.05 m", ErrInvalidIntakeConfig, s.LengthM)
	}
	if !isFinite(s.OffsetYM) || !isFinite(s.OffsetZM) || math.Hypot(s.OffsetYM, s.OffsetZM) > 2.5*s.LengthM {
		return fmt.Errorf("%w: S-duct centerline offset exceeds physical bend limit", ErrInvalidIntakeConfig)
	}
	if !isFinite(s.WallThicknessM) || s.WallThicknessM < 0 {
		return fmt.Errorf("%w: S-duct WallThicknessM must be >= 0", ErrInvalidIntakeConfig)
	}
	switch s.DiffusionSchedule {
	case "", DiffusionLinear, DiffusionCubicStratford, DiffusionGerlach:
	default:
		return fmt.Errorf("%w: unsupported diffusion schedule %q", ErrInvalidIntakeConfig, s.DiffusionSchedule)
	}
	return nil
}

// Validate checks finite-value invariants and physical dimension bounds for a NozzleSpec.
func (s NozzleSpec) Validate() error {
	switch s.Kind {
	case ConvergentNozzle, ConvergentDivergentNozzle:
	default:
		return fmt.Errorf("%w: unsupported nozzle kind %q", ErrInvalidIntakeConfig, s.Kind)
	}
	if !isFiniteVec3(s.OriginCAD) {
		return fmt.Errorf("%w: non-finite nozzle OriginCAD", ErrInvalidIntakeConfig)
	}
	if !isFinite(s.InletDiameterM) || s.InletDiameterM <= 0.01 ||
		!isFinite(s.ThroatDiameterM) || s.ThroatDiameterM <= 0.008 || s.ThroatDiameterM > s.InletDiameterM*1.001 {
		return fmt.Errorf("%w: nozzle ThroatDiameterM (%.4f) must be in (0.008, InletDiameterM %.4f]",
			ErrInvalidIntakeConfig, s.ThroatDiameterM, s.InletDiameterM)
	}
	if !isFinite(s.ConvergentLengthM) || s.ConvergentLengthM <= 0.01 {
		return fmt.Errorf("%w: ConvergentLengthM (%.4f) must be > 0.01 m", ErrInvalidIntakeConfig, s.ConvergentLengthM)
	}
	if s.Kind == ConvergentDivergentNozzle {
		if !isFinite(s.ExitDiameterM) || s.ExitDiameterM < s.ThroatDiameterM {
			return fmt.Errorf("%w: C-D nozzle ExitDiameterM (%.4f) must be >= ThroatDiameterM (%.4f)",
				ErrInvalidIntakeConfig, s.ExitDiameterM, s.ThroatDiameterM)
		}
		if !isFinite(s.DivergentLengthM) || s.DivergentLengthM <= 0.01 {
			return fmt.Errorf("%w: C-D nozzle DivergentLengthM (%.4f) must be > 0.01 m", ErrInvalidIntakeConfig, s.DivergentLengthM)
		}
	} else if !isFinite(s.ExitDiameterM) || (s.ExitDiameterM > 0 && math.Abs(s.ExitDiameterM-s.ThroatDiameterM) > 1e-4) {
		return fmt.Errorf("%w: ConvergentNozzle ExitDiameterM must be 0 or equal ThroatDiameterM", ErrInvalidIntakeConfig)
	}
	if !isFinite(s.OuterNacelleDiameterM) || s.OuterNacelleDiameterM < 0 ||
		!isFinite(s.OuterExitDiameterM) || s.OuterExitDiameterM < 0 {
		return fmt.Errorf("%w: outer nozzle diameters must be finite and >= 0", ErrInvalidIntakeConfig)
	}
	return nil
}

// DefaultPitotIntake returns a subsonic/transonic podded pitot nacelle intake baseline.
func DefaultPitotIntake() IntakeSpec {
	return IntakeSpec{
		ComponentID:         40,
		Kind:                PitotIntake,
		OriginCAD:           math3d.Vec3{X: 1.0, Y: 0, Z: 0},
		CaptureWidthM:       0.64,
		CaptureHeightM:      0.64,
		ThroatAreaRatio:     0.92,
		ExitDiameterM:       0.70,
		LengthM:             0.85,
		OuterWallThicknessM: 0.055,
		LipRadiusM:          0.032,
	}
}

// DefaultNACAFlushIntake returns a submerged NACA TN-3013 7-deg curved divergent flush scoop.
func DefaultNACAFlushIntake() IntakeSpec {
	return IntakeSpec{
		ComponentID:         41,
		Kind:                NACAFlushIntake,
		OriginCAD:           math3d.Vec3{X: 2.2, Y: 0, Z: 0.45},
		CaptureWidthM:       0.32,
		CaptureHeightM:      0.08, // Aspect ratio = 4.0
		ExitDiameterM:       0.20,
		RampAngleDeg:        7.0,
		RampCurvatureExp:    1.0,
		OuterWallThicknessM: 0.015,
		LipRadiusM:          0.010,
	}
}

// DefaultChinIntake returns an under-nose kidney/D-contour chin air intake.
func DefaultChinIntake() IntakeSpec {
	return IntakeSpec{
		ComponentID:         42,
		Kind:                ChinIntake,
		OriginCAD:           math3d.Vec3{X: 1.4, Y: 0, Z: -0.32},
		CaptureWidthM:       0.58,
		CaptureHeightM:      0.34,
		ThroatAreaRatio:     0.94,
		ExitDiameterM:       0.52,
		LengthM:             0.90,
		OuterWallThicknessM: 0.035,
		LipRadiusM:          0.022,
		SplitterOffsetM:     0.025,
	}
}

// DefaultSideMountedIntake returns a bilateral D-section cheek intake pair with BL diverter gap.
func DefaultSideMountedIntake() IntakeSpec {
	return IntakeSpec{
		ComponentID:         43,
		Kind:                SideMountedIntake,
		OriginCAD:           math3d.Vec3{X: 2.8, Y: 0.52, Z: 0.0},
		CaptureWidthM:       0.36,
		CaptureHeightM:      0.54,
		ThroatAreaRatio:     0.93,
		ExitDiameterM:       0.48,
		LengthM:             0.95,
		OuterWallThicknessM: 0.032,
		LipRadiusM:          0.018,
		SplitterOffsetM:     0.035,
		Side:                SideBilateral,
	}
}

// DefaultSDuctSpec returns a superelliptic-to-circular S-duct diffuser baseline.
func DefaultSDuctSpec() SDuctSpec {
	return SDuctSpec{
		ComponentID:          44,
		OriginCAD:            math3d.Vec3{X: 2.3, Y: 0, Z: -0.32},
		EntryHalfWidthM:      0.27,
		EntryHalfHeightM:     0.17,
		EntrySuperellipseExp: 3.6,
		ExitDiameterM:        0.54,
		LengthM:              1.85,
		OffsetYM:             0.0,
		OffsetZM:             0.32,
		WallThicknessM:       0.014,
		DiffusionSchedule:    DiffusionCubicStratford,
		AxialStations:        28,
	}
}

// DefaultConvergentNozzle returns a subsonic convergent exhaust nozzle baseline.
func DefaultConvergentNozzle() NozzleSpec {
	return NozzleSpec{
		ComponentID:           45,
		Kind:                  ConvergentNozzle,
		OriginCAD:             math3d.Vec3{X: 6.5, Y: 0, Z: 0},
		InletDiameterM:        0.56,
		ThroatDiameterM:       0.44,
		OuterNacelleDiameterM: 0.72,
		OuterExitDiameterM:    0.47,
		ConvergentLengthM:     0.58,
	}
}

// DefaultConvergentDivergentNozzle returns a supersonic C-D exhaust nozzle baseline.
func DefaultConvergentDivergentNozzle() NozzleSpec {
	return NozzleSpec{
		ComponentID:           46,
		Kind:                  ConvergentDivergentNozzle,
		OriginCAD:             math3d.Vec3{X: 6.5, Y: 0, Z: 0},
		InletDiameterM:        0.60,
		ThroatDiameterM:       0.42,
		ExitDiameterM:         0.54,
		OuterNacelleDiameterM: 0.76,
		OuterExitDiameterM:    0.58,
		ConvergentLengthM:     0.42,
		DivergentLengthM:      0.46,
	}
}
