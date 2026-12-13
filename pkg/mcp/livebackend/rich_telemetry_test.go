//go:build internal_research

package livebackend_test

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
)

func callMCPToolAllowError(t *testing.T, srv *mcp.Server, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	params, err := json.Marshal(map[string]any{"name": name, "arguments": args})
	if err != nil {
		t.Fatalf("marshal params for %s: %v", name, err)
	}
	resp := srv.HandleRequest(context.Background(), &mcp.Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Method:  "tools/call",
		Params:  params,
	})
	if resp == nil || resp.Error != nil {
		t.Fatalf("unexpected RPC error for %s: %+v", name, resp)
	}
	ctr, ok := resp.Result.(*mcp.CallToolResult)
	if !ok {
		t.Fatalf("expected *mcp.CallToolResult for %s, got %T", name, resp.Result)
	}
	return ctr
}

func TestFuselageUpsertSymmetryAndContourYZ(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "Twin-Nacelle Stealth Test",
		"class": "fighter",
	})

	// Primary fuselage with stealth chined diamond contour_yz cross-sections.
	diamond := []any{
		[]any{0.0, 0.70},
		[]any{0.95, 0.05},
		[]any{0.55, -0.50},
		[]any{-0.55, -0.50},
		[]any{-0.95, 0.05},
	}
	fusOut := decodeToolJSON(t, callMCPTool(t, srv, "fuselage_upsert", map[string]any{
		"id":           "fuselage",
		"role":         "fuselage",
		"origin_cad_m": []any{0.0, 0.0, 0.0},
		"stations": []any{
			map[string]any{"x_m": 0.0, "width_m": 0.12, "height_m": 0.10},
			map[string]any{"x_m": 6.0, "width_m": 1.90, "height_m": 1.20, "contour_yz": diamond},
			map[string]any{"x_m": 12.0, "width_m": 1.90, "height_m": 1.20, "contour_yz": diamond},
			map[string]any{"x_m": 16.0, "width_m": 1.00, "height_m": 0.70},
		},
	}))
	assertSpatialFeedbackPresent(t, "fuselage_upsert(contour_yz)", fusOut)

	profile, ok := fusOut["fuselage_station_profile"].([]any)
	if !ok || len(profile) != 11 {
		t.Fatalf("fuselage_station_profile len = %d, want 11", len(profile))
	}
	mid := profile[5].(map[string]any) // 50% -> x=8.0m inside diamond region
	if got := mid["half_width_y_m"].(float64); math.Abs(got-0.95) > 0.02 {
		t.Errorf("50%% station half_width_y_m = %.3f, want ~0.95", got)
	}
	if got := mid["z_max_m"].(float64); math.Abs(got-0.70) > 0.02 {
		t.Errorf("50%% station z_max_m = %.3f, want ~0.70", got)
	}
	if got := mid["z_min_m"].(float64); math.Abs(got-(-0.50)) > 0.02 {
		t.Errorf("50%% station z_min_m = %.3f, want ~-0.50", got)
	}

	// Twin dorsal engine nacelles via symmetry: "xz_mirror".
	nacOut := decodeToolJSON(t, callMCPTool(t, srv, "fuselage_upsert", map[string]any{
		"id":           "nacelle",
		"role":         "nacelle",
		"symmetry":     "xz_mirror",
		"origin_cad_m": []any{8.5, 0.78, 0.25},
		"open_aft":     true,
		"stations": []any{
			map[string]any{"x_m": 0.0, "width_m": 0.90, "height_m": 0.85},
			map[string]any{"x_m": 3.5, "width_m": 1.05, "height_m": 0.95},
			map[string]any{"x_m": 7.0, "width_m": 0.82, "height_m": 0.82},
		},
	}))
	if nacOut["mirrored_component_id"] != "nacelle_mirror" {
		t.Fatalf("mirrored_component_id = %v, want nacelle_mirror", nacOut["mirrored_component_id"])
	}

	insp := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{"detail": "full"}))
	fuselages := insp["fuselages"].([]any)
	foundRight, foundMirror := false, false
	for _, raw := range fuselages {
		fm := raw.(map[string]any)
		id, _ := fm["id"].(string)
		orig := fm["origin_cad"].(map[string]any)
		switch id {
		case "nacelle":
			foundRight = true
			if math.Abs(orig["Y"].(float64)-0.78) > 1e-6 {
				t.Errorf("nacelle origin Y = %.3f, want 0.78", orig["Y"].(float64))
			}
		case "nacelle_mirror":
			foundMirror = true
			if math.Abs(orig["Y"].(float64)-(-0.78)) > 1e-6 {
				t.Errorf("nacelle_mirror origin Y = %.3f, want -0.78", orig["Y"].(float64))
			}
		}
	}
	if !foundRight || !foundMirror {
		t.Fatalf("expected both nacelle and nacelle_mirror in aircraft_inspect; right=%v mirror=%v", foundRight, foundMirror)
	}

	// Invalid contour_yz (<3 vertices) must return a tool error.
	badRes := callMCPToolAllowError(t, srv, "fuselage_upsert", map[string]any{
		"id":           "bad_body",
		"origin_cad_m": []any{0.0, 0.0, 0.0},
		"stations": []any{
			map[string]any{"x_m": 0.0, "width_m": 0.2, "height_m": 0.2, "contour_yz": []any{[]any{0.0, 0.1}, []any{0.1, 0.0}}},
			map[string]any{"x_m": 1.0, "width_m": 0.2, "height_m": 0.2},
			map[string]any{"x_m": 2.0, "width_m": 0.2, "height_m": 0.2},
		},
	})
	if !badRes.IsError {
		t.Fatalf("expected error for contour_yz with <3 vertices")
	}
}

