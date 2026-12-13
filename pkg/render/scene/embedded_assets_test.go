//go:build internal_research

package scene

import (
	"errors"
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var mandatoryEmbeddedAssets = []string{
	"turbofan_afterburner",
	"turbofan_stealth_2d",
	"turbofan_high_bpr",
	"exhaust_nozzle_cd",
	"aces_ii_cockpit",
	"aesa_radar",
	"eots_turret",
	"landing_gear_nose",
	"landing_gear_main",
	"aim120_amraam",
	"aim9x_sidewinder",
	"meteor_bvraam",
	"lau128_rail",
	"m61a2_vulcan",
	"conformal_fuel_tank",
	"eha_actuator",
	"avionics_ecs_rack",
	"refueling_probe",
	"tailhook_assembly",
	"dorsal_speedbrake",
	"turboprop_engine",
	"piston_prop_engine",
	"vtol_pegasus_turbofan",
	"turbofan_tvc_3d",
	"ramjet_scramjet",
	"landing_gear_heavy_bogie",
	"landing_gear_tailwheel",
	"iwb_weapons_bay",
	"caret_inlet_duct",
	"pitot_intake_duct",
	"fuel_manifold_pipes",
	"drop_tank_370gal",
	"gbu39_sdb",
	"jdam_gbu31",
	"jassm_cruise",
}

func TestEmbeddedAssetsCatalogComplete(t *testing.T) {
	t.Parallel()

	listed := ListEmbeddedAssets()
	if len(listed) < len(mandatoryEmbeddedAssets) {
		t.Fatalf("expected at least %d embedded assets, got %d (%v)", len(mandatoryEmbeddedAssets), len(listed), listed)
	}

	for _, name := range mandatoryEmbeddedAssets {
		if !HasEmbeddedAsset(name) {
			t.Errorf("missing mandatory embedded asset %q", name)
		}
		if !HasEmbeddedAsset(name + ".obj.gz") {
			t.Errorf("HasEmbeddedAsset should accept .obj.gz suffix for %q", name)
		}

		info, err := EmbeddedAssetCatalogInfo(name)
		if err != nil {
			t.Errorf("EmbeddedAssetCatalogInfo(%q) failed: %v", name, err)
			continue
		}
		if info.Triangles < 200 {
			t.Errorf("asset %q has too few triangles: %d", name, info.Triangles)
		}
		if info.CompressedBytes == 0 || info.CompressedBytes > 200*1024 {
			t.Errorf("asset %q compressed size out of compact budget: %d bytes", name, info.CompressedBytes)
		}
		if len(info.Roles) == 0 {
			t.Errorf("asset %q has zero PBR roles", name)
		}
	}
}

func TestEmbeddedComplexAssetsTriangleBudgetsAndRoles(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		minTris       int
		maxTris       int
		requiredRoles []string
	}{
		{
			name:          "turbofan_afterburner",
			minTris:       2500,
			maxTris:       10000,
			requiredRoles: []string{"hw_engine_fan", "hw_engine_core", "hw_engine_nozzle", "hw_engine_flameholder"},
		},
		{
			name:          "turbofan_stealth_2d",
			minTris:       1500,
			maxTris:       9000,
			requiredRoles: []string{"hw_engine_fan", "hw_engine_core", "hw_engine_nozzle", "hw_engine_flameholder"},
		},
		{
			name:          "turbofan_high_bpr",
			minTris:       1500,
			maxTris:       9000,
			requiredRoles: []string{"hw_engine_cowl", "hw_engine_fan", "hw_engine_core", "hw_engine_nozzle"},
		},
		{
			name:          "exhaust_nozzle_cd",
			minTris:       1500,
			maxTris:       9000,
			requiredRoles: []string{"hw_engine_nozzle", "hw_engine_flameholder"},
		},
		{
			name:          "aces_ii_cockpit",
			minTris:       1000,
			maxTris:       8000,
			requiredRoles: []string{"hw_cockpit_tub", "hw_cockpit_seat", "hw_cockpit_hud", "hw_cockpit_handle"},
		},
		{
			name:          "aesa_radar",
			minTris:       1000,
			maxTris:       8000,
			requiredRoles: []string{"hw_radar_face", "hw_radar_feed", "hw_radar_gimbal"},
		},
		{
			name:          "landing_gear_nose",
			minTris:       1200,
			maxTris:       8000,
			requiredRoles: []string{"hw_gear_strut", "hw_gear_tire", "hw_gear_hub"},
		},
		{
			name:          "landing_gear_main",
			minTris:       1200,
			maxTris:       8000,
			requiredRoles: []string{"hw_gear_strut", "hw_gear_tire", "hw_gear_hub"},
		},
		{
			name:          "m61a2_vulcan",
			minTris:       1200,
			maxTris:       8000,
			requiredRoles: []string{"hw_gun_barrels", "hw_gun_breech", "hw_gun_drum"},
		},
		{
			name:          "turboprop_engine",
			minTris:       1500,
			maxTris:       9000,
			requiredRoles: []string{"hw_engine_prop", "hw_engine_spinner", "hw_engine_gearbox", "hw_engine_cowl", "hw_engine_nozzle"},
		},
		{
			name:          "piston_prop_engine",
			minTris:       2000,
			maxTris:       9000,
			requiredRoles: []string{"hw_engine_prop", "hw_engine_spinner", "hw_engine_core", "hw_engine_gearbox", "hw_engine_nozzle"},
		},
		{
			name:          "vtol_pegasus_turbofan",
			minTris:       2000,
			maxTris:       9000,
			requiredRoles: []string{"hw_engine_fan", "hw_engine_core", "hw_engine_nozzle", "hw_engine_flameholder"},
		},
		{
			name:          "turbofan_tvc_3d",
			minTris:       2500,
			maxTris:       9000,
			requiredRoles: []string{"hw_engine_fan", "hw_engine_core", "hw_engine_nozzle", "hw_engine_flameholder"},
		},
		{
			name:          "ramjet_scramjet",
			minTris:       1500,
			maxTris:       9000,
			requiredRoles: []string{"hw_engine_fan", "hw_engine_core", "hw_engine_nozzle", "hw_engine_flameholder"},
		},
		{
			name:          "landing_gear_heavy_bogie",
			minTris:       2500,
			maxTris:       9000,
			requiredRoles: []string{"hw_gear_strut", "hw_gear_tire", "hw_gear_hub"},
		},
		{
			name:          "landing_gear_tailwheel",
			minTris:       1000,
			maxTris:       8000,
			requiredRoles: []string{"hw_gear_strut", "hw_gear_tire", "hw_gear_hub"},
		},
		{
			name:          "iwb_weapons_bay",
			minTris:       2000,
			maxTris:       9000,
			requiredRoles: []string{"hw_weapon_rail", "hw_weapon_body", "hw_weapon_fins", "hw_weapon_nozzle"},
		},
		{
			name:          "caret_inlet_duct",
			minTris:       800,
			maxTris:       8000,
			requiredRoles: []string{"hw_inlet_duct", "hw_intake_lip"},
		},
		{
			name:          "pitot_intake_duct",
			minTris:       600,
			maxTris:       8000,
			requiredRoles: []string{"hw_inlet_duct", "hw_intake_lip"},
		},
		{
			name:          "fuel_manifold_pipes",
			minTris:       1000,
			maxTris:       8000,
			requiredRoles: []string{"hw_fuel_pipe", "hw_fuel_pump"},
		},
		{
			name:          "drop_tank_370gal",
			minTris:       800,
			maxTris:       8000,
			requiredRoles: []string{"hw_fuel_cell", "hw_weapon_rail", "hw_weapon_fins"},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			parts, err := LoadEmbeddedAssetParts(
				tc.name,
				math3d.Vec3{X: 2.0, Y: 1.0, Z: 1.0},
				math3d.Vec3{X: 5.0, Y: 0.5, Z: -0.2},
				math3d.Vec3{},
				1042,
				true,
			)
			if err != nil {
				t.Fatalf("LoadEmbeddedAssetParts(%q): %v", tc.name, err)
			}

			roleSet := map[string]int{}
			totalTris := 0
			for _, p := range parts {
				if p.Mesh == nil || p.Mesh.TriangleCount() == 0 {
					t.Errorf("role %q has empty mesh", p.Role)
					continue
				}
				if p.Color.A == 0 {
					t.Errorf("role %q has zero alpha color", p.Role)
				}
				if !p.External {
					t.Errorf("role %q did not propagate External=true", p.Role)
				}
				roleSet[p.Role] += p.Mesh.TriangleCount()
				totalTris += p.Mesh.TriangleCount()

				for _, cid := range p.Mesh.ComponentID {
					if cid != 1042 {
						t.Fatalf("expected ComponentID=1042, got %d", cid)
					}
				}
				for _, v := range p.Mesh.Positions {
					if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
						t.Fatalf("role %q has non-finite vertex position", p.Role)
					}
				}
				for i := 0; i+2 < len(p.Mesh.Normals); i += 3 {
					nx := float64(p.Mesh.Normals[i])
					ny := float64(p.Mesh.Normals[i+1])
					nz := float64(p.Mesh.Normals[i+2])
					nLen := math.Sqrt(nx*nx + ny*ny + nz*nz)
					if math.Abs(nLen-1.0) > 1e-2 {
						t.Fatalf("role %q normal not unit length: %v", p.Role, nLen)
					}
				}
			}

			if totalTris < tc.minTris || totalTris > tc.maxTris {
				t.Errorf("%q triangle count %d outside [%d, %d]", tc.name, totalTris, tc.minTris, tc.maxTris)
			}
			for _, req := range tc.requiredRoles {
				if roleSet[req] == 0 {
					t.Errorf("%q missing required role %q (got %v)", tc.name, req, roleSet)
				}
			}
		})
	}
}

