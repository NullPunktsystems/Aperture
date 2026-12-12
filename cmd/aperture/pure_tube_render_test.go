package main

import (
	"image/png"
	"math"
	"os"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func TestRenderPureTubeVulkanVerify(t *testing.T) {
	if os.Getenv("APERTURE_PURE_TUBE_RENDER") == "" {
		t.Skip("set APERTURE_PURE_TUBE_RENDER=1 to generate /tmp/verify_clean_tube.png")
	}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	ctrl.AddFuselagePrimitive()
	ctrl.SelectedComp = 0
	ctrl.RebuildScene()

	sc := ctrl.Scene()
	if sc == nil || sc.Primary == nil {
		t.Fatal("expected non-nil pure tube scene")
	}
	if len(sc.MovingParts) != 0 {
		t.Fatalf("expected 0 moving parts on pure tube, got %d", len(sc.MovingParts))
	}

	vk, err := gpuvk.New()
	if err != nil {
		t.Fatalf("gpuvk.New() failed: %v", err)
	}
	defer vk.Close()

	const w, h = 1400, 900
	cam := camera.DefaultIso()
	cam.Target = math3d.Vec3{X: 0, Y: 0, Z: 0}
	cam.YawRad = 0.62
	cam.PitchRad = 0.28
	cam.Distance = 3.25

	img, err := vk.Render(nil, sc, swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}, 1)
	if err != nil || img == nil {
		t.Fatalf("vk.Render: %v", err)
	}

	outPath := "/tmp/verify_clean_tube.png"
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create %s: %v", outPath, err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("encode %s: %v", outPath, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", outPath, err)
	}
	t.Logf("wrote Vulkan 4x MSAA pure tube verification render (%dx%d, angle=%.2f) to %s", w, h, math.Round(cam.YawRad*100)/100, outPath)
}
