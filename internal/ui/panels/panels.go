// Package panels implements all interactive engineering workbench panels for
// Aperture's 5 modern workspaces (Model, Analyze, Fly, Optimize, Export).
package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"strings"
	"sync"
	"time"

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

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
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
		"cockpit_systems":    NewCockpitSystemsPanel(ctrl),
		"fcs_graph":          &FCSGraphPanel{ctrl: ctrl},
		"ironbird_studio":    NewIronBirdBusPanel(ctrl),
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
	sceneVersion    uint64
	camera          camera.State
	shading         swrast.ShadingMode
	viewportShading gpuvk.ViewportShadingMode
	colormap        string
	showMachCone   bool
	showRCSOverlay bool
	sliceActive    bool
	sliceX         float32
	focusCompID    uint32
	focusSymCompID uint32
	focusDimQuant  uint16
	physW          int
	physH          int
	darkTheme      bool
	ssaa2x         bool
	fxaa           bool
}

// LiveRTMaxSamples is the progressive accumulation cap for the real-time
// Vulkan Compute path tracer; once reached, frame invalidation stops for zero idle GPU burn.
const LiveRTMaxSamples = 64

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
	lastAspect  float64
	lastW       int
	lastH       int
	lastFlyTime time.Time

	dragging        bool
	panMode         bool
	rightButtonDown bool
	pressOnEmpty    bool
	dragMovedPx     float64
	pressPos        f32.Point
	marqueeActive   bool
	marqueeStart    f32.Point
	marqueeEnd      f32.Point
	gizmoAxis         int // -1 = none, 0..2 = +X/+Y/+Z, 3..5 = XY/XZ/YZ, 6..8 = -X/-Y/-Z
	gizmoHoverAxis    int // -1 = none, 0..2 axes, 3..5 planes, 6..8 neg scale axes
	gizmoComp         uint32
	gizmoHWID         string
	gizmoMode         string // "move" | "scale" | "rotate"
	gizmoAltSymmetric bool   // Alt held during scale drag for symmetric center-scale
	gizmoDragOrigin   math3d.Vec3
	gizmoDragBasis    [3]math3d.Vec3
	gizmoPlaneStart   math3d.Vec3
	gizmoPlaneHasHit  bool
	gizmoAccumM       float64
	gizmoAccumVec     math3d.Vec3
	gizmoHasLastQVal  bool
	gizmoLastQVal     float64
	gizmoHasLastQVec  bool
	gizmoLastQVec     math3d.Vec3
	gizmoPreviewDelta math3d.Vec3
	gizmoHasOrigFus   bool
	gizmoOrigFus      model.FuselageSpec
	gizmoHasOrigWng   bool
	gizmoOrigWing     model.WingSpec
	gizmoHasOrigHW    bool
	gizmoOrigHW       hardware.HardwareItem
	wingNodeDragIdx  int // -1 when idle
	wingNodeOrigWing model.WingSpec
	wingNodeWingIdx  int
	wingNodeCur      wingNodeHandle
	wingNodeStartPos f32.Point
	lastPos          f32.Point

	// Right-click viewport context menu state
	ctxMenuOpen   bool
	ctxMenuPos    image.Point
	ctxMenuOnPart bool
	ctxMenuRect   image.Rectangle
	ctxMenuClicks [10]widget.Clickable

	// Floating Flyout-style over-viewport HUD controls (retained widget state)
	hudMove        widget.Clickable
	hudScale       widget.Clickable
	hudRotate      widget.Clickable
	hudExtrude     widget.Clickable
	hudAddPart     widget.Clickable
	hudAddHardware widget.Clickable
	hudLoop2D      widget.Clickable
	hudUndo        widget.Clickable
	hudRedo        widget.Clickable
	hudMirror      widget.Clickable
	hudSnap        widget.Clickable
	hudShaded      widget.Clickable
	hudEdges       widget.Clickable
	hudWire        widget.Clickable
	hudXRay        widget.Clickable
	hudFit         widget.Clickable
	hudCp          widget.Clickable
	hudRCS         widget.Clickable
	hudLiveRT      widget.Clickable
	focusUnfocus   widget.Clickable
	cyclesPresets  [4]widget.Clickable
	cyclesRerender widget.Clickable
	cyclesCancel   widget.Clickable
	cyclesClose    widget.Clickable
	cyclesImgPtr   *image.RGBA
	cyclesImgOp    paint.ImageOp
	addMenuOpen    bool
	addPartClicks  [12]widget.Clickable
	hwMenuOpen     bool
	hwCatTab       int
	hwCatClicks    [6]widget.Clickable
	hwSearchEd     widget.Editor
	hwSearchClear  widget.Clickable
	hwMenuList       widget.List
	hwItemClicks     map[string]*widget.Clickable
	hwSelectedID     string
	hwLastClickID    string
	hwLastClickTime  time.Time
	hwPrev           hwPreview3D

	// Workstation viewport overlays (ViewCube, Section Cut, Gizmo nudge) & split/quad modes.
	ov viewportOverlayWidgets
	ws viewportWorkspaceWidgets
}

// SetAddMenuOpen opens or closes the floating + Add Part popover (used by tests & UI).
func (p *ViewportPanel) SetAddMenuOpen(open bool) {
	p.addMenuOpen = open
	if open {
		p.hwMenuOpen = false
		p.ctxMenuOpen = false
	}
}

// SetHardwareMenuOpen opens or closes the floating + Hardware picker popover.
func (p *ViewportPanel) SetHardwareMenuOpen(open bool) {
	p.hwMenuOpen = open
	if open {
		p.addMenuOpen = false
		p.ctxMenuOpen = false
	} else if p.ctrl != nil {
		p.ctrl.SetTextInputFocused(false)
	}
}

