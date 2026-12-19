package intake

import (
	"math"

	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	intakeCircSegs  = 28
	intakeAxialSegs = 18
)

var (
	unitCircle28 [28][2]float64 // [][0]=sin, [1]=cos
	unitCircle64 [64][2]float64
	unitCircle96 [96][2]float64
)

func init() {
	for j := range unitCircle28 {
		s, c := math.Sincos((2.0 * math.Pi / 28.0) * float64(j))
		unitCircle28[j] = [2]float64{s, c}
	}
	for j := range unitCircle64 {
		s, c := math.Sincos((2.0 * math.Pi / 64.0) * float64(j))
		unitCircle64[j] = [2]float64{s, c}
	}
	for j := range unitCircle96 {
		s, c := math.Sincos((2.0 * math.Pi / 96.0) * float64(j))
		unitCircle96[j] = [2]float64{s, c}
	}
}

func unitCircleTable(n int) [][2]float64 {
	switch n {
	case 28:
		return unitCircle28[:]
	case 64:
		return unitCircle64[:]
	case 96:
		return unitCircle96[:]
	default:
		return nil
	}
}

// EvaluateIntake constructs the 3D internal flowpath and external cowl/ramp lofts
// and computes capture/throat/exit areas, hydraulic diameter, aspect ratio, and wetted areas.
func EvaluateIntake(spec IntakeSpec) (*EvaluatedIntake, error) {
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	compID := spec.ComponentID
	if compID == 0 {
		compID = 40
	}

	wCap := spec.CaptureWidthM
	hCap := spec.CaptureHeightM
	if hCap <= 0 {
		hCap = wCap
	}
	rampDeg := spec.RampAngleDeg
	if spec.Kind == NACAFlushIntake && rampDeg <= 0 {
		rampDeg = 7.0
	}
	length := spec.LengthM
	if length <= 0 && spec.Kind == NACAFlushIntake {
		// NACA TN-3013 submerged ramp length L = Depth / tan(rampAngle) + throat diffuser section.
		rampLen := hCap / math.Tan(rampDeg*math.Pi/180.0)
		length = 1.45 * rampLen
	}
	wall := spec.OuterWallThicknessM
	if wall <= 0 {
		wall = math.Max(0.012, 0.06*math.Min(wCap, hCap))
	}
	lipR := spec.LipRadiusM
	if lipR <= 0 {
		lipR = 0.5 * wall
	}
	throatRatio := spec.ThroatAreaRatio
	if throatRatio <= 0 {
		if spec.Kind == NACAFlushIntake {
			throatRatio = 1.0
		} else {
			throatRatio = 0.92
		}
	}

	var topExp0, botExp0, baseExp0 float64
	switch spec.Kind {
	case PitotIntake:
		baseExp0, topExp0, botExp0 = 2.0, 2.0, 2.0
	case NACAFlushIntake:
		// Rectangular/rounded-corner flush ramp throat (exponent ~ 4.5).
		baseExp0, topExp0, botExp0 = 4.5, 5.0, 4.2
	case ChinIntake:
		// Flattened upper fuselage-underside splitter + semi-elliptic lower scoop.
		baseExp0, topExp0, botExp0 = 2.4, 5.2, 2.0
	case SideMountedIntake:
		// D-shaped cheek inlet approximated via high superellipse squircle transitioning to circular duct.
		baseExp0, topExp0, botExp0 = 3.4, 3.4, 3.4
	}

	// Sample exact initial capture ring to compute true polygon capture area & perimeter.
	var capRingBuf [64]math3d.Vec3
	capRing := sampleDBlendSuperellipseRingInto(capRingBuf[:], spec.OriginCAD, 0.5*wCap, 0.5*hCap, baseExp0, topExp0, botExp0, spec.Kind == SideMountedIntake, 1.0)
	capArea, capPerim := ringAreaAndPerimeterYZ(capRing)
	hydDiam := 4.0 * capArea / math.Max(capPerim, 1e-6)

	dExit := spec.ExitDiameterM
	if dExit <= 0 {
		// Mild subsonic diffuser (~1.12 area ratio) to circular exit.
		dExit = 2.0 * math.Sqrt((1.12*capArea)/math.Pi)
	}
	rExit := 0.5 * dExit
	exitArea := math.Pi * rExit * rExit
	throatArea := capArea * throatRatio

	innerSlab := make([]math3d.Vec3, intakeAxialSegs*intakeCircSegs)
	outerSlab := make([]math3d.Vec3, intakeAxialSegs*intakeCircSegs)
	innerRings := make([][]math3d.Vec3, intakeAxialSegs)
	outerRings := make([][]math3d.Vec3, intakeAxialSegs)
	tScale := math.Sqrt(throatRatio)

	curvExp := spec.RampCurvatureExp
	if curvExp <= 0 {
		curvExp = 1.0
	}

	baseOrigin := spec.OriginCAD
	if spec.Kind == SideMountedIntake && spec.Side == SidePort && baseOrigin.Y > 0 {
		baseOrigin.Y = -baseOrigin.Y
	}
	if spec.Kind == SideMountedIntake && spec.SplitterOffsetM > 0 {
		if baseOrigin.Y >= 0 {
			baseOrigin.Y += spec.SplitterOffsetM
		} else {
			baseOrigin.Y -= spec.SplitterOffsetM
		}
	}

	for i := 0; i < intakeAxialSegs; i++ {
		u := float64(i) / float64(intakeAxialSegs-1)
		x := baseOrigin.X + u*length
		cy := baseOrigin.Y
		cz := baseOrigin.Z

		var hw, hh float64
		blend := smoothStep3(u)

		if spec.Kind == NACAFlushIntake {
			// NACA TN-3013 divergent curved ramp: narrow forward entry expanding along S-curve into submerged throat at u=0.68,
			// then transitioning into circular internal duct at u=1.0.
			if u <= 0.68 {
				ur := u / 0.68
				// NACA curved divergent wall width fraction: 0.25 at ramp start -> 1.0 at throat lip.
				wFrac := 0.25 + 0.75*math.Pow(0.5*(1.0-math.Cos(math.Pi*ur)), 0.75*curvExp)
				dFrac := 0.18 + 0.82*ur
				hw = 0.5 * wCap * wFrac
				hh = 0.5 * hCap * dFrac
				cz = baseOrigin.Z - 0.5*hCap*ur
			} else {
				ud := smoothStep3((u - 0.68) / 0.32)
				hw = (1.0-ud)*(0.5*wCap) + ud*rExit
				hh = (1.0-ud)*(0.5*hCap) + ud*rExit
				cz = baseOrigin.Z - 0.5*hCap - ud*0.35*rExit
			}
		} else {
			// Highlight (u=0) contracts slightly to aerodynamic throat (u=0.22), then diffuses smoothly to circular rExit (u=1).
			var scale float64
			if u <= 0.22 {
				ut := u / 0.22
				scale = 1.0 - (1.0-tScale)*math.Sin(0.5*math.Pi*ut)
				hw = 0.5 * wCap * scale
				hh = 0.5 * hCap * scale
			} else {
				ud := smoothStep3((u - 0.22) / 0.78)
				hw = (1.0-ud)*(0.5*wCap*tScale) + ud*rExit
				hh = (1.0-ud)*(0.5*hCap*tScale) + ud*rExit
			}
		}

		bExp := (1.0-blend)*baseExp0 + blend*2.0
		tExp := (1.0-blend)*topExp0 + blend*2.0
		lExp := (1.0-blend)*botExp0 + blend*2.0
		isD := spec.Kind == SideMountedIntake && u < 0.85

		center := math3d.Vec3{X: x, Y: cy, Z: cz}
		off := i * intakeCircSegs
		innerRings[i] = sampleDBlendSuperellipseRingInto(innerSlab[off:off+intakeCircSegs:off+intakeCircSegs], center, hw, hh, bExp, tExp, lExp, isD, 1.0-blend)

		// External cowl thickness tapers gently toward aft nacelle splice with slight middle crown.
		crown := 1.0 + 0.18*math.Sin(math.Pi*u)
		wThick := wall * crown
		outerRings[i] = sampleDBlendSuperellipseRingInto(outerSlab[off:off+intakeCircSegs:off+intakeCircSegs], center, hw+wThick, hh+wThick, math.Max(2.0, 0.9*bExp), math.Max(2.0, 0.9*tExp), math.Max(2.0, 0.9*lExp), isD, 1.0-blend)
	}

	shellSingle := buildAnnularShellTris(innerRings, outerRings, lipR, compID, SurfIntakeShell)
	flowSingle := buildCappedLoftTris(innerRings, compID, SurfIntakeFlow)

	intWet := computeSideWallArea(innerRings)
	extWet := computeSideWallArea(outerRings)
	inletCount := 1

	shellOut := shellSingle
	flowOut := flowSingle
	if spec.Kind == SideMountedIntake && spec.Side == SideBilateral && math.Abs(baseOrigin.Y) > 0.5*(wCap+2*wall) {
		inletCount = 2
		mirrorShell := coremesh.MirrorMeshY(shellSingle)
		mirrorFlow := coremesh.MirrorMeshY(flowSingle)
		shellOut = combineMeshes(shellSingle, mirrorShell)
		flowOut = combineMeshes(flowSingle, mirrorFlow)
		intWet *= 2.0
		extWet *= 2.0
	}

	return &EvaluatedIntake{
		Spec:                 spec,
		InletCount:           inletCount,
		CaptureAreaM2:        capArea * float64(inletCount),
		ThroatAreaM2:         throatArea * float64(inletCount),
		ExitAreaM2:           exitArea * float64(inletCount),
		HydraulicDiameterM:   hydDiam,
		AspectRatio:          wCap / math.Max(hCap, 1e-6),
		RampAngleDeg:         rampDeg,
		LipBluntnessRatio:    lipR / math.Max(hydDiam, 1e-6),
		InternalWettedAreaM2: intWet,
		ExternalWettedAreaM2: extWet,
		ShellMesh:            shellOut,
		InternalFlowMesh:     flowOut,
		InnerRings:           innerRings,
		OuterRings:           outerRings,
	}, nil
}

