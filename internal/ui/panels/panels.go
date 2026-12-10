// Package panels implements all interactive engineering workbench panels for
// Aperture's 5 modern workspaces (Model, Analyze, Fly, Optimize, Export).
package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/dock"
	"github.com/cinderflaer/aperture/internal/ui/schema"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/gpuvk"
	"github.com/cinderflaer/aperture/pkg/render/pick"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

// SchemaConsumer is implemented by schema-driven IDE dock panels so live
// schema reloads propagate cleanly without rebuilding the registry.
type SchemaConsumer interface {
	SetSchema(sc *schema.UISchema)
}

// SetRegistrySchema pushes a freshly loaded or reloaded UISchema to all panels
// in the registry that implement SchemaConsumer.
func SetRegistrySchema(reg map[dock.PanelID]dock.Panel, sc *schema.UISchema) {
	if sc == nil {
		return
	}
	for _, p := range reg {
		if scPanel, ok := p.(SchemaConsumer); ok {
			scPanel.SetSchema(sc)
		}
	}
}

// NewRegistry builds all workbench panels wired to ctrl.
func NewRegistry(ctrl *app.Controller) map[dock.PanelID]dock.Panel {
	defSchema, _ := schema.LoadDefault()
	return map[dock.PanelID]dock.Panel{
		"viewport":           newViewportPanel(ctrl),
		"component_tree":     &ComponentTreePanel{ctrl: ctrl},
		"property_inspector": &PropertyInspectorPanel{ctrl: ctrl},
		"ide_explorer":       NewIDEExplorerPanel(ctrl, defSchema),
		"ide_structure":      NewIDEStructurePanel(ctrl),
		"ide_propgrid":       NewIDEPropertyGridPanel(ctrl, defSchema),
		"ide_utility":        NewIDEUtilityPanel(ctrl),
		"aero_deck":          &AeroDeckPanel{ctrl: ctrl},
		"aero_polars":        &AeroPolarPanel{ctrl: ctrl},
		"prop_schematic":     &PropSchematicPanel{ctrl: ctrl},
		"struct_vn":          &StructVnPanel{ctrl: ctrl},
		"flight_pfd":         &FlightPFDPanel{ctrl: ctrl},
		"fcs_graph":          &FCSGraphPanel{ctrl: ctrl},
		"flight_telemetry":   &TelemetryStripPanel{ctrl: ctrl},
		"flight_splane":      &SPlanePanel{ctrl: ctrl},
		"blueprint_sheet":    &BlueprintSheetPanel{ctrl: ctrl, zoom: 1.0, showOML: true, showDims: true, showChrome: true, showStruct: true},
		"blueprint_dfm":      &BlueprintDFMPanel{ctrl: ctrl},
		"plm_requirements":   &PLMRequirementsPanel{ctrl: ctrl},
		"mcp_review":         &MCPReviewPanel{ctrl: ctrl},
		"radar_rcs_polar":    &RadarRCSPolarPanel{ctrl: ctrl},
		"radar_bvr_audit":    &RadarBVRAuditPanel{ctrl: ctrl},
		"evo_studio":         &EvoStudioPanel{ctrl: ctrl},
	}
}

type viewportCacheKey struct {
	sceneVersion   uint64
	camera         camera.State
	shading        swrast.ShadingMode
	colormap       string
	showMachCone   bool
	showRCSOverlay bool
	sliceActive    bool
	sliceX         float32
	physW          int
	physH          int
	darkTheme      bool
	ssaa2x         bool
	fxaa           bool
}

