package panels

import (
	"image"
	"math"
	"sort"
	"time"

	"gioui.org/f32"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/pick"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

// ScreenBBox holds the projected 2D screen-space bounding box of a 3D component
// in both physical pixels and normalized [0,1] viewport coordinates.
type ScreenBBox struct {
	CompID  uint32  `json:"comp_id"`
	ID      string  `json:"id"`
	Kind    string  `json:"kind"` // "fuselage", "wing", or "hardware"
	MinX    float64 `json:"min_x_px"`
	MinY    float64 `json:"min_y_px"`
	MaxX    float64 `json:"max_x_px"`
	MaxY    float64 `json:"max_y_px"`
	CenterX float64 `json:"center_x_px"`
	CenterY float64 `json:"center_y_px"`
	NormCX  float64 `json:"norm_cx"`
	NormCY  float64 `json:"norm_cy"`
	Visible bool    `json:"visible"`
}

const humanOrbitRadPerPx = 0.0042

// ViewportSize returns the most recent physical viewport dimensions, defaulting
// to 960x540 before the first Gio frame has laid out the viewport.
func (p *ViewportPanel) ViewportSize() (int, int) {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	if p.lastW >= 16 && p.lastH >= 16 {
		return p.lastW, p.lastH
	}
	return 960, 540
}

// ViewportRenderParams snapshots controller viewport state so offscreen rendering
// can execute without holding any controller or IPC mutex.
type ViewportRenderParams struct {
	Width       int
	Height      int
	DarkTheme   bool
	Camera      camera.State
	Shading     swrast.ShadingMode
	Colormap    string
	SliceActive bool
	SliceX      float32
}

// RenderFrame renders the live scene through the active Vulkan 4x MSAA (gpuvk)
// or software (swrast) pipeline, populates the pick buffer for (physW, physH),
// and returns a cloned RGBA image, render duration in milliseconds, and backend label.
func (p *ViewportPanel) RenderFrame(physW, physH int, darkTheme bool) (*image.RGBA, float64, string) {
	return p.RenderFrameWithParams(ViewportRenderParams{
		Width:       physW,
		Height:      physH,
		DarkTheme:   darkTheme,
		Camera:      p.ctrl.Camera,
		Shading:     p.ctrl.Shading,
		Colormap:    p.ctrl.Colormap,
		SliceActive: p.ctrl.SliceActive,
		SliceX:      p.ctrl.SliceX,
	})
}

// RenderFrameWithParams renders using caller-snapshotted viewport state without
// touching mutable controller fields during GPU/CPU rasterization.
func (p *ViewportPanel) RenderFrameWithParams(rp ViewportRenderParams) (*image.RGBA, float64, string) {
	physW, physH := rp.Width, rp.Height
	if physW < 16 {
		physW = 960
	}
	if physH < 16 {
		physH = 540
	}

	sc := p.ctrl.Scene()
	sceneVer := p.ctrl.SceneVersion()

	var slicePtr *[4]float32
	if rp.SliceActive {
		sp := [4]float32{1, 0, 0, -rp.SliceX}
		slicePtr = &sp
	}

	p.renderMu.Lock()
	p.ensureVulkan()
	useSSAA := p.vk == nil
	opts := swrast.Options{
		Width:        physW,
		Height:       physH,
		Camera:       rp.Camera,
		Shading:      rp.Shading,
		ColormapName: rp.Colormap,
		ShowColorbar: rp.Shading == swrast.ShadingColormap,
		ShowMarkers:  true,
		ShowTriad:    true,
		SlicePlane:   slicePtr,
		DarkTheme:    rp.DarkTheme,
		HalfRes:      false,
		SSAA2x:       useSSAA,
		FXAA:         false,
	}

	t0 := time.Now()
	var outImg *image.RGBA
	if p.vk != nil {
		if img, err := p.vk.Render(p.vkImg, sc, opts, sceneVer); err == nil {
			p.vkImg = img
			outImg = img
		} else {
			_ = p.vk.Close()
			p.vk = nil
			p.ctrl.RenderBackendLabel = "CPU: swrast (SSAA)"
		}
	}
	if outImg == nil {
		if p.fb == nil || p.fb.Width != physW || p.fb.Height != physH {
			p.fb = swrast.NewFramebuffer(physW, physH)
		}
		swrast.Render(p.fb, sc, opts)
		outImg = p.fb.Image
	}
	elapsedMs := float64(time.Since(t0).Microseconds()) / 1000.0
	p.lastW, p.lastH = physW, physH
	p.cacheValid = false

	cloned := cloneRGBA(outImg)
	backend := p.ctrl.RenderBackendLabel
	p.renderMu.Unlock()

	if backend == "" {
		backend = "CPU: swrast (SSAA)"
	}
	return cloned, elapsedMs, backend
}

// PickAtPixel queries the already-populated GPU/CPU pick buffer at physical
// pixel (x, y) without mutating controller state or triggering a render.
func (p *ViewportPanel) PickAtPixel(x, y int) uint32 {
	compID, _ := p.pickAt(x, y)
	return compID
}

// ApplyPickSelection applies a previously picked component or gizmo ID to the
// controller's selection state identically to pointer.Press.
func (p *ViewportPanel) ApplyPickSelection(compID uint32) (isGizmo bool, gizmoAxis int) {
	if axis, gizmo := pick.IsGizmoComp(compID); gizmo && p.ctrl.SelectedComp > 0 {
		p.ctrl.ActiveGizmoAxis = axis
		p.ctrl.RebuildScene()
		return true, axis
	}
	if compID != 0 {
		p.ctrl.SelectedComp = compID
		p.ctrl.SelectedHardwareID = ""
		p.ctrl.ActiveGizmoAxis = -1
		p.ctrl.RebuildScene()
		return false, -1
	}
	if p.ctrl.SelectedComp != 0 || p.ctrl.SelectedHardwareID != "" {
		p.ctrl.SelectedComp = 0
		p.ctrl.SelectedHardwareID = ""
		p.ctrl.ActiveGizmoAxis = -1
		p.ctrl.RebuildScene()
	}
	return false, -1
}

// HumanClick injects a real primary click at physical pixel (x, y) using the
// live GPU/CPU pick buffer (PickAt) and updates selection state identically to pointer.Press.
func (p *ViewportPanel) HumanClick(x, y, physW, physH int) (compID uint32, isGizmo bool, gizmoAxis int) {
	p.ensurePickBuffer(physW, physH)
	compID = p.PickAtPixel(x, y)
	isGizmo, gizmoAxis = p.ApplyPickSelection(compID)
	return compID, isGizmo, gizmoAxis
}

// HumanOrbitDrag drives the real camera orbit math across steps increments.
func (p *ViewportPanel) HumanOrbitDrag(x0, y0, x1, y1 float64, steps int) {
	if steps < 1 {
		steps = 1
	}
	dx := (x1 - x0) / float64(steps)
	dy := (y1 - y0) / float64(steps)
	for range steps {
		p.ctrl.Camera.Orbit(-dx*humanOrbitRadPerPx, dy*humanOrbitRadPerPx)
	}
	p.ctrl.MarkDirty(app.DirtyCamera)
}

// HumanPanDrag drives the real camera world-space pan math across steps increments.
func (p *ViewportPanel) HumanPanDrag(x0, y0, x1, y1 float64, steps, physH int) {
	if steps < 1 {
		steps = 1
	}
	if physH < 16 {
		physH = 540
	}
	dx := (x1 - x0) / float64(steps)
	dy := (y1 - y0) / float64(steps)
	for range steps {
		wpp := p.ctrl.Camera.WorldPerPixel(physH, p.ctrl.Camera.Distance)
		p.ctrl.Camera.PanWorld(dx*wpp, dy*wpp)
	}
	p.ctrl.MarkDirty(app.DirtyCamera)
}

// HumanScrollZoom verifies the viewport pointer filter scroll range and applies
// ViewportScrollZoomFactor through Camera.Zoom.
func (p *ViewportPanel) HumanScrollZoom(scrollY float32) bool {
	flt := ViewportPointerFilter(p)
	rangeOK := flt.ScrollY.Min < 0 && flt.ScrollY.Max > 0
	if scrollY != 0 {
		p.ctrl.Camera.Zoom(ViewportScrollZoomFactor(scrollY))
		p.ctrl.MarkDirty(app.DirtyCamera)
	}
	return rangeOK
}

// PickMarquee executes the single-pass GPU PickRect (or swrast pick buffer)
// marquee query and screen-space fallback without mutating controller state.
func (p *ViewportPanel) PickMarquee(
	x0f, y0f, x1f, y1f float32,
	physW, physH int,
	cam camera.State,
) (compID uint32, hwID string, latencyMs float64) {
	comps, hws, ms := p.PickMarqueeMulti(x0f, y0f, x1f, y1f, physW, physH, cam)
	if len(comps) > 0 {
		return comps[0], "", ms
	}
	if len(hws) > 0 {
		return 0, hws[0], ms
	}
	return 0, "", ms
}

// PickMarqueeMulti returns all components and hardware items whose pixels or
// projected 2D screen bounding boxes fall inside the marquee rectangle.
func (p *ViewportPanel) PickMarqueeMulti(
	x0f, y0f, x1f, y1f float32,
	physW, physH int,
	cam camera.State,
) (compIDs []uint32, hwIDs []string, latencyMs float64) {
	if p.ctrl == nil || physW < 2 || physH < 2 {
		return nil, nil, 0
	}
	t0 := time.Now()
	x0 := max(0, int(math.Floor(float64(min(x0f, x1f)))))
	y0 := max(0, int(math.Floor(float64(min(y0f, y1f)))))
	x1 := min(physW-1, int(math.Ceil(float64(max(x0f, x1f)))))
	y1 := min(physH-1, int(math.Ceil(float64(max(y0f, y1f)))))
	if x1 <= x0 || y1 <= y0 {
		return nil, nil, 0
	}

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

	// Union with projected 2D component and hardware bounding boxes whose
	// center or bounding box falls within the marquee rectangle.
	fx0, fy0, fx1, fy1 := float64(x0), float64(y0), float64(x1), float64(y1)
	seenHW := make(map[string]bool)
	for _, bb := range p.ProjectComponentScreenBBoxes(physW, physH, cam) {
		centerInside := bb.CenterX >= fx0 && bb.CenterX <= fx1 && bb.CenterY >= fy0 && bb.CenterY <= fy1
		boxContained := bb.MinX >= fx0 && bb.MaxX <= fx1 && bb.MinY >= fy0 && bb.MaxY <= fy1
		if !centerInside && !boxContained {
			continue
		}
		if bb.Kind == "hardware" {
			if !seenHW[bb.ID] {
				seenHW[bb.ID] = true
				hwIDs = append(hwIDs, bb.ID)
			}
			continue
		}
		if bb.CompID != 0 {
			if _, ok := counts[bb.CompID]; !ok {
				counts[bb.CompID] = 0
			}
		}
	}

	if len(counts) > 0 {
		compIDs = make([]uint32, 0, len(counts))
		for cid := range counts {
			compIDs = append(compIDs, cid)
		}
		sort.Slice(compIDs, func(i, j int) bool {
			hi, hj := counts[compIDs[i]], counts[compIDs[j]]
			if hi != hj {
				return hi > hj
			}
			return compIDs[i] < compIDs[j]
		})
	}
	return compIDs, hwIDs, float64(time.Since(t0).Microseconds()) / 1000.0
}

// ProjectComponentScreenBBoxes projects every fuselage, wing, and hardware item
// into 2D screen-space bounding boxes for deterministic picking and marquee selection.
func (p *ViewportPanel) ProjectComponentScreenBBoxes(physW, physH int, cam camera.State) []ScreenBBox {
	if p.ctrl == nil || physW < 2 || physH < 2 {
		return nil
	}
	aspect := float64(physW) / float64(physH)
	vpMat := cam.ViewProj(aspect)
	halfW, halfH := float64(physW)*0.5, float64(physH)*0.5
	projectPt := func(pt math3d.Vec3) (float64, float64, bool) {
		cx, cy, _, cw := vpMat.TransformPoint(float32(pt.X), float32(pt.Y), float32(pt.Z))
		if cw <= 1e-4 {
			return 0, 0, false
		}
		sx := (float64(cx)/float64(cw) + 1.0) * halfW
		sy := (1.0 - float64(cy)/float64(cw)) * halfH
		return sx, sy, true
	}

	type acc struct {
		minX, minY, maxX, maxY float64
		count                  int
	}
	byComp := make(map[uint32]*acc, 8)
	addCompPt := func(cid uint32, pt math3d.Vec3) {
		sx, sy, ok := projectPt(pt)
		if !ok {
			return
		}
		a := byComp[cid]
		if a == nil {
			byComp[cid] = &acc{minX: sx, minY: sy, maxX: sx, maxY: sy, count: 1}
			return
		}
		if sx < a.minX {
			a.minX = sx
		}
		if sy < a.minY {
			a.minY = sy
		}
		if sx > a.maxX {
			a.maxX = sx
		}
		if sy > a.maxY {
			a.maxY = sy
		}
		a.count++
	}

	if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
		mb := sc.Primary
		nTris := len(mb.Indices) / 3
		step := max(1, nTris/2048)
		for t := 0; t < nTris; t += step {
			if t >= len(mb.ComponentID) {
				break
			}
			cid := mb.ComponentID[t]
			if cid == 0 {
				continue
			}
			for k := range 3 {
				vi := int(mb.Indices[3*t+k]) * 3
				if vi+2 >= len(mb.Positions) {
					continue
				}
				addCompPt(cid, math3d.Vec3{
					X: float64(mb.Positions[vi]),
					Y: float64(mb.Positions[vi+1]),
					Z: float64(mb.Positions[vi+2]),
				})
			}
		}
	}

	cur := p.ctrl.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)
	out := make([]ScreenBBox, 0, nFus+len(cur.Geometry.Wings))
	makeBBox := func(cid uint32, id, kind string, a *acc) ScreenBBox {
		cx := 0.5 * (a.minX + a.maxX)
		cy := 0.5 * (a.minY + a.maxY)
		vis := a.maxX >= 0 && a.minX <= float64(physW) && a.maxY >= 0 && a.minY <= float64(physH)
		return ScreenBBox{
			CompID:  cid,
			ID:      id,
			Kind:    kind,
			MinX:    a.minX,
			MinY:    a.minY,
			MaxX:    a.maxX,
			MaxY:    a.maxY,
			CenterX: cx,
			CenterY: cy,
			NormCX:  cx / float64(physW),
			NormCY:  cy / float64(physH),
			Visible: vis,
		}
	}

	for i, f := range cur.Geometry.Fuselages {
		cid := uint32(i + 1)
		a := byComp[cid]
		if a == nil {
			if pt, ok := p.compOriginByID(cid); ok {
				addCompPt(cid, pt)
				a = byComp[cid]
			}
		}
		if a != nil {
			out = append(out, makeBBox(cid, f.ID, "fuselage", a))
		}
	}
	for i, w := range cur.Geometry.Wings {
		cid := uint32(nFus + i + 1)
		a := byComp[cid]
		if a == nil {
			if pt, ok := p.compOriginByID(cid); ok {
				addCompPt(cid, pt)
				a = byComp[cid]
			}
		}
		if a != nil {
			out = append(out, makeBBox(cid, w.ID, "wing", a))
		}
	}
	if hw := p.ctrl.LiveHardware; hw != nil {
		for _, it := range hw.Items {
			sx, sy, ok := projectPt(it.PositionCAD)
			if !ok {
				continue
			}
			a := &acc{minX: sx, minY: sy, maxX: sx, maxY: sy, count: 1}
			out = append(out, makeBBox(0, it.ID, "hardware", a))
		}
	}
	return out
}

