package diff

import (
	"math"
	"sort"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// AABB is an axis-aligned 3D bounding box in CAD SI meters (+X aft, +Y right, +Z up).
type AABB struct {
	Min   math3d.Vec3 `json:"min"`
	Max   math3d.Vec3 `json:"max"`
	Valid bool        `json:"valid"`
}

// Center returns the midpoint of the bounding box.
func (b AABB) Center() math3d.Vec3 {
	if !b.Valid {
		return math3d.Vec3{}
	}
	return b.Min.Lerp(b.Max, 0.5)
}

// Extent returns (dX, dY, dZ) dimensions in meters.
func (b AABB) Extent() math3d.Vec3 {
	if !b.Valid {
		return math3d.Vec3{}
	}
	return math3d.Vec3{
		X: math.Max(0, b.Max.X-b.Min.X),
		Y: math.Max(0, b.Max.Y-b.Min.Y),
		Z: math.Max(0, b.Max.Z-b.Min.Z),
	}
}

func (b *AABB) expand(p math3d.Vec3) {
	if !p.IsFinite() {
		return
	}
	if !b.Valid {
		b.Min = p
		b.Max = p
		b.Valid = true
		return
	}
	b.Min.X = math.Min(b.Min.X, p.X)
	b.Min.Y = math.Min(b.Min.Y, p.Y)
	b.Min.Z = math.Min(b.Min.Z, p.Z)
	b.Max.X = math.Max(b.Max.X, p.X)
	b.Max.Y = math.Max(b.Max.Y, p.Y)
	b.Max.Z = math.Max(b.Max.Z, p.Z)
}

// GhostPartRange indexes a component's slice inside a packed GhostMesh buffer.
type GhostPartRange struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	VertexStart uint32 `json:"vertex_start"`
	VertexCount uint32 `json:"vertex_count"`
	IndexStart  uint32 `json:"index_start"`
	IndexCount  uint32 `json:"index_count"`
	EdgeStart   uint32 `json:"edge_start"`
	EdgeCount   uint32 `json:"edge_count"`
	Bounds      AABB   `json:"bounds"`
}

// GhostMesh packs triangles and wireframe edges in flat float32/uint32 buffers
// ready for direct viewport ghost overlay upload.
type GhostMesh struct {
	Positions   []float32        `json:"positions"`    // 3 * VertexCount (X, Y, Z in CAD meters)
	Indices     []uint32         `json:"indices"`      // 3 * TriangleCount
	WireIndices []uint32         `json:"wire_indices"` // 2 * EdgeCount
	Parts       []GhostPartRange `json:"parts"`
	Bounds      AABB             `json:"bounds"`
}

// VertexCount returns the number of 3D vertices in the packed buffer.
func (g GhostMesh) VertexCount() int {
	return len(g.Positions) / 3
}

// TriangleCount returns the number of triangles in the packed buffer.
func (g GhostMesh) TriangleCount() int {
	return len(g.Indices) / 3
}

// EdgeCount returns the number of unique wireframe edges in the packed buffer.
func (g GhostMesh) EdgeCount() int {
	return len(g.WireIndices) / 2
}

// ComponentGhostDelta summarizes per-part 3D spatial & mesh vertex displacement
// between baseline and candidate revisions.
type ComponentGhostDelta struct {
	ID              string      `json:"id"`
	Category        string      `json:"category"`
	Kind            ChangeKind  `json:"kind,omitempty"`
	Changed         bool        `json:"changed"`
	BaselineAABB    *AABB       `json:"baseline_aabb,omitempty"`
	CandidateAABB   *AABB       `json:"candidate_aabb,omitempty"`
	CentroidShiftM  math3d.Vec3 `json:"centroid_shift_m"`
	MaxVertexDispM  float64     `json:"max_vertex_disp_m"`
	MeanVertexDispM float64     `json:"mean_vertex_disp_m"`
}

