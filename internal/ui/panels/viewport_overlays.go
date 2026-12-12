package panels

import (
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
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
	"sort"
	"strings"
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
