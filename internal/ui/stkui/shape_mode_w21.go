package stkui

import (
	"image"
	"image/color"
	"math"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type shapeHandleKind uint8

const (
	shapeHandleNone shapeHandleKind = iota
	shapeHandleFusStationX
	shapeHandleFusWidth
	shapeHandleFusHeightTop
	shapeHandleFusHeightBot
	shapeHandleFusCapFront
	shapeHandleFusCapRear
	shapeHandleFusSplit
	shapeHandleWingLE
	shapeHandleWingTE
	shapeHandleWingTip
	shapeHandleWingSplit
	shapeHandleWingCtrlIn
	shapeHandleWingCtrlOut
	shapeHandleWingAxisX
	shapeHandleWingAxisY
	shapeHandleWingAxisZ
)

func (k shapeHandleKind) isFuselage() bool {
	return k >= shapeHandleFusStationX && k <= shapeHandleFusSplit
}

func (k shapeHandleKind) isWing() bool {
	return k >= shapeHandleWingLE && k <= shapeHandleWingAxisZ
}

func (k shapeHandleKind) wingAxisIndex() int {
	switch k {
	case shapeHandleWingAxisX:
		return 0
	case shapeHandleWingAxisY:
		return 1
	case shapeHandleWingAxisZ:
		return 2
	default:
		return -1
	}
}

type shapeHandle3D struct {
	kind       shapeHandleKind
	compIdx    int
	sectionIdx int
	worldPos   math3d.Vec3
	axisDir    math3d.Vec3
	hitRadius  float64
	col        color.RGBA
	ctrlID     string
}

type shapeHandleHover struct {
	kind       shapeHandleKind
	compIdx    int
	sectionIdx int
	ctrlID     string
}

type shapeHandleDragState struct {
	active     bool
	moved      bool
	kind       shapeHandleKind
	compIdx    int
	sectionIdx int
	origin     math3d.Vec3
	axisDir    math3d.Vec3
	startX     float32
	startY     float32

	// Fuselage drag state
	origFus     model.FuselageSpec
	origCapType string
	origCapLen  float64
	curCapType  string
	curCapLen   float64
	deltaX      float64
	deltaZ      float64
	curVal      float64
	curAux      float64
	readout     string

	// Wing & control-surface drag state
	axisLock  int
	nodeKind  shapeHandleKind
	origWing  model.WingSpec
	curWing   model.WingSpec
	wingValid bool
	origCtrls []model.ControlSurfaceSpec
	ctrlID    string
	curEtaIn  float64
	curEtaOut float64
	ctrlValid bool
}

func (e *viewportEngine) ShapeDragReadout() string {
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.shapeDrag.active {
		return ""
	}
	return e.shapeDrag.readout
}

func (e *viewportEngine) cancelShapeHandleDrag() bool {
	if e == nil {
		return false
	}
	e.mu.Lock()
	active := e.shapeDrag.active
	e.shapeDrag = shapeHandleDragState{}
	ctrl := e.ctrl
	e.mu.Unlock()
	if active && ctrl != nil {
		ctrl.ClearPreview()
		ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
	}
	return active
}

func (e *viewportEngine) collectShapeHandlesLocked(physW, physH int) []shapeHandle3D {
	if e == nil || e.ctrl == nil {
		return nil
	}
	if e.ctrl.ShowLoopEditor || e.ctrl.FuselageHandlesVisible() {
		return e.collectFuselageShapeHandlesLocked(physW, physH)
	}
	if e.ctrl.WingHandlesVisible() {
		return e.collectWingShapeHandlesLocked()
	}
	return nil
}

func (e *viewportEngine) hitTestShapeHandleLocked(px, py float32, physW, physH int) (shapeHandle3D, bool) {
	handles := e.collectShapeHandlesLocked(physW, physH)
	// Preserve priority order for fuselage handles (perimeter > caps > stations > splits).
	bestIdx := -1
	bestDist := 1e9
	for i, h := range handles {
		sx, sy, ok := e.projectWorldLocked(h.worldPos, physW, physH)
		if !ok {
			continue
		}
		hitR := h.hitRadius
		if hitR < 15.0 {
			hitR = 15.0
		}
		d := math.Hypot(float64(px)-sx, float64(py)-sy)
		if d <= hitR && d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	// Keep '+' split handles (<= 12px) and dead-center clicks on node handles (<= 4.5px)
	// directly clickable even when an axis arrow passes near them; otherwise let the
	// foreground active-node 3D axis gizmo win over background handles.
	directLimit := 4.5
	if bestIdx >= 0 && handles[bestIdx].kind == shapeHandleWingSplit {
		directLimit = 12.0
	}
	if bestIdx >= 0 && bestDist <= directLimit {
		return handles[bestIdx], true
	}
	if e != nil && e.ctrl != nil && !e.ctrl.ShowLoopEditor && !e.ctrl.FuselageHandlesVisible() && e.ctrl.WingHandlesVisible() {
		if axisHandle, ok := e.hitTestWingAxisGizmoLocked(px, py, physW, physH); ok {
			return axisHandle, true
		}
	}
	if bestIdx < 0 {
		return shapeHandle3D{}, false
	}
	return handles[bestIdx], true
}

func (e *viewportEngine) beginShapeHandleDragLocked(h shapeHandle3D, px, py float32) bool {
	if h.kind.isFuselage() {
		return e.beginFuselageShapeDragLocked(h, px, py)
	}
	if h.kind.isWing() {
		return e.beginWingShapeDragLocked(h, px, py)
	}
	return false
}

func (e *viewportEngine) projectAxisDeltaLocked(origin, dir math3d.Vec3, dx, dy float64, physW, physH int) float64 {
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

func (e *viewportEngine) updateShapeHandleDragLocked(px, py float32, physW, physH int) {
	if !e.shapeDrag.active || e.ctrl == nil || e.ctrl.Store == nil {
		return
	}
	if e.shapeDrag.kind.isFuselage() {
		e.updateFuselageShapeDragLocked(px, py, physW, physH)
	} else if e.shapeDrag.kind.isWing() {
		e.updateWingShapeDragLocked(px, py, physW, physH)
	}
}

func (e *viewportEngine) commitShapeHandleDrag(st shapeHandleDragState) {
	if !st.active || e == nil || e.ctrl == nil {
		return
	}
	if st.kind.isFuselage() {
		e.commitFuselageShapeDrag(st)
	} else if st.kind.isWing() {
		e.commitWingShapeDrag(st)
	}
}

func (e *viewportEngine) drawShapeHandlesOverlayLocked(img *image.RGBA, physW, physH int) {
	if img == nil || physW < 8 || physH < 8 || e.ctrl == nil {
		return
	}
	if e.ctrl.ShowLoopEditor || e.ctrl.FuselageHandlesVisible() {
		e.drawFuselageShapeOverlayLocked(img, physW, physH)
		return
	}
	if e.ctrl.WingHandlesVisible() {
		e.drawWingShapeOverlayLocked(img, physW, physH)
	}
}

func drawDashedLineRGBA(img *image.RGBA, x0, y0, x1, y1, radius, dashLen, gapLen float64, c color.RGBA) {
	dx, dy := x1-x0, y1-y0
	total := math.Hypot(dx, dy)
	if total < 2.0 {
		return
	}
	ux, uy := dx/total, dy/total
	step := dashLen + gapLen
	for d := 0.0; d < total; d += step {
		dEnd := math.Min(total, d+dashLen)
		drawGizmoThickLine(img, x0+ux*d, y0+uy*d, x0+ux*dEnd, y0+uy*dEnd, radius, c)
	}
}

func drawDiamondRGBA(img *image.RGBA, cx, cy, r float64, c color.RGBA) {
	if img == nil {
		return
	}
	pad := int(math.Ceil(r)) + 1
	minX := max(img.Bounds().Min.X, int(math.Floor(cx))-pad)
	maxX := min(img.Bounds().Max.X-1, int(math.Ceil(cx))+pad)
	minY := max(img.Bounds().Min.Y, int(math.Floor(cy))-pad)
	maxY := min(img.Bounds().Max.Y-1, int(math.Ceil(cy))+pad)
	for y := minY; y <= maxY; y++ {
		dy := math.Abs(float64(y) + 0.5 - cy)
		for x := minX; x <= maxX; x++ {
			d := math.Abs(float64(x)+0.5-cx) + dy
			if d <= r+0.75 {
				alpha := math.Max(0, math.Min(1, r+0.75-d))
				drawGizmoBlendPixel(img, x, y, c, alpha)
			}
		}
	}
}

func drawPlusRGBA(img *image.RGBA, cx, cy, arm float64, c color.RGBA) {
	drawGizmoThickLine(img, cx-arm, cy, cx+arm, cy, 1.0, c)
	drawGizmoThickLine(img, cx, cy-arm, cx, cy+arm, 1.0, c)
}

func drawCircleStrokeRGBA(img *image.RGBA, cx, cy, r, halfW float64, c color.RGBA) {
	if img == nil {
		return
	}
	pad := int(math.Ceil(r+halfW)) + 1
	minX := max(img.Bounds().Min.X, int(math.Floor(cx))-pad)
	maxX := min(img.Bounds().Max.X-1, int(math.Ceil(cx))+pad)
	minY := max(img.Bounds().Min.Y, int(math.Floor(cy))-pad)
	maxY := min(img.Bounds().Max.Y-1, int(math.Ceil(cy))+pad)
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			d := math.Abs(math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) - r)
			if d <= halfW+0.75 {
				alpha := math.Max(0, math.Min(1, halfW+0.75-d))
				drawGizmoBlendPixel(img, x, y, c, alpha)
			}
		}
	}
}
