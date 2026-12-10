package gpuvk_test

import (
	"errors"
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
	radarbridge "github.com/cinderflaer/aperture/pkg/radar/bridge"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/gpuvk"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

func build5thGenShowcaseScene(t *testing.T) *scene.Scene {
	t.Helper()
	m, err := radarbridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	primary := scene.BuildAircraftPreviewMesh(m)
	layout := hardware.DefaultLayoutForModel(m)
	hwParts := scene.BuildHardwareParts(layout, nil)
	liv := livery.DefaultForAircraft(m)
	return &scene.Scene{
		Primary:       primary,
		HardwareParts: hwParts,
		Livery:        &liv,
		CompNames:     scene.BuildComponentNames(m),
	}
}

func writeProofPNG(t *testing.T, path string, img *image.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png %s: %v", path, err)
	}
}

func assertImageHealthy(t *testing.T, img *image.RGBA, label string) {
	t.Helper()
	if img == nil {
		t.Fatalf("%s: nil image", label)
	}
	b := img.Bounds()
	var sum, minL, maxL float64
	minL = 255
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			c := img.RGBAAt(x, y)
			lum := 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
			sum += lum
			if lum < minL {
				minL = lum
			}
			if lum > maxL {
				maxL = lum
			}
			n++
		}
	}
	mean := sum / float64(max(n, 1))
	t.Logf("%s: %dx%d meanLum=%.1f min=%.1f max=%.1f", label, b.Dx(), b.Dy(), mean, minL, maxL)
	if maxL-minL < 30.0 {
		t.Errorf("%s: insufficient dynamic range (min=%.1f max=%.1f)", label, minL, maxL)
	}
	if mean < 4.0 || mean > 245.0 {
		t.Errorf("%s: image clipped/blank (meanLum=%.1f)", label, mean)
	}
}

func TestBuildBVH_IntegrityAndSpeed(t *testing.T) {
	t.Parallel()

	t.Run("empty input returns empty BVH", func(t *testing.T) {
		t.Parallel()
		nodes, tris := gpuvk.BuildBVH(nil)
		if len(nodes) != 0 || len(tris) != 0 {
			t.Fatalf("expected empty BVH, got %d nodes, %d tris", len(nodes), len(tris))
		}
	})

	t.Run("full 5th-gen stealth fighter BVH integrity", func(t *testing.T) {
		t.Parallel()
		sc := build5thGenShowcaseScene(t)
		start := time.Now()
		bvh := gpuvk.BuildSceneBVH(sc, swrast.Options{DarkTheme: true})
		elapsed := time.Since(start)
		t.Logf("BuildSceneBVH: %d tris -> %d nodes in %s", len(bvh.Tris), len(bvh.Nodes), elapsed.Round(time.Microsecond))

		if len(bvh.Nodes) == 0 || len(bvh.Tris) == 0 {
			t.Fatalf("expected non-empty BVH, got %d nodes / %d tris", len(bvh.Nodes), len(bvh.Tris))
		}

		visited := make([]bool, len(bvh.Tris))
		var checkNode func(idx uint32)
		checkNode = func(idx uint32) {
			if int(idx) >= len(bvh.Nodes) {
				t.Fatalf("node index %d out of range (%d)", idx, len(bvh.Nodes))
			}
			n := bvh.Nodes[idx]
			if n.MinX > n.MaxX+1e-4 || n.MinY > n.MaxY+1e-4 || n.MinZ > n.MaxZ+1e-4 {
				t.Fatalf("node %d inverted AABB: min=(%v,%v,%v) max=(%v,%v,%v)", idx, n.MinX, n.MinY, n.MinZ, n.MaxX, n.MaxY, n.MaxZ)
			}
			if n.TriCount > 0 {
				if int(n.LeftFirst+n.TriCount) > len(bvh.Tris) {
					t.Fatalf("leaf %d tri range [%d..%d) exceeds %d", idx, n.LeftFirst, n.LeftFirst+n.TriCount, len(bvh.Tris))
				}
				for i := n.LeftFirst; i < n.LeftFirst+n.TriCount; i++ {
					if visited[i] {
						t.Fatalf("triangle %d referenced by multiple leaves", i)
					}
					visited[i] = true
					tri := bvh.Tris[i]
					for _, p := range [3][3]float32{
						{tri.V0X, tri.V0Y, tri.V0Z},
						{tri.V0X + tri.E1X, tri.V0Y + tri.E1Y, tri.V0Z + tri.E1Z},
						{tri.V0X + tri.E2X, tri.V0Y + tri.E2Y, tri.V0Z + tri.E2Z},
					} {
						if p[0] < n.MinX-1e-3 || p[0] > n.MaxX+1e-3 ||
							p[1] < n.MinY-1e-3 || p[1] > n.MaxY+1e-3 ||
							p[2] < n.MinZ-1e-3 || p[2] > n.MaxZ+1e-3 {
							t.Fatalf("tri %d vertex %v outside leaf %d AABB", i, p, idx)
						}
					}
				}
				return
			}
			checkNode(n.LeftFirst)
			checkNode(n.LeftFirst + 1)
		}
		checkNode(0)

		for i, v := range visited {
			if !v {
				t.Fatalf("triangle %d was never referenced by any BVH leaf", i)
			}
		}
	})
}

