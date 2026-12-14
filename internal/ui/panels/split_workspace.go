package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type quadPaneCache struct {
	valid bool
	key   viewportCacheKey
	img   *image.RGBA
	fb    *swrast.Framebuffer
	op    paint.ImageOp
}

// viewportWorkspaceWidgets holds retained Gio state for the viewport header
// mode switcher, overlay toggles, live Cockpit split pane, and Quad CAD caches.
type viewportWorkspaceWidgets struct {
	modeClicks [3]widget.Clickable

	ovCGNP    widget.Clickable
	ovVectors widget.Clickable
	ovPipes   widget.Clickable
	ovGizmo   widget.Clickable

	splitRatio   float64
	splitDrag    components.DragSplitter
	cockpitPanel *CockpitSystemsPanel
	quadPanes    [4]quadPaneCache
}

func (p *ViewportPanel) ensureCockpitPanel() *CockpitSystemsPanel {
	if p.ws.cockpitPanel == nil {
		p.ws.cockpitPanel = NewCockpitSystemsPanel(p.ctrl)
	}
	return p.ws.cockpitPanel
}

// layoutViewportCluster wraps a viewport sub-bar control group in a subtle
// 2dp-radius Tier 2 pill container so Row 3 reads as floating canvas controls.
func layoutViewportCluster(gtx layout.Context, th *theme.Theme, content layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	dims := layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2), Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(cgtx, content)
	call := macro.Stop()

	rect := image.Rectangle{Max: dims.Size}
	rad := gtx.Dp(unit.Dp(2))
	rr := clip.UniformRRect(rect, rad)
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return dims
}

// layoutViewportHeaderBar renders the 28dp inset viewport sub-bar containing
// grouped pill clusters for the 3-way view-mode switcher (Single 3D | 3D + Cockpit Live | Quad CAD)
// and the compact overlay toggle cluster (CG/NP, Vectors, Pipes/Harness, Gizmo).
func (p *ViewportPanel) layoutViewportHeaderBar(gtx layout.Context, th *theme.Theme, physW int) int {
	if p.ctrl == nil || physW < 260 {
		return 0
	}
	c := p.ctrl
	stripH := gtx.Dp(unit.Dp(28))
	isNarrow := physW < gtx.Dp(unit.Dp(960))
	lblSplit := "3D + Cockpit Live"
	lblPipes := "Pipes/Harness"
	if isNarrow {
		lblSplit = "3D + Cockpit"
		lblPipes = "Pipes"
	}

	mode := c.Viewport.LayoutMode
	modeIdx := 0
	switch mode {
	case app.ViewModeSplitCockpit:
		modeIdx = 1
	case app.ViewModeQuadCAD:
		modeIdx = 2
	}

	layoutLeft := func(gtx layout.Context) layout.Dimensions {
		return layoutViewportCluster(gtx, th, func(gtx layout.Context) layout.Dimensions {
			return components.SegmentedControl(gtx, th,
				[]string{"Single 3D", lblSplit, "Quad CAD"},
				modeIdx,
				p.ws.modeClicks[:],
				components.SegmentedOpts{HeightDp: unit.Dp(20)},
				func(idx int) {
					switch idx {
					case 0:
						c.SetViewportLayoutMode(app.ViewModeSingle)
					case 1:
						c.SetViewportLayoutMode(app.ViewModeSplitCockpit)
					case 2:
						c.SetViewportLayoutMode(app.ViewModeQuadCAD)
					}
				},
			)
		})
	}

	layoutRight := func(gtx layout.Context) layout.Dimensions {
		return layoutViewportCluster(gtx, th, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.ws.ovCGNP, "CG/NP", components.ButtonGhost, components.ButtonCompact, c.Viewport.ShowCGNP, func() {
							c.Viewport.ShowCGNP = !c.Viewport.ShowCGNP
							c.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.ws.ovVectors, "Vectors", components.ButtonGhost, components.ButtonCompact, c.Viewport.ShowVectors, func() {
							c.Viewport.ShowVectors = !c.Viewport.ShowVectors
							c.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.ws.ovPipes, lblPipes, components.ButtonGhost, components.ButtonCompact, c.Viewport.ShowPipesHarness, func() {
							c.Viewport.ShowPipesHarness = !c.Viewport.ShowPipesHarness
							c.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.ws.ovGizmo, "Gizmo", components.ButtonGhost, components.ButtonCompact, c.GizmoOverlayVisible(), func() {
						c.SetGizmoOverlayVisible(!c.GizmoOverlayVisible())
					})
				}),
			)
		})
	}

	stripBg := th.Pal.BgCanvas
	if th.Dark {
		stripBg = color.NRGBA{R: 0x11, G: 0x14, B: 0x1B, A: 0xFF}
	}

	padX := gtx.Dp(unit.Dp(8))
	singleRow := physW >= gtx.Dp(unit.Dp(740))
	if singleRow {
		paint.FillShape(gtx.Ops, stripBg, clip.Rect{Max: image.Pt(physW, stripH)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, stripH-1), Max: image.Pt(physW, stripH)}.Op())
		hgtx := gtx
		hgtx.Constraints = layout.Exact(image.Pt(physW, stripH))
		layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(hgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(layoutLeft),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(layoutRight),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
			)
		})
		return stripH
	}

	totalH := 2 * stripH
	paint.FillShape(gtx.Ops, stripBg, clip.Rect{Max: image.Pt(physW, totalH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, totalH-1), Max: image.Pt(physW, totalH)}.Op())

	r1Gtx := gtx
	r1Gtx.Constraints = layout.Exact(image.Pt(max(120, physW-2*padX), stripH))
	r1Off := op.Offset(image.Pt(padX, 0)).Push(gtx.Ops)
	layout.W.Layout(r1Gtx, layoutLeft)
	r1Off.Pop()

	r2Gtx := gtx
	r2Gtx.Constraints = layout.Exact(image.Pt(max(120, physW-2*padX), stripH))
	r2Off := op.Offset(image.Pt(padX, stripH)).Push(gtx.Ops)
	layout.W.Layout(r2Gtx, layoutRight)
	r2Off.Pop()
	return totalH
}

