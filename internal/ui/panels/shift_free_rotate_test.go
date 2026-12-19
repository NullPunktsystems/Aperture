package panels

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestShiftFreeRotateSinglePartPreviewCommitAndReadout(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SnapMode = true
	ctrl.Viewport.AngleSnapDeg = 15.0
	ctrl.SetSelection(1, "", true)
	ctrl.SetGizmoTool("rotate")

	vp := &ViewportPanel{ctrl: ctrl, gizmoAxis: -1, gizmoHoverAxis: -1, wingNodeDragIdx: -1}
	origRot := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg

	// 1. Normal rotate with SnapMode=true snaps 11.3 deg -> 15.0 deg.
	vp.beginGizmoDrag(1) // Y axis
	vp.gizmoAccumM = 11.3 / 25.0
	vp.previewGizmoDrag()

	if prev := ctrl.ActiveModelSnapshot().Geometry.Fuselages[0].RotationDeg.Y; math.Abs((prev-origRot.Y)-15.0) > 1e-4 {
		t.Fatalf("snapped preview rotY delta = %.4f, want 15.0", prev-origRot.Y)
	}
	if lbl := vp.gizmoReadoutLabel(math3d.Vec3{}); strings.Contains(lbl, "FREE") || !strings.Contains(lbl, "+15.0°") {
		t.Fatalf("snapped readout = %q, want '+15.0°' without FREE", lbl)
	}
	if sl := vp.gizmoSnapLabel(); sl != "SNAP 15°" {
		t.Fatalf("snapped snapLabel = %q, want 'SNAP 15°'", sl)
	}
	vp.finishGizmoDrag(true)
	if committed := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg.Y; math.Abs((committed-origRot.Y)-15.0) > 1e-4 {
		t.Fatalf("snapped committed rotY delta = %.4f, want 15.0", committed-origRot.Y)
	}

	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}

	// 2. Shift-free rotate with SnapMode=true bypasses snap: 11.3 deg preview + commit + FREE readout.
	vp.beginGizmoDrag(1) // Y axis
	vp.gizmoFreeRotate = true
	vp.gizmoAccumM = 11.3 / 25.0
	vp.previewGizmoDrag()

	if prev := ctrl.ActiveModelSnapshot().Geometry.Fuselages[0].RotationDeg.Y; math.Abs((prev-origRot.Y)-11.3) > 1e-4 {
		t.Fatalf("free preview rotY delta = %.4f, want 11.3", prev-origRot.Y)
	}
	if lbl := vp.gizmoReadoutLabel(math3d.Vec3{}); !strings.Contains(lbl, "FREE") || !strings.Contains(lbl, "+11.3°") {
		t.Fatalf("free readout = %q, want '+11.3°' and 'FREE'", lbl)
	}
	if sl := vp.gizmoSnapLabel(); sl != "FREE" {
		t.Fatalf("free snapLabel = %q, want 'FREE'", sl)
	}

	vp.finishGizmoDrag(true)
	if committed := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg.Y; math.Abs((committed-origRot.Y)-11.3) > 1e-4 {
		t.Fatalf("free committed rotY delta = %.4f, want 11.3", committed-origRot.Y)
	}
	if vp.gizmoFreeRotate {
		t.Fatalf("gizmoFreeRotate remained true after finishGizmoDrag")
	}
	if lbl := vp.gizmoReadoutLabel(math3d.Vec3{}); !strings.HasPrefix(lbl, "PIVOT ") {
		t.Fatalf("idle readout = %q, want PIVOT prefix", lbl)
	}
	if sl := vp.gizmoSnapLabel(); sl != "SNAP 15°" {
		t.Fatalf("idle snapLabel = %q, want 'SNAP 15°'", sl)
	}
}

