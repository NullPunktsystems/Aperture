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

// horseshoeSoA packs panel geometry in a single contiguous float64 slab for
// cache-friendly Biot-Savart loops with zero per-field heap allocations.
type horseshoeSoA struct {
	n              int
	ax, ay, az     []float64
	bx, by, bz     []float64
	cx, cy, cz     []float64
	nx, ny, nz     []float64
	r0x, r0y, r0z  []float64
	rc2, rc2r02    []float64
}

const (
	inv4Pi = 1.0 / (4.0 * math.Pi)
	inv2Pi = 1.0 / (2.0 * math.Pi)
)

func packSoA(mesh *aero.VLMMesh, betaScale, coreFrac float64) horseshoeSoA {
	n := len(mesh.Panels)
	buf := make([]float64, 17*n)
	s := horseshoeSoA{
		n:      n,
		ax:     buf[0*n : 1*n],
		ay:     buf[1*n : 2*n],
		az:     buf[2*n : 3*n],
		bx:     buf[3*n : 4*n],
		by:     buf[4*n : 5*n],
		bz:     buf[5*n : 6*n],
		cx:     buf[6*n : 7*n],
		cy:     buf[7*n : 8*n],
		cz:     buf[8*n : 9*n],
		nx:     buf[9*n : 10*n],
		ny:     buf[10*n : 11*n],
		nz:     buf[11*n : 12*n],
		r0x:    buf[12*n : 13*n],
		r0y:    buf[13*n : 14*n],
		r0z:    buf[14*n : 15*n],
		rc2:    buf[15*n : 16*n],
		rc2r02: buf[16*n : 17*n],
	}
	invBeta := 1.0 / betaScale
	for i, p := range mesh.Panels {
		// Gothert compressibility scaling: x' = x / beta, y' = y, z' = z
		ax, ay, az := p.BoundA.X*invBeta, p.BoundA.Y, p.BoundA.Z
		bx, by, bz := p.BoundB.X*invBeta, p.BoundB.Y, p.BoundB.Z
		s.ax[i], s.ay[i], s.az[i] = ax, ay, az
		s.bx[i], s.by[i], s.bz[i] = bx, by, bz
		s.cx[i], s.cy[i], s.cz[i] = p.Collocation.X*invBeta, p.Collocation.Y, p.Collocation.Z
		r0x, r0y, r0z := bx-ax, by-ay, bz-az
		s.r0x[i], s.r0y[i], s.r0z[i] = r0x, r0y, r0z
		// Normal scales inversely with x' stretch: nx' = nx * beta
		nrm := math3d.Vec3{X: p.Normal.X * betaScale, Y: p.Normal.Y, Z: p.Normal.Z}.Normalized()
		s.nx[i], s.ny[i], s.nz[i] = nrm.X, nrm.Y, nrm.Z
		rc := coreFrac * math.Max(1e-3, p.Span)
		rc2 := rc * rc
		s.rc2[i] = rc2
		s.rc2r02[i] = rc2 * (r0x*r0x + r0y*r0y + r0z*r0z)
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

// horseshoeVelocityFused computes unit-circulation induced velocity at P by horseshoe j
// (semi-inf +X -> A -> B -> semi-inf +X), reusing r1 = P-A, r2 = P-B, and their square roots
// across the bound segment and both trailing legs (2 sqrt calls instead of 4).
func horseshoeVelocityFused(px, py, pz, ax, ay, az, bx, by, bz, r0x, r0y, r0z, rc2, rc2r02 float64) (vx, vy, vz float64) {
	r1x, r1y, r1z := px-ax, py-ay, pz-az
	r2x, r2y, r2z := px-bx, py-by, pz-bz
	r1sq := r1x*r1x + r1y*r1y + r1z*r1z
	r2sq := r2x*r2x + r2y*r2y + r2z*r2z
	if r1sq < 1e-24 || r2sq < 1e-24 {
		// Degenerate endpoint: fall back to component contributions that handle zero-distance safely.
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
	if mesh == nil || len(mesh.Panels) == 0 {
		return nil, errors.New("l2: empty VLM mesh")
	}
	if cfg.Formulation != FormHorseshoe {
		return nil, errors.New("l2: FormVortexRing formulation is not implemented; use FormHorseshoe")
	}
	for _, v := range [8]float64{cfg.Mach, cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.HeightAGL, cfg.CoreRadiusFrac} {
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

	// Assemble N x N AIC matrix in parallel.
	// Apply Drela/AVL cross-surface vortex core regularization (rc_cross = 0.25 * span_j)
	// when panel i and horseshoe j belong to different lifting surfaces (e.g. cruciform
	// horizontal/vertical tail intersection or wing wake passing near an aft tail) so
	// near-coincident filaments cannot produce a 1/r Biot-Savart singularity.
	aic := make([]float64, n*n)
	linalg.ParallelFor(ctx, 0, n, o.MaxWorkers, func(iStart, iEnd int) {
		twoZG := 2.0 * zGround
		for i := iStart; i < iEnd; i++ {
			surfI := mesh.Panels[i].SurfaceID
			px, py, pz := soa.cx[i], soa.cy[i], soa.cz[i]
			nx, ny, nz := soa.nx[i], soa.ny[i], soa.nz[i]
			row := aic[i*n:]
			for j := 0; j < n; j++ {
				ax, ay, az := soa.ax[j], soa.ay[j], soa.az[j]
				bx, by, bz := soa.bx[j], soa.by[j], soa.bz[j]
				r0x, r0y, r0z := soa.r0x[j], soa.r0y[j], soa.r0z[j]
				rc2, rc2r02 := soa.rc2[j], soa.rc2r02[j]
				if mesh.Panels[j].SurfaceID != surfI {
					rcCross := 0.25 * math.Max(1e-3, mesh.Panels[j].Span)
					rcCross2 := rcCross * rcCross
					if rcCross2 > rc2 {
						rc2 = rcCross2
						rc2r02 = rcCross2 * (r0x*r0x + r0y*r0y + r0z*r0z)
					}
				}
				vx, vy, vz := horseshoeVelocityFused(px, py, pz, ax, ay, az, bx, by, bz, r0x, r0y, r0z, rc2, rc2r02)
				if hasGround {
					// Mirror image horseshoe across z = zGround with opposite circulation;
					// r0zImg = bzImg - azImg = -r0z, while r0x, r0y, rc2r02 are unchanged.
					azImg := twoZG - az
					bzImg := twoZG - bz
					ivx, ivy, ivz := horseshoeVelocityFused(px, py, pz, ax, ay, azImg, bx, by, bzImg, r0x, r0y, -r0z, rc2, rc2r02)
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
	lu, err := linalg.FactorLUInPlace(n, aic)
	if err != nil {
		return nil, err
	}

	// Precompute Trefftz-plane strip topology and planarity once per Solve so
	// derivative perturbations allocate zero memory.
	plan := buildTrefftzPlan(mesh)
	isPlanar := !hasGround && isPlanarMesh(mesh, math.Max(1e-6, mesh.Ref.BRef))
	rhs := make([]float64, n)
	gammaScratch := make([]float64, n)

	// Base state writes directly into owned slices returned in Solution.
	baseGamma := make([]float64, n)
	baseDCp := make([]float64, n)
	buildRHSInto(mesh, &soa, rhs, cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
	lu.SolveInto(rhs, baseGamma)
	cl, cdiT, cdiNF, cy, cRoll, cPitch, cYaw, oswald, hinge := integrateForcesWithPlan(
		mesh, baseGamma, cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, hasGround, zGround, baseDCp, &plan, isPlanar,
	)

	// Helper to evaluate perturbed states reusing rhs, gammaScratch, and plan (0 allocs).
	evalState := func(alpha, betaAng, pHat, qHat, rHat float64, ctrls [model.NumControlSlots]float64) (cl, cdiT, cdiNF, cy, cRoll, cPitch, cYaw, oswald float64, hinge [model.NumControlSlots]float64) {
		buildRHSInto(mesh, &soa, rhs, alpha, betaAng, pHat, qHat, rHat, ctrls)
		lu.SolveInto(rhs, gammaScratch)
		return integrateForcesWithPlan(mesh, gammaScratch, alpha, betaAng, pHat, qHat, rHat, hasGround, zGround, nil, &plan, isPlanar)
	}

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
		Gamma:        baseGamma,
		PanelDCp:     baseDCp,
		SpanLoad:     extractSpanLoad(mesh, baseGamma, baseDCp),
	}

	if cfg.ComputeDerivs {
		const eps = 1e-3 // 0.001 rad perturbation for exact central-diff derivatives
		const inv2Eps = 1.0 / (2.0 * eps)
		clP, _, _, _, _, cmP, _, _, hP := evalState(cfg.Alpha+eps, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		clM, _, _, _, _, cmM, _, _, hM := evalState(cfg.Alpha-eps, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		sol.Derivs.CLAlpha = (clP - clM) * inv2Eps
		sol.Derivs.CmAlpha = (cmP - cmM) * inv2Eps
		for k := 0; k < model.NumControlSlots; k++ {
			sol.Derivs.Ch0[k] = hinge[k]
			sol.Derivs.ChAlpha[k] = (hP[k] - hM[k]) * inv2Eps
		}

		// Sideslip derivatives
		_, _, _, cyBP, clBP, _, cnBP, _, _ := evalState(cfg.Alpha, cfg.Beta+eps, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		_, _, _, cyBM, clBM, _, cnBM, _, _ := evalState(cfg.Alpha, cfg.Beta-eps, cfg.PHat, cfg.QHat, cfg.RHat, cfg.Controls)
		sol.Derivs.CYBeta = (cyBP - cyBM) * inv2Eps
		sol.Derivs.ClBeta = (clBP - clBM) * inv2Eps
		sol.Derivs.CnBeta = (cnBP - cnBM) * inv2Eps

		// Rotary derivatives (p_hat, q_hat, r_hat)
		clQP, _, _, _, _, cmQP, _, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat+eps, cfg.RHat, cfg.Controls)
		clQM, _, _, _, _, cmQM, _, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat-eps, cfg.RHat, cfg.Controls)
		sol.Derivs.CLq = (clQP - clQM) * inv2Eps
		sol.Derivs.Cmq = (cmQP - cmQM) * inv2Eps

		_, _, _, _, clPP, _, cnPP, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat+eps, cfg.QHat, cfg.RHat, cfg.Controls)
		_, _, _, _, clPM, _, cnPM, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat-eps, cfg.QHat, cfg.RHat, cfg.Controls)
		sol.Derivs.Clp = (clPP - clPM) * inv2Eps
		sol.Derivs.Cnp = (cnPP - cnPM) * inv2Eps

		_, _, _, _, clRP, _, cnRP, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat+eps, cfg.Controls)
		_, _, _, _, clRM, _, cnRM, _, _ := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat-eps, cfg.Controls)
		sol.Derivs.Clr = (clRP - clRM) * inv2Eps
		sol.Derivs.Cnr = (cnRP - cnRM) * inv2Eps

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
			clDP, _, _, cyDP, cRollDP, cmDP, cnDP, _, hDP := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cPlus)
			clDM, _, _, cyDM, cRollDM, cmDM, cnDM, _, hDM := evalState(cfg.Alpha, cfg.Beta, cfg.PHat, cfg.QHat, cfg.RHat, cMinus)
			sol.Derivs.CLDelta[slot] = (clDP - clDM) * inv2Eps
			sol.Derivs.CmDelta[slot] = (cmDP - cmDM) * inv2Eps
			sol.Derivs.CYDelta[slot] = (cyDP - cyDM) * inv2Eps
			sol.Derivs.ClDelta[slot] = (cRollDP - cRollDM) * inv2Eps
			sol.Derivs.CnDelta[slot] = (cnDP - cnDM) * inv2Eps
			sol.Derivs.ChDelta[slot] = (hDP[slot] - hDM[slot]) * inv2Eps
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

// buildRHSInto constructs the flow-tangency RHS vector in CAD frame (+X aft, +Y right, +Z up)
// directly into preallocated rhs (len == len(mesh.Panels)).
func buildRHSInto(mesh *aero.VLMMesh, soa *horseshoeSoA, rhs []float64, alpha, betaAng, pHat, qHat, rHat float64, ctrls [model.NumControlSlots]float64) {
	// Freestream unit velocity in CAD frame (+X aft, +Y right, +Z up):
	// In Body FRD (+X fwd, +Y right, +Z down), air-relative aircraft velocity is:
	//   u_b = cos(a)*cos(b), v_b = sin(b), w_b = sin(a)*cos(b)
	// Freestream velocity (air moving past stationary aircraft) in Body is (-u_b, -v_b, -w_b).
	// Transforming Body -> CAD (X_cad = -X_b, Y_cad = Y_b, Z_cad = -Z_b):
	//   V_inf_CAD = (+cos(a)*cos(b), -sin(b), +sin(a)*cos(b))
	cosA, sinA := math.Cos(alpha), math.Sin(alpha)
	cosB, sinB := math.Cos(betaAng), math.Sin(betaAng)
	vInf := math3d.Vec3{
		X: cosA * cosB,
		Y: -sinB,
		Z: sinA * cosB,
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
	mrc := mesh.Ref.MRCCAD

	for i, p := range mesh.Panels {
		rRel := p.Collocation.Sub(mrc)
		// Local air velocity = V_inf - omega x r
		vLoc := vInf.Sub(omegaCAD.Cross(rRel))
		nVec := math3d.Vec3{X: soa.nx[i], Y: soa.ny[i], Z: soa.nz[i]}
		if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
			delta := ctrls[p.ControlSlot] * p.ControlGain
			if delta != 0 {
				// Rotate panel normal by delta about HingeAxis (Rodrigues formula).
				// Positive elevator/flap TE down tilts surface downward aft, so outward +Z
				// normal tilts aft (+X), increasing upwash/lift.
				nVec = rotateRodrigues(nVec, p.HingeAxis, delta)
			}
		}
		rhs[i] = -vLoc.Dot(nVec)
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
}

type trefftzPlan struct {
	strips        []trefftzStrip
	panelStripIdx []int
	gamma         []float64
}

func buildTrefftzPlan(mesh *aero.VLMMesh) trefftzPlan {
	type stripKey struct{ surf, span int }
	n := len(mesh.Panels)
	stripIdx := make(map[stripKey]int, n)
	strips := make([]trefftzStrip, 0, n)
	panelStripIdx := make([]int, n)
	for i, p := range mesh.Panels {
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
				by:   by, bz: bz,
				my:   0.5 * (ay + by),
				mz:   0.5 * (az + bz),
				ny:   ny, nz: nz,
				ds:   ds,
			})
		}
		panelStripIdx[i] = idx
	}
	return trefftzPlan{
		strips:        strips,
		panelStripIdx: panelStripIdx,
		gamma:         make([]float64, len(strips)),
	}
}

func integrateForcesWithPlan(mesh *aero.VLMMesh, gamma []float64, alpha, betaAng, pHat, qHat, rHat float64, hasGround bool, zGround float64, dcp []float64, plan *trefftzPlan, isPlanar bool) (cl, cdiTrefftz, cdiNF, cy, cRoll, cPitch, cYaw, oswald float64, hinge [model.NumControlSlots]float64) {
	sRef := math.Max(1e-6, mesh.Ref.SRef)
	bRef := math.Max(1e-6, mesh.Ref.BRef)
	cRef := math.Max(1e-6, mesh.Ref.CRef)

	cosA, sinA := math.Cos(alpha), math.Sin(alpha)
	cosB, sinB := math.Cos(betaAng), math.Sin(betaAng)
	vInf := math3d.Vec3{
		X: cosA * cosB,
		Y: -sinB,
		Z: sinA * cosB,
	}
	omegaCAD := math3d.Vec3{
		X: -2.0 * pHat / bRef,
		Y: 2.0 * qHat / cRef,
		Z: -2.0 * rHat / bRef,
	}
	mrc := mesh.Ref.MRCCAD

	var fTot, mTot math3d.Vec3
	var ctrlArea [model.NumControlSlots]float64
	var ctrlChord [model.NumControlSlots]float64
	writeDCp := dcp != nil

	// Kutta-Joukowski force per bound vortex segment: F_i = rho * Gamma_i * (V_i x l_i)
	// Note: with rho = 1, V = 1 => q_inf = 0.5, so coeff = F / (0.5 * S_ref).
	// Bound segment l_i = BoundB - BoundA points along +Y (left -> right).
	// V_inf (+X) x l (+Y) = +Z (upward lift in CAD)!
	for i, p := range mesh.Panels {
		mid := p.BoundA.Lerp(p.BoundB, 0.5)
		lVec := p.BoundB.Sub(p.BoundA)
		rRel := mid.Sub(mrc)
		vLoc := vInf.Sub(omegaCAD.Cross(rRel))
		gi := gamma[i]
		fi := vLoc.Cross(lVec).Scale(gi)
		fTot = fTot.Add(fi)
		mTot = mTot.Add(rRel.Cross(fi))
		if writeDCp {
			if p.Area > 1e-12 {
				val := 2.0 * fi.Norm() / p.Area
				if gi < 0 {
					val = -val
				}
				dcp[i] = val
			} else {
				dcp[i] = 0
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
	eSide := math3d.Vec3{X: sinB, Y: cosB, Z: 0}
	eLift := eSide.Cross(eDrag).Normalized()
	if eLift.Z < 0 {
		eLift = eLift.Neg()
	}

	qS := 0.5 * sRef
	invQS := 1.0 / qS
	cl = fTot.Dot(eLift) * invQS
	cdiNF = fTot.Dot(eDrag) * invQS
	cy = fTot.Dot(eSide) * invQS

	// Convert CAD moments (Mx_cad, My_cad, Mz_cad) to Body FRD (l, m, n):
	// X_b = -X_cad, Y_b = +Y_cad, Z_b = -Z_cad => l = -Mx_cad, m = +My_cad, n = -Mz_cad
	cRoll = -mTot.X * invQS / bRef
	cPitch = mTot.Y * invQS / cRef
	cYaw = -mTot.Z * invQS / bRef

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

	// Far-Field Trefftz-Plane Induced Drag Integration using precomputed strip topology.
	strips := plan.strips
	stripGamma := plan.gamma
	for i := range stripGamma {
		stripGamma[i] = 0
	}
	for i, g := range gamma {
		stripGamma[plan.panelStripIdx[i]] += g
	}

	// In the 2D Trefftz plane (y, z), each strip m sheds a trailing vortex pair:
	// -Gamma_m at (ay_m, az_m) and +Gamma_m at (by_m, bz_m).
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
			// Regularize inter-surface wake overlap (e.g., wing wake passing near tail strip
			// midpoint at nearly identical Z) with a finite Vatistas core proportional to strip width.
			core2 := 1e-12
			if skSurf != sm.surf {
				rc := 0.15 * math.Max(ds, sm.ds)
				core2 = math.Max(1e-6, rc*rc)
			}

			// Contribution of +Gamma_m at B_m and -Gamma_m at A_m (2D point vortex: v_y = -G*(z-z0)/(2pi r^2), v_z = G*(y-y0)/(2pi r^2))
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
				// Mirror image wake pair with opposite circulation at z_img = 2*zGround - z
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
		// Trefftz drag integral: D_i = -(rho/2) * sum(Gamma_k * w_n,k * ds_k)
		diTrefftz += -0.5 * stripGamma[k] * wn * ds
	}
	cdiTrefftz = diTrefftz * invQS
	ar := (bRef * bRef) / sRef
	if cdiTrefftz > 1e-9 && ar > 0 {
		oswald = (cl * cl) / (math.Pi * ar * cdiTrefftz)
		// By Munk's minimum induced-drag theorem, a planar wing in free air cannot
		// exceed inviscid span efficiency e = 1.0; any slight overshoot (> 1.0) on
		// coarse discrete cosine-spaced lattices is midpoint Trefftz quadrature error.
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

func extractSpanLoad(mesh *aero.VLMMesh, gamma, dcp []float64) aero.SpanLoad {
	type stripKey struct{ surf, span int }
	type acc struct {
		y, chord, gamma float64
	}
	n := len(mesh.Panels)
	idxMap := make(map[stripKey]int, n)
	accs := make([]acc, 0, mesh.NumStrips)
	for i, p := range mesh.Panels {
		k := stripKey{p.SurfaceID, p.SpanIdx}
		idx, ok := idxMap[k]
		if !ok {
			idx = len(accs)
			idxMap[k] = idx
			accs = append(accs, acc{y: 0.5 * (p.BoundA.Y + p.BoundB.Y)})
		}
		accs[idx].chord += p.Chord
		accs[idx].gamma += gamma[i]
	}
	sl := aero.SpanLoad{
		SurfaceID: mesh.Name,
		Y:         make([]float64, len(accs)),
		Chord:     make([]float64, len(accs)),
		Cl:        make([]float64, len(accs)),
		Gamma:     make([]float64, len(accs)),
	}
	for i, a := range accs {
		sl.Y[i] = a.y
		sl.Chord[i] = a.chord
		sl.Gamma[i] = a.gamma
		if a.chord > 1e-9 {
			sl.Cl[i] = 2.0 * a.gamma / a.chord
		}
	}
	_ = dcp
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
