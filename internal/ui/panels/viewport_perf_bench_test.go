package panels

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newBenchViewport(b *testing.B) (*app.Controller, *ViewportPanel, *theme.Theme) {
	b.Helper()
	m, err := refdata.Ref1C172()
	if err != nil {
		b.Fatalf("refdata.Ref1C172: %v", err)
	}
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		b.Fatalf("NewControllerWithOptions: %v", err)
	}
	ctrl.SetModel(m)
	ctrl.RebuildScene()

	vp := newViewportPanel(ctrl)
	b.Cleanup(func() { _ = vp.Close() })
	th := theme.New()
	return ctrl, vp, th
}

func makeBenchContext(ops *op.Ops, router *input.Router, w, h int, now time.Time) layout.Context {
	ops.Reset()
	gtx := layout.Context{
		Ops:         ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(w, h)),
		Now:         now,
	}
	if router != nil {
		gtx.Source = router.Source()
	}
	return gtx
}

func BenchmarkViewportLayout_Single3D_Idle(b *testing.B) {
	ctrl, vp, th := newBenchViewport(b)
	ctrl.SetViewportLayoutMode(app.ViewModeSingle)
	vp.SetFloatingShellOverlay(true, 0, 0)

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)

	// Warm up caches (framebuffer, ImageOp, backdrop blur, ViewCube).
	for i := 0; i < 3; i++ {
		gtx := makeBenchContext(&ops, &router, 1280, 720, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		gtx := makeBenchContext(&ops, &router, 1280, 720, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkViewportLayout_Single3D_Orbit(b *testing.B) {
	ctrl, vp, th := newBenchViewport(b)
	ctrl.SetViewportLayoutMode(app.ViewModeSingle)
	vp.SetFloatingShellOverlay(true, 0, 0)

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)

	// Warm up initial render.
	gtx := makeBenchContext(&ops, &router, 1280, 720, now)
	vp.Layout(gtx, th)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctrl.Camera.Orbit(0.015, 0.002*math.Sin(float64(i)*0.1))
		gtx := makeBenchContext(&ops, &router, 1280, 720, now.Add(time.Duration(i)*16*time.Millisecond))
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkViewportLayout_Single3D_Hover(b *testing.B) {
	ctrl, vp, th := newBenchViewport(b)
	ctrl.SetViewportLayoutMode(app.ViewModeSingle)
	vp.SetFloatingShellOverlay(true, 0, 0)
	ctrl.SetSelection(1, "", false)
	ctrl.Viewport.AttachSnapNodes = true
	ctrl.Viewport.ShowCGNP = true

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)

	// Warm up caches and register pointer filter.
	for i := 0; i < 3; i++ {
		gtx := makeBenchContext(&ops, &router, 1280, 720, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t := now.Add(time.Duration(i) * 16 * time.Millisecond)
		px := float32(420 + (i*17)%440)
		py := float32(220 + (i*11)%280)
		router.Queue(pointer.Event{
			Kind:     pointer.Move,
			Source:   pointer.Mouse,
			Position: f32.Pt(px, py),
			Time:     time.Duration(i) * 16 * time.Millisecond,
		})
		gtx := makeBenchContext(&ops, &router, 1280, 720, t)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkViewportLayout_QuadCAD_Idle(b *testing.B) {
	ctrl, vp, th := newBenchViewport(b)
	ctrl.SetViewportLayoutMode(app.ViewModeQuadCAD)
	vp.SetFloatingShellOverlay(true, 0, 0)

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)

	for i := 0; i < 3; i++ {
		gtx := makeBenchContext(&ops, &router, 1280, 720, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		gtx := makeBenchContext(&ops, &router, 1280, 720, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkViewportLayout_QuadCAD_OnePaneOrbit(b *testing.B) {
	ctrl, vp, th := newBenchViewport(b)
	ctrl.SetViewportLayoutMode(app.ViewModeQuadCAD)
	vp.SetFloatingShellOverlay(true, 0, 0)

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)

	// Warm up all 4 quad panes.
	for i := 0; i < 2; i++ {
		gtx := makeBenchContext(&ops, &router, 1280, 720, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		vp.OrbitQuadPane(QuadPaneIso, 4.0, 0.5*math.Sin(float64(i)*0.1))
		gtx := makeBenchContext(&ops, &router, 1280, 720, now.Add(time.Duration(i)*16*time.Millisecond))
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkViewportWave56Overlays_Inactive(b *testing.B) {
	ctrl, vp, _ := newBenchViewport(b)
	base := ctrl.Scene()
	// Warm up once.
	_, _ = vp.applyWave56SceneOverlays(base)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sc, changed := vp.applyWave56SceneOverlays(base)
		if sc == nil || changed {
			b.Fatalf("unexpected inactive overlay result: sc=%v changed=%v", sc, changed)
		}
	}
}

func BenchmarkViewportWave56Overlays_Active(b *testing.B) {
	ctrl, vp, _ := newBenchViewport(b)
	gcfg := gear.DefaultTricycleConfig()
	ctrl.SetWave6LandingGearConfig(&gcfg)
	ctrl.SetWave6IntakesConfig(app.Wave6IntakesBundle{
		Intakes: []intake.IntakeSpec{intake.DefaultPitotIntake()},
		Nozzles: []intake.NozzleSpec{intake.DefaultConvergentNozzle()},
	})
	ctrl.SetWave6FOVConfig(app.Wave6FOVBundle{
		Sensors: []fov.SensorFOVConfig{
			{
				ID:        "cam_1",
				OriginCAD: math3d.Vec3{X: 1.0, Y: 0.0, Z: -0.4},
				Shape:     fov.FOVRectangular,
				HFOVDeg:   50,
				VFOVDeg:   35,
				MaxRangeM: 4.0,
			},
		},
	})
	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{
		ID:   "env_1",
		Name: "KeepIn Bay",
		Kind: cadimport.EnvelopeKeepIn,
		Bounds: cadimport.Bounds3{
			Min: math3d.Vec3{X: 1.0, Y: -0.3, Z: -0.2},
			Max: math3d.Vec3{X: 2.0, Y: 0.3, Z: 0.2},
		},
	})
	vp.SetWave56Toggles(scene.Wave56OverlayToggles{
		ShowLandingGear: true,
		ShowIntakes:     true,
		ShowFOVCones:    true,
		ShowEnvelopes:   true,
	})
	base := ctrl.Scene()
	// Prime cache.
	_, _ = vp.applyWave56SceneOverlays(base)

	b.Run("CachedSteady", func(b *testing.B) {
		curBase := ctrl.Scene()
		_, _ = vp.applyWave56SceneOverlays(curBase)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			sc, _ := vp.applyWave56SceneOverlays(curBase)
			if sc == nil {
				b.Fatal("expected non-nil composed scene")
			}
		}
	})

	b.Run("DirtyUpdate", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			st := getViewportWave56State(vp)
			st.mu.Lock()
			st.rev++
			st.cacheValid = false
			st.mu.Unlock()
			sc, _ := vp.applyWave56SceneOverlays(base)
			if sc == nil {
				b.Fatal("expected composed scene")
			}
		}
	})
}
