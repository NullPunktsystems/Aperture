package cycles_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

func TestAvailable(t *testing.T) {
	t.Parallel()
	bin, ver, ok := cycles.Available()
	if !ok {
		t.Log("blender not installed in PATH; Available() returned ok=false")
		return
	}
	if bin == "" {
		t.Error("Available() returned ok=true with empty binPath")
	}
	if !strings.Contains(strings.ToLower(ver), "blender") {
		t.Errorf("Available() version = %q, want string containing 'blender'", ver)
	}
}

func TestValidateOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		in          cycles.Options
		wantErr     bool
		wantWidth   int
		wantHeight  int
		wantSamples int
		wantPreset  cycles.Preset
		wantDevice  string
	}{
		{
			name:        "zero values get defaults",
			in:          cycles.Options{},
			wantWidth:   1280,
			wantHeight:  720,
			wantSamples: 64,
			wantPreset:  cycles.PresetStudioDark,
			wantDevice:  "auto",
		},
		{
			name: "small dims and samples clamped up to minimums",
			in: cycles.Options{
				Width:   120,
				Height:  80,
				Samples: 4,
				Preset:  cycles.PresetHangarDaylight,
				Device:  "CPU",
			},
			wantWidth:   320,
			wantHeight:  320,
			wantSamples: 16,
			wantPreset:  cycles.PresetHangarDaylight,
			wantDevice:  "cpu",
		},
		{
			name: "samples above max clamped to 512",
			in: cycles.Options{
				Width:   1920,
				Height:  1080,
				Samples: 999,
				Preset:  cycles.PresetTarmacSunset,
				Device:  "hip",
			},
			wantWidth:   1920,
			wantHeight:  1080,
			wantSamples: 512,
			wantPreset:  cycles.PresetTarmacSunset,
			wantDevice:  "hip",
		},
		{
			name:    "rejects negative width",
			in:      cycles.Options{Width: -10},
			wantErr: true,
		},
		{
			name:    "rejects oversized width",
			in:      cycles.Options{Width: 4096, Height: 720},
			wantErr: true,
		},
		{
			name:    "rejects oversized height",
			in:      cycles.Options{Width: 1280, Height: 4096},
			wantErr: true,
		},
		{
			name:    "rejects negative samples",
			in:      cycles.Options{Samples: -1},
			wantErr: true,
		},
		{
			name:    "rejects unknown preset",
			in:      cycles.Options{Preset: cycles.Preset("neon_cyberpunk")},
			wantErr: true,
		},
		{
			name:    "rejects unknown device",
			in:      cycles.Options{Device: "cuda"},
			wantErr: true,
		},
		{
			name:    "rejects path traversal in out path",
			in:      cycles.Options{OutPath: "/tmp/../etc/evil.png"},
			wantErr: true,
		},
		{
			name:    "rejects relative parent traversal in out path",
			in:      cycles.Options{OutPath: "../../escape.png"},
			wantErr: true,
		},
		{
			name:    "rejects non-png extension",
			in:      cycles.Options{OutPath: "/tmp/render.jpg"},
			wantErr: true,
		},
		{
			name:    "rejects newline in out path",
			in:      cycles.Options{OutPath: "/tmp/render\n.png"},
			wantErr: true,
		},
		{
			name:        "accepts safe png path",
			in:          cycles.Options{OutPath: "/tmp/aperture-cycles-test/out.png", Preset: cycles.PresetXRayCutaway},
			wantWidth:   1280,
			wantHeight:  720,
			wantSamples: 64,
			wantPreset:  cycles.PresetXRayCutaway,
			wantDevice:  "auto",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := cycles.ValidateOptions(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ValidateOptions(%+v) succeeded, want error", tt.in)
				}
				if !errors.Is(err, cycles.ErrInvalidOptions) {
					t.Errorf("error %v does not wrap ErrInvalidOptions", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateOptions(%+v) unexpected error: %v", tt.in, err)
			}
			if got.Width != tt.wantWidth || got.Height != tt.wantHeight {
				t.Errorf("dims = %dx%d, want %dx%d", got.Width, got.Height, tt.wantWidth, tt.wantHeight)
			}
			if got.Samples != tt.wantSamples {
				t.Errorf("samples = %d, want %d", got.Samples, tt.wantSamples)
			}
			if got.Preset != tt.wantPreset {
				t.Errorf("preset = %q, want %q", got.Preset, tt.wantPreset)
			}
			if got.Device != tt.wantDevice {
				t.Errorf("device = %q, want %q", got.Device, tt.wantDevice)
			}
		})
	}
}

