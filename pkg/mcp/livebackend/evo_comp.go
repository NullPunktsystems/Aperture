package livebackend

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/airfoillab"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/fsi"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/isar"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/sizing"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/thermal"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/topology"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	maxEvoPopulation  = 256
	maxEvoGenerations = 200
	maxTopoGridDim    = 128
	maxTopoGridCells  = 4096
	maxTopoIterations = 200
	maxISARFreqBins   = 256
	maxISARAspectBins = 256
	maxISARTopK       = 256
	evoProbeTimeout   = 2 * time.Second
)

func (lb *LiveBackend) handleEvoProbeHardware(ctx context.Context, _ *model.AircraftModel, args map[string]any) (any, error) {
	probeCtx, cancel := context.WithTimeout(ctx, evoProbeTimeout)
	defer cancel()
	gpuProbe := compute.ProbeLocalGPU(probeCtx)
	colabProbe := colab.NewClient().Probe(probeCtx)
	workload := intArg(args, "workload_score", 2500)
	routing := compute.RouteCompute(compute.RouteConfig{
		RequestedBackend: compute.BackendAuto,
		WorkloadScore:    workload,
		Policy:           compute.DefaultAutoOffloadPolicy(),
	}, gpuProbe, colabProbe.Available)

	return map[string]any{
		"local_gpu": gpuProbe,
		"colab_cli": colabProbe,
		"routing":   routing,
	}, nil
}

func (lb *LiveBackend) handleEvoRunPartEvolution(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pop := intArg(args, "population", 12)
	if pop < 1 || pop > maxEvoPopulation {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("evo_run_part_evolution: population %d out of range [1, %d]", pop, maxEvoPopulation),
		}
	}
	gens := intArg(args, "generations", 6)
	if gens < 1 || gens > maxEvoGenerations {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("evo_run_part_evolution: generations %d out of range [1, %d]", gens, maxEvoGenerations),
		}
	}

	partStr, _ := args["part"].(string)
	if partStr == "" {
		partStr = string(evo.PartAirfoilCST)
	}
	if partStr == "stealth_tail" {
		partStr = string(evo.PartStealthChineTail)
	}

	backendStr, _ := args["backend"].(string)
	if backendStr == "" {
		backendStr = string(evo.BackendAuto)
	}
	colabGPU, _ := args["colab_gpu"].(string)
	if colabGPU == "" {
		colabGPU = string(evo.ColabGPUL4)
	}

	cfg := evo.EvolutionConfig{
		Part:               evo.PartKind(partStr),
		Backend:            evo.ComputeBackendKind(backendStr),
		ColabGPU:           evo.ColabGPU(colabGPU),
		PopSize:            pop,
		Generations:        gens,
		Seed:               int64(intArg(args, "seed", 42)),
		FlightMach:         floatArg(args, "flight_mach", 0.25),
		AltitudeM:          floatArg(args, "altitude_m", 3000.0),
		AlphaDeg:           floatArg(args, "alpha_deg", 3.0),
		UseNeuralSurrogate: boolArg(args, "use_surrogate", true),
	}

	res, err := evo.RunEvolution(ctx, m, cfg, nil)
	if err != nil {
		return nil, err
	}

	sanitizeCand := func(c evo.Candidate) evo.Candidate {
		c.CrowdingDist = sanitizeFinite(c.CrowdingDist, 1e9)
		for i := range c.Objectives {
			c.Objectives[i] = sanitizeFinite(c.Objectives[i], 0)
		}
		return c
	}
	res.Baseline = sanitizeCand(res.Baseline)
	res.Best = sanitizeCand(res.Best)
	for i := range res.ParetoFront {
		res.ParetoFront[i] = sanitizeCand(res.ParetoFront[i])
	}

	surrR2 := 0.0
	savedEvals := 0
	if len(res.History) > 0 {
		last := res.History[len(res.History)-1]
		surrR2 = sanitizeFinite(last.SurrogateR2, 0)
		savedEvals = last.ExactEvalsSaved
	}

	return map[string]any{
		"revision_id":       m.Revision,
		"part":              res.Part,
		"backend_requested": res.BackendRequested,
		"backend_used":      res.BackendUsed,
		"routing_reason":    res.RoutingReason,
		"elapsed_ms":        res.ElapsedMS,
		"baseline":          res.Baseline,
		"best":              res.Best,
		"pareto_count":      len(res.ParetoFront),
		"pareto_front":      res.ParetoFront,
		"surrogate_r2":      surrR2,
		"exact_evals_saved": savedEvals,
		"generations":       len(res.History),
	}, nil
}