// ApplyMarqueeSelection commits a PickMarquee result to controller selection state.
func (p *ViewportPanel) ApplyMarqueeSelection(compID uint32, hwID string) bool {
	if compID != 0 {
		p.ctrl.SelectedComp = compID
		p.ctrl.SelectedHardwareID = ""
		p.ctrl.RebuildScene()
		return true
	}
	if hwID != "" {
		p.ctrl.SelectedComp = 0
		p.ctrl.SelectedHardwareID = hwID
		p.ctrl.RebuildScene()
		return true
	}
	return false
}

// HumanMarqueeSelect runs single-pass SelectInBox (PickRect on Vulkan or swrast
// pick buffer) and reports selection outcome and elapsed latency in milliseconds.
func (p *ViewportPanel) HumanMarqueeSelect(
	x0, y0, x1, y1 float32,
	physW, physH int,
) (selected bool, compID uint32, hwID string, latencyMs float64) {
	p.ensurePickBuffer(physW, physH)
	t0 := time.Now()
	selected = p.SelectInBox(f32.Pt(x0, y0), f32.Pt(x1, y1), physW, physH)
	latencyMs = float64(time.Since(t0).Microseconds()) / 1000.0
	return selected, p.ctrl.SelectedComp, p.ctrl.SelectedHardwareID, latencyMs
}