func smoothStep3(u float64) float64 {
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	return u * u * (3.0 - 2.0*u)
}

func signedPow(v, p float64) float64 {
	if v == 0 {
		return 0
	}
	if p == 1.0 {
		return v
	}
	m := math.Pow(math.Abs(v), p)
	if v < 0 {
		return -m
	}
	return m
}

func sampleAlignedSuperellipseRing(center math3d.Vec3, hw, hh, baseExp, topExp, botExp float64, flatInboardD bool, nCirc int) []math3d.Vec3 {
	return sampleDBlendSuperellipseRing(center, hw, hh, baseExp, topExp, botExp, flatInboardD, 1.0, nCirc)
}

// sampleDBlendSuperellipseRing samples nCirc points around (center.Y, center.Z) in right-handed
// (+Y, +Z, +X) orientation: u = +Y, v = +Z so u x v = +X (+axial tangent!).
func sampleDBlendSuperellipseRing(center math3d.Vec3, hw, hh, baseExp, topExp, botExp float64, flatInboardD bool, dWeight float64, nCirc int) []math3d.Vec3 {
	return sampleDBlendSuperellipseRingInto(make([]math3d.Vec3, nCirc), center, hw, hh, baseExp, topExp, botExp, flatInboardD, dWeight)
}

func sampleDBlendSuperellipseRingInto(ring []math3d.Vec3, center math3d.Vec3, hw, hh, baseExp, topExp, botExp float64, flatInboardD bool, dWeight float64) []math3d.Vec3 {
	nCirc := len(ring)
	tbl := unitCircleTable(nCirc)
	dTh := 2.0 * math.Pi / float64(nCirc)
	isStarboard := center.Y >= 0
	topE := baseExp
	if topExp > 0 {
		topE = topExp
	}
	if topE <= 0 {
		topE = 2.0
	}
	botE := baseExp
	if botExp > 0 {
		botE = botExp
	}
	if botE <= 0 {
		botE = 2.0
	}
	pTop := 2.0 / topE
	pBot := 2.0 / botE
	applyFlat := flatInboardD && dWeight > 0
	const flatExp = 2.0 / 6.5

	if !applyFlat && pTop == 1.0 && pBot == 1.0 && tbl != nil {
		for j := 0; j < nCirc; j++ {
			st, ct := tbl[j][0], tbl[j][1]
			ring[j] = math3d.Vec3{X: center.X, Y: center.Y + hw*ct, Z: center.Z + hh*st}
		}
		return ring
	}

	for j := 0; j < nCirc; j++ {
		var st, ct float64
		if tbl != nil {
			st, ct = tbl[j][0], tbl[j][1]
		} else {
			st, ct = math.Sincos(dTh * float64(j))
		}
		p := pBot
		if st >= 0 {
			p = pTop
		}
		var dy, dz float64
		if p == 1.0 {
			dy = hw * ct
			dz = hh * st
		} else {
			dy = hw * signedPow(ct, p)
			dz = hh * signedPow(st, p)
		}

		// D-section cheek splitter flattening on the inboard face toward fuselage skin.
		if applyFlat {
			if isStarboard && dy < 0 {
				dyFlat := -0.62 * hw * math.Pow(math.Abs(ct), flatExp)
				dy = (1.0-dWeight)*dy + dWeight*dyFlat
			} else if !isStarboard && dy > 0 {
				dyFlat := 0.62 * hw * math.Pow(math.Abs(ct), flatExp)
				dy = (1.0-dWeight)*dy + dWeight*dyFlat
			}
		}
		ring[j] = math3d.Vec3{X: center.X, Y: center.Y + dy, Z: center.Z + dz}
	}
	return ring
}