func (lb *LiveBackend) handleEvoTopologyOptimizeRib(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nx := intArg(args, "nx", 20)
	ny := intArg(args, "ny", 8)
	maxIter := intArg(args, "max_iter", 25)
	volFrac := floatArg(args, "volume_frac", 0.45)
	if nx < 1 || nx > maxTopoGridDim || ny < 1 || ny > maxTopoGridDim || nx*ny > maxTopoGridCells {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("evo_topology_optimize_rib: grid %dx%d exceeds bounds (1..%d per axis, max %d cells)", nx, ny, maxTopoGridDim, maxTopoGridCells),
		}
	}
	if maxIter < 1 || maxIter > maxTopoIterations {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("evo_topology_optimize_rib: max_iter %d out of range [1, %d]", maxIter, maxTopoIterations),
		}
	}
	if math.IsNaN(volFrac) || math.IsInf(volFrac, 0) || volFrac <= 0 || volFrac > 1.0 {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("evo_topology_optimize_rib: volume_frac %v out of range (0, 1]", volFrac),
		}
	}

	lcStr, _ := args["load_case"].(string)
	if lcStr == "" {
		lcStr = string(topology.LoadCaseWingRib)
	}
	cfg := topology.SIMPConfig{
		LoadCase:     topology.LoadCase(lcStr),
		Nx:           nx,
		Ny:           ny,
		VolumeFrac:   volFrac,
		MaxIter:      maxIter,
		GyroidInfill: boolArg(args, "gyroid_infill", false),
	}
	res, err := topology.RunSIMP(ctx, cfg)
	if err != nil {
		return nil, err
	}
	stiffGainPct := 0.0
	if res.InitialCompliance > 0 {
		stiffGainPct = 100.0 * (1.0 - res.FinalCompliance/res.InitialCompliance)
	}
	return map[string]any{
		"revision_id":        m.Revision,
		"load_case":          res.Config.LoadCase,
		"iterations":         res.Iterations,
		"initial_compliance": res.InitialCompliance,
		"final_compliance":   res.FinalCompliance,
		"stiffness_gain_pct": stiffGainPct,
		"mass_reduction_pct": (1.0 - res.VolumeFraction) * 100.0,
		"volume_fraction":    res.VolumeFraction,
		"cutout_count":       len(res.CutoutContours),
		"cutout_contours":    res.CutoutContours,
	}, nil
}

func (lb *LiveBackend) handleEvoApplyCandidate(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	partStr, _ := args["part"].(string)
	if partStr == "stealth_tail" {
		partStr = string(evo.PartStealthChineTail)
	}
	genome := floatSliceArg(args, "genome", nil)
	if len(genome) == 0 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "evo_apply_candidate requires non-empty genome"}
	}
	candID, _ := args["candidate_id"].(string)
	if candID == "" {
		candID = "evo_cand_1"
	}
	rationale, _ := args["rationale"].(string)
	if rationale == "" {
		rationale = "apply evolved candidate " + candID
	}

	cmd := evo.ApplyCandidateToModel(m, evo.Candidate{
		ID:     candID,
		Part:   evo.PartKind(partStr),
		Genome: genome,
	})
	next, diff, err := lb.CommitCommand(ctx, cmd, rationale)
	if err != nil {
		return nil, err
	}
	lb.recordRevisionModel(next)
	return map[string]any{
		"revision_id":  next.Revision,
		"candidate_id": candID,
		"part":         partStr,
		"diff":         diff,
	}, nil
}