func TestEmbeddedAssetNormalizationAndEulerRotation(t *testing.T) {
	t.Parallel()

	target := math3d.Vec3{X: 4.2, Y: 1.1, Z: 1.2}
	center := math3d.Vec3{X: 10.0, Y: -2.0, Z: 0.5}

	mb, err := LoadEmbeddedAssetMesh(
		"turbofan_afterburner",
		target,
		center,
		math3d.Vec3{},
		1001,
	)
	if err != nil {
		t.Fatalf("LoadEmbeddedAssetMesh failed: %v", err)
	}

	gotSize := mb.BBox.Size()
	if math.Abs(gotSize.X-target.X) > 1e-3 ||
		math.Abs(gotSize.Y-target.Y) > 1e-3 ||
		math.Abs(gotSize.Z-target.Z) > 1e-3 {
		t.Fatalf("normalized bbox size mismatch: got %+v want %+v", gotSize, target)
	}
	gotCenter := mb.BBox.Center()
	if math.Abs(gotCenter.X-center.X) > 1e-3 ||
		math.Abs(gotCenter.Y-center.Y) > 1e-3 ||
		math.Abs(gotCenter.Z-center.Z) > 1e-3 {
		t.Fatalf("normalized bbox center mismatch: got %+v want %+v", gotCenter, center)
	}

	// Yaw 90 deg around +Z should swap X and Y bounding box extents.
	mbRot, err := LoadEmbeddedAssetMesh(
		"turbofan_afterburner",
		target,
		center,
		math3d.Vec3{Z: 90.0},
		1002,
	)
	if err != nil {
		t.Fatalf("LoadEmbeddedAssetMesh rotated failed: %v", err)
	}
	rotSize := mbRot.BBox.Size()
	if math.Abs(rotSize.X-target.Y) > 1e-2 || math.Abs(rotSize.Y-target.X) > 1e-2 {
		t.Fatalf("90 deg yaw did not swap X/Y extents: got %+v (orig %+v)", rotSize, target)
	}
}

