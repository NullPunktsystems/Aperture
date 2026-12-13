package panels

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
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
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type studioCacheKey struct {
	sceneVersion uint64
	camera       camera.State
	liveRT       bool
	physW, physH int
	darkTheme    bool
	interactive  bool
}

// RenderStudioPanel is the dedicated photorealistic PBR / Live GPU Path-Tracing
// viewport tab, keeping the primary Design tab purely focused on CATIA-style CAD.
type RenderStudioPanel struct {
	ctrl *app.Controller

	renderMu   sync.Mutex
	vk         *gpuvk.Renderer
	vkInitDone bool
	vkImg      *image.RGBA
	fb         *swrast.Framebuffer
	lastImg    *image.RGBA
	cachedOp   paint.ImageOp
	cacheKey   studioCacheKey
	cacheValid bool

	liveRT     bool
	cam        camera.State
	camInit    bool
	lastAspect float64

	dragTag    int
	dragging   bool
	dragButton pointer.Buttons
	lastPos    f32.Point

	modePBR    widget.Clickable
	modeRT     widget.Clickable
	camIso     widget.Clickable
	camFront   widget.Clickable
	camSide    widget.Clickable
	camTop     widget.Clickable
	camFit     widget.Clickable
	liveryPrev widget.Clickable
	liveryNext widget.Clickable
	cyclesBtn  widget.Clickable
	savePNGBtn widget.Clickable

	lastSaveMsg string
}

// NewRenderStudioPanel constructs the dedicated Studio render viewport panel.
func NewRenderStudioPanel(ctrl *app.Controller) *RenderStudioPanel {
	return &RenderStudioPanel{
		ctrl:       ctrl,
		cam:        camera.DefaultIso(),
		lastAspect: 16.0 / 9.0,
	}
}

func (p *RenderStudioPanel) ID() dock.PanelID { return "render_studio" }
func (p *RenderStudioPanel) Title() string    { return "Render Studio" }

// Close releases any dedicated Vulkan offscreen resources owned by the Studio panel.
func (p *RenderStudioPanel) Close() error {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	if p.vk != nil {
		err := p.vk.Close()
		p.vk = nil
		return err
	}
	return nil
}

// SetLiveRT switches between Studio PBR 4x MSAA (false) and Live GPU Path Tracing (true).
func (p *RenderStudioPanel) SetLiveRT(on bool) {
	p.renderMu.Lock()
	if p.liveRT != on {
		p.liveRT = on
		p.cacheValid = false
		if p.vk != nil {
			p.vk.ResetPathTraceAccum()
		}
	}
	p.renderMu.Unlock()
}

func (p *RenderStudioPanel) ensureVulkanLocked() {
	if p.vkInitDone {
		return
	}
	p.vkInitDone = true
	if vk, err := gpuvk.New(); err == nil {
		p.vk = vk
	}
}

func (p *RenderStudioPanel) ensureCameraFitted() {
	if p.camInit {
		return
	}
	p.camInit = true
	p.cam = camera.DefaultIso()
	if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
		p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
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

	// Render full-bleed Studio canvas with docked bottom control strip.
	canvasH := max(1, physH-stripH)
	if canvasH > 0 {
		p.lastAspect = float64(physW) / float64(canvasH)
	}
	p.ensureCameraFitted()

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.layoutCanvas(gtx, th)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutControlStrip(gtx, th, stripH)
		}),
	)
}

