package stkui

import (
	"fmt"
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
	shapeHandleFusHeight
	shapeHandleWingSpan
	shapeHandleWingChord
)

type shapeHandle3D struct {
	kind       shapeHandleKind
	compIdx    int // fuselage or wing index
	sectionIdx int
	worldPos   math3d.Vec3
	axisDir    math3d.Vec3
	col        color.RGBA
}

type shapeHandleDragState struct {
	active     bool
	kind       shapeHandleKind
	compIdx    int
	sectionIdx int
	origin     math3d.Vec3
	axisDir    math3d.Vec3
	startVal   float64
	curVal     float64
	accum      float64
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

func (e *viewportEngine) collectShapeHandlesLocked() []shapeHandle3D {
	if e == nil || e.ctrl == nil {
		return nil
	}
	snap := e.ctrl.ActiveModelSnapshot()
	if snap == nil {
		return nil
	}

	if e.ctrl.ShowLoopEditor || e.ctrl.FuselageHandlesVisible() {
		fIdx := e.ctrl.SelectedFuselageIndex()
		if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
			fIdx = e.ctrl.ActiveFuselageIndex(snap)
		}
		if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
			return nil
		}
		fus := snap.Geometry.Fuselages[fIdx]
		if len(fus.Sections) == 0 {
			return nil
		}
		activeSta := e.ctrl.ActiveStation
		if activeSta < 0 {
			activeSta = 0
		} else if activeSta >= len(fus.Sections) {
			activeSta = len(fus.Sections) - 1
		}

		var handles []shapeHandle3D
		// Centerline station X handles for every station.
		for i, sec := range fus.Sections {
			pos := math3d.Vec3{
				X: fus.OriginCAD.X + sec.StationX,
				Y: fus.OriginCAD.Y + sec.OffsetY,
				Z: fus.OriginCAD.Z + sec.CenterZ,
			}
			col := color.RGBA{R: 148, G: 163, B: 184, A: 230}
			if i == activeSta {
				col = color.RGBA{R: 244, G: 114, B: 182, A: 255}
			}
			handles = append(handles, shapeHandle3D{
				kind:       shapeHandleFusStationX,
				compIdx:    fIdx,
				sectionIdx: i,
				worldPos:   pos,
				axisDir:    math3d.Vec3{X: 1},
				col:        col,
			})
		}
		// Active station +Y (Width) and +Z (Height) perimeter handles.
		sec := fus.Sections[activeSta]
		cen := math3d.Vec3{
			X: fus.OriginCAD.X + sec.StationX,
			Y: fus.OriginCAD.Y + sec.OffsetY,
			Z: fus.OriginCAD.Z + sec.CenterZ,
		}
		handles = append(handles,
			shapeHandle3D{
				kind:       shapeHandleFusWidth,
				compIdx:    fIdx,
				sectionIdx: activeSta,
				worldPos:   cen.Add(math3d.Vec3{Y: math.Max(0.02, sec.Width*0.5)}),
				axisDir:    math3d.Vec3{Y: 1},
				col:        color.RGBA{R: 52, G: 211, B: 153, A: 255},
			},
			shapeHandle3D{
				kind:       shapeHandleFusHeight,
				compIdx:    fIdx,
				sectionIdx: activeSta,
				worldPos:   cen.Add(math3d.Vec3{Z: math.Max(0.02, sec.Height*0.5)}),
				axisDir:    math3d.Vec3{Z: 1},
				col:        color.RGBA{R: 56, G: 189, B: 248, A: 255},
			},
		)
		return handles
	}

	if e.ctrl.WingHandlesVisible() {
		wIdx := e.ctrl.SelectedWingIndex()
		if wIdx < 0 || wIdx >= len(snap.Geometry.Wings) {
			return nil
		}
		w := snap.Geometry.Wings[wIdx]
		var handles []shapeHandle3D
		for i, sec := range w.Sections {
			le := math3d.Vec3{
				X: w.OriginCAD.X + sec.OffsetCAD.X,
				Y: w.OriginCAD.Y + sec.SpanY + sec.OffsetCAD.Y,
				Z: w.OriginCAD.Z + sec.OffsetCAD.Z,
			}
			te := le.Add(math3d.Vec3{X: math.Max(0.02, sec.Chord)})
			handles = append(handles,
				shapeHandle3D{
					kind:       shapeHandleWingSpan,
					compIdx:    wIdx,
					sectionIdx: i,
					worldPos:   le,
					axisDir:    math3d.Vec3{Y: 1},
					col:        color.RGBA{R: 52, G: 211, B: 153, A: 255},
				},
				shapeHandle3D{
					kind:       shapeHandleWingChord,
					compIdx:    wIdx,
					sectionIdx: i,
					worldPos:   te,
					axisDir:    math3d.Vec3{X: 1},
					col:        color.RGBA{R: 251, G: 191, B: 36, A: 255},
				},
			)
		}
		return handles
	}

	return nil
}