// SetContextMenuOpen opens or closes the 3D viewport right-click context menu
// at the given viewport pixel coordinate (used by pointer events and tests).
func (p *ViewportPanel) SetContextMenuOpen(open bool, pos image.Point, onPart bool) {
	p.ctxMenuOpen = open
	if open {
		p.ctxMenuPos = pos
		p.ctxMenuOnPart = onPart
		p.addMenuOpen = false
		p.hwMenuOpen = false
		if p.ctrl != nil {
			p.ctrl.SetTextInputFocused(false)
			p.ctrl.MarkDirty(app.DirtyLayout)
		}
	} else if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// ContextMenuOpen reports whether the viewport right-click context menu is open.
func (p *ViewportPanel) ContextMenuOpen() bool {
	return p.ctxMenuOpen
}

// ContextMenuState returns the current right-click menu state for tests.
func (p *ViewportPanel) ContextMenuState() (open bool, pos image.Point, onPart bool, rect image.Rectangle) {
	return p.ctxMenuOpen, p.ctxMenuPos, p.ctxMenuOnPart, p.ctxMenuRect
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
		Kinds:   pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll | pointer.Move | pointer.Leave,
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
	if axis < 0 || axis > 2 {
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
	return projectGizmoDirDelta(cam, origin, dir, dxPx, dyPx, physW, physH, finePrecision)
}

func projectGizmoDirDelta(cam camera.State, origin, dir math3d.Vec3, dxPx, dyPx float64, physW, physH int, finePrecision bool) float64 {
	if physW < 1 || physH < 1 {
		return 0
	}
	if n := dir.Norm(); n > 1e-9 {
		dir = dir.Scale(1.0 / n)
	} else {
		return 0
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

// HitTestGizmo2D performs a 2D screen-space hit test against the projected X, Y, Z
// gizmo axis shafts and circular tip badges within a generous 20px tolerance.
func HitTestGizmo2D(g *scene.GizmoState, cam camera.State, pos f32.Point, physW, physH int) (int, bool) {
	if g == nil || !g.Visible || physW < 2 || physH < 2 {
		return -1, false
	}
	axisLen := g.Scale
	if axisLen <= 0 {
		axisLen = clampF64(cam.Distance*0.13, 0.75, 2.6)
	}
	aspect := float64(physW) / float64(physH)
	vp := cam.ViewProj(aspect)
	halfW, halfH := float64(physW)*0.5, float64(physH)*0.5

	c0x, c0y, _, c0w := vp.TransformPoint(float32(g.Origin.X), float32(g.Origin.Y), float32(g.Origin.Z))
	if c0w <= 1e-4 {
		return -1, false
	}
	ox := (float64(c0x)/float64(c0w) + 1.0) * halfW
	oy := (1.0 - float64(c0y)/float64(c0w)) * halfH

	px, py := float64(pos.X), float64(pos.Y)
	const hitRadiusPx = 20.0
	dirs := [3]math3d.Vec3{
		{X: 1, Y: 0, Z: 0},
		{X: 0, Y: 1, Z: 0},
		{X: 0, Y: 0, Z: 1},
	}

	bestAxis := -1
	bestDist := hitRadiusPx + 1.0
	for i, dir := range dirs {
		tip := g.Origin.Add(dir.Scale(axisLen))
		c1x, c1y, _, c1w := vp.TransformPoint(float32(tip.X), float32(tip.Y), float32(tip.Z))
		if c1w <= 1e-4 {
			continue
		}
		tx := (float64(c1x)/float64(c1w) + 1.0) * halfW
		ty := (1.0 - float64(c1y)/float64(c1w)) * halfH

		ex, ey := tx, ty
		if segLen := math.Hypot(tx-ox, ty-oy); segLen > 10.0 {
			ex = tx + ((tx-ox)/segLen)*28.0
			ey = ty + ((ty-oy)/segLen)*28.0
		}
		dist := pointToSegDist2D(px, py, ox, oy, ex, ey)
		if dist <= hitRadiusPx && (bestAxis < 0 || dist < bestDist) {
			bestAxis = i
			bestDist = dist
		}
	}
	if bestAxis < 0 {
		return -1, false
	}
	return bestAxis, true
}

// SelectPickedComponent selects a picked 3D component ID, routing hardware items
// (ComponentID >= 1000) to SelectedHardwareID with SelectedComp=0 so their 3D
// gizmo and Hardware Inspector open immediately.
func (p *ViewportPanel) SelectPickedComponent(compID uint32) {
	if p.ctrl == nil || compID == 0 {
		return
	}
	if hwID := p.ctrl.ResolveHardwareIDByCompID(compID); hwID != "" {
		p.ctrl.SelectedComp = 0
		p.ctrl.SelectedHardwareID = hwID
	} else {
		p.ctrl.SelectedComp = compID
		p.ctrl.SelectedHardwareID = ""
	}
	p.ctrl.RebuildScene()
}

// NewViewportPanel constructs a 3D CAD/CAE viewport panel backed by Vulkan 4x MSAA
// with automatic software rasterizer fallback.
func NewViewportPanel(ctrl *app.Controller) *ViewportPanel {
	return newViewportPanel(ctrl)
}

func newViewportPanel(ctrl *app.Controller) *ViewportPanel {
	p := &ViewportPanel{ctrl: ctrl, gizmoAxis: -1, gizmoHoverAxis: -1, wingNodeDragIdx: -1}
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
			p.ctrl.RenderBackendLabel = p.ctrl.FormatRenderBackendLabel(r.StatusLabel())
		}
		return
	}
	if p.ctrl != nil && p.ctrl.RenderBackendLabel == "" {
		p.ctrl.RenderBackendLabel = p.ctrl.FormatRenderBackendLabel("CPU: swrast (SSAA)")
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

	headerH := 0
	if !p.ctrl.LiveFlyActive && physW >= 320 && physH >= 180 {
		headerH = p.layoutViewportHeaderBar(gtx, th, physW)
		if p.ctrl.ShowFirstRunGuide() && physW >= 420 && physH >= 220 {
			headerH += p.layoutFirstRunGuideBar(gtx, th, physW, headerH)
		}
	}
	bodyH := max(8, physH-headerH)
	bodyOff := op.Offset(image.Pt(0, headerH)).Push(gtx.Ops)
	bodyClip := clip.Rect{Max: image.Pt(physW, bodyH)}.Push(gtx.Ops)
	bodyGtx := gtx
	bodyGtx.Constraints = layout.Exact(image.Pt(physW, bodyH))

	switch p.ctrl.Viewport.LayoutMode {
	case app.ViewModeSplitCockpit:
		p.layoutSplitCockpitWorkspace(bodyGtx, th, physW, bodyH)
	case app.ViewModeQuadCAD:
		p.layoutQuadCADWorkspace(bodyGtx, th, physW, bodyH)
	default:
		p.layoutSingle3DCanvas(bodyGtx, th, physW, bodyH)
	}

	bodyClip.Pop()
	bodyOff.Pop()
	return layout.Dimensions{Size: image.Pt(physW, physH)}
}

func (p *ViewportPanel) layoutSingle3DCanvas(gtx layout.Context, th *theme.Theme, physW, physH int) {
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
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	focusGliding := p.ctrl.StepCameraGlide(now)
	viewCubeGliding := p.ctrl.StepViewportCameraGlide(now)
	liveFlying := p.ctrl.LiveFlyActive
	if liveFlying {
		dt := 1.0 / 60.0
		if !p.lastFlyTime.IsZero() {
			dt = now.Sub(p.lastFlyTime).Seconds()
			if dt < 0.004 {
				dt = 0.004
			} else if dt > 0.05 {
				dt = 0.05
			}
		}
		p.lastFlyTime = now
		p.ctrl.StepLiveFlight(dt)
	} else {
		p.lastFlyTime = time.Time{}
	}

	if p.ctxMenuOpen || p.addMenuOpen || p.hwMenuOpen || p.ctrl.IsCyclesOverlayOpen() || p.ctrl.IsFocusActive() {
		for {
			ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
				if p.ctxMenuOpen || p.addMenuOpen || p.hwMenuOpen || p.ctrl.IsCyclesOverlayOpen() {
					p.ctxMenuOpen = false
					p.addMenuOpen = false
					p.SetHardwareMenuOpen(false)
					p.ctrl.CloseCyclesOverlay()
					p.ctrl.MarkDirty(app.DirtyLayout)
				} else if p.ctrl.UnfocusPart() {
					focusGliding = true
				}
			}
		}
	}
	if !p.ctrl.IsTextInputFocused() && !p.ctrl.IsLockModalOpen() {
		for {
			ev, ok := gtx.Event(key.Filter{Name: "F"})
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok && ke.State == key.Press && ke.Modifiers == 0 {
				if p.ctrl.IsFocusActive() {
					if p.ctrl.UnfocusPart() {
						focusGliding = true
					}
				} else if p.ctrl.SelectedComp > 0 || p.ctrl.SelectedHardwareID != "" {
					if p.ctrl.FocusSelectedPart() {
						focusGliding = true
					}
				} else if sc := p.ctrl.Scene(); sc != nil && sc.Primary != nil {
					p.ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
					p.ctrl.MarkDirty(app.DirtyCamera)
				}
			}
		}
	}
	gizmoDragDirty := false
	for {
		ev, ok := gtx.Event(ViewportPointerFilter(p))
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok {
			switch pe.Kind {
			case pointer.Press:
				clickPt := image.Pt(int(pe.Position.X), int(pe.Position.Y))
				if p.ctxMenuOpen && !clickPt.In(p.ctxMenuRect) {
					p.ctxMenuOpen = false
					p.ctrl.MarkDirty(app.DirtyLayout)
				}
				p.dragging = true
				p.gizmoAxis = -1
				p.gizmoAltSymmetric = false
				p.gizmoAccumM = 0
				p.pressOnEmpty = false
				p.dragMovedPx = 0
				p.pressPos = pe.Position
				p.marqueeActive = false
				p.rightButtonDown = pe.Buttons.Contain(pointer.ButtonSecondary)
				p.panMode = p.rightButtonDown || pe.Buttons.Contain(pointer.ButtonTertiary)
				p.lastPos = pe.Position
				if !p.panMode {
					if pe.Modifiers.Contain(key.ModShift) {
						p.marqueeActive = true
						p.marqueeStart = pe.Position
						p.marqueeEnd = pe.Position
					} else if p.ctrl.Viewport.RulerActive || p.ctrl.ActiveTool == "measure" {
						if pt3, ok := unprojectScreenToPlaneZ(p.ctrl.Camera, pe.Position, physW, physH, p.ctrl.Camera.Target.Z); ok {
							vp := &p.ctrl.Viewport
							vp.RulerActive = true
							if !vp.RulerHasP0 || vp.RulerHasP1 {
								vp.RulerP0 = pt3
								vp.RulerHasP0 = true
								vp.RulerHasP1 = false
							} else {
								vp.RulerP1 = pt3
								vp.RulerHasP1 = true
							}
							p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
						}
					} else if p.ctrl.Viewport.EditWingNodes && p.tryBeginWingNodeDrag(pe.Position, physW, physH) {
						// Wing 3D node drag started
					} else if hit, ok := p.hitTestActiveGizmo(p.ctrl.Camera, pe.Position, physW, physH); ok {
						p.beginGizmoDragAt(hit, pe.Position, physW, physH)
					} else {
						compID, _ := p.pickAt(int(pe.Position.X), int(pe.Position.Y))
						hasSel := p.ctrl.SelectedComp > 0 || p.ctrl.SelectedHardwareID != ""
						if axis, isGizmo := pick.IsGizmoComp(compID); isGizmo && hasSel {
							p.beginGizmoDragAt(axis, pe.Position, physW, physH)
						} else if compID != 0 {
							alreadySelected := p.ctrl.SelectedComp == compID
							p.SelectPickedComponent(compID)
							if cur := p.ctrl.Store.Snapshot(); cur != nil {
								sel := int(compID)
								if sel >= 1 && sel <= len(cur.Geometry.Fuselages) && (alreadySelected || p.ctrl.ShowLoopEditor) {
									p.selectNearestFuselageStationAndVert(sel-1, pe.Position, physW, physH)
								}
							}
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
				} else if p.wingNodeDragIdx >= 0 {
					p.lastPos = pe.Position
					p.previewWingNodeDrag(pe.Position, physW, physH)
				} else if p.gizmoAxis >= gizmoHitPlaneXY && p.gizmoAxis <= gizmoHitPlaneYZ {
					fine := pe.Modifiers.Contain(key.ModShift)
					normal := gizmoPlaneNormal(p.gizmoAxis, p.gizmoDragBasis)
					if hitPt, ok := intersectScreenRayWithPlane(p.ctrl.Camera, pe.Position, physW, physH, p.gizmoDragOrigin, normal); ok {
						if !p.gizmoPlaneHasHit {
							p.gizmoPlaneStart = hitPt
							p.gizmoPlaneHasHit = true
						}
						delta := hitPt.Sub(p.gizmoPlaneStart)
						delta = delta.Sub(normal.Scale(delta.Dot(normal)))
						if fine {
							delta = delta.Scale(0.2)
						}
						p.gizmoAccumVec = delta
					} else {
						axA, axB := gizmoPlaneAxes(p.gizmoAxis)
						dA := projectGizmoDirDelta(p.ctrl.Camera, p.gizmoDragOrigin, p.gizmoDragBasis[axA], dxPx, dyPx, physW, physH, fine)
						dB := projectGizmoDirDelta(p.ctrl.Camera, p.gizmoDragOrigin, p.gizmoDragBasis[axB], dxPx, dyPx, physW, physH, fine)
						p.gizmoAccumVec = p.gizmoAccumVec.Add(p.gizmoDragBasis[axA].Scale(dA)).Add(p.gizmoDragBasis[axB].Scale(dB))
					}
					p.lastPos = pe.Position
					gizmoDragDirty = true
				} else if isGizmoAxisHit(p.gizmoAxis) {
					fine := pe.Modifiers.Contain(key.ModShift)
					p.gizmoAltSymmetric = pe.Modifiers.Contain(key.ModAlt)
					origin := p.gizmoDragOrigin
					dir := gizmoAxisDir(p.gizmoAxis, p.gizmoDragBasis)
					if p.gizmoMode == "rotate" {
						dDeg := computeGizmoRingRotateDeg(p.ctrl.Camera, origin, dir, p.lastPos, pe.Position, physW, physH, fine)
						p.gizmoAccumM += dDeg / 25.0
					} else {
						deltaM := projectGizmoDirDelta(
							p.ctrl.Camera,
							origin,
							dir,
							dxPx, dyPx,
							physW, physH,
							fine,
						)
						p.gizmoAccumM += deltaM
					}
					p.lastPos = pe.Position
					gizmoDragDirty = true
				} else if p.dragging {
					p.ctrl.StopCameraGlide()
					p.ctrl.StopViewportCameraGlide()
					focusGliding = false
					viewCubeGliding = false
					if p.panMode {
						wpp := p.ctrl.Camera.WorldPerPixel(physH, p.ctrl.Camera.Distance)
						p.ctrl.Camera.PanWorld(dxPx*wpp, dyPx*wpp)
					} else {
						if p.ctrl.Camera.Proj == camera.Orthographic {
							p.ctrl.Camera.Proj = camera.Perspective
						}
						const orbitRadPerPx = 0.0042
						p.ctrl.Camera.Orbit(-dxPx*orbitRadPerPx, dyPx*orbitRadPerPx)
					}
					p.lastPos = pe.Position
					p.ctrl.MarkDirty(app.DirtyCamera)
				}
			case pointer.Release:
				if p.rightButtonDown && p.dragMovedPx <= 4.0 {
					pos := image.Pt(int(pe.Position.X), int(pe.Position.Y))
					compID, _ := p.pickAt(pos.X, pos.Y)
					if _, isGizmo := pick.IsGizmoComp(compID); isGizmo {
						compID = 0
					}
					if compID != 0 {
						p.SelectPickedComponent(compID)
						p.SetContextMenuOpen(true, pos, true)
					} else {
						p.SetContextMenuOpen(true, pos, false)
					}
				} else if p.marqueeActive {
					p.marqueeEnd = pe.Position
					p.marqueeActive = false
					if math.Abs(float64(p.marqueeEnd.X-p.marqueeStart.X)) > 4 || math.Abs(float64(p.marqueeEnd.Y-p.marqueeStart.Y)) > 4 {
						p.SelectInBox(p.marqueeStart, p.marqueeEnd, physW, physH)
					}
				} else if p.wingNodeDragIdx >= 0 {
					p.finishWingNodeDrag(pe.Position, physW, physH, true)
				} else if p.gizmoAxis >= 0 {
					gizmoDragDirty = false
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
				p.rightButtonDown = false
				p.pressOnEmpty = false
				p.ctrl.MarkDirty(app.DirtyCamera)
			case pointer.Cancel:
				if p.wingNodeDragIdx >= 0 {
					p.finishWingNodeDrag(pe.Position, physW, physH, false)
				}
				if p.gizmoAxis >= 0 {
					gizmoDragDirty = false
					p.finishGizmoDrag(false)
				}
				p.dragging = false
				p.panMode = false
				p.rightButtonDown = false
				p.pressOnEmpty = false
				p.marqueeActive = false
				p.gizmoHoverAxis = gizmoHitNone
				p.ctrl.MarkDirty(app.DirtyCamera)
			case pointer.Leave:
				if p.gizmoHoverAxis != gizmoHitNone {
					p.gizmoHoverAxis = gizmoHitNone
					p.ctrl.MarkDirty(app.DirtyCamera)
				}
			case pointer.Move:
				if !p.dragging && p.gizmoAxis < 0 {
					if hit, ok := p.hitTestActiveGizmo(p.ctrl.Camera, pe.Position, physW, physH); ok {
						if p.gizmoHoverAxis != hit {
							p.gizmoHoverAxis = hit
							p.ctrl.MarkDirty(app.DirtyCamera)
						}
						p.ctrl.Viewport.HoverCompID = 0
						p.ctrl.Viewport.HoverHardwareID = ""
					} else {
						if p.gizmoHoverAxis != gizmoHitNone {
							p.gizmoHoverAxis = gizmoHitNone
							p.ctrl.MarkDirty(app.DirtyCamera)
						}
						compID, _ := p.pickAt(int(pe.Position.X), int(pe.Position.Y))
						if _, isGizmo := pick.IsGizmoComp(compID); isGizmo {
							compID = 0
						}
						if compID != 0 {
							if hwID := p.ctrl.ResolveHardwareIDByCompID(compID); hwID != "" {
								p.ctrl.Viewport.HoverHardwareID = hwID
								p.ctrl.Viewport.HoverCompID = 0
							} else {
								p.ctrl.Viewport.HoverCompID = compID
								p.ctrl.Viewport.HoverHardwareID = ""
							}
						} else {
							p.ctrl.Viewport.HoverCompID = 0
							p.ctrl.Viewport.HoverHardwareID = ""
						}
					}
				}
			case pointer.Scroll:
				if pe.Scroll.Y != 0 {
					p.ctrl.StopCameraGlide()
					p.ctrl.StopViewportCameraGlide()
					focusGliding = false
					viewCubeGliding = false
					p.ctrl.Camera.Zoom(ViewportScrollZoomFactor(pe.Scroll.Y))
					p.ctrl.MarkDirty(app.DirtyCamera)
				}
			}
		}
	}
	if gizmoDragDirty && p.gizmoAxis >= 0 {
		p.previewGizmoDrag()
	}

	p.renderMu.Lock()
	interactive := p.dragging || p.panMode || p.gizmoAxis >= 0 || p.marqueeActive || p.ctrl.Animating || p.ctrl.HasPreviewModel() || focusGliding || viewCubeGliding || liveFlying
	isPathTrace := p.ctrl.Shading == swrast.ShadingPathTrace
	effectiveShading := p.ctrl.Shading
	if isPathTrace && interactive {
		effectiveShading = swrast.ShadingMatte
		if p.vk != nil {
			p.vk.ResetPathTraceAccum()
		}
	}
	renderCam := p.ctrl.Camera
	if liveFlying {
		renderCam = p.ctrl.ChaseCamera(p.ctrl.Camera)
	}
	useSSAA := p.vk == nil && !interactive
	useFXAA := p.vk == nil && interactive
	renderScene := p.ctrl.SceneWithFocus(p.ctrl.Scene())
	var fComp, fSym uint32
	fDimQ := uint16(1000)
	if renderScene != nil && (renderScene.FocusCompID != 0 || renderScene.FocusHardwareID != "") && renderScene.FocusDimAlpha > 0 && renderScene.FocusDimAlpha < 0.99 {
		fComp = renderScene.FocusCompID
		fSym = renderScene.FocusSymCompID
		q := int(math.Round(float64(renderScene.FocusDimAlpha) * 1000.0))
		if q < 0 {
			q = 0
		} else if q > 1000 {
			q = 1000
		}
		fDimQ = uint16(q)
	}
	key := viewportCacheKey{
		sceneVersion:    p.ctrl.SceneVersion(),
		camera:          renderCam,
		shading:         effectiveShading,
		viewportShading: p.ctrl.ViewportShading,
		colormap:        p.ctrl.Colormap,
		showMachCone:   p.ctrl.ShowMachCone,
		showRCSOverlay: p.ctrl.ShowRCSOverlay,
		sliceActive:    p.ctrl.SliceActive,
		sliceX:         p.ctrl.SliceX,
		focusCompID:    fComp,
		focusSymCompID: fSym,
		focusDimQuant:  fDimQ,
		physW:          physW,
		physH:          physH,
		darkTheme:      th.Dark,
		ssaa2x:         useSSAA,
		fxaa:           useFXAA,
	}

	usePathTracePass := effectiveShading == swrast.ShadingPathTrace
	cyclesModalOpen := p.ctrl.IsCyclesOverlayOpen()
	if usePathTracePass && p.vk != nil && (!p.cacheValid || p.cacheKey.shading != swrast.ShadingPathTrace) {
		p.vk.ResetPathTraceAccum()
	}
	ptSamples := 0
	if usePathTracePass && p.vk != nil {
		ptSamples = p.vk.PathTraceSampleCount()
	}
	needPTAccum := usePathTracePass && p.vk != nil && !cyclesModalOpen && ptSamples < LiveRTMaxSamples
	needRender := !p.cacheValid || p.cacheKey != key || needPTAccum || (p.vk == nil && p.fb == nil) || (p.vk != nil && p.vkImg == nil)
	if needRender {
		var slicePtr *[4]float32
		if p.ctrl.SliceActive {
			sp := [4]float32{1, 0, 0, -p.ctrl.SliceX}
			slicePtr = &sp
		}
		opts := swrast.Options{
			Width:        physW,
			Height:       physH,
			Camera:       renderCam,
			Shading:      effectiveShading,
			ColormapName: p.ctrl.Colormap,
			ShowColorbar: effectiveShading == swrast.ShadingColormap,
			ShowMarkers:  p.ctrl.Viewport.ShowCGNP,
			ShowTriad:    true,
			SlicePlane:   slicePtr,
			DarkTheme:    th.Dark,
			HalfRes:      false,
			SSAA2x:       useSSAA,
			FXAA:         useFXAA,
		}
		var outImg *image.RGBA
		if p.vk != nil {
			p.vk.SetViewportShadingMode(p.ctrl.ViewportShading)
			if img, err := p.vk.Render(p.vkImg, renderScene, opts, p.ctrl.SceneVersion()); err == nil {
				p.vkImg = img
				outImg = img
				if usePathTracePass {
					ptSamples = p.vk.PathTraceSampleCount()
				}
			} else {
				// Graceful runtime fallback to software rasterizer
				fmt.Fprintf(os.Stderr, "[aperture/gpuvk] runtime fallback to CPU swrast: %v\n", err)
				_ = p.vk.Close()
				p.vk = nil
				ptSamples = 0
				p.ctrl.RenderBackendLabel = "CPU: swrast (SSAA)"
			}
		}
		if outImg == nil {
			if p.fb == nil || p.fb.Width != physW || p.fb.Height != physH {
				p.fb = swrast.NewFramebuffer(physW, physH)
			}
			swrast.Render(p.fb, renderScene, opts)
			outImg = p.fb.Image
		}
		p.cachedOp = paint.NewImageOp(outImg)
		p.cacheKey = key
		p.cacheValid = true
	}
	cachedOp := p.cachedOp
	liveRTHasGPU := p.vk != nil
	p.renderMu.Unlock()

	if liveFlying || focusGliding || viewCubeGliding || (usePathTracePass && liveRTHasGPU && !cyclesModalOpen && ptSamples > 0 && ptSamples < LiveRTMaxSamples) {
		gtx.Execute(op.InvalidateCmd{})
	}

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

	if p.gizmoAxis >= 0 {
		pointer.CursorGrabbing.Add(gtx.Ops)
	} else if p.gizmoHoverAxis >= 0 {
		pointer.CursorGrab.Add(gtx.Ops)
	}

	area.Pop()

	if isPathTrace {
		p.ctrl.SetLiveRTProgress(ptSamples, liveRTHasGPU)
	} else {
		p.ctrl.SetLiveRTProgress(0, false)
	}
	flightHUDActive := liveFlying || p.ctrl.Viewport.ShowFlightHUD
	bottomReserved := 0
	if !liveFlying && p.ctrl.ActiveWorkspace() == app.WorkspaceModel && physW >= 420 && physH >= 240 {
		bottomReserved = gtx.Dp(unit.Dp(24))
	}
	if p.ctrl.Viewport.ShowSectionBar || p.ctrl.SliceActive {
		bottomReserved += gtx.Dp(unit.Dp(28))
	}

	// Draw on-canvas 3D workstation overlays (ViewCube, Transform Gizmo, CG/NP, Vectors, Pipes, Hover HUD).
	p.layoutViewportCanvasOverlays(gtx, th, renderCam, physW, physH, bottomReserved, flightHUDActive)

	// Overlay Fighter Test-Flight HUD when Live Fly or Flight HUD toggle is active.
	if flightHUDActive {
		LayoutFlyViewportOverlay(gtx, th, p.ctrl)
	}
	if !liveFlying {
		toolTopY := physH
		if p.ctrl.ActiveWorkspace() == app.WorkspaceModel && physW >= 420 && physH >= 240 {
			toolTopY = p.layoutFloatingHUD(gtx, th, physW, physH)
		}
		if p.ctrl.Viewport.ShowSectionBar || p.ctrl.SliceActive {
			p.layoutSectionCutBar(gtx, th, physW, toolTopY)
		}
		if p.ctrl.IsFocusActive() && physW >= 360 && physH >= 180 {
			p.layoutFocusPill(gtx, th, physW, physH)
		}
	}
	if cyclesModalOpen && physW >= 360 && physH >= 240 {
		p.layoutCyclesOverlay(gtx, th, physW, physH)
	}
	if p.ctxMenuOpen {
		p.layoutContextMenu(gtx, th, physW, physH)
	}
}

func (p *ViewportPanel) layoutFloatingHUD(gtx layout.Context, th *theme.Theme, physW, physH int) int {
	c := p.ctrl

	// 1. Top-Center station indicator when 2D Cross-Section Loop Editor is active
	if c.ShowLoopEditor {
		cur := c.Store.Snapshot()
		if fIdx := c.ActiveFuselageIndex(cur); fIdx >= 0 && len(cur.Geometry.Fuselages[fIdx].Sections) > 0 {
			f := cur.Geometry.Fuselages[fIdx]
			sIdx := clampInt(c.ActiveStation, 0, len(f.Sections)-1)
			sec := f.Sections[sIdx]
			msg := fmt.Sprintf("Editing station: %d / %d (X=%.2fm · %s) · ↑/↓ step", sIdx+1, len(f.Sections), sec.StationX, stationEndLabel(sIdx, len(f.Sections)))
			macro := op.Record(gtx.Ops)
			tgtx := gtx
			tgtx.Constraints.Min = image.Point{}
			tgtx.Constraints.Max = image.Pt(physW-32, gtx.Dp(unit.Dp(32)))
			dims := layoutIndustrialHUDPlate(tgtx, th, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, msg)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				})
			})
			call := macro.Stop()
			off := op.Offset(image.Pt((physW-dims.Size.X)/2, gtx.Dp(unit.Dp(10)))).Push(gtx.Ops)
			call.Add(gtx.Ops)
			off.Pop()
		}
	}

	// 2. Flush Edge-to-Edge Docked 24dp Industrial CAD Tool Strip anchored at viewport bottom edge:
	// Left Tool Rail owns Select/Move/Scale/Rotate/Measure/Section; this single 24dp strip holds
	// mesh/add actions on the left and view shading toggles on the right (zero duplicate tools).
	stripH := gtx.Dp(unit.Dp(24))
	isNarrow := physW < gtx.Dp(unit.Dp(760))
	lblAddPart, lblAddHW := "+ Part", "+ Hardware"
	if isNarrow {
		lblAddPart, lblAddHW = "+Part", "+HW"
	}

	leftMacro := op.Record(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints.Min = image.Point{}
	lgtx.Constraints.Max = image.Pt(max(120, physW-8), stripH)
	leftDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(lgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudAddPart, lblAddPart, p.addMenuOpen, stripH, func() {
				p.SetAddMenuOpen(!p.addMenuOpen)
				c.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudAddHardware, lblAddHW, p.hwMenuOpen, stripH, func() {
				p.SetHardwareMenuOpen(!p.hwMenuOpen)
				c.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolSep(gtx, th, stripH)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudUndo, "Undo", false, stripH, func() {
				if err := c.Undo(); err == nil {
					c.LogConsole("EDIT", "Undo applied")
				}
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudRedo, "Redo", false, stripH, func() {
				if err := c.Redo(); err == nil {
					c.LogConsole("EDIT", "Redo applied")
				}
			})
		}),
	)
	leftCall := leftMacro.Stop()

	rightMacro := op.Record(gtx.Ops)
	rgtx := gtx
	rgtx.Constraints.Min = image.Point{}
	rgtx.Constraints.Max = image.Pt(max(120, physW-8), stripH)
	isShaded := c.Shading == swrast.ShadingMatte && c.ViewportShading == gpuvk.ShadingPBR
	isEdges := c.Shading == swrast.ShadingMatte && c.ViewportShading == gpuvk.ShadingPBRWithEdges
	isWire := c.Shading == swrast.ShadingWireframeHLR || (c.Shading == swrast.ShadingMatte && c.ViewportShading == gpuvk.ShadingWireframe)
	isXRay := c.Shading == swrast.ShadingXRay
	isLiveRT := c.Shading == swrast.ShadingPathTrace
	rightChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedShadingSegmented(gtx, th, stripH,
				[3]*widget.Clickable{&p.hudShaded, &p.hudEdges, &p.hudWire},
				[3]string{"SHADED", "EDGES", "WIRE"},
				[3]bool{isShaded, isEdges, isWire},
				func(idx int) {
					c.ShowRCSOverlay = false
					switch idx {
					case 0:
						c.ViewportShading = gpuvk.ShadingPBR
						c.Shading = swrast.ShadingMatte
					case 1:
						c.ViewportShading = gpuvk.ShadingPBRWithEdges
						c.Shading = swrast.ShadingMatte
					case 2:
						c.ViewportShading = gpuvk.ShadingWireframe
						c.Shading = swrast.ShadingWireframeHLR
					}
					c.RebuildScene()
				},
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolSep(gtx, th, stripH)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudXRay, "X-Ray", isXRay, stripH, func() {
				c.ShowRCSOverlay = false
				if isXRay {
					c.Shading = swrast.ShadingMatte
				} else {
					c.Shading = swrast.ShadingXRay
				}
				c.RebuildScene()
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.hudFit, "Fit", false, stripH, func() {
				if c.IsFocusActive() {
					c.UnfocusPart()
					return
				}
				if sc := c.Scene(); sc != nil && sc.Primary != nil {
					c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
					c.MarkDirty(app.DirtyCamera)
				}
			})
		}),
	}
	if isLiveRT || c.IsExpertWorkspace() {
		rightChildren = append(rightChildren,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolSep(gtx, th, stripH)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolButton(gtx, th, &p.hudLiveRT, "Live RT", isLiveRT, stripH, func() {
					c.ShowRCSOverlay = false
					if isLiveRT {
						c.Shading = swrast.ShadingMatte
					} else {
						c.Shading = swrast.ShadingPathTrace
					}
					c.RebuildScene()
				})
			}),
		)
	}
	rightDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx, rightChildren...)
	rightCall := rightMacro.Stop()

	padX := gtx.Dp(unit.Dp(4))
	singleRow := leftDims.Size.X+rightDims.Size.X+2*padX+gtx.Dp(unit.Dp(8)) <= physW
	var centerX, centerY int
	if singleRow {
		barY := max(0, physH-stripH)
		paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Min: image.Pt(0, barY), Max: image.Pt(physW, physH)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barY), Max: image.Pt(physW, barY+1)}.Op())

		lOff := op.Offset(image.Pt(padX, barY)).Push(gtx.Ops)
		leftCall.Add(gtx.Ops)
		lOff.Pop()

		rOff := op.Offset(image.Pt(max(padX, physW-rightDims.Size.X-padX), barY)).Push(gtx.Ops)
		rightCall.Add(gtx.Ops)
		rOff.Pop()

		centerX = padX
		centerY = barY
	} else {
		row1Y := max(0, physH-2*stripH)
		row2Y := max(0, physH-stripH)
		paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Min: image.Pt(0, row1Y), Max: image.Pt(physW, physH)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, row1Y), Max: image.Pt(physW, row1Y+1)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, row2Y), Max: image.Pt(physW, row2Y+1)}.Op())

		rOff := op.Offset(image.Pt(padX, row1Y)).Push(gtx.Ops)
		rightCall.Add(gtx.Ops)
		rOff.Pop()

		lOff := op.Offset(image.Pt(padX, row2Y)).Push(gtx.Ops)
		leftCall.Add(gtx.Ops)
		lOff.Pop()

		centerX = padX
		centerY = row1Y
	}

	// 4. Upward-opening "+ Add Part" Airframe Geometry Popover above Bottom-Center pill
	if p.addMenuOpen {
		fitIfFirst := func(wasEmpty bool) {
			if !wasEmpty {
				return
			}
			if sc := c.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
				c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				c.MarkDirty(app.DirtyCamera)
			}
		}
		isEmptyModel := func() bool {
			snap := c.Store.Snapshot()
			return snap == nil || (len(snap.Geometry.Fuselages) == 0 && len(snap.Geometry.Wings) == 0)
		}
		items := []components.MenuItem{
			{Label: "AIRFRAME PRIMITIVES", IsHeader: true},
			{
				Label:    "Fuselage Ring (32v Open)",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[0],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddFuselageRingPrimitive(32, true)
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Fuselage Ring (16v)",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[1],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddFuselageRingPrimitive(16, true)
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Fuselage Ring (64v)",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[2],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddFuselageRingPrimitive(64, true)
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Closed Cylinder",
				Shortcut: "CSE · FUEL",
				Click:    &p.addPartClicks[3],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddFuselageRingPrimitive(32, false)
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Nose Cone",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[4],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddNoseConePrimitive()
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Cockpit Canopy",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[5],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddCanopyPrimitive()
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Wing Panel",
				Shortcut: "FUEL · PAINT",
				Click:    &p.addPartClicks[6],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddWingPrimitive("main_wing", "Wing Panel", 4.2, 2.4, 1.0, 0.35, 0.05, c.MirrorMode, math3d.Vec3{})
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Horizontal Tail",
				Shortcut: "PAINT",
				Click:    &p.addPartClicks[7],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddWingPrimitive("hstab", "Horizontal Tail", 2.2, 1.4, 0.6, 0.35, 0.0, true, math3d.Vec3{})
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Vertical Fin",
				Shortcut: "PAINT",
				Click:    &p.addPartClicks[8],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddWingPrimitive("vstab", "Vertical Fin", 2.2, 1.8, 0.65, 0.52, math.Pi/2, false, math3d.Vec3{})
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Intake Duct",
				Shortcut: "CSE",
				Click:    &p.addPartClicks[9],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddIntakeDuctPrimitive()
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
			{
				Label:    "Drop Tank",
				Shortcut: "FUEL · PAINT",
				Click:    &p.addPartClicks[10],
				OnClick: func() {
					wasEmpty := isEmptyModel()
					c.AddDropTankPrimitive()
					fitIfFirst(wasEmpty)
					p.addMenuOpen = false
					c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				},
			},
		}
		popMacro := op.Record(gtx.Ops)
		pgtx := gtx
		pgtx.Constraints.Min = image.Point{}
		pgtx.Constraints.Max = image.Pt(physW, physH)
		popDims := components.MenuDropdown(pgtx, th, 268, items)
		popCall := popMacro.Stop()
		popX := clampInt(centerX+gtx.Dp(unit.Dp(180)), 8, max(8, physW-popDims.Size.X-8))
		popY := max(8, centerY-popDims.Size.Y-gtx.Dp(unit.Dp(6)))
		pOff := op.Offset(image.Pt(popX, popY)).Push(gtx.Ops)
		popCall.Add(gtx.Ops)
		pOff.Pop()
	}

	// 5. Upward-opening "+ Hardware" Dedicated 97-Item OEM/ATA Hardware & Systems Picker
	if p.hwMenuOpen {
		p.layoutHardwarePickerPopover(gtx, th, physW, physH, centerX, centerY)
	}
	return centerY
}

