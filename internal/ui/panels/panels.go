// Package panels implements all interactive engineering workbench panels for
// Aperture's 5 modern workspaces (Model, Analyze, Fly, Optimize, Export).
package panels

import (
	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/gpu"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
	"image"
	"math"
	"sync"
	"time"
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
	vp := NewViewportPanel(ctrl)
	studio := NewRenderStudioPanel(ctrl)
	AttachSharedStudioVulkan(vp, studio)
	reg := map[dock.PanelID]dock.Panel{
		"viewport":         vp,
		"render_studio":    studio,
		"loop_editor":      NewLoopEditorPanel(ctrl),
		"ide_propgrid":     NewIDEPropertyGridPanel(ctrl, defSchema),
		"aero_deck":        &AeroDeckPanel{ctrl: ctrl},
		"aero_polars":      &AeroPolarPanel{ctrl: ctrl},
		"airfoil_editor":   NewAirfoilEditorPanel(ctrl),
		"mission_perf":     NewMissionPanel(ctrl),
		"prop_schematic":   NewPropSchematicPanel(ctrl),
		"struct_vn":        &StructVnPanel{ctrl: ctrl},
		"packaging_check":  NewPackagingCheckPanel(ctrl),
		"flight_pfd":       &FlightPFDPanel{ctrl: ctrl},
		"cockpit_systems":  NewCockpitSystemsPanel(ctrl),
		"fcs_graph":        &FCSGraphPanel{ctrl: ctrl},
		"ironbird_studio":  NewIronBirdBusPanel(ctrl),
		"flight_telemetry": &TelemetryStripPanel{ctrl: ctrl},
		"flight_splane":    &SPlanePanel{ctrl: ctrl},
		"blueprint_sheet":  &BlueprintSheetPanel{ctrl: ctrl, zoom: 1.0, showOML: true, showDims: true, showChrome: true, showStruct: true},
		"blueprint_dfm":    &BlueprintDFMPanel{ctrl: ctrl},
		"plm_requirements": &PLMRequirementsPanel{ctrl: ctrl},
		"radar_rcs_polar":  &RadarRCSPolarPanel{ctrl: ctrl},
		"radar_bvr_audit":  &RadarBVRAuditPanel{ctrl: ctrl},
		"lidar_stealth":    NewLiDARStealthPanel(ctrl),
		"evo_studio":         &EvoStudioPanel{ctrl: ctrl},
		"trade_study":        NewTradeStudyPanel(ctrl),
		"user_plugins":       NewUserPluginsPanel(ctrl),
		"enterprise_reviews": NewEnterpriseReviewsPanel(ctrl),
		"enterprise_signoff": NewEnterpriseSignOffPanel(ctrl),
		"enterprise_library": NewEnterpriseLibraryPanel(ctrl),
	}
	RegisterWave6Panels(reg, ctrl)
	RegisterWave8Panels(reg, ctrl)
	return reg
}

type viewportCacheKey struct {
	sceneVersion    uint64
	camera          camera.State
	shading         swrast.ShadingMode
	viewportShading gpuvk.ViewportShadingMode
	colormap        string
	showMachCone    bool
	showRCSOverlay  bool
	showMarkers     bool
	showTriad       bool
	hideGizmo       bool
	hideLoops       bool
	sliceActive     bool
	sliceX          float32
	focusCompID     uint32
	focusSymCompID  uint32
	focusDimQuant   uint16
	physW           int
	physH           int
	darkTheme       bool
	ssaa2x          bool
	fxaa            bool
}

// LiveRTMaxSamples is the progressive accumulation cap for the real-time
// Vulkan Compute path tracer; once reached, frame invalidation stops for zero idle GPU burn.
const LiveRTMaxSamples = 64

