//go:build internal_research

package livebackend_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
)

func exerciseAdvancedMCPTools(t *testing.T, tmp string, called map[string]bool, call mcpToolCallFn) {
	t.Helper()

	// =========================================================================
	// 11. App-Debugging & Deep Introspection Tools (5)
	// =========================================================================
	// 11a. Headless fallback path (explicitly pass nonexistent socket so test is deterministic even if live IDE is running)
	noSock := filepath.Join(tmp, "no-such-ide.sock")
	_, dbgStateHeadless := call("ide_debug_state", map[string]any{"socket_path": noSock, "include_runtime": true})
	if dbgStateHeadless["mode"] != "headless" {
		t.Fatalf("expected headless fallback mode when no IDE attached, got %+v", dbgStateHeadless)
	}

	_, dbgCtrlHeadless := call("ide_debug_control", map[string]any{"socket_path": noSock, "aircraft": "c172", "mode": "aero"})
	if dbgCtrlHeadless["mode"] != "headless" {
		t.Fatalf("expected headless fallback on ide_debug_control, got %+v", dbgCtrlHeadless)
	}

	shotCtrHeadless, _ := call("ide_debug_screenshot", map[string]any{
		"socket_path":          noSock,
		"target":               "viewport",
		"view":                 "iso",
		"width_px":             256.0,
		"height_px":            160.0,
		"return_inline_base64": true,
	})
	if len(shotCtrHeadless.Content) < 2 || shotCtrHeadless.Content[1].Type != "image" {
		t.Fatalf("ide_debug_screenshot headless fallback missing image block")
	}
	shotPng, err := base64.StdEncoding.DecodeString(shotCtrHeadless.Content[1].Data)
	if err != nil {
		t.Fatalf("ide_debug_screenshot base64 decode: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(shotPng)); err != nil {
		t.Fatalf("ide_debug_screenshot PNG decode failed: %v", err)
	}

	// 11b. Live Unix socket IPC path for ide_debug_state / ide_debug_control / ide_debug_screenshot
	mockSock := filepath.Join(tmp, "ide-mock.sock")
	ln, err := net.Listen("unix", mockSock)
	if err != nil {
		t.Fatalf("listen mock IDE socket: %v", err)
	}
	defer ln.Close()
	go func() {
		// Pre-encode a tiny valid 4x4 PNG for ide.debug_screenshot
		img := image.NewRGBA(image.Rect(0, 0, 4, 4))
		img.Set(0, 0, color.RGBA{R: 255, G: 128, B: 64, A: 255})
		var pbuf bytes.Buffer
		_ = png.Encode(&pbuf, img)
		b64 := base64.StdEncoding.EncodeToString(pbuf.Bytes())

		for i := 0; i < 5; i++ {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadBytes('\n')
			var req map[string]any
			_ = json.Unmarshal(line, &req)
			method, _ := req["method"].(string)
			var res map[string]any
			switch method {
			case "ide.debug_state":
				res = map[string]any{"active_mode": "cad", "fps": 60.0, "active_aircraft": "C172"}
			case "ide.debug_control":
				res = map[string]any{"ok": true, "mode": "radar"}
			case "ide.debug_screenshot":
				res = map[string]any{"mode": "radar", "png_base64": b64}
			case "ide.human_interact":
				res = map[string]any{"component_count": 4, "active_tab": "cad", "shading": "matte", "xray": false}
			case "ide.human_usability_audit":
				res = map[string]any{"overall_pass": true, "passed_checks": 7, "total_checks": 7}
			}
			raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req["id"], "result": res})
			_, _ = conn.Write(append(raw, '\n'))
			_ = conn.Close()
		}
	}()

	_, ipcState := call("ide_debug_state", map[string]any{"socket_path": mockSock})
	if ipcState["attached"] != true {
		t.Fatalf("expected ide_debug_state attached=true via mock IPC, got %+v", ipcState)
	}
	_, ipcCtrl := call("ide_debug_control", map[string]any{"socket_path": mockSock, "mode": "radar", "shading": "rcs"})
	if ipcCtrl["attached"] != true || ipcCtrl["applied"] != true {
		t.Fatalf("expected ide_debug_control attached=true applied=true via mock IPC, got %+v", ipcCtrl)
	}
	ipcShot, ipcShotMeta := call("ide_debug_screenshot", map[string]any{"socket_path": mockSock, "target": "viewport"})
	if ipcShotMeta["attached"] != true || len(ipcShot.Content) < 2 || ipcShot.Content[1].Type != "image" {
		t.Fatalf("expected ide_debug_screenshot attached=true with image block, got %+v", ipcShotMeta)
	}
	_, ipcHuman := call("ide_human_interact", map[string]any{"socket_path": mockSock, "human_mode": true, "action": "scroll_zoom", "scroll_y": -120})
	if ipcHuman["attached"] != true || ipcHuman["human_mode"] != true {
		t.Fatalf("expected ide_human_interact attached=true human_mode=true, got %+v", ipcHuman)
	}
	_, ipcAudit := call("ide_human_usability_audit", map[string]any{"socket_path": mockSock, "human_mode": true})
	if ipcAudit["attached"] != true || ipcAudit["overall_pass"] != true {
		t.Fatalf("expected ide_human_usability_audit overall_pass=true, got %+v", ipcAudit)
	}

	// 11c. debug_physics_trace across key subsystems
	for _, sub := range []string{"geom", "aero_l0", "aero_l2", "aero_l3", "flight_6dof", "radar_rcs", "blueprint_dfm"} {
		_, traceOut := call("debug_physics_trace", map[string]any{"subsystem": sub})
		if traceOut["pass"] != true || traceOut["nan_count"].(float64) != 0 || traceOut["inf_count"].(float64) != 0 {
			t.Fatalf("debug_physics_trace(%s) failed: %+v", sub, traceOut)
		}
	}

	// 11d. debug_self_check across all 5 reference aircraft
	_, selfOut := call("debug_self_check", map[string]any{
		"include_tdp":   true,
		"include_radar": true,
	})
	if selfOut["overall_pass"] != true {
		t.Fatalf("debug_self_check failed: %+v", selfOut)
	}
	acChecks, ok := selfOut["aircraft_checks"].([]any)
	if !ok || len(acChecks) != 5 {
		t.Fatalf("expected 5 reference aircraft in debug_self_check, got %d", len(acChecks))
	}

	// =========================================================================
	// 12. GPU Generative Part Evolution & SIMP Topology Tools (4)
	// =========================================================================
	call("evo_probe_hardware", map[string]any{"workload_score": 2000.0})

	_, evoOut := call("evo_run_part_evolution", map[string]any{
		"part":          "airfoil_cst",
		"backend":       "cpu",
		"use_surrogate": true,
		"population":    8.0,
		"generations":   3.0,
		"seed":          42.0,
	})
	if evoOut["pareto_count"].(float64) < 1 {
		t.Fatalf("evo_run_part_evolution expected pareto_count >= 1, got %+v", evoOut)
	}
	bestCand := evoOut["best"].(map[string]any)
	bestGenome := bestCand["genome"].([]any)

	_, simpOut := call("evo_topology_optimize_rib", map[string]any{
		"load_case":     "wing_rib",
		"nx":            16.0,
		"ny":            8.0,
		"volume_frac":   0.45,
		"max_iter":      15.0,
		"gyroid_infill": true,
	})
	if simpOut["stiffness_gain_pct"].(float64) <= 0 {
		t.Fatalf("evo_topology_optimize_rib expected positive stiffness gain, got %+v", simpOut)
	}

	call("evo_apply_candidate", map[string]any{
		"part":         "airfoil_cst",
		"candidate_id": "best_audit_cst",
		"genome":       bestGenome,
		"rationale":    "apply evolved CST airfoil",
	})

	// =========================================================================
	// 13. Competitor-Parity Aeroelastic, Thermal, Sizing, ISAR & Airfoil Lab (5)
	// =========================================================================
	_, fsiOut := call("comp_aeroelastic_fsi", map[string]any{
		"mach":       0.50,
		"alpha_deg":  3.0,
		"altitude_m": 6000.0,
	})
	if fsiOut["converged"] != true {
		t.Fatalf("comp_aeroelastic_fsi did not converge: %+v", fsiOut)
	}

	_, thermOut := call("comp_thermal_soak", map[string]any{
		"mach":       2.2,
		"altitude_m": 15000.0,
		"turbulent":  true,
	})
	if thermOut["peak_eq_temp_k"].(float64) < 350.0 {
		t.Fatalf("comp_thermal_soak unexpected peak_eq_temp_k: %+v", thermOut)
	}

	_, sizingOut := call("comp_sizing_constraints", map[string]any{
		"propulsion":      "piston_prop",
		"v_stall_m_s":     26.0,
		"takeoff_field_m": 600.0,
		"cruise_mach":     0.22,
		"cruise_alt_m":    2500.0,
	})
	if sizingOut["curve_count"].(float64) < 3 {
		t.Fatalf("comp_sizing_constraints expected >= 3 curves, got %+v", sizingOut)
	}

	_, isarOut := call("comp_isar_image", map[string]any{
		"center_freq_hz": 10e9,
		"bandwidth_hz":   1.5e9,
		"n_freq":         16.0,
		"n_aspect":       16.0,
		"top_k":          5.0,
	})
	if isarOut["grid_nx"].(float64) < 8 {
		t.Fatalf("comp_isar_image unexpected grid_nx: %+v", isarOut)
	}

	_, afLabOut := call("comp_airfoil_lab", map[string]any{
		"airfoils":         []string{"0012", "2412"},
		"reynolds":         3e6,
		"mach":             0.20,
		"alpha_deg":        []float64{0.0, 2.0, 4.0},
		"include_propwash": true,
	})
	if _, hasPropwash := afLabOut["propwash_samples"]; !hasPropwash {
		t.Fatalf("comp_airfoil_lab missing propwash_samples")
	}

	// =========================================================================
	// 14. Aerospace PBR Materials, 300+ Catalog, Livery & Custom Logo Decals (5)
	// =========================================================================
	_, catOut := call("material_catalog", map[string]any{})
	if catOut["count"].(float64) < 12 {
		t.Fatalf("material_catalog expected >= 12 materials, got %+v", catOut)
	}
	matList := catOut["materials"].([]any)
	firstMatID := matList[0].(map[string]any)["id"].(string)

	_, aeroMatSearch := call("materials_catalog_search_and_import", map[string]any{
		"action":   "search",
		"query":    "inconel",
		"category": "superalloy",
		"limit":    10,
	})
	if aeroMatSearch["total_catalog"].(float64) < 300 || aeroMatSearch["count"].(float64) < 5 {
		t.Fatalf("materials_catalog_search_and_import expected >=300 catalog and >=5 inconel hits, got %+v", aeroMatSearch)
	}
	_, aeroMatImport := call("materials_catalog_search_and_import", map[string]any{
		"action":  "import",
		"format":  "json",
		"content": `{"id":"mcp_test_alloy","name":"MCP Test Alloy","category":"titanium","density_kg_m3":4450,"youngs_modulus_gpa":114,"poisson_ratio":0.33,"yield_strength_mpa":900,"ultimate_strength_mpa":980,"max_service_temp_k":700}`,
	})
	if aeroMatImport["imported_count"].(float64) != 1 {
		t.Fatalf("materials_catalog_search_and_import import failed: %+v", aeroMatImport)
	}

	_, presetOut := call("livery_apply_preset", map[string]any{
		"preset_id":     "have_glass_v",
		"tail_number":   "AF 26-007",
		"squadron_name": "Aperture Test Squadron",
	})
	if presetOut["preset_id"] != "have_glass_v" || presetOut["tail_number"] != "AF 26-007" {
		t.Fatalf("livery_apply_preset unexpected result: %+v", presetOut)
	}

	_, assignOut := call("material_assign", map[string]any{
		"role":        "main_wing",
		"material_id": firstMatID,
	})
	if assignOut["role"] != "main_wing" {
		t.Fatalf("material_assign unexpected result: %+v", assignOut)
	}

	// Add procedural marking + custom PNG logo decal, then render with active livery
	call("livery_add_logo_decal", map[string]any{
		"kind":     "star_and_bars_lowvis",
		"surface":  "fuselage_side",
		"width_m":  0.8,
		"height_m": 0.4,
	})
	logoImg := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			logoImg.Set(x, y, color.RGBA{R: 40, G: 180, B: 255, A: 255})
		}
	}
	var logoBuf bytes.Buffer
	_ = png.Encode(&logoBuf, logoImg)
	_, logoOut := call("livery_add_logo_decal", map[string]any{
		"kind":       "custom_png_logo",
		"surface":    "tail_fin",
		"png_base64": base64.StdEncoding.EncodeToString(logoBuf.Bytes()),
		"width_m":    0.6,
		"height_m":   0.6,
	})
	if logoOut["total_decals"].(float64) < 2 {
		t.Fatalf("livery_add_logo_decal expected total_decals >= 2, got %+v", logoOut)
	}
	// Re-render viewport with active PBR livery & custom logo applied
	livRen, _ := call("render_viewport", map[string]any{
		"view":                 "iso_front_right",
		"width_px":             256.0,
		"height_px":            160.0,
		"return_inline_base64": true,
	})
	if len(livRen.Content) < 2 || livRen.Content[1].Type != "image" {
		t.Fatalf("render_viewport with livery missing image block")
	}

	// =========================================================================
	// 15. Blank-Scratch Modeling, Kinematics, MMPDS Allowables & PLM (8)
	// =========================================================================
	_, blankOut := call("aircraft_new_blank", map[string]any{
		"name":      "Scratch Stealth Demonstrator",
		"class":     "fighter",
		"rationale": "start blank fighter design from scratch",
	})
	if blankOut["wing_count"].(float64) != 0 || blankOut["fuselage_count"].(float64) != 0 ||
		blankOut["hardware_count"].(float64) != 0 || blankOut["moving_part_count"].(float64) != 0 {
		t.Fatalf("aircraft_new_blank expected 0-part blank canvas, got: %+v", blankOut)
	}

	_, kinListOut := call("kinematics_list", map[string]any{})
	if kinListOut["part_count"].(float64) != 0 {
		t.Fatalf("kinematics_list on empty blank expected 0 moving parts, got %+v", kinListOut)
	}

	_, upsertPartOut := call("kinematics_upsert_part", map[string]any{
		"id":             "custom_speedbrake",
		"name":           "Dorsal Speedbrake",
		"kind":           "speedbrake",
		"hinge_origin_m": []float64{6.5, 0.0, 0.75},
		"hinge_axis":     []float64{0.0, 1.0, 0.0},
		"min_angle_deg":  0.0,
		"max_angle_deg":  55.0,
		"symmetric":      false,
		"dimensions_m":   []float64{1.2, 0.8, 0.06},
	})
	if upsertPartOut["articulated_mesh_count"].(float64) < 1 {
		t.Fatalf("kinematics_upsert_part expected articulated meshes, got %+v", upsertPartOut)
	}

	_, deflOut := call("kinematics_set_deflection", map[string]any{
		"part_id":         "custom_speedbrake",
		"angle_deg":       45.0,
		"animation_phase": 0.5,
	})
	pDeltas := deflOut["physics_deltas"].(map[string]any)
	if pDeltas["delta_cd0"].(float64) <= 0 {
		t.Fatalf("kinematics_set_deflection expected positive delta_cd0 for deployed speedbrake, got %+v", pDeltas)
	}

	_, clashOut := call("kinematics_check_clash", map[string]any{
		"steps": 6.0,
	})
	if _, hasClear := clashOut["clear"]; !hasClear {
		t.Fatalf("kinematics_check_clash missing clear flag: %+v", clashOut)
	}

	_, allowOut := call("allowables_query", map[string]any{
		"material_id":        "IM7/8552 CFRP Quasi-Iso",
		"basis":              "A",
		"temp_k":             366.0,
		"wet":                true,
		"applied_stress_mpa": 220.0,
		"safety_factor":      1.5,
		"failure_mode":       "fcy",
	})
	allowRec := allowOut["allowable"].(map[string]any)
	if allowRec["ftu_mpa"].(float64) <= 0 || allowRec["basis"] != "A" {
		t.Fatalf("allowables_query unexpected result: %+v", allowOut)
	}
	if _, hasMoS := allowOut["mos"]; !hasMoS {
		t.Fatalf("allowables_query missing computed MoS: %+v", allowOut)
	}

	_, plmVerOut := call("plm_requirements_verify", map[string]any{
		"class":             "fighter",
		"baseline_revision": "rev-baseline-0000",
		"mach_cruise":       1.2,
		"altitude_m":        12000.0,
	})
	plmRep := plmVerOut["report"].(map[string]any)
	if plmRep["total_count"].(float64) < 5 || plmRep["suspect_count"].(float64) < 1 {
		t.Fatalf("plm_requirements_verify unexpected report: %+v", plmRep)
	}

	_, ecnOut := call("plm_ecn_create", map[string]any{
		"title":          "Add dorsal speedbrake and update wingbox laminate",
		"description":    "Incorporates dorsal speedbrake mechanism and IM7/8552 CFRP allowables baseline",
		"rationale":      "REQ-PERF-001 / REQ-STRC-001",
		"affected_parts": []string{"main_wing", "custom_speedbrake"},
		"author":         "lead-plm-allow",
		"transition_to":  "Approved",
	})
	ecnRec := ecnOut["ecn"].(map[string]any)
	if ecnRec["id"] != "ECN-0001" || ecnRec["status"] != "Approved" {
		t.Fatalf("plm_ecn_create unexpected ECN: %+v", ecnRec)
	}

	// =========================================================================
	// 3D Hardware Packaging, Propulsion Integration & X-Ray Cutaway (4 tools)
	// =========================================================================
	_, hwCatOut := call("hardware_catalog", map[string]any{
		"category": "engine",
	})
	if hwCatOut["count"].(float64) < 5 {
		t.Fatalf("hardware_catalog expected >=5 engines, got %+v", hwCatOut)
	}

	_, hwLayOut := call("hardware_layout", map[string]any{
		"mach": 0.90,
	})
	if hwLayOut["item_count"].(float64) != 0 {
		t.Fatalf("hardware_layout expected 0 hardware items on blank aircraft, got %+v", hwLayOut)
	}

	_, hwAddOut := call("hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "ext_drop_tank_test",
		"catalog_id":   "drop_tank_370gal",
		"position_cad": []float64{6.5, 2.4, -0.8},
		"symmetric":    true,
		"mach":         0.95,
	})
	hwDeltas := hwAddOut["coupled_deltas"].(map[string]any)
	if hwDeltas["delta_cd0"].(float64) <= 0 || hwDeltas["delta_rcs_db"].(float64) <= 0 {
		t.Fatalf("hardware_place_or_move expected positive drag & RCS deltas for external drop tank, got %+v", hwDeltas)
	}

	_, hwAuditOut := call("hardware_audit_packaging", map[string]any{
		"clearance_m": 0.01,
		"mach":        0.95,
	})
	if _, ok := hwAuditOut["packaging"].(map[string]any); !ok {
		t.Fatalf("hardware_audit_packaging missing packaging report: %+v", hwAuditOut)
	}

	_, certifyOut := call("aircraft_certify_build", map[string]any{
		"output_dir": filepath.Join(tmp, "certify"),
	})
	if _, ok := certifyOut["certifiable"].(bool); !ok {
		t.Fatalf("aircraft_certify_build missing certifiable bool: %+v", certifyOut)
	}
	if pngPath, _ := certifyOut["contact_sheet_png"].(string); pngPath == "" {
		t.Fatalf("aircraft_certify_build missing contact_sheet_png: %+v", certifyOut)
	}

	// Blender 5.1+ Cycles Studio PBR render (fast 320x320@16spp when blender is in PATH)
	called["render_cycles_studio"] = true
	if _, _, hasBlender := cycles.Available(); hasBlender {
		_, cyclesOut := call("render_cycles_studio", map[string]any{
			"preset":      "studio_dark",
			"width":       320,
			"height":      320,
			"samples":     16,
			"output_path": filepath.Join(tmp, "cycles_all_tools.png"),
		})
		if pngPath, _ := cyclesOut["png_path"].(string); pngPath == "" {
			t.Fatalf("render_cycles_studio missing png_path: %+v", cyclesOut)
		}
	}

	// 360° Articulated Studio Video Renderer (fast bundle dry-run in CI)
	called["render_showcase_video"] = true
	_, videoOut := call("render_showcase_video", map[string]any{
		"backend":      "bundle",
		"choreography": "showcase_360",
		"preset":       "studio_dark",
		"width":        640,
		"height":       360,
		"fps":          12,
		"duration_sec": 2.0,
		"output_path":  filepath.Join(tmp, "video_bundle_all_tools"),
	})
	if bundleDir, _ := videoOut["bundle_dir"].(string); bundleDir == "" {
		t.Fatalf("render_showcase_video missing bundle_dir: %+v", videoOut)
	}

	// Mechatronics frames/fasteners/joints/.np-board + programmable controller tools
	called["mechatronics_assembly_edit"] = true
	_, mechOut := call("mechatronics_assembly_edit", map[string]any{"action": "inspect"})
	if fc, _ := mechOut["fastener_count"].(float64); fc < 10 {
		t.Fatalf("mechatronics_assembly_edit expected fasteners, got %+v", mechOut)
	}

	called["controller_bench_test"] = true
	_, benchOut := call("controller_bench_test", map[string]any{
		"scenario":   "step_pitch",
		"duration_s": 2.0,
		"rate_hz":    200,
	})
	if pass, _ := benchOut["pass"].(bool); !pass {
		t.Fatalf("controller_bench_test expected pass=true, got %+v", benchOut)
	}

	called["controller_export_c99"] = true
	_, c99Out := call("controller_export_c99", map[string]any{"func_prefix": "ap_test", "include_real_drivers": true})
	if src, _ := c99Out["c99_source"].(string); !strings.Contains(src, "void ap_test_step(") {
		t.Fatalf("controller_export_c99 missing step function: %+v", c99Out)
	}
	if drv, _ := c99Out["driver_header"].(string); !strings.Contains(drv, "np_arinc429_encode_bnr") {
		t.Fatalf("controller_export_c99 missing real hardware driver header: %+v", c99Out)
	}

	called["hardware_control_api"] = true
	_, hwapiOut := call("hardware_control_api", map[string]any{"catalog_id": "f119_pw_100"})
	if mode, _ := hwapiOut["mode"].(string); mode != "catalog_part" {
		t.Fatalf("hardware_control_api unexpected mode: %+v", hwapiOut)
	}
	_, hwapiAll := call("hardware_control_api", map[string]any{})
	if mode, _ := hwapiAll["mode"].(string); mode != "active_aircraft_layout" {
		t.Fatalf("hardware_control_api layout unexpected mode: %+v", hwapiAll)
	}

	// Enterprise Roadmap Phases 9-16 Tools
	called["mass_sawe_statement"] = true
	_, saweOut := call("mass_sawe_statement", map[string]any{"max_fuel_kg": 3200.0})
	if saweOut["ledger"] == nil || saweOut["envelope"] == nil {
		t.Fatalf("mass_sawe_statement missing ledger/envelope: %+v", saweOut)
	}

	called["geom_cpacs_export"] = true
	_, cpacsOut := call("geom_cpacs_export", map[string]any{})
	if x, _ := cpacsOut["xml"].(string); !strings.Contains(x, "<cpacs") {
		t.Fatalf("geom_cpacs_export missing cpacs XML")
	}

	called["safety_fta_evaluate"] = true
	_, ftaOut := call("safety_fta_evaluate", map[string]any{"severity": "catastrophic"})
	if ftaOut["fta"] == nil {
		t.Fatalf("safety_fta_evaluate missing fta")
	}

	called["cert_physics_audit"] = true
	_, certOut := call("cert_physics_audit", map[string]any{"cba_mach": 0.85, "cba_aoa_deg": 6.0})
	if certOut["bird_strike"] == nil || certOut["do330_kit"] == nil {
		t.Fatalf("cert_physics_audit incomplete: %+v", certOut)
	}

	called["avionics_ima_afdx_audit"] = true
	_, imaOut := call("avionics_ima_afdx_audit", map[string]any{"major_frame_ms": 20.0})
	if imaOut["arinc653"] == nil || imaOut["afdx_network"] == nil {
		t.Fatalf("avionics_ima_afdx_audit incomplete: %+v", imaOut)
	}

	called["ftm_campbell_flutter"] = true
	_, ftmOut := call("ftm_campbell_flutter", map[string]any{"inject_freq_hz": 12.5})
	if ftmOut["flutter_mode"] == nil {
		t.Fatalf("ftm_campbell_flutter missing flutter_mode: %+v", ftmOut)
	}

	called["sustainability_lca_run"] = true
	_, lcaOut := call("sustainability_lca_run", map[string]any{"pathway": "ptl_saf"})
	if lcaOut["lca"] == nil {
		t.Fatalf("sustainability_lca_run missing lca: %+v", lcaOut)
	}

	called["sovereign_abac_audit"] = true
	_, sovOut := call("sovereign_abac_audit", map[string]any{"marking": "EU-DUAL-USE", "eu_person": true})
	if valid, _ := sovOut["chain_valid"].(bool); !valid {
		t.Fatalf("sovereign_abac_audit chain invalid: %+v", sovOut)
	}

	called["airframe_copilot_and_bugs"] = true
	_, cmtOut := call("airframe_copilot_and_bugs", map[string]any{
		"action":   "add_comment",
		"part_id":  "wing_main",
		"x_m":      6.0,
		"y_m":      1.5,
		"z_m":      0.0,
		"severity": "WARN",
		"title":    "Check root spar",
		"body":     "Verify spar cap gauge",
	})
	if cmtOut["comment"] == nil {
		t.Fatalf("airframe_copilot_and_bugs add_comment failed: %+v", cmtOut)
	}
	_, copOut := call("airframe_copilot_and_bugs", map[string]any{"action": "scan"})
	if copOut["copilot"] == nil || copOut["bugs"] == nil {
		t.Fatalf("airframe_copilot_and_bugs scan missing copilot/bugs: %+v", copOut)
	}

	called["vehicle_systems_control"] = true
	_, vsQuick := call("vehicle_systems_control", map[string]any{"action": "quick_start"})
	if online, _ := vsQuick["computer_online"].(bool); !online {
		t.Fatalf("vehicle_systems_control quick_start expected computer_online=true: %+v", vsQuick)
	}
	_, _ = call("vehicle_systems_control", map[string]any{"action": "set_detent", "widget_id": "flaps", "detent_index": 2})
	_, _ = call("vehicle_systems_control", map[string]any{"action": "set_analog", "axis": "throttle", "value": 0.8})
	_, _ = call("vehicle_systems_control", map[string]any{"action": "step", "dt_sec": 1.0})
	_, vsPop := call("vehicle_systems_control", map[string]any{"action": "pop_breaker", "breaker_id": "AVIONICS_FC"})
	if online, _ := vsPop["computer_online"].(bool); online {
		t.Fatalf("vehicle_systems_control pop_breaker(AVIONICS_FC) expected computer_online=false: %+v", vsPop)
	}
	_, _ = call("vehicle_systems_control", map[string]any{"action": "reset_breaker", "breaker_id": "AVIONICS_FC"})
	_, _ = call("vehicle_systems_control", map[string]any{"action": "inject_fault", "fault": "rupture_hyd_pipe"})
	_, _ = call("vehicle_systems_control", map[string]any{"action": "inject_fault", "fault": "clear_faults"})
	_, _ = call("vehicle_systems_control", map[string]any{"action": "set_switch", "switch_id": "crossfeed", "on": true})
	_, _ = call("vehicle_systems_control", map[string]any{"action": "status"})
	_, _ = call("vehicle_systems_control", map[string]any{"action": "cold_and_dark"})

	called["import_step_inspect"] = true
	_, stepOut := call("import_step_inspect", map[string]any{
		"step_text": "ISO-10303-21;\nHEADER;\nFILE_SCHEMA(('AP242_MANAGED_MODEL_BASED_3D_ENGINEERING_MIM_LF'));\nENDSEC;\nDATA;\n#1=(LENGTH_UNIT()NAMED_UNIT(*)SI_UNIT(.MILLI.,.METRE.));\n#10=CARTESIAN_POINT('A',(0.,0.,0.));\n#11=CARTESIAN_POINT('B',(500.,250.,100.));\nENDSEC;\nEND-ISO-10303-21;\n",
	})
	if ec, _ := stepOut["entity_count"].(float64); ec < 3 {
		t.Fatalf("import_step_inspect expected >=3 entities: %+v", stepOut)
	}

	// Reload a populated reference aircraft before assembly clash & BOM checks
	// (section 15 above switched the active model to a 0-part blank canvas).
	call("project_create", map[string]any{
		"path":     filepath.Join(tmp, "clash_bom_audit.aperture"),
		"name":     "5th-Gen Clash & BOM Audit",
		"template": "5thgen_stealth",
	})

	called["check_assembly_clash"] = true
	_, asmClashOut := call("check_assembly_clash", map[string]any{"min_clearance_mm": 5.0})
	if ic, _ := asmClashOut["item_count"].(float64); ic < 1 {
		t.Fatalf("check_assembly_clash expected >=1 items: %+v", asmClashOut)
	}

	called["export_airframe_bom"] = true
	_, bomOut := call("export_airframe_bom", map[string]any{"format": "json"})
	if sha, _ := bomOut["sha256"].(string); len(sha) != 64 {
		t.Fatalf("export_airframe_bom expected 64-hex sha256: %+v", bomOut)
	}
}

