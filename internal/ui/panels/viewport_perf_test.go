package panels

import (
	"image"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type countingMockBackend struct {
	renderCount atomic.Int64
	mode        gpuvk.ViewportShadingMode
}

func (m *countingMockBackend) DeviceName() string                          { return "mock-gpu" }
func (m *countingMockBackend) DriverInfo() string                          { return "mock" }
func (m *countingMockBackend) StatusLabel() string                         { return "Vulkan: Mock GPU" }
func (m *countingMockBackend) PathTraceSampleCount() int                   { return 0 }
func (m *countingMockBackend) ResetPathTraceAccum()                        {}
func (m *countingMockBackend) SetViewportShadingMode(md gpuvk.ViewportShadingMode) { m.mode = md }
func (m *countingMockBackend) ViewportShadingMode() gpuvk.ViewportShadingMode      { return m.mode }
func (m *countingMockBackend) PickAt(_, _ int) (uint32, uint32)            { return 0, 0 }
func (m *countingMockBackend) PickRect(_, _, _, _ int) ([]uint32, int, int) {
	return nil, 0, 0
}
func (m *countingMockBackend) Close() error { return nil }
func (m *countingMockBackend) Render(dst *image.RGBA, _ *scene.Scene, opts swrast.Options, _ uint64) (*image.RGBA, error) {
	m.renderCount.Add(1)
	if dst == nil || dst.Bounds().Dx() != opts.Width || dst.Bounds().Dy() != opts.Height {
		dst = image.NewRGBA(image.Rect(0, 0, max(1, opts.Width), max(1, opts.Height)))
	}
	return dst, nil
}

func newTestViewportPerf(t *testing.T) (*app.Controller, *ViewportPanel, *theme.Theme) {
	t.Helper()
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("refdata.Ref1C172: %v", err)
	}
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	ctrl.SetModel(m)
	ctrl.RebuildScene()

	vp := newViewportPanel(ctrl)
	t.Cleanup(func() { _ = vp.Close() })
	th := theme.New()
	return ctrl, vp, th
}