// dockedShadingSegmented renders a flush 0dp-radius industrial CAD 3-way segmented
// toggle (SHADED | EDGES | WIRE) at full stripH (28dp) with 1px internal hairlines.
func dockedShadingSegmented(
	gtx layout.Context,
	th *theme.Theme,
	stripH int,
	clicks [3]*widget.Clickable,
	labels [3]string,
	active [3]bool,
	onSelect func(idx int),
) layout.Dimensions {
	segH := stripH

	activeFill := th.Pal.BgSelection
	activeAccent := th.Pal.AccentPrimary
	activeText := th.Pal.TextPrimary
	if !th.Dark {
		activeFill = th.Pal.AccentPrimary
		activeText = th.Mat.ContrastFg
	}

	macro := op.Record(gtx.Ops)
	rowDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSegCell(gtx, th, clicks[0], labels[0], active[0], segH, activeFill, activeAccent, activeText, func() { onSelect(0) })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, segH)}.Op())
			return layout.Dimensions{Size: image.Pt(1, segH)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSegCell(gtx, th, clicks[1], labels[1], active[1], segH, activeFill, activeAccent, activeText, func() { onSelect(1) })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, segH)}.Op())
			return layout.Dimensions{Size: image.Pt(1, segH)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSegCell(gtx, th, clicks[2], labels[2], active[2], segH, activeFill, activeAccent, activeText, func() { onSelect(2) })
		}),
	)
	rowCall := macro.Stop()

	w := rowDims.Size.X
	rowCall.Add(gtx.Ops)
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{
		Path:  clip.UniformRRect(image.Rect(0, 0, w, segH), 0).Path(gtx.Ops),
		Width: 1,
	}.Op())
	return layout.Dimensions{Size: image.Pt(w, stripH)}
}

