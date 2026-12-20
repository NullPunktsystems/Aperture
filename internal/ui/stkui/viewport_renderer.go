package stkui

import (
	"image"
	"math"
	"os"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

type vpCacheKey struct {
	sceneVersion    uint64
	cam             camera.State
	shading         swrast.ShadingMode
	viewportShading gpuvk.ViewportShadingMode
	showMarkers     bool
	physW           int
	physH           int
	dark            bool
}

// viewportEngine owns the headless Vulkan 4x MSAA renderer (with swrast
// fallback) and pure-Go pointer/scroll camera interaction state. It imports
// ONLY santokki/stk (zero raw santokki/gpu, op, layout, or io imports).
type viewportEngine struct {
	mu      sync.Mutex
	ctrl    *uiapp.Controller
	vk      *gpuvk.Renderer
	vkTried bool
	vkImg   *image.RGBA
	fb      *swrast.Framebuffer

	cacheValid bool
	cacheKey   vpCacheKey
	frameVer   uint64
	lastDMABUF *stk.DMABUFDesc

	dragging       bool
	panning        bool
	lastX          float32
	lastY          float32
	lastScrollTime time.Time

	lastFrameAt time.Time
	smoothedFPS float64
}

func newViewportEngine(ctrl *uiapp.Controller) *viewportEngine {
	return &viewportEngine{ctrl: ctrl}
}

func (e *viewportEngine) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.vk != nil {
		_ = e.vk.Close()
		e.vk = nil
	}
}

func (e *viewportEngine) ensureVulkanLocked() {
	if e.vkTried {
		return
	}
	e.vkTried = true
	if r, err := gpuvk.New(); err == nil && r != nil {
		e.vk = r
		if e.ctrl != nil {
			e.ctrl.RenderBackendLabel = e.ctrl.FormatRenderBackendLabel(r.StatusLabel())
		}
	}
}

func (e *viewportEngine) onPointer(a *stk.App, ev stk.PointerEvent) {
	if e == nil || e.ctrl == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	switch ev.Kind {
	case stk.PointerPress:
		e.lastX = ev.X
		e.lastY = ev.Y
		if ev.Buttons.Contain(stk.ButtonSecondary) || ev.Buttons.Contain(stk.ButtonTertiary) || ev.Modifiers.Contain(stk.ModShift) {
			e.panning = true
			e.dragging = false
		} else {
			e.dragging = true
			e.panning = false
		}
	case stk.PointerDrag:
		dx := float64(ev.X - e.lastX)
		dy := float64(ev.Y - e.lastY)
		e.lastX = ev.X
		e.lastY = ev.Y
		if ev.PhysW > 0 && ev.PhysH > 0 {
			if e.panning {
				e.ctrl.Camera.Pan(dx/float64(ev.PhysW), dy/float64(ev.PhysH))
				e.ctrl.MarkDirty(uiapp.DirtyCamera)
				if a != nil {
					a.Invalidate()
				}
			} else if e.dragging {
				e.ctrl.Camera.Orbit(-dx*0.0065, dy*0.0065)
				e.ctrl.MarkDirty(uiapp.DirtyCamera)
				if a != nil {
					a.Invalidate()
				}
			}
		}
	case stk.PointerRelease, stk.PointerCancel:
		e.dragging = false
		e.panning = false
		if a != nil {
			a.Invalidate()
		}
	}
}

func (e *viewportEngine) onScroll(a *stk.App, ev stk.ScrollEvent) {
	if e == nil || e.ctrl == nil || ev.DY == 0 {
		return
	}
	e.mu.Lock()
	e.lastScrollTime = time.Now()
	factor := math.Exp(float64(ev.DY) * 0.0018)
	if factor < 0.25 {
		factor = 0.25
	} else if factor > 4.0 {
		factor = 4.0
	}
	if ev.PhysW > 0 && ev.PhysH > 0 {
		ndcX := (2.0*float64(ev.X)/float64(ev.PhysW) - 1.0) - e.ctrl.Camera.OffsetX
		ndcY := 1.0 - 2.0*float64(ev.Y)/float64(ev.PhysH)
		aspect := float64(ev.PhysW) / float64(ev.PhysH)
		e.ctrl.Camera.ZoomAtCursor(ndcX, ndcY, factor, aspect)
	} else {
		e.ctrl.Camera.Zoom(factor)
	}
	e.ctrl.MarkDirty(uiapp.DirtyCamera)
	e.mu.Unlock()
	if a != nil {
		a.Invalidate()
	}
}

