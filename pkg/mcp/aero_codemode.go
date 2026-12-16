package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode"
	codemodeaero "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/aero"
	"github.com/NullPunktsystems/Gongjang-core/pkg/neural"
)

// AeroPolicyID is the canonical Aero 0.2 tool-routing policy ID for Aperture.
const AeroPolicyID = "aperture:tool_policy"

// AeroPolicyExtraToolCount is the number of canonical policy-action tools
// added to CodeModeRegistry beyond the base MCP catalog.
const AeroPolicyExtraToolCount = 6

// AeroPolicyExecutableTools lists the 8 executable canonical tools in
// aperture:tool_policy (excluding the terminal abstain action).
var AeroPolicyExecutableTools = []string{
	"aircraft.inspect",
	"aero.vlm_run",
	"wing.adjust_planform",
	"tail.adjust_stability",
	"stealth.tune_edges",
	"propulsion.size_engine",
	"structures.resize_spar",
	"bay.repack_cg",
}

// NewAeroAgent builds a JS-free closed-loop Aero 0.2 Agent bound to this
// server's CodeModeRegistry and live AeroStateObserver for aperture:tool_policy.
func (s *Server) NewAeroAgent(aeroModel *neural.AeroModel, guard codemodeaero.GuardConfig) (*codemodeaero.Agent, error) {
	if s == nil || s.core == nil {
		return nil, errors.New("mcp: nil server")
	}
	if aeroModel == nil {
		return nil, errors.New("mcp: nil aero model")
	}
	reg, err := s.CodeModeRegistry()
	if err != nil {
		return nil, fmt.Errorf("mcp: build codemode registry: %w", err)
	}
	return codemodeaero.NewAgent(reg, aeroModel, AeroPolicyID, s.AeroStateObserver(), guard)
}

// RegisterAeroTools registers read-only aero.status, aero.predict, aero.grad,
// and aero.decide reverse-bridge tools into reg.
func (s *Server) RegisterAeroTools(reg *codemode.Registry, aeroModel *neural.AeroModel) error {
	if s == nil || s.core == nil {
		return errors.New("mcp: nil server")
	}
	if reg == nil {
		return errors.New("mcp: nil codemode registry")
	}
	if aeroModel == nil {
		return errors.New("mcp: nil aero model")
	}
	return codemodeaero.RegisterAeroTools(reg, aeroModel)
}

// AeroStateObserver returns a read-only codemodeaero.Observer that extracts the
// 12-float aperture:tool_policy state vector from live backend state:
//
//	[cl_cruise, cd_total, ld_ratio, static_margin_pct, frontal_rcs_dbsm,
//	 edge_scatter_score, tsfc_dry, thrust_to_weight, spar_margin_sf,
//	 flutter_margin_pct, cg_offset_m, bay_temp_margin_c]
func (s *Server) AeroStateObserver() codemodeaero.Observer {
	return func(ctx context.Context, reg *codemode.Registry, opts codemode.CallOptions) ([]float64, error) {
		if s == nil || s.backend == nil {
			return nil, errors.New("mcp: nil server or backend")
		}
		roOpts := opts
		roOpts.ReadOnly = true

		var inspectMap map[string]any
		if reg != nil {
			if out, err := reg.Call(ctx, roOpts, "aircraft.inspect", json.RawMessage(`{"detail":"summary"}`)); err == nil {
				inspectMap = toStringMap(out)
			} else if errors.Is(err, codemode.ErrGateDenied) {
				return nil, err
			}
		}

		m, _, err := s.backend.CurrentModel(ctx)
		if err != nil {
			return nil, fmt.Errorf("mcp: observe current model: %w", err)
		}
		return extractApertureAeroState(m, inspectMap), nil
	}
}

