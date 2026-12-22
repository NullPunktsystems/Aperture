package stkui

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const (
	cseVertHitRadiusPx = 14.0
	cseEdgeHitRadiusPx = 10.0
	cseCatmullSubdivs  = 8
)

// catmullRomCentripetal evaluates a centripetal Catmull-Rom spline (alpha=0.5)
// between p1 and p2 for t in [0, 1].
func catmullRomCentripetal(p0, p1, p2, p3 [2]float64, t float64) [2]float64 {
	const alpha = 0.5
	knot := func(ti float64, a, b [2]float64) float64 {
		d := math.Hypot(b[0]-a[0], b[1]-a[1])
		if d < 1e-9 {
			return ti + 1e-4
		}
		return ti + math.Pow(d, alpha)
	}
	t0 := 0.0
	t1 := knot(t0, p0, p1)
	t2 := knot(t1, p1, p2)
	t3 := knot(t2, p2, p3)
	u := t1 + t*(t2-t1)

	lerp := func(a, b [2]float64, ta, tb, x float64) [2]float64 {
		den := tb - ta
		if math.Abs(den) < 1e-9 {
			return a
		}
		w1 := (tb - x) / den
		w2 := (x - ta) / den
		return [2]float64{w1*a[0] + w2*b[0], w1*a[1] + w2*b[1]}
	}
	a1 := lerp(p0, p1, t0, t1, u)
	a2 := lerp(p1, p2, t1, t2, u)
	a3 := lerp(p2, p3, t2, t3, u)
	b1 := lerp(a1, a2, t0, t2, u)
	b2 := lerp(a2, a3, t1, t3, u)
	return lerp(b1, b2, t1, t2, u)
}

func sampleClosedCatmullRom(pts [][2]float64, subdivs int) [][2]float64 {
	if len(pts) < 3 {
		return pts
	}
	if subdivs < 2 {
		subdivs = 2
	}
	subdivsF := float64(subdivs)
	if subdivsF == 0 {
		return pts
	}
	out := make([][2]float64, 0, len(pts)*subdivs)
	for i := range pts {
		i0 := (i - 1 + len(pts)) % len(pts)
		i2 := (i + 1) % len(pts)
		i3 := (i + 2) % len(pts)
		var p0, p2, p3 [2]float64
		p1 := pts[i]
		if i0 >= 0 && i0 < len(pts) {
			p0 = pts[i0]
		}
		if i2 >= 0 && i2 < len(pts) {
			p2 = pts[i2]
		}
		if i3 >= 0 && i3 < len(pts) {
			p3 = pts[i3]
		}
		for s := 0; s < subdivs; s++ {
			t := float64(s) / subdivsF
			out = append(out, catmullRomCentripetal(p0, p1, p2, p3, t))
		}
	}
	return out
}

func cseContourViewTransform(pts [][2]float64, widthM, heightM float64, physW, physH int, zoom float64) (cx, cy, scale float64) {
	cx = float64(physW) * 0.5
	cy = float64(physH) * 0.5
	maxR := math.Max(widthM, heightM) * 0.5
	for _, p := range pts {
		if ay := math.Abs(p[0]); ay > maxR {
			maxR = ay
		}
		if az := math.Abs(p[1]); az > maxR {
			maxR = az
		}
	}
	if maxR < 0.01 {
		maxR = 0.01
	}
	if zoom < 0.35 || math.IsNaN(zoom) || math.IsInf(zoom, 0) {
		zoom = 1.0
	} else if zoom > 6.0 {
		zoom = 6.0
	}
	minDim := math.Min(float64(physW), float64(physH))
	if maxR == 0 {
		return cx, cy, 1.0
	}
	scale = (minDim * 0.36 / maxR) * zoom
	return cx, cy, scale
}

func cseWorldToCanvas(y, z, cx, cy, scale float64) (float64, float64) {
	return cx + y*scale, cy - z*scale
}

func cseCanvasToWorld(px, py, cx, cy, scale float64) (float64, float64) {
	if scale <= 1e-9 {
		return 0, 0
	}
	return (px - cx) / scale, (cy - py) / scale
}

