//go:build internal_research

package scene

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertFiniteMesh(t *testing.T, mb *MeshBuffer, wantCompID uint32) {
	t.Helper()
	if mb == nil || mb.TriangleCount() == 0 {
		t.Fatalf("expected non-empty mesh")
	}
	if len(mb.Positions)%3 != 0 || len(mb.Normals) != len(mb.Positions) {
		t.Fatalf("mismatched positions (%d) / normals (%d)", len(mb.Positions), len(mb.Normals))
	}
	for i, v := range mb.Positions {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("non-finite position at index %d: %v", i, v)
		}
	}
	for i, v := range mb.Normals {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("non-finite normal at index %d: %v", i, v)
		}
	}
	if len(mb.ComponentID) != mb.TriangleCount() {
		t.Fatalf("ComponentID len = %d, want %d", len(mb.ComponentID), mb.TriangleCount())
	}
	for i, cid := range mb.ComponentID {
		if cid != wantCompID {
			t.Fatalf("tri %d compID = %d, want %d", i, cid, wantCompID)
		}
	}
	if mb.BBox.IsEmpty() {
		t.Fatalf("expected non-empty BBox")
	}
}

func TestBuildHardwareMeshArchetypes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		item  hardware.HardwareItem
		minTr int
	}{
		{
			name:  "agm158_jassm",
			item:  hardware.HardwareItem{CatalogID: "agm158_jassm", Category: hardware.CategoryWeapons, LengthM: 4.27, WidthM: 0.55, HeightM: 0.45},
			minTr: 80,
		},
		{
			name:  "agm158c_lrasm",
			item:  hardware.HardwareItem{CatalogID: "agm158c_lrasm", Category: hardware.CategoryWeapons, LengthM: 4.27, WidthM: 0.55, HeightM: 0.45},
			minTr: 80,
		},
		{
			name:  "storm_shadow",
			item:  hardware.HardwareItem{CatalogID: "storm_shadow", Category: hardware.CategoryWeapons, LengthM: 5.10, WidthM: 0.63, HeightM: 0.48},
			minTr: 80,
		},
		{
			name:  "agm154_jsow",
			item:  hardware.HardwareItem{CatalogID: "agm154_jsow", Category: hardware.CategoryWeapons, LengthM: 4.06, WidthM: 0.33, HeightM: 0.33},
			minTr: 80,
		},
		{
			name:  "aim120d_amraam",
			item:  hardware.HardwareItem{CatalogID: "aim120d_amraam", Category: hardware.CategoryWeapons, LengthM: 3.66, WidthM: 0.178, HeightM: 0.178},
			minTr: 120,
		},
		{
			name:  "aim9x_sidewinder",
			item:  hardware.HardwareItem{CatalogID: "aim9x_sidewinder", Category: hardware.CategoryWeapons, LengthM: 3.02, WidthM: 0.127, HeightM: 0.127},
			minTr: 120,
		},
		{
			name:  "mbda_meteor_ramjet",
			item:  hardware.HardwareItem{CatalogID: "mbda_meteor", Category: hardware.CategoryWeapons, LengthM: 3.67, WidthM: 0.178, HeightM: 0.178},
			minTr: 140,
		},
		{
			name:  "iris_t",
			item:  hardware.HardwareItem{CatalogID: "iris_t", Category: hardware.CategoryWeapons, LengthM: 2.94, WidthM: 0.127, HeightM: 0.127},
			minTr: 120,
		},
		{
			name:  "agm114_hellfire",
			item:  hardware.HardwareItem{CatalogID: "agm114_hellfire", Category: hardware.CategoryWeapons, LengthM: 1.63, WidthM: 0.18, HeightM: 0.18},
			minTr: 120,
		},
		{
			name:  "mbda_brimstone",
			item:  hardware.HardwareItem{CatalogID: "mbda_brimstone", Category: hardware.CategoryWeapons, LengthM: 1.80, WidthM: 0.18, HeightM: 0.18},
			minTr: 120,
		},
		{
			name:  "gbu39_sdb",
			item:  hardware.HardwareItem{CatalogID: "gbu39_sdb", Category: hardware.CategoryWeapons, LengthM: 1.80, WidthM: 0.19, HeightM: 0.19},
			minTr: 120,
		},
		{
			name:  "bru61_rack",
			item:  hardware.HardwareItem{CatalogID: "bru61_rack", Category: hardware.CategoryWeapons, LengthM: 3.63, WidthM: 0.42, HeightM: 0.36},
			minTr: 80,
		},
		{
			name:  "gbu31_jdam",
			item:  hardware.HardwareItem{CatalogID: "gbu31_jdam", Category: hardware.CategoryWeapons, LengthM: 3.88, WidthM: 0.46, HeightM: 0.46},
			minTr: 150,
		},
		{
			name:  "tank_370gal",
			item:  hardware.HardwareItem{CatalogID: "tank_370gal", Category: hardware.CategoryFuel, Mount: hardware.MountExternal, LengthM: 5.79, WidthM: 0.65, HeightM: 0.65},
			minTr: 150,
		},
		{
			name:  "lau128_rail",
			item:  hardware.HardwareItem{CatalogID: "lau128_rail", Category: hardware.CategoryWeapons, Mount: hardware.MountExternal, LengthM: 2.75, WidthM: 0.14, HeightM: 0.18},
			minTr: 140,
		},
		{
			name:  "wing_pylon_launcher",
			item:  hardware.HardwareItem{CatalogID: "wing_pylon_launcher", Category: hardware.CategoryWeapons, Mount: hardware.MountExternal, LengthM: 2.65, WidthM: 0.18, HeightM: 0.36},
			minTr: 280,
		},
		{
			name:  "sniper_atp",
			item:  hardware.HardwareItem{CatalogID: "sniper_atp", Category: hardware.CategoryAvionics, Mount: hardware.MountExternal, LengthM: 2.52, WidthM: 0.30, HeightM: 0.30},
			minTr: 100,
		},
		{
			name:  "an_aaq40_eots",
			item:  hardware.HardwareItem{CatalogID: "an_aaq40_eots", Category: hardware.CategoryAvionics, LengthM: 0.78, WidthM: 0.48, HeightM: 0.38},
			minTr: 100,
		},
		{
			name:  "martin_baker_us16e",
			item:  hardware.HardwareItem{CatalogID: "martin_baker_us16e", Category: hardware.CategoryCockpit, LengthM: 0.78, WidthM: 0.56, HeightM: 1.32},
			minTr: 100,
		},
		{
			name:  "aces_ii_cockpit",
			item:  hardware.HardwareItem{CatalogID: "aces_ii_cockpit", Category: hardware.CategoryCockpit, LengthM: 1.95, WidthM: 0.92, HeightM: 0.88},
			minTr: 100,
		},
		{
			name:  "an_apg77",
			item:  hardware.HardwareItem{CatalogID: "an_apg77", Category: hardware.CategoryAvionics, LengthM: 0.92, WidthM: 0.92, HeightM: 0.65},
			minTr: 120,
		},
		{
			name:  "captor_e",
			item:  hardware.HardwareItem{CatalogID: "captor_e", Category: hardware.CategoryAvionics, LengthM: 0.76, WidthM: 0.76, HeightM: 0.56},
			minTr: 120,
		},
		{
			name:  "nose_gear_fighter",
			item:  hardware.HardwareItem{CatalogID: "nose_gear_fighter", Category: hardware.CategoryGear, LengthM: 0.85, WidthM: 0.42, HeightM: 1.35},
			minTr: 200,
		},
		{
			name:  "main_gear_fighter",
			item:  hardware.HardwareItem{CatalogID: "main_gear_fighter", Category: hardware.CategoryGear, LengthM: 1.15, WidthM: 0.52, HeightM: 1.48},
			minTr: 150,
		},
		{
			name:  "f119_pw_100_engine",
			item:  hardware.HardwareItem{CatalogID: "f119_pw_100", Category: hardware.CategoryEngine, LengthM: 5.16, WidthM: 1.17, HeightM: 1.17},
			minTr: 150,
		},
		{
			name:  "dsi_s_duct",
			item:  hardware.HardwareItem{CatalogID: "dsi_s_duct", Category: hardware.CategoryInletNozzle, LengthM: 3.40, WidthM: 0.78, HeightM: 0.68},
			minTr: 100,
		},
		{
			name:  "iwb_main_bay",
			item:  hardware.HardwareItem{CatalogID: "iwb_main_bay", Category: hardware.CategoryWeapons, LengthM: 3.90, WidthM: 1.32, HeightM: 0.56},
			minTr: 80,
		},
	}

	center := math3d.Vec3{X: 5.0, Y: 1.2, Z: -0.3}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mb := BuildHardwareMesh(tc.item, center, 1042)
			assertFiniteMesh(t, mb, 1042)
			if mb.TriangleCount() < tc.minTr {
				t.Fatalf("%s triangle count = %d, want >= %d", tc.name, mb.TriangleCount(), tc.minTr)
			}
		})
	}
}

