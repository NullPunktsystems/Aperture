package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// viewportOverlayWidgets holds retained Gio widget state for the ViewCube,
// Section Cut slider bar, and direct gizmo nudge controls.
type viewportOverlayWidgets struct {
	vcTop   widget.Clickable
	vcPort  widget.Clickable
	vcFront widget.Clickable
	vcAft   widget.Clickable
	vcIso   widget.Clickable
	vcProj  widget.Clickable

	vcCubeTag       int
	vcPointerInside bool
	vcHoverPos      f32.Point
	vcPressedFace   string
	vcForcedHover   string

	secSlider widget.Float
	secDec    widget.Clickable
	secInc    widget.Clickable
	secOff    widget.Clickable

	nudgeClicks     [6]widget.Clickable // -X, +X, -Y, +Y, -Z, +Z
	frameClick      widget.Clickable
	angleSnapClick  widget.Clickable
	attachSnapClick widget.Clickable
	bpCachedImg     *image.NRGBA
	bpImageOp       paint.ImageOp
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
	if th.Dark {
		return cadOverlayPalette{
			signalOrange: color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF},
			signalTint:   color.NRGBA{R: 0x2C, G: 0x1F, B: 0x1A, A: 0xF0},
			crimson:      color.NRGBA{R: 0xD4, G: 0x58, B: 0x58, A: 0xFF},
			amber:        color.NRGBA{R: 0xD9, G: 0x9B, B: 0x38, A: 0xFF},
			steelBlue:    color.NRGBA{R: 0x5A, G: 0x94, B: 0xD6, A: 0xFF},
			slate:        color.NRGBA{R: 0x9A, G: 0xA3, B: 0xB0, A: 0xFF},
			plateBg:      color.NRGBA{R: 0x16, G: 0x18, B: 0x1C, A: 0xEC},
			plateBorder:  th.Pal.BorderStrong,
			inkPrimary:   th.Pal.TextPrimary,
			inkSecondary: th.Pal.TextSecondary,
		}
	}
	return cadOverlayPalette{
		signalOrange: color.NRGBA{R: 0xB8, G: 0x43, B: 0x16, A: 0xFF},
		signalTint:   color.NRGBA{R: 0xF5, G: 0xE8, B: 0xE2, A: 0xF2},
		crimson:      color.NRGBA{R: 0xC9, G: 0x2A, B: 0x2A, A: 0xFF},
		amber:        color.NRGBA{R: 0xB4, G: 0x53, B: 0x09, A: 0xFF},
		steelBlue:    color.NRGBA{R: 0x2B, G: 0x6C, B: 0xB0, A: 0xFF},
		slate:        color.NRGBA{R: 0x55, G: 0x5D, B: 0x68, A: 0xFF},
		plateBg:      color.NRGBA{R: 0xF6, G: 0xF5, B: 0xF0, A: 0xF0},
		plateBorder:  th.Pal.BorderStrong,
		inkPrimary:   th.Pal.TextPrimary,
		inkSecondary: th.Pal.TextSecondary,
	}
}

// projectWorldToScreen projects a 3D CAD world coordinate onto viewport pixel coordinates.
func projectWorldToScreen(cam camera.State, pt math3d.Vec3, physW, physH int) (f32.Point, bool) {
	if physW < 2 || physH < 2 {
		return f32.Point{}, false
	}
	aspect := float64(physW) / float64(physH)
	vp := cam.ViewProj(aspect)
	cx, cy, cz, cw := vp.TransformPoint(float32(pt.X), float32(pt.Y), float32(pt.Z))
	if cw <= 1e-4 {
		return f32.Point{}, false
	}
	ndcX := float64(cx) / float64(cw)
	ndcY := float64(cy) / float64(cw)
	ndcZ := float64(cz) / float64(cw)
	if ndcZ < -1.2 || ndcZ > 1.2 {
		return f32.Point{}, false
	}
	sx := float32((ndcX + 1.0) * 0.5 * float64(physW))
	sy := float32((1.0 - ndcY) * 0.5 * float64(physH))
	return f32.Pt(sx, sy), true
}

// layoutViewportCanvasOverlays draws all on-canvas workstation overlays inside the 3D
// viewport canvas area (excluding header/tool strip):
//   - Section-Cut plane indicator line
//   - Physics vectors (CG/NP reticles, Lift/Drag/Thrust/Weight arrows, Pipes/Harness routes)
//   - On-canvas 3D Transform Gizmo at selected part pivot
//   - Hover / Selected Part HUD badge (top-left)
//   - Interactive 3D ViewCube & Orientation Triad (top-right)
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

	if p.isSceneEmpty() && !flightHUDActive {
		p.drawEmptySceneOriginZAxis(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.Viewport.BlueprintPlane.Active && p.ctrl.Viewport.BlueprintPlane.Image != nil {
		p.drawBlueprintPlaneOverlay(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.SliceActive {
		p.drawSectionCutCanvasPlane(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.Viewport.ShowPipesHarness {
		p.drawPipesHarnessOverlay(gtx, th, cam, pal, physW, physH, bottomReservedPx)
	}
	if p.ctrl.Viewport.ShowVectors {
		p.drawPhysicsVectorsOverlay(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.Viewport.ShowCGNP {
		p.drawCGNPOverlay(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.Viewport.EditWingNodes && !flightHUDActive {
		p.drawWingNodeHandlesOverlay(gtx, th, cam, pal, physW, physH)
	}
	if !flightHUDActive {
		p.drawFuselageStationRingsOverlay(gtx, th, cam, pal, physW, physH)
	}
	if (p.ctrl.Viewport.RulerActive || p.ctrl.ActiveTool == "measure") && !flightHUDActive {
		p.drawRuler3DOverlay(gtx, th, cam, pal, physW, physH)
	}
	if p.ctrl.GizmoOverlayVisible() && !flightHUDActive {
		p.drawTransformGizmoOverlay(gtx, th, cam, pal, physW, physH, bottomReservedPx)
	}
	if !flightHUDActive {
		p.layoutPartInspectHUD(gtx, th, pal, physW, physH)
		p.layoutViewCubeOverlay(gtx, th, cam, pal, physW, physH)
	}
}

// layoutViewCubeOverlay renders the top-right machined 3D ViewCube, live rotating
// orientation triad, clickable face buttons (TOP, PORT, FRONT, AFT, ISO), and
// PERSP / ORTHO toggle.
func (p *ViewportPanel) layoutViewCubeOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	if physW < 300 || physH < 200 {
		return
	}
	boxW := gtx.Dp(unit.Dp(156))
	cubeH := gtx.Dp(unit.Dp(74))
	btnH := gtx.Dp(unit.Dp(22))
	boxH := cubeH + 2*btnH + 2
	marginR := gtx.Dp(unit.Dp(10))
	marginT := gtx.Dp(unit.Dp(10))
	ox := max(4, physW-boxW-marginR)
	oy := marginT

	off := op.Offset(image.Pt(ox, oy)).Push(gtx.Ops)
	defer off.Pop()

	rect := image.Rect(0, 0, boxW, boxH)
	paint.FillShape(gtx.Ops, pal.plateBg, clip.Rect(rect).Op())
	paint.FillShape(gtx.Ops, pal.plateBorder, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())

	// Top live 3D rotating interactive ViewCube + XYZ orientation triad.
	aspect := float64(physW) / float64(max(1, physH))
	p.drawLiveOrientationCube(gtx, th, cam, pal, boxW, cubeH, aspect)

	// Horizontal divider between cube canvas and face buttons.
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, cubeH), Max: image.Pt(boxW, cubeH+1)}.Op())

	// Row 1: TOP | PORT | FRONT
	row1Off := op.Offset(image.Pt(0, cubeH+1)).Push(gtx.Ops)
	r1Gtx := gtx
	r1Gtx.Constraints = layout.Exact(image.Pt(boxW, btnH))
	layout.Flex{Axis: layout.Horizontal}.Layout(r1Gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return viewCubeFaceBtn(gtx, th, pal, &p.ov.vcTop, "TOP", false, btnH, func() {
				p.ctrl.SnapCameraPreset(camera.PresetTop, aspect)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, btnH)}.Op())
			return layout.Dimensions{Size: image.Pt(1, btnH)}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return viewCubeFaceBtn(gtx, th, pal, &p.ov.vcPort, "PORT", false, btnH, func() {
				p.ctrl.SnapCameraPreset(camera.PresetLeft, aspect)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, btnH)}.Op())
			return layout.Dimensions{Size: image.Pt(1, btnH)}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return viewCubeFaceBtn(gtx, th, pal, &p.ov.vcFront, "FRONT", false, btnH, func() {
				p.ctrl.SnapCameraPreset(camera.PresetFront, aspect)
			})
		}),
	)
	row1Off.Pop()

	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, cubeH+1+btnH), Max: image.Pt(boxW, cubeH+2+btnH)}.Op())

	// Row 2: AFT | ISO | PERSP/ORTHO
	isOrtho := p.ctrl.Camera.Proj == camera.Orthographic
	projLbl := "PERSP"
	if isOrtho {
		projLbl = "ORTHO"
	}
	row2Off := op.Offset(image.Pt(0, cubeH+2+btnH)).Push(gtx.Ops)
	r2Gtx := gtx
	r2Gtx.Constraints = layout.Exact(image.Pt(boxW, btnH))
	layout.Flex{Axis: layout.Horizontal}.Layout(r2Gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return viewCubeFaceBtn(gtx, th, pal, &p.ov.vcAft, "AFT", false, btnH, func() {
				p.ctrl.SnapCameraPreset(camera.PresetRear, aspect)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, btnH)}.Op())
			return layout.Dimensions{Size: image.Pt(1, btnH)}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return viewCubeFaceBtn(gtx, th, pal, &p.ov.vcIso, "ISO", false, btnH, func() {
				p.ctrl.SnapCameraPreset(camera.PresetIso, aspect)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, btnH)}.Op())
			return layout.Dimensions{Size: image.Pt(1, btnH)}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return viewCubeFaceBtn(gtx, th, pal, &p.ov.vcProj, projLbl, isOrtho, btnH, func() {
				p.ctrl.ToggleCameraProjection()
			})
		}),
	)
	row2Off.Pop()
}