func TestForwardSweptCanardTwinTailWingUpsertAndCoords(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "Su-47 Forward-Swept Canard Fighter",
		"class": "fighter",
	})

	// 1. Forward-swept main wing (-28 deg) with root, kink, tip.
	wingOut := decodeToolJSON(t, callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":           "main_wing",
		"role":         "main_wing",
		"symmetry":     "xz_mirror",
		"origin_cad_m": []any{9.5, 0.85, 0.0},
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 4.2, "sweep_le_deg": -28.0, "dihedral_deg": 0.0, "airfoil_id": "NACA 64A006"},
			map[string]any{"span_m": 2.5, "chord_m": 2.8, "sweep_le_deg": -28.0, "dihedral_deg": 0.0, "airfoil_id": "NACA 64A006"},
			map[string]any{"span_m": 6.0, "chord_m": 1.1, "sweep_le_deg": -28.0, "dihedral_deg": 0.0, "airfoil_id": "NACA 64A006"},
		},
	}))
	assertSpatialFeedbackPresent(t, "wing_upsert(forward_swept)", wingOut)

	// 2. Forward canard.
	callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":            "canard",
		"role":          "canard",
		"symmetry":      "xz_mirror",
		"origin_cad_m":  []any{4.8, 0.70, 0.12},
		"recompute_ref": false,
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 1.6, "sweep_le_deg": 38.0, "dihedral_deg": 4.0, "airfoil_id": "0006"},
			map[string]any{"span_m": 2.1, "chord_m": 0.55, "sweep_le_deg": 38.0, "dihedral_deg": 4.0, "airfoil_id": "0006"},
		},
	})

	// 3. Outward-canted twin vertical tails (72 deg dihedral, Y=+0.75m, xz_mirror).
	tailOut := decodeToolJSON(t, callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":            "twin_vtail",
		"role":          "vstab",
		"symmetry":      "xz_mirror",
		"origin_cad_m":  []any{13.0, 0.75, 0.35},
		"recompute_ref": false,
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 2.6, "sweep_le_deg": 42.0, "dihedral_deg": 72.0, "airfoil_id": "0006"},
			map[string]any{"span_m": 2.4, "chord_m": 0.85, "sweep_le_deg": 42.0, "dihedral_deg": 72.0, "airfoil_id": "0006"},
		},
	}))
	assertSpatialFeedbackPresent(t, "wing_upsert(twin_vtail)", tailOut)

	insp := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{"detail": "full"}))
	wCoords := insp["wing_station_coords"].([]any)
	byID := make(map[string]map[string]any, len(wCoords))
	for _, raw := range wCoords {
		wm := raw.(map[string]any)
		byID[wm["wing_id"].(string)] = wm
	}

	// Verify forward-swept main_wing exact 3D LE/TE coordinates.
	mw := byID["main_wing"]
	if mw == nil {
		t.Fatalf("wing_station_coords missing main_wing")
	}
	mwSt := mw["stations"].([]any)
	if len(mwSt) != 3 {
		t.Fatalf("main_wing stations len = %d, want 3", len(mwSt))
	}
	root := mwSt[0].(map[string]any)
	kink := mwSt[1].(map[string]any)
	tip := mwSt[2].(map[string]any)
	if root["label"] != "root" || kink["label"] != "kink" || tip["label"] != "tip" {
		t.Errorf("unexpected station labels: %v, %v, %v", root["label"], kink["label"], tip["label"])
	}
	wantTipXLE := 9.5 + 6.0*math.Tan(-28.0*math.Pi/180.0)
	tipLE := tip["le_cad_m"].([]any)
	tipTE := tip["te_cad_m"].([]any)
	if math.Abs(tipLE[0].(float64)-wantTipXLE) > 1e-4 {
		t.Errorf("forward-swept tip X_LE = %.4f, want %.4f", tipLE[0].(float64), wantTipXLE)
	}
	if math.Abs(tipTE[0].(float64)-(wantTipXLE+1.1)) > 1e-4 {
		t.Errorf("forward-swept tip X_TE = %.4f, want %.4f", tipTE[0].(float64), wantTipXLE+1.1)
	}
	if gotSweep := tip["sweep_le_deg"].(float64); math.Abs(gotSweep-(-28.0)) > 1e-3 {
		t.Errorf("tip sweep_le_deg = %.2f, want -28.0", gotSweep)
	}

	// Verify outward-canted twin vertical tail exact 3D coordinates.
	tv := byID["twin_vtail"]
	if tv == nil {
		t.Fatalf("wing_station_coords missing twin_vtail")
	}
	tvTip := tv["stations"].([]any)[1].(map[string]any)
	tvTipLE := tvTip["le_cad_m"].([]any)
	wantY := 0.75 + 2.4*math.Cos(72.0*math.Pi/180.0)
	wantZ := 0.35 + 2.4*math.Sin(72.0*math.Pi/180.0)
	if math.Abs(tvTipLE[1].(float64)-wantY) > 1e-4 {
		t.Errorf("twin_vtail tip Y = %.4f, want %.4f", tvTipLE[1].(float64), wantY)
	}
	if math.Abs(tvTipLE[2].(float64)-wantZ) > 1e-4 {
		t.Errorf("twin_vtail tip Z = %.4f, want %.4f", tvTipLE[2].(float64), wantZ)
	}
	if byID["canard"] == nil {
		t.Errorf("wing_station_coords missing canard")
	}
}