func TestViewportPerf_ZeroAllocSteadyStatePaths(t *testing.T) {
	ctrl, vp, _ := newTestViewportPerf(t)
	base := ctrl.Scene()

	// 1. Wave 5-6 inactive fast path: strictly 0 allocs.
	_, _ = vp.applyWave56SceneOverlays(base)
	allocsInactive := testing.AllocsPerRun(100, func() {
		sc, changed := vp.applyWave56SceneOverlays(base)
		if sc != base || changed {
			t.Fatalf("unexpected inactive result")
		}
	})
	if allocsInactive != 0 {
		t.Fatalf("Wave56 inactive path allocated %.1f allocs/run, want 0", allocsInactive)
	}

	// 2. Wave 5-6 active cached steady-state path: strictly 0 allocs.
	gcfg := gear.DefaultTricycleConfig()
	ctrl.SetWave6LandingGearConfig(&gcfg)
	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{
		ID:     "env_alloc",
		Name:   "Bay",
		Kind:   cadimport.EnvelopeKeepIn,
		Bounds: cadimport.Bounds3{Min: math3d.Vec3{X: 1}, Max: math3d.Vec3{X: 2, Y: 1, Z: 1}},
	})
	vp.SetWave56Toggles(scene.Wave56OverlayToggles{ShowLandingGear: true, ShowEnvelopes: true})
	activeBase := ctrl.Scene()
	_, _ = vp.applyWave56SceneOverlays(activeBase)
	allocsActive := testing.AllocsPerRun(100, func() {
		sc, changed := vp.applyWave56SceneOverlays(activeBase)
		if sc == nil || changed {
			t.Fatalf("expected steady cache hit")
		}
	})
	if allocsActive != 0 {
		t.Fatalf("Wave56 active cached path allocated %.1f allocs/run, want 0", allocsActive)
	}

	// 3. Point handles idle cache: strictly 0 allocs.
	_ = vp.collectViewportPointHandles()
	allocsPoint := testing.AllocsPerRun(100, func() {
		_ = vp.collectViewportPointHandles()
	})
	if allocsPoint != 0 {
		t.Fatalf("collectViewportPointHandles allocated %.1f allocs/run, want 0", allocsPoint)
	}

	// 4. Projected snap nodes cache: strictly 0 allocs.
	cur := ctrl.ActiveModelSnapshot()
	_, _, _ = vp.cachedProjectedSnapNodes(ctrl.Camera, cur, 1280, 720)
	allocsSnap := testing.AllocsPerRun(100, func() {
		nodes, pts, ok := vp.cachedProjectedSnapNodes(ctrl.Camera, cur, 1280, 720)
		if len(nodes) == 0 || len(pts) != len(nodes) || len(ok) != len(nodes) {
			t.Fatalf("unexpected cached snap nodes")
		}
	})
	if allocsSnap != 0 {
		t.Fatalf("cachedProjectedSnapNodes allocated %.1f allocs/run, want 0", allocsSnap)
	}

	// 5. Gizmo geometry cache: strictly 0 allocs.
	ctrl.SetSelection(1, "", false)
	_ = vp.resolveActiveGizmoGeometry(ctrl.Camera, 1280, 720)
	allocsGizmo := testing.AllocsPerRun(100, func() {
		g := vp.resolveActiveGizmoGeometry(ctrl.Camera, 1280, 720)
		if !g.valid {
			t.Fatalf("expected valid cached gizmo geometry")
		}
	})
	if allocsGizmo != 0 {
		t.Fatalf("resolveActiveGizmoGeometry allocated %.1f allocs/run, want 0", allocsGizmo)
	}

	// 6. CG/NP readout cache: strictly 0 allocs.
	_ = vp.cachedHonestCGAndNP()
	allocsCGNP := testing.AllocsPerRun(100, func() {
		_ = vp.cachedHonestCGAndNP()
	})
	if allocsCGNP != 0 {
		t.Fatalf("cachedHonestCGAndNP allocated %.1f allocs/run, want 0", allocsCGNP)
	}
}

func TestViewportPerf_QuadCADPerPaneCacheInvalidation(t *testing.T) {
	ctrl, vp, th := newTestViewportPerf(t)
	mock := &countingMockBackend{}
	if err := vp.SetViewportBackend(mock, "mock"); err != nil {
		t.Fatalf("SetViewportBackend: %v", err)
	}
	ctrl.SetViewportLayoutMode(app.ViewModeQuadCAD)
	vp.SetFloatingShellOverlay(true, 0, 0)

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)

	layoutFrame := func(w, h int) int64 {
		before := mock.renderCount.Load()
		gtx := makeBenchContext(&ops, &router, w, h, now)
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
		return mock.renderCount.Load() - before
	}

	// 1. Cold frame renders all 4 panes.
	if got := layoutFrame(1280, 720); got != 4 {
		t.Fatalf("cold QuadCAD frame rendered %d panes, want 4", got)
	}

	// 2. Idle frame renders 0 panes.
	if got := layoutFrame(1280, 720); got != 0 {
		t.Fatalf("idle QuadCAD frame rendered %d panes, want 0", got)
	}

	// 3. Orbiting 1 pane (ISO) renders ONLY that 1 pane; 3 static panes stay cached.
	vp.OrbitQuadPane(QuadPaneIso, 12.0, 4.0)
	if got := layoutFrame(1280, 720); got != 1 {
		t.Fatalf("1-pane orbit rendered %d panes, want 1", got)
	}

	// 4. Resetting 1 pane preset (TOP) renders ONLY that 1 pane.
	vp.ResetQuadPaneCamera(QuadPaneTop)
	if got := layoutFrame(1280, 720); got != 1 {
		t.Fatalf("1-pane reset rendered %d panes, want 1", got)
	}

	// 5. Scene revision bump invalidates all 4 panes.
	ctrl.RebuildScene()
	if got := layoutFrame(1280, 720); got != 4 {
		t.Fatalf("scene rebuild rendered %d panes, want 4", got)
	}

	// 6. Theme toggle invalidates all 4 panes.
	th.ToggleTheme()
	if got := layoutFrame(1280, 720); got != 4 {
		t.Fatalf("theme toggle rendered %d panes, want 4", got)
	}

	// 7. Resize invalidates all 4 panes.
	if got := layoutFrame(1440, 900); got != 4 {
		t.Fatalf("resize rendered %d panes, want 4", got)
	}

	// 8. Section-cut toggle invalidates all 4 panes.
	ctrl.SliceActive = true
	ctrl.SliceX = 2.0
	if got := layoutFrame(1440, 900); got != 4 {
		t.Fatalf("section-cut toggle rendered %d panes, want 4", got)
	}
}

