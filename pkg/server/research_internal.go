//go:build internal_research

package server

import (
	"context"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

var builtinRefTemplates = []struct {
	ID       string
	Template string
	Name     string
}{
	{ID: "c172", Template: "c172", Name: "Cessna 172S Skyhawk"},
	{ID: "b747", Template: "b747", Name: "Boeing 747-100"},
	{ID: "f16", Template: "f16", Name: "F-16 Fighting Falcon (NASA TP-1538)"},
	{ID: "hale", Template: "hale", Name: "HALE UAV"},
	{ID: "5thgen", Template: "5thgen", Name: "5th-Gen Low-Observable Stealth Fighter"},
}

func buildResearchTemplateModel(template string) (*model.AircraftModel, bool, error) {
	switch strings.ToLower(strings.TrimSpace(template)) {
	case "f16", "f16_tp1538":
		ac, err := refdata.Ref3F16()
		return ac, true, err
	case "5thgen", "5thgen_stealth":
		ac, err := radarbridge.Build5thGenStealthFighter()
		return ac, true, err
	default:
		return nil, false, nil
	}
}

func supportedTemplatesHelp() string {
	return "c172, b747, f16, hale, 5thgen"
}

func runComputeRadar(ctx context.Context, m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	isStealth := paramBool(params, "apply_ram", m.Meta.ID == "aperture-5thgen-stealth" || m.Meta.Classification == "stealth_fighter")
	var cfg radarbridge.FighterEvalConfig
	if isStealth {
		cfg = radarbridge.DefaultStealthEvalConfig()
	} else {
		cfg = radarbridge.Default4thGenEvalConfig()
	}
	if b := paramString(params, "band", ""); b != "" {
		cfg.FreqHz = radarBandFreqHz(b)
	}
	if f := paramFloat(params, "freq_hz", 0); f > 0 {
		cfg.FreqHz = f
	}
	if alt := paramFloat(params, "altitude_m", 0); alt > 0 {
		cfg.AltM = alt
	}
	if mach := paramFloat(params, "mach", 0); mach > 0 {
		cfg.Mach = mach
	}
	if step := paramFloat(params, "sweep_step_deg", 0); !math.IsNaN(step) && !math.IsInf(step, 0) && step > 0 {
		if step < 0.5 {
			step = 0.5
		}
		cfg.SweepStepDeg = step
	}
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":    m.Revision,
		"aircraft_name":  rep.AircraftName,
		"freq_hz":        cfg.FreqHz,
		"panel_count":    rep.PanelCount,
		"rcs":            rep.RCS,
		"stealth_audit":  rep.StealthAudit,
		"exhaust_temp_k": rep.ExhaustTempK,
		"ir_mwir":        rep.IRMWIR,
		"ir_lwir":        rep.IRLWIR,
	}, nil
}

func radarBandFreqHz(band string) float64 {
	switch strings.ToUpper(band) {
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
	case "KU":
		return 15.0e9
	case "KA":
		return 35.0e9
	default:
		return 10.0e9
	}
}
