package gear

import (
	"math"

	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	gearStrutCircSegs = 16
	gearTorusMajorSeg = 24
	gearTorusMinorSeg = 14
	gearHubCircSegs   = 18
	gearPantAxialSegs = 12
	gearPantCircSegs  = 18
)

type sinCosPair struct{ s, c float64 }

var (
	scTable12 = makeSinCosTable(12)
	scTable14 = makeSinCosTable(14)
	scTable16 = makeSinCosTable(16)
	scTable18 = makeSinCosTable(18)
	scTable24 = makeSinCosTable(24)
)

func makeSinCosTable(n int) []sinCosPair {
	tbl := make([]sinCosPair, n)
	dTh := 2.0 * math.Pi / float64(n)
	for j := 0; j < n; j++ {
		s, c := math.Sincos(dTh * float64(j))
		tbl[j] = sinCosPair{s: s, c: c}
	}
	return tbl
}

func sinCosFor(n int) []sinCosPair {
	switch n {
	case 12:
		return scTable12
	case 14:
		return scTable14
	case 16:
		return scTable16
	case 18:
		return scTable18
	case 24:
		return scTable24
	default:
		return makeSinCosTable(n)
	}
}

func estimateAssemblyCounts(a AssemblyConfig, p AssemblyPose, includeBay bool) (verts, faces int) {
	if a.Skid != nil {
		// 2 cross tubes (14 circ) + 1 swept tube (9 rings x 16 circ)
		verts += 2*(2*14+2) + (9*16 + 2)
		faces += 2*(4*14) + (2*16 + 2*8*16)
	} else {
		// outer strut + piston + optional link
		verts += 2*(2*gearStrutCircSegs+2) + (2*12 + 2)
		faces += 2*(4*gearStrutCircSegs) + 4*12
		nAxles := max(1, a.Wheel.Bogie.TandemAxles)
		nPerAxle := max(1, a.Wheel.Bogie.WheelsPerAxle)
		if nAxles > 1 {
			verts += 2*12 + 2
			faces += 4 * 12
		}
		if nPerAxle > 1 {
			verts += nAxles * (2*12 + 2)
			faces += nAxles * (4 * 12)
		}
		nWheels := len(p.WheelCentersCAD)
		verts += nWheels * (gearTorusMajorSeg*gearTorusMinorSeg + (2*gearHubCircSegs + 2))
		faces += nWheels * (2*gearTorusMajorSeg*gearTorusMinorSeg + 4*gearHubCircSegs)
		if a.Wheel.WheelPant != nil && a.Wheel.WheelPant.Enabled {
			verts += nWheels * ((gearPantAxialSegs-1)*gearPantCircSegs + 2)
			faces += nWheels * (2*gearPantCircSegs + 2*(gearPantAxialSegs-2)*gearPantCircSegs)
		}
	}
	if includeBay && a.Bay != nil && !a.Bay.Bounds.IsEmpty() {
		verts += 8
		faces += 12
	}
	return verts, faces
}

func newPreallocMesh(verts, faces int) *coremesh.PanelMesh {
	return &coremesh.PanelMesh{
		Vertices:    make([]math3d.Vec3, 0, verts),
		Faces:       make([][4]uint32, 0, faces),
		FaceIsTri:   make([]bool, 0, faces),
		Normals:     make([]math3d.Vec3, 0, faces),
		Areas:       make([]float64, 0, faces),
		ComponentID: make([]uint32, 0, faces),
		SurfaceID:   make([]uint32, 0, faces),
	}
}

// BuildGearMesh constructs a watertight 2-manifold 3D triangle PanelMesh for all
// struts, telescoping oleo pistons, bogie beams, tires, wheel hubs, streamlined
// wheel-pant fairings, skids, and optional wheel-bay envelopes at deployFrac in [0, 1].
func BuildGearMesh(cfg GearSystemConfig, deployFrac float64) (*coremesh.PanelMesh, error) {
	ks, err := EvaluateKinematics(cfg, deployFrac, 1.0, false)
	if err != nil {
		return nil, err
	}
	compID := cfg.ComponentID
	if compID == 0 {
		compID = 32
	}
	totalV, totalF := 0, 0
	for i, a := range cfg.Assemblies {
		v, f := estimateAssemblyCounts(a, ks.Poses[i], cfg.IncludeBayBoxesInMesh)
		totalV += v
		totalF += f
	}
	out := newPreallocMesh(totalV, totalF)
	for i, a := range cfg.Assemblies {
		appendSingleAssemblyMesh(out, compID, a, ks.Poses[i], cfg.IncludeBayBoxesInMesh)
	}
	return out, nil
}