func viewCubeFaceBtn(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	clk *widget.Clickable,
	label string,
	active bool,
	h int,
	onClick func(),
) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		w := gtx.Constraints.Max.X
		if w <= 0 {
			w = gtx.Dp(unit.Dp(48))
		}
		rect := image.Rect(0, 0, w, h)
		if active {
			paint.FillShape(gtx.Ops, pal.signalTint, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Min: image.Pt(0, h-2), Max: image.Pt(w, h)}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}
		macro := op.Record(gtx.Ops)
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		mgtx.Constraints.Max = image.Pt(w, h)
		lbl := material.Body2(th.Mat, label)
		lbl.TextSize = unit.Sp(12)
		lbl.MaxLines = 1
		if active {
			lbl.Color = pal.signalOrange
			lbl.Font.Weight = font.SemiBold
		} else {
			lbl.Color = pal.inkPrimary
			lbl.Font.Weight = font.Medium
		}
		dims := lbl.Layout(mgtx)
		call := macro.Stop()
		xOff := max(0, (w-dims.Size.X)/2)
		yOff := opticalCenterY(h, dims)
		st := op.Offset(image.Pt(xOff, yOff)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		st.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

// projectedViewCubeFace describes one front-facing 3D ViewCube quad projected
// into local ViewCube pixel coordinates.
type projectedViewCubeFace struct {
	name   string
	preset camera.Preset
	quad   [4]f32.Point
	center f32.Point
	depth  float64
	tone   uint8
}

// projectViewCubeFaces projects all 6 ViewCube faces using the live camera basis,
// filters front-facing faces (dot(normal, -fwd) > 0), and sorts back-to-front.
func projectViewCubeFaces(cam camera.State, boxW, boxH int) ([]projectedViewCubeFace, [8]f32.Point) {
	right, up, fwd := cam.Basis()
	cubeCX := float32(boxW) * 0.34
	cubeCY := float32(boxH) * 0.52
	cubeScale := float32(min(boxW, boxH)) * 0.27

	verts := [8]math3d.Vec3{
		{X: -1, Y: -1, Z: -1},
		{X: 1, Y: -1, Z: -1},
		{X: 1, Y: 1, Z: -1},
		{X: -1, Y: 1, Z: -1},
		{X: -1, Y: -1, Z: 1},
		{X: 1, Y: -1, Z: 1},
		{X: 1, Y: 1, Z: 1},
		{X: -1, Y: 1, Z: 1},
	}
	var pts [8]f32.Point
	for i, v := range verts {
		px := float32(v.Dot(right)) * cubeScale
		py := -float32(v.Dot(up)) * cubeScale
		pts[i] = f32.Pt(cubeCX+px, cubeCY+py)
	}

	type cubeFaceSpec struct {
		name   string
		preset camera.Preset
		idx    [4]int
		normal math3d.Vec3
		tone   uint8
	}
	specs := [6]cubeFaceSpec{
		{"TOP", camera.PresetTop, [4]int{4, 5, 6, 7}, math3d.Vec3{Z: 1}, 0x36},
		{"BOT", camera.PresetBottom, [4]int{0, 3, 2, 1}, math3d.Vec3{Z: -1}, 0x1E},
		{"PORT", camera.PresetLeft, [4]int{0, 1, 5, 4}, math3d.Vec3{Y: -1}, 0x2A},
		{"STBD", camera.PresetRight, [4]int{2, 3, 7, 6}, math3d.Vec3{Y: 1}, 0x26},
		{"FRONT", camera.PresetFront, [4]int{0, 4, 7, 3}, math3d.Vec3{X: -1}, 0x30},
		{"AFT", camera.PresetRear, [4]int{1, 2, 6, 5}, math3d.Vec3{X: 1}, 0x22},
	}

	visible := make([]projectedViewCubeFace, 0, 3)
	for _, sp := range specs {
		// fwd points from camera into scene, so -fwd points toward the viewer.
		depth := -sp.normal.Dot(fwd)
		if depth <= 0.02 {
			continue
		}
		q := [4]f32.Point{
			pts[sp.idx[0]],
			pts[sp.idx[1]],
			pts[sp.idx[2]],
			pts[sp.idx[3]],
		}
		cx := (q[0].X + q[1].X + q[2].X + q[3].X) * 0.25
		cy := (q[0].Y + q[1].Y + q[2].Y + q[3].Y) * 0.25
		visible = append(visible, projectedViewCubeFace{
			name:   sp.name,
			preset: sp.preset,
			quad:   q,
			center: f32.Pt(cx, cy),
			depth:  depth,
			tone:   sp.tone,
		})
	}
	sort.Slice(visible, func(i, j int) bool {
		return visible[i].depth < visible[j].depth
	})
	return visible, pts
}

// pointInConvexQuad returns true when pt lies inside or on the boundary of convex quad q.
func pointInConvexQuad(pt f32.Point, q [4]f32.Point) bool {
	hasPos := false
	hasNeg := false
	for i := 0; i < 4; i++ {
		a := q[i]
		b := q[(i+1)%4]
		cross := (b.X-a.X)*(pt.Y-a.Y) - (b.Y-a.Y)*(pt.X-a.X)
		if cross > 1e-4 {
			hasPos = true
		} else if cross < -1e-4 {
			hasNeg = true
		}
		if hasPos && hasNeg {
			return false
		}
	}
	return true
}

// hitTestViewCubeFace returns the front-most projected face containing pt.
func hitTestViewCubeFace(faces []projectedViewCubeFace, pt f32.Point) (projectedViewCubeFace, bool) {
	for i := len(faces) - 1; i >= 0; i-- {
		if pointInConvexQuad(pt, faces[i].quad) {
			return faces[i], true
		}
	}
	return projectedViewCubeFace{}, false
}

// SetViewCubeHoverFace overrides the highlighted ViewCube face (used by visual QA tests).
func (p *ViewportPanel) SetViewCubeHoverFace(name string) {
	p.ov.vcForcedHover = strings.ToUpper(strings.TrimSpace(name))
}

func (p *ViewportPanel) drawLiveOrientationCube(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	boxW, boxH int,
	aspect float64,
) {
	faces, pts := projectViewCubeFaces(cam, boxW, boxH)

	// Register pointer hit area covering the ViewCube canvas so clicks never bleed
	// through into the 3D viewport behind it.
	cubeArea := clip.Rect{Max: image.Pt(boxW, boxH)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &p.ov.vcCubeTag)
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: &p.ov.vcCubeTag,
			Kinds:  pointer.Move | pointer.Enter | pointer.Leave | pointer.Press | pointer.Release | pointer.Cancel,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Enter, pointer.Move:
			p.ov.vcPointerInside = true
			p.ov.vcHoverPos = pe.Position
		case pointer.Leave, pointer.Cancel:
			p.ov.vcPointerInside = false
			p.ov.vcPressedFace = ""
		case pointer.Press:
			p.ov.vcPointerInside = true
			p.ov.vcHoverPos = pe.Position
			if hit, ok := hitTestViewCubeFace(faces, pe.Position); ok {
				p.ov.vcPressedFace = hit.name
			} else {
				p.ov.vcPressedFace = ""
			}
		case pointer.Release:
			if hit, ok := hitTestViewCubeFace(faces, pe.Position); ok {
				if p.ov.vcPressedFace == "" || p.ov.vcPressedFace == hit.name {
					p.ctrl.SnapCameraPreset(hit.preset, aspect)
				}
			}
			p.ov.vcPressedFace = ""
		}
	}

	hoveredFaceName := p.ov.vcForcedHover
	if p.ov.vcPointerInside {
		if hit, ok := hitTestViewCubeFace(faces, p.ov.vcHoverPos); ok {
			hoveredFaceName = hit.name
			pointer.CursorPointer.Add(gtx.Ops)
		}
	}
	// Hovering the TOP/PORT/FRONT/AFT quick buttons below also highlights that 3D quad.
	if hoveredFaceName == "" {
		switch {
		case p.ov.vcTop.Hovered():
			hoveredFaceName = "TOP"
		case p.ov.vcPort.Hovered():
			hoveredFaceName = "PORT"
		case p.ov.vcFront.Hovered():
			hoveredFaceName = "FRONT"
		case p.ov.vcAft.Hovered():
			hoveredFaceName = "AFT"
		}
	}

	var hoveredFace *projectedViewCubeFace
	for i := range faces {
		f := &faces[i]
		var fp clip.Path
		fp.Begin(gtx.Ops)
		fp.MoveTo(f.quad[0])
		fp.LineTo(f.quad[1])
		fp.LineTo(f.quad[2])
		fp.LineTo(f.quad[3])
		fp.Close()

		var fill color.NRGBA
		if f.name == hoveredFaceName {
			fill = color.NRGBA{
				R: th.Pal.AccentPrimary.R,
				G: th.Pal.AccentPrimary.G,
				B: th.Pal.AccentPrimary.B,
				A: 85,
			}
			hoveredFace = f
		} else if th.Dark {
			fill = color.NRGBA{R: f.tone, G: f.tone + 3, B: f.tone + 7, A: 0xD8}
		} else {
			v := uint8(248 - int(f.tone))
			fill = color.NRGBA{R: v, G: v - 2, B: v - 5, A: 0xD8}
		}
		paint.FillShape(gtx.Ops, fill, clip.Outline{Path: fp.End()}.Op())
	}

	// Crisp cube wireframe edges.
	edges := [12][2]int{
		{0, 1}, {1, 2}, {2, 3}, {3, 0},
		{4, 5}, {5, 6}, {6, 7}, {7, 4},
		{0, 4}, {1, 5}, {2, 6}, {3, 7},
	}
	var wire clip.Path
	wire.Begin(gtx.Ops)
	for _, e := range edges {
		wire.MoveTo(pts[e[0]])
		wire.LineTo(pts[e[1]])
	}
	paint.FillShape(gtx.Ops, pal.plateBorder, clip.Stroke{Path: wire.End(), Width: 1.1}.Op())

	// Highlighted hovered face border + centered crisp face label.
	if hoveredFace != nil {
		var hp clip.Path
		hp.Begin(gtx.Ops)
		hp.MoveTo(hoveredFace.quad[0])
		hp.LineTo(hoveredFace.quad[1])
		hp.LineTo(hoveredFace.quad[2])
		hp.LineTo(hoveredFace.quad[3])
		hp.Close()
		paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: hp.End(), Width: 1.5}.Op())

		macro := op.Record(gtx.Ops)
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		mgtx.Constraints.Max = image.Pt(boxW, boxH)
		lbl := material.Body2(th.Mat, hoveredFace.name)
		lbl.TextSize = unit.Sp(12)
		lbl.Font.Weight = font.SemiBold
		lbl.Color = th.Pal.TextPrimary
		lbl.MaxLines = 1
		dims := lbl.Layout(mgtx)
		call := macro.Stop()

		lx := clampInt(int(math.Round(float64(hoveredFace.center.X)))-dims.Size.X/2, 2, max(2, boxW-dims.Size.X-2))
		ly := clampInt(int(math.Round(float64(hoveredFace.center.Y)))-(dims.Size.Y-dims.Baseline)/2, 2, max(2, boxH-dims.Size.Y-2))
		st := op.Offset(image.Pt(lx, ly)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		st.Pop()
	}

	// Right side: Live rotating XYZ Triad centered at (boxW*0.76, boxH*0.54).
	right, up, _ := cam.Basis()
	projectVec := func(v math3d.Vec3, cx, cy, scale float32) f32.Point {
		px := float32(v.Dot(right)) * scale
		py := -float32(v.Dot(up)) * scale
		return f32.Pt(cx+px, cy+py)
	}
	triCX := float32(boxW) * 0.76
	triCY := float32(boxH) * 0.54
	triScale := float32(min(boxW, boxH)) * 0.30
	axes := [3]struct {
		dir   math3d.Vec3
		col   color.NRGBA
		label string
	}{
		{math3d.Vec3{X: 1}, pal.crimson, "X"},
		{math3d.Vec3{Y: 1}, pal.amber, "Y"},
		{math3d.Vec3{Z: 1}, pal.steelBlue, "Z"},
	}
	origin := f32.Pt(triCX, triCY)
	for _, ax := range axes {
		tip := projectVec(ax.dir, triCX, triCY, triScale)
		var ap clip.Path
		ap.Begin(gtx.Ops)
		ap.MoveTo(origin)
		ap.LineTo(tip)
		paint.FillShape(gtx.Ops, ax.col, clip.Stroke{Path: ap.End(), Width: 2.0}.Op())
		lblX := clampInt(int(tip.X)-4, 2, boxW-14)
		lblY := clampInt(int(tip.Y)-8, 2, boxH-16)
		drawOverlayText(gtx, th, ax.label, lblX, lblY, unit.Sp(12), ax.col)
	}

	cubeArea.Pop()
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
	valid    bool
	origin   math3d.Vec3
	originPt f32.Point
	axisLen  float64
	basis    [3]math3d.Vec3
	tipPts   [3]f32.Point
	tipOK    [3]bool
	badgePts [3]f32.Point
	badgeOK  [3]bool
	// 6-handle directional scale geometry (0..2 = +X/+Y/+Z, 3..5 = -X/-Y/-Z -> hitIDs 6..8).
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

