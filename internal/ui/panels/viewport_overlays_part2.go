package panels

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

func (p *ViewportPanel) selectedGizmoOrigin() (math3d.Vec3, bool) {
	if p == nil || p.ctrl == nil {
		return math3d.Vec3{}, false
	}
	sc := p.ctrl.Scene()
	var meshBuf *scene.MeshBuffer
	if sc != nil {
		meshBuf = sc.Primary
	}
	cur := p.ctrl.ActiveModelSnapshot()
	hw := p.ctrl.ActiveHardwareSnapshot()
	if p.ctrl.HasMultiSelection() {
		if cen, ok := p.ctrl.SelectionCentroid(cur, hw, meshBuf); ok {
			return cen, true
		}
	}
	if p.ctrl.SelectedHardwareID != "" && hw != nil {
		if it := hw.Find(p.ctrl.SelectedHardwareID); it != nil {
			return it.PositionCAD, true
		}
	}
	if p.ctrl.SelectedComp > 0 && cur != nil {
		sel := int(p.ctrl.SelectedComp)
		nFus := len(cur.Geometry.Fuselages)
		worldBasis := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
		if sel <= nFus {
			f := cur.Geometry.Fuselages[sel-1]
			if p.ctrl.ShowLoopEditor && len(f.Sections) > 0 {
				sIdx := clampInt(p.ctrl.ActiveStation, 0, len(f.Sections)-1)
				return app.FuselageStationCenterWorld(f, sIdx), true
			}
			filterSideY := 0.0
			if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
				filterSideY = f.OriginCAD.Y
			}
			if center, _, ok := app.ComponentOrientedBounds(meshBuf, p.ctrl.SelectedComp, worldBasis, filterSideY); ok {
				return center, true
			}
			return app.FuselageRotationPivot(f), true
		}
		if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
			if center, _, ok := app.ComponentOrientedBounds(meshBuf, p.ctrl.SelectedComp, worldBasis, 0); ok {
				return center, true
			}
			return cur.Geometry.Wings[wIdx].OriginCAD, true
		}
	}
	if info := p.ctrl.ResolvePartInspectInfo(); info.Valid && !info.IsHover {
		return info.Pivot, true
	}
	return math3d.Vec3{}, false
}

type viewportGizmoCacheKey struct {
	sceneVer      uint64
	geomVer       uint64
	selectedComp  uint32
	selectedHWID  string
	activeTool    string
	localFrame    bool
	showLoopEd    bool
	activeStation int
	gizmoAxis     int
	gizmoMode     string
	previewDelta  math3d.Vec3
	cam           camera.State
	physW         int
	physH         int
}

type viewportGizmoCache struct {
	valid bool
	key   viewportGizmoCacheKey
	geo   activeGizmoGeometry
}