func (e *viewportEngine) render(physW, physH int, dark bool) (stk.ViewportFrame, float64) {
	if e == nil || e.ctrl == nil || physW < 8 || physH < 8 {
		return stk.ViewportFrame{}, 0
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	now := time.Now()
	if !e.lastFrameAt.IsZero() {
		dt := now.Sub(e.lastFrameAt)
		if dt > 100*time.Microsecond && dt <= 500*time.Millisecond {
			inst := 1.0 / dt.Seconds()
			if e.smoothedFPS <= 0 {
				e.smoothedFPS = inst
			} else {
				e.smoothedFPS = e.smoothedFPS*0.85 + inst*0.15
			}
		} else if dt > 500*time.Millisecond {
			e.smoothedFPS = 0
		}
	}
	e.lastFrameAt = now

	e.ensureVulkanLocked()
	scrollActive := !e.lastScrollTime.IsZero() && now.Sub(e.lastScrollTime) < 200*time.Millisecond
	interactive := e.dragging || e.panning || scrollActive || e.ctrl.Animating || e.ctrl.LiveFlyActive

	renderScene := e.ctrl.SceneWithFocus(e.ctrl.Scene())
	if renderScene == nil {
		return stk.ViewportFrame{}, e.smoothedFPS
	}

	key := vpCacheKey{
		sceneVersion:    e.ctrl.SceneVersion(),
		cam:             e.ctrl.Camera,
		shading:         e.ctrl.Shading,
		viewportShading: e.ctrl.ViewportShading,
		showMarkers:     e.ctrl.CGNPOverlayVisible(),
		physW:           physW,
		physH:           physH,
		dark:            dark,
	}

	needRender := !e.cacheValid || e.cacheKey != key || (e.vk != nil && e.vkImg == nil) || (e.vk == nil && e.fb == nil)
	if needRender {
		opts := swrast.Options{
			Width:        physW,
			Height:       physH,
			Camera:       e.ctrl.Camera,
			Shading:      e.ctrl.Shading,
			ColormapName: e.ctrl.Colormap,
			ShowColorbar: e.ctrl.Shading == swrast.ShadingColormap,
			ShowMarkers:  e.ctrl.CGNPOverlayVisible(),
			ShowTriad:    e.ctrl.LiveFlyActive,
			DarkTheme:    dark,
			SSAA2x:       e.vk == nil && !interactive,
			FXAA:         e.vk == nil && interactive,
		}

		e.lastDMABUF = nil
		usedDMABUF := false
		if e.vk != nil {
			e.vk.SetViewportShadingMode(e.ctrl.ViewportShading)
			// 200+ FPS zero-copy DMABUF fast path on Wayland during orbit/pan/zoom
			// (0 CPU readback, 0 memcpy, 0 glTexImage2D upload).
			if interactive && e.vkImg != nil &&
				e.vkImg.Bounds().Dx() == physW && e.vkImg.Bounds().Dy() == physH &&
				os.Getenv("WAYLAND_DISPLAY") != "" {
				if _, err := e.vk.RenderGPU(renderScene, opts, e.ctrl.GeomVersion()); err == nil {
					if dm, ok := e.vk.ExportDMABUF(); ok && dm.Valid() {
						e.lastDMABUF = &stk.DMABUFDesc{
							FD:        dm.FD,
							Width:     dm.Width,
							Height:    dm.Height,
							Stride:    dm.Stride,
							Offset:    int(dm.Offset),
							FourCC:    dm.FourCC,
							Modifier:  dm.Modifier,
							SRGB:      true,
							ResizeGen: dm.ResizeGen,
						}
						usedDMABUF = true
					}
				}
			}
			if !usedDMABUF {
				if img, err := e.vk.Render(e.vkImg, renderScene, opts, e.ctrl.GeomVersion()); err == nil {
					e.vkImg = img
					if os.Getenv("WAYLAND_DISPLAY") != "" {
						if dm, ok := e.vk.ExportDMABUF(); ok && dm.Valid() {
							e.lastDMABUF = &stk.DMABUFDesc{
								FD:        dm.FD,
								Width:     dm.Width,
								Height:    dm.Height,
								Stride:    dm.Stride,
								Offset:    int(dm.Offset),
								FourCC:    dm.FourCC,
								Modifier:  dm.Modifier,
								SRGB:      true,
								ResizeGen: dm.ResizeGen,
							}
						}
					}
				} else {
					_ = e.vk.Close()
					e.vk = nil
				}
			}
		}
		if e.vk == nil {
			if e.fb == nil || e.fb.Width != physW || e.fb.Height != physH {
				e.fb = swrast.NewFramebuffer(physW, physH)
			}
			swrast.Render(e.fb, renderScene, opts)
			e.vkImg = e.fb.Image
		}

		e.cacheKey = key
		e.cacheValid = true
		e.frameVer++
	}

	return stk.ViewportFrame{
		DMABUF:  e.lastDMABUF,
		Image:   e.vkImg,
		Version: e.frameVer,
	}, e.smoothedFPS
}