func (p *ViewportPanel) drawEmptySceneOriginZAxis(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	pOrig, okOrig := projectWorldToScreen(cam, math3d.Vec3{}, physW, physH)
	pPos, okPos := projectWorldToScreen(cam, math3d.Vec3{Z: 4.0}, physW, physH)
	pNeg, okNeg := projectWorldToScreen(cam, math3d.Vec3{Z: -2.0}, physW, physH)
	if !okOrig {
		return
	}
	if okNeg {
		var neg clip.Path
		neg.Begin(gtx.Ops)
		neg.MoveTo(pNeg)
		neg.LineTo(pOrig)
		paint.FillShape(gtx.Ops, color.NRGBA{R: 0x4A, G: 0x8F, B: 0xE7, A: 0x40}, clip.Stroke{Path: neg.End(), Width: 1.2}.Op())
	}
	if okPos {
		var pos clip.Path
		pos.Begin(gtx.Ops)
		pos.MoveTo(pOrig)
		pos.LineTo(pPos)
		paint.FillShape(gtx.Ops, color.NRGBA{R: 0x4A, G: 0x8F, B: 0xE7, A: 0x98}, clip.Stroke{Path: pos.End(), Width: 1.4}.Op())
		for _, zTick := range []float64{1.0, 2.0, 3.0} {
			if tp, ok := projectWorldToScreen(cam, math3d.Vec3{Z: zTick}, physW, physH); ok {
				var tick clip.Path
				tick.Begin(gtx.Ops)
				tick.MoveTo(f32.Pt(tp.X-3, tp.Y))
				tick.LineTo(f32.Pt(tp.X+3, tp.Y))
				paint.FillShape(gtx.Ops, color.NRGBA{R: 0x4A, G: 0x8F, B: 0xE7, A: 0x88}, clip.Stroke{Path: tick.End(), Width: 1.1}.Op())
			}
		}
		lx := clampInt(int(pPos.X)+5, 4, physW-20)
		ly := clampInt(int(pPos.Y)-8, 4, physH-16)
		drawOverlayText(gtx, th, "Z", lx, ly, unit.Sp(12), color.NRGBA{R: 0x6A, G: 0xAC, B: 0xF8, A: 0xCC})
	}
	drawFilledCircle(gtx.Ops, pOrig, 2.5, pal.steelBlue)
}

func (p *ViewportPanel) selectedGizmoOrigin() (math3d.Vec3, bool) {
	if p == nil || p.ctrl == nil {
		return math3d.Vec3{}, false
	}
	if p.ctrl.SelectedHardwareID != "" && p.ctrl.LiveHardware != nil {
		if it := p.ctrl.LiveHardware.Find(p.ctrl.SelectedHardwareID); it != nil {
			return it.PositionCAD, true
		}
	}
	if p.ctrl.SelectedComp > 0 {
		if cur := p.ctrl.Store.Snapshot(); cur != nil {
			sel := int(p.ctrl.SelectedComp)
			nFus := len(cur.Geometry.Fuselages)
			if sel <= nFus {
				f := cur.Geometry.Fuselages[sel-1]
				if len(f.Sections) > 0 {
					mid := f.Sections[len(f.Sections)/2]
					return math3d.Vec3{X: f.OriginCAD.X + mid.StationX, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + mid.CenterZ}, true
				}
				return f.OriginCAD, true
			}
			if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
				return cur.Geometry.Wings[wIdx].OriginCAD, true
			}
		}
	}
	if info := p.ctrl.ResolvePartInspectInfo(); info.Valid && !info.IsHover {
		return info.Pivot, true
	}
	return math3d.Vec3{}, false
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
	hasSel := p.ctrl.SelectedComp > 0 || p.ctrl.SelectedHardwareID != ""
	if !hasSel {
		return activeGizmoGeometry{}
	}

	sc := p.ctrl.Scene()
	var origin math3d.Vec3
	axisLen := clampF64(cam.Distance*0.13, 0.75, 2.6)
	fromVisibleSceneGizmo := false
	if sc != nil && sc.Gizmo != nil && sc.Gizmo.Visible {
		origin = sc.Gizmo.Origin
		if sc.Gizmo.Scale > 0 {
			axisLen = sc.Gizmo.Scale
		}
		fromVisibleSceneGizmo = true
	} else if pivot, ok := p.selectedGizmoOrigin(); ok {
		origin = pivot
	} else if info := p.ctrl.ResolvePartInspectInfo(); info.Valid {
		origin = info.Pivot
	} else {
		return activeGizmoGeometry{}
	}

	if !fromVisibleSceneGizmo && p.gizmoAxis >= 0 && p.gizmoMode == "move" {
		origin = origin.Add(p.gizmoPreviewDelta)
	}

	oPt, ok := projectWorldToScreen(cam, origin, physW, physH)
	if !ok {
		return activeGizmoGeometry{}
	}

	basis := [3]math3d.Vec3{
		{X: 1},
		{Y: 1},
		{Z: 1},
	}
	if p.ctrl.Viewport.LocalFrame {
		rot := p.selectedRotationDeg()
		if rot.X != 0 || rot.Y != 0 || rot.Z != 0 {
			for i := 0; i < 3; i++ {
				basis[i] = rotateVec3EulerDeg(basis[i], rot)
			}
		}
	}

	mode := p.activeGizmoMode()
	g := activeGizmoGeometry{
		valid:    true,
		origin:   origin,
		originPt: oPt,
		axisLen:  axisLen,
		basis:    basis,
		isScale:  mode == "scale",
		isRotate: mode == "rotate",
		mode:     mode,
	}

	for i := 0; i < 3; i++ {
		tipWorld := origin.Add(basis[i].Scale(axisLen))
		tPt, ok := projectWorldToScreen(cam, tipWorld, physW, physH)
		if !ok {
			continue
		}
		g.tipPts[i] = tPt
		g.tipOK[i] = true
		dx := tPt.X - oPt.X
		dy := tPt.Y - oPt.Y
		d := float32(math.Hypot(float64(dx), float64(dy)))
		if d > 10 {
			nx, ny := dx/d, dy/d
			g.badgePts[i] = f32.Pt(tPt.X+nx*16, tPt.Y+ny*16)
			g.badgeOK[i] = true
		}
	}

	if g.isScale {
		boxCenter, half, okBounds := p.selectedPartBoundsForScale()
		if !okBounds {
			boxCenter = origin
			half = [3]float64{axisLen * 0.25, axisLen * 0.25, axisLen * 0.25}
		}
		handleLen := clampF64(axisLen*0.58, 0.35, 1.35)
		for k := 0; k < 6; k++ {
			ax := k % 3
			sign := 1.0
			if k >= 3 {
				sign = -1.0
			}
			dir := basis[ax].Scale(sign)
			baseWorld := boxCenter.Add(dir.Scale(half[ax]))
			tipWorld := baseWorld.Add(dir.Scale(handleLen))
			bPt, bOK := projectWorldToScreen(cam, baseWorld, physW, physH)
			tPt, tOK := projectWorldToScreen(cam, tipWorld, physW, physH)
			if !bOK || !tOK {
				continue
			}
			g.scaleBasePts[k] = bPt
			g.scaleBaseOK[k] = true
			g.scaleTipPts[k] = tPt
			g.scaleTipOK[k] = true
			dx := tPt.X - bPt.X
			dy := tPt.Y - bPt.Y
			d := float32(math.Hypot(float64(dx), float64(dy)))
			if d > 4 {
				nx, ny := dx/d, dy/d
				g.scaleBadgePts[k] = f32.Pt(tPt.X+nx*16, tPt.Y+ny*16)
				g.scaleBadgeOK[k] = true
			} else {
				g.scaleBadgePts[k] = tPt
				g.scaleBadgeOK[k] = true
			}
		}
	}
	return g
}

