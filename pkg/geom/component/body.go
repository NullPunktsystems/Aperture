package component

import (
	"errors"
	"fmt"
	"math"

	"github.com/cinderflaer/aerosym/pkg/geom/nurbs"
	"github.com/cinderflaer/aerosym/pkg/math3d"
	"github.com/cinderflaer/aerosym/pkg/model"
)

// FuselageRing3D is an evaluated 3D cross-section loop of a fuselage/body in CAD coordinates.
type FuselageRing3D struct {
	StationX float64
	CenterZ  float64
	Width    float64
	Height   float64
	Area     float64
	Ring3D   []math3d.Vec3
}

// EvaluatedFuselage holds the lofted fuselage surface, B-Rep, and exact geometric integrals.
type EvaluatedFuselage struct {
	Spec    model.FuselageSpec
	Rings   []FuselageRing3D
	Surface *nurbs.NURBSSurface
	BRep    nurbs.BRepSolid
	Length  float64
	WetArea float64
	Volume  float64
	MaxArea float64
}

// EvaluateFuselage evaluates a model.FuselageSpec into cross-section rings, NURBS loft,
// B-Rep solid, and analytical cross-sectional volume/wetted-area integrals.
func EvaluateFuselage(spec model.FuselageSpec, nCirc int) (*EvaluatedFuselage, error) {
	if len(spec.Sections) < 2 {
		return nil, fmt.Errorf("component: fuselage %q requires at least 2 sections", spec.ID)
	}
	if nCirc < 12 {
		nCirc = 32
	}

	rings := make([]FuselageRing3D, len(spec.Sections))
	ringPts := make([][]math3d.Vec3, len(spec.Sections))

	for i, sec := range spec.Sections {
		pts := make([]math3d.Vec3, nCirc+1)
		a := 0.5 * sec.Width
		b := 0.5 * sec.Height
		mTop := sec.ExpTop
		if mTop <= 0 {
			mTop = 2.0
		}
		mBot := sec.ExpBot
		if mBot <= 0 {
			mBot = 2.0
		}
		x := spec.OriginCAD.X + sec.StationX
		cz := spec.OriginCAD.Z + sec.CenterZ

		for j := 0; j <= nCirc; j++ {
			theta := 2.0 * math.Pi * float64(j) / float64(nCirc)
			ct, st := math.Cos(theta), math.Sin(theta)
			var y, z float64
			if sec.Shape != "point" && a > 1e-12 && b > 1e-12 {
				exp := mTop
				if st < 0 {
					exp = mBot
				}
				inv := 2.0 / exp
				y = a * signPow(ct, inv)
				z = b * signPow(st, inv)
			}
			pts[j] = math3d.Vec3{X: x, Y: spec.OriginCAD.Y + y, Z: cz + z}
		}

		// Exact 2D polygon area via Green's theorem in Y-Z plane
		var area float64
		for j := 0; j < nCirc; j++ {
			p0, p1 := pts[j], pts[j+1]
			area += p0.Y*p1.Z - p1.Y*p0.Z
		}
		area = 0.5 * math.Abs(area)

		rings[i] = FuselageRing3D{
			StationX: sec.StationX,
			CenterZ:  sec.CenterZ,
			Width:    sec.Width,
			Height:   sec.Height,
			Area:     area,
			Ring3D:   pts,
		}
		ringPts[i] = pts
	}

	// Integrate volume (frustum formula) and wetted area across axial stations.
	var vol, wet, maxA float64
	for i := 0; i < len(rings); i++ {
		if rings[i].Area > maxA {
			maxA = rings[i].Area
		}
		if i == 0 {
			continue
		}
		r0, r1 := rings[i-1], rings[i]
		dx := math.Abs(r1.StationX - r0.StationX)
		vol += (dx / 3.0) * (r0.Area + r1.Area + math.Sqrt(r0.Area*r1.Area))
		for j := 0; j < nCirc; j++ {
			p00, p01 := r0.Ring3D[j], r0.Ring3D[j+1]
			p10, p11 := r1.Ring3D[j], r1.Ring3D[j+1]
			e1 := p10.Sub(p00)
			e2 := p01.Sub(p00)
			e3 := p11.Sub(p10)
			e4 := p01.Sub(p11)
			wet += 0.5*e1.Cross(e2).Norm() + 0.5*e3.Cross(e4).Norm()
		}
	}

	degU := 3
	if len(ringPts)-1 < degU {
		degU = len(ringPts) - 1
	}
	surf, err := nurbs.LoftSections(ringPts, degU, 3)
	if err != nil {
		return nil, err
	}
	length := math.Abs(rings[len(rings)-1].StationX - rings[0].StationX)

	return &EvaluatedFuselage{
		Spec:    spec,
		Rings:   rings,
		Surface: surf,
		BRep: nurbs.BRepSolid{
			PartNumber:   "PN-" + spec.ID,
			ComponentID:  spec.ID,
			MaterialSpec: "AMS-4045 (2024-T3)",
			Faces: []nurbs.BRepFace{{
				ID:          spec.ID + "_oml",
				ComponentID: spec.ID,
				Surface:     surf,
				OutwardSign: 1,
				ProfileTol:  0.001,
				SurfaceRa:   1.6e-6,
			}},
			BBox: surf.BBox(),
		},
		Length:  length,
		WetArea: wet,
		Volume:  vol,
		MaxArea: maxA,
	}, nil
}

