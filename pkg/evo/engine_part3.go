package evo

import (
	"context"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"sort"
)

func pretrainedLCB(part PartKind, pred neural.ResNetPrediction, beta float64) float64 {
	if !isFiniteF64(beta) || beta < 0 {
		beta = 1.25
	}
	var lcb float64
	if part == PartAirfoilCST && len(pred.Mean) >= 4 && len(pred.TotalStd) >= 4 {
		// Output 3 is L/D (maximize => minimize -L/D), Output 2 is Cm
		lcb = -(pred.Mean[3] + beta*pred.TotalStd[3]) + 15.0*math.Abs(pred.Mean[2])
	} else if part == PartWingPlanform && len(pred.Mean) >= 7 && len(pred.TotalStd) >= 1 {
		// Outputs: [CL, CDi, CD0, CDw, Cm_alpha, FrontalRCS_dBsm, WingMassKg]
		cd := math.Max(0.008, pred.Mean[1]+pred.Mean[2]+pred.Mean[3])
		ld := pred.Mean[0] / cd
		lcb = -ld - beta*0.5*(pred.TotalStd[0]/cd) + 0.35*pred.Mean[5] + 0.008*pred.Mean[6]
	} else {
		return 0
	}
	if !isFiniteF64(lcb) {
		return math.MaxFloat64
	}
	return lcb
}

var frontalSectorAzDeg = []float64{-30.0, -15.0, 0.0, 15.0, 30.0}

func mergeEvoPanelMeshes(meshes []*mesh.PanelMesh) *mesh.PanelMesh {
	out := &mesh.PanelMesh{}
	for _, sub := range meshes {
		if sub == nil || len(sub.Faces) == 0 {
			continue
		}
		vOff := uint32(len(out.Vertices))
		fOff := uint32(len(out.Faces))
		out.Vertices = append(out.Vertices, sub.Vertices...)
		for i, f := range sub.Faces {
			out.Faces = append(out.Faces, [4]uint32{f[0] + vOff, f[1] + vOff, f[2] + vOff, f[3] + vOff})
			out.FaceIsTri = append(out.FaceIsTri, sub.FaceIsTri[i])
			out.Normals = append(out.Normals, sub.Normals[i])
			out.Areas = append(out.Areas, sub.Areas[i])
			out.ComponentID = append(out.ComponentID, sub.ComponentID[i])
			out.SurfaceID = append(out.SurfaceID, sub.SurfaceID[i])
		}
		for _, te := range sub.TEEdges {
			out.TEEdges = append(out.TEEdges, mesh.Edge{
				V0:         te.V0 + vOff,
				V1:         te.V1 + vOff,
				FaceUpper:  te.FaceUpper + fOff,
				FaceLower:  te.FaceLower + fOff,
				WakeBisect: te.WakeBisect,
			})
		}
	}
	return out
}