func TestEmbeddedNozzleHasHollowOpenExit(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"turbofan_afterburner", "turbofan_stealth_2d", "turbofan_tvc_3d", "ramjet_scramjet", "exhaust_nozzle_cd"} {
		parts, err := LoadEmbeddedAssetParts(
			name,
			math3d.Vec3{X: 1.0, Y: 1.0, Z: 1.0},
			math3d.Vec3{},
			math3d.Vec3{},
			1010,
			false,
		)
		if err != nil {
			t.Fatalf("LoadEmbeddedAssetParts(%q): %v", name, err)
		}

		// Verify NO triangle covers the aft exit centerline (Y=0, Z=0) near X=+0.50
		// (solid exit cap check).
		var hasFlameholder bool
		for _, p := range parts {
			if p.Role == "hw_engine_flameholder" && p.Mesh.TriangleCount() > 100 {
				hasFlameholder = true
			}
			m := p.Mesh
			for tIdx := 0; tIdx < m.TriangleCount(); tIdx++ {
				i0, i1, i2 := m.Indices[tIdx*3], m.Indices[tIdx*3+1], m.Indices[tIdx*3+2]
				x0 := float64(m.Positions[i0*3])
				x1 := float64(m.Positions[i1*3])
				x2 := float64(m.Positions[i2*3])
				if x0 < 0.42 || x1 < 0.42 || x2 < 0.42 {
					continue
				}
				y0, z0 := float64(m.Positions[i0*3+1]), float64(m.Positions[i0*3+2])
				y1, z1 := float64(m.Positions[i1*3+1]), float64(m.Positions[i1*3+2])
				y2, z2 := float64(m.Positions[i2*3+1]), float64(m.Positions[i2*3+2])
				if pointInTri2D(0, 0, y0, z0, y1, z1, y2, z2) {
					t.Fatalf("%q role %q has solid cap triangle blocking hollow aft exit at X>=0.42", name, p.Role)
				}
			}
		}
		if !hasFlameholder {
			t.Errorf("%q missing recessed hw_engine_flameholder interior", name)
		}
	}
}

