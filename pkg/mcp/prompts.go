package mcp

import "fmt"

// PromptArgument describes one typed argument to an MCP prompt template.
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// PromptDescriptor is returned by prompts/list.
type PromptDescriptor struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

// PromptMessage is one role/content message returned by prompts/get.
type PromptMessage struct {
	Role    string       `json:"role"`
	Content ContentBlock `json:"content"`
}

// PromptGetResult is the response payload for prompts/get.
type PromptGetResult struct {
	Description string          `json:"description,omitempty"`
	Messages    []PromptMessage `json:"messages"`
}

// BuiltinPrompts returns the 5 industrial aerospace engineering MCP prompt templates.
func BuiltinPrompts() []PromptDescriptor {
	return []PromptDescriptor{
		{
			Name:        "design-supersonic-fighter",
			Description: "End-to-end industrial workflow to design, stabilize (FBW), and verify a supersonic fighter aircraft.",
			Arguments: []PromptArgument{
				{Name: "max_mach", Description: "Maximum design Mach number (default 2.0)"},
				{Name: "combat_radius_km", Description: "Combat radius in km (default 900)"},
				{Name: "sustained_g_target", Description: "Sustained turn load factor target (default 7.5)"},
			},
		},
		{
			Name:        "design-transonic-airliner",
			Description: "End-to-end FAR Part 25 transonic transport design & Kriging EGO fuel-burn optimization workflow.",
			Arguments: []PromptArgument{
				{Name: "cruise_mach", Description: "Cruise Mach (default 0.82)"},
				{Name: "range_km", Description: "Design range in km (default 6500)"},
				{Name: "passengers", Description: "Passenger capacity (default 180)"},
			},
		},
		{
			Name:        "diagnose-dutch-roll",
			Description: "Diagnose and remediate poor Dutch Roll damping via aero derivatives, sensitivity analysis, and yaw-damper SAS.",
			Arguments: []PromptArgument{
				{Name: "mach", Description: "Flight Mach number", Required: true},
				{Name: "altitude_m", Description: "Geometric altitude in meters", Required: true},
			},
		},
		{
			Name:        "reduce-transonic-wave-drag",
			Description: "Apply Sears-Haack / Eminton-Lord Supersonic Area Rule optimization to reduce transonic wave drag.",
			Arguments: []PromptArgument{
				{Name: "design_mach", Description: "Target transonic/supersonic Mach (default 1.05)"},
				{Name: "target_cd_wave_reduction_pct", Description: "Target wave-drag reduction percent (default 20)"},
			},
		},
		{
			Name:        "certify-vn-envelope",
			Description: "Generate and audit FAR 23/25 or MIL-A-8861 V-n structural envelope, wingbox MoS, flutter margin, and DFM release gate.",
			Arguments: []PromptArgument{
				{Name: "standard", Description: "far23 | far25 | mil_a_8861", Required: true},
				{Name: "altitude_m", Description: "Primary certification altitude in meters"},
			},
		},
	}
}

