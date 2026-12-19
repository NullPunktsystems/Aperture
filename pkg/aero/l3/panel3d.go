// Package l3 implements Aperture's Level 3 3D thick-body Morino / Katz-Plotkin
// Dirichlet internal-potential source-doublet panel solver on watertight
// pkg/geom/mesh.PanelMesh surfaces, with Morino Kutta wake shedding, surface
// gradient velocity/Cp recovery, Karman-Tsien compressibility, and zero-copy
// export to aero.AeroFieldMesh.
package l3

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// Config configures a Level-3 3D source-doublet panel solve.
type Config struct {
	Mach      float64
	Alpha     float64 // [rad]
	Beta      float64 // [rad]
	Re        float64 // Reference Reynolds number for Cf estimate
	Atmo      atmo.AtmoState
	Ref       aero.RefGeometry
	UseGMRES  bool    // Automatically enabled for N > 1200
	GMRESTol  float64 // Default 1e-6
}

// Solution holds full 3D thick-body panel results, per-panel fields, and viz buffers.
type Solution struct {
	CL, CDp, CY, Cl, Cm, Cn float64
	Mu                      []float64 // Solved doublet strengths per face
	Sigma                   []float64 // Source strengths per face
	Cp                      []float64 // Surface pressure coefficient per face
	Cf                      []float64 // Estimated skin friction per face
	MachLocal               []float64 // Local surface Mach number per face
	FieldMesh               *aero.AeroFieldMesh
	Diag                    model.SolverDiagnostics
}

