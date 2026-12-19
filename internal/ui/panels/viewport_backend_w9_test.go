package panels

import (
	"errors"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpu_d3d11"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpu_metal"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type spyViewportBackend struct {
	mu             sync.Mutex
	label          string
	fallback       bool
	shading        gpuvk.ViewportShadingMode
	renderErr      error
	renderCalls    atomic.Int32
	darkRenders    atomic.Int32
	lightRenders   atomic.Int32
	pickAtCalls    atomic.Int32
	pickRectCalls  atomic.Int32
	closeCalls     atomic.Int32
	ptResetCalls   atomic.Int32
	ptSampleCalls  atomic.Int32
	shadingSetCnt  atomic.Int32
	closed         atomic.Bool
	pickCompID     uint32
	pickPanelID    uint32
}

func (s *spyViewportBackend) DeviceName() string  { return "SpyGPU" }
func (s *spyViewportBackend) DriverInfo() string  { return "SpyDriver 1.0" }
func (s *spyViewportBackend) StatusLabel() string { return s.label }
func (s *spyViewportBackend) IsFallback() bool    { return s.fallback }

func (s *spyViewportBackend) PathTraceSampleCount() int {
	s.ptSampleCalls.Add(1)
	return int(s.renderCalls.Load())
}

func (s *spyViewportBackend) ResetPathTraceAccum() {
	s.ptResetCalls.Add(1)
}

func (s *spyViewportBackend) SetViewportShadingMode(mode gpuvk.ViewportShadingMode) {
	s.mu.Lock()
	s.shading = mode
	s.mu.Unlock()
	s.shadingSetCnt.Add(1)
}

func (s *spyViewportBackend) ViewportShadingMode() gpuvk.ViewportShadingMode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shading
}

