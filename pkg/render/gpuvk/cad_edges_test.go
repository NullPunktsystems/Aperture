package gpuvk

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
	"github.com/cinderflaer/aperture/pkg/storage"
)

func TestExtractCADHardEdges_FlatQuadSuppressesDiagonal(t *testing.T) {
	// Flat quad in XY plane split into two triangles along diagonal (0,0)-(1,1).
	// Only the 4 outer boundary edges must be emitted; interior diagonal must be suppressed.
	tris := []CADTriangle{
		{V0: [3]float32{0, 0, 0}, V1: [3]float32{1, 0, 0}, V2: [3]float32{1, 1, 0}},
		{V0: [3]float32{0, 0, 0}, V1: [3]float32{1, 1, 0}, V2: [3]float32{0, 1, 0}},
	}
	edges := ExtractCADHardEdges(tris, DefaultCADCreaseAngleDeg)
	if len(edges) != 4 {
		t.Fatalf("expected 4 boundary edges on flat quad (zero diagonal), got %d", len(edges))
	}
	for _, e := range edges {
		if !e.IsBoundary {
			t.Fatalf("expected boundary edge on flat quad, got %+v", e)
		}
		isDiag := (e.A == [3]float32{0, 0, 0} && e.B == [3]float32{1, 1, 0}) ||
			(e.A == [3]float32{1, 1, 0} && e.B == [3]float32{0, 0, 0})
		if isDiag {
			t.Fatalf("interior quad diagonal must never be emitted")
		}
	}
}

func TestExtractCADHardEdges_CubeEmits12CreasesZeroDiagonals(t *testing.T) {
	// Closed unit cube made of 12 triangles (2 per face) with duplicated split vertices.
	// Must emit exactly 12 hard crease edges and 0 boundary edges and 0 face diagonals.
	addQuad := func(tris *[]CADTriangle, a, b, c, d [3]float32) {
		*tris = append(*tris,
			CADTriangle{V0: a, V1: b, V2: c},
			CADTriangle{V0: a, V1: c, V2: d},
		)
	}
	p000 := [3]float32{0, 0, 0}
	p100 := [3]float32{1, 0, 0}
	p110 := [3]float32{1, 1, 0}
	p010 := [3]float32{0, 1, 0}
	p001 := [3]float32{0, 0, 1}
	p101 := [3]float32{1, 0, 1}
	p111 := [3]float32{1, 1, 1}
	p011 := [3]float32{0, 1, 1}

	var tris []CADTriangle
	addQuad(&tris, p001, p101, p111, p011) // +Z
	addQuad(&tris, p000, p010, p110, p100) // -Z
	addQuad(&tris, p100, p110, p111, p101) // +X
	addQuad(&tris, p000, p001, p011, p010) // -X
	addQuad(&tris, p010, p011, p111, p110) // +Y
	addQuad(&tris, p000, p100, p101, p001) // -Y

	edges := ExtractCADHardEdges(tris, DefaultCADCreaseAngleDeg)
	if len(edges) != 12 {
		t.Fatalf("expected 12 cube hard edges, got %d", len(edges))
	}
	for _, e := range edges {
		if e.IsBoundary {
			t.Fatalf("closed cube should have zero boundary edges, got %+v", e)
		}
		if !e.IsCrease {
			t.Fatalf("expected crease edge on cube, got %+v", e)
		}
	}
}