func TestAircraftInspectRichTelemetryAndClearances(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	callMCPTool(t, srv, "project_create", map[string]any{
		"path":           filepath.Join(t.TempDir(), "f16_rich.aperture"),
		"name":           "Rich Telemetry F-16",
		"template":       "f16_tp1538",
		"aircraft_class": "fighter",
	})

	// Clear hardware and place an inside radar, an engine, a fuel tank, and a protruding sensor.
	callMCPTool(t, srv, "hardware_place_or_move", map[string]any{"action": "clear_all"})
	callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "radar_inside",
		"catalog_id":   "aesa_an_apg_77",
		"position_cad": []any{2.5, 0.0, 0.0},
	})
	callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "fuel_center",
		"catalog_id":   "fuselage_conformal_tank",
		"position_cad": []any{6.5, 0.0, 0.0},
	})
	callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "main_engine",
		"catalog_id":   "f135_pw_100",
		"position_cad": []any{11.2, 0.0, 0.0},
	})
	callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "protruding_box",
		"catalog_id":   "aesa_an_apg_77",
		"position_cad": []any{5.0, 1.80, 0.0},
	})

	insp := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{"detail": "full"}))

	// Check balance_and_performance keys and values.
	bal, ok := insp["balance_and_performance"].(map[string]any)
	if !ok {
		t.Fatalf("missing balance_and_performance in aircraft_inspect")
	}
	requiredBalKeys := []string{
		"cg_x_m", "ac_x_m", "neutral_point_x_m", "static_margin_pct",
		"wing_loading_kg_m2", "tw_dry", "tw_ab", "wetted_area_m2",
		"fineness_ratio", "aspect_ratio", "inlet_recovery_eta",
		"installed_thrust_scale", "tsfc_factor", "power_margin_kw",
		"thermal_margin_kw", "fuel_burn_cg_shift_pct_mac",
		"flyable_verdict", "fix_hint",
	}
	for _, k := range requiredBalKeys {
		if _, exists := bal[k]; !exists {
			t.Errorf("balance_and_performance missing required key %q", k)
		}
	}
	verdict, _ := bal["flyable_verdict"].(string)
	switch verdict {
	case "STABLE_FLYABLE", "FBW_REQUIRED_RELAXED", "UNSTABLE_AFT_CG", "UNDERPOWERED":
	default:
		t.Errorf("unexpected flyable_verdict %q", verdict)
	}
	if hint, _ := bal["fix_hint"].(string); !strings.Contains(hint, "cm") && !strings.Contains(hint, "kN") {
		t.Errorf("expected numeric fix_hint, got %q", hint)
	}
	if bal["wetted_area_m2"].(float64) <= 0 {
		t.Errorf("wetted_area_m2 = %v, want > 0", bal["wetted_area_m2"])
	}
	if bal["fineness_ratio"].(float64) <= 1.0 {
		t.Errorf("fineness_ratio = %v, want > 1.0", bal["fineness_ratio"])
	}
	if bal["aspect_ratio"].(float64) <= 0.5 {
		t.Errorf("aspect_ratio = %v, want > 0.5", bal["aspect_ratio"])
	}

	// Check hardware_clearances: protruding_box must have negative min_skin_clearance_mm.
	clearances, ok := insp["hardware_clearances"].([]any)
	if !ok || len(clearances) != 4 {
		t.Fatalf("hardware_clearances len = %d, want 4", len(clearances))
	}
	clrByID := make(map[string]map[string]any, len(clearances))
	for _, raw := range clearances {
		cm := raw.(map[string]any)
		clrByID[cm["id"].(string)] = cm
	}
	if protMM := clrByID["protruding_box"]["min_skin_clearance_mm"].(float64); protMM >= 0 {
		t.Errorf("protruding_box min_skin_clearance_mm = %.1f, want < 0", protMM)
	}
	if nearest, _ := clrByID["radar_inside"]["nearest_item"].(string); nearest == "" {
		t.Errorf("expected non-empty nearest_item for radar_inside")
	}

	// Check plumbing_summary.
	plumb, ok := insp["plumbing_summary"].(map[string]any)
	if !ok {
		t.Fatalf("missing plumbing_summary in aircraft_inspect")
	}
	if plumb["air_tunnel_count"].(float64) < 1 {
		t.Errorf("expected >= 1 air tunnel for engine, got %v", plumb["air_tunnel_count"])
	}
	if plumb["fuel_pipe_count"].(float64) < 1 {
		t.Errorf("expected >= 1 fuel pipe from fuel_center to main_engine, got %v", plumb["fuel_pipe_count"])
	}
}