// resolveActiveGizmoGeometry is the single shared geometry resolver used by BOTH
// drawTransformGizmoOverlay and 2D pointer hit-testing/hover (works in Select,
// Move, Scale, and Rotate tools even when sc.Gizmo == nil or !sc.Gizmo.Visible).
func (p *ViewportPanel) resolveActiveGizmoGeometry(cam camera.State, physW, physH int) activeGizmoGeometry {
	if p == nil || p.ctrl == nil || physW < 2 || physH < 2 {
		return activeGizmoGeometry{}
	}
	if !p.ctrl.GizmoOverlayVisible() {
		return activeGizmoGeometry{}
	}

	sceneVer := p.ctrl.SceneVersion()
	geomVer := p.ctrl.GeomVersion()
	key := viewportGizmoCacheKey{
		sceneVer:      sceneVer,
		geomVer:       geomVer,
		selectedComp:  p.ctrl.SelectedComp,
		selectedHWID:  p.ctrl.SelectedHardwareID,
		activeTool:    p.ctrl.ActiveTool,
		localFrame:    p.ctrl.Viewport.LocalFrame,
		showLoopEd:    p.ctrl.ShowLoopEditor,
		activeStation: p.ctrl.ActiveStation,
		gizmoAxis:     p.gizmoAxis,
		gizmoMode:     p.gizmoMode,
		previewDelta:  p.gizmoPreviewDelta,
		cam:           cam,
		physW:         physW,
		physH:         physH,
	}
	if p.ov.gizmoCache.valid && p.ov.gizmoCache.key == key {
		return p.ov.gizmoCache.geo
	}

	if p.ctrl.SelectionCount() == 0 {
		p.ov.gizmoCache = viewportGizmoCache{valid: true, key: key}
		return activeGizmoGeometry{}
	}

	if p.gizmoAxis < 0 {
		p.ov.gizmoDragBaseValid = false
	}

	sc := p.ctrl.Scene()
	var origin math3d.Vec3
	axisLen := clampF64(cam.Distance*0.13, 0.75, 2.6)
	fromLiveMesh := false
	if sc != nil && sc.Gizmo != nil && sc.Gizmo.Scale > 0 {
		axisLen = sc.Gizmo.Scale
	}
	fastMoveDrag := p.gizmoAxis >= 0 && p.gizmoMode == "move" && !p.ctrl.HasMultiSelection() && !p.ctrl.ShowLoopEditor
	if fastMoveDrag && p.ov.gizmoDragBaseValid &&
		p.ov.gizmoDragBaseComp == p.ctrl.SelectedComp &&
		p.ov.gizmoDragBaseHWID == p.ctrl.SelectedHardwareID {
		origin = p.ov.gizmoDragBaseOrigin.Add(p.gizmoPreviewDelta)
		fromLiveMesh = true
	} else if pivot, ok := p.selectedGizmoOrigin(); ok {
		origin = pivot
		fromLiveMesh = true
		if fastMoveDrag {
			p.ov.gizmoDragBaseOrigin = origin.Sub(p.gizmoPreviewDelta)
			p.ov.gizmoDragBaseComp = p.ctrl.SelectedComp
			p.ov.gizmoDragBaseHWID = p.ctrl.SelectedHardwareID
			p.ov.gizmoDragBaseValid = true
		}
	} else if sc != nil && sc.Gizmo != nil && sc.Gizmo.Visible {
		origin = sc.Gizmo.Origin
	} else if info := p.ctrl.ResolvePartInspectInfo(); info.Valid {
		origin = info.Pivot
	} else {
		p.ov.gizmoCache = viewportGizmoCache{valid: true, key: key}
		return activeGizmoGeometry{}
	}

	if !fromLiveMesh && (sc == nil || sc.Gizmo == nil || !sc.Gizmo.Visible) && p.gizmoAxis >= 0 && p.gizmoMode == "move" {
		origin = origin.Add(p.gizmoPreviewDelta)
	}

	mode := p.activeGizmoMode()
	basis := [3]math3d.Vec3{
		{X: 1},
		{Y: 1},
		{Z: 1},
	}
	// Scale handles on a single part ALWAYS align to the part's local axes so
	// Red +-X stretches length, Green +-Y width, and Blue +-Z height even when rotated.
	if (p.ctrl.Viewport.LocalFrame || mode == "scale") && !p.ctrl.HasMultiSelection() {
		rot := p.selectedRotationDeg()
		if rot.X != 0 || rot.Y != 0 || rot.Z != 0 {
			for i := 0; i < 3; i++ {
				basis[i] = rotateVec3EulerDeg(basis[i], rot)
			}
		}
	}

	var scaleBoxCenter math3d.Vec3
	var scaleHalf [3]float64
	var okScaleBounds bool
	if mode == "scale" {
		scaleBoxCenter, scaleHalf, okScaleBounds = p.selectedPartBoundsForScale(basis)
		if okScaleBounds {
			origin = scaleBoxCenter
		} else {
			scaleBoxCenter = origin
			scaleHalf = [3]float64{axisLen * 0.25, axisLen * 0.25, axisLen * 0.25}
		}
	}

	coreMode := viewport.GizmoMove
	switch mode {
	case "scale":
		coreMode = viewport.GizmoScale
	case "rotate":
		coreMode = viewport.GizmoRotate
	}
	spec := viewport.GizmoSpec{
		Origin:       origin,
		AxisLen:      axisLen,
		Basis:        basis,
		Mode:         coreMode,
		HasBounds:    okScaleBounds,
		BoundsCenter: scaleBoxCenter,
		BoundsHalf:   scaleHalf,
	}
	cg := viewport.ResolveGizmoGeometry(spec, cam, physW, physH)
	if !cg.Valid {
		p.ov.gizmoCache = viewportGizmoCache{valid: true, key: key}
		return activeGizmoGeometry{}
	}
	geo := activeGizmoGeometry{
		valid:         true,
		core:          cg,
		origin:        cg.Origin,
		originPt:      cg.OriginPt,
		axisLen:       cg.AxisLen,
		basis:         cg.Basis,
		tipPts:        cg.TipPts,
		tipOK:         cg.TipOK,
		badgePts:      cg.BadgePts,
		badgeOK:       cg.BadgeOK,
		scaleBasePts:  cg.ScaleBasePts,
		scaleBaseOK:   cg.ScaleBaseOK,
		scaleTipPts:   cg.ScaleTipPts,
		scaleTipOK:    cg.ScaleTipOK,
		scaleBadgePts: cg.ScaleBadgePts,
		scaleBadgeOK:  cg.ScaleBadgeOK,
		isScale:       mode == "scale",
		isRotate:      mode == "rotate",
		mode:          mode,
	}
	p.ov.gizmoCache = viewportGizmoCache{valid: true, key: key, geo: geo}
	return geo
}

