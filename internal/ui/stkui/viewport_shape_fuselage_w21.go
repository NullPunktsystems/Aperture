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
	minPerimHandleOffM      = 0.14
	fuselageHandleHitRadius = 16.0
	fuselageSplitHitRadius  = 15.0
)

func clampF64(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func cloneFuselageSpecSTK(f model.FuselageSpec) model.FuselageSpec {
	cp := f
	if len(f.Sections) > 0 {
		cp.Sections = make([]model.FuselageSection, len(f.Sections))
		for i, sec := range f.Sections {
			sCopy := sec
			if len(sec.ContourYZ) > 0 {
				sCopy.ContourYZ = append([][2]float64(nil), sec.ContourYZ...)
			}
			cp.Sections[i] = sCopy
		}
	}
	return cp
}

func fuselageLocalAxesSTK(rotDeg math3d.Vec3) (xAxis, yAxis, zAxis math3d.Vec3) {
	xAxis = math3d.Vec3{X: 1}
	yAxis = math3d.Vec3{Y: 1}
	zAxis = math3d.Vec3{Z: 1}
	if rotDeg.X != 0 || rotDeg.Y != 0 || rotDeg.Z != 0 {
		zero := math3d.Vec3{}
		xAxis = model.RotatePointAboutEulerDeg(xAxis, zero, rotDeg).Normalized()
		yAxis = model.RotatePointAboutEulerDeg(yAxis, zero, rotDeg).Normalized()
		zAxis = model.RotatePointAboutEulerDeg(zAxis, zero, rotDeg).Normalized()
	}
	return xAxis, yAxis, zAxis
}

func fuselageEndHandleOffsetM(f model.FuselageSpec, endIdx int) float64 {
	n := len(f.Sections)
	if n == 0 {
		return 0.2
	}
	fuseLen := math.Abs(f.Sections[n-1].StationX - f.Sections[0].StationX)
	endR := model.FuselageSectionMaxRadius(f.Sections[endIdx])
	return clampF64(math.Max(endR*0.45, fuseLen*0.05), 0.12, 0.55)
}

func fuselageEndHandleWorldPositionsSTK(f model.FuselageSpec) (frontW, rearW math3d.Vec3, ok bool) {
	n := len(f.Sections)
	if n == 0 {
		return math3d.Vec3{}, math3d.Vec3{}, false
	}
	axisX, _, _ := fuselageLocalAxesSTK(f.RotationDeg)
	noseW := uiapp.FuselageStationCenterWorld(f, 0)
	tailW := uiapp.FuselageStationCenterWorld(f, n-1)
	frontOff := fuselageEndHandleOffsetM(f, 0)
	if model.FuselageCapHasLength(f.EffectiveFrontCapType()) {
		if eff := f.EffectiveFrontCapLenM(); eff > 1e-4 {
			frontOff = math.Max(0.02, eff)
		}
	}
	rearOff := fuselageEndHandleOffsetM(f, n-1)
	if model.FuselageCapHasLength(f.EffectiveRearCapType()) {
		if eff := f.EffectiveRearCapLenM(); eff > 1e-4 {
			rearOff = math.Max(0.02, eff)
		}
	}
	return noseW.Sub(axisX.Scale(frontOff)), tailW.Add(axisX.Scale(rearOff)), true
}

func fuselagePerimeterHandlePositionsSTK(f model.FuselageSpec, sIdx int) (posY, posTop, posBot math3d.Vec3, ok bool) {
	if sIdx < 0 || sIdx >= len(f.Sections) {
		return math3d.Vec3{}, math3d.Vec3{}, math3d.Vec3{}, false
	}
	sec := f.Sections[sIdx]
	center := uiapp.FuselageStationCenterWorld(f, sIdx)
	_, axisY, axisZ := fuselageLocalAxesSTK(f.RotationDeg)
	w, _ := uiapp.FuselageSectionEffectiveDims(sec)
	botZ, topZ := uiapp.FuselageSectionBoundsZ(sec)
	offY := math.Max(0.5*w, minPerimHandleOffM)
	offTop := math.Max(topZ-sec.CenterZ, minPerimHandleOffM)
	offBot := math.Max(sec.CenterZ-botZ, minPerimHandleOffM)
	return center.Add(axisY.Scale(offY)), center.Add(axisZ.Scale(offTop)), center.Sub(axisZ.Scale(offBot)), true
}

func fuselageSectionContour2D(sec model.FuselageSection) [][2]float64 {
	if len(sec.ContourYZ) >= 3 {
		return sec.ContourYZ
	}
	pts, _, _, _ := uiapp.GenerateFuselagePresetContour(sec.Shape, sec.Width, sec.Height, 24)
	return pts
}

func fuselageStationWorldPointsSTK(f model.FuselageSpec, sIdx int) ([]math3d.Vec3, bool) {
	if sIdx < 0 || sIdx >= len(f.Sections) {
		return nil, false
	}
	sec := f.Sections[sIdx]
	open, _, _ := f.EffectiveOpenArc(sec)
	pts2D := fuselageSectionContour2D(sec)
	if len(pts2D) < 2 {
		return nil, false
	}
	hasRot := f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0
	var pivot math3d.Vec3
	if hasRot {
		pivot = uiapp.FuselageRotationPivot(f)
	}
	hasContour := len(sec.ContourYZ) >= 3
	out := make([]math3d.Vec3, len(pts2D))
	for i, pt := range pts2D {
		y, z := pt[0], pt[1]
		if hasContour {
			if sec.RotateDeg != 0 {
				rad := sec.RotateDeg * math.Pi / 180.0
				cr, sr := math.Cos(rad), math.Sin(rad)
				y, z = y*cr-z*sr, y*sr+z*cr
			}
			y += sec.OffsetY
		}
		w := math3d.Vec3{
			X: f.OriginCAD.X + sec.StationX,
			Y: f.OriginCAD.Y + y,
			Z: f.OriginCAD.Z + sec.CenterZ + z,
		}
		if hasRot {
			w = model.RotatePointAboutEulerDeg(w, pivot, f.RotationDeg)
		}
		out[i] = w
	}
	return out, open
}

func fuselageCapDragTargetSTK(origCapType string, origCapLen, lenDelta float64) (capType string, capLen float64) {
	targetLen := origCapLen + lenDelta
	if targetLen <= 0.01 {
		return model.FuselageCapFlat, 0
	}
	if model.FuselageCapHasLength(origCapType) {
		return origCapType, targetLen
	}
	return model.FuselageCapRound, targetLen
}

func (e *viewportEngine) activeFuselageForShapeLocked() (int, int, model.FuselageSpec, bool) {
	if e == nil || e.ctrl == nil {
		return -1, -1, model.FuselageSpec{}, false
	}
	snap := e.ctrl.ActiveModelSnapshot()
	if snap == nil || len(snap.Geometry.Fuselages) == 0 {
		return -1, -1, model.FuselageSpec{}, false
	}
	fIdx := e.ctrl.SelectedFuselageIndex()
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		fIdx = e.ctrl.ActiveFuselageIndex(snap)
	}
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		return -1, -1, model.FuselageSpec{}, false
	}
	fus := snap.Geometry.Fuselages[fIdx]
	if len(fus.Sections) == 0 {
		return -1, -1, model.FuselageSpec{}, false
	}
	activeSta := e.ctrl.ActiveStation
	if activeSta < 0 {
		activeSta = 0
	} else if activeSta >= len(fus.Sections) {
		activeSta = len(fus.Sections) - 1
	}
	return fIdx, activeSta, fus, true
}

