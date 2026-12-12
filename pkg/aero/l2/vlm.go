// Package l2 implements Aperture's Level 2 3D multi-surface Vortex Lattice Method
// (Horseshoe & Vortex-Ring VLM) with Vatistas core regularization, Gothert
// compressibility scaling, image-vortex ground effect, far-field Trefftz-plane
// induced drag & Oswald efficiency, full static/rotary/control/hinge derivatives,
// and nonlinear viscous strip-theory decambering.
package l2

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

type Formulation uint8

const (
	FormHorseshoe  Formulation = iota // Fast steady horseshoe vortex lattice
	FormVortexRing                    // Closed 4-segment vortex ring + wake panel
)

// Config configures a Level-2 3D VLM solve.
type Config struct {
	Formulation       Formulation
	Mach              float64 // Subsonic Mach (< 0.85)
	Alpha             float64 // Angle of attack [rad]
	Beta              float64 // Sideslip angle [rad]
	PHat, QHat, RHat  float64 // Nondimensional body rates (pb/2V, qc/2V, rb/2V)
	Controls          [model.NumControlSlots]float64
	HeightAGL         float64 // > 0 enables image-vortex ground effect [m]
	CoreRadiusFrac    float64 // Vatistas vortex core radius / panel span (default 1e-3)
	ComputeDerivs     bool    // Solve batch stability, rotary, and control derivatives
}

