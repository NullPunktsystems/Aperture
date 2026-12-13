//go:build internal_research

package livebackend_test

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func decodeToolResult(t *testing.T, ctr *mcp.CallToolResult) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(ctr.Content[0].Text), &out); err != nil {
		t.Fatalf("unmarshal tool result: %v (raw=%s)", err, ctr.Content[0].Text)
	}
	return out
}

func TestBug2_WingAndFuselageUpsertRecomputeReferenceGeom(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "YF-29 Ref Test",
		"class": "fighter",
	})

	// Replace starter wing with a 12.4 m fighter wing (root 4.8 m, tip 1.4 m -> S_ref = 38.44 m^2).
	callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":           "main_wing",
		"role":         "main_wing",
		"symmetry":     "xz_mirror",
		"origin_cad_m": []float64{5.2, 0.0, 0.0},
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 4.8, "sweep_le_deg": 36.0, "dihedral_deg": 0.0, "airfoil_id": "0006"},
			map[string]any{"span_m": 6.2, "chord_m": 1.4, "sweep_le_deg": 36.0, "dihedral_deg": 0.0, "airfoil_id": "0006"},
		},
	})

	insp := decodeToolResult(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{}))
	ref := insp["reference"].(map[string]any)
	sRef := ref["s_ref_m2"].(float64)
	bRef := ref["b_ref_m"].(float64)
	mac := ref["mac_m"].(float64)
	mrc := ref["moment_ref_cad"].([]any)

	wantSRef := 0.5 * (4.8 + 1.4) * 6.2 * 2.0
	if math.Abs(sRef-wantSRef) > 0.25 {
		t.Errorf("s_ref_m2 = %.3f, want ~%.3f", sRef, wantSRef)
	}
	if math.Abs(bRef-12.4) > 1e-3 {
		t.Errorf("b_ref_m = %.3f, want 12.4", bRef)
	}
	if mac < 3.0 || mac > 4.0 {
		t.Errorf("mac_m = %.3f, expected in [3.0, 4.0]", mac)
	}
	if mrc[0].(float64) < 6.0 {
		t.Errorf("moment_ref_cad[0] = %.3f, expected shifted aft with fighter wing (>= 6.0)", mrc[0].(float64))
	}

	// recompute_ref=false should leave reference unchanged when upserting a tail.
	prevSRef := sRef
	callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":            "hstab",
		"role":          "hstab",
		"symmetry":      "xz_mirror",
		"origin_cad_m":  []float64{13.0, 0.0, 0.0},
		"recompute_ref": false,
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 2.4, "sweep_le_deg": 35.0, "airfoil_id": "0006"},
			map[string]any{"span_m": 3.4, "chord_m": 0.9, "sweep_le_deg": 35.0, "airfoil_id": "0006"},
		},
	})
	insp2 := decodeToolResult(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{}))
	if got := insp2["reference"].(map[string]any)["s_ref_m2"].(float64); math.Abs(got-prevSRef) > 1e-6 {
		t.Errorf("recompute_ref=false mutated s_ref_m2: got %.3f, want %.3f", got, prevSRef)
	}

	// Fuselage-only fallback: remove wings, upsert fuselage -> MRCCAD falls back to fuselage midpoint.
	callMCPTool(t, srv, "component_remove", map[string]any{"id": "main_wing"})
	callMCPTool(t, srv, "component_remove", map[string]any{"id": "hstab"})
	callMCPTool(t, srv, "fuselage_upsert", map[string]any{
		"id":           "fuselage",
		"role":         "fuselage",
		"origin_cad_m": []float64{0.0, 0.0, 0.0},
		"stations": []any{
			map[string]any{"x_m": 0.0, "width_m": 0.05, "height_m": 0.05},
			map[string]any{"x_m": 9.0, "width_m": 2.2, "height_m": 1.6},
			map[string]any{"x_m": 18.0, "width_m": 1.2, "height_m": 1.0},
		},
	})
	insp3 := decodeToolResult(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{}))
	mrc3 := insp3["reference"].(map[string]any)["moment_ref_cad"].([]any)
	if math.Abs(mrc3[0].(float64)-9.0) > 0.1 {
		t.Errorf("fuselage midpoint fallback MRCCAD.X = %.3f, want 9.0", mrc3[0].(float64))
	}
}