func TestExtractCADHardEdges_SmoothCylinderSuppressesLongitudinalLines(t *testing.T) {
	// Open 64-segment smooth cylinder (5.625 deg per facet < 28 deg threshold).
	// Must emit ONLY the 2x64 = 128 open rim boundary edges and ZERO interior barrel edges.
	const segs = 64
	tris := make([]CADTriangle, 0, segs*2)
	for i := range segs {
		th0 := 2.0 * math.Pi * float64(i) / float64(segs)
		th1 := 2.0 * math.Pi * float64((i+1)%segs) / float64(segs)
		y0, z0 := float32(math.Cos(th0)), float32(math.Sin(th0))
		y1, z1 := float32(math.Cos(th1)), float32(math.Sin(th1))
		a := [3]float32{0, y0, z0}
		b := [3]float32{2, y0, z0}
		c := [3]float32{2, y1, z1}
		d := [3]float32{0, y1, z1}
		tris = append(tris,
			CADTriangle{V0: a, V1: b, V2: c},
			CADTriangle{V0: a, V1: c, V2: d},
		)
	}
	edges := ExtractCADHardEdges(tris, DefaultCADCreaseAngleDeg)
	if len(edges) != segs*2 {
		t.Fatalf("expected %d open cylinder rim edges (zero smooth barrel lines), got %d", segs*2, len(edges))
	}
	for _, e := range edges {
		if !e.IsBoundary {
			t.Fatalf("expected only open rim boundary edges on smooth cylinder, got %+v", e)
		}
	}
}

func TestExtractCADHardEdges_WeldsSplitNormalVerticesWithinTolerance(t *testing.T) {
	// Two coplanar triangles whose shared edge vertices differ by 2e-5 m (< 1e-4 m weld grid).
	// Welding must join them so the shared diagonal is suppressed.
	tris := []CADTriangle{
		{V0: [3]float32{0, 0, 0}, V1: [3]float32{1, 0, 0}, V2: [3]float32{1, 1, 0}},
		{V0: [3]float32{0.00002, 0, 0}, V1: [3]float32{1.00002, 1, 0}, V2: [3]float32{0, 1, 0}},
	}
	edges := ExtractCADHardEdges(tris, DefaultCADCreaseAngleDeg)
	if len(edges) != 4 {
		t.Fatalf("expected 4 outer edges after 1e-4 m vertex welding, got %d", len(edges))
	}
}

func TestExtractMeshCADHardEdges_MatchesTriangleExtraction(t *testing.T) {
	mb := &scene.MeshBuffer{
		Positions: []float32{
			0, 0, 0,
			1, 0, 0,
			1, 1, 0,
			0, 1, 0,
			1, 1, 1,
			0, 1, 1,
		},
		Indices: []uint32{
			0, 1, 2,
			0, 2, 3,
			3, 2, 4,
			3, 4, 5,
		},
		ComponentID: []uint32{1, 1, 1, 1},
	}
	edges := ExtractMeshCADHardEdges(mb, DefaultCADCreaseAngleDeg)
	// Two perpendicular quads meeting at 90 deg along edge (0,1,0)-(1,1,0):
	// 6 outer boundary edges + 1 90-deg crease edge = 7 edges total.
	if len(edges) != 7 {
		t.Fatalf("expected 7 hard/boundary edges on L-bracket, got %d", len(edges))
	}
	creases := 0
	boundaries := 0
	for _, e := range edges {
		if e.IsBoundary {
			boundaries++
		}
		if e.IsCrease {
			creases++
		}
	}
	if boundaries != 6 || creases != 1 {
		t.Fatalf("expected 6 boundary + 1 crease edge, got %d boundary + %d crease", boundaries, creases)
	}
}

func buildDaphne02SceneForTest(t *testing.T) *scene.Scene {
	t.Helper()
	bundlePath := filepath.Join("..", "..", "..", "examples", "daphne-02", "daphne_02.aperture")
	bundle, err := storage.LoadProjectBundleFile(bundlePath)
	if err != nil {
		t.Fatalf("LoadProjectBundleFile(%q): %v", bundlePath, err)
	}
	m := bundle.Aircraft
	mesh := scene.BuildAircraftPreviewMesh(m)
	compNames := scene.BuildComponentNames(m)

	liv := bundle.Livery
	if liv == nil {
		def := livery.DefaultForAircraft(m)
		liv = &def
	}

	var hwParts []scene.MovingPartMesh
	hwLayout := bundle.Hardware
	if hwLayout == nil {
		hwLayout = hardware.DefaultLayoutForModel(m)
	}
	if hwLayout != nil {
		hwParts = scene.BuildHardwareParts(hwLayout, nil)
	}

	return &scene.Scene{
		Primary:       mesh,
		CompNames:     compNames,
		Livery:        liv,
		HardwareParts: hwParts,
	}
}