func (p *ViewportPanel) selectedPartBoundsForScale() (math3d.Vec3, [3]float64, bool) {
	if p == nil || p.ctrl == nil {
		return math3d.Vec3{}, [3]float64{}, false
	}
	if p.ctrl.SelectedHardwareID != "" && p.ctrl.LiveHardware != nil {
		if it := p.ctrl.LiveHardware.Find(p.ctrl.SelectedHardwareID); it != nil {
			return it.PositionCAD, [3]float64{
				math.Max(it.LengthM*0.5, 0.04),
				math.Max(it.WidthM*0.5, 0.04),
				math.Max(it.HeightM*0.5, 0.04),
			}, true
		}
	}
	cur := p.ctrl.Store.Snapshot()
	if cur != nil && p.ctrl.SelectedComp > 0 {
		sel := int(p.ctrl.SelectedComp)
		nFus := len(cur.Geometry.Fuselages)
		if sel <= nFus {
			f := cur.Geometry.Fuselages[sel-1]
			if len(f.Sections) > 0 {
				minX, maxX := fuselageBoundsX(f)
				minY, maxY := fuselageBoundsY(f)
				minZ, maxZ := fuselageBoundsZ(f)
				center := math3d.Vec3{
					X: f.OriginCAD.X + 0.5*(minX+maxX),
					Y: 0.5 * (minY + maxY),
					Z: 0.5 * (minZ + maxZ),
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

// hitTestActiveGizmo tests the active 3D transform gizmo in screen space against
// projected shafts + circular X/Y/Z tip badges (20px radius), XY/XZ/YZ planar
// squares, and 3D rotation rings (14px radius in Rotate mode).
func (p *ViewportPanel) hitTestActiveGizmo(cam camera.State, pos f32.Point, physW, physH int) (int, bool) {
	g := p.resolveActiveGizmoGeometry(cam, physW, physH)
	if !g.valid {
		return gizmoHitNone, false
	}
	px, py := float64(pos.X), float64(pos.Y)

	if g.isRotate {
		const ringHitRadiusPx = 14.0
		const segs = 40
		radius := g.axisLen * 0.88
		bestHit := gizmoHitNone
		bestDist := ringHitRadiusPx + 1.0
		for i := 0; i < 3; i++ {
			u := g.basis[(i+1)%3]
			v := g.basis[(i+2)%3]
			var prev f32.Point
			hasPrev := false
			for s := 0; s <= segs; s++ {
				ang := float64(s) * 2.0 * math.Pi / segs
				pt3 := g.origin.Add(u.Scale(radius * math.Cos(ang))).Add(v.Scale(radius * math.Sin(ang)))
				cur, ok := projectWorldToScreen(cam, pt3, physW, physH)
				if !ok {
					hasPrev = false
					continue
				}
				if hasPrev {
					d := pointToSegDist2D(px, py, float64(prev.X), float64(prev.Y), float64(cur.X), float64(cur.Y))
					if d <= ringHitRadiusPx && (bestHit < 0 || d < bestDist) {
						bestHit = i
						bestDist = d
					}
				}
				prev = cur
				hasPrev = true
			}
		}
		return bestHit, bestHit >= 0
	}

	if g.isScale {
		const scaleHitRadiusPx = 22.0
		bestBadge := gizmoHitNone
		bestBadgeDist := scaleHitRadiusPx + 1.0
		for k := 0; k < 6; k++ {
			if !g.scaleBadgeOK[k] {
				continue
			}
			d := math.Hypot(px-float64(g.scaleBadgePts[k].X), py-float64(g.scaleBadgePts[k].Y))
			if d <= scaleHitRadiusPx && (bestBadge < 0 || d < bestBadgeDist) {
				bestBadge = scaleHandleHitID(k)
				bestBadgeDist = d
			}
		}
		if bestBadge >= 0 {
			return bestBadge, true
		}
		bestAxis := gizmoHitNone
		bestDist := scaleHitRadiusPx + 1.0
		for k := 0; k < 6; k++ {
			if !g.scaleBaseOK[k] || !g.scaleTipOK[k] {
				continue
			}
			endPt := g.scaleTipPts[k]
			if g.scaleBadgeOK[k] {
				dx := g.scaleBadgePts[k].X - g.scaleBasePts[k].X
				dy := g.scaleBadgePts[k].Y - g.scaleBasePts[k].Y
				if L := float32(math.Hypot(float64(dx), float64(dy))); L > 1e-3 {
					endPt = f32.Pt(g.scaleBadgePts[k].X+(dx/L)*12, g.scaleBadgePts[k].Y+(dy/L)*12)
				} else {
					endPt = g.scaleBadgePts[k]
				}
			}
			d := pointToSegDist2D(px, py, float64(g.scaleBasePts[k].X), float64(g.scaleBasePts[k].Y), float64(endPt.X), float64(endPt.Y))
			if d <= scaleHitRadiusPx && (bestAxis < 0 || d < bestDist) {
				bestAxis = scaleHandleHitID(k)
				bestDist = d
			}
		}
		return bestAxis, bestAxis >= 0
	}

	// 1. Check circular X/Y/Z tip badges first so grabbing a badge always wins.
	const axisHitRadiusPx = 20.0
	bestBadge := gizmoHitNone
	bestBadgeDist := axisHitRadiusPx + 1.0
	for i := 0; i < 3; i++ {
		if !g.badgeOK[i] {
			continue
		}
		d := math.Hypot(px-float64(g.badgePts[i].X), py-float64(g.badgePts[i].Y))
		if d <= axisHitRadiusPx && (bestBadge < 0 || d < bestBadgeDist) {
			bestBadge = i
			bestBadgeDist = d
		}
	}
	if bestBadge >= 0 {
		return bestBadge, true
	}

	// 2. Check XY/XZ/YZ planar squares in Move/Select mode (offset cleanly from shafts).
	if !g.isScale {
		quads := g.planeQuads(cam, physW, physH)
		for _, q := range quads {
			if !q.ok {
				continue
			}
			// Reject degenerate edge-on quads (< 16 px^2 projected area).
			area := math.Abs(float64((q.pts[1].X-q.pts[0].X)*(q.pts[2].Y-q.pts[0].Y)-(q.pts[2].X-q.pts[0].X)*(q.pts[1].Y-q.pts[0].Y))) +
				math.Abs(float64((q.pts[2].X-q.pts[0].X)*(q.pts[3].Y-q.pts[0].Y)-(q.pts[3].X-q.pts[0].X)*(q.pts[2].Y-q.pts[0].Y)))
			if area < 32.0 {
				continue
			}
			if pointInConvexQuad2D(pos, q.pts) {
				return q.hitID, true
			}
		}
	}

	// 3. Check axis shafts all the way from origin through the tip badge (+12px).
	bestAxis := gizmoHitNone
	bestDist := axisHitRadiusPx + 1.0
	for i := 0; i < 3; i++ {
		if !g.tipOK[i] {
			continue
		}
		endPt := g.tipPts[i]
		if g.badgeOK[i] {
			dx := g.badgePts[i].X - g.originPt.X
			dy := g.badgePts[i].Y - g.originPt.Y
			if L := float32(math.Hypot(float64(dx), float64(dy))); L > 1e-3 {
				endPt = f32.Pt(g.badgePts[i].X+(dx/L)*12, g.badgePts[i].Y+(dy/L)*12)
			} else {
				endPt = g.badgePts[i]
			}
		}
		d := pointToSegDist2D(px, py, float64(g.originPt.X), float64(g.originPt.Y), float64(endPt.X), float64(endPt.Y))
		if d <= axisHitRadiusPx && (bestAxis < 0 || d < bestDist) {
			bestAxis = i
			bestDist = d
		}
	}
	return bestAxis, bestAxis >= 0
}

// drawTransformGizmoOverlay draws a bold, high-contrast RGB 3D CAD gizmo
// (5.0px/6.5px shafts with dark outline halos, 18x12px solid arrowheads,
// translucent XY/XZ/YZ planar move squares, 11px circular X/Y/Z tip badges,
// orthogonal 3D rotation rings in Rotate mode, hover highlight, and pivot ring).
func (p *ViewportPanel) drawTransformGizmoOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH, bottomReservedPx int,
) {
	g := p.resolveActiveGizmoGeometry(cam, physW, physH)
	if !g.valid {
		return
	}
	origin := g.origin
	oPt := g.originPt
	axisLen := g.axisLen

	activeAxis := p.gizmoAxis
	if activeAxis < 0 {
		activeAxis = p.ctrl.ActiveGizmoAxis
	}
	hoverAxis := p.gizmoHoverAxis
	isHighlighted := func(hitID int) bool {
		return activeAxis == hitID || (activeAxis < 0 && hoverAxis == hitID)
	}

	// Bold RGB CAD axis colors + brightened hover/active colors + dark contrast halo.
	colX := color.NRGBA{R: 0xE5, G: 0x48, B: 0x4D, A: 0xFF}
	colY := color.NRGBA{R: 0x3D, G: 0xC2, B: 0x67, A: 0xFF}
	colZ := color.NRGBA{R: 0x42, G: 0x90, B: 0xF5, A: 0xFF}
	brightX := color.NRGBA{R: 0xFF, G: 0x7A, B: 0x7A, A: 0xFF}
	brightY := color.NRGBA{R: 0x72, G: 0xEE, B: 0x98, A: 0xFF}
	brightZ := color.NRGBA{R: 0x7C, G: 0xBC, B: 0xFF, A: 0xFF}
	haloCol := color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xBF}

	axes := [3]struct {
		dir    math3d.Vec3
		col    color.NRGBA
		bright color.NRGBA
		label  string
	}{
		{g.basis[0], colX, brightX, "X"},
		{g.basis[1], colY, brightY, "Y"},
		{g.basis[2], colZ, brightZ, "Z"},
	}

	if g.isRotate {
		for i, ax := range axes {
			u := axes[(i+1)%3].dir
			v := axes[(i+2)%3].dir
			col := ax.col
			wStroke := float32(4.2)
			haloW := float32(6.4)
			if isHighlighted(i) {
				col = ax.bright
				wStroke = 5.8
				haloW = 8.0
			}
			drawProjected3DRing(gtx.Ops, cam, origin, u, v, axisLen*0.88, haloCol, haloW, physW, physH)
			drawProjected3DRing(gtx.Ops, cam, origin, u, v, axisLen*0.88, col, wStroke, physW, physH)
		}
	} else {
		if !g.isScale {
			planeCols := [3]struct {
				col    color.NRGBA
				bright color.NRGBA
			}{
				{colZ, brightZ}, // XY plane (normal Z)
				{colY, brightY}, // XZ plane (normal Y)
				{colX, brightX}, // YZ plane (normal X)
			}
			quads := g.planeQuads(cam, physW, physH)
			for idx, q := range quads {
				if !q.ok {
					continue
				}
				hi := isHighlighted(q.hitID)
				baseCol := planeCols[idx].col
				if hi {
					baseCol = planeCols[idx].bright
				}
				var qp clip.Path
				qp.Begin(gtx.Ops)
				qp.MoveTo(q.pts[0])
				qp.LineTo(q.pts[1])
				qp.LineTo(q.pts[2])
				qp.LineTo(q.pts[3])
				qp.Close()
				fill := baseCol
				if hi {
					fill.A = 0x8C
				} else {
					fill.A = 0x48
				}
				paint.FillShape(gtx.Ops, fill, clip.Outline{Path: qp.End()}.Op())

				var ep clip.Path
				ep.Begin(gtx.Ops)
				ep.MoveTo(q.pts[0])
				ep.LineTo(q.pts[1])
				ep.LineTo(q.pts[2])
				ep.LineTo(q.pts[3])
				ep.Close()
				edge := baseCol
				edgeW := float32(1.6)
				if hi {
					edge.A = 0xFF
					edgeW = 2.6
				} else {
					edge.A = 0xCC
				}
				paint.FillShape(gtx.Ops, edge, clip.Stroke{Path: ep.End(), Width: edgeW}.Op())
			}
		}

		if g.isScale {
			if hoverAxis != gizmoHitNone {
				pointer.CursorGrab.Add(gtx.Ops)
			}
			for k := 0; k < 6; k++ {
				if !g.scaleBaseOK[k] || !g.scaleTipOK[k] {
					continue
				}
				hitID := scaleHandleHitID(k)
				ax := axes[k%3]
				hi := isHighlighted(hitID)
				col := ax.col
				strokeW := float32(4.5)
				haloW := float32(6.5)
				if hi {
					col = ax.bright
					strokeW = 6.0
					haloW = 8.0
				}
				drawBoldGizmoArrow(gtx.Ops, g.scaleBasePts[k], g.scaleTipPts[k], col, haloCol, strokeW, haloW, true, hi)
				if g.scaleBadgeOK[k] {
					bc := g.scaleBadgePts[k]
					badgeR := float32(12.0)
					if hi {
						badgeR = 13.5
					}
					drawFilledCircle(gtx.Ops, bc, badgeR+1.4, haloCol)
					drawFilledCircle(gtx.Ops, bc, badgeR, col)
					drawCenteredGizmoBadgeText(gtx, th, gizmoAxisLabel(hitID), bc, color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xFF})
				}
			}
		} else {
			// Bold 5.0px (6.5px hovered/active) RGB shafts with 7.0px dark outline halo,
			// sharp 18x12px solid vector cones, and 11px circular X/Y/Z tip handles.
			for i, ax := range axes {
				if !g.tipOK[i] {
					continue
				}
				tPt := g.tipPts[i]
				hi := isHighlighted(i)
				col := ax.col
				strokeW := float32(5.0)
				haloW := float32(7.0)
				if hi {
					col = ax.bright
					strokeW = 6.5
					haloW = 8.5
				}
				drawBoldGizmoArrow(gtx.Ops, oPt, tPt, col, haloCol, strokeW, haloW, false, hi)
				if g.badgeOK[i] {
					bc := g.badgePts[i]
					badgeR := float32(11.0)
					if hi {
						badgeR = 12.5
					}
					drawFilledCircle(gtx.Ops, bc, badgeR+1.4, haloCol)
					drawFilledCircle(gtx.Ops, bc, badgeR, col)
					drawCenteredGizmoBadgeText(gtx, th, ax.label, bc, color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xFF})
				}
			}
		}
	}

	// Crisp white/Signal Orange central pivot ring with dark contrast halo.
	drawFilledCircle(gtx.Ops, oPt, 8.6, haloCol)
	drawFilledCircle(gtx.Ops, oPt, 5.4, color.NRGBA{R: 0xF5, G: 0xF7, B: 0xFA, A: 0xFF})
	drawCircleStroke(gtx.Ops, oPt, 7.2, pal.signalOrange, 2.2)

	// Compact direct-nudge & precision frame/snap bar docked bottom-left above the tool strip.
	if physW >= 480 && physH >= 260 {
		barH := gtx.Dp(unit.Dp(26))
		yPos := max(44, physH-bottomReservedPx-barH-gtx.Dp(unit.Dp(8)))
		xPos := gtx.Dp(unit.Dp(10))
		frameLbl := "GLOBAL"
		if p.ctrl.Viewport.LocalFrame {
			frameLbl = "LOCAL"
		}
		snapLbl := fmt.Sprintf("SNAP %.0f°", p.ctrl.EffectiveAngleSnapDeg())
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
					lbl := material.Body2(th.Mat, fmt.Sprintf("PIVOT %.2f, %.2f, %.2f m", origin.X, origin.Y, origin.Z))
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
					return p.gizmoPrecisionBtn(gtx, th, pal, &p.ov.angleSnapClick, snapLbl, false, func() {
						p.ctrl.CycleAngleSnapDeg()
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoPrecisionBtn(gtx, th, pal, &p.ov.attachSnapClick, nodesLbl, p.ctrl.Viewport.AttachSnapNodes, func() {
						p.ctrl.Viewport.AttachSnapNodes = !p.ctrl.Viewport.AttachSnapNodes
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[0], "-X", colX, 0, -0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[1], "+X", colX, 0, 0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[2], "-Y", colY, 1, -0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[3], "+Y", colY, 1, 0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[4], "-Z", colZ, 2, -0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[5], "+Z", colZ, 2, 0.10)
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

func (p *ViewportPanel) selectedRotationDeg() math3d.Vec3 {
	m := p.ctrl.Store.Snapshot()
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

func drawProjected3DRing(
	ops *op.Ops,
	cam camera.State,
	center, u, v math3d.Vec3,
	radius float64,
	col color.NRGBA,
	width float32,
	physW, physH int,
) {
	const segs = 40
	var path clip.Path
	path.Begin(ops)
	started := false
	for i := 0; i <= segs; i++ {
		ang := float64(i) * 2.0 * math.Pi / segs
		pt3 := center.Add(u.Scale(radius * math.Cos(ang))).Add(v.Scale(radius * math.Sin(ang)))
		spt, ok := projectWorldToScreen(cam, pt3, physW, physH)
		if !ok {
			started = false
			continue
		}
		if !started {
			path.MoveTo(spt)
			started = true
		} else {
			path.LineTo(spt)
		}
	}
	paint.FillShape(ops, col, clip.Stroke{Path: path.End(), Width: width}.Op())
}

func (p *ViewportPanel) gizmoPrecisionBtn(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	clk *widget.Clickable,
	label string,
	active bool,
	onClick func(),
) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(20))
			macro := op.Record(gtx.Ops)
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = pal.inkSecondary
			if active {
				lbl.Color = pal.signalOrange
			}
			lbl.MaxLines = 1
			td := layout.Inset{Left: unit.Dp(5), Right: unit.Dp(5)}.Layout(gtx, lbl.Layout)
			tCall := macro.Stop()
			w := max(td.Size.X, gtx.Dp(unit.Dp(42)))
			rect := image.Rect(0, 0, w, h)
			bg := th.Pal.BgElevated
			if active {
				bg = th.Pal.BgSelection
			} else if clk.Hovered() {
				bg = th.Pal.BgHover
			}
			paint.FillShape(gtx.Ops, bg, clip.Rect(rect).Op())
			border := pal.plateBorder
			if active {
				border = pal.signalOrange
			}
			paint.FillShape(gtx.Ops, border, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
			off := op.Offset(image.Pt((w-td.Size.X)/2, max(0, (h-td.Size.Y)/2))).Push(gtx.Ops)
			tCall.Add(gtx.Ops)
			off.Pop()
			return layout.Dimensions{Size: image.Pt(w, h)}
		})
	})
}

type wingNodeHandle struct {
	wingIdx int
	secIdx  int
	kind    string // "le", "te", "thick"
	label   string
	pos3D   math3d.Vec3
}

func (p *ViewportPanel) selectedWingNodeHandles() []wingNodeHandle {
	m := p.ctrl.Store.Snapshot()
	if m == nil || p.ctrl.SelectedComp == 0 {
		return nil
	}
	nFus := len(m.Geometry.Fuselages)
	wIdx := int(p.ctrl.SelectedComp) - nFus - 1
	if wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
		return nil
	}
	w := m.Geometry.Wings[wIdx]
	if len(w.Sections) < 2 {
		return nil
	}
	handles := make([]wingNodeHandle, 0, len(w.Sections)*2+1)
	curX, curY, curZ := w.OriginCAD.X, w.OriginCAD.Y, w.OriginCAD.Z
	for i, sec := range w.Sections {
		if i > 0 {
			prev := w.Sections[i-1]
			dy := sec.SpanY - prev.SpanY
			curX += math.Tan(prev.SweepRad)*dy + sec.OffsetCAD.X
			curY = w.OriginCAD.Y + sec.SpanY + sec.OffsetCAD.Y
			curZ += math.Tan(prev.Dihedral)*dy + sec.OffsetCAD.Z
		}
		le := math3d.Vec3{X: curX, Y: curY, Z: curZ}
		te := math3d.Vec3{X: curX + sec.Chord, Y: curY, Z: curZ}
		tag := fmt.Sprintf("S%d", i+1)
		if i == 0 {
			tag = "ROOT"
		} else if i == len(w.Sections)-1 {
			tag = "TIP"
		}
		handles = append(handles,
			wingNodeHandle{wingIdx: wIdx, secIdx: i, kind: "le", label: tag + " LE", pos3D: le},
			wingNodeHandle{wingIdx: wIdx, secIdx: i, kind: "te", label: tag + " TE", pos3D: te},
		)
		if i == len(w.Sections)-1 {
			thick := sec.Airfoil.ThickMax
			if thick <= 0 {
				thick = 0.08
			}
			thPt := math3d.Vec3{X: curX + sec.Chord*0.30, Y: curY, Z: curZ + sec.Chord*thick*0.65 + 0.14}
			handles = append(handles, wingNodeHandle{wingIdx: wIdx, secIdx: i, kind: "thick", label: "THICK", pos3D: thPt})
		}
	}
	return handles
}

func (p *ViewportPanel) drawWingNodeHandlesOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	handles := p.selectedWingNodeHandles()
	if len(handles) == 0 {
		return
	}
	// Draw crisp wireframe connecting LE/TE nodes
	for i := 0; i+1 < len(handles); i += 2 {
		if handles[i].kind != "le" || handles[i+1].kind != "te" {
			break
		}
		a, okA := projectWorldToScreen(cam, handles[i].pos3D, physW, physH)
		b, okB := projectWorldToScreen(cam, handles[i+1].pos3D, physW, physH)
		if okA && okB {
			drawDashedLine(gtx.Ops, a, b, pal.signalOrange, 1.4, 5, 3)
		}
	}
	for i, h := range handles {
		pt, ok := projectWorldToScreen(cam, h.pos3D, physW, physH)
		if !ok {
			continue
		}
		r := 5
		fill := pal.signalOrange
		if h.kind == "thick" {
			fill = pal.steelBlue
		}
		if p.wingNodeDragIdx == i {
			r = 7
			fill = color.NRGBA{R: 0xFF, G: 0xB0, B: 0x67, A: 0xFF}
		}
		box := image.Rect(int(pt.X)-r, int(pt.Y)-r, int(pt.X)+r, int(pt.Y)+r)
		paint.FillShape(gtx.Ops, fill, clip.Rect(box).Op())
		paint.FillShape(gtx.Ops, color.NRGBA{R: 0x10, G: 0x12, B: 0x15, A: 0xFF}, clip.Stroke{Path: clip.Rect(box).Path(), Width: 1.5}.Op())
		drawCanvasTag(gtx, th, pal, h.label, int(pt.X)+8, int(pt.Y)-10, fill, physW, physH)
	}
}