// ViewportPanel renders the physical-pixel 1:1 pure, unobstructed 3D CAD/CAE
// viewport using hardware Vulkan 4x MSAA (gpuvk) as primary backend with
// automatic fallback to cached software rasterization (swrast). All viewport
// controls live in the docked top tool ribbon and bottom status bar.
type ViewportPanel struct {
	ctrl       *app.Controller
	renderMu   sync.Mutex
	vk         *gpuvk.Renderer
	vkTried    bool
	vkImg      *image.RGBA
	fb         *swrast.Framebuffer
	cacheValid bool
	cacheKey   viewportCacheKey
	cachedOp   paint.ImageOp
	lastAspect float64
	lastW      int
	lastH      int

	dragging      bool
	panMode       bool
	pressOnEmpty  bool
	dragMovedPx   float64
	pressPos      f32.Point
	marqueeActive bool
	marqueeStart  f32.Point
	marqueeEnd    f32.Point
	gizmoAxis       int // -1 = none, 0=X, 1=Y, 2=Z
	gizmoComp       uint32
	gizmoAccumM     float64
	gizmoHasPreview bool
	lastPos         f32.Point
}

// ViewportPointerFilter returns the Gio pointer event filter for the 3D viewport,
// including explicit non-zero ScrollY/ScrollX ranges required for Wayland/X11 wheel zoom.
func ViewportPointerFilter(target event.Tag) pointer.Filter {
	return pointer.Filter{
		Target:  target,
		Kinds:   pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll,
		ScrollY: pointer.ScrollRange{Min: -10000, Max: 10000},
		ScrollX: pointer.ScrollRange{Min: -10000, Max: 10000},
	}
}

// ViewportScrollZoomFactor converts a pointer scroll delta into a smooth clamped
// multiplicative camera zoom factor suitable for both notched wheels and trackpads.
func ViewportScrollZoomFactor(scrollY float32) float64 {
	if scrollY == 0 {
		return 1.0
	}
	f := math.Pow(1.0012, float64(scrollY))
	if f < 0.82 {
		f = 0.82
	}
	if f > 1.22 {
		f = 1.22
	}
	return f
}

// ProjectGizmoAxisDelta projects a 2D mouse pixel delta (dxPx, dyPx) onto the
// screen-space direction of a 3D world axis at origin, returning the 1:1 world-meter
// translation delta (scaled by 0.2 when finePrecision is true).
func ProjectGizmoAxisDelta(cam camera.State, origin math3d.Vec3, axis int, dxPx, dyPx float64, physW, physH int, finePrecision bool) float64 {
	if physW < 1 || physH < 1 || axis < 0 || axis > 2 {
		return 0
	}
	var dir math3d.Vec3
	switch axis {
	case 0:
		dir = math3d.Vec3{X: 1}
	case 1:
		dir = math3d.Vec3{Y: 1}
	case 2:
		dir = math3d.Vec3{Z: 1}
	}
	aspect := float64(physW) / float64(physH)
	vp := cam.ViewProj(aspect)
	halfW, halfH := float64(physW)*0.5, float64(physH)*0.5

	c0x, c0y, _, c0w := vp.TransformPoint(float32(origin.X), float32(origin.Y), float32(origin.Z))
	p1 := origin.Add(dir)
	c1x, c1y, _, c1w := vp.TransformPoint(float32(p1.X), float32(p1.Y), float32(p1.Z))
	if c0w <= 1e-4 || c1w <= 1e-4 {
		return 0
	}
	sx0 := (float64(c0x)/float64(c0w) + 1.0) * halfW
	sy0 := (1.0 - float64(c0y)/float64(c0w)) * halfH
	sx1 := (float64(c1x)/float64(c1w) + 1.0) * halfW
	sy1 := (1.0 - float64(c1y)/float64(c1w)) * halfH

	axSx := sx1 - sx0
	axSy := sy1 - sy0
	axLen := math.Hypot(axSx, axSy)
	if axLen < 1e-4 {
		return 0
	}
	axSx /= axLen
	axSy /= axLen

	projPx := dxPx*axSx + dyPx*axSy
	dist := origin.Sub(cam.Eye()).Norm()
	if dist < 1e-3 {
		dist = cam.Distance
	}
	wpp := cam.WorldPerPixel(physH, dist)
	// True 1:1 cursor-locked movement along the projected unit-meter axis,
	// with a grazing-angle floor (0.25/wpp) to prevent blowup when looking nearly down the axis.
	denom := axLen
	if minDenom := 0.25 / wpp; denom < minDenom {
		denom = minDenom
	}
	deltaM := projPx / denom
	if finePrecision {
		deltaM *= 0.2
	}
	return deltaM
}