// opticalCenterY computes the vertical offset that centers text by its cap-height/ascent
// rather than full line-box height (which includes descender space and looks top-heavy).
func opticalCenterY(containerH int, dims layout.Dimensions) int {
	ascent := dims.Size.Y - dims.Baseline
	if ascent <= 0 || ascent > dims.Size.Y {
		ascent = dims.Size.Y
	}
	return max(0, (containerH-ascent)/2)
}

func layoutSegCell(
	gtx layout.Context,
	th *theme.Theme,
	clk *widget.Clickable,
	label string,
	isActive bool,
	segH int,
	activeFill, activeAccent, activeText color.NRGBA,
	onClick func(),
) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		lbl := material.Body2(th.Mat, label)
		lbl.TextSize = unit.Sp(12)
		lbl.MaxLines = 1
		if isActive {
			lbl.Color = activeText
			lbl.Font.Weight = font.SemiBold
		} else {
			lbl.Color = th.Pal.TextSecondary
			lbl.Font.Weight = font.Medium
		}
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		textDims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(mgtx, lbl.Layout)
		textCall := macro.Stop()

		w := textDims.Size.X
		rect := image.Rect(0, 0, w, segH)
		if isActive {
			paint.FillShape(gtx.Ops, activeFill, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, activeAccent, clip.Rect{Min: image.Pt(0, segH-2), Max: image.Pt(w, segH)}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}
		yOff := opticalCenterY(segH, textDims)
		off := op.Offset(image.Pt(0, yOff)).Push(gtx.Ops)
		textCall.Add(gtx.Ops)
		off.Pop()
		return layout.Dimensions{Size: image.Pt(w, segH)}
	})
}

// dockedToolButton renders a flat 0dp-radius machined industrial CAD toolbar button
// inside the flush 28dp bottom viewport tool strip.
func dockedToolButton(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, stripH int, onClick func()) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		lbl := material.Body2(th.Mat, label)
		lbl.TextSize = unit.Sp(12)
		lbl.MaxLines = 1
		if active {
			lbl.Color = th.Pal.TextPrimary
			lbl.Font.Weight = font.SemiBold
		} else {
			lbl.Color = th.Pal.TextSecondary
			lbl.Font.Weight = font.Medium
		}
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		textDims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(mgtx, lbl.Layout)
		textCall := macro.Stop()

		w := textDims.Size.X
		h := stripH
		rect := image.Rect(0, 0, w, h)
		if active {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, h-2), Max: image.Pt(w, h)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.UniformRRect(rect, 0).Path(gtx.Ops), Width: 1}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}
		yOff := opticalCenterY(h, textDims)
		off := op.Offset(image.Pt(0, yOff)).Push(gtx.Ops)
		textCall.Add(gtx.Ops)
		off.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

// dockedToolSep draws a crisp 1px vertical separator inside the flush 28dp tool strip.
func dockedToolSep(gtx layout.Context, th *theme.Theme, stripH int) layout.Dimensions {
	pad := gtx.Dp(unit.Dp(4))
	w := 1 + 2*pad
	y0 := gtx.Dp(unit.Dp(5))
	y1 := max(y0+2, stripH-y0)
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(pad, y0), Max: image.Pt(pad+1, y1)}.Op())
	return layout.Dimensions{Size: image.Pt(w, stripH)}
}

// layoutIndustrialHUDPlate renders a crisp 1dp-radius machined industrial CAD bar
// with a flat dark graphite surface and 1px steel border (zero rounded SaaS pills).
func layoutIndustrialHUDPlate(gtx layout.Context, th *theme.Theme, content layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, content)
	call := macro.Stop()

	bg := th.Pal.BgHeader
	bg.A = 0xF2
	border := th.Pal.BorderStrong
	rad := gtx.Dp(unit.Dp(1))
	rr := clip.UniformRRect(image.Rectangle{Max: dims.Size}, rad)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return dims
}

func (p *ViewportPanel) layoutFocusPill(gtx layout.Context, th *theme.Theme, physW, physH int) {
	c := p.ctrl
	snap := c.FocusSnapshot()
	if !snap.Active || snap.Exiting {
		return
	}
	partName := strings.TrimSpace(snap.Label)
	if partName == "" {
		partName = "Selected Part"
	}
	msg := "FOCUSED: " + partName
	accent := th.Pal.AccentPrimary

	macro := op.Record(gtx.Ops)
	pgtx := gtx
	pgtx.Constraints.Min = image.Point{}
	pgtx.Constraints.Max = image.Pt(max(160, physW-32), gtx.Dp(unit.Dp(40)))
	dims := layoutIndustrialHUDPlate(pgtx, th, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := max(2, gtx.Dp(unit.Dp(2)))
					h := gtx.Dp(unit.Dp(14))
					paint.FillShape(gtx.Ops, accent, clip.Rect{Max: image.Pt(w, h)}.Op())
					return layout.Dimensions{Size: image.Pt(w, h)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(7), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, msg)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.focusUnfocus, "Unfocus (Esc)", false, func() {
						c.UnfocusPart()
					})
				}),
			)
		})
	})
	call := macro.Stop()

	topY := gtx.Dp(unit.Dp(12))
	if c.ShowLoopEditor {
		topY = gtx.Dp(unit.Dp(54))
	}
	pillX := max(8, (physW-dims.Size.X)/2)
	pillY := min(topY, max(8, physH-dims.Size.Y-8))
	off := op.Offset(image.Pt(pillX, pillY)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
}

