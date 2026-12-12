package main

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func TestRenderArrowX1VulkanHeroAndFinCloseup(t *testing.T) {
	if os.Getenv("APERTURE_ARROW_RENDER") == "" {
		t.Skip("set APERTURE_ARROW_RENDER=1 to generate Arrow-X1 Vulkan 4x MSAA PBR renders")
	}

	m, err := refdata.ArrowX1()
	if err != nil {
		t.Fatalf("refdata.ArrowX1: %v", err)
	}
	hw := hardware.DefaultLayoutForModel(m)
	liv := livery.ArrowX1Livery(refdata.ArrowFinLogoPNG())

	// Persist portable .aperture project bundle into examples/arrow-x1/arrow_x1.aperture.
	examplesDir := filepath.Join("..", "..", "examples", "arrow-x1")
	if err := os.MkdirAll(examplesDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", examplesDir, err)
	}
	bundlePath := filepath.Join(examplesDir, "arrow_x1.aperture")
	bundle := &storage.ProjectBundle{
		Aircraft: m,
		Hardware: hw,
		Livery:   &liv,
	}
	if err := storage.SaveProjectBundleFile(bundlePath, bundle); err != nil {
		t.Fatalf("SaveProjectBundleFile(%s): %v", bundlePath, err)
	}

	primary := scene.BuildAircraftPreviewMesh(m)
	if primary == nil || primary.BBox.IsEmpty() {
		t.Fatal("BuildAircraftPreviewMesh(ArrowX1) produced empty mesh")
	}
	sc := &scene.Scene{
		Primary:   primary,
		Livery:    &liv,
		CompNames: scene.BuildComponentNames(m),
	}

	vk, err := gpuvk.New()
	if err != nil {
		t.Fatalf("gpuvk.New() failed (hardware Vulkan required): %v", err)
	}
	defer vk.Close()

	const w, h = 1600, 1000

	// 1. 3/4 Hero PBR render showing needle nose, canards, cranked-arrow wing, and twin fins with golden JustIcon logo.
	heroCam := camera.DefaultIso()
	heroCam.FitBBoxAspect(primary.BBox, float64(w)/float64(h))
	heroCam.Target = math3d.Vec3{X: 9.0, Y: 0.0, Z: 0.35}
	heroCam.Distance *= 0.66

	heroImg, err := vk.Render(nil, sc, swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    heroCam,
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}, 1)
	if err != nil || heroImg == nil {
		t.Fatalf("vk.Render(hero): %v", err)
	}

	for _, p := range []string{"/tmp/arrow_x1_hero.png", filepath.Join(examplesDir, "arrow_x1_hero.png")} {
		f, err := os.Create(p)
		if err != nil {
			t.Fatalf("create %s: %v", p, err)
		}
		if err := png.Encode(f, heroImg); err != nil {
			f.Close()
			t.Fatalf("encode %s: %v", p, err)
		}
		f.Close()
		t.Logf("Wrote Vulkan 4x MSAA hero render: %s", p)
	}

	// 2. Close-up of the twin canted vertical fins proving crisp, upright golden JustIcon logo with ZERO white box.
	finCam := camera.DefaultIso()
	finCam.Target = math3d.Vec3{X: 14.80, Y: 0.70, Z: 1.50}
	finCam.YawRad = math.Pi/2 + 0.30 // Looking at starboard outer vertical fin face from slightly aft-starboard
	finCam.PitchRad = 0.22
	finCam.Distance = 5.4

	finImg, err := vk.Render(nil, sc, swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    finCam,
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}, 1)
	if err != nil || finImg == nil {
		t.Fatalf("vk.Render(fin closeup): %v", err)
	}

	for _, p := range []string{"/tmp/arrow_x1_fin_closeup.png", filepath.Join(examplesDir, "arrow_x1_fin_closeup.png")} {
		f, err := os.Create(p)
		if err != nil {
			t.Fatalf("create %s: %v", p, err)
		}
		if err := png.Encode(f, finImg); err != nil {
			f.Close()
			t.Fatalf("encode %s: %v", p, err)
		}
		f.Close()
		t.Logf("Wrote Vulkan 4x MSAA fin close-up render: %s", p)
	}
}
