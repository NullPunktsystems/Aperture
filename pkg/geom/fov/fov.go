// Package fov provides cockpit over-the-nose visibility ergonomics (SAE AS580 /
// FAR 25.773) and parametric 3D camera/LiDAR/gimbal sensor FOV frustum raycast
// occlusion analysis backed by Gongjang-core/pkg/optics/fov.
package fov

import (
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	corefov "github.com/NullPunktsystems/Gongjang-core/pkg/optics/fov"
)

type (
	FOVShape           = corefov.FOVShape
	HorizonSample      = corefov.HorizonSample
	SensorFOVConfig    = corefov.SensorFOVConfig
	SectorCell         = corefov.SectorCell
	FrustumRay         = corefov.FrustumRay
	FOVOcclusionResult = corefov.FOVOcclusionResult
	Triangle           = corefov.Triangle
	Occluder           = corefov.Occluder
	PropDiskOccluder   = corefov.DiskOccluder
	RayHit             = corefov.RayHit
)

const (
	FOVRectangular = corefov.FOVRectangular
	FOVCircular    = corefov.FOVCircular
)

var (
	ErrNonFiniteInput = corefov.ErrNonFiniteInput
	ErrInvalidFOV     = corefov.ErrInvalidFOV
	ErrInvalidRange   = corefov.ErrInvalidRange
	ErrInvalidProp    = corefov.ErrInvalidDisk
	ErrNilPanelMesh   = corefov.ErrNilPanelMesh

	NewOccluder           = corefov.NewOccluder
	OccluderFromPanelMesh = corefov.OccluderFromPanelMesh
)

// CockpitConfig configures pilot design eye point over-the-nose visibility per SAE AS580B / FAR 25.773.
type CockpitConfig struct {
	DesignEyePointCAD   math3d.Vec3
	ApproachAlphaDeg    float64
	GlidepathDeg        float64
	ThresholdEyeHeightM  float64
	TargetDownVisionDeg  float64
	MinApproachMarginDeg float64
	MinClearanceM        float64
	MaxRayRangeM        float64
	AzimuthStepDeg      float64
}

// CockpitVisibilityResult summarizes cockpit downward vision, approach runway clearance, and panoramic horizon mask.
type CockpitVisibilityResult struct {
	OverNoseDownAngleDeg     float64
	ForwardSectorMinDownDeg  float64
	ApproachPitchDeg         float64
	ApproachAlphaMarginDeg   float64
	ApproachHorizonMarginDeg float64
	VisibleGroundInterceptM  float64
	RunwayThresholdVisible   bool
	MeetsSAEAS580            bool
	PanoramicHorizonClearPct float64
	NoseBlockingOccluderID   string
	HorizonMask              []HorizonSample
}

func normalizePropDisks(props []PropDiskOccluder) []corefov.DiskOccluder {
	if len(props) == 0 {
		return nil
	}
	out := make([]corefov.DiskOccluder, len(props))
	for i, p := range props {
		if p.Category == "" {
			p.Category = "prop_disk"
		}
		out[i] = p
	}
	return out
}

// ComputeFOVOcclusion evaluates sensor frustum raycast occlusion with propeller disks categorized as "prop_disk".
func ComputeFOVOcclusion(cfg SensorFOVConfig, occluders []Occluder, props []PropDiskOccluder) (*FOVOcclusionResult, error) {
	return corefov.ComputeFOVOcclusion(cfg, occluders, normalizePropDisks(props))
}

// EvaluateCockpitVisibility evaluates pilot over-the-nose downward vision and SAE AS580B / FAR 25.773 compliance.
func EvaluateCockpitVisibility(cfg CockpitConfig, occluders []Occluder, props []PropDiskOccluder) (*CockpitVisibilityResult, error) {
	obs, err := corefov.EvaluateObserverVisibility(corefov.ObserverConfig{
		EyePointCAD:         cfg.DesignEyePointCAD,
		ReferencePitchDeg:   cfg.ApproachAlphaDeg,
		SightlineSlopeDeg:   cfg.GlidepathDeg,
		ReferenceEyeHeightM: cfg.ThresholdEyeHeightM,
		TargetDownAngleDeg:  cfg.TargetDownVisionDeg,
		MinDownMarginDeg:    cfg.MinApproachMarginDeg,
		MinClearanceM:       cfg.MinClearanceM,
		MaxRayRangeM:        cfg.MaxRayRangeM,
		AzimuthStepDeg:      cfg.AzimuthStepDeg,
	}, occluders, normalizePropDisks(props))
	if err != nil {
		return nil, err
	}
	return &CockpitVisibilityResult{
		OverNoseDownAngleDeg:     obs.ForwardDownAngleDeg,
		ForwardSectorMinDownDeg:  obs.ForwardSectorMinDownDeg,
		ApproachPitchDeg:         obs.EffectivePitchDeg,
		ApproachAlphaMarginDeg:   obs.PitchMarginDeg,
		ApproachHorizonMarginDeg: obs.HorizonMarginDeg,
		VisibleGroundInterceptM:  obs.VisibleGroundInterceptM,
		RunwayThresholdVisible:   obs.GroundTargetVisible,
		MeetsSAEAS580:            obs.MeetsVisibilityTarget,
		PanoramicHorizonClearPct: obs.PanoramicHorizonClearPct,
		NoseBlockingOccluderID:   obs.ForwardBlockingOccluderID,
		HorizonMask:              obs.HorizonMask,
	}, nil
}
