package stkui

import (
	"image"
	"image/color"
	"math"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
)

type gizmoAxisBasis struct {
	dir, u, v math3d.Vec3
	col       color.RGBA
}

var gizmoAxes = [3]gizmoAxisBasis{
	{math3d.Vec3{X: 1}, math3d.Vec3{Y: 1}, math3d.Vec3{Z: 1}, color.RGBA{R: 235, G: 78, B: 78, A: 255}},
	{math3d.Vec3{Y: 1}, math3d.Vec3{X: 1}, math3d.Vec3{Z: 1}, color.RGBA{R: 62, G: 196, B: 102, A: 255}},
	{math3d.Vec3{Z: 1}, math3d.Vec3{X: 1}, math3d.Vec3{Y: 1}, color.RGBA{R: 68, G: 146, B: 252, A: 255}},
}

const (
	gizmoRotateRingScale = 0.78
	gizmoRotateRingSegs  = 40
)

// IsCSEShapeExclusiveActive reports whether 2D CSE or 3D Fuselage/Wing Shape Mode
// is active, requiring the RGB Transform Gizmo to be hidden and hit-test suppressed.
func (e *viewportEngine) IsCSEShapeExclusiveActive() bool {
	if e == nil || e.ctrl == nil {
		return false
	}
	return e.ctrl.ShowLoopEditor || e.ctrl.FuselageHandlesVisible() || e.ctrl.WingHandlesVisible()
}

// CancelGizmoDrag cancels an active gizmo drag, resets gizmo drag state,
// calls e.ctrl.ClearPreview(), and returns true if a gizmo drag was active.
func (e *viewportEngine) CancelGizmoDrag() bool {
	if e == nil {
		return false
	}
	e.mu.Lock()
	if e.gizmoAxis < 0 {
		e.mu.Unlock()
		return false
	}
	e.gizmoAxis = -1
	e.gizmoMode = ""
	e.gizmoAccum = 0
	e.dragging = false
	e.panning = false
	ctrl := e.ctrl
	e.mu.Unlock()
	if ctrl != nil {
		ctrl.SetActiveGizmoAxis(-1)
		ctrl.ClearPreview()
		ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
	}
	return true
}

func (e *viewportEngine) applyRotatePreviewLocked(comps []uint32, hws []string, axis int, deg float64) {
	if e.ctrl == nil || (len(comps) == 0 && len(hws) == 0) {
		return
	}
	var rotDelta math3d.Vec3
	switch axis {
	case 0:
		rotDelta.X = deg
	case 1:
		rotDelta.Y = deg
	case 2:
		rotDelta.Z = deg
	}
	if len(comps) > 0 && e.ctrl.Store != nil {
		if snap := e.ctrl.Store.Snapshot(); snap != nil {
			if cp, err := snap.Clone(); err == nil && cp != nil {
				nFus := len(cp.Geometry.Fuselages)
				nWing := len(cp.Geometry.Wings)
				changed := false
				for _, cid := range comps {
					sel := int(cid)
					if sel >= 1 && sel <= nFus {
						cp.Geometry.Fuselages[sel-1].RotationDeg = cp.Geometry.Fuselages[sel-1].RotationDeg.Add(rotDelta)
						changed = true
					} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
						cp.Geometry.Wings[wIdx].RotationDeg = cp.Geometry.Wings[wIdx].RotationDeg.Add(rotDelta)
						changed = true
					} else if nIdx := sel - nFus - nWing - 1; nIdx >= 0 && nIdx < len(cp.Geometry.Nacelles) {
						cp.Geometry.Nacelles[nIdx].RotationDeg = cp.Geometry.Nacelles[nIdx].RotationDeg.Add(rotDelta)
						changed = true
					}
				}
				if changed {
					e.ctrl.SetPreviewModel(cp)
				}
			}
		}
	}
	if len(hws) > 0 && e.ctrl.LiveHardware != nil {
		cpHW := e.ctrl.LiveHardware.Clone()
		changed := false
		for _, hwID := range hws {
			if it := cpHW.Find(hwID); it != nil {
				it.RotationDeg = it.RotationDeg.Add(rotDelta)
				changed = true
			}
		}
		if changed {
			e.ctrl.SetPreviewHardware(cpHW)
		}
	}
	e.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
}

