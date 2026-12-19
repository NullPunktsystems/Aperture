// Package composites delegates Classical Laminate Theory (CLT), ply/core
// catalogs, Tsai-Wu strength, sandwich buckling, and TDP ply-book generation
// to Gongjang-core/pkg/composites, retaining Aperture's OML mass adapter.
package composites

import (
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	corecomp "github.com/NullPunktsystems/Gongjang-core/pkg/composites"
)

const DefaultAdhesiveFilmGm2PerInterface = corecomp.DefaultAdhesiveFilmGm2PerInterface

type (
	PlyMaterial             = corecomp.PlyMaterial
	CoreMaterial            = corecomp.CoreMaterial
	PlyLayer                = corecomp.PlyLayer
	SandwichCoreLayer       = corecomp.SandwichCoreLayer
	Laminate                = corecomp.Laminate
	CLTProperties           = corecomp.CLTProperties
	InPlaneAndBendingLoad   = corecomp.InPlaneAndBendingLoad
	PlyStressResult         = corecomp.PlyStressResult
	StrengthAnalysis        = corecomp.StrengthAnalysis
	PanelBucklingInput      = corecomp.PanelBucklingInput
	SandwichStabilityResult = corecomp.SandwichStabilityResult
	CutPatternRow           = corecomp.CutPatternRow
	CutPatternTable         = corecomp.CutPatternTable
)

var (
	EvaluateCLT                = corecomp.EvaluateCLT
	EvaluateStrength           = corecomp.EvaluateStrength
	EvaluatePanelBuckling      = corecomp.EvaluatePanelBuckling
	BuildTDPPlyBook            = corecomp.BuildTDPPlyBook
	NewQuasiIsotropicLaminate  = corecomp.NewQuasiIsotropicLaminate
	ListPlies                  = corecomp.ListPlies
	LookupPly                  = corecomp.LookupPly
	ListCores                  = corecomp.ListCores
	LookupCore                 = corecomp.LookupCore
	ValidatePlyMaterial        = corecomp.ValidatePlyMaterial
	ValidateCoreMaterial       = corecomp.ValidateCoreMaterial
)

// ApplyToOMLMassOptions copies base and populates ComponentArealGm2 with exact
// composite ply-stack + core + adhesive areal densities (g/m^2) for every valid
// component assignment, synchronizing composites into pkg/mass.
func ApplyToOMLMassOptions(base mass.OMLMassOptions, assignments map[string]Laminate) mass.OMLMassOptions {
	out := base
	out.ComponentArealGm2 = corecomp.MergeArealDensityMap(base.ComponentArealGm2, assignments)
	return out
}
