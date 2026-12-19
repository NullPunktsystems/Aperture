package panels

import (
	"image"
	"math"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newTestQuadAircraftController(t *testing.T) *app.Controller {
	t.Helper()
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{Name: "Quad-Test-GA"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fuselage_main",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2},
						{StationX: 4.0, Width: 1.6, Height: 1.4},
						{StationX: 10.0, Width: 0.5, Height: 0.5},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 3.5, Y: 0.6, Z: 0.1},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.2},
						{SpanY: 6.0, Chord: 1.1},
					},
				},
			},
		},
	}
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	ctrl.SetModel(m)
	return ctrl
}

func TestQuadCADFourPaneCameraIndependence(t *testing.T) {
	ctrl := newTestQuadAircraftController(t)
	vp := newViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	// Snapshot initial cameras for all 4 panes.
	var before [4]camera.State
	for i := 0; i < 4; i++ {
		cam, ok := vp.QuadPaneCamera(i)
		if !ok {
			t.Fatalf("QuadPaneCamera(%d) returned ok=false", i)
		}
		before[i] = cam
	}

	// Orbit pane 0 (ISO perspective) and verify panes 1..3 remain untouched.
	if !vp.OrbitQuadPane(QuadPaneIso, 40, -25) {
		t.Fatal("expected OrbitQuadPane(QuadPaneIso) to succeed")
	}
	if vp.OrbitQuadPane(QuadPaneTop, 40, -25) {
		t.Fatal("expected locked orthographic pane QuadPaneTop to reject orbit")
	}
	afterIso, _ := vp.QuadPaneCamera(QuadPaneIso)
	if afterIso.YawRad == before[QuadPaneIso].YawRad {
		t.Fatal("expected ISO pane yaw to change after orbit")
	}
	for i := 1; i < 4; i++ {
		got, _ := vp.QuadPaneCamera(i)
		if got != before[i] {
			t.Fatalf("pane %d camera mutated when orbiting pane 0", i)
		}
	}

	// Pan pane 1 (TOP ortho) and zoom pane 2 (PORT ortho) independently.
	if !vp.PanQuadPane(QuadPaneTop, 30, 20, 480, 320) {
		t.Fatal("expected PanQuadPane(QuadPaneTop) to succeed")
	}
	if !vp.ZoomQuadPane(QuadPanePort, -120) {
		t.Fatal("expected ZoomQuadPane(QuadPanePort) to succeed")
	}
	topCam, _ := vp.QuadPaneCamera(QuadPaneTop)
	portCam, _ := vp.QuadPaneCamera(QuadPanePort)
	frontCam, _ := vp.QuadPaneCamera(QuadPaneFront)
	if topCam.Target == before[QuadPaneTop].Target {
		t.Fatal("expected TOP pane target to change after pan")
	}
	if portCam.OrthoHalfH == before[QuadPanePort].OrthoHalfH && portCam.Distance == before[QuadPanePort].Distance {
		t.Fatal("expected PORT pane zoom to change after scroll")
	}
	if frontCam != before[QuadPaneFront] {
		t.Fatal("expected FRONT pane camera to remain untouched")
	}

	// Reject non-finite camera updates.
	bad := before[QuadPaneFront]
	bad.Distance = math.NaN()
	if vp.SetQuadPaneCamera(QuadPaneFront, bad) {
		t.Fatal("expected SetQuadPaneCamera to reject NaN distance")
	}

	// Resetting one pane restores only that pane.
	vp.ResetQuadPaneCamera(QuadPaneTop)
	topReset, _ := vp.QuadPaneCamera(QuadPaneTop)
	if topReset.Target != before[QuadPaneTop].Target {
		t.Fatal("expected ResetQuadPaneCamera(QuadPaneTop) to restore initial target")
	}
	isoStillOrbited, _ := vp.QuadPaneCamera(QuadPaneIso)
	if isoStillOrbited.YawRad != afterIso.YawRad {
		t.Fatal("expected ResetQuadPaneCamera(QuadPaneTop) not to reset ISO pane")
	}
}

