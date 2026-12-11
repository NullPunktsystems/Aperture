package mcp

import (
	"fmt"
	"sort"
	"strings"
)

// RiskClass classifies a tool's side-effect profile for IDE approval & MCP annotations.
type RiskClass string

const (
	RiskRead     RiskClass = "read"
	RiskMutate   RiskClass = "mutate"
	RiskCompute  RiskClass = "compute"
	RiskExternal RiskClass = "external"
)

// ToolAnnotations follows MCP 2025-03-26 tool annotation hints.
type ToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

// ToolDescriptor is the canonical machine-readable specification of one MCP tool.
type ToolDescriptor struct {
	Name        string          `json:"name"`
	Category    string          `json:"-"`
	Risk        RiskClass       `json:"-"`
	Description string          `json:"description"`
	InputSchema map[string]any  `json:"inputSchema"`
	Annotations ToolAnnotations `json:"annotations"`
}

func makeAnnotations(risk RiskClass) ToolAnnotations {
	switch risk {
	case RiskRead:
		return ToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}
	case RiskCompute:
		return ToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}
	case RiskMutate:
		return ToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: false}
	case RiskExternal:
		return ToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: true}
	default:
		return ToolAnnotations{}
	}
}

func objSchema(required []string, props map[string]any) map[string]any {
	s := map[string]any{
		"$schema":    "https://json-schema.org/draft/2020-12/schema",
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func numProp(unit, desc string) map[string]any {
	return map[string]any{"type": "number", "x-unit": unit, "description": desc}
}

func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "x-unit": "1", "description": desc}
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func enumProp(vals []string, desc string) map[string]any {
	return map[string]any{"type": "string", "enum": vals, "description": desc}
}

func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func vec3Prop(unit, desc string) map[string]any {
	return map[string]any{
		"type":        "array",
		"minItems":    3,
		"maxItems":    3,
		"items":       map[string]any{"type": "number", "x-unit": unit},
		"description": desc,
	}
}

func numArrayProp(unit, desc string) map[string]any {
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "number", "x-unit": unit},
		"description": desc,
	}
}

func strArrayProp(desc string) map[string]any {
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string"},
		"description": desc,
	}
}

func execOptsProp() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"mode":            enumProp([]string{"auto", "sync", "async"}, "Execution mode"),
			"sync_timeout_ms": intProp("Synchronous wait timeout before returning JobHandle"),
			"seed":            intProp("Deterministic RNG seed override"),
		},
	}
}

