package component

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/nurbs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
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
	Mirror  *EvaluatedFuselage // Non-nil when Spec.Symmetric && |OriginCAD.Y| > 1e-4
}

// EvaluateFuselage evaluates a model.FuselageSpec into cross-section rings, NURBS loft,
// B-Rep solid, and analytical cross-sectional volume/wetted-area integrals.
func EvaluateFuselage(spec model.FuselageSpec, nCirc int) (*EvaluatedFuselage, error) {
	if len(spec.Sections) < 2 {
		return nil, fmt.Errorf("component: fuselage %q requires at least 2 sections", spec.ID)
	}
	if !isFinite(spec.OriginCAD.X) || !isFinite(spec.OriginCAD.Y) || !isFinite(spec.OriginCAD.Z) ||
		!isFinite(spec.OpenArcStartDeg) || !isFinite(spec.OpenArcEndDeg) || !isFinite(spec.ShellThicknessM) ||
		!isFinite(spec.FrontCapLenM) || !isFinite(spec.RearCapLenM) {
		return nil, fmt.Errorf("component: fuselage %q has non-finite parameter", spec.ID)
	}
	if spec.ShellThicknessM < 0 {
		return nil, fmt.Errorf("component: fuselage %q shell_thickness_m must be >= 0 (got %g)", spec.ID, spec.ShellThicknessM)
	}
	if spec.FrontCapLenM < 0 || spec.RearCapLenM < 0 {
		return nil, fmt.Errorf("component: fuselage %q cap lengths must be >= 0 (got front=%g, rear=%g)", spec.ID, spec.FrontCapLenM, spec.RearCapLenM)
	}
	for i, sec := range spec.Sections {
		if !isFinite(sec.StationX) || !isFinite(sec.CenterZ) || !isFinite(sec.Width) ||
			!isFinite(sec.Height) || !isFinite(sec.ExpTop) || !isFinite(sec.ExpBot) ||
			!isFinite(sec.OpenArcStartDeg) || !isFinite(sec.OpenArcEndDeg) {
			return nil, fmt.Errorf("component: fuselage %q section %d has non-finite parameter", spec.ID, i)
		}
		if sec.Width < 0 || sec.Height < 0 {
			return nil, fmt.Errorf("component: fuselage %q section %d width/height must be >= 0 (got %g, %g)", spec.ID, i, sec.Width, sec.Height)
		}
		for k, pt := range sec.ContourYZ {
			if !isFinite(pt[0]) || !isFinite(pt[1]) {
				return nil, fmt.Errorf("component: fuselage %q section %d contour_yz[%d] has non-finite coordinate", spec.ID, i, k)
			}
		}
		if i > 0 && sec.StationX < spec.Sections[i-1].StationX {
			return nil, fmt.Errorf("component: fuselage %q section %d station_x must be non-decreasing (%g < %g)", spec.ID, i, sec.StationX, spec.Sections[i-1].StationX)
		}
	}
	if spec.Sections[len(spec.Sections)-1].StationX <= spec.Sections[0].StationX {
		return nil, fmt.Errorf("component: fuselage %q length must be > 0", spec.ID)
	}
	if nCirc < 12 {
		nCirc = 32
	}

	sections := resampleFuselageSections(spec.Sections)
	sections = applyFuselageEndCapSections(spec, sections)
	anyOpen := spec.OpenLoop
	openMidDeg := 270.0
	for _, sec := range sections {
		if isOpen, sDeg, eDeg := spec.EffectiveOpenArc(sec); isOpen {
			anyOpen = true
			openMidDeg = 0.5 * (sDeg + eDeg)
			break
		}
	}
	nArc := nCirc / 2
	if nArc < 8 {
		nArc = 8
	}

	rings := make([]FuselageRing3D, len(sections))
	ringPts := make([][]math3d.Vec3, len(sections))

	for i, sec := range sections {
		x := spec.OriginCAD.X + sec.StationX
		cz := spec.OriginCAD.Z + sec.CenterZ
		var pts []math3d.Vec3

		if anyOpen {
			isOpen, startDeg, endDeg := spec.EffectiveOpenArc(sec)
			if !isOpen && endDeg-startDeg >= 356.0 {
				startDeg = openMidDeg - 178.0
				endDeg = openMidDeg + 178.0
			}
			pts = buildOpenArcShellRing(spec, sec, x, cz, nArc, startDeg, endDeg)
		} else if (i == 0 || i == len(sections)-1) && isFuselagePoleSection(sec) {
			poleY, poleZ := model.FuselageSectionLocalCenterYZ(sec)
			pole := math3d.Vec3{X: x, Y: spec.OriginCAD.Y + poleY, Z: cz + poleZ}
			pts = make([]math3d.Vec3, nCirc+1)
			for j := 0; j <= nCirc; j++ {
				pts[j] = pole
			}
		} else {
			pts = make([]math3d.Vec3, nCirc+1)
			for j := 0; j <= nCirc; j++ {
				theta := 2.0 * math.Pi * float64(j) / float64(nCirc)
				y, z := evalFuselageCrossSectionPoint(sec, theta)
				pts[j] = math3d.Vec3{X: x, Y: spec.OriginCAD.Y + y, Z: cz + z}
			}
		}

		// Exact 2D polygon area via Green's theorem in Y-Z plane
		var area float64
		nSeg := len(pts) - 1
		for j := 0; j < nSeg; j++ {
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

	if spec.RotationDeg.X != 0 || spec.RotationDeg.Y != 0 || spec.RotationDeg.Z != 0 {
		pivot := spec.OriginCAD
		if len(spec.Sections) >= 2 {
			cx := 0.5 * (spec.Sections[0].StationX + spec.Sections[len(spec.Sections)-1].StationX)
			cz := 0.5 * (spec.Sections[0].CenterZ + spec.Sections[len(spec.Sections)-1].CenterZ)
			pivot = math3d.Vec3{X: spec.OriginCAD.X + cx, Y: spec.OriginCAD.Y, Z: spec.OriginCAD.Z + cz}
		}
		for i := range rings {
			for j := range rings[i].Ring3D {
				rings[i].Ring3D[j] = model.RotatePointAboutEulerDeg(rings[i].Ring3D[j], pivot, spec.RotationDeg)
			}
			ringPts[i] = rings[i].Ring3D
		}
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
		nSeg := len(r0.Ring3D) - 1
		for j := 0; j < nSeg; j++ {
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

	out := &EvaluatedFuselage{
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
	}
	if spec.Symmetric && math.Abs(spec.OriginCAD.Y) > 1e-4 {
		if mir, err := EvaluateFuselage(MirroredFuselageSpec(spec), nCirc); err == nil {
			out.Mirror = mir
			out.BRep.BBox = out.BRep.BBox.Union(mir.BRep.BBox)
		}
	}
	return out, nil
}

// FuelTank represents an internal triangulated fuel cavity in CAD coordinates
// supporting exact Divergence-Theorem volume/CG and attitude-dependent partial fill.
type FuelTank struct {
	ID          string
	Vertices    []math3d.Vec3
	Triangles   [][3]uint32 // Outward CCW triangles
	FuelDensity float64     // kg/m^3 (e.g. Jet-A = 804.0 kg/m^3)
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

func applySectionTransformYZBody(sec model.FuselageSection, y, z float64) (float64, float64) {
	if sec.RotateDeg != 0 {
		rad := sec.RotateDeg * math.Pi / 180.0
		cr, sr := math.Cos(rad), math.Sin(rad)
		y, z = y*cr-z*sr, y*sr+z*cr
	}
	return y + sec.OffsetY, z
}

func applyFuselageEndCapSections(spec model.FuselageSpec, sections []model.FuselageSection) []model.FuselageSection {
	if len(sections) == 0 || spec.OpenLoop {
		return sections
	}
	firstSec := sections[0]
	lastSec := sections[len(sections)-1]

	frontCap := spec.EffectiveFrontCapType()
	frontLen := spec.EffectiveFrontCapLenM()
	var frontTs []float64
	if !firstSec.OpenLoop && model.FuselageCapHasLength(frontCap) && frontLen > 1e-6 && model.FuselageSectionMaxRadius(firstSec) > 1e-4 {
		frontTs = model.FuselageCapSampleTs(frontCap)
	}

	rearCap := spec.EffectiveRearCapType()
	rearLen := spec.EffectiveRearCapLenM()
	var rearTs []float64
	if !lastSec.OpenLoop && model.FuselageCapHasLength(rearCap) && rearLen > 1e-6 && model.FuselageSectionMaxRadius(lastSec) > 1e-4 {
		rearTs = model.FuselageCapSampleTs(rearCap)
	}

	if len(frontTs) == 0 && len(rearTs) == 0 {
		return sections
	}

	out := make([]model.FuselageSection, 0, len(frontTs)+len(sections)+len(rearTs))
	for k := len(frontTs) - 1; k >= 0; k-- {
		out = append(out, model.BuildFuselageCapSection(firstSec, frontCap, frontLen, false, frontTs[k]))
	}
	out = append(out, sections...)
	for _, t := range rearTs {
		out = append(out, model.BuildFuselageCapSection(lastSec, rearCap, rearLen, true, t))
	}
	return out
}

// evalFuselageCrossSectionPoint evaluates a single Y-Z ring point for freeform
// ContourYZ, ellipse, superellipse, point, or stealth chine cross-sections.
func evalFuselageCrossSectionPoint(sec model.FuselageSection, theta float64) (y, z float64) {
	if len(sec.ContourYZ) >= 3 {
		u := math.Mod(theta/(2.0*math.Pi), 1.0)
		if u < 0 {
			u += 1.0
		}
		y, z = sampleContourYZ(sec.ContourYZ, u, true)
		return applySectionTransformYZBody(sec, y, z)
	}
	a := 0.5 * sec.Width
	b := 0.5 * sec.Height
	if sec.Shape == "point" || a <= 1e-12 || b <= 1e-12 {
		return applySectionTransformYZBody(sec, 0, 0)
	}
	ct, st := math.Cos(theta), math.Sin(theta)
	if sec.Shape == "chine" {
		// Stealth chine: sharp finite-angle lateral chine edge at (y = ±a, z = 0)
		// with convex arched upper deck and belly controlled by ExpTop/ExpBot (>= 1).
		k := sec.ExpTop
		if st < 0 {
			k = sec.ExpBot
		}
		if k <= 0 {
			k = 2.0
		}
		k = math.Max(1.0, k)
		y = a * ct
		mag := math.Max(0, 1.0-math.Pow(math.Abs(ct), k))
		if st < 0 {
			z = -b * mag
		} else {
			z = b * mag
		}
		return applySectionTransformYZBody(sec, y, z)
	}
	exp := sec.ExpTop
	if st < 0 {
		exp = sec.ExpBot
	}
	if exp <= 0 {
		exp = 2.0
	}
	inv := 2.0 / exp
	return applySectionTransformYZBody(sec, a*signPow(ct, inv), b*signPow(st, inv))
}

// sampleContourYZ resamples a freeform 2D (Y, Z) contour by cumulative arc length.
func sampleContourYZ(pts [][2]float64, u float64, closed bool) (y, z float64) {
	n := len(pts)
	if n == 0 {
		return 0, 0
	}
	if n == 1 {
		return pts[0][0], pts[0][1]
	}

	nSegs := n - 1
	if closed {
		nSegs = n
	}
	cum := make([]float64, nSegs+1)
	for i := 0; i < nSegs; i++ {
		p0 := pts[i]
		p1 := pts[(i+1)%n]
		cum[i+1] = cum[i] + math.Hypot(p1[0]-p0[0], p1[1]-p0[1])
	}
	total := cum[nSegs]
	if total <= 1e-12 {
		return pts[0][0], pts[0][1]
	}

	if closed {
		u = math.Mod(u, 1.0)
		if u < 0 {
			u += 1.0
		}
	} else {
		if u <= 0 {
			return pts[0][0], pts[0][1]
		}
		if u >= 1 {
			return pts[n-1][0], pts[n-1][1]
		}
	}

	target := u * total
	for i := 0; i < nSegs; i++ {
		if target <= cum[i+1] || i == nSegs-1 {
			segLen := cum[i+1] - cum[i]
			p0 := pts[i]
			p1 := pts[(i+1)%n]
			if segLen <= 1e-12 {
				return p0[0], p0[1]
			}
			t := (target - cum[i]) / segLen
			return p0[0] + t*(p1[0]-p0[0]), p0[1] + t*(p1[1]-p0[1])
		}
	}
	return pts[0][0], pts[0][1]
}

// buildOpenArcShellRing constructs a closed thin-walled double-sided cross-section ring
// (outer arc + rim + offset inner arc + rim) spanning [startDeg, endDeg].
func buildOpenArcShellRing(
	spec model.FuselageSpec,
	sec model.FuselageSection,
	x, cz float64,
	nArc int,
	startDeg, endDeg float64,
) []math3d.Vec3 {
	if endDeg-startDeg >= 356.0 {
		// Prevent a pinched non-manifold seam where outer[0] == outer[nArc] on
		// closed stations of a fuselage that also contains open-loop cockpit bays.
		endDeg = startDeg + 356.0
	}
	startRad := startDeg * math.Pi / 180.0
	endRad := endDeg * math.Pi / 180.0

	outer := make([][2]float64, nArc+1)
	var sumY, sumZ float64
	for k := 0; k <= nArc; k++ {
		frac := float64(k) / float64(nArc)
		var y, z float64
		if len(sec.ContourYZ) >= 3 && sec.OpenLoop && sec.OpenArcStartDeg == 0 && sec.OpenArcEndDeg == 0 {
			y, z = sampleContourYZ(sec.ContourYZ, frac, false)
		} else {
			theta := startRad + frac*(endRad-startRad)
			y, z = evalFuselageCrossSectionPoint(sec, theta)
		}
		outer[k] = [2]float64{y, z}
		sumY += y
		sumZ += z
	}
	cY := sumY / float64(nArc+1)
	cZ := sumZ / float64(nArc+1)

	maxR := 0.0
	for _, p := range outer {
		if d := math.Hypot(p[0]-cY, p[1]-cZ); d > maxR {
			maxR = d
		}
	}

	thick := spec.ShellThicknessM
	if thick <= 0 {
		thick = 0.035
	}
	tEff := thick
	if maxR > 1e-9 {
		tEff = math.Min(thick, math.Max(1e-4, 0.35*maxR))
	} else {
		tEff = 1e-4
	}

	// Compute smooth 2D unit normals along the arc and orient consistently inward toward centroid.
	normals := make([][2]float64, nArc+1)
	inwardScore := 0.0
	for k := 0; k <= nArc; k++ {
		var ty, tz float64
		switch k {
		case 0:
			ty = outer[1][0] - outer[0][0]
			tz = outer[1][1] - outer[0][1]
		case nArc:
			ty = outer[nArc][0] - outer[nArc-1][0]
			tz = outer[nArc][1] - outer[nArc-1][1]
		default:
			ty = outer[k+1][0] - outer[k-1][0]
			tz = outer[k+1][1] - outer[k-1][1]
		}
		tLen := math.Hypot(ty, tz)
		if tLen > 1e-12 {
			ny, nz := -tz/tLen, ty/tLen
			normals[k] = [2]float64{ny, nz}
			inwardScore += (cY-outer[k][0])*ny + (cZ-outer[k][1])*nz
		}
	}
	sign := 1.0
	if inwardScore < 0 {
		sign = -1.0
	}

	inner := make([][2]float64, nArc+1)
	// Use consistent centroid-radial shrink across near-closed arcs and custom
	// non-convex contours so transitioning between closed stations and open bays
	// never flips inner-wall offset direction and self-intersects.
	useRadialShrink := endDeg-startDeg >= 240.0 || len(sec.ContourYZ) >= 3
	if !useRadialShrink {
		for k := 0; k <= nArc; k++ {
			inner[k] = [2]float64{
				outer[k][0] + sign*tEff*normals[k][0],
				outer[k][1] + sign*tEff*normals[k][1],
			}
		}
		if polylineSelfIntersects2D(inner) || polylinesIntersect2D(outer, inner) {
			useRadialShrink = true
		}
	}
	if useRadialShrink {
		scale := 0.90
		if maxR > 1e-9 {
			scale = 1.0 - tEff/maxR
		}
		if scale < 0.55 {
			scale = 0.55
		} else if scale > 0.90 {
			scale = 0.90
		}
		for k := 0; k <= nArc; k++ {
			inner[k] = [2]float64{
				cY + scale*(outer[k][0]-cY),
				cZ + scale*(outer[k][1]-cZ),
			}
		}
	}

	pts := make([]math3d.Vec3, 0, 2*(nArc+1)+1)
	for k := 0; k <= nArc; k++ {
		pts = append(pts, math3d.Vec3{
			X: x,
			Y: spec.OriginCAD.Y + outer[k][0],
			Z: cz + outer[k][1],
		})
	}
	for k := nArc; k >= 0; k-- {
		pts = append(pts, math3d.Vec3{
			X: x,
			Y: spec.OriginCAD.Y + inner[k][0],
			Z: cz + inner[k][1],
		})
	}
	pts = append(pts, pts[0])
	return pts
}

func segProperIntersect2D(a, b, c, d [2]float64) bool {
	cross := func(p, q, r [2]float64) float64 {
		return (q[0]-p[0])*(r[1]-p[1]) - (q[1]-p[1])*(r[0]-p[0])
	}
	const eps = 1e-12
	d1 := cross(a, b, c)
	d2 := cross(a, b, d)
	d3 := cross(c, d, a)
	d4 := cross(c, d, b)
	return ((d1 > eps && d2 < -eps) || (d1 < -eps && d2 > eps)) &&
		((d3 > eps && d4 < -eps) || (d3 < -eps && d4 > eps))
}

func polylineSelfIntersects2D(pts [][2]float64) bool {
	n := len(pts) - 1
	for i := 0; i < n; i++ {
		for j := i + 2; j < n; j++ {
			if segProperIntersect2D(pts[i], pts[i+1], pts[j], pts[j+1]) {
				return true
			}
		}
	}
	return false
}

func polylinesIntersect2D(a, b [][2]float64) bool {
	for i := 0; i+1 < len(a); i++ {
		for j := 0; j+1 < len(b); j++ {
			if segProperIntersect2D(a[i], a[i+1], b[j], b[j+1]) {
				return true
			}
		}
	}
	return false
}

func sampleSectionContourForBlend(sec model.FuselageSection, m int) [][2]float64 {
	out := make([][2]float64, m)
	if len(sec.ContourYZ) >= 3 {
		closed := !sec.OpenLoop
		for k := 0; k < m; k++ {
			var u float64
			if closed {
				u = float64(k) / float64(m)
			} else {
				u = float64(k) / float64(m-1)
			}
			y, z := sampleContourYZ(sec.ContourYZ, u, closed)
			out[k] = [2]float64{y, z}
		}
		return out
	}
	for k := 0; k < m; k++ {
		theta := 2.0 * math.Pi * float64(k) / float64(m)
		y, z := evalFuselageCrossSectionPoint(sec, theta)
		out[k] = [2]float64{y, z}
	}
	return out
}

// resampleFuselageSections smoothly subdivides coarse axial fuselage stations
// (<= 12 input stations) into 4 sub-rings per axial span using Fritsch-Carlson
// monotone cubic Hermite (PCHIP) interpolation so fuselages, nose cones, and
// canopies loft as sleek continuously curved surfaces with zero overshoot and
// crisp nose/tail endpoints.
func resampleFuselageSections(in []model.FuselageSection) []model.FuselageSection {
	n := len(in)
	if n < 2 {
		return in
	}
	// Even when n > 12 (dense sculpted fuselages like 5thgen), insert smooth
	// transition rings across any open/closed cockpit-bay boundary so the outer
	// wall arc does not jump discontinuously across the inner wall.
	if n > 12 {
		hasTransition := false
		for i := 0; i < n-1; i++ {
			if in[i].OpenLoop != in[i+1].OpenLoop {
				hasTransition = true
				break
			}
		}
		if !hasTransition {
			return in
		}
		out := make([]model.FuselageSection, 0, n+12)
		const transDivs = 4
		for i := 0; i < n-1; i++ {
			out = append(out, in[i])
			if in[i].OpenLoop == in[i+1].OpenLoop {
				continue
			}
			hasContour := len(in[i].ContourYZ) >= 3 || len(in[i+1].ContourYZ) >= 3
			var c0, c1 [][2]float64
			if hasContour {
				m := max(32, max(len(in[i].ContourYZ), len(in[i+1].ContourYZ)))
				c0 = sampleSectionContourForBlend(in[i], m)
				c1 = sampleSectionContourForBlend(in[i+1], m)
			}
			s0, e0 := in[i].OpenArcStartDeg, in[i].OpenArcEndDeg
			s1, e1 := in[i+1].OpenArcStartDeg, in[i+1].OpenArcEndDeg
			if !in[i].OpenLoop {
				mid := 0.5 * (s1 + e1)
				s0, e0 = mid-178.0, mid+178.0
			}
			if !in[i+1].OpenLoop {
				mid := 0.5 * (s0 + e0)
				s1, e1 = mid-178.0, mid+178.0
			}
			for s := 1; s < transDivs; s++ {
				u := float64(s) / float64(transDivs)
				shape := in[i].Shape
				if in[i].Shape == "chine" || in[i+1].Shape == "chine" {
					shape = "chine"
				}
				sub := model.FuselageSection{
					StationX:        in[i].StationX + u*(in[i+1].StationX-in[i].StationX),
					CenterZ:         in[i].CenterZ + u*(in[i+1].CenterZ-in[i].CenterZ),
					Width:           in[i].Width + u*(in[i+1].Width-in[i].Width),
					Height:          in[i].Height + u*(in[i+1].Height-in[i].Height),
					Shape:           shape,
					ExpTop:          in[i].ExpTop + u*(in[i+1].ExpTop-in[i].ExpTop),
					ExpBot:          in[i].ExpBot + u*(in[i+1].ExpBot-in[i].ExpBot),
					OpenLoop:        true,
					OpenArcStartDeg: s0 + u*(s1-s0),
					OpenArcEndDeg:   e0 + u*(e1-e0),
				}
				if hasContour {
					blended := make([][2]float64, len(c0))
					for k := range c0 {
						blended[k] = [2]float64{
							c0[k][0] + u*(c1[k][0]-c0[k][0]),
							c0[k][1] + u*(c1[k][1]-c0[k][1]),
						}
					}
					sub.ContourYZ = blended
				}
				out = append(out, sub)
			}
		}
		out = append(out, in[n-1])
		return out
	}
	// Verify strictly increasing StationX; if not, keep original sections untouched.
	for i := 1; i < n; i++ {
		if in[i].StationX <= in[i-1].StationX+1e-9 {
			return in
		}
	}

	xs := make([]float64, n)
	czs := make([]float64, n)
	ws := make([]float64, n)
	hs := make([]float64, n)
	etops := make([]float64, n)
	ebots := make([]float64, n)
	for i, s := range in {
		xs[i] = s.StationX
		czs[i] = s.CenterZ
		ws[i] = s.Width
		hs[i] = s.Height
		et := s.ExpTop
		if et <= 0 {
			et = 2.0
		}
		eb := s.ExpBot
		if eb <= 0 {
			eb = 2.0
		}
		etops[i] = et
		ebots[i] = eb
	}

	mCZ := pchipSlopes(xs, czs)
	mW := pchipSlopes(xs, ws)
	mH := pchipSlopes(xs, hs)
	mET := pchipSlopes(xs, etops)
	mEB := pchipSlopes(xs, ebots)

	const subDivs = 4
	out := make([]model.FuselageSection, 0, (n-1)*subDivs+1)
	for i := 0; i < n-1; i++ {
		out = append(out, in[i])
		h := xs[i+1] - xs[i]
		hasContour := len(in[i].ContourYZ) >= 3 || len(in[i+1].ContourYZ) >= 3
		var c0, c1 [][2]float64
		if hasContour {
			m := len(in[i].ContourYZ)
			if len(in[i+1].ContourYZ) > m {
				m = len(in[i+1].ContourYZ)
			}
			if m < 32 {
				m = 32
			}
			c0 = sampleSectionContourForBlend(in[i], m)
			c1 = sampleSectionContourForBlend(in[i+1], m)
		}
		for s := 1; s < subDivs; s++ {
			u := float64(s) / float64(subDivs)
			wVal := math.Max(0, hermiteEval(ws[i], ws[i+1], mW[i], mW[i+1], h, u))
			hVal := math.Max(0, hermiteEval(hs[i], hs[i+1], mH[i], mH[i+1], h, u))
			etVal := math.Max(0.5, hermiteEval(etops[i], etops[i+1], mET[i], mET[i+1], h, u))
			ebVal := math.Max(0.5, hermiteEval(ebots[i], ebots[i+1], mEB[i], mEB[i+1], h, u))
			shape := "superellipse"
			if in[i].Shape == "chine" || in[i+1].Shape == "chine" {
				shape = "chine"
			} else if in[i].Shape == "ellipse" && in[i+1].Shape == "ellipse" {
				shape = "ellipse"
			}
			subSec := model.FuselageSection{
				StationX:  xs[i] + u*h,
				CenterZ:   hermiteEval(czs[i], czs[i+1], mCZ[i], mCZ[i+1], h, u),
				OffsetY:   in[i].OffsetY + u*(in[i+1].OffsetY-in[i].OffsetY),
				RotateDeg: in[i].RotateDeg + u*(in[i+1].RotateDeg-in[i].RotateDeg),
				Width:     wVal,
				Height:    hVal,
				Shape:     shape,
				ExpTop:    etVal,
				ExpBot:    ebVal,
			}
			if hasContour {
				blended := make([][2]float64, len(c0))
				for k := range c0 {
					blended[k] = [2]float64{
						c0[k][0] + u*(c1[k][0]-c0[k][0]),
						c0[k][1] + u*(c1[k][1]-c0[k][1]),
					}
				}
				subSec.ContourYZ = blended
			}
			if in[i].OpenLoop || in[i+1].OpenLoop {
				subSec.OpenLoop = true
				s0, e0 := in[i].OpenArcStartDeg, in[i].OpenArcEndDeg
				s1, e1 := in[i+1].OpenArcStartDeg, in[i+1].OpenArcEndDeg
				if !in[i].OpenLoop {
					mid := 0.5 * (s1 + e1)
					s0, e0 = mid-179.5, mid+179.5
				}
				if !in[i+1].OpenLoop {
					mid := 0.5 * (s0 + e0)
					s1, e1 = mid-179.5, mid+179.5
				}
				subSec.OpenArcStartDeg = s0 + u*(s1-s0)
				subSec.OpenArcEndDeg = e0 + u*(e1-e0)
			}
			out = append(out, subSec)
		}
	}
	out = append(out, in[n-1])
	return out
}

// pchipSlopes computes Fritsch-Carlson monotone piecewise cubic Hermite tangents.
func pchipSlopes(x, y []float64) []float64 {
	n := len(x)
	m := make([]float64, n)
	if n == 2 {
		d := (y[1] - y[0]) / (x[1] - x[0])
		m[0], m[1] = d, d
		return m
	}
	h := make([]float64, n-1)
	d := make([]float64, n-1)
	for i := 0; i < n-1; i++ {
		h[i] = x[i+1] - x[i]
		d[i] = (y[i+1] - y[i]) / h[i]
	}
	for i := 1; i < n-1; i++ {
		if d[i-1]*d[i] <= 0 {
			m[i] = 0
		} else {
			w1 := 2.0*h[i] + h[i-1]
			w2 := h[i] + 2.0*h[i-1]
			m[i] = (w1 + w2) / (w1/d[i-1] + w2/d[i])
		}
	}
	// Endpoint tangents with standard PCHIP monotonicity clamping
	m0 := ((2.0*h[0]+h[1])*d[0] - h[0]*d[1]) / (h[0] + h[1])
	if m0*d[0] <= 0 {
		m0 = 0
	} else if d[0]*d[1] <= 0 && math.Abs(m0) > 3.0*math.Abs(d[0]) {
		m0 = 3.0 * d[0]
	}
	m[0] = m0

	mn := ((2.0*h[n-2]+h[n-3])*d[n-2] - h[n-2]*d[n-3]) / (h[n-2] + h[n-3])
	if mn*d[n-2] <= 0 {
		mn = 0
	} else if d[n-2]*d[n-3] <= 0 && math.Abs(mn) > 3.0*math.Abs(d[n-2]) {
		mn = 3.0 * d[n-2]
	}
	m[n-1] = mn
	return m
}

func hermiteEval(y0, y1, m0, m1, h, u float64) float64 {
	u2 := u * u
	u3 := u2 * u
	h00 := 2*u3 - 3*u2 + 1
	h10 := u3 - 2*u2 + u
	h01 := -2*u3 + 3*u2
	h11 := u3 - u2
	return h00*y0 + h10*h*m0 + h01*y1 + h11*h*m1
}