func appendSingleAssemblyMesh(m *coremesh.PanelMesh, compID uint32, a AssemblyConfig, p AssemblyPose, includeBay bool) {
	if a.Skid != nil {
		buildSkidAssemblyTris(m, compID, a, p)
	} else {
		buildWheelAssemblyTris(m, compID, a, p)
	}
	if includeBay && a.Bay != nil && !a.Bay.Bounds.IsEmpty() {
		appendBoxTris(m, a.Bay.Bounds.Min, a.Bay.Bounds.Max, compID, SurfBayBox)
	}
}

func buildSingleAssemblyMesh(compID uint32, a AssemblyConfig, p AssemblyPose, includeBay bool) *coremesh.PanelMesh {
	v, f := estimateAssemblyCounts(a, p, includeBay)
	m := newPreallocMesh(v, f)
	appendSingleAssemblyMesh(m, compID, a, p, includeBay)
	return m
}

func buildWheelAssemblyTris(m *coremesh.PanelMesh, compID uint32, a AssemblyConfig, p AssemblyPose) {
	rOuter := 0.5 * a.StrutDiameterM
	rInner := 0.76 * rOuter

	// 1. Outer oleo cylinder (streamlined 2.2:1 elliptic fairing if StreamlinedStrut, else circular).
	rxOuter, ryOuter := rOuter, rOuter
	if a.StreamlinedStrut {
		rxOuter = 1.45 * rOuter
		ryOuter = 0.68 * rOuter
	}
	appendOrientedCylinderTris(m, p.HingeOriginCAD, p.CylinderEndCAD, p.WheelFwdAxis, rxOuter, ryOuter, gearStrutCircSegs, compID, SurfStrut)

	// 2. Telescoping inner piston from cylinder overlap down to StrutTipCAD.
	pistonStart := p.HingeOriginCAD.Lerp(p.CylinderEndCAD, 0.82)
	if pistonStart.Dist(p.StrutTipCAD) > 1e-4 {
		appendOrientedCylinderTris(m, pistonStart, p.StrutTipCAD, p.WheelFwdAxis, rInner, rInner, gearStrutCircSegs, compID, SurfPiston)
	}

	// 3. Caster trail link if TrailM != 0.
	if p.StrutTipCAD.Dist(p.AxleCenterCAD) > 1e-4 {
		rLink := 0.72 * rInner
		appendOrientedCylinderTris(m, p.StrutTipCAD, p.AxleCenterCAD, p.WheelAxleAxis, rLink, rLink, 12, compID, SurfPiston)
	}

	// 4. Bogie beam & cross-axles when multi-wheel / multi-axle.
	nPerAxle := max(1, a.Wheel.Bogie.WheelsPerAxle)
	nAxles := max(1, a.Wheel.Bogie.TandemAxles)
	rBeam := 0.5 * a.Wheel.Bogie.BeamDiameterM
	if rBeam <= 0 {
		rBeam = 0.80 * rInner
	}
	if nAxles > 1 && len(p.WheelCentersCAD) >= nPerAxle*nAxles {
		tandemSp := a.Wheel.Bogie.TandemSpacingM
		if tandemSp <= 0 {
			tandemSp = 1.18 * a.Wheel.TireDiameterM
		}
		halfT := 0.5 * float64(nAxles-1) * tandemSp
		b0 := p.AxleCenterCAD.Add(p.WheelFwdAxis.Scale(-halfT))
		b1 := p.AxleCenterCAD.Add(p.WheelFwdAxis.Scale(halfT))
		appendOrientedCylinderTris(m, b0, b1, p.WheelAxleAxis, rBeam, rBeam, 12, compID, SurfStrut)
	}
	if nPerAxle > 1 {
		trackSp := a.Wheel.Bogie.TrackSpacingM
		if trackSp <= 0 {
			trackSp = 1.35 * a.Wheel.TireWidthM
		}
		halfW := 0.5 * float64(nPerAxle-1) * trackSp
		for ia := 0; ia < nAxles; ia++ {
			tandemSp := a.Wheel.Bogie.TandemSpacingM
			if tandemSp <= 0 {
				tandemSp = 1.18 * a.Wheel.TireDiameterM
			}
			dx := (float64(ia) - 0.5*float64(nAxles-1)) * tandemSp
			ac := p.AxleCenterCAD.Add(p.WheelFwdAxis.Scale(dx))
			a0 := ac.Add(p.WheelAxleAxis.Scale(-halfW))
			a1 := ac.Add(p.WheelAxleAxis.Scale(halfW))
			appendOrientedCylinderTris(m, a0, a1, p.WheelFwdAxis, 0.7*rBeam, 0.7*rBeam, 12, compID, SurfPiston)
		}
	}

	// 5. Tires, metallic wheel hubs, and optional streamlined wheel pants.
	rOuterTire := 0.5 * a.Wheel.TireDiameterM
	rMinor := 0.5 * a.Wheel.TireWidthM
	rMajor := math.Max(rMinor*1.08, rOuterTire-rMinor)
	rRim := 0.5 * a.Wheel.RimDiameterM
	if rRim <= 0 {
		rRim = math.Max(0.01, 0.52*rOuterTire)
	}
	// Ensure hub cylinder fits cleanly inside torus outer envelope without degenerate dims.
	hubHalfW := 0.42 * a.Wheel.TireWidthM

	for _, wc := range p.WheelCentersCAD {
		appendTorusTris(m, wc, p.WheelAxleAxis, p.WheelFwdAxis, rMajor, rMinor, gearTorusMajorSeg, gearTorusMinorSeg, compID, SurfTire)
		h0 := wc.Add(p.WheelAxleAxis.Scale(-hubHalfW))
		h1 := wc.Add(p.WheelAxleAxis.Scale(hubHalfW))
		appendOrientedCylinderTris(m, h0, h1, p.WheelFwdAxis, rRim, rRim, gearHubCircSegs, compID, SurfHub)

		if a.Wheel.WheelPant != nil && a.Wheel.WheelPant.Enabled {
			appendWheelPantTris(m, wc, p.WheelFwdAxis, p.WheelAxleAxis, a.Wheel, *a.Wheel.WheelPant, compID, SurfFairing)
		}
	}
}