func (p *ViewportPanel) layoutCyclesOverlay(gtx layout.Context, th *theme.Theme, physW, physH int) {
	c := p.ctrl
	snap := c.CyclesSnapshot()

	// Dim backdrop scrim
	paint.FillShape(gtx.Ops, color.NRGBA{R: 6, G: 9, B: 14, A: 175}, clip.Rect{Max: image.Pt(physW, physH)}.Op())

	pad := gtx.Dp(unit.Dp(24))
	cardW := min(max(320, physW-2*pad), gtx.Dp(unit.Dp(960)))
	cardH := min(max(220, physH-2*pad), gtx.Dp(unit.Dp(620)))
	ox := (physW - cardW) / 2
	oy := (physH - cardH) / 2

	cardOff := op.Offset(image.Pt(ox, oy)).Push(gtx.Ops)
	defer cardOff.Pop()

	cardSize := image.Pt(cardW, cardH)
	rad := gtx.Dp(unit.Dp(1))
	rr := clip.RRect{Rect: image.Rectangle{Max: cardSize}, NE: rad, NW: rad, SE: rad, SW: rad}
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())

	cardClip := rr.Push(gtx.Ops)
	defer cardClip.Pop()

	cgtx := gtx
	cgtx.Constraints = layout.Exact(cardSize)

	type presetBtn struct {
		label  string
		preset cycles.Preset
	}
	presets := [4]presetBtn{
		{"Studio Dark", cycles.PresetStudioDark},
		{"Daylight", cycles.PresetHangarDaylight},
		{"Sunset", cycles.PresetTarmacSunset},
		{"X-Ray", cycles.PresetXRayCutaway},
	}

	layoutPresetStrip := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.cyclesPresets[0], presets[0].label, snap.Preset == presets[0].preset, func() {
					c.StartCyclesRender(presets[0].preset)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.cyclesPresets[1], presets[1].label, snap.Preset == presets[1].preset, func() {
						c.StartCyclesRender(presets[1].preset)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.cyclesPresets[2], presets[2].label, snap.Preset == presets[2].preset, func() {
						c.StartCyclesRender(presets[2].preset)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.cyclesPresets[3], presets[3].label, snap.Preset == presets[3].preset, func() {
						c.StartCyclesRender(presets[3].preset)
					})
				})
			}),
		)
	}
	compactHeader := cardW < gtx.Dp(unit.Dp(560))
	closeLabel := "Close (Esc)"
	if compactHeader {
		closeLabel = "Close"
	}

	layout.Flex{Axis: layout.Vertical}.Layout(cgtx,
		// Header: Title + Preset switcher + Re-render / Cancel + Close (Esc).
		// Wraps presets onto a clean second row below 560dp so controls never clip or overlap.
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				topRow := func(gtx layout.Context) layout.Dimensions {
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "Cycles Studio")
							lbl.TextSize = unit.Sp(13)
							lbl.Font.Weight = font.SemiBold
							lbl.Color = th.Pal.TextPrimary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						}),
					}
					if !compactHeader {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(10)}.Layout(gtx, layoutPresetStrip)
						}))
					}
					children = append(children,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Dimensions{}
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if snap.Running {
								return components.ToolButton(gtx, th, &p.cyclesCancel, "Cancel", false, func() {
									c.CancelCyclesRender()
								})
							}
							return components.ToolButton(gtx, th, &p.cyclesRerender, "Re-render", true, func() {
								c.StartCyclesRender(snap.Preset)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &p.cyclesClose, closeLabel, false, func() {
									c.CloseCyclesOverlay()
								})
							})
						}),
					)
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				}
				if !compactHeader {
					return topRow(gtx)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(topRow),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, layoutPresetStrip)
					}),
				)
			})
		}),
		// Preview canvas body
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())

			if snap.Preview != nil {
				if p.cyclesImgPtr != snap.Preview {
					p.cyclesImgPtr = snap.Preview
					p.cyclesImgOp = paint.NewImageOp(snap.Preview)
				}
				ib := snap.Preview.Bounds()
				if ib.Dx() > 0 && ib.Dy() > 0 && sz.X > 0 && sz.Y > 0 {
					scaleX := float32(sz.X) / float32(ib.Dx())
					scaleY := float32(sz.Y) / float32(ib.Dy())
					sc := scaleX
					if scaleY < sc {
						sc = scaleY
					}
					drawW := float32(ib.Dx()) * sc
					drawH := float32(ib.Dy()) * sc
					dx := (float32(sz.X) - drawW) * 0.5
					dy := (float32(sz.Y) - drawH) * 0.5
					imgClip := clip.Rect{Max: sz}.Push(gtx.Ops)
					tr := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(sc, sc)).Offset(f32.Pt(dx, dy))).Push(gtx.Ops)
					p.cyclesImgOp.Add(gtx.Ops)
					paint.PaintOp{}.Add(gtx.Ops)
					tr.Pop()
					imgClip.Pop()
				}
				if snap.Running {
					badge := material.Body2(th.Mat, "Rendering...")
					badge.TextSize = unit.Sp(12)
					badge.Font.Weight = font.SemiBold
					badge.Color = th.Pal.TextPrimary
					bOff := op.Offset(image.Pt(gtx.Dp(unit.Dp(12)), gtx.Dp(unit.Dp(10)))).Push(gtx.Ops)
					bgtx := gtx
					bgtx.Constraints.Min = image.Point{}
					components.FloatingHUDPlate(bgtx, th, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, badge.Layout)
					})
					bOff.Pop()
				}
				return layout.Dimensions{Size: sz}
			}

			msg := snap.Status
			msgCol := th.Pal.TextSecondary
			if snap.Err != "" {
				msg = snap.Err
				msgCol = th.Pal.StatusCritical
			} else if msg == "" {
				msg = "Rendering Cycles Studio PBR..."
			}
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, msg)
					lbl.TextSize = unit.Sp(13)
					lbl.Color = msgCol
					return lbl.Layout(gtx)
				})
			})
		}),
		// Footer: Status & saved PNG path
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			footerText := snap.Status
			if snap.ResultPath != "" {
				if footerText != "" {
					footerText += "  |  " + snap.ResultPath
				} else {
					footerText = snap.ResultPath
				}
			}
			if footerText == "" {
				footerText = "Blender 5.1+ Cycles Studio PBR"
			}
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(6), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, footerText)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			})
		}),
	)
}

func (p *ViewportPanel) layoutContextMenu(gtx layout.Context, th *theme.Theme, physW, physH int) {
	c := p.ctrl
	cur := c.Store.Snapshot()

	type menuEntry struct {
		label   string
		danger  bool
		onClick func()
	}
	var entries []menuEntry
	if p.ctxMenuOnPart {
		sel := int(c.SelectedComp)
		isFuselage := cur != nil && sel >= 1 && sel <= len(cur.Geometry.Fuselages)
		entries = append(entries,
			menuEntry{label: "Move (G)", onClick: func() { c.SetGizmoTool("move") }},
			menuEntry{label: "Resize / Scale (S)", onClick: func() { c.SetGizmoTool("scale") }},
			menuEntry{label: "Rotate (R)", onClick: func() { c.SetGizmoTool("rotate") }},
		)
		if isFuselage {
			entries = append(entries, menuEntry{
				label: "Edit Cross-Section",
				onClick: func() {
					if !c.ShowLoopEditor {
						c.ToggleLoopEditor()
					}
				},
			})
		}
		focusLabel := "Focus Part (F)"
		focusFn := func() { c.FocusSelectedPart() }
		if c.IsFocusActive() {
			focusLabel = "Unfocus (Esc)"
			focusFn = func() { c.UnfocusPart() }
		}
		entries = append(entries,
			menuEntry{label: "Duplicate", onClick: func() { c.DuplicateSelectedComponent() }},
			menuEntry{label: "Toggle Mirror", onClick: func() { c.ToggleMirrorSelected() }},
			menuEntry{label: focusLabel, onClick: focusFn},
			menuEntry{label: "Delete (Del)", danger: true, onClick: func() {
				if c.SelectedHardwareID != "" {
					c.RemoveHardware(c.SelectedHardwareID)
				} else {
					c.DeleteSelectedComponent()
				}
			}},
		)
	} else {
		if c.IsFocusActive() {
			entries = append(entries, menuEntry{label: "Unfocus (Esc)", onClick: func() { c.UnfocusPart() }})
		}
		entries = append(entries,
			menuEntry{label: "+ Add Fuselage", onClick: func() { c.AddFuselagePrimitive() }},
			menuEntry{label: "+ Add Wing / Surface", onClick: func() {
				c.AddWingPrimitive("main_wing", "Wing", 4.2, 2.4, 1.0, 0.35, 0.05, c.MirrorMode, math3d.Vec3{})
			}},
			menuEntry{label: "+ Add Cockpit Canopy", onClick: func() { c.AddCanopyPrimitive() }},
			menuEntry{label: "+ Hardware & Systems...", onClick: func() { p.SetHardwareMenuOpen(true) }},
			menuEntry{label: "Reset Camera", onClick: func() {
				c.Camera = camera.DefaultIso()
				if sc := c.Scene(); sc != nil && sc.Primary != nil {
					c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				c.MarkDirty(app.DirtyCamera)
			}},
		)
	}

	items := make([]components.ContextMenuItem, 0, len(entries))
	for i := range entries {
		if i >= len(p.ctxMenuClicks) {
			break
		}
		clk := &p.ctxMenuClicks[i]
		for clk.Clicked(gtx) {
			p.ctxMenuOpen = false
			if entries[i].onClick != nil {
				entries[i].onClick()
			}
			c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
		}
		items = append(items, components.ContextMenuItem{
			Label:  entries[i].label,
			Click:  clk,
			Danger: entries[i].danger,
		})
	}

	macro := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max = image.Pt(physW, physH)
	dims := components.FloatingContextMenu(mgtx, th, items)
	call := macro.Stop()

	mx := clampInt(p.ctxMenuPos.X, 8, max(8, physW-dims.Size.X-8))
	my := clampInt(p.ctxMenuPos.Y, 8, max(8, physH-dims.Size.Y-8))
	p.ctxMenuRect = image.Rect(mx, my, mx+dims.Size.X, my+dims.Size.Y)

	off := op.Offset(image.Pt(mx, my)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
}

// HardwarePickerTabs lists the 6 clean category tabs covering all 93 OEM/ATA entries.
var HardwarePickerTabs = [6]string{
	"Engines",
	"Weapons & Pods",
	"Seats & Cockpit",
	"Radars & Avionics",
	"Actuators & Gear",
	"Power / Fuel / ECS",
}

// HardwarePickerCategoryIndex maps every hardware.CatalogEntry to exactly one
// of the 6 picker tabs (0..5) so all 93 OEM/ATA entries are reachable.
func HardwarePickerCategoryIndex(e hardware.CatalogEntry) int {
	switch e.Category {
	case hardware.CategoryEngine, hardware.CategoryInletNozzle:
		return 0
	case hardware.CategoryWeapons:
		return 1
	case hardware.CategoryCockpit:
		return 2
	case hardware.CategoryGear:
		return 4
	case hardware.CategoryFuel:
		return 5
	case hardware.CategoryAvionics:
		switch e.StoreType {
		case "targeting_pod", "irst_pod":
			return 1
		case "flight_control_actuator":
			return 4
		case "apu", "rat", "hydraulic_pack", "generator", "ecs_pack":
			return 5
		default:
			return 3
		}
	default:
		return 3
	}
}

// FilterHardwareCatalog filters all 93 hardware catalog entries by query (across
// name, ID, manufacturer, ATA chapter, store type, typical aircraft, and notes).
// When query is empty, entries are filtered to tabIdx (0..5); when query is
// non-empty, all 93 entries are searched across every category.
func FilterHardwareCatalog(query string, tabIdx int) []hardware.CatalogEntry {
	all := hardware.Catalog()
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]hardware.CatalogEntry, 0, len(all))
	for _, e := range all {
		if q == "" {
			if tabIdx >= 0 && tabIdx < len(HardwarePickerTabs) && HardwarePickerCategoryIndex(e) != tabIdx {
				continue
			}
			out = append(out, e)
			continue
		}
		hay := strings.ToLower(strings.Join([]string{
			e.Name, e.ID, e.Manufacturer, e.ATAChapter, e.StoreType, e.Notes, e.TypicalAircraft, string(e.Category),
		}, " "))
		if strings.Contains(hay, q) {
			out = append(out, e)
		}
	}
	return out
}

