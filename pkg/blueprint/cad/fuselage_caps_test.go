package cad

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestSTEPAP242_FuselageEndCaps(t *testing.T) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:   "caps_step",
			Name: "Capped Fuselage",
		},
		Structure: model.StructureSpec{
			MaterialSpec: "AMS-4045 (2024-T3)",
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "fus_capped",
				Name:         "Capped Body",
				FrontCapType: model.FuselageCapRound,
				FrontCapLenM: 0.75,
				RearCapType:  model.FuselageCapPoint,
				RearCapLenM:  1.25,
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 1.2, Height: 1.0, Shape: "ellipse"},
					{StationX: 4.0, Width: 1.2, Height: 1.0, Shape: "ellipse"},
				},
			}},
		},
	}

	asm := aircraftToCADAssembly(m)
	if len(asm.Parts) != 1 {
		t.Fatalf("expected 1 STEP part, got %d", len(asm.Parts))
	}
	part := asm.Parts[0]
	if len(part.Triangles) == 0 {
		t.Fatal("expected non-empty STEP triangles")
	}

	ef, err := component.EvaluateFuselage(m.Geometry.Fuselages[0], 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage: %v", err)
	}
	pm := mesh.BuildFuselageMesh(ef, 101, 101)
	if !pm.IsWatertight() {
		t.Fatal("capped fuselage mesh must be watertight")
	}

	minX, maxX := math.Inf(1), math.Inf(-1)
	var volMM3 float64
	for _, tr := range part.Triangles {
		for _, v := range [3]float64{tr.A.X, tr.B.X, tr.C.X} {
			if v < minX {
				minX = v
			}
			if v > maxX {
				maxX = v
			}
		}
		volMM3 += tr.A.Dot(tr.B.Cross(tr.C)) / 6.0
	}
	if math.Abs(minX-(-750.0)) > 1e-3 || math.Abs(maxX-5250.0) > 1e-3 {
		t.Fatalf("STEP fuselage X extent = [%.2f, %.2f] mm, want [-750.00, 5250.00] mm", minX, maxX)
	}
	gotVolM3 := volMM3 / 1e9
	if rel := math.Abs(gotVolM3-pm.Volume()) / pm.Volume(); rel > 1e-3 {
		t.Fatalf("STEP volume mismatch: got %.6f m^3, want %.6f m^3 (rel=%.5f)", gotVolM3, pm.Volume(), rel)
	}

	raw, err := ExportSTEPAP242(m, STEPPMIOptions{})
	if err != nil {
		t.Fatalf("ExportSTEPAP242: %v", err)
	}
	stepText := string(raw)
	if !strings.Contains(stepText, "ISO-10303-21;") || !strings.Contains(stepText, "END-ISO-10303-21;") {
		t.Fatal("STEP AP242 output missing ISO-10303-21 header/footer")
	}
}