func (p *ViewportPanel) drawRuler3DOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	vp := &p.ctrl.Viewport
	if !vp.RulerHasP0 {
		drawCanvasTag(gtx, th, pal, "3D RULER · Click 2 points in viewport to measure", gtx.Dp(unit.Dp(12)), gtx.Dp(unit.Dp(48)), pal.signalOrange, physW, physH)
		return
	}
	s0, ok0 := projectWorldToScreen(cam, vp.RulerP0, physW, physH)
	if ok0 {
		drawFilledCircle(gtx.Ops, s0, 5.0, pal.signalOrange)
		drawCircleStroke(gtx.Ops, s0, 8.0, pal.inkPrimary, 1.5)
	}
	if !vp.RulerHasP1 {
		drawCanvasTag(gtx, th, pal, fmt.Sprintf("P0 (%.2f, %.2f, %.2f m) · Click P1", vp.RulerP0.X, vp.RulerP0.Y, vp.RulerP0.Z), gtx.Dp(unit.Dp(12)), gtx.Dp(unit.Dp(48)), pal.signalOrange, physW, physH)
		return
	}
	s1, ok1 := projectWorldToScreen(cam, vp.RulerP1, physW, physH)
	if ok1 {
		drawFilledCircle(gtx.Ops, s1, 5.0, pal.signalOrange)
		drawCircleStroke(gtx.Ops, s1, 8.0, pal.inkPrimary, 1.5)
	}
	if ok0 && ok1 {
		drawDashedLine(gtx.Ops, s0, s1, pal.signalOrange, 2.2, 6, 4)
		d := vp.RulerP1.Sub(vp.RulerP0)
		dist := d.Norm()
		horiz := math.Hypot(d.X, d.Y)
		elevDeg := math.Atan2(d.Z, math.Max(horiz, 1e-6)) * 180.0 / math.Pi
		azDeg := math.Atan2(d.Y, d.X) * 180.0 / math.Pi
		midX := int((s0.X + s1.X) * 0.5)
		midY := int((s0.Y + s1.Y) * 0.5)
		txt := fmt.Sprintf("%.3f m  |  Δ(%.2f, %.2f, %.2f)  |  EL %.1f° AZ %.1f°", dist, d.X, d.Y, d.Z, elevDeg, azDeg)
		drawCanvasTag(gtx, th, pal, txt, midX+10, midY-14, pal.signalOrange, physW, physH)
	}
}

func (p *ViewportPanel) drawBlueprintPlaneOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	bp := &p.ctrl.Viewport.BlueprintPlane
	if !bp.Active || bp.Image == nil {
		return
	}
	halfL := bp.ScaleM * 0.5
	aspect := float64(bp.Image.Bounds().Dy()) / float64(max(1, bp.Image.Bounds().Dx()))
	halfW := halfL * aspect
	corners3D := [4]math3d.Vec3{
		bp.Origin.Add(math3d.Vec3{X: -halfL, Y: -halfW, Z: 0}),
		bp.Origin.Add(math3d.Vec3{X: +halfL, Y: -halfW, Z: 0}),
		bp.Origin.Add(math3d.Vec3{X: +halfL, Y: +halfW, Z: 0}),
		bp.Origin.Add(math3d.Vec3{X: -halfL, Y: +halfW, Z: 0}),
	}
	var pts [4]f32.Point
	minX, minY := float32(physW), float32(physH)
	maxX, maxY := float32(0), float32(0)
	for i, c3 := range corners3D {
		sp, ok := projectWorldToScreen(cam, c3, physW, physH)
		if !ok {
			return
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
	w := int(maxX - minX)
	h := int(maxY - minY)
	if w < 16 || h < 16 {
		return
	}
	if p.ov.bpCachedImg != bp.Image {
		p.ov.bpCachedImg = bp.Image
		p.ov.bpImageOp = paint.NewImageOp(bp.Image)
	}
	// Draw translucent PNG inside projected bounding quad with 1px grid-aligned frame
	off := op.Offset(image.Pt(int(minX), int(minY))).Push(gtx.Ops)
	scaleX := float32(w) / float32(max(1, bp.Image.Bounds().Dx()))
	scaleY := float32(h) / float32(max(1, bp.Image.Bounds().Dy()))
	aff := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(scaleX, scaleY))).Push(gtx.Ops)
	p.ov.bpImageOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	aff.Pop()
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