func (e *viewportEngine) hitTestShapeHandleLocked(px, py float32, physW, physH int) (shapeHandle3D, bool) {
	handles := e.collectShapeHandlesLocked()
	if len(handles) == 0 {
		return shapeHandle3D{}, false
	}
	bestIdx := -1
	bestDist := 18.0
	for i, h := range handles {
		sx, sy, ok := e.projectWorldLocked(h.worldPos, physW, physH)
		if !ok {
			continue
		}
		d := math.Hypot(float64(px)-sx, float64(py)-sy)
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return shapeHandle3D{}, false
	}
	return handles[bestIdx], true
}

func (e *viewportEngine) beginShapeHandleDragLocked(h shapeHandle3D) bool {
	if e == nil || e.ctrl == nil || e.ctrl.Store == nil {
		return false
	}
	snap := e.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	var startVal float64
	switch h.kind {
	case shapeHandleFusStationX, shapeHandleFusWidth, shapeHandleFusHeight:
		if h.compIdx < 0 || h.compIdx >= len(snap.Geometry.Fuselages) {
			return false
		}
		fus := snap.Geometry.Fuselages[h.compIdx]
		if h.sectionIdx < 0 || h.sectionIdx >= len(fus.Sections) {
			return false
		}
		e.ctrl.SetActiveStation(h.sectionIdx)
		sec := fus.Sections[h.sectionIdx]
		switch h.kind {
		case shapeHandleFusStationX:
			startVal = sec.StationX
		case shapeHandleFusWidth:
			startVal = sec.Width
		case shapeHandleFusHeight:
			startVal = sec.Height
		}
	case shapeHandleWingSpan, shapeHandleWingChord:
		if h.compIdx < 0 || h.compIdx >= len(snap.Geometry.Wings) {
			return false
		}
		w := snap.Geometry.Wings[h.compIdx]
		if h.sectionIdx < 0 || h.sectionIdx >= len(w.Sections) {
			return false
		}
		if h.kind == shapeHandleWingSpan {
			startVal = w.Sections[h.sectionIdx].SpanY
		} else {
			startVal = w.Sections[h.sectionIdx].Chord
		}
	default:
		return false
	}
	e.shapeDrag = shapeHandleDragState{
		active:     true,
		kind:       h.kind,
		compIdx:    h.compIdx,
		sectionIdx: h.sectionIdx,
		origin:     h.originOrWorld(h.worldPos),
		axisDir:    h.axisDir,
		startVal:   startVal,
		curVal:     startVal,
	}
	return true
}

