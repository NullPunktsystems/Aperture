package intake

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	sductCircSegs  = 28
	nozzleCircSegs = 28
)

// SDuctLoft evaluates a parametric superelliptic-to-circular S-duct diffuser loft,
// computing C2 quintic S-bend centerline curvature, turn angles, diffusion schedule A(s),
// and watertight 3D internal/external triangle meshes.
func SDuctLoft(spec SDuctSpec) (*EvaluatedSDuct, error) {
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	compID := spec.ComponentID
	if compID == 0 {
		compID = 44
	}
	nSt := spec.AxialStations
	if nSt < 8 {
		nSt = 24
	}
	if nSt > 256 {
		nSt = 256
	}
	wall := spec.WallThicknessM
	if wall <= 0 {
		wall = 0.012
	}
	entryExp := spec.EntrySuperellipseExp
	if entryExp <= 0 {
		entryExp = 3.6
	}

	// Exact initial superellipse area via fine polygon quadrature.
	entryUnitRing := sampleSuperellipseUnitArea(entryExp, spec.EntryTopExp, spec.EntryBottomExp, 96)
	entryArea := entryUnitRing * spec.EntryHalfWidthM * spec.EntryHalfHeightM
	rExit := 0.5 * spec.ExitDiameterM
	exitArea := math.Pi * rExit * rExit

	// Evaluate C2 quintic S-curve centerline: s5(u) = 10*u^3 - 15*u^4 + 6*u^5
	// First derivative wrt u: 30*u^2 - 60*u^3 + 30*u^4 = 30*u^2*(1-u)^2 (zero slope at u=0,1!)
	// Second derivative wrt u: 60*u - 180*u^2 + 120*u^3 = 60*u*(1-u)*(1-2u) (zero curvature at u=0,1!)
	L := spec.LengthM
	centers := make([]math3d.Vec3, nSt)
	tangents := make([]math3d.Vec3, nSt)
	curvatures := make([]float64, nSt)
	turnDegs := make([]float64, nSt)
	arcS := make([]float64, nSt)

	var maxTurnDeg, curvSum, maxCurv float64
	for i := 0; i < nSt; i++ {
		u := float64(i) / float64(nSt-1)
		u2 := u * u
		u3 := u2 * u
		s5 := u3 * (10.0 - 15.0*u + 6.0*u2)
		ds5 := 30.0 * u2 * (1.0 - u) * (1.0 - u)
		d2s5 := 60.0 * u * (1.0 - u) * (1.0 - 2.0*u)

		c := math3d.Vec3{
			X: spec.OriginCAD.X + u*L,
			Y: spec.OriginCAD.Y + spec.OffsetYM*s5,
			Z: spec.OriginCAD.Z + spec.OffsetZM*s5,
		}
		// r'(x) = (1, dy/dx, dz/dx), r''(x) = (0, d2y/dx2, d2z/dx2)
		rp := math3d.Vec3{
			X: 1.0,
			Y: (spec.OffsetYM / L) * ds5,
			Z: (spec.OffsetZM / L) * ds5,
		}
		rpp := math3d.Vec3{
			X: 0.0,
			Y: (spec.OffsetYM / (L * L)) * d2s5,
			Z: (spec.OffsetZM / (L * L)) * d2s5,
		}
		rpNorm := rp.Norm()
		kappa := rp.Cross(rpp).Norm() / (rpNorm * rpNorm * rpNorm)
		turn := math.Atan2(math.Hypot(rp.Y, rp.Z), 1.0) * 180.0 / math.Pi

		centers[i] = c
		tangents[i] = rp.Normalized()
		curvatures[i] = kappa
		turnDegs[i] = turn
		if i > 0 {
			arcS[i] = arcS[i-1] + c.Dist(centers[i-1])
		}
		if turn > maxTurnDeg {
			maxTurnDeg = turn
		}
		if kappa > maxCurv {
			maxCurv = kappa
		}
		curvSum += kappa
	}

	// Parallel-transport orthogonal cross-section frame (uAxis, vAxis) with uAxis x vAxis = +tangent.
	uAxis := math3d.Vec3{X: 0, Y: 1, Z: 0}
	uAxis = uAxis.Sub(tangents[0].Scale(uAxis.Dot(tangents[0]))).Normalized()
	vAxis := tangents[0].Cross(uAxis).Normalized()

	innerSlab := make([]math3d.Vec3, nSt*sductCircSegs)
	outerSlab := make([]math3d.Vec3, nSt*sductCircSegs)
	innerRings := make([][]math3d.Vec3, nSt)
	outerRings := make([][]math3d.Vec3, nSt)
	stations := make([]SDuctStation, nSt)
	entryAspect := spec.EntryHalfWidthM / spec.EntryHalfHeightM

	for i := 0; i < nSt; i++ {
		u := float64(i) / float64(nSt-1)
		if i > 0 {
			uProj := uAxis.Sub(tangents[i].Scale(uAxis.Dot(tangents[i])))
			if uProj.NormSq() > 1e-12 {
				uAxis = uProj.Normalized()
			}
			vAxis = tangents[i].Cross(uAxis).Normalized()
		}

		// Diffusion schedule A(u) from entryArea to exitArea.
		aFrac := diffusionFraction(spec.DiffusionSchedule, u)
		targetArea := entryArea + (exitArea-entryArea)*aFrac

		// Blend superellipse exponent and aspect ratio smoothly to circular (exp=2.0, aspect=1.0).
		shapeBlend := smoothStep3(u)
		exp := (1.0-shapeBlend)*entryExp + shapeBlend*2.0
		topE := 0.0
		if spec.EntryTopExp > 0 {
			topE = (1.0-shapeBlend)*spec.EntryTopExp + shapeBlend*2.0
		}
		botE := 0.0
		if spec.EntryBottomExp > 0 {
			botE = (1.0-shapeBlend)*spec.EntryBottomExp + shapeBlend*2.0
		}
		aspect := (1.0-shapeBlend)*entryAspect + shapeBlend*1.0

		unitFactor := sampleSuperellipseUnitArea(exp, topE, botE, 64)
		// targetArea = unitFactor * hw * hh = unitFactor * aspect * hh^2
		hh := math.Sqrt(targetArea / math.Max(unitFactor*aspect, 1e-9))
		hw := aspect * hh

		off := i * sductCircSegs
		innerRings[i] = sampleFrameSuperellipseRingInto(innerSlab[off:off+sductCircSegs:off+sductCircSegs], centers[i], uAxis, vAxis, hw, hh, exp, topE, botE)
		outerRings[i] = sampleFrameSuperellipseRingInto(outerSlab[off:off+sductCircSegs:off+sductCircSegs], centers[i], uAxis, vAxis, hw+wall, hh+wall, exp, topE, botE)

		stations[i] = SDuctStation{
			Frac:            u,
			ArcLengthM:      arcS[i],
			CenterCAD:       centers[i],
			AreaM2:          targetArea,
			HalfWidthM:      hw,
			HalfHeightM:     hh,
			SuperellipseExp: exp,
			TurnAngleDeg:    turnDegs[i],
			CurvatureInvM:   curvatures[i],
		}
	}

	minBendR := math.Inf(1)
	if maxCurv > 1e-9 {
		minBendR = 1.0 / maxCurv
	} else {
		minBendR = 1e6
	}
	meanArea := 0.5 * (entryArea + exitArea)
	hydDiam := 2.0 * math.Sqrt(meanArea/math.Pi)

	return &EvaluatedSDuct{
		Spec:                 spec,
		EntryAreaM2:          entryArea,
		ExitAreaM2:           exitArea,
		DiffusionRatio:       exitArea / math.Max(entryArea, 1e-9),
		OffsetM:              math.Hypot(spec.OffsetYM, spec.OffsetZM),
		ArcLengthM:           arcS[nSt-1],
		HydraulicDiameterM:   hydDiam,
		MaxTurnAngleDeg:      maxTurnDeg,
		MeanCurvatureInvM:    curvSum / float64(nSt),
		MinBendRadiusM:       minBendR,
		InternalWettedAreaM2: computeSideWallArea(innerRings),
		Stations:             stations,
		ShellMesh:            buildAnnularShellTris(innerRings, outerRings, 0.5*wall, compID, SurfSDuctShell),
		InternalFlowMesh:     buildCappedLoftTris(innerRings, compID, SurfSDuctFlow),
		InnerRings:           innerRings,
		OuterRings:           outerRings,
	}, nil
}

