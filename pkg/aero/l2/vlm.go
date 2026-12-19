// Package l2 implements Aperture's Level 2 3D multi-surface Vortex Lattice Method
// (Horseshoe & Vortex-Ring VLM) with Vatistas core regularization, Gothert
// compressibility scaling, image-vortex ground effect, far-field Trefftz-plane
// induced drag & Oswald efficiency, full static/rotary/control/hinge derivatives,
// and nonlinear viscous strip-theory decambering.
package l2

import (
	"context"
	"math"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type Formulation uint8

const (
	FormHorseshoe  Formulation = iota // Fast steady horseshoe vortex lattice
	FormVortexRing                    // Closed 4-segment vortex ring + wake panel
)

// Config configures a Level-2 3D VLM solve.
type Config struct {
	Formulation      Formulation
	Mach             float64 // Subsonic Mach (< 0.85)
	Alpha            float64 // Angle of attack [rad]
	Beta             float64 // Sideslip angle [rad]
	PHat, QHat, RHat float64 // Nondimensional body rates (pb/2V, qc/2V, rb/2V)
	Controls         [model.NumControlSlots]float64
	HeightAGL        float64 // > 0 enables image-vortex ground effect [m]
	CoreRadiusFrac   float64 // Vatistas vortex core radius / panel span (default 1e-3)
	ComputeDerivs    bool    // Solve batch stability, rotary, and control derivatives
}

// Derivatives holds the complete linearized stability, rotary, and control derivatives.
type Derivatives struct {
	CLAlpha, CmAlpha             float64
	CYBeta, ClBeta, CnBeta       float64
	CLq, Cmq, Clp, Cnp, Clr, Cnr float64
	CLAlphaDot, CmAlphaDot       float64
	CLDelta                      [model.NumControlSlots]float64
	CmDelta                      [model.NumControlSlots]float64
	CYDelta                      [model.NumControlSlots]float64
	ClDelta                      [model.NumControlSlots]float64
	CnDelta                      [model.NumControlSlots]float64
	Ch0                          [model.NumControlSlots]float64
	ChAlpha                      [model.NumControlSlots]float64
	ChDelta                      [model.NumControlSlots]float64
}

// Solution holds the complete 3D VLM aerodynamic result, spanload, and diagnostics.
type Solution struct {
	CL, CDiTrefftz, CDiNearField, CY float64
	Cl, Cm, Cn                       float64
	OswaldE                          float64
	HingeMoments                     [model.NumControlSlots]float64
	Gamma                            []float64
	PanelDCp                         []float64 // Lifting pressure jump delta-Cp per panel
	SpanLoad                         aero.SpanLoad
	Derivs                           Derivatives
	Diag                             model.SolverDiagnostics
}

// horseshoeSoA packs panel geometry in a single contiguous float64 slab for
// cache-friendly Biot-Savart loops with zero per-field heap allocations.
type horseshoeSoA struct {
	n                     int
	singleSurface         bool
	surfID                []int
	ax, ay, az            []float64
	bx, by, bz            []float64
	cx, cy, cz            []float64
	nx, ny, nz            []float64
	r0x, r0y, r0z         []float64
	rc2, rc2r02           []float64
	rcCross2, rcCross2r02 []float64
}

const (
	inv4Pi = 1.0 / (4.0 * math.Pi)
	inv2Pi = 1.0 / (2.0 * math.Pi)
)

func packSoA(mesh *aero.VLMMesh, betaScale, coreFrac float64) horseshoeSoA {
	soa, _ := packSoAWithBuf(mesh, betaScale, coreFrac, false)
	return soa
}

func packSoAWithBuf(mesh *aero.VLMMesh, betaScale, coreFrac float64, pooled bool) (horseshoeSoA, *floatSlab) {
	n := len(mesh.Panels)
	var slab *floatSlab
	var buf []float64
	if pooled {
		slab = getFloatSlab(19 * n)
		buf = slab.buf[:19*n]
	} else {
		buf = make([]float64, 19*n)
	}
	s := horseshoeSoA{
		n:             n,
		singleSurface: true,
		surfID:        make([]int, n),
		ax:            buf[0*n : 1*n],
		ay:            buf[1*n : 2*n],
		az:            buf[2*n : 3*n],
		bx:            buf[3*n : 4*n],
		by:            buf[4*n : 5*n],
		bz:            buf[5*n : 6*n],
		cx:            buf[6*n : 7*n],
		cy:            buf[7*n : 8*n],
		cz:            buf[8*n : 9*n],
		nx:            buf[9*n : 10*n],
		ny:            buf[10*n : 11*n],
		nz:            buf[11*n : 12*n],
		r0x:           buf[12*n : 13*n],
		r0y:           buf[13*n : 14*n],
		r0z:           buf[14*n : 15*n],
		rc2:           buf[15*n : 16*n],
		rc2r02:        buf[16*n : 17*n],
		rcCross2:      buf[17*n : 18*n],
		rcCross2r02:   buf[18*n : 19*n],
	}
	invBeta := 1.0 / betaScale
	firstSurf := 0
	if n > 0 {
		firstSurf = mesh.Panels[0].SurfaceID
	}
	for i, p := range mesh.Panels {
		s.surfID[i] = p.SurfaceID
		if p.SurfaceID != firstSurf {
			s.singleSurface = false
		}
		// Gothert compressibility scaling: x' = x / beta, y' = y, z' = z
		ax, ay, az := p.BoundA.X*invBeta, p.BoundA.Y, p.BoundA.Z
		bx, by, bz := p.BoundB.X*invBeta, p.BoundB.Y, p.BoundB.Z
		s.ax[i], s.ay[i], s.az[i] = ax, ay, az
		s.bx[i], s.by[i], s.bz[i] = bx, by, bz
		s.cx[i], s.cy[i], s.cz[i] = p.Collocation.X*invBeta, p.Collocation.Y, p.Collocation.Z
		r0x, r0y, r0z := bx-ax, by-ay, bz-az
		s.r0x[i], s.r0y[i], s.r0z[i] = r0x, r0y, r0z
		r02 := r0x*r0x + r0y*r0y + r0z*r0z
		// Normal scales inversely with x' stretch: nx' = nx * beta
		nrm := math3d.Vec3{X: p.Normal.X * betaScale, Y: p.Normal.Y, Z: p.Normal.Z}.Normalized()
		s.nx[i], s.ny[i], s.nz[i] = nrm.X, nrm.Y, nrm.Z
		spanClamped := math.Max(1e-3, p.Span)
		rc := coreFrac * spanClamped
		rc2 := rc * rc
		s.rc2[i] = rc2
		s.rc2r02[i] = rc2 * r02
		rcCross := 0.25 * spanClamped
		rcCross2 := rcCross * rcCross
		if rcCross2 < rc2 {
			rcCross2 = rc2
		}
		s.rcCross2[i] = rcCross2
		s.rcCross2r02[i] = rcCross2 * r02
	}
	return s, slab
}

// biotSavartSegment computes unit-circulation velocity induced at P by straight filament A->B
// with Vatistas core regularization rc2.
func biotSavartSegment(px, py, pz, ax, ay, az, bx, by, bz, rc2 float64) (vx, vy, vz float64) {
	r0x, r0y, r0z := bx-ax, by-ay, bz-az
	r1x, r1y, r1z := px-ax, py-ay, pz-az
	r2x, r2y, r2z := px-bx, py-by, pz-bz

	cx := r1y*r2z - r1z*r2y
	cy := r1z*r2x - r1x*r2z
	cz := r1x*r2y - r1y*r2x
	c2 := cx*cx + cy*cy + cz*cz
	r02 := r0x*r0x + r0y*r0y + r0z*r0z
	denom := c2 + rc2*r02
	if denom < 1e-24 {
		return 0, 0, 0
	}
	r1 := math.Sqrt(r1x*r1x + r1y*r1y + r1z*r1z)
	r2 := math.Sqrt(r2x*r2x + r2y*r2y + r2z*r2z)
	if r1 < 1e-12 || r2 < 1e-12 {
		return 0, 0, 0
	}
	dot1 := (r0x*r1x + r0y*r1y + r0z*r1z) / r1
	dot2 := (r0x*r2x + r0y*r2y + r0z*r2z) / r2
	fac := (dot1 - dot2) / (4.0 * math.Pi * denom)
	return cx * fac, cy * fac, cz * fac
}

// biotSavartSemiInf computes unit-circulation velocity induced at P by a semi-infinite
// vortex filament starting at A and extending along +X (wake direction (1, 0, 0)).
func biotSavartSemiInf(px, py, pz, ax, ay, az, rc2 float64) (vx, vy, vz float64) {
	rx, ry, rz := px-ax, py-ay, pz-az
	r := math.Sqrt(rx*rx + ry*ry + rz*rz)
	if r < 1e-12 {
		return 0, 0, 0
	}
	// u x r where u = (1, 0, 0) => (0, -rz, ry)
	// |u x r|^2 = ry^2 + rz^2
	d2 := ry*ry + rz*rz + rc2
	// Semi-infinite formula: (u x r) / (4*pi*d^2) * (1 + (u . r)/r)
	fac := (1.0 + rx/r) / (4.0 * math.Pi * d2)
	return 0, -rz * fac, ry * fac
}

// horseshoeVelocityDegenerate handles the rare zero-distance endpoint case out-of-line
// so horseshoeVelocityFused stays compact enough for compiler inlining.
func horseshoeVelocityDegenerate(r1x, r1y, r1z, r2x, r2y, r2z, r1sq, r2sq, rc2 float64) (vx, vy, vz float64) {
	if r1sq >= 1e-24 {
		r1 := math.Sqrt(r1sq)
		d2 := r1y*r1y + r1z*r1z + rc2
		fac := (1.0 + r1x/r1) * inv4Pi / d2
		vy += r1z * fac
		vz -= r1y * fac
	}
	if r2sq >= 1e-24 {
		r2 := math.Sqrt(r2sq)
		d2 := r2y*r2y + r2z*r2z + rc2
		fac := (1.0 + r2x/r2) * inv4Pi / d2
		vy -= r2z * fac
		vz += r2y * fac
	}
	return 0, vy, vz
}

// horseshoeVelocityFused computes unit-circulation induced velocity at P by horseshoe j
// (semi-inf +X -> A -> B -> semi-inf +X), reusing r1 = P-A, r2 = P-B, and their square roots
// across the bound segment and both trailing legs (2 sqrt calls instead of 4).
func horseshoeVelocityFused(px, py, pz, ax, ay, az, bx, by, bz, r0x, r0y, r0z, rc2, rc2r02 float64) (vx, vy, vz float64) {
	r1x, r1y, r1z := px-ax, py-ay, pz-az
	r2x, r2y, r2z := px-bx, py-by, pz-bz
	r1sq := r1x*r1x + r1y*r1y + r1z*r1z
	r2sq := r2x*r2x + r2y*r2y + r2z*r2z
	if r1sq < 1e-24 || r2sq < 1e-24 {
		return horseshoeVelocityDegenerate(r1x, r1y, r1z, r2x, r2y, r2z, r1sq, r2sq, rc2)
	}
	invR1 := 1.0 / math.Sqrt(r1sq)
	invR2 := 1.0 / math.Sqrt(r2sq)

	// Bound segment A -> B
	cx := r1y*r2z - r1z*r2y
	cy := r1z*r2x - r1x*r2z
	cz := r1x*r2y - r1y*r2x
	denom := cx*cx + cy*cy + cz*cz + rc2r02
	if denom >= 1e-24 {
		dot1 := (r0x*r1x + r0y*r1y + r0z*r1z) * invR1
		dot2 := (r0x*r2x + r0y*r2y + r0z*r2z) * invR2
		fac := (dot1 - dot2) * inv4Pi / denom
		vx = cx * fac
		vy = cy * fac
		vz = cz * fac
	}

	// Right trailing leg B -> +inf (+X)
	d2B := r2y*r2y + r2z*r2z + rc2
	facB := (1.0 + r2x*invR2) * inv4Pi / d2B
	vy -= r2z * facB
	vz += r2y * facB

	// Left trailing leg +inf -> A (negative of A -> +inf)
	d2A := r1y*r1y + r1z*r1z + rc2
	facA := (1.0 + r1x*invR1) * inv4Pi / d2A
	vy += r1z * facA
	vz -= r1y * facA

	return vx, vy, vz
}

// Solve runs the Level-2 3D VLM solver on mesh with optional batch derivative computation.
func Solve(ctx context.Context, mesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*Solution, error) {
	t0 := time.Now()
	s, release, err := newSolverPooled(ctx, mesh, cfg, needsAntisym(cfg), opts...)
	if err != nil {
		return nil, err
	}
	defer release()
	sol, err := s.SolveConfig(cfg)
	if err != nil {
		return nil, err
	}
	sol.Diag.ElapsedNs = time.Since(t0).Nanoseconds()
	return sol, nil
}

// buildRHSFast constructs the flow-tangency RHS vector in CAD frame (+X aft, +Y right, +Z up)
// directly into preallocated rhs using precomputed SoA panel normals and collocation offsets.
func buildRHSFast(mesh *aero.VLMMesh, soa *horseshoeSoA, fc *panelForceCache, rhs []float64, alpha, betaAng, pHat, qHat, rHat float64, ctrls [model.NumControlSlots]float64) {
	cosA, sinA := math.Cos(alpha), math.Sin(alpha)
	cosB, sinB := math.Cos(betaAng), math.Sin(betaAng)
	vxInf := cosA * cosB
	vyInf := -sinB
	vzInf := sinA * cosB

	hasRates := pHat != 0 || qHat != 0 || rHat != 0
	var ox, oy, oz float64
	if hasRates {
		bRef := math.Max(1e-3, mesh.Ref.BRef)
		cRef := math.Max(1e-3, mesh.Ref.CRef)
		ox = -2.0 * pHat / bRef
		oy = 2.0 * qHat / cRef
		oz = -2.0 * rHat / bRef
	}

	hasActiveCtrl := false
	if fc.hasAnyControl {
		for _, c := range ctrls {
			if c != 0 {
				hasActiveCtrl = true
				break
			}
		}
	}

	n := fc.n
	nx, ny, nz := soa.nx, soa.ny, soa.nz
	if !hasRates && !hasActiveCtrl {
		for i := 0; i < n; i++ {
			rhs[i] = -(vxInf*nx[i] + vyInf*ny[i] + vzInf*nz[i])
		}
		return
	}

	crx, cry, crz := fc.colRelX, fc.colRelY, fc.colRelZ
	slots := fc.ctrlSlot
	gains := fc.ctrlGain
	panels := mesh.Panels
	for i := 0; i < n; i++ {
		vx, vy, vz := vxInf, vyInf, vzInf
		if hasRates {
			rx, ry, rz := crx[i], cry[i], crz[i]
			vx -= oy*rz - oz*ry
			vy -= oz*rx - ox*rz
			vz -= ox*ry - oy*rx
		}
		nxi, nyi, nzi := nx[i], ny[i], nz[i]
		if hasActiveCtrl {
			slot := slots[i]
			if slot >= 0 && slot < model.NumControlSlots {
				delta := ctrls[slot] * gains[i]
				if delta != 0 {
					nVec := rotateRodrigues(math3d.Vec3{X: nxi, Y: nyi, Z: nzi}, panels[i].HingeAxis, delta)
					nxi, nyi, nzi = nVec.X, nVec.Y, nVec.Z
				}
			}
		}
		rhs[i] = -(vx*nxi + vy*nyi + vz*nzi)
	}
}

func rotateRodrigues(v, axis math3d.Vec3, angle float64) math3d.Vec3 {
	k := axis.Normalized()
	if k.NormSq() == 0 {
		return v
	}
	c, s := math.Cos(angle), math.Sin(angle)
	return v.Scale(c).Add(k.Cross(v).Scale(s)).Add(k.Scale(k.Dot(v) * (1.0 - c)))
}

// trefftzStrip holds precomputed Trefftz-plane strip geometry shared across base
// and derivative evaluations in a single Solve call.
type trefftzStrip struct {
	surf           int
	ay, az, by, bz float64
	my, mz         float64
	ny, nz         float64
	ds             float64
	chord          float64
}

type trefftzPlan struct {
	strips        []trefftzStrip
	panelStripIdx []int
}

func buildTrefftzPlan(mesh *aero.VLMMesh) trefftzPlan {
	n := len(mesh.Panels)
	panelStripIdx := make([]int, n)
	if n == 0 {
		return trefftzPlan{panelStripIdx: panelStripIdx}
	}

	// Fast dense flat-table path for small non-negative (SurfaceID, SpanIdx) keys
	// (avoids allocating and hashing a large Go map on every VLM solve).
	minSurf, maxSurf := mesh.Panels[0].SurfaceID, mesh.Panels[0].SurfaceID
	minSpan, maxSpan := mesh.Panels[0].SpanIdx, mesh.Panels[0].SpanIdx
	for i := 1; i < n; i++ {
		p := &mesh.Panels[i]
		if p.SurfaceID < minSurf {
			minSurf = p.SurfaceID
		} else if p.SurfaceID > maxSurf {
			maxSurf = p.SurfaceID
		}
		if p.SpanIdx < minSpan {
			minSpan = p.SpanIdx
		} else if p.SpanIdx > maxSpan {
			maxSpan = p.SpanIdx
		}
	}

	surfSpan := maxSurf - minSurf + 1
	spanSpan := maxSpan - minSpan + 1
	initCap := n / 4
	if initCap < 16 {
		initCap = 16
	}
	if initCap > n {
		initCap = n
	}

	if surfSpan > 0 && spanSpan > 0 && surfSpan <= 64 && spanSpan <= 512 && surfSpan*spanSpan <= 4096 {
		tableSize := surfSpan * spanSpan
		var stackTable [256]int
		var table []int
		if tableSize <= len(stackTable) {
			table = stackTable[:tableSize]
		} else {
			table = make([]int, tableSize)
		}
		for i := range table {
			table[i] = -1
		}
		strips := make([]trefftzStrip, 0, initCap)
		for i := range mesh.Panels {
			p := &mesh.Panels[i]
			slot := (p.SurfaceID-minSurf)*spanSpan + (p.SpanIdx - minSpan)
			idx := table[slot]
			if idx < 0 {
				ay, az := p.BoundA.Y, p.BoundA.Z
				by, bz := p.BoundB.Y, p.BoundB.Z
				dy, dz := by-ay, bz-az
				ds := math.Hypot(dy, dz)
				var ny, nz float64
				if ds >= 1e-12 {
					invDS := 1.0 / ds
					ny = -dz * invDS
					nz = dy * invDS
				}
				idx = len(strips)
				table[slot] = idx
				strips = append(strips, trefftzStrip{
					surf: p.SurfaceID,
					ay:   ay, az: az,
					by: by, bz: bz,
					my: 0.5 * (ay + by),
					mz: 0.5 * (az + bz),
					ny: ny, nz: nz,
					ds: ds,
				})
			}
			strips[idx].chord += p.Chord
			panelStripIdx[i] = idx
		}
		return trefftzPlan{
			strips:        strips,
			panelStripIdx: panelStripIdx,
		}
	}

	type stripKey struct{ surf, span int }
	stripIdx := make(map[stripKey]int, initCap)
	strips := make([]trefftzStrip, 0, initCap)
	for i := range mesh.Panels {
		p := &mesh.Panels[i]
		k := stripKey{p.SurfaceID, p.SpanIdx}
		idx, ok := stripIdx[k]
		if !ok {
			ay, az := p.BoundA.Y, p.BoundA.Z
			by, bz := p.BoundB.Y, p.BoundB.Z
			dy, dz := by-ay, bz-az
			ds := math.Hypot(dy, dz)
			var ny, nz float64
			if ds >= 1e-12 {
				invDS := 1.0 / ds
				ny = -dz * invDS
				nz = dy * invDS
			}
			idx = len(strips)
			stripIdx[k] = idx
			strips = append(strips, trefftzStrip{
				surf: p.SurfaceID,
				ay:   ay, az: az,
				by: by, bz: bz,
				my: 0.5 * (ay + by),
				mz: 0.5 * (az + bz),
				ny: ny, nz: nz,
				ds: ds,
			})
		}
		strips[idx].chord += p.Chord
		panelStripIdx[i] = idx
	}
	return trefftzPlan{
		strips:        strips,
		panelStripIdx: panelStripIdx,
	}
}

func integrateForcesFast(mesh *aero.VLMMesh, fc *panelForceCache, gamma []float64, alpha, betaAng, pHat, qHat, rHat float64, hasGround bool, zGround float64, dcp []float64, plan *trefftzPlan, stripGamma []float64, isPlanar, needTrefftz bool) (cl, cdiTrefftz, cdiNF, cy, cRoll, cPitch, cYaw, oswald float64, hinge [model.NumControlSlots]float64) {
	sRef := math.Max(1e-6, mesh.Ref.SRef)
	bRef := math.Max(1e-6, mesh.Ref.BRef)
	cRef := math.Max(1e-6, mesh.Ref.CRef)

	cosA, sinA := math.Cos(alpha), math.Sin(alpha)
	cosB, sinB := math.Cos(betaAng), math.Sin(betaAng)
	vxInf := cosA * cosB
	vyInf := -sinB
	vzInf := sinA * cosB
	hasRates := pHat != 0 || qHat != 0 || rHat != 0
	var ox, oy, oz float64
	if hasRates {
		ox = -2.0 * pHat / bRef
		oy = 2.0 * qHat / cRef
		oz = -2.0 * rHat / bRef
	}

	var fTotX, fTotY, fTotZ float64
	var mTotX, mTotY, mTotZ float64
	var ctrlArea [model.NumControlSlots]float64
	var ctrlChord [model.NumControlSlots]float64
	writeDCp := dcp != nil
	hasCtrl := fc.hasAnyControl

	n := fc.n
	lx, ly, lz := fc.lx, fc.ly, fc.lz
	rrx, rry, rrz := fc.rRelX, fc.rRelY, fc.rRelZ
	areas := fc.area
	chords := fc.chord
	slots := fc.ctrlSlot
	panels := mesh.Panels

	for i := 0; i < n; i++ {
		rx, ry, rz := rrx[i], rry[i], rrz[i]
		vx, vy, vz := vxInf, vyInf, vzInf
		if hasRates {
			vx -= oy*rz - oz*ry
			vy -= oz*rx - ox*rz
			vz -= ox*ry - oy*rx
		}
		gi := gamma[i]
		lxi, lyi, lzi := lx[i], ly[i], lz[i]
		fx := (vy*lzi - vz*lyi) * gi
		fy := (vz*lxi - vx*lzi) * gi
		fz := (vx*lyi - vy*lxi) * gi
		fTotX += fx
		fTotY += fy
		fTotZ += fz
		mTotX += ry*fz - rz*fy
		mTotY += rz*fx - rx*fz
		mTotZ += rx*fy - ry*fx
		if writeDCp {
			area := areas[i]
			if area > 1e-12 {
				val := 2.0 * math.Sqrt(fx*fx+fy*fy+fz*fz) / area
				if gi < 0 {
					val = -val
				}
				dcp[i] = val
			} else {
				dcp[i] = 0
			}
		}
		if hasCtrl {
			s := slots[i]
			if s >= 0 && s < model.NumControlSlots {
				p := &panels[i]
				hx := fc.midX[i] - p.HingePoint.X
				hy := fc.midY[i] - p.HingePoint.Y
				hz := fc.midZ[i] - p.HingePoint.Z
				cx := hy*fz - hz*fy
				cyh := hz*fx - hx*fz
				cz := hx*fy - hy*fx
				hinge[s] += cx*p.HingeAxis.X + cyh*p.HingeAxis.Y + cz*p.HingeAxis.Z
				area := areas[i]
				ctrlArea[s] += area
				ctrlChord[s] += chords[i] * area
			}
		}
	}

	vInf := math3d.Vec3{X: vxInf, Y: vyInf, Z: vzInf}
	eDrag := vInf.Normalized()
	eSide := math3d.Vec3{X: sinB, Y: cosB, Z: 0}
	eLift := eSide.Cross(eDrag).Normalized()
	if eLift.Z < 0 {
		eLift = eLift.Neg()
	}

	qS := 0.5 * sRef
	invQS := 1.0 / qS
	cl = (fTotX*eLift.X + fTotY*eLift.Y + fTotZ*eLift.Z) * invQS
	cdiNF = (fTotX*eDrag.X + fTotY*eDrag.Y + fTotZ*eDrag.Z) * invQS
	cy = (fTotX*eSide.X + fTotY*eSide.Y + fTotZ*eSide.Z) * invQS

	cRoll = -mTotX * invQS / bRef
	cPitch = mTotY * invQS / cRef
	cYaw = -mTotZ * invQS / bRef

	if hasCtrl {
		for s := 0; s < model.NumControlSlots; s++ {
			if ctrlArea[s] > 1e-9 {
				cBar := ctrlChord[s] / ctrlArea[s]
				if cBar > 1e-9 {
					hinge[s] /= (0.5 * ctrlArea[s] * cBar)
				} else {
					hinge[s] = 0
				}
			}
		}
	}

	if !needTrefftz {
		return
	}

	// Far-Field Trefftz-Plane Induced Drag Integration using precomputed strip topology.
	strips := plan.strips
	for i := range stripGamma {
		stripGamma[i] = 0
	}
	for i, g := range gamma {
		stripGamma[plan.panelStripIdx[i]] += g
	}

	var diTrefftz float64
	twoZG := 2.0 * zGround
	for k := range strips {
		sk := &strips[k]
		ds := sk.ds
		if ds < 1e-12 {
			continue
		}
		my, mz := sk.my, sk.mz
		ny, nz := sk.ny, sk.nz
		skSurf := sk.surf
		var wn float64
		for m := range strips {
			sm := &strips[m]
			gm := stripGamma[m]
			if gm == 0 {
				continue
			}
			core2 := 1e-12
			if skSurf != sm.surf {
				rc := 0.15 * math.Max(ds, sm.ds)
				core2 = math.Max(1e-6, rc*rc)
			}

			gmInv2Pi := gm * inv2Pi
			dyB, dzB := my-sm.by, mz-sm.bz
			gB := gmInv2Pi / (dyB*dyB + dzB*dzB + core2)
			vyB := -gB * dzB
			vzB := gB * dyB

			dyA, dzA := my-sm.ay, mz-sm.az
			gA := gmInv2Pi / (dyA*dyA + dzA*dzA + core2)
			vyA := gA * dzA
			vzA := -gA * dyA

			wn += (vyB+vyA)*ny + (vzB+vzA)*nz

			if hasGround {
				dzBi := mz - (twoZG - sm.bz)
				gBi := gmInv2Pi / (dyB*dyB + dzBi*dzBi + core2)
				vyBi := gBi * dzBi
				vzBi := -gBi * dyB

				dzAi := mz - (twoZG - sm.az)
				gAi := gmInv2Pi / (dyA*dyA + dzAi*dzAi + core2)
				vyAi := -gAi * dzAi
				vzAi := gAi * dyA

				wn += (vyBi+vyAi)*ny + (vzBi+vzAi)*nz
			}
		}
		diTrefftz += -0.5 * stripGamma[k] * wn * ds
	}
	cdiTrefftz = diTrefftz * invQS
	ar := (bRef * bRef) / sRef
	if cdiTrefftz > 1e-9 && ar > 0 {
		oswald = (cl * cl) / (math.Pi * ar * cdiTrefftz)
		if !hasGround && oswald > 1.0 && isPlanar {
			oswald = 1.0
			cdiTrefftz = (cl * cl) / (math.Pi * ar * oswald)
		}
	}
	return
}

// isPlanarMesh reports whether the primary lifting surface lies within 5% of span in Z
// (no significant dihedral/winglets/biplane vertical stagger). Vertical fins (|Normal.Z| <= 0.5)
// and secondary empennage surfaces (e.g. low horizontal tail behind a high wing, or V-tail)
// do not defeat Munk's e <= 1.0 bound for a planar main wing.
func isPlanarMesh(mesh *aero.VLMMesh, bRef float64) bool {
	if len(mesh.Panels) == 0 {
		return true
	}
	type surfExt struct {
		area       float64
		zMin, zMax float64
		init       bool
	}
	surfs := make(map[int]surfExt, 4)
	for _, p := range mesh.Panels {
		absNZ := math.Abs(p.Normal.Z)
		if absNZ <= 0.5 {
			continue
		}
		se := surfs[p.SurfaceID]
		se.area += p.Area * absNZ
		za, zb := p.BoundA.Z, p.BoundB.Z
		if !se.init {
			se.zMin, se.zMax = za, za
			se.init = true
		} else if za < se.zMin {
			se.zMin = za
		} else if za > se.zMax {
			se.zMax = za
		}
		if zb < se.zMin {
			se.zMin = zb
		} else if zb > se.zMax {
			se.zMax = zb
		}
		surfs[p.SurfaceID] = se
	}
	var primary surfExt
	var hasPrimary bool
	for _, se := range surfs {
		if !hasPrimary || se.area > primary.area {
			primary = se
			hasPrimary = true
		}
	}
	if !hasPrimary || !primary.init {
		return true
	}
	// If multiple surfaces carry substantial lifting area (> 40% of primary, e.g. biplane),
	// check combined Z-extent across those main lifting surfaces.
	zMin, zMax := primary.zMin, primary.zMax
	for _, se := range surfs {
		if se.area >= 0.40*primary.area {
			if se.zMin < zMin {
				zMin = se.zMin
			}
			if se.zMax > zMax {
				zMax = se.zMax
			}
		}
	}
	return (zMax - zMin) <= 0.10*math.Max(bRef, 1.0)
}

func extractSpanLoadFromPlan(mesh *aero.VLMMesh, plan *trefftzPlan, gamma []float64) aero.SpanLoad {
	ns := len(plan.strips)
	slab := make([]float64, 4*ns)
	sl := aero.SpanLoad{
		SurfaceID: mesh.Name,
		Y:         slab[0*ns : 1*ns],
		Chord:     slab[1*ns : 2*ns],
		Cl:        slab[2*ns : 3*ns],
		Gamma:     slab[3*ns : 4*ns],
	}
	for i, g := range gamma {
		sl.Gamma[plan.panelStripIdx[i]] += g
	}
	for i := range plan.strips {
		st := &plan.strips[i]
		sl.Y[i] = st.my
		sl.Chord[i] = st.chord
		if st.chord > 1e-9 {
			sl.Cl[i] = 2.0 * sl.Gamma[i] / st.chord
		}
	}
	return sl
}

// BuildPlanformMesh constructs a clean VLM mesh for a symmetric wing planform
// defined by chord(eta) and xLE(eta) for |eta| = |2y/b| in [0, 1].
// Useful for both standalone parametric studies and V&V benchmarks (elliptic, rectangular, swept).
func BuildPlanformMesh(name string, span float64, nSpanHalf, nChord int, chordFn, xLEFn func(eta float64) float64) *aero.VLMMesh {
	if math.IsNaN(span) || math.IsInf(span, 0) || span <= 0 || nSpanHalf < 1 || nChord < 1 || chordFn == nil || xLEFn == nil {
		return &aero.VLMMesh{Name: name}
	}
	// Cosine spanwise spacing from -b/2 to +b/2
	nSpan := 2 * nSpanHalf
	yNodes := make([]float64, nSpan+1)
	for j := 0; j <= nSpan; j++ {
		theta := math.Pi * float64(j) / float64(nSpan)
		yNodes[j] = -0.5 * span * math.Cos(theta) // -b/2 -> +b/2
	}

	panels := make([]aero.VLMPanel, 0, nSpan*nChord)
	var sRef, macNum float64

	for j := 0; j < nSpan; j++ {
		y0, y1 := yNodes[j], yNodes[j+1]
		eta0 := math.Abs(2.0 * y0 / span)
		eta1 := math.Abs(2.0 * y1 / span)
		c0, c1 := chordFn(eta0), chordFn(eta1)
		x0, x1 := xLEFn(eta0), xLEFn(eta1)
		if math.IsNaN(c0) || math.IsInf(c0, 0) || c0 < 0 {
			c0 = 0
		}
		if math.IsNaN(c1) || math.IsInf(c1, 0) || c1 < 0 {
			c1 = 0
		}
		if math.IsNaN(x0) || math.IsInf(x0, 0) {
			x0 = 0
		}
		if math.IsNaN(x1) || math.IsInf(x1, 0) {
			x1 = 0
		}
		dy := y1 - y0
		stripArea := 0.5 * (c0 + c1) * dy
		if stripArea <= 1e-12 {
			continue
		}
		sRef += stripArea
		macNum += (c0*c0 + c0*c1 + c1*c1) * dy / 3.0

		for i := 0; i < nChord; i++ {
			f0 := float64(i) / float64(nChord)
			f1 := float64(i+1) / float64(nChord)
			p0 := math3d.Vec3{X: x0 + f0*c0, Y: y0, Z: 0}
			p1 := math3d.Vec3{X: x1 + f0*c1, Y: y1, Z: 0}
			p2 := math3d.Vec3{X: x1 + f1*c1, Y: y1, Z: 0}
			p3 := math3d.Vec3{X: x0 + f1*c0, Y: y0, Z: 0}

			bA := p0.Lerp(p3, 0.25)
			bB := p1.Lerp(p2, 0.25)
			cA := p0.Lerp(p3, 0.75)
			cB := p1.Lerp(p2, 0.75)
			col := cA.Lerp(cB, 0.5)

			cLoc := 0.5 * ((f1-f0)*c0 + (f1-f0)*c1)
			panels = append(panels, aero.VLMPanel{
				SurfaceID:      0,
				SpanIdx:        j,
				ChordIdx:       i,
				P0:             p0,
				P1:             p1,
				P2:             p2,
				P3:             p3,
				BoundA:         bA,
				BoundB:         bB,
				Collocation:    col,
				Normal:         math3d.Vec3{X: 0, Y: 0, Z: 1},
				Area:           cLoc * dy,
				Chord:          cLoc,
				Span:           dy,
				ControlSlot:    -1,
				IsTrailingEdge: i == nChord-1,
			})
		}
	}
	cMAC := macNum / math.Max(1e-9, sRef)
	return &aero.VLMMesh{
		Name: name,
		Ref: aero.RefGeometry{
			SRef:   sRef,
			BRef:   span,
			CRef:   cMAC,
			MRCCAD: math3d.Vec3{X: 0.25 * cMAC, Y: 0, Z: 0},
		},
		Panels:    panels,
		NumStrips: nSpan,
	}
}
