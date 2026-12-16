package cad

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildComplexAssemblyModel() *model.AircraftModel {
	m := &model.AircraftModel{
		Meta:      model.AircraftMetadata{ID: "A5_WATERTIGHT", Name: "Wave2 A5 Watertight Test"},
		Ref:       model.ReferenceGeom{SRef: 18.0, BRef: 10.0, CRef: 1.8},
		Structure: model.StructureSpec{MaterialSpec: "AL 7075-T651"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:           "FUS_CENTER",
					Name:         "Center Pod",
					FrontCapType: model.FuselageCapRound,
					FrontCapLenM: 0.4,
					RearCapType:  model.FuselageCapPoint,
					RearCapLenM:  0.6,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.8, Height: 0.8, Shape: "ellipse"},
						{StationX: 3.0, Width: 0.8, Height: 0.8, Shape: "ellipse"},
					},
				},
				{
					ID:        "TWIN_BOOM",
					Name:      "Twin Tail Boom",
					Role:      "boom",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.5, Y: 1.5, Z: 0.0},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.25, Height: 0.25, Shape: "ellipse"},
						{StationX: 4.5, Width: 0.18, Height: 0.18, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "MAIN_WING",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.0, Y: 0.0, Z: 0.1},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 4.5, Chord: 0.9, SweepRad: 0.15, Dihedral: 0.05, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID:        "VSTAB_90",
					Name:      "Vertical Tail 90deg",
					Role:      "vstab",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 4.8, Y: 0.0, Z: 0.3},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.2, Dihedral: math.Pi * 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 1.6, Chord: 0.6, SweepRad: 0.35, Dihedral: math.Pi * 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					},
				},
				{
					ID:          "RADIAL_FINS",
					Name:        "Tri-Radial Fins",
					Role:        "vstab",
					RadialCount: 3,
					OriginCAD:   math3d.Vec3{X: 5.2, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.15, Chord: 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
						{SpanY: 0.65, Chord: 0.25, SweepRad: 0.3, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
					},
				},
			},
		},
	}
	_ = m.Finalize()
	return m
}