// SelectHardwarePreview selects a catalog item for live 3D preview in the
// Hardware & Systems browser popup (used by tests and keyboard navigation).
func (p *ViewportPanel) SelectHardwarePreview(catalogID string) {
	p.hwSelectedID = catalogID
}

func (p *ViewportPanel) addHardwareEntry(ent hardware.CatalogEntry) {
	c := p.ctrl
	snap := c.Store.Snapshot()
	wasEmpty := snap == nil || (len(snap.Geometry.Fuselages) == 0 && len(snap.Geometry.Wings) == 0)
	if _, err := c.AddHardwareFromCatalog(ent.ID); err != nil {
		c.LogConsole("HW", "Failed to add %s: %v", ent.ID, err)
	} else {
		if ent.Mount == hardware.MountInternal && !wasEmpty && (c.Shading == swrast.ShadingMatte || c.Shading == swrast.ShadingPathTrace) {
			c.ShowRCSOverlay = false
			c.Shading = swrast.ShadingXRay
		}
		c.RebuildScene()
		if wasEmpty {
			if sc := c.Scene(); sc != nil && sc.Primary != nil {
				c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				c.MarkDirty(app.DirtyCamera)
			}
		}
		c.LogConsole("HW", "Added hardware %s", ent.Name)
	}
	p.SetHardwareMenuOpen(false)
	c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
}

func (p *ViewportPanel) layoutHardwarePickerPopover(gtx layout.Context, th *theme.Theme, physW, physH, centerX, centerY int) {
	c := p.ctrl
	p.hwMenuList.Axis = layout.Vertical
	p.hwSearchEd.SingleLine = true
	p.hwSearchEd.Submit = false

	if p.hwCatTab < 0 || p.hwCatTab >= len(HardwarePickerTabs) {
		p.hwCatTab = 0
	}

	totalCatalog := len(hardware.Catalog())
	query := p.hwSearchEd.Text()
	entries := FilterHardwareCatalog(query, p.hwCatTab)
	c.SetTextInputFocused(gtx.Focused(&p.hwSearchEd))

	// Resolve active preview entry (preserve selection if present in filtered list, else first).
	var selectedEntry hardware.CatalogEntry
	hasSelected := false
	for _, e := range entries {
		if e.ID == p.hwSelectedID {
			selectedEntry = e
			hasSelected = true
			break
		}
	}
	if !hasSelected && len(entries) > 0 {
		selectedEntry = entries[0]
		p.hwSelectedID = selectedEntry.ID
		hasSelected = true
	}

	twoCol := physW >= gtx.Dp(unit.Dp(580))
	targetW := gtx.Dp(unit.Dp(660))
	if !twoCol {
		targetW = gtx.Dp(unit.Dp(420))
	}
	popW := min(targetW, max(gtx.Dp(unit.Dp(280)), physW-16))
	popMaxH := min(gtx.Dp(unit.Dp(430)), max(gtx.Dp(unit.Dp(240)), centerY-gtx.Dp(unit.Dp(18))))
	rightColW := min(gtx.Dp(unit.Dp(280)), popW*43/100)
	leftColW := popW
	if twoCol {
		leftColW = popW - rightColW - 1
	}

	popMacro := op.Record(gtx.Ops)
	pgtx := gtx
	pgtx.Constraints.Min = image.Pt(popW, popMaxH)
	pgtx.Constraints.Max = image.Pt(popW, popMaxH)

	countBadge := fmt.Sprintf("%d / %d", len(entries), totalCatalog)
	searchHint := fmt.Sprintf("Search %d OEM/ATA items...", totalCatalog)

	dims := layout.Flex{Axis: layout.Vertical}.Layout(pgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Hardware & Systems", func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, countBadge)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = th.Pal.AccentPrimary
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			bodyH := gtx.Constraints.Max.Y
			layoutLeftCol := func(gtx layout.Context) layout.Dimensions {
				lgtx := gtx
				lgtx.Constraints = layout.Exact(image.Pt(leftColW, bodyH))
				return layout.Flex{Axis: layout.Vertical}.Layout(lgtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							boxH := gtx.Dp(unit.Dp(30))
							boxW := gtx.Constraints.Max.X
							rect := image.Rect(0, 0, boxW, boxH)
							rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
							paint.FillShape(gtx.Ops, th.Pal.BgPanel, rr.Op(gtx.Ops))
							borderCol := th.Pal.BorderSubtle
							if gtx.Focused(&p.hwSearchEd) {
								borderCol = th.Pal.AccentPrimary
							}
							paint.FillShape(gtx.Ops, borderCol, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())

							sgtx := gtx
							sgtx.Constraints = layout.Exact(rect.Max)
							layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										ed := material.Editor(th.Mat, &p.hwSearchEd, searchHint)
										ed.TextSize = unit.Sp(12)
										ed.Color = th.Pal.TextPrimary
										ed.HintColor = th.Pal.TextMuted
										return ed.Layout(gtx)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if strings.TrimSpace(query) == "" {
											return layout.Dimensions{}
										}
										return components.ToolButton(gtx, th, &p.hwSearchClear, "Clear", false, func() {
											p.hwSearchEd.SetText("")
											c.MarkDirty(app.DirtyLayout)
										})
									}),
								)
							})
							return layout.Dimensions{Size: rect.Max}
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.SegmentedControlFull(gtx, th, HardwarePickerTabs[:3], p.hwCatTab, p.hwCatClicks[:3], func(idx int) {
										p.hwCatTab = idx
										p.hwSearchEd.SetText("")
										c.MarkDirty(app.DirtyLayout)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										selRow2 := -1
										if p.hwCatTab >= 3 {
											selRow2 = p.hwCatTab - 3
										}
										return components.SegmentedControlFull(gtx, th, HardwarePickerTabs[3:], selRow2, p.hwCatClicks[3:], func(idx int) {
											p.hwCatTab = idx + 3
											p.hwSearchEd.SetText("")
											c.MarkDirty(app.DirtyLayout)
										})
									})
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						sz := image.Pt(leftColW, 1)
						paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
						return layout.Dimensions{Size: sz}
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if len(entries) == 0 {
							return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, "No hardware matches search filter")
								lbl.TextSize = unit.Sp(12)
								lbl.Color = th.Pal.TextMuted
								return lbl.Layout(gtx)
							})
						}
						listDims := p.hwMenuList.Layout(gtx, len(entries), func(gtx layout.Context, idx int) layout.Dimensions {
							ent := entries[idx]
							clk := p.hwItemClick(ent.ID)
							if clk.Hovered() && p.hwSelectedID != ent.ID {
								p.hwSelectedID = ent.ID
							}
							for clk.Clicked(gtx) {
								now := gtx.Now
								if now.IsZero() {
									now = time.Now()
								}
								if !twoCol || (p.hwLastClickID == ent.ID && now.Sub(p.hwLastClickTime) < 450*time.Millisecond) {
									p.hwLastClickID = ""
									p.addHardwareEntry(ent)
								} else {
									p.hwSelectedID = ent.ID
									p.hwLastClickID = ent.ID
									p.hwLastClickTime = now
								}
							}
							rowH := gtx.Dp(unit.Dp(44))
							isSelected := ent.ID == p.hwSelectedID
							return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								rect := image.Rect(0, 0, leftColW, rowH)
								if isSelected {
									paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
									paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(gtx.Dp(unit.Dp(2)), rowH)}.Op())
								} else if clk.Hovered() {
									paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
								} else if idx%2 == 1 {
									paint.FillShape(gtx.Ops, th.Pal.BgRowAlt, clip.Rect(rect).Op())
								}
								if idx < len(entries)-1 {
									paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, rowH-1), Max: image.Pt(leftColW, rowH)}.Op())
								}

								spec := fmt.Sprintf("%.0f kg · %.1fm", ent.DryMassKg, ent.LengthM)
								if ent.ThrustSLkN > 0 {
									spec = fmt.Sprintf("%.0f kN · %.0f kg", ent.ThrustSLkN, ent.DryMassKg)
								} else if ent.FuelCapacityKg > 0 {
									spec = fmt.Sprintf("%.0f kg fuel · %.1fm", ent.FuelCapacityKg, ent.LengthM)
								}
								metaParts := make([]string, 0, 3)
								if ent.Manufacturer != "" {
									metaParts = append(metaParts, ent.Manufacturer)
								}
								if ent.ATAChapter != "" {
									metaParts = append(metaParts, ent.ATAChapter)
								}
								if ent.StoreType != "" {
									metaParts = append(metaParts, ent.StoreType)
								}
								if len(metaParts) == 0 {
									metaParts = append(metaParts, ent.ID, string(ent.Mount))
								}
								subLine := strings.Join(metaParts, " · ")

								rgtx := gtx
								rgtx.Constraints = layout.Exact(rect.Max)
								layout.Inset{Left: unit.Dp(10), Right: unit.Dp(12), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical, Spacing: layout.SpaceBetween}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
												layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
													lbl := material.Body2(th.Mat, ent.Name)
													lbl.TextSize = unit.Sp(12)
													lbl.Font.Weight = font.Medium
													if isSelected {
														lbl.Font.Weight = font.SemiBold
													}
													lbl.MaxLines = 1
													lbl.Color = th.Pal.TextPrimary
													return lbl.Layout(gtx)
												}),
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
														lbl := material.Body2(th.Mat, spec)
														lbl.TextSize = unit.Sp(12)
														lbl.MaxLines = 1
														lbl.Color = th.Pal.TextSecondary
														return lbl.Layout(gtx)
													})
												}),
											)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											lbl := material.Body2(th.Mat, subLine)
											lbl.TextSize = unit.Sp(12)
											lbl.MaxLines = 1
											lbl.Color = th.Pal.TextMuted
											return lbl.Layout(gtx)
										}),
									)
								})
								return layout.Dimensions{Size: rect.Max}
							})
						})
						drawThinScrollbar(gtx, th, &p.hwMenuList, len(entries), listDims)
						if p.hwMenuList.Position.First+p.hwMenuList.Position.Count < len(entries) && listDims.Size.Y > 24 {
							fadeH := gtx.Dp(unit.Dp(14))
							fadeCol := th.Pal.BgElevated
							fadeCol.A = 190
							fadeRect := image.Rect(0, listDims.Size.Y-fadeH, leftColW-gtx.Dp(unit.Dp(6)), listDims.Size.Y)
							paint.FillShape(gtx.Ops, fadeCol, clip.Rect(fadeRect).Op())
						}
						return listDims
					}),
				)
			}

			if !twoCol {
				return layoutLeftCol(gtx)
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Rigid(layoutLeftCol),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					sz := image.Pt(1, bodyH)
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
					return layout.Dimensions{Size: sz}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					rgtx := gtx
					rgtx.Constraints = layout.Exact(image.Pt(rightColW, bodyH))
					if !hasSelected {
						paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(rightColW, bodyH)}.Op())
						return layout.Center.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "Select an item to preview")
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.TextMuted
							return lbl.Layout(gtx)
						})
					}
					return p.hwPrev.Layout(rgtx, th, selectedEntry, p.addHardwareEntry)
				}),
			)
		}),
	)
	popCall := popMacro.Stop()

	box := image.Rect(0, 0, popW, dims.Size.Y)
	popX := clampInt(centerX+gtx.Dp(unit.Dp(120)), 8, max(8, physW-popW-8))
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
		p.SelectPickedComponent(bestComp)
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
			pt = f.OriginCAD.Add(math3d.Vec3{X: mid.StationX, Y: 0, Z: mid.CenterZ})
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