func diffusionFraction(kind DiffusionScheduleKind, u float64) float64 {
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	switch kind {
	case DiffusionLinear:
		return u
	case DiffusionGerlach:
		// Gerlach low-loss S-duct schedule: rapid diffusion in low-curvature end zones, gentle through mid-bend inflection.
		return u - math.Sin(2.0*math.Pi*u)/(2.0*math.Pi)
	default: // DiffusionCubicStratford
		return u * u * (3.0 - 2.0*u)
	}
}

// sampleSuperellipseUnitArea returns Area / (hw * hh) for unit semi-axes (close to pi for exp=2, 4 for exp->inf).
func sampleSuperellipseUnitArea(baseExp, topExp, botExp float64, n int) float64 {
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
	tbl := unitCircleTable(n)
	dTh := 2.0 * math.Pi / float64(n)
	var sum2 float64
	var prevY, prevZ float64
	for j := 0; j <= n; j++ {
		idx := j
		if idx == n {
			idx = 0
		}
		var st, ct float64
		if tbl != nil {
			st, ct = tbl[idx][0], tbl[idx][1]
		} else {
			st, ct = math.Sincos(dTh * float64(idx))
		}
		p := pBot
		if st >= 0 {
			p = pTop
		}
		var y, z float64
		if p == 1.0 {
			y, z = ct, st
		} else {
			y = signedPow(ct, p)
			z = signedPow(st, p)
		}
		if j > 0 {
			sum2 += prevY*z - y*prevZ
		}
		prevY, prevZ = y, z
	}
	return 0.5 * math.Abs(sum2)
}

