package scene

import (
	"image/color"
	"testing"
	"time"

	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/math3d"
)

func TestFighterEngineCADAssembly(t *testing.T) {
	t.Parallel()

	wantRoles := []string{
		"hw_engine_fan",
		"hw_engine",
		"hw_engine_hot",
		"hw_fuel_pipe",
		"hw_engine_gearbox",
		"hw_engine_nozzle",
	}

	cases := []struct {
		name      string
		catalogID string
	}{
		{name: "m88_2_turkey_feather", catalogID: "m88_2"},
		{name: "f135_pw_100_sawtooth", catalogID: "f135_pw_100"},
		{name: "f119_pw_100_stealth_2d", catalogID: "f119_pw_100"},
		{name: "al_41f1s_tvc_3d", catalogID: "al_41f1s_117s"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			spec, ok := hardware.Lookup(tc.catalogID)
			if !ok {
				t.Fatalf("catalog engine %q not found", tc.catalogID)
			}
			item := hardware.HardwareItem{
				ID:          "cad_" + spec.ID,
				CatalogID:   spec.ID,
				Name:        spec.Name,
				Category:    spec.Category,
				Mount:       spec.Mount,
				PositionCAD: math3d.Vec3{X: 12.0, Y: 0.0, Z: 0.0},
				LengthM:     spec.LengthM,
				WidthM:      spec.WidthM,
				HeightM:     spec.HeightM,
			}

			start := time.Now()
			parts := BuildEngineParts(item, spec, 3001)
			elapsed := time.Since(start)

			if len(parts) != len(wantRoles) {
				t.Fatalf("%s: got %d sub-parts, want %d", spec.ID, len(parts), len(wantRoles))
			}

			byRole := make(map[string]MovingPartMesh, len(parts))
			seenColors := make(map[color.RGBA]string, len(parts))
			totalTris := 0
			for _, p := range parts {
				assertValidOutwardMesh(t, spec.ID+"/"+p.Role, p.Mesh)
				byRole[p.Role] = p
				if prev, dup := seenColors[p.Color]; dup {
					t.Errorf("%s: role %q shares identical color %+v with %q", spec.ID, p.Role, p.Color, prev)
				}
				seenColors[p.Color] = p.Role
				totalTris += p.Mesh.TriangleCount()
			}

			for _, role := range wantRoles {
				if _, ok := byRole[role]; !ok {
					t.Errorf("%s: missing expected CAD role %q", spec.ID, role)
				}
			}

			// Industrial CAD triangle budget: 1,800..6,500 tris/engine (includes 3D afterburner interior).
			if totalTris < 1800 || totalTris > 6500 {
				t.Errorf("%s: total triangles = %d, want in [1800, 6500]", spec.ID, totalTris)
			}

			// Verify every CAD subsystem contributes substantial geometry.
			minRoleTris := map[string]int{
				"hw_engine_fan":     650, // spinner + 22 twisted wide-chord fan blades + stator vanes
				"hw_engine":         900, // hollow containment ring + bolted split-flange cases + bosses
				"hw_engine_hot":     400, // bolted HPT/LPT/AB Inconel cases + ribs + bosses
				"hw_fuel_pipe":      500, // combustor/AB fuel manifolds + bleed/oil tubes + clamps + VSV rings
				"hw_engine_gearbox": 200, // contoured AGB + tower shaft + starter-gen + pumps + finned FADEC
				"hw_engine_nozzle":  900, // recessed corrugated liner + bullet cone + 2 V-gutter rings + 8 spraybars + actuators + petals
			}
			for role, minTris := range minRoleTris {
				if got := byRole[role].Mesh.TriangleCount(); got < minTris {
					t.Errorf("%s/%s: got %d triangles, want >= %d", spec.ID, role, got, minTris)
				}
			}

			// Verify 3D afterburner interior hardware (bullet cone + flameholder rings + spraybars)
			// exists deep inside the hollow afterburner duct [x0+0.73*L .. x0+0.87*L].
			nozMesh := byRole["hw_engine_nozzle"].Mesh
			x0 := item.PositionCAD.X - 0.5*spec.LengthM
			abMinX := x0 + 0.725*spec.LengthM
			abMaxX := x0 + 0.875*spec.LengthM
			abInteriorTris := 0
			hasConeCenter := false
			for tri := 0; tri < nozMesh.TriangleCount(); tri++ {
				i0 := nozMesh.Indices[tri*3]
				px := float64(nozMesh.Positions[i0*3])
				py := float64(nozMesh.Positions[i0*3+1]) - item.PositionCAD.Y
				pz := float64(nozMesh.Positions[i0*3+2]) - item.PositionCAD.Z
				if px >= abMinX && px <= abMaxX {
					abInteriorTris++
					if py*py+pz*pz < 0.02*spec.WidthM*spec.WidthM {
						hasConeCenter = true
					}
				}
			}
			if abInteriorTris < 400 {
				t.Errorf("%s: expected >= 400 afterburner interior triangles in [%.2f, %.2f], got %d", spec.ID, abMinX, abMaxX, abInteriorTris)
			}
			if !hasConeCenter {
				t.Errorf("%s: missing central LPT turbine exhaust bullet cone vertices inside afterburner duct", spec.ID)
			}

			// Combined mesh must match sum of all sub-parts and remain outward-CCW-wound.
			combined := BuildEngineMesh(item, spec, 3001)
			assertValidOutwardMesh(t, spec.ID+"/combined", combined)
			if combined.TriangleCount() != totalTris {
				t.Errorf("%s: BuildEngineMesh tris = %d, want %d", spec.ID, combined.TriangleCount(), totalTris)
			}

			if elapsed > 250*time.Millisecond {
				t.Errorf("%s: BuildEngineParts took %v, expected fast procedural generation", spec.ID, elapsed)
			}

			t.Logf(
				"%s (%s): total=%d tris (fan=%d case=%d hot=%d pipe=%d agb=%d noz=%d) in %v",
				spec.ID,
				spec.NozzleStyle,
				totalTris,
				byRole["hw_engine_fan"].Mesh.TriangleCount(),
				byRole["hw_engine"].Mesh.TriangleCount(),
				byRole["hw_engine_hot"].Mesh.TriangleCount(),
				byRole["hw_fuel_pipe"].Mesh.TriangleCount(),
				byRole["hw_engine_gearbox"].Mesh.TriangleCount(),
				byRole["hw_engine_nozzle"].Mesh.TriangleCount(),
				elapsed,
			)
		})
	}
}