func TestCertifyBuildFlyingQualitiesAndRichTelemetry(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	callMCPTool(t, srv, "project_create", map[string]any{
		"path":           filepath.Join(t.TempDir(), "f16_fq.aperture"),
		"name":           "F-16 Flying Qualities Cert",
		"template":       "f16_tp1538",
		"aircraft_class": "fighter",
	})

	certOut := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_certify_build", map[string]any{
		"output_dir": filepath.Join(t.TempDir(), "cert"),
	}))

	fq, ok := certOut["flying_qualities"].(map[string]any)
	if !ok {
		t.Fatalf("aircraft_certify_build missing flying_qualities")
	}
	if avail, _ := fq["available"].(bool); !avail {
		t.Fatalf("flying_qualities.available = false (note=%v)", fq["note"])
	}
	if lvl := int(fq["mil1797_overall_level"].(float64)); lvl < 1 || lvl > 3 {
		t.Errorf("mil1797_overall_level = %d, want in [1..3]", lvl)
	}
	if spZeta := fq["short_period_zeta"].(float64); spZeta <= 0 || math.IsNaN(spZeta) {
		t.Errorf("short_period_zeta = %.4f, want > 0", spZeta)
	}
	if modes, ok := fq["modes"].([]any); !ok || len(modes) < 2 {
		t.Errorf("expected >= 2 eigenmodes in flying_qualities.modes, got %v", fq["modes"])
	}
	for _, key := range []string{
		"fuselage_station_profile",
		"wing_station_coords",
		"balance_and_performance",
		"hardware_clearances",
		"plumbing_summary",
	} {
		if _, exists := certOut[key]; !exists {
			t.Errorf("aircraft_certify_build missing rich telemetry key %q", key)
		}
	}
}