// NewViewportPanel constructs a 3D CAD/CAE viewport panel backed by Vulkan 4x MSAA
// with automatic software rasterizer fallback.
func NewViewportPanel(ctrl *app.Controller) *ViewportPanel {
	return newViewportPanel(ctrl)
}

func newViewportPanel(ctrl *app.Controller) *ViewportPanel {
	p := &ViewportPanel{ctrl: ctrl, gizmoAxis: -1}
	p.ensureVulkan()
	return p
}

// Close releases any GPU renderer resources owned by the ViewportPanel.
func (p *ViewportPanel) Close() error {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	if p.vk != nil {
		err := p.vk.Close()
		p.vk = nil
		return err
	}
	return nil
}

func (p *ViewportPanel) ensureVulkan() {
	if p.vkTried {
		return
	}
	p.vkTried = true
	if r, err := gpuvk.New(); err == nil {
		p.vk = r
		if p.ctrl != nil {
			p.ctrl.RenderBackendLabel = r.StatusLabel()
		}
		return
	}
	if p.ctrl != nil && p.ctrl.RenderBackendLabel == "" {
		p.ctrl.RenderBackendLabel = "CPU: swrast (SSAA)"
	}
}

func (p *ViewportPanel) pickAt(x, y int) (uint32, uint32) {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	return p.pickAtLocked(x, y)
}

func (p *ViewportPanel) pickAtLocked(x, y int) (uint32, uint32) {
	if p.vk != nil {
		return p.vk.PickAt(x, y)
	}
	if p.fb != nil {
		return p.fb.PickAt(x, y)
	}
	return 0, 0
}

func (p *ViewportPanel) ID() dock.PanelID { return "viewport" }
func (p *ViewportPanel) Title() string    { return "3D Viewport" }

