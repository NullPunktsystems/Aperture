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
	showCSE         bool
	fusShape        bool
	wingShape       bool
	activeStation    int
	activeWingSta    int
	activeWingNode   shapeHandleKind
	selCtrlID        string
	hoverShape       shapeHandleHover
	shapeDragActive  bool
	shapeDragReadout string
	activeTool       string
	gizmoAxis       int
	selCount        int
	marqueeActive   bool
	marqueeStartX   int
	marqueeStartY   int
	marqueeEndX     int
	marqueeEndY     int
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
	orbitPending   bool
	panning        bool
	shiftHeld      bool
	pressStartX        float32
	pressStartY        float32
	shapeDrag          shapeHandleDragState
	hoverShape         shapeHandleHover
	activeWingNodeKind shapeHandleKind
	shapeClickConsumed bool
	marqueeActive      bool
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
	onDoubleClick  func(compID uint32)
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

const orbitDeadzonePx = 4.0

// FitSelectedOrScene frames the active selection (or the entire aircraft scene
// when nothing is selected) while preserving Perspective or Orthographic mode.
func (e *viewportEngine) FitSelectedOrScene(physW, physH int) bool {
	if e == nil || e.ctrl == nil {
		return false
	}
	aspect := 1.0
	if physW > 0 && physH > 0 {
		aspect = float64(physW) / float64(physH)
	}
	return e.ctrl.FitCameraToSelectionOrScene(aspect)
}