// ClampSplitWorkspaceWidths computes clamped left/right pane widths and ratio for a
// draggable vertical split workspace (e.g., 3D + Cockpit Live) so neither pane collapses.
func ClampSplitWorkspaceWidths(bodyW, splitW int, ratio float64, pxPerDp float32) (vpW, rightW int, clampedRatio float64) {
	if pxPerDp <= 0 {
		pxPerDp = 1
	}
	if ratio <= 0 {
		ratio = 0.50
	}
	availW := max(2, bodyW-splitW)
	minPanePx := int(math.Round(220.0 * float64(pxPerDp)))
	lo := 0.25
	hi := 0.75
	if availW > 2*minPanePx {
		minR := float64(minPanePx) / float64(availW)
		if minR > lo {
			lo = minR
		}
		if 1.0-minR < hi {
			hi = 1.0 - minR
		}
	}
	if lo > hi {
		clampedRatio = 0.50
	} else {
		clampedRatio = clampF64(ratio, lo, hi)
	}
	vpW = clampInt(int(math.Round(float64(availW)*clampedRatio)), 1, max(1, availW-1))
	rightW = max(1, availW-vpW)
	return vpW, rightW, clampedRatio
}

// layoutSplitCockpitWorkspace renders the live 3D Vulkan viewport alongside the live
// interactive CockpitSystemsPanel separated by a draggable 6dp industrial DragSplitter.
func (p *ViewportPanel) layoutSplitCockpitWorkspace(gtx layout.Context, th *theme.Theme, bodyW, bodyH int) {
	if bodyW < 420 || bodyH < 180 {
		p.layoutSingle3DCanvas(gtx, th, bodyW, bodyH)
		return
	}

	splitW := max(6, gtx.Dp(unit.Dp(6)))
	vpW, cockpitW, clamped := ClampSplitWorkspaceWidths(bodyW, splitW, p.ws.splitRatio, max(gtx.Metric.PxPerDp, 1))
	p.ws.splitRatio = clamped
	availW := max(2, bodyW-splitW)

	// Left pane: Live 3D Vulkan viewport.
	vpClip := clip.Rect{Max: image.Pt(vpW, bodyH)}.Push(gtx.Ops)
	vpGtx := gtx
	vpGtx.Constraints = layout.Exact(image.Pt(vpW, bodyH))
	p.layoutSingle3DCanvas(vpGtx, th, vpW, bodyH)
	vpClip.Pop()

	// Draggable 6dp vertical splitter with CursorColResize and 1px hairline at rest / 2px Signal Orange on hover/drag.
	spOff := op.Offset(image.Pt(vpW, 0)).Push(gtx.Ops)
	spClip := clip.Rect{Max: image.Pt(splitW, bodyH)}.Push(gtx.Ops)
	pointer.CursorColResize.Add(gtx.Ops)
	spGtx := gtx
	spGtx.Constraints = layout.Exact(image.Pt(splitW, bodyH))
	var dx int
	p.ws.splitDrag.LayoutVertical(spGtx, th, &dx)
	if dx != 0 && availW > 0 {
		_, _, p.ws.splitRatio = ClampSplitWorkspaceWidths(bodyW, splitW, p.ws.splitRatio+float64(dx)/float64(availW), max(gtx.Metric.PxPerDp, 1))
	}
	spClip.Pop()
	spOff.Pop()

	// Right pane: Live interactive Cockpit & Vehicle Systems Studio.
	cpOff := op.Offset(image.Pt(vpW+splitW, 0)).Push(gtx.Ops)
	cpClip := clip.Rect{Max: image.Pt(cockpitW, bodyH)}.Push(gtx.Ops)
	cpGtx := gtx
	cpGtx.Constraints = layout.Exact(image.Pt(cockpitW, bodyH))
	p.ensureCockpitPanel().Layout(cpGtx, th)
	cpClip.Pop()
	cpOff.Pop()
}