func extractApertureAeroState(m *model.AircraftModel, inspectMap map[string]any) []float64 {
	// Baseline physical defaults for a nominal aircraft state.
	clCruise := 0.45
	cdTotal := 0.032
	ldRatio := clCruise / cdTotal
	staticMarginPct := 8.0
	frontalRCS := -10.0
	edgeScatter := 0.35
	tsfcDry := 0.78
	twRatio := 0.85
	sparMarginSF := 1.5
	flutterMarginPct := 22.0
	cgOffsetM := 0.0
	bayTempMarginC := 18.0

	if m != nil {
		aspectRatio := 6.5
		if m.Ref.SRef > 1e-6 && m.Ref.BRef > 1e-6 {
			aspectRatio = (m.Ref.BRef * m.Ref.BRef) / m.Ref.SRef
		}
		if w := primaryMainWing(m); w != nil && len(w.Sections) >= 2 {
			sweepDeg := math.Abs(w.Sections[0].SweepRad) * 180.0 / math.Pi
			frontalRCS = -6.0 - 0.35*sweepDeg
			edgeScatter = clamp01(0.75 - sweepDeg/65.0)
			if th := w.EffectiveSkinThicknessMM(); th > 0 {
				sparMarginSF = math.Max(0.5, m.Structure.SafetyFactor*(th/4.0))
			}
		}
		if m.Structure.SafetyFactor > 0 && sparMarginSF == 1.5 {
			sparMarginSF = m.Structure.SafetyFactor
		}

		cdTotal = 0.018 + (clCruise*clCruise)/(math.Pi*math.Max(aspectRatio, 1.5)*0.82)
		ldRatio = clCruise / math.Max(cdTotal, 1e-4)

		if len(m.Propulsion) > 0 {
			p := m.Propulsion[0]
			bpr := math.Max(p.BypassRatio, 0.1)
			opr := math.Max(p.OPR, 4.0)
			tsfcDry = math.Max(0.35, 1.05-0.12*math.Log1p(bpr)-0.008*(opr-10.0))
			totalMass := totalModelMassKg(m)
			totalThrust := p.MaxThrustN * float64(maxInt(p.Count, 1))
			if totalMass > 1.0 && totalThrust > 0 {
				twRatio = totalThrust / (totalMass * 9.80665)
			}
		}

		cgX := computeModelCGX(m)
		if allFinite(cgX, m.Ref.MRCCAD.X) {
			cgOffsetM = cgX - m.Ref.MRCCAD.X
		}
		if m.Ref.CRef > 1e-3 {
			staticMarginPct = 10.0 - (cgOffsetM/m.Ref.CRef)*100.0
		}
		flutterMarginPct = 15.0 + 6.0*(sparMarginSF-1.0)
	}

	// Overlay live telemetry from aircraft.inspect when available.
	if inspectMap != nil {
		if pulse := toStringMap(inspectMap["physics_pulse"]); pulse != nil {
			if sm, ok := asFiniteFloat(pulse["static_margin_pct"]); ok {
				staticMarginPct = sm
			}
			if tw, ok := asFiniteFloat(pulse["tw_ratio"]); ok && tw > 0 {
				twRatio = tw
			}
			if cg, ok := asFiniteFloat(pulse["cg_x_m"]); ok && m != nil {
				cgOffsetM = cg - m.Ref.MRCCAD.X
			}
		}
		if bal := toStringMap(inspectMap["balance_and_performance"]); bal != nil {
			if sm, ok := asFiniteFloat(bal["static_margin_pct"]); ok {
				staticMarginPct = sm
			}
			if tw, ok := asFiniteFloat(bal["tw_dry"]); ok && tw > 0 {
				twRatio = tw
			}
			if tm, ok := asFiniteFloat(bal["thermal_margin_kw"]); ok {
				bayTempMarginC = 10.0 + tm*2.0
			}
		}
	}

	return []float64{
		finiteOr(clCruise, 0.45),
		finiteOr(cdTotal, 0.032),
		finiteOr(ldRatio, 14.0),
		finiteOr(staticMarginPct, 8.0),
		finiteOr(frontalRCS, -10.0),
		finiteOr(edgeScatter, 0.35),
		finiteOr(tsfcDry, 0.78),
		finiteOr(twRatio, 0.85),
		finiteOr(sparMarginSF, 1.5),
		finiteOr(flutterMarginPct, 22.0),
		finiteOr(cgOffsetM, 0.0),
		finiteOr(bayTempMarginC, 18.0),
	}
}

