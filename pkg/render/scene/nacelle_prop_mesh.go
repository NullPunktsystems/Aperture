package scene

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func ringIsCollapsed(ring []math3d.Vec3) bool {
	if len(ring) < 2 {
		return true
	}
	p0 := ring[0]
	for _, p := range ring[1:] {
		if p.Dist(p0) > 1e-6 {
			return false
		}
	}
	return true
}

func appendClosedLoftSurface(mb *MeshBuffer, rings [][]math3d.Vec3, compID uint32, panelID *uint32) {
	if len(rings) < 2 {
		return
	}
	startTri := mb.TriangleCount()

	// Strip duplicate closing vertex if present on rings.
	clean := make([][]math3d.Vec3, len(rings))
	nLoop := 0
	for i, r := range rings {
		n := len(r)
		if n > 3 && r[0].Dist(r[n-1]) < 1e-9 {
			n--
		}
		clean[i] = r[:n]
		if i == 0 {
			nLoop = n
		} else if n != nLoop {
			return
		}
	}
	if nLoop < 3 {
		return
	}

	// Emit side surface quads / pole triangle fans.
	for r := 0; r < len(clean)-1; r++ {
		r0, r1 := clean[r], clean[r+1]
		c0, c1 := ringIsCollapsed(r0), ringIsCollapsed(r1)
		if c0 && c1 {
			continue
		}
		if c0 {
			pole := r0[0]
			for j := 0; j < nLoop; j++ {
				jn := (j + 1) % nLoop
				appendTri(mb, pole, r1[jn], r1[j], compID, *panelID)
			}
			*panelID++
			continue
		}
		if c1 {
			pole := r1[0]
			for j := 0; j < nLoop; j++ {
				jn := (j + 1) % nLoop
				appendTri(mb, pole, r0[j], r0[jn], compID, *panelID)
			}
			*panelID++
			continue
		}
		for j := 0; j < nLoop; j++ {
			jn := (j + 1) % nLoop
			appendQuad(mb, r0[j], r0[jn], r1[jn], r1[j], compID, panelID)
		}
	}

	// Cap open ends with centroid triangle fans if not collapsed poles.
	capRing := func(ring []math3d.Vec3, reverse bool) {
		if ringIsCollapsed(ring) {
			return
		}
		var c math3d.Vec3
		for _, p := range ring {
			c = c.Add(p)
		}
		c = c.Scale(1.0 / float64(len(ring)))
		for j := 0; j < nLoop; j++ {
			jn := (j + 1) % nLoop
			if reverse {
				appendTri(mb, c, ring[jn], ring[j], compID, *panelID)
			} else {
				appendTri(mb, c, ring[j], ring[jn], compID, *panelID)
			}
		}
		*panelID++
	}
	capRing(clean[0], true)
	capRing(clean[len(clean)-1], false)

	// Verify positive signed volume (outward CCW); flip triangle winding if inverted.
	endTri := mb.TriangleCount()
	var vol6 float64
	for t := startTri; t < endTri; t++ {
		i0, i1, i2 := mb.Indices[t*3], mb.Indices[t*3+1], mb.Indices[t*3+2]
		p0 := math3d.Vec3{X: float64(mb.Positions[i0*3]), Y: float64(mb.Positions[i0*3+1]), Z: float64(mb.Positions[i0*3+2])}
		p1 := math3d.Vec3{X: float64(mb.Positions[i1*3]), Y: float64(mb.Positions[i1*3+1]), Z: float64(mb.Positions[i1*3+2])}
		p2 := math3d.Vec3{X: float64(mb.Positions[i2*3]), Y: float64(mb.Positions[i2*3+1]), Z: float64(mb.Positions[i2*3+2])}
		vol6 += p0.Dot(p1.Cross(p2))
	}
	if vol6 < 0 {
		for t := startTri; t < endTri; t++ {
			mb.Indices[t*3+1], mb.Indices[t*3+2] = mb.Indices[t*3+2], mb.Indices[t*3+1]
			for k := 0; k < 3; k++ {
				vi := mb.Indices[t*3+k]
				mb.Normals[vi*3] = -mb.Normals[vi*3]
				mb.Normals[vi*3+1] = -mb.Normals[vi*3+1]
				mb.Normals[vi*3+2] = -mb.Normals[vi*3+2]
			}
		}
	}
}

// AppendPropellerMesh appends a watertight 3D parametric propeller (spinner +
// N twisted airfoil blades) to mb under compID.
func AppendPropellerMesh(mb *MeshBuffer, spec component.PropellerSpec, compID uint32, panelID *uint32) {
	if mb == nil {
		return
	}
	ep, err := component.EvaluatePropeller(spec, 10)
	if err != nil || ep == nil {
		return
	}
	spinRings := make([][]math3d.Vec3, len(ep.SpinnerRings))
	for i, r := range ep.SpinnerRings {
		spinRings[i] = r.Ring3D
	}
	appendClosedLoftSurface(mb, spinRings, compID, panelID)
	for _, bladeStations := range ep.Blades {
		appendClosedLoftSurface(mb, bladeStations, compID, panelID)
	}
}

func appendNacelleWithPoleRecs(
	mb *MeshBuffer,
	nac model.NacelleSpec,
	compID uint32,
	panelID *uint32,
	poleRecs *[]poleFanRecord,
) {
	fSpec := component.NacelleToFuselageSpec(nac)
	isProp := component.IsPropellerNacelle(nac)
	if !isProp {
		fSpec.OpenNose = true
		fSpec.OpenAft = true
	}
	appendOneNacelle := func(fs model.FuselageSpec, nSpec model.NacelleSpec) {
		startTri := mb.TriangleCount()
		startPole := len(*poleRecs)
		appendFuselageWithPoleRecs(mb, fs, compID, panelID, poleRecs)
		if fs.RotationDeg.X != 0 || fs.RotationDeg.Y != 0 || fs.RotationDeg.Z != 0 {
			pivot := fs.OriginCAD
			if len(fs.Sections) >= 2 {
				cx := 0.5 * (fs.Sections[0].StationX + fs.Sections[len(fs.Sections)-1].StationX)
				pivot = math3d.Vec3{X: fs.OriginCAD.X + cx, Y: fs.OriginCAD.Y, Z: fs.OriginCAD.Z}
			}
			rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), pivot, fs.RotationDeg, false)
			for r := startPole; r < len(*poleRecs); r++ {
				(*poleRecs)[r].axialDir = model.RotatePointEulerDeg((*poleRecs)[r].axialDir, fs.RotationDeg).Normalized()
			}
		}
		if pSpec, ok := component.PropellerSpecFromNacelle(nSpec); ok {
			AppendPropellerMesh(mb, pSpec, compID, panelID)
		}
	}

	appendOneNacelle(fSpec, nac)
	if nac.Symmetric && math.Abs(nac.OriginCAD.Y) > 1e-4 {
		mirN := nac
		mirN.Symmetric = false
		mirN.OriginCAD.Y = -nac.OriginCAD.Y
		mirN.RotationDeg = math3d.Vec3{X: -nac.RotationDeg.X, Y: nac.RotationDeg.Y, Z: -nac.RotationDeg.Z}
		mirF := fSpec
		mirF.Symmetric = false
		mirF.OriginCAD.Y = -fSpec.OriginCAD.Y
		mirF.RotationDeg = mirN.RotationDeg
		appendOneNacelle(mirF, mirN)
	}
}
