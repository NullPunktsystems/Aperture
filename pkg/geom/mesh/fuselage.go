package mesh

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BuildFuselageMesh constructs a watertight closed loft PanelMesh from an
// evaluated fuselage, stripping duplicate closing seam vertices on each ring.
func BuildFuselageMesh(ef *component.EvaluatedFuselage, compID, surfID uint32) *PanelMesh {
	if ef == nil || len(ef.Rings) < 2 {
		return nil
	}
	rings := make([][]math3d.Vec3, len(ef.Rings))
	for i, r := range ef.Rings {
		n := len(r.Ring3D)
		if n > 3 && r.Ring3D[0].Dist(r.Ring3D[n-1]) < 1e-9 {
			n--
		}
		rings[i] = r.Ring3D[:n]
	}
	return BuildClosedLoftMesh(rings, compID, surfID)
}
