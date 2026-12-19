// Package montecarlo delegates seeded deterministic Monte Carlo dispersion
// analysis to Gongjang-core/pkg/optim/montecarlo, retaining Aperture's
// aerospace dispersion parameter names and aircraft evaluator.
package montecarlo

import (
	coremc "github.com/NullPunktsystems/Gongjang-core/pkg/optim/montecarlo"
)

// Canonical aerospace manufacturing and operational tolerance parameter names.
const (
	ParamStructuralMassDeltaKg = "structural_mass_delta_kg"
	ParamXCGShiftM             = "x_cg_shift_m"
	ParamWingIncidenceErrDeg   = "wing_incidence_err_deg"
	ParamWingTwistErrDeg       = "wing_twist_err_deg"
	ParamFinCantErrDeg         = "fin_cant_err_deg"
	ParamThrustTolPct          = "thrust_tol_pct"
	ParamIspTolPct             = "isp_tol_pct"
	ParamAtmoDensityTolPct     = "atmo_density_tol_pct"
	ParamWindGustNorthMPS      = "wind_gust_north_mps"
	ParamWindGustEastMPS       = "wind_gust_east_mps"
	ParamWindGustUpMPS         = "wind_gust_up_mps"
)

type (
	DistKind            = coremc.DistKind
	ParamDist           = coremc.ParamDist
	ConstraintBound     = coremc.ConstraintBound
	TrialOutcome        = coremc.TrialOutcome
	EvalFunc            = coremc.EvalFunc
	Config              = coremc.Config
	SampleRecord        = coremc.SampleRecord
	MetricStats         = coremc.MetricStats
	DispersionEllipse2D = coremc.DispersionEllipse2D
	ConstraintSummary   = coremc.ConstraintSummary
	ConvergencePoint    = coremc.ConvergencePoint
	Report              = coremc.Report
)

const (
	DistNormalTrunc3Sigma = coremc.DistNormalTrunc3Sigma
	DistUniform           = coremc.DistUniform
	DistTriangular        = coremc.DistTriangular
)

var (
	DeriveSampleSeeds = coremc.DeriveSampleSeeds
	Run               = coremc.Run
)
