package gpuvk_test

import (
	"errors"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/gpuvk"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

func testAircraftScene() (*scene.Scene, camera.State) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "vk-test", Name: "Vulkan Test Fighter"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "fuse", Name: "Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.15, Height: 0.15},
					{StationX: 3.5, Width: 1.5, Height: 1.4},
					{StationX: 10.0, Width: 1.7, Height: 1.4},
					{StationX: 15.0, Width: 0.9, Height: 0.9},
				},
			}},
			Wings: []model.WingSpec{{
				ID: "main_wing", Name: "Main Wing", Role: "main_wing", Symmetric: true,
				OriginCAD: math3d.Vec3{X: 5.5, Y: 0, Z: 0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 4.5, SweepRad: 0.65},
					{SpanY: 5.2, Chord: 1.2, SweepRad: 0.65},
				},
			}},
		},
	}
	_ = m.Finalize()
	mesh := scene.BuildAircraftPreviewMesh(m)
	nTris := mesh.TriangleCount()
	cp := make([]float32, nTris)
	for i := range cp {
		cp[i] = -1.2 + 2.2*float32(i)/float32(max(nTris-1, 1))
	}

	// Add a simple internal engine box for X-Ray verification
	hwMesh := &scene.MeshBuffer{
		Positions: []float32{
			8, -0.4, -0.3, 13, -0.4, -0.3, 13, 0.4, -0.3, 8, 0.4, -0.3,
			8, -0.4, 0.3, 13, -0.4, 0.3, 13, 0.4, 0.3, 8, 0.4, 0.3,
		},
		Indices: []uint32{
			0, 1, 2, 0, 2, 3,
			4, 6, 5, 4, 7, 6,
			0, 4, 5, 0, 5, 1,
			2, 6, 7, 2, 7, 3,
			0, 3, 7, 0, 7, 4,
			1, 5, 6, 1, 6, 2,
		},
		ComponentID: make([]uint32, 12),
		PanelID:     make([]uint32, 12),
	}
	for i := range hwMesh.ComponentID {
		hwMesh.ComponentID[i] = 99
		hwMesh.PanelID[i] = uint32(i + 1)
	}
	hwMesh.ComputeBBox()

	liv := livery.Presets()[0]
	sc := &scene.Scene{
		Primary: mesh,
		HardwareParts: []scene.MovingPartMesh{
			{Mesh: hwMesh, Role: "hw_engine"},
		},
		Aero: &scene.AeroOverlay{
			Channel:  scene.ChannelCp,
			Values:   cp,
			PerPanel: true,
			MinVal:   -1.2,
			MaxVal:   1.0,
		},
		Markers: []scene.Marker{
			{Kind: scene.MarkerCG, Label: "CG", Position: math3d.Vec3{X: 7.0, Y: 0, Z: 0}, Color: color.RGBA{R: 234, G: 179, B: 8, A: 255}},
		},
		Livery:    &liv,
		CompNames: scene.BuildComponentNames(m),
	}

	cam := camera.DefaultIso()
	cam.FitBBoxAspect(mesh.BBox, 1280.0/720.0)
	return sc, cam
}

func countDistinctNonBgPixels(img *image.RGBA) int {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	// Sample top-left corner as reference background color
	bgR, bgG, bgB := img.Pix[0], img.Pix[1], img.Pix[2]
	changed := 0
	for y := 0; y < h; y += 2 {
		for x := 0; x < w; x += 2 {
			off := y*img.Stride + x*4
			dr := int(img.Pix[off]) - int(bgR)
			dg := int(img.Pix[off+1]) - int(bgG)
			db := int(img.Pix[off+2]) - int(bgB)
			if dr < 0 {
				dr = -dr
			}
			if dg < 0 {
				dg = -dg
			}
			if db < 0 {
				db = -db
			}
			if dr+dg+db > 45 {
				changed++
			}
		}
	}
	return changed
}

