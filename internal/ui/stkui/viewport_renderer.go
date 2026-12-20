package stkui

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

type vpCacheKey struct {
	sceneVersion    uint64
	geomVersion     uint64
	cam             camera.State
	shading         swrast.ShadingMode
	viewportShading gpuvk.ViewportShadingMode
	layoutMode      uiapp.ViewportLayoutMode
	showMarkers     bool
	showGizmo       bool
	activeTool      string
	gizmoAxis       int
	selCount        int
	sliceActive     bool
	sliceX          float64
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
	shiftHeld      bool
	marqueeActive  bool
	marqueeStartX  float32
	marqueeStartY  float32
	marqueeEndX    float32
	marqueeEndY    float32
	gizmoAxis      int
	gizmoMode      string
	gizmoOrigin    math3d.Vec3
	gizmoAccum     float64
	lastX          float32
	lastY          float32
	lastScrollTime time.Time

	fpsWindowStart time.Time
	fpsWindowCount int
	displayFPS     float64
	renderMsEMA    float64
	onRightClick   func(x, y float32, onPart bool)
	onPartPicked   func(compID uint32, multi bool)
	onGizmoCommit  func(mode string, axis int, delta float64)
}

func newViewportEngine(ctrl *uiapp.Controller) *viewportEngine {
	return &viewportEngine{ctrl: ctrl, gizmoAxis: -1}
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

func (e *viewportEngine) setShiftHeld(held bool) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.shiftHeld = held
	e.mu.Unlock()
}

