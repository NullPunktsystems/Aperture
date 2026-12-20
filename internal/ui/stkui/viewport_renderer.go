package stkui

import (
	"image"
	"image/draw"
	"math"
	"os"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

type vpCacheKey struct {
	sceneVersion    uint64
	cam             camera.State
	shading         swrast.ShadingMode
	viewportShading gpuvk.ViewportShadingMode
	layoutMode      uiapp.ViewportLayoutMode
	showMarkers     bool
	showGizmo       bool
	physW           int
	physH           int
	dark            bool
}

// viewportEngine owns the headless Vulkan 4x MSAA renderer (with swrast
// fallback), 4-pane Quad CAD compositor, and pure-Go pointer/scroll camera
// interaction state. It imports ONLY santokki/stk.
type viewportEngine struct {
	mu      sync.Mutex
	ctrl    *uiapp.Controller
	vk      *gpuvk.Renderer
	vkTried bool
	vkImg   *image.RGBA
	quadImg *image.RGBA
	quadBuf [4]*image.RGBA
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

	fpsWindowStart time.Time
	fpsWindowCount int
	displayFPS     float64
	renderMsEMA    float64
	onRightClick   func(x, y float32)
	onPartPicked   func(compID uint32)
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
	case stk.PointerPrimaryClick:
		compID := e.pickAtLocked(int(ev.X), int(ev.Y))
		if compID > 0 {
			e.ctrl.SelectedComp = compID
			e.ctrl.SelectedHardwareID = ""
			e.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			if e.onPartPicked != nil {
				e.onPartPicked(compID)
			}
			if a != nil {
				a.Invalidate()
			}
		}
	case stk.PointerSecondaryClick:
		if e.onRightClick != nil {
			e.onRightClick(ev.X, ev.Y)
		}
		if a != nil {
			a.Invalidate()
		}
	case stk.PointerPress:
		e.lastX = ev.X
		e.lastY = ev.Y
		if ev.Action == stk.CADPan || ev.Buttons.Contain(stk.ButtonTertiary) || (ev.Buttons.Contain(stk.ButtonPrimary) && ev.Modifiers.Contain(stk.ModShift)) {
			e.panning = true
			e.dragging = false
		} else if ev.Action == stk.CADOrbit || ev.Buttons.Contain(stk.ButtonPrimary) {
			e.dragging = true
			e.panning = false
		}
	case stk.PointerDrag:
		dx := float64(ev.X - e.lastX)
		dy := float64(ev.Y - e.lastY)
		e.lastX = ev.X
		e.lastY = ev.Y
		if ev.PhysW > 0 && ev.PhysH > 0 {
			if ev.Action == stk.CADPan || e.panning {
				e.ctrl.Camera.Pan(dx/float64(ev.PhysW), dy/float64(ev.PhysH))
				e.ctrl.MarkDirty(uiapp.DirtyCamera)
				if a != nil {
					a.Invalidate()
				}
			} else if ev.Action == stk.CADOrbit || e.dragging {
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

func (e *viewportEngine) pickAtLocked(x, y int) uint32 {
	if e.vk != nil {
		if cid, _ := e.vk.PickAt(x, y); cid > 0 {
			return cid
		}
	}
	if e.fb != nil {
		if cid, _ := e.fb.PickAt(x, y); cid > 0 {
			return cid
		}
	}
	return 0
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

func (e *viewportEngine) renderQuadLocked(renderScene *scene.Scene, baseOpts swrast.Options, physW, physH int, dark bool) *image.RGBA {
	halfW := max(8, physW/2)
	halfH := max(8, physH/2)
	if e.quadImg == nil || e.quadImg.Bounds().Dx() != physW || e.quadImg.Bounds().Dy() != physH {
		e.quadImg = image.NewRGBA(image.Rect(0, 0, physW, physH))
	}

	type quadPane struct {
		dst    image.Rectangle
		preset camera.Preset
		ortho  bool
	}
	panes := [4]quadPane{
		{dst: image.Rect(0, 0, halfW, halfH), preset: camera.PresetTop, ortho: true},
		{dst: image.Rect(halfW, 0, physW, halfH), preset: camera.PresetIso, ortho: false},
		{dst: image.Rect(0, halfH, halfW, physH), preset: camera.PresetFront, ortho: true},
		{dst: image.Rect(halfW, halfH, physW, physH), preset: camera.PresetRight, ortho: true},
	}

	for i, pane := range panes {
		pw := max(8, pane.dst.Dx())
		ph := max(8, pane.dst.Dy())
		cam := e.ctrl.Camera
		cam.OffsetX = 0
		cam.OffsetY = 0
		if pane.ortho {
			cam.Snap(pane.preset)
			cam.Proj = camera.Orthographic
			if cam.OrthoHalfH <= 0 {
				cam.OrthoHalfH = math.Max(2.0, cam.Distance*0.35)
			}
		} else {
			cam.Proj = camera.Perspective
		}

		opts := baseOpts
		opts.Width = pw
		opts.Height = ph
		opts.Camera = cam

		var paneImg *image.RGBA
		if e.vk != nil {
			e.vk.SetViewportShadingMode(e.ctrl.ViewportShading)
			if img, err := e.vk.Render(e.quadBuf[i], renderScene, opts, e.ctrl.GeomVersion()); err == nil {
				e.quadBuf[i] = img
				paneImg = img
			}
		}
		if paneImg == nil {
			if e.fb == nil || e.fb.Width != pw || e.fb.Height != ph {
				e.fb = swrast.NewFramebuffer(pw, ph)
			}
			swrast.Render(e.fb, renderScene, opts)
			paneImg = e.fb.Image
		}
		draw.Draw(e.quadImg, pane.dst, paneImg, image.Point{}, draw.Src)
	}

	// Draw crisp 1px crosshair dividers separating the 4 CAD orthographic/3D panes.
	var r, g, b uint8 = 64, 72, 86
	if !dark {
		r, g, b = 178, 174, 166
	}
	for y := 0; y < physH; y++ {
		off := e.quadImg.PixOffset(halfW, y)
		e.quadImg.Pix[off+0] = r
		e.quadImg.Pix[off+1] = g
		e.quadImg.Pix[off+2] = b
		e.quadImg.Pix[off+3] = 255
	}
	for x := 0; x < physW; x++ {
		off := e.quadImg.PixOffset(x, halfH)
		e.quadImg.Pix[off+0] = r
		e.quadImg.Pix[off+1] = g
		e.quadImg.Pix[off+2] = b
		e.quadImg.Pix[off+3] = 255
	}
	return e.quadImg
}

func (e *viewportEngine) render(physW, physH int, dark bool) (stk.ViewportFrame, float64, float64) {
	if e == nil || e.ctrl == nil || physW < 8 || physH < 8 {
		return stk.ViewportFrame{}, 0, 0
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	now := time.Now()
	if e.fpsWindowStart.IsZero() {
		e.fpsWindowStart = now
		e.fpsWindowCount = 1
	} else {
		e.fpsWindowCount++
		elapsed := now.Sub(e.fpsWindowStart)
		if elapsed >= 250*time.Millisecond {
			e.displayFPS = float64(e.fpsWindowCount) / elapsed.Seconds()
			e.fpsWindowStart = now
			e.fpsWindowCount = 0
		}
	}

	e.ensureVulkanLocked()
	scrollActive := !e.lastScrollTime.IsZero() && now.Sub(e.lastScrollTime) < 200*time.Millisecond
	interactive := e.dragging || e.panning || scrollActive || e.ctrl.Animating || e.ctrl.LiveFlyActive

	renderScene := e.ctrl.SceneWithFocus(e.ctrl.Scene())
	if renderScene == nil {
		return stk.ViewportFrame{}, e.displayFPS, e.renderMsEMA
	}
	if renderScene.Gizmo != nil && !e.ctrl.GizmoOverlayVisible() {
		scCopy := *renderScene
		scCopy.Gizmo = nil
		renderScene = &scCopy
	}

	key := vpCacheKey{
		sceneVersion:    e.ctrl.SceneVersion(),
		cam:             e.ctrl.Camera,
		shading:         e.ctrl.Shading,
		viewportShading: e.ctrl.ViewportShading,
		layoutMode:      e.ctrl.Viewport.LayoutMode,
		showMarkers:     e.ctrl.CGNPOverlayVisible(),
		showGizmo:       e.ctrl.GizmoOverlayVisible(),
		physW:           physW,
		physH:           physH,
		dark:            dark,
	}

	isQuad := e.ctrl.Viewport.LayoutMode == uiapp.ViewModeQuadCAD
	needRender := !e.cacheValid || e.cacheKey != key || (isQuad && e.quadImg == nil) || (!isQuad && e.vk != nil && e.vkImg == nil) || (e.vk == nil && e.fb == nil)
	if needRender {
		renderStart := time.Now()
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
		if isQuad {
			e.vkImg = e.renderQuadLocked(renderScene, opts, physW, physH, dark)
		} else {
			usedDMABUF := false
			if e.vk != nil {
				e.vk.SetViewportShadingMode(e.ctrl.ViewportShading)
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
		}

		e.cacheKey = key
		e.cacheValid = true
		e.frameVer++
		ms := float64(time.Since(renderStart).Microseconds()) / 1000.0
		if e.renderMsEMA <= 0 {
			e.renderMsEMA = ms
		} else {
			e.renderMsEMA = e.renderMsEMA*0.8 + ms*0.2
		}
	}

	return stk.ViewportFrame{
		DMABUF:  e.lastDMABUF,
		Image:   e.vkImg,
		Version: e.frameVer,
	}, e.displayFPS, e.renderMsEMA
}
