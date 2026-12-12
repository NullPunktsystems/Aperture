package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestOpenAftNoseAndMixedCockpitShells(t *testing.T) {
	fus := model.FuselageSpec{
		ID:              "valkyrie_fus",
		Name:            "fuselage",
		Role:            "fuselage",
		OpenAft:         true,
		OpenNose:        true,
		ShellThicknessM: 0.04,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.60, Height: 0.55, Shape: "ellipse"},
			{StationX: 2.0, Width: 1.10, Height: 0.95, Shape: "chine"},
			{StationX: 2.1, Width: 1.15, Height: 1.00, Shape: "chine", OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
			{StationX: 4.4, Width: 1.30, Height: 1.10, Shape: "chine", OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
			{StationX: 4.5, Width: 1.32, Height: 1.12, Shape: "chine"},
			{StationX: 12.3, Width: 0.95, Height: 0.90, Shape: "ellipse"},
		},
	}

	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	pid := uint32(1)
	AppendFuselageMesh(mb, fus, 1, &pid)
	mb.ComputeBBox()

	if mb.TriangleCount() < 300 {
		t.Fatalf("expected rich mixed open-cockpit + open-aft/nose shroud mesh, got %d tris", mb.TriangleCount())
	}
	for i, v := range mb.Positions {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("non-finite position[%d] = %v", i, v)
		}
	}
	if mb.BBox.Max.X < 12.2 || mb.BBox.Min.X > 0.1 {
		t.Fatalf("unexpected fuselage X bounds: [%g, %g]", mb.BBox.Min.X, mb.BBox.Max.X)
	}
}

func TestAutoPlumbingFuelPipesAndAirTunnels(t *testing.T) {
	layout := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:          "inlet_1",
				CatalogID:   "intake_duct_cheek",
				Name:        "Cheek Intake Duct",
				Category:    hardware.CategoryInletNozzle,
				Mount:       hardware.MountInternal,
				Symmetric:   true,
				PositionCAD: math3d.Vec3{X: 4.2, Y: 0.55, Z: 0.0},
				LengthM:     1.8,
				WidthM:      0.42,
				HeightM:     0.40,
			},
			{
				ID:             "tank_1",
				CatalogID:      "fuselage_fuel_cell",
				Name:           "Center Fuel Tank",
				Category:       hardware.CategoryFuel,
				Mount:          hardware.MountInternal,
				PositionCAD:    math3d.Vec3{X: 6.2, Y: 0.0, Z: 0.0},
				LengthM:        2.2,
				WidthM:         0.9,
				HeightM:        0.7,
				FuelCapacityKg: 1800,
			},
			{
				ID:          "eng_1",
				CatalogID:   "m88_2",
				Name:        "Safran M88-2",
				Category:    hardware.CategoryEngine,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 10.2, Y: 0.0, Z: 0.0},
				LengthM:     3.53,
				WidthM:      0.70,
				HeightM:     0.70,
			},
			{
				ID:          "shroud_1",
				CatalogID:   "exhaust_tailpipe_shroud",
				Name:        "Exhaust Tailpipe Shroud",
				Category:    hardware.CategoryInletNozzle,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 11.8, Y: 0.0, Z: 0.0},
				LengthM:     1.1,
				WidthM:      0.74,
				HeightM:     0.74,
			},
		},
	}

	parts := BuildHardwareParts(layout, nil)
	roles := map[string]int{}
	for _, p := range parts {
		if p.Mesh == nil || p.Mesh.TriangleCount() == 0 {
			t.Fatalf("empty mesh for hardware role %q", p.Role)
		}
		roles[p.Role]++
	}
	if roles["hw_fuel_pipe"] == 0 {
		t.Fatalf("expected auto-generated hw_fuel_pipe part, roles=%v", roles)
	}
	if roles["hw_inlet_duct"] < 2 {
		t.Fatalf("expected intake + auto air tunnel hw_inlet_duct parts, roles=%v", roles)
	}
	if roles["hw_exhaust_shroud"] == 0 {
		t.Fatalf("expected hw_exhaust_shroud part, roles=%v", roles)
	}

	// Verify procedural catalog meshes individually
	for _, catID := range []string{"intake_duct_cheek", "intake_duct_pitot", "s_duct_dsi_inlet", "exhaust_tailpipe_shroud", "fuel_pipe_manifold"} {
		mb := BuildHardwareMesh(hardware.HardwareItem{
			ID:        "test_" + catID,
			CatalogID: catID,
			Category:  hardware.CategoryInletNozzle,
			LengthM:   1.4,
			WidthM:    0.5,
			HeightM:   0.5,
		}, math3d.Vec3{X: 5, Y: 0, Z: 0}, 2000)
		if mb == nil || mb.TriangleCount() < 40 {
			t.Fatalf("expected procedural mesh for %q, got %v tris", catID, mb.TriangleCount())
		}
	}
}
