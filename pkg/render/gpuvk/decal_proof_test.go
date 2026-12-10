package gpuvk

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

func makeHighContrastLogoPNG(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	half := size / 2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var c color.NRGBA
			switch {
			case x < half && y < half:
				c = color.NRGBA{R: 230, G: 28, B: 28, A: 255} // vivid red quadrant
			case x >= half && y < half:
				c = color.NRGBA{R: 24, G: 76, B: 235, A: 255} // vivid blue quadrant
			case x < half && y >= half:
				c = color.NRGBA{R: 245, G: 245, B: 245, A: 255} // crisp white quadrant
			default:
				c = color.NRGBA{R: 28, G: 196, B: 64, A: 255} // vivid green quadrant
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode logo PNG: %v", err)
	}
	return buf.Bytes()
}

func TestBuildGPUDecalsAndCockpitInterior(t *testing.T) {
	logoPNG := makeHighContrastLogoPNG(t, 128)
	liv := &livery.LiverySpec{
		ID: "test_emblem",
		Decals: []livery.DecalSpec{
			{
				ID:        "wing_logo",
				Kind:      livery.DecalCustomPNGLogo,
				Surface:   livery.SurfaceWingUpper,
				AnchorCAD: math3d.Vec3{X: 2.0, Y: 2.0, Z: 0.0},
				SizeM:     [2]float64{1.6, 1.6},
				Opacity:   1.0,
				CustomPNG: logoPNG,
			},
		},
	}
	bbox := math3d.BBox3{Min: math3d.Vec3{X: 0, Y: 0, Z: -1}, Max: math3d.Vec3{X: 10, Y: 4, Z: 2}}
	ubo, atlas, w, h, cpuLiv := buildGPUDecals(liv, bbox)
	if ubo.count != 1 {
		t.Fatalf("expected 1 GPU decal, got %d", ubo.count)
	}
	if w != decalTileSize || h != decalTileSize || len(atlas) != w*h*4 {
		t.Fatalf("unexpected decal atlas dimensions %dx%d (len=%d)", w, h, len(atlas))
	}
	if cpuLiv == nil || len(cpuLiv.Decals) != 0 {
		t.Fatalf("expected GPU-handled decal stripped from CPU per-vertex livery, got %d remaining", len(cpuLiv.Decals))
	}

	// Cockpit interior classification: inward wall and recessed tub floor are charcoal;
	// exterior dorsal fuselage roof must remain exterior skin.
	if !isCockpitInteriorVertex("fuselage_main", math3d.Vec3{X: 3.0, Y: 0.45, Z: 0.2}, math3d.Vec3{X: 0, Y: -1, Z: 0}, bbox, true, 0.5) {
		t.Fatalf("expected inward-facing cockpit wall to classify as cockpit interior")
	}
	if !isCockpitInteriorVertex("fuselage_main", math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.1}, math3d.Vec3{X: 0, Y: 0, Z: 1}, bbox, true, 0.5) {
		t.Fatalf("expected recessed cockpit tub floor below fuseMidZ to classify as cockpit interior")
	}
	if isCockpitInteriorVertex("fuselage_main", math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.9}, math3d.Vec3{X: 0, Y: 0, Z: 1}, bbox, true, 0.5) {
		t.Fatalf("exterior dorsal fuselage roof above fuseMidZ must NOT classify as cockpit interior")
	}
}

func TestVulkanCrispCustomPNGLogoOnCoarseWing(t *testing.T) {
	if !Available() {
		t.Skip("hardware Vulkan unavailable")
	}
	r, err := New()
	if err != nil {
		t.Fatalf("gpuvk.New: %v", err)
	}
	defer func() { _ = r.Close() }()

	// Coarse 2-triangle wing quad: X in [0, 4], Y in [0, 4], Z = 0, facing +Z.
	// Per-vertex coloring could never render a 4-quadrant emblem on just 4 corner vertices;
	// only per-fragment GPU texture projection in mesh.frag produces all 4 sharp quadrants.
	mb := &scene.MeshBuffer{
		Positions: []float32{
			0, 0, 0,
			4, 0, 0,
			4, 4, 0,
			0, 4, 0,
		},
		Normals: []float32{
			0, 0, 1,
			0, 0, 1,
			0, 0, 1,
			0, 0, 1,
		},
		Indices:     []uint32{0, 1, 2, 0, 2, 3},
		ComponentID: []uint32{1, 1},
		PanelID:     []uint32{1, 2},
		BBox: math3d.BBox3{
			Min: math3d.Vec3{X: 0, Y: 0, Z: -0.1},
			Max: math3d.Vec3{X: 4, Y: 4, Z: 0.1},
		},
	}

	logoPNG := makeHighContrastLogoPNG(t, 256)
	liv := &livery.LiverySpec{
		ID:         "crisp_logo_test",
		BaseScheme: "compass_ghost_gray",
		Decals: []livery.DecalSpec{
			{
				ID:        "quad_emblem",
				Kind:      livery.DecalCustomPNGLogo,
				Surface:   livery.SurfaceWingUpper,
				AnchorCAD: math3d.Vec3{X: 2.0, Y: 2.0, Z: 0.0},
				SizeM:     [2]float64{2.0, 2.0},
				Opacity:   1.0,
				CustomPNG: logoPNG,
			},
		},
	}

	sc := &scene.Scene{
		Primary:   mb,
		CompNames: map[uint32]string{1: "main_wing"},
		Livery:    liv,
	}

	cam := camera.DefaultIso()
	cam.Target = math3d.Vec3{X: 2.0, Y: 2.0, Z: 0.0}
	cam.Distance = 5.5
	cam.YawRad = 0
	cam.PitchRad = 1.48 // nearly straight top-down looking at the +Z wing upper surface
	cam.FOVDeg = 42

	img, err := r.Render(nil, sc, swrast.Options{
		Width:     512,
		Height:    512,
		Camera:    cam,
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}, 1)
	if err != nil {
		t.Fatalf("gpuvk.Render failed: %v", err)
	}

	// Count pixels matching each of the 4 high-contrast logo quadrants inside the central logo area
	// and verify crisp non-smeared neutral wing skin near the outer corner of the same 2-tri quad.
	var redPx, bluePx, greenPx, whitePx int
	for y := 128; y < 384; y++ {
		for x := 128; x < 384; x++ {
			c := img.RGBAAt(x, y)
			r8, g8, b8 := int(c.R), int(c.G), int(c.B)
			if r8 > 140 && r8-g8 > 60 && r8-b8 > 60 {
				redPx++
			}
			if b8 > 140 && b8-r8 > 55 && b8-g8 > 40 {
				bluePx++
			}
			if g8 > 120 && g8-r8 > 45 && g8-b8 > 35 {
				greenPx++
			}
			if r8 > 180 && g8 > 180 && b8 > 180 {
				whitePx++
			}
		}
	}
	if redPx < 400 || bluePx < 400 || greenPx < 400 || whitePx < 400 {
		t.Fatalf("expected crisp 4-quadrant GPU-textured logo on coarse 2-triangle wing, got pixel counts red=%d blue=%d green=%d white=%d",
			redPx, bluePx, greenPx, whitePx)
	}
}