// Solve executes the 3D Morino source-doublet panel method on watertight pm.
func Solve(ctx context.Context, pm *mesh.PanelMesh, cfg Config, opts ...aero.SolveOption) (*Solution, error) {
	t0 := time.Now()
	if pm == nil || len(pm.Faces) == 0 {
		return nil, errors.New("l3: empty PanelMesh")
	}
	for _, v := range [11]float64{
		cfg.Mach, cfg.Alpha, cfg.Beta, cfg.Re, cfg.GMRESTol,
		cfg.Ref.SRef, cfg.Ref.BRef, cfg.Ref.CRef,
		cfg.Ref.MRCCAD.X, cfg.Ref.MRCCAD.Y, cfg.Ref.MRCCAD.Z,
	} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, errors.New("l3: non-finite aerodynamic input parameter")
		}
	}
	o := aero.ApplyOptions(opts)
	n := len(pm.Faces)
	nv := uint32(len(pm.Vertices))
	if nv == 0 || len(pm.FaceIsTri) < n || len(pm.Areas) < n || len(pm.Normals) < n {
		return nil, errors.New("l3: malformed PanelMesh buffers")
	}
	for i, f := range pm.Faces {
		lim := 4
		if pm.FaceIsTri[i] {
			lim = 3
		}
		for k := 0; k < lim; k++ {
			if f[k] >= nv {
				return nil, errors.New("l3: PanelMesh face vertex index out of bounds")
			}
		}
	}

	// Freestream unit velocity in CAD frame (+X aft, +Y right, +Z up)
	vInf := math3d.Vec3{
		X: math.Cos(cfg.Alpha) * math.Cos(cfg.Beta),
		Y: -math.Sin(cfg.Beta),
		Z: math.Sin(cfg.Alpha) * math.Cos(cfg.Beta),
	}

	wb := l3BufPool.Get().(*l3WorkBuf)
	defer l3BufPool.Put(wb)

	// Precompute panel SoA (centroids, normals, Gauss quadrature points) and known sources sigma_j = -V_inf . n_j.
	soa, sigma := buildPanelSoA(pm, vInf, wb)
	wakes := precomputeWakeEdges(pm, vInf)

	// Solve C * mu = rhs:
	// Use exact Y-symmetry block reduction when the mesh is Y-symmetric and wakes
	// preserve Y-symmetry (beta == 0 or no wakes), otherwise use the general path.
	var mu []float64
	var condEst float64
	var iters int
	var finalRes float64

	var symPlan *l3SymPlan
	if !cfg.UseGMRES && n <= 1200 && (math.Abs(cfg.Beta) < 1e-12 || len(wakes) == 0) {
		symPlan = detectL3YSymmetry(pm, &soa, wakes, wb)
	}

	if symPlan != nil {
		isPureSym := math.Abs(cfg.Beta) < 1e-12
		var serr error
		mu, condEst, serr = solveL3Sym(ctx, &soa, sigma, wakes, symPlan, isPureSym, o.MaxWorkers, wb)
		if serr != nil {
			return nil, serr
		}
		iters = 1
	} else {
		var C, rhs []float64
		if !cfg.UseGMRES && n <= 1200 {
			wb.cSym = growFloat64(wb.cSym, n*n)
			wb.rhsSym = growFloat64(wb.rhsSym, n)
			C = wb.cSym
			rhs = wb.rhsSym
		} else {
			C = make([]float64, n*n)
			rhs = make([]float64, n)
		}

		cx, cy, cz := soa.cx, soa.cy, soa.cz
		nx, ny, nz := soa.nx, soa.ny, soa.nz
		area, areaInv4Pi, nearR2, bii := soa.area, soa.areaInv4Pi, soa.nearR2, soa.bii

		linalg.ParallelFor(ctx, 0, n, o.MaxWorkers, func(iStart, iEnd int) {
			for i := iStart; i < iEnd; i++ {
				px, py, pz := cx[i], cy[i], cz[i]
				pi := math3d.Vec3{X: px, Y: py, Z: pz}
				row := C[i*n : (i+1)*n]
				var biSigma float64
				for j := 0; j < n; j++ {
					var cij, bij float64
					if i == j {
						cij, bij = -0.5, bii[j]
					} else if area[j] >= 1e-14 {
						rx := px - cx[j]
						ry := py - cy[j]
						rz := pz - cz[j]
						r2 := rx*rx + ry*ry + rz*rz
						if r2 > nearR2[j] {
							invR := 1.0 / math.Sqrt(r2)
							a4p := areaInv4Pi[j]
							cij = a4p * (rx*nx[j] + ry*ny[j] + rz*nz[j]) * (invR * invR * invR)
							bij = -a4p * invR
						} else if r2 >= 1e-24 {
							cij, bij = panelPairNearField(px, py, pz, &soa, j)
						}
					}
					row[j] = cij
					biSigma += bij * sigma[j]
				}
				for w := range wakes {
					we := &wakes[w]
					wInf := wakeEdgeInfluence(pi, we)
					row[we.faceUpper] += wInf
					row[we.faceLower] -= wInf
				}
				rhs[i] = -biSigma
			}
		})
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}

		if !cfg.UseGMRES && n <= 1200 {
			lu, err := linalg.FactorLUInPlace(n, C)
			if err != nil {
				return nil, err
			}
			mu = make([]float64, n)
			lu.SolveInto(rhs, mu)
			condEst = lu.CondEst
			iters = 1
		} else {
			diagInv := make([]float64, n)
			for i := 0; i < n; i++ {
				if math.Abs(C[i*n+i]) > 1e-12 {
					diagInv[i] = 1.0 / C[i*n+i]
				} else {
					diagInv[i] = 1.0
				}
			}
			tol := cfg.GMRESTol
			if tol <= 0 {
				tol = 1e-6
			}
			matvec := func(x, y []float64) {
				linalg.ParallelFor(ctx, 0, n, o.MaxWorkers, func(iS, iE int) {
					for i := iS; i < iE; i++ {
						row := C[i*n:]
						var s float64
						for j := 0; j < n; j++ {
							s += row[j] * x[j]
						}
						y[i] = s
					}
				})
			}
			gres, err := linalg.GMRES(ctx, n, matvec, rhs, diagInv, 40, 200, tol)
			if err != nil {
				return nil, err
			}
			mu = gres.X
			iters = gres.Iterations
			finalRes = gres.Residual
		}
	}

	// Build 1-ring face adjacency in CSR format for weighted least-squares surface gradient grad_s(mu)
	adj := buildFaceAdjacencyCSR(pm, wb)

	mach := cfg.Mach
	if mach < 0 {
		mach = 0
	}
	betaKT := math.Sqrt(math.Max(0.1, 1.0-math.Min(0.85, mach)*math.Min(0.85, mach)))
	ktFac := (math.Min(0.85, mach) * math.Min(0.85, mach)) / (1.0 + betaKT)
	reRef := cfg.Re
	if reRef <= 0 {
		reRef = 5e6
	}
	cfBase, _ := l0.EckertSkinFriction(reRef, mach, math.Max(1.0, cfg.Ref.CRef), 6.3e-6, 0.1)

	outSlab := make([]float64, 3*n)
	cp := outSlab[0:n]
	cf := outSlab[n : 2*n]
	machLoc := outSlab[2*n : 3*n]

	var sumArea float64
	for i := 0; i < n; i++ {
		sumArea += pm.Areas[i]
	}
	avgArea := sumArea / math.Max(1.0, float64(n))

	var fTot, mTot math3d.Vec3
	for i := 0; i < n; i++ {
		ni := pm.Normals[i]
		// Local tangent orthonormal basis (e1, e2) on panel i
		refAxis := math3d.Vec3{X: 1, Y: 0, Z: 0}
		if math.Abs(ni.Dot(refAxis)) > 0.9 {
			refAxis = math3d.Vec3{X: 0, Y: 1, Z: 0}
		}
		e1 := refAxis.Sub(ni.Scale(refAxis.Dot(ni))).Normalized()
		e2 := ni.Cross(e1).Normalized()

		// Weighted least-squares fit of d(mu) = g1*du + g2*dv over smooth 1-ring neighbors.
		// On tiny ear-clipped wingtip end-cap triangles (area << avgArea), skip sub-millimeter
		// sliver centroid pairs so piecewise-constant doublet truncation noise is not amplified by 1/d.
		minD2 := 1e-14
		if pm.FaceIsTri[i] && pm.Areas[i] < 0.01*avgArea {
			minD2 = math.Max(minD2, 0.01*avgArea)
		}
		var s11, s12, s22, b1, b2 float64
		ci := math3d.Vec3{X: soa.cx[i], Y: soa.cy[i], Z: soa.cz[i]}
		for _, nb := range adj.data[adj.off[i]:adj.off[i+1]] {
			if ni.Dot(pm.Normals[nb]) < 0.25 {
				continue // Do not differentiate across sharp TE or crease
			}
			dr := math3d.Vec3{X: soa.cx[nb] - ci.X, Y: soa.cy[nb] - ci.Y, Z: soa.cz[nb] - ci.Z}
			du := dr.Dot(e1)
			dv := dr.Dot(e2)
			d2 := du*du + dv*dv
			if d2 < minD2 {
				continue
			}
			w := 1.0 / d2
			dmu := mu[nb] - mu[i]
			s11 += w * du * du
			s12 += w * du * dv
			s22 += w * dv * dv
			b1 += w * du * dmu
			b2 += w * dv * dmu
		}
		var g1, g2 float64
		det := s11*s22 - s12*s12
		tr := s11 + s22
		if det > 0.02*tr*tr && tr > 1e-12 {
			g1 = (s22*b1 - s12*b2) / det
			g2 = (s11*b2 - s12*b1) / det
		} else if tr > 1e-12 {
			// Rank-1 pseudoinverse fallback when 1-ring smooth neighbors are collinear.
			invTr2 := 1.0 / (tr * tr)
			g1 = (s11*b1 + s12*b2) * invTr2
			g2 = (s12*b1 + s22*b2) * invTr2
		}
		// Total exterior surface potential Phi = Phi_inf + (-mu) or +mu depending on jump sign:
		// Since external limit minus internal limit (0) = +mu (with C_ii = -0.5 for internal limit),
		// V_t = V_inf_t - grad_s(mu) (Wait: for sphere, mu = -0.5*V_inf*R*cos(theta) => grad_s(-mu) = +0.5*V_inf*sin(theta)
		// => total V_t = 1.5*V_inf*sin(theta)! Let's use V_t = V_inf_t - grad_s(mu) where mu_sphere = +0.5*R*cos(theta)
		// Check: at nose (x=-R, n=(-1,0,0)), sigma = -V_inf.n = +1 => rhs = +0.5 > 0 => C*mu = rhs with C ~ -1 => mu < 0!
		// So at nose mu < 0, at tail mu > 0 => d(mu)/ds > 0 along flow (+X) => V_t = V_inf_t + grad_s(mu) increases speed to 1.5*V_inf!
		gradS := e1.Scale(g1).Add(e2.Scale(g2))
		vInfT := vInf.Sub(ni.Scale(vInf.Dot(ni)))
		vTot := vInfT.Add(gradS)
		q2 := vTot.NormSq()
		cpInc := 1.0 - q2
		if mach > 1e-3 && mach < 0.85 {
			den := betaKT + 0.5*ktFac*cpInc
			if den < 0.15 {
				den = 0.15
			}
			cp[i] = cpInc / den
		} else {
			cp[i] = cpInc
		}
		cf[i] = cfBase * math.Sqrt(math.Max(0.1, q2))
		machLoc[i] = mach * math.Sqrt(math.Max(0, q2))

		// Pressure force on panel: F_i = -Cp_i * A_i * n_i (normalized by q_inf)
		fi := ni.Scale(-cp[i] * pm.Areas[i])
		fTot = fTot.Add(fi)
		mTot = mTot.Add(ci.Sub(cfg.Ref.MRCCAD).Cross(fi))
	}

	sRef := math.Max(1e-6, cfg.Ref.SRef)
	bRef := math.Max(1e-6, cfg.Ref.BRef)
	cRef := math.Max(1e-6, cfg.Ref.CRef)
	eDrag := vInf.Normalized()
	eSide := math3d.Vec3{X: math.Sin(cfg.Beta), Y: math.Cos(cfg.Beta), Z: 0}
	eLift := eSide.Cross(eDrag).Normalized()
	if eLift.Z < 0 {
		eLift = eLift.Neg()
	}

	// Build flat []float32 SoA AeroFieldMesh for pkg/render/gpu & pkg/render/swrast
	field := buildAeroFieldMesh(pm, cp, cf, mu, machLoc, cfg, wb)

	return &Solution{
		CL:        fTot.Dot(eLift) / sRef,
		CDp:       fTot.Dot(eDrag) / sRef,
		CY:        fTot.Dot(eSide) / sRef,
		Cl:        -mTot.X / (sRef * bRef),
		Cm:        mTot.Y / (sRef * cRef),
		Cn:        -mTot.Z / (sRef * bRef),
		Mu:        mu,
		Sigma:     sigma,
		Cp:        cp,
		Cf:        cf,
		MachLocal: machLoc,
		FieldMesh: field,
		Diag: model.SolverDiagnostics{
			Converged:     true,
			Iterations:    iters,
			FinalResidual: finalRes,
			CondEst:       condEst,
			ElapsedNs:     time.Since(t0).Nanoseconds(),
		},
	}, nil
}