func buildSkidAssemblyTris(m *coremesh.PanelMesh, compID uint32, a AssemblyConfig, p AssemblyPose) {
	sk := a.Skid
	rCross := sk.CrossTubeRadiusM
	if rCross <= 0 {
		rCross = 0.5 * a.StrutDiameterM
	}
	rxC, ryC := rCross, rCross
	if a.StreamlinedStrut {
		rxC = 1.35 * rCross
		ryC = 0.72 * rCross
	}

	fwdFoot := p.SkidRunnerStart.Lerp(p.SkidRunnerEnd, 0.25)
	aftFoot := p.SkidRunnerStart.Lerp(p.SkidRunnerEnd, 0.75)
	appendOrientedCylinderTris(m, p.SkidFwdAttach, fwdFoot, p.WheelFwdAxis, rxC, ryC, 14, compID, SurfStrut)
	appendOrientedCylinderTris(m, p.SkidAftAttach, aftFoot, p.WheelFwdAxis, rxC, ryC, 14, compID, SurfStrut)

	// Curved ski-tip + straight runner centerline swept as a single watertight closed tube.
	upVec := p.WheelAxleAxis.Cross(p.WheelFwdAxis).Normalized()
	if upVec.Z < 0 {
		upVec = upVec.Neg()
	}
	const tipSegs = 6
	pts := make([]math3d.Vec3, 0, tipSegs+3)
	for i := 0; i <= tipSegs; i++ {
		u := float64(i) / float64(tipSegs) // 0 = tip, 1 = runner start
		oneMinus := 1.0 - u
		pt := p.SkidRunnerStart.
			Add(p.WheelFwdAxis.Scale(-sk.TipTurnUpLengthM * oneMinus)).
			Add(upVec.Scale(sk.TipTurnUpHeightM * oneMinus * oneMinus))
		pts = append(pts, pt)
	}
	pts = append(pts, p.SkidRunnerStart.Lerp(p.SkidRunnerEnd, 0.5), p.SkidRunnerEnd)
	appendSweptTubeTris(m, pts, sk.RunnerRadiusM, 16, compID, SurfSkid)
}