func (s *spyViewportBackend) Render(dst *image.RGBA, _ *scene.Scene, opts swrast.Options, _ uint64) (*image.RGBA, error) {
	s.renderCalls.Add(1)
	if opts.DarkTheme {
		s.darkRenders.Add(1)
	} else {
		s.lightRenders.Add(1)
	}
	if s.renderErr != nil {
		return nil, s.renderErr
	}
	w, h := opts.Width, opts.Height
	if w < 1 {
		w = 16
	}
	if h < 1 {
		h = 16
	}
	img := dst
	if img == nil || img.Bounds().Dx() != w || img.Bounds().Dy() != h {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	fill := uint8(0x18)
	if !opts.DarkTheme {
		fill = 0xE8
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = fill
		img.Pix[i+1] = fill
		img.Pix[i+2] = fill
		img.Pix[i+3] = 0xFF
	}
	return img, nil
}

func (s *spyViewportBackend) PickAt(_, _ int) (uint32, uint32) {
	s.pickAtCalls.Add(1)
	return s.pickCompID, s.pickPanelID
}

func (s *spyViewportBackend) PickRect(x0, y0, x1, y1 int) ([]uint32, int, int) {
	s.pickRectCalls.Add(1)
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	rw := x1 - x0 + 1
	rh := y1 - y0 + 1
	if rw < 1 || rh < 1 {
		return nil, 0, 0
	}
	out := make([]uint32, rw*rh)
	enc := pick.EncodePickID(s.pickCompID, s.pickPanelID)
	for i := range out {
		out[i] = enc
	}
	return out, rw, rh
}

func (s *spyViewportBackend) Close() error {
	s.closeCalls.Add(1)
	s.closed.Store(true)
	return nil
}

func TestResolveViewportBackend_CrossOSAndFallbackDeterminism(t *testing.T) {
	hwFactory := ViewportBackendFactory{
		NewVulkan: func() (ViewportBackend, error) {
			return &spyViewportBackend{label: "Vulkan: RX 9060 XT (4x MSAA)", fallback: false}, nil
		},
		NewMetal: func() (ViewportBackend, error) {
			return gpu_metal.NewWithOptions(gpu_metal.BackendOptions{
				AllowSoftwareFallback:    true,
				PreferredMSAA:            4,
				SimulatedHardwareForTest: true,
			})
		},
		NewD3D11: func() (ViewportBackend, error) {
			return gpu_d3d11.NewWithOptions(gpu_d3d11.BackendOptions{
				AllowSoftwareFallback:    true,
				PreferredMSAA:            4,
				SimulatedHardwareForTest: true,
			})
		},
	}

	fallbackFactory := ViewportBackendFactory{
		NewVulkan: func() (ViewportBackend, error) {
			return nil, gpuvk.ErrUnavailable
		},
		NewMetal: func() (ViewportBackend, error) {
			return gpu_metal.NewWithFallback()
		},
		NewD3D11: func() (ViewportBackend, error) {
			return gpu_d3d11.NewWithFallback()
		},
	}

	cases := []struct {
		name        string
		goos        string
		override    string
		factory     ViewportBackendFactory
		wantID      string
		wantNil     bool
		wantHW      bool
		wantFall    bool
		wantLabelSub string
	}{
		{
			name:         "Linux_VulkanHardware",
			goos:         "linux",
			factory:      hwFactory,
			wantID:       ViewportBackendVulkan,
			wantHW:       true,
			wantFall:     false,
			wantLabelSub: "Vulkan:",
		},
		{
			name:         "Darwin_MetalHardware",
			goos:         "darwin",
			factory:      hwFactory,
			wantID:       ViewportBackendMetal,
			wantHW:       true,
			wantFall:     false,
			wantLabelSub: "Metal 4x MSAA",
		},
		{
			name:         "Windows_D3D11Hardware",
			goos:         "windows",
			factory:      hwFactory,
			wantID:       ViewportBackendD3D11,
			wantHW:       true,
			wantFall:     false,
			wantLabelSub: "D3D11 4x MSAA",
		},
		{
			name:         "Linux_VulkanUnavailable_SWRastFallback",
			goos:         "linux",
			factory:      fallbackFactory,
			wantID:       ViewportBackendSWRast,
			wantNil:      true,
			wantHW:       false,
			wantFall:     true,
			wantLabelSub: "CPU: swrast",
		},
		{
			name:         "Darwin_MetalNewWithFallback",
			goos:         "darwin",
			factory:      fallbackFactory,
			wantID:       ViewportBackendMetal,
			wantNil:      false,
			wantHW:       false,
			wantFall:     true,
			wantLabelSub: "Metal -> swrast fallback",
		},
		{
			name:         "Windows_D3D11NewWithFallback",
			goos:         "windows",
			factory:      fallbackFactory,
			wantID:       ViewportBackendD3D11,
			wantNil:      false,
			wantHW:       false,
			wantFall:     true,
			wantLabelSub: "D3D11 -> swrast fallback",
		},
		{
			name:         "Override_SWRastOnDarwin",
			goos:         "darwin",
			override:     "swrast",
			factory:      hwFactory,
			wantID:       ViewportBackendSWRast,
			wantNil:      true,
			wantHW:       false,
			wantFall:     false,
			wantLabelSub: "CPU: swrast",
		},
		{
			name:         "CrossOS_MetalOnLinux_Fallback",
			goos:         "linux",
			override:     "metal",
			factory:      hwFactory,
			wantID:       ViewportBackendSWRast,
			wantNil:      true,
			wantHW:       false,
			wantFall:     true,
			wantLabelSub: "CPU: swrast",
		},
		{
			name:         "CrossOS_D3D11OnDarwin_Fallback",
			goos:         "darwin",
			override:     "d3d11",
			factory:      hwFactory,
			wantID:       ViewportBackendSWRast,
			wantNil:      true,
			wantHW:       false,
			wantFall:     true,
			wantLabelSub: "CPU: swrast",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ResolveViewportBackend(tc.goos, tc.override, tc.factory)
			if res.Renderer != nil {
				defer func() { _ = res.Renderer.Close() }()
			}
			if res.BackendID != tc.wantID {
				t.Fatalf("BackendID = %q, want %q", res.BackendID, tc.wantID)
			}
			if (res.Renderer == nil) != tc.wantNil {
				t.Fatalf("Renderer nil = %v, want %v", res.Renderer == nil, tc.wantNil)
			}
			if res.HardwareAccelerated != tc.wantHW {
				t.Fatalf("HardwareAccelerated = %v, want %v", res.HardwareAccelerated, tc.wantHW)
			}
			if res.IsFallback != tc.wantFall {
				t.Fatalf("IsFallback = %v, want %v", res.IsFallback, tc.wantFall)
			}
			if !strings.Contains(res.StatusLabel, tc.wantLabelSub) {
				t.Fatalf("StatusLabel = %q, want substring %q", res.StatusLabel, tc.wantLabelSub)
			}
		})
	}
}