func syncSectionBoundsFromContourSTK(sec *model.FuselageSection) {
	if sec == nil || len(sec.ContourYZ) < 3 {
		return
	}
	minY, maxY := sec.ContourYZ[0][0], sec.ContourYZ[0][0]
	minZ, maxZ := sec.ContourYZ[0][1], sec.ContourYZ[0][1]
	for _, p := range sec.ContourYZ[1:] {
		if p[0] < minY {
			minY = p[0]
		}
		if p[0] > maxY {
			maxY = p[0]
		}
		if p[1] < minZ {
			minZ = p[1]
		}
		if p[1] > maxZ {
			maxZ = p[1]
		}
	}
	sec.Width = math.Max(uiapp.MinFuselageStationDimM, maxY-minY)
	sec.Height = math.Max(uiapp.MinFuselageStationDimM, maxZ-minZ)
}

func findMirrorPartner(pts [][2]float64, skipIdx int, targetY, targetZ, tol float64) int {
	bestIdx := -1
	bestDist := tol
	for j, pt := range pts {
		if j == skipIdx {
			continue
		}
		d := math.Hypot(pt[0]-targetY, pt[1]-targetZ)
		if d < bestDist {
			bestDist = d
			bestIdx = j
		}
	}
	return bestIdx
}

func applyCSEVertexDrag(sec *model.FuselageSection, vIdx int, y, z float64, mirrorY, mirrorZ bool) bool {
	if sec == nil || math.IsNaN(y) || math.IsInf(y, 0) || math.IsNaN(z) || math.IsInf(z, 0) {
		return false
	}
	uiapp.EnsureSectionContourYZ(sec, 16)
	n := len(sec.ContourYZ)
	if vIdx < 0 || vIdx >= n {
		return false
	}
	orig := sec.ContourYZ[vIdx]
	tol := math.Max(0.05, math.Max(sec.Width, sec.Height)*0.25)

	partnerY := -1
	if mirrorY && math.Abs(orig[0]) > 1e-4 {
		partnerY = findMirrorPartner(sec.ContourYZ, vIdx, -orig[0], orig[1], tol)
	}
	partnerZ := -1
	if mirrorZ && math.Abs(orig[1]) > 1e-4 {
		partnerZ = findMirrorPartner(sec.ContourYZ, vIdx, orig[0], -orig[1], tol)
	}
	partnerYZ := -1
	if mirrorY && mirrorZ && math.Abs(orig[0]) > 1e-4 && math.Abs(orig[1]) > 1e-4 {
		partnerYZ = findMirrorPartner(sec.ContourYZ, vIdx, -orig[0], -orig[1], tol)
	}

	sec.ContourYZ[vIdx] = [2]float64{y, z}
	if partnerY >= 0 && partnerY != vIdx {
		sec.ContourYZ[partnerY] = [2]float64{-y, z}
	}
	if partnerZ >= 0 && partnerZ != vIdx && partnerZ != partnerY {
		sec.ContourYZ[partnerZ] = [2]float64{y, -z}
	}
	if partnerYZ >= 0 && partnerYZ != vIdx && partnerYZ != partnerY && partnerYZ != partnerZ {
		sec.ContourYZ[partnerYZ] = [2]float64{-y, -z}
	}
	syncSectionBoundsFromContourSTK(sec)
	return true
}

func (s *Shell) activeCSEContourSnapshot() (fIdx, sIdx int, fus model.FuselageSpec, pts [][2]float64, ok bool) {
	if s == nil || s.ctrl == nil {
		return -1, -1, model.FuselageSpec{}, nil, false
	}
	snap := s.ctrl.ActiveModelSnapshot()
	if snap == nil || len(snap.Geometry.Fuselages) == 0 {
		return -1, -1, model.FuselageSpec{}, nil, false
	}
	fIdx = s.ctrl.SelectedFuselageIndex()
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		fIdx = s.ctrl.ActiveFuselageIndex(snap)
	}
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		fIdx = 0
	}
	fus = snap.Geometry.Fuselages[fIdx]
	if len(fus.Sections) == 0 {
		return fIdx, -1, fus, nil, false
	}
	sIdx = s.ctrl.ActiveStation
	if sIdx < 0 {
		sIdx = 0
	} else if sIdx >= len(fus.Sections) {
		sIdx = len(fus.Sections) - 1
	}
	pts = fuselageSectionContour2D(fus.Sections[sIdx])
	return fIdx, sIdx, fus, pts, true
}