func appendWheelPantTris(
	m *coremesh.PanelMesh,
	wheelCenter, fwdAxis, axleAxis math3d.Vec3,
	w WheelSpec,
	wp WheelPantSpec,
	compID, surfID uint32,
) {
	length := wp.LengthM
	if length <= 0 {
		length = 2.40 * w.TireDiameterM
	}
	width := wp.WidthM
	if width <= 0 {
		width = 1.38 * w.TireWidthM
	}
	height := wp.HeightM
	if height <= 0 {
		height = 1.08 * w.TireDiameterM
	}
	upAxis := fwdAxis.Cross(axleAxis).Normalized()
	if upAxis.NormSq() == 0 {
		upAxis = math3d.Vec3{X: 0, Y: 0, Z: 1}
	}
	// Shift fairing slightly up so bottom of tire protrudes for runway contact, and aft for teardrop tail.
	center := wheelCenter.Add(fwdAxis.Scale(0.10 * length)).Add(upAxis.Scale(0.08 * w.TireDiameterM))

	xStart := -0.44 * length
	startPole := center.Add(fwdAxis.Scale(xStart))
	endPole := center.Add(fwdAxis.Scale(xStart + length))
	uBasis := axleAxis.Normalized()
	vBasis := fwdAxis.Cross(uBasis).Normalized() // uBasis x vBasis = +fwdAxis

	sc := sinCosFor(gearPantCircSegs)
	nRings := gearPantAxialSegs - 1
	ringBase0 := uint32(len(m.Vertices))
	for i := 1; i < gearPantAxialSegs; i++ {
		u := float64(i) / float64(gearPantAxialSegs)
		// NACA-like teardrop thickness envelope: max thickness around u = 0.35, tapered tail.
		shape := 2.22 * math.Sqrt(u) * (1.0 - u) * (1.0 - 0.25*u)
		if shape < 0.04 {
			shape = 0.04
		}
		hw := 0.5 * width * shape
		hh := 0.5 * height * shape
		c := center.Add(fwdAxis.Scale(xStart + u*length))
		for j := 0; j < gearPantCircSegs; j++ {
			m.Vertices = append(m.Vertices, c.Add(uBasis.Scale(hw*sc[j].c)).Add(vBasis.Scale(hh*sc[j].s)))
		}
	}
	appendCappedRingsFromVertices(m, startPole, ringBase0, nRings, gearPantCircSegs, endPole, compID, surfID)
}

func appendOrientedCylinderTris(
	m *coremesh.PanelMesh,
	p0, p1, refFwd math3d.Vec3,
	rx, ry float64,
	nCirc int,
	compID, surfID uint32,
) {
	t := p1.Sub(p0)
	length := t.Norm()
	if length < 1e-7 {
		return
	}
	t = t.Scale(1.0 / length)

	u := refFwd.Sub(t.Scale(refFwd.Dot(t)))
	if u.NormSq() < 1e-8 {
		alt := math3d.Vec3{X: 1, Y: 0, Z: 0}
		if math.Abs(t.Dot(alt)) > 0.9 {
			alt = math3d.Vec3{X: 0, Y: 1, Z: 0}
		}
		u = alt.Sub(t.Scale(alt.Dot(t)))
	}
	u = u.Normalized()
	// Ensure u x v = +t! Since t x u is perpendicular to t and u: u x (t x u) = t*(u.u) - u*(u.t) = +t!
	v := t.Cross(u).Normalized()

	sc := sinCosFor(nCirc)
	ringBase0 := uint32(len(m.Vertices))
	for j := 0; j < nCirc; j++ {
		off := u.Scale(rx * sc[j].c).Add(v.Scale(ry * sc[j].s))
		m.Vertices = append(m.Vertices, p0.Add(off))
	}
	for j := 0; j < nCirc; j++ {
		off := u.Scale(rx * sc[j].c).Add(v.Scale(ry * sc[j].s))
		m.Vertices = append(m.Vertices, p1.Add(off))
	}
	appendCappedRingsFromVertices(m, p0, ringBase0, 2, nCirc, p1, compID, surfID)
}