func triSolidAngle(pi, a, b, c math3d.Vec3) float64 {
	r0 := a.Sub(pi)
	r1 := b.Sub(pi)
	r2 := c.Sub(pi)
	l0 := r0.Norm()
	l1 := r1.Norm()
	l2 := r2.Norm()
	if l0 < 1e-12 || l1 < 1e-12 || l2 < 1e-12 {
		return 0
	}
	num := r0.Dot(r1.Cross(r2))
	den := l0*l1*l2 + r0.Dot(r1)*l2 + r1.Dot(r2)*l0 + r2.Dot(r0)*l1
	return 2.0 * math.Atan2(num, den)
}

func buildAeroFieldMesh(pm *mesh.PanelMesh, cp, cf, mu, machLoc []float64, cfg Config, wb *l3WorkBuf) *aero.AeroFieldMesh {
	nv := len(pm.Vertices)
	nf := len(pm.Faces)

	// Build crease-split render buffers directly using the vertex->face CSR
	// already computed in wb.vDeg / wb.vFaces by buildFaceAdjacencyCSR.
	const creaseAngleDeg = 42.0
	cosCrease := math.Cos(creaseAngleDeg * math.Pi / 180.0)

	var vDeg, vFaces []int
	var emitHead, emitNext []int
	var emitOut []uint32
	var emitNrm []math3d.Vec3
	var fieldSlab []float64
	if wb != nil && len(wb.vDeg) >= nv+1 {
		vDeg = wb.vDeg
		vFaces = wb.vFaces
		wb.emitHead = growInt(wb.emitHead, nv)
		for i := 0; i < nv; i++ {
			wb.emitHead[i] = -1
		}
		wb.emitNext = wb.emitNext[:0]
		wb.emitOut = wb.emitOut[:0]
		wb.emitNrm = wb.emitNrm[:0]
		emitHead = wb.emitHead
		emitNext = wb.emitNext
		emitOut = wb.emitOut
		emitNrm = wb.emitNrm
		wb.fieldSlab = growFloat64(wb.fieldSlab, 5*nv)
		clear(wb.fieldSlab)
		fieldSlab = wb.fieldSlab
	} else {
		rb := pm.ToRenderBuffers()
		fieldSlab = make([]float64, 5*nv)
		return finalizeAeroFieldMesh(pm, rb.Positions, rb.Normals, rb.Indices, rb.PanelID, cp, cf, mu, machLoc, cfg, fieldSlab)
	}

	pos := make([]float32, 0, nv*3)
	nrm := make([]float32, 0, nv*3)
	indices := make([]uint32, 0, nf*6)
	panelID := make([]uint32, 0, nf*2)

	verts := pm.Vertices
	normals := pm.Normals
	areas := pm.Areas
	isTri := pm.FaceIsTri

	emitCorner := func(v uint32, fi int) uint32 {
		fn := normals[fi]
		var ax, ay, az float64
		for idx := vDeg[v]; idx < vDeg[v+1]; idx++ {
			nb := vFaces[idx]
			nbN := normals[nb]
			if fn.X*nbN.X+fn.Y*nbN.Y+fn.Z*nbN.Z >= cosCrease {
				w := areas[nb]
				if w > 1e-12 {
					ax += nbN.X * w
					ay += nbN.Y * w
					az += nbN.Z * w
				}
			}
		}
		sn := math3d.Vec3{X: ax, Y: ay, Z: az}.Normalized()
		if sn.NormSq() == 0 {
			sn = fn
		}
		for cur := emitHead[v]; cur >= 0; cur = emitNext[cur] {
			en := emitNrm[cur]
			if en.X*sn.X+en.Y*sn.Y+en.Z*sn.Z > 0.9999 {
				return emitOut[cur]
			}
		}
		outIdx := uint32(len(pos) / 3)
		p := verts[v]
		pos = append(pos, float32(p.X), float32(p.Y), float32(p.Z))
		nrm = append(nrm, float32(sn.X), float32(sn.Y), float32(sn.Z))
		nodeIdx := len(emitOut)
		emitOut = append(emitOut, outIdx)
		emitNrm = append(emitNrm, sn)
		emitNext = append(emitNext, emitHead[v])
		emitHead[v] = nodeIdx
		return outIdx
	}

	for fi, f := range pm.Faces {
		o0 := emitCorner(f[0], fi)
		o1 := emitCorner(f[1], fi)
		o2 := emitCorner(f[2], fi)
		indices = append(indices, o0, o1, o2)
		panelID = append(panelID, uint32(fi))
		if !isTri[fi] {
			o3 := emitCorner(f[3], fi)
			indices = append(indices, o0, o2, o3)
			panelID = append(panelID, uint32(fi))
		}
	}

	wb.emitNext = emitNext
	wb.emitOut = emitOut
	wb.emitNrm = emitNrm

	return finalizeAeroFieldMesh(pm, pos, nrm, indices, panelID, cp, cf, mu, machLoc, cfg, fieldSlab)
}