func TestViewportPanel_RealMetalAndD3D11_RenderPickAndTheme(t *testing.T) {
	backends := []struct {
		name      string
		id        string
		makeFn    func() (ViewportBackend, error)
		wantLabel string
	}{
		{
			name:      "Metal_NewWithFallback",
			id:        ViewportBackendMetal,
			makeFn:    func() (ViewportBackend, error) { return gpu_metal.NewWithFallback() },
			wantLabel: "Metal",
		},
		{
			name:      "D3D11_NewWithFallback",
			id:        ViewportBackendD3D11,
			makeFn:    func() (ViewportBackend, error) { return gpu_d3d11.NewWithFallback() },
			wantLabel: "D3D11",
		},
	}

	for _, bc := range backends {
		t.Run(bc.name, func(t *testing.T) {
			ctrl := newTestQuadAircraftController(t)
			vp := newViewportPanel(ctrl)
			defer func() {
				if err := vp.Close(); err != nil {
					t.Errorf("Close: %v", err)
				}
			}()

			r, err := bc.makeFn()
			if err != nil {
				t.Fatalf("make backend: %v", err)
			}
			if err := vp.SetViewportBackend(r, bc.id); err != nil {
				t.Fatalf("SetViewportBackend: %v", err)
			}
			if got := vp.ActiveBackendID(); got != bc.id {
				t.Fatalf("ActiveBackendID = %q, want %q", got, bc.id)
			}
			if !strings.Contains(ctrl.RenderBackendLabel, bc.wantLabel) {
				t.Fatalf("RenderBackendLabel = %q, want substring %q", ctrl.RenderBackendLabel, bc.wantLabel)
			}

			// Render in dark theme and light theme and confirm theme backdrop updates.
			darkImg, _, darkLabel := vp.RenderFrame(160, 120, true)
			if darkImg == nil || darkImg.Bounds().Dx() != 160 || darkImg.Bounds().Dy() != 120 {
				t.Fatalf("unexpected dark image bounds: %v", darkImg)
			}
			if !strings.Contains(darkLabel, bc.wantLabel) {
				t.Fatalf("dark backend label = %q, want %q", darkLabel, bc.wantLabel)
			}
			lightImg, _, _ := vp.RenderFrame(160, 120, false)
			if lightImg == nil || lightImg.Bounds().Dx() != 160 || lightImg.Bounds().Dy() != 120 {
				t.Fatalf("unexpected light image bounds: %v", lightImg)
			}
			// Corner background pixel (2,2) must differ between dark and light themes.
			dOff := 2*darkImg.Stride + 2*4
			lOff := 2*lightImg.Stride + 2*4
			if darkImg.Pix[dOff] == lightImg.Pix[lOff] &&
				darkImg.Pix[dOff+1] == lightImg.Pix[lOff+1] &&
				darkImg.Pix[dOff+2] == lightImg.Pix[lOff+2] {
				t.Fatalf("expected dark/light theme background pixels to differ, both got RGB(%d,%d,%d)",
					darkImg.Pix[dOff], darkImg.Pix[dOff+1], darkImg.Pix[dOff+2])
			}

			// Verify PickAt and PickRect delegate through the active backend.
			pb := viewportPickBuffer{p: vp}
			ids, rw, rh := pb.PickRect(0, 0, 159, 119)
			if rw != 160 || rh != 120 || len(ids) != 160*120 {
				t.Fatalf("PickRect dims = (%d,%d) len=%d, want 160x120", rw, rh, len(ids))
			}
			foundComp := false
			for y := 0; y < rh && !foundComp; y++ {
				for x := 0; x < rw; x++ {
					cid, _ := pick.DecodePickID(ids[y*rw+x])
					if cid != 0 {
						foundComp = true
						atCID := vp.PickAtPixel(x, y)
						if atCID != cid {
							t.Fatalf("PickAtPixel(%d,%d) = %d, want %d from PickRect", x, y, atCID, cid)
						}
						break
					}
				}
			}
			if !foundComp {
				t.Fatalf("expected non-zero component ID in PickRect for %s", bc.name)
			}

			// Verify Gio Layout path (single 3D + Quad CAD) runs cleanly through backend.
			thDark := theme.New()
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(320, 240)),
			}
			vp.Layout(gtx, thDark)

			ctrl.SetViewportLayoutMode(app.ViewModeQuadCAD)
			ops.Reset()
			vp.Layout(gtx, thDark)
		})
	}
}