func (e *viewportEngine) isShiftHeld() bool {
	if e == nil {
		return false
	}
	e.mu.Lock()
	held := e.shiftHeld
	e.mu.Unlock()
	return held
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
	var commitMode string
	var commitAxis int = -1
	var commitDelta float64
	var cbRightClick func(x, y float32, onPart bool)
	var rightClickX, rightClickY float32
	var rightClickOnPart bool
	var cbPartPicked func(compID uint32, multi bool)
	var pickedID uint32
	var pickedMulti bool

	switch ev.Kind {
	case stk.PointerPrimaryClick:
		compID := e.pickAtLocked(int(ev.X), int(ev.Y))
		if _, isGizmo := pick.IsGizmoComp(compID); isGizmo {
			compID = 0
		}
		shiftHeld := ev.Modifiers.Contain(stk.ModShift) || e.shiftHeld
		if compID > 0 {
			hwID := e.ctrl.ResolveHardwareIDByCompID(compID)
			if shiftHeld {
				if hwID != "" {
					e.ctrl.ToggleSelection(0, hwID, true)
				} else {
					e.ctrl.ToggleSelection(compID, "", true)
				}
			} else {
				if hwID != "" {
					e.ctrl.SetMultiSelection(nil, []string{hwID}, false, true)
				} else {
					e.ctrl.SetMultiSelection([]uint32{compID}, nil, false, true)
				}
			}
			e.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera | uiapp.DirtySceneGeom)
			cbPartPicked = e.onPartPicked
			pickedID = compID
			pickedMulti = shiftHeld
			if a != nil {
				a.Invalidate()
			}
		} else if !shiftHeld {
			e.ctrl.SetMultiSelection(nil, nil, false, true)
			e.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
			cbPartPicked = e.onPartPicked
			pickedID = 0
			if a != nil {
				a.Invalidate()
			}
		}

	case stk.PointerSecondaryClick:
		compID := e.pickAtLocked(int(ev.X), int(ev.Y))
		if _, isGizmo := pick.IsGizmoComp(compID); isGizmo {
			compID = 0
		}
		if compID > 0 {
			hwID := e.ctrl.ResolveHardwareIDByCompID(compID)
			if !e.ctrl.IsComponentSelected(compID) && (hwID == "" || !e.ctrl.IsHardwareSelected(hwID)) {
				if hwID != "" {
					e.ctrl.SetMultiSelection(nil, []string{hwID}, false, true)
				} else {
					e.ctrl.SetMultiSelection([]uint32{compID}, nil, false, true)
				}
			}
			rightClickOnPart = true
		}
		cbRightClick = e.onRightClick
		rightClickX = ev.X
		rightClickY = ev.Y
		if a != nil {
			a.Invalidate()
		}

	case stk.PointerPress:
		e.lastX = ev.X
		e.lastY = ev.Y
		e.gizmoAxis = -1
		e.gizmoAccum = 0
		e.marqueeActive = false

		isPrimary := ev.Buttons.Contain(stk.ButtonPrimary)
		isSecondary := ev.Buttons.Contain(stk.ButtonSecondary)
		isMiddle := ev.Buttons.Contain(stk.ButtonTertiary)
		ctrlHeld := ev.Modifiers.Contain(stk.ModCtrl) || ev.Modifiers.Contain(stk.ModCommand)
		shiftHeld := ev.Modifiers.Contain(stk.ModShift) || e.shiftHeld

		// 1. Check 3D Transform Gizmo handle hit first when a part is selected.
		if isPrimary && !shiftHeld && !ctrlHeld && e.ctrl.GizmoOverlayVisible() && e.ctrl.SelectionCount() > 0 {
			if axis, origin, ok := e.hitTestGizmoLocked(ev.X, ev.Y, ev.PhysW, ev.PhysH); ok {
				e.gizmoAxis = axis
				e.gizmoOrigin = origin
				e.gizmoMode = e.ctrl.ActiveTool
				if e.gizmoMode != "rotate" && e.gizmoMode != "scale" {
					e.gizmoMode = "move"
				}
				e.ctrl.SetActiveGizmoAxis(axis)
				e.dragging = false
				e.panning = false
				break
			}
		}

		// 2. Ctrl+Primary drag => Marquee box multi-select.
		if isPrimary && ctrlHeld {
			e.marqueeActive = true
			e.marqueeStartX = ev.X
			e.marqueeStartY = ev.Y
			e.marqueeEndX = ev.X
			e.marqueeEndY = ev.Y
			e.dragging = false
			e.panning = false
			break
		}

		// 3. Middle-drag, Right-drag, or Shift+Primary drag (CADPan) => Pan camera.
		if ev.Action == stk.CADPan || isMiddle || isSecondary || (isPrimary && shiftHeld) {
			e.panning = true
			e.dragging = false
		} else if ev.Action == stk.CADOrbit || isPrimary {
			e.dragging = true
			e.panning = false
		}

	case stk.PointerDrag:
		dx := float64(ev.X - e.lastX)
		dy := float64(ev.Y - e.lastY)
		e.lastX = ev.X
		e.lastY = ev.Y
		if ev.PhysW > 0 && ev.PhysH > 0 {
			if e.gizmoAxis >= 0 {
				delta := e.projectGizmoDragDeltaLocked(e.gizmoOrigin, e.gizmoAxis, dx, dy, ev.PhysW, ev.PhysH)
				if e.gizmoMode == "rotate" {
					e.gizmoAccum += (dx - dy) * 0.45
				} else if e.gizmoMode == "scale" {
					e.gizmoAccum += delta * 0.25
				} else {
					e.gizmoAccum += delta
					var vec math3d.Vec3
					switch e.gizmoAxis {
					case 0:
						vec.X = e.gizmoAccum
					case 1:
						vec.Y = e.gizmoAccum
					case 2:
						vec.Z = e.gizmoAccum
					}
					comps, hws := e.ctrl.SelectedSnapshots()
					e.ctrl.TranslatePreviewMultiInPlace(comps, hws, vec)
					e.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				}
				if a != nil {
					a.Invalidate()
				}
			} else if e.marqueeActive {
				e.marqueeEndX = ev.X
				e.marqueeEndY = ev.Y
				if a != nil {
					a.Invalidate()
				}
			} else if ev.Action == stk.CADPan || e.panning {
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
		cancelled := ev.Kind == stk.PointerCancel
		if e.gizmoAxis >= 0 {
			if !cancelled {
				commitMode = e.gizmoMode
				commitAxis = e.gizmoAxis
				commitDelta = e.gizmoAccum
			}
			e.gizmoAxis = -1
			e.gizmoAccum = 0
			e.ctrl.SetActiveGizmoAxis(-1)
			e.ctrl.ClearPreview()
		}
		if e.marqueeActive {
			e.marqueeActive = false
			if math.Hypot(float64(e.marqueeEndX-e.marqueeStartX), float64(e.marqueeEndY-e.marqueeStartY)) > 6.0 {
				e.applyMarqueeSelectionLocked(e.marqueeStartX, e.marqueeStartY, e.marqueeEndX, e.marqueeEndY)
				cbPartPicked = e.onPartPicked
				pickedMulti = true
			}
		}
		e.dragging = false
		e.panning = false
		if a != nil {
			a.Invalidate()
		}
	}
	cbGizmoCommit := e.onGizmoCommit
	e.mu.Unlock()

	if commitAxis >= 0 && math.Abs(commitDelta) > 1e-6 && cbGizmoCommit != nil {
		cbGizmoCommit(commitMode, commitAxis, commitDelta)
	}
	if cbPartPicked != nil {
		cbPartPicked(pickedID, pickedMulti)
	}
	if cbRightClick != nil {
		cbRightClick(rightClickX, rightClickY, rightClickOnPart)
	}
}

func (e *viewportEngine) projectWorldLocked(pt math3d.Vec3, physW, physH int) (float64, float64, bool) {
	if physW < 2 || physH < 2 {
		return 0, 0, false
	}
	aspect := float64(physW) / float64(physH)
	vp := e.ctrl.Camera.ViewProj(aspect)
	x := float64(vp[0])*pt.X + float64(vp[4])*pt.Y + float64(vp[8])*pt.Z + float64(vp[12])
	y := float64(vp[1])*pt.X + float64(vp[5])*pt.Y + float64(vp[9])*pt.Z + float64(vp[13])
	w := float64(vp[3])*pt.X + float64(vp[7])*pt.Y + float64(vp[11])*pt.Z + float64(vp[15])
	if w <= 1e-6 {
		return 0, 0, false
	}
	sx := (x/w*0.5 + 0.5) * float64(physW)
	sy := (0.5 - y/w*0.5) * float64(physH)
	return sx, sy, true
}

func (e *viewportEngine) resolveGizmoLocked(sc *scene.Scene) (math3d.Vec3, float64, bool) {
	axisLen := math.Max(0.75, math.Min(2.6, e.ctrl.Camera.Distance*0.13))
	if sc != nil && sc.Gizmo != nil && sc.Gizmo.Visible {
		if sc.Gizmo.Scale > 0 {
			axisLen = sc.Gizmo.Scale
		}
		return sc.Gizmo.Origin, axisLen, true
	}
	if e.ctrl.SelectionCount() > 0 {
		if cur := e.ctrl.ActiveModelSnapshot(); cur != nil {
			var meshBuf *scene.MeshBuffer
			if sc != nil {
				meshBuf = sc.Primary
			}
			if cen, ok := e.ctrl.SelectionCentroid(cur, e.ctrl.ActiveHardwareSnapshot(), meshBuf); ok {
				return cen, axisLen, true
			}
		}
	}
	return math3d.Vec3{}, axisLen, false
}

func (e *viewportEngine) drawGizmoOverlayLocked(img *image.RGBA, origin math3d.Vec3, axisLen float64, mode string, activeAxis, physW, physH int) {
	if img == nil || physW < 8 || physH < 8 {
		return
	}
	ox, oy, okO := e.projectWorldLocked(origin, physW, physH)
	if !okO {
		return
	}
	axes := [3]struct {
		dir, u, v math3d.Vec3
		col       color.RGBA
	}{
		{math3d.Vec3{X: 1}, math3d.Vec3{Y: 1}, math3d.Vec3{Z: 1}, color.RGBA{R: 235, G: 78, B: 78, A: 255}},
		{math3d.Vec3{Y: 1}, math3d.Vec3{X: 1}, math3d.Vec3{Z: 1}, color.RGBA{R: 62, G: 196, B: 102, A: 255}},
		{math3d.Vec3{Z: 1}, math3d.Vec3{X: 1}, math3d.Vec3{Y: 1}, color.RGBA{R: 68, G: 146, B: 252, A: 255}},
	}
	highlight := color.RGBA{R: 250, G: 204, B: 21, A: 255}
	shadow := color.RGBA{R: 12, G: 16, B: 22, A: 220}

	if mode == "rotate" {
		const segs = 40
		radius := axisLen * 0.78
		for i, ax := range axes {
			col := ax.col
			if activeAxis == i {
				col = highlight
			}
			var prevX, prevY float64
			hasPrev := false
			for s := 0; s <= segs; s++ {
				ang := float64(s) * (2.0 * math.Pi / segs)
				pt := origin.Add(ax.u.Scale(math.Cos(ang) * radius)).Add(ax.v.Scale(math.Sin(ang) * radius))
				px, py, ok := e.projectWorldLocked(pt, physW, physH)
				if ok && hasPrev {
					drawGizmoThickLine(img, prevX, prevY, px, py, 3.0, shadow)
					drawGizmoThickLine(img, prevX, prevY, px, py, 1.8, col)
				}
				prevX, prevY, hasPrev = px, py, ok
			}
		}
		drawGizmoFilledCircle(img, ox, oy, 5.5, shadow)
		drawGizmoFilledCircle(img, ox, oy, 3.8, color.RGBA{R: 241, G: 245, B: 249, A: 255})
		return
	}

	for i, ax := range axes {
		tip := origin.Add(ax.dir.Scale(axisLen))
		tx, ty, okT := e.projectWorldLocked(tip, physW, physH)
		if !okT {
			continue
		}
		col := ax.col
		if activeAxis == i {
			col = highlight
		}
		dx, dy := tx-ox, ty-oy
		l := math.Hypot(dx, dy)
		if l < 3.0 {
			continue
		}
		drawGizmoThickLine(img, ox, oy, tx, ty, 3.4, shadow)
		drawGizmoThickLine(img, ox, oy, tx, ty, 2.0, col)
		if mode == "scale" {
			drawGizmoFilledSquare(img, tx, ty, 5.5, shadow)
			drawGizmoFilledSquare(img, tx, ty, 4.0, col)
		} else {
			ux, uy := dx/l, dy/l
			nx, ny := -uy, ux
			const headLen = 13.0
			const headW = 6.0
			bx, by := tx-ux*headLen, ty-uy*headLen
			drawGizmoFilledTriangle(img, tx, ty, bx+nx*headW, by+ny*headW, bx-nx*headW, by-ny*headW, col)
		}
	}
	drawGizmoFilledCircle(img, ox, oy, 5.8, shadow)
	drawGizmoFilledCircle(img, ox, oy, 4.0, color.RGBA{R: 241, G: 245, B: 249, A: 255})
}

func drawGizmoBlendPixel(img *image.RGBA, x, y int, c color.RGBA, alpha float64) {
	b := img.Bounds()
	if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
		return
	}
	a := alpha * float64(c.A) / 255.0
	if a <= 0.004 {
		return
	}
	if a >= 0.996 {
		img.SetRGBA(x, y, color.RGBA{R: c.R, G: c.G, B: c.B, A: 255})
		return
	}
	off := img.PixOffset(x, y)
	inv := 1.0 - a
	img.Pix[off+0] = uint8(math.Round(float64(c.R)*a + float64(img.Pix[off+0])*inv))
	img.Pix[off+1] = uint8(math.Round(float64(c.G)*a + float64(img.Pix[off+1])*inv))
	img.Pix[off+2] = uint8(math.Round(float64(c.B)*a + float64(img.Pix[off+2])*inv))
	img.Pix[off+3] = 255
}

