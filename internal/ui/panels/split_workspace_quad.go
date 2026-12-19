package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

func isValidQuadPane(idx int) bool {
	return idx >= 0 && idx < len(quadPaneSpecs)
}

func isFiniteQuadCamera(c camera.State) bool {
	vals := []float64{
		c.Target.X, c.Target.Y, c.Target.Z,
		c.Distance, c.YawRad, c.PitchRad, c.FOVDeg, c.OrthoHalfH,
	}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return c.Distance > 0
}

func (p *ViewportPanel) ensureQuadPaneCamera(idx int, aspect float64) camera.State {
	if !isValidQuadPane(idx) {
		return camera.DefaultIso()
	}
	if aspect <= 0 || math.IsNaN(aspect) || math.IsInf(aspect, 0) {
		aspect = 16.0 / 9.0
	}
	pane := &p.ws.quadPanes[idx]
	pane.lastAspect = aspect
	if !pane.camInit {
		sp := quadPaneSpecs[idx]
		pane.cam = p.buildQuadPaneCamera(sp.preset, sp.ortho, aspect)
		pane.camInit = true
	}
	return pane.cam
}

// QuadPaneCamera returns the independent camera state for quad pane idx (0..3).
func (p *ViewportPanel) QuadPaneCamera(idx int) (camera.State, bool) {
	if p == nil || !isValidQuadPane(idx) {
		return camera.State{}, false
	}
	aspect := p.ws.quadPanes[idx].lastAspect
	if aspect <= 0 {
		aspect = 16.0 / 9.0
	}
	return p.ensureQuadPaneCamera(idx, aspect), true
}

// SetQuadPaneCamera updates quad pane idx's independent camera after finite-value validation.
func (p *ViewportPanel) SetQuadPaneCamera(idx int, cam camera.State) bool {
	if p == nil || !isValidQuadPane(idx) || !isFiniteQuadCamera(cam) {
		return false
	}
	pane := &p.ws.quadPanes[idx]
	pane.cam = cam
	pane.camInit = true
	pane.cache.valid = false
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyCamera)
	}
	return true
}

// ResetQuadPaneCamera fits and resets quad pane idx to its default preset.
func (p *ViewportPanel) ResetQuadPaneCamera(idx int) {
	if p == nil || !isValidQuadPane(idx) {
		return
	}
	pane := &p.ws.quadPanes[idx]
	aspect := pane.lastAspect
	if aspect <= 0 {
		aspect = 16.0 / 9.0
	}
	sp := quadPaneSpecs[idx]
	pane.cam = p.buildQuadPaneCamera(sp.preset, sp.ortho, aspect)
	pane.camInit = true
	pane.cache.valid = false
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyCamera)
	}
}

// ResetAllQuadPaneCameras resets all 4 quad pane cameras to their default fitted poses.
func (p *ViewportPanel) ResetAllQuadPaneCameras() {
	for i := 0; i < len(quadPaneSpecs); i++ {
		p.ResetQuadPaneCamera(i)
	}
}

// ActiveQuadPane returns the currently active quad pane index (0..3).
func (p *ViewportPanel) ActiveQuadPane() int {
	if p == nil || !isValidQuadPane(p.ws.activeQuadPane) {
		return QuadPaneIso
	}
	return p.ws.activeQuadPane
}

// SetActiveQuadPane sets the active quad pane index (0..3).
func (p *ViewportPanel) SetActiveQuadPane(idx int) {
	if p == nil || !isValidQuadPane(idx) {
		return
	}
	p.ws.activeQuadPane = idx
}

// MaximizedQuadPane returns the maximized pane index (0..3), or -1 when all 4 panes are visible.
func (p *ViewportPanel) MaximizedQuadPane() int {
	if p == nil || !p.ws.quadMaximized || !isValidQuadPane(p.ws.quadMaxIdx) {
		return -1
	}
	return p.ws.quadMaxIdx
}