func (e *viewportEngine) onPointer(a *stk.App, ev stk.PointerEvent) {
	if e == nil || e.ctrl == nil {
		return
	}
	e.mu.Lock()
	var commitMode string
	var commitAxis int = -1
	var commitDelta float64
	var commitShape shapeHandleDragState
	var pendingSplit shapeHandle3D
	var cbRightClick func(x, y float32, onPart bool)
	var rightClickX, rightClickY float32
	var rightClickOnPart bool
	var cbPartPicked func(compID uint32, multi bool)
	var cbDoubleClick func(compID uint32)
	var dblClickID uint32
	var pickedID uint32
	var pickedMulti bool

	switch ev.Kind {
	case stk.PointerMove:
		if e.IsCSEShapeExclusiveActive() && !e.shapeDrag.active && ev.PhysW > 0 && ev.PhysH > 0 {
			var nextHover shapeHandleHover
			if h, ok := e.hitTestShapeHandleLocked(ev.X, ev.Y, ev.PhysW, ev.PhysH); ok {
				nextHover = shapeHandleHover{
					kind:       h.kind,
					compIdx:    h.compIdx,
					sectionIdx: h.sectionIdx,
					ctrlID:     h.ctrlID,
				}
			}
			if nextHover != e.hoverShape {
				e.hoverShape = nextHover
				if a != nil {
					a.Invalidate()
				}
			}
		} else if e.hoverShape.kind != shapeHandleNone {
			e.hoverShape = shapeHandleHover{}
			if a != nil {
				a.Invalidate()
			}
		}

	case stk.PointerDoubleClick:
		e.shapeClickConsumed = false
		compID := e.pickAtLocked(int(ev.X), int(ev.Y))
		if _, isGizmo := pick.IsGizmoComp(compID); isGizmo {
			compID = 0
		}
		if compID > 0 {
			if snap := e.ctrl.ActiveModelSnapshot(); snap != nil {
				nFus := len(snap.Geometry.Fuselages)
				nWing := len(snap.Geometry.Wings)
				sel := int(compID)
				if sel >= 1 && sel <= nFus {
					e.gizmoAxis = -1
					e.gizmoMode = ""
					e.gizmoAccum = 0
					e.ctrl.SetActiveGizmoAxis(-1)
					e.ctrl.SetMultiSelection([]uint32{compID}, nil, false, true)
					if e.ctrl.ShowLoopEditor {
						e.ctrl.SetLoopEditorOpen(false)
					}
					e.ctrl.SetWingShapeMode(false)
					e.ctrl.SetFuselageShapeMode(true)
					e.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera | uiapp.DirtySceneGeom)
					cbDoubleClick = e.onDoubleClick
					dblClickID = compID
				} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
					e.gizmoAxis = -1
					e.gizmoMode = ""
					e.gizmoAccum = 0
					e.ctrl.SetActiveGizmoAxis(-1)
					e.ctrl.SetMultiSelection([]uint32{compID}, nil, false, true)
					if e.ctrl.ShowLoopEditor {
						e.ctrl.SetLoopEditorOpen(false)
					}
					e.ctrl.SetFuselageShapeMode(false)
					e.ctrl.SetWingShapeMode(true)
					e.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera | uiapp.DirtySceneGeom)
					cbDoubleClick = e.onDoubleClick
					dblClickID = compID
				}
			}
			if a != nil {
				a.Invalidate()
			}
		}

	case stk.PointerPrimaryClick:
		if e.shapeClickConsumed {
			e.shapeClickConsumed = false
			break
		}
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
		e.pressStartX = ev.X
		e.pressStartY = ev.Y
		e.orbitPending = false
		e.gizmoAxis = -1
		e.gizmoAccum = 0
		e.shapeDrag = shapeHandleDragState{}
		e.shapeClickConsumed = false
		e.marqueeActive = false

		isPrimary := ev.Buttons.Contain(stk.ButtonPrimary)
		isSecondary := ev.Buttons.Contain(stk.ButtonSecondary)
		isMiddle := ev.Buttons.Contain(stk.ButtonTertiary)
		ctrlHeld := ev.Modifiers.Contain(stk.ModCtrl) || ev.Modifiers.Contain(stk.ModCommand)
		shiftHeld := ev.Modifiers.Contain(stk.ModShift) || e.shiftHeld
		altHeld := ev.Modifiers.Contain(stk.ModAlt)

		// 1. When 2D CSE or 3D Shape Mode is active, hit-test shape handles exclusively (gizmo suppressed).
		if isPrimary && !shiftHeld && !ctrlHeld && e.IsCSEShapeExclusiveActive() {
			if h, ok := e.hitTestShapeHandleLocked(ev.X, ev.Y, ev.PhysW, ev.PhysH); ok {
				if h.kind == shapeHandleFusSplit || h.kind == shapeHandleWingSplit {
					pendingSplit = h
					e.shapeClickConsumed = true
					e.dragging = false
					e.panning = false
					break
				}
				if e.beginShapeHandleDragLocked(h, ev.X, ev.Y) {
					e.shapeClickConsumed = true
					e.dragging = false
					e.panning = false
					break
				}
			}
		}

		// 2. Check 3D Transform Gizmo handle hit when a part is selected and CSE/Shape Mode is inactive.
		if isPrimary && !shiftHeld && !ctrlHeld && !e.IsCSEShapeExclusiveActive() && e.ctrl.GizmoOverlayVisible() && e.ctrl.SelectionCount() > 0 {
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

		// 3. Shift+Primary or Ctrl+Primary drag => Marquee box multi-select (checked before CADPan).
		if isPrimary && (shiftHeld || ctrlHeld) && !altHeld {
			e.marqueeActive = true
			e.marqueeStartX = ev.X
			e.marqueeStartY = ev.Y
			e.marqueeEndX = ev.X
			e.marqueeEndY = ev.Y
			e.dragging = false
			e.orbitPending = false
			e.panning = false
			break
		}

		// 4. Middle-drag, Right-drag, or Alt+Primary drag (CADPan) => Pan camera.
		if isMiddle || isSecondary || (isPrimary && altHeld) || (ev.Action == stk.CADPan && !shiftHeld) {
			e.panning = true
			e.dragging = false
		} else if ev.Action == stk.CADOrbit || isPrimary {
			e.orbitPending = true
			e.dragging = false
			e.panning = false
		}

	case stk.PointerDrag:
		dx := float64(ev.X - e.lastX)
		dy := float64(ev.Y - e.lastY)
		e.lastX = ev.X
		e.lastY = ev.Y
		if ev.PhysW > 0 && ev.PhysH > 0 {
			if e.shapeDrag.active {
				e.updateShapeHandleDragLocked(ev.X, ev.Y, ev.PhysW, ev.PhysH)
				if a != nil {
					a.Invalidate()
				}
			} else if e.gizmoAxis >= 0 {
				delta := e.projectGizmoDragDeltaLocked(e.gizmoOrigin, e.gizmoAxis, dx, dy, ev.PhysW, ev.PhysH)
				comps, hws := e.ctrl.SelectedSnapshots()
				if e.gizmoMode == "rotate" {
					e.gizmoAccum += (dx - dy) * 0.45
					e.applyRotatePreviewLocked(comps, hws, e.gizmoAxis, e.gizmoAccum)
				} else if e.gizmoMode == "scale" {
					e.gizmoAccum += delta * 0.25
					e.applyScalePreviewLocked(comps, hws, e.gizmoAxis, e.gizmoAccum)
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
			} else if e.panning || (ev.Action == stk.CADPan && !ev.Modifiers.Contain(stk.ModShift) && !e.shiftHeld) {
				e.ctrl.Camera.Pan(dx/float64(ev.PhysW), dy/float64(ev.PhysH))
				e.ctrl.MarkDirty(uiapp.DirtyCamera)
				if a != nil {
					a.Invalidate()
				}
			} else if e.orbitPending {
				if math.Hypot(float64(ev.X-e.pressStartX), float64(ev.Y-e.pressStartY)) >= orbitDeadzonePx {
					e.orbitPending = false
					e.dragging = true
					e.ctrl.Camera.Orbit(-dx*0.0065, dy*0.0065)
					e.ctrl.MarkDirty(uiapp.DirtyCamera)
					if a != nil {
						a.Invalidate()
					}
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
		if e.shapeDrag.active {
			if e.shapeDrag.moved || cancelled {
				e.shapeClickConsumed = false
			}
			if !cancelled {
				commitShape = e.shapeDrag
			}
			e.shapeDrag = shapeHandleDragState{}
			e.ctrl.ClearPreview()
		} else if cancelled {
			e.shapeClickConsumed = false
		}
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
			if !cancelled && math.Hypot(float64(e.marqueeEndX-e.marqueeStartX), float64(e.marqueeEndY-e.marqueeStartY)) > 6.0 {
				e.applyMarqueeSelectionLocked(e.marqueeStartX, e.marqueeStartY, e.marqueeEndX, e.marqueeEndY)
				cbPartPicked = e.onPartPicked
				pickedMulti = true
			}
		}
		e.orbitPending = false
		e.dragging = false
		e.panning = false
		if a != nil {
			a.Invalidate()
		}
	}
	cbGizmoCommit := e.onGizmoCommit
	e.mu.Unlock()

	if pendingSplit.kind == shapeHandleFusSplit {
		e.ctrl.InsertFuselageStationAtBayMidpoint(pendingSplit.compIdx, pendingSplit.sectionIdx)
		if a != nil {
			a.Invalidate()
		}
	} else if pendingSplit.kind == shapeHandleWingSplit {
		e.ctrl.InsertWingSectionAtBayMidpoint(pendingSplit.compIdx, pendingSplit.sectionIdx)
		if a != nil {
			a.Invalidate()
		}
	}
	if commitShape.active {
		e.commitShapeHandleDrag(commitShape)
	}
	if commitAxis >= 0 && math.Abs(commitDelta) > 1e-6 && cbGizmoCommit != nil {
		cbGizmoCommit(commitMode, commitAxis, commitDelta)
	}
	if cbDoubleClick != nil {
		cbDoubleClick(dblClickID)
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
	interactive := e.dragging || e.panning || scrollActive || e.gizmoAxis >= 0 || e.shapeDrag.active || e.ctrl.Animating || e.ctrl.LiveFlyActive

	renderScene := e.ctrl.SceneWithFocus(e.ctrl.Scene())
	if renderScene == nil {
		return stk.ViewportFrame{}, e.displayFPS, e.renderMsEMA
	}
	shapeExclusive := e.IsCSEShapeExclusiveActive()
	if renderScene.Gizmo != nil && (shapeExclusive || !e.ctrl.GizmoOverlayVisible()) {
		scCopy := *renderScene
		scCopy.Gizmo = nil
		renderScene = &scCopy
	}

	gizmoAxisVal := e.gizmoAxis
	if gizmoAxisVal < 0 && e.ctrl.Scene() != nil && e.ctrl.Scene().Gizmo != nil {
		gizmoAxisVal = e.ctrl.Scene().Gizmo.ActiveAxis
	}
	showMarkers := !shapeExclusive && e.ctrl.CGNPOverlayVisible()
	key := vpCacheKey{
		sceneVersion:    e.ctrl.SceneVersion(),
		geomVersion:     e.ctrl.GeomVersion(),
		cam:             e.ctrl.Camera,
		shading:         e.ctrl.Shading,
		viewportShading: e.ctrl.ViewportShading,
		layoutMode:      e.ctrl.Viewport.LayoutMode,
		showMarkers:     showMarkers,
		showGizmo:       !shapeExclusive && e.ctrl.GizmoOverlayVisible(),
		showCSE:         e.ctrl.ShowLoopEditor,
		fusShape:        e.ctrl.FuselageHandlesVisible(),
		wingShape:       e.ctrl.WingHandlesVisible(),
		activeStation:   e.ctrl.ActiveStation,
		activeWingSta:   e.ctrl.ActiveWingStation,
		activeWingNode:  e.activeWingNodeKind,
		selCtrlID:       e.ctrl.SelectedControlIDSnapshot(),
		hoverShape:       e.hoverShape,
		shapeDragActive:  e.shapeDrag.active,
		shapeDragReadout: e.shapeDrag.readout,
		activeTool:       e.ctrl.ActiveTool,
		gizmoAxis:       gizmoAxisVal,
		selCount:        e.ctrl.SelectionCount(),
		marqueeActive:   e.marqueeActive,
		marqueeStartX:   int(e.marqueeStartX),
		marqueeStartY:   int(e.marqueeStartY),
		marqueeEndX:     int(e.marqueeEndX),
		marqueeEndY:     int(e.marqueeEndY),
		sliceActive:     e.ctrl.SliceActive,
		sliceX:          float64(e.ctrl.SliceX),
		physW:           physW,
		physH:           physH,
		dark:            dark,
	}

	isQuad := e.ctrl.Viewport.LayoutMode == uiapp.ViewModeQuadCAD
	gizmoOrigin, gizmoAxisLen, hasGizmoOrigin := e.resolveGizmoLocked(renderScene)
	drawGizmoOverlay := !isQuad && !shapeExclusive && e.ctrl.GizmoOverlayVisible() && hasGizmoOrigin
	drawShapeOverlay := !isQuad && shapeExclusive
	drawMarquee := !isQuad && e.marqueeActive
	hasOverlay := drawGizmoOverlay || drawShapeOverlay || drawMarquee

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
			ShowMarkers:  showMarkers,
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
				if !hasOverlay && interactive && e.vkImg != nil &&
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
						if !hasOverlay && os.Getenv("WAYLAND_DISPLAY") != "" {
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
			if drawShapeOverlay && e.vkImg != nil {
				e.drawShapeHandlesOverlayLocked(e.vkImg, physW, physH)
				e.lastDMABUF = nil
			}
			if drawMarquee && e.vkImg != nil {
				e.drawMarqueeOverlayLocked(e.vkImg, e.marqueeStartX, e.marqueeStartY, e.marqueeEndX, e.marqueeEndY)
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