func ringAreaAndPerimeterYZ(ring []math3d.Vec3) (area, perim float64) {
	n := len(ring)
	if n < 3 {
		return 0, 0
	}
	var sum2 float64
	for i := 0; i < n; i++ {
		p0 := ring[i]
		p1 := ring[(i+1)%n]
		sum2 += p0.Y*p1.Z - p1.Y*p0.Z
		perim += math.Hypot(p1.Y-p0.Y, p1.Z-p0.Z)
	}
	return 0.5 * math.Abs(sum2), perim
}

func ringCentroid3D(ring []math3d.Vec3) math3d.Vec3 {
	if len(ring) == 0 {
		return math3d.Vec3{}
	}
	var s math3d.Vec3
	for _, p := range ring {
		s = s.Add(p)
	}
	return s.Scale(1.0 / float64(len(ring)))
}

func ringTangent(rings [][]math3d.Vec3, idx int) math3d.Vec3 {
	n := len(rings)
	if n < 2 {
		return math3d.Vec3{X: 1, Y: 0, Z: 0}
	}
	if idx == 0 {
		t := ringCentroid3D(rings[1]).Sub(ringCentroid3D(rings[0])).Normalized()
		if t.NormSq() > 0 {
			return t
		}
	}
	if idx == n-1 {
		t := ringCentroid3D(rings[n-1]).Sub(ringCentroid3D(rings[n-2])).Normalized()
		if t.NormSq() > 0 {
			return t
		}
	}
	t := ringCentroid3D(rings[min(n-1, idx+1)]).Sub(ringCentroid3D(rings[max(0, idx-1)])).Normalized()
	if t.NormSq() > 0 {
		return t
	}
	return math3d.Vec3{X: 1, Y: 0, Z: 0}
}

