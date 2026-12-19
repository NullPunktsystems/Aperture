package panels

import (
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

// ViewportPointHandle describes a pickable, gizmo-draggable 3D point handle rendered
// in the viewport overlay. Used natively by Discrete Mass Spheres (#70) and exposed
// as a clean Stage-2 seam so B4's ThrustPointCAD binds onto the exact same pick/drag path.
type ViewportPointHandle struct {
	ID        string
	Kind      string // "mass", "thrust", etc.
	Label     string
	Position  math3d.Vec3
	RadiusPx  float32
	OnPreview func(pos math3d.Vec3)
	OnCommit  func(origPos, newPos math3d.Vec3)
	OnCancel  func(origPos math3d.Vec3)
}

type viewportPointHandleCache struct {
	valid    bool
	sceneVer uint64
	modelPtr *model.AircraftModel
	handles  []ViewportPointHandle
}

// RegisterViewportPointHandles attaches an external 3D point-handle provider (such as
// B4's ThrustPointCAD handle) onto p's shared pick/drag/cancel/commit pipeline (#70).
func RegisterViewportPointHandles(p *ViewportPanel, provider func(*app.Controller) []ViewportPointHandle) {
	if p == nil || provider == nil {
		return
	}
	st := getPanelB2(p)
	panelB2Mu.Lock()
	st.pointHandleProviders = append(st.pointHandleProviders, provider)
	panelB2Mu.Unlock()
	p.ov.pointCache.valid = false
}

// ClearViewportPointHandles removes all externally registered point-handle providers on p.
func ClearViewportPointHandles(p *ViewportPanel) {
	if p == nil {
		return
	}
	st := getPanelB2(p)
	panelB2Mu.Lock()
	st.pointHandleProviders = nil
	panelB2Mu.Unlock()
	p.ov.pointCache.valid = false
}

// SelectedPointHandleID returns the currently selected mass/point handle ID (or "").
func (p *ViewportPanel) SelectedPointHandleID() string {
	if p == nil {
		return ""
	}
	st := getPanelB2(p)
	panelB2Mu.Lock()
	defer panelB2Mu.Unlock()
	return st.selectedHandleID
}

func (p *ViewportPanel) isPointHandleDragActive() bool {
	if p == nil {
		return false
	}
	st := getPanelB2(p)
	panelB2Mu.Lock()
	defer panelB2Mu.Unlock()
	return st.dragHandleActive
}

func (p *ViewportPanel) collectViewportPointHandles() []ViewportPointHandle {
	if p == nil || p.ctrl == nil {
		return nil
	}
	st := getPanelB2(p)
	panelB2Mu.Lock()
	nProv := len(st.pointHandleProviders)
	var providers []func(*app.Controller) []ViewportPointHandle
	if nProv > 0 {
		providers = append(providers, st.pointHandleProviders...)
	}
	panelB2Mu.Unlock()

	cur := p.ctrl.ActiveModelSnapshot()
	sceneVer := p.ctrl.SceneVersion()

	// Zero-allocation fast path when no external providers are registered:
	// mass-item handles depend only on (sceneVer, cur).
	if nProv == 0 {
		if cur == nil || len(cur.MassItems) == 0 {
			p.ov.pointCache.valid = true
			p.ov.pointCache.sceneVer = sceneVer
			p.ov.pointCache.modelPtr = cur
			p.ov.pointCache.handles = p.ov.pointCache.handles[:0]
			return nil
		}
		if p.ov.pointCache.valid && p.ov.pointCache.sceneVer == sceneVer && p.ov.pointCache.modelPtr == cur {
			return p.ov.pointCache.handles
		}
	}

	handles := p.ov.pointCache.handles[:0]
	if cur != nil && len(cur.MassItems) > 0 {
		for i, item := range cur.MassItems {
			idx := i
			it := item
			if !vec3IsFinite(it.CGCAD) {
				continue
			}
			r := float32(clampF64(5.5+math.Cbrt(math.Max(1.0, it.MassKg))*0.75, 6.0, 14.0))
			name := strings.TrimSpace(it.Name)
			if name == "" {
				name = fmt.Sprintf("Mass %d", idx+1)
			}
			id := fmt.Sprintf("mass:%d:%s", idx, it.ID)
			handles = append(handles, ViewportPointHandle{
				ID:       id,
				Kind:     "mass",
				Label:    fmt.Sprintf("%s · %.0f kg", name, it.MassKg),
				Position: it.CGCAD,
				RadiusPx: r,
				OnPreview: func(pos math3d.Vec3) {
					p.previewMassItemPosition(idx, pos)
				},
				OnCommit: func(origPos, newPos math3d.Vec3) {
					p.commitMassItemPosition(idx, name, origPos, newPos)
				},
				OnCancel: func(_ math3d.Vec3) {
					p.ctrl.ClearPreview()
				},
			})
		}
	}

	for _, prov := range providers {
		if prov == nil {
			continue
		}
		for _, h := range prov(p.ctrl) {
			if h.ID != "" && vec3IsFinite(h.Position) {
				if h.RadiusPx <= 0 {
					h.RadiusPx = 8
				}
				handles = append(handles, h)
			}
		}
	}
	p.ov.pointCache.handles = handles
	p.ov.pointCache.sceneVer = sceneVer
	p.ov.pointCache.modelPtr = cur
	p.ov.pointCache.valid = nProv == 0
	return handles
}

func (p *ViewportPanel) previewMassItemPosition(idx int, pos math3d.Vec3) {
	if p == nil || p.ctrl == nil || p.ctrl.Store == nil || !vec3IsFinite(pos) {
		return
	}
	snap := p.ctrl.Store.Snapshot()
	if snap == nil || idx < 0 || idx >= len(snap.MassItems) {
		return
	}
	clone, err := snap.Clone()
	if err != nil {
		return
	}
	clone.MassItems[idx].CGCAD = pos
	p.ctrl.SetPreviewModel(clone)
}

func (p *ViewportPanel) commitMassItemPosition(idx int, name string, origPos, newPos math3d.Vec3) {
	if p == nil || p.ctrl == nil || p.ctrl.Store == nil || !vec3IsFinite(newPos) {
		return
	}
	p.ctrl.ClearPreview()
	if newPos.Sub(origPos).Norm() < 1e-6 {
		return
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("drag-mass-sphere-%d", idx),
		Desc:  fmt.Sprintf("Move Mass %s", name),
		Paths: []string{"mass_items"},
		DoFn: func(m *model.AircraftModel) error {
			if idx >= 0 && idx < len(m.MassItems) {
				m.MassItems[idx].CGCAD = newPos
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if idx >= 0 && idx < len(m.MassItems) {
				m.MassItems[idx].CGCAD = origPos
			}
			return nil
		},
	}
	_ = p.ctrl.CommitEditInteractive(cmd)
}

// hitTestViewportPointHandles returns the closest pickable 3D mass sphere or
// registered point handle within its screen hit radius (#70).
func (p *ViewportPanel) hitTestViewportPointHandles(
	cam camera.State,
	pos f32.Point,
	physW, physH int,
) (ViewportPointHandle, bool) {
	handles := p.collectViewportPointHandles()
	bestDist := math.MaxFloat64
	var best ViewportPointHandle
	found := false
	for _, h := range handles {
		sp, ok := projectWorldToScreen(cam, h.Position, physW, physH)
		if !ok {
			continue
		}
		d := math.Hypot(float64(pos.X-sp.X), float64(pos.Y-sp.Y))
		hitR := math.Max(float64(h.RadiusPx)+6.0, 12.0)
		if d <= hitR && d < bestDist {
			bestDist = d
			best = h
			found = true
		}
	}
	return best, found
}

func (p *ViewportPanel) beginPointHandleDrag(h ViewportPointHandle, pos f32.Point, physW, physH int) {
	st := getPanelB2(p)
	cam := p.ctrl.Camera
	viewNormal := cam.Target.Sub(cam.Eye()).Normalized()
	if viewNormal.Norm() < 1e-6 {
		viewNormal = math3d.Vec3{Z: 1}
	}
	startPt, hasPlane := viewport.IntersectScreenRayWithPlane(cam, pos, physW, physH, h.Position, viewNormal)

	panelB2Mu.Lock()
	st.selectedHandleID = h.ID
	st.dragHandleActive = true
	st.dragHandle = h
	st.dragHandleOrigPos = h.Position
	st.dragHandleCurPos = h.Position
	st.dragHandleStartPlane = startPt
	st.dragHandleHasPlane = hasPlane
	panelB2Mu.Unlock()
	p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
}

func (p *ViewportPanel) previewPointHandleDrag(pos f32.Point, physW, physH int, fine bool) {
	st := getPanelB2(p)
	panelB2Mu.Lock()
	if !st.dragHandleActive {
		panelB2Mu.Unlock()
		return
	}
	h := st.dragHandle
	orig := st.dragHandleOrigPos
	startPlane := st.dragHandleStartPlane
	hasPlane := st.dragHandleHasPlane
	panelB2Mu.Unlock()

	cam := p.ctrl.Camera
	viewNormal := cam.Target.Sub(cam.Eye()).Normalized()
	if viewNormal.Norm() < 1e-6 {
		viewNormal = math3d.Vec3{Z: 1}
	}
	hitPt, ok := viewport.IntersectScreenRayWithPlane(cam, pos, physW, physH, orig, viewNormal)
	if !ok {
		return
	}
	if !hasPlane {
		panelB2Mu.Lock()
		st.dragHandleStartPlane = hitPt
		st.dragHandleHasPlane = true
		panelB2Mu.Unlock()
		return
	}
	delta := hitPt.Sub(startPlane)
	if fine {
		delta = delta.Scale(FineDragScale)
	}
	nextPos := orig.Add(delta)
	panelB2Mu.Lock()
	st.dragHandleCurPos = nextPos
	panelB2Mu.Unlock()
	if h.OnPreview != nil {
		h.OnPreview(nextPos)
	}
	p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
}

func (p *ViewportPanel) finishPointHandleDrag(commit bool) {
	st := getPanelB2(p)
	panelB2Mu.Lock()
	if !st.dragHandleActive {
		panelB2Mu.Unlock()
		return
	}
	h := st.dragHandle
	orig := st.dragHandleOrigPos
	cur := st.dragHandleCurPos
	st.dragHandleActive = false
	st.dragHandleHasPlane = false
	panelB2Mu.Unlock()

	if commit {
		if h.OnCommit != nil {
			h.OnCommit(orig, cur)
		}
	} else {
		if h.OnCancel != nil {
			h.OnCancel(orig)
		}
	}
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
	}
}

// SimulatePointHandleDrag programmatically drags a pickable 3D mass sphere or
// external point handle by delta (used by tests & scripted QA) (#70).
func (p *ViewportPanel) SimulatePointHandleDrag(handleID string, delta math3d.Vec3, commit bool) bool {
	if p == nil || p.ctrl == nil || !vec3IsFinite(delta) {
		return false
	}
	for _, h := range p.collectViewportPointHandles() {
		if h.ID == handleID {
			orig := h.Position
			next := orig.Add(delta)
			st := getPanelB2(p)
			panelB2Mu.Lock()
			st.selectedHandleID = h.ID
			st.dragHandleActive = true
			st.dragHandle = h
			st.dragHandleOrigPos = orig
			st.dragHandleCurPos = next
			panelB2Mu.Unlock()
			if h.OnPreview != nil {
				h.OnPreview(next)
			}
			p.finishPointHandleDrag(commit)
			return true
		}
	}
	return false
}

// drawMassAndPointHandlesOverlay renders all Discrete Mass Items as pickable 3D
// spheres and any registered external point handles (e.g., ThrustPointCAD) (#70).
func (p *ViewportPanel) drawMassAndPointHandlesOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	handles := p.collectViewportPointHandles()
	if len(handles) == 0 {
		return
	}
	st := getPanelB2(p)
	panelB2Mu.Lock()
	selID := st.selectedHandleID
	hovID := st.hoverHandleID
	dragActive := st.dragHandleActive
	dragID := st.dragHandle.ID
	dragPos := st.dragHandleCurPos
	panelB2Mu.Unlock()

	for _, h := range handles {
		worldPos := h.Position
		if dragActive && h.ID == dragID {
			worldPos = dragPos
		}
		sp, ok := projectWorldToScreen(cam, worldPos, physW, physH)
		if !ok {
			continue
		}
		isSel := h.ID == selID
		isHov := h.ID == hovID
		r := h.RadiusPx
		if isSel || isHov {
			r += 2.0
		}
		fillCol := pal.amber
		if h.Kind == "thrust" {
			fillCol = pal.crimson
		}
		if isSel {
			fillCol = pal.signalOrange
		}
		fillCol.A = 0xCC

		rect := image.Rect(int(sp.X-r), int(sp.Y-r), int(sp.X+r), int(sp.Y+r))
		paint.FillShape(gtx.Ops, fillCol, clip.Ellipse(rect).Op(gtx.Ops))
		rimCol := pal.inkPrimary
		if isSel {
			rimCol = pal.signalOrange
		}
		drawCircleStroke(gtx.Ops, sp, r, rimCol, 1.6)

		if isSel || isHov || (dragActive && h.ID == dragID) {
			drawCanvasTag(gtx, th, pal, h.Label, int(sp.X)+int(r)+6, int(sp.Y)-10, fillCol, physW, physH)
		}
	}
}