func (lb *LiveBackend) handleCompAeroelasticFSI(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	mach := floatArg(args, "mach", 0.50)
	alphaDeg := floatArg(args, "alpha_deg", 3.0)
	altM := floatArg(args, "altitude_m", 6000.0)
	ailDeflDeg := floatArg(args, "aileron_defl_deg", 5.0)

	st := (atmo.ISA1976{}).Sample(altM)
	tas := atmo.TASFromMach(mach, st)
	qPa := floatArg(args, "dynamic_q_pa", 0.5*st.Rho*tas*tas)

	span := math.Max(4.0, m.Ref.BRef)
	cRoot, cTip := math.Max(0.5, m.Ref.CRef)*1.15, math.Max(0.4, m.Ref.CRef)*0.85
	sweepRad := 0.0
	if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
		w := m.Geometry.Wings[0]
		s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
		cRoot, cTip = s0.Chord, s1.Chord
		sweepRad = s1.SweepRad
		if w.Symmetric {
			span = 2.0 * s1.SpanY
		} else {
			span = s1.SpanY
		}
	}

	vlmMesh := l2.BuildPlanformMesh("main_wing", span, 8, 3,
		func(eta float64) float64 { return cRoot + eta*(cTip-cRoot) },
		func(eta float64) float64 { return eta * (0.5 * span) * math.Tan(sweepRad) },
	)
	// Attach aileron control surface to outboard strips for effectiveness calculation.
	for i := range vlmMesh.Panels {
		eta := math.Abs(vlmMesh.Panels[i].Collocation.Y) / (0.5 * span)
		if eta >= 0.55 && eta <= 0.95 {
			sign := 1.0
			if vlmMesh.Panels[i].Collocation.Y < 0 {
				sign = -1.0
			}
			vlmMesh.Panels[i].ControlSlot = int(model.SlotAileron)
			vlmMesh.Panels[i].ControlGain = 0.5 * sign
		}
	}

	semiSpan := 0.5 * span
	boxes := make([]structures.WingboxStationSpec, 6)
	for i := range boxes {
		eta := float64(i) / float64(len(boxes)-1)
		c := cRoot + eta*(cTip-cRoot)
		boxes[i] = structures.WingboxStationSpec{
			Y:             eta * semiSpan,
			BoxWidthM:     0.45 * c,
			BoxHeightM:    0.12 * c,
			SkinUpperM:    0.004 * (1.0 - 0.4*eta),
			SkinLowerM:    0.004 * (1.0 - 0.4*eta),
			SparWebFrontM: 0.004,
			SparWebRearM:  0.003,
			StringerArea:  0.0008 * (1.0 - 0.4*eta),
			Material:      structures.MatAl7075T6,
		}
	}
	stiff := fsi.StiffnessFromWingbox(boxes, 0.35, sweepRad)

	fsiCfg := fsi.Config{
		VLM: l2.Config{
			Formulation: l2.FormHorseshoe,
			Mach:        math.Min(0.84, mach),
			Alpha:       alphaDeg * math.Pi / 180.0,
		},
		DynamicQPa:  qPa,
		RhoKgM3:     st.Rho,
		Stiffness:   stiff,
		UseAitken:   true,
		AileronSlot: model.SlotAileron,
	}

	res, err := fsi.Solve(ctx, vlmMesh, fsiCfg)
	if err != nil {
		return nil, err
	}
	jig, _ := fsi.SolveJigTwist(ctx, vlmMesh, fsiCfg)
	ail, _ := fsi.ComputeAileronEffectiveness(ctx, vlmMesh, fsiCfg, ailDeflDeg*math.Pi/180.0)

	return map[string]any{
		"revision_id":           m.Revision,
		"converged":             res.Converged,
		"iterations":            res.Iterations,
		"dynamic_q_pa":          res.DynamicQPa,
		"q_divergence_est_pa":   sanitizeFinite(res.QDivergenceEstPa, 1e9),
		"divergence_ratio":      sanitizeFinite(res.DivergenceRatio, 0),
		"divergence_warning":    res.DivergenceWarning,
		"rigid_cl":              res.RigidCL,
		"elastic_cl":            res.ElasticCL,
		"cl_ratio":              res.CLRatio,
		"rigid_cm":              res.RigidCm,
		"elastic_cm":            res.ElasticCm,
		"max_tip_deflection_m":  res.MaxTipDeflectionM,
		"max_elastic_twist_deg": res.MaxAbsElasticTwistDeg,
		"jig_twist":             jig,
		"aileron_effectiveness": ail,
	}, nil
}