// ToggleQuadPaneMaximize maximizes pane idx if not currently maximized, or restores
// the 4-pane grid if idx is already maximized. Returns the new MaximizedQuadPane index (-1 or 0..3).
func (p *ViewportPanel) ToggleQuadPaneMaximize(idx int) int {
	if p == nil || !isValidQuadPane(idx) {
		return -1
	}
	if p.ws.quadMaximized && p.ws.quadMaxIdx == idx {
		p.ws.quadMaximized = false
		p.ws.quadMaxIdx = 0
	} else {
		p.ws.quadMaximized = true
		p.ws.quadMaxIdx = idx
		p.ws.activeQuadPane = idx
	}
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
	return p.MaximizedQuadPane()
}

// RestoreQuadPanes restores the 4-pane Quad CAD grid from any maximized pane state.
func (p *ViewportPanel) RestoreQuadPanes() {
	if p == nil {
		return
	}
	p.ws.quadMaximized = false
	p.ws.quadMaxIdx = 0
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// PanQuadPane pans quad pane idx independently by screen-space pixel deltas.
func (p *ViewportPanel) PanQuadPane(idx int, dxPx, dyPx float64, pw, ph int) bool {
	if p == nil || !isValidQuadPane(idx) || ph <= 0 || math.IsNaN(dxPx) || math.IsNaN(dyPx) || math.IsInf(dxPx, 0) || math.IsInf(dyPx, 0) {
		return false
	}
	aspect := float64(max(pw, 1)) / float64(max(ph, 1))
	p.ensureQuadPaneCamera(idx, aspect)
	pane := &p.ws.quadPanes[idx]
	wpp := pane.cam.WorldPerPixel(ph, pane.cam.Distance)
	if math.IsNaN(wpp) || math.IsInf(wpp, 0) || wpp <= 0 {
		return false
	}
	pane.cam.PanWorld(dxPx*wpp, dyPx*wpp)
	pane.cache.valid = false
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyCamera)
	}
	return true
}

// ZoomQuadPane zooms quad pane idx independently via a scroll wheel delta.
func (p *ViewportPanel) ZoomQuadPane(idx int, scrollY float32) bool {
	if p == nil || !isValidQuadPane(idx) || scrollY == 0 {
		return false
	}
	pane := &p.ws.quadPanes[idx]
	aspect := pane.lastAspect
	if aspect <= 0 {
		aspect = 16.0 / 9.0
	}
	p.ensureQuadPaneCamera(idx, aspect)
	factor := ViewportScrollZoomFactor(scrollY)
	pane.cam.Zoom(factor)
	pane.cache.valid = false
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyCamera)
	}
	return true
}

// OrbitQuadPane orbits perspective quad pane idx independently. Locked orthographic
// panes return false so orthographic views remain axis-aligned.
func (p *ViewportPanel) OrbitQuadPane(idx int, dxPx, dyPx float64) bool {
	if p == nil || !isValidQuadPane(idx) || quadPaneSpecs[idx].ortho {
		return false
	}
	if math.IsNaN(dxPx) || math.IsNaN(dyPx) || math.IsInf(dxPx, 0) || math.IsInf(dyPx, 0) {
		return false
	}
	pane := &p.ws.quadPanes[idx]
	aspect := pane.lastAspect
	if aspect <= 0 {
		aspect = 16.0 / 9.0
	}
	p.ensureQuadPaneCamera(idx, aspect)
	const orbitRadPerPx = 0.0042
	pane.cam.Orbit(-dxPx*orbitRadPerPx, dyPx*orbitRadPerPx)
	pane.cache.valid = false
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyCamera)
	}
	return true
}

// PickQuadPaneAt resolves component and primitive pick IDs at pane-local pixel (x, y)
// using pane idx's independent camera and framebuffer.
func (p *ViewportPanel) PickQuadPaneAt(idx, x, y int) (uint32, uint32) {
	if p == nil || p.ctrl == nil || !isValidQuadPane(idx) {
		return 0, 0
	}
	pane := &p.ws.quadPanes[idx]
	pw, ph := pane.lastW, pane.lastH
	if pw < 16 || ph < 16 {
		pw, ph = 320, 240
	}
	return p.pickQuadPaneAt(idx, x, y, pw, ph)
}

