package panels

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type studioResPreset struct {
	label string
	w, h  int
}

var (
	studioResPresets = [3]studioResPreset{
		{"720p", 1280, 720},
		{"1080p", 1920, 1080},
		{"4K", 3840, 2160},
	}
	studioSamplePresets = [4]int{32, 64, 128, 256}
)

type studioCacheKey struct {
	sceneVersion uint64
	camera       camera.State
	liveRT       bool
	physW, physH int
	darkTheme    bool
	interactive  bool
}

// RenderStudioPanel is the dedicated photorealistic PBR / Live GPU Path-Tracing,
// inline Cycles preview, and 360-degree MP4 turntable workspace tab.
type RenderStudioPanel struct {
	ctrl *app.Controller

	renderMu   sync.Mutex
	vkPool     *SharedVulkanPool
	vkLeased   bool
	vkImg      *image.RGBA
	fb         *swrast.Framebuffer
	lastImg    *image.RGBA
	cachedOp   paint.ImageOp
	cacheKey   studioCacheKey
	cacheValid bool

	liveRT       bool
	cam          camera.State
	camInit      bool
	lastAspect   float64
	resIdx       int
	outWidth     int
	outHeight    int
	sampleIdx    int
	outSamples   int
	cyclesPreset cycles.Preset

	dragTag    int
	dragging   bool
	dragButton pointer.Buttons
	lastPos    f32.Point

	modeClicks         [2]widget.Clickable
	camIso             widget.Clickable
	camFront           widget.Clickable
	camSide            widget.Clickable
	camTop             widget.Clickable
	camFit             widget.Clickable
	resStepBtn         widget.Clickable
	sampleStepBtn      widget.Clickable
	liveryPrev         widget.Clickable
	liveryNext         widget.Clickable
	cyclesBtn          widget.Clickable
	turntableBtn       widget.Clickable
	savePNGBtn         widget.Clickable
	btnActivateLicense widget.Clickable

	// Inline Cycles overlay controls & cached preview texture.
	ovPresets   [4]widget.Clickable
	ovCancel    widget.Clickable
	ovRerender  widget.Clickable
	ovClose     widget.Clickable
	ovImgPtr    *image.RGBA
	ovImgOp     paint.ImageOp
	lastSaveMsg string
}

// NewRenderStudioPanel constructs the dedicated Studio render viewport panel
// backed by the shared Vulkan device pool.
func NewRenderStudioPanel(ctrl *app.Controller) *RenderStudioPanel {
	return &RenderStudioPanel{
		ctrl:         ctrl,
		vkPool:       defaultStudioVulkanPool,
		cam:          camera.DefaultIso(),
		lastAspect:   16.0 / 9.0,
		resIdx:       1,
		outWidth:     studioResPresets[1].w,
		outHeight:    studioResPresets[1].h,
		sampleIdx:    1,
		outSamples:   studioSamplePresets[1],
		cyclesPreset: cycles.PresetStudioDark,
	}
}

func (p *RenderStudioPanel) ID() dock.PanelID { return "render_studio" }
func (p *RenderStudioPanel) Title() string    { return "Render Studio" }

// AttachSharedVulkan attaches an externally owned *gpuvk.Renderer (e.g. from ViewportPanel)
// so Studio renders on the exact same Vulkan device without re-initializing or double-closing.
func (p *RenderStudioPanel) AttachSharedVulkan(vk *gpuvk.Renderer, mu *sync.Mutex) {
	if vk == nil {
		return
	}
	p.AttachSharedDevicePool(NewExternalSharedVulkanPool(vk, mu))
}

// AttachSharedDevicePool binds this Studio panel to the given SharedVulkanPool,
// cleanly releasing any previous lease first.
func (p *RenderStudioPanel) AttachSharedDevicePool(pool *SharedVulkanPool) {
	p.renderMu.Lock()
	var oldPool *SharedVulkanPool
	if p.vkLeased && p.vkPool != nil {
		oldPool = p.vkPool
		p.vkLeased = false
	}
	p.vkPool = pool
	p.cacheValid = false
	p.renderMu.Unlock()
	if oldPool != nil {
		_ = oldPool.Release()
	}
}