func saveTestPNG(t *testing.T, path string, img *image.RGBA) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
}

func TestVulkanDaphne02ShadedEdgesAndNormalMap(t *testing.T) {
	if !Available() {
		t.Skip("hardware Vulkan unavailable")
	}
	r, err := New()
	if err != nil {
		t.Fatalf("gpuvk.New: %v", err)
	}
	defer func() { _ = r.Close() }()

	sc := buildDaphne02SceneForTest(t)
	const w, h = 1600, 1000
	aspect := float64(w) / float64(h)

	// 1. 3/4 heroic view for SHADED vs EDGES vs WIRE comparison
	cam34 := camera.DefaultIso()
	cam34.YawRad = -0.68
	cam34.PitchRad = 0.34
	cam34.FitBBoxAspect(sc.Primary.BBox, aspect)
	cam34.Distance *= 0.68

	opts34 := swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    cam34,
		Shading:   swrast.ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
	}

	r.SetViewportShadingMode(ShadingPBR)
	imgShaded34, err := r.Render(nil, sc, opts34, 1)
	if err != nil {
		t.Fatalf("Render(ShadingPBR): %v", err)
	}

	r.SetViewportShadingMode(ShadingPBRWithEdges)
	imgEdges34, err := r.Render(nil, sc, opts34, 1)
	if err != nil {
		t.Fatalf("Render(ShadingPBRWithEdges): %v", err)
	}

	// Verify EDGES mode visibly darkens topological edges & silhouettes compared to SHADED.
	diffPixels := 0
	for i := 0; i < len(imgShaded34.Pix); i += 4 {
		dr := int(imgShaded34.Pix[i]) - int(imgEdges34.Pix[i])
		dg := int(imgShaded34.Pix[i+1]) - int(imgEdges34.Pix[i+1])
		db := int(imgShaded34.Pix[i+2]) - int(imgEdges34.Pix[i+2])
		if dr+dg+db > 45 {
			diffPixels++
		}
	}
	if diffPixels < 1500 {
		t.Fatalf("expected ShadingPBRWithEdges to render crisp dark CAD edges & silhouettes (>1500 darkened pixels), got %d", diffPixels)
	}

	r.SetViewportShadingMode(ShadingWireframe)
	imgWire34, err := r.Render(nil, sc, opts34, 1)
	if err != nil {
		t.Fatalf("Render(ShadingWireframe): %v", err)
	}

	// 2. Close-up SHADED shot on Daphne-02 forward/mid fuselage & wing root to inspect
	// staggered dual-bevel normal-mapped panel seams, countersunk rivets, and gold emblems.
	bb := sc.Primary.BBox
	camClose := camera.DefaultIso()
	camClose.Target = math3d.Vec3{
		X: bb.Min.X + 0.48*(bb.Max.X-bb.Min.X),
		Y: 0.45,
		Z: bb.Min.Z + 0.56*(bb.Max.Z-bb.Min.Z),
	}
	camClose.YawRad = -0.82
	camClose.PitchRad = 0.42
	camClose.Distance = 5.4
	optsClose := swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    camClose,
		Shading:   swrast.ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
	}
	r.SetViewportShadingMode(ShadingPBR)
	imgClose, err := r.Render(nil, sc, optsClose, 1)
	if err != nil {
		t.Fatalf("Render(ShadingPBR close-up): %v", err)
	}

	if os.Getenv("APERTURE_WRITE_VK_VERIFY") == "1" {
		saveTestPNG(t, "/tmp/verify_vk_shaded_normalmap.png", imgClose)
		saveTestPNG(t, "/tmp/verify_vk_shaded_with_edges.png", imgEdges34)
		saveTestPNG(t, "/tmp/verify_vk_wireframe_hlr.png", imgWire34)
	}
}

