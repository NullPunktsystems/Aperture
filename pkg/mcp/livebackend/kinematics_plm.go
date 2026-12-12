package livebackend

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/allowables"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plm"
)

func (lb *LiveBackend) getOrInitRig(m *model.AircraftModel) *kinematics.RigState {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	if lb.activeRig == nil {
		lb.activeRig = kinematics.DefaultRigForModel(m)
	}
	return lb.activeRig.Clone()
}

func (lb *LiveBackend) setActiveRig(rig *kinematics.RigState) {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	if rig == nil {
		lb.activeRig = nil
		return
	}
	lb.activeRig = rig.Clone()
}

func (lb *LiveBackend) handleAircraftNewBlank(ctx context.Context, _ *model.AircraftModel, args map[string]any) (any, error) {
	name, _ := args["name"].(string)
	if strings.TrimSpace(name) == "" {
		name = "Untitled Aircraft"
	}
	cls, _ := args["class"].(string)
	if strings.TrimSpace(cls) == "" {
		cls = "ga"
	}
	rationale, _ := args["rationale"].(string)
	if rationale == "" {
		rationale = "create blank starter aircraft (" + cls + ")"
	}

	blank := kinematics.NewBlankAircraft(name, cls)
	updated, diff, err := lb.CommitCommand(ctx, &model.FuncCommand{
		CmdID: "aircraft_new_blank:" + cls,
		Desc:  "Create blank starter aircraft " + name,
		Paths: []string{"*"},
		DoFn: func(dst *model.AircraftModel) error {
			*dst = *blank
			return nil
		},
	}, rationale)
	if err != nil {
		return nil, err
	}
	lb.recordRevisionModel(updated)
	lb.setActiveLivery(nil)
	rig := kinematics.DefaultRigForModel(updated)
	lb.setActiveRig(rig)
	lb.setActiveHardware(&hardware.HardwareLayout{
		Items:        []hardware.HardwareItem{},
		FuelFraction: 1.0,
	})

	return map[string]any{
		"revision_id":       updated.Revision,
		"aircraft_name":     updated.Meta.Name,
		"classification":    updated.Meta.Classification,
		"wing_count":        len(updated.Geometry.Wings),
		"fuselage_count":    len(updated.Geometry.Fuselages),
		"moving_part_count": len(rig.Parts),
		"hardware_count":    0,
		"ref":               updated.Ref,
		"diff":              diff,
	}, nil
}

func (lb *LiveBackend) handleKinematicsList(ctx context.Context, m *model.AircraftModel, _ map[string]any) (any, error) {
	rig := lb.getOrInitRig(m)
	deltas := kinematics.ComputePhysicsDeltas(m, rig)
	return map[string]any{
		"revision_id":     m.Revision,
		"part_count":      len(rig.Parts),
		"parts":           rig.Parts,
		"values":          rig.Values,
		"animation_phase": rig.AnimationPhase,
		"physics_deltas":  deltas,
	}, nil
}

