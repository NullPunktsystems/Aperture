package panels

import (
	"fmt"
	"gioui.org/f32"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
	"math"
	"sort"
	"strings"
)

// SelectInBox selects the best matching airframe component or hardware item
// inside the dragged 2D screen-space marquee rectangle.
func (p *ViewportPanel) SelectInBox(start, end f32.Point, physW, physH int) bool {
	if p.ctrl == nil || physW < 2 || physH < 2 {
		return false
	}
	x0 := max(0, int(math.Floor(float64(min(start.X, end.X)))))
	y0 := max(0, int(math.Floor(float64(min(start.Y, end.Y)))))
	x1 := min(physW-1, int(math.Ceil(float64(max(start.X, end.X)))))
	y1 := min(physH-1, int(math.Ceil(float64(max(start.Y, end.Y)))))
	if x1 <= x0 || y1 <= y0 {
		return false
	}

	// 1. Sample the hardware (single-pass PickRect) or software pick buffer across the marquee box.
	counts := make(map[uint32]int, 8)
	p.renderMu.Lock()
	if p.vk != nil {
		ids, rw, rh := p.vk.PickRect(x0, y0, x1, y1)
		if len(ids) == rw*rh && rw > 0 && rh > 0 {
			stepX := max(1, rw/64)
			stepY := max(1, rh/64)
			for dy := 0; dy < rh; dy += stepY {
				rowOff := dy * rw
				for dx := 0; dx < rw; dx += stepX {
					raw := ids[rowOff+dx]
					if raw == 0 {
						continue
					}
					cid, _ := pick.DecodePickID(raw)
					if cid == 0 {
						continue
					}
					if _, isGizmo := pick.IsGizmoComp(cid); isGizmo {
						continue
					}
					counts[cid]++
				}
			}
		}
	} else if p.fb != nil {
		stepX := max(1, (x1-x0)/64)
		stepY := max(1, (y1-y0)/64)
		for y := y0; y <= y1; y += stepY {
			for x := x0; x <= x1; x += stepX {
				cid, _ := p.fb.PickAt(x, y)
				if cid == 0 {
					continue
				}
				if _, isGizmo := pick.IsGizmoComp(cid); isGizmo {
					continue
				}
				counts[cid]++
			}
		}
	}
	p.renderMu.Unlock()
	if len(counts) > 0 {
		type hitEntry struct {
			cid  uint32
			hits int
		}
		ranked := make([]hitEntry, 0, len(counts))
		for cid, hits := range counts {
			ranked = append(ranked, hitEntry{cid: cid, hits: hits})
		}
		sort.Slice(ranked, func(i, j int) bool {
			if ranked[i].hits != ranked[j].hits {
				return ranked[i].hits > ranked[j].hits
			}
			return ranked[i].cid < ranked[j].cid
		})
		var airframeIDs []uint32
		var hwIDs []string
		seenHW := make(map[string]bool)
		for _, e := range ranked {
			if hwID := p.ctrl.ResolveHardwareIDByCompID(e.cid); hwID != "" {
				if !seenHW[hwID] {
					seenHW[hwID] = true
					hwIDs = append(hwIDs, hwID)
				}
			} else {
				airframeIDs = append(airframeIDs, e.cid)
			}
		}
		if len(airframeIDs) > 0 || len(hwIDs) > 0 {
			p.ctrl.SetMultiSelection(airframeIDs, hwIDs, false, true)
			return true
		}
	}

	// 2. Fallback: project component and hardware centers into screen space.
	aspect := float64(physW) / float64(physH)
	vp := p.ctrl.Camera.ViewProj(aspect)
	halfW, halfH := float64(physW)*0.5, float64(physH)*0.5
	inBox := func(pt math3d.Vec3) bool {
		cx, cy, _, cw := vp.TransformPoint(float32(pt.X), float32(pt.Y), float32(pt.Z))
		if cw <= 1e-4 {
			return false
		}
		sx := (float64(cx)/float64(cw) + 1.0) * halfW
		sy := (1.0 - float64(cy)/float64(cw)) * halfH
		return sx >= float64(x0) && sx <= float64(x1) && sy >= float64(y0) && sy <= float64(y1)
	}

	cur, hw := p.ctrl.ModelAndHardwareSnapshot()
	if cur == nil {
		return false
	}
	var airframeIDs []uint32
	var hwIDs []string
	for i, f := range cur.Geometry.Fuselages {
		pt := f.OriginCAD
		if len(f.Sections) > 0 {
			mid := f.Sections[len(f.Sections)/2]
			pt = f.OriginCAD.Add(math3d.Vec3{X: mid.StationX, Y: 0, Z: mid.CenterZ})
		}
		if inBox(pt) {
			airframeIDs = append(airframeIDs, uint32(i+1))
		}
	}
	nFus := len(cur.Geometry.Fuselages)
	for i, w := range cur.Geometry.Wings {
		pt := w.OriginCAD
		if inBox(pt) || (w.Symmetric && inBox(math3d.Vec3{X: pt.X, Y: -pt.Y, Z: pt.Z})) {
			airframeIDs = append(airframeIDs, uint32(nFus+i+1))
		}
	}
	if hw != nil {
		for _, it := range hw.Items {
			if inBox(it.PositionCAD) {
				hwIDs = append(hwIDs, it.ID)
			}
		}
	}
	if len(airframeIDs) > 0 || len(hwIDs) > 0 {
		p.ctrl.SetMultiSelection(airframeIDs, hwIDs, false, true)
		return true
	}
	return false
}

