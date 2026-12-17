package mesh

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BuildFuselageMesh constructs a watertight closed loft PanelMesh from an
// evaluated fuselage, stripping duplicate closing seam vertices on each ring
// and collapsing pointed/capped pole rings to a single shared pole vertex
// connected by a triangle fan (0 degenerate edges, 0 free edges).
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

	startPole := isCollapsedRing(rings[0]) || isPoleRingMesh(rings[0])
	endPole := isCollapsedRing(rings[len(rings)-1]) || isPoleRingMesh(rings[len(rings)-1])
	if !startPole && !endPole {
		return BuildClosedLoftMesh(rings, compID, surfID)
	}
	return buildPoleLoftMesh(rings, startPole, endPole, compID, surfID)
}

const meshFuselagePoleMaxRadiusM = 0.0025 // matches max(Width, Height) <= 0.005 m

func isCollapsedRing(ring []math3d.Vec3) bool {
	if len(ring) == 0 {
		return false
	}
	p0 := ring[0]
	for _, p := range ring[1:] {
		if p.Dist(p0) > 1e-7 {
			return false
		}
	}
	return true
}

func isPoleRingMesh(ring []math3d.Vec3) bool {
	if len(ring) == 0 {
		return false
	}
	c := ringCentroid(ring)
	for _, p := range ring {
		if p.Dist(c) > meshFuselagePoleMaxRadiusM {
			return false
		}
	}
	return true
}

func ringCentroid(ring []math3d.Vec3) math3d.Vec3 {
	if len(ring) == 0 {
		return math3d.Vec3{}
	}
	var c math3d.Vec3
	for _, p := range ring {
		c = c.Add(p)
	}
	return c.Scale(1.0 / float64(len(ring)))
}

func appendPanelTri(m *PanelMesh, v0, v1, v2, compID, surfID uint32) {
	p0, p1, p2 := m.Vertices[v0], m.Vertices[v1], m.Vertices[v2]
	c := p1.Sub(p0).Cross(p2.Sub(p0))
	cLen := c.Norm()
	var n math3d.Vec3
	if cLen > 1e-15 {
		n = c.Scale(1.0 / cLen)
	}
	m.Faces = append(m.Faces, [4]uint32{v0, v1, v2, v2})
	m.FaceIsTri = append(m.FaceIsTri, true)
	m.Normals = append(m.Normals, n)
	m.Areas = append(m.Areas, 0.5*cLen)
	m.ComponentID = append(m.ComponentID, compID)
	m.SurfaceID = append(m.SurfaceID, surfID)
}

func appendPanelQuad(m *PanelMesh, v0, v1, v2, v3, compID, surfID uint32) {
	p0, p1, p2, p3 := m.Vertices[v0], m.Vertices[v1], m.Vertices[v2], m.Vertices[v3]
	c := p2.Sub(p0).Cross(p3.Sub(p1))
	cLen := c.Norm()
	var n math3d.Vec3
	if cLen > 1e-15 {
		n = c.Scale(1.0 / cLen)
	}
	m.Faces = append(m.Faces, [4]uint32{v0, v1, v2, v3})
	m.FaceIsTri = append(m.FaceIsTri, false)
	m.Normals = append(m.Normals, n)
	m.Areas = append(m.Areas, 0.5*cLen)
	m.ComponentID = append(m.ComponentID, compID)
	m.SurfaceID = append(m.SurfaceID, surfID)
}

func buildPoleLoftMesh(rings [][]math3d.Vec3, startPole, endPole bool, compID, surfID uint32) *PanelMesh {
	nRings := len(rings)
	if nRings < 2 || len(rings[0]) < 3 {
		return &PanelMesh{}
	}
	nLoop := len(rings[0])
	for _, r := range rings {
		if len(r) != nLoop {
			return &PanelMesh{}
		}
	}

	lo := 0
	hi := nRings
	var startPt, endPt math3d.Vec3
	if startPole {
		startPt = ringCentroid(rings[0])
		lo = 1
		for lo < hi-1 && (isCollapsedRing(rings[lo]) || isPoleRingMesh(rings[lo])) {
			lo++
		}
	}
	if endPole {
		endPt = ringCentroid(rings[hi-1])
		hi--
		for hi-1 > lo && (isCollapsedRing(rings[hi-1]) || isPoleRingMesh(rings[hi-1])) {
			hi--
		}
	}
	if hi <= lo {
		return BuildClosedLoftMesh(rings, compID, surfID)
	}

	innerCount := hi - lo
	totalFaces := (innerCount-1)*nLoop + 2*nLoop
	m := &PanelMesh{
		Vertices:    make([]math3d.Vec3, 0, innerCount*nLoop+2),
		Faces:       make([][4]uint32, 0, totalFaces),
		FaceIsTri:   make([]bool, 0, totalFaces),
		Normals:     make([]math3d.Vec3, 0, totalFaces),
		Areas:       make([]float64, 0, totalFaces),
		ComponentID: make([]uint32, 0, totalFaces),
		SurfaceID:   make([]uint32, 0, totalFaces),
	}
	ringBase := make([]uint32, innerCount)
	for i := 0; i < innerCount; i++ {
		ringBase[i] = uint32(len(m.Vertices))
		m.Vertices = append(m.Vertices, rings[lo+i]...)
	}

	if !startPole {
		startPt = ringCentroid(rings[lo])
	}
	if !endPole {
		endPt = ringCentroid(rings[hi-1])
	}

	vStart := uint32(len(m.Vertices))
	m.Vertices = append(m.Vertices, startPt)
	vEnd := uint32(len(m.Vertices))
	m.Vertices = append(m.Vertices, endPt)

	for r := 0; r < innerCount-1; r++ {
		b0, b1 := ringBase[r], ringBase[r+1]
		for j := 0; j < nLoop; j++ {
			jn := (j + 1) % nLoop
			appendPanelQuad(m, b0+uint32(j), b0+uint32(jn), b1+uint32(jn), b1+uint32(j), compID, surfID)
		}
	}

	bFirst := ringBase[0]
	for j := 0; j < nLoop; j++ {
		jn := (j + 1) % nLoop
		appendPanelTri(m, vStart, bFirst+uint32(jn), bFirst+uint32(j), compID, surfID)
	}

	bLast := ringBase[innerCount-1]
	for j := 0; j < nLoop; j++ {
		jn := (j + 1) % nLoop
		appendPanelTri(m, vEnd, bLast+uint32(j), bLast+uint32(jn), compID, surfID)
	}

	if m.Volume() < 0 {
		for i := range m.Faces {
			f := m.Faces[i]
			if m.FaceIsTri[i] {
				m.Faces[i] = [4]uint32{f[0], f[2], f[1], f[1]}
			} else {
				m.Faces[i] = [4]uint32{f[0], f[3], f[2], f[1]}
			}
			m.Normals[i] = m.Normals[i].Neg()
		}
	}
	return m
}