// renderCSECanvas renders the interactive 2D Cross-Section Editor canvas into an
// *image.RGBA ViewportFrame for `<viewport id="cse" />`.
// Unchanged frames hit the cached RGBA buffer and version with 0 pixel writes
// and 0 GPU texture re-uploads.
func (s *Shell) renderCSECanvas(physW, physH int) stk.ViewportFrame {
	if s == nil || physW < 8 || physH < 8 {
		return stk.ViewportFrame{}
	}
	st := s.cseState()
	fIdx, sIdx, sec, hasSec := s.activeCSEContourMeta()

	st.mu.Lock()
	defer st.mu.Unlock()

	if st.canvasZoom <= 0 {
		st.canvasZoom = 1.0
	}
	var cHash uint64
	if hasSec && len(sec.ContourYZ) > 0 {
		cHash = hashContourYZ(sec.ContourYZ)
	}
	key := cseCanvasCacheKey{
		physW:         physW,
		physH:         physH,
		dark:          s.dark,
		zoomBits:      math.Float64bits(st.canvasZoom),
		mirrorY:       st.mirrorY,
		mirrorZ:       st.mirrorZ,
		hasSec:        hasSec,
		fIdx:          fIdx,
		sIdx:          sIdx,
		widthBits:     math.Float64bits(sec.Width),
		heightBits:    math.Float64bits(sec.Height),
		shape:         sec.Shape,
		contourLen:    len(sec.ContourYZ),
		contourHash:   cHash,
		selectedVert:  st.selectedVert,
		multiSelHash:  st.multiSelHashLocked(),
		hoverVert:     st.hoverVert,
		marqueeActive: st.marqueeActive,
		marqueeX0:     int(st.marqueeStartX),
		marqueeY0:     int(st.marqueeStartY),
		marqueeX1:     int(st.marqueeEndX),
		marqueeY1:     int(st.marqueeEndY),
	}
	if st.canvasCacheValid && st.canvasCacheKey.equal(key) && st.canvasImg != nil {
		return stk.ViewportFrame{
			Image:   st.canvasImg,
			Version: st.canvasVer,
		}
	}

	var pts [][2]float64
	if hasSec {
		pts = fuselageSectionContour2D(sec)
	}

	if st.canvasImg == nil || st.canvasImg.Bounds().Dx() != physW || st.canvasImg.Bounds().Dy() != physH {
		st.canvasImg = image.NewRGBA(image.Rect(0, 0, physW, physH))
	}
	img := st.canvasImg

	bg := color.RGBA{R: 20, G: 24, B: 32, A: 255}
	gridCol := color.RGBA{R: 38, G: 45, B: 58, A: 255}
	axisCol := color.RGBA{R: 84, G: 98, B: 118, A: 255}
	polyCol := color.RGBA{R: 120, G: 138, B: 162, A: 140}
	if !s.dark {
		bg = color.RGBA{R: 244, G: 245, B: 247, A: 255}
		gridCol = color.RGBA{R: 218, G: 222, B: 230, A: 255}
		axisCol = color.RGBA{R: 142, G: 150, B: 164, A: 255}
		polyCol = color.RGBA{R: 130, G: 140, B: 156, A: 150}
	}

	wM, hM := 1.0, 1.0
	if hasSec {
		wM = sec.Width
		hM = sec.Height
	}
	cx, cy, scale := cseContourViewTransform(pts, wM, hM, physW, physH, st.canvasZoom)
	st.lastViewCX = cx
	st.lastViewCY = cy
	st.lastViewScale = scale
	st.lastPhysW = physW
	st.lastPhysH = physH

	// 1-2. Cached background + engineering grid + Y/Z axes + symmetry indicators.
	staticKey := cseCanvasStaticKey{
		physW:   physW,
		physH:   physH,
		dark:    s.dark,
		cxBits:  math.Float64bits(cx),
		cyBits:  math.Float64bits(cy),
		mirrorY: st.mirrorY,
		mirrorZ: st.mirrorZ,
	}
	if !st.canvasBgValid || !st.canvasBgKey.equal(staticKey) || st.canvasBgImg == nil ||
		st.canvasBgImg.Bounds().Dx() != physW || st.canvasBgImg.Bounds().Dy() != physH {
		if st.canvasBgImg == nil || st.canvasBgImg.Bounds().Dx() != physW || st.canvasBgImg.Bounds().Dy() != physH {
			st.canvasBgImg = image.NewRGBA(image.Rect(0, 0, physW, physH))
		}
		bgImg := st.canvasBgImg
		fillImageRGBA(bgImg, bg)

		gridStepPx := 28.0
		for x := cx; x < float64(physW); x += gridStepPx {
			drawGizmoThickLine(bgImg, x, 0, x, float64(physH-1), 0.45, gridCol)
		}
		for x := cx - gridStepPx; x >= 0; x -= gridStepPx {
			drawGizmoThickLine(bgImg, x, 0, x, float64(physH-1), 0.45, gridCol)
		}
		for y := cy; y < float64(physH); y += gridStepPx {
			drawGizmoThickLine(bgImg, 0, y, float64(physW-1), y, 0.45, gridCol)
		}
		for y := cy - gridStepPx; y >= 0; y -= gridStepPx {
			drawGizmoThickLine(bgImg, 0, y, float64(physW-1), y, 0.45, gridCol)
		}

		drawGizmoThickLine(bgImg, cx, 0, cx, float64(physH-1), 0.85, axisCol)
		drawGizmoThickLine(bgImg, 0, cy, float64(physW-1), cy, 0.85, axisCol)
		if st.mirrorY {
			drawDashedLineRGBA(bgImg, cx, 6, cx, float64(physH-7), 1.1, 6, 4, color.RGBA{R: 56, G: 189, B: 248, A: 210})
		}
		if st.mirrorZ {
			drawDashedLineRGBA(bgImg, 6, cy, float64(physW-7), cy, 1.1, 6, 4, color.RGBA{R: 52, G: 211, B: 153, A: 210})
		}
		st.canvasBgKey = staticKey
		st.canvasBgValid = true
	}
	copy(img.Pix, st.canvasBgImg.Pix)

	// 3. Control polygon + smooth centripetal Catmull-Rom closed contour.
	if len(pts) >= 3 {
		for i := 0; i < len(pts); i++ {
			next := (i + 1) % len(pts)
			ax, ay := cseWorldToCanvas(pts[i][0], pts[i][1], cx, cy, scale)
			bx, by := cseWorldToCanvas(pts[next][0], pts[next][1], cx, cy, scale)
			drawDashedLineRGBA(img, ax, ay, bx, by, 0.7, 4, 3, polyCol)
		}

		st.curveBuf = sampleClosedCatmullRomInto(st.curveBuf, pts, cseCatmullSubdivs)
		curve := st.curveBuf
		curveCol := color.RGBA{R: 232, G: 111, B: 58, A: 255}
		if nCurve := len(curve); nCurve > 0 {
			for i := 0; i < nCurve; i++ {
				next := (i + 1) % nCurve
				ax, ay := cseWorldToCanvas(curve[i][0], curve[i][1], cx, cy, scale)
				bx, by := cseWorldToCanvas(curve[next][0], curve[next][1], cx, cy, scale)
				drawGizmoThickLine(img, ax, ay, bx, by, 1.4, curveCol)
			}
		}

		// 4. Draggable vertex handles.
		shadow := color.RGBA{R: 12, G: 16, B: 22, A: 230}
		normCol := color.RGBA{R: 226, G: 232, B: 240, A: 255}
		hovCol := color.RGBA{R: 245, G: 176, B: 65, A: 255}
		actCol := color.RGBA{R: 232, G: 111, B: 58, A: 255}
		white := color.RGBA{R: 255, G: 255, B: 255, A: 255}

		for i, p := range pts {
			vx, vy := cseWorldToCanvas(p[0], p[1], cx, cy, scale)
			isSel := st.isVertSelectedLocked(i)
			isPrimary := i == st.selectedVert
			isHov := i == st.hoverVert
			if isSel {
				drawGizmoFilledCircle(img, vx, vy, 7.2, shadow)
				drawGizmoFilledCircle(img, vx, vy, 5.4, actCol)
				if isPrimary {
					drawGizmoFilledCircle(img, vx, vy, 2.2, white)
				}
			} else if isHov {
				drawGizmoFilledCircle(img, vx, vy, 6.4, shadow)
				drawGizmoFilledCircle(img, vx, vy, 4.8, hovCol)
			} else {
				drawGizmoFilledCircle(img, vx, vy, 5.2, shadow)
				drawGizmoFilledCircle(img, vx, vy, 3.6, normCol)
			}
		}
	}

	// 5. Crisp Industrial CAD Shift+Drag marquee rectangle.
	if st.marqueeActive {
		drawCSEMarqueeRect(img, st.marqueeStartX, st.marqueeStartY, st.marqueeEndX, st.marqueeEndY, s.dark)
	}

	st.canvasCacheKey = key
	st.canvasCacheValid = true
	st.canvasVer++
	st.canvasRasterCount++
	return stk.ViewportFrame{
		Image:   img,
		Version: st.canvasVer,
	}
}