// QuantizeGizmoDelta quantizes a raw drag delta when snap is enabled:
// Move and Scale quantize to 0.05 m; Rotate converts meters-of-drag (25 deg/m)
// and quantizes to angleSnapDeg (defaulting to 5 degrees when omitted/non-positive).
func QuantizeGizmoDelta(raw float64, mode string, snap bool, angleSnapDeg ...float64) float64 {
	if mode == "rotate" {
		deg := raw * 25.0
		if snap {
			step := 5.0
			if len(angleSnapDeg) > 0 && angleSnapDeg[0] > 0 {
				step = angleSnapDeg[0]
			}
			deg = math.Round(deg/step) * step
		}
		return deg
	}
	if snap {
		return math.Round(raw/0.05) * 0.05
	}
	return raw
}

func (p *ViewportPanel) effectiveGizmoSnap(mode string) bool {
	if p == nil || p.ctrl == nil || !p.ctrl.SnapMode {
		return false
	}
	if p.isGizmoFineActive() {
		return false
	}
	return true
}

func (p *ViewportPanel) activeGizmoMode() string {
	if p.ctrl == nil {
		return "move"
	}
	switch {
	case p.ctrl.ActiveTool == "scale" || p.ctrl.GizmoMode == scene.GizmoScale:
		return "scale"
	case p.ctrl.ActiveTool == "rotate":
		return "rotate"
	default:
		return "move"
	}
}

func (p *ViewportPanel) GizmoHoverAxis() int {
	if p == nil {
		return gizmoHitNone
	}
	return p.gizmoHoverAxis
}

func (p *ViewportPanel) SetGizmoHoverAxis(axis int) {
	if p == nil {
		return
	}
	p.gizmoHoverAxis = axis
}

func gizmoPlaneAxes(hitID int) (int, int) {
	switch hitID {
	case gizmoHitPlaneXY:
		return 0, 1
	case gizmoHitPlaneXZ:
		return 0, 2
	case gizmoHitPlaneYZ:
		return 1, 2
	default:
		return 0, 1
	}
}

func gizmoPlaneName(hitID int) string {
	switch hitID {
	case gizmoHitPlaneXY:
		return "XY"
	case gizmoHitPlaneXZ:
		return "XZ"
	case gizmoHitPlaneYZ:
		return "YZ"
	default:
		return "XY"
	}
}

