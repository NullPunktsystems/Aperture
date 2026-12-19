package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/santokki/widget/material"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
	coreoverlays "github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport/overlays"
)

// viewportOverlayWidgets holds retained Gio widget state for the shared ViewCube/HUD
// overlays, Section Cut slider bar, and direct gizmo nudge controls.
type viewportOverlayWidgets struct {
	hud        coreoverlays.OverlayHUD
	canvasCtrl viewport.CanvasController

	secSlider widget.Float
	secDec    widget.Clickable
	secInc    widget.Clickable
	secOff    widget.Clickable

	frameClick        widget.Clickable
	angleSnapClick    widget.Clickable
	attachSnapClick   widget.Clickable
	gizmoPivotValid   bool
	gizmoPivotOrigin  math3d.Vec3
	wingShapeToggle       widget.Clickable
	wingLastClickComp     uint32
	wingLastClickTime     time.Time
	wingLastClickPos      f32.Point
	fuselageShapeToggle   widget.Clickable
	fusCapEndToggle       widget.Clickable
	fusCapTypeClicks      [4]widget.Clickable
	fuselageLastClickComp uint32
	fuselageLastClickTime time.Time
	fuselageLastClickPos  f32.Point
	bpCachedImg           *image.NRGBA
	bpImageOp             paint.ImageOp

	// Retained per-viewport caches to eliminate per-frame allocations & redundant projections.
	viewCubeAspect      float64
	viewCubeCBInit      bool
	viewCubeCB          coreoverlays.ViewCubeCallbacks
	canvasCBInit        bool
	canvasCB            viewport.CanvasCallbacks
	canvasPhysW         int
	canvasPhysH         int
	gizmoDragBaseValid  bool
	gizmoDragBaseComp   uint32
	gizmoDragBaseHWID   string
	gizmoDragBaseOrigin math3d.Vec3
	cubeBackdropVer     uint64
	cubeBackdropScene   uint64
	cubeBackdropSize    image.Point
	cubeBackdropDark    bool
	cubeBackdropAt      time.Time
	snapCache           viewportSnapNodeCache
	gizmoCache          viewportGizmoCache
	pointCache          viewportPointHandleCache
	cgnpCache           viewportCGNPCache
}

type cadOverlayPalette struct {
	signalOrange color.NRGBA
	signalTint   color.NRGBA
	crimson      color.NRGBA
	amber        color.NRGBA
	steelBlue    color.NRGBA
	slate        color.NRGBA
	plateBg      color.NRGBA
	plateBorder  color.NRGBA
	inkPrimary   color.NRGBA
	inkSecondary color.NRGBA
}

func makeCADOverlayPalette(th *theme.Theme) cadOverlayPalette {
	plateBg := th.Pal.BgHeader
	plateBg.A = 0xEC
	signalTint := th.Pal.BgSelection
	signalTint.A = 0xF0
	return cadOverlayPalette{
		signalOrange: th.Pal.AccentPrimary,
		signalTint:   signalTint,
		crimson:      th.Pal.StatusCritical,
		amber:        th.Pal.StatusCaution,
		steelBlue:    th.Pal.AxisZ,
		slate:        th.Pal.TextSecondary,
		plateBg:      plateBg,
		plateBorder:  th.Pal.BorderStrong,
		inkPrimary:   th.Pal.TextPrimary,
		inkSecondary: th.Pal.TextSecondary,
	}
}

// projectWorldToScreen projects a 3D CAD world coordinate onto viewport pixel coordinates.
func projectWorldToScreen(cam camera.State, pt math3d.Vec3, physW, physH int) (f32.Point, bool) {
	return coreoverlays.ProjectWorldToScreen(cam, pt, physW, physH)
}

// projectedViewCubeFace adapts coreoverlays.ProjectedFace for internal tests.
type projectedViewCubeFace struct {
	name   string
	preset camera.Preset
	quad   [4]f32.Point
	center f32.Point
	depth  float64
	tone   uint8
	core   coreoverlays.ProjectedFace
}

func projectViewCubeFaces(cam camera.State, boxW, boxH int) ([]projectedViewCubeFace, [8]f32.Point) {
	raw, pts := coreoverlays.ProjectViewCubeFaces(cam, boxW, boxH)
	out := make([]projectedViewCubeFace, len(raw))
	for i, f := range raw {
		out[i] = projectedViewCubeFace{
			name:   f.Name,
			preset: f.Preset,
			quad:   f.Quad,
			center: f.Center,
			depth:  f.Depth,
			tone:   f.Tone,
			core:   f,
		}
	}
	return out, pts
}

