package livery_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func makeSyntheticLogoPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	// Bold emerald & gold aerospace chevron logo on transparent background.
	for y := 8; y < 56; y++ {
		for x := 8; x < 56; x++ {
			dx := x - 32
			dy := y - 32
			if dx*dx+dy*dy <= 22*22 {
				col := color.NRGBA{R: 16, G: 185, B: 129, A: 255}
				if dy > -6 && dy < 6 {
					col = color.NRGBA{R: 250, G: 204, B: 21, A: 255}
				}
				img.SetNRGBA(x, y, col)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode synthetic logo png: %v", err)
	}
	return buf.Bytes()
}

func countNonTransparentPixels(img *image.RGBA) int {
	b := img.Bounds()
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y).A > 16 {
				n++
			}
		}
	}
	return n
}

func TestPresetsValidAndComplete(t *testing.T) {
	_, hasResearch := livery.PresetByID("have_glass_v")
	presets := livery.Presets()
	wantCount := 3
	if hasResearch {
		wantCount = 6
	}
	if len(presets) != wantCount {
		t.Fatalf("expected %d built-in livery presets, got %d", wantCount, len(presets))
	}
	wantIDs := []string{
		"nasa_flight_test",
		"factory_primer",
		"commercial_airline",
	}
	if hasResearch {
		wantIDs = append([]string{"have_glass_v", "compass_ghost", "raptor_metallic"}, wantIDs...)
	}
	for _, id := range wantIDs {
		p, ok := livery.PresetByID(id)
		if !ok {
			t.Fatalf("PresetByID(%q) not found", id)
		}
		if p.Name == "" || p.TailNumber == "" || len(p.Decals) == 0 {
			t.Errorf("preset %q missing metadata or decals: %+v", id, p)
		}
		for comp, matID := range p.ComponentMaterials {
			if _, ok := materials.Lookup(matID); !ok {
				t.Errorf("preset %q component %q references unknown material %q", id, comp, matID)
			}
		}
	}
}

func TestRasterizeAllBuiltInDecalsAndCustomPNG(t *testing.T) {
	kinds := []string{
		livery.DecalStarAndBarsLowVis,
		livery.DecalStarAndBarsHiVis,
		livery.DecalRoundelTactical,
		livery.DecalTailChevron,
		livery.DecalDangerIntake,
		livery.DecalTailSerial,
		livery.DecalAirlineStripe,
	}
	for _, k := range kinds {
		img, err := livery.RasterizeDecal(livery.DecalSpec{
			ID:   "test_" + k,
			Kind: k,
			Text: "AF 26-001",
			Tint: color.RGBA{R: 220, G: 60, B: 40, A: 255},
		}, 96)
		if err != nil {
			t.Fatalf("RasterizeDecal(%q) error: %v", k, err)
		}
		if got := countNonTransparentPixels(img); got < 50 {
			t.Errorf("RasterizeDecal(%q) produced too few opaque pixels: %d", k, got)
		}
	}

	// Custom PNG logo upload & rasterization
	logoPNG := makeSyntheticLogoPNG(t)
	logoImg, err := livery.RasterizeDecal(livery.DecalSpec{
		ID:        "company_logo",
		Kind:      livery.DecalCustomPNGLogo,
		CustomPNG: logoPNG,
	}, 96)
	if err != nil {
		t.Fatalf("RasterizeDecal(custom_png_logo) error: %v", err)
	}
	if got := countNonTransparentPixels(logoImg); got < 200 {
		t.Errorf("custom PNG logo produced too few opaque pixels: %d", got)
	}
}