func (s *Shell) cancelCSECanvasDrag() bool {
	if s == nil {
		return false
	}
	st := s.cseState()
	st.mu.Lock()
	active := st.dragActive || st.marqueeActive
	st.dragActive = false
	st.dragMoved = false
	st.dragVert = -1
	st.dragVerts = nil
	st.dragHasUpdated = false
	st.marqueeActive = false
	st.marqueeMoved = false
	st.mu.Unlock()
	if active && s.ctrl != nil {
		s.ctrl.ClearPreview()
		s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
	}
	return active
}

// handleCSECanvasPointer handles interactive vertex drag, hover, and edge-click
// subdivision on the 2D CSE canvas `<viewport id="cse" />`.
func (s *Shell) handleCSECanvasPointer(a *stk.App, ev stk.PointerEvent) {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return
	}
	fIdx, sIdx, fus, pts, hasSec := s.activeCSEContourSnapshot()
	if !hasSec || len(pts) < 3 {
		return
	}

	st := s.cseState()
	physW, physH := ev.PhysW, ev.PhysH
	st.mu.Lock()
	if physW <= 0 {
		physW = st.lastPhysW
	}
	if physH <= 0 {
		physH = st.lastPhysH
	}
	if physW < 8 {
		physW = 296
	}
	if physH < 8 {
		physH = 220
	}
	if st.canvasZoom <= 0 {
		st.canvasZoom = 1.0
	}
	cx, cy, scale := st.lastViewCX, st.lastViewCY, st.lastViewScale
	if scale <= 1e-6 || st.lastPhysW != physW || st.lastPhysH != physH {
		cx, cy, scale = cseContourViewTransform(pts, fus.Sections[sIdx].Width, fus.Sections[sIdx].Height, physW, physH, st.canvasZoom)
		st.lastViewCX, st.lastViewCY, st.lastViewScale = cx, cy, scale
		st.lastPhysW, st.lastPhysH = physW, physH
	}

	hitVertex := func(px, py float64, maxR float64) int {
		best := -1
		bestD := maxR
		for i, p := range pts {
			vx, vy := cseWorldToCanvas(p[0], p[1], cx, cy, scale)
			if d := math.Hypot(px-vx, py-vy); d <= bestD {
				bestD = d
				best = i
			}
		}
		return best
	}

	var insertAfter int = -1
	var insertY, insertZ float64
	var commitOrig, commitNext model.FuselageSpec
	var commitFIdx, commitSIdx int
	var shouldCommit bool
	var needSync bool
	var needInvalidate bool
	var statusHint string

	switch ev.Kind {
	case stk.PointerMove:
		if !st.dragActive && !st.marqueeActive {
			hv := hitVertex(float64(ev.X), float64(ev.Y), cseVertHitRadiusPx)
			if hv != st.hoverVert {
				st.hoverVert = hv
				s.ctrl.HoverCSEVert = hv
				needInvalidate = true
			}
		}

	case stk.PointerPress:
		if !ev.Buttons.Contain(stk.ButtonPrimary) {
			break
		}
		shiftHeld := ev.Modifiers.Contain(stk.ModShift)
		vIdx := hitVertex(float64(ev.X), float64(ev.Y), cseVertHitRadiusPx)
		if shiftHeld {
			if vIdx >= 0 {
				st.toggleSelectedVertLocked(vIdx)
				s.ctrl.ActiveCSEVert = st.selectedVert
				needSync = true
				needInvalidate = true
				break
			}
			st.marqueeActive = true
			st.marqueeMoved = false
			st.marqueeStartX = ev.X
			st.marqueeStartY = ev.Y
			st.marqueeEndX = ev.X
			st.marqueeEndY = ev.Y
			needInvalidate = true
			break
		}
		if vIdx >= 0 {
			if !st.isVertSelectedLocked(vIdx) || st.selectedVertCountLocked() <= 1 {
				st.setSingleSelectedVertLocked(vIdx)
			} else {
				st.selectedVert = vIdx
			}
			st.dragActive = true
			st.dragMoved = false
			st.dragVert = vIdx
			st.dragVerts = st.selectedVertsSliceLocked(len(pts))
			st.dragStartY = pts[vIdx][0]
			st.dragStartZ = pts[vIdx][1]
			st.dragFusIdx = fIdx
			st.dragStaIdx = sIdx
			st.dragHasUpdated = false
			if snap := s.ctrl.Store.Snapshot(); snap != nil && fIdx < len(snap.Geometry.Fuselages) {
				orig := cloneFuselageSpecSTK(snap.Geometry.Fuselages[fIdx])
				if sIdx < len(orig.Sections) {
					uiapp.EnsureSectionContourYZ(&orig.Sections[sIdx], len(pts))
				}
				st.dragOrigFus = orig
			}
			s.ctrl.ActiveCSEVert = vIdx
			needSync = true
			needInvalidate = true
			break
		}
		// Click on contour edge => insert vertex at clicked (Y, Z).
		bestEdge := -1
		bestD := cseEdgeHitRadiusPx
		for i := 0; i < len(pts); i++ {
			next := (i + 1) % len(pts)
			ax, ay := cseWorldToCanvas(pts[i][0], pts[i][1], cx, cy, scale)
			bx, by := cseWorldToCanvas(pts[next][0], pts[next][1], cx, cy, scale)
			if d := pointToSegDist2D(float64(ev.X), float64(ev.Y), ax, ay, bx, by); d <= bestD {
				bestD = d
				bestEdge = i
			}
		}
		if bestEdge >= 0 {
			insertAfter = bestEdge
			insertY, insertZ = cseCanvasToWorld(float64(ev.X), float64(ev.Y), cx, cy, scale)
		}

	case stk.PointerDrag:
		if st.marqueeActive {
			st.marqueeEndX = ev.X
			st.marqueeEndY = ev.Y
			if math.Hypot(float64(ev.X-st.marqueeStartX), float64(ev.Y-st.marqueeStartY)) > 3.0 {
				st.marqueeMoved = true
			}
			needInvalidate = true
			break
		}
		if !st.dragActive || st.dragVert < 0 {
			break
		}
		wy, wz := cseCanvasToWorld(float64(ev.X), float64(ev.Y), cx, cy, scale)
		dy := wy - st.dragStartY
		dz := wz - st.dragStartZ
		updated := cloneFuselageSpecSTK(st.dragOrigFus)
		if st.dragStaIdx >= 0 && st.dragStaIdx < len(updated.Sections) {
			if applyCSEMultiVertexDrag(&updated.Sections[st.dragStaIdx], st.dragVert, st.dragVerts, dy, dz, st.mirrorY, st.mirrorZ) {
				st.dragMoved = true
				st.dragUpdatedFus = updated
				st.dragHasUpdated = true
				if snap := s.ctrl.Store.Snapshot(); snap != nil && st.dragFusIdx < len(snap.Geometry.Fuselages) {
					cp, err := snap.Clone()
					if err == nil && cp != nil {
						cp.Geometry.Fuselages[st.dragFusIdx] = updated
						s.ctrl.SetPreviewModel(cp)
						s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
					}
				}
				needInvalidate = true
			}
		}

	case stk.PointerRelease, stk.PointerCancel:
		cancelled := ev.Kind == stk.PointerCancel
		if st.marqueeActive {
			if !cancelled {
				endX, endY := ev.X, ev.Y
				if st.marqueeMoved || math.Hypot(float64(endX-st.marqueeStartX), float64(endY-st.marqueeStartY)) > 3.0 {
					count := st.selectMarqueeVertsLocked(pts, cx, cy, scale, fus.Sections[sIdx].Width, fus.Sections[sIdx].Height, st.marqueeStartX, st.marqueeStartY, endX, endY)
					s.ctrl.ActiveCSEVert = st.selectedVert
					if count > 0 {
						statusHint = fmt.Sprintf("Selected %d contour vertices", count)
					} else {
						statusHint = "Cleared contour vertex selection"
					}
					needSync = true
				}
			}
			st.marqueeActive = false
			st.marqueeMoved = false
			needInvalidate = true
		}
		if st.dragActive {
			if !cancelled && st.dragMoved && st.dragHasUpdated {
				shouldCommit = true
				commitOrig = cloneFuselageSpecSTK(st.dragOrigFus)
				commitNext = cloneFuselageSpecSTK(st.dragUpdatedFus)
				commitFIdx = st.dragFusIdx
				commitSIdx = st.dragStaIdx
			}
			st.dragActive = false
			st.dragMoved = false
			st.dragVert = -1
			st.dragVerts = nil
			st.dragHasUpdated = false
			s.ctrl.ClearPreview()
			needSync = true
			needInvalidate = true
		}
	}
	st.mu.Unlock()

	if statusHint != "" {
		s.setCSEStatusHint(statusHint)
	}

	if insertAfter >= 0 {
		newV := insertAfter + 1
		if _, ok := s.ctrl.EditFuselageStationTracked(fIdx, sIdx, "Insert CSE contour vertex", func(sec *model.FuselageSection) {
			uiapp.EnsureSectionContourYZ(sec, len(pts))
			n := len(sec.ContourYZ)
			if n < 3 || insertAfter >= n {
				return
			}
			out := make([][2]float64, 0, n+1)
			out = append(out, sec.ContourYZ[:insertAfter+1]...)
			out = append(out, [2]float64{insertY, insertZ})
			out = append(out, sec.ContourYZ[insertAfter+1:]...)
			sec.ContourYZ = out
			syncSectionBoundsFromContourSTK(sec)
		}); ok {
			st.mu.Lock()
			st.setSingleSelectedVertLocked(newV)
			st.mu.Unlock()
			s.ctrl.ActiveCSEVert = newV
			s.setCSEStatusHint(fmt.Sprintf("Inserted contour vertex %d", newV+1))
			needSync = true
			needInvalidate = true
		}
	}

	if shouldCommit {
		fi := commitFIdx
		origCopy := commitOrig
		nextCopy := commitNext
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("cse-drag-vert-%d-%d", fi, commitSIdx),
			Desc:  fmt.Sprintf("Drag CSE contour vertex (station %d)", commitSIdx+1),
			Paths: []string{"geometry.fuselages", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				if fi < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fi] = cloneFuselageSpecSTK(nextCopy)
					uiapp.RecomputeReferenceGeom(m)
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if fi < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fi] = cloneFuselageSpecSTK(origCopy)
					uiapp.RecomputeReferenceGeom(m)
				}
				return nil
			},
		}
		_ = s.ctrl.CommitEditInteractive(cmd)
		needSync = true
		needInvalidate = true
	}

	if needSync {
		s.syncCSEAndShapeState()
	}
	if needInvalidate && a != nil {
		a.Invalidate()
	}
}

// handleCSECanvasScroll zooms the 2D CSE canvas smoothly around the contour origin.
func (s *Shell) handleCSECanvasScroll(a *stk.App, ev stk.ScrollEvent) {
	if s == nil || ev.DY == 0 {
		return
	}
	st := s.cseState()
	st.mu.Lock()
	if st.canvasZoom <= 0 {
		st.canvasZoom = 1.0
	}
	factor := math.Exp(float64(-ev.DY) * 0.0018)
	st.canvasZoom = clampF64(st.canvasZoom*factor, 0.35, 6.0)
	st.mu.Unlock()
	if a != nil {
		a.Invalidate()
	}
}