// drawThreeViewPlanesOverlay renders all active calibrated Top/Side/Front 3-view
// reference image planes in the 3D viewport (#89).
func (p *ViewportPanel) drawThreeViewPlanesOverlay(
	gtx layout.Context,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	tv := GetThreeViewState(p.ctrl)
	st := getPanelB2(p)
	for ax := RefPlaneTop; ax <= RefPlaneFront; ax++ {
		pl := tv.Planes[ax]
		if !pl.Active || pl.Image == nil {
			continue
		}
		corners3D, ok := pl.WorldCorners(ax)
		if !ok {
			continue
		}
		var pts [4]f32.Point
		minX, minY := float32(physW), float32(physH)
		maxX, maxY := float32(0), float32(0)
		allOK := true
		for i, c3 := range corners3D {
			sp, okP := projectWorldToScreen(cam, c3, physW, physH)
			if !okP {
				allOK = false
				break
			}
			pts[i] = sp
			if sp.X < minX {
				minX = sp.X
			}
			if sp.Y < minY {
				minY = sp.Y
			}
			if sp.X > maxX {
				maxX = sp.X
			}
			if sp.Y > maxY {
				maxY = sp.Y
			}
		}
		if !allOK {
			continue
		}
		x0 := max(0, int(math.Floor(float64(minX))))
		y0 := max(0, int(math.Floor(float64(minY))))
		x1 := min(physW, int(math.Ceil(float64(maxX))))
		y1 := min(physH, int(math.Ceil(float64(maxY))))
		w := x1 - x0
		h := y1 - y0
		if w < 12 || h < 12 {
			continue
		}
		opac := pl.Opacity
		if opac <= 0 {
			continue
		}
		if opac > 1 {
			opac = 1
		}
		alpha := uint8(math.Round(float64(opac) * 255.0))
		if alpha == 0 {
			continue
		}

		// Downsample large quads smoothly during orbit to keep frame budget crisp.
		bufW, bufH := w, h
		scaleBack := float32(1.0)
		maxDim := max(bufW, bufH)
		if maxDim > 768 {
			scaleBack = float32(maxDim) / 768.0
			bufW = max(1, int(math.Round(float64(w)/float64(scaleBack))))
			bufH = max(1, int(math.Round(float64(h)/float64(scaleBack))))
		}
		var scaledPts [4]f32.Point
		for i, sp := range pts {
			scaledPts[i] = f32.Pt(
				float32(x0)+(sp.X-float32(x0))/scaleBack,
				float32(y0)+(sp.Y-float32(y0))/scaleBack,
			)
		}
		qKey := makeThreeViewQuadKey(pl.Image, alpha, x0, y0, bufW, bufH, scaledPts)

		panelB2Mu.Lock()
		cached := st.threeViewOps[ax]
		hit := cached.hasKey && cached.key == qKey
		imgOp := cached.op
		panelB2Mu.Unlock()

		if !hit {
			proj := rasterizeProjectedQuad(pl.Image, scaledPts, x0, y0, bufW, bufH, alpha)
			if proj == nil {
				continue
			}
			imgOp = paint.NewImageOp(proj)
			panelB2Mu.Lock()
			st.threeViewOps[ax] = threeViewCachedOp{key: qKey, hasKey: true, op: imgOp}
			panelB2Mu.Unlock()
		}

		off := op.Offset(image.Pt(x0, y0)).Push(gtx.Ops)
		if scaleBack > 1.001 {
			aff := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(scaleBack, scaleBack))).Push(gtx.Ops)
			imgOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			aff.Pop()
		} else {
			imgOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
		}
		off.Pop()

		var frame clip.Path
		frame.Begin(gtx.Ops)
		frame.MoveTo(pts[0])
		frame.LineTo(pts[1])
		frame.LineTo(pts[2])
		frame.LineTo(pts[3])
		frame.Close()
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.Stroke{Path: frame.End(), Width: 1.5}.Op())
	}
}