// layoutQuadCADWorkspace renders a crisp 4-pane orthographic/3D CAD grid
// (ISO | TOP / PORT | FRONT) separated by 1px BorderStrong hairlines.
func (p *ViewportPanel) layoutQuadCADWorkspace(gtx layout.Context, th *theme.Theme, bodyW, bodyH int) {
	if bodyW < 320 || bodyH < 200 {
		p.layoutSingle3DCanvas(gtx, th, bodyW, bodyH)
		return
	}

	// Optional bottom Section Cut slider bar when active in Quad CAD.
	secH := 0
	if p.ctrl.Viewport.ShowSectionBar || p.ctrl.SliceActive {
		secH = gtx.Dp(unit.Dp(28))
	}
	gridH := max(120, bodyH-secH)
	halfW := (bodyW - 1) / 2
	rightW := bodyW - 1 - halfW
	halfH := (gridH - 1) / 2
	botH := gridH - 1 - halfH

	type quadSpec struct {
		label  string
		preset camera.Preset
		ortho  bool
		rect   image.Rectangle
		accent bool
	}
	specs := [4]quadSpec{
		{"ISO · PERSP", camera.PresetIso, false, image.Rect(0, 0, halfW, halfH), true},
		{"TOP · ORTHO", camera.PresetTop, true, image.Rect(halfW+1, 0, halfW+1+rightW, halfH), false},
		{"PORT · ORTHO", camera.PresetLeft, true, image.Rect(0, halfH+1, halfW, halfH+1+botH), false},
		{"FRONT · ORTHO", camera.PresetFront, true, image.Rect(halfW+1, halfH+1, halfW+1+rightW, halfH+1+botH), false},
	}

	pal := makeCADOverlayPalette(th)
	renderScene := p.ctrl.SceneWithFocus(p.ctrl.Scene())

	for i, sp := range specs {
		pw, ph := sp.rect.Dx(), sp.rect.Dy()
		if pw < 16 || ph < 16 {
			continue
		}
		aspect := float64(pw) / float64(ph)
		cam := p.buildQuadPaneCamera(sp.preset, sp.ortho, aspect)
		imgOp := p.renderQuadPane(i, renderScene, cam, pw, ph, th.Dark)

		pOff := op.Offset(sp.rect.Min).Push(gtx.Ops)
		pClip := clip.Rect{Max: image.Pt(pw, ph)}.Push(gtx.Ops)

		imgOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)

		// Project active engineering overlays into each quad pane accurately.
		pGtx := gtx
		pGtx.Constraints = layout.Exact(image.Pt(pw, ph))
		if p.ctrl.SliceActive {
			p.drawSectionCutCanvasPlane(pGtx, th, cam, pal, pw, ph)
		}
		if p.ctrl.Viewport.ShowVectors {
			p.drawPhysicsVectorsOverlay(pGtx, th, cam, pal, pw, ph)
		}
		if p.ctrl.Viewport.ShowCGNP {
			p.drawCGNPOverlay(pGtx, th, cam, pal, pw, ph)
		}

		// Crisp machined pane title tag top-left.
		tagAccent := pal.plateBorder
		if sp.accent {
			tagAccent = pal.signalOrange
		}
		drawQuadPaneBadge(pGtx, th, pal, sp.label, tagAccent)

		pClip.Pop()
		pOff.Pop()
	}

	// Crisp 1px crosshair hairlines separating the 4 CAD panes.
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{
		Min: image.Pt(halfW, 0),
		Max: image.Pt(halfW+1, gridH),
	}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{
		Min: image.Pt(0, halfH),
		Max: image.Pt(bodyW, halfH+1),
	}.Op())

	if secH > 0 {
		p.layoutSectionCutBar(gtx, th, bodyW, bodyH)
	}
}