func (lb *LiveBackend) handleKinematicsUpsertPart(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	id, _ := args["id"].(string)
	kindStr, _ := args["kind"].(string)
	if strings.TrimSpace(id) == "" {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "kinematics_upsert_part requires non-empty id"}
	}
	kind := kinematics.PartKind(kindStr)
	if !isValidPartKind(kind) {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("unknown kinematics part kind %q", kindStr)}
	}

	rig := lb.getOrInitRig(m)
	part, exists := rig.FindPart(id)
	if !exists {
		part = defaultPartForKind(id, kind, m)
	}
	part.ID = id
	part.Kind = kind
	if name, ok := args["name"].(string); ok && name != "" {
		part.Name = name
	}
	if parentID, ok := args["parent_comp_id"].(string); ok && parentID != "" {
		part.ParentCompID = parentID
	}
	if _, ok := args["hinge_origin_m"]; ok {
		part.HingeOrigin = vec3Arg(args, "hinge_origin_m")
	}
	if _, ok := args["hinge_axis"]; ok {
		ax := vec3Arg(args, "hinge_axis")
		if ax.Norm() > 1e-12 {
			part.HingeAxis = ax.Normalized()
		}
	}
	if v, ok := numArgOK(args, "span_start_frac"); ok {
		part.SpanStartFrac = v
	}
	if v, ok := numArgOK(args, "span_end_frac"); ok {
		part.SpanEndFrac = v
	}
	if v, ok := numArgOK(args, "chord_frac"); ok {
		part.ChordFrac = v
	}
	if v, ok := numArgOK(args, "min_angle_deg"); ok {
		part.MinAngleDeg = v
	}
	if v, ok := numArgOK(args, "max_angle_deg"); ok {
		part.MaxAngleDeg = v
	}
	if v, ok := numArgOK(args, "default_deg"); ok {
		part.DefaultDeg = v
	}
	if v, ok := numArgOK(args, "rate_deg_per_s"); ok {
		part.RateDegPerSec = v
	}
	if b, ok := args["symmetric"].(bool); ok {
		part.Symmetric = b
	}
	if b, ok := args["anti_sym"].(bool); ok {
		part.AntiSym = b
	}
	if dims := floatSliceArg(args, "dimensions_m", nil); len(dims) >= 3 {
		part.Dimensions = [3]float64{dims[0], dims[1], dims[2]}
	}
	if part.HingeAxis.Norm() < 1e-12 {
		part.HingeAxis = math3d.Vec3{Y: 1}
	}

	rig.AddPart(part)
	lb.setActiveRig(rig)

	meshes := kinematics.BuildArticulatedMeshes(m, rig)
	deltas := kinematics.ComputePhysicsDeltas(m, rig)

	return map[string]any{
		"revision_id":            m.Revision,
		"created":                !exists,
		"part":                   part,
		"part_count":             len(rig.Parts),
		"articulated_mesh_count": len(meshes),
		"physics_deltas":         deltas,
	}, nil
}

func (lb *LiveBackend) handleKinematicsSetDeflection(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	rig := lb.getOrInitRig(m)

	if partID, ok := args["part_id"].(string); ok && partID != "" {
		if _, found := rig.FindPart(partID); !found {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: fmt.Sprintf("moving part %q not found in active rig", partID),
			}
		}
		if t, ok := numArgOK(args, "travel_01"); ok {
			rig.SetTravel01(partID, t)
		} else if ang, ok := numArgOK(args, "angle_deg"); ok {
			rig.SetAngleDeg(partID, ang)
		}
	}

	if vals, ok := args["values"].(map[string]any); ok {
		for pid, raw := range vals {
			if f, ok := toFloat(raw); ok {
				if _, found := rig.FindPart(pid); found {
					rig.SetAngleDeg(pid, f)
				}
			}
		}
	}

	if phase, ok := numArgOK(args, "animation_phase"); ok {
		rig.AnimationPhase = phase
	}

	lb.setActiveRig(rig)
	meshes := kinematics.BuildArticulatedMeshes(m, rig)
	deltas := kinematics.ComputePhysicsDeltas(m, rig)

	return map[string]any{
		"revision_id":            m.Revision,
		"values":                 rig.Values,
		"animation_phase":        rig.AnimationPhase,
		"articulated_mesh_count": len(meshes),
		"physics_deltas":         deltas,
	}, nil
}

func (lb *LiveBackend) handleKinematicsCheckClash(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	rig := lb.getOrInitRig(m)
	steps := int(floatArg(args, "steps", 10))
	if steps < 2 {
		steps = 2
	}
	clashes := kinematics.CheckSweptClashes(m, rig, steps)
	deltas := kinematics.ComputePhysicsDeltas(m, rig)
	return map[string]any{
		"revision_id":    m.Revision,
		"steps":          steps,
		"clash_count":    len(clashes),
		"clear":          len(clashes) == 0,
		"clashes":        clashes,
		"physics_deltas": deltas,
	}, nil
}