func verifyTDPZipContents(t *testing.T, zipPath string) {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open TDP zip %s: %v", zipPath, err)
	}
	defer zr.Close()

	var hasPDF, hasDXF, hasSTEP, hasBOM, hasCMM bool
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		data, _ := io.ReadAll(rc)
		_ = rc.Close()

		lower := strings.ToLower(f.Name)
		s := string(data)
		switch {
		case strings.HasSuffix(lower, ".pdf"):
			if strings.Contains(s, "%PDF-1.4") && strings.Contains(s, "pdfaid:part") {
				hasPDF = true
			}
		case strings.HasSuffix(lower, ".dxf"):
			if strings.Contains(s, "SECTION") && strings.Contains(s, "ENTITIES") {
				hasDXF = true
			}
		case strings.HasSuffix(lower, ".stp") || strings.HasSuffix(lower, ".step"):
			if strings.Contains(s, "ISO-10303-21;") && strings.Contains(s, "AP242") {
				hasSTEP = true
			}
		case strings.Contains(lower, "bom"):
			if len(data) > 20 {
				hasBOM = true
			}
		case strings.Contains(lower, "cmm") || strings.HasSuffix(lower, ".qif") || strings.HasSuffix(lower, ".dmis"):
			if len(data) > 20 {
				hasCMM = true
			}
		}
	}
	if !hasPDF || !hasDXF || !hasSTEP || !hasBOM || !hasCMM {
		t.Fatalf("TDP zip missing required artifacts: pdf=%v dxf=%v step=%v bom=%v cmm=%v", hasPDF, hasDXF, hasSTEP, hasBOM, hasCMM)
	}
}