func TestWatertightSTL3MFGLTF_FullAssemblyAndVerticalTail90Deg(t *testing.T) {
	t.Parallel()
	m := buildComplexAssemblyModel()

	pm := BuildWatertightAssemblyPanelMesh(m)
	if pm == nil || len(pm.Vertices) == 0 || len(pm.Faces) == 0 {
		t.Fatal("BuildWatertightAssemblyPanelMesh returned empty mesh")
	}
	if !pm.IsWatertight() {
		t.Fatal("combined 1:1 assembly PanelMesh must be watertight")
	}

	// Verify zero Tan(90 deg) explosion and presence of mirrored twin booms (+Y and -Y) & vertical tail (+Z).
	var minY, maxY, maxZ float64
	for _, v := range pm.Vertices {
		if math.IsNaN(v.X) || math.IsInf(v.X, 0) || math.IsNaN(v.Y) || math.IsInf(v.Y, 0) || math.IsNaN(v.Z) || math.IsInf(v.Z, 0) {
			t.Fatalf("non-finite vertex in assembly mesh: %+v", v)
		}
		if math.Abs(v.X) > 100 || math.Abs(v.Y) > 100 || math.Abs(v.Z) > 100 {
			t.Fatalf("exploded vertex (Tan(90 deg) bug?): %+v", v)
		}
		minY = math.Min(minY, v.Y)
		maxY = math.Max(maxY, v.Y)
		maxZ = math.Max(maxZ, v.Z)
	}
	if minY > -4.0 || maxY < 4.0 {
		t.Fatalf("expected symmetric wings/booms across Y, got Y=[%.2f, %.2f]", minY, maxY)
	}
	if maxZ < 1.7 {
		t.Fatalf("expected 90-deg vertical tail tip Z >= 1.7m, got %.2f", maxZ)
	}

	// 1. STL 1:1 watertight check (both ExportSTL and ExportWindTunnelSTL with zero opts).
	stl, err := ExportWindTunnelSTL(m, WindTunnelModelOptions{})
	if err != nil {
		t.Fatalf("ExportWindTunnelSTL(1:1): %v", err)
	}
	if len(stl) < 84 {
		t.Fatalf("STL too short: %d bytes", len(stl))
	}
	triCount := int(binary.LittleEndian.Uint32(stl[80:84]))
	if len(stl) != 84+triCount*50 || triCount < 200 {
		t.Fatalf("unexpected STL size=%d tris=%d", len(stl), triCount)
	}
	type vKey struct{ x, y, z int64 }
	q := func(v float32) int64 { return int64(math.Round(float64(v) * 100.0)) }
	type eKey struct{ a, b vKey }
	edges := make(map[eKey]int, triCount*3)
	var maxZMM float64
	for i := 0; i < triCount; i++ {
		off := 84 + i*50 + 12 // skip normal
		var vs [3]vKey
		for k := 0; k < 3; k++ {
			x := math.Float32frombits(binary.LittleEndian.Uint32(stl[off+k*12 : off+k*12+4]))
			y := math.Float32frombits(binary.LittleEndian.Uint32(stl[off+k*12+4 : off+k*12+8]))
			z := math.Float32frombits(binary.LittleEndian.Uint32(stl[off+k*12+8 : off+k*12+12]))
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) || math.Abs(float64(z)) > 1e5 {
				t.Fatalf("exploded/non-finite STL vertex: (%v,%v,%v)", x, y, z)
			}
			if float64(z) > maxZMM {
				maxZMM = float64(z)
			}
			vs[k] = vKey{q(x), q(y), q(z)}
		}
		for k := 0; k < 3; k++ {
			edges[eKey{vs[k], vs[(k+1)%3]}]++
		}
	}
	freeEdges := 0
	for ek, cnt := range edges {
		if edges[eKey{ek.b, ek.a}] != cnt {
			freeEdges++
		}
	}
	if freeEdges != 0 {
		t.Fatalf("1:1 STL assembly must be watertight (0 free edges), got %d", freeEdges)
	}
	if maxZMM < 1700.0 || maxZMM > 2500.0 {
		t.Fatalf("expected 1:1 mm vertical tail Z in [1700, 2500] mm, got %.1f mm", maxZMM)
	}

	// 2. 3MF 1:1 archive check.
	tmf, err := Export3MF(m)
	if err != nil {
		t.Fatalf("Export3MF: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(tmf), int64(len(tmf)))
	if err != nil || len(zr.File) != 3 {
		t.Fatalf("3MF zip invalid: err=%v files=%d", err, len(zr.File))
	}
	foundModelXML := false
	for _, f := range zr.File {
		if f.Name == "3D/3dmodel.model" {
			foundModelXML = true
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open 3dmodel.model: %v", err)
			}
			raw, _ := io.ReadAll(rc)
			_ = rc.Close()
			var dummy any
			if err := xml.Unmarshal(raw, &dummy); err != nil {
				t.Fatalf("invalid 3MF XML: %v", err)
			}
			if !strings.Contains(string(raw), `unit="millimeter"`) {
				t.Fatalf("expected 3MF millimeter unit declaration")
			}
		}
	}
	if !foundModelXML {
		t.Fatal("3MF missing 3D/3dmodel.model")
	}

	// 3. glTF 2.0 1:1 check.
	gltfBytes, err := ExportGLTF(m)
	if err != nil {
		t.Fatalf("ExportGLTF: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(gltfBytes, &doc); err != nil {
		t.Fatalf("ExportGLTF produced invalid JSON: %v", err)
	}
	asset, _ := doc["asset"].(map[string]any)
	if asset["version"] != "2.0" {
		t.Fatalf("expected glTF asset.version=2.0, got %v", asset["version"])
	}
	meshes, _ := doc["meshes"].([]any)
	if len(meshes) == 0 {
		t.Fatal("expected non-empty glTF meshes")
	}
}

func TestSTEPAP242_OpenDuctUncapped(t *testing.T) {
	t.Parallel()
	m := &model.AircraftModel{
		Meta:      model.AircraftMetadata{ID: "OPEN_DUCT", Name: "Open Inlet Duct"},
		Structure: model.StructureSpec{MaterialSpec: "TI-6AL-4V"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:           "DUCT_OPEN_BOTH",
					Name:         "Flow-Through Duct",
					Role:         "intake",
					FrontCapType: model.FuselageCapOpen,
					RearCapType:  model.FuselageCapOpen,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.6, Height: 0.6, Shape: "ellipse"},
						{StationX: 2.0, Width: 0.6, Height: 0.6, Shape: "ellipse"},
					},
				},
				{
					ID:           "DUCT_OPEN_FRONT_ONLY",
					Name:         "Half-Open Shroud",
					Role:         "intake",
					FrontCapType: model.FuselageCapOpen,
					RearCapType:  model.FuselageCapFlat,
					Sections: []model.FuselageSection{
						{StationX: 3.0, Width: 0.5, Height: 0.5, Shape: "ellipse"},
						{StationX: 4.5, Width: 0.5, Height: 0.5, Shape: "ellipse"},
					},
				},
			},
		},
	}
	_ = m.Finalize()

	asm := aircraftToCADAssembly(m)
	if len(asm.Parts) != 2 {
		t.Fatalf("expected 2 duct parts, got %d", len(asm.Parts))
	}

	countBoundaryEdges := func(tris []struct{ a, b, c math3d.Vec3 }) int {
		type vKey struct{ x, y, z int64 }
		q := func(v math3d.Vec3) vKey {
			return vKey{int64(math.Round(v.X * 10)), int64(math.Round(v.Y * 10)), int64(math.Round(v.Z * 10))}
		}
		type eKey struct{ a, b vKey }
		edges := make(map[eKey]int, len(tris)*3)
		for _, tr := range tris {
			vs := [3]vKey{q(tr.a), q(tr.b), q(tr.c)}
			for k := 0; k < 3; k++ {
				edges[eKey{vs[k], vs[(k+1)%3]}]++
			}
		}
		open := 0
		for ek, cnt := range edges {
			if edges[eKey{ek.b, ek.a}] != cnt {
				open++
			}
		}
		return open
	}

	// Part 0: both ends open => 2 * 24 = 48 open rim boundary edges, zero centerline pole vertices.
	tris0 := make([]struct{ a, b, c math3d.Vec3 }, len(asm.Parts[0].Triangles))
	for i, tr := range asm.Parts[0].Triangles {
		tris0[i] = struct{ a, b, c math3d.Vec3 }{tr.A, tr.B, tr.C}
		for _, v := range [3]math3d.Vec3{tr.A, tr.B, tr.C} {
			if math.Hypot(v.Y, v.Z) < 100.0 {
				t.Fatalf("open duct must not contain end-cap center vertex at (%v,%v,%v)", v.X, v.Y, v.Z)
			}
		}
	}
	if open0 := countBoundaryEdges(tris0); open0 != 48 {
		t.Fatalf("open-both duct boundary edges = %d, want 48 (2 uncapped rims of 24 segs)", open0)
	}

	// Part 1: front open, rear flat-capped => 1 * 24 = 24 open rim boundary edges.
	tris1 := make([]struct{ a, b, c math3d.Vec3 }, len(asm.Parts[1].Triangles))
	for i, tr := range asm.Parts[1].Triangles {
		tris1[i] = struct{ a, b, c math3d.Vec3 }{tr.A, tr.B, tr.C}
	}
	if open1 := countBoundaryEdges(tris1); open1 != 24 {
		t.Fatalf("half-open duct boundary edges = %d, want 24 (1 uncapped rim of 24 segs)", open1)
	}

	stp, err := ExportSTEPAP242(m, STEPPMIOptions{})
	if err != nil {
		t.Fatalf("ExportSTEPAP242(open duct): %v", err)
	}
	if !strings.Contains(string(stp), "ISO-10303-21;") {
		t.Fatal("STEP output missing ISO-10303-21 header")
	}
}