func renderPrompt(name string, args map[string]string) (*PromptGetResult, error) {
	argOr := func(k, def string) string {
		if v, ok := args[k]; ok && v != "" {
			return v
		}
		return def
	}

	switch name {
	case "design-supersonic-fighter":
		text := fmt.Sprintf(
			"Execute the Aperture Supersonic Fighter Design Workflow (M_max=%s, R_combat=%skm, Nz_sustained=%sg):\n"+
				"1. Create/inspect baseline with `project_create(template='f16_tp1538')` or `wing_upsert` (slender delta + LERX + 4-6%% biconvex/6-series airfoil via `airfoil_generate`).\n"+
				"2. Configure low-BPR afterburning turbofan (`engine_configure_cycle`, `engine_generate_deck`).\n"+
				"3. Validate geometry & supersonic area rule (`geometry_validate`, `aero_supersonic_wave_drag`).\n"+
				"4. Build hybrid high-speed AeroDB with Polhamus vortex lift (`aero_build_database`).\n"+
				"5. Configure relaxed-static-stability FBW (`fcs_configure_laws` NDI/CAS + alpha/Nz limiters) and verify MIL-STD-1797A Class IV Cat A Level 1 (`flight_trim` -> `flight_linearize_eigenmodes` -> `flight_flying_qualities_audit` -> `fcs_stability_margins`).\n"+
				"6. Generate Ps doghouse (`combat_em_diagram`), `render_viewport(overlay='mach_cone')`, and `plot_export(plot_type='em_doghouse')`.",
			argOr("max_mach", "2.0"), argOr("combat_radius_km", "900"), argOr("sustained_g_target", "7.5"),
		)
		return &PromptGetResult{
			Description: "Supersonic fighter design & MIL-STD-1797A verification workflow",
			Messages:    []PromptMessage{{Role: "user", Content: ContentBlock{Type: "text", Text: text}}},
		}, nil

	case "design-transonic-airliner":
		text := fmt.Sprintf(
			"Execute the Aperture Transonic Airliner Design Workflow (M_cruise=%s, Range=%skm, PAX=%s):\n"+
				"1. Generate supercritical NASA SC(2) wing sections (`airfoil_generate`, `wing_upsert`) and high-BPR turbofan (`engine_configure_cycle`).\n"+
				"2. Verify Korn M_dd > M_cruise + 0.02 (`aero_supersonic_wave_drag`) and build AeroDB (`aero_build_database`).\n"+
				"3. Run `optimize_run(algorithm='ego_kriging')` minimizing mission fuel burn subject to FAR 25 takeoff BFL, OEI climb gradient, `structures.wingbox.min_mos >= 0.0`, and `structures.flutter.margin_ratio >= 1.15`.\n"+
				"4. Export 3-view + Cp heatmap (`render_viewport`) and payload-range plot (`plot_export`).",
			argOr("cruise_mach", "0.82"), argOr("range_km", "6500"), argOr("passengers", "180"),
		)
		return &PromptGetResult{
			Description: "Transonic airliner FAR 25 MDAO workflow",
			Messages:    []PromptMessage{{Role: "user", Content: ContentBlock{Type: "text", Text: text}}},
		}, nil

	case "diagnose-dutch-roll":
		text := fmt.Sprintf(
			"Diagnose Dutch Roll damping at M=%s, h=%sm:\n"+
				"1. Run `flight_trim` -> `flight_linearize_eigenmodes` -> `flight_flying_qualities_audit`.\n"+
				"2. Inspect Cn_beta, Cl_beta, Cn_r, I_xz and run `sensitivity_analyze` over vertical tail area/arm, wing dihedral, and yaw-damper gain Kr.\n"+
				"3. Apply aerodynamic or SAS yaw-damper fix (`wing_upsert` or `fcs_configure_laws`) and verify Level 1 compliance + Bode margins (`fcs_stability_margins`).",
			argOr("mach", "0.75"), argOr("altitude_m", "9000"),
		)
		return &PromptGetResult{
			Description: "Dutch Roll stability diagnosis & remediation",
			Messages:    []PromptMessage{{Role: "user", Content: ContentBlock{Type: "text", Text: text}}},
		}, nil

	case "reduce-transonic-wave-drag":
		text := fmt.Sprintf(
			"Reduce transonic/supersonic wave drag at M=%s (target reduction %s%%):\n"+
				"1. Run `geometry_validate(compute_area_dist=true, area_dist_mach=%s)` and `aero_supersonic_wave_drag`.\n"+
				"2. Plot A(x) vs Sears-Haack ideal curve (`plot_export(plot_type='area_distribution')`) and identify peak |dA/dx| stations.\n"+
				"3. Run `optimize_run(algorithm='de')` on fuselage coke-bottle waist station widths minimizing `aero.cd_wave` while preserving internal volume.\n"+
				"4. Visually verify before/after `slice_x` renders via `render_viewport`.",
			argOr("design_mach", "1.05"), argOr("target_cd_wave_reduction_pct", "20"), argOr("design_mach", "1.05"),
		)
		return &PromptGetResult{
			Description: "Area-rule transonic/supersonic wave drag reduction",
			Messages:    []PromptMessage{{Role: "user", Content: ContentBlock{Type: "text", Text: text}}},
		}, nil

	case "certify-vn-envelope":
		text := fmt.Sprintf(
			"Certify V-n structural & aeroelastic envelope under %s at h=%sm:\n"+
				"1. Generate `structures_vn_envelope` and extract V_A, V_C, V_D positive/negative maneuver and gust corners.\n"+
				"2. Run `structures_wingbox_check` at each critical corner (verifying MoS >= 0) and `structures_flutter_screen` (verifying V_f >= 1.15*V_D).\n"+
				"3. Run `blueprint_validate_dfm` and export signed report via `project_export(format='report_pdf')`.",
			argOr("standard", "far25"), argOr("altitude_m", "0"),
		)
		return &PromptGetResult{
			Description: "V-n structural & flutter certification workflow",
			Messages:    []PromptMessage{{Role: "user", Content: ContentBlock{Type: "text", Text: text}}},
		}, nil

	default:
		return nil, &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("unknown prompt %q", name)}
	}
}
