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

const (
	wingGizmoCenterPriorityPx = 7.0
	wingGizmoAxisHitDistPx    = 14.0
	wingRadToDeg              = 180.0 / math.Pi
)

var wingAxisGizmoSpecs = [3]struct {
	kind  shapeHandleKind
	label string
	col   color.RGBA
}{
	{kind: shapeHandleWingAxisX, label: "X", col: color.RGBA{R: 235, G: 78, B: 78, A: 255}},
	{kind: shapeHandleWingAxisY, label: "Y", col: color.RGBA{R: 62, G: 196, B: 102, A: 255}},
	{kind: shapeHandleWingAxisZ, label: "Z", col: color.RGBA{R: 68, G: 146, B: 252, A: 255}},
}

func (e *viewportEngine) wingAxisGizmoLengthLocked() float64 {
	if e == nil || e.ctrl == nil {
		return 0.65
	}
	return clampF64(e.ctrl.Camera.Distance*0.085, 0.40, 1.15)
}

func (e *viewportEngine) activeWingGizmoNodeLocked(w model.WingSpec, lePts, tePts []math3d.Vec3) (int, shapeHandleKind, math3d.Vec3, bool) {
	if len(w.Sections) < 2 || len(lePts) != len(w.Sections) || len(tePts) != len(w.Sections) {
		return -1, shapeHandleNone, math3d.Vec3{}, false
	}
	secIdx := 0
	if e != nil && e.ctrl != nil {
		secIdx = e.ctrl.ActiveWingStation
	}
	if secIdx < 0 {
		secIdx = 0
	} else if secIdx >= len(w.Sections) {
		secIdx = len(w.Sections) - 1
	}

	nodeKind := shapeHandleWingLE
	if e != nil {
		switch e.activeWingNodeKind {
		case shapeHandleWingLE, shapeHandleWingTE:
			nodeKind = e.activeWingNodeKind
		case shapeHandleWingTip:
			if secIdx == len(w.Sections)-1 {
				nodeKind = shapeHandleWingTip
			}
		default:
		}
	}

	if secIdx < 0 || secIdx >= len(lePts) || secIdx >= len(tePts) {
		return -1, shapeHandleNone, math3d.Vec3{}, false
	}
	switch nodeKind {
	case shapeHandleWingTE:
		return secIdx, nodeKind, tePts[secIdx], true
	case shapeHandleWingTip:
		return secIdx, nodeKind, lePts[secIdx].Add(tePts[secIdx]).Scale(0.5), true
	default:
		return secIdx, shapeHandleWingLE, lePts[secIdx], true
	}
}

func wingAxisDirByIndex(w model.WingSpec, axis int) math3d.Vec3 {
	lx, ly, lz := wingLocalAxesSTK(w.RotationDeg)
	switch axis {
	case 0:
		return lx
	case 1:
		return ly
	default:
		return lz
	}
}

func (e *viewportEngine) hitTestWingAxisGizmoLocked(px, py float32, physW, physH int) (shapeHandle3D, bool) {
	if e == nil || e.ctrl == nil || !e.ctrl.WingHandlesVisible() {
		return shapeHandle3D{}, false
	}
	snap := e.ctrl.ActiveModelSnapshot()
	if snap == nil {
		return shapeHandle3D{}, false
	}
	wIdx := e.ctrl.SelectedWingIndex()
	if wIdx < 0 || wIdx >= len(snap.Geometry.Wings) {
		return shapeHandle3D{}, false
	}
	w := snap.Geometry.Wings[wIdx]
	lePts, tePts, _, _, _ := wingAnchorsSTK(w)
	secIdx, _, origin, ok := e.activeWingGizmoNodeLocked(w, lePts, tePts)
	if !ok {
		return shapeHandle3D{}, false
	}
	ox, oy, okO := e.projectWorldLocked(origin, physW, physH)
	if !okO {
		return shapeHandle3D{}, false
	}
	// Preserve direct free drag on the center dot as secondary fallback.
	if math.Hypot(float64(px)-ox, float64(py)-oy) <= wingGizmoCenterPriorityPx {
		return shapeHandle3D{}, false
	}

	axisLen := e.wingAxisGizmoLengthLocked()
	bestAxis := -1
	bestDist := wingGizmoAxisHitDistPx
	for axis := 0; axis < 3; axis++ {
		dir := wingAxisDirByIndex(w, axis)
		tx, ty, okT := e.projectWorldLocked(origin.Add(dir.Scale(axisLen)), physW, physH)
		if !okT {
			continue
		}
		if math.Hypot(tx-ox, ty-oy) < 4.0 {
			continue
		}
		d := pointToSegDist2D(float64(px), float64(py), ox, oy, tx, ty)
		if d < bestDist {
			bestDist = d
			bestAxis = axis
		}
	}
	if bestAxis < 0 {
		return shapeHandle3D{}, false
	}
	spec := wingAxisGizmoSpecs[bestAxis]
	return shapeHandle3D{
		kind:       spec.kind,
		compIdx:    wIdx,
		sectionIdx: secIdx,
		worldPos:   origin,
		axisDir:    wingAxisDirByIndex(w, bestAxis),
		hitRadius:  wingGizmoAxisHitDistPx,
		col:        spec.col,
	}, true
}