func intersectScreenRayWithPlane(cam camera.State, pos f32.Point, w, h int, planeOrigin, planeNormal math3d.Vec3) (math3d.Vec3, bool) {
	if w <= 0 || h <= 0 {
		return math3d.Vec3{}, false
	}
	ndcX := (float64(pos.X)/float64(w))*2.0 - 1.0
	ndcY := 1.0 - (float64(pos.Y)/float64(h))*2.0
	aspect := float64(w) / float64(h)
	rayOrigin, rayDir := cam.RayFromNDC(ndcX, ndcY, aspect)

	denom := rayDir.Dot(planeNormal)
	if math.Abs(denom) < 1e-4 {
		return math3d.Vec3{}, false
	}
	t := planeOrigin.Sub(rayOrigin).Dot(planeNormal) / denom
	if cam.Proj != camera.Orthographic && t <= 0 {
		return math3d.Vec3{}, false
	}
	return rayOrigin.Add(rayDir.Scale(t)), true
}

func computeGizmoRingRotateDeg(cam camera.State, origin, axisDir math3d.Vec3, prevPos, curPos f32.Point, physW, physH int, fine bool) float64 {
	oPt, ok := projectWorldToScreen(cam, origin, physW, physH)
	var dDeg float64
	if ok {
		rPrev := math.Hypot(float64(prevPos.X-oPt.X), float64(prevPos.Y-oPt.Y))
		rCur := math.Hypot(float64(curPos.X-oPt.X), float64(curPos.Y-oPt.Y))
		if rPrev >= 8.0 && rCur >= 8.0 {
			a0 := math.Atan2(float64(prevPos.Y-oPt.Y), float64(prevPos.X-oPt.X))
			a1 := math.Atan2(float64(curPos.Y-oPt.Y), float64(curPos.X-oPt.X))
			da := a1 - a0
			for da > math.Pi {
				da -= 2 * math.Pi
			}
			for da < -math.Pi {
				da += 2 * math.Pi
			}
			// Screen Y points downward, so clockwise screen motion is positive da;
			// align sign with camera-facing direction of the rotation axis in both
			// Perspective and Orthographic projections.
			var viewVec math3d.Vec3
			if cam.Proj == camera.Orthographic {
				_, _, fwd := cam.Basis()
				viewVec = fwd.Scale(-1)
			} else {
				viewVec = cam.Eye().Sub(origin)
			}
			if axisDir.Dot(viewVec) >= 0 {
				da = -da
			}
			dDeg = da * 180.0 / math.Pi
		} else {
			dDeg = float64(curPos.X-prevPos.X) * 0.45
		}
	} else {
		dDeg = float64(curPos.X-prevPos.X) * 0.45
	}
	return applyFineDelta(dDeg, fine)
}

func (p *ViewportPanel) beginGizmoDrag(axis int) {
	p.beginGizmoDragAt(axis, f32.Point{}, 0, 0)
}