func TestViewportPerf_LazyFrostedBackdropParity(t *testing.T) {
	ctrl, vp, th := newTestViewportPerf(t)
	mock := &countingMockBackend{}
	if err := vp.SetViewportBackend(mock, "mock"); err != nil {
		t.Fatalf("SetViewportBackend: %v", err)
	}
	ctrl.SetViewportLayoutMode(app.ViewModeSingle)
	vp.SetFloatingShellOverlay(true, 0, 0)

	var ops op.Ops
	var router input.Router
	now := time.Unix(1700000000, 0)

	gtx := makeBenchContext(&ops, &router, 640, 360, now)
	vp.Layout(gtx, th)
	router.Frame(gtx.Ops)

	// Frosted blur is lazy: sharp is populated, frosted is materialized on demand.
	sharp, frosted, ver1, sz := vp.CachedBackdropSources()
	if sharp == nil || frosted == nil || ver1 == 0 || sz != image.Pt(640, 360) {
		t.Fatalf("expected valid lazy backdrop sources, got sharp=%v frosted=%v ver=%d sz=%v", sharp != nil, frosted != nil, ver1, sz)
	}

	// Orbiting advances version and lazily refreshes frosted on next CachedBackdropSources call.
	ctrl.Camera.Orbit(0.1, 0.05)
	gtx = makeBenchContext(&ops, &router, 640, 360, now.Add(16*time.Millisecond))
	vp.Layout(gtx, th)
	router.Frame(gtx.Ops)

	_, frosted2, ver2, _ := vp.CachedBackdropSources()
	if frosted2 == nil || ver2 <= ver1 {
		t.Fatalf("expected updated lazy frosted backdrop after orbit: ver1=%d ver2=%d", ver1, ver2)
	}
}

func TestViewportPerf_OverlayCacheInvalidation(t *testing.T) {
	ctrl, vp, _ := newTestViewportPerf(t)

	// 1. Point handles cache invalidates when external provider is registered/cleared.
	baseCount := len(vp.collectViewportPointHandles())
	RegisterViewportPointHandles(vp, func(_ *app.Controller) []ViewportPointHandle {
		return []ViewportPointHandle{{ID: "thrust:0", Kind: "thrust", Label: "T", Position: math3d.Vec3{X: 1}}}
	})
	if got := len(vp.collectViewportPointHandles()); got != baseCount+1 {
		t.Fatalf("expected point handles count %d after register, got %d", baseCount+1, got)
	}
	ClearViewportPointHandles(vp)
	if got := len(vp.collectViewportPointHandles()); got != baseCount {
		t.Fatalf("expected point handles count %d after clear, got %d", baseCount, got)
	}

	// 2. Gizmo geometry cache invalidates on selection change.
	ctrl.SetSelection(1, "", false)
	g1 := vp.resolveActiveGizmoGeometry(ctrl.Camera, 1280, 720)
	ctrl.SetSelection(2, "", false)
	g2 := vp.resolveActiveGizmoGeometry(ctrl.Camera, 1280, 720)
	if !g1.valid || !g2.valid {
		t.Fatalf("expected valid gizmo geometries for comp 1 and comp 2")
	}
	if g1.origin == g2.origin {
		t.Fatalf("expected gizmo origin to update when selection changes from comp 1 to comp 2 (%+v)", g1.origin)
	}
}