func makeTestCube(cx, cy, cz, size float32, compID uint32) *scene.MeshBuffer {
	h := size * 0.5
	verts := [8][3]float32{
		{cx - h, cy - h, cz - h},
		{cx + h, cy - h, cz - h},
		{cx + h, cy + h, cz - h},
		{cx - h, cy + h, cz - h},
		{cx - h, cy - h, cz + h},
		{cx + h, cy - h, cz + h},
		{cx + h, cy + h, cz + h},
		{cx - h, cy + h, cz + h},
	}
	tris := [12][3]int{
		{4, 5, 6}, {4, 6, 7},
		{0, 2, 1}, {0, 3, 2},
		{1, 2, 6}, {1, 6, 5},
		{3, 0, 4}, {3, 4, 7},
		{2, 3, 7}, {2, 7, 6},
		{0, 1, 5}, {0, 5, 4},
	}
	mb := &scene.MeshBuffer{}
	for i, tri := range tris {
		base := uint32(len(mb.Positions) / 3)
		for _, vi := range tri {
			v := verts[vi]
			mb.Positions = append(mb.Positions, v[0], v[1], v[2])
			mb.Normals = append(mb.Normals, 0, 0, 1)
		}
		mb.Indices = append(mb.Indices, base, base+1, base+2)
		mb.ComponentID = append(mb.ComponentID, compID)
		mb.PanelID = append(mb.PanelID, uint32(i+1))
	}
	mb.ComputeBBox()
	return mb
}