// Close releases this panel's lease on the shared Vulkan device idempotently.
func (p *RenderStudioPanel) Close() error {
	p.renderMu.Lock()
	var pool *SharedVulkanPool
	if p.vkLeased && p.vkPool != nil {
		pool = p.vkPool
		p.vkLeased = false
	}
	p.renderMu.Unlock()
	if pool != nil {
		return pool.Release()
	}
	return nil
}

// StudioResolution returns the configured Studio Cycles/turntable output resolution.
func (p *RenderStudioPanel) StudioResolution() (int, int) {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	return p.outWidth, p.outHeight
}

// SetStudioResolution sets the Studio output resolution after bounds validation.
func (p *RenderStudioPanel) SetStudioResolution(w, h int) bool {
	if w < 320 || w > 3840 || h < 240 || h > 2160 {
		return false
	}
	p.renderMu.Lock()
	p.outWidth = w &^ 1
	p.outHeight = h &^ 1
	for i, pr := range studioResPresets {
		if pr.w == p.outWidth && pr.h == p.outHeight {
			p.resIdx = i
			break
		}
	}
	p.renderMu.Unlock()
	return true
}

// StudioSamples returns the configured Studio Cycles sample count.
func (p *RenderStudioPanel) StudioSamples() int {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	return p.outSamples
}

// SetStudioSamples sets the Studio Cycles sample count after bounds validation.
func (p *RenderStudioPanel) SetStudioSamples(spp int) bool {
	if spp < 4 || spp > 512 {
		return false
	}
	p.renderMu.Lock()
	p.outSamples = spp
	for i, v := range studioSamplePresets {
		if v == spp {
			p.sampleIdx = i
			break
		}
	}
	p.renderMu.Unlock()
	return true
}

// StudioPreset returns the active Cycles lighting preset for Studio renders.
func (p *RenderStudioPanel) StudioPreset() cycles.Preset {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	if p.cyclesPreset == "" {
		return cycles.PresetStudioDark
	}
	return p.cyclesPreset
}

// SetStudioPreset updates the Cycles lighting preset used by Studio renders.
func (p *RenderStudioPanel) SetStudioPreset(pr cycles.Preset) {
	if pr == "" {
		return
	}
	p.renderMu.Lock()
	p.cyclesPreset = pr
	p.renderMu.Unlock()
}

// StudioCamera returns a copy of the Studio panel's independent camera state.
func (p *RenderStudioPanel) StudioCamera() camera.State {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	return p.cam
}

// SetStudioCamera sets the Studio panel's camera after finite-value validation.
func (p *RenderStudioPanel) SetStudioCamera(cam camera.State) bool {
	if !isFiniteQuadCamera(cam) {
		return false
	}
	p.renderMu.Lock()
	p.cam = cam
	p.camInit = true
	p.cacheValid = false
	p.renderMu.Unlock()
	return true
}

// StartCyclesRender launches an async Cycles render using Studio's camera, resolution,
// samples, and active preset, opening the inline Cycles overlay.
func (p *RenderStudioPanel) StartCyclesRender() {
	if p.ctrl == nil {
		return
	}
	p.ensureCameraFitted()
	p.renderMu.Lock()
	cfg := app.StudioRenderConfig{
		Preset:    p.cyclesPreset,
		Width:     p.outWidth,
		Height:    p.outHeight,
		Samples:   p.outSamples,
		Camera:    p.cam,
		HasCamera: true,
		Denoise:   true,
	}
	p.renderMu.Unlock()
	p.ctrl.StartStudioCyclesRender(cfg)
}

// CancelCyclesRender cancels any in-flight Cycles Studio render.
func (p *RenderStudioPanel) CancelCyclesRender() {
	if p.ctrl != nil {
		p.ctrl.CancelCyclesRender()
	}
}