func (e *viewportEngine) computeWingAxisLockedDragLocked(st *shapeHandleDragState, px, py float32, physW, physH int) (model.WingSpec, string) {
	if st == nil {
		return model.WingSpec{}, ""
	}
	next := cloneWingSpecSTK(st.origWing)
	sIdx := st.sectionIdx
	if sIdx < 0 || sIdx >= len(next.Sections) {
		return next, ""
	}

	dxPx := float64(px - st.startX)
	dyPx := float64(py - st.startY)
	d := e.projectAxisDeltaLocked(st.origin, st.axisDir, dxPx, dyPx, physW, physH)
	if math.IsNaN(d) || math.IsInf(d, 0) {
		d = 0
	}

	switch st.axisLock {
	case 0: // Red X: Sweep / Chord (axial fore/aft)
		if st.nodeKind == shapeHandleWingTE {
			nextChord := math.Max(minWingChordM, st.origWing.Sections[sIdx].Chord+d)
			next.Sections[sIdx].Chord = nextChord
			return next, fmt.Sprintf("DX %+.2FM CHORD %.2FM", nextChord-st.origWing.Sections[sIdx].Chord, nextChord)
		}
		if sIdx == 0 {
			next.OriginCAD.X = st.origWing.OriginCAD.X + d
			return next, fmt.Sprintf("DX %+.2FM X %.2FM", d, next.OriginCAD.X)
		}
		origPrev := st.origWing.Sections[sIdx-1]
		origSec := st.origWing.Sections[sIdx]
		origDS := math.Max(0.05, origSec.SpanY-origPrev.SpanY)
		origSweep := uiapp.EffectiveWingBaySweep(st.origWing, sIdx)
		baseX := origDS * math.Tan(clampF64(origSweep, -1.35, 1.45))
		newSweep := clampF64(math.Atan2(baseX+d, origDS), -1.35, 1.45)
		next.Sections[sIdx].SweepRad = newSweep
		return next, fmt.Sprintf("DX %+.2FM SWEEP %.1FDEG", d, newSweep*wingRadToDeg)

	case 1: // Green Y: Span / Station Y position (clamped between neighbors)
		if sIdx == 0 {
			newY := st.origWing.OriginCAD.Y + d
			if next.Symmetric && newY < 0 {
				newY = 0
			}
			next.OriginCAD.Y = newY
			return next, fmt.Sprintf("DY %+.2FM Y %.2FM", newY-st.origWing.OriginCAD.Y, newY)
		}
		origSec := st.origWing.Sections[sIdx]
		origPrev := st.origWing.Sections[sIdx-1]
		var newSpan float64
		if sIdx < len(next.Sections)-1 {
			newSpan = clampIntermediateWingSpanSTK(
				origPrev.SpanY,
				origSec.SpanY,
				st.origWing.Sections[sIdx+1].SpanY,
				d,
			)
		} else {
			newSpan = math.Max(origPrev.SpanY+0.05, origSec.SpanY+d)
		}
		next.Sections[sIdx].SpanY = newSpan
		return next, fmt.Sprintf("DY %+.2FM SPAN %.2FM", newSpan-origSec.SpanY, newSpan)

	case 2: // Blue Z: Dihedral / Vertical Z offset
		if sIdx == 0 {
			next.OriginCAD.Z = st.origWing.OriginCAD.Z + d
			return next, fmt.Sprintf("DZ %+.2FM Z %.2FM", d, next.OriginCAD.Z)
		}
		origPrev := st.origWing.Sections[sIdx-1]
		origSec := st.origWing.Sections[sIdx]
		origDihedrals := uiapp.EffectiveWingDihedrals(st.origWing)
		origDih := origDihedrals[sIdx]
		origDS := math.Max(0.05, origSec.SpanY-origPrev.SpanY)
		sinD, cosD := math.Sincos(origDih)
		baseY := origDS * cosD
		baseZ := origDS * sinD
		nextY := math.Max(0.0, baseY)
		nextZ := baseZ + d
		newDih := origDih
		if math.Hypot(nextY, nextZ) > 1e-6 {
			newDih = clampF64(math.Atan2(nextZ, nextY), -math.Pi*0.49, math.Pi*0.50)
		}
		next.Sections[sIdx].Dihedral = newDih
		if len(next.Sections) == 2 && sIdx == 1 {
			if math.Abs(st.origWing.Sections[0].Dihedral-st.origWing.Sections[1].Dihedral) < 1e-6 ||
				math.Abs(st.origWing.Sections[0].Dihedral) < 1e-9 {
				next.Sections[0].Dihedral = newDih
			}
		}
		return next, fmt.Sprintf("DZ %+.2FM DIH %.1FDEG", d, newDih*wingRadToDeg)
	}
	return next, ""
}