func TestShiftFreeRotateMultiSelectPreviewAndCommit(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SnapMode = true
	ctrl.Viewport.AngleSnapDeg = 15.0
	ctrl.SetGizmoTool("rotate")

	cur0 := ctrl.Store.Snapshot()
	nFus := len(cur0.Geometry.Fuselages)
	origFusY := cur0.Geometry.Fuselages[0].RotationDeg.Y
	origWingY := cur0.Geometry.Wings[0].RotationDeg.Y

	ctrl.SetMultiSelection([]uint32{1, uint32(nFus + 1)}, nil, false, true)
	vp := &ViewportPanel{ctrl: ctrl, gizmoAxis: -1, gizmoHoverAxis: -1, wingNodeDragIdx: -1}

	vp.beginGizmoDrag(1) // Y axis
	vp.gizmoFreeRotate = true
	vp.gizmoAccumM = 11.3 / 25.0
	vp.previewGizmoDrag()

	prevSnap := ctrl.ActiveModelSnapshot()
	if got := prevSnap.Geometry.Fuselages[0].RotationDeg.Y - origFusY; math.Abs(got-11.3) > 1e-3 {
		t.Fatalf("multi free preview fuselage rotY delta = %.4f, want 11.3", got)
	}
	if got := prevSnap.Geometry.Wings[0].RotationDeg.Y - origWingY; math.Abs(got-11.3) > 1e-3 {
		t.Fatalf("multi free preview wing rotY delta = %.4f, want 11.3", got)
	}

	vp.finishGizmoDrag(true)
	cur1 := ctrl.Store.Snapshot()
	if got := cur1.Geometry.Fuselages[0].RotationDeg.Y - origFusY; math.Abs(got-11.3) > 1e-3 {
		t.Fatalf("multi free committed fuselage rotY delta = %.4f, want 11.3", got)
	}
	if got := cur1.Geometry.Wings[0].RotationDeg.Y - origWingY; math.Abs(got-11.3) > 1e-3 {
		t.Fatalf("multi free committed wing rotY delta = %.4f, want 11.3", got)
	}

	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	cur2 := ctrl.Store.Snapshot()
	if math.Abs(cur2.Geometry.Fuselages[0].RotationDeg.Y-origFusY) > 1e-4 {
		t.Fatalf("after Undo fuselage rotY = %.4f, want %.4f", cur2.Geometry.Fuselages[0].RotationDeg.Y, origFusY)
	}
	if math.Abs(cur2.Geometry.Wings[0].RotationDeg.Y-origWingY) > 1e-4 {
		t.Fatalf("after Undo wing rotY = %.4f, want %.4f", cur2.Geometry.Wings[0].RotationDeg.Y, origWingY)
	}
}

func findRotateRingDragPoints(t *testing.T, vp *ViewportPanel, axis int, sweepRad float64) (start, end f32.Point) {
	t.Helper()
	g := vp.resolveActiveGizmoGeometry(vp.ctrl.Camera, vp.lastW, vp.lastH)
	if !g.valid || !g.isRotate {
		t.Fatalf("expected valid rotate gizmo geometry, got %+v", g)
	}
	u := g.basis[(axis+1)%3]
	v := g.basis[(axis+2)%3]
	r := g.axisLen * 0.88
	p0World := g.origin.Add(u.Scale(r))
	p0, ok := projectWorldToScreen(vp.ctrl.Camera, p0World, vp.lastW, vp.lastH)
	if !ok {
		t.Fatalf("failed to project ring start point")
	}
	// Sweep around the projected center by sweepRad radians.
	dx := float64(p0.X - g.originPt.X)
	dy := float64(p0.Y - g.originPt.Y)
	if math.Hypot(dx, dy) < 12 {
		// Fall back to 90 deg along ring.
		p0World = g.origin.Add(v.Scale(r))
		p0, ok = projectWorldToScreen(vp.ctrl.Camera, p0World, vp.lastW, vp.lastH)
		if !ok {
			t.Fatalf("failed to project fallback ring point")
		}
		dx = float64(p0.X - g.originPt.X)
		dy = float64(p0.Y - g.originPt.Y)
	}
	c, s := math.Cos(sweepRad), math.Sin(sweepRad)
	end = f32.Pt(
		g.originPt.X+float32(dx*c-dy*s),
		g.originPt.Y+float32(dx*s+dy*c),
	)
	return p0, end
}