// StartTurntableExport launches an async 360-degree MP4 turntable export to outPath.
func (p *RenderStudioPanel) StartTurntableExport(outPath string) {
	if p.ctrl == nil {
		return
	}
	p.ensureCameraFitted()
	p.renderMu.Lock()
	cfg := app.DefaultStudioTurntableConfig()
	cfg.Width = p.outWidth
	cfg.Height = p.outHeight
	cfg.Samples = min(p.outSamples, 64)
	cfg.Preset = p.cyclesPreset
	cfg.Camera = p.cam
	cfg.HasCamera = true
	cfg.OutPath = outPath
	p.renderMu.Unlock()
	p.ctrl.StartStudioTurntableExport(cfg)
}

// CancelTurntableExport cancels any in-flight 360-degree MP4 turntable export.
func (p *RenderStudioPanel) CancelTurntableExport() {
	if p.ctrl != nil {
		p.ctrl.CancelStudioTurntableExport()
	}
}

// SetLiveRT switches between Studio PBR 4x MSAA (false) and Live GPU Path Tracing (true).
func (p *RenderStudioPanel) SetLiveRT(on bool) {
	if on && !evalgate.Allows(evalgate.FeatureStudioRender) {
		p.renderMu.Lock()
		p.liveRT = false
		p.renderMu.Unlock()
		if p.ctrl != nil {
			p.ctrl.NotifyLicenseRequired("STUDIO", "Studio GPU Raytracing & Cycles require an offline .nplic license.")
		}
		return
	}
	p.renderMu.Lock()
	changed := p.liveRT != on
	p.liveRT = on
	if changed {
		p.cacheValid = false
	}
	pool := p.vkPool
	leased := p.vkLeased
	p.renderMu.Unlock()
	if changed && leased && pool != nil {
		_ = pool.WithDevice(func(dev StudioVulkanDevice) error {
			if dev != nil {
				dev.ResetPathTraceAccum()
			}
			return nil
		})
	}
}

func (p *RenderStudioPanel) ensureVulkanLeaseLocked() *SharedVulkanPool {
	if p.vkPool == nil {
		return nil
	}
	if !p.vkLeased {
		p.vkLeased = true
		_, _ = p.vkPool.Acquire()
	}
	return p.vkPool
}

func (p *RenderStudioPanel) ensureCameraFitted() {
	if p.camInit {
		return
	}
	p.camInit = true
	p.cam = camera.DefaultIso()
	if p.ctrl != nil {
		if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
			p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
		}
	}
}

// studioPBRMode returns the Vulkan shading mode used for Studio PBR rasterization.
func studioPBRMode() gpuvk.ViewportShadingMode {
	return gpuvk.ShadingStudioPBR
}

func (p *RenderStudioPanel) handlePointer(gtx layout.Context, canvasSz image.Point) {
	p.ensureCameraFitted()
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  &p.dragTag,
			Kinds:   pointer.Press | pointer.Drag | pointer.Release | pointer.Scroll | pointer.Cancel,
			ScrollX: pointer.ScrollRange{Min: -10000, Max: 10000},
			ScrollY: pointer.ScrollRange{Min: -10000, Max: 10000},
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			p.dragging = true
			p.dragButton = pe.Buttons
			p.lastPos = pe.Position
		case pointer.Drag:
			if !p.dragging {
				continue
			}
			dx := float64(pe.Position.X - p.lastPos.X)
			dy := float64(pe.Position.Y - p.lastPos.Y)
			p.lastPos = pe.Position
			if p.dragButton.Contain(pointer.ButtonSecondary) || p.dragButton.Contain(pointer.ButtonTertiary) {
				p.cam.Pan(dx/float64(max(canvasSz.X, 1)), dy/float64(max(canvasSz.Y, 1)))
			} else {
				p.cam.Orbit(-dx*0.008, dy*0.008)
			}
			p.cacheValid = false
		case pointer.Release, pointer.Cancel:
			p.dragging = false
			p.cacheValid = false
		case pointer.Scroll:
			delta := float64(pe.Scroll.Y)
			if delta == 0 {
				delta = float64(pe.Scroll.X)
			}
			if delta != 0 {
				factor := math.Exp(delta * 0.0025)
				p.cam.Zoom(factor)
				p.cacheValid = false
			}
		}
	}
}

