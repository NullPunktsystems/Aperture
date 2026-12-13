package panels

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	coreoverlays "github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport/overlays"
)

// viewportOverlayWidgets holds retained Gio widget state for the shared ViewCube/HUD
// overlays, Section Cut slider bar, and direct gizmo nudge controls.
type viewportOverlayWidgets struct {
	hud coreoverlays.OverlayHUD

	secSlider widget.Float
	secDec    widget.Clickable
	secInc    widget.Clickable
	secOff    widget.Clickable

	frameClick        widget.Clickable
	angleSnapClick    widget.Clickable
	attachSnapClick   widget.Clickable
	wingShapeToggle       widget.Clickable
	wingLastClickComp     uint32
	wingLastClickTime     time.Time
	wingLastClickPos      f32.Point
	fuselageShapeToggle   widget.Clickable
	fuselageLastClickComp uint32
	fuselageLastClickTime time.Time
	fuselageLastClickPos  f32.Point
	bpCachedImg           *image.NRGBA
	bpImageOp         paint.ImageOp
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
	pal := makeCADOverlayPalette(th)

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
		p.layoutPartInspectHUD(gtx, th, pal, physW, physH)
		p.layoutMeasureOverlayStrip(gtx, th, physW, physH)
		if p.ctrl.SelectedWingIndex() >= 0 && !p.ctrl.HasMultiSelection() {
			p.layoutWingShapeModeBar(gtx, th, pal, physW, physH)
		} else if p.ctrl.SelectedFuselageIndex() >= 0 && !p.ctrl.HasMultiSelection() {
			p.layoutFuselageShapeModeBar(gtx, th, pal, physW, physH)
		}
		aspect := float64(physW) / float64(max(1, physH))
		vp := &p.ctrl.Viewport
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
			ViewCubeCB: coreoverlays.ViewCubeCallbacks{
				OnSnapPreset: func(preset camera.Preset) {
					p.ctrl.SnapCameraPreset(preset, aspect)
				},
				OnToggleProjection: func() {
					p.ctrl.ToggleCameraProjection()
				},
			},
		}, physW, physH)
	}
}

const (
	gizmoHitNone     = -1
	gizmoHitAxisX    = 0
	gizmoHitAxisY    = 1
	gizmoHitAxisZ    = 2
	gizmoHitPlaneXY  = 3
	gizmoHitPlaneXZ  = 4
	gizmoHitPlaneYZ  = 5
	gizmoHitAxisNegX = 6
	gizmoHitAxisNegY = 7
	gizmoHitAxisNegZ = 8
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
	default:
		return "X"
	}
}

func scaleHandleHitID(idx int) int {
	if idx < 3 {
		return idx
	}
	return gizmoHitAxisNegX + (idx - 3)
}

type activeGizmoGeometry struct {
	valid         bool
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
