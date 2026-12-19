package diff

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

type (
	AABB                = gjscene.GhostAABB
	GhostPartRange      = gjscene.GhostPartRange
	GhostMesh           = gjscene.GhostMesh
	ComponentGhostDelta = gjscene.ComponentGhostDelta
	GhostOverlay        = gjscene.GhostOverlay
)

func buildGhostOverlay(
	revA, revB *model.AircraftModel,
	hwA, hwB *hardware.HardwareLayout,
	wingsA []*component.EvaluatedWing,
	fusesA []*component.EvaluatedFuselage,
	wingsB []*component.EvaluatedWing,
	fusesB []*component.EvaluatedFuselage,
	changes []ComponentChange,
	eps float64,
) GhostOverlay {
	partsA := buildModelPartGeoms(revA, hwA, wingsA, fusesA)
	partsB := buildModelPartGeoms(revB, hwB, wingsB, fusesB)

	changeMap := make(map[string]gjscene.GhostChangeKind, len(changes))
	for _, c := range changes {
		if c.Category != "material" {
			changeMap[c.Category+":"+c.ID] = c.Kind
		}
	}
	return gjscene.BuildGhostOverlay(partsA, partsB, changeMap, eps)
}

func buildModelPartGeoms(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	wings []*component.EvaluatedWing,
	fuses []*component.EvaluatedFuselage,
) []gjscene.GhostPartInput {
	var out []gjscene.GhostPartInput

	for i, ew := range wings {
		if ew == nil {
			continue
		}
		id := nonEmptyID(ew.Spec.ID, "wing", i)
		cat := classifyWingCategory(ew.Spec)
		pms := mesh.BuildFullWingMeshes(ew, uint32(i), 0)
		pg := panelMeshesToPartGeom(id, cat, pms)
		if len(pg.Verts) > 0 {
			out = append(out, pg)
		}
	}

	fuseIdx := 0
	for i := range m.Geometry.Fuselages {
		id := nonEmptyID(m.Geometry.Fuselages[i].ID, "fuselage", i)
		if fuseIdx >= len(fuses) {
			break
		}
		ef := fuses[fuseIdx]
		fuseIdx++
		var pms []*mesh.PanelMesh
		if pm := mesh.BuildFuselageMesh(ef, uint32(100+i), 0); pm != nil {
			pms = append(pms, pm)
		}
		if ef != nil && ef.Mirror != nil && fuseIdx < len(fuses) && fuses[fuseIdx] == ef.Mirror {
			if pmM := mesh.BuildFuselageMesh(ef.Mirror, uint32(100+i), 1); pmM != nil {
				pms = append(pms, pmM)
			}
			fuseIdx++
		}
		pg := panelMeshesToPartGeom(id, "fuselage", pms)
		if len(pg.Verts) > 0 {
			out = append(out, pg)
		}
	}

	for i, nac := range m.Geometry.Nacelles {
		id := nonEmptyID(nac.ID, "nacelle", i)
		if nac.Length > 0 && nac.MaxDia > 0 {
			r := 0.5 * nac.MaxDia
			minV := math3d.Vec3{X: nac.OriginCAD.X, Y: nac.OriginCAD.Y - r, Z: nac.OriginCAD.Z - r}
			maxV := math3d.Vec3{X: nac.OriginCAD.X + nac.Length, Y: nac.OriginCAD.Y + r, Z: nac.OriginCAD.Z + r}
			out = append(out, boxPartGeom(id, "nacelle", minV, maxV, nac.Symmetric && math.Abs(nac.OriginCAD.Y) > 1e-4))
		}
	}

	for i, st := range m.Geometry.Stores {
		id := nonEmptyID(st.ID, "store", i)
		if st.Length > 0 && st.Diameter > 0 {
			r := 0.5 * st.Diameter
			minV := math3d.Vec3{X: st.MountCAD.X, Y: st.MountCAD.Y - r, Z: st.MountCAD.Z - r}
			maxV := math3d.Vec3{X: st.MountCAD.X + st.Length, Y: st.MountCAD.Y + r, Z: st.MountCAD.Z + r}
			out = append(out, boxPartGeom(id, "store", minV, maxV, st.Symmetric && math.Abs(st.MountCAD.Y) > 1e-4))
		}
	}

	if hw != nil {
		for i, it := range hw.Items {
			id := nonEmptyID(it.ID, "hw", i)
			if it.LengthM > 0 && it.WidthM > 0 && it.HeightM > 0 {
				hx, hy, hz := 0.5*it.LengthM, 0.5*it.WidthM, 0.5*it.HeightM
				minV := math3d.Vec3{X: it.PositionCAD.X - hx, Y: it.PositionCAD.Y - hy, Z: it.PositionCAD.Z - hz}
				maxV := math3d.Vec3{X: it.PositionCAD.X + hx, Y: it.PositionCAD.Y + hy, Z: it.PositionCAD.Z + hz}
				out = append(out, boxPartGeom(id, "hardware", minV, maxV, it.Symmetric && math.Abs(it.PositionCAD.Y) > 1e-4))
			}
		}
	}
	return out
}

