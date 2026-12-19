// Package strip couples Aperture's 3D Vortex Lattice Method (pkg/aero/l2) with
// 2D viscous airfoil section polars (pkg/aero/l1 + Kirchhoff/Viterna smooth
// post-stall rollover) via a damped-Newton spanwise decambering solver.
package strip

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
)

// ParametricPolarSpec defines 2D viscous section characteristics with C1-smooth
// Kirchhoff separation and Viterna deep post-stall rollover.
type ParametricPolarSpec struct {
	AirfoilID     string
	ClAlpha       float64 // Attached lift slope [1/rad] (default 2*pi / beta)
	Alpha0L       float64 // Zero-lift angle of attack [rad]
	ClMax         float64 // Positive stall peak section lift coefficient (> 0, default 1.38)
	ClMin         float64 // Negative stall peak section lift coefficient (< 0, default -1.25)
	CdMin         float64 // Minimum profile drag coefficient (default 0.0068)
	ClAtCdMin     float64 // Lift coefficient at minimum drag bucket center
	CdK2          float64 // Quadratic laminar/turbulent drag-bucket curvature (default 0.012)
	Cd90          float64 // 90-deg flat-plate crossflow drag coefficient (default 1.65)
	Cm0           float64 // Quarter-chord pitching moment in attached regime
	StallWidthRad float64 // Post-stall Gaussian rollover width [rad] (default 0.15 rad ~ 8.6 deg)
	ReRef         float64 // Reference Reynolds number for Re scaling (default 3e6)
	Mach          float64 // Reference Mach number
}

// SectionSample holds 2D viscous section coefficients and derivative at alpha_eff.
type SectionSample struct {
	Cl             float64
	DClDAlpha      float64
	Cd             float64
	Cm             float64
	SeparationFrac float64 // 0 = fully attached, 1 = fully separated
	Stalled        bool
	StallMarginRad float64 // Positive pre-stall, <= 0 at or beyond stall peak
}

// SectionPolar is an immutable, C1-continuous 2D viscous airfoil polar valid
// over [-pi/2, +pi/2] with exact linear slope near alpha_0L and smooth post-stall rollover.
// When constructed via NewMultiReSectionPolar, it evaluates imported XFOIL/XFLR5
// multi-Re tables directly inside the tabulated alpha envelope and blends smoothly
// into Kirchhoff/Viterna deep-stall rollover outside the tabulated range.
type SectionPolar struct {
	spec          ParametricPolarSpec
	aLinPos       float64
	aStallPos     float64
	aLinNeg       float64
	aStallNeg     float64
	stallWidth    float64
	multiRe       *l1.MultiRePolarSet
	tabMinRad     float64
	tabMaxRad     float64
}

// NewParametricPolar constructs a C1-smooth 2D viscous polar from spec.
func NewParametricPolar(spec ParametricPolarSpec) *SectionPolar {
	mach := math.Max(0, math.Min(0.85, finiteOr(spec.Mach, 0)))
	beta := math.Sqrt(1.0 - mach*mach)
	if !isFinite(spec.ClAlpha) || spec.ClAlpha <= 0.5 {
		spec.ClAlpha = 2.0 * math.Pi / beta
	}
	if !isFinite(spec.Alpha0L) {
		spec.Alpha0L = 0
	}
	if !isFinite(spec.ClMax) || spec.ClMax <= 0.2 {
		spec.ClMax = 1.38
	}
	if !isFinite(spec.ClMin) || spec.ClMin >= -0.2 {
		spec.ClMin = -math.Max(0.85*spec.ClMax, 0.5)
	}
	if !isFinite(spec.CdMin) || spec.CdMin <= 1e-4 {
		spec.CdMin = 0.0068
	}
	if !isFinite(spec.ClAtCdMin) {
		spec.ClAtCdMin = 0.15 * (-spec.Alpha0L * spec.ClAlpha)
	}
	if !isFinite(spec.CdK2) || spec.CdK2 < 0 {
		spec.CdK2 = 0.012
	}
	if !isFinite(spec.Cd90) || spec.Cd90 < 0.8 {
		spec.Cd90 = 1.65
	}
	if !isFinite(spec.Cm0) {
		spec.Cm0 = 0
	}
	w := spec.StallWidthRad
	if !isFinite(w) || w < 0.04 {
		w = 0.15
	}
	spec.StallWidthRad = w
	if !isFinite(spec.ReRef) || spec.ReRef <= 1e3 {
		spec.ReRef = 3.0e6
	}
	spec.Mach = mach

	// Exact C1 monotone Cubic-Hermite shoulder from linear [0, aLin] to peak (aStall, ClMax, slope=0):
	// Choosing aStall = aLin + 2*(ClMax - ClAlpha*aLin)/ClAlpha ensures Hermite ratio m0/Delta = 2 <= 3,
	// guaranteeing strict concavity and exact peak at aStall.
	aLinPos := 0.70 * spec.ClMax / spec.ClAlpha
	aStallPos := aLinPos + 2.0*(spec.ClMax-spec.ClAlpha*aLinPos)/spec.ClAlpha

	absClMin := math.Abs(spec.ClMin)
	aLinNeg := 0.70 * absClMin / spec.ClAlpha
	aStallNeg := aLinNeg + 2.0*(absClMin-spec.ClAlpha*aLinNeg)/spec.ClAlpha

	return &SectionPolar{
		spec:       spec,
		aLinPos:    aLinPos,
		aStallPos:  aStallPos,
		aLinNeg:    aLinNeg,
		aStallNeg:  aStallNeg,
		stallWidth: w,
	}
}