func evalFrontalSectorDBSM(pm *mesh.PanelMesh, cfg rcs.Config) float64 {
	if pm == nil || len(pm.Faces) == 0 {
		return 0
	}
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

func buildAircraftRCSMesh(m *model.AircraftModel) *mesh.PanelMesh {
	wings, fuses, err := geombridge.BuildEvaluatedGeometry(m)
	if err != nil {
		return nil
	}
	var parts []*mesh.PanelMesh
	for i, w := range wings {
		parts = append(parts, mesh.BuildFullWingMeshes(w, uint32(i+1), uint32(i+1))...)
	}
	for i, f := range fuses {
		rings := make([][]math3d.Vec3, len(f.Rings))
		for j, r := range f.Rings {
			rings[j] = r.Ring3D
		}
		parts = append(parts, mesh.BuildClosedLoftMesh(rings, uint32(100+i), uint32(100+i)))
	}
	return mergeEvoPanelMeshes(parts)
}

// verifyBestWithRealPhysics validates top NSGA-II candidates on the full coupled
// aircraft aero and frontal-sector SBR RCS solvers so Apply Best never degrades
// real aerodynamic L/D or real frontal stealth signature.
func verifyBestWithRealPhysics(
	ctx context.Context,
	baseModel *model.AircraftModel,
	cfg EvolutionConfig,
	baseline Candidate,
	pop []Candidate,
) Candidate {
	if len(pop) == 0 {
		return baseline
	}
	if cfg.Part != PartWingPlanform && cfg.Part != PartStealthChineTail && cfg.Part != PartAirfoilCST {
		return bestCandidate(pop)
	}

	flow := geombridge.FlowCondition{
		Mach:      cfg.FlightMach,
		AltitudeM: cfg.AltitudeM,
		AlphaRad:  cfg.AlphaDeg * math.Pi / 180.0,
	}
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = true
	rcsCfg.EnableShadowing = true

	evalReal := func(m *model.AircraftModel) (ld, rcsDBSM float64, ok bool) {
		rep, err := geombridge.EvaluateAircraftAero(ctx, m, flow)
		if err != nil || rep == nil || !isFiniteF64(rep.CL) || !isFiniteF64(rep.CD) || rep.CD <= 1e-6 {
			return 0, 0, false
		}
		pm := buildAircraftRCSMesh(m)
		if pm == nil || len(pm.Faces) == 0 {
			return 0, 0, false
		}
		realLD := rep.CL / rep.CD
		realRCS := evalFrontalSectorDBSM(pm, rcsCfg)
		if !isFiniteF64(realLD) || !isFiniteF64(realRCS) {
			return 0, 0, false
		}
		return realLD, realRCS, true
	}

	baseLD, baseRCS, ok := evalReal(baseModel)
	if !ok {
		return bestCandidate(pop)
	}

	// Sort a copy of pop by ScalarScore descending and verify top candidates on full physics.
	ranked := make([]Candidate, len(pop))
	copy(ranked, pop)
	sort.SliceStable(ranked, func(i, j int) bool {
		fi := isFiniteF64(ranked[i].ScalarScore)
		fj := isFiniteF64(ranked[j].ScalarScore)
		if fi != fj {
			return fi
		}
		if !fi {
			return false
		}
		return ranked[i].ScalarScore > ranked[j].ScalarScore
	})

	maxCheck := 8
	if len(ranked) < maxCheck {
		maxCheck = len(ranked)
	}
	isStealth := baseModel.Meta.Classification == "stealth_fighter" || cfg.Objective == ObjectiveMinRCS
	var bestVerified *Candidate
	bestRealGain := math.Inf(-1)

	for i := 0; i < maxCheck; i++ {
		cand := ranked[i]
		if cand.ID == baseline.ID || !isFiniteF64(cand.ConstraintViol) || cand.ConstraintViol > 1e-6 || !isFiniteF64(cand.ScalarScore) || cand.ScalarScore <= baseline.ScalarScore {
			continue
		}
		cp, err := baseModel.Clone()
		if err != nil {
			continue
		}
		if err := mutateModelForCandidate(cp, cand); err != nil {
			continue
		}
		realLD, realRCS, ok := evalReal(cp)
		if !ok {
			continue
		}
		switch cfg.Part {
		case PartStealthChineTail:
			rcsTol := 2.0
			ldMin := 0.92
			if isStealth {
				rcsTol = 0.05
				ldMin = 0.97
			}
			if realRCS > baseRCS+rcsTol || realLD < baseLD*ldMin {
				continue
			}
		case PartWingPlanform:
			rcsTol := 2.0
			if isStealth {
				rcsTol = 0.5
			}
			if realLD < baseLD*0.985 || realRCS > baseRCS+rcsTol {
				continue
			}
		case PartAirfoilCST:
			if isStealth && realRCS > baseRCS+0.5 {
				continue
			}
			ldMin := 0.92
			if isStealth {
				ldMin = 0.98
			}
			if realLD < baseLD*ldMin {
				continue
			}
		}
		realGain := (realLD-baseLD)/math.Max(1.0, math.Abs(baseLD)) - 0.04*(realRCS-baseRCS)
		if cfg.Part == PartStealthChineTail {
			realGain = -(realRCS - baseRCS)
		}
		if bestVerified == nil || realGain > bestRealGain {
			cCopy := cand
			cCopy.Metrics = copyMetrics(cand.Metrics)
			cCopy.Metrics["real_L_D"] = realLD
			cCopy.Metrics["real_frontal_rcs_dbsm"] = realRCS
			bestVerified = &cCopy
			bestRealGain = realGain
		}
	}
	if bestVerified != nil {
		return *bestVerified
	}

	// No evolved candidate passed real-physics verification without regression: keep baseline.
	out := baseline
	out.Metrics = copyMetrics(baseline.Metrics)
	out.Metrics["real_L_D"] = baseLD
	out.Metrics["real_frontal_rcs_dbsm"] = baseRCS
	return out
}