func loadDaphne02BundleForBench(tb testing.TB) *storage.ProjectBundle {
	tb.Helper()
	bundlePath := filepath.Join("..", "..", "..", "examples", "daphne-02", "daphne_02.aperture")
	bundle, err := storage.LoadProjectBundleFile(bundlePath)
	if err != nil {
		tb.Fatalf("LoadProjectBundleFile(%q): %v", bundlePath, err)
	}
	return bundle
}

func BenchmarkBuildAircraftPreviewMesh_Daphne02(b *testing.B) {
	bundle := loadDaphne02BundleForBench(b)
	m := bundle.Aircraft
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		mesh := scene.BuildAircraftPreviewMesh(m)
		if mesh.TriangleCount() == 0 {
			b.Fatal("empty mesh")
		}
	}
}

func BenchmarkBuildHardwarePartsWarm_Daphne02(b *testing.B) {
	bundle := loadDaphne02BundleForBench(b)
	hwLayout := bundle.Hardware
	if hwLayout == nil {
		hwLayout = hardware.DefaultLayoutForModel(bundle.Aircraft)
	}
	// Warm up embedded asset cache once before timing.
	_ = scene.BuildHardwareParts(hwLayout, nil)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		parts := scene.BuildHardwareParts(hwLayout, nil)
		if len(parts) == 0 {
			b.Fatal("empty hardware parts")
		}
	}
}

func BenchmarkExtractMeshCADHardEdges_Daphne02(b *testing.B) {
	bundle := loadDaphne02BundleForBench(b)
	mesh := scene.BuildAircraftPreviewMesh(bundle.Aircraft)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		edges := ExtractMeshCADHardEdges(mesh, DefaultCADCreaseAngleDeg)
		if len(edges) == 0 {
			b.Fatal("no hard edges")
		}
	}
}

func TestDaphne02PerfAndEdgeCount(t *testing.T) {
	bundle := loadDaphne02BundleForBench(t)
	m := bundle.Aircraft
	hwLayout := bundle.Hardware
	if hwLayout == nil {
		hwLayout = hardware.DefaultLayoutForModel(m)
	}

	t0 := time.Now()
	mesh := scene.BuildAircraftPreviewMesh(m)
	meshDur := time.Since(t0)

	t1 := time.Now()
	hwCold := scene.BuildHardwareParts(hwLayout, nil)
	hwColdDur := time.Since(t1)

	t2 := time.Now()
	hwWarm := scene.BuildHardwareParts(hwLayout, nil)
	hwWarmDur := time.Since(t2)

	t3 := time.Now()
	edges := ExtractMeshCADHardEdges(mesh, DefaultCADCreaseAngleDeg)
	edgeDur := time.Since(t3)

	hwTris := 0
	for _, p := range hwWarm {
		if p.Mesh != nil {
			hwTris += p.Mesh.TriangleCount()
		}
	}
	if len(hwCold) != len(hwWarm) || hwTris == 0 {
		t.Fatalf("unexpected hardware parts cold=%d warm=%d tris=%d", len(hwCold), len(hwWarm), hwTris)
	}
	if len(edges) != 7372 {
		t.Fatalf("expected 7372 Daphne-02 CAD hard edges, got %d", len(edges))
	}
	t.Logf(
		"Daphne-02: BuildAircraftPreviewMesh(%d tris)=%v | BuildHardwareParts COLD(%d tris)=%v | WARM=%v | ExtractMeshCADHardEdges(%d edges)=%v",
		mesh.TriangleCount(),
		meshDur,
		hwTris,
		hwColdDur,
		hwWarmDur,
		len(edges),
		edgeDur,
	)
}