func pointInTri2D(px, py, ax, ay, bx, by, cx, cy float64) bool {
	s1 := (px-bx)*(ay-by) - (ax-bx)*(py-by)
	s2 := (px-cx)*(by-cy) - (bx-cx)*(py-cy)
	s3 := (px-ax)*(cy-ay) - (cx-ax)*(py-ay)
	hasNeg := (s1 < 0) || (s2 < 0) || (s3 < 0)
	hasPos := (s1 > 0) || (s2 > 0) || (s3 > 0)
	return !(hasNeg && hasPos)
}

func TestResolveEmbeddedAssetForHardware(t *testing.T) {
	t.Parallel()

	cases := []struct {
		catID, cat, noz, want string
	}{
		{"ej200_afterburner", "engine", "turkey_feather", "turbofan_afterburner"},
		{"f119_pw_100", "engine", "stealth_2d", "turbofan_stealth_2d"},
		{"cfm_leap_1b", "engine", "high_bpr_cowl", "turbofan_high_bpr"},
		{"exhaust_tailpipe_shroud", "inlet_nozzle", "", "exhaust_nozzle_cd"},
		{"aces_ii_seat", "cockpit", "", "aces_ii_cockpit"},
		{"an_apg_77_aesa", "avionics", "", "aesa_radar"},
		{"an_aaq_40_eots", "avionics", "", "eots_turret"},
		{"nose_gear_twin", "gear", "", "landing_gear_nose"},
		{"main_gear_heavy", "gear", "", "landing_gear_main"},
		{"aim120d_amraam", "weapons", "", "aim120_amraam"},
		{"aim9x_block2", "weapons", "", "aim9x_sidewinder"},
		{"mbda_meteor", "weapons", "", "meteor_bvraam"},
		{"lau128_rail", "weapons", "", "lau128_rail"},
		{"m61a2_vulcan_20mm", "weapons", "", "m61a2_vulcan"},
		{"conformal_fuel_tank", "fuel", "", "conformal_fuel_tank"},
		{"moog_eha_actuator", "systems", "", "eha_actuator"},
		{"avionics_ecs_rack", "avionics", "", "avionics_ecs_rack"},
		{"inflight_refueling_probe", "fuel", "", "refueling_probe"},
		{"carrier_tailhook", "gear", "", "tailhook_assembly"},
		{"dorsal_speedbrake", "airframe", "", "dorsal_speedbrake"},
		{"pt6a_67", "engine", "turboprop", "turboprop_engine"},
		{"rotax_915_is", "engine", "piston_prop", "piston_prop_engine"},
		{"pegasus_11_61", "engine", "vtol_4nozzle", "vtol_pegasus_turbofan"},
		{"al_41f1s_117s", "engine", "tvc_3d", "turbofan_tvc_3d"},
		{"f135_pw_100", "engine", "stealth_sawtooth", "turbofan_tvc_3d"},
		{"hypersonic_ramjet", "engine", "", "ramjet_scramjet"},
		{"main_gear_bogie_4w", "gear", "", "landing_gear_heavy_bogie"},
		{"gear_uav_tactical", "gear", "", "landing_gear_tailwheel"},
		{"iwb_main_bay", "weapons", "", "iwb_weapons_bay"},
		{"caret_inlet", "inlet_nozzle", "", "caret_inlet_duct"},
		{"pitot_inlet", "inlet_nozzle", "", "pitot_intake_duct"},
		{"fuel_pipe_manifold", "fuel", "", "fuel_manifold_pipes"},
		{"drop_tank_370gal", "fuel", "", "drop_tank_370gal"},
		{"gbu39_sdb", "weapons", "", "gbu39_sdb"},
		{"gbu31_jdam", "weapons", "", "jdam_gbu31"},
		{"agm158_jassm", "weapons", "", "jassm_cruise"},
	}

	for _, tc := range cases {
		got := ResolveEmbeddedAssetForHardware(tc.catID, tc.cat, tc.noz)
		if got != tc.want {
			t.Errorf("ResolveEmbeddedAssetForHardware(%q,%q,%q) = %q, want %q", tc.catID, tc.cat, tc.noz, got, tc.want)
		}
	}
}