func drawGizmoThickLine(img *image.RGBA, x0, y0, x1, y1, radius float64, c color.RGBA) {
	pad := int(math.Ceil(radius)) + 1
	minX := max(img.Bounds().Min.X, int(math.Floor(math.Min(x0, x1)))-pad)
	maxX := min(img.Bounds().Max.X-1, int(math.Ceil(math.Max(x0, x1)))+pad)
	minY := max(img.Bounds().Min.Y, int(math.Floor(math.Min(y0, y1)))-pad)
	maxY := min(img.Bounds().Max.Y-1, int(math.Ceil(math.Max(y0, y1)))+pad)
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			d := pointToSegDist2D(float64(x)+0.5, float64(y)+0.5, x0, y0, x1, y1)
			if d <= radius+0.75 {
				alpha := math.Max(0, math.Min(1, radius+0.75-d))
				drawGizmoBlendPixel(img, x, y, c, alpha)
			}
		}
	}
}

func drawGizmoFilledCircle(img *image.RGBA, cx, cy, r float64, c color.RGBA) {
	pad := int(math.Ceil(r)) + 1
	minX := max(img.Bounds().Min.X, int(math.Floor(cx))-pad)
	maxX := min(img.Bounds().Max.X-1, int(math.Ceil(cx))+pad)
	minY := max(img.Bounds().Min.Y, int(math.Floor(cy))-pad)
	maxY := min(img.Bounds().Max.Y-1, int(math.Ceil(cy))+pad)
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			if d <= r+0.75 {
				alpha := math.Max(0, math.Min(1, r+0.75-d))
				drawGizmoBlendPixel(img, x, y, c, alpha)
			}
		}
	}
}

