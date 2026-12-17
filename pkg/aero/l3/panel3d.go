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
	for _, v := range []float64{cfg.Mach, cfg.Alpha, cfg.Beta, cfg.Re, cfg.GMRESTol} {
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

	// Precompute panel centroids, characteristic diameters, and known sources sigma_j = -V_inf . n_j
	centroids := make([]math3d.Vec3, n)
	diams := make([]float64, n)
	sigma := make([]float64, n)
	for i, f := range pm.Faces {
		var c math3d.Vec3
		if pm.FaceIsTri[i] {
			c = pm.Vertices[f[0]].Add(pm.Vertices[f[1]]).Add(pm.Vertices[f[2]]).Scale(1.0 / 3.0)
		} else {
			c = pm.Vertices[f[0]].Add(pm.Vertices[f[1]]).Add(pm.Vertices[f[2]]).Add(pm.Vertices[f[3]]).Scale(0.25)
		}
		centroids[i] = c
		diams[i] = math.Sqrt(math.Max(1e-12, pm.Areas[i]))
		sigma[i] = -vInf.Dot(pm.Normals[i])
	}

	// Assemble doublet influence matrix C and RHS = -B * sigma in parallel
	// Dirichlet internal potential condition (just inside body):
	//   sum_j C_ij * mu_j + sum_k W_ik * (mu_upper(k) - mu_lower(k)) = -sum_j B_ij * sigma_j
	// With outward normal n_j:
	//   B_ij = -(1/(4*pi)) * int_{S_j} (1/r) dS
	//   C_ij =  (1/(4*pi)) * int_{S_j} (n_j . (r_i - r')) / r^3 dS,  C_ii = +0.5 (internal limit)
	// Wait: let's verify sign of C_ii for internal Dirichlet limit!
	// External potential: phi(P) = -(1/4pi) int sigma/r dS + (1/4pi) int mu * d(1/r)/dn' dS
	// where d(1/r)/dn' = +(r_P - r') . n' / r^3.
	// As P approaches S from INSIDE (along -n): solid angle jump gives -mu/2!
	// Specifically, for a closed sphere with mu = const, int (r_P - r').n'/r^3 dS = -4*pi (for P inside)
	// so (1/4pi)*int = -1.0, and the off-diagonal sum approaches -0.5 while the self-panel jump is -0.5
	// (total = -1.0 for P inside, 0 for P outside)!
	// Check: with C_ii = -0.5 and off-diagonal C_ij = (1/4pi) * ((r_i - r_j).n_j / r^3) * A_j:
	// For a sphere, r_i - r_j points INWARD relative to outward normal n_j, so (r_i - r_j).n_j < 0!
	// Thus off-diagonal sum = -0.5, plus C_ii = -0.5 => total = -1.0! Exact!
	// And B_ij = -(1/4pi) * A_j / r_ij < 0, so RHS_i = -sum_j B_ij * sigma_j = +(1/4pi) * sum_j (A_j / r_ij) * sigma_j.
	C := make([]float64, n*n)
	rhs := make([]float64, n)
	const inv4Pi = 1.0 / (4.0 * math.Pi)

	linalg.ParallelFor(ctx, 0, n, o.MaxWorkers, func(iStart, iEnd int) {
		for i := iStart; i < iEnd; i++ {
			pi := centroids[i]
			row := C[i*n:]
			var biSigma float64
			for j := 0; j < n; j++ {
				aj := pm.Areas[j]
				if i == j {
					// Self-panel exact circular-disk analytical limit:
					// C_ii = -0.5 (internal Dirichlet), B_ii = -(1/(4*pi)) * 2*pi*R = -0.5*sqrt(A/pi)
					row[j] = -0.5
					if aj >= 1e-14 {
						bii := -0.5 * math.Sqrt(aj/math.Pi)
						biSigma += bii * sigma[j]
					}
					continue
				}
				if aj < 1e-14 {
					continue
				}
				pj := centroids[j]
				rx, ry, rz := pi.X-pj.X, pi.Y-pj.Y, pi.Z-pj.Z
				r2 := rx*rx + ry*ry + rz*rz
				r := math.Sqrt(r2)
				if r < 1e-12 {
					continue
				}
				if r > 3.5*diams[j] {
					// Far-field multipole point source & point doublet
					nj := pm.Normals[j]
					rdotn := rx*nj.X + ry*nj.Y + rz*nj.Z
					row[j] = inv4Pi * aj * rdotn / (r2 * r)
					bij := -inv4Pi * aj / r
					biSigma += bij * sigma[j]
				} else {
					// Near-field 4-point (quad) or 3-point (tri) centroid-subdivision quadrature
					cij, bij := nearFieldInfluence(pi, pm, j)
					row[j] = cij
					biSigma += bij * sigma[j]
				}
			}

			// Morino Kutta wake sheets from sharp TEEdges: mu_W = mu_upper - mu_lower
			for _, te := range pm.TEEdges {
				if int(te.FaceUpper) >= n || int(te.FaceLower) >= n || te.FaceUpper == te.FaceLower || te.V0 >= nv || te.V1 >= nv {
					continue
				}
				upDir := pm.Normals[te.FaceUpper].Sub(pm.Normals[te.FaceLower])
				wInf := wakeStripDoubletInfluence(pi, pm.Vertices[te.V0], pm.Vertices[te.V1], vInf, upDir)
				row[te.FaceUpper] += wInf
				row[te.FaceLower] -= wInf
			}

			rhs[i] = -biSigma
		}
	})
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// Solve C * mu = rhs (Dense LU for N <= 1200, restarted GMRES for larger meshes)
	var mu []float64
	var condEst float64
	var iters int
	var finalRes float64

	if !cfg.UseGMRES && n <= 1200 {
		lu, err := linalg.FactorLU(n, C)
		if err != nil {
			return nil, err
		}
		mu, err = lu.Solve(rhs)
		if err != nil {
			return nil, err
		}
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

	// Build 1-ring face adjacency for weighted least-squares surface gradient grad_s(mu)
	adj := buildFaceAdjacency(pm)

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

	cp := make([]float64, n)
	cf := make([]float64, n)
	machLoc := make([]float64, n)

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
		for _, nb := range adj[i] {
			if ni.Dot(pm.Normals[nb]) < 0.25 {
				continue // Do not differentiate across sharp TE or crease
			}
			dr := centroids[nb].Sub(centroids[i])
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
		mTot = mTot.Add(centroids[i].Sub(cfg.Ref.MRCCAD).Cross(fi))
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
	field := buildAeroFieldMesh(pm, cp, cf, mu, machLoc, cfg)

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

func nearFieldInfluence(pi math3d.Vec3, pm *mesh.PanelMesh, j int) (cij, bij float64) {
	const inv4Pi = 1.0 / (4.0 * math.Pi)
	f := pm.Faces[j]
	nj := pm.Normals[j]
	aj := pm.Areas[j]

	if pm.FaceIsTri[j] {
		v0, v1, v2 := pm.Vertices[f[0]], pm.Vertices[f[1]], pm.Vertices[f[2]]
		// 3-point symmetric Gauss quadrature on triangle (weights 1/3 each at midpoints of centroid-vertex)
		qs := [3]math3d.Vec3{
			v0.Scale(2.0 / 3.0).Add(v1.Scale(1.0 / 6.0)).Add(v2.Scale(1.0 / 6.0)),
			v0.Scale(1.0 / 6.0).Add(v1.Scale(2.0 / 3.0)).Add(v2.Scale(1.0 / 6.0)),
			v0.Scale(1.0 / 6.0).Add(v1.Scale(1.0 / 6.0)).Add(v2.Scale(2.0 / 3.0)),
		}
		w := aj / 3.0
		for _, q := range qs {
			rVec := pi.Sub(q)
			r2 := rVec.NormSq() + 1e-10
			r := math.Sqrt(r2)
			cij += inv4Pi * w * rVec.Dot(nj) / (r2 * r)
			bij -= inv4Pi * w / r
		}
		return cij, bij
	}

	// 4-point 2x2 Gauss-Legendre quadrature on quad
	v0, v1, v2, v3 := pm.Vertices[f[0]], pm.Vertices[f[1]], pm.Vertices[f[2]], pm.Vertices[f[3]]
	const g = 0.5773502691896257
	uv := [4][2]float64{{-g, -g}, {g, -g}, {g, g}, {-g, g}}
	w := 0.25 * aj
	for _, pt := range uv {
		u, v := 0.5*(1+pt[0]), 0.5*(1+pt[1])
		q := v0.Scale((1 - u) * (1 - v)).Add(v1.Scale(u * (1 - v))).Add(v2.Scale(u * v)).Add(v3.Scale((1 - u) * v))
		rVec := pi.Sub(q)
		r2 := rVec.NormSq() + 1e-10
		r := math.Sqrt(r2)
		cij += inv4Pi * w * rVec.Dot(nj) / (r2 * r)
		bij -= inv4Pi * w / r
	}
	return cij, bij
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

func wakeStripDoubletInfluence(pi, v0, v1, vInf, upDir math3d.Vec3) float64 {
	// Exact analytical solid angle of a semi-infinite flat wake strip extending from (v0, v1) along vInf,
	// oriented with normal pointing from lower to upper surface (+upDir).
	edge := v1.Sub(v0)
	wn := edge.Cross(vInf)
	if wn.NormSq() < 1e-24 {
		return 0
	}
	if upDir.NormSq() > 0 && wn.Dot(upDir) < 0 {
		v0, v1 = v1, v0
	}
	wakeLen := math.Max(100.0, 50.0*edge.Norm())
	dWake := vInf.Normalized().Scale(wakeLen)
	p2 := v1.Add(dWake)
	p3 := v0.Add(dWake)
	omega := triSolidAngle(pi, v0, v1, p2) + triSolidAngle(pi, v0, p2, p3)
	return -omega / (4.0 * math.Pi)
}

func buildFaceAdjacency(pm *mesh.PanelMesh) [][]int {
	n := len(pm.Faces)
	vFaces := make([][]int, len(pm.Vertices))
	for i, f := range pm.Faces {
		lim := 4
		if pm.FaceIsTri[i] {
			lim = 3
		}
		for k := 0; k < lim; k++ {
			v := f[k]
			vFaces[v] = append(vFaces[v], i)
		}
	}
	adj := make([][]int, n)
	seen := make([]int, n)
	for i := range seen {
		seen[i] = -1
	}
	for i, f := range pm.Faces {
		seen[i] = i
		lim := 4
		if pm.FaceIsTri[i] {
			lim = 3
		}
		for k := 0; k < lim; k++ {
			for _, nb := range vFaces[f[k]] {
				if seen[nb] != i {
					seen[nb] = i
					adj[i] = append(adj[i], nb)
				}
			}
		}
	}
	return adj
}

func buildAeroFieldMesh(pm *mesh.PanelMesh, cp, cf, mu, machLoc []float64, cfg Config) *aero.AeroFieldMesh {
	rb := pm.ToRenderBuffers()
	nv := len(pm.Vertices)
	cpV := make([]float64, nv)
	cfV := make([]float64, nv)
	muV := make([]float64, nv)
	mV := make([]float64, nv)
	cnt := make([]float64, nv)

	for i, f := range pm.Faces {
		lim := 4
		if pm.FaceIsTri[i] {
			lim = 3
		}
		for k := 0; k < lim; k++ {
			v := f[k]
			cpV[v] += cp[i]
			cfV[v] += cf[i]
			muV[v] += mu[i]
			mV[v] += machLoc[i]
			cnt[v]++
		}
	}

	out := &aero.AeroFieldMesh{
		Positions: rb.Positions,
		Normals:   rb.Normals,
		Indices:   rb.Indices,
		PanelID:   rb.PanelID,
		Cp:        make([]float32, nv),
		Cf:        make([]float32, nv),
		Gamma:     make([]float32, nv),
		MachLocal: make([]float32, nv),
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
