//go:build internal_research

package evo

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
)

const hasResearchObservables = true

func evalFrontalSectorDBSM(pm *mesh.PanelMesh, highFidelity bool) float64 {
	if pm == nil || len(pm.Faces) == 0 {
		return 0
	}
	cfg := rcs.DefaultConfig()
	cfg.EnableSBR = highFidelity
	cfg.EnableShadowing = highFidelity
	solver := rcs.NewSolver(pm, cfg)
	var sumM2 float64
	validCount := 0
	for _, azDeg := range frontalSectorAzDeg {
		asp := solver.SolveAspect(azDeg*math.Pi/180.0, 0.0, nil)
		if !isFiniteF64(asp.TotalDBSM) {
			continue
		}
		clamped := clamp(asp.TotalDBSM, -120.0, 120.0)
		sumM2 += math.Pow(10.0, clamped/10.0)
		validCount++
	}
	if validCount == 0 || !isFiniteF64(sumM2) {
		return 0
	}
	avgM2 := sumM2 / float64(validCount)
	return 10.0 * math.Log10(math.Max(1e-12, avgM2))
}

func evalPlanformAudit(cp *model.AircraftModel, pm *mesh.PanelMesh, frontalDBSM float64) (alignmentScore, cornerPen float64) {
	audit := rcs.AuditStealth(cp, pm, rcs.AuditConfig{FreqHz: 10e9, FrontalBaseDBSM: frontalDBSM})
	for _, tc := range audit.TailCantChecks {
		if tc.IsCornerRisk {
			cornerPen += 25.0
		}
	}
	return audit.PlanformAlignmentScore, cornerPen
}

func evalNozzleIRKwSr(altM, mach, nozzleAR float64) float64 {
	mwirSensor := ir.DefaultFighterIRST(ir.BandMWIR)
	lwirSensor := ir.DefaultFighterIRST(ir.BandLWIR)
	nozzleType := ir.NozzleAxisymmetric
	if nozzleAR >= 2.0 {
		nozzleType = ir.NozzleStealth2D
	}
	mixFactor := 1.0 / (1.0 + 0.18*(nozzleAR-1.0))
	irCfg := ir.TargetConfig{
		AltM:           altM,
		Mach:           mach,
		RelHumidity:    0.4,
		WetAreaM2:      65.0,
		SkinEmissivity: 0.65,
		NozzleType:     nozzleType,
		NozzleExitArea: 0.55 * mixFactor,
		NozzleTempK:    820.0 - 35.0*(nozzleAR-1.0),
		NozzleEmiss:    0.75,
		PlumeTempK:     900.0 - 45.0*(nozzleAR-1.0),
		PlumeLengthM:   4.5 * mixFactor,
		PlumeEmiss:     0.18,
	}
	mwir := ir.EvaluateAspect(irCfg, mwirSensor, 180.0)
	lwir := ir.EvaluateAspect(irCfg, lwirSensor, 180.0)
	return (mwir.TotalIntWsr + lwir.TotalIntWsr) * 1e-3
}
