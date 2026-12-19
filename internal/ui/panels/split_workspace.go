package panels

import (
	"image"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

// Quad CAD pane indices for the 4-pane interactive workspace.
const (
	QuadPaneIso   = 0
	QuadPaneTop   = 1
	QuadPanePort  = 2
	QuadPaneFront = 3
)

type quadPaneSpec struct {
	label  string
	preset camera.Preset
	ortho  bool
	accent bool
}

var quadPaneSpecs = [4]quadPaneSpec{
	{"ISO · PERSP", camera.PresetIso, false, true},
	{"TOP · ORTHO", camera.PresetTop, true, false},
	{"PORT · ORTHO", camera.PresetLeft, true, false},
	{"FRONT · ORTHO", camera.PresetFront, true, false},
}

type quadPaneCache struct {
	valid bool
	key   viewportCacheKey
	img   *image.RGBA
	fb    *swrast.Framebuffer
	op    paint.ImageOp
}

type quadPaneState struct {
	cam          camera.State
	camInit      bool
	lastAspect   float64
	lastW, lastH int

	dragTag      int
	maxClick     widget.Clickable
	fitClick     widget.Clickable
	dragging     bool
	panMode      bool
	pressOnEmpty bool
	gizmoActive  bool
	pressPos     f32.Point
	lastPos      f32.Point
	dragMovedPx  float64

	cache quadPaneCache
}

// viewportWorkspaceWidgets holds retained Gio state for the viewport header
// mode switcher, overlay toggles, live Cockpit split pane, and interactive Quad CAD panes.
type viewportWorkspaceWidgets struct {
	modeClicks [3]widget.Clickable

	ovCGNP    widget.Clickable
	ovVectors widget.Clickable
	ovPipes   widget.Clickable
	ovGizmo   widget.Clickable

	splitRatio     float64
	splitDrag      components.DragSplitter
	cockpitPanel   *CockpitSystemsPanel
	quadPanes      [4]quadPaneState
	activeQuadPane int
	quadMaximized  bool
	quadMaxIdx     int
	lastVKPickPane int
	lastVKPickKey  viewportCacheKey
}

func (p *ViewportPanel) ensureCockpitPanel() *CockpitSystemsPanel {
	if p.ws.cockpitPanel == nil {
		p.ws.cockpitPanel = NewCockpitSystemsPanel(p.ctrl)
	}
	return p.ws.cockpitPanel
}

// layoutViewportCluster wraps a viewport sub-bar control group in a floating
// Liquid Glass capsule container.
func layoutViewportCluster(gtx layout.Context, th *theme.Theme, content layout.Widget) layout.Dimensions {
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	return components.GlassSurface(cgtx, th, components.GlassOpts{
		Radius:   th.RadiusPill,
		NoShadow: true,
		Padding:  layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(2), Bottom: unit.Dp(2)},
	}, content)
}

// LayoutFloatingTopLeftControls renders the compact borderless inner content for the
// workbench's TopLeftSlot floating glass pill (Single 3D | Quad + CG/NP | Gizmo).
func (p *ViewportPanel) LayoutFloatingTopLeftControls(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p == nil || p.ctrl == nil {
		return layout.Dimensions{}
	}
	c := p.ctrl
	modeIdx := 0
	if c.Viewport.LayoutMode == app.ViewModeQuadCAD {
		modeIdx = 1
	}
	return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(gtx, th,
					[]string{"Single 3D", "Quad"},
					modeIdx,
					p.ws.modeClicks[:2],
					components.SegmentedOpts{HeightDp: unit.Dp(22)},
					func(idx int) {
						if idx == 1 {
							c.SetViewportLayoutMode(app.ViewModeQuadCAD)
						} else {
							c.SetViewportLayoutMode(app.ViewModeSingle)
						}
					},
				)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.ws.ovCGNP, "CG/NP", components.ButtonGhost, components.ButtonCompact, c.Viewport.ShowCGNP, func() {
					c.Viewport.ShowCGNP = !c.Viewport.ShowCGNP
					c.MarkDirty(app.DirtyLayout)
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.ws.ovGizmo, "Gizmo", components.ButtonGhost, components.ButtonCompact, c.GizmoOverlayVisible(), func() {
					c.SetGizmoOverlayVisible(!c.GizmoOverlayVisible())
				})
			}),
		)
	})
}