func TestIDEDebugControlShadingXrayAndPathtrace(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	for _, mode := range []string{"xray", "pathtrace"} {
		res := callMCPTool(t, srv, "ide_debug_control", map[string]any{
			"shading": mode,
		})
		if res.IsError {
			t.Errorf("ide_debug_control(shading=%q) failed schema validation: %s", mode, res.Content[0].Text)
		}
	}

	invalidRes := callMCPToolAllowError(t, srv, "ide_debug_control", map[string]any{
		"shading": "invalid_shading_mode",
	})
	if !invalidRes.IsError {
		t.Errorf("expected schema validation error for invalid shading mode")
	}
}

func TestPlumbingSummaryExposesPlumePathAndHazards(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	callMCPTool(t, srv, "project_create", map[string]any{
		"path":           filepath.Join(t.TempDir(), "f16_plume.aperture"),
		"name":           "Plume Hazard Test",
		"template":       "f16_tp1538",
		"aircraft_class": "fighter",
	})

	// Place an afterburning jet engine so plumbing_summary emits plume_path telemetry.
	callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "main_engine",
		"catalog_id":   "f110_ge_129",
		"position_cad": []any{11.8, 0.0, 0.0},
	})

	// Place a tail directly in the aft heatbeam path to trigger BUILD-PROP-005 & exhaust_plume_hazards.
	tailOut := decodeToolJSON(t, callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":            "aft_hot_tail",
		"role":          "hstab",
		"symmetry":      "xz_mirror",
		"origin_cad_m":  []any{15.0, 0.0, 0.0},
		"recompute_ref": false,
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 1.4, "sweep_le_deg": 10.0, "dihedral_deg": 0.0, "airfoil_id": "0010"},
			map[string]any{"span_m": 1.6, "chord_m": 0.8, "sweep_le_deg": 10.0, "dihedral_deg": 0.0, "airfoil_id": "0010"},
		},
	}))

	plumb, ok := tailOut["plumbing_summary"].(map[string]any)
	if !ok {
		t.Fatalf("missing plumbing_summary in wing_upsert response")
	}
	plumePaths, ok := plumb["plume_path"].([]any)
	if !ok || len(plumePaths) == 0 {
		t.Fatalf("expected non-empty plume_path in plumbing_summary, got %v", plumb["plume_path"])
	}
	firstPath := plumePaths[0].(map[string]any)
	for _, key := range []string{"origin_cad_m", "exit_radius_m", "half_angle_deg", "length_m", "peak_temp_k", "shroud_gap_m"} {
		if _, exists := firstPath[key]; !exists {
			t.Errorf("plume_path[0] missing key %q", key)
		}
	}
	if firstPath["peak_temp_k"].(float64) < 1900 {
		t.Errorf("expected afterburning peak_temp_k >= 1900 K, got %v", firstPath["peak_temp_k"])
	}

	hazards, ok := plumb["exhaust_plume_hazards"].([]any)
	if !ok || len(hazards) == 0 {
		t.Fatalf("expected exhaust_plume_hazards for aft_hot_tail in plume, got %v", plumb["exhaust_plume_hazards"])
	}
	foundMelting := false
	for _, raw := range hazards {
		hm := raw.(map[string]any)
		if hm["target_id"] == "aft_hot_tail" && hm["melts_metal"] == true {
			foundMelting = true
		}
	}
	if !foundMelting {
		t.Fatalf("expected melts_metal=true hazard targeting aft_hot_tail, got %+v", hazards)
	}
}