// ToolSchemaRegistry returns the complete, deterministically ordered registry of
// all 92 Aperture MCP tools with full JSON Schemas and SI x-unit annotations.
func ToolSchemaRegistry() []ToolDescriptor {
	reg := []ToolDescriptor{
		// --- 1. Workspace & Revision Tools (6) ---
		{
			Name: "project_create", Category: "workspace", Risk: RiskMutate,
			Description: "Create a new .aperture project workspace from scratch or a validated reference aircraft template.",
			InputSchema: objSchema([]string{"path", "name"}, map[string]any{
				"path":           strProp("Target directory for the new .aperture workspace"),
				"name":           strProp("Human-readable aircraft project name"),
				"template":       enumProp([]string{"blank", "c172", "b747_100", "nasa_crm", "f16_tp1538", "hale_uav", "5thgen_stealth", "arrow-x1"}, "Reference aircraft template"),
				"aircraft_class": enumProp([]string{"ga", "transport", "fighter", "uav", "supersonic_business", "experimental"}, "Aircraft classification"),
				"description":    strProp("Optional project description"),
			}),
		},
		{
			Name: "project_open", Category: "workspace", Risk: RiskRead,
			Description: "Open an existing .aperture project directory and load its active or pinned revision.",
			InputSchema: objSchema([]string{"path"}, map[string]any{
				"path":        strProp("Path to .aperture workspace directory"),
				"revision_id": strProp("Optional historical RevisionID to pin"),
			}),
		},
		{
			Name: "project_snapshot", Category: "workspace", Risk: RiskMutate,
			Description: "Tag the current immutable RevisionID with a named snapshot label and engineering notes.",
			InputSchema: objSchema([]string{"label"}, map[string]any{
				"label": strProp("Unique snapshot label"),
				"notes": strProp("Engineering milestone notes"),
			}),
		},
		{
			Name: "project_diff", Category: "workspace", Risk: RiskRead,
			Description: "Compute parametric, geometric, and mass/CG deltas between two revisions or snapshots.",
			InputSchema: objSchema([]string{"from_rev", "to_rev"}, map[string]any{
				"from_rev":           strProp("Baseline RevisionID or snapshot label"),
				"to_rev":             strProp("Target RevisionID or snapshot label"),
				"include_mass_delta": boolProp("Include mass and CG delta calculation"),
			}),
		},
		{
			Name: "project_rollback", Category: "workspace", Risk: RiskMutate,
			Description: "Restore workspace HEAD to a previous RevisionID or snapshot via an atomic undoable command.",
			InputSchema: objSchema([]string{"target_rev"}, map[string]any{
				"target_rev": strProp("Target RevisionID or snapshot label"),
				"rationale":  strProp("Engineering rationale for rollback"),
			}),
		},
		{
			Name: "project_export", Category: "workspace", Risk: RiskExternal,
			Description: "Export aircraft geometry, aero decks, flight models, or certification reports (STEP/STL/VSP3/AVL/JSBSim/Report).",
			InputSchema: objSchema([]string{"format", "output_path"}, map[string]any{
				"format":          enumProp([]string{"step_ap214", "step_ap242", "stl", "obj", "gltf", "vsp3", "avl", "jsbsim", "report_md", "report_pdf", "report_json"}, "Export format"),
				"output_path":     strProp("Destination file path"),
				"revision_id":     strProp("Optional RevisionID"),
				"include_run_ids": strArrayProp("RunIDs to embed in report exports"),
				"mesh_resolution": enumProp([]string{"coarse", "medium", "fine"}, "Surface tessellation density"),
			}),
		},

		// --- 2. Parametric Geometry & CAD Tools (8) ---
		{
			Name: "aircraft_inspect", Category: "geometry", Risk: RiskRead,
			Description: "Inspect the active AircraftModel component tree, reference geometry (S_ref, b_ref, MAC), controls, engines, and mass status.",
			InputSchema: objSchema(nil, map[string]any{
				"revision_id":   strProp("Optional RevisionID"),
				"component_ids": strArrayProp("Optional subset of component IDs"),
				"detail":        enumProp([]string{"summary", "full"}, "Output verbosity"),
			}),
		},
		{
			Name: "wing_upsert", Category: "geometry", Risk: RiskMutate,
			Description: "Create or update a multi-section lifting surface (main wing, H-tail, V-tail, canard, LERX, winglet) in CAD coordinates (+X aft, +Y right, +Z up).",
			InputSchema: objSchema([]string{"id", "role", "origin_cad_m", "sections"}, map[string]any{
				"id":            strProp("Unique component identifier"),
				"role":          enumProp([]string{"main_wing", "hstab", "vstab", "canard", "vtail", "lerx", "winglet"}, "Lifting surface role"),
				"symmetry":      enumProp([]string{"xz_mirror", "none"}, "Symmetry plane (xz_mirror mirrors across Y=0 while honoring origin_cad_m[1])"),
				"origin_cad_m":  vec3Prop("m", "Root leading-edge origin in CAD frame [X,Y,Z] (+X aft, +Y right, +Z up)"),
				"incidence_deg": numProp("deg", "Root incidence angle"),
				"recompute_ref": boolProp("Recompute aircraft reference geometry (S_ref, b_ref, MAC, moment_ref_cad) from primary wing (default true)"),
				"sections": map[string]any{
					"type": "array", "minItems": 2,
					"items": objSchema([]string{"span_m", "chord_m", "airfoil_id"}, map[string]any{
						"span_m":          numProp("m", "Spanwise station distance along wing panel"),
						"chord_m":         numProp("m", "Local chord length"),
						"sweep_le_deg":    numProp("deg", "Leading-edge sweep angle (negative down to -45 deg for forward-swept wings)"),
						"dihedral_deg":    numProp("deg", "Dihedral angle (deg from horizontal; vertical fin = 90; outward-canted twin tails = 65..82 with symmetry=xz_mirror and origin_cad_m[1] > 0)"),
						"twist_deg":       numProp("deg", "Geometric twist/washout"),
						"airfoil_id":      strProp("Airfoil identifier or NACA code"),
						"thickness_scale": numProp("1", "Thickness ratio multiplier"),
					}),
				},
				"rationale": strProp("Engineering rationale shown in IDE ghost preview"),
			}),
		},
		{
			Name: "fuselage_upsert", Category: "geometry", Risk: RiskMutate,
			Description: "Create or update a lofted fuselage, canopy, nacelle, or boom from axial cross-section stations in CAD coordinates (+X aft, +Y right, +Z up).",
			InputSchema: objSchema([]string{"id", "origin_cad_m", "stations"}, map[string]any{
				"id":                strProp("Unique fuselage identifier"),
				"role":              enumProp([]string{"fuselage", "canopy", "nacelle", "boom", "fairing"}, "Body role (stored in fuselage Name)"),
				"symmetry":          enumProp([]string{"none", "xz_mirror"}, "Symmetry plane (xz_mirror atomically upserts <id>_mirror at -Y when |origin_cad_m[1]| > 0.01)"),
				"origin_cad_m":      vec3Prop("m", "Nose origin in CAD frame [X,Y,Z] (+X aft, +Y right, +Z up)"),
				"recompute_ref":     boolProp("Recompute aircraft reference geometry after upsert (default true)"),
				"open_aft":          boolProp("Omit aft cap and loft an inner exhaust shroud tunnel"),
				"open_nose":         boolProp("Omit nose cap and loft an inner intake lip shroud"),
				"open_loop":         boolProp("Loft entire body as a thin-walled open-arc half-shell"),
				"shell_thickness_m": numProp("m", "Wall thickness for open-arc shells and end shrouds (default 0.035)"),
				"stations": map[string]any{
					"type": "array", "minItems": 3,
					"items": objSchema([]string{"x_m", "width_m", "height_m"}, map[string]any{
						"x_m":                numProp("m", "Axial station X relative to origin_cad_m[0] (+X aft)"),
						"z_center_m":         numProp("m", "Vertical spine offset Z relative to origin_cad_m[2] (+Z up)"),
						"width_m":            numProp("m", "Full cross-section width"),
						"height_m":           numProp("m", "Full cross-section height"),
						"superellipse_n":     numProp("1", "Superellipse shape exponent"),
						"chine_angle_deg":    numProp("deg", "Optional stealth chine angle (>0 lofts sharp chine cross-section)"),
						"contour_yz": map[string]any{
							"type":     "array",
							"minItems": 3,
							"items": map[string]any{
								"type":     "array",
								"minItems": 2,
								"maxItems": 2,
								"items":    map[string]any{"type": "number", "x-unit": "m"},
							},
							"description": "Optional freeform local [Y, Z] cross-section vertices in meters (>=3 points)",
						},
						"open_loop":          boolProp("Carve this station as an open-arc half-shell (e.g. recessed cockpit bay)"),
						"open_arc_start_deg": numProp("deg", "Start polar angle for open-arc station (default 180)"),
						"open_arc_end_deg":   numProp("deg", "End polar angle for open-arc station (default 360)"),
					}),
				},
				"rationale": strProp("Engineering rationale"),
			}),
		},
		{
			Name: "airfoil_generate", Category: "geometry", Risk: RiskMutate,
			Description: "Generate or import a 2D airfoil (NACA 4/5/6, Kulfan CST, biconvex, diamond, supercritical library, or Selig points).",
			InputSchema: objSchema([]string{"id", "method"}, map[string]any{
				"id":              strProp("Airfoil identifier"),
				"method":          enumProp([]string{"naca4", "naca5", "naca6", "cst", "biconvex", "diamond", "library", "selig_points"}, "Generation method"),
				"designation":     strProp("Airfoil code e.g. 2412, SC(2)-0714"),
				"thickness_ratio": numProp("1", "Maximum thickness-to-chord ratio t/c"),
				"max_t_loc":       numProp("1", "Chordwise location of max thickness"),
				"cst_upper":       numArrayProp("1", "Upper surface Kulfan CST Bernstein weights"),
				"cst_lower":       numArrayProp("1", "Lower surface Kulfan CST Bernstein weights"),
				"te_gap_ratio":    numProp("1", "Trailing-edge gap t_te/c"),
				"num_points":      intProp("Discrete coordinate count"),
			}),
		},
		{
			Name: "control_surface_upsert", Category: "geometry", Risk: RiskMutate,
			Description: "Attach or update an articulated control surface (aileron, elevator, rudder, flap, slat, elevon, spoiler, speedbrake).",
			InputSchema: objSchema([]string{"id", "parent_wing_id", "type", "eta_inboard", "eta_outboard", "chord_fraction", "min_deflection_deg", "max_deflection_deg"}, map[string]any{
				"id":                 strProp("Control surface identifier"),
				"parent_wing_id":     strProp("Parent WingSpec ID"),
				"type":               enumProp([]string{"aileron", "elevator", "elevon", "flaperon", "rudder", "stabilator", "plain_flap", "slotted_flap", "fowler_flap", "slat", "spoiler", "speedbrake"}, "Surface type"),
				"eta_inboard":        numProp("1", "Inboard span fraction [0,1]"),
				"eta_outboard":       numProp("1", "Outboard span fraction [0,1]"),
				"chord_fraction":     numProp("1", "Control chord fraction (0,1]"),
				"symmetry_mode":      enumProp([]string{"symmetric", "antisymmetric", "single"}, "Deflection symmetry"),
				"min_deflection_deg": numProp("deg", "Minimum deflection limit"),
				"max_deflection_deg": numProp("deg", "Maximum deflection limit"),
				"max_rate_deg_s":     numProp("deg/s", "Actuator rate limit"),
				"control_slot":       intProp("Canonical ControlSlot index [0..15] (auto-assigned from type if omitted: elevator/stabilator=0, aileron/flaperon=1, rudder=2, flap=3, slat=4, speedbrake=5, elevon=7, spoiler=9)"),
			}),
		},
		{
			Name: "store_upsert", Category: "geometry", Risk: RiskMutate,
			Description: "Add or update external pylons, drop tanks, sensor pods, or ordnance stores.",
			InputSchema: objSchema([]string{"id", "station_cad_m", "mass_kg", "length_m", "diameter_m"}, map[string]any{
				"id":            strProp("Store identifier"),
				"type":          enumProp([]string{"drop_tank", "missile", "bomb", "sensor_pod", "pylon"}, "Store classification"),
				"station_cad_m": vec3Prop("m", "Mount station in CAD frame [X,Y,Z]"),
				"symmetry":      enumProp([]string{"xz_mirror", "none"}, "Symmetry"),
				"mass_kg":       numProp("kg", "Store mass"),
				"fuel_mass_kg":  numProp("kg", "Internal fuel mass if drop tank"),
				"length_m":      numProp("m", "Store length"),
				"diameter_m":    numProp("m", "Maximum diameter"),
				"cd0_ref":       numProp("1", "Reference parasitic drag coefficient"),
				"jettisonable":  boolProp("Whether store can be jettisoned in flight"),
			}),
		},
		{
			Name: "component_remove", Category: "geometry", Risk: RiskMutate,
			Description: "Remove a wing, fuselage, control surface, store, or engine by ID.",
			InputSchema: objSchema([]string{"id"}, map[string]any{
				"id":        strProp("Component identifier to remove"),
				"cascade":   boolProp("Also remove child control surfaces referencing this component"),
				"rationale": strProp("Engineering rationale"),
			}),
		},
		{
			Name: "geometry_validate", Category: "geometry", Risk: RiskRead,
			Description: "Validate watertightness (Euler V-E+F=2), component interference, wetted area, MAC, and Mach-plane area distribution A(x,theta).",
			InputSchema: objSchema(nil, map[string]any{
				"revision_id":        strProp("Optional RevisionID"),
				"check_watertight":   boolProp("Verify Euler characteristic V-E+F=2"),
				"check_interference": boolProp("Run 3D component clash detection"),
				"compute_area_dist":  boolProp("Compute Mach-plane area distribution A(x,theta)"),
				"area_dist_mach":     numProp("1", "Mach number for oblique area-rule cuts"),
			}),
		},

		// --- 3. Aerodynamics & Wind-Tunnel Tools (8) ---
		{
			Name: "aero_airfoil_polar", Category: "aero", Risk: RiskCompute,
			Description: "Run Level-1 2D viscous XFoil-class airfoil panel + integral boundary-layer solver across alpha, Re, and Mach.",
			InputSchema: objSchema([]string{"airfoil_id", "reynolds", "mach", "alpha_deg"}, map[string]any{
				"airfoil_id":        strProp("Airfoil ID or NACA code"),
				"reynolds":          numProp("1", "Chord Reynolds number"),
				"mach":              numProp("1", "Freestream Mach number"),
				"alpha_deg":         numArrayProp("deg", "Angles of attack sweep"),
				"ncrit":             numProp("1", "e^N transition amplification factor"),
				"forced_trip_upper": numProp("1", "Optional upper forced trip x/c"),
				"forced_trip_lower": numProp("1", "Optional lower forced trip x/c"),
				"include_cp_cf":     boolProp("Include surface Cp(x) and Cf(x) distributions"),
			}),
		},
		{
			Name: "aero_vlm_run", Category: "aero", Risk: RiskCompute,
			Description: "Run Level-2 3D Vortex Lattice Method (horseshoe/vortex-ring) with Trefftz CDi, viscous coupling, ground effect, and stability/control derivatives.",
			InputSchema: objSchema([]string{"mach", "alpha_deg"}, map[string]any{
				"mach":                numProp("1", "Freestream Mach number"),
				"alpha_deg":           numProp("deg", "Angle of attack"),
				"beta_deg":            numProp("deg", "Sideslip angle"),
				"altitude_m":          numProp("m", "Geometric altitude"),
				"controls_deg":        map[string]any{"type": "object", "additionalProperties": numProp("deg", "Control deflection")},
				"viscous_coupling":    boolProp("Enable Level-1 2D viscous strip-theory decambering"),
				"compute_derivatives": boolProp("Compute static, rotary, alpha-dot, control, and hinge derivatives"),
				"ground_height_m":     numProp("m", "Optional height AGL for image-vortex ground effect"),
				"panel_density":       enumProp([]string{"coarse", "medium", "fine"}, "VLM panel mesh density"),
			}),
		},
		{
			Name: "aero_panel_run", Category: "aero", Risk: RiskCompute,
			Description: "Run Level-3 3D thick-body source-doublet panel solver for wing-body-nacelle interference and surface Cp distribution.",
			InputSchema: objSchema([]string{"mach", "alpha_deg"}, map[string]any{
				"mach":            numProp("1", "Freestream Mach number"),
				"alpha_deg":       numProp("deg", "Angle of attack"),
				"beta_deg":        numProp("deg", "Sideslip angle"),
				"solver":          enumProp([]string{"lu", "gmres"}, "Linear solver"),
				"gmres_tol":       numProp("1", "GMRES relative residual tolerance"),
				"mesh_resolution": enumProp([]string{"coarse", "medium", "fine"}, "3D panel resolution"),
			}),
		},
		{
			Name: "aero_supersonic_wave_drag", Category: "aero", Risk: RiskCompute,
			Description: "Compute Eminton-Lord / Sears-Haack Supersonic Area Rule wave drag from Mach-cut A(x,theta) and Korn transonic M_dd.",
			InputSchema: objSchema([]string{"mach_list"}, map[string]any{
				"mach_list":  numArrayProp("1", "Mach numbers to evaluate"),
				"roll_cuts":  intProp("Number of azimuthal Mach-plane roll angles theta"),
				"x_stations": intProp("Number of axial integration stations"),
			}),
		},
		{
			Name: "aero_drag_buildup", Category: "aero", Risk: RiskCompute,
			Description: "Run Level-0 Raymer/DATCOM/Hoerner component parasitic drag buildup with Eckert reference-temperature Cf.",
			InputSchema: objSchema([]string{"mach", "altitude_m"}, map[string]any{
				"mach":                  numProp("1", "Freestream Mach number"),
				"altitude_m":            numProp("m", "Geometric altitude"),
				"laminar_fraction_wing": numProp("1", "Laminar boundary-layer fraction on lifting surfaces"),
				"excrescence_factor":    numProp("1", "Leakage and protuberance drag factor"),
				"gear_deployed":         boolProp("Include landing gear drag increment"),
				"speedbrake_fraction":   numProp("1", "Speedbrake deployment [0,1]"),
			}),
		},
		{
			Name: "aero_sweep", Category: "aero", Risk: RiskCompute,
			Description: "Run parallel multi-dimensional aerodynamic sweep over (Mach, alpha, beta, controls) at selected fidelity.",
			InputSchema: objSchema([]string{"fidelity", "mach", "alpha_deg"}, map[string]any{
				"fidelity":       enumProp([]string{"l0", "l2_vlm", "l3_panel", "hybrid_highspeed"}, "Aerodynamic fidelity level"),
				"mach":           numArrayProp("1", "Mach schedule"),
				"alpha_deg":      numArrayProp("deg", "Angle of attack schedule"),
				"beta_deg":       numArrayProp("deg", "Sideslip schedule"),
				"altitude_m":     numProp("m", "Geometric altitude"),
				"control_matrix": map[string]any{"type": "object", "description": "Control surface deflection sweeps"},
				"execution":      execOptsProp(),
			}),
		},
		{
			Name: "aero_build_database", Category: "aero", Risk: RiskCompute,
			Description: "Build and cache a full aperture.aerodb.v1 multi-dimensional lookup tensor and surrogate for 6-DOF simulation.",
			InputSchema: objSchema([]string{"envelope"}, map[string]any{
				"envelope":   map[string]any{"type": "object", "description": "Mach/alpha/beta/altitude grid specification"},
				"fidelity":   enumProp([]string{"l0", "l2_vlm", "l3_panel", "hybrid_highspeed"}, "Solver fidelity"),
				"set_active": boolProp("Bind generated AeroDB as active 6-DOF database"),
				"execution":  execOptsProp(),
			}),
		},
		{
			Name: "aero_cfd_submit", Category: "aero", Risk: RiskExternal,
			Description: "Submit asynchronous Level-4 external CFD run (SU2 or OpenFOAM) with live residual streaming and surface Cp/Cf ingestion.",
			InputSchema: objSchema([]string{"backend", "mach", "alpha_deg", "altitude_m"}, map[string]any{
				"backend":          enumProp([]string{"su2", "openfoam"}, "External CFD solver"),
				"turbulence_model": enumProp([]string{"euler", "sa", "sst"}, "Turbulence closure"),
				"mach":             numProp("1", "Freestream Mach number"),
				"alpha_deg":        numProp("deg", "Angle of attack"),
				"beta_deg":         numProp("deg", "Sideslip angle"),
				"altitude_m":       numProp("m", "Geometric altitude"),
				"max_iterations":   intProp("Maximum CFD iterations"),
				"residual_target":  numProp("1", "Convergence residual target"),
				"mpi_ranks":        intProp("MPI parallel ranks"),
				"execution":        execOptsProp(),
			}),
		},

		// --- 4. Propulsion, Mass & Structures Tools (6) ---
		{
			Name: "engine_configure_cycle", Category: "propulsion", Risk: RiskMutate,
			Description: "Configure a propulsion unit's thermodynamic cycle (turbojet, AB fighter turbofan, high-BPR turbofan, turboprop, BEMT prop, electric, rocket), optionally seeded from an OEM hardware catalog engine, returning Brayton cycle and EstimateCycleFromTurbineParams sizing metrics.",
			InputSchema: objSchema([]string{"id", "cycle_type", "station_cad_m"}, map[string]any{
				"id":            strProp("Engine identifier"),
				"cycle_type":    enumProp([]string{"turbojet", "turbofan_low_bpr_ab", "turbofan_high_bpr", "turboprop", "piston_bemt", "electric_bemt", "rocket"}, "Propulsion cycle architecture"),
				"catalog_id":    strProp("Optional OEM engine catalog_id to seed thermodynamic and nozzle defaults"),
				"count":         intProp("Number of engines"),
				"station_cad_m": vec3Prop("m", "Thrust application point in CAD frame"),
				"design_point":  map[string]any{"type": "object", "description": "Cycle parameters (mass_flow_kg_s, bpr, opr, fpr, tit_k, ab_temp_k, diameter_m, lpc_stages, hpc_stages, inlet_type, nozzle_type, tvc_max_deg)"},
			}),
		},
		{
			Name: "engine_generate_deck", Category: "propulsion", Risk: RiskCompute,
			Description: "Generate installed thrust, TSFC, mass-flow, and station 0..9 thermodynamic EngineDeck over (Mach, altitude, PLA).",
			InputSchema: objSchema([]string{"engine_id", "mach_grid", "altitude_m_grid"}, map[string]any{
				"engine_id":       strProp("Configured engine ID"),
				"mach_grid":       numArrayProp("1", "Mach grid"),
				"altitude_m_grid": numArrayProp("m", "Altitude grid"),
				"pla_grid":        numArrayProp("1", "Power Lever Angle grid (1.0=Mil, 1.2=Max AB)"),
				"set_active":      boolProp("Bind generated EngineDeck as active propulsion deck"),
			}),
		},
		{
			Name: "mass_compute_cg_inertia", Category: "structures", Risk: RiskCompute,
			Description: "Compute total mass, 3D CG (CAD frame), full 3x3 inertia tensor (Body FRD), Class I/II breakdown, and fuel-burn CG envelope.",
			InputSchema: objSchema(nil, map[string]any{
				"revision_id":         strProp("Optional RevisionID"),
				"fuel_fraction":       numProp("1", "Fuel load fraction [0,1]"),
				"payload_kg":          numProp("kg", "Payload mass"),
				"stores_loaded":       strArrayProp("Loaded external store IDs"),
				"gear_deployed":       boolProp("Landing gear extended state"),
				"compute_cg_envelope": boolProp("Compute full fuel-burn CG travel envelope"),
			}),
		},
		{
			Name: "structures_vn_envelope", Category: "structures", Risk: RiskCompute,
			Description: "Generate FAR Part 23/25 or MIL-A-8861 V-n maneuver & discrete gust load factor envelope and corner load cases.",
			InputSchema: objSchema([]string{"standard", "altitude_m"}, map[string]any{
				"standard":         enumProp([]string{"far23", "far25", "mil_a_8861"}, "Certification structural standard"),
				"altitude_m":       numProp("m", "Evaluation altitude"),
				"mass_kg":          numProp("kg", "Evaluation aircraft mass"),
				"n_pos_limit":      numProp("g", "Positive limit load factor"),
				"n_neg_limit":      numProp("g", "Negative limit load factor"),
				"v_cruise_eas_m_s": numProp("m/s", "Design cruise speed V_C (EAS)"),
				"v_dive_eas_m_s":   numProp("m/s", "Design dive speed V_D (EAS)"),
			}),
		},
		{
			Name: "structures_wingbox_check", Category: "structures", Risk: RiskCompute,
			Description: "Integrate spanwise aero+inertial V(y), M(y), T(y) loads and compute wingbox beam stresses, buckling, and Margin of Safety.",
			InputSchema: objSchema([]string{"wing_id", "load_factor_nz", "mach", "altitude_m"}, map[string]any{
				"wing_id":        strProp("Target wing ID"),
				"load_factor_nz": numProp("g", "Limit normal load factor"),
				"mach":           numProp("1", "Mach number"),
				"altitude_m":     numProp("m", "Altitude"),
				"material":       enumProp([]string{"al_7075_t6", "ti_6al_4v", "cfrp_im7"}, "Wingbox material specification"),
				"safety_factor":  numProp("1", "Ultimate safety factor (default 1.5)"),
				"fuel_relief":    boolProp("Include wing fuel inertial bending relief"),
			}),
		},
		{
			Name: "structures_flutter_screen", Category: "structures", Risk: RiskCompute,
			Description: "Run static torsional divergence, aileron control reversal, and modal p-k flutter screening against 1.15*V_D margin.",
			InputSchema: objSchema([]string{"wing_id", "altitude_m", "v_dive_eas_m_s"}, map[string]any{
				"wing_id":        strProp("Target wing ID"),
				"altitude_m":     numProp("m", "Evaluation altitude"),
				"v_dive_eas_m_s": numProp("m/s", "Design dive speed V_D (EAS)"),
				"mach_sweep":     numArrayProp("1", "Optional Mach sweep for transonic dip"),
			}),
		},

		// --- 5. 6-DOF Flight Dynamics, Stability, Control & Mission Tools (8) ---
		{
			Name: "flight_trim", Category: "flight", Risk: RiskCompute,
			Description: "Solve nonlinear 6-DOF trim (level, climb, coordinated turn, sideslip, or OEI V_MC) with Levenberg-Marquardt diagnostics.",
			InputSchema: objSchema([]string{"mode", "altitude_m"}, map[string]any{
				"mode":             enumProp([]string{"level", "climb", "coordinated_turn", "sideslip", "oei_vmc"}, "Trim flight condition"),
				"mach":             numProp("1", "Target Mach number"),
				"eas_m_s":          numProp("m/s", "Target equivalent airspeed"),
				"altitude_m":       numProp("m", "Geometric altitude"),
				"gamma_deg":        numProp("deg", "Flight-path climb angle"),
				"bank_deg":         numProp("deg", "Bank angle"),
				"beta_deg":         numProp("deg", "Target sideslip angle"),
				"load_factor_nz":   numProp("g", "Target load factor"),
				"failed_engine_id": strProp("Inoperative engine ID for OEI V_MC"),
				"fuel_fraction":    numProp("1", "Fuel fraction [0,1]"),
			}),
		},
		{
			Name: "flight_linearize_eigenmodes", Category: "flight", Risk: RiskCompute,
			Description: "Linearize 6-DOF EOM around a trim state into 12-state (A,B,C,D) matrices and classify Short Period, Phugoid, Dutch Roll, Roll, and Spiral modes.",
			InputSchema: objSchema([]string{"trim_run_id"}, map[string]any{
				"trim_run_id":             strProp("RunID of a converged flight_trim"),
				"include_closed_loop_fcs": boolProp("Include active FBW/SAS control laws in linearization"),
				"perturbation_method":     enumProp([]string{"central_diff", "complex_step"}, "Jacobian differentiation scheme"),
			}),
		},
		{
			Name: "flight_flying_qualities_audit", Category: "flight", Risk: RiskCompute,
			Description: "Audit eigenmodes and transient handling qualities against MIL-STD-1797A (Class I-IV, Cat A/B/C) or FAR Part 25.",
			InputSchema: objSchema([]string{"eigenmodes_run_id", "aircraft_class", "flight_phase"}, map[string]any{
				"eigenmodes_run_id": strProp("RunID from flight_linearize_eigenmodes"),
				"standard":          enumProp([]string{"mil_std_1797a", "far25"}, "Handling qualities standard"),
				"aircraft_class":    enumProp([]string{"I", "II", "III", "IV"}, "MIL-STD-1797A aircraft class"),
				"flight_phase":      enumProp([]string{"A", "B", "C"}, "Flight phase category"),
			}),
		},
		{
			Name: "fcs_configure_laws", Category: "flight", Risk: RiskMutate,
			Description: "Configure Fly-By-Wire / SAS control laws (PID, gain-scheduled CAS, LQR, NDI/INDI) and flight envelope protections.",
			InputSchema: objSchema([]string{"architecture"}, map[string]any{
				"architecture":         enumProp([]string{"open_loop", "sas_pid", "cas_gain_scheduled", "lqr", "ndi", "custom_graph"}, "FCS control architecture"),
				"envelope_protections": map[string]any{"type": "object", "description": "alpha_max_deg, nz_max, nz_min, roll_rate_max_deg_s"},
				"gain_schedules":       map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
				"graph":                map[string]any{"type": "object", "description": "Typed FCSGraph block diagram"},
				"rationale":            strProp("Engineering rationale"),
			}),
		},
		{
			Name: "fcs_stability_margins", Category: "flight", Risk: RiskCompute,
			Description: "Compute broken-loop Bode/Nyquist gain margin (dB), phase margin (deg), and crossover frequencies per MIL-DTL-9490.",
			InputSchema: objSchema([]string{"trim_run_id", "loop_break_channel"}, map[string]any{
				"trim_run_id":        strProp("RunID of trim point"),
				"loop_break_channel": enumProp([]string{"pitch_elevator", "roll_aileron", "yaw_rudder", "all"}, "Loop break point"),
				"freq_min_rad_s":     numProp("rad/s", "Minimum sweep frequency"),
				"freq_max_rad_s":     numProp("rad/s", "Maximum sweep frequency"),
				"points":             intProp("Log-spaced frequency samples"),
			}),
		},
		{
			Name: "flight_simulate_maneuver", Category: "flight", Risk: RiskCompute,
			Description: "Run deterministic nonlinear 6-DOF time-domain maneuver simulation (step, doublet, 3-2-1-1, pull-up, roll, OEI, takeoff, landing) with optional turbulence.",
			InputSchema: objSchema([]string{"maneuver", "duration_s"}, map[string]any{
				"trim_run_id": strProp("Initial trim RunID"),
				"maneuver":    enumProp([]string{"step", "doublet", "3211", "pull_up", "roll", "oei_cut", "takeoff", "landing", "custom_script"}, "Maneuver profile"),
				"axis":        enumProp([]string{"pitch", "roll", "yaw", "throttle"}, "Excitation axis"),
				"amplitude":   numProp("1", "Normalized input amplitude"),
				"duration_s":  numProp("s", "Simulation duration"),
				"dt_s":        numProp("s", "Integrator time step"),
				"integrator":  enumProp([]string{"rk4", "dopri54", "symplectic"}, "Numerical integrator"),
				"turbulence":  map[string]any{"type": "object", "description": "Dryden/von Karman turbulence config"},
				"fcs_enabled": boolProp("Enable closed-loop FCS"),
				"execution":   execOptsProp(),
			}),
		},
		{
			Name: "mission_analyze_profile", Category: "flight", Risk: RiskCompute,
			Description: "Analyze multi-segment mission profiles (takeoff, climb, cruise, dash, loiter, combat, descent, reserve, landing) and payload-range.",
			InputSchema: objSchema([]string{"segments"}, map[string]any{
				"segments":              map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "object"}},
				"compute_payload_range": boolProp("Also generate full payload-range diagram"),
			}),
		},
		{
			Name: "combat_em_diagram", Category: "flight", Risk: RiskCompute,
			Description: "Compute fighter Energy-Maneuverability Specific Excess Power Ps(M,h,Nz) contours, turn-rate doghouse, and corner velocity.",
			InputSchema: objSchema([]string{"altitude_m_list", "mach_min", "mach_max"}, map[string]any{
				"altitude_m_list":   numArrayProp("m", "Evaluation altitudes"),
				"mach_min":          numProp("1", "Minimum Mach"),
				"mach_max":          numProp("1", "Maximum Mach"),
				"mach_steps":        intProp("Mach grid resolution"),
				"pla":               numProp("1", "Power lever angle (1.0=Mil, 1.2=Max AB)"),
				"nz_max_structural": numProp("g", "Structural load factor ceiling"),
				"fuel_fraction":     numProp("1", "Combat fuel fraction"),
			}),
		},

		// --- 6. Visual Inspection Tools for Multimodal AI (2) ---
		{
			Name: "render_viewport", Category: "visual", Risk: RiskCompute,
			Description: "Render deterministic 3D/orthographic CAD or Aero viewport (3-view, iso, Cp/Cf heatmap, streamlines, Mach cone, slice) as base64 PNG.",
			InputSchema: objSchema([]string{"view"}, map[string]any{
				"view":                 enumProp([]string{"3view_ortho", "iso_front_right", "iso_rear_left", "top", "front", "side", "slice_x", "custom_camera"}, "Camera preset"),
				"width_px":             intProp("Image width in pixels"),
				"height_px":            intProp("Image height in pixels"),
				"overlay":              enumProp([]string{"cad_matte", "wireframe", "cp_heatmap", "cf_heatmap", "streamlines", "vortex_wake", "mach_cone", "internal_structure"}, "Visualization overlay"),
				"colormap":             enumProp([]string{"viridis", "turbo", "coolwarm"}, "Perceptual colormap"),
				"run_id":               strProp("Aero RunID for Cp/Cf/streamline overlays"),
				"slice_x_m":            numProp("m", "Axial slice station for view=slice_x"),
				"show_annotations":     boolProp("Overlay CG/NP/AC/MAC markers and colorbar"),
				"backend":              enumProp([]string{"auto", "software", "vulkan"}, "Render backend"),
				"return_inline_base64": boolProp("Embed image/png content block in MCP response"),
			}),
		},
		{
			Name: "plot_export", Category: "visual", Risk: RiskCompute,
			Description: "Render high-resolution 2D scientific engineering plots (polars, V-n, root-locus, Bode, Ps doghouse, Pareto front) as PNG or SVG.",
			InputSchema: objSchema([]string{"plot_type", "run_ids"}, map[string]any{
				"plot_type":            enumProp([]string{"airfoil_polar", "drag_polar", "spanload", "area_distribution", "vn_envelope", "wingbox_vmt", "root_locus", "bode", "em_doghouse", "payload_range", "pareto_front", "telemetry_strip"}, "Scientific chart type"),
				"run_ids":              strArrayProp("One or more RunIDs to plot/compare"),
				"format":               enumProp([]string{"png", "svg"}, "Output image format"),
				"width_px":             intProp("Plot width in pixels"),
				"height_px":            intProp("Plot height in pixels"),
				"theme":                enumProp([]string{"dark", "light_print"}, "Color theme"),
				"return_inline_base64": boolProp("Return inline image content block"),
			}),
		},

		// --- 7. MDAO & Design Exploration Tools (4) ---
		{
			Name: "optimize_run", Category: "mdao", Risk: RiskCompute,
			Description: "Run single- or multi-objective MDAO optimization (Nelder-Mead, Powell, DE/JADE, NSGA-II, Kriging/RBF EGO) under engineering constraints.",
			InputSchema: objSchema([]string{"algorithm", "variables", "objectives"}, map[string]any{
				"algorithm":              enumProp([]string{"nelder_mead", "powell", "de", "jade", "nsga2", "ego_kriging", "ego_rbf"}, "Optimization algorithm"),
				"variables":              map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "object"}},
				"objectives":             map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "object"}},
				"constraints":            map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
				"fidelity":               enumProp([]string{"l0", "l2_vlm", "hybrid_highspeed"}, "Aero fidelity"),
				"max_evaluations":        intProp("Evaluation budget"),
				"apply_best_as_proposal": boolProp("Propose winning design as an IDE/workspace mutation"),
				"execution":              execOptsProp(),
			}),
		},
		{
			Name: "doe_sample", Category: "mdao", Risk: RiskCompute,
			Description: "Generate and evaluate a Maximin Latin Hypercube or Sobol' Design of Experiments table with optional RBF/Kriging surrogate fit.",
			InputSchema: objSchema([]string{"method", "sample_count", "variables", "metrics"}, map[string]any{
				"method":        enumProp([]string{"lhs_maximin", "sobol"}, "Sampling algorithm"),
				"sample_count":  intProp("Number of design points"),
				"variables":     map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "object"}},
				"metrics":       strArrayProp("Output metrics to record"),
				"fit_surrogate": enumProp([]string{"none", "rbf", "kriging"}, "Optional surrogate model fit"),
				"execution":     execOptsProp(),
			}),
		},
		{
			Name: "sensitivity_analyze", Category: "mdao", Risk: RiskCompute,
			Description: "Compute local finite-difference gradients/elasticities or global Saltelli-Jansen Sobol' S1/ST sensitivity indices.",
			InputSchema: objSchema([]string{"method", "variables", "metrics"}, map[string]any{
				"method":       enumProp([]string{"local_fd", "sobol_global"}, "Sensitivity method"),
				"variables":    map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "object"}},
				"metrics":      strArrayProp("Target engineering metrics"),
				"step_rel":     numProp("1", "Relative perturbation step for local_fd"),
				"sobol_base_n": intProp("Base sample size N for Saltelli N*(D+2) Sobol' matrix"),
				"execution":    execOptsProp(),
			}),
		},
		{
			Name: "pareto_frontier_query", Category: "mdao", Risk: RiskRead,
			Description: "Filter, rank, and extract TOPSIS knee-point designs from a completed multi-objective MDAO RunID.",
			InputSchema: objSchema([]string{"mdao_run_id"}, map[string]any{
				"mdao_run_id": strProp("RunID of a completed NSGA-II or multi-objective run"),
				"filters":     map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
				"weights":     map[string]any{"type": "object", "additionalProperties": numProp("1", "Objective weight")},
				"limit":       intProp("Maximum returned Pareto designs"),
			}),
		},

		// --- 8. Async Job Utilities (2) ---
		{
			Name: "job_status", Category: "jobs", Risk: RiskRead,
			Description: "Query progress, ETA, and final result of an asynchronous compute job_id.",
			InputSchema: objSchema([]string{"job_id"}, map[string]any{
				"job_id":         strProp("JobHandle identifier"),
				"include_result": boolProp("Include full result payload when completed"),
			}),
		},
		{
			Name: "job_cancel", Category: "jobs", Risk: RiskMutate,
			Description: "Cooperatively cancel an in-flight async compute job and save any MDAO checkpoint.",
			InputSchema: objSchema([]string{"job_id"}, map[string]any{
				"job_id": strProp("JobHandle identifier to cancel"),
			}),
		},

		// --- 9. Production Blueprints, TDP & Maximum-Depth Data Export (8) ---
		{
			Name: "blueprint_validate_dfm", Category: "blueprint", Risk: RiskCompute,
			Description: "Run the 24-rule Design-for-Manufacturability (DFM-001..024) release gate prior to shop-floor blueprint generation.",
			InputSchema: objSchema(nil, map[string]any{
				"revision_id":           strProp("Optional RevisionID"),
				"strict_release_gate":   boolProp("Fail on any blocking DFM violation"),
				"min_te_thickness_m":    numProp("m", "Minimum machinable trailing-edge thickness"),
				"max_ply_dropoff_slope": numProp("1", "Maximum composite ply drop-off ramp ratio"),
			}),
		},
		{
			Name: "blueprint_export_tdp", Category: "blueprint", Risk: RiskExternal,
			Description: "Export a deterministic, SHA-256-signed MIL-DTL-31000B Technical Data Package (.zip) with all 7 sheet sets, STEP AP242+PMI, 1:1 CNC DXFs, ply-book, BOM, and CMM pack.",
			InputSchema: objSchema([]string{"output_path"}, map[string]any{
				"output_path":      strProp("Destination .zip path"),
				"sheet_format":     enumProp([]string{"iso_a0", "iso_a1", "iso_a2", "iso_a3", "ansi_c", "ansi_d", "ansi_e"}, "Drawing sheet size"),
				"projection":       enumProp([]string{"third_angle", "first_angle"}, "Orthographic projection standard"),
				"units_drawing":    enumProp([]string{"mm", "in"}, "Primary drawing display units"),
				"include_run_ids":  strArrayProp("Certification analysis RunIDs to bundle"),
				"require_dfm_pass": boolProp("Hard-block export if DFM gate fails"),
				"execution":        execOptsProp(),
			}),
		},
		{
			Name: "blueprint_export_sheet", Category: "blueprint", Risk: RiskExternal,
			Description: "Export specific ASME Y14.5-2018 production drawing sheet sets (GA, Lofting OML, Primary Structure, 1:1 Fabrication, Ply-Book, Kinematics/ICDs, Systems).",
			InputSchema: objSchema([]string{"sheet_set", "format", "output_path"}, map[string]any{
				"sheet_set":             enumProp([]string{"ga", "lofting_oml", "primary_structure", "fabrication_1to1", "composite_plybook", "kinematics_icd", "systems_routing"}, "Production sheet set"),
				"part_ids":              strArrayProp("Optional part filter"),
				"format":                enumProp([]string{"pdf_a1b", "dxf_r2018", "svg", "png_preview"}, "Vector/raster output format"),
				"sheet_format":          enumProp([]string{"iso_a0", "iso_a1", "iso_a2", "iso_a3", "ansi_c", "ansi_d", "ansi_e"}, "Sheet size"),
				"output_path":           strProp("Destination path"),
				"return_preview_base64": boolProp("Return inline PNG preview"),
			}),
		},
		{
			Name: "blueprint_export_cnc_dxf", Category: "blueprint", Risk: RiskExternal,
			Description: "Export 1:1 unfolded CNC flat-pattern DXF R2018 files with bend allowances, reliefs, 3-2-1 tooling pins, and nested sheet layouts.",
			InputSchema: objSchema([]string{"output_dir"}, map[string]any{
				"output_dir":     strProp("Destination directory for DXF files"),
				"part_ids":       strArrayProp("Optional subset of parts"),
				"kerf_mm":        numProp("mm", "Cutting kerf width"),
				"sheet_stock_mm": numArrayProp("mm", "Stock sheet dimensions [length_mm, width_mm]"),
				"nest_sheets":    boolProp("Run 2D nesting onto stock sheets"),
			}),
		},
		{
			Name: "blueprint_export_step_pmi", Category: "blueprint", Risk: RiskExternal,
			Description: "Export exact trimmed NURBS B-Rep CAD assembly in STEP AP242 Ed.3 (ISO 10303-242) with embedded semantic PMI.",
			InputSchema: objSchema([]string{"output_path"}, map[string]any{
				"output_path":                      strProp("Destination .stp/.step file"),
				"include_internal_structure":       boolProp("Include spars, ribs, and bulkheads"),
				"include_pmi":                      boolProp("Embed semantic GD&T and datum PMI"),
				"include_wind_tunnel_sting_cavity": boolProp("Generate wind-tunnel sting-mount cavity"),
			}),
		},
		{
			Name: "blueprint_export_bom", Category: "blueprint", Risk: RiskExternal,
			Description: "Export indented multi-level production Bill of Materials and load-driven AN/MS/NAS/Hi-Lok Fastener Schedule.",
			InputSchema: objSchema([]string{"format", "output_path"}, map[string]any{
				"format":                    enumProp([]string{"csv", "json", "pdf"}, "Output format"),
				"include_fastener_schedule": boolProp("Include fastener grip-length and torque schedule"),
				"output_path":               strProp("Destination file path"),
			}),
		},
		{
			Name: "blueprint_export_cmm", Category: "blueprint", Risk: RiskExternal,
			Description: "Export Coordinate Measuring Machine (CMM) & Laser-Tracker QA inspection point clouds with profile tolerance bands (QIF 3.0 / DMIS / CSV).",
			InputSchema: objSchema([]string{"format", "output_path"}, map[string]any{
				"format":              enumProp([]string{"qif", "dmis", "csv"}, "QA metrology format"),
				"point_spacing_m":     numProp("m", "Nominal OML inspection point spacing"),
				"include_datum_bores": boolProp("Include hinge-line and 3-2-1 datum bore targets"),
				"output_path":         strProp("Destination file path"),
			}),
		},
		{
			Name: "data_export_dataset", Category: "blueprint", Risk: RiskExternal,
			Description: "Export maximum-depth raw engineering datasets (3D Cp/Cf fields, spanloads, AeroDB tensors, A/B/C/D matrices, propulsion stations, wingbox MoS, trajectories) to Parquet/CSV/JSON/MATLAB/VTK/JSBSim/DATCOM.",
			InputSchema: objSchema([]string{"run_id", "format", "output_path"}, map[string]any{
				"run_id":      strProp("RunID whose raw dataset will be exported"),
				"dataset":     enumProp([]string{"surface_field", "spanload", "aerodb_tensor", "state_space_abcd", "propulsion_stations", "wingbox_mos", "flutter_vgw", "trajectory", "pareto_archive", "all_run_data"}, "Dataset slice"),
				"format":      enumProp([]string{"parquet", "csv", "json", "matlab_mat", "vtk_vtu", "aerodb_bin", "jsbsim_xml", "datcom"}, "Export file format"),
				"output_path": strProp("Destination file path"),
			}),
		},

		// --- 10. Military Radar, LO Stealth RCS, IR & BVR Engagement Tools (6) ---
		{
			Name: "stealth_rcs_sweep", Category: "radar", Risk: RiskCompute,
			Description: "Run Physical Optics + Shooting-and-Bouncing-Rays (PO+SBR) 360-deg azimuth monostatic RCS sweep with RAM coating and sector dBsm budgets.",
			InputSchema: objSchema(nil, map[string]any{
				"band":           enumProp([]string{"VHF", "UHF", "L", "S", "C", "X", "Ku", "Ka"}, "Radar frequency band (default X = 10 GHz)"),
				"freq_hz":        numProp("Hz", "Explicit radar frequency override"),
				"sweep_step_deg": numProp("deg", "Azimuth sweep resolution (default 5 deg)"),
				"apply_ram":      boolProp("Apply multi-layer magnetic RAM stack (default true for stealth fighters)"),
			}),
		},
		{
			Name: "stealth_planform_audit", Category: "radar", Risk: RiskCompute,
			Description: "Audit low-observable planform edge alignment, canted twin-tail corner-reflector risk, and serpentine S-duct intake compressor LOS blockage.",
			InputSchema: objSchema(nil, map[string]any{
				"freq_hz": numProp("Hz", "Reference radar frequency (default 10 GHz)"),
			}),
		},
		{
			Name: "stealth_ir_signature", Category: "radar", Risk: RiskCompute,
			Description: "Compute MWIR (3-5 um) and LWIR (8-12 um) infrared radiant intensity (aerodynamic skin heating + nozzle plume) and IRST detection range.",
			InputSchema: objSchema(nil, map[string]any{
				"mach":       numProp("1", "Flight Mach number (default 0.90)"),
				"altitude_m": numProp("m", "Flight altitude (default 10000 m)"),
				"pla":        numProp("1", "Throttle PLA (1.0=Mil, 1.2=Max AB)"),
			}),
		},
		{
			Name: "radar_aesa_configure", Category: "radar", Risk: RiskCompute,
			Description: "Size nose radome aperture and compute AESA fire-control radar derived metrics (T/R modules, aperture gain, beamwidth, LPI ERP).",
			InputSchema: objSchema(nil, map[string]any{
				"generation":       enumProp([]string{"5th_gen_aesa", "4th_gen_msa"}, "Fire-control radar class"),
				"freq_hz":          numProp("Hz", "Operating center frequency (default 10 GHz)"),
				"bulkhead_frac":    numProp("1", "Nose radome bulkhead length fraction"),
				"wall_clearance_m": numProp("m", "Radome wall clearance"),
			}),
		},
		{
			Name: "radar_detection_envelope", Category: "radar", Risk: RiskCompute,
			Description: "Compute AESA radar detection range envelope and RWR intercept distance vs target RCS, altitude, and Swerling fluctuation model.",
			InputSchema: objSchema(nil, map[string]any{
				"target_rcs_dbsm": numProp("dBsm", "Target radar cross-section in dBsm (default 0 dBsm = 1 m^2)"),
				"altitude_m":      numProp("m", "Engagement altitude (default 10000 m)"),
				"generation":      enumProp([]string{"5th_gen_aesa", "4th_gen_msa"}, "Ownship radar class"),
			}),
		},
		{
			Name: "radar_bvr_engagement", Category: "radar", Risk: RiskCompute,
			Description: "Simulate BVR First-Look / First-Shot engagement duels against reference 4th-gen/5th-gen/SAM threat library including self-screen ECM burn-through.",
			InputSchema: objSchema(nil, map[string]any{
				"band":       enumProp([]string{"L", "S", "C", "X", "Ku"}, "Engagement radar band (default X)"),
				"altitude_m": numProp("m", "Combat altitude (default 10000 m)"),
				"mach":       numProp("1", "Combat Mach (default 0.90)"),
				"apply_ram":  boolProp("Apply LO RAM coating stack on ownship"),
			}),
		},

		// --- 11. App-Debugging & Deep Introspection Tools (5) ---
		{
			Name: "ide_debug_state", Category: "debug", Risk: RiskRead,
			Description: "Query live running Aperture Gio IDE state over Unix socket IPC (mode, aircraft, revision, camera, FrameMetrics, open panels, runtime memory, goroutines, recent errors), falling back gracefully to headless state.",
			InputSchema: objSchema(nil, map[string]any{
				"socket_path":           strProp("Optional explicit Aperture IDE Unix socket path (auto-discovered if omitted)"),
				"include_runtime":       boolProp("Include Go runtime memory and goroutine telemetry (default true)"),
				"include_recent_errors": boolProp("Include recent IDE error log entries (default true)"),
			}),
		},
		{
			Name: "ide_debug_control", Category: "debug", Risk: RiskMutate,
			Description: "Drive the live running Aperture Gio IDE over IPC (switch mode/aircraft, select component, set shading/camera preset, toggle theme/units/mach-cone/slice, trigger 6-DOF maneuver).",
			InputSchema: objSchema(nil, map[string]any{
				"socket_path":      strProp("Optional explicit Aperture IDE Unix socket path"),
				"mode":             enumProp([]string{"cad", "aero", "struct", "flight", "blueprint", "mcp", "radar", "evo"}, "Target IDE workspace mode"),
				"aircraft":         enumProp([]string{"c172", "b747", "f16", "hale", "5thgen", "arrow-x1"}, "Reference aircraft to load"),
				"select_component": strProp("Component ID to select in the scene tree"),
				"shading":          enumProp([]string{"matte", "wire", "cp", "rcs", "xray", "pathtrace"}, "3D viewport shading mode"),
				"camera_preset":    enumProp([]string{"iso", "top", "front", "side", "fit"}, "3D viewport camera preset"),
				"toggle_theme":     boolProp("Toggle dark/light IDE theme"),
				"cycle_units":      boolProp("Cycle display units (SI/imperial)"),
				"trigger_maneuver": enumProp([]string{"reset", "doublet", "pullup", "roll"}, "Trigger live 6-DOF flight maneuver"),
				"toggle_mach_cone": boolProp("Toggle supersonic Mach cone overlay"),
				"toggle_slice":     boolProp("Toggle axial cross-section slice overlay"),
			}),
		},
		{
			Name: "ide_debug_screenshot", Category: "debug", Risk: RiskRead,
			Description: "Capture a live PNG screenshot of the running Aperture IDE viewport/window/sheet/plot over IPC (or headless software render fallback), returning multimodal image/png base64 and SHA-256 metadata.",
			InputSchema: objSchema(nil, map[string]any{
				"socket_path":          strProp("Optional explicit Aperture IDE Unix socket path"),
				"target":               enumProp([]string{"viewport", "window", "sheet", "plot"}, "Capture target (default viewport)"),
				"view":                 enumProp([]string{"iso", "top", "front", "side", "3view_ortho"}, "Camera preset for headless fallback"),
				"width_px":             intProp("Image width in pixels (default 640)"),
				"height_px":            intProp("Image height in pixels (default 400)"),
				"return_inline_base64": boolProp("Return inline image/png content block (default true)"),
			}),
		},
		{
			Name: "debug_physics_trace", Category: "debug", Risk: RiskCompute,
			Description: "Run a deep diagnostic trace on any Aperture physics/CAD/manufacturing subsystem, scanning outputs for NaN/Inf, checking mesh watertightness, Euler characteristic, solver residuals, condition numbers, and elapsed microseconds.",
			InputSchema: objSchema([]string{"subsystem"}, map[string]any{
				"subsystem":  enumProp([]string{"geom", "aero_l0", "aero_l1", "aero_l2", "aero_l3", "highspeed", "prop", "structures", "flight_6dof", "radar_rcs", "blueprint_dfm"}, "Target Aperture subsystem to trace"),
				"mach":       numProp("1", "Optional evaluation Mach number"),
				"alpha_deg":  numProp("deg", "Optional evaluation angle of attack"),
				"altitude_m": numProp("m", "Optional evaluation geometric altitude"),
			}),
		},
		{
			Name: "debug_self_check", Category: "debug", Risk: RiskCompute,
			Description: "Run a fast end-to-end health diagnostic across all 5 reference aircraft (C172, B747, F-16, HALE, 5th-Gen) and runtime environment (colab CLI, IDE IPC socket), returning a structured pass/fail health matrix.",
			InputSchema: objSchema(nil, map[string]any{
				"include_tdp":     boolProp("Include coupled MIL-DTL-31000B TDP export verification (default true)"),
				"include_radar":   boolProp("Include PO+SBR Radar/RCS sweep verification (default true)"),
				"aircraft_filter": strArrayProp("Optional subset of reference aircraft IDs (c172, b747, f16, hale, 5thgen)"),
			}),
		},
		{
			Name: "ide_human_interact", Category: "debug", Risk: RiskMutate,
			Description: "Human-Interaction MCP Mode: inject real mouse/scroll/drag/marquee/gizmo/keyboard/tab/shading actions through Aperture's live desktop viewport input pipeline (requires aperture-mcp --human-mode or human_mode: true AND aperture --allow-human-mcp), returning camera/selection/geometry deltas, Vulkan frame timing, post-action screenshot, and full mechanical/specific/fuel/battery energies and physics telemetry.",
			InputSchema: objSchema(nil, map[string]any{
				"human_mode":  boolProp("Explicit opt-in flag when aperture-mcp was not launched with --human-mode"),
				"socket_path": strProp("Optional explicit Aperture IDE Unix socket path (auto-discovered if omitted)"),
				"action":      enumProp([]string{"click", "orbit_drag", "pan_drag", "scroll_zoom", "marquee_select", "gizmo_drag", "key", "switch_tab", "set_shading", "set_ref"}, "Single human action to execute (alternative to actions array)"),
				"actions": map[string]any{
					"type":        "array",
					"description": "Ordered batch of human actions (max 64 steps)",
					"items": objSchema([]string{"action"}, map[string]any{
						"action":     enumProp([]string{"click", "orbit_drag", "pan_drag", "scroll_zoom", "marquee_select", "gizmo_drag", "key", "switch_tab", "set_shading", "set_ref"}, "Action type"),
						"x":          numProp("px", "Click X coordinate (normalized [0..1] or viewport pixels)"),
						"y":          numProp("px", "Click Y coordinate (normalized [0..1] or viewport pixels)"),
						"x0":         numProp("px", "Drag/marquee start X coordinate"),
						"y0":         numProp("px", "Drag/marquee start Y coordinate"),
						"x1":         numProp("px", "Drag/marquee end X coordinate"),
						"y1":         numProp("px", "Drag/marquee end Y coordinate"),
						"steps":      intProp("Number of incremental drag steps (default 10, max 200)"),
						"normalized": boolProp("Interpret x/y/x0/y0/x1/y1 as normalized [0..1] coordinates"),
						"scroll_y":   numProp("px", "Mouse wheel scroll delta (negative zooms in, positive zooms out)"),
						"axis":       enumProp([]string{"X", "Y", "Z"}, "3D gizmo drag axis"),
						"dx_px":      numProp("px", "Gizmo drag horizontal pixel delta"),
						"dy_px":      numProp("px", "Gizmo drag vertical pixel delta"),
						"shift":      boolProp("Hold Shift for 0.2x fine gizmo precision"),
						"key":        enumProp([]string{"Delete", "Backspace", "Ctrl+Z", "Ctrl+Y", "Esc", "F", "X", "W"}, "Keyboard shortcut to press"),
						"tab":        enumProp([]string{"cad", "aero", "prop", "struct", "radar", "fly", "evo", "blueprint", "plm"}, "Target workspace tab for switch_tab"),
						"shading":    enumProp([]string{"matte", "solid", "wire", "cp", "rcs", "xray"}, "Target shading mode for set_shading"),
						"ref":        enumProp([]string{"blank", "c172", "b747", "f16", "hale", "5thgen", "arrow-x1"}, "Target reference aircraft for set_ref"),
					}),
				},
				"x":                  numProp("px", "Click X coordinate (normalized [0..1] or viewport pixels)"),
				"y":                  numProp("px", "Click Y coordinate (normalized [0..1] or viewport pixels)"),
				"x0":                 numProp("px", "Drag/marquee start X coordinate"),
				"y0":                 numProp("px", "Drag/marquee start Y coordinate"),
				"x1":                 numProp("px", "Drag/marquee end X coordinate"),
				"y1":                 numProp("px", "Drag/marquee end Y coordinate"),
				"steps":              intProp("Number of incremental drag steps (default 10, max 200)"),
				"normalized":         boolProp("Interpret x/y/x0/y0/x1/y1 as normalized [0..1] coordinates"),
				"scroll_y":           numProp("px", "Mouse wheel scroll delta (negative zooms in, positive zooms out)"),
				"axis":               enumProp([]string{"X", "Y", "Z"}, "3D gizmo drag axis"),
				"dx_px":              numProp("px", "Gizmo drag horizontal pixel delta"),
				"dy_px":              numProp("px", "Gizmo drag vertical pixel delta"),
				"shift":              boolProp("Hold Shift for 0.2x fine gizmo precision"),
				"key":                enumProp([]string{"Delete", "Backspace", "Ctrl+Z", "Ctrl+Y", "Esc", "F", "X", "W"}, "Keyboard shortcut to press"),
				"tab":                enumProp([]string{"cad", "aero", "prop", "struct", "radar", "fly", "evo", "blueprint", "plm"}, "Target workspace tab for switch_tab"),
				"shading":            enumProp([]string{"matte", "solid", "wire", "cp", "rcs", "xray"}, "Target shading mode for set_shading"),
				"ref":                enumProp([]string{"blank", "c172", "b747", "f16", "hale", "5thgen", "arrow-x1"}, "Target reference aircraft for set_ref"),
				"capture_screenshot": boolProp("Capture and save a post-action PNG screenshot with non-blank pixel variance check"),
				"screenshot_path":    strProp("Optional PNG output path confined inside os.TempDir() (no '..' traversal or symlinks escaping os.TempDir())"),
				"width":              intProp("Optional viewport width in pixels (max 2560)"),
				"height":             intProp("Optional viewport height in pixels (max 2560)"),
			}),
		},
		{
			Name: "ide_human_usability_audit", Category: "debug", Risk: RiskMutate,
			Description: "Human-Interaction MCP Usability Audit: runs 7 scripted human playtest checks against the live Aperture desktop IDE plus 4 automated kernel/CAD QA gates (blank_empty_check, delete_all_zero_ghost_check, catalog_spawn_all_categories_check, blueprint_lossless_svg_check), returning an 11-check PASS/FAIL scorecard, energies & physics telemetry, and saved PNG paths.",
			InputSchema: objSchema(nil, map[string]any{
				"human_mode":  boolProp("Explicit opt-in flag when aperture-mcp was not launched with --human-mode"),
				"socket_path": strProp("Optional explicit Aperture IDE Unix socket path (auto-discovered if omitted)"),
				"output_dir":  strProp("Safe directory for audit PNG screenshots (default /tmp/aperture-human-audit)"),
				"ref":         enumProp([]string{"blank", "c172", "b747", "f16", "hale", "5thgen", "arrow-x1"}, "Optional reference aircraft to load before running audit"),
				"width":       intProp("Optional audit viewport width in pixels (max 2560)"),
				"height":      intProp("Optional audit viewport height in pixels (max 2560)"),
			}),
		},

		// --- 12. GPU Generative Part Evolution & SIMP Topology Tools (4) ---
		{
			Name: "evo_probe_hardware", Category: "evo", Risk: RiskRead,
			Description: "Probe local GPU compute hardware (Vulkan/ROCm/CUDA/Metal), google-colab-cli availability, and return deterministic compute routing recommendation.",
			InputSchema: objSchema(nil, map[string]any{
				"workload_score": intProp("Optional estimated workload score for routing preview"),
			}),
		},
		{
			Name: "evo_run_part_evolution", Category: "evo", Risk: RiskCompute,
			Description: "Run multi-objective NSGA-II + optional 5-MLP neural-ensemble surrogate evolution for aircraft parts (airfoil_cst, wing_planform, stealth_tail, sduct_nozzle) on CPU, local GPU, or Colab GPU.",
			InputSchema: objSchema([]string{"part"}, map[string]any{
				"part":          enumProp([]string{"airfoil_cst", "wing_planform", "stealth_tail", "sduct_nozzle"}, "Target aircraft subsystem to evolve"),
				"backend":       enumProp([]string{"auto", "cpu", "local_gpu", "colab_gpu"}, "Compute backend selection (default auto)"),
				"colab_gpu":     enumProp([]string{"T4", "L4", "G4", "A100", "H100"}, "Colab GPU accelerator when offloading"),
				"use_surrogate": boolProp("Enable online 5-MLP neural-ensemble surrogate screening (default true)"),
				"population":    intProp("NSGA-II population size (default 16)"),
				"generations":   intProp("Number of evolutionary generations (default 8)"),
				"seed":          intProp("Deterministic RNG seed (default 42)"),
				"flight_mach":   numProp("1", "Design point Mach number"),
				"altitude_m":    numProp("m", "Design point geometric altitude"),
				"alpha_deg":     numProp("deg", "Design point angle of attack"),
			}),
		},
		{
			Name: "evo_topology_optimize_rib", Category: "evo", Risk: RiskCompute,
			Description: "Run 2D Q4 FEM SIMP structural topology optimization with optional TPMS Gyroid lattice infill and extract closed 2D CNC lightening-hole contours.",
			InputSchema: objSchema(nil, map[string]any{
				"load_case":     enumProp([]string{"wing_rib", "cantilever", "mbb"}, "Structural load case (default wing_rib)"),
				"nx":            intProp("Finite element mesh count along X (default 24)"),
				"ny":            intProp("Finite element mesh count along Y (default 10)"),
				"volume_frac":   numProp("1", "Target solid volume fraction in (0.15, 0.85) (default 0.45)"),
				"max_iter":      intProp("Maximum Optimality Criteria iterations (default 30)"),
				"gyroid_infill": boolProp("Apply TPMS Gyroid lattice infill mask to intermediate density zones"),
			}),
		},
		{
			Name: "evo_apply_candidate", Category: "evo", Risk: RiskMutate,
			Description: "Apply an evolved candidate's part genome to the active AircraftModel via an atomic undoable model.Command, returning the new RevisionID and diff summary.",
			InputSchema: objSchema([]string{"part", "genome"}, map[string]any{
				"part":         enumProp([]string{"airfoil_cst", "wing_planform", "stealth_tail", "sduct_nozzle"}, "Target part kind"),
				"candidate_id": strProp("Optional candidate identifier"),
				"genome":       numArrayProp("1", "Evolved candidate gene vector"),
				"rationale":    strProp("Engineering rationale for applying evolved candidate"),
			}),
		},

		// --- 13. Competitor-Parity Aeroelastic, Thermal, Sizing, ISAR & Airfoil Lab Tools (5) ---
		{
			Name: "comp_aeroelastic_fsi", Category: "aerocomp", Risk: RiskCompute,
			Description: "Run coupled 2-way static aeroelastic FSI (L2 VLM <-> swept wingbox beam), inverse Jig-Twist design, aileron control effectiveness, and divergence q/qD screening.",
			InputSchema: objSchema(nil, map[string]any{
				"mach":             numProp("1", "Freestream Mach number (default 0.75)"),
				"alpha_deg":        numProp("deg", "Angle of attack (default 3.0 deg)"),
				"altitude_m":       numProp("m", "Geometric altitude (default 6000 m)"),
				"dynamic_q_pa":     numProp("Pa", "Optional explicit dynamic pressure override"),
				"aileron_defl_deg": numProp("deg", "Aileron deflection for control effectiveness check (default 5.0 deg)"),
			}),
		},
		{
			Name: "comp_thermal_soak", Category: "aerocomp", Risk: RiskCompute,
			Description: "Compute supersonic/hypersonic aerodynamic heating (recovery Tr, convective hc, radiative equilibrium Teq, thermal stress) and screen Al/CFRP/Ti/Inconel/CMC materials across airframe zones.",
			InputSchema: objSchema([]string{"mach", "altitude_m"}, map[string]any{
				"mach":       numProp("1", "Flight Mach number"),
				"altitude_m": numProp("m", "Flight altitude"),
				"turbulent":  boolProp("Assume turbulent boundary layer (default true)"),
			}),
		},
		{
			Name: "comp_sizing_constraints", Category: "aerocomp", Risk: RiskCompute,
			Description: "Generate Raymer/SUAVE T/W vs W/S constraint diagram (stall, takeoff, landing, cruise, combat turn, climb Ps, ceiling, dash), optimal (W/S*, T/W*), and active aircraft design-point margins.",
			InputSchema: objSchema(nil, map[string]any{
				"propulsion":      enumProp([]string{"piston_prop", "turboprop", "turbofan_high_bpr", "turbofan_low_bpr", "turbojet"}, "Propulsion thrust-lapse model"),
				"v_stall_m_s":     numProp("m/s", "Maximum stall speed at sea level"),
				"takeoff_field_m": numProp("m", "Balanced takeoff field length"),
				"cruise_mach":     numProp("1", "Design cruise Mach number"),
				"cruise_alt_m":    numProp("m", "Design cruise altitude"),
				"turn_nz":         numProp("g", "Optional sustained combat turn load factor"),
			}),
		},
		{
			Name: "comp_isar_image", Category: "aerocomp", Risk: RiskCompute,
			Description: "Synthesize coherent 2D Range-Doppler ISAR radar scatterer image directly on the active aircraft mesh BVH and extract top-K 3D CAD scattering centers with ComponentHint.",
			InputSchema: objSchema(nil, map[string]any{
				"center_freq_hz": numProp("Hz", "Center radar carrier frequency (default 10 GHz)"),
				"bandwidth_hz":   numProp("Hz", "Synthetic sweep bandwidth (default 1.5 GHz)"),
				"center_az_deg":  numProp("deg", "Center look azimuth angle (default 0 deg nose-on)"),
				"el_deg":         numProp("deg", "Look elevation angle (default 0 deg)"),
				"aperture_deg":   numProp("deg", "Synthetic angular aperture (default 8 deg)"),
				"n_freq":         intProp("Frequency samples (default 32)"),
				"n_aspect":       intProp("Aspect samples (default 32)"),
				"top_k":          intProp("Number of brightest scattering centers to extract (default 6)"),
			}),
		},
		{
			Name: "comp_airfoil_lab", Category: "aerocomp", Risk: RiskCompute,
			Description: "Run concurrent multi-airfoil 2D viscous comparison via L1 solver ((L/D)max, Cl_max, Cd_min, laminar bucket, x_tr/c) with optional Froude-Rankine/Conway actuator-disk propwash.",
			InputSchema: objSchema([]string{"airfoils"}, map[string]any{
				"airfoils":         strArrayProp("List of NACA airfoil codes (e.g. [\"0012\", \"2412\", \"4412\"])"),
				"reynolds":         numProp("1", "Chord Reynolds number (default 3e6)"),
				"mach":             numProp("1", "Freestream Mach number (default 0.20)"),
				"alpha_deg":        numArrayProp("deg", "Angles of attack sweep"),
				"include_propwash": boolProp("Also evaluate Froude-Rankine/Conway actuator-disk propwash sample"),
			}),
		},

		// --- 14. Aerospace PBR Materials, Livery & Custom Logo Decals (5) ---
		{
			Name: "material_catalog", Category: "livery", Risk: RiskRead,
			Description: "List all 12 aerospace structural & coating PBR materials (AMS spec, AMS-STD-595 code, density, Young's modulus, yield strength, max temp K, RAM class, and PBR albedo/metallic/roughness).",
			InputSchema: objSchema(nil, map[string]any{}),
		},
		{
			Name: "materials_catalog_search_and_import", Category: "livery", Risk: RiskMutate,
			Description: "Search, inspect, import (MatML 3.1 XML, FreeCAD .FCMat INI, CSV, JSON), or export Aperture's 300+ verified aerospace & engineering material catalog (MIL-HDBK-5J/MMPDS, CMH-17/NCAMP, NIST MDR, NASA MAPTIS).",
			InputSchema: objSchema(nil, map[string]any{
				"action":            enumProp([]string{"search", "get", "import", "export", "stats"}, "Catalog action (default: search)"),
				"query":             strProp("Free-text search across material ID, name, standard, source, or notes"),
				"category":          enumProp([]string{"all", "aluminum", "titanium", "superalloy", "steel", "composite", "core", "ceramic_tps", "ram_stealth", "polymer_elastomer", "copper_refractory", "fastener_bearing", "custom"}, "Material family filter"),
				"min_temp_k":        numProp("K", "Minimum max service temperature filter"),
				"max_density_kg_m3": numProp("kg/m^3", "Maximum density filter"),
				"eval_temp_k":       numProp("K", "Optional temperature for derated strength evaluation on get"),
				"limit":             intProp("Maximum number of results to return (default 25)"),
				"material_id":       strProp("Exact material ID for action=get (e.g. al_7075_t6, ti_6al_4v_annealed, cfrp_im7_8552_ud)"),
				"format":            enumProp([]string{"auto", "json", "csv", "matml", "fcmat"}, "Payload format for action=import or action=export"),
				"content":           strProp("Inline MatML/FCMat/CSV/JSON payload for action=import (bounded <= 8 MiB)"),
				"path":              strProp("Local file path for action=import (bounded <= 8 MiB, no path traversal)"),
			}),
		},
		{
			Name: "material_assign", Category: "livery", Risk: RiskMutate,
			Description: "Assign an aerospace material ID from pkg/materials to a component role (fuselage, main_wing, vstab, hstab, canopy, radome) on the active aircraft livery.",
			InputSchema: objSchema([]string{"role", "material_id"}, map[string]any{
				"role":        enumProp([]string{"fuselage", "main_wing", "vstab", "hstab", "canopy", "radome"}, "Target aircraft component role"),
				"material_id": strProp("Material identifier from material_catalog (e.g. al_7075_t6, have_glass_v_ram, cfrp_im7_8552)"),
			}),
		},
		{
			Name: "livery_apply_preset", Category: "livery", Risk: RiskMutate,
			Description: "Apply one of the 6 built-in aerospace livery presets (have_glass_v, compass_ghost, raptor_metallic, nasa_flight_test, factory_primer, commercial_airline) with optional tail number and squadron/airline name.",
			InputSchema: objSchema([]string{"preset_id"}, map[string]any{
				"preset_id":     enumProp([]string{"have_glass_v", "compass_ghost", "raptor_metallic", "nasa_flight_test", "factory_primer", "commercial_airline"}, "Built-in livery preset identifier"),
				"tail_number":   strProp("Optional custom tail serial / registration number (e.g. AF 26-001)"),
				"squadron_name": strProp("Optional custom squadron or airline name"),
			}),
		},
		{
			Name: "livery_add_logo_decal", Category: "livery", Risk: RiskMutate,
			Description: "Add a procedural tactical/airline marking or custom PNG logo decal onto fuselage_side, wing_upper, wing_lower, or tail_fin for 3D PBR rendering.",
			InputSchema: objSchema([]string{"kind", "surface"}, map[string]any{
				"kind":         enumProp([]string{"star_and_bars_lowvis", "star_and_bars_hivis", "roundel_tactical", "tail_chevron", "danger_intake", "tail_serial", "airline_stripe", "custom_png_logo"}, "Decal marking type or custom_png_logo"),
				"surface":      enumProp([]string{"fuselage_side", "wing_upper", "wing_lower", "tail_fin"}, "Target 3D projection surface"),
				"id":           strProp("Optional unique decal identifier"),
				"anchor_cad_m": vec3Prop("m", "Optional 3D anchor position in CAD frame [X,Y,Z]"),
				"width_m":      numProp("m", "Decal width in meters (default 1.0)"),
				"height_m":     numProp("m", "Decal height in meters (default 0.6)"),
				"rotation_deg": numProp("deg", "In-plane rotation angle (deg)"),
				"mirror_lr":    boolProp("Mirror decal symmetrically on port/starboard sides (default true)"),
				"opacity":      numProp("1", "Decal opacity in [0,1] (default 0.95)"),
				"text":         strProp("Optional text for tail_serial marking"),
				"png_base64":   strProp("Base64-encoded PNG image for kind=custom_png_logo"),
				"png_path":     strProp("Local filesystem path to PNG image for kind=custom_png_logo"),
			}),
		},

		// --- 15. Blank-Scratch Modeling, Kinematics, MMPDS Allowables & PLM (8) ---
		{
			Name: "aircraft_new_blank", Category: "modeling", Risk: RiskMutate,
			Description: "Create a clean, minimal blank starter aircraft from scratch (1 starter fuselage + 1 symmetric starter wing) via pkg/kinematics and initialize its default moving-parts rig.",
			InputSchema: objSchema(nil, map[string]any{
				"name":      strProp("Aircraft name (default 'Untitled Aircraft')"),
				"class":     enumProp([]string{"fighter", "airliner", "ga", "uav"}, "Aircraft classification for starter proportions (default ga)"),
				"rationale": strProp("Optional commit rationale"),
			}),
		},
		{
			Name: "kinematics_list", Category: "kinematics", Risk: RiskRead,
			Description: "List all moving parts on the active aircraft's kinematics rig, including hinge origins, hinge axes, travel limits, current deflections/deployments, and live aerodynamic/RCS physics deltas.",
			InputSchema: objSchema(nil, map[string]any{}),
		},
		{
			Name: "kinematics_upsert_part", Category: "kinematics", Risk: RiskMutate,
			Description: "Create or update an articulated moving part (flap, aileron, elevator, elevon, flaperon, rudder, slat, speedbrake, landing_gear, weapons_bay_door, canopy, tvc_nozzle, swing_wing, prop_rotor) on the active kinematics rig.",
			InputSchema: objSchema([]string{"id", "kind"}, map[string]any{
				"id":              strProp("Unique moving-part identifier"),
				"name":            strProp("Human-readable part name"),
				"kind":            enumProp([]string{"aileron", "elevator", "elevon", "flaperon", "rudder", "flap", "slat", "speedbrake", "landing_gear", "weapons_bay_door", "canopy", "tvc_nozzle", "swing_wing", "prop_rotor"}, "Moving-part kinematic kind"),
				"parent_comp_id":  strProp("Parent wing or fuselage component ID"),
				"hinge_origin_m":  vec3Prop("m", "Hinge pivot origin in CAD frame [X,Y,Z]"),
				"hinge_axis":      vec3Prop("1", "Unit hinge rotation axis in CAD frame [X,Y,Z]"),
				"span_start_frac": numProp("1", "Normalized inboard span start fraction [0..1]"),
				"span_end_frac":   numProp("1", "Normalized outboard span end fraction [0..1]"),
				"chord_frac":      numProp("1", "Control surface chord fraction [0..1]"),
				"min_angle_deg":   numProp("deg", "Minimum deflection angle (deg)"),
				"max_angle_deg":   numProp("deg", "Maximum deflection angle (deg)"),
				"default_deg":     numProp("deg", "Default neutral angle (deg)"),
				"rate_deg_per_s":  numProp("deg/s", "Actuator slew rate (deg/s)"),
				"symmetric":       boolProp("Mirror part symmetrically across Y=0"),
				"anti_sym":        boolProp("Deflect opposite on port/starboard (e.g. ailerons)"),
				"dimensions_m":    numArrayProp("m", "Mechanism dimensions [L, W, H/T] or gear [strutL, wheelR, tireW]"),
			}),
		},
		{
			Name: "kinematics_set_deflection", Category: "kinematics", Risk: RiskMutate,
			Description: "Set live deflection (deg) or normalized deployment [0..1] for one or more moving parts and return real-time aerodynamic/RCS PhysicsDeltas (DeltaCD0, DeltaCLMax, DeltaRCSdB, TVCPitchMomentNm).",
			InputSchema: objSchema(nil, map[string]any{
				"part_id":         strProp("Target moving-part ID (optional if values map is provided)"),
				"angle_deg":       numProp("deg", "Deflection angle in degrees for part_id"),
				"travel_01":       numProp("1", "Normalized travel [0..1] (or [-1..1] for bi-directional parts) for part_id"),
				"values":          map[string]any{"type": "object", "description": "Map of part_id -> angle_deg for batch updates"},
				"animation_phase": numProp("1", "Optional continuous animation phase in radians"),
			}),
		},
		{
			Name: "kinematics_check_clash", Category: "kinematics", Risk: RiskCompute,
			Description: "Run swept-travel kinematic interference and clash detection across [0..1] articulation steps and report any collisions plus live PhysicsDeltas.",
			InputSchema: objSchema(nil, map[string]any{
				"steps": numProp("1", "Number of swept travel steps across [0..1] (default 10)"),
			}),
		},
		{
			Name: "allowables_query", Category: "allowables", Risk: RiskRead,
			Description: "Query MMPDS-15 / CMH-17 statistical A-Basis (T99/95) or B-Basis (T90/95) material allowables (Ftu, Fty, Fcy, Fsu, Et, Ec) at operating temperature (218..1000 K) and wet/dry environment, with optional statistical Margin of Safety.",
			InputSchema: objSchema([]string{"material_id"}, map[string]any{
				"material_id":        strProp("Material ID or spec name (e.g. 'AMS 4045 Al 7075-T6', 'AMS 4037 Al 2024-T3', 'AMS 4911 Ti-6Al-4V', 'IM7/8552 CFRP Quasi-Iso', 'AMS 5596 Inconel 718')"),
				"basis":              enumProp([]string{"A", "B", "A-Basis", "B-Basis", "T99/95", "T90/95"}, "Statistical basis (default A / T99/95)"),
				"temp_k":             numProp("K", "Operating temperature in Kelvin [218..1000] (default 294.26 K RTD)"),
				"wet":                boolProp("Apply elevated-temperature-wet (ETW) environmental knockdown (default false)"),
				"applied_stress_mpa": numProp("MPa", "Optional applied stress in MPa to compute statistical Margin of Safety"),
				"safety_factor":      numProp("1", "Optional safety factor for MoS calculation (default 1.5)"),
				"failure_mode":       enumProp([]string{"ftu", "fty", "fcy", "fsu"}, "Allowable strength mode for MoS calculation (default fty)"),
			}),
		},
		{
			Name: "plm_requirements_verify", Category: "plm", Risk: RiskCompute,
			Description: "Evaluate the active aircraft against certification & mission requirements (Performance, Stealth, Structures, Stability, Manufacturing) using live physics solvers, returning PASS/FAIL, margins, compliance %, and revision suspect-link flags.",
			InputSchema: objSchema(nil, map[string]any{
				"class":             strProp("Optional aircraft class override: fighter, airliner, ga, uav"),
				"baseline_revision": strProp("Optional previously verified RevisionID for suspect-link detection"),
				"mach_cruise":       numProp("1", "Optional cruise Mach override for live evaluation"),
				"altitude_m":        numProp("m", "Optional cruise altitude in meters"),
			}),
		},
		{
			Name: "plm_ecn_create", Category: "plm", Risk: RiskMutate,
			Description: "Create an Engineering Change Notice (ECN-0001, ...) in the PLM governance ledger linked to the current RevisionID and revision diff, with affected BOM parts, optional approval workflow transition, and JSON export.",
			InputSchema: objSchema([]string{"title"}, map[string]any{
				"title":          strProp("Short ECN title"),
				"description":    strProp("Detailed technical change description"),
				"rationale":      strProp("Engineering justification or requirement ID"),
				"from_revision":  strProp("Baseline RevisionID (defaults to prior model revision)"),
				"affected_parts": strArrayProp("List of affected BOM part IDs or component names"),
				"author":         strProp("ECN author identifier (default chief-engineer)"),
				"transition_to":  enumProp([]string{"Draft", "InReview", "Approved", "Released"}, "Optional target governance workflow state"),
			}),
		},

		// ── 3D Hardware Packaging, Propulsion Integration & X-Ray Cutaway ──
		{
			Name: "hardware_catalog", Category: "hardware", Risk: RiskRead,
			Description: "List Aperture's 93-item industrial 3D aerospace OEM & ATA hardware catalog (OEM turbofans/turboprops/pistons with dry/AB thrust & NozzleStyle, S-ducts, TVC nozzles, fuel tanks, AESA radars, targeting pods, ejection seats, weapons/racks, flight-control actuators, landing gear, APU/hydraulics/ECS) with SI dimensions, manufacturer, mass, thrust, electrical, thermal, drag, and RCS parameters.",
			InputSchema: objSchema(nil, map[string]any{
				"category":     enumProp([]string{"engine", "inlet_nozzle", "fuel", "avionics", "cockpit", "weapons", "gear"}, "Optional hardware subsystem category filter"),
				"manufacturer": strProp("Optional case-insensitive OEM manufacturer substring filter"),
				"ata_chapter":  strProp("Optional ATA chapter prefix/substring filter (e.g. '72', '27', '32')"),
				"store_type":   strProp("Optional store/subsystem type substring filter"),
				"query":        strProp("Optional case-insensitive free-text filter across id, name, manufacturer, typical_aircraft, store_type, and ata_chapter"),
			}),
		},
		{
			Name: "hardware_layout", Category: "hardware", Risk: RiskRead,
			Description: "Inspect the active aircraft's placed internal and external 3D hardware layout, built-up structural/dry/fuel mass, CG travel ('potato') envelope, inertia tensor, and coupled aero-propulsive/RCS deltas.",
			InputSchema: objSchema(nil, map[string]any{
				"fuel_fraction": numProp("1", "Optional mission fuel fraction override [0..1]"),
				"mach":          numProp("1", "Optional Mach number for coupled drag/wave-drag/thrust-line evaluation"),
				"material_id":   strProp("Optional airframe structural material ID for built-up structural mass"),
			}),
		},
		{
			Name: "hardware_place_or_move", Category: "hardware", Risk: RiskMutate,
			Description: "Add a catalog hardware subsystem, move an existing item in CAD meters, remove an item, clear all items, toggle Y-symmetry, or set global fuel fraction, returning updated built-up mass/CG, packaging audit, and coupled aero/RCS deltas.",
			InputSchema: objSchema(nil, map[string]any{
				"action":        enumProp([]string{"add", "move", "remove", "clear_all", "set_fuel", "set_symmetric"}, "Mutation action (defaults to add if catalog_id provided, else move)"),
				"id":            strProp("Hardware instance ID (optional for add, required for move/remove/set_symmetric)"),
				"catalog_id":    strProp("Canonical hardware catalog ID (required for action=add)"),
				"position_cad":  vec3Prop("m", "Absolute CAD placement/center coordinates [X, Y, Z] in meters"),
				"delta_m":       vec3Prop("m", "Relative CAD translation [dX, dY, dZ] in meters for action=move"),
				"symmetric":     boolProp("Mirror hardware item across Y=0 symmetry plane"),
				"fuel_fraction": numProp("1", "Global mission fuel fraction [0..1] for action=set_fuel"),
				"mach":          numProp("1", "Optional Mach number for coupled deltas (default 0.85)"),
			}),
		},
		{
			Name: "hardware_audit_packaging", Category: "hardware", Risk: RiskRead,
			Description: "Run full 3D OML containment (protrusion), pairwise 3D AABB interference (clash), electrical power balance, and thermal ECS cooling audit on the active aircraft's hardware layout.",
			InputSchema: objSchema(nil, map[string]any{
				"clearance_m": numProp("m", "Inward OML skin clearance margin in meters (default 0.01)"),
				"mach":        numProp("1", "Optional Mach number for coupled aero/prop/RCS summary (default 0.85)"),
				"material_id": strProp("Optional airframe structural material ID"),
			}),
		},

		// --- 21. Closed-Loop Aircraft Build & Flight Certification (1) ---
		{
			Name: "aircraft_certify_build", Category: "modeling", Risk: RiskCompute,
			Description: "Run closed-loop aircraft build certification (DFM physical buildability, VLM aerodynamic stability, and 6-DOF cruise trim) and render a 1280x720 2x2 4-view visual contact sheet PNG with CG/AC markers and failing components highlighted crimson-red.",
			InputSchema: objSchema(nil, map[string]any{
				"output_dir":           strProp("Optional temp-contained output directory for contact_sheet.png (defaults to <TempDir>/aperture-certify)"),
				"cruise_mach":          numProp("1", "Optional cruise Mach number for aero stability and flight trim checks"),
				"cruise_alt_m":         numProp("m", "Optional cruise altitude in meters for aero stability and flight trim checks"),
				"return_inline_base64": boolProp("Attach contact_sheet.png as an inline MCP image content block (default false)"),
			}),
		},

		// --- 22. Blender 5.1+ Cycles Studio PBR & 360° Articulated Video Renderer (2) ---
		{
			Name: "render_cycles_studio", Category: "render", Risk: RiskCompute,
			Description: "Render the active live aircraft (including airframe, hardware, air tunnels, fuel pipes, and 4,332-tri industrial CAD engines) with headless Blender 5.1+ Cycles Studio PBR (AgX, OIDN, 13 aerospace materials, 4 lighting presets).",
			InputSchema: objSchema(nil, map[string]any{
				"preset":               enumProp([]string{"studio_dark", "hangar_daylight", "tarmac_sunset", "xray_cutaway"}, "Cycles studio lighting and material preset (default studio_dark)"),
				"width":                intProp("Output image width in pixels [320..3840] (default 1280)"),
				"height":               intProp("Output image height in pixels [320..3840] (default 720)"),
				"samples":              intProp("Cycles path-tracing sample count [16..512] (default 64)"),
				"output_path":          strProp("Optional temp-contained destination .png path inside os.TempDir()"),
				"yaw_deg":              numProp("deg", "Optional camera azimuth yaw angle in degrees"),
				"pitch_deg":            numProp("deg", "Optional camera elevation pitch angle in degrees"),
				"return_inline_base64": boolProp("Attach rendered PNG as an inline MCP image content block (default false)"),
			}),
		},
		{
			Name: "render_showcase_video", Category: "render", Risk: RiskCompute,
			Description: "Render a 360-degree orbital studio video of the active aircraft with full multi-axis aerodynamic control-surface articulation (flaps, slats, differential ailerons, elevators, twin V-tail ruddervators) using local Blender Cycles, Google Colab NVIDIA GPU (T4/L4/A100/H100), or self-contained bundle export.",
			InputSchema: objSchema(nil, map[string]any{
				"backend":      enumProp([]string{"colab", "cycles", "bundle"}, "Video render backend (default colab; use bundle for instant dry-run export)"),
				"colab_gpu":    enumProp([]string{"T4", "L4", "G4", "A100", "H100"}, "Google Colab GPU accelerator when backend=colab (default L4)"),
				"choreography": enumProp([]string{"showcase_360", "control_sweep", "turntable_360"}, "Camera orbit and control-surface animation sequence (default showcase_360)"),
				"preset":       enumProp([]string{"studio_dark", "hangar_daylight", "tarmac_sunset", "xray_cutaway"}, "Cycles studio lighting preset (default studio_dark)"),
				"width":        intProp("Output video width in pixels [320..3840] (default 1920)"),
				"height":       intProp("Output video height in pixels [320..3840] (default 1080)"),
				"fps":          intProp("Output video frames per second [12..60] (default 30)"),
				"duration_sec": numProp("s", "Video duration in seconds [2..30] (default 8.0)"),
				"samples":      intProp("Cycles path-tracing sample count per frame [16..512] (default 48)"),
				"include_gear": boolProp("Include landing gear hardware during showcase orbit (default false)"),
				"output_path":  strProp("Optional temp-contained destination .mp4 path (or bundle directory when backend=bundle) inside os.TempDir()"),
			}),
		},

		// --- 23. Mechatronics Frames, Detail Fasteners & Programmable Controller (3) ---
		{
			Name: "mechatronics_assembly_edit", Category: "hardware", Risk: RiskMutate,
			Description: "Inspect, auto-generate, or edit internal structural frames (bulkheads, wing spars, ribs, avionics trays), ISO/AN detail fasteners & bolt-circle patterns, kinematic motor/servo joints, and mounted .np-board PCBs with BOM & shear/tension safety factors.",
			InputSchema: objSchema(nil, map[string]any{
				"action":           enumProp([]string{"inspect", "auto_generate", "add_fastener_circle", "add_frame", "add_joint"}, "Assembly edit or inspection action (default inspect)"),
				"id":               strProp("Component/pattern ID when adding"),
				"name":             strProp("Display name when adding"),
				"standard_id":      strProp("ISO/AN fastener ID (M2..M12, AN3..AN6, HL10-5, HL10-6, STANDOFF-M3)"),
				"frame_kind":       enumProp([]string{"bulkhead", "wing_rib", "wing_spar", "stringer", "avionics_tray"}, "Structural frame member kind"),
				"joint_kind":       enumProp([]string{"fixed_bolt", "revolute_motor", "hinge_actuator", "prismatic_linear", "gimbal_2axis"}, "Kinematic joint kind"),
				"count":            intProp("Number of fasteners in pattern [1..64]"),
				"radius_m":         numProp("m", "Bolt circle radius in meters"),
				"length_mm":        numProp("mm", "Fastener shank length in millimeters"),
				"x_m":              numProp("m", "CAD X coordinate"),
				"y_m":              numProp("m", "CAD Y coordinate"),
				"z_m":              numProp("m", "CAD Z coordinate"),
				"web_thickness_mm": numProp("mm", "Structural web thickness in mm"),
				"material_id":      strProp("Material ID (al_7075_t6, ti_6al_4v, steel_12_9, cfrp_im7)"),
			}),
		},
		{
			Name: "controller_bench_test", Category: "flight", Risk: RiskCompute,
			Description: "Compile a programmable real-time flight/actuator controller script and run a closed-loop Iron-Bird bench test coupled with physical kinematic actuators and a .np-board electrical/thermal model (voltage sag, brownout, MOSFET temps, oscilloscope telemetry).",
			InputSchema: objSchema(nil, map[string]any{
				"script":     strProp("Controller script source (defaults to built-in 400Hz FBW PID + flap scheduling script)"),
				"scenario":   enumProp([]string{"multi_axis_check", "step_pitch", "step_roll", "flap_sweep", "brownout_stress"}, "Iron-Bird test scenario (default multi_axis_check)"),
				"duration_s": numProp("s", "Simulation duration in seconds (default 4.0)"),
				"rate_hz":    intProp("Control loop rate in Hz [50..1000] (default 200)"),
			}),
		},
		{
			Name: "controller_export_c99", Category: "flight", Risk: RiskRead,
			Description: "Transpile a programmable flight/actuator controller script into clean, standalone MISRA-friendly C99 firmware source PLUS real-life hardware bus drivers (ARINC 429, MIL-STD-1553B, DroneCAN, DShot600, SAE J1939, CANopen CiA-402, 4-20 mA, PWM) bound to every installed engine, pump, valve, actuator, and sensor on the active aircraft.",
			InputSchema: objSchema(nil, map[string]any{
				"script":               strProp("Controller script source (defaults to built-in FBW script)"),
				"func_prefix":          strProp("C99 identifier prefix (default np_ctrl)"),
				"include_real_drivers": boolProp("When true (default), also emit real-world C99 hardware driver header (np_hw_hal.h) and vehicle bus dispatch bound to every installed part"),
				"rate_hz":              intProp("Target real-time ISR loop rate in Hz (default 400)"),
			}),
		},
		{
			Name: "hardware_control_api", Category: "hardware", Risk: RiskRead,
			Description: "Return authentic real-world hardware control APIs (bus protocol, wire addresses/labels/PGNs/DTIDs, update rates, ranges, OEM controller reference, and failsafe state) for a specific catalog part ID or for every installed part on the active aircraft.",
			InputSchema: objSchema(nil, map[string]any{
				"catalog_id": strProp("Optional catalog part ID (e.g. f119_pw_100, rotax_915_is, np_motor_outrunner_80kv, pump_hyd_axial_piston_5000psi, valve_solenoid_shutoff_28v); omit to inspect all parts installed on the active aircraft"),
			}),
		},
		{
			Name: "mass_sawe_statement", Category: "structures", Risk: RiskRead,
			Description: "Generate a SAWE RP7/RP8 hierarchical Group Weight Statement with maturity uncertainty bounds, 3D parallel-axis inertia tensor, and BOW/ZFW/MTOW/MLW operational CG envelope.",
			InputSchema: objSchema(nil, map[string]any{
				"max_fuel_kg":    numProp("kg", "Maximum usable fuel load in kg"),
				"max_payload_kg": numProp("kg", "Maximum useful payload mass in kg"),
			}),
		},
		{
			Name: "geom_cpacs_export", Category: "geometry", Risk: RiskRead,
			Description: "Export the active AircraftModel to DLR CPACS v3.5 XML with persistent uIDs, wing sections/airfoils/sweep/dihedral, and fuselage loft stations.",
			InputSchema: objSchema(nil, map[string]any{}),
		},
		{
			Name: "safety_fta_evaluate", Category: "plm", Risk: RiskCompute,
			Description: "Run SAE ARP4754B / ARP4761A MOCUS Minimal-Cut-Set extraction and exact Inclusion-Exclusion Fault Tree Analysis (FTA) against regulatory failure probability budgets.",
			InputSchema: objSchema(nil, map[string]any{
				"severity": enumProp([]string{"catastrophic", "hazardous", "major", "minor", "no_safety_effect"}, "ARP4761A hazard severity (default catastrophic)"),
			}),
		},
		{
			Name: "cert_physics_audit", Category: "structures", Risk: RiskCompute,
			Description: "Run FAR/CS 25.571 bird strike screening, FAR 25 Appendix C icing degradation & anti-ice power audit, NASA-STD-7009B CbA calibration-domain credit check, and deterministic RTCA DO-330 TQL-5 qualification pack generation.",
			InputSchema: objSchema(nil, map[string]any{
				"bird_mass_kg":      numProp("kg", "Bird projectile mass in kg (default 1.81)"),
				"impact_speed_m_s":  numProp("m/s", "Impact airspeed in m/s (default 160)"),
				"skin_thickness_mm": numProp("mm", "Leading-edge skin thickness in mm (default 3.5)"),
				"cba_mach":          numProp("Mach", "CbA query Mach number"),
				"cba_aoa_deg":       numProp("deg", "CbA query AoA in deg"),
			}),
		},
		{
			Name: "avionics_ima_afdx_audit", Category: "flight", Risk: RiskCompute,
			Description: "Validate IMA ARINC 653 time-and-space partition scheduling (exporting ARINC 653 XML) and compute deterministic ARINC 664 AFDX Virtual Link worst-case end-to-end latency bounds via Network Calculus.",
			InputSchema: objSchema(nil, map[string]any{
				"major_frame_ms": numProp("ms", "ARINC 653 major frame duration in ms (default 20.0)"),
			}),
		},
		{
			Name: "ftm_campbell_flutter", Category: "flight", Risk: RiskCompute,
			Description: "Verify IRIG-106 Chapter 10 telemetry packet encoding/decoding & TMATS metadata and run Hann-windowed Campbell spectral analysis to extract flutter modal frequency and damping ratio.",
			InputSchema: objSchema(nil, map[string]any{
				"inject_freq_hz": numProp("Hz", "Modal excitation frequency in Hz (default 12.5)"),
				"sample_rate_hz": numProp("Hz", "Accelerometer sampling rate in Hz (default 200.0)"),
			}),
		},
		{
			Name: "sustainability_lca_run", Category: "plm", Risk: RiskCompute,
			Description: "Run ISO 14040/14044 cradle-to-grave Life Cycle Assessment (LCA) and ICAO Annex 16 Vol. III 2028 CO2 compliance across Jet-A, HEFA/PtL SAF, Green LH2, and Battery-Electric pathways.",
			InputSchema: objSchema(nil, map[string]any{
				"pathway":         enumProp([]string{"jet_a", "hefa_saf", "ptl_saf", "green_lh2", "battery_electric"}, "Fuel/energy carrier pathway (default ptl_saf)"),
				"mtom_kg":         numProp("kg", "Maximum takeoff mass in kg"),
				"empty_mass_kg":   numProp("kg", "Operating empty mass in kg"),
				"fuel_burn_kg_km": numProp("kg/km", "Cruise fuel burn rate in kg/km"),
			}),
		},
		{
			Name: "sovereign_abac_audit", Category: "plm", Risk: RiskRead,
			Description: "Evaluate EU Dual-Use / ITAR / CUI Attribute-Based Access Control (ABAC) policy and verify a CMMC 2.0 / NIST 800-171 SHA-256 hash-chained tamper-evident audit ledger.",
			InputSchema: objSchema(nil, map[string]any{
				"user_id":     strProp("Authenticated subject ID"),
				"nationality": strProp("ISO-3166 alpha-2 nationality (e.g. DE, FR, US)"),
				"eu_person":   boolProp("Whether subject is an authorized EU person"),
				"us_person":   boolProp("Whether subject is an authorized U.S. person"),
				"clearance":   intProp("Clearance tier (0=none, 1=CUI, 2=Secret)"),
				"marking":     enumProp([]string{"PUBLIC", "CUI//SP-EXPT", "EU-DUAL-USE", "ITAR-USML", "SECRET-ENCLAVE"}, "Resource export-control marking"),
			}),
		},
		{
			Name: "airframe_copilot_and_bugs", Category: "evo", Risk: RiskMutate,
			Description: "Run Aperture's Always-On 5-Model Airframe AI Copilot Fleet, unified airframe bug-finder with 1-click auto-fix, and spatial 3D part comments.",
			InputSchema: objSchema(nil, map[string]any{
				"action":     enumProp([]string{"scan", "auto_fix", "add_comment", "resolve_comment", "jump_to_comment"}, "Action to run (default scan)"),
				"bug_id":     strProp("Bug ID to auto-fix when action=auto_fix"),
				"part_id":    strProp("Airframe part or bay ID (e.g. wing_main, engine_left, bay_avionics)"),
				"x_m":        numProp("3D CAD anchor X coordinate in meters", "m"),
				"y_m":        numProp("3D CAD anchor Y coordinate in meters", "m"),
				"z_m":        numProp("3D CAD anchor Z coordinate in meters", "m"),
				"severity":   enumProp([]string{"INFO", "WARN", "BUG", "BLOCKER"}, "Spatial comment severity"),
				"title":      strProp("Short title for a spatial comment"),
				"body":       strProp("Body text for a spatial comment"),
				"author":     strProp("Author name for comment creation or resolution"),
				"comment_id": strProp("Comment ID for resolve_comment or jump_to_comment"),
			}),
		},
		{
			Name: "vehicle_systems_control", Category: "flight", Risk: RiskMutate,
			Description: "Control and inspect Aperture's live closed-loop aircraft systems plant: cockpit switches, flap detents, flight/throttle axes, 28V electrical grid & circuit breakers, fuel & hydraulic piping, fault injection, twin turbofans, and articulated joints.",
			InputSchema: objSchema(nil, map[string]any{
				"action":       enumProp([]string{"status", "quick_start", "cold_and_dark", "set_switch", "set_detent", "set_analog", "pop_breaker", "reset_breaker", "inject_fault", "step"}, "Systems action to execute (default status)"),
				"switch_id":    strProp("Cockpit switch ID for set_switch (e.g. master_batt, avionics, gen_l, gen_r, fuel_pump_l, fuel_pump_r, crossfeed, hyd_pump, eng_start_l, eng_start_r, canopy, gear)"),
				"on":           boolProp("Target switch state for set_switch"),
				"widget_id":    strProp("Rotary widget ID for set_detent (default flaps)"),
				"detent_index": intProp("0-based detent index for set_detent (e.g. 0=0 deg, 1=15 deg, 2=30 deg)"),
				"axis":         strProp("Analog axis ID for set_analog (throttle, throttle_l, throttle_r, pitch, roll, yaw, rudder, brake)"),
				"value":        numProp("1", "Finite numeric axis value for set_analog"),
				"breaker_id":   strProp("Circuit breaker ID for pop_breaker / reset_breaker (e.g. AVIONICS_FC, MASTER_BATT, HYD_PUMP, FUEL_PUMP_L)"),
				"fault":        enumProp([]string{"rupture_hyd_pipe", "sever_main_cable", "fuel_shutoff", "clear_faults"}, "Subsystem fault for inject_fault"),
				"dt_sec":       numProp("s", "Simulation duration in seconds for step (default 1.0, max 60.0)"),
			}),
		},
	}

	for i := range reg {
		reg[i].Annotations = makeAnnotations(reg[i].Risk)
	}
	sort.Slice(reg, func(i, j int) bool { return reg[i].Name < reg[j].Name })
	return reg
}

// ValidateToolArgs checks required fields and basic JSON Schema types against a ToolDescriptor.
func ValidateToolArgs(desc ToolDescriptor, args map[string]any) error {
	reqRaw, ok := desc.InputSchema["required"]
	if ok {
		if reqs, ok := reqRaw.([]string); ok {
			for _, field := range reqs {
				if _, exists := args[field]; !exists {
					return fmt.Errorf("missing required parameter %q", field)
				}
			}
		}
	}
	props, _ := desc.InputSchema["properties"].(map[string]any)
	for k, v := range args {
		propRaw, known := props[k]
		if !known {
			continue
		}
		prop, ok := propRaw.(map[string]any)
		if !ok {
			continue
		}
		if enumVals, ok := prop["enum"].([]string); ok {
			s, isStr := v.(string)
			if !isStr {
				return fmt.Errorf("parameter %q must be a string enum", k)
			}
			caseInsensitive := desc.Name == "ide_human_interact" && k == "key"
			found := false
			for _, ev := range enumVals {
				if ev == s || (caseInsensitive && strings.EqualFold(ev, strings.TrimSpace(s))) {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("parameter %q value %q not in enum %v", k, s, enumVals)
			}
		}
	}
	return nil
}