func drawGizmoFilledSquare(img *image.RGBA, cx, cy, half float64, c color.RGBA) {
	minX := max(img.Bounds().Min.X, int(math.Floor(cx-half)))
	maxX := min(img.Bounds().Max.X-1, int(math.Ceil(cx+half)))
	minY := max(img.Bounds().Min.Y, int(math.Floor(cy-half)))
	maxY := min(img.Bounds().Max.Y-1, int(math.Ceil(cy+half)))
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			drawGizmoBlendPixel(img, x, y, c, 1.0)
		}
	}
}

func drawGizmoFilledTriangle(img *image.RGBA, ax, ay, bx, by, cx, cy float64, col color.RGBA) {
	minX := max(img.Bounds().Min.X, int(math.Floor(math.Min(ax, math.Min(bx, cx))))-1)
	maxX := min(img.Bounds().Max.X-1, int(math.Ceil(math.Max(ax, math.Max(bx, cx))))+1)
	minY := max(img.Bounds().Min.Y, int(math.Floor(math.Min(ay, math.Min(by, cy))))-1)
	maxY := min(img.Bounds().Max.Y-1, int(math.Ceil(math.Max(ay, math.Max(by, cy))))+1)
	area := (by-cy)*(ax-cx) + (cx-bx)*(ay-cy)
	if math.Abs(area) < 1e-6 {
		return
	}
	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5
		for x := minX; x <= maxX; x++ {
			px := float64(x) + 0.5
			w0 := ((by-cy)*(px-cx) + (cx-bx)*(py-cy)) / area
			w1 := ((cy-ay)*(px-cx) + (ax-cx)*(py-cy)) / area
			w2 := 1.0 - w0 - w1
			if w0 >= 0 && w1 >= 0 && w2 >= 0 {
				drawGizmoBlendPixel(img, x, y, col, 1.0)
			}
		}
	}
}