// ViewportPanel renders the physical-pixel 1:1 pure, unobstructed 3D CAD/CAE
// viewport using hardware Vulkan 4x MSAA (gpuvk) as primary backend with
// automatic fallback to cached software rasterization (swrast). All viewport
// controls live in the docked top tool ribbon and bottom status bar.
type ViewportPanel struct {
	ctrl        *app.Controller
	renderMu    sync.Mutex
	vk          *gpuvk.Renderer
	backend     ViewportBackend
	backendID   string
	vkTried     bool
	vkImg       *image.RGBA
	fb          *swrast.Framebuffer
	cacheValid     bool
	cacheKey       viewportCacheKey
	cachedOp       paint.ImageOp
	zeroCopy       *viewport.ZeroCopyBridge
	blurCache        swrast.BackdropBlurCache
	blurSeq          uint64
	cachedBlurImgSeq uint64
	cachedBlurOpSeq  uint64
	cachedSharpImg   *image.RGBA
	cachedBlurImg    *image.RGBA
	cachedBlurOp     paint.ImageOp
	cachedBlurSize   image.Point
	floatingShell    bool
	leftInsetPx      int
	rightInsetPx     int
	lastAspect     float64
	lastW          int
	lastH          int
	lastFlyTime    time.Time
	lastScrollTime time.Time

	focusTag               int
	hoverPickPos           f32.Point
	hoverPickTime          time.Time
	hoverPickPending       bool
	hoverPickWakeScheduled bool
	hoverPickPendingPos    f32.Point
	hoverPickLastMove      time.Time

	dragging             bool
	panMode              bool
	rightButtonDown      bool
	rightPanStarted      bool
	pressOnEmpty         bool
	dragMovedPx          float64
	pressPos             f32.Point
	pressTime            time.Time
	stationNodeHoverKind string
	stationNodeHoverIdx  int
	fusNodeDragKind        string // "", "station", "cap_front", "cap_rear", "ring_y", "ring_z_top", "ring_z_bot"
	fusNodeDragFusIdx      int
	fusNodeDragStaIdx      int
	fusNodeDragStart       f32.Point
	fusNodeDragAnchor      math3d.Vec3
	fusNodeDragOrigFus     model.FuselageSpec
	fusNodeDragMoved       bool
	fusNodeDragOrigCapType string
	fusNodeDragOrigCapLen  float64
	fusNodeDragCapType     string
	fusNodeDragPullLen     float64
	fusNodeDragDimVal      float64
	fusCapTargetRear       bool
	fusCapLastActiveSta    int
	marqueeActive     bool
	marqueeStart      f32.Point
	marqueeEnd        f32.Point
	gizmoAxis         int // -1 = none, 0..2 = +X/+Y/+Z, 3..5 = XY/XZ/YZ, 6..8 = -X/-Y/-Z
	gizmoHoverAxis    int // -1 = none, 0..2 axes, 3..5 planes, 6..8 neg scale axes
	gizmoComp         uint32
	gizmoHWID         string
	gizmoMode         string // "move" | "scale" | "rotate"
	gizmoAltSymmetric bool   // Alt held during scale drag for symmetric center-scale
	gizmoFreeRotate   bool   // Shift held during rotate drag to bypass angle snap
	gizmoFineDrag     bool   // Shift held during any gizmo drag for fine precision
	gizmoShiftKeyHeld bool   // Live Shift key state tracked during active drag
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
	gizmoMultiComps   []uint32
	gizmoMultiHWIDs   []string
	gizmoOrigFuses    map[int]model.FuselageSpec
	gizmoOrigWings    map[int]model.WingSpec
	gizmoOrigHWs      map[string]hardware.HardwareItem
	wingNodeDragIdx   int // -1 when idle
	wingNodeHoverIdx  int // -1 when idle
	wingNodeFineDrag  bool
	wingNodeOrigWing  model.WingSpec
	wingNodeOrigCtrls []model.ControlSurfaceSpec
	wingNodeWingIdx   int
	wingNodeCur       wingNodeHandle
	wingNodeStartPos  f32.Point
	lastPos           f32.Point

	// Right-click viewport context menu state
	ctxMenuOpen   bool
	ctxMenuPos    image.Point
	ctxMenuOnPart bool
	ctxMenuRect   image.Rectangle
	ctxMenuClicks [14]widget.Clickable

	// Docked bottom viewport tool strip controls (retained widget state)
	hudAddPart      widget.Clickable
	hudAddHardware  widget.Clickable
	hudShadingClicks [3]widget.Clickable
	hudXRay          widget.Clickable
	hudConsole       widget.Clickable
	focusUnfocus    widget.Clickable
	measureClear    widget.Clickable
	measureClose    widget.Clickable
	cyclesPresets   [4]widget.Clickable
	cyclesRerender  widget.Clickable
	cyclesCancel    widget.Clickable
	cyclesClose     widget.Clickable
	cyclesImgPtr    *image.RGBA
	cyclesImgOp     paint.ImageOp
	addMenuOpen     bool
	addPartClicks   [16]widget.Clickable
	mirrorMenuOpen  bool
	mirrorClicks    [4]widget.Clickable
	hwMenuOpen      bool
	hwCatTab        int
	hwCatClicks   [6]widget.Clickable
	hwSearchEd    widget.Editor
	hwSearchClear widget.Clickable
	hwLicenseBtn    widget.Clickable
	hwMenuList      widget.List
	hwItemClicks    map[string]*widget.Clickable
	hwSelectedID    string
	hwLastClickID   string
	hwLastClickTime time.Time
	hwPrev          hwPreview3D

	// Workstation viewport overlays (ViewCube, Section Cut, Gizmo nudge) & split/quad modes.
	ov     viewportOverlayWidgets
	ws     viewportWorkspaceWidgets
	wave56 viewportWave56State
}