func hitTestViewCubeFace(faces []projectedViewCubeFace, pt f32.Point) (projectedViewCubeFace, bool) {
	raw := make([]coreoverlays.ProjectedFace, len(faces))
	for i, f := range faces {
		raw[i] = f.core
	}
	hit, ok := coreoverlays.HitTestFace(raw, pt)
	if !ok {
		return projectedViewCubeFace{}, false
	}
	return projectedViewCubeFace{
		name:   hit.Name,
		preset: hit.Preset,
		quad:   hit.Quad,
		center: hit.Center,
		depth:  hit.Depth,
		tone:   hit.Tone,
		core:   hit,
	}, true
}

// SetViewCubeHoverFace overrides the highlighted ViewCube face (used by visual QA tests).
func (p *ViewportPanel) SetViewCubeHoverFace(name string) {
	p.ov.hud.Cube.SetForcedHoverFace(name)
}

// layoutViewportCanvasOverlays draws all on-canvas workstation overlays inside the 3D
// viewport canvas area, delegating ViewCube, origin triad, ruler HUD, and section-cut
// HUD to Gongjang-core/pkg/ui/viewport/overlays.
func (p *ViewportPanel) layoutViewportCanvasOverlays(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	physW, physH int,
	bottomReservedPx int,
	flightHUDActive bool,
) {
	if p.ctrl == nil || physW < 200 || physH < 160 {
		return
	}
	p.ov.gizmoPivotValid = false
	pal := makeCADOverlayPalette(th)

	if !flightHUDActive {
		p.drawAdaptiveGridOverlay(gtx, cam, th.Dark, physW, physH)
	}
	if p.ctrl.Viewport.BlueprintPlane.Active && p.ctrl.Viewport.BlueprintPlane.Image != nil {
		p.drawBlueprintPlaneOverlay(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.Viewport.ShowPipesHarness {
		p.drawPipesHarnessOverlay(gtx, th, cam, pal, physW, physH, bottomReservedPx)
	}
	if p.ctrl.Viewport.ShowVectors {
		p.drawPhysicsVectorsOverlay(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.CGNPOverlayVisible() {
		p.drawCGNPOverlay(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.WingHandlesVisible() && !flightHUDActive {
		p.drawWingNodeHandlesOverlay(gtx, th, cam, pal, physW, physH)
	}
	if ShouldDrawCSERingsOverlay(p.ctrl, flightHUDActive) || (p.ctrl.FuselageHandlesVisible() && !flightHUDActive) {
		p.drawFuselageStationRingsOverlay(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.GizmoOverlayVisible() && !flightHUDActive {
		p.drawTransformGizmoOverlay(gtx, th, cam, pal, physW, physH, bottomReservedPx)
	}
	if !flightHUDActive {
		p.layoutTopOverlayStack(gtx, th, pal, physW, physH, flightHUDActive)
		aspect := float64(physW) / float64(max(1, physH))
		vp := &p.ctrl.Viewport
		hudTopY := 0
		if p.floatingShell {
			hudTopY = gtx.Dp(unit.Dp(52))
		}
		sharpImg, blurVer, blurSz := p.cachedSharpBackdrop()
		var blurOp paint.ImageOp
		if sharpImg == nil {
			blurOp, blurSz = p.CachedBackdrop()
		}
		// Throttle ViewCube Snell's Law Liquid Glass bezel re-renders during
		// high-FPS continuous camera orbit or active gizmo drag while updating
		// immediately on idle scene, theme, or viewport resize changes.
		sceneVer := p.ctrl.SceneVersion()
		now := gtx.Now
		if now.IsZero() {
			now = time.Now()
		}
		sceneChanged := p.ov.cubeBackdropScene != sceneVer && p.gizmoAxis < 0
		if p.ov.cubeBackdropVer == 0 ||
			sceneChanged ||
			p.ov.cubeBackdropSize != blurSz ||
			p.ov.cubeBackdropDark != th.Dark ||
			now.Sub(p.ov.cubeBackdropAt) >= 120*time.Millisecond {
			p.ov.cubeBackdropVer = blurVer
			p.ov.cubeBackdropScene = sceneVer
			p.ov.cubeBackdropSize = blurSz
			p.ov.cubeBackdropDark = th.Dark
			p.ov.cubeBackdropAt = now
		}
		p.ov.hud.Cube.SetBackdrop(coreoverlays.ViewCubeOpts{
			BackdropOp:       blurOp,
			BackdropImg:      sharpImg,
			BackdropVersion:  p.ov.cubeBackdropVer,
			BackdropFullSize: blurSz,
			RightOffsetPx:    p.rightInsetPx,
			TopOffsetPx:      hudTopY,
		})
		p.ov.hud.Layout(gtx, th, coreoverlays.OverlayState{
			Camera:          cam,
			ShowOriginTriad: false,
			Ruler: coreoverlays.RulerState{
				Active: (vp.RulerActive || p.ctrl.ActiveTool == "measure") && vp.RulerHasP0 && vp.RulerHasP1,
				HasA:   vp.RulerHasP0,
				HasB:   vp.RulerHasP1,
				PointA: vp.RulerP0,
				PointB: vp.RulerP1,
			},
			ViewCubeCB: p.viewCubeCallbacks(aspect),
		}, physW, physH)
	}
}

func (p *ViewportPanel) viewCubeCallbacks(aspect float64) coreoverlays.ViewCubeCallbacks {
	p.ov.viewCubeAspect = aspect
	if !p.ov.viewCubeCBInit {
		p.ov.viewCubeCBInit = true
		p.ov.viewCubeCB = coreoverlays.ViewCubeCallbacks{
			OnSnapPreset: func(preset camera.Preset) {
				p.ctrl.SnapCameraPreset(preset, p.ov.viewCubeAspect)
			},
			OnToggleProjection: func() {
				p.ctrl.ToggleCameraProjection()
			},
			OnOrbit: func(dYaw, dPitch float64) {
				p.ctrl.StopCameraGlide()
				p.ctrl.StopViewportCameraGlide()
				if p.ctrl.Camera.Proj == camera.Orthographic {
					p.ctrl.Camera.Proj = camera.Perspective
				}
				p.ctrl.Camera.Orbit(dYaw, dPitch)
				p.ctrl.MarkDirty(app.DirtyCamera)
			},
		}
	}
	return p.ov.viewCubeCB
}

// canvasCallbacks builds Gongjang-core CanvasCallbacks wired to Aperture's
// secondary-click context menu (#7/#51) and cursor-anchored zoom (#50).
func (p *ViewportPanel) canvasCallbacks(physW, physH int) viewport.CanvasCallbacks {
	p.ov.canvasPhysW = physW
	p.ov.canvasPhysH = physH
	if !p.ov.canvasCBInit {
		p.ov.canvasCBInit = true
		p.ov.canvasCB = viewport.CanvasCallbacks{
			OnSecondaryClick: func(pos f32.Point, _ key.Modifiers, _ time.Time) {
				p.handleSecondaryClick(pos)
			},
			OnScrollAt: func(pos f32.Point, scrollY float32, _ float64) {
				p.zoomCameraAtCursor(pos, scrollY, p.ov.canvasPhysW, p.ov.canvasPhysH)
			},
		}
	}
	return p.ov.canvasCB
}

func (p *ViewportPanel) handleSecondaryClick(pos f32.Point) {
	if p == nil || p.ctrl == nil {
		return
	}
	pt := image.Pt(int(pos.X), int(pos.Y))
	compID, _ := p.pickAt(pt.X, pt.Y)
	if _, isGizmo := pick.IsGizmoComp(compID); isGizmo {
		compID = 0
	}
	if compID != 0 {
		alreadySelected := p.ctrl.SelectedComp == compID && p.ctrl.SelectedHardwareID == "" && !p.ctrl.HasMultiSelection()
		if !alreadySelected {
			p.SelectPickedComponent(compID)
		}
		p.SetContextMenuOpen(true, pt, true)
	} else {
		p.SetContextMenuOpen(true, pt, false)
	}
}

// BuildViewportAdaptiveGrid builds a camera-distance-adaptive, theme-aware XY ground
// grid via Gongjang-core v1.30.0 BuildAdaptiveGrid (1 cm -> 10 cm -> 1 m -> 10 m decades).
func BuildViewportAdaptiveGrid(cam camera.State, dark bool) ([]gjscene.LineSegment, gjscene.GridConfig) {
	cfg := gjscene.AdaptiveGridConfig(cam.Distance, dark)
	majorStep := cfg.MinorStep * float64(max(1, cfg.MajorEvery))
	origin := math3d.Vec3{
		X: math.Round(cam.Target.X/majorStep) * majorStep,
		Y: math.Round(cam.Target.Y/majorStep) * majorStep,
		Z: 0,
	}
	cfg.Origin = origin
	return gjscene.BuildAdaptiveGrid(origin, cam.Distance, dark), cfg
}

func (p *ViewportPanel) drawAdaptiveGridOverlay(
	gtx layout.Context,
	cam camera.State,
	dark bool,
	physW, physH int,
) {
	// Hardware Vulkan (gpuvk) already renders the 3D Z-buffered ground grid
	// across all scenes (including empty canvases). Skip the 2D Gio overlay to
	// avoid doubled grid lines and 100+ per-frame stroke overhead.
	if p.ActiveBackendID() == ViewportBackendVulkan {
		return
	}
	// On CPU swrast at normal 5..50 m distances with geometry present, swrast
	// already renders the Z-buffered 1 m ground grid.
	if !p.isSceneEmpty() && cam.Distance >= 5.0 && cam.Distance < 50.0 {
		return
	}
	segs, cfg := BuildViewportAdaptiveGrid(cam, dark)
	if len(segs) == 0 {
		return
	}

	// Batch all minor segments into 1 clip.Path and all major segments into 1
	// clip.Path (2 clip.Stroke calls total instead of 100+ per frame).
	var minorPath, majorPath clip.Path
	minorStarted, majorStarted := false, false
	for _, seg := range segs {
		aPt, okA := projectWorldToScreen(cam, seg.A, physW, physH)
		bPt, okB := projectWorldToScreen(cam, seg.B, physW, physH)
		if !okA || !okB {
			continue
		}
		if seg.Major {
			if !majorStarted {
				majorPath.Begin(gtx.Ops)
				majorStarted = true
			}
			majorPath.MoveTo(aPt)
			majorPath.LineTo(bPt)
		} else {
			if !minorStarted {
				minorPath.Begin(gtx.Ops)
				minorStarted = true
			}
			minorPath.MoveTo(aPt)
			minorPath.LineTo(bPt)
		}
	}
	if minorStarted {
		minorCol := color.NRGBA{R: cfg.MinorColor.R, G: cfg.MinorColor.G, B: cfg.MinorColor.B, A: 0x24}
		paint.FillShape(gtx.Ops, minorCol, clip.Stroke{Path: minorPath.End(), Width: 1.0}.Op())
	}
	if majorStarted {
		majorCol := color.NRGBA{R: cfg.MajorColor.R, G: cfg.MajorColor.G, B: cfg.MajorColor.B, A: 0x42}
		paint.FillShape(gtx.Ops, majorCol, clip.Stroke{Path: majorPath.End(), Width: 1.25}.Op())
	}
}

const (
	gizmoHitNone         = viewport.GizmoHitNone
	gizmoHitAxisX        = viewport.GizmoHitAxisX
	gizmoHitAxisY        = viewport.GizmoHitAxisY
	gizmoHitAxisZ        = viewport.GizmoHitAxisZ
	gizmoHitPlaneXY      = viewport.GizmoHitPlaneXY
	gizmoHitPlaneXZ      = viewport.GizmoHitPlaneXZ
	gizmoHitPlaneYZ      = viewport.GizmoHitPlaneYZ
	gizmoHitAxisNegX     = viewport.GizmoHitAxisNegX
	gizmoHitAxisNegY     = viewport.GizmoHitAxisNegY
	gizmoHitAxisNegZ     = viewport.GizmoHitAxisNegZ
	gizmoHitScaleUniform = viewport.GizmoHitScaleUniform
)

func isGizmoAxisHit(hit int) bool {
	return (hit >= gizmoHitAxisX && hit <= gizmoHitAxisZ) || (hit >= gizmoHitAxisNegX && hit <= gizmoHitAxisNegZ)
}

func gizmoAxisDir(hit int, basis [3]math3d.Vec3) math3d.Vec3 {
	switch hit {
	case gizmoHitAxisX, gizmoHitAxisY, gizmoHitAxisZ:
		return basis[hit]
	case gizmoHitAxisNegX, gizmoHitAxisNegY, gizmoHitAxisNegZ:
		return basis[hit-gizmoHitAxisNegX].Scale(-1)
	default:
		return math3d.Vec3{X: 1}
	}
}

func gizmoAxisLabel(hit int) string {
	switch hit {
	case gizmoHitAxisX:
		return "+X"
	case gizmoHitAxisY:
		return "+Y"
	case gizmoHitAxisZ:
		return "+Z"
	case gizmoHitAxisNegX:
		return "-X"
	case gizmoHitAxisNegY:
		return "-Y"
	case gizmoHitAxisNegZ:
		return "-Z"
	case gizmoHitScaleUniform:
		return "XYZ"
	default:
		return "X"
	}
}

type activeGizmoGeometry struct {
	valid         bool
	core          viewport.GizmoGeometry
	origin        math3d.Vec3
	originPt      f32.Point
	axisLen       float64
	basis         [3]math3d.Vec3
	tipPts        [3]f32.Point
	tipOK         [3]bool
	badgePts      [3]f32.Point
	badgeOK       [3]bool
	scaleBasePts  [6]f32.Point
	scaleBaseOK   [6]bool
	scaleTipPts   [6]f32.Point
	scaleTipOK    [6]bool
	scaleBadgePts [6]f32.Point
	scaleBadgeOK  [6]bool
	isScale       bool
	isRotate      bool
	mode          string
}

type gizmoPlaneQuad struct {
	hitID int
	a, b  int
	pts   [4]f32.Point
	ok    bool
}

func (p *ViewportPanel) isSceneEmpty() bool {
	if p == nil || p.ctrl == nil {
		return false
	}
	sc := p.ctrl.Scene()
	if sc == nil {
		return true
	}
	hasPrimary := sc.Primary != nil && !sc.Primary.BBox.IsEmpty()
	hasHW := len(sc.HardwareParts) > 0
	return !hasPrimary && !hasHW
}

func (p *ViewportPanel) drawSectionCutCanvasPlane(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	sc := p.ctrl.Scene()
	zMin, zMax := -1.8, 2.2
	if sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
		zMin = sc.Primary.BBox.Min.Z - 0.4
		zMax = sc.Primary.BBox.Max.Z + 0.4
	}
	sx := float64(p.ctrl.SliceX)
	pBot, ok0 := coreoverlays.ProjectWorldToScreen(cam, math3d.Vec3{X: sx, Y: 0, Z: zMin}, physW, physH)
	pTop, ok1 := coreoverlays.ProjectWorldToScreen(cam, math3d.Vec3{X: sx, Y: 0, Z: zMax}, physW, physH)
	if !ok0 || !ok1 {
		return
	}
	lineCol := pal.signalOrange
	lineCol.A = 0xB0
	drawDashedLine(gtx.Ops, pBot, pTop, lineCol, 1.4, 6, 4)
	drawCanvasTag(gtx, th, pal, fmt.Sprintf("SEC X=%.2fm", sx), int(pTop.X)+6, int(pTop.Y)-10, pal.signalOrange, physW, physH)
}

// TopOverlayKind identifies an entry in the single top-left contextual viewport overlay stack.
type TopOverlayKind uint8

const (
	TopOverlayNone TopOverlayKind = iota
	TopOverlayFocus
	TopOverlayCaliper
	TopOverlayLoopEditor
	TopOverlayWingShape
	TopOverlayFuselageShape
)

// TopOverlaySlot describes the placed pixel rectangle of one top-left viewport overlay bar.
type TopOverlaySlot struct {
	Kind TopOverlayKind
	Rect image.Rectangle
}

func overlayDpToPx(dpVal int, pxPerDp float32) int {
	if pxPerDp <= 0 {
		pxPerDp = 1
	}
	return int(math.Round(float64(dpVal) * float64(pxPerDp)))
}

// ViewCubeSafeRect returns the exact pixel bounding box reserved by the top-right ViewCube
// overlay (matching Gongjang-core/pkg/ui/viewport/overlays.ViewCube.Layout).
func ViewCubeSafeRect(physW, physH int, pxPerDp float32) image.Rectangle {
	if physW < 300 || physH < 200 {
		return image.Rectangle{}
	}
	boxW := overlayDpToPx(164, pxPerDp)
	cubeH := overlayDpToPx(74, pxPerDp)
	btnH := overlayDpToPx(24, pxPerDp)
	boxH := cubeH + 2*btnH + 2
	marginR := overlayDpToPx(10, pxPerDp)
	marginT := overlayDpToPx(10, pxPerDp)
	ox := max(4, physW-boxW-marginR)
	oy := marginT
	return image.Rect(ox, oy, ox+boxW, oy+boxH)
}

// ComputeTopOverlayMaxWidth returns the maximum pixel width available for top-left
// viewport overlays while remaining strictly left of the ViewCube safe zone.
func ComputeTopOverlayMaxWidth(physW, physH int, pxPerDp float32) int {
	marginL := overlayDpToPx(10, pxPerDp)
	vc := ViewCubeSafeRect(physW, physH, pxPerDp)
	if !vc.Empty() {
		gutter := overlayDpToPx(10, pxPerDp)
		return max(0, vc.Min.X-marginL-gutter)
	}
	return max(0, physW-2*marginL)
}

// ResolveActiveTopOverlayModes returns the ordered list of top-left viewport overlay
// bars active for the current controller state. It enforces strict exclusivity for the
// contextual tool/mode bar (at most ONE of Caliper, Wing Shape, or Fuselage Shape) and
// excludes passive SELECTED readouts (which live in the Right Inspector header).
func ResolveActiveTopOverlayModes(ctrl *app.Controller, flightHUDActive bool) []TopOverlayKind {
	if ctrl == nil || flightHUDActive {
		return nil
	}
	var modes []TopOverlayKind
	if snap := ctrl.FocusSnapshot(); snap.Active && !snap.Exiting {
		modes = append(modes, TopOverlayFocus)
	}
	switch {
	case ctrl.Viewport.RulerActive || ctrl.ActiveTool == "measure":
		modes = append(modes, TopOverlayCaliper)
	case ctrl.ShowLoopEditor:
		if cur := ctrl.Store.Snapshot(); cur != nil {
			if fIdx := ctrl.ActiveFuselageIndex(cur); fIdx >= 0 && len(cur.Geometry.Fuselages[fIdx].Sections) > 0 {
				modes = append(modes, TopOverlayLoopEditor)
			}
		}
	case ctrl.SelectedWingIndex() >= 0 && !ctrl.HasMultiSelection():
		wIdx := ctrl.SelectedWingIndex()
		if m := ctrl.ActiveModelSnapshot(); m != nil && wIdx < len(m.Geometry.Wings) && len(m.Geometry.Wings[wIdx].Sections) >= 2 {
			modes = append(modes, TopOverlayWingShape)
		}
	case ctrl.SelectedFuselageIndex() >= 0 && !ctrl.HasMultiSelection():
		fIdx := ctrl.SelectedFuselageIndex()
		if m := ctrl.ActiveModelSnapshot(); m != nil && fIdx < len(m.Geometry.Fuselages) && len(m.Geometry.Fuselages[fIdx].Sections) > 0 {
			modes = append(modes, TopOverlayFuselageShape)
		}
	}
	return modes
}

// ComputeTopOverlayRects computes deterministic, non-overlapping pixel rectangles for all
// active top-left viewport overlays, strictly bounded left of ViewCubeSafeRect.
func ComputeTopOverlayRects(
	ctrl *app.Controller,
	physW, physH int,
	pxPerDp float32,
	flightHUDActive bool,
	measuredWidths []int,
	rowHeightPx int,
) []TopOverlaySlot {
	modes := ResolveActiveTopOverlayModes(ctrl, flightHUDActive)
	if len(modes) == 0 {
		return nil
	}
	maxW := ComputeTopOverlayMaxWidth(physW, physH, pxPerDp)
	if maxW <= 0 {
		return nil
	}
	x := overlayDpToPx(10, pxPerDp)
	y := overlayDpToPx(10, pxPerDp)
	gap := overlayDpToPx(6, pxPerDp)
	h := rowHeightPx
	if h <= 0 {
		h = overlayDpToPx(32, pxPerDp)
	}
	maxBottom := max(y+h, physH-overlayDpToPx(8, pxPerDp))
	slots := make([]TopOverlaySlot, 0, len(modes))
	for i, kind := range modes {
		w := maxW
		if i < len(measuredWidths) && measuredWidths[i] > 0 && measuredWidths[i] < maxW {
			w = measuredWidths[i]
		}
		if y+h > maxBottom {
			break
		}
		slots = append(slots, TopOverlaySlot{
			Kind: kind,
			Rect: image.Rect(x, y, x+w, y+h),
		})
		y += h + gap
	}
	return slots
}

// layoutTopOverlayStack routes all top viewport overlays through a single top-left
// docked vertical stack strictly bounded left of the ViewCube safe zone.
func (p *ViewportPanel) layoutTopOverlayStack(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	physW, physH int,
	flightHUDActive bool,
) {
	if p == nil || p.ctrl == nil || th == nil {
		return
	}
	modes := ResolveActiveTopOverlayModes(p.ctrl, flightHUDActive)
	if len(modes) == 0 {
		return
	}
	pxPerDp := max(gtx.Metric.PxPerDp, 1)
	safeW := max(200, physW-p.leftInsetPx-p.rightInsetPx)
	maxW := ComputeTopOverlayMaxWidth(safeW, physH, pxPerDp)
	if maxW < gtx.Dp(unit.Dp(120)) {
		return
	}
	x := gtx.Dp(unit.Dp(10)) + p.leftInsetPx
	y := gtx.Dp(unit.Dp(10))
	if p.floatingShell {
		y = gtx.Dp(unit.Dp(58))
	}
	gap := gtx.Dp(unit.Dp(6))
	maxH := gtx.Dp(unit.Dp(40))
	maxBottom := max(y+maxH, physH-gtx.Dp(unit.Dp(8)))

	for _, kind := range modes {
		pos := image.Pt(x, y)
		macro := op.Record(gtx.Ops)
		pgtx := gtx
		pgtx.Constraints.Min = image.Point{}
		pgtx.Constraints.Max = image.Pt(maxW, maxH)
		var dims layout.Dimensions
		switch kind {
		case TopOverlayFocus:
			dims = p.layoutFocusOverlayPlate(pgtx, th, pos)
		case TopOverlayCaliper:
			dims = p.layoutCaliperOverlayPlate(pgtx, th, pos)
		case TopOverlayLoopEditor:
			dims = p.layoutLoopEditorOverlayPlate(pgtx, th, pal, pos)
		case TopOverlayWingShape:
			dims = p.layoutWingShapeModeBarPlate(pgtx, th, pal, maxW, pos)
		case TopOverlayFuselageShape:
			dims = p.layoutFuselageShapeModeBarPlate(pgtx, th, pal, maxW, pos)
		}
		call := macro.Stop()
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			continue
		}
		if y+dims.Size.Y > maxBottom {
			break
		}
		clampedW := min(dims.Size.X, maxW)
		off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		cl := clip.Rect{Max: image.Pt(clampedW, dims.Size.Y)}.Push(gtx.Ops)
		call.Add(gtx.Ops)
		cl.Pop()
		off.Pop()
		y += dims.Size.Y + gap
	}
}

func (p *ViewportPanel) layoutLoopEditorOverlayPlate(gtx layout.Context, th *theme.Theme, pal cadOverlayPalette, offset image.Point) layout.Dimensions {
	c := p.ctrl
	cur := c.Store.Snapshot()
	if cur == nil {
		return layout.Dimensions{}
	}
	fIdx := c.ActiveFuselageIndex(cur)
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || len(cur.Geometry.Fuselages[fIdx].Sections) == 0 {
		return layout.Dimensions{}
	}
	f := cur.Geometry.Fuselages[fIdx]
	sIdx := clampInt(c.ActiveStation, 0, len(f.Sections)-1)
	sec := f.Sections[sIdx]
	msg := fmt.Sprintf("Editing station: %d / %d (X=%.2fm · %s) · ↑/↓ step", sIdx+1, len(f.Sections), sec.StationX, stationEndLabel(sIdx, len(f.Sections)))
	return p.layoutGlassHUDPlate(gtx, th, offset, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(10), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := max(2, gtx.Dp(unit.Dp(2)))
					h := gtx.Dp(unit.Dp(14))
					paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(w, h)}.Op())
					return layout.Dimensions{Size: image.Pt(w, h)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, msg)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					})
				}),
			)
		})
	})
}