func TestBug3_EngineConfigureCycleAndHardwareTrimCoupling(t *testing.T) {
	t.Parallel()

	lb := livebackend.New()
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb})
	blankOut := decodeToolResult(t, callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "YF-29 Prop Test",
		"class": "fighter",
	}))
	revBefore := blankOut["revision_id"].(string)

	callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":           "main_wing",
		"role":         "main_wing",
		"symmetry":     "xz_mirror",
		"origin_cad_m": []float64{5.0, 0.0, 0.0},
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 4.8, "sweep_le_deg": 36.0, "airfoil_id": "0006"},
			map[string]any{"span_m": 6.2, "chord_m": 1.4, "sweep_le_deg": 36.0, "airfoil_id": "0006"},
		},
	})

	engOut := decodeToolResult(t, callMCPTool(t, srv, "engine_configure_cycle", map[string]any{
		"id":            "f135_core",
		"cycle_type":    "turbofan_low_bpr_ab",
		"count":         1,
		"station_cad_m": []float64{16.6, 0.0, 0.0},
		"design_point": map[string]any{
			"mass_flow_kg_s": 145.0,
			"tit_k":          1950.0,
			"opr":            28.0,
			"bpr":            0.57,
			"afterburner":    true,
		},
	}))
	revAfter := engOut["revision_id"].(string)
	if revAfter == revBefore {
		t.Fatalf("engine_configure_cycle did not bump revision_id (%s)", revAfter)
	}

	cur, _, err := lb.CurrentModel(context.Background())
	if err != nil {
		t.Fatalf("CurrentModel: %v", err)
	}
	if len(cur.Propulsion) == 0 {
		t.Fatalf("expected non-empty Propulsion after engine_configure_cycle")
	}
	p0 := cur.Propulsion[0]
	if p0.ID != "f135_core" {
		t.Errorf("propulsion[0].ID = %q, want f135_core", p0.ID)
	}
	if math.Abs(p0.ThrustPointCAD.X-16.6) > 1e-3 {
		t.Errorf("propulsion[0].ThrustPointCAD.X = %.3f, want 16.6", p0.ThrustPointCAD.X)
	}
	if math.Abs(p0.TITMaxK-1950.0) > 1e-3 {
		t.Errorf("propulsion[0].TITMaxK = %.1f, want 1950.0", p0.TITMaxK)
	}
	if math.Abs(p0.OPR-28.0) > 1e-3 {
		t.Errorf("propulsion[0].OPR = %.1f, want 28.0", p0.OPR)
	}
	if p0.MaxThrustN < 80_000.0 {
		t.Errorf("propulsion[0].MaxThrustN = %.1f N, expected fighter-class >= 80 kN", p0.MaxThrustN)
	}

	// Now test hardware engine coupling into flight_trim even without engine_configure_cycle.
	lb2 := livebackend.New()
	srv2 := mcp.NewServer(mcp.ServerConfig{Backend: lb2})
	callMCPTool(t, srv2, "aircraft_new_blank", map[string]any{
		"name":  "YF-29 HW Engine Trim",
		"class": "fighter",
	})
	callMCPTool(t, srv2, "wing_upsert", map[string]any{
		"id":           "main_wing",
		"role":         "main_wing",
		"symmetry":     "xz_mirror",
		"origin_cad_m": []float64{5.0, 0.0, 0.0},
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 4.8, "sweep_le_deg": 36.0, "airfoil_id": "0006"},
			map[string]any{"span_m": 6.2, "chord_m": 1.4, "sweep_le_deg": 36.0, "airfoil_id": "0006"},
		},
	})
	callMCPTool(t, srv2, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "main_f135",
		"catalog_id":   "f135_pw_100",
		"position_cad": []float64{13.0, 0.0, 0.0},
	})

	trimOut := decodeToolResult(t, callMCPTool(t, srv2, "flight_trim", map[string]any{
		"mode":       "level",
		"altitude_m": 10000.0,
		"mach":       0.85,
	}))
	stateTrim := trimOut["state_trim"].(map[string]any)
	ctrlTrim := trimOut["controls_trim"].(map[string]any)
	betaDeg := stateTrim["beta_deg"].(float64)
	throttle := ctrlTrim["throttle"].(float64)
	if math.Abs(betaDeg) > 0.5 {
		t.Errorf("symmetric cruise beta_deg = %.3f, want ~0", betaDeg)
	}
	if throttle <= 0 || throttle > 1.0 {
		t.Errorf("cruise throttle = %.3f, expected in (0, 1.0]", throttle)
	}
}

