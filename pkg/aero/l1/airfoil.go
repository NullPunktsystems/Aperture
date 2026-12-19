// Package l1 implements Aperture's Level 1 2D viscous-inviscid airfoil solver
// (XFoil-class in pure Go): linear-vorticity streamfunction panel method with
// single-LU polar reuse, Karman-Tsien compressibility correction, Thwaites/Head/
// Drela-style integral boundary layer with e^N transition criterion, separation
// handling, viscous lift decambering, and Squire-Young drag (Cd = Cdp + Cdf).
package l1

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// AirfoilSolverConfig configures the 2D viscous airfoil solver.
type AirfoilSolverConfig struct {
	NCrit         float64 // e^N transition amplification factor (default 9.0)
	ForcedTripUp  float64 // Forced transition x/c on upper surface (1.0 = free)
	ForcedTripLow float64 // Forced transition x/c on lower surface (1.0 = free)
	Viscous       bool    // True for viscous IBL coupling, false for inviscid panel
}

// DefaultConfig returns standard free-flight viscous airfoil solver settings.
func DefaultConfig() AirfoilSolverConfig {
	return AirfoilSolverConfig{
		NCrit:         9.0,
		ForcedTripUp:  1.0,
		ForcedTripLow: 1.0,
		Viscous:       true,
	}
}

// AirfoilPointResult holds full aerodynamic & boundary-layer outputs at one AoA.
type AirfoilPointResult struct {
	Alpha, Mach, Re    float64
	Cl, Cd, Cdp, Cdf   float64
	CmC4               float64
	XtrUpper, XtrLow   float64
	XsepUpper, XsepLow float64
	LSBBurstUpper      bool
	LSBBurstLow        bool
	X, Y, Cp, Cf       []float64
	DeltaStar, Theta   []float64
	Diag               model.SolverDiagnostics
}

// PolarResult holds an alpha sweep and fitted airfoil section metrics.
type PolarResult struct {
	AirfoilID  string
	Mach, Re   float64
	Points     []AirfoilPointResult
	ClAlpha    float64 // [1/rad]
	Alpha0L    float64 // [rad]
	ClMax      float64
	AlphaStall float64
	CdMin      float64
	Diag       model.SolverDiagnostics
}

// precomputedPanel caches the geometry-only LU factorization of the linear-vorticity
// streamfunction influence matrix so an entire alpha polar and all viscous-inviscid
// transpiration iterations reuse one factorization.
type precomputedPanel struct {
	n        int
	x, y     []float64 // Node coordinates (0 = TE-upper -> LE -> n-1 = TE-lower)
	s        []float64 // Arc length from node 0
	leIdx    int       // Leading edge index (min x)
	tc       float64   // Estimated max thickness-to-chord ratio
	closedTE bool
	lu       *linalg.DenseLU
	srcVn    []float64 // n x (n-1) precomputed source-panel normal velocity matrix
	srcUt    []float64 // n x (n-1) precomputed source-panel tangential velocity matrix
	gam0     []float64 // Unit inviscid vorticity solution at alpha = 0
	gam90    []float64 // Unit inviscid vorticity solution at alpha = 90 deg
	cond     float64
}

type panelCacheEntry struct {
	key   [32]byte
	panel *precomputedPanel
}

var (
	inviscidPanelCacheMu sync.RWMutex
	inviscidPanelCache   = make(map[[32]byte]*precomputedPanel, 16)
	inviscidPanelOrder   [][32]byte
)

const maxInviscidPanelCache = 64

func airfoilSectionHash(pts []math3d.Vec2) [32]byte {
	h := sha256.New()
	var buf [16]byte
	binary.LittleEndian.PutUint64(buf[0:8], uint64(len(pts)))
	h.Write(buf[0:8])
	for _, p := range pts {
		binary.LittleEndian.PutUint64(buf[0:8], math.Float64bits(p.X))
		binary.LittleEndian.PutUint64(buf[8:16], math.Float64bits(p.Y))
		h.Write(buf[:])
	}
	var sum [32]byte
	h.Sum(sum[:0])
	return sum
}

var l1WorkPool = sync.Pool{
	New: func() any {
		return &[]float64{}
	},
}

