package panels

import (
	"image"
	"image/png"
	"math"
	"os"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func renderViewportFrame(t *testing.T, vp *ViewportPanel, th *theme.Theme, q *input.Router, sz image.Point) {
	t.Helper()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      q.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(sz),
	}
	_ = vp.Layout(gtx, th)
	q.Frame(&ops)
}

func canvasToWin(vp *ViewportPanel, sz image.Point, pt f32.Point) f32.Point {
	headerH := sz.Y - vp.lastH
	return f32.Pt(pt.X, pt.Y+float32(headerH))
}

func dragViewportPointer(t *testing.T, vp *ViewportPanel, th *theme.Theme, q *input.Router, sz image.Point, startCanvas, endCanvas f32.Point) {
	t.Helper()
	start := canvasToWin(vp, sz, startCanvas)
	end := canvasToWin(vp, sz, endCanvas)
	mid := f32.Pt((start.X+end.X)*0.5, (start.Y+end.Y)*0.5)
	q.Queue(pointer.Event{
		Kind:     pointer.Press,
		Source:   pointer.Mouse,
		Position: start,
		Buttons:  pointer.ButtonPrimary,
	})
	renderViewportFrame(t, vp, th, q, sz)

	q.Queue(pointer.Event{
		Kind:     pointer.Move,
		Source:   pointer.Mouse,
		Position: mid,
		Buttons:  pointer.ButtonPrimary,
	})
	renderViewportFrame(t, vp, th, q, sz)

	q.Queue(pointer.Event{
		Kind:     pointer.Move,
		Source:   pointer.Mouse,
		Position: end,
		Buttons:  pointer.ButtonPrimary,
	})
	renderViewportFrame(t, vp, th, q, sz)

	q.Queue(pointer.Event{
		Kind:     pointer.Release,
		Source:   pointer.Mouse,
		Position: end,
		Buttons:  pointer.ButtonPrimary,
	})
	renderViewportFrame(t, vp, th, q, sz)
}