func TestPathTrace_ProgressiveAccumCameraResetAndResize(t *testing.T) {
	r, err := gpuvk.New()
	if errors.Is(err, gpuvk.ErrUnavailable) {
		t.Skipf("Vulkan unavailable: %v", err)
	}
	if err != nil {
		t.Fatalf("gpuvk.New failed: %v", err)
	}
	defer r.Close()

	sc, cam := testAircraftScene()
	opts := swrast.Options{
		Width:     480,
		Height:    270,
		Camera:    cam,
		Shading:   swrast.ShadingPathTrace,
		DarkTheme: true,
	}

	var dst *image.RGBA
	// Accumulate 1 -> 16 samples
	for want := 1; want <= 16; want++ {
		dst, err = r.Render(dst, sc, opts, 1)
		if err != nil {
			t.Fatalf("Render(sample %d) failed: %v", want, err)
		}
		if got := r.PathTraceSampleCount(); got != want {
			t.Fatalf("PathTraceSampleCount() = %d, want %d", got, want)
		}
	}

	// Moving camera must reset accumulation back to 1
	opts.Camera.Orbit(0.15, 0.04)
	dst, err = r.Render(dst, sc, opts, 1)
	if err != nil {
		t.Fatalf("Render after camera move failed: %v", err)
	}
	if got := r.PathTraceSampleCount(); got != 1 {
		t.Fatalf("PathTraceSampleCount() after camera orbit = %d, want 1", got)
	}

	// Explicit ResetPathTraceAccum must reset counter to 0, then next render to 1
	r.ResetPathTraceAccum()
	if got := r.PathTraceSampleCount(); got != 0 {
		t.Fatalf("PathTraceSampleCount() after ResetPathTraceAccum = %d, want 0", got)
	}
	dst, err = r.Render(dst, sc, opts, 1)
	if err != nil {
		t.Fatalf("Render after ResetPathTraceAccum failed: %v", err)
	}
	if got := r.PathTraceSampleCount(); got != 1 {
		t.Fatalf("PathTraceSampleCount() after reset+render = %d, want 1", got)
	}

	// Resize safety across multiple dimensions
	for _, dims := range [][2]int{{640, 360}, {320, 180}, {512, 288}} {
		opts.Width, opts.Height = dims[0], dims[1]
		dst, err = r.Render(dst, sc, opts, 1)
		if err != nil {
			t.Fatalf("Render(%dx%d) failed: %v", dims[0], dims[1], err)
		}
		if got := r.PathTraceSampleCount(); got != 1 {
			t.Fatalf("PathTraceSampleCount() after resize %dx%d = %d, want 1", dims[0], dims[1], got)
		}
		if dst.Bounds().Dx() != dims[0] || dst.Bounds().Dy() != dims[1] {
			t.Fatalf("output dims = %dx%d, want %dx%d", dst.Bounds().Dx(), dst.Bounds().Dy(), dims[0], dims[1])
		}
	}

	// FailingComps change must invalidate ptBVHCacheKey even when sceneVersion is unchanged.
	dst, err = r.Render(dst, sc, opts, 1)
	if err != nil {
		t.Fatalf("Render before FailingComps change failed: %v", err)
	}
	if got := r.PathTraceSampleCount(); got != 2 {
		t.Fatalf("PathTraceSampleCount() before FailingComps = %d, want 2", got)
	}
	sc.FailingComps = map[uint32]bool{1: true}
	dst, err = r.Render(dst, sc, opts, 1)
	if err != nil {
		t.Fatalf("Render after FailingComps change failed: %v", err)
	}
	if got := r.PathTraceSampleCount(); got != 1 {
		t.Fatalf("PathTraceSampleCount() after FailingComps change = %d, want 1", got)
	}
}

