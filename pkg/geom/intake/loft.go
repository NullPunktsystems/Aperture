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
	capRing := sampleAlignedSuperellipseRing(spec.OriginCAD, 0.5*wCap, 0.5*hCap, baseExp0, topExp0, botExp0, spec.Kind == SideMountedIntake, 64)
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

	innerRings := make([][]math3d.Vec3, intakeAxialSegs)
	outerRings := make([][]math3d.Vec3, intakeAxialSegs)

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
				tScale := math.Sqrt(throatRatio)
				scale = 1.0 - (1.0-tScale)*math.Sin(0.5*math.Pi*ut)
				hw = 0.5 * wCap * scale
				hh = 0.5 * hCap * scale
			} else {
				ud := smoothStep3((u - 0.22) / 0.78)
				tScale := math.Sqrt(throatRatio)
				hw = (1.0-ud)*(0.5*wCap*tScale) + ud*rExit
				hh = (1.0-ud)*(0.5*hCap*tScale) + ud*rExit
			}
		}

		bExp := (1.0-blend)*baseExp0 + blend*2.0
		tExp := (1.0-blend)*topExp0 + blend*2.0
		lExp := (1.0-blend)*botExp0 + blend*2.0
		isD := spec.Kind == SideMountedIntake && u < 0.85

		center := math3d.Vec3{X: x, Y: cy, Z: cz}
		innerRings[i] = sampleDBlendSuperellipseRing(center, hw, hh, bExp, tExp, lExp, isD, 1.0-blend, intakeCircSegs)

		// External cowl thickness tapers gently toward aft nacelle splice with slight middle crown.
		crown := 1.0 + 0.18*math.Sin(math.Pi*u)
		wThick := wall * crown
		outerRings[i] = sampleDBlendSuperellipseRing(center, hw+wThick, hh+wThick, math.Max(2.0, 0.9*bExp), math.Max(2.0, 0.9*tExp), math.Max(2.0, 0.9*lExp), isD, 1.0-blend, intakeCircSegs)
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
	ring := make([]math3d.Vec3, nCirc)
	dTh := 2.0 * math.Pi / float64(nCirc)
	isStarboard := center.Y >= 0
	for j := 0; j < nCirc; j++ {
		st, ct := math.Sincos(dTh * float64(j))
		exp := baseExp
		if st >= 0 && topExp > 0 {
			exp = topExp
		} else if st < 0 && botExp > 0 {
			exp = botExp
		}
		if exp <= 0 {
			exp = 2.0
		}
		p := 2.0 / exp
		dy := hw * signedPow(ct, p)
		dz := hh * signedPow(st, p)

		// D-section cheek splitter flattening on the inboard face toward fuselage skin.
		if flatInboardD && dWeight > 0 {
			if isStarboard && dy < 0 {
				flatExp := 2.0 / 6.5
				dyFlat := -0.62 * hw * math.Pow(math.Abs(ct), flatExp)
				dy = (1.0-dWeight)*dy + dWeight*dyFlat
			} else if !isStarboard && dy > 0 {
				flatExp := 2.0 / 6.5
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

	// Build semicircular forward highlight lip ring & aft rim mid-ring to prevent zero-volume coplanar folds.
	fwdLip := make([]math3d.Vec3, nCirc)
	aftRim := make([]math3d.Vec3, nCirc)
	protrudeFwd := math.Max(0.002, 0.45*lipProtrudeM)
	protrudeAft := 0.0015
	for j := 0; j < nCirc; j++ {
		fwdLip[j] = innerRings[0][j].Lerp(outerRings[0][j], 0.5).Add(tFwd.Scale(-protrudeFwd))
		aftRim[j] = outerRings[mCount-1][j].Lerp(innerRings[mCount-1][j], 0.5).Add(tAft.Scale(protrudeAft))
	}

	loop := make([][]math3d.Vec3, 0, 2*mCount+2)
	for i := 0; i < mCount; i++ {
		loop = append(loop, outerRings[i])
	}
	loop = append(loop, aftRim)
	for i := mCount - 1; i >= 0; i-- {
		loop = append(loop, innerRings[i])
	}
	loop = append(loop, fwdLip)

	kTotal := len(loop)
	pm := &coremesh.PanelMesh{
		Vertices: make([]math3d.Vec3, 0, kTotal*nCirc),
	}
	for _, ring := range loop {
		pm.Vertices = append(pm.Vertices, ring...)
	}

	idx := func(k, j int) uint32 {
		return uint32((k%kTotal)*nCirc + (j % nCirc))
	}
	for k := 0; k < kTotal; k++ {
		kn := (k + 1) % kTotal
		for j := 0; j < nCirc; j++ {
			jn := (j + 1) % nCirc
			v00 := idx(k, j)
			v01 := idx(k, jn)
			v11 := idx(kn, jn)
			v10 := idx(kn, j)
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
	pm := &coremesh.PanelMesh{
		Vertices: make([]math3d.Vec3, 0, nRings*nCirc+2),
	}
	for _, r := range rings {
		pm.Vertices = append(pm.Vertices, r...)
	}
	vStart := uint32(len(pm.Vertices))
	pm.Vertices = append(pm.Vertices, ringCentroid3D(rings[0]))
	vEnd := uint32(len(pm.Vertices))
	pm.Vertices = append(pm.Vertices, ringCentroid3D(rings[nRings-1]))

	for j := 0; j < nCirc; j++ {
		jn := (j + 1) % nCirc
		addPanelTri(pm, vStart, uint32(jn), uint32(j), compID, surfID)
	}
	for r := 0; r < nRings-1; r++ {
		b0 := uint32(r * nCirc)
		b1 := uint32((r + 1) * nCirc)
		for j := 0; j < nCirc; j++ {
			jn := (j + 1) % nCirc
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
		jn := (j + 1) % nCirc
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
		for j := 0; j < nCirc; j++ {
			jn := (j + 1) % nCirc
			p00, p01 := rings[r][j], rings[r][jn]
			p11, p10 := rings[r+1][jn], rings[r+1][j]
			area += 0.5 * p01.Sub(p00).Cross(p11.Sub(p00)).Norm()
			area += 0.5 * p11.Sub(p00).Cross(p10.Sub(p00)).Norm()
		}
	}
	return area
}

func addPanelTri(m *coremesh.PanelMesh, v0, v1, v2, compID, surfID uint32) {
	p0, p1, p2 := m.Vertices[v0], m.Vertices[v1], m.Vertices[v2]
	c := p1.Sub(p0).Cross(p2.Sub(p0))
	m.Faces = append(m.Faces, [4]uint32{v0, v1, v2, v2})
	m.FaceIsTri = append(m.FaceIsTri, true)
	m.Normals = append(m.Normals, c.Normalized())
	m.Areas = append(m.Areas, 0.5*c.Norm())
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