// GhostOverlay bundles the baseline ghost wireframe/mesh, candidate mesh,
// per-component 3D displacement metrics, and changed-part highlight IDs.
type GhostOverlay struct {
	BaselineGhostMesh      GhostMesh             `json:"baseline_ghost_mesh"`
	CandidateMesh          GhostMesh             `json:"candidate_mesh"`
	Parts                  []ComponentGhostDelta `json:"parts"`
	ChangedPartIDs         []string              `json:"changed_part_ids"`
	MaxVertexDisplacementM float64               `json:"max_vertex_displacement_m"`
}

type partGeom struct {
	id       string
	category string
	verts    []math3d.Vec3
	tris     [][3]uint32
	edges    [][2]uint32
	bounds   AABB
}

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

	meshA := packGhostMesh(partsA)
	meshB := packGhostMesh(partsB)

	changeMap := make(map[string]ChangeKind, len(changes))
	for _, c := range changes {
		changeMap[c.Category+":"+c.ID] = c.Kind
	}

	mapA := make(map[string]partGeom, len(partsA))
	mapB := make(map[string]partGeom, len(partsB))
	var allKeys []string
	seen := make(map[string]bool, len(partsA)+len(partsB))

	for _, p := range partsA {
		k := p.category + ":" + p.id
		mapA[k] = p
		if !seen[k] {
			allKeys = append(allKeys, k)
			seen[k] = true
		}
	}
	for _, p := range partsB {
		k := p.category + ":" + p.id
		mapB[k] = p
		if !seen[k] {
			allKeys = append(allKeys, k)
			seen[k] = true
		}
	}
	sort.Strings(allKeys)

	var deltas []ComponentGhostDelta
	changedSet := make(map[string]bool)
	maxOverall := 0.0

	for _, c := range changes {
		if c.Category != "material" {
			changedSet[c.ID] = true
		}
	}

	for _, k := range allKeys {
		pa, okA := mapA[k]
		pb, okB := mapB[k]
		switch {
		case !okA && okB:
			bCopy := pb.bounds
			diag := pb.bounds.Extent().Norm()
			deltas = append(deltas, ComponentGhostDelta{
				ID:              pb.id,
				Category:        pb.category,
				Kind:            ChangeAdded,
				Changed:         true,
				CandidateAABB:   &bCopy,
				MaxVertexDispM:  diag,
				MeanVertexDispM: diag,
			})
			changedSet[pb.id] = true
			if diag > maxOverall {
				maxOverall = diag
			}
		case okA && !okB:
			aCopy := pa.bounds
			diag := pa.bounds.Extent().Norm()
			deltas = append(deltas, ComponentGhostDelta{
				ID:              pa.id,
				Category:        pa.category,
				Kind:            ChangeRemoved,
				Changed:         true,
				BaselineAABB:    &aCopy,
				MaxVertexDispM:  diag,
				MeanVertexDispM: diag,
			})
			changedSet[pa.id] = true
			if diag > maxOverall {
				maxOverall = diag
			}
		default:
			aCopy := pa.bounds
			bCopy := pb.bounds
			maxDisp, meanDisp := computeVertexDisplacement(pa.verts, pb.verts)
			shift := bCopy.Center().Sub(aCopy.Center())
			kind := changeMap[k]
			changed := kind != "" || maxDisp > eps
			if changed && kind == "" {
				kind = ChangeModified
			}
			if changed {
				changedSet[pb.id] = true
				if maxDisp > maxOverall {
					maxOverall = maxDisp
				}
			}
			deltas = append(deltas, ComponentGhostDelta{
				ID:              pb.id,
				Category:        pb.category,
				Kind:            kind,
				Changed:         changed,
				BaselineAABB:    &aCopy,
				CandidateAABB:   &bCopy,
				CentroidShiftM:  shift,
				MaxVertexDispM:  maxDisp,
				MeanVertexDispM: meanDisp,
			})
		}
	}

	changedIDs := make([]string, 0, len(changedSet))
	for id := range changedSet {
		changedIDs = append(changedIDs, id)
	}
	sort.Strings(changedIDs)

	return GhostOverlay{
		BaselineGhostMesh:      meshA,
		CandidateMesh:          meshB,
		Parts:                  deltas,
		ChangedPartIDs:         changedIDs,
		MaxVertexDisplacementM: maxOverall,
	}
}