// QuantizeGizmoDelta quantizes a raw drag delta when snap is enabled:
// Move and Scale quantize to 0.05 m; Rotate converts meters-of-drag (25 deg/m)
// and quantizes to 5 degrees (returning degrees for Rotate, meters for Move/Scale).
func QuantizeGizmoDelta(raw float64, mode string, snap bool) float64 {
	if mode == "rotate" {
		deg := raw * 25.0
		if snap {
			deg = math.Round(deg/5.0) * 5.0
		}
		return deg
	}
	if snap {
		return math.Round(raw/0.05) * 0.05
	}
	return raw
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
			// align sign with camera-facing direction of the rotation axis.
			viewVec := cam.Eye().Sub(origin)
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
	if fine {
		dDeg *= 0.2
	}
	return dDeg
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

	if axis >= gizmoHitPlaneXY && axis <= gizmoHitPlaneYZ && physW >= 2 && physH >= 2 {
		normal := gizmoPlaneNormal(axis, p.gizmoDragBasis)
		if hitPt, ok := intersectScreenRayWithPlane(p.ctrl.Camera, pos, physW, physH, p.gizmoDragOrigin, normal); ok {
			p.gizmoPlaneStart = hitPt
			p.gizmoPlaneHasHit = true
		}
	}

	if p.gizmoHWID != "" && p.ctrl.LiveHardware != nil {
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
	p.ctrl.ActiveGizmoAxis = axis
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
		if len(s.ContourYZ) >= 3 {
			for _, pt := range s.ContourYZ {
				wy := f.OriginCAD.Y + pt[0]
				if wy < minY {
					minY = wy
				}
				if wy > maxY {
					maxY = wy
				}
			}
		} else {
			lo := f.OriginCAD.Y - s.Width*0.5
			hi := f.OriginCAD.Y + s.Width*0.5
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
	if math.Abs(qVal) < 1e-9 || !isGizmoAxisHit(axis) || len(orig.Sections) == 0 {
		return orig, false
	}
	out := cloneFuselageSpec(orig)
	switch mode {
	case "scale":
		switch axis {
		case gizmoHitAxisX, gizmoHitAxisNegX:
			minX, maxX := fuselageBoundsX(orig)
			origLen := math.Max(maxX-minX, 0.08)
			newLen := math.Max(0.08, origLen+qVal)
			factor := newLen / origLen
			if symmetricScale {
				cx := 0.5 * (minX + maxX)
				for i := range out.Sections {
					out.Sections[i].StationX = cx + (orig.Sections[i].StationX-cx)*factor
				}
			} else if axis == gizmoHitAxisX {
				// Anchor nose (minX); stretch only aft (+X).
				for i := range out.Sections {
					out.Sections[i].StationX = minX + (orig.Sections[i].StationX-minX)*factor
				}
			} else {
				// Anchor aft (maxX); stretch only nose (-X).
				for i := range out.Sections {
					out.Sections[i].StationX = maxX - (maxX-orig.Sections[i].StationX)*factor
				}
			}
		case gizmoHitAxisY, gizmoHitAxisNegY:
			minY, maxY := fuselageBoundsY(orig)
			origW := math.Max(maxY-minY, 0.08)
			newW := math.Max(0.08, origW+qVal)
			factor := newW / origW
			if !symmetricScale {
				if axis == gizmoHitAxisY {
					// Anchor left wall (minY); stretch only right (+Y).
					out.OriginCAD.Y = minY + (orig.OriginCAD.Y-minY)*factor
				} else {
					// Anchor right wall (maxY); stretch only left (-Y).
					out.OriginCAD.Y = maxY - (maxY-orig.OriginCAD.Y)*factor
				}
			}
			for i := range out.Sections {
				out.Sections[i].Width = math.Max(0.08, orig.Sections[i].Width*factor)
				for k := range out.Sections[i].ContourYZ {
					out.Sections[i].ContourYZ[k][0] = orig.Sections[i].ContourYZ[k][0] * factor
				}
			}
		case gizmoHitAxisZ, gizmoHitAxisNegZ:
			minZ, maxZ := fuselageBoundsZ(orig)
			origH := math.Max(maxZ-minZ, 0.08)
			newH := math.Max(0.08, origH+qVal)
			factor := newH / origH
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
				out.Sections[i].Height = math.Max(0.08, orig.Sections[i].Height*factor)
				for k := range out.Sections[i].ContourYZ {
					out.Sections[i].ContourYZ[k][1] = orig.Sections[i].ContourYZ[k][1] * factor
				}
			}
		}
		return out, true
	case "rotate":
		switch axis {
		case 0:
			out.RotationDeg.X = model.NormalizeAngleDeg(orig.RotationDeg.X + qVal)
		case 1:
			out.RotationDeg.Y = model.NormalizeAngleDeg(orig.RotationDeg.Y + qVal)
		case 2:
			out.RotationDeg.Z = model.NormalizeAngleDeg(orig.RotationDeg.Z + qVal)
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
	if math.Abs(qVal) < 1e-9 || !isGizmoAxisHit(axis) || len(orig.Sections) == 0 {
		return orig, false
	}
	out := cloneWingSpec(orig)
	switch mode {
	case "scale":
		switch axis {
		case gizmoHitAxisX, gizmoHitAxisNegX:
			origRoot := math.Max(orig.Sections[0].Chord, 0.2)
			newRoot := math.Max(0.05, origRoot+qVal)
			factor := newRoot / origRoot
			if axis == gizmoHitAxisNegX {
				out.OriginCAD.X = orig.OriginCAD.X - (newRoot - origRoot)
			}
			for i := range out.Sections {
				out.Sections[i].Chord = math.Max(0.05, orig.Sections[i].Chord*factor)
			}
		case gizmoHitAxisY, gizmoHitAxisNegY:
			last := len(orig.Sections) - 1
			origSpan := math.Max(orig.Sections[last].SpanY, 0.2)
			factor := math.Max(0.05, origSpan+qVal) / origSpan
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
		switch axis {
		case 0:
			out.RotationDeg.X = model.NormalizeAngleDeg(orig.RotationDeg.X + qVal)
		case 1:
			out.RotationDeg.Y = model.NormalizeAngleDeg(orig.RotationDeg.Y + qVal)
		case 2:
			out.RotationDeg.Z = model.NormalizeAngleDeg(orig.RotationDeg.Z + qVal)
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
	if math.Abs(qVal) < 1e-9 || !isGizmoAxisHit(axis) {
		return orig, false
	}
	out := orig
	switch mode {
	case "scale":
		switch axis {
		case gizmoHitAxisX:
			newL := math.Max(0.05, orig.LengthM+qVal)
			out.LengthM = newL
			out.PositionCAD.X = orig.PositionCAD.X + 0.5*(newL-orig.LengthM)
		case gizmoHitAxisNegX:
			newL := math.Max(0.05, orig.LengthM+qVal)
			out.LengthM = newL
			out.PositionCAD.X = orig.PositionCAD.X - 0.5*(newL-orig.LengthM)
		case gizmoHitAxisY:
			newW := math.Max(0.05, orig.WidthM+qVal)
			out.WidthM = newW
			out.PositionCAD.Y = orig.PositionCAD.Y + 0.5*(newW-orig.WidthM)
		case gizmoHitAxisNegY:
			newW := math.Max(0.05, orig.WidthM+qVal)
			out.WidthM = newW
			out.PositionCAD.Y = orig.PositionCAD.Y - 0.5*(newW-orig.WidthM)
		case gizmoHitAxisZ:
			newH := math.Max(0.05, orig.HeightM+qVal)
			out.HeightM = newH
			out.PositionCAD.Z = orig.PositionCAD.Z + 0.5*(newH-orig.HeightM)
		case gizmoHitAxisNegZ:
			newH := math.Max(0.05, orig.HeightM+qVal)
			out.HeightM = newH
			out.PositionCAD.Z = orig.PositionCAD.Z - 0.5*(newH-orig.HeightM)
		}
		return out, true
	case "rotate":
		switch axis {
		case 0:
			out.RotationDeg.X = model.NormalizeAngleDeg(orig.RotationDeg.X + qVal)
		case 1:
			out.RotationDeg.Y = model.NormalizeAngleDeg(orig.RotationDeg.Y + qVal)
		case 2:
			out.RotationDeg.Z = model.NormalizeAngleDeg(orig.RotationDeg.Z + qVal)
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

func (p *ViewportPanel) previewGizmoDrag() {
	// Planar move drag (XY=3, XZ=4, YZ=5).
	if p.gizmoAxis >= gizmoHitPlaneXY && p.gizmoAxis <= gizmoHitPlaneYZ {
		qVec := math3d.Vec3{
			X: QuantizeGizmoDelta(p.gizmoAccumVec.X, "move", p.ctrl.SnapMode),
			Y: QuantizeGizmoDelta(p.gizmoAccumVec.Y, "move", p.ctrl.SnapMode),
			Z: QuantizeGizmoDelta(p.gizmoAccumVec.Z, "move", p.ctrl.SnapMode),
		}
		if p.gizmoHasLastQVec && qVec == p.gizmoLastQVec {
			return
		}
		p.gizmoHasLastQVec = true
		p.gizmoLastQVec = qVec
		p.gizmoPreviewDelta = qVec
		if p.ctrl.TranslatePreviewComponentInPlace(p.gizmoComp, p.gizmoHWID, qVec) {
			return
		}
		if p.gizmoHasOrigHW && p.gizmoHWID != "" && p.ctrl.LiveHardware != nil {
			hwClone := p.ctrl.LiveHardware.Clone()
			if it := hwClone.Find(p.gizmoHWID); it != nil {
				if next, ok := applyHardwareGizmoTranslateVec(p.gizmoOrigHW, qVec); ok {
					*it = next
				} else {
					*it = p.gizmoOrigHW
				}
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
			fIdx := sel - 1
			if clone, err := cur.Clone(); err == nil {
				if next, ok := applyFuselageGizmoTranslateVec(p.gizmoOrigFus, qVec); ok {
					clone.Geometry.Fuselages[fIdx] = next
				} else {
					clone.Geometry.Fuselages[fIdx] = cloneFuselageSpec(p.gizmoOrigFus)
				}
				p.ctrl.SetPreviewModel(clone)
			}
			return
		}
		if p.gizmoHasOrigWng {
			if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
				if clone, err := cur.Clone(); err == nil {
					if next, ok := applyWingGizmoTranslateVec(p.gizmoOrigWing, qVec); ok {
						clone.Geometry.Wings[wIdx] = next
					} else {
						clone.Geometry.Wings[wIdx] = cloneWingSpec(p.gizmoOrigWing)
					}
					p.ctrl.SetPreviewModel(clone)
				}
			}
		}
		return
	}

	qVal := QuantizeGizmoDelta(p.gizmoAccumM, p.gizmoMode, p.ctrl.SnapMode)
	if p.gizmoHasLastQVal && qVal == p.gizmoLastQVal {
		return
	}
	p.gizmoHasLastQVal = true
	p.gizmoLastQVal = qVal

	// Sub-millisecond 120+ FPS fast path for GizmoMove drags: translates only the
	// dragged component's vertices in-place without NURBS/BVH/DFM re-tessellation.
	if p.gizmoMode == "move" && p.gizmoAxis >= 0 && p.gizmoAxis <= 2 {
		var delta math3d.Vec3
		switch p.gizmoAxis {
		case 0:
			delta.X = qVal
		case 1:
			delta.Y = qVal
		case 2:
			delta.Z = qVal
		}
		p.gizmoPreviewDelta = delta
		if p.ctrl.TranslatePreviewComponentInPlace(p.gizmoComp, p.gizmoHWID, delta) {
			return
		}
	}

	if p.gizmoHasOrigHW && p.gizmoHWID != "" && p.ctrl.LiveHardware != nil {
		hwClone := p.ctrl.LiveHardware.Clone()
		if it := hwClone.Find(p.gizmoHWID); it != nil {
			next, ok := applyHardwareGizmoTransform(p.gizmoOrigHW, p.gizmoMode, p.gizmoAxis, qVal)
			if ok {
				*it = next
			} else {
				*it = p.gizmoOrigHW
			}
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
		fIdx := sel - 1
		clone, err := cur.Clone()
		if err != nil {
			return
		}
		next, ok := applyFuselageGizmoTransformOpts(p.gizmoOrigFus, fIdx, p.gizmoMode, p.gizmoAxis, qVal, p.gizmoAltSymmetric)
		if ok {
			clone.Geometry.Fuselages[fIdx] = next
		} else {
			clone.Geometry.Fuselages[fIdx] = cloneFuselageSpec(p.gizmoOrigFus)
		}
		p.ctrl.SetPreviewModel(clone)
		return
	}
	if p.gizmoHasOrigWng {
		if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
			clone, err := cur.Clone()
			if err != nil {
				return
			}
			next, ok := applyWingGizmoTransform(p.gizmoOrigWing, p.gizmoMode, p.gizmoAxis, qVal)
			if ok {
				clone.Geometry.Wings[wIdx] = next
			} else {
				clone.Geometry.Wings[wIdx] = cloneWingSpec(p.gizmoOrigWing)
			}
			p.ctrl.SetPreviewModel(clone)
		}
	}
}

func (p *ViewportPanel) finishGizmoDrag(commit bool) {
	axis := p.gizmoAxis
	comp := p.gizmoComp
	hwID := p.gizmoHWID
	mode := p.gizmoMode
	qVal := QuantizeGizmoDelta(p.gizmoAccumM, mode, p.ctrl.SnapMode)
	qVec := math3d.Vec3{
		X: QuantizeGizmoDelta(p.gizmoAccumVec.X, "move", p.ctrl.SnapMode),
		Y: QuantizeGizmoDelta(p.gizmoAccumVec.Y, "move", p.ctrl.SnapMode),
		Z: QuantizeGizmoDelta(p.gizmoAccumVec.Z, "move", p.ctrl.SnapMode),
	}
	origFus, hasFus := p.gizmoOrigFus, p.gizmoHasOrigFus
	origWing, hasWing := p.gizmoOrigWing, p.gizmoHasOrigWng
	origHW, hasHW := p.gizmoOrigHW, p.gizmoHasOrigHW

	// Always restore the in-place preview before either reverting (Cancel)
	// or committing ONE coalesced Undo command (Release). Never wipes Redo on Cancel!
	p.restoreGizmoPreviewToOrig()

	altSym := p.gizmoAltSymmetric
	p.gizmoAxis = -1
	p.gizmoAltSymmetric = false
	p.gizmoComp = 0
	p.gizmoHWID = ""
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
	p.ctrl.ActiveGizmoAxis = -1

	if commit && axis >= gizmoHitPlaneXY && axis <= gizmoHitPlaneYZ {
		planeName := gizmoPlaneName(axis)
		if hasHW && hwID != "" {
			if next, ok := applyHardwareGizmoTranslateVec(origHW, qVec); ok {
				p.ctrl.UpdateHardwareItem(hwID, func(it *hardware.HardwareItem) {
					*it = next
				})
				return
			}
		} else if hasFus && comp > 0 {
			fIdx := int(comp) - 1
			if next, ok := applyFuselageGizmoTranslateVec(origFus, qVec); ok {
				cmd := &model.FuncCommand{
					CmdID: fmt.Sprintf("gizmo-move-fus-%d-%s", fIdx, planeName),
					Desc:  fmt.Sprintf("Move %s on %s plane", origFus.Name, planeName),
					Paths: []string{"geometry.fuselages", "ref"},
					DoFn: func(m *model.AircraftModel) error {
						if fIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(next)
						}
						app.RecomputeReferenceGeom(m)
						return nil
					},
					UndoFn: func(m *model.AircraftModel) error {
						if fIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(origFus)
						}
						app.RecomputeReferenceGeom(m)
						return nil
					},
				}
				_ = p.ctrl.CommitEditInteractive(cmd)
				return
			}
		} else if hasWing && comp > 0 {
			cur := p.ctrl.Store.Snapshot()
			wIdx := int(comp) - len(cur.Geometry.Fuselages) - 1
			if wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
				if next, ok := applyWingGizmoTranslateVec(origWing, qVec); ok {
					cmd := &model.FuncCommand{
						CmdID: fmt.Sprintf("gizmo-move-wing-%d-%s", wIdx, planeName),
						Desc:  fmt.Sprintf("Move %s on %s plane", origWing.Name, planeName),
						Paths: []string{"geometry.wings", "ref"},
						DoFn: func(m *model.AircraftModel) error {
							if wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = cloneWingSpec(next)
							}
							app.RecomputeReferenceGeom(m)
							return nil
						},
						UndoFn: func(m *model.AircraftModel) error {
							if wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = cloneWingSpec(origWing)
							}
							app.RecomputeReferenceGeom(m)
							return nil
						},
					}
					_ = p.ctrl.CommitEditInteractive(cmd)
					return
				}
			}
		}
	} else if commit && isGizmoAxisHit(axis) {
		axisName := gizmoAxisLabel(axis)
		if hasHW && hwID != "" {
			if next, ok := applyHardwareGizmoTransform(origHW, mode, axis, qVal); ok {
				p.ctrl.UpdateHardwareItem(hwID, func(it *hardware.HardwareItem) {
					*it = next
				})
				return
			}
		} else if hasFus && comp > 0 {
			fIdx := int(comp) - 1
			if next, ok := applyFuselageGizmoTransformOpts(origFus, fIdx, mode, axis, qVal, altSym); ok {
				cmd := &model.FuncCommand{
					CmdID: fmt.Sprintf("gizmo-%s-fus-%d-%s", mode, fIdx, axisName),
					Desc:  fmt.Sprintf("%s %s along %s", strings.ToUpper(mode[:1])+mode[1:], origFus.Name, axisName),
					Paths: []string{"geometry.fuselages", "ref"},
					DoFn: func(m *model.AircraftModel) error {
						if fIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(next)
						}
						app.RecomputeReferenceGeom(m)
						return nil
					},
					UndoFn: func(m *model.AircraftModel) error {
						if fIdx < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(origFus)
						}
						app.RecomputeReferenceGeom(m)
						return nil
					},
				}
				_ = p.ctrl.CommitEditInteractive(cmd)
				return
			}
		} else if hasWing && comp > 0 {
			cur := p.ctrl.Store.Snapshot()
			wIdx := int(comp) - len(cur.Geometry.Fuselages) - 1
			if wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
				if next, ok := applyWingGizmoTransform(origWing, mode, axis, qVal); ok {
					cmd := &model.FuncCommand{
						CmdID: fmt.Sprintf("gizmo-%s-wing-%d-%s", mode, wIdx, axisName),
						Desc:  fmt.Sprintf("%s %s along %s", strings.ToUpper(mode[:1])+mode[1:], origWing.Name, axisName),
						Paths: []string{"geometry.wings", "ref"},
						DoFn: func(m *model.AircraftModel) error {
							if wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = cloneWingSpec(next)
							}
							app.RecomputeReferenceGeom(m)
							return nil
						},
						UndoFn: func(m *model.AircraftModel) error {
							if wIdx < len(m.Geometry.Wings) {
								m.Geometry.Wings[wIdx] = cloneWingSpec(origWing)
							}
							app.RecomputeReferenceGeom(m)
							return nil
						},
					}
					_ = p.ctrl.CommitEditInteractive(cmd)
					return
				}
			}
		}
	}
	p.ctrl.RebuildScene()
	p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
}