// HumanGizmoDrag executes ProjectGizmoAxisDelta + applyGizmoDrag on the active
// selected component, measuring actual world displacement and gizmo scale.
func (p *ViewportPanel) HumanGizmoDrag(
	axis int,
	dxPx, dyPx float64,
	physW, physH int,
	finePrecision bool,
) (deltaM float64, worldDispM float64, gizmoScaleM float64) {
	if axis < 0 || axis > 2 || p.ctrl.SelectedComp == 0 {
		return 0, 0, 0
	}
	beforePos, hasBefore := p.selectedCompOrigin()
	origin := p.ctrl.Camera.Target
	if sc := p.ctrl.Scene(); sc != nil && sc.Gizmo != nil {
		origin = sc.Gizmo.Origin
		gizmoScaleM = sc.Gizmo.Scale
	}
	if gizmoScaleM <= 0 {
		// Match renderer gizmo scale formula: clamp(cam.Distance*0.10, 0.55, 2.0).
		gizmoScaleM = math.Max(0.55, math.Min(2.0, p.ctrl.Camera.Distance*0.10))
	}

	p.ctrl.ActiveGizmoAxis = axis
	deltaM = ProjectGizmoAxisDelta(
		p.ctrl.Camera,
		origin,
		axis,
		dxPx,
		dyPx,
		physW,
		physH,
		finePrecision,
	)
	p.applyGizmoDrag(axis, deltaM)
	p.ctrl.ActiveGizmoAxis = -1
	p.ctrl.RebuildScene()

	if afterPos, hasAfter := p.selectedCompOrigin(); hasBefore && hasAfter {
		worldDispM = afterPos.Sub(beforePos).Norm()
	}
	return deltaM, worldDispM, gizmoScaleM
}