func TestBuildHardwarePartsSymmetricAndClash(t *testing.T) {
	t.Parallel()

	layout := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:          "pylon_l",
				CatalogID:   "aim120d_amraam",
				Category:    hardware.CategoryWeapons,
				Mount:       hardware.MountExternal,
				Symmetric:   true,
				PositionCAD: math3d.Vec3{X: 7.0, Y: 2.5, Z: -0.4},
				LengthM:     3.66,
				WidthM:      0.18,
				HeightM:     0.18,
			},
			{
				ID:          "eng_1",
				CatalogID:   "f110_ge_129",
				Category:    hardware.CategoryEngine,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 11.0, Y: 0.0, Z: 0.0},
				LengthM:     4.62,
				WidthM:      1.18,
				HeightM:     1.18,
			},
		},
	}

	parts := BuildHardwareParts(layout, map[string]bool{"eng_1": true})
	if len(parts) < 8 {
		t.Fatalf("expected >= 8 parts (2 symmetric multi-material missiles + multi-part engine), got %d", len(parts))
	}
	var externalCount, internalCount int
	foundNegYMissile := false
	foundPlume := false
	for i, p := range parts {
		if p.External {
			externalCount++
			if p.Mesh.BBox.Max.Y < 0 {
				foundNegYMissile = true
			}
			continue
		}
		internalCount++
		if p.Role == "hw_exhaust_plume" {
			foundPlume = true
			if !p.Deflected {
				t.Fatalf("clashing engine plume part %d expected Deflected=true for hazard crimson tint", i)
			}
			continue
		}
		if p.Role != "hw_clash" {
			t.Fatalf("clashing engine part %d role = %q, want hw_clash", i, p.Role)
		}
		if p.Color.A != 0 {
			t.Fatalf("clashing engine part %d should clear Color override, got %+v", i, p.Color)
		}
	}
	if externalCount < 2 || internalCount < 2 {
		t.Fatalf("expected both external (%d) and internal (%d) hardware parts", externalCount, internalCount)
	}
	if !foundPlume {
		t.Fatalf("expected hw_exhaust_plume part for jet engine eng_1")
	}
	if !foundNegYMissile {
		t.Fatalf("expected mirrored external missile submeshes on -Y")
	}
}