func buildInviscidPanel(sec *aero.AirfoilSection) (*precomputedPanel, error) {
	if sec == nil || len(sec.Points) < 12 {
		return nil, errors.New("l1: airfoil section requires at least 12 points")
	}
	pts := sec.Points
	n := len(pts)

	cacheKey := airfoilSectionHash(pts)
	inviscidPanelCacheMu.RLock()
	if cached, ok := inviscidPanelCache[cacheKey]; ok {
		inviscidPanelCacheMu.RUnlock()
		return cached, nil
	}
	inviscidPanelCacheMu.RUnlock()
	// Ensure we don't duplicate the exact TE point twice with zero-length panel
	if n > 2 && pts[0].Dist(pts[n-1]) < 1e-12 {
		// Standard closed TE has pts[0] == pts[n-1]; keep both nodes (n-1 panels),
		// linear-vorticity streamfunction method handles closed TE cleanly via Kutta gamma_0 + gamma_{n-1} = 0.
	}

	x := make([]float64, n)
	y := make([]float64, n)
	s := make([]float64, n)
	leIdx := 0
	minX := math.Inf(1)
	maxX := math.Inf(-1)
	for i, p := range pts {
		if math.IsNaN(p.X) || math.IsInf(p.X, 0) || math.IsNaN(p.Y) || math.IsInf(p.Y, 0) {
			return nil, errors.New("l1: non-finite airfoil coordinate")
		}
		x[i] = p.X
		y[i] = p.Y
		if i > 0 {
			s[i] = s[i-1] + math.Hypot(x[i]-x[i-1], y[i]-y[i-1])
		}
		if p.X < minX {
			minX = p.X
			leIdx = i
		}
		if p.X > maxX {
			maxX = p.X
		}
	}
	if maxX-minX <= 1e-9 {
		return nil, errors.New("l1: degenerate zero-chord airfoil section")
	}

	// Assemble (n+1) x (n+1) linear-vorticity streamfunction matrix:
	// Unknowns: gamma_0 .. gamma_{n-1}, Psi_0
	// Rows 0..n-1: Psi(x_i, y_i) - Psi_0 = -(y_i*cos(a) - x_i*sin(a))
	// Row n: Kutta condition gamma_0 + gamma_{n-1} = 0
	m := n + 1
	A := make([]float64, m*m)
	const inv4Pi = 1.0 / (4.0 * math.Pi)

	for i := 0; i < n; i++ {
		xi, yi := x[i], y[i]
		row := A[i*m:]
		for j := 0; j < n-1; j++ {
			dx := x[j+1] - x[j]
			dy := y[j+1] - y[j]
			ds := math.Hypot(dx, dy)
			if ds < 1e-14 {
				continue
			}
			// Panel local frame: sx along panel, sy outward/left normal
			sx := dx / ds
			sy := dy / ds
			rx := xi - x[j]
			ry := yi - y[j]
			xp := rx*sx + ry*sy
			yp := -rx*sy + ry*sx

			x1 := xp
			x2 := xp - ds
			r1sq := x1*x1 + yp*yp
			r2sq := x2*x2 + yp*yp

			var g1, g2, t1, t2 float64
			if r1sq > 1e-24 {
				g1 = math.Log(r1sq)
			}
			if r2sq > 1e-24 {
				g2 = math.Log(r2sq)
			}
			if math.Abs(yp) > 1e-14 {
				t1 = math.Atan2(x1, yp)
				t2 = math.Atan2(x2, yp)
			}

			// Exact analytical streamfunction integrals for linear vorticity gamma(s) = g_j*(1 - s/ds) + g_{j+1}*(s/ds):
			// Psi_panel = -(1/(4*pi)) * int_0^ds gamma(t) * ln((xp-t)^2 + yp^2) dt
			// Let I0 = int_0^ds ln((xp-t)^2 + yp^2) dt
			//     I1 = int_0^ds t * ln((xp-t)^2 + yp^2) dt
			dt := t1 - t2
			I0 := x1*g1 - x2*g2 - 2.0*ds + 2.0*yp*dt
			// int_0^ds (t - xp) ln((t-xp)^2 + yp^2) dt = 0.5*(r2sq*(g2-1) - r1sq*(g1-1))
			Ishift := 0.5 * (r2sq*(g2-1.0) - r1sq*(g1-1.0))
			I1 := Ishift + xp*I0

			cRight := -inv4Pi * (I1 / ds)
			cLeft := -inv4Pi * (I0 - I1/ds)

			row[j] += cLeft
			row[j+1] += cRight
		}
		// -Psi_0 term
		row[n] = -1.0
	}

	// If closed sharp TE (pts[0] == pts[n-1]), row n-1 duplicates row 0; replace row n-1
	// with the sharp-TE bisector extrapolation (gamma_0 - 2*gamma_1 + gamma_2 + gamma_{n-1} - 2*gamma_{n-2} + gamma_{n-3} = 0)
	// or clean Kutta + velocity continuity.
	if math.Hypot(x[0]-x[n-1], y[0]-y[n-1]) < 1e-10 {
		row := A[(n-1)*m:]
		for k := range row {
			row[k] = 0
		}
		// Enforce smooth TE vorticity gradient: (gamma_0 - gamma_1) + (gamma_{n-1} - gamma_{n-2}) = 0
		// combined with Kutta gamma_0 + gamma_{n-1} = 0 => gamma_1 + gamma_{n-2} = 0 (XFoil TE bisector).
		row[0] = 1.0
		row[1] = -2.0
		row[2] = 1.0
		row[n-1] = -1.0
		row[n-2] = 2.0
		row[n-3] = -1.0
	}

	// Row n: Kutta condition gamma_0 + gamma_{n-1} = 0
	A[n*m+0] = 1.0
	A[n*m+(n-1)] = 1.0

	lu, err := linalg.FactorLU(m, A)
	if err != nil {
		return nil, err
	}

	rhs0 := make([]float64, m)
	rhs90 := make([]float64, m)
	for i := 0; i < n; i++ {
		if i == n-1 && math.Hypot(x[0]-x[n-1], y[0]-y[n-1]) < 1e-10 {
			continue
		}
		rhs0[i] = -y[i]
		rhs90[i] = x[i]
	}
	sol0, err := lu.Solve(rhs0)
	if err != nil {
		return nil, err
	}
	sol90, err := lu.Solve(rhs90)
	if err != nil {
		return nil, err
	}

	yMin, yMax := y[0], y[0]
	for _, yi := range y[1:] {
		if yi < yMin {
			yMin = yi
		}
		if yi > yMax {
			yMax = yi
		}
	}
	tc := math.Max(0.02, math.Min(0.30, yMax-yMin))

	closedTE := math.Hypot(x[0]-x[n-1], y[0]-y[n-1]) < 1e-10
	srcVn, srcUt := buildSourceInfluenceMatrices(x, y)
	panel := &precomputedPanel{
		n:        n,
		x:        x,
		y:        y,
		s:        s,
		leIdx:    leIdx,
		tc:       tc,
		closedTE: closedTE,
		lu:       lu,
		srcVn:    srcVn,
		srcUt:    srcUt,
		gam0:     sol0[:n],
		gam90:    sol90[:n],
		cond:     lu.CondEst,
	}
	inviscidPanelCacheMu.Lock()
	if existing, ok := inviscidPanelCache[cacheKey]; ok {
		inviscidPanelCacheMu.Unlock()
		return existing, nil
	}
	if len(inviscidPanelOrder) >= maxInviscidPanelCache {
		evict := inviscidPanelOrder[0]
		inviscidPanelOrder = inviscidPanelOrder[1:]
		delete(inviscidPanelCache, evict)
	}
	inviscidPanelCache[cacheKey] = panel
	inviscidPanelOrder = append(inviscidPanelOrder, cacheKey)
	inviscidPanelCacheMu.Unlock()
	return panel, nil
}