// ProjectComponentScreenPos projects a 1-based component ID's world centroid to
// physical viewport pixel coordinates for deterministic pick testing.
func (p *ViewportPanel) ProjectComponentScreenPos(compID uint32, physW, physH int) (int, int, bool) {
	pt, ok := p.compOriginByID(compID)
	if !ok || physW < 2 || physH < 2 {
		return 0, 0, false
	}
	aspect := float64(physW) / float64(physH)
	vp := p.ctrl.Camera.ViewProj(aspect)
	cx, cy, _, cw := vp.TransformPoint(float32(pt.X), float32(pt.Y), float32(pt.Z))
	if cw <= 1e-4 {
		return 0, 0, false
	}
	sx := int(math.Round((float64(cx)/float64(cw) + 1.0) * float64(physW) * 0.5))
	sy := int(math.Round((1.0 - float64(cy)/float64(cw)) * float64(physH) * 0.5))
	if sx < 0 || sx >= physW || sy < 0 || sy >= physH {
		return sx, sy, false
	}
	return sx, sy, true
}

func (p *ViewportPanel) ensurePickBuffer(physW, physH int) {
	p.renderMu.Lock()
	need := (p.vk == nil && p.fb == nil) || (p.vk != nil && p.vkImg == nil) || p.lastW != physW || p.lastH != physH
	p.renderMu.Unlock()
	if need {
		_, _, _ = p.RenderFrame(physW, physH, true)
	}
}