func (e *viewportEngine) hitTestGizmoLocked(px, py float32, physW, physH int) (int, math3d.Vec3, bool) {
	sc := e.ctrl.Scene()
	origin, axisLen, hasOrigin := e.resolveGizmoLocked(sc)
	if !hasOrigin {
		return -1, math3d.Vec3{}, false
	}

	// Fast-path: check GPU/swrast pick buffer for reserved gizmo axis IDs.
	if cid := e.pickAtLocked(int(px), int(py)); cid > 0 {
		if axis, isGizmo := pick.IsGizmoComp(cid); isGizmo && axis >= 0 && axis <= 2 {
			return axis, origin, true
		}
	}

	// Fallback: 2D screen-space segment distance to projected X/Y/Z gizmo arrows.
	ox, oy, okO := e.projectWorldLocked(origin, physW, physH)
	if !okO {
		return -1, math3d.Vec3{}, false
	}
	dirs := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
	bestAxis := -1
	bestDist := 18.0
	for axis, d := range dirs {
		ex, ey, okE := e.projectWorldLocked(origin.Add(d.Scale(axisLen)), physW, physH)
		if !okE {
			continue
		}
		dist := pointToSegDist2D(float64(px), float64(py), ox, oy, ex, ey)
		if dist < bestDist {
			bestDist = dist
			bestAxis = axis
		}
	}
	if bestAxis >= 0 {
		return bestAxis, origin, true
	}
	return -1, math3d.Vec3{}, false
}

func (e *viewportEngine) projectGizmoDragDeltaLocked(origin math3d.Vec3, axis int, dx, dy float64, physW, physH int) float64 {
	dirs := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
	dir := dirs[axis%3]
	ox, oy, okO := e.projectWorldLocked(origin, physW, physH)
	ex, ey, okE := e.projectWorldLocked(origin.Add(dir), physW, physH)
	if okO && okE {
		ax := ex - ox
		ay := ey - oy
		lenSq := ax*ax + ay*ay
		if lenSq > 4.0 {
			return (dx*ax + dy*ay) / lenSq
		}
	}
	wpp := e.ctrl.Camera.WorldPerPixel(physH, e.ctrl.Camera.Distance)
	return (dx - dy) * wpp
}