// FitAirfoilPolar runs Aperture's Level-1 2D XFoil-class IBL solver on sec to
// calibrate attached lift slope, zero-lift angle, viscous drag bucket, Cm0, and
// ClMax, then wraps them in a C1-smooth Kirchhoff/Viterna post-stall SectionPolar.
func FitAirfoilPolar(ctx context.Context, sec *aero.AirfoilSection, mach, re float64, cfg l1.AirfoilSolverConfig) (*SectionPolar, error) {
	if sec == nil || len(sec.Points) < 12 {
		return nil, errors.New("strip: valid AirfoilSection (>=12 pts) required")
	}
	if !isFinite(mach) || !isFinite(re) {
		return nil, errors.New("strip: non-finite Mach or Reynolds number")
	}
	if re <= 0 {
		re = 2.0e6
	}
	alphas := make([]float64, 0, 25)
	for deg := -6.0; deg <= 18.0; deg += 1.0 {
		alphas = append(alphas, deg*math.Pi/180.0)
	}
	pr, err := l1.SolvePolar(ctx, sec, mach, re, alphas, cfg)
	if err != nil {
		return nil, err
	}

	var cmSum, clAtCdMin float64
	var cmCount float64
	cdMin := math.Max(0.004, pr.CdMin)
	for _, pt := range pr.Points {
		if pt.Cd <= pr.CdMin+1e-6 {
			clAtCdMin = pt.Cl
		}
		if pt.Alpha >= -0.05 && pt.Alpha <= 0.09 {
			cmSum += pt.CmC4
			cmCount++
		}
	}
	cm0 := 0.0
	if cmCount > 0 {
		cm0 = cmSum / cmCount
	}

	// Estimate quadratic drag bucket k2 away from stall.
	k2 := 0.012
	for _, pt := range pr.Points {
		dcl := pt.Cl - clAtCdMin
		if pt.Alpha >= 0.08 && pt.Alpha <= 0.16 && math.Abs(dcl) > 0.25 {
			est := (pt.Cd - cdMin) / (dcl * dcl)
			if isFinite(est) && est > 0.003 && est < 0.08 {
				k2 = est
				break
			}
		}
	}

	// Calibrate ClMax from thickness/camber & L1 boundary-layer peak.
	tc := sec.ThicknessRatio
	if tc <= 0 {
		tc = 0.12
	}
	clMaxEst := math.Min(pr.ClMax, 1.05+3.2*math.Min(tc, 0.16)+2.5*math.Max(0, sec.CamberRatio))
	clMaxEst = math.Max(0.85, math.Min(1.85, clMaxEst))
	clMinEst := -math.Max(0.75, clMaxEst-3.0*math.Max(0, sec.CamberRatio))

	return NewParametricPolar(ParametricPolarSpec{
		AirfoilID: sec.ID,
		ClAlpha:   pr.ClAlpha,
		Alpha0L:   pr.Alpha0L,
		ClMax:     clMaxEst,
		ClMin:     clMinEst,
		CdMin:     cdMin,
		ClAtCdMin: clAtCdMin,
		CdK2:      k2,
		Cm0:       cm0,
		ReRef:     re,
		Mach:      mach,
	}), nil
}