// FuelTank represents an internal triangulated fuel cavity in CAD coordinates
// supporting exact Divergence-Theorem volume/CG and attitude-dependent partial fill.
type FuelTank struct {
	ID         string
	Vertices   []math3d.Vec3
	Triangles  [][3]uint32 // Outward CCW triangles
	FuelDensity float64    // kg/m^3 (e.g. Jet-A = 804.0 kg/m^3)
}

// BoxFuelTank creates a watertight rectangular fuel tank cavity for testing/layout.
func BoxFuelTank(id string, minCAD, maxCAD math3d.Vec3, density float64) *FuelTank {
	x0, y0, z0 := minCAD.X, minCAD.Y, minCAD.Z
	x1, y1, z1 := maxCAD.X, maxCAD.Y, maxCAD.Z
	verts := []math3d.Vec3{
		{X: x0, Y: y0, Z: z0}, // 0
		{X: x1, Y: y0, Z: z0}, // 1
		{X: x1, Y: y1, Z: z0}, // 2
		{X: x0, Y: y1, Z: z0}, // 3
		{X: x0, Y: y0, Z: z1}, // 4
		{X: x1, Y: y0, Z: z1}, // 5
		{X: x1, Y: y1, Z: z1}, // 6
		{X: x0, Y: y1, Z: z1}, // 7
	}
	tris := [][3]uint32{
		{0, 2, 1}, {0, 3, 2}, // bottom (-Z)
		{4, 5, 6}, {4, 6, 7}, // top (+Z)
		{0, 1, 5}, {0, 5, 4}, // -Y
		{2, 3, 7}, {2, 7, 6}, // +Y
		{0, 4, 7}, {0, 7, 3}, // -X
		{1, 2, 6}, {1, 6, 5}, // +X
	}
	return &FuelTank{ID: id, Vertices: verts, Triangles: tris, FuelDensity: density}
}

// TotalVolumeAndCG computes exact closed-cavity volume (m^3) and centroid (CAD m)
// via the 3D Divergence Theorem (signed tetrahedra from origin).
func (ft *FuelTank) TotalVolumeAndCG() (vol float64, cg math3d.Vec3) {
	return triMeshVolumeAndCG(ft.Vertices, ft.Triangles)
}

// PartialFillState computes exact wetted volume, mass, and CG at fillFrac in [0, 1]
// for an arbitrary gravity-up unit vector upCAD (default {0,0,1} for level flight)
// via safeguarded bisection on the horizontal liquid free-surface plane u.p = d*.
func (ft *FuelTank) PartialFillState(fillFrac float64, upCAD math3d.Vec3) (vol, massKg float64, cg math3d.Vec3, err error) {
	if fillFrac < 0 || fillFrac > 1 {
		return 0, 0, math3d.Vec3{}, errors.New("component: fillFrac must be in [0, 1]")
	}
	totalV, totalCG := ft.TotalVolumeAndCG()
	if totalV <= 1e-12 || fillFrac == 0 {
		return 0, 0, totalCG, nil
	}
	if fillFrac == 1 {
		return totalV, totalV * ft.FuelDensity, totalCG, nil
	}

	u := upCAD.Normalized()
	if u.NormSq() == 0 {
		u = math3d.Vec3{Z: 1}
	}
	dMin, dMax := math.Inf(1), math.Inf(-1)
	for _, v := range ft.Vertices {
		d := u.Dot(v)
		if d < dMin {
			dMin = d
		}
		if d > dMax {
			dMax = d
		}
	}

	targetV := fillFrac * totalV
	lo, hi := dMin, dMax
	var bestV float64
	var bestCG math3d.Vec3
	for iter := 0; iter < 50; iter++ {
		mid := 0.5 * (lo + hi)
		vMid, cgMid := clipClosedMeshBelowPlane(ft.Vertices, ft.Triangles, u, mid)
		bestV, bestCG = vMid, cgMid
		if math.Abs(vMid-targetV) <= 1e-7*totalV {
			break
		}
		if vMid < targetV {
			lo = mid
		} else {
			hi = mid
		}
	}
	return bestV, bestV * ft.FuelDensity, bestCG, nil
}