func (p *ViewportPanel) buildQuadPaneCamera(preset camera.Preset, ortho bool, aspect float64) camera.State {
	cam := camera.DefaultIso()
	cam.Snap(preset)
	if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
		cam.FitBBoxAspect(sc.Primary.BBox, aspect)
		cam.Snap(preset)
	}
	if ortho {
		fovRad := cam.FOVDeg * math.Pi / 180.0
		if fovRad <= 0.05 {
			fovRad = 40.0 * math.Pi / 180.0
		}
		cam.OrthoHalfH = cam.Distance * math.Tan(fovRad*0.5) * 0.92
		cam.Proj = camera.Orthographic
	} else {
		cam.Proj = camera.Perspective
	}
	return cam
}

func (p *ViewportPanel) renderQuadPane(
	idx int,
	renderScene *scene.Scene,
	cam camera.State,
	pw, ph int,
	darkTheme bool,
) paint.ImageOp {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()

	pane := &p.ws.quadPanes[idx]
	effectiveShading := p.ctrl.Shading
	if effectiveShading == swrast.ShadingPathTrace {
		// Use fast crisp PBR raster in 4-pane Quad CAD so all 4 panes stay fluid.
		effectiveShading = swrast.ShadingMatte
	}
	key := viewportCacheKey{
		sceneVersion:    p.ctrl.SceneVersion(),
		camera:          cam,
		shading:         effectiveShading,
		viewportShading: p.ctrl.ViewportShading,
		colormap:        p.ctrl.Colormap,
		showMachCone:    p.ctrl.ShowMachCone,
		showRCSOverlay:  p.ctrl.ShowRCSOverlay,
		sliceActive:     p.ctrl.SliceActive,
		sliceX:          p.ctrl.SliceX,
		physW:           pw,
		physH:           ph,
		darkTheme:       darkTheme,
	}
	if pane.valid && pane.key == key {
		return pane.op
	}

	var slicePtr *[4]float32
	if p.ctrl.SliceActive {
		sp := [4]float32{1, 0, 0, -p.ctrl.SliceX}
		slicePtr = &sp
	}
	opts := swrast.Options{
		Width:        pw,
		Height:       ph,
		Camera:       cam,
		Shading:      effectiveShading,
		ColormapName: p.ctrl.Colormap,
		ShowColorbar: false,
		ShowMarkers:  false,
		ShowTriad:    true,
		SlicePlane:   slicePtr,
		DarkTheme:    darkTheme,
		HalfRes:      false,
		SSAA2x:       false,
		FXAA:         p.vk == nil,
	}

	var outImg *image.RGBA
	if p.vk != nil {
		p.vk.SetViewportShadingMode(p.ctrl.ViewportShading)
		if img, err := p.vk.Render(pane.img, renderScene, opts, p.ctrl.SceneVersion()); err == nil {
			pane.img = img
			outImg = img
		} else {
			fmt.Fprintf(os.Stderr, "[aperture/gpuvk] quad pane fallback to CPU swrast: %v\n", err)
		}
	}
	if outImg == nil {
		if pane.fb == nil || pane.fb.Width != pw || pane.fb.Height != ph {
			pane.fb = swrast.NewFramebuffer(pw, ph)
		}
		swrast.Render(pane.fb, renderScene, opts)
		outImg = pane.fb.Image
	}

	pane.op = paint.NewImageOp(outImg)
	pane.key = key
	pane.valid = true
	return pane.op
}

func drawQuadPaneBadge(gtx layout.Context, th *theme.Theme, pal cadOverlayPalette, title string, accent color.NRGBA) {
	macro := op.Record(gtx.Ops)
	tgtx := gtx
	tgtx.Constraints.Min = image.Point{}
	tgtx.Constraints.Max = image.Pt(200, gtx.Dp(unit.Dp(24)))
	lbl := material.Body2(th.Mat, title)
	lbl.TextSize = unit.Sp(12)
	lbl.Font.Weight = font.SemiBold
	lbl.Color = pal.inkPrimary
	lbl.MaxLines = 1
	td := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(7), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(tgtx, lbl.Layout)
	call := macro.Stop()

	w := td.Size.X
	h := max(td.Size.Y, gtx.Dp(unit.Dp(20)))
	off := op.Offset(image.Pt(gtx.Dp(unit.Dp(8)), gtx.Dp(unit.Dp(8)))).Push(gtx.Ops)
	rect := image.Rect(0, 0, w, h)
	paint.FillShape(gtx.Ops, pal.plateBg, clip.Rect(rect).Op())
	paint.FillShape(gtx.Ops, accent, clip.Rect{Max: image.Pt(2, h)}.Op())
	paint.FillShape(gtx.Ops, pal.plateBorder, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
	call.Add(gtx.Ops)
	off.Pop()
}