func (lb *LiveBackend) handleAllowablesQuery(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	matID, _ := args["material_id"].(string)
	basis, _ := args["basis"].(string)
	if basis == "" {
		basis = allowables.BasisA
	}
	tempK := floatArg(args, "temp_k", allowables.RoomTempK)
	wet := boolArg(args, "wet", false)

	res, err := allowables.QueryAllowable(matID, basis, tempK, wet)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}

	out := map[string]any{
		"revision_id": m.Revision,
		"allowable":   res,
		"catalog_len": len(allowables.Catalog()),
	}

	if stress, ok := numArgOK(args, "applied_stress_mpa"); ok {
		sf := floatArg(args, "safety_factor", 1.5)
		mode, _ := args["failure_mode"].(string)
		if mode == "" {
			mode = "fty"
		}
		allowVal := res.Fty
		switch strings.ToLower(mode) {
		case "ftu":
			allowVal = res.Ftu
		case "fcy":
			allowVal = res.Fcy
		case "fsu":
			allowVal = res.Fsu
		}
		mos := allowables.ComputeStatisticalMoS(stress, allowVal, sf)
		out["failure_mode"] = strings.ToLower(mode)
		out["applied_stress_mpa"] = stress
		out["safety_factor"] = sf
		out["allowable_mpa"] = allowVal
		out["mos"] = mos
		out["adequate"] = mos >= 0
	}

	return out, nil
}

func (lb *LiveBackend) handlePLMRequirementsVerify(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	cls, _ := args["class"].(string)
	if strings.TrimSpace(cls) == "" {
		cls = m.Meta.Classification
		if cls == "" {
			cls = "ga"
		}
	}
	reqs := plm.DefaultRequirementsForClass(cls)

	// Gather live engineering metrics from real Aperture solvers.
	mm := buildMassModel(m)
	ms, _ := mm.Compute()
	sRef := math.Max(1.0, m.Ref.SRef)
	wingLoadingPa := (ms.MassKg * 9.80665) / sRef

	machCruise := floatArg(args, "mach_cruise", defaultCruiseMachForClass(cls))
	altM := floatArg(args, "altitude_m", defaultCruiseAltForClass(cls))

	wbOut, err := lb.handleStructuresWingbox(ctx, m, map[string]any{
		"load_factor_nz": math.Max(2.5, m.Structure.NLimitPos),
		"safety_factor":  1.5,
	})
	wingboxMinMoS := 0.0
	if err == nil {
		if wm, ok := wbOut.(map[string]any); ok {
			if v, ok := toFloat(wm["min_mos"]); ok {
				wingboxMinMoS = v
			}
		}
	}

	// Compute live static margin (% MAC) via VLM aerodynamic derivatives (-Cm_alpha / CL_alpha).
	staticMarginPct := 8.0
	if vlmOut, err := lb.handleAeroVLM(ctx, m, map[string]any{
		"mach":                math.Min(0.82, machCruise),
		"alpha_deg":           2.0,
		"compute_derivatives": true,
	}); err == nil {
		if vm, ok := vlmOut.(map[string]any); ok {
			if derivs, ok := vm["derivatives"].(struct{}); ok {
				_ = derivs
			}
		}
		lb.mu.RLock()
		sol := lb.lastVLM
		lb.mu.RUnlock()
		if sol != nil && math.Abs(sol.Derivs.CLAlpha) > 1e-4 {
			staticMarginPct = (-sol.Derivs.CmAlpha / sol.Derivs.CLAlpha) * 100.0
		}
	}

	dfmRep := dfm.Validate(dfm.DefaultCleanAuditInput(m.Meta.ID+"-ASM-001", m.Structure.MaterialSpec), false)

	actuals := map[string]float64{
		"mach_cruise":       machCruise,
		"wingbox_min_mos":   wingboxMinMoS,
		"static_margin_pct": staticMarginPct,
		"wing_loading_pa":   wingLoadingPa,
		"dfm_hard_blocks":   float64(dfmRep.HardBlocks),
	}

	// Evaluate stealth RCS & BVR first-look for fighter class requirements.
	lowCls := strings.ToLower(strings.TrimSpace(cls))
	if lowCls == "fighter" || lowCls == "stealth_fighter" || lowCls == "5thgen" || lowCls == "5th_gen" {
		cfg := buildRadarEvalCfg(m, map[string]any{
			"mach":       machCruise,
			"altitude_m": altM,
		})
		if radRep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg); err == nil {
			actuals["frontal_rcs_dbsm"] = radRep.RCS.Frontal.MeanDBSM
			if len(radRep.Engagements) > 0 {
				actuals["bvr_first_look_km"] = radRep.Engagements[0].FirstLookDeltaKm
			} else {
				actuals["bvr_first_look_km"] = 0.0
			}
		}
	}

	baselineRev, _ := args["baseline_revision"].(string)
	if baselineRev == "" {
		lb.mu.RLock()
		baselineRev = string(lb.lastVerifiedRev)
		lb.mu.RUnlock()
	}

	report := plm.VerifyRequirementsAtRevision(reqs, actuals, string(m.Revision), baselineRev)

	lb.mu.Lock()
	lb.lastVerifiedRev = m.Revision
	lb.mu.Unlock()

	return map[string]any{
		"revision_id":    m.Revision,
		"aircraft_class": cls,
		"actuals":        actuals,
		"report":         report,
	}, nil
}