func computeVertexDisplacement(vertsA, vertsB []math3d.Vec3) (maxDisp, meanDisp float64) {
	if len(vertsA) == 0 || len(vertsB) == 0 {
		return 0, 0
	}
	if len(vertsA) == len(vertsB) {
		var sum float64
		for i := range vertsA {
			d := vec3Dist(vertsA[i], vertsB[i])
			sum += d
			if d > maxDisp {
				maxDisp = d
			}
		}
		return maxDisp, sum / float64(len(vertsA))
	}
	// Bidirectional Hausdorff / nearest-vertex distance when topology differs.
	var sum float64
	count := 0
	dirDist := func(src, dst []math3d.Vec3) {
		for _, p := range src {
			best := math.Inf(1)
			for _, q := range dst {
				if d := vec3Dist(p, q); d < best {
					best = d
				}
			}
			if !math.IsInf(best, 0) {
				sum += best
				count++
				if best > maxDisp {
					maxDisp = best
				}
			}
		}
	}
	dirDist(vertsA, vertsB)
	dirDist(vertsB, vertsA)
	if count > 0 {
		meanDisp = sum / float64(count)
	}
	return maxDisp, meanDisp
}

func buildModelPartGeoms(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	wings []*component.EvaluatedWing,
	fuses []*component.EvaluatedFuselage,
) []partGeom {
	var out []partGeom

	for i, ew := range wings {
		if ew == nil {
			continue
		}
		id := nonEmptyID(ew.Spec.ID, "wing", i)
		cat := classifyWingCategory(ew.Spec)
		pms := mesh.BuildFullWingMeshes(ew, uint32(i), 0)
		pg := panelMeshesToPartGeom(id, cat, pms)
		if len(pg.verts) > 0 {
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
		if len(pg.verts) > 0 {
			out = append(out, pg)
		}
	}

	for i, nac := range m.Geometry.Nacelles {
		id := nonEmptyID(nac.ID, "nacelle", i)
		if nac.Length > 0 && nac.MaxDia > 0 {
			r := 0.5 * nac.MaxDia
			minV := math3d.Vec3{X: nac.OriginCAD.X, Y: nac.OriginCAD.Y - r, Z: nac.OriginCAD.Z - r}
			maxV := math3d.Vec3{X: nac.OriginCAD.X + nac.Length, Y: nac.OriginCAD.Y + r, Z: nac.OriginCAD.Z + r}
			pg := boxPartGeom(id, "nacelle", minV, maxV, nac.Symmetric && math.Abs(nac.OriginCAD.Y) > 1e-4)
			out = append(out, pg)
		}
	}

	for i, st := range m.Geometry.Stores {
		id := nonEmptyID(st.ID, "store", i)
		if st.Length > 0 && st.Diameter > 0 {
			r := 0.5 * st.Diameter
			minV := math3d.Vec3{X: st.MountCAD.X, Y: st.MountCAD.Y - r, Z: st.MountCAD.Z - r}
			maxV := math3d.Vec3{X: st.MountCAD.X + st.Length, Y: st.MountCAD.Y + r, Z: st.MountCAD.Z + r}
			pg := boxPartGeom(id, "store", minV, maxV, st.Symmetric && math.Abs(st.MountCAD.Y) > 1e-4)
			out = append(out, pg)
		}
	}

	if hw != nil {
		for i, it := range hw.Items {
			id := nonEmptyID(it.ID, "hw", i)
			if it.LengthM > 0 && it.WidthM > 0 && it.HeightM > 0 {
				hx, hy, hz := 0.5*it.LengthM, 0.5*it.WidthM, 0.5*it.HeightM
				minV := math3d.Vec3{X: it.PositionCAD.X - hx, Y: it.PositionCAD.Y - hy, Z: it.PositionCAD.Z - hz}
				maxV := math3d.Vec3{X: it.PositionCAD.X + hx, Y: it.PositionCAD.Y + hy, Z: it.PositionCAD.Z + hz}
				pg := boxPartGeom(id, "hardware", minV, maxV, it.Symmetric && math.Abs(it.PositionCAD.Y) > 1e-4)
				out = append(out, pg)
			}
		}
	}
	return out
}

func panelMeshesToPartGeom(id, category string, pms []*mesh.PanelMesh) partGeom {
	pg := partGeom{id: id, category: category}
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
			pg.edges = append(pg.edges, k)
		}
	}

	for _, pm := range pms {
		if pm == nil || len(pm.Vertices) == 0 {
			continue
		}
		base := uint32(len(pg.verts))
		for _, v := range pm.Vertices {
			pg.verts = append(pg.verts, v)
			pg.bounds.expand(v)
		}
		for fIdx, f := range pm.Faces {
			isTri := fIdx < len(pm.FaceIsTri) && pm.FaceIsTri[fIdx]
			v0, v1, v2, v3 := base+f[0], base+f[1], base+f[2], base+f[3]
			nVert := uint32(len(pg.verts))
			if v0 >= nVert || v1 >= nVert || v2 >= nVert {
				continue
			}
			pg.tris = append(pg.tris, [3]uint32{v0, v1, v2})
			if isTri || v3 == v2 || v3 >= nVert {
				addEdge(v0, v1)
				addEdge(v1, v2)
				addEdge(v2, v0)
			} else {
				pg.tris = append(pg.tris, [3]uint32{v0, v2, v3})
				addEdge(v0, v1)
				addEdge(v1, v2)
				addEdge(v2, v3)
				addEdge(v3, v0)
			}
		}
	}
	return pg
}