func TestGizmoPointerDragAxesBadgesAndSelectMode(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SnapMode = false
	ctrl.SetGizmoOverlayVisible(true)
	ctrl.Camera.YawRad = 0.65
	ctrl.Camera.PitchRad = 0.42
	ctrl.Camera.Distance = 16.0

	th := theme.New()
	vp := NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	sz := image.Pt(1024, 680)
	var q input.Router

	// 1. Primary fuselage (fIdx == 0) in SELECT mode with sc.Gizmo.Visible == false!
	//    Drag X, Y (must NOT be blocked for fIdx==0!), and Z via circular tip badges.
	ctrl.SelectedComp = 1
	ctrl.SelectedHardwareID = ""
	ctrl.SetGizmoTool("select")
	ctrl.RebuildScene()
	if sc := ctrl.Scene(); sc != nil && sc.Gizmo != nil {
		sc.Gizmo.Visible = false
	}
	renderViewportFrame(t, vp, th, &q, sz)
	ctrl.Camera.YawRad = 0.65
	ctrl.Camera.PitchRad = 0.42
	ctrl.Camera.Distance = 16.0
	renderViewportFrame(t, vp, th, &q, sz)

	for axis := 0; axis < 3; axis++ {
		if sc := ctrl.Scene(); sc != nil && sc.Gizmo != nil {
			sc.Gizmo.Visible = false
		}
		g := vp.resolveActiveGizmoGeometry(ctrl.Camera, vp.lastW, vp.lastH)
		if !g.valid || !g.badgeOK[axis] {
			t.Fatalf("fuselage axis %d: expected valid gizmo + tip badge, got %+v", axis, g)
		}
		start := g.badgePts[axis]
		dx := g.tipPts[axis].X - g.originPt.X
		dy := g.tipPts[axis].Y - g.originPt.Y
		L := float32(math.Hypot(float64(dx), float64(dy)))
		end := f32.Pt(start.X+(dx/L)*70, start.Y+(dy/L)*70)

		before := ctrl.Store.Snapshot().Geometry.Fuselages[0]
		dragViewportPointer(t, vp, th, &q, sz, start, end)
		after := ctrl.Store.Snapshot().Geometry.Fuselages[0]

		switch axis {
		case 0:
			if after.Sections[0].StationX <= before.Sections[0].StationX+0.1 {
				t.Fatalf("fuselage fIdx=0 X badge drag in Select mode did not move X: before=%.3f after=%.3f",
					before.Sections[0].StationX, after.Sections[0].StationX)
			}
		case 1:
			if after.OriginCAD.Y <= before.OriginCAD.Y+0.1 {
				t.Fatalf("fuselage fIdx=0 Y badge drag in Select mode blocked/unchanged: before=%.3f after=%.3f",
					before.OriginCAD.Y, after.OriginCAD.Y)
			}
		case 2:
			if after.Sections[0].CenterZ <= before.Sections[0].CenterZ+0.1 {
				t.Fatalf("fuselage fIdx=0 Z badge drag in Select mode did not move Z: before=%.3f after=%.3f",
					before.Sections[0].CenterZ, after.Sections[0].CenterZ)
			}
		}
	}

	// 2. Wing drag on X, Y, Z in Select mode.
	nFus := len(ctrl.Store.Snapshot().Geometry.Fuselages)
	ctrl.SelectedComp = uint32(nFus + 1)
	ctrl.SelectedHardwareID = ""
	ctrl.SetGizmoTool("select")
	ctrl.RebuildScene()
	renderViewportFrame(t, vp, th, &q, sz)

	for axis := 0; axis < 3; axis++ {
		g := vp.resolveActiveGizmoGeometry(ctrl.Camera, vp.lastW, vp.lastH)
		if !g.valid || !g.tipOK[axis] {
			t.Fatalf("wing axis %d: invalid gizmo", axis)
		}
		// Grab mid-shaft.
		start := f32.Pt(
			g.originPt.X+(g.tipPts[axis].X-g.originPt.X)*0.65,
			g.originPt.Y+(g.tipPts[axis].Y-g.originPt.Y)*0.65,
		)
		dx := g.tipPts[axis].X - g.originPt.X
		dy := g.tipPts[axis].Y - g.originPt.Y
		L := float32(math.Hypot(float64(dx), float64(dy)))
		end := f32.Pt(start.X+(dx/L)*65, start.Y+(dy/L)*65)

		before := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD
		dragViewportPointer(t, vp, th, &q, sz, start, end)
		after := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD

		switch axis {
		case 0:
			if after.X <= before.X+0.1 {
				t.Fatalf("wing X shaft drag did not move X: before=%.3f after=%.3f", before.X, after.X)
			}
		case 1:
			if after.Y <= before.Y+0.1 {
				t.Fatalf("wing Y shaft drag did not move Y: before=%.3f after=%.3f", before.Y, after.Y)
			}
		case 2:
			if after.Z <= before.Z+0.1 {
				t.Fatalf("wing Z shaft drag did not move Z: before=%.3f after=%.3f", before.Z, after.Z)
			}
		}
	}

	// 3. Hardware item drag on X, Y, Z.
	hw, err := ctrl.AddHardwareFromCatalog("f110_ge_129")
	if err != nil || hw == nil {
		t.Fatalf("AddHardwareFromCatalog: %v", err)
	}
	ctrl.SelectedComp = 0
	ctrl.SelectedHardwareID = hw.ID
	ctrl.SetGizmoTool("select")
	ctrl.Camera.Target = hw.PositionCAD
	ctrl.RebuildScene()
	renderViewportFrame(t, vp, th, &q, sz)

	for axis := 0; axis < 3; axis++ {
		g := vp.resolveActiveGizmoGeometry(ctrl.Camera, vp.lastW, vp.lastH)
		if !g.valid || !g.badgeOK[axis] {
			t.Fatalf("hardware axis %d: invalid gizmo", axis)
		}
		start := g.badgePts[axis]
		dx := g.tipPts[axis].X - g.originPt.X
		dy := g.tipPts[axis].Y - g.originPt.Y
		L := float32(math.Hypot(float64(dx), float64(dy)))
		end := f32.Pt(start.X+(dx/L)*65, start.Y+(dy/L)*65)

		before := ctrl.LiveHardware.Find(hw.ID).PositionCAD
		dragViewportPointer(t, vp, th, &q, sz, start, end)
		after := ctrl.LiveHardware.Find(hw.ID).PositionCAD

		switch axis {
		case 0:
			if after.X <= before.X+0.1 {
				t.Fatalf("hardware X drag did not move X: before=%.3f after=%.3f", before.X, after.X)
			}
		case 1:
			if after.Y <= before.Y+0.1 {
				t.Fatalf("hardware Y drag did not move Y: before=%.3f after=%.3f", before.Y, after.Y)
			}
		case 2:
			if after.Z <= before.Z+0.1 {
				t.Fatalf("hardware Z drag did not move Z: before=%.3f after=%.3f", before.Z, after.Z)
			}
		}
	}
}