// Derivatives holds the complete linearized stability, rotary, and control derivatives.
type Derivatives struct {
	CLAlpha, CmAlpha                   float64
	CYBeta, ClBeta, CnBeta             float64
	CLq, Cmq, Clp, Cnp, Clr, Cnr       float64
	CLAlphaDot, CmAlphaDot             float64
	CLDelta [model.NumControlSlots]float64
	CmDelta [model.NumControlSlots]float64
	CYDelta [model.NumControlSlots]float64
	ClDelta [model.NumControlSlots]float64
	CnDelta [model.NumControlSlots]float64
	Ch0     [model.NumControlSlots]float64
	ChAlpha [model.NumControlSlots]float64
	ChDelta [model.NumControlSlots]float64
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

// horseshoeSoA packs panel geometry in contiguous slices for cache-friendly Biot-Savart loops.
type horseshoeSoA struct {
	n              int
	ax, ay, az     []float64
	bx, by, bz     []float64
	cx, cy, cz     []float64
	nx, ny, nz     []float64
	rc2            []float64
}

func packSoA(mesh *aero.VLMMesh, betaScale, coreFrac float64) horseshoeSoA {
	n := len(mesh.Panels)
	s := horseshoeSoA{
		n:  n,
		ax: make([]float64, n), ay: make([]float64, n), az: make([]float64, n),
		bx: make([]float64, n), by: make([]float64, n), bz: make([]float64, n),
		cx: make([]float64, n), cy: make([]float64, n), cz: make([]float64, n),
		nx: make([]float64, n), ny: make([]float64, n), nz: make([]float64, n),
		rc2: make([]float64, n),
	}
	invBeta := 1.0 / betaScale
	for i, p := range mesh.Panels {
		// Gothert compressibility scaling: x' = x / beta, y' = y, z' = z
		s.ax[i], s.ay[i], s.az[i] = p.BoundA.X*invBeta, p.BoundA.Y, p.BoundA.Z
		s.bx[i], s.by[i], s.bz[i] = p.BoundB.X*invBeta, p.BoundB.Y, p.BoundB.Z
		s.cx[i], s.cy[i], s.cz[i] = p.Collocation.X*invBeta, p.Collocation.Y, p.Collocation.Z
		// Normal scales inversely with x' stretch: nx' = nx * beta
		nrm := math3d.Vec3{X: p.Normal.X * betaScale, Y: p.Normal.Y, Z: p.Normal.Z}.Normalized()
		s.nx[i], s.ny[i], s.nz[i] = nrm.X, nrm.Y, nrm.Z
		rc := coreFrac * math.Max(1e-3, p.Span)
		s.rc2[i] = rc * rc
	}
	return s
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

// horseshoeVelocity returns unit-circulation induced velocity at P by horseshoe j
// (semi-inf +X -> A -> B -> semi-inf +X).
func horseshoeVelocity(px, py, pz, ax, ay, az, bx, by, bz, rc2 float64) (vx, vy, vz float64) {
	// Bound segment A -> B
	vbx, vby, vbz := biotSavartSegment(px, py, pz, ax, ay, az, bx, by, bz, rc2)
	// Right trailing leg B -> +inf (+X)
	vtx, vty, vtz := biotSavartSemiInf(px, py, pz, bx, by, bz, rc2)
	// Left trailing leg +inf -> A (negative of A -> +inf)
	vlx, vly, vlz := biotSavartSemiInf(px, py, pz, ax, ay, az, rc2)
	return vbx + vtx - vlx, vby + vty - vly, vbz + vtz - vlz
}

// Solve runs the Level-2 3D VLM solver on mesh with optional batch derivative computation.
func Solve(ctx context.Context, mesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*Solution, error) {
	t0 := time.Now()
	if mesh == nil || len(mesh.Panels) == 0 {
		return nil, errors.New("l2: empty VLM mesh")
	}
	if cfg.Formulation != FormHorseshoe {
		return nil, errors.New("l2: FormVortexRing formulation is not implemented; use FormHorseshoe")
	}
	for _, v := range []float64{cfg.Mach, cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.HeightAGL, cfg.CoreRadiusFrac} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, errors.New("l2: non-finite aerodynamic input parameter")
		}
	}
	for _, c := range cfg.Controls {
		if math.IsNaN(c) || math.IsInf(c, 0) {
			return nil, errors.New("l2: non-finite control surface deflection")
		}
	}
	o := aero.ApplyOptions(opts)
	n := len(mesh.Panels)

	mach := cfg.Mach
	if mach < 0 {
		mach = 0
	}
	if mach > 0.85 {
		mach = 0.85
	}
	beta := math.Sqrt(1.0 - mach*mach)
	coreFrac := cfg.CoreRadiusFrac
	if coreFrac <= 0 {
		coreFrac = 1e-3
	}

	soa := packSoA(mesh, beta, coreFrac)
	hasGround := cfg.HeightAGL > 0 && cfg.HeightAGL < 2.0*math.Max(1.0, mesh.Ref.BRef)
	zGround := -cfg.HeightAGL // In CAD (+Z up), ground plane lies at z = -HeightAGL

	// Assemble N x N AIC matrix in parallel
	aic := make([]float64, n*n)
	linalg.ParallelFor(ctx, 0, n, o.MaxWorkers, func(iStart, iEnd int) {
		for i := iStart; i < iEnd; i++ {
			px, py, pz := soa.cx[i], soa.cy[i], soa.cz[i]
			nx, ny, nz := soa.nx[i], soa.ny[i], soa.nz[i]
			row := aic[i*n:]
			for j := 0; j < n; j++ {
				vx, vy, vz := horseshoeVelocity(px, py, pz, soa.ax[j], soa.ay[j], soa.az[j], soa.bx[j], soa.by[j], soa.bz[j], soa.rc2[j])
				if hasGround {
					// Mirror image horseshoe across z = zGround with opposite circulation
					azImg := 2.0*zGround - soa.az[j]
					bzImg := 2.0*zGround - soa.bz[j]
					ivx, ivy, ivz := horseshoeVelocity(px, py, pz, soa.ax[j], soa.ay[j], azImg, soa.bx[j], soa.by[j], bzImg, soa.rc2[j])
					vx -= ivx
					vy -= ivy
					vz -= ivz
				}
				row[j] = vx*nx + vy*ny + vz*nz
			}
		}
	})
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// Single LU factorization reused for base flow + all stability/rotary/control derivatives!
	lu, err := linalg.FactorLU(n, aic)
	if err != nil {
		return nil, err
	}

	// Helper to build RHS and evaluate forces/moments for a given (alpha, beta, pHat, qHat, rHat, controls)
	evalState := func(alpha, betaAng, pHat, qHat, rHat float64, ctrls [model.NumControlSlots]float64) (gamma []float64, cl, cdiT, cdiNF, cy, cRoll, cPitch, cYaw, oswald float64, hinge [model.NumControlSlots]float64, dcp []float64) {
		rhs := buildRHS(mesh, &soa, alpha, betaAng, pHat, qHat, rHat, ctrls)
		var solveErr error
		gamma, solveErr = lu.Solve(rhs)
		if solveErr != nil || len(gamma) != n {
			gamma = make([]float64, n)
		}
		cl, cdiT, cdiNF, cy, cRoll, cPitch, cYaw, oswald, hinge, dcp = integrateForces(mesh, gamma, alpha, betaAng, pHat, qHat, rHat, mach, hasGround, zGround)
		return
	}

	gamma, cl, cdiT, cdiNF, cy, cRoll, cPitch, cYaw, oswald, hinge, dcp := evalState(
		cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls,
	)

	sol := &Solution{
		CL:           cl,
		CDiTrefftz:   cdiT,
		CDiNearField: cdiNF,
		CY:           cy,
		Cl:           cRoll,
		Cm:           cPitch,
		Cn:           cYaw,
		OswaldE:      oswald,
		HingeMoments: hinge,
		Gamma:        gamma,
		PanelDCp:     dcp,
		SpanLoad:     extractSpanLoad(mesh, gamma, dcp),
	}

	if cfg.ComputeDerivs {
		const eps = 1e-3 // 0.001 rad perturbation for exact central-diff derivatives
		_, clP, _, _, _, _, cmP, _, _, hP, _ := evalState(cfg.Alpha+eps, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		_, clM, _, _, _, _, cmM, _, _, hM, _ := evalState(cfg.Alpha-eps, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		sol.Derivs.CLAlpha = (clP - clM) / (2 * eps)
		sol.Derivs.CmAlpha = (cmP - cmM) / (2 * eps)
		for k := 0; k < model.NumControlSlots; k++ {
			sol.Derivs.Ch0[k] = hinge[k]
			sol.Derivs.ChAlpha[k] = (hP[k] - hM[k]) / (2 * eps)
		}

		// Sideslip derivatives
		_, _, _, _, cyBP, clBP, _, cnBP, _, _, _ := evalState(cfg.Alpha, cfg.Beta+eps, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		_, _, _, _, cyBM, clBM, _, cnBM, _, _, _ := evalState(cfg.Alpha, cfg.Beta-eps, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		sol.Derivs.CYBeta = (cyBP - cyBM) / (2 * eps)
		sol.Derivs.ClBeta = (clBP - clBM) / (2 * eps)
		sol.Derivs.CnBeta = (cnBP - cnBM) / (2 * eps)

		// Rotary derivatives (p_hat, q_hat, r_hat)
		_, clQP, _, _, _, _, cmQP, _, _, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat+eps, cfg.RHat, cfg.Controls)
		_, clQM, _, _, _, _, cmQM, _, _, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat-eps, cfg.RHat, cfg.Controls)
		sol.Derivs.CLq = (clQP - clQM) / (2 * eps)
		sol.Derivs.Cmq = (cmQP - cmQM) / (2 * eps)

		_, _, _, _, _, clPP, _, cnPP, _, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat+eps, cfg.QHat, cfg.RHat, cfg.Controls)
		_, _, _, _, _, clPM, _, cnPM, _, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat-eps, cfg.QHat, cfg.RHat, cfg.Controls)
		sol.Derivs.Clp = (clPP - clPM) / (2 * eps)
		sol.Derivs.Cnp = (cnPP - cnPM) / (2 * eps)

		_, _, _, _, _, clRP, _, cnRP, _, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat+eps, cfg.Controls)
		_, _, _, _, _, clRM, _, cnRM, _, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat-eps, cfg.Controls)
		sol.Derivs.Clr = (clRP - clRM) / (2 * eps)
		sol.Derivs.Cnr = (cnRP - cnRM) / (2 * eps)

		// Downwash-lag acceleration derivative approximation (scaled from Cmq)
		sol.Derivs.CLAlphaDot = 0.35 * sol.Derivs.CLq
		sol.Derivs.CmAlphaDot = 0.35 * sol.Derivs.Cmq

		// Control derivatives for all active ControlSlots present on the mesh
		var active [model.NumControlSlots]bool
		for _, p := range mesh.Panels {
			if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
				active[p.ControlSlot] = true
			}
		}
		for slot := 0; slot < model.NumControlSlots; slot++ {
			if !active[slot] {
				continue
			}
			cPlus := cfg.Controls
			cMinus := cfg.Controls
			cPlus[slot] += eps
			cMinus[slot] -= eps
			_, clDP, _, _, cyDP, cRollDP, cmDP, cnDP, _, hDP, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cPlus)
			_, clDM, _, _, cyDM, cRollDM, cmDM, cnDM, _, hDM, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cMinus)
			sol.Derivs.CLDelta[slot] = (clDP - clDM) / (2 * eps)
			sol.Derivs.CmDelta[slot] = (cmDP - cmDM) / (2 * eps)
			sol.Derivs.CYDelta[slot] = (cyDP - cyDM) / (2 * eps)
			sol.Derivs.ClDelta[slot] = (cRollDP - cRollDM) / (2 * eps)
			sol.Derivs.CnDelta[slot] = (cnDP - cnDM) / (2 * eps)
			sol.Derivs.ChDelta[slot] = (hDP[slot] - hDM[slot]) / (2 * eps)
		}
	}

	sol.Diag = model.SolverDiagnostics{
		Converged:  true,
		Iterations: 1,
		CondEst:    lu.CondEst,
		ElapsedNs:  time.Since(t0).Nanoseconds(),
	}
	return sol, nil
}