// SetAddMenuOpen opens or closes the floating + Add Part popover (used by tests & UI).
func (p *ViewportPanel) SetAddMenuOpen(open bool) {
	p.addMenuOpen = open
	if open {
		p.hwMenuOpen = false
		p.ctxMenuOpen = false
		p.mirrorMenuOpen = false
	}
}

// SetMirrorMenuOpen opens or closes the docked Mirror tool popover.
func (p *ViewportPanel) SetMirrorMenuOpen(open bool) {
	p.mirrorMenuOpen = open
	if open {
		p.addMenuOpen = false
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
		p.mirrorMenuOpen = false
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
		p.mirrorMenuOpen = false
		if p.ctrl != nil {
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

// DismissOpenPopups closes any open viewport context menu, add/hardware/mirror
// popover, or Cycles Studio overlay and reports whether anything was dismissed.
func (p *ViewportPanel) DismissOpenPopups() bool {
	if p == nil {
		return false
	}
	closed := false
	if p.ctxMenuOpen || p.addMenuOpen || p.hwMenuOpen || p.mirrorMenuOpen {
		p.ctxMenuOpen = false
		p.addMenuOpen = false
		p.mirrorMenuOpen = false
		p.SetHardwareMenuOpen(false)
		closed = true
	}
	if p.ctrl != nil && p.ctrl.IsCyclesOverlayOpen() {
		p.ctrl.CloseCyclesOverlay()
		closed = true
	}
	if closed && p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
	return closed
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
	return applyFineDelta(deltaM, finePrecision)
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
		p.ctrl.SetSelection(0, hwID, true)
	} else {
		p.ctrl.SetSelection(compID, "", true)
	}
}

// TogglePickedComponent toggles a picked 3D component or hardware item in the
// multi-selection set (Shift+Click behavior).
func (p *ViewportPanel) TogglePickedComponent(compID uint32) {
	if p.ctrl == nil || compID == 0 {
		return
	}
	if hwID := p.ctrl.ResolveHardwareIDByCompID(compID); hwID != "" {
		p.ctrl.ToggleSelection(0, hwID, true)
	} else {
		p.ctrl.ToggleSelection(compID, "", true)
	}
}

// NewViewportPanel constructs a 3D CAD/CAE viewport panel backed by Vulkan 4x MSAA
// with automatic software rasterizer fallback.
func NewViewportPanel(ctrl *app.Controller) *ViewportPanel {
	return newViewportPanel(ctrl)
}

func newViewportPanel(ctrl *app.Controller) *ViewportPanel {
	p := &ViewportPanel{
		ctrl:                ctrl,
		gizmoAxis:           -1,
		gizmoHoverAxis:      -1,
		wingNodeDragIdx:     -1,
		wingNodeHoverIdx:    -1,
		fusNodeDragFusIdx:   -1,
		fusNodeDragStaIdx:   -1,
		fusCapLastActiveSta: -1,
	}
	p.ensureVulkan()
	return p
}

// Close releases any GPU renderer resources owned by the ViewportPanel.
func (p *ViewportPanel) Close() error {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	return p.closeBackendLocked()
}

func (p *ViewportPanel) ensureVulkan() {
	if p.vkTried {
		return
	}
	p.vkTried = true
	res := newNativePlatformBackend()
	p.backend = res.Renderer
	p.vk = res.Vulkan
	p.backendID = res.BackendID
	if p.ctrl != nil {
		if res.Renderer != nil {
			p.ctrl.RenderBackendLabel = p.ctrl.FormatRenderBackendLabel(res.StatusLabel)
		} else if p.ctrl.RenderBackendLabel == "" {
			p.ctrl.RenderBackendLabel = p.ctrl.FormatRenderBackendLabel(res.StatusLabel)
		}
	}
}

func (p *ViewportPanel) pickAt(x, y int) (uint32, uint32) {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	return p.pickAtLocked(x, y)
}

func (p *ViewportPanel) pickAtLocked(x, y int) (uint32, uint32) {
	if backend := p.activeBackendLocked(); backend != nil {
		return backend.PickAt(x, y)
	}
	if p.fb != nil {
		return p.fb.PickAt(x, y)
	}
	return 0, 0
}

func (p *ViewportPanel) ID() dock.PanelID { return "viewport" }

func (p *ViewportPanel) Title() string { return "3D Viewport" }

// ensureFrostedBackdropLocked lazily computes the 1/2-res frosted backdrop blur
// only when a Liquid Glass consumer actually requests it, eliminating ~0.8ms of
// CPU Kawase blur per orbit frame when only the sharp framebuffer is needed.
func (p *ViewportPanel) ensureFrostedBackdropLocked() {
	if p.cachedSharpImg != nil && p.cachedBlurImgSeq != p.blurSeq {
		if frosted := p.blurCache.GetLightFrosted(p.cachedSharpImg, p.blurSeq); frosted != nil {
			p.cachedBlurImg = frosted
			p.cachedBlurImgSeq = p.blurSeq
		}
	}
}

// cachedSharpBackdrop returns only the zero-copy sharp viewport framebuffer
// without triggering CPU frosted blur computation (used by ViewCube).
func (p *ViewportPanel) cachedSharpBackdrop() (*image.RGBA, uint64, image.Point) {
	if p == nil {
		return nil, 0, image.Point{}
	}
	p.renderMu.Lock()
	sharp := p.cachedSharpImg
	ver := p.blurSeq
	sz := p.cachedBlurSize
	p.renderMu.Unlock()
	return sharp, ver, sz
}

// CachedBackdrop returns the cached 1/4-res blurred viewport backdrop and its
// full viewport pixel size for zero-cost Liquid Glass overlay compositing.
func (p *ViewportPanel) CachedBackdrop() (paint.ImageOp, image.Point) {
	if p == nil {
		return paint.ImageOp{}, image.Point{}
	}
	p.renderMu.Lock()
	p.ensureFrostedBackdropLocked()
	if p.cachedBlurImg != nil && p.cachedBlurOpSeq != p.blurSeq {
		p.cachedBlurOp = paint.NewImageOp(p.cachedBlurImg)
		p.cachedBlurOpSeq = p.blurSeq
	}
	blurOp := p.cachedBlurOp
	blurSz := p.cachedBlurSize
	p.renderMu.Unlock()
	return blurOp, blurSz
}

// CachedBackdropRGBA returns the cached 1/4-res blurred RGBA image, its
// monotonic render version, and full viewport pixel size for Snell's Law
// Liquid Glass lens compositing with 0 ms idle CPU/GPU cost.
func (p *ViewportPanel) CachedBackdropRGBA() (*image.RGBA, uint64, image.Point) {
	if p == nil {
		return nil, 0, image.Point{}
	}
	p.renderMu.Lock()
	p.ensureFrostedBackdropLocked()
	img := p.cachedBlurImg
	ver := p.blurSeq
	sz := p.cachedBlurSize
	p.renderMu.Unlock()
	return img, ver, sz
}

// CachedBackdropSources returns the direct zero-copy sharp rendered viewport
// framebuffer, the cached lightly frosted backdrop, the monotonic render
// version, and full viewport pixel size for V4 Snell's Law Liquid Glass optics
// (0 ms idle CPU/GPU cost).
func (p *ViewportPanel) CachedBackdropSources() (sharp, frosted *image.RGBA, version uint64, fullSize image.Point) {
	if p == nil {
		return nil, nil, 0, image.Point{}
	}
	p.renderMu.Lock()
	if !p.dragging || p.cachedBlurImg == nil {
		p.ensureFrostedBackdropLocked()
	}
	sharp = p.cachedSharpImg
	frosted = p.cachedBlurImg
	version = p.blurSeq
	fullSize = p.cachedBlurSize
	p.renderMu.Unlock()
	return sharp, frosted, version, fullSize
}

// SetFloatingShellOverlay configures whether the outer workbench shell hosts
// floating Liquid Glass sidebars/pills over a full-bleed 3D viewport, along
// with safe left/right pixel insets so viewport HUDs and ViewCube never collide.
func (p *ViewportPanel) SetFloatingShellOverlay(active bool, leftInsetPx, rightInsetPx int) {
	if p == nil {
		return
	}
	p.floatingShell = active
	p.leftInsetPx = max(0, leftInsetPx)
	p.rightInsetPx = max(0, rightInsetPx)
}

func (p *ViewportPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.renderMu.Lock()
	p.ensureVulkan()
	p.renderMu.Unlock()
	physW, physH := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	if physW < 8 || physH < 8 {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	headerH := 0
	if !p.floatingShell && !p.ctrl.LiveFlyActive && physW >= 320 && physH >= 180 {
		headerH = p.layoutViewportHeaderBar(gtx, th, physW)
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

// SetExternalTextureRegistry attaches a santokki GPU ExternalTextureRegistry to
// the viewport's zero-copy presentation bridge.
func (p *ViewportPanel) SetExternalTextureRegistry(reg *gpu.ExternalTextureRegistry, texID gpu.ExternalTextureID) {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	if p.zeroCopy != nil {
		p.zeroCopy.Close()
	}
	p.zeroCopy = viewport.NewZeroCopyBridge(reg, texID, nil)
	p.cacheValid = false
}

// ZeroCopyBridge returns the viewport's active zero-copy presentation bridge.
func (p *ViewportPanel) ZeroCopyBridge() *viewport.ZeroCopyBridge {
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	return p.zeroCopy
}