func (p *ViewportPanel) pickQuadPaneAt(idx, x, y, pw, ph int) (uint32, uint32) {
	if p == nil || p.ctrl == nil || !isValidQuadPane(idx) || pw < 16 || ph < 16 {
		return 0, 0
	}
	if x < 0 || y < 0 || x >= pw || y >= ph {
		return 0, 0
	}
	cam := p.ensureQuadPaneCamera(idx, float64(pw)/float64(ph))
	renderScene := p.ctrl.SceneWithFocus(p.ctrl.Scene())

	p.renderMu.Lock()
	defer p.renderMu.Unlock()

	pane := &p.ws.quadPanes[idx]
	if backend := p.activeBackendLocked(); backend != nil {
		if p.ws.lastVKPickPane != idx || !pane.cache.valid || p.ws.lastVKPickKey != pane.cache.key {
			opts := p.quadRenderOpts(cam, pw, ph, false)
			backend.SetViewportShadingMode(p.ctrl.ViewportShading)
			if img, err := backend.Render(pane.cache.img, renderScene, opts, p.ctrl.GeomVersion()); err == nil {
				pane.cache.img = img
				p.ws.lastVKPickPane = idx
				p.ws.lastVKPickKey = pane.cache.key
			}
		}
		return backend.PickAt(x, y)
	}
	if pane.cache.fb == nil || pane.cache.fb.Width != pw || pane.cache.fb.Height != ph {
		pane.cache.fb = swrast.NewFramebuffer(pw, ph)
		opts := p.quadRenderOpts(cam, pw, ph, true)
		swrast.Render(pane.cache.fb, renderScene, opts)
	}
	return pane.cache.fb.PickAt(x, y)
}

// RouteQuadPaneHitTest routes a hit test at pane-local coordinates (pos) inside quad pane idx,
// checking active transform gizmo handles first and falling back to 3D component/hardware picking.
func (p *ViewportPanel) RouteQuadPaneHitTest(idx int, pos f32.Point, pw, ph int) (compID uint32, hwID string, gizmoAxis int) {
	gizmoAxis = gizmoHitNone
	if p == nil || p.ctrl == nil || !isValidQuadPane(idx) || pw < 16 || ph < 16 {
		return 0, "", gizmoHitNone
	}
	cam := p.ensureQuadPaneCamera(idx, float64(pw)/float64(ph))
	if p.ctrl.SelectionCount() > 0 && p.ctrl.GizmoOverlayVisible() {
		if hit, ok := p.hitTestActiveGizmo(cam, pos, pw, ph); ok {
			return 0, "", hit
		}
	}
	cid, _ := p.pickQuadPaneAt(idx, int(pos.X), int(pos.Y), pw, ph)
	if axis, isGizmo := pick.IsGizmoComp(cid); isGizmo && p.ctrl.SelectionCount() > 0 && p.ctrl.GizmoOverlayVisible() {
		return 0, "", axis
	}
	if cid != 0 {
		return cid, p.ctrl.ResolveHardwareIDByCompID(cid), gizmoHitNone
	}
	return 0, "", gizmoHitNone
}

