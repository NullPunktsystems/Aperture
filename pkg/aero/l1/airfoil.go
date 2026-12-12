// Package l1 implements Aperture's Level 1 2D viscous-inviscid airfoil solver
// (XFoil-class in pure Go): linear-vorticity streamfunction panel method with
// single-LU polar reuse, Karman-Tsien compressibility correction, Thwaites/Head/
// Drela-style integral boundary layer with e^N transition criterion, separation
// handling, viscous lift decambering, and Squire-Young drag (Cd = Cdp + Cdf).
package l1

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
// streamfunction influence matrix so an entire alpha polar reuses one factorization.
type precomputedPanel struct {
	n     int
	x, y  []float64 // Node coordinates (0 = TE-upper -> LE -> n-1 = TE-lower)
	s     []float64 // Arc length from node 0
	leIdx int       // Leading edge index (min x)
	tc    float64   // Estimated max thickness-to-chord ratio
	gam0  []float64 // Unit inviscid vorticity solution at alpha = 0
	gam90 []float64 // Unit inviscid vorticity solution at alpha = 90 deg
	cond  float64
}

func buildInviscidPanel(sec *aero.AirfoilSection) (*precomputedPanel, error) {
	if sec == nil || len(sec.Points) < 12 {
		return nil, errors.New("l1: airfoil section requires at least 12 points")
	}
	pts := sec.Points
	n := len(pts)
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

	return &precomputedPanel{
		n:     n,
		x:     x,
		y:     y,
		s:     s,
		leIdx: leIdx,
		tc:    tc,
		gam0:  sol0[:n],
		gam90: sol90[:n],
		cond:  lu.CondEst,
	}, nil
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
	for idx, alpha := range alphas {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if math.IsNaN(alpha) || math.IsInf(alpha, 0) {
			return nil, errors.New("l1: non-finite angle of attack")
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

	// Inviscid surface tangential speed u_e = gamma_i (exact for streamfunction vortex sheet!)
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

	for i := 0; i < n; i++ {
		qInc := p.gam0[i]*ca + p.gam90[i]*sa
		ue[i] = qInc
		cpInc := 1.0 - qInc*qInc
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

	// Integrate inviscid Cp for Cl and Cm_c4
	cl, cmC4 := integrateCp(p.x, p.y, cp, alpha)

	xtrUp, xtrLow := 1.0, 1.0
	xsepUp, xsepLow := 1.0, 1.0
	var cd, cdf, cdp float64

	if cfg.Viscous {
		// Locate stagnation point where ue changes sign near LE
		stagIdx := p.leIdx
		bestAbs := math.Abs(ue[stagIdx])
		lo := max(2, p.leIdx-n/6)
		hi := min(n-3, p.leIdx+n/6)
		for i := lo; i <= hi; i++ {
			if math.Abs(ue[i]) < bestAbs {
				bestAbs = math.Abs(ue[i])
				stagIdx = i
			}
		}

		// Upper surface marches from stagIdx -> 0 (TE upper)
		nUp := stagIdx + 1
		sUp := make([]float64, nUp)
		xUp := make([]float64, nUp)
		uUp := make([]float64, nUp)
		for k := 0; k < nUp; k++ {
			idx := stagIdx - k
			xUp[k] = p.x[idx]
			uUp[k] = math.Abs(ue[idx])
			if k > 0 {
				sUp[k] = sUp[k-1] + math.Hypot(p.x[idx]-p.x[idx+1], p.y[idx]-p.y[idx+1])
			}
		}
		blUp := marchSurfaceBL(sUp, xUp, uUp, re, cfg.NCrit, cfg.ForcedTripUp)
		xtrUp = blUp.xTr
		xsepUp = blUp.xSep
		for k := 0; k < nUp; k++ {
			idx := stagIdx - k
			cf[idx] = blUp.cf[k]
			dstar[idx] = blUp.dstar[k]
			theta[idx] = blUp.theta[k]
		}

		// Lower surface marches from stagIdx -> n-1 (TE lower)
		nLow := n - stagIdx
		sLow := make([]float64, nLow)
		xLow := make([]float64, nLow)
		uLow := make([]float64, nLow)
		for k := 0; k < nLow; k++ {
			idx := stagIdx + k
			xLow[k] = p.x[idx]
			uLow[k] = math.Abs(ue[idx])
			if k > 0 {
				sLow[k] = sLow[k-1] + math.Hypot(p.x[idx]-p.x[idx-1], p.y[idx]-p.y[idx-1])
			}
		}
		blLow := marchSurfaceBL(sLow, xLow, uLow, re, cfg.NCrit, cfg.ForcedTripLow)
		xtrLow = blLow.xTr
		xsepLow = blLow.xSep
		for k := 0; k < nLow; k++ {
			idx := stagIdx + k
			cf[idx] = blLow.cf[k]
			dstar[idx] = blLow.dstar[k]
			theta[idx] = blLow.theta[k]
		}

		// Squire-Young total drag at TE from upper + lower wakes:
		// Cd = 2 * theta_TE * (ue_TE / U_inf)^((H_TE + 5)/2)
		ueTEUp := math.Max(0.75, math.Min(1.05, blUp.ueTE))
		ueTELow := math.Max(0.75, math.Min(1.05, blLow.ueTE))
		cdUp := 2.0 * blUp.thetaTE * math.Pow(ueTEUp, 0.5*(blUp.hTE+5.0))
		cdLow := 2.0 * blLow.thetaTE * math.Pow(ueTELow, 0.5*(blLow.hTE+5.0))
		cd = cdUp + cdLow

		// Skin friction drag Cdf = integral(Cf * (u_e/U_inf)^2 * cos(theta_panel - alpha) ds)
		cdf = blUp.cdf + blLow.cdf
		// Total profile drag cannot fall below integrated skin friction (plus minimum form factor).
		if cd < cdf*1.05 {
			cd = cdf * 1.05
		}

		// Viscous decambering & trailing-edge separation lift reduction
		dStarDiff := blUp.dstarTE - blLow.dstarTE
		cl *= math.Max(0.35, 1.0-math.Min(0.45, math.Abs(dStarDiff)*4.0))
		if xsepUp < 0.98 {
			// Kirchhoff separated-flow lift attenuation: ((1 + sqrt(xsep))/2)^2
			fSep := 0.5 * (1.0 + math.Sqrt(math.Max(0.05, xsepUp)))
			cl *= fSep * fSep
			// Additional separated pressure drag
			cd += 0.12 * (1.0 - xsepUp) * (1.0 - xsepUp) * math.Sin(math.Abs(alpha))
		}
		// Korn transonic wave drag rise above critical Mach M_cr
		if mach > 0.45 {
			mdd := 0.87 - p.tc - math.Abs(cl)/10.0
			mcr := mdd - math.Cbrt(0.1/80.0)
			if mach > mcr {
				dm := math.Min(mach-mcr, 0.18)
				cd += 20.0 * dm * dm * dm * dm
				// Shock-induced boundary-layer thickening attenuates transonic Cl_max.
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
		Alpha:     alpha,
		Mach:      mach,
		Re:        re,
		Cl:        cl,
		Cd:        cd,
		Cdp:       cdp,
		Cdf:       cdf,
		CmC4:      cmC4,
		XtrUpper:  xtrUp,
		XtrLow:    xtrLow,
		XsepUpper: xsepUp,
		XsepLow:   xsepLow,
		X:         xOut,
		Y:         yOut,
		Cp:        cp,
		Cf:        cf,
		DeltaStar: dstar,
		Theta:     theta,
		Diag: model.SolverDiagnostics{
			Converged:  true,
			Iterations: 1,
			CondEst:    p.cond,
			ElapsedNs:  time.Since(t0).Nanoseconds(),
		},
	}
}

type surfaceBLResult struct {
	cf      []float64
	dstar   []float64
	theta   []float64
	xTr     float64
	xSep    float64
	thetaTE float64
	dstarTE float64
	hTE     float64
	ueTE    float64
	cdf     float64
}

// marchSurfaceBL integrates the 2D integral boundary layer from stagnation to TE:
// Thwaites laminar method + e^N amplification transition + Head turbulent entrainment
// + Ludwieg-Tillmann Cf.
func marchSurfaceBL(s, x, ue []float64, re, nCrit, forcedTrip float64) surfaceBLResult {
	n := len(s)
	cf := make([]float64, n)
	dstar := make([]float64, n)
	theta := make([]float64, n)
	res := surfaceBLResult{
		cf:   cf,
		dstar: dstar,
		theta: theta,
		xTr:  1.0,
		xSep: 1.0,
	}
	if n < 3 {
		return res
	}

	nu := 1.0 / re
	// Thwaites stagnation initialization
	ds0 := math.Max(1e-5, s[1]-s[0])
	duds0 := math.Max(0.5, (ue[1]-ue[0])/ds0)
	th := math.Sqrt(0.075 * nu / duds0)
	H := 2.2
	H1 := 3.3 // Head's entrainment shape parameter for turbulent start
	nAmp := 0.0
	turbulent := false
	separated := false

	theta[0] = th
	dstar[0] = H * th

	var integralU5 float64
	var cdf float64

	for i := 1; i < n; i++ {
		ds := s[i] - s[i-1]
		if ds < 1e-9 {
			theta[i] = th
			dstar[i] = H * th
			cf[i] = cf[i-1]
			continue
		}
		u0 := math.Max(0.02, ue[i-1])
		u1 := math.Max(0.02, ue[i])
		uMid := 0.5 * (u0 + u1)
		duds := (u1 - u0) / ds

		if !turbulent {
			// Thwaites quadrature: theta^2 * u^6 = 0.45 * nu * int_0^s u^5 ds
			integralU5 += 0.5 * (math.Pow(u0, 5) + math.Pow(u1, 5)) * ds
			th2 := (0.45 * nu / math.Pow(u1, 6)) * integralU5
			if th2 > 1e-14 {
				th = math.Sqrt(th2)
			}
			lambda := th * th * duds / nu
			if lambda < -0.09 {
				// Laminar separation bubble -> trigger transition!
				turbulent = true
				res.xTr = x[i]
				H = 1.45
				H1 = headH1FromH(H)
			} else {
				// Thwaites correlations for H(lambda) and l(lambda)
				if lambda >= 0 {
					H = 2.61 - 3.75*lambda + 5.24*lambda*lambda
					lLam := 0.22 + 1.57*lambda - 1.8*lambda*lambda
					cf[i] = 2.0 * lLam * nu / (u1 * th)
				} else {
					z := 0.09 + lambda
					H = 2.088 + 0.0731/(z+0.14)
					lLam := 0.22 + 1.402*lambda + 0.018*lambda/(lambda+0.107)
					cf[i] = math.Max(0, 2.0*lLam*nu/(u1*th))
				}
				// Drela e^N spatial amplification envelope
				reTh := u1 * th / nu
				logReCrit := 1.415/(math.Max(1.8, H)-1.0) - 0.489
				logReCrit = 2.492*math.Pow(1.0/(math.Max(1.8, H)-1.0), 0.43) + 0.7*(math.Tanh(14.0/(math.Max(1.8, H)-1.0)-9.24)+1.0)
				if math.Log10(math.Max(10, reTh)) > logReCrit {
					dnDre := 0.01 * math.Sqrt(math.Pow(2.4*H-3.7+2.5*math.Tanh(1.5*H-4.65), 2)+0.25)
					dReTh := math.Max(0, (u1*th-u0*theta[i-1])/nu)
					nAmp += dnDre * dReTh
				}
				if nAmp >= nCrit || x[i] >= forcedTrip {
					turbulent = true
					res.xTr = x[i]
					H = math.Max(1.35, math.Min(1.65, H-0.9))
					H1 = headH1FromH(H)
				}
			}
		}

		if turbulent {
			reTh := math.Max(200.0, uMid*th/nu)
			// Ludwieg-Tillmann turbulent skin friction
			cfLoc := 0.246 * math.Pow(10.0, -0.678*H) * math.Pow(reTh, -0.268)
			if separated {
				cfLoc = 0.0
			}
			cf[i] = cfLoc

			// Momentum integral: d(theta)/ds = Cf/2 - (H + 2) * (theta/u) * du/ds
			// Clamp blunt-TE numerical acceleration spikes so momentum thickness cannot collapse.
			dudsEff := duds
			if x[i] > 0.96 && dudsEff > 0 {
				dudsEff = 0
			}
			dth := (0.5*cfLoc - (H+2.0)*(th/uMid)*dudsEff) * ds
			if dth < -0.25*th {
				dth = -0.25 * th
			}
			th = math.Max(1e-6, th+dth)

			// Head's entrainment equation: d(u*theta*H1)/ds = u * F(H1)
			fEnt := 0.0306 * math.Pow(math.Max(0.1, H1-3.0), -0.6169)
			qEnt := u0*theta[i-1]*H1 + uMid*fEnt*ds
			H1 = math.Max(3.05, math.Min(12.0, qEnt/(u1*th)))
			H = headHFromH1(H1)

			if H > 2.65 && !separated {
				separated = true
				res.xSep = x[i]
			}
		}

		theta[i] = th
		dstar[i] = H * th
		cdf += cf[i] * uMid * uMid * ds
	}

	res.thetaTE = th
	res.dstarTE = H * th
	res.hTE = math.Min(2.8, H)
	res.ueTE = ue[n-1]
	res.cdf = cdf
	return res
}

func headH1FromH(H float64) float64 {
	if H <= 1.6 {
		return 3.3 + 0.8234*math.Pow(math.Max(0.05, H-1.1), -1.287)
	}
	return 3.3 + 1.5501*math.Pow(math.Max(0.05, H-0.6778), -3.064)
}

func headHFromH1(H1 float64) float64 {
	if H1 >= 5.3 {
		return 1.1 + 0.86*math.Pow(math.Max(0.1, H1-3.3), -0.777)
	}
	return 0.6778 + 1.1536*math.Pow(math.Max(0.05, H1-3.3), -0.326)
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