func TestGizmoPlanarSquareXYDrag(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SnapMode = false
	ctrl.SetGizmoOverlayVisible(true)
	ctrl.Camera.YawRad = 0.72
	ctrl.Camera.PitchRad = 0.58
	ctrl.Camera.Distance = 15.0

	ctrl.SelectedComp = 1
	ctrl.SetGizmoTool("move")
	ctrl.RebuildScene()

	th := theme.New()
	vp := NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	sz := image.Pt(1024, 680)
	var q input.Router
	renderViewportFrame(t, vp, th, &q, sz)
	ctrl.Camera.YawRad = 0.72
	ctrl.Camera.PitchRad = 0.58
	ctrl.Camera.Distance = 15.0
	renderViewportFrame(t, vp, th, &q, sz)

	g := vp.resolveActiveGizmoGeometry(ctrl.Camera, vp.lastW, vp.lastH)
	quads := g.planeQuads(ctrl.Camera, vp.lastW, vp.lastH)
	if !quads[0].ok {
		t.Fatalf("expected valid XY planar quad")
	}
	// Centroid of XY planar square.
	start := f32.Pt(
		(quads[0].pts[0].X+quads[0].pts[1].X+quads[0].pts[2].X+quads[0].pts[3].X)*0.25,
		(quads[0].pts[0].Y+quads[0].pts[1].Y+quads[0].pts[2].Y+quads[0].pts[3].Y)*0.25,
	)
	if hit, ok := vp.hitTestActiveGizmo(ctrl.Camera, start, vp.lastW, vp.lastH); !ok || hit != gizmoHitPlaneXY {
		t.Fatalf("hitTestActiveGizmo at XY square center = (%d, %v), want (%d, true)", hit, ok, gizmoHitPlaneXY)
	}

	// Drag in a diagonal direction along X + Y in screen space.
	dx := (g.tipPts[0].X - g.originPt.X) + (g.tipPts[1].X - g.originPt.X)
	dy := (g.tipPts[0].Y - g.originPt.Y) + (g.tipPts[1].Y - g.originPt.Y)
	L := float32(math.Hypot(float64(dx), float64(dy)))
	end := f32.Pt(start.X+(dx/L)*80, start.Y+(dy/L)*80)

	before := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	dragViewportPointer(t, vp, th, &q, sz, start, end)
	after := ctrl.Store.Snapshot().Geometry.Fuselages[0]

	if math.Abs(after.Sections[0].StationX-before.Sections[0].StationX) < 0.1 {
		t.Fatalf("XY planar drag did not move X: before=%.3f after=%.3f", before.Sections[0].StationX, after.Sections[0].StationX)
	}
	if math.Abs(after.OriginCAD.Y-before.OriginCAD.Y) < 0.1 {
		t.Fatalf("XY planar drag did not move Y: before=%.3f after=%.3f", before.OriginCAD.Y, after.OriginCAD.Y)
	}
	if math.Abs(after.Sections[0].CenterZ-before.Sections[0].CenterZ) > 1e-6 {
		t.Fatalf("XY planar drag unexpectedly moved Z: before=%.4f after=%.4f", before.Sections[0].CenterZ, after.Sections[0].CenterZ)
	}
}