func allocPanelMesh(nVerts, nTris int) *coremesh.PanelMesh {
	return &coremesh.PanelMesh{
		Vertices:    make([]math3d.Vec3, 0, nVerts),
		Faces:       make([][4]uint32, 0, nTris),
		FaceIsTri:   make([]bool, 0, nTris),
		Normals:     make([]math3d.Vec3, 0, nTris),
		Areas:       make([]float64, 0, nTris),
		ComponentID: make([]uint32, 0, nTris),
		SurfaceID:   make([]uint32, 0, nTris),
	}
}

// buildAnnularShellTris stitches outerRings[0..M-1] and innerRings[0..M-1] across
// rounded forward highlight lip and aft rim rings into a single watertight genus-1
// 2-manifold triangle mesh (IsWatertight() == true, EnclosedVolume > 0).
func buildAnnularShellTris(innerRings, outerRings [][]math3d.Vec3, lipProtrudeM float64, compID, surfID uint32) *coremesh.PanelMesh {
	mCount := len(outerRings)
	if mCount < 2 || len(innerRings) != mCount || len(outerRings[0]) < 3 {
		return &coremesh.PanelMesh{}
	}
	nCirc := len(outerRings[0])
	tFwd := ringTangent(outerRings, 0)
	tAft := ringTangent(outerRings, mCount-1)

	protrudeFwd := math.Max(0.002, 0.45*lipProtrudeM)
	protrudeAft := 0.0015
	fwdOff := tFwd.Scale(-protrudeFwd)
	aftOff := tAft.Scale(protrudeAft)

	kTotal := 2*mCount + 2
	nVerts := kTotal * nCirc
	nTris := kTotal * nCirc * 2
	pm := allocPanelMesh(nVerts, nTris)

	for i := 0; i < mCount; i++ {
		pm.Vertices = append(pm.Vertices, outerRings[i]...)
	}
	outLast, inLast := outerRings[mCount-1], innerRings[mCount-1]
	for j := 0; j < nCirc; j++ {
		pm.Vertices = append(pm.Vertices, outLast[j].Lerp(inLast[j], 0.5).Add(aftOff))
	}
	for i := mCount - 1; i >= 0; i-- {
		pm.Vertices = append(pm.Vertices, innerRings[i]...)
	}
	inFirst, outFirst := innerRings[0], outerRings[0]
	for j := 0; j < nCirc; j++ {
		pm.Vertices = append(pm.Vertices, inFirst[j].Lerp(outFirst[j], 0.5).Add(fwdOff))
	}

	for k := 0; k < kTotal; k++ {
		kn := k + 1
		if kn == kTotal {
			kn = 0
		}
		b0 := uint32(k * nCirc)
		b1 := uint32(kn * nCirc)
		for j := 0; j < nCirc; j++ {
			jn := j + 1
			if jn == nCirc {
				jn = 0
			}
			v00 := b0 + uint32(j)
			v01 := b0 + uint32(jn)
			v11 := b1 + uint32(jn)
			v10 := b1 + uint32(j)
			addPanelTri(pm, v00, v01, v11, compID, surfID)
			addPanelTri(pm, v00, v11, v10, compID, surfID)
		}
	}
	ensurePositiveVolume(pm)
	return pm
}