func (p *RenderStudioPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.ctrl == nil {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	physW := max(1, gtx.Constraints.Max.X)
	physH := max(1, gtx.Constraints.Max.Y)
	stripH := gtx.Dp(unit.Dp(28))

	canvasH := max(1, physH-stripH)
	if canvasH > 0 {
		p.lastAspect = float64(physW) / float64(canvasH)
	}
	p.ensureCameraFitted()

	children := []layout.FlexChild{
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.layoutCanvas(gtx, th)
		}),
	}
	if !evalgate.Allows(evalgate.FeatureStudioRender) {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutLicenseNoticeStrip(
				gtx, th,
				"Free Evaluation: Studio GPU Raytracing, Cycles & Video export require an offline .nplic license.",
				&p.btnActivateLicense,
				func() { p.ctrl.RequestLicenseModal() },
			)
		}))
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return p.layoutControlStrip(gtx, th, stripH)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (p *RenderStudioPanel) layoutCanvas(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	physW := max(1, gtx.Constraints.Max.X)
	physH := max(1, gtx.Constraints.Max.Y)
	p.lastAspect = float64(physW) / float64(physH)

	cyclesOpen := p.ctrl.IsCyclesOverlayOpen()

	area := clip.Rect{Max: image.Pt(physW, physH)}.Push(gtx.Ops)
	if !cyclesOpen {
		event.Op(gtx.Ops, &p.dragTag)
		p.handlePointer(gtx, image.Pt(physW, physH))
	}

	interactive := p.dragging
	effectiveShading := swrast.ShadingMatte
	if p.liveRT && !interactive && !cyclesOpen && evalgate.Allows(evalgate.FeatureStudioRender) {
		effectiveShading = swrast.ShadingPathTrace
	}
	renderScene := p.ctrl.SceneWithFocus(p.ctrl.Scene())

	p.renderMu.Lock()
	pool := p.ensureVulkanLeaseLocked()
	hasGPU := pool != nil && pool.HasDevice()

	usePathTrace := effectiveShading == swrast.ShadingPathTrace
	ptSamples := 0
	if usePathTrace && hasGPU {
		_ = pool.WithDevice(func(dev StudioVulkanDevice) error {
			if dev == nil {
				return nil
			}
			if !p.cacheValid || !p.cacheKey.liveRT || p.cacheKey.interactive {
				dev.ResetPathTraceAccum()
			}
			ptSamples = dev.PathTraceSampleCount()
			return nil
		})
	}

	key := studioCacheKey{
		sceneVersion: p.ctrl.SceneVersion(),
		camera:       p.cam,
		liveRT:       usePathTrace,
		physW:        physW,
		physH:        physH,
		darkTheme:    th.Dark,
		interactive:  interactive,
	}

	needPTAccum := usePathTrace && hasGPU && ptSamples < LiveRTMaxSamples
	needRender := !p.cacheValid || p.cacheKey != key || needPTAccum || (!hasGPU && p.fb == nil) || (hasGPU && p.vkImg == nil)

	if needRender {
		opts := swrast.Options{
			Width:       physW,
			Height:      physH,
			Camera:      p.cam,
			Shading:     effectiveShading,
			ShowMarkers: false,
			ShowTriad:   false,
			DarkTheme:   th.Dark,
			SSAA2x:      !hasGPU && !interactive,
			FXAA:        !hasGPU && interactive,
		}
		var outImg *image.RGBA
		if hasGPU {
			_ = pool.WithDevice(func(dev StudioVulkanDevice) error {
				if dev == nil {
					return nil
				}
				dev.SetViewportShadingMode(studioPBRMode())
				img, err := dev.Render(p.vkImg, renderScene, opts, p.ctrl.SceneVersion())
				if err != nil {
					ptSamples = 0
					return err
				}
				p.vkImg = img
				outImg = img
				if usePathTrace {
					ptSamples = dev.PathTraceSampleCount()
				}
				return nil
			})
		}
		if outImg == nil {
			if p.fb == nil || p.fb.Width != physW || p.fb.Height != physH {
				p.fb = swrast.NewFramebuffer(physW, physH)
			}
			swrast.Render(p.fb, renderScene, opts)
			outImg = p.fb.Image
		}
		p.lastImg = outImg
		p.cachedOp = paint.NewImageOp(outImg)
		p.cacheKey = key
		p.cacheValid = true
	}
	cachedOp := p.cachedOp
	p.renderMu.Unlock()

	if usePathTrace && hasGPU && ptSamples > 0 && ptSamples < LiveRTMaxSamples {
		gtx.Execute(op.InvalidateCmd{})
	}

	cachedOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)

	if cyclesOpen && physW >= 300 && physH >= 200 {
		p.layoutInlineCyclesOverlay(gtx, th, physW, physH)
	}
	area.Pop()

	return layout.Dimensions{Size: image.Pt(physW, physH)}
}