func boxPartGeom(id, category string, minV, maxV math3d.Vec3, mirrorY bool) partGeom {
	pg := partGeom{id: id, category: category}
	appendBox := func(mn, mx math3d.Vec3) {
		base := uint32(len(pg.verts))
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
		for _, c := range corners {
			pg.verts = append(pg.verts, c)
			pg.bounds.expand(c)
		}
		quads := [6][4]uint32{
			{0, 3, 2, 1},
			{4, 5, 6, 7},
			{0, 1, 5, 4},
			{2, 3, 7, 6},
			{0, 4, 7, 3},
			{1, 2, 6, 5},
		}
		for _, q := range quads {
			pg.tris = append(pg.tris,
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
			pg.edges = append(pg.edges, [2]uint32{base + e[0], base + e[1]})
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

func packGhostMesh(parts []partGeom) GhostMesh {
	var gm GhostMesh
	for _, p := range parts {
		vStart := uint32(len(gm.Positions) / 3)
		iStart := uint32(len(gm.Indices))
		eStart := uint32(len(gm.WireIndices))

		for _, v := range p.verts {
			gm.Positions = append(gm.Positions, float32(v.X), float32(v.Y), float32(v.Z))
			gm.Bounds.expand(v)
		}
		for _, t := range p.tris {
			gm.Indices = append(gm.Indices, vStart+t[0], vStart+t[1], vStart+t[2])
		}
		for _, e := range p.edges {
			gm.WireIndices = append(gm.WireIndices, vStart+e[0], vStart+e[1])
		}

		gm.Parts = append(gm.Parts, GhostPartRange{
			ID:          p.id,
			Category:    p.category,
			VertexStart: vStart,
			VertexCount: uint32(len(p.verts)),
			IndexStart:  iStart,
			IndexCount:  uint32(len(p.tris) * 3),
			EdgeStart:   eStart,
			EdgeCount:   uint32(len(p.edges) * 2),
			Bounds:      p.bounds,
		})
	}
	return gm
}
