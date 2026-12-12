// Package atmo delegates atmosphere, ISA 1976, MIL-HDBK-310, wind shear,
// microburst, and Dryden/von Karman turbulence models to Gongjang-core/pkg/atmo.
package atmo

import coreatmo "github.com/NullPunktsystems/Gongjang-core/pkg/atmo"

const (
	G0             = coreatmo.G0
	REarth         = coreatmo.REarth
	RDry           = coreatmo.RDry
	Gamma          = coreatmo.Gamma
	SutherlandBeta = coreatmo.SutherlandBeta
	SutherlandS    = coreatmo.SutherlandS
	T0             = coreatmo.T0
	P0             = coreatmo.P0
	Rho0           = coreatmo.Rho0
	A0             = coreatmo.A0
	MolRatioWater  = coreatmo.MolRatioWater
	MaxGeopotAlt   = coreatmo.MaxGeopotAlt
)

type (
	AtmoState           = coreatmo.AtmoState
	Atmosphere          = coreatmo.Atmosphere
	ISA1976             = coreatmo.ISA1976
	MIL310Profile       = coreatmo.MIL310Profile
	TabulatedAtmosphere = coreatmo.TabulatedAtmosphere
	WindSample          = coreatmo.WindSample
	SteadyWindShear     = coreatmo.SteadyWindShear
	Microburst          = coreatmo.Microburst
	TurbulenceModel     = coreatmo.TurbulenceModel
	TurbulenceConfig    = coreatmo.TurbulenceConfig
	Turbulence          = coreatmo.Turbulence
)

const (
	MIL310Hot1Pct   = coreatmo.MIL310Hot1Pct
	MIL310Hot10Pct  = coreatmo.MIL310Hot10Pct
	MIL310Cold1Pct  = coreatmo.MIL310Cold1Pct
	MIL310Cold10Pct = coreatmo.MIL310Cold10Pct
	MIL310Polar     = coreatmo.MIL310Polar
	MIL310Tropical  = coreatmo.MIL310Tropical

	TurbNone      = coreatmo.TurbNone
	TurbDryden    = coreatmo.TurbDryden
	TurbVonKarman = coreatmo.TurbVonKarman
)

var (
	GeomToGeopot            = coreatmo.GeomToGeopot
	GeopotToGeom            = coreatmo.GeopotToGeom
	SutherlandViscosity     = coreatmo.SutherlandViscosity
	SpeedOfSound            = coreatmo.SpeedOfSound
	ReynoldsNumber          = coreatmo.ReynoldsNumber
	SaturationVaporPressure = coreatmo.SaturationVaporPressure
	DefaultISA              = coreatmo.DefaultISA
	DensityAltitude         = coreatmo.DensityAltitude
	NewMIL310               = coreatmo.NewMIL310
	ImpactPressure          = coreatmo.ImpactPressure
	TASFromMach             = coreatmo.TASFromMach
	EASFromTAS              = coreatmo.EASFromTAS
	TASFromEAS              = coreatmo.TASFromEAS
	CASFromTAS              = coreatmo.CASFromTAS
	NewTurbulence           = coreatmo.NewTurbulence
)