func (p *ViewportPanel) selectedPartBoundsForScale(basis [3]math3d.Vec3) (math3d.Vec3, [3]float64, bool) {
	if p == nil || p.ctrl == nil {
		return math3d.Vec3{}, [3]float64{}, false
	}
	sc := p.ctrl.Scene()
	hw := p.ctrl.ActiveHardwareSnapshot()
	if p.ctrl.SelectedHardwareID != "" && hw != nil {
		if it := hw.Find(p.ctrl.SelectedHardwareID); it != nil {
			if sc != nil && len(sc.HardwareParts) > 0 {
				cid := p.ctrl.ResolveCompIDByHardwareID(it.ID)
				filterSideY := 0.0
				if it.Symmetric && math.Abs(it.PositionCAD.Y) > 1e-4 {
					filterSideY = it.PositionCAD.Y
				}
				if center, half, ok := app.HardwareOrientedBounds(sc.HardwareParts, cid, it.ID, basis, filterSideY); ok {
					return center, half, true
				}
			}
			return it.PositionCAD, [3]float64{
				math.Max(it.LengthM*0.5, 0.04),
				math.Max(it.WidthM*0.5, 0.04),
				math.Max(it.HeightM*0.5, 0.04),
			}, true
		}
	}
	cur := p.ctrl.ActiveModelSnapshot()
	if cur != nil && p.ctrl.SelectedComp > 0 {
		sel := int(p.ctrl.SelectedComp)
		nFus := len(cur.Geometry.Fuselages)
		if sel <= nFus {
			f := cur.Geometry.Fuselages[sel-1]
			filterSideY := 0.0
			if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
				filterSideY = f.OriginCAD.Y
			}
			if sc != nil && sc.Primary != nil {
				if center, half, ok := app.ComponentOrientedBounds(sc.Primary, p.ctrl.SelectedComp, basis, filterSideY); ok {
					return center, half, true
				}
			}
			if len(f.Sections) > 0 {
				minX, maxX := fuselageBoundsX(f)
				minY, maxY := fuselageBoundsY(f)
				minZ, maxZ := fuselageBoundsZ(f)
				center := math3d.Vec3{
					X: f.OriginCAD.X + 0.5*(minX+maxX),
					Y: 0.5 * (minY + maxY),
					Z: 0.5 * (minZ + maxZ),
				}
				if f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0 {
					pivot := app.FuselageRotationPivot(f)
					center = pivot.Add(rotateVec3EulerDeg(center.Sub(pivot), f.RotationDeg))
				}
				half := [3]float64{
					math.Max(0.5*(maxX-minX), 0.05),
					math.Max(0.5*(maxY-minY), 0.05),
					math.Max(0.5*(maxZ-minZ), 0.05),
				}
				return center, half, true
			}
		} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
			w := cur.Geometry.Wings[wIdx]
			if sc != nil && sc.Primary != nil {
				if center, half, ok := app.ComponentOrientedBounds(sc.Primary, p.ctrl.SelectedComp, basis, 0); ok {
					return center, half, true
				}
			}
			if len(w.Sections) > 0 {
				maxChord := 0.2
				maxSpan := 0.2
				for _, s := range w.Sections {
					if s.Chord > maxChord {
						maxChord = s.Chord
					}
					if s.SpanY > maxSpan {
						maxSpan = s.SpanY
					}
				}
				center := math3d.Vec3{
					X: w.OriginCAD.X + maxChord*0.5,
					Y: w.OriginCAD.Y,
					Z: w.OriginCAD.Z,
				}
				halfY := maxSpan
				if !w.Symmetric {
					center.Y = w.OriginCAD.Y + maxSpan*0.5
					halfY = maxSpan * 0.5
				}
				if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
					center = w.OriginCAD.Add(rotateVec3EulerDeg(center.Sub(w.OriginCAD), w.RotationDeg))
				}
				return center, [3]float64{maxChord * 0.5, math.Max(halfY, 0.05), math.Max(maxChord*0.08, 0.05)}, true
			}
		}
	}
	return math3d.Vec3{}, [3]float64{}, false
}