func (s *Server) registerAeroPolicyTools(reg *codemode.Registry) error {
	specs := []codemode.ToolDef{
		{
			Name:        "wing.adjust_planform",
			Description: "Adjust main wing aspect ratio, leading-edge sweep, and taper ratio deltas.",
			Category:    "wing",
			ReadOnly:    false,
			GateFeature: "wing.adjust_planform",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"aspect_ratio_delta": map[string]any{"type": "number", "minimum": -2.0, "maximum": 2.5},
					"sweep_delta_deg":    map[string]any{"type": "number", "minimum": -10.0, "maximum": 12.0},
					"taper_delta":        map[string]any{"type": "number", "minimum": -0.15, "maximum": 0.15},
				},
				"required": []any{"aspect_ratio_delta", "sweep_delta_deg", "taper_delta"},
			},
			Handler: s.handleWingAdjustPlanform,
		},
		{
			Name:        "tail.adjust_stability",
			Description: "Adjust longitudinal CG shift and tail volume ratio delta for static stability trim.",
			Category:    "tail",
			ReadOnly:    false,
			GateFeature: "tail.adjust_stability",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cg_shift_m":        map[string]any{"type": "number", "minimum": -0.6, "maximum": 0.6},
					"tail_volume_delta": map[string]any{"type": "number", "minimum": -0.25, "maximum": 0.30},
				},
				"required": []any{"cg_shift_m", "tail_volume_delta"},
			},
			Handler: s.handleTailAdjustStability,
		},
		{
			Name:        "stealth.tune_edges",
			Description: "Tune leading-edge sweep alignment and sawtooth edge angles for RCS reduction.",
			Category:    "stealth",
			ReadOnly:    false,
			GateFeature: "stealth.tune_edges",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"le_sweep_delta_deg":     map[string]any{"type": "number", "minimum": -8.0, "maximum": 12.0},
					"sawtooth_alignment_deg": map[string]any{"type": "number", "minimum": -15.0, "maximum": 15.0},
				},
				"required": []any{"le_sweep_delta_deg", "sawtooth_alignment_deg"},
			},
			Handler: s.handleStealthTuneEdges,
		},
		{
			Name:        "propulsion.size_engine",
			Description: "Adjust engine bypass ratio, overall pressure ratio, and throttle trim.",
			Category:    "propulsion",
			ReadOnly:    false,
			GateFeature: "propulsion.size_engine",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"bypass_ratio_delta": map[string]any{"type": "number", "minimum": -1.5, "maximum": 2.0},
					"opr_delta":          map[string]any{"type": "number", "minimum": -6.0, "maximum": 10.0},
					"throttle_trim":      map[string]any{"type": "number", "minimum": 0.6, "maximum": 1.0},
				},
				"required": []any{"bypass_ratio_delta", "opr_delta", "throttle_trim"},
			},
			Handler: s.handlePropulsionSizeEngine,
		},
		{
			Name:        "structures.resize_spar",
			Description: "Resize wing spar cap gauge and rib pitch spacing to adjust structural margins.",
			Category:    "structures",
			ReadOnly:    false,
			GateFeature: "structures.resize_spar",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"spar_cap_delta_mm": map[string]any{"type": "number", "minimum": -4.0, "maximum": 8.0},
					"rib_pitch_delta_mm": map[string]any{"type": "number", "minimum": -80.0, "maximum": 80.0},
				},
				"required": []any{"spar_cap_delta_mm", "rib_pitch_delta_mm"},
			},
			Handler: s.handleStructuresResizeSpar,
		},
		{
			Name:        "bay.repack_cg",
			Description: "Repack avionics bay longitudinal CG offset and cooling airflow margin.",
			Category:    "bay",
			ReadOnly:    false,
			GateFeature: "bay.repack_cg",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"avionics_shift_m":       map[string]any{"type": "number", "minimum": -0.5, "maximum": 0.5},
					"cooling_flow_delta_pct": map[string]any{"type": "number", "minimum": -10.0, "maximum": 40.0},
				},
				"required": []any{"avionics_shift_m", "cooling_flow_delta_pct"},
			},
			Handler: s.handleBayRepackCG,
		},
	}

	for _, tool := range specs {
		if _, exists := reg.Get(tool.Name); exists {
			continue
		}
		if err := reg.Register(tool); err != nil {
			return fmt.Errorf("mcp: register aero policy tool %s: %w", tool.Name, err)
		}
	}
	return nil
}

