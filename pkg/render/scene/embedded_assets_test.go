package scene

import (
	"errors"
	"math"
	"sync"
	"testing"

	"github.com/cinderflaer/aperture/pkg/math3d"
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

	for _, name := range []string{"turbofan_afterburner", "exhaust_nozzle_cd"} {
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