func TestExportSceneOBJ(t *testing.T) {
	t.Parallel()

	t.Run("nil and empty scenes rejected", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		if _, _, err := cycles.ExportSceneOBJ(&buf, nil, false); !errors.Is(err, cycles.ErrEmptyScene) {
			t.Errorf("nil scene err = %v, want ErrEmptyScene", err)
		}
		if _, _, err := cycles.ExportSceneOBJ(&buf, &scene.Scene{}, false); !errors.Is(err, cycles.ErrEmptyScene) {
			t.Errorf("empty scene err = %v, want ErrEmptyScene", err)
		}
	})

	t.Run("skips non-finite vertices and exports multi-material groups", func(t *testing.T) {
		t.Parallel()
		primary := makeTestCube(5, 0, 0, 2, 1)
		// Inject a NaN triangle that must be dropped cleanly.
		nanBase := uint32(len(primary.Positions) / 3)
		primary.Positions = append(primary.Positions, float32(math.NaN()), 0, 0, 1, 0, 0, 0, 1, 0)
		primary.Normals = append(primary.Normals, 0, 0, 1, 0, 0, 1, 0, 0, 1)
		primary.Indices = append(primary.Indices, nanBase, nanBase+1, nanBase+2)
		primary.ComponentID = append(primary.ComponentID, 1)
		primary.PanelID = append(primary.PanelID, 99)

		sc := &scene.Scene{
			Primary: primary,
			CompNames: map[uint32]string{
				1: "main_wing",
			},
			MovingParts: []scene.MovingPartMesh{
				{Mesh: makeTestCube(2, 0, 0.8, 0.6, 2), Role: "canopy"},
				{Mesh: makeTestCube(10, 0, 0, 0.5, 3), Role: "tvc_nozzle"},
			},
			HardwareParts: []scene.MovingPartMesh{
				{Mesh: makeTestCube(6, 0, 0, 0.8, 100), Role: "hw_fuel"},
				{Mesh: makeTestCube(8, 0, 0, 0.6, 101), Role: "hw_engine_fan"},
				{Mesh: makeTestCube(7, 0, 0, 0.4, 102), Role: "hw_engine_gearbox"},
				{Mesh: makeTestCube(3, 0, 0, 0.5, 103), Role: "hw_cockpit"},
				{Mesh: makeTestCube(1.5, 0, 0, 0.4, 104), Role: "hw_avionics"},
				{Mesh: makeTestCube(4, 0, 0, 0.3, 105), Role: "hw_clash"},
			},
		}

		var buf bytes.Buffer
		triCount, mats, err := cycles.ExportSceneOBJ(&buf, sc, false)
		if err != nil {
			t.Fatalf("ExportSceneOBJ failed: %v", err)
		}
		// 9 cubes * 12 tris = 108 finite triangles (NaN tri skipped).
		if triCount != 108 {
			t.Errorf("triCount = %d, want 108", triCount)
		}
		objText := buf.String()
		if strings.Contains(objText, "NaN") || strings.Contains(objText, "Inf") {
			t.Error("OBJ output contains non-finite values")
		}
		for _, wantMat := range []string{
			cycles.MatBrushedAl,
			cycles.MatGoldITOGlass,
			cycles.MatInconelHot,
			cycles.MatFuelAmber,
			cycles.MatEngineFan,
			cycles.MatGearboxCast,
			cycles.MatCockpitInterior,
			cycles.MatAvionicAnodized,
			cycles.MatClashCrimson,
		} {
			if !slices.Contains(mats, wantMat) {
				t.Errorf("expected material %q in %v", wantMat, mats)
			}
			if !strings.Contains(objText, "usemtl "+wantMat) {
				t.Errorf("OBJ missing usemtl %s", wantMat)
			}
		}

		// X-Ray mode should convert primary airframe skin to mat_glass_xray.
		var xrayBuf bytes.Buffer
		_, xrayMats, err := cycles.ExportSceneOBJ(&xrayBuf, sc, true)
		if err != nil {
			t.Fatalf("ExportSceneOBJ(xray) failed: %v", err)
		}
		if !slices.Contains(xrayMats, cycles.MatGlassXRay) {
			t.Errorf("expected %q in xray materials %v", cycles.MatGlassXRay, xrayMats)
		}
	})
}

func TestResolveCamera(t *testing.T) {
	t.Parallel()

	bbox := math3d.BBox3{
		Min: math3d.Vec3{X: 0, Y: -6, Z: -1},
		Max: math3d.Vec3{X: 16, Y: 6, Z: 3},
	}

	t.Run("zero camera auto-fits bbox", func(t *testing.T) {
		t.Parallel()
		cp := cycles.ResolveCamera(camera.State{}, bbox, 1280, 720)
		if cp.IsOrtho {
			t.Error("auto-fit camera should be perspective")
		}
		if cp.FOVDeg <= 1.0 {
			t.Errorf("FOVDeg = %v, want > 1", cp.FOVDeg)
		}
		if cp.Eye.Sub(cp.Target).Norm() < 5.0 {
			t.Errorf("auto-fit camera distance too small: %v", cp.Eye.Sub(cp.Target).Norm())
		}
		// Orthonormal basis check: right x up == -fwd
		cross := cp.Right.Cross(cp.Up)
		negFwd := cp.Forward.Scale(-1)
		if cross.Sub(negFwd).Norm() > 1e-6 {
			t.Errorf("camera basis not right-handed: right x up = %+v, -fwd = %+v", cross, negFwd)
		}
	})

	t.Run("explicit orthographic camera preserved", func(t *testing.T) {
		t.Parallel()
		cam := camera.DefaultIso()
		cam.Snap(camera.PresetTop)
		cam.OrthoHalfH = 12.0
		cp := cycles.ResolveCamera(cam, bbox, 1280, 720)
		if !cp.IsOrtho {
			t.Error("expected orthographic camera")
		}
		if math.Abs(cp.OrthoHalfH-12.0) > 1e-9 {
			t.Errorf("OrthoHalfH = %v, want 12.0", cp.OrthoHalfH)
		}
	})
}

