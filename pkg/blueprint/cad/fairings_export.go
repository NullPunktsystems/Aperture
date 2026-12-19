package cad

import (
	"fmt"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func appendKarmanFairingParts(
	parts []cadexport.AssemblyPart,
	m *model.AircraftModel,
	liv *livery.LiverySpec,
	bbox math3d.BBox3,
) []cadexport.AssemblyPart {
	if m == nil || len(m.Geometry.Fairings) == 0 {
		return parts
	}
	results, _, _ := compgeom.BuildModelKarmanFairings(m)
	for i, res := range results {
		if res == nil || len(res.Meshes) == 0 {
			continue
		}
		baseID := strings.TrimSpace(res.Spec.ID)
		if baseID == "" {
			baseID = fmt.Sprintf("karman_fairing_%d", i+1)
		}
		for mi, pm := range res.Meshes {
			tris := panelMeshToMMTriangles(pm)
			if len(tris) == 0 {
				continue
			}
			pID := baseID
			pName := "Karman Fairing " + baseID
			if mi > 0 {
				pID = fmt.Sprintf("%s_port", baseID)
				pName = fmt.Sprintf("Karman Fairing %s (Port)", baseID)
			}
			part := cadexport.AssemblyPart{
				ID:           pID,
				Name:         pName,
				MaterialSpec: m.Structure.MaterialSpec,
				Triangles:    tris,
			}
			applyPartAppearance(&part, liv, "fuselage", m.Structure.MaterialSpec, math3d.Vec3{}, bbox)
			parts = append(parts, part)
		}
	}
	return parts
}