func (g activeGizmoGeometry) planeQuads(cam camera.State, physW, physH int) [3]gizmoPlaneQuad {
	var quads [3]gizmoPlaneQuad
	if !g.valid || g.isScale || g.isRotate {
		return quads
	}
	specs := [3]struct {
		hitID int
		a, b  int
	}{
		{gizmoHitPlaneXY, 0, 1},
		{gizmoHitPlaneXZ, 0, 2},
		{gizmoHitPlaneYZ, 1, 2},
	}
	p0 := g.axisLen * 0.14
	p1 := g.axisLen * 0.40
	for idx, sp := range specs {
		da := g.basis[sp.a]
		db := g.basis[sp.b]
		w0 := g.origin.Add(da.Scale(p0)).Add(db.Scale(p0))
		w1 := g.origin.Add(da.Scale(p1)).Add(db.Scale(p0))
		w2 := g.origin.Add(da.Scale(p1)).Add(db.Scale(p1))
		w3 := g.origin.Add(da.Scale(p0)).Add(db.Scale(p1))
		q0, ok0 := projectWorldToScreen(cam, w0, physW, physH)
		q1, ok1 := projectWorldToScreen(cam, w1, physW, physH)
		q2, ok2 := projectWorldToScreen(cam, w2, physW, physH)
		q3, ok3 := projectWorldToScreen(cam, w3, physW, physH)
		quads[idx] = gizmoPlaneQuad{
			hitID: sp.hitID,
			a:     sp.a,
			b:     sp.b,
			pts:   [4]f32.Point{q0, q1, q2, q3},
			ok:    ok0 && ok1 && ok2 && ok3,
		}
	}
	return quads
}

func gizmoPlaneNormal(hitID int, basis [3]math3d.Vec3) math3d.Vec3 {
	switch hitID {
	case gizmoHitPlaneXY:
		return basis[2]
	case gizmoHitPlaneXZ:
		return basis[1]
	case gizmoHitPlaneYZ:
		return basis[0]
	default:
		return math3d.Vec3{Z: 1}
	}
}

func pointToSegDist2D(px, py, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	segLen2 := vx*vx + vy*vy
	if segLen2 < 1e-4 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*vx + (py-ay)*vy) / segLen2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(ax+t*vx), py-(ay+t*vy))
}

