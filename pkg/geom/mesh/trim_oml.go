package mesh

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
)

// BuildTrimmedWingMeshes builds watertight closed-manifold PanelMesh shell(s)
// from a fuselage-trimmed EvaluatedWing (starboard, plus mirrored port or
// radial fins as configured on ew.Spec).
func BuildTrimmedWingMeshes(ew *component.EvaluatedWing, compID, surfID uint32) []*PanelMesh {
	if ew == nil || len(ew.Stations) < 2 {
		return nil
	}
	return BuildFullWingMeshes(ew, compID, surfID)
}

// CountOpenBoundaryEdges counts edges in pm that are referenced by fewer than 2
// triangles (i.e. free/open boundary edges). A watertight closed manifold shell
// returns 0.
func CountOpenBoundaryEdges(pm *PanelMesh) int {
	if pm == nil || len(pm.Faces) == 0 {
		return 0
	}
	type edgeKey struct{ a, b uint32 }
	counts := make(map[edgeKey]int, len(pm.Faces)*3)
	addEdge := func(u, v uint32) {
		if u == v {
			return
		}
		if u > v {
			u, v = v, u
		}
		counts[edgeKey{a: u, b: v}]++
	}
	for i, f := range pm.Faces {
		isTri := i < len(pm.FaceIsTri) && pm.FaceIsTri[i]
		if isTri || f[2] == f[3] {
			addEdge(f[0], f[1])
			addEdge(f[1], f[2])
			addEdge(f[2], f[0])
		} else {
			addEdge(f[0], f[1])
			addEdge(f[1], f[2])
			addEdge(f[2], f[3])
			addEdge(f[3], f[0])
		}
	}
	open := 0
	for _, c := range counts {
		if c == 1 {
			open++
		}
	}
	return open
}