func (lb *LiveBackend) handleCompThermalSoak(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	mach := floatArg(args, "mach", 2.2)
	altM := floatArg(args, "altitude_m", 15000.0)

	mats := thermal.AllMaterials()
	baseMat := mats[0]
	if len(mats) >= 3 {
		baseMat = mats[2] // Ti-6Al-4V baseline zone properties
	}
	zones := thermal.DefaultAirframeZones(baseMat)
	fc := thermal.FlightCondition{
		Mach:      mach,
		AltitudeM: altM,
	}

	zoneResults := make([]*thermal.ZoneResult, 0, len(zones))
	maxTeqK := 0.0
	for _, z := range zones {
		zr, err := thermal.SolveEquilibrium(z, fc)
		if err != nil {
			return nil, err
		}
		if zr.TEquilibriumK > maxTeqK {
			maxTeqK = zr.TEquilibriumK
		}
		zoneResults = append(zoneResults, zr)
	}

	matScreening := make([]thermal.MaterialAssessment, 0, len(mats))
	for _, mat := range mats {
		matScreening = append(matScreening, thermal.AssessMaterial(mat, maxTeqK, 0.5))
	}

	return map[string]any{
		"revision_id":        m.Revision,
		"mach":               mach,
		"altitude_m":         altM,
		"peak_eq_temp_k":     maxTeqK,
		"zones":              zoneResults,
		"material_screening": matScreening,
	}, nil
}

func (lb *LiveBackend) handleCompSizingConstraints(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	propStr, _ := args["propulsion"].(string)
	if propStr == "" {
		propStr = string(sizing.PropPistonProp)
	}
	ar := (m.Ref.BRef * m.Ref.BRef) / math.Max(1.0, m.Ref.SRef)
	req := sizing.Requirements{
		Propulsion:    sizing.PropulsionKind(propStr),
		Polar:         sizing.AeroPolar{CD0: 0.025, AspectRatio: ar, OswaldE: 0.80, CLMaxClean: 1.5, CLMaxTakeoff: 1.7, CLMaxLanding: 2.0},
		VStallMS:      floatArg(args, "v_stall_m_s", 26.0),
		TakeoffFieldM: floatArg(args, "takeoff_field_m", 600.0),
		CruiseMach:    floatArg(args, "cruise_mach", 0.22),
		CruiseAltM:    floatArg(args, "cruise_alt_m", 2500.0),
		TurnNz:        floatArg(args, "turn_nz", 0.0),
		CeilingAltM:   4500.0,
	}

	diag, err := sizing.ComputeDiagram(req)
	if err != nil {
		return nil, err
	}

	var eval *sizing.Evaluation
	if pt, ptErr := sizing.DesignPointFromModel(m); ptErr == nil {
		eval, _ = sizing.EvaluateDesignPoint(diag, pt)
	}

	return map[string]any{
		"revision_id":       m.Revision,
		"curve_count":       len(diag.Curves),
		"optimal_ws_pa":     diag.OptimalPoint.WSPa,
		"optimal_tw":        diag.OptimalPoint.TWSL,
		"feasible_envelope": diag.HasFeasibleRegion,
		"evaluation":        eval,
	}, nil
}