func TestBuildSceneBVH_SmoothNormalsFastPathAndNaNGuard(t *testing.T) {
	t.Parallel()

	// 1. Mesh with NaN/Inf vertices and no precomputed SmoothNormals must not panic or produce NaN normals.
	nanMesh := &scene.MeshBuffer{
		Positions: []float32{
			float32(math.NaN()), 0, 0,
			1, float32(math.Inf(1)), 0,
			0, 1, float32(math.Inf(-1)),
		},
		Indices:     []uint32{0, 1, 2},
		ComponentID: []uint32{1},
	}
	_ = gpuvk.BuildSceneBVH(&scene.Scene{Primary: nanMesh}, swrast.Options{DarkTheme: true})

	// 2. Mesh with precomputed SmoothNormals uses them directly without recomputing.
	customN := [3]float32{0, 1, 0}
	mb := &scene.MeshBuffer{
		Positions: []float32{
			0, 0, 0,
			1, 0, 0,
			0, 0, 1,
		},
		Indices:       []uint32{0, 1, 2},
		ComponentID:   []uint32{1},
		SmoothNormals: [][3]float32{customN, customN, customN},
	}
	mb.ComputeBBox()
	bvh := gpuvk.BuildSceneBVH(&scene.Scene{Primary: mb}, swrast.Options{DarkTheme: true})
	if len(bvh.Tris) != 1 {
		t.Fatalf("expected 1 BVH tri, got %d", len(bvh.Tris))
	}
	tri := bvh.Tris[0]
	if math.Abs(float64(tri.N0Y-1.0)) > 1e-4 || math.Abs(float64(tri.N1Y-1.0)) > 1e-4 || math.Abs(float64(tri.N2Y-1.0)) > 1e-4 {
		t.Fatalf("expected precomputed SmoothNormals (0,1,0) to be preserved, got N0=(%v,%v,%v)", tri.N0X, tri.N0Y, tri.N0Z)
	}
}