func TestEngineCADPrimitivesOutwardWinding(t *testing.T) {
	t.Parallel()

	t.Run("annular_loft_hollow_containment", func(t *testing.T) {
		t.Parallel()
		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		panelID := uint32(1)
		appendAnnularLoft(mb, 0, 0, []annularStation{
			{x: 0.0, outY: 0.50, outZ: 0.50, inY: 0.44, inZ: 0.44},
			{x: 0.5, outY: 0.52, outZ: 0.52, inY: 0.44, inZ: 0.44},
		}, 16, 1, &panelID)
		assertValidOutwardMesh(t, "annular_loft", mb)
	})

	t.Run("torus_fuel_manifold", func(t *testing.T) {
		t.Parallel()
		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		panelID := uint32(1)
		appendTorusRing(mb, 1.0, 0, 0, 0.45, 0.45, 0.015, 12, 4, 1, &panelID)
		assertValidOutwardMesh(t, "torus_ring", mb)
	})

	t.Run("twisted_22_fan_blades", func(t *testing.T) {
		t.Parallel()
		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		panelID := uint32(1)
		appendTwistedFanBlades(mb, 0.2, 0, 0, 0.12, 0.42, 0.14, 22, 0.87, 0.38, 1, &panelID)
		assertValidOutwardMesh(t, "twisted_fan_blades", mb)
		if got := mb.TriangleCount(); got != 22*20 {
			t.Errorf("22 twisted fan blades = %d tris, want %d", got, 22*20)
		}
	})
}
