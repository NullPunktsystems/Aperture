package mesh

import (
	"math"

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
// N rotated shells when w.Spec.RadialCount >= 2, [rightMesh, leftMesh] when Symmetric, else [rightMesh].
func BuildFullWingMeshes(w *component.EvaluatedWing, compID, surfID uint32) []*PanelMesh {
	if w == nil || len(w.Stations) < 2 {
		return nil
	}
	rings := make([][]math3d.Vec3, len(w.Stations))
	for i, st := range w.Stations {
		rings[i] = st.Ring3D
	}
	if w.Spec.RadialCount >= 2 {
		pivot := math3d.Vec3{X: w.Spec.OriginCAD.X, Y: 0, Z: 0}
		out := make([]*PanelMesh, 0, w.Spec.RadialCount)
		for k := 0; k < w.Spec.RadialCount; k++ {
			ang := 2.0 * math.Pi * float64(k) / float64(w.Spec.RadialCount)
			rotRings := make([][]math3d.Vec3, len(rings))
			for i, ring := range rings {
				rr := make([]math3d.Vec3, len(ring))
				for j, p := range ring {
					rr[j] = component.RotatePointAboutXAxis(p, pivot, ang)
				}
				rotRings[i] = rr
			}
			out = append(out, BuildClosedLoftMesh(rotRings, compID, surfID+uint32(k)))
		}
		return out
	}
	return coremesh.BuildMirroredLoftMeshes(rings, w.Spec.Symmetric, compID, surfID)
}