func TestQuadCADHitTestingAndPickingRoutingPerPane(t *testing.T) {
	ctrl := newTestQuadAircraftController(t)
	vp := newViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	// Use deterministic CPU swrast picking in headless tests.
	vp.renderMu.Lock()
	if vp.vk != nil {
		_ = vp.vk.Close()
		vp.vk = nil
	}
	vp.renderMu.Unlock()

	th := theme.New()
	ctrl.SetViewportLayoutMode(app.ViewModeQuadCAD)

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(960, 640)),
	}
	vp.Layout(gtx, th)

	// Center pixel of each pane should pick a valid aircraft component, while corner (2,2) is background.
	for idx := 0; idx < 4; idx++ {
		pw := vp.ws.quadPanes[idx].lastW
		ph := vp.ws.quadPanes[idx].lastH
		if pw < 100 || ph < 100 {
			t.Fatalf("pane %d rendered with unexpected size %dx%d", idx, pw, ph)
		}
		cidCenter, _, hitAxis := vp.RouteQuadPaneHitTest(idx, f32.Pt(float32(pw/2), float32(ph/2)), pw, ph)
		if cidCenter == 0 || hitAxis != gizmoHitNone {
			t.Fatalf("pane %d center hit test expected aircraft compID > 0, got compID=%d gizmoAxis=%d", idx, cidCenter, hitAxis)
		}
		cidCorner, _, _ := vp.RouteQuadPaneHitTest(idx, f32.Pt(2, 2), pw, ph)
		if cidCorner != 0 {
			t.Fatalf("pane %d corner (2,2) expected empty background (0), got %d", idx, cidCorner)
		}
	}

	// Pan pane 1 far away so its center now hits empty sky, while pane 0 center still hits aircraft.
	vp.PanQuadPane(QuadPaneTop, 5000, 5000, 480, 320)
	vp.ws.quadPanes[QuadPaneTop].cache.fb = nil // force fresh pick render with new pan camera
	cidTopAfterPan, _ := vp.PickQuadPaneAt(QuadPaneTop, vp.ws.quadPanes[QuadPaneTop].lastW/2, vp.ws.quadPanes[QuadPaneTop].lastH/2)
	cidIsoStillHit, _ := vp.PickQuadPaneAt(QuadPaneIso, vp.ws.quadPanes[QuadPaneIso].lastW/2, vp.ws.quadPanes[QuadPaneIso].lastH/2)
	if cidTopAfterPan != 0 {
		t.Fatalf("expected panned TOP pane center to hit empty background, got %d", cidTopAfterPan)
	}
	if cidIsoStillHit == 0 {
		t.Fatal("expected ISO pane center to still pick aircraft after TOP pane panned away")
	}
}

func TestQuadCADMaximizeAndRestoreToggle(t *testing.T) {
	ctrl := newTestQuadAircraftController(t)
	vp := newViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()
	th := theme.New()
	ctrl.SetViewportLayoutMode(app.ViewModeQuadCAD)

	if got := vp.MaximizedQuadPane(); got != -1 {
		t.Fatalf("expected initial MaximizedQuadPane == -1, got %d", got)
	}
	if got := vp.ToggleQuadPaneMaximize(QuadPanePort); got != QuadPanePort {
		t.Fatalf("expected maximized pane %d, got %d", QuadPanePort, got)
	}
	if vp.ActiveQuadPane() != QuadPanePort {
		t.Fatalf("expected ActiveQuadPane == %d after maximize, got %d", QuadPanePort, vp.ActiveQuadPane())
	}

	// Render maximized layout and verify it fills the full workspace width.
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(960, 640)),
	}
	vp.Layout(gtx, th)
	if vp.ws.quadPanes[QuadPanePort].lastW != 960 {
		t.Fatalf("expected maximized PORT pane width 960, got %d", vp.ws.quadPanes[QuadPanePort].lastW)
	}

	// Toggling the same pane restores the 4-pane grid.
	if got := vp.ToggleQuadPaneMaximize(QuadPanePort); got != -1 {
		t.Fatalf("expected restore to -1, got %d", got)
	}
	ops.Reset()
	vp.Layout(gtx, th)
	if vp.ws.quadPanes[QuadPanePort].lastW >= 960 {
		t.Fatalf("expected restored PORT pane width < 960, got %d", vp.ws.quadPanes[QuadPanePort].lastW)
	}
}

type mockStudioVKDevice struct {
	mu          sync.Mutex
	renderCalls atomic.Int32
	closeCalls  atomic.Int32
	ptSamples   atomic.Int32
}

func (m *mockStudioVKDevice) Render(dst *image.RGBA, _ *scene.Scene, opts swrast.Options, _ uint64) (*image.RGBA, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.renderCalls.Add(1)
	if opts.Shading == swrast.ShadingPathTrace {
		m.ptSamples.Add(1)
	}
	if dst == nil || dst.Bounds().Dx() != opts.Width || dst.Bounds().Dy() != opts.Height {
		return image.NewRGBA(image.Rect(0, 0, max(1, opts.Width), max(1, opts.Height))), nil
	}
	return dst, nil
}

func (m *mockStudioVKDevice) SetViewportShadingMode(_ gpuvk.ViewportShadingMode) {}
func (m *mockStudioVKDevice) PathTraceSampleCount() int                          { return int(m.ptSamples.Load()) }
func (m *mockStudioVKDevice) ResetPathTraceAccum()                               { m.ptSamples.Store(0) }
func (m *mockStudioVKDevice) Close() error {
	m.closeCalls.Add(1)
	return nil
}