func checkImageNotBlank(t *testing.T, img *image.RGBA, label string) {
	t.Helper()
	if img == nil {
		t.Fatalf("%s: nil image", label)
	}
	b := img.Bounds()
	if b.Dx() != 1280 || b.Dy() != 720 {
		t.Fatalf("%s: bounds = %dx%d, want 1280x720", label, b.Dx(), b.Dy())
	}
	var sum, sumSq float64
	var minLum, maxLum float64 = 255, 0
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			c := img.RGBAAt(x, y)
			lum := 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
			sum += lum
			sumSq += lum * lum
			if lum < minLum {
				minLum = lum
			}
			if lum > maxLum {
				maxLum = lum
			}
			n++
		}
	}
	mean := sum / float64(n)
	variance := (sumSq / float64(n)) - mean*mean
	t.Logf("%s stats: meanLum=%.1f min=%.1f max=%.1f std=%.1f", label, mean, minLum, maxLum, math.Sqrt(math.Max(0, variance)))
	if maxLum-minLum < 25.0 {
		t.Errorf("%s: image lacks dynamic range (min=%.1f max=%.1f)", label, minLum, maxLum)
	}
	if mean < 2.0 || mean > 250.0 {
		t.Errorf("%s: image appears clipped/black/white (meanLum=%.1f)", label, mean)
	}
}