func (p *ViewportPanel) beginGizmoDragAt(axis int, pos f32.Point, physW, physH int) {
	if p.ctrl == nil || (!isGizmoAxisHit(axis) && (axis < gizmoHitPlaneXY || axis > gizmoHitPlaneYZ)) {
		return
	}
	p.ctrl.CancelBackgroundRefresh()

	g := p.resolveActiveGizmoGeometry(p.ctrl.Camera, physW, physH)
	if g.valid {
		p.gizmoDragOrigin = g.origin
		p.gizmoDragBasis = g.basis
	} else {
		p.gizmoDragOrigin = p.ctrl.Camera.Target
		if sc := p.ctrl.Scene(); sc != nil && sc.Gizmo != nil {
			p.gizmoDragOrigin = sc.Gizmo.Origin
		} else if piv, ok := p.selectedGizmoOrigin(); ok {
			p.gizmoDragOrigin = piv
		}
		p.gizmoDragBasis = [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
	}

	p.gizmoAxis = axis
	p.gizmoAltSymmetric = false
	p.gizmoFreeRotate = false
	p.gizmoFineDrag = false
	p.gizmoShiftKeyHeld = false
	p.gizmoComp = p.ctrl.SelectedComp
	p.gizmoHWID = p.ctrl.SelectedHardwareID
	p.gizmoMode = p.activeGizmoMode()
	if axis >= gizmoHitPlaneXY && axis <= gizmoHitPlaneYZ {
		p.gizmoMode = "move"
	}
	p.gizmoAccumM = 0
	p.gizmoAccumVec = math3d.Vec3{}
	p.gizmoHasLastQVal = false
	p.gizmoLastQVal = 0
	p.gizmoHasLastQVec = false
	p.gizmoLastQVec = math3d.Vec3{}
	p.gizmoPreviewDelta = math3d.Vec3{}
	p.gizmoPlaneHasHit = false
	p.gizmoPlaneStart = math3d.Vec3{}
	p.gizmoHasOrigFus = false
	p.gizmoHasOrigWng = false
	p.gizmoHasOrigHW = false
	p.gizmoMultiComps = nil
	p.gizmoMultiHWIDs = nil
	p.gizmoOrigFuses = nil
	p.gizmoOrigWings = nil
	p.gizmoOrigHWs = nil

	if axis >= gizmoHitPlaneXY && axis <= gizmoHitPlaneYZ && physW >= 2 && physH >= 2 {
		normal := gizmoPlaneNormal(axis, p.gizmoDragBasis)
		if hitPt, ok := intersectScreenRayWithPlane(p.ctrl.Camera, pos, physW, physH, p.gizmoDragOrigin, normal); ok {
			p.gizmoPlaneStart = hitPt
			p.gizmoPlaneHasHit = true
		}
	}

	multiComps, multiHWs := p.ctrl.SelectedSnapshots()
	if len(multiComps)+len(multiHWs) == 1 {
		if len(multiComps) == 1 && p.gizmoComp == 0 {
			p.gizmoComp = multiComps[0]
		} else if len(multiHWs) == 1 && p.gizmoHWID == "" {
			p.gizmoHWID = multiHWs[0]
		}
	}
	if len(multiComps)+len(multiHWs) > 1 {
		p.gizmoMultiComps = multiComps
		p.gizmoMultiHWIDs = multiHWs
		if cur := p.ctrl.Store.Snapshot(); cur != nil {
			nFus := len(cur.Geometry.Fuselages)
			for _, cid := range multiComps {
				sel := int(cid)
				if sel >= 1 && sel <= nFus {
					if p.gizmoOrigFuses == nil {
						p.gizmoOrigFuses = make(map[int]model.FuselageSpec)
					}
					p.gizmoOrigFuses[sel-1] = cloneFuselageSpec(cur.Geometry.Fuselages[sel-1])
				} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
					if p.gizmoOrigWings == nil {
						p.gizmoOrigWings = make(map[int]model.WingSpec)
					}
					p.gizmoOrigWings[wIdx] = cloneWingSpec(cur.Geometry.Wings[wIdx])
				}
			}
		}
		if len(multiHWs) > 0 && p.ctrl.LiveHardware != nil {
			p.gizmoOrigHWs = make(map[string]hardware.HardwareItem, len(multiHWs))
			for _, id := range multiHWs {
				if it := p.ctrl.LiveHardware.Find(id); it != nil {
					p.gizmoOrigHWs[id] = *it
				}
			}
		}
	} else if p.gizmoHWID != "" && p.ctrl.LiveHardware != nil {
		if it := p.ctrl.LiveHardware.Find(p.gizmoHWID); it != nil {
			p.gizmoOrigHW = *it
			p.gizmoHasOrigHW = true
		}
	} else if cur := p.ctrl.Store.Snapshot(); cur != nil && p.gizmoComp > 0 {
		sel := int(p.gizmoComp)
		nFus := len(cur.Geometry.Fuselages)
		if sel <= nFus {
			p.gizmoOrigFus = cloneFuselageSpec(cur.Geometry.Fuselages[sel-1])
			p.gizmoHasOrigFus = true
		} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
			p.gizmoOrigWing = cloneWingSpec(cur.Geometry.Wings[wIdx])
			p.gizmoHasOrigWng = true
		}
	}
	p.ctrl.SetActiveGizmoAxis(axis)
	p.ctrl.RebuildScene()
}