func TestGizmoRotateRingDrag(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SnapMode = false
	ctrl.SetGizmoOverlayVisible(true)
	ctrl.Camera.YawRad = 0.65
	ctrl.Camera.PitchRad = 0.55
	ctrl.Camera.Distance = 15.0

	ctrl.SelectedComp = 1
	ctrl.SetGizmoTool("rotate")
	ctrl.RebuildScene()

	th := theme.New()
	vp := NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	sz := image.Pt(1024, 680)
	var q input.Router
	renderViewportFrame(t, vp, th, &q, sz)
	ctrl.Camera.YawRad = 0.65
	ctrl.Camera.PitchRad = 0.55
	ctrl.Camera.Distance = 15.0
	renderViewportFrame(t, vp, th, &q, sz)

	g := vp.resolveActiveGizmoGeometry(ctrl.Camera, vp.lastW, vp.lastH)
	if !g.valid || !g.isRotate {
		t.Fatalf("expected valid Rotate gizmo, got %+v", g)
	}
	// Sample a point on the Z rotation ring (in XY plane, axis index 2 -> u=X, v=Y).
	radius := g.axisLen * 0.88
	pt3 := g.origin.Add(g.basis[0].Scale(radius * math.Cos(0.7))).Add(g.basis[1].Scale(radius * math.Sin(0.7)))
	start, ok := projectWorldToScreen(ctrl.Camera, pt3, vp.lastW, vp.lastH)
	if !ok {
		t.Fatalf("failed to project Z rotate ring point")
	}
	hit, ok := vp.hitTestActiveGizmo(ctrl.Camera, start, vp.lastW, vp.lastH)
	if !ok {
		t.Fatalf("expected Rotate ring hit at %+v", start)
	}

	// Drag tangentially around the pivot on screen.
	rx := start.X - g.originPt.X
	ry := start.Y - g.originPt.Y
	end := f32.Pt(g.originPt.X-ry, g.originPt.Y+rx)

	beforeRot := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg
	dragViewportPointer(t, vp, th, &q, sz, start, end)
	afterRot := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg

	delta := math.Abs(afterRot.X-beforeRot.X) + math.Abs(afterRot.Y-beforeRot.Y) + math.Abs(afterRot.Z-beforeRot.Z)
	if delta < 5.0 {
		t.Fatalf("Rotate ring drag (hit axis %d) did not rotate fuselage: before=%+v after=%+v", hit, beforeRot, afterRot)
	}
}