func appendSweptTubeTris(m *coremesh.PanelMesh, centerline []math3d.Vec3, radius float64, nCirc int, compID, surfID uint32) {
	n := len(centerline)
	if n < 2 {
		return
	}
	tangents := make([]math3d.Vec3, n)
	for i := 0; i < n; i++ {
		switch {
		case i == 0:
			tangents[i] = centerline[1].Sub(centerline[0]).Normalized()
		case i == n-1:
			tangents[i] = centerline[n-1].Sub(centerline[n-2]).Normalized()
		default:
			d := centerline[i+1].Sub(centerline[i-1])
			if d.NormSq() < 1e-12 {
				d = centerline[i].Sub(centerline[i-1])
			}
			tangents[i] = d.Normalized()
		}
		if tangents[i].NormSq() < 1e-12 {
			tangents[i] = math3d.Vec3{X: 1, Y: 0, Z: 0}
		}
	}
	ref := math3d.Vec3{X: 0, Y: 0, Z: 1}
	if math.Abs(tangents[0].Dot(ref)) > 0.9 {
		ref = math3d.Vec3{X: 0, Y: 1, Z: 0}
	}
	u := ref.Sub(tangents[0].Scale(ref.Dot(tangents[0]))).Normalized()
	v := tangents[0].Cross(u).Normalized() // u x v = +tangents[0]

	sc := sinCosFor(nCirc)
	ringBase0 := uint32(len(m.Vertices))
	for i := 0; i < n; i++ {
		if i > 0 {
			uProj := u.Sub(tangents[i].Scale(u.Dot(tangents[i])))
			if uProj.NormSq() > 1e-12 {
				u = uProj.Normalized()
			}
			v = tangents[i].Cross(u).Normalized()
		}
		for j := 0; j < nCirc; j++ {
			m.Vertices = append(m.Vertices, centerline[i].Add(u.Scale(radius*sc[j].c)).Add(v.Scale(radius*sc[j].s)))
		}
	}
	appendCappedRingsFromVertices(m, centerline[0], ringBase0, n, nCirc, centerline[n-1], compID, surfID)
}

// appendCappedRingsFromVertices appends a watertight genus-0 closed triangle shell
// across nRings contiguous rings of nCirc vertices already appended starting at ringBase0.
func appendCappedRingsFromVertices(m *coremesh.PanelMesh, startPole math3d.Vec3, ringBase0 uint32, nRings, nCirc int, endPole math3d.Vec3, compID, surfID uint32) {
	if nRings == 0 || nCirc < 3 {
		return
	}
	vStart := uint32(len(m.Vertices))
	m.Vertices = append(m.Vertices, startPole)
	vEnd := uint32(len(m.Vertices))
	m.Vertices = append(m.Vertices, endPole)

	stride := uint32(nCirc)
	// Start cap (-tangent outward normal).
	bFirst := ringBase0
	for j := 0; j < nCirc; j++ {
		jn := (j + 1) % nCirc
		addTri(m, vStart, bFirst+uint32(jn), bFirst+uint32(j), compID, surfID)
	}
	// Side quads decomposed into 2 outward CCW triangles.
	for r := 0; r < nRings-1; r++ {
		b0 := ringBase0 + uint32(r)*stride
		b1 := b0 + stride
		for j := 0; j < nCirc; j++ {
			jn := (j + 1) % nCirc
			v00 := b0 + uint32(j)
			v01 := b0 + uint32(jn)
			v11 := b1 + uint32(jn)
			v10 := b1 + uint32(j)
			addTri(m, v00, v01, v11, compID, surfID)
			addTri(m, v00, v11, v10, compID, surfID)
		}
	}
	// End cap (+tangent outward normal).
	bLast := ringBase0 + uint32(nRings-1)*stride
	for j := 0; j < nCirc; j++ {
		jn := (j + 1) % nCirc
		addTri(m, vEnd, bLast+uint32(j), bLast+uint32(jn), compID, surfID)
	}
}

// appendTorusTris appends a closed genus-1 watertight triangle torus around spinAxis.
func appendTorusTris(
	m *coremesh.PanelMesh,
	center, spinAxis, refInPlane math3d.Vec3,
	rMajor, rMinor float64,
	nMaj, nMin int,
	compID, surfID uint32,
) {
	w := spinAxis.Normalized()
	if w.NormSq() == 0 {
		w = math3d.Vec3{X: 0, Y: 1, Z: 0}
	}
	e2 := refInPlane.Sub(w.Scale(refInPlane.Dot(w)))
	if e2.NormSq() < 1e-8 {
		alt := math3d.Vec3{X: 1, Y: 0, Z: 0}
		if math.Abs(w.Dot(alt)) > 0.9 {
			alt = math3d.Vec3{X: 0, Y: 0, Z: 1}
		}
		e2 = alt.Sub(w.Scale(w.Dot(alt)))
	}
	e2 = e2.Normalized()
	// e2 x w = +e1 ensures at phi=0: rHat = e2, tHat = e1, and (+w) x (+tHat) = w x (e2 x w) = +e2 = +rHat (outward!).
	e1 := e2.Cross(w).Normalized()

	base := uint32(len(m.Vertices))
	scMaj := sinCosFor(nMaj)
	scMin := sinCosFor(nMin)

	for i := 0; i < nMaj; i++ {
		rHat := e2.Scale(scMaj[i].c).Add(e1.Scale(scMaj[i].s))
		for j := 0; j < nMin; j++ {
			pt := center.Add(rHat.Scale(rMajor + rMinor*scMin[j].c)).Add(w.Scale(rMinor * scMin[j].s))
			m.Vertices = append(m.Vertices, pt)
		}
	}

	uMin := uint32(nMin)
	for i := 0; i < nMaj; i++ {
		in := (i + 1) % nMaj
		row0 := base + uint32(i)*uMin
		row1 := base + uint32(in)*uMin
		for j := 0; j < nMin; j++ {
			jn := (j + 1) % nMin
			v00 := row0 + uint32(j)
			v01 := row0 + uint32(jn)
			v11 := row1 + uint32(jn)
			v10 := row1 + uint32(j)
			addTri(m, v00, v01, v11, compID, surfID)
			addTri(m, v00, v11, v10, compID, surfID)
		}
	}
}