func (p *ViewportPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.renderMu.Lock()
	p.ensureVulkan()
	p.renderMu.Unlock()
	physW, physH := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	if physW < 8 || physH < 8 {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	p.renderMu.Lock()
	p.lastW, p.lastH = physW, physH
	p.renderMu.Unlock()
	aspect := float64(physW) / float64(physH)
	if p.lastAspect == 0 {
		if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
			p.ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, aspect)
		}
	}
	p.lastAspect = aspect

	area := clip.Rect{Max: image.Pt(physW, physH)}.Push(gtx.Ops)
	event.Op(gtx.Ops, p)
	for {
		ev, ok := gtx.Event(ViewportPointerFilter(p))
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok {
			switch pe.Kind {
			case pointer.Press:
				p.dragging = true
				p.gizmoAxis = -1
				p.gizmoAccumM = 0
				p.pressOnEmpty = false
				p.dragMovedPx = 0
				p.pressPos = pe.Position
				p.marqueeActive = false
				p.panMode = pe.Buttons.Contain(pointer.ButtonSecondary) || pe.Buttons.Contain(pointer.ButtonTertiary)
				p.lastPos = pe.Position
				if !p.panMode {
					if pe.Modifiers.Contain(key.ModShift) {
						p.marqueeActive = true
						p.marqueeStart = pe.Position
						p.marqueeEnd = pe.Position
					} else {
						compID, _ := p.pickAt(int(pe.Position.X), int(pe.Position.Y))
						if axis, isGizmo := pick.IsGizmoComp(compID); isGizmo && p.ctrl.SelectedComp > 0 {
							p.gizmoAxis = axis
							p.gizmoComp = p.ctrl.SelectedComp
							p.gizmoAccumM = 0
							p.gizmoHasPreview = false
							p.ctrl.ActiveGizmoAxis = axis
							p.ctrl.RebuildScene()
						} else if compID != 0 {
							p.ctrl.SelectedComp = compID
							p.ctrl.SelectedHardwareID = ""
							p.ctrl.RebuildScene()
						} else {
							p.pressOnEmpty = true
						}
					}
				}
			case pointer.Drag:
				dxPx := float64(pe.Position.X - p.lastPos.X)
				dyPx := float64(pe.Position.Y - p.lastPos.Y)
				p.dragMovedPx += math.Hypot(dxPx, dyPx)
				if p.marqueeActive {
					p.marqueeEnd = pe.Position
					p.lastPos = pe.Position
					p.ctrl.MarkDirty(app.DirtyCamera)
				} else if p.gizmoAxis >= 0 {
					origin := p.ctrl.Camera.Target
					if sc := p.ctrl.Scene(); sc != nil && sc.Gizmo != nil {
						origin = sc.Gizmo.Origin
					}
					deltaM := ProjectGizmoAxisDelta(
						p.ctrl.Camera,
						origin,
						p.gizmoAxis,
						dxPx, dyPx,
						physW, physH,
						pe.Modifiers.Contain(key.ModShift),
					)
					p.gizmoAccumM += deltaM
					p.lastPos = pe.Position
					p.previewGizmoDrag()
				} else if p.dragging {
					if p.panMode {
						wpp := p.ctrl.Camera.WorldPerPixel(physH, p.ctrl.Camera.Distance)
						p.ctrl.Camera.PanWorld(dxPx*wpp, dyPx*wpp)
					} else {
						const orbitRadPerPx = 0.0042
						p.ctrl.Camera.Orbit(-dxPx*orbitRadPerPx, dyPx*orbitRadPerPx)
					}
					p.lastPos = pe.Position
					p.ctrl.MarkDirty(app.DirtyCamera)
				}
			case pointer.Release:
				if p.marqueeActive {
					p.marqueeEnd = pe.Position
					p.marqueeActive = false
					if math.Abs(float64(p.marqueeEnd.X-p.marqueeStart.X)) > 4 || math.Abs(float64(p.marqueeEnd.Y-p.marqueeStart.Y)) > 4 {
						p.SelectInBox(p.marqueeStart, p.marqueeEnd, physW, physH)
					}
				} else if p.gizmoAxis >= 0 {
					p.finishGizmoDrag(true)
				} else if p.pressOnEmpty && p.dragMovedPx <= 4.0 {
					if p.ctrl.SelectedComp != 0 || p.ctrl.SelectedHardwareID != "" {
						p.ctrl.SelectedComp = 0
						p.ctrl.SelectedHardwareID = ""
						p.ctrl.RebuildScene()
					}
				}
				p.dragging = false
				p.panMode = false
				p.pressOnEmpty = false
				p.ctrl.MarkDirty(app.DirtyCamera)
			case pointer.Cancel:
				if p.gizmoAxis >= 0 {
					p.finishGizmoDrag(false)
				}
				p.dragging = false
				p.panMode = false
				p.pressOnEmpty = false
				p.marqueeActive = false
				p.ctrl.MarkDirty(app.DirtyCamera)
			case pointer.Scroll:
				if pe.Scroll.Y != 0 {
					p.ctrl.Camera.Zoom(ViewportScrollZoomFactor(pe.Scroll.Y))
					p.ctrl.MarkDirty(app.DirtyCamera)
				}
			}
		}
	}

	p.renderMu.Lock()
	interactive := p.dragging || p.gizmoAxis >= 0 || p.ctrl.Animating
	useSSAA := p.vk == nil && !interactive
	useFXAA := p.vk == nil && interactive
	key := viewportCacheKey{
		sceneVersion:   p.ctrl.SceneVersion(),
		camera:         p.ctrl.Camera,
		shading:        p.ctrl.Shading,
		colormap:       p.ctrl.Colormap,
		showMachCone:   p.ctrl.ShowMachCone,
		showRCSOverlay: p.ctrl.ShowRCSOverlay,
		sliceActive:    p.ctrl.SliceActive,
		sliceX:         p.ctrl.SliceX,
		physW:          physW,
		physH:          physH,
		darkTheme:      th.Dark,
		ssaa2x:         useSSAA,
		fxaa:           useFXAA,
	}

	needRender := !p.cacheValid || p.cacheKey != key || (p.vk == nil && p.fb == nil) || (p.vk != nil && p.vkImg == nil)
	if needRender {
		var slicePtr *[4]float32
		if p.ctrl.SliceActive {
			sp := [4]float32{1, 0, 0, -p.ctrl.SliceX}
			slicePtr = &sp
		}
		opts := swrast.Options{
			Width:        physW,
			Height:       physH,
			Camera:       p.ctrl.Camera,
			Shading:      p.ctrl.Shading,
			ColormapName: p.ctrl.Colormap,
			ShowColorbar: p.ctrl.Shading == swrast.ShadingColormap,
			ShowMarkers:  true,
			ShowTriad:    true,
			SlicePlane:   slicePtr,
			DarkTheme:    th.Dark,
			HalfRes:      false,
			SSAA2x:       useSSAA,
			FXAA:         useFXAA,
		}
		var outImg *image.RGBA
		if p.vk != nil {
			if img, err := p.vk.Render(p.vkImg, p.ctrl.Scene(), opts, p.ctrl.SceneVersion()); err == nil {
				p.vkImg = img
				outImg = img
			} else {
				// Graceful runtime fallback to software rasterizer
				_ = p.vk.Close()
				p.vk = nil
				p.ctrl.RenderBackendLabel = "CPU: swrast (SSAA)"
			}
		}
		if outImg == nil {
			if p.fb == nil || p.fb.Width != physW || p.fb.Height != physH {
				p.fb = swrast.NewFramebuffer(physW, physH)
			}
			swrast.Render(p.fb, p.ctrl.Scene(), opts)
			outImg = p.fb.Image
		}
		p.cachedOp = paint.NewImageOp(outImg)
		p.cacheKey = key
		p.cacheValid = true
	}
	cachedOp := p.cachedOp
	p.renderMu.Unlock()

	cachedOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)

	// Draw translucent steel-blue 2D marquee selection box while Shift+Dragging
	if p.marqueeActive {
		x0 := int(math.Round(float64(min(p.marqueeStart.X, p.marqueeEnd.X))))
		y0 := int(math.Round(float64(min(p.marqueeStart.Y, p.marqueeEnd.Y))))
		x1 := int(math.Round(float64(max(p.marqueeStart.X, p.marqueeEnd.X))))
		y1 := int(math.Round(float64(max(p.marqueeStart.Y, p.marqueeEnd.Y))))
		if x0 < 0 {
			x0 = 0
		}
		if y0 < 0 {
			y0 = 0
		}
		if x1 > physW {
			x1 = physW
		}
		if y1 > physH {
			y1 = physH
		}
		if x1 > x0 && y1 > y0 {
			fill := color.NRGBA{R: 59, G: 130, B: 246, A: 45}
			border := color.NRGBA{R: 59, G: 130, B: 246, A: 255}
			paint.FillShape(gtx.Ops, fill, clip.Rect{Min: image.Pt(x0, y0), Max: image.Pt(x1, y1)}.Op())
			paint.FillShape(gtx.Ops, border, clip.Rect{Min: image.Pt(x0, y0), Max: image.Pt(x1, min(y0+1, y1))}.Op())
			paint.FillShape(gtx.Ops, border, clip.Rect{Min: image.Pt(x0, max(y0, y1-1)), Max: image.Pt(x1, y1)}.Op())
			paint.FillShape(gtx.Ops, border, clip.Rect{Min: image.Pt(x0, y0), Max: image.Pt(min(x0+1, x1), y1)}.Op())
			paint.FillShape(gtx.Ops, border, clip.Rect{Min: image.Pt(max(x0, x1-1), y0), Max: image.Pt(x1, y1)}.Op())
		}
	}

	area.Pop()
	return layout.Dimensions{Size: image.Pt(physW, physH)}
}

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
	var bestComp uint32
	bestHits := 0
	for cid, hits := range counts {
		if hits > bestHits || (hits == bestHits && cid < bestComp) {
			bestHits = hits
			bestComp = cid
		}
	}
	if bestComp != 0 {
		p.ctrl.SelectedComp = bestComp
		p.ctrl.SelectedHardwareID = ""
		p.ctrl.RebuildScene()
		return true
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

	cur := p.ctrl.Store.Snapshot()
	for i, f := range cur.Geometry.Fuselages {
		pt := f.OriginCAD
		if len(f.Sections) > 0 {
			mid := f.Sections[len(f.Sections)/2]
			pt = math3d.Vec3{X: mid.StationX, Y: 0, Z: mid.CenterZ}
		}
		if inBox(pt) {
			p.ctrl.SelectedComp = uint32(i + 1)
			p.ctrl.SelectedHardwareID = ""
			p.ctrl.RebuildScene()
			return true
		}
	}
	nFus := len(cur.Geometry.Fuselages)
	for i, w := range cur.Geometry.Wings {
		pt := w.OriginCAD
		if inBox(pt) || (w.Symmetric && inBox(math3d.Vec3{X: pt.X, Y: -pt.Y, Z: pt.Z})) {
			p.ctrl.SelectedComp = uint32(nFus + i + 1)
			p.ctrl.SelectedHardwareID = ""
			p.ctrl.RebuildScene()
			return true
		}
	}
	if hw := p.ctrl.LiveHardware; hw != nil {
		for _, it := range hw.Items {
			if inBox(it.PositionCAD) {
				p.ctrl.SelectedComp = 0
				p.ctrl.SelectedHardwareID = it.ID
				p.ctrl.RebuildScene()
				return true
			}
		}
	}
	return false
}

