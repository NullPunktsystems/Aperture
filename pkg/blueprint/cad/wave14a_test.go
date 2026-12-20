package cad

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func countDirectedFreeEdgesMM(tris []cadexport.Triangle) int {
	type vKey struct{ x, y, z int64 }
	q := func(v math3d.Vec3) vKey {
		return vKey{int64(math.Round(v.X * 1e2)), int64(math.Round(v.Y * 1e2)), int64(math.Round(v.Z * 1e2))}
	}
	type eKey struct{ a, b vKey }
	edges := make(map[eKey]int, len(tris)*3)
	for _, tr := range tris {
		vs := [3]vKey{q(tr.A), q(tr.B), q(tr.C)}
		for k := 0; k < 3; k++ {
			a, b := vs[k], vs[(k+1)%3]
			if a == b {
				continue
			}
			edges[eKey{a, b}]++
		}
	}
	free := 0
	for ek, cnt := range edges {
		if edges[eKey{ek.b, ek.a}] != cnt {
			free++
		}
	}
	return free
}

func TestExportIGES_NonWingNURBSEntity128AllBodyTypes(t *testing.T) {
	t.Parallel()
	m := &model.AircraftModel{
		Meta:      model.AircraftMetadata{ID: "IGES_ALL_BODIES", Name: "All-Body NURBS Aircraft"},
		Structure: model.StructureSpec{MaterialSpec: "AMS-4045 (7075-T6)"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fus_main", Name: "Main Fuselage", Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
						{StationX: 2.0, Width: 1.1, Height: 1.2, Shape: "ellipse"},
						{StationX: 5.0, Width: 0.9, Height: 0.9, Shape: "ellipse"},
						{StationX: 7.0, Width: 0.15, Height: 0.15, Shape: "ellipse"},
					},
				},
				{
					ID: "dorsal_fairing", Name: "Dorsal Fairing", Role: "pod",
					OriginCAD: math3d.Vec3{X: 1.2, Y: 0, Z: 0.55},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.15, Shape: "ellipse"},
						{StationX: 0.8, Width: 0.72, Height: 0.45, Shape: "ellipse"},
						{StationX: 1.8, Width: 0.35, Height: 0.20, Shape: "ellipse"},
					},
				},
				{
					ID: "canopy_top", Name: "Legacy Canopy", Role: "canopy",
					OriginCAD: math3d.Vec3{X: 1.2, Y: 0, Z: 0.55},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.15, Shape: "ellipse"},
						{StationX: 0.8, Width: 0.72, Height: 0.45, Shape: "ellipse"},
						{StationX: 1.8, Width: 0.35, Height: 0.20, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{{
				ID: "wing_main", Name: "Main Wing", Role: "main_wing", Symmetric: true,
				OriginCAD: math3d.Vec3{X: 2.2, Y: 0, Z: 0.0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 1.8, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					{SpanY: 4.5, Chord: 0.9, SweepRad: 0.18, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2410"}},
				},
			}},
			Nacelles: []model.NacelleSpec{{
				ID: "nac_1", Name: "Engine Nacelle",
				OriginCAD: math3d.Vec3{X: 2.1, Y: 1.6, Z: -0.35},
				Length:    1.8, InletDia: 0.52, MaxDia: 0.68, ExitDia: 0.46,
				Symmetric: true,
			}},
			Stores: []model.StoreSpec{{
				ID: "pod_sensor", Name: "Survey Sensor Pod",
				MountCAD:  math3d.Vec3{X: 2.6, Y: 2.4, Z: -0.25},
				Length:    1.2, Diameter: 0.24, Symmetric: false,
			}},
		},
	}
	if err := m.Finalize(); err != nil {
		t.Fatal(err)
	}

	raw, err := ExportIGES(m)
	if err != nil {
		t.Fatalf("ExportIGES: %v", err)
	}
	text := string(raw)
	if strings.Contains(text, "NaN") || strings.Contains(text, "Inf") {
		t.Fatal("IGES output contains non-finite values")
	}

	// Count Directory Entry cards for Entity 128 (2 DE cards per entity).
	var de128Lines, p128Starts int
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if len(line) != 80 {
			t.Fatalf("IGES line length = %d, want 80: %q", len(line), line)
		}
		sec := line[72]
		if sec == 'D' && strings.TrimSpace(line[:8]) == "128" {
			de128Lines++
		}
		if sec == 'P' && strings.HasPrefix(strings.TrimSpace(line[:64]), "128,") {
			p128Starts++
		}
	}
	// Expected >= 7 Entity 128 surfaces:
	// 1 fuselage + 1 dorsal fairing + 4 wing patches (stbd+port upper/lower) + 2 nacelles (stbd+port) + 1 sensor pod = 9
	// (legacy canopy_top must be skipped).
	if de128Lines < 14 || de128Lines%2 != 0 {
		t.Fatalf("expected >=14 even DE Entity 128 lines (>=7 surfaces), got %d", de128Lines)
	}
	if p128Starts != de128Lines/2 {
		t.Fatalf("Entity 128 P-section starts (%d) != DE entity count (%d)", p128Starts, de128Lines/2)
	}
	if p128Starts < 9 {
		t.Fatalf("expected >=9 Entity 128 surfaces (fuselage+fairing+4 wing+2 nacelles+pod), got %d", p128Starts)
	}
	// IGES 5.3 DE card 2 entity label field is 8 chars wide (columns 57..64).
	for _, label := range []string{"fus_main", "dorsal_f", "nac_1_nu", "pod_sens"} {
		if !strings.Contains(text, label) {
			t.Fatalf("IGES output missing non-wing NURBS 8-char DE label %q", label)
		}
	}
	if strings.Contains(text, "canopy_t") {
		t.Fatal("IGES output must not emit legacy canopy_top NURBS surface")
	}
}

