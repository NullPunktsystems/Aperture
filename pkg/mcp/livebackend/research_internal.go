//go:build internal_research

package livebackend

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/isar"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

type selfCheckRefEntry struct {
	id     string
	loader func() (*model.AircraftModel, error)
}

func researchTemplateModel(tmpl string) *model.AircraftModel {
	switch strings.ToLower(strings.TrimSpace(tmpl)) {
	case "f16", "f16_tp1538", "ref3", "ref3_f16":
		ac, _ := refdata.Ref3F16()
		return ac
	case "5thgen", "5thgen_stealth", "ref5", "ref5_5thgen":
		ac, _ := radarbridge.Build5thGenStealthFighter()
		return ac
	case "arrow-x1", "arrow_x1", "arrow", "the_arrow", "the arrow":
		ac, _ := refdata.ArrowX1()
		return ac
	default:
		return nil
	}
}

func (lb *LiveBackend) dispatchResearchTool(ctx context.Context, toolName string, m *model.AircraftModel, args map[string]any) (any, bool, error) {
	switch toolName {
	case "stealth_rcs_sweep":
		r, err := lb.handleStealthRCSSweep(ctx, m, args)
		return r, true, err
	case "stealth_planform_audit":
		r, err := lb.handleStealthPlanformAudit(ctx, m, args)
		return r, true, err
	case "stealth_ir_signature":
		r, err := lb.handleStealthIRSignature(ctx, m, args)
		return r, true, err
	case "radar_aesa_configure":
		r, err := lb.handleRadarAESAConfigure(ctx, m, args)
		return r, true, err
	case "radar_detection_envelope":
		r, err := lb.handleRadarDetectionEnvelope(ctx, m, args)
		return r, true, err
	case "radar_bvr_engagement":
		r, err := lb.handleRadarBVREngagement(ctx, m, args)
		return r, true, err
	default:
		return nil, false, nil
	}
}

func (lb *LiveBackend) handleCompISARImage(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	nFreq := intArg(args, "n_freq", 32)
	nAspect := intArg(args, "n_aspect", 32)
	topK := intArg(args, "top_k", 5)
	if nFreq < 1 || nFreq > 256 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("comp_isar_image: n_freq=%d out of bounds [1, 256]", nFreq)}
	}
	if nAspect < 1 || nAspect > 256 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("comp_isar_image: n_aspect=%d out of bounds [1, 256]", nAspect)}
	}
	if topK < 1 || topK > 64 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("comp_isar_image: top_k=%d out of bounds [1, 64]", topK)}
	}

	var meshes []*mesh.PanelMesh
	compNames := make(map[uint32]string)
	var nextID uint32 = 1
	for _, w := range m.Geometry.Wings {
		cid := nextID
		nextID++
		compNames[cid] = w.ID
		if ew, err := component.EvaluateWing(w, 17); err == nil {
			meshes = append(meshes, mesh.BuildFullWingMeshes(ew, cid, cid)...)
		}
	}
	for _, f := range m.Geometry.Fuselages {
		cid := nextID
		nextID++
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

func researchSelfCheckRefs() []selfCheckRefEntry {
	return []selfCheckRefEntry{
		{"f16", refdata.Ref3F16},
		{"5thgen", radarbridge.Build5thGenStealthFighter},
	}
}

func evalResearchDebugTraceRadar(ctx context.Context, m *model.AircraftModel, metrics map[string]any) (bool, error) {
	cfg := buildRadarEvalCfg(m, map[string]any{"band": "X", "sweep_step_deg": 45.0})
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return false, err
	}
	metrics["panel_count"] = rep.PanelCount
	metrics["frontal_rcs_dbsm"] = rep.RCS.Frontal.MeanDBSM
	metrics["ir_mwir_w_sr"] = rep.IRMWIR.NoseOn.TotalIntWsr
	return true, nil
}

func evalResearchSelfCheckRadar(ctx context.Context, ac *model.AircraftModel) bool {
	cfg := buildRadarEvalCfg(ac, map[string]any{"band": "X", "sweep_step_deg": 60.0})
	rep, rErr := radarbridge.EvaluateFighterRadarStealth(ctx, ac, cfg)
	return rErr == nil && rep.PanelCount > 0 && !math.IsNaN(rep.RCS.Frontal.MeanDBSM)
}

func evalResearchPLMRadar(ctx context.Context, m *model.AircraftModel, cls string, machCruise, altM float64, actuals map[string]float64) {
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
}