func TestVulkanInitAndShadingModes(t *testing.T) {
	r, err := gpuvk.New()
	if errors.Is(err, gpuvk.ErrUnavailable) {
		t.Skipf("Vulkan unavailable in this environment: %v", err)
	}
	if err != nil {
		t.Fatalf("gpuvk.New failed: %v", err)
	}
	defer r.Close()

	t.Logf("Vulkan Device: %s | %s | Label: %s", r.DeviceName(), r.DriverInfo(), r.StatusLabel())
	if r.DeviceName() == "" {
		t.Fatalf("expected non-empty DeviceName")
	}

	sc, cam := testAircraftScene()
	modes := []struct {
		name    string
		shading swrast.ShadingMode
		cmap    string
		dark    bool
	}{
		{"MatteDark", swrast.ShadingMatte, "coolwarm", true},
		{"MatteLight", swrast.ShadingMatte, "coolwarm", false},
		{"WireframeHLR", swrast.ShadingWireframeHLR, "coolwarm", true},
		{"ColormapCp", swrast.ShadingColormap, "coolwarm", true},
		{"ColormapRCS", swrast.ShadingColormap, "turbo", true},
		{"XRayCutaway", swrast.ShadingXRay, "coolwarm", true},
	}

	var dst *image.RGBA
	for i, tc := range modes {
		t.Run(tc.name, func(t *testing.T) {
			var rErr error
			dst, rErr = r.Render(dst, sc, swrast.Options{
				Width:        640,
				Height:       360,
				Camera:       cam,
				Shading:      tc.shading,
				ColormapName: tc.cmap,
				ShowColorbar: tc.shading == swrast.ShadingColormap,
				ShowMarkers:  true,
				ShowTriad:    true,
				DarkTheme:    tc.dark,
			}, uint64(i+1))
			if rErr != nil {
				t.Fatalf("Render(%s) failed: %v", tc.name, rErr)
			}
			hits := countDistinctNonBgPixels(dst)
			if hits < 500 {
				t.Fatalf("Render(%s) produced too few non-background pixels: %d", tc.name, hits)
			}
		})
	}

	// Verify slice plane clipping runs cleanly
	sp := [4]float32{1, 0, 0, -7.5}
	var rErr error
	dst, rErr = r.Render(dst, sc, swrast.Options{
		Width:      640,
		Height:     360,
		Camera:     cam,
		Shading:    swrast.ShadingMatte,
		SlicePlane: &sp,
		DarkTheme:  true,
	}, 100)
	if rErr != nil {
		t.Fatalf("Render(SlicePlane) failed: %v", rErr)
	}
	if countDistinctNonBgPixels(dst) < 100 {
		t.Fatalf("Render(SlicePlane) unexpectedly blank")
	}

	// Verify hardware GPU picking hits aircraft geometry near viewport center
	dst, rErr = r.Render(dst, sc, swrast.Options{
		Width:     640,
		Height:    360,
		Camera:    cam,
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}, 101)
	if rErr != nil {
		t.Fatalf("Render for pick failed: %v", rErr)
	}
	var hitComp uint32
	for dy := -40; dy <= 40 && hitComp == 0; dy += 4 {
		for dx := -40; dx <= 40 && hitComp == 0; dx += 4 {
			c, _ := r.PickAt(320+dx, 180+dy)
			if c != 0 {
				hitComp = c
			}
		}
	}
	if hitComp == 0 {
		t.Fatalf("PickAt did not hit any aircraft component near viewport center")
	}
	t.Logf("Hardware R32_UINT PickAt hit component ID=%d", hitComp)
}

func TestVulkanZeroNormalGuardAndSleekSelectedGizmo(t *testing.T) {
	r, err := gpuvk.New()
	if errors.Is(err, gpuvk.ErrUnavailable) {
		t.Skipf("Vulkan unavailable in this environment: %v", err)
	}
	if err != nil {
		t.Fatalf("gpuvk.New failed: %v", err)
	}
	defer r.Close()

	sc, cam := testAircraftScene()
	// Inject zero and NaN normals to verify mesh.frag + resolveN guard prevents pitch-black NaN collapse
	nan32 := float32(math.NaN())
	for i := 0; i < len(sc.Primary.Normals); i += 3 {
		if (i/3)%2 == 0 {
			sc.Primary.Normals[i], sc.Primary.Normals[i+1], sc.Primary.Normals[i+2] = 0, 0, 0
		} else {
			sc.Primary.Normals[i], sc.Primary.Normals[i+1], sc.Primary.Normals[i+2] = nan32, nan32, nan32
		}
	}
	sc.SelectedComp = 2
	sc.Gizmo = &scene.GizmoState{
		Visible:    true,
		Origin:     math3d.Vec3{X: 5.5, Y: 0, Z: 0},
		ActiveAxis: -1,
	}

	img, err := r.Render(nil, sc, swrast.Options{
		Width:       640,
		Height:      360,
		Camera:      cam,
		Shading:     swrast.ShadingMatte,
		ShowMarkers: true,
		ShowTriad:   true,
		DarkTheme:   true,
	}, 777)
	if err != nil {
		t.Fatalf("Render with zero/NaN normals + selected gizmo failed: %v", err)
	}
	if hits := countDistinctNonBgPixels(img); hits < 500 {
		t.Fatalf("expected lit aircraft pixels with zero/NaN normal guard, got %d", hits)
	}
}