func triMeshVolumeAndCG(verts []math3d.Vec3, tris [][3]uint32) (float64, math3d.Vec3) {
	var vol6 float64
	var cgNum math3d.Vec3
	for _, t := range tris {
		v0, v1, v2 := verts[t[0]], verts[t[1]], verts[t[2]]
		dv6 := v0.Dot(v1.Cross(v2))
		vol6 += dv6
		cgNum = cgNum.Add(v0.Add(v1).Add(v2).Scale(dv6))
	}
	vol := vol6 / 6.0
	if math.Abs(vol) <= 1e-15 {
		return 0, math3d.Vec3{}
	}
	return vol, cgNum.Scale(1.0 / (4.0 * vol6))
}

// clipClosedMeshBelowPlane clips a closed convex/star-shaped triangulated cavity by u.p <= d,
// capping the liquid free-surface polygon so the Divergence Theorem yields exact volume & CG.
func clipClosedMeshBelowPlane(verts []math3d.Vec3, tris [][3]uint32, u math3d.Vec3, d float64) (float64, math3d.Vec3) {
	var outVerts []math3d.Vec3
	var outTris [][3]uint32
	type seg struct{ a, b math3d.Vec3 }
	var capSegs []seg

	addTri := func(a, b, c math3d.Vec3) {
		base := uint32(len(outVerts))
		outVerts = append(outVerts, a, b, c)
		outTris = append(outTris, [3]uint32{base, base + 1, base + 2})
	}

	for _, t := range tris {
		p := [3]math3d.Vec3{verts[t[0]], verts[t[1]], verts[t[2]]}
		s := [3]float64{u.Dot(p[0]) - d, u.Dot(p[1]) - d, u.Dot(p[2]) - d}
		var inIdx, outIdx []int
		for i := 0; i < 3; i++ {
			if s[i] <= 0 {
				inIdx = append(inIdx, i)
			} else {
				outIdx = append(outIdx, i)
			}
		}
		switch len(inIdx) {
		case 3:
			addTri(p[0], p[1], p[2])
		case 1:
			i0 := inIdx[0]
			i1 := (i0 + 1) % 3
			i2 := (i0 + 2) % 3
			q1 := p[i0].Lerp(p[i1], -s[i0]/(s[i1]-s[i0]))
			q2 := p[i0].Lerp(p[i2], -s[i0]/(s[i2]-s[i0]))
			addTri(p[i0], q1, q2)
			capSegs = append(capSegs, seg{q2, q1})
		case 2:
			o := outIdx[0]
			i1 := (o + 1) % 3
			i2 := (o + 2) % 3
			q1 := p[i1].Lerp(p[o], -s[i1]/(s[o]-s[i1]))
			q2 := p[i2].Lerp(p[o], -s[i2]/(s[o]-s[i2]))
			addTri(p[i1], p[i2], q2)
			addTri(p[i1], q2, q1)
			capSegs = append(capSegs, seg{q1, q2})
		}
	}

	// Cap the planar free surface using centroid fan with outward normal +u.
	if len(capSegs) > 0 {
		var center math3d.Vec3
		for _, sg := range capSegs {
			center = center.Add(sg.a).Add(sg.b)
		}
		center = center.Scale(1.0 / float64(2*len(capSegs)))
		for _, sg := range capSegs {
			// Ensure triangle normal aligns with +u
			n := sg.a.Sub(center).Cross(sg.b.Sub(center))
			if n.Dot(u) >= 0 {
				addTri(center, sg.a, sg.b)
			} else {
				addTri(center, sg.b, sg.a)
			}
		}
	}

	return triMeshVolumeAndCG(outVerts, outTris)
}

func signPow(x, p float64) float64 {
	if x < 0 {
		return -math.Pow(-x, p)
	}
	return math.Pow(x, p)
}