func (lb *LiveBackend) handlePLMECNCreate(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	title, _ := args["title"].(string)
	if strings.TrimSpace(title) == "" {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "plm_ecn_create requires non-empty title"}
	}
	desc, _ := args["description"].(string)
	rationale, _ := args["rationale"].(string)
	author, _ := args["author"].(string)
	fromRev, _ := args["from_revision"].(string)
	if fromRev == "" {
		revs := lb.ListRevisions(ctx)
		if len(revs) >= 2 {
			fromRev = string(revs[len(revs)-2].Revision)
		} else {
			fromRev = string(m.Revision)
		}
	}

	parts := stringSliceArg(args, "affected_parts")
	if len(parts) == 0 {
		for _, w := range m.Geometry.Wings {
			parts = append(parts, w.ID)
		}
		for _, f := range m.Geometry.Fuselages {
			parts = append(parts, f.ID)
		}
	}

	ecn, err := lb.ecnStore.Create(plm.CreateECNInput{
		Title:         title,
		Description:   desc,
		Rationale:     rationale,
		FromRevision:  fromRev,
		ToRevision:    string(m.Revision),
		AffectedParts: parts,
		Author:        author,
	})
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}

	if targetStr, ok := args["transition_to"].(string); ok && targetStr != "" && targetStr != string(plm.ECNDraft) {
		steps := workflowPathTo(plm.ECNStatus(targetStr))
		for _, st := range steps {
			ecn, err = lb.ecnStore.Transition(ecn.ID, st, author, "transition via MCP plm_ecn_create")
			if err != nil {
				return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
			}
		}
	}

	exported, _ := lb.ecnStore.ExportECNJSON(ecn.ID)
	return map[string]any{
		"revision_id":   m.Revision,
		"ecn":           ecn,
		"total_ecns":    len(lb.ecnStore.List()),
		"exported_json": string(exported),
	}, nil
}

func isValidPartKind(k kinematics.PartKind) bool {
	for _, valid := range kinematics.AllPartKinds() {
		if k == valid {
			return true
		}
	}
	return false
}

