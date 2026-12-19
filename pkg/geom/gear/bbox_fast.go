package gear

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// computeSingleAssemblyBBox computes the exact vertex bounding box of a single
// gear assembly without allocating any PanelMesh faces, normals, or vertex buffers.
// Its vertex formulas mirror buildSingleAssemblyMesh bit-for-bit.
func computeSingleAssemblyBBox(a AssemblyConfig, p AssemblyPose) math3d.BBox3 {
	bb := math3d.EmptyBBox3()
	if a.Skid != nil {
		expandSkidAssemblyBBox(&bb, a, p)
	} else {
		expandWheelAssemblyBBox(&bb, a, p)
	}
	return bb
}

func expandWheelAssemblyBBox(bb *math3d.BBox3, a AssemblyConfig, p AssemblyPose) {
	rOuter := 0.5 * a.StrutDiameterM
	rInner := 0.76 * rOuter

	rxOuter, ryOuter := rOuter, rOuter
	if a.StreamlinedStrut {
		rxOuter = 1.45 * rOuter
		ryOuter = 0.68 * rOuter
	}
	expandOrientedCylinderBBox(bb, p.HingeOriginCAD, p.CylinderEndCAD, p.WheelFwdAxis, rxOuter, ryOuter, gearStrutCircSegs)

	pistonStart := p.HingeOriginCAD.Lerp(p.CylinderEndCAD, 0.82)
	if pistonStart.Dist(p.StrutTipCAD) > 1e-4 {
		expandOrientedCylinderBBox(bb, pistonStart, p.StrutTipCAD, p.WheelFwdAxis, rInner, rInner, gearStrutCircSegs)
	}

	if p.StrutTipCAD.Dist(p.AxleCenterCAD) > 1e-4 {
		rLink := 0.72 * rInner
		expandOrientedCylinderBBox(bb, p.StrutTipCAD, p.AxleCenterCAD, p.WheelAxleAxis, rLink, rLink, 12)
	}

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
		expandOrientedCylinderBBox(bb, b0, b1, p.WheelAxleAxis, rBeam, rBeam, 12)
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
			expandOrientedCylinderBBox(bb, a0, a1, p.WheelFwdAxis, 0.7*rBeam, 0.7*rBeam, 12)
		}
	}

	rOuterTire := 0.5 * a.Wheel.TireDiameterM
	rMinor := 0.5 * a.Wheel.TireWidthM
	rMajor := math.Max(rMinor*1.08, rOuterTire-rMinor)
	rRim := 0.5 * a.Wheel.RimDiameterM
	if rRim <= 0 {
		rRim = math.Max(0.01, 0.52*rOuterTire)
	}
	hubHalfW := 0.42 * a.Wheel.TireWidthM

	for _, wc := range p.WheelCentersCAD {
		expandTorusBBox(bb, wc, p.WheelAxleAxis, p.WheelFwdAxis, rMajor, rMinor, gearTorusMajorSeg, gearTorusMinorSeg)
		h0 := wc.Add(p.WheelAxleAxis.Scale(-hubHalfW))
		h1 := wc.Add(p.WheelAxleAxis.Scale(hubHalfW))
		expandOrientedCylinderBBox(bb, h0, h1, p.WheelFwdAxis, rRim, rRim, gearHubCircSegs)

		if a.Wheel.WheelPant != nil && a.Wheel.WheelPant.Enabled {
			expandWheelPantBBox(bb, wc, p.WheelFwdAxis, p.WheelAxleAxis, a.Wheel, *a.Wheel.WheelPant)
		}
	}
}

func expandSkidAssemblyBBox(bb *math3d.BBox3, a AssemblyConfig, p AssemblyPose) {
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
	expandOrientedCylinderBBox(bb, p.SkidFwdAttach, fwdFoot, p.WheelFwdAxis, rxC, ryC, 14)
	expandOrientedCylinderBBox(bb, p.SkidAftAttach, aftFoot, p.WheelFwdAxis, rxC, ryC, 14)

	upVec := p.WheelAxleAxis.Cross(p.WheelFwdAxis).Normalized()
	if upVec.Z < 0 {
		upVec = upVec.Neg()
	}
	const tipSegs = 6
	var pts [tipSegs + 3]math3d.Vec3
	for i := 0; i <= tipSegs; i++ {
		u := float64(i) / float64(tipSegs)
		oneMinus := 1.0 - u
		pts[i] = p.SkidRunnerStart.
			Add(p.WheelFwdAxis.Scale(-sk.TipTurnUpLengthM * oneMinus)).
			Add(upVec.Scale(sk.TipTurnUpHeightM * oneMinus * oneMinus))
	}
	pts[tipSegs+1] = p.SkidRunnerStart.Lerp(p.SkidRunnerEnd, 0.5)
	pts[tipSegs+2] = p.SkidRunnerEnd
	expandSweptTubeBBox(bb, pts[:], sk.RunnerRadiusM, 16)
}

