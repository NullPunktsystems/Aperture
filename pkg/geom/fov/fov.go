// Package fov delegates cockpit over-the-nose visibility ergonomics and
// parametric 3D camera/LiDAR/gimbal sensor FOV frustum raycast occlusion
// analysis to Gongjang-core/pkg/optics/fov.
package fov

import (
	corefov "github.com/NullPunktsystems/Gongjang-core/pkg/optics/fov"
)

type (
	FOVShape                = corefov.FOVShape
	CockpitConfig           = corefov.CockpitConfig
	HorizonSample           = corefov.HorizonSample
	CockpitVisibilityResult = corefov.CockpitVisibilityResult
	SensorFOVConfig         = corefov.SensorFOVConfig
	SectorCell              = corefov.SectorCell
	FrustumRay              = corefov.FrustumRay
	FOVOcclusionResult      = corefov.FOVOcclusionResult
	Triangle                = corefov.Triangle
	Occluder                = corefov.Occluder
	PropDiskOccluder        = corefov.PropDiskOccluder
	RayHit                  = corefov.RayHit
)

const (
	FOVRectangular = corefov.FOVRectangular
	FOVCircular    = corefov.FOVCircular
)

var (
	ErrNonFiniteInput = corefov.ErrNonFiniteInput
	ErrInvalidFOV     = corefov.ErrInvalidFOV
	ErrInvalidRange   = corefov.ErrInvalidRange
	ErrInvalidProp    = corefov.ErrInvalidProp
	ErrNilPanelMesh   = corefov.ErrNilPanelMesh

	EvaluateCockpitVisibility = corefov.EvaluateCockpitVisibility
	ComputeFOVOcclusion       = corefov.ComputeFOVOcclusion
	NewOccluder               = corefov.NewOccluder
	OccluderFromPanelMesh     = corefov.OccluderFromPanelMesh
)
