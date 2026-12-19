//go:build !internal_research

package evo

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const hasResearchObservables = false

func evalFrontalSectorDBSM(_ *mesh.PanelMesh, _ bool) float64 {
	return 0
}

func evalPlanformAudit(_ *model.AircraftModel, _ *mesh.PanelMesh, _ float64) (alignmentScore, cornerPen float64) {
	return 100.0, 0
}

func evalNozzleIRKwSr(_, _, _ float64) float64 {
	return 0
}