func TestExportSTEPAP242_SolidVsNURBSModeAndColorsMaterials(t *testing.T) {
	t.Parallel()
	m := sampleAircraft()
	liv := livery.DefaultForAircraft(m)

	solidSTEP, err := ExportSTEPAP242Extended(m, STEPExportOptions{
		PMI: STEPPMIOptions{
			IncludePMI: true,
			Mode:       STEPModeSolidBRepDFM,
		},
		Livery: &liv,
	})
	if err != nil {
		t.Fatalf("ExportSTEPAP242Extended(SolidBRepDFM): %v", err)
	}
	solidText := string(solidSTEP)
	if !strings.Contains(solidText, "MANIFOLD_SOLID_BREP") {
		t.Fatal("SolidBRepDFM mode missing MANIFOLD_SOLID_BREP")
	}
	if !strings.Contains(solidText, "COLOUR_RGB") || !strings.Contains(solidText, "STYLED_ITEM") {
		t.Fatal("STEP AP242 output missing per-part COLOUR_RGB / STYLED_ITEM")
	}

	nurbsSTEP, err := ExportSTEPAP242Extended(m, STEPExportOptions{
		PMI: STEPPMIOptions{
			IncludePMI: true,
			Mode:       STEPModeNURBSPatches,
		},
		Livery: &liv,
	})
	if err != nil {
		t.Fatalf("ExportSTEPAP242Extended(NURBSPatches): %v", err)
	}
	nurbsText := string(nurbsSTEP)
	if !strings.Contains(nurbsText, "B_SPLINE_SURFACE_WITH_KNOTS") {
		t.Fatal("NURBSPatches mode missing B_SPLINE_SURFACE_WITH_KNOTS")
	}
	if !strings.Contains(nurbsText, "COLOUR_RGB") {
		t.Fatal("NURBSPatches mode missing COLOUR_RGB")
	}
}

func TestExportSTEPAP242_AnnularOpenDuctZeroFreeEdges(t *testing.T) {
	t.Parallel()
	m := &model.AircraftModel{
		Meta:      model.AircraftMetadata{ID: "ANNULAR_DUCTS", Name: "Annular Open Ducts"},
		Structure: model.StructureSpec{MaterialSpec: "TI-6AL-4V"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:              "duct_fus",
				Name:            "Walled Open Duct",
				Role:            "intake",
				FrontCapType:    model.FuselageCapOpen,
				RearCapType:     model.FuselageCapOpen,
				ShellThicknessM: 0.03,
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.6, Height: 0.6, Shape: "ellipse"},
					{StationX: 2.0, Width: 0.7, Height: 0.7, Shape: "ellipse"},
				},
			}},
			Nacelles: []model.NacelleSpec{{
				ID:              "nac_open",
				Name:            "Open Flow-Through Nacelle",
				OriginCAD:       math3d.Vec3{X: 1.0, Y: 1.8, Z: 0.0},
				Length:          1.6,
				InletDia:        0.55,
				MaxDia:          0.68,
				ExitDia:         0.48,
				ShellThicknessM: 0.025,
				Symmetric:       false,
			}},
			Intakes: []intake.IntakeSpec{intake.DefaultPitotIntake()},
			SDucts:  []intake.SDuctSpec{intake.DefaultSDuctSpec()},
			Nozzles: []intake.NozzleSpec{intake.DefaultConvergentNozzle()},
		},
	}
	if err := m.Finalize(); err != nil {
		t.Fatal(err)
	}

	asm := aircraftToCADAssembly(m)
	if len(asm.Parts) != 5 {
		t.Fatalf("expected 5 annular duct parts (walled fuselage + nacelle + intake + sduct + nozzle), got %d", len(asm.Parts))
	}
	for _, p := range asm.Parts {
		if len(p.Triangles) == 0 {
			t.Fatalf("part %q has 0 triangles", p.ID)
		}
		if free := countDirectedFreeEdgesMM(p.Triangles); free != 0 {
			t.Fatalf("annular open-duct part %q has %d free edges, want 0 (watertight hollow wall)", p.ID, free)
		}
	}

	raw, err := ExportSTEPAP242(m, STEPPMIOptions{IncludePMI: true, Mode: STEPModeSolidBRepDFM})
	if err != nil {
		t.Fatalf("ExportSTEPAP242(annular ducts): %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "MANIFOLD_SOLID_BREP") {
		t.Fatal("annular duct STEP missing MANIFOLD_SOLID_BREP")
	}
	if strings.Contains(text, "OPEN_SHELL") {
		t.Fatal("watertight annular duct STEP should emit closed solids, not OPEN_SHELL")
	}
}