func (s *Server) handleWingAdjustPlanform(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		AspectRatioDelta float64 `json:"aspect_ratio_delta"`
		SweepDeltaDeg    float64 `json:"sweep_delta_deg"`
		TaperDelta       float64 `json:"taper_delta"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("wing.adjust_planform: decode args: %w", err)
	}
	if !allFinite(in.AspectRatioDelta, in.SweepDeltaDeg, in.TaperDelta) {
		return nil, errors.New("wing.adjust_planform: non-finite argument")
	}

	cmd := &model.FuncCommand{
		CmdID: "aero:wing.adjust_planform",
		Desc:  "Aero policy wing planform adjustment",
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			w := ensureMainWing(m)
			last := len(w.Sections) - 1
			sweepDeltaRad := in.SweepDeltaDeg * math.Pi / 180.0
			for i := range w.Sections {
				w.Sections[i].SweepRad = clampFloat(w.Sections[i].SweepRad+sweepDeltaRad, -0.78, 1.15)
			}
			spanScale := clampFloat(1.0+in.AspectRatioDelta*0.08, 0.65, 1.45)
			w.Sections[last].SpanY = math.Max(1.0, w.Sections[last].SpanY*spanScale)
			rootChord := math.Max(0.25, w.Sections[0].Chord)
			newTaper := clampFloat(w.Sections[last].Chord/rootChord+in.TaperDelta, 0.15, 1.0)
			w.Sections[last].Chord = rootChord * newTaper
			recomputeBasicRef(m, w)
			return nil
		},
	}
	next, diff, err := s.backend.CommitCommand(ctx, cmd, cmd.Desc)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":             "ok",
		"revision_id":        string(next.Revision),
		"changed_paths":      diff.ChangedPaths,
		"aspect_ratio_delta": in.AspectRatioDelta,
		"sweep_delta_deg":    in.SweepDeltaDeg,
		"taper_delta":        in.TaperDelta,
		"b_ref_m":            next.Ref.BRef,
		"s_ref_m2":           next.Ref.SRef,
	}, nil
}

func (s *Server) handleTailAdjustStability(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		CGShiftM        float64 `json:"cg_shift_m"`
		TailVolumeDelta float64 `json:"tail_volume_delta"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("tail.adjust_stability: decode args: %w", err)
	}
	if !allFinite(in.CGShiftM, in.TailVolumeDelta) {
		return nil, errors.New("tail.adjust_stability: non-finite argument")
	}

	cmd := &model.FuncCommand{
		CmdID: "aero:tail.adjust_stability",
		Desc:  "Aero policy tail stability adjustment",
		Paths: []string{"geometry.wings", "mass_items", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Ref.MRCCAD.X += in.CGShiftM
			for i := range m.MassItems {
				m.MassItems[i].CGCAD.X += in.CGShiftM
			}
			scale := clampFloat(1.0+in.TailVolumeDelta, 0.70, 1.40)
			for i := range m.Geometry.Wings {
				role := strings.ToLower(m.Geometry.Wings[i].Role)
				if role == "hstab" || role == "vtail" || role == "vstab" {
					for j := range m.Geometry.Wings[i].Sections {
						m.Geometry.Wings[i].Sections[j].Chord = math.Max(0.15, m.Geometry.Wings[i].Sections[j].Chord*scale)
					}
				}
			}
			return nil
		},
	}
	next, diff, err := s.backend.CommitCommand(ctx, cmd, cmd.Desc)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":            "ok",
		"revision_id":       string(next.Revision),
		"changed_paths":     diff.ChangedPaths,
		"cg_shift_m":        in.CGShiftM,
		"tail_volume_delta": in.TailVolumeDelta,
		"mrc_x_m":           next.Ref.MRCCAD.X,
	}, nil
}