func pointInConvexQuad2D(p f32.Point, q [4]f32.Point) bool {
	var pos, neg int
	for i := 0; i < 4; i++ {
		a := q[i]
		b := q[(i+1)%4]
		cross := (b.X-a.X)*(p.Y-a.Y) - (b.Y-a.Y)*(p.X-a.X)
		if cross > 1e-3 {
			pos++
		} else if cross < -1e-3 {
			neg++
		}
	}
	return (pos == 4 || neg == 4) || (pos > 0 && neg == 0) || (neg > 0 && pos == 0)
}

// hitTestActiveGizmo delegates screen-space gizmo hit-testing to Gongjang-core
// viewport.HitTestGizmo (supporting GizmoHitScaleUniform, edge-on shaft culling
// |dot| > 0.94, depth-sorted planar squares, and 3D rotation rings).
func (p *ViewportPanel) hitTestActiveGizmo(cam camera.State, pos f32.Point, physW, physH int) (int, bool) {
	g := p.resolveActiveGizmoGeometry(cam, physW, physH)
	if !g.valid {
		return gizmoHitNone, false
	}
	return viewport.HitTestGizmo(g.core, cam, pos, physW, physH)
}

func applyUniformScaleHardware(orig hardware.HardwareItem, factor float64) hardware.HardwareItem {
	out := orig
	out.LengthM = math.Max(0.05, orig.LengthM*factor)
	out.WidthM = math.Max(0.05, orig.WidthM*factor)
	out.HeightM = math.Max(0.05, orig.HeightM*factor)
	return out
}

func applyUniformScaleFuselage(orig model.FuselageSpec, factor float64) model.FuselageSpec {
	out := cloneFuselageSpec(orig)
	if len(out.Sections) == 0 {
		return out
	}
	minX, maxX := fuselageBoundsX(orig)
	midX := 0.5 * (minX + maxX)
	for i := range out.Sections {
		out.Sections[i].StationX = midX + (orig.Sections[i].StationX-midX)*factor
		out.Sections[i].Width = math.Max(0.02, orig.Sections[i].Width*factor)
		out.Sections[i].Height = math.Max(0.02, orig.Sections[i].Height*factor)
	}
	return out
}

func applyUniformScaleWing(orig model.WingSpec, factor float64) model.WingSpec {
	out := cloneWingSpec(orig)
	for i := range out.Sections {
		out.Sections[i].SpanY = orig.Sections[i].SpanY * factor
		out.Sections[i].Chord = math.Max(0.04, orig.Sections[i].Chord*factor)
		out.Sections[i].OffsetCAD = orig.Sections[i].OffsetCAD.Scale(factor)
	}
	return out
}

func (p *ViewportPanel) beginGizmoDragHit(hit int, pos f32.Point, physW, physH int) {
	if hit == gizmoHitScaleUniform {
		p.beginGizmoDragAt(gizmoHitAxisX, pos, physW, physH)
		if p.gizmoAxis == gizmoHitAxisX {
			p.gizmoAxis = gizmoHitScaleUniform
			p.gizmoMode = "scale"
			p.gizmoAltSymmetric = true
			if p.ctrl != nil {
				p.ctrl.SetActiveGizmoAxis(gizmoHitScaleUniform)
			}
		}
		return
	}
	p.beginGizmoDragAt(hit, pos, physW, physH)
}

func (p *ViewportPanel) uniformScaleFactor() float64 {
	fine := p.isGizmoFineActive()
	snap := p.effectiveGizmoSnap("scale")
	qVal := applySnapOrFine(p.gizmoAccumM, 0.05, snap, fine)
	return math.Max(app.MinScaleFactor, 1.0+qVal)
}