func (e *viewportEngine) collectFuselageShapeHandlesLocked(physW, physH int) []shapeHandle3D {
	fIdx, activeSta, fus, ok := e.activeFuselageForShapeLocked()
	if !ok {
		return nil
	}
	nSta := len(fus.Sections)
	axisX, axisY, axisZ := fuselageLocalAxesSTK(fus.RotationDeg)
	handles := make([]shapeHandle3D, 0, nSta)

	// 1. Active station +Y Width / +Z Top / -Z Bottom outer-perimeter handles (highest priority).
	if posY, posTop, posBot, hasPerim := fuselagePerimeterHandlePositionsSTK(fus, activeSta); hasPerim {
		handles = append(handles,
			shapeHandle3D{
				kind:       shapeHandleFusWidth,
				compIdx:    fIdx,
				sectionIdx: activeSta,
				worldPos:   posY,
				axisDir:    axisY,
				hitRadius:  fuselageHandleHitRadius,
				col:        color.RGBA{R: 52, G: 211, B: 153, A: 255},
			},
			shapeHandle3D{
				kind:       shapeHandleFusHeightTop,
				compIdx:    fIdx,
				sectionIdx: activeSta,
				worldPos:   posTop,
				axisDir:    axisZ,
				hitRadius:  fuselageHandleHitRadius,
				col:        color.RGBA{R: 56, G: 189, B: 248, A: 255},
			},
			shapeHandle3D{
				kind:       shapeHandleFusHeightBot,
				compIdx:    fIdx,
				sectionIdx: activeSta,
				worldPos:   posBot,
				axisDir:    axisZ,
				hitRadius:  fuselageHandleHitRadius,
				col:        color.RGBA{R: 96, G: 165, B: 250, A: 255},
			},
		)
	}

	// 2. Front / Rear Cap rounding end-handles.
	if frontW, rearW, hasEnds := fuselageEndHandleWorldPositionsSTK(fus); hasEnds {
		handles = append(handles,
			shapeHandle3D{
				kind:       shapeHandleFusCapFront,
				compIdx:    fIdx,
				sectionIdx: 0,
				worldPos:   frontW,
				axisDir:    axisX,
				hitRadius:  fuselageHandleHitRadius,
				col:        color.RGBA{R: 96, G: 165, B: 250, A: 255},
			},
			shapeHandle3D{
				kind:       shapeHandleFusCapRear,
				compIdx:    fIdx,
				sectionIdx: nSta - 1,
				worldPos:   rearW,
				axisDir:    axisX,
				hitRadius:  fuselageHandleHitRadius,
				col:        color.RGBA{R: 96, G: 165, B: 250, A: 255},
			},
		)
	}

	// 3. Centerline station nodes.
	centers := make([]math3d.Vec3, nSta)
	for i := 0; i < nSta; i++ {
		centers[i] = uiapp.FuselageStationCenterWorld(fus, i)
		col := color.RGBA{R: 186, G: 198, B: 214, A: 245}
		if i == activeSta {
			col = color.RGBA{R: 232, G: 111, B: 58, A: 255}
		}
		handles = append(handles, shapeHandle3D{
			kind:       shapeHandleFusStationX,
			compIdx:    fIdx,
			sectionIdx: i,
			worldPos:   centers[i],
			axisDir:    axisX,
			hitRadius:  fuselageHandleHitRadius,
			col:        col,
		})
	}

	// 4. Midpoint '+' split handles between adjacent stations.
	for i := 0; i < nSta-1; i++ {
		if physW > 0 && physH > 0 {
			ax, ay, okA := e.projectWorldLocked(centers[i], physW, physH)
			bx, by, okB := e.projectWorldLocked(centers[i+1], physW, physH)
			if !okA || !okB || math.Hypot(bx-ax, by-ay) < 28.0 {
				continue
			}
		}
		mid := centers[i].Add(centers[i+1]).Scale(0.5)
		handles = append(handles, shapeHandle3D{
			kind:       shapeHandleFusSplit,
			compIdx:    fIdx,
			sectionIdx: i,
			worldPos:   mid,
			axisDir:    axisX,
			hitRadius:  fuselageSplitHitRadius,
			col:        color.RGBA{R: 74, G: 144, B: 226, A: 255},
		})
	}
	return handles
}

