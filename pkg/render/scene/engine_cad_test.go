package scene

import (
	"image/color"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestFighterEngineCADAssembly(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		catalogID string
		wantRoles []string
	}{
		{
			name:      "m88_2_turkey_feather",
			catalogID: "m88_2",
			wantRoles: []string{
				"hw_engine_fan",
				"hw_engine_core",
				"hw_engine_flameholder",
				"hw_engine_pipes",
				"hw_engine_gearbox",
				"hw_engine_nozzle",
			},
		},
		{
			name:      "f135_pw_100_sawtooth",
			catalogID: "f135_pw_100",
			wantRoles: []string{
				"hw_engine_fan",
				"hw_engine_core",
				"hw_engine_flameholder",
				"hw_engine_pipes",
				"hw_engine_gearbox",
				"hw_engine_nozzle",
			},
		},
		{
			name:      "f119_pw_100_stealth_2d",
			catalogID: "f119_pw_100",
			wantRoles: []string{
				"hw_engine_fan",
				"hw_engine_core",
				"hw_engine_flameholder",
				"hw_engine_pipes",
				"hw_engine_gearbox",
				"hw_engine_nozzle",
			},
		},
		{
			name:      "al_41f1s_tvc_3d",
			catalogID: "al_41f1s_117s",
			wantRoles: []string{
				"hw_engine_fan",
				"hw_engine_core",
				"hw_engine_flameholder",
				"hw_engine_pipes",
				"hw_engine_gearbox",
				"hw_engine_nozzle",
			},
		},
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

			if len(parts) != len(tc.wantRoles) {
				t.Fatalf("%s: got %d sub-parts, want %d", spec.ID, len(parts), len(tc.wantRoles))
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

			for _, role := range tc.wantRoles {
				if _, ok := byRole[role]; !ok {
					t.Errorf("%s: missing expected CAD role %q", spec.ID, role)
				}
			}

			// Blender 5.1.1 multi-material turbofan triangle budget: 1,500..10,000 tris/engine.
			if totalTris < 1500 || totalTris > 10000 {
				t.Errorf("%s: total triangles = %d, want in [1500, 10000]", spec.ID, totalTris)
			}

			// Verify key CAD subsystems contribute substantial geometry.
			for _, role := range tc.wantRoles {
				if got := byRole[role].Mesh.TriangleCount(); got < 40 {
					t.Errorf("%s/%s: got %d triangles, want >= 40", spec.ID, role, got)
				}
			}

			// Verify 3D afterburner flameholder interior submesh has substantial geometry.
			if fh := byRole["hw_engine_flameholder"].Mesh; fh == nil || fh.TriangleCount() < 100 {
				t.Errorf("%s: expected >= 100 afterburner flameholder triangles, got %v", spec.ID, fh)
			}

			// Combined mesh must match sum of all sub-parts and remain outward-CCW-wound.
			combined := BuildEngineMesh(item, spec, 3001)
			assertValidOutwardMesh(t, spec.ID+"/combined", combined)
			if combined.TriangleCount() != totalTris {
				t.Errorf("%s: BuildEngineMesh tris = %d, want %d", spec.ID, combined.TriangleCount(), totalTris)
			}

			if elapsed > 250*time.Millisecond {
				t.Errorf("%s: BuildEngineParts took %v, expected fast cached asset load", spec.ID, elapsed)
			}

			t.Logf(
				"%s (%s): total=%d tris (fan=%d core=%d fh=%d agb=%d noz=%d) in %v",
				spec.ID,
				spec.NozzleStyle,
				totalTris,
				byRole["hw_engine_fan"].Mesh.TriangleCount(),
				byRole["hw_engine_core"].Mesh.TriangleCount(),
				byRole["hw_engine_flameholder"].Mesh.TriangleCount(),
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
