//go:build internal_research

package livebackend

import (
	"context"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/aesa"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
)

func bandToFreqHz(band string) float64 {
	switch band {
	case "VHF":
		return 150e6
	case "UHF":
		return 450e6
	case "L":
		return 1.3e9
	case "S":
		return 3.0e9
	case "C":
		return 5.5e9
	case "Ku":
		return 15.0e9
	case "Ka":
		return 35.0e9
	default: // X-band
		return 10.0e9
	}
}

func buildRadarEvalCfg(m *model.AircraftModel, args map[string]any) radarbridge.FighterEvalConfig {
	isStealth := boolArg(args, "apply_ram", m.Meta.ID == "aperture-5thgen-stealth" || m.Meta.Classification == "stealth_fighter")
	var cfg radarbridge.FighterEvalConfig
	if isStealth {
		cfg = radarbridge.DefaultStealthEvalConfig()
	} else {
		cfg = radarbridge.Default4thGenEvalConfig()
	}
	if b, ok := args["band"].(string); ok && b != "" {
		cfg.FreqHz = bandToFreqHz(b)
	}
	if f := floatArg(args, "freq_hz", 0); f > 0 {
		cfg.FreqHz = f
	}
	if alt := floatArg(args, "altitude_m", 0); alt > 0 {
		cfg.AltM = alt
	}
	if mach := floatArg(args, "mach", 0); mach > 0 {
		cfg.Mach = mach
	}
	if pla := floatArg(args, "pla", 0); pla > 0 {
		cfg.PLA = pla
	}
	if step := floatArg(args, "sweep_step_deg", 0); step > 0 {
		cfg.SweepStepDeg = step
	}
	return cfg
}

func (lb *LiveBackend) handleStealthRCSSweep(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	cfg := buildRadarEvalCfg(m, args)
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":   m.Revision,
		"aircraft_name": rep.AircraftName,
		"freq_hz":       cfg.FreqHz,
		"panel_count":   rep.PanelCount,
		"rcs":           rep.RCS,
	}, nil
}

func (lb *LiveBackend) handleStealthPlanformAudit(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	cfg := buildRadarEvalCfg(m, args)
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":   m.Revision,
		"aircraft_name": rep.AircraftName,
		"stealth_audit": rep.StealthAudit,
	}, nil
}

func (lb *LiveBackend) handleStealthIRSignature(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	cfg := buildRadarEvalCfg(m, args)
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":    m.Revision,
		"aircraft_name":  rep.AircraftName,
		"mach":           cfg.Mach,
		"altitude_m":     cfg.AltM,
		"pla":            cfg.PLA,
		"exhaust_temp_k": rep.ExhaustTempK,
		"ir_mwir":        rep.IRMWIR,
		"ir_lwir":        rep.IRLWIR,
	}, nil
}

func (lb *LiveBackend) handleRadarAESAConfigure(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	bulkFrac := floatArg(args, "bulkhead_frac", 0.16)
	wallClr := floatArg(args, "wall_clearance_m", 0.04)
	fit := aesa.FitNoseAperture(m, bulkFrac, wallClr)
	gen, _ := args["generation"].(string)
	var rad aesa.RadarSpec
	if gen == "4th_gen_msa" {
		rad = aesa.Default4thGenMSA(fit)
	} else {
		rad = aesa.Default5thGenAESA(fit)
	}
	if f := floatArg(args, "freq_hz", 0); f > 0 {
		rad.FreqHz = f
	}
	return map[string]any{
		"revision_id":   m.Revision,
		"radome_fit":    fit,
		"radar":         rad,
		"radar_metrics": rad.Derive(),
	}, nil
}

func (lb *LiveBackend) handleRadarDetectionEnvelope(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	fit := aesa.FitNoseAperture(m, 0.16, 0.04)
	gen, _ := args["generation"].(string)
	var rad aesa.RadarSpec
	if gen == "4th_gen_msa" {
		rad = aesa.Default4thGenMSA(fit)
	} else {
		rad = aesa.Default5thGenAESA(fit)
	}
	targetDBSM := floatArg(args, "target_rcs_dbsm", 0.0)
	altM := floatArg(args, "altitude_m", 10000.0)
	res := rad.DetectionRange(aesa.RangeCondition{
		TargetRCSM2: rcs.DBSMToM2(targetDBSM),
		AltM:        altM,
	})
	return map[string]any{
		"revision_id":         m.Revision,
		"target_rcs_dbsm":     targetDBSM,
		"altitude_m":          altM,
		"detection":           res,
		"rwr_intercept_range": rad.RWRInterceptRangeM(-65.0, 0.0),
	}, nil
}

func (lb *LiveBackend) handleRadarBVREngagement(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	cfg := buildRadarEvalCfg(m, args)
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":   m.Revision,
		"aircraft_name": rep.AircraftName,
		"freq_hz":       cfg.FreqHz,
		"rcs":           rep.RCS,
		"stealth_audit": rep.StealthAudit,
		"radar_metrics": rep.RadarMetrics,
		"ir_mwir":       rep.IRMWIR,
		"iwb_report":    rep.IWBReport,
		"engagements":   rep.Engagements,
	}, nil
}
