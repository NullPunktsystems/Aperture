package scene

import (
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// ComponentVertIndex caches the deduplicated vertex indices belonging to a
// dragged component set along with the static bounding box of all unmoved
// vertices. Building it once at drag start lets every subsequent Move-Drag
// frame translate only the dragged vertices in O(movedVerts) without scanning
// triangles, allocating visited bitsets, or recomputing a full-aircraft BBox.
type ComponentVertIndex struct {
	Base       *MeshBuffer
	PosVerts   []int32
	NegYVerts  []int32
	StaticBBox math3d.BBox3
	HasStatic  bool
}

// BuildComponentVertIndex pre-indexes vertices of compSet in src. When a
// component is marked in symSet, triangles with negative centroid Y are placed
// in NegYVerts so lateral Y drags mirror (-dy) without per-frame triangle scans.
func BuildComponentVertIndex(src *MeshBuffer, compSet, symSet map[uint32]bool) *ComponentVertIndex {
	if src == nil || len(src.Positions) < 3 || len(compSet) == 0 {
		return nil
	}
	nVerts := len(src.Positions) / 3
	// tag: 0 = static, 1 = +dy moved, 2 = -dy mirrored moved.
	tag := make([]uint8, nVerts)
	nTris := min(len(src.ComponentID), len(src.Indices)/3)

	posCount := 0
	negCount := 0
	for t := 0; t < nTris; t++ {
		cid := src.ComponentID[t]
		if !compSet[cid] {
			continue
		}
		vTag := uint8(1)
		if symSet != nil && symSet[cid] {
			var sumY float32
			for k := 0; k < 3; k++ {
				vi := int(src.Indices[t*3+k])
				if vi >= 0 && vi < nVerts {
					sumY += src.Positions[vi*3+1]
				}
			}
			if sumY < -1e-6 {
				vTag = 2
			}
		}
		for k := 0; k < 3; k++ {
			vi := int(src.Indices[t*3+k])
			if vi >= 0 && vi < nVerts && tag[vi] == 0 {
				tag[vi] = vTag
				if vTag == 2 {
					negCount++
				} else {
					posCount++
				}
			}
		}
	}

	if posCount == 0 && negCount == 0 {
		return nil
	}

	posVerts := make([]int32, 0, posCount)
	negVerts := make([]int32, 0, negCount)
	staticBox := math3d.EmptyBBox3()
	hasStatic := false
	pos := src.Positions
	for vi := 0; vi < nVerts; vi++ {
		switch tag[vi] {
		case 1:
			posVerts = append(posVerts, int32(vi))
		case 2:
			negVerts = append(negVerts, int32(vi))
		default:
			hasStatic = true
			staticBox.Expand(math3d.Vec3{
				X: float64(pos[vi*3]),
				Y: float64(pos[vi*3+1]),
				Z: float64(pos[vi*3+2]),
			})
		}
	}

	return &ComponentVertIndex{
		Base:       src,
		PosVerts:   posVerts,
		NegYVerts:  negVerts,
		StaticBBox: staticBox,
		HasStatic:  hasStatic,
	}
}

// TranslateSnapshot returns a race-free shallow-cloned MeshBuffer whose
// Positions slice has only the indexed vertices shifted by (dx, ±dy, dz),
// updating BBox incrementally from StaticBBox without scanning unmoved vertices.
func (idx *ComponentVertIndex) TranslateSnapshot(dx, dy, dz float32) *MeshBuffer {
	if idx == nil || idx.Base == nil {
		return nil
	}
	src := idx.Base
	cp := *src
	pos := make([]float32, len(src.Positions))
	copy(pos, src.Positions)

	bbox := math3d.EmptyBBox3()
	if idx.HasStatic {
		bbox = idx.StaticBBox
	}
	for _, vi32 := range idx.PosVerts {
		off := int(vi32) * 3
		x := pos[off] + dx
		y := pos[off+1] + dy
		z := pos[off+2] + dz
		pos[off] = x
		pos[off+1] = y
		pos[off+2] = z
		bbox.Expand(math3d.Vec3{X: float64(x), Y: float64(y), Z: float64(z)})
	}
	negDY := -dy
	for _, vi32 := range idx.NegYVerts {
		off := int(vi32) * 3
		x := pos[off] + dx
		y := pos[off+1] + negDY
		z := pos[off+2] + dz
		pos[off] = x
		pos[off+1] = y
		pos[off+2] = z
		bbox.Expand(math3d.Vec3{X: float64(x), Y: float64(y), Z: float64(z)})
	}
	cp.Positions = pos
	cp.BBox = bbox
	return &cp
}

// TranslateMeshRigid returns a race-free shallow-cloned MeshBuffer with all
// vertices shifted by (dx, dy, dz) and BBox shifted in O(1).
func TranslateMeshRigid(src *MeshBuffer, dx, dy, dz float32) *MeshBuffer {
	if src == nil {
		return nil
	}
	cp := *src
	n := len(src.Positions)
	pos := make([]float32, n)
	for i := 0; i+2 < n; i += 3 {
		pos[i] = src.Positions[i] + dx
		pos[i+1] = src.Positions[i+1] + dy
		pos[i+2] = src.Positions[i+2] + dz
	}
	cp.Positions = pos
	if !src.BBox.IsEmpty() {
		d := math3d.Vec3{X: float64(dx), Y: float64(dy), Z: float64(dz)}
		cp.BBox = math3d.BBox3{
			Min: src.BBox.Min.Add(d),
			Max: src.BBox.Max.Add(d),
		}
	} else {
		cp.ComputeBBox()
	}
	return &cp
}