func (p *ViewportPanel) buildGizmoDragCmd(comp uint32, axis int, deltaM float64) *model.FuncCommand {
	if math.Abs(deltaM) < 1e-9 || axis < 0 || axis > 2 {
		return nil
	}
	cur := p.ctrl.Store.Snapshot()
	sel := int(comp)
	if sel <= 0 {
		return nil
	}
	nFus := len(cur.Geometry.Fuselages)
	axisName := [3]string{"X", "Y", "Z"}[axis]
	if sel <= nFus {
		if axis == 1 {
			// Fuselages are centerline-symmetric; skip no-op Y-axis commits.
			return nil
		}
		fIdx := sel - 1
		return &model.FuncCommand{
			CmdID: fmt.Sprintf("gizmo-fus-%d-%s", fIdx, axisName),
			Desc:  fmt.Sprintf("Move %s %+.2fm along %s", cur.Geometry.Fuselages[fIdx].Name, deltaM, axisName),
			Paths: []string{"geometry.fuselages"},
			DoFn: func(m *model.AircraftModel) error {
				if fIdx < len(m.Geometry.Fuselages) {
					for i := range m.Geometry.Fuselages[fIdx].Sections {
						if axis == 0 {
							m.Geometry.Fuselages[fIdx].Sections[i].StationX += deltaM
						} else if axis == 2 {
							m.Geometry.Fuselages[fIdx].Sections[i].CenterZ += deltaM
						}
					}
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if fIdx < len(m.Geometry.Fuselages) {
					for i := range m.Geometry.Fuselages[fIdx].Sections {
						if axis == 0 {
							m.Geometry.Fuselages[fIdx].Sections[i].StationX -= deltaM
						} else if axis == 2 {
							m.Geometry.Fuselages[fIdx].Sections[i].CenterZ -= deltaM
						}
					}
				}
				return nil
			},
		}
	}
	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return nil
	}
	return &model.FuncCommand{
		CmdID: fmt.Sprintf("gizmo-wing-%d-%s", wIdx, axisName),
		Desc:  fmt.Sprintf("Move %s %+.2fm along %s", cur.Geometry.Wings[wIdx].Name, deltaM, axisName),
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				switch axis {
				case 0:
					m.Geometry.Wings[wIdx].OriginCAD.X += deltaM
				case 1:
					m.Geometry.Wings[wIdx].OriginCAD.Y += deltaM
				case 2:
					m.Geometry.Wings[wIdx].OriginCAD.Z += deltaM
				}
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				switch axis {
				case 0:
					m.Geometry.Wings[wIdx].OriginCAD.X -= deltaM
				case 1:
					m.Geometry.Wings[wIdx].OriginCAD.Y -= deltaM
				case 2:
					m.Geometry.Wings[wIdx].OriginCAD.Z -= deltaM
				}
			}
			return nil
		},
	}
}

