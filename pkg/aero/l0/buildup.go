// Package l0 implements Aperture's Level 0 conceptual aerodynamic solver:
// Raymer / USAF DATCOM / Hoerner component parasite drag buildup with Eckert
// reference-temperature skin friction, form/interference/misc/base/upsweep/
// spillage/store/gear drag, and rapid subsonic lift & Oswald efficiency estimates.
package l0

import (
	"math"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

type ComponentKind uint8

const (
	CompWing ComponentKind = iota
	CompTail
	CompFuselage
	CompNacelle
	CompStore
	CompStrut
)

// ComponentSpec describes one geometric component for Level-0 drag buildup.
type ComponentSpec struct {
	Name          string
	Kind          ComponentKind
	WetArea       float64 // Wetted surface area S_wet [m^2]
	CharLength    float64 // Characteristic length (MAC or body length) [m]
	RoughnessK    float64 // Surface roughness height k [m] (default 6.3e-6 smooth paint)
	LaminarFrac   float64 // Laminar run fraction x_tr/l in [0, 1]
	ThickRatio    float64 // t/c for lifting surfaces
	MaxThickXC    float64 // (x/c)_m of max thickness (e.g. 0.30)
	SweepMaxThick float64 // Sweep of max-thickness line [rad]
	FinenessRatio float64 // l/d for fuselage/nacelle/store
	InterferenceQ float64 // Interference factor Q (default 1.0)
}

// Config holds full-aircraft Level-0 conceptual parameters.
type Config struct {
	SRef             float64
	AspectRatio      float64
	SweepQuarterC    float64 // [rad]
	SweepLE          float64 // [rad]
	ExposedAreaRatio float64 // S_exposed / S_ref (default 0.85)
	FuseDiamToSpan   float64 // d_fuse / b
	AirfoilClMax2D   float64 // Section cl_max (default 1.5)
	Components       []ComponentSpec

	// Miscellaneous drag inputs
	AftUpsweepRad float64 // Fuselage aft upsweep angle [rad]
	FuseMaxArea   float64 // Max cross-sectional area [m^2]
	BaseArea      float64 // Blunt base area [m^2]
	CaptureArea   float64 // Inlet capture area A_cap [m^2]
	MassFlowRatio float64 // A_0 / A_cap in [0, 1] (1.0 = zero spillage)
	GearFlatPlate float64 // Extended landing gear D/q [m^2]
	GearDeployed  float64 // [0, 1]
	FlapDeltaCd0  float64 // Incremental flap parasite drag
	SpeedbrakeDq  float64 // Deployed speedbrake D/q [m^2]
	SpeedbrakePos float64 // [0, 1]
	LeakProtFrac  float64 // Leakage & protub. fraction of component CD0 (default 0.05)
}

// ComponentDragBreakout reports detailed per-component drag diagnostics.
type ComponentDragBreakout struct {
	Name   string
	ReEff  float64
	Cf     float64
	FF     float64
	Q      float64
	SWet   float64
	CD0    float64
}

// Result contains full Level-0 drag buildup and rapid subsonic aerodynamic slopes.
type Result struct {
	CD0Total     float64
	CD0Comp      float64
	CD0Base      float64
	CD0Upsweep   float64
	CD0Spillage  float64
	CD0Gear      float64
	CD0Speedbrk  float64
	CD0LeakProt  float64
	CLAlpha      float64 // Finite-wing subsonic lift slope [1/rad]
	OswaldE      float64
	KInduced     float64 // 1 / (pi * AR * e)
	CLMaxClean   float64
	LDMax        float64
	Breakout     []ComponentDragBreakout
	Diag         model.SolverDiagnostics
}

// EckertSkinFriction computes compressible flat-plate skin friction Cf using
// Blasius (laminar) and Prandtl-Schlichting with Eckert Reference Temperature
// (turbulent), roughness cutoff Re, and laminar-to-turbulent blending.
func EckertSkinFriction(re, mach, charLen, roughK, lamFrac float64) (cf, reEff float64) {
	if math.IsNaN(re) || math.IsInf(re, 0) || re < 1e3 {
		re = 1e3
	}
	if math.IsNaN(mach) || math.IsInf(mach, 0) || mach < 0 {
		mach = 0
	}
	if math.IsNaN(charLen) || math.IsInf(charLen, 0) || charLen <= 0 {
		charLen = 1.0
	}
	if math.IsNaN(roughK) || math.IsInf(roughK, 0) || roughK <= 0 {
		roughK = 6.3e-6 // Smooth aerospace paint
	}
	if math.IsNaN(lamFrac) || math.IsInf(lamFrac, 0) {
		lamFrac = 0
	}
	reCut := 38.21 * math.Pow(charLen/roughK, 1.053)
	if mach >= 0.9 {
		reCut = 44.62 * math.Pow(charLen/roughK, 1.053) * math.Pow(mach, 1.16)
	}
	reEff = math.Min(re, reCut)
	if reEff < 1e3 {
		reEff = 1e3
	}

	// Eckert reference temperature ratio T*/T_inf for adiabatic turbulent wall (r = 0.89)
	const rRec = 0.89
	tRatio := 1.0 + 0.039*mach*mach + 0.5*rRec*0.5*(atmo.Gamma-1.0)*mach*mach
	// Sutherland-approximated mu*/mu_inf ~ (T*/T)^0.76, rho*/rho_inf = T/T*
	rhoRatio := 1.0 / tRatio
	muRatio := math.Pow(tRatio, 0.76)

	cfTurb := func(reLoc float64) float64 {
		reStar := reLoc * rhoRatio / muRatio
		if reStar < 1e3 {
			reStar = 1e3
		}
		lg := math.Log10(reStar)
		return (0.455 / math.Pow(lg, 2.58)) * rhoRatio
	}
	cfLam := func(reLoc float64) float64 {
		return 1.328 / math.Sqrt(reLoc)
	}

	if lamFrac <= 0 {
		return cfTurb(reEff), reEff
	}
	if lamFrac >= 1 {
		return cfLam(reEff), reEff
	}
	reTr := math.Max(1e3, lamFrac*reEff)
	cf = lamFrac*cfLam(reTr) + (cfTurb(reEff) - lamFrac*cfTurb(reTr))
	return cf, reEff
}

// Compute evaluates Level-0 parasite drag buildup and rapid subsonic slopes.
func Compute(cfg Config, mach float64, state atmo.AtmoState) Result {
	t0 := time.Now()
	if math.IsNaN(mach) || math.IsInf(mach, 0) || mach < 0 {
		mach = 0
	}
	sRef := cfg.SRef
	if math.IsNaN(sRef) || math.IsInf(sRef, 0) || sRef <= 0 {
		sRef = 1.0
	}
	aSound := state.SpeedOfSound
	if math.IsNaN(aSound) || math.IsInf(aSound, 0) || aSound <= 0 {
		aSound = atmo.A0
	}
	tas := mach * aSound
	if tas < 1.0 {
		tas = 1.0
	}

	breakout := make([]ComponentDragBreakout, 0, len(cfg.Components))
	var cdComp float64
	for _, c := range cfg.Components {
		l := c.CharLength
		if math.IsNaN(l) || math.IsInf(l, 0) || l <= 0 {
			l = 1.0
		}
		wetArea := c.WetArea
		if math.IsNaN(wetArea) || math.IsInf(wetArea, 0) || wetArea < 0 {
			wetArea = 0
		}
		re := 1e6
		if state.Rho > 0 && state.Mu > 0 && !math.IsNaN(state.Rho) && !math.IsNaN(state.Mu) {
			re = atmo.ReynoldsNumber(state.Rho, tas, l, state.Mu)
		}
		cf, reEff := EckertSkinFriction(re, mach, l, c.RoughnessK, c.LaminarFrac)

		ff := componentFormFactor(c, mach)
		q := c.InterferenceQ
		if math.IsNaN(q) || math.IsInf(q, 0) || q <= 0 {
			q = 1.0
		}
		cdi := cf * ff * q * wetArea / sRef
		cdComp += cdi
		breakout = append(breakout, ComponentDragBreakout{
			Name:  c.Name,
			ReEff: reEff,
			Cf:    cf,
			FF:    ff,
			Q:     q,
			SWet:  wetArea,
			CD0:   cdi,
		})
	}

	// Miscellaneous drag terms (C1-blended transonic base drag across M in [0.95, 1.05])
	var cdBase float64
	if cfg.BaseArea > 0 {
		kbSub := 0.139 + 0.419*(mach-0.161)*(mach-0.161)
		kbSup := math.Max(0.04, 0.064+0.042*(mach-3.84)*(mach-3.84))
		var kb float64
		if mach <= 0.95 {
			kb = kbSub
		} else if mach >= 1.05 {
			kb = kbSup
		} else {
			u := (mach - 0.95) / 0.10
			w := u * u * (3.0 - 2.0*u)
			kb = kbSub*(1.0-w) + kbSup*w
		}
		cdBase = kb * cfg.BaseArea / sRef
	}
	cdUpsweep := 0.0
	if cfg.AftUpsweepRad > 0 && cfg.FuseMaxArea > 0 {
		cdUpsweep = 3.83 * math.Pow(cfg.AftUpsweepRad, 2.5) * cfg.FuseMaxArea / sRef
	}
	cdSpill := 0.0
	if cfg.CaptureArea > 0 && cfg.MassFlowRatio > 0 && cfg.MassFlowRatio < 1.0 {
		cdSpill = 0.25 * (cfg.CaptureArea / sRef) * (1.0 - cfg.MassFlowRatio)
	}
	cdGear := cfg.GearFlatPlate * cfg.GearDeployed / sRef
	cdSB := cfg.SpeedbrakeDq * cfg.SpeedbrakePos / sRef

	lpFrac := cfg.LeakProtFrac
	if lpFrac <= 0 {
		lpFrac = 0.05
	}
	cdLP := lpFrac * cdComp
	cd0Tot := cdComp + cdBase + cdUpsweep + cdSpill + cdGear + cdSB + cfg.FlapDeltaCd0 + cdLP

	// Rapid subsonic finite-wing lift curve slope (DATCOM / Lowry-Polhamus)
	ar := cfg.AspectRatio
	if math.IsNaN(ar) || math.IsInf(ar, 0) || ar <= 0 {
		ar = 6.0
	}
	mSub := math.Min(mach, 0.85)
	beta := math.Sqrt(math.Max(0.05, 1.0-mSub*mSub))
	eta := 0.95
	sweepQC := cfg.SweepQuarterC
	if math.IsNaN(sweepQC) || math.IsInf(sweepQC, 0) {
		sweepQC = 0
	}
	const maxSweep = 85.0 * math.Pi / 180.0
	if sweepQC > maxSweep {
		sweepQC = maxSweep
	} else if sweepQC < -maxSweep {
		sweepQC = -maxSweep
	}
	tanHalf := math.Tan(sweepQC)
	sExpRatio := cfg.ExposedAreaRatio
	if sExpRatio <= 0 {
		sExpRatio = 0.88
	}
	fFuse := 1.07 * (1.0 + cfg.FuseDiamToSpan) * (1.0 + cfg.FuseDiamToSpan)
	factor := math.Min(0.98, sExpRatio*fFuse)
	clAlpha := (2.0 * math.Pi * ar / (2.0 + math.Sqrt(4.0+(ar*ar*beta*beta/(eta*eta))*(1.0+(tanHalf*tanHalf)/(beta*beta))))) * factor

	// Oswald efficiency e (Raymer straight/swept blend)
	eStraight := 1.78*(1.0-0.045*math.Pow(ar, 0.68)) - 0.64
	eSwept := 4.61*(1.0-0.045*math.Pow(ar, 0.68))*math.Pow(math.Max(0.2, math.Cos(cfg.SweepLE)), 0.15) - 3.1
	degLE := cfg.SweepLE * 180.0 / math.Pi
	var e float64
	if degLE <= 15.0 {
		e = eStraight
	} else if degLE >= 30.0 {
		e = eSwept
	} else {
		w := (degLE - 15.0) / 15.0
		e = eStraight*(1.0-w) + eSwept*w
	}
	e = math.Max(0.45, math.Min(0.98, e))
	kInd := 1.0 / (math.Pi * ar * e)

	clMax2D := cfg.AirfoilClMax2D
	if clMax2D <= 0 {
		clMax2D = 1.5
	}
	clMaxClean := 0.9 * clMax2D * math.Cos(cfg.SweepQuarterC)
	ldMax := 0.0
	if cd0Tot > 0 && kInd > 0 {
		ldMax = 1.0 / (2.0 * math.Sqrt(cd0Tot*kInd))
	}

	return Result{
		CD0Total:    cd0Tot,
		CD0Comp:     cdComp,
		CD0Base:     cdBase,
		CD0Upsweep:  cdUpsweep,
		CD0Spillage: cdSpill,
		CD0Gear:     cdGear,
		CD0Speedbrk: cdSB,
		CD0LeakProt: cdLP,
		CLAlpha:     clAlpha,
		OswaldE:     e,
		KInduced:    kInd,
		CLMaxClean:  clMaxClean,
		LDMax:       ldMax,
		Breakout:    breakout,
		Diag: model.SolverDiagnostics{
			Converged:  true,
			Iterations: 1,
			ElapsedNs:  time.Since(t0).Nanoseconds(),
		},
	}
}

func componentFormFactor(c ComponentSpec, mach float64) float64 {
	switch c.Kind {
	case CompWing, CompTail, CompStrut:
		xc := c.MaxThickXC
		if xc <= 0 {
			xc = 0.30
		}
		tc := c.ThickRatio
		if tc <= 0 {
			tc = 0.12
		}
		ff := 1.0 + (0.6/xc)*tc + 100.0*tc*tc*tc*tc
		if mach >= 1.2 {
			// Raymer Eq. 12.30: supersonic form factor is 1.0 (wave drag computed separately).
			return 1.0
		}
		mEff := math.Min(mach, 0.9)
		if mEff > 0.2 {
			mFac := 1.34 * math.Pow(mEff, 0.18) * math.Pow(math.Max(0.2, math.Cos(c.SweepMaxThick)), 0.28)
			if mFac > 1.0 {
				ff *= mFac
			}
		}
		if mach > 0.9 {
			t := (mach - 0.9) / 0.3
			ff = ff*(1.0-t) + 1.0*t
		}
		return ff
	case CompFuselage:
		f := c.FinenessRatio
		if f < 2.0 {
			f = 6.0
		}
		return 1.0 + 60.0/(f*f*f) + f/400.0
	case CompNacelle, CompStore:
		f := c.FinenessRatio
		if f < 1.5 {
			f = 4.0
		}
		return 1.0 + 0.35/f
	default:
		return 1.0
	}
}