func (e *viewportEngine) beginFuselageShapeDragLocked(h shapeHandle3D, px, py float32) bool {
	if e == nil || e.ctrl == nil || e.ctrl.Store == nil {
		return false
	}
	snap := e.ctrl.Store.Snapshot()
	if snap == nil || h.compIdx < 0 || h.compIdx >= len(snap.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpecSTK(snap.Geometry.Fuselages[h.compIdx])
	if len(orig.Sections) == 0 {
		return false
	}
	var origCapType string
	var origCapLen float64
	var initReadout string
	switch h.kind {
	case shapeHandleFusStationX, shapeHandleFusWidth, shapeHandleFusHeightTop, shapeHandleFusHeightBot:
		if h.sectionIdx < 0 || h.sectionIdx >= len(orig.Sections) {
			return false
		}
		e.ctrl.SetActiveStation(h.sectionIdx)
		sec := orig.Sections[h.sectionIdx]
		w, hh := uiapp.FuselageSectionEffectiveDims(sec)
		switch h.kind {
		case shapeHandleFusWidth:
			initReadout = fmt.Sprintf("W %.3fm", w)
		case shapeHandleFusHeightTop:
			initReadout = fmt.Sprintf("Top %.3fm", hh)
		case shapeHandleFusHeightBot:
			initReadout = fmt.Sprintf("Bot %.3fm", hh)
		case shapeHandleFusStationX:
			initReadout = fmt.Sprintf("X %.3fm", sec.StationX)
		}
	case shapeHandleFusCapFront:
		origCapType = orig.EffectiveFrontCapType()
		if model.FuselageCapHasLength(origCapType) {
			origCapLen = orig.EffectiveFrontCapLenM()
			initReadout = fmt.Sprintf("Front %.3fm", origCapLen)
		} else {
			initReadout = "Front Flat"
		}
	case shapeHandleFusCapRear:
		origCapType = orig.EffectiveRearCapType()
		if model.FuselageCapHasLength(origCapType) {
			origCapLen = orig.EffectiveRearCapLenM()
			initReadout = fmt.Sprintf("Rear %.3fm", origCapLen)
		} else {
			initReadout = "Rear Flat"
		}
	default:
		return false
	}

	e.shapeDrag = shapeHandleDragState{
		active:      true,
		kind:        h.kind,
		compIdx:     h.compIdx,
		sectionIdx:  h.sectionIdx,
		origin:      h.worldPos,
		axisDir:     h.axisDir,
		startX:      px,
		startY:      py,
		origFus:     orig,
		origCapType: origCapType,
		origCapLen:  origCapLen,
		curCapType:  origCapType,
		curCapLen:   origCapLen,
		readout:     initReadout,
	}
	return true
}

func (e *viewportEngine) updateFuselageShapeDragLocked(px, py float32, physW, physH int) {
	st := &e.shapeDrag
	dxPx := float64(px - st.startX)
	dyPx := float64(py - st.startY)
	if !st.moved && math.Hypot(dxPx, dyPx) >= 2.0 {
		st.moved = true
	}

	snap := e.ctrl.Store.Snapshot()
	if snap == nil || st.compIdx < 0 || st.compIdx >= len(snap.Geometry.Fuselages) {
		return
	}
	axisX, axisY, axisZ := fuselageLocalAxesSTK(st.origFus.RotationDeg)

	var next model.FuselageSpec
	var ok bool
	switch st.kind {
	case shapeHandleFusStationX:
		dX := e.projectAxisDeltaLocked(st.origin, axisX, dxPx, dyPx, physW, physH)
		dZ := e.projectAxisDeltaLocked(st.origin, axisZ, dxPx, dyPx, physW, physH)
		st.deltaX, st.deltaZ = dX, dZ
		next, ok = uiapp.MoveFuselageStationSpec(st.origFus, st.sectionIdx, dX, dZ)
		if ok && st.sectionIdx < len(next.Sections) {
			st.readout = fmt.Sprintf("X %.3fm", next.Sections[st.sectionIdx].StationX)
		} else if st.sectionIdx < len(st.origFus.Sections) {
			st.readout = fmt.Sprintf("X %.3fm", st.origFus.Sections[st.sectionIdx].StationX)
		}
	case shapeHandleFusWidth:
		dY := e.projectAxisDeltaLocked(st.origin, axisY, dxPx, dyPx, physW, physH)
		origW, origH := uiapp.FuselageSectionEffectiveDims(st.origFus.Sections[st.sectionIdx])
		targetW := math.Max(uiapp.MinFuselageStationDimM, origW+2.0*dY)
		st.curVal = targetW
		st.curAux = origH
		st.readout = fmt.Sprintf("W %.3fm", targetW)
		next, ok = uiapp.ResizeFuselageStationSpec(st.origFus, st.sectionIdx, targetW, origH)
	case shapeHandleFusHeightTop:
		dZ := e.projectAxisDeltaLocked(st.origin, axisZ, dxPx, dyPx, physW, physH)
		st.deltaZ = dZ
		next, ok = uiapp.ResizeFuselageStationTopSpec(st.origFus, st.sectionIdx, dZ)
		if ok && st.sectionIdx < len(next.Sections) {
			st.readout = fmt.Sprintf("Top %.3fm", next.Sections[st.sectionIdx].Height)
		} else if st.sectionIdx < len(st.origFus.Sections) {
			st.readout = fmt.Sprintf("Top %.3fm", math.Max(uiapp.MinFuselageStationDimM, st.origFus.Sections[st.sectionIdx].Height))
		}
	case shapeHandleFusHeightBot:
		dZ := e.projectAxisDeltaLocked(st.origin, axisZ, dxPx, dyPx, physW, physH)
		st.deltaZ = dZ
		next, ok = uiapp.ResizeFuselageStationBottomSpec(st.origFus, st.sectionIdx, dZ)
		if ok && st.sectionIdx < len(next.Sections) {
			st.readout = fmt.Sprintf("Bot %.3fm", next.Sections[st.sectionIdx].Height)
		} else if st.sectionIdx < len(st.origFus.Sections) {
			st.readout = fmt.Sprintf("Bot %.3fm", math.Max(uiapp.MinFuselageStationDimM, st.origFus.Sections[st.sectionIdx].Height))
		}
	case shapeHandleFusCapFront, shapeHandleFusCapRear:
		isRear := st.kind == shapeHandleFusCapRear
		dX := e.projectAxisDeltaLocked(st.origin, axisX, dxPx, dyPx, physW, physH)
		lenDelta := dX
		if !isRear {
			lenDelta = -dX
		}
		capType, capLen := fuselageCapDragTargetSTK(st.origCapType, st.origCapLen, lenDelta)
		st.curCapType = capType
		st.curCapLen = capLen
		prefix := "Front"
		if isRear {
			prefix = "Rear"
		}
		if model.FuselageCapHasLength(capType) {
			st.readout = fmt.Sprintf("%s %.3fm", prefix, capLen)
		} else {
			st.readout = prefix + " Flat"
		}
		next, ok = uiapp.SetFuselageEndCapSpec(st.origFus, isRear, capType, capLen)
	default:
		return
	}
	if !ok {
		e.ctrl.ClearPreview()
		return
	}
	if cp, err := snap.Clone(); err == nil && cp != nil {
		cp.Geometry.Fuselages[st.compIdx] = next
		e.ctrl.SetPreviewModel(cp)
	}
	e.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
}

func (e *viewportEngine) commitFuselageShapeDrag(st shapeHandleDragState) {
	if e == nil || e.ctrl == nil {
		return
	}
	switch st.kind {
	case shapeHandleFusStationX:
		if st.moved {
			e.ctrl.MoveFuselageStation(st.compIdx, st.sectionIdx, st.deltaX, st.deltaZ)
		}
	case shapeHandleFusWidth:
		if st.moved && st.curVal >= uiapp.MinFuselageStationDimM {
			e.ctrl.ResizeFuselageStation(st.compIdx, st.sectionIdx, st.curVal, st.curAux)
		}
	case shapeHandleFusHeightTop:
		if st.moved {
			e.ctrl.ResizeFuselageStationTop(st.compIdx, st.sectionIdx, st.deltaZ)
		}
	case shapeHandleFusHeightBot:
		if st.moved {
			e.ctrl.ResizeFuselageStationBottom(st.compIdx, st.sectionIdx, st.deltaZ)
		}
	case shapeHandleFusCapFront, shapeHandleFusCapRear:
		isRear := st.kind == shapeHandleFusCapRear
		if !st.moved {
			if !model.FuselageCapHasLength(st.origCapType) && len(st.origFus.Sections) > 0 {
				endIdx := 0
				if isRear {
					endIdx = len(st.origFus.Sections) - 1
				}
				e.ctrl.SetFuselageEndCap(st.compIdx, isRear, model.FuselageCapRound, uiapp.DefaultFuselageCapLength(st.origFus.Sections[endIdx]))
			}
			return
		}
		e.ctrl.SetFuselageEndCap(st.compIdx, isRear, st.curCapType, st.curCapLen)
	default:
	}
}

func (e *viewportEngine) drawFuselageShapeOverlayLocked(img *image.RGBA, physW, physH int) {
	_, activeSta, fus, ok := e.activeFuselageForShapeLocked()
	if !ok {
		return
	}
	nSta := len(fus.Sections)
	shadow := color.RGBA{R: 12, G: 16, B: 22, A: 225}
	inactiveRing := color.RGBA{R: 186, G: 204, B: 224, A: 155}
	activeRing := color.RGBA{R: 232, G: 111, B: 58, A: 255}
	spineCol := color.RGBA{R: 164, G: 184, B: 208, A: 175}
	brightRim := color.RGBA{R: 248, G: 250, B: 252, A: 255}
	amberCol := color.RGBA{R: 245, G: 176, B: 65, A: 255}

	drawRing := func(pts []math3d.Vec3, open bool, col color.RGBA, r float64) {
		if len(pts) < 2 {
			return
		}
		for i := 0; i < len(pts); i++ {
			next := i + 1
			if next >= len(pts) {
				if open {
					break
				}
				next = 0
			}
			ax, ay, okA := e.projectWorldLocked(pts[i], physW, physH)
			bx, by, okB := e.projectWorldLocked(pts[next], physW, physH)
			if okA && okB {
				drawGizmoThickLine(img, ax, ay, bx, by, r, col)
			}
		}
	}

	var mirFus *model.FuselageSpec
	if fus.Symmetric && math.Abs(fus.OriginCAD.Y) > 1e-4 {
		mCopy := fus
		mCopy.Symmetric = false
		mCopy.OriginCAD = math3d.Vec3{X: fus.OriginCAD.X, Y: -fus.OriginCAD.Y, Z: fus.OriginCAD.Z}
		mCopy.RotationDeg = math3d.Vec3{X: -fus.RotationDeg.X, Y: fus.RotationDeg.Y, Z: -fus.RotationDeg.Z}
		mirFus = &mCopy
	}

	// 1. Non-active station rings.
	for i := 0; i < nSta; i++ {
		if i == activeSta {
			continue
		}
		if pts, open := fuselageStationWorldPointsSTK(fus, i); len(pts) >= 2 {
			drawRing(pts, open, inactiveRing, 1.0)
		}
		if mirFus != nil {
			if mPts, mOpen := fuselageStationWorldPointsSTK(*mirFus, i); len(mPts) >= 2 {
				drawRing(mPts, mOpen, inactiveRing, 1.0)
			}
		}
	}

	// 2. Active station ring in bold Signal Orange with contrast halo.
	if mirFus != nil {
		if mPts, mOpen := fuselageStationWorldPointsSTK(*mirFus, activeSta); len(mPts) >= 2 {
			drawRing(mPts, mOpen, shadow, 2.5)
			drawRing(mPts, mOpen, activeRing, 1.5)
		}
	}
	activePts, activeOpen := fuselageStationWorldPointsSTK(fus, activeSta)
	if len(activePts) >= 2 {
		drawRing(activePts, activeOpen, shadow, 3.0)
		drawRing(activePts, activeOpen, activeRing, 1.8)
	}

	// 3. Centerline spine & perimeter guide lines.
	centers := make([]math3d.Vec3, nSta)
	for i := 0; i < nSta; i++ {
		centers[i] = uiapp.FuselageStationCenterWorld(fus, i)
		if i > 0 {
			ax, ay, okA := e.projectWorldLocked(centers[i-1], physW, physH)
			bx, by, okB := e.projectWorldLocked(centers[i], physW, physH)
			if okA && okB {
				drawDashedLineRGBA(img, ax, ay, bx, by, 1.0, 5.0, 4.0, spineCol)
			}
		}
	}
	if ax, ay, okA := e.projectWorldLocked(centers[activeSta], physW, physH); okA {
		if posY, posTop, posBot, hasPerim := fuselagePerimeterHandlePositionsSTK(fus, activeSta); hasPerim {
			for _, wp := range [3]math3d.Vec3{posY, posTop, posBot} {
				if bx, by, okB := e.projectWorldLocked(wp, physW, physH); okB {
					drawDashedLineRGBA(img, ax, ay, bx, by, 1.0, 4.0, 3.0, spineCol)
				}
			}
		}
	}
	if frontW, rearW, hasEnds := fuselageEndHandleWorldPositionsSTK(fus); hasEnds {
		if ax, ay, okA := e.projectWorldLocked(centers[0], physW, physH); okA {
			if bx, by, okB := e.projectWorldLocked(frontW, physW, physH); okB {
				drawDashedLineRGBA(img, ax, ay, bx, by, 1.0, 4.0, 3.0, color.RGBA{R: 96, G: 165, B: 250, A: 220})
			}
		}
		if ax, ay, okA := e.projectWorldLocked(centers[nSta-1], physW, physH); okA {
			if bx, by, okB := e.projectWorldLocked(rearW, physW, physH); okB {
				drawDashedLineRGBA(img, ax, ay, bx, by, 1.0, 4.0, 3.0, color.RGBA{R: 96, G: 165, B: 250, A: 220})
			}
		}
	}

	// 4. Interactive handles & crisp CAD handle tags / live drag readout.
	tagBg := color.RGBA{R: 22, G: 24, B: 26, A: 238}
	tagFg := color.RGBA{R: 242, G: 244, B: 247, A: 255}
	handles := e.collectFuselageShapeHandlesLocked(physW, physH)
	for _, h := range handles {
		sx, sy, okP := e.projectWorldLocked(h.worldPos, physW, physH)
		if !okP {
			continue
		}
		isDrag := e.shapeDrag.active && e.shapeDrag.kind == h.kind && e.shapeDrag.sectionIdx == h.sectionIdx
		isHov := e.hoverShape.kind == h.kind && e.hoverShape.sectionIdx == h.sectionIdx
		fill := h.col
		r := 6.6
		if isDrag {
			fill = activeRing
			r = 8.8
		} else if isHov {
			fill = amberCol
			r = 7.8
		}
		switch h.kind {
		case shapeHandleFusSplit, shapeHandleFusCapFront, shapeHandleFusCapRear:
			if isDrag || isHov {
				drawGizmoFilledCircle(img, sx, sy, r+3.0, brightRim)
			}
			drawGizmoFilledCircle(img, sx, sy, r+2.0, shadow)
			drawGizmoFilledCircle(img, sx, sy, r, fill)
			drawPlusRGBA(img, sx, sy, 3.4, brightRim)
			if isDrag && e.shapeDrag.readout != "" {
				drawOverlayTag(img, int(sx)+12, int(sy)-16, e.shapeDrag.readout, tagBg, activeRing, tagFg)
			} else if h.kind == shapeHandleFusCapFront {
				drawOverlayTag(img, int(sx)+10, int(sy)-6, "F", tagBg, fill, tagFg)
			} else if h.kind == shapeHandleFusCapRear {
				drawOverlayTag(img, int(sx)+10, int(sy)-6, "R", tagBg, fill, tagFg)
			}
		case shapeHandleFusWidth, shapeHandleFusHeightTop, shapeHandleFusHeightBot:
			if isDrag || isHov {
				drawDiamondRGBA(img, sx, sy, r+3.2, brightRim)
			}
			drawDiamondRGBA(img, sx, sy, r+2.0, shadow)
			drawDiamondRGBA(img, sx, sy, r, fill)
			if isDrag && e.shapeDrag.readout != "" {
				drawOverlayTag(img, int(sx)+12, int(sy)-16, e.shapeDrag.readout, tagBg, activeRing, tagFg)
			} else {
				tag := "+Y"
				tx, ty := int(sx)+12, int(sy)-6
				if h.kind == shapeHandleFusHeightTop {
					tag = "+Z"
					tx, ty = int(sx)+10, int(sy)-16
				} else if h.kind == shapeHandleFusHeightBot {
					tag = "-Z"
					tx, ty = int(sx)+10, int(sy)+6
				}
				drawOverlayTag(img, tx, ty, tag, tagBg, fill, tagFg)
			}
		default:
			if h.sectionIdx == activeSta || isDrag || isHov {
				drawGizmoFilledCircle(img, sx, sy, r+2.6, brightRim)
			}
			drawGizmoFilledCircle(img, sx, sy, r+1.6, shadow)
			drawGizmoFilledCircle(img, sx, sy, r, fill)
			if isDrag && e.shapeDrag.readout != "" {
				drawOverlayTag(img, int(sx)+12, int(sy)-16, e.shapeDrag.readout, tagBg, activeRing, tagFg)
			}
		}
	}

	// 5. Highlight active/hovered 2D CSE vertex directly on the 3D active station ring.
	if e.ctrl.ShowLoopEditor && len(activePts) > 0 {
		drawVert := func(vIdx int, active bool) {
			if vIdx < 0 || vIdx >= len(activePts) {
				return
			}
			if vx, vy, okV := e.projectWorldLocked(activePts[vIdx], physW, physH); okV {
				if active {
					drawGizmoFilledCircle(img, vx, vy, 7.2, shadow)
					drawGizmoFilledCircle(img, vx, vy, 5.2, activeRing)
					drawGizmoFilledCircle(img, vx, vy, 2.4, brightRim)
				} else {
					drawGizmoFilledCircle(img, vx, vy, 6.0, shadow)
					drawGizmoFilledCircle(img, vx, vy, 4.2, amberCol)
				}
			}
		}
		if e.ctrl.HoverCSEVert >= 0 && e.ctrl.HoverCSEVert != e.ctrl.ActiveCSEVert {
			drawVert(e.ctrl.HoverCSEVert, false)
		}
		if e.ctrl.ActiveCSEVert >= 0 {
			drawVert(e.ctrl.ActiveCSEVert, true)
		}
	}
}