func TestRenderScene_LiveBlenderProof(t *testing.T) {
	if _, ver, ok := cycles.Available(); !ok {
		t.Skip("blender not available in PATH; skipping live Cycles proof render")
	} else {
		t.Logf("Running live Cycles proof render with %s", ver)
	}

	m, err := radarbridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	primary := scene.BuildAircraftPreviewMesh(m)
	layout := hardware.DefaultLayoutForModel(m)
	hwParts := scene.BuildHardwareParts(layout, nil)
	liv := livery.DefaultForAircraft(m)

	sc := &scene.Scene{
		Primary:       primary,
		HardwareParts: hwParts,
		Livery:        &liv,
		CompNames:     scene.BuildComponentNames(m),
	}

	cam := camera.DefaultIso()
	cam.FitBBoxAspect(primary.BBox, 1280.0/720.0)
	// Slightly tighter heroic framing for studio showcase
	cam.Distance *= 0.88

	proofDir := "/tmp/aperture-cycles-proof"
	if err := os.MkdirAll(proofDir, 0o755); err != nil {
		t.Fatalf("mkdir proof dir: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	// 1. Studio Dark photorealistic render
	studioPath := filepath.Join(proofDir, "cycles_studio_proof.png")
	studioOpts := cycles.DefaultOptions()
	studioOpts.Width = 1280
	studioOpts.Height = 720
	studioOpts.Samples = 48
	studioOpts.Camera = cam
	studioOpts.Preset = cycles.PresetStudioDark
	studioOpts.Device = "auto"
	studioOpts.OutPath = studioPath

	studioRes, err := cycles.RenderScene(ctx, sc, studioOpts)
	if err != nil {
		t.Fatalf("RenderScene(studio_dark) failed: %v", err)
	}
	checkImageNotBlank(t, studioRes.Image, "studio_dark")
	if studioRes.TriangleCount == 0 {
		t.Error("studio_dark TriangleCount == 0")
	}
	if _, err := os.Stat(studioRes.PNGPath); err != nil {
		t.Errorf("studio PNG missing at %q: %v", studioRes.PNGPath, err)
	}
	t.Logf("Studio proof: path=%s device=%s tris=%d duration=%s",
		studioRes.PNGPath, studioRes.DeviceUsed, studioRes.TriangleCount, studioRes.Duration.Round(time.Millisecond))

	// 2. X-Ray Glass Cutaway render
	xrayPath := filepath.Join(proofDir, "cycles_xray_proof.png")
	xrayOpts := studioOpts
	xrayOpts.Preset = cycles.PresetXRayCutaway
	xrayOpts.OutPath = xrayPath

	xrayRes, err := cycles.RenderScene(ctx, sc, xrayOpts)
	if err != nil {
		t.Fatalf("RenderScene(xray_cutaway) failed: %v", err)
	}
	checkImageNotBlank(t, xrayRes.Image, "xray_cutaway")
	if xrayRes.TriangleCount == 0 {
		t.Error("xray_cutaway TriangleCount == 0")
	}
	if _, err := os.Stat(xrayRes.PNGPath); err != nil {
		t.Errorf("xray PNG missing at %q: %v", xrayRes.PNGPath, err)
	}
	t.Logf("X-Ray proof: path=%s device=%s tris=%d duration=%s",
		xrayRes.PNGPath, xrayRes.DeviceUsed, xrayRes.TriangleCount, xrayRes.Duration.Round(time.Millisecond))
}

func TestExportSceneOBJ_DedicatedCanopySkipsDorsalPaint(t *testing.T) {
	t.Parallel()

	// Build a fuselage spanning X=[0, 10], Z=[-1, 1] with a dorsal upward-facing triangle at xFrac=0.25.
	buildFuselage := func() *scene.MeshBuffer {
		mb := &scene.MeshBuffer{
			Positions: []float32{
				0, 0, -1, 10, 0, -1, 5, 0.5, -1, // floor triangle to establish bbox [0..10] x [-1..1]
				2.3, -0.2, 0.9, 2.7, -0.2, 0.9, 2.5, 0.2, 0.9, // dorsal triangle at xFrac=0.25, zFrac=0.95, +Z normal
			},
			Normals: []float32{
				0, 0, -1, 0, 0, -1, 0, 0, -1,
				0, 0, 1, 0, 0, 1, 0, 0, 1,
			},
			Indices:     []uint32{0, 1, 2, 3, 4, 5},
			ComponentID: []uint32{1, 1},
			PanelID:     []uint32{1, 2},
		}
		mb.ComputeBBox()
		return mb
	}

	// Without a dedicated canopy component, the dorsal region receives MatGoldITOGlass.
	var bufNoCanopy bytes.Buffer
	_, matsNoCanopy, err := cycles.ExportSceneOBJ(&bufNoCanopy, &scene.Scene{
		Primary:   buildFuselage(),
		CompNames: map[uint32]string{1: "fuselage"},
	}, false)
	if err != nil {
		t.Fatalf("ExportSceneOBJ without canopy: %v", err)
	}
	if !slices.Contains(matsNoCanopy, cycles.MatGoldITOGlass) {
		t.Errorf("expected MatGoldITOGlass dorsal paint without dedicated canopy, got %v", matsNoCanopy)
	}

	// With a dedicated canopy component in CompNames, fuselage dorsal region is NOT painted as canopy glass.
	var bufWithCanopy bytes.Buffer
	_, matsWithCanopy, err := cycles.ExportSceneOBJ(&bufWithCanopy, &scene.Scene{
		Primary: buildFuselage(),
		CompNames: map[uint32]string{
			1: "fuselage",
			2: "canopy",
		},
	}, false)
	if err != nil {
		t.Fatalf("ExportSceneOBJ with dedicated canopy: %v", err)
	}
	if slices.Contains(matsWithCanopy, cycles.MatGoldITOGlass) {
		t.Errorf("fuselage dorsal triangles should not get MatGoldITOGlass when dedicated canopy exists, got %v", matsWithCanopy)
	}
}