// SolvePolar computes a 2D viscous or inviscid airfoil polar over the given alphas [rad].
func SolvePolar(ctx context.Context, sec *aero.AirfoilSection, mach, re float64, alphas []float64, cfg AirfoilSolverConfig, opts ...aero.SolveOption) (*PolarResult, error) {
	t0 := time.Now()
	o := aero.ApplyOptions(opts)
	if cfg.NCrit <= 0 {
		cfg.NCrit = 9.0
	}
	if cfg.ForcedTripUp <= 0 {
		cfg.ForcedTripUp = 1.0
	}
	if cfg.ForcedTripLow <= 0 {
		cfg.ForcedTripLow = 1.0
	}
	if math.IsNaN(mach) || math.IsInf(mach, 0) || math.IsNaN(re) || math.IsInf(re, 0) {
		return nil, errors.New("l1: non-finite Mach or Reynolds number")
	}
	if mach < 0 {
		mach = 0
	}
	if mach >= 0.85 {
		mach = 0.85
	}
	if re <= 0 {
		re = 1e6
	}

	panel, err := buildInviscidPanel(sec)
	if err != nil {
		return nil, err
	}

	pts := make([]AirfoilPointResult, len(alphas))
	for _, alpha := range alphas {
		if math.IsNaN(alpha) || math.IsInf(alpha, 0) {
			return nil, errors.New("l1: non-finite angle of attack")
		}
	}
	if o.Progress == nil && len(alphas) >= 4 {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		linalg.ParallelFor(ctx, 0, len(alphas), o.MaxWorkers, func(iStart, iEnd int) {
			for idx := iStart; idx < iEnd; idx++ {
				pts[idx] = solveSingleAlpha(panel, alphas[idx], mach, re, cfg)
			}
		})
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
	} else {
		for idx, alpha := range alphas {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			pts[idx] = solveSingleAlpha(panel, alpha, mach, re, cfg)
			if o.Progress != nil {
				o.Progress(model.ProgressEvent{
					RunID:     o.RunID,
					SolverID:  "aero.l1.xfoil",
					Stage:     "polar",
					Completed: idx + 1,
					Total:     len(alphas),
				})
			}
		}
	}

	res := &PolarResult{
		AirfoilID: sec.ID,
		Mach:      mach,
		Re:        re,
		Points:    pts,
	}
	if len(pts) > 0 {
		res.CdMin = math.Inf(1)
		res.ClMax = math.Inf(-1)
	}

	// Fit linear Cl_alpha and alpha_0L near alpha in [-4 deg, +6 deg]
	var sumA, sumCl, sumA2, sumACl float64
	var linN float64
	for _, p := range pts {
		if p.Cl > res.ClMax {
			res.ClMax = p.Cl
			res.AlphaStall = p.Alpha
		}
		if p.Cd < res.CdMin {
			res.CdMin = p.Cd
		}
		if p.Alpha >= -0.07 && p.Alpha <= 0.11 {
			sumA += p.Alpha
			sumCl += p.Cl
			sumA2 += p.Alpha * p.Alpha
			sumACl += p.Alpha * p.Cl
			linN++
		}
	}
	if linN >= 2 {
		denom := linN*sumA2 - sumA*sumA
		if math.Abs(denom) > 1e-12 {
			res.ClAlpha = (linN*sumACl - sumA*sumCl) / denom
			cl0 := (sumCl - res.ClAlpha*sumA) / linN
			if math.Abs(res.ClAlpha) > 1e-6 {
				res.Alpha0L = -cl0 / res.ClAlpha
			}
		}
	}
	res.Diag = model.SolverDiagnostics{
		Converged:  true,
		Iterations: len(alphas),
		CondEst:    panel.cond,
		ElapsedNs:  time.Since(t0).Nanoseconds(),
	}
	return res, nil
}