func fuselageBoundsX(f model.FuselageSpec) (float64, float64) {
	minX, maxX := f.Sections[0].StationX, f.Sections[0].StationX
	for _, s := range f.Sections[1:] {
		if s.StationX < minX {
			minX = s.StationX
		}
		if s.StationX > maxX {
			maxX = s.StationX
		}
	}
	return minX, maxX
}

func fuselageBoundsY(f model.FuselageSpec) (float64, float64) {
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, s := range f.Sections {
		baseY := f.OriginCAD.Y + s.OffsetY
		if len(s.ContourYZ) >= 3 {
			for _, pt := range s.ContourYZ {
				wy := baseY + pt[0]
				if wy < minY {
					minY = wy
				}
				if wy > maxY {
					maxY = wy
				}
			}
		} else {
			lo := baseY - s.Width*0.5
			hi := baseY + s.Width*0.5
			if lo < minY {
				minY = lo
			}
			if hi > maxY {
				maxY = hi
			}
		}
	}
	if math.IsInf(minY, 1) {
		return f.OriginCAD.Y - 0.04, f.OriginCAD.Y + 0.04
	}
	return minY, maxY
}

func fuselageBoundsZ(f model.FuselageSpec) (float64, float64) {
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	for _, s := range f.Sections {
		baseZ := f.OriginCAD.Z + s.CenterZ
		if len(s.ContourYZ) >= 3 {
			for _, pt := range s.ContourYZ {
				wz := baseZ + pt[1]
				if wz < minZ {
					minZ = wz
				}
				if wz > maxZ {
					maxZ = wz
				}
			}
		} else {
			lo := baseZ - s.Height*0.5
			hi := baseZ + s.Height*0.5
			if lo < minZ {
				minZ = lo
			}
			if hi > maxZ {
				maxZ = hi
			}
		}
	}
	if math.IsInf(minZ, 1) {
		return f.OriginCAD.Z - 0.04, f.OriginCAD.Z + 0.04
	}
	return minZ, maxZ
}

func applyFuselageGizmoTransform(orig model.FuselageSpec, fIdx int, mode string, axis int, qVal float64) (model.FuselageSpec, bool) {
	return applyFuselageGizmoTransformOpts(orig, fIdx, mode, axis, qVal, false)
}

