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
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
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
	"github.com/cinderflaer/aperture/pkg/hardware"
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
		"loop_editor":        NewLoopEditorPanel(ctrl),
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

	// Floating Flyout-style over-viewport HUD controls (retained widget state)
	hudSelect      widget.Clickable
	hudAddPart     widget.Clickable
	hudAddHardware widget.Clickable
	hudLoop2D      widget.Clickable
	hudUndo        widget.Clickable
	hudRedo        widget.Clickable
	hudMirror      widget.Clickable
	hudSnap        widget.Clickable
	hudWire        widget.Clickable
	hudXRay        widget.Clickable
	hudFit         widget.Clickable
	hudCp          widget.Clickable
	hudRCS         widget.Clickable
	addMenuOpen    bool
	addPartClicks  [4]widget.Clickable
	hwMenuOpen     bool
	hwCatTab       int
	hwCatClicks    [5]widget.Clickable
	hwMenuList     widget.List
	hwItemClicks   map[string]*widget.Clickable
}

// SetAddMenuOpen opens or closes the floating + Add Part popover (used by tests & UI).
func (p *ViewportPanel) SetAddMenuOpen(open bool) {
	p.addMenuOpen = open
	if open {
		p.hwMenuOpen = false
	}
}

// SetHardwareMenuOpen opens or closes the floating + Hardware picker popover.
func (p *ViewportPanel) SetHardwareMenuOpen(open bool) {
	p.hwMenuOpen = open
	if open {
		p.addMenuOpen = false
	}
}

func (p *ViewportPanel) hwItemClick(id string) *widget.Clickable {
	if p.hwItemClicks == nil {
		p.hwItemClicks = make(map[string]*widget.Clickable)
	}
	c, ok := p.hwItemClicks[id]
	if !ok {
		c = &widget.Clickable{}
		p.hwItemClicks[id] = c
	}
	return c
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

	// Overlay sleek Flyout-inspired floating HUD clusters in 3D modeling mode
	if p.ctrl.ActiveWorkspace() == app.WorkspaceModel && physW >= 520 && physH >= 240 {
		p.layoutFloatingHUD(gtx, th, physW, physH)
	}
	return layout.Dimensions{Size: image.Pt(physW, physH)}
}

