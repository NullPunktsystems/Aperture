package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"

	"gioui.org/font"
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
	modeSingle widget.Clickable
	modeSplit  widget.Clickable
	modeQuad   widget.Clickable

	ovCGNP      widget.Clickable
	ovVectors   widget.Clickable
	ovPipes     widget.Clickable
	ovGizmo     widget.Clickable
	ovSection   widget.Clickable
	ovFlightHUD widget.Clickable

	firstRunDismiss widget.Clickable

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

// layoutViewportHeaderBar renders the flush edge-to-edge machined viewport header bar
// containing the 3-way view-mode switcher (Single 3D | 3D + Cockpit Live | Quad CAD)
// and the on-canvas overlay toggle strip (CG/NP, Vectors, Pipes/Harness, Gizmo, Section, Flight HUD).
func (p *ViewportPanel) layoutViewportHeaderBar(gtx layout.Context, th *theme.Theme, physW int) int {
	if p.ctrl == nil || physW < 260 {
		return 0
	}
	c := p.ctrl
	stripH := gtx.Dp(unit.Dp(26))
	isNarrow := physW < gtx.Dp(unit.Dp(960))
	lblSplit := "3D + Cockpit Live"
	lblPipes := "Pipes/Harness"
	lblHUD := "Flight HUD"
	if isNarrow {
		lblSplit = "3D + Cockpit"
		lblPipes = "Pipes"
		lblHUD = "HUD"
	}

	mode := c.Viewport.LayoutMode
	flightHUDOn := c.Viewport.ShowFlightHUD || c.LiveFlyActive
	sectionOn := c.Viewport.ShowSectionBar || c.SliceActive

	layoutLeft := func(gtx layout.Context) layout.Dimensions {
		return dockedShadingSegmented(gtx, th, stripH,
			[3]*widget.Clickable{&p.ws.modeSingle, &p.ws.modeSplit, &p.ws.modeQuad},
			[3]string{"Single 3D", lblSplit, "Quad CAD"},
			[3]bool{
				mode == app.ViewModeSingle,
				mode == app.ViewModeSplitCockpit,
				mode == app.ViewModeQuadCAD,
			},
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
	}

	layoutRight := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolButton(gtx, th, &p.ws.ovCGNP, "CG/NP", c.Viewport.ShowCGNP, stripH, func() {
					c.Viewport.ShowCGNP = !c.Viewport.ShowCGNP
					c.MarkDirty(app.DirtyLayout)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolButton(gtx, th, &p.ws.ovVectors, "Vectors", c.Viewport.ShowVectors, stripH, func() {
					c.Viewport.ShowVectors = !c.Viewport.ShowVectors
					c.MarkDirty(app.DirtyLayout)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolButton(gtx, th, &p.ws.ovPipes, lblPipes, c.Viewport.ShowPipesHarness, stripH, func() {
					c.Viewport.ShowPipesHarness = !c.Viewport.ShowPipesHarness
					c.MarkDirty(app.DirtyLayout)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolSep(gtx, th, stripH)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolButton(gtx, th, &p.ws.ovGizmo, "Gizmo", c.GizmoOverlayVisible(), stripH, func() {
					c.SetGizmoOverlayVisible(!c.GizmoOverlayVisible())
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolButton(gtx, th, &p.ws.ovSection, "Section", sectionOn, stripH, func() {
					next := !sectionOn
					c.Viewport.ShowSectionBar = next
					c.SliceActive = next
					if next {
						minX, maxX := c.AirframeXBounds()
						if float64(c.SliceX) <= minX || float64(c.SliceX) >= maxX {
							c.SliceX = float32(minX + 0.48*(maxX-minX))
						}
					}
					c.MarkDirty(app.DirtyCamera | app.DirtyLayout)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolSep(gtx, th, stripH)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolButton(gtx, th, &p.ws.ovFlightHUD, lblHUD, flightHUDOn, stripH, func() {
					if c.LiveFlyActive {
						c.StopLiveFlight()
						c.Viewport.ShowFlightHUD = false
					} else {
						c.Viewport.ShowFlightHUD = !c.Viewport.ShowFlightHUD
					}
					c.MarkDirty(app.DirtyLayout)
				})
			}),
		)
	}

	padX := gtx.Dp(unit.Dp(4))
	singleRow := physW >= gtx.Dp(unit.Dp(760))
	if singleRow {
		paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(physW, stripH)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, stripH-1), Max: image.Pt(physW, stripH)}.Op())
		hgtx := gtx
		hgtx.Constraints = layout.Exact(image.Pt(physW, stripH))
		layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(hgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(layoutLeft),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
				layout.Rigid(layoutRight),
			)
		})
		return stripH
	}

	totalH := 2 * stripH
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(physW, totalH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, stripH-1), Max: image.Pt(physW, stripH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, totalH-1), Max: image.Pt(physW, totalH)}.Op())

	r1Gtx := gtx
	r1Gtx.Constraints = layout.Exact(image.Pt(max(120, physW-2*padX), stripH))
	r1Off := op.Offset(image.Pt(padX, 0)).Push(gtx.Ops)
	layoutLeft(r1Gtx)
	r1Off.Pop()

	r2Gtx := gtx
	r2Gtx.Constraints = layout.Exact(image.Pt(max(120, physW-2*padX), stripH))
	r2Off := op.Offset(image.Pt(padX, stripH)).Push(gtx.Ops)
	layoutRight(r2Gtx)
	r2Off.Pop()
	return totalH
}