func (p *ViewportPanel) gizmoNudgeBtn(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	clk *widget.Clickable,
	label string,
	axisCol color.NRGBA,
	axis int,
	deltaM float64,
) layout.Dimensions {
	if clk.Clicked(gtx) {
		p.ctrl.ActiveGizmoAxis = axis
		p.SimulateGizmoDrag(axis, deltaM, true)
	}
	return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(20))
			macro := op.Record(gtx.Ops)
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = axisCol
			lbl.MaxLines = 1
			td := layout.Inset{Left: unit.Dp(5), Right: unit.Dp(5)}.Layout(gtx, lbl.Layout)
			tCall := macro.Stop()
			w := max(td.Size.X, gtx.Dp(unit.Dp(26)))
			rect := image.Rect(0, 0, w, h)
			bg := th.Pal.BgElevated
			if clk.Hovered() {
				bg = th.Pal.BgHover
			}
			paint.FillShape(gtx.Ops, bg, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, pal.plateBorder, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
			off := op.Offset(image.Pt((w-td.Size.X)/2, max(0, (h-td.Size.Y)/2))).Push(gtx.Ops)
			tCall.Add(gtx.Ops)
			off.Pop()
			return layout.Dimensions{Size: image.Pt(w, h)}
		})
	})
}

// layoutSectionCutBar renders the toggleable flush bottom Section Cut X-Station slider bar
// (`X = 0..L m`) directly above the docked bottom viewport tool strip.
func (p *ViewportPanel) layoutSectionCutBar(gtx layout.Context, th *theme.Theme, physW, barY int) int {
	if p.ctrl == nil || (!p.ctrl.Viewport.ShowSectionBar && !p.ctrl.SliceActive) {
		return 0
	}
	pal := makeCADOverlayPalette(th)
	barH := gtx.Dp(unit.Dp(28))
	minX, maxX := p.ctrl.AirframeXBounds()
	spanX := maxX - minX
	if spanX < 0.5 {
		spanX = 16.0
		maxX = minX + spanX
	}
	curX := clampF64(float64(p.ctrl.SliceX), minX, maxX)
	norm := float32((curX - minX) / spanX)
	if !p.ov.secSlider.Dragging() {
		p.ov.secSlider.Value = norm
	}

	off := op.Offset(image.Pt(0, max(0, barY-barH))).Push(gtx.Ops)
	defer off.Pop()

	rect := image.Rect(0, 0, physW, barH)
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect(rect).Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Max: image.Pt(physW, 1)}.Op())
	paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(3, barH)}.Op())

	components.HRow(gtx, barH, unit.Dp(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, "SECTION CUT X")
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = pal.signalOrange
			lbl.MaxLines = 1
			return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CenteredLabel(gtx, barH, layout.W, lbl)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.ov.secDec, "-0.25m", false, barH-4, func() {
				next := clampF64(float64(p.ctrl.SliceX)-0.25, minX, maxX)
				p.ctrl.SliceActive = true
				p.ctrl.SliceX = float32(next)
				p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				dims, changed := layoutMachinedSectionSlider(gtx, th, pal, &p.ov.secSlider)
				if changed {
					p.ctrl.SliceActive = true
					p.ctrl.SliceX = float32(minX + float64(p.ov.secSlider.Value)*spanX)
					p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
				}
				return dims
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.ov.secInc, "+0.25m", false, barH-4, func() {
				next := clampF64(float64(p.ctrl.SliceX)+0.25, minX, maxX)
				p.ctrl.SliceActive = true
				p.ctrl.SliceX = float32(next)
				p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			txt := fmt.Sprintf("X = %5.2f / %.2f m", curX, maxX)
			lbl := material.Body2(th.Mat, txt)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = pal.inkPrimary
			lbl.MaxLines = 1
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.CenteredLabel(gtx, barH, layout.E, lbl)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return dockedToolButton(gtx, th, &p.ov.secOff, "OFF", false, barH-4, func() {
				p.ctrl.SliceActive = false
				p.ctrl.Viewport.ShowSectionBar = false
				p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
			})
		}),
	)
	return barH
}

func layoutMachinedSectionSlider(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	fl *widget.Float,
) (layout.Dimensions, bool) {
	h := gtx.Dp(unit.Dp(20))
	w := max(gtx.Dp(unit.Dp(80)), gtx.Constraints.Max.X)
	trackH := gtx.Dp(unit.Dp(4))
	thumbW := gtx.Dp(unit.Dp(8))
	thumbH := gtx.Dp(unit.Dp(14))

	changed := fl.Update(gtx)
	val := fl.Value
	if val < 0 {
		val = 0
	} else if val > 1 {
		val = 1
	}

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(w, h))
	cy := h / 2
	trackY0 := cy - trackH/2
	trackY1 := trackY0 + trackH
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, trackY0), Max: image.Pt(w, trackY1)}.Op())
	fillW := int(float32(w) * val)
	if fillW > 0 {
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Min: image.Pt(0, trackY0), Max: image.Pt(fillW, trackY1)}.Op())
	}
	tx := clampInt(fillW-thumbW/2, 0, max(0, w-thumbW))
	ty := (h - thumbH) / 2
	thumbRect := image.Rect(tx, ty, tx+thumbW, ty+thumbH)
	paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect(thumbRect).Op())
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Stroke{Path: clip.Rect(thumbRect).Path(), Width: 1}.Op())
	fl.Layout(sgtx, layout.Horizontal, unit.Dp(thumbW))
	return layout.Dimensions{Size: image.Pt(w, h)}, changed
}

func (p *ViewportPanel) drawSectionCutCanvasPlane(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	sc := p.ctrl.Scene()
	var zMin, zMax float64 = -1.8, 2.2
	if sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
		zMin = sc.Primary.BBox.Min.Z - 0.4
		zMax = sc.Primary.BBox.Max.Z + 0.4
	}
	sx := float64(p.ctrl.SliceX)
	pBot, ok0 := projectWorldToScreen(cam, math3d.Vec3{X: sx, Y: 0, Z: zMin}, physW, physH)
	pTop, ok1 := projectWorldToScreen(cam, math3d.Vec3{X: sx, Y: 0, Z: zMax}, physW, physH)
	if !ok0 || !ok1 {
		return
	}
	lineCol := pal.signalOrange
	lineCol.A = 0xB0
	drawDashedLine(gtx.Ops, pBot, pTop, lineCol, 1.4, 6, 4)
	drawCanvasTag(gtx, th, pal, fmt.Sprintf("SEC X=%.2fm", sx), int(pTop.X)+6, int(pTop.Y)-10, pal.signalOrange, physW, physH)
}

// drawCGNPOverlay draws projected 3D CG (Signal Orange reticle) and Neutral Point (NP)
// markers connected by a dashed static-margin line.
func (p *ViewportPanel) drawCGNPOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	cg, np, massKg, smPct := p.resolveCGAndNP()
	cgPt, okCG := projectWorldToScreen(cam, cg, physW, physH)
	npPt, okNP := projectWorldToScreen(cam, np, physW, physH)
	if okCG && okNP {
		connCol := pal.inkSecondary
		connCol.A = 0xAA
		drawDashedLine(gtx.Ops, cgPt, npPt, connCol, 1.4, 5, 4)
	}
	if okCG {
		// Signal Orange CG reticle (circle + crosshair + center square).
		drawCircleStroke(gtx.Ops, cgPt, 9.0, pal.signalOrange, 2.0)
		var cross clip.Path
		cross.Begin(gtx.Ops)
		cross.MoveTo(f32.Pt(cgPt.X-14, cgPt.Y))
		cross.LineTo(f32.Pt(cgPt.X+14, cgPt.Y))
		cross.MoveTo(f32.Pt(cgPt.X, cgPt.Y-14))
		cross.LineTo(f32.Pt(cgPt.X, cgPt.Y+14))
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.Stroke{Path: cross.End(), Width: 1.6}.Op())
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{
			Min: image.Pt(int(cgPt.X)-3, int(cgPt.Y)-3),
			Max: image.Pt(int(cgPt.X)+3, int(cgPt.Y)+3),
		}.Op())
		tagX := int(cgPt.X) - 188
		tagY := int(cgPt.Y) + 46
		// Keep CG readout badge clear of the active transform gizmo Z-axis arrow.
		if p.ctrl.GizmoOverlayVisible() {
			if info := p.ctrl.ResolvePartInspectInfo(); info.Valid {
				if gPt, okG := projectWorldToScreen(cam, info.Pivot, physW, physH); okG {
					dx := float64(tagX+80) - float64(gPt.X)
					dy := float64(tagY) - float64(gPt.Y)
					if math.Abs(dx) < 120 && math.Abs(dy) < 100 {
						tagY = int(cgPt.Y) + 74
						tagX = int(cgPt.X) - 210
					}
				}
			}
		}
		drawCanvasTag(
			gtx, th, pal,
			fmt.Sprintf("CG  X=%.2fm · %.0f kg", cg.X, massKg),
			tagX, tagY,
			pal.signalOrange, physW, physH,
		)
	}
	if okNP {
		// Steel-blue NP diamond reticle.
		const r = float32(8.0)
		var dia clip.Path
		dia.Begin(gtx.Ops)
		dia.MoveTo(f32.Pt(npPt.X, npPt.Y-r))
		dia.LineTo(f32.Pt(npPt.X+r, npPt.Y))
		dia.LineTo(f32.Pt(npPt.X, npPt.Y+r))
		dia.LineTo(f32.Pt(npPt.X-r, npPt.Y))
		dia.Close()
		paint.FillShape(gtx.Ops, pal.steelBlue, clip.Stroke{Path: dia.End(), Width: 2.0}.Op())
		drawCanvasTag(
			gtx, th, pal,
			fmt.Sprintf("NP  X=%.2fm · SM %+.1f%%", np.X, smPct),
			int(npPt.X)+18, int(npPt.Y)+16,
			pal.steelBlue, physW, physH,
		)
	}
}

func (p *ViewportPanel) resolveCGAndNP() (cg, np math3d.Vec3, massKg, smPct float64) {
	c := p.ctrl
	minX, maxX := c.AirframeXBounds()
	midX := minX + 0.52*(maxX-minX)

	cg = c.LiveMass.CGCAD
	massKg = c.LiveMass.MassKg
	if massKg <= 0 {
		cg = c.LiveHWMass.CG
		massKg = c.LiveHWMass.TotalMassKg
	}
	if massKg <= 0 {
		massKg = 14800
		cg = math3d.Vec3{X: midX, Y: 0, Z: 0.05}
	}

	mac := 3.4
	if m := c.Store.Snapshot(); m != nil && len(m.Geometry.Wings) > 0 {
		w := m.Geometry.Wings[0]
		if len(w.Sections) >= 2 && w.Sections[0].Chord > 0.2 {
			cr := w.Sections[0].Chord
			ct := w.Sections[len(w.Sections)-1].Chord
			taper := ct / cr
			mac = 0.67 * cr * (1 + taper + taper*taper) / math.Max(0.2, 1+taper)
		}
	}
	smFrac := 0.065
	if c.LiveAero.CLAlpha > 0.2 && c.LiveAero.CmAlpha != 0 {
		smFrac = clampF64(-c.LiveAero.CmAlpha/c.LiveAero.CLAlpha, -0.15, 0.35)
	}
	np = math3d.Vec3{X: cg.X + smFrac*mac, Y: cg.Y, Z: cg.Z}
	smPct = smFrac * 100.0
	return cg, np, massKg, smPct
}