func (h shapeHandle3D) originOrWorld(p math3d.Vec3) math3d.Vec3 {
	return p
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

func (e *viewportEngine) updateShapeHandleDragLocked(dx, dy float64, physW, physH int) {
	if !e.shapeDrag.active || e.ctrl == nil || e.ctrl.Store == nil {
		return
	}
	delta := e.projectAxisDeltaLocked(e.shapeDrag.origin, e.shapeDrag.axisDir, dx, dy, physW, physH)
	if math.IsNaN(delta) || math.IsInf(delta, 0) {
		return
	}
	e.shapeDrag.accum += delta
	snap := e.ctrl.Store.Snapshot()
	if snap == nil {
		return
	}
	cp, err := snap.Clone()
	if err != nil || cp == nil {
		return
	}
	switch e.shapeDrag.kind {
	case shapeHandleFusStationX:
		if e.shapeDrag.compIdx < len(cp.Geometry.Fuselages) && e.shapeDrag.sectionIdx < len(cp.Geometry.Fuselages[e.shapeDrag.compIdx].Sections) {
			nextX := e.shapeDrag.startVal + e.shapeDrag.accum
			e.shapeDrag.curVal = nextX
			cp.Geometry.Fuselages[e.shapeDrag.compIdx].Sections[e.shapeDrag.sectionIdx].StationX = nextX
			_ = cp.Geometry.Fuselages[e.shapeDrag.compIdx].SortSections(e.shapeDrag.sectionIdx)
			e.ctrl.SetPreviewModel(cp)
		}
	case shapeHandleFusWidth:
		if e.shapeDrag.compIdx < len(cp.Geometry.Fuselages) && e.shapeDrag.sectionIdx < len(cp.Geometry.Fuselages[e.shapeDrag.compIdx].Sections) {
			nextW := math.Max(uiapp.MinStationDimM, e.shapeDrag.startVal+e.shapeDrag.accum*2.0)
			e.shapeDrag.curVal = nextW
			cp.Geometry.Fuselages[e.shapeDrag.compIdx].Sections[e.shapeDrag.sectionIdx].Width = nextW
			e.ctrl.SetPreviewModel(cp)
		}
	case shapeHandleFusHeight:
		if e.shapeDrag.compIdx < len(cp.Geometry.Fuselages) && e.shapeDrag.sectionIdx < len(cp.Geometry.Fuselages[e.shapeDrag.compIdx].Sections) {
			nextH := math.Max(uiapp.MinStationDimM, e.shapeDrag.startVal+e.shapeDrag.accum*2.0)
			e.shapeDrag.curVal = nextH
			cp.Geometry.Fuselages[e.shapeDrag.compIdx].Sections[e.shapeDrag.sectionIdx].Height = nextH
			e.ctrl.SetPreviewModel(cp)
		}
	case shapeHandleWingSpan:
		if e.shapeDrag.compIdx < len(cp.Geometry.Wings) && e.shapeDrag.sectionIdx < len(cp.Geometry.Wings[e.shapeDrag.compIdx].Sections) {
			nextSpan := math.Max(0.01, e.shapeDrag.startVal+e.shapeDrag.accum)
			e.shapeDrag.curVal = nextSpan
			cp.Geometry.Wings[e.shapeDrag.compIdx].Sections[e.shapeDrag.sectionIdx].SpanY = nextSpan
			e.ctrl.SetPreviewModel(cp)
		}
	case shapeHandleWingChord:
		if e.shapeDrag.compIdx < len(cp.Geometry.Wings) && e.shapeDrag.sectionIdx < len(cp.Geometry.Wings[e.shapeDrag.compIdx].Sections) {
			nextChord := math.Max(0.01, e.shapeDrag.startVal+e.shapeDrag.accum)
			e.shapeDrag.curVal = nextChord
			cp.Geometry.Wings[e.shapeDrag.compIdx].Sections[e.shapeDrag.sectionIdx].Chord = nextChord
			e.ctrl.SetPreviewModel(cp)
		}
	}
	e.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
}

func (e *viewportEngine) commitShapeHandleDrag(st shapeHandleDragState) {
	if !st.active || e == nil || e.ctrl == nil || math.Abs(st.accum) <= 1e-6 {
		return
	}
	switch st.kind {
	case shapeHandleFusStationX:
		_, _ = e.ctrl.MoveFuselageStationX(st.compIdx, st.sectionIdx, st.curVal)
	case shapeHandleFusWidth:
		if snap := e.ctrl.Store.Snapshot(); snap != nil && st.compIdx < len(snap.Geometry.Fuselages) && st.sectionIdx < len(snap.Geometry.Fuselages[st.compIdx].Sections) {
			curH := snap.Geometry.Fuselages[st.compIdx].Sections[st.sectionIdx].Height
			e.ctrl.SetFuselageStationDims(st.compIdx, st.sectionIdx, st.curVal, curH)
		}
	case shapeHandleFusHeight:
		if snap := e.ctrl.Store.Snapshot(); snap != nil && st.compIdx < len(snap.Geometry.Fuselages) && st.sectionIdx < len(snap.Geometry.Fuselages[st.compIdx].Sections) {
			curW := snap.Geometry.Fuselages[st.compIdx].Sections[st.sectionIdx].Width
			e.ctrl.SetFuselageStationDims(st.compIdx, st.sectionIdx, curW, st.curVal)
		}
	case shapeHandleWingSpan, shapeHandleWingChord:
		e.commitWingSectionHandleEdit(st)
	}
}

func (e *viewportEngine) commitWingSectionHandleEdit(st shapeHandleDragState) {
	if e == nil || e.ctrl == nil || e.ctrl.Store == nil {
		return
	}
	cur := e.ctrl.Store.Snapshot()
	if cur == nil || st.compIdx < 0 || st.compIdx >= len(cur.Geometry.Wings) {
		return
	}
	wOrig := cur.Geometry.Wings[st.compIdx]
	if st.sectionIdx < 0 || st.sectionIdx >= len(wOrig.Sections) {
		return
	}
	origSecs := append([]model.WingSection(nil), wOrig.Sections...)
	nextSecs := append([]model.WingSection(nil), wOrig.Sections...)
	desc := fmt.Sprintf("Shape %s section %d", wOrig.Name, st.sectionIdx+1)
	if st.kind == shapeHandleWingSpan {
		nextSecs[st.sectionIdx].SpanY = math.Max(0.01, st.curVal)
	} else {
		nextSecs[st.sectionIdx].Chord = math.Max(0.01, st.curVal)
	}
	wIdx := st.compIdx
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("shape-wing-%d-%d-%d", wIdx, st.sectionIdx, st.kind),
		Desc:  desc,
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].Sections = append([]model.WingSection(nil), nextSecs...)
				uiapp.RecomputeReferenceGeom(m)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].Sections = append([]model.WingSection(nil), origSecs...)
				uiapp.RecomputeReferenceGeom(m)
			}
			return nil
		},
	}
	_ = e.ctrl.CommitEditInteractive(cmd)
}

func (e *viewportEngine) drawShapeHandlesOverlayLocked(img *image.RGBA, physW, physH int) {
	if img == nil || physW < 8 || physH < 8 {
		return
	}
	handles := e.collectShapeHandlesLocked()
	if len(handles) == 0 {
		return
	}
	shadow := color.RGBA{R: 12, G: 16, B: 22, A: 220}
	for _, h := range handles {
		sx, sy, ok := e.projectWorldLocked(h.worldPos, physW, physH)
		if !ok {
			continue
		}
		drawGizmoFilledCircle(img, sx, sy, 6.5, shadow)
		drawGizmoFilledCircle(img, sx, sy, 4.6, h.col)
	}
}