func (p *ViewportPanel) layoutFloatingHUD(gtx layout.Context, th *theme.Theme, physW, physH int) {
	c := p.ctrl
	magenta := color.NRGBA{R: 0xE8, G: 0x79, B: 0xF9, A: 0xFF}

	// 1. Top-Center station indicator when 2D Cross-Section Loop Editor is active
	if c.ShowLoopEditor {
		cur := c.Store.Snapshot()
		if fIdx := c.ActiveFuselageIndex(cur); fIdx >= 0 && len(cur.Geometry.Fuselages[fIdx].Sections) > 0 {
			f := cur.Geometry.Fuselages[fIdx]
			sIdx := clampInt(c.ActiveStation, 0, len(f.Sections)-1)
			sec := f.Sections[sIdx]
			msg := fmt.Sprintf("Editing station: %d / %d  (X=%.2fm)", sIdx+1, len(f.Sections), sec.StationX)
			macro := op.Record(gtx.Ops)
			tgtx := gtx
			tgtx.Constraints.Min = image.Point{}
			tgtx.Constraints.Max = image.Pt(physW-32, gtx.Dp(unit.Dp(36)))
			dims := components.FloatingHUDPlate(tgtx, th, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, msg)
					lbl.TextSize = unit.Sp(12.5)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				})
			})
			call := macro.Stop()
			off := op.Offset(image.Pt((physW-dims.Size.X)/2, gtx.Dp(unit.Dp(12)))).Push(gtx.Ops)
			call.Add(gtx.Ops)
			off.Pop()
		}
	}

	marginBottom := gtx.Dp(unit.Dp(14))
	marginRight := gtx.Dp(unit.Dp(14))

	// 2. Bottom-Center Floating Action Pill: Select | + Add Part | + Hardware | Loop 2D | Undo | Redo
	centerMacro := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	cgtx.Constraints.Max = image.Pt(physW-24, gtx.Dp(unit.Dp(48)))
	centerDims := components.FloatingHUDPlate(cgtx, th, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.HUDActionButton(gtx, th, &p.hudSelect, "Select", c.ActiveTool == "" || c.ActiveTool == "select", color.NRGBA{}, func() {
					c.ActiveTool = "select"
					p.addMenuOpen = false
					p.hwMenuOpen = false
					c.MarkDirty(app.DirtyLayout)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.HUDActionButton(gtx, th, &p.hudAddPart, "+ Add Part", p.addMenuOpen, color.NRGBA{}, func() {
						p.addMenuOpen = !p.addMenuOpen
						if p.addMenuOpen {
							p.hwMenuOpen = false
						}
						c.MarkDirty(app.DirtyLayout)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.HUDActionButton(gtx, th, &p.hudAddHardware, "+ Hardware", p.hwMenuOpen, color.NRGBA{}, func() {
						p.hwMenuOpen = !p.hwMenuOpen
						if p.hwMenuOpen {
							p.addMenuOpen = false
						}
						c.MarkDirty(app.DirtyLayout)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.HUDActionButton(gtx, th, &p.hudLoop2D, "Loop 2D", c.ShowLoopEditor, magenta, func() {
						p.addMenuOpen = false
						p.hwMenuOpen = false
						c.ToggleLoopEditor()
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolSep(gtx, th)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.HUDActionButton(gtx, th, &p.hudUndo, "Undo", false, color.NRGBA{}, func() {
					if err := c.Undo(); err == nil {
						c.LogConsole("EDIT", "Undo applied")
					}
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.HUDActionButton(gtx, th, &p.hudRedo, "Redo", false, color.NRGBA{}, func() {
						if err := c.Redo(); err == nil {
							c.LogConsole("EDIT", "Redo applied")
						}
					})
				})
			}),
		)
	})
	centerCall := centerMacro.Stop()

	// 3. Bottom-Right Floating Mode & Snapping Strip: Mirror | Snap | Wire | X-Ray | Fit | Cp | RCS
	rightMacro := op.Record(gtx.Ops)
	rgtx := gtx
	rgtx.Constraints.Min = image.Point{}
	rgtx.Constraints.Max = image.Pt(physW-24, gtx.Dp(unit.Dp(48)))
	rightDims := components.FloatingHUDPlate(rgtx, th, func(gtx layout.Context) layout.Dimensions {
		isWire := c.Shading == swrast.ShadingWireframeHLR
		isXRay := c.Shading == swrast.ShadingXRay
		isCp := c.Shading == swrast.ShadingColormap && !c.ShowRCSOverlay
		isRCS := c.Shading == swrast.ShadingColormap && c.ShowRCSOverlay
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.HUDActionButton(gtx, th, &p.hudMirror, "Mirror", c.MirrorMode, color.NRGBA{}, func() {
					c.MirrorMode = !c.MirrorMode
					c.MarkDirty(app.DirtyLayout)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.HUDActionButton(gtx, th, &p.hudSnap, "Snap", c.SnapMode, color.NRGBA{}, func() {
						c.SnapMode = !c.SnapMode
						c.MarkDirty(app.DirtyLayout)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolSep(gtx, th)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.HUDActionButton(gtx, th, &p.hudWire, "Wire", isWire, color.NRGBA{}, func() {
					c.ShowRCSOverlay = false
					if isWire {
						c.Shading = swrast.ShadingMatte
					} else {
						c.Shading = swrast.ShadingWireframeHLR
					}
					c.RebuildScene()
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.HUDActionButton(gtx, th, &p.hudXRay, "X-Ray", isXRay, color.NRGBA{}, func() {
						c.ShowRCSOverlay = false
						if isXRay {
							c.Shading = swrast.ShadingMatte
						} else {
							c.Shading = swrast.ShadingXRay
						}
						c.RebuildScene()
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.HUDActionButton(gtx, th, &p.hudFit, "Fit", false, color.NRGBA{}, func() {
						if sc := c.Scene(); sc != nil && sc.Primary != nil {
							c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
							c.MarkDirty(app.DirtyCamera)
						}
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.HUDActionButton(gtx, th, &p.hudCp, "Cp", isCp, color.NRGBA{}, func() {
						c.ShowRCSOverlay = false
						if isCp {
							c.Shading = swrast.ShadingMatte
						} else {
							c.Colormap = "coolwarm"
							c.Shading = swrast.ShadingColormap
						}
						c.RebuildScene()
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.HUDActionButton(gtx, th, &p.hudRCS, "RCS", isRCS, color.NRGBA{}, func() {
						if isRCS {
							c.ShowRCSOverlay = false
							c.Shading = swrast.ShadingMatte
						} else {
							c.ShowRCSOverlay = true
							c.Colormap = "turbo"
							c.Shading = swrast.ShadingColormap
						}
						c.RebuildScene()
					})
				})
			}),
		)
	})
	rightCall := rightMacro.Stop()

	// Position Bottom-Right strip and Bottom-Center pill without ever overlapping
	rightX := max(marginRight, physW-rightDims.Size.X-marginRight)
	rightY := max(8, physH-rightDims.Size.Y-marginBottom)
	centerX := (physW - centerDims.Size.X) / 2
	if centerX+centerDims.Size.X+gtx.Dp(unit.Dp(10)) > rightX {
		centerX = max(marginRight, rightX-centerDims.Size.X-gtx.Dp(unit.Dp(10)))
	}
	centerY := max(8, physH-centerDims.Size.Y-marginBottom)

	cOff := op.Offset(image.Pt(centerX, centerY)).Push(gtx.Ops)
	centerCall.Add(gtx.Ops)
	cOff.Pop()

	rOff := op.Offset(image.Pt(rightX, rightY)).Push(gtx.Ops)
	rightCall.Add(gtx.Ops)
	rOff.Pop()

	// 4. Upward-opening "+ Add Part" Airframe Geometry Popover above Bottom-Center pill
	if p.addMenuOpen {
		items := []components.MenuItem{
			{Label: "AIRFRAME GEOMETRY", IsHeader: true},
			{
				Label: "Fuselage / Body",
				Click: &p.addPartClicks[0],
				OnClick: func() {
					c.AddFuselagePrimitive()
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label: "Wing / Surface",
				Click: &p.addPartClicks[1],
				OnClick: func() {
					c.AddWingPrimitive("main_wing", "Wing", 4.2, 2.4, 1.0, 0.35, 0.05, c.MirrorMode, math3d.Vec3{X: 6.0, Y: 0.6, Z: 0.0})
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label: "Canopy / Cockpit",
				Click: &p.addPartClicks[2],
				OnClick: func() {
					if _, err := c.AddHardwareFromCatalog("aces_ii_cockpit"); err == nil {
						if c.Shading == swrast.ShadingMatte {
							c.Shading = swrast.ShadingXRay
						}
						c.RebuildScene()
					}
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
		}
		popMacro := op.Record(gtx.Ops)
		pgtx := gtx
		pgtx.Constraints.Min = image.Point{}
		pgtx.Constraints.Max = image.Pt(physW, physH)
		popDims := components.MenuDropdown(pgtx, th, 224, items)
		popCall := popMacro.Stop()
		popX := clampInt(centerX+gtx.Dp(unit.Dp(62)), 8, max(8, physW-popDims.Size.X-8))
		popY := max(8, centerY-popDims.Size.Y-gtx.Dp(unit.Dp(6)))
		pOff := op.Offset(image.Pt(popX, popY)).Push(gtx.Ops)
		popCall.Add(gtx.Ops)
		pOff.Pop()
	}

	// 5. Upward-opening "+ Hardware" Dedicated Hardware & Systems Picker
	if p.hwMenuOpen {
		p.layoutHardwarePickerPopover(gtx, th, physW, physH, centerX, centerY)
	}
}

func (p *ViewportPanel) layoutHardwarePickerPopover(gtx layout.Context, th *theme.Theme, physW, physH, centerX, centerY int) {
	c := p.ctrl
	p.hwMenuList.Axis = layout.Vertical

	hwGroups := []struct {
		tab  string
		cats []hardware.Category
	}{
		{"Engines", []hardware.Category{hardware.CategoryEngine, hardware.CategoryInletNozzle}},
		{"Avionics", []hardware.Category{hardware.CategoryAvionics}},
		{"Fuel", []hardware.Category{hardware.CategoryFuel}},
		{"Cockpit", []hardware.Category{hardware.CategoryCockpit, hardware.CategoryGear}},
		{"Weapons", []hardware.Category{hardware.CategoryWeapons}},
	}
	if p.hwCatTab < 0 || p.hwCatTab >= len(hwGroups) {
		p.hwCatTab = 0
	}

	var entries []hardware.CatalogEntry
	for _, e := range hardware.Catalog() {
		for _, cat := range hwGroups[p.hwCatTab].cats {
			if e.Category == cat {
				entries = append(entries, e)
				break
			}
		}
	}

	popW := min(gtx.Dp(unit.Dp(420)), physW-16)
	popMaxH := min(gtx.Dp(unit.Dp(360)), max(gtx.Dp(unit.Dp(180)), centerY-gtx.Dp(unit.Dp(20))))

	popMacro := op.Record(gtx.Ops)
	pgtx := gtx
	pgtx.Constraints.Min = image.Pt(popW, 0)
	pgtx.Constraints.Max = image.Pt(popW, popMaxH)

	tabLabels := make([]string, len(hwGroups))
	for i, g := range hwGroups {
		tabLabels[i] = g.tab
	}

	dims := layout.Flex{Axis: layout.Vertical}.Layout(pgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Hardware & Systems Picker", nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControlFull(gtx, th, tabLabels, p.hwCatTab, p.hwCatClicks[:], func(idx int) {
					p.hwCatTab = idx
					c.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(popW, 1)
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
			return layout.Dimensions{Size: sz}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return p.hwMenuList.Layout(gtx, len(entries), func(gtx layout.Context, idx int) layout.Dimensions {
					ent := entries[idx]
					clk := p.hwItemClick(ent.ID)
					for clk.Clicked(gtx) {
						if _, err := c.AddHardwareFromCatalog(ent.ID); err == nil {
							if ent.Mount == hardware.MountInternal && c.Shading == swrast.ShadingMatte {
								c.ShowRCSOverlay = false
								c.Shading = swrast.ShadingXRay
							}
							c.RebuildScene()
							c.LogConsole("HW", "Added hardware %s", ent.Name)
						}
						p.hwMenuOpen = false
						c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
					}
					rowH := gtx.Dp(unit.Dp(36))
					return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						rect := image.Rect(0, 0, popW, rowH)
						if clk.Hovered() {
							paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
						} else if idx%2 == 1 {
							paint.FillShape(gtx.Ops, th.Pal.BgRowAlt, clip.Rect(rect).Op())
						}
						if idx < len(entries)-1 {
							paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, rowH-1), Max: image.Pt(popW, rowH)}.Op())
						}

						spec := fmt.Sprintf("%.0f kg · %.1fm", ent.DryMassKg, ent.LengthM)
						if ent.ThrustSLkN > 0 {
							spec = fmt.Sprintf("%.0f kN · %.0f kg", ent.ThrustSLkN, ent.DryMassKg)
						} else if ent.FuelCapacityKg > 0 {
							spec = fmt.Sprintf("%.0f kg fuel · %.1fm", ent.FuelCapacityKg, ent.LengthM)
						}

						rgtx := gtx
						rgtx.Constraints = layout.Exact(rect.Max)
						layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
							return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body2(th.Mat, ent.Name)
										lbl.TextSize = unit.Sp(13)
										lbl.MaxLines = 1
										lbl.Color = th.Pal.TextPrimary
										return lbl.Layout(gtx)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Inset{Left: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											lbl := material.Body2(th.Mat, spec)
											lbl.TextSize = unit.Sp(12)
											lbl.MaxLines = 1
											lbl.Color = th.Pal.TextSecondary
											return lbl.Layout(gtx)
										})
									}),
								)
							})
						})
						return layout.Dimensions{Size: rect.Max}
					})
				})
			})
		}),
	)
	popCall := popMacro.Stop()

	box := image.Rect(0, 0, popW, dims.Size.Y)
	popX := clampInt(centerX+gtx.Dp(unit.Dp(140)), 8, max(8, physW-popW-8))
	popY := max(8, centerY-dims.Size.Y-gtx.Dp(unit.Dp(6)))
	pOff := op.Offset(image.Pt(popX, popY)).Push(gtx.Ops)
	paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(box).Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(box).Path(), Width: 1}.Op())
	popCall.Add(gtx.Ops)
	pOff.Pop()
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
		return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, label+": "+value)
					lbl.TextSize = unit.Sp(12.5)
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
		return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, title)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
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
			lbl.TextSize = unit.Sp(12.5)
			lbl.Color = th.Pal.TextPrimary
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(3), Bottom: unit.Dp(2)}.Layout(gtx, lbl.Layout)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