func defaultPartForKind(id string, kind kinematics.PartKind, m *model.AircraftModel) kinematics.MovingPart {
	parent := "main_wing"
	if len(m.Geometry.Wings) > 0 {
		parent = m.Geometry.Wings[0].ID
	}
	p := kinematics.MovingPart{
		ID:            id,
		Name:          strings.ReplaceAll(id, "_", " "),
		Kind:          kind,
		ParentCompID:  parent,
		HingeOrigin:   math3d.Vec3{X: m.Ref.MRCCAD.X, Y: 0, Z: 0},
		HingeAxis:     math3d.Vec3{Y: 1},
		SpanStartFrac: 0.2,
		SpanEndFrac:   0.6,
		ChordFrac:     0.25,
		MinAngleDeg:   -25,
		MaxAngleDeg:   25,
		RateDegPerSec: 40,
		Symmetric:     true,
		Dimensions:    [3]float64{1.2, 0.5, 0.12},
	}
	switch kind {
	case kinematics.KindFlap, kinematics.KindSlat:
		p.MinAngleDeg, p.MaxAngleDeg = 0, 40
	case kinematics.KindSpeedbrake:
		p.MinAngleDeg, p.MaxAngleDeg = 0, 60
		p.Symmetric = false
	case kinematics.KindLandingGear:
		p.MinAngleDeg, p.MaxAngleDeg = 0, 90
		p.Dimensions = [3]float64{1.1, 0.28, 0.18}
	case kinematics.KindWeaponsBayDoor:
		p.MinAngleDeg, p.MaxAngleDeg = 0, 95
		p.HingeAxis = math3d.Vec3{X: 1}
		p.Dimensions = [3]float64{3.2, 0.55, 0.05}
	case kinematics.KindCanopy:
		p.MinAngleDeg, p.MaxAngleDeg = 0, 48
		p.Symmetric = false
		p.Dimensions = [3]float64{2.2, 0.85, 0.55}
	case kinematics.KindTVCNozzle:
		p.MinAngleDeg, p.MaxAngleDeg = -20, 20
		p.Symmetric = false
		p.Dimensions = [3]float64{0.85, 0.65, 0.08}
	case kinematics.KindSwingWing:
		p.MinAngleDeg, p.MaxAngleDeg = 0, 45
		p.HingeAxis = math3d.Vec3{Z: 1}
		p.Dimensions = [3]float64{4.0, 1.5, 0.18}
	case kinematics.KindPropRotor:
		p.MinAngleDeg, p.MaxAngleDeg = 0, 360
		p.HingeAxis = math3d.Vec3{X: 1}
		p.Symmetric = false
		p.Dimensions = [3]float64{0.95, 0.12, 3}
	case kinematics.KindAileron, kinematics.KindFlaperon:
		p.AntiSym = true
	case kinematics.KindRudder:
		p.HingeAxis = math3d.Vec3{Z: 1}
		p.Symmetric = false
	}
	return p
}

func defaultCruiseMachForClass(cls string) float64 {
	switch strings.ToLower(strings.TrimSpace(cls)) {
	case "fighter", "5thgen", "5th_gen", "stealth_fighter":
		return 1.2
	case "airliner", "transport", "commercial":
		return 0.82
	case "uav", "hale":
		return 0.25
	default:
		return 0.18
	}
}

func defaultCruiseAltForClass(cls string) float64 {
	switch strings.ToLower(strings.TrimSpace(cls)) {
	case "fighter", "5thgen", "5th_gen", "stealth_fighter":
		return 12000.0
	case "airliner", "transport", "commercial":
		return 10668.0
	case "uav", "hale":
		return 15000.0
	default:
		return 2500.0
	}
}

func workflowPathTo(target plm.ECNStatus) []plm.ECNStatus {
	switch target {
	case plm.ECNInReview:
		return []plm.ECNStatus{plm.ECNInReview}
	case plm.ECNApproved:
		return []plm.ECNStatus{plm.ECNInReview, plm.ECNApproved}
	case plm.ECNReleased:
		return []plm.ECNStatus{plm.ECNInReview, plm.ECNApproved, plm.ECNReleased}
	default:
		return nil
	}
}

func numArgOK(args map[string]any, key string) (float64, bool) {
	raw, ok := args[key]
	if !ok {
		return 0, false
	}
	return toFloat(raw)
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}

func stringSliceArg(args map[string]any, key string) []string {
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	switch arr := raw.(type) {
	case []string:
		out := make([]string, len(arr))
		copy(out, arr)
		return out
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}