func TestRenderStudioSharedVulkanDeviceLifecycle(t *testing.T) {
	ctrl := newTestQuadAircraftController(t)
	th := theme.New()

	var initCalls atomic.Int32
	mockDev := &mockStudioVKDevice{}
	pool := NewSharedVulkanPool(func() (StudioVulkanDevice, error) {
		initCalls.Add(1)
		return mockDev, nil
	})

	p1 := NewRenderStudioPanel(ctrl)
	p2 := NewRenderStudioPanel(ctrl)
	p1.AttachSharedDevicePool(pool)
	p2.AttachSharedDevicePool(pool)

	// Concurrently render both panels using the shared Vulkan pool under -race
	// (each goroutine uses its own theme.New() because Gio text.Shaper is single-threaded).
	var wg sync.WaitGroup
	for _, panel := range []*RenderStudioPanel{p1, p2} {
		wg.Add(1)
		go func(sp *RenderStudioPanel) {
			defer wg.Done()
			localTh := theme.New()
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(640, 400)),
			}
			sp.Layout(gtx, localTh)
		}(panel)
	}
	wg.Wait()

	if initCalls.Load() != 1 {
		t.Fatalf("expected shared Vulkan device to initialize exactly once, got %d", initCalls.Load())
	}
	if pool.RefCount() != 2 {
		t.Fatalf("expected pool refcount 2, got %d", pool.RefCount())
	}
	if mockDev.renderCalls.Load() < 2 {
		t.Fatalf("expected >= 2 renders through shared device, got %d", mockDev.renderCalls.Load())
	}

	// Closing first panel keeps device alive.
	if err := p1.Close(); err != nil {
		t.Fatalf("p1.Close: %v", err)
	}
	if mockDev.closeCalls.Load() != 0 || pool.RefCount() != 1 {
		t.Fatalf("expected device still open after p1.Close: closeCalls=%d refs=%d", mockDev.closeCalls.Load(), pool.RefCount())
	}
	// Double-closing p1 must be an idempotent no-op.
	_ = p1.Close()
	if pool.RefCount() != 1 {
		t.Fatalf("expected double Close on p1 to be idempotent, refs=%d", pool.RefCount())
	}

	// Closing second panel closes the shared device exactly once.
	if err := p2.Close(); err != nil {
		t.Fatalf("p2.Close: %v", err)
	}
	if mockDev.closeCalls.Load() != 1 || pool.RefCount() != 0 || pool.HasDevice() {
		t.Fatalf("expected single close on final release: closeCalls=%d refs=%d hasDev=%v",
			mockDev.closeCalls.Load(), pool.RefCount(), pool.HasDevice())
	}

	// External shared pool (e.g. owned by ViewportPanel) must NEVER close the foreign device.
	extDev := &mockStudioVKDevice{}
	var extMu sync.Mutex
	extPool := NewExternalSharedVulkanPool(extDev, &extMu)
	p3 := NewRenderStudioPanel(ctrl)
	p3.AttachSharedDevicePool(extPool)
	var ops op.Ops
	p3.Layout(layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(640, 400)),
	}, th)
	_ = p3.Close()
	if extDev.closeCalls.Load() != 0 {
		t.Fatalf("expected external shared Vulkan device never to be closed by Studio, got %d closes", extDev.closeCalls.Load())
	}
}

func TestRenderStudioControlsAndInlineCyclesOverlay(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	evalgate.SetStatus(makeSignedProStatusForPanelsTest(t))

	ctrl := newTestQuadAircraftController(t)
	th := theme.New()
	studio := NewRenderStudioPanel(ctrl)
	studio.AttachSharedDevicePool(NewSharedVulkanPool(func() (StudioVulkanDevice, error) {
		return &mockStudioVKDevice{}, nil
	}))
	defer func() { _ = studio.Close() }()

	if !studio.SetStudioResolution(3840, 2160) {
		t.Fatal("expected 4K resolution to be accepted")
	}
	if w, h := studio.StudioResolution(); w != 3840 || h != 2160 {
		t.Fatalf("unexpected StudioResolution: %dx%d", w, h)
	}
	if studio.SetStudioResolution(100, 100) {
		t.Fatal("expected out-of-range resolution to be rejected")
	}
	if !studio.SetStudioSamples(128) || studio.StudioSamples() != 128 {
		t.Fatalf("expected StudioSamples == 128, got %d", studio.StudioSamples())
	}
	studio.SetStudioPreset(cycles.PresetHangarDaylight)
	if studio.StudioPreset() != cycles.PresetHangarDaylight {
		t.Fatalf("expected PresetHangarDaylight, got %s", studio.StudioPreset())
	}

	cam := camera.DefaultIso()
	cam.YawRad = 0.75
	if !studio.SetStudioCamera(cam) || studio.StudioCamera().YawRad != 0.75 {
		t.Fatal("expected SetStudioCamera to persist valid camera")
	}
	badCam := cam
	badCam.PitchRad = math.NaN()
	if studio.SetStudioCamera(badCam) {
		t.Fatal("expected SetStudioCamera to reject NaN PitchRad")
	}

	// Open inline Cycles overlay and render Studio layout cleanly.
	ctrl.OpenCyclesOverlay()
	var ops op.Ops
	dims := studio.Layout(layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(960, 600)),
	}, th)
	if dims.Size.X != 960 || dims.Size.Y != 600 {
		t.Fatalf("unexpected Studio layout size with inline Cycles overlay: %v", dims.Size)
	}
	studio.CancelCyclesRender()
	ctrl.CloseCyclesOverlay()
}