func expandOrientedCylinderBBox(bb *math3d.BBox3, p0, p1, refFwd math3d.Vec3, rx, ry float64, nCirc int) {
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
	v := t.Cross(u).Normalized()

	bb.Expand(p0)
	bb.Expand(p1)
	sc := sinCosFor(nCirc)
	for j := 0; j < nCirc; j++ {
		off := u.Scale(rx * sc[j].c).Add(v.Scale(ry * sc[j].s))
		bb.Expand(p0.Add(off))
		bb.Expand(p1.Add(off))
	}
}

func expandTorusBBox(bb *math3d.BBox3, center, spinAxis, refInPlane math3d.Vec3, rMajor, rMinor float64, nMaj, nMin int) {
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
	e1 := e2.Cross(w).Normalized()

	scMaj := sinCosFor(nMaj)
	scMin := sinCosFor(nMin)
	for i := 0; i < nMaj; i++ {
		rHat := e2.Scale(scMaj[i].c).Add(e1.Scale(scMaj[i].s))
		for j := 0; j < nMin; j++ {
			bb.Expand(center.Add(rHat.Scale(rMajor + rMinor*scMin[j].c)).Add(w.Scale(rMinor * scMin[j].s)))
		}
	}
}

func expandWheelPantBBox(bb *math3d.BBox3, wheelCenter, fwdAxis, axleAxis math3d.Vec3, w WheelSpec, wp WheelPantSpec) {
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
	center := wheelCenter.Add(fwdAxis.Scale(0.10 * length)).Add(upAxis.Scale(0.08 * w.TireDiameterM))
	xStart := -0.44 * length
	bb.Expand(center.Add(fwdAxis.Scale(xStart)))
	bb.Expand(center.Add(fwdAxis.Scale(xStart + length)))

	uBasis := axleAxis.Normalized()
	vBasis := fwdAxis.Cross(uBasis).Normalized()
	sc := sinCosFor(gearPantCircSegs)
	for i := 1; i < gearPantAxialSegs; i++ {
		u := float64(i) / float64(gearPantAxialSegs)
		shape := 2.22 * math.Sqrt(u) * (1.0 - u) * (1.0 - 0.25*u)
		if shape < 0.04 {
			shape = 0.04
		}
		hw := 0.5 * width * shape
		hh := 0.5 * height * shape
		c := center.Add(fwdAxis.Scale(xStart + u*length))
		for j := 0; j < gearPantCircSegs; j++ {
			bb.Expand(c.Add(uBasis.Scale(hw * sc[j].c)).Add(vBasis.Scale(hh * sc[j].s)))
		}
	}
}

func expandSweptTubeBBox(bb *math3d.BBox3, centerline []math3d.Vec3, radius float64, nCirc int) {
	n := len(centerline)
	if n < 2 {
		return
	}
	var tangentsBuf [16]math3d.Vec3
	tangents := tangentsBuf[:0]
	if n <= len(tangentsBuf) {
		tangents = tangentsBuf[:n]
	} else {
		tangents = make([]math3d.Vec3, n)
	}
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
	v := tangents[0].Cross(u).Normalized()

	bb.Expand(centerline[0])
	bb.Expand(centerline[n-1])
	sc := sinCosFor(nCirc)
	for i := 0; i < n; i++ {
		if i > 0 {
			uProj := u.Sub(tangents[i].Scale(u.Dot(tangents[i])))
			if uProj.NormSq() > 1e-12 {
				u = uProj.Normalized()
			}
			v = tangents[i].Cross(u).Normalized()
		}
		for j := 0; j < nCirc; j++ {
			bb.Expand(centerline[i].Add(u.Scale(radius * sc[j].c)).Add(v.Scale(radius * sc[j].s)))
		}
	}
}