func (p *ViewportPanel) previewUniformScaleDrag() {
	if p == nil || p.ctrl == nil || p.gizmoAxis != gizmoHitScaleUniform {
		return
	}
	factor := p.uniformScaleFactor()
	if p.gizmoHasLastQVal && factor == p.gizmoLastQVal {
		return
	}
	p.gizmoHasLastQVal = true
	p.gizmoLastQVal = factor

	if p.gizmoHasOrigHW && p.gizmoHWID != "" && p.ctrl.LiveHardware != nil {
		hwClone := p.ctrl.LiveHardware.Clone()
		if it := hwClone.Find(p.gizmoHWID); it != nil {
			*it = applyUniformScaleHardware(p.gizmoOrigHW, factor)
			p.ctrl.SetPreviewHardware(hwClone)
		}
		return
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || p.gizmoComp == 0 {
		return
	}
	sel := int(p.gizmoComp)
	nFus := len(cur.Geometry.Fuselages)
	if p.gizmoHasOrigFus && sel <= nFus {
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[sel-1] = applyUniformScaleFuselage(p.gizmoOrigFus, factor)
			p.ctrl.SetPreviewModel(clone)
		}
		return
	}
	if p.gizmoHasOrigWng {
		if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
			if clone, err := cur.Clone(); err == nil {
				clone.Geometry.Wings[wIdx] = applyUniformScaleWing(p.gizmoOrigWing, factor)
				p.ctrl.SetPreviewModel(clone)
			}
		}
	}
}

func (p *ViewportPanel) finishUniformScaleDrag(commit bool) {
	if p == nil || p.ctrl == nil {
		return
	}
	factor := p.uniformScaleFactor()
	p.ctrl.SetPreviewModel(nil)
	p.ctrl.SetPreviewHardware(nil)
	p.ctrl.SetActiveGizmoAxis(gizmoHitNone)
	if commit && math.Abs(factor-1.0) > 1e-4 {
		if p.gizmoHasOrigHW && p.gizmoHWID != "" && p.ctrl.LiveHardware != nil {
			hwClone := p.ctrl.LiveHardware.Clone()
			if it := hwClone.Find(p.gizmoHWID); it != nil {
				*it = applyUniformScaleHardware(p.gizmoOrigHW, factor)
				p.ctrl.SetHardwareLayout(hwClone)
			}
		} else if cur := p.ctrl.Store.Snapshot(); cur != nil && p.gizmoComp > 0 {
			sel := int(p.gizmoComp)
			nFus := len(cur.Geometry.Fuselages)
			if p.gizmoHasOrigFus && sel <= nFus {
				fusIdx := sel - 1
				beforeFus := p.gizmoOrigFus
				afterFus := applyUniformScaleFuselage(p.gizmoOrigFus, factor)
				_ = p.ctrl.CommitEditInteractive(&model.FuncCommand{
					CmdID: "viewport.uniform_scale_fuselage",
					Desc:  "Uniform scale fuselage",
					Paths: []string{"geometry.fuselages"},
					DoFn: func(m *model.AircraftModel) error {
						if fusIdx >= 0 && fusIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fusIdx] = afterFus
						}
						return nil
					},
					UndoFn: func(m *model.AircraftModel) error {
						if fusIdx >= 0 && fusIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fusIdx] = beforeFus
						}
						return nil
					},
				})
			} else if p.gizmoHasOrigWng {
				if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
					beforeWing := p.gizmoOrigWing
					afterWing := applyUniformScaleWing(p.gizmoOrigWing, factor)
					_ = p.ctrl.CommitEditInteractive(&model.FuncCommand{
						CmdID: "viewport.uniform_scale_wing",
						Desc:  "Uniform scale wing",
						Paths: []string{"geometry.wings"},
						DoFn: func(m *model.AircraftModel) error {
							if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = afterWing
							}
							return nil
						},
						UndoFn: func(m *model.AircraftModel) error {
							if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = beforeWing
							}
							return nil
						},
					})
				}
			}
		}
	}
	p.gizmoAxis = gizmoHitNone
	p.gizmoAccumM = 0
	p.gizmoHasLastQVal = false
	p.gizmoHasOrigFus = false
	p.gizmoHasOrigWng = false
	p.gizmoHasOrigHW = false
	p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
}