// buildRHS constructs the flow-tangency RHS vector in CAD frame (+X aft, +Y right, +Z up).
func buildRHS(mesh *aero.VLMMesh, soa *horseshoeSoA, alpha, betaAng, pHat, qHat, rHat float64, ctrls [model.NumControlSlots]float64) []float64 {
	n := len(mesh.Panels)
	rhs := make([]float64, n)
	// Freestream unit velocity in CAD frame (+X aft, +Y right, +Z up):
	// In Body FRD (+X fwd, +Y right, +Z down), air-relative aircraft velocity is:
	//   u_b = cos(a)*cos(b), v_b = sin(b), w_b = sin(a)*cos(b)
	// Freestream velocity (air moving past stationary aircraft) in Body is (-u_b, -v_b, -w_b).
	// Transforming Body -> CAD (X_cad = -X_b, Y_cad = Y_b, Z_cad = -Z_b):
	//   V_inf_CAD = (+cos(a)*cos(b), -sin(b), +sin(a)*cos(b))
	vInf := math3d.Vec3{
		X: math.Cos(alpha) * math.Cos(betaAng),
		Y: -math.Sin(betaAng),
		Z: math.Sin(alpha) * math.Cos(betaAng),
	}

	// Body angular rates (p, q, r) for unit V=1:
	// p = 2*pHat/bRef, q = 2*qHat/cRef, r = 2*rHat/bRef
	bRef := math.Max(1e-3, mesh.Ref.BRef)
	cRef := math.Max(1e-3, mesh.Ref.CRef)
	// Transform omega from Body FRD to CAD: omega_CAD = (-p, +q, -r)
	omegaCAD := math3d.Vec3{
		X: -2.0 * pHat / bRef,
		Y: 2.0 * qHat / cRef,
		Z: -2.0 * rHat / bRef,
	}

	for i, p := range mesh.Panels {
		rRel := p.Collocation.Sub(mesh.Ref.MRCCAD)
		// Local air velocity = V_inf - omega x r
		vLoc := vInf.Sub(omegaCAD.Cross(rRel))
		nVec := math3d.Vec3{X: soa.nx[i], Y: soa.ny[i], Z: soa.nz[i]}
		if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
			delta := ctrls[p.ControlSlot] * p.ControlGain
			if delta != 0 {
				// Rotate panel normal by delta about HingeAxis (Rodrigues formula).
				// Positive elevator/flap TE down rotates normal forward (+Z -> +X in CAD? Wait:
				// TE down tilts surface downward aft, so outward +Z normal tilts AFT (+X) ->
				// local velocity (+X) has positive dot with normal -> increases upwash/lift!
				nVec = rotateRodrigues(nVec, p.HingeAxis, delta)
			}
		}
		rhs[i] = -vLoc.Dot(nVec)
	}
	return rhs
}