// layoutFirstRunGuideBar renders the calm 1-line dismissible onboarding hint bar
// at the top of the 3D viewport in Standard mode (zero modal popup, zero orange spam).
func (p *ViewportPanel) layoutFirstRunGuideBar(gtx layout.Context, th *theme.Theme, physW, yOff int) int {
	barH := gtx.Dp(unit.Dp(26))
	st := op.Offset(image.Pt(0, yOff)).Push(gtx.Ops)
	defer st.Pop()

	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(physW, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(physW, barH)}.Op())

	msg := "Start here: Click any part to edit · Drag to orbit · Scroll to zoom · Press Ctrl+K to find any tool"
	if physW < gtx.Dp(unit.Dp(760)) {
		msg = "Start here: Click part to edit · Drag to orbit · Ctrl+K for tools"
	}

	bgtx := gtx
	bgtx.Constraints = layout.Exact(image.Pt(physW, barH))
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(6)}.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				macro := op.Record(gtx.Ops)
				mgtx := gtx
				mgtx.Constraints.Min = image.Point{}
				lbl := material.Body2(th.Mat, msg)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				lbl.MaxLines = 1
				dims := lbl.Layout(mgtx)
				call := macro.Stop()
				yOff := opticalCenterY(barH, dims)
				off := op.Offset(image.Pt(0, yOff)).Push(gtx.Ops)
				call.Add(gtx.Ops)
				off.Pop()
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, barH)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolButton(gtx, th, &p.ws.firstRunDismiss, "Dismiss", false, barH, func() {
					p.ctrl.DismissFirstRunGuide()
				})
			}),
		)
	})
	return barH
}

// layoutSplitCockpitWorkspace renders the live 3D Vulkan viewport alongside the live
// interactive CockpitSystemsPanel separated by a draggable industrial DragSplitter.
func (p *ViewportPanel) layoutSplitCockpitWorkspace(gtx layout.Context, th *theme.Theme, bodyW, bodyH int) {
	if bodyW < 420 || bodyH < 180 {
		p.layoutSingle3DCanvas(gtx, th, bodyW, bodyH)
		return
	}

	if p.ws.splitRatio <= 0 {
		p.ws.splitRatio = 0.50
	}
	splitW := gtx.Dp(unit.Dp(5))
	availW := max(2, bodyW-splitW)
	vpW := clampInt(int(float64(availW)*p.ws.splitRatio), int(float64(availW)*0.25), int(float64(availW)*0.75))
	cockpitW := max(1, availW-vpW)

	// Left pane: Live 3D Vulkan viewport.
	vpClip := clip.Rect{Max: image.Pt(vpW, bodyH)}.Push(gtx.Ops)
	vpGtx := gtx
	vpGtx.Constraints = layout.Exact(image.Pt(vpW, bodyH))
	p.layoutSingle3DCanvas(vpGtx, th, vpW, bodyH)
	vpClip.Pop()

	// Draggable 5dp vertical splitter with 1px hairline at rest / 2px Signal Orange on hover/drag.
	spOff := op.Offset(image.Pt(vpW, 0)).Push(gtx.Ops)
	spGtx := gtx
	spGtx.Constraints = layout.Exact(image.Pt(splitW, bodyH))
	var dx int
	p.ws.splitDrag.LayoutVertical(spGtx, th, &dx)
	if dx != 0 && availW > 0 {
		p.ws.splitRatio = clampF64(p.ws.splitRatio+float64(dx)/float64(availW), 0.25, 0.75)
	}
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