// NewMultiReSectionPolar wraps an imported XFOIL/XFLR5 MultiRePolarSet into a
// SectionPolar consumable directly by pkg/aero/strip. Inside the tabulated alpha
// envelope, Eval uses log-Re bilinear interpolation from the imported polars;
// outside the tabulated envelope, it blends smoothly into Kirchhoff/Viterna
// deep-stall physics so 3D strip convergence stays well-posed at extreme angles.
func NewMultiReSectionPolar(set *l1.MultiRePolarSet) (*SectionPolar, error) {
	if set == nil || set.Len() == 0 {
		return nil, errors.New("strip: non-empty l1.MultiRePolarSet required")
	}
	minRe, maxRe := set.ReRange()
	midRe := math.Sqrt(math.Max(1e4, minRe) * math.Max(1e4, maxRe))
	minDeg, maxDeg := set.AlphaRangeDeg()

	// Calibrate parametric fallback spec from the imported polar set at midRe.
	clMax := math.Inf(-1)
	clMin := math.Inf(1)
	cdMin := math.Inf(1)
	clAtCdMin := 0.0
	var a0Sum, cm0Sum float64
	var clAlphaSum float64
	var linCount int

	for deg := minDeg; deg <= maxDeg; deg += 0.5 {
		rad := deg * math.Pi / 180.0
		smp := set.Eval(rad, midRe)
		if smp.Cl > clMax {
			clMax = smp.Cl
		}
		if smp.Cl < clMin {
			clMin = smp.Cl
		}
		if smp.Cd < cdMin {
			cdMin = smp.Cd
			clAtCdMin = smp.Cl
		}
		if deg >= -2.0 && deg <= 5.0 && smp.DClDAlpha > 2.5 && smp.DClDAlpha < 9.5 {
			clAlphaSum += smp.DClDAlpha
			cm0Sum += smp.Cm
			a0Sum += rad - smp.Cl/smp.DClDAlpha
			linCount++
		}
	}
	clAlpha := 2.0 * math.Pi
	alpha0L := 0.0
	cm0 := 0.0
	if linCount > 0 {
		clAlpha = clAlphaSum / float64(linCount)
		alpha0L = a0Sum / float64(linCount)
		cm0 = cm0Sum / float64(linCount)
	}
	if !isFinite(clMax) || clMax <= 0.2 {
		clMax = 1.35
	}
	if !isFinite(clMin) || clMin >= -0.2 {
		clMin = -0.85 * clMax
	}
	if !isFinite(cdMin) || cdMin <= 1e-4 {
		cdMin = 0.0068
	}

	p := NewParametricPolar(ParametricPolarSpec{
		AirfoilID: set.AirfoilName,
		ClAlpha:   clAlpha,
		Alpha0L:   alpha0L,
		ClMax:     clMax,
		ClMin:     clMin,
		CdMin:     cdMin,
		ClAtCdMin: clAtCdMin,
		Cm0:       cm0,
		ReRef:     midRe,
	})
	p.multiRe = set
	p.tabMinRad = minDeg * math.Pi / 180.0
	p.tabMaxRad = maxDeg * math.Pi / 180.0
	return p, nil
}

// HasMultiReTable reports whether this SectionPolar is backed by an imported
// XFOIL/XFLR5 multi-Re polar set.
func (p *SectionPolar) HasMultiReTable() bool {
	return p != nil && p.multiRe != nil && p.multiRe.Len() > 0
}

// AlphaStallPosRad returns the positive stall peak effective angle of attack [rad].
func (p *SectionPolar) AlphaStallPosRad() float64 {
	return p.spec.Alpha0L + p.aStallPos
}

// ClMax returns the section's positive peak Cl at reference Reynolds number.
func (p *SectionPolar) ClMax() float64 {
	return p.spec.ClMax
}