func (lb *LiveBackend) handleCompISARImage(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nFreq := intArg(args, "n_freq", 16)
	if nFreq < 1 || nFreq > maxISARFreqBins {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("comp_isar_image: n_freq %d out of range [1, %d]", nFreq, maxISARFreqBins),
		}
	}
	nAspect := intArg(args, "n_aspect", 16)
	if nAspect < 1 || nAspect > maxISARAspectBins {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("comp_isar_image: n_aspect %d out of range [1, %d]", nAspect, maxISARAspectBins),
		}
	}
	topK := intArg(args, "top_k", 6)
	if topK < 1 || topK > maxISARTopK {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("comp_isar_image: top_k %d out of range [1, %d]", topK, maxISARTopK),
		}
	}

	var meshes []*mesh.PanelMesh
	compNames := map[uint32]string{}
	for i, w := range m.Geometry.Wings {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cid := uint32(i + 1)
		compNames[cid] = w.ID
		if ew, err := component.EvaluateWing(w, 19); err == nil {
			if pm := mesh.BuildWingMesh(ew, cid, cid); pm != nil {
				meshes = append(meshes, pm)
			}
		}
	}
	for i, f := range m.Geometry.Fuselages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cid := uint32(100 + i + 1)
		compNames[cid] = f.ID
		if ef, err := component.EvaluateFuselage(f, 16); err == nil {
			if pm := buildFuselagePanelMesh(ef, cid, cid); pm != nil {
				meshes = append(meshes, pm)
			}
		}
	}
	combined := mergePanelMeshes(meshes...)
	if len(combined.Faces) == 0 {
		combined = mesh.BuildSphereMesh(1.0, 10, 14)
	}

	cfg := isar.DefaultConfig()
	cfg.CenterFreqHz = floatArg(args, "center_freq_hz", 10e9)
	cfg.BandwidthHz = floatArg(args, "bandwidth_hz", 1.5e9)
	cfg.CenterAzDeg = floatArg(args, "center_az_deg", 0.0)
	cfg.ElDeg = floatArg(args, "el_deg", 0.0)
	cfg.ApertureDeg = floatArg(args, "aperture_deg", 8.0)
	cfg.NFreq = nFreq
	cfg.NAspect = nAspect
	cfg.TopK = topK
	cfg.ComponentNames = compNames

	solver := rcs.NewSolver(combined, rcs.DefaultConfig())
	img, err := isar.Synthesize(ctx, solver, cfg)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"revision_id":       m.Revision,
		"center_freq_hz":    img.CenterFreqHz,
		"bandwidth_hz":      img.BandwidthHz,
		"range_res_m":       img.RangeResM,
		"cross_range_res_m": img.CrossRangeResM,
		"grid_nx":           len(img.DownRangeAxisM),
		"grid_ny":           len(img.CrossRangeAxis),
		"peak_dbsm":         sanitizeFinite(img.PeakDBSM, -80.0),
		"hotspot_count":     len(img.Hotspots),
		"hotspots":          img.Hotspots,
	}, nil
}

func (lb *LiveBackend) handleCompAirfoilLab(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	var codes []string
	if raw, ok := args["airfoils"].([]any); ok {
		for _, item := range raw {
			if s, ok := item.(string); ok && s != "" {
				codes = append(codes, s)
			}
		}
	} else if ss, ok := args["airfoils"].([]string); ok {
		codes = append(codes, ss...)
	}
	if len(codes) == 0 {
		codes = []string{"0012", "2412"}
	}

	specs := make([]model.AirfoilSpec, len(codes))
	for i, c := range codes {
		specs[i] = model.AirfoilSpec{Type: "naca4", Code: c}
	}

	re := floatArg(args, "reynolds", 3e6)
	mach := floatArg(args, "mach", 0.20)
	alphas := floatSliceArg(args, "alpha_deg", []float64{-2, 0, 2, 4, 6, 8})

	comp, err := airfoillab.CompareAirfoils(ctx, specs, []float64{re}, mach, alphas)
	if err != nil {
		return nil, err
	}

	out := map[string]any{
		"revision_id": m.Revision,
		"mach":        mach,
		"reynolds":    re,
		"comparison":  comp,
	}

	if boolArg(args, "include_propwash", false) {
		disk := airfoillab.ActuatorDiskSpec{
			CenterCAD:        math3d.Vec3{X: 0, Y: 0, Z: 0},
			AxisCAD:          math3d.Vec3{X: 1, Y: 0, Z: 0},
			RadiusM:          0.95,
			ThrustN:          2200.0,
			PowerW:           130000.0,
			OmegaRadS:        260.0,
			RhoKgM3:          1.225,
			UseConwayProfile: true,
		}
		samples := airfoillab.ActuatorDiskPropwash(disk, 55.0, []math3d.Vec3{
			{X: 1.5, Y: 0.3, Z: 0.0},
			{X: 1.5, Y: 0.6, Z: 0.0},
		})
		out["propwash_samples"] = samples
	}
	return out, nil
}