func TestVulkanPickXRayAndOverlayDiscardAndReversedPickRect(t *testing.T) {
	r, err := gpuvk.New()
	if errors.Is(err, gpuvk.ErrUnavailable) {
		t.Skipf("Vulkan unavailable in this environment: %v", err)
	}
	if err != nil {
		t.Fatalf("gpuvk.New failed: %v", err)
	}
	defer r.Close()

	sc, cam := testAircraftScene()
	// Add a Mach cone translucent overlay (pickID == 0) overlapping the aircraft.
	sc.MachCones = []scene.MachCone{
		{Apex: [3]float32{0, 0, 0}, Axis: [3]float32{1, 0, 0}, HalfAngle: 0.55, Length: 20.0},
	}

	// 1. In X-Ray mode, internal hardware (compID == 99) must be pickable directly
	// without being occluded by the translucent outer fuselage shell or Mach cone.
	opts := swrast.Options{
		Width:     640,
		Height:    360,
		Camera:    cam,
		Shading:   swrast.ShadingXRay,
		DarkTheme: true,
	}
	if _, err := r.Render(nil, sc, opts, 901); err != nil {
		t.Fatalf("X-Ray Render failed: %v", err)
	}
	ids, rw, rh := r.PickRect(0, 0, 639, 359)
	if rw != 640 || rh != 360 || len(ids) != 640*360 {
		t.Fatalf("unexpected PickRect dims: %dx%d len=%d", rw, rh, len(ids))
	}
	foundInternalHW := false
	for _, id := range ids {
		if id>>16 == 99 {
			foundInternalHW = true
			break
		}
	}
	if !foundInternalHW {
		t.Fatalf("expected internal hardware compID=99 to be pickable in X-Ray mode")
	}

	// 2. Reversed coordinates in PickRect must be normalized and return identical dimensions/data.
	revIDs, revW, revH := r.PickRect(420, 260, 200, 100)
	fwdIDs, fwdW, fwdH := r.PickRect(200, 100, 420, 260)
	if revW != fwdW || revH != fwdH || len(revIDs) != len(fwdIDs) {
		t.Fatalf("reversed PickRect mismatch: rev=%dx%d(%d) fwd=%dx%d(%d)", revW, revH, len(revIDs), fwdW, fwdH, len(fwdIDs))
	}
	for i := range fwdIDs {
		if revIDs[i] != fwdIDs[i] {
			t.Fatalf("reversed PickRect differs at index %d: got %d want %d", i, revIDs[i], fwdIDs[i])
		}
	}
}

func BenchmarkVulkanRender1280x720(b *testing.B) {
	r, err := gpuvk.New()
	if errors.Is(err, gpuvk.ErrUnavailable) {
		b.Skipf("Vulkan unavailable: %v", err)
	}
	if err != nil {
		b.Fatalf("gpuvk.New failed: %v", err)
	}
	defer r.Close()

	if strings.Contains(strings.ToLower(r.DeviceName()), "llvmpipe") {
		b.Logf("WARNING: running on software Vulkan (%s)", r.DeviceName())
	} else {
		b.Logf("Benchmarking on hardware GPU: %s (%s)", r.DeviceName(), r.DriverInfo())
	}

	sc, cam := testAircraftScene()
	opts := swrast.Options{
		Width:        1280,
		Height:       720,
		Camera:       cam,
		Shading:      swrast.ShadingMatte,
		ColormapName: "coolwarm",
		ShowMarkers:  true,
		ShowTriad:    true,
		DarkTheme:    true,
	}

	// Warmup frame (uploads VBO once for sceneVersion=1 and allocates 1280x720 4x MSAA targets)
	dst, err := r.Render(nil, sc, opts, 1)
	if err != nil {
		b.Fatalf("warmup Render failed: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		opts.Camera.Orbit(0.01, 0)
		dst, err = r.Render(dst, sc, opts, 1) // Same sceneVersion=1 => ZERO vertex uploads!
		if err != nil {
			b.Fatalf("Render failed: %v", err)
		}
	}
	b.StopTimer()
	msPerFrame := float64(b.Elapsed().Nanoseconds()) / float64(b.N) / 1e6
	b.ReportMetric(msPerFrame, "ms/frame")
}