func panelMeshesToPartGeom(id, category string, pms []*mesh.PanelMesh) gjscene.GhostPartInput {
	pg := gjscene.GhostPartInput{ID: id, Category: category}
	edgeSet := make(map[[2]uint32]struct{})
	addEdge := func(a, b uint32) {
		if a == b {
			return
		}
		if a > b {
			a, b = b, a
		}
		k := [2]uint32{a, b}
		if _, exists := edgeSet[k]; !exists {
			edgeSet[k] = struct{}{}
			pg.Edges = append(pg.Edges, k)
		}
	}

	for _, pm := range pms {
		if pm == nil || len(pm.Vertices) == 0 {
			continue
		}
		base := uint32(len(pg.Verts))
		pg.Verts = append(pg.Verts, pm.Vertices...)
		for fIdx, f := range pm.Faces {
			isTri := fIdx < len(pm.FaceIsTri) && pm.FaceIsTri[fIdx]
			v0, v1, v2, v3 := base+f[0], base+f[1], base+f[2], base+f[3]
			nVert := uint32(len(pg.Verts))
			if v0 >= nVert || v1 >= nVert || v2 >= nVert {
				continue
			}
			pg.Tris = append(pg.Tris, [3]uint32{v0, v1, v2})
			if isTri || v3 == v2 || v3 >= nVert {
				addEdge(v0, v1)
				addEdge(v1, v2)
				addEdge(v2, v0)
			} else {
				pg.Tris = append(pg.Tris, [3]uint32{v0, v2, v3})
				addEdge(v0, v1)
				addEdge(v1, v2)
				addEdge(v2, v3)
				addEdge(v3, v0)
			}
		}
	}
	return pg
}

func boxPartGeom(id, category string, minV, maxV math3d.Vec3, mirrorY bool) gjscene.GhostPartInput {
	pg := gjscene.GhostPartInput{ID: id, Category: category}
	appendBox := func(mn, mx math3d.Vec3) {
		base := uint32(len(pg.Verts))
		corners := [8]math3d.Vec3{
			{X: mn.X, Y: mn.Y, Z: mn.Z},
			{X: mx.X, Y: mn.Y, Z: mn.Z},
			{X: mx.X, Y: mx.Y, Z: mn.Z},
			{X: mn.X, Y: mx.Y, Z: mn.Z},
			{X: mn.X, Y: mn.Y, Z: mx.Z},
			{X: mx.X, Y: mn.Y, Z: mx.Z},
			{X: mx.X, Y: mx.Y, Z: mx.Z},
			{X: mn.X, Y: mx.Y, Z: mx.Z},
		}
		pg.Verts = append(pg.Verts, corners[:]...)
		quads := [6][4]uint32{
			{0, 3, 2, 1},
			{4, 5, 6, 7},
			{0, 1, 5, 4},
			{2, 3, 7, 6},
			{0, 4, 7, 3},
			{1, 2, 6, 5},
		}
		for _, q := range quads {
			pg.Tris = append(pg.Tris,
				[3]uint32{base + q[0], base + q[1], base + q[2]},
				[3]uint32{base + q[0], base + q[2], base + q[3]},
			)
		}
		boxEdges := [12][2]uint32{
			{0, 1}, {1, 2}, {2, 3}, {3, 0},
			{4, 5}, {5, 6}, {6, 7}, {7, 4},
			{0, 4}, {1, 5}, {2, 6}, {3, 7},
		}
		for _, e := range boxEdges {
			pg.Edges = append(pg.Edges, [2]uint32{base + e[0], base + e[1]})
		}
	}
	appendBox(minV, maxV)
	if mirrorY {
		mnM := math3d.Vec3{X: minV.X, Y: -maxV.Y, Z: minV.Z}
		mxM := math3d.Vec3{X: maxV.X, Y: -minV.Y, Z: maxV.Z}
		appendBox(mnM, mxM)
	}
	return pg
}