func TestRichMCPSpatialEnvelopesClearancesAirflowAeroAndFeasibility(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	callMCPTool(t, srv, "project_create", map[string]any{
		"path":           filepath.Join(t.TempDir(), "f16_rich_ux.aperture"),
		"name":           "Rich Spatial Diagnostics Fighter",
		"template":       "f16_tp1538",
		"aircraft_class": "fighter",
	})

	// 1. hardware_layout initializes default hardware and returns clearances, envelopes, airflow, feasibility.
	hwOut := decodeToolJSON(t, callMCPTool(t, srv, "hardware_layout", map[string]any{}))
	for _, key := range []string{"component_envelopes", "hardware_clearances", "propulsion_airflow_report", "feasibility_summary"} {
		if _, ok := hwOut[key]; !ok {
			t.Fatalf("hardware_layout missing %q", key)
		}
	}

	// 2. aircraft_inspect returns full per-component 3D envelopes, clearances, propulsion airflow, aero breakdown, feasibility.
	insp := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{"detail": "full"}))
	envs, ok := insp["component_envelopes"].([]any)
	if !ok || len(envs) == 0 {
		t.Fatalf("aircraft_inspect missing non-empty component_envelopes")
	}
	firstEnv := envs[0].(map[string]any)
	for _, k := range []string{"bbox_min", "bbox_max", "centroid", "span_m", "length_m", "max_width_m", "max_height_m", "shell_thickness_mm", "rotation_deg"} {
		if _, exists := firstEnv[k]; !exists {
			t.Errorf("component_envelopes[0] missing key %q", k)
		}
	}

	clrs, ok := insp["hardware_clearances"].([]any)
	if !ok || len(clrs) == 0 {
		t.Fatalf("aircraft_inspect missing non-empty hardware_clearances")
	}
	firstClr := clrs[0].(map[string]any)
	for _, k := range []string{"oml_clearance_m", "nearest_part_id", "nearest_gap_m", "fits_inside_oml"} {
		if _, exists := firstClr[k]; !exists {
			t.Errorf("hardware_clearances[0] missing key %q", k)
		}
	}

	airflow, ok := insp["propulsion_airflow_report"].([]any)
	if !ok || len(airflow) == 0 {
		t.Fatalf("aircraft_inspect missing non-empty propulsion_airflow_report")
	}
	firstAir := airflow[0].(map[string]any)
	for _, k := range []string{
		"intake_face_cad_m", "duct_path_cad_m", "compressor_face_cad_m",
		"nozzle_exit_cad_m", "exhaust_exit_vector", "plume_cone_centerline_cad_m",
		"closest_structure_dist_m", "predicted_skin_temp_k", "material_melt_limit_k",
	} {
		if _, exists := firstAir[k]; !exists {
			t.Errorf("propulsion_airflow_report[0] missing key %q", k)
		}
	}

	aeroBrk, ok := insp["aero_stability_breakdown"].(map[string]any)
	if !ok {
		t.Fatalf("aircraft_inspect missing aero_stability_breakdown")
	}
	for _, k := range []string{"surfaces", "cg_x_m", "np_x_m", "mac_m", "static_margin_pct", "wing_loading_kg_m2", "tw_dry", "tw_ab", "control_authority"} {
		if _, exists := aeroBrk[k]; !exists {
			t.Errorf("aero_stability_breakdown missing key %q", k)
		}
	}

	feas, ok := insp["feasibility_summary"].(map[string]any)
	if !ok {
		t.Fatalf("aircraft_inspect missing feasibility_summary")
	}
	for _, k := range []string{"will_it_fly", "will_it_build", "thermal_safe", "airflow_connected", "top_risks", "recommended_next_edits"} {
		if _, exists := feas[k]; !exists {
			t.Errorf("feasibility_summary missing key %q", k)
		}
	}

	// 3. blueprint_validate_dfm, aero_vlm_run, and flight_trim expose feasibility_summary & aero breakdown.
	dfmOut := decodeToolJSON(t, callMCPTool(t, srv, "blueprint_validate_dfm", map[string]any{}))
	if _, ok := dfmOut["feasibility_summary"]; !ok {
		t.Errorf("blueprint_validate_dfm missing feasibility_summary")
	}
	vlmOut := decodeToolJSON(t, callMCPTool(t, srv, "aero_vlm_run", map[string]any{"mach": 0.6, "alpha_deg": 2.0}))
	if _, ok := vlmOut["aero_stability_breakdown"]; !ok {
		t.Errorf("aero_vlm_run missing aero_stability_breakdown")
	}
	trimOut := decodeToolJSON(t, callMCPTool(t, srv, "flight_trim", map[string]any{"mode": "level", "mach": 0.7, "altitude_m": 6000.0}))
	if _, ok := trimOut["feasibility_summary"]; !ok {
		t.Errorf("flight_trim missing feasibility_summary")
	}
}