func (p *ViewportPanel) applyGizmoDrag(axis int, deltaM float64) {
	if cmd := p.buildGizmoDragCmd(p.ctrl.SelectedComp, axis, deltaM); cmd != nil {
		_ = p.ctrl.CommitEditInteractive(cmd)
	}
}

func (p *ViewportPanel) previewGizmoDrag() {
	if p.gizmoHasPreview {
		_, _ = p.ctrl.Store.Undo()
		p.gizmoHasPreview = false
	}
	cmd := p.buildGizmoDragCmd(p.gizmoComp, p.gizmoAxis, p.gizmoAccumM)
	if cmd == nil {
		return
	}
	if _, _, err := p.ctrl.Store.Commit(cmd); err == nil {
		p.gizmoHasPreview = true
		p.ctrl.RebuildScene()
		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	}
}

func (p *ViewportPanel) finishGizmoDrag(commit bool) {
	axis := p.gizmoAxis
	comp := p.gizmoComp
	totalM := p.gizmoAccumM
	hadPreview := p.gizmoHasPreview

	p.gizmoAxis = -1
	p.gizmoComp = 0
	p.gizmoAccumM = 0
	p.gizmoHasPreview = false
	p.ctrl.ActiveGizmoAxis = -1

	if hadPreview {
		_, _ = p.ctrl.Store.Undo()
	}
	if commit {
		if cmd := p.buildGizmoDragCmd(comp, axis, totalM); cmd != nil {
			_ = p.ctrl.CommitEditInteractive(cmd)
			return
		}
	}
	p.ctrl.RebuildScene()
	p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
}

func toolBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, fn func()) layout.FlexChild {
	return toggleBtn(gtx, th, clk, label, false, fn)
}

func toggleBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, fn func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.ActionButton(gtx, th, clk, label, active, color.NRGBA{}, fn)
		})
	})
}

func accentBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, bg color.NRGBA, fn func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.ActionButton(gtx, th, clk, label, true, bg, fn)
		})
	})
}

func stepperRow(gtx layout.Context, th *theme.Theme, label, value string, decClk, incClk *widget.Clickable, onDec, onInc func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, label+": "+value)
					lbl.TextSize = unit.Sp(10)
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				toolBtn(gtx, th, decClk, "-", onDec),
				toolBtn(gtx, th, incClk, "+", onInc),
			)
		})
	})
}

func sectionHeader(gtx layout.Context, th *theme.Theme, title string) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, title)
			lbl.TextSize = unit.Sp(10)
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		})
	})
}

func textLinesPanel(gtx layout.Context, th *theme.Theme, lines []string) layout.Dimensions {
	children := make([]layout.FlexChild, 0, len(lines))
	for _, line := range lines {
		txt := line
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, txt)
			lbl.TextSize = unit.Sp(11)
			lbl.Color = th.Pal.TextPrimary
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(2), Bottom: unit.Dp(1)}.Layout(gtx, lbl.Layout)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