func applyFuselageGizmoTransformOpts(orig model.FuselageSpec, fIdx int, mode string, axis int, qVal float64, symmetricScale bool) (model.FuselageSpec, bool) {
	if math.IsNaN(qVal) || math.IsInf(qVal, 0) || math.Abs(qVal) < 1e-9 || !isGizmoAxisHit(axis) || len(orig.Sections) == 0 {
		return orig, false
	}
	out := cloneFuselageSpec(orig)
	switch mode {
	case "scale":
		switch axis {
		case gizmoHitAxisX, gizmoHitAxisNegX:
			minX, maxX := fuselageBoundsX(orig)
			origLen := math.Max(maxX-minX, 0.08)
			factor := math.Max(app.MinScaleFactor, (origLen+qVal)/origLen)
			if origLen*factor < 0.08 {
				factor = math.Max(app.MinScaleFactor, 0.08/origLen)
			}
			anchorEnd := -1
			if symmetricScale {
				anchorEnd = 0
				cx := 0.5 * (minX + maxX)
				for i := range out.Sections {
					out.Sections[i].StationX = cx + (orig.Sections[i].StationX-cx)*factor
				}
			} else if axis == gizmoHitAxisX {
				// Anchor nose (minX); stretch only aft (+X).
				anchorEnd = -1
				for i := range out.Sections {
					out.Sections[i].StationX = minX + (orig.Sections[i].StationX-minX)*factor
				}
			} else {
				// Anchor aft (maxX); stretch only nose (-X).
				anchorEnd = +1
				for i := range out.Sections {
					out.Sections[i].StationX = maxX - (maxX-orig.Sections[i].StationX)*factor
				}
			}
			app.EnsureMonotonicFuselageStations(&out, anchorEnd)
		case gizmoHitAxisY, gizmoHitAxisNegY:
			minY, maxY := fuselageBoundsY(orig)
			origW := math.Max(maxY-minY, 0.08)
			factor := math.Max(app.MinScaleFactor, (origW+qVal)/origW)
			if origW*factor < 0.08 {
				factor = math.Max(app.MinScaleFactor, 0.08/origW)
			}
			// Centerline fuselages (OriginCAD.Y == 0) default to symmetric Y-scaling
			// so stretching width never knocks the fuselage off the aircraft centerline.
			symY := symmetricScale
			if math.Abs(orig.OriginCAD.Y) < 1e-4 {
				symY = !symmetricScale
			}
			if !symY {
				if axis == gizmoHitAxisY {
					// Anchor left wall (minY); stretch only right (+Y).
					out.OriginCAD.Y = minY + (orig.OriginCAD.Y-minY)*factor
				} else {
					// Anchor right wall (maxY); stretch only left (-Y).
					out.OriginCAD.Y = maxY - (maxY-orig.OriginCAD.Y)*factor
				}
			}
			for i := range out.Sections {
				newW := math.Max(0.08, orig.Sections[i].Width*factor)
				secFactor := factor
				if orig.Sections[i].Width > 1e-4 {
					secFactor = math.Max(app.MinScaleFactor, newW/orig.Sections[i].Width)
				}
				out.Sections[i].Width = newW
				for k := range out.Sections[i].ContourYZ {
					out.Sections[i].ContourYZ[k][0] = orig.Sections[i].ContourYZ[k][0] * secFactor
				}
			}
		case gizmoHitAxisZ, gizmoHitAxisNegZ:
			minZ, maxZ := fuselageBoundsZ(orig)
			origH := math.Max(maxZ-minZ, 0.08)
			factor := math.Max(app.MinScaleFactor, (origH+qVal)/origH)
			if origH*factor < 0.08 {
				factor = math.Max(app.MinScaleFactor, 0.08/origH)
			}
			for i := range out.Sections {
				if !symmetricScale {
					cz := orig.OriginCAD.Z + orig.Sections[i].CenterZ
					if axis == gizmoHitAxisZ {
						// Anchor bottom (minZ); stretch only top (+Z).
						out.Sections[i].CenterZ = (minZ + (cz-minZ)*factor) - orig.OriginCAD.Z
					} else {
						// Anchor top (maxZ); stretch only bottom (-Z).
						out.Sections[i].CenterZ = (maxZ - (maxZ-cz)*factor) - orig.OriginCAD.Z
					}
				}
				newH := math.Max(0.08, orig.Sections[i].Height*factor)
				secFactor := factor
				if orig.Sections[i].Height > 1e-4 {
					secFactor = math.Max(app.MinScaleFactor, newH/orig.Sections[i].Height)
				}
				out.Sections[i].Height = newH
				for k := range out.Sections[i].ContourYZ {
					out.Sections[i].ContourYZ[k][1] = orig.Sections[i].ContourYZ[k][1] * secFactor
				}
			}
		}
		compensateRotatedFuselagePivot(orig, &out)
		return out, true
	case "rotate":
		worldDirs := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
		if axis >= 0 && axis <= 2 {
			out.RotationDeg = composeRotationEulerDeg(orig.RotationDeg, worldDirs[axis], qVal)
		}
		return out, true
	default: // "move"
		switch axis {
		case 0:
			for i := range out.Sections {
				out.Sections[i].StationX += qVal
			}
		case 1:
			out.OriginCAD.Y += qVal
		case 2:
			for i := range out.Sections {
				out.Sections[i].CenterZ += qVal
			}
		}
		return out, true
	}
}

func scaleAirfoilThickMax(af model.AirfoilSpec, delta float64) model.AirfoilSpec {
	tc := af.ThickMax
	if tc <= 0 {
		tc = parseAirfoilThicknessRatio(af.Code)
	}
	newTC := clampF64(tc+delta*0.10, 0.05, 0.35)
	af.ThickMax = newTC
	if af.Type == "naca4" && len(af.Code) == 4 {
		af.Code = fmt.Sprintf("%s%02d", af.Code[:2], int(math.Round(newTC*100.0)))
	}
	return af
}