func solveSingleAlpha(p *precomputedPanel, alpha, mach, re float64, cfg AirfoilSolverConfig) AirfoilPointResult {
	t0 := time.Now()
	n := p.n
	ca, sa := math.Cos(alpha), math.Sin(alpha)

	ue := make([]float64, n)
	cp := make([]float64, n)
	cf := make([]float64, n)
	dstar := make([]float64, n)
	theta := make([]float64, n)

	beta := math.Sqrt(1.0 - mach*mach)
	ktFac := (mach * mach) / (1.0 + beta)

	cpMin := math.Inf(-1)
	cpMax := math.Inf(1)
	if mach > 1e-3 {
		// Physical vacuum pressure floor Cp_vac = -2/(gamma*M^2) and isentropic stagnation cap.
		cpMin = -1.4285714285714286 / (mach * mach)
		cpMax = (math.Pow(1.0+0.2*mach*mach, 3.5) - 1.0) / (0.7 * mach * mach)
	}

	computeCp := func(q []float64) {
		for i := 0; i < n; i++ {
			cpInc := 1.0 - q[i]*q[i]
			if mach > 1e-3 {
				denom := beta + 0.5*ktFac*cpInc
				if denom < 0.15 {
					denom = 0.15
				}
				cpi := cpInc / denom
				if cpi < cpMin {
					cpi = cpMin
				} else if cpi > cpMax {
					cpi = cpMax
				}
				cp[i] = cpi
			} else {
				cp[i] = cpInc
			}
		}
	}

	for i := 0; i < n; i++ {
		ue[i] = p.gam0[i]*ca + p.gam90[i]*sa
	}
	computeCp(ue)

	// Integrate inviscid Cp for Cl and Cm_c4.
	cl, cmC4 := integrateCp(p.x, p.y, cp, alpha)

	xtrUp, xtrLow := 1.0, 1.0
	xsepUp, xsepLow := 1.0, 1.0
	lsbBurstUp, lsbBurstLow := false, false
	var cd, cdf, cdp float64
	iters := 1
	converged := true

	if cfg.Viscous {
		const (
			maxViscIters = 10
			relaxOmega   = 0.45
			convTol      = 1.5e-4
		)
		m := n + 1
		need := m + 2*(n-1) + 10*n
		bufPtr := l1WorkPool.Get().(*[]float64)
		slab := *bufPtr
		if cap(slab) < need {
			slab = make([]float64, need)
		} else {
			slab = slab[:need]
			clear(slab)
		}
		defer func() {
			*bufPtr = slab
			l1WorkPool.Put(bufPtr)
		}()
		off := 0
		nextSlice := func(sz int) []float64 {
			s := slab[off : off+sz]
			off += sz
			return s
		}
		rhs := nextSlice(m)
		sigma := nextSlice(n - 1)
		sigmaNew := nextSlice(n - 1)
		mNode := nextSlice(n)
		mSmooth := nextSlice(n)
		vnNeed := nextSlice(n)
		psiVisc := nextSlice(n)
		psiPrev := nextSlice(n)
		vnPV := nextSlice(n)
		utPV := nextSlice(n)
		sBuf := nextSlice(n)
		xBuf := nextSlice(n)
		uBuf := nextSlice(n)

		var blUp, blLow surfaceBLResult

		for iter := 0; iter < maxViscIters; iter++ {
			iters = iter + 1
			// Symmetric stagnation-point search outward from LE so alpha=0 on
			// symmetric airfoils always selects the exact LE index.
			stagIdx := findStagnationIndex(ue, p.leIdx, n)

			// Upper surface marches from stagIdx -> 0 (TE upper).
			nUp := stagIdx + 1
			sUp := sBuf[:nUp]
			xUp := xBuf[:nUp]
			uUp := uBuf[:nUp]
			sUp[0] = 0
			for k := 0; k < nUp; k++ {
				idx := stagIdx - k
				xUp[k] = p.x[idx]
				uUp[k] = math.Abs(ue[idx])
				if k > 0 {
					sUp[k] = sUp[k-1] + math.Hypot(p.x[idx]-p.x[idx+1], p.y[idx]-p.y[idx+1])
				}
			}
			blUp = marchSurfaceBL(sUp, xUp, uUp, re, cfg.NCrit, cfg.ForcedTripUp)

			// Lower surface marches from stagIdx -> n-1 (TE lower).
			nLow := n - stagIdx
			sLow := sBuf[:nLow]
			xLow := xBuf[:nLow]
			uLow := uBuf[:nLow]
			sLow[0] = 0
			for k := 0; k < nLow; k++ {
				idx := stagIdx + k
				xLow[k] = p.x[idx]
				uLow[k] = math.Abs(ue[idx])
				if k > 0 {
					sLow[k] = sLow[k-1] + math.Hypot(p.x[idx]-p.x[idx-1], p.y[idx]-p.y[idx-1])
				}
			}
			blLow = marchSurfaceBL(sLow, xLow, uLow, re, cfg.NCrit, cfg.ForcedTripLow)

			// Copy BL distributions onto full contour.
			for k := 0; k < nUp; k++ {
				idx := stagIdx - k
				cf[idx] = blUp.cf[k]
				dstar[idx] = blUp.dstar[k]
				theta[idx] = blUp.theta[k]
				mNode[idx] = math.Min(0.05, math.Abs(ue[idx])*blUp.dstar[k])
			}
			for k := 0; k < nLow; k++ {
				idx := stagIdx + k
				cf[idx] = blLow.cf[k]
				dstar[idx] = blLow.dstar[k]
				theta[idx] = blLow.theta[k]
				mNode[idx] = math.Min(0.05, math.Abs(ue[idx])*blLow.dstar[k])
			}

			// Symmetric 3-point smoothing of mass defect m = |u_e|*delta* along each
			// surface prevents discrete differentiation spikes at laminar->turbulent transition.
			copy(mSmooth, mNode)
			for pass := 0; pass < 2; pass++ {
				for i := 1; i < n-1; i++ {
					if i == stagIdx {
						continue
					}
					mSmooth[i] = 0.25*mNode[i-1] + 0.50*mNode[i] + 0.25*mNode[i+1]
				}
				copy(mNode, mSmooth)
			}

			// Source-panel transpiration blowing velocity sigma_j = d(|u_e|*delta*)/ds.
			for j := 0; j < n-1; j++ {
				dsj := math.Max(1e-5, p.s[j+1]-p.s[j])
				var sig float64
				if j < stagIdx {
					sig = (mNode[j] - mNode[j+1]) / dsj
				} else {
					sig = (mNode[j+1] - mNode[j]) / dsj
				}
				sigmaNew[j] = math.Max(-0.08, math.Min(0.08, sig))
			}

			maxDiff := 0.0
			for j := 0; j < n-1; j++ {
				sigma[j] += relaxOmega * (sigmaNew[j] - sigma[j])
			}

			// Evaluate consistent normal and tangential velocities from relaxed sigma.
			applySourceInfluenceInto(p.n, p.srcVn, p.srcUt, sigma, vnPV, utPV)
			for i := 0; i < n; i++ {
				var sigNode float64
				switch i {
				case 0:
					sigNode = sigma[0]
				case n - 1:
					sigNode = sigma[n-2]
				default:
					sigNode = 0.5 * (sigma[i-1] + sigma[i])
				}
				vnNeed[i] = 0.5*sigNode - vnPV[i]
			}
			// Remove tiny discrete quadrature drift so oint vnNeed ds == 0 identically.
			var netFlux float64
			for j := 0; j < n-1; j++ {
				dsj := p.s[j+1] - p.s[j]
				netFlux += 0.5 * (vnNeed[j] + vnNeed[j+1]) * dsj
			}
			if totalS := p.s[n-1]; totalS > 1e-9 {
				drift := netFlux / totalS
				for i := range vnNeed {
					vnNeed[i] -= drift
				}
			}

			// Integrate psiVisc symmetrically outward from leIdx (dPsi/ds_contour = vnNeed).
			copy(psiPrev, psiVisc)
			for i := range psiVisc {
				psiVisc[i] = 0
			}
			for i := p.leIdx + 1; i < n; i++ {
				dsj := p.s[i] - p.s[i-1]
				psiVisc[i] = psiVisc[i-1] + 0.5*(vnNeed[i-1]+vnNeed[i])*dsj
			}
			for i := p.leIdx - 1; i >= 0; i-- {
				dsj := p.s[i+1] - p.s[i]
				psiVisc[i] = psiVisc[i+1] - 0.5*(vnNeed[i]+vnNeed[i+1])*dsj
			}
			if p.closedTE {
				// Symmetrize closed-TE streamfunction value between upper and lower approaches.
				psiVisc[0] = 0.5 * (psiVisc[0] + psiVisc[n-1])
				psiVisc[n-1] = 0
			}
			for i := 0; i < n; i++ {
				if d := math.Abs(psiVisc[i] - psiPrev[i]); d > maxDiff {
					maxDiff = d
				}
			}

			// Re-solve inviscid panel system with updated transpiration RHS using cached LU.
			for i := 0; i < n; i++ {
				if p.closedTE && i == n-1 {
					rhs[i] = 0
					continue
				}
				rhs[i] = -(p.y[i]*ca - p.x[i]*sa) + psiVisc[i]
			}
			rhs[n] = 0 // Kutta condition gamma_0 + gamma_{n-1} = 0
			sol, err := p.lu.Solve(rhs)
			if err != nil {
				converged = false
				break
			}
			for i := 0; i < n; i++ {
				ue[i] = sol[i] + utPV[i]
			}
			if maxDiff < convTol && iter >= 2 {
				break
			}
		}

		// Recompute surface Cp, Cl, and Cm_c4 from converged viscous-inviscid velocity field.
		computeCp(ue)
		cl, cmC4 = integrateCp(p.x, p.y, cp, alpha)

		xtrUp = blUp.xTr
		xsepUp = blUp.xSep
		lsbBurstUp = blUp.lsbBurst
		xtrLow = blLow.xTr
		xsepLow = blLow.xSep
		lsbBurstLow = blLow.lsbBurst

		// Squire-Young total drag at TE from upper + lower wakes:
		// Cd = 2 * theta_TE * (ue_TE / U_inf)^((H_TE + 5)/2).
		// Use the actual edge velocity at the TE station so Squire-Young invariance
		// cancels inviscid TE deceleration consistently.
		ueTEUp := math.Max(0.25, math.Min(1.15, blUp.ueTE))
		ueTELow := math.Max(0.25, math.Min(1.15, blLow.ueTE))
		cdUp := 2.0 * blUp.thetaTE * math.Pow(ueTEUp, 0.5*(blUp.hTE+5.0))
		cdLow := 2.0 * blLow.thetaTE * math.Pow(ueTELow, 0.5*(blLow.hTE+5.0))
		cd = cdUp + cdLow

		// Skin friction drag Cdf.
		cdf = blUp.cdf + blLow.cdf
		if cd < cdf*1.05 {
			cd = cdf * 1.05
		}

		// Sign-preserving Kirchhoff separated-flow attenuation when either surface separates.
		xsepMin := math.Min(xsepUp, xsepLow)
		if xsepMin < 0.98 {
			fSep := 0.5 * (1.0 + math.Sqrt(math.Max(0.05, xsepMin)))
			cl *= fSep * fSep
			cd += 0.12 * (1.0 - xsepMin) * (1.0 - xsepMin) * math.Sin(math.Abs(alpha))
		}
		// Korn transonic wave drag rise above critical Mach M_cr.
		if mach > 0.45 {
			mdd := 0.87 - p.tc - math.Abs(cl)/10.0
			mcr := mdd - math.Cbrt(0.1/80.0)
			if mach > mcr {
				dm := math.Min(mach-mcr, 0.18)
				cd += 20.0 * dm * dm * dm * dm
				shockFactor := 1.0 / (1.0 + 3.0*dm)
				cl *= shockFactor
			}
		}
		cdp = math.Max(0, cd-cdf)
	}

	xOut := make([]float64, n)
	yOut := make([]float64, n)
	copy(xOut, p.x)
	copy(yOut, p.y)

	return AirfoilPointResult{
		Alpha:         alpha,
		Mach:          mach,
		Re:            re,
		Cl:            cl,
		Cd:            cd,
		Cdp:           cdp,
		Cdf:           cdf,
		CmC4:          cmC4,
		XtrUpper:      xtrUp,
		XtrLow:        xtrLow,
		XsepUpper:     xsepUp,
		XsepLow:       xsepLow,
		LSBBurstUpper: lsbBurstUp,
		LSBBurstLow:   lsbBurstLow,
		X:             xOut,
		Y:             yOut,
		Cp:            cp,
		Cf:            cf,
		DeltaStar:     dstar,
		Theta:         theta,
		Diag: model.SolverDiagnostics{
			Converged:  converged,
			Iterations: iters,
			CondEst:    p.cond,
			ElapsedNs:  time.Since(t0).Nanoseconds(),
		},
	}
}