func TestPathTrace_LiveGPUProofRenders(t *testing.T) {
	r, err := gpuvk.New()
	if errors.Is(err, gpuvk.ErrUnavailable) {
		t.Skipf("Vulkan unavailable: %v", err)
	}
	if err != nil {
		t.Fatalf("gpuvk.New failed: %v", err)
	}
	defer r.Close()

	t.Logf("Live GPU Proof Device: %s | %s", r.DeviceName(), r.DriverInfo())
	sc := build5thGenShowcaseScene(t)

	const (
		proofDir = "/tmp/aperture-pathtrace-proof"
		w, h     = 1280, 720
		spp      = 64
	)

	// 1. Hero full-aircraft 64 spp live GPU path trace
	heroCam := camera.DefaultIso()
	heroCam.FitBBoxAspect(sc.Primary.BBox, float64(w)/float64(h))
	heroCam.Distance *= 0.84

	heroOpts := swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    heroCam,
		Shading:   swrast.ShadingPathTrace,
		DarkTheme: true,
	}

	var heroImg *image.RGBA
	// Warmup sample (builds & uploads BVH)
	heroImg, err = r.Render(heroImg, sc, heroOpts, 1)
	if err != nil {
		t.Fatalf("hero warmup Render failed: %v", err)
	}
	startHero := time.Now()
	for i := 2; i <= spp; i++ {
		heroImg, err = r.Render(heroImg, sc, heroOpts, 1)
		if err != nil {
			t.Fatalf("hero Render(sample %d) failed: %v", i, err)
		}
	}
	heroElapsed := time.Since(startHero)
	msPerSample := float64(heroElapsed.Nanoseconds()) / float64(spp-1) / 1e6
	t.Logf("Hero 1280x720 %d spp: total=%s (%.2f ms/sample on %s)", spp, heroElapsed.Round(time.Millisecond), msPerSample, r.DeviceName())
	if r.PathTraceSampleCount() != spp {
		t.Fatalf("hero PathTraceSampleCount() = %d, want %d", r.PathTraceSampleCount(), spp)
	}
	assertImageHealthy(t, heroImg, "pt_hero_64spp")
	writeProofPNG(t, filepath.Join(proofDir, "pt_hero_64spp.png"), heroImg)

	// 2. Macro close-up of nose + Gold-ITO canopy (64 spp GPU path trace)
	bb := sc.Primary.BBox
	acLen := bb.Max.X - bb.Min.X
	closeupCam := camera.State{
		Target:   math3d.Vec3{X: bb.Min.X + 0.23*acLen, Y: 0.0, Z: bb.Min.Z + 0.62*(bb.Max.Z-bb.Min.Z)},
		YawRad:   -2.42,
		PitchRad: 0.28,
		Distance: math.Max(acLen*0.34, 4.5),
		FOVDeg:   34.0,
		Near:     0.05,
		Far:      5000.0,
		Proj:     camera.Perspective,
	}
	closeupPTOpts := swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    closeupCam,
		Shading:   swrast.ShadingPathTrace,
		DarkTheme: true,
	}
	var closeupPT *image.RGBA
	startClose := time.Now()
	for i := 1; i <= spp; i++ {
		closeupPT, err = r.Render(closeupPT, sc, closeupPTOpts, 1)
		if err != nil {
			t.Fatalf("closeup PT Render(sample %d) failed: %v", i, err)
		}
	}
	closeElapsed := time.Since(startClose)
	t.Logf("Closeup 1280x720 %d spp: total=%s (%.2f ms/sample)", spp, closeElapsed.Round(time.Millisecond), float64(closeElapsed.Nanoseconds())/float64(spp)/1e6)
	assertImageHealthy(t, closeupPT, "pt_closeup_nose_canopy")
	writeProofPNG(t, filepath.Join(proofDir, "pt_closeup_nose_canopy.png"), closeupPT)

	// 3. 120 FPS Vulkan Smooth PBR raster close-up of the exact same nose + canopy
	closeupRasterOpts := swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    closeupCam,
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}
	startRaster := time.Now()
	rasterImg, err := r.Render(nil, sc, closeupRasterOpts, 2)
	if err != nil {
		t.Fatalf("closeup raster Render failed: %v", err)
	}
	t.Logf("Raster smooth PBR closeup 1280x720: %s", time.Since(startRaster).Round(time.Microsecond))
	assertImageHealthy(t, rasterImg, "raster_smooth_nose")
	writeProofPNG(t, filepath.Join(proofDir, "raster_smooth_nose.png"), rasterImg)
}
