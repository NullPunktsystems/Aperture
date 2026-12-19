package montecarlo

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// AircraftEvalConfig configures an AircraftModel trim, endurance/range, and
// approach/touchdown or sounding-apogee dispersion evaluator.
type AircraftEvalConfig struct {
	CruiseAltM  float64                  `json:"cruise_alt_m"`
	CruiseTAS   float64                  `json:"cruise_tas_mps"`
	FlightTimeS float64                  `json:"flight_time_s"` // Glide / approach / boost window for 2D dispersion
	Hardware    *hardware.HardwareLayout `json:"-"`
}

// NewAircraftDispersionEvaluator pre-linearizes baseline geometry, mass, and VLM
// stability derivatives of base once and returns a fast, thread-safe, zero-mutation
// EvalFunc applying manufacturing & atmospheric tolerances per Monte Carlo sample.
func NewAircraftDispersionEvaluator(ctx context.Context, base *model.AircraftModel, cfg AircraftEvalConfig) (EvalFunc, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if base == nil {
		return nil, errors.New("montecarlo: nil baseline AircraftModel")
	}
	if cfg.CruiseAltM < 0 || math.IsNaN(cfg.CruiseAltM) || math.IsInf(cfg.CruiseAltM, 0) {
		return nil, errors.New("montecarlo: invalid CruiseAltM")
	}
	tas := cfg.CruiseTAS
	if tas <= 0 {
		tas = 45.0
	}
	tFlight := cfg.FlightTimeS
	if tFlight <= 0 {
		tFlight = 60.0
	}

	rollup := mass.BuildUnifiedMassRollup(base, cfg.Hardware, mass.RollupOptions{
		OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
	})
	baseMassKg := rollup.SAWE.TotalMassKg
	if baseMassKg <= 0 {
		baseMassKg = 25.0
	}
	baseXCG := base.Ref.MRCCAD.X
	if rollup.HasMass && rollup.SAWE.TotalMassKg > 0 {
		baseXCG = rollup.SAWE.CGCAD.X
	}

	wings, fuses, err := geombridge.BuildEvaluatedGeometry(base)
	if err != nil {
		return nil, err
	}
	l0Cfg := geombridge.BuildL0Config(base, wings, fuses)
	sRef := l0Cfg.SRef
	if sRef <= 1e-6 {
		sRef = math.Max(0.5, base.Ref.SRef)
	}
	cRef := base.Ref.CRef
	if cRef <= 1e-4 {
		cRef = 1.0
	}
	ar := l0Cfg.AspectRatio
	if ar <= 0.5 {
		ar = 6.0
	}

	stISA := atmo.DefaultISA().Sample(cfg.CruiseAltM)
	mach := math.Min(0.82, math.Max(0.05, tas/math.Max(200.0, stISA.SpeedOfSound)))
	l0Res := l0.Compute(l0Cfg, mach, stISA)
	cd0Base := math.Max(0.012, l0Res.CD0Total)

	cl0 := 0.15
	clAlpha := 4.5
	cm0AboutMRC := 0.02
	cmAlphaAboutMRC := -0.65
	cmDe := -0.95
	clDe := 0.32
	oswaldE := 0.80

	if len(wings) > 0 {
		gmVLM := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
			NChord:      4,
			NSpanPerSeg: 8,
			CosineChord: true,
			Controls:    geombridge.EffectiveControls(base),
		})
		aeroVLM := geombridge.ConvertVLMMesh(base, gmVLM)
		sol, err := l2.Solve(ctx, aeroVLM, l2.Config{
			Mach:          mach,
			Alpha:         2.0 * math.Pi / 180.0,
			ComputeDerivs: true,
		})
		if err == nil && sol != nil {
			aRef := 2.0 * math.Pi / 180.0
			if math.Abs(sol.Derivs.CLAlpha) > 0.2 {
				clAlpha = sol.Derivs.CLAlpha
			}
			cl0 = sol.CL - clAlpha*aRef
			cmAlphaAboutMRC = sol.Derivs.CmAlpha
			cm0AboutMRC = sol.Cm - cmAlphaAboutMRC*aRef
			if sol.OswaldE > 0.1 {
				oswaldE = sol.OswaldE
			}
			if d := sol.Derivs.CmDelta[model.SlotElevator]; math.Abs(d) > 0.05 {
				cmDe = d
				clDe = sol.Derivs.CLDelta[model.SlotElevator]
			} else if d := sol.Derivs.CmDelta[model.SlotLeftElevon] + sol.Derivs.CmDelta[model.SlotRightElevon]; math.Abs(d) > 0.05 {
				cmDe = d
				clDe = sol.Derivs.CLDelta[model.SlotLeftElevon] + sol.Derivs.CLDelta[model.SlotRightElevon]
			}
		}
	}

	xNPBase := base.Ref.MRCCAD.X + (-cmAlphaAboutMRC/clAlpha)*cRef

	baseThrustN := 150.0
	baseIspS := 240.0
	if len(base.Propulsion) > 0 {
		p := base.Propulsion[0]
		cnt := math.Max(1, float64(p.Count))
		if p.MaxThrustN > 0 {
			baseThrustN = p.MaxThrustN * cnt
		}
		if p.IspS > 0 {
			baseIspS = p.IspS
		}
	}

	return func(evalCtx context.Context, _ int, params map[string]float64) (TrialOutcome, error) {
		if err := evalCtx.Err(); err != nil {
			return TrialOutcome{}, err
		}

		dm := params[ParamStructuralMassDeltaKg]
		dxCG := params[ParamXCGShiftM]
		incErrRad := params[ParamWingIncidenceErrDeg] * math.Pi / 180.0
		twistErrRad := params[ParamWingTwistErrDeg] * math.Pi / 180.0
		finCantRad := params[ParamFinCantErrDeg] * math.Pi / 180.0
		thrustPct := params[ParamThrustTolPct]
		ispPct := params[ParamIspTolPct]
		rhoPct := params[ParamAtmoDensityTolPct]
		wNorth := params[ParamWindGustNorthMPS]
		wEast := params[ParamWindGustEastMPS]
		wUp := params[ParamWindGustUpMPS]

		massKg := math.Max(0.5, baseMassKg+dm)
		xCG := baseXCG + dxCG
		rho := math.Max(0.02, stISA.Rho*(1.0+0.01*rhoPct))
		thrustN := math.Max(0, baseThrustN*(1.0+0.01*thrustPct))
		ispS := math.Max(10.0, baseIspS*(1.0+0.01*ispPct))

		// Wing incidence & twist manufacturing errors shift effective zero-lift alpha;
		// fin cant introduces both yaw/crossrange drift and minor pitching/drag trim penalty.
		effAlphaShift := incErrRad + 0.40*twistErrRad
		xNP := xNPBase + 0.04*cRef*finCantRad
		smFrac := (xNP - xCG) / cRef
		smPct := smFrac * 100.0

		// Coupled 2x2 longitudinal trim:
		// CL0_eff + CL_alpha * alpha + CL_de * de = CL_req
		// Cm0_CG  + Cm_alpha_CG * alpha + Cm_de * de = 0
		vAir := math.Max(5.0, tas-wNorth)
		qDyn := 0.5 * rho * vAir * vAir
		clReq := (massKg * 9.80665) / (qDyn * sRef)

		cmAlphaCG := -smFrac * clAlpha
		cm0CG := cm0AboutMRC + cl0*(xCG-base.Ref.MRCCAD.X)/cRef - 0.15*finCantRad
		cl0Eff := cl0 + clAlpha*effAlphaShift

		det := clAlpha*cmDe - clDe*cmAlphaCG
		var alphaRad, deRad float64
		if math.Abs(det) > 1e-6 {
			rhs1 := clReq - cl0Eff
			rhs2 := -cm0CG
			alphaRad = (rhs1*cmDe - rhs2*clDe) / det
			deRad = (clAlpha*rhs2 - cmAlphaCG*rhs1) / det
		} else {
			alphaRad = (clReq - cl0Eff) / clAlpha
		}

		// Induced + parasitic + trim/twist/cant drag buildup.
		kInd := 1.0 / (math.Pi * ar * oswaldE)
		cdTwistPenalty := 0.015 * (twistErrRad * twistErrRad)
		cdCantPenalty := 0.04 * (finCantRad * finCantRad)
		cdTrim := 0.02 * (deRad * deRad)
		cd := cd0Base + kInd*clReq*clReq + cdTwistPenalty + cdCantPenalty + cdTrim
		ld := clReq / math.Max(1e-5, cd)

		// Vertical gust load factor perturbation dNz = 1 + (0.5 * rho * V * S * CL_alpha * wUp) / (m * g).
		gustLoadG := 1.0 + (0.5*rho*vAir*sRef*clAlpha*math.Abs(wUp))/(massKg*9.80665)

		// Trajectory / approach dispersion over FlightTimeS:
		// Thrust-minus-drag acceleration + wind + Isp endurance scaling determines downrange, crossrange & apogee.
		dragN := qDyn * sRef * cd
		netAccel := (thrustN - dragN) / massKg
		ispFactor := ispS / baseIspS
		downrangeM := (tas+wNorth)*tFlight*ispFactor + 0.5*netAccel*tFlight*tFlight + 12.0*ld
		crossSideAccel := (qDyn * sRef * 0.45 * finCantRad) / massKg
		crossrangeM := wEast*tFlight + 0.5*crossSideAccel*tFlight*tFlight
		// Specific excess power Ps = (T - D) * V / (m * g) [m/s] integrated over tFlight [s] -> climb altitude [m].
		const g0 = 9.80665
		excessClimbRateMS := (math.Max(0, thrustN-dragN) * vAir) / (massKg * g0)
		apogeeAltM := math.Max(0, cfg.CruiseAltM+(wUp+excessClimbRateMS)*tFlight)

		metrics := map[string]float64{
			"mass_kg":           massKg,
			"x_cg_m":            xCG,
			"static_margin_pct": smPct,
			"trim_alpha_deg":    alphaRad * 180.0 / math.Pi,
			"trim_defl_deg":     deRad * 180.0 / math.Pi,
			"cl_trim":           clReq,
			"cd_trim":           cd,
			"ld":                ld,
			"max_load_factor_g": gustLoadG,
			"apogee_alt_m":      apogeeAltM,
			"downrange_m":       downrangeM,
			"crossrange_m":      crossrangeM,
		}
		return TrialOutcome{
			Metrics: metrics,
			Point2D: [2]float64{downrangeM, crossrangeM},
		}, nil
	}, nil
}
