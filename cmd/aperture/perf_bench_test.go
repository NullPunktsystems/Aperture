package main

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func BenchmarkApertureColdStart(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
			SkipDefaultBuild: true,
			AsyncEvoInit:     true,
		})
		if err != nil {
			b.Fatalf("NewControllerWithOptions: %v", err)
		}
		_ = ctrl
	}
}

func BenchmarkApertureNaraX1Load(b *testing.B) {
	naraPath := filepath.Join("..", "..", "examples", "nara-x1", "nara_x1.aperture")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
			SkipDefaultBuild: true,
			AsyncEvoInit:     true,
		})
		if err != nil {
			b.Fatalf("NewControllerWithOptions: %v", err)
		}
		bundle, err := storage.LoadProjectBundleFile(naraPath)
		if err != nil {
			b.Fatalf("LoadProjectBundleFile: %v", err)
		}
		if err := ctrl.ApplyProjectBundle(bundle, naraPath, "", 0, false, nil); err != nil {
			b.Fatalf("ApplyProjectBundle: %v", err)
		}
	}
}

func BenchmarkApertureRebuildSceneCachedSelection(b *testing.B) {
	naraPath := filepath.Join("..", "..", "examples", "nara-x1", "nara_x1.aperture")
	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     true,
	})
	if err != nil {
		b.Fatalf("NewControllerWithOptions: %v", err)
	}
	bundle, err := storage.LoadProjectBundleFile(naraPath)
	if err != nil {
		b.Fatalf("LoadProjectBundleFile: %v", err)
	}
	if err := ctrl.ApplyProjectBundle(bundle, naraPath, "", 0, false, nil); err != nil {
		b.Fatalf("ApplyProjectBundle: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctrl.SetSelection(uint32(i%2+1), "", true)
	}
}

func BenchmarkApertureVulkanNaraX1(b *testing.B) {
	naraPath := filepath.Join("..", "..", "examples", "nara-x1", "nara_x1.aperture")
	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     true,
	})
	if err != nil {
		b.Fatalf("NewControllerWithOptions: %v", err)
	}
	bundle, err := storage.LoadProjectBundleFile(naraPath)
	if err != nil {
		b.Fatalf("LoadProjectBundleFile: %v", err)
	}
	if err := ctrl.ApplyProjectBundle(bundle, naraPath, "", 0, false, nil); err != nil {
		b.Fatalf("ApplyProjectBundle: %v", err)
	}
	vk, err := gpuvk.New()
	if err != nil {
		b.Skipf("gpuvk unavailable: %v", err)
	}
	defer vk.Close()
	sc := ctrl.Scene()
	var buf *image.RGBA

	for _, tc := range []struct {
		name string
		w, h int
		mode gpuvk.ViewportShadingMode
	}{
		{"1440x900_EDGES", 1440, 900, gpuvk.ShadingCADWithEdges},
		{"1920x1080_EDGES", 1920, 1080, gpuvk.ShadingCADWithEdges},
		{"1920x1080_SHADED", 1920, 1080, gpuvk.ShadingCAD},
		{"2560x1440_EDGES", 2560, 1440, gpuvk.ShadingCADWithEdges},
	} {
		b.Run(tc.name, func(b *testing.B) {
			vk.SetViewportShadingMode(tc.mode)
			opts := swrast.Options{Width: tc.w, Height: tc.h, Camera: ctrl.Camera, Shading: swrast.ShadingMatte, DarkTheme: true}
			buf, err = vk.Render(buf, sc, opts, ctrl.SceneVersion())
			if err != nil {
				b.Fatalf("vk.Render warmup: %v", err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				opts.Camera.Orbit(0.02, 0)
				buf, err = vk.Render(buf, sc, opts, ctrl.SceneVersion())
				if err != nil {
					b.Fatalf("vk.Render: %v", err)
				}
			}
		})
	}

	b.Run("1920x1080_EDGES_PureSelectionClick", func(b *testing.B) {
		vk.SetViewportShadingMode(gpuvk.ShadingCADWithEdges)
		opts := swrast.Options{Width: 1920, Height: 1080, Camera: ctrl.Camera, Shading: swrast.ShadingMatte, DarkTheme: true}
		ctrl.SetSelection(1, "", true)
		buf, err = vk.Render(buf, ctrl.Scene(), opts, ctrl.GeomVersion())
		if err != nil {
			b.Fatalf("vk.Render warmup: %v", err)
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			ctrl.SetSelection(uint32(i%2+1), "", true)
			buf, err = vk.Render(buf, ctrl.Scene(), opts, ctrl.GeomVersion())
			if err != nil {
				b.Fatalf("vk.Render: %v", err)
			}
		}
	})

	b.Run("1920x1080_EDGES_SceneVersionRebuild", func(b *testing.B) {
		vk.SetViewportShadingMode(gpuvk.ShadingCADWithEdges)
		opts := swrast.Options{Width: 1920, Height: 1080, Camera: ctrl.Camera, Shading: swrast.ShadingMatte, DarkTheme: true}
		ver := ctrl.SceneVersion() + 100
		buf, err = vk.Render(buf, sc, opts, ver)
		if err != nil {
			b.Fatalf("vk.Render warmup: %v", err)
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			ver++
			buf, err = vk.Render(buf, sc, opts, ver)
			if err != nil {
				b.Fatalf("vk.Render: %v", err)
			}
		}
	})

	b.Run("ViewportPanel_Orbit_1920x1080", func(b *testing.B) {
		vp := panels.NewViewportPanel(ctrl)
		defer vp.Close()
		th := theme.New()
		hw, err := headless.NewWindow(1920, 1080)
		if err != nil {
			b.Skipf("headless window unavailable: %v", err)
		}
		defer hw.Release()
		var ops op.Ops
		now := time.Now()
		gtx := layout.Context{
			Ops:         &ops,
			Now:         now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1920, 1080)),
		}
		vp.Layout(gtx, th)
		_ = hw.Frame(gtx.Ops)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			ctrl.Camera.Orbit(0.02, 0)
			ops.Reset()
			now = now.Add(16 * time.Millisecond)
			gtx.Now = now
			vp.Layout(gtx, th)
			if err := hw.Frame(gtx.Ops); err != nil {
				b.Fatalf("hw.Frame: %v", err)
			}
		}
	})
}
