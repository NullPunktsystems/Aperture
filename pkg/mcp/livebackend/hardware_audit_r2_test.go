//go:build internal_research

package livebackend_test

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
)

func TestHardwareCatalog93ItemsAndFiltersViaMCP(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	allOut := decodeToolJSON(t, callMCPTool(t, srv, "hardware_catalog", map[string]any{}))
	totalCount := int(allOut["count"].(float64))
	if totalCount < 93 {
		t.Fatalf("hardware_catalog count = %d, want >= 93", totalCount)
	}
	if tot := int(allOut["total_catalog_count"].(float64)); tot != totalCount {
		t.Errorf("total_catalog_count = %d, want %d", tot, totalCount)
	}
	catCounts, ok := allOut["category_counts"].(map[string]any)
	if !ok || len(catCounts) != 7 {
		t.Fatalf("expected 7 category_counts entries, got %+v", allOut["category_counts"])
	}

	// Verify manufacturer filter surfaces OEM engines with NozzleStyle & dry/AB thrust.
	pwOut := decodeToolJSON(t, callMCPTool(t, srv, "hardware_catalog", map[string]any{
		"category":     "engine",
		"manufacturer": "Pratt",
	}))
	if int(pwOut["count"].(float64)) < 1 {
		t.Fatalf("expected >= 1 Pratt & Whitney engine, got %+v", pwOut)
	}
	entries := pwOut["entries"].([]any)
	firstEng := entries[0].(map[string]any)
	if firstEng["nozzle_style"] == nil || firstEng["nozzle_style"] == "" {
		t.Errorf("OEM engine missing nozzle_style: %+v", firstEng)
	}
	if dry, _ := firstEng["dry_thrust_kn"].(float64); dry <= 0 {
		t.Errorf("OEM engine missing positive dry_thrust_kn: %+v", firstEng)
	}

	// Verify ATA chapter & free-text query filters.
	ataOut := decodeToolJSON(t, callMCPTool(t, srv, "hardware_catalog", map[string]any{
		"ata_chapter": "27",
	}))
	if int(ataOut["count"].(float64)) < 1 {
		t.Errorf("expected >= 1 ATA-27 flight control actuator entry, got %+v", ataOut)
	}
	queryOut := decodeToolJSON(t, callMCPTool(t, srv, "hardware_catalog", map[string]any{
		"query": "AESA",
	}))
	if int(queryOut["count"].(float64)) < 1 {
		t.Errorf("expected >= 1 AESA radar match for query=AESA, got %+v", queryOut)
	}
}

func TestHardwareSpawnAllCategoriesAndEngineCycleViaMCP(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "Catalog Spawn Test",
		"class": "fighter",
	})

	// Pick one representative item from every category plus key ATA/OEM archetypes.
	allEntries := hardware.Catalog()
	byCat := make(map[hardware.Category]hardware.CatalogEntry, 7)
	for _, e := range allEntries {
		if _, exists := byCat[e.Category]; !exists {
			byCat[e.Category] = e
		}
	}
	if len(byCat) != 7 {
		t.Fatalf("expected 7 categories in hardware.Catalog(), got %d", len(byCat))
	}

	for cat, entry := range byCat {
		t.Run("spawn_"+string(cat)+"_"+entry.ID, func(t *testing.T) {
			out := decodeToolJSON(t, callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
				"action":       "add",
				"catalog_id":   entry.ID,
				"position_cad": []float64{5.0, 0.0, 0.0},
			}))
			assertSpatialFeedbackPresent(t, "hardware_place_or_move("+entry.ID+")", out)

			bb := out["part_bbox_m"].(map[string]any)
			minPt := bb["min"].([]any)
			maxPt := bb["max"].([]any)
			for axis := 0; axis < 3; axis++ {
				lo := minPt[axis].(float64)
				hi := maxPt[axis].(float64)
				if math.IsNaN(lo) || math.IsInf(lo, 0) || math.IsNaN(hi) || math.IsInf(hi, 0) || hi <= lo {
					t.Errorf("%s axis %d invalid bbox [%v, %v]", entry.ID, axis, lo, hi)
				}
			}

			addedSpec, ok := out["added_spec"].(map[string]any)
			if !ok {
				t.Fatalf("%s missing added_spec in response", entry.ID)
			}
			if addedSpec["catalog_id"] != entry.ID || addedSpec["category"] != string(cat) {
				t.Errorf("added_spec mismatch: %+v", addedSpec)
			}
			if cat == hardware.CategoryEngine {
				if est, ok := addedSpec["turbine_cycle_estimate"].(map[string]any); !ok {
					t.Errorf("engine %s missing turbine_cycle_estimate in added_spec: %+v", entry.ID, addedSpec)
				} else if dryKN, _ := est["dry_thrust_kn"].(float64); !isFinitePositiveF64(dryKN) {
					t.Errorf("engine %s invalid turbine_cycle_estimate dry_thrust_kn=%v", entry.ID, dryKN)
				}
			}
		})
	}

	// Verify engine_configure_cycle OEM catalog_id seeding + EstimateCycleFromTurbineParams output.
	engOut := decodeToolJSON(t, callMCPTool(t, srv, "engine_configure_cycle", map[string]any{
		"id":            "oem_f135",
		"cycle_type":    "turbofan_low_bpr_ab",
		"catalog_id":    "f135_pw_100",
		"count":         1,
		"station_cad_m": []float64{12.0, 0.0, 0.0},
	}))
	assertSpatialFeedbackPresent(t, "engine_configure_cycle(catalog_id)", engOut)
	if engOut["manufacturer"] == nil || engOut["manufacturer"] == "" {
		t.Errorf("expected manufacturer from catalog_id f135_pw_100, got %+v", engOut)
	}
	if engOut["nozzle_style"] == nil || engOut["nozzle_style"] == "" {
		t.Errorf("expected nozzle_style from catalog_id f135_pw_100, got %+v", engOut)
	}
	est, ok := engOut["turbine_cycle_estimate"].(map[string]any)
	if !ok {
		t.Fatalf("expected turbine_cycle_estimate in engine_configure_cycle output: %+v", engOut)
	}
	if dryKN, _ := est["dry_thrust_kn"].(float64); !isFinitePositiveF64(dryKN) {
		t.Errorf("invalid turbine_cycle_estimate.dry_thrust_kn=%v", dryKN)
	}
}

