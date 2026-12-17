package strip

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func horseshoeVelUnit(px, py, pz, ax, ay, az, bx, by, bz, rc2 float64) (vx, vy, vz float64) {
	r0x, r0y, r0z := bx-ax, by-ay, bz-az
	r1x, r1y, r1z := px-ax, py-ay, pz-az
	r2x, r2y, r2z := px-bx, py-by, pz-bz
	r1sq := r1x*r1x + r1y*r1y + r1z*r1z
	r2sq := r2x*r2x + r2y*r2y + r2z*r2z
	r02 := r0x*r0x + r0y*r0y + r0z*r0z
	if r1sq < 1e-24 || r2sq < 1e-24 {
		return 0, 0, 0
	}
	invR1 := 1.0 / math.Sqrt(r1sq)
	invR2 := 1.0 / math.Sqrt(r2sq)

	cx := r1y*r2z - r1z*r2y
	cy := r1z*r2x - r1x*r2z
	cz := r1x*r2y - r1y*r2x
	denom := cx*cx + cy*cy + cz*cz + rc2*r02
	if denom >= 1e-24 {
		dot1 := (r0x*r1x + r0y*r1y + r0z*r1z) * invR1
		dot2 := (r0x*r2x + r0y*r2y + r0z*r2z) * invR2
		fac := (dot1 - dot2) * inv4Pi / denom
		vx = cx * fac
		vy = cy * fac
		vz = cz * fac
	}

	d2B := r2y*r2y + r2z*r2z + rc2
	facB := (1.0 + r2x*invR2) * inv4Pi / d2B
	vy -= r2z * facB
	vz += r2y * facB

	d2A := r1y*r1y + r1z*r1z + rc2
	facA := (1.0 + r1x*invR1) * inv4Pi / d2A
	vy += r1z * facA
	vz -= r1y * facA
	return vx, vy, vz
}

func integrateCoupledForces(mesh *aero.VLMMesh, strips []stripMeta, gamma []float64, alpha, betaAng float64) (cl, cdi, cRoll, cPitch, cYaw, oswald float64) {
	sRef := math.Max(1e-6, mesh.Ref.SRef)
	bRef := math.Max(1e-6, mesh.Ref.BRef)
	cRef := math.Max(1e-6, mesh.Ref.CRef)
	mrc := mesh.Ref.MRCCAD

	cosA, sinA := math.Cos(alpha), math.Sin(alpha)
	cosB, sinB := math.Cos(betaAng), math.Sin(betaAng)
	vInf := math3d.Vec3{X: cosA * cosB, Y: -sinB, Z: sinA * cosB}

	var fTot, mTot math3d.Vec3
	for i, p := range mesh.Panels {
		mid := p.BoundA.Lerp(p.BoundB, 0.5)
		lVec := p.BoundB.Sub(p.BoundA)
		rRel := mid.Sub(mrc)
		fi := vInf.Cross(lVec).Scale(gamma[i])
		fTot = fTot.Add(fi)
		mTot = mTot.Add(rRel.Cross(fi))
	}

	eDrag := vInf.Normalized()
	eSide := math3d.Vec3{X: sinB, Y: cosB, Z: 0}
	eLift := eSide.Cross(eDrag).Normalized()
	if eLift.Z < 0 {
		eLift = eLift.Neg()
	}

	invQS := 1.0 / (0.5 * sRef)
	cl = fTot.Dot(eLift) * invQS
	cRoll = -mTot.X * invQS / bRef
	cPitch = mTot.Y * invQS / cRef
	cYaw = -mTot.Z * invQS / bRef

	stripGamma := make([]float64, len(strips))
	for s := range strips {
		for _, pIdx := range strips[s].panels {
			stripGamma[s] += gamma[pIdx]
		}
	}

	var diTrefftz float64
	for k := range strips {
		sk := &strips[k]
		if sk.ds < 1e-12 {
			continue
		}
		var wn float64
		for m := range strips {
			sm := &strips[m]
			gm := stripGamma[m]
			if gm == 0 {
				continue
			}
			core2 := 1e-12
			if sk.surf != sm.surf {
				rc := 0.15 * math.Max(sk.ds, sm.ds)
				core2 = math.Max(1e-6, rc*rc)
			}
			gmInv2Pi := gm * inv2Pi
			dyB, dzB := sk.my-sm.by, sk.mz-sm.bz
			gB := gmInv2Pi / (dyB*dyB + dzB*dzB + core2)
			vyB, vzB := -gB*dzB, gB*dyB

			dyA, dzA := sk.my-sm.ay, sk.mz-sm.az
			gA := gmInv2Pi / (dyA*dyA + dzA*dzA + core2)
			vyA, vzA := gA*dzA, -gA*dyA

			wn += (vyB+vyA)*sk.ny + (vzB+vzA)*sk.nz
		}
		diTrefftz += -0.5 * stripGamma[k] * wn * sk.ds
	}
	cdi = math.Max(0, diTrefftz*invQS)
	ar := (bRef * bRef) / sRef
	if cdi > 1e-9 && ar > 0 {
		oswald = math.Min(1.0, (cl*cl)/(math.Pi*ar*cdi))
	}
	return
}