// buildSourceInfluenceMatrices precomputes the geometry-only n x (n-1)
// principal-value normal and tangential velocity influence matrices for
// constant-strength transpiration source panels.
func buildSourceInfluenceMatrices(x, y []float64) (srcVn, srcUt []float64) {
	n := len(x)
	m := n - 1
	slab := make([]float64, 2*n*m)
	srcVn = slab[:n*m]
	srcUt = slab[n*m:]
	const inv2Pi = 1.0 / (2.0 * math.Pi)
	const inv4Pi = 1.0 / (4.0 * math.Pi)

	aux := make([]float64, 3*m+2*n)
	sx := aux[0:m]
	sy := aux[m : 2*m]
	ds := aux[2*m : 3*m]
	tx := aux[3*m : 3*m+n]
	ty := aux[3*m+n : 3*m+2*n]
	for j := 0; j < m; j++ {
		dx := x[j+1] - x[j]
		dy := y[j+1] - y[j]
		d := math.Hypot(dx, dy)
		ds[j] = d
		if d > 1e-14 {
			sx[j] = dx / d
			sy[j] = dy / d
		}
	}

	for i := 0; i < n; i++ {
		switch i {
		case 0:
			tx[i], ty[i] = sx[0], sy[0]
		case n - 1:
			tx[i], ty[i] = sx[m-1], sy[m-1]
		default:
			ax := sx[i-1] + sx[i]
			ay := sy[i-1] + sy[i]
			am := math.Hypot(ax, ay)
			if am > 1e-12 {
				tx[i], ty[i] = ax/am, ay/am
			} else {
				tx[i], ty[i] = sx[i], sy[i]
			}
		}
	}

	for i := 0; i < n; i++ {
		xi, yi := x[i], y[i]
		txi, tyi := tx[i], ty[i]
		rowOff := i * m
		for j := 0; j < m; j++ {
			dsj := ds[j]
			if j == i || j+1 == i || dsj < 1e-14 {
				continue
			}
			sxj, syj := sx[j], sy[j]
			rx := xi - x[j]
			ry := yi - y[j]
			xp := rx*sxj + ry*syj
			yp := -rx*syj + ry*sxj

			x1 := xp
			x2 := xp - dsj
			yp2 := yp * yp
			r1sq := x1*x1 + yp2
			r2sq := x2*x2 + yp2
			if r1sq < 1e-22 || r2sq < 1e-22 {
				continue
			}

			uLoc := inv4Pi * math.Log(r1sq/r2sq)
			var vLoc float64
			if math.Abs(yp) > 1e-14 {
				// Exact identity: atan2(x1, yp) - atan2(x2, yp) == atan2((x1-x2)*yp, x1*x2 + yp^2)
				// since both angles lie in the same half-plane of yp, halving Atan2 calls.
				vLoc = inv2Pi * math.Atan2(dsj*yp, x1*x2+yp2)
			}
			vx := uLoc*sxj - vLoc*syj
			vy := uLoc*syj + vLoc*sxj
			srcVn[rowOff+j] = vx*tyi - vy*txi
			srcUt[rowOff+j] = vx*txi + vy*tyi
		}
	}
	return srcVn, srcUt
}