func (p *ViewportPanel) selectedCompOrigin() (math3d.Vec3, bool) {
	return p.compOriginByID(p.ctrl.SelectedComp)
}

// FindPickablePixel locates a physical pixel on a rendered aircraft component
// (preferring wings over fuselages) using the live GPU/CPU pick buffer, just
// as a human aims the cursor at a visible wing surface.
func (p *ViewportPanel) FindPickablePixel(physW, physH int) (int, int, uint32) {
	p.ensurePickBuffer(physW, physH)
	cur := p.ctrl.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)

	// 1. Try projected centroids of wings first, then fuselages.
	candidates := make([]uint32, 0, len(cur.Geometry.Wings)+nFus)
	for i := range cur.Geometry.Wings {
		candidates = append(candidates, uint32(nFus+i+1))
	}
	for i := range cur.Geometry.Fuselages {
		candidates = append(candidates, uint32(i+1))
	}
	for _, cid := range candidates {
		if sx, sy, ok := p.ProjectComponentScreenPos(cid, physW, physH); ok {
			if hit, _ := p.pickAt(sx, sy); hit != 0 {
				if _, isGizmo := pick.IsGizmoComp(hit); !isGizmo {
					return sx, sy, hit
				}
			}
		}
	}

	// 2. Single-pass pick-buffer scan to find the centroid of a rendered wing (or any component).
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	var bestWingX, bestWingY, bestWingN int
	var bestWingID uint32
	var bestAnyX, bestAnyY, bestAnyN int
	var bestAnyID uint32

	record := func(x, y int, cid uint32) {
		if cid == 0 {
			return
		}
		if _, isGizmo := pick.IsGizmoComp(cid); isGizmo {
			return
		}
		if int(cid) > nFus {
			if bestWingID == 0 || cid == bestWingID {
				bestWingID = cid
				bestWingX += x
				bestWingY += y
				bestWingN++
			}
		}
		if bestAnyID == 0 || cid == bestAnyID {
			bestAnyID = cid
			bestAnyX += x
			bestAnyY += y
			bestAnyN++
		}
	}

	if p.vk != nil {
		ids, rw, rh := p.vk.PickRect(0, 0, physW-1, physH-1)
		if len(ids) == rw*rh && rw > 0 && rh > 0 {
			stepX := max(1, rw/96)
			stepY := max(1, rh/96)
			for dy := 0; dy < rh; dy += stepY {
				rowOff := dy * rw
				for dx := 0; dx < rw; dx += stepX {
					raw := ids[rowOff+dx]
					if raw == 0 {
						continue
					}
					cid, _ := pick.DecodePickID(raw)
					record(dx, dy, cid)
				}
			}
		}
	} else if p.fb != nil {
		stepX := max(1, physW/96)
		stepY := max(1, physH/96)
		for y := 0; y < physH; y += stepY {
			for x := 0; x < physW; x += stepX {
				cid, _ := p.fb.PickAt(x, y)
				record(x, y, cid)
			}
		}
	}

	if bestWingN > 0 {
		return bestWingX / bestWingN, bestWingY / bestWingN, bestWingID
	}
	if bestAnyN > 0 {
		return bestAnyX / bestAnyN, bestAnyY / bestAnyN, bestAnyID
	}
	return physW / 2, physH / 2, 0
}

func (p *ViewportPanel) compOriginByID(compID uint32) (math3d.Vec3, bool) {
	if compID == 0 {
		return math3d.Vec3{}, false
	}
	cur := p.ctrl.Store.Snapshot()
	sel := int(compID)
	nFus := len(cur.Geometry.Fuselages)
	if sel <= nFus {
		f := cur.Geometry.Fuselages[sel-1]
		if len(f.Sections) > 0 {
			mid := f.Sections[len(f.Sections)/2]
			return math3d.Vec3{X: mid.StationX, Y: 0, Z: mid.CenterZ}, true
		}
		return f.OriginCAD, true
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
		w := cur.Geometry.Wings[wIdx]
		pt := w.OriginCAD
		if len(w.Sections) >= 2 {
			s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
			midSpan := 0.5 * (s0.SpanY + s1.SpanY)
			midChord := 0.5 * (s0.Chord + s1.Chord)
			ds := midSpan - s0.SpanY
			pt.X += ds*math.Tan(s1.SweepRad) + 0.45*midChord
			pt.Y += midSpan
			pt.Z += ds * math.Tan(s1.Dihedral)
		}
		return pt, true
	}
	return math3d.Vec3{}, false
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}