func (e *viewportEngine) applyScalePreviewLocked(comps []uint32, hws []string, axis int, accum float64) {
	if e.ctrl == nil || (len(comps) == 0 && len(hws) == 0) {
		return
	}
	factor := math.Max(0.25, math.Min(4.0, 1.0+accum))
	if len(comps) > 0 && e.ctrl.Store != nil {
		if snap := e.ctrl.Store.Snapshot(); snap != nil {
			if cp, err := snap.Clone(); err == nil && cp != nil {
				nFus := len(cp.Geometry.Fuselages)
				nWing := len(cp.Geometry.Wings)
				changed := false
				for _, cid := range comps {
					sel := int(cid)
					if sel >= 1 && sel <= nFus {
						f := &cp.Geometry.Fuselages[sel-1]
						for i := range f.Sections {
							switch axis {
							case 0:
								f.Sections[i].StationX *= factor
							case 1:
								f.Sections[i].Width = math.Max(0.08, f.Sections[i].Width*factor)
							case 2:
								f.Sections[i].Height = math.Max(0.08, f.Sections[i].Height*factor)
							}
						}
						changed = true
					} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
						w := &cp.Geometry.Wings[wIdx]
						for i := range w.Sections {
							switch axis {
							case 0:
								w.Sections[i].Chord = math.Max(0.08, w.Sections[i].Chord*factor)
							case 1:
								w.Sections[i].SpanY *= factor
							case 2:
								w.Sections[i].Airfoil.ThickMax = math.Max(0.03, math.Min(0.30, w.Sections[i].Airfoil.ThickMax*factor))
							}
						}
						changed = true
					} else if nIdx := sel - nFus - nWing - 1; nIdx >= 0 && nIdx < len(cp.Geometry.Nacelles) {
						n := &cp.Geometry.Nacelles[nIdx]
						switch axis {
						case 0:
							n.Length = math.Max(0.08, n.Length*factor)
						default:
							n.InletDia = math.Max(0.04, n.InletDia*factor)
							n.MaxDia = math.Max(0.04, n.MaxDia*factor)
							n.ExitDia = math.Max(0.04, n.ExitDia*factor)
						}
						changed = true
					}
				}
				if changed {
					e.ctrl.SetPreviewModel(cp)
				}
			}
		}
	}
	if len(hws) > 0 && e.ctrl.LiveHardware != nil {
		cpHW := e.ctrl.LiveHardware.Clone()
		changed := false
		for _, hwID := range hws {
			if it := cpHW.Find(hwID); it != nil {
				switch axis {
				case 0:
					it.LengthM = math.Max(0.02, it.LengthM*factor)
				case 1:
					it.WidthM = math.Max(0.02, it.WidthM*factor)
				case 2:
					it.HeightM = math.Max(0.02, it.HeightM*factor)
				}
				changed = true
			}
		}
		if changed {
			e.ctrl.SetPreviewHardware(cpHW)
		}
	}
	e.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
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
	if img == nil || physW < 8 || physH < 8 || e.IsCSEShapeExclusiveActive() {
		return
	}
	ox, oy, okO := e.projectWorldLocked(origin, physW, physH)
	if !okO {
		return
	}
	highlight := color.RGBA{R: 250, G: 204, B: 21, A: 255}
	shadow := color.RGBA{R: 12, G: 16, B: 22, A: 220}

	if mode == "rotate" {
		radius := axisLen * gizmoRotateRingScale
		for i, ax := range gizmoAxes {
			col := ax.col
			if activeAxis == i {
				col = highlight
			}
			var prevX, prevY float64
			hasPrev := false
			for s := 0; s <= gizmoRotateRingSegs; s++ {
				ang := float64(s) * (2.0 * math.Pi / gizmoRotateRingSegs)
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

	for i, ax := range gizmoAxes {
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

func (e *viewportEngine) drawMarqueeOverlayLocked(img *image.RGBA, x0, y0, x1, y1 float32) {
	if img == nil {
		return
	}
	b := img.Bounds()
	minX := max(b.Min.X, int(math.Floor(math.Min(float64(x0), float64(x1)))))
	maxX := min(b.Max.X-1, int(math.Ceil(math.Max(float64(x0), float64(x1)))))
	minY := max(b.Min.Y, int(math.Floor(math.Min(float64(y0), float64(y1)))))
	maxY := min(b.Max.Y-1, int(math.Ceil(math.Max(float64(y0), float64(y1)))))
	if maxX-minX < 2 || maxY-minY < 2 {
		return
	}
	fill := color.RGBA{R: 56, G: 189, B: 248, A: 42}
	border := color.RGBA{R: 56, G: 189, B: 248, A: 235}
	for y := minY + 1; y < maxY; y++ {
		for x := minX + 1; x < maxX; x++ {
			drawGizmoBlendPixel(img, x, y, fill, 1.0)
		}
	}
	for x := minX; x <= maxX; x++ {
		drawGizmoBlendPixel(img, x, minY, border, 1.0)
		drawGizmoBlendPixel(img, x, maxY, border, 1.0)
		if minY+1 <= maxY {
			drawGizmoBlendPixel(img, x, minY+1, border, 0.55)
			drawGizmoBlendPixel(img, x, maxY-1, border, 0.55)
		}
	}
	for y := minY; y <= maxY; y++ {
		drawGizmoBlendPixel(img, minX, y, border, 1.0)
		drawGizmoBlendPixel(img, maxX, y, border, 1.0)
		if minX+1 <= maxX {
			drawGizmoBlendPixel(img, minX+1, y, border, 0.55)
			drawGizmoBlendPixel(img, maxX-1, y, border, 0.55)
		}
	}
}

func (e *viewportEngine) hitTestGizmoLocked(px, py float32, physW, physH int) (int, math3d.Vec3, bool) {
	if e.IsCSEShapeExclusiveActive() || !e.ctrl.GizmoOverlayVisible() {
		return -1, math3d.Vec3{}, false
	}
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

	if e.ctrl.ActiveTool == "rotate" {
		radius := axisLen * gizmoRotateRingScale
		bestAxis := -1
		bestDist := 18.0
		for axis, ax := range gizmoAxes {
			var prevX, prevY float64
			hasPrev := false
			for s := 0; s <= gizmoRotateRingSegs; s++ {
				ang := float64(s) * (2.0 * math.Pi / gizmoRotateRingSegs)
				pt := origin.Add(ax.u.Scale(math.Cos(ang) * radius)).Add(ax.v.Scale(math.Sin(ang) * radius))
				sx, sy, ok := e.projectWorldLocked(pt, physW, physH)
				if ok && hasPrev {
					if d := pointToSegDist2D(float64(px), float64(py), prevX, prevY, sx, sy); d < bestDist {
						bestDist = d
						bestAxis = axis
					}
				}
				prevX, prevY, hasPrev = sx, sy, ok
			}
		}
		if bestAxis >= 0 {
			return bestAxis, origin, true
		}
		return -1, math3d.Vec3{}, false
	}

	// Move / Scale: 2D screen-space segment distance to projected X/Y/Z gizmo arrows.
	ox, oy, okO := e.projectWorldLocked(origin, physW, physH)
	if !okO {
		return -1, math3d.Vec3{}, false
	}
	bestAxis := -1
	bestDist := 18.0
	for axis, ax := range gizmoAxes {
		ex, ey, okE := e.projectWorldLocked(origin.Add(ax.dir.Scale(axisLen)), physW, physH)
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

func (e *viewportEngine) applyMarqueeSelectionLocked(x0, y0, x1, y1 float32) {
	minX := int(math.Min(float64(x0), float64(x1)))
	maxX := int(math.Max(float64(x0), float64(x1)))
	minY := int(math.Min(float64(y0), float64(y1)))
	maxY := int(math.Max(float64(y0), float64(y1)))
	if maxX-minX < 4 || maxY-minY < 4 {
		return
	}
	seenComp := make(map[uint32]struct{})
	seenHW := make(map[string]struct{})
	var comps []uint32
	var hws []string
	recordComp := func(cid uint32) {
		if cid == 0 {
			return
		}
		if _, isGizmo := pick.IsGizmoComp(cid); isGizmo {
			return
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

	if e.vk != nil {
		// Single-pass hardware PickRect (replaces 169-stall PickAt loop).
		if buf, _, _ := e.vk.PickRect(minX, minY, maxX, maxY); len(buf) > 0 {
			for _, raw := range buf {
				if raw == 0 {
					continue
				}
				cid, _ := pick.DecodePickID(raw)
				recordComp(cid)
			}
		}
	} else if e.fb != nil {
		// CPU swrast fallback: direct in-memory pick buffer read.
		step := 2
		for py := minY; py <= maxY; py += step {
			for px := minX; px <= maxX; px += step {
				if cid, _ := e.fb.PickAt(px, py); cid > 0 {
					recordComp(cid)
				}
			}
		}
	}
	if len(comps) > 0 || len(hws) > 0 {
		e.ctrl.SetMultiSelection(comps, hws, true, true)
		e.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera | uiapp.DirtySceneGeom)
	}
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
