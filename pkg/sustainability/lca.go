// Package sustainability delegates ISO 14040/14044 LCA and ICAO Annex 16 Vol. III
// CO2 metric evaluation to Gongjang-core/pkg/sustainability.
package sustainability

import coresust "github.com/NullPunktsystems/Gongjang-core/pkg/sustainability"

type (
	FuelPathway = coresust.FuelPathway
	LCAInput    = coresust.LCAInput
	LCAResult   = coresust.LCAResult
)

const (
	PathwayJetA     = coresust.PathwayJetA
	PathwayHEFASAF  = coresust.PathwayHEFASAF
	PathwayPtLSAF   = coresust.PathwayPtLSAF
	PathwayGreenLH2 = coresust.PathwayGreenLH2
	PathwayElectric = coresust.PathwayElectric
)

var EvaluateLCA = coresust.EvaluateLCA