// drawTransformGizmoOverlay delegates rendering of the 3D transform gizmo (Move arrows
// + planar squares, Scale directional + uniform XYZ center cube, Rotate rings, and
// edge-on shaft culling) to Gongjang-core viewport.DrawGizmo.
func (p *ViewportPanel) drawTransformGizmoOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH, bottomReservedPx int,
) {
	p.drawAttachSnapNodesOverlay(gtx, th, cam, pal, physW, physH)
	g := p.resolveActiveGizmoGeometry(cam, physW, physH)
	if !g.valid {
		return
	}
	origin := g.origin

	activeAxis := p.gizmoAxis
	if activeAxis < 0 {
		activeAxis = p.ctrl.GetActiveGizmoAxis()
	}
	hoverAxis := p.gizmoHoverAxis
	viewport.DrawGizmo(gtx, th, g.core, cam, physW, physH, activeAxis, hoverAxis)

	p.ov.gizmoPivotValid = true
	p.ov.gizmoPivotOrigin = origin

	// Compact direct-nudge & precision frame/snap bar docked bottom-left above the tool strip
	// (when FloatingOverlay is active, workbench.Frame.BottomLeftSlot hosts this capsule).
	if !p.floatingShell && physW >= 480 && physH >= 260 {
		barH := gtx.Dp(unit.Dp(26))
		yPos := max(44, physH-bottomReservedPx-barH-gtx.Dp(unit.Dp(8)))
		xPos := gtx.Dp(unit.Dp(10))
		frameLbl := "GLOBAL"
		if p.ctrl.Viewport.LocalFrame {
			frameLbl = "LOCAL"
		}
		snapLbl := p.gizmoSnapLabel()
		fineActive := p.gizmoAxis >= 0 && p.isGizmoFineActive()
		nodesLbl := "NODES"
		if p.ctrl.Viewport.AttachSnapNodes {
			nodesLbl = "NODES ON"
		}
		macro := op.Record(gtx.Ops)
		ngtx := gtx
		ngtx.Constraints.Min = image.Point{}
		ngtx.Constraints.Max = image.Pt(physW-20, barH)
		dims := layoutIndustrialHUDPlate(ngtx, th, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, p.gizmoReadoutLabel(origin))
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.Color = pal.inkPrimary
					lbl.MaxLines = 1
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(6)}.Layout(gtx, lbl.Layout)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoPrecisionBtn(gtx, th, pal, &p.ov.frameClick, frameLbl, p.ctrl.Viewport.LocalFrame, func() {
						p.ctrl.Viewport.LocalFrame = !p.ctrl.Viewport.LocalFrame
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoPrecisionBtn(gtx, th, pal, &p.ov.angleSnapClick, snapLbl, fineActive, func() {
						p.ctrl.CycleAngleSnapDeg()
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoPrecisionBtn(gtx, th, pal, &p.ov.attachSnapClick, nodesLbl, p.ctrl.Viewport.AttachSnapNodes, func() {
						p.ctrl.Viewport.AttachSnapNodes = !p.ctrl.Viewport.AttachSnapNodes
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
					})
				}),
			)
		})
		call := macro.Stop()
		if dims.Size.X+xPos < physW-8 {
			nOff := op.Offset(image.Pt(xPos, yPos)).Push(gtx.Ops)
			call.Add(gtx.Ops)
			nOff.Pop()
		}
	}
}