func appendBoxTris(m *coremesh.PanelMesh, minPt, maxPt math3d.Vec3, compID, surfID uint32) {
	x0, y0, z0 := minPt.X, minPt.Y, minPt.Z
	x1, y1, z1 := maxPt.X, maxPt.Y, maxPt.Z
	if x1 < x0 {
		x0, x1 = x1, x0
	}
	if y1 < y0 {
		y0, y1 = y1, y0
	}
	if z1 < z0 {
		z0, z1 = z1, z0
	}
	base := uint32(len(m.Vertices))
	m.Vertices = append(m.Vertices,
		math3d.Vec3{X: x0, Y: y0, Z: z0}, // 0
		math3d.Vec3{X: x1, Y: y0, Z: z0}, // 1
		math3d.Vec3{X: x1, Y: y1, Z: z0}, // 2
		math3d.Vec3{X: x0, Y: y1, Z: z0}, // 3
		math3d.Vec3{X: x0, Y: y0, Z: z1}, // 4
		math3d.Vec3{X: x1, Y: y0, Z: z1}, // 5
		math3d.Vec3{X: x1, Y: y1, Z: z1}, // 6
		math3d.Vec3{X: x0, Y: y1, Z: z1}, // 7
	)
	quad := func(a, b, c, d uint32) {
		addTri(m, base+a, base+b, base+c, compID, surfID)
		addTri(m, base+a, base+c, base+d, compID, surfID)
	}
	quad(0, 3, 2, 1) // -Z
	quad(4, 5, 6, 7) // +Z
	quad(0, 1, 5, 4) // -Y
	quad(2, 3, 7, 6) // +Y
	quad(0, 4, 7, 3) // -X
	quad(1, 2, 6, 5) // +X
}

func addTri(m *coremesh.PanelMesh, v0, v1, v2, compID, surfID uint32) {
	p0, p1, p2 := m.Vertices[v0], m.Vertices[v1], m.Vertices[v2]
	c := p1.Sub(p0).Cross(p2.Sub(p0))
	norm := c.Norm()
	var n math3d.Vec3
	if norm > 0 {
		inv := 1.0 / norm
		n = math3d.Vec3{X: c.X * inv, Y: c.Y * inv, Z: c.Z * inv}
	}
	m.Faces = append(m.Faces, [4]uint32{v0, v1, v2, v2})
	m.FaceIsTri = append(m.FaceIsTri, true)
	m.Normals = append(m.Normals, n)
	m.Areas = append(m.Areas, 0.5*norm)
	m.ComponentID = append(m.ComponentID, compID)
	m.SurfaceID = append(m.SurfaceID, surfID)
}

func appendMesh(dst, src *coremesh.PanelMesh) {
	if src == nil || len(src.Vertices) == 0 {
		return
	}
	off := uint32(len(dst.Vertices))
	dst.Vertices = append(dst.Vertices, src.Vertices...)
	for i, f := range src.Faces {
		dst.Faces = append(dst.Faces, [4]uint32{f[0] + off, f[1] + off, f[2] + off, f[3] + off})
		isTri := true
		if i < len(src.FaceIsTri) {
			isTri = src.FaceIsTri[i]
		}
		dst.FaceIsTri = append(dst.FaceIsTri, isTri)
	}
	dst.Normals = append(dst.Normals, src.Normals...)
	dst.Areas = append(dst.Areas, src.Areas...)
	dst.ComponentID = append(dst.ComponentID, src.ComponentID...)
	dst.SurfaceID = append(dst.SurfaceID, src.SurfaceID...)
}