func sampleFrameSuperellipseRing(center, uAxis, vAxis math3d.Vec3, hw, hh, baseExp, topExp, botExp float64, nCirc int) []math3d.Vec3 {
	return sampleFrameSuperellipseRingInto(make([]math3d.Vec3, nCirc), center, uAxis, vAxis, hw, hh, baseExp, topExp, botExp)
}

func sampleFrameSuperellipseRingInto(ring []math3d.Vec3, center, uAxis, vAxis math3d.Vec3, hw, hh, baseExp, topExp, botExp float64) []math3d.Vec3 {
	nCirc := len(ring)
	tbl := unitCircleTable(nCirc)
	dTh := 2.0 * math.Pi / float64(nCirc)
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

	if pTop == 1.0 && pBot == 1.0 && tbl != nil {
		uScaled := math3d.Vec3{X: uAxis.X * hw, Y: uAxis.Y * hw, Z: uAxis.Z * hw}
		vScaled := math3d.Vec3{X: vAxis.X * hh, Y: vAxis.Y * hh, Z: vAxis.Z * hh}
		for j := 0; j < nCirc; j++ {
			st, ct := tbl[j][0], tbl[j][1]
			ring[j] = math3d.Vec3{
				X: center.X + uScaled.X*ct + vScaled.X*st,
				Y: center.Y + uScaled.Y*ct + vScaled.Y*st,
				Z: center.Z + uScaled.Z*ct + vScaled.Z*st,
			}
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
		ring[j] = math3d.Vec3{
			X: center.X + uAxis.X*dy + vAxis.X*dz,
			Y: center.Y + uAxis.Y*dy + vAxis.Y*dz,
			Z: center.Z + uAxis.Z*dy + vAxis.Z*dz,
		}
	}
	return ring
}

// EvaluateNozzle constructs internal flowpath and external boattail lofts for a
// ConvergentNozzle or ConvergentDivergentNozzle, returning area ratios, external
// boattail angle, blunt annular base area, and watertight 3D triangle meshes.
func EvaluateNozzle(spec NozzleSpec) (*EvaluatedNozzle, error) {
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	compID := spec.ComponentID
	if compID == 0 {
		compID = 45
	}

	rIn := 0.5 * spec.InletDiameterM
	rThroat := 0.5 * spec.ThroatDiameterM
	rExit := rThroat
	divLen := 0.0
	if spec.Kind == ConvergentDivergentNozzle {
		rExit = 0.5 * spec.ExitDiameterM
		divLen = spec.DivergentLengthM
	}
	convLen := spec.ConvergentLengthM
	totLen := convLen + divLen

	rOuterIn := 0.5 * spec.OuterNacelleDiameterM
	minWall := 0.012
	if rOuterIn < rIn+minWall {
		rOuterIn = rIn + 2.5*minWall
	}
	rOuterExit := 0.5 * spec.OuterExitDiameterM
	if rOuterExit < rExit+0.004 {
		rOuterExit = rExit + 0.006
	}
	if rOuterExit > rOuterIn {
		rOuterIn = rOuterExit
	}

	nConv := 10
	nDiv := 0
	if spec.Kind == ConvergentDivergentNozzle {
		nDiv = 10
	}
	nTot := nConv + nDiv
	innerSlab := make([]math3d.Vec3, nTot*nozzleCircSegs)
	outerSlab := make([]math3d.Vec3, nTot*nozzleCircSegs)
	innerRings := make([][]math3d.Vec3, nTot)
	outerRings := make([][]math3d.Vec3, nTot)
	uAxis := math3d.Vec3{X: 0, Y: 1, Z: 0}
	vAxis := math3d.Vec3{X: 0, Y: 0, Z: 1}

	for i := 0; i < nTot; i++ {
		var xRel, rInner float64
		if i < nConv {
			uc := float64(i) / float64(nConv-1)
			xRel = uc * convLen
			// Smooth cosine contraction Station 7 -> Station 8 throat.
			rInner = rIn + (rThroat-rIn)*0.5*(1.0-math.Cos(math.Pi*uc))
		} else {
			ud := float64(i-(nConv-1)) / float64(nDiv)
			xRel = convLen + ud*divLen
			// Bell-contoured supersonic divergent nozzle Station 8 -> Station 9.
			bell := math.Sin(0.5 * math.Pi * ud)
			rInner = rThroat + (rExit-rThroat)*bell
		}
		uo := xRel / totLen
		// Smooth circular-arc / cosine external boattail contour.
		rOuter := rOuterIn + (rOuterExit-rOuterIn)*(0.35*uo+0.65*uo*uo)
		if rOuter < rInner+0.004 {
			rOuter = rInner + 0.004
		}
		c := math3d.Vec3{X: spec.OriginCAD.X + xRel, Y: spec.OriginCAD.Y, Z: spec.OriginCAD.Z}
		off := i * nozzleCircSegs
		innerRings[i] = sampleFrameSuperellipseRingInto(innerSlab[off:off+nozzleCircSegs:off+nozzleCircSegs], c, uAxis, vAxis, rInner, rInner, 2.0, 0, 0)
		outerRings[i] = sampleFrameSuperellipseRingInto(outerSlab[off:off+nozzleCircSegs:off+nozzleCircSegs], c, uAxis, vAxis, rOuter, rOuter, 2.0, 0, 0)
	}

	aIn := math.Pi * rIn * rIn
	aTh := math.Pi * rThroat * rThroat
	aEx := math.Pi * rExit * rExit
	btAngleDeg := math.Atan2(math.Max(0, rOuterIn-rOuterExit), totLen) * 180.0 / math.Pi
	btProjArea := math.Pi * math.Max(0, rOuterIn*rOuterIn-rOuterExit*rOuterExit)
	baseArea := math.Pi * math.Max(0, rOuterExit*rOuterExit-rExit*rExit)

	return &EvaluatedNozzle{
		Spec:                 spec,
		InletAreaM2:          aIn,
		ThroatAreaM2:         aTh,
		ExitAreaM2:           aEx,
		ExpansionRatio:       aEx / aTh,
		ContractionRatio:     aIn / aTh,
		TotalLengthM:         totLen,
		BoattailAngleDeg:     btAngleDeg,
		BoattailProjAreaM2:   btProjArea,
		BaseAreaM2:           baseArea,
		ExternalWettedAreaM2: computeSideWallArea(outerRings),
		ShellMesh:            buildAnnularShellTris(innerRings, outerRings, 0.004, compID, SurfNozzleShell),
		InternalFlowMesh:     buildCappedLoftTris(innerRings, compID, SurfNozzleFlow),
		InnerRings:           innerRings,
		OuterRings:           outerRings,
	}, nil
}
