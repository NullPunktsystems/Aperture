package panels

import (
	"image"
	"math"
	"time"

	"github.com/NullPunktsystems/santokki/f32"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/humanaudit"
)

// ScreenBBox holds the projected 2D screen-space bounding box of a 3D component
// in both physical pixels and normalized [0,1] viewport coordinates.
type ScreenBBox = humanaudit.ScreenBBox

const humanOrbitRadPerPx = 0.0042

// viewportPickBuffer adapts ViewportPanel's live GPU/CPU pick buffer to humanaudit.PickBuffer.
type viewportPickBuffer struct {
	p *ViewportPanel
}

func (b viewportPickBuffer) PickAt(x, y int) (uint32, uint32) {
	return b.p.pickAt(x, y)
}

func (b viewportPickBuffer) PickRect(x0, y0, x1, y1 int) ([]uint32, int, int) {
	b.p.renderMu.Lock()
	defer b.p.renderMu.Unlock()
	if backend := b.p.activeBackendLocked(); backend != nil {
		return backend.PickRect(x0, y0, x1, y1)
	}
	if b.p.fb == nil || b.p.fb.Width <= 0 || b.p.fb.Height <= 0 {
		return nil, 0, 0
	}
	cx0 := max(0, min(x0, x1))
	cy0 := max(0, min(y0, y1))
	cx1 := min(b.p.fb.Width-1, max(x0, x1))
	cy1 := min(b.p.fb.Height-1, max(y0, y1))
	if cx1 < cx0 || cy1 < cy0 {
		return nil, 0, 0
	}
	rw := cx1 - cx0 + 1
	rh := cy1 - cy0 + 1
	out := make([]uint32, rw*rh)
	for dy := 0; dy < rh; dy++ {
		for dx := 0; dx < rw; dx++ {
			cid, pid := b.p.fb.PickAt(cx0+dx, cy0+dy)
			if cid != 0 {
				out[dy*rw+dx] = pick.EncodePickID(cid, pid)
			}
		}
	}
	return out, rw, rh
}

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
	activeBackend := p.activeBackendLocked()
	useSSAA := activeBackend == nil || isBackendFallback(activeBackend)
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
	if activeBackend != nil {
		activeBackend.SetViewportShadingMode(p.ctrl.ViewportShading)
		if img, err := activeBackend.Render(p.vkImg, sc, opts, sceneVer); err == nil {
			p.vkImg = img
			outImg = img
		} else {
			_ = p.closeBackendLocked()
			p.ctrl.RenderBackendLabel = defaultSWRastLabel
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
	selComp, selHW := p.ctrl.GetSelection()
	if axis, gizmo := pick.IsGizmoComp(compID); gizmo && selComp > 0 {
		p.ctrl.SetActiveGizmoAxis(axis)
		p.ctrl.RebuildScene()
		return true, axis
	}
	if compID != 0 {
		p.ctrl.SetActiveGizmoAxis(-1)
		p.ctrl.SetSelection(compID, "", true)
		return false, -1
	}
	if selComp != 0 || selHW != "" {
		p.ctrl.SetActiveGizmoAxis(-1)
		p.ctrl.SetSelection(0, "", true)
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
// projected 2D screen bounding boxes fall inside the marquee rectangle via humanaudit.
func (p *ViewportPanel) PickMarqueeMulti(
	x0f, y0f, x1f, y1f float32,
	physW, physH int,
	cam camera.State,
) (compIDs []uint32, hwIDs []string, latencyMs float64) {
	if p.ctrl == nil || physW < 2 || physH < 2 {
		return nil, nil, 0
	}
	t0 := time.Now()
	bounds, ok := humanaudit.NormalizeMarqueeBounds(x0f, y0f, x1f, y1f, physW, physH)
	if !ok {
		return nil, nil, 0
	}
	bboxes := p.ProjectComponentScreenBBoxes(physW, physH, cam)
	compIDs, hwIDs = humanaudit.MarqueePick(viewportPickBuffer{p: p}, bounds, bboxes)
	return compIDs, hwIDs, float64(time.Since(t0).Microseconds()) / 1000.0
}

// ProjectComponentScreenBBoxes projects every fuselage, wing, and hardware item
// into 2D screen-space bounding boxes via humanaudit.ProjectScreenBBoxes.
func (p *ViewportPanel) ProjectComponentScreenBBoxes(physW, physH int, cam camera.State) []ScreenBBox {
	if p.ctrl == nil || physW < 2 || physH < 2 {
		return nil
	}
	cur := p.ctrl.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)
	entities := make([]humanaudit.EntityMeta, 0, nFus+len(cur.Geometry.Wings))
	for i, f := range cur.Geometry.Fuselages {
		cid := uint32(i + 1)
		orig, _ := p.compOriginByID(cid)
		entities = append(entities, humanaudit.EntityMeta{
			CompID: cid,
			ID:     f.ID,
			Kind:   "fuselage",
			Origin: orig,
		})
	}
	for i, w := range cur.Geometry.Wings {
		cid := uint32(nFus + i + 1)
		orig, _ := p.compOriginByID(cid)
		entities = append(entities, humanaudit.EntityMeta{
			CompID: cid,
			ID:     w.ID,
			Kind:   "wing",
			Origin: orig,
		})
	}
	if _, hw := p.ctrl.ModelAndHardwareSnapshot(); hw != nil {
		for _, it := range hw.Items {
			entities = append(entities, humanaudit.EntityMeta{
				CompID: 0,
				ID:     it.ID,
				Kind:   "hardware",
				Origin: it.PositionCAD,
			})
		}
	}
	var primary *scene.MeshBuffer
	if sc := p.ctrl.Scene(); sc != nil {
		primary = sc.Primary
	}
	return humanaudit.ProjectScreenBBoxes(primary, entities, physW, physH, cam)
}

// ApplyMarqueeSelection commits a PickMarquee result to controller selection state.
func (p *ViewportPanel) ApplyMarqueeSelection(compID uint32, hwID string) bool {
	if compID != 0 {
		p.ctrl.SetSelection(compID, "", true)
		return true
	}
	if hwID != "" {
		p.ctrl.SetSelection(0, hwID, true)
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
	compID, hwID = p.ctrl.GetSelection()
	return selected, compID, hwID, latencyMs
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
		gizmoScaleM = math.Max(0.55, math.Min(2.0, p.ctrl.Camera.Distance*0.10))
	}

	p.ctrl.SetActiveGizmoAxis(axis)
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
	p.ctrl.SetActiveGizmoAxis(-1)
	p.ctrl.RebuildScene()

	if afterPos, hasAfter := p.selectedCompOrigin(); hasBefore && hasAfter {
		worldDispM = afterPos.Sub(beforePos).Norm()
	}
	return deltaM, worldDispM, gizmoScaleM
}

// ProjectComponentScreenPos projects a 1-based component ID's world centroid to
// physical viewport pixel coordinates via humanaudit.ProjectWorldPoint.
func (p *ViewportPanel) ProjectComponentScreenPos(compID uint32, physW, physH int) (int, int, bool) {
	pt, ok := p.compOriginByID(compID)
	if !ok {
		return 0, 0, false
	}
	return humanaudit.ProjectWorldPoint(pt, physW, physH, p.ctrl.Camera)
}

func (p *ViewportPanel) ensurePickBuffer(physW, physH int) {
	p.renderMu.Lock()
	backend := p.activeBackendLocked()
	need := (backend == nil && p.fb == nil) || (backend != nil && p.vkImg == nil) || p.lastW != physW || p.lastH != physH
	p.renderMu.Unlock()
	if need {
		_, _, _ = p.RenderFrame(physW, physH, true)
	}
}

func (p *ViewportPanel) selectedCompOrigin() (math3d.Vec3, bool) {
	return p.compOriginByID(p.ctrl.SelectedComp)
}

// FindPickablePixel locates a physical pixel on a rendered aircraft component
// (preferring wings over fuselages) via humanaudit.FindPickablePixel.
func (p *ViewportPanel) FindPickablePixel(physW, physH int) (int, int, uint32) {
	p.ensurePickBuffer(physW, physH)
	cur := p.ctrl.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)

	preferred := make([]uint32, 0, len(cur.Geometry.Wings))
	origins := make(map[uint32]math3d.Vec3, nFus+len(cur.Geometry.Wings))
	for i := range cur.Geometry.Wings {
		cid := uint32(nFus + i + 1)
		preferred = append(preferred, cid)
		if pt, ok := p.compOriginByID(cid); ok {
			origins[cid] = pt
		}
	}
	for i := range cur.Geometry.Fuselages {
		cid := uint32(i + 1)
		if pt, ok := p.compOriginByID(cid); ok {
			origins[cid] = pt
		}
	}
	return humanaudit.FindPickablePixel(viewportPickBuffer{p: p}, physW, physH, preferred, p.ctrl.Camera, origins)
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