func TestBug5And6_FuselageCanopyChineAndWingOrigin(t *testing.T) {
	t.Parallel()

	lb := livebackend.New()
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb})
	callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "Chine Canopy Test",
		"class": "fighter",
	})

	callMCPTool(t, srv, "fuselage_upsert", map[string]any{
		"id":           "canopy_bubble",
		"role":         "canopy",
		"origin_cad_m": []float64{2.8, 0.0, 0.65},
		"stations": []any{
			map[string]any{"x_m": 0.0, "width_m": 0.1, "height_m": 0.1, "chine_angle_deg": 25.0},
			map[string]any{"x_m": 1.6, "width_m": 1.0, "height_m": 0.65, "chine_angle_deg": 30.0},
			map[string]any{"x_m": 3.4, "width_m": 0.2, "height_m": 0.12, "chine_angle_deg": 20.0},
		},
	})

	callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":           "twin_vtail",
		"role":         "vtail",
		"symmetry":     "xz_mirror",
		"origin_cad_m": []float64{13.5, 0.75, 0.25},
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 2.2, "sweep_le_deg": 40.0, "dihedral_deg": 62.0, "airfoil_id": "0006"},
			map[string]any{"span_m": 2.4, "chord_m": 0.8, "sweep_le_deg": 40.0, "dihedral_deg": 62.0, "airfoil_id": "0006"},
		},
	})

	cur, _, err := lb.CurrentModel(context.Background())
	if err != nil {
		t.Fatalf("CurrentModel: %v", err)
	}

	var canopy *model.FuselageSpec
	for i := range cur.Geometry.Fuselages {
		if cur.Geometry.Fuselages[i].ID == "canopy_bubble" {
			canopy = &cur.Geometry.Fuselages[i]
			break
		}
	}
	if canopy == nil {
		t.Fatalf("canopy_bubble fuselage not found")
	}
	if canopy.Name != "canopy" {
		t.Errorf("canopy.Name = %q, want %q", canopy.Name, "canopy")
	}
	if math.Abs(canopy.OriginCAD.X-2.8) > 1e-6 || math.Abs(canopy.OriginCAD.Z-0.65) > 1e-6 {
		t.Errorf("canopy.OriginCAD = %+v, want {2.8, 0, 0.65}", canopy.OriginCAD)
	}
	for i, sec := range canopy.Sections {
		if sec.Shape != "chine" {
			t.Errorf("station[%d].Shape = %q, want %q", i, sec.Shape, "chine")
		}
		if sec.ExpTop <= 0 || sec.ExpTop >= 2.0 || sec.ExpBot <= 0 || sec.ExpBot >= 2.0 {
			t.Errorf("station[%d] chine exponents ExpTop=%.3f ExpBot=%.3f, expected sharp chine in (0, 2)", i, sec.ExpTop, sec.ExpBot)
		}
	}

	var vtail *model.WingSpec
	for i := range cur.Geometry.Wings {
		if cur.Geometry.Wings[i].ID == "twin_vtail" {
			vtail = &cur.Geometry.Wings[i]
			break
		}
	}
	if vtail == nil {
		t.Fatalf("twin_vtail wing not found")
	}
	if vtail.Role != "vtail" || !vtail.Symmetric {
		t.Errorf("vtail Role=%q Symmetric=%v, want vtail/true", vtail.Role, vtail.Symmetric)
	}
	if math.Abs(vtail.OriginCAD.X-13.5) > 1e-6 || math.Abs(vtail.OriginCAD.Y-0.75) > 1e-6 || math.Abs(vtail.OriginCAD.Z-0.25) > 1e-6 {
		t.Errorf("vtail.OriginCAD = %+v, want {13.5, 0.75, 0.25}", vtail.OriginCAD)
	}
}

func TestBug7_BlankHardwareEmptyInspectCountAndClearAll(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "Clean Blank Jet",
		"class": "fighter",
	})

	// Grow fuselage before touching hardware — must NOT auto-populate defaults.
	callMCPTool(t, srv, "fuselage_upsert", map[string]any{
		"id":           "fuselage",
		"role":         "fuselage",
		"origin_cad_m": []float64{0.0, 0.0, 0.0},
		"stations": []any{
			map[string]any{"x_m": 0.0, "width_m": 0.05, "height_m": 0.05},
			map[string]any{"x_m": 8.0, "width_m": 2.4, "height_m": 1.6},
			map[string]any{"x_m": 17.7, "width_m": 1.1, "height_m": 0.9},
		},
	})

	insp := decodeToolResult(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{}))
	hwCount, hasCount := insp["hardware_count"].(float64)
	if !hasCount {
		t.Fatalf("aircraft_inspect missing hardware_count field")
	}
	if hwCount != 0 {
		t.Errorf("blank aircraft hardware_count = %.0f, want 0", hwCount)
	}

	lay := decodeToolResult(t, callMCPTool(t, srv, "hardware_layout", map[string]any{}))
	if lay["item_count"].(float64) != 0 {
		t.Errorf("blank aircraft hardware_layout item_count = %.0f, want 0", lay["item_count"].(float64))
	}

	// Add 2 items, verify hardware_count == 2, then clear_all -> 0.
	callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "radar_1",
		"catalog_id":   "aesa_an_apg_77",
		"position_cad": []float64{2.0, 0.0, 0.0},
	})
	callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "eng_1",
		"catalog_id":   "f135_pw_100",
		"position_cad": []float64{14.0, 0.0, 0.0},
	})
	insp2 := decodeToolResult(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{}))
	if insp2["hardware_count"].(float64) != 2 {
		t.Errorf("hardware_count after 2 adds = %.0f, want 2", insp2["hardware_count"].(float64))
	}

	cleared := decodeToolResult(t, callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action": "clear_all",
	}))
	if cleared["item_count"].(float64) != 0 {
		t.Errorf("item_count after clear_all = %.0f, want 0", cleared["item_count"].(float64))
	}
}