func (e *viewportEngine) applyMarqueeSelectionLocked(x0, y0, x1, y1 float32) {
	minX := int(math.Min(float64(x0), float64(x1)))
	maxX := int(math.Max(float64(x0), float64(x1)))
	minY := int(math.Min(float64(y0), float64(y1)))
	maxY := int(math.Max(float64(y0), float64(y1)))
	if maxX-minX < 4 || maxY-minY < 4 {
		return
	}
	const steps = 12
	seenComp := make(map[uint32]struct{})
	seenHW := make(map[string]struct{})
	var comps []uint32
	var hws []string
	for iy := 0; iy <= steps; iy++ {
		py := minY + (maxY-minY)*iy/steps
		for ix := 0; ix <= steps; ix++ {
			px := minX + (maxX-minX)*ix/steps
			cid := e.pickAtLocked(px, py)
			if cid == 0 {
				continue
			}
			if _, isGizmo := pick.IsGizmoComp(cid); isGizmo {
				continue
			}
			if hwID := e.ctrl.ResolveHardwareIDByCompID(cid); hwID != "" {
				if _, ok := seenHW[hwID]; !ok {
					seenHW[hwID] = struct{}{}
					hws = append(hws, hwID)
				}
			} else if _, ok := seenComp[cid]; !ok {
				seenComp[cid] = struct{}{}
				comps = append(comps, cid)
			}
		}
	}
	if len(comps) > 0 || len(hws) > 0 {
		e.ctrl.SetMultiSelection(comps, hws, true, true)
		e.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera | uiapp.DirtySceneGeom)
	}
}

func pointToSegDist2D(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	lenSq := dx*dx + dy*dy
	if lenSq < 1e-9 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*dx + (py-ay)*dy) / lenSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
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
	interactive := e.dragging || e.panning || scrollActive || e.gizmoAxis >= 0 || e.ctrl.Animating || e.ctrl.LiveFlyActive

	renderScene := e.ctrl.SceneWithFocus(e.ctrl.Scene())
	if renderScene == nil {
		return stk.ViewportFrame{}, e.displayFPS, e.renderMsEMA
	}
	if renderScene.Gizmo != nil && !e.ctrl.GizmoOverlayVisible() {
		scCopy := *renderScene
		scCopy.Gizmo = nil
		renderScene = &scCopy
	}

	gizmoAxisVal := e.gizmoAxis
	if gizmoAxisVal < 0 && e.ctrl.Scene() != nil && e.ctrl.Scene().Gizmo != nil {
		gizmoAxisVal = e.ctrl.Scene().Gizmo.ActiveAxis
	}
	key := vpCacheKey{
		sceneVersion:    e.ctrl.SceneVersion(),
		geomVersion:     e.ctrl.GeomVersion(),
		cam:             e.ctrl.Camera,
		shading:         e.ctrl.Shading,
		viewportShading: e.ctrl.ViewportShading,
		layoutMode:      e.ctrl.Viewport.LayoutMode,
		showMarkers:     e.ctrl.CGNPOverlayVisible(),
		showGizmo:       e.ctrl.GizmoOverlayVisible(),
		activeTool:      e.ctrl.ActiveTool,
		gizmoAxis:       gizmoAxisVal,
		selCount:        e.ctrl.SelectionCount(),
		sliceActive:     e.ctrl.SliceActive,
		sliceX:          float64(e.ctrl.SliceX),
		physW:           physW,
		physH:           physH,
		dark:            dark,
	}

	isQuad := e.ctrl.Viewport.LayoutMode == uiapp.ViewModeQuadCAD
	gizmoOrigin, gizmoAxisLen, hasGizmoOrigin := e.resolveGizmoLocked(renderScene)
	drawGizmoOverlay := !isQuad && e.ctrl.GizmoOverlayVisible() && hasGizmoOrigin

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
		if e.ctrl.SliceActive {
			sliceX := e.ctrl.SliceX
			if sliceX == 0 && renderScene.Primary != nil && !renderScene.Primary.BBox.IsEmpty() {
				sliceX = float32(renderScene.Primary.BBox.Center().X)
			}
			plane := [4]float32{1, 0, 0, float32(-sliceX)}
			opts.SlicePlane = &plane
		}

		e.lastDMABUF = nil
		if isQuad {
			e.vkImg = e.renderQuadLocked(renderScene, opts, physW, physH, dark)
		} else {
			usedDMABUF := false
			if e.vk != nil {
				e.vk.SetViewportShadingMode(e.ctrl.ViewportShading)
				if !drawGizmoOverlay && interactive && e.vkImg != nil &&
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
						if !drawGizmoOverlay && os.Getenv("WAYLAND_DISPLAY") != "" {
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
			if drawGizmoOverlay && e.vkImg != nil {
				mode := e.ctrl.ActiveTool
				if mode != "rotate" && mode != "scale" {
					mode = "move"
				}
				e.drawGizmoOverlayLocked(e.vkImg, gizmoOrigin, gizmoAxisLen, mode, gizmoAxisVal, physW, physH)
				e.lastDMABUF = nil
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