// drawPhysicsVectorsOverlay draws live scaled Lift, Drag, Thrust, and Weight 3D force arrows.
func (p *ViewportPanel) drawPhysicsVectorsOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	cg, _, massKg, _ := p.resolveCGAndNP()
	weightKN := massKg * 9.80665 / 1000.0
	liftKN := weightKN
	if p.ctrl.LiveFlyActive && p.ctrl.LiveFly.Telemetry.GLoad != 0 {
		liftKN = weightKN * math.Max(0.2, p.ctrl.LiveFly.Telemetry.GLoad)
	}
	ld := p.ctrl.LiveAero.LDMax
	if ld < 2.0 {
		ld = 9.2
	}
	dragKN := liftKN / ld
	thrustKN := p.ctrl.LiveProp.NetThrustKN
	if p.ctrl.LiveFlyActive && p.ctrl.LiveFly.Telemetry.ThrustKN > 0 {
		thrustKN = p.ctrl.LiveFly.Telemetry.ThrustKN
	}
	if thrustKN <= 0.1 {
		thrustKN = math.Max(dragKN*1.15, 85.0)
	}

	minX, maxX := p.ctrl.AirframeXBounds()
	noseOrigin := math3d.Vec3{X: minX + 1.2, Y: 0, Z: cg.Z}
	tailOrigin := math3d.Vec3{X: maxX - 0.3, Y: 0, Z: cg.Z}

	scaleLen := func(kn float64) float64 {
		return clampF64(1.6+kn/95.0, 1.6, 3.6)
	}

	type forceVec struct {
		origin  math3d.Vec3
		dir     math3d.Vec3
		length  float64
		col     color.NRGBA
		label   string
		offX    int
		offY    int
	}
	forces := []forceVec{
		{cg, math3d.Vec3{Z: 1}, scaleLen(liftKN), pal.steelBlue, fmt.Sprintf("LIFT  %.1f kN", liftKN), 10, -14},
		{cg, math3d.Vec3{Z: -1}, scaleLen(weightKN) * 0.9, pal.slate, fmt.Sprintf("WEIGHT  %.1f kN", weightKN), 10, -4},
		{tailOrigin, math3d.Vec3{X: 1}, scaleLen(dragKN) * 1.15, pal.amber, fmt.Sprintf("DRAG  %.1f kN", dragKN), 10, -10},
		{noseOrigin, math3d.Vec3{X: -1}, scaleLen(thrustKN), pal.signalOrange, fmt.Sprintf("THRUST  %.1f kN", thrustKN), -120, -24},
	}

	for _, fv := range forces {
		p0, ok0 := projectWorldToScreen(cam, fv.origin, physW, physH)
		p1, ok1 := projectWorldToScreen(cam, fv.origin.Add(fv.dir.Scale(fv.length)), physW, physH)
		if !ok0 || !ok1 {
			continue
		}
		drawProjectedArrow(gtx.Ops, p0, p1, fv.col, 2.8, false)
		drawCanvasTag(gtx, th, pal, fv.label, int(p1.X)+fv.offX, int(p1.Y)+fv.offY, fv.col, physW, physH)
	}
}

// drawPipesHarnessOverlay draws projected internal fuel, hydraulic, and 28V avionics harness
// routing lines between installed hardware subsystems.
func (p *ViewportPanel) drawPipesHarnessOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH, bottomReservedPx int,
) {
	minX, maxX := p.ctrl.AirframeXBounds()
	spanX := maxX - minX
	if spanX < 1.0 {
		spanX = 15.0
	}

	// Build deterministic 3D spine bus points from hardware or canonical fuselage stations.
	fuelPts := []math3d.Vec3{
		{X: minX + 0.38*spanX, Y: 0, Z: 0.15},
		{X: minX + 0.56*spanX, Y: 0.35, Z: 0.05},
		{X: minX + 0.84*spanX, Y: 0.42, Z: 0.0},
	}
	hydPts := []math3d.Vec3{
		{X: minX + 0.45*spanX, Y: -0.25, Z: -0.15},
		{X: minX + 0.62*spanX, Y: -1.65, Z: -0.05},
		{X: minX + 0.88*spanX, Y: -0.55, Z: 0.10},
	}
	busPts := []math3d.Vec3{
		{X: minX + 0.12*spanX, Y: 0, Z: 0.05},
		{X: minX + 0.28*spanX, Y: 0, Z: 0.35},
		{X: minX + 0.52*spanX, Y: 0, Z: 0.22},
		{X: minX + 0.78*spanX, Y: 0, Z: 0.18},
	}

	drawRoute := func(pts []math3d.Vec3, col color.NRGBA) {
		var path clip.Path
		path.Begin(gtx.Ops)
		started := false
		for _, wpt := range pts {
			spt, ok := projectWorldToScreen(cam, wpt, physW, physH)
			if !ok {
				continue
			}
			if !started {
				path.MoveTo(spt)
				started = true
			} else {
				path.LineTo(spt)
			}
			paint.FillShape(gtx.Ops, col, clip.Rect{
				Min: image.Pt(int(spt.X)-3, int(spt.Y)-3),
				Max: image.Pt(int(spt.X)+3, int(spt.Y)+3),
			}.Op())
		}
		if started {
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: path.End(), Width: 2.0}.Op())
		}
	}

	drawRoute(fuelPts, pal.steelBlue)
	drawRoute(hydPts, pal.amber)
	drawRoute(busPts, pal.signalOrange)

	// Compact bottom-right legend plate (zero green).
	legY := max(60, physH-bottomReservedPx-gtx.Dp(unit.Dp(34)))
	legX := max(12, physW-gtx.Dp(unit.Dp(268)))
	drawCanvasTag(gtx, th, pal, "ROUTING · 28V BUS · HYD · FUEL", legX, legY, pal.signalOrange, physW, physH)
}

// layoutPartInspectHUD renders the machined Hover / Selected Part HUD badge top-left
// showing: Part Name · Material · Mass kg · Station X.
func (p *ViewportPanel) layoutPartInspectHUD(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	physW, physH int,
) {
	info := p.ctrl.ResolvePartInspectInfo()
	if !info.Valid {
		return
	}
	tag := "SELECTED"
	if info.IsHover {
		tag = "HOVER"
	}
	summary := fmt.Sprintf("%s  ·  %s  ·  %.1f kg  ·  STA X=%.2f m",
		info.Name,
		info.Material,
		info.MassKg,
		info.StationX,
	)

	maxW := max(200, physW-gtx.Dp(unit.Dp(186)))
	macro := op.Record(gtx.Ops)
	hgtx := gtx
	hgtx.Constraints.Min = image.Point{}
	hgtx.Constraints.Max = image.Pt(maxW, gtx.Dp(unit.Dp(36)))
	dims := layoutIndustrialHUDPlate(hgtx, th, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := max(2, gtx.Dp(unit.Dp(2)))
					h := gtx.Dp(unit.Dp(16))
					paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(w, h)}.Op())
					return layout.Dimensions{Size: image.Pt(w, h)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, tag)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.Bold
						lbl.Color = pal.signalOrange
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, summary)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.Medium
					lbl.Color = pal.inkPrimary
					lbl.MaxLines = 1
					return lbl.Layout(gtx)
				}),
			)
		})
	})
	call := macro.Stop()
	if dims.Size.X > 0 {
		off := op.Offset(image.Pt(gtx.Dp(unit.Dp(10)), gtx.Dp(unit.Dp(10)))).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
	}
}

func drawBoldGizmoArrow(
	ops *op.Ops,
	p0, p1 f32.Point,
	col, haloCol color.NRGBA,
	strokeW, haloW float32,
	cubeCap, highlighted bool,
) {
	dx := p1.X - p0.X
	dy := p1.Y - p0.Y
	dist := float32(math.Hypot(float64(dx), float64(dy)))
	if dist < 4 {
		return
	}
	nx, ny := dx/dist, dy/dist
	px, py := -ny, nx

	headLen := float32(18.0)
	headHalfW := float32(6.0)
	if highlighted {
		headLen = 20.0
		headHalfW = 7.0
	}

	// End shaft slightly inside the arrowhead base so the stroke never pokes through the tip.
	shaftEnd := p1
	if !cubeCap && dist > headLen {
		shaftEnd = f32.Pt(p1.X-nx*(headLen-2), p1.Y-ny*(headLen-2))
	}

	// Dark contrast halo underneath shaft.
	var halo clip.Path
	halo.Begin(ops)
	halo.MoveTo(p0)
	halo.LineTo(shaftEnd)
	paint.FillShape(ops, haloCol, clip.Stroke{Path: halo.End(), Width: haloW}.Op())

	// Bold colored shaft.
	var shaft clip.Path
	shaft.Begin(ops)
	shaft.MoveTo(p0)
	shaft.LineTo(shaftEnd)
	paint.FillShape(ops, col, clip.Stroke{Path: shaft.End(), Width: strokeW}.Op())

	if cubeCap {
		s := 6
		if highlighted {
			s = 7
		}
		outer := image.Rect(int(p1.X)-s-1, int(p1.Y)-s-1, int(p1.X)+s+1, int(p1.Y)+s+1)
		inner := image.Rect(int(p1.X)-s, int(p1.Y)-s, int(p1.X)+s, int(p1.Y)+s)
		paint.FillShape(ops, haloCol, clip.Rect(outer).Op())
		paint.FillShape(ops, col, clip.Rect(inner).Op())
		return
	}

	baseX := p1.X - nx*headLen
	baseY := p1.Y - ny*headLen
	pL := f32.Pt(baseX+px*headHalfW, baseY+py*headHalfW)
	pR := f32.Pt(baseX-px*headHalfW, baseY-py*headHalfW)

	// 1px dark contrast outline around arrowhead cone.
	var headOutline clip.Path
	headOutline.Begin(ops)
	headOutline.MoveTo(p1)
	headOutline.LineTo(pL)
	headOutline.LineTo(pR)
	headOutline.Close()
	paint.FillShape(ops, haloCol, clip.Stroke{Path: headOutline.End(), Width: 2.0}.Op())

	// Solid vector cone fill.
	var head clip.Path
	head.Begin(ops)
	head.MoveTo(p1)
	head.LineTo(pL)
	head.LineTo(pR)
	head.Close()
	paint.FillShape(ops, col, clip.Outline{Path: head.End()}.Op())
}

func drawCenteredGizmoBadgeText(gtx layout.Context, th *theme.Theme, label string, center f32.Point, col color.NRGBA) {
	macro := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max = image.Pt(32, 24)
	lbl := material.Body2(th.Mat, label)
	lbl.TextSize = unit.Sp(12)
	lbl.Font.Weight = font.Bold
	lbl.Color = col
	lbl.MaxLines = 1
	dims := lbl.Layout(mgtx)
	call := macro.Stop()

	lx := int(math.Round(float64(center.X))) - dims.Size.X/2
	ly := int(math.Round(float64(center.Y))) - (dims.Size.Y-dims.Baseline)/2 - 1
	off := op.Offset(image.Pt(lx, ly)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
}

func drawProjectedArrow(ops *op.Ops, p0, p1 f32.Point, col color.NRGBA, strokeW float32, cubeCap bool) {
	dx := p1.X - p0.X
	dy := p1.Y - p0.Y
	dist := float32(math.Hypot(float64(dx), float64(dy)))
	if dist < 4 {
		return
	}
	nx, ny := dx/dist, dy/dist
	px, py := -ny, nx

	var shaft clip.Path
	shaft.Begin(ops)
	shaft.MoveTo(p0)
	shaft.LineTo(p1)
	paint.FillShape(ops, col, clip.Stroke{Path: shaft.End(), Width: strokeW}.Op())

	if cubeCap {
		const s = 4
		paint.FillShape(ops, col, clip.Rect{
			Min: image.Pt(int(p1.X)-s, int(p1.Y)-s),
			Max: image.Pt(int(p1.X)+s, int(p1.Y)+s),
		}.Op())
		return
	}

	const headLen = float32(10.0)
	const headHalfW = float32(4.5)
	baseX := p1.X - nx*headLen
	baseY := p1.Y - ny*headLen
	var head clip.Path
	head.Begin(ops)
	head.MoveTo(p1)
	head.LineTo(f32.Pt(baseX+px*headHalfW, baseY+py*headHalfW))
	head.LineTo(f32.Pt(baseX-px*headHalfW, baseY-py*headHalfW))
	head.Close()
	paint.FillShape(ops, col, clip.Outline{Path: head.End()}.Op())
}

func drawCircleStroke(ops *op.Ops, center f32.Point, radius float32, col color.NRGBA, width float32) {
	const segs = 20
	var p clip.Path
	p.Begin(ops)
	for i := 0; i <= segs; i++ {
		ang := float64(i) * 2.0 * math.Pi / segs
		pt := f32.Pt(center.X+radius*float32(math.Cos(ang)), center.Y+radius*float32(math.Sin(ang)))
		if i == 0 {
			p.MoveTo(pt)
		} else {
			p.LineTo(pt)
		}
	}
	paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: width}.Op())
}