func TestShiftMidDragAndShiftPressOnRotateRingVsEmptyCanvas(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SnapMode = true
	ctrl.Viewport.AngleSnapDeg = 15.0
	ctrl.SetGizmoOverlayVisible(true)
	ctrl.SelectedComp = 1
	ctrl.SelectedHardwareID = ""
	ctrl.SetGizmoTool("rotate")
	ctrl.Camera.YawRad = 0.65
	ctrl.Camera.PitchRad = 0.42
	ctrl.Camera.Distance = 16.0
	ctrl.RebuildScene()

	th := theme.New()
	vp := NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	sz := image.Pt(1024, 680)
	var q input.Router
	renderViewportFrame(t, vp, th, &q, sz)
	ctrl.Camera.YawRad = 0.65
	ctrl.Camera.PitchRad = 0.42
	ctrl.Camera.Distance = 16.0
	renderViewportFrame(t, vp, th, &q, sz)

	// Sweep ~11 degrees (~0.192 rad) so it is clearly not a multiple of 15 deg.
	startCanvas, endCanvas := findRotateRingDragPoints(t, vp, 2, 11.0*math.Pi/180.0)
	if hit, ok := vp.hitTestActiveGizmo(ctrl.Camera, startCanvas, vp.lastW, vp.lastH); !ok || !isGizmoAxisHit(hit) {
		t.Fatalf("hitTestActiveGizmo on rotate ring start = (%d, %v), want axis hit", hit, ok)
	}

	// A. Press without Shift, then hold Shift mid-drag -> must NOT activate marquee or cancel drag.
	origRot := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg
	startWin := canvasToWin(vp, sz, startCanvas)
	endWin := canvasToWin(vp, sz, endCanvas)

	q.Queue(pointer.Event{
		Kind:     pointer.Press,
		Source:   pointer.Mouse,
		Position: startWin,
		Buttons:  pointer.ButtonPrimary,
	})
	renderViewportFrame(t, vp, th, &q, sz)
	if vp.gizmoAxis < 0 || vp.marqueeActive {
		t.Fatalf("after Press on rotate ring: gizmoAxis=%d marquee=%v", vp.gizmoAxis, vp.marqueeActive)
	}

	q.Queue(pointer.Event{
		Kind:      pointer.Move,
		Source:    pointer.Mouse,
		Position:  endWin,
		Buttons:   pointer.ButtonPrimary,
		Modifiers: key.ModShift,
	})
	renderViewportFrame(t, vp, th, &q, sz)
	if vp.marqueeActive {
		t.Fatalf("holding Shift mid-drag unexpectedly activated marquee")
	}
	if vp.gizmoAxis < 0 || !vp.gizmoFreeRotate {
		t.Fatalf("holding Shift mid-drag lost gizmo drag or freeRotate: axis=%d free=%v", vp.gizmoAxis, vp.gizmoFreeRotate)
	}
	if lbl := vp.gizmoReadoutLabel(math3d.Vec3{}); !strings.Contains(lbl, "FREE") {
		t.Fatalf("expected FREE in readout while Shift held mid-drag, got %q", lbl)
	}

	q.Queue(pointer.Event{
		Kind:      pointer.Release,
		Source:    pointer.Mouse,
		Position:  endWin,
		Buttons:   pointer.ButtonPrimary,
		Modifiers: key.ModShift,
	})
	renderViewportFrame(t, vp, th, &q, sz)

	afterRot := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg
	deltaNorm := afterRot.Sub(origRot).Norm()
	if deltaNorm < 3.0 {
		t.Fatalf("expected non-zero free rotation commit, got delta=%.3f (orig=%v after=%v)", deltaNorm, origRot, afterRot)
	}
	// Must be unquantized (not snapped to 0 or 15 deg).
	if rem := math.Mod(deltaNorm, 15.0); rem < 0.5 || rem > 14.5 {
		t.Fatalf("expected unquantized fractional rotation under Shift, got delta=%.3f deg", deltaNorm)
	}

	// B. Press WITH Shift directly on active Rotate gizmo ring -> starts free rotate (not marquee).
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	renderViewportFrame(t, vp, th, &q, sz)
	q.Queue(pointer.Event{
		Kind:      pointer.Press,
		Source:    pointer.Mouse,
		Position:  startWin,
		Buttons:   pointer.ButtonPrimary,
		Modifiers: key.ModShift,
	})
	renderViewportFrame(t, vp, th, &q, sz)
	if vp.marqueeActive {
		t.Fatalf("Shift+Press on active rotate ring triggered marquee instead of free rotate")
	}
	if vp.gizmoAxis < 0 || !vp.gizmoFreeRotate {
		t.Fatalf("Shift+Press on active rotate ring did not start free rotate: axis=%d free=%v", vp.gizmoAxis, vp.gizmoFreeRotate)
	}
	q.Queue(pointer.Event{
		Kind:     pointer.Cancel,
		Source:   pointer.Mouse,
		Position: startWin,
	})
	renderViewportFrame(t, vp, th, &q, sz)

	// C. Press WITH Shift on empty canvas -> MUST still start Shift+Drag marquee!
	emptyWin := canvasToWin(vp, sz, f32.Pt(12, 12))
	q.Queue(pointer.Event{
		Kind:      pointer.Press,
		Source:    pointer.Mouse,
		Position:  emptyWin,
		Buttons:   pointer.ButtonPrimary,
		Modifiers: key.ModShift,
	})
	renderViewportFrame(t, vp, th, &q, sz)
	if !vp.marqueeActive || vp.gizmoAxis >= 0 {
		t.Fatalf("Shift+Press on empty canvas regressed marquee: marquee=%v gizmoAxis=%d", vp.marqueeActive, vp.gizmoAxis)
	}
	q.Queue(pointer.Event{
		Kind:     pointer.Cancel,
		Source:   pointer.Mouse,
		Position: emptyWin,
	})
	renderViewportFrame(t, vp, th, &q, sz)
}