func TestSwrast3DRenderWithLiveryAndCustomLogo(t *testing.T) {
	c172Ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	b747Ac, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	logoPNG := makeSyntheticLogoPNG(t)

	models := []struct {
		name     string
		presetID string
		mesh     *scene.MeshBuffer
		names    map[uint32]string
	}{
		{
			name:     "Ref1C172_FactoryPrimer_CustomLogo",
			presetID: "factory_primer",
			mesh:     scene.BuildAircraftPreviewMesh(c172Ac),
			names:    scene.BuildComponentNames(c172Ac),
		},
		{
			name:     "Ref2B747_CommercialAirline_CustomLogo",
			presetID: "commercial_airline",
			mesh:     scene.BuildAircraftPreviewMesh(b747Ac),
			names:    scene.BuildComponentNames(b747Ac),
		},
	}
	if _, hasResearch := livery.PresetByID("have_glass_v"); hasResearch {
		if stealthAc, err := radarbridge.Build5thGenStealthFighter(); err == nil {
			models = append(models, struct {
				name     string
				presetID string
				mesh     *scene.MeshBuffer
				names    map[uint32]string
			}{
				name:     "5thGenStealthFighter_HaveGlassV_CustomLogo",
				presetID: "have_glass_v",
				mesh:     scene.BuildAircraftPreviewMesh(stealthAc),
				names:    scene.BuildComponentNames(stealthAc),
			})
		}
		if f16Ac, err := refdata.Ref3F16(); err == nil {
			models = append(models, struct {
				name     string
				presetID string
				mesh     *scene.MeshBuffer
				names    map[uint32]string
			}{
				name:     "Ref3F16_CompassGhost_CustomLogo",
				presetID: "compass_ghost",
				mesh:     scene.BuildAircraftPreviewMesh(f16Ac),
				names:    scene.BuildComponentNames(f16Ac),
			})
		}
	}

	for _, tc := range models {
		t.Run(tc.name, func(t *testing.T) {
			liv, ok := livery.PresetByID(tc.presetID)
			if !ok {
				t.Fatalf("preset %q not found", tc.presetID)
			}
			// Add a custom PNG logo decal on the upper wing to verify end-to-end 3D logo projection.
			liv.Decals = append(liv.Decals, livery.DecalSpec{
				ID:        "custom_wing_logo",
				Kind:      livery.DecalCustomPNGLogo,
				Surface:   livery.SurfaceWingUpper,
				AnchorCAD: math3d.Vec3{X: 8.2, Y: 2.2, Z: 0.0},
				SizeM:     [2]float64{1.6, 1.6},
				MirrorLR:  true,
				Opacity:   0.95,
				CustomPNG: logoPNG,
			})

			cam := camera.DefaultIso()
			cam.Target = tc.mesh.BBox.Center()
			cam.Distance = tc.mesh.BBox.Size().Norm() * 1.15
			opts := swrast.Options{
				Width:     320,
				Height:    200,
				Camera:    cam,
				Shading:   swrast.ShadingMatte,
				DarkTheme: true,
			}

			// Render with livery
			scLiv := &scene.Scene{
				Primary:   tc.mesh,
				Livery:    &liv,
				CompNames: tc.names,
			}
			fb1 := swrast.NewFramebuffer(opts.Width, opts.Height)
			swrast.Render(fb1, scLiv, opts)

			if fb1.DecalHitPixels == 0 {
				t.Fatalf("%s expected non-zero DecalHitPixels in 3D swrast render, got 0", tc.name)
			}

			// Verify bit-exact determinism across repeated parallel tile renders
			fb2 := swrast.NewFramebuffer(opts.Width, opts.Height)
			swrast.Render(fb2, scLiv, opts)
			if !bytes.Equal(fb1.Image.Pix, fb2.Image.Pix) {
				t.Fatalf("%s swrast livery render is not deterministic", tc.name)
			}

			// Verify livery render differs from default nil-livery CAD titanium render
			scDefault := &scene.Scene{Primary: tc.mesh}
			fbDef := swrast.NewFramebuffer(opts.Width, opts.Height)
			swrast.Render(fbDef, scDefault, opts)
			if bytes.Equal(fb1.Image.Pix, fbDef.Image.Pix) {
				t.Fatalf("%s livery render produced identical pixels to nil-livery fallback", tc.name)
			}
		})
	}
}

func TestResolveMaterialDoesNotPaintCanopyOnFuselageSkin(t *testing.T) {
	liv, ok := livery.PresetByID("have_glass_v")
	if !ok {
		liv, ok = livery.PresetByID("factory_primer")
		if !ok {
			t.Fatal("factory_primer preset not found")
		}
	}
	bbox := math3d.BBox3{
		Min: math3d.Vec3{X: 0, Y: -2, Z: -1},
		Max: math3d.Vec3{X: 20, Y: 2, Z: 1},
	}
	// Dorsal fuselage point at xFrac=0.25 must stay fuselage RAM/paint, never canopy gold.
	fusMat := livery.ResolveMaterial(
		&liv,
		"chined_fuselage",
		math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.7},
		math3d.Vec3{X: 0, Y: 0, Z: 1},
		bbox,
	)
	if fusMat.ID == "ito_gold_canopy" || fusMat.ID == "canopy_glass" {
		t.Fatalf("fuselage skin at xFrac=0.25 must not receive canopy material, got %q", fusMat.ID)
	}
	if fusMat.ID != liv.ComponentMaterials["fuselage"] {
		t.Fatalf("fuselage skin at xFrac=0.25 got %q, want %q", fusMat.ID, liv.ComponentMaterials["fuselage"])
	}

	// Real canopy component receives ITO gold canopy material.
	canopyMat := livery.ResolveMaterial(
		&liv,
		"canopy",
		math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.9},
		math3d.Vec3{X: 0, Y: 0, Z: 1},
		bbox,
	)
	if canopyMat.ID != liv.ComponentMaterials["canopy"] {
		t.Fatalf("canopy component got %q, want %q", canopyMat.ID, liv.ComponentMaterials["canopy"])
	}
}