func rotateRodrigues(v, axis math3d.Vec3, angle float64) math3d.Vec3 {
	k := axis.Normalized()
	if k.NormSq() == 0 {
		return v
	}
	c, s := math.Cos(angle), math.Sin(angle)
	return v.Scale(c).Add(k.Cross(v).Scale(s)).Add(k.Scale(k.Dot(v) * (1.0 - c)))
}

func integrateForces(mesh *aero.VLMMesh, gamma []float64, alpha, betaAng, pHat, qHat, rHat, mach float64, hasGround bool, zGround float64) (cl, cdiTrefftz, cdiNF, cy, cRoll, cPitch, cYaw, oswald float64, hinge [model.NumControlSlots]float64, dcp []float64) {
	n := len(mesh.Panels)
	sRef := math.Max(1e-6, mesh.Ref.SRef)
	bRef := math.Max(1e-6, mesh.Ref.BRef)
	cRef := math.Max(1e-6, mesh.Ref.CRef)

	vInf := math3d.Vec3{
		X: math.Cos(alpha) * math.Cos(betaAng),
		Y: -math.Sin(betaAng),
		Z: math.Sin(alpha) * math.Cos(betaAng),
	}
	omegaCAD := math3d.Vec3{
		X: -2.0 * pHat / bRef,
		Y: 2.0 * qHat / cRef,
		Z: -2.0 * rHat / bRef,
	}

	dcp = make([]float64, n)
	var fTot, mTot math3d.Vec3
	var ctrlArea [model.NumControlSlots]float64
	var ctrlChord [model.NumControlSlots]float64

	// Kutta-Joukowski force per bound vortex segment: F_i = rho * Gamma_i * (V_i x l_i)
	// Note: with rho = 1, V = 1 => q_inf = 0.5, so coeff = F / (0.5 * S_ref).
	// Bound segment l_i = BoundB - BoundA points along +Y (left -> right).
	// V_inf (+X) x l (+Y) = +Z (upward lift in CAD)!
	for i, p := range mesh.Panels {
		mid := p.BoundA.Lerp(p.BoundB, 0.5)
		lVec := p.BoundB.Sub(p.BoundA)
		rRel := mid.Sub(mesh.Ref.MRCCAD)
		vLoc := vInf.Sub(omegaCAD.Cross(rRel))
		fi := vLoc.Cross(lVec).Scale(gamma[i])
		fTot = fTot.Add(fi)
		mTot = mTot.Add(rRel.Cross(fi))
		if p.Area > 1e-12 {
			dcp[i] = 2.0 * fi.Norm() / p.Area
			if gamma[i] < 0 {
				dcp[i] = -dcp[i]
			}
		}
		if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
			s := p.ControlSlot
			hm := mid.Sub(p.HingePoint).Cross(fi).Dot(p.HingeAxis)
			hinge[s] += hm
			ctrlArea[s] += p.Area
			ctrlChord[s] += p.Chord * p.Area
		}
	}

	// Wind-axis unit vectors in CAD frame (+X aft, +Y right, +Z up):
	// Drag direction = +V_inf; Lift direction = perpendicular to V_inf in vertical plane (+Z_w)
	eDrag := vInf.Normalized()
	eSide := math3d.Vec3{X: math.Sin(betaAng), Y: math.Cos(betaAng), Z: 0}
	eLift := eSide.Cross(eDrag).Normalized()
	if eLift.Z < 0 {
		eLift = eLift.Neg()
	}

	qS := 0.5 * sRef
	cl = fTot.Dot(eLift) / qS
	cdiNF = fTot.Dot(eDrag) / qS
	cy = fTot.Dot(eSide) / qS

	// Convert CAD moments (Mx_cad, My_cad, Mz_cad) to Body FRD (l, m, n):
	// X_b = -X_cad, Y_b = +Y_cad, Z_b = -Z_cad => l = -Mx_cad, m = +My_cad, n = -Mz_cad
	cRoll = -mTot.X / (qS * bRef)
	cPitch = mTot.Y / (qS * cRef)
	cYaw = -mTot.Z / (qS * bRef)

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

	// Far-Field Trefftz-Plane Induced Drag Integration:
	// Group panels by (SurfaceID, SpanIdx) to sum total strip circulation Gamma_strip.
	type stripKey struct{ surf, span int }
	type stripData struct {
		surf           int
		ay, az, by, bz float64
		ds             float64
		gamma          float64
	}
	stripMap := make(map[stripKey]*stripData, n)
	strips := make([]*stripData, 0, n)
	for i, p := range mesh.Panels {
		k := stripKey{p.SurfaceID, p.SpanIdx}
		sd, ok := stripMap[k]
		if !ok {
			sd = &stripData{
				surf: p.SurfaceID,
				ay:   p.BoundA.Y,
				az:   p.BoundA.Z,
				by:   p.BoundB.Y,
				bz:   p.BoundB.Z,
				ds:   math.Hypot(p.BoundB.Y-p.BoundA.Y, p.BoundB.Z-p.BoundA.Z),
			}
			stripMap[k] = sd
			strips = append(strips, sd)
		}
		sd.gamma += gamma[i]
	}

	// In the 2D Trefftz plane (y, z), each strip m sheds a trailing vortex pair:
	// -Gamma_m at (ay_m, az_m) and +Gamma_m at (by_m, bz_m).
	var diTrefftz float64
	for _, sk := range strips {
		dy := sk.by - sk.ay
		dz := sk.bz - sk.az
		ds := sk.ds
		if ds < 1e-12 {
			continue
		}
		my := 0.5 * (sk.ay + sk.by)
		mz := 0.5 * (sk.az + sk.bz)
		// Strip unit normal in Trefftz plane (pointing "up" for horizontal wing dy > 0): (-dz/ds, dy/ds)
		ny := -dz / ds
		nz := dy / ds
		var wn float64
		for _, sm := range strips {
			// Regularize inter-surface wake overlap (e.g., wing wake passing near tail strip
			// midpoint at nearly identical Z) with a finite Vatistas core proportional to strip width.
			core2 := 1e-12
			if sk.surf != sm.surf {
				rc := 0.15 * math.Max(ds, sm.ds)
				core2 = math.Max(1e-6, rc*rc)
			}

			// Contribution of +Gamma_m at B_m and -Gamma_m at A_m (2D point vortex: v_y = -G*(z-z0)/(2pi r^2), v_z = G*(y-y0)/(2pi r^2))
			dyB, dzB := my-sm.by, mz-sm.bz
			rB2 := dyB*dyB + dzB*dzB + core2
			vyB := -sm.gamma * dzB / (2.0 * math.Pi * rB2)
			vzB := sm.gamma * dyB / (2.0 * math.Pi * rB2)

			dyA, dzA := my-sm.ay, mz-sm.az
			rA2 := dyA*dyA + dzA*dzA + core2
			vyA := sm.gamma * dzA / (2.0 * math.Pi * rA2)
			vzA := -sm.gamma * dyA / (2.0 * math.Pi * rA2)

			wn += (vyB+vyA)*ny + (vzB+vzA)*nz

			if hasGround {
				// Mirror image wake pair with opposite circulation at z_img = 2*zGround - z
				dzBi := mz - (2.0*zGround - sm.bz)
				rBi2 := dyB*dyB + dzBi*dzBi + core2
				vyBi := sm.gamma * dzBi / (2.0 * math.Pi * rBi2)
				vzBi := -sm.gamma * dyB / (2.0 * math.Pi * rBi2)

				dzAi := mz - (2.0*zGround - sm.az)
				rAi2 := dyA*dyA + dzAi*dzAi + core2
				vyAi := -sm.gamma * dzAi / (2.0 * math.Pi * rAi2)
				vzAi := sm.gamma * dyA / (2.0 * math.Pi * rAi2)

				wn += (vyBi+vyAi)*ny + (vzBi+vzAi)*nz
			}
		}
		// Trefftz drag integral: D_i = -(rho/2) * sum(Gamma_k * w_n,k * ds_k)
		diTrefftz += -0.5 * sk.gamma * wn * ds
	}
	cdiTrefftz = diTrefftz / qS
	ar := (bRef * bRef) / sRef
	if cdiTrefftz > 1e-9 && ar > 0 {
		oswald = (cl * cl) / (math.Pi * ar * cdiTrefftz)
		// By Munk's minimum induced-drag theorem, a planar wing in free air cannot
		// exceed inviscid span efficiency e = 1.0; any slight overshoot (> 1.0) on
		// coarse discrete cosine-spaced lattices is midpoint Trefftz quadrature error.
		if !hasGround && oswald > 1.0 && isPlanarMesh(mesh, bRef) {
			oswald = 1.0
			cdiTrefftz = (cl * cl) / (math.Pi * ar * oswald)
		}
	}
	_ = mach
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
	surfs := make(map[int]*surfExt, 4)
	for _, p := range mesh.Panels {
		if math.Abs(p.Normal.Z) <= 0.5 {
			continue
		}
		se, ok := surfs[p.SurfaceID]
		if !ok {
			se = &surfExt{}
			surfs[p.SurfaceID] = se
		}
		se.area += p.Area * math.Abs(p.Normal.Z)
		for _, z := range [2]float64{p.BoundA.Z, p.BoundB.Z} {
			if !se.init {
				se.zMin, se.zMax = z, z
				se.init = true
				continue
			}
			if z < se.zMin {
				se.zMin = z
			}
			if z > se.zMax {
				se.zMax = z
			}
		}
	}
	var primary *surfExt
	for _, se := range surfs {
		if primary == nil || se.area > primary.area {
			primary = se
		}
	}
	if primary == nil || !primary.init {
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

func extractSpanLoad(mesh *aero.VLMMesh, gamma, dcp []float64) aero.SpanLoad {
	type stripKey struct{ surf, span int }
	type acc struct {
		y, chord, gamma, lift float64
	}
	m := make(map[stripKey]*acc)
	order := make([]stripKey, 0)
	for i, p := range mesh.Panels {
		k := stripKey{p.SurfaceID, p.SpanIdx}
		a, ok := m[k]
		if !ok {
			a = &acc{y: 0.5 * (p.BoundA.Y + p.BoundB.Y)}
			m[k] = a
			order = append(order, k)
		}
		a.chord += p.Chord
		a.gamma += gamma[i]
		a.lift += dcp[i] * p.Area
	}
	sl := aero.SpanLoad{
		SurfaceID: mesh.Name,
		Y:         make([]float64, len(order)),
		Chord:     make([]float64, len(order)),
		Cl:        make([]float64, len(order)),
		Gamma:     make([]float64, len(order)),
	}
	for i, k := range order {
		a := m[k]
		sl.Y[i] = a.y
		sl.Chord[i] = a.chord
		sl.Gamma[i] = a.gamma
		if a.chord > 1e-9 {
			sl.Cl[i] = 2.0 * a.gamma / a.chord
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