func TestViewportPanel_BackendDelegation_ThemeErrorFallbackAndCloseLifecycle(t *testing.T) {
	ctrl := newTestQuadAircraftController(t)
	vp := newViewportPanel(ctrl)

	spy := &spyViewportBackend{
		label:       "Metal 4x MSAA",
		fallback:    false,
		pickCompID:  42,
		pickPanelID: 7,
	}
	if err := vp.SetViewportBackend(spy, ViewportBackendMetal); err != nil {
		t.Fatalf("SetViewportBackend: %v", err)
	}

	thDark := theme.New()
	thLight := theme.New()
	thLight.Dark = false

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(240, 180)),
	}
	vp.Layout(gtx, thDark)
	ops.Reset()
	vp.Layout(gtx, thLight)

	if spy.darkRenders.Load() < 1 || spy.lightRenders.Load() < 1 {
		t.Fatalf("expected both dark (%d) and light (%d) renders via unified backend",
			spy.darkRenders.Load(), spy.lightRenders.Load())
	}
	if spy.shadingSetCnt.Load() < 2 {
		t.Fatalf("expected SetViewportShadingMode calls >= 2, got %d", spy.shadingSetCnt.Load())
	}

	cid, pid := vp.pickAt(10, 10)
	if cid != 42 || pid != 7 {
		t.Fatalf("pickAt = (%d,%d), want (42,7)", cid, pid)
	}
	pb := viewportPickBuffer{p: vp}
	rect, rw, rh := pb.PickRect(10, 10, 12, 12)
	if rw != 3 || rh != 3 || len(rect) != 9 {
		t.Fatalf("PickRect = (%d,%d) len=%d, want 3x3", rw, rh, len(rect))
	}
	if spy.pickAtCalls.Load() != 1 || spy.pickRectCalls.Load() != 1 {
		t.Fatalf("pick calls = (at=%d, rect=%d), want (1,1)", spy.pickAtCalls.Load(), spy.pickRectCalls.Load())
	}

	// Verify runtime render error closes the failing backend once and falls back to swrast.
	failSpy := &spyViewportBackend{
		label:     "D3D11 4x MSAA",
		renderErr: errors.New("device lost"),
	}
	if err := vp.SetViewportBackend(failSpy, ViewportBackendD3D11); err != nil {
		t.Fatalf("SetViewportBackend(failSpy): %v", err)
	}
	if spy.closeCalls.Load() != 1 {
		t.Fatalf("previous backend closeCalls = %d, want 1", spy.closeCalls.Load())
	}

	img, _, label := vp.RenderFrame(120, 90, true)
	if img == nil {
		t.Fatal("expected swrast fallback image after backend render error")
	}
	if failSpy.closeCalls.Load() != 1 {
		t.Fatalf("failing backend closeCalls = %d, want 1", failSpy.closeCalls.Load())
	}
	if vp.ActiveBackendID() != ViewportBackendSWRast {
		t.Fatalf("ActiveBackendID after fallback = %q, want swrast", vp.ActiveBackendID())
	}
	if !strings.Contains(label, "swrast") {
		t.Fatalf("label after fallback = %q, want swrast", label)
	}

	// Idempotent Close() must never panic or double-close.
	if err := vp.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := vp.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if failSpy.closeCalls.Load() != 1 {
		t.Fatalf("failing backend closeCalls after double Close = %d, want 1", failSpy.closeCalls.Load())
	}
}

func TestViewportPanel_ConcurrentRenderPickAndClose_Race(t *testing.T) {
	ctrl := newTestQuadAircraftController(t)
	vp := newViewportPanel(ctrl)
	r, err := gpu_d3d11.NewWithFallback()
	if err != nil {
		t.Fatalf("gpu_d3d11.NewWithFallback: %v", err)
	}
	if err := vp.SetViewportBackend(r, ViewportBackendD3D11); err != nil {
		t.Fatalf("SetViewportBackend: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			_, _, _ = vp.RenderFrame(96, 72, id%2 == 0)
			_ = vp.PickAtPixel(48, 36)
			_ = vp.ActiveBackendID()
		}(i)
	}
	wg.Wait()

	if err := vp.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := vp.ActiveBackendID(); got != ViewportBackendSWRast {
		t.Fatalf("ActiveBackendID after Close = %q, want swrast", got)
	}
}