func TestBug10_SchemaClarityAndDefaultControlSlot(t *testing.T) {
	t.Parallel()

	// 1. Verify schema details in ToolSchemaRegistry.
	tools := mcp.ToolSchemaRegistry()
	byName := make(map[string]mcp.ToolDescriptor, len(tools))
	for _, td := range tools {
		byName[td.Name] = td
	}

	hi := byName["ide_human_interact"]
	props := hi.InputSchema["properties"].(map[string]any)
	actionsSchema := props["actions"].(map[string]any)
	itemsSchema := actionsSchema["items"].(map[string]any)
	if _, hasProps := itemsSchema["properties"]; !hasProps {
		t.Errorf("ide_human_interact.actions.items missing explicit inner properties schema")
	}
	tabSchema := props["tab"].(map[string]any)
	tabEnum, hasEnum := tabSchema["enum"].([]string)
	if !hasEnum || len(tabEnum) < 5 {
		t.Errorf("ide_human_interact.tab missing enum, got %+v", tabSchema)
	}
	shotDesc := props["screenshot_path"].(map[string]any)["description"].(string)
	if !strings.Contains(shotDesc, "TempDir") && !strings.Contains(shotDesc, "temp") {
		t.Errorf("ide_human_interact.screenshot_path description should mention os.TempDir() containment: %q", shotDesc)
	}

	for _, toolName := range []string{"wing_upsert", "fuselage_upsert"} {
		td := byName[toolName]
		if !strings.Contains(td.Description, "+X") || !strings.Contains(td.Description, "+Y") || !strings.Contains(td.Description, "+Z") {
			t.Errorf("%s description missing CAD coordinate axes (+X aft, +Y right, +Z up): %q", toolName, td.Description)
		}
		p := td.InputSchema["properties"].(map[string]any)
		if _, ok := p["recompute_ref"]; !ok {
			t.Errorf("%s schema missing recompute_ref property", toolName)
		}
	}

	hwProps := byName["hardware_place_or_move"].InputSchema["properties"].(map[string]any)
	hwActions := hwProps["action"].(map[string]any)["enum"].([]string)
	hasClearAll := false
	for _, a := range hwActions {
		if a == "clear_all" {
			hasClearAll = true
			break
		}
	}
	if !hasClearAll {
		t.Errorf("hardware_place_or_move.action enum missing clear_all: %v", hwActions)
	}

	// 2. Verify default ControlSlot assignment when control_slot is omitted.
	lb := livebackend.New()
	srv := mcp.NewServer(mcp.ServerConfig{Backend: lb})
	callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "Control Slot Test",
		"class": "fighter",
	})

	cases := []struct {
		id       string
		surfType string
		wantSlot model.ControlSlot
	}{
		{"cs_elev", "elevator", model.SlotElevator},
		{"cs_stab", "stabilator", model.SlotElevator},
		{"cs_ail", "aileron", model.SlotAileron},
		{"cs_flpr", "flaperon", model.SlotAileron},
		{"cs_rud", "rudder", model.SlotRudder},
		{"cs_flap", "plain_flap", model.SlotFlap},
		{"cs_slat", "slat", model.SlotSlat},
		{"cs_sb", "speedbrake", model.SlotSpeedbrake},
		{"cs_spoil", "spoiler", model.SlotLeftSpoiler},
		{"cs_elevon", "elevon", model.SlotLeftElevon},
	}

	for _, tc := range cases {
		callMCPTool(t, srv, "control_surface_upsert", map[string]any{
			"id":                 tc.id,
			"parent_wing_id":     "main_wing",
			"type":               tc.surfType,
			"eta_inboard":        0.1,
			"eta_outboard":       0.8,
			"chord_fraction":     0.25,
			"min_deflection_deg": -25.0,
			"max_deflection_deg": 25.0,
		})
	}

	cur, _, err := lb.CurrentModel(context.Background())
	if err != nil {
		t.Fatalf("CurrentModel: %v", err)
	}
	gotByID := make(map[string]model.ControlSlot, len(cur.Geometry.Controls))
	for _, c := range cur.Geometry.Controls {
		gotByID[c.ID] = c.Slot
	}
	for _, tc := range cases {
		if got := gotByID[tc.id]; got != tc.wantSlot {
			t.Errorf("control %q (%s) slot = %d, want %d", tc.id, tc.surfType, got, tc.wantSlot)
		}
	}
}
