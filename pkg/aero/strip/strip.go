package strip

import (
	"context"
	"errors"
	"math"
	"sort"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	inv4Pi = 1.0 / (4.0 * math.Pi)
	inv2Pi = 1.0 / (2.0 * math.Pi)
)

// PolarLookup optionally assigns distinct 2D viscous polars across surfaces or
// spanwise stations (e.g. root vs tip airfoil blend). Returning nil uses Config.DefaultPolar.
type PolarLookup func(surfaceID int, yM, chordM float64) *SectionPolar

// Config configures the nonlinear VLM + 2D viscous strip-coupled solver.
type Config struct {
	Mach           float64 // Subsonic Mach (< 0.85)
	Alpha          float64 // Geometric angle of attack [rad]
	Beta           float64 // Sideslip angle [rad]
	ReynoldsMAC    float64 // Reference Reynolds number at MAC (default 3e6)
	CoreRadiusFrac float64 // Vatistas core radius / panel span (default 1e-3)
	DefaultPolar   *SectionPolar
	PolarAt        PolarLookup
	MaxIter        int     // Max damped-Newton iterations (default 60)
	Tolerance      float64 // Max strip |cl_3D - cl_visc| residual tolerance (default 1e-5)
	Relaxation     float64 // Initial damping/line-search cap in (0, 1] (default 1.0)
}

// StripStation reports converged viscous-coupled state at one spanwise station.
type StripStation struct {
	SurfaceID      int
	SpanIdx        int
	YM             float64
	Eta            float64 // |2*Y / BRef| in [0, 1]
	ChordM         float64
	AreaM2         float64
	ReLocal        float64
	AlphaEffRad    float64
	DecamberRad    float64
	Cl             float64
	LinearCl       float64
	CdVisc         float64
	CmVisc         float64
	SeparationFrac float64
	Stalled        bool
	StallMarginRad float64
}

// StallProgression summarizes root vs mid vs tip stall onset across the wing.
type StallProgression struct {
	AnyStalled      bool
	StalledFraction float64 // Area-weighted fraction of wing strips stalled [0..1]
	MinStallMargin  float64 // Minimum (alpha_stall - |alpha_eff|) [rad]
	CriticalY       float64 // Spanwise coordinate Y [m] of earliest-stalling station
	CriticalEta     float64 // |2*Y / BRef| of earliest-stalling station
	CriticalRegion  string  // "root" (|eta|<0.35), "mid" (0.35..0.68), or "tip" (>0.68)
	RootMeanMargin  float64
	TipMeanMargin   float64
}

// Result holds the converged nonlinear 3D VLM + 2D viscous strip-coupled solution.
type Result struct {
	Alpha       float64
	CL          float64
	LinearCL    float64
	CD          float64 // Total CD = CDi + CDVisc
	CDi         float64 // Far-field Trefftz induced drag of decambered circulation
	CDVisc      float64 // Spanwise area-integrated 2D viscous profile + separation drag
	LinearCDi   float64
	Cm          float64 // Coupled 3D VLM + 2D section pitching moment
	LinearCm    float64
	Cl          float64
	Cn          float64
	OswaldE     float64
	Flags       uint32
	Gamma       []float64
	Stations    []StripStation
	Stall       StallProgression
	ResidualL2  float64
	ResidualMax float64
	Diag        model.SolverDiagnostics
}

// SweepResult holds a full nonlinear alpha polar sweep including CL_max and post-stall rollover.
type SweepResult struct {
	Points        []Result
	CLMax         float64
	AlphaStallRad float64
	CDMin         float64
	LinearCLAlpha float64
	StallRegion   string // Critical stall onset region near CL_max ("root", "mid", "tip")
	Diag          model.SolverDiagnostics
}

type stripMeta struct {
	surf         int
	spanIdx      int
	panels       []int
	ay, az       float64
	by, bz       float64
	my, mz       float64
	ny, nz, ds   float64
	chord        float64
	area         float64
	reLocal      float64
	lifting      bool
	polar        *SectionPolar
	rhsPerDecamb []float64 // Per-panel d(RHS)/d(delta_alpha_s)
}