// layoutViewportHeaderBar renders the 28dp inset viewport sub-bar containing
// grouped pill clusters for the 3-way view-mode switcher (Single 3D | 3D + Cockpit Live | Quad CAD)
// and the compact overlay toggle cluster (CG/NP, Vectors, Pipes/Harness, Gizmo).
func (p *ViewportPanel) layoutViewportHeaderBar(gtx layout.Context, th *theme.Theme, physW int) int {
	if p.ctrl == nil || physW < 260 {
		return 0
	}
	c := p.ctrl
	stripH := gtx.Dp(unit.Dp(34))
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

	stripBg := th.Pal.BgWindow

	padX := gtx.Dp(unit.Dp(8))
	singleRow := physW >= gtx.Dp(unit.Dp(740))
	if singleRow {
		paint.FillShape(gtx.Ops, stripBg, clip.Rect{Max: image.Pt(physW, stripH)}.Op())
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
	return viewport.ClampSplitWorkspaceWidths(bodyW, splitW, ratio, pxPerDp)
}

// layoutSplitCockpitWorkspace renders the live 3D Vulkan viewport alongside the live
// interactive CockpitSystemsPanel separated by a draggable 6dp industrial DragSplitter.
func (p *ViewportPanel) layoutSplitCockpitWorkspace(gtx layout.Context, th *theme.Theme, bodyW, bodyH int) {
	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(bodyW, bodyH))
	viewport.LayoutSplitWorkspace(
		sgtx,
		th,
		&p.ws.splitRatio,
		&p.ws.splitDrag,
		func(lgtx layout.Context, lw, lh int) {
			p.layoutSingle3DCanvas(lgtx, th, lw, lh)
		},
		func(rgtx layout.Context, _, _ int) {
			p.ensureCockpitPanel().Layout(rgtx, th)
		},
	)
}

// layoutQuadCADWorkspace renders an interactive 4-pane orthographic/3D CAD grid
// (ISO | TOP / PORT | FRONT) with independent per-pane cameras, pan/zoom/pick/gizmo
// routing, and 1-click pane maximize/restore.
func (p *ViewportPanel) layoutQuadCADWorkspace(gtx layout.Context, th *theme.Theme, bodyW, bodyH int) {
	if bodyW < 320 || bodyH < 200 {
		p.layoutSingle3DCanvas(gtx, th, bodyW, bodyH)
		return
	}

	secH := 0
	if p.ctrl.Viewport.ShowSectionBar || p.ctrl.SliceActive {
		secH = gtx.Dp(unit.Dp(28))
	}
	gridH := max(120, bodyH-secH)

	pal := makeCADOverlayPalette(th)
	renderScene := p.ctrl.SceneWithFocus(p.ctrl.Scene())

	if maxIdx := p.MaximizedQuadPane(); maxIdx >= 0 {
		mgtx := gtx
		mgtx.Constraints = layout.Exact(image.Pt(bodyW, gridH))
		p.layoutSingleQuadPane(mgtx, th, pal, renderScene, maxIdx, bodyW, gridH, true)
	} else {
		ggtx := gtx
		ggtx.Constraints = layout.Exact(image.Pt(bodyW, gridH))
		viewport.LayoutQuadGrid(ggtx, th, func(pGtx layout.Context, i, pw, ph int) {
			p.layoutSingleQuadPane(pGtx, th, pal, renderScene, i, pw, ph, false)
		})
	}

	if secH > 0 {
		p.layoutSectionCutBar(gtx, th, bodyW, bodyH)
	}
}