func TestZeroPartBlankAndDeleteAllCertifySafety(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	blankOut := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "Zero Part Certify Test",
		"class": "fighter",
	}))
	if blankOut["fuselage_count"].(float64) != 0 || blankOut["wing_count"].(float64) != 0 ||
		blankOut["hardware_count"].(float64) != 0 || blankOut["moving_part_count"].(float64) != 0 {
		t.Fatalf("expected 0-part blank model, got %+v", blankOut)
	}

	// Certifying a 0-part blank model must succeed cleanly (no panic, no NaN, certifiable=false, valid PNG).
	certDir := filepath.Join(t.TempDir(), "blank-certify")
	certOut := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_certify_build", map[string]any{
		"output_dir": certDir,
	}))
	if certOut["certifiable"] != false {
		t.Fatalf("expected 0-part blank model certifiable=false, got %+v", certOut["certifiable"])
	}
	buildMap := certOut["buildability"].(map[string]any)
	if buildMap["buildable"] != false || buildMap["blocker_count"].(float64) < 1 {
		t.Fatalf("expected 0-part blank model UNBUILDABLE with blockers, got %+v", buildMap)
	}
	pulse := certOut["physics_pulse"].(map[string]any)
	for _, k := range []string{"mass_kg", "cg_x_m", "static_margin_pct", "tw_ratio"} {
		v := pulse[k].(float64)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Errorf("0-part blank physics_pulse.%s is non-finite: %v", k, v)
		}
	}
	verifyContactSheetPNG(t, certOut["contact_sheet_png"].(string), false)

	// Add a fuselage + wing, then delete both via component_remove and verify 0-part safety again.
	callMCPTool(t, srv, "fuselage_upsert", map[string]any{
		"id":           "temp_fus",
		"role":         "fuselage",
		"origin_cad_m": []float64{0, 0, 0},
		"stations": []any{
			map[string]any{"x_m": 0.0, "width_m": 0.2, "height_m": 0.2},
			map[string]any{"x_m": 4.0, "width_m": 1.2, "height_m": 1.0},
			map[string]any{"x_m": 8.0, "width_m": 0.3, "height_m": 0.3},
		},
	})
	callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":           "temp_wing",
		"role":         "main_wing",
		"origin_cad_m": []float64{3.0, 0, 0},
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 2.0, "airfoil_id": "2412"},
			map[string]any{"span_m": 4.0, "chord_m": 1.0, "airfoil_id": "2412"},
		},
	})
	callMCPTool(t, srv, "component_remove", map[string]any{"id": "temp_wing"})
	callMCPTool(t, srv, "component_remove", map[string]any{"id": "temp_fus"})

	insp := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_inspect", map[string]any{}))
	wings, _ := insp["wings"].([]any)
	fuselages, _ := insp["fuselages"].([]any)
	if len(wings) != 0 || len(fuselages) != 0 {
		t.Fatalf("expected 0 wings and 0 fuselages after deleting all parts, got %+v", insp)
	}
	certAfterDel := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_certify_build", map[string]any{
		"output_dir": filepath.Join(t.TempDir(), "deleted-certify"),
	}))
	if certAfterDel["certifiable"] != false {
		t.Fatalf("expected deleted-all model certifiable=false, got %+v", certAfterDel["certifiable"])
	}
}

func isFinitePositiveF64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}