func drawDashedLine(ops *op.Ops, p0, p1 f32.Point, col color.NRGBA, width, dashLen, gapLen float32) {
	dx := p1.X - p0.X
	dy := p1.Y - p0.Y
	total := float32(math.Hypot(float64(dx), float64(dy)))
	if total < 2 {
		return
	}
	nx, ny := dx/total, dy/total
	var p clip.Path
	p.Begin(ops)
	step := dashLen + gapLen
	for d := float32(0); d < total; d += step {
		dEnd := d + dashLen
		if dEnd > total {
			dEnd = total
		}
		p.MoveTo(f32.Pt(p0.X+nx*d, p0.Y+ny*d))
		p.LineTo(f32.Pt(p0.X+nx*dEnd, p0.Y+ny*dEnd))
	}
	paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: width}.Op())
}

func drawCanvasTag(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	text string,
	x, y int,
	accent color.NRGBA,
	physW, physH int,
) {
	if strings.TrimSpace(text) == "" {
		return
	}
	macro := op.Record(gtx.Ops)
	tgtx := gtx
	tgtx.Constraints.Min = image.Point{}
	tgtx.Constraints.Max = image.Pt(max(80, physW-16), gtx.Dp(unit.Dp(24)))
	lbl := material.Body2(th.Mat, text)
	lbl.TextSize = unit.Sp(12)
	lbl.Font.Weight = font.SemiBold
	lbl.Color = pal.inkPrimary
	lbl.MaxLines = 1
	td := layout.Inset{Left: unit.Dp(7), Right: unit.Dp(6), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(tgtx, lbl.Layout)
	call := macro.Stop()

	w := td.Size.X
	h := max(td.Size.Y, gtx.Dp(unit.Dp(20)))
	px := clampInt(x, 6, max(6, physW-w-6))
	py := clampInt(y, 6, max(6, physH-h-6))
	off := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
	rect := image.Rect(0, 0, w, h)
	paint.FillShape(gtx.Ops, pal.plateBg, clip.Rect(rect).Op())
	paint.FillShape(gtx.Ops, accent, clip.Rect{Max: image.Pt(2, h)}.Op())
	paint.FillShape(gtx.Ops, pal.plateBorder, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
	call.Add(gtx.Ops)
	off.Pop()
}

// fuselageStationWorldPoints returns the 3D world-space contour points for station sIdx
// of fuselage f, matching the exact vertex ordering of LoopEditorPanel.
func fuselageStationWorldPoints(f model.FuselageSpec, sIdx int) ([]math3d.Vec3, bool) {
	if sIdx < 0 || sIdx >= len(f.Sections) {
		return nil, false
	}
	sec := f.Sections[sIdx]
	open, startDeg, endDeg := f.EffectiveOpenArc(sec)
	pts2D := loopEditorContourPoints(sec, open, startDeg, endDeg)
	if len(pts2D) < 2 {
		return nil, false
	}
	hasRot := f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0
	var pivot math3d.Vec3
	if hasRot {
		s0 := f.Sections[0]
		sLast := f.Sections[len(f.Sections)-1]
		pivot = math3d.Vec3{
			X: f.OriginCAD.X + 0.5*(s0.StationX+sLast.StationX),
			Y: f.OriginCAD.Y,
			Z: f.OriginCAD.Z + 0.5*(s0.CenterZ+sLast.CenterZ),
		}
	}
	out := make([]math3d.Vec3, len(pts2D))
	for i, pt := range pts2D {
		w := math3d.Vec3{
			X: f.OriginCAD.X + sec.StationX,
			Y: f.OriginCAD.Y + pt[0],
			Z: f.OriginCAD.Z + sec.CenterZ + pt[1],
		}
		if hasRot {
			w = pivot.Add(rotateVec3EulerDeg(w.Sub(pivot), f.RotationDeg))
		}
		out[i] = w
	}
	return out, open
}

// drawFuselageStationRingsOverlay renders all fuselage station rings in 3D when a
// fuselage is selected, highlighting the active station in Signal Orange with
// TOP / L (-Y) / R (+Y) / STA end tags and the active/hovered 2D CSE vertex dot.
func (p *ViewportPanel) drawFuselageStationRingsOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || p.ctrl.SelectedComp == 0 {
		return
	}
	sel := int(p.ctrl.SelectedComp)
	if sel < 1 || sel > len(cur.Geometry.Fuselages) {
		return
	}
	f := cur.Geometry.Fuselages[sel-1]
	nSta := len(f.Sections)
	if nSta == 0 {
		return
	}
	activeSta := clampInt(p.ctrl.ActiveStation, 0, nSta-1)

	inactiveCol := color.NRGBA{R: 0xD8, G: 0xE2, B: 0xEE, A: 0x58}
	if !th.Dark {
		inactiveCol = color.NRGBA{R: 0x2F, G: 0x39, B: 0x48, A: 0x58}
	}
	activeCol := pal.signalOrange
	haloCol := color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xB8}

	strokeRing := func(pts []math3d.Vec3, open bool, col color.NRGBA, width float32) []f32.Point {
		screenPts := make([]f32.Point, len(pts))
		okPts := make([]bool, len(pts))
		for i, w := range pts {
			screenPts[i], okPts[i] = projectWorldToScreen(cam, w, physW, physH)
		}
		var path clip.Path
		path.Begin(gtx.Ops)
		hasSeg := false
		for i := 0; i < len(pts); i++ {
			next := i + 1
			if next >= len(pts) {
				if open {
					break
				}
				next = 0
			}
			if !okPts[i] || !okPts[next] {
				continue
			}
			path.MoveTo(screenPts[i])
			path.LineTo(screenPts[next])
			hasSeg = true
		}
		if hasSeg {
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: path.End(), Width: width}.Op())
		}
		return screenPts
	}

	// Draw faint wireframe loops for all non-active stations first.
	for sIdx := 0; sIdx < nSta; sIdx++ {
		if sIdx == activeSta {
			continue
		}
		pts, open := fuselageStationWorldPoints(f, sIdx)
		if len(pts) < 2 {
			continue
		}
		strokeRing(pts, open, inactiveCol, 1.2)
	}

	// Draw the active station ring in bold Signal Orange.
	activePts, activeOpen := fuselageStationWorldPoints(f, activeSta)
	if len(activePts) < 2 {
		return
	}
	strokeRing(activePts, activeOpen, haloCol, 5.0)
	activeScreen := strokeRing(activePts, activeOpen, activeCol, 3.2)

	// Find TOP (+Z), L (-Y), R (+Y) anchor vertices on the active ring.
	topIdx, leftIdx, rightIdx := 0, 0, 0
	sec := f.Sections[activeSta]
	open, startDeg, endDeg := f.EffectiveOpenArc(sec)
	pts2D := loopEditorContourPoints(sec, open, startDeg, endDeg)
	for i, pt := range pts2D {
		if pt[1] > pts2D[topIdx][1] {
			topIdx = i
		}
		if pt[0] < pts2D[leftIdx][0] {
			leftIdx = i
		}
		if pt[0] > pts2D[rightIdx][0] {
			rightIdx = i
		}
	}

	if topIdx < len(activePts) {
		if tp, ok := projectWorldToScreen(cam, activePts[topIdx], physW, physH); ok {
			staLbl := fmt.Sprintf("STA %d/%d · %s", activeSta+1, nSta, stationEndLabel(activeSta, nSta))
			drawCanvasTag(gtx, th, pal, staLbl, int(tp.X)-42, int(tp.Y)-44, activeCol, physW, physH)
			drawCanvasTag(gtx, th, pal, "TOP", int(tp.X)-18, int(tp.Y)-22, pal.steelBlue, physW, physH)
		}
	}
	if leftIdx < len(activePts) && leftIdx != topIdx {
		if lp, ok := projectWorldToScreen(cam, activePts[leftIdx], physW, physH); ok {
			drawCanvasTag(gtx, th, pal, "L (-Y)", int(lp.X)-52, int(lp.Y)-10, pal.amber, physW, physH)
		}
	}
	if rightIdx < len(activePts) && rightIdx != topIdx && rightIdx != leftIdx {
		if rp, ok := projectWorldToScreen(cam, activePts[rightIdx], physW, physH); ok {
			drawCanvasTag(gtx, th, pal, "R (+Y)", int(rp.X)+8, int(rp.Y)-10, pal.amber, physW, physH)
		}
	}

	// Highlight hovered / active 2D CSE vertex directly on the 3D active station ring.
	drawVertMarker := func(vIdx int, isActive bool) {
		if vIdx < 0 || vIdx >= len(activePts) || vIdx >= len(activeScreen) {
			return
		}
		if pt, ok := projectWorldToScreen(cam, activePts[vIdx], physW, physH); ok {
			if isActive {
				drawFilledCircle(gtx.Ops, pt, 8.0, color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0x70})
				drawFilledCircle(gtx.Ops, pt, 5.2, activeCol)
				drawFilledCircle(gtx.Ops, pt, 2.6, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF})
			} else {
				drawFilledCircle(gtx.Ops, pt, 6.5, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x60})
				drawCircleStroke(gtx.Ops, pt, 5.0, activeCol, 2.0)
			}
		}
	}
	if p.ctrl.HoverCSEVert >= 0 && p.ctrl.HoverCSEVert != p.ctrl.ActiveCSEVert {
		drawVertMarker(p.ctrl.HoverCSEVert, false)
	}
	if p.ctrl.ActiveCSEVert >= 0 {
		drawVertMarker(p.ctrl.ActiveCSEVert, true)
	}
}

// selectNearestFuselageStationAndVert projects all station rings of fuselage fIdx
// to screen space, finds the nearest station and vertex to clickPos, and syncs
// ActiveStation + ActiveCSEVert.
func (p *ViewportPanel) selectNearestFuselageStationAndVert(fIdx int, clickPos f32.Point, physW, physH int) bool {
	if p == nil || p.ctrl == nil || physW < 2 || physH < 2 {
		return false
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	f := cur.Geometry.Fuselages[fIdx]
	if len(f.Sections) == 0 {
		return false
	}
	bestSta := -1
	bestVert := -1
	bestDist := math.MaxFloat64
	px, py := float64(clickPos.X), float64(clickPos.Y)
	for sIdx := range f.Sections {
		pts, _ := fuselageStationWorldPoints(f, sIdx)
		for vIdx, w := range pts {
			sp, ok := projectWorldToScreen(p.ctrl.Camera, w, physW, physH)
			if !ok {
				continue
			}
			d := math.Hypot(float64(sp.X)-px, float64(sp.Y)-py)
			if d < bestDist {
				bestDist = d
				bestSta = sIdx
				bestVert = vIdx
			}
		}
	}
	if bestSta < 0 {
		return false
	}
	p.ctrl.ActiveStation = bestSta
	p.ctrl.ActiveCSEVert = bestVert
	p.ctrl.RebuildScene()
	p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
	return true
}