func (p *ViewportPanel) layoutFocusOverlayPlate(gtx layout.Context, th *theme.Theme, offset image.Point) layout.Dimensions {
	c := p.ctrl
	snap := c.FocusSnapshot()
	if !snap.Active || snap.Exiting {
		return layout.Dimensions{}
	}
	partName := strings.TrimSpace(snap.Label)
	if partName == "" {
		partName = "Selected Part"
	}
	msg := "FOCUSED: " + partName
	accent := th.Pal.AccentPrimary
	return p.layoutGlassHUDPlate(gtx, th, offset, func(gtx layout.Context) layout.Dimensions {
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
}

func (p *ViewportPanel) layoutCaliperOverlayPlate(gtx layout.Context, th *theme.Theme, offset image.Point) layout.Dimensions {
	vp := &p.ctrl.Viewport
	var readoutText string
	switch {
	case vp.RulerHasP0 && vp.RulerHasP1:
		r := ComputeMeasureDelta(vp.RulerP0, vp.RulerP1, vp.RulerLabelA, vp.RulerLabelB)
		readoutText = FormatMeasureSummary(r, th.Units)
	case vp.RulerHasP0:
		if vp.RulerLabelA != "" {
			readoutText = fmt.Sprintf("CALIPER A: %s -> Select 2nd part or point", vp.RulerLabelA)
		} else {
			readoutText = fmt.Sprintf("CALIPER A: (%.2f, %.2f, %.2f m) -> Select 2nd part or point", vp.RulerP0.X, vp.RulerP0.Y, vp.RulerP0.Z)
		}
	default:
		readoutText = "CALIPER: Select 2 parts or 3D points (M / Esc)"
	}
	return p.layoutGlassHUDPlate(gtx, th, offset, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, readoutText)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Typeface = font.Typeface("monospace")
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.measureClear, "Clear", components.ButtonSecondary, components.ButtonCompact, false, func() {
							ClearMeasure(p.ctrl)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.measureClose, "Done", components.ButtonSecondary, components.ButtonCompact, false, func() {
						if p.ctrl.Viewport.RulerActive || p.ctrl.ActiveTool == "measure" {
							p.ctrl.ToggleMeasureTool()
						}
					})
				}),
			)
		})
	})
}