func parseAirfoilThicknessRatio(code string) float64 {
	s := strings.TrimSpace(code)
	if len(s) >= 2 {
		d1 := s[len(s)-2]
		d2 := s[len(s)-1]
		if d1 >= '0' && d1 <= '9' && d2 >= '0' && d2 <= '9' {
			v := float64((d1-'0')*10+(d2-'0')) / 100.0
			if v >= 0.03 && v <= 0.35 {
				return v
			}
		}
	}
	return 0.12
}

func applyWingGizmoTransform(orig model.WingSpec, mode string, axis int, qVal float64) (model.WingSpec, bool) {
	if math.IsNaN(qVal) || math.IsInf(qVal, 0) || math.Abs(qVal) < 1e-9 || !isGizmoAxisHit(axis) || len(orig.Sections) == 0 {
		return orig, false
	}
	out := cloneWingSpec(orig)
	switch mode {
	case "scale":
		switch axis {
		case gizmoHitAxisX, gizmoHitAxisNegX:
			origRoot := math.Max(orig.Sections[0].Chord, 0.2)
			factor := math.Max(app.MinScaleFactor, (origRoot+qVal)/origRoot)
			newRoot := math.Max(0.05, origRoot*factor)
			factor = newRoot / origRoot
			if axis == gizmoHitAxisNegX {
				shift := math3d.Vec3{X: -(newRoot - origRoot)}
				if orig.RotationDeg.X != 0 || orig.RotationDeg.Y != 0 || orig.RotationDeg.Z != 0 {
					shift = rotateVec3EulerDeg(shift, orig.RotationDeg)
				}
				out.OriginCAD = orig.OriginCAD.Add(shift)
			}
			for i := range out.Sections {
				out.Sections[i].Chord = math.Max(0.05, orig.Sections[i].Chord*factor)
			}
		case gizmoHitAxisY, gizmoHitAxisNegY:
			last := len(orig.Sections) - 1
			origSpan := math.Max(orig.Sections[last].SpanY, 0.2)
			factor := math.Max(app.MinScaleFactor, (origSpan+qVal)/origSpan)
			if origSpan*factor < 0.05 {
				factor = math.Max(app.MinScaleFactor, 0.05/origSpan)
			}
			for i := range out.Sections {
				if i == 0 && orig.Sections[i].SpanY == 0 {
					continue
				}
				out.Sections[i].SpanY = math.Max(0.05, orig.Sections[i].SpanY*factor)
				if i > 0 && out.Sections[i].SpanY <= out.Sections[i-1].SpanY+0.02 {
					out.Sections[i].SpanY = out.Sections[i-1].SpanY + 0.02
				}
			}
		case gizmoHitAxisZ, gizmoHitAxisNegZ:
			for i := range out.Sections {
				out.Sections[i].Airfoil = scaleAirfoilThickMax(orig.Sections[i].Airfoil, qVal)
			}
		}
		return out, true
	case "rotate":
		worldDirs := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
		if axis >= 0 && axis <= 2 {
			out.RotationDeg = composeRotationEulerDeg(orig.RotationDeg, worldDirs[axis], qVal)
		}
		return out, true
	default: // "move"
		switch axis {
		case 0:
			out.OriginCAD.X += qVal
		case 1:
			out.OriginCAD.Y += qVal
			if out.Symmetric && out.OriginCAD.Y < 0 {
				out.OriginCAD.Y = 0
			}
		case 2:
			out.OriginCAD.Z += qVal
		}
		return out, true
	}
}