func applySourceInfluenceInto(n int, srcVn, srcUt, sigma, vnPV, utPV []float64) {
	m := n - 1
	for i := 0; i < n; i++ {
		rowVn := srcVn[i*m : (i+1)*m]
		rowUt := srcUt[i*m : (i+1)*m]
		var vn, ut float64
		for j := 0; j < m; j++ {
			s := sigma[j]
			vn += rowVn[j] * s
			ut += rowUt[j] * s
		}
		vnPV[i] = vn
		utPV[i] = ut
	}
}

// findStagnationIndex searches symmetrically outward from leIdx so symmetric
// airfoils at alpha = 0 select leIdx identically without directional bias.
func findStagnationIndex(ue []float64, leIdx, n int) int {
	stagIdx := leIdx
	bestAbs := math.Abs(ue[leIdx])
	maxOff := n / 6
	for d := 1; d <= maxOff; d++ {
		iL := leIdx - d
		iR := leIdx + d
		var aL, aR float64
		hasL := iL >= 2
		hasR := iR <= n-3
		if hasL {
			aL = math.Abs(ue[iL])
		}
		if hasR {
			aR = math.Abs(ue[iR])
		}
		if hasL && hasR {
			if aL < bestAbs && aL <= aR {
				bestAbs = aL
				stagIdx = iL
			} else if aR < bestAbs && aR < aL {
				bestAbs = aR
				stagIdx = iR
			}
		} else if hasL && aL < bestAbs {
			bestAbs = aL
			stagIdx = iL
		} else if hasR && aR < bestAbs {
			bestAbs = aR
			stagIdx = iR
		}
	}
	return stagIdx
}

func integrateCp(x, y, cp []float64, alpha float64) (cl, cmC4 float64) {
	n := len(x)
	var cx, cy, cm float64
	for i := 0; i < n-1; i++ {
		dx := x[i+1] - x[i]
		dy := y[i+1] - y[i]
		xm := 0.5 * (x[i] + x[i+1])
		ym := 0.5 * (y[i] + y[i+1])
		cpm := 0.5 * (cp[i] + cp[i+1])
		// Contour runs TE-upper -> LE -> TE-lower (CCW), so outward normal is (dy, -dx).
		// Pressure force on body = -Cp * n_out * ds = (-Cp*dy, +Cp*dx).
		fx := -cpm * dy
		fy := cpm * dx
		cx += fx
		cy += fy
		// Nose-up pitching moment about (0.25, 0): m = -(xm-0.25)*fy + ym*fx
		cm += -(xm-0.25)*fy + ym*fx
	}
	ca, sa := math.Cos(alpha), math.Sin(alpha)
	cl = cy*ca - cx*sa
	return cl, cm
}

var _ = math3d.Vec2{}