// Eval evaluates 2D viscous Cl, dCl/dAlpha, Cd, Cm, and separation state at
// effective angle of attack alphaEff [rad] and local strip Reynolds number reLocal.
func (p *SectionPolar) Eval(alphaEff, reLocal float64) SectionSample {
	if p == nil {
		p = NewParametricPolar(ParametricPolarSpec{})
	}
	if !isFinite(alphaEff) {
		alphaEff = 0
	}
	// Clamp to [-pi/2, +pi/2] with smooth saturation.
	if alphaEff > 0.5*math.Pi {
		alphaEff = 0.5 * math.Pi
	} else if alphaEff < -0.5*math.Pi {
		alphaEff = -0.5 * math.Pi
	}

	// Direct multi-Re XFOIL/XFLR5 table lookup inside the imported alpha envelope,
	// with smooth 4-deg blend into Kirchhoff/Viterna deep-stall outside the table.
	if p.multiRe != nil && p.multiRe.Len() > 0 {
		const blendRad = 4.0 * math.Pi / 180.0
		if alphaEff >= p.tabMinRad && alphaEff <= p.tabMaxRad {
			return p.evalMultiReSample(alphaEff, reLocal)
		}
		if alphaEff > p.tabMaxRad && alphaEff < p.tabMaxRad+blendRad {
			t := (alphaEff - p.tabMaxRad) / blendRad
			sTab := p.evalMultiReSample(p.tabMaxRad, reLocal)
			sParam := p.evalParametric(alphaEff, reLocal)
			return blendSectionSamples(sTab, sParam, t)
		}
		if alphaEff < p.tabMinRad && alphaEff > p.tabMinRad-blendRad {
			t := (p.tabMinRad - alphaEff) / blendRad
			sTab := p.evalMultiReSample(p.tabMinRad, reLocal)
			sParam := p.evalParametric(alphaEff, reLocal)
			return blendSectionSamples(sTab, sParam, t)
		}
	}

	return p.evalParametric(alphaEff, reLocal)
}

func (p *SectionPolar) evalMultiReSample(alphaEff, reLocal float64) SectionSample {
	if !isFinite(reLocal) || reLocal <= 0 {
		reLocal = p.spec.ReRef
	}
	smp := p.multiRe.Eval(alphaEff, reLocal)
	aStall := p.spec.Alpha0L + p.aStallPos
	if alphaEff < p.spec.Alpha0L {
		aStall = p.spec.Alpha0L - p.aStallNeg
	}
	margin := math.Abs(aStall-p.spec.Alpha0L) - math.Abs(alphaEff-p.spec.Alpha0L)
	stalled := smp.DClDAlpha <= 0 || margin <= 0
	sepFrac := 0.0
	if stalled {
		sepFrac = math.Min(1.0, 0.35+0.65*math.Min(1.0, math.Max(0, -margin)/0.20))
	} else if smp.DClDAlpha < 0.75*p.spec.ClAlpha {
		sepFrac = math.Min(0.35, 0.35*(1.0-smp.DClDAlpha/math.Max(1.0, p.spec.ClAlpha)))
	}
	return SectionSample{
		Cl:             smp.Cl,
		DClDAlpha:      smp.DClDAlpha,
		Cd:             smp.Cd,
		Cm:             smp.Cm,
		SeparationFrac: sepFrac,
		Stalled:        stalled,
		StallMarginRad: margin,
	}
}

func blendSectionSamples(a, b SectionSample, t float64) SectionSample {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	lerp := func(u, v float64) float64 { return u + t*(v-u) }
	return SectionSample{
		Cl:             lerp(a.Cl, b.Cl),
		DClDAlpha:      lerp(a.DClDAlpha, b.DClDAlpha),
		Cd:             lerp(a.Cd, b.Cd),
		Cm:             lerp(a.Cm, b.Cm),
		SeparationFrac: lerp(a.SeparationFrac, b.SeparationFrac),
		Stalled:        a.Stalled || b.Stalled,
		StallMarginRad: lerp(a.StallMarginRad, b.StallMarginRad),
	}
}