func (p *ViewportPanel) layoutFuselageShapeModeBarPlate(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	maxW int,
	offset image.Point,
) layout.Dimensions {
	fIdx := p.ctrl.SelectedFuselageIndex()
	if fIdx < 0 || p.ctrl.HasMultiSelection() {
		return layout.Dimensions{}
	}
	m := p.ctrl.ActiveModelSnapshot()
	if m == nil || fIdx >= len(m.Geometry.Fuselages) {
		return layout.Dimensions{}
	}
	nSta := len(m.Geometry.Fuselages[fIdx].Sections)
	if nSta == 0 {
		return layout.Dimensions{}
	}
	activeIdx := clampInt(p.ctrl.ActiveStation, 0, nSta-1)
	shapeOn := p.ctrl.FuselageHandlesVisible()
	showHints := maxW >= gtx.Dp(unit.Dp(520))

	return p.layoutGlassHUDPlate(gtx, th, offset, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if !shapeOn {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						w := max(2, gtx.Dp(unit.Dp(2)))
						h := gtx.Dp(unit.Dp(14))
						paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(w, h)}.Op())
						return layout.Dimensions{Size: image.Pt(w, h)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(7), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "FUSELAGE")
							lbl.TextSize = unit.Sp(12)
							lbl.Font.Weight = font.SemiBold
							lbl.Color = th.Pal.TextPrimary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.ov.fuselageShapeToggle, "Edit Shape", components.ButtonSecondary, components.ButtonCompact, false, func() {
							p.ctrl.SetFuselageShapeMode(true)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if maxW < gtx.Dp(unit.Dp(340)) {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "Double-click fuselage")
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.TextSecondary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						})
					}),
				)
			}
			title := fmt.Sprintf("FUSELAGE SHAPE · STA %d/%d", activeIdx+1, nSta)
			return p.layoutFuselageShapeActiveRow(gtx, th, pal, m.Geometry.Fuselages[fIdx], fIdx, activeIdx, nSta, title, showHints)
		})
	})
}
