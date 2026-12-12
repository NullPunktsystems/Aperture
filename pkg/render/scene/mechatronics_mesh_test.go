package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

func TestGenerateDefaultStructuralAssemblyAnd3DMeshes(t *testing.T) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{Name: "Nara-Test"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fuselage_main",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.1, Height: 0.1},
						{StationX: 7.0, Width: 2.0, Height: 1.4},
						{StationX: 16.0, Width: 1.6, Height: 1.1},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 6.5, Y: 0.7, Z: 0.2},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.5, SweepRad: 33 * math.Pi / 180},
						{SpanY: 5.8, Chord: 1.5, SweepRad: 33 * math.Pi / 180},
					},
				},
			},
		},
	}

	asm := GenerateDefaultStructuralAssembly(m)
	if len(asm.Frames) < 10 {
		t.Fatalf("expected >= 10 structural frame members (bulkheads + tray + spars + ribs), got %d", len(asm.Frames))
	}
	if len(asm.Fasteners) < 40 {
		t.Fatalf("expected >= 40 detail fasteners (bolt circles + spar bolts + PCB standoffs), got %d", len(asm.Fasteners))
	}
	if len(asm.Boards) != 1 {
		t.Fatalf("expected 1 mounted .np-board flight computer, got %d", len(asm.Boards))
	}
	if len(asm.Joints) < 2 {
		t.Fatalf("expected >= 2 EHA actuator joints, got %d", len(asm.Joints))
	}
	if mass := asm.TotalMassKg(); mass <= 0 {
		t.Fatalf("expected positive assembly mass, got %.4f", mass)
	}

	bom := mechatronics.BuildFastenerBOM(asm.Fasteners)
	if len(bom) < 3 {
		t.Fatalf("expected >= 3 distinct fastener BOM lines (HL10-6, M5, STANDOFF-M3), got %+v", bom)
	}

	parts := BuildMechatronicsAssemblyParts(asm)
	if len(parts) < 4 {
		t.Fatalf("expected >= 4 3D mechatronics mesh groups (frames, fasteners, np-board, actuators), got %d", len(parts))
	}
	for _, p := range parts {
		if p.Mesh == nil || p.Mesh.TriangleCount() == 0 {
			t.Errorf("part %s has empty mesh", p.Role)
		}
	}
}