func (p *ViewportPanel) layoutSingleQuadPane(
	pGtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	renderScene *scene.Scene,
	idx, pw, ph int,
	maximized bool,
) {
	if pw < 16 || ph < 16 || !isValidQuadPane(idx) {
		return
	}
	pane := &p.ws.quadPanes[idx]
	pane.lastW = pw
	pane.lastH = ph
	cam := p.ensureQuadPaneCamera(idx, float64(pw)/float64(ph))

	paneArea := clip.Rect{Max: image.Pt(pw, ph)}.Push(pGtx.Ops)
	event.Op(pGtx.Ops, &pane.dragTag)
	p.handleQuadPanePointer(pGtx, idx, pw, ph)
	cam = pane.cam

	imgOp := p.renderQuadPane(idx, renderScene, cam, pw, ph, th.Dark)
	imgOp.Add(pGtx.Ops)
	paint.PaintOp{}.Add(pGtx.Ops)

	if p.ctrl.SliceActive {
		p.drawSectionCutCanvasPlane(pGtx, th, cam, pal, pw, ph)
	}
	if p.ctrl.Viewport.ShowVectors {
		p.drawPhysicsVectorsOverlay(pGtx, th, cam, pal, pw, ph)
	}
	if p.ctrl.Viewport.ShowCGNP {
		p.drawCGNPOverlay(pGtx, th, cam, pal, pw, ph)
	}
	if p.ctrl.SelectionCount() > 0 && p.ctrl.GizmoOverlayVisible() {
		p.drawTransformGizmoOverlay(pGtx, th, cam, pal, pw, ph, 0)
	}

	if idx == p.ActiveQuadPane() {
		paint.FillShape(pGtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(pw, 2)}.Op())
	}

	sp := quadPaneSpecs[idx]
	tagAccent := pal.plateBorder
	if sp.accent || idx == p.ActiveQuadPane() {
		tagAccent = pal.signalOrange
	}
	p.drawQuadPaneHeader(pGtx, th, pal, idx, sp.label, tagAccent, maximized)
	paneArea.Pop()
}