func (p *SectionPolar) evalParametric(alphaEff, reLocal float64) SectionSample {

	// Mild Reynolds scaling across tapered spanwise stations (low tip Re stalls slightly earlier & higher Cd0).
	reScaleCl := 1.0
	reScaleCd := 1.0
	if isFinite(reLocal) && reLocal > 1e4 && p.spec.ReRef > 1e4 {
		ratio := math.Max(0.15, math.Min(4.0, reLocal/p.spec.ReRef))
		reScaleCl = math.Pow(ratio, 0.06)
		reScaleCd = math.Pow(1.0/ratio, 0.14)
	}

	a := alphaEff - p.spec.Alpha0L
	sgn := 1.0
	aAbs := a
	clPeak := p.spec.ClMax * reScaleCl
	aLin := p.aLinPos * reScaleCl
	aStall := p.aStallPos * reScaleCl
	if a < 0 {
		sgn = -1.0
		aAbs = -a
		clPeak = math.Abs(p.spec.ClMin) * reScaleCl
		aLin = p.aLinNeg * reScaleCl
		aStall = p.aStallNeg * reScaleCl
	}

	clA := p.spec.ClAlpha
	var clAbs, dClDaAbs, sepFrac float64

	switch {
	case aAbs <= aLin:
		// Pure linear attached regime.
		clAbs = clA * aAbs
		dClDaAbs = clA
		sepFrac = 0.0

	case aAbs <= aStall:
		// Monotone C1 Cubic Hermite shoulder onto (aStall, clPeak, slope=0).
		h := math.Max(1e-6, aStall-aLin)
		t := (aAbs - aLin) / h
		t2 := t * t
		t3 := t2 * t
		y0 := clA * aLin
		y1 := clPeak
		m0 := clA * h
		// Hermite basis with m1 = 0:
		h00 := 2*t3 - 3*t2 + 1
		h10 := t3 - 2*t2 + t
		h01 := -2*t3 + 3*t2
		clAbs = h00*y0 + h10*m0 + h01*y1

		dh00 := 6*t2 - 6*t
		dh10 := 3*t2 - 4*t + 1
		dh01 := -6*t2 + 6*t
		dClDaAbs = (dh00*y0 + dh10*m0 + dh01*y1) / h
		sepFrac = 0.35 * t2

	default:
		// Kirchhoff-Viterna smooth post-stall rollover:
		// g(a) = exp(-((aAbs - aStall)/w)^2) has g(aStall)=1 and g'(aStall)=0,
		// ensuring exact C1 continuity with slope=0 at aStall and negative slope beyond!
		da := aAbs - aStall
		u := da / p.stallWidth
		g := math.Exp(-u * u)
		dg := -2.0 * u * g / p.stallWidth

		// Viterna flat-plate post-stall baseline bounded strictly below clPeak near stall.
		sin2Stall := math.Max(0.25, math.Sin(2.0*math.Min(aStall, 0.75)))
		ampPlate := math.Min(0.55*p.spec.Cd90, 0.68*clPeak/sin2Stall)
		twoA := 2.0 * math.Min(aAbs, 0.5*math.Pi)
		clPlate := ampPlate * math.Sin(twoA)
		dClPlate := 2.0 * ampPlate * math.Cos(twoA)

		clAbs = clPeak*g + clPlate*(1.0-g)
		dClDaAbs = (clPeak-clPlate)*dg + dClPlate*(1.0-g)
		sepFrac = math.Min(1.0, 0.35+0.65*(1.0-g))
	}

	cl := sgn * clAbs
	dClDa := dClDaAbs // d(sgn * f(|a|))/da = f'(|a|)

	// Profile drag: attached drag bucket + Kirchhoff/Viterna separated pressure drag.
	dclBucket := cl - p.spec.ClAtCdMin
	cdAtt := p.spec.CdMin*reScaleCd + p.spec.CdK2*dclBucket*dclBucket
	sinA := math.Sin(aAbs)
	cdPlate := p.spec.Cd90 * sinA * sinA
	cd := cdAtt*(1.0-sepFrac) + math.Max(cdAtt, cdPlate)*sepFrac
	if aAbs > aLin && aAbs <= aStall {
		// Pre-stall trailing-edge separation drag creep.
		cd += 0.018 * sepFrac
	}

	// Quarter-chord pitching moment shifts nose-down as CP migrates from 0.25c toward 0.45c in stall.
	cm := p.spec.Cm0 - sgn*0.14*sepFrac*sinA

	return SectionSample{
		Cl:             cl,
		DClDAlpha:      dClDa,
		Cd:             cd,
		Cm:             cm,
		SeparationFrac: sepFrac,
		Stalled:        aAbs >= aStall,
		StallMarginRad: aStall - aAbs,
	}
}