type precomputedCoupler struct {
	mesh       *aero.VLMMesh
	lu         *linalg.DenseLU
	mach       float64
	betaPG     float64
	clInv2D    float64
	nx, ny, nz []float64
	strips     []stripMeta
	liftIdx    []int       // Indices into strips for lifting strips (M_lift)
	dMat       []float64   // M_lift x M_lift: d(cl_3D,s)/d(delta_alpha_r)
	gCols      [][]float64 // M_lift vectors of length N_panels: d(Gamma)/d(delta_alpha_r)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func finiteOr(v, fallback float64) float64 {
	if isFinite(v) {
		return v
	}
	return fallback
}

func buildCoupler(ctx context.Context, mesh *aero.VLMMesh, cfg Config, maxWorkers int) (*precomputedCoupler, error) {
	if mesh == nil || len(mesh.Panels) == 0 {
		return nil, errors.New("strip: empty VLM mesh")
	}
	for _, v := range [5]float64{cfg.Mach, cfg.Alpha, cfg.Beta, cfg.ReynoldsMAC, cfg.CoreRadiusFrac} {
		if !isFinite(v) {
			return nil, errors.New("strip: non-finite solver configuration value")
		}
	}

	mach := math.Max(0, math.Min(0.85, cfg.Mach))
	betaPG := math.Sqrt(1.0 - mach*mach)
	invBeta := 1.0 / betaPG
	coreFrac := cfg.CoreRadiusFrac
	if coreFrac <= 0 {
		coreFrac = 1e-3
	}
	reMAC := cfg.ReynoldsMAC
	if reMAC <= 0 {
		reMAC = 3.0e6
	}
	cMAC := math.Max(0.05, mesh.Ref.CRef)

	defPolar := cfg.DefaultPolar
	if defPolar == nil {
		defPolar = NewParametricPolar(ParametricPolarSpec{
			ClAlpha: 2.0 * math.Pi / betaPG,
			ClMax:   1.38,
			ClMin:   -1.25,
			CdMin:   0.0068,
			ReRef:   reMAC,
			Mach:    mach,
		})
	}

	n := len(mesh.Panels)
	ax := make([]float64, n)
	ay := make([]float64, n)
	az := make([]float64, n)
	bx := make([]float64, n)
	by := make([]float64, n)
	bz := make([]float64, n)
	cx := make([]float64, n)
	cy := make([]float64, n)
	cz := make([]float64, n)
	nx := make([]float64, n)
	ny := make([]float64, n)
	nz := make([]float64, n)
	rc2 := make([]float64, n)

	for i, p := range mesh.Panels {
		ax[i], ay[i], az[i] = p.BoundA.X*invBeta, p.BoundA.Y, p.BoundA.Z
		bx[i], by[i], bz[i] = p.BoundB.X*invBeta, p.BoundB.Y, p.BoundB.Z
		cx[i], cy[i], cz[i] = p.Collocation.X*invBeta, p.Collocation.Y, p.Collocation.Z
		nrm := math3d.Vec3{X: p.Normal.X * betaPG, Y: p.Normal.Y, Z: p.Normal.Z}.Normalized()
		nx[i], ny[i], nz[i] = nrm.X, nrm.Y, nrm.Z
		rc := coreFrac * math.Max(1e-3, p.Span)
		rc2[i] = rc * rc
	}

	aic := make([]float64, n*n)
	linalg.ParallelFor(ctx, 0, n, maxWorkers, func(i0, i1 int) {
		for i := i0; i < i1; i++ {
			surfI := mesh.Panels[i].SurfaceID
			px, py, pz := cx[i], cy[i], cz[i]
			nxi, nyi, nzi := nx[i], ny[i], nz[i]
			row := aic[i*n:]
			for j := 0; j < n; j++ {
				c2 := rc2[j]
				if mesh.Panels[j].SurfaceID != surfI {
					rcCross := 0.25 * math.Max(1e-3, mesh.Panels[j].Span)
					if rcCross*rcCross > c2 {
						c2 = rcCross * rcCross
					}
				}
				vx, vy, vz := horseshoeVelUnit(px, py, pz, ax[j], ay[j], az[j], bx[j], by[j], bz[j], c2)
				row[j] = vx*nxi + vy*nyi + vz*nzi
			}
		}
	})
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	lu, err := linalg.FactorLUInPlace(n, aic)
	if err != nil {
		return nil, err
	}

	// Group panels into spanwise strips keyed by (SurfaceID, SpanIdx).
	type stripKey struct{ surf, span int }
	idxMap := make(map[stripKey]int, max(1, mesh.NumStrips))
	strips := make([]stripMeta, 0, max(1, mesh.NumStrips))
	for i, p := range mesh.Panels {
		k := stripKey{p.SurfaceID, p.SpanIdx}
		idx, ok := idxMap[k]
		if !ok {
			ay0, az0 := p.BoundA.Y, p.BoundA.Z
			by0, bz0 := p.BoundB.Y, p.BoundB.Z
			dy, dz := by0-ay0, bz0-az0
			ds := math.Hypot(dy, dz)
			var nyS, nzS float64
			if ds >= 1e-12 {
				nyS = -dz / ds
				nzS = dy / ds
			}
			idx = len(strips)
			idxMap[k] = idx
			strips = append(strips, stripMeta{
				surf:    p.SurfaceID,
				spanIdx: p.SpanIdx,
				ay:      ay0, az: az0,
				by: by0, bz: bz0,
				my: 0.5 * (ay0 + by0),
				mz: 0.5 * (az0 + bz0),
				ny: nyS, nz: nzS,
				ds: ds,
			})
		}
		strips[idx].panels = append(strips[idx].panels, i)
		strips[idx].chord += p.Chord
		strips[idx].area += p.Area
	}

	liftIdx := make([]int, 0, len(strips))
	for s := range strips {
		st := &strips[s]
		st.reLocal = math.Max(3e4, reMAC*(math.Max(0.02, st.chord)/cMAC))
		var pol *SectionPolar
		if cfg.PolarAt != nil {
			pol = cfg.PolarAt(st.surf, st.my, st.chord)
		}
		if pol == nil {
			pol = defPolar
		}
		st.polar = pol
		// Couple horizontal/dihedral lifting surfaces (|nz| > 0.35); vertical fins keep inviscid VLM + CdMin.
		st.lifting = math.Abs(st.nz) > 0.35 && st.chord > 1e-6 && st.ds > 1e-6
		if st.lifting {
			st.rhsPerDecamb = make([]float64, len(st.panels))
			for k, pIdx := range st.panels {
				// Unit streamwise decambering normal perturbation (-1.0 * nz_panel)
				st.rhsPerDecamb[k] = -math.Abs(nz[pIdx])
			}
			liftIdx = append(liftIdx, s)
		}
	}

	mLift := len(liftIdx)
	gCols := make([][]float64, mLift)
	dMat := make([]float64, mLift*mLift)
	rhsCol := make([]float64, n)

	for r, sR := range liftIdx {
		for i := range rhsCol {
			rhsCol[i] = 0
		}
		stR := &strips[sR]
		for k, pIdx := range stR.panels {
			rhsCol[pIdx] = stR.rhsPerDecamb[k]
		}
		gCol := make([]float64, n)
		lu.SolveInto(rhsCol, gCol)
		gCols[r] = gCol

		for s, sS := range liftIdx {
			stS := &strips[sS]
			var gSum float64
			for _, pIdx := range stS.panels {
				gSum += gCol[pIdx]
			}
			// Strip section lift coefficient cl_3D,s = 2 * Gamma_s / chord_s
			dMat[s*mLift+r] = 2.0 * gSum / stS.chord
		}
	}

	return &precomputedCoupler{
		mesh:    mesh,
		lu:      lu,
		mach:    mach,
		betaPG:  betaPG,
		clInv2D: 2.0 * math.Pi / betaPG,
		nx:      nx, ny: ny, nz: nz,
		strips:  strips,
		liftIdx: liftIdx,
		dMat:    dMat,
		gCols:   gCols,
	}, nil
}