// buildCappedLoftTris constructs a closed genus-0 triangle mesh across rings[0..M-1].
func buildCappedLoftTris(rings [][]math3d.Vec3, compID, surfID uint32) *coremesh.PanelMesh {
	nRings := len(rings)
	if nRings < 2 || len(rings[0]) < 3 {
		return &coremesh.PanelMesh{}
	}
	nCirc := len(rings[0])
	nVerts := nRings*nCirc + 2
	nTris := (nRings-1)*nCirc*2 + 2*nCirc
	pm := allocPanelMesh(nVerts, nTris)
	for _, r := range rings {
		pm.Vertices = append(pm.Vertices, r...)
	}
	vStart := uint32(len(pm.Vertices))
	pm.Vertices = append(pm.Vertices, ringCentroid3D(rings[0]))
	vEnd := uint32(len(pm.Vertices))
	pm.Vertices = append(pm.Vertices, ringCentroid3D(rings[nRings-1]))

	for j := 0; j < nCirc; j++ {
		jn := j + 1
		if jn == nCirc {
			jn = 0
		}
		addPanelTri(pm, vStart, uint32(jn), uint32(j), compID, surfID)
	}
	for r := 0; r < nRings-1; r++ {
		b0 := uint32(r * nCirc)
		b1 := uint32((r + 1) * nCirc)
		for j := 0; j < nCirc; j++ {
			jn := j + 1
			if jn == nCirc {
				jn = 0
			}
			v00 := b0 + uint32(j)
			v01 := b0 + uint32(jn)
			v11 := b1 + uint32(jn)
			v10 := b1 + uint32(j)
			addPanelTri(pm, v00, v01, v11, compID, surfID)
			addPanelTri(pm, v00, v11, v10, compID, surfID)
		}
	}
	bLast := uint32((nRings - 1) * nCirc)
	for j := 0; j < nCirc; j++ {
		jn := j + 1
		if jn == nCirc {
			jn = 0
		}
		addPanelTri(pm, vEnd, bLast+uint32(j), bLast+uint32(jn), compID, surfID)
	}
	ensurePositiveVolume(pm)
	return pm
}