func (p *ViewportPanel) handleQuadPanePointer(gtx layout.Context, idx, pw, ph int) {
	pane := &p.ws.quadPanes[idx]
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	gizmoDragDirty := false

	for {
		ev, ok := gtx.Event(ViewportPointerFilter(&pane.dragTag))
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			p.ws.activeQuadPane = idx
			pane.dragging = true
			pane.pressPos = pe.Position
			pane.lastPos = pe.Position
			pane.dragMovedPx = 0
			pane.pressOnEmpty = false
			pane.gizmoActive = false
			isSecondary := pe.Buttons.Contain(pointer.ButtonSecondary) || pe.Buttons.Contain(pointer.ButtonTertiary)
			pane.panMode = isSecondary || quadPaneSpecs[idx].ortho

			if !isSecondary {
				cid, _, hitAxis := p.RouteQuadPaneHitTest(idx, pe.Position, pw, ph)
				if hitAxis != gizmoHitNone {
					savedCam := p.ctrl.Camera
					p.ctrl.Camera = pane.cam
					p.beginGizmoDragAt(hitAxis, pe.Position, pw, ph)
					p.ctrl.Camera = savedCam
					pane.gizmoActive = p.gizmoAxis >= 0
					pane.dragging = !pane.gizmoActive
				} else if cid != 0 {
					p.handlePickedComponentPress(cid, pe.Position, now, pw, ph)
				} else {
					pane.pressOnEmpty = true
				}
			}
			if p.ctrl != nil {
				p.ctrl.MarkDirty(app.DirtyCamera)
			}

		case pointer.Drag:
			dxPx := float64(pe.Position.X - pane.lastPos.X)
			dyPx := float64(pe.Position.Y - pane.lastPos.Y)
			pane.dragMovedPx += math.Hypot(dxPx, dyPx)

			if pane.gizmoActive && p.gizmoAxis >= 0 {
				if p.gizmoAxis >= gizmoHitPlaneXY && p.gizmoAxis <= gizmoHitPlaneYZ {
					fine := p.setGizmoFineDrag(pe.Modifiers)
					normal := gizmoPlaneNormal(p.gizmoAxis, p.gizmoDragBasis)
					if hitPt, ok := viewport.IntersectScreenRayWithPlane(pane.cam, pe.Position, pw, ph, p.gizmoDragOrigin, normal); ok && p.gizmoPlaneHasHit {
						delta := hitPt.Sub(p.gizmoPlaneStart)
						if fine {
							delta = delta.Scale(FineDragScale)
						}
						p.gizmoAccumVec = delta
					} else {
						axA, axB := viewport.GizmoPlaneAxes(p.gizmoAxis)
						dA := projectGizmoDirDelta(pane.cam, p.gizmoDragOrigin, p.gizmoDragBasis[axA], dxPx, dyPx, pw, ph, fine)
						dB := projectGizmoDirDelta(pane.cam, p.gizmoDragOrigin, p.gizmoDragBasis[axB], dxPx, dyPx, pw, ph, fine)
						p.gizmoAccumVec = p.gizmoAccumVec.Add(p.gizmoDragBasis[axA].Scale(dA)).Add(p.gizmoDragBasis[axB].Scale(dB))
					}
					gizmoDragDirty = true
				} else if isGizmoAxisHit(p.gizmoAxis) {
					fine := p.setGizmoFineDrag(pe.Modifiers)
					p.gizmoAltSymmetric = pe.Modifiers.Contain(key.ModAlt)
					dir := gizmoAxisDir(p.gizmoAxis, p.gizmoDragBasis)
					if p.gizmoMode == "rotate" {
						dDeg := viewport.ComputeGizmoRingRotateDeg(pane.cam, p.gizmoDragOrigin, dir, pane.lastPos, pe.Position, pw, ph, false)
						p.gizmoAccumM += dDeg / 25.0
					} else {
						p.gizmoAccumM += projectGizmoDirDelta(pane.cam, p.gizmoDragOrigin, dir, dxPx, dyPx, pw, ph, fine)
					}
					gizmoDragDirty = true
				}
				pane.lastPos = pe.Position
			} else if pane.dragging {
				if pane.panMode {
					p.PanQuadPane(idx, dxPx, dyPx, pw, ph)
				} else {
					p.OrbitQuadPane(idx, dxPx, dyPx)
				}
				pane.lastPos = pe.Position
			}
			if p.ctrl != nil {
				p.ctrl.MarkDirty(app.DirtyCamera)
			}

		case pointer.Release:
			if pane.gizmoActive && p.gizmoAxis >= 0 {
				p.finishGizmoDrag(true)
			} else if pane.pressOnEmpty && pane.dragMovedPx <= 4.0 && p.ctrl.SelectionCount() > 0 {
				p.ctrl.SetSelection(0, "", true)
			}
			pane.dragging = false
			pane.panMode = false
			pane.pressOnEmpty = false
			pane.gizmoActive = false
			if p.ctrl != nil {
				p.ctrl.MarkDirty(app.DirtyCamera)
			}

		case pointer.Cancel:
			if pane.gizmoActive && p.gizmoAxis >= 0 {
				p.finishGizmoDrag(false)
			}
			pane.dragging = false
			pane.panMode = false
			pane.pressOnEmpty = false
			pane.gizmoActive = false
			gizmoDragDirty = false
			if p.ctrl != nil {
				p.ctrl.MarkDirty(app.DirtyCamera)
			}

		case pointer.Scroll:
			delta := pe.Scroll.Y
			if delta == 0 {
				delta = pe.Scroll.X
			}
			if p.ZoomQuadPane(idx, delta) {
				p.ws.activeQuadPane = idx
			}
		}
	}

	if gizmoDragDirty && p.gizmoAxis >= 0 {
		p.previewGizmoDrag()
	}
}