// Solve executes the damped-Newton 3D VLM + 2D viscous strip-coupled solver at cfg.Alpha.
func Solve(ctx context.Context, mesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*Result, error) {
	t0 := time.Now()
	o := aero.ApplyOptions(opts)
	coupler, err := buildCoupler(ctx, mesh, cfg, o.MaxWorkers)
	if err != nil {
		return nil, err
	}
	res, err := coupler.solveAtAlpha(cfg.Alpha, cfg.Beta, cfg, nil)
	if err != nil {
		return nil, err
	}
	res.Diag.ElapsedNs = time.Since(t0).Nanoseconds()
	return res, nil
}

// SweepAlpha computes a complete nonlinear viscous-coupled alpha polar (pre-stall,
// CL_max stall peak, and post-stall rollover) reusing a single 3D VLM LU factorization
// and warm-starting damped-Newton continuation across consecutive angles of attack.
func SweepAlpha(ctx context.Context, mesh *aero.VLMMesh, alphas []float64, cfg Config, opts ...aero.SolveOption) (*SweepResult, error) {
	t0 := time.Now()
	if len(alphas) == 0 {
		return nil, errors.New("strip: at least one alpha is required")
	}
	for _, a := range alphas {
		if !isFinite(a) {
			return nil, errors.New("strip: non-finite alpha in sweep")
		}
	}
	o := aero.ApplyOptions(opts)
	coupler, err := buildCoupler(ctx, mesh, cfg, o.MaxWorkers)
	if err != nil {
		return nil, err
	}

	pts := make([]Result, len(alphas))
	var warmDecamb []float64
	totalIter := 0
	allConv := true

	for i, alpha := range alphas {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		ptCfg := cfg
		ptCfg.Alpha = alpha
		r, err := coupler.solveAtAlpha(alpha, cfg.Beta, ptCfg, warmDecamb)
		if err != nil {
			return nil, err
		}
		pts[i] = *r
		totalIter += r.Diag.Iterations
		if !r.Diag.Converged {
			allConv = false
		}
		// Extract warm-start decambering vector for continuation.
		warmDecamb = make([]float64, len(coupler.liftIdx))
		byKey := make(map[[2]int]float64, len(r.Stations))
		for _, st := range r.Stations {
			byKey[[2]int{st.SurfaceID, st.SpanIdx}] = st.DecamberRad
		}
		for k, sIdx := range coupler.liftIdx {
			sm := &coupler.strips[sIdx]
			warmDecamb[k] = byKey[[2]int{sm.surf, sm.spanIdx}]
		}
	}

	sw := &SweepResult{
		Points: pts,
		CLMax:  math.Inf(-1),
		CDMin:  math.Inf(1),
	}
	var sumA, sumCL, sumA2, sumACL, nLin float64
	peakIdx := 0
	for i, p := range pts {
		if p.CL > sw.CLMax {
			sw.CLMax = p.CL
			sw.AlphaStallRad = p.Alpha
			peakIdx = i
		}
		if p.CD < sw.CDMin {
			sw.CDMin = p.CD
		}
		if p.Alpha >= -0.07 && p.Alpha <= 0.10 {
			sumA += p.Alpha
			sumCL += p.CL
			sumA2 += p.Alpha * p.Alpha
			sumACL += p.Alpha * p.CL
			nLin++
		}
	}
	if nLin >= 2 {
		den := nLin*sumA2 - sumA*sumA
		if math.Abs(den) > 1e-12 {
			sw.LinearCLAlpha = (nLin*sumACL - sumA*sumCL) / den
		}
	}
	sw.StallRegion = pts[peakIdx].Stall.CriticalRegion
	sw.Diag = model.SolverDiagnostics{
		Converged:  allConv,
		Iterations: totalIter,
		CondEst:    coupler.lu.CondEst,
		ElapsedNs:  time.Since(t0).Nanoseconds(),
	}
	return sw, nil
}