func computeSideWallArea(rings [][]math3d.Vec3) float64 {
	if len(rings) < 2 || len(rings[0]) < 3 {
		return 0
	}
	nCirc := len(rings[0])
	var area float64
	for r := 0; r < len(rings)-1; r++ {
		r0, r1 := rings[r], rings[r+1]
		for j := 0; j < nCirc; j++ {
			jn := j + 1
			if jn == nCirc {
				jn = 0
			}
			p00, p01 := r0[j], r0[jn]
			p11, p10 := r1[jn], r1[j]
			e11 := p11.Sub(p00)
			area += 0.5 * p01.Sub(p00).Cross(e11).Norm()
			area += 0.5 * e11.Cross(p10.Sub(p00)).Norm()
		}
	}
	return area
}

func addPanelTri(m *coremesh.PanelMesh, v0, v1, v2, compID, surfID uint32) {
	p0, p1, p2 := m.Vertices[v0], m.Vertices[v1], m.Vertices[v2]
	c := p1.Sub(p0).Cross(p2.Sub(p0))
	cNorm := c.Norm()
	var n math3d.Vec3
	if cNorm > 0 {
		inv := 1.0 / cNorm
		n = math3d.Vec3{X: c.X * inv, Y: c.Y * inv, Z: c.Z * inv}
	}
	m.Faces = append(m.Faces, [4]uint32{v0, v1, v2, v2})
	m.FaceIsTri = append(m.FaceIsTri, true)
	m.Normals = append(m.Normals, n)
	m.Areas = append(m.Areas, 0.5*cNorm)
	m.ComponentID = append(m.ComponentID, compID)
	m.SurfaceID = append(m.SurfaceID, surfID)
}

func ensurePositiveVolume(m *coremesh.PanelMesh) {
	if coremesh.ComputeLoftEnclosedVolume(m) < 0 {
		for i, f := range m.Faces {
			m.Faces[i] = [4]uint32{f[0], f[2], f[1], f[1]}
			m.Normals[i] = m.Normals[i].Neg()
		}
	}
}

func combineMeshes(a, b *coremesh.PanelMesh) *coremesh.PanelMesh {
	out := coremesh.ClonePanelMesh(a)
	if b == nil || len(b.Vertices) == 0 {
		return out
	}
	off := uint32(len(out.Vertices))
	out.Vertices = append(out.Vertices, b.Vertices...)
	for i, f := range b.Faces {
		out.Faces = append(out.Faces, [4]uint32{f[0] + off, f[1] + off, f[2] + off, f[3] + off})
		isTri := true
		if i < len(b.FaceIsTri) {
			isTri = b.FaceIsTri[i]
		}
		out.FaceIsTri = append(out.FaceIsTri, isTri)
	}
	out.Normals = append(out.Normals, b.Normals...)
	out.Areas = append(out.Areas, b.Areas...)
	out.ComponentID = append(out.ComponentID, b.ComponentID...)
	out.SurfaceID = append(out.SurfaceID, b.SurfaceID...)
	return out
}