// LayoutFloatingBottomLeft renders the borderless inner content for the
// workbench's floating BottomLeftSlot capsule (PIVOT + GLOBAL/LOCAL + SNAP + NODES)
// when a part is selected with an active transform gizmo.
func (p *ViewportPanel) LayoutFloatingBottomLeft(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p == nil || p.ctrl == nil || !p.ov.gizmoPivotValid || p.ctrl.LiveFlyActive || p.ctrl.Viewport.ShowFlightHUD {
		return layout.Dimensions{}
	}
	origin := p.ov.gizmoPivotOrigin
	frameLbl := "GLOBAL"
	if p.ctrl.Viewport.LocalFrame {
		frameLbl = "LOCAL"
	}
	snapLbl := p.gizmoSnapLabel()
	fineActive := p.gizmoAxis >= 0 && p.isGizmoFineActive()
	nodesLbl := "NODES"
	if p.ctrl.Viewport.AttachSnapNodes {
		nodesLbl = "NODES ON"
	}
	rowH := gtx.Dp(unit.Dp(26))
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := components.Label(th, p.gizmoReadoutLabel(origin))
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = th.Pal.TextPrimary
			lbl.MaxLines = 1
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				cgtx := gtx
				cgtx.Constraints.Min.Y = rowH
				cgtx.Constraints.Max.Y = rowH
				return layout.W.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
					return lbl.Layout(gtx, th)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.ov.frameClick, frameLbl, components.ButtonGhost, components.ButtonCompact, p.ctrl.Viewport.LocalFrame, func() {
				p.ctrl.Viewport.LocalFrame = !p.ctrl.Viewport.LocalFrame
				p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.ov.angleSnapClick, snapLbl, components.ButtonGhost, components.ButtonCompact, fineActive, func() {
				p.ctrl.CycleAngleSnapDeg()
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.ov.attachSnapClick, nodesLbl, components.ButtonGhost, components.ButtonCompact, p.ctrl.Viewport.AttachSnapNodes, func() {
				p.ctrl.Viewport.AttachSnapNodes = !p.ctrl.Viewport.AttachSnapNodes
				p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
			}, components.ButtonOpts{AccentTint: true})
		}),
	)
}

func (p *ViewportPanel) selectedRotationDeg() math3d.Vec3 {
	if p == nil || p.ctrl == nil {
		return math3d.Vec3{}
	}
	if p.ctrl.SelectedHardwareID != "" {
		if hw := p.ctrl.ActiveHardwareSnapshot(); hw != nil {
			if it := hw.Find(p.ctrl.SelectedHardwareID); it != nil {
				return it.RotationDeg
			}
		}
	}
	m := p.ctrl.ActiveModelSnapshot()
	if m == nil || p.ctrl.SelectedComp == 0 {
		return math3d.Vec3{}
	}
	sel := int(p.ctrl.SelectedComp)
	nFus := len(m.Geometry.Fuselages)
	if sel >= 1 && sel <= nFus {
		return m.Geometry.Fuselages[sel-1].RotationDeg
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		return m.Geometry.Wings[wIdx].RotationDeg
	}
	return math3d.Vec3{}
}

func rotateVec3EulerDeg(v, rotDeg math3d.Vec3) math3d.Vec3 {
	rx := rotDeg.X * math.Pi / 180.0
	ry := rotDeg.Y * math.Pi / 180.0
	rz := rotDeg.Z * math.Pi / 180.0
	// Roll X
	cy, sy := math.Cos(rx), math.Sin(rx)
	v = math3d.Vec3{X: v.X, Y: v.Y*cy - v.Z*sy, Z: v.Y*sy + v.Z*cy}
	// Pitch Y
	cp, sp := math.Cos(ry), math.Sin(ry)
	v = math3d.Vec3{X: v.X*cp + v.Z*sp, Y: v.Y, Z: -v.X*sp + v.Z*cp}
	// Yaw Z
	cz, sz := math.Cos(rz), math.Sin(rz)
	return math3d.Vec3{X: v.X*cz - v.Y*sz, Y: v.X*sz + v.Y*cz, Z: v.Z}
}

func drawFilledCircle(ops *op.Ops, center f32.Point, radius float32, col color.NRGBA) {
	const segs = 18
	var p clip.Path
	p.Begin(ops)
	for i := 0; i < segs; i++ {
		ang := float64(i) * 2.0 * math.Pi / segs
		pt := f32.Pt(center.X+radius*float32(math.Cos(ang)), center.Y+radius*float32(math.Sin(ang)))
		if i == 0 {
			p.MoveTo(pt)
		} else {
			p.LineTo(pt)
		}
	}
	p.Close()
	paint.FillShape(ops, col, clip.Outline{Path: p.End()}.Op())
}