func (p *RenderStudioPanel) layoutControlStrip(gtx layout.Context, th *theme.Theme, stripH int) layout.Dimensions {
	physW := max(1, gtx.Constraints.Max.X)
	padX := gtx.Dp(unit.Dp(6))

	p.renderMu.Lock()
	ptSamples := 0
	pool := p.vkPool
	leased := p.vkLeased
	liveRT := p.liveRT
	resLabel := fmt.Sprintf("%dx%d", p.outWidth, p.outHeight)
	for _, pr := range studioResPresets {
		if pr.w == p.outWidth && pr.h == p.outHeight {
			resLabel = pr.label
			break
		}
	}
	sampleLabel := fmt.Sprintf("%d spp", p.outSamples)
	p.renderMu.Unlock()

	if liveRT && leased && pool != nil {
		_ = pool.WithDevice(func(dev StudioVulkanDevice) error {
			if dev != nil {
				ptSamples = dev.PathTraceSampleCount()
			}
			return nil
		})
	}

	ttSnap := p.ctrl.StudioTurntableSnapshot()

	liveries := manifest.Liveries()
	activeLivID := ""
	activeLivLabel := "Default Finish"
	activeLivIdx := -1
	if p.ctrl.ActiveLivery != nil {
		activeLivID = p.ctrl.ActiveLivery.ID
		activeLivLabel = p.ctrl.ActiveLivery.Name
	}
	for i, pr := range liveries {
		if pr.ID == activeLivID {
			activeLivIdx = i
			activeLivLabel = pr.Label
			break
		}
	}
	cycleLivery := func(step int) {
		if len(liveries) == 0 {
			return
		}
		next := activeLivIdx + step
		if next < 0 {
			next = len(liveries) - 1
		} else if next >= len(liveries) {
			next = 0
		}
		p.ctrl.ApplyLiveryPreset(liveries[next].ID)
		p.cacheValid = false
	}

	leftMacro := op.Record(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints.Min = image.Point{}
	lgtx.Constraints.Max = image.Pt(max(120, physW-12), stripH)
	modeIdx := 0
	if p.liveRT {
		modeIdx = 1
	}
	leftChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.SegmentedControl(gtx, th,
				[]string{"Studio PBR", "Live RT"},
				modeIdx,
				p.modeClicks[:],
				components.SegmentedOpts{HeightDp: unit.Dp(22)},
				func(idx int) {
					p.SetLiveRT(idx == 1)
				},
			)
		}),
	}
	if p.liveRT {
		leftChildren = append(leftChildren,
			layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				txt := fmt.Sprintf("RT %d/%d spp", ptSamples, LiveRTMaxSamples)
				lbl := panelLabel(th, txt)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Typeface = font.Typeface("monospace")
				lbl.Color = th.Pal.TextSecondary
				return panelCenteredLabel(gtx, stripH, layout.W, lbl)
			}),
		)
	}
	leftChildren = append(leftChildren,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.camIso, "Iso", components.ButtonGhost, components.ButtonCompact, false, func() {
				p.cam = camera.DefaultIso()
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				p.cacheValid = false
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.camFront, "Front", components.ButtonGhost, components.ButtonCompact, false, func() {
				p.cam.Snap(camera.PresetFront)
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				p.cacheValid = false
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.camSide, "Side", components.ButtonGhost, components.ButtonCompact, false, func() {
				p.cam.Snap(camera.PresetRight)
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				p.cacheValid = false
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.camTop, "Top", components.ButtonGhost, components.ButtonCompact, false, func() {
				p.cam.Snap(camera.PresetTop)
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				p.cacheValid = false
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.camFit, "Fit", components.ButtonGhost, components.ButtonCompact, false, func() {
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
					p.cacheValid = false
				}
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.resStepBtn, resLabel, components.ButtonGhost, components.ButtonCompact, false, func() {
				p.renderMu.Lock()
				p.resIdx = (p.resIdx + 1) % len(studioResPresets)
				p.outWidth = studioResPresets[p.resIdx].w
				p.outHeight = studioResPresets[p.resIdx].h
				p.renderMu.Unlock()
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.sampleStepBtn, sampleLabel, components.ButtonGhost, components.ButtonCompact, false, func() {
				p.renderMu.Lock()
				p.sampleIdx = (p.sampleIdx + 1) % len(studioSamplePresets)
				p.outSamples = studioSamplePresets[p.sampleIdx]
				p.renderMu.Unlock()
			})
		}),
	)
	leftDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(lgtx, leftChildren...)
	leftCall := leftMacro.Stop()

	rightMacro := op.Record(gtx.Ops)
	rgtx := gtx
	rgtx.Constraints.Min = image.Point{}
	rgtx.Constraints.Max = image.Pt(max(120, physW-12), stripH)
	ttLabel := "360 MP4"
	if ttSnap.Running {
		ttLabel = fmt.Sprintf("Cancel %d/%d", ttSnap.Frame, ttSnap.TotalFrames)
	}
	rightChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.liveryPrev, "<", components.ButtonGhost, components.ButtonCompact, false, func() { cycleLivery(-1) })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := panelLabel(th, activeLivLabel)
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextSecondary
			return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return panelCenteredLabel(gtx, stripH, layout.W, lbl)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.liveryNext, ">", components.ButtonGhost, components.ButtonCompact, false, func() { cycleLivery(1) })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.cyclesBtn, "Cycles", components.ButtonSecondary, components.ButtonCompact, p.ctrl.IsCyclesOverlayOpen(), func() {
				p.StartCyclesRender()
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.turntableBtn, ttLabel, components.ButtonSecondary, components.ButtonCompact, ttSnap.Running, func() {
				if ttSnap.Running {
					p.CancelTurntableExport()
				} else {
					p.exportTurntableMP4Dialog()
				}
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.savePNGBtn, "Save PNG", components.ButtonPrimary, components.ButtonCompact, false, func() {
				p.saveSnapshotPNG()
			})
		}),
	}
	rightDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx, rightChildren...)
	rightCall := rightMacro.Stop()

	singleRow := leftDims.Size.X+rightDims.Size.X+2*padX+gtx.Dp(unit.Dp(8)) <= physW
	if singleRow {
		paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(physW, stripH)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(physW, 1)}.Op())

		lOff := op.Offset(image.Pt(padX, 0)).Push(gtx.Ops)
		leftCall.Add(gtx.Ops)
		lOff.Pop()

		rOff := op.Offset(image.Pt(max(padX, physW-rightDims.Size.X-padX), 0)).Push(gtx.Ops)
		rightCall.Add(gtx.Ops)
		rOff.Pop()

		return layout.Dimensions{Size: image.Pt(physW, stripH)}
	}

	totalH := 2 * stripH
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(physW, totalH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(physW, 1)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, stripH), Max: image.Pt(physW, stripH+1)}.Op())

	r1Off := op.Offset(image.Pt(padX, 0)).Push(gtx.Ops)
	leftCall.Add(gtx.Ops)
	r1Off.Pop()

	r2Off := op.Offset(image.Pt(padX, stripH)).Push(gtx.Ops)
	rightCall.Add(gtx.Ops)
	r2Off.Pop()

	return layout.Dimensions{Size: image.Pt(physW, totalH)}
}