func (e *viewportEngine) drawWingAxisGizmoLocked(img *image.RGBA, w model.WingSpec, lePts, tePts []math3d.Vec3, physW, physH int) {
	secIdx, _, origin, ok := e.activeWingGizmoNodeLocked(w, lePts, tePts)
	if !ok {
		return
	}
	ox, oy, okO := e.projectWorldLocked(origin, physW, physH)
	if !okO {
		return
	}

	axisLen := e.wingAxisGizmoLengthLocked()
	shadow := color.RGBA{R: 12, G: 16, B: 22, A: 225}
	highlight := color.RGBA{R: 250, G: 204, B: 21, A: 255}
	tagBg := color.RGBA{R: 22, G: 24, B: 26, A: 238}
	tagFg := color.RGBA{R: 242, G: 244, B: 247, A: 255}
	activeOrange := color.RGBA{R: 232, G: 111, B: 58, A: 255}

	activeDragAxis := -1
	if e.shapeDrag.active && e.shapeDrag.axisLock >= 0 && e.shapeDrag.axisLock <= 2 {
		activeDragAxis = e.shapeDrag.axisLock
		// Draw subtle dashed projection guide line along the locked 3D axis.
		guideLen := axisLen * 3.2
		g0 := e.shapeDrag.origin.Add(e.shapeDrag.axisDir.Scale(-guideLen))
		g1 := e.shapeDrag.origin.Add(e.shapeDrag.axisDir.Scale(guideLen))
		if gx0, gy0, ok0 := e.projectWorldLocked(g0, physW, physH); ok0 {
			if gx1, gy1, ok1 := e.projectWorldLocked(g1, physW, physH); ok1 {
				gc := wingAxisGizmoSpecs[activeDragAxis].col
				gc.A = 165
				drawDashedLineRGBA(img, gx0, gy0, gx1, gy1, 1.0, 5.0, 4.0, gc)
			}
		}
	}

	hoverAxis := -1
	switch e.hoverShape.kind {
	case shapeHandleWingAxisX:
		if e.hoverShape.sectionIdx == secIdx {
			hoverAxis = 0
		}
	case shapeHandleWingAxisY:
		if e.hoverShape.sectionIdx == secIdx {
			hoverAxis = 1
		}
	case shapeHandleWingAxisZ:
		if e.hoverShape.sectionIdx == secIdx {
			hoverAxis = 2
		}
	default:
	}

	for axis := 0; axis < 3; axis++ {
		spec := wingAxisGizmoSpecs[axis]
		dir := wingAxisDirByIndex(w, axis)
		tip := origin.Add(dir.Scale(axisLen))
		tx, ty, okT := e.projectWorldLocked(tip, physW, physH)
		if !okT {
			continue
		}
		dx, dy := tx-ox, ty-oy
		segLen := math.Hypot(dx, dy)
		if segLen == 0 {
			continue
		}
		if segLen < 4.0 {
			continue
		}
		col := spec.col
		shaftW := 1.8
		if activeDragAxis == axis || hoverAxis == axis {
			col = highlight
			shaftW = 2.3
		}
		drawGizmoThickLine(img, ox, oy, tx, ty, shaftW+1.2, shadow)
		drawGizmoThickLine(img, ox, oy, tx, ty, shaftW, col)

		if segLen != 0 {
			ux, uy := dx/segLen, dy/segLen
			nx, ny := -uy, ux
			const headLen = 10.5
			const headW = 4.8
			bx, by := tx-ux*headLen, ty-uy*headLen
			drawGizmoFilledTriangle(img, tx, ty, bx+nx*headW, by+ny*headW, bx-nx*headW, by-ny*headW, col)

			if activeDragAxis == axis || hoverAxis == axis {
				drawOverlayTag(img, int(tx+ux*8)-4, int(ty+uy*8)-6, spec.label, tagBg, col, tagFg)
			}
		}
	}

	if e.shapeDrag.active && e.shapeDrag.readout != "" {
		border := activeOrange
		if activeDragAxis >= 0 && activeDragAxis <= 2 {
			border = wingAxisGizmoSpecs[activeDragAxis].col
		}
		drawOverlayTag(img, int(ox)+14, int(oy)-22, e.shapeDrag.readout, tagBg, border, tagFg)
	}
}