func TestEmbeddedAssetUnknownErrorAndConcurrentRace(t *testing.T) {
	t.Parallel()

	if _, err := LoadEmbeddedAssetParts("nonexistent_part", math3d.Vec3{X: 1, Y: 1, Z: 1}, math3d.Vec3{}, math3d.Vec3{}, 1, false); !errors.Is(err, errUnknownEmbeddedAsset) {
		t.Fatalf("expected errUnknownEmbeddedAsset, got %v", err)
	}

	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			name := mandatoryEmbeddedAssets[id%len(mandatoryEmbeddedAssets)]
			parts, err := LoadEmbeddedAssetParts(
				name,
				math3d.Vec3{X: 1.5, Y: 0.8, Z: 0.8},
				math3d.Vec3{X: float64(id)},
				math3d.Vec3{Y: 15.0},
				uint32(2000+id),
				false,
			)
			if err != nil {
				t.Errorf("concurrent load %q failed: %v", name, err)
			}
			if len(parts) == 0 {
				t.Errorf("concurrent load %q returned 0 parts", name)
			}
		}(g)
	}
	wg.Wait()
}

func TestAllOEMCatalogEntriesResolveToEmbeddedAsset(t *testing.T) {
	t.Parallel()

	catalog := hardware.Catalog()
	if len(catalog) < 100 {
		t.Fatalf("expected >= 100 OEM catalog entries, got %d", len(catalog))
	}
	for _, entry := range catalog {
		asset := ResolveEmbeddedAssetForHardware(entry.ID, string(entry.Category), string(entry.NozzleStyle))
		if asset == "" {
			t.Errorf("catalog entry %q (cat=%q noz=%q) resolved to empty embedded asset", entry.ID, entry.Category, entry.NozzleStyle)
			continue
		}
		if !HasEmbeddedAsset(asset) {
			t.Errorf("catalog entry %q resolved to missing asset %q", entry.ID, asset)
		}
	}

	// Verify every OEM engine architecture builds multi-part Blender meshes cleanly.
	for _, eng := range hardware.ByCategory(hardware.CategoryEngine) {
		item := hardware.HardwareItem{
			ID:          eng.ID,
			CatalogID:   eng.ID,
			Category:    hardware.CategoryEngine,
			LengthM:     eng.LengthM,
			WidthM:      eng.WidthM,
			HeightM:     eng.HeightM,
			PositionCAD: math3d.Vec3{X: 8.0, Y: 0.0, Z: 0.0},
		}
		parts := BuildEngineParts(item, eng, 1000)
		if len(parts) < 3 {
			t.Errorf("BuildEngineParts(%q, style=%q) returned only %d parts", eng.ID, eng.NozzleStyle, len(parts))
		}
	}
}