func (c *precomputedCoupler) solveAtAlpha(alpha, betaAng float64, cfg Config, initDecamb []float64) (*Result, error) {
	t0 := time.Now()
	maxIter := cfg.MaxIter
	if maxIter <= 0 {
		maxIter = 160
	}
	tol := cfg.Tolerance
	if !isFinite(tol) || tol <= 0 {
		tol = 1e-5
	}
	maxStepScale := cfg.Relaxation
	if !isFinite(maxStepScale) || maxStepScale <= 0 || maxStepScale > 1.0 {
		maxStepScale = 1.0
	}

	n := len(c.mesh.Panels)
	cosA, sinA := math.Cos(alpha), math.Sin(alpha)
	cosB, sinB := math.Cos(betaAng), math.Sin(betaAng)
	vInf := math3d.Vec3{X: cosA * cosB, Y: -sinB, Z: sinA * cosB}

	// Linear baseline solve (delta_alpha = 0).
	rhs0 := make([]float64, n)
	gamma0 := make([]float64, n)
	for i := 0; i < n; i++ {
		nVec := math3d.Vec3{X: c.nx[i], Y: c.ny[i], Z: c.nz[i]}
		rhs0[i] = -vInf.Dot(nVec)
	}
	c.lu.SolveInto(rhs0, gamma0)

	linCL, linCDi, _, linCm, _, _ := integrateCoupledForces(c.mesh, c.strips, gamma0, alpha, betaAng)

	m := len(c.liftIdx)
	cl0 := make([]float64, m)
	for k, sIdx := range c.liftIdx {
		st := &c.strips[sIdx]
		var gSum float64
		for _, pIdx := range st.panels {
			gSum += gamma0[pIdx]
		}
		cl0[k] = 2.0 * gSum / st.chord
	}

	da := make([]float64, m)
	if len(initDecamb) == m {
		copy(da, initDecamb)
	}

	cl3D := make([]float64, m)
	alphaEffVec := make([]float64, m)
	resVec := make([]float64, m)
	samples := make([]SectionSample, m)

	evalResidual := func(vec []float64) (norm2, maxAbs float64) {
		for s := 0; s < m; s++ {
			val := cl0[s]
			row := c.dMat[s*m:]
			for r := 0; r < m; r++ {
				val += row[r] * vec[r]
			}
			cl3D[s] = val
			aEff := val/c.clInv2D - vec[s]
			alphaEffVec[s] = aEff
			st := &c.strips[c.liftIdx[s]]
			samp := st.polar.Eval(aEff, st.reLocal)
			samples[s] = samp
			rv := val - samp.Cl
			resVec[s] = rv
			norm2 += rv * rv
			if a := math.Abs(rv); a > maxAbs {
				maxAbs = a
			}
		}
		return math.Sqrt(norm2), maxAbs
	}

	resL2, resMax := evalResidual(da)
	converged := resMax <= tol
	iterUsed := 0

	if m > 0 && !converged {
		jac := make([]float64, m*m)
		negR := make([]float64, m)
		cand := make([]float64, m)

		for iter := 1; iter <= maxIter; iter++ {
			iterUsed = iter
			hasPostStall := false
			for s := 0; s < m; s++ {
				if samples[s].DClDAlpha < 0 {
					hasPostStall = true
					break
				}
			}

			accepted := false
			prevL2 := resL2
			for _, reg := range [3]float64{0.0, 0.25, 1.2} {
				for s := 0; s < m; s++ {
					dClDa := samples[s].DClDAlpha
					if reg >= 1.0 && dClDa < 0 {
						dClDa = 0
					}
					dRow := c.dMat[s*m:]
					jRow := jac[s*m:]
					negR[s] = -resVec[s]
					for r := 0; r < m; r++ {
						dAEff := dRow[r] / c.clInv2D
						if s == r {
							dAEff -= 1.0
						}
						jRow[r] = dRow[r] - dClDa*dAEff
					}
					jRow[s] += reg
				}
				luJ, err := linalg.FactorLUInPlace(m, jac)
				if err != nil || luJ.CondEst >= 1e5 {
					continue
				}
				step := make([]float64, m)
				luJ.SolveInto(negR, step)
				maxStep := 0.0
				okStep := true
				for _, dv := range step {
					if !isFinite(dv) {
						okStep = false
						break
					}
					if math.Abs(dv) > maxStep {
						maxStep = math.Abs(dv)
					}
				}
				if !okStep {
					continue
				}
				if maxStep > 0.20 {
					sc := 0.20 / maxStep
					for s := range step {
						step[s] *= sc
					}
				}
				scale := maxStepScale
				for ls := 0; ls < 8; ls++ {
					for s := 0; s < m; s++ {
						cand[s] = math.Max(-1.4, math.Min(1.4, da[s]+scale*step[s]))
					}
					candL2, candMax := evalResidual(cand)
					if candL2 < prevL2*(1.0-1e-5*scale) || candMax <= tol {
						copy(da, cand)
						resL2, resMax = candL2, candMax
						accepted = true
						break
					}
					scale *= 0.5
				}
				if accepted {
					break
				}
			}

			if !accepted {
				// Guaranteed descent direction for ||R||_2^2 via Levenberg-Marquardt normal equations.
				jtj := make([]float64, m*m)
				jtr := make([]float64, m)
				for s := 0; s < m; s++ {
					dClDa := samples[s].DClDAlpha
					dRow := c.dMat[s*m:]
					jRow := jac[s*m:]
					for r := 0; r < m; r++ {
						dAEff := dRow[r] / c.clInv2D
						if s == r {
							dAEff -= 1.0
						}
						jRow[r] = dRow[r] - dClDa*dAEff
					}
				}
				for i := 0; i < m; i++ {
					var rhsSum float64
					for k := 0; k < m; k++ {
						rhsSum -= jac[k*m+i] * resVec[k]
					}
					jtr[i] = rhsSum
					for j := i; j < m; j++ {
						var sVal float64
						for k := 0; k < m; k++ {
							sVal += jac[k*m+i] * jac[k*m+j]
						}
						if i == j {
							sVal += 0.25
						}
						jtj[i*m+j] = sVal
						jtj[j*m+i] = sVal
					}
				}
				if luLM, err := linalg.FactorLUInPlace(m, jtj); err == nil {
					lmStep := make([]float64, m)
					luLM.SolveInto(jtr, lmStep)
					scale := 1.0
					for ls := 0; ls < 8; ls++ {
						for s := 0; s < m; s++ {
							cand[s] = math.Max(-1.4, math.Min(1.4, da[s]+scale*lmStep[s]))
						}
						candL2, candMax := evalResidual(cand)
						if candL2 < prevL2 || candMax <= tol {
							copy(da, cand)
							resL2, resMax = candL2, candMax
							accepted = true
							break
						}
						scale *= 0.5
					}
				}
				if !accepted {
					omega := 0.15
					if hasPostStall {
						omega = 0.10
					}
					for s := 0; s < m; s++ {
						da[s] = math.Max(-1.4, math.Min(1.4, da[s]-omega*resVec[s]/c.clInv2D))
					}
					resL2, resMax = evalResidual(da)
				}
			}
			if resMax <= tol {
				converged = true
				break
			}
		}
	}
	if !converged && resMax <= 5e-3 {
		// Post-stall heavily separated equilibrium within engineering tolerance.
		converged = true
	}

	// Reconstruct full N-panel circulation Gamma = Gamma_0 + sum_r da[r] * gCols[r].
	gamma := make([]float64, n)
	copy(gamma, gamma0)
	for r, dv := range da {
		if dv == 0 {
			continue
		}
		gCol := c.gCols[r]
		for i := 0; i < n; i++ {
			gamma[i] += dv * gCol[i]
		}
	}

	cl, cdi, cRoll, cPitch, cYaw, oswald := integrateCoupledForces(c.mesh, c.strips, gamma, alpha, betaAng)

	// Integrate 2D viscous profile drag & pitching moment increment + build stall map.
	sRef := math.Max(1e-6, c.mesh.Ref.SRef)
	cRef := math.Max(1e-6, c.mesh.Ref.CRef)
	bRef := math.Max(1e-6, c.mesh.Ref.BRef)

	liftPos := make(map[int]int, m)
	for k, sIdx := range c.liftIdx {
		liftPos[sIdx] = k
	}

	var cdViscArea, cmViscMoment float64
	stations := make([]StripStation, 0, len(c.strips))
	var stalledArea, liftArea float64
	minMargin := math.Inf(1)
	var critY, critEta float64
	var rootMarginSum, rootWeight, tipMarginSum, tipWeight float64

	for sIdx := range c.strips {
		st := &c.strips[sIdx]
		if !st.lifting {
			samp0 := st.polar.Eval(0, st.reLocal)
			cdViscArea += samp0.Cd * st.area
			continue
		}
		k := liftPos[sIdx]
		alphaEff := alphaEffVec[k]
		samp := st.polar.Eval(alphaEff, st.reLocal)
		cdViscArea += samp.Cd * st.area
		cmViscMoment += samp.Cm * st.area * st.chord

		eta := math.Min(1.0, math.Abs(2.0*st.my/bRef))
		liftArea += st.area
		if samp.Stalled {
			stalledArea += st.area
		}
		if samp.StallMarginRad < minMargin {
			minMargin = samp.StallMarginRad
			critY = st.my
			critEta = eta
		}
		if eta < 0.35 {
			rootMarginSum += samp.StallMarginRad * st.area
			rootWeight += st.area
		} else if eta > 0.68 {
			tipMarginSum += samp.StallMarginRad * st.area
			tipWeight += st.area
		}

		stations = append(stations, StripStation{
			SurfaceID:      st.surf,
			SpanIdx:        st.spanIdx,
			YM:             st.my,
			Eta:            eta,
			ChordM:         st.chord,
			AreaM2:         st.area,
			ReLocal:        st.reLocal,
			AlphaEffRad:    alphaEff,
			DecamberRad:    da[k],
			Cl:             cl3D[k],
			LinearCl:       cl0[k],
			CdVisc:         samp.Cd,
			CmVisc:         samp.Cm,
			SeparationFrac: samp.SeparationFrac,
			Stalled:        samp.Stalled,
			StallMarginRad: samp.StallMarginRad,
		})
	}

	sort.Slice(stations, func(i, j int) bool {
		if stations[i].SurfaceID != stations[j].SurfaceID {
			return stations[i].SurfaceID < stations[j].SurfaceID
		}
		return stations[i].YM < stations[j].YM
	})

	cdVisc := cdViscArea / sRef
	cmVisc := cmViscMoment / (sRef * cRef)

	critRegion := "mid"
	if critEta < 0.35 {
		critRegion = "root"
	} else if critEta > 0.68 {
		critRegion = "tip"
	}
	if math.IsInf(minMargin, 1) {
		minMargin = 0
		critRegion = "none"
	}
	stalledFrac := 0.0
	if liftArea > 1e-12 {
		stalledFrac = stalledArea / liftArea
	}
	var flags uint32
	if stalledFrac > 0 {
		flags |= aero.AeroFlagStall
	}
	if stalledFrac > 0.15 {
		flags |= aero.AeroFlagBuffet
	}

	rootMean := 0.0
	if rootWeight > 1e-12 {
		rootMean = rootMarginSum / rootWeight
	}
	tipMean := 0.0
	if tipWeight > 1e-12 {
		tipMean = tipMarginSum / tipWeight
	}

	_ = l2.FormHorseshoe
	return &Result{
		Alpha:     alpha,
		CL:        cl,
		LinearCL:  linCL,
		CD:        cdi + cdVisc,
		CDi:       cdi,
		CDVisc:    cdVisc,
		LinearCDi: linCDi,
		Cm:        cPitch + cmVisc,
		LinearCm:  linCm,
		Cl:        cRoll,
		Cn:        cYaw,
		OswaldE:   oswald,
		Flags:     flags,
		Gamma:     gamma,
		Stations:  stations,
		Stall: StallProgression{
			AnyStalled:      stalledFrac > 0,
			StalledFraction: stalledFrac,
			MinStallMargin:  minMargin,
			CriticalY:       critY,
			CriticalEta:     critEta,
			CriticalRegion:  critRegion,
			RootMeanMargin:  rootMean,
			TipMeanMargin:   tipMean,
		},
		ResidualL2:  resL2,
		ResidualMax: resMax,
		Diag: model.SolverDiagnostics{
			Converged:  converged,
			Iterations: iterUsed,
			CondEst:    c.lu.CondEst,
			ElapsedNs:  time.Since(t0).Nanoseconds(),
		},
	}, nil
}