func TestBuildHardwarePartsEngineCatalogAndCustomMeshFallback(t *testing.T) {
	t.Parallel()

	engineIDs := []string{"f119_pw_100", "ge9x_105b", "pt6a_67", "pegasus_11_61"}
	for _, catID := range engineIDs {
		t.Run(catID, func(t *testing.T) {
			t.Parallel()
			entry, ok := hardware.Lookup(catID)
			if !ok {
				t.Fatalf("expected catalog entry %q", catID)
			}
			layout := &hardware.HardwareLayout{
				Items: []hardware.HardwareItem{{
					ID:          "eng_" + catID,
					CatalogID:   catID,
					Category:    hardware.CategoryEngine,
					Mount:       entry.Mount,
					Symmetric:   true,
					PositionCAD: math3d.Vec3{X: 8.0, Y: 1.5, Z: 0.0},
					LengthM:     entry.LengthM,
					WidthM:      entry.WidthM,
					HeightM:     entry.HeightM,
				}},
			}
			parts := BuildHardwareParts(layout, nil)
			if len(parts) < 4 {
				t.Fatalf("%s expected multi-part symmetric engine (>= 4 parts), got %d", catID, len(parts))
			}
			compIDs := make(map[uint32]bool)
			for _, p := range parts {
				if p.Mesh == nil || p.Mesh.TriangleCount() == 0 {
					t.Fatalf("%s emitted empty sub-part mesh", catID)
				}
				for _, cid := range p.Mesh.ComponentID {
					compIDs[cid] = true
				}
			}
			if len(compIDs) != 2 {
				t.Fatalf("%s expected 2 distinct compIDs for symmetric engine twins, got %d (%v)", catID, len(compIDs), compIDs)
			}
		})
	}

	// Custom mesh path load and fallback on missing file
	dir := t.TempDir()
	customPath := filepath.Join(dir, "custom_pod.stl")
	writeBinarySTL(t, customPath, [][3][3]float32{
		{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}},
		{{0, 0, 0}, {0, 1, 0}, {0, 0, 1}},
	})
	item := hardware.HardwareItem{
		CatalogID: "custom_test_pod",
		Category:  hardware.CategoryAvionics,
		LengthM:   1.2,
		WidthM:    0.5,
		HeightM:   0.4,
	}
	center := math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.2}

	mbCustom := buildHardwareMeshWithEntry(item, hardware.CatalogEntry{CustomMeshPath: customPath}, center, 1101)
	assertFiniteMesh(t, mbCustom, 1101)
	if mbCustom.TriangleCount() != 2 {
		t.Fatalf("custom STL tri count = %d, want 2", mbCustom.TriangleCount())
	}

	mbFallback := buildHardwareMeshWithEntry(item, hardware.CatalogEntry{CustomMeshPath: filepath.Join(dir, "missing.stl")}, center, 1102)
	assertFiniteMesh(t, mbFallback, 1102)
	if mbFallback.TriangleCount() <= 2 {
		t.Fatalf("expected procedural fallback mesh (> 2 tris), got %d", mbFallback.TriangleCount())
	}
}