func (s *Server) handleStealthTuneEdges(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		LESweepDeltaDeg      float64 `json:"le_sweep_delta_deg"`
		SawtoothAlignmentDeg float64 `json:"sawtooth_alignment_deg"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("stealth.tune_edges: decode args: %w", err)
	}
	if !allFinite(in.LESweepDeltaDeg, in.SawtoothAlignmentDeg) {
		return nil, errors.New("stealth.tune_edges: non-finite argument")
	}

	cmd := &model.FuncCommand{
		CmdID: "aero:stealth.tune_edges",
		Desc:  "Aero policy stealth edge alignment tuning",
		Paths: []string{"geometry.wings", "meta.tags"},
		DoFn: func(m *model.AircraftModel) error {
			_ = ensureMainWing(m)
			deltaRad := in.LESweepDeltaDeg * math.Pi / 180.0
			for i := range m.Geometry.Wings {
				for j := range m.Geometry.Wings[i].Sections {
					m.Geometry.Wings[i].Sections[j].SweepRad = clampFloat(m.Geometry.Wings[i].Sections[j].SweepRad+deltaRad, -0.78, 1.15)
				}
			}
			upsertMetaTag(&m.Meta.Tags, "sawtooth_alignment_deg:", fmt.Sprintf("%.2f", in.SawtoothAlignmentDeg))
			return nil
		},
	}
	next, diff, err := s.backend.CommitCommand(ctx, cmd, cmd.Desc)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":                 "ok",
		"revision_id":            string(next.Revision),
		"changed_paths":          diff.ChangedPaths,
		"le_sweep_delta_deg":     in.LESweepDeltaDeg,
		"sawtooth_alignment_deg": in.SawtoothAlignmentDeg,
	}, nil
}

func (s *Server) handlePropulsionSizeEngine(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		BypassRatioDelta float64 `json:"bypass_ratio_delta"`
		OPRDelta         float64 `json:"opr_delta"`
		ThrottleTrim     float64 `json:"throttle_trim"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("propulsion.size_engine: decode args: %w", err)
	}
	if !allFinite(in.BypassRatioDelta, in.OPRDelta, in.ThrottleTrim) {
		return nil, errors.New("propulsion.size_engine: non-finite argument")
	}

	cmd := &model.FuncCommand{
		CmdID: "aero:propulsion.size_engine",
		Desc:  "Aero policy propulsion cycle sizing",
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			if len(m.Propulsion) == 0 {
				m.Propulsion = append(m.Propulsion, model.PropulsionSpec{
					ID:          "eng_main",
					Name:        "Primary Turbofan",
					Type:        "turbofan",
					Count:       1,
					MaxThrustN:  85000,
					BypassRatio: 0.8,
					OPR:         24.0,
				})
			}
			p := &m.Propulsion[0]
			p.BypassRatio = clampFloat(p.BypassRatio+in.BypassRatioDelta, 0.1, 14.0)
			p.OPR = clampFloat(p.OPR+in.OPRDelta, 4.0, 55.0)
			if p.MaxThrustN <= 0 {
				p.MaxThrustN = 85000
			}
			p.MaxThrustN = math.Max(1000, p.MaxThrustN*clampFloat(in.ThrottleTrim, 0.6, 1.0))
			return nil
		},
	}
	next, diff, err := s.backend.CommitCommand(ctx, cmd, cmd.Desc)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":             "ok",
		"revision_id":        string(next.Revision),
		"changed_paths":      diff.ChangedPaths,
		"bypass_ratio":       next.Propulsion[0].BypassRatio,
		"opr":                next.Propulsion[0].OPR,
		"max_thrust_n":       next.Propulsion[0].MaxThrustN,
		"throttle_trim_used": in.ThrottleTrim,
	}, nil
}

func (s *Server) handleStructuresResizeSpar(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		SparCapDeltaMM  float64 `json:"spar_cap_delta_mm"`
		RibPitchDeltaMM float64 `json:"rib_pitch_delta_mm"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("structures.resize_spar: decode args: %w", err)
	}
	if !allFinite(in.SparCapDeltaMM, in.RibPitchDeltaMM) {
		return nil, errors.New("structures.resize_spar: non-finite argument")
	}

	cmd := &model.FuncCommand{
		CmdID: "aero:structures.resize_spar",
		Desc:  "Aero policy wingbox spar and rib resizing",
		Paths: []string{"geometry.wings", "structure"},
		DoFn: func(m *model.AircraftModel) error {
			w := ensureMainWing(m)
			baseSkin := w.EffectiveSkinThicknessMM()
			if baseSkin <= 0 {
				baseSkin = 4.0
			}
			w.SetSkinThicknessMM(clampFloat(baseSkin+in.SparCapDeltaMM, 1.0, 30.0))
			sf := m.Structure.SafetyFactor
			if sf <= 0 {
				sf = 1.5
			}
			m.Structure.SafetyFactor = clampFloat(sf+0.03*in.SparCapDeltaMM-0.001*in.RibPitchDeltaMM, 1.0, 3.0)
			upsertMetaTag(&m.Meta.Tags, "rib_pitch_delta_mm:", fmt.Sprintf("%.1f", in.RibPitchDeltaMM))
			return nil
		},
	}
	next, diff, err := s.backend.CommitCommand(ctx, cmd, cmd.Desc)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":             "ok",
		"revision_id":        string(next.Revision),
		"changed_paths":      diff.ChangedPaths,
		"spar_cap_delta_mm":  in.SparCapDeltaMM,
		"rib_pitch_delta_mm": in.RibPitchDeltaMM,
		"safety_factor":      next.Structure.SafetyFactor,
	}, nil
}

func (s *Server) handleBayRepackCG(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		AvionicsShiftM      float64 `json:"avionics_shift_m"`
		CoolingFlowDeltaPct float64 `json:"cooling_flow_delta_pct"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("bay.repack_cg: decode args: %w", err)
	}
	if !allFinite(in.AvionicsShiftM, in.CoolingFlowDeltaPct) {
		return nil, errors.New("bay.repack_cg: non-finite argument")
	}

	cmd := &model.FuncCommand{
		CmdID: "aero:bay.repack_cg",
		Desc:  "Aero policy avionics bay CG and cooling repack",
		Paths: []string{"mass_items", "meta.tags"},
		DoFn: func(m *model.AircraftModel) error {
			shifted := false
			for i := range m.MassItems {
				cat := strings.ToLower(m.MassItems[i].Category)
				if cat == "systems" || cat == "payload" {
					m.MassItems[i].CGCAD.X += in.AvionicsShiftM
					shifted = true
				}
			}
			if !shifted {
				m.Ref.MRCCAD.X += in.AvionicsShiftM * 0.5
			}
			upsertMetaTag(&m.Meta.Tags, "cooling_flow_delta_pct:", fmt.Sprintf("%.1f", in.CoolingFlowDeltaPct))
			return nil
		},
	}
	next, diff, err := s.backend.CommitCommand(ctx, cmd, cmd.Desc)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":                 "ok",
		"revision_id":            string(next.Revision),
		"changed_paths":          diff.ChangedPaths,
		"avionics_shift_m":       in.AvionicsShiftM,
		"cooling_flow_delta_pct": in.CoolingFlowDeltaPct,
	}, nil
}

