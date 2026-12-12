package mesh

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type (
	Edge             = coremesh.Edge
	PanelMesh        = coremesh.PanelMesh
	RenderBuffers    = coremesh.RenderBuffers
	AreaDistribution = coremesh.AreaDistribution
)

var (
	BuildClosedLoftMesh     = coremesh.BuildClosedLoftMesh
	BuildSphereMesh         = coremesh.BuildSphereMesh
	SearsHaackMesh          = coremesh.SearsHaackMesh
	ComputeAreaDistribution = coremesh.ComputeAreaDistribution
	DetectClashes           = coremesh.DetectClashes
)

// BuildWingMesh generates a watertight 3D PanelMesh for an EvaluatedWing (right side closed shell)
// with Kutta trailing-edge edges tagged in TEEdges.
func BuildWingMesh(w *component.EvaluatedWing, compID, surfID uint32) *PanelMesh {
	if w == nil || len(w.Stations) < 2 {
		return &PanelMesh{}
	}
	rings := make([][]math3d.Vec3, len(w.Stations))
	for i, st := range w.Stations {
		rings[i] = st.Ring3D
	}
	meshes := coremesh.BuildMirroredLoftMeshes(rings, false, compID, surfID)
	if len(meshes) == 0 {
		return &PanelMesh{}
	}
	return meshes[0]
}

// BuildFullWingMeshes returns all watertight 3D PanelMesh shells for an EvaluatedWing:
// [rightMesh] when !w.Spec.Symmetric, or [rightMesh, leftMesh] when w.Spec.Symmetric.
func BuildFullWingMeshes(w *component.EvaluatedWing, compID, surfID uint32) []*PanelMesh {
	if w == nil || len(w.Stations) < 2 {
		return nil
	}
	rings := make([][]math3d.Vec3, len(w.Stations))
	for i, st := range w.Stations {
		rings[i] = st.Ring3D
	}
	return coremesh.BuildMirroredLoftMeshes(rings, w.Spec.Symmetric, compID, surfID)
}