func (p *RenderStudioPanel) layoutCanvas(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	physW := max(1, gtx.Constraints.Max.X)
	physH := max(1, gtx.Constraints.Max.Y)
	p.lastAspect = float64(physW) / float64(physH)

	area := clip.Rect{Max: image.Pt(physW, physH)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &p.dragTag)
	p.handlePointer(gtx, image.Pt(physW, physH))

	interactive := p.dragging
	effectiveShading := swrast.ShadingMatte
	if p.liveRT && !interactive {
		effectiveShading = swrast.ShadingPathTrace
	}
	renderScene := p.ctrl.SceneWithFocus(p.ctrl.Scene())

	p.renderMu.Lock()
	p.ensureVulkanLocked()

	usePathTrace := effectiveShading == swrast.ShadingPathTrace
	if usePathTrace && p.vk != nil && (!p.cacheValid || !p.cacheKey.liveRT || p.cacheKey.interactive) {
		p.vk.ResetPathTraceAccum()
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

	ptSamples := 0
	if usePathTrace && p.vk != nil {
		ptSamples = p.vk.PathTraceSampleCount()
	}
	needPTAccum := usePathTrace && p.vk != nil && ptSamples < LiveRTMaxSamples
	needRender := !p.cacheValid || p.cacheKey != key || needPTAccum || (p.vk == nil && p.fb == nil) || (p.vk != nil && p.vkImg == nil)

	if needRender {
		opts := swrast.Options{
			Width:       physW,
			Height:      physH,
			Camera:      p.cam,
			Shading:     effectiveShading,
			ShowMarkers: false,
			ShowTriad:   false,
			DarkTheme:   th.Dark,
			SSAA2x:      p.vk == nil && !interactive,
			FXAA:        p.vk == nil && interactive,
		}
		var outImg *image.RGBA
		if p.vk != nil {
			p.vk.SetViewportShadingMode(studioPBRMode())
			if img, err := p.vk.Render(p.vkImg, renderScene, opts, p.ctrl.SceneVersion()); err == nil {
				p.vkImg = img
				outImg = img
				if usePathTrace {
					ptSamples = p.vk.PathTraceSampleCount()
				}
			} else {
				_ = p.vk.Close()
				p.vk = nil
				ptSamples = 0
			}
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
	hasGPU := p.vk != nil
	p.renderMu.Unlock()

	if usePathTrace && hasGPU && ptSamples > 0 && ptSamples < LiveRTMaxSamples {
		gtx.Execute(op.InvalidateCmd{})
	}

	cachedOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	area.Pop()

	return layout.Dimensions{Size: image.Pt(physW, physH)}
}

func (p *RenderStudioPanel) layoutControlStrip(gtx layout.Context, th *theme.Theme, stripH int) layout.Dimensions {
	physW := max(1, gtx.Constraints.Max.X)
	padX := gtx.Dp(unit.Dp(6))

	// Query current RT sample count for inline progress readout.
	p.renderMu.Lock()
	ptSamples := 0
	if p.liveRT && p.vk != nil {
		ptSamples = p.vk.PathTraceSampleCount()
	}
	p.renderMu.Unlock()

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

	// Build left group: Renderer mode segmented toggle + inline RT sample progress + Camera presets.
	leftMacro := op.Record(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints.Min = image.Point{}
	lgtx.Constraints.Max = image.Pt(max(120, physW-12), stripH)
	leftChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return studioModeSegmented(gtx, th, stripH, &p.modePBR, &p.modeRT, !p.liveRT, func(liveRT bool) {
				p.SetLiveRT(liveRT)
			})
		}),
	}
	if p.liveRT {
		leftChildren = append(leftChildren,
			layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				txt := fmt.Sprintf("RT %d/%d spp", ptSamples, LiveRTMaxSamples)
				lbl := material.Body2(th.Mat, txt)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Typeface = font.Typeface("monospace")
				lbl.Color = th.Pal.TextSecondary
				return components.CenteredLabel(gtx, stripH, layout.W, lbl)
			}),
		)
	}
	leftChildren = append(leftChildren,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolSep(gtx, th, stripH)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.camIso, "Iso", false, stripH, func() {
				p.cam = camera.DefaultIso()
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				p.cacheValid = false
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.camFront, "Front", false, stripH, func() {
				p.cam.Snap(camera.PresetFront)
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				p.cacheValid = false
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.camSide, "Side", false, stripH, func() {
				p.cam.Snap(camera.PresetRight)
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				p.cacheValid = false
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.camTop, "Top", false, stripH, func() {
				p.cam.Snap(camera.PresetTop)
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				p.cacheValid = false
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.camFit, "Fit", false, stripH, func() {
				if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.cam.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
					p.cacheValid = false
				}
			})
		}),
	)
	leftDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(lgtx, leftChildren...)
	leftCall := leftMacro.Stop()

	// Build right group: Livery scheme quick stepper + Cycles action + single primary Signal Orange CTA (Save PNG).
	rightMacro := op.Record(gtx.Ops)
	rgtx := gtx
	rgtx.Constraints.Min = image.Point{}
	rgtx.Constraints.Max = image.Pt(max(120, physW-12), stripH)
	rightChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.liveryPrev, "<", false, stripH, func() { cycleLivery(-1) })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, activeLivLabel)
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextSecondary
			return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CenteredLabel(gtx, stripH, layout.W, lbl)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.liveryNext, ">", false, stripH, func() { cycleLivery(1) })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolSep(gtx, th, stripH)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.cyclesBtn, "Cycles", false, stripH, func() {
				p.ctrl.StartCyclesRender(cycles.PresetStudioDark)
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return studioPrimaryCTA(gtx, th, &p.savePNGBtn, "Save PNG", stripH, func() {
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

func (p *RenderStudioPanel) saveSnapshotPNG() {
	p.renderMu.Lock()
	img := p.lastImg
	p.renderMu.Unlock()
	if img == nil {
		p.ctrl.LogConsole("STUDIO", "No rendered Studio frame available to save")
		return
	}
	dir := ""
	if p.ctrl.ProjectPath != "" {
		dir = filepath.Dir(p.ctrl.ProjectPath)
	}
	if dir == "" {
		dir = os.TempDir()
	}
	name := fmt.Sprintf("aperture_studio_%s.png", time.Now().Format("20060102_150405"))
	outPath := filepath.Join(dir, name)
	f, err := os.Create(outPath)
	if err != nil {
		p.ctrl.LogConsole("STUDIO", "Save PNG failed: %v", err)
		return
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		p.ctrl.LogConsole("STUDIO", "Encode PNG failed: %v", err)
		return
	}
	p.lastSaveMsg = outPath
	p.ctrl.LogConsole("STUDIO", "Saved Studio render -> %s", outPath)
}

func studioModeSegmented(
	gtx layout.Context,
	th *theme.Theme,
	stripH int,
	pbrClk, rtClk *widget.Clickable,
	isPBR bool,
	onSelect func(liveRT bool),
) layout.Dimensions {
	btnH := max(20, stripH-gtx.Dp(unit.Dp(4)))
	padY := (stripH - btnH) / 2
	segBtn := func(clk *widget.Clickable, label string, active, liveRT bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			for clk.Clicked(gtx) {
				onSelect(liveRT)
			}
			return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				m := op.Record(gtx.Ops)
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				if active {
					lbl.Font.Weight = font.SemiBold
					lbl.Color = th.Pal.TextPrimary
				}
				dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.CenteredLabel(gtx, btnH, layout.W, lbl)
				})
				call := m.Stop()
				sz := image.Pt(dims.Size.X, btnH)
				bg := th.Pal.BgPanel
				if active {
					bg = th.Pal.BgSelection
				} else if clk.Hovered() {
					bg = th.Pal.BgElevated
				}
				paint.FillShape(gtx.Ops, bg, clip.Rect{Max: sz}.Op())
				if active {
					paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, btnH-2), Max: sz}.Op())
				}
				call.Add(gtx.Ops)
				return layout.Dimensions{Size: sz}
			})
		})
	}
	return layout.Inset{Top: unit.Dp(float32(padY) / max(gtx.Metric.PxPerDp, 1))}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		m := op.Record(gtx.Ops)
		dims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			segBtn(pbrClk, "Studio PBR", isPBR, false),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				sz := image.Pt(1, btnH)
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
				return layout.Dimensions{Size: sz}
			}),
			segBtn(rtClk, "Live RT", !isPBR, true),
		)
		call := m.Stop()
		call.Add(gtx.Ops)
		paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect{Max: dims.Size}.Path(), Width: 1}.Op())
		return dims
	})
}

func studioPrimaryCTA(
	gtx layout.Context,
	th *theme.Theme,
	clk *widget.Clickable,
	label string,
	stripH int,
	onClick func(),
) layout.Dimensions {
	for clk.Clicked(gtx) {
		onClick()
	}
	btnH := max(20, stripH-gtx.Dp(unit.Dp(4)))
	padY := (stripH - btnH) / 2
	return layout.Inset{Top: unit.Dp(float32(padY) / max(gtx.Metric.PxPerDp, 1))}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = color.NRGBA{R: 0x11, G: 0x12, B: 0x13, A: 0xFF}
			if !th.Dark {
				lbl.Color = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
			}
			dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CenteredLabel(gtx, btnH, layout.W, lbl)
			})
			call := m.Stop()
			sz := image.Pt(dims.Size.X, btnH)
			rr := clip.UniformRRect(image.Rect(0, 0, sz.X, sz.Y), gtx.Dp(unit.Dp(1)))
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, rr.Op(gtx.Ops))
			call.Add(gtx.Ops)
			return layout.Dimensions{Size: sz}
		})
	})
}