func (p *ViewportPanel) buildQuadPaneCamera(preset camera.Preset, ortho bool, aspect float64) camera.State {
	cam := camera.DefaultIso()
	cam.Snap(preset)
	if p.ctrl != nil {
		if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
			cam.FitBBoxAspect(sc.Primary.BBox, aspect)
			cam.Snap(preset)
		}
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

func (p *ViewportPanel) quadRenderOpts(cam camera.State, pw, ph int, darkTheme bool) swrast.Options {
	effectiveShading := p.ctrl.Shading
	if effectiveShading == swrast.ShadingPathTrace {
		effectiveShading = swrast.ShadingMatte
	}
	var slicePtr *[4]float32
	if p.ctrl.SliceActive {
		sp := [4]float32{1, 0, 0, -p.ctrl.SliceX}
		slicePtr = &sp
	}
	return swrast.Options{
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
		FXAA:         isBackendFallback(p.activeBackendLocked()),
	}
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

	pane := &p.ws.quadPanes[idx].cache
	effectiveShading := p.ctrl.Shading
	if effectiveShading == swrast.ShadingPathTrace {
		effectiveShading = swrast.ShadingMatte
	}
	var fComp, fSym uint32
	fDimQ := uint16(1000)
	if renderScene != nil && (renderScene.FocusCompID != 0 || renderScene.FocusHardwareID != "") && renderScene.FocusDimAlpha > 0 && renderScene.FocusDimAlpha < 0.99 {
		fComp = renderScene.FocusCompID
		fSym = renderScene.FocusSymCompID
		q := int(math.Round(float64(renderScene.FocusDimAlpha) * 1000.0))
		if q < 0 {
			q = 0
		} else if q > 1000 {
			q = 1000
		}
		fDimQ = uint16(q)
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
		focusCompID:     fComp,
		focusSymCompID:  fSym,
		focusDimQuant:   fDimQ,
		physW:           pw,
		physH:           ph,
		darkTheme:       darkTheme,
	}
	if pane.valid && pane.key == key {
		return pane.op
	}

	opts := p.quadRenderOpts(cam, pw, ph, darkTheme)

	var outImg *image.RGBA
	if backend := p.activeBackendLocked(); backend != nil {
		backend.SetViewportShadingMode(p.ctrl.ViewportShading)
		if img, err := backend.Render(pane.img, renderScene, opts, p.ctrl.GeomVersion()); err == nil {
			pane.img = img
			outImg = img
			p.ws.lastVKPickPane = idx
			p.ws.lastVKPickKey = key
		} else {
			fmt.Fprintf(os.Stderr, "[aperture/render] quad pane fallback to CPU swrast: %v\n", err)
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

func (p *ViewportPanel) drawQuadPaneHeader(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	idx int,
	title string,
	accent color.NRGBA,
	maximized bool,
) {
	pane := &p.ws.quadPanes[idx]
	maxLabel := "Max"
	if maximized {
		maxLabel = "Restore"
	}

	off := op.Offset(image.Pt(gtx.Dp(unit.Dp(8)), gtx.Dp(unit.Dp(8)))).Push(gtx.Ops)
	tgtx := gtx
	tgtx.Constraints.Min = image.Point{}
	tgtx.Constraints.Max = image.Pt(max(180, gtx.Constraints.Max.X-gtx.Dp(unit.Dp(16))), gtx.Dp(unit.Dp(28)))
	components.GlassSurface(tgtx, th, components.GlassOpts{
		Radius:   th.RadiusPill,
		NoShadow: true,
		Padding:  layout.Inset{Left: unit.Dp(8), Right: unit.Dp(4), Top: unit.Dp(2), Bottom: unit.Dp(2)},
	}, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dot := max(4, gtx.Dp(unit.Dp(6)))
				paint.FillShape(gtx.Ops, accent, clip.UniformRRect(image.Rect(0, 0, dot, dot), dot/2).Op(gtx.Ops))
				return layout.Dimensions{Size: image.Pt(dot, dot)}
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, title)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = pal.inkPrimary
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &pane.fitClick, "Fit", components.ButtonGhost, components.ButtonCompact, false, func() {
					p.ResetQuadPaneCamera(idx)
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &pane.maxClick, maxLabel, components.ButtonGhost, components.ButtonCompact, maximized, func() {
					p.ToggleQuadPaneMaximize(idx)
				})
			}),
		)
	})
	off.Pop()
}