func writeBinarySTL(t *testing.T, path string, tris [][3][3]float32) {
	t.Helper()
	buf := make([]byte, 84+len(tris)*50)
	copy(buf[:80], []byte("aperture-test-binary-stl"))
	binary.LittleEndian.PutUint32(buf[80:84], uint32(len(tris)))
	off := 84
	for _, tri := range tris {
		// Normal left zero (importer recomputes from vertices)
		vOff := off + 12
		for v := 0; v < 3; v++ {
			for c := 0; c < 3; c++ {
				binary.LittleEndian.PutUint32(buf[vOff:vOff+4], math.Float32bits(tri[v][c]))
				vOff += 4
			}
		}
		off += 50
	}
	if err := os.WriteFile(path, buf, 0o600); err != nil {
		t.Fatalf("write binary STL: %v", err)
	}
}

func TestLoadCustomHardwareMeshFormatsAndGuards(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	// 1. Valid binary STL
	binPath := filepath.Join(dir, "pod.stl")
	writeBinarySTL(t, binPath, [][3][3]float32{
		{{0, 0, 0}, {2, 0, 0}, {0, 1, 0}},
		{{0, 0, 0}, {0, 1, 0}, {0, 0, 4}},
	})
	target := math3d.Vec3{X: 3.0, Y: 0.5, Z: 0.6}
	center := math3d.Vec3{X: 4.0, Y: -1.5, Z: 0.2}
	mbBin, err := LoadCustomHardwareMesh(binPath, target, center, 1007)
	if err != nil {
		t.Fatalf("LoadCustomHardwareMesh binary STL failed: %v", err)
	}
	assertFiniteMesh(t, mbBin, 1007)
	if mbBin.TriangleCount() != 2 {
		t.Fatalf("binary STL tri count = %d, want 2", mbBin.TriangleCount())
	}
	spanX := mbBin.BBox.Max.X - mbBin.BBox.Min.X
	spanY := mbBin.BBox.Max.Y - mbBin.BBox.Min.Y
	spanZ := mbBin.BBox.Max.Z - mbBin.BBox.Min.Z
	if math.Abs(spanX-target.X) > 1e-3 || math.Abs(spanY-target.Y) > 1e-3 || math.Abs(spanZ-target.Z) > 1e-3 {
		t.Fatalf("binary STL normalized span = (%.3f, %.3f, %.3f), want (%.3f, %.3f, %.3f)", spanX, spanY, spanZ, target.X, target.Y, target.Z)
	}
	gotCenterX := 0.5 * (mbBin.BBox.Min.X + mbBin.BBox.Max.X)
	if math.Abs(gotCenterX-center.X) > 1e-3 {
		t.Fatalf("binary STL center X = %.3f, want %.3f", gotCenterX, center.X)
	}

	// 2. Valid ASCII STL
	asciiPath := filepath.Join(dir, "fin.stl")
	asciiSTL := `solid fin
  facet normal 0 0 1
    outer loop
      vertex 0 0 0
      vertex 1 0 0
      vertex 0 1 0
    endloop
  endfacet
endsolid fin
`
	if err := os.WriteFile(asciiPath, []byte(asciiSTL), 0o600); err != nil {
		t.Fatal(err)
	}
	mbASCII, err := LoadCustomHardwareMesh(asciiPath, target, center, 1008)
	if err != nil {
		t.Fatalf("LoadCustomHardwareMesh ASCII STL failed: %v", err)
	}
	assertFiniteMesh(t, mbASCII, 1008)
	if mbASCII.TriangleCount() != 1 {
		t.Fatalf("ASCII STL tri count = %d, want 1", mbASCII.TriangleCount())
	}

	// 3. Valid OBJ with triangle + quad (fan-triangulated to 3 triangles total)
	objPath := filepath.Join(dir, "store.obj")
	objData := `# test obj
v 0 0 0
v 1 0 0
v 1 1 0
v 0 1 0
v 0.5 0.5 1
f 1/1/1 2/2/1 3/3/1 4/4/1
f 1//2 2//2 5//2
`
	if err := os.WriteFile(objPath, []byte(objData), 0o600); err != nil {
		t.Fatal(err)
	}
	mbOBJ, err := LoadCustomHardwareMesh(objPath, target, center, 1009)
	if err != nil {
		t.Fatalf("LoadCustomHardwareMesh OBJ failed: %v", err)
	}
	assertFiniteMesh(t, mbOBJ, 1009)
	if mbOBJ.TriangleCount() != 3 {
		t.Fatalf("OBJ tri count = %d, want 3 (1 quad->2 + 1 tri)", mbOBJ.TriangleCount())
	}

	// 4. Reject NaN vertex in binary STL
	nanPath := filepath.Join(dir, "nan.stl")
	nan := float32(math.NaN())
	writeBinarySTL(t, nanPath, [][3][3]float32{
		{{nan, 0, 0}, {1, 0, 0}, {0, 1, 0}},
	})
	if _, err := LoadCustomHardwareMesh(nanPath, target, center, 1); err == nil {
		t.Fatalf("expected error for NaN vertex in STL")
	}

	// 5. Reject > 100,000 triangles in binary STL
	hugePath := filepath.Join(dir, "huge.stl")
	hugeTriCount := uint32(maxImportedTriangles + 1)
	hugeBuf := make([]byte, 84+int(hugeTriCount)*50)
	binary.LittleEndian.PutUint32(hugeBuf[80:84], hugeTriCount)
	if err := os.WriteFile(hugePath, hugeBuf, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCustomHardwareMesh(hugePath, target, center, 1); err == nil {
		t.Fatalf("expected error for oversized >100k triangle STL")
	}

	// 6. Path validation rejections (empty, traversal, unsupported ext)
	badPaths := []string{
		"",
		"   ",
		"../secret.stl",
		filepath.Join(dir, "..", "pod.stl"),
		filepath.Join(dir, "model.step"),
		filepath.Join(dir, "model.fbx"),
	}
	for _, bp := range badPaths {
		if _, err := LoadCustomHardwareMesh(bp, target, center, 1); err == nil {
			t.Fatalf("expected path validation error for %q", bp)
		}
	}

	// 7. Reject directory path with valid extension
	dirWithExt := filepath.Join(dir, "folder.stl")
	if err := os.Mkdir(dirWithExt, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCustomHardwareMesh(dirWithExt, target, center, 1); err == nil || !strings.Contains(err.Error(), "invalid custom mesh path") {
		t.Fatalf("expected invalid custom mesh path error for directory, got %v", err)
	}

	// 8. Reject oversized file (> maxImportedFileBytes) using sparse truncate
	oversizedPath := filepath.Join(dir, "oversized.stl")
	of, err := os.Create(oversizedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := of.Truncate(maxImportedFileBytes + 1); err != nil {
		_ = of.Close()
		t.Fatal(err)
	}
	if err := of.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCustomHardwareMesh(oversizedPath, target, center, 1); err == nil {
		t.Fatalf("expected error for oversized file > %d bytes", maxImportedFileBytes)
	}

	// 9. Reject OBJ exceeding maxImportedVertices (300,000)
	var objBuf bytes.Buffer
	line := []byte("v 0 0 0\n")
	objBuf.Grow((maxImportedVertices + 2) * len(line))
	for i := 0; i <= maxImportedVertices; i++ {
		objBuf.Write(line)
	}
	hugeOBJPath := filepath.Join(dir, "huge_verts.obj")
	if err := os.WriteFile(hugeOBJPath, objBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCustomHardwareMesh(hugeOBJPath, target, center, 1); err == nil || !strings.Contains(err.Error(), "vertex limit") {
		t.Fatalf("expected vertex limit error for > %d OBJ vertices, got %v", maxImportedVertices, err)
	}
}

func TestBuildHardwarePartsExhaustPlumeMesh(t *testing.T) {
	t.Parallel()

	layout := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:          "twin_jet",
				CatalogID:   "f119_pw_100",
				Category:    hardware.CategoryEngine,
				Mount:       hardware.MountInternal,
				Symmetric:   true,
				PositionCAD: math3d.Vec3{X: 12.0, Y: 0.75, Z: 0.0},
				LengthM:     5.16,
				WidthM:      1.17,
				HeightM:     1.17,
			},
			{
				ID:          "prop_engine",
				CatalogID:   "pt6a_67",
				Category:    hardware.CategoryEngine,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
				LengthM:     1.80,
				WidthM:      0.55,
				HeightM:     0.55,
			},
		},
	}

	// Cold, non-clashing CAD engines must NOT emit translucent orange plume cones.
	coldParts := BuildHardwareParts(layout, nil)
	for _, p := range coldParts {
		if p.Role == "hw_exhaust_plume" {
			t.Fatalf("expected 0 hw_exhaust_plume parts for cold non-clashing engines in BuildHardwareParts")
		}
	}

	// Explicit thermal clearance / active throttle option emits 2 plumes for symmetric twin_jet (0 for turboprop).
	parts := BuildHardwarePartsWithOptions(layout, nil, HardwarePartsOptions{IncludeExhaustPlumes: true})
	var plumes []MovingPartMesh
	for _, p := range parts {
		if p.Role == "hw_exhaust_plume" {
			plumes = append(plumes, p)
		}
	}
	if len(plumes) != 2 {
		t.Fatalf("expected 2 hw_exhaust_plume parts for symmetric twin_jet (and 0 for turboprop), got %d", len(plumes))
	}
	wantXExit := 12.0 + 0.5*5.16
	for idx, pl := range plumes {
		if pl.External {
			t.Errorf("plume %d expected External=false for X-Ray visibility", idx)
		}
		if pl.Deflected {
			t.Errorf("non-clashing plume %d expected Deflected=false", idx)
		}
		if pl.Mesh == nil || pl.Mesh.TriangleCount() < 100 {
			t.Fatalf("plume %d expected 2-stage cone mesh (>= 100 tris), got %v", idx, pl.Mesh)
		}
		if math.Abs(pl.Mesh.BBox.Min.X-wantXExit) > 0.05 {
			t.Errorf("plume %d Min.X = %.2f, want ~%.2f", idx, pl.Mesh.BBox.Min.X, wantXExit)
		}
		if math.Abs((pl.Mesh.BBox.Max.X-pl.Mesh.BBox.Min.X)-3.5) > 0.05 {
			t.Errorf("plume %d length = %.2f m, want 3.50 m", idx, pl.Mesh.BBox.Max.X-pl.Mesh.BBox.Min.X)
		}
	}
}