func applyHardwareGizmoTransform(orig hardware.HardwareItem, mode string, axis int, qVal float64) (hardware.HardwareItem, bool) {
	if math.IsNaN(qVal) || math.IsInf(qVal, 0) || math.Abs(qVal) < 1e-9 || !isGizmoAxisHit(axis) {
		return orig, false
	}
	out := orig
	switch mode {
	case "scale":
		var localShift math3d.Vec3
		minL := math.Max(0.05, orig.LengthM*app.MinScaleFactor)
		minW := math.Max(0.05, orig.WidthM*app.MinScaleFactor)
		minH := math.Max(0.05, orig.HeightM*app.MinScaleFactor)
		switch axis {
		case gizmoHitAxisX:
			newL := math.Max(minL, orig.LengthM+qVal)
			out.LengthM = newL
			localShift.X = 0.5 * (newL - orig.LengthM)
		case gizmoHitAxisNegX:
			newL := math.Max(minL, orig.LengthM+qVal)
			out.LengthM = newL
			localShift.X = -0.5 * (newL - orig.LengthM)
		case gizmoHitAxisY:
			newW := math.Max(minW, orig.WidthM+qVal)
			out.WidthM = newW
			localShift.Y = 0.5 * (newW - orig.WidthM)
		case gizmoHitAxisNegY:
			newW := math.Max(minW, orig.WidthM+qVal)
			out.WidthM = newW
			localShift.Y = -0.5 * (newW - orig.WidthM)
		case gizmoHitAxisZ:
			newH := math.Max(minH, orig.HeightM+qVal)
			out.HeightM = newH
			localShift.Z = 0.5 * (newH - orig.HeightM)
		case gizmoHitAxisNegZ:
			newH := math.Max(minH, orig.HeightM+qVal)
			out.HeightM = newH
			localShift.Z = -0.5 * (newH - orig.HeightM)
		}
		if orig.RotationDeg.X != 0 || orig.RotationDeg.Y != 0 || orig.RotationDeg.Z != 0 {
			localShift = rotateVec3EulerDeg(localShift, orig.RotationDeg)
		}
		out.PositionCAD = orig.PositionCAD.Add(localShift)
		return out, true
	case "rotate":
		worldDirs := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
		if axis >= 0 && axis <= 2 {
			out.RotationDeg = composeRotationEulerDeg(orig.RotationDeg, worldDirs[axis], qVal)
		}
		return out, true
	default: // "move"
		switch axis {
		case 0:
			out.PositionCAD.X += qVal
		case 1:
			out.PositionCAD.Y += qVal
			if out.Symmetric && out.PositionCAD.Y < 0 {
				out.PositionCAD.Y = 0
			}
		case 2:
			out.PositionCAD.Z += qVal
		}
		return out, true
	}
}

func applyFuselageGizmoTranslateVec(orig model.FuselageSpec, delta math3d.Vec3) (model.FuselageSpec, bool) {
	if math.Abs(delta.X) < 1e-9 && math.Abs(delta.Y) < 1e-9 && math.Abs(delta.Z) < 1e-9 || len(orig.Sections) == 0 {
		return orig, false
	}
	out := cloneFuselageSpec(orig)
	for i := range out.Sections {
		out.Sections[i].StationX += delta.X
		out.Sections[i].CenterZ += delta.Z
	}
	out.OriginCAD.Y += delta.Y
	return out, true
}

func applyWingGizmoTranslateVec(orig model.WingSpec, delta math3d.Vec3) (model.WingSpec, bool) {
	if math.Abs(delta.X) < 1e-9 && math.Abs(delta.Y) < 1e-9 && math.Abs(delta.Z) < 1e-9 || len(orig.Sections) == 0 {
		return orig, false
	}
	out := cloneWingSpec(orig)
	out.OriginCAD.X += delta.X
	out.OriginCAD.Y += delta.Y
	if out.Symmetric && out.OriginCAD.Y < 0 {
		out.OriginCAD.Y = 0
	}
	out.OriginCAD.Z += delta.Z
	return out, true
}

func applyHardwareGizmoTranslateVec(orig hardware.HardwareItem, delta math3d.Vec3) (hardware.HardwareItem, bool) {
	if math.Abs(delta.X) < 1e-9 && math.Abs(delta.Y) < 1e-9 && math.Abs(delta.Z) < 1e-9 {
		return orig, false
	}
	out := orig
	out.PositionCAD.X += delta.X
	out.PositionCAD.Y += delta.Y
	if out.Symmetric && out.PositionCAD.Y < 0 {
		out.PositionCAD.Y = 0
	}
	out.PositionCAD.Z += delta.Z
	return out, true
}

func (p *ViewportPanel) restoreGizmoPreviewToOrig() {
	p.ctrl.ClearPreview()
}