func primaryMainWing(m *model.AircraftModel) *model.WingSpec {
	if m == nil || len(m.Geometry.Wings) == 0 {
		return nil
	}
	for i := range m.Geometry.Wings {
		if strings.EqualFold(m.Geometry.Wings[i].Role, "main_wing") {
			return &m.Geometry.Wings[i]
		}
	}
	return &m.Geometry.Wings[0]
}

func ensureMainWing(m *model.AircraftModel) *model.WingSpec {
	if w := primaryMainWing(m); w != nil && len(w.Sections) >= 2 {
		return w
	}
	m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 2.5, SweepRad: 0.35, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			{SpanY: 5.0, Chord: 1.2, SweepRad: 0.35, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	})
	return &m.Geometry.Wings[len(m.Geometry.Wings)-1]
}

func recomputeBasicRef(m *model.AircraftModel, w *model.WingSpec) {
	if m == nil || w == nil || len(w.Sections) < 2 {
		return
	}
	last := w.Sections[len(w.Sections)-1]
	semiSpan := math.Max(0.5, last.SpanY-w.Sections[0].SpanY)
	avgChord := 0.5 * (math.Max(0.1, w.Sections[0].Chord) + math.Max(0.1, last.Chord))
	mult := 1.0
	if w.Symmetric {
		mult = 2.0
	}
	m.Ref.BRef = semiSpan * mult
	m.Ref.SRef = semiSpan * avgChord * mult
	m.Ref.CRef = avgChord
}

func totalModelMassKg(m *model.AircraftModel) float64 {
	if m == nil {
		return 0
	}
	total := 0.0
	for _, it := range m.MassItems {
		if !math.IsNaN(it.MassKg) && !math.IsInf(it.MassKg, 0) && it.MassKg > 0 {
			total += it.MassKg
		}
	}
	return total
}

func computeModelCGX(m *model.AircraftModel) float64 {
	if m == nil || len(m.MassItems) == 0 {
		return m.Ref.MRCCAD.X
	}
	sumM, sumMX := 0.0, 0.0
	for _, it := range m.MassItems {
		if it.MassKg > 0 && !math.IsNaN(it.MassKg) && !math.IsInf(it.MassKg, 0) && !math.IsNaN(it.CGCAD.X) && !math.IsInf(it.CGCAD.X, 0) {
			sumM += it.MassKg
			sumMX += it.MassKg * it.CGCAD.X
		}
	}
	if sumM <= 0 {
		return m.Ref.MRCCAD.X
	}
	return sumMX / sumM
}

func upsertMetaTag(tags *[]string, prefix, val string) {
	entry := prefix + val
	for i, t := range *tags {
		if strings.HasPrefix(t, prefix) {
			(*tags)[i] = entry
			return
		}
	}
	*tags = append(*tags, entry)
}

func toStringMap(v any) map[string]any {
	if v == nil {
		return nil
	}
	if m, ok := v.(map[string]any); ok {
		return m
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func asFiniteFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		f := float64(x)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		return 0, false
	}
}

func allFinite(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func finiteOr(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clamp01(v float64) float64 {
	return clampFloat(v, 0.0, 1.0)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