func finalizeAeroFieldMesh(
	pm *mesh.PanelMesh,
	pos, nrm []float32,
	indices, panelID []uint32,
	cp, cf, mu, machLoc []float64,
	cfg Config,
	fieldSlab []float64,
) *aero.AeroFieldMesh {
	nv := len(pm.Vertices)
	cpV := fieldSlab[0*nv : 1*nv]
	cfV := fieldSlab[1*nv : 2*nv]
	muV := fieldSlab[2*nv : 3*nv]
	mV := fieldSlab[3*nv : 4*nv]
	cnt := fieldSlab[4*nv : 5*nv]

	for i, f := range pm.Faces {
		lim := 4
		if pm.FaceIsTri[i] {
			lim = 3
		}
		cpi, cfi, mui, mli := cp[i], cf[i], mu[i], machLoc[i]
		for k := 0; k < lim; k++ {
			v := f[k]
			cpV[v] += cpi
			cfV[v] += cfi
			muV[v] += mui
			mV[v] += mli
			cnt[v]++
		}
	}

	f32Slab := make([]float32, 4*nv)
	out := &aero.AeroFieldMesh{
		Positions: pos,
		Normals:   nrm,
		Indices:   indices,
		PanelID:   panelID,
		Cp:        f32Slab[0*nv : 1*nv],
		Cf:        f32Slab[1*nv : 2*nv],
		Gamma:     f32Slab[2*nv : 3*nv],
		MachLocal: f32Slab[3*nv : 4*nv],
	}
	var heat []float32
	if cfg.Mach > 1.2 && cfg.Atmo.T > 0 {
		heat = make([]float32, nv)
	}
	for v := 0; v < nv; v++ {
		if cnt[v] > 0 {
			inv := 1.0 / cnt[v]
			out.Cp[v] = float32(cpV[v] * inv)
			out.Cf[v] = float32(cfV[v] * inv)
			out.Gamma[v] = float32(muV[v] * inv)
			ml := mV[v] * inv
			out.MachLocal[v] = float32(ml)
			if heat != nil {
				ue := ml * cfg.Atmo.SpeedOfSound
				heat[v] = float32(highspeed.SupersonicHeatFlux(cfg.Mach, ue, cfV[v]*inv, 320.0, cfg.Atmo))
			}
		}
	}
	out.HeatFlux = heat
	return out
}