func (p *RenderStudioPanel) exportTurntableMP4Dialog() {
	if !evalgate.Allows(evalgate.FeatureStudioRender) {
		p.ctrl.NotifyLicenseRequired("STUDIO", "Studio 360-deg MP4 turntable export requires an offline .nplic license.")
		return
	}
	defaultName := fmt.Sprintf("aperture_turntable_%s.mp4", time.Now().Format("20060102_150405"))
	go func() {
		outPath, err := pickSaveFile("Export 360-deg Turntable (MP4)", defaultName, "MP4 Video (*.mp4)", "*.mp4")
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			p.ctrl.LogConsole("STUDIO", "Turntable export picker failed: %v", err)
			p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Turntable export failed: %v", err), 5*time.Second)
			return
		}
		outPath = strings.TrimSpace(outPath)
		if outPath == "" {
			return
		}
		if !strings.EqualFold(filepath.Ext(outPath), ".mp4") {
			outPath += ".mp4"
		}
		p.StartTurntableExport(outPath)
	}()
}

func (p *RenderStudioPanel) saveSnapshotPNG() {
	p.renderMu.Lock()
	img := p.lastImg
	p.renderMu.Unlock()
	if img == nil {
		p.ctrl.LogConsole("STUDIO", "No rendered Studio frame available to save")
		p.ctrl.PushToast(appbase.ToastWarning, "No rendered Studio frame available to save", 3*time.Second)
		return
	}
	defaultName := fmt.Sprintf("aperture_studio_%s.png", time.Now().Format("20060102_150405"))
	go func() {
		outPath, err := pickSaveFile("Save Studio Render (PNG)", defaultName, "PNG Image (*.png)", "*.png")
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			p.ctrl.LogConsole("STUDIO", "Save PNG failed: %v", err)
			p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Save PNG failed: %v", err), 5*time.Second)
			return
		}
		outPath = strings.TrimSpace(outPath)
		if outPath == "" {
			return
		}
		f, err := os.Create(outPath)
		if err != nil {
			p.ctrl.LogConsole("STUDIO", "Save PNG failed: %v", err)
			p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Save PNG failed: %v", err), 5*time.Second)
			return
		}
		encErr := png.Encode(f, img)
		closeErr := f.Close()
		if encErr != nil {
			p.ctrl.LogConsole("STUDIO", "Encode PNG failed: %v", encErr)
			p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Encode PNG failed: %v", encErr), 5*time.Second)
			return
		}
		if closeErr != nil {
			p.ctrl.LogConsole("STUDIO", "Close PNG failed: %v", closeErr)
			p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Save PNG failed: %v", closeErr), 5*time.Second)
			return
		}
		p.renderMu.Lock()
		p.lastSaveMsg = outPath
		p.renderMu.Unlock()
		p.ctrl.LogConsole("STUDIO", "Saved Studio render -> %s", outPath)
		p.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Saved Studio render: %s", filepath.Base(outPath)), 4*time.Second)
		p.ctrl.MarkDirty(app.DirtyLayout)
	}()
}