// SimulateGizmoDrag runs a full begin -> preview -> finish(commit) gizmo drag
// sequence on the currently selected component or hardware item (used by tests).
func (p *ViewportPanel) SimulateGizmoDrag(axis int, deltaM float64, commit bool) {
	p.beginGizmoDrag(axis)
	p.gizmoAccumM = deltaM
	p.previewGizmoDrag()
	p.finishGizmoDrag(commit)
}

func (p *ViewportPanel) applyGizmoDrag(axis int, deltaM float64) {
	p.SimulateGizmoDrag(axis, deltaM, true)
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
	lbl := material.Body2(th.Mat, strings.Join(lines, "\n"))
	lbl.TextSize = unit.Sp(12.5)
	lbl.Color = th.Pal.TextPrimary
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
}

func unprojectScreenToPlaneZ(cam camera.State, pos f32.Point, w, h int, planeZ float64) (math3d.Vec3, bool) {
	if w <= 0 || h <= 0 {
		return math3d.Vec3{}, false
	}
	eye := cam.Eye()
	fwd, right, up := cam.Basis()
	ndcX := (float64(pos.X)/float64(w))*2.0 - 1.0
	ndcY := 1.0 - (float64(pos.Y)/float64(h))*2.0
	aspect := float64(w) / float64(h)

	var rayOrigin, rayDir math3d.Vec3
	if cam.Proj == camera.Orthographic {
		halfH := cam.OrthoHalfH
		if halfH <= 0.1 {
			halfH = 6.0
		}
		halfW := halfH * aspect
		rayOrigin = eye.Add(right.Scale(ndcX * halfW)).Add(up.Scale(ndcY * halfH))
		rayDir = fwd
	} else {
		fovRad := cam.FOVDeg * math.Pi / 180.0
		if fovRad <= 0.05 {
			fovRad = 40.0 * math.Pi / 180.0
		}
		tanHalf := math.Tan(fovRad * 0.5)
		rayOrigin = eye
		rawDir := fwd.Add(right.Scale(ndcX * aspect * tanHalf)).Add(up.Scale(ndcY * tanHalf))
		rayDir = rawDir.Scale(1.0 / math.Max(rawDir.Norm(), 1e-9))
	}
	if math.Abs(rayDir.Z) < 1e-5 {
		return cam.Target, true
	}
	t := (planeZ - rayOrigin.Z) / rayDir.Z
	if t <= 0 {
		return cam.Target, false
	}
	return rayOrigin.Add(rayDir.Scale(t)), true
}

func (p *ViewportPanel) tryBeginWingNodeDrag(pos f32.Point, physW, physH int) bool {
	handles := p.selectedWingNodeHandles()
	bestIdx := -1
	bestDist := float32(18.0)
	for i, h := range handles {
		sp, ok := projectWorldToScreen(p.ctrl.Camera, h.pos3D, physW, physH)
		if !ok {
			continue
		}
		d := float32(math.Hypot(float64(sp.X-pos.X), float64(sp.Y-pos.Y)))
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return false
	}
	m := p.ctrl.Store.Snapshot()
	if m == nil || handles[bestIdx].wingIdx < 0 || handles[bestIdx].wingIdx >= len(m.Geometry.Wings) {
		return false
	}
	p.wingNodeDragIdx = bestIdx
	p.wingNodeWingIdx = handles[bestIdx].wingIdx
	p.wingNodeCur = handles[bestIdx]
	p.wingNodeOrigWing = cloneWingSpec(m.Geometry.Wings[p.wingNodeWingIdx])
	p.wingNodeStartPos = pos
	return true
}

func (p *ViewportPanel) computeWingFromNodeDrag(pos f32.Point, physW, physH int) model.WingSpec {
	next := cloneWingSpec(p.wingNodeOrigWing)
	sIdx := p.wingNodeCur.secIdx
	if sIdx < 0 || sIdx >= len(next.Sections) {
		return next
	}
	dxPx := float64(pos.X - p.wingNodeStartPos.X)
	dyPx := float64(pos.Y - p.wingNodeStartPos.Y)
	dX := ProjectGizmoAxisDelta(p.ctrl.Camera, p.wingNodeCur.pos3D, 0, dxPx, dyPx, physW, physH, false)
	dY := ProjectGizmoAxisDelta(p.ctrl.Camera, p.wingNodeCur.pos3D, 1, dxPx, dyPx, physW, physH, false)
	dZ := ProjectGizmoAxisDelta(p.ctrl.Camera, p.wingNodeCur.pos3D, 2, dxPx, dyPx, physW, physH, false)

	switch p.wingNodeCur.kind {
	case "te":
		next.Sections[sIdx].Chord = math.Max(0.25, next.Sections[sIdx].Chord+dX)
	case "le":
		if sIdx == 0 {
			next.OriginCAD.X += dX
			next.OriginCAD.Z += dZ
		} else {
			prev := next.Sections[sIdx-1]
			newSpan := math.Max(prev.SpanY+0.25, next.Sections[sIdx].SpanY+dY)
			next.Sections[sIdx].SpanY = newSpan
			spanDelta := math.Max(0.25, newSpan-prev.SpanY)
			baseX := math.Tan(prev.SweepRad) * math.Max(0.25, p.wingNodeOrigWing.Sections[sIdx].SpanY-prev.SpanY)
			next.Sections[sIdx-1].SweepRad = clampF64(math.Atan2(baseX+dX, spanDelta), -1.1, 1.35)
		}
	case "thick":
		baseT := next.Sections[sIdx].Airfoil.ThickMax
		if baseT <= 0 {
			baseT = 0.08
		}
		next.Sections[sIdx].Airfoil.ThickMax = clampF64(baseT+dZ*0.15, 0.03, 0.22)
	}
	return next
}

func (p *ViewportPanel) previewWingNodeDrag(pos f32.Point, physW, physH int) {
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || p.wingNodeWingIdx < 0 || p.wingNodeWingIdx >= len(cur.Geometry.Wings) {
		return
	}
	clone, err := cur.Clone()
	if err != nil {
		return
	}
	clone.Geometry.Wings[p.wingNodeWingIdx] = p.computeWingFromNodeDrag(pos, physW, physH)
	p.ctrl.SetPreviewModel(clone)
}

func (p *ViewportPanel) finishWingNodeDrag(pos f32.Point, physW, physH int, commit bool) {
	wIdx := p.wingNodeWingIdx
	orig := cloneWingSpec(p.wingNodeOrigWing)
	var updated model.WingSpec
	if commit {
		updated = p.computeWingFromNodeDrag(pos, physW, physH)
	}
	p.ctrl.ClearPreview()
	p.wingNodeDragIdx = -1
	if !commit {
		return
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-node-%d-%s", wIdx, p.wingNodeCur.label),
		Desc:  fmt.Sprintf("Edit %s %s", orig.Name, p.wingNodeCur.label),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(updated)
				app.RecomputeReferenceGeom(am)
			}
			return nil
		},
		UndoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(orig)
				app.RecomputeReferenceGeom(am)
			}
			return nil
		},
	}
	_ = p.ctrl.CommitEditInteractive(cmd)
}
