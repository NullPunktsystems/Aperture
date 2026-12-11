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

	"github.com/Ingeniumware/aperture/internal/ui/app"
	"github.com/Ingeniumware/aperture/pkg/render/scene"
	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
	"github.com/Ingeniumware/gongjang-core/pkg/render/camera"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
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

	nudgeClicks [6]widget.Clickable // -X, +X, -Y, +Y, -Z, +Z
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

// drawTransformGizmoOverlay draws a crisp projected 3D axis gizmo at the selected part's
// 3D pivot (X crimson, Y amber, Z steel-blue, active axis Signal Orange) plus compact
// pivot/nudge controls when a component or hardware item is selected.
func (p *ViewportPanel) drawTransformGizmoOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH, bottomReservedPx int,
) {
	hasSel := p.ctrl.SelectedComp > 0 || p.ctrl.SelectedHardwareID != ""
	if !hasSel {
		return
	}
	sc := p.ctrl.Scene()
	var origin math3d.Vec3
	axisLen := clampF64(cam.Distance*0.12, 0.75, 2.4)
	if sc != nil && sc.Gizmo != nil && sc.Gizmo.Visible {
		origin = sc.Gizmo.Origin
		if sc.Gizmo.Scale > 0 {
			axisLen = sc.Gizmo.Scale
		}
	} else if info := p.ctrl.ResolvePartInspectInfo(); info.Valid {
		origin = info.Pivot
	} else {
		return
	}

	oPt, ok := projectWorldToScreen(cam, origin, physW, physH)
	if !ok {
		return
	}

	activeAxis := p.gizmoAxis
	if activeAxis < 0 {
		activeAxis = p.ctrl.ActiveGizmoAxis
	}
	isScale := p.ctrl.ActiveTool == "scale" || p.ctrl.GizmoMode == scene.GizmoScale

	axes := [3]struct {
		dir   math3d.Vec3
		col   color.NRGBA
		label string
	}{
		{math3d.Vec3{X: 1}, pal.crimson, "X"},
		{math3d.Vec3{Y: 1}, pal.amber, "Y"},
		{math3d.Vec3{Z: 1}, pal.steelBlue, "Z"},
	}

	for i, ax := range axes {
		tipWorld := origin.Add(ax.dir.Scale(axisLen))
		tPt, ok := projectWorldToScreen(cam, tipWorld, physW, physH)
		if !ok {
			continue
		}
		col := ax.col
		strokeW := float32(2.4)
		if activeAxis == i {
			col = pal.signalOrange
			strokeW = 3.4
		}
		drawProjectedArrow(gtx.Ops, oPt, tPt, col, strokeW, isScale)
		dx := tPt.X - oPt.X
		dy := tPt.Y - oPt.Y
		d := float32(math.Hypot(float64(dx), float64(dy)))
		if d > 8 {
			nx, ny := dx/d, dy/d
			lx := clampInt(int(tPt.X+nx*10)-5, 4, physW-18)
			ly := clampInt(int(tPt.Y+ny*10)-8, 4, physH-18)
			drawOverlayText(gtx, th, ax.label, lx, ly, unit.Sp(12), col)
		}
	}

	// Crisp central pivot marker ring.
	drawCircleStroke(gtx.Ops, oPt, 5.5, pal.signalOrange, 1.8)
	paint.FillShape(gtx.Ops, pal.plateBg, clip.Rect{
		Min: image.Pt(int(oPt.X)-2, int(oPt.Y)-2),
		Max: image.Pt(int(oPt.X)+2, int(oPt.Y)+2),
	}.Op())

	// Compact direct-nudge & pivot bar docked bottom-left above the tool strip/section bar.
	if physW >= 480 && physH >= 260 {
		barH := gtx.Dp(unit.Dp(26))
		yPos := max(44, physH-bottomReservedPx-barH-gtx.Dp(unit.Dp(8)))
		xPos := gtx.Dp(unit.Dp(10))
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
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(8)}.Layout(gtx, lbl.Layout)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[0], "-X", pal.crimson, 0, -0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[1], "+X", pal.crimson, 0, 0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[2], "-Y", pal.amber, 1, -0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[3], "+Y", pal.amber, 1, 0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[4], "-Z", pal.steelBlue, 2, -0.10)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.gizmoNudgeBtn(gtx, th, pal, &p.ov.nudgeClicks[5], "+Z", pal.steelBlue, 2, 0.10)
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

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(physW, barH))
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "SECTION CUT X")
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = pal.signalOrange
				lbl.MaxLines = 1
				return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, lbl.Layout)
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
				return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(gtx, lbl.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return dockedToolButton(gtx, th, &p.ov.secOff, "OFF", false, barH-4, func() {
					p.ctrl.SliceActive = false
					p.ctrl.Viewport.ShowSectionBar = false
					p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
				})
			}),
		)
	})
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