func TestGizmoHoverTrackingAndOrthoOrbitAutoPerspective(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SetGizmoOverlayVisible(true)
	ctrl.Camera.YawRad = 0.65
	ctrl.Camera.PitchRad = 0.45
	ctrl.Camera.Distance = 16.0
	ctrl.SelectedComp = 1
	ctrl.SetGizmoTool("select")
	ctrl.RebuildScene()

	th := theme.New()
	vp := NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	sz := image.Pt(1024, 680)
	var q input.Router
	renderViewportFrame(t, vp, th, &q, sz)
	ctrl.Camera.YawRad = 0.65
	ctrl.Camera.PitchRad = 0.45
	ctrl.Camera.Distance = 16.0
	renderViewportFrame(t, vp, th, &q, sz)

	g := vp.resolveActiveGizmoGeometry(ctrl.Camera, vp.lastW, vp.lastH)
	for axis := 0; axis < 3; axis++ {
		q.Queue(pointer.Event{
			Kind:     pointer.Move,
			Source:   pointer.Mouse,
			Position: canvasToWin(vp, sz, g.badgePts[axis]),
		})
		renderViewportFrame(t, vp, th, &q, sz)
		if got := vp.GizmoHoverAxis(); got != axis {
			t.Fatalf("hovering badge %d: GizmoHoverAxis() = %d, want %d", axis, got, axis)
		}
	}

	// Hovering XY planar square sets GizmoHoverAxis == 3.
	quads := g.planeQuads(ctrl.Camera, vp.lastW, vp.lastH)
	xyCenter := f32.Pt(
		(quads[0].pts[0].X+quads[0].pts[1].X+quads[0].pts[2].X+quads[0].pts[3].X)*0.25,
		(quads[0].pts[0].Y+quads[0].pts[1].Y+quads[0].pts[2].Y+quads[0].pts[3].Y)*0.25,
	)
	q.Queue(pointer.Event{
		Kind:     pointer.Move,
		Source:   pointer.Mouse,
		Position: canvasToWin(vp, sz, xyCenter),
	})
	renderViewportFrame(t, vp, th, &q, sz)
	if got := vp.GizmoHoverAxis(); got != gizmoHitPlaneXY {
		t.Fatalf("hovering XY square: GizmoHoverAxis() = %d, want %d", got, gizmoHitPlaneXY)
	}

	// Moving away clears GizmoHoverAxis to -1.
	q.Queue(pointer.Event{
		Kind:     pointer.Move,
		Source:   pointer.Mouse,
		Position: canvasToWin(vp, sz, f32.Pt(12, 12)),
	})
	renderViewportFrame(t, vp, th, &q, sz)
	if got := vp.GizmoHoverAxis(); got != gizmoHitNone {
		t.Fatalf("hovering empty corner: GizmoHoverAxis() = %d, want -1", got)
	}

	// Orthographic -> Perspective auto-switch when orbiting.
	ctrl.ToggleCameraProjection()
	if ctrl.Camera.Proj != camera.Orthographic {
		t.Fatalf("expected Orthographic after toggle, got %v", ctrl.Camera.Proj)
	}
	dragViewportPointer(t, vp, th, &q, sz, f32.Pt(30, 30), f32.Pt(120, 80))
	if ctrl.Camera.Proj != camera.Perspective {
		t.Fatalf("expected auto-switch to Perspective on orbit drag, got %v", ctrl.Camera.Proj)
	}
}

func TestGizmoBoldCloseupScreenshot(t *testing.T) {
	outPath := os.Getenv("APERTURE_GIZMO_VERIFY_PNG")
	if outPath == "" {
		t.Skip("set APERTURE_GIZMO_VERIFY_PNG to capture bold gizmo closeup PNG")
	}
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SetGizmoOverlayVisible(true)
	ctrl.SelectedComp = 1
	ctrl.SetGizmoTool("select")
	ctrl.RebuildScene()

	th := theme.New()
	vp := NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	const w, h = 960, 640
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Fatalf("headless.NewWindow: %v", err)
	}
	defer win.Release()

	var q input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      q.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		_ = vp.Layout(gtx, th)
		q.Frame(&ops)
		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame: %v", err)
		}
	}

	// Prime layout & set closeup camera centered on the fuselage ring pivot.
	frame()
	if piv, ok := vp.selectedGizmoOrigin(); ok {
		ctrl.Camera.Target = piv
	}
	ctrl.Camera.YawRad = 0.68
	ctrl.Camera.PitchRad = 0.42
	ctrl.Camera.Distance = 10.5
	// Hover the green Y axis so the screenshot shows bold RGB shafts + hovered bright axis + planar squares.
	vp.SetGizmoHoverAxis(gizmoHitAxisY)
	frame()

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := win.Screenshot(img); err != nil {
		t.Fatalf("win.Screenshot: %v", err)
	}
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("os.Create: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("png.Encode: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}
